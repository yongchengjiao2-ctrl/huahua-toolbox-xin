package entitlement

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	rollingTokenPrefix = "hhdrm1."
	maxRiskAlerts      = 500
	watermarkVersion1  = byte(0x01)
)

// Zero-width invisible Unicode steganography alphabet.
const (
	zwStartA rune = '\u2062' // Invisible Times
	zwStartB rune = '\u2063' // Invisible Separator
	zwSym00  rune = '\u200B' // Zero Width Space
	zwSym01  rune = '\u200C' // Zero Width Non-Joiner
	zwSym10  rune = '\u200D' // Zero Width Joiner
	zwSym11  rune = '\u2060' // Word Joiner
)

var (
	zwStartSentinel     = string([]rune{zwStartA, zwStartB})
	zwEndSentinel       = string([]rune{zwStartB, zwStartA})
	defaultWatermarkKey = sha256.Sum256([]byte("huahua-toolbox-v6-default-watermark-fallback-key"))
)

type persistedAntiCrackStore struct {
	SchemaVersion int             `json:"schemaVersion"`
	Config        AntiCrackConfig `json:"config"`
	RiskAlerts    []RiskAlert     `json:"riskAlerts,omitempty"`
}

type antiCrackManager struct {
	mu           sync.Mutex
	storageFile  string
	sessionKey   []byte
	watermarkKey []byte
	now          func() time.Time

	config        AntiCrackConfig
	rateBuckets   map[string][]time.Time
	usedNonces    map[string]int64 // key -> expiresAtUnix
	riskAlerts    []RiskAlert
}

func defaultAntiCrackConfig(level AntiCrackLevel) AntiCrackConfig {
	switch level {
	case AntiCrackL1Standard:
		return AntiCrackConfig{
			Level:                     AntiCrackL1Standard,
			ForbidLocalCoreAssets:     false,
			BlockRawTemplateExport:    false,
			RequireRollingToken:       false,
			SessionTokenTTLSeconds:    MaxL3RollingTokenTTLSeconds,
			EnforceNonceReplayGuard:   false,
			AntiScrapeEnabled:         false,
			RateLimitWindowSeconds:    60,
			RateLimitMaxRequests:      120,
			BurstWindowSeconds:        5,
			BurstThresholdRequests:    30,
			InvisibleWatermarkEnabled: false,
			DesktopPolicy: DesktopShellPolicy{
				DisableDevTools:       false,
				DisableContextMenu:    false,
				BlockLocalCacheDump:   false,
				AllowOfflineCoreCache: true,
			},
		}

	case AntiCrackL3StrictDRM:
		return AntiCrackConfig{
			Level:                     AntiCrackL3StrictDRM,
			ForbidLocalCoreAssets:     true,
			BlockRawTemplateExport:    true,
			RequireRollingToken:       true,
			SessionTokenTTLSeconds:    MaxL3RollingTokenTTLSeconds, // Strictly <= 15 minutes
			EnforceNonceReplayGuard:   false,
			AntiScrapeEnabled:         true,
			RateLimitWindowSeconds:    60,
			RateLimitMaxRequests:      20,
			BurstWindowSeconds:        5,
			BurstThresholdRequests:    6,
			InvisibleWatermarkEnabled: true,
			DesktopPolicy: DesktopShellPolicy{
				DisableDevTools:       true,
				DisableContextMenu:    true,
				BlockLocalCacheDump:   true,
				AllowOfflineCoreCache: false,
				DisablePrintScreen:    true,
			},
		}

	default: // AntiCrackL2CloudCore (commercial recommended default)
		return AntiCrackConfig{
			Level:                     AntiCrackL2CloudCore,
			ForbidLocalCoreAssets:     true,
			BlockRawTemplateExport:    true,
			RequireRollingToken:       false,
			SessionTokenTTLSeconds:    MaxL3RollingTokenTTLSeconds,
			EnforceNonceReplayGuard:   false,
			AntiScrapeEnabled:         true,
			RateLimitWindowSeconds:    60,
			RateLimitMaxRequests:      60,
			BurstWindowSeconds:        5,
			BurstThresholdRequests:    15,
			InvisibleWatermarkEnabled: false,
			DesktopPolicy: DesktopShellPolicy{
				DisableDevTools:       false,
				DisableContextMenu:    false,
				BlockLocalCacheDump:   true,
				AllowOfflineCoreCache: false,
			},
		}
	}
}

func newAntiCrackManager(storageFile string, initialLevel AntiCrackLevel, sessionKey, watermarkKey []byte, nowFn func() time.Time) (*antiCrackManager, error) {
	if !IsValidAntiCrackLevel(initialLevel) {
		initialLevel = AntiCrackL2CloudCore
	}
	m := &antiCrackManager{
		storageFile:  storageFile,
		sessionKey:   sessionKey,
		watermarkKey: watermarkKey,
		now:          nowFn,
		config:       defaultAntiCrackConfig(initialLevel),
		rateBuckets:  make(map[string][]time.Time),
		usedNonces:   make(map[string]int64),
		riskAlerts:   make([]RiskAlert, 0, 32),
	}
	_ = m.loadLocked()
	return m, nil
}

func (m *antiCrackManager) loadLocked() error {
	raw, err := os.ReadFile(m.storageFile)
	if err != nil {
		return err
	}
	var dump persistedAntiCrackStore
	if err := json.Unmarshal(raw, &dump); err != nil {
		return err
	}
	if IsValidAntiCrackLevel(dump.Config.Level) {
		m.config = dump.Config
		enforceAntiCrackInvariants(&m.config)
	}
	if len(dump.RiskAlerts) > 0 {
		if len(dump.RiskAlerts) > maxRiskAlerts {
			dump.RiskAlerts = dump.RiskAlerts[len(dump.RiskAlerts)-maxRiskAlerts:]
		}
		m.riskAlerts = dump.RiskAlerts
	}
	return nil
}

func (m *antiCrackManager) saveLocked() error {
	dump := persistedAntiCrackStore{
		SchemaVersion: 1,
		Config:        m.config,
		RiskAlerts:    m.riskAlerts,
	}
	return atomicWriteJSON(m.storageFile, dump, 0o600)
}

func enforceAntiCrackInvariants(cfg *AntiCrackConfig) {
	if !IsValidAntiCrackLevel(cfg.Level) {
		cfg.Level = AntiCrackL2CloudCore
	}
	if cfg.RateLimitWindowSeconds <= 0 {
		cfg.RateLimitWindowSeconds = 60
	}
	if cfg.RateLimitMaxRequests <= 0 {
		cfg.RateLimitMaxRequests = 20
	}
	if cfg.BurstWindowSeconds <= 0 {
		cfg.BurstWindowSeconds = 5
	}
	if cfg.SessionTokenTTLSeconds <= 0 {
		cfg.SessionTokenTTLSeconds = MaxL3RollingTokenTTLSeconds
	}
	// Enforce security baselines by level so L2/L3 protections cannot be accidentally weakened.
	switch cfg.Level {
	case AntiCrackL2CloudCore:
		cfg.ForbidLocalCoreAssets = true
		cfg.BlockRawTemplateExport = true
		cfg.DesktopPolicy.BlockLocalCacheDump = true
		cfg.DesktopPolicy.AllowOfflineCoreCache = false
	case AntiCrackL3StrictDRM:
		cfg.ForbidLocalCoreAssets = true
		cfg.BlockRawTemplateExport = true
		cfg.RequireRollingToken = true
		if cfg.SessionTokenTTLSeconds > MaxL3RollingTokenTTLSeconds {
			cfg.SessionTokenTTLSeconds = MaxL3RollingTokenTTLSeconds
		}
		cfg.AntiScrapeEnabled = true
		cfg.InvisibleWatermarkEnabled = true
		cfg.DesktopPolicy.DisableDevTools = true
		cfg.DesktopPolicy.DisableContextMenu = true
		cfg.DesktopPolicy.BlockLocalCacheDump = true
		cfg.DesktopPolicy.AllowOfflineCoreCache = false
	}
}

// GetAntiCrackConfig returns a safe copy of the current anti-crack configuration.
func (s *Service) GetAntiCrackConfig() AntiCrackConfig {
	s.antiCrack.mu.Lock()
	defer s.antiCrack.mu.Unlock()
	return s.antiCrack.config
}

// UpdateAntiCrackConfig updates the active L1/L2/L3 protection level and anti-scrape thresholds, persisting atomically.
func (s *Service) UpdateAntiCrackConfig(in AntiCrackConfigUpdateInput) (AntiCrackConfig, error) {
	s.antiCrack.mu.Lock()
	defer s.antiCrack.mu.Unlock()

	next := s.antiCrack.config

	if in.Level != nil {
		if !IsValidAntiCrackLevel(*in.Level) {
			return AntiCrackConfig{}, newDomainError(http.StatusBadRequest, ErrCodeInvalidRequest, fmt.Sprintf("无效的防破解安全等级 %q（仅支持 L1_STANDARD / L2_CLOUD_CORE / L3_STRICT_DRM）", *in.Level), nil)
		}
		// Reset to the target level's recommended baseline first, then apply explicit overrides below.
		next = defaultAntiCrackConfig(*in.Level)
	}

	if in.SessionTokenTTLSeconds != nil {
		if *in.SessionTokenTTLSeconds <= 0 || *in.SessionTokenTTLSeconds > MaxL3RollingTokenTTLSeconds {
			return AntiCrackConfig{}, newDomainError(http.StatusBadRequest, ErrCodeInvalidRequest, fmt.Sprintf("滚动会话令牌有效期必须在 1~%d 秒（最长 15 分钟）之间", MaxL3RollingTokenTTLSeconds), nil)
		}
		next.SessionTokenTTLSeconds = *in.SessionTokenTTLSeconds
	}
	if in.EnforceNonceReplayGuard != nil {
		next.EnforceNonceReplayGuard = *in.EnforceNonceReplayGuard
	}
	if in.AntiScrapeEnabled != nil {
		next.AntiScrapeEnabled = *in.AntiScrapeEnabled
	}
	if in.RateLimitWindowSeconds != nil {
		if *in.RateLimitWindowSeconds < 1 || *in.RateLimitWindowSeconds > 3600 {
			return AntiCrackConfig{}, newDomainError(http.StatusBadRequest, ErrCodeInvalidRequest, "防爬统计窗口必须在 1~3600 秒之间", nil)
		}
		next.RateLimitWindowSeconds = *in.RateLimitWindowSeconds
	}
	if in.RateLimitMaxRequests != nil {
		if *in.RateLimitMaxRequests < 1 || *in.RateLimitMaxRequests > 10000 {
			return AntiCrackConfig{}, newDomainError(http.StatusBadRequest, ErrCodeInvalidRequest, "防爬窗口最大请求次数必须在 1~10000 之间", nil)
		}
		next.RateLimitMaxRequests = *in.RateLimitMaxRequests
	}
	if in.BurstWindowSeconds != nil {
		if *in.BurstWindowSeconds < 1 || *in.BurstWindowSeconds > 60 {
			return AntiCrackConfig{}, newDomainError(http.StatusBadRequest, ErrCodeInvalidRequest, "突发检测窗口必须在 1~60 秒之间", nil)
		}
		next.BurstWindowSeconds = *in.BurstWindowSeconds
	}
	if in.BurstThresholdRequests != nil {
		if *in.BurstThresholdRequests < 0 || *in.BurstThresholdRequests > 1000 {
			return AntiCrackConfig{}, newDomainError(http.StatusBadRequest, ErrCodeInvalidRequest, "突发阈值必须在 0~1000 之间", nil)
		}
		next.BurstThresholdRequests = *in.BurstThresholdRequests
	}
	if in.InvisibleWatermarkEnabled != nil {
		next.InvisibleWatermarkEnabled = *in.InvisibleWatermarkEnabled
	}
	if in.DisableDevTools != nil {
		next.DesktopPolicy.DisableDevTools = *in.DisableDevTools
	}
	if in.DisableContextMenu != nil {
		next.DesktopPolicy.DisableContextMenu = *in.DisableContextMenu
	}
	if in.BlockLocalCacheDump != nil {
		next.DesktopPolicy.BlockLocalCacheDump = *in.BlockLocalCacheDump
	}

	enforceAntiCrackInvariants(&next)

	actor := strings.TrimSpace(in.UpdatedBy)
	if actor == "" {
		actor = "admin"
	}
	next.UpdatedBy = actor
	next.UpdatedAt = s.antiCrack.now().UTC()

	s.antiCrack.config = next
	if err := s.antiCrack.saveLocked(); err != nil {
		return AntiCrackConfig{}, newDomainError(http.StatusInternalServerError, ErrCodeInternal, "保存防破解安全策略失败: "+err.Error(), nil)
	}
	return next, nil
}

// ListRiskAlerts returns recent anti-scrape & DRM risk alerts (newest first).
func (s *Service) ListRiskAlerts(limit int) []RiskAlert {
	s.antiCrack.mu.Lock()
	defer s.antiCrack.mu.Unlock()
	if limit <= 0 || limit > len(s.antiCrack.riskAlerts) {
		limit = len(s.antiCrack.riskAlerts)
	}
	out := make([]RiskAlert, 0, limit)
	for i := len(s.antiCrack.riskAlerts) - 1; i >= len(s.antiCrack.riskAlerts)-limit; i-- {
		out = append(out, s.antiCrack.riskAlerts[i])
	}
	return out
}

// ResetAntiScrapeCounters clears in-memory sliding-window buckets (e.g., admin reset or test isolation).
func (s *Service) ResetAntiScrapeCounters() {
	s.antiCrack.mu.Lock()
	defer s.antiCrack.mu.Unlock()
	s.antiCrack.rateBuckets = make(map[string][]time.Time)
	s.antiCrack.usedNonces = make(map[string]int64)
}

// ApplyCloudProtectionHeaders attaches mandatory anti-cache & cloud-only DRM headers to HTTP responses.
func ApplyCloudProtectionHeaders(w http.ResponseWriter, cfg AntiCrackConfig, cloudProtected bool) {
	if w == nil {
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set(HeaderAntiCrackLevel, string(cfg.Level))
	if cloudProtected || AntiCrackLevelRank(cfg.Level) >= AntiCrackLevelRank(AntiCrackL2CloudCore) {
		w.Header().Set("Cache-Control", HeaderCacheControlNoStore)
		w.Header().Set("Pragma", "no-cache")
		w.Header().Set("Expires", "0")
		w.Header().Set(HeaderHuahuaProtection, HeaderProtectionValue)
	}
	if cfg.Level == AntiCrackL3StrictDRM || (cfg.DesktopPolicy.DisableDevTools && cfg.DesktopPolicy.BlockLocalCacheDump) {
		directives := make([]string, 0, 4)
		if cfg.DesktopPolicy.DisableDevTools {
			directives = append(directives, "disable-devtools")
		}
		if cfg.DesktopPolicy.DisableContextMenu {
			directives = append(directives, "disable-context-menu")
		}
		if cfg.DesktopPolicy.BlockLocalCacheDump {
			directives = append(directives, "block-local-cache-dump")
		}
		if len(directives) > 0 {
			w.Header().Set(HeaderDRMPolicy, strings.Join(directives, ";"))
		}
	}
}

// =============================================================================
// L3 Rolling Short-Lived Session Token (<= 15 min, bound to userId + machineId + nonce)
// =============================================================================

// IssueRollingSessionToken mints a cryptographically signed short-lived rolling session token
// strongly bound to userId + machineId + server random nonce (max 15 minutes TTL).
func (s *Service) IssueRollingSessionToken(userID, machineID, scope string) (RollingSessionToken, error) {
	uid := strings.TrimSpace(userID)
	mid := strings.TrimSpace(machineID)
	if uid == "" {
		return RollingSessionToken{}, newDomainError(http.StatusUnauthorized, ErrCodeUnauthorized, "签发滚动会话令牌需要有效 userId", nil)
	}
	if mid == "" {
		return RollingSessionToken{}, newDomainError(http.StatusBadRequest, ErrCodeInvalidRequest, "签发滚动会话令牌需要有效 machineId（一机一码设备标识）", nil)
	}
	sc := strings.TrimSpace(scope)
	if sc == "" {
		sc = "cloud_vault_exec"
	}

	s.antiCrack.mu.Lock()
	cfg := s.antiCrack.config
	now := s.antiCrack.now().UTC()
	sessionKey := s.antiCrack.sessionKey
	s.antiCrack.mu.Unlock()

	ttl := cfg.SessionTokenTTLSeconds
	if ttl <= 0 || ttl > MaxL3RollingTokenTTLSeconds {
		ttl = MaxL3RollingTokenTTLSeconds
	}

	claims := RollingSessionTokenClaims{
		TokenID:   "rtk_" + randHex(8),
		UserID:    uid,
		MachineID: mid,
		Nonce:     randHex(12),
		Scope:     sc,
		IssuedAt:  now.Unix(),
		ExpiresAt: now.Add(time.Duration(ttl) * time.Second).Unix(),
	}

	payloadBytes, err := json.Marshal(claims)
	if err != nil {
		return RollingSessionToken{}, newDomainError(http.StatusInternalServerError, ErrCodeInternal, "序列化滚动令牌失败", nil)
	}
	encodedPayload := base64.RawURLEncoding.EncodeToString(payloadBytes)
	signingInput := rollingTokenPrefix + encodedPayload

	mac := hmac.New(sha256.New, sessionKey)
	_, _ = mac.Write([]byte(signingInput))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))

	return RollingSessionToken{
		Token:          signingInput + "." + sig,
		TokenID:        claims.TokenID,
		UserID:         claims.UserID,
		MachineID:      claims.MachineID,
		Nonce:          claims.Nonce,
		Scope:          claims.Scope,
		TTLSeconds:     ttl,
		IssuedAt:       now.Format(time.RFC3339),
		ExpiresAt:      time.Unix(claims.ExpiresAt, 0).UTC().Format(time.RFC3339),
		AntiCrackLevel: string(cfg.Level),
	}, nil
}

// VerifyRollingSessionToken validates signature, <=15m lifetime, expiration, userId, machineId, and nonce binding.
func (s *Service) VerifyRollingSessionToken(rawToken, expectedUserID, expectedMachineID, expectedNonce string) (*RollingSessionTokenClaims, error) {
	token := strings.TrimSpace(rawToken)
	if token == "" {
		return nil, newDomainError(http.StatusUnauthorized, ErrCodeSessionTokenMissing, "L3 严格防破解模式要求提供有效滚动短效会话令牌（最长 15 分钟）", nil)
	}
	if !strings.HasPrefix(token, rollingTokenPrefix) {
		return nil, newDomainError(http.StatusUnauthorized, ErrCodeSessionTokenInvalid, "滚动会话令牌格式无效", nil)
	}

	rest := strings.TrimPrefix(token, rollingTokenPrefix)
	dotIdx := strings.LastIndexByte(rest, '.')
	if dotIdx <= 0 || dotIdx >= len(rest)-1 {
		return nil, newDomainError(http.StatusUnauthorized, ErrCodeSessionTokenInvalid, "滚动会话令牌结构损坏", nil)
	}

	encodedPayload := rest[:dotIdx]
	encodedSig := rest[dotIdx+1:]

	s.antiCrack.mu.Lock()
	cfg := s.antiCrack.config
	nowUnix := s.antiCrack.now().UTC().Unix()
	sessionKey := s.antiCrack.sessionKey
	s.antiCrack.mu.Unlock()

	signingInput := rollingTokenPrefix + encodedPayload
	mac := hmac.New(sha256.New, sessionKey)
	_, _ = mac.Write([]byte(signingInput))
	expectedSig := mac.Sum(nil)

	actualSig, err := base64.RawURLEncoding.DecodeString(encodedSig)
	if err != nil || subtle.ConstantTimeCompare(actualSig, expectedSig) != 1 {
		return nil, newDomainError(http.StatusUnauthorized, ErrCodeSessionTokenInvalid, "滚动会话令牌签名校验失败", nil)
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(encodedPayload)
	if err != nil {
		return nil, newDomainError(http.StatusUnauthorized, ErrCodeSessionTokenInvalid, "滚动会话令牌载荷解码失败", nil)
	}

	var claims RollingSessionTokenClaims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return nil, newDomainError(http.StatusUnauthorized, ErrCodeSessionTokenInvalid, "滚动会话令牌载荷格式无效", nil)
	}
	if claims.UserID == "" || claims.MachineID == "" || claims.Nonce == "" {
		return nil, newDomainError(http.StatusUnauthorized, ErrCodeSessionTokenInvalid, "滚动会话令牌缺少必需绑定字段（userId/machineId/nonce）", nil)
	}
	if claims.ExpiresAt-claims.IssuedAt <= 0 || claims.ExpiresAt-claims.IssuedAt > MaxL3RollingTokenTTLSeconds {
		return nil, newDomainError(http.StatusUnauthorized, ErrCodeSessionTokenInvalid, "滚动会话令牌生命周期超出 L3 允许上限（15 分钟）", nil)
	}
	if nowUnix > claims.ExpiresAt {
		return nil, newDomainError(http.StatusUnauthorized, ErrCodeSessionTokenExpired, "滚动会话令牌已过期，请重新刷新短效会话凭证", nil)
	}
	if strings.TrimSpace(expectedUserID) != "" && subtle.ConstantTimeCompare([]byte(claims.UserID), []byte(strings.TrimSpace(expectedUserID))) != 1 {
		return nil, newDomainError(http.StatusUnauthorized, ErrCodeSessionTokenInvalid, "滚动会话令牌与当前登录账号不匹配", nil)
	}
	if strings.TrimSpace(expectedMachineID) != "" && subtle.ConstantTimeCompare([]byte(claims.MachineID), []byte(strings.TrimSpace(expectedMachineID))) != 1 {
		return nil, newDomainError(http.StatusUnauthorized, ErrCodeSessionTokenInvalid, "滚动会话令牌与当前设备机器码不匹配", nil)
	}
	if strings.TrimSpace(expectedNonce) != "" && subtle.ConstantTimeCompare([]byte(claims.Nonce), []byte(strings.TrimSpace(expectedNonce))) != 1 {
		return nil, newDomainError(http.StatusUnauthorized, ErrCodeSessionTokenInvalid, "滚动会话令牌 nonce 防重放校验失败", nil)
	}

	if cfg.EnforceNonceReplayGuard {
		s.antiCrack.mu.Lock()
		// Prune expired entries first
		for k, exp := range s.antiCrack.usedNonces {
			if exp < nowUnix {
				delete(s.antiCrack.usedNonces, k)
			}
		}
		nonceKey := claims.TokenID + ":" + claims.Nonce
		if _, replayed := s.antiCrack.usedNonces[nonceKey]; replayed {
			s.antiCrack.mu.Unlock()
			return nil, newDomainError(http.StatusUnauthorized, ErrCodeSessionTokenInvalid, "检测到滚动会话令牌 nonce 重放攻击，已拒绝执行", nil)
		}
		s.antiCrack.usedNonces[nonceKey] = claims.ExpiresAt
		s.antiCrack.mu.Unlock()
	}

	return &claims, nil
}

// =============================================================================
// Sliding-Window Anti-Scrape & Automated Traversal Throttler (HTTP 429)
// =============================================================================

// CheckAntiScrape enforces sliding-window + rapid-burst throttling keyed by (userId, machineId, clientIP).
// Returns a 429 DomainError if automated AI/script scraping is detected.
func (s *Service) CheckAntiScrape(userID, machineID, clientIP, featureID, assetID string) error {
	s.antiCrack.mu.Lock()
	defer s.antiCrack.mu.Unlock()

	cfg := s.antiCrack.config
	if !cfg.AntiScrapeEnabled {
		return nil
	}

	now := s.antiCrack.now().UTC()
	windowDur := time.Duration(cfg.RateLimitWindowSeconds) * time.Second
	burstDur := time.Duration(cfg.BurstWindowSeconds) * time.Second

	uid := strings.TrimSpace(userID)
	mid := strings.TrimSpace(machineID)
	ip := strings.TrimSpace(clientIP)
	if ip == "" {
		ip = "127.0.0.1"
	}

	// Primary key binds userId + machineId + IP; secondary key guards against rotating accounts on same machine/IP.
	keys := []string{fmt.Sprintf("umi:%s|%s|%s", uid, mid, ip)}
	if mid != "" {
		keys = append(keys, fmt.Sprintf("mi:%s|%s", mid, ip))
	}

	for idx, key := range keys {
		history := pruneTimestamps(s.antiCrack.rateBuckets[key], now.Add(-windowDur))
		maxAllowed := cfg.RateLimitMaxRequests
		if idx > 0 {
			// Secondary machine+IP bucket allows slight headroom for multi-user studio workstations while still stopping farm scrapers.
			maxAllowed = cfg.RateLimitMaxRequests + maxInt(2, cfg.RateLimitMaxRequests/4)
		}

		// Check sustained window quota
		if len(history) >= maxAllowed {
			retrySec := computeRetryAfter(history, now, windowDur)
			alert := s.antiCrack.recordAlertLocked(RiskAlert{
				ID:               "rsk_" + randHex(6),
				Severity:         "high",
				EventType:        "anti_scrape_window_exceeded",
				UserID:           uid,
				MachineID:        mid,
				ClientIP:         ip,
				FeatureID:        featureID,
				AssetID:          assetID,
				RequestsInWindow: len(history) + 1,
				WindowSeconds:    cfg.RateLimitWindowSeconds,
				Reason:           fmt.Sprintf("触发反 AI 批量抓爬窗口限流：%d 秒内请求超过上限 %d 次", cfg.RateLimitWindowSeconds, maxAllowed),
				CreatedAt:        now,
			})
			s.antiCrack.rateBuckets[key] = history
			return newDomainError(http.StatusTooManyRequests, ErrCodeAntiScrapeThrottled,
				fmt.Sprintf("检测到高频自动化遍历行为，已触发风控限流，请在 %d 秒后重试。", retrySec),
				map[string]any{
					"retryAfterSeconds": retrySec,
					"windowSeconds":     cfg.RateLimitWindowSeconds,
					"maxRequests":       maxAllowed,
					"alertId":           alert.ID,
				})
		}

		// Check rapid-fire burst scraper detection (only on primary bucket)
		if idx == 0 && cfg.BurstThresholdRequests > 0 {
			burstCount := countSince(history, now.Add(-burstDur))
			if burstCount >= cfg.BurstThresholdRequests {
				retrySec := maxInt(cfg.BurstWindowSeconds, 5)
				alert := s.antiCrack.recordAlertLocked(RiskAlert{
					ID:               "rsk_" + randHex(6),
					Severity:         "critical",
					EventType:        "anti_scrape_burst_bot_detected",
					UserID:           uid,
					MachineID:        mid,
					ClientIP:         ip,
					FeatureID:        featureID,
					AssetID:          assetID,
					RequestsInWindow: burstCount + 1,
					WindowSeconds:    cfg.BurstWindowSeconds,
					Reason:           fmt.Sprintf("检测到疑似脚本/AI 并发高频遍历：%d 秒内突发请求达到 %d 次（阈值 %d）", cfg.BurstWindowSeconds, burstCount+1, cfg.BurstThresholdRequests),
					CreatedAt:        now,
				})
				s.antiCrack.rateBuckets[key] = history
				return newDomainError(http.StatusTooManyRequests, ErrCodeAntiScrapeThrottled,
					fmt.Sprintf("检测到短时突发脚本抓爬特征，已临时拦截核心接口并上报风控，请在 %d 秒后重试。", retrySec),
					map[string]any{
						"retryAfterSeconds": retrySec,
						"burstWindowSec":    cfg.BurstWindowSeconds,
						"burstThreshold":    cfg.BurstThresholdRequests,
						"alertId":           alert.ID,
					})
			}
		}

		history = append(history, now)
		s.antiCrack.rateBuckets[key] = history
	}

	return nil
}

func (m *antiCrackManager) recordAlertLocked(alert RiskAlert) RiskAlert {
	m.riskAlerts = append(m.riskAlerts, alert)
	if len(m.riskAlerts) > maxRiskAlerts {
		m.riskAlerts = m.riskAlerts[len(m.riskAlerts)-maxRiskAlerts:]
	}
	_ = m.saveLocked()
	return alert
}

func pruneTimestamps(list []time.Time, cutoff time.Time) []time.Time {
	if len(list) == 0 {
		return list
	}
	idx := 0
	for idx < len(list) && !list[idx].After(cutoff) {
		idx++
	}
	if idx == 0 {
		return list
	}
	if idx >= len(list) {
		return list[:0]
	}
	kept := make([]time.Time, len(list)-idx)
	copy(kept, list[idx:])
	return kept
}

func countSince(list []time.Time, cutoff time.Time) int {
	count := 0
	for i := len(list) - 1; i >= 0; i-- {
		if list[i].After(cutoff) {
			count++
		} else {
			break
		}
	}
	return count
}

func computeRetryAfter(history []time.Time, now time.Time, window time.Duration) int {
	if len(history) == 0 {
		return 1
	}
	oldest := history[0]
	rem := window - now.Sub(oldest)
	sec := int(rem.Seconds()) + 1
	if sec < 1 {
		sec = 1
	}
	return sec
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// =============================================================================
// Invisible Zero-Width Forensic Watermark (Inject / Extract / Strip)
// =============================================================================

// InjectWatermark embeds a server-keyed cryptographic invisible zero-width watermark into text.
func (s *Service) InjectWatermark(text, userID, machineID string) string {
	return InjectInvisibleWatermark(text, userID, machineID, s.antiCrack.now().UTC(), s.antiCrack.watermarkKey)
}

// TraceWatermark extracts and cryptographically verifies the invisible zero-width leak fingerprint
// from suspected leaked text (prompts, SOPs, commercial analysis reports).
func (s *Service) TraceWatermark(leakedText string) WatermarkPayload {
	return ExtractInvisibleWatermark(leakedText, s.antiCrack.watermarkKey)
}

// InjectInvisibleWatermark encodes (userID, machineID, timestamp) into an obfuscated, HMAC-authenticated
// binary frame mapped onto zero-width Unicode characters, embedding it at up to 2 resilient anchor points
// without altering any visible character of text.
func InjectInvisibleWatermark(text, userID, machineID string, ts time.Time, hmacKey []byte) string {
	if text == "" {
		return text
	}
	key := resolveWatermarkKey(hmacKey)
	if ts.IsZero() {
		ts = time.Now().UTC()
	}

	frameBytes, err := buildWatermarkFrame(userID, machineID, ts.UTC().Unix(), key)
	if err != nil {
		return text
	}
	encodedFrame := encodeBytesToZeroWidth(frameBytes)

	// Place frame at natural anchor points (never splitting UTF-8 characters or tokens):
	// 1. Right after the first newline (if multiline) AND near the end (for partial copy-paste resilience).
	// 2. For single-line text, embed once cleanly at the end of the text.
	firstNL := strings.IndexByte(text, '\n')
	if firstNL >= 0 && firstNL < len(text)-1 {
		// Embed after first newline and also build a second independently salted frame near the end.
		frame2Bytes, err2 := buildWatermarkFrame(userID, machineID, ts.UTC().Unix(), key)
		encodedFrame2 := encodedFrame
		if err2 == nil {
			encodedFrame2 = encodeBytesToZeroWidth(frame2Bytes)
		}
		var b strings.Builder
		b.Grow(len(text) + len(encodedFrame) + len(encodedFrame2))
		b.WriteString(text[:firstNL+1])
		b.WriteString(encodedFrame)
		b.WriteString(text[firstNL+1:])
		b.WriteString(encodedFrame2)
		return b.String()
	}

	return text + encodedFrame
}

// ExtractInvisibleWatermark scans suspected leaked text for zero-width forensic frames,
// decrypts & verifies the HMAC-SHA256 authentication tag, and returns the culprit's userId, machineId, and timestamp.
func ExtractInvisibleWatermark(leakedText string, hmacKey []byte) WatermarkPayload {
	if leakedText == "" {
		return WatermarkPayload{}
	}
	key := resolveWatermarkKey(hmacKey)

	var result WatermarkPayload
	search := leakedText
	for {
		startIdx := strings.Index(search, zwStartSentinel)
		if startIdx < 0 {
			break
		}
		afterStart := search[startIdx+len(zwStartSentinel):]
		endIdx := strings.Index(afterStart, zwEndSentinel)
		if endIdx < 0 {
			break
		}

		frameRunes := afterStart[:endIdx]
		search = afterStart[endIdx+len(zwEndSentinel):]

		rawBytes, ok := decodeZeroWidthToBytes(frameRunes)
		if !ok {
			result.TamperedFrames++
			continue
		}
		uid, mid, tsUnix, verified, err := parseAndVerifyWatermarkFrame(rawBytes, key)
		if err != nil {
			result.TamperedFrames++
			continue
		}
		if verified {
			result.MatchCount++
			if !result.Found {
				result.Found = true
				result.Verified = true
				result.Version = "v1"
				result.UserID = uid
				result.MachineID = mid
				result.IssuedAtUnix = tsUnix
				result.IssuedAt = time.Unix(tsUnix, 0).UTC()
			}
		} else {
			result.TamperedFrames++
		}
	}
	return result
}

// StripInvisibleWatermark removes all watermark alphabet zero-width characters, returning exact visible text.
func StripInvisibleWatermark(text string) string {
	var b strings.Builder
	b.Grow(len(text))
	for _, r := range text {
		switch r {
		case zwStartA, zwStartB, zwSym00, zwSym01, zwSym10, zwSym11:
			continue
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func resolveWatermarkKey(hmacKey []byte) []byte {
	if len(hmacKey) > 0 {
		return hmacKey
	}
	return defaultWatermarkKey[:]
}

func buildWatermarkFrame(userID, machineID string, tsUnix int64, key []byte) ([]byte, error) {
	uBytes := []byte(strings.TrimSpace(userID))
	mBytes := []byte(strings.TrimSpace(machineID))
	if len(uBytes) > 128 {
		uBytes = uBytes[:128]
	}
	if len(mBytes) > 128 {
		mBytes = mBytes[:128]
	}

	plain := make([]byte, 8+2+len(uBytes)+2+len(mBytes))
	binary.BigEndian.PutUint64(plain[0:8], uint64(tsUnix))
	binary.BigEndian.PutUint16(plain[8:10], uint16(len(uBytes)))
	copy(plain[10:10+len(uBytes)], uBytes)
	off := 10 + len(uBytes)
	binary.BigEndian.PutUint16(plain[off:off+2], uint16(len(mBytes)))
	copy(plain[off+2:], mBytes)

	nonce := make([]byte, 4)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}

	cipherBytes := xorWithKeystream(plain, key, nonce)

	// Frame: [version(1) | nonce(4) | cipherBytes(len(plain)) | hmacTag(4)]
	frame := make([]byte, 1+4+len(cipherBytes)+4)
	frame[0] = watermarkVersion1
	copy(frame[1:5], nonce)
	copy(frame[5:5+len(cipherBytes)], cipherBytes)

	tag := computeWatermarkTag(frame[:5+len(cipherBytes)], key)
	copy(frame[5+len(cipherBytes):], tag)
	return frame, nil
}

func parseAndVerifyWatermarkFrame(frame, key []byte) (userID, machineID string, tsUnix int64, verified bool, err error) {
	// Minimum valid length: version(1) + nonce(4) + ts(8) + uLen(2) + mLen(2) + tag(4) = 21 bytes
	if len(frame) < 21 {
		return "", "", 0, false, errors.New("watermark frame too short")
	}
	if frame[0] != watermarkVersion1 {
		return "", "", 0, false, errors.New("unsupported watermark version")
	}
	body := frame[:len(frame)-4]
	gotTag := frame[len(frame)-4:]
	expectedTag := computeWatermarkTag(body, key)
	if subtle.ConstantTimeCompare(gotTag, expectedTag) != 1 {
		return "", "", 0, false, nil
	}

	nonce := body[1:5]
	cipherBytes := body[5:]
	plain := xorWithKeystream(cipherBytes, key, nonce)
	if len(plain) < 12 {
		return "", "", 0, false, errors.New("watermark payload corrupted")
	}

	tsUnix = int64(binary.BigEndian.Uint64(plain[0:8]))
	uLen := int(binary.BigEndian.Uint16(plain[8:10]))
	if 10+uLen+2 > len(plain) {
		return "", "", 0, false, errors.New("watermark userId length out of bounds")
	}
	userID = string(plain[10 : 10+uLen])
	off := 10 + uLen
	mLen := int(binary.BigEndian.Uint16(plain[off : off+2]))
	if off+2+mLen != len(plain) {
		return "", "", 0, false, errors.New("watermark machineId length out of bounds")
	}
	machineID = string(plain[off+2 : off+2+mLen])
	return userID, machineID, tsUnix, true, nil
}

func computeWatermarkTag(body, key []byte) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte("hhwm-tag-v1:"))
	_, _ = mac.Write(body)
	sum := mac.Sum(nil)
	return sum[:4]
}

func xorWithKeystream(input, key, nonce []byte) []byte {
	out := make([]byte, len(input))
	var ctrBuf [4]byte
	pos := 0
	for block := uint32(0); pos < len(input); block++ {
		binary.BigEndian.PutUint32(ctrBuf[:], block)
		h := sha256.New()
		_, _ = h.Write([]byte("hhwm-ks-v1:"))
		_, _ = h.Write(key)
		_, _ = h.Write(nonce)
		_, _ = h.Write(ctrBuf[:])
		stream := h.Sum(nil)
		for i := 0; i < len(stream) && pos < len(input); i++ {
			out[pos] = input[pos] ^ stream[i]
			pos++
		}
	}
	return out
}

func encodeBytesToZeroWidth(data []byte) string {
	var b strings.Builder
	b.Grow(len(zwStartSentinel) + len(zwEndSentinel) + len(data)*12)
	b.WriteString(zwStartSentinel)
	for _, bt := range data {
		for shift := 6; shift >= 0; shift -= 2 {
			pair := (bt >> uint(shift)) & 0x03
			switch pair {
			case 0:
				b.WriteRune(zwSym00)
			case 1:
				b.WriteRune(zwSym01)
			case 2:
				b.WriteRune(zwSym10)
			case 3:
				b.WriteRune(zwSym11)
			}
		}
	}
	b.WriteString(zwEndSentinel)
	return b.String()
}

func decodeZeroWidthToBytes(encoded string) ([]byte, bool) {
	symbols := make([]byte, 0, len(encoded)/3)
	for _, r := range encoded {
		switch r {
		case zwSym00:
			symbols = append(symbols, 0)
		case zwSym01:
			symbols = append(symbols, 1)
		case zwSym10:
			symbols = append(symbols, 2)
		case zwSym11:
			symbols = append(symbols, 3)
		default:
			// Ignore unexpected characters inside damaged frames? No — strict decoding rejects corruption.
			return nil, false
		}
	}
	if len(symbols) == 0 || len(symbols)%4 != 0 {
		return nil, false
	}
	out := make([]byte, len(symbols)/4)
	for i := 0; i < len(out); i++ {
		out[i] = (symbols[i*4] << 6) |
			(symbols[i*4+1] << 4) |
			(symbols[i*4+2] << 2) |
			symbols[i*4+3]
	}
	return out, true
}
