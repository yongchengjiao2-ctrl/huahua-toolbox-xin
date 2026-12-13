package usportal

import (
	"fmt"
	"html"
	"net/http"
	"strings"
	"time"
)

// 桌面端 Google 登录：客户端生成一次性 pollKey，用系统浏览器打开
// /api/v1/portal/auth/google/start?mode=desktop&pollKey=...，授权完成后票据记在 pollKey 下，
// 客户端轮询 /api/v1/portal/auth/oauth/poll?key=... 取回票据，再走 /oauth/exchange 换登录令牌。
// （Google 不允许在内嵌浏览器里登录，桌面窗口也收不到网页的 postMessage。）

type desktopOAuthResult struct {
	Code      string
	Error     string
	ExpiresAt time.Time
}

func validDesktopPollKey(k string) bool {
	if len(k) < 32 || len(k) > 128 {
		return false
	}
	for _, c := range k {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func (s *Service) putDesktopOAuthResult(key, code, errMsg string) {
	now := s.now()
	s.oauthFlowMu.Lock()
	defer s.oauthFlowMu.Unlock()
	if s.desktopOAuth == nil {
		s.desktopOAuth = make(map[string]*desktopOAuthResult)
	}
	for k, v := range s.desktopOAuth {
		if !now.Before(v.ExpiresAt) {
			delete(s.desktopOAuth, k)
		}
	}
	s.desktopOAuth[key] = &desktopOAuthResult{Code: code, Error: errMsg, ExpiresAt: now.Add(googleOAuthStateTTL)}
}

func (s *Service) takeDesktopOAuthResult(key string) (*desktopOAuthResult, bool) {
	now := s.now()
	s.oauthFlowMu.Lock()
	defer s.oauthFlowMu.Unlock()
	v, ok := s.desktopOAuth[key]
	if !ok {
		return nil, false
	}
	delete(s.desktopOAuth, key)
	if !now.Before(v.ExpiresAt) {
		return nil, false
	}
	return v, true
}

// finishGoogleFlow 收尾 Google 回调：网页端走原来的回跳页；桌面端把结果记下等客户端来取。
func (s *Service) finishGoogleFlow(w http.ResponseWriter, status int, st *googleOAuthState, ticketCode, errMsg string) {
	if st == nil || st.Mode != "desktop" || st.PollKey == "" {
		ret, mode, origin := "/website/", "redirect", ""
		if st != nil {
			ret, mode, origin = st.ReturnTo, st.Mode, st.Origin
		}
		s.writeOAuthBridgeHTML(w, status, "google", ticketCode, errMsg, ret, mode, origin)
		return
	}
	s.putDesktopOAuthResult(st.PollKey, ticketCode, errMsg)
	title := "登录成功"
	heading := "已登录，请回到花花工具箱"
	sub := "这个页面可以关闭了。"
	icon := "✅"
	if errMsg != "" {
		title = "登录未完成"
		heading = errMsg
		sub = "请回到花花工具箱重新点击「使用 Google 登录」。"
		icon = "⚠️"
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8" /><meta name="viewport" content="width=device-width,initial-scale=1" /><title>%s</title></head>
<body style="font-family:-apple-system,BlinkMacSystemFont,'Segoe UI','PingFang SC',sans-serif;background:#faf7f2;color:#2b2118;display:flex;align-items:center;justify-content:center;min-height:100vh;margin:0;padding:20px">
<div style="max-width:420px;width:100%%;text-align:center;padding:32px 26px;background:#fff;border:1px solid #f0e4d4;border-radius:18px;box-shadow:0 18px 40px rgba(120,80,30,.12)">
<div style="font-size:34px;margin-bottom:10px">%s</div>
<h2 style="margin:0 0 8px;font-size:19px">%s</h2>
<p style="color:#8a7a68;font-size:13.5px;line-height:1.6;margin:0">%s</p>
</div>
<script>setTimeout(function(){try{window.close()}catch(e){}},1500)</script>
</body></html>`, html.EscapeString(title), icon, html.EscapeString(heading), html.EscapeString(sub))
}

// handleOAuthDesktopPoll 供桌面端轮询：pending / ok(code) / error。票据只能取一次。
func (s *Service) handleOAuthDesktopPoll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writePortalErr(w, newPortalError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET 请求", nil))
		return
	}
	key := strings.TrimSpace(r.URL.Query().Get("key"))
	if !validDesktopPollKey(key) {
		writePortalErr(w, newPortalError(http.StatusBadRequest, ErrCodeInvalidRequest, "参数无效", nil))
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	res, ok := s.takeDesktopOAuthResult(key)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"status": "pending"})
		return
	}
	if res.Error != "" || res.Code == "" {
		writeJSON(w, http.StatusOK, map[string]any{"status": "error", "error": firstNonEmpty(res.Error, "登录未完成")})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "code": res.Code})
}
