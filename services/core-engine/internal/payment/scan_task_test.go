package payment

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/membership"
)

func TestDrillAllFiveChannelsFullCryptoProtocol(t *testing.T) {
	dir := t.TempDir()
	eng, err := membership.NewEngine(dir)
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}
	gw, err := NewGateway(dir, "server", eng, nil)
	if err != nil {
		t.Fatalf("NewGateway failed: %v", err)
	}

	res := gw.DrillAllFiveChannels(context.Background())
	if !res.OK || res.TotalChannels != 5 || res.PassedCount != 5 {
		raw, _ := json.MarshalIndent(res, "", "  ")
		t.Fatalf("expected 5/5 channels to pass full crypto drill, got %d/%d:\n%s", res.PassedCount, res.TotalChannels, string(raw))
	}
	for _, ch := range res.Results {
		if !ch.Passed || len(ch.Steps) != 5 {
			t.Fatalf("channel %s failed or missing steps: %+v", ch.ProviderID, ch)
		}
		if !strings.HasPrefix(ch.SampleQRSvg, "<svg") || !strings.Contains(ch.SampleQRSvg, "<path") {
			t.Fatalf("channel %s did not produce valid ISO/IEC 18004 QR SVG", ch.ProviderID)
		}
		if !strings.Contains(ch.SampleShortURL, "/api/v1/payment/go/") {
			t.Fatalf("channel %s missing /api/v1/payment/go/ short URL: %q", ch.ProviderID, ch.SampleShortURL)
		}
	}
}

func TestFiveChannelsScanTasksActiveQuerySyncAndIdempotency(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	eng, err := membership.NewEngine(dir)
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}

	mchPrivPEM, mchPubPEM, _ := generateTestRSAKeyPairPEM(t)
	_, platPubPEM, platPrivKey := generateTestRSAKeyPairPEM(t)
	mchPub, _ := ParseRSAPublicKey(mchPubPEM)

	const (
		epayKeyV1     = "epay_sync_secret_v1_99999999"
		xunhuSecret   = "xunhu_sync_secret_8888888888"
		zhifufmSecret = "zhifufm_sync_secret_77777777"
		wechatV3Key   = "abcdef0123456789abcdef0123456789"
		wechatSerial  = "PUB_KEY_ID_WX_SYNC_2026"
	)

	var stateMu sync.Mutex
	paidOrders := map[string]bool{}
	wrongAmtOrders := map[string]bool{}
	seenSubPayTypes := map[string]string{}

	markPaid := func(orderNo string) {
		stateMu.Lock()
		paidOrders[orderNo] = true
		stateMu.Unlock()
	}
	isPaid := func(orderNo string) bool {
		stateMu.Lock()
		defer stateMu.Unlock()
		return paidOrders[orderNo]
	}

	signWX := func(w http.ResponseWriter, body []byte) {
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		nonce := "wxqnonce12345"
		sig, _ := RSASHA256Sign(platPrivKey, []byte(ts+"\n"+nonce+"\n"+string(body)+"\n"))
		w.Header().Set("Wechatpay-Timestamp", ts)
		w.Header().Set("Wechatpay-Nonce", nonce)
		w.Header().Set("Wechatpay-Serial", wechatSerial)
		w.Header().Set("Wechatpay-Signature", sig)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v3/pay/transactions/native":
			signWX(w, []byte(`{"code_url":"weixin://wxpay/bizpayurl?pr=SYNCWX01"}`))

		case strings.HasPrefix(r.URL.Path, "/v3/pay/transactions/out-trade-no/"):
			orderNo := strings.TrimPrefix(r.URL.Path, "/v3/pay/transactions/out-trade-no/")
			if r.URL.Query().Get("mchid") != "1900000109" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			// Verify GET WECHATPAY2-SHA256-RSA2048 signature
			authHdr := r.Header.Get("Authorization")
			kv := map[string]string{}
			for _, part := range strings.Split(strings.TrimPrefix(authHdr, "WECHATPAY2-SHA256-RSA2048 "), ",") {
				if idx := strings.Index(part, "="); idx > 0 {
					kv[strings.TrimSpace(part[:idx])] = strings.Trim(strings.TrimSpace(part[idx+1:]), `"`)
				}
			}
			msg := fmt.Sprintf("GET\n%s\n%s\n%s\n\n", r.URL.RequestURI(), kv["timestamp"], kv["nonce_str"])
			if err := RSASHA256Verify(mchPub, []byte(msg), kv["signature"]); err != nil {
				t.Errorf("WeChat GET query signature verify failed: %v", err)
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			state := "NOTPAY"
			txID := ""
			total := int64(3000)
			if isPaid(orderNo) {
				state = "SUCCESS"
				txID = "420000SYNC001"
			}
			stateMu.Lock()
			if wrongAmtOrders[orderNo] {
				total = 100
			}
			stateMu.Unlock()
			body, _ := json.Marshal(map[string]any{
				"appid":          "wx8888888888888888",
				"mchid":          "1900000109",
				"out_trade_no":   orderNo,
				"transaction_id": txID,
				"trade_type":     "NATIVE",
				"trade_state":    state,
				"success_time":   time.Now().Format(time.RFC3339),
				"amount":         map[string]any{"total": total, "currency": "CNY"},
			})
			signWX(w, body)

		case r.URL.Path == "/alipay/gateway.do":
			_ = r.ParseForm()
			method := r.PostForm.Get("method")
			var biz map[string]any
			_ = json.Unmarshal([]byte(r.PostForm.Get("biz_content")), &biz)
			orderNo := fmt.Sprint(biz["out_trade_no"])
			if method == "alipay.trade.precreate" {
				node, _ := json.Marshal(map[string]any{
					"code":         "10000",
					"msg":          "Success",
					"out_trade_no": orderNo,
					"qr_code":      "https://qr.alipay.com/bax_sync_001",
				})
				sig, _ := RSASHA256Sign(platPrivKey, node)
				out, _ := json.Marshal(map[string]any{
					"alipay_trade_precreate_response": json.RawMessage(node),
					"sign":                            sig,
				})
				_, _ = w.Write(out)
				return
			}
			if method == "alipay.trade.query" {
				var node []byte
				if !isPaid(orderNo) {
					node, _ = json.Marshal(map[string]any{
						"code":     "40004",
						"msg":      "Business Failed",
						"sub_code": "ACQ.TRADE_NOT_EXIST",
						"sub_msg":  "交易不存在",
					})
				} else {
					node, _ = json.Marshal(map[string]any{
						"code":          "10000",
						"msg":           "Success",
						"out_trade_no":  orderNo,
						"trade_no":      "2026ALISYNC001",
						"trade_status":  "TRADE_SUCCESS",
						"total_amount":  "30.00",
						"send_pay_date": "2026-12-06 14:00:00",
					})
				}
				sig, _ := RSASHA256Sign(platPrivKey, node)
				out, _ := json.Marshal(map[string]any{
					"alipay_trade_query_response": json.RawMessage(node),
					"sign":                        sig,
				})
				_, _ = w.Write(out)
				return
			}

		case r.URL.Path == "/epay/mapi.php":
			_ = r.ParseForm()
			stateMu.Lock()
			seenSubPayTypes[ProviderEpay] = r.PostForm.Get("type")
			stateMu.Unlock()
			_, _ = w.Write([]byte(`{"code":1,"qrcode":"weixin://wxpay/bizpayurl?pr=EPAYSYNC01"}`))

		case r.URL.Path == "/epay/api.php":
			q := r.URL.Query()
			orderNo := q.Get("out_trade_no")
			status := 0
			tradeNo := ""
			if isPaid(orderNo) {
				status = 1
				tradeNo = "EPSYNC001"
			}
			out, _ := json.Marshal(map[string]any{
				"code":         1,
				"msg":          "ok",
				"status":       status,
				"trade_no":     tradeNo,
				"out_trade_no": orderNo,
				"money":        "30.00",
			})
			_, _ = w.Write(out)

		case r.URL.Path == "/epayv2/api/pay/query":
			_ = r.ParseForm()
			vals := map[string]string{}
			for k := range r.PostForm {
				vals[k] = r.PostForm.Get(k)
			}
			if err := RSASHA256Verify(mchPub, []byte(EpayCanonical(vals)), vals["sign"]); err != nil {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			respMap := map[string]string{
				"code":         "0",
				"msg":          "ok",
				"status":       "1",
				"trade_no":     "EPV2SYNC001",
				"out_trade_no": vals["out_trade_no"],
				"money":        "30.00",
			}
			respSig, _ := RSASHA256Sign(platPrivKey, []byte(EpayCanonical(respMap)))
			respMap["sign"] = respSig
			respMap["sign_type"] = "RSA"
			out, _ := json.Marshal(respMap)
			_, _ = w.Write(out)

		case r.URL.Path == "/xunhupay/payment/do.html":
			respMap := map[string]string{
				"errcode":    "0",
				"errmsg":     "success!",
				"url_qrcode": "https://api.xunhupay.com/qrcode/sync_qr.png",
				"url":        "https://api.xunhupay.com/pay/sync_01",
			}
			respMap["hash"] = XunHuPayHash(respMap, xunhuSecret)
			out, _ := json.Marshal(respMap)
			_, _ = w.Write(out)

		case r.URL.Path == "/xunhupay/payment/query.html":
			raw, _ := io.ReadAll(r.Body)
			parsed, _ := ParseFormOrJSONParams(raw)
			orderNo := parsed.Get("out_trade_order")
			st := "WP"
			tx := ""
			if isPaid(orderNo) {
				st = "OD"
				tx = "XHSYNC001"
			}
			out, _ := json.Marshal(map[string]any{
				"errcode": 0,
				"errmsg":  "success!",
				"data": map[string]any{
					"status":          st,
					"open_order_id":   "XHOPEN01",
					"transaction_id":  tx,
					"out_trade_order": orderNo,
					"total_fee":       "30.00",
				},
			})
			_, _ = w.Write(out)

		case r.URL.Path == "/zhifufm/startOrder":
			_ = r.ParseForm()
			stateMu.Lock()
			seenSubPayTypes[ProviderZhiFuFM] = r.PostForm.Get("payType")
			stateMu.Unlock()
			_, _ = w.Write([]byte(`{"success":true,"code":200,"data":{"id":"ZFSYNC","payUrl":"https://zhifufm.test/cashier/ZFSYNC"}}`))

		case r.URL.Path == "/zhifufm/getOrder":
			q := r.URL.Query()
			orderNo := q.Get("orderNo")
			wantSign := ZhiFuFMQuerySign(q.Get("merchantNum"), orderNo, zhifufmSecret)
			if !ConstantTimeHexEquals(q.Get("sign"), wantSign) {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			st := "0"
			platNo := ""
			if isPaid(orderNo) {
				st = "1"
				platNo = "ZFSYNC-" + orderNo // Each paid order has its own upstream receipt.
			}
			out, _ := json.Marshal(map[string]any{
				"success": true,
				"code":    200,
				"msg":     "ok",
				"data": map[string]any{
					"orderNo":         orderNo,
					"platformOrderNo": platNo,
					"state":           st,
					"amount":          "30.00",
					"actualPayAmount": "30.00",
				},
			})
			_, _ = w.Write(out)

		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()

	gw, err := NewGateway(dir, "server", eng, upstream.Client())
	if err != nil {
		t.Fatalf("NewGateway failed: %v", err)
	}
	eng.EnsureUserAccount("user_sync", "主动查单测试员")

	// Configure all 5 providers
	_, err = gw.SaveProviderConfig(ProviderWeChatNative, Config{
		"appId": "wx8888888888888888", "mchId": "1900000109",
		"merchantSerialNo": "MCH_SERIAL_01", "merchantPrivateKey": mchPrivPEM,
		"apiV3Key": wechatV3Key, "wechatPayPublicKeyId": wechatSerial,
		"wechatPayPublicKey": platPubPEM, "gateway": upstream.URL,
	}, true, "admin")
	if err != nil {
		t.Fatalf("save wechat: %v", err)
	}

	// Alipay omits productMode -> should default to precreate!
	_, err = gw.SaveProviderConfig(ProviderAlipay, Config{
		"appId": "20210099887766", "merchantPrivateKey": mchPrivPEM,
		"alipayPublicKey": platPubPEM, "gateway": upstream.URL + "/alipay/gateway.do",
	}, true, "admin")
	if err != nil {
		t.Fatalf("save alipay: %v", err)
	}

	_, err = gw.SaveProviderConfig(ProviderEpay, Config{
		"gateway": upstream.URL + "/epay", "pid": "10088", "key": epayKeyV1,
		"apiMode": "mapi", "checkoutMode": "qr_code",
	}, true, "admin")
	if err != nil {
		t.Fatalf("save epay: %v", err)
	}

	_, err = gw.SaveProviderConfig(ProviderXunHuPay, Config{
		"appId": "xh_sync_01", "appSecret": xunhuSecret, "gateway": upstream.URL + "/xunhupay",
	}, true, "admin")
	if err != nil {
		t.Fatalf("save xunhupay: %v", err)
	}

	_, err = gw.SaveProviderConfig(ProviderZhiFuFM, Config{
		"merchantNum": "ZF_SYNC_01", "secretKey": zhifufmSecret,
		"gateway": upstream.URL + "/zhifufm", "checkoutMode": "qr_code",
	}, true, "admin")
	if err != nil {
		t.Fatalf("save zhifufm: %v", err)
	}

	// Test all 5 channels: CreateOrderWithOptions -> Pending SyncOrder -> Paid SyncOrder -> Idempotent Re-Sync
	cases := []struct {
		provider   string
		subPayType string
		wantPendingState string
	}{
		{ProviderWeChatNative, "", "NOTPAY"},
		{ProviderAlipay, "", "WAIT_BUYER_SCAN"},
		{ProviderEpay, "wxpay", "WAIT_BUYER_PAY"},
		{ProviderXunHuPay, "", "WP"},
		{ProviderZhiFuFM, "wechat", "0"},
	}

	expectedPoints := int64(0)
	for _, tc := range cases {
		outcome, err := gw.CreateOrderWithOptions(ctx, CreateOrderOptions{
			UserID:       "user_sync",
			ProductID:    "pack_30",
			ProviderID:   tc.provider,
			SubPayType:   tc.subPayType,
			PublicOrigin: "https://pay.studio.test",
		})
		if err != nil {
			t.Fatalf("CreateOrderWithOptions(%s) failed: %v", tc.provider, err)
		}
		if outcome.ScanTask == nil || !strings.HasPrefix(outcome.QRSvg, "<svg") {
			t.Fatalf("%s missing ScanTask or QR SVG", tc.provider)
		}
		if tc.provider == ProviderXunHuPay && !strings.HasSuffix(outcome.ScanTask.QRImageURL, ".png") {
			t.Fatalf("expected XunHuPay QRImageURL to be populated, got %q", outcome.ScanTask.QRImageURL)
		}

		// Poll before paid -> remains pending with upstream state tracked
		ord1, task1, err := gw.SyncOrder(ctx, outcome.Order.ID)
		if err != nil {
			t.Fatalf("SyncOrder pending(%s) error: %v", tc.provider, err)
		}
		if ord1.Status != "pending" || task1.PollCount != 1 || task1.LastUpstreamState != tc.wantPendingState {
			t.Fatalf("%s pending sync mismatch: ordStatus=%s pollCount=%d upstream=%s", tc.provider, ord1.Status, task1.PollCount, task1.LastUpstreamState)
		}

		// Mark upstream paid and sync -> auto-credits exact points!
		markPaid(outcome.Order.MerchantOrderNo)
		ord2, task2, err := gw.SyncOrder(ctx, outcome.Order.ID)
		if err != nil {
			t.Fatalf("SyncOrder paid(%s) error: %v", tc.provider, err)
		}
		if ord2.Status != "credited" || task2.Status != ScanStatusCredited {
			t.Fatalf("%s expected credited after SyncOrder, got ord=%s task=%s", tc.provider, ord2.Status, task2.Status)
		}

		// Second SyncOrder must be strictly idempotent (no double credit)
		expectedPoints += 330
		if _, _, err := gw.SyncOrder(ctx, outcome.Order.ID); err != nil {
			t.Fatalf("idempotent SyncOrder(%s) failed: %v", tc.provider, err)
		}
		st, _, _, _ := eng.GetState("user_sync")
		if gotPts := st.TopupAvailableMicros / membership.MicrocreditScale; gotPts != expectedPoints {
			t.Fatalf("after %s expected %d points, got %d", tc.provider, expectedPoints, gotPts)
		}
	}

	// Verify SubPayType propagation on Epay and ZhiFuFM
	if seenSubPayTypes[ProviderEpay] != "wxpay" {
		t.Fatalf("expected Epay subPayType wxpay, got %q", seenSubPayTypes[ProviderEpay])
	}
	if seenSubPayTypes[ProviderZhiFuFM] != "wechat" {
		t.Fatalf("expected ZhiFuFM subPayType wechat, got %q", seenSubPayTypes[ProviderZhiFuFM])
	}

	// Verify WeChat SyncOrder rejects amount mismatch (100 fen vs 3000 fen)
	wxBadOut, err := gw.CreateOrderWithOptions(ctx, CreateOrderOptions{
		UserID: "user_sync", ProductID: "pack_30", ProviderID: ProviderWeChatNative, PublicOrigin: "https://pay.studio.test",
	})
	if err != nil {
		t.Fatalf("create wxBadOut: %v", err)
	}
	stateMu.Lock()
	paidOrders[wxBadOut.Order.MerchantOrderNo] = true
	wrongAmtOrders[wxBadOut.Order.MerchantOrderNo] = true
	stateMu.Unlock()
	ordBad, taskBad, err := gw.SyncOrder(ctx, wxBadOut.Order.ID)
	if err == nil || ordBad.Status == "credited" || taskBad.Status == ScanStatusCredited {
		t.Fatalf("expected SyncOrder amount mismatch to refuse credit! err=%v ord=%s", err, ordBad.Status)
	}

	// Verify Epay V2 RSA QueryOrder directly
	epProv := NewEpayProvider(upstream.Client())
	v2Res, err := epProv.QueryOrder(ctx, Config{
		"gateway":           upstream.URL + "/epayv2",
		"pid":               "20099",
		"version":           "1",
		"privateKey":        mchPrivPEM,
		"platformPublicKey": platPubPEM,
	}, QueryOrderRequest{MerchantOrderNo: "ORD_EPV2_TEST_01"})
	if err != nil || !v2Res.Paid || v2Res.ProviderTradeNo != "EPV2SYNC001" || v2Res.AmountFen != 3000 {
		t.Fatalf("Epay V2 RSA QueryOrder failed: err=%v res=%+v", err, v2Res)
	}

	// Verify compact QR fallback when Alipay is in "page" mode (redirect URL > 280 bytes)
	_, err = gw.SaveProviderConfig(ProviderAlipay, Config{
		"appId": "20210099887766", "merchantPrivateKey": mchPrivPEM,
		"alipayPublicKey": platPubPEM, "productMode": "page",
		"gateway": upstream.URL + "/alipay/gateway.do",
	}, true, "admin")
	if err != nil {
		t.Fatalf("save alipay page mode: %v", err)
	}
	aliPageOut, err := gw.CreateOrderWithOptions(ctx, CreateOrderOptions{
		UserID: "user_sync", ProductID: "pack_30", ProviderID: ProviderAlipay, PublicOrigin: "https://pay.studio.test",
	})
	if err != nil {
		t.Fatalf("create alipay page order: %v", err)
	}
	if len(aliPageOut.Order.PayCodeURL) <= compactQRDirectByteLimit {
		t.Fatalf("expected alipay page URL > %d bytes, got %d", compactQRDirectByteLimit, len(aliPageOut.Order.PayCodeURL))
	}
	if aliPageOut.ScanTask.QRContent != aliPageOut.ScanShortURL {
		t.Fatalf("expected long Alipay page URL to fall back to compact scanShortUrl %q, got %q", aliPageOut.ScanShortURL, aliPageOut.ScanTask.QRContent)
	}
	if !strings.HasPrefix(aliPageOut.QRSvg, "<svg") {
		t.Fatalf("expected crisp SVG for compact short URL")
	}

	// Verify live DiagnoseProvider(!runDrill) against local httptest server passes all 5 live checks!
	diagRes, err := gw.DiagnoseProvider(ctx, ProviderWeChatNative, false)
	if err != nil || !diagRes.Passed || diagRes.Mode != "live_config" || len(diagRes.Steps) != 5 {
		t.Fatalf("expected live DiagnoseProvider(wechat_native) to pass 5 checks, got err=%v res=%+v", err, diagRes)
	}

	// Verify background poller automatically polls & credits pending real-provider order
	bgOut, err := gw.CreateOrderWithOptions(ctx, CreateOrderOptions{
		UserID: "user_sync", ProductID: "pack_30", ProviderID: ProviderZhiFuFM, PublicOrigin: "https://pay.studio.test",
	})
	if err != nil {
		t.Fatalf("create bgOut: %v", err)
	}
	markPaid(bgOut.Order.MerchantOrderNo)
	gw.SetScanPollInterval(25 * time.Millisecond)
	pollCtx, pollCancel := context.WithCancel(ctx)
	defer pollCancel()
	gw.StartScanPoller(pollCtx)
	deadline := time.Now().Add(2 * time.Second)
	credited := false
	for time.Now().Before(deadline) {
		if task, ok := gw.GetScanTask(bgOut.Order.ID); ok && task.Status == ScanStatusCredited {
			credited = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	gw.StopScanPoller()
	if !credited {
		t.Fatalf("expected background scan poller to automatically credit paid ZhiFuFM order")
	}
}
