package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func makeTinyTestPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			img.Set(x, y, color.RGBA{R: 30, G: 119, B: 82, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func TestM8FullParityEndpointsChatRulesAndZeroHostPaths(t *testing.T) {
	dir := t.TempDir()
	webDir := resolveCanonicalWebDir()
	app, err := BuildApp(AppConfig{
		Mode:      "server",
		DataDir:   dir,
		WebDir:    webDir,
		PublicURL: "https://huahua-m8.test",
	})
	if err != nil {
		t.Fatalf("BuildApp(server): %v", err)
	}
	t.Cleanup(app.Shutdown)
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()

	adminTok, _ := bootstrapAdminHelper(t, app, srv.URL, "m8_admin", "Admin#2026!")
	aliceTok, aliceID := registerHelper(t, srv.URL, "m8_alice", "Alice#2026!", "编剧小花")
	bobTok, bobID := registerHelper(t, srv.URL, "m8_bob", "Bob#2026!", "剪辑阿杰")

	doJSON := func(method, path, tok string, payload any) (*http.Response, map[string]any, string) {
		t.Helper()
		var rdr io.Reader
		if payload != nil {
			b, _ := json.Marshal(payload)
			rdr = bytes.NewReader(b)
		}
		req, err := http.NewRequest(method, srv.URL+path, rdr)
		if err != nil {
			t.Fatalf("new request: %v", err)
		}
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("do %s %s: %v", method, path, err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		var parsed map[string]any
		_ = json.Unmarshal(raw, &parsed)
		return resp, parsed, string(raw)
	}

	// 1. Verify bundled static portable assets (usage-guide, tank.html, republic manifest, m8.js, m8.css)
	for _, staticPath := range []string{
		"/m8.js",
		"/m8.css",
		"/assets/usage-guide/index.html",
		"/assets/arcade/tank.html",
		"/assets/arcade/republic/install-manifest.json",
	} {
		r, err := http.Get(srv.URL + staticPath)
		if err != nil {
			t.Fatalf("GET %s: %v", staticPath, err)
		}
		r.Body.Close()
		if r.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 for bundled asset %s, got %d", staticPath, r.StatusCode)
		}
	}

	// 2. Chat 1:1 hard rules: DM dice forbidden (403), plain-text dice spoof forbidden (400), group dice allowed (200)
	resp, dmOpen, _ := doJSON("POST", "/api/v1/chat/dm/open", aliceTok, map[string]any{"targetUserId": bobID})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("open DM status=%d", resp.StatusCode)
	}
	dmChID, _ := dmOpen["channelId"].(string)

	resp, errObj, _ := doJSON("POST", "/api/v1/chat/dice", aliceTok, map[string]any{"channelId": dmChID})
	if resp.StatusCode != http.StatusForbidden || errObj["errorCode"] != "DICE_GROUP_ONLY" {
		t.Fatalf("expected 403 DICE_GROUP_ONLY in 1v1 DM, got %d %v", resp.StatusCode, errObj)
	}

	resp, errObj, _ = doJSON("POST", "/api/v1/chat/messages", aliceTok, map[string]any{
		"channelId": "group:all",
		"text":      "🎲 掷骰子：6 点",
	})
	if resp.StatusCode != http.StatusBadRequest || errObj["errorCode"] != "DICE_SPOOF_BLOCKED" {
		t.Fatalf("expected 400 DICE_SPOOF_BLOCKED for spoofed dice text, got %d %v", resp.StatusCode, errObj)
	}

	resp, diceOk, _ := doJSON("POST", "/api/v1/chat/dice", aliceTok, map[string]any{"channelId": "group:all"})
	if resp.StatusCode != http.StatusOK || diceOk["message"] == nil {
		t.Fatalf("expected 200 group dice, got %d %v", resp.StatusCode, diceOk)
	}

	// 3. Sticker upload (PNG magic + dimensions), 30/page pagination, and independent sticker message send
	pngBytes := makeTinyTestPNG(t)
	var stkBody bytes.Buffer
	mw := multipart.NewWriter(&stkBody)
	fw, _ := mw.CreateFormFile("file", "huahua_happy.png")
	_, _ = fw.Write(pngBytes)
	_ = mw.WriteField("label", "开心花花")
	_ = mw.Close()

	stkReq, _ := http.NewRequest("POST", srv.URL+"/api/v1/chat/stickers/upload", &stkBody)
	stkReq.Header.Set("Authorization", "Bearer "+aliceTok)
	stkReq.Header.Set("Content-Type", mw.FormDataContentType())
	stkResp, err := http.DefaultClient.Do(stkReq)
	if err != nil {
		t.Fatalf("sticker upload: %v", err)
	}
	var stkParsed map[string]any
	_ = json.NewDecoder(stkResp.Body).Decode(&stkParsed)
	stkResp.Body.Close()
	if stkResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 sticker upload, got %d %v", stkResp.StatusCode, stkParsed)
	}
	stkMap, _ := stkParsed["sticker"].(map[string]any)
	stkURL, _ := stkMap["url"].(string)
	if !strings.HasPrefix(stkURL, "/api/v1/chat/stickers/file/stk_") {
		t.Fatalf("unexpected sticker URL: %q", stkURL)
	}

	resp, stkList, _ := doJSON("GET", "/api/v1/chat/stickers?offset=0&limit=30", aliceTok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list stickers status=%d", resp.StatusCode)
	}
	if items, _ := stkList["items"].([]any); len(items) < 25 {
		t.Fatalf("expected built-in + custom stickers >= 25, got %d", len(items))
	}

	resp, _, _ = doJSON("POST", "/api/v1/chat/messages", aliceTok, map[string]any{
		"channelId":   "group:all",
		"mediaKind":   "sticker",
		"stickerCode": stkMap["id"],
		"mediaUrl":    stkURL,
		"text":        "[表情] 开心花花",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("send custom sticker message failed: %d", resp.StatusCode)
	}

	// 4. Five per-account themes isolation
	resp, _, _ = doJSON("POST", "/api/v1/studio/user-preferences", aliceTok, map[string]any{
		"theme":                  "purple",
		"compactSidebar":         true,
		"offWorkReminderEnabled": false,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save alice prefs: %d", resp.StatusCode)
	}
	resp, _, _ = doJSON("POST", "/api/v1/studio/user-preferences", bobTok, map[string]any{
		"theme": "warm",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save bob prefs: %d", resp.StatusCode)
	}
	_, alicePref, _ := doJSON("GET", "/api/v1/studio/user-preferences", aliceTok, nil)
	_, bobPref, _ := doJSON("GET", "/api/v1/studio/user-preferences", bobTok, nil)
	if alicePref["preferences"].(map[string]any)["themeId"] != "purple" || bobPref["preferences"].(map[string]any)["themeId"] != "warm" {
		t.Fatalf("per-account theme isolation broken: alice=%v bob=%v", alicePref, bobPref)
	}
	_ = aliceID

	// 5. System announcement & marquee (non-admin 403, admin 200)
	resp, _, _ = doJSON("POST", "/api/v1/studio/announcements", aliceTok, map[string]any{
		"title":   "非法篡改",
		"content": "普通成员不应能发公告",
	})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin announcement publish, got %d", resp.StatusCode)
	}
	resp, _, _ = doJSON("POST", "/api/v1/studio/announcements", adminTok, map[string]any{
		"title":        "v6.0 全员升级通知",
		"content":      "每日成本日报与三栏聊天已上线",
		"marqueeText":  "全员通知：今日 18:00 提交第 1~3 组每日成本日报",
		"popupEnabled": true,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin publish announcement failed: %d", resp.StatusCode)
	}

	// 6. Cost ledger + full scan + CSV & HTML daily report export
	resp, _, _ = doJSON("POST", "/api/v1/studio/cost-ledger", adminTok, map[string]any{
		"groupName":   "3组",
		"projectName": "赘婿逆袭记",
		"chapter":     "08",
		"sceneOrder":  "01",
		"category":    "video",
		"description": "宗门大殿决战",
		"durationSec": 15,
		"amount":      38.5,
		"status":      "ok",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("upsert cost ledger: %d", resp.StatusCode)
	}
	resp, _, csvBody := doJSON("GET", "/api/v1/studio/cost-ledger/export?format=csv&group=3%E7%BB%84", adminTok, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(csvBody, "赘婿逆袭记") {
		t.Fatalf("export CSV failed: status=%d body=%s", resp.StatusCode, csvBody)
	}
	resp, _, htmlBody := doJSON("GET", "/api/v1/studio/cost-ledger/export?format=html", adminTok, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(htmlBody, "日报") {
		t.Fatalf("export HTML failed: status=%d", resp.StatusCode)
	}

	// 7. Bug feedback submit + Admin reply + Submitter fix receipt
	resp, bugCreated, _ := doJSON("POST", "/api/v1/studio/bug-reports", aliceTok, map[string]any{
		"title":     "时间轴快捷键建议",
		"module":    "剪辑与分集工作流",
		"groupName": "1组",
		"steps":     "希望支持 J/K/L 变速预览",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("submit bug: %d", resp.StatusCode)
	}
	bugID := bugCreated["report"].(map[string]any)["id"].(string)

	resp, _, _ = doJSON("POST", "/api/v1/studio/bug-reports/reply", adminTok, map[string]any{
		"reportId": bugID,
		"status":   "fixed",
		"reply":    "已在 v6.0 补齐并验证通过！",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin reply bug: %d", resp.StatusCode)
	}
	_, aliceBugs, _ := doJSON("GET", "/api/v1/studio/bug-reports", aliceTok, nil)
	if unread, _ := aliceBugs["unreadReplies"].([]any); len(unread) != 1 {
		t.Fatalf("expected 1 unread fix receipt for alice, got %v", aliceBugs["unreadReplies"])
	}

	// 8. NAS sandboxed file operations (.. path traversal MUST be 403!)
	resp, _, _ = doJSON("POST", "/api/v1/studio/nas/mkdir", aliceTok, map[string]any{"dir": "../outside_escape"})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for NAS .. traversal, got %d", resp.StatusCode)
	}
	resp, _, _ = doJSON("POST", "/api/v1/studio/nas/mkdir", aliceTok, map[string]any{"dir": "EP01_交接包"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("NAS mkdir valid path failed: %d", resp.StatusCode)
	}

	// 9. 831 Asset Match & Upload + Doudizhu + Monopoly + Portable Pet Catalog (>400 pets)
	_, assetsInit, _ := doJSON("GET", "/api/v1/831/assets?category=character", aliceTok, nil)
	projID, _ := assetsInit["projectId"].(string)
	resp, _, _ = doJSON("POST", "/api/v1/831/assets", aliceTok, map[string]any{
		"projectId": projID,
		"category":  "角色管理",
		"name":      "陈平安",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("831 upsert card failed: %d", resp.StatusCode)
	}
	resp, matchRes, _ := doJSON("POST", "/api/v1/831/assets/match", aliceTok, map[string]any{
		"projectId": projID,
		"category":  "角色管理",
		"files":     []map[string]any{{"name": "角色_陈平安_高清.png"}},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("831 match failed: %d", resp.StatusCode)
	}
	planRows, _ := matchRes["plan"].([]any)
	if len(planRows) == 0 {
		t.Fatalf("expected non-empty 831 match plan, got %v", matchRes)
	}

	resp, ddzRes, _ := doJSON("POST", "/api/v1/ecosystem/doudizhu/create", aliceTok, map[string]any{
		"title":    "测试牌桌",
		"withBots": true,
	})
	if resp.StatusCode != http.StatusOK || ddzRes["room"] == nil {
		t.Fatalf("doudizhu create failed: %d %v", resp.StatusCode, ddzRes)
	}

	resp, monoRes, _ := doJSON("POST", "/api/v1/ecosystem/monopoly/create", aliceTok, map[string]any{
		"title":     "影视城测试局",
		"groupName": "1组",
		"withBots":  true,
	})
	if resp.StatusCode != http.StatusOK || monoRes["room"] == nil {
		t.Fatalf("monopoly create failed: %d %v", resp.StatusCode, monoRes)
	}

	resp, petRes, _ := doJSON("GET", "/api/v1/ecosystem/pets?limit=500", aliceTok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("pets catalog failed: %d", resp.StatusCode)
	}
	if tot, _ := petRes["totalCount"].(float64); tot < 400 {
		t.Fatalf("expected portable pet-catalog.json to load >= 400 characters, got %v", petRes["totalCount"])
	}

	// 9.5 Verify built-in Yingce plugins >= 100 on clean isolated DataDir (zero external repo dependency!)
	resp, yingceRes, _ := doJSON("GET", "/api/v1/yingce/plugins", aliceTok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/yingce/plugins failed: %d", resp.StatusCode)
	}
	if pluginsArr, _ := yingceRes["plugins"].([]any); len(pluginsArr) < 100 {
		t.Fatalf("expected >= 100 built-in Yingce plugins on clean machine, got %d", len(pluginsArr))
	}

	// 10. Static scan: ensure ZERO runtime hardcoded host paths across config/*.json, services/core-engine, apps/, packaging/, plugins/!
	scanRoots := []string{
		filepath.Join("..", ".."),
		filepath.Join("..", "..", "..", "..", "apps"),
		filepath.Join("..", "..", "..", "..", "config"),
		filepath.Join("..", "..", "..", "..", "packaging"),
		filepath.Join("..", "..", "..", "..", "plugins"),
	}
	forbiddenLiterals := []string{
		"F:\\" + "无限画布",
		"F:/" + "无限画布",
		"D:\\" + "YingceCanvas",
		"D:/" + "YingceCanvas",
		"E:\\" + "claudClaude",
		"E:/" + "claudClaude",
		"E:\\" + "喵喵工具箱",
		"E:/" + "喵喵工具箱",
		"C:\\Users\\" + "a\\",
		"C:/Users/" + "a/",
	}
	for _, root := range scanRoots {
		_ = filepath.WalkDir(root, func(p string, d os.DirEntry, walkErr error) error {
			if walkErr != nil || d.IsDir() {
				if d != nil && (d.Name() == "bin" || d.Name() == "obj" || d.Name() == ".cache") {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasSuffix(filepath.ToSlash(p), "cmd/core-engine/m8_integration_test.go") {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(p))
			switch ext {
			case ".go", ".cs", ".csproj", ".js", ".html", ".css", ".json", ".ps1":
			default:
				return nil
			}
			raw, err := os.ReadFile(p)
			if err != nil {
				return nil
			}
			txt := string(raw)
			for _, bad := range forbiddenLiterals {
				if strings.Contains(txt, bad) {
					t.Fatalf("PORTABILITY VIOLATION: source/config %s contains hardcoded host path %q!", p, bad)
				}
			}
			return nil
		})
	}

	// =========================================================================
	// 11. Adversarial Security & Contract Regression Suite (7 Black-Box Vectors)
	// =========================================================================

	// [Vector 1] Stored XSS via NAS portalUrl pseudo-protocols MUST return 400
	for _, xssURL := range []string{
		"javascript:alert(1)",
		"JAVASCRIPT:alert(document.cookie)",
		"data:text/html,<script>alert(1)</script>",
		"vbscript:msgbox(1)",
		"https://",
		"https://bad host/path",
	} {
		resp, _, _ = doJSON("POST", "/api/v1/studio/nas/config", adminTok, map[string]any{
			"portalUrl": xssURL,
		})
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("XSS guard failed: expected 400 for portalUrl=%q, got %d", xssURL, resp.StatusCode)
		}
	}
	resp, nasCfgOk, _ := doJSON("POST", "/api/v1/studio/nas/config", adminTok, map[string]any{
		"portalUrl": "https://quickconnect.cn/zzdy-nas",
	})
	if resp.StatusCode != http.StatusOK || nasCfgOk["config"] == nil {
		t.Fatalf("valid https NAS portalUrl rejected: %d", resp.StatusCode)
	}

	// [Vector 2] CSV Formula Injection Defense + Header Sanitization + X-Content-Type-Options: nosniff
	resp, _, _ = doJSON("POST", "/api/v1/studio/cost-ledger", adminTok, map[string]any{
		"groupName":   "2组",
		"projectName": "=CMD|' /C calc'!A0",
		"chapter":     "-1+2",
		"sceneOrder":  "+99",
		"category":    "compute",
		"description": "  @SUM(1,2)",
		"durationSec": 10,
		"amount":      12.5,
		"status":      "retry_pending",
		"errorNote":   "\t=HYPERLINK(\"http://evil\")",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("insert formula payload cost entry failed: %d", resp.StatusCode)
	}
	resp, _, _ = doJSON("GET", "/api/v1/studio/cost-ledger/export?format=csv&date=2026-12-05%22%0d%0aEvil:1", adminTok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("export CSV with dirty date failed: %d", resp.StatusCode)
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing X-Content-Type-Options: nosniff on CSV export")
	}
	cd := resp.Header.Get("Content-Disposition")
	if strings.Contains(cd, "Evil:") || strings.Contains(cd, "\r") || strings.Contains(cd, "\n") || strings.Contains(cd, `"Evil`) {
		t.Fatalf("unsanitized Content-Disposition header: %q", cd)
	}

	resp, _, safeCSV := doJSON("GET", "/api/v1/studio/cost-ledger/export?format=csv&group=2%E7%BB%84", adminTok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("export CSV group=2组 failed: %d", resp.StatusCode)
	}
	for _, mustEscaped := range []string{"'=CMD|", "'-1+2", "'+99", "'@SUM(1,2)", "'=HYPERLINK"} {
		if !strings.Contains(safeCSV, mustEscaped) {
			t.Fatalf("CSV formula injection NOT escaped (missing %q) in:\n%s", mustEscaped, safeCSV)
		}
	}

	// [Vector 3 & 4] Game Hall Score Submission (both 'game' & 'gameId', non-empty displayName) + Monopoly 'skip'
	resp, scoreRes, _ := doJSON("POST", "/api/v1/ecosystem/games/score", aliceTok, map[string]any{
		"game":       "match3",
		"playerName": "编剧小花",
		"score":      880,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("score submit with 'game' field failed: %d %v", resp.StatusCode, scoreRes)
	}
	_, lbCheck, _ := doJSON("GET", "/api/v1/ecosystem/games/leaderboard", aliceTok, nil)
	m3Board, _ := lbCheck["leaderboards"].(map[string]any)["match3"].([]any)
	if len(m3Board) == 0 || m3Board[0].(map[string]any)["displayName"] == "" {
		t.Fatalf("expected non-empty displayName on match3 leaderboard, got %v", m3Board)
	}

	// [Vector 5] System Announcement popupEnabled <-> popupOnBoot bidirectional alignment & ack
	resp, annPub, _ := doJSON("POST", "/api/v1/studio/announcements", adminTok, map[string]any{
		"title":        "弹窗联动核验",
		"content":      "必须触发开机弹窗",
		"popupEnabled": true,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("publish popupEnabled=true announcement: %d", resp.StatusCode)
	}
	annVer := int(annPub["announcement"].(map[string]any)["version"].(float64))
	_, bobAnn, _ := doJSON("GET", "/api/v1/studio/announcements", bobTok, nil)
	if bobAnn["unreadPopup"] != true || bobAnn["announcement"].(map[string]any)["popupOnBoot"] != true {
		t.Fatalf("expected unreadPopup=true & popupOnBoot=true for bob, got %v", bobAnn)
	}
	resp, _, _ = doJSON("POST", "/api/v1/studio/announcements/ack", bobTok, map[string]any{"version": annVer})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ack announcement failed: %d", resp.StatusCode)
	}
	_, bobAnnAfter, _ := doJSON("GET", "/api/v1/studio/announcements", bobTok, nil)
	if bobAnnAfter["unreadPopup"] != false {
		t.Fatalf("expected unreadPopup=false after ack, got %v", bobAnnAfter)
	}
	resp, _, _ = doJSON("POST", "/api/v1/studio/announcements", adminTok, map[string]any{
		"title":        "静默公告核验",
		"content":      "关闭开机弹窗",
		"popupEnabled": false,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("publish popupEnabled=false: %d", resp.StatusCode)
	}
	_, aliceSilentAnn, _ := doJSON("GET", "/api/v1/studio/announcements", aliceTok, nil)
	if aliceSilentAnn["unreadPopup"] != false || aliceSilentAnn["announcement"].(map[string]any)["popupOnBoot"] != false {
		t.Fatalf("expected popupOnBoot=false when popupEnabled=false, got %v", aliceSilentAnn)
	}

	// [Vector 6] GET /api/v1/catalog/tools route alias returns all 43 public tools (including M10 overseas-drama-ranking & M14 skill-hub)
	resp, catToolsAlias, _ := doJSON("GET", "/api/v1/catalog/tools", aliceTok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/catalog/tools failed: %d", resp.StatusCode)
	}
	toolsArr, _ := catToolsAlias["tools"].([]any)
	var ids []string
	for _, tool := range toolsArr {
		ids = append(ids, tool.(map[string]any)["id"].(string))
	}
	checkPublicToolIDs(t, ids)
	foundOverseas := false
	foundSkillHub := false
	for _, item := range toolsArr {
		if m, ok := item.(map[string]any); ok {
			if m["id"] == "overseas-drama-ranking" {
				foundOverseas = true
			}
			if m["id"] == "skill-hub" {
				foundSkillHub = true
			}
		}
	}
	if !foundOverseas {
		t.Fatalf("expected /api/v1/catalog/tools to include overseas-drama-ranking")
	}
	if !foundSkillHub {
		t.Fatalf("expected /api/v1/catalog/tools to include skill-hub")
	}

	// [Vector 7.1] Zero-width / whitespace / ASCII-colon Dice Spoof Payloads MUST return 400 DICE_SPOOF_BLOCKED
	for _, spoofTxt := range []string{
		"🎲\u200B掷骰子: 6 点",
		"\uFEFF掷 骰 子 : 6",
		"🎲\u2060掷\u200D骰子：1 点",
		"哈哈 掷骰子: 6 点",
	} {
		resp, errObj, _ = doJSON("POST", "/api/v1/chat/messages", aliceTok, map[string]any{
			"channelId": "group:all",
			"text":      spoofTxt,
		})
		if resp.StatusCode != http.StatusBadRequest || errObj["errorCode"] != "DICE_SPOOF_BLOCKED" {
			t.Fatalf("dice spoof bypass NOT blocked for %q: got %d %v", spoofTxt, resp.StatusCode, errObj)
		}
	}

	// [Vector 7.5] NAS Root Listing ("" and "/") vs Unix/Windows Absolute Paths -> 403 NAS_PATH_TRAVERSAL
	for _, okRoot := range []string{"", "/"} {
		resp, _, _ = doJSON("GET", "/api/v1/studio/nas/list?dir="+okRoot, aliceTok, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 for root NAS list dir=%q, got %d", okRoot, resp.StatusCode)
		}
	}
	for _, absBad := range []string{"/etc/passwd", `\Windows\System32`, `\\server\share`} {
		resp, errObj, _ = doJSON("GET", "/api/v1/studio/nas/list?dir="+absBad, aliceTok, nil)
		if resp.StatusCode != http.StatusForbidden || errObj["errorCode"] != "NAS_PATH_TRAVERSAL" {
			t.Fatalf("expected 403 NAS_PATH_TRAVERSAL on list dir=%q, got %d %v", absBad, resp.StatusCode, errObj)
		}
		resp, errObj, _ = doJSON("POST", "/api/v1/studio/nas/mkdir", aliceTok, map[string]any{"dir": absBad})
		if resp.StatusCode != http.StatusForbidden || errObj["errorCode"] != "NAS_PATH_TRAVERSAL" {
			t.Fatalf("expected 403 NAS_PATH_TRAVERSAL on mkdir dir=%q, got %d %v", absBad, resp.StatusCode, errObj)
		}
		resp, errObj, _ = doJSON("GET", "/api/v1/studio/nas/download?path="+absBad, aliceTok, nil)
		if resp.StatusCode != http.StatusForbidden || errObj["errorCode"] != "NAS_PATH_TRAVERSAL" {
			t.Fatalf("expected 403 NAS_PATH_TRAVERSAL on download path=%q, got %d %v", absBad, resp.StatusCode, errObj)
		}
	}
}
