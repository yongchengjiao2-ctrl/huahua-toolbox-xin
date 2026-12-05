package licensing

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// runtimeIsTesting indirection enables deterministic unit testing of non-test production builds.
var runtimeIsTesting = testing.Testing

func allowTestEnvOverrides() bool {
	return runtimeIsTesting()
}

func shouldSeedDemoCodes() bool {
	if raw, ok := os.LookupEnv("HUAHUA_SEED_DEMO_CODES"); ok {
		v := strings.ToLower(strings.TrimSpace(raw))
		if v != "" {
			return v == "true" || v == "1" || v == "yes"
		}
	}
	return runtimeIsTesting()
}

const (
	hardwareAppSalt = "HuahuaToolboxV6::HardwareFingerprintSalt::2026-M7-OMOC"
	anchorKeySalt   = "HuahuaToolboxV6::DeviceHighWaterAnchor::2026-AntiReset-v1"
	codeAlphabet    = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"
	machineAlphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"
)

var (
	ErrAnchorTampered = errors.New("本机免费试用锚点签名校验失败，疑似被篡改")
)

type HardwareIdentity struct {
	MachineID       string `json:"machineId"`
	FingerprintHash string `json:"fingerprintHash"`
	DeviceLabel     string `json:"deviceLabel"`
	OSInfo          string `json:"osInfo"`
	ElapsedMicros   int64  `json:"elapsedMicros"`
}

var (
	cachedHostOnce sync.Once
	cachedHostID   HardwareIdentity
)

// CollectHardwareIdentity gathers genuine OS/hardware identifiers in <5ms
// (Windows Registry MachineGuid + Volume Serial + CPU + BaseBoard via fast Win32 syscalls)
// and produces a salted SHA-256 normalized machine code HHM-XXXX-XXXX-XXXX-XXXX.
func CollectHardwareIdentity() HardwareIdentity {
	cachedHostOnce.Do(func() {
		cachedHostID = collectHardwareIdentityFresh()
	})
	// Security P0-05: HUAHUA_TEST_MACHINE_ID is strictly ignored in production binaries (only honored under `go test`).
	if allowTestEnvOverrides() {
		if testID := strings.TrimSpace(os.Getenv("HUAHUA_TEST_MACHINE_ID")); testID != "" {
			if norm, ok := ValidateMachineID(testID); ok {
				sum := sha256.Sum256([]byte(hardwareAppSalt + "|test-override|" + norm))
				cp := cachedHostID
				cp.MachineID = norm
				cp.FingerprintHash = hex.EncodeToString(sum[:])
				return cp
			}
			mid, fp := DeriveMachineIDFromSeed("test-seed:" + testID)
			cp := cachedHostID
			cp.MachineID = mid
			cp.FingerprintHash = fp
			return cp
		}
	}
	return cachedHostID
}

func collectHardwareIdentityFresh() HardwareIdentity {
	start := time.Now()
	traits := collectPlatformHardwareTraits()

	rawComposite := strings.Join([]string{
		strings.ToLower(strings.TrimSpace(traits.MachineGUID)),
		strings.ToUpper(strings.TrimSpace(traits.VolumeSerial)),
		strings.ToLower(strings.TrimSpace(traits.CPUIdentifier)),
		strings.ToLower(strings.TrimSpace(traits.BoardIdentity)),
	}, "|")
	if strings.ReplaceAll(rawComposite, "|", "") == "" {
		rawComposite = "fallback|" + strings.ToLower(traits.Hostname) + "|" + runtime.GOOS + "|" + runtime.GOARCH
	}

	machineID, fpHash := DeriveMachineIDFromSeed(rawComposite)
	label := strings.TrimSpace(traits.Hostname)
	if label == "" {
		label = runtime.GOOS + "-workstation"
	}
	return HardwareIdentity{
		MachineID:       machineID,
		FingerprintHash: fpHash,
		DeviceLabel:     label,
		OSInfo:          runtime.GOOS + "/" + runtime.GOARCH,
		ElapsedMicros:   time.Since(start).Microseconds(),
	}
}

// DeriveMachineIDFromSeed computes a salted SHA-256 fingerprintHash and formats HHM-XXXX-XXXX-XXXX-XXXX.
func DeriveMachineIDFromSeed(rawSeed string) (machineID string, fingerprintHash string) {
	h := sha256.Sum256([]byte(hardwareAppSalt + "|" + rawSeed))
	fingerprintHash = hex.EncodeToString(h[:])

	// Map first 16 digest bytes deterministically into 4x4 uppercase alphanumeric blocks
	var b strings.Builder
	b.Grow(23)
	b.WriteString("HHM-")
	for i := 0; i < 16; i++ {
		if i > 0 && i%4 == 0 {
			b.WriteByte('-')
		}
		idx := int(h[i]) % len(machineAlphabet)
		b.WriteByte(machineAlphabet[idx])
	}
	return b.String(), fingerprintHash
}

// ValidateMachineID validates and normalizes a canonical machine code: HHM-XXXX-XXXX-XXXX-XXXX.
func ValidateMachineID(raw string) (string, bool) {
	s := strings.ToUpper(strings.TrimSpace(raw))
	if len(s) != 23 || !strings.HasPrefix(s, "HHM-") {
		return "", false
	}
	parts := strings.Split(s[4:], "-")
	if len(parts) != 4 {
		return "", false
	}
	for _, grp := range parts {
		if len(grp) != 4 {
			return "", false
		}
		for i := 0; i < 4; i++ {
			c := grp[i]
			if !((c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z')) {
				return "", false
			}
		}
	}
	return s, true
}

// GenerateLicenseCodeString generates a cryptographically random HHCODE-XXXX-XXXX-XXXX activation code.
func GenerateLicenseCodeString() string {
	buf := make([]byte, 12)
	if _, err := io.ReadFull(rand.Reader, buf); err != nil {
		sum := sha256.Sum256([]byte(fmt.Sprintf("%d", time.Now().UnixNano())))
		copy(buf, sum[:12])
	}
	var b strings.Builder
	b.Grow(21)
	b.WriteString("HHCODE-")
	for i := 0; i < 12; i++ {
		if i > 0 && i%4 == 0 {
			b.WriteByte('-')
		}
		b.WriteByte(codeAlphabet[int(buf[i])%len(codeAlphabet)])
	}
	return b.String()
}

// NormalizeLicenseCode trims and uppercases an activation code and checks basic sanity.
func NormalizeLicenseCode(raw string) (string, bool) {
	s := strings.ToUpper(strings.TrimSpace(raw))
	if len(s) < 8 || len(s) > 64 {
		return "", false
	}
	if !strings.HasPrefix(s, "HHCODE-") {
		return "", false
	}
	rest := s[len("HHCODE-"):]
	if rest == "" {
		return "", false
	}
	for i := 0; i < len(rest); i++ {
		c := rest[i]
		if !((c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z') || c == '-') {
			return "", false
		}
	}
	return s, true
}

// DefaultAnchorDir resolves the machine-level persistent anchor directory outside project data-dir.
// Security P0-05: HUAHUA_LICENSE_ANCHOR_DIR and test anchor isolation are ONLY honored when testing.Testing() is true;
// production release binaries always ignore HUAHUA_LICENSE_ANCHOR_DIR and store the anchor in the OS user profile.
func DefaultAnchorDir(dataDir string) string {
	if allowTestEnvOverrides() {
		if envDir := strings.TrimSpace(os.Getenv("HUAHUA_LICENSE_ANCHOR_DIR")); envDir != "" {
			return envDir
		}
		// Isolate automatic test processes so running `go test ./...` repeatedly does not pollute the host OS user profile
		cleanData := filepath.Clean(dataDir)
		return filepath.Join(cleanData, ".test-hw-anchor")
	}
	if appData := strings.TrimSpace(os.Getenv("APPDATA")); appData != "" {
		return filepath.Join(appData, "HuahuaDeviceAnchor")
	}
	if cfgDir, err := os.UserConfigDir(); err == nil && cfgDir != "" {
		return filepath.Join(cfgDir, "HuahuaDeviceAnchor")
	}
	if homeDir, err := os.UserHomeDir(); err == nil && homeDir != "" {
		return filepath.Join(homeDir, ".huahua-device-anchor")
	}
	return filepath.Join(filepath.Dir(filepath.Clean(dataDir)), ".huahua-device-anchor")
}

type anchorPayload struct {
	Version           int             `json:"v"`
	MaxUsedByMachine  map[string]int  `json:"maxUsedByMachine"`
	Tampered          bool            `json:"tampered,omitempty"`
	TamperedMachines  map[string]bool `json:"tamperedMachines,omitempty"`
	UpdatedAtUnixNano int64           `json:"updatedAt"`
}

type signedAnchorEnvelope struct {
	Version    string `json:"ver"`
	CipherText string `json:"ct"`
	Signature  string `json:"sig"`
}

type highWaterAnchor struct {
	mu       sync.Mutex
	filePath string
	aesKey   []byte
	hmacKey  []byte
}

func newHighWaterAnchor(anchorDir string) *highWaterAnchor {
	aesSum := sha256.Sum256([]byte(anchorKeySalt + "|AES256GCM"))
	macSum := sha256.Sum256([]byte(anchorKeySalt + "|HMACSHA256"))
	return &highWaterAnchor{
		filePath: filepath.Join(anchorDir, "hw_trial_anchor_v6.sig"),
		aesKey:   aesSum[:],
		hmacKey:  macSum[:],
	}
}

// ReadHighWaterMark returns the persisted maxUsedFreeTrials for machineID.
// If the anchor file exists on disk and fails signature/AES-GCM verification OR has sticky tamper state, tampered=true is returned.
func (a *highWaterAnchor) ReadHighWaterMark(machineID string) (maxUsed int, tampered bool, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	payload, diskTampered, err := a.loadLocked()
	if err != nil {
		return 0, diskTampered, err
	}
	if payload.Tampered || (payload.TamperedMachines != nil && payload.TamperedMachines[machineID]) {
		return payload.MaxUsedByMachine[machineID], true, ErrAnchorTampered
	}
	return payload.MaxUsedByMachine[machineID], false, nil
}

// SyncHighWaterMark atomically advances maxUsedFreeTrials = max(existing, used) and writes encrypted + HMAC-signed state.
// Sticky tamper state is strictly preserved and NEVER cleared by normal consumption!
func (a *highWaterAnchor) SyncHighWaterMark(machineID string, used int) error {
	if used <= 0 || machineID == "" {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()

	payload, diskTampered, _ := a.loadLocked()
	if diskTampered {
		payload = anchorPayload{
			Version:          1,
			MaxUsedByMachine: map[string]int{machineID: used},
			Tampered:         true,
			TamperedMachines: map[string]bool{machineID: true},
		}
		payload.UpdatedAtUnixNano = time.Now().UnixNano()
		return a.saveLocked(payload)
	}
	if payload.MaxUsedByMachine == nil {
		payload.MaxUsedByMachine = make(map[string]int)
	}
	if used > payload.MaxUsedByMachine[machineID] {
		payload.MaxUsedByMachine[machineID] = used
		payload.UpdatedAtUnixNano = time.Now().UnixNano()
		return a.saveLocked(payload)
	}
	return nil
}

// AdminForceSetUsed updates the anchor explicitly when an administrator resets a machine's free quota.
func (a *highWaterAnchor) AdminForceSetUsed(machineID string, used int) error {
	if machineID == "" {
		return nil
	}
	if used < 0 {
		used = 0
	}
	a.mu.Lock()
	defer a.mu.Unlock()

	payload, diskTampered, _ := a.loadLocked()
	if diskTampered || payload.MaxUsedByMachine == nil {
		payload = anchorPayload{
			Version:          1,
			MaxUsedByMachine: make(map[string]int),
			TamperedMachines: make(map[string]bool),
		}
	}
	if payload.TamperedMachines != nil {
		delete(payload.TamperedMachines, machineID)
	}
	if len(payload.TamperedMachines) == 0 {
		payload.Tampered = false
	}
	payload.MaxUsedByMachine[machineID] = used
	payload.UpdatedAtUnixNano = time.Now().UnixNano()
	return a.saveLocked(payload)
}

func (a *highWaterAnchor) loadLocked() (anchorPayload, bool, error) {
	raw, err := os.ReadFile(a.filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return anchorPayload{Version: 1, MaxUsedByMachine: make(map[string]int)}, false, nil
		}
		return anchorPayload{}, false, err
	}
	var env signedAnchorEnvelope
	if err := json.Unmarshal(raw, &env); err != nil || env.Version != "HHA1" || env.CipherText == "" || env.Signature == "" {
		return anchorPayload{}, true, ErrAnchorTampered
	}

	mac := hmac.New(sha256.New, a.hmacKey)
	_, _ = mac.Write([]byte(env.Version + "." + env.CipherText))
	expectedSig := hex.EncodeToString(mac.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(strings.ToLower(env.Signature)), []byte(expectedSig)) != 1 {
		return anchorPayload{}, true, ErrAnchorTampered
	}

	sealed, err := base64.RawURLEncoding.DecodeString(env.CipherText)
	if err != nil {
		return anchorPayload{}, true, ErrAnchorTampered
	}
	block, err := aes.NewCipher(a.aesKey)
	if err != nil {
		return anchorPayload{}, false, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return anchorPayload{}, false, err
	}
	ns := gcm.NonceSize()
	if len(sealed) < ns+gcm.Overhead() {
		return anchorPayload{}, true, ErrAnchorTampered
	}
	plain, err := gcm.Open(nil, sealed[:ns], sealed[ns:], []byte("huahua-hw-anchor-v1"))
	if err != nil {
		return anchorPayload{}, true, ErrAnchorTampered
	}
	var payload anchorPayload
	if err := json.Unmarshal(plain, &payload); err != nil {
		return anchorPayload{}, true, ErrAnchorTampered
	}
	if payload.MaxUsedByMachine == nil {
		payload.MaxUsedByMachine = make(map[string]int)
	}
	return payload, false, nil
}

func (a *highWaterAnchor) saveLocked(payload anchorPayload) error {
	if err := os.MkdirAll(filepath.Dir(a.filePath), 0o755); err != nil {
		return err
	}
	plain, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	block, err := aes.NewCipher(a.aesKey)
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return err
	}
	sealed := gcm.Seal(nonce, nonce, plain, []byte("huahua-hw-anchor-v1"))
	ct := base64.RawURLEncoding.EncodeToString(sealed)

	mac := hmac.New(sha256.New, a.hmacKey)
	_, _ = mac.Write([]byte("HHA1." + ct))
	sig := hex.EncodeToString(mac.Sum(nil))

	envBytes, err := json.Marshal(signedAnchorEnvelope{
		Version:    "HHA1",
		CipherText: ct,
		Signature:  sig,
	})
	if err != nil {
		return err
	}
	tmp := a.filePath + ".tmp"
	if err := os.WriteFile(tmp, envBytes, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, a.filePath)
}
