package payment

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const defaultZhiFuFMGateway = "https://api-5a0zvlcbi80.zhifu.fm.it88168.com/api"

type ZhiFuFMProvider struct {
	client *http.Client
	now    func() time.Time
}

func NewZhiFuFMProvider(client *http.Client) *ZhiFuFMProvider {
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	return &ZhiFuFMProvider{client: client, now: time.Now}
}

func (p *ZhiFuFMProvider) Descriptor() ProviderDescriptor {
	return ProviderDescriptor{
		ID:           ProviderZhiFuFM,
		Name:         "ZhiFuFM (支付FM聚合收银)",
		Badge:        "聚合免签",
		CheckoutMode: "redirect",
		Fields: []FieldSpec{
			{Key: "merchantNum", Label: "商户号 (merchantNum)", Required: true, Placeholder: "ZF20260001"},
			{Key: "secretKey", Label: "接入密钥 (secretKey)", Required: true, Secret: true, Placeholder: "商户接入密钥"},
			{Key: "gateway", Label: "API 网关地址", Required: false, Default: defaultZhiFuFMGateway, Placeholder: defaultZhiFuFMGateway},
			{Key: "payType", Label: "支付方式 (payType)", Required: false, Default: "alipay", Placeholder: "alipay / wechat"},
			{Key: "checkoutMode", Label: "展示形态", Required: false, Default: "redirect", Placeholder: "redirect 或 qr_code"},
		},
		SuccessResponse: NotificationHTTPResponse{Status: http.StatusOK, ContentType: "text/plain; charset=utf-8", Body: "success"},
		FailureResponse: NotificationHTTPResponse{Status: http.StatusBadRequest, ContentType: "text/plain; charset=utf-8", Body: "fail"},
	}
}

func (p *ZhiFuFMProvider) ValidateConfig(cfg Config) error {
	if strings.TrimSpace(cfg["merchantNum"]) == "" {
		return errors.New("ZhiFuFM 配置缺少商户号 merchantNum")
	}
	if strings.TrimSpace(cfg["secretKey"]) == "" {
		return errors.New("ZhiFuFM 配置缺少接入密钥 secretKey")
	}
	gw := FirstNonEmpty(cfg["gateway"], defaultZhiFuFMGateway)
	if _, err := parseCleanGateway(gw, true); err != nil {
		return fmt.Errorf("ZhiFuFM 网关无效: %w", err)
	}
	mode := FirstNonEmpty(cfg["checkoutMode"], "redirect")
	if mode != "redirect" && mode != "qr_code" {
		return errors.New("ZhiFuFM checkoutMode 必须是 redirect 或 qr_code")
	}
	return nil
}

// ZhiFuFMOrderSign computes md5(merchantNum + orderNo + amountYuan + notifyUrl + secretKey).
func ZhiFuFMOrderSign(merchantNum, orderNo, amountYuan, notifyURL, secretKey string) string {
	return MD5Hex(strings.TrimSpace(merchantNum) + strings.TrimSpace(orderNo) + strings.TrimSpace(amountYuan) + strings.TrimSpace(notifyURL) + strings.TrimSpace(secretKey))
}

// ZhiFuFMNotifySign computes md5(state + merchantNum + orderNo + amount + secretKey).
func ZhiFuFMNotifySign(state, merchantNum, orderNo, amount, secretKey string) string {
	return MD5Hex(strings.TrimSpace(state) + strings.TrimSpace(merchantNum) + strings.TrimSpace(orderNo) + strings.TrimSpace(amount) + strings.TrimSpace(secretKey))
}

// ZhiFuFMQuerySign computes md5(merchantNum + orderNo + secretKey).
func ZhiFuFMQuerySign(merchantNum, orderNo, secretKey string) string {
	return MD5Hex(strings.TrimSpace(merchantNum) + strings.TrimSpace(orderNo) + strings.TrimSpace(secretKey))
}

func normalizeZhiFuFMSubPayType(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "wechat", "wxpay", "wx":
		return "wechat"
	case "alipay", "ali":
		return "alipay"
	default:
		return ""
	}
}

func (p *ZhiFuFMProvider) CreateOrder(ctx context.Context, cfg Config, req CreateOrderRequest) (CheckoutResult, error) {
	if err := p.ValidateConfig(cfg); err != nil {
		return CheckoutResult{}, err
	}
	if req.AmountFen <= 0 || req.MerchantOrderNo == "" || req.NotifyURL == "" {
		return CheckoutResult{}, errors.New("ZhiFuFM 下单参数无效")
	}

	merchantNum := strings.TrimSpace(cfg["merchantNum"])
	secretKey := strings.TrimSpace(cfg["secretKey"])
	amountYuan := FormatFenToYuan(req.AmountFen)
	sign := ZhiFuFMOrderSign(merchantNum, req.MerchantOrderNo, amountYuan, req.NotifyURL, secretKey)
	payType := FirstNonEmpty(normalizeZhiFuFMSubPayType(req.SubPayType), cfg["payType"], "alipay")

	form := url.Values{}
	form.Set("merchantNum", merchantNum)
	form.Set("orderNo", req.MerchantOrderNo)
	form.Set("amount", amountYuan)
	form.Set("notifyUrl", req.NotifyURL)
	form.Set("payType", payType)
	form.Set("sign", sign)
	form.Set("returnType", "json")
	form.Set("apiMode", "post_form")
	if req.ReturnURL != "" {
		form.Set("returnUrl", req.ReturnURL)
	}
	if req.Description != "" {
		form.Set("subject", req.Description)
	}

	gw, _ := parseCleanGateway(FirstNonEmpty(cfg["gateway"], defaultZhiFuFMGateway), true)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, gw+"/startOrder", strings.NewReader(form.Encode()))
	if err != nil {
		return CheckoutResult{}, err
	}
	httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return CheckoutResult{}, fmt.Errorf("ZhiFuFM 请求失败: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return CheckoutResult{}, fmt.Errorf("读取 ZhiFuFM 响应失败: %w", err)
	}

	var parsed struct {
		Success bool   `json:"success"`
		Code    int    `json:"code"`
		Msg     string `json:"msg"`
		Data    struct {
			ID     string `json:"id"`
			PayURL string `json:"payUrl"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return CheckoutResult{}, fmt.Errorf("解析 ZhiFuFM 响应失败: %w", err)
	}
	if !parsed.Success || parsed.Code != 200 || strings.TrimSpace(parsed.Data.PayURL) == "" {
		return CheckoutResult{}, fmt.Errorf("ZhiFuFM 创建订单失败: %s", FirstNonEmpty(parsed.Msg, fmt.Sprintf("code=%d", parsed.Code)))
	}

	expiresAt := req.ExpiresAt
	if expiresAt.IsZero() {
		expiresAt = p.now().Add(10 * time.Minute)
	}
	return CheckoutResult{
		Mode:      FirstNonEmpty(cfg["checkoutMode"], "redirect"),
		Value:     strings.TrimSpace(parsed.Data.PayURL),
		ExpiresAt: expiresAt,
	}, nil
}

// QueryOrder queries ZhiFuFM order status via GET /getOrder?merchantNum=...&orderNo=...&sign=...
func (p *ZhiFuFMProvider) QueryOrder(ctx context.Context, cfg Config, req QueryOrderRequest) (OrderQueryResult, error) {
	if err := p.ValidateConfig(cfg); err != nil {
		return OrderQueryResult{}, err
	}
	orderNo := strings.TrimSpace(req.MerchantOrderNo)
	if orderNo == "" {
		return OrderQueryResult{}, errors.New("ZhiFuFM 查单缺少 orderNo")
	}

	merchantNum := strings.TrimSpace(cfg["merchantNum"])
	secretKey := strings.TrimSpace(cfg["secretKey"])
	sign := ZhiFuFMQuerySign(merchantNum, orderNo, secretKey)

	gw, _ := parseCleanGateway(FirstNonEmpty(cfg["gateway"], defaultZhiFuFMGateway), true)
	q := url.Values{}
	q.Set("merchantNum", merchantNum)
	q.Set("orderNo", orderNo)
	q.Set("sign", sign)

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, gw+"/getOrder?"+q.Encode(), nil)
	if err != nil {
		return OrderQueryResult{}, err
	}
	resp, err := p.client.Do(httpReq)
	if err != nil {
		return OrderQueryResult{}, fmt.Errorf("ZhiFuFM 主动查单请求失败: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return OrderQueryResult{}, fmt.Errorf("读取 ZhiFuFM 查单响应失败: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return OrderQueryResult{}, fmt.Errorf("ZhiFuFM 查单返回 HTTP %d", resp.StatusCode)
	}

	var parsed struct {
		Success bool   `json:"success"`
		Code    int    `json:"code"`
		Msg     string `json:"msg"`
		Data    struct {
			ID              string          `json:"id"`
			OrderNo         string          `json:"orderNo"`
			PlatformOrderNo string          `json:"platformOrderNo"`
			State           json.RawMessage `json:"state"`
			Amount          json.RawMessage `json:"amount"`
			ActualPayAmount json.RawMessage `json:"actualPayAmount"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return OrderQueryResult{}, fmt.Errorf("解析 ZhiFuFM 查单响应失败: %w", err)
	}
	if !parsed.Success || parsed.Code != 200 {
		return OrderQueryResult{}, fmt.Errorf("ZhiFuFM 查单失败: %s", FirstNonEmpty(parsed.Msg, fmt.Sprintf("code=%d", parsed.Code)))
	}
	if parsed.Data.OrderNo != "" && strings.TrimSpace(parsed.Data.OrderNo) != orderNo {
		return OrderQueryResult{}, errors.New("ZhiFuFM 查单返回 orderNo 不匹配")
	}

	state := strings.Trim(strings.TrimSpace(string(parsed.Data.State)), `"`)
	amountStr := strings.Trim(strings.TrimSpace(string(parsed.Data.Amount)), `"`)
	actualStr := strings.Trim(strings.TrimSpace(string(parsed.Data.ActualPayAmount)), `"`)

	var amountFen int64
	if amountStr != "" && amountStr != "null" {
		parsedFen, pErr := ParseYuanToFen(amountStr)
		if pErr != nil || parsedFen <= 0 {
			return OrderQueryResult{}, fmt.Errorf("ZhiFuFM 查单金额无效: %s", amountStr)
		}
		amountFen = parsedFen
	}
	if actualStr != "" && actualStr != "null" && amountFen > 0 {
		actualFen, aErr := ParseYuanToFen(actualStr)
		if aErr != nil || actualFen != amountFen {
			return OrderQueryResult{}, fmt.Errorf("ZhiFuFM 查单实付金额(%s)与订单金额(%s)不一致", actualStr, amountStr)
		}
	}

	paid := false
	closed := false
	switch state {
	case "1":
		if amountFen <= 0 {
			return OrderQueryResult{}, errors.New("ZhiFuFM 查单已支付状态缺少有效金额")
		}
		paid = true
	case "2", "3", "-1":
		closed = true
	}

	tradeNo := FirstNonEmpty(parsed.Data.PlatformOrderNo, parsed.Data.ID)
	if paid && tradeNo == "" {
		tradeNo = "ZFFM-" + orderNo
	}
	return OrderQueryResult{
		MerchantOrderNo: FirstNonEmpty(parsed.Data.OrderNo, orderNo),
		ProviderTradeNo: tradeNo,
		ProviderStatus:  FirstNonEmpty(state, "0"),
		AmountFen:       amountFen,
		Currency:        "CNY",
		Paid:            paid,
		Closed:          closed,
		RawMessage:      parsed.Msg,
	}, nil
}

func (p *ZhiFuFMProvider) VerifyNotification(_ context.Context, cfg Config, _ http.Header, rawBody []byte) (VerifiedNotification, error) {
	if err := p.ValidateConfig(cfg); err != nil {
		return VerifiedNotification{}, err
	}
	params, err := ParseFormOrJSONParams(rawBody)
	if err != nil {
		return VerifiedNotification{}, fmt.Errorf("解析 ZhiFuFM 通知失败: %w", err)
	}
	for k, items := range params {
		if len(items) > 1 {
			return VerifiedNotification{}, fmt.Errorf("ZhiFuFM 异步通知存在重复参数: %s", k)
		}
	}

	merchantNum := strings.TrimSpace(params.Get("merchantNum"))
	orderNo := strings.TrimSpace(params.Get("orderNo"))
	amountStr := strings.TrimSpace(params.Get("amount"))
	state := strings.TrimSpace(params.Get("state"))
	platformOrderNo := strings.TrimSpace(params.Get("platformOrderNo"))
	sign := strings.TrimSpace(params.Get("sign"))

	if merchantNum != strings.TrimSpace(cfg["merchantNum"]) {
		return VerifiedNotification{}, errors.New("ZhiFuFM 异步通知商户号不匹配")
	}
	if orderNo == "" || amountStr == "" {
		return VerifiedNotification{}, errors.New("ZhiFuFM 异步通知缺少订单号或金额")
	}

	expectedSign := ZhiFuFMNotifySign(state, merchantNum, orderNo, amountStr, cfg["secretKey"])
	if !ConstantTimeHexEquals(sign, expectedSign) {
		return VerifiedNotification{}, errors.New("ZhiFuFM 异步通知 MD5 签名校验失败")
	}
	if state != "1" {
		return VerifiedNotification{}, fmt.Errorf("ZhiFuFM 通知状态未支付(state=%s)", state)
	}

	// SECURITY: Always derive canonical payable amount strictly from the signed `amount` field!
	// Never let an unsigned `actualPayAmount` override or inflate a signed `amount`.
	amountFen, err := ParseYuanToFen(amountStr)
	if err != nil || amountFen <= 0 {
		return VerifiedNotification{}, fmt.Errorf("ZhiFuFM 异步通知签名金额无效: %s", amountStr)
	}
	if actualPayStr := strings.TrimSpace(params.Get("actualPayAmount")); actualPayStr != "" {
		actualFen, aErr := ParseYuanToFen(actualPayStr)
		if aErr != nil || actualFen != amountFen {
			return VerifiedNotification{}, fmt.Errorf("ZhiFuFM 实付金额 actualPayAmount(%s) 与签名金额 amount(%s) 不一致", actualPayStr, amountStr)
		}
	}

	tradeNo := FirstNonEmpty(platformOrderNo, "ZFFM-"+orderNo)
	eventID := FirstNonEmpty(platformOrderNo, orderNo+":"+state)
	return VerifiedNotification{
		EventID:         eventID,
		MerchantOrderNo: orderNo,
		ProviderTradeNo: tradeNo,
		ProviderStatus:  state,
		AmountFen:       amountFen,
		Currency:        "CNY",
		Paid:            true,
		PaidAt:          time.Now(),
	}, nil
}
