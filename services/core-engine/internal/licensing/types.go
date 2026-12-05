package licensing

import (
	"net/http"
	"time"
)

const (
	DefaultMachineFreeUses = 10

	MachineStatusActive = "active"
	MachineStatusFrozen = "frozen"

	PlanPerpetual = "perpetual"
	PlanDays30    = "days_30"
	PlanDays365   = "days_365"
	PlanUsesPack  = "uses_pack"

	AdapterModeBuiltin = "builtin"
	AdapterModeRemote  = "remote"
	AdapterModeHybrid  = "hybrid_fallback"

	ErrCodeMachineMismatch     = "MACHINE_MISMATCH"
	ErrCodeAccountMachineBound = "ACCOUNT_MACHINE_BOUND"
	ErrCodeTrialExhausted      = "TRIAL_EXHAUSTED"
	ErrCodeMachineFrozen       = "MACHINE_FROZEN"
	ErrCodeSignatureInvalid    = "SIGNATURE_INVALID"
	ErrCodeInvalidMachineID    = "INVALID_MACHINE_ID"
	ErrCodeLicenseNotFound     = "LICENSE_NOT_FOUND"
	ErrCodeLicenseRevoked      = "LICENSE_REVOKED"
	ErrCodeLicenseExpired      = "LICENSE_EXPIRED"
	ErrCodeLicenseExhausted    = "LICENSE_USES_EXHAUSTED"
)

// LicenseError carries HTTP status, canonical error code, and quota context for frontend interception.
type LicenseError struct {
	HTTPStatus    int    `json:"-"`
	ErrorCode     string `json:"errorCode"`
	Message       string `json:"error"`
	MachineID     string `json:"machineId,omitempty"`
	FreeTotal     int    `json:"freeTotal"`
	FreeUsed      int    `json:"freeUsed"`
	FreeRemaining int    `json:"freeRemaining"`
}

func (e *LicenseError) Error() string {
	return e.Message
}

func newLicenseError(status int, code, msg string, m *MachineRecord) *LicenseError {
	le := &LicenseError{
		HTTPStatus: status,
		ErrorCode:  code,
		Message:    msg,
	}
	if m != nil {
		le.MachineID = m.MachineID
		le.FreeTotal = m.FreeTotal
		le.FreeUsed = m.FreeUsed
		le.FreeRemaining = m.FreeRemaining
	}
	return le
}

type LicensePolicy struct {
	DefaultMachineFreeUses         int  `json:"defaultMachineFreeUses"`
	EnforceSingleMachinePerAccount bool `json:"enforceSingleMachinePerAccount"`
}

type MachineRecord struct {
	MachineID        string     `json:"machineId"`
	FingerprintHash  string     `json:"fingerprintHash,omitempty"`
	FreeTotal        int        `json:"freeTotal"`
	FreeUsed         int        `json:"freeUsed"`
	FreeRemaining    int        `json:"freeRemaining"`
	CustomQuota      bool       `json:"customQuota,omitempty"`
	BoundLicenseCode string     `json:"boundLicenseCode,omitempty"`
	BoundUserID      string     `json:"boundUserId,omitempty"`
	BoundAt          *time.Time `json:"boundAt,omitempty"`
	Status           string     `json:"status"` // "active" | "frozen"
	FirstSeenAt      time.Time  `json:"firstSeenAt"`
	LastSeenAt       time.Time  `json:"lastSeenAt"`
	LastIP           string     `json:"lastIp,omitempty"`
	DeviceLabel      string     `json:"deviceLabel,omitempty"`
	OSInfo           string     `json:"osInfo,omitempty"`
	AppVersion       string     `json:"appVersion,omitempty"`
}

type LicenseCode struct {
	Code            string     `json:"code"`
	PlanType        string     `json:"planType"` // "perpetual" | "days_30" | "days_365" | "uses_pack"
	DurationDays    int        `json:"durationDays"`
	GrantUses       int        `json:"grantUses"`
	UsedUses        int        `json:"usedUses"`
	RemainingUses   int        `json:"remainingUses"`
	UsesInitialized bool       `json:"usesInitialized,omitempty"`
	GrantPoints     int64      `json:"grantPoints"`
	GrantTier       string     `json:"grantTier,omitempty"`
	BenefitsGranted bool       `json:"benefitsGranted,omitempty"`
	BoundMachineID  string     `json:"boundMachineId,omitempty"`
	BoundUserID     string     `json:"boundUserId,omitempty"`
	ActivatedAt     *time.Time `json:"activatedAt,omitempty"`
	ExpiresAt       *time.Time `json:"expiresAt,omitempty"`
	UnbindCount     int        `json:"unbindCount"`
	MaxUnbinds      int        `json:"maxUnbinds"`
	Revoked         bool       `json:"revoked"`
	RevokeReason    string     `json:"revokeReason,omitempty"`
	Note            string     `json:"note,omitempty"`
	CreatedAt       time.Time  `json:"createdAt"`
	UpdatedAt       time.Time  `json:"updatedAt"`
}

type AccountMachineBinding struct {
	UserID         string    `json:"userId"`
	Username       string    `json:"username,omitempty"`
	BoundMachineID string    `json:"boundMachineId"`
	BoundAt        time.Time `json:"boundAt"`
	UnbindCount    int       `json:"unbindCount"`
	LastLoginIP    string    `json:"lastLoginIp,omitempty"`
}

type UsageLogEntry struct {
	ID             string    `json:"id"`
	MachineID      string    `json:"machineId"`
	UserID         string    `json:"userId,omitempty"`
	FeatureID      string    `json:"featureId"`
	AccessType     string    `json:"accessType"` // "license" | "membership" | "free_trial" | "admin"
	LicenseCode    string    `json:"licenseCode,omitempty"`
	IdempotencyKey string    `json:"idempotencyKey,omitempty"`
	FreeRemaining  int       `json:"freeRemaining"`
	Refunded       bool      `json:"refunded,omitempty"`
	CreatedAt      time.Time `json:"createdAt"`
}

type HandshakeInput struct {
	MachineID       string `json:"machineId"`
	FingerprintHash string `json:"fingerprintHash"`
	AppVersion      string `json:"appVersion"`
	OSInfo          string `json:"osInfo"`
	UserID          string `json:"userId"`
	DeviceLabel     string `json:"deviceLabel"`
	ClientIP        string `json:"-"`
}

type HandshakeResult struct {
	OK            bool           `json:"ok"`
	MachineID     string         `json:"machineId"`
	Status        string         `json:"status"`
	FreeTotal     int            `json:"freeTotal"`
	FreeUsed      int            `json:"freeUsed"`
	FreeRemaining int            `json:"freeRemaining"`
	Activated     bool           `json:"activated"`
	Machine       *MachineRecord `json:"machine"`
	License       *LicenseCode   `json:"license,omitempty"`
	SignedVoucher string         `json:"signedVoucher"`
	ServerTime    string         `json:"serverTime"`
}

type ActivateInput struct {
	Code        string `json:"code"`
	MachineID   string `json:"machineId"`
	UserID      string `json:"userId"`
	DeviceLabel string `json:"deviceLabel"`
	ClientIP    string `json:"-"`
}

type ActivateResult struct {
	OK            bool           `json:"ok"`
	Activated     bool           `json:"activated"`
	Recovered     bool           `json:"recovered"`
	MachineID     string         `json:"machineId"`
	License       *LicenseCode   `json:"license"`
	Machine       *MachineRecord `json:"machine"`
	SignedVoucher string         `json:"signedVoucher,omitempty"`
}

type ConsumeInput struct {
	MachineID      string `json:"machineId"`
	UserID         string `json:"userId"`
	IsAdmin        bool   `json:"-"`
	FeatureID      string `json:"featureId"`
	IdempotencyKey string `json:"idempotencyKey"`
	LicenseCode    string `json:"licenseCode,omitempty"`
	ClientIP       string `json:"-"`
}

type ConsumeResult struct {
	OK               bool           `json:"ok"`
	ReceiptID        string         `json:"receiptId"`
	MachineID        string         `json:"machineId"`
	FeatureID        string         `json:"featureId"`
	AccessType       string         `json:"accessType"` // "license" | "membership" | "free_trial" | "admin"
	Activated        bool           `json:"activated"`
	FreeTotal        int            `json:"freeTotal"`
	FreeUsed         int            `json:"freeUsed"`
	FreeRemaining    int            `json:"freeRemaining"`
	LicenseCode      string         `json:"licenseCode,omitempty"`
	LicenseRemaining int            `json:"licenseRemaining,omitempty"`
	IdempotentReplay bool           `json:"idempotentReplay,omitempty"`
	Machine             *MachineRecord `json:"machine,omitempty"`
	DeductedTrial       bool           `json:"-"`
	DeductedLicCode     string         `json:"-"`
	IdempotencyCacheKey string         `json:"-"`
}

type StatusResult struct {
	OK                    bool                    `json:"ok"`
	MachineID             string                  `json:"machineId"`
	FingerprintHash       string                  `json:"fingerprintHash,omitempty"`
	Activated             bool                    `json:"activated"`
	AccessLabel           string                  `json:"accessLabel"`
	FreeTotal             int                     `json:"freeTotal"`
	FreeUsed              int                     `json:"freeUsed"`
	FreeRemaining         int                     `json:"freeRemaining"`
	Machine               *MachineRecord          `json:"machine"`
	License               *LicenseCode            `json:"license,omitempty"`
	Policy                LicensePolicy           `json:"policy"`
	AccountBoundMachineID string                  `json:"accountBoundMachineId,omitempty"`
	AccountServer         AccountServerPublicView `json:"accountServer"`
}

type GenerateCodesInput struct {
	Count        int    `json:"count"`
	PlanType     string `json:"planType"`
	DurationDays int    `json:"durationDays"`
	GrantUses    int    `json:"grantUses"`
	GrantPoints  int64  `json:"grantPoints"`
	GrantTier    string `json:"grantTier"`
	MaxUnbinds   int    `json:"maxUnbinds"`
	Note         string `json:"note"`
}

type UnbindInput struct {
	Code      string `json:"code"`
	UserID    string `json:"userId"`
	Username  string `json:"username"`
	MachineID string `json:"machineId"`
	Revoke    bool   `json:"revoke"`
	Reason    string `json:"reason"`
}

type MachineQuotaUpdateInput struct {
	DefaultMachineFreeUses         *int   `json:"defaultMachineFreeUses,omitempty"`
	EnforceSingleMachinePerAccount *bool  `json:"enforceSingleMachinePerAccount,omitempty"`
	MachineID                      string `json:"machineId,omitempty"`
	FreeTotal                      *int   `json:"freeTotal,omitempty"`
	AddFreeUses                    int    `json:"addFreeUses,omitempty"`
	ResetFreeUsed                  bool   `json:"resetFreeUsed,omitempty"`
	Status                         string `json:"status,omitempty"` // "active" | "frozen"
	DeviceLabel                    string `json:"deviceLabel,omitempty"`
}

type AccountServerPublicView struct {
	Mode                         string `json:"mode"` // "builtin" | "remote" | "hybrid_fallback"
	ServerURL                    string `json:"serverUrl"`
	AppID                        string `json:"appId"`
	HasAppSecret                 bool   `json:"hasAppSecret"`
	AppSecretMasked              string `json:"appSecretMasked"`
	AcceptIncomingSignedRequests bool   `json:"acceptIncomingSignedRequests"`
	TimeoutMs                    int    `json:"timeoutMs"`
	EnvConfigured                bool   `json:"envConfigured"`
	LastSyncOK                   bool   `json:"lastSyncOk"`
	LastSyncAt                   string `json:"lastSyncAt,omitempty"`
	LastSyncError                string `json:"lastSyncError,omitempty"`
	UpdatedAt                    string `json:"updatedAt,omitempty"`
}

type SaveAccountServerConfigInput struct {
	Mode                         string `json:"mode"`
	ServerURL                    string `json:"serverUrl"`
	AppID                        string `json:"appId"`
	AppSecret                    string `json:"appSecret"`
	AcceptIncomingSignedRequests *bool  `json:"acceptIncomingSignedRequests,omitempty"`
	TimeoutMs                    int    `json:"timeoutMs"`
}

type ExternalLoginInput struct {
	Username    string `json:"username"`
	Password    string `json:"password"`
	MachineID   string `json:"machineId"`
	DeviceLabel string `json:"deviceLabel,omitempty"`
	ClientIP    string `json:"-"`
}

type ExternalLoginResult struct {
	OK            bool          `json:"ok"`
	UserID        string        `json:"userId"`
	Username      string        `json:"username"`
	DisplayName   string        `json:"displayName"`
	Role          string        `json:"role"`
	Token         string        `json:"token,omitempty"`
	MachineID     string        `json:"machineId"`
	LicenseStatus *StatusResult `json:"licenseStatus,omitempty"`
}

func HTTPStatusFromError(err error) int {
	if err == nil {
		return http.StatusOK
	}
	if le, ok := err.(*LicenseError); ok && le.HTTPStatus != 0 {
		return le.HTTPStatus
	}
	return http.StatusBadRequest
}
