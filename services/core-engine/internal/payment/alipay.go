package payment

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

const defaultAlipayGateway = "https://openapi.alipay.com/gateway.do"

type AlipayProvider struct {
	client *http.Client
	now    func() time.Time
}

func NewAlipayProvider(client *http.Client) *AlipayProvider {
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	return &AlipayProvider{client: client, now: time.Now}
}

func (p *AlipayProvider) Descriptor() ProviderDescriptor {
	return ProviderDescriptor{
		ID:           ProviderAlipay,
		Name:         "支付宝官方支付 (当面付扫码 / 电脑网站付)",
		Badge:        "RSA2 官方验签",
		CheckoutMode: "qr_code",
		Fields: []FieldSpec{
			{Key: "appId", Label: "支付宝应用 AppID", Required: true, Placeholder: "2021000000000000"},
			{Key: "sellerId", Label: "商户 PID (sellerId, 可选校验)", Required: false, Placeholder: "2088102146225135"},
			{Key: "merchantPrivateKey", Label: "应用私钥 (RSA2 PKCS#8/PKCS#1)", Required: true, Secret: true, Placeholder: "-----BEGIN PRIVATE KEY----- ..."},
			{Key: "alipayPublicKey", Label: "支付宝公钥 (RSA2 Public Key)", Required: true, Placeholder: "-----BEGIN PUBLIC KEY----- ..."},
			{Key: "productMode", Label: "产品模式", Required: false, Default: "precreate", Placeholder: "precreate (当面付扫码, 默认) 或 page (电脑网站跳转)"},
			{Key: "gateway", Label: "支付宝网关", Required: false, Default: defaultAlipayGateway, Placeholder: defaultAlipayGateway},
		},
		SuccessResponse: NotificationHTTPResponse{Status: http.StatusOK, ContentType: "text/plain; charset=utf-8", Body: "success"},
		FailureResponse: NotificationHTTPResponse{Status: http.StatusBadRequest, ContentType: "text/plain; charset=utf-8", Body: "failure"},
	}
}

func (p *AlipayProvider) ValidateConfig(cfg Config) error {
	for _, k := range []string{"appId", "merchantPrivateKey", "alipayPublicKey"} {
		if strings.TrimSpace(cfg[k]) == "" {
			return fmt.Errorf("支付宝配置缺少必填项 %s", k)
		}
	}
	if _, err := ParseRSAPrivateKey(cfg["merchantPrivateKey"]); err != nil {
		return fmt.Errorf("支付宝应用私钥无效: %w", err)
	}
	if _, err := ParseRSAPublicKey(cfg["alipayPublicKey"]); err != nil {
		return fmt.Errorf("支付宝公钥无效: %w", err)
	}
	gw := FirstNonEmpty(cfg["gateway"], defaultAlipayGateway)
	if _, err := parseCleanGateway(gw, true); err != nil {
		return fmt.Errorf("支付宝网关无效: %w", err)
	}
	mode := FirstNonEmpty(cfg["productMode"], "precreate")
	if mode != "page" && mode != "precreate" {
		return errors.New("支付宝 productMode 必须是 page 或 precreate")
	}
	return nil
}

// CanonicalAlipayParams sorts non-empty parameters (excluding sign) in ASCII order and joins k=v with '&'.
func CanonicalAlipayParams(params url.Values) string {
	keys := make([]string, 0, len(params))
	for k, vals := range params {
		if k == "sign" || len(vals) == 0 || vals[0] == "" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+params.Get(k))
	}
	return strings.Join(parts, "&")
}

// SignAlipayParams signs canonical parameters with RSA2 (SHA256WithRSA) and writes params["sign"].
func SignAlipayParams(merchantPrivateKeyPEM string, params url.Values) error {
	priv, err := ParseRSAPrivateKey(merchantPrivateKeyPEM)
	if err != nil {
		return err
	}
	sig, err := RSASHA256Sign(priv, []byte(CanonicalAlipayParams(params)))
	if err != nil {
		return err
	}
	params.Set("sign", sig)
	return nil
}

func (p *AlipayProvider) CreateOrder(ctx context.Context, cfg Config, req CreateOrderRequest) (CheckoutResult, error) {
	if err := p.ValidateConfig(cfg); err != nil {
		return CheckoutResult{}, err
	}
	if req.AmountFen <= 0 || req.MerchantOrderNo == "" || req.NotifyURL == "" {
		return CheckoutResult{}, errors.New("支付宝下单参数无效")
	}

	expiresAt := req.ExpiresAt
	if expiresAt.IsZero() {
		expiresAt = p.now().Add(15 * time.Minute)
	}
	remaining := expiresAt.Sub(p.now())
	timeoutMinutes := int((remaining + time.Minute - 1) / time.Minute)
	if timeoutMinutes < 1 {
		timeoutMinutes = 15
	}

	gw := FirstNonEmpty(cfg["gateway"], defaultAlipayGateway)
	productMode := FirstNonEmpty(cfg["productMode"], "precreate")
	cst := time.FixedZone("CST", 8*3600)

	if productMode == "precreate" {
		// 当面付扫码 alipay.trade.precreate
		bizRaw, _ := json.Marshal(map[string]any{
			"out_trade_no":    req.MerchantOrderNo,
			"total_amount":    FormatFenToYuan(req.AmountFen),
			"subject":         TruncateUTF8(FirstNonEmpty(req.Description, "花花工具箱充值"), 256),
			"timeout_express": fmt.Sprintf("%dm", timeoutMinutes),
		})
		params := url.Values{
			"app_id":      {strings.TrimSpace(cfg["appId"])},
			"method":      {"alipay.trade.precreate"},
			"format":      {"JSON"},
			"charset":     {"utf-8"},
			"sign_type":   {"RSA2"},
			"timestamp":   {p.now().In(cst).Format("2006-01-02 15:04:05")},
			"version":     {"1.0"},
			"notify_url":  {req.NotifyURL},
			"biz_content": {string(bizRaw)},
		}
		if err := SignAlipayParams(cfg["merchantPrivateKey"], params); err != nil {
			return CheckoutResult{}, err
		}
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, gw, strings.NewReader(params.Encode()))
		if err != nil {
			return CheckoutResult{}, err
		}
		httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded;charset=UTF-8")
		resp, err := p.client.Do(httpReq)
		if err != nil {
			return CheckoutResult{}, fmt.Errorf("支付宝当面付请求失败: %w", err)
		}
		defer resp.Body.Close()

		body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		if err != nil {
			return CheckoutResult{}, err
		}
		var env map[string]json.RawMessage
		if err := json.Unmarshal(body, &env); err != nil {
			return CheckoutResult{}, fmt.Errorf("解析支付宝当面付响应失败: %w", err)
		}
		respNode := env["alipay_trade_precreate_response"]
		if len(respNode) == 0 {
			return CheckoutResult{}, errors.New("支付宝当面付响应缺少业务节点")
		}
		var respSig string
		_ = json.Unmarshal(env["sign"], &respSig)
		pub, err := ParseRSAPublicKey(cfg["alipayPublicKey"])
		if err != nil {
			return CheckoutResult{}, err
		}
		if err := RSASHA256Verify(pub, respNode, respSig); err != nil {
			return CheckoutResult{}, fmt.Errorf("支付宝当面付响应验签失败: %w", err)
		}
		var precreate struct {
			Code   string `json:"code"`
			Msg    string `json:"msg"`
			SubMsg string `json:"sub_msg"`
			QRCode string `json:"qr_code"`
		}
		if err := json.Unmarshal(respNode, &precreate); err != nil {
			return CheckoutResult{}, err
		}
		if precreate.Code != "10000" || strings.TrimSpace(precreate.QRCode) == "" {
			return CheckoutResult{}, fmt.Errorf("支付宝当面付创建二维码失败: %s", FirstNonEmpty(precreate.SubMsg, precreate.Msg))
		}
		return CheckoutResult{Mode: "qr_code", Value: strings.TrimSpace(precreate.QRCode), ExpiresAt: expiresAt}, nil
	}

	// 电脑网站支付 alipay.trade.page.pay
	bizRaw, _ := json.Marshal(map[string]any{
		"out_trade_no":    req.MerchantOrderNo,
		"total_amount":    FormatFenToYuan(req.AmountFen),
		"subject":         TruncateUTF8(FirstNonEmpty(req.Description, "花花工具箱充值"), 256),
		"product_code":    "FAST_INSTANT_TRADE_PAY",
		"timeout_express": fmt.Sprintf("%dm", timeoutMinutes),
	})
	params := url.Values{
		"app_id":      {strings.TrimSpace(cfg["appId"])},
		"method":      {"alipay.trade.page.pay"},
		"format":      {"JSON"},
		"charset":     {"utf-8"},
		"sign_type":   {"RSA2"},
		"timestamp":   {p.now().In(cst).Format("2006-01-02 15:04:05")},
		"version":     {"1.0"},
		"notify_url":  {req.NotifyURL},
		"biz_content": {string(bizRaw)},
	}
	if req.ReturnURL != "" {
		params.Set("return_url", req.ReturnURL)
	}
	if err := SignAlipayParams(cfg["merchantPrivateKey"], params); err != nil {
		return CheckoutResult{}, err
	}
	sep := "?"
	if strings.Contains(gw, "?") {
		sep = "&"
	}
	return CheckoutResult{
		Mode:      "redirect",
		Value:     gw + sep + params.Encode(),
		ExpiresAt: expiresAt,
	}, nil
}

// QueryOrder queries Alipay trade status using alipay.trade.query with RSA2 request signing and response verification.
func (p *AlipayProvider) QueryOrder(ctx context.Context, cfg Config, req QueryOrderRequest) (OrderQueryResult, error) {
	if err := p.ValidateConfig(cfg); err != nil {
		return OrderQueryResult{}, err
	}
	orderNo := strings.TrimSpace(req.MerchantOrderNo)
	if orderNo == "" {
		return OrderQueryResult{}, errors.New("支付宝查单缺少 out_trade_no")
	}

	gw := FirstNonEmpty(cfg["gateway"], defaultAlipayGateway)
	cst := time.FixedZone("CST", 8*3600)
	biz := map[string]any{"out_trade_no": orderNo}
	if strings.TrimSpace(req.ProviderTradeNo) != "" {
		biz["trade_no"] = strings.TrimSpace(req.ProviderTradeNo)
	}
	bizRaw, _ := json.Marshal(biz)
	params := url.Values{
		"app_id":      {strings.TrimSpace(cfg["appId"])},
		"method":      {"alipay.trade.query"},
		"format":      {"JSON"},
		"charset":     {"utf-8"},
		"sign_type":   {"RSA2"},
		"timestamp":   {p.now().In(cst).Format("2006-01-02 15:04:05")},
		"version":     {"1.0"},
		"biz_content": {string(bizRaw)},
	}
	if err := SignAlipayParams(cfg["merchantPrivateKey"], params); err != nil {
		return OrderQueryResult{}, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, gw, strings.NewReader(params.Encode()))
	if err != nil {
		return OrderQueryResult{}, err
	}
	httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded;charset=UTF-8")
	resp, err := p.client.Do(httpReq)
	if err != nil {
		return OrderQueryResult{}, fmt.Errorf("支付宝主动查单请求失败: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return OrderQueryResult{}, fmt.Errorf("读取支付宝查单响应失败: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return OrderQueryResult{}, fmt.Errorf("支付宝查单返回 HTTP %d", resp.StatusCode)
	}

	var env map[string]json.RawMessage
	if err := json.Unmarshal(body, &env); err != nil {
		return OrderQueryResult{}, fmt.Errorf("解析支付宝查单响应失败: %w", err)
	}
	respNode := env["alipay_trade_query_response"]
	if len(respNode) == 0 {
		return OrderQueryResult{}, errors.New("支付宝查单响应缺少 alipay_trade_query_response")
	}
	var respSig string
	_ = json.Unmarshal(env["sign"], &respSig)
	pub, err := ParseRSAPublicKey(cfg["alipayPublicKey"])
	if err != nil {
		return OrderQueryResult{}, err
	}
	if err := RSASHA256Verify(pub, respNode, respSig); err != nil {
		return OrderQueryResult{}, fmt.Errorf("支付宝查单响应 RSA2 验签失败: %w", err)
	}

	var q struct {
		Code        string `json:"code"`
		Msg         string `json:"msg"`
		SubCode     string `json:"sub_code"`
		SubMsg      string `json:"sub_msg"`
		OutTradeNo  string `json:"out_trade_no"`
		TradeNo     string `json:"trade_no"`
		TradeStatus string `json:"trade_status"`
		TotalAmount string `json:"total_amount"`
		SendPayDate string `json:"send_pay_date"`
	}
	if err := json.Unmarshal(respNode, &q); err != nil {
		return OrderQueryResult{}, fmt.Errorf("解析支付宝查单节点失败: %w", err)
	}
	// Precreate QR orders return ACQ.TRADE_NOT_EXIST until the buyer scans the QR code.
	if q.Code == "40004" && strings.EqualFold(strings.TrimSpace(q.SubCode), "ACQ.TRADE_NOT_EXIST") {
		return OrderQueryResult{
			MerchantOrderNo: orderNo,
			ProviderStatus:  "WAIT_BUYER_SCAN",
			Paid:            false,
			RawMessage:      FirstNonEmpty(q.SubMsg, q.Msg, "等待买家扫码"),
		}, nil
	}
	if q.Code != "10000" {
		return OrderQueryResult{}, fmt.Errorf("支付宝查单失败: %s", FirstNonEmpty(q.SubMsg, q.Msg, q.Code))
	}
	if q.OutTradeNo != "" && q.OutTradeNo != orderNo {
		return OrderQueryResult{}, errors.New("支付宝查单返回 out_trade_no 不匹配")
	}

	var amountFen int64
	if strings.TrimSpace(q.TotalAmount) != "" {
		parsedFen, pErr := ParseYuanToFen(q.TotalAmount)
		if pErr != nil || parsedFen <= 0 {
			return OrderQueryResult{}, errors.New("支付宝查单 total_amount 无效")
		}
		amountFen = parsedFen
	}

	status := strings.ToUpper(strings.TrimSpace(q.TradeStatus))
	paid := false
	closed := false
	switch status {
	case "TRADE_SUCCESS", "TRADE_FINISHED":
		if strings.TrimSpace(q.TradeNo) == "" || amountFen <= 0 {
			return OrderQueryResult{}, errors.New("支付宝查单成功状态缺少 trade_no 或有效金额")
		}
		paid = true
	case "TRADE_CLOSED":
		closed = true
	}

	var paidAt time.Time
	if q.SendPayDate != "" {
		if parsed, tErr := time.ParseInLocation("2006-01-02 15:04:05", q.SendPayDate, cst); tErr == nil {
			paidAt = parsed
		}
	}
	return OrderQueryResult{
		MerchantOrderNo: FirstNonEmpty(q.OutTradeNo, orderNo),
		ProviderTradeNo: strings.TrimSpace(q.TradeNo),
		ProviderStatus:  FirstNonEmpty(status, "UNKNOWN"),
		AmountFen:       amountFen,
		Currency:        "CNY",
		Paid:            paid,
		Closed:          closed,
		PaidAt:          paidAt,
		RawMessage:      FirstNonEmpty(q.SubMsg, q.Msg),
	}, nil
}

func (p *AlipayProvider) VerifyNotification(_ context.Context, cfg Config, _ http.Header, rawBody []byte) (VerifiedNotification, error) {
	if err := p.ValidateConfig(cfg); err != nil {
		return VerifiedNotification{}, err
	}
	values, err := url.ParseQuery(string(rawBody))
	if err != nil {
		return VerifiedNotification{}, fmt.Errorf("解析支付宝异步通知失败: %w", err)
	}
	for k, items := range values {
		if len(items) != 1 {
			return VerifiedNotification{}, fmt.Errorf("支付宝异步通知存在重复参数: %s", k)
		}
	}
	signature := strings.TrimSpace(values.Get("sign"))
	signType := strings.ToUpper(strings.TrimSpace(values.Get("sign_type")))
	if signature == "" || signType != "RSA2" {
		return VerifiedNotification{}, errors.New("支付宝异步通知缺少 RSA2 签名参数")
	}

	verifyValues := make(url.Values, len(values))
	for k, v := range values {
		if k == "sign" || k == "sign_type" {
			continue
		}
		verifyValues[k] = append([]string(nil), v...)
	}

	pub, err := ParseRSAPublicKey(cfg["alipayPublicKey"])
	if err != nil {
		return VerifiedNotification{}, err
	}
	if err := RSASHA256Verify(pub, []byte(CanonicalAlipayParams(verifyValues)), signature); err != nil {
		return VerifiedNotification{}, fmt.Errorf("支付宝异步通知 RSA2 验签失败: %w", err)
	}

	if strings.TrimSpace(values.Get("app_id")) != strings.TrimSpace(cfg["appId"]) {
		return VerifiedNotification{}, errors.New("支付宝通知 app_id 不匹配")
	}
	if expectedSeller := strings.TrimSpace(cfg["sellerId"]); expectedSeller != "" {
		if strings.TrimSpace(values.Get("seller_id")) != expectedSeller {
			return VerifiedNotification{}, errors.New("支付宝通知 seller_id 不匹配")
		}
	}

	status := strings.TrimSpace(values.Get("trade_status"))
	if status != "TRADE_SUCCESS" && status != "TRADE_FINISHED" {
		return VerifiedNotification{}, fmt.Errorf("支付宝通知状态非成功状态: %s", status)
	}

	amountFen, err := ParseYuanToFen(values.Get("total_amount"))
	if err != nil || amountFen <= 0 {
		return VerifiedNotification{}, errors.New("支付宝异步通知 total_amount 无效")
	}
	if receipt := strings.TrimSpace(values.Get("receipt_amount")); receipt != "" {
		receiptFen, rErr := ParseYuanToFen(receipt)
		if rErr != nil || receiptFen != amountFen {
			return VerifiedNotification{}, errors.New("支付宝实收金额 receipt_amount 与订单金额不一致")
		}
	}

	outTradeNo := strings.TrimSpace(values.Get("out_trade_no"))
	tradeNo := strings.TrimSpace(values.Get("trade_no"))
	if outTradeNo == "" || tradeNo == "" {
		return VerifiedNotification{}, errors.New("支付宝通知缺少订单号或支付宝交易号")
	}

	eventID := FirstNonEmpty(values.Get("notify_id"), tradeNo+":"+status)
	return VerifiedNotification{
		EventID:         eventID,
		MerchantOrderNo: outTradeNo,
		ProviderTradeNo: tradeNo,
		ProviderStatus:  status,
		AmountFen:       amountFen,
		Currency:        "CNY",
		Paid:            true,
		PaidAt:          time.Now(),
	}, nil
}
