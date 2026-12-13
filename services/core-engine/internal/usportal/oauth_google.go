package usportal

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/licensing"
	"huahua-toolbox/core-engine/internal/payment"
)

const (
	defaultGoogleAuthURL      = "https://accounts.google.com/o/oauth2/v2/auth"
	defaultGoogleTokenURL     = "https://oauth2.googleapis.com/token"
	defaultGoogleUserInfoURL  = "https://openidconnect.googleapis.com/v1/userinfo"
	defaultGoogleTokenInfoURL = "https://oauth2.googleapis.com/tokeninfo"

	googleOAuthStateTTL  = 10 * time.Minute
	oauthExchangeCodeTTL = 60 * time.Second
)

var reSimpleEmail = regexp.MustCompile(`^[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}$`)
var reUsernameCleanup = regexp.MustCompile(`[^a-zA-Z0-9_.-]+`)

// =============================================================================
// Encrypted Runtime OAuth Settings (WeChat Open Platform + Google OAuth 2.0)
// =============================================================================

type oauthPersistedState struct {
	UpdatedBy    string    `json:"updatedBy,omitempty"`
	UpdatedAt    time.Time `json:"updatedAt,omitempty"`
	HasOverride  bool      `json:"hasOverride"`
	WeChatCipher string    `json:"wechatCipher,omitempty"`
	GoogleCipher string    `json:"googleCipher,omitempty"`
}

type oauthRuntimeValues struct {
	WeChatEnabled     bool
	WeChatEnabledSet  bool
	WeChatAppID       string
	WeChatAppSecret   string
	WeChatRedirectURI string
	WeChatDevMock     bool
	WeChatDevMockSet  bool

	GoogleEnabled      bool
	GoogleEnabledSet   bool
	GoogleClientID     string
	GoogleClientSecret string
	GoogleRedirectURI  string
}

type oauthConfigStore struct {
	mu          sync.RWMutex
	storageFile string
	masterKey   []byte
	persisted   oauthPersistedState
	values      oauthRuntimeValues
}

func newOAuthConfigStore(dataDir string) (*oauthConfigStore, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	masterKey, err := payment.LoadOrCreateMasterKey(dataDir)
	if err != nil {
		return nil, err
	}
	st := &oauthConfigStore{
		storageFile: filepath.Join(dataDir, "usportal_oauth_v6.json"),
		masterKey:   masterKey,
	}
	_ = st.load()
	return st, nil
}

func (o *oauthConfigStore) load() error {
	raw, err := os.ReadFile(o.storageFile)
	if err != nil {
		return err
	}
	var p oauthPersistedState
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	var vals oauthRuntimeValues
	if p.WeChatCipher != "" {
		if m, err := payment.DecryptConfigMap(o.masterKey, "usportal_wechat_oauth", p.WeChatCipher); err == nil {
			vals.WeChatAppID = strings.TrimSpace(m["appId"])
			vals.WeChatAppSecret = strings.TrimSpace(m["appSecret"])
			vals.WeChatRedirectURI = strings.TrimSpace(m["redirectUri"])
			if v, ok := m["enabled"]; ok && v != "" {
				vals.WeChatEnabledSet = true
				vals.WeChatEnabled = v == "true" || v == "1"
			}
			if v, ok := m["devMock"]; ok && v != "" {
				vals.WeChatDevMockSet = true
				vals.WeChatDevMock = v == "true" || v == "1"
			}
		}
	}
	if p.GoogleCipher != "" {
		if m, err := payment.DecryptConfigMap(o.masterKey, "usportal_google_oauth", p.GoogleCipher); err == nil {
			vals.GoogleClientID = strings.TrimSpace(m["clientId"])
			vals.GoogleClientSecret = strings.TrimSpace(m["clientSecret"])
			vals.GoogleRedirectURI = strings.TrimSpace(m["redirectUri"])
			if v, ok := m["enabled"]; ok && v != "" {
				vals.GoogleEnabledSet = true
				vals.GoogleEnabled = v == "true" || v == "1"
			}
		}
	}
	o.mu.Lock()
	o.persisted = p
	o.values = vals
	o.mu.Unlock()
	return nil
}

func (o *oauthConfigStore) saveLocked() error {
	wxMap := payment.Config{
		"appId":       o.values.WeChatAppID,
		"appSecret":   o.values.WeChatAppSecret,
		"redirectUri": o.values.WeChatRedirectURI,
	}
	if o.values.WeChatEnabledSet {
		wxMap["enabled"] = strconv.FormatBool(o.values.WeChatEnabled)
	}
	if o.values.WeChatDevMockSet {
		wxMap["devMock"] = strconv.FormatBool(o.values.WeChatDevMock)
	}
	wxCipher, _, err := payment.EncryptConfigMap(o.masterKey, "usportal_wechat_oauth", wxMap)
	if err != nil {
		return err
	}

	gMap := payment.Config{
		"clientId":     o.values.GoogleClientID,
		"clientSecret": o.values.GoogleClientSecret,
		"redirectUri":  o.values.GoogleRedirectURI,
	}
	if o.values.GoogleEnabledSet {
		gMap["enabled"] = strconv.FormatBool(o.values.GoogleEnabled)
	}
	gCipher, _, err := payment.EncryptConfigMap(o.masterKey, "usportal_google_oauth", gMap)
	if err != nil {
		return err
	}

	o.persisted.HasOverride = true
	o.persisted.WeChatCipher = wxCipher
	o.persisted.GoogleCipher = gCipher

	raw, err := json.MarshalIndent(o.persisted, "", "  ")
	if err != nil {
		return err
	}
	tmp := o.storageFile + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, o.storageFile)
}

// EffectiveWeChatConfig holds merged runtime WeChat OAuth settings (admin override -> env fallback).
type EffectiveWeChatConfig struct {
	Enabled              bool
	AppID                string
	AppSecret            string
	RedirectURI          string
	EffectiveRedirectURI string
	DevMock              bool
	Configured           bool
	Source               string // "admin" | "env" | "unconfigured"
}

// EffectiveGoogleConfig holds merged runtime Google OAuth settings (admin override -> env fallback).
type EffectiveGoogleConfig struct {
	Enabled              bool
	ClientID             string
	ClientSecret         string
	RedirectURI          string
	EffectiveRedirectURI string
	Configured           bool
	Source               string // "admin" | "env" | "unconfigured"
}

func (s *Service) effectiveWeChatConfig(publicOrigin string) EffectiveWeChatConfig {
	origin := strings.TrimRight(strings.TrimSpace(publicOrigin), "/")
	if origin == "" {
		origin = strings.TrimRight(strings.TrimSpace(s.cfg.PublicURL), "/")
	}
	if origin == "" {
		origin = "http://127.0.0.1:8080"
	}

	out := EffectiveWeChatConfig{
		AppID:       strings.TrimSpace(s.cfg.WeChatAppID),
		AppSecret:   strings.TrimSpace(s.cfg.WeChatAppSecret),
		RedirectURI: strings.TrimSpace(s.cfg.WeChatRedirectURI),
		DevMock:     s.cfg.WeChatDevMock,
		Enabled:     strings.TrimSpace(s.cfg.WeChatAppID) != "",
		Source:      "unconfigured",
	}
	if out.AppID != "" {
		out.Source = "env"
	}

	if s.oauthCfg != nil {
		s.oauthCfg.mu.RLock()
		v := s.oauthCfg.values
		hasOv := s.oauthCfg.persisted.HasOverride
		s.oauthCfg.mu.RUnlock()
		if hasOv {
			if v.WeChatAppID != "" {
				out.AppID = v.WeChatAppID
				out.Source = "admin"
			}
			if v.WeChatAppSecret != "" {
				out.AppSecret = v.WeChatAppSecret
				out.Source = "admin"
			}
			if v.WeChatRedirectURI != "" {
				out.RedirectURI = v.WeChatRedirectURI
			}
			if v.WeChatDevMockSet {
				out.DevMock = v.WeChatDevMock
			}
			if v.WeChatEnabledSet {
				out.Enabled = v.WeChatEnabled
			} else if out.AppID != "" {
				out.Enabled = true
			}
		}
	}

	out.Configured = out.AppID != "" && out.AppSecret != ""
	out.EffectiveRedirectURI = out.RedirectURI
	if out.EffectiveRedirectURI == "" {
		out.EffectiveRedirectURI = origin + "/api/v1/portal/auth/wechat/callback"
	}
	return out
}

func (s *Service) effectiveGoogleConfig(publicOrigin string) EffectiveGoogleConfig {
	origin := strings.TrimRight(strings.TrimSpace(publicOrigin), "/")
	if origin == "" {
		origin = strings.TrimRight(strings.TrimSpace(s.cfg.PublicURL), "/")
	}
	if origin == "" {
		origin = "http://127.0.0.1:8080"
	}

	out := EffectiveGoogleConfig{
		ClientID:     strings.TrimSpace(s.cfg.GoogleClientID),
		ClientSecret: strings.TrimSpace(s.cfg.GoogleClientSecret),
		RedirectURI:  strings.TrimSpace(s.cfg.GoogleRedirectURI),
		Enabled:      strings.TrimSpace(s.cfg.GoogleClientID) != "" && strings.TrimSpace(s.cfg.GoogleClientSecret) != "",
		Source:       "unconfigured",
	}
	if out.ClientID != "" {
		out.Source = "env"
	}

	if s.oauthCfg != nil {
		s.oauthCfg.mu.RLock()
		v := s.oauthCfg.values
		hasOv := s.oauthCfg.persisted.HasOverride
		s.oauthCfg.mu.RUnlock()
		if hasOv {
			if v.GoogleClientID != "" {
				out.ClientID = v.GoogleClientID
				out.Source = "admin"
			}
			if v.GoogleClientSecret != "" {
				out.ClientSecret = v.GoogleClientSecret
				out.Source = "admin"
			}
			if v.GoogleRedirectURI != "" {
				out.RedirectURI = v.GoogleRedirectURI
			}
			if v.GoogleEnabledSet {
				out.Enabled = v.GoogleEnabled
			} else if out.ClientID != "" && out.ClientSecret != "" {
				out.Enabled = true
			}
		}
	}

	out.Configured = out.ClientID != "" && out.ClientSecret != ""
	out.EffectiveRedirectURI = out.RedirectURI
	if out.EffectiveRedirectURI == "" {
		out.EffectiveRedirectURI = origin + "/api/v1/portal/auth/google/callback"
	}
	return out
}

// =============================================================================
// Admin OAuth Config API: GET / PUT /api/v1/portal/admin/oauth-config
// =============================================================================

type AdminOAuthConfigUpdateRequest struct {
	WeChat *struct {
		Enabled     *bool   `json:"enabled"`
		AppID       *string `json:"appId"`
		AppSecret   *string `json:"appSecret"`
		RedirectURI *string `json:"redirectUri"`
		DevMock     *bool   `json:"devMock"`
		ClearSecret bool    `json:"clearSecret"`
	} `json:"wechat"`
	Google *struct {
		Enabled      *bool   `json:"enabled"`
		ClientID     *string `json:"clientId"`
		ClientSecret *string `json:"clientSecret"`
		RedirectURI  *string `json:"redirectUri"`
		ClearSecret  bool    `json:"clearSecret"`
	} `json:"google"`
}

func (s *Service) buildAdminOAuthView(publicOrigin string) map[string]any {
	origin := strings.TrimRight(strings.TrimSpace(publicOrigin), "/")
	if origin == "" {
		origin = strings.TrimRight(strings.TrimSpace(s.cfg.PublicURL), "/")
	}
	wx := s.effectiveWeChatConfig(origin)
	gg := s.effectiveGoogleConfig(origin)

	var updatedBy string
	var updatedAt *time.Time
	if s.oauthCfg != nil {
		s.oauthCfg.mu.RLock()
		updatedBy = s.oauthCfg.persisted.UpdatedBy
		if !s.oauthCfg.persisted.UpdatedAt.IsZero() {
			t := s.oauthCfg.persisted.UpdatedAt
			updatedAt = &t
		}
		s.oauthCfg.mu.RUnlock()
	}

	return map[string]any{
		"ok":           true,
		"publicOrigin": origin,
		"updatedBy":    updatedBy,
		"updatedAt":    updatedAt,
		"wechat": map[string]any{
			"enabled":              wx.Enabled,
			"appId":                wx.AppID,
			"hasSecret":            wx.AppSecret != "",
			"secretMasked":         payment.MaskSecretValue(wx.AppSecret),
			"redirectUri":          wx.RedirectURI,
			"effectiveRedirectUri": wx.EffectiveRedirectURI,
			"devMock":              wx.DevMock,
			"configured":           wx.Configured,
			"officialReady":        wx.Enabled && wx.Configured,
			"source":               wx.Source,
		},
		"google": map[string]any{
			"enabled":              gg.Enabled,
			"clientId":             gg.ClientID,
			"hasSecret":            gg.ClientSecret != "",
			"secretMasked":         payment.MaskSecretValue(gg.ClientSecret),
			"redirectUri":          gg.RedirectURI,
			"effectiveRedirectUri": gg.EffectiveRedirectURI,
			"jsOrigin":             origin,
			"configured":           gg.Configured,
			"ready":                gg.Enabled && gg.Configured,
			"source":               gg.Source,
		},
	}
}

func (s *Service) handleAdminOAuthConfig(w http.ResponseWriter, r *http.Request) {
	adminUser, err := s.requireAdmin(r)
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	origin := s.resolvePublicOrigin(r)

	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, s.buildAdminOAuthView(origin))
		return

	case http.MethodPut, http.MethodPost:
		var req AdminOAuthConfigUpdateRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "OAuth 配置 JSON 格式无效", nil))
			return
		}
		if s.oauthCfg == nil {
			writePortalErr(w, newPortalError(http.StatusInternalServerError, ErrCodeInvalidRequest, "OAuth 加密配置存储未初始化", nil))
			return
		}
		if req.WeChat != nil && req.WeChat.RedirectURI != nil {
			if err := validateSafeOAuthRedirectURI(*req.WeChat.RedirectURI); err != nil {
				writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "微信回调地址 "+err.Error(), nil))
				return
			}
		}
		if req.Google != nil && req.Google.RedirectURI != nil {
			if err := validateSafeOAuthRedirectURI(*req.Google.RedirectURI); err != nil {
				writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "Google 回调地址 "+err.Error(), nil))
				return
			}
		}

		s.oauthCfg.mu.Lock()
		if req.WeChat != nil {
			if req.WeChat.AppID != nil {
				s.oauthCfg.values.WeChatAppID = strings.TrimSpace(*req.WeChat.AppID)
			}
			if req.WeChat.ClearSecret {
				s.oauthCfg.values.WeChatAppSecret = ""
			} else if req.WeChat.AppSecret != nil {
				sec := strings.TrimSpace(*req.WeChat.AppSecret)
				if sec != "" && sec != payment.KeepExistingSecretToken {
					s.oauthCfg.values.WeChatAppSecret = sec
				}
			}
			if req.WeChat.RedirectURI != nil {
				s.oauthCfg.values.WeChatRedirectURI = strings.TrimSpace(*req.WeChat.RedirectURI)
			}
			if req.WeChat.Enabled != nil {
				s.oauthCfg.values.WeChatEnabled = *req.WeChat.Enabled
				s.oauthCfg.values.WeChatEnabledSet = true
			}
			if req.WeChat.DevMock != nil {
				s.oauthCfg.values.WeChatDevMock = *req.WeChat.DevMock
				s.oauthCfg.values.WeChatDevMockSet = true
			}
		}
		if req.Google != nil {
			if req.Google.ClientID != nil {
				s.oauthCfg.values.GoogleClientID = strings.TrimSpace(*req.Google.ClientID)
			}
			if req.Google.ClearSecret {
				s.oauthCfg.values.GoogleClientSecret = ""
			} else if req.Google.ClientSecret != nil {
				sec := strings.TrimSpace(*req.Google.ClientSecret)
				if sec != "" && sec != payment.KeepExistingSecretToken {
					s.oauthCfg.values.GoogleClientSecret = sec
				}
			}
			if req.Google.RedirectURI != nil {
				s.oauthCfg.values.GoogleRedirectURI = strings.TrimSpace(*req.Google.RedirectURI)
			}
			if req.Google.Enabled != nil {
				s.oauthCfg.values.GoogleEnabled = *req.Google.Enabled
				s.oauthCfg.values.GoogleEnabledSet = true
			}
		}
		s.oauthCfg.persisted.UpdatedBy = adminUser.Username
		s.oauthCfg.persisted.UpdatedAt = s.now()
		saveErr := s.oauthCfg.saveLocked()
		s.oauthCfg.mu.Unlock()

		if saveErr != nil {
			writeAnyErr(w, saveErr)
			return
		}
		writeJSON(w, http.StatusOK, s.buildAdminOAuthView(origin))
		return

	default:
		writePortalErr(w, newPortalError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET/PUT/POST 请求", nil))
	}
}

func validateSafeOAuthRedirectURI(raw string) error {
	v := strings.TrimSpace(raw)
	if v == "" {
		return nil
	}
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || strings.TrimSpace(u.Host) == "" {
		return fmt.Errorf("必须为完整的 http:// 或 https:// 回调地址（留空将自动按当前域名派生）")
	}
	return nil
}

// =============================================================================
// Google OAuth 2.0 State & One-Time Exchange Tickets
// =============================================================================

type googleOAuthState struct {
	State       string
	ReturnTo    string
	Mode        string // "popup" | "redirect" | "desktop"
	Origin      string
	PollKey     string // desktop：客户端轮询取回登录票据用
	RedirectURI string
	MachineID   string
	ExpiresAt   time.Time
}

type oauthExchangeTicket struct {
	Code      string
	Provider  string
	Response  *AuthSuccessResponse
	Wallet    map[string]any
	ExpiresAt time.Time
}

type GoogleUserProfile struct {
	Sub           string
	Email         string
	EmailVerified bool
	Name          string
	Picture       string
}

func (s *Service) saveGoogleState(st *googleOAuthState) {
	now := s.now()
	s.oauthFlowMu.Lock()
	defer s.oauthFlowMu.Unlock()
	if s.googleStates == nil {
		s.googleStates = make(map[string]*googleOAuthState)
	}
	for k, item := range s.googleStates {
		if !now.Before(item.ExpiresAt) {
			delete(s.googleStates, k)
		}
	}
	s.googleStates[st.State] = st
}

func (s *Service) consumeGoogleState(state string) (*googleOAuthState, bool) {
	key := strings.TrimSpace(state)
	if key == "" {
		return nil, false
	}
	now := s.now()
	s.oauthFlowMu.Lock()
	defer s.oauthFlowMu.Unlock()
	st, ok := s.googleStates[key]
	if !ok || st == nil {
		return nil, false
	}
	delete(s.googleStates, key)
	if !now.Before(st.ExpiresAt) {
		return nil, false
	}
	return st, true
}

func (s *Service) createOAuthExchangeTicket(provider string, resp *AuthSuccessResponse, wallet map[string]any) string {
	now := s.now()
	code := "oauth_" + randHex(24)
	s.oauthFlowMu.Lock()
	defer s.oauthFlowMu.Unlock()
	if s.oauthTickets == nil {
		s.oauthTickets = make(map[string]*oauthExchangeTicket)
	}
	for k, item := range s.oauthTickets {
		if !now.Before(item.ExpiresAt) {
			delete(s.oauthTickets, k)
		}
	}
	s.oauthTickets[code] = &oauthExchangeTicket{
		Code:      code,
		Provider:  provider,
		Response:  resp,
		Wallet:    wallet,
		ExpiresAt: now.Add(oauthExchangeCodeTTL),
	}
	return code
}

func (s *Service) consumeOAuthExchangeTicket(code string) (*oauthExchangeTicket, bool) {
	key := strings.TrimSpace(code)
	if key == "" {
		return nil, false
	}
	now := s.now()
	s.oauthFlowMu.Lock()
	defer s.oauthFlowMu.Unlock()
	t, ok := s.oauthTickets[key]
	if !ok || t == nil {
		return nil, false
	}
	delete(s.oauthTickets, key)
	if !now.Before(t.ExpiresAt) {
		return nil, false
	}
	return t, true
}

// sanitizeRelativeReturnPath strictly guarantees an internal single-slash path (/website/ or /portal)
// to eliminate open-redirect vulnerabilities.
func sanitizeRelativeReturnPath(raw, fallback string) string {
	v := strings.TrimSpace(raw)
	if v == "" {
		return fallback
	}
	if !strings.HasPrefix(v, "/") || strings.HasPrefix(v, "//") || strings.HasPrefix(v, "/\\") {
		return fallback
	}
	for _, r := range v {
		if r < 0x20 || r == 0x7f || r == '\\' {
			return fallback
		}
	}
	// Strip any fragment or query from returnTo so callback can append cleanly
	if idx := strings.IndexAny(v, "?#"); idx >= 0 {
		v = v[:idx]
	}
	if v == "" {
		return fallback
	}
	return v
}

// =============================================================================
// Google OAuth 2.0 HTTP Handlers (Start / Callback / One-Tap / Code Exchange)
// =============================================================================

func (s *Service) handleGoogleStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writePortalErr(w, newPortalError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET 请求", nil))
		return
	}
	origin := s.resolvePublicOrigin(r)
	gCfg := s.effectiveGoogleConfig(origin)
	returnTo := sanitizeRelativeReturnPath(r.URL.Query().Get("returnTo"), "/website/")
	mode := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("mode")))
	pollKey := ""
	if mode == "desktop" {
		pollKey = strings.TrimSpace(r.URL.Query().Get("pollKey"))
		if !validDesktopPollKey(pollKey) {
			writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "桌面端登录参数无效，请回到花花工具箱重新点击登录", nil))
			return
		}
	} else if mode != "popup" {
		mode = "redirect"
	}

	if !gCfg.Enabled || !gCfg.Configured {
		msg := "Google 邮箱一键登录尚未在后端管理后台完成配置（请联系管理员进入 /portal/admin 配置 Google Client ID 与 Client Secret）"
		if strings.Contains(r.Header.Get("Accept"), "text/html") && r.URL.Query().Get("format") != "json" {
			s.writeOAuthBridgeHTML(w, http.StatusServiceUnavailable, "google", "", msg, returnTo, mode, origin)
			return
		}
		writePortalErr(w, newPortalError(http.StatusServiceUnavailable, ErrCodeGoogleOAuthDisabled, msg, nil))
		return
	}

	machineID := firstNonEmpty(r.URL.Query().Get("machineId"), r.Header.Get(licensing.HeaderMachineID))
	state := randHex(32)
	s.saveGoogleState(&googleOAuthState{
		State:       state,
		ReturnTo:    returnTo,
		Mode:        mode,
		Origin:      origin,
		RedirectURI: gCfg.EffectiveRedirectURI,
		MachineID:   machineID,
		PollKey:     pollKey,
		ExpiresAt:   s.now().Add(googleOAuthStateTTL),
	})

	authEndpoint := strings.TrimSpace(s.cfg.GoogleAuthURL)
	if authEndpoint == "" {
		authEndpoint = defaultGoogleAuthURL
	}
	q := url.Values{}
	q.Set("client_id", gCfg.ClientID)
	q.Set("redirect_uri", gCfg.EffectiveRedirectURI)
	q.Set("response_type", "code")
	q.Set("scope", "openid email profile")
	q.Set("state", state)
	q.Set("prompt", "select_account")
	q.Set("access_type", "online")
	authorizeURL := authEndpoint + "?" + q.Encode()

	if r.URL.Query().Get("format") == "json" {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"state":        state,
			"authorizeUrl": authorizeURL,
			"redirectUri":  gCfg.EffectiveRedirectURI,
		})
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, authorizeURL, http.StatusFound)
}

func (s *Service) handleGoogleCallback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writePortalErr(w, newPortalError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET 请求", nil))
		return
	}
	origin := s.resolvePublicOrigin(r)
	q := r.URL.Query()
	wantJSON := q.Get("format") == "json" || !strings.Contains(r.Header.Get("Accept"), "text/html")

	stateParam := strings.TrimSpace(q.Get("state"))
	st, ok := s.consumeGoogleState(stateParam)
	if !ok {
		errObj := newPortalError(http.StatusBadRequest, ErrCodeGoogleStateInvalid, "Google 登录会话状态无效或已过期，请重新点击登录", nil)
		if wantJSON {
			writePortalErr(w, errObj)
			return
		}
		s.writeOAuthBridgeHTML(w, http.StatusBadRequest, "google", "", errObj.Message, "/website/", "redirect", origin)
		return
	}

	if errParam := strings.TrimSpace(q.Get("error")); errParam != "" {
		msg := "已取消 Google 登录授权（" + errParam + "）"
		if wantJSON {
			writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodeGoogleOAuthFailed, msg, nil))
			return
		}
		s.finishGoogleFlow(w, http.StatusOK, st, "", msg)
		return
	}

	code := strings.TrimSpace(q.Get("code"))
	if code == "" {
		errObj := newPortalError(http.StatusBadRequest, ErrCodeGoogleOAuthFailed, "缺少 Google 回调授权码 code", nil)
		if wantJSON {
			writePortalErr(w, errObj)
			return
		}
		s.finishGoogleFlow(w, http.StatusBadRequest, st, "", errObj.Message)
		return
	}

	gCfg := s.effectiveGoogleConfig(st.Origin)
	if !gCfg.Enabled || !gCfg.Configured {
		errObj := newPortalError(http.StatusServiceUnavailable, ErrCodeGoogleOAuthDisabled, "Google 邮箱一键登录尚未启用", nil)
		if wantJSON {
			writePortalErr(w, errObj)
			return
		}
		s.finishGoogleFlow(w, http.StatusServiceUnavailable, st, "", errObj.Message)
		return
	}

	profile, err := s.exchangeGoogleCodeForProfile(r.Context(), gCfg, code, st.RedirectURI)
	if err != nil {
		if wantJSON {
			writeAnyErr(w, err)
			return
		}
		s.finishGoogleFlow(w, http.StatusBadGateway, st, "", err.Error())
		return
	}

	authResp, err := s.completeGoogleLogin(r.Context(), profile, st.MachineID, extractClientIP(r))
	if err != nil {
		if wantJSON {
			writeAnyErr(w, err)
			return
		}
		s.finishGoogleFlow(w, http.StatusForbidden, st, "", err.Error())
		return
	}

	if wantJSON {
		writeJSON(w, http.StatusOK, authResp)
		return
	}

	var wallet map[string]any
	if s.cfg.Membership != nil {
		wallet = s.buildWalletSummary(authResp.User.ID)
	}
	ticketCode := s.createOAuthExchangeTicket("google", authResp, wallet)
	s.finishGoogleFlow(w, http.StatusOK, st, ticketCode, "")
}

func (s *Service) handleGoogleOneTap(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writePortalErr(w, newPortalError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 POST 请求", nil))
		return
	}
	origin := s.resolvePublicOrigin(r)
	gCfg := s.effectiveGoogleConfig(origin)
	if !gCfg.Enabled || strings.TrimSpace(gCfg.ClientID) == "" {
		writePortalErr(w, newPortalError(http.StatusServiceUnavailable, ErrCodeGoogleOAuthDisabled, "服务端尚未启用 Google 邮箱一键登录", nil))
		return
	}
	var req struct {
		Credential string `json:"credential"`
		IDToken    string `json:"idToken"`
		MachineID  string `json:"machineId"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "请求参数无效", nil))
		return
	}
	idToken := firstNonEmpty(req.Credential, req.IDToken)
	if idToken == "" {
		writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodeGoogleOAuthFailed, "缺少 Google 登录凭证 credential", nil))
		return
	}
	machineID := firstNonEmpty(req.MachineID, r.Header.Get(licensing.HeaderMachineID))

	profile, err := s.verifyGoogleIDToken(r.Context(), gCfg, idToken)
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	resp, err := s.completeGoogleLogin(r.Context(), profile, machineID, extractClientIP(r))
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	out := map[string]any{
		"ok":          resp.OK,
		"accessToken": resp.AccessToken,
		"token":       resp.Token,
		"coreToken":   resp.CoreToken,
		"coreUserId":  resp.CoreUserID,
		"friendCode":  resp.FriendCode,
		"isNewUser":   resp.IsNewUser,
		"merged":      resp.Merged,
		"user":        resp.User,
		"machineId":   resp.MachineID,
		"mode":        resp.Mode,
	}
	if s.cfg.Membership != nil {
		out["wallet"] = s.buildWalletSummary(resp.User.ID)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Service) handleOAuthExchange(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writePortalErr(w, newPortalError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 POST 请求", nil))
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
		writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "请求参数无效", nil))
		return
	}
	ticket, ok := s.consumeOAuthExchangeTicket(req.Code)
	if !ok || ticket.Response == nil {
		writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodeOAuthCodeInvalid, "登录票据无效或已过期，请重新点击登录", nil))
		return
	}
	resp := ticket.Response
	out := map[string]any{
		"ok":          true,
		"provider":    ticket.Provider,
		"accessToken": resp.AccessToken,
		"token":       resp.Token,
		"coreToken":   resp.CoreToken,
		"coreUserId":  resp.CoreUserID,
		"friendCode":  resp.FriendCode,
		"isNewUser":   resp.IsNewUser,
		"merged":      resp.Merged,
		"user":        resp.User,
		"machineId":   resp.MachineID,
		"mode":        resp.Mode,
	}
	if ticket.Wallet != nil {
		out["wallet"] = ticket.Wallet
	}
	writeJSON(w, http.StatusOK, out)
}

// =============================================================================
// Google Token Exchange, ID Token Verification & Unified Account Provisioning
// =============================================================================

func (s *Service) exchangeGoogleCodeForProfile(ctx context.Context, gCfg EffectiveGoogleConfig, code, redirectURI string) (*GoogleUserProfile, error) {
	tokenURL := strings.TrimSpace(s.cfg.GoogleTokenURL)
	if tokenURL == "" {
		tokenURL = defaultGoogleTokenURL
	}
	form := url.Values{}
	form.Set("code", code)
	form.Set("client_id", gCfg.ClientID)
	form.Set("client_secret", gCfg.ClientSecret)
	form.Set("redirect_uri", redirectURI)
	form.Set("grant_type", "authorization_code")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, newPortalError(http.StatusBadGateway, ErrCodeGoogleOAuthFailed, "请求 Google OAuth 令牌失败: "+err.Error(), nil)
	}
	defer resp.Body.Close()

	var tokData struct {
		AccessToken string `json:"access_token"`
		IDToken     string `json:"id_token"`
		Error       string `json:"error"`
		ErrorDesc   string `json:"error_description"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&tokData); err != nil {
		return nil, newPortalError(http.StatusBadGateway, ErrCodeGoogleOAuthFailed, "解析 Google OAuth 令牌响应失败", nil)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || tokData.Error != "" {
		return nil, newPortalError(http.StatusBadGateway, ErrCodeGoogleOAuthFailed,
			fmt.Sprintf("Google 令牌换取失败: %s %s", tokData.Error, tokData.ErrorDesc), nil)
	}

	if strings.TrimSpace(tokData.AccessToken) != "" {
		userInfoURL := strings.TrimSpace(s.cfg.GoogleUserInfoURL)
		if userInfoURL == "" {
			userInfoURL = defaultGoogleUserInfoURL
		}
		uReq, err := http.NewRequestWithContext(ctx, http.MethodGet, userInfoURL, nil)
		if err == nil {
			uReq.Header.Set("Authorization", "Bearer "+tokData.AccessToken)
			if uResp, err := s.httpClient.Do(uReq); err == nil {
				defer uResp.Body.Close()
				if uResp.StatusCode >= 200 && uResp.StatusCode < 300 {
					var raw map[string]any
					if err := json.NewDecoder(io.LimitReader(uResp.Body, 1<<20)).Decode(&raw); err == nil {
						return parseGoogleProfileMap(raw)
					}
				}
			}
		}
	}

	if strings.TrimSpace(tokData.IDToken) != "" {
		return s.verifyGoogleIDToken(ctx, gCfg, tokData.IDToken)
	}
	return nil, newPortalError(http.StatusBadGateway, ErrCodeGoogleOAuthFailed, "未能从 Google 获取邮箱身份信息", nil)
}

func (s *Service) verifyGoogleIDToken(ctx context.Context, gCfg EffectiveGoogleConfig, idToken string) (*GoogleUserProfile, error) {
	infoURL := strings.TrimSpace(s.cfg.GoogleTokenInfoURL)
	if infoURL == "" {
		infoURL = defaultGoogleTokenInfoURL
	}
	endpoint := infoURL + "?id_token=" + url.QueryEscape(strings.TrimSpace(idToken))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, newPortalError(http.StatusBadGateway, ErrCodeGoogleOAuthFailed, "校验 Google ID Token 失败: "+err.Error(), nil)
	}
	defer resp.Body.Close()

	var raw map[string]any
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&raw); err != nil {
		return nil, newPortalError(http.StatusBadGateway, ErrCodeGoogleOAuthFailed, "解析 Google TokenInfo 响应失败", nil)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errMsg := stringFromAny(raw["error_description"])
		if errMsg == "" {
			errMsg = stringFromAny(raw["error"])
		}
		return nil, newPortalError(http.StatusUnauthorized, ErrCodeGoogleOAuthFailed, "Google 登录凭证校验未通过: "+errMsg, nil)
	}

	aud := stringFromAny(raw["aud"])
	if gCfg.ClientID != "" && aud != gCfg.ClientID {
		return nil, newPortalError(http.StatusUnauthorized, ErrCodeGoogleOAuthFailed, "Google 登录凭证受众 aud 与站点 Client ID 不匹配", nil)
	}
	iss := stringFromAny(raw["iss"])
	if iss != "" && iss != "https://accounts.google.com" && iss != "accounts.google.com" {
		return nil, newPortalError(http.StatusUnauthorized, ErrCodeGoogleOAuthFailed, "Google 登录凭证签发方 iss 非法", nil)
	}
	if expStr := stringFromAny(raw["exp"]); expStr != "" {
		if expUnix, err := strconv.ParseInt(expStr, 10, 64); err == nil && s.now().Unix() > expUnix {
			return nil, newPortalError(http.StatusUnauthorized, ErrCodeGoogleOAuthFailed, "Google 登录凭证已过期，请重新点击登录", nil)
		}
	}
	return parseGoogleProfileMap(raw)
}

func parseGoogleProfileMap(raw map[string]any) (*GoogleUserProfile, error) {
	sub := strings.TrimSpace(stringFromAny(raw["sub"]))
	email := strings.ToLower(strings.TrimSpace(stringFromAny(raw["email"])))
	name := strings.TrimSpace(stringFromAny(raw["name"]))
	picture := strings.TrimSpace(stringFromAny(raw["picture"]))

	verified := false
	switch v := raw["email_verified"].(type) {
	case bool:
		verified = v
	case string:
		verified = strings.EqualFold(strings.TrimSpace(v), "true")
	}

	if sub == "" || email == "" || !reSimpleEmail.MatchString(email) {
		return nil, newPortalError(http.StatusBadRequest, ErrCodeGoogleOAuthFailed, "Google 账号缺少有效的 sub 或邮箱地址", nil)
	}
	if !verified {
		return nil, newPortalError(http.StatusForbidden, ErrCodeGoogleOAuthFailed, "请先在 Google 账号中完成邮箱验证后再登录", nil)
	}
	if name == "" {
		if at := strings.Index(email, "@"); at > 0 {
			name = email[:at]
		} else {
			name = "Google 创作者"
		}
	}
	return &GoogleUserProfile{
		Sub:           sub,
		Email:         email,
		EmailVerified: verified,
		Name:          name,
		Picture:       picture,
	}, nil
}

func (s *Service) completeGoogleLogin(ctx context.Context, profile *GoogleUserProfile, rawMachineID, clientIP string) (*AuthSuccessResponse, error) {
	now := s.now()
	machineID := strings.TrimSpace(rawMachineID)
	if machineID != "" && s.cfg.Licensing != nil {
		normMach, ok := licensing.ValidateMachineID(machineID)
		if !ok {
			return nil, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "设备机器码格式不合法", nil)
		}
		machineID = normMach
	}

	// 1. Existing Google binding -> direct sign-in
	if binding, found, err := s.store.GetOAuthBindingByIdentity(ctx, OAuthProviderGoogle, profile.Sub, ""); err != nil {
		return nil, err
	} else if found && binding != nil {
		u, uFound, err := s.store.GetUserByID(ctx, binding.UserID)
		if err != nil {
			return nil, err
		}
		if uFound && u != nil {
			if u.Status != "active" {
				return nil, newPortalError(http.StatusForbidden, ErrCodeAccountDisabled, "该账号已被禁用或撤销，无法登录", nil)
			}
			if machineID != "" && s.cfg.Licensing != nil {
				if mErr := s.cfg.Licensing.ValidateAndBindAccountMachine(u.ID, u.Username, machineID, u.Role == "admin", clientIP); mErr != nil {
					return nil, mErr
				}
			}
			token, err := s.issueAccessTokenForUser(u)
			if err != nil {
				return nil, err
			}
			u.GoogleBound = true
			u.GoogleEmail = profile.Email
			if u.Email == "" {
				u.Email = profile.Email
				u.EmailVerified = true
			}
			if u.AvatarURL == "" && profile.Picture != "" {
				u.AvatarURL = profile.Picture
			}
			u.LastLoginAt = &now
			u.LastLoginIP = clientIP
			if machineID != "" {
				u.LastMachineID = machineID
			}
			u.UpdatedAt = now
			_ = s.store.UpdateUser(ctx, u)
			if s.cfg.Membership != nil {
				s.cfg.Membership.EnsureUserAccount(u.ID, u.DisplayName)
			}
			resp := &AuthSuccessResponse{
				OK:          true,
				AccessToken: token,
				Token:       token,
				IsNewUser:   false,
				User:        u.PublicView(true),
				MachineID:   machineID,
				Mode:        s.cfg.Mode,
			}
			s.enrichAuthResponseWithBridge(ctx, u, resp)
			return resp, nil
		}
	}

	// 2. Existing user with same verified email -> safe merge + bind Google sub
	if existingUser, found, err := s.store.GetUserByEmail(ctx, profile.Email); err != nil {
		return nil, err
	} else if found && existingUser != nil {
		if existingUser.Status != "active" {
			return nil, newPortalError(http.StatusForbidden, ErrCodeAccountDisabled, "该邮箱对应的账号已被禁用，请联系管理员", nil)
		}
		if prevBind, hasBind, err := s.store.GetOAuthBindingByUserID(ctx, OAuthProviderGoogle, existingUser.ID); err != nil {
			return nil, err
		} else if hasBind && prevBind != nil && prevBind.OpenID != profile.Sub {
			return nil, newPortalError(http.StatusConflict, ErrCodeGoogleAlreadyBound, "该账号已绑定其他 Google 邮箱，为保障安全拒绝覆盖", nil)
		}
		if machineID != "" && s.cfg.Licensing != nil {
			if mErr := s.cfg.Licensing.ValidateAndBindAccountMachine(existingUser.ID, existingUser.Username, machineID, existingUser.Role == "admin", clientIP); mErr != nil {
				return nil, mErr
			}
		}
		binding := &OAuthBinding{
			ID:        "oab_" + randHex(8),
			UserID:    existingUser.ID,
			Provider:  OAuthProviderGoogle,
			OpenID:    profile.Sub,
			UnionID:   profile.Email,
			Nickname:  profile.Name,
			AvatarURL: profile.Picture,
			BoundAt:   now,
			UpdatedAt: now,
		}
		if err := s.store.BindOAuthAccount(ctx, binding); err != nil {
			return nil, err
		}
		token, err := s.issueAccessTokenForUser(existingUser)
		if err != nil {
			return nil, err
		}
		existingUser.GoogleBound = true
		existingUser.GoogleEmail = profile.Email
		existingUser.EmailVerified = true
		existingUser.LastLoginAt = &now
		existingUser.LastLoginIP = clientIP
		if machineID != "" {
			existingUser.LastMachineID = machineID
		}
		existingUser.UpdatedAt = now
		_ = s.store.UpdateUser(ctx, existingUser)
		if s.cfg.Membership != nil {
			s.cfg.Membership.EnsureUserAccount(existingUser.ID, existingUser.DisplayName)
		}
		resp := &AuthSuccessResponse{
			OK:          true,
			AccessToken: token,
			Token:       token,
			IsNewUser:   false,
			Merged:      true,
			User:        existingUser.PublicView(true),
			MachineID:   machineID,
			Mode:        s.cfg.Mode,
		}
		s.enrichAuthResponseWithBridge(ctx, existingUser, resp)
		return resp, nil
	}

	// 3. Brand-new Google user -> auto-register unified account (if free register allowed)
	siteCfg, _ := s.store.GetSiteConfig(ctx)
	if siteCfg != nil && !siteCfg.AllowFreeRegister {
		return nil, newPortalError(http.StatusForbidden, ErrCodeRegisterClosed, "站点管理员当前已暂停开放新账号注册", nil)
	}
	if machineID != "" && s.cfg.Licensing != nil {
		if mErr := s.cfg.Licensing.ValidateAndBindAccountMachine("", "", machineID, false, clientIP); mErr != nil {
			return nil, mErr
		}
	}

	username := s.allocateGoogleUsername(ctx, profile.Email)
	displayName := firstNonEmpty(profile.Name, username)
	rawPass := "Gg#" + randHex(12)
	saltHex, hashHex, err := hashPasswordPBKDF2(rawPass, pbkdf2Iterations)
	if err != nil {
		return nil, err
	}

	userID := "usr_" + randHex(8)
	role := "member"
	var token string
	var friendCode string

	if s.cfg.Auth != nil {
		authUser, authTok, regErr := s.cfg.Auth.Register(username, rawPass, displayName)
		if regErr != nil {
			// Rare username race: retry once with random suffix
			username = "g_" + randHex(5)
			authUser, authTok, regErr = s.cfg.Auth.Register(username, rawPass, displayName)
			if regErr != nil {
				return nil, newPortalError(http.StatusConflict, ErrCodeUsernameDuplicate, regErr.Error(), nil)
			}
		}
		if profile.Picture != "" {
			if updatedAuth, updErr := s.cfg.Auth.UpdateProfile(authUser.ID, displayName, profile.Picture, "", ""); updErr == nil && updatedAuth != nil {
				authUser = updatedAuth
			}
		}
		userID = authUser.ID
		username = authUser.Username
		role = string(authUser.Role)
		friendCode = authUser.FriendCode
		token = authTok
	}

	newUser := &PortalUser{
		ID:                 userID,
		Username:           username,
		DisplayName:        displayName,
		Email:              profile.Email,
		EmailVerified:      true,
		AvatarURL:          profile.Picture,
		FriendCode:         friendCode,
		PasswordHash:       hashHex,
		PasswordSalt:       saltHex,
		PasswordIterations: pbkdf2Iterations,
		Role:               role,
		Status:             "active",
		RegisteredVia:      "google_oauth",
		GoogleBound:        true,
		GoogleEmail:        profile.Email,
		LastMachineID:      machineID,
		LastLoginIP:        clientIP,
		LastLoginAt:        &now,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	if err := s.store.CreateUser(ctx, newUser); err != nil {
		return nil, err
	}
	binding := &OAuthBinding{
		ID:        "oab_" + randHex(8),
		UserID:    newUser.ID,
		Provider:  OAuthProviderGoogle,
		OpenID:    profile.Sub,
		UnionID:   profile.Email,
		Nickname:  profile.Name,
		AvatarURL: profile.Picture,
		BoundAt:   now,
		UpdatedAt: now,
	}
	if err := s.store.BindOAuthAccount(ctx, binding); err != nil {
		return nil, err
	}
	if token == "" {
		token, err = s.issueAccessTokenForUser(newUser)
		if err != nil {
			return nil, err
		}
	}
	if machineID != "" && s.cfg.Licensing != nil {
		_ = s.cfg.Licensing.ValidateAndBindAccountMachine(newUser.ID, newUser.Username, machineID, newUser.Role == "admin", clientIP)
	}
	if s.cfg.Membership != nil {
		s.cfg.Membership.EnsureUserAccount(newUser.ID, newUser.DisplayName)
	}

	resp := &AuthSuccessResponse{
		OK:          true,
		AccessToken: token,
		Token:       token,
		IsNewUser:   true,
		Merged:      false,
		User:        newUser.PublicView(true),
		MachineID:   machineID,
		Mode:        s.cfg.Mode,
	}
	s.enrichAuthResponseWithBridge(ctx, newUser, resp)
	return resp, nil
}

func (s *Service) allocateGoogleUsername(ctx context.Context, email string) string {
	local := email
	if at := strings.Index(email, "@"); at > 0 {
		local = email[:at]
	}
	base := strings.ToLower(reUsernameCleanup.ReplaceAllString(local, "_"))
	base = strings.Trim(base, "_.-")
	if len(base) < 3 || base == "local-admin" || base == "admin" {
		base = "g_" + base
	}
	if len(base) > 28 {
		base = base[:28]
	}
	candidate := base
	for i := 0; i < 6; i++ {
		if i > 0 {
			candidate = fmt.Sprintf("%s_%s", base, randHex(2))
		}
		if !reUsername.MatchString(candidate) {
			candidate = "g_" + randHex(5)
		}
		if _, exists, _ := s.store.GetUserByUsername(ctx, candidate); exists {
			continue
		}
		if s.cfg.Auth != nil {
			if _, exists := s.cfg.Auth.FindUser(candidate); exists {
				continue
			}
		}
		return candidate
	}
	return "g_" + randHex(6)
}

func (s *Service) writeOAuthBridgeHTML(w http.ResponseWriter, statusCode int, provider, ticketCode, errMsg, returnTo, mode, targetOrigin string) {
	safeReturn := sanitizeRelativeReturnPath(returnTo, "/website/")
	payloadMap := map[string]any{
		"type":     "huahua:oauth:code",
		"provider": provider,
		"code":     ticketCode,
		"error":    errMsg,
	}
	payloadJSON, _ := json.Marshal(payloadMap)
	originJSON, _ := json.Marshal(strings.TrimRight(strings.TrimSpace(targetOrigin), "/"))

	redirectURL := safeReturn
	if ticketCode != "" {
		redirectURL += "?oauth_code=" + url.QueryEscape(ticketCode) + "&oauth_provider=" + url.QueryEscape(provider)
	} else if errMsg != "" {
		redirectURL += "?oauth_error=" + url.QueryEscape(errMsg) + "&oauth_provider=" + url.QueryEscape(provider)
	}
	redirectJSON, _ := json.Marshal(redirectURL)
	isPopupJSON, _ := json.Marshal(mode == "popup")

	title := "Google 邮箱登录完成"
	heading := "正在完成登录并返回花花工具箱…"
	if errMsg != "" {
		title = "Google 登录未完成"
		heading = errMsg
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(statusCode)
	_, _ = fmt.Fprintf(w, `<!doctype html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width,initial-scale=1" />
  <title>%s</title>
</head>
<body style="font-family:-apple-system,BlinkMacSystemFont,'Segoe UI','PingFang SC',sans-serif;background:#0f172a;color:#f1f5f9;display:flex;align-items:center;justify-content:center;min-height:100vh;margin:0;padding:20px">
  <div style="max-width:440px;width:100%%;text-align:center;padding:30px 26px;background:#1e293b;border:1px solid #334155;border-radius:18px;box-shadow:0 20px 50px rgba(0,0,0,.35)">
    <div style="font-size:34px;margin-bottom:10px">%s</div>
    <h2 style="margin:0 0 10px;font-size:19px">%s</h2>
    <p style="color:#94a3b8;font-size:13.5px;line-height:1.6;margin:0 0 18px">%s</p>
    <a id="fallbackLink" href="%s" style="display:inline-block;padding:10px 20px;border-radius:10px;background:#d9822b;color:#fff;text-decoration:none;font-weight:600;font-size:14px">返回花花工具箱</a>
  </div>
  <script>
    (function () {
      var payload = %s;
      var targetOrigin = %s;
      var redirectUrl = %s;
      var preferPopup = %s;
      try {
        if (window.opener && !window.opener.closed && targetOrigin) {
          window.opener.postMessage(payload, targetOrigin);
          if (preferPopup) {
            setTimeout(function () { window.close(); }, 250);
            return;
          }
        }
      } catch (e) {}
      setTimeout(function () { window.location.replace(redirectUrl); }, 450);
    })();
  </script>
</body>
</html>`,
		html.EscapeString(title),
		func() string {
			if errMsg != "" {
				return "⚠️"
			}
			return "✅"
		}(),
		html.EscapeString(title),
		html.EscapeString(heading),
		html.EscapeString(redirectURL),
		string(payloadJSON),
		string(originJSON),
		string(redirectJSON),
		string(isPopupJSON),
	)
}

func stringFromAny(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatInt(int64(x), 10)
	case json.Number:
		return x.String()
	default:
		return ""
	}
}
