package main

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type testWSClient struct {
	conn net.Conn
	rw   *bufio.ReadWriter
}

func dialSupportWS(t *testing.T, rawHTTPURL, pathAndQuery, bearerToken string) (*testWSClient, int) {
	t.Helper()
	u, err := url.Parse(rawHTTPURL)
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	conn, err := net.DialTimeout("tcp", u.Host, 3*time.Second)
	if err != nil {
		t.Fatalf("dial %s: %v", u.Host, err)
	}
	keyBytes := make([]byte, 16)
	_, _ = rand.Read(keyBytes)
	wsKey := base64.StdEncoding.EncodeToString(keyBytes)

	authLine := ""
	if bearerToken != "" {
		authLine = "Authorization: Bearer " + bearerToken + "\r\n"
	}
	reqLines := fmt.Sprintf(
		"GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\nOrigin: http://%s\r\n%s\r\n",
		pathAndQuery, u.Host, wsKey, u.Host, authLine,
	)
	if _, err := conn.Write([]byte(reqLines)); err != nil {
		conn.Close()
		t.Fatalf("write ws handshake: %v", err)
	}

	rw := bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriter(conn))
	statusLine, err := rw.ReadString('\n')
	if err != nil {
		conn.Close()
		t.Fatalf("read ws status: %v", err)
	}
	var statusCode int
	_, _ = fmt.Sscanf(statusLine, "HTTP/1.1 %d", &statusCode)
	for {
		line, err := rw.ReadString('\n')
		if err != nil || line == "\r\n" || line == "\n" {
			break
		}
	}
	if statusCode != http.StatusSwitchingProtocols {
		conn.Close()
		return nil, statusCode
	}
	return &testWSClient{conn: conn, rw: rw}, statusCode
}

func (c *testWSClient) Close() {
	if c != nil && c.conn != nil {
		_ = c.conn.Close()
	}
}

func (c *testWSClient) ReadJSONEvent(t *testing.T, timeout time.Duration) map[string]any {
	t.Helper()
	_ = c.conn.SetReadDeadline(time.Now().Add(timeout))
	for {
		var hdr [2]byte
		if _, err := io.ReadFull(c.rw, hdr[:]); err != nil {
			t.Fatalf("read ws frame header: %v", err)
		}
		opcode := hdr[0] & 0x0F
		masked := (hdr[1] & 0x80) != 0
		payloadLen := int64(hdr[1] & 0x7F)
		switch payloadLen {
		case 126:
			var ext uint16
			if err := binary.Read(c.rw, binary.BigEndian, &ext); err != nil {
				t.Fatalf("read ws len16: %v", err)
			}
			payloadLen = int64(ext)
		case 127:
			var ext uint64
			if err := binary.Read(c.rw, binary.BigEndian, &ext); err != nil {
				t.Fatalf("read ws len64: %v", err)
			}
			payloadLen = int64(ext)
		}
		var maskKey [4]byte
		if masked {
			if _, err := io.ReadFull(c.rw, maskKey[:]); err != nil {
				t.Fatalf("read ws mask: %v", err)
			}
		}
		payload := make([]byte, payloadLen)
		if payloadLen > 0 {
			if _, err := io.ReadFull(c.rw, payload); err != nil {
				t.Fatalf("read ws payload: %v", err)
			}
		}
		if masked {
			for i := range payload {
				payload[i] ^= maskKey[i%4]
			}
		}
		if opcode == 0x1 {
			var obj map[string]any
			if err := json.Unmarshal(payload, &obj); err != nil {
				t.Fatalf("unmarshal ws json %q: %v", string(payload), err)
			}
			return obj
		}
	}
}

func TestWebmasterConsoleEndToEndServerAndRealtimeSupport(t *testing.T) {
	dir := t.TempDir()
	webDir := resolveCanonicalWebDir()
	repoRoot := filepath.Clean(filepath.Join(webDir, "..", ".."))
	websiteDir := filepath.Join(repoRoot, "apps", "website")
	adminDir := filepath.Join(repoRoot, "apps", "webmaster-admin")

	app, err := BuildApp(AppConfig{
		Mode:       "server",
		DataDir:    dir,
		WebDir:     webDir,
		WebsiteDir: websiteDir,
		AdminDir:   adminDir,
		PublicURL:  "https://huahua-webmaster.test",
	})
	if err != nil {
		t.Fatalf("BuildApp(server): %v", err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()

	adminTok, _ := bootstrapAdminHelper(t, app, srv.URL, "wm_admin", "Admin#2026!")
	memberTok, _ := registerHelper(t, srv.URL, "wm_member", "Member#2026!", "剪辑师小鹿")

	doReq := func(method, path, tok, visitorID string, payload any) (*http.Response, map[string]any, string) {
		t.Helper()
		var body io.Reader
		if payload != nil {
			raw, _ := json.Marshal(payload)
			body = bytes.NewReader(raw)
		}
		req, err := http.NewRequest(method, srv.URL+path, body)
		if err != nil {
			t.Fatalf("new req: %v", err)
		}
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		if visitorID != "" {
			req.Header.Set("X-Huahua-Session-Token", visitorID)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("do %s %s: %v", method, path, err)
		}
		rawBytes, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		var parsed map[string]any
		_ = json.Unmarshal(rawBytes, &parsed)
		return resp, parsed, string(rawBytes)
	}

	// 1. Verify standalone /admin/ static console & /website/support-hub.js serving
	for _, asset := range []string{
		"/admin/",
		"/admin/app.js",
		"/admin/styles.css",
		"/website/index.html",
		"/website/support-hub.js",
	} {
		r, err := http.Get(srv.URL + asset)
		if err != nil {
			t.Fatalf("GET %s: %v", asset, err)
		}
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		if r.StatusCode != http.StatusOK || len(b) == 0 {
			t.Fatalf("expected 200 non-empty for %s, got %d (%d bytes)", asset, r.StatusCode, len(b))
		}
	}

	// 2. Strict RBAC on /api/v1/webmaster/*
	resp, _, _ := doReq("GET", "/api/v1/webmaster/dashboard", "", "", nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated /api/v1/webmaster/dashboard, got %d", resp.StatusCode)
	}
	resp, _, _ = doReq("GET", "/api/v1/webmaster/dashboard", memberTok, "", nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for member /api/v1/webmaster/dashboard, got %d", resp.StatusCode)
	}
	resp, dashData, _ := doReq("GET", "/api/v1/webmaster/dashboard", adminTok, "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for admin /api/v1/webmaster/dashboard, got %d", resp.StatusCode)
	}
	dashObj, _ := dashData["dashboard"].(map[string]any)
	kpisObj, _ := dashObj["kpis"].(map[string]any)
	if int(kpisObj["totalTools"].(float64)) != 45 {
		t.Fatalf("expected 45 totalTools in webmaster dashboard kpis, got %v", kpisObj["totalTools"])
	}
	maintList, _ := dashObj["maintenanceItems"].([]any)
	if len(maintList) == 0 {
		t.Fatalf("expected non-empty maintenanceItems radar")
	}

	// 3. Announcement Authoring & Publishing Studio -> syncs to Website + Desktop Studio + Portal SiteConfig
	resp, annRes, _ := doReq("POST", "/api/v1/webmaster/announcements", adminTok, "", map[string]any{
		"title":         "花花工具箱全端后台上线通知",
		"marqueeText":   "欢迎使用实时客服与在线反馈中心",
		"content":       "站长可在 /admin/ 或桌面端『站长后台设置』实时查看全站数据并回复用户。",
		"level":         "important",
		"category":      "version",
		"showOnWebsite": true,
		"popupOnBoot":   true,
		"pinned":        true,
		"published":     true,
	})
	if resp.StatusCode != http.StatusOK || annRes["ok"] != true {
		t.Fatalf("publish announcement failed: %d %v", resp.StatusCode, annRes)
	}

	resp, pubAnn, _ := doReq("GET", "/api/v1/site/announcements", "", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/site/announcements status=%d", resp.StatusCode)
	}
	webAnn, _ := pubAnn["websiteAnnouncement"].(map[string]any)
	if webAnn["title"] != "花花工具箱全端后台上线通知" {
		t.Fatalf("expected public websiteAnnouncement title synced, got %v", webAnn["title"])
	}

	resp, studioAnn, _ := doReq("GET", "/api/v1/studio/announcements", memberTok, "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/studio/announcements status=%d", resp.StatusCode)
	}
	stAnnObj, _ := studioAnn["announcement"].(map[string]any)
	if stAnnObj["title"] != "花花工具箱全端后台上线通知" {
		t.Fatalf("expected desktop studio announcement synced, got %v", stAnnObj["title"])
	}

	// 4. Contact Us Configuration + Visitor Inquiry Ticket + Admin Reply
	resp, _, _ = doReq("POST", "/api/v1/webmaster/contact/config", adminTok, "", map[string]any{
		"brandTitle":      "花花工具箱站长直通车",
		"supportWeChat":   "huahua_support_vip",
		"supportEmail":    "support@huahua.studio",
		"businessEmail":   "bd@huahua.studio",
		"officialQqGroup": "77889900",
		"workingHours":    "周一至周日 09:00 - 23:00",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update contact config failed: %d", resp.StatusCode)
	}

	visitorToken := "vis_site_guest_2026"
	resp, tkCreate, _ := doReq("POST", "/api/v1/site/contact/tickets", "", visitorToken, map[string]any{
		"authorName":    "短剧工作室陈导",
		"category":      "business",
		"contactWay":    "微信 director_chen",
		"subject":       "咨询 20 台电脑一机一码批量授权",
		"content":       "我们团队有 20 位剪辑师需要开通专业版，请问支持对公转账吗？",
		"clientSurface": "website",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("visitor submit contact ticket failed: %d %v", resp.StatusCode, tkCreate)
	}
	tkObj, _ := tkCreate["ticket"].(map[string]any)
	ticketID, _ := tkObj["id"].(string)

	resp, tkReplyRes, _ := doReq("POST", "/api/v1/webmaster/contact/tickets", adminTok, "", map[string]any{
		"ticketId": ticketID,
		"status":   "resolved",
		"reply":    "陈导您好！支持对公转账与专票开具，已添加您的微信沟通。",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin reply contact ticket failed: %d %v", resp.StatusCode, tkReplyRes)
	}

	resp, visitorTickets, _ := doReq("GET", "/api/v1/site/contact/tickets", "", visitorToken, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("visitor list contact tickets failed: %d", resp.StatusCode)
	}
	vList, _ := visitorTickets["tickets"].([]any)
	if len(vList) != 1 || vList[0].(map[string]any)["status"] != "resolved" {
		t.Fatalf("expected visitor to see resolved ticket, got %v", vList)
	}

	// 5. Public/Website Bug Feedback + Screenshot Upload + Admin Triage Receipt + Visitor Ack
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	fw, _ := mw.CreateFormFile("file", "glitch.png")
	_, _ = fw.Write(makeTinyTestPNG(t))
	_ = mw.Close()

	upReq, _ := http.NewRequest("POST", srv.URL+"/api/v1/site/bug-reports/upload", &mpBuf)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upReq.Header.Set("X-Huahua-Session-Token", visitorToken)
	upResp, err := http.DefaultClient.Do(upReq)
	if err != nil {
		t.Fatalf("upload public bug screenshot: %v", err)
	}
	var upData map[string]any
	_ = json.NewDecoder(upResp.Body).Decode(&upData)
	upResp.Body.Close()
	if upResp.StatusCode != http.StatusOK {
		t.Fatalf("upload bug screenshot status=%d %v", upResp.StatusCode, upData)
	}
	shotID, _ := upData["screenshot"].(map[string]any)["fileId"].(string)

	resp, bugCreate, _ := doReq("POST", "/api/v1/site/bug-reports", "", visitorToken, map[string]any{
		"title":         "官网下载页高分屏缩放按钮换行",
		"module":        "官网与下载支付",
		"severity":      "high",
		"contactWay":    "director_chen@example.com",
		"clientSurface": "website",
		"authorName":    "陈导",
		"steps":         "在 2560x1440 150% 缩放下打开下载弹窗观察按钮布局。",
		"screenshotIds": []string{shotID},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("submit public bug report failed: %d %v", resp.StatusCode, bugCreate)
	}
	bugID, _ := bugCreate["report"].(map[string]any)["id"].(string)

	resp, bugReply, _ := doReq("POST", "/api/v1/webmaster/bugs", adminTok, "", map[string]any{
		"reportId": bugID,
		"status":   "fixed",
		"reply":    "感谢反馈！高分屏响应式按钮间距已在 v7.0.1 修复上线。",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin reply bug report failed: %d %v", resp.StatusCode, bugReply)
	}

	resp, bugCheck, _ := doReq("GET", "/api/v1/site/bug-reports", "", visitorToken, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("visitor get bug reports failed: %d", resp.StatusCode)
	}
	unreadBugList, _ := bugCheck["unreadReplies"].([]any)
	if len(unreadBugList) != 1 {
		t.Fatalf("expected 1 unread bug repair receipt for visitor, got %d", len(unreadBugList))
	}

	resp, _, _ = doReq("POST", "/api/v1/site/bug-reports/ack", "", visitorToken, map[string]any{"reportId": bugID})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("visitor ack bug receipt failed: %d", resp.StatusCode)
	}

	// 6. Real-Time Bi-directional WebSocket Live Support (/ws/support)
	if badWS, code := dialSupportWS(t, srv.URL, "/ws/support?role=admin", memberTok); code != http.StatusForbidden {
		badWS.Close()
		t.Fatalf("expected non-admin role=admin ws upgrade to return 403, got %d", code)
	}

	adminWS, code := dialSupportWS(t, srv.URL, "/ws/support?role=admin", adminTok)
	if code != http.StatusSwitchingProtocols {
		t.Fatalf("expected admin ws 101 Switching Protocols, got %d", code)
	}
	defer adminWS.Close()
	adminHello := adminWS.ReadJSONEvent(t, 3*time.Second)
	if adminHello["type"] != "support.presence" || adminHello["adminOnline"] != true {
		t.Fatalf("unexpected admin ws presence hello: %v", adminHello)
	}

	// Open visitor support session via REST
	resp, sessRes, _ := doReq("POST", "/api/v1/site/support/session", "", visitorToken, map[string]any{
		"visitorId":     visitorToken,
		"displayName":   "陈导",
		"contactHint":   "微信 director_chen",
		"clientSurface": "website",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("open support session failed: %d %v", resp.StatusCode, sessRes)
	}
	sessionID, _ := sessRes["session"].(map[string]any)["id"].(string)

	userWS, code := dialSupportWS(t, srv.URL, "/ws/support?role=user&sessionId="+url.QueryEscape(sessionID)+"&visitorId="+url.QueryEscape(visitorToken), "")
	if code != http.StatusSwitchingProtocols {
		t.Fatalf("expected user ws 101 Switching Protocols, got %d", code)
	}
	defer userWS.Close()
	userHello := userWS.ReadJSONEvent(t, 3*time.Second)
	if userHello["type"] != "support.presence" || userHello["adminOnline"] != true {
		t.Fatalf("expected user ws to see adminOnline=true, got %v", userHello)
	}

	// User sends real-time message -> Admin receives it immediately over WebSocket
	resp, _, _ = doReq("POST", "/api/v1/site/support/messages", "", visitorToken, map[string]any{
		"sessionId": sessionID,
		"visitorId": visitorToken,
		"content":   "站长你好，能帮我看看刚才提交的团队采购工单吗？",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("user send support message failed: %d", resp.StatusCode)
	}

	receivedByAdmin := false
	for i := 0; i < 8; i++ {
		ev := adminWS.ReadJSONEvent(t, 3*time.Second)
		if ev["type"] == "support.message" && ev["sessionId"] == sessionID {
			msgMap, _ := ev["message"].(map[string]any)
			if strings.Contains(fmt.Sprint(msgMap["content"]), "团队采购工单") {
				receivedByAdmin = true
				break
			}
		}
	}
	if !receivedByAdmin {
		t.Fatalf("admin websocket did not receive user support.message event")
	}

	// Admin replies -> User receives it immediately over WebSocket
	resp, _, _ = doReq("POST", "/api/v1/webmaster/support/reply", adminTok, "", map[string]any{
		"sessionId": sessionID,
		"content":   "收到！我已经看到您的工单并回复了专属方案，现在为您协助开通。",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin reply support message failed: %d", resp.StatusCode)
	}

	receivedByUser := false
	for i := 0; i < 8; i++ {
		ev := userWS.ReadJSONEvent(t, 3*time.Second)
		if ev["type"] == "support.message" && ev["sessionId"] == sessionID {
			msgMap, _ := ev["message"].(map[string]any)
			if msgMap["senderRole"] == "admin" && strings.Contains(fmt.Sprint(msgMap["content"]), "专属方案") {
				receivedByUser = true
				break
			}
		}
	}
	if !receivedByUser {
		t.Fatalf("user websocket did not receive admin support.message reply")
	}
}
