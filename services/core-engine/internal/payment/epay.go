package payment

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

type EpayProvider struct {
	client *http.Client
	now    func() time.Time
}

func NewEpayProvider(client *http.Client) *EpayProvider {
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	return &EpayProvider{client: client, now: time.Now}
}

func (p *EpayProvider) Descriptor() ProviderDescriptor {
	return ProviderDescriptor{
		ID:           ProviderEpay,
		Name:         "易支付 (彩虹易支付标准协议)",
		Badge:        "MD5 / RSA",
		CheckoutMode: "redirect",
		Fields: []FieldSpec{
			{Key: "gateway", Label: "支付网关地址", Required: true, Placeholder: "https://pay.example.com"},
			{Key: "pid", Label: "商户号 (PID)", Required: true, Placeholder: "1001"},
			{Key: "key", Label: "商户密钥 (MD5 Key)", Required: false, Secret: true, Placeholder: "V1 必填 32 位商户密钥"},
			{Key: "payType", Label: "默认通道类型", Required: false, Default: "alipay", Placeholder: "alipay / wxpay / qqpay"},
			{Key: "apiMode", Label: "下单模式", Required: false, Default: "submit", Placeholder: "submit (收银台跳转) 或 mapi (服务端API)"},
			{Key: "checkoutMode", Label: "展示形态", Required: false, Default: "redirect", Placeholder: "redirect / qr_code"},
			{Key: "version", Label: "协议版本", Required: false, Default: "0", Placeholder: "0 (V1 MD5) 或 1 (V2 RSA)"},
			{Key: "privateKey", Label: "V2 商户私钥 (可选)", Required: false, Secret: true},
			{Key: "platformPublicKey", Label: "V2 平台公钥 (可选)", Required: false},
		},
		SuccessResponse: NotificationHTTPResponse{Status: http.StatusOK, ContentType: "text/plain; charset=utf-8", Body: "success"},
		FailureResponse: NotificationHTTPResponse{Status: http.StatusBadRequest, ContentType: "text/plain; charset=utf-8", Body: "failure"},
	}
}

func (p *EpayProvider) ValidateConfig(cfg Config) error {
	if strings.TrimSpace(cfg["pid"]) == "" {
		return errors.New("易支付配置缺少商户号 pid")
	}
	if _, err := parseCleanGateway(cfg["gateway"], true); err != nil {
		return fmt.Errorf("易支付网关无效: %w", err)
	}
	ver := FirstNonEmpty(cfg["version"], "0")
	if ver != "0" && ver != "1" {
		return errors.New("易支付 version 必须是 0 或 1")
	}
	if ver == "0" && strings.TrimSpace(cfg["key"]) == "" {
		return errors.New("易支付 V1 配置缺少商户密钥 key")
	}
	if ver == "1" {
		if _, err := ParseRSAPrivateKey(cfg["privateKey"]); err != nil {
			return fmt.Errorf("易支付 V2 商户私钥无效: %w", err)
		}
		if _, err := ParseRSAPublicKey(cfg["platformPublicKey"]); err != nil {
			return fmt.Errorf("易支付 V2 平台公钥无效: %w", err)
		}
	}
	return nil
}

// EpayCanonical builds the ASCII-sorted canonical k=v&... string excluding sign, sign_type, and empty values.
func EpayCanonical(values map[string]string) string {
	keys := make([]string, 0, len(values))
	for k, v := range values {
		if k == "sign" || k == "sign_type" || v == "" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+values[k])
	}
	return strings.Join(parts, "&")
}

// EpayMD5Sign calculates md5(EpayCanonical(values) + key).
func EpayMD5Sign(values map[string]string, key string) string {
	return MD5Hex(EpayCanonical(values) + strings.TrimSpace(key))
}

func (p *EpayProvider) CreateOrder(ctx context.Context, cfg Config, req CreateOrderRequest) (CheckoutResult, error) {
	if err := p.ValidateConfig(cfg); err != nil {
		return CheckoutResult{}, err
	}
	if req.AmountFen <= 0 || req.MerchantOrderNo == "" || req.NotifyURL == "" {
		return CheckoutResult{}, errors.New("易支付下单参数无效")
	}
	gateway, _ := parseCleanGateway(cfg["gateway"], true)
	ver := FirstNonEmpty(cfg["version"], "0")
	apiMode := strings.ToLower(FirstNonEmpty(cfg["apiMode"], "submit"))
	payType := FirstNonEmpty(cfg["payType"], "alipay")
	title := strings.ReplaceAll(FirstNonEmpty(req.Description, "商品订单:"+req.MerchantOrderNo), "%", "")

	params := map[string]string{
		"pid":          strings.TrimSpace(cfg["pid"]),
		"type":         payType,
		"out_trade_no": req.MerchantOrderNo,
		"notify_url":   req.NotifyURL,
		"return_url":   req.ReturnURL,
		"name":         title,
		"money":        FormatFenToYuan(req.AmountFen),
		"sitename":     "HuahuaToolboxV6",
	}

	expiresAt := req.ExpiresAt
	if expiresAt.IsZero() {
		expiresAt = p.now().Add(10 * time.Minute)
	}

	// Direct signed front-channel /submit.php redirect mode (standard Rainbow Epay V1)
	if ver == "0" && apiMode == "submit" {
		params["sign"] = EpayMD5Sign(params, cfg["key"])
		params["sign_type"] = "MD5"
		q := url.Values{}
		for k, v := range params {
			if v != "" {
				q.Set(k, v)
			}
		}
		return CheckoutResult{
			Mode:      "redirect",
			Value:     gateway + "/submit.php?" + q.Encode(),
			ExpiresAt: expiresAt,
		}, nil
	}

	// Server-to-server mapi / V2 API mode
	params["clientip"] = "127.0.0.1"
	params["device"] = FirstNonEmpty(cfg["device"], "pc")
	endpointPath := "/mapi.php"
	successCode := "1"
	if ver == "1" {
		params["method"] = "jump"
		params["timestamp"] = strconv.FormatInt(p.now().Unix(), 10)
		priv, err := ParseRSAPrivateKey(cfg["privateKey"])
		if err != nil {
			return CheckoutResult{}, err
		}
		sig, err := RSASHA256Sign(priv, []byte(EpayCanonical(params)))
		if err != nil {
			return CheckoutResult{}, err
		}
		params["sign"] = sig
		params["sign_type"] = "RSA"
		endpointPath = "/api/pay/create"
		successCode = "0"
	} else {
		params["sign"] = EpayMD5Sign(params, cfg["key"])
		params["sign_type"] = "MD5"
	}

	form := url.Values{}
	for k, v := range params {
		if v != "" {
			form.Set(k, v)
		}
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, gateway+endpointPath, strings.NewReader(form.Encode()))
	if err != nil {
		return CheckoutResult{}, err
	}
	httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return CheckoutResult{}, fmt.Errorf("易支付网关请求失败: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return CheckoutResult{}, fmt.Errorf("读取易支付响应失败: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return CheckoutResult{}, fmt.Errorf("易支付返回 HTTP %d", resp.StatusCode)
	}

	dec := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(body, []byte("\xEF\xBB\xBF"))))
	dec.UseNumber()
	var raw map[string]any
	if err := dec.Decode(&raw); err != nil {
		return CheckoutResult{}, fmt.Errorf("解析易支付 JSON 响应失败: %w", err)
	}
	strMap := make(map[string]string, len(raw))
	for k, v := range raw {
		strMap[k] = strings.TrimSpace(fmt.Sprint(v))
	}
	if strMap["code"] != successCode {
		return CheckoutResult{}, fmt.Errorf("易支付下单失败: %s", FirstNonEmpty(strMap["msg"], "code="+strMap["code"]))
	}

	mode := FirstNonEmpty(cfg["checkoutMode"], "redirect")
	var payURL string
	if ver == "1" {
		payURL = strMap["pay_info"]
		mode = "redirect"
	} else if mode == "qr_code" && strMap["qrcode"] != "" {
		payURL = strMap["qrcode"]
	} else {
		payURL = FirstNonEmpty(strMap["payurl"], strMap["urlscheme"], strMap["qrcode"])
		if strMap["qrcode"] != "" && strMap["payurl"] == "" {
			mode = "qr_code"
		} else {
			mode = "redirect"
		}
	}
	if payURL == "" {
		return CheckoutResult{}, errors.New("易支付未返回有效支付链接或二维码")
	}
	return CheckoutResult{Mode: mode, Value: payURL, ExpiresAt: expiresAt}, nil
}

func (p *EpayProvider) VerifyNotification(_ context.Context, cfg Config, _ http.Header, rawBody []byte) (VerifiedNotification, error) {
	if err := p.ValidateConfig(cfg); err != nil {
		return VerifiedNotification{}, err
	}
	parsed, err := ParseFormOrJSONParams(rawBody)
	if err != nil {
		return VerifiedNotification{}, fmt.Errorf("解析易支付通知失败: %w", err)
	}
	values := make(map[string]string, len(parsed))
	for k, items := range parsed {
		if len(items) != 1 {
			return VerifiedNotification{}, errors.New("易支付通知存在重复参数")
		}
		values[k] = items[0]
	}
	if values["pid"] != strings.TrimSpace(cfg["pid"]) {
		return VerifiedNotification{}, errors.New("易支付通知商户号 pid 不匹配")
	}
	if strings.TrimSpace(values["out_trade_no"]) == "" || strings.TrimSpace(values["money"]) == "" {
		return VerifiedNotification{}, errors.New("易支付通知缺少订单号或金额")
	}

	ver := FirstNonEmpty(cfg["version"], "0")
	if ver == "1" {
		pub, err := ParseRSAPublicKey(cfg["platformPublicKey"])
		if err != nil {
			return VerifiedNotification{}, err
		}
		if err := RSASHA256Verify(pub, []byte(EpayCanonical(values)), values["sign"]); err != nil {
			return VerifiedNotification{}, errors.New("易支付通知 RSA 签名校验失败")
		}
	} else {
		signType := strings.ToUpper(strings.TrimSpace(values["sign_type"]))
		if signType != "" && signType != "MD5" {
			return VerifiedNotification{}, errors.New("易支付通知 sign_type 非法")
		}
		expected := EpayMD5Sign(values, cfg["key"])
		if !ConstantTimeHexEquals(values["sign"], expected) {
			return VerifiedNotification{}, errors.New("易支付通知 MD5 签名校验失败")
		}
	}

	status := strings.TrimSpace(values["trade_status"])
	if status != "TRADE_SUCCESS" {
		return VerifiedNotification{}, fmt.Errorf("易支付通知状态未完成: %s", status)
	}
	amountFen, err := ParseYuanToFen(values["money"])
	if err != nil || amountFen <= 0 {
		return VerifiedNotification{}, errors.New("易支付通知金额无效")
	}
	tradeNo := FirstNonEmpty(values["trade_no"], values["api_trade_no"])
	if tradeNo == "" {
		return VerifiedNotification{}, errors.New("易支付成功通知缺少渠道流水号 trade_no")
	}
	eventID := FirstNonEmpty(values["notify_id"], tradeNo, values["out_trade_no"]+":"+status)
	return VerifiedNotification{
		EventID:         eventID,
		MerchantOrderNo: strings.TrimSpace(values["out_trade_no"]),
		ProviderTradeNo: tradeNo,
		ProviderStatus:  status,
		AmountFen:       amountFen,
		Currency:        "CNY",
		Paid:            true,
		PaidAt:          time.Now(),
	}, nil
}

func parseCleanGateway(raw string, allowHTTP bool) (string, error) {
	g := strings.TrimSpace(raw)
	if g == "" {
		return "", errors.New("缺少支付网关地址 gateway")
	}
	u, err := url.Parse(g)
	if err != nil || u.Host == "" || u.User != nil {
		return "", errors.New("网关 URL 格式非法")
	}
	if u.Scheme != "https" && (!allowHTTP || u.Scheme != "http") {
		return "", errors.New("网关协议必须为 HTTPS (或受信任 HTTP)")
	}
	return strings.TrimRight(g, "/"), nil
}
