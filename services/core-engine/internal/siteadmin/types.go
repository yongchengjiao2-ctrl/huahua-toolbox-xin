package siteadmin

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

// SecretMask is the canonical masked string returned by all GET APIs for encrypted secrets.
const SecretMask = "******"

// Error codes returned in structured JSON error payloads.
const (
	ErrCodeInvalidRequest     = "INVALID_REQUEST"
	ErrCodeUnauthorized       = "UNAUTHORIZED"
	ErrCodeForbidden          = "FORBIDDEN"
	ErrCodeNotFound           = "NOT_FOUND"
	ErrCodeConflict           = "CONFLICT"
	ErrCodeBotBlocked         = "BOT_BLOCKED"
	ErrCodeUserBanned         = "USER_BANNED"
	ErrCodeHumanCheckRequired = "HUMAN_CHECK_REQUIRED"
	ErrCodeHumanTokenInvalid  = "HUMAN_TOKEN_INVALID"
	ErrCodeChallengeInvalid   = "CHALLENGE_INVALID"
	ErrCodeUnsafeURL          = "UNSAFE_URL"
	ErrCodeDownloadNotFound   = "DOWNLOAD_NOT_FOUND"
	ErrCodeInternal           = "INTERNAL_ERROR"
)

// Login methods recorded in unified login audit logs.
const (
	LoginMethodPassword     = "password"
	LoginMethodSMS          = "sms"
	LoginMethodWeChatQR     = "wechat_qr"
	LoginMethodTokenRefresh = "token_refresh"
)

// Client surfaces across the unified Huahua Toolbox ecosystem.
const (
	SurfaceWebsite        = "website"
	SurfaceDownloadCenter = "download_center"
	SurfaceDesktopApp     = "desktop_app"
)

// Admin operations supported by AdminOperateUser.
const (
	ActionRevokeSessions  = "revoke_sessions"
	ActionBan             = "ban"
	ActionUnban           = "unban"
	ActionMarkBot         = "mark_bot"
	ActionUnmarkBot       = "unmark_bot"
	ActionForceHumanCheck = "force_human_check"
	ActionClearHumanCheck = "clear_human_check"
)

// Supported payment channels for payout destination routing.
const (
	ChannelAlipay       = "alipay"
	ChannelWeChatNative = "wechat_native"
	ChannelEpay         = "epay"
	ChannelXunHuPay     = "xunhupay"
	ChannelZhiFuFM      = "zhifufm"
)

// Payment environments.
const (
	EnvSandbox    = "sandbox"
	EnvProduction = "production"
)

// Order payout statuses.
const (
	PayoutStatusPending  = "pending"
	PayoutStatusPaid     = "paid"
	PayoutStatusRefunded = "refunded"
)

// Anti-bot verification providers.
const (
	AntiBotProviderBuiltin     = "builtin_challenge"
	AntiBotProviderTurnstile   = "cloudflare_turnstile"
	AntiBotProviderRecaptchaV3 = "recaptcha_v3"
	AntiBotProviderAWSWAF      = "aws_waf_captcha"
)

// Anti-bot protected scenes.
const (
	SceneRegister   = "register"
	SceneLogin      = "login"
	SceneSMS        = "sms"
	SceneWeChatBind = "wechat_bind"
	SceneDownload   = "download"
)

// Software release channels and download delivery modes.
const (
	ReleaseChannelStable    = "stable"
	ReleaseChannelBeta      = "beta"
	DownloadModeLocalFile   = "local_file"
	DownloadModeCDNRedirect = "cdn_redirect"
)

// SiteAdminError is a typed domain error carrying HTTP status and machine-readable code.
type SiteAdminError struct {
	Status  int
	Code    string
	Message string
	Details any
}

func (e *SiteAdminError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("siteadmin error (%s)", e.Code)
}

func newSiteError(status int, code, message string, details any) *SiteAdminError {
	return &SiteAdminError{
		Status:  status,
		Code:    code,
		Message: message,
		Details: details,
	}
}

// Config configures the unified siteadmin engine.
type Config struct {
	DataDir             string
	MasterKey           []byte // Optional 32-byte AES-256 master key; loaded/created in <DataDir>/.master-key if empty.
	HTTPClient          *http.Client
	Now                 func() time.Time
	OnUserAction        func(userID, action, reason string) error
	ExternalSQLSyncHook ExternalSQLSyncHook
}

// ExternalSQLSyncHook is invoked after durable state commits with a read-only fused snapshot
// whose schema aligns 1:1 with deploy/aws-us-east-2/migrations/002_fusion_*.sql.
type ExternalSQLSyncHook func(ctx context.Context, eventType string, snapshot StoreSnapshot) error

// =============================================================================
// Module 1: Unified Login Audit & User Risk Control
// =============================================================================

// LoginAuditEvent captures every authentication event across website, download center, and desktop app.
type LoginAuditEvent struct {
	ID            string    `json:"id"`
	UserID        string    `json:"userId"`
	Username      string    `json:"username"`
	Phone         string    `json:"phone,omitempty"`
	Method        string    `json:"method"`        // password | sms | wechat_qr | token_refresh
	ClientSurface string    `json:"clientSurface"` // website | download_center | desktop_app
	IP            string    `json:"ip"`
	UserAgent     string    `json:"userAgent,omitempty"`
	MachineID     string    `json:"machineId,omitempty"`
	HumanVerified bool      `json:"humanVerified"`
	IsBotSuspect  bool      `json:"isBotSuspect"`
	RiskReason    string    `json:"riskReason,omitempty"`
	Success       bool      `json:"success"`
	FailureReason string    `json:"failureReason,omitempty"`
	CreatedAt     time.Time `json:"createdAt"`
}

// LoginLogFilter filters paginated login audit queries.
type LoginLogFilter struct {
	Username       string
	UserID         string
	IP             string
	MachineID      string
	ClientSurface  string
	OnlyBotSuspect bool
	OnlyFailed     bool
	Page           int
	PageSize       int
}

// LoginLogPage holds paginated login audit entries.
type LoginLogPage struct {
	Items    []LoginAuditEvent `json:"items"`
	Total    int               `json:"total"`
	Page     int               `json:"page"`
	PageSize int               `json:"pageSize"`
}

// UserRiskRecord tracks per-account moderation, ban, bot status, and forced human verification.
type UserRiskRecord struct {
	UserID               string     `json:"userId"`
	Username             string     `json:"username,omitempty"`
	Phone                string     `json:"phone,omitempty"`
	Banned               bool       `json:"banned"`
	BanReason            string     `json:"banReason,omitempty"`
	BannedAt             *time.Time `json:"bannedAt,omitempty"`
	IsBot                bool       `json:"isBot"`
	BotReason            string     `json:"botReason,omitempty"`
	BotFlaggedAt         *time.Time `json:"botFlaggedAt,omitempty"`
	BotFlaggedBy         string     `json:"botFlaggedBy,omitempty"` // "auto" or admin username
	ForceHumanCheck      bool       `json:"forceHumanCheck"`
	LastSessionRevokeAt  *time.Time `json:"lastSessionRevokeAt,omitempty"`
	LastLoginIP          string     `json:"lastLoginIp,omitempty"`
	LastMachineID        string     `json:"lastMachineId,omitempty"`
	LastLoginAt          *time.Time `json:"lastLoginAt,omitempty"`
	FailedChallengeCount int        `json:"failedChallengeCount"`
	AuditNote            string     `json:"auditNote,omitempty"`
	UpdatedBy            string     `json:"updatedBy,omitempty"`
	UpdatedAt            time.Time  `json:"updatedAt"`
}

// UserRiskFilter filters paginated account risk listings.
type UserRiskFilter struct {
	UserID     string
	Username   string
	OnlyBot    bool
	OnlyBanned bool
	Page       int
	PageSize   int
}

// UserRiskPage holds paginated account risk records.
type UserRiskPage struct {
	Items    []UserRiskRecord `json:"items"`
	Total    int              `json:"total"`
	Page     int              `json:"page"`
	PageSize int              `json:"pageSize"`
}

// AdminUserActionRequest describes an administrative control action against a target account.
type AdminUserActionRequest struct {
	UserID   string `json:"userId"`
	Username string `json:"username,omitempty"`
	Action   string `json:"action"` // revoke_sessions | ban | unban | mark_bot | unmark_bot | force_human_check | clear_human_check
	Reason   string `json:"reason,omitempty"`
	Actor    string `json:"actor,omitempty"`
}

// AdminUserActionLog records every admin action executed on an account for compliance audit.
type AdminUserActionLog struct {
	ID        string    `json:"id"`
	UserID    string    `json:"userId"`
	Username  string    `json:"username,omitempty"`
	Action    string    `json:"action"`
	Reason    string    `json:"reason,omitempty"`
	Actor     string    `json:"actor"`
	CreatedAt time.Time `json:"createdAt"`
}

// UserBlockCheckResult summarizes pre-flight risk checks for login/register/download gates.
type UserBlockCheckResult struct {
	Blocked         bool   `json:"blocked"`
	IsBot           bool   `json:"isBot"`
	IsBanned        bool   `json:"isBanned"`
	IPBlacklisted   bool   `json:"ipBlacklisted"`
	ForceHumanCheck bool   `json:"forceHumanCheck"`
	Reason          string `json:"reason,omitempty"`
}

// =============================================================================
// Module 2: Payment Destinations ("Where Funds Settle") & Payout Ledger
// =============================================================================

// PaymentDestination models a configured receiving account / settlement destination for a payment channel.
// SecretConfig is accepted on write, encrypted with AES-256-GCM at rest, and always masked as "******" on read.
type PaymentDestination struct {
	ID               string            `json:"id"`
	Channel          string            `json:"channel"`          // alipay | wechat_native | epay | xunhupay | zhifufm
	Label            string            `json:"label"`            // e.g. 主营对公支付宝账户
	BeneficiaryName  string            `json:"beneficiaryName"`  // 收款主体名称
	AccountMasked    string            `json:"accountMasked"`    // 脱敏账号 e.g. hua***@studio.com
	SettlementTarget string            `json:"settlementTarget"` // 结算去向 e.g. 招商银行对公基本户尾号6618
	MerchantID       string            `json:"merchantId"`
	NotifyURL        string            `json:"notifyUrl,omitempty"`
	Environment      string            `json:"environment"` // sandbox | production
	IsDefault        bool              `json:"isDefault"`
	Enabled          bool              `json:"enabled"`
	SecretConfig     map[string]string `json:"secretConfig,omitempty"`
	HasSecretConfig  bool              `json:"hasSecretConfig"`
	SecretKeys       []string          `json:"secretKeys,omitempty"`
	CreatedAt        time.Time         `json:"createdAt"`
	UpdatedAt        time.Time         `json:"updatedAt"`
}

// PersistedPaymentDestination is the on-disk & SQL-snapshot representation with encrypted secrets ONLY.
type PersistedPaymentDestination struct {
	ID                 string    `json:"id"`
	Channel            string    `json:"channel"`
	Label              string    `json:"label"`
	BeneficiaryName    string    `json:"beneficiaryName"`
	AccountMasked      string    `json:"accountMasked"`
	SettlementTarget   string    `json:"settlementTarget"`
	MerchantID         string    `json:"merchantId"`
	NotifyURL          string    `json:"notifyUrl,omitempty"`
	Environment        string    `json:"environment"`
	IsDefault          bool      `json:"isDefault"`
	Enabled            bool      `json:"enabled"`
	SecretConfigCipher string    `json:"secretConfigCipher,omitempty"` // AES-256-GCM ciphertext; NEVER plaintext!
	SecretKeys         []string  `json:"secretKeys,omitempty"`
	CreatedAt          time.Time `json:"createdAt"`
	UpdatedAt          time.Time `json:"updatedAt"`
}

// OrderPayoutRecord permanently snapshots which payment destination received an order.
type OrderPayoutRecord struct {
	ID               string     `json:"id"`
	OrderNo          string     `json:"orderNo"`
	UserID           string     `json:"userId"`
	Username         string     `json:"username,omitempty"`
	MachineID        string     `json:"machineId,omitempty"`
	Channel          string     `json:"channel"`
	ClientSurface    string     `json:"clientSurface"` // website | desktop_app
	AmountCents      int64      `json:"amountCents"`
	Status           string     `json:"status"` // pending | paid | refunded
	DestinationID    string     `json:"destinationId"`
	DestinationLabel string     `json:"destinationLabel"`
	SettlementTarget string     `json:"settlementTarget"`
	BeneficiaryName  string     `json:"beneficiaryName,omitempty"`
	PaidAt           *time.Time `json:"paidAt,omitempty"`
	CreatedAt        time.Time  `json:"createdAt"`
	UpdatedAt        time.Time  `json:"updatedAt"`
}

// PayoutLedgerFilter filters the financial reconciliation ledger.
type PayoutLedgerFilter struct {
	DestinationID string
	Channel       string
	Status        string
	ClientSurface string
	UserID        string
	OrderNo       string
	Page          int
	PageSize      int
}

// DestinationPayoutSummary aggregates revenue and client-surface mix per receiving destination.
type DestinationPayoutSummary struct {
	DestinationID      string  `json:"destinationId"`
	Channel            string  `json:"channel"`
	DestinationLabel   string  `json:"destinationLabel"`
	SettlementTarget   string  `json:"settlementTarget"`
	BeneficiaryName    string  `json:"beneficiaryName,omitempty"`
	AccountMasked      string  `json:"accountMasked,omitempty"`
	TotalOrders        int     `json:"totalOrders"`
	PaidOrders         int     `json:"paidOrders"`
	RefundedOrders     int     `json:"refundedOrders"`
	TotalPaidCents     int64   `json:"totalPaidCents"`
	TotalPaidYuan      float64 `json:"totalPaidYuan"`
	TodayPaidCents     int64   `json:"todayPaidCents"`
	TodayPaidYuan      float64 `json:"todayPaidYuan"`
	WebsiteOrders      int     `json:"websiteOrders"`
	DesktopOrders      int     `json:"desktopOrders"`
	WebsitePaidCents   int64   `json:"websitePaidCents"`
	DesktopPaidCents   int64   `json:"desktopPaidCents"`
	WebsiteRatio       float64 `json:"websiteRatio"`
	DesktopRatio       float64 `json:"desktopRatio"`
	WebsiteAmountRatio float64 `json:"websiteAmountRatio"`
	DesktopAmountRatio float64 `json:"desktopAmountRatio"`
}

// PayoutLedgerReport is returned by GET /api/v1/site-admin/payment-ledger.
type PayoutLedgerReport struct {
	GeneratedAt     time.Time                  `json:"generatedAt"`
	TotalOrders     int                        `json:"totalOrders"`
	TotalPaidOrders int                        `json:"totalPaidOrders"`
	TotalPaidCents  int64                      `json:"totalPaidCents"`
	TotalPaidYuan   float64                    `json:"totalPaidYuan"`
	TodayPaidCents  int64                      `json:"todayPaidCents"`
	TodayPaidYuan   float64                    `json:"todayPaidYuan"`
	WebsiteOrders   int                        `json:"websiteOrders"`
	DesktopOrders   int                        `json:"desktopOrders"`
	WebsiteRatio    float64                    `json:"websiteRatio"`
	DesktopRatio    float64                    `json:"desktopRatio"`
	ByDestination   []DestinationPayoutSummary `json:"byDestination"`
	Items           []OrderPayoutRecord        `json:"items"`
	TotalItems      int                        `json:"totalItems"`
	Page            int                        `json:"page"`
	PageSize        int                        `json:"pageSize"`
}

// =============================================================================
// Module 3: Anti-Bot Human Verification & Risk Engine
// =============================================================================

// AntiBotConfig is the admin API view of anti-bot settings (ProviderSecret is always masked on GET).
type AntiBotConfig struct {
	Enabled              bool      `json:"enabled"`
	Provider             string    `json:"provider"` // builtin_challenge | cloudflare_turnstile | recaptcha_v3 | aws_waf_captcha
	SiteKey              string    `json:"siteKey"`
	ProviderSecret       string    `json:"providerSecret,omitempty"` // Masked as "******" on GET when configured
	HasProviderSecret    bool      `json:"hasProviderSecret"`
	RequireOnRegister    bool      `json:"requireOnRegister"`
	RequireOnLogin       bool      `json:"requireOnLogin"`
	RequireOnSms         bool      `json:"requireOnSms"`
	RequireOnWechatBind  bool      `json:"requireOnWechatBind"`
	RequireOnDownload    bool      `json:"requireOnDownload"`
	AutoFlagBotThreshold int       `json:"autoFlagBotThreshold"`
	BlockFlaggedBots     bool      `json:"blockFlaggedBots"`
	IPWhitelist          []string  `json:"ipWhitelist"`
	IPBlacklist          []string  `json:"ipBlacklist"`
	UpdatedBy            string    `json:"updatedBy,omitempty"`
	UpdatedAt            time.Time `json:"updatedAt"`
}

// PersistedAntiBotConfig stores ProviderSecret encrypted with AES-256-GCM.
type PersistedAntiBotConfig struct {
	Enabled              bool      `json:"enabled"`
	Provider             string    `json:"provider"`
	SiteKey              string    `json:"siteKey"`
	ProviderSecretCipher string    `json:"providerSecretCipher,omitempty"` // AES-256-GCM ciphertext; NEVER plaintext!
	RequireOnRegister    bool      `json:"requireOnRegister"`
	RequireOnLogin       bool      `json:"requireOnLogin"`
	RequireOnSms         bool      `json:"requireOnSms"`
	RequireOnWechatBind  bool      `json:"requireOnWechatBind"`
	RequireOnDownload    bool      `json:"requireOnDownload"`
	AutoFlagBotThreshold int       `json:"autoFlagBotThreshold"`
	BlockFlaggedBots     bool      `json:"blockFlaggedBots"`
	IPWhitelist          []string  `json:"ipWhitelist"`
	IPBlacklist          []string  `json:"ipBlacklist"`
	UpdatedBy            string    `json:"updatedBy,omitempty"`
	UpdatedAt            time.Time `json:"updatedAt"`
}

// AntiBotConfigUpdate accepts partial or full updates from the admin panel.
type AntiBotConfigUpdate struct {
	Enabled              *bool     `json:"enabled"`
	Provider             *string   `json:"provider"`
	SiteKey              *string   `json:"siteKey"`
	ProviderSecret       *string   `json:"providerSecret"`
	ClearProviderSecret  bool      `json:"clearProviderSecret,omitempty"`
	RequireOnRegister    *bool     `json:"requireOnRegister"`
	RequireOnLogin       *bool     `json:"requireOnLogin"`
	RequireOnSms         *bool     `json:"requireOnSms"`
	RequireOnWechatBind  *bool     `json:"requireOnWechatBind"`
	RequireOnDownload    *bool     `json:"requireOnDownload"`
	AutoFlagBotThreshold *int      `json:"autoFlagBotThreshold"`
	BlockFlaggedBots     *bool     `json:"blockFlaggedBots"`
	IPWhitelist          *[]string `json:"ipWhitelist"`
	IPBlacklist          *[]string `json:"ipBlacklist"`
}

// PublicAntiBotPolicy is safely exposed on /api/v1/site/public-info with zero secrets.
type PublicAntiBotPolicy struct {
	Enabled             bool   `json:"enabled"`
	Provider            string `json:"provider"`
	SiteKey             string `json:"siteKey,omitempty"`
	RequireOnRegister   bool   `json:"requireOnRegister"`
	RequireOnLogin      bool   `json:"requireOnLogin"`
	RequireOnSms        bool   `json:"requireOnSms"`
	RequireOnWechatBind bool   `json:"requireOnWechatBind"`
	RequireOnDownload   bool   `json:"requireOnDownload"`
}

// AutoFlaggedIPRecord tracks IPs automatically marked as bot suspects after exceeding failure thresholds.
type AutoFlaggedIPRecord struct {
	IP           string    `json:"ip"`
	Reason       string    `json:"reason"`
	FailureCount int       `json:"failureCount"`
	FlaggedAt    time.Time `json:"flaggedAt"`
}

// AntiBotChallengeRequest requests a new server-generated human challenge.
type AntiBotChallengeRequest struct {
	Scene string `json:"scene"` // register | login | sms | wechat_bind | download
}

// AntiBotChallengeResponse returns an inline SVG challenge without ever exposing the answer.
type AntiBotChallengeResponse struct {
	ChallengeID      string    `json:"challengeId"`
	Provider         string    `json:"provider"`
	Scene            string    `json:"scene"`
	Prompt           string    `json:"prompt"`
	ImageSVG         string    `json:"imageSvg"`
	SliderTrackWidth int       `json:"sliderTrackWidth"`
	SliderTolerance  int       `json:"sliderTolerance"`
	SliderHint       string    `json:"sliderHint"`
	ExpiresAt        time.Time `json:"expiresAt"`
	TTLSeconds       int       `json:"ttlSeconds"`
}

// VerifyChallengeRequest submits a user's challenge answer or external provider token.
type VerifyChallengeRequest struct {
	ChallengeID   string `json:"challengeId"`
	Answer        string `json:"answer,omitempty"`
	SliderX       *int   `json:"sliderX,omitempty"`
	Scene         string `json:"scene"`
	UserID        string `json:"userId,omitempty"`
	Username      string `json:"username,omitempty"`
	ExternalToken string `json:"externalToken,omitempty"`
}

// VerifyChallengeResponse returns a short-lived one-time HMAC-signed humanPassToken on success.
type VerifyChallengeResponse struct {
	OK             bool       `json:"ok"`
	HumanPassToken string     `json:"humanPassToken,omitempty"`
	Scene          string     `json:"scene"`
	ExpiresAt      *time.Time `json:"expiresAt,omitempty"`
	BotFlagged     bool       `json:"botFlagged,omitempty"`
	Message        string     `json:"message,omitempty"`
}

// AntiBotEvent records every challenge issuance, pass, failure, token check, and bot block event.
type AntiBotEvent struct {
	ID         string    `json:"id"`
	Scene      string    `json:"scene"`
	IP         string    `json:"ip"`
	UserID     string    `json:"userId,omitempty"`
	Username   string    `json:"username,omitempty"`
	Action     string    `json:"action"` // challenge_issued | challenge_passed | challenge_failed | token_consumed | token_rejected | auto_flagged_bot | blocked_bot | blocked_blacklist | whitelisted_bypass
	Passed     bool      `json:"passed"`
	BotSuspect bool      `json:"botSuspect"`
	Provider   string    `json:"provider"`
	Reason     string    `json:"reason,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
}

// AntiBotEventFilter filters paginated anti-bot event logs.
type AntiBotEventFilter struct {
	Scene       string
	IP          string
	UserID      string
	Action      string
	OnlySuspect bool
	Page        int
	PageSize    int
}

// AntiBotEventPage holds paginated anti-bot audit logs.
type AntiBotEventPage struct {
	Items    []AntiBotEvent `json:"items"`
	Total    int            `json:"total"`
	Page     int            `json:"page"`
	PageSize int            `json:"pageSize"`
}

// =============================================================================
// Module 4: Unified Software Releases & Download Center
// =============================================================================

// SoftwareRelease describes an official Huahua Toolbox installer package.
type SoftwareRelease struct {
	ID                     string    `json:"id"`
	Version                string    `json:"version"`  // default 6.0.0
	Channel                string    `json:"channel"`  // stable | beta
	FileName               string    `json:"fileName"` // default HuahuaToolbox-Setup-6.0.0-x64.exe
	ManagedFileName        string    `json:"managedFileName,omitempty"`
	SHA256                 string    `json:"sha256"`
	SizeBytes              int64     `json:"sizeBytes"`
	ReleaseNotes           string    `json:"releaseNotes"`
	DownloadMode           string    `json:"downloadMode"` // local_file | cdn_redirect
	PrimaryDownloadURL     string    `json:"primaryDownloadUrl,omitempty"`
	FallbackDownloadURL    string    `json:"fallbackDownloadUrl,omitempty"`
	Mandatory              bool      `json:"mandatory,omitempty"`
	RequireLoginToDownload bool      `json:"requireLoginToDownload"`
	IsActive               bool      `json:"isActive"`
	PublishedAt            time.Time `json:"publishedAt"`
	UpdatedAt              time.Time `json:"updatedAt"`
	DownloadCount          int64     `json:"downloadCount"`
}

// UploadReleaseInput carries metadata for an admin-uploaded installer binary.
type UploadReleaseInput struct {
	Version                string
	Channel                string
	OriginalFileName       string
	ReleaseNotes           string
	Mandatory              bool
	RequireLoginToDownload bool
}

// UpdateCheckResult is returned by GET /api/v1/site/updates/check for desktop clients.
type UpdateCheckResult struct {
	Authoritative          bool      `json:"authoritative"`
	OK                     bool      `json:"ok"`
	CurrentVersion         string    `json:"currentVersion"`
	LatestVersion          string    `json:"latestVersion"`
	HasUpdate              bool      `json:"hasUpdate"`
	Mandatory              bool      `json:"mandatory"`
	Channel                string    `json:"channel"`
	ReleaseNotes           string    `json:"releaseNotes"`
	PublishedAt            time.Time `json:"publishedAt"`
	FileName               string    `json:"fileName"`
	FileSizeBytes          int64     `json:"fileSizeBytes"`
	SHA256                 string    `json:"sha256"`
	DownloadMode           string    `json:"downloadMode"`
	DownloadURL            string    `json:"downloadUrl"`
	RequireLoginToDownload bool      `json:"requireLoginToDownload"`
}

// DownloadLog records every successful installer download for audit and telemetry.
type DownloadLog struct {
	ID            string    `json:"id"`
	ReleaseID     string    `json:"releaseId"`
	Version       string    `json:"version"`
	Channel       string    `json:"channel"`
	FileName      string    `json:"fileName"`
	DownloadMode  string    `json:"downloadMode"`
	UserID        string    `json:"userId,omitempty"`
	Username      string    `json:"username,omitempty"`
	IP            string    `json:"ip"`
	UserAgent     string    `json:"userAgent,omitempty"`
	ClientSurface string    `json:"clientSurface"`
	HumanVerified bool      `json:"humanVerified"`
	CreatedAt     time.Time `json:"createdAt"`
}

// DownloadLogFilter filters paginated download logs.
type DownloadLogFilter struct {
	Version  string
	UserID   string
	IP       string
	Page     int
	PageSize int
}

// DownloadLogPage holds paginated download log entries.
type DownloadLogPage struct {
	Items    []DownloadLog `json:"items"`
	Total    int           `json:"total"`
	Page     int           `json:"page"`
	PageSize int           `json:"pageSize"`
}

// PublicReleaseInfo exposes safe release metadata on /api/v1/site/public-info.
type PublicReleaseInfo struct {
	Version                string    `json:"version"`
	Channel                string    `json:"channel"`
	FileName               string    `json:"fileName"`
	SHA256                 string    `json:"sha256"`
	SizeBytes              int64     `json:"sizeBytes"`
	ReleaseNotes           string    `json:"releaseNotes"`
	DownloadMode           string    `json:"downloadMode"`
	DownloadEndpoint       string    `json:"downloadEndpoint"`
	RequireLoginToDownload bool      `json:"requireLoginToDownload"`
	PublishedAt            time.Time `json:"publishedAt"`
	DownloadCount          int64     `json:"downloadCount"`
}

// PublicSiteInfo is returned by GET /api/v1/site/public-info (zero secrets!).
type PublicSiteInfo struct {
	ProductName            string              `json:"productName"`
	Tagline                string              `json:"tagline"`
	Description            string              `json:"description"`
	UnifiedAccountNotice   string              `json:"unifiedAccountNotice"`
	Highlights             []string            `json:"highlights"`
	LatestRelease          *PublicReleaseInfo  `json:"latestRelease,omitempty"`
	RequireLoginToDownload bool                `json:"requireLoginToDownload"`
	AntiBot                PublicAntiBotPolicy `json:"antiBot"`
	ServerTime             time.Time           `json:"serverTime"`
}

// =============================================================================
// Unified Overview, Fusion Snapshot & Route Options
// =============================================================================

// ExternalOverviewStats allows main.go to inject live counts from auth/licensing/membership engines.
type ExternalOverviewStats struct {
	TotalRegisteredUsers int   `json:"totalRegisteredUsers"`
	ActiveUsers          int   `json:"activeUsers"`
	BoundMachines        int   `json:"boundMachines"`
	FrozenMachines       int   `json:"frozenMachines"`
	TotalLicenseCodes    int   `json:"totalLicenseCodes"`
	ActivatedLicenses    int   `json:"activatedLicenses"`
	TotalOrders          int   `json:"totalOrders"`
	TotalRevenueCents    int64 `json:"totalRevenueCents"`
}

// SiteAdminOverview powers GET /api/v1/site-admin/overview.
type SiteAdminOverview struct {
	External     ExternalOverviewStats `json:"external"`
	LoginStats   OverviewLoginStats    `json:"loginStats"`
	RiskStats    OverviewRiskStats     `json:"riskStats"`
	PaymentStats OverviewPaymentStats  `json:"paymentStats"`
	AntiBotStats OverviewAntiBotStats  `json:"antiBotStats"`
	ReleaseStats OverviewReleaseStats  `json:"releaseStats"`
	GeneratedAt  time.Time             `json:"generatedAt"`
}

type OverviewLoginStats struct {
	TotalLogins      int            `json:"totalLogins"`
	TodayLogins      int            `json:"todayLogins"`
	FailedLogins     int            `json:"failedLogins"`
	BotSuspectLogins int            `json:"botSuspectLogins"`
	BySurface        map[string]int `json:"bySurface"`
}

type OverviewRiskStats struct {
	BannedUsers          int `json:"bannedUsers"`
	FlaggedBotUsers      int `json:"flaggedBotUsers"`
	FlaggedBotIPs        int `json:"flaggedBotIps"`
	ForceHumanCheckUsers int `json:"forceHumanCheckUsers"`
}

type OverviewPaymentStats struct {
	TotalDestinations   int                        `json:"totalDestinations"`
	EnabledDestinations int                        `json:"enabledDestinations"`
	TotalOrders         int                        `json:"totalOrders"`
	PaidOrders          int                        `json:"paidOrders"`
	TotalPaidCents      int64                      `json:"totalPaidCents"`
	TotalPaidYuan       float64                    `json:"totalPaidYuan"`
	TodayPaidCents      int64                      `json:"todayPaidCents"`
	TodayPaidYuan       float64                    `json:"todayPaidYuan"`
	ByDestination       []DestinationPayoutSummary `json:"byDestination"`
}

type OverviewAntiBotStats struct {
	Enabled          bool   `json:"enabled"`
	Provider         string `json:"provider"`
	TotalEvents      int    `json:"totalEvents"`
	ChallengesPassed int    `json:"challengesPassed"`
	ChallengesFailed int    `json:"challengesFailed"`
	AutoFlaggedCount int    `json:"autoFlaggedCount"`
	BlockedCount     int    `json:"blockedCount"`
}

type OverviewReleaseStats struct {
	TotalReleases       int    `json:"totalReleases"`
	LatestStableVersion string `json:"latestStableVersion"`
	TotalDownloads      int64  `json:"totalDownloads"`
	TodayDownloads      int64  `json:"todayDownloads"`
}

// StoreSnapshot is a deep-cloned, SQL-migration-aligned snapshot of all fused siteadmin tables.
// Sensitive fields remain AES-256-GCM encrypted in the snapshot.
type StoreSnapshot struct {
	SchemaVersion       int                           `json:"schemaVersion"`
	ExportedAt          time.Time                     `json:"exportedAt"`
	LoginAuditLogs      []LoginAuditEvent             `json:"loginAuditLogs"`
	UserRiskControls    []UserRiskRecord              `json:"userRiskControls"`
	AdminUserActions    []AdminUserActionLog          `json:"adminUserActions"`
	AutoFlaggedBotIPs   []AutoFlaggedIPRecord         `json:"autoFlaggedBotIps"`
	PaymentDestinations []PersistedPaymentDestination `json:"paymentDestinations"`
	OrderPayoutRoutings []OrderPayoutRecord           `json:"orderPayoutRoutings"`
	AntiBotConfig       PersistedAntiBotConfig        `json:"antiBotConfig"`
	AntiBotEvents       []AntiBotEvent                `json:"antiBotEvents"`
	SoftwareReleases    []SoftwareRelease             `json:"softwareReleases"`
	DownloadLogs        []DownloadLog                 `json:"downloadLogs"`
}

// RouteOptions injects auth/RBAC middleware, user-action callbacks, stats providers, and installer hosting path.
type RouteOptions struct {
	RequireAuth        func(w http.ResponseWriter, r *http.Request) (userID, username, role string, ok bool)
	RequireAdmin       func(w http.ResponseWriter, r *http.Request) (userID, username string, ok bool)
	OptionalAuth       func(r *http.Request) (userID, username, role string, loggedIn bool)
	OnUserAction       func(userID, action, reason string) error // 联动 auth.Service 撤销会话/封禁
	StatsProvider      func() ExternalOverviewStats              // 联动统计注册用户数/绑定机器码数/激活码数
	LocalInstallerPath string                                    // 本机托管的 Setup.exe 路径
	// OnUpdateCheck 在客户端检查更新时回调（携带当前客户端版本），用于记录用户正在使用的版本。
	OnUpdateCheck func(r *http.Request, currentVersion string)
}
