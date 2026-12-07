package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/chat"
	"huahua-toolbox/core-engine/internal/timeline"
)

func resolveCanonicalWebDir() string {
	return filepath.Join("..", "..", "..", "..", "apps", "workspace-web")
}

func TestM34_OfficialWarmFocusWebBundleContract(t *testing.T) {
	t.Setenv("HUAHUA_LAN_DISCOVERY_PORT", "0")
	t.Setenv("HUAHUA_DISABLE_AUTO_SCHEDULER", "1")

	webDir := resolveCanonicalWebDir()
	app, err := BuildApp(AppConfig{
		Mode:    "local",
		DataDir: t.TempDir(),
		WebDir:  webDir,
	})
	if err != nil {
		t.Fatalf("BuildApp(local): %v", err)
	}
	defer app.Shutdown()

	srv := httptest.NewServer(app.Handler)
	defer srv.Close()

	// 1. index.html contract: title 花花工具箱, zero 6.0 / legacy references
	rIdx, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	idxRaw, _ := io.ReadAll(rIdx.Body)
	_ = rIdx.Body.Close()
	if rIdx.StatusCode != http.StatusOK {
		t.Fatalf("GET / status=%d, want 200", rIdx.StatusCode)
	}
	idxHTML := string(idxRaw)
	if !strings.Contains(idxHTML, "<title>花花工具箱</title>") {
		t.Fatalf("index.html missing canonical <title>花花工具箱</title>")
	}
	for _, forbidden := range []string{"6.0", "花花的工具箱", "m12_boot_cat.js", "m12_studio_ui.css", "m30_workbench.js", "m32_drama_intel.js"} {
		if strings.Contains(idxHTML, forbidden) {
			t.Fatalf("index.html contains forbidden legacy string %q", forbidden)
		}
	}

	// 2. Core static assets & brand PNG/ICO must all serve 200 OK
	for _, assetPath := range []string{
		"/app.js",
		"/app.css",
		"/m8.js",
		"/m8.css",
		"/m10_overseas.js",
		"/m10_overseas.css",
		"/brand/huahua-about-512.png",
		"/brand/huahua.ico",
		"/splash/dots.html",
		"/splash/assets/dots2.jpg",
	} {
		resp, err := http.Get(srv.URL + assetPath)
		if err != nil {
			t.Fatalf("GET %s: %v", assetPath, err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK || len(body) == 0 {
			t.Fatalf("GET %s failed: status=%d len=%d", assetPath, resp.StatusCode, len(body))
		}
		if assetPath == "/app.js" {
			appJS := string(body)
			for _, tool := range catalog.AllTools() {
				if !strings.Contains(appJS, `"`+tool.ID+`"`) {
					t.Fatalf("/app.js missing tool route %q", tool.ID)
				}
			}
		}
	}

	// 3. Scan all emitted production JS bundles (root + chunks/) for zero group/legacy leaks
	jsFiles := []string{
		filepath.Join(webDir, "app.js"),
		filepath.Join(webDir, "m8.js"),
		filepath.Join(webDir, "m10_overseas.js"),
	}
	chunkMatches, err := filepath.Glob(filepath.Join(webDir, "chunks", "*.js"))
	if err != nil || len(chunkMatches) == 0 {
		t.Fatalf("expected non-empty apps/workspace-web/chunks/*.js, err=%v count=%d", err, len(chunkMatches))
	}
	jsFiles = append(jsFiles, chunkMatches...)

	forbiddenTokens := []string{
		"1组", "2组", "3组", "4组", "5组", "6组", "7组", "8组",
		"组长", "副组长", "资产统筹", "花花的工具箱", "v6.0.0",
	}
	for _, fp := range jsFiles {
		raw, err := os.ReadFile(fp)
		if err != nil {
			t.Fatalf("read %s: %v", fp, err)
		}
		txt := string(raw)
		for _, tok := range forbiddenTokens {
			if strings.Contains(txt, tok) {
				t.Fatalf("production bundle %s contains forbidden token %q", filepath.Base(fp), tok)
			}
		}
	}
}

func TestM31_FullStackIntegration_M27_M28_M29_M32A(t *testing.T) {
	t.Setenv("HUAHUA_LAN_DISCOVERY_PORT", "0")
	t.Setenv("HUAHUA_DISABLE_AUTO_SCHEDULER", "1")
	t.Setenv("HUAHUA_SMS_DEV_ECHO", "1")

	dataDir := t.TempDir()
	app, err := BuildApp(AppConfig{
		Mode:      "server",
		DataDir:   dataDir,
		AnchorDir: t.TempDir(),
		PublicURL: "https://studio.huahua.example",
	})
	if err != nil {
		t.Fatalf("BuildApp(server): %v", err)
	}
	defer app.Shutdown()

	srv := httptest.NewServer(app.Handler)
	defer srv.Close()

	doJSON := func(method, path, token string, body any) (*http.Response, []byte) {
		t.Helper()
		var rdr io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		}
		req, err := http.NewRequest(method, srv.URL+path, rdr)
		if err != nil {
			t.Fatalf("NewRequest %s %s: %v", method, path, err)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("Do %s %s: %v", method, path, err)
		}
		raw, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		return res, raw
	}

	// =========================================================================
	// 1. M28: SMS Login -> Core Session Bridge -> Profile/Avatar/Password ->
	//    Search by FriendCode -> Friend Request/Respond/DM -> LAN Peers ->
	//    Personal Group Create/Invite/Leave -> Remove Friend
	// =========================================================================
	smsPhoneA := "13800138111"
	rSMS, smsRaw := doJSON(http.MethodPost, "/api/v1/portal/sms/send", "", map[string]any{
		"phone":   smsPhoneA,
		"purpose": "login",
	})
	if rSMS.StatusCode != http.StatusOK {
		t.Fatalf("M28 sms/send failed: status=%d body=%s", rSMS.StatusCode, string(smsRaw))
	}
	var smsResp struct {
		OK      bool   `json:"ok"`
		DevCode string `json:"devCode"`
	}
	if err := json.Unmarshal(smsRaw, &smsResp); err != nil || !smsResp.OK || smsResp.DevCode == "" {
		t.Fatalf("M28 sms/send missing devCode: %s", string(smsRaw))
	}

	rLoginA, loginARaw := doJSON(http.MethodPost, "/api/v1/portal/auth/sms-login", "", map[string]any{
		"phone":       smsPhoneA,
		"smsCode":     smsResp.DevCode,
		"displayName": "短剧剪辑师A",
	})
	if rLoginA.StatusCode != http.StatusOK {
		t.Fatalf("M28 sms-login failed: status=%d body=%s", rLoginA.StatusCode, string(loginARaw))
	}
	var loginARes struct {
		OK         bool   `json:"ok"`
		CoreToken  string `json:"coreToken"`
		CoreUserID string `json:"coreUserId"`
		FriendCode string `json:"friendCode"`
	}
	if err := json.Unmarshal(loginARaw, &loginARes); err != nil ||
		!loginARes.OK || loginARes.CoreToken == "" || loginARes.CoreUserID == "" || !strings.HasPrefix(loginARes.FriendCode, "HH-") {
		t.Fatalf("M28 sms-login did not bridge coreToken/friendCode: %s", string(loginARaw))
	}
	tokenA := loginARes.CoreToken
	userIDA := loginARes.CoreUserID
	friendCodeA := loginARes.FriendCode

	// Verify /api/v1/auth/me exposes phone & friendCode
	rMe1, me1Raw := doJSON(http.MethodGet, "/api/v1/auth/me", tokenA, nil)
	if rMe1.StatusCode != http.StatusOK {
		t.Fatalf("M28 GET /api/v1/auth/me failed: %d %s", rMe1.StatusCode, string(me1Raw))
	}
	var me1 struct {
		User struct {
			ID         string `json:"id"`
			Phone      string `json:"phone"`
			FriendCode string `json:"friendCode"`
		} `json:"user"`
	}
	_ = json.Unmarshal(me1Raw, &me1)
	if me1.User.ID != userIDA || me1.User.Phone != smsPhoneA || me1.User.FriendCode != friendCodeA {
		t.Fatalf("M28 /api/v1/auth/me mismatch: %+v raw=%s", me1.User, string(me1Raw))
	}

	// Update profile (nickname + signature)
	rProf, profRaw := doJSON(http.MethodPost, "/api/v1/auth/profile", tokenA, map[string]any{
		"nickname":  "阿花剪辑师",
		"signature": "专注海外爆款短剧精剪",
	})
	if rProf.StatusCode != http.StatusOK {
		t.Fatalf("M28 POST /api/v1/auth/profile failed: %d %s", rProf.StatusCode, string(profRaw))
	}

	// Upload valid PNG avatar (and reject fake SVG upload)
	validPNG := []byte{
		0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a,
		0x00, 0x00, 0x00, 0x0d, 'I', 'H', 'D', 'R',
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x02, 0x00, 0x00, 0x00, 0x90, 0x77, 0x53, 0xde,
	}
	uploadAvatar := func(token, fieldName, filename string, data []byte) (*http.Response, []byte) {
		t.Helper()
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, err := mw.CreateFormFile(fieldName, filename)
		if err != nil {
			t.Fatalf("CreateFormFile: %v", err)
		}
		_, _ = fw.Write(data)
		_ = mw.Close()
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/auth/avatar", &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("upload avatar: %v", err)
		}
		raw, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		return res, raw
	}

	rBadAvt, _ := uploadAvatar(tokenA, "avatar", "evil.svg", []byte(`<svg onload="alert(1)"></svg>`))
	if rBadAvt.StatusCode == http.StatusOK {
		t.Fatalf("M28 security violation: SVG avatar upload must be rejected!")
	}
	// Path traversal filename regression tests (both POSIX and Windows backslashes, raw multipart header)
	uploadRawMultipart := func(token, dispositionHeader string, data []byte) (*http.Response, []byte) {
		t.Helper()
		boundary := "HuahuaTraversalBoundary98765"
		var body bytes.Buffer
		body.WriteString("--" + boundary + "\r\n")
		body.WriteString("Content-Disposition: " + dispositionHeader + "\r\n")
		body.WriteString("Content-Type: image/png\r\n\r\n")
		body.Write(data)
		body.WriteString("\r\n--" + boundary + "--\r\n")
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/auth/avatar", &body)
		req.Header.Set("Content-Type", "multipart/form-data; boundary="+boundary)
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("uploadRawMultipart: %v", err)
		}
		raw, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		return res, raw
	}
	for _, tc := range []struct {
		name string
		disp string
	}{
		{"posix-traversal", `form-data; name="avatar"; filename="../../evil.png"`},
		{"win-traversal-raw", `form-data; name="avatar"; filename="..\..\evil.png"`},
		{"win-traversal-escaped", `form-data; name="avatar"; filename="..\\..\\evil.png"`},
		{"rfc5987-traversal", `form-data; name="avatar"; filename*=UTF-8''..%2F..%2Fevil.png`},
	} {
		rTrav, travRaw := uploadRawMultipart(tokenA, tc.disp, validPNG)
		if rTrav.StatusCode != http.StatusBadRequest || !strings.Contains(string(travRaw), "INVALID_FILENAME") {
			t.Fatalf("M28 security violation [%s]: traversal filename must return 400 INVALID_FILENAME, got %d %s", tc.name, rTrav.StatusCode, string(travRaw))
		}
	}
	rAvt, avtRaw := uploadAvatar(tokenA, "avatar", "head.png", validPNG)
	if rAvt.StatusCode != http.StatusOK {
		t.Fatalf("M28 PNG avatar upload failed: %d %s", rAvt.StatusCode, string(avtRaw))
	}
	var avtRes struct {
		OK        bool   `json:"ok"`
		AvatarURL string `json:"avatarUrl"`
	}
	_ = json.Unmarshal(avtRaw, &avtRes)
	if !avtRes.OK || !strings.HasPrefix(avtRes.AvatarURL, "/api/v1/auth/avatar/") {
		t.Fatalf("M28 unexpected avatar upload response: %s", string(avtRaw))
	}

	// Safe read of uploaded avatar
	rGetAvt, avtBytes := doJSON(http.MethodGet, avtRes.AvatarURL, "", nil)
	if rGetAvt.StatusCode != http.StatusOK ||
		rGetAvt.Header.Get("X-Content-Type-Options") != "nosniff" ||
		rGetAvt.Header.Get("Cache-Control") != "private, max-age=3600" ||
		!strings.HasPrefix(rGetAvt.Header.Get("Content-Type"), "image/png") ||
		!bytes.Equal(avtBytes, validPNG) {
		t.Fatalf("M28 GET avatar failed or insecure headers: status=%d ct=%q nosniff=%q cc=%q",
			rGetAvt.StatusCode, rGetAvt.Header.Get("Content-Type"),
			rGetAvt.Header.Get("X-Content-Type-Options"), rGetAvt.Header.Get("Cache-Control"))
	}
	rSvgRead, _ := doJSON(http.MethodGet, "/api/v1/auth/avatar/xss.svg", "", nil)
	if rSvgRead.StatusCode == http.StatusOK {
		t.Fatalf("M28 security violation: GET /api/v1/auth/avatar/xss.svg must be blocked")
	}

	// Verify /api/v1/auth/me now reflects avatarUrl + updated signature + displayName
	rMe2, me2Raw := doJSON(http.MethodGet, "/api/v1/auth/me", tokenA, nil)
	if rMe2.StatusCode != http.StatusOK ||
		!strings.Contains(string(me2Raw), avtRes.AvatarURL) ||
		!strings.Contains(string(me2Raw), "专注海外爆款短剧精剪") ||
		!strings.Contains(string(me2Raw), "阿花剪辑师") {
		t.Fatalf("M28 /api/v1/auth/me did not reflect updated profile/avatar: %s", string(me2Raw))
	}

	// Register regular user B and C (both non-admin members) + test password change on B
	tokenB, userIDB := registerHelper(t, srv.URL, "m31_user_b", "PassB#2026!", "导演小B")
	tokenC, userIDC := registerHelper(t, srv.URL, "m31_user_c", "PassC#2026!", "音频师小C")

	rPwd, pwdRaw := doJSON(http.MethodPost, "/api/v1/auth/password", tokenB, map[string]any{
		"oldPassword": "PassB#2026!",
		"newPassword": "NewPassB#2026!",
	})
	if rPwd.StatusCode != http.StatusOK {
		t.Fatalf("M28 POST /api/v1/auth/password failed: %d %s", rPwd.StatusCode, string(pwdRaw))
	}
	var pwdRes struct {
		OK    bool   `json:"ok"`
		Token string `json:"token"`
	}
	_ = json.Unmarshal(pwdRaw, &pwdRes)
	if !pwdRes.OK || pwdRes.Token == "" || pwdRes.Token == tokenB {
		t.Fatalf("M28 password change did not issue rotated token: %s", string(pwdRaw))
	}
	// Old token must be immediately invalidated
	rOldB, _ := doJSON(http.MethodGet, "/api/v1/auth/me", tokenB, nil)
	if rOldB.StatusCode != http.StatusUnauthorized {
		t.Fatalf("M28 old token after password change expected 401, got %d", rOldB.StatusCode)
	}
	tokenB = pwdRes.Token

	// User B searches User A by friendCode (must mask raw phone & show isFriend=false)
	rSearch, searchRaw := doJSON(http.MethodGet, "/api/v1/chat/users/search?q="+friendCodeA, tokenB, nil)
	if rSearch.StatusCode != http.StatusOK {
		t.Fatalf("M28 users/search failed: %d %s", rSearch.StatusCode, string(searchRaw))
	}
	if strings.Contains(string(searchRaw), smsPhoneA) {
		t.Fatalf("M28 privacy violation: raw phone leaked in users/search: %s", string(searchRaw))
	}
	if !strings.Contains(string(searchRaw), "138****8111") || !strings.Contains(string(searchRaw), friendCodeA) {
		t.Fatalf("M28 users/search expected masked phone & friendCodeA: %s", string(searchRaw))
	}

	// User B sends friend request to User A using ONLY friendCode!
	rFreq, freqRaw := doJSON(http.MethodPost, "/api/v1/chat/friends/request", tokenB, map[string]any{
		"friendCode": friendCodeA,
		"message":    "一起做剧加个好友",
	})
	if rFreq.StatusCode != http.StatusOK {
		t.Fatalf("M28 friends/request by friendCode failed: %d %s", rFreq.StatusCode, string(freqRaw))
	}

	// User A lists incoming requests
	rReqs, reqsRaw := doJSON(http.MethodGet, "/api/v1/chat/friends/requests", tokenA, nil)
	if rReqs.StatusCode != http.StatusOK {
		t.Fatalf("M28 friends/requests failed: %d %s", rReqs.StatusCode, string(reqsRaw))
	}
	var reqsRes struct {
		Incoming []struct {
			ID         string `json:"id"`
			FromUserID string `json:"fromUserId"`
			Status     string `json:"status"`
		} `json:"incoming"`
	}
	_ = json.Unmarshal(reqsRaw, &reqsRes)
	if len(reqsRes.Incoming) != 1 || reqsRes.Incoming[0].FromUserID != userIDB {
		t.Fatalf("M28 expected 1 incoming request from B, got: %s", string(reqsRaw))
	}
	reqID := reqsRes.Incoming[0].ID

	// User A accepts request via action:"accept" -> auto-opens 1v1 DM channel!
	rResp, respRaw := doJSON(http.MethodPost, "/api/v1/chat/friends/respond", tokenA, map[string]any{
		"requestId": reqID,
		"action":    "accept",
	})
	if rResp.StatusCode != http.StatusOK {
		t.Fatalf("M28 friends/respond accept failed: %d %s", rResp.StatusCode, string(respRaw))
	}
	var respObj struct {
		OK      bool `json:"ok"`
		Channel *struct {
			ID   string `json:"id"`
			Kind string `json:"kind"`
		} `json:"channel"`
	}
	_ = json.Unmarshal(respRaw, &respObj)
	if !respObj.OK || respObj.Channel == nil || respObj.Channel.Kind != "direct" || !strings.HasPrefix(respObj.Channel.ID, "dm:") {
		t.Fatalf("M28 accept friend request did not auto-create DM channel: %s", string(respRaw))
	}

	// Verify friends list for B includes A
	rFrB, frBRaw := doJSON(http.MethodGet, "/api/v1/chat/friends", tokenB, nil)
	if rFrB.StatusCode != http.StatusOK || !strings.Contains(string(frBRaw), userIDA) {
		t.Fatalf("M28 GET /api/v1/chat/friends for B missing A: %d %s", rFrB.StatusCode, string(frBRaw))
	}

	// Make B and C friends too so regular user B can create personal group and invite C!
	rFreqC, _ := doJSON(http.MethodPost, "/api/v1/chat/friends/request", tokenB, map[string]any{"toUserId": userIDC, "greeting": "拉群配乐"})
	if rFreqC.StatusCode != http.StatusOK {
		t.Fatalf("M28 B->C friend request failed: %d", rFreqC.StatusCode)
	}
	_, reqsCRaw := doJSON(http.MethodGet, "/api/v1/chat/friends/requests", tokenC, nil)
	var reqsC struct {
		Incoming []struct {
			ID string `json:"id"`
		} `json:"incoming"`
	}
	_ = json.Unmarshal(reqsCRaw, &reqsC)
	rAccC, _ := doJSON(http.MethodPost, "/api/v1/chat/friends/respond", tokenC, map[string]any{
		"requestId": reqsC.Incoming[0].ID,
		"accept":    true,
	})
	if rAccC.StatusCode != http.StatusOK {
		t.Fatalf("M28 C accept B failed: %d", rAccC.StatusCode)
	}

	// LAN Discovery endpoint check (inject peer + query /api/v1/chat/lan-peers)
	if lan := app.Chat.LANDiscovery(); lan != nil {
		lan.InjectPeerForTest(chat.LANPeer{
			UserID:      "lan_peer_01",
			Username:    "lan_teammate",
			DisplayName: "同网段剪辑机",
			FriendCode:  "HH-LAN999",
			LANIP:       "192.168.1.88",
			HTTPPort:    18660,
			LastSeen:    time.Now(),
		})
	}
	rLan, lanRaw := doJSON(http.MethodGet, "/api/v1/chat/lan-peers", tokenB, nil)
	if rLan.StatusCode != http.StatusOK || !strings.Contains(string(lanRaw), "同网段剪辑机") || !strings.Contains(string(lanRaw), `"status"`) {
		t.Fatalf("M28 GET /api/v1/chat/lan-peers unexpected: status=%d body=%s", rLan.StatusCode, string(lanRaw))
	}

	// Regular (non-admin) user B creates a personal group with friend A, invites friend C, then C leaves!
	rGrp, grpRaw := doJSON(http.MethodPost, "/api/v1/chat/groups/personal", tokenB, map[string]any{
		"name":      "自由个人剪辑群",
		"memberIds": []string{userIDA},
	})
	if rGrp.StatusCode != http.StatusOK {
		t.Fatalf("M28 regular user CreatePersonalGroup failed: %d %s", rGrp.StatusCode, string(grpRaw))
	}
	var grpRes struct {
		Channel struct {
			ID        string   `json:"id"`
			MemberIDs []string `json:"memberIds"`
		} `json:"channel"`
	}
	_ = json.Unmarshal(grpRaw, &grpRes)
	if grpRes.Channel.ID == "" || len(grpRes.Channel.MemberIDs) != 2 {
		t.Fatalf("M28 unexpected personal group result: %s", string(grpRaw))
	}

	rInv, invRaw := doJSON(http.MethodPost, "/api/v1/chat/groups/invite", tokenB, map[string]any{
		"channelId": grpRes.Channel.ID,
		"friendIds": []string{userIDC},
	})
	if rInv.StatusCode != http.StatusOK || !strings.Contains(string(invRaw), userIDC) {
		t.Fatalf("M28 InviteFriendsToGroup failed: %d %s", rInv.StatusCode, string(invRaw))
	}
	rLeave, leaveRaw := doJSON(http.MethodPost, "/api/v1/chat/groups/leave", tokenC, map[string]any{
		"channelId": grpRes.Channel.ID,
	})
	if rLeave.StatusCode != http.StatusOK {
		t.Fatalf("M28 LeavePersonalGroup failed: %d %s", rLeave.StatusCode, string(leaveRaw))
	}

	// Remove friend via DELETE /api/v1/chat/friends/{id}
	rRem, remRaw := doJSON(http.MethodDelete, "/api/v1/chat/friends/"+userIDC, tokenB, nil)
	if rRem.StatusCode != http.StatusOK {
		t.Fatalf("M28 DELETE friend failed: %d %s", rRem.StatusCode, string(remRaw))
	}

	// =========================================================================
	// 2. M27: Default enableAutoLineWrap:false preserves original sentence,
	//    Free Aspect Ratio (16:9 & custom 1440x1080), Dual-Line Independent
	//    Font/FontSize/PosY Exported to Jianying draft_content.json
	// =========================================================================
	longLine := "这是一句特意超过二十八个字符用于验证默认不强制自动换行的完整短剧台词绝对不能被拆成两行"
	longSRT := fmt.Sprintf("1\n00:00:00,000 --> 00:00:04,000\n%s\n", longLine)
	enSRT := "1\n00:00:00,000 --> 00:00:04,000\nThis is a full unsplit English line for dual-line style testing.\n"

	// 2a. Default enableAutoLineWrap:false preserves full line & 16:9 canvas
	rAlign169, align169Raw := doJSON(http.MethodPost, "/api/v1/editing/subtitles/align", tokenA, map[string]any{
		"subtitleMode":      "zh_only",
		"zhContent":         longSRT,
		"aspectRatio":       "16:9",
		"maxZhCharsPerLine": 12, // MUST be ignored because enableAutoLineWrap defaults to false!
	})
	if rAlign169.StatusCode != http.StatusOK {
		t.Fatalf("M27 align 16:9 failed: %d %s", rAlign169.StatusCode, string(align169Raw))
	}
	var align169 struct {
		OK    bool `json:"ok"`
		Items []struct {
			ZhText string `json:"zhText"`
		} `json:"items"`
		JianyingTracks struct {
			CanvasConfig struct {
				Width  int    `json:"width"`
				Height int    `json:"height"`
				Ratio  string `json:"ratio"`
			} `json:"canvasConfig"`
		} `json:"jianyingTracks"`
	}
	_ = json.Unmarshal(align169Raw, &align169)
	if !align169.OK || len(align169.Items) != 1 || align169.Items[0].ZhText != longLine || strings.Contains(align169.Items[0].ZhText, "\n") {
		t.Fatalf("M27 default enableAutoLineWrap=false must preserve exact single line, got: %+v", align169.Items)
	}
	if align169.JianyingTracks.CanvasConfig.Width != 1920 || align169.JianyingTracks.CanvasConfig.Height != 1080 {
		t.Fatalf("M27 16:9 canvas expected 1920x1080, got: %+v", align169.JianyingTracks.CanvasConfig)
	}

	// 2b. Create project -> bilingual align applyToProject with custom 1440x1080 + dual-line styles -> export Jianying draft
	rPrj, prjRaw := doJSON(http.MethodPost, "/api/v1/editing/projects", tokenA, map[string]any{
		"name":            "M31双行独立样式工程",
		"aspectRatio":     "custom",
		"canvasWidth":     1440,
		"canvasHeight":    1080,
		"language":        "both",
		"fps":             "30",
		"seedSampleShots": true,
	})
	if rPrj.StatusCode != http.StatusOK {
		t.Fatalf("M27 create custom project failed: %d %s", rPrj.StatusCode, string(prjRaw))
	}
	var prjRes struct {
		Project struct {
			ID string `json:"id"`
		} `json:"project"`
	}
	_ = json.Unmarshal(prjRaw, &prjRes)

	customStyle := map[string]any{
		"aspectRatio":  "custom",
		"canvasWidth":  1440,
		"canvasHeight": 1080,
		"line1": map[string]any{
			"fontFamily": "阿里巴巴普惠体",
			"fontSize":   15.0,
			"posY":       -0.48,
			"textColor":  "#FFFFFF",
			"bold":       true,
		},
		"line2": map[string]any{
			"fontFamily": "Inter",
			"fontSize":   9.5,
			"posY":       -0.78,
			"textColor":  "#FFE066",
		},
	}

	rBiAlign, biAlignRaw := doJSON(http.MethodPost, "/api/v1/editing/subtitles/align", tokenA, map[string]any{
		"subtitleMode":           "bilingual",
		"zhContent":              longSRT,
		"enContent":              enSRT,
		"aspectRatio":            "custom",
		"canvasWidth":            1440,
		"canvasHeight":           1080,
		"separateJianyingTracks": true,
		"styleConfig":            customStyle,
		"projectId":              prjRes.Project.ID,
		"applyToProject":         true,
	})
	if rBiAlign.StatusCode != http.StatusOK {
		t.Fatalf("M27 bilingual align apply failed: %d %s", rBiAlign.StatusCode, string(biAlignRaw))
	}

	rExp, expRaw := doJSON(http.MethodPost, "/api/v1/editing/projects/export-jianying", tokenA, map[string]any{
		"projectId":         prjRes.Project.ID,
		"draftName":         "M31_Custom1440x1080",
		"outputParentDir":   "drafts",
		"allowOverwrite":    true,
		"allowWhileRunning": true,
		"aspectRatio":       "custom",
		"canvasWidth":       1440,
		"canvasHeight":      1080,
		"styleConfig":       customStyle,
	})
	if rExp.StatusCode != http.StatusOK {
		t.Fatalf("M27 export-jianying failed: %d %s", rExp.StatusCode, string(expRaw))
	}
	var expObj struct {
		Export struct {
			DraftContent timeline.JianyingDraftContent `json:"draftContent"`
		} `json:"export"`
	}
	if err := json.Unmarshal(expRaw, &expObj); err != nil {
		t.Fatalf("decode export-jianying response: %v", err)
	}
	dc := expObj.Export.DraftContent
	if dc.CanvasConfig.Width != 1440 || dc.CanvasConfig.Height != 1080 {
		t.Fatalf("M27 exported draft_content.json canvas expected 1440x1080, got %+v", dc.CanvasConfig)
	}
	// Verify disk draft_content.json has independent Line1 & Line2 font/size/posY
	diskDraftPath := filepath.Join(dataDir, "workspaces", userIDA, "drafts", "M31_Custom1440x1080", "draft_content.json")
	diskBytes, err := os.ReadFile(diskDraftPath)
	if err != nil {
		t.Fatalf("M27 read exported draft_content.json on disk: %v", err)
	}
	diskStr := string(diskBytes)
	if !strings.Contains(diskStr, `"width": 1440`) && !strings.Contains(diskStr, `"width":1440`) {
		t.Fatalf("M27 disk draft_content.json missing 1440 width")
	}
	if !strings.Contains(diskStr, "阿里巴巴普惠体") || !strings.Contains(diskStr, "Inter") {
		t.Fatalf("M27 disk draft_content.json missing independent dual-line fonts (阿里巴巴普惠体 & Inter)")
	}
	if !strings.Contains(diskStr, "-0.48") || !strings.Contains(diskStr, "-0.78") {
		t.Fatalf("M27 disk draft_content.json missing independent dual-line posY (-0.48 & -0.78)")
	}

	// =========================================================================
	// 3. M29: GET /api/v1/runtimes/status returns yingce / lx-music / libvlc
	// =========================================================================
	rRt, rtRaw := doJSON(http.MethodGet, "/api/v1/runtimes/status", tokenA, nil)
	if rRt.StatusCode != http.StatusOK {
		t.Fatalf("M29 GET /api/v1/runtimes/status failed: %d %s", rRt.StatusCode, string(rtRaw))
	}
	rtStr := string(rtRaw)
	for _, key := range []string{`"yingce"`, `"lx-music"`, `"libvlc"`} {
		if !strings.Contains(rtStr, key) {
			t.Fatalf("M29 /api/v1/runtimes/status missing component %s: %s", key, rtStr)
		}
	}

	// =========================================================================
	// 4. M32A: Drama Intel (Dashboard, 6 Charts + Periods + Filters, Music +
	//    4 Moods + CommercialOnly, Companies, Scheduler Status & Auth-Guarded
	//    RunNow, Formula-Safe CSV Export, Brand Without "6.0")
	// =========================================================================
	// 4a. Unauthenticated public read dashboard
	rDash, dashRaw := doJSON(http.MethodGet, "/api/v1/drama-intel/dashboard?period=weekly&market=all", "", nil)
	if rDash.StatusCode != http.StatusOK {
		t.Fatalf("M32A public GET /drama-intel/dashboard failed: %d %s", rDash.StatusCode, string(dashRaw))
	}
	if !strings.Contains(string(dashRaw), `"brand":"花花工具箱"`) || strings.Contains(string(dashRaw), "6.0") {
		t.Fatalf("M32A dashboard brand violation (must be 花花工具箱 without 6.0): %s", string(dashRaw)[:min(300, len(dashRaw))])
	}

	// 4b. 6 Charts + daily/weekly/monthly + episodes/epSec/platform filters
	for _, chartCode := range []string{"heat", "rising", "new_release", "native_hot", "free_drama", "overseas"} {
		rCh, chRaw := doJSON(http.MethodGet, "/api/v1/drama-intel/charts?chart="+chartCode+"&period=daily", "", nil)
		if rCh.StatusCode != http.StatusOK || !strings.Contains(string(chRaw), `"ok":true`) {
			t.Fatalf("M32A chart=%s failed: %d %s", chartCode, rCh.StatusCode, string(chRaw))
		}
	}
	for _, per := range []string{"daily", "weekly", "monthly"} {
		rPer, perRaw := doJSON(http.MethodGet, "/api/v1/drama-intel/charts?chart=all&period="+per+"&minEpisodes=40&maxEpisodes=120&minEpSec=30&maxEpSec=240&platform=红果短剧", "", nil)
		if rPer.StatusCode != http.StatusOK || !strings.Contains(string(perRaw), `"period":"`+per+`"`) {
			t.Fatalf("M32A filtered charts period=%s failed: %d %s", per, rPer.StatusCode, string(perRaw))
		}
	}

	// 4c. Viral short drama music: domestic/overseas + 4 moods + commercialOnly
	for _, mood := range []string{"reverse_epic", "suspense_twist", "emotional_tear", "sweet_comedy"} {
		rMus, musRaw := doJSON(http.MethodGet, "/api/v1/drama-intel/music?market=all&mood="+mood+"&commercialOnly=true", "", nil)
		if rMus.StatusCode != http.StatusOK {
			t.Fatalf("M32A music mood=%s failed: %d %s", mood, rMus.StatusCode, string(musRaw))
		}
		var mResp struct {
			OK    bool `json:"ok"`
			Items []struct {
				CommercialSafe bool `json:"commercialSafe"`
			} `json:"items"`
		}
		_ = json.Unmarshal(musRaw, &mResp)
		if !mResp.OK {
			t.Fatalf("M32A music mood=%s not ok", mood)
		}
		for _, it := range mResp.Items {
			if !it.CommercialSafe {
				t.Fatalf("M32A commercialOnly=true returned non-commercial item")
			}
		}
	}
	for _, mkt := range []string{"domestic", "overseas"} {
		rMusMkt, mktRaw := doJSON(http.MethodGet, "/api/v1/drama-intel/music?market="+mkt, "", nil)
		if rMusMkt.StatusCode != http.StatusOK || !strings.Contains(string(mktRaw), `"market":"`+mkt+`"`) {
			t.Fatalf("M32A music market=%s failed: %d", mkt, rMusMkt.StatusCode)
		}
	}

	// 4d. Companies & Scheduler Status
	rComp, compRaw := doJSON(http.MethodGet, "/api/v1/drama-intel/companies?period=monthly", "", nil)
	if rComp.StatusCode != http.StatusOK || !strings.Contains(string(compRaw), `"items":[`) {
		t.Fatalf("M32A companies failed: %d %s", rComp.StatusCode, string(compRaw))
	}
	rSchSt, schStRaw := doJSON(http.MethodGet, "/api/v1/drama-intel/scheduler/status", "", nil)
	if rSchSt.StatusCode != http.StatusOK || !strings.Contains(string(schStRaw), `"brand":"花花工具箱"`) {
		t.Fatalf("M32A scheduler/status failed: %d %s", rSchSt.StatusCode, string(schStRaw))
	}

	// 4e. Write auth guard: unauthenticated run-now MUST return 401; authenticated succeeds!
	rRunUnauth, _ := doJSON(http.MethodPost, "/api/v1/drama-intel/scheduler/run-now", "", map[string]any{})
	if rRunUnauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("M32A unauthenticated POST /scheduler/run-now expected 401, got %d", rRunUnauth.StatusCode)
	}
	// Disable external public feeds before run-now so test executes deterministically & offline
	rCfg, cfgRaw := doJSON(http.MethodPut, "/api/v1/drama-intel/scheduler/config", tokenA, map[string]any{
		"enablePublicFeeds": false,
	})
	if rCfg.StatusCode != http.StatusOK {
		t.Fatalf("M32A PUT /scheduler/config failed: %d %s", rCfg.StatusCode, string(cfgRaw))
	}
	rRunNow, runNowRaw := doJSON(http.MethodPost, "/api/v1/drama-intel/scheduler/run-now", tokenA, map[string]any{
		"trigger": "m31_e2e_test",
	})
	if rRunNow.StatusCode != http.StatusOK || !strings.Contains(string(runNowRaw), `"ok":true`) {
		t.Fatalf("M32A authenticated POST /scheduler/run-now failed: %d %s", rRunNow.StatusCode, string(runNowRaw))
	}

	// 4f. CSV Formula Injection Protection + Brand clean check
	rImp, impRaw := doJSON(http.MethodPost, "/api/v1/drama-intel/import", tokenA, map[string]any{
		"kind": "drama",
		"dramas": []map[string]any{
			{
				"title":         "=CMD|' /C calc'!A0",
				"market":        "domestic",
				"platform":      "红果短剧",
				"businessModel": "免费IAA",
				"episodes":      80,
				"avgEpisodeSec": 90,
				"theme":         "女频情感",
				"producer":      "+EvilStudio",
				"heatScore":     999.0,
			},
		},
	})
	if rImp.StatusCode != http.StatusOK {
		t.Fatalf("M32A import formula test drama failed: %d %s", rImp.StatusCode, string(impRaw))
	}
	rExpCSV, expCSVRaw := doJSON(http.MethodGet, "/api/v1/drama-intel/export?kind=drama&format=csv&period=daily", "", nil)
	if rExpCSV.StatusCode != http.StatusOK {
		t.Fatalf("M32A export CSV failed: %d", rExpCSV.StatusCode)
	}
	csvStr := string(expCSVRaw)
	if !strings.Contains(csvStr, "'=CMD|' /C calc'!A0") || !strings.Contains(csvStr, "'+EvilStudio") {
		t.Fatalf("M32A CSV export did not neutralize formula injection payloads!")
	}
	if !strings.Contains(csvStr, "花花工具箱") || strings.Contains(csvStr, "花花工具箱 6.0") {
		t.Fatalf("M32A CSV export brand header invalid (must be 花花工具箱 without 6.0)")
	}
}
