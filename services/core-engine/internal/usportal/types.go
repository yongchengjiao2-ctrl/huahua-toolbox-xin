package usportal

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/licensing"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/payment"
)

// Error codes returned by usportal HTTP endpoints.
const (
	ErrCodeInvalidRequest          = "INVALID_REQUEST"
	ErrCodePhoneInvalid            = "PHONE_INVALID"
	ErrCodePhoneDuplicate          = "PHONE_ALREADY_REGISTERED"
	ErrCodeUsernameInvalid         = "USERNAME_INVALID"
	ErrCodeUsernameDuplicate       = "USERNAME_ALREADY_EXISTS"
	ErrCodePasswordWeak            = "PASSWORD_TOO_SHORT"
	ErrCodeRegisterClosed          = "FREE_REGISTER_DISABLED"
	ErrCodeSMSCooldown             = "SMS_COOLDOWN"
	ErrCodeSMSDailyLimit           = "SMS_DAILY_LIMIT_EXCEEDED"
	ErrCodeSMSInvalid              = "SMS_CODE_INVALID"
	ErrCodeSMSExpired              = "SMS_CODE_EXPIRED"
	ErrCodeSMSLocked               = "SMS_CODE_LOCKED"
	ErrCodeSMSDeliveryFailed       = "SMS_DELIVERY_FAILED"
	ErrCodeInvalidCredentials      = "INVALID_CREDENTIALS"
	ErrCodeAccountDisabled         = "ACCOUNT_DISABLED"
	ErrCodeUnauthorized            = "UNAUTHORIZED"
	ErrCodeForbidden               = "FORBIDDEN"
	ErrCodeWeChatSessionNotFound   = "WECHAT_SESSION_NOT_FOUND"
	ErrCodeWeChatSessionExpired    = "WECHAT_SESSION_EXPIRED"
	ErrCodeWeChatMockDisabled      = "WECHAT_MOCK_DISABLED"
	ErrCodeWeChatOAuthFailed       = "WECHAT_OAUTH_FAILED"
	ErrCodeBindTokenInvalid        = "BIND_TOKEN_INVALID"
	ErrCodeBindTokenExpired        = "BIND_TOKEN_EXPIRED"
	ErrCodePhoneAlreadyBoundWeChat = "PHONE_ALREADY_BOUND_WECHAT"
	ErrCodeWeChatAlreadyBound      = "WECHAT_ALREADY_BOUND_OTHER_USER"
	ErrCodeOrderNotFound           = "ORDER_NOT_FOUND"
	ErrCodeOrderForbidden          = "ORDER_FORBIDDEN"
	ErrCodePaymentUnavailable      = "PAYMENT_UNAVAILABLE"
	ErrCodeGoogleOAuthDisabled     = "GOOGLE_OAUTH_DISABLED"
	ErrCodeGoogleOAuthFailed       = "GOOGLE_OAUTH_FAILED"
	ErrCodeGoogleStateInvalid      = "GOOGLE_STATE_INVALID"
	ErrCodeGoogleAlreadyBound      = "GOOGLE_ALREADY_BOUND_OTHER_USER"
	ErrCodeOAuthCodeInvalid        = "OAUTH_EXCHANGE_CODE_INVALID"
	ErrCodeEmailInvalid            = "EMAIL_INVALID"
)

// SMS scenes / purposes.
const (
	SMSSceneRegister   = "register"
	SMSSceneBindPhone  = "bind_phone"
	SMSSceneLogin      = "login"
	SMSSceneWeChatBind = "wechat_bind"
	SMSScenePhoneBind  = "phone_bind"
)

// WeChat QR session statuses.
const (
	WeChatStatusPending       = "pending"
	WeChatStatusScanned       = "scanned"
	WeChatStatusNeedBindPhone = "need_bind_phone"
	WeChatStatusAuthenticated = "authenticated"
	WeChatStatusExpired       = "expired"
)

// OAuth providers.
const (
	OAuthProviderWeChatOpen = "wechat_open"
	OAuthProviderGoogle     = "google_oauth"
)

// Client channels for dual-end checkout.
const (
	ClientChannelWeb        = "web"
	ClientChannelDesktopApp = "desktop_app"
)

// Database drivers supported by Store / SQL adapter.
const (
	DBDriverLocalStore = "local_store"
	DBDriverPostgres   = "postgres"
	DBDriverMySQL      = "mysql"
	DBDriverSQLite     = "sqlite"
)

// PortalError represents a structured domain/HTTP error.
type PortalError struct {
	HTTPStatus int            `json:"-"`
	Code       string         `json:"code"`
	Message    string         `json:"error"`
	Details    map[string]any `json:"details,omitempty"`
}

func (e *PortalError) Error() string {
	if e == nil {
		return ""
	}
	if e.Code != "" {
		return fmt.Sprintf("%s: %s", e.Code, e.Message)
	}
	return e.Message
}

func newPortalError(status int, code, msg string, details map[string]any) *PortalError {
	return &PortalError{
		HTTPStatus: status,
		Code:       code,
		Message:    msg,
		Details:    details,
	}
}

// Config configures the usportal Service.
type Config struct {
	DataDir   string
	Mode      string // "local" | "server"
	PublicURL string

	// Database configuration (HUAHUA_DB_DRIVER / HUAHUA_DB_DSN)
	DBDriver string
	DBDSN    string

	// SMS gateway configuration (production defaults SMSDevEcho=false)
	SMSProvider       string // "local" | "webhook" | "aliyun" | "tencent" | "twilio"
	SMSWebhookURL     string
	SMSWebhookToken   string
	SMSSignName       string
	SMSTemplateCode   string
	TwilioSID         string
	TwilioAuthToken   string
	TwilioFrom        string
	SMSDevEcho        bool
	SMSDisableDevEcho bool

	// WeChat Open Platform Web QR Login configuration (production defaults WeChatDevMock=false)
	WeChatAppID       string
	WeChatAppSecret   string
	WeChatRedirectURI string
	WeChatAPIBase     string // defaults to https://api.weixin.qq.com
	WeChatDevMock     bool

	// Google OAuth 2.0 / One-Tap Email Login configuration
	GoogleClientID     string
	GoogleClientSecret string
	GoogleRedirectURI  string
	GoogleAuthURL      string // defaults to https://accounts.google.com/o/oauth2/v2/auth
	GoogleTokenURL     string // defaults to https://oauth2.googleapis.com/token
	GoogleUserInfoURL  string // defaults to https://openidconnect.googleapis.com/v1/userinfo
	GoogleTokenInfoURL string // defaults to https://oauth2.googleapis.com/tokeninfo

	// Core engine integrations (optional in isolated tests, wired in production main.go)
	Auth       *auth.Service
	Membership *membership.Engine
	Payment    *payment.Gateway
	Licensing  *licensing.Engine

	HTTPClient *http.Client
	Now        func() time.Time
}

// ConfigFromEnv populates a Config from standard HUAHUA_* environment variables while
// keeping production-safe defaults (SMSDevEcho=false, WeChatDevMock=false).
func ConfigFromEnv(dataDir, mode, publicURL string) Config {
	driver := strings.ToLower(strings.TrimSpace(os.Getenv("HUAHUA_DB_DRIVER")))
	if driver == "" {
		driver = DBDriverLocalStore
	}
	smsProvider := strings.ToLower(strings.TrimSpace(os.Getenv("HUAHUA_SMS_PROVIDER")))
	if smsProvider == "" {
		smsProvider = "local"
	}
	return Config{
		DataDir:            dataDir,
		Mode:               mode,
		PublicURL:          strings.TrimRight(strings.TrimSpace(publicURL), "/"),
		DBDriver:           driver,
		DBDSN:              strings.TrimSpace(os.Getenv("HUAHUA_DB_DSN")),
		SMSProvider:        smsProvider,
		SMSWebhookURL:      strings.TrimSpace(os.Getenv("HUAHUA_SMS_WEBHOOK_URL")),
		SMSWebhookToken:    strings.TrimSpace(os.Getenv("HUAHUA_SMS_WEBHOOK_TOKEN")),
		SMSSignName:        strings.TrimSpace(os.Getenv("HUAHUA_SMS_SIGN_NAME")),
		SMSTemplateCode:    strings.TrimSpace(os.Getenv("HUAHUA_SMS_TEMPLATE_CODE")),
		TwilioSID:          strings.TrimSpace(os.Getenv("HUAHUA_TWILIO_ACCOUNT_SID")),
		TwilioAuthToken:    strings.TrimSpace(os.Getenv("HUAHUA_TWILIO_AUTH_TOKEN")),
		TwilioFrom:         strings.TrimSpace(os.Getenv("HUAHUA_TWILIO_FROM")),
		SMSDevEcho:         parseEnvBool("HUAHUA_SMS_DEV_ECHO"),
		SMSDisableDevEcho:  parseEnvBool("HUAHUA_SMS_DISABLE_DEV_ECHO"),
		WeChatAppID:        strings.TrimSpace(os.Getenv("HUAHUA_WECHAT_OPEN_APP_ID")),
		WeChatAppSecret:    strings.TrimSpace(os.Getenv("HUAHUA_WECHAT_OPEN_APP_SECRET")),
		WeChatRedirectURI:  strings.TrimSpace(os.Getenv("HUAHUA_WECHAT_OPEN_REDIRECT_URI")),
		WeChatAPIBase:      strings.TrimRight(strings.TrimSpace(os.Getenv("HUAHUA_WECHAT_API_BASE")), "/"),
		WeChatDevMock:      parseEnvBool("HUAHUA_WECHAT_DEV_MOCK"),
		GoogleClientID:     strings.TrimSpace(os.Getenv("HUAHUA_GOOGLE_CLIENT_ID")),
		GoogleClientSecret: strings.TrimSpace(os.Getenv("HUAHUA_GOOGLE_CLIENT_SECRET")),
		GoogleRedirectURI:  strings.TrimSpace(os.Getenv("HUAHUA_GOOGLE_REDIRECT_URI")),
		GoogleAuthURL:      strings.TrimSpace(os.Getenv("HUAHUA_GOOGLE_AUTH_URL")),
		GoogleTokenURL:     strings.TrimSpace(os.Getenv("HUAHUA_GOOGLE_TOKEN_URL")),
		GoogleUserInfoURL:  strings.TrimSpace(os.Getenv("HUAHUA_GOOGLE_USERINFO_URL")),
		GoogleTokenInfoURL: strings.TrimSpace(os.Getenv("HUAHUA_GOOGLE_TOKENINFO_URL")),
	}
}

func parseEnvBool(key string) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	return v == "1" || v == "true" || v == "yes" || v == "on"
}

// PortalUser persists user identity, verified phone, password hash, and registration provenance.
type PortalUser struct {
	ID                 string     `json:"id"`
	Username           string     `json:"username"`
	DisplayName        string     `json:"displayName"`
	Phone              string     `json:"phone,omitempty"`
	PhoneVerified      bool       `json:"phoneVerified"`
	Email              string     `json:"email,omitempty"`
	EmailVerified      bool       `json:"emailVerified,omitempty"`
	AvatarURL          string     `json:"avatarUrl,omitempty"`
	FriendCode         string     `json:"friendCode,omitempty"`
	PasswordHash       string     `json:"passwordHash,omitempty"`
	PasswordSalt       string     `json:"passwordSalt,omitempty"`
	PasswordIterations int        `json:"passwordIterations,omitempty"`
	Role               string     `json:"role"`          // "member" | "admin"
	Status             string     `json:"status"`        // "active" | "disabled" | "revoked"
	RegisteredVia      string     `json:"registeredVia"` // "free_register" | "wechat_bind_phone" | "google_oauth" | "legacy_sync"
	WeChatBound        bool       `json:"wechatBound"`
	WeChatNickname     string     `json:"wechatNickname,omitempty"`
	GoogleBound        bool       `json:"googleBound,omitempty"`
	GoogleEmail        string     `json:"googleEmail,omitempty"`
	LastMachineID      string     `json:"lastMachineId,omitempty"`
	LastLoginIP        string     `json:"lastLoginIp,omitempty"`
	LastLoginAt        *time.Time `json:"lastLoginAt,omitempty"`
	CreatedAt          time.Time  `json:"createdAt"`
	UpdatedAt          time.Time  `json:"updatedAt"`
}

// PortalUserPublic strips password hashes/salts and optionally masks phone for display.
type PortalUserPublic struct {
	ID             string     `json:"id"`
	Username       string     `json:"username"`
	DisplayName    string     `json:"displayName"`
	Phone          string     `json:"phone,omitempty"`
	PhoneMasked    string     `json:"phoneMasked,omitempty"`
	PhoneVerified  bool       `json:"phoneVerified"`
	Email          string     `json:"email,omitempty"`
	EmailVerified  bool       `json:"emailVerified,omitempty"`
	AvatarURL      string     `json:"avatarUrl,omitempty"`
	FriendCode     string     `json:"friendCode,omitempty"`
	Role           string     `json:"role"`
	Status         string     `json:"status"`
	RegisteredVia  string     `json:"registeredVia"`
	WeChatBound    bool       `json:"wechatBound"`
	WeChatNickname string     `json:"wechatNickname,omitempty"`
	GoogleBound    bool       `json:"googleBound,omitempty"`
	GoogleEmail    string     `json:"googleEmail,omitempty"`
	LastMachineID  string     `json:"lastMachineId,omitempty"`
	LastLoginAt    *time.Time `json:"lastLoginAt,omitempty"`
	CreatedAt      time.Time  `json:"createdAt"`
	UpdatedAt      time.Time  `json:"updatedAt"`
}

func (u *PortalUser) PublicView(includeFullPhone bool) PortalUserPublic {
	if u == nil {
		return PortalUserPublic{}
	}
	pub := PortalUserPublic{
		ID:             u.ID,
		Username:       u.Username,
		DisplayName:    u.DisplayName,
		PhoneMasked:    MaskPhone(u.Phone),
		PhoneVerified:  u.PhoneVerified,
		Email:          u.Email,
		EmailVerified:  u.EmailVerified,
		AvatarURL:      u.AvatarURL,
		FriendCode:     u.FriendCode,
		Role:           u.Role,
		Status:         u.Status,
		RegisteredVia:  u.RegisteredVia,
		WeChatBound:    u.WeChatBound,
		WeChatNickname: u.WeChatNickname,
		GoogleBound:    u.GoogleBound,
		GoogleEmail:    u.GoogleEmail,
		LastMachineID:  u.LastMachineID,
		LastLoginAt:    u.LastLoginAt,
		CreatedAt:      u.CreatedAt,
		UpdatedAt:      u.UpdatedAt,
	}
	if includeFullPhone {
		pub.Phone = u.Phone
	}
	return pub
}

// OAuthBinding maps a third-party identity (e.g. WeChat Open Platform OpenID/UnionID) to a PortalUser.
type OAuthBinding struct {
	ID        string    `json:"id"`
	UserID    string    `json:"userId"`
	Provider  string    `json:"provider"` // "wechat_open"
	OpenID    string    `json:"openId"`
	UnionID   string    `json:"unionId,omitempty"`
	Nickname  string    `json:"nickname,omitempty"`
	AvatarURL string    `json:"avatarUrl,omitempty"`
	BoundAt   time.Time `json:"boundAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// SMSCodeRecord stores hashed one-time verification codes with brute-force lockout protection.
type SMSCodeRecord struct {
	ID          string    `json:"id"`
	Phone       string    `json:"phone"`
	Scene       string    `json:"scene"`
	CodeHash    string    `json:"codeHash"`
	Salt        string    `json:"salt"`
	ClientIP    string    `json:"clientIp"`
	Attempts    int       `json:"attempts"`
	MaxAttempts int       `json:"maxAttempts"`
	Used        bool      `json:"used"`
	Invalidated bool      `json:"invalidated"`
	ExpiresAt   time.Time `json:"expiresAt"`
	CreatedAt   time.Time `json:"createdAt"`
}

// WeChatQRSession tracks the QR scan state machine.
type WeChatQRSession struct {
	State              string     `json:"state"`
	Status             string     `json:"status"` // pending | scanned | need_bind_phone | authenticated | expired
	Mode               string     `json:"mode"`   // official | dev_mock
	AuthorizeURL       string     `json:"authorizeUrl"`
	QRSVG              string     `json:"qrSvg,omitempty"`
	OpenID             string     `json:"openId,omitempty"`
	UnionID            string     `json:"unionId,omitempty"`
	Nickname           string     `json:"nickname,omitempty"`
	AvatarURL          string     `json:"avatarUrl,omitempty"`
	BindToken          string     `json:"bindToken,omitempty"`
	BindTokenUsed      bool       `json:"bindTokenUsed,omitempty"`
	BindTokenExpiresAt *time.Time `json:"bindTokenExpiresAt,omitempty"`
	UserID             string     `json:"userId,omitempty"`
	AccessToken        string     `json:"accessToken,omitempty"`
	ClientChannel      string     `json:"clientChannel,omitempty"`
	MachineID          string     `json:"machineId,omitempty"`
	ReturnTo           string     `json:"returnTo,omitempty"`
	ExpiresAt          time.Time  `json:"expiresAt"`
	CreatedAt          time.Time  `json:"createdAt"`
	UpdatedAt          time.Time  `json:"updatedAt"`
}

// PortalOrderMeta enriches membership.RechargeOrder with clientChannel ("web" | "desktop_app") and machineId.
type PortalOrderMeta struct {
	RejectionReason string     `json:"rejectionReason,omitempty"`
	AdminContact    string     `json:"adminContact,omitempty"`
	ReportedAt      *time.Time `json:"reportedAt,omitempty"`
	CancelledAt     *time.Time `json:"cancelledAt,omitempty"`
	OrderID         string     `json:"orderId"`
	MerchantOrderNo string     `json:"orderNo"`
	UserID          string     `json:"userId"`
	ProductID       string     `json:"productId"`
	ProductName     string     `json:"productName"`
	Provider        string     `json:"channel"`
	CheckoutMode    string     `json:"checkoutMode"`
	ClientChannel   string     `json:"clientChannel"` // "web" | "desktop_app"
	MachineID       string     `json:"machineId,omitempty"`
	AmountCents     int64      `json:"amountCents"`
	BonusFen        int64      `json:"bonusFen"`
	GrantPoints     int64      `json:"grantPoints"`
	Status          string     `json:"status"`
	PayURL          string     `json:"payUrl,omitempty"`
	QRCodeURL       string     `json:"qrCodeUrl,omitempty"`
	ProviderTradeNo string     `json:"providerTradeNo,omitempty"`
	ExpiresAt       *time.Time `json:"expiresAt,omitempty"`
	CreditedAt      *time.Time `json:"creditedAt,omitempty"`
	CreatedAt       time.Time  `json:"createdAt"`
	UpdatedAt       time.Time  `json:"updatedAt"`
}

// SiteConfig stores editable US-server portal configuration.
type SiteConfig struct {
	ChannelVersion         int       `json:"channelVersion,omitempty"`
	FilmSources            string    `json:"filmSources"`
	MusicSources           string    `json:"musicSources"`
	SiteName               string    `json:"siteName"`
	Subtitle               string    `json:"subtitle"`
	Announcement           string    `json:"announcement"`
	DownloadWinURL         string    `json:"downloadWinUrl"`
	DownloadMacURL         string    `json:"downloadMacUrl"`
	SupportContact         string    `json:"supportContact"`
	RegionTag              string    `json:"regionTag"`
	AllowFreeRegister      bool      `json:"allowFreeRegister"`
	RequireWeChatPhoneBind bool      `json:"requireWeChatPhoneBind"`
	UpdatedAt              time.Time `json:"updatedAt"`
}

// StoreStats provides database health & row count visibility for the admin portal.
type StoreStats struct {
	ActiveDriver     string `json:"activeDriver"`
	ConfiguredDriver string `json:"configuredDriver"`
	DSNMergedHint    string `json:"dsnMasked"`
	SQLDriverReady   bool   `json:"sqlDriverReady"`
	FallbackActive   bool   `json:"fallbackActive"`
	FallbackReason   string `json:"fallbackReason,omitempty"`
	UsersCount       int    `json:"usersCount"`
	OAuthCount       int    `json:"oauthBindingsCount"`
	ActiveSMSCount   int    `json:"activeSmsCodesCount"`
	WeChatSessCount  int    `json:"wechatSessionsCount"`
	OrderMetaCount   int    `json:"orderMetasCount"`
	WALRecordsCount  int    `json:"walRecordsCount"`
	StorageFile      string `json:"storageFile,omitempty"`
}

// DefaultSiteConfig returns the initial website portal configuration.
// PublicView returns the site settings that are safe for unauthenticated clients.
// Source configuration stays server-side and is available through admin APIs only.
func (c *SiteConfig) PublicView() *SiteConfig {
	if c == nil {
		return nil
	}
	view := *c
	view.FilmSources = ""
	view.MusicSources = ""
	return &view
}

func DefaultSiteConfig(now time.Time) *SiteConfig {
	return &SiteConfig{
		ChannelVersion: 2,
		FilmSources:    `[{"Name":"360资源","Url":"https://360zy.com/api.php/provide/vod/","Kind":"cms"},{"Name":"非凡资源","Url":"https://ffzy5.tv/api.php/provide/vod/","Kind":"cms"},{"Name":"柚子资源 · 俊于线路","Url":"https://api.yzzy-api.com/inc/api.php","Kind":"cms-xml"},{"Name":"360资源 · 东篱线路","Url":"https://360zy.com/api.php/seaxml/vod/","Kind":"cms"},{"Name":"红牛资源","Url":"https://www.hongniuzy2.com/api.php/provide/vod/","Kind":"cms"},{"Name":"金鹰资源","Url":"https://jyzyapi.com/api.php/provide/vod/","Kind":"cms"},{"Name":"魔都资源","Url":"https://www.moduzy.com/api.php/provide/vod/","Kind":"cms"},{"Name":"爱坤资源","Url":"https://ikunzyapi.com/api.php/provide/vod/","Kind":"cms"},{"Name":"茅台资源","Url":"https://caiji.maotaizy.cc/api.php/provide/vod/","Kind":"cms"}]`,
		MusicSources:   "flower,grass",

		SiteName:               "花花工具箱 · 云端创作者门户",
		Subtitle:               "自由注册 · 微信扫码绑手机 · 网页与客户端统一收银台 · 美国节点高速测试",
		Announcement:           "美服测试节点已就绪（HTTP/3 QUIC + 自动 HTTPS）。支持自由注册、微信扫码绑定手机号、网页/App双端同步充值。",
		DownloadWinURL:         "/downloads/HuahuaToolbox-Setup-x64.exe",
		DownloadMacURL:         "/downloads/HuahuaToolbox-macOS-arm64.dmg",
		SupportContact:         "support@huahua-toolbox.example",
		RegionTag:              "US-West Testnet",
		AllowFreeRegister:      true,
		RequireWeChatPhoneBind: true,
		UpdatedAt:              now,
	}
}
