package membership

import (
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	LeaseTokenPrefix = "HHL1"
	LeaseAlgEd25519  = "Ed25519"
	LeaseAlgHMAC256  = "HMAC-SHA256"

	FreeLeaseDuration = 7 * 24 * time.Hour
	PaidLeaseDuration = 30 * 24 * time.Hour

	// MaxLeaseClockRollbackSeconds tolerates up to 5 minutes of minor NTP skew before
	// treating a backward system clock jump as clock-rollback tampering.
	MaxLeaseClockRollbackSeconds int64 = 300
)

// OfficialLeasePublicKeysHex may be injected at build time via:
// -ldflags "-X huahua-toolbox/core-engine/internal/membership.OfficialLeasePublicKeysHex=<hex1>,<hex2>"
// When non-empty, it pins and locks the trusted official Ed25519 public key set against runtime changes.
var OfficialLeasePublicKeysHex = ""

var (
	ErrLeaseInvalidFormat    = errors.New("离线权益租约格式无效")
	ErrLeaseInvalidSignature = errors.New("离线权益租约签名校验失败，拒绝导入被篡改或伪造的凭证")
	ErrLeaseTampered         = errors.New("离线权益租约字段与签名载荷不一致，检测到篡改行为")
	ErrLeaseUntrustedKey     = errors.New("离线权益租约签名公钥不在已配置的受信任官方公钥集合中")
	ErrLeaseEnvKeyLocked     = errors.New("当前信任公钥已由官方构建参数或环境变量 HUAHUA_LEASE_PUBLIC_KEY 强制锁定，禁止修改或清空")
	ErrLeaseExpired          = errors.New("离线权益租约已过期，请连接云端服务器重新获取")
	ErrLeaseMachineMismatch  = errors.New("离线权益租约绑定的设备机器码与当前设备不匹配，禁止跨机复制使用")
	ErrLeaseClockRollback    = errors.New("检测到系统时间被异常回拨，离线权益租约已失效，请校准系统时间后重新联网签发")
)

// OfflineLeasePayload is the canonical signed payload of a cloud-issued offline membership lease.
// Fixed struct layout guarantees deterministic JSON serialization across signing and verification.
type OfflineLeasePayload struct {
	LeaseID            string   `json:"leaseId"`
	Issuer             string   `json:"issuer"`
	Alg                string   `json:"alg"`
	KeyID              string   `json:"keyId"`
	UserID             string   `json:"userId"`
	Username           string   `json:"username"`
	DisplayName        string   `json:"displayName,omitempty"`
	MachineID          string   `json:"machineId,omitempty"`
	Tier               PlanTier `json:"tier"`
	PlanName           string   `json:"planName"`
	DiscountBps        int64    `json:"discountBps"`
	MaxConcurrentTasks int      `json:"maxConcurrentTasks"`
	MaxCollabEditors   int      `json:"maxCollabEditors"`
	IssuedAt           int64    `json:"issuedAt"`
	ExpiresAt          int64    `json:"expiresAt"`
	IssuedAtISO        string   `json:"issuedAtIso"`
	ExpiresAtISO       string   `json:"expiresAtIso"`
}

// SignedOfflineLease carries both flat payload fields, compact HHL1 token, signature, and public key.
type SignedOfflineLease struct {
	OfflineLeasePayload
	Token      string     `json:"token"`
	Signature  string     `json:"signature"`
	PublicKey  string     `json:"publicKey,omitempty"`
	ImportedAt *time.Time `json:"importedAt,omitempty"`
}

// ImportLeaseInput supports importing via compact token, nested {"lease": ...}, or flat signed JSON object.
// Security invariant: callers can NEVER supply shared secrets, force trust-root overwrites, or override local machineId in import payloads.
type ImportLeaseInput struct {
	Lease     *SignedOfflineLease `json:"lease,omitempty"`
	Token     string              `json:"token,omitempty"`
	PublicKey string              `json:"publicKey,omitempty"`

	// Optional flat fields when caller posts SignedOfflineLease directly as the request body
	LeaseID            string   `json:"leaseId,omitempty"`
	Issuer             string   `json:"issuer,omitempty"`
	Alg                string   `json:"alg,omitempty"`
	KeyID              string   `json:"keyId,omitempty"`
	UserID             string   `json:"userId,omitempty"`
	Username           string   `json:"username,omitempty"`
	DisplayName        string   `json:"displayName,omitempty"`
	MachineID          string   `json:"machineId,omitempty"`
	Tier               PlanTier `json:"tier,omitempty"`
	PlanName           string   `json:"planName,omitempty"`
	DiscountBps        int64    `json:"discountBps,omitempty"`
	MaxConcurrentTasks int      `json:"maxConcurrentTasks,omitempty"`
	MaxCollabEditors   int      `json:"maxCollabEditors,omitempty"`
	IssuedAt           int64    `json:"issuedAt,omitempty"`
	ExpiresAt          int64    `json:"expiresAt,omitempty"`
	IssuedAtISO        string   `json:"issuedAtIso,omitempty"`
	ExpiresAtISO       string   `json:"expiresAtIso,omitempty"`
	Signature          string   `json:"signature,omitempty"`
}

// LeaseDurationForTier returns 7 days for Free tier and 30 days for Monthly/Yearly/Studio flagship tiers.
func LeaseDurationForTier(tier PlanTier) time.Duration {
	switch tier {
	case TierProMonth, TierProYear, TierStudioPro:
		return PaidLeaseDuration
	default:
		return FreeLeaseDuration
	}
}

func tierRank(tier PlanTier) int {
	switch tier {
	case TierStudioPro:
		return 4
	case TierProYear:
		return 3
	case TierProMonth:
		return 2
	default:
		return 1
	}
}

func loadOrCreateLeaseKeyPair(dataDir string) (ed25519.PrivateKey, ed25519.PublicKey, error) {
	if envHex := strings.TrimSpace(os.Getenv("HUAHUA_LEASE_PRIVATE_KEY")); envHex != "" {
		raw, err := hex.DecodeString(envHex)
		if err != nil {
			sum := sha256.Sum256([]byte(envHex))
			priv := ed25519.NewKeyFromSeed(sum[:])
			return priv, priv.Public().(ed25519.PublicKey), nil
		}
		if len(raw) == ed25519.SeedSize {
			priv := ed25519.NewKeyFromSeed(raw)
			return priv, priv.Public().(ed25519.PublicKey), nil
		}
		if len(raw) == ed25519.PrivateKeySize {
			priv := ed25519.PrivateKey(raw)
			return priv, priv.Public().(ed25519.PublicKey), nil
		}
	}

	seedPath := filepath.Join(dataDir, ".lease_ed25519_seed")
	if rawHex, err := os.ReadFile(seedPath); err == nil {
		if seed, decErr := hex.DecodeString(strings.TrimSpace(string(rawHex))); decErr == nil && len(seed) == ed25519.SeedSize {
			priv := ed25519.NewKeyFromSeed(seed)
			return priv, priv.Public().(ed25519.PublicKey), nil
		}
	}

	seed := make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(seed); err != nil {
		return nil, nil, err
	}
	tmp := seedPath + ".tmp"
	if err := os.WriteFile(tmp, []byte(hex.EncodeToString(seed)), 0o600); err != nil {
		return nil, nil, err
	}
	if err := os.Rename(tmp, seedPath); err != nil {
		return nil, nil, err
	}
	priv := ed25519.NewKeyFromSeed(seed)
	return priv, priv.Public().(ed25519.PublicKey), nil
}

func ed25519KeyID(pub ed25519.PublicKey) string {
	sum := sha256.Sum256(pub)
	return hex.EncodeToString(sum[:8])
}

func hmacKeyID(secret []byte) string {
	sum := sha256.Sum256(secret)
	return "hmac_" + hex.EncodeToString(sum[:6])
}

func parseEd25519PubKeyHex(rawHex string) (ed25519.PublicKey, string, error) {
	clean := strings.ToLower(strings.TrimSpace(rawHex))
	raw, err := hex.DecodeString(clean)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, "", errors.New("无效的 Ed25519 公钥（需为 64 位十六进制字符串）")
	}
	return ed25519.PublicKey(raw), clean, nil
}

func parseEd25519PubKeyList(rawList string) (map[string]ed25519.PublicKey, ed25519.PublicKey, error) {
	parts := strings.Split(rawList, ",")
	keys := make(map[string]ed25519.PublicKey)
	var first ed25519.PublicKey
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed == "" {
			continue
		}
		pub, normHex, err := parseEd25519PubKeyHex(trimmed)
		if err != nil {
			return nil, nil, err
		}
		keys[normHex] = pub
		if len(first) == 0 {
			first = pub
		}
	}
	if len(keys) == 0 {
		return nil, nil, errors.New("未提供有效的 Ed25519 公钥")
	}
	return keys, first, nil
}

func normalizeLeaseMachineID(raw string) string {
	return strings.ToUpper(strings.TrimSpace(raw))
}

// LeasePublicKeyHex returns the server's hex-encoded Ed25519 public key for offline lease verification.
func (e *Engine) LeasePublicKeyHex() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.leasePubKey) == 0 {
		return ""
	}
	return hex.EncodeToString(e.leasePubKey)
}

// TrustedLeasePublicKeyHex returns the primary pinned trusted cloud Ed25519 public key configured on this local engine.
func (e *Engine) TrustedLeasePublicKeyHex() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.trustedLeasePubKey) > 0 {
		return hex.EncodeToString(e.trustedLeasePubKey)
	}
	return e.data.TrustedLeasePublicKey
}

// TrustedLeasePublicKeysHex returns the sorted list of all explicitly trusted Ed25519 public keys configured on this engine.
func (e *Engine) TrustedLeasePublicKeysHex() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]string, 0, len(e.trustedLeasePubKeys))
	for k := range e.trustedLeasePubKeys {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// IsLeasePublicKeyEnvPinned reports whether official build keys or HUAHUA_LEASE_PUBLIC_KEY locked the trust root at startup.
func (e *Engine) IsLeasePublicKeyEnvPinned() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.envPinnedPubKey
}

// SetTrustedLeasePublicKey pins a trusted cloud Ed25519 public key (or comma-separated key set) on the local engine.
// Returns ErrLeaseEnvKeyLocked if official build keys or HUAHUA_LEASE_PUBLIC_KEY locked the trust root.
// Security P0-06: clearing trusted keys never re-enables TOFU and immediately invalidates any cached offline lease.
func (e *Engine) SetTrustedLeasePublicKey(pubKeyHex string) error {
	clean := strings.TrimSpace(pubKeyHex)
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.envPinnedPubKey {
		return ErrLeaseEnvKeyLocked
	}
	if clean == "" {
		e.trustedLeasePubKey = nil
		e.trustedLeasePubKeys = make(map[string]ed25519.PublicKey)
		e.data.TrustedLeasePublicKey = ""
		e.data.TrustedLeasePublicKeys = nil
		e.data.TrustedIssuerKeys = make(map[string]string)
		for _, u := range e.data.Users {
			u.ActiveOfflineLease = nil
		}
		return e.saveLocked()
	}
	keys, firstKey, err := parseEd25519PubKeyList(clean)
	if err != nil {
		return err
	}
	e.trustedLeasePubKeys = keys
	e.trustedLeasePubKey = firstKey
	e.data.TrustedLeasePublicKey = hex.EncodeToString(firstKey)
	list := make([]string, 0, len(keys))
	for k := range keys {
		list = append(list, k)
	}
	sort.Strings(list)
	e.data.TrustedLeasePublicKeys = list
	return e.saveLocked()
}

// SetTrustedLeasePublicKeys explicitly replaces the trusted Ed25519 public key set (e.g. for official key rotation).
func (e *Engine) SetTrustedLeasePublicKeys(pubKeysHex []string) error {
	return e.SetTrustedLeasePublicKey(strings.Join(pubKeysHex, ","))
}

// SetLocalMachineID binds this engine instance to the host hardware machine ID for offline lease validation.
func (e *Engine) SetLocalMachineID(machineID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.localMachineID = normalizeLeaseMachineID(machineID)
}

// LocalMachineID returns the host hardware machine ID configured on this engine.
func (e *Engine) LocalMachineID() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.localMachineID
}

// LeaseHighWaterUnix returns the persisted monotonic highest observed Unix timestamp for offline lease clock-rollback protection.
func (e *Engine) LeaseHighWaterUnix() int64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.data.LeaseHighWaterUnix
}

// SetLeaseSharedSecret configures an optional HMAC-SHA256 shared secret for lease signing/verification.
func (e *Engine) SetLeaseSharedSecret(secret string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	clean := strings.TrimSpace(secret)
	if clean == "" {
		e.leaseSharedSecret = nil
		return
	}
	e.leaseSharedSecret = []byte(clean)
}

// SetClock overrides the internal clock for deterministic lease expiration testing.
func (e *Engine) SetClock(nowFn func() time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if nowFn == nil {
		e.now = time.Now
		return
	}
	e.now = nowFn
}

// IssueOfflineLease signs a tamper-proof offline membership lease for an authenticated server user.
func (e *Engine) IssueOfflineLease(userID, username, displayName, issuer string) (*SignedOfflineLease, error) {
	return e.IssueOfflineLeaseWithAlg(userID, username, displayName, issuer, "")
}

// IssueOfflineLeaseWithAlg signs an offline lease using Ed25519 (default) or HMAC-SHA256.
func (e *Engine) IssueOfflineLeaseWithAlg(userID, username, displayName, issuer, alg string) (*SignedOfflineLease, error) {
	return e.IssueOfflineLeaseForMachine(userID, username, displayName, issuer, alg, "")
}

// IssueOfflineLeaseForMachine signs an offline lease strongly bound to target machineID using Ed25519 (default) or HMAC-SHA256.
func (e *Engine) IssueOfflineLeaseForMachine(userID, username, displayName, issuer, alg, machineID string) (*SignedOfflineLease, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if strings.TrimSpace(userID) == "" {
		return nil, errors.New("签发离线租约缺少 userId")
	}
	now := e.now().UTC()
	u := e.getOrCreateUserLocked(userID)
	e.purgeExpiredLotsLocked(u, now)

	effectiveLeaseTier := u.CurrentTier
	if strings.TrimSpace(u.TierSourceLicenseCode) != "" {
		if u.PaidTier != "" && u.PaidTier != TierFree {
			effectiveLeaseTier = u.PaidTier
		} else {
			effectiveLeaseTier = TierFree
		}
	}
	plan, ok := e.plans[effectiveLeaseTier]
	if !ok {
		plan = e.plans[TierFree]
	}

	cleanUser := strings.TrimSpace(username)
	if cleanUser == "" {
		cleanUser = u.UserID
	}
	cleanDisp := strings.TrimSpace(displayName)
	if cleanDisp == "" {
		cleanDisp = u.DisplayName
	}
	cleanIssuer := strings.TrimRight(strings.TrimSpace(issuer), "/")
	if cleanIssuer == "" {
		cleanIssuer = "huahua-cloud-server"
	}
	cleanMach := normalizeLeaseMachineID(machineID)

	useHMAC := strings.EqualFold(strings.TrimSpace(alg), LeaseAlgHMAC256) || strings.EqualFold(strings.TrimSpace(alg), "HS256")
	chosenAlg := LeaseAlgEd25519
	keyID := ed25519KeyID(e.leasePubKey)
	pubHex := hex.EncodeToString(e.leasePubKey)

	if useHMAC {
		if len(e.leaseSharedSecret) == 0 {
			return nil, errors.New("未配置 HUAHUA_LEASE_SECRET，无法使用 HMAC-SHA256 签发租约")
		}
		chosenAlg = LeaseAlgHMAC256
		keyID = hmacKeyID(e.leaseSharedSecret)
		pubHex = ""
	} else if len(e.leasePrivKey) != ed25519.PrivateKeySize {
		return nil, errors.New("服务端 Ed25519 租约签名私钥未就绪")
	}

	ttl := LeaseDurationForTier(plan.ID)
	exp := now.Add(ttl)

	payload := OfflineLeasePayload{
		LeaseID:            newID("lease"),
		Issuer:             cleanIssuer,
		Alg:                chosenAlg,
		KeyID:              keyID,
		UserID:             u.UserID,
		Username:           cleanUser,
		DisplayName:        cleanDisp,
		MachineID:          cleanMach,
		Tier:               plan.ID,
		PlanName:           plan.Name,
		DiscountBps:        plan.DiscountBps,
		MaxConcurrentTasks: plan.MaxConcurrentTasks,
		MaxCollabEditors:   plan.MaxCollabEditors,
		IssuedAt:           now.Unix(),
		ExpiresAt:          exp.Unix(),
		IssuedAtISO:        now.Format(time.RFC3339),
		ExpiresAtISO:       exp.Format(time.RFC3339),
	}

	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	var sigBytes []byte
	if chosenAlg == LeaseAlgHMAC256 {
		mac := hmac.New(sha256.New, e.leaseSharedSecret)
		_, _ = mac.Write(payloadBytes)
		sigBytes = mac.Sum(nil)
	} else {
		sigBytes = ed25519.Sign(e.leasePrivKey, payloadBytes)
	}

	token := LeaseTokenPrefix + "." +
		base64.RawURLEncoding.EncodeToString(payloadBytes) + "." +
		base64.RawURLEncoding.EncodeToString(sigBytes)

	return &SignedOfflineLease{
		OfflineLeasePayload: payload,
		Token:               token,
		Signature:           hex.EncodeToString(sigBytes),
		PublicKey:           pubHex,
	}, nil
}

// ImportOfflineLease verifies a cloud-signed OfflineLease against the engine's configured trusted key set
// and bound local machine ID, then caches it onto the local user state.
func (e *Engine) ImportOfflineLease(localUserID string, in ImportLeaseInput) (*SignedOfflineLease, *UserMembershipState, MembershipPlan, error) {
	return e.ImportOfflineLeaseForMachine(localUserID, "", in)
}

// ImportOfflineLeaseForMachine verifies a cloud-signed OfflineLease against explicitly configured trusted Ed25519 keys,
// strong MachineID binding, and persistent monotonic highWaterUnix clock-rollback protection.
func (e *Engine) ImportOfflineLeaseForMachine(localUserID, currentMachineID string, in ImportLeaseInput) (*SignedOfflineLease, *UserMembershipState, MembershipPlan, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	verified, err := e.verifyImportInputLocked(in)
	if err != nil {
		return nil, nil, MembershipPlan{}, err
	}

	// Security P0-06 (2): Strong MachineID binding check — block unbound leases and cross-machine copies!
	leaseMach := normalizeLeaseMachineID(verified.MachineID)
	if leaseMach == "" {
		return nil, nil, MembershipPlan{}, fmt.Errorf("%w: 租约载荷缺少绑定的设备机器码 (machineId)", ErrLeaseMachineMismatch)
	}
	expectedMach := normalizeLeaseMachineID(currentMachineID)
	if e.localMachineID != "" {
		if expectedMach != "" && expectedMach != e.localMachineID {
			return nil, nil, MembershipPlan{}, fmt.Errorf("%w: 传入机器码 %s 与当前主机硬件机器码 %s 不一致", ErrLeaseMachineMismatch, expectedMach, e.localMachineID)
		}
		expectedMach = e.localMachineID
	}
	if expectedMach == "" {
		return nil, nil, MembershipPlan{}, fmt.Errorf("%w: 当前主机未设置本机硬件机器码，拒绝导入离线租约", ErrLeaseMachineMismatch)
	}
	if leaseMach != expectedMach {
		return nil, nil, MembershipPlan{}, fmt.Errorf("%w: 租约绑定设备 %s 与当前设备 %s 不一致", ErrLeaseMachineMismatch, leaseMach, expectedMach)
	}

	// Security P0-06 (3): Persistent monotonic highWaterUnix anti-clock-rollback & expiry validation!
	now := e.now().UTC()
	if e.isClockRolledBackLocked(now) {
		return nil, nil, MembershipPlan{}, ErrLeaseClockRollback
	}
	if now.Unix()+MaxLeaseClockRollbackSeconds < verified.IssuedAt {
		return nil, nil, MembershipPlan{}, ErrLeaseClockRollback
	}
	effectiveNowUnix := now.Unix()
	if e.data.LeaseHighWaterUnix > effectiveNowUnix {
		effectiveNowUnix = e.data.LeaseHighWaterUnix
	}
	if effectiveNowUnix > verified.ExpiresAt {
		return nil, nil, MembershipPlan{}, ErrLeaseExpired
	}

	// Advance monotonic high-water timestamp to max(highWaterUnix, now, issuedAt)
	if now.Unix() > e.data.LeaseHighWaterUnix {
		e.data.LeaseHighWaterUnix = now.Unix()
	}
	if verified.IssuedAt > e.data.LeaseHighWaterUnix {
		e.data.LeaseHighWaterUnix = verified.IssuedAt
	}
	if e.localMachineID == "" {
		e.localMachineID = expectedMach
	}

	importedAt := now
	verified.ImportedAt = &importedAt

	targetUID := strings.TrimSpace(localUserID)
	if targetUID == "" {
		targetUID = "local-admin"
	}
	u := e.getOrCreateUserLocked(targetUID)
	e.purgeExpiredLotsLocked(u, now)
	u.ActiveOfflineLease = cloneLease(verified)
	u.Version++
	u.UpdatedAt = now

	// Ensure local-admin also receives the synced offline lease when imported under cloud userId in local mode
	if targetUID != "local-admin" {
		if localAdmin, ok := e.data.Users["local-admin"]; ok {
			localAdmin.ActiveOfflineLease = cloneLease(verified)
			localAdmin.Version++
			localAdmin.UpdatedAt = now
		}
	}

	e.appendLedgerLocked(u, "lease_import", 0, "offline_lease", verified.LeaseID,
		fmt.Sprintf("导入云端签名离线权益租约 [@%s · %s · %s] (有效期至 %s)",
			verified.Username, verified.PlanName, verified.MachineID, time.Unix(verified.ExpiresAt, 0).Format("2006-01-02 15:04")))
	_ = e.saveLocked()

	effPlan, activeLease := e.effectivePlanForUserLocked(u, now)
	return cloneLease(verified), cloneUserWithLease(u, effPlan, activeLease), effPlan, nil
}

// GetActiveOfflineLease returns the currently active (unexpired) offline lease for userID, if any.
func (e *Engine) GetActiveOfflineLease(userID string) *SignedOfflineLease {
	e.mu.Lock()
	defer e.mu.Unlock()
	u := e.getOrCreateUserLocked(userID)
	_, active := e.effectivePlanForUserLocked(u, e.now())
	return active
}

// ClearOfflineLease removes any cached offline lease from userID (and local-admin).
func (e *Engine) ClearOfflineLease(userID string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	u := e.getOrCreateUserLocked(userID)
	u.ActiveOfflineLease = nil
	u.UpdatedAt = e.now()
	if localAdmin, ok := e.data.Users["local-admin"]; ok {
		localAdmin.ActiveOfflineLease = nil
	}
	return e.saveLocked()
}

func (e *Engine) verifyImportInputLocked(in ImportLeaseInput) (*SignedOfflineLease, error) {
	// Normalize nested `in.Lease` vs flat root fields
	src := SignedOfflineLease{
		OfflineLeasePayload: OfflineLeasePayload{
			LeaseID:            in.LeaseID,
			Issuer:             in.Issuer,
			Alg:                in.Alg,
			KeyID:              in.KeyID,
			UserID:             in.UserID,
			Username:           in.Username,
			DisplayName:        in.DisplayName,
			MachineID:          in.MachineID,
			Tier:               in.Tier,
			PlanName:           in.PlanName,
			DiscountBps:        in.DiscountBps,
			MaxConcurrentTasks: in.MaxConcurrentTasks,
			MaxCollabEditors:   in.MaxCollabEditors,
			IssuedAt:           in.IssuedAt,
			ExpiresAt:          in.ExpiresAt,
			IssuedAtISO:        in.IssuedAtISO,
			ExpiresAtISO:       in.ExpiresAtISO,
		},
		Token:     strings.TrimSpace(in.Token),
		Signature: strings.TrimSpace(in.Signature),
		PublicKey: strings.TrimSpace(in.PublicKey),
	}
	if in.Lease != nil {
		cp := *in.Lease
		if src.Token != "" && cp.Token != "" && src.Token != cp.Token {
			return nil, ErrLeaseTampered
		}
		if cp.Token == "" {
			cp.Token = src.Token
		}
		if cp.PublicKey == "" {
			cp.PublicKey = src.PublicKey
		}
		src = cp
	}

	var payload OfflineLeasePayload
	var payloadBytes []byte
	var sigBytes []byte

	if strings.TrimSpace(src.Token) != "" {
		parts := strings.Split(strings.TrimSpace(src.Token), ".")
		if len(parts) != 3 || parts[0] != LeaseTokenPrefix {
			return nil, ErrLeaseInvalidFormat
		}
		decPayload, err := base64.RawURLEncoding.DecodeString(parts[1])
		if err != nil || len(decPayload) == 0 {
			return nil, ErrLeaseInvalidFormat
		}
		decSig, err := base64.RawURLEncoding.DecodeString(parts[2])
		if err != nil || len(decSig) == 0 {
			return nil, ErrLeaseInvalidSignature
		}
		if err := json.Unmarshal(decPayload, &payload); err != nil {
			return nil, ErrLeaseInvalidFormat
		}

		// Strict anti-tamper cross-check: if structured fields or signature were also supplied alongside token,
		// every supplied field MUST match the signed payload inside the token!
		if (src.UserID != "" && src.UserID != payload.UserID) ||
			(src.Username != "" && src.Username != payload.Username) ||
			(src.MachineID != "" && normalizeLeaseMachineID(src.MachineID) != normalizeLeaseMachineID(payload.MachineID)) ||
			(src.Tier != "" && src.Tier != payload.Tier) ||
			(src.DiscountBps != 0 && src.DiscountBps != payload.DiscountBps) ||
			(src.MaxConcurrentTasks != 0 && src.MaxConcurrentTasks != payload.MaxConcurrentTasks) ||
			(src.MaxCollabEditors != 0 && src.MaxCollabEditors != payload.MaxCollabEditors) ||
			(src.IssuedAt != 0 && src.IssuedAt != payload.IssuedAt) ||
			(src.ExpiresAt != 0 && src.ExpiresAt != payload.ExpiresAt) ||
			(src.Issuer != "" && src.Issuer != payload.Issuer) ||
			(src.Alg != "" && !strings.EqualFold(src.Alg, payload.Alg)) {
			return nil, ErrLeaseTampered
		}
		if src.Signature != "" {
			suppliedSig, sigErr := decodeSigString(src.Signature)
			if sigErr != nil || subtle.ConstantTimeCompare(suppliedSig, decSig) != 1 {
				return nil, ErrLeaseTampered
			}
		}
		payloadBytes = decPayload
		sigBytes = decSig
	} else {
		// Structured JSON + signature mode (no compact token supplied)
		if src.Signature == "" {
			return nil, ErrLeaseInvalidFormat
		}
		decSig, err := decodeSigString(src.Signature)
		if err != nil || len(decSig) == 0 {
			return nil, ErrLeaseInvalidSignature
		}
		payload = src.OfflineLeasePayload
		if payload.Alg == "" {
			payload.Alg = LeaseAlgEd25519
		}
		marshaled, err := json.Marshal(payload)
		if err != nil {
			return nil, ErrLeaseInvalidFormat
		}
		payloadBytes = marshaled
		sigBytes = decSig
	}

	// Semantic sanity checks on payload
	if strings.TrimSpace(payload.UserID) == "" || strings.TrimSpace(payload.Username) == "" {
		return nil, ErrLeaseInvalidFormat
	}
	basePlan, knownTier := e.plans[payload.Tier]
	if !knownTier {
		return nil, fmt.Errorf("%w: 未知的会员等级 %q", ErrLeaseInvalidFormat, payload.Tier)
	}
	if payload.IssuedAt <= 0 || payload.ExpiresAt <= payload.IssuedAt {
		return nil, ErrLeaseInvalidFormat
	}
	maxWindow := int64((PaidLeaseDuration + 24*time.Hour).Seconds())
	if payload.Tier == TierFree {
		maxWindow = int64((FreeLeaseDuration + 24*time.Hour).Seconds())
	}
	if payload.ExpiresAt-payload.IssuedAt > maxWindow {
		return nil, fmt.Errorf("%w: 租约有效期超出等级上限", ErrLeaseTampered)
	}
	if payload.DiscountBps <= 0 || payload.DiscountBps > 10000 || payload.MaxConcurrentTasks <= 0 || payload.MaxCollabEditors <= 0 {
		return nil, ErrLeaseInvalidFormat
	}
	if payload.PlanName == "" {
		payload.PlanName = basePlan.Name
	}

	algNorm := strings.TrimSpace(payload.Alg)
	switch {
	case strings.EqualFold(algNorm, LeaseAlgHMAC256) || strings.EqualFold(algNorm, "HS256"):
		// Anti-algorithm-confusion guard:
		// 1) If an Ed25519 public key is already pinned on this node, reject HMAC-SHA256 downgrade/confusion!
		// 2) Only accept HMAC-SHA256 when HUAHUA_LEASE_SECRET was explicitly configured on the engine (never from request body!).
		if len(e.trustedLeasePubKeys) > 0 || len(e.trustedLeasePubKey) == ed25519.PublicKeySize {
			return nil, fmt.Errorf("%w: 本机已绑定 Ed25519 验签公钥，拒绝混用 HMAC-SHA256 租约", ErrLeaseUntrustedKey)
		}
		secret := e.leaseSharedSecret
		if len(secret) == 0 {
			return nil, fmt.Errorf("%w: 本机未通过环境变量配置 HUAHUA_LEASE_SECRET，拒绝 HMAC-SHA256 租约", ErrLeaseInvalidSignature)
		}
		mac := hmac.New(sha256.New, secret)
		_, _ = mac.Write(payloadBytes)
		expectedMAC := mac.Sum(nil)
		if subtle.ConstantTimeCompare(sigBytes, expectedMAC) != 1 {
			return nil, ErrLeaseInvalidSignature
		}
		payload.Alg = LeaseAlgHMAC256
		return &SignedOfflineLease{
			OfflineLeasePayload: payload,
			Token: LeaseTokenPrefix + "." +
				base64.RawURLEncoding.EncodeToString(payloadBytes) + "." +
				base64.RawURLEncoding.EncodeToString(sigBytes),
			Signature: hex.EncodeToString(sigBytes),
		}, nil

	case algNorm == "" || strings.EqualFold(algNorm, LeaseAlgEd25519) || strings.EqualFold(algNorm, "EdDSA"):
		pubKey, err := e.resolveVerificationPubKeyLocked(payload.KeyID, src.PublicKey, in.PublicKey)
		if err != nil {
			return nil, err
		}
		if len(sigBytes) != ed25519.SignatureSize || !ed25519.Verify(pubKey, payloadBytes, sigBytes) {
			return nil, ErrLeaseInvalidSignature
		}
		payload.Alg = LeaseAlgEd25519
		return &SignedOfflineLease{
			OfflineLeasePayload: payload,
			Token: LeaseTokenPrefix + "." +
				base64.RawURLEncoding.EncodeToString(payloadBytes) + "." +
				base64.RawURLEncoding.EncodeToString(sigBytes),
			Signature: hex.EncodeToString(sigBytes),
			PublicKey: hex.EncodeToString(pubKey),
		}, nil

	default:
		return nil, fmt.Errorf("%w: 不支持的签名算法 %q", ErrLeaseInvalidFormat, payload.Alg)
	}
}

func (e *Engine) resolveVerificationPubKeyLocked(keyID, leasePubHex, inputPubHex string) (ed25519.PublicKey, error) {
	// Security P0-06 (1): Completely removed unconstrained TOFU trust-on-first-use bypass!
	// ONLY Ed25519 public keys present in the explicitly configured/pinned trusted key set are accepted.
	if len(e.trustedLeasePubKeys) == 0 {
		return nil, fmt.Errorf("%w: 未配置受信任的官方 Ed25519 验签公钥，禁止导入未知公钥签发的离线租约", ErrLeaseUntrustedKey)
	}

	candHex := strings.TrimSpace(inputPubHex)
	if candHex == "" {
		candHex = strings.TrimSpace(leasePubHex)
	}

	if candHex != "" {
		candBytes, err := hex.DecodeString(candHex)
		if err != nil || len(candBytes) != ed25519.PublicKeySize {
			return nil, ErrLeaseUntrustedKey
		}
		var matched ed25519.PublicKey
		for _, trusted := range e.trustedLeasePubKeys {
			if subtle.ConstantTimeCompare(candBytes, trusted) == 1 {
				matched = trusted
				break
			}
		}
		if len(matched) != ed25519.PublicKeySize {
			return nil, ErrLeaseUntrustedKey
		}
		if keyID != "" && keyID != ed25519KeyID(matched) {
			return nil, ErrLeaseUntrustedKey
		}
		return matched, nil
	}

	// No explicit publicKey provided in input/lease: match strictly by keyID (or single pinned key).
	if keyID != "" {
		for _, trusted := range e.trustedLeasePubKeys {
			if ed25519KeyID(trusted) == keyID {
				return trusted, nil
			}
		}
		return nil, ErrLeaseUntrustedKey
	}
	if len(e.trustedLeasePubKeys) == 1 {
		for _, trusted := range e.trustedLeasePubKeys {
			return trusted, nil
		}
	}
	if len(e.trustedLeasePubKey) == ed25519.PublicKeySize {
		return e.trustedLeasePubKey, nil
	}
	return nil, ErrLeaseUntrustedKey
}

func (e *Engine) isClockRolledBackLocked(now time.Time) bool {
	if e.data.LeaseHighWaterUnix <= 0 {
		return false
	}
	return now.Unix()+MaxLeaseClockRollbackSeconds < e.data.LeaseHighWaterUnix
}

func (e *Engine) checkAndAdvanceClockHighWaterLocked(now time.Time) (rolledBack bool) {
	nowUnix := now.Unix()
	if e.data.LeaseHighWaterUnix > 0 && nowUnix+MaxLeaseClockRollbackSeconds < e.data.LeaseHighWaterUnix {
		return true
	}
	if e.data.LeaseHighWaterUnix > 0 && nowUnix > e.data.LeaseHighWaterUnix {
		e.data.LeaseHighWaterUnix = nowUnix
		_ = e.saveLocked()
	}
	return false
}

// activeValidOfflineLeaseLocked validates cached offline lease against monotonic clock high-water mark,
// strong local machine binding, issuedAt sanity, and expiry.
func (e *Engine) activeValidOfflineLeaseLocked(u *UserMembershipState, now time.Time) *SignedOfflineLease {
	if u == nil {
		return nil
	}
	rolledBack := e.checkAndAdvanceClockHighWaterLocked(now)
	if u.ActiveOfflineLease == nil {
		return nil
	}
	if rolledBack {
		return nil
	}
	lease := u.ActiveOfflineLease
	leaseMach := normalizeLeaseMachineID(lease.MachineID)
	if leaseMach == "" || e.localMachineID == "" || leaseMach != e.localMachineID {
		return nil
	}
	nowUnix := now.Unix()
	if nowUnix+MaxLeaseClockRollbackSeconds < lease.IssuedAt {
		return nil
	}
	if e.data.LeaseHighWaterUnix == 0 && nowUnix > 0 {
		e.data.LeaseHighWaterUnix = nowUnix
		_ = e.saveLocked()
	}
	effectiveNow := nowUnix
	if e.data.LeaseHighWaterUnix > effectiveNow {
		effectiveNow = e.data.LeaseHighWaterUnix
	}
	if effectiveNow > lease.ExpiresAt {
		return nil
	}
	return cloneLease(lease)
}

func decodeSigString(s string) ([]byte, error) {
	clean := strings.TrimSpace(s)
	if b, err := hex.DecodeString(clean); err == nil && len(b) > 0 {
		return b, nil
	}
	if b, err := base64.RawURLEncoding.DecodeString(clean); err == nil && len(b) > 0 {
		return b, nil
	}
	return base64.StdEncoding.DecodeString(clean)
}

func (e *Engine) effectivePlanForUserLocked(u *UserMembershipState, now time.Time) (MembershipPlan, *SignedOfflineLease) {
	basePlan, ok := e.plans[u.CurrentTier]
	if !ok {
		basePlan = e.plans[TierFree]
	}
	active := e.activeValidOfflineLeaseLocked(u, now)
	if active == nil {
		return basePlan, nil
	}

	if tierRank(active.Tier) < tierRank(u.CurrentTier) {
		return basePlan, active
	}

	leasedPlan, exists := e.plans[active.Tier]
	if !exists {
		leasedPlan = basePlan
	}
	if active.PlanName != "" {
		leasedPlan.Name = active.PlanName
	}
	if active.DiscountBps > 0 {
		leasedPlan.DiscountBps = active.DiscountBps
	}
	if active.MaxConcurrentTasks > 0 {
		leasedPlan.MaxConcurrentTasks = active.MaxConcurrentTasks
	}
	if active.MaxCollabEditors > 0 {
		leasedPlan.MaxCollabEditors = active.MaxCollabEditors
	}
	return leasedPlan, active
}

func cloneLease(l *SignedOfflineLease) *SignedOfflineLease {
	if l == nil {
		return nil
	}
	cp := *l
	if l.ImportedAt != nil {
		t := *l.ImportedAt
		cp.ImportedAt = &t
	}
	return &cp
}

func cloneUserWithLease(u *UserMembershipState, effPlan MembershipPlan, activeLease *SignedOfflineLease) *UserMembershipState {
	cp := cloneUser(u)
	cp.ActiveOfflineLease = activeLease
	if activeLease != nil && tierRank(activeLease.Tier) >= tierRank(cp.CurrentTier) {
		cp.CurrentTier = activeLease.Tier
		exp := time.Unix(activeLease.ExpiresAt, 0)
		if cp.TierExpiresAt == nil || exp.After(*cp.TierExpiresAt) {
			cp.TierExpiresAt = &exp
		}
	}
	return cp
}
