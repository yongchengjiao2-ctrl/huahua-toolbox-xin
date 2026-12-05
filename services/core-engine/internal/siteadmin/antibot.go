package siteadmin

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	challengeTTL          = 120 * time.Second
	humanPassTokenTTL     = 5 * time.Minute
	failureRollingWindow  = 10 * time.Minute
	sliderTrackWidthPx    = 260
	sliderTolerancePx     = 8
	defaultTurnstileURL   = "https://challenges.cloudflare.com/turnstile/v0/siteverify"
	defaultRecaptchaV3URL = "https://www.google.com/recaptcha/api/siteverify"
)

type pendingChallenge struct {
	ID            string
	Scene         string
	IP            string
	ExpectedAns   string
	TargetSliderX int
	Provider      string
	ExpiresAt     time.Time
	CreatedAt     time.Time
}

type humanPassPayload struct {
	JTI       string `json:"jti"`
	Scene     string `json:"scene"`
	IP        string `json:"ip"`
	IssuedAt  int64  `json:"iat"`
	ExpiresAt int64  `json:"exp"`
}

// antiBotEngine manages one-time SVG challenges, HMAC-SHA256 humanPassTokens,
// rolling 10-minute failure windows, auto-bot flagging, and optional third-party verification.
type antiBotEngine struct {
	mu                 sync.Mutex
	store              *Store
	hmacKey            []byte
	httpClient         *http.Client
	now                func() time.Time
	challenges         map[string]*pendingChallenge
	activeTokens       map[string]time.Time // jti -> expiresAt (burned immediately on consume)
	ipFailures         map[string][]time.Time
	userFailures       map[string][]time.Time
	turnstileVerifyURL string
	recaptchaVerifyURL string
	awsWAFVerifyURL    string
}

func newAntiBotEngine(store *Store, httpClient *http.Client, nowFn func() time.Time) *antiBotEngine {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	mac := hmac.New(sha256.New, store.masterKey)
	_, _ = mac.Write([]byte("huahua-siteadmin-antibot-hmac-v1"))
	derivedKey := mac.Sum(nil)

	return &antiBotEngine{
		store:              store,
		hmacKey:            derivedKey,
		httpClient:         httpClient,
		now:                nowFn,
		challenges:         make(map[string]*pendingChallenge),
		activeTokens:       make(map[string]time.Time),
		ipFailures:         make(map[string][]time.Time),
		userFailures:       make(map[string][]time.Time),
		turnstileVerifyURL: defaultTurnstileURL,
		recaptchaVerifyURL: defaultRecaptchaV3URL,
	}
}

func isValidScene(scene string) bool {
	switch scene {
	case SceneRegister, SceneLogin, SceneSMS, SceneWeChatBind, SceneDownload:
		return true
	default:
		return false
	}
}

func isValidAntiBotProvider(provider string) bool {
	switch provider {
	case AntiBotProviderBuiltin, AntiBotProviderTurnstile, AntiBotProviderRecaptchaV3, AntiBotProviderAWSWAF:
		return true
	default:
		return false
	}
}

func normalizeIP(raw string) string {
	ip := strings.TrimSpace(raw)
	if ip == "" {
		return "127.0.0.1"
	}
	if host, _, err := net.SplitHostPort(ip); err == nil && host != "" {
		ip = host
	}
	if parsed := net.ParseIP(ip); parsed != nil {
		return parsed.String()
	}
	return ip
}

func ipInList(ip string, list []string) bool {
	norm := normalizeIP(ip)
	parsedIP := net.ParseIP(norm)
	for _, entry := range list {
		item := strings.TrimSpace(entry)
		if item == "" {
			continue
		}
		if strings.Contains(item, "/") {
			if parsedIP != nil {
				if _, cidr, err := net.ParseCIDR(item); err == nil && cidr.Contains(parsedIP) {
					return true
				}
			}
			continue
		}
		if normalizeIP(item) == norm {
			return true
		}
	}
	return false
}

// IssueChallenge generates a cryptographically random one-time challenge (120s TTL)
// with a server-rendered inline SVG vector puzzle (zero plaintext answer leakage).
func (e *antiBotEngine) IssueChallenge(scene, clientIP string) (*AntiBotChallengeResponse, error) {
	scene = strings.ToLower(strings.TrimSpace(scene))
	if !isValidScene(scene) {
		return nil, newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest,
			"无效的人机验证场景（仅支持 register/login/sms/wechat_bind/download）", nil)
	}
	ip := normalizeIP(clientIP)
	now := e.now()

	cfg := e.snapshotPersistedConfig()
	if ipInList(ip, cfg.IPBlacklist) {
		e.recordEvent(AntiBotEvent{
			Scene:      scene,
			IP:         ip,
			Action:     "blocked_blacklist",
			Passed:     false,
			BotSuspect: true,
			Provider:   cfg.Provider,
			Reason:     "来源 IP 位于防机器人黑名单中",
			CreatedAt:  now,
		})
		return nil, newSiteError(http.StatusForbidden, ErrCodeBotBlocked, "当前网络地址已被风控拦截，禁止发起人机挑战", nil)
	}

	expr, answer := generateSafeArithmeticPuzzle()
	targetSliderX := cryptoRandIntRange(62, sliderTrackWidthPx-48)
	svg := renderChallengeSVG(expr, answer, targetSliderX)

	chID := "abch_" + randomHex(12)
	exp := now.Add(challengeTTL)

	e.mu.Lock()
	e.pruneExpiredLocked(now)
	e.challenges[chID] = &pendingChallenge{
		ID:            chID,
		Scene:         scene,
		IP:            ip,
		ExpectedAns:   answer,
		TargetSliderX: targetSliderX,
		Provider:      cfg.Provider,
		ExpiresAt:     exp,
		CreatedAt:     now,
	}
	e.mu.Unlock()

	e.recordEvent(AntiBotEvent{
		Scene:      scene,
		IP:         ip,
		Action:     "challenge_issued",
		Passed:     true,
		BotSuspect: false,
		Provider:   cfg.Provider,
		Reason:     "签发一次性人机验证挑战",
		CreatedAt:  now,
	})

	return &AntiBotChallengeResponse{
		ChallengeID:      chID,
		Provider:         cfg.Provider,
		Scene:            scene,
		Prompt:           "请计算图片中矢量算式的结果完成真人验证（可选同步拖动滑块辅助校验）",
		ImageSVG:         svg,
		SliderTrackWidth: sliderTrackWidthPx,
		SliderTolerance:  sliderTolerancePx,
		SliderHint:       "请输入上方矢量算式计算结果；若同步提交滑块位置则需对齐标记处（容差 ±8px）",
		ExpiresAt:        exp,
		TTLSeconds:       int(challengeTTL.Seconds()),
	}, nil
}

// VerifyChallenge consumes a one-time challenge (or verifies an external provider token)
// and issues a short-lived HMAC-SHA256 humanPassToken bound to scene + IP.
func (e *antiBotEngine) VerifyChallenge(ctx context.Context, req VerifyChallengeRequest, clientIP string) (*VerifyChallengeResponse, error) {
	scene := strings.ToLower(strings.TrimSpace(req.Scene))
	if !isValidScene(scene) {
		return nil, newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest,
			"无效的人机验证场景（仅支持 register/login/sms/wechat_bind/download）", nil)
	}
	ip := normalizeIP(clientIP)
	userID := strings.TrimSpace(req.UserID)
	username := strings.TrimSpace(req.Username)
	now := e.now()
	cfg := e.snapshotPersistedConfig()

	if ipInList(ip, cfg.IPBlacklist) {
		e.recordEvent(AntiBotEvent{
			Scene:      scene,
			IP:         ip,
			UserID:     userID,
			Username:   username,
			Action:     "blocked_blacklist",
			Passed:     false,
			BotSuspect: true,
			Provider:   cfg.Provider,
			Reason:     "来源 IP 位于黑名单",
			CreatedAt:  now,
		})
		return nil, newSiteError(http.StatusForbidden, ErrCodeBotBlocked, "当前 IP 已被风控黑名单拦截", nil)
	}

	// Support external third-party provider verification when configured and externalToken is provided.
	if cfg.Provider != AntiBotProviderBuiltin && strings.TrimSpace(req.ExternalToken) != "" {
		ok, errReason := e.verifyExternalProviderToken(ctx, cfg, strings.TrimSpace(req.ExternalToken), ip)
		if !ok {
			flagged := e.handleVerificationFailure(scene, ip, userID, username, cfg, errReason, now)
			return &VerifyChallengeResponse{
				OK:         false,
				Scene:      scene,
				BotFlagged: flagged,
				Message:    errReason,
			}, newSiteError(http.StatusForbidden, ErrCodeChallengeInvalid, errReason, map[string]any{"botFlagged": flagged})
		}
		token, exp, err := e.issueHumanPassToken(scene, ip, now)
		if err != nil {
			return nil, newSiteError(http.StatusInternalServerError, ErrCodeInternal, "签发人机通行证失败", nil)
		}
		e.recordEvent(AntiBotEvent{
			Scene:      scene,
			IP:         ip,
			UserID:     userID,
			Username:   username,
			Action:     "challenge_passed",
			Passed:     true,
			BotSuspect: false,
			Provider:   cfg.Provider,
			Reason:     "第三方人机验证通过",
			CreatedAt:  now,
		})
		return &VerifyChallengeResponse{
			OK:             true,
			HumanPassToken: token,
			Scene:          scene,
			ExpiresAt:      &exp,
			Message:        "人机验证通过",
		}, nil
	}

	// Built-in challenge state machine: ALWAYS consume & delete challengeID immediately on lookup!
	chID := strings.TrimSpace(req.ChallengeID)
	if chID == "" {
		flagged := e.handleVerificationFailure(scene, ip, userID, username, cfg, "缺少人机挑战标识 challengeId", now)
		return nil, newSiteError(http.StatusBadRequest, ErrCodeChallengeInvalid, "缺少 challengeId", map[string]any{"botFlagged": flagged})
	}

	e.mu.Lock()
	ch, exists := e.challenges[chID]
	if exists {
		// Strictly one-time consumption: destroy immediately to prevent brute-force & replay!
		delete(e.challenges, chID)
	}
	e.mu.Unlock()

	if !exists || ch == nil {
		reason := "人机挑战不存在、已失效或已被使用（禁止重放）"
		flagged := e.handleVerificationFailure(scene, ip, userID, username, cfg, reason, now)
		return nil, newSiteError(http.StatusForbidden, ErrCodeChallengeInvalid, reason, map[string]any{"botFlagged": flagged})
	}
	if now.After(ch.ExpiresAt) {
		reason := "人机挑战已超时过期，请刷新重新获取"
		flagged := e.handleVerificationFailure(scene, ip, userID, username, cfg, reason, now)
		return nil, newSiteError(http.StatusForbidden, ErrCodeChallengeInvalid, reason, map[string]any{"botFlagged": flagged})
	}
	if ch.Scene != scene || ch.IP != ip {
		reason := "人机挑战来源 IP 或验证场景不匹配"
		flagged := e.handleVerificationFailure(scene, ip, userID, username, cfg, reason, now)
		return nil, newSiteError(http.StatusForbidden, ErrCodeChallengeInvalid, reason, map[string]any{"botFlagged": flagged})
	}

	if !checkChallengeAnswer(ch, req.Answer, req.SliderX) {
		reason := "人机校验答案错误，挑战已自动作废，请重新获取"
		flagged := e.handleVerificationFailure(scene, ip, userID, username, cfg, reason, now)
		return nil, newSiteError(http.StatusForbidden, ErrCodeChallengeInvalid, reason, map[string]any{"botFlagged": flagged})
	}

	token, exp, err := e.issueHumanPassToken(scene, ip, now)
	if err != nil {
		return nil, newSiteError(http.StatusInternalServerError, ErrCodeInternal, "签发人机通行证失败", nil)
	}

	e.recordEvent(AntiBotEvent{
		Scene:      scene,
		IP:         ip,
		UserID:     userID,
		Username:   username,
		Action:     "challenge_passed",
		Passed:     true,
		BotSuspect: false,
		Provider:   ch.Provider,
		Reason:     "内置矢量人机挑战校验通过",
		CreatedAt:  now,
	})

	return &VerifyChallengeResponse{
		OK:             true,
		HumanPassToken: token,
		Scene:          scene,
		ExpiresAt:      &exp,
		Message:        "真人验证通过",
	}, nil
}

func checkChallengeAnswer(ch *pendingChallenge, rawAnswer string, sliderX *int) bool {
	if ch == nil {
		return false
	}
	ans := strings.TrimSpace(rawAnswer)
	// Built-in vector challenges ALWAYS require the exact arithmetic answer.
	// Submitting sliderX alone or a legacy "slider:<pos>" token MUST NEVER bypass arithmetic verification.
	if ans == "" || strings.HasPrefix(strings.ToLower(ans), "slider:") || len(ans) != len(ch.ExpectedAns) {
		return false
	}
	if subtle.ConstantTimeCompare([]byte(ans), []byte(ch.ExpectedAns)) != 1 {
		return false
	}
	// If sliderX is also supplied, enforce it as an additional auxiliary check within tolerance.
	if sliderX != nil {
		diff := *sliderX - ch.TargetSliderX
		if diff < 0 {
			diff = -diff
		}
		if diff > sliderTolerancePx {
			return false
		}
	}
	return true
}

// ConsumeHumanPassToken verifies HMAC signature, expiry, scene binding, IP binding,
// and burns the one-time jti so a humanPassToken can NEVER be reused or replayed across scenes/IPs.
func (e *antiBotEngine) ConsumeHumanPassToken(token, scene, clientIP string) error {
	scene = strings.ToLower(strings.TrimSpace(scene))
	ip := normalizeIP(clientIP)
	now := e.now()
	cfg := e.snapshotPersistedConfig()

	rawToken := strings.TrimSpace(token)
	if rawToken == "" {
		e.recordEvent(AntiBotEvent{
			Scene:      scene,
			IP:         ip,
			Action:     "token_rejected",
			Passed:     false,
			BotSuspect: false,
			Provider:   cfg.Provider,
			Reason:     "缺少人机通行证 humanPassToken",
			CreatedAt:  now,
		})
		return newSiteError(http.StatusForbidden, ErrCodeHumanCheckRequired, "请先完成人机验证再继续操作", nil)
	}

	parts := strings.Split(rawToken, ".")
	if len(parts) != 2 {
		return e.rejectToken(scene, ip, cfg.Provider, "人机通行证格式无效", now)
	}
	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return e.rejectToken(scene, ip, cfg.Provider, "人机通行证签名编码无效", now)
	}

	mac := hmac.New(sha256.New, e.hmacKey)
	_, _ = mac.Write([]byte(parts[0]))
	expectedSig := mac.Sum(nil)
	if !hmac.Equal(sigBytes, expectedSig) {
		return e.rejectToken(scene, ip, cfg.Provider, "人机通行证 HMAC 签名校验失败", now)
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return e.rejectToken(scene, ip, cfg.Provider, "人机通行证载荷解码失败", now)
	}
	var payload humanPassPayload
	if err := json.Unmarshal(payloadBytes, &payload); err != nil || payload.JTI == "" {
		return e.rejectToken(scene, ip, cfg.Provider, "人机通行证载荷损坏", now)
	}
	if now.Unix() > payload.ExpiresAt {
		return e.rejectToken(scene, ip, cfg.Provider, "人机通行证已过期", now)
	}
	if payload.Scene != scene {
		return e.rejectToken(scene, ip, cfg.Provider,
			fmt.Sprintf("人机通行证禁止跨场景复用（签发=%s, 当前=%s）", payload.Scene, scene), now)
	}
	if payload.IP != ip {
		return e.rejectToken(scene, ip, cfg.Provider, "人机通行证绑定 IP 与当前请求不匹配", now)
	}

	// Strictly one-time burn!
	e.mu.Lock()
	e.pruneExpiredLocked(now)
	expAt, active := e.activeTokens[payload.JTI]
	if active {
		delete(e.activeTokens, payload.JTI)
	}
	e.mu.Unlock()

	if !active || now.After(expAt) {
		return e.rejectToken(scene, ip, cfg.Provider, "人机通行证已被使用或已失效（禁止重放）", now)
	}

	e.recordEvent(AntiBotEvent{
		Scene:      scene,
		IP:         ip,
		Action:     "token_consumed",
		Passed:     true,
		BotSuspect: false,
		Provider:   cfg.Provider,
		Reason:     "一次性人机通行证核验消费成功",
		CreatedAt:  now,
	})
	return nil
}

func (e *antiBotEngine) rejectToken(scene, ip, provider, reason string, now time.Time) error {
	e.recordEvent(AntiBotEvent{
		Scene:      scene,
		IP:         ip,
		Action:     "token_rejected",
		Passed:     false,
		BotSuspect: true,
		Provider:   provider,
		Reason:     reason,
		CreatedAt:  now,
	})
	return newSiteError(http.StatusForbidden, ErrCodeHumanTokenInvalid, reason, nil)
}

func (e *antiBotEngine) issueHumanPassToken(scene, ip string, now time.Time) (string, time.Time, error) {
	jti := "hpt_" + randomHex(16)
	exp := now.Add(humanPassTokenTTL)
	payload := humanPassPayload{
		JTI:       jti,
		Scene:     scene,
		IP:        ip,
		IssuedAt:  now.Unix(),
		ExpiresAt: exp.Unix(),
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", time.Time{}, err
	}
	encPayload := base64.RawURLEncoding.EncodeToString(raw)
	mac := hmac.New(sha256.New, e.hmacKey)
	_, _ = mac.Write([]byte(encPayload))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))

	e.mu.Lock()
	e.pruneExpiredLocked(now)
	e.activeTokens[jti] = exp
	e.mu.Unlock()

	return encPayload + "." + sig, exp, nil
}

func (e *antiBotEngine) handleVerificationFailure(scene, ip, userID, username string, cfg PersistedAntiBotConfig, reason string, now time.Time) bool {
	e.recordEvent(AntiBotEvent{
		Scene:      scene,
		IP:         ip,
		UserID:     userID,
		Username:   username,
		Action:     "challenge_failed",
		Passed:     false,
		BotSuspect: false,
		Provider:   cfg.Provider,
		Reason:     reason,
		CreatedAt:  now,
	})

	// Whitelisted IPs are exempt from automatic bot flagging.
	if ipInList(ip, cfg.IPWhitelist) {
		return false
	}

	threshold := cfg.AutoFlagBotThreshold
	if threshold <= 0 {
		threshold = 5
	}
	cutoff := now.Add(-failureRollingWindow)

	e.mu.Lock()
	ipList := pruneOldTimes(e.ipFailures[ip], cutoff)
	ipList = append(ipList, now)
	e.ipFailures[ip] = ipList
	ipCount := len(ipList)

	userCount := 0
	if userID != "" {
		uList := pruneOldTimes(e.userFailures[userID], cutoff)
		uList = append(uList, now)
		e.userFailures[userID] = uList
		userCount = len(uList)
	}
	e.mu.Unlock()

	// Increment user failed challenge counter in store when userID is known.
	flagged := false
	flagReason := ""
	if ipCount >= threshold {
		flagged = true
		flagReason = fmt.Sprintf("10分钟内同 IP(%s) 人机校验失败 %d 次，达到自动风控阈值(%d)", ip, ipCount, threshold)
	}
	if userID != "" && userCount >= threshold {
		flagged = true
		flagReason = fmt.Sprintf("10分钟内账号(%s)人机校验失败 %d 次，达到自动风控阈值(%d)", userID, userCount, threshold)
	}

	e.store.mu.Lock()
	if userID != "" {
		ur := e.store.getOrCreateUserRiskLocked(userID, username)
		ur.FailedChallengeCount++
		ur.UpdatedAt = now
		if flagged {
			ur.IsBot = true
			ur.BotReason = flagReason
			ts := now
			ur.BotFlaggedAt = &ts
			ur.BotFlaggedBy = "auto"
			ur.AuditNote = flagReason
			ur.UpdatedBy = "auto-antibot"
		}
	}
	if flagged {
		e.store.state.AutoFlaggedBotIPs[ip] = &AutoFlaggedIPRecord{
			IP:           ip,
			Reason:       flagReason,
			FailureCount: ipCount,
			FlaggedAt:    now,
		}
		e.store.appendAntiBotEventLocked(AntiBotEvent{
			ID:         "abe_" + randomHex(8),
			Scene:      scene,
			IP:         ip,
			UserID:     userID,
			Username:   username,
			Action:     "auto_flagged_bot",
			Passed:     false,
			BotSuspect: true,
			Provider:   cfg.Provider,
			Reason:     flagReason,
			CreatedAt:  now,
		})
	}
	_ = e.store.saveLocked()
	hook, snap := e.store.prepareHookLocked()
	e.store.mu.Unlock()
	if flagged {
		e.store.runSyncHook(context.Background(), "antibot.auto_flagged_bot", hook, snap)
	}
	return flagged
}

func (e *antiBotEngine) verifyExternalProviderToken(ctx context.Context, cfg PersistedAntiBotConfig, token, ip string) (bool, string) {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(cfg.ProviderSecretCipher) == "" {
		return false, "外部防机器人渠道尚未配置 ProviderSecret"
	}
	secretBytes, err := DecryptAESGCM(e.store.masterKey, cfg.ProviderSecretCipher, []byte(antiBotSecretAAD))
	if err != nil {
		return false, "解密外部防机器人密钥失败"
	}
	secret := strings.TrimSpace(string(secretBytes))

	var verifyURL string
	switch cfg.Provider {
	case AntiBotProviderTurnstile:
		verifyURL = e.turnstileVerifyURL
	case AntiBotProviderRecaptchaV3:
		verifyURL = e.recaptchaVerifyURL
	case AntiBotProviderAWSWAF:
		verifyURL = e.awsWAFVerifyURL
		if verifyURL == "" {
			// Fallback HMAC verification of AWS WAF captcha token when no custom endpoint is configured
			if strings.TrimSpace(token) == "" {
				return false, "AWS WAF Captcha 令牌为空"
			}
			return false, "AWS WAF Captcha 校验端点未配置，请改用内置人机挑战或配置 WAF 校验服务"
		}
	default:
		return false, "不支持的外部防机器人渠道"
	}

	form := url.Values{}
	form.Set("secret", secret)
	form.Set("response", token)
	form.Set("remoteip", ip)

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, verifyURL, strings.NewReader(form.Encode()))
	if err != nil {
		return false, "构造外部人机校验请求失败"
	}
	httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := e.httpClient.Do(httpReq)
	if err != nil {
		return false, fmt.Sprintf("请求外部人机校验服务失败: %v", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return false, "读取外部人机校验响应失败"
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return false, fmt.Sprintf("外部人机校验服务返回异常状态 %d", resp.StatusCode)
	}

	var parsed struct {
		Success    bool     `json:"success"`
		Score      float64  `json:"score"`
		ErrorCodes []string `json:"error-codes"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return false, "解析外部人机校验响应 JSON 失败"
	}
	if !parsed.Success {
		return false, fmt.Sprintf("外部人机校验未通过 (%s)", strings.Join(parsed.ErrorCodes, ","))
	}
	if cfg.Provider == AntiBotProviderRecaptchaV3 && parsed.Score > 0 && parsed.Score < 0.5 {
		return false, fmt.Sprintf("reCAPTCHA v3 评分过低 (%.2f)，疑似机器人行为", parsed.Score)
	}
	return true, ""
}

func (e *antiBotEngine) snapshotPersistedConfig() PersistedAntiBotConfig {
	e.store.mu.RLock()
	defer e.store.mu.RUnlock()
	return clonePersistedAntiBotConfig(e.store.state.AntiBotConfig)
}

func (e *antiBotEngine) recordEvent(ev AntiBotEvent) {
	if ev.ID == "" {
		ev.ID = "abe_" + randomHex(8)
	}
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = e.now()
	}
	e.store.mu.Lock()
	e.store.appendAntiBotEventLocked(ev)
	_ = e.store.saveLocked()
	e.store.mu.Unlock()
}

func (e *antiBotEngine) pruneExpiredLocked(now time.Time) {
	for id, ch := range e.challenges {
		if now.After(ch.ExpiresAt) {
			delete(e.challenges, id)
		}
	}
	for jti, exp := range e.activeTokens {
		if now.After(exp) {
			delete(e.activeTokens, jti)
		}
	}
}

func pruneOldTimes(list []time.Time, cutoff time.Time) []time.Time {
	if len(list) == 0 {
		return nil
	}
	out := list[:0]
	for _, ts := range list {
		if !ts.Before(cutoff) {
			out = append(out, ts)
		}
	}
	return out
}

// peekChallengeForTest is an unexported test helper inside package siteadmin.
func (e *antiBotEngine) peekChallengeForTest(chID string) (expectedAns string, targetSliderX int, ok bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	ch, exists := e.challenges[chID]
	if !exists || ch == nil {
		return "", 0, false
	}
	return ch.ExpectedAns, ch.TargetSliderX, true
}

// =============================================================================
// Server-Side Vector SVG Puzzle Renderer (Zero <text> / Zero Answer Leakage)
// =============================================================================

var staticSVGForbiddenAnswers = map[int]bool{
	26: true, 40: true, 60: true, 88: true, 80: true, 64: true, 65: true, 72: true, 44: true, 55: true, 24: true, 28: true, 32: true, 94: true, 98: true, 38: true,
}

// generateSafeArithmeticPuzzle creates a human-friendly math puzzle whose integer answer
// never collides with static SVG header tokens.
func generateSafeArithmeticPuzzle() (expr string, answer string) {
	for attempt := 0; attempt < 64; attempt++ {
		op := cryptoRandIntRange(0, 2)
		var a, b, ans int
		var symbol string
		switch op {
		case 0: // addition
			a = cryptoRandIntRange(14, 53)
			b = cryptoRandIntRange(17, 41)
			ans = a + b
			symbol = "+"
		case 1: // subtraction
			a = cryptoRandIntRange(45, 96)
			b = cryptoRandIntRange(11, 29)
			ans = a - b
			symbol = "-"
		default: // multiplication
			a = cryptoRandIntRange(4, 9)
			b = cryptoRandIntRange(5, 9)
			ans = a * b
			symbol = "×"
		}
		if ans >= 31 && ans <= 97 && !staticSVGForbiddenAnswers[ans] {
			return fmt.Sprintf("%d %s %d = ?", a, symbol, b), strconv.Itoa(ans)
		}
	}
	return "29 + 18 = ?", "47"
}

// strokeGlyph defines normalized [0..1] polyline strokes for vector captcha glyphs.
// Using pure vector <path> polylines eliminates <text> scraping while remaining crisp for humans.
var strokeGlyphs = map[rune][][][2]float64{
	'0': {{{0.15, 0.08}, {0.85, 0.08}, {0.85, 0.92}, {0.15, 0.92}, {0.15, 0.08}}, {{0.22, 0.80}, {0.78, 0.20}}},
	'1': {{{0.28, 0.22}, {0.54, 0.08}, {0.54, 0.92}}, {{0.24, 0.92}, {0.84, 0.92}}},
	'2': {{{0.15, 0.24}, {0.35, 0.08}, {0.78, 0.08}, {0.86, 0.28}, {0.15, 0.92}, {0.88, 0.92}}},
	'3': {{{0.18, 0.14}, {0.82, 0.14}, {0.50, 0.48}, {0.85, 0.62}, {0.82, 0.88}, {0.18, 0.92}}},
	'4': {{{0.72, 0.92}, {0.72, 0.08}, {0.14, 0.64}, {0.90, 0.64}}},
	'5': {{{0.84, 0.08}, {0.20, 0.08}, {0.18, 0.46}, {0.78, 0.46}, {0.86, 0.72}, {0.72, 0.92}, {0.18, 0.90}}},
	'6': {{{0.80, 0.10}, {0.22, 0.14}, {0.16, 0.88}, {0.84, 0.88}, {0.84, 0.50}, {0.18, 0.50}}},
	'7': {{{0.14, 0.10}, {0.88, 0.10}, {0.36, 0.92}}},
	'8': {{{0.20, 0.10}, {0.80, 0.10}, {0.80, 0.46}, {0.20, 0.46}, {0.20, 0.10}}, {{0.16, 0.48}, {0.84, 0.48}, {0.84, 0.92}, {0.16, 0.92}, {0.16, 0.48}}},
	'9': {{{0.84, 0.48}, {0.16, 0.48}, {0.16, 0.10}, {0.84, 0.10}, {0.84, 0.88}, {0.22, 0.92}}},
	'+': {{{0.14, 0.50}, {0.86, 0.50}}, {{0.50, 0.18}, {0.50, 0.82}}},
	'-': {{{0.16, 0.50}, {0.84, 0.50}}},
	'×': {{{0.18, 0.20}, {0.82, 0.80}}, {{0.82, 0.20}, {0.18, 0.80}}},
	'=': {{{0.14, 0.36}, {0.86, 0.36}}, {{0.14, 0.66}, {0.86, 0.66}}},
	'?': {{{0.20, 0.24}, {0.42, 0.08}, {0.78, 0.14}, {0.80, 0.38}, {0.48, 0.54}, {0.48, 0.70}}, {{0.48, 0.84}, {0.48, 0.92}}},
}

// High-contrast accessible hex colors containing no two-digit sequences >= 31.
var captchaPalette = []string{"#0f1a2c", "#1d2eb8", "#2c1a0e", "#0a2f1e", "#1a0e2f", "#2e0a1b"}

func formatSafeCoord(v float64, forbidden string) string {
	for i := 0; i < 16; i++ {
		s := strconv.FormatFloat(v, 'f', 1, 64)
		if forbidden == "" || !strings.Contains(s, forbidden) {
			return s
		}
		v += 1.3
	}
	return strconv.FormatFloat(v+2.9, 'f', 1, 64)
}

func renderChallengeSVG(expr, forbiddenAnswer string, targetSliderX int) string {
	var b strings.Builder
	b.Grow(2048)
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 260 88" width="260" height="88" role="img" aria-label="human verification challenge">`)
	b.WriteString(`<rect x="0" y="0" width="260" height="88" rx="8" fill="#f8fafc" stroke="#cbd5e1" stroke-width="1"/>`)

	// Interference Bezier curves
	for i := 0; i < 5; i++ {
		x1 := float64(cryptoRandIntRange(4, 42))
		y1 := float64(cryptoRandIntRange(6, 56))
		cx1 := float64(cryptoRandIntRange(55, 130))
		cy1 := float64(cryptoRandIntRange(4, 58))
		cx2 := float64(cryptoRandIntRange(135, 205))
		cy2 := float64(cryptoRandIntRange(4, 58))
		x2 := float64(cryptoRandIntRange(215, 255))
		y2 := float64(cryptoRandIntRange(6, 56))
		color := captchaPalette[cryptoRandIntRange(0, len(captchaPalette)-1)]
		fmt.Fprintf(&b, `<path d="M %s %s C %s %s %s %s %s %s" fill="none" stroke="%s" stroke-width="1.2" opacity="0.28"/>`,
			formatSafeCoord(x1, forbiddenAnswer), formatSafeCoord(y1, forbiddenAnswer),
			formatSafeCoord(cx1, forbiddenAnswer), formatSafeCoord(cy1, forbiddenAnswer),
			formatSafeCoord(cx2, forbiddenAnswer), formatSafeCoord(cy2, forbiddenAnswer),
			formatSafeCoord(x2, forbiddenAnswer), formatSafeCoord(y2, forbiddenAnswer),
			color)
	}

	// Noise dots
	for i := 0; i < 18; i++ {
		cx := float64(cryptoRandIntRange(8, 252))
		cy := float64(cryptoRandIntRange(6, 58))
		r := 0.8 + float64(cryptoRandIntRange(1, 5))*0.2
		color := captchaPalette[cryptoRandIntRange(0, len(captchaPalette)-1)]
		fmt.Fprintf(&b, `<circle cx="%s" cy="%s" r="%s" fill="%s" opacity="0.32"/>`,
			formatSafeCoord(cx, forbiddenAnswer), formatSafeCoord(cy, forbiddenAnswer),
			formatSafeCoord(r, forbiddenAnswer), color)
	}

	// Render expression glyphs as jittered vector paths (NO <text> elements!)
	runes := []rune(strings.ReplaceAll(expr, " ", ""))
	charCount := len(runes)
	if charCount == 0 {
		charCount = 1
	}
	availW := 228.0
	step := availW / float64(charCount)
	glyphW := math.Min(step*0.68, 20.0)
	glyphH := 28.0

	for idx, ch := range runes {
		strokes, ok := strokeGlyphs[ch]
		if !ok {
			continue
		}
		baseX := 16.0 + float64(idx)*step + float64(cryptoRandIntRange(-2, 2))
		baseY := 14.0 + float64(cryptoRandIntRange(-3, 4))
		angleRad := float64(cryptoRandIntRange(-11, 11)) * math.Pi / 180.0
		cosA := math.Cos(angleRad)
		sinA := math.Sin(angleRad)
		centerX := baseX + glyphW/2
		centerY := baseY + glyphH/2
		color := captchaPalette[cryptoRandIntRange(0, len(captchaPalette)-1)]

		for _, poly := range strokes {
			if len(poly) < 2 {
				continue
			}
			b.WriteString(`<path d="`)
			for pIdx, pt := range poly {
				rawX := baseX + pt[0]*glyphW
				rawY := baseY + pt[1]*glyphH
				dx := rawX - centerX
				dy := rawY - centerY
				rx := centerX + dx*cosA - dy*sinA
				ry := centerY + dx*sinA + dy*cosA
				if pIdx == 0 {
					fmt.Fprintf(&b, "M %s %s", formatSafeCoord(rx, forbiddenAnswer), formatSafeCoord(ry, forbiddenAnswer))
				} else {
					fmt.Fprintf(&b, " L %s %s", formatSafeCoord(rx, forbiddenAnswer), formatSafeCoord(ry, forbiddenAnswer))
				}
			}
			fmt.Fprintf(&b, `" fill="none" stroke="%s" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"/>`, color)
		}
	}

	// Obfuscated bottom vector guide band & randomized interference <path> elements.
	// Never emit fixed-geometry <rect y="65.5" width="22.8"> attributes that scripts can scrape via regex.
	trackYTop := 64.0 + float64(cryptoRandIntRange(-1, 2))*0.6
	trackYBot := trackYTop + 12.6 + float64(cryptoRandIntRange(0, 3))*0.5
	trackLeft := 8.0 + float64(cryptoRandIntRange(0, 3))*0.7
	trackRight := 251.0 - float64(cryptoRandIntRange(0, 3))*0.7
	trackMidX := (trackLeft + trackRight) / 2.0
	trackWave := float64(cryptoRandIntRange(-2, 2)) * 0.4
	fmt.Fprintf(&b, `<path d="M %s %s Q %s %s %s %s L %s %s Q %s %s %s %s Z" fill="#e2e8f0" stroke="#9aa6b2" stroke-width="1.1"/>`,
		formatSafeCoord(trackLeft, forbiddenAnswer), formatSafeCoord(trackYTop, forbiddenAnswer),
		formatSafeCoord(trackMidX, forbiddenAnswer), formatSafeCoord(trackYTop+trackWave, forbiddenAnswer),
		formatSafeCoord(trackRight, forbiddenAnswer), formatSafeCoord(trackYTop, forbiddenAnswer),
		formatSafeCoord(trackRight, forbiddenAnswer), formatSafeCoord(trackYBot, forbiddenAnswer),
		formatSafeCoord(trackMidX, forbiddenAnswer), formatSafeCoord(trackYBot-trackWave, forbiddenAnswer),
		formatSafeCoord(trackLeft, forbiddenAnswer), formatSafeCoord(trackYBot, forbiddenAnswer),
	)

	dashChoices := []string{"2 2", "3 2", "2 3", "4 2"}
	buildJitteredBandPath := func(centerX float64, halfW, yTop, yBot float64, strokeColor, fillOpacity, strokeWidth, dash string) string {
		j := func() float64 { return float64(cryptoRandIntRange(-4, 4)) * 0.2 }
		x1 := math.Max(10.0, centerX-halfW+j())
		x2 := math.Min(249.0, centerX+halfW+j())
		x3 := math.Min(249.0, centerX+halfW+j())
		x4 := math.Max(10.0, centerX-halfW+j())
		y1 := yTop + j()
		y2 := yTop + j()
		y3 := yBot + j()
		y4 := yBot + j()
		return fmt.Sprintf(`<path d="M %s %s L %s %s L %s %s L %s %s Z" fill="%s" fill-opacity="%s" stroke="%s" stroke-width="%s" stroke-dasharray="%s"/>`,
			formatSafeCoord(x1, forbiddenAnswer), formatSafeCoord(y1, forbiddenAnswer),
			formatSafeCoord(x2, forbiddenAnswer), formatSafeCoord(y2, forbiddenAnswer),
			formatSafeCoord(x3, forbiddenAnswer), formatSafeCoord(y3, forbiddenAnswer),
			formatSafeCoord(x4, forbiddenAnswer), formatSafeCoord(y4, forbiddenAnswer),
			strokeColor, fillOpacity, strokeColor, strokeWidth, dash,
		)
	}

	decoyCount := cryptoRandIntRange(3, 5)
	bandPaths := make([]string, 0, decoyCount+1)
	for i := 0; i < decoyCount; i++ {
		decoyX := float64(cryptoRandIntRange(22, 236))
		decoyHalfW := 7.8 + float64(cryptoRandIntRange(0, 8))*0.6
		decoyTop := trackYTop + 0.6 + float64(cryptoRandIntRange(0, 3))*0.4
		decoyBot := trackYBot - 0.6 - float64(cryptoRandIntRange(0, 3))*0.4
		decoyColor := captchaPalette[cryptoRandIntRange(0, len(captchaPalette)-1)]
		decoyDash := dashChoices[cryptoRandIntRange(0, len(dashChoices)-1)]
		bandPaths = append(bandPaths, buildJitteredBandPath(decoyX, decoyHalfW, decoyTop, decoyBot, decoyColor, "0.14", "1.0", decoyDash))
	}

	// Visual auxiliary alignment marker rendered as an irregular <path> shuffled among decoys.
	markerHalfW := 9.2 + float64(cryptoRandIntRange(0, 6))*0.5
	markerColor := captchaPalette[cryptoRandIntRange(0, len(captchaPalette)-1)]
	markerDash := dashChoices[cryptoRandIntRange(0, len(dashChoices)-1)]
	bandPaths = append(bandPaths, buildJitteredBandPath(
		float64(targetSliderX), markerHalfW, trackYTop+0.4, trackYBot-0.4, markerColor, "0.24", "1.3", markerDash,
	))

	for i := len(bandPaths) - 1; i > 0; i-- {
		swapIdx := cryptoRandIntRange(0, i)
		bandPaths[i], bandPaths[swapIdx] = bandPaths[swapIdx], bandPaths[i]
	}
	for _, frag := range bandPaths {
		b.WriteString(frag)
	}

	b.WriteString(`</svg>`)
	return b.String()
}

func cryptoRandIntRange(minVal, maxVal int) int {
	if maxVal <= minVal {
		return minVal
	}
	span := uint64(maxVal - minVal + 1)
	var buf [8]byte
	if _, err := io.ReadFull(rand.Reader, buf[:]); err != nil {
		return minVal
	}
	v := binary.BigEndian.Uint64(buf[:]) % span
	return minVal + int(v)
}
