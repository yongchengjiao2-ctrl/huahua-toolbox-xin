package usportal

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math/big"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	pbkdf2Iterations = 100_000
	pbkdf2KeyBytes   = 32
	smsCodeTTL       = 5 * time.Minute
	wechatQRTTL      = 180 * time.Second
	wechatBindTTL    = 10 * time.Minute
)

var (
	reCNPhone   = regexp.MustCompile(`^1[3-9]\d{9}$`)
	reE164Phone = regexp.MustCompile(`^\+[1-9]\d{6,14}$`)
	reUsername  = regexp.MustCompile(`^[a-zA-Z0-9_.-]{3,48}$`)
)

// NormalizeAndValidatePhone validates Chinese mainland mobile numbers (^1[3-9]\d{9}$)
// and international E.164 numbers (^\+[1-9]\d{6,14}$), normalizing +86 mainland numbers
// into a single canonical representation so unique phone constraints cannot be bypassed.
func NormalizeAndValidatePhone(raw string) (string, error) {
	clean := strings.TrimSpace(raw)
	clean = strings.ReplaceAll(clean, " ", "")
	clean = strings.ReplaceAll(clean, "-", "")
	if clean == "" {
		return "", newPortalError(http.StatusBadRequest, ErrCodePhoneInvalid, "请输入手机号", nil)
	}
	if strings.HasPrefix(clean, "+86") {
		cn := strings.TrimPrefix(clean, "+86")
		if reCNPhone.MatchString(cn) {
			return cn, nil
		}
		return "", newPortalError(http.StatusBadRequest, ErrCodePhoneInvalid, "中国大陆手机号格式不正确", nil)
	}
	if strings.HasPrefix(clean, "86") && len(clean) == 13 && reCNPhone.MatchString(clean[2:]) {
		return clean[2:], nil
	}
	if reCNPhone.MatchString(clean) {
		return clean, nil
	}
	if reE164Phone.MatchString(clean) {
		return clean, nil
	}
	return "", newPortalError(http.StatusBadRequest, ErrCodePhoneInvalid, "手机号格式无效（支持中国大陆11位手机号或 +国际区号 E.164 格式）", nil)
}

// MaskPhone masks the middle digits of a phone number for safe UI display.
func MaskPhone(phone string) string {
	p := strings.TrimSpace(phone)
	if len(p) == 11 && reCNPhone.MatchString(p) {
		return p[:3] + "****" + p[7:]
	}
	if len(p) >= 7 {
		return p[:3] + "****" + p[len(p)-3:]
	}
	return p
}

func validateSMSScene(scene string) (canonicalScene string, purpose string, err error) {
	sc := strings.ToLower(strings.TrimSpace(scene))
	switch sc {
	case SMSSceneRegister:
		return SMSSceneRegister, SMSSceneRegister, nil
	case SMSSceneLogin:
		return SMSSceneLogin, SMSSceneLogin, nil
	case SMSSceneBindPhone, SMSSceneWeChatBind, SMSScenePhoneBind:
		return SMSSceneBindPhone, sc, nil
	default:
		return "", "", newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "不支持的短信验证码场景（仅支持 login / register / wechat_bind / phone_bind / bind_phone）", nil)
	}
}

func generateSecure6DigitCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

func randHex(numBytes int) string {
	b := make([]byte, numBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func hashPasswordPBKDF2(password string, iterations int) (saltHex, hashHex string, err error) {
	if iterations <= 0 {
		iterations = pbkdf2Iterations
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", "", err
	}
	dk := pbkdf2HMACSHA256([]byte(password), salt, iterations, pbkdf2KeyBytes)
	return hex.EncodeToString(salt), hex.EncodeToString(dk), nil
}

func verifyPasswordPBKDF2(password, saltHex, expectedHashHex string, iterations int) bool {
	if saltHex == "" || expectedHashHex == "" {
		return false
	}
	if iterations <= 0 {
		iterations = pbkdf2Iterations
	}
	salt, err := hex.DecodeString(saltHex)
	if err != nil || len(salt) == 0 {
		return false
	}
	expected, err := hex.DecodeString(expectedHashHex)
	if err != nil || len(expected) != pbkdf2KeyBytes {
		return false
	}
	actual := pbkdf2HMACSHA256([]byte(password), salt, iterations, pbkdf2KeyBytes)
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

// pbkdf2HMACSHA256 implements RFC 2898 PBKDF2-HMAC-SHA256 using Go stdlib only.
func pbkdf2HMACSHA256(password, salt []byte, iter, keyLen int) []byte {
	prf := hmac.New(sha256.New, password)
	hashLen := prf.Size()
	numBlocks := (keyLen + hashLen - 1) / hashLen
	var buf [4]byte
	dk := make([]byte, 0, numBlocks*hashLen)
	u := make([]byte, hashLen)
	for block := 1; block <= numBlocks; block++ {
		prf.Reset()
		_, _ = prf.Write(salt)
		binary.BigEndian.PutUint32(buf[:], uint32(block))
		_, _ = prf.Write(buf[:])
		dk = prf.Sum(dk)
		t := dk[len(dk)-hashLen:]
		copy(u, t)
		for n := 2; n <= iter; n++ {
			prf.Reset()
			_, _ = prf.Write(u)
			u = u[:0]
			u = prf.Sum(u)
			for x := range u {
				t[x] ^= u[x]
			}
		}
	}
	return dk[:keyLen]
}

// =============================================================================
// SMS Verification Service (Rate-Limited + External Provider Dispatch)
// =============================================================================

type SendSMSResult struct {
	OK          bool   `json:"ok"`
	PhoneMasked string `json:"phoneMasked"`
	Scene       string `json:"scene"`
	Purpose     string `json:"purpose,omitempty"`
	Provider    string `json:"provider"`
	ExpiresIn   int    `json:"expiresIn"`
	CooldownSec int    `json:"cooldownSec"`
	DevMode     bool   `json:"devMode,omitempty"`
	DevHint     string `json:"devHint,omitempty"`
	DevCode     string `json:"devCode,omitempty"`
}

func shouldEchoSMSDevCode(cfg Config) bool {
	if cfg.SMSDisableDevEcho {
		return false
	}
	if cfg.SMSDevEcho {
		return true
	}
	provider := strings.ToLower(strings.TrimSpace(cfg.SMSProvider))
	isLocalProvider := provider == "" || provider == "local"
	return cfg.Mode == "local" && isLocalProvider
}

func (s *Service) SendSMSCode(ctx context.Context, rawPhone, rawScene, clientIP string) (*SendSMSResult, error) {
	cfg := s.smsConfig()
	phone, err := NormalizeAndValidatePhone(rawPhone)
	if err != nil {
		return nil, err
	}
	scene, purpose, err := validateSMSScene(rawScene)
	if err != nil {
		return nil, err
	}

	now := s.now()
	if retrySec, rlErr := s.store.CheckSMSRateLimit(ctx, phone, clientIP, now); rlErr != nil {
		_ = retrySec
		return nil, rlErr
	}

	code, err := generateSecure6DigitCode()
	if err != nil {
		return nil, newPortalError(http.StatusInternalServerError, ErrCodeSMSDeliveryFailed, "生成安全验证码失败", nil)
	}
	salt := randHex(16)
	rec := &SMSCodeRecord{
		ID:          "sms_" + randHex(8),
		Phone:       phone,
		Scene:       scene,
		CodeHash:    hashSMSCode(salt, code),
		Salt:        salt,
		ClientIP:    clientIP,
		Attempts:    0,
		MaxAttempts: smsMaxVerifyTries,
		ExpiresAt:   now.Add(smsCodeTTL),
		CreatedAt:   now,
	}

	// Dispatch via configured real SMS gateway before recording if external provider is configured
	if err := s.dispatchSMSGateway(cfg, ctx, phone, scene, code); err != nil {
		return nil, err
	}
	if err := s.store.SaveSMSCode(ctx, rec); err != nil {
		return nil, err
	}

	res := &SendSMSResult{
		OK:          true,
		PhoneMasked: MaskPhone(phone),
		Scene:       scene,
		Purpose:     purpose,
		Provider:    cfg.SMSProvider,
		ExpiresIn:   int(smsCodeTTL.Seconds()),
		CooldownSec: int(smsCooldownDuration.Seconds()),
	}

	// Security invariant: expose devCode ONLY in local unconfigured dev mode or when SMSDevEcho is explicitly enabled
	// (never when SMSDisableDevEcho=true or in server production mode with SMSDevEcho=false).
	if shouldEchoSMSDevCode(cfg) {
		log.Printf("[usportal][SMS_DEV_ECHO] phone=%s scene=%s purpose=%s code=%s expires=%s",
			MaskPhone(phone), scene, purpose, code, rec.ExpiresAt.Format(time.RFC3339))
		res.DevMode = true
		res.DevCode = code
		res.DevHint = fmt.Sprintf("本地开发/测试短信模式已启用，本次验证码：%s（5分钟有效，配置阿里云/腾讯云等真实短信通道后自动关闭）", code)
	}
	return res, nil
}

func (s *Service) dispatchSMSGateway(cfg Config, ctx context.Context, phone, scene, code string) error {
	provider := strings.ToLower(strings.TrimSpace(cfg.SMSProvider))
	if provider == "" || provider == "local" {
		if cfg.Mode == "server" && !shouldEchoSMSDevCode(cfg) {
			return newPortalError(503, ErrCodeSMSDeliveryFailed, "短信服务尚未配置，请联系管理员", nil)
		}
		return nil
	}

	switch provider {
	case "twilio":
		if cfg.TwilioSID == "" || cfg.TwilioAuthToken == "" || cfg.TwilioFrom == "" {
			return newPortalError(http.StatusServiceUnavailable, ErrCodeSMSDeliveryFailed, "Twilio 短信配置不完整（需配置 SID / AuthToken / From）", nil)
		}
		toPhone := phone
		if reCNPhone.MatchString(toPhone) {
			toPhone = "+86" + toPhone
		}
		form := url.Values{}
		form.Set("To", toPhone)
		form.Set("From", cfg.TwilioFrom)
		form.Set("Body", fmt.Sprintf("【花花工具箱】您的验证码是 %s，5分钟内有效，请勿泄露给他人。", code))
		endpoint := fmt.Sprintf("https://api.twilio.com/2010-04-01/Accounts/%s/Messages.json", url.PathEscape(cfg.TwilioSID))
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
		if err != nil {
			return err
		}
		req.SetBasicAuth(cfg.TwilioSID, cfg.TwilioAuthToken)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := s.httpClient.Do(req)
		if err != nil {
			return newPortalError(http.StatusBadGateway, ErrCodeSMSDeliveryFailed, "调用 Twilio 短信接口失败: "+err.Error(), nil)
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
			return newPortalError(http.StatusBadGateway, ErrCodeSMSDeliveryFailed, fmt.Sprintf("Twilio 短信发送失败 (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(body))), nil)
		}
		return nil

	case "webhook", "aliyun", "tencent":
		if strings.TrimSpace(cfg.SMSWebhookURL) == "" {
			// Allow testing without webhook when dev echo is explicitly enabled
			if cfg.SMSDevEcho {
				return nil
			}
			return newPortalError(http.StatusServiceUnavailable, ErrCodeSMSDeliveryFailed,
				fmt.Sprintf("短信渠道 %s 尚未配置 HUAHUA_SMS_WEBHOOK_URL 投递地址", provider), nil)
		}
		payload, _ := json.Marshal(map[string]any{
			"provider":     provider,
			"phone":        phone,
			"scene":        scene,
			"code":         code,
			"signName":     cfg.SMSSignName,
			"templateCode": cfg.SMSTemplateCode,
			"ttlSeconds":   int(smsCodeTTL.Seconds()),
			"timestamp":    s.now().Unix(),
		})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.SMSWebhookURL, bytes.NewReader(payload))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		if cfg.SMSWebhookToken != "" {
			mac := hmac.New(sha256.New, []byte(cfg.SMSWebhookToken))
			_, _ = mac.Write(payload)
			req.Header.Set("X-Huahua-SMS-Signature", hex.EncodeToString(mac.Sum(nil)))
		}
		client := s.httpClient
		if cfg.HTTPClient == publicSMSClient {
			client = publicSMSClient
		}
		resp, err := client.Do(req)
		if err != nil {
			return newPortalError(502, ErrCodeSMSDeliveryFailed, "短信网关连接失败", nil)
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return newPortalError(502, ErrCodeSMSDeliveryFailed, fmt.Sprintf("短信网关投递失败 (HTTP %d)", resp.StatusCode), nil)
		}
		return nil
	default:
		return newPortalError(http.StatusBadRequest, ErrCodeSMSDeliveryFailed, "不支持的短信渠道: "+provider, nil)
	}
}

// =============================================================================
// WeChat Open Platform QR Scan + Mandatory Phone Binding Flow
// =============================================================================

type WeChatQRResponse struct {
	OK            bool      `json:"ok"`
	State         string    `json:"state"`
	Status        string    `json:"status"`
	Mode          string    `json:"mode"` // "official" | "dev_mock"
	MockAvailable bool      `json:"mockAvailable"`
	AuthorizeURL  string    `json:"authorizeUrl"`
	QRSVG         string    `json:"qrSvg"`
	ExpiresIn     int       `json:"expiresIn"`
	ExpiresAt     time.Time `json:"expiresAt"`
}

func (s *Service) CreateWeChatQRSession(ctx context.Context, publicOrigin, clientChannel, machineID string) (*WeChatQRResponse, error) {
	return s.CreateWeChatQRSessionWithReturn(ctx, publicOrigin, clientChannel, machineID, "/portal")
}

func (s *Service) CreateWeChatQRSessionWithReturn(ctx context.Context, publicOrigin, clientChannel, machineID, returnTo string) (*WeChatQRResponse, error) {
	now := s.now()
	state := randHex(32)
	expiresAt := now.Add(wechatQRTTL)

	origin := strings.TrimRight(strings.TrimSpace(publicOrigin), "/")
	if origin == "" {
		origin = strings.TrimRight(strings.TrimSpace(s.cfg.PublicURL), "/")
	}
	if origin == "" {
		origin = "http://127.0.0.1:8080"
	}

	wxCfg := s.effectiveWeChatConfig(origin)
	safeReturn := sanitizeRelativeReturnPath(returnTo, "/portal")

	mode := "dev_mock"
	var authorizeURL string
	if wxCfg.Enabled && wxCfg.AppID != "" {
		mode = "official"
		q := url.Values{}
		q.Set("appid", wxCfg.AppID)
		q.Set("redirect_uri", wxCfg.EffectiveRedirectURI)
		q.Set("response_type", "code")
		q.Set("scope", "snsapi_login")
		q.Set("state", state)
		authorizeURL = "https://open.weixin.qq.com/connect/qrconnect?" + q.Encode() + "#wechat_redirect"
	} else {
		authorizeURL = origin + safeReturn + "?wechat_mock_state=" + url.QueryEscape(state)
	}

	qrSVG := GenerateQRCodeSVG(authorizeURL, 220)
	if clientChannel == "" {
		clientChannel = ClientChannelWeb
	}
	sess := &WeChatQRSession{
		State:         state,
		Status:        WeChatStatusPending,
		Mode:          mode,
		AuthorizeURL:  authorizeURL,
		QRSVG:         qrSVG,
		ClientChannel: clientChannel,
		MachineID:     strings.TrimSpace(machineID),
		ReturnTo:      safeReturn,
		ExpiresAt:     expiresAt,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := s.store.SaveWeChatSession(ctx, sess); err != nil {
		return nil, err
	}

	return &WeChatQRResponse{
		OK:            true,
		State:         sess.State,
		Status:        sess.Status,
		Mode:          sess.Mode,
		MockAvailable: wxCfg.DevMock,
		AuthorizeURL:  sess.AuthorizeURL,
		QRSVG:         sess.QRSVG,
		ExpiresIn:     int(wechatQRTTL.Seconds()),
		ExpiresAt:     sess.ExpiresAt,
	}, nil
}

type WeChatPollResponse struct {
	OK            bool              `json:"ok"`
	State         string            `json:"state"`
	Status        string            `json:"status"`
	Mode          string            `json:"mode"`
	ExpiresAt     time.Time         `json:"expiresAt"`
	BindToken     string            `json:"bindToken,omitempty"`
	BindExpiresAt *time.Time        `json:"bindExpiresAt,omitempty"`
	WeChatProfile *WeChatProfileDTO `json:"wechatProfile,omitempty"`
	AccessToken   string            `json:"accessToken,omitempty"`
	Token         string            `json:"token,omitempty"`
	CoreToken     string            `json:"coreToken,omitempty"`
	CoreUserID    string            `json:"coreUserId,omitempty"`
	FriendCode    string            `json:"friendCode,omitempty"`
	User          *PortalUserPublic `json:"user,omitempty"`
}

type WeChatProfileDTO struct {
	Nickname  string `json:"nickname"`
	AvatarURL string `json:"avatarUrl,omitempty"`
}

func (s *Service) PollWeChatSession(ctx context.Context, state string) (*WeChatPollResponse, error) {
	st := strings.TrimSpace(state)
	if st == "" {
		return nil, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "缺少扫码会话参数 state", nil)
	}
	sess, ok, err := s.store.GetWeChatSession(ctx, st)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, newPortalError(http.StatusNotFound, ErrCodeWeChatSessionNotFound, "微信扫码会话不存在或已过期", nil)
	}

	now := s.now()
	if (sess.Status == WeChatStatusPending || sess.Status == WeChatStatusScanned) && !now.Before(sess.ExpiresAt) {
		sess.Status = WeChatStatusExpired
		sess.UpdatedAt = now
		_ = s.store.SaveWeChatSession(ctx, sess)
	}
	if sess.Status == WeChatStatusNeedBindPhone && sess.BindTokenExpiresAt != nil && !now.Before(*sess.BindTokenExpiresAt) {
		sess.Status = WeChatStatusExpired
		sess.UpdatedAt = now
		_ = s.store.SaveWeChatSession(ctx, sess)
	}

	resp := &WeChatPollResponse{
		OK:        true,
		State:     sess.State,
		Status:    sess.Status,
		Mode:      sess.Mode,
		ExpiresAt: sess.ExpiresAt,
	}

	switch sess.Status {
	case WeChatStatusNeedBindPhone:
		resp.BindToken = sess.BindToken
		resp.BindExpiresAt = sess.BindTokenExpiresAt
		resp.WeChatProfile = &WeChatProfileDTO{
			Nickname:  sess.Nickname,
			AvatarURL: sess.AvatarURL,
		}
	case WeChatStatusAuthenticated:
		resp.AccessToken = sess.AccessToken
		resp.Token = sess.AccessToken
		if sess.UserID != "" {
			if u, found, _ := s.store.GetUserByID(ctx, sess.UserID); found && u != nil {
				coreTok, coreUID, friendCode := s.resolveCoreSessionBridge(u, sess.AccessToken)
				if friendCode != "" && u.FriendCode != friendCode {
					u.FriendCode = friendCode
					_ = s.store.UpdateUser(ctx, u)
				}
				pub := u.PublicView(true)
				if pub.FriendCode == "" && friendCode != "" {
					pub.FriendCode = friendCode
				}
				resp.User = &pub
				resp.CoreToken = coreTok
				resp.CoreUserID = coreUID
				resp.FriendCode = friendCode
			}
		}
	}
	return resp, nil
}

// HandleWeChatOAuthCallback processes standard WeChat Open Platform OAuth2 callback (?code=...&state=...).
func (s *Service) HandleWeChatOAuthCallback(ctx context.Context, code, state, clientIP string) (*WeChatPollResponse, error) {
	code = strings.TrimSpace(code)
	state = strings.TrimSpace(state)
	if code == "" || state == "" {
		return nil, newPortalError(http.StatusBadRequest, ErrCodeWeChatOAuthFailed, "缺少微信回调参数 code 或 state", nil)
	}
	wxCfg := s.effectiveWeChatConfig("")
	if !wxCfg.Configured {
		return nil, newPortalError(http.StatusServiceUnavailable, ErrCodeWeChatOAuthFailed, "服务端尚未配置微信开放平台 AppID/AppSecret", nil)
	}

	sess, ok, err := s.store.GetWeChatSession(ctx, state)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, newPortalError(http.StatusNotFound, ErrCodeWeChatSessionNotFound, "微信扫码会话不存在", nil)
	}
	if !s.now().Before(sess.ExpiresAt) {
		sess.Status = WeChatStatusExpired
		sess.UpdatedAt = s.now()
		_ = s.store.SaveWeChatSession(ctx, sess)
		return nil, newPortalError(http.StatusGone, ErrCodeWeChatSessionExpired, "微信二维码已过期，请刷新后重新扫码", nil)
	}

	apiBase := s.cfg.WeChatAPIBase
	if apiBase == "" {
		apiBase = "https://api.weixin.qq.com"
	}

	// Step 1: Exchange OAuth code for access_token + openid + unionid
	tokenURL := fmt.Sprintf("%s/sns/oauth2/access_token?appid=%s&secret=%s&code=%s&grant_type=authorization_code",
		apiBase, url.QueryEscape(wxCfg.AppID), url.QueryEscape(wxCfg.AppSecret), url.QueryEscape(code))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, tokenURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, newPortalError(http.StatusBadGateway, ErrCodeWeChatOAuthFailed, "请求微信 OAuth2 令牌失败: "+err.Error(), nil)
	}
	defer resp.Body.Close()

	var tokData struct {
		AccessToken string `json:"access_token"`
		OpenID      string `json:"openid"`
		UnionID     string `json:"unionid"`
		ErrCode     int    `json:"errcode"`
		ErrMsg      string `json:"errmsg"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&tokData); err != nil {
		return nil, newPortalError(http.StatusBadGateway, ErrCodeWeChatOAuthFailed, "解析微信 OAuth2 响应失败", nil)
	}
	if tokData.ErrCode != 0 || tokData.OpenID == "" {
		return nil, newPortalError(http.StatusBadGateway, ErrCodeWeChatOAuthFailed,
			fmt.Sprintf("微信授权失败 (%d): %s", tokData.ErrCode, tokData.ErrMsg), nil)
	}

	// Step 2: Fetch WeChat profile (nickname + headimgurl)
	nickname := "微信用户_" + tokData.OpenID[maxInt(0, len(tokData.OpenID)-4):]
	avatarURL := ""
	unionID := tokData.UnionID
	if tokData.AccessToken != "" {
		infoURL := fmt.Sprintf("%s/sns/userinfo?access_token=%s&openid=%s&lang=zh_CN",
			apiBase, url.QueryEscape(tokData.AccessToken), url.QueryEscape(tokData.OpenID))
		if infoReq, err := http.NewRequestWithContext(ctx, http.MethodGet, infoURL, nil); err == nil {
			if infoResp, err := s.httpClient.Do(infoReq); err == nil {
				var info struct {
					Nickname   string `json:"nickname"`
					HeadImgURL string `json:"headimgurl"`
					UnionID    string `json:"unionid"`
				}
				_ = json.NewDecoder(io.LimitReader(infoResp.Body, 1<<20)).Decode(&info)
				_ = infoResp.Body.Close()
				if strings.TrimSpace(info.Nickname) != "" {
					nickname = strings.TrimSpace(info.Nickname)
				}
				avatarURL = strings.TrimSpace(info.HeadImgURL)
				if unionID == "" && strings.TrimSpace(info.UnionID) != "" {
					unionID = strings.TrimSpace(info.UnionID)
				}
			}
		}
	}

	return s.completeWeChatOAuth(ctx, sess, tokData.OpenID, unionID, nickname, avatarURL, clientIP)
}

type WeChatMockScanRequest struct {
	State     string `json:"state"`
	Action    string `json:"action"` // "scan" | "confirm" (default "confirm")
	OpenID    string `json:"openId"`
	UnionID   string `json:"unionId"`
	Nickname  string `json:"nickname"`
	AvatarURL string `json:"avatarUrl"`
}

// HandleWeChatMockScan is strictly guarded by HUAHUA_WECHAT_DEV_MOCK=true or admin devMock toggle (disabled in production!).
func (s *Service) HandleWeChatMockScan(ctx context.Context, req WeChatMockScanRequest, clientIP string) (*WeChatPollResponse, error) {
	wxCfg := s.effectiveWeChatConfig("")
	if !wxCfg.DevMock {
		return nil, newPortalError(http.StatusForbidden, ErrCodeWeChatMockDisabled,
			"当前生产环境已关闭微信模拟扫码接口（需管理员显式开启 HUAHUA_WECHAT_DEV_MOCK=true 仅用于测试）", nil)
	}
	sess, ok, err := s.store.GetWeChatSession(ctx, req.State)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, newPortalError(http.StatusNotFound, ErrCodeWeChatSessionNotFound, "微信扫码会话不存在", nil)
	}
	now := s.now()
	if !now.Before(sess.ExpiresAt) {
		sess.Status = WeChatStatusExpired
		sess.UpdatedAt = now
		_ = s.store.SaveWeChatSession(ctx, sess)
		return nil, newPortalError(http.StatusGone, ErrCodeWeChatSessionExpired, "微信二维码已过期，请刷新后重试", nil)
	}

	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action == "scan" {
		sess.Status = WeChatStatusScanned
		sess.UpdatedAt = now
		if err := s.store.SaveWeChatSession(ctx, sess); err != nil {
			return nil, err
		}
		return s.PollWeChatSession(ctx, sess.State)
	}

	openID := strings.TrimSpace(req.OpenID)
	if openID == "" {
		openID = "wx_mock_oid_" + sess.State[:12]
	}
	unionID := strings.TrimSpace(req.UnionID)
	if unionID == "" {
		unionID = "wx_mock_uid_" + openID
	}
	nickname := strings.TrimSpace(req.Nickname)
	if nickname == "" {
		nickname = "微信测试用户"
	}
	return s.completeWeChatOAuth(ctx, sess, openID, unionID, nickname, strings.TrimSpace(req.AvatarURL), clientIP)
}

func (s *Service) completeWeChatOAuth(ctx context.Context, sess *WeChatQRSession, openID, unionID, nickname, avatarURL, clientIP string) (*WeChatPollResponse, error) {
	now := s.now()
	sess.OpenID = strings.TrimSpace(openID)
	sess.UnionID = strings.TrimSpace(unionID)
	sess.Nickname = firstNonEmpty(strings.TrimSpace(nickname), "微信创作者")
	sess.AvatarURL = strings.TrimSpace(avatarURL)
	sess.UpdatedAt = now

	// Check if this WeChat identity is already bound to a phone-verified user
	binding, found, err := s.store.GetWeChatBindingByIdentity(ctx, sess.OpenID, sess.UnionID)
	if err != nil {
		return nil, err
	}
	if found && binding != nil {
		u, uFound, err := s.store.GetUserByID(ctx, binding.UserID)
		if err != nil {
			return nil, err
		}
		if uFound && u != nil && u.PhoneVerified && u.Phone != "" {
			if u.Status != "active" {
				return nil, newPortalError(http.StatusForbidden, ErrCodeAccountDisabled, "该账号已被禁用或撤销，无法登录", nil)
			}
			// Optional machine binding check
			if sess.MachineID != "" && s.cfg.Licensing != nil {
				if mErr := s.cfg.Licensing.ValidateAndBindAccountMachine(u.ID, u.Username, sess.MachineID, u.Role == "admin", clientIP); mErr != nil {
					return nil, mErr
				}
			}
			token, err := s.issueAccessTokenForUser(u)
			if err != nil {
				return nil, err
			}
			u.LastLoginAt = &now
			u.LastLoginIP = clientIP
			if sess.MachineID != "" {
				u.LastMachineID = sess.MachineID
			}
			u.UpdatedAt = now
			_ = s.store.UpdateUser(ctx, u)
			if s.cfg.Membership != nil {
				s.cfg.Membership.EnsureUserAccount(u.ID, u.DisplayName)
			}

			sess.Status = WeChatStatusAuthenticated
			sess.UserID = u.ID
			sess.AccessToken = token
			sess.UpdatedAt = now
			if err := s.store.SaveWeChatSession(ctx, sess); err != nil {
				return nil, err
			}
			return s.PollWeChatSession(ctx, sess.State)
		}
	}

	// Mandatory phone binding gate: issue one-time bindToken (10 min TTL)
	bindExp := now.Add(wechatBindTTL)
	sess.Status = WeChatStatusNeedBindPhone
	sess.BindToken = "wxbind_" + randHex(24)
	sess.BindTokenUsed = false
	sess.BindTokenExpiresAt = &bindExp
	sess.UpdatedAt = now
	if err := s.store.SaveWeChatSession(ctx, sess); err != nil {
		return nil, err
	}
	return s.PollWeChatSession(ctx, sess.State)
}

type WeChatBindPhoneRequest struct {
	BindToken   string `json:"bindToken"`
	Phone       string `json:"phone"`
	SMSCode     string `json:"smsCode"`
	Password    string `json:"password,omitempty"`
	Username    string `json:"username,omitempty"`
	DisplayName string `json:"displayName,omitempty"`
	MachineID   string `json:"machineId,omitempty"`
}

type AuthSuccessResponse struct {
	OK          bool             `json:"ok"`
	AccessToken string           `json:"accessToken"`
	Token       string           `json:"token"`
	CoreToken   string           `json:"coreToken,omitempty"`
	CoreUserID  string           `json:"coreUserId,omitempty"`
	FriendCode  string           `json:"friendCode,omitempty"`
	IsNewUser   bool             `json:"isNewUser,omitempty"`
	Merged      bool             `json:"merged,omitempty"`
	User        PortalUserPublic `json:"user"`
	MachineID   string           `json:"machineId,omitempty"`
	Mode        string           `json:"mode"`
}

func (s *Service) BindPhoneForWeChat(ctx context.Context, req WeChatBindPhoneRequest, clientIP string) (*AuthSuccessResponse, error) {
	now := s.now()
	// 1. Validate one-time bindToken before consuming SMS code
	sess, err := s.store.PeekBindToken(ctx, req.BindToken, now)
	if err != nil {
		return nil, err
	}
	if sess.OpenID == "" {
		return nil, newPortalError(http.StatusBadRequest, ErrCodeBindTokenInvalid, "绑定会话缺少微信身份信息，请重新扫码", nil)
	}

	// 2. Validate phone format & verify bind_phone SMS code
	phone, err := NormalizeAndValidatePhone(req.Phone)
	if err != nil {
		return nil, err
	}
	if err := s.store.VerifyAndConsumeSMSCode(ctx, phone, SMSSceneBindPhone, req.SMSCode, now); err != nil {
		return nil, err
	}

	machineID := firstNonEmpty(strings.TrimSpace(req.MachineID), sess.MachineID)
	if machineID != "" && s.cfg.Licensing != nil {
		if mErr := s.cfg.Licensing.ValidateAndBindAccountMachine("", "", machineID, false, clientIP); mErr != nil {
			return nil, mErr
		}
	}

	// 3. Check whether this phone already owns an account (smart safe merge vs hijack block)
	existingUser, foundByPhone, err := s.store.GetUserByPhone(ctx, phone)
	if err != nil {
		return nil, err
	}

	if foundByPhone && existingUser != nil {
		if existingUser.Status != "active" {
			return nil, newPortalError(http.StatusForbidden, ErrCodeAccountDisabled, "该手机号对应的账号已被禁用，请联系管理员", nil)
		}
		// Reject hijacking if this phone account is already bound to a different WeChat!
		if prevBind, hasBind, err := s.store.GetWeChatBindingByUserID(ctx, existingUser.ID); err != nil {
			return nil, err
		} else if hasBind && prevBind != nil {
			sameOpen := prevBind.OpenID == sess.OpenID
			sameUnion := prevBind.UnionID != "" && sess.UnionID != "" && prevBind.UnionID == sess.UnionID
			if !sameOpen && !sameUnion {
				return nil, newPortalError(http.StatusConflict, ErrCodePhoneAlreadyBoundWeChat,
					"该手机号已绑定其他微信号，为保护原账号安全拒绝覆盖绑定", nil)
			}
		}

		// Optional machine binding check for merged account
		if machineID != "" && s.cfg.Licensing != nil {
			if mErr := s.cfg.Licensing.ValidateAndBindAccountMachine(existingUser.ID, existingUser.Username, machineID, existingUser.Role == "admin", clientIP); mErr != nil {
				return nil, mErr
			}
		}

		token, err := s.issueAccessTokenForUser(existingUser)
		if err != nil {
			return nil, err
		}

		binding := &OAuthBinding{
			ID:        "oab_" + randHex(8),
			UserID:    existingUser.ID,
			Provider:  OAuthProviderWeChatOpen,
			OpenID:    sess.OpenID,
			UnionID:   sess.UnionID,
			Nickname:  sess.Nickname,
			AvatarURL: sess.AvatarURL,
			BoundAt:   now,
			UpdatedAt: now,
		}
		existingUser.LastMachineID = firstNonEmpty(machineID, existingUser.LastMachineID)
		savedUser, _, err := s.store.CompleteWeChatBindPhone(ctx, req.BindToken, existingUser, false, binding, token, now)
		if err != nil {
			return nil, err
		}
		if s.cfg.Membership != nil {
			s.cfg.Membership.EnsureUserAccount(savedUser.ID, savedUser.DisplayName)
		}
		resp := &AuthSuccessResponse{
			OK:          true,
			AccessToken: token,
			Token:       token,
			Merged:      true,
			User:        savedUser.PublicView(true),
			MachineID:   machineID,
			Mode:        s.cfg.Mode,
		}
		s.enrichAuthResponseWithBridge(ctx, savedUser, resp)
		return resp, nil
	}

	// 4. Brand-new phone: create official account synced with auth.Service + membership.Engine
	username := strings.ToLower(strings.TrimSpace(req.Username))
	if username != "" {
		if !reUsername.MatchString(username) || username == "local-admin" {
			return nil, newPortalError(http.StatusBadRequest, ErrCodeUsernameInvalid, "用户名需为 3~48 位字母、数字或 _ . - 组合", nil)
		}
		if _, dup, _ := s.store.GetUserByUsername(ctx, username); dup {
			return nil, newPortalError(http.StatusConflict, ErrCodeUsernameDuplicate, "该用户名已被占用，请更换", nil)
		}
	} else {
		username = "wx_" + randHex(5)
	}

	displayName := firstNonEmpty(strings.TrimSpace(req.DisplayName), sess.Nickname, username)
	rawPass := req.Password
	if rawPass != "" && len(rawPass) < 6 {
		return nil, newPortalError(http.StatusBadRequest, ErrCodePasswordWeak, "登录密码长度不能少于 6 位", nil)
	}
	if rawPass == "" {
		rawPass = "Wx#" + randHex(12)
	}

	saltHex, hashHex, err := hashPasswordPBKDF2(rawPass, pbkdf2Iterations)
	if err != nil {
		return nil, err
	}

	userID := "usr_" + randHex(8)
	role := "member"
	var token string
	var friendCode string

	if s.cfg.Auth != nil {
		authUser, authTok, regErr := s.cfg.Auth.Register(username, rawPass, displayName)
		if regErr != nil {
			return nil, newPortalError(http.StatusConflict, ErrCodeUsernameDuplicate, regErr.Error(), nil)
		}
		if updatedAuth, updErr := s.cfg.Auth.UpdateProfile(authUser.ID, displayName, sess.AvatarURL, "", phone); updErr == nil && updatedAuth != nil {
			authUser = updatedAuth
		}
		userID = authUser.ID
		role = string(authUser.Role)
		friendCode = authUser.FriendCode
		token = authTok
	}

	newUser := &PortalUser{
		ID:                 userID,
		Username:           username,
		DisplayName:        displayName,
		Phone:              phone,
		PhoneVerified:      true,
		AvatarURL:          sess.AvatarURL,
		FriendCode:         friendCode,
		PasswordHash:       hashHex,
		PasswordSalt:       saltHex,
		PasswordIterations: pbkdf2Iterations,
		Role:               role,
		Status:             "active",
		RegisteredVia:      "wechat_bind_phone",
		WeChatBound:        true,
		WeChatNickname:     sess.Nickname,
		LastMachineID:      machineID,
		LastLoginIP:        clientIP,
		LastLoginAt:        &now,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	if token == "" {
		token, err = s.issueAccessTokenForUser(newUser)
		if err != nil {
			return nil, err
		}
	}

	binding := &OAuthBinding{
		ID:        "oab_" + randHex(8),
		UserID:    newUser.ID,
		Provider:  OAuthProviderWeChatOpen,
		OpenID:    sess.OpenID,
		UnionID:   sess.UnionID,
		Nickname:  sess.Nickname,
		AvatarURL: sess.AvatarURL,
		BoundAt:   now,
		UpdatedAt: now,
	}

	savedUser, _, err := s.store.CompleteWeChatBindPhone(ctx, req.BindToken, newUser, true, binding, token, now)
	if err != nil {
		return nil, err
	}
	if machineID != "" && s.cfg.Licensing != nil {
		_ = s.cfg.Licensing.ValidateAndBindAccountMachine(savedUser.ID, savedUser.Username, machineID, savedUser.Role == "admin", clientIP)
	}
	if s.cfg.Membership != nil {
		s.cfg.Membership.EnsureUserAccount(savedUser.ID, savedUser.DisplayName)
	}

	resp := &AuthSuccessResponse{
		OK:          true,
		AccessToken: token,
		Token:       token,
		IsNewUser:   true,
		Merged:      false,
		User:        savedUser.PublicView(true),
		MachineID:   machineID,
		Mode:        s.cfg.Mode,
	}
	s.enrichAuthResponseWithBridge(ctx, savedUser, resp)
	return resp, nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
