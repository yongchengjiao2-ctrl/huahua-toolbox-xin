package entitlement

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

// UnlockTier defines the 3-level commercial access policy for every toolbox feature.
type UnlockTier string

const (
	// TierFreeForever features are permanently free and never consume trial quota.
	TierFreeForever UnlockTier = "free_forever"
	// TierTrialThenPaid features allow up to N free trials per machine, then require paid unlock.
	TierTrialThenPaid UnlockTier = "trial_then_paid"
	// TierPaidOnly features are strictly reserved for paid members or activated machines (unless admin enables trial override).
	TierPaidOnly UnlockTier = "paid_only"
)

// IsValidUnlockTier checks whether t is one of the 3 canonical tiers.
func IsValidUnlockTier(t UnlockTier) bool {
	switch t {
	case TierFreeForever, TierTrialThenPaid, TierPaidOnly:
		return true
	default:
		return false
	}
}

// TierLabelZH returns the Chinese display badge for an UnlockTier.
func TierLabelZH(t UnlockTier) string {
	switch t {
	case TierFreeForever:
		return "永久免费"
	case TierTrialThenPaid:
		return "免费试用后付费"
	case TierPaidOnly:
		return "核心付费专享"
	default:
		return string(t)
	}
}

// DefaultDisplayPriceNote returns the canonical human-readable billing badge for an UnlockTier.
func DefaultDisplayPriceNote(t UnlockTier) string {
	switch t {
	case TierFreeForever:
		return "永久免费"
	case TierTrialThenPaid:
		return "免费试用后按次"
	case TierPaidOnly:
		return "专业会员/一机一码专享"
	default:
		return ""
	}
}

// AntiCrackLevel defines the 3-tier platform anti-AI-reverse-engineering & DRM protection level.
type AntiCrackLevel string

const (
	// AntiCrackL1Standard enforces basic one-machine-one-code + JWT validation and permits controlled local caching.
	AntiCrackL1Standard AntiCrackLevel = "L1_STANDARD"
	// AntiCrackL2CloudCore (commercial default) keeps all cloudCoreProtected assets encrypted in server-side CloudVault;
	// zero core templates/lexicons/SOPs ever touch user disk, responses carry strict no-store headers.
	AntiCrackL2CloudCore AntiCrackLevel = "L2_CLOUD_CORE"
	// AntiCrackL3StrictDRM adds <=15m rolling session tokens (userId+machineId+nonce), sliding-window anti-scrape throttling (429),
	// invisible zero-width forensic watermarks, and desktop shell hardening directives.
	AntiCrackL3StrictDRM AntiCrackLevel = "L3_STRICT_DRM"
)

// IsValidAntiCrackLevel checks whether lvl is a recognized anti-crack protection tier.
func IsValidAntiCrackLevel(lvl AntiCrackLevel) bool {
	switch lvl {
	case AntiCrackL1Standard, AntiCrackL2CloudCore, AntiCrackL3StrictDRM:
		return true
	default:
		return false
	}
}

// AntiCrackLevelRank orders protection strength: L1(1) < L2(2) < L3(3).
func AntiCrackLevelRank(lvl AntiCrackLevel) int {
	switch lvl {
	case AntiCrackL1Standard:
		return 1
	case AntiCrackL2CloudCore:
		return 2
	case AntiCrackL3StrictDRM:
		return 3
	default:
		return 0
	}
}

// Canonical access evaluation reason codes.
const (
	ReasonFreeForever           = "FREE_FOREVER"
	ReasonPaidUnlocked          = "PAID_UNLOCKED"
	ReasonTrialAllowed          = "TRIAL_ALLOWED"
	ReasonFeatureLockedPaidOnly = "FEATURE_LOCKED_PAID_ONLY"
	ReasonTrialExhausted        = "TRIAL_EXHAUSTED"
	ReasonMachineFrozen         = "MACHINE_FROZEN"
	ReasonFeatureDisabled       = "FEATURE_DISABLED"
	ReasonFeatureUnknown        = "FEATURE_UNKNOWN"
)

// Canonical Chinese user-facing status labels for the frontend matrix.
const (
	StatusLabelFreeForever  = "永久免费"
	StatusLabelTrialActive  = "免费试用中"
	StatusLabelLockedPaid   = "需付费解锁"
	StatusLabelPaidUnlocked = "已付费解锁"
	StatusLabelDisabled     = "已停用"
)

// Canonical anti-crack & HTTP error codes.
const (
	ErrCodeUnauthorized            = "UNAUTHORIZED"
	ErrCodeForbidden               = "FORBIDDEN"
	ErrCodeInvalidRequest          = "INVALID_REQUEST"
	ErrCodeNotFound                = "NOT_FOUND"
	ErrCodeFeatureLockedPaidOnly   = ReasonFeatureLockedPaidOnly
	ErrCodeTrialExhausted          = ReasonTrialExhausted
	ErrCodeMachineFrozen           = ReasonMachineFrozen
	ErrCodeFeatureDisabled         = ReasonFeatureDisabled
	ErrCodeAntiScrapeThrottled     = "ANTI_SCRAPE_THROTTLED"
	ErrCodeSessionTokenMissing     = "SESSION_TOKEN_MISSING"
	ErrCodeSessionTokenInvalid     = "SESSION_TOKEN_INVALID"
	ErrCodeSessionTokenExpired     = "SESSION_TOKEN_EXPIRED"
	ErrCodeCloudCoreLocalForbidden = "CLOUD_CORE_LOCAL_FORBIDDEN"
	ErrCodeVaultDecryptionFailed   = "VAULT_DECRYPTION_FAILED"
	ErrCodeInternal                = "INTERNAL_ERROR"
)

// Security HTTP headers applied to protected cloud-core responses.
const (
	HeaderCacheControlNoStore = "no-store, no-cache, must-revalidate, private"
	HeaderProtectionValue     = "cloud-only-no-disk"
	HeaderHuahuaProtection    = "X-Huahua-Protection"
	HeaderAntiCrackLevel      = "X-Huahua-AntiCrack-Level"
	HeaderDRMPolicy           = "X-Huahua-DRM-Policy"
	HeaderSessionToken        = "X-Huahua-Session-Token"
	HeaderSessionNonce        = "X-Huahua-Nonce"
	HeaderMachineID           = "X-Huahua-Machine-Id"
)

// MaxL3RollingTokenTTLSeconds caps rolling short-lived session token lifetime at 15 minutes.
const MaxL3RollingTokenTTLSeconds = 900

// DomainError carries HTTP status, canonical machine-readable errorCode, and optional structured details.
type DomainError struct {
	HTTPStatus int
	ErrorCode  string
	Message    string
	Details    any
}

func (e *DomainError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("entitlement error (%s)", e.ErrorCode)
}

func newDomainError(status int, code, msg string, details any) *DomainError {
	return &DomainError{
		HTTPStatus: status,
		ErrorCode:  code,
		Message:    msg,
		Details:    details,
	}
}

// Config configures the entitlement & anti-crack service.
type Config struct {
	DataDir             string
	MasterKey           []byte           // Optional 32-byte AES-256 master key; auto-loaded/generated if nil
	DefaultMachineTrial int              // Default per-machine free trial uses for display (defaults to 10)
	InitialAntiCrack    AntiCrackLevel   // Defaults to L2_CLOUD_CORE
	Now                 func() time.Time // Optional deterministic clock for testing
}

// FeatureRule defines the server-authoritative unlock policy and cloud-core protection flag for a feature.
type FeatureRule struct {
	FeatureID              string     `json:"featureId"`
	Name                   string     `json:"name"`
	Group                  string     `json:"group"`
	Icon                   string     `json:"icon,omitempty"`
	Badge                  string     `json:"badge,omitempty"`
	Description            string     `json:"description,omitempty"`
	CreditScene            string     `json:"creditScene,omitempty"`
	UnlockTier             UnlockTier `json:"unlockTier"`
	AllowTrialOverride     bool       `json:"allowTrialOverride,omitempty"` // Admin toggle: allow trial on a paid_only feature
	AllowCreditUnlock      bool       `json:"allowCreditUnlock,omitempty"`  // Admin toggle: allow positive paid topup credits to unlock
	TrialUsesOverride      int        `json:"trialUsesOverride,omitempty"`  // Optional per-feature trial display hint
	CloudCoreProtected     bool       `json:"cloudCoreProtected"`           // L2/L3: zero local storage; cloud execution only
	RequiredMinPlan        string     `json:"requiredMinPlan,omitempty"`    // Optional: "pro_monthly" | "pro_yearly" | "studio_flagship"
	StandaloneDownloadable bool       `json:"standaloneDownloadable"`       // Whether shown in official website Standalone Download Center
	DisplayPriceNote       string     `json:"displayPriceNote,omitempty"`   // Optional storefront pricing tag e.g. "永久免费" / "免费试用后按次" / "专业会员/一机一码专享"
	Enabled                bool       `json:"enabled"`
	CoreAssetIDs           []string   `json:"coreAssetIds,omitempty"`
	Note                   string     `json:"note,omitempty"`
	UpdatedBy              string     `json:"updatedBy,omitempty"`
	UpdatedAt              time.Time  `json:"updatedAt,omitempty"`
}

// Clone deep-copies a FeatureRule so callers cannot mutate internal state.
func (r FeatureRule) Clone() FeatureRule {
	if len(r.CoreAssetIDs) > 0 {
		ids := make([]string, len(r.CoreAssetIDs))
		copy(ids, r.CoreAssetIDs)
		r.CoreAssetIDs = ids
	}
	return r
}

// FeatureRuleUpdateInput specifies fields an administrator can hot-update for a feature rule.
type FeatureRuleUpdateInput struct {
	FeatureID              string      `json:"featureId"`
	UnlockTier             *UnlockTier `json:"unlockTier,omitempty"`
	CloudCoreProtected     *bool       `json:"cloudCoreProtected,omitempty"`
	AllowTrialOverride     *bool       `json:"allowTrialOverride,omitempty"`
	AllowCreditUnlock      *bool       `json:"allowCreditUnlock,omitempty"`
	TrialUsesOverride      *int        `json:"trialUsesOverride,omitempty"`
	RequiredMinPlan        *string     `json:"requiredMinPlan,omitempty"`
	StandaloneDownloadable *bool       `json:"standaloneDownloadable,omitempty"`
	DisplayPriceNote       *string     `json:"displayPriceNote,omitempty"`
	Enabled                *bool       `json:"enabled,omitempty"`
	Note                   *string     `json:"note,omitempty"`
	UpdatedBy              string      `json:"-"`
}

// UserEntitlementState summarizes a user's current commercial entitlements and machine trial quota.
type UserEntitlementState struct {
	UserID          string `json:"userId"`
	Username        string `json:"username,omitempty"`
	Role            string `json:"role,omitempty"` // "admin" | "member"
	IsAdmin         bool   `json:"isAdmin,omitempty"`
	MachineID       string `json:"machineId,omitempty"`
	MachineFrozen   bool   `json:"machineFrozen,omitempty"`
	HasValidLicense bool   `json:"hasValidLicense,omitempty"` // Active one-machine-one-code license
	LicenseCode     string `json:"licenseCode,omitempty"`
	LicensePlanType string `json:"licensePlanType,omitempty"` // perpetual | days_30 | days_365 | uses_pack
	MembershipTier  string `json:"membershipTier,omitempty"`  // free | pro_monthly | pro_yearly | studio_flagship
	HasPaidMember   bool   `json:"hasPaidMember,omitempty"`   // Active paid membership subscription
	PaidTopupMicros int64  `json:"paidTopupMicros,omitempty"` // Paid permanent topup microcredits (excludes free welcome grant)
	FreeTotal       int    `json:"freeTotal"`
	FreeUsed        int    `json:"freeUsed"`
	FreeRemaining   int    `json:"freeRemaining"`
	// FirstMonthTrialActive：该账号仍在首月免费期内（按账号首次使用开始计时 30 天）
	FirstMonthTrialActive bool `json:"firstMonthTrialActive,omitempty"`
}

// AccessEvalRequest is the input to EvaluateAccess.
type AccessEvalRequest struct {
	FeatureID string               `json:"featureId"`
	User      UserEntitlementState `json:"user"`
}

// AccessDecision is the authoritative server decision returned by EvaluateAccess.
type AccessDecision struct {
	Allowed             bool           `json:"allowed"`
	FeatureID           string         `json:"featureId"`
	FeatureName         string         `json:"featureName,omitempty"`
	UnlockTier          UnlockTier     `json:"unlockTier"`
	TierLabel           string         `json:"tierLabel"`
	StatusLabel         string         `json:"statusLabel"`
	ReasonCode          string         `json:"reasonCode"`
	AccessSource        string         `json:"accessSource,omitempty"` // "free_forever" | "admin" | "license" | "membership" | "paid_credits" | "trial" | "locked"
	HTTPStatus          int            `json:"httpStatus"`
	UpgradeHint         string         `json:"upgradeHint,omitempty"`
	CloudOnly           bool           `json:"cloudOnly"`
	CloudCoreProtected  bool           `json:"cloudCoreProtected"`
	LocalStorageAllowed bool           `json:"localStorageAllowed"`
	DeliveryMode        string         `json:"deliveryMode"` // "local_or_cloud" | "cloud_stream_only"
	AntiCrackLevel      AntiCrackLevel `json:"antiCrackLevel"`
	RequiresTrialCharge bool           `json:"requiresTrialCharge"`
	FreeRemaining       int            `json:"freeRemaining"`
	FreeTotal           int            `json:"freeTotal"`
}

// UserFeatureStatus represents a single row in the full 47-feature user entitlement matrix.
type UserFeatureStatus struct {
	FeatureID              string     `json:"featureId"`
	Name                   string     `json:"name"`
	Group                  string     `json:"group"`
	Icon                   string     `json:"icon,omitempty"`
	Badge                  string     `json:"badge,omitempty"`
	Description            string     `json:"description,omitempty"`
	CreditScene            string     `json:"creditScene,omitempty"`
	UnlockTier             UnlockTier `json:"unlockTier"`
	TierLabel              string     `json:"tierLabel"`
	StatusLabel            string     `json:"statusLabel"` // 「永久免费」「免费试用中」「需付费解锁」「已付费解锁」
	Allowed                bool       `json:"allowed"`
	ReasonCode             string     `json:"reasonCode"`
	AccessSource           string     `json:"accessSource,omitempty"`
	UpgradeHint            string     `json:"upgradeHint,omitempty"`
	CloudCoreProtected     bool       `json:"cloudCoreProtected"`
	CloudOnly              bool       `json:"cloudOnly"`
	LocalStorageAllowed    bool       `json:"localStorageAllowed"`
	AllowTrialOverride     bool       `json:"allowTrialOverride,omitempty"`
	StandaloneDownloadable bool       `json:"standaloneDownloadable"`
	DisplayPriceNote       string     `json:"displayPriceNote,omitempty"`
	Enabled                bool       `json:"enabled"`
	CoreAssetIDs           []string   `json:"coreAssetIds,omitempty"`
	TrialRemaining         int        `json:"trialRemaining"`
	TrialTotal             int        `json:"trialTotal"`
}

// FeatureMatrixItem is a canonical alias for UserFeatureStatus in the entitlement matrix payload.
type FeatureMatrixItem = UserFeatureStatus

// MatrixSummary aggregates feature counts across tiers and unlock statuses.
type MatrixSummary struct {
	TotalFeatures      int `json:"totalFeatures"`
	FreeForeverCount   int `json:"freeForeverCount"`
	TrialThenPaidCount int `json:"trialThenPaidCount"`
	PaidOnlyCount      int `json:"paidOnlyCount"`
	UnlockedCount      int `json:"unlockedCount"`
	TrialActiveCount   int `json:"trialActiveCount"`
	LockedCount        int `json:"lockedCount"`
	CloudCoreCount     int `json:"cloudCoreCount"`
	StandaloneCount    int `json:"standaloneCount"`
}

// UserEntitlementMatrix is the complete payload returned by GetMatrixForUser.
type UserEntitlementMatrix struct {
	UserID         string              `json:"userId,omitempty"`
	MachineID      string              `json:"machineId,omitempty"`
	AntiCrackLevel AntiCrackLevel      `json:"antiCrackLevel"`
	DesktopPolicy  DesktopShellPolicy  `json:"desktopPolicy"`
	Summary        MatrixSummary       `json:"summary"`
	Items          []UserFeatureStatus `json:"items"`
	ServerTime     string              `json:"serverTime"`
}

// PublicCatalogFeature is the sanitized, guest-safe storefront pricing & standalone-download view
// of a single feature. Strictly excludes user state, internal notes, CloudVault asset IDs, and DRM internals.
type PublicCatalogFeature struct {
	FeatureID              string     `json:"featureId"`
	Name                   string     `json:"name"`
	Group                  string     `json:"group"`
	Icon                   string     `json:"icon,omitempty"`
	Badge                  string     `json:"badge,omitempty"`
	Description            string     `json:"description,omitempty"`
	UnlockTier             UnlockTier `json:"unlockTier"`
	TierLabel              string     `json:"tierLabel"`
	StandaloneDownloadable bool       `json:"standaloneDownloadable"`
	DisplayPriceNote       string     `json:"displayPriceNote,omitempty"`
	Enabled                bool       `json:"enabled"`
}

// PublicCatalogSummary aggregates sanitized public catalog tier and standalone-download counts.
type PublicCatalogSummary struct {
	TotalFeatures   int `json:"totalFeatures"`
	FreeCount       int `json:"freeCount"`
	TrialCount      int `json:"trialCount"`
	PaidCount       int `json:"paidCount"`
	StandaloneCount int `json:"standaloneCount"`
}

// PublicCatalogPolicy is the unauthenticated, zero-secret catalog pricing policy returned by
// GetPublicCatalogPolicy and GET /api/v1/entitlement/public-matrix.
type PublicCatalogPolicy struct {
	Summary    PublicCatalogSummary   `json:"summary"`
	Items      []PublicCatalogFeature `json:"items"`
	ServerTime string                 `json:"serverTime"`
}

// DesktopShellPolicy instructs the desktop wrapper shell (WebView2/Tauri/Electron) on runtime hardening.
type DesktopShellPolicy struct {
	DisableDevTools       bool `json:"disableDevTools"`
	DisableContextMenu    bool `json:"disableContextMenu"`
	BlockLocalCacheDump   bool `json:"blockLocalCacheDump"`
	AllowOfflineCoreCache bool `json:"allowOfflineCoreCache"`
	DisablePrintScreen    bool `json:"disablePrintScreen,omitempty"`
}

// AntiCrackConfig controls the active platform anti-AI-reverse-engineering level and runtime safeguards.
type AntiCrackConfig struct {
	Level                     AntiCrackLevel     `json:"level"`
	ForbidLocalCoreAssets     bool               `json:"forbidLocalCoreAssets"`
	BlockRawTemplateExport    bool               `json:"blockRawTemplateExport"`
	RequireRollingToken       bool               `json:"requireRollingToken"`
	SessionTokenTTLSeconds    int                `json:"sessionTokenTtlSeconds"`
	EnforceNonceReplayGuard   bool               `json:"enforceNonceReplayGuard"`
	AntiScrapeEnabled         bool               `json:"antiScrapeEnabled"`
	RateLimitWindowSeconds    int                `json:"rateLimitWindowSeconds"`
	RateLimitMaxRequests      int                `json:"rateLimitMaxRequests"`
	BurstWindowSeconds        int                `json:"burstWindowSeconds"`
	BurstThresholdRequests    int                `json:"burstThresholdRequests"`
	InvisibleWatermarkEnabled bool               `json:"invisibleWatermarkEnabled"`
	DesktopPolicy             DesktopShellPolicy `json:"desktopPolicy"`
	UpdatedBy                 string             `json:"updatedBy,omitempty"`
	UpdatedAt                 time.Time          `json:"updatedAt,omitempty"`
}

// AntiCrackConfigUpdateInput allows administrators to switch L1/L2/L3 and tune anti-scrape limits live.
type AntiCrackConfigUpdateInput struct {
	Level                     *AntiCrackLevel `json:"level,omitempty"`
	SessionTokenTTLSeconds    *int            `json:"sessionTokenTtlSeconds,omitempty"`
	EnforceNonceReplayGuard   *bool           `json:"enforceNonceReplayGuard,omitempty"`
	AntiScrapeEnabled         *bool           `json:"antiScrapeEnabled,omitempty"`
	RateLimitWindowSeconds    *int            `json:"rateLimitWindowSeconds,omitempty"`
	RateLimitMaxRequests      *int            `json:"rateLimitMaxRequests,omitempty"`
	BurstWindowSeconds        *int            `json:"burstWindowSeconds,omitempty"`
	BurstThresholdRequests    *int            `json:"burstThresholdRequests,omitempty"`
	InvisibleWatermarkEnabled *bool           `json:"invisibleWatermarkEnabled,omitempty"`
	DisableDevTools           *bool           `json:"disableDevTools,omitempty"`
	DisableContextMenu        *bool           `json:"disableContextMenu,omitempty"`
	BlockLocalCacheDump       *bool           `json:"blockLocalCacheDump,omitempty"`
	UpdatedBy                 string          `json:"-"`
}

// RollingSessionTokenClaims are the signed claims embedded inside an L3 short-lived session token.
type RollingSessionTokenClaims struct {
	TokenID   string `json:"jti"`
	UserID    string `json:"uid"`
	MachineID string `json:"mid"`
	Nonce     string `json:"nonce"`
	Scope     string `json:"scope"`
	IssuedAt  int64  `json:"iat"`
	ExpiresAt int64  `json:"exp"`
}

// RollingSessionToken is returned to authenticated clients for L3 cloud-core calls.
type RollingSessionToken struct {
	Token          string `json:"token"`
	TokenID        string `json:"tokenId"`
	UserID         string `json:"userId"`
	MachineID      string `json:"machineId"`
	Nonce          string `json:"nonce"`
	Scope          string `json:"scope"`
	TTLSeconds     int    `json:"ttlSeconds"`
	IssuedAt       string `json:"issuedAt"`
	ExpiresAt      string `json:"expiresAt"`
	AntiCrackLevel string `json:"antiCrackLevel"`
}

// RiskAlert captures anti-scrape throttling or suspicious automated traversal events.
type RiskAlert struct {
	ID               string    `json:"id"`
	Severity         string    `json:"severity"` // "warn" | "high" | "critical"
	EventType        string    `json:"eventType"`
	UserID           string    `json:"userId,omitempty"`
	MachineID        string    `json:"machineId,omitempty"`
	ClientIP         string    `json:"clientIp,omitempty"`
	FeatureID        string    `json:"featureId,omitempty"`
	AssetID          string    `json:"assetId,omitempty"`
	RequestsInWindow int       `json:"requestsInWindow"`
	WindowSeconds    int       `json:"windowSeconds"`
	Reason           string    `json:"reason"`
	CreatedAt        time.Time `json:"createdAt"`
}

// WatermarkPayload holds the decoded & cryptographically verified forensic leak fingerprint.
type WatermarkPayload struct {
	Found          bool      `json:"found"`
	Verified       bool      `json:"verified"`
	Version        string    `json:"version,omitempty"`
	UserID         string    `json:"userId,omitempty"`
	MachineID      string    `json:"machineId,omitempty"`
	IssuedAtUnix   int64     `json:"issuedAtUnix,omitempty"`
	IssuedAt       time.Time `json:"issuedAt,omitempty"`
	MatchCount     int       `json:"matchCount"`
	TamperedFrames int       `json:"tamperedFrames,omitempty"`
}

// VaultAssetCategory classifies server-only encrypted core commercial assets.
type VaultAssetCategory string

const (
	VaultCategoryCombatLexicon  VaultAssetCategory = "combat_lexicon"
	VaultCategoryPromptTemplate VaultAssetCategory = "prompt_template"
	VaultCategoryProductionSOP  VaultAssetCategory = "production_sop"
	VaultCategoryRankingWeights VaultAssetCategory = "ranking_weights"
	VaultCategoryEditingRules   VaultAssetCategory = "editing_rules"
	VaultCategoryCommercialSkill VaultAssetCategory = "commercial_skill"
)

// VaultAssetPayload is the sensitive plaintext payload stored ONLY as AES-256-GCM ciphertext at rest
// and decrypted transiently in server memory during CloudVault execution. Never serialized to API responses.
type VaultAssetPayload struct {
	SystemDirective string             `json:"systemDirective"`           // Proprietary internal prompt/rules — strictly never emitted to client
	SecretWeights   map[string]float64 `json:"secretWeights,omitempty"`   // Proprietary scoring coefficients — never exposed raw
	LexiconEntries  map[string]string  `json:"lexiconEntries,omitempty"`  // Keyed proprietary lexicon snippets — only selected match rendered
	RenderTemplate  string             `json:"renderTemplate"`            // Server-side template rendered with caller params
	FallbackOutput  string             `json:"fallbackOutput,omitempty"`
}

// VaultAssetMetadata is the safe public/admin view of a CloudVault asset (contains zero plaintext secrets).
type VaultAssetMetadata struct {
	ID             string             `json:"id"`
	FeatureID      string             `json:"featureId"`
	Name           string             `json:"name"`
	Category       VaultAssetCategory `json:"category"`
	Version        int                `json:"version"`
	Description    string             `json:"description,omitempty"`
	RequiredParams []string           `json:"requiredParams,omitempty"`
	OutputFormat   string             `json:"outputFormat"` // "markdown" | "text" | "json"
	SHA256Digest   string             `json:"sha256Digest"`
	SizeBytes      int                `json:"sizeBytes"`
	Encrypted      bool               `json:"encrypted"`
	Enabled        bool               `json:"enabled"`
	UpdatedBy      string             `json:"updatedBy,omitempty"`
	CreatedAt      time.Time          `json:"createdAt"`
	UpdatedAt      time.Time          `json:"updatedAt"`
}

// PersistedVaultAsset is the on-disk representation; sensitive body is strictly AES-256-GCM encrypted.
type PersistedVaultAsset struct {
	VaultAssetMetadata
	EncryptedBody string `json:"encryptedBody"`
}

// UpsertVaultAssetInput is used by admins to encrypt and store/update a core commercial asset in CloudVault.
type UpsertVaultAssetInput struct {
	ID              string             `json:"id"`
	FeatureID       string             `json:"featureId"`
	Name            string             `json:"name"`
	Category        VaultAssetCategory `json:"category"`
	Description     string             `json:"description,omitempty"`
	RequiredParams  []string           `json:"requiredParams,omitempty"`
	OutputFormat    string             `json:"outputFormat,omitempty"`
	SystemDirective string             `json:"systemDirective"`
	SecretWeights   map[string]float64 `json:"secretWeights,omitempty"`
	LexiconEntries  map[string]string  `json:"lexiconEntries,omitempty"`
	RenderTemplate  string             `json:"renderTemplate"`
	FallbackOutput  string             `json:"fallbackOutput,omitempty"`
	Enabled         *bool              `json:"enabled,omitempty"`
	UpdatedBy       string             `json:"-"`
}

// CloudExecRequest is sent by clients to execute a cloud-only core asset with business input parameters.
type CloudExecRequest struct {
	AssetID      string               `json:"assetId"`
	FeatureID    string               `json:"featureId,omitempty"`
	MachineID    string               `json:"machineId,omitempty"`
	SessionToken string               `json:"sessionToken,omitempty"`
	Nonce        string               `json:"nonce,omitempty"`
	ClientIP     string               `json:"-"`
	Params       map[string]string    `json:"params"`
	User         UserEntitlementState `json:"-"`
}

// CloudExecResult is the single-use output delivered to authorized clients without exposing raw templates/directives.
type CloudExecResult struct {
	OK              bool               `json:"ok"`
	ExecutionID     string             `json:"executionId"`
	AssetID         string             `json:"assetId"`
	AssetName       string             `json:"assetName"`
	FeatureID       string             `json:"featureId"`
	OutputFormat    string             `json:"outputFormat"`
	Output          string             `json:"output"`
	ComputedMetrics map[string]any     `json:"computedMetrics,omitempty"`
	ProtectionLevel AntiCrackLevel     `json:"protectionLevel"`
	Watermarked     bool               `json:"watermarked"`
	DesktopPolicy   DesktopShellPolicy `json:"desktopPolicy"`
	ServerTime      string             `json:"serverTime"`
}

// RouteOptions injects auth/RBAC middleware and user entitlement resolution when mounting HTTP routes.
type RouteOptions struct {
	// RequireAuth authenticates the current user. Returns (userID, username, role, ok).
	RequireAuth func(w http.ResponseWriter, r *http.Request) (userID, username, role string, ok bool)
	// OptionalAuth optionally extracts the authenticated user for read-only previews such as /matrix.
	OptionalAuth func(r *http.Request) (userID, username, role string, loggedIn bool)
	// RequireAdmin strictly gates admin endpoints; must reject unauthenticated (401) and non-admin (403) callers.
	RequireAdmin func(w http.ResponseWriter, r *http.Request) (userID, username string, ok bool)
	// ResolveUserState resolves the user's membership/license/trial quota state from licensing + membership engines.
	ResolveUserState func(r *http.Request, userID, username, role string) UserEntitlementState
	// ResolveFeatureID optionally overrides how EnforceMiddleware maps an HTTP request to a featureId.
	ResolveFeatureID func(r *http.Request) string
}

func isPaidMembershipTier(tier string) bool {
	switch strings.ToLower(strings.TrimSpace(tier)) {
	case "pro_monthly", "pro_yearly", "studio_flagship", "pro", "enterprise", "flagship", "vip":
		return true
	default:
		return false
	}
}

func membershipTierRank(tier string) int {
	switch strings.ToLower(strings.TrimSpace(tier)) {
	case "", "free":
		return 0
	case "pro_monthly", "pro":
		return 1
	case "pro_yearly":
		return 2
	case "studio_flagship", "enterprise", "flagship":
		return 3
	default:
		return 1
	}
}
