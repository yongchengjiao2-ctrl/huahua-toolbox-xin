package payment

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/membership"
)

type DiagnosticStep struct {
	Key        string `json:"key"`
	Name       string `json:"name"`
	Passed     bool   `json:"passed"`
	DurationMs int64  `json:"durationMs"`
	Detail     string `json:"detail,omitempty"`
	Error      string `json:"error,omitempty"`
}

type ChannelDiagnosticResult struct {
	ProviderID     string           `json:"providerId"`
	ProviderName   string           `json:"providerName"`
	Mode           string           `json:"mode"` // "live_config" | "crypto_drill"
	Passed         bool             `json:"passed"`
	Configured     bool             `json:"configured"`
	Enabled        bool             `json:"enabled"`
	CheckoutMode   string           `json:"checkoutMode,omitempty"`
	SamplePayURL   string           `json:"samplePayUrl,omitempty"`
	SampleShortURL string           `json:"sampleShortUrl,omitempty"`
	SampleQRSvg    string           `json:"sampleQrSvg,omitempty"`
	DurationMs     int64            `json:"durationMs"`
	Steps          []DiagnosticStep `json:"steps"`
	Summary        string           `json:"summary"`
	CheckedAt      time.Time        `json:"checkedAt"`
}

type DrillAllResult struct {
	OK            bool                      `json:"ok"`
	TotalChannels int                       `json:"totalChannels"`
	PassedCount   int                       `json:"passedCount"`
	DurationMs    int64                     `json:"durationMs"`
	Results       []ChannelDiagnosticResult `json:"results"`
	CheckedAt     time.Time                 `json:"checkedAt"`
}

// DiagnoseProvider runs either a live saved-config connectivity/integrity diagnostic (!runDrill)
// or a full end-to-end cryptographic protocol drill (runDrill == true) in an isolated ephemeral sandbox.
func (g *Gateway) DiagnoseProvider(ctx context.Context, providerID string, runDrill bool) (ChannelDiagnosticResult, error) {
	providerID = strings.TrimSpace(providerID)
	plugin, ok := g.providers[providerID]
	if !ok {
		return ChannelDiagnosticResult{}, fmt.Errorf("不支持的支付渠道: %s", providerID)
	}
	desc := plugin.Descriptor()

	g.mu.Lock()
	latestRec := g.latestConfigLocked(providerID)
	var savedCfg Config
	var decErr error
	if latestRec != nil {
		savedCfg, decErr = DecryptConfigMap(g.masterKey, providerID, latestRec.ConfigCipher)
	}
	g.mu.Unlock()

	if runDrill {
		res := g.runCryptographicDrill(ctx, providerID, desc)
		res.Configured = latestRec != nil
		res.Enabled = latestRec != nil && latestRec.Enabled
		return res, nil
	}

	return g.diagnoseLiveConfig(ctx, providerID, plugin, desc, latestRec, savedCfg, decErr), nil
}

// DrillAllFiveChannels concurrently executes the full 5-step real cryptographic wire-protocol drill
// across all 5 payment channels (WeChat Native v3, Alipay RSA2, Epay MD5, XunHuPay Hash, ZhiFuFM MD5).
func (g *Gateway) DrillAllFiveChannels(ctx context.Context) DrillAllResult {
	start := time.Now()
	results := make([]ChannelDiagnosticResult, len(g.providerList))
	var wg sync.WaitGroup
	for i, pid := range g.providerList {
		wg.Add(1)
		go func(idx int, providerID string) {
			defer wg.Done()
			res, err := g.DiagnoseProvider(ctx, providerID, true)
			if err != nil {
				results[idx] = ChannelDiagnosticResult{
					ProviderID: providerID,
					Mode:       "crypto_drill",
					Passed:     false,
					Summary:    err.Error(),
					CheckedAt:  time.Now(),
				}
				return
			}
			results[idx] = res
		}(i, pid)
	}
	wg.Wait()

	passed := 0
	for _, r := range results {
		if r.Passed {
			passed++
		}
	}
	return DrillAllResult{
		OK:            passed == len(results) && len(results) > 0,
		TotalChannels: len(results),
		PassedCount:   passed,
		DurationMs:    time.Since(start).Milliseconds(),
		Results:       results,
		CheckedAt:     time.Now(),
	}
}

func (g *Gateway) diagnoseLiveConfig(
	ctx context.Context,
	providerID string,
	plugin Provider,
	desc ProviderDescriptor,
	latestRec *ProviderConfigRecord,
	savedCfg Config,
	decErr error,
) ChannelDiagnosticResult {
	start := time.Now()
	res := ChannelDiagnosticResult{
		ProviderID:   providerID,
		ProviderName: desc.Name,
		Mode:         "live_config",
		Configured:   latestRec != nil,
		Enabled:      latestRec != nil && latestRec.Enabled,
		CheckoutMode: desc.CheckoutMode,
		CheckedAt:    time.Now(),
	}

	// Step 1: Config decrypt + ValidateConfig + cryptographic material check
	t1 := time.Now()
	step1 := DiagnosticStep{Key: "config_validate", Name: "密钥校验 & 签名生成"}
	if latestRec == nil {
		step1.Passed = false
		step1.Error = "渠道尚未配置密钥，请先填写并加密保存配置，或使用「一键全检演练」测试协议栈"
		step1.DurationMs = time.Since(t1).Milliseconds()
		res.Steps = append(res.Steps, step1)
		res.DurationMs = time.Since(start).Milliseconds()
		res.Summary = "未配置密钥"
		return res
	}
	if decErr != nil {
		step1.Passed = false
		step1.Error = "AES-256-GCM 密文解密失败: " + decErr.Error()
		step1.DurationMs = time.Since(t1).Milliseconds()
		res.Steps = append(res.Steps, step1)
		res.DurationMs = time.Since(start).Milliseconds()
		res.Summary = "密钥解密失败"
		return res
	}
	if err := plugin.ValidateConfig(savedCfg); err != nil {
		step1.Passed = false
		step1.Error = err.Error()
	} else if sigDetail, sErr := smokeCheckProviderCrypto(providerID, savedCfg); sErr != nil {
		step1.Passed = false
		step1.Error = sErr.Error()
	} else {
		step1.Passed = true
		step1.Detail = fmt.Sprintf("v%d 密文解密与校验通过 · %s", latestRec.Version, sigDetail)
	}
	step1.DurationMs = time.Since(t1).Milliseconds()
	res.Steps = append(res.Steps, step1)

	// Step 2: Gateway URL & TLS/TCP reachability (3s timeout)
	t2 := time.Now()
	step2 := DiagnosticStep{Key: "create_order", Name: "网关地址 & TLS 连通性"}
	gwURL := resolveProviderGatewayURL(providerID, savedCfg)
	if reachDetail, rErr := probeGatewayReachability(ctx, gwURL, 3*time.Second); rErr != nil {
		step2.Passed = false
		step2.Error = rErr.Error()
	} else {
		step2.Passed = true
		step2.Detail = reachDetail
	}
	step2.DurationMs = time.Since(t2).Milliseconds()
	res.Steps = append(res.Steps, step2)

	// Step 3: ISO/IEC 18004 QR SVG generation test
	t3 := time.Now()
	step3 := DiagnosticStep{Key: "qr_generate", Name: "标准二维码生成"}
	sampleShort := "https://pay.huahua.local/api/v1/payment/go/DIAG" + strings.ToUpper(RandomHex(4))
	svg := g.RenderQRCodeSVG(sampleShort, 200)
	if strings.HasPrefix(svg, "<svg") && strings.Contains(svg, "<path") {
		step3.Passed = true
		step3.Detail = fmt.Sprintf("ISO/IEC 18004 SVG 渲染成功 (%d bytes)", len(svg))
		res.SampleShortURL = sampleShort
		res.SampleQRSvg = svg
	} else {
		step3.Passed = false
		step3.Error = "QR SVG 渲染结果异常"
	}
	step3.DurationMs = time.Since(t3).Milliseconds()
	res.Steps = append(res.Steps, step3)

	// Step 4: Active OrderQuerier readiness
	t4 := time.Now()
	step4 := DiagnosticStep{Key: "query_order", Name: "主动查单能力"}
	if _, ok := plugin.(OrderQuerier); ok {
		step4.Passed = true
		step4.Detail = fmt.Sprintf("已实现真实上游 QueryOrder 主动查单协议 (%s)", gwURL)
	} else {
		step4.Passed = false
		step4.Error = "未实现 OrderQuerier 接口"
	}
	step4.DurationMs = time.Since(t4).Milliseconds()
	res.Steps = append(res.Steps, step4)

	// Step 5: Callback verification readiness
	t5 := time.Now()
	step5 := DiagnosticStep{Key: "callback_verify", Name: "异步回调验签就绪"}
	if latestRec.Enabled {
		step5.Passed = true
		step5.Detail = fmt.Sprintf("已启用 v%d 版本锁定验签与幂等防重放", latestRec.Version)
	} else {
		step5.Passed = false
		step5.Error = fmt.Sprintf("当前版本 v%d 处于停用状态，请开启「启用该充值渠道」开关", latestRec.Version)
	}
	step5.DurationMs = time.Since(t5).Milliseconds()
	res.Steps = append(res.Steps, step5)

	allPassed := true
	passedSteps := 0
	for _, st := range res.Steps {
		if st.Passed {
			passedSteps++
		} else {
			allPassed = false
		}
	}
	res.Passed = allPassed
	res.DurationMs = time.Since(start).Milliseconds()
	if allPassed {
		res.Summary = fmt.Sprintf("全部 %d 项真实配置与连通性检查通过", len(res.Steps))
	} else {
		res.Summary = fmt.Sprintf("通过 %d/%d 项检查，请排查失败步骤", passedSteps, len(res.Steps))
	}
	return res
}

func resolveProviderGatewayURL(providerID string, cfg Config) string {
	switch providerID {
	case ProviderWeChatNative:
		return FirstNonEmpty(cfg["gateway"], defaultWeChatGateway)
	case ProviderAlipay:
		return FirstNonEmpty(cfg["gateway"], defaultAlipayGateway)
	case ProviderEpay:
		return strings.TrimSpace(cfg["gateway"])
	case ProviderXunHuPay:
		return FirstNonEmpty(cfg["gateway"], defaultXunHuPayGateway)
	case ProviderZhiFuFM:
		return FirstNonEmpty(cfg["gateway"], defaultZhiFuFMGateway)
	default:
		return strings.TrimSpace(cfg["gateway"])
	}
}

func smokeCheckProviderCrypto(providerID string, cfg Config) (string, error) {
	switch providerID {
	case ProviderWeChatNative:
		hdr, err := BuildWeChatV3AuthHeader(cfg, http.MethodGet, "/v3/pay/transactions/out-trade-no/SMOKE?mchid="+cfg["mchId"], strconv.FormatInt(time.Now().Unix(), 10), RandomHex(8), nil)
		if err != nil {
			return "", err
		}
		if !strings.HasPrefix(hdr, "WECHATPAY2-SHA256-RSA2048 ") {
			return "", errors.New("微信 Authorization 头格式异常")
		}
		return "RSA2048 私钥签名 + 32字节 APIv3 密钥就绪", nil
	case ProviderAlipay:
		v := url.Values{"app_id": {cfg["appId"]}, "method": {"alipay.trade.query"}}
		if err := SignAlipayParams(cfg["merchantPrivateKey"], v); err != nil {
			return "", err
		}
		return fmt.Sprintf("RSA2 签名就绪 (productMode=%s)", FirstNonEmpty(cfg["productMode"], "precreate")), nil
	case ProviderEpay:
		ver := FirstNonEmpty(cfg["version"], "0")
		if ver == "1" {
			priv, err := ParseRSAPrivateKey(cfg["privateKey"])
			if err != nil {
				return "", err
			}
			if _, err := RSASHA256Sign(priv, []byte("smoke=1")); err != nil {
				return "", err
			}
			return "易支付 V2 RSA2 签名就绪", nil
		}
		_ = EpayMD5Sign(map[string]string{"pid": cfg["pid"], "out_trade_no": "SMOKE"}, cfg["key"])
		return fmt.Sprintf("易支付 V1 MD5 签名就绪 (apiMode=%s)", FirstNonEmpty(cfg["apiMode"], "submit")), nil
	case ProviderXunHuPay:
		_ = XunHuPayHash(map[string]string{"appid": cfg["appId"], "trade_order_id": "SMOKE"}, cfg["appSecret"])
		return "虎皮椒 Hash MD5 签名就绪", nil
	case ProviderZhiFuFM:
		_ = ZhiFuFMQuerySign(cfg["merchantNum"], "SMOKE", cfg["secretKey"])
		return "ZhiFuFM MD5 签名就绪", nil
	default:
		return "校验通过", nil
	}
}

func probeGatewayReachability(ctx context.Context, rawURL string, timeout time.Duration) (string, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" {
		return "", errors.New("支付网关 URL 格式无效")
	}
	host := u.Host
	if _, _, splitErr := net.SplitHostPort(host); splitErr != nil {
		if u.Scheme == "https" {
			host = net.JoinHostPort(u.Hostname(), "443")
		} else {
			host = net.JoinHostPort(u.Hostname(), "80")
		}
	}
	dialCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	start := time.Now()
	dialer := &net.Dialer{Timeout: timeout}
	conn, err := dialer.DialContext(dialCtx, "tcp", host)
	if err != nil {
		return "", fmt.Errorf("网关 %s TCP 建连失败: %v", host, err)
	}
	if u.Scheme == "https" {
		tlsConn := tls.Client(conn, &tls.Config{
			ServerName: u.Hostname(),
			MinVersion: tls.VersionTLS12,
		})
		_ = tlsConn.SetDeadline(time.Now().Add(timeout))
		if err := tlsConn.HandshakeContext(dialCtx); err != nil {
			_ = conn.Close()
			return "", fmt.Errorf("网关 %s TLS 握手失败: %v", host, err)
		}
		state := tlsConn.ConnectionState()
		_ = tlsConn.Close()
		return fmt.Sprintf("HTTPS %s 连通正常 (TLS 0x%x, %dms)", host, state.Version, time.Since(start).Milliseconds()), nil
	}
	_ = conn.Close()
	return fmt.Sprintf("HTTP %s 连通正常 (%dms)", host, time.Since(start).Milliseconds()), nil
}

func generateEphemeralRSA2048() (privPEM, pubPEM string, priv *rsa.PrivateKey, err error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return "", "", nil, err
	}
	privDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return "", "", nil, err
	}
	pubDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return "", "", nil, err
	}
	privBytes := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privDER})
	pubBytes := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER})
	return string(privBytes), string(pubBytes), key, nil
}

func (g *Gateway) runCryptographicDrill(ctx context.Context, providerID string, desc ProviderDescriptor) ChannelDiagnosticResult {
	start := time.Now()
	res := ChannelDiagnosticResult{
		ProviderID:   providerID,
		ProviderName: desc.Name,
		Mode:         "crypto_drill",
		CheckoutMode: desc.CheckoutMode,
		CheckedAt:    time.Now(),
	}

	tmpDir, err := os.MkdirTemp("", "hh-pay-drill-*")
	if err != nil {
		res.Summary = "创建隔离演练目录失败: " + err.Error()
		return res
	}
	defer os.RemoveAll(tmpDir)

	eng, err := membership.NewEngine(tmpDir)
	if err != nil {
		res.Summary = "初始化演练账本失败: " + err.Error()
		return res
	}
	eng.EnsureUserAccount("drill_user", "协议演练用户")

	switch providerID {
	case ProviderWeChatNative:
		g.drillWeChatNative(ctx, tmpDir, eng, &res)
	case ProviderAlipay:
		g.drillAlipay(ctx, tmpDir, eng, &res)
	case ProviderEpay:
		g.drillEpay(ctx, tmpDir, eng, &res)
	case ProviderXunHuPay:
		g.drillXunHuPay(ctx, tmpDir, eng, &res)
	case ProviderZhiFuFM:
		g.drillZhiFuFM(ctx, tmpDir, eng, &res)
	default:
		res.Summary = "不支持的演练渠道"
		return res
	}

	passedSteps := 0
	for _, st := range res.Steps {
		if st.Passed {
			passedSteps++
		}
	}
	res.Passed = len(res.Steps) == 5 && passedSteps == 5
	res.DurationMs = time.Since(start).Milliseconds()
	if res.Passed {
		res.Summary = fmt.Sprintf("全链路 5 步真实协议演练通过 (%dms)", res.DurationMs)
	} else {
		res.Summary = fmt.Sprintf("协议演练通过 %d/5 步", passedSteps)
	}
	return res
}

func (g *Gateway) drillWeChatNative(ctx context.Context, tmpDir string, eng *membership.Engine, res *ChannelDiagnosticResult) {
	t1 := time.Now()
	mchPrivPEM, mchPubPEM, _, err1 := generateEphemeralRSA2048()
	_, platPubPEM, platPriv, err2 := generateEphemeralRSA2048()
	if err1 != nil || err2 != nil {
		res.Steps = append(res.Steps, DiagnosticStep{Key: "config_validate", Name: "密钥校验 & 签名生成", Passed: false, Error: "生成临时 RSA-2048 密钥失败"})
		return
	}
	mchPub, _ := ParseRSAPublicKey(mchPubPEM)
	const (
		appID      = "wx_drill_20260001"
		mchID      = "1900099999"
		mchSerial  = "DRILL_MCH_SERIAL_01"
		platSerial = "PUB_KEY_ID_DRILL_WX_01"
		apiV3Key   = "drill_v3_key_0123456789abcdef012" // 32 bytes
	)

	var lastOrderNo string
	var lastAmountFen int64 = 3000
	var mu sync.Mutex

	signWXResp := func(w http.ResponseWriter, body []byte) {
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		nonce := RandomHex(12)
		sig, _ := RSASHA256Sign(platPriv, []byte(ts+"\n"+nonce+"\n"+string(body)+"\n"))
		w.Header().Set("Wechatpay-Timestamp", ts)
		w.Header().Set("Wechatpay-Nonce", nonce)
		w.Header().Set("Wechatpay-Serial", platSerial)
		w.Header().Set("Wechatpay-Signature", sig)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}
	verifyWXReq := func(r *http.Request, body []byte) error {
		authHdr := r.Header.Get("Authorization")
		if !strings.HasPrefix(authHdr, "WECHATPAY2-SHA256-RSA2048 ") {
			return errors.New("missing WECHATPAY2-SHA256-RSA2048")
		}
		kv := map[string]string{}
		for _, part := range strings.Split(strings.TrimPrefix(authHdr, "WECHATPAY2-SHA256-RSA2048 "), ",") {
			if idx := strings.Index(part, "="); idx > 0 {
				kv[strings.TrimSpace(part[:idx])] = strings.Trim(strings.TrimSpace(part[idx+1:]), `"`)
			}
		}
		msg := fmt.Sprintf("%s\n%s\n%s\n%s\n%s\n", r.Method, r.URL.RequestURI(), kv["timestamp"], kv["nonce_str"], string(body))
		return RSASHA256Verify(mchPub, []byte(msg), kv["signature"])
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if err := verifyWXReq(r, body); err != nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/v3/pay/transactions/native" {
			var reqObj struct {
				OutTradeNo string `json:"out_trade_no"`
				Amount     struct {
					Total int64 `json:"total"`
				} `json:"amount"`
			}
			_ = json.Unmarshal(body, &reqObj)
			mu.Lock()
			lastOrderNo = reqObj.OutTradeNo
			if reqObj.Amount.Total > 0 {
				lastAmountFen = reqObj.Amount.Total
			}
			mu.Unlock()
			respBody := []byte(fmt.Sprintf(`{"code_url":"weixin://wxpay/bizpayurl?pr=DRILLWX%s"}`, strings.ToUpper(RandomHex(4))))
			signWXResp(w, respBody)
			return
		}
		if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v3/pay/transactions/out-trade-no/") {
			orderNo := strings.TrimPrefix(r.URL.Path, "/v3/pay/transactions/out-trade-no/")
			mu.Lock()
			amt := lastAmountFen
			mu.Unlock()
			respBody, _ := json.Marshal(map[string]any{
				"appid":            appID,
				"mchid":            mchID,
				"out_trade_no":     orderNo,
				"transaction_id":   "420000DRILL" + strings.ToUpper(RandomHex(4)),
				"trade_type":       "NATIVE",
				"trade_state":      "SUCCESS",
				"trade_state_desc": "支付成功",
				"success_time":     time.Now().Format(time.RFC3339),
				"amount":           map[string]any{"total": amt, "currency": "CNY"},
			})
			signWXResp(w, respBody)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	gw, err := NewGateway(tmpDir, "server", eng, srv.Client())
	if err != nil {
		res.Steps = append(res.Steps, DiagnosticStep{Key: "config_validate", Name: "密钥校验 & 签名生成", Passed: false, Error: err.Error()})
		return
	}
	gw.SetQRGenerator(g.RenderQRCodeSVG)

	cfg := Config{
		"appId":                appID,
		"mchId":                mchID,
		"merchantSerialNo":     mchSerial,
		"merchantPrivateKey":   mchPrivPEM,
		"apiV3Key":             apiV3Key,
		"wechatPayPublicKeyId": platSerial,
		"wechatPayPublicKey":   platPubPEM,
		"gateway":              srv.URL,
	}
	if _, err := gw.SaveProviderConfig(ProviderWeChatNative, cfg, true, "drill"); err != nil {
		res.Steps = append(res.Steps, DiagnosticStep{Key: "config_validate", Name: "密钥校验 & 签名生成", Passed: false, DurationMs: time.Since(t1).Milliseconds(), Error: err.Error()})
		return
	}
	res.Steps = append(res.Steps, DiagnosticStep{
		Key:        "config_validate",
		Name:       "密钥校验 & 签名生成",
		Passed:     true,
		DurationMs: time.Since(t1).Milliseconds(),
		Detail:     "RSA-2048 + AEAD-AES-256-GCM 密钥与 WECHATPAY2 签名通过",
	})

	// Step 2: CreateOrder
	t2 := time.Now()
	outcome, err := gw.CreateOrderWithOptions(ctx, CreateOrderOptions{
		UserID:       "drill_user",
		ProductID:    "pack_30",
		ProviderID:   ProviderWeChatNative,
		PublicOrigin: "https://drill.huahua.local",
	})
	if err != nil || outcome == nil || !strings.HasPrefix(outcome.Order.PayCodeURL, "weixin://") {
		errMsg := "微信 Native 扫码下单失败"
		if err != nil {
			errMsg = err.Error()
		}
		res.Steps = append(res.Steps, DiagnosticStep{Key: "create_order", Name: "扫码下单", Passed: false, DurationMs: time.Since(t2).Milliseconds(), Error: errMsg})
		return
	}
	res.CheckoutMode = outcome.Order.CheckoutMode
	res.SamplePayURL = outcome.Order.PayCodeURL
	res.SampleShortURL = outcome.ScanShortURL
	res.Steps = append(res.Steps, DiagnosticStep{
		Key:        "create_order",
		Name:       "扫码下单",
		Passed:     true,
		DurationMs: time.Since(t2).Milliseconds(),
		Detail:     "已签发 code_url: " + outcome.Order.PayCodeURL,
	})

	// Step 3: QR SVG + Compact Short URL
	step3 := verifyDrillQRStep(outcome, res)
	res.Steps = append(res.Steps, step3)

	// Step 4: Active QueryOrder
	t4 := time.Now()
	wxProv := gw.providers[ProviderWeChatNative].(*WeChatNativeProvider)
	qRes, qErr := wxProv.QueryOrder(ctx, cfg, QueryOrderRequest{MerchantOrderNo: outcome.Order.MerchantOrderNo})
	if qErr != nil || !qRes.Paid || qRes.AmountFen != outcome.Order.AmountFen || qRes.ProviderTradeNo == "" {
		errMsg := "主动查单状态或金额校验未通过"
		if qErr != nil {
			errMsg = qErr.Error()
		}
		res.Steps = append(res.Steps, DiagnosticStep{Key: "query_order", Name: "主动查单轮询", Passed: false, DurationMs: time.Since(t4).Milliseconds(), Error: errMsg})
		return
	}
	res.Steps = append(res.Steps, DiagnosticStep{
		Key:        "query_order",
		Name:       "主动查单轮询",
		Passed:     true,
		DurationMs: time.Since(t4).Milliseconds(),
		Detail:     fmt.Sprintf("GET out-trade-no 验签通过 · 状态=%s 金额=%d分", qRes.ProviderStatus, qRes.AmountFen),
	})

	// Step 5: AEAD-AES-256-GCM Callback + Idempotent Replay
	t5 := time.Now()
	_ = lastOrderNo
	txPlain, _ := json.Marshal(map[string]any{
		"appid":          appID,
		"mchid":          mchID,
		"out_trade_no":   outcome.Order.MerchantOrderNo,
		"transaction_id": qRes.ProviderTradeNo,
		"trade_type":     "NATIVE",
		"trade_state":    "SUCCESS",
		"success_time":   time.Now().Format(time.RFC3339),
		"amount":         map[string]any{"total": outcome.Order.AmountFen, "currency": "CNY"},
	})
	nonce12 := "drillnonce12"
	wxCipher, encErr := EncryptWeChatResource(apiV3Key, nonce12, "transaction", txPlain)
	if encErr != nil {
		res.Steps = append(res.Steps, DiagnosticStep{Key: "callback_verify", Name: "异步回调验签与幂等入账", Passed: false, DurationMs: time.Since(t5).Milliseconds(), Error: encErr.Error()})
		return
	}
	envRaw, _ := json.Marshal(map[string]any{
		"id":            "EV-DRILL-WX-" + RandomHex(4),
		"event_type":    "TRANSACTION.SUCCESS",
		"resource_type": "encrypt-resource",
		"resource": map[string]string{
			"algorithm":       "AEAD_AES_256_GCM",
			"ciphertext":      wxCipher,
			"associated_data": "transaction",
			"nonce":           nonce12,
		},
	})
	tsNow := strconv.FormatInt(time.Now().Unix(), 10)
	cbNonce := RandomHex(10)
	cbSig, _ := RSASHA256Sign(platPriv, []byte(tsNow+"\n"+cbNonce+"\n"+string(envRaw)+"\n"))
	hdr := http.Header{}
	hdr.Set("Wechatpay-Timestamp", tsNow)
	hdr.Set("Wechatpay-Nonce", cbNonce)
	hdr.Set("Wechatpay-Serial", platSerial)
	hdr.Set("Wechatpay-Signature", cbSig)

	res.Steps = append(res.Steps, verifyDrillCallbackAndIdempotency(ctx, gw, eng, ProviderWeChatNative, outcome.Order.ID, hdr, envRaw, t5))
}

func (g *Gateway) drillAlipay(ctx context.Context, tmpDir string, eng *membership.Engine, res *ChannelDiagnosticResult) {
	t1 := time.Now()
	mchPrivPEM, mchPubPEM, _, err1 := generateEphemeralRSA2048()
	_, platPubPEM, platPriv, err2 := generateEphemeralRSA2048()
	if err1 != nil || err2 != nil {
		res.Steps = append(res.Steps, DiagnosticStep{Key: "config_validate", Name: "密钥校验 & 签名生成", Passed: false, Error: "生成临时 RSA-2048 密钥失败"})
		return
	}
	mchPub, _ := ParseRSAPublicKey(mchPubPEM)
	const (
		appID    = "2021008899001122"
		sellerID = "2088102146225135"
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		sig := r.PostForm.Get("sign")
		verifyVals := url.Values{}
		for k, v := range r.PostForm {
			if k == "sign" {
				continue
			}
			verifyVals[k] = append([]string(nil), v...)
		}
		if err := RSASHA256Verify(mchPub, []byte(CanonicalAlipayParams(verifyVals)), sig); err != nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		method := r.PostForm.Get("method")
		var biz map[string]any
		_ = json.Unmarshal([]byte(r.PostForm.Get("biz_content")), &biz)
		orderNo := fmt.Sprint(biz["out_trade_no"])

		if method == "alipay.trade.precreate" {
			respNode, _ := json.Marshal(map[string]any{
				"code":         "10000",
				"msg":          "Success",
				"out_trade_no": orderNo,
				"qr_code":      "https://qr.alipay.com/bax_drill_" + RandomHex(6),
			})
			respSig, _ := RSASHA256Sign(platPriv, respNode)
			out, _ := json.Marshal(map[string]any{
				"alipay_trade_precreate_response": json.RawMessage(respNode),
				"sign":                            respSig,
			})
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(out)
			return
		}
		if method == "alipay.trade.query" {
			respNode, _ := json.Marshal(map[string]any{
				"code":          "10000",
				"msg":           "Success",
				"out_trade_no":  orderNo,
				"trade_no":      "2026DRILLALI" + strings.ToUpper(RandomHex(4)),
				"trade_status":  "TRADE_SUCCESS",
				"total_amount":  "30.00",
				"send_pay_date": time.Now().Format("2006-01-02 15:04:05"),
			})
			respSig, _ := RSASHA256Sign(platPriv, respNode)
			out, _ := json.Marshal(map[string]any{
				"alipay_trade_query_response": json.RawMessage(respNode),
				"sign":                        respSig,
			})
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(out)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	gw, err := NewGateway(tmpDir, "server", eng, srv.Client())
	if err != nil {
		res.Steps = append(res.Steps, DiagnosticStep{Key: "config_validate", Name: "密钥校验 & 签名生成", Passed: false, Error: err.Error()})
		return
	}
	gw.SetQRGenerator(g.RenderQRCodeSVG)

	cfg := Config{
		"appId":              appID,
		"sellerId":           sellerID,
		"merchantPrivateKey": mchPrivPEM,
		"alipayPublicKey":    platPubPEM,
		"productMode":        "precreate",
		"gateway":            srv.URL + "/gateway.do",
	}
	if _, err := gw.SaveProviderConfig(ProviderAlipay, cfg, true, "drill"); err != nil {
		res.Steps = append(res.Steps, DiagnosticStep{Key: "config_validate", Name: "密钥校验 & 签名生成", Passed: false, DurationMs: time.Since(t1).Milliseconds(), Error: err.Error()})
		return
	}
	res.Steps = append(res.Steps, DiagnosticStep{
		Key:        "config_validate",
		Name:       "密钥校验 & 签名生成",
		Passed:     true,
		DurationMs: time.Since(t1).Milliseconds(),
		Detail:     "支付宝 RSA2 应用私钥与平台公钥校验通过 (当面付 precreate)",
	})

	t2 := time.Now()
	outcome, err := gw.CreateOrderWithOptions(ctx, CreateOrderOptions{
		UserID:       "drill_user",
		ProductID:    "pack_30",
		ProviderID:   ProviderAlipay,
		PublicOrigin: "https://drill.huahua.local",
	})
	if err != nil || outcome == nil || !strings.HasPrefix(outcome.Order.PayCodeURL, "https://qr.alipay.com/") {
		errMsg := "支付宝当面付扫码下单失败"
		if err != nil {
			errMsg = err.Error()
		}
		res.Steps = append(res.Steps, DiagnosticStep{Key: "create_order", Name: "扫码下单", Passed: false, DurationMs: time.Since(t2).Milliseconds(), Error: errMsg})
		return
	}
	res.CheckoutMode = outcome.Order.CheckoutMode
	res.SamplePayURL = outcome.Order.PayCodeURL
	res.SampleShortURL = outcome.ScanShortURL
	res.Steps = append(res.Steps, DiagnosticStep{
		Key:        "create_order",
		Name:       "扫码下单",
		Passed:     true,
		DurationMs: time.Since(t2).Milliseconds(),
		Detail:     "已签发 alipay.trade.precreate qr_code: " + outcome.Order.PayCodeURL,
	})

	res.Steps = append(res.Steps, verifyDrillQRStep(outcome, res))

	t4 := time.Now()
	aliProv := gw.providers[ProviderAlipay].(*AlipayProvider)
	qRes, qErr := aliProv.QueryOrder(ctx, cfg, QueryOrderRequest{MerchantOrderNo: outcome.Order.MerchantOrderNo})
	if qErr != nil || !qRes.Paid || qRes.AmountFen != outcome.Order.AmountFen || qRes.ProviderTradeNo == "" {
		errMsg := "支付宝主动查单失败"
		if qErr != nil {
			errMsg = qErr.Error()
		}
		res.Steps = append(res.Steps, DiagnosticStep{Key: "query_order", Name: "主动查单轮询", Passed: false, DurationMs: time.Since(t4).Milliseconds(), Error: errMsg})
		return
	}
	res.Steps = append(res.Steps, DiagnosticStep{
		Key:        "query_order",
		Name:       "主动查单轮询",
		Passed:     true,
		DurationMs: time.Since(t4).Milliseconds(),
		Detail:     fmt.Sprintf("alipay.trade.query RSA2 验签通过 · 状态=%s 金额=%d分", qRes.ProviderStatus, qRes.AmountFen),
	})

	t5 := time.Now()
	cbVals := url.Values{
		"notify_id":      {"ali_drill_" + RandomHex(4)},
		"app_id":         {appID},
		"seller_id":      {sellerID},
		"out_trade_no":   {outcome.Order.MerchantOrderNo},
		"trade_no":       {qRes.ProviderTradeNo},
		"trade_status":   {"TRADE_SUCCESS"},
		"total_amount":   {FormatFenToYuan(outcome.Order.AmountFen)},
		"receipt_amount": {FormatFenToYuan(outcome.Order.AmountFen)},
	}
	cbSig, _ := RSASHA256Sign(platPriv, []byte(CanonicalAlipayParams(cbVals)))
	cbVals.Set("sign", cbSig)
	cbVals.Set("sign_type", "RSA2")

	res.Steps = append(res.Steps, verifyDrillCallbackAndIdempotency(ctx, gw, eng, ProviderAlipay, outcome.Order.ID, nil, []byte(cbVals.Encode()), t5))
}

func (g *Gateway) drillEpay(ctx context.Context, tmpDir string, eng *membership.Engine, res *ChannelDiagnosticResult) {
	t1 := time.Now()
	const (
		epayPID = "10088"
		epayKey = "epay_drill_md5_secret_key_202601"
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/mapi.php" && r.Method == http.MethodPost {
			_ = r.ParseForm()
			vals := map[string]string{}
			for k := range r.PostForm {
				vals[k] = r.PostForm.Get(k)
			}
			if !ConstantTimeHexEquals(vals["sign"], EpayMD5Sign(vals, epayKey)) {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"code":-1,"msg":"bad sign"}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(fmt.Sprintf(`{"code":1,"qrcode":"weixin://wxpay/bizpayurl?pr=DRILLEPAY%s","type":%q}`, strings.ToUpper(RandomHex(4)), vals["type"])))
			return
		}
		if r.URL.Path == "/api.php" && r.Method == http.MethodGet {
			q := r.URL.Query()
			if q.Get("act") != "order" || q.Get("pid") != epayPID || q.Get("key") != epayKey {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			out, _ := json.Marshal(map[string]any{
				"code":         1,
				"msg":          "succ",
				"status":       1,
				"trade_no":     "EPDRILL" + strings.ToUpper(RandomHex(4)),
				"out_trade_no": q.Get("out_trade_no"),
				"money":        "30.00",
			})
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(out)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	gw, err := NewGateway(tmpDir, "server", eng, srv.Client())
	if err != nil {
		res.Steps = append(res.Steps, DiagnosticStep{Key: "config_validate", Name: "密钥校验 & 签名生成", Passed: false, Error: err.Error()})
		return
	}
	gw.SetQRGenerator(g.RenderQRCodeSVG)

	cfg := Config{
		"gateway":      srv.URL,
		"pid":          epayPID,
		"key":          epayKey,
		"payType":      "wxpay",
		"apiMode":      "mapi",
		"checkoutMode": "qr_code",
		"version":      "0",
	}
	if _, err := gw.SaveProviderConfig(ProviderEpay, cfg, true, "drill"); err != nil {
		res.Steps = append(res.Steps, DiagnosticStep{Key: "config_validate", Name: "密钥校验 & 签名生成", Passed: false, DurationMs: time.Since(t1).Milliseconds(), Error: err.Error()})
		return
	}
	res.Steps = append(res.Steps, DiagnosticStep{
		Key:        "config_validate",
		Name:       "密钥校验 & 签名生成",
		Passed:     true,
		DurationMs: time.Since(t1).Milliseconds(),
		Detail:     "易支付 V1 MD5 商户密钥与签名算法就绪",
	})

	t2 := time.Now()
	outcome, err := gw.CreateOrderWithOptions(ctx, CreateOrderOptions{
		UserID:       "drill_user",
		ProductID:    "pack_30",
		ProviderID:   ProviderEpay,
		SubPayType:   "wxpay",
		PublicOrigin: "https://drill.huahua.local",
	})
	if err != nil || outcome == nil || outcome.Order.PayCodeURL == "" {
		errMsg := "易支付 mapi 扫码下单失败"
		if err != nil {
			errMsg = err.Error()
		}
		res.Steps = append(res.Steps, DiagnosticStep{Key: "create_order", Name: "扫码下单", Passed: false, DurationMs: time.Since(t2).Milliseconds(), Error: errMsg})
		return
	}
	res.CheckoutMode = outcome.Order.CheckoutMode
	res.SamplePayURL = outcome.Order.PayCodeURL
	res.SampleShortURL = outcome.ScanShortURL
	res.Steps = append(res.Steps, DiagnosticStep{
		Key:        "create_order",
		Name:       "扫码下单",
		Passed:     true,
		DurationMs: time.Since(t2).Milliseconds(),
		Detail:     "mapi.php MD5 签名下单成功 (subPayType=wxpay)",
	})

	res.Steps = append(res.Steps, verifyDrillQRStep(outcome, res))

	t4 := time.Now()
	epProv := gw.providers[ProviderEpay].(*EpayProvider)
	qRes, qErr := epProv.QueryOrder(ctx, cfg, QueryOrderRequest{MerchantOrderNo: outcome.Order.MerchantOrderNo})
	if qErr != nil || !qRes.Paid || qRes.AmountFen != outcome.Order.AmountFen || qRes.ProviderTradeNo == "" {
		errMsg := "易支付主动查单失败"
		if qErr != nil {
			errMsg = qErr.Error()
		}
		res.Steps = append(res.Steps, DiagnosticStep{Key: "query_order", Name: "主动查单轮询", Passed: false, DurationMs: time.Since(t4).Milliseconds(), Error: errMsg})
		return
	}
	res.Steps = append(res.Steps, DiagnosticStep{
		Key:        "query_order",
		Name:       "主动查单轮询",
		Passed:     true,
		DurationMs: time.Since(t4).Milliseconds(),
		Detail:     fmt.Sprintf("api.php?act=order 查单通过 · 状态=%s 金额=%d分", qRes.ProviderStatus, qRes.AmountFen),
	})

	t5 := time.Now()
	cbMap := map[string]string{
		"pid":          epayPID,
		"trade_no":     qRes.ProviderTradeNo,
		"out_trade_no": outcome.Order.MerchantOrderNo,
		"type":         "wxpay",
		"name":         outcome.Order.ProductName,
		"money":        FormatFenToYuan(outcome.Order.AmountFen),
		"trade_status": "TRADE_SUCCESS",
	}
	cbForm := url.Values{}
	for k, v := range cbMap {
		cbForm.Set(k, v)
	}
	cbForm.Set("sign", EpayMD5Sign(cbMap, epayKey))
	cbForm.Set("sign_type", "MD5")

	res.Steps = append(res.Steps, verifyDrillCallbackAndIdempotency(ctx, gw, eng, ProviderEpay, outcome.Order.ID, nil, []byte(cbForm.Encode()), t5))
}

func (g *Gateway) drillXunHuPay(ctx context.Context, tmpDir string, eng *membership.Engine, res *ChannelDiagnosticResult) {
	t1 := time.Now()
	const (
		xhAppID  = "xh_drill_202601"
		xhSecret = "xunhupay_drill_secret_8888888888"
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		parsed, _ := ParseFormOrJSONParams(raw)
		vals := map[string]string{}
		for k := range parsed {
			vals[k] = parsed.Get(k)
		}
		if !ConstantTimeHexEquals(vals["hash"], XunHuPayHash(vals, xhSecret)) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"errcode":500,"errmsg":"invalid hash"}`))
			return
		}
		if r.URL.Path == "/payment/do.html" {
			respMap := map[string]string{
				"errcode":    "0",
				"errmsg":     "success!",
				"url_qrcode": "https://api.xunhupay.com/qr/drill_" + RandomHex(4) + ".png",
				"url":        "https://api.xunhupay.com/pay/drill_" + RandomHex(4),
			}
			respMap["hash"] = XunHuPayHash(respMap, xhSecret)
			out, _ := json.Marshal(respMap)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(out)
			return
		}
		if r.URL.Path == "/payment/query.html" {
			out, _ := json.Marshal(map[string]any{
				"errcode": 0,
				"errmsg":  "success!",
				"data": map[string]any{
					"status":          "OD",
					"open_order_id":   "XHOPEN" + strings.ToUpper(RandomHex(4)),
					"transaction_id":  "XHTX" + strings.ToUpper(RandomHex(4)),
					"out_trade_order": vals["out_trade_order"],
					"total_fee":       "30.00",
				},
			})
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(out)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	gw, err := NewGateway(tmpDir, "server", eng, srv.Client())
	if err != nil {
		res.Steps = append(res.Steps, DiagnosticStep{Key: "config_validate", Name: "密钥校验 & 签名生成", Passed: false, Error: err.Error()})
		return
	}
	gw.SetQRGenerator(g.RenderQRCodeSVG)

	cfg := Config{
		"appId":        xhAppID,
		"appSecret":    xhSecret,
		"gateway":      srv.URL,
		"checkoutMode": "qr_code",
	}
	if _, err := gw.SaveProviderConfig(ProviderXunHuPay, cfg, true, "drill"); err != nil {
		res.Steps = append(res.Steps, DiagnosticStep{Key: "config_validate", Name: "密钥校验 & 签名生成", Passed: false, DurationMs: time.Since(t1).Milliseconds(), Error: err.Error()})
		return
	}
	res.Steps = append(res.Steps, DiagnosticStep{
		Key:        "config_validate",
		Name:       "密钥校验 & 签名生成",
		Passed:     true,
		DurationMs: time.Since(t1).Milliseconds(),
		Detail:     "虎皮椒 AppID + AppSecret Hash 签名校验通过",
	})

	t2 := time.Now()
	outcome, err := gw.CreateOrderWithOptions(ctx, CreateOrderOptions{
		UserID:       "drill_user",
		ProductID:    "pack_30",
		ProviderID:   ProviderXunHuPay,
		PublicOrigin: "https://drill.huahua.local",
	})
	if err != nil || outcome == nil || outcome.ScanTask == nil || outcome.ScanTask.QRImageURL == "" {
		errMsg := "虎皮椒扫码下单失败或未识别 url_qrcode 图像地址"
		if err != nil {
			errMsg = err.Error()
		}
		res.Steps = append(res.Steps, DiagnosticStep{Key: "create_order", Name: "扫码下单", Passed: false, DurationMs: time.Since(t2).Milliseconds(), Error: errMsg})
		return
	}
	res.CheckoutMode = outcome.Order.CheckoutMode
	res.SamplePayURL = outcome.Order.PayCodeURL
	res.SampleShortURL = outcome.ScanShortURL
	res.Steps = append(res.Steps, DiagnosticStep{
		Key:        "create_order",
		Name:       "扫码下单",
		Passed:     true,
		DurationMs: time.Since(t2).Milliseconds(),
		Detail:     "do.html 双向 Hash 验签通过 · 已识别 url_qrcode + url",
	})

	res.Steps = append(res.Steps, verifyDrillQRStep(outcome, res))

	t4 := time.Now()
	xhProv := gw.providers[ProviderXunHuPay].(*XunHuPayProvider)
	qRes, qErr := xhProv.QueryOrder(ctx, cfg, QueryOrderRequest{MerchantOrderNo: outcome.Order.MerchantOrderNo})
	if qErr != nil || !qRes.Paid || qRes.ProviderStatus != "OD" || qRes.ProviderTradeNo == "" {
		errMsg := "虎皮椒主动查单失败"
		if qErr != nil {
			errMsg = qErr.Error()
		}
		res.Steps = append(res.Steps, DiagnosticStep{Key: "query_order", Name: "主动查单轮询", Passed: false, DurationMs: time.Since(t4).Milliseconds(), Error: errMsg})
		return
	}
	res.Steps = append(res.Steps, DiagnosticStep{
		Key:        "query_order",
		Name:       "主动查单轮询",
		Passed:     true,
		DurationMs: time.Since(t4).Milliseconds(),
		Detail:     fmt.Sprintf("query.html 查单通过 · 状态=%s 流水=%s", qRes.ProviderStatus, qRes.ProviderTradeNo),
	})

	t5 := time.Now()
	cbMap := map[string]string{
		"appid":          xhAppID,
		"trade_order_id": outcome.Order.MerchantOrderNo,
		"total_fee":      FormatFenToYuan(outcome.Order.AmountFen),
		"transaction_id": qRes.ProviderTradeNo,
		"status":         "OD",
		"time":           strconv.FormatInt(time.Now().Unix(), 10),
		"nonce_str":      RandomHex(8),
	}
	cbMap["hash"] = XunHuPayHash(cbMap, xhSecret)
	cbJSON, _ := json.Marshal(cbMap)

	res.Steps = append(res.Steps, verifyDrillCallbackAndIdempotency(ctx, gw, eng, ProviderXunHuPay, outcome.Order.ID, nil, cbJSON, t5))
}

func (g *Gateway) drillZhiFuFM(ctx context.Context, tmpDir string, eng *membership.Engine, res *ChannelDiagnosticResult) {
	t1 := time.Now()
	const (
		zfMch    = "ZF_DRILL_01"
		zfSecret = "zhifufm_drill_secret_7777777777"
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/startOrder" && r.Method == http.MethodPost {
			_ = r.ParseForm()
			wantSign := ZhiFuFMOrderSign(
				r.PostForm.Get("merchantNum"),
				r.PostForm.Get("orderNo"),
				r.PostForm.Get("amount"),
				r.PostForm.Get("notifyUrl"),
				zfSecret,
			)
			if !ConstantTimeHexEquals(r.PostForm.Get("sign"), wantSign) {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"success":false,"code":400,"msg":"bad sign"}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(fmt.Sprintf(`{"success":true,"code":200,"data":{"id":"ZFDRILL","payUrl":"https://zhifufm.test/cashier/DRILL_%s"}}`, strings.ToUpper(RandomHex(4)))))
			return
		}
		if r.URL.Path == "/getOrder" && r.Method == http.MethodGet {
			q := r.URL.Query()
			wantSign := ZhiFuFMQuerySign(q.Get("merchantNum"), q.Get("orderNo"), zfSecret)
			if !ConstantTimeHexEquals(q.Get("sign"), wantSign) {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"success":false,"code":400,"msg":"bad query sign"}`))
				return
			}
			out, _ := json.Marshal(map[string]any{
				"success": true,
				"code":    200,
				"msg":     "ok",
				"data": map[string]any{
					"orderNo":         q.Get("orderNo"),
					"platformOrderNo": "ZFPLAT" + strings.ToUpper(RandomHex(4)),
					"state":           "1",
					"amount":          "30.00",
					"actualPayAmount": "30.00",
				},
			})
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(out)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	gw, err := NewGateway(tmpDir, "server", eng, srv.Client())
	if err != nil {
		res.Steps = append(res.Steps, DiagnosticStep{Key: "config_validate", Name: "密钥校验 & 签名生成", Passed: false, Error: err.Error()})
		return
	}
	gw.SetQRGenerator(g.RenderQRCodeSVG)

	cfg := Config{
		"merchantNum":  zfMch,
		"secretKey":    zfSecret,
		"gateway":      srv.URL,
		"payType":      "wechat",
		"checkoutMode": "qr_code",
	}
	if _, err := gw.SaveProviderConfig(ProviderZhiFuFM, cfg, true, "drill"); err != nil {
		res.Steps = append(res.Steps, DiagnosticStep{Key: "config_validate", Name: "密钥校验 & 签名生成", Passed: false, DurationMs: time.Since(t1).Milliseconds(), Error: err.Error()})
		return
	}
	res.Steps = append(res.Steps, DiagnosticStep{
		Key:        "config_validate",
		Name:       "密钥校验 & 签名生成",
		Passed:     true,
		DurationMs: time.Since(t1).Milliseconds(),
		Detail:     "ZhiFuFM merchantNum + secretKey MD5 签名校验通过",
	})

	t2 := time.Now()
	outcome, err := gw.CreateOrderWithOptions(ctx, CreateOrderOptions{
		UserID:       "drill_user",
		ProductID:    "pack_30",
		ProviderID:   ProviderZhiFuFM,
		SubPayType:   "wechat",
		PublicOrigin: "https://drill.huahua.local",
	})
	if err != nil || outcome == nil || outcome.Order.PayCodeURL == "" {
		errMsg := "ZhiFuFM startOrder 扫码下单失败"
		if err != nil {
			errMsg = err.Error()
		}
		res.Steps = append(res.Steps, DiagnosticStep{Key: "create_order", Name: "扫码下单", Passed: false, DurationMs: time.Since(t2).Milliseconds(), Error: errMsg})
		return
	}
	res.CheckoutMode = outcome.Order.CheckoutMode
	res.SamplePayURL = outcome.Order.PayCodeURL
	res.SampleShortURL = outcome.ScanShortURL
	res.Steps = append(res.Steps, DiagnosticStep{
		Key:        "create_order",
		Name:       "扫码下单",
		Passed:     true,
		DurationMs: time.Since(t2).Milliseconds(),
		Detail:     "startOrder MD5 签名下单成功 (payType=wechat)",
	})

	res.Steps = append(res.Steps, verifyDrillQRStep(outcome, res))

	t4 := time.Now()
	zfProv := gw.providers[ProviderZhiFuFM].(*ZhiFuFMProvider)
	qRes, qErr := zfProv.QueryOrder(ctx, cfg, QueryOrderRequest{MerchantOrderNo: outcome.Order.MerchantOrderNo})
	if qErr != nil || !qRes.Paid || qRes.AmountFen != outcome.Order.AmountFen || qRes.ProviderTradeNo == "" {
		errMsg := "ZhiFuFM 主动查单失败"
		if qErr != nil {
			errMsg = qErr.Error()
		}
		res.Steps = append(res.Steps, DiagnosticStep{Key: "query_order", Name: "主动查单轮询", Passed: false, DurationMs: time.Since(t4).Milliseconds(), Error: errMsg})
		return
	}
	res.Steps = append(res.Steps, DiagnosticStep{
		Key:        "query_order",
		Name:       "主动查单轮询",
		Passed:     true,
		DurationMs: time.Since(t4).Milliseconds(),
		Detail:     fmt.Sprintf("getOrder 查单通过 · state=%s 金额=%d分", qRes.ProviderStatus, qRes.AmountFen),
	})

	t5 := time.Now()
	amtStr := FormatFenToYuan(outcome.Order.AmountFen)
	cbForm := url.Values{
		"state":           {"1"},
		"merchantNum":     {zfMch},
		"orderNo":         {outcome.Order.MerchantOrderNo},
		"amount":          {amtStr},
		"actualPayAmount": {amtStr},
		"platformOrderNo": {qRes.ProviderTradeNo},
	}
	cbForm.Set("sign", ZhiFuFMNotifySign("1", zfMch, outcome.Order.MerchantOrderNo, amtStr, zfSecret))

	res.Steps = append(res.Steps, verifyDrillCallbackAndIdempotency(ctx, gw, eng, ProviderZhiFuFM, outcome.Order.ID, nil, []byte(cbForm.Encode()), t5))
}

func verifyDrillQRStep(outcome *CreateOrderOutcome, res *ChannelDiagnosticResult) DiagnosticStep {
	t3 := time.Now()
	if outcome == nil || outcome.ScanTask == nil {
		return DiagnosticStep{Key: "qr_generate", Name: "标准二维码生成", Passed: false, DurationMs: time.Since(t3).Milliseconds(), Error: "ScanTask 未生成"}
	}
	svg := outcome.QRSvg
	qrLen := len([]byte(outcome.ScanTask.QRContent))
	hasShort := strings.Contains(outcome.ScanShortURL, "/api/v1/payment/go/")
	if !strings.HasPrefix(svg, "<svg") || !strings.Contains(svg, "<path") || qrLen == 0 || qrLen > 420 || !hasShort {
		return DiagnosticStep{
			Key:        "qr_generate",
			Name:       "标准二维码生成",
			Passed:     false,
			DurationMs: time.Since(t3).Milliseconds(),
			Error:      fmt.Sprintf("二维码校验失败 (svgLen=%d, payloadBytes=%d, shortURL=%v)", len(svg), qrLen, hasShort),
		}
	}
	res.SampleQRSvg = svg
	return DiagnosticStep{
		Key:        "qr_generate",
		Name:       "标准二维码生成",
		Passed:     true,
		DurationMs: time.Since(t3).Milliseconds(),
		Detail:     fmt.Sprintf("ISO/IEC 18004 SVG 已生成 · 载荷 %d 字节 + 短链 /payment/go/", qrLen),
	}
}

func verifyDrillCallbackAndIdempotency(
	ctx context.Context,
	gw *Gateway,
	eng *membership.Engine,
	providerID string,
	orderID string,
	headers http.Header,
	rawBody []byte,
	started time.Time,
) DiagnosticStep {
	step := DiagnosticStep{Key: "callback_verify", Name: "异步回调验签与幂等入账"}
	beforeSt, _, _, _ := eng.GetState("drill_user")
	beforeMicros := beforeSt.TopupAvailableMicros

	resp1, rec1, err1 := gw.HandleCallback(ctx, providerID, headers, rawBody)
	if err1 != nil || resp1.Status != http.StatusOK || rec1 == nil || rec1.Status != "processed" {
		errMsg := "首次异步回调验签入账失败"
		if err1 != nil {
			errMsg = err1.Error()
		}
		step.Passed = false
		step.Error = errMsg
		step.DurationMs = time.Since(started).Milliseconds()
		return step
	}
	midSt, _, _, _ := eng.GetState("drill_user")
	delta1 := midSt.TopupAvailableMicros - beforeMicros

	// Replay exact same signed callback to verify strict idempotency (ZERO double credit!)
	resp2, rec2, err2 := gw.HandleCallback(ctx, providerID, headers, rawBody)
	afterSt, _, _, _ := eng.GetState("drill_user")
	if err2 != nil || resp2.Status != http.StatusOK || rec2 == nil || rec2.Status != "duplicate" || afterSt.TopupAvailableMicros != midSt.TopupAvailableMicros {
		step.Passed = false
		step.Error = "重复回调幂等防重放校验失败"
		step.DurationMs = time.Since(started).Milliseconds()
		return step
	}

	task, ok := gw.GetScanTask(orderID)
	if !ok || task.Status != ScanStatusCredited {
		step.Passed = false
		step.Error = "入账后 ScanTask 状态未同步为 credited"
		step.DurationMs = time.Since(started).Milliseconds()
		return step
	}

	step.Passed = true
	step.DurationMs = time.Since(started).Milliseconds()
	step.Detail = fmt.Sprintf("验签入账 +%d 积分，重复重放已拦截 (duplicate)，ScanTask 已同步 credited", delta1/membership.MicrocreditScale)
	return step
}
