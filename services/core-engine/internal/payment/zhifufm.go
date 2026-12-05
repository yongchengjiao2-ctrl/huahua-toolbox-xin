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

	form := url.Values{}
	form.Set("merchantNum", merchantNum)
	form.Set("orderNo", req.MerchantOrderNo)
	form.Set("amount", amountYuan)
	form.Set("notifyUrl", req.NotifyURL)
	form.Set("payType", FirstNonEmpty(cfg["payType"], "alipay"))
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
