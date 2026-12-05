package payment

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/membership"
)

func generateTestRSAKeyPairPEM(t *testing.T) (privPEM string, pubPEM string, priv *rsa.PrivateKey) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa.GenerateKey failed: %v", err)
	}
	privDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("MarshalPKCS8PrivateKey failed: %v", err)
	}
	pubDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatalf("MarshalPKIXPublicKey failed: %v", err)
	}
	privBytes := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privDER})
	pubBytes := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER})
	return string(privBytes), string(pubBytes), key
}

func TestAESGCMConfigEncryptionAndServerSandboxGuard(t *testing.T) {
	dir := t.TempDir()
	eng, err := membership.NewEngine(dir)
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}
	gw, err := NewGateway(dir, "server", eng, nil)
	if err != nil {
		t.Fatalf("NewGateway failed: %v", err)
	}

	// 1. Server mode must forbid local_sandbox by default!
	if gw.IsSandboxAllowed() {
		t.Fatalf("expected sandbox to be disabled by default in --mode server")
	}
	if _, err := gw.CreateOrder(context.Background(), "usr_1", "pack_30", ProviderLocalSandbox, "https://pay.test"); err == nil {
		t.Fatalf("expected CreateOrder(local_sandbox) to fail in server mode")
	}
	rawOrd, _ := eng.CreateRechargeOrder("usr_1", "pack_30", ProviderEpay)
	if _, _, err := gw.ConfirmLocalSandbox(rawOrd.ID, true); err == nil {
		t.Fatalf("expected ConfirmLocalSandbox to reject unsigned confirm in server mode")
	}

	// 2. AES-256-GCM encryption & tamper detection
	cipherText, digest, err := EncryptConfigMap(gw.masterKey, ProviderEpay, Config{"gateway": "https://epay.test", "pid": "1001", "key": "SuperSecretKey999"})
	if err != nil || digest == "" || strings.Contains(cipherText, "SuperSecretKey999") {
		t.Fatalf("EncryptConfigMap failed or leaked plaintext: err=%v cipher=%s", err, cipherText)
	}
	// Wrong AAD (different providerID) must fail GCM authentication!
	if _, err := DecryptConfigMap(gw.masterKey, ProviderXunHuPay, cipherText); err == nil {
		t.Fatalf("expected AAD mismatch to fail AES-256-GCM authentication")
	}
	// Bit-flip tamper in ciphertext must fail GCM authentication!
	tampered := cipherText[:len(cipherText)-4] + "AAAA"
	if _, err := DecryptConfigMap(gw.masterKey, ProviderEpay, tampered); err == nil {
		t.Fatalf("expected tampered ciphertext to fail AES-256-GCM decryption")
	}
}

func TestFiveRealPaymentProvidersEndToEnd(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	eng, err := membership.NewEngine(dir)
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}

	mchPrivPEM, mchPubPEM, _ := generateTestRSAKeyPairPEM(t)
	platPrivPEM, platPubPEM, platPrivKey := generateTestRSAKeyPairPEM(t)
	_ = mchPubPEM
	_ = platPrivPEM

	const (
		epaySecretV1  = "epay_secret_v1_abcdef123456"
		epaySecretV2  = "epay_secret_v2_rotated99999"
		xunhuSecret   = "xunhu_secret_8888888888888888"
		zhifufmSecret = "zhifufm_secret_777777777777"
		wechatV3Key   = "0123456789abcdef0123456789abcdef" // 32 bytes
		wechatSerial  = "PUB_KEY_ID_WX_TEST_2026"
	)

	// Mock upstream payment gateways that strictly verify our outbound request signatures!
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/epay/mapi.php":
			_ = r.ParseForm()
			vals := map[string]string{}
			for k := range r.PostForm {
				vals[k] = r.PostForm.Get(k)
			}
			// Accept either v1 or v2 secret depending on test stage
			if vals["sign"] != EpayMD5Sign(vals, epaySecretV1) && vals["sign"] != EpayMD5Sign(vals, epaySecretV2) {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"code":-1,"msg":"invalid epay request sign"}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":1,"qrcode":"weixin://wxpay/bizpayurl?pr=EPAYQR01"}`))

		case "/xunhupay/payment/do.html":
			raw, _ := io.ReadAll(r.Body)
			parsed, _ := ParseFormOrJSONParams(raw)
			vals := map[string]string{}
			for k := range parsed {
				vals[k] = parsed.Get(k)
			}
			if !ConstantTimeHexEquals(vals["hash"], XunHuPayHash(vals, xunhuSecret)) {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"errcode":500,"errmsg":"invalid xunhupay hash"}`))
				return
			}
			respMap := map[string]string{
				"errcode":    "0",
				"errmsg":     "success!",
				"url_qrcode": "https://api.xunhupay.com/qr/test_xh_qr.png",
				"url":        "https://api.xunhupay.com/pay/redirect_xh",
			}
			respMap["hash"] = XunHuPayHash(respMap, xunhuSecret)
			out, _ := json.Marshal(respMap)
			_, _ = w.Write(out)

		case "/zhifufm/startOrder":
			_ = r.ParseForm()
			wantSign := ZhiFuFMOrderSign(
				r.PostForm.Get("merchantNum"),
				r.PostForm.Get("orderNo"),
				r.PostForm.Get("amount"),
				r.PostForm.Get("notifyUrl"),
				zhifufmSecret,
			)
			if !ConstantTimeHexEquals(r.PostForm.Get("sign"), wantSign) {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"success":false,"code":400,"msg":"bad sign"}`))
				return
			}
			_, _ = w.Write([]byte(`{"success":true,"code":200,"data":{"id":"ZF99","payUrl":"https://zhifufm.test/cashier/ZF99"}}`))

		case "/v3/pay/transactions/native":
			authHdr := r.Header.Get("Authorization")
			if !strings.HasPrefix(authHdr, "WECHATPAY2-SHA256-RSA2048 ") {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			// Verify merchant's WECHATPAY2-SHA256-RSA2048 request signature!
			bodyBytes, _ := io.ReadAll(r.Body)
			var kv = map[string]string{}
			for _, part := range strings.Split(strings.TrimPrefix(authHdr, "WECHATPAY2-SHA256-RSA2048 "), ",") {
				idx := strings.Index(part, "=")
				if idx > 0 {
					kv[strings.TrimSpace(part[:idx])] = strings.Trim(strings.TrimSpace(part[idx+1:]), `"`)
				}
			}
			mchPub, _ := ParseRSAPublicKey(mchPubPEM)
			msg := fmt.Sprintf("POST\n%s\n%s\n%s\n%s\n", r.URL.RequestURI(), kv["timestamp"], kv["nonce_str"], string(bodyBytes))
			if err := RSASHA256Verify(mchPub, []byte(msg), kv["signature"]); err != nil {
				t.Errorf("WeChat mock server failed to verify merchant request signature: %v", err)
				w.WriteHeader(http.StatusUnauthorized)
				return
			}

			respBody := []byte(`{"code_url":"weixin://wxpay/bizpayurl?pr=WXNATIVE_V3_001"}`)
			ts := strconv.FormatInt(time.Now().Unix(), 10)
			nonce := "wxrespnonce12345"
			respSig, _ := RSASHA256Sign(platPrivKey, []byte(ts+"\n"+nonce+"\n"+string(respBody)+"\n"))
			w.Header().Set("Wechatpay-Timestamp", ts)
			w.Header().Set("Wechatpay-Nonce", nonce)
			w.Header().Set("Wechatpay-Serial", wechatSerial)
			w.Header().Set("Wechatpay-Signature", respSig)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(respBody)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()

	gw, err := NewGateway(dir, "server", eng, upstream.Client())
	if err != nil {
		t.Fatalf("NewGateway failed: %v", err)
	}
	eng.EnsureUserAccount("user_pay", "付费测试员") // Starts with 100 sub points, 0 topup points

	// =========================================================================
	// Channel 1: Epay (with Version Pinning + Key Rotation + Replay + Amount Mismatch!)
	// =========================================================================
	view1, err := gw.SaveProviderConfig(ProviderEpay, Config{
		"gateway":      upstream.URL + "/epay",
		"pid":          "10088",
		"key":          epaySecretV1,
		"apiMode":      "mapi",
		"checkoutMode": "qr_code",
	}, true, "admin")
	if err != nil || view1.Version != 1 {
		t.Fatalf("SaveProviderConfig epay v1 failed: err=%v view=%+v", err, view1)
	}

	ordEpay, err := gw.CreateOrder(ctx, "user_pay", "pack_30", ProviderEpay, "https://studio.example.com")
	if err != nil {
		t.Fatalf("CreateOrder epay failed: %v", err)
	}
	if ordEpay.ProviderConfigVersion != 1 || ordEpay.PayCodeURL != "weixin://wxpay/bizpayurl?pr=EPAYQR01" {
		t.Fatalf("unexpected epay order checkout: %+v", ordEpay)
	}

	// Rotate Epay key to v2 BEFORE v1 order's callback arrives!
	view2, err := gw.SaveProviderConfig(ProviderEpay, Config{
		"gateway": upstream.URL + "/epay",
		"pid":     "10088",
		"key":     epaySecretV2,
		"apiMode": "submit",
	}, true, "admin")
	if err != nil || view2.Version != 2 {
		t.Fatalf("SaveProviderConfig epay v2 failed: err=%v", err)
	}

	// 1a. Tampered signature must be rejected
	epayCbParams := map[string]string{
		"pid":          "10088",
		"trade_no":     "EP20261205001",
		"out_trade_no": ordEpay.MerchantOrderNo,
		"type":         "alipay",
		"name":         ordEpay.ProductName,
		"money":        "30.00",
		"trade_status": "TRADE_SUCCESS",
	}
	badForm := url.Values{}
	for k, v := range epayCbParams {
		badForm.Set(k, v)
	}
	badForm.Set("sign", "deadbeefdeadbeefdeadbeefdeadbeef")
	badForm.Set("sign_type", "MD5")
	if resp, _, err := gw.HandleCallback(ctx, ProviderEpay, nil, []byte(badForm.Encode())); err == nil || resp.Status != 400 {
		t.Fatalf("expected tampered epay sign to fail with 400, got resp=%+v err=%v", resp, err)
	}

	// 1b. Amount mismatch (signed validly with v1 key, but money=0.01 instead of 30.00!) must be rejected!
	wrongAmtParams := map[string]string{
		"pid":          "10088",
		"trade_no":     "EP20261205001",
		"out_trade_no": ordEpay.MerchantOrderNo,
		"money":        "0.01",
		"trade_status": "TRADE_SUCCESS",
	}
	wrongForm := url.Values{}
	for k, v := range wrongAmtParams {
		wrongForm.Set(k, v)
	}
	wrongForm.Set("sign", EpayMD5Sign(wrongAmtParams, epaySecretV1))
	wrongForm.Set("sign_type", "MD5")
	if resp, _, err := gw.HandleCallback(ctx, ProviderEpay, nil, []byte(wrongForm.Encode())); err == nil || resp.Status != 400 {
		t.Fatalf("expected amount mismatch epay callback to fail, got resp=%+v err=%v", resp, err)
	}

	// 1c. Authentic callback signed with pinned v1 key succeeds EVEN AFTER rotation to v2, and replay is idempotent!
	goodForm := url.Values{}
	for k, v := range epayCbParams {
		goodForm.Set(k, v)
	}
	goodForm.Set("sign", EpayMD5Sign(epayCbParams, epaySecretV1))
	goodForm.Set("sign_type", "MD5")
	for replay := 0; replay < 3; replay++ {
		resp, _, err := gw.HandleCallback(ctx, ProviderEpay, nil, []byte(goodForm.Encode()))
		if err != nil || resp.Status != 200 || resp.Body != "success" {
			t.Fatalf("epay valid callback #%d failed: err=%v resp=%+v", replay, err, resp)
		}
	}
	st, _, _, _ := eng.GetState("user_pay")
	if st.TopupAvailableMicros != 330*membership.MicrocreditScale {
		t.Fatalf("expected 330 permanent points after 3 idempotent epay callbacks, got %d", st.TopupAvailableMicros/membership.MicrocreditScale)
	}

	// =========================================================================
	// Channel 2: XunHuPay (虎皮椒)
	// =========================================================================
	if _, err := gw.SaveProviderConfig(ProviderXunHuPay, Config{
		"appId":     "xh_app_01",
		"appSecret": xunhuSecret,
		"gateway":   upstream.URL + "/xunhupay",
	}, true, "admin"); err != nil {
		t.Fatalf("SaveProviderConfig xunhupay failed: %v", err)
	}
	ordXH, err := gw.CreateOrder(ctx, "user_pay", "pack_30", ProviderXunHuPay, "https://studio.example.com")
	if err != nil {
		t.Fatalf("CreateOrder xunhupay failed: %v", err)
	}
	xhNotify := map[string]string{
		"appid":          "xh_app_01",
		"trade_order_id": ordXH.MerchantOrderNo,
		"total_fee":      "30.00",
		"transaction_id": "XH_TX_2026001",
		"status":         "OD",
		"time":           "1735689600",
		"nonce_str":      "noncexh123",
	}
	xhNotify["hash"] = XunHuPayHash(xhNotify, xunhuSecret)
	xhJSON, _ := json.Marshal(xhNotify)
	if resp, _, err := gw.HandleCallback(ctx, ProviderXunHuPay, nil, xhJSON); err != nil || resp.Body != "success" {
		t.Fatalf("xunhupay callback failed: err=%v resp=%+v", err, resp)
	}
	st, _, _, _ = eng.GetState("user_pay")
	if st.TopupAvailableMicros != 660*membership.MicrocreditScale {
		t.Fatalf("expected 660 points after xunhupay, got %d", st.TopupAvailableMicros/membership.MicrocreditScale)
	}

	// =========================================================================
	// Channel 3: ZhiFuFM (支付FM)
	// =========================================================================
	if _, err := gw.SaveProviderConfig(ProviderZhiFuFM, Config{
		"merchantNum": "ZF_MCH_01",
		"secretKey":   zhifufmSecret,
		"gateway":     upstream.URL + "/zhifufm",
	}, true, "admin"); err != nil {
		t.Fatalf("SaveProviderConfig zhifufm failed: %v", err)
	}
	ordZF, err := gw.CreateOrder(ctx, "user_pay", "pack_30", ProviderZhiFuFM, "https://studio.example.com")
	if err != nil {
		t.Fatalf("CreateOrder zhifufm failed: %v", err)
	}
	// P0 Regression Test: validly signed amount=0.01 + unsigned injected actualPayAmount=30.00 MUST be rejected!
	zfBypassAttack := url.Values{
		"state":           {"1"},
		"merchantNum":     {"ZF_MCH_01"},
		"orderNo":         {ordZF.MerchantOrderNo},
		"amount":          {"0.01"},
		"actualPayAmount": {"30.00"},
		"platformOrderNo": {"ZF_PLAT_ATTACK_01"},
	}
	zfBypassAttack.Set("sign", ZhiFuFMNotifySign("1", "ZF_MCH_01", ordZF.MerchantOrderNo, "0.01", zhifufmSecret))
	if resp, _, err := gw.HandleCallback(ctx, ProviderZhiFuFM, nil, []byte(zfBypassAttack.Encode())); err == nil || resp.Status != 400 {
		t.Fatalf("SECURITY REGRESSION: expected ZhiFuFM amount=0.01 + actualPayAmount=30.00 bypass attempt to fail with 400, got resp=%+v err=%v", resp, err)
	}
	// Also test signed amount=30.00 + mismatched actualPayAmount=29.99 -> must be rejected!
	zfUnderpay := url.Values{
		"state":           {"1"},
		"merchantNum":     {"ZF_MCH_01"},
		"orderNo":         {ordZF.MerchantOrderNo},
		"amount":          {"30.00"},
		"actualPayAmount": {"29.99"},
		"platformOrderNo": {"ZF_PLAT_UNDERPAY_01"},
	}
	zfUnderpay.Set("sign", ZhiFuFMNotifySign("1", "ZF_MCH_01", ordZF.MerchantOrderNo, "30.00", zhifufmSecret))
	if resp, _, err := gw.HandleCallback(ctx, ProviderZhiFuFM, nil, []byte(zfUnderpay.Encode())); err == nil || resp.Status != 400 {
		t.Fatalf("expected ZhiFuFM underpaid actualPayAmount=29.99 to fail with 400, got resp=%+v err=%v", resp, err)
	}

	zfForm := url.Values{
		"state":           {"1"},
		"merchantNum":     {"ZF_MCH_01"},
		"orderNo":         {ordZF.MerchantOrderNo},
		"amount":          {"30.00"},
		"actualPayAmount": {"30.00"},
		"platformOrderNo": {"ZF_PLAT_001"},
	}
	zfForm.Set("sign", ZhiFuFMNotifySign("1", "ZF_MCH_01", ordZF.MerchantOrderNo, "30.00", zhifufmSecret))
	if resp, _, err := gw.HandleCallback(ctx, ProviderZhiFuFM, nil, []byte(zfForm.Encode())); err != nil || resp.Body != "success" {
		t.Fatalf("zhifufm callback failed: err=%v resp=%+v", err, resp)
	}
	st, _, _, _ = eng.GetState("user_pay")
	if st.TopupAvailableMicros != 990*membership.MicrocreditScale {
		t.Fatalf("expected 990 points after zhifufm, got %d", st.TopupAvailableMicros/membership.MicrocreditScale)
	}

	// =========================================================================
	// Channel 4: Alipay (RSA2 SHA256WithRSA)
	// =========================================================================
	if _, err := gw.SaveProviderConfig(ProviderAlipay, Config{
		"appId":              "20210099887766",
		"sellerId":           "2088102146225135",
		"merchantPrivateKey": mchPrivPEM,
		"alipayPublicKey":    platPubPEM,
		"productMode":        "page",
		"gateway":            "https://openapi.alipay.com/gateway.do",
	}, true, "admin"); err != nil {
		t.Fatalf("SaveProviderConfig alipay failed: %v", err)
	}
	ordAli, err := gw.CreateOrder(ctx, "user_pay", "sub_pro_m", ProviderAlipay, "https://studio.example.com")
	if err != nil || !strings.Contains(ordAli.PayCodeURL, "alipay.trade.page.pay") {
		t.Fatalf("CreateOrder alipay failed: err=%v ord=%+v", err, ordAli)
	}

	aliCb := url.Values{
		"notify_id":    {"ali_notify_001"},
		"app_id":       {"20210099887766"},
		"seller_id":    {"2088102146225135"},
		"out_trade_no": {ordAli.MerchantOrderNo},
		"trade_no":     {"202612052200140001"},
		"trade_status": {"TRADE_SUCCESS"},
		"total_amount": {"39.00"},
	}
	aliSig, err := RSASHA256Sign(platPrivKey, []byte(CanonicalAlipayParams(aliCb)))
	if err != nil {
		t.Fatalf("RSASHA256Sign alipay callback failed: %v", err)
	}
	aliCb.Set("sign", aliSig)
	aliCb.Set("sign_type", "RSA2")

	// Tampering total_amount after signing must fail RSA2 verification!
	aliTampered := url.Values{}
	for k, v := range aliCb {
		aliTampered[k] = append([]string(nil), v...)
	}
	aliTampered.Set("total_amount", "0.01")
	if resp, _, err := gw.HandleCallback(ctx, ProviderAlipay, nil, []byte(aliTampered.Encode())); err == nil || resp.Status != 400 {
		t.Fatalf("expected tampered alipay callback to fail RSA2 check")
	}

	if resp, _, err := gw.HandleCallback(ctx, ProviderAlipay, nil, []byte(aliCb.Encode())); err != nil || resp.Body != "success" {
		t.Fatalf("alipay valid callback failed: err=%v resp=%+v", err, resp)
	}
	st, _, _, _ = eng.GetState("user_pay")
	if st.CurrentTier != membership.TierProMonth || st.SubAvailableMicros != 1100*membership.MicrocreditScale {
		t.Fatalf("expected ProMonth upgrade + 1100 sub points after alipay, got tier=%s sub=%d", st.CurrentTier, st.SubAvailableMicros)
	}

	// =========================================================================
	// Channel 5: WeChat Native v3 (WECHATPAY2-SHA256-RSA2048 + AEAD_AES_256_GCM)
	// =========================================================================
	if _, err := gw.SaveProviderConfig(ProviderWeChatNative, Config{
		"appId":                "wx8888888888888888",
		"mchId":                "1900000109",
		"merchantSerialNo":     "MCH_SERIAL_001",
		"merchantPrivateKey":   mchPrivPEM,
		"apiV3Key":             wechatV3Key,
		"wechatPayPublicKeyId": wechatSerial,
		"wechatPayPublicKey":   platPubPEM,
		"gateway":              upstream.URL,
	}, true, "admin"); err != nil {
		t.Fatalf("SaveProviderConfig wechat_native failed: %v", err)
	}

	ordWX, err := gw.CreateOrder(ctx, "user_pay", "pack_98", ProviderWeChatNative, "https://studio.example.com")
	if err != nil || ordWX.PayCodeURL != "weixin://wxpay/bizpayurl?pr=WXNATIVE_V3_001" {
		t.Fatalf("CreateOrder wechat_native failed: err=%v ord=%+v", err, ordWX)
	}

	wxTxPlain, _ := json.Marshal(map[string]any{
		"appid":          "wx8888888888888888",
		"mchid":          "1900000109",
		"out_trade_no":   ordWX.MerchantOrderNo,
		"transaction_id": "420000202612050001",
		"trade_type":     "NATIVE",
		"trade_state":    "SUCCESS",
		"success_time":   time.Now().Format(time.RFC3339),
		"amount": map[string]any{
			"total":    9800,
			"currency": "CNY",
		},
	})
	const wxNonce = "1234567890ab" // 12 bytes GCM nonce
	const wxAAD = "transaction"
	wxCipher, err := EncryptWeChatResource(wechatV3Key, wxNonce, wxAAD, wxTxPlain)
	if err != nil {
		t.Fatalf("EncryptWeChatResource failed: %v", err)
	}

	// Tampered AAD envelope must fail GCM decryption even with valid RSA header signature!
	badEnvelopeRaw, _ := json.Marshal(map[string]any{
		"id":            "EV-WX-BAD-AAD",
		"event_type":    "TRANSACTION.SUCCESS",
		"resource_type": "encrypt-resource",
		"resource": map[string]string{
			"algorithm":       "AEAD_AES_256_GCM",
			"ciphertext":      wxCipher,
			"associated_data": "tampered_aad",
			"nonce":           wxNonce,
		},
	})
	tsNow := strconv.FormatInt(time.Now().Unix(), 10)
	badHdrSig, _ := RSASHA256Sign(platPrivKey, []byte(tsNow+"\nn1\n"+string(badEnvelopeRaw)+"\n"))
	badHdr := http.Header{}
	badHdr.Set("Wechatpay-Timestamp", tsNow)
	badHdr.Set("Wechatpay-Nonce", "n1")
	badHdr.Set("Wechatpay-Serial", wechatSerial)
	badHdr.Set("Wechatpay-Signature", badHdrSig)
	if resp, _, err := gw.HandleCallback(ctx, ProviderWeChatNative, badHdr, badEnvelopeRaw); err == nil || resp.Status != 400 {
		t.Fatalf("expected tampered WeChat GCM associated_data to fail decryption!")
	}

	// Authentic WeChat Pay v3 callback
	goodEnvelopeRaw, _ := json.Marshal(map[string]any{
		"id":            "EV-WX-2026-OK-01",
		"event_type":    "TRANSACTION.SUCCESS",
		"resource_type": "encrypt-resource",
		"resource": map[string]string{
			"algorithm":       "AEAD_AES_256_GCM",
			"ciphertext":      wxCipher,
			"associated_data": wxAAD,
			"nonce":           wxNonce,
		},
	})
	goodHdrSig, _ := RSASHA256Sign(platPrivKey, []byte(tsNow+"\nn2\n"+string(goodEnvelopeRaw)+"\n"))
	goodHdr := http.Header{}
	goodHdr.Set("Wechatpay-Timestamp", tsNow)
	goodHdr.Set("Wechatpay-Nonce", "n2")
	goodHdr.Set("Wechatpay-Serial", wechatSerial)
	goodHdr.Set("Wechatpay-Signature", goodHdrSig)

	wxResp, _, err := gw.HandleCallback(ctx, ProviderWeChatNative, goodHdr, goodEnvelopeRaw)
	if err != nil || wxResp.Status != 200 || !strings.Contains(wxResp.Body, `"SUCCESS"`) {
		t.Fatalf("wechat_native valid callback failed: err=%v resp=%+v", err, wxResp)
	}

	// Pack_98 = 1000 + 180 = 1180 points -> total topup = 990 + 1180 = 2170 points!
	st, _, _, _ = eng.GetState("user_pay")
	if st.TopupAvailableMicros != 2170*membership.MicrocreditScale {
		t.Fatalf("expected 2170 permanent points after all 5 real gateways, got %d", st.TopupAvailableMicros/membership.MicrocreditScale)
	}
}
