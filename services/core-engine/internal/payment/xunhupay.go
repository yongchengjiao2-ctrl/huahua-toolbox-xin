package payment

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

const defaultXunHuPayGateway = "https://api.xunhupay.com"

type XunHuPayProvider struct {
	client *http.Client
	now    func() time.Time
}

func NewXunHuPayProvider(client *http.Client) *XunHuPayProvider {
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	return &XunHuPayProvider{client: client, now: time.Now}
}

func (p *XunHuPayProvider) Descriptor() ProviderDescriptor {
	return ProviderDescriptor{
		ID:           ProviderXunHuPay,
		Name:         "虎皮椒聚合支付 (XunHuPay)",
		Badge:        "微信/支付宝个人免签",
		CheckoutMode: "qr_code",
		Fields: []FieldSpec{
			{Key: "appId", Label: "虎皮椒 AppID", Required: true, Placeholder: "201906120001"},
			{Key: "appSecret", Label: "虎皮椒 AppSecret", Required: true, Secret: true, Placeholder: "32位商户密钥"},
			{Key: "gateway", Label: "支付网关地址", Required: false, Default: defaultXunHuPayGateway, Placeholder: "https://api.xunhupay.com"},
			{Key: "checkoutMode", Label: "展示形态", Required: false, Default: "qr_code", Placeholder: "qr_code 或 redirect"},
		},
		SuccessResponse: NotificationHTTPResponse{Status: http.StatusOK, ContentType: "text/plain; charset=utf-8", Body: "success"},
		FailureResponse: NotificationHTTPResponse{Status: http.StatusBadRequest, ContentType: "text/plain; charset=utf-8", Body: "failure"},
	}
}

func (p *XunHuPayProvider) ValidateConfig(cfg Config) error {
	if strings.TrimSpace(cfg["appId"]) == "" {
		return errors.New("虎皮椒配置缺少 appId")
	}
	if strings.TrimSpace(cfg["appSecret"]) == "" {
		return errors.New("虎皮椒配置缺少 appSecret")
	}
	gw := FirstNonEmpty(cfg["gateway"], defaultXunHuPayGateway)
	if _, err := parseCleanGateway(gw, true); err != nil {
		return fmt.Errorf("虎皮椒网关地址无效: %w", err)
	}
	mode := FirstNonEmpty(cfg["checkoutMode"], "qr_code")
	if mode != "qr_code" && mode != "redirect" {
		return errors.New("虎皮椒 checkoutMode 必须是 qr_code 或 redirect")
	}
	return nil
}

// XunHuPayHash sorts non-empty parameters (excluding "hash") in ASCII order, joins k=v with '&',
// appends appSecret directly, and computes lowercase MD5 hex.
func XunHuPayHash(params map[string]string, appSecret string) string {
	keys := make([]string, 0, len(params))
	for k, v := range params {
		if k == "hash" || v == "" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+params[k])
	}
	return MD5Hex(strings.Join(parts, "&") + strings.TrimSpace(appSecret))
}

func (p *XunHuPayProvider) CreateOrder(ctx context.Context, cfg Config, req CreateOrderRequest) (CheckoutResult, error) {
	if err := p.ValidateConfig(cfg); err != nil {
		return CheckoutResult{}, err
	}
	if req.AmountFen <= 0 || req.MerchantOrderNo == "" || req.NotifyURL == "" {
		return CheckoutResult{}, errors.New("虎皮椒下单参数无效")
	}

	gw, _ := parseCleanGateway(FirstNonEmpty(cfg["gateway"], defaultXunHuPayGateway), true)
	title := strings.ReplaceAll(TruncateUTF8(FirstNonEmpty(req.Description, "积分充值"), 120), "%", "")

	params := map[string]string{
		"version":        "1.1",
		"appid":          strings.TrimSpace(cfg["appId"]),
		"trade_order_id": req.MerchantOrderNo,
		"total_fee":      FormatFenToYuan(req.AmountFen),
		"title":          title,
		"time":           strconv.FormatInt(p.now().Unix(), 10),
		"notify_url":     req.NotifyURL,
		"plugins":        "huahua-xunhupay",
		"nonce_str":      RandomHex(16),
	}
	if req.ReturnURL != "" {
		params["return_url"] = req.ReturnURL
		params["callback_url"] = req.ReturnURL
	}
	params["hash"] = XunHuPayHash(params, cfg["appSecret"])

	payload, err := json.Marshal(params)
	if err != nil {
		return CheckoutResult{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, gw+"/payment/do.html", bytes.NewReader(payload))
	if err != nil {
		return CheckoutResult{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json; charset=utf-8")

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return CheckoutResult{}, fmt.Errorf("虎皮椒网关请求失败: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return CheckoutResult{}, fmt.Errorf("读取虎皮椒响应失败: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return CheckoutResult{}, fmt.Errorf("虎皮椒网关返回 HTTP %d", resp.StatusCode)
	}

	parsedResp, err := ParseFormOrJSONParams(body)
	if err != nil {
		return CheckoutResult{}, fmt.Errorf("解析虎皮椒下单响应失败: %w", err)
	}
	flat := make(map[string]string, len(parsedResp))
	for k := range parsedResp {
		flat[k] = parsedResp.Get(k)
	}
	if respHash := strings.TrimSpace(flat["hash"]); respHash != "" {
		if !ConstantTimeHexEquals(respHash, XunHuPayHash(flat, cfg["appSecret"])) {
			return CheckoutResult{}, errors.New("虎皮椒下单响应签名校验失败")
		}
	}
	errCode := strings.TrimSpace(flat["errcode"])
	if errCode != "" && errCode != "0" {
		return CheckoutResult{}, fmt.Errorf("虎皮椒下单失败(errcode=%s): %s", errCode, FirstNonEmpty(flat["errmsg"], "未知错误"))
	}

	mode := FirstNonEmpty(cfg["checkoutMode"], "qr_code")
	urlQRCode := strings.TrimSpace(flat["url_qrcode"])
	payURL := strings.TrimSpace(flat["url"])
	qrImageURL := ""
	if isLikelyQRImageURL(urlQRCode) {
		qrImageURL = urlQRCode
	}

	var val string
	if qrImageURL != "" {
		// url_qrcode is a direct image URL; keep clickable pay URL as Value when available
		val = FirstNonEmpty(payURL, urlQRCode)
	} else if mode == "redirect" && payURL != "" {
		val = payURL
	} else {
		val = FirstNonEmpty(urlQRCode, payURL)
		if urlQRCode == "" && payURL != "" && mode == "qr_code" {
			mode = "redirect"
		}
	}
	if val == "" {
		return CheckoutResult{}, errors.New("虎皮椒未返回有效二维码或跳转地址")
	}

	expiresAt := req.ExpiresAt
	if expiresAt.IsZero() {
		expiresAt = p.now().Add(5 * time.Minute)
	}
	return CheckoutResult{
		Mode:       mode,
		Value:      val,
		QRImageURL: qrImageURL,
		ExpiresAt:  expiresAt,
	}, nil
}

func isLikelyQRImageURL(raw string) bool {
	u := strings.ToLower(strings.TrimSpace(raw))
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return false
	}
	base := u
	if idx := strings.IndexAny(base, "?#"); idx >= 0 {
		base = base[:idx]
	}
	for _, ext := range []string{".png", ".jpg", ".jpeg", ".webp", ".gif", ".svg"} {
		if strings.HasSuffix(base, ext) {
			return true
		}
	}
	return strings.Contains(u, "qrcode") || strings.Contains(u, "/qr/")
}

// QueryOrder queries XunHuPay order status via POST /payment/query.html with MD5 hash signing.
func (p *XunHuPayProvider) QueryOrder(ctx context.Context, cfg Config, req QueryOrderRequest) (OrderQueryResult, error) {
	if err := p.ValidateConfig(cfg); err != nil {
		return OrderQueryResult{}, err
	}
	orderNo := strings.TrimSpace(req.MerchantOrderNo)
	if orderNo == "" {
		return OrderQueryResult{}, errors.New("虎皮椒查单缺少 out_trade_order")
	}

	gw, _ := parseCleanGateway(FirstNonEmpty(cfg["gateway"], defaultXunHuPayGateway), true)
	params := map[string]string{
		"appid":           strings.TrimSpace(cfg["appId"]),
		"out_trade_order": orderNo,
		"time":            strconv.FormatInt(p.now().Unix(), 10),
		"nonce_str":       RandomHex(16),
	}
	if strings.TrimSpace(req.ProviderTradeNo) != "" {
		params["open_order_id"] = strings.TrimSpace(req.ProviderTradeNo)
	}
	params["hash"] = XunHuPayHash(params, cfg["appSecret"])

	payload, err := json.Marshal(params)
	if err != nil {
		return OrderQueryResult{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, gw+"/payment/query.html", bytes.NewReader(payload))
	if err != nil {
		return OrderQueryResult{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json; charset=utf-8")

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return OrderQueryResult{}, fmt.Errorf("虎皮椒主动查单请求失败: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return OrderQueryResult{}, fmt.Errorf("读取虎皮椒查单响应失败: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return OrderQueryResult{}, fmt.Errorf("虎皮椒查单返回 HTTP %d", resp.StatusCode)
	}

	var env map[string]json.RawMessage
	if err := json.Unmarshal(bytes.TrimPrefix(body, []byte("\xEF\xBB\xBF")), &env); err != nil {
		return OrderQueryResult{}, fmt.Errorf("解析虎皮椒查单响应失败: %w", err)
	}

	flat := make(map[string]string, len(env))
	for k, rawVal := range env {
		trimVal := strings.TrimSpace(string(rawVal))
		if trimVal == "" || trimVal == "null" || strings.HasPrefix(trimVal, "{") || strings.HasPrefix(trimVal, "[") {
			continue
		}
		flat[k] = strings.Trim(trimVal, `"`)
	}
	if respHash := strings.TrimSpace(flat["hash"]); respHash != "" {
		if !ConstantTimeHexEquals(respHash, XunHuPayHash(flat, cfg["appSecret"])) {
			return OrderQueryResult{}, errors.New("虎皮椒查单响应签名校验失败")
		}
	}

	errCode := strings.TrimSpace(flat["errcode"])
	if errCode != "" && errCode != "0" {
		return OrderQueryResult{}, fmt.Errorf("虎皮椒查单失败(errcode=%s): %s", errCode, FirstNonEmpty(flat["errmsg"], "未知错误"))
	}

	var dataObj struct {
		Status        string          `json:"status"`
		OpenOrderID   string          `json:"open_order_id"`
		TransactionID string          `json:"transaction_id"`
		TotalFee      json.RawMessage `json:"total_fee"`
		TotalAmount   json.RawMessage `json:"total_amount"`
		OutTradeOrder string          `json:"out_trade_order"`
		TradeOrderID  string          `json:"trade_order_id"`
	}
	if rawData, ok := env["data"]; ok && len(rawData) > 0 && strings.HasPrefix(strings.TrimSpace(string(rawData)), "{") {
		_ = json.Unmarshal(rawData, &dataObj)
	}

	status := strings.ToUpper(FirstNonEmpty(dataObj.Status, flat["status"]))
	tradeNo := FirstNonEmpty(dataObj.TransactionID, dataObj.OpenOrderID, flat["transaction_id"], flat["open_order_id"])
	feeStr := strings.Trim(strings.TrimSpace(string(dataObj.TotalFee)), `"`)
	if feeStr == "" || feeStr == "null" {
		feeStr = strings.Trim(strings.TrimSpace(string(dataObj.TotalAmount)), `"`)
	}
	if feeStr == "" || feeStr == "null" {
		feeStr = FirstNonEmpty(flat["total_fee"], flat["total_amount"])
	}

	var amountFen int64
	if feeStr != "" && feeStr != "null" {
		if parsedFen, pErr := ParseYuanToFen(feeStr); pErr == nil && parsedFen > 0 {
			amountFen = parsedFen
		}
	}

	paid := false
	closed := false
	switch status {
	case "OD":
		paid = true
		if tradeNo == "" {
			tradeNo = "XH-" + orderNo
		}
	case "CD", "CLOSED":
		closed = true
	}

	return OrderQueryResult{
		MerchantOrderNo: FirstNonEmpty(dataObj.OutTradeOrder, dataObj.TradeOrderID, orderNo),
		ProviderTradeNo: tradeNo,
		ProviderStatus:  FirstNonEmpty(status, "WP"),
		AmountFen:       amountFen,
		Currency:        "CNY",
		Paid:            paid,
		Closed:          closed,
		RawMessage:      flat["errmsg"],
	}, nil
}

func (p *XunHuPayProvider) VerifyNotification(_ context.Context, cfg Config, _ http.Header, rawBody []byte) (VerifiedNotification, error) {
	if err := p.ValidateConfig(cfg); err != nil {
		return VerifiedNotification{}, err
	}
	parsed, err := ParseFormOrJSONParams(rawBody)
	if err != nil {
		return VerifiedNotification{}, fmt.Errorf("解析虎皮椒异步通知失败: %w", err)
	}
	values := make(map[string]string, len(parsed))
	for k, items := range parsed {
		if len(items) != 1 {
			return VerifiedNotification{}, fmt.Errorf("虎皮椒异步通知存在重复参数: %s", k)
		}
		values[k] = items[0]
	}

	expectedHash := XunHuPayHash(values, cfg["appSecret"])
	if !ConstantTimeHexEquals(values["hash"], expectedHash) {
		return VerifiedNotification{}, errors.New("虎皮椒异步通知 hash 签名无效")
	}
	if strings.TrimSpace(values["appid"]) != strings.TrimSpace(cfg["appId"]) {
		return VerifiedNotification{}, errors.New("虎皮椒异步通知 appid 不匹配")
	}

	status := strings.TrimSpace(values["status"])
	if status != "OD" {
		return VerifiedNotification{}, fmt.Errorf("虎皮椒订单状态非已支付(OD): %s", status)
	}
	merchantOrderNo := FirstNonEmpty(values["trade_order_id"], values["out_trade_order"])
	if merchantOrderNo == "" {
		return VerifiedNotification{}, errors.New("虎皮椒异步通知缺少商户订单号")
	}
	totalFeeStr := strings.TrimSpace(values["total_fee"])
	totalAmtStr := strings.TrimSpace(values["total_amount"])
	amountFen, err := ParseYuanToFen(FirstNonEmpty(totalFeeStr, totalAmtStr))
	if err != nil || amountFen <= 0 {
		return VerifiedNotification{}, errors.New("虎皮椒异步通知金额无效")
	}
	if totalFeeStr != "" && totalAmtStr != "" {
		altFen, altErr := ParseYuanToFen(totalAmtStr)
		if altErr != nil || altFen != amountFen {
			return VerifiedNotification{}, errors.New("虎皮椒异步通知 total_fee 与 total_amount 不一致")
		}
	}
	tradeNo := FirstNonEmpty(values["transaction_id"], values["open_order_id"], "XH-"+merchantOrderNo)
	eventID := tradeNo + ":" + status + ":" + values["time"]
	return VerifiedNotification{
		EventID:         eventID,
		MerchantOrderNo: merchantOrderNo,
		ProviderTradeNo: tradeNo,
		ProviderStatus:  status,
		AmountFen:       amountFen,
		Currency:        "CNY",
		Paid:            true,
		PaidAt:          time.Now(),
	}, nil
}
