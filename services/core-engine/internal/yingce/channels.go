package yingce

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/payment"
)

type ChannelScope string

const (
	ScopeSystem ChannelScope = "system" // Admin-managed platform channel (charges platform credits with tier discount)
	ScopeUser   ChannelScope = "user"   // User BYOK personal channel (0 platform credits charged!)
)

var (
	ErrChannelForbidden = errors.New("渠道权限不足")
	ErrChannelNotFound  = errors.New("渠道不存在")
)

type ChannelRecord struct {
	ID                 string       `json:"id"`
	Scope              ChannelScope `json:"scope"`
	OwnerUserID        string       `json:"ownerUserId,omitempty"`
	Name               string       `json:"name"`
	ProviderID         string       `json:"providerId"`
	BaseURL            string       `json:"baseUrl"`
	ExecutionMode      string       `json:"executionMode"` // "upstream" (real HTTP) | "local_synth" (deterministic verifiable studio media)
	DefaultModel       string       `json:"defaultModel,omitempty"`
	AllowLocalEndpoint bool         `json:"allowLocalEndpoint,omitempty"`
	Enabled            bool         `json:"enabled"`
	Version            int64        `json:"version"`
	CipherText         string       `json:"cipherText"` // AES-256-GCM encrypted via payment.EncryptConfigMap
	ConfigDigest       string       `json:"configDigest"`
	UpdatedAt          time.Time    `json:"updatedAt"`
}

type ChannelPublicView struct {
	ID                 string            `json:"id"`
	Scope              ChannelScope      `json:"scope"`
	OwnerUserID        string            `json:"ownerUserId,omitempty"`
	Name               string            `json:"name"`
	ProviderID         string            `json:"providerId"`
	BaseURL            string            `json:"baseUrl"`
	ExecutionMode      string            `json:"executionMode"`
	DefaultModel       string            `json:"defaultModel,omitempty"`
	AllowLocalEndpoint bool              `json:"allowLocalEndpoint,omitempty"`
	Enabled            bool              `json:"enabled"`
	Version            int64             `json:"version"`
	ConfigDigest       string            `json:"configDigest,omitempty"`
	MaskedSecrets      map[string]string `json:"maskedSecrets,omitempty"`
	HasSecrets         map[string]bool   `json:"hasSecrets,omitempty"`
	UpdatedAt          time.Time         `json:"updatedAt"`
}

type SaveChannelInput struct {
	ID                 string            `json:"id"`
	Scope              ChannelScope      `json:"scope"`
	Name               string            `json:"name"`
	ProviderID         string            `json:"providerId"`
	BaseURL            string            `json:"baseUrl"`
	ExecutionMode      string            `json:"executionMode"` // "upstream" or "local_synth"
	DefaultModel       string            `json:"defaultModel"`
	AllowLocalEndpoint *bool             `json:"allowLocalEndpoint,omitempty"`
	Enabled            bool              `json:"enabled"`
	Credentials        map[string]string `json:"credentials"` // e.g. {"apiKey": "sk-...", "secretKey": "..."}

	fromJSON   bool
	enabledSet bool
}

func (in *SaveChannelInput) UnmarshalJSON(data []byte) error {
	type alias SaveChannelInput
	var a alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	*in = SaveChannelInput(a)
	in.fromJSON = true

	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err == nil && raw != nil {
		if _, ok := raw["enabled"]; ok {
			in.enabledSet = true
		}
		if in.ProviderID == "" {
			in.ProviderID = firstNonEmptyStr(raw, "protocol", "provider", "provider_id")
		}
		if in.BaseURL == "" {
			in.BaseURL = firstNonEmptyStr(raw, "endpoint", "url", "apiBase", "api_base")
		}
		if in.DefaultModel == "" {
			in.DefaultModel = firstNonEmptyStr(raw, "model", "default_model")
		}
		if in.Credentials == nil {
			in.Credentials = make(map[string]string)
		}
		if topKey := firstNonEmptyStr(raw, "apiKey", "api_key", "key", "token"); topKey != "" && strings.TrimSpace(in.Credentials["apiKey"]) == "" {
			in.Credentials["apiKey"] = topKey
		}
		if topSecret := firstNonEmptyStr(raw, "secretKey", "secret_key", "secret"); topSecret != "" && strings.TrimSpace(in.Credentials["secretKey"]) == "" {
			in.Credentials["secretKey"] = topSecret
		}
	}
	return nil
}

type ChannelStore struct {
	mu          sync.RWMutex
	storageFile string
	masterKey   []byte
	registry    *Registry
	httpClient  *http.Client
	channels    map[string]*ChannelRecord
}

func NewChannelStore(dataDir string, registry *Registry) (*ChannelStore, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	masterKey, err := payment.LoadOrCreateMasterKey(dataDir)
	if err != nil {
		return nil, fmt.Errorf("加载渠道加密主密钥失败: %w", err)
	}
	cs := &ChannelStore{
		storageFile: filepath.Join(dataDir, "yingce_channels_v6.json"),
		masterKey:   masterKey,
		registry:    registry,
		httpClient:  NewResilientHTTPClient(20 * time.Second),
		channels:    make(map[string]*ChannelRecord),
	}
	_ = cs.load()
	cs.ensureDefaultSystemChannel()
	return cs, nil
}

// SetHTTPClient overrides the HTTP client used by ChannelStore.ProbeChannel (useful for tests or custom proxies).
func (cs *ChannelStore) SetHTTPClient(c *http.Client) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if c != nil {
		cs.httpClient = c
	}
}

func (cs *ChannelStore) ensureDefaultSystemChannel() {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	const defaultID = "sys-yingce-studio"
	if _, ok := cs.channels[defaultID]; ok {
		return
	}
	cipherText, digest, _ := payment.EncryptConfigMap(cs.masterKey, "yingce_ch_"+defaultID, payment.Config{
		"apiKey": "studio-builtin-synth-key",
	})
	cs.channels[defaultID] = &ChannelRecord{
		ID:            defaultID,
		Scope:         ScopeSystem,
		Name:          "花花·影策内置多模态演练算力网关",
		ProviderID:    "*",
		BaseURL:       "local://yingce-synth",
		ExecutionMode: "local_synth",
		Enabled:       true,
		Version:       1,
		CipherText:    cipherText,
		ConfigDigest:  digest,
		UpdatedAt:     time.Now(),
	}
	_ = cs.saveLocked()
}

func (cs *ChannelStore) SaveChannel(actorUserID string, isAdmin bool, in SaveChannelInput) (*ChannelPublicView, error) {
	cs.mu.Lock()
	defer cs.mu.Unlock()

	rawScope := strings.ToLower(strings.TrimSpace(string(in.Scope)))
	scope := ScopeUser
	if rawScope == string(ScopeSystem) {
		scope = ScopeSystem
	}
	if scope == ScopeSystem && !isAdmin {
		return nil, fmt.Errorf("%w：仅管理员可配置系统级共享模型渠道", ErrChannelForbidden)
	}

	providerID := SanitizeInputText(in.ProviderID)
	if providerID == "" {
		return nil, errors.New("请选择关联的 yingce.plugin/v2 协议插件 (providerId)")
	}
	var provDesc *ProviderDescriptor
	if providerID != "*" && cs.registry != nil {
		desc, ok := cs.registry.FindProvider(providerID)
		if !ok {
			return nil, fmt.Errorf("未找到已注册的影策协议插件: %s", providerID)
		}
		provDesc = desc
		if desc.Provider.ID != "" {
			providerID = desc.Provider.ID
		}
	}

	requestedID := strings.TrimSpace(in.ID)
	var existing *ChannelRecord
	if requestedID != "" {
		existing = cs.channels[requestedID]
	}

	var chID string
	if existing != nil {
		// 1) Block non-admin from overwriting or downgrading any system channel!
		if existing.Scope == ScopeSystem && !isAdmin {
			return nil, fmt.Errorf("%w：无权修改或覆盖系统级模型渠道", ErrChannelForbidden)
		}
		// 2) Block non-owner from modifying another user's private BYOK channel!
		if existing.Scope == ScopeUser && existing.OwnerUserID != actorUserID && !isAdmin {
			return nil, fmt.Errorf("%w：无权修改他人的个人 BYOK 渠道配置", ErrChannelForbidden)
		}
		// 3) Scope is strictly immutable once created (never convert between system and user)!
		if rawScope != "" && scope != existing.Scope {
			return nil, fmt.Errorf("%w：禁止变更已有渠道的归属范围 (scope 不可在 system 与 user 间转换)", ErrChannelForbidden)
		}
		scope = existing.Scope
		chID = existing.ID
	} else {
		// New channel: always server-generate a fresh random ID, never accept client-chosen external IDs!
		for {
			candidate := "ych_" + randHex(6)
			if _, taken := cs.channels[candidate]; !taken {
				chID = candidate
				break
			}
		}
	}

	execMode := strings.ToLower(strings.TrimSpace(in.ExecutionMode))
	rawBaseURL := SanitizeInputText(in.BaseURL)
	if rawBaseURL == "" && provDesc != nil {
		rawBaseURL = SanitizeInputText(provDesc.Provider.BaseURL)
	}
	baseURL := rawBaseURL
	if execMode == "" {
		if strings.HasPrefix(strings.ToLower(baseURL), "local://") {
			execMode = "local_synth"
		} else {
			execMode = "upstream"
		}
	}

	allowLocal := IsLocalProviderID(providerID)
	if existing != nil {
		allowLocal = existing.AllowLocalEndpoint || allowLocal
	}
	if in.AllowLocalEndpoint != nil {
		allowLocal = *in.AllowLocalEndpoint
	}

	if execMode == "upstream" {
		if baseURL == "" {
			return nil, errors.New("真实上游渠道必须配置有效的 BaseURL")
		}
		normBase, nErr := NormalizeBaseURL(baseURL)
		if nErr != nil {
			return nil, nErr
		}
		baseURL = normBase
		// Always block dangerous protocols and cloud metadata SSRF; block localhost/private IPs when AllowLocalEndpoint is explicitly false
		enforceLocalCheck := in.AllowLocalEndpoint != nil && !*in.AllowLocalEndpoint
		if vErr := ValidateEndpointURL(baseURL, !enforceLocalCheck); vErr != nil {
			return nil, vErr
		}
	}

	// Anti-SSRF / Secret-Exfiltration Guard:
	// Only inherit previously encrypted secrets when updating an existing channel whose BaseURL and ProviderID are unchanged!
	mergedCreds := make(payment.Config)
	endpointChanged := false
	if existing != nil {
		oldBase := strings.TrimRight(strings.ToLower(strings.TrimSpace(existing.BaseURL)), "/")
		if normOld, err := NormalizeBaseURL(existing.BaseURL); err == nil {
			oldBase = strings.TrimRight(strings.ToLower(normOld), "/")
		}
		newBase := strings.TrimRight(strings.ToLower(strings.TrimSpace(baseURL)), "/")
		oldProv := existing.ProviderID
		if cs.registry != nil {
			oldProv = cs.registry.CanonicalProviderID(oldProv)
		}
		endpointChanged = oldBase != newBase || oldProv != providerID
		if !endpointChanged && existing.CipherText != "" {
			if prev, err := payment.DecryptConfigMap(cs.masterKey, "yingce_ch_"+existing.ID, existing.CipherText); err == nil {
				for k, v := range prev {
					mergedCreds[k] = v
				}
			}
		}
	}
	for k, v := range in.Credentials {
		cleaned := SanitizeInputText(v)
		if strings.EqualFold(k, "apiKey") || strings.EqualFold(k, "api_key") || strings.EqualFold(k, "token") {
			cleaned = CleanAPIKey(cleaned)
		}
		if cleaned == "" && mergedCreds[k] != "" {
			continue
		}
		if cleaned != "" {
			mergedCreds[k] = cleaned
		}
	}

	if execMode == "upstream" {
		authType := ""
		if provDesc != nil {
			authType = strings.ToLower(strings.TrimSpace(provDesc.Provider.Auth.Type))
		}
		if authType != "none" {
			if provDesc != nil {
				for _, f := range provDesc.ConfigFields {
					if f.Required && strings.TrimSpace(mergedCreds[f.Name]) == "" {
						if endpointChanged {
							return nil, fmt.Errorf("修改渠道 BaseURL 或协议插件时必须重新输入密钥字段 (%s)，防止原密钥泄露至新地址", f.Name)
						}
						return nil, fmt.Errorf("协议插件 %s 要求必填密钥字段: %s", provDesc.PluginID, f.Name)
					}
				}
			} else if strings.TrimSpace(mergedCreds["apiKey"]) == "" {
				if endpointChanged {
					return nil, errors.New("修改渠道 BaseURL 或协议插件时必须重新输入 API Key")
				}
				return nil, errors.New("请填写渠道 API Key")
			}
		}
	}

	cipherStr, digest, err := payment.EncryptConfigMap(cs.masterKey, "yingce_ch_"+chID, mergedCreds)
	if err != nil {
		return nil, fmt.Errorf("加密渠道配置失败: %w", err)
	}

	ver := int64(1)
	ownerID := ""
	if scope == ScopeUser {
		ownerID = actorUserID
	}
	if existing != nil {
		ver = existing.Version + 1
		if existing.OwnerUserID != "" {
			ownerID = existing.OwnerUserID
		}
	}

	name := strings.TrimSpace(in.Name)
	if name == "" {
		if provDesc != nil {
			name = provDesc.Provider.Label
		} else {
			name = providerID
		}
	}

	enabled := in.Enabled
	if in.fromJSON && !in.enabledSet {
		if existing != nil {
			enabled = existing.Enabled
		} else {
			enabled = true
		}
	}

	rec := &ChannelRecord{
		ID:                 chID,
		Scope:              scope,
		OwnerUserID:        ownerID,
		Name:               name,
		ProviderID:         providerID,
		BaseURL:            baseURL,
		ExecutionMode:      execMode,
		DefaultModel:       SanitizeInputText(in.DefaultModel),
		AllowLocalEndpoint: allowLocal,
		Enabled:            enabled,
		Version:            ver,
		CipherText:         cipherStr,
		ConfigDigest:       digest,
		UpdatedAt:          time.Now(),
	}
	cs.channels[chID] = rec
	if err := cs.saveLocked(); err != nil {
		return nil, err
	}
	return cs.toPublicViewLocked(rec), nil
}

func (cs *ChannelStore) DeleteChannel(actorUserID string, isAdmin bool, channelID string) error {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	id := strings.TrimSpace(channelID)
	if id == "sys-yingce-studio" {
		if !isAdmin {
			return fmt.Errorf("%w：仅管理员可操作系统级渠道", ErrChannelForbidden)
		}
		return errors.New("系统内置默认演练渠道不可删除，可按需停用或新增渠道")
	}
	rec, ok := cs.channels[id]
	if !ok {
		return ErrChannelNotFound
	}
	if rec.Scope == ScopeSystem && !isAdmin {
		return fmt.Errorf("%w：仅管理员可删除系统渠道", ErrChannelForbidden)
	}
	if rec.Scope == ScopeUser && rec.OwnerUserID != actorUserID && !isAdmin {
		return fmt.Errorf("%w：无权删除他人个人渠道", ErrChannelForbidden)
	}
	delete(cs.channels, id)
	return cs.saveLocked()
}

func (cs *ChannelStore) ListVisibleChannels(userID string, isAdmin bool) []*ChannelPublicView {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	var out []*ChannelPublicView
	for _, rec := range cs.channels {
		if rec.Scope == ScopeSystem || rec.OwnerUserID == userID || isAdmin {
			out = append(out, cs.toPublicViewLocked(rec))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Scope != out[j].Scope {
			return out[i].Scope == ScopeUser // user's own BYOK channels first
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// ResolveForTask picks the matching channel and decrypts credentials in memory only for the active task.
func (cs *ChannelStore) ResolveForTask(userID, explicitChannelID, providerID string) (*ChannelRecord, map[string]string, error) {
	cs.mu.RLock()
	defer cs.mu.RUnlock()

	canonReqProv := providerID
	if cs.registry != nil {
		canonReqProv = cs.registry.CanonicalProviderID(providerID)
	}
	matchProvider := func(recProv string) bool {
		if recProv == "*" {
			return true
		}
		if recProv == providerID || recProv == canonReqProv {
			return true
		}
		if cs.registry != nil && cs.registry.CanonicalProviderID(recProv) == canonReqProv {
			return true
		}
		return false
	}

	var chosen *ChannelRecord
	if strings.TrimSpace(explicitChannelID) != "" {
		rec, ok := cs.channels[strings.TrimSpace(explicitChannelID)]
		if !ok {
			return nil, nil, fmt.Errorf("%w: %s", ErrChannelNotFound, explicitChannelID)
		}
		if rec.Scope == ScopeUser && rec.OwnerUserID != userID {
			return nil, nil, fmt.Errorf("%w：无权调用他人的私有 BYOK 渠道", ErrChannelForbidden)
		}
		if !rec.Enabled {
			return nil, nil, fmt.Errorf("所选渠道 [%s] 当前已停用", rec.Name)
		}
		chosen = rec
	} else {
		// Deterministic iteration order across map entries
		ids := make([]string, 0, len(cs.channels))
		for id := range cs.channels {
			ids = append(ids, id)
		}
		sort.Strings(ids)

		// Priority 1: User's own enabled BYOK channel matching providerID (or "*")
		for _, id := range ids {
			rec := cs.channels[id]
			if rec.Enabled && rec.Scope == ScopeUser && rec.OwnerUserID == userID && matchProvider(rec.ProviderID) {
				chosen = rec
				break
			}
		}
		// Priority 2: Admin-configured system upstream channel matching providerID
		if chosen == nil {
			for _, id := range ids {
				rec := cs.channels[id]
				if rec.Enabled && rec.Scope == ScopeSystem && rec.ID != "sys-yingce-studio" && matchProvider(rec.ProviderID) {
					chosen = rec
					break
				}
			}
		}
		// Priority 3: User's own OpenAI-compatible relay/aggregator BYOK channel for text/compatible tasks
		if chosen == nil && cs.registry != nil && cs.registry.ProviderSupportsCapability(canonReqProv, CapabilityText) {
			for _, id := range ids {
				rec := cs.channels[id]
				if rec.Enabled && rec.Scope == ScopeUser && rec.OwnerUserID == userID && isOpenAICompatibleRelayProvider(rec.ProviderID) {
					chosen = rec
					break
				}
			}
		}
		// Priority 4: Built-in studio local synthesis fallback channel
		if chosen == nil {
			if fallback, ok := cs.channels["sys-yingce-studio"]; ok && fallback.Enabled {
				chosen = fallback
			}
		}
	}

	if chosen == nil {
		return nil, nil, errors.New("未找到可用的模型生成渠道，请在渠道配置中启用系统渠道或个人 BYOK 密钥")
	}

	creds, err := payment.DecryptConfigMap(cs.masterKey, "yingce_ch_"+chosen.ID, chosen.CipherText)
	if err != nil {
		return nil, nil, fmt.Errorf("解密渠道凭证失败: %w", err)
	}
	cleanCreds := make(map[string]string, len(creds))
	for k, v := range creds {
		if strings.EqualFold(k, "apiKey") || strings.EqualFold(k, "api_key") || strings.EqualFold(k, "token") {
			cleanCreds[k] = CleanAPIKey(v)
		} else {
			cleanCreds[k] = SanitizeInputText(v)
		}
	}
	cpRec := *chosen
	return &cpRec, cleanCreds, nil
}

func isOpenAICompatibleRelayProvider(providerID string) bool {
	switch strings.ToLower(strings.TrimSpace(providerID)) {
	case "newapi-chat", "chat-completion", "openai-chat-completions", "openrouter-chat", "litellm-proxy-chat", "siliconflow-chat", "a6api-chat":
		return true
	default:
		return false
	}
}

// ProbeChannel tests live connectivity either for an unsaved channel payload (pre-save verification)
// or for an already stored encrypted channel (identified by channelId, strictly obeying RBAC and secret-exfiltration guards).
func (cs *ChannelStore) ProbeChannel(ctx context.Context, actorUserID string, isAdmin bool, req ProbeChannelRequest) ProbeChannelResult {
	started := time.Now()
	cs.mu.RLock()
	client := cs.httpClient
	reg := cs.registry
	var stored *ChannelRecord
	if chID := strings.TrimSpace(req.ChannelID); chID != "" {
		if rec, ok := cs.channels[chID]; ok {
			cp := *rec
			stored = &cp
		}
	}
	cs.mu.RUnlock()

	if strings.TrimSpace(req.ChannelID) != "" && stored == nil {
		return failedProbeResult(started, req.BaseURL, "", ConnectionDiagnostic{
			Stage:           "endpoint_404",
			UpstreamMessage: ErrChannelNotFound.Error(),
			ActionableHint:  "指定的渠道 ID 不存在，请刷新渠道列表后重试",
		})
	}

	if stored != nil {
		if stored.Scope == ScopeUser && stored.OwnerUserID != actorUserID && !isAdmin {
			return failedProbeResult(started, "", "", ConnectionDiagnostic{
				Stage:           "auth",
				UpstreamMessage: ErrChannelForbidden.Error(),
				ActionableHint:  "无权探测他人的私有 BYOK 渠道",
			})
		}
		// Determine whether caller changed BaseURL (anti-exfiltration: never send stored secret to a different URL!)
		reqBaseClean := SanitizeInputText(req.BaseURL)
		baseChanged := false
		if reqBaseClean != "" {
			oldNorm, _ := NormalizeBaseURL(stored.BaseURL)
			newNorm, _ := NormalizeBaseURL(reqBaseClean)
			baseChanged = !strings.EqualFold(strings.TrimRight(oldNorm, "/"), strings.TrimRight(newNorm, "/"))
		} else {
			req.BaseURL = stored.BaseURL
		}
		if req.ProviderID == "" {
			req.ProviderID = stored.ProviderID
		}
		if req.Model == "" {
			req.Model = stored.DefaultModel
		}
		if req.AllowLocalEndpoint == nil && stored.AllowLocalEndpoint {
			v := true
			req.AllowLocalEndpoint = &v
		}
		if !baseChanged && stored.CipherText != "" {
			if prev, err := payment.DecryptConfigMap(cs.masterKey, "yingce_ch_"+stored.ID, stored.CipherText); err == nil {
				if req.Credentials == nil {
					req.Credentials = make(map[string]string)
				}
				for k, v := range prev {
					if strings.TrimSpace(req.Credentials[k]) == "" && !(strings.EqualFold(k, "apiKey") && strings.TrimSpace(req.APIKey) != "") {
						req.Credentials[k] = v
					}
				}
			}
		}
	}

	return ProbeChannel(ctx, client, reg, req)
}

func (cs *ChannelStore) toPublicViewLocked(rec *ChannelRecord) *ChannelPublicView {
	masked := make(map[string]string)
	hasSec := make(map[string]bool)
	if rec.CipherText != "" {
		if plain, err := payment.DecryptConfigMap(cs.masterKey, "yingce_ch_"+rec.ID, rec.CipherText); err == nil {
			for k, v := range plain {
				if strings.TrimSpace(v) != "" {
					masked[k] = payment.MaskSecretValue(v)
					hasSec[k] = true
				}
			}
		}
	}
	return &ChannelPublicView{
		ID:                 rec.ID,
		Scope:              rec.Scope,
		OwnerUserID:        rec.OwnerUserID,
		Name:               rec.Name,
		ProviderID:         rec.ProviderID,
		BaseURL:            rec.BaseURL,
		ExecutionMode:      rec.ExecutionMode,
		DefaultModel:       rec.DefaultModel,
		AllowLocalEndpoint: rec.AllowLocalEndpoint,
		Enabled:            rec.Enabled,
		Version:            rec.Version,
		ConfigDigest:       rec.ConfigDigest,
		MaskedSecrets:      masked,
		HasSecrets:         hasSec,
		UpdatedAt:          rec.UpdatedAt,
	}
}

func (cs *ChannelStore) load() error {
	raw, err := os.ReadFile(cs.storageFile)
	if err != nil {
		return err
	}
	var list []*ChannelRecord
	if err := json.Unmarshal(raw, &list); err != nil {
		return err
	}
	for _, r := range list {
		if r != nil && r.ID != "" {
			cs.channels[r.ID] = r
		}
	}
	return nil
}

func (cs *ChannelStore) saveLocked() error {
	list := make([]*ChannelRecord, 0, len(cs.channels))
	for _, r := range cs.channels {
		list = append(list, r)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	raw, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	tmp := cs.storageFile + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, cs.storageFile)
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
