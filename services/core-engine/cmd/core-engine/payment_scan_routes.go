package main

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"strconv"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/payment"
	"huahua-toolbox/core-engine/internal/usportal"
)

// registerPaymentScanRoutes registers the v6.2 5-channel QR scan, active query sync,
// mobile short-URL cashier (/api/v1/payment/go/), scan task monitor, and admin diagnose/drill endpoints.
func registerPaymentScanRoutes(
	mux *http.ServeMux,
	mode string,
	publicURL string,
	memberEngine *membership.Engine,
	paymentGw *payment.Gateway,
) {
	paymentGw.SetQRGenerator(usportal.GenerateQRCodeSVG)
	paymentGw.StartScanPoller(context.Background())

	// Public mobile-friendly short checkout page: GET /api/v1/payment/go/{merchantOrderNo}
	mux.HandleFunc("/api/v1/payment/go/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeErr(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		orderNo := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/payment/go/"), "/")
		if orderNo == "" {
			renderMobileCashierHTML(w, http.StatusNotFound, "订单不存在", "缺少订单编号，请返回收银台重新扫码。", nil, "", "", false)
			return
		}
		ord, ok := memberEngine.GetOrderByMerchantNo(orderNo)
		if !ok {
			ord, ok = memberEngine.GetOrder(orderNo)
		}
		if !ok || ord == nil || ord.Provider == membership.ManualProvider {
			if r.URL.Query().Get("format") == "json" {
				writeErr(w, http.StatusNotFound, "订单不存在")
				return
			}
			renderMobileCashierHTML(w, http.StatusNotFound, "订单不存在或已失效", "未找到对应的充值订单，请回到桌面端或网页端重新下单。", nil, "", "", false)
			return
		}

		origin := resolvePublicOrigin(r, publicURL)
		task := paymentGw.EnsureScanTaskForOrder(ord, origin)

		// Lightweight active sync on mobile poll (rate-limited to once every 4s per order)
		if ord.Status == "pending" && ord.Provider != payment.ProviderLocalSandbox {
			shouldSync := r.URL.Query().Get("sync") == "1" ||
				(r.URL.Query().Get("format") == "json" && (task == nil || task.LastPolledAt == nil || time.Since(*task.LastPolledAt) >= 4*time.Second))
			if shouldSync {
				syncCtx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
				if updatedOrd, updatedTask, _ := paymentGw.SyncOrder(syncCtx, ord.ID); updatedOrd != nil {
					ord = updatedOrd
					if updatedTask != nil {
						task = updatedTask
					}
				}
				cancel()
			}
		}

		isExpired := ord.Status == "pending" && ord.ExpiresAt != nil && time.Now().After(*ord.ExpiresAt)
		effectiveStatus := ord.Status
		if isExpired {
			effectiveStatus = payment.ScanStatusExpired
		}

		if r.URL.Query().Get("format") == "json" {
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":           true,
				"orderNo":      ord.MerchantOrderNo,
				"productName":  ord.ProductName,
				"provider":     ord.Provider,
				"providerName": paymentProviderDisplayName(ord.Provider),
				"amountFen":    ord.AmountFen,
				"status":       effectiveStatus,
				"expiresAt":    ord.ExpiresAt,
				"creditedAt":   ord.CreditedAt,
			})
			return
		}

		// Optional direct redirect when ?direct=1 and upstream URL is http(s)
		if effectiveStatus == "pending" && r.URL.Query().Get("direct") == "1" && isSafeHTTPURL(ord.PayCodeURL) {
			http.Redirect(w, r, ord.PayCodeURL, http.StatusFound)
			return
		}

		providerName := paymentProviderDisplayName(ord.Provider)
		shortURL := paymentGw.BuildScanShortURL(origin, ord.MerchantOrderNo)
		if task != nil && task.ScanShortURL != "" {
			shortURL = task.ScanShortURL
		}

		switch effectiveStatus {
		case "credited":
			renderMobileCashierHTML(w, http.StatusOK, "支付已完成", "会员权益与积分已实时验签入账，您可以安全关闭此页面。", ord, providerName, shortURL, false)
		case payment.ScanStatusExpired, "closed", "create_failed":
			renderMobileCashierHTML(w, http.StatusOK, "订单已过期或已关闭", "该支付订单已失效，请返回客户端重新生成收款二维码。", ord, providerName, shortURL, false)
		default:
			renderMobileCashierHTML(w, http.StatusOK, "花花工具箱 · 安全收银台", "请核对金额后点击下方按钮完成支付，系统将自动验签入账。", ord, providerName, shortURL, true)
		}
	})

	// Order lookup & active upstream sync:
	// - GET  /api/v1/payment/orders/{id}[?sync=1]
	// - POST /api/v1/payment/orders/{id}/sync
	mux.HandleFunc("/api/v1/payment/orders/", func(w http.ResponseWriter, r *http.Request) {
		subPath := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/payment/orders/"), "/")
		if subPath == "" {
			writeErr(w, http.StatusBadRequest, "缺少订单ID")
			return
		}

		isSyncAction := strings.HasSuffix(subPath, "/sync")
		orderID := subPath
		if isSyncAction {
			if r.Method != http.MethodPost {
				writeErr(w, http.StatusMethodNotAllowed, "POST required")
				return
			}
			orderID = strings.TrimSuffix(subPath, "/sync")
			orderID = strings.Trim(orderID, "/")
		}
		if orderID == "" {
			writeErr(w, http.StatusBadRequest, "缺少订单ID")
			return
		}

		ord, ok := memberEngine.GetOrder(orderID)
		if !ok {
			ord, ok = memberEngine.GetOrderByMerchantNo(orderID)
		}
		if !ok {
			writeErr(w, http.StatusNotFound, "订单不存在")
			return
		}

		p := currentPrincipal(r)
		if ord.Provider == membership.ManualProvider {
			if p == nil || p.ID != ord.UserID {
				writeErr(w, 404, "订单不存在")
				return
			}
			writeJSON(w, 200, map[string]any{"order": ord})
			return
		}
		if mode == "server" && p != nil && p.Role != auth.RoleAdmin && ord.UserID != p.ID {
			writeErr(w, http.StatusForbidden, "无权查看他人订单")
			return
		}

		origin := resolvePublicOrigin(r, publicURL)
		if isSyncAction {
			updatedOrd, task, syncErr := paymentGw.SyncOrder(r.Context(), ord.ID)
			if updatedOrd != nil {
				ord = updatedOrd
			}
			if task == nil {
				task = paymentGw.EnsureScanTaskForOrder(ord, origin)
			}
			syncErrMsg := ""
			if syncErr != nil {
				syncErrMsg = syncErr.Error()
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":           true,
				"order":        ord,
				"scanTask":     task,
				"qrSvg":        task.QRSvg,
				"scanShortUrl": task.ScanShortURL,
				"synced":       syncErr == nil,
				"syncError":    syncErrMsg,
			})
			return
		}

		var task *payment.ScanTask
		wantSync := r.URL.Query().Get("sync") == "1" || strings.EqualFold(r.URL.Query().Get("sync"), "true")
		if wantSync && ord.Status == "pending" && ord.Provider != payment.ProviderLocalSandbox {
			syncCtx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			updatedOrd, updatedTask, _ := paymentGw.SyncOrder(syncCtx, ord.ID)
			cancel()
			if updatedOrd != nil {
				ord = updatedOrd
			}
			task = updatedTask
		}
		if task == nil {
			task = paymentGw.EnsureScanTaskForOrder(ord, origin)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"order":        ord,
			"scanTask":     task,
			"qrSvg":        task.QRSvg,
			"scanShortUrl": task.ScanShortURL,
		})
	})

	// Real-time QR scan task monitor: GET /api/v1/payment/scan-tasks
	mux.HandleFunc("/api/v1/payment/scan-tasks", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeErr(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		p := currentPrincipal(r)
		isAdm := mode == "local" || (p != nil && p.Role == auth.RoleAdmin)
		userID := ""
		if p != nil {
			userID = p.ID
		}
		limit := 50
		if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
			if n, err := strconv.Atoi(rawLimit); err == nil && n > 0 && n <= 200 {
				limit = n
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"tasks": paymentGw.ListScanTasks(userID, isAdm, limit),
		})
	})

	// Admin payment provider config save, single-channel diagnose, and 5-channel full cryptographic drill:
	// - POST /api/v1/admin/payment/providers/drill-all
	// - POST /api/v1/admin/payment/providers/{id}/diagnose
	// - POST /api/v1/admin/payment/providers/{id}
	mux.HandleFunc("/api/v1/admin/payment/providers/", func(w http.ResponseWriter, r *http.Request) {
		if !requireAdmin(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		subPath := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/admin/payment/providers/"), "/")

		// 1. 5-Channel Full Cryptographic Protocol Drill
		if subPath == "drill-all" {
			drillCtx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
			defer cancel()
			res := paymentGw.DrillAllFiveChannels(drillCtx)
			writeJSON(w, http.StatusOK, res)
			return
		}

		// 2. Single Provider Diagnose or Drill: /api/v1/admin/payment/providers/{id}/diagnose
		if strings.HasSuffix(subPath, "/diagnose") {
			providerID := strings.Trim(strings.TrimSuffix(subPath, "/diagnose"), "/")
			var req struct {
				Drill bool `json:"drill"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if r.URL.Query().Get("drill") == "1" || strings.EqualFold(r.URL.Query().Get("drill"), "true") {
				req.Drill = true
			}
			diagCtx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
			defer cancel()
			res, err := paymentGw.DiagnoseProvider(diagCtx, providerID, req.Drill)
			if err != nil {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":     true,
				"result": res,
			})
			return
		}

		// 3. Standard AES-256-GCM Encrypted Config Save
		providerID := subPath
		var req struct {
			ProviderID string            `json:"providerId"`
			Enabled    bool              `json:"enabled"`
			Config     map[string]string `json:"config"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "配置 JSON 格式无效")
			return
		}
		if providerID == "" || providerID == "save" {
			providerID = req.ProviderID
		}
		p := currentPrincipal(r)
		actor := "admin"
		if p != nil {
			actor = p.Username
		}
		view, err := paymentGw.SaveProviderConfig(providerID, payment.Config(req.Config), req.Enabled, actor)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"provider": view})
	})

	// P0-12 / v6.2: Real scannable ISO/IEC 18004 QR Code SVG generator supporting ?orderNo=... and ?text=...
	mux.HandleFunc("/api/v1/payment/qr", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeErr(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		text := strings.TrimSpace(r.URL.Query().Get("text"))
		if orderNo := strings.TrimSpace(r.URL.Query().Get("orderNo")); orderNo != "" {
			if task, ok := paymentGw.GetScanTask(orderNo); ok && task != nil && strings.TrimSpace(task.QRContent) != "" {
				text = task.QRContent
			} else {
				ord, found := memberEngine.GetOrderByMerchantNo(orderNo)
				if !found {
					ord, found = memberEngine.GetOrder(orderNo)
				}
				if found && ord != nil {
					task = paymentGw.EnsureScanTaskForOrder(ord, resolvePublicOrigin(r, publicURL))
					if task != nil && task.QRContent != "" {
						text = task.QRContent
					}
				}
			}
		}
		if text == "" {
			writeErr(w, http.StatusBadRequest, "缺少二维码内容参数 text 或有效的 orderNo")
			return
		}
		if len(text) > 420 {
			writeErr(w, http.StatusBadRequest, "二维码内容长度超过 420 字节上限")
			return
		}
		var svg string
		if rawSize := strings.TrimSpace(r.URL.Query().Get("size")); rawSize != "" {
			if sz, parseErr := strconv.Atoi(rawSize); parseErr == nil && sz >= 120 && sz <= 512 {
				svg = usportal.GenerateQRCodeSVG(text, sz)
			} else {
				svg = usportal.RenderQRSVG(text)
			}
		} else {
			svg = usportal.RenderQRSVG(text)
		}
		w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(svg))
	})
}

func isSafeHTTPURL(raw string) bool {
	u := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://")
}

func isSafePayActionURL(raw string) bool {
	u := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(u, "https://") ||
		strings.HasPrefix(u, "http://") ||
		strings.HasPrefix(u, "weixin://") ||
		strings.HasPrefix(u, "alipays://")
}

func paymentProviderDisplayName(id string) string {
	switch id {
	case payment.ProviderWeChatNative:
		return "微信支付 Native"
	case payment.ProviderAlipay:
		return "支付宝官方"
	case payment.ProviderEpay:
		return "易支付聚合收银"
	case payment.ProviderXunHuPay:
		return "虎皮椒聚合支付"
	case payment.ProviderZhiFuFM:
		return "ZhiFuFM 聚合收银"
	case payment.ProviderLocalSandbox:
		return "本机沙盒体验"
	default:
		return id
	}
}

func renderMobileCashierHTML(
	w http.ResponseWriter,
	statusCode int,
	title string,
	subtitle string,
	ord *membership.RechargeOrder,
	providerName string,
	shortURL string,
	isPending bool,
) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(statusCode)

	badgeColor := "#6b7280"
	badgeBg := "#f3f4f6"
	badgeText := "订单通知"
	if ord != nil {
		if ord.Status == "credited" {
			badgeColor = "#047857"
			badgeBg = "#d1fae5"
			badgeText = "已支付 · 已入账"
		} else if isPending {
			badgeColor = "#b45309"
			badgeBg = "#fef3c7"
			badgeText = "等待支付"
		} else {
			badgeColor = "#b91c1c"
			badgeBg = "#fee2e2"
			badgeText = "已过期 / 关闭"
		}
	}

	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1,maximum-scale=1">`)
	fmt.Fprintf(&b, `<title>%s</title>`, html.EscapeString(title))
	b.WriteString(`<style>
body{margin:0;padding:20px 16px;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,"PingFang SC","Microsoft YaHei",sans-serif;background:#f8fafc;color:#0f172a;display:flex;justify-content:center;align-items:flex-start;min-height:100vh;box-sizing:border-box}
.card{width:100%;max-width:420px;background:#fff;border-radius:16px;padding:24px 20px;box-shadow:0 10px 30px rgba(15,23,42,.08);border:1px solid #e2e8f0}
.badge{display:inline-block;padding:4px 12px;border-radius:999px;font-size:12px;font-weight:600}
h1{margin:12px 0 6px;font-size:20px;line-height:1.3}
.sub{margin:0 0 18px;font-size:13px;color:#475569;line-height:1.5}
.amt{font-size:34px;font-weight:700;margin:8px 0 16px;font-variant-numeric:tabular-nums;color:#0f172a}
.amt small{font-size:18px;margin-right:2px;color:#475569}
.kv{background:#f8fafc;border:1px solid #e2e8f0;border-radius:12px;padding:12px 14px;margin-bottom:16px;font-size:13px}
.kv-row{display:flex;justify-content:space-between;gap:12px;padding:5px 0;border-bottom:1px dashed #e2e8f0}
.kv-row:last-child{border-bottom:0}
.kv-k{color:#64748b;flex:none}
.kv-v{color:#0f172a;font-weight:500;text-align:right;word-break:break-all}
.btn{display:block;width:100%;box-sizing:border-box;text-align:center;text-decoration:none;border:0;border-radius:12px;padding:14px 16px;font-size:16px;font-weight:600;cursor:pointer;margin-bottom:10px}
.btn-primary{background:#2563eb;color:#fff}
.btn-secondary{background:#f1f5f9;color:#1e293b;border:1px solid #cbd5e1;font-size:14px;padding:11px 14px}
.code{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:11px;background:#f1f5f9;padding:8px 10px;border-radius:8px;word-break:break-all;color:#334155;margin:8px 0 12px;max-height:72px;overflow:auto}
.hint{font-size:12px;color:#64748b;text-align:center;margin-top:8px}
</style></head><body><div class="card">`)

	fmt.Fprintf(&b, `<span class="badge" style="color:%s;background:%s">%s</span>`, badgeColor, badgeBg, html.EscapeString(badgeText))
	fmt.Fprintf(&b, `<h1>%s</h1><p class="sub">%s</p>`, html.EscapeString(title), html.EscapeString(subtitle))

	if ord != nil {
		fmt.Fprintf(&b, `<div class="amt"><small>¥</small>%s</div>`, payment.FormatFenToYuan(ord.AmountFen))
		b.WriteString(`<div class="kv">`)
		fmt.Fprintf(&b, `<div class="kv-row"><span class="kv-k">商品名称</span><span class="kv-v">%s</span></div>`, html.EscapeString(ord.ProductName))
		fmt.Fprintf(&b, `<div class="kv-row"><span class="kv-k">支付渠道</span><span class="kv-v">%s</span></div>`, html.EscapeString(providerName))
		fmt.Fprintf(&b, `<div class="kv-row"><span class="kv-k">商户订单号</span><span class="kv-v">%s</span></div>`, html.EscapeString(ord.MerchantOrderNo))
		if ord.ProviderTradeNo != "" {
			fmt.Fprintf(&b, `<div class="kv-row"><span class="kv-k">渠道流水号</span><span class="kv-v">%s</span></div>`, html.EscapeString(ord.ProviderTradeNo))
		}
		if isPending && ord.ExpiresAt != nil {
			rem := int(time.Until(*ord.ExpiresAt).Seconds())
			if rem < 0 {
				rem = 0
			}
			fmt.Fprintf(&b, `<div class="kv-row"><span class="kv-k">剩余支付时间</span><span class="kv-v" id="cd">%02d:%02d</span></div>`, rem/60, rem%60)
		}
		b.WriteString(`</div>`)

		if isPending {
			payAction := strings.TrimSpace(ord.PayCodeURL)
			if isSafePayActionURL(payAction) {
				fmt.Fprintf(&b, `<a class="btn btn-primary" href="%s" rel="noopener noreferrer">立即前往支付</a>`, html.EscapeString(payAction))
			}
			copyTarget := payAction
			if copyTarget == "" {
				copyTarget = shortURL
			}
			if copyTarget != "" {
				fmt.Fprintf(&b, `<div class="code" id="payLink">%s</div>`, html.EscapeString(copyTarget))
				b.WriteString(`<button type="button" class="btn btn-secondary" onclick="copyPayLink()">复制支付链接</button>`)
			}
			b.WriteString(`<div class="hint" id="pollHint">系统每 3 秒自动核验支付状态，支付成功后自动刷新</div>`)

			expUnix := int64(0)
			if ord.ExpiresAt != nil {
				expUnix = ord.ExpiresAt.Unix()
			}
			fmt.Fprintf(&b, `<script>
function copyPayLink(){
  var el=document.getElementById('payLink');
  if(!el)return;
  var txt=el.textContent||'';
  if(navigator.clipboard&&navigator.clipboard.writeText){
    navigator.clipboard.writeText(txt).then(function(){alert('已复制支付链接');}).catch(function(){prompt('请复制支付链接',txt);});
  }else{prompt('请复制支付链接',txt);}
}
(function(){
  var exp=%d;
  var cd=document.getElementById('cd');
  if(exp>0&&cd){
    setInterval(function(){
      var s=Math.max(0,exp-Math.floor(Date.now()/1000));
      var m=Math.floor(s/60),r=s%%60;
      cd.textContent=(m<10?'0':'')+m+':'+(r<10?'0':'')+r;
      if(s<=0){location.reload();}
    },1000);
  }
  var orderNo=%q;
  setInterval(function(){
    fetch('/api/v1/payment/go/'+encodeURIComponent(orderNo)+'?format=json',{cache:'no-store'})
      .then(function(r){return r.json();})
      .then(function(d){if(d&&d.status&&d.status!=='pending'){location.reload();}})
      .catch(function(){});
  },3000);
})();
</script>`, expUnix, ord.MerchantOrderNo)
		}
	}

	b.WriteString(`</div></body></html>`)
	_, _ = w.Write([]byte(b.String()))
}
