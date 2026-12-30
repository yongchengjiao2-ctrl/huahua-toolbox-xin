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
	Additional         bool         `json:"additional,omitempty"` // independent of the legacy fixed A6 slot
	CanvasA6           bool         `json:"canvasA6,omitempty"`
	ID                 string       `json:"id"`
	Scope              ChannelScope `json:"scope"`
	OwnerUserID        string       `json:"ownerUserId,omitempty"`
	Name               string       `json:"name"`
	ProviderID         string       `json:"providerId"`
	BaseURL            string       `json:"baseUrl"`
	ExecutionMode      string       `json:"executionMode"` // "upstream" (real HTTP) | "local_synth" (deterministic verifiable studio media)
	DefaultModel       string       `json:"defaultModel,omitempty"`
	Models             []string     `json:"models,omitempty"`
	Capabilities       []Capability `json:"capabilities,omitempty"`
	RateMultiplier     float64      `json:"rateMultiplier,omitempty"`
	AllowLocalEndpoint bool         `json:"allowLocalEndpoint,omitempty"`
	Enabled            bool         `json:"enabled"`
	Version            int64        `json:"version"`
	CipherText         string       `json:"cipherText"` // AES-256-GCM encrypted via payment.EncryptConfigMap
	ConfigDigest       string       `json:"configDigest"`
	UpdatedAt          time.Time    `json:"updatedAt"`
}

type ChannelPublicView struct {
	CanvasA6           bool              `json:"canvasA6,omitempty"`
	ID                 string            `json:"id"`
	Scope              ChannelScope      `json:"scope"`
	OwnerUserID        string            `json:"ownerUserId,omitempty"`
	Name               string            `json:"name"`
	ProviderID         string            `json:"providerId"`
	BaseURL            string            `json:"baseUrl"`
	ExecutionMode      string            `json:"executionMode"`
	DefaultModel       string            `json:"defaultModel,omitempty"`
	Models             []string          `json:"models,omitempty"`
	Capabilities       []Capability      `json:"capabilities,omitempty"`
	RateMultiplier     float64           `json:"rateMultiplier,omitempty"`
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
	Models             []string          `json:"models,omitempty"`
	Capabilities       []Capability      `json:"capabilities,omitempty"`
	RateMultiplier     float64           `json:"rateMultiplier,omitempty"`
	AllowLocalEndpoint *bool             `json:"allowLocalEndpoint,omitempty"`
	Enabled            bool              `json:"enabled"`
	Credentials        map[string]string `json:"credentials"` // e.g. {"apiKey": "sk-...", "secretKey": "..."}

	canvasA6        bool
	expectedVersion int64
	additional      bool
	copySourceID    string
	copyVersion     int64
	fromJSON        bool
	enabledSet      bool
	modelsSet       bool
	rateSet         bool
}

func splitLooseModels(raw any) []string {
	var out []string
	seen := make(map[string]bool)
	add := func(s string) {
		clean := SanitizeInputText(s)
		if clean == "" || seen[strings.ToLower(clean)] {
			return
		}
		seen[strings.ToLower(clean)] = true
		out = append(out, clean)
	}
	switch v := raw.(type) {
	case string:
		for _, part := range strings.FieldsFunc(v, func(r rune) bool {
			return r == ',' || r == ';' || r == '\n' || r == '\r' || r == '，'
		}) {
			add(part)
		}
	case []string:
		for _, item := range v {
			add(item)
		}
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok {
				add(s)
			}
		}
	}
	return out
}

func (in *SaveChannelInput) UnmarshalJSON(data []byte) error {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	// Handle flexible "models" string or array before strict struct unmarshal
	var looseModels []string
	var modelsSet bool
	if mVal, ok := raw["models"]; ok {
		modelsSet = true
		looseModels = splitLooseModels(mVal)
		delete(raw, "models")
	} else if mVal, ok := raw["supportedModels"]; ok {
		modelsSet = true
		looseModels = splitLooseModels(mVal)
	}
	cleanedData, _ := json.Marshal(raw)

	type alias SaveChannelInput
	var a alias
	if err := json.Unmarshal(cleanedData, &a); err != nil {
		return err
	}
	*in = SaveChannelInput(a)
	in.fromJSON = true
	in.modelsSet = modelsSet
	if len(looseModels) > 0 || in.modelsSet {
		in.Models = looseModels
	}

	if raw != nil {
		if _, ok := raw["enabled"]; ok {
			in.enabledSet = true
		}
		if _, ok := raw["rateMultiplier"]; ok {
			in.rateSet = true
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
	// 用户看得到的名字一律叫「花花画布」（HC-07）；旧版本存下的名字顺手改掉
	const defaultName = "花花画布内置多模态演练算力网关"
	if rec, ok := cs.channels[defaultID]; ok {
		if rec.Name == "花花·影策内置多模态演练算力网关" {
			rec.Name = defaultName
			_ = cs.saveLocked()
		}
		return
	}
	cipherText, digest, _ := payment.EncryptConfigMap(cs.masterKey, "yingce_ch_"+defaultID, payment.Config{
		"apiKey": "studio-builtin-synth-key",
	})
	cs.channels[defaultID] = &ChannelRecord{
		ID:            defaultID,
		Scope:         ScopeSystem,
		Name:          defaultName,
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

	// Official-API-Only Policy: strictly forbid any non-admin user or team leader from adding/modifying custom API channels!
	if !isAdmin {
		return nil, fmt.Errorf("%w：系统已启用官方统一算力网关管控，严禁自行接入第三方或个人 API Key，所有算力统一走花花官方渠道", ErrChannelForbidden)
	}

	rawScope := strings.ToLower(strings.TrimSpace(string(in.Scope)))
	if rawScope == string(ScopeUser) {
		return nil, fmt.Errorf("%w：系统已彻底关闭个人 BYOK 自定义渠道，仅允许平台超级管理员配置官方共享渠道 (scope=system)", ErrChannelForbidden)
	}
	scope := ScopeSystem

	providerID := SanitizeInputText(in.ProviderID)
	if providerID == "" {
		return nil, errors.New("请选择关联的 yingce.plugin/v2 协议插件 (providerId)")
	}
	var provDesc *ProviderDescriptor
	if providerID != "*" && cs.registry != nil {
		desc, ok := cs.registry.FindProvider(providerID)
		if !ok {
			return nil, fmt.Errorf("未找到已注册的协议插件: %s", providerID)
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

	if in.canvasA6 {
		if base, err := sharedChannelBase(in.BaseURL); err != nil || base != in.BaseURL || providerID != "*" || in.AllowLocalEndpoint == nil || *in.AllowLocalEndpoint {
			return nil, ErrChannelForbidden
		}
		for _, ch := range cs.channels {
			if !in.additional && ch.CanvasA6 && !ch.Additional && ch != existing {
				return nil, errors.New("A6 渠道已更改，请刷新后重试")
			}
		}
		if in.copySourceID != "" {
			src := cs.channels[in.copySourceID]
			if src == nil || !src.CanvasA6 || src.Scope != ScopeSystem || src.BaseURL != in.BaseURL || src.Version != in.copyVersion {
				return nil, errSharedChanged
			}
		}
		if (existing == nil && (in.expectedVersion != 0 || requestedID != "")) || (existing != nil && (!existing.CanvasA6 || existing.Version != in.expectedVersion)) {
			return nil, errors.New("A6 渠道已更改，请刷新后重试")
		}
	} else if existing != nil && existing.CanvasA6 {
		return nil, errors.New("请在渠道与模型页面管理此共享渠道")
	}
	var chID string
	if existing != nil {
		if existing.Scope != ScopeSystem {
			return nil, fmt.Errorf("%w：历史个人渠道已停用封存，禁止修改或激活", ErrChannelForbidden)
		}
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
	if existing != nil {
		ver = existing.Version + 1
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

	models := splitLooseModels(in.Models)
	if !in.modelsSet && in.Models == nil && existing != nil {
		models = append([]string(nil), existing.Models...)
	}
	defaultModel := SanitizeInputText(in.DefaultModel)
	if defaultModel != "" {
		hasDef := false
		for _, m := range models {
			if strings.EqualFold(m, defaultModel) {
				hasDef = true
				break
			}
		}
		if !hasDef {
			models = append([]string{defaultModel}, models...)
		}
	}

	var caps []Capability
	if len(in.Capabilities) > 0 {
		caps = append(caps, in.Capabilities...)
	} else if existing != nil && len(existing.Capabilities) > 0 {
		caps = append(caps, existing.Capabilities...)
	} else if provDesc != nil && len(provDesc.Provider.Capabilities) > 0 {
		caps = append(caps, provDesc.Provider.Capabilities...)
	}

	rateMult := in.RateMultiplier
	if !in.rateSet && existing != nil && existing.RateMultiplier > 0 {
		rateMult = existing.RateMultiplier
	}
	if rateMult <= 0 {
		rateMult = 1.0
	}
	if rateMult > 20.0 {
		rateMult = 20.0
	}

	rec := &ChannelRecord{
		ID:                 chID,
		CanvasA6:           in.canvasA6,
		Additional:         in.additional,
		Scope:              scope,
		Name:               name,
		ProviderID:         providerID,
		BaseURL:            baseURL,
		ExecutionMode:      execMode,
		DefaultModel:       defaultModel,
		Models:             models,
		Capabilities:       caps,
		RateMultiplier:     rateMult,
		AllowLocalEndpoint: allowLocal,
		Enabled:            enabled,
		Version:            ver,
		CipherText:         cipherStr,
		ConfigDigest:       digest,
		UpdatedAt:          time.Now(),
	}
	cs.channels[chID] = rec
	if err := cs.saveLocked(); err != nil {
		if existing != nil {
			cs.channels[chID] = existing
		} else {
			delete(cs.channels, chID)
		}
		return nil, err
	}
	return cs.toPublicViewForRoleLocked(rec, true), nil
}

// SetChannelEnabled toggles a system channel online/offline without requiring re-entry of encrypted credentials.
func (cs *ChannelStore) SetChannelEnabled(_ string, isAdmin bool, channelID string, enabled bool) (*ChannelPublicView, error) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if !isAdmin {
		return nil, fmt.Errorf("%w：仅平台管理员可启停官方模型渠道", ErrChannelForbidden)
	}
	rec, ok := cs.channels[strings.TrimSpace(channelID)]
	if !ok || rec.Scope != ScopeSystem {
		return nil, ErrChannelNotFound
	}
	previous := *rec
	rec.Enabled = enabled
	rec.Version++
	rec.UpdatedAt = time.Now()
	if err := cs.saveLocked(); err != nil {
		*rec = previous
		return nil, err
	}
	return cs.toPublicViewForRoleLocked(rec, true), nil
}

// ListActiveUpstreamChannels returns cloned records of enabled non-local_synth official channels.
func (cs *ChannelStore) ListActiveUpstreamChannels() []*ChannelRecord {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	var out []*ChannelRecord
	for _, rec := range cs.channels {
		if rec != nil && rec.Scope == ScopeSystem && rec.Enabled && rec.ExecutionMode != "local_synth" && rec.ID != "sys-yingce-studio" {
			cp := *rec
			cp.Models = append([]string(nil), rec.Models...)
			cp.Capabilities = append([]Capability(nil), rec.Capabilities...)
			out = append(out, &cp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (cs *ChannelStore) DeleteChannel(actorUserID string, isAdmin bool, channelID string) error {
	return cs.DeleteChannelVersion(actorUserID, isAdmin, channelID, 0)
}

func (cs *ChannelStore) DeleteChannelVersion(actorUserID string, isAdmin bool, channelID string, version int64) error {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if !isAdmin {
		return fmt.Errorf("%w：仅平台管理员可管理官方模型渠道", ErrChannelForbidden)
	}
	id := strings.TrimSpace(channelID)
	if id == "sys-yingce-studio" {
		return errors.New("系统内置默认演练渠道不可删除，可按需停用或新增官方渠道")
	}
	if _, ok := cs.channels[id]; !ok {
		return ErrChannelNotFound
	}
	previous := cs.channels[id]
	if version != 0 && previous.Version != version {
		return errSharedChanged
	}
	delete(cs.channels, id)
	if err := cs.saveLocked(); err != nil {
		cs.channels[id] = previous
		return err
	}
	return nil
}

func (cs *ChannelStore) ListVisibleChannels(_ string, isAdmin bool) []*ChannelPublicView {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	var out []*ChannelPublicView
	for _, rec := range cs.channels {
		// Official-API-Only: never expose or surface legacy ScopeUser BYOK channels!
		if rec.Scope == ScopeSystem {
			out = append(out, cs.toPublicViewForRoleLocked(rec, isAdmin))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ID == "sys-yingce-studio" {
			return false
		}
		if out[j].ID == "sys-yingce-studio" {
			return true
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// ResolveForTask picks the matching OFFICIAL ScopeSystem channel and decrypts credentials in memory only for the active task.
func (cs *ChannelStore) ResolveForTask(userID, explicitChannelID, providerID string) (*ChannelRecord, map[string]string, error) {
	return cs.ResolveForTaskWithModel(userID, explicitChannelID, providerID, "")
}

// ResolveForTaskWithModel prefers an official upstream channel explicitly supporting selectedModel, then providerID, then relay, then local_synth fallback.
func (cs *ChannelStore) ResolveForTaskWithModel(_ string, explicitChannelID, providerID, selectedModel string) (*ChannelRecord, map[string]string, error) {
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
	matchModel := func(rec *ChannelRecord, mdl string) bool {
		if mdl == "" || rec == nil {
			return false
		}
		if strings.EqualFold(strings.TrimSpace(rec.DefaultModel), mdl) {
			return true
		}
		for _, item := range rec.Models {
			if strings.EqualFold(strings.TrimSpace(item), mdl) {
				return true
			}
		}
		return false
	}

	// Once a real canvas binding exists, an unsupported model cannot silently
	// generate a mock result. This also covers the interval while it is disabled.
	managed := false
	for _, rec := range cs.channels {
		if rec.CanvasA6 && rec.Scope == ScopeSystem {
			managed = true
			break
		}
	}
	var chosen *ChannelRecord
	if strings.TrimSpace(explicitChannelID) != "" {
		rec, ok := cs.channels[strings.TrimSpace(explicitChannelID)]
		if !ok {
			return nil, nil, fmt.Errorf("%w: %s", ErrChannelNotFound, explicitChannelID)
		}
		if rec.Scope != ScopeSystem {
			return nil, nil, fmt.Errorf("%w：禁止调用非官方自定义渠道，系统已强制统一使用官方算力通道", ErrChannelForbidden)
		}
		if !rec.Enabled {
			return nil, nil, fmt.Errorf("所选官方渠道 [%s] 当前已停用", rec.Name)
		}
		if (rec.CanvasA6 && selectedModel != "" && !matchModel(rec, strings.TrimSpace(selectedModel))) || (managed && rec.ExecutionMode == "local_synth") {
			return nil, nil, errors.New("模型未启用，请联系站长检查画布渠道")
		}
		chosen = rec
	} else {
		// Deterministic iteration order across map entries
		ids := make([]string, 0, len(cs.channels))
		for id := range cs.channels {
			ids = append(ids, id)
		}
		sort.Strings(ids)

		// Priority 0: Upstream channel explicitly declaring selectedModel in DefaultModel or Models list
		if strings.TrimSpace(selectedModel) != "" {
			for _, id := range ids {
				rec := cs.channels[id]
				if rec.Enabled && rec.Scope == ScopeSystem && rec.ID != "sys-yingce-studio" && matchModel(rec, strings.TrimSpace(selectedModel)) {
					chosen = rec
					break
				}
			}
		}

		// Priority 1: Admin-configured official ScopeSystem upstream channel matching providerID
		if chosen == nil {
			for _, id := range ids {
				rec := cs.channels[id]
				if rec.Enabled && rec.Scope == ScopeSystem && rec.ID != "sys-yingce-studio" && (!rec.CanvasA6 || selectedModel == "") && matchProvider(rec.ProviderID) {
					chosen = rec
					break
				}
			}
		}
		// Priority 2: Official ScopeSystem OpenAI-compatible relay/aggregator channel for text/compatible tasks
		if chosen == nil && cs.registry != nil && cs.registry.ProviderSupportsCapability(canonReqProv, CapabilityText) {
			for _, id := range ids {
				rec := cs.channels[id]
				if rec.Enabled && rec.Scope == ScopeSystem && rec.ID != "sys-yingce-studio" && isOpenAICompatibleRelayProvider(rec.ProviderID) {
					chosen = rec
					break
				}
			}
		}
		// Priority 3: Built-in studio local synthesis fallback channel
		if chosen == nil && !managed {
			if fallback, ok := cs.channels["sys-yingce-studio"]; ok && fallback.Enabled {
				chosen = fallback
			}
		}
	}

	if chosen == nil {
		return nil, nil, errors.New("当前暂无可用的花花官方模型渠道，请联系平台管理员在后台启用官方算力通道")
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

// ProbeChannel tests live connectivity ONLY for platform admins under the Official-API-Only policy.
func (cs *ChannelStore) ProbeChannel(ctx context.Context, actorUserID string, isAdmin bool, req ProbeChannelRequest) ProbeChannelResult {
	started := time.Now()
	if !isAdmin {
		return failedProbeResult(started, "", "", ConnectionDiagnostic{
			Stage:           "auth",
			UpstreamMessage: ErrChannelForbidden.Error(),
			ActionableHint:  "系统已启用官方统一算力网关管控，仅平台管理员可在后台配置与探测模型渠道",
		})
	}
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

	if stored != nil && stored.CanvasA6 {
		result, err := cs.ConfigureSharedChannel(ctx, actorUserID, isAdmin, SharedChannelRequest{ID: stored.ID, BaseURL: stored.BaseURL, Version: stored.Version, CanvasA6Request: CanvasA6Request{Action: "check", UseStored: true}})
		if err != nil {
			return failedProbeResult(started, stored.BaseURL, "", ConnectionDiagnostic{Stage: "models_list", ActionableHint: err.Error()})
		}
		return ProbeChannelResult{Connected: true, LatencyMs: result.LatencyMs, HTTPStatus: 200, ResolvedURL: stored.BaseURL + "/models", ProbeMethod: "models_list"}
	}
	if stored != nil {
		if stored.Scope != ScopeSystem {
			return failedProbeResult(started, "", "", ConnectionDiagnostic{
				Stage:           "auth",
				UpstreamMessage: ErrChannelForbidden.Error(),
				ActionableHint:  "个人 BYOK 渠道已被系统封禁",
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

	res := ProbeChannel(ctx, client, reg, req)
	if res.Connected && stored != nil && len(res.DiscoveredModels) > 0 {
		cs.mu.Lock()
		if cur, ok := cs.channels[stored.ID]; ok {
			merged := splitLooseModels(append(append([]string(nil), cur.Models...), res.DiscoveredModels...))
			if len(merged) != len(cur.Models) {
				cur.Models = merged
				if cur.DefaultModel == "" && len(merged) > 0 {
					cur.DefaultModel = merged[0]
				}
				cur.UpdatedAt = time.Now()
				_ = cs.saveLocked()
			}
		}
		cs.mu.Unlock()
	}
	return res
}

func (cs *ChannelStore) toPublicViewForRoleLocked(rec *ChannelRecord, isAdmin bool) *ChannelPublicView {
	masked := make(map[string]string)
	hasSec := make(map[string]bool)
	if rec.CipherText != "" {
		if plain, err := payment.DecryptConfigMap(cs.masterKey, "yingce_ch_"+rec.ID, rec.CipherText); err == nil {
			for k, v := range plain {
				if strings.TrimSpace(v) != "" {
					if isAdmin {
						masked[k] = payment.MaskSecretValue(v)
					}
					hasSec[k] = true
				}
			}
		}
	}
	pubBaseURL := "official://huahua-gateway"
	var cfgDigest string
	if isAdmin {
		pubBaseURL = rec.BaseURL
		cfgDigest = rec.ConfigDigest
	}
	rateMult := rec.RateMultiplier
	if rateMult <= 0 {
		rateMult = 1.0
	}
	var caps []Capability
	if len(rec.Capabilities) > 0 {
		caps = append(caps, rec.Capabilities...)
	} else if cs.registry != nil && rec.ProviderID != "" && rec.ProviderID != "*" {
		if desc, ok := cs.registry.FindProvider(rec.ProviderID); ok {
			caps = append(caps, desc.Provider.Capabilities...)
		}
	} else if rec.ProviderID == "*" {
		caps = []Capability{CapabilityText, CapabilityImage, CapabilityVideo, CapabilityAudio}
	}
	view := &ChannelPublicView{
		CanvasA6:           rec.CanvasA6,
		ID:                 rec.ID,
		Scope:              rec.Scope,
		Name:               rec.Name,
		ProviderID:         rec.ProviderID,
		BaseURL:            pubBaseURL,
		ExecutionMode:      rec.ExecutionMode,
		DefaultModel:       rec.DefaultModel,
		Models:             append([]string(nil), rec.Models...),
		Capabilities:       caps,
		RateMultiplier:     rateMult,
		AllowLocalEndpoint: isAdmin && rec.AllowLocalEndpoint,
		Enabled:            rec.Enabled,
		Version:            rec.Version,
		ConfigDigest:       cfgDigest,
		HasSecrets:         hasSec,
		UpdatedAt:          rec.UpdatedAt,
	}
	if isAdmin && !rec.CanvasA6 && len(masked) > 0 {
		view.MaskedSecrets = masked
	}
	return view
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
