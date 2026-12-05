package siteadmin

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	stateSchemaVersion   = 2
	maxLoginAuditLogs    = 10000
	maxAntiBotEvents     = 10000
	maxDownloadLogs      = 10000
	maxAdminUserActions  = 5000
	antiBotSecretAAD     = "siteadmin:antibot:provider_secret"
	paymentDestAADPrefix = "siteadmin:payment_dest:"
)

type persistedState struct {
	SchemaVersion       int                                     `json:"schemaVersion"`
	LoginAuditLogs      []LoginAuditEvent                       `json:"loginAuditLogs"`
	UserRiskControls    map[string]*UserRiskRecord              `json:"userRiskControls"`
	AdminUserActions    []AdminUserActionLog                    `json:"adminUserActions"`
	AutoFlaggedBotIPs   map[string]*AutoFlaggedIPRecord         `json:"autoFlaggedBotIps"`
	PaymentDestinations map[string]*PersistedPaymentDestination `json:"paymentDestinations"`
	OrderPayoutRoutings map[string]*OrderPayoutRecord           `json:"orderPayoutRoutings"` // keyed by OrderNo
	AntiBotConfig       PersistedAntiBotConfig                  `json:"antiBotConfig"`
	AntiBotEvents       []AntiBotEvent                          `json:"antiBotEvents"`
	SoftwareReleases    map[string]*SoftwareRelease             `json:"softwareReleases"` // keyed by Release ID
	DownloadLogs        []DownloadLog                           `json:"downloadLogs"`
}

// Store provides thread-safe atomic persistence and AES-256-GCM secret protection
// for the fused siteadmin state at <data-dir>/site_admin_state.json.
type Store struct {
	mu          sync.RWMutex
	dataDir     string
	storageFile string
	masterKey   []byte
	now         func() time.Time
	state       persistedState
	syncHook    ExternalSQLSyncHook
}

func newStore(cfg Config, nowFn func() time.Time) (*Store, error) {
	dataDir := strings.TrimSpace(cfg.DataDir)
	if dataDir == "" {
		dataDir = "."
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("create siteadmin data dir: %w", err)
	}

	var masterKey []byte
	if len(cfg.MasterKey) == 32 {
		masterKey = append([]byte(nil), cfg.MasterKey...)
	} else if len(cfg.MasterKey) > 0 {
		sum := sha256.Sum256(cfg.MasterKey)
		masterKey = sum[:]
	} else {
		var err error
		masterKey, err = loadOrCreateMasterKey(dataDir)
		if err != nil {
			return nil, fmt.Errorf("init siteadmin master key: %w", err)
		}
	}

	st := &Store{
		dataDir:     dataDir,
		storageFile: filepath.Join(dataDir, "site_admin_state.json"),
		masterKey:   masterKey,
		now:         nowFn,
		syncHook:    cfg.ExternalSQLSyncHook,
	}
	st.initEmptyStateLocked()
	if err := st.loadFromDisk(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("load site_admin_state.json: %w", err)
	}
	if st.ensureDefaultsLocked() {
		if err := st.saveLocked(); err != nil {
			return nil, fmt.Errorf("save initial site_admin_state.json: %w", err)
		}
	}
	return st, nil
}

func (st *Store) initEmptyStateLocked() {
	now := st.now()
	st.state = persistedState{
		SchemaVersion:       stateSchemaVersion,
		LoginAuditLogs:      make([]LoginAuditEvent, 0, 64),
		UserRiskControls:    make(map[string]*UserRiskRecord),
		AdminUserActions:    make([]AdminUserActionLog, 0, 32),
		AutoFlaggedBotIPs:   make(map[string]*AutoFlaggedIPRecord),
		PaymentDestinations: make(map[string]*PersistedPaymentDestination),
		OrderPayoutRoutings: make(map[string]*OrderPayoutRecord),
		AntiBotConfig:       defaultPersistedAntiBotConfig(now),
		AntiBotEvents:       make([]AntiBotEvent, 0, 64),
		SoftwareReleases:    make(map[string]*SoftwareRelease),
		DownloadLogs:        make([]DownloadLog, 0, 64),
	}
}

func defaultPersistedAntiBotConfig(now time.Time) PersistedAntiBotConfig {
	return PersistedAntiBotConfig{
		Enabled:              true,
		Provider:             AntiBotProviderBuiltin,
		RequireOnRegister:    true,
		RequireOnLogin:       false,
		RequireOnSms:         true,
		RequireOnWechatBind:  true,
		RequireOnDownload:    false,
		AutoFlagBotThreshold: 5,
		BlockFlaggedBots:     true,
		IPWhitelist:          []string{},
		IPBlacklist:          []string{},
		UpdatedAt:            now,
	}
}

func (st *Store) ensureDefaultsLocked() bool {
	changed := false
	if st.state.SchemaVersion < stateSchemaVersion {
		st.state.SchemaVersion = stateSchemaVersion
		changed = true
	}
	if st.state.LoginAuditLogs == nil {
		st.state.LoginAuditLogs = []LoginAuditEvent{}
	}
	if st.state.UserRiskControls == nil {
		st.state.UserRiskControls = make(map[string]*UserRiskRecord)
	}
	if st.state.AdminUserActions == nil {
		st.state.AdminUserActions = []AdminUserActionLog{}
	}
	if st.state.AutoFlaggedBotIPs == nil {
		st.state.AutoFlaggedBotIPs = make(map[string]*AutoFlaggedIPRecord)
	}
	if st.state.PaymentDestinations == nil {
		st.state.PaymentDestinations = make(map[string]*PersistedPaymentDestination)
	}
	if st.state.OrderPayoutRoutings == nil {
		st.state.OrderPayoutRoutings = make(map[string]*OrderPayoutRecord)
	}
	if st.state.AntiBotEvents == nil {
		st.state.AntiBotEvents = []AntiBotEvent{}
	}
	if st.state.SoftwareReleases == nil {
		st.state.SoftwareReleases = make(map[string]*SoftwareRelease)
	}
	if st.state.DownloadLogs == nil {
		st.state.DownloadLogs = []DownloadLog{}
	}
	if strings.TrimSpace(st.state.AntiBotConfig.Provider) == "" {
		st.state.AntiBotConfig = defaultPersistedAntiBotConfig(st.now())
		changed = true
	}
	if st.state.AntiBotConfig.AutoFlagBotThreshold <= 0 {
		st.state.AntiBotConfig.AutoFlagBotThreshold = 5
		changed = true
	}
	if st.state.AntiBotConfig.IPWhitelist == nil {
		st.state.AntiBotConfig.IPWhitelist = []string{}
	}
	if st.state.AntiBotConfig.IPBlacklist == nil {
		st.state.AntiBotConfig.IPBlacklist = []string{}
	}

	if len(st.state.SoftwareReleases) == 0 {
		now := st.now()
		rel := &SoftwareRelease{
			ID:                     "rel_6_0_0_stable",
			Version:                "6.0.0",
			Channel:                ReleaseChannelStable,
			FileName:               "HuahuaToolbox-Setup-x64.exe",
			SHA256:                 "",
			SizeBytes:              0,
			ReleaseNotes:           "花花工具箱正式版：统一账号体系、45+创作者工作台工具、一机一码安全授权与离线加速体验。",
			DownloadMode:           DownloadModeLocalFile,
			RequireLoginToDownload: false,
			IsActive:               true,
			PublishedAt:            now,
			UpdatedAt:              now,
			DownloadCount:          0,
		}
		st.state.SoftwareReleases[rel.ID] = rel
		changed = true
	}
	return changed
}

func (st *Store) loadFromDisk() error {
	raw, err := os.ReadFile(st.storageFile)
	if err != nil {
		return err
	}
	var loaded persistedState
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return err
	}
	st.state = loaded
	return nil
}

func (st *Store) saveLocked() error {
	raw, err := json.MarshalIndent(st.state, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal siteadmin state: %w", err)
	}
	tmp := st.storageFile + ".tmp." + randomHex(6)
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return fmt.Errorf("write temp state file: %w", err)
	}
	if err := os.Rename(tmp, st.storageFile); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("atomic rename state file: %w", err)
	}
	return nil
}

// SetExternalSQLSyncHook installs or clears the external SQL fusion sync callback.
func (st *Store) SetExternalSQLSyncHook(hook ExternalSQLSyncHook) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.syncHook = hook
}

// ExportSnapshot returns a deep-cloned, SQL-aligned snapshot of the fused store.
// All sensitive credentials remain AES-256-GCM encrypted.
func (st *Store) ExportSnapshot() StoreSnapshot {
	st.mu.RLock()
	defer st.mu.RUnlock()
	return st.buildSnapshotLocked()
}

func (st *Store) buildSnapshotLocked() StoreSnapshot {
	snap := StoreSnapshot{
		SchemaVersion:       stateSchemaVersion,
		ExportedAt:          st.now(),
		LoginAuditLogs:      append([]LoginAuditEvent(nil), st.state.LoginAuditLogs...),
		UserRiskControls:    make([]UserRiskRecord, 0, len(st.state.UserRiskControls)),
		AdminUserActions:    append([]AdminUserActionLog(nil), st.state.AdminUserActions...),
		AutoFlaggedBotIPs:   make([]AutoFlaggedIPRecord, 0, len(st.state.AutoFlaggedBotIPs)),
		PaymentDestinations: make([]PersistedPaymentDestination, 0, len(st.state.PaymentDestinations)),
		OrderPayoutRoutings: make([]OrderPayoutRecord, 0, len(st.state.OrderPayoutRoutings)),
		AntiBotConfig:       clonePersistedAntiBotConfig(st.state.AntiBotConfig),
		AntiBotEvents:       append([]AntiBotEvent(nil), st.state.AntiBotEvents...),
		SoftwareReleases:    make([]SoftwareRelease, 0, len(st.state.SoftwareReleases)),
		DownloadLogs:        append([]DownloadLog(nil), st.state.DownloadLogs...),
	}

	for _, u := range st.state.UserRiskControls {
		snap.UserRiskControls = append(snap.UserRiskControls, cloneUserRisk(*u))
	}
	sort.Slice(snap.UserRiskControls, func(i, j int) bool {
		return snap.UserRiskControls[i].UserID < snap.UserRiskControls[j].UserID
	})

	for _, ipRec := range st.state.AutoFlaggedBotIPs {
		snap.AutoFlaggedBotIPs = append(snap.AutoFlaggedBotIPs, *ipRec)
	}
	sort.Slice(snap.AutoFlaggedBotIPs, func(i, j int) bool {
		return snap.AutoFlaggedBotIPs[i].IP < snap.AutoFlaggedBotIPs[j].IP
	})

	for _, d := range st.state.PaymentDestinations {
		snap.PaymentDestinations = append(snap.PaymentDestinations, clonePersistedPaymentDest(*d))
	}
	sort.Slice(snap.PaymentDestinations, func(i, j int) bool {
		return snap.PaymentDestinations[i].ID < snap.PaymentDestinations[j].ID
	})

	for _, o := range st.state.OrderPayoutRoutings {
		snap.OrderPayoutRoutings = append(snap.OrderPayoutRoutings, cloneOrderPayout(*o))
	}
	sort.Slice(snap.OrderPayoutRoutings, func(i, j int) bool {
		return snap.OrderPayoutRoutings[i].CreatedAt.After(snap.OrderPayoutRoutings[j].CreatedAt)
	})

	for _, r := range st.state.SoftwareReleases {
		snap.SoftwareReleases = append(snap.SoftwareReleases, *r)
	}
	sort.Slice(snap.SoftwareReleases, func(i, j int) bool {
		return snap.SoftwareReleases[i].PublishedAt.After(snap.SoftwareReleases[j].PublishedAt)
	})

	return snap
}

// runSyncHook invokes the optional external SQL sync hook outside of any mutex lock.
func (st *Store) runSyncHook(ctx context.Context, eventType string, hook ExternalSQLSyncHook, snap *StoreSnapshot) {
	if hook == nil || snap == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	_ = hook(ctx, eventType, *snap)
}

func (st *Store) prepareHookLocked() (ExternalSQLSyncHook, *StoreSnapshot) {
	if st.syncHook == nil {
		return nil, nil
	}
	snap := st.buildSnapshotLocked()
	return st.syncHook, &snap
}

func (st *Store) getOrCreateUserRiskLocked(userID, username string) *UserRiskRecord {
	uid := strings.TrimSpace(userID)
	rec, exists := st.state.UserRiskControls[uid]
	if !exists || rec == nil {
		rec = &UserRiskRecord{
			UserID:    uid,
			Username:  strings.TrimSpace(username),
			UpdatedAt: st.now(),
		}
		st.state.UserRiskControls[uid] = rec
	} else if strings.TrimSpace(username) != "" && rec.Username == "" {
		rec.Username = strings.TrimSpace(username)
	}
	return rec
}

func (st *Store) appendLoginAuditLocked(ev LoginAuditEvent) {
	st.state.LoginAuditLogs = append(st.state.LoginAuditLogs, ev)
	if len(st.state.LoginAuditLogs) > maxLoginAuditLogs {
		st.state.LoginAuditLogs = append([]LoginAuditEvent(nil), st.state.LoginAuditLogs[len(st.state.LoginAuditLogs)-maxLoginAuditLogs:]...)
	}
}

func (st *Store) appendAdminActionLocked(log AdminUserActionLog) {
	st.state.AdminUserActions = append(st.state.AdminUserActions, log)
	if len(st.state.AdminUserActions) > maxAdminUserActions {
		st.state.AdminUserActions = append([]AdminUserActionLog(nil), st.state.AdminUserActions[len(st.state.AdminUserActions)-maxAdminUserActions:]...)
	}
}

func (st *Store) appendAntiBotEventLocked(ev AntiBotEvent) {
	st.state.AntiBotEvents = append(st.state.AntiBotEvents, ev)
	if len(st.state.AntiBotEvents) > maxAntiBotEvents {
		st.state.AntiBotEvents = append([]AntiBotEvent(nil), st.state.AntiBotEvents[len(st.state.AntiBotEvents)-maxAntiBotEvents:]...)
	}
}

func (st *Store) appendDownloadLogLocked(log DownloadLog) {
	st.state.DownloadLogs = append(st.state.DownloadLogs, log)
	if len(st.state.DownloadLogs) > maxDownloadLogs {
		st.state.DownloadLogs = append([]DownloadLog(nil), st.state.DownloadLogs[len(st.state.DownloadLogs)-maxDownloadLogs:]...)
	}
}

// =============================================================================
// AES-256-GCM Master Key & Authenticated Secret Encryption Helpers
// =============================================================================

func loadOrCreateMasterKey(dataDir string) ([]byte, error) {
	if envVal := strings.TrimSpace(os.Getenv("HUAHUA_MASTER_KEY")); envVal != "" {
		return normalizeMasterKeyBytes(envVal), nil
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	keyFile := filepath.Join(dataDir, ".master-key")
	if raw, err := os.ReadFile(keyFile); err == nil {
		trimmed := strings.TrimSpace(string(raw))
		if decoded, decErr := hex.DecodeString(trimmed); decErr == nil && len(decoded) == 32 {
			return decoded, nil
		}
	}
	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, fmt.Errorf("generate master key: %w", err)
	}
	tmp := keyFile + ".tmp." + randomHex(6)
	if err := os.WriteFile(tmp, []byte(hex.EncodeToString(key)), 0o600); err != nil {
		return nil, fmt.Errorf("write master key temp file: %w", err)
	}
	if err := os.Rename(tmp, keyFile); err != nil {
		_ = os.Remove(tmp)
		return nil, fmt.Errorf("persist master key: %w", err)
	}
	return key, nil
}

func normalizeMasterKeyBytes(raw string) []byte {
	if decoded, err := hex.DecodeString(raw); err == nil && len(decoded) == 32 {
		return decoded
	}
	if decoded, err := base64.StdEncoding.DecodeString(raw); err == nil && len(decoded) == 32 {
		return decoded
	}
	if len([]byte(raw)) == 32 {
		return []byte(raw)
	}
	sum := sha256.Sum256([]byte(raw))
	return sum[:]
}

// EncryptAESGCM encrypts plaintext with AES-256-GCM using a 12-byte random nonce and AAD.
func EncryptAESGCM(masterKey, plaintext, aad []byte) (string, error) {
	if len(masterKey) != 32 {
		return "", errors.New("AES-256-GCM master key must be 32 bytes")
	}
	block, err := aes.NewCipher(masterKey)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, plaintext, aad)
	return "v1:" + base64.StdEncoding.EncodeToString(sealed), nil
}

// DecryptAESGCM authenticates and decrypts an AES-256-GCM ciphertext produced by EncryptAESGCM.
func DecryptAESGCM(masterKey []byte, encoded string, aad []byte) ([]byte, error) {
	if len(masterKey) != 32 {
		return nil, errors.New("AES-256-GCM master key must be 32 bytes")
	}
	trimmed := strings.TrimSpace(encoded)
	if !strings.HasPrefix(trimmed, "v1:") {
		return nil, errors.New("unsupported ciphertext version prefix")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(trimmed, "v1:"))
	if err != nil {
		return nil, fmt.Errorf("decode ciphertext base64: %w", err)
	}
	block, err := aes.NewCipher(masterKey)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	ns := gcm.NonceSize()
	if len(raw) < ns+gcm.Overhead() {
		return nil, errors.New("ciphertext too short")
	}
	plain, err := gcm.Open(nil, raw[:ns], raw[ns:], aad)
	if err != nil {
		return nil, errors.New("AES-256-GCM authentication failed")
	}
	return plain, nil
}

func encryptSecretMap(masterKey []byte, aad string, secrets map[string]string) (string, []string, error) {
	clean := make(map[string]string, len(secrets))
	keys := make([]string, 0, len(secrets))
	for k, v := range secrets {
		ck := strings.TrimSpace(k)
		cv := strings.TrimSpace(v)
		if ck == "" || cv == "" {
			continue
		}
		clean[ck] = cv
		keys = append(keys, ck)
	}
	if len(clean) == 0 {
		return "", nil, nil
	}
	sort.Strings(keys)
	raw, err := json.Marshal(clean)
	if err != nil {
		return "", nil, err
	}
	cipherStr, err := EncryptAESGCM(masterKey, raw, []byte(aad))
	if err != nil {
		return "", nil, err
	}
	return cipherStr, keys, nil
}

func decryptSecretMap(masterKey []byte, aad, cipherStr string) (map[string]string, error) {
	if strings.TrimSpace(cipherStr) == "" {
		return map[string]string{}, nil
	}
	plain, err := DecryptAESGCM(masterKey, cipherStr, []byte(aad))
	if err != nil {
		return nil, err
	}
	var out map[string]string
	if err := json.Unmarshal(plain, &out); err != nil {
		return nil, fmt.Errorf("unmarshal decrypted secrets: %w", err)
	}
	if out == nil {
		out = map[string]string{}
	}
	return out, nil
}

// =============================================================================
// Cloning & Projection Helpers (guarantee zero secret exposure on reads)
// =============================================================================

func cloneTimePtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	cp := *t
	return &cp
}

func cloneUserRisk(r UserRiskRecord) UserRiskRecord {
	r.BannedAt = cloneTimePtr(r.BannedAt)
	r.BotFlaggedAt = cloneTimePtr(r.BotFlaggedAt)
	r.LastSessionRevokeAt = cloneTimePtr(r.LastSessionRevokeAt)
	r.LastLoginAt = cloneTimePtr(r.LastLoginAt)
	return r
}

func cloneOrderPayout(o OrderPayoutRecord) OrderPayoutRecord {
	o.PaidAt = cloneTimePtr(o.PaidAt)
	return o
}

func clonePersistedPaymentDest(d PersistedPaymentDestination) PersistedPaymentDestination {
	d.SecretKeys = append([]string(nil), d.SecretKeys...)
	return d
}

func clonePersistedAntiBotConfig(c PersistedAntiBotConfig) PersistedAntiBotConfig {
	c.IPWhitelist = append([]string(nil), c.IPWhitelist...)
	c.IPBlacklist = append([]string(nil), c.IPBlacklist...)
	return c
}

func toMaskedPaymentDestination(d *PersistedPaymentDestination) PaymentDestination {
	hasSec := strings.TrimSpace(d.SecretConfigCipher) != "" && len(d.SecretKeys) > 0
	var masked map[string]string
	if hasSec {
		masked = make(map[string]string, len(d.SecretKeys))
		for _, k := range d.SecretKeys {
			masked[k] = SecretMask
		}
	}
	return PaymentDestination{
		ID:               d.ID,
		Channel:          d.Channel,
		Label:            d.Label,
		BeneficiaryName:  d.BeneficiaryName,
		AccountMasked:    d.AccountMasked,
		SettlementTarget: d.SettlementTarget,
		MerchantID:       d.MerchantID,
		NotifyURL:        d.NotifyURL,
		Environment:      d.Environment,
		IsDefault:        d.IsDefault,
		Enabled:          d.Enabled,
		SecretConfig:     masked,
		HasSecretConfig:  hasSec,
		SecretKeys:       append([]string(nil), d.SecretKeys...),
		CreatedAt:        d.CreatedAt,
		UpdatedAt:        d.UpdatedAt,
	}
}

func toMaskedAntiBotConfig(c PersistedAntiBotConfig) AntiBotConfig {
	hasSec := strings.TrimSpace(c.ProviderSecretCipher) != ""
	maskedSec := ""
	if hasSec {
		maskedSec = SecretMask
	}
	wl := append([]string(nil), c.IPWhitelist...)
	if wl == nil {
		wl = []string{}
	}
	bl := append([]string(nil), c.IPBlacklist...)
	if bl == nil {
		bl = []string{}
	}
	return AntiBotConfig{
		Enabled:              c.Enabled,
		Provider:             c.Provider,
		SiteKey:              c.SiteKey,
		ProviderSecret:       maskedSec,
		HasProviderSecret:    hasSec,
		RequireOnRegister:    c.RequireOnRegister,
		RequireOnLogin:       c.RequireOnLogin,
		RequireOnSms:         c.RequireOnSms,
		RequireOnWechatBind:  c.RequireOnWechatBind,
		RequireOnDownload:    c.RequireOnDownload,
		AutoFlagBotThreshold: c.AutoFlagBotThreshold,
		BlockFlaggedBots:     c.BlockFlaggedBots,
		IPWhitelist:          wl,
		IPBlacklist:          bl,
		UpdatedBy:            c.UpdatedBy,
		UpdatedAt:            c.UpdatedAt,
	}
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := io.ReadFull(rand.Reader, b); err != nil {
		sum := sha256.Sum256([]byte(fmt.Sprintf("fallback-%d-%d", time.Now().UnixNano(), n)))
		return hex.EncodeToString(sum[:n])
	}
	return hex.EncodeToString(b)
}
