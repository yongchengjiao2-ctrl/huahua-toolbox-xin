package licensing

import (
	"bytes"
	"context"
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
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	HeaderMachineID   = "X-Huahua-Machine-Id"
	HeaderLicenseCode = "X-Huahua-License-Code"
	HeaderAppID       = "X-Huahua-App-Id"
	HeaderTimestamp   = "X-Huahua-Timestamp"
	HeaderNonce       = "X-Huahua-Nonce"
	HeaderSignature   = "X-Huahua-Signature"

	maxClockSkewSeconds = 300
	defaultRemoteTimout = 5000
)

type persistedAccountServerConfig struct {
	Mode                         string `json:"mode"`
	ServerURL                    string `json:"serverUrl"`
	AppID                        string `json:"appId"`
	AppSecretCipher              string `json:"appSecretCipher,omitempty"`
	LegacyPlainAppSecret         string `json:"appSecret,omitempty"` // Read-only migration support if operator hand-wrote config
	AcceptIncomingSignedRequests bool   `json:"acceptIncomingSignedRequests"`
	TimeoutMs                    int    `json:"timeoutMs"`
	UpdatedAt                    string `json:"updatedAt"`
}

type runtimeAccountServerConfig struct {
	Mode                         string
	ServerURL                    string
	AppID                        string
	AppSecret                    string
	AcceptIncomingSignedRequests bool
	TimeoutMs                    int
	EnvConfigured                bool
	UpdatedAt                    string
}

type RemoteAdapter struct {
	mu             sync.Mutex
	configPath     string
	fallbackPath   string
	masterKey      []byte
	httpClient     *http.Client
	now            func() time.Time
	cfg            runtimeAccountServerConfig
	seenNonces     map[string]int64
	seenRespNonces map[string]int64
	lastSyncOK     bool
	lastSyncAt     string
	lastSyncError  string
}

func newRemoteAdapter(dataDir, workspaceConfigDir string, httpClient *http.Client, nowFn func() time.Time) (*RemoteAdapter, error) {
	masterKey, err := loadOrCreateLicenseMasterKey(dataDir)
	if err != nil {
		return nil, err
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 8 * time.Second}
	}
	if nowFn == nil {
		nowFn = time.Now
	}
	cfgPath := filepath.Join(dataDir, "config", "account-server.json")
	fbPath := ""
	if strings.TrimSpace(workspaceConfigDir) != "" {
		fbPath = filepath.Join(workspaceConfigDir, "account-server.json")
	}

	ra := &RemoteAdapter{
		configPath:     cfgPath,
		fallbackPath:   fbPath,
		masterKey:      masterKey,
		httpClient:     httpClient,
		now:            nowFn,
		seenNonces:     make(map[string]int64),
		seenRespNonces: make(map[string]int64),
		cfg: runtimeAccountServerConfig{
			Mode:                         AdapterModeBuiltin,
			AcceptIncomingSignedRequests: true,
			TimeoutMs:                    defaultRemoteTimout,
		},
	}
	ra.loadConfig()
	return ra, nil
}

func (ra *RemoteAdapter) loadConfig() {
	ra.mu.Lock()
	defer ra.mu.Unlock()

	raw, err := os.ReadFile(ra.configPath)
	if err != nil && ra.fallbackPath != "" {
		raw, err = os.ReadFile(ra.fallbackPath)
	}
	if err == nil && len(raw) > 0 {
		var p persistedAccountServerConfig
		if json.Unmarshal(raw, &p) == nil {
			ra.cfg.Mode = normalizeAdapterMode(p.Mode)
			ra.cfg.ServerURL = strings.TrimRight(strings.TrimSpace(p.ServerURL), "/")
			ra.cfg.AppID = strings.TrimSpace(p.AppID)
			ra.cfg.AcceptIncomingSignedRequests = p.AcceptIncomingSignedRequests
			if p.TimeoutMs >= 500 && p.TimeoutMs <= 30000 {
				ra.cfg.TimeoutMs = p.TimeoutMs
			}
			ra.cfg.UpdatedAt = p.UpdatedAt
			if p.AppSecretCipher != "" {
				if dec, decErr := decryptSecretAESGCM(ra.masterKey, p.AppSecretCipher); decErr == nil {
					ra.cfg.AppSecret = string(dec)
				}
			} else if strings.TrimSpace(p.LegacyPlainAppSecret) != "" {
				ra.cfg.AppSecret = strings.TrimSpace(p.LegacyPlainAppSecret)
			}
		}
	}

	// Environment variables take precedence if set
	envURL := strings.TrimRight(strings.TrimSpace(os.Getenv("HUAHUA_AUTH_SERVER_URL")), "/")
	envAppID := strings.TrimSpace(os.Getenv("HUAHUA_AUTH_APP_ID"))
	envSecret := strings.TrimSpace(os.Getenv("HUAHUA_AUTH_APP_SECRET"))
	envMode := strings.TrimSpace(os.Getenv("HUAHUA_AUTH_MODE"))

	if envURL != "" || envAppID != "" || envSecret != "" || envMode != "" {
		ra.cfg.EnvConfigured = true
		if envURL != "" {
			ra.cfg.ServerURL = envURL
		}
		if envAppID != "" {
			ra.cfg.AppID = envAppID
		}
		if envSecret != "" {
			ra.cfg.AppSecret = envSecret
		}
		if envMode != "" {
			ra.cfg.Mode = normalizeAdapterMode(envMode)
		} else if envURL != "" && ra.cfg.Mode == AdapterModeBuiltin {
			ra.cfg.Mode = AdapterModeRemote
		}
	}
}

func normalizeAdapterMode(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case AdapterModeRemote:
		return AdapterModeRemote
	case AdapterModeHybrid, "hybrid":
		return AdapterModeHybrid
	default:
		return AdapterModeBuiltin
	}
}

func (ra *RemoteAdapter) Mode() string {
	ra.mu.Lock()
	defer ra.mu.Unlock()
	return ra.cfg.Mode
}

func (ra *RemoteAdapter) PublicView() AccountServerPublicView {
	ra.mu.Lock()
	defer ra.mu.Unlock()
	hasSec := ra.cfg.AppSecret != ""
	masked := ""
	if hasSec {
		masked = "******"
	}
	return AccountServerPublicView{
		Mode:                         ra.cfg.Mode,
		ServerURL:                    ra.cfg.ServerURL,
		AppID:                        ra.cfg.AppID,
		HasAppSecret:                 hasSec,
		AppSecretMasked:              masked,
		AcceptIncomingSignedRequests: ra.cfg.AcceptIncomingSignedRequests,
		TimeoutMs:                    ra.cfg.TimeoutMs,
		EnvConfigured:                ra.cfg.EnvConfigured,
		LastSyncOK:                   ra.lastSyncOK,
		LastSyncAt:                   ra.lastSyncAt,
		LastSyncError:                ra.lastSyncError,
		UpdatedAt:                    ra.cfg.UpdatedAt,
	}
}

func (ra *RemoteAdapter) SaveConfig(in SaveAccountServerConfigInput) (AccountServerPublicView, error) {
	mode := normalizeAdapterMode(in.Mode)
	srvURL := strings.TrimRight(strings.TrimSpace(in.ServerURL), "/")
	appID := strings.TrimSpace(in.AppID)
	rawSecret := strings.TrimSpace(in.AppSecret)

	ra.mu.Lock()
	secret := ra.cfg.AppSecret
	if rawSecret != "" && rawSecret != "******" && !strings.Contains(rawSecret, "****") {
		secret = rawSecret
	}
	acceptIn := ra.cfg.AcceptIncomingSignedRequests
	if in.AcceptIncomingSignedRequests != nil {
		acceptIn = *in.AcceptIncomingSignedRequests
	}
	timeoutMs := in.TimeoutMs
	if timeoutMs <= 0 {
		timeoutMs = ra.cfg.TimeoutMs
	}
	if timeoutMs < 500 {
		timeoutMs = 500
	}
	if timeoutMs > 30000 {
		timeoutMs = 30000
	}

	if mode != AdapterModeBuiltin {
		if srvURL == "" {
			ra.mu.Unlock()
			return AccountServerPublicView{}, errors.New("启用远程或混合容灾模式时，必须填写外部账号管理服务器 URL")
		}
		u, err := url.Parse(srvURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			ra.mu.Unlock()
			return AccountServerPublicView{}, errors.New("外部账号管理服务器 URL 格式无效（需以 http:// 或 https:// 开头）")
		}
		if appID == "" || secret == "" {
			ra.mu.Unlock()
			return AccountServerPublicView{}, errors.New("必须同时配置 App ID 与 App Secret 以启用双向 HMAC-SHA256 防篡改签名")
		}
	}

	var cipherStr string
	if secret != "" {
		var err error
		cipherStr, err = encryptSecretAESGCM(ra.masterKey, []byte(secret))
		if err != nil {
			ra.mu.Unlock()
			return AccountServerPublicView{}, fmt.Errorf("加密保存 App Secret 失败: %w", err)
		}
	}
	nowISO := ra.now().UTC().Format(time.RFC3339)
	persisted := persistedAccountServerConfig{
		Mode:                         mode,
		ServerURL:                    srvURL,
		AppID:                        appID,
		AppSecretCipher:              cipherStr,
		AcceptIncomingSignedRequests: acceptIn,
		TimeoutMs:                    timeoutMs,
		UpdatedAt:                    nowISO,
	}
	rawBytes, err := json.MarshalIndent(persisted, "", "  ")
	if err != nil {
		ra.mu.Unlock()
		return AccountServerPublicView{}, err
	}
	if err := os.MkdirAll(filepath.Dir(ra.configPath), 0o755); err != nil {
		ra.mu.Unlock()
		return AccountServerPublicView{}, err
	}
	tmp := ra.configPath + ".tmp"
	if err := os.WriteFile(tmp, rawBytes, 0o600); err != nil {
		ra.mu.Unlock()
		return AccountServerPublicView{}, err
	}
	if err := os.Rename(tmp, ra.configPath); err != nil {
		ra.mu.Unlock()
		return AccountServerPublicView{}, err
	}

	ra.cfg.Mode = mode
	ra.cfg.ServerURL = srvURL
	ra.cfg.AppID = appID
	ra.cfg.AppSecret = secret
	ra.cfg.AcceptIncomingSignedRequests = acceptIn
	ra.cfg.TimeoutMs = timeoutMs
	ra.cfg.UpdatedAt = nowISO
	ra.mu.Unlock()

	return ra.PublicView(), nil
}

// CanonicalRequestPath builds the exact URI path (+ query if present) used in HMAC-SHA256 signing.
func CanonicalRequestPath(u *url.URL) string {
	if u == nil {
		return "/"
	}
	p := u.EscapedPath()
	if p == "" {
		p = "/"
	}
	if u.RawQuery != "" {
		return p + "?" + u.RawQuery
	}
	return p
}

// SignRequestHMAC computes:
// HMAC-SHA256(appSecret, method + "\n" + path + "\n" + timestamp + "\n" + nonce + "\n" + bodySha256)
func SignRequestHMAC(appSecret, method, path, timestamp, nonce string, body []byte) string {
	bodySum := sha256.Sum256(body)
	bodyHex := hex.EncodeToString(bodySum[:])
	canonical := strings.ToUpper(strings.TrimSpace(method)) + "\n" +
		path + "\n" +
		strings.TrimSpace(timestamp) + "\n" +
		strings.TrimSpace(nonce) + "\n" +
		bodyHex
	mac := hmac.New(sha256.New, []byte(appSecret))
	_, _ = mac.Write([]byte(canonical))
	return hex.EncodeToString(mac.Sum(nil))
}

// SignResponseHMAC computes request-bound response signature:
// HMAC-SHA256(appSecret, statusCode + "\n" + canonicalPath + "\n" + reqNonce + "\n" + respTimestamp + "\n" + respNonce + "\n" + respBodySha256)
func SignResponseHMAC(appSecret string, statusCode int, path, reqNonce, respTimestamp, respNonce string, body []byte) string {
	bodySum := sha256.Sum256(body)
	bodyHex := hex.EncodeToString(bodySum[:])
	canonical := strconv.Itoa(statusCode) + "\n" +
		path + "\n" +
		strings.TrimSpace(reqNonce) + "\n" +
		strings.TrimSpace(respTimestamp) + "\n" +
		strings.TrimSpace(respNonce) + "\n" +
		bodyHex
	mac := hmac.New(sha256.New, []byte(appSecret))
	_, _ = mac.Write([]byte(canonical))
	return hex.EncodeToString(mac.Sum(nil))
}

// RandomNonceHex generates a cryptographically random 32-char hex nonce.
func RandomNonceHex() string {
	return randomHex16()
}

// VerifyInboundSignedRequest verifies an incoming App-to-Server request carrying X-Huahua-App-Id & X-Huahua-Signature.
func (ra *RemoteAdapter) VerifyInboundSignedRequest(r *http.Request, body []byte) (appID string, appSecret string, err error) {
	inAppID := strings.TrimSpace(r.Header.Get(HeaderAppID))
	inTS := strings.TrimSpace(r.Header.Get(HeaderTimestamp))
	inNonce := strings.TrimSpace(r.Header.Get(HeaderNonce))
	inSig := strings.ToLower(strings.TrimSpace(r.Header.Get(HeaderSignature)))

	if inAppID == "" || inTS == "" || inNonce == "" || inSig == "" {
		return "", "", newLicenseError(http.StatusForbidden, ErrCodeSignatureInvalid, "缺少外部服务 HMAC 签名头 (App-Id/Timestamp/Nonce/Signature)", nil)
	}

	ra.mu.Lock()
	cfg := ra.cfg
	ra.mu.Unlock()

	if !cfg.AcceptIncomingSignedRequests || cfg.AppID == "" || cfg.AppSecret == "" {
		return "", "", newLicenseError(http.StatusForbidden, ErrCodeSignatureInvalid, "当前节点未配置 App ID / App Secret 接收签名调用", nil)
	}
	if subtle.ConstantTimeCompare([]byte(inAppID), []byte(cfg.AppID)) != 1 {
		return "", "", newLicenseError(http.StatusForbidden, ErrCodeSignatureInvalid, "App ID 不匹配", nil)
	}

	tsSec, parseErr := strconv.ParseInt(inTS, 10, 64)
	if parseErr != nil {
		return "", "", newLicenseError(http.StatusForbidden, ErrCodeSignatureInvalid, "签名时间戳格式无效", nil)
	}
	nowSec := ra.now().Unix()
	diff := nowSec - tsSec
	if diff < 0 {
		diff = -diff
	}
	if diff > maxClockSkewSeconds {
		return "", "", newLicenseError(http.StatusForbidden, ErrCodeSignatureInvalid, "请求时间戳超出允许窗口 (±300s)", nil)
	}

	path := CanonicalRequestPath(r.URL)
	expectedSig := SignRequestHMAC(cfg.AppSecret, r.Method, path, inTS, inNonce, body)
	if subtle.ConstantTimeCompare([]byte(inSig), []byte(expectedSig)) != 1 {
		return "", "", newLicenseError(http.StatusForbidden, ErrCodeSignatureInvalid, "请求 HMAC-SHA256 签名验证失败", nil)
	}

	// Nonce anti-replay check within window
	ra.mu.Lock()
	cutoff := nowSec - maxClockSkewSeconds - 30
	if len(ra.seenNonces) > 2048 {
		for k, exp := range ra.seenNonces {
			if exp < cutoff {
				delete(ra.seenNonces, k)
			}
		}
	}
	nonceKey := inAppID + ":" + inNonce
	if seenAt, exists := ra.seenNonces[nonceKey]; exists && seenAt >= cutoff {
		ra.mu.Unlock()
		return "", "", newLicenseError(http.StatusForbidden, ErrCodeSignatureInvalid, "检测到重放 Nonce，请求已拦截", nil)
	}
	ra.seenNonces[nonceKey] = tsSec
	ra.mu.Unlock()

	return cfg.AppID, cfg.AppSecret, nil
}

type networkTransportError struct {
	err error
}

func (e *networkTransportError) Error() string { return e.err.Error() }
func (e *networkTransportError) Unwrap() error { return e.err }

func isNetworkTransportErr(err error) bool {
	var netErr *networkTransportError
	return errors.As(err, &netErr)
}

func (ra *RemoteAdapter) doSignedJSON(ctx context.Context, override *SaveAccountServerConfigInput, method, endpointPath string, reqPayload any, extraHeaders map[string]string) (int, []byte, error) {
	ra.mu.Lock()
	srvURL := ra.cfg.ServerURL
	appID := ra.cfg.AppID
	appSecret := ra.cfg.AppSecret
	timeoutMs := ra.cfg.TimeoutMs
	ra.mu.Unlock()

	if override != nil {
		if strings.TrimSpace(override.ServerURL) != "" {
			srvURL = strings.TrimRight(strings.TrimSpace(override.ServerURL), "/")
		}
		if strings.TrimSpace(override.AppID) != "" {
			appID = strings.TrimSpace(override.AppID)
		}
		rawSec := strings.TrimSpace(override.AppSecret)
		if rawSec != "" && rawSec != "******" && !strings.Contains(rawSec, "****") {
			appSecret = rawSec
		}
		if override.TimeoutMs >= 500 {
			timeoutMs = override.TimeoutMs
		}
	}

	if srvURL == "" || appID == "" || appSecret == "" {
		return 0, nil, newLicenseError(http.StatusBadRequest, ErrCodeSignatureInvalid, "外部账号管理服务器 URL、App ID 或 App Secret 未配置完整", nil)
	}

	var bodyBytes []byte
	if reqPayload != nil {
		var err error
		bodyBytes, err = json.Marshal(reqPayload)
		if err != nil {
			return 0, nil, err
		}
	}

	fullURL := srvURL + endpointPath
	parsedURL, err := url.Parse(fullURL)
	if err != nil {
		return 0, nil, fmt.Errorf("无效的目标地址: %w", err)
	}
	canonPath := CanonicalRequestPath(parsedURL)
	ts := strconv.FormatInt(ra.now().Unix(), 10)
	nonce := randomHex16()
	sig := SignRequestHMAC(appSecret, method, canonPath, ts, nonce, bodyBytes)

	if timeoutMs <= 0 {
		timeoutMs = defaultRemoteTimout
	}
	reqCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMs)*time.Millisecond)
	defer cancel()

	var bodyReader io.Reader
	if len(bodyBytes) > 0 {
		bodyReader = bytes.NewReader(bodyBytes)
	}
	req, err := http.NewRequestWithContext(reqCtx, method, fullURL, bodyReader)
	if err != nil {
		return 0, nil, err
	}
	if len(bodyBytes) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set(HeaderAppID, appID)
	req.Header.Set(HeaderTimestamp, ts)
	req.Header.Set(HeaderNonce, nonce)
	req.Header.Set(HeaderSignature, sig)
	for k, v := range extraHeaders {
		if strings.TrimSpace(v) != "" {
			req.Header.Set(k, v)
		}
	}

	resp, err := ra.httpClient.Do(req)
	if err != nil {
		ra.recordSyncResult(false, err.Error())
		return 0, nil, &networkTransportError{err: fmt.Errorf("连接外部账号管理服务器失败: %w", err)}
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		ra.recordSyncResult(false, err.Error())
		return 0, nil, &networkTransportError{err: fmt.Errorf("读取外部服务器响应失败: %w", err)}
	}

	// STRICT BIDIRECTIONAL VERIFICATION: never trust an unsigned or forged response!
	respTS := strings.TrimSpace(resp.Header.Get(HeaderTimestamp))
	respNonce := strings.TrimSpace(resp.Header.Get(HeaderNonce))
	respSig := strings.ToLower(strings.TrimSpace(resp.Header.Get(HeaderSignature)))
	if respTS == "" || respNonce == "" || respSig == "" {
		sigErr := newLicenseError(http.StatusForbidden, ErrCodeSignatureInvalid, "外部账号管理服务器未返回有效签名头，已拦截未验签响应", nil)
		ra.recordSyncResult(false, sigErr.Message)
		return resp.StatusCode, nil, sigErr
	}
	respTSSec, parseErr := strconv.ParseInt(respTS, 10, 64)
	if parseErr != nil {
		sigErr := newLicenseError(http.StatusForbidden, ErrCodeSignatureInvalid, "外部账号管理服务器响应时间戳无效", nil)
		ra.recordSyncResult(false, sigErr.Message)
		return resp.StatusCode, nil, sigErr
	}
	nowSec := ra.now().Unix()
	skew := nowSec - respTSSec
	if skew < 0 {
		skew = -skew
	}
	if skew > maxClockSkewSeconds {
		sigErr := newLicenseError(http.StatusForbidden, ErrCodeSignatureInvalid, "外部账号管理服务器响应时间戳过期", nil)
		ra.recordSyncResult(false, sigErr.Message)
		return resp.StatusCode, nil, sigErr
	}

	expectedRespSig := SignResponseHMAC(appSecret, resp.StatusCode, canonPath, nonce, respTS, respNonce, respBody)
	if subtle.ConstantTimeCompare([]byte(respSig), []byte(expectedRespSig)) != 1 {
		sigErr := newLicenseError(http.StatusForbidden, ErrCodeSignatureInvalid, "外部账号管理服务器响应 HMAC-SHA256 签名不匹配（或请求 Nonce 绑定不一致），疑似响应被重放或篡改", nil)
		ra.recordSyncResult(false, sigErr.Message)
		return resp.StatusCode, nil, sigErr
	}

	// Response Nonce anti-replay check
	ra.mu.Lock()
	cutoff := nowSec - maxClockSkewSeconds - 30
	if len(ra.seenRespNonces) > 2048 {
		for k, exp := range ra.seenRespNonces {
			if exp < cutoff {
				delete(ra.seenRespNonces, k)
			}
		}
	}
	respNonceKey := appID + ":" + respNonce
	if seenAt, exists := ra.seenRespNonces[respNonceKey]; exists && seenAt >= cutoff {
		ra.mu.Unlock()
		sigErr := newLicenseError(http.StatusForbidden, ErrCodeSignatureInvalid, "检测到外部账号管理服务器重放响应 Nonce，已拦截", nil)
		ra.recordSyncResult(false, sigErr.Message)
		return resp.StatusCode, nil, sigErr
	}
	ra.seenRespNonces[respNonceKey] = respTSSec
	ra.mu.Unlock()

	ra.recordSyncResult(true, "")

	if resp.StatusCode >= 400 {
		return resp.StatusCode, respBody, parseRemoteBusinessError(resp.StatusCode, respBody)
	}
	return resp.StatusCode, respBody, nil
}

func (ra *RemoteAdapter) recordSyncResult(ok bool, errMsg string) {
	ra.mu.Lock()
	defer ra.mu.Unlock()
	ra.lastSyncOK = ok
	ra.lastSyncAt = ra.now().UTC().Format(time.RFC3339)
	ra.lastSyncError = errMsg
}

func parseRemoteBusinessError(statusCode int, rawBody []byte) error {
	var parsed struct {
		Error         string `json:"error"`
		Message       string `json:"message"`
		ErrorCode     string `json:"errorCode"`
		Code          string `json:"code"`
		MachineID     string `json:"machineId"`
		FreeTotal     int    `json:"freeTotal"`
		FreeUsed      int    `json:"freeUsed"`
		FreeRemaining int    `json:"freeRemaining"`
	}
	_ = json.Unmarshal(rawBody, &parsed)
	msg := strings.TrimSpace(parsed.Error)
	if msg == "" {
		msg = strings.TrimSpace(parsed.Message)
	}
	if msg == "" {
		msg = fmt.Sprintf("外部账号管理服务器拒绝请求 (HTTP %d)", statusCode)
	}
	errCode := strings.TrimSpace(parsed.ErrorCode)
	if errCode == "" {
		errCode = strings.TrimSpace(parsed.Code)
	}
	return &LicenseError{
		HTTPStatus:    statusCode,
		ErrorCode:     errCode,
		Message:       msg,
		MachineID:     parsed.MachineID,
		FreeTotal:     parsed.FreeTotal,
		FreeUsed:      parsed.FreeUsed,
		FreeRemaining: parsed.FreeRemaining,
	}
}

func (ra *RemoteAdapter) RemoteHandshake(ctx context.Context, in HandshakeInput) (*HandshakeResult, error) {
	_, raw, err := ra.doSignedJSON(ctx, nil, http.MethodPost, "/api/v1/license/handshake", in, map[string]string{
		HeaderMachineID: in.MachineID,
	})
	if err != nil {
		return nil, err
	}
	var out HandshakeResult
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("解析远程 handshake 响应失败: %w", err)
	}
	return &out, nil
}

func (ra *RemoteAdapter) RemoteExternalLogin(ctx context.Context, in ExternalLoginInput) (*ExternalLoginResult, error) {
	_, raw, err := ra.doSignedJSON(ctx, nil, http.MethodPost, "/api/v1/auth/external-login", in, map[string]string{
		HeaderMachineID: in.MachineID,
	})
	if err != nil {
		return nil, err
	}
	var wrap struct {
		OK            bool          `json:"ok"`
		Token         string        `json:"token"`
		MachineID     string        `json:"machineId"`
		UserID        string        `json:"userId"`
		Username      string        `json:"username"`
		DisplayName   string        `json:"displayName"`
		Role          string        `json:"role"`
		LicenseStatus *StatusResult `json:"licenseStatus,omitempty"`
		User          *struct {
			ID          string `json:"id"`
			Username    string `json:"username"`
			DisplayName string `json:"displayName"`
			Role        string `json:"role"`
		} `json:"user,omitempty"`
	}
	if err := json.Unmarshal(raw, &wrap); err != nil {
		return nil, fmt.Errorf("解析远程登录响应失败: %w", err)
	}
	res := &ExternalLoginResult{
		OK:            true,
		UserID:        wrap.UserID,
		Username:      wrap.Username,
		DisplayName:   wrap.DisplayName,
		Role:          wrap.Role,
		Token:         wrap.Token,
		MachineID:     defaultNonEmpty(wrap.MachineID, in.MachineID),
		LicenseStatus: wrap.LicenseStatus,
	}
	if wrap.User != nil {
		if res.UserID == "" {
			res.UserID = wrap.User.ID
		}
		if res.Username == "" {
			res.Username = wrap.User.Username
		}
		if res.DisplayName == "" {
			res.DisplayName = wrap.User.DisplayName
		}
		if res.Role == "" {
			res.Role = wrap.User.Role
		}
	}
	return res, nil
}

func (ra *RemoteAdapter) RemoteActivate(ctx context.Context, in ActivateInput) (*ActivateResult, error) {
	_, raw, err := ra.doSignedJSON(ctx, nil, http.MethodPost, "/api/v1/license/activate", in, map[string]string{
		HeaderMachineID: in.MachineID,
	})
	if err != nil {
		return nil, err
	}
	var out ActivateResult
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("解析远程 activate 响应失败: %w", err)
	}
	return &out, nil
}

func (ra *RemoteAdapter) RemoteConsume(ctx context.Context, in ConsumeInput) (*ConsumeResult, error) {
	_, raw, err := ra.doSignedJSON(ctx, nil, http.MethodPost, "/api/v1/license/consume", in, map[string]string{
		HeaderMachineID:   in.MachineID,
		HeaderLicenseCode: in.LicenseCode,
	})
	if err != nil {
		return nil, err
	}
	var out ConsumeResult
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("解析远程 consume 响应失败: %w", err)
	}
	return &out, nil
}

func (ra *RemoteAdapter) RemoteStatus(ctx context.Context, machineID, userID string) (*StatusResult, error) {
	q := url.Values{}
	if machineID != "" {
		q.Set("machineId", machineID)
	}
	if userID != "" {
		q.Set("userId", userID)
	}
	ep := "/api/v1/license/status"
	if enc := q.Encode(); enc != "" {
		ep += "?" + enc
	}
	_, raw, err := ra.doSignedJSON(ctx, nil, http.MethodGet, ep, nil, map[string]string{
		HeaderMachineID: machineID,
	})
	if err != nil {
		return nil, err
	}
	var out StatusResult
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("解析远程 status 响应失败: %w", err)
	}
	return &out, nil
}

func (ra *RemoteAdapter) TestConnection(ctx context.Context, draft *SaveAccountServerConfigInput, hostIdentity HardwareIdentity) (map[string]any, error) {
	start := time.Now()
	in := HandshakeInput{
		MachineID:       hostIdentity.MachineID,
		FingerprintHash: hostIdentity.FingerprintHash,
		AppVersion:      "6.0.0",
		OSInfo:          hostIdentity.OSInfo,
		DeviceLabel:     hostIdentity.DeviceLabel,
		UserID:          "admin-connectivity-probe",
	}
	_, raw, err := ra.doSignedJSON(ctx, draft, http.MethodPost, "/api/v1/license/handshake", in, map[string]string{
		HeaderMachineID: hostIdentity.MachineID,
	})
	latencyMs := time.Since(start).Milliseconds()
	if err != nil {
		return nil, err
	}
	var hs HandshakeResult
	_ = json.Unmarshal(raw, &hs)
	return map[string]any{
		"ok":                true,
		"signatureVerified": true,
		"latencyMs":         latencyMs,
		"handshake":         hs,
	}, nil
}

func loadOrCreateLicenseMasterKey(dataDir string) ([]byte, error) {
	if envVal := strings.TrimSpace(os.Getenv("HUAHUA_MASTER_KEY")); envVal != "" {
		if decoded, err := hex.DecodeString(envVal); err == nil && len(decoded) == 32 {
			return decoded, nil
		}
		if decoded, err := base64.StdEncoding.DecodeString(envVal); err == nil && len(decoded) == 32 {
			return decoded, nil
		}
		if len([]byte(envVal)) == 32 {
			return []byte(envVal), nil
		}
		sum := sha256.Sum256([]byte(envVal))
		return sum[:], nil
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
		return nil, err
	}
	tmp := keyFile + ".tmp"
	if err := os.WriteFile(tmp, []byte(hex.EncodeToString(key)), 0o600); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, keyFile); err != nil {
		return nil, err
	}
	return key, nil
}

func encryptSecretAESGCM(masterKey, plaintext []byte) (string, error) {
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
	sealed := gcm.Seal(nonce, nonce, plaintext, []byte("huahua-account-server-secret"))
	return "v1:" + base64.StdEncoding.EncodeToString(sealed), nil
}

func decryptSecretAESGCM(masterKey []byte, encoded string) ([]byte, error) {
	if !strings.HasPrefix(encoded, "v1:") {
		return nil, errors.New("unsupported cipher prefix")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(encoded, "v1:"))
	if err != nil {
		return nil, err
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
		return nil, errors.New("corrupted cipher")
	}
	return gcm.Open(nil, raw[:ns], raw[ns:], []byte("huahua-account-server-secret"))
}

func randomHex16() string {
	var b [16]byte
	if _, err := io.ReadFull(rand.Reader, b[:]); err != nil {
		sum := sha256.Sum256([]byte(strconv.FormatInt(time.Now().UnixNano(), 10)))
		return hex.EncodeToString(sum[:16])
	}
	return hex.EncodeToString(b[:])
}

func defaultNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
