package cutgw

import (
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"huahua-toolbox/core-engine/internal/adminaccess"
)

// Channel drafts are never registered in the inference route store.
type Channel struct {
	HasSecret     bool `json:"hasSecret,omitempty"`
	ManagedModels bool `json:"managedModels,omitempty"`
	Account
	Disabled  bool              `json:"disabled,omitempty"`
	Impact    []string          `json:"impact,omitempty"`
	HasKey    bool              `json:"hasKey,omitempty"`
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	BaseURL   string            `json:"baseUrl"`
	Directory string            `json:"directory"`
	Headers   map[string]string `json:"headers"`
	Models    []ChannelModel    `json:"models"`
	Rev       int64             `json:"rev"`
}

type ChannelModel struct {
	Reusable   bool   `json:"reusable,omitempty"`
	CostMicros *int64 `json:"costMicros,omitempty"` // Optional supplier estimate in millionths of CNY per configured unit. Never a wallet price.

	ModelSpec
	Product     string             `json:"product,omitempty"`
	DisplayName string             `json:"displayName,omitempty"`
	Mode        string             `json:"mode,omitempty"`
	ID          string             `json:"id"`
	Kind        string             `json:"kind"`
	Protocol    string             `json:"protocol"`
	Capability  string             `json:"capability"`
	BasePrice   float64            `json:"basePrice"`
	Multiplier  float64            `json:"multiplier"`
	Parameters  map[string]float64 `json:"parameters"`
	IsDefault   bool               `json:"isDefault"`
}

func (m ChannelModel) compatible() bool {
	switch m.Kind {
	case "text":
		return (m.Protocol == "chat" || m.Protocol == "json") && slices.Contains([]string{"vision", "copywrite", "title", "translate", "agent"}, m.Capability)
	case "image":
		return m.Protocol == "images" && m.Capability == "cover"
	case "video":
		return m.Protocol == "video" && m.Capability == "video"
	case "audio":
		return (m.Protocol == "speech" && m.Capability == "tts") || (m.Protocol == "transcriptions" && m.Capability == "asr") || (m.Protocol == "sfx" && m.Capability == "sfx")
	}
	return false
}

var channelHeader = regexp.MustCompile(`^[A-Za-z0-9 ._()/;+:-]{1,160}$`)
var sensitiveHeader = regexp.MustCompile(`(?i)(bearer\s|basic\s|sk-|api[-_ ]?key|secret|token|authorization|[a-z0-9_-]{32,})`)

func (c *Channel) validate() error {
	c.Name = strings.TrimSpace(c.Name)
	if !routeID.MatchString(c.ID) || c.ID == "." || c.ID == ".." || c.Name == "" || len(c.Name) > 160 {
		return errors.New("请检查渠道 ID 和名称")
	}
	c.BaseURL = strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	if c.Directory == "manual" {
		u, err := url.Parse(c.BaseURL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || len(c.BaseURL) > 300 || sensitiveHeader.MatchString(u.Path) {
			return errors.New("手动渠道仅接受不含凭证和参数的 HTTPS 服务地址")
		}
	} else if providerDirectory(*c) == "" && (c.BaseURL != "https://a6api.vip/v1" && c.BaseURL != "https://api.a6api.vip/v1") || (c.Directory != "openai" && c.Directory != "gemini") {
		return errors.New("在线目录仅限登记地址，自定义 HTTPS 地址请选择手动目录")
	}
	if c.Headers == nil {
		c.Headers = map[string]string{}
	}
	for k, v := range c.Headers {
		if (k != "User-Agent" && k != "X-Client-Name") || !channelHeader.MatchString(v) || strings.TrimSpace(v) == "" || sensitiveHeader.MatchString(v) {
			return errors.New("仅支持非敏感的 User-Agent 和 X-Client-Name")
		}
	}
	if c.Models == nil {
		c.Models = []ChannelModel{}
	}
	seen := map[string]bool{}
	for i := range c.Models {
		m := &c.Models[i]
		if !a6Name.MatchString(m.ID) || seen[m.ID] {
			return errors.New("模型 ID 无效或重复")
		}
		seen[m.ID] = true
		m.suggestProtocol()
		if m.Protocol == "" {
			return errors.New("无法从模型 ID 判断协议，请在高级设置确认模型协议")
		}
		m.DisplayName = strings.TrimSpace(m.DisplayName)
		if len(m.DisplayName) > 160 || strings.ContainsAny(m.DisplayName, "\r\n") || (m.Product != "" && m.Product != "cut" && m.Product != "canvas") {
			return errors.New("请核对软件和前端显示名")
		}
		if m.Mode != "" && (m.Protocol != "sfx" || !slices.Contains([]string{"text", "video", "separate"}, m.Mode)) {
			return errors.New("音效模式无效")
		}
		if m.CostMicros != nil && (*m.CostMicros < 0 || *m.CostMicros > 1000000000000) {
			return errors.New("请核对上游参考成本")
		}
		if !m.compatible() {
			return errors.New("请检查模型类别、协议和能力的对应关系")
		}
		if err := m.describe(c.Directory); err != nil {
			return err
		}
		price := m.BasePrice * m.Multiplier
		if !(m.BasePrice > 0 && m.Multiplier > 0 && price >= 0.000001 && price <= 100000) {
			return errors.New("基础价和倍率须为正，单价范围为 0.000001 至 100000 积分")
		}
		if m.Parameters == nil {
			m.Parameters = map[string]float64{}
		}
		for k, v := range m.Parameters {
			switch k {
			case "temperature":
				if v < 0 || v > 2 {
					return errors.New("temperature 必须在 0 到 2 之间")
				}
			case "max_tokens":
				if v < 1 || v > 4096 || math.Trunc(v) != v {
					return errors.New("max_tokens 必须是 1 到 4096 的整数")
				}
			default:
				return errors.New("不支持此模型参数")
			}
		}
	}
	return nil
}

// Preserve the last revision across delete/recreate so old editors cannot overwrite a new channel.
type channelFile struct {
	RemovedFlows map[string]int64        `json:"removedFlows,omitempty"`
	Secrets      map[string]string       `json:"sealedSecrets,omitempty"`
	Health       map[string]healthRecord `json:"routeHealth,omitempty"`
	Workflows    []Workflow              `json:"workflows,omitempty"`
	Keys         map[string]string       `json:"sealedKeys,omitempty"`
	SkillDraft   *editSkillSet           `json:"skillDraft,omitempty"`
	SkillSet     *editSkillSet           `json:"skillSet,omitempty"`
	Checks       map[string]channelCheck `json:"checks,omitempty"`
	Probes       map[string]modelProbe   `json:"probes,omitempty"`
	Items        []Channel               `json:"items"`
	Deleted      map[string]int64        `json:"deleted,omitempty"`
}

var channelMu sync.Mutex

func readChannels(path string) (channelFile, error) {
	var data channelFile
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return channelFile{Items: []Channel{}}, nil
	}
	if err != nil {
		return data, err
	}
	defer f.Close()
	d := json.NewDecoder(f)
	d.DisallowUnknownFields()
	if d.Decode(&data) != nil || data.Items == nil || d.Decode(new(any)) != io.EOF {
		return data, errors.New("invalid channel file")
	}
	seen := map[string]bool{}
	for i := range data.Items {
		c := &data.Items[i]
		if c.Rev < 1 || seen[c.ID] || c.validate() != nil {
			return data, errors.New("invalid stored channel")
		}
		seen[c.ID] = true
		c.Account = accountFor("channel:"+c.ID, c.BaseURL, c.CredentialVersion, data.Keys[c.ID])
		c.Impact = nil
		c.ManagedModels = c.ManagedModels || len(c.Models) > 0
		c.applyDirectory(data.Checks[c.ID])
	}
	return data, nil
}

func saveChannels(path string, data channelFile) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".channels-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(data)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func (g *Gateway) channels(w http.ResponseWriter, r *http.Request, p string) {
	w.Header().Set("Cache-Control", "no-store")
	var input struct {
		Channel
		Credential  string `json:"credential,omitempty"`
		Secret      string `json:"secretKey,omitempty"`
		ClearSecret bool   `json:"clearSecret,omitempty"`
		ClearKey    bool   `json:"clearKey,omitempty"`
	}
	switch {
	case r.Method == http.MethodPost && strings.HasPrefix(p, "/channels/") && strings.HasSuffix(p, "/test"):
		id := strings.TrimSuffix(strings.TrimPrefix(p, "/channels/"), "/test")
		g.testChannel(w, r, id, a6Client())
		return
	case r.Method == http.MethodPost && strings.HasPrefix(p, "/channels/") && strings.HasSuffix(p, "/probe"):
		g.probeModel(w, r, strings.TrimSuffix(strings.TrimPrefix(p, "/channels/"), "/probe"))
		return
	case p == "/channels" && r.Method == http.MethodGet:
	case p == "/channels" && r.Method == http.MethodPut:
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20))
		d.DisallowUnknownFields()
		if d.Decode(&input) != nil || d.Decode(new(any)) != io.EOF {
			apiError(w, 400, "invalid_channel", "渠道格式错误或包含不允许的字段")
			return
		}
		input.Credential = strings.TrimSpace(input.Credential)
		if input.Credential != "" && (input.ClearKey || len(input.Credential) > 4096 || strings.IndexFunc(input.Credential, func(r rune) bool { return r < 33 || r > 126 }) >= 0) {
			apiError(w, 400, "invalid_key", "请填写不含空格的 API Key，不需要 Bearer 前缀")
			return
		}
		input.Secret = strings.TrimSpace(input.Secret)
		if input.Secret != "" && (input.ClearSecret || input.ClearKey || input.Directory != "manual" || len(input.Secret) > 4096 || strings.IndexFunc(input.Secret, func(r rune) bool { return r < 33 || r > 126 }) >= 0) {
			apiError(w, 400, "invalid_secret", "请核对独立签名密钥和渠道类型")
			return
		}
		input.HasSecret = false
		input.HasKey = false
		if err := input.validate(); err != nil {
			apiError(w, 400, "invalid_channel", err.Error())
			return
		}
		if !externalChannel(input.BaseURL) {
			apiError(w, 400, "invalid_channel", "请填写外部 HTTPS 地址，不允许本机、内网或保留地址")
			return
		}
	case strings.HasPrefix(p, "/channels/") && r.Method == http.MethodDelete:
		if raw := r.URL.Query().Get("rev"); raw != "" {
			n, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || n < 1 {
				apiError(w, 400, "revision", "版本无效")
				return
			}
			input.Rev = n
		}
		input.ID = strings.TrimPrefix(p, "/channels/")
		if !routeID.MatchString(input.ID) {
			http.NotFound(w, r)
			return
		}
	default:
		apiError(w, 405, "method_not_allowed", "不支持此操作")
		return
	}
	status, result := g.channelSave(r.Method, input.Channel, input.Credential, input.ClearKey, input.Secret, input.ClearSecret)
	if status != 200 {
		apiError(w, status, "channel_error", result.(string))
		return
	}
	if saved, ok := result.(Channel); ok {
		adminaccess.RevisionDiff(r, input.Rev, saved.Rev)
	}
	writeJSON(w, 200, result)
}

// Serialize read/compare/replace, without holding the lock during network I/O.
func (g *Gateway) channelTransaction(method string, input Channel, credential string, clearKey bool) (int, any) {
	return g.channelSave(method, input, credential, clearKey, "", false)
}
func (g *Gateway) channelSave(method string, input Channel, credential string, clearKey bool, secret string, clearSecret bool) (int, any) {
	if method == http.MethodDelete && g.releases != nil {
		var code int
		var result any
		err := g.releases.WithRelease(func() error {
			code, result = g.channelMutation(method, input, credential, clearKey, secret, clearSecret)
			return nil
		})
		if err != nil {
			return 409, "请刷新并核对发布引用"
		}
		return code, result
	}
	return g.channelMutation(method, input, credential, clearKey, secret, clearSecret)
}

func (g *Gateway) channelMutation(method string, input Channel, credential string, clearKey bool, secret string, clearSecret bool) (int, any) {
	channelMu.Lock()
	defer channelMu.Unlock()
	path := filepath.Join(filepath.Dir(g.store.path), "channels.json")
	data, err := readChannels(path)
	if err != nil {
		return 500, "无法读取渠道草稿，已保留原文件"
	}
	refs := g.store.channelReferences()
	if method == http.MethodGet {
		for i, c := range data.Items {
			data.Items[i].Impact = refs[c.ID]
			data.Items[i].HasKey = data.Keys[c.ID] != ""
			data.Items[i].HasSecret = data.Secrets[c.ID] != ""
		}
		if data.Checks == nil {
			data.Checks = map[string]channelCheck{}
		}
		probes := map[string]modelProbe{}
		for _, c := range data.Items {
			for _, m := range c.Models {
				if v, ok := data.probeOf(c.ID, m.ID); ok {
					probes[probeKey(c.ID, m.ID)] = v
				}
			}
		}
		return 200, map[string]any{"probes": probes, "items": data.Items, "locked": true, "billingLocked": g.opt.Locked, "readOnly": g.MCPOnly(), "checks": data.Checks}
	}
	i := slices.IndexFunc(data.Items, func(c Channel) bool { return c.ID == input.ID })
	var result any
	if method == http.MethodDelete {
		if i < 0 {
			return 404, "渠道不存在"
		}
		if input.Rev > 0 && data.Items[i].Rev != input.Rev {
			return 409, "渠道已更新，请刷新后删除"
		}
		if err := g.validateRemoval(data, input.ID); err != nil {
			return 409, err.Error()
		}
		if data.Deleted == nil {
			data.Deleted = map[string]int64{}
		}
		for _, set := range []*editSkillSet{data.SkillSet, data.SkillDraft} {
			if set == nil {
				continue
			}
			for _, item := range set.Skills {
				if item.ChannelID == input.ID {
					return 409, "请先将此渠道的剪辑 Skill 转移或删除"
				}
			}
		}
		return g.removeChannel(path, data, i)
	} else {
		if (i < 0 && input.Rev != 0) || (i >= 0 && input.Rev != data.Items[i].Rev) {
			return 409, "渠道已变更，请刷新后重试"
		}
		if input.Impact != nil && !slices.Equal(input.Impact, refs[input.ID]) {
			return 409, "账户引用已变更，请刷新后核对影响范围"
		}
		input.Impact = nil
		var version int64
		if i >= 0 {
			version = data.Items[i].CredentialVersion
			if data.Items[i].BaseURL != input.BaseURL && len(refs[input.ID]) > 0 {
				return 409, "请先解除渠道账户引用再更换地址"
			}
		}
		switch {
		case clearKey:
			delete(data.Keys, input.ID)
			delete(data.Secrets, input.ID)
		case credential != "":
			if data.Keys == nil {
				data.Keys = map[string]string{}
			}
			data.Keys[input.ID] = g.store.seal(credential)
		case i >= 0 && data.Keys[input.ID] != "" && data.Items[i].BaseURL != input.BaseURL:
			return 400, "更换服务地址时请重新输入 API Key 或清除原密钥"
		}
		switch {
		case clearSecret:
			delete(data.Secrets, input.ID)
		case secret != "":
			if data.Keys[input.ID] == "" {
				return 400, "保存签名密钥前请先配置 API Key"
			}
			if data.Secrets == nil {
				data.Secrets = map[string]string{}
			}
			data.Secrets[input.ID] = g.store.seal(secret)
		case i >= 0 && data.Secrets[input.ID] != "" && (input.BaseURL != data.Items[i].BaseURL || input.Directory != data.Items[i].Directory):
			return 400, "更换地址或目录类型前请更换或清除签名密钥"
		}
		if credential != "" || clearKey || clearSecret || secret != "" {
			version++
		}
		input.ManagedModels = len(input.Models) > 0
		if i >= 0 {
			old := data.Items[i]
			input.ManagedModels = input.ManagedModels || old.ManagedModels
			if old.BaseURL != input.BaseURL || old.Directory != input.Directory {
				delete(data.Checks, input.ID)
			} else {
				// A stale client must not turn a missing directory entry into a manual one.
				previous := map[string]string{}
				for _, m := range old.Models {
					previous[m.ID] = m.Source
				}
				for j, m := range input.Models {
					if previous[m.ID] == "directory" && m.Source != "directory" {
						return 409, "目录模型不能直接变更来源，请刷新后重新选择"
					}
					if previous[m.ID] == "manual" && m.Source == "legacy" {
						input.Models[j].Source = "manual"
					}
				}
			}
		}
		input.applyDirectory(data.Checks[input.ID])
		input.Account = accountFor("channel:"+input.ID, input.BaseURL, version, data.Keys[input.ID])
		if i < 0 {
			input.Rev = data.Deleted[input.ID] + 1
			delete(data.Deleted, input.ID)
			data.Items = append(data.Items, input)
		} else {
			if check, ok := data.Checks[input.ID]; ok {
				keep := map[string]bool{}
				for _, m := range input.Models {
					keep[m.ID] = true
				}
				check.Models = slices.DeleteFunc(check.Models, func(v priceCheck) bool { return !keep[v.ID] })
				data.Checks[input.ID] = check
			}
			input.Rev++
			data.Items[i] = input
		}
		input.HasKey = data.Keys[input.ID] != ""
		input.HasSecret = data.Secrets[input.ID] != ""
		input.Impact = refs[input.ID]
		result = input
	}
	if saveChannels(path, data) != nil {
		return 500, "无法保存渠道草稿"
	}
	return 200, result
}
