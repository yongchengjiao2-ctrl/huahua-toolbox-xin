package cutgw

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// 接口种类，包含独立的音效任务接口。
const (
	KindSFX           = "sfx"
	KindChat          = "chat"          // /v1/chat/completions
	KindImage         = "image"         // /v1/images/generations
	KindSpeech        = "speech"        // /v1/audio/speech
	KindTranscription = "transcription" // /v1/audio/transcriptions
)

// 计价单位。
const (
	UnitCall   = "次"
	UnitKChars = "千字"
	UnitMinute = "分钟"
	UnitImage  = "张"
)

// Route 是一条第三方按次付费 API：后台录入，前端只看到 ID、名称、价格。
type Route struct {
	ManagedBinding bool `json:"managedBinding,omitempty"`
	Account
	CredentialBlocked bool     `json:"credentialBlocked,omitempty"`
	UseChannelKey     bool     `json:"useChannelKey,omitempty"`
	ChannelID         string   `json:"channelId,omitempty"`
	ID                string   `json:"id"`         // 也是调用时的 model 名，如 tts.std
	Name              string   `json:"name"`       // 前端显示名
	Capability        string   `json:"capability"` // 花花剪辑能力：copywrite / title / translate / tts / asr / cover / vision / agent
	Kind              string   `json:"kind"`
	BaseURL           string   `json:"baseUrl"` // 第三方 OpenAI 兼容地址，如 https://api.example.com/v1
	APIKey            string   `json:"apiKey,omitempty"`
	HasKey            bool     `json:"hasKey,omitempty"`
	Model             string   `json:"model"` // 上游真实模型名
	Mode              string   `json:"mode,omitempty"`
	Voice             string   `json:"voice,omitempty"`
	Provider          string   `json:"provider,omitempty"`
	BasePrice         float64  `json:"basePrice,omitempty"`
	Multiplier        float64  `json:"multiplier,omitempty"`
	Price             float64  `json:"price"` // 积分 / 单位
	Unit              string   `json:"unit"`
	Tags              []string `json:"tags,omitempty"`
	Enabled           bool     `json:"enabled"`
	Default           bool     `json:"default,omitempty"`
	Sort              int      `json:"sort,omitempty"`
}

func (r Route) priceMicros() int64 { return int64(r.Price*float64(Scale) + 0.5) }

// Store 把路由存在 dataDir/cut-gateway/routes.json，Key 用 AES-GCM 加密保存，不会再返回给任何人。
type Store struct {
	rejectMockSFX atomic.Bool
	mu            sync.RWMutex
	path          string
	aead          cipher.AEAD
	routes        []Route
	archived      map[string]bool
	inflight      map[string]int
	pendingHashes func() []string
}

// NewStore：masterKey 为空时在同目录生成一个只属于本机的密钥文件。
func NewStore(dataDir, masterKey string) (*Store, error) {
	dir := filepath.Join(dataDir, "cut-gateway")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	key, err := loadKey(dir, masterKey)
	if err != nil {
		return nil, err
	}
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, _ := cipher.NewGCM(blk)
	s := &Store{path: filepath.Join(dir, "routes.json"), aead: aead}
	s.archived = make(map[string]bool)
	s.inflight = make(map[string]int)
	if b, err := os.ReadFile(s.path); err == nil {
		var rows []routeRecord
		if err := json.Unmarshal(b, &rows); err != nil {
			return nil, fmt.Errorf("读取 %s: %w", s.path, err)
		}
		for _, row := range rows {
			if row.Archived {
				s.archived[row.ID] = true
			}
		}
		for _, row := range rows {
			if !s.archived[row.ID] {
				s.routes = append(s.routes, row.Route)
			}
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	// Legacy copies have no reliable provenance. ChannelID alone is only a grouping.
	for i := range s.routes {
		r := &s.routes[i]
		if r.AccountID != "channel:"+r.ChannelID || r.APIKey != "" {
			r.UseChannelKey = false
		}
		if r.APIKey != "" && !strings.HasPrefix(r.APIKey, "enc:") {
			r.APIKey = s.seal(r.APIKey)
		}
		if !r.UseChannelKey {
			r.Account = accountFor("route:"+r.ID, r.BaseURL, r.CredentialVersion, r.APIKey)
		}
	}
	return s, nil
}

func loadKey(dir, master string) ([]byte, error) {
	if m := strings.TrimSpace(master); m != "" {
		if b, err := hex.DecodeString(m); err == nil && len(b) >= 32 {
			return b[:32], nil
		}
		h := sha256.Sum256([]byte("huahua-cut-gateway:" + m))
		return h[:], nil
	}
	p := filepath.Join(dir, "secret.key")
	if b, err := os.ReadFile(p); err == nil && len(b) == 64 {
		return hex.DecodeString(string(b))
	}
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		return nil, err
	}
	if err := os.WriteFile(p, []byte(hex.EncodeToString(k)), 0o600); err != nil {
		return nil, err
	}
	return k, nil
}

func (s *Store) seal(plain string) string {
	if plain == "" {
		return ""
	}
	nonce := make([]byte, s.aead.NonceSize())
	_, _ = rand.Read(nonce)
	return "enc:" + base64.StdEncoding.EncodeToString(s.aead.Seal(nonce, nonce, []byte(plain), nil))
}

func (s *Store) open(sealed string) (string, error) {
	if !strings.HasPrefix(sealed, "enc:") {
		return sealed, nil
	}
	raw, err := base64.StdEncoding.DecodeString(sealed[4:])
	n := s.aead.NonceSize()
	if err != nil || len(raw) < n {
		return "", errors.New("密钥数据损坏")
	}
	out, err := s.aead.Open(nil, raw[:n], raw[n:], nil)
	if err != nil {
		return "", errors.New("密钥无法解密（主密钥变了？请在后台重新填写 Key）")
	}
	return string(out), nil
}

// Routes 返回副本，不含 Key。
func (s *Store) Routes() []Route {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Route, len(s.routes))
	var data *channelFile
	for i, r := range s.routes {
		r.HasKey = r.APIKey != ""
		if r.UseChannelKey {
			if data == nil {
				d := s.accountData()
				data = &d
			}
			c, ok := data.shared(r)
			r.Account = c.Account
			r.HasKey = ok
			r.CredentialBlocked = !ok
		}
		r.APIKey = ""
		out[i] = r
	}
	return out
}

// Resolve 找到可用路由并解密 Key：按 ID（非 A6、非音效也支持上游模型名）找，再取该种类的默认路由。
func (s *Store) Resolve(kind, model string) (Route, string, error) {
	s.mu.RLock()
	var hit *Route
	model = strings.TrimSpace(model)
	if s.archived[model] {
		s.mu.RUnlock()
		return Route{}, "", errArchived
	}
	for i := range s.routes {
		r := &s.routes[i]
		if r.Kind != kind || !r.Enabled {
			continue
		}
		if model != "" && hit == nil && kind != KindSFX && r.Provider != "a6" && r.Model == model {
			hit = r // 旧路由允许模型别名，继续查找优先级更高的精确 ID。
		}
		if model != "" && r.ID == model {
			hit = r
			break
		}
	}
	if hit == nil && model == "" && kind != KindSFX {
		for i := range s.routes {
			r := &s.routes[i]
			// 不指定服务时不落到「画面理解」「对话改片」上（它们单独计价，只给对应的请求用）
			if r.Kind == kind && r.Enabled && r.Capability != "vision" && r.Capability != "agent" && (hit == nil || r.Default) {
				hit = r
				if r.Default {
					break
				}
			}
		}
	}
	if hit == nil {
		s.mu.RUnlock()
		if model != "" {
			return Route{}, "", fmt.Errorf("没有可用的服务：%s", model)
		}
		return Route{}, "", fmt.Errorf("后台还没有开通「%s」类服务", kind)
	}
	r := *hit
	s.mu.RUnlock()
	key, err := s.routeKey(&r)
	r.APIKey = ""
	return r, key, err
}

func validKind(k string) bool {
	return k == KindSFX || k == KindChat || k == KindImage || k == KindSpeech || k == KindTranscription
}

// Upsert 新增或修改一条；APIKey 留空表示保留原来的 Key。
func (s *Store) Upsert(in Route) (Route, error) {
	return s.saveAdminRoute(in, false)
}

func (s *Store) saveAdminRoute(in Route, requireKey bool) (Route, error) {
	channelMu.Lock()
	defer channelMu.Unlock()
	in.ManagedBinding = false
	return s.saveRouteLocked(in, requireKey)
}

// Caller holds channelMu, serializing channel revisions, route selection and save.
func (s *Store) saveRouteLocked(in Route, requireKey bool) (Route, error) {
	in.ID = strings.TrimSpace(in.ID)
	if in.ID == "" || strings.ContainsAny(in.ID, " /\\?#") {
		return Route{}, errors.New("ID 只能是字母数字和 . - _")
	}
	if !validKind(in.Kind) {
		return Route{}, errors.New("kind 必须是 chat / image / speech / transcription / sfx")
	}
	in.Provider = strings.ToLower(strings.TrimSpace(in.Provider))
	if in.Provider == "a6" {
		if !(in.BasePrice > 0 && in.Multiplier > 0) || math.IsInf(in.BasePrice, 0) || math.IsInf(in.Multiplier, 0) {
			return Route{}, errors.New("A6 基价和倍率必须是有限正数")
		}
		// 按录入的十进制数相乘，避免二进制浮点误差把半微积分向下舍入。
		decimal := func(v float64) *big.Rat {
			n, _ := new(big.Rat).SetString(strconv.FormatFloat(v, 'g', -1, 64))
			return n
		}
		product := new(big.Rat).Mul(decimal(in.BasePrice), decimal(in.Multiplier))
		price, err := strconv.ParseFloat(product.FloatString(6), 64)
		if err != nil || price < 0.000001 || price > 100000 {
			return Route{}, errors.New("A6 售价须在 0.000001 到 100000 积分之间")
		}
		in.Price = price
		if in.UseChannelKey && in.BaseURL != "" && strings.TrimRight(in.BaseURL, "/") != a6Base {
			return Route{}, errors.New("A6 服务地址不匹配")
		}
		in.BaseURL = a6Base
	} else {
		u, err := url.Parse(strings.TrimSpace(in.BaseURL))
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return Route{}, errors.New("baseUrl 必须是 http(s) 地址")
		}
		in.BaseURL = strings.TrimRight(u.String(), "/")
	}
	if in.Kind == KindSFX {
		if in.Capability == "" {
			in.Capability = "sfx"
		}
		if in.Unit == "" {
			in.Unit = UnitMinute
		}
		if !validSFXRoute(in) || in.BaseURL == mockURL && s.rejectMockSFX.Load() {
			return Route{}, errors.New("音效需配置 HTTPS、模型、模式 text/video/separate 和正数分钟单价")
		}
	} else if in.Capability == "sfx" {
		return Route{}, errors.New("音效需要 sfx 类型")
	}
	if in.Price < 0 {
		return Route{}, errors.New("价格不能为负")
	}
	if in.Unit == "" {
		in.Unit = UnitCall
	}
	switch in.Unit {
	case UnitCall, UnitKChars, UnitMinute, UnitImage:
	default:
		return Route{}, errors.New("unit 只能是 次 / 千字 / 分钟 / 张")
	}
	if in.Name == "" {
		in.Name = in.ID
	}
	if in.APIKey != "" && (len(in.APIKey) > 4096 || strings.IndexFunc(in.APIKey, func(r rune) bool { return r < 33 || r > 126 }) >= 0) {
		return Route{}, errors.New("请填写不含空格的 API Key")
	}
	in.Account = Account{}
	in.CredentialBlocked = false
	if in.Enabled || in.UseChannelKey {
		data, err := readChannels(filepath.Join(filepath.Dir(s.path), "channels.json"))
		if err != nil {
			return Route{}, errors.New("无法读取模型目录")
		}
		if in.Enabled {
			if err := data.validatePublication(in); err != nil {
				return Route{}, err
			}
		}
		if in.UseChannelKey {
			c, ok := data.shared(in)
			if !ok || in.APIKey != "" {
				return Route{}, errors.New("渠道已停用、地址不匹配、密钥不可用或重复填写")
			}
			if key, err := s.open(data.Keys[c.ID]); err != nil || key == "" {
				return Route{}, errors.New("渠道密钥不可用")
			}
			in.Account = c.Account
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.archived[in.ID] {
		return Route{}, errArchived
	}
	idx := -1
	for i, r := range s.routes {
		if r.ID == in.ID {
			idx = i
		}
	}
	if idx >= 0 {
		in.ManagedBinding = s.routes[idx].ManagedBinding && in.UseChannelKey
	}
	if idx >= 0 && s.routes[idx].Provider != in.Provider {
		return Route{}, errors.New("不能跨供应商改写已有路由，请使用新 ID")
	}
	if !in.UseChannelKey {
		var version int64
		if idx >= 0 && !s.routes[idx].UseChannelKey {
			version = s.routes[idx].CredentialVersion
		}
		if in.APIKey == "" && idx >= 0 {
			old := s.routes[idx]
			if old.UseChannelKey {
				return Route{}, errors.New("切换独立账户须填写新密钥")
			}
			if old.APIKey != "" && old.BaseURL != in.BaseURL {
				return Route{}, errors.New("变更服务地址时必须重新填写密钥")
			}
			if old.Kind == KindSFX && in.Kind != KindSFX {
				return Route{}, errors.New("不能跨类型沿用音效密钥")
			}
			in.APIKey = old.APIKey
		} else if in.APIKey != "" {
			version++
			in.APIKey = s.seal(in.APIKey)
		}
		if requireKey && in.Enabled {
			if key, err := s.open(in.APIKey); err != nil || key == "" {
				return Route{}, errors.New("请先配置有效的独立密钥或引用渠道账户")
			}
		}
		if in.Kind == KindSFX && in.Enabled && in.APIKey == "" {
			return Route{}, errors.New("音效缺少密钥")
		}
		in.Account = accountFor("route:"+in.ID, in.BaseURL, version, in.APIKey)
	}
	in.HasKey = false
	before := s.routes
	s.routes = append([]Route(nil), before...)
	if in.Default {
		for i := range s.routes {
			if s.routes[i].Capability == in.Capability && (in.Kind != KindSFX || s.routes[i].Mode == in.Mode) {
				s.routes[i].Default = false
			}
		}
	}
	if idx >= 0 {
		s.routes[idx] = in
	} else {
		s.routes = append(s.routes, in)
	}
	sort.SliceStable(s.routes, func(i, j int) bool { return s.routes[i].Sort < s.routes[j].Sort })
	if err := s.saveLocked(); err != nil {
		s.routes = before
		return Route{}, err
	}
	in.HasKey, in.APIKey = in.UseChannelKey || in.APIKey != "", ""
	return in, nil
}

func (s *Store) Delete(id string) error {
	channelMu.Lock()
	defer channelMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, r := range s.routes {
		if r.ID == id {
			s.routes = append(s.routes[:i], s.routes[i+1:]...)
			return s.saveLocked()
		}
	}
	return errors.New("没有这条服务")
}

func (s *Store) saveLocked() error {
	rows := make([]routeRecord, 0, len(s.routes)+len(s.archived))
	for _, rt := range s.routes {
		rows = append(rows, routeRecord{Route: rt})
	}
	ids := make([]string, 0, len(s.archived))
	for id := range s.archived {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		rows = append(rows, routeRecord{Route: Route{ID: id}, Archived: true})
	}
	b, err := json.MarshalIndent(rows, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// Bind the cached output to one task and owner. Domain separation prevents a
// result ciphertext from being opened as a provider credential.
func (s *Store) ProtectResult(task, uid string, plain []byte) ([]byte, error) {
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return s.aead.Seal(nonce, nonce, plain, []byte("cut-result:"+task+":"+uid)), nil
}
func (s *Store) OpenResult(task, uid string, data []byte) ([]byte, error) {
	n := s.aead.NonceSize()
	if len(data) < n {
		return nil, errors.New("结果不可用")
	}
	return s.aead.Open(nil, data[:n], data[n:], []byte("cut-result:"+task+":"+uid))
}
