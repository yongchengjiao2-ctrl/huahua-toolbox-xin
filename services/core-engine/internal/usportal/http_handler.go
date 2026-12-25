package usportal

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/licensing"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/payment"
)

// Service orchestrates open user registration, multi-DB persistence, WeChat QR login with
// mandatory phone binding, Web+App unified checkout, and US-server test portal pages.
type Service struct {
	cfg           Config
	media         mediaSettings
	mediaChangeMu sync.Mutex
	// Optional core-engine resource graph, installed once before serving requests.
	MediaImpact       func([]MediaSource) (any, error)
	mail              emailService
	passwordMu        sync.RWMutex // 登录持读锁，改密码持写锁：旧密码的登录不会跨过一次重置
	smsMu             sync.RWMutex
	sms               Config
	store             Store
	oauthCfg          *oauthConfigStore
	httpClient        *http.Client
	now               func() time.Time
	fallbackKey       []byte // used only when cfg.Auth is nil (e.g. standalone tests)
	fallbackTTL       time.Duration
	bridgeMu          sync.RWMutex
	coreSessionBridge func(phone, username, displayName string) (coreToken string, userID string, friendCode string, err error)
	oauthFlowMu       sync.Mutex
	googleStates      map[string]*googleOAuthState
	oauthTickets      map[string]*oauthExchangeTicket
	desktopOAuth      map[string]*desktopOAuthResult
}

// NewService initializes the usportal module. In production main.go it takes references
// to the shared auth, membership, payment, and licensing engines so web & desktop stay in sync.
func NewService(cfg Config) (*Service, error) {
	if strings.TrimSpace(cfg.DataDir) == "" {
		cfg.DataDir = "."
	}
	mode := strings.ToLower(strings.TrimSpace(cfg.Mode))
	if mode != "server" {
		mode = "local"
	}
	cfg.Mode = mode
	if strings.TrimSpace(cfg.SMSProvider) == "" {
		cfg.SMSProvider = "local"
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}

	store, err := OpenStore(cfg, nowFn)
	if err != nil {
		return nil, fmt.Errorf("init usportal store: %w", err)
	}
	oauthStore, err := newOAuthConfigStore(cfg.DataDir)
	if err != nil {
		return nil, fmt.Errorf("init usportal oauth store: %w", err)
	}

	fk := sha256.Sum256([]byte("huahua-usportal-fallback-" + randHex(16)))
	svc := &Service{
		cfg:          cfg,
		store:        store,
		oauthCfg:     oauthStore,
		httpClient:   httpClient,
		now:          nowFn,
		fallbackKey:  fk[:],
		fallbackTTL:  7 * 24 * time.Hour,
		googleStates: make(map[string]*googleOAuthState),
		oauthTickets: make(map[string]*oauthExchangeTicket),
	}
	if err := svc.initMail(); err != nil {
		_ = store.Close()
		return nil, fmt.Errorf("load SMTP: %w", err)
	}
	if err := svc.initMedia(); err != nil {
		_ = store.Close()
		return nil, err
	}
	// Migrate only the previous factory lists, leaving administrator edits untouched.
	if cfg.Mode == "server" {
		ctx := context.Background()
		current, err := svc.store.GetSiteConfig(ctx)
		if err != nil {
			return nil, err
		}
		if current != nil && current.ChannelVersion < 2 {
			defaults := DefaultSiteConfig(svc.now())
			if current.ChannelVersion == 0 && current.MusicSources == "flower,lx" {
				current.MusicSources = defaults.MusicSources
			}
			if current.FilmSources == `[{"Name":"360资源","Url":"https://360zy.com/api.php/provide/vod/","Kind":"cms"},{"Name":"非凡资源","Url":"https://ffzy5.tv/api.php/provide/vod/","Kind":"cms"},{"Name":"柚子资源 · 俊于线路","Url":"https://api.yzzy-api.com/inc/api.php","Kind":"cms-xml"},{"Name":"360资源 · 东篱线路","Url":"https://360zy.com/api.php/seaxml/vod/","Kind":"cms"},{"Name":"红牛资源","Url":"https://www.hongniuzy2.com/api.php/provide/vod/","Kind":"cms"}]` || current.ChannelVersion == 0 && current.FilmSources == `[{"Name":"[采] 电影天堂","Url":"http://dyttzyw.com/api.php/provide/vod/","Kind":"cms"},{"Name":"非凡资源","Url":"https://ffzy5.tv/api.php/provide/vod/","Kind":"cms"},{"Name":"360资源","Url":"https://360zy.com/api.php/provide/vod/","Kind":"cms"},{"Name":"暴风资源","Url":"https://bfzyapi.com/api.php/provide/vod/","Kind":"cms"},{"Name":"360资源 · 东篱线路","Url":"https://360zy.com/api.php/seaxml/vod/","Kind":"cms"},{"Name":"柚子资源 · 俊于线路","Url":"https://api.yzzy-api.com/inc/api.php","Kind":"cms-xml"}]` {
				current.FilmSources = defaults.FilmSources
			}
			current.ChannelVersion = 2
			if err := svc.store.SaveSiteConfig(ctx, current); err != nil {
				return nil, err
			}
		}
	}
	return svc, nil
}

func (s *Service) Store() Store { return s.store }
func (s *Service) Close() error { return s.store.Close() }

// IsFreeRegisterAllowed checks the site config toggle controlling public self-registration.
func (s *Service) IsFreeRegisterAllowed(ctx context.Context) bool {
	if s == nil || s.store == nil {
		return true
	}
	cfg, err := s.store.GetSiteConfig(ctx)
	if err != nil || cfg == nil {
		return true
	}
	return cfg.AllowFreeRegister
}

// MirrorDirectUser ensures a user created via /api/v1/auth/register (username+password direct signup)
// is immediately visible in the portal user table, admin console, and unified Web+App account flows.
func (s *Service) MirrorDirectUser(ctx context.Context, userID, username, displayName, email, friendCode, role, machineID, clientIP string) {
	if s == nil || s.store == nil || strings.TrimSpace(userID) == "" {
		return
	}
	if _, exists, _ := s.store.GetUserByID(ctx, userID); exists {
		return
	}
	now := s.now()
	if strings.TrimSpace(role) == "" {
		role = "member"
	}
	if strings.TrimSpace(displayName) == "" {
		displayName = username
	}
	_ = s.store.CreateUser(ctx, &PortalUser{
		ID:            userID,
		Username:      strings.ToLower(strings.TrimSpace(username)),
		DisplayName:   strings.TrimSpace(displayName),
		Email:         strings.TrimSpace(email),
		FriendCode:    strings.TrimSpace(friendCode),
		Role:          role,
		Status:        "active",
		RegisteredVia: "password_register",
		LastMachineID: strings.TrimSpace(machineID),
		LastLoginIP:   strings.TrimSpace(clientIP),
		LastLoginAt:   &now,
		CreatedAt:     now,
		UpdatedAt:     now,
	})
}

// SetCoreSessionBridge registers an optional callback that bridges portal login/register/WeChat flows
// directly into the desktop/core auth session & friendCode system for unified single sign-on.
func (s *Service) SetCoreSessionBridge(fn func(phone, username, displayName string) (coreToken string, userID string, friendCode string, err error)) {
	s.bridgeMu.Lock()
	s.coreSessionBridge = fn
	s.bridgeMu.Unlock()
}

func (s *Service) resolveCoreSessionBridge(u *PortalUser, currentToken string) (coreToken, coreUserID, friendCode string) {
	if u == nil {
		return currentToken, "", ""
	}
	s.bridgeMu.RLock()
	fn := s.coreSessionBridge
	s.bridgeMu.RUnlock()

	if fn != nil {
		if tok, uid, fc, err := fn(u.Phone, u.Username, u.DisplayName); err == nil {
			coreToken = strings.TrimSpace(tok)
			coreUserID = strings.TrimSpace(uid)
			friendCode = strings.TrimSpace(fc)
		}
	}

	if s.cfg.Auth != nil && (coreToken == "" || coreUserID == "" || friendCode == "") {
		if authU, ok := s.cfg.Auth.FindUser(u.ID); ok && authU != nil {
			if u.Phone != "" && authU.Phone == "" {
				if updated, updErr := s.cfg.Auth.UpdateProfile(authU.ID, "", "", "", u.Phone); updErr == nil && updated != nil {
					authU = updated
				}
			}
			if coreUserID == "" {
				coreUserID = authU.ID
			}
			if friendCode == "" {
				friendCode = authU.FriendCode
			}
			if coreToken == "" {
				coreToken = currentToken
			}
		} else if u.Phone != "" {
			if authU, tok, err := s.cfg.Auth.EnsurePersonalUserByPhone(u.Phone, u.DisplayName, u.Username); err == nil && authU != nil {
				if coreToken == "" {
					coreToken = tok
				}
				if coreUserID == "" {
					coreUserID = authU.ID
				}
				if friendCode == "" {
					friendCode = authU.FriendCode
				}
			}
		} else if authU, ok := s.cfg.Auth.FindUser(u.Username); ok && authU != nil {
			if coreUserID == "" {
				coreUserID = authU.ID
			}
			if friendCode == "" {
				friendCode = authU.FriendCode
			}
			if coreToken == "" {
				coreToken = currentToken
			}
		}
	}

	if coreToken == "" {
		coreToken = currentToken
	}
	if coreUserID == "" {
		coreUserID = u.ID
	}
	if friendCode == "" {
		friendCode = u.FriendCode
	}
	return coreToken, coreUserID, friendCode
}

func (s *Service) enrichAuthResponseWithBridge(ctx context.Context, u *PortalUser, resp *AuthSuccessResponse) {
	if u == nil || resp == nil {
		return
	}
	coreTok, coreUID, friendCode := s.resolveCoreSessionBridge(u, resp.AccessToken)
	if friendCode != "" && u.FriendCode != friendCode {
		u.FriendCode = friendCode
		_ = s.store.UpdateUser(ctx, u)
	}
	resp.CoreToken = coreTok
	resp.CoreUserID = coreUID
	resp.FriendCode = friendCode
	if resp.User.FriendCode == "" && friendCode != "" {
		resp.User.FriendCode = friendCode
	}
}

// RegisterRoutes mounts all portal REST APIs and built-in storefront/admin pages onto mux.
// Designed for 2-line integration in cmd/core-engine/main.go with zero conflict with existing routes.
func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/v1/portal/admin/media", s.handleMediaAdmin)
	mux.HandleFunc("/api/v1/media/channels", s.handleChannels)
	mux.HandleFunc("/api/v1/media/catalog", s.handleFilm)
	mux.HandleFunc("/api/v1/media/film", s.handleFilm)
	mux.HandleFunc("/api/v1/media/music", s.handleMusicFile)
	mux.HandleFunc("/api/v1/portal/email/send", s.handleEmailSend)
	mux.HandleFunc("/api/v1/portal/password/send", s.handlePasswordSend)
	mux.HandleFunc("/api/v1/portal/password/reset", s.handlePasswordReset)
	mux.HandleFunc("/api/v1/portal/auth/register", s.handleEmailRegister)
	mux.HandleFunc("/api/v1/portal/admin/email-config", s.handleMailConfig)
	mux.HandleFunc("/api/v1/portal/auth/login", s.handleLogin)
	mux.HandleFunc("/api/v1/portal/auth/me", s.handleMe)
	mux.HandleFunc("/api/v1/portal/machine-code/local", s.handleLocalMachineCode)
	gone := func(w http.ResponseWriter, r *http.Request) {
		mailError(w, 410, "请使用邮箱注册或账号密码登录")
	}
	for _, path := range []string{"sms/send", "auth/sms-login", "auth/wechat/", "admin/sms-config", "auth/quick-register", "auth/register-machine", "machine-code/issue"} {
		mux.HandleFunc("/api/v1/portal/"+path, gone)
	}
	mux.HandleFunc("/api/v1/portal/account/secure", gone)
	// Google Email One-Click OAuth 2.0 + Google One-Tap + Safe Code Exchange
	mux.HandleFunc("/api/v1/portal/auth/google/start", s.handleGoogleStart)
	mux.HandleFunc("/api/v1/portal/auth/google/callback", s.handleGoogleCallback)
	mux.HandleFunc("/api/v1/portal/auth/google/onetap", s.handleGoogleOneTap)
	mux.HandleFunc("/api/v1/portal/auth/oauth/exchange", s.handleOAuthExchange)
	mux.HandleFunc("/api/v1/portal/auth/oauth/poll", s.handleOAuthDesktopPoll)

	// Dual-End (Web + Desktop App) Unified Checkout & Unified Billing Statement
	mux.HandleFunc("/api/v1/portal/pay/catalog", s.handlePayCatalog)
	mux.HandleFunc("/api/v1/portal/pay/create", s.handlePayCreate)
	mux.HandleFunc("/api/v1/portal/pay/order", s.handlePayOrder)
	mux.HandleFunc("/api/v1/portal/pay/orders", s.handlePayOrders)
	mux.HandleFunc("/api/v1/portal/billing/statement", s.handleBillingStatement)

	// Device One-Machine-One-Code Status & Public Site Info
	mux.HandleFunc("/api/v1/portal/device/status", s.handleDeviceStatus)
	mux.HandleFunc("/api/v1/portal/site-info", s.handlePublicSiteInfo)

	// Admin Portal APIs (strict admin JWT required)
	mux.HandleFunc("/api/v1/portal/admin/overview", s.handleAdminOverview)
	mux.HandleFunc("/api/v1/portal/admin/site-config", s.handleAdminSiteConfig)

	mux.HandleFunc("/api/v1/portal/admin/oauth-config", s.handleAdminOAuthConfig)
	mux.HandleFunc("/api/v1/portal/admin/membership/catalog", s.handleAdminMembershipCatalog)
	mux.HandleFunc("/api/v1/portal/admin/membership/grant", s.handleAdminMembershipGrant)

	mux.Handle("/portal", http.RedirectHandler("/website/", 302))
	mux.Handle("/portal/", http.RedirectHandler("/website/", 302))
	mux.Handle("/portal/admin", http.RedirectHandler("/admin/", 302))
	mux.Handle("/portal/admin/", http.RedirectHandler("/admin/", 302))
}

// =============================================================================
// Core Domain Flows: Free Registration & Open Login
// =============================================================================

type RegisterRequest struct {
	Username    string `json:"username"`
	Password    string `json:"password"`
	Phone       string `json:"phone"`
	SMSCode     string `json:"smsCode"`
	DisplayName string `json:"displayName"`
	MachineID   string `json:"machineId"`
}

func (s *Service) RegisterUser(ctx context.Context, req RegisterRequest, clientIP string) (*AuthSuccessResponse, error) {
	siteCfg, _ := s.store.GetSiteConfig(ctx)
	if siteCfg != nil && !siteCfg.AllowFreeRegister {
		return nil, newPortalError(http.StatusForbidden, ErrCodeRegisterClosed, "站点管理员当前已暂停开放自由注册", nil)
	}

	username := strings.ToLower(strings.TrimSpace(req.Username))
	if !reUsername.MatchString(username) || username == "local-admin" {
		return nil, newPortalError(http.StatusBadRequest, ErrCodeUsernameInvalid, "用户名需为 3~48 位字母、数字或 _ . -，且不可使用保留名称", nil)
	}
	if len(req.Password) < 6 {
		return nil, newPortalError(http.StatusBadRequest, ErrCodePasswordWeak, "登录密码长度不能少于 6 位", nil)
	}
	phone, err := NormalizeAndValidatePhone(req.Phone)
	if err != nil {
		return nil, err
	}

	// Pre-check duplicates before burning SMS code
	if _, exists, err := s.store.GetUserByUsername(ctx, username); err != nil {
		return nil, err
	} else if exists {
		return nil, newPortalError(http.StatusConflict, ErrCodeUsernameDuplicate, "该用户名已被注册", nil)
	}
	if s.cfg.Auth != nil {
		if _, exists := s.cfg.Auth.FindUser(username); exists {
			return nil, newPortalError(http.StatusConflict, ErrCodeUsernameDuplicate, "该用户名已被注册", nil)
		}
	}
	if _, exists, err := s.store.GetUserByPhone(ctx, phone); err != nil {
		return nil, err
	} else if exists {
		return nil, newPortalError(http.StatusConflict, ErrCodePhoneDuplicate, "该手机号已注册，请直接登录", nil)
	}

	// Check device freeze status if machineId is supplied
	machineID := strings.TrimSpace(req.MachineID)
	if machineID != "" && s.cfg.Licensing != nil {
		normMach, ok := licensing.ValidateMachineID(machineID)
		if !ok {
			return nil, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "设备机器码格式不合法", nil)
		}
		machineID = normMach
		if bErr := s.cfg.Licensing.ValidateAndBindAccountMachine("", "", machineID, false, clientIP); bErr != nil {
			return nil, bErr
		}
	}

	// Verify SMS code strictly for register scene
	now := s.now()
	if err := s.store.VerifyAndConsumeSMSCode(ctx, phone, SMSSceneRegister, req.SMSCode, now); err != nil {
		return nil, err
	}

	displayName := strings.TrimSpace(req.DisplayName)
	if displayName == "" {
		displayName = username
	}
	saltHex, hashHex, err := hashPasswordPBKDF2(req.Password, pbkdf2Iterations)
	if err != nil {
		return nil, err
	}

	userID := "usr_" + randHex(8)
	role := "member"
	var token string
	var friendCode string

	if s.cfg.Auth != nil {
		authUser, authTok, err := s.cfg.Auth.Register(username, req.Password, displayName)
		if err != nil {
			return nil, newPortalError(http.StatusConflict, ErrCodeUsernameDuplicate, err.Error(), nil)
		}
		if updatedAuth, updErr := s.cfg.Auth.UpdateProfile(authUser.ID, displayName, "", "", phone); updErr == nil && updatedAuth != nil {
			authUser = updatedAuth
		}
		userID = authUser.ID
		role = string(authUser.Role)
		friendCode = authUser.FriendCode
		token = authTok
	}

	portalUser := &PortalUser{
		ID:                 userID,
		Username:           username,
		DisplayName:        displayName,
		Phone:              phone,
		PhoneVerified:      true,
		FriendCode:         friendCode,
		PasswordHash:       hashHex,
		PasswordSalt:       saltHex,
		PasswordIterations: pbkdf2Iterations,
		Role:               role,
		Status:             "active",
		RegisteredVia:      "free_register",
		LastMachineID:      machineID,
		LastLoginIP:        clientIP,
		LastLoginAt:        &now,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	if err := s.store.CreateUser(ctx, portalUser); err != nil {
		return nil, err
	}
	if token == "" {
		token, err = s.issueAccessTokenForUser(portalUser)
		if err != nil {
			return nil, err
		}
	}

	if machineID != "" && s.cfg.Licensing != nil {
		_ = s.cfg.Licensing.ValidateAndBindAccountMachine(portalUser.ID, portalUser.Username, machineID, portalUser.Role == "admin", clientIP)
	}
	if s.cfg.Membership != nil {
		s.cfg.Membership.EnsureUserAccount(portalUser.ID, portalUser.DisplayName)
	}

	resp := &AuthSuccessResponse{
		OK:          true,
		AccessToken: token,
		Token:       token,
		IsNewUser:   true,
		User:        portalUser.PublicView(true),
		MachineID:   machineID,
		Mode:        s.cfg.Mode,
	}
	s.enrichAuthResponseWithBridge(ctx, portalUser, resp)
	return resp, nil
}

type LoginRequest struct {
	LoginType string `json:"loginType"` // "password" | "sms" (auto-detected if omitted)
	Account   string `json:"account"`   // username or phone
	Username  string `json:"username"`
	Phone     string `json:"phone"`
	Password  string `json:"password"`
	SMSCode   string `json:"smsCode"`
	MachineID string `json:"machineId"`
}

func (s *Service) LoginUser(ctx context.Context, req LoginRequest, clientIP string) (*AuthSuccessResponse, error) {
	s.passwordMu.RLock()
	defer s.passwordMu.RUnlock()
	now := s.now()
	machineID := strings.TrimSpace(req.MachineID)
	if machineID != "" && s.cfg.Licensing != nil {
		normMach, ok := licensing.ValidateMachineID(machineID)
		if !ok {
			return nil, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "设备机器码格式不合法", nil)
		}
		machineID = normMach
	}

	if req.SMSCode != "" || (req.LoginType != "" && req.LoginType != "password") {
		return nil, newPortalError(400, ErrCodeInvalidRequest, "请使用密码登录", nil)
	}
	// Branch 2: Username or Phone + Password Login
	account := firstNonEmpty(req.Account, req.Username, req.Phone)
	if account == "" || req.Password == "" {
		return nil, newPortalError(http.StatusBadRequest, ErrCodeInvalidCredentials, "请输入用户名/手机号与密码", nil)
	}

	var portalUser *PortalUser
	if email := normalizedEmail(account); email != "" {
		u, found, err := s.store.GetUserByEmail(ctx, email)
		if err != nil || !found || u == nil || !u.EmailVerified {
			return nil, newPortalError(401, ErrCodeInvalidCredentials, "账号或密码错误", nil)
		}
		portalUser = u
	}
	if normPhone, pErr := NormalizeAndValidatePhone(account); pErr == nil {
		if u, found, _ := s.store.GetUserByPhone(ctx, normPhone); found {
			portalUser = u
		}
	}
	if portalUser == nil {
		if u, found, _ := s.store.GetUserByUsername(ctx, account); found {
			portalUser = u
		}
	}

	var token string
	if portalUser != nil {
		if portalUser.Status != "active" {
			return nil, newPortalError(http.StatusForbidden, ErrCodeAccountDisabled, "账号已被禁用或撤销", nil)
		}
		verified := false
		if s.cfg.Auth != nil {
			if authU, authTok, err := s.cfg.Auth.Login(portalUser.Username, req.Password); err == nil {
				verified = true
				token = authTok
				portalUser.Role = string(authU.Role)
			} else if errors.Is(err, auth.ErrAccountRevoked) {
				return nil, newPortalError(http.StatusForbidden, ErrCodeAccountDisabled, "账号已被撤销授权", nil)
			}
		}
		// A previous portal hash must never authenticate a user after a core password change.
		if !verified && (s.cfg.Auth == nil || !s.cfg.Auth.HasLoginPassword(portalUser.Username)) {
			if verifyPasswordPBKDF2(req.Password, portalUser.PasswordSalt, portalUser.PasswordHash, portalUser.PasswordIterations) {
				verified = true
			}
		}
		if !verified {
			return nil, newPortalError(http.StatusUnauthorized, ErrCodeInvalidCredentials, "账号或密码错误", nil)
		}
		if machineID != "" && s.cfg.Licensing != nil {
			if bErr := s.cfg.Licensing.ValidateAndBindAccountMachine(portalUser.ID, portalUser.Username, machineID, portalUser.Role == "admin", clientIP); bErr != nil {
				return nil, bErr
			}
		}
		if token == "" {
			var err error
			token, err = s.issueAccessTokenForUser(portalUser)
			if err != nil {
				return nil, err
			}
		}
		portalUser.LastLoginAt = &now
		portalUser.LastLoginIP = clientIP
		if machineID != "" {
			portalUser.LastMachineID = machineID
		}
		portalUser.UpdatedAt = now
		_ = s.store.UpdateUser(ctx, portalUser)
	} else if s.cfg.Auth != nil {
		// Backward-compatible login for existing core-engine users (e.g. bootstrap admins)
		authU, authTok, err := s.cfg.Auth.Login(account, req.Password)
		if err != nil {
			if errors.Is(err, auth.ErrAccountRevoked) {
				return nil, newPortalError(http.StatusForbidden, ErrCodeAccountDisabled, "账号已被禁用或撤销", nil)
			}
			return nil, newPortalError(http.StatusUnauthorized, ErrCodeInvalidCredentials, "账号或密码错误", nil)
		}
		if machineID != "" && s.cfg.Licensing != nil {
			if bErr := s.cfg.Licensing.ValidateAndBindAccountMachine(authU.ID, authU.Username, machineID, authU.Role == auth.RoleAdmin, clientIP); bErr != nil {
				return nil, bErr
			}
		}
		token = authTok
		portalUser = &PortalUser{
			ID:            authU.ID,
			Username:      authU.Username,
			DisplayName:   authU.DisplayName,
			Role:          string(authU.Role),
			Status:        string(authU.Status),
			RegisteredVia: "legacy_sync",
			LastMachineID: machineID,
			LastLoginIP:   clientIP,
			LastLoginAt:   &now,
			CreatedAt:     authU.CreatedAt,
			UpdatedAt:     now,
		}
		_ = s.store.CreateUser(ctx, portalUser)
	} else {
		return nil, newPortalError(http.StatusUnauthorized, ErrCodeInvalidCredentials, "账号或密码错误", nil)
	}

	if s.cfg.Membership != nil {
		s.cfg.Membership.EnsureUserAccount(portalUser.ID, portalUser.DisplayName)
	}
	resp := &AuthSuccessResponse{
		OK:          true,
		AccessToken: token,
		Token:       token,
		User:        portalUser.PublicView(true),
		MachineID:   machineID,
		Mode:        s.cfg.Mode,
	}
	s.enrichAuthResponseWithBridge(ctx, portalUser, resp)
	return resp, nil
}

// SMSLoginRequest carries payload for one-tap SMS login / auto-registration.
type SMSLoginRequest struct {
	Phone       string `json:"phone"`
	SMSCode     string `json:"smsCode"`
	MachineID   string `json:"machineId"`
	DisplayName string `json:"displayName"`
}

// SMSLoginOrRegister verifies a one-time SMS login code, logs in an existing user immediately,
// or automatically creates a brand-new personal account with a default username & friendCode.
func (s *Service) SMSLoginOrRegister(ctx context.Context, req SMSLoginRequest, clientIP string) (*AuthSuccessResponse, error) {
	now := s.now()
	phone, err := NormalizeAndValidatePhone(req.Phone)
	if err != nil {
		return nil, err
	}

	machineID := strings.TrimSpace(req.MachineID)
	if machineID != "" && s.cfg.Licensing != nil {
		normMach, ok := licensing.ValidateMachineID(machineID)
		if !ok {
			return nil, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "设备机器码格式不合法", nil)
		}
		machineID = normMach
	}

	// Verify one-time SMS code with rate-limit/attempt lockout protection.
	if err := s.store.VerifyAndConsumeSMSCode(ctx, phone, SMSSceneLogin, req.SMSCode, now); err != nil {
		return nil, err
	}

	// Case 1: Phone already registered -> log in directly.
	existingUser, found, err := s.store.GetUserByPhone(ctx, phone)
	if err != nil {
		return nil, err
	}
	if found && existingUser != nil {
		if existingUser.Status != "active" {
			return nil, newPortalError(http.StatusForbidden, ErrCodeAccountDisabled, "账号已被禁用或撤销", nil)
		}
		if machineID != "" && s.cfg.Licensing != nil {
			if bErr := s.cfg.Licensing.ValidateAndBindAccountMachine(existingUser.ID, existingUser.Username, machineID, existingUser.Role == "admin", clientIP); bErr != nil {
				return nil, bErr
			}
		}
		token, err := s.issueAccessTokenForUser(existingUser)
		if err != nil {
			return nil, err
		}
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
			User:        existingUser.PublicView(true),
			MachineID:   machineID,
			Mode:        s.cfg.Mode,
		}
		s.enrichAuthResponseWithBridge(ctx, existingUser, resp)
		return resp, nil
	}

	// Case 2: Unregistered phone -> auto-create a personal account and sign in!
	siteCfg, _ := s.store.GetSiteConfig(ctx)
	if siteCfg != nil && !siteCfg.AllowFreeRegister {
		return nil, newPortalError(http.StatusForbidden, ErrCodeRegisterClosed, "站点管理员当前已暂停开放新账号注册", nil)
	}
	if machineID != "" && s.cfg.Licensing != nil {
		if bErr := s.cfg.Licensing.ValidateAndBindAccountMachine("", "", machineID, false, clientIP); bErr != nil {
			return nil, bErr
		}
	}

	tail := phone
	if len(tail) > 4 {
		tail = tail[len(tail)-4:]
	}
	username := fmt.Sprintf("u_%s_%s", tail, randHex(3))
	displayName := strings.TrimSpace(req.DisplayName)
	if displayName == "" {
		displayName = "花花用户" + tail
	}

	saltHex, hashHex, err := hashPasswordPBKDF2("Sms#"+randHex(12), pbkdf2Iterations)
	if err != nil {
		return nil, err
	}

	userID := "usr_" + randHex(8)
	role := "member"
	var token string
	var friendCode string

	if s.cfg.Auth != nil {
		authUser, authTok, authErr := s.cfg.Auth.EnsurePersonalUserByPhone(phone, displayName, username)
		if authErr != nil {
			return nil, newPortalError(http.StatusForbidden, ErrCodeAccountDisabled, authErr.Error(), nil)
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
		Phone:              phone,
		PhoneVerified:      true,
		FriendCode:         friendCode,
		PasswordHash:       hashHex,
		PasswordSalt:       saltHex,
		PasswordIterations: pbkdf2Iterations,
		Role:               role,
		Status:             "active",
		RegisteredVia:      "sms_login",
		LastMachineID:      machineID,
		LastLoginIP:        clientIP,
		LastLoginAt:        &now,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	if err := s.store.CreateUser(ctx, newUser); err != nil {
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
		User:        newUser.PublicView(true),
		MachineID:   machineID,
		Mode:        s.cfg.Mode,
	}
	s.enrichAuthResponseWithBridge(ctx, newUser, resp)
	return resp, nil
}

// =============================================================================
// HTTP Handlers
// =============================================================================

func (s *Service) handleSMSSend(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writePortalErr(w, newPortalError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 POST 请求", nil))
		return
	}
	var req struct {
		Phone   string `json:"phone"`
		Scene   string `json:"scene"`
		Purpose string `json:"purpose"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "请求 JSON 格式无效", nil))
		return
	}
	rawScene := firstNonEmpty(req.Purpose, req.Scene, SMSSceneLogin)
	res, err := s.SendSMSCode(r.Context(), req.Phone, rawScene, extractClientIP(r))
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

type QuickRegisterRequest struct {
	Username    string `json:"username"`
	Password    string `json:"password"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
	MachineID   string `json:"machineId"`
}

// registerVerifiedUser registers a new unified Web+App account using username + password
// after the email challenge has been consumed.
func (s *Service) registerVerifiedUser(ctx context.Context, req QuickRegisterRequest, clientIP string) (*AuthSuccessResponse, error) {
	siteCfg, _ := s.store.GetSiteConfig(ctx)
	if siteCfg != nil && !siteCfg.AllowFreeRegister {
		return nil, newPortalError(http.StatusForbidden, ErrCodeRegisterClosed, "站点管理员当前已暂停开放自由注册", nil)
	}

	username := strings.ToLower(strings.TrimSpace(req.Username))
	if !reUsername.MatchString(username) || username == "local-admin" {
		return nil, newPortalError(http.StatusBadRequest, ErrCodeUsernameInvalid, "用户名需为 3~48 位字母、数字或 _ . -，且不可使用保留名称", nil)
	}
	if len(req.Password) < 6 {
		return nil, newPortalError(http.StatusBadRequest, ErrCodePasswordWeak, "登录密码长度不能少于 6 位", nil)
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if normalizedEmail(email) == "" || (!strings.Contains(email, "@") || !strings.Contains(email, ".") || strings.ContainsAny(email, " \t\r\n")) {
		return nil, newPortalError(http.StatusBadRequest, ErrCodeEmailInvalid, "邮箱格式不正确", nil)
	}

	if _, exists, err := s.store.GetUserByUsername(ctx, username); err != nil {
		return nil, err
	} else if exists {
		return nil, newPortalError(http.StatusConflict, ErrCodeUsernameDuplicate, "该用户名已被注册", nil)
	}
	if s.cfg.Auth != nil {
		if _, exists := s.cfg.Auth.FindUser(username); exists {
			return nil, newPortalError(http.StatusConflict, ErrCodeUsernameDuplicate, "该用户名已被注册", nil)
		}
	}

	machineID := strings.TrimSpace(req.MachineID)
	if machineID != "" && s.cfg.Licensing != nil {
		normMach, ok := licensing.ValidateMachineID(machineID)
		if !ok {
			return nil, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "设备机器码格式不合法", nil)
		}
		machineID = normMach
		if bErr := s.cfg.Licensing.ValidateAndBindAccountMachine("", "", machineID, false, clientIP); bErr != nil {
			return nil, bErr
		}
	}

	now := s.now()
	displayName := strings.TrimSpace(req.DisplayName)
	if displayName == "" {
		displayName = username
	}
	saltHex, hashHex, err := hashPasswordPBKDF2(req.Password, pbkdf2Iterations)
	if err != nil {
		return nil, err
	}

	userID := "usr_" + randHex(8)
	role := "member"
	var token string
	var friendCode string

	if s.cfg.Auth != nil {
		authUser, authTok, err := s.cfg.Auth.Register(username, req.Password, displayName)
		if err != nil {
			return nil, newPortalError(http.StatusConflict, ErrCodeUsernameDuplicate, err.Error(), nil)
		}
		userID = authUser.ID
		role = string(authUser.Role)
		friendCode = authUser.FriendCode
		token = authTok
	}

	portalUser := &PortalUser{
		ID:          userID,
		Username:    username,
		DisplayName: displayName,
		Email:       email, EmailVerified: true,
		FriendCode:         friendCode,
		PasswordHash:       hashHex,
		PasswordSalt:       saltHex,
		PasswordIterations: pbkdf2Iterations,
		Role:               role,
		Status:             "active",
		RegisteredVia:      "password_register",
		LastMachineID:      machineID,
		LastLoginIP:        clientIP,
		LastLoginAt:        &now,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	if err := s.store.CreateUser(ctx, portalUser); err != nil {
		return nil, err
	}
	if token == "" {
		token, err = s.issueAccessTokenForUser(portalUser)
		if err != nil {
			return nil, err
		}
	}
	if machineID != "" && s.cfg.Licensing != nil {
		_ = s.cfg.Licensing.ValidateAndBindAccountMachine(portalUser.ID, portalUser.Username, machineID, portalUser.Role == "admin", clientIP)
	}
	if s.cfg.Membership != nil {
		s.cfg.Membership.EnsureUserAccount(portalUser.ID, portalUser.DisplayName)
	}

	resp := &AuthSuccessResponse{
		OK:          true,
		AccessToken: token,
		Token:       token,
		IsNewUser:   true,
		User:        portalUser.PublicView(true),
		MachineID:   machineID,
		Mode:        s.cfg.Mode,
	}
	s.enrichAuthResponseWithBridge(ctx, portalUser, resp)
	return resp, nil
}

func (s *Service) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writePortalErr(w, newPortalError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 POST 请求", nil))
		return
	}
	var req LoginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "请求参数无效", nil))
		return
	}
	if req.MachineID == "" {
		req.MachineID = strings.TrimSpace(r.Header.Get(licensing.HeaderMachineID))
	}
	res, err := s.LoginUser(r.Context(), req, extractClientIP(r))
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	if res.User.Role != "admin" && s.NeedsEmail(res.User.ID) {
		mailError(w, 403, "请先使用原账号补绑邮箱")
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Service) handleSMSLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writePortalErr(w, newPortalError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 POST 请求", nil))
		return
	}
	var req SMSLoginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "请求参数无效", nil))
		return
	}
	if req.MachineID == "" {
		req.MachineID = strings.TrimSpace(r.Header.Get(licensing.HeaderMachineID))
	}
	res, err := s.SMSLoginOrRegister(r.Context(), req, extractClientIP(r))
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Service) handleMe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writePortalErr(w, newPortalError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET 请求", nil))
		return
	}
	u, err := s.authenticateStrict(r)
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	resp := map[string]any{
		"ok":   true,
		"user": u.PublicView(true),
	}
	if b, found, _ := s.store.GetWeChatBindingByUserID(r.Context(), u.ID); found && b != nil {
		resp["wechatBinding"] = map[string]any{
			"bound":     true,
			"nickname":  b.Nickname,
			"avatarUrl": b.AvatarURL,
			"boundAt":   b.BoundAt,
		}
	} else {
		resp["wechatBinding"] = map[string]any{"bound": false}
	}
	if gb, found, _ := s.store.GetOAuthBindingByUserID(r.Context(), OAuthProviderGoogle, u.ID); found && gb != nil {
		resp["googleBinding"] = map[string]any{
			"bound":     true,
			"email":     firstNonEmpty(u.GoogleEmail, gb.UnionID, u.Email),
			"nickname":  gb.Nickname,
			"avatarUrl": gb.AvatarURL,
			"boundAt":   gb.BoundAt,
		}
	} else {
		resp["googleBinding"] = map[string]any{"bound": false}
	}
	if s.cfg.Membership != nil {
		resp["wallet"] = s.buildWalletSummary(u.ID)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Service) handleWeChatQR(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writePortalErr(w, newPortalError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 POST 请求", nil))
		return
	}
	var req struct {
		ClientChannel string `json:"clientChannel"`
		MachineID     string `json:"machineId"`
		ReturnTo      string `json:"returnTo"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.MachineID == "" {
		req.MachineID = strings.TrimSpace(r.Header.Get(licensing.HeaderMachineID))
	}
	res, err := s.CreateWeChatQRSessionWithReturn(r.Context(), s.resolvePublicOrigin(r), req.ClientChannel, req.MachineID, req.ReturnTo)
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Service) handleWeChatPoll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writePortalErr(w, newPortalError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET 请求", nil))
		return
	}
	res, err := s.PollWeChatSession(r.Context(), r.URL.Query().Get("state"))
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Service) handleWeChatCallback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writePortalErr(w, newPortalError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET 请求", nil))
		return
	}
	code := r.URL.Query().Get("code")
	state := r.URL.Query().Get("state")
	res, err := s.HandleWeChatOAuthCallback(r.Context(), code, state, extractClientIP(r))
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	// Support both API JSON callers and browser redirects from WeChat Open Platform
	if strings.Contains(r.Header.Get("Accept"), "text/html") && r.URL.Query().Get("format") != "json" {
		returnTo := "/portal"
		if sess, ok, _ := s.store.GetWeChatSession(r.Context(), res.State); ok && sess != nil {
			returnTo = sanitizeRelativeReturnPath(sess.ReturnTo, "/portal")
		}
		redirectURL := returnTo + "?wechat_state=" + url.QueryEscape(res.State)
		redirectJSON, _ := json.Marshal(redirectURL)
		originJSON, _ := json.Marshal(s.resolvePublicOrigin(r))
		stateJSON, _ := json.Marshal(res.State)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprintf(w, `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><title>微信授权成功</title></head><body style="font-family:sans-serif;background:#0f172a;color:#e2e8f0;display:flex;align-items:center;justify-content:center;height:100vh;margin:0"><div style="text-align:center;padding:32px;background:#1e293b;border-radius:16px"><h2>微信授权已确认</h2><p>当前状态：%s</p><p>正在返回花花工具箱...</p><script>(function(){var target=%s,origin=%s,st=%s;try{if(window.opener&&!window.opener.closed&&origin){window.opener.postMessage({type:'huahua:wechat:state',state:st},origin);setTimeout(function(){window.close();},350);return;}}catch(e){}setTimeout(function(){window.location.href=target;},600);})();</script></div></body></html>`,
			html.EscapeString(res.Status), string(redirectJSON), string(originJSON), string(stateJSON))
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Service) handleWeChatMockScan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writePortalErr(w, newPortalError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 POST 请求", nil))
		return
	}
	var req WeChatMockScanRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "请求参数无效", nil))
		return
	}
	res, err := s.HandleWeChatMockScan(r.Context(), req, extractClientIP(r))
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Service) handleWeChatBindPhone(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writePortalErr(w, newPortalError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 POST 请求", nil))
		return
	}
	var req WeChatBindPhoneRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "请求参数无效", nil))
		return
	}
	if req.MachineID == "" {
		req.MachineID = strings.TrimSpace(r.Header.Get(licensing.HeaderMachineID))
	}
	res, err := s.BindPhoneForWeChat(r.Context(), req, extractClientIP(r))
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// =============================================================================
// Dual-End (Web + Desktop App) Unified Checkout Handlers
// =============================================================================

func (s *Service) handlePayCatalog(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writePortalErr(w, newPortalError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET 请求", nil))
		return
	}
	var plans []membership.MembershipPlan
	var products []membership.TopupProduct
	var settings membership.CatalogSettings
	if s.cfg.Membership != nil {
		plans = s.cfg.Membership.Plans()
		products = s.cfg.Membership.Products()
		settings = s.cfg.Membership.CatalogSettingsSnapshot()
	}
	var providers []payment.ProviderPublicView
	sandboxEnabled := false
	if s.cfg.Payment != nil {
		providers = s.cfg.Payment.ListProvidersPublic()
		sandboxEnabled = s.cfg.Payment.IsSandboxAllowed()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"plans":           plans,
		"products":        products,
		"welcomePoints":   settings.WelcomePoints,
		"welcomeBonusFen": settings.WelcomeBonusFen,
		"settings":        settings,
		"providers":       providers,
		"sandboxEnabled":  sandboxEnabled,
		"clientChannels":  []string{ClientChannelWeb, ClientChannelDesktopApp},
	})
}

func (s *Service) handlePayCreate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writePortalErr(w, newPortalError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 POST 请求", nil))
		return
	}
	u, err := s.authenticateStrict(r)
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	if s.cfg.Membership == nil {
		writePortalErr(w, newPortalError(http.StatusServiceUnavailable, ErrCodePaymentUnavailable, "支付网关服务尚未挂载", nil))
		return
	}

	var req struct {
		RequestID     string `json:"requestId"`
		ProductID     string `json:"productId"`
		Channel       string `json:"channel"`
		Provider      string `json:"provider"`
		SubPayType    string `json:"subPayType"`
		ClientChannel string `json:"clientChannel"` // "web" | "desktop_app"
		MachineID     string `json:"machineId"`
		TargetTeamID  string `json:"targetTeamId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "下单参数格式无效", nil))
		return
	}
	if strings.TrimSpace(req.ProductID) == "" {
		writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "请选择充值商品 productId", nil))
		return
	}

	clientCh := strings.ToLower(strings.TrimSpace(req.ClientChannel))
	if clientCh == "" {
		clientCh = ClientChannelWeb
	}
	if clientCh != ClientChannelWeb && clientCh != ClientChannelDesktopApp {
		writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "clientChannel 仅支持 web 或 desktop_app", nil))
		return
	}

	machineID := firstNonEmpty(req.MachineID, r.Header.Get(licensing.HeaderMachineID))
	if machineID != "" {
		if normMach, ok := licensing.ValidateMachineID(machineID); ok {
			machineID = normMach
		} else {
			writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "设备机器码格式不合法", nil))
			return
		}
	}

	providerID := firstNonEmpty(req.Channel, req.Provider)
	if providerID == membership.ManualProvider {
		if req.TargetTeamID != "" {
			writePortalErr(w, newPortalError(400, ErrCodeInvalidRequest, "人工充值仅支持个人账户", nil))
			return
		}
		o, err := s.cfg.Membership.CreateManualOrder(u.ID, req.ProductID, clientCh, req.RequestID)
		if err != nil {
			writePortalErr(w, newPortalError(400, ErrCodeInvalidRequest, err.Error(), nil))
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "orderId": o.ID, "orderNo": o.MerchantOrderNo, "amountFen": o.AmountFen, "amountCents": o.AmountFen, "adminContact": o.AdminContact, "status": o.Status, "order": o})
		return
	}
	if s.cfg.Payment == nil {
		writePortalErr(w, newPortalError(503, ErrCodePaymentUnavailable, "支付网关服务尚未挂载", nil))
		return
	}
	origin := s.resolvePublicOrigin(r)
	outcome, err := s.cfg.Payment.CreateOrderWithOptions(r.Context(), payment.CreateOrderOptions{
		UserID:       u.ID,
		TargetTeamID: req.TargetTeamID,
		ProductID:    req.ProductID,
		ProviderID:   providerID,
		SubPayType:   req.SubPayType,
		PublicOrigin: origin,
	})
	if err != nil {
		writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodePaymentUnavailable, err.Error(), nil))
		return
	}
	ord := outcome.Order
	s.cfg.Membership.SetOrderClientChannel(ord.ID, clientCh)
	ord.ClientChannel = clientCh

	now := s.now()
	payURL := ord.PayCodeURL
	qrCodeURL := ""
	if ord.CheckoutMode != "redirect" {
		qrCodeURL = ord.PayCodeURL
	}
	scanShortURL := outcome.ScanShortURL
	if scanShortURL == "" {
		scanShortURL = s.cfg.Payment.BuildScanShortURL(origin, ord.MerchantOrderNo)
	}
	qrContent := payment.SelectCompactQRContent(ord.PayCodeURL, scanShortURL)
	qrSVG := ""
	if qrContent != "" {
		qrSVG = GenerateQRCodeSVG(qrContent, 200)
	}
	qrImageURL := ""
	if outcome.ScanTask != nil {
		qrImageURL = outcome.ScanTask.QRImageURL
	}

	grantPts := ord.GrantMicros / membership.MicrocreditScale
	meta := &PortalOrderMeta{
		OrderID:         ord.ID,
		MerchantOrderNo: ord.MerchantOrderNo,
		UserID:          u.ID,
		ProductID:       ord.ProductID,
		ProductName:     ord.ProductName,
		Provider:        ord.Provider,
		CheckoutMode:    ord.CheckoutMode,
		ClientChannel:   clientCh,
		MachineID:       machineID,
		AmountCents:     ord.AmountFen,
		BonusFen:        ord.BonusFen,
		GrantPoints:     grantPts,
		Status:          ord.Status,
		PayURL:          payURL,
		QRCodeURL:       qrCodeURL,
		ExpiresAt:       ord.ExpiresAt,
		CreditedAt:      ord.CreditedAt,
		CreatedAt:       ord.CreatedAt,
		UpdatedAt:       now,
	}
	_ = s.store.SaveOrderMeta(r.Context(), meta)

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"orderId":       ord.ID,
		"orderNo":       ord.MerchantOrderNo,
		"productId":     ord.ProductID,
		"productName":   ord.ProductName,
		"amountCents":   ord.AmountFen,
		"amountFen":     ord.AmountFen,
		"bonusFen":      ord.BonusFen,
		"grantPoints":   grantPts,
		"channel":       ord.Provider,
		"provider":      ord.Provider,
		"subPayType":    req.SubPayType,
		"checkoutMode":  ord.CheckoutMode,
		"clientChannel": clientCh,
		"machineId":     machineID,
		"payUrl":        payURL,
		"qrCodeUrl":     qrCodeURL,
		"qrImageUrl":    qrImageURL,
		"scanShortUrl":  scanShortURL,
		"qrSvg":         qrSVG,
		"scanTask":      outcome.ScanTask,
		"status":        ord.Status,
		"expiresAt":     ord.ExpiresAt,
		"createdAt":     ord.CreatedAt,
	})
}

func (s *Service) handlePayOrder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		writePortalErr(w, newPortalError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET 或 POST 请求", nil))
		return
	}
	u, err := s.authenticateStrict(r)
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	if r.Method == http.MethodPost {
		HandleManualAction(w, r, s.cfg.Membership, u.ID)
		return
	}
	orderNo := strings.TrimSpace(r.URL.Query().Get("orderNo"))
	orderID := strings.TrimSpace(r.URL.Query().Get("orderId"))
	if orderNo == "" && orderID == "" {
		writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "缺少订单号参数 orderNo", nil))
		return
	}

	var liveOrd *membership.RechargeOrder
	if s.cfg.Membership != nil {
		if orderNo != "" {
			if o, ok := s.cfg.Membership.GetOrderByMerchantNo(orderNo); ok {
				liveOrd = o
			}
		}
		if liveOrd == nil && orderID != "" {
			if o, ok := s.cfg.Membership.GetOrder(orderID); ok {
				liveOrd = o
			}
		}
		if liveOrd == nil && orderNo != "" {
			if o, ok := s.cfg.Membership.GetOrder(orderNo); ok {
				liveOrd = o
			}
		}
	}

	if liveOrd != nil && liveOrd.Provider == membership.ManualProvider {
		if liveOrd.UserID != u.ID {
			writePortalErr(w, newPortalError(404, ErrCodeOrderNotFound, "订单不存在", nil))
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "order": mergeOrderView(liveOrd, nil), "wallet": s.buildWalletSummary(u.ID)})
		return
	}
	var meta *PortalOrderMeta
	if orderNo != "" {
		meta, _, _ = s.store.GetOrderMetaByOrderNo(r.Context(), orderNo)
	}
	if meta == nil && liveOrd != nil {
		meta, _, _ = s.store.GetOrderMetaByOrderNo(r.Context(), liveOrd.MerchantOrderNo)
	}

	if liveOrd == nil && meta == nil {
		writePortalErr(w, newPortalError(http.StatusNotFound, ErrCodeOrderNotFound, "订单不存在", nil))
		return
	}

	ownerID := ""
	if liveOrd != nil {
		ownerID = liveOrd.UserID
	} else if meta != nil {
		ownerID = meta.UserID
	}
	// STRICT IDOR PROTECTION: non-admin users can ONLY query their own orders!
	if ownerID != u.ID && u.Role != "admin" {
		writePortalErr(w, newPortalError(http.StatusForbidden, ErrCodeOrderForbidden, "无权查询他人充值订单", nil))
		return
	}

	var scanTask *payment.ScanTask
	origin := s.resolvePublicOrigin(r)
	wantSync := r.URL.Query().Get("sync") == "1" || strings.EqualFold(r.URL.Query().Get("sync"), "true")
	if liveOrd != nil && s.cfg.Payment != nil {
		if wantSync && liveOrd.Status == "pending" && liveOrd.Provider != payment.ProviderLocalSandbox {
			syncCtx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			updatedOrd, updatedTask, _ := s.cfg.Payment.SyncOrder(syncCtx, liveOrd.ID)
			cancel()
			if updatedOrd != nil {
				liveOrd = updatedOrd
			}
			scanTask = updatedTask
		}
		if scanTask == nil {
			scanTask = s.cfg.Payment.EnsureScanTaskForOrder(liveOrd, origin)
		}
	}

	merged := mergeOrderView(liveOrd, meta)
	scanShortURL := ""
	qrSVG := ""
	if scanTask != nil {
		scanShortURL = scanTask.ScanShortURL
		qrSVG = scanTask.QRSvg
		if qrSVG == "" && scanTask.QRContent != "" {
			qrSVG = GenerateQRCodeSVG(scanTask.QRContent, 200)
		}
	} else if merged != nil && merged.MerchantOrderNo != "" {
		scanShortURL = strings.TrimRight(origin, "/") + "/api/v1/payment/go/" + merged.MerchantOrderNo
		qrContent := payment.SelectCompactQRContent(firstNonEmpty(merged.QRCodeURL, merged.PayURL), scanShortURL)
		if qrContent != "" {
			qrSVG = GenerateQRCodeSVG(qrContent, 200)
		}
	}

	resp := map[string]any{
		"ok":           true,
		"order":        merged,
		"scanShortUrl": scanShortURL,
		"qrSvg":        qrSVG,
	}
	if scanTask != nil {
		resp["scanTask"] = scanTask
	}
	if s.cfg.Membership != nil {
		resp["wallet"] = s.buildWalletSummary(ownerID)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Service) collectUnifiedBilling(ctx context.Context, userID, channelFilter string) ([]*PortalOrderMeta, []membership.LedgerEntry, map[string]any, map[string]any) {
	byOrderNo := make(map[string]*PortalOrderMeta)
	if metas, _, err := s.store.ListOrderMetasByUser(ctx, userID, "", 0, 500); err == nil {
		for _, m := range metas {
			cp := *m
			byOrderNo[m.MerchantOrderNo] = &cp
		}
	}
	var ledgers []membership.LedgerEntry
	var giftBalanceFen int64
	var wallet map[string]any
	var report membership.LedgerReport
	if s.cfg.Membership != nil {
		st, plan, rawLedgers, liveOrders, r := s.cfg.Membership.BillingState(userID)
		wallet = walletSummary(st, plan)
		report = r
		if st != nil {
			giftBalanceFen = st.GiftBalanceFen
		}
		ledgers = rawLedgers
		for _, lo := range liveOrders {
			merged := mergeOrderView(lo, byOrderNo[lo.MerchantOrderNo])
			byOrderNo[merged.MerchantOrderNo] = merged
		}
	}

	var totalPaidFen, totalOrderBonusFen, totalGrantPoints int64
	var totalOrders, paidOrders, webOrders, appOrders int
	all := make([]*PortalOrderMeta, 0, len(byOrderNo))
	for _, item := range byOrderNo {
		totalOrders++
		if item.ClientChannel == ClientChannelWeb {
			webOrders++
		} else {
			appOrders++
		}
		if item.Status == "credited" || item.Status == "paid" {
			paidOrders++
			totalPaidFen += item.AmountCents
			totalOrderBonusFen += item.BonusFen
			totalGrantPoints += item.GrantPoints
		}
		if channelFilter != "" && item.ClientChannel != channelFilter {
			continue
		}
		all = append(all, item)
	}
	sort.Slice(all, func(i, j int) bool {
		return all[i].CreatedAt.After(all[j].CreatedAt)
	})

	// Total bonus received across both orders & direct welcome/admin grants
	var totalLedgerBonusFen int64
	for _, le := range ledgers {
		if le.DeltaBonusFen > 0 {
			totalLedgerBonusFen += le.DeltaBonusFen
		}
	}
	effectiveTotalBonusFen := totalLedgerBonusFen
	if totalOrderBonusFen > effectiveTotalBonusFen {
		effectiveTotalBonusFen = totalOrderBonusFen
	}

	summary := map[string]any{
		"receivedFen": report.ReceivedFen, "refundedFen": report.RefundedFen, "netReceivedFen": report.NetReceivedFen,
		"totalOrders":      totalOrders,
		"paidOrders":       paidOrders,
		"webOrders":        webOrders,
		"appOrders":        appOrders,
		"totalPaidFen":     totalPaidFen,
		"totalPaidYuan":    float64(totalPaidFen) / 100.0,
		"totalBonusFen":    effectiveTotalBonusFen,
		"totalBonusYuan":   float64(effectiveTotalBonusFen) / 100.0,
		"giftBalanceFen":   giftBalanceFen,
		"giftBalanceYuan":  float64(giftBalanceFen) / 100.0,
		"totalGrantPoints": totalGrantPoints,
	}
	if ledgers == nil {
		ledgers = []membership.LedgerEntry{}
	}
	return all, ledgers, summary, wallet
}

func (s *Service) handlePayOrders(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writePortalErr(w, newPortalError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET 请求", nil))
		return
	}
	u, err := s.authenticateStrict(r)
	if err != nil {
		writeAnyErr(w, err)
		return
	}

	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(r.URL.Query().Get("pageSize"))
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	channelFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("clientChannel")))

	all, ledgers, summary, wallet := s.collectUnifiedBilling(r.Context(), u.ID, channelFilter)

	total := len(all)
	offset := (page - 1) * pageSize
	paged := []*PortalOrderMeta{}
	if offset < total {
		end := offset + pageSize
		if end > total {
			end = total
		}
		paged = all[offset:end]
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"page":     page,
		"pageSize": pageSize,
		"total":    total,
		"orders":   paged,
		"ledgers":  ledgers,
		"summary":  summary,
		"wallet":   wallet,
	})
}

func (s *Service) handleBillingStatement(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writePortalErr(w, newPortalError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET 请求", nil))
		return
	}
	u, err := s.authenticateStrict(r)
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	channelFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("clientChannel")))
	orders, ledgers, summary, wallet := s.collectUnifiedBilling(r.Context(), u.ID, channelFilter)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"unified": true,
		"user":    u.PublicView(true),
		"wallet":  wallet,
		"summary": summary,
		"orders":  orders,
		"ledgers": ledgers,
	})
}

func mergeOrderView(live *membership.RechargeOrder, meta *PortalOrderMeta) *PortalOrderMeta {
	if live == nil && meta == nil {
		return nil
	}
	out := &PortalOrderMeta{}
	if meta != nil {
		*out = *meta
	}
	if live != nil {
		out.AdminContact = live.AdminContact
		out.RejectionReason = live.RejectionReason
		out.ReportedAt = live.ReportedAt
		out.CancelledAt = live.CancelledAt
		out.OrderID = live.ID
		out.MerchantOrderNo = live.MerchantOrderNo
		out.UserID = live.UserID
		out.ProductID = live.ProductID
		out.ProductName = live.ProductName
		out.Provider = live.Provider
		out.CheckoutMode = live.CheckoutMode
		out.AmountCents = live.AmountFen
		out.BonusFen = live.BonusFen
		out.GrantPoints = live.GrantMicros / membership.MicrocreditScale
		out.Status = live.Status
		out.ProviderTradeNo = live.ProviderTradeNo
		out.ExpiresAt = live.ExpiresAt
		out.CreditedAt = live.CreditedAt
		out.CreatedAt = live.CreatedAt
		if out.PayURL == "" {
			out.PayURL = live.PayCodeURL
		}
		if out.QRCodeURL == "" && live.CheckoutMode != "redirect" {
			out.QRCodeURL = live.PayCodeURL
		}
		if live.ClientChannel != "" {
			out.ClientChannel = live.ClientChannel
		}
		if out.ClientChannel == "" {
			out.ClientChannel = ClientChannelDesktopApp
		}
	}
	return out
}

// =============================================================================
// Device Status & Site Info & Admin APIs
// =============================================================================

func (s *Service) handleDeviceStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writePortalErr(w, newPortalError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET 请求", nil))
		return
	}
	u, err := s.authenticateStrict(r)
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	if s.cfg.Licensing == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"message": "未挂载一机一码授权引擎",
		})
		return
	}
	reqMach := firstNonEmpty(r.URL.Query().Get("machineId"), r.Header.Get(licensing.HeaderMachineID), u.LastMachineID)
	machineID, mErr := s.cfg.Licensing.ResolveRequestMachineID(r, reqMach)
	if mErr != nil {
		writeAnyErr(w, mErr)
		return
	}
	st, err := s.cfg.Licensing.GetStatus(r.Context(), machineID, u.ID, extractClientIP(r))
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"status": st,
	})
}

func (s *Service) handlePublicSiteInfo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writePortalErr(w, newPortalError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET 请求", nil))
		return
	}
	origin := s.resolvePublicOrigin(r)
	cfg, _ := s.store.GetSiteConfig(r.Context())
	// 6.9.9 HttpWebRequest uses site-info with no browser headers.
	view := cfg.PublicView()
	w.Header().Set("Cache-Control", "no-store")
	if r.UserAgent() == "" && r.Header.Get("Accept") == "" && r.Header.Get("X-Forwarded-Proto") == "https" && view != nil {
		view.FilmSources, view.MusicSources = s.playerChannels(r)
	}
	gg := s.effectiveGoogleConfig(origin)
	googleClientID := ""
	if gg.Enabled && gg.Configured {
		googleClientID = gg.ClientID
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                   true,
		"siteConfig":           view,
		"mode":                 s.cfg.Mode,
		"emailConfigured":      s.EmailReady(),
		"passwordResetEnabled": s.EmailReady(),
		"googleEnabled":        gg.Enabled && gg.Configured,
		"googleClientId":       googleClientID,
		"googleRedirectUri":    gg.EffectiveRedirectURI,
	})
}

func (s *Service) handleAdminOverview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writePortalErr(w, newPortalError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET 请求", nil))
		return
	}
	adminUser, err := s.requireAdmin(r)
	if err != nil {
		writeAnyErr(w, err)
		return
	}

	users, totalUsers, _ := s.store.ListUsers(r.Context(), 0, 100)
	publicUsers := make([]PortalUserPublic, 0, len(users))
	for _, u := range users {
		publicUsers = append(publicUsers, u.PublicView(false))
	}
	bindings, _ := s.store.ListOAuthBindings(r.Context())
	siteCfg, _ := s.store.GetSiteConfig(r.Context())
	defaults := DefaultSiteConfig(s.now())
	if siteCfg == nil {
		siteCfg = defaults
	}
	view := *siteCfg
	if view.FilmSources == "" {
		view.FilmSources = defaults.FilmSources
	}
	if view.MusicSources == "" {
		view.MusicSources = defaults.MusicSources
	}
	stats := s.store.Stats(r.Context())
	dbPingOK := s.store.Ping(r.Context()) == nil

	var payProviders []payment.ProviderPublicView
	if s.cfg.Payment != nil {
		payProviders = s.cfg.Payment.ListProvidersPublic()
	}

	var machineCount, licenseCount int
	if s.cfg.Licensing != nil {
		lics, machs, _, _, _ := s.cfg.Licensing.ListAdminOverview()
		machineCount = len(machs)
		licenseCount = len(lics)
	}

	origin := s.resolvePublicOrigin(r)
	gg := s.effectiveGoogleConfig(origin)

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"operator":   adminUser.PublicView(false),
		"database":   map[string]any{"healthy": dbPingOK, "stats": stats},
		"siteConfig": view,
		"integrations": map[string]any{
			"googleEnabled":     gg.Enabled && gg.Configured,
			"googleClientIdSet": gg.ClientID != "",
			"googleSecretSet":   gg.ClientSecret != "",
			"googleRedirectUri": gg.EffectiveRedirectURI,
		},
		"paymentProviders": payProviders,
		"licensingSummary": map[string]any{
			"machinesCount": machineCount,
			"licensesCount": licenseCount,
		},
		"totalUsers":    totalUsers,
		"users":         publicUsers,
		"oauthBindings": bindings,
	})
}

func (s *Service) handleAdminSiteConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut && r.Method != http.MethodPost {
		writePortalErr(w, newPortalError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 PUT/POST 请求", nil))
		return
	}
	if _, err := s.requireAdmin(r); err != nil {
		writeAnyErr(w, err)
		return
	}
	s.mediaChangeMu.Lock()
	defer s.mediaChangeMu.Unlock()
	cur, err := s.store.GetSiteConfig(r.Context())
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	if cur == nil {
		cur = DefaultSiteConfig(s.now())
	}
	previous := *cur
	var req struct {
		FilmSources            *string `json:"filmSources"`
		MusicSources           *string `json:"musicSources"`
		SiteName               *string `json:"siteName"`
		Subtitle               *string `json:"subtitle"`
		Announcement           *string `json:"announcement"`
		DownloadWinURL         *string `json:"downloadWinUrl"`
		DownloadMacURL         *string `json:"downloadMacUrl"`
		SupportContact         *string `json:"supportContact"`
		RegionTag              *string `json:"regionTag"`
		AllowFreeRegister      *bool   `json:"allowFreeRegister"`
		RequireWeChatPhoneBind *bool   `json:"requireWeChatPhoneBind"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "配置格式无效", nil))
		return
	}
	if req.FilmSources != nil {
		raw := strings.TrimSpace(*req.FilmSources)
		if raw != "" {
			var rows []struct{ Name, Url, Kind string }
			if len(raw) > 65536 || json.Unmarshal([]byte(raw), &rows) != nil || len(rows) == 0 || len(rows) > 100 {
				writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "影视源需要 1–100 条 JSON 记录", nil))
				return
			}
			seenURLs := map[string]bool{}
			for index := range rows {
				row := &rows[index]
				if row.Kind == "" {
					row.Kind = "cms"
				}
				row.Url = strings.TrimSpace(row.Url)
				address, err := url.Parse(row.Url)
				if err != nil || address.Hostname() == "" || address.User != nil || address.Fragment != "" || (address.Port() != "" && !(address.Scheme == "https" && address.Port() == "443")) || seenURLs[row.Url] || len(row.Name) > 160 || (address.Scheme != "https" && address.Scheme != "http") || strings.TrimSpace(row.Name) == "" || (row.Kind != "cms" && row.Kind != "cms-xml") {
					writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "影视源名称、地址或类型不正确", nil))
					return
				}
				seenURLs[row.Url] = true
			}
			data, _ := json.Marshal(rows)
			raw = string(data)
		}
		cur.FilmSources = raw
	}
	if req.MusicSources != nil {
		var selected []string
		seen := map[string]bool{}
		for _, id := range strings.Fields(strings.NewReplacer(",", " ", "，", " ").Replace(strings.ToLower(*req.MusicSources))) {
			if !strings.Contains(",changqing,flower,grass,huanyin,huibq,ikun,juhe,lx,qdy,sixyin,", ","+id+",") {
				writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "不支持的洛雪音源："+id, nil))
				return
			}
			if !seen[id] {
				selected = append(selected, id)
				seen[id] = true
			}
		}
		cur.MusicSources = strings.Join(selected, ",")
	}
	if req.SiteName != nil && strings.TrimSpace(*req.SiteName) != "" {
		cur.SiteName = strings.TrimSpace(*req.SiteName)
	}
	if req.Subtitle != nil {
		cur.Subtitle = strings.TrimSpace(*req.Subtitle)
	}
	if req.Announcement != nil {
		cur.Announcement = strings.TrimSpace(*req.Announcement)
	}
	if req.DownloadWinURL != nil {
		cleanWin := strings.TrimSpace(*req.DownloadWinURL)
		if err := validateSafePortalURL(cleanWin); err != nil {
			writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "downloadWinUrl "+err.Error(), nil))
			return
		}
		cur.DownloadWinURL = cleanWin
	}
	if req.DownloadMacURL != nil {
		cleanMac := strings.TrimSpace(*req.DownloadMacURL)
		if err := validateSafePortalURL(cleanMac); err != nil {
			writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "downloadMacUrl "+err.Error(), nil))
			return
		}
		cur.DownloadMacURL = cleanMac
	}
	if req.SupportContact != nil {
		cur.SupportContact = strings.TrimSpace(*req.SupportContact)
	}
	if req.RegionTag != nil {
		cur.RegionTag = strings.TrimSpace(*req.RegionTag)
	}
	if req.AllowFreeRegister != nil {
		cur.AllowFreeRegister = *req.AllowFreeRegister
	}
	if req.RequireWeChatPhoneBind != nil {
		cur.RequireWeChatPhoneBind = *req.RequireWeChatPhoneBind
	}
	if s.MediaImpact != nil && (req.MusicSources != nil || req.FilmSources != nil) {
		old := s.siteSources(&previous)
		next := s.siteSources(cur)
		if !s.confirmMediaRemoval(w, r, old, next) {
			return
		}
	}
	if err := s.store.SaveSiteConfig(r.Context(), cur); err != nil {
		writeAnyErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"siteConfig": cur,
	})
}

// validateSafePortalURL strictly restricts non-empty URLs to https://, http://, or single-slash relative paths ("/...")
// to block javascript:, data:, vbscript:, and protocol-relative open redirects ("//...").
func validateSafePortalURL(raw string) error {
	v := strings.TrimSpace(raw)
	if v == "" {
		return nil
	}
	for _, r := range v {
		if r < 0x20 || r == 0x7f {
			return errors.New("链接包含非法控制字符")
		}
	}
	if strings.HasPrefix(v, "/") {
		if strings.HasPrefix(v, "//") || strings.HasPrefix(v, "/\\") {
			return errors.New("不允许使用协议相对路径 //")
		}
		return nil
	}
	u, err := url.Parse(v)
	if err != nil {
		return errors.New("链接格式无效")
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if (scheme != "https" && scheme != "http") || strings.TrimSpace(u.Host) == "" {
		return errors.New("仅允许 https://、http:// 或以 / 开头的相对路径，严禁 javascript:/data:/vbscript: 协议")
	}
	return nil
}

// =============================================================================
// Token Issuance, Strict Authentication & Helpers
// =============================================================================

func (s *Service) issueAccessTokenForUser(u *PortalUser) (string, error) {
	if s.cfg.Auth != nil {
		role := auth.RoleMember
		if u.Role == "admin" {
			role = auth.RoleAdmin
		}
		_, token, err := s.cfg.Auth.SyncExternalUserAndIssueToken(u.ID, u.Username, u.DisplayName, role)
		if err != nil {
			return "", newPortalError(http.StatusForbidden, ErrCodeAccountDisabled, err.Error(), nil)
		}
		return token, nil
	}
	return s.signFallbackJWT(u)
}

func (s *Service) authenticateStrict(r *http.Request) (*PortalUser, error) {
	rawToken := extractPortalToken(r)
	if rawToken == "" {
		return nil, newPortalError(http.StatusUnauthorized, ErrCodeUnauthorized, "请先登录后访问", nil)
	}

	if s.cfg.Auth != nil {
		_, authUser, err := s.cfg.Auth.AuthenticateToken(rawToken)
		if err != nil {
			return nil, newPortalError(http.StatusUnauthorized, ErrCodeUnauthorized, err.Error(), nil)
		}
		if u, found, _ := s.store.GetUserByID(r.Context(), authUser.ID); found && u != nil {
			u.Role = string(authUser.Role)
			u.Status = string(authUser.Status)
			return u, nil
		}
		return &PortalUser{
			ID:          authUser.ID,
			Username:    authUser.Username,
			DisplayName: authUser.DisplayName,
			Role:        string(authUser.Role),
			Status:      string(authUser.Status),
			CreatedAt:   authUser.CreatedAt,
			UpdatedAt:   authUser.UpdatedAt,
		}, nil
	}

	uid, err := s.verifyFallbackJWT(rawToken)
	if err != nil {
		return nil, newPortalError(http.StatusUnauthorized, ErrCodeUnauthorized, "访问令牌无效或已过期", nil)
	}
	u, found, err := s.store.GetUserByID(r.Context(), uid)
	if err != nil || !found || u == nil {
		return nil, newPortalError(http.StatusUnauthorized, ErrCodeUnauthorized, "账号不存在或会话已失效", nil)
	}
	if u.Status != "active" {
		return nil, newPortalError(http.StatusForbidden, ErrCodeAccountDisabled, "账号已被禁用", nil)
	}
	return u, nil
}

func (s *Service) requireAdmin(r *http.Request) (*PortalUser, error) {
	u, err := s.authenticateStrict(r)
	if err != nil {
		return nil, err
	}
	if u.Role != "admin" && !adminaccess.Granted(r, u.ID) {
		return nil, newPortalError(http.StatusForbidden, ErrCodeForbidden, "需要管理员权限访问后台管理门户", nil)
	}
	return u, nil
}

// CheckAdminStatus evaluates whether r carries a valid usportal session token/cookie and whether the user is an admin.
func (s *Service) CheckAdminStatus(r *http.Request) (userID string, isAuthed bool, isAdmin bool) {
	if s == nil || r == nil {
		return "", false, false
	}
	u, err := s.authenticateStrict(r)
	if err != nil || u == nil {
		return "", false, false
	}
	return u.ID, true, strings.EqualFold(strings.TrimSpace(u.Role), "admin")
}

func extractPortalToken(r *http.Request) string {
	if r == nil {
		return ""
	}
	authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
	if strings.HasPrefix(strings.ToLower(authHeader), "bearer ") {
		if tok := strings.TrimSpace(authHeader[7:]); tok != "" {
			return tok
		}
	}
	if q := strings.TrimSpace(r.URL.Query().Get("token")); q != "" {
		return q
	}
	if c, err := r.Cookie("huahua_portal_token"); err == nil && strings.TrimSpace(c.Value) != "" {
		return strings.TrimSpace(c.Value)
	}
	return ""
}

func (s *Service) signFallbackJWT(u *PortalUser) (string, error) {
	now := s.now()
	hdr, _ := json.Marshal(map[string]string{"alg": "HS256", "typ": "JWT"})
	claims, _ := json.Marshal(map[string]any{
		"sub":      u.ID,
		"userId":   u.ID,
		"username": u.Username,
		"role":     u.Role,
		"iat":      now.Unix(),
		"exp":      now.Add(s.fallbackTTL).Unix(),
	})
	input := base64.RawURLEncoding.EncodeToString(hdr) + "." + base64.RawURLEncoding.EncodeToString(claims)
	mac := hmac.New(sha256.New, s.fallbackKey)
	_, _ = mac.Write([]byte(input))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return input + "." + sig, nil
}

func (s *Service) verifyFallbackJWT(token string) (string, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return "", errors.New("malformed jwt")
	}
	input := parts[0] + "." + parts[1]
	mac := hmac.New(sha256.New, s.fallbackKey)
	_, _ = mac.Write([]byte(input))
	expected := mac.Sum(nil)
	actual, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || subtle.ConstantTimeCompare(actual, expected) != 1 {
		return "", errors.New("invalid signature")
	}
	rawClaims, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", err
	}
	var c struct {
		UserID string `json:"userId"`
		Exp    int64  `json:"exp"`
	}
	if err := json.Unmarshal(rawClaims, &c); err != nil || c.UserID == "" {
		return "", errors.New("invalid claims")
	}
	if s.now().Unix() > c.Exp {
		return "", errors.New("token expired")
	}
	return c.UserID, nil
}

func (s *Service) handleAdminMembershipCatalog(w http.ResponseWriter, r *http.Request) {
	adminUser, err := s.requireAdmin(r)
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	if s.cfg.Membership == nil {
		writePortalErr(w, newPortalError(http.StatusServiceUnavailable, ErrCodePaymentUnavailable, "会员积分引擎尚未挂载", nil))
		return
	}
	switch r.Method {
	case http.MethodGet:
		cfg := s.cfg.Membership.GetCatalogConfig()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"plans":    cfg.Plans,
			"products": cfg.Products,
			"settings": cfg.Settings,
		})
	case http.MethodPut, http.MethodPost:
		var in membership.CatalogUpdateInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "套餐与赠金配置 JSON 格式无效", nil))
			return
		}
		cfg, err := s.cfg.Membership.UpdateCatalogConfig(in, adminUser.Username)
		if err != nil {
			writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, err.Error(), nil))
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"plans":    cfg.Plans,
			"products": cfg.Products,
			"settings": cfg.Settings,
		})
	default:
		writePortalErr(w, newPortalError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET/PUT/POST 请求", nil))
	}
}

func (s *Service) handleAdminMembershipGrant(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writePortalErr(w, newPortalError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 POST 请求", nil))
		return
	}
	adminUser, err := s.requireAdmin(r)
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	if s.cfg.Membership == nil || s.cfg.Auth == nil {
		writePortalErr(w, newPortalError(http.StatusServiceUnavailable, ErrCodePaymentUnavailable, "会员积分引擎尚未挂载", nil))
		return
	}
	var req struct {
		Kind     string `json:"kind"`
		UserID   string `json:"userId"`
		Username string `json:"username"`
		Points   int64  `json:"points"`
		BonusFen int64  `json:"bonusFen"`
		Note     string `json:"note"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "发放参数格式无效", nil))
		return
	}
	targetID := strings.TrimSpace(req.UserID)
	if targetID == "" && strings.TrimSpace(req.Username) != "" {
		if u, found, _ := s.store.GetUserByUsername(r.Context(), req.Username); found && u != nil {
			targetID = u.ID
		} else if s.cfg.Auth != nil {
			if au, ok := s.cfg.Auth.FindUser(req.Username); ok && au != nil {
				targetID = au.ID
			}
		}
	}
	if targetID == "" {
		writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "请指定目标用户 userId 或 username", nil))
		return
	}
	var st *membership.UserMembershipState
	target, found := s.cfg.Auth.FindUser(targetID)
	if !found || target == nil || target.ID != targetID {
		writePortalErr(w, newPortalError(400, ErrCodeInvalidRequest, "用户不存在", nil))
		return
	}
	switch req.Kind {
	case "month":
		if req.Points != 0 || req.BonusFen != 0 {
			writePortalErr(w, newPortalError(400, ErrCodeInvalidRequest, "会员不能与积分或金额同时发放", nil))
			return
		}
		st, err = s.cfg.Membership.AdminGiftMonth(target.ID, req.Note, adminUser.ID, target.CreatedAt)
	case "points", "":
		if req.Points > 100000000 || (req.Kind == "points" && req.BonusFen != 0) {
			writePortalErr(w, newPortalError(400, ErrCodeInvalidRequest, "积分发放参数无效", nil))
			return
		}
		st, err = s.cfg.Membership.AdminGrantUserCredits(target.ID, req.Points, req.BonusFen, req.Note, adminUser.ID)
	default:
		writePortalErr(w, newPortalError(400, ErrCodeInvalidRequest, "发放类型无效", nil))
		return
	}
	if err != nil {
		writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, err.Error(), nil))
		return
	}
	adminaccess.GrantDiff(r, target.ID, req.Points, req.BonusFen, req.Kind == "month")
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"user":   st,
		"wallet": s.buildWalletSummary(targetID),
	})
}

func (s *Service) buildWalletSummary(userID string) map[string]any {
	if s.cfg.Membership == nil {
		return nil
	}
	st, plan, _, _ := s.cfg.Membership.GetState(userID)
	return walletSummary(st, plan)
}
func walletSummary(st *membership.UserMembershipState, plan membership.MembershipPlan) map[string]any {
	if st == nil {
		return nil
	}
	scale := float64(membership.MicrocreditScale)
	return map[string]any{
		"currentTier":     st.CurrentTier,
		"planName":        plan.Name,
		"tierExpiresAt":   st.TierExpiresAt,
		"reservedPoints":  float64(st.ReservedMicros) / scale,
		"subPoints":       float64(st.SubAvailableMicros) / scale,
		"topupPoints":     float64(st.TopupAvailableMicros) / scale,
		"totalPoints":     float64(st.TotalAvailableMicros()) / scale,
		"giftBalanceFen":  st.GiftBalanceFen,
		"giftBalanceYuan": float64(st.GiftBalanceFen) / 100.0,
		"version":         st.Version,
	}
}

func (s *Service) resolvePublicOrigin(r *http.Request) string {
	if strings.TrimSpace(s.cfg.PublicURL) != "" {
		return strings.TrimRight(strings.TrimSpace(s.cfg.PublicURL), "/")
	}
	if r == nil {
		return "http://127.0.0.1:8080"
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	host := strings.TrimSpace(r.Header.Get("X-Forwarded-Host"))
	if host == "" {
		host = strings.TrimSpace(r.Host)
	}
	if host == "" {
		host = "127.0.0.1:8080"
	}
	return scheme + "://" + host
}

func extractClientIP(r *http.Request) string {
	if r == nil {
		return "127.0.0.1"
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		if first := strings.TrimSpace(strings.Split(xff, ",")[0]); first != "" {
			return first
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri
	}
	if host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr)); err == nil && host != "" {
		return host
	}
	if addr := strings.TrimSpace(r.RemoteAddr); addr != "" {
		return addr
	}
	return "127.0.0.1"
}

func writeJSON(w http.ResponseWriter, code int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(payload)
}

func writePortalErr(w http.ResponseWriter, pe *PortalError) {
	if pe == nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "内部服务错误"})
		return
	}
	body := map[string]any{
		"ok":        false,
		"error":     pe.Message,
		"code":      pe.Code,
		"errorCode": pe.Code,
	}
	for k, v := range pe.Details {
		body[k] = v
	}
	status := pe.HTTPStatus
	if status == 0 {
		status = http.StatusBadRequest
	}
	writeJSON(w, status, body)
}

func writeAnyErr(w http.ResponseWriter, err error) {
	if err == nil {
		return
	}
	var pe *PortalError
	if errors.As(err, &pe) {
		writePortalErr(w, pe)
		return
	}
	var le *licensing.LicenseError
	if errors.As(err, &le) {
		status := le.HTTPStatus
		if status == 0 {
			status = http.StatusForbidden
		}
		writeJSON(w, status, map[string]any{
			"ok":        false,
			"error":     le.Message,
			"code":      le.ErrorCode,
			"errorCode": le.ErrorCode,
		})
		return
	}
	writeJSON(w, http.StatusBadRequest, map[string]any{
		"ok":    false,
		"error": err.Error(),
	})
}

// WebmasterPortalSnapshot exposes safe portal configuration, OAuth readiness, and user binding counts for the unified Webmaster Dashboard.
type WebmasterPortalSnapshot struct {
	SiteConfig       SiteConfig
	Stats            StoreStats
	WeChatOAuthReady bool
	WeChatDevMock    bool
	GoogleOAuthReady bool
	WeChatBoundUsers int
	GoogleBoundUsers int
	PhoneVerified    int
}

func (s *Service) SnapshotForWebmaster(ctx context.Context) WebmasterPortalSnapshot {
	cfg, _ := s.store.GetSiteConfig(ctx)
	if cfg == nil {
		cfg = DefaultSiteConfig(s.now())
	}
	stats := s.store.Stats(ctx)
	origin := strings.TrimRight(strings.TrimSpace(s.cfg.PublicURL), "/")
	if origin == "" {
		origin = "http://127.0.0.1:8080"
	}

	gg := s.effectiveGoogleConfig(origin)

	users, _, _ := s.store.ListUsers(ctx, 0, 5000)
	wxBound, ggBound, phoneVer := 0, 0, 0
	for _, u := range users {
		if u == nil {
			continue
		}
		if u.WeChatBound {
			wxBound++
		}
		if u.GoogleBound {
			ggBound++
		}
		if u.PhoneVerified && strings.TrimSpace(u.Phone) != "" {
			phoneVer++
		}
	}

	return WebmasterPortalSnapshot{
		SiteConfig: *cfg.PublicView(),
		Stats:      stats,

		GoogleOAuthReady: gg.Enabled && gg.Configured,
		WeChatBoundUsers: wxBound,
		GoogleBoundUsers: ggBound,
		PhoneVerified:    phoneVer,
	}
}

// SyncSiteAnnouncement updates SiteConfig.Announcement when the webmaster publishes a website announcement.
func (s *Service) SyncSiteAnnouncement(ctx context.Context, text string) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return
	}
	cur, _ := s.store.GetSiteConfig(ctx)
	if cur == nil {
		cur = DefaultSiteConfig(s.now())
	}
	cur.Announcement = trimmed
	cur.UpdatedAt = s.now()
	_ = s.store.SaveSiteConfig(ctx, cur)
}

// HandleManualAction uses the caller identity from the authenticated route only.
func HandleManualAction(w http.ResponseWriter, r *http.Request, engine *membership.Engine, uid string) {
	if r.Method != http.MethodPost {
		writePortalErr(w, newPortalError(405, ErrCodeInvalidRequest, "仅支持 POST 请求", nil))
		return
	}
	if engine == nil || uid == "" {
		writePortalErr(w, newPortalError(403, ErrCodeOrderForbidden, "账户不可用", nil))
		return
	}
	var req struct {
		OrderID string `json:"orderId"`
		Action  string `json:"action"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writePortalErr(w, newPortalError(400, ErrCodeInvalidRequest, "订单参数无效", nil))
		return
	}
	o, err := engine.ApplyManualAction(uid, req.OrderID, req.Action)
	if err == membership.ErrManualOrderMissing {
		writePortalErr(w, newPortalError(404, ErrCodeOrderNotFound, err.Error(), nil))
		return
	}
	if err != nil {
		writePortalErr(w, newPortalError(409, ErrCodeInvalidRequest, err.Error(), nil))
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "order": o, "status": o.Status})
}
