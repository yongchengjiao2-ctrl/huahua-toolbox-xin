package payment

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const defaultWeChatGateway = "https://api.mch.weixin.qq.com"

type WeChatNativeProvider struct {
	client *http.Client
	now    func() time.Time
}

func NewWeChatNativeProvider(client *http.Client) *WeChatNativeProvider {
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	return &WeChatNativeProvider{client: client, now: time.Now}
}

func (p *WeChatNativeProvider) Descriptor() ProviderDescriptor {
	return ProviderDescriptor{
		ID:           ProviderWeChatNative,
		Name:         "微信支付 Native 扫码 (APIv3)",
		Badge:        "RSA2048 + AES-256-GCM",
		CheckoutMode: "qr_code",
		Fields: []FieldSpec{
			{Key: "appId", Label: "微信公众号/小程序 AppID", Required: true, Placeholder: "wx8888888888888888"},
			{Key: "mchId", Label: "微信支付商户号 (mchId)", Required: true, Placeholder: "1900000109"},
			{Key: "merchantSerialNo", Label: "商户API证书序列号", Required: true, Placeholder: "1DDE55AD98ED71D6EDD4A4A16996DE7B47773A8C"},
			{Key: "merchantPrivateKey", Label: "商户API私钥 (PKCS#8 PEM)", Required: true, Secret: true, Placeholder: "-----BEGIN PRIVATE KEY----- ..."},
			{Key: "apiV3Key", Label: "APIv3 密钥 (严格32字节)", Required: true, Secret: true, Placeholder: "32位微信支付APIv3对称密钥"},
			{Key: "wechatPayPublicKeyId", Label: "微信支付平台公钥ID / 证书序列号", Required: true, Placeholder: "PUB_KEY_ID_0114232134912410000000000000"},
			{Key: "wechatPayPublicKey", Label: "微信支付平台公钥/证书 (PEM)", Required: true, Placeholder: "-----BEGIN PUBLIC KEY----- ..."},
			{Key: "gateway", Label: "微信支付网关", Required: false, Default: defaultWeChatGateway, Placeholder: defaultWeChatGateway},
		},
		SuccessResponse: NotificationHTTPResponse{
			Status:      http.StatusOK,
			ContentType: "application/json; charset=utf-8",
			Body:        `{"code":"SUCCESS","message":"成功"}`,
		},
		FailureResponse: NotificationHTTPResponse{
			Status:      http.StatusBadRequest,
			ContentType: "application/json; charset=utf-8",
			Body:        `{"code":"FAIL","message":"验签或解密校验失败"}`,
		},
	}
}

func (p *WeChatNativeProvider) ValidateConfig(cfg Config) error {
	for _, k := range []string{"appId", "mchId", "merchantSerialNo", "merchantPrivateKey", "apiV3Key", "wechatPayPublicKeyId", "wechatPayPublicKey"} {
		if strings.TrimSpace(cfg[k]) == "" {
			return fmt.Errorf("微信支付配置缺少 %s", k)
		}
	}
	if len([]byte(strings.TrimSpace(cfg["apiV3Key"]))) != 32 {
		return errors.New("微信支付 APIv3 密钥必须严格为 32 字节")
	}
	if _, err := ParseRSAPrivateKey(cfg["merchantPrivateKey"]); err != nil {
		return fmt.Errorf("微信支付商户私钥无效: %w", err)
	}
	if _, err := ParseRSAPublicKey(cfg["wechatPayPublicKey"]); err != nil {
		return fmt.Errorf("微信支付平台公钥无效: %w", err)
	}
	gw := FirstNonEmpty(cfg["gateway"], defaultWeChatGateway)
	if _, err := parseCleanGateway(gw, true); err != nil {
		return fmt.Errorf("微信支付网关地址无效: %w", err)
	}
	return nil
}

// BuildWeChatV3AuthHeader generates the official WECHATPAY2-SHA256-RSA2048 Authorization header.
func BuildWeChatV3AuthHeader(cfg Config, method, canonicalTarget, timestamp, nonce string, body []byte) (string, error) {
	priv, err := ParseRSAPrivateKey(cfg["merchantPrivateKey"])
	if err != nil {
		return "", err
	}
	msg := method + "\n" + canonicalTarget + "\n" + timestamp + "\n" + nonce + "\n" + string(body) + "\n"
	sig, err := RSASHA256Sign(priv, []byte(msg))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(
		`WECHATPAY2-SHA256-RSA2048 mchid="%s",nonce_str="%s",signature="%s",timestamp="%s",serial_no="%s"`,
		strings.TrimSpace(cfg["mchId"]),
		nonce,
		sig,
		timestamp,
		strings.TrimSpace(cfg["merchantSerialNo"]),
	), nil
}

// DecryptWeChatResource decrypts AEAD_AES_256_GCM callback ciphertext using apiV3Key, nonce, and associated_data.
func DecryptWeChatResource(apiV3Key, nonce, associatedData, ciphertext string) ([]byte, error) {
	keyBytes := []byte(strings.TrimSpace(apiV3Key))
	if len(keyBytes) != 32 {
		return nil, errors.New("微信支付 APIv3 密钥长度必须为 32 字节")
	}
	block, err := aes.NewCipher(keyBytes)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len([]byte(nonce)) != gcm.NonceSize() {
		return nil, errors.New("微信支付通知 nonce 长度无效")
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(ciphertext))
	if err != nil {
		return nil, fmt.Errorf("微信支付通知密文 Base64 无效: %w", err)
	}
	plaintext, err := gcm.Open(nil, []byte(nonce), decoded, []byte(associatedData))
	if err != nil {
		return nil, errors.New("微信支付通知 AEAD_AES_256_GCM 解密失败")
	}
	return plaintext, nil
}

// EncryptWeChatResource encrypts plaintext using AEAD_AES_256_GCM (matching WeChat Pay v3 resource specification).
func EncryptWeChatResource(apiV3Key, nonce, associatedData string, plaintext []byte) (string, error) {
	block, err := aes.NewCipher([]byte(strings.TrimSpace(apiV3Key)))
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	sealed := gcm.Seal(nil, []byte(nonce), plaintext, []byte(associatedData))
	return base64.StdEncoding.EncodeToString(sealed), nil
}

func (p *WeChatNativeProvider) CreateOrder(ctx context.Context, cfg Config, req CreateOrderRequest) (CheckoutResult, error) {
	if err := p.ValidateConfig(cfg); err != nil {
		return CheckoutResult{}, err
	}
	if req.AmountFen <= 0 || req.MerchantOrderNo == "" || req.NotifyURL == "" {
		return CheckoutResult{}, errors.New("微信 Native 下单参数无效")
	}

	expiresAt := req.ExpiresAt
	if expiresAt.IsZero() {
		expiresAt = p.now().Add(30 * time.Minute)
	}

	payloadObj := map[string]any{
		"appid":        strings.TrimSpace(cfg["appId"]),
		"mchid":        strings.TrimSpace(cfg["mchId"]),
		"description":  TruncateUTF8(FirstNonEmpty(req.Description, "花花工具箱充值"), 127),
		"out_trade_no": req.MerchantOrderNo,
		"time_expire":  expiresAt.Format(time.RFC3339),
		"notify_url":   req.NotifyURL,
		"amount": map[string]any{
			"total":    req.AmountFen,
			"currency": "CNY",
		},
	}
	bodyBytes, err := json.Marshal(payloadObj)
	if err != nil {
		return CheckoutResult{}, err
	}

	gw, _ := parseCleanGateway(FirstNonEmpty(cfg["gateway"], defaultWeChatGateway), true)
	const targetPath = "/v3/pay/transactions/native"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, gw+targetPath, strings.NewReader(string(bodyBytes)))
	if err != nil {
		return CheckoutResult{}, err
	}

	ts := strconv.FormatInt(p.now().Unix(), 10)
	nonce := RandomHex(16)
	authHeader, err := BuildWeChatV3AuthHeader(cfg, http.MethodPost, httpReq.URL.RequestURI(), ts, nonce, bodyBytes)
	if err != nil {
		return CheckoutResult{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("Wechatpay-Serial", strings.TrimSpace(cfg["wechatPayPublicKeyId"]))
	httpReq.Header.Set("Authorization", authHeader)

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return CheckoutResult{}, fmt.Errorf("微信支付网关请求失败: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return CheckoutResult{}, fmt.Errorf("读取微信支付响应失败: %w", err)
	}
	if err := p.verifyHeaders(cfg, resp.Header, respBody); err != nil {
		return CheckoutResult{}, fmt.Errorf("微信支付响应验签失败: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return CheckoutResult{}, fmt.Errorf("微信支付接口返回 HTTP %d: %s", resp.StatusCode, string(respBody))
	}

	var result struct {
		CodeURL string `json:"code_url"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil || strings.TrimSpace(result.CodeURL) == "" {
		return CheckoutResult{}, errors.New("微信 Native 下单未返回有效 code_url")
	}
	return CheckoutResult{
		Mode:      "qr_code",
		Value:     strings.TrimSpace(result.CodeURL),
		ExpiresAt: expiresAt,
	}, nil
}

// QueryOrder queries WeChat Pay v3 transaction status by out_trade_no with RSA request signing and platform RSA response verification.
func (p *WeChatNativeProvider) QueryOrder(ctx context.Context, cfg Config, req QueryOrderRequest) (OrderQueryResult, error) {
	if err := p.ValidateConfig(cfg); err != nil {
		return OrderQueryResult{}, err
	}
	orderNo := strings.TrimSpace(req.MerchantOrderNo)
	if orderNo == "" {
		return OrderQueryResult{}, errors.New("微信主动查单缺少 out_trade_no")
	}

	mchID := strings.TrimSpace(cfg["mchId"])
	gw, _ := parseCleanGateway(FirstNonEmpty(cfg["gateway"], defaultWeChatGateway), true)
	targetURL := fmt.Sprintf("%s/v3/pay/transactions/out-trade-no/%s?mchid=%s", gw, url.PathEscape(orderNo), url.QueryEscape(mchID))
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return OrderQueryResult{}, err
	}

	ts := strconv.FormatInt(p.now().Unix(), 10)
	nonce := RandomHex(16)
	authHeader, err := BuildWeChatV3AuthHeader(cfg, http.MethodGet, httpReq.URL.RequestURI(), ts, nonce, nil)
	if err != nil {
		return OrderQueryResult{}, err
	}
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("Wechatpay-Serial", strings.TrimSpace(cfg["wechatPayPublicKeyId"]))
	httpReq.Header.Set("Authorization", authHeader)

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return OrderQueryResult{}, fmt.Errorf("微信主动查单请求失败: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return OrderQueryResult{}, fmt.Errorf("读取微信查单响应失败: %w", err)
	}
	if err := p.verifyHeaders(cfg, resp.Header, respBody); err != nil {
		return OrderQueryResult{}, fmt.Errorf("微信查单响应验签失败: %w", err)
	}
	if resp.StatusCode == http.StatusNotFound {
		return OrderQueryResult{
			MerchantOrderNo: orderNo,
			ProviderStatus:  "ORDER_NOT_EXIST",
			Paid:            false,
			RawMessage:      "微信侧暂未查到交易单",
		}, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return OrderQueryResult{}, fmt.Errorf("微信查单返回 HTTP %d: %s", resp.StatusCode, string(respBody))
	}

	var tx struct {
		AppID          string `json:"appid"`
		MchID          string `json:"mchid"`
		OutTradeNo     string `json:"out_trade_no"`
		TransactionID  string `json:"transaction_id"`
		TradeType      string `json:"trade_type"`
		TradeState     string `json:"trade_state"`
		TradeStateDesc string `json:"trade_state_desc"`
		SuccessTime    string `json:"success_time"`
		Amount         struct {
			Total    int64  `json:"total"`
			Currency string `json:"currency"`
		} `json:"amount"`
	}
	if err := json.Unmarshal(respBody, &tx); err != nil {
		return OrderQueryResult{}, fmt.Errorf("解析微信查单响应失败: %w", err)
	}
	if tx.AppID != "" && tx.AppID != strings.TrimSpace(cfg["appId"]) {
		return OrderQueryResult{}, errors.New("微信查单返回 appid 不匹配")
	}
	if tx.MchID != "" && tx.MchID != mchID {
		return OrderQueryResult{}, errors.New("微信查单返回 mchid 不匹配")
	}
	if tx.OutTradeNo != "" && tx.OutTradeNo != orderNo {
		return OrderQueryResult{}, errors.New("微信查单返回 out_trade_no 不匹配")
	}
	if tx.Amount.Currency != "" && tx.Amount.Currency != "CNY" {
		return OrderQueryResult{}, fmt.Errorf("微信查单币种不匹配: %s", tx.Amount.Currency)
	}

	state := strings.ToUpper(strings.TrimSpace(tx.TradeState))
	paid := false
	closed := false
	switch state {
	case "SUCCESS":
		if tx.TransactionID == "" || tx.Amount.Total <= 0 {
			return OrderQueryResult{}, errors.New("微信查单 SUCCESS 状态缺少 transaction_id 或有效金额")
		}
		paid = true
	case "CLOSED", "REVOKED", "PAYERROR":
		closed = true
	}

	var paidAt time.Time
	if tx.SuccessTime != "" {
		if parsed, tErr := time.Parse(time.RFC3339, tx.SuccessTime); tErr == nil {
			paidAt = parsed
		}
	}
	return OrderQueryResult{
		MerchantOrderNo: FirstNonEmpty(tx.OutTradeNo, orderNo),
		ProviderTradeNo: strings.TrimSpace(tx.TransactionID),
		ProviderStatus:  FirstNonEmpty(state, "UNKNOWN"),
		AmountFen:       tx.Amount.Total,
		Currency:        FirstNonEmpty(tx.Amount.Currency, "CNY"),
		Paid:            paid,
		Closed:          closed,
		PaidAt:          paidAt,
		RawMessage:      strings.TrimSpace(tx.TradeStateDesc),
	}, nil
}

func (p *WeChatNativeProvider) VerifyNotification(_ context.Context, cfg Config, headers http.Header, rawBody []byte) (VerifiedNotification, error) {
	if err := p.ValidateConfig(cfg); err != nil {
		return VerifiedNotification{}, err
	}
	if err := p.verifyHeaders(cfg, headers, rawBody); err != nil {
		return VerifiedNotification{}, err
	}

	var envelope struct {
		ID           string `json:"id"`
		EventType    string `json:"event_type"`
		ResourceType string `json:"resource_type"`
		Resource     struct {
			Algorithm      string `json:"algorithm"`
			Ciphertext     string `json:"ciphertext"`
			AssociatedData string `json:"associated_data"`
			Nonce          string `json:"nonce"`
		} `json:"resource"`
	}
	if err := json.Unmarshal(rawBody, &envelope); err != nil {
		return VerifiedNotification{}, fmt.Errorf("解析微信支付回调报文失败: %w", err)
	}
	if envelope.ID == "" || envelope.EventType != "TRANSACTION.SUCCESS" || envelope.ResourceType != "encrypt-resource" || envelope.Resource.Algorithm != "AEAD_AES_256_GCM" {
		return VerifiedNotification{}, errors.New("微信支付回调事件类型或加密算法无效")
	}

	plain, err := DecryptWeChatResource(cfg["apiV3Key"], envelope.Resource.Nonce, envelope.Resource.AssociatedData, envelope.Resource.Ciphertext)
	if err != nil {
		return VerifiedNotification{}, err
	}

	var tx struct {
		AppID         string `json:"appid"`
		MchID         string `json:"mchid"`
		OutTradeNo    string `json:"out_trade_no"`
		TransactionID string `json:"transaction_id"`
		TradeType     string `json:"trade_type"`
		TradeState    string `json:"trade_state"`
		SuccessTime   string `json:"success_time"`
		Amount        struct {
			Total    int64  `json:"total"`
			Currency string `json:"currency"`
		} `json:"amount"`
	}
	if err := json.Unmarshal(plain, &tx); err != nil {
		return VerifiedNotification{}, fmt.Errorf("解析微信支付解密交易资源失败: %w", err)
	}
	if tx.AppID != strings.TrimSpace(cfg["appId"]) || tx.MchID != strings.TrimSpace(cfg["mchId"]) {
		return VerifiedNotification{}, errors.New("微信支付回调商户身份 appid/mchid 不匹配")
	}
	if tx.TradeType != "" && tx.TradeType != "NATIVE" {
		return VerifiedNotification{}, errors.New("微信支付回调交易类型非 NATIVE")
	}
	if tx.TradeState != "SUCCESS" {
		return VerifiedNotification{}, fmt.Errorf("微信支付回调交易状态非 SUCCESS: %s", tx.TradeState)
	}
	if tx.Amount.Currency != "" && tx.Amount.Currency != "CNY" {
		return VerifiedNotification{}, fmt.Errorf("微信支付回调币种不匹配: %s", tx.Amount.Currency)
	}
	if tx.Amount.Total <= 0 || tx.OutTradeNo == "" || tx.TransactionID == "" {
		return VerifiedNotification{}, errors.New("微信支付回调金额或流水号缺失")
	}

	paidAt, err := time.Parse(time.RFC3339, tx.SuccessTime)
	if err != nil {
		paidAt = p.now()
	}
	return VerifiedNotification{
		EventID:         envelope.ID,
		MerchantOrderNo: tx.OutTradeNo,
		ProviderTradeNo: tx.TransactionID,
		ProviderStatus:  tx.TradeState,
		AmountFen:       tx.Amount.Total,
		Currency:        FirstNonEmpty(tx.Amount.Currency, "CNY"),
		Paid:            true,
		PaidAt:          paidAt,
	}, nil
}

func (p *WeChatNativeProvider) verifyHeaders(cfg Config, headers http.Header, body []byte) error {
	ts := strings.TrimSpace(headers.Get("Wechatpay-Timestamp"))
	nonce := strings.TrimSpace(headers.Get("Wechatpay-Nonce"))
	sig := strings.TrimSpace(headers.Get("Wechatpay-Signature"))
	serial := strings.TrimSpace(headers.Get("Wechatpay-Serial"))
	if ts == "" || nonce == "" || sig == "" || serial == "" {
		return errors.New("微信支付签名头 Wechatpay-* 不完整")
	}
	if serial != strings.TrimSpace(cfg["wechatPayPublicKeyId"]) {
		return errors.New("微信支付平台公钥序列号 Wechatpay-Serial 不匹配")
	}
	sec, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return errors.New("微信支付 Wechatpay-Timestamp 非法")
	}
	diff := p.now().Sub(time.Unix(sec, 0))
	if diff < 0 {
		diff = -diff
	}
	if diff > 5*time.Minute {
		return errors.New("微信支付签名时间戳超出 5 分钟防重放窗口")
	}
	pub, err := ParseRSAPublicKey(cfg["wechatPayPublicKey"])
	if err != nil {
		return err
	}
	msg := ts + "\n" + nonce + "\n" + string(body) + "\n"
	return RSASHA256Verify(pub, []byte(msg), sig)
}
