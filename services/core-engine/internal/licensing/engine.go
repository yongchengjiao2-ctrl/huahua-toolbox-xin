package licensing

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/membership"
)

type Config struct {
	DataDir            string
	AnchorDir          string
	WorkspaceConfigDir string
	Mode               string // "local" | "server"
	MachineIDFlag      string // Optional native shell --machine-id
	TestMachineID      string // Optional explicit test-only machine ID constructor injection
	Membership         *membership.Engine
	HTTPClient         *http.Client
	Now                func() time.Time
}

type hybridLeaseCache struct {
	MachineID   string    `json:"machineId"`
	Activated   bool      `json:"activated"`
	LicenseCode string    `json:"licenseCode,omitempty"`
	ExpiresAt   time.Time `json:"expiresAt"`
	Signature   string    `json:"signature"`
}

type persistedLicenseState struct {
	Policy           LicensePolicy                     `json:"policy"`
	Machines         map[string]*MachineRecord         `json:"machines"`
	Licenses         map[string]*LicenseCode           `json:"licenses"`
	AccountBindings  map[string]*AccountMachineBinding `json:"accountBindings"`
	IdempotencyCache map[string]*ConsumeResult         `json:"idempotencyCache"`
	HybridLeases     map[string]*hybridLeaseCache      `json:"hybridLeases,omitempty"`
	UsageLogs        []UsageLogEntry                   `json:"usageLogs"`
}

type Engine struct {
	mu                    sync.Mutex
	mode                  string
	storageFile           string
	hostIdentity          HardwareIdentity
	explicitTestMachineID string
	voucherKey            []byte
	anchor                *highWaterAnchor
	remote                 *RemoteAdapter
	membership             *membership.Engine
	multiSeatChecker       func(userID, machineID string) bool
	firstMonthFreeNoPoints bool
	now                    func() time.Time
	data                   persistedLicenseState
}

// SetFirstMonthFreeNoPoints grants 30-day full access on every machine without trial exhaustion or points gates.
func (e *Engine) SetFirstMonthFreeNoPoints(enabled bool) {
	e.mu.Lock()
	e.firstMonthFreeNoPoints = enabled
	e.mu.Unlock()
}

// SetMultiSeatChecker registers a callback (used by Team Mode) that authorizes multiple
// devices to share a single account up to the team's maxSeats limit.
func (e *Engine) SetMultiSeatChecker(fn func(userID, machineID string) bool) {
	e.mu.Lock()
	e.multiSeatChecker = fn
	e.mu.Unlock()
}

func NewEngine(cfg Config) (*Engine, error) {
	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		return nil, err
	}
	mode := strings.ToLower(strings.TrimSpace(cfg.Mode))
	if mode != "server" {
		mode = "local"
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	anchorDir := strings.TrimSpace(cfg.AnchorDir)
	if anchorDir == "" {
		anchorDir = DefaultAnchorDir(cfg.DataDir)
	}

	remoteAdp, err := newRemoteAdapter(cfg.DataDir, cfg.WorkspaceConfigDir, cfg.HTTPClient, nowFn)
	if err != nil {
		return nil, fmt.Errorf("init external account server adapter: %w", err)
	}

	vKey, err := loadOrCreateLicenseMasterKey(cfg.DataDir)
	if err != nil {
		return nil, err
	}

	hostID := CollectHardwareIdentity()
	explicitTestID := ""
	if tid := strings.TrimSpace(cfg.TestMachineID); tid != "" {
		if norm, ok := ValidateMachineID(tid); ok {
			sum := sha256.Sum256([]byte(hardwareAppSalt + "|ctor-test-override|" + norm))
			hostID.MachineID = norm
			hostID.FingerprintHash = hex.EncodeToString(sum[:])
			explicitTestID = norm
		}
	} else if allowTestEnvOverrides() {
		// Security P0-05: MachineIDFlag + HUAHUA_TEST_MACHINE_ID override is ONLY allowed under `go test`.
		if flagID := strings.TrimSpace(cfg.MachineIDFlag); flagID != "" && os.Getenv("HUAHUA_TEST_MACHINE_ID") != "" {
			if norm, ok := ValidateMachineID(flagID); ok {
				hostID.MachineID = norm
			}
		}
	}

	e := &Engine{
		mode:                  mode,
		storageFile:           filepath.Join(cfg.DataDir, "licensing_state_v6.json"),
		hostIdentity:          hostID,
		explicitTestMachineID: explicitTestID,
		voucherKey:            vKey,
		anchor:                newHighWaterAnchor(anchorDir),
		remote:                remoteAdp,
		membership:            cfg.Membership,
		now:                   nowFn,
		data: persistedLicenseState{
			Policy: LicensePolicy{
				DefaultMachineFreeUses:         DefaultMachineFreeUses,
				EnforceSingleMachinePerAccount: false,
			},
			Machines:         make(map[string]*MachineRecord),
			Licenses:         make(map[string]*LicenseCode),
			AccountBindings:  make(map[string]*AccountMachineBinding),
			IdempotencyCache: make(map[string]*ConsumeResult),
			HybridLeases:     make(map[string]*hybridLeaseCache),
			UsageLogs:        make([]UsageLogEntry, 0, 128),
		},
	}
	_ = e.load()
	e.ensureDefaults()
	return e, nil
}

func (e *Engine) ensureDefaults() {
	e.mu.Lock()
	defer e.mu.Unlock()
	changed := false
	if e.data.Policy.DefaultMachineFreeUses <= 0 {
		e.data.Policy.DefaultMachineFreeUses = DefaultMachineFreeUses
		changed = true
	}
	if e.data.Machines == nil {
		e.data.Machines = make(map[string]*MachineRecord)
	}
	if e.data.Licenses == nil {
		e.data.Licenses = make(map[string]*LicenseCode)
	}
	if e.data.AccountBindings == nil {
		e.data.AccountBindings = make(map[string]*AccountMachineBinding)
	}
	if e.data.IdempotencyCache == nil {
		e.data.IdempotencyCache = make(map[string]*ConsumeResult)
	}
	if e.data.HybridLeases == nil {
		e.data.HybridLeases = make(map[string]*hybridLeaseCache)
	}
	// Security P0-04: NEVER seed hardcoded 365-day VIP activation codes in production binaries
	// unless explicitly enabled via HUAHUA_SEED_DEMO_CODES=true (or running under `go test`).
	if shouldSeedDemoCodes() {
		if _, exists := e.data.Licenses["HHCODE-DEMO-2026-VIP8"]; !exists {
			now := e.now()
			e.data.Licenses["HHCODE-DEMO-2026-VIP8"] = &LicenseCode{
				Code:         "HHCODE-DEMO-2026-VIP8",
				PlanType:     PlanDays365,
				DurationDays: 365,
				GrantPoints:  300,
				GrantTier:    "pro_yearly",
				MaxUnbinds:   3,
				Note:         "内置验收体验一机一码 (年卡+300积分，首次绑定生效)",
				CreatedAt:    now,
				UpdatedAt:    now,
			}
			changed = true
		}
	}
	// Ensure local host machine record exists and syncs with tamper-proof high-water anchor
	if e.mode == "local" {
		curHost := e.currentHostIdentity()
		_ = e.getOrCreateMachineLocked(curHost.MachineID, "127.0.0.1", curHost.DeviceLabel)
		changed = true
	}
	if changed {
		_ = e.saveLocked()
	}
}

func (e *Engine) currentHostIdentity() HardwareIdentity {
	if e.explicitTestMachineID != "" {
		return e.hostIdentity
	}
	if allowTestEnvOverrides() && os.Getenv("HUAHUA_TEST_MACHINE_ID") != "" {
		return CollectHardwareIdentity()
	}
	return e.hostIdentity
}

func (e *Engine) HostIdentity() HardwareIdentity {
	return e.currentHostIdentity()
}

func (e *Engine) Remote() *RemoteAdapter {
	return e.remote
}

// ResolveRequestMachineID enforces strict anti-spoofing in --mode local vs validated extraction in --mode server.
func (e *Engine) ResolveRequestMachineID(r *http.Request, bodyMachineID string) (string, error) {
	if e.mode == "local" {
		// In --mode local, ALWAYS use local hardware identity (only HUAHUA_TEST_MACHINE_ID env var can override).
		// Frontend headers or body machineId values are never trusted to prevent trial reset spoofing!
		return e.currentHostIdentity().MachineID, nil
	}

	// --mode server: extract from body -> X-Huahua-Machine-Id header -> query param, strictly validating format
	candidates := []string{
		strings.TrimSpace(bodyMachineID),
	}
	if r != nil {
		candidates = append(candidates,
			strings.TrimSpace(r.Header.Get(HeaderMachineID)),
			strings.TrimSpace(r.URL.Query().Get("machineId")),
		)
	}
	for _, c := range candidates {
		if c == "" {
			continue
		}
		norm, ok := ValidateMachineID(c)
		if !ok {
			return "", newLicenseError(http.StatusBadRequest, ErrCodeInvalidMachineID,
				"设备机器码格式不合法（要求格式 HHM-XXXX-XXXX-XXXX-XXXX）", nil)
		}
		return norm, nil
	}

	// Fallback for legacy HTTP clients / automated M1~M6 tests that do not supply X-Huahua-Machine-Id
	ip := ExtractClientIP(r)
	ua := ""
	if r != nil {
		ua = strings.TrimSpace(r.UserAgent())
	}
	fallbackID, _ := DeriveMachineIDFromSeed("server-client-fallback|" + ip + "|" + ua)
	return fallbackID, nil
}

func ExtractClientIP(r *http.Request) string {
	if r == nil {
		return "127.0.0.1"
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		parts := strings.Split(xff, ",")
		if first := strings.TrimSpace(parts[0]); first != "" {
			return first
		}
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	if strings.TrimSpace(r.RemoteAddr) != "" {
		return strings.TrimSpace(r.RemoteAddr)
	}
	return "127.0.0.1"
}

func (e *Engine) shouldSyncLocalAnchor(machineID string) bool {
	if e.mode == "local" {
		return true
	}
	return machineID == e.currentHostIdentity().MachineID
}

func (e *Engine) getOrCreateMachineLocked(machineID, clientIP, deviceLabel string) *MachineRecord {
	now := e.now()
	rec, exists := e.data.Machines[machineID]
	if !exists {
		rec = &MachineRecord{
			MachineID:   machineID,
			FreeTotal:   e.data.Policy.DefaultMachineFreeUses,
			FreeUsed:    0,
			Status:      MachineStatusActive,
			FirstSeenAt: now,
			LastSeenAt:  now,
			LastIP:      clientIP,
			DeviceLabel: deviceLabel,
		}
		e.data.Machines[machineID] = rec
	} else {
		rec.LastSeenAt = now
		if clientIP != "" {
			rec.LastIP = clientIP
		}
		if deviceLabel != "" {
			rec.DeviceLabel = deviceLabel
		}
		if !rec.CustomQuota {
			rec.FreeTotal = e.data.Policy.DefaultMachineFreeUses
		}
	}

	// Synchronize against machine-level encrypted high-water anchor so clearing data-dir NEVER resets free trials!
	if e.shouldSyncLocalAnchor(machineID) {
		anchorMax, tampered, _ := e.anchor.ReadHighWaterMark(machineID)
		if tampered {
			if rec.FreeUsed < rec.FreeTotal {
				rec.FreeUsed = rec.FreeTotal
			}
		} else if anchorMax > rec.FreeUsed {
			rec.FreeUsed = anchorMax
		}
	}

	recomputeMachineRemaining(rec)
	return rec
}

func recomputeMachineRemaining(rec *MachineRecord) {
	if rec.FreeTotal < 0 {
		rec.FreeTotal = 0
	}
	if rec.FreeUsed < 0 {
		rec.FreeUsed = 0
	}
	rem := rec.FreeTotal - rec.FreeUsed
	if rem < 0 {
		rem = 0
	}
	rec.FreeRemaining = rem
}

func isLicenseCurrentlyValid(lic *LicenseCode, now time.Time) bool {
	if lic == nil || lic.Revoked {
		return false
	}
	if lic.ExpiresAt != nil && !now.Before(*lic.ExpiresAt) {
		return false
	}
	if (lic.PlanType == PlanUsesPack || lic.GrantUses > 0) && lic.UsesInitialized && lic.RemainingUses <= 0 {
		return false
	}
	return true
}

func (e *Engine) activeLicenseForMachineLocked(rec *MachineRecord, now time.Time) *LicenseCode {
	if rec == nil || rec.BoundLicenseCode == "" {
		return nil
	}
	lic := e.data.Licenses[rec.BoundLicenseCode]
	if lic == nil || lic.BoundMachineID != rec.MachineID {
		return nil
	}
	if !isLicenseCurrentlyValid(lic, now) {
		return nil
	}
	return lic
}

func (e *Engine) activeLicenseBoundToOtherMachineForUserLocked(userID, currentMachineID string, now time.Time) *LicenseCode {
	if strings.TrimSpace(userID) == "" || userID == "local-admin" {
		return nil
	}
	// If this user ALSO has a valid active license bound to currentMachineID, currentMachineID is authorized
	for _, lic := range e.data.Licenses {
		if lic.BoundUserID == userID && lic.BoundMachineID == currentMachineID && isLicenseCurrentlyValid(lic, now) {
			return nil
		}
	}
	for _, lic := range e.data.Licenses {
		if lic.BoundUserID == userID && lic.BoundMachineID != "" && lic.BoundMachineID != currentMachineID && isLicenseCurrentlyValid(lic, now) {
			return lic
		}
	}
	return nil
}

// Handshake reports hardware traits and returns machine quota, license binding, and signed voucher.
func (e *Engine) Handshake(ctx context.Context, in HandshakeInput) (*HandshakeResult, error) {
	normID, ok := ValidateMachineID(in.MachineID)
	if !ok {
		return nil, newLicenseError(http.StatusBadRequest, ErrCodeInvalidMachineID, "设备机器码格式不合法", nil)
	}
	in.MachineID = normID

	adpMode := e.remote.Mode()
	if adpMode == AdapterModeRemote || adpMode == AdapterModeHybrid {
		res, err := e.remote.RemoteHandshake(ctx, in)
		if err == nil {
			e.cacheHybridFromHandshake(res)
			return res, nil
		}
		if adpMode == AdapterModeRemote || !isNetworkTransportErr(err) {
			return nil, err
		}
	}

	return e.handshakeLocal(in)
}

func (e *Engine) handshakeLocal(in HandshakeInput) (*HandshakeResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	now := e.now()
	rec := e.getOrCreateMachineLocked(in.MachineID, in.ClientIP, in.DeviceLabel)
	if in.FingerprintHash != "" {
		rec.FingerprintHash = in.FingerprintHash
	}
	if in.OSInfo != "" {
		rec.OSInfo = in.OSInfo
	}
	if in.AppVersion != "" {
		rec.AppVersion = in.AppVersion
	}
	activeLic := e.activeLicenseForMachineLocked(rec, now)
	activated := activeLic != nil || e.hasValidHybridLeaseLocked(rec.MachineID, now)
	_ = e.saveLocked()

	voucher := e.signMachineVoucherLocked(rec, activeLic, now)
	return &HandshakeResult{
		OK:            true,
		MachineID:     rec.MachineID,
		Status:        rec.Status,
		FreeTotal:     rec.FreeTotal,
		FreeUsed:      rec.FreeUsed,
		FreeRemaining: rec.FreeRemaining,
		Activated:     activated,
		Machine:       cloneMachine(rec),
		License:       cloneLicense(activeLic),
		SignedVoucher: voucher,
		ServerTime:    now.UTC().Format(time.RFC3339),
	}, nil
}

// ValidateAndBindAccountMachine enforces machine frozen checks and optional single-machine-per-account login binding.
func (e *Engine) ValidateAndBindAccountMachine(userID, username, machineID string, isAdmin bool, clientIP string) error {
	normID, ok := ValidateMachineID(machineID)
	if !ok {
		return newLicenseError(http.StatusBadRequest, ErrCodeInvalidMachineID, "设备机器码格式不合法", nil)
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	rec := e.getOrCreateMachineLocked(normID, clientIP, "")
	if rec.Status == MachineStatusFrozen {
		_ = e.saveLocked()
		return newLicenseError(http.StatusForbidden, ErrCodeMachineFrozen, "当前设备已被冻结禁用，请联系管理员处理", rec)
	}

	if isAdmin || userID == "" || userID == "local-admin" {
		_ = e.saveLocked()
		return nil
	}

	if e.data.Policy.EnforceSingleMachinePerAccount {
		now := e.now()
		b, exists := e.data.AccountBindings[userID]
		if !exists || b.BoundMachineID == "" {
			uc := 0
			if b != nil {
				uc = b.UnbindCount
			}
			e.data.AccountBindings[userID] = &AccountMachineBinding{
				UserID:         userID,
				Username:       username,
				BoundMachineID: normID,
				BoundAt:        now,
				UnbindCount:    uc,
				LastLoginIP:    clientIP,
			}
		} else if b.BoundMachineID != normID {
			if e.multiSeatChecker != nil {
				_ = e.multiSeatChecker(userID, b.BoundMachineID)
				if e.multiSeatChecker(userID, normID) {
					_ = e.saveLocked()
					return nil
				}
			}
			_ = e.saveLocked()
			return newLicenseError(http.StatusForbidden, ErrCodeAccountMachineBound,
				fmt.Sprintf("该账号已绑定设备 %s，当前已开启单机登录保护，请联系管理员解绑换机", b.BoundMachineID), rec)
		} else {
			b.LastLoginIP = clientIP
			if username != "" {
				b.Username = username
			}
		}
	}
	_ = e.saveLocked()
	return nil
}

// Activate performs atomic 1:1 One-Machine-One-Code activation or same-machine recovery, blocking cross-machine reuse with 403 MACHINE_MISMATCH.
func (e *Engine) Activate(ctx context.Context, in ActivateInput) (*ActivateResult, error) {
	normMach, ok := ValidateMachineID(in.MachineID)
	if !ok {
		return nil, newLicenseError(http.StatusBadRequest, ErrCodeInvalidMachineID, "设备机器码格式不合法", nil)
	}
	in.MachineID = normMach

	adpMode := e.remote.Mode()
	if adpMode == AdapterModeRemote || adpMode == AdapterModeHybrid {
		res, err := e.remote.RemoteActivate(ctx, in)
		if err == nil {
			e.cacheHybridFromActivate(res)
			return res, nil
		}
		if adpMode == AdapterModeRemote || !isNetworkTransportErr(err) {
			return nil, err
		}
	}

	return e.activateLocal(in)
}

func (e *Engine) activateLocal(in ActivateInput) (*ActivateResult, error) {
	normCode, ok := NormalizeLicenseCode(in.Code)
	if !ok {
		return nil, newLicenseError(http.StatusBadRequest, ErrCodeLicenseNotFound, "一机一码激活码格式无效（应以 HHCODE- 开头）", nil)
	}

	e.mu.Lock()
	now := e.now()
	rec := e.getOrCreateMachineLocked(in.MachineID, in.ClientIP, in.DeviceLabel)
	if rec.Status == MachineStatusFrozen {
		e.mu.Unlock()
		return nil, newLicenseError(http.StatusForbidden, ErrCodeMachineFrozen, "当前设备已被冻结禁用，无法激活授权码", rec)
	}

	lic, exists := e.data.Licenses[normCode]
	if !exists || lic == nil {
		e.mu.Unlock()
		return nil, newLicenseError(http.StatusNotFound, ErrCodeLicenseNotFound, "激活码不存在或输入有误", rec)
	}
	if lic.Revoked {
		e.mu.Unlock()
		return nil, newLicenseError(http.StatusForbidden, ErrCodeLicenseRevoked, "该激活码已被吊销封禁", rec)
	}
	if lic.ExpiresAt != nil && !now.Before(*lic.ExpiresAt) {
		e.mu.Unlock()
		return nil, newLicenseError(http.StatusForbidden, ErrCodeLicenseExpired, "该激活码已过期", rec)
	}
	if (lic.PlanType == PlanUsesPack || lic.GrantUses > 0) && lic.UsesInitialized && lic.RemainingUses <= 0 {
		e.mu.Unlock()
		return nil, newLicenseError(http.StatusForbidden, ErrCodeLicenseExhausted, "该按次激活码可用次数已全部用尽", rec)
	}

	// CORE RED LINE: Reject cross-machine activation with 403 MACHINE_MISMATCH!
	if lic.BoundMachineID != "" && lic.BoundMachineID != in.MachineID {
		e.mu.Unlock()
		return nil, newLicenseError(http.StatusForbidden, ErrCodeMachineMismatch,
			"该激活码已绑定其他设备，遵循一机一码规则，请联系管理员解绑换机", rec)
	}

	recovered := false
	shouldGrantWallet := false
	var grantPoints int64
	var grantTier string
	var grantDays int
	var grantUserID string

	if lic.BoundMachineID == in.MachineID {
		// Same-machine repeat check / reinstall recovery
		recovered = true
		if lic.BoundUserID == "" && in.UserID != "" {
			lic.BoundUserID = in.UserID
		}
		rec.BoundLicenseCode = lic.Code
		if in.UserID != "" {
			rec.BoundUserID = in.UserID
		}
		if rec.BoundAt == nil {
			rec.BoundAt = lic.ActivatedAt
		}
		lic.UpdatedAt = now
	} else {
		// Atomic 1:1 First Activation
		lic.BoundMachineID = in.MachineID
		lic.BoundUserID = in.UserID
		if lic.ActivatedAt == nil {
			actCopy := now
			lic.ActivatedAt = &actCopy
		}
		if lic.DurationDays > 0 && lic.ExpiresAt == nil {
			exp := now.Add(time.Duration(lic.DurationDays) * 24 * time.Hour)
			lic.ExpiresAt = &exp
		}
		if (lic.PlanType == PlanUsesPack || lic.GrantUses > 0) && !lic.UsesInitialized {
			lic.RemainingUses = lic.GrantUses
			lic.UsesInitialized = true
		}
		lic.UpdatedAt = now

		boundCopy := now
		rec.BoundLicenseCode = lic.Code
		rec.BoundUserID = in.UserID
		rec.BoundAt = &boundCopy

		if !lic.BenefitsGranted && in.UserID != "" && (lic.GrantPoints > 0 || lic.GrantTier != "") {
			lic.BenefitsGranted = true
			shouldGrantWallet = true
			grantPoints = lic.GrantPoints
			grantTier = lic.GrantTier
			grantDays = lic.DurationDays
			grantUserID = in.UserID
		}
	}

	_ = e.saveLocked()
	voucher := e.signMachineVoucherLocked(rec, lic, now)
	res := &ActivateResult{
		OK:            true,
		Activated:     true,
		Recovered:     recovered,
		MachineID:     rec.MachineID,
		License:       cloneLicense(lic),
		Machine:       cloneMachine(rec),
		SignedVoucher: voucher,
	}
	e.mu.Unlock()

	if shouldGrantWallet && e.membership != nil {
		e.membership.GrantLicenseBenefits(grantUserID, normCode, maskCodePreview(normCode), grantTier, grantPoints, grantDays)
	}
	return res, nil
}

// CheckAndConsumeAccess is the unified access gate for controlled tools & POST /api/v1/license/consume.
// If commitImmediate is true, high-water anchor is written immediately; otherwise call CommitConsumption or RefundConsumption.
func (e *Engine) CheckAndConsumeAccess(ctx context.Context, in ConsumeInput, commitImmediate bool) (*ConsumeResult, error) {
	normMach, ok := ValidateMachineID(in.MachineID)
	if !ok {
		return nil, newLicenseError(http.StatusBadRequest, ErrCodeInvalidMachineID, "设备机器码格式不合法", nil)
	}
	in.MachineID = normMach
	if strings.TrimSpace(in.FeatureID) == "" {
		in.FeatureID = "general_tool"
	}

	// Real server/bootstrap admins have management exemption
	if in.IsAdmin && in.UserID != "" && in.UserID != "local-admin" {
		e.mu.Lock()
		rec := e.getOrCreateMachineLocked(in.MachineID, in.ClientIP, "")
		res := &ConsumeResult{
			OK:            true,
			ReceiptID:     "rcpt_adm_" + randomHex16()[:12],
			MachineID:     rec.MachineID,
			FeatureID:     in.FeatureID,
			AccessType:    "admin",
			Activated:     true,
			FreeTotal:     rec.FreeTotal,
			FreeUsed:      rec.FreeUsed,
			FreeRemaining: rec.FreeRemaining,
			Machine:       cloneMachine(rec),
		}
		e.appendUsageLogLocked(res.ReceiptID, rec.MachineID, in.UserID, in.FeatureID, "admin", "", in.IdempotencyKey, rec.FreeRemaining)
		_ = e.saveLocked()
		e.mu.Unlock()
		return res, nil
	}

	adpMode := e.remote.Mode()
	if adpMode == AdapterModeRemote || adpMode == AdapterModeHybrid {
		res, err := e.remote.RemoteConsume(ctx, in)
		if err == nil {
			if res.Activated {
				e.cacheHybridMachineLease(res.MachineID, true, res.LicenseCode)
			}
			if e.shouldSyncLocalAnchor(res.MachineID) && res.FreeUsed > 0 {
				_ = e.anchor.SyncHighWaterMark(res.MachineID, res.FreeUsed)
			}
			return res, nil
		}
		if adpMode == AdapterModeRemote || !isNetworkTransportErr(err) {
			return nil, err
		}
	}

	// Query paid membership/topup state BEFORE taking e.mu to prevent lock inversion
	hasPaidMember := false
	if e.membership != nil && in.UserID != "" {
		hasPaidMember, _ = e.membership.HasPaidEntitlement(in.UserID)
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	now := e.now()
	rec := e.getOrCreateMachineLocked(in.MachineID, in.ClientIP, "")

	// 1. Machine Frozen check -> 403 MACHINE_FROZEN (ALWAYS evaluated BEFORE any idempotency cache!)
	if rec.Status == MachineStatusFrozen {
		_ = e.saveLocked()
		return nil, newLicenseError(http.StatusForbidden, ErrCodeMachineFrozen,
			"当前设备已被管理员冻结禁用，无法调用受控功能", rec)
	}

	// 1b. Single-machine account policy check -> 403 ACCOUNT_MACHINE_BOUND
	if e.data.Policy.EnforceSingleMachinePerAccount && in.UserID != "" && in.UserID != "local-admin" {
		if b, exists := e.data.AccountBindings[in.UserID]; exists && b.BoundMachineID != "" && b.BoundMachineID != in.MachineID {
			allowedMulti := false
			if e.multiSeatChecker != nil {
				_ = e.multiSeatChecker(in.UserID, b.BoundMachineID)
				allowedMulti = e.multiSeatChecker(in.UserID, in.MachineID)
			}
			if !allowedMulti {
				return nil, newLicenseError(http.StatusForbidden, ErrCodeAccountMachineBound,
					fmt.Sprintf("该账号已绑定其他设备 (%s)，遵循单机登录规则，请联系管理员解绑换机", b.BoundMachineID), rec)
			}
		}
	}

	// 1c. Explicit licenseCode credential check -> 403 MACHINE_MISMATCH / REVOKED / EXPIRED
	if explicitCode := strings.TrimSpace(in.LicenseCode); explicitCode != "" {
		normCode, validFmt := NormalizeLicenseCode(explicitCode)
		if !validFmt {
			return nil, newLicenseError(http.StatusBadRequest, ErrCodeLicenseNotFound, "提供的激活码凭证格式无效", rec)
		}
		lic := e.data.Licenses[normCode]
		if lic == nil {
			return nil, newLicenseError(http.StatusNotFound, ErrCodeLicenseNotFound, "提供的激活码凭证不存在", rec)
		}
		if lic.Revoked {
			return nil, newLicenseError(http.StatusForbidden, ErrCodeLicenseRevoked, "该激活码已被吊销封禁", rec)
		}
		if lic.ExpiresAt != nil && !now.Before(*lic.ExpiresAt) {
			return nil, newLicenseError(http.StatusForbidden, ErrCodeLicenseExpired, "该激活码已过期", rec)
		}
		if lic.BoundMachineID != "" && lic.BoundMachineID != in.MachineID {
			return nil, newLicenseError(http.StatusForbidden, ErrCodeMachineMismatch,
				"该激活码已绑定其他设备，遵循一机一码规则，请联系管理员解绑换机", rec)
		}
	}

	activeLic := e.activeLicenseForMachineLocked(rec, now)

	// 1d. Cross-machine account license check (if this machine has NO active license, block account bound to another machine)
	if activeLic == nil {
		if otherLic := e.activeLicenseBoundToOtherMachineForUserLocked(in.UserID, in.MachineID, now); otherLic != nil {
			return nil, newLicenseError(http.StatusForbidden, ErrCodeMachineMismatch,
				"该激活码已绑定其他设备，遵循一机一码规则，请联系管理员解绑换机", rec)
		}
	}

	// 1e. Idempotency replay protection (strictly scoped to machineId + userId + featureId + idempotencyKey, AFTER all security checks!)
	if idemKey := strings.TrimSpace(in.IdempotencyKey); idemKey != "" {
		cacheKey := buildIdempotencyCacheKey(in.MachineID, in.UserID, in.FeatureID, idemKey)
		if prev, exists := e.data.IdempotencyCache[cacheKey]; exists && prev != nil {
			replayValid := true
			if prev.AccessType == "license" && activeLic == nil && !e.hasValidHybridLeaseLocked(rec.MachineID, now) {
				replayValid = false
			}
			if prev.AccessType == "membership" && !hasPaidMember {
				replayValid = false
			}
			if replayValid {
				cp := *prev
				cp.IdempotentReplay = true
				cp.FreeTotal = rec.FreeTotal
				cp.FreeUsed = rec.FreeUsed
				cp.FreeRemaining = rec.FreeRemaining
				cp.Machine = cloneMachine(rec)
				return &cp, nil
			}
			delete(e.data.IdempotencyCache, cacheKey)
		}
	}

	// 2a. Valid bound One-Machine-One-Code license on THIS machine -> Allow!
	if activeLic != nil {
		deductedCode := ""
		licRem := activeLic.RemainingUses
		if activeLic.PlanType == PlanUsesPack || activeLic.GrantUses > 0 {
			activeLic.RemainingUses--
			activeLic.UsedUses++
			activeLic.UpdatedAt = now
			licRem = activeLic.RemainingUses
			deductedCode = activeLic.Code
		}
		rcptID := "rcpt_lic_" + randomHex16()[:12]
		res := &ConsumeResult{
			OK:               true,
			ReceiptID:        rcptID,
			MachineID:        rec.MachineID,
			FeatureID:        in.FeatureID,
			AccessType:       "license",
			Activated:        true,
			FreeTotal:        rec.FreeTotal,
			FreeUsed:         rec.FreeUsed,
			FreeRemaining:    rec.FreeRemaining,
			LicenseCode:      activeLic.Code,
			LicenseRemaining: licRem,
			Machine:          cloneMachine(rec),
			DeductedLicCode:  deductedCode,
		}
		e.storeIdempotencyAndLogLocked(in, res)
		_ = e.saveLocked()
		return res, nil
	}

	// 2c. Valid hybrid offline lease cached from external server -> Allow!
	if e.hasValidHybridLeaseLocked(rec.MachineID, now) {
		rcptID := "rcpt_hyb_" + randomHex16()[:12]
		res := &ConsumeResult{
			OK:            true,
			ReceiptID:     rcptID,
			MachineID:     rec.MachineID,
			FeatureID:     in.FeatureID,
			AccessType:    "license",
			Activated:     true,
			FreeTotal:     rec.FreeTotal,
			FreeUsed:      rec.FreeUsed,
			FreeRemaining: rec.FreeRemaining,
			Machine:       cloneMachine(rec),
		}
		e.storeIdempotencyAndLogLocked(in, res)
		_ = e.saveLocked()
		return res, nil
	}

	// 2d. Paid Membership (pro/studio/enterprise) or Paid Topup Credits -> Allow without deducting free trials!
	if hasPaidMember {
		rcptID := "rcpt_mem_" + randomHex16()[:12]
		res := &ConsumeResult{
			OK:            true,
			ReceiptID:     rcptID,
			MachineID:     rec.MachineID,
			FeatureID:     in.FeatureID,
			AccessType:    "membership",
			Activated:     false,
			FreeTotal:     rec.FreeTotal,
			FreeUsed:      rec.FreeUsed,
			FreeRemaining: rec.FreeRemaining,
			Machine:       cloneMachine(rec),
		}
		e.storeIdempotencyAndLogLocked(in, res)
		_ = e.saveLocked()
		return res, nil
	}

	// 2e. First-Month All-Access Free & Zero-Points launch policy -> Allow without deducting trials!
	if e.firstMonthFreeNoPoints {
		rcptID := "rcpt_fmf_" + randomHex16()[:12]
		res := &ConsumeResult{
			OK:            true,
			ReceiptID:     rcptID,
			MachineID:     rec.MachineID,
			FeatureID:     in.FeatureID,
			AccessType:    "first_month_free",
			Activated:     true,
			FreeTotal:     rec.FreeTotal,
			FreeUsed:      rec.FreeUsed,
			FreeRemaining: rec.FreeRemaining,
			Machine:       cloneMachine(rec),
		}
		e.storeIdempotencyAndLogLocked(in, res)
		_ = e.saveLocked()
		return res, nil
	}

	// 3. Per-Machine Free Trial Quota -> Atomic CAS-protected decrement!
	recomputeMachineRemaining(rec)
	if rec.FreeRemaining > 0 {
		rec.FreeUsed++
		recomputeMachineRemaining(rec)
		if commitImmediate && e.shouldSyncLocalAnchor(rec.MachineID) {
			_ = e.anchor.SyncHighWaterMark(rec.MachineID, rec.FreeUsed)
		}
		rcptID := "rcpt_try_" + randomHex16()[:12]
		res := &ConsumeResult{
			OK:            true,
			ReceiptID:     rcptID,
			MachineID:     rec.MachineID,
			FeatureID:     in.FeatureID,
			AccessType:    "free_trial",
			Activated:     false,
			FreeTotal:     rec.FreeTotal,
			FreeUsed:      rec.FreeUsed,
			FreeRemaining: rec.FreeRemaining,
			Machine:       cloneMachine(rec),
			DeductedTrial: true,
		}
		e.storeIdempotencyAndLogLocked(in, res)
		_ = e.saveLocked()
		return res, nil
	}

	// 4. Exhausted -> 402 Payment Required (TRIAL_EXHAUSTED)
	return nil, newLicenseError(http.StatusPaymentRequired, ErrCodeTrialExhausted,
		fmt.Sprintf("本机免费试用次数已用完（%d/%d 次），请激活一机一码授权码或开通会员充值", rec.FreeUsed, rec.FreeTotal), rec)
}

// CommitConsumption persists the high-water mark anchor after an internal tool execution succeeds.
func (e *Engine) CommitConsumption(res *ConsumeResult) {
	if res == nil || !res.DeductedTrial {
		return
	}
	if e.shouldSyncLocalAnchor(res.MachineID) {
		_ = e.anchor.SyncHighWaterMark(res.MachineID, res.FreeUsed)
	}
}

// RefundConsumption rolls back an un-committed consumption if the underlying tool rejected bad parameters/paths,
// and purges any associated IdempotencyCache record so failed calls never leave reusable free-pass keys!
func (e *Engine) RefundConsumption(res *ConsumeResult) {
	if res == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()

	if res.IdempotencyCacheKey != "" {
		delete(e.data.IdempotencyCache, res.IdempotencyCacheKey)
	}
	if res.ReceiptID != "" {
		for k, cached := range e.data.IdempotencyCache {
			if cached != nil && cached.ReceiptID == res.ReceiptID {
				delete(e.data.IdempotencyCache, k)
			}
		}
	}

	if res.DeductedTrial {
		if rec := e.data.Machines[res.MachineID]; rec != nil && rec.FreeUsed > 0 {
			rec.FreeUsed--
			recomputeMachineRemaining(rec)
		}
	}
	if res.DeductedLicCode != "" {
		if lic := e.data.Licenses[res.DeductedLicCode]; lic != nil {
			lic.RemainingUses++
			if lic.UsedUses > 0 {
				lic.UsedUses--
			}
		}
	}
	for i := len(e.data.UsageLogs) - 1; i >= 0; i-- {
		if e.data.UsageLogs[i].ID == res.ReceiptID {
			e.data.UsageLogs[i].Refunded = true
			break
		}
	}
	_ = e.saveLocked()
}

func buildIdempotencyCacheKey(machineID, userID, featureID, idemKey string) string {
	return machineID + "::" + strings.TrimSpace(userID) + "::" + strings.TrimSpace(featureID) + "::" + strings.TrimSpace(idemKey)
}

func (e *Engine) storeIdempotencyAndLogLocked(in ConsumeInput, res *ConsumeResult) {
	if idemKey := strings.TrimSpace(in.IdempotencyKey); idemKey != "" {
		if len(e.data.IdempotencyCache) > 4096 {
			for k := range e.data.IdempotencyCache {
				delete(e.data.IdempotencyCache, k)
				break
			}
		}
		cacheKey := buildIdempotencyCacheKey(in.MachineID, in.UserID, in.FeatureID, idemKey)
		res.IdempotencyCacheKey = cacheKey
		cp := *res
		e.data.IdempotencyCache[cacheKey] = &cp
	}
	e.appendUsageLogLocked(res.ReceiptID, res.MachineID, in.UserID, in.FeatureID, res.AccessType, res.LicenseCode, in.IdempotencyKey, res.FreeRemaining)
}

func (e *Engine) appendUsageLogLocked(id, machineID, userID, featureID, accessType, licCode, idemKey string, freeRem int) {
	e.data.UsageLogs = append(e.data.UsageLogs, UsageLogEntry{
		ID:             id,
		MachineID:      machineID,
		UserID:         userID,
		FeatureID:      featureID,
		AccessType:     accessType,
		LicenseCode:    licCode,
		IdempotencyKey: idemKey,
		FreeRemaining:  freeRem,
		CreatedAt:      e.now(),
	})
	if len(e.data.UsageLogs) > 500 {
		e.data.UsageLogs = e.data.UsageLogs[len(e.data.UsageLogs)-500:]
	}
}

// GetStatus returns full machine quota, license binding, policy, and external account server status.
func (e *Engine) GetStatus(ctx context.Context, machineID, userID, clientIP string) (*StatusResult, error) {
	normMach, ok := ValidateMachineID(machineID)
	if !ok {
		return nil, newLicenseError(http.StatusBadRequest, ErrCodeInvalidMachineID, "设备机器码格式不合法", nil)
	}

	adpMode := e.remote.Mode()
	if adpMode == AdapterModeRemote || adpMode == AdapterModeHybrid {
		res, err := e.remote.RemoteStatus(ctx, normMach, userID)
		if err == nil {
			res.AccountServer = e.remote.PublicView()
			if normMach == e.currentHostIdentity().MachineID {
				res.FingerprintHash = e.currentHostIdentity().FingerprintHash
			}
			return res, nil
		}
		if adpMode == AdapterModeRemote || !isNetworkTransportErr(err) {
			return nil, err
		}
	}

	hasPaidMember := false
	paidTier := ""
	if e.membership != nil && userID != "" {
		hasPaidMember, paidTier = e.membership.HasPaidEntitlement(userID)
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	now := e.now()
	hostID := e.currentHostIdentity()
	devLabel := ""
	fpHash := ""
	if normMach == hostID.MachineID {
		devLabel = hostID.DeviceLabel
		fpHash = hostID.FingerprintHash
	}
	rec := e.getOrCreateMachineLocked(normMach, clientIP, devLabel)
	if fpHash != "" && rec.FingerprintHash == "" {
		rec.FingerprintHash = fpHash
	}

	activeLic := e.activeLicenseForMachineLocked(rec, now)
	activated := activeLic != nil || e.hasValidHybridLeaseLocked(rec.MachineID, now)

	label := fmt.Sprintf("免费试用剩余 %d/%d 次", rec.FreeRemaining, rec.FreeTotal)
	if e.firstMonthFreeNoPoints && rec.Status != MachineStatusFrozen {
		activated = true
		label = "首月全功能免费畅享中"
	} else if rec.Status == MachineStatusFrozen {
		label = "设备已冻结"
	} else if activeLic != nil {
		switch activeLic.PlanType {
		case PlanPerpetual:
			label = "已激活·一机一码(永久)"
		case PlanUsesPack:
			label = fmt.Sprintf("已激活·一机一码(余%d次)", activeLic.RemainingUses)
		default:
			label = "已激活·一机一码"
		}
	} else if activated {
		label = "已激活·云端授权租约"
	} else if hasPaidMember {
		if paidTier == "first_month_free" {
			label = "首月全功能免费畅享中"
		} else {
			label = fmt.Sprintf("会员畅享 (%s)", paidTier)
		}
	}

	accBound := ""
	if b := e.data.AccountBindings[userID]; b != nil {
		accBound = b.BoundMachineID
	}
	_ = e.saveLocked()

	return &StatusResult{
		OK:                    true,
		MachineID:             rec.MachineID,
		FingerprintHash:       rec.FingerprintHash,
		Activated:             activated,
		AccessLabel:           label,
		FreeTotal:             rec.FreeTotal,
		FreeUsed:              rec.FreeUsed,
		FreeRemaining:         rec.FreeRemaining,
		Machine:               cloneMachine(rec),
		License:               cloneLicense(activeLic),
		Policy:                e.data.Policy,
		AccountBoundMachineID: accBound,
		AccountServer:         e.remote.PublicView(),
	}, nil
}

// GenerateLicenses batch-mints One-Machine-One-Code activation codes (admin only).
func (e *Engine) GenerateLicenses(in GenerateCodesInput) ([]string, []*LicenseCode, error) {
	count := in.Count
	if count <= 0 {
		count = 1
	}
	if count > 500 {
		return nil, nil, errors.New("单次生成卡密数量不能超过 500 张")
	}

	planType := strings.ToLower(strings.TrimSpace(in.PlanType))
	days := in.DurationDays
	uses := in.GrantUses
	switch planType {
	case "", PlanPerpetual:
		planType = PlanPerpetual
		if days < 0 {
			days = 0
		}
	case PlanDays30:
		if days <= 0 {
			days = 30
		}
	case PlanDays365:
		if days <= 0 {
			days = 365
		}
	case PlanUsesPack:
		if uses <= 0 {
			uses = 50
		}
	default:
		return nil, nil, fmt.Errorf("不支持的一机一码类型: %s（支持 perpetual / days_30 / days_365 / uses_pack）", planType)
	}

	maxUnbinds := in.MaxUnbinds
	if maxUnbinds <= 0 {
		maxUnbinds = 3
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	now := e.now()
	codes := make([]string, 0, count)
	items := make([]*LicenseCode, 0, count)
	for i := 0; i < count; i++ {
		var code string
		for attempts := 0; attempts < 16; attempts++ {
			cand := GenerateLicenseCodeString()
			if _, exists := e.data.Licenses[cand]; !exists {
				code = cand
				break
			}
		}
		if code == "" {
			return nil, nil, errors.New("生成唯一激活码失败，请重试")
		}
		lic := &LicenseCode{
			Code:          code,
			PlanType:      planType,
			DurationDays:  days,
			GrantUses:     uses,
			RemainingUses: uses,
			GrantPoints:   in.GrantPoints,
			GrantTier:     strings.TrimSpace(in.GrantTier),
			MaxUnbinds:    maxUnbinds,
			Note:          strings.TrimSpace(in.Note),
			CreatedAt:     now,
			UpdatedAt:     now,
		}
		e.data.Licenses[code] = lic
		codes = append(codes, code)
		items = append(items, cloneLicense(lic))
	}
	_ = e.saveLocked()
	return codes, items, nil
}

// ListAdminOverview returns all license codes, machine records, account bindings, recent usage logs, and policy.
func (e *Engine) ListAdminOverview() (licenses []*LicenseCode, machines []*MachineRecord, bindings []*AccountMachineBinding, logs []UsageLogEntry, policy LicensePolicy) {
	e.mu.Lock()
	defer e.mu.Unlock()

	licenses = make([]*LicenseCode, 0, len(e.data.Licenses))
	for _, l := range e.data.Licenses {
		licenses = append(licenses, cloneLicense(l))
	}
	sort.Slice(licenses, func(i, j int) bool {
		return licenses[i].CreatedAt.After(licenses[j].CreatedAt)
	})

	machines = make([]*MachineRecord, 0, len(e.data.Machines))
	for _, m := range e.data.Machines {
		if !m.CustomQuota {
			m.FreeTotal = e.data.Policy.DefaultMachineFreeUses
		}
		recomputeMachineRemaining(m)
		machines = append(machines, cloneMachine(m))
	}
	sort.Slice(machines, func(i, j int) bool {
		return machines[i].LastSeenAt.After(machines[j].LastSeenAt)
	})

	bindings = make([]*AccountMachineBinding, 0, len(e.data.AccountBindings))
	for _, b := range e.data.AccountBindings {
		cp := *b
		bindings = append(bindings, &cp)
	}
	sort.Slice(bindings, func(i, j int) bool {
		return bindings[i].BoundAt.After(bindings[j].BoundAt)
	})

	nLogs := len(e.data.UsageLogs)
	start := 0
	if nLogs > 80 {
		start = nLogs - 80
	}
	logs = make([]UsageLogEntry, 0, nLogs-start)
	for i := nLogs - 1; i >= start; i-- {
		logs = append(logs, e.data.UsageLogs[i])
	}

	return licenses, machines, bindings, logs, e.data.Policy
}

// Unbind detaches a license code and/or an account's bound machineId so the user can re-activate on a new computer,
// while reclaiming any unconsumed attached wallet benefits from the previous bound user.
func (e *Engine) Unbind(in UnbindInput) (*LicenseCode, *AccountMachineBinding, error) {
	type benefitRevokeTask struct {
		userID            string
		code              string
		wasBenefitsIssued bool
	}
	var revokeTasks []benefitRevokeTask

	e.mu.Lock()
	now := e.now()
	var updatedLicCode string
	var updatedBind *AccountMachineBinding
	acted := false

	detachLic := func(lic *LicenseCode) {
		oldMach := lic.BoundMachineID
		oldUser := lic.BoundUserID
		wasGranted := lic.BenefitsGranted
		if in.Revoke {
			lic.Revoked = true
			lic.RevokeReason = defaultNonEmpty(in.Reason, "管理员吊销激活码")
		}
		if oldUser != "" && wasGranted {
			revokeTasks = append(revokeTasks, benefitRevokeTask{
				userID:            oldUser,
				code:              lic.Code,
				wasBenefitsIssued: wasGranted,
			})
		}
		if oldMach != "" {
			if rec := e.data.Machines[oldMach]; rec != nil && rec.BoundLicenseCode == lic.Code {
				rec.BoundLicenseCode = ""
				rec.BoundUserID = ""
				rec.BoundAt = nil
			}
			lic.BoundMachineID = ""
			lic.BoundUserID = ""
			lic.UnbindCount++
		}
		// Purge any cached idempotency receipts referencing this license code
		for k, cached := range e.data.IdempotencyCache {
			if cached != nil && cached.LicenseCode == lic.Code {
				delete(e.data.IdempotencyCache, k)
			}
		}
		lic.UpdatedAt = now
		updatedLicCode = lic.Code
		acted = true
	}

	if rawCode := strings.TrimSpace(in.Code); rawCode != "" {
		normCode, ok := NormalizeLicenseCode(rawCode)
		if !ok {
			e.mu.Unlock()
			return nil, nil, errors.New("激活码格式无效")
		}
		lic := e.data.Licenses[normCode]
		if lic == nil {
			e.mu.Unlock()
			return nil, nil, errors.New("指定的激活码不存在")
		}
		detachLic(lic)
	}

	if uid := strings.TrimSpace(in.UserID); uid != "" {
		if b := e.data.AccountBindings[uid]; b != nil {
			b.BoundMachineID = ""
			b.UnbindCount++
			cp := *b
			updatedBind = &cp
			acted = true
		} else {
			for _, lic := range e.data.Licenses {
				if lic.BoundUserID == uid && lic.BoundMachineID != "" {
					detachLic(lic)
				}
			}
		}
	}

	if mach := strings.TrimSpace(in.MachineID); mach != "" && !acted {
		normMach, ok := ValidateMachineID(mach)
		if !ok {
			e.mu.Unlock()
			return nil, nil, errors.New("机器码格式无效")
		}
		if rec := e.data.Machines[normMach]; rec != nil && rec.BoundLicenseCode != "" {
			if lic := e.data.Licenses[rec.BoundLicenseCode]; lic != nil {
				detachLic(lic)
			} else {
				rec.BoundLicenseCode = ""
				rec.BoundUserID = ""
				rec.BoundAt = nil
				acted = true
			}
		}
		for _, b := range e.data.AccountBindings {
			if b.BoundMachineID == normMach {
				b.BoundMachineID = ""
				b.UnbindCount++
				cp := *b
				updatedBind = &cp
				acted = true
			}
		}
	}

	if !acted {
		e.mu.Unlock()
		return nil, nil, errors.New("未找到需要解绑的激活码或设备绑定记录")
	}
	_ = e.saveLocked()
	e.mu.Unlock()

	// Reclaim attached benefits outside e.mu (consistent lock ordering!)
	if e.membership != nil && len(revokeTasks) > 0 {
		reclaimedByCode := make(map[string]int64, len(revokeTasks))
		for _, t := range revokeTasks {
			reclaimedByCode[t.code] = e.membership.RevokeLicenseBenefits(t.userID, t.code, in.Reason)
		}
		if !in.Revoke {
			e.mu.Lock()
			for code, reclaimedPts := range reclaimedByCode {
				if lic := e.data.Licenses[code]; lic != nil && !lic.Revoked {
					// Transfer ONLY unconsumed points (never re-mint already spent points!)
					lic.GrantPoints = reclaimedPts
					if reclaimedPts > 0 || lic.GrantTier != "" {
						lic.BenefitsGranted = false
					}
				}
			}
			_ = e.saveLocked()
			e.mu.Unlock()
		}
	}

	e.mu.Lock()
	var updatedLic *LicenseCode
	if updatedLicCode != "" {
		updatedLic = cloneLicense(e.data.Licenses[updatedLicCode])
	}
	e.mu.Unlock()
	return updatedLic, updatedBind, nil
}

// UpdateMachineQuota updates global default free uses / single-machine policy and/or a specific machine's quota & freeze status.
func (e *Engine) UpdateMachineQuota(in MachineQuotaUpdateInput) (*MachineRecord, LicensePolicy, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if in.DefaultMachineFreeUses != nil {
		if *in.DefaultMachineFreeUses < 0 || *in.DefaultMachineFreeUses > 100000 {
			return nil, e.data.Policy, errors.New("默认每机免费次数范围需在 0 ~ 100000 之间")
		}
		e.data.Policy.DefaultMachineFreeUses = *in.DefaultMachineFreeUses
		for _, m := range e.data.Machines {
			if !m.CustomQuota {
				m.FreeTotal = e.data.Policy.DefaultMachineFreeUses
				recomputeMachineRemaining(m)
			}
		}
	}
	if in.EnforceSingleMachinePerAccount != nil {
		e.data.Policy.EnforceSingleMachinePerAccount = *in.EnforceSingleMachinePerAccount
	}

	var outRec *MachineRecord
	if strings.TrimSpace(in.MachineID) != "" {
		normMach, ok := ValidateMachineID(in.MachineID)
		if !ok {
			return nil, e.data.Policy, errors.New("目标机器码格式不合法（要求 HHM-XXXX-XXXX-XXXX-XXXX）")
		}
		rec := e.getOrCreateMachineLocked(normMach, "", in.DeviceLabel)
		if in.FreeTotal != nil {
			if *in.FreeTotal < 0 {
				return nil, e.data.Policy, errors.New("设备免费总次数不能小于 0")
			}
			rec.FreeTotal = *in.FreeTotal
			rec.CustomQuota = true
		}
		if in.AddFreeUses != 0 {
			nextTotal := rec.FreeTotal + in.AddFreeUses
			if nextTotal < 0 {
				nextTotal = 0
			}
			rec.FreeTotal = nextTotal
			rec.CustomQuota = true
		}
		if in.ResetFreeUsed {
			rec.FreeUsed = 0
			if e.shouldSyncLocalAnchor(rec.MachineID) {
				_ = e.anchor.AdminForceSetUsed(rec.MachineID, 0)
			}
		}
		if st := strings.ToLower(strings.TrimSpace(in.Status)); st != "" {
			if st != MachineStatusActive && st != MachineStatusFrozen {
				return nil, e.data.Policy, errors.New("设备状态仅支持 active 或 frozen")
			}
			rec.Status = st
		}
		recomputeMachineRemaining(rec)
		outRec = cloneMachine(rec)
	}

	_ = e.saveLocked()
	return outRec, e.data.Policy, nil
}

func (e *Engine) signMachineVoucherLocked(rec *MachineRecord, lic *LicenseCode, now time.Time) string {
	payload := map[string]any{
		"machineId":     rec.MachineID,
		"status":        rec.Status,
		"freeRemaining": rec.FreeRemaining,
		"activated":     lic != nil,
		"iat":           now.Unix(),
		"exp":           now.Add(24 * time.Hour).Unix(),
	}
	if lic != nil {
		payload["code"] = lic.Code
		payload["planType"] = lic.PlanType
	}
	raw, _ := json.Marshal(payload)
	b64 := base64.RawURLEncoding.EncodeToString(raw)
	mac := hmac.New(sha256.New, e.voucherKey)
	_, _ = mac.Write([]byte("HHLV1." + b64))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return "HHLV1." + b64 + "." + sig
}

func (e *Engine) cacheHybridFromHandshake(res *HandshakeResult) {
	if res == nil || res.MachineID == "" {
		return
	}
	code := ""
	if res.License != nil {
		code = res.License.Code
	}
	e.cacheHybridMachineLease(res.MachineID, res.Activated, code)
}

func (e *Engine) cacheHybridFromActivate(res *ActivateResult) {
	if res == nil || res.MachineID == "" {
		return
	}
	code := ""
	if res.License != nil {
		code = res.License.Code
	}
	e.cacheHybridMachineLease(res.MachineID, res.Activated, code)
}

func (e *Engine) cacheHybridMachineLease(machineID string, activated bool, code string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	exp := e.now().Add(24 * time.Hour)
	sig := e.computeHybridLeaseSig(machineID, activated, code, exp.Unix())
	e.data.HybridLeases[machineID] = &hybridLeaseCache{
		MachineID:   machineID,
		Activated:   activated,
		LicenseCode: code,
		ExpiresAt:   exp,
		Signature:   sig,
	}
	_ = e.saveLocked()
}

func (e *Engine) hasValidHybridLeaseLocked(machineID string, now time.Time) bool {
	hl := e.data.HybridLeases[machineID]
	if hl == nil || !hl.Activated || !now.Before(hl.ExpiresAt) {
		return false
	}
	expected := e.computeHybridLeaseSig(hl.MachineID, hl.Activated, hl.LicenseCode, hl.ExpiresAt.Unix())
	return hmac.Equal([]byte(hl.Signature), []byte(expected))
}

func (e *Engine) computeHybridLeaseSig(machineID string, activated bool, code string, expUnix int64) string {
	mac := hmac.New(sha256.New, e.voucherKey)
	_, _ = mac.Write([]byte(fmt.Sprintf("%s|%t|%s|%d", machineID, activated, code, expUnix)))
	return hex.EncodeToString(mac.Sum(nil))
}

func (e *Engine) load() error {
	raw, err := os.ReadFile(e.storageFile)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, &e.data)
}

func (e *Engine) saveLocked() error {
	raw, err := json.MarshalIndent(e.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := e.storageFile + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, e.storageFile)
}

func cloneMachine(m *MachineRecord) *MachineRecord {
	if m == nil {
		return nil
	}
	cp := *m
	if m.BoundAt != nil {
		t := *m.BoundAt
		cp.BoundAt = &t
	}
	return &cp
}

func cloneLicense(l *LicenseCode) *LicenseCode {
	if l == nil {
		return nil
	}
	cp := *l
	if l.ActivatedAt != nil {
		t := *l.ActivatedAt
		cp.ActivatedAt = &t
	}
	if l.ExpiresAt != nil {
		t := *l.ExpiresAt
		cp.ExpiresAt = &t
	}
	return &cp
}

func maskCodePreview(code string) string {
	if len(code) <= 10 {
		return code
	}
	return code[:7] + "****" + code[len(code)-4:]
}
