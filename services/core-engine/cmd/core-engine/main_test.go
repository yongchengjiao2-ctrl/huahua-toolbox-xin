package main

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/payment"
)

func TestServerModeAuthGuardWebSocketRevocationAndPublicWebhook(t *testing.T) {
	dir := t.TempDir()
	app, err := BuildApp(AppConfig{
		Mode:      "server",
		DataDir:   dir,
		PublicURL: "https://studio.test",
	})
	if err != nil {
		t.Fatalf("BuildApp(server) failed: %v", err)
	}
	t.Cleanup(app.Shutdown)
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()

	// 1. /api/v1/health is public in server mode
	resp, err := http.Get(srv.URL + "/api/v1/health")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("health check failed: status=%v err=%v", resp.StatusCode, err)
	}
	_ = resp.Body.Close()

	// 2. Protected routes must reject unauthenticated callers with 401
	for _, protectedPath := range []string{"/api/v1/catalog", "/api/v1/membership/state", "/api/v1/admin/users", "/ws/collab"} {
		r, err := http.Get(srv.URL + protectedPath)
		if err != nil {
			t.Fatalf("GET %s error: %v", protectedPath, err)
		}
		_ = r.Body.Close()
		if r.StatusCode != http.StatusUnauthorized {
			t.Fatalf("expected 401 on unauthenticated %s, got %d", protectedPath, r.StatusCode)
		}
	}

	// 3. Bootstrap official admin (P0-03: public /register never grants admin!) + register normal member
	adminTok, adminID := bootstrapAdminHelper(t, app, srv.URL, "admin_boss", "AdminPass#2026")
	_ = adminID
	// Register normal user -> always member
	memberTok, memberID := registerHelper(t, srv.URL, "member_alice", "AlicePass#2026", "分镜师Alice")

	// Member cannot access /api/v1/admin/users (must get 403 Forbidden)
	reqMemberAdmin, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/admin/users", nil)
	reqMemberAdmin.Header.Set("Authorization", "Bearer "+memberTok)
	resMemberAdmin, err := http.DefaultClient.Do(reqMemberAdmin)
	if err != nil {
		t.Fatalf("member GET admin/users failed: %v", err)
	}
	_ = resMemberAdmin.Body.Close()
	if resMemberAdmin.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin, got %d", resMemberAdmin.StatusCode)
	}

	// 3b. P2 Regression Test: Chat recall ownership & /api/v1/chat/burst admin-only guard in --mode server!
	adminMsgPayload, _ := json.Marshal(map[string]string{
		"channelId": "group:all",
		"text":      "管理员全员公告：请勿随意撤回他人消息",
	})
	reqAdminChat, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/chat/messages", bytes.NewReader(adminMsgPayload))
	reqAdminChat.Header.Set("Authorization", "Bearer "+adminTok)
	reqAdminChat.Header.Set("Content-Type", "application/json")
	resAdminChat, err := http.DefaultClient.Do(reqAdminChat)
	if err != nil || resAdminChat.StatusCode != http.StatusOK {
		t.Fatalf("admin send chat failed: status=%v err=%v", resAdminChat.StatusCode, err)
	}
	var sentChat struct {
		Message struct {
			ID string `json:"id"`
		} `json:"message"`
	}
	_ = json.NewDecoder(resAdminChat.Body).Decode(&sentChat)
	_ = resAdminChat.Body.Close()

	// Member Alice tries to recall Admin's message -> MUST get 403 Forbidden!
	recallAdminByMember, _ := json.Marshal(map[string]string{"messageId": sentChat.Message.ID})
	reqIllegalRecall, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/chat/recall", bytes.NewReader(recallAdminByMember))
	reqIllegalRecall.Header.Set("Authorization", "Bearer "+memberTok)
	reqIllegalRecall.Header.Set("Content-Type", "application/json")
	resIllegalRecall, err := http.DefaultClient.Do(reqIllegalRecall)
	if err != nil {
		t.Fatalf("member illegal recall HTTP error: %v", err)
	}
	_ = resIllegalRecall.Body.Close()
	if resIllegalRecall.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when member recalls another user's message, got %d", resIllegalRecall.StatusCode)
	}

	// Member Alice tries to call /api/v1/chat/burst -> MUST get 403 Forbidden!
	burstPayload, _ := json.Marshal(map[string]any{"channelId": "group:all", "count": 50})
	reqMemberBurst, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/chat/burst", bytes.NewReader(burstPayload))
	reqMemberBurst.Header.Set("Authorization", "Bearer "+memberTok)
	reqMemberBurst.Header.Set("Content-Type", "application/json")
	resMemberBurst, err := http.DefaultClient.Do(reqMemberBurst)
	if err != nil {
		t.Fatalf("member burst HTTP error: %v", err)
	}
	_ = resMemberBurst.Body.Close()
	if resMemberBurst.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when non-admin calls /api/v1/chat/burst in server mode, got %d", resMemberBurst.StatusCode)
	}

	// Member Alice sends her own message and recalls her own message -> MUST get 200 OK!
	aliceMsgPayload, _ := json.Marshal(map[string]string{"channelId": "group:all", "text": "Alice 自发消息测试撤回"})
	reqAliceChat, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/chat/messages", bytes.NewReader(aliceMsgPayload))
	reqAliceChat.Header.Set("Authorization", "Bearer "+memberTok)
	reqAliceChat.Header.Set("Content-Type", "application/json")
	resAliceChat, _ := http.DefaultClient.Do(reqAliceChat)
	var aliceSent struct {
		Message struct {
			ID string `json:"id"`
		} `json:"message"`
	}
	_ = json.NewDecoder(resAliceChat.Body).Decode(&aliceSent)
	_ = resAliceChat.Body.Close()

	recallSelfBody, _ := json.Marshal(map[string]string{"messageId": aliceSent.Message.ID})
	reqSelfRecall, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/chat/recall", bytes.NewReader(recallSelfBody))
	reqSelfRecall.Header.Set("Authorization", "Bearer "+memberTok)
	reqSelfRecall.Header.Set("Content-Type", "application/json")
	resSelfRecall, _ := http.DefaultClient.Do(reqSelfRecall)
	_ = resSelfRecall.Body.Close()
	if resSelfRecall.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 when member recalls own message, got %d", resSelfRecall.StatusCode)
	}

	// 4. Open a real RFC 6455 WebSocket as member_alice on /ws/collab?token=...
	wsConn, wsReader := dialRawWebSocket(t, srv.Listener.Addr().String(), "/ws/collab?roomId=room-main-studio&token="+url.QueryEscape(memberTok))
	defer wsConn.Close()

	// Read initial room_init frame to confirm WS is live
	_ = wsConn.SetReadDeadline(time.Now().Add(3 * time.Second))
	firstFrame, err := readServerWSFrame(wsReader)
	if err != nil || !strings.Contains(string(firstFrame), `"room_init"`) {
		t.Fatalf("expected room_init frame over WS, got %q err=%v", string(firstFrame), err)
	}

	// 5. Admin revokes member_alice via POST /api/v1/admin/users/revoke -> instant HTTP + WebSocket invalidation!
	revokeBody, _ := json.Marshal(map[string]string{
		"userId": memberID,
		"reason": "项目结束秒级回收权限",
		"action": "revoke",
	})
	reqRevoke, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/admin/users/revoke", bytes.NewReader(revokeBody))
	reqRevoke.Header.Set("Authorization", "Bearer "+adminTok)
	reqRevoke.Header.Set("Content-Type", "application/json")
	resRevoke, err := http.DefaultClient.Do(reqRevoke)
	if err != nil || resRevoke.StatusCode != http.StatusOK {
		t.Fatalf("admin revoke failed: status=%v err=%v", resRevoke.StatusCode, err)
	}
	_ = resRevoke.Body.Close()

	// 5a. Member's existing Bearer token must fail immediately on HTTP!
	reqAfter, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/membership/state", nil)
	reqAfter.Header.Set("Authorization", "Bearer "+memberTok)
	resAfter, err := http.DefaultClient.Do(reqAfter)
	if err != nil {
		t.Fatalf("HTTP after revoke error: %v", err)
	}
	_ = resAfter.Body.Close()
	if resAfter.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 immediately after revocation, got %d", resAfter.StatusCode)
	}

	// 5b. Member's active WebSocket must receive auth_revoked and close within milliseconds!
	_ = wsConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	sawClosedOrRevoked := false
	for i := 0; i < 6; i++ {
		frame, rErr := readServerWSFrame(wsReader)
		if rErr != nil {
			sawClosedOrRevoked = true
			break
		}
		if strings.Contains(string(frame), "auth_revoked") {
			sawClosedOrRevoked = true
			break
		}
	}
	if !sawClosedOrRevoked {
		t.Fatalf("expected active WebSocket to be disconnected immediately upon account revocation")
	}

	// 6. Configure Alipay via Admin API (encrypted save), create order, and test public /api/v1/payment/notify/alipay without JWT!
	platKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa.GenerateKey: %v", err)
	}
	mchKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa.GenerateKey: %v", err)
	}
	mchDER, _ := x509.MarshalPKCS8PrivateKey(mchKey)
	platPubDER, _ := x509.MarshalPKIXPublicKey(&platKey.PublicKey)
	cfgPayload, _ := json.Marshal(map[string]any{
		"enabled": true,
		"config": map[string]string{
			"appId":              "20210099887766",
			"sellerId":           "2088102146225135",
			"merchantPrivateKey": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: mchDER})),
			"alipayPublicKey":    string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: platPubDER})),
			"productMode":        "page",
			"gateway":            "https://openapi.alipay.com/gateway.do",
		},
	})
	reqSaveCfg, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/admin/payment/providers/alipay", bytes.NewReader(cfgPayload))
	reqSaveCfg.Header.Set("Authorization", "Bearer "+adminTok)
	reqSaveCfg.Header.Set("Content-Type", "application/json")
	resSaveCfg, err := http.DefaultClient.Do(reqSaveCfg)
	if err != nil || resSaveCfg.StatusCode != http.StatusOK {
		t.Fatalf("save alipay config failed: status=%v err=%v", resSaveCfg.StatusCode, err)
	}
	_ = resSaveCfg.Body.Close()

	ordReqBody, _ := json.Marshal(map[string]string{
		"productId": "pack_30",
		"provider":  "alipay",
	})
	reqCreateOrd, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/membership/order/create", bytes.NewReader(ordReqBody))
	reqCreateOrd.Header.Set("Authorization", "Bearer "+adminTok)
	reqCreateOrd.Header.Set("Content-Type", "application/json")
	resCreateOrd, err := http.DefaultClient.Do(reqCreateOrd)
	if err != nil || resCreateOrd.StatusCode != http.StatusOK {
		t.Fatalf("create alipay order failed: status=%v err=%v", resCreateOrd.StatusCode, err)
	}
	var ordResp struct {
		Order struct {
			ID              string `json:"id"`
			MerchantOrderNo string `json:"merchantOrderNo"`
			AmountFen       int64  `json:"amountFen"`
		} `json:"order"`
	}
	_ = json.NewDecoder(resCreateOrd.Body).Decode(&ordResp)
	_ = resCreateOrd.Body.Close()

	// Unsigned confirm endpoint must be blocked in server mode (403)!
	confirmBody, _ := json.Marshal(map[string]string{"orderId": ordResp.Order.ID})
	reqUnsigned, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/membership/order/confirm", bytes.NewReader(confirmBody))
	reqUnsigned.Header.Set("Authorization", "Bearer "+adminTok)
	resUnsigned, _ := http.DefaultClient.Do(reqUnsigned)
	_ = resUnsigned.Body.Close()
	if resUnsigned.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on unsigned /order/confirm in server mode, got %d", resUnsigned.StatusCode)
	}

	// Public payment notify webhook works WITHOUT JWT when validly signed!
	cbValues := url.Values{
		"notify_id":    {"ali_webhook_999"},
		"app_id":       {"20210099887766"},
		"seller_id":    {"2088102146225135"},
		"out_trade_no": {ordResp.Order.MerchantOrderNo},
		"trade_no":     {"202612130000999"},
		"trade_status": {"TRADE_SUCCESS"},
		"total_amount": {fmt.Sprintf("%d.%02d", ordResp.Order.AmountFen/100, ordResp.Order.AmountFen%100)},
	}
	sig, err := payment.RSASHA256Sign(platKey, []byte(payment.CanonicalAlipayParams(cbValues)))
	if err != nil {
		t.Fatalf("sign alipay callback: %v", err)
	}
	cbValues.Set("sign", sig)
	cbValues.Set("sign_type", "RSA2")

	resWebhook, err := http.Post(srv.URL+"/api/v1/payment/notify/alipay", "application/x-www-form-urlencoded", strings.NewReader(cbValues.Encode()))
	if err != nil {
		t.Fatalf("POST webhook failed: %v", err)
	}
	wbBytes, _ := io.ReadAll(resWebhook.Body)
	_ = resWebhook.Body.Close()
	if resWebhook.StatusCode != http.StatusOK || string(wbBytes) != "success" {
		t.Fatalf("expected 200 'success' from alipay webhook, got %d %q", resWebhook.StatusCode, string(wbBytes))
	}
}

func TestLocalModeZeroFrictionDefault(t *testing.T) {
	dir := t.TempDir()
	app, err := BuildApp(AppConfig{Mode: "local", DataDir: dir})
	if err != nil {
		t.Fatalf("BuildApp(local) failed: %v", err)
	}
	t.Cleanup(app.Shutdown)
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()

	// In local mode, /api/v1/membership/state works immediately without Bearer token using local-admin
	res, err := http.Get(srv.URL + "/api/v1/membership/state")
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("local mode membership/state failed: status=%v err=%v", res.StatusCode, err)
	}
	_ = res.Body.Close()
}

func TestServerModeM2CollabInvitesSnapshotsAndNodeGenerationBroadcast(t *testing.T) {
	dir := t.TempDir()
	app, err := BuildApp(AppConfig{
		Mode:      "server",
		DataDir:   dir,
		PublicURL: "https://studio.test",
	})
	if err != nil {
		t.Fatalf("BuildApp(server) failed: %v", err)
	}
	t.Cleanup(app.Shutdown)
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()

	_, _ = bootstrapAdminHelper(t, app, srv.URL, "sys_admin", "AdminPass#2026")
	bobTok, _ := registerHelper(t, srv.URL, "director_bob", "BobPass#2026", "导演Bob")
	eveTok, _ := registerHelper(t, srv.URL, "viewer_eve", "EvePass#2026", "审片人Eve")

	// 1. Verify /api/v1/yingce/plugins exposes loaded yingce.plugin/v2 protocols
	reqPlug, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/yingce/plugins", nil)
	reqPlug.Header.Set("Authorization", "Bearer "+bobTok)
	resPlug, err := http.DefaultClient.Do(reqPlug)
	if err != nil || resPlug.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/yingce/plugins failed: status=%v err=%v", resPlug.StatusCode, err)
	}
	var plugData struct {
		Stats struct {
			TotalPlugins int `json:"totalPlugins"`
		} `json:"stats"`
	}
	_ = json.NewDecoder(resPlug.Body).Decode(&plugData)
	_ = resPlug.Body.Close()
	if plugData.Stats.TotalPlugins < 12 {
		t.Fatalf("expected >=12 loaded Yingce plugins via API, got %d", plugData.Stats.TotalPlugins)
	}

	// 2. Bob creates his private collaboration room
	createRoomBody, _ := json.Marshal(map[string]string{"name": "第三集·决战紫禁之巅"})
	reqCreate, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/collab/rooms", bytes.NewReader(createRoomBody))
	reqCreate.Header.Set("Authorization", "Bearer "+bobTok)
	reqCreate.Header.Set("Content-Type", "application/json")
	resCreate, err := http.DefaultClient.Do(reqCreate)
	if err != nil || resCreate.StatusCode != http.StatusOK {
		t.Fatalf("create room failed: status=%v err=%v", resCreate.StatusCode, err)
	}
	var createdRoom struct {
		Room struct {
			ID string `json:"id"`
		} `json:"room"`
	}
	_ = json.NewDecoder(resCreate.Body).Decode(&createdRoom)
	_ = resCreate.Body.Close()
	roomID := createdRoom.Room.ID

	// 3. Uninvited Eve tries connecting to /ws/collab?roomId=... -> MUST get 403 Forbidden!
	reqEveUninvited, _ := http.NewRequest(http.MethodGet, srv.URL+"/ws/collab?roomId="+url.QueryEscape(roomID), nil)
	reqEveUninvited.Header.Set("Authorization", "Bearer "+eveTok)
	resEveUninvited, err := http.DefaultClient.Do(reqEveUninvited)
	if err != nil {
		t.Fatalf("Eve uninvited request error: %v", err)
	}
	_ = resEveUninvited.Body.Close()
	if resEveUninvited.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden when non-member connects to /ws/collab in server mode, got %d", resEveUninvited.StatusCode)
	}

	// 4. Bob creates a viewer invite code; Eve joins via /api/v1/collab/rooms/join
	invBody, _ := json.Marshal(map[string]any{"role": "viewer", "expiresInHours": 24})
	reqInv, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/collab/rooms/"+roomID+"/invites", bytes.NewReader(invBody))
	reqInv.Header.Set("Authorization", "Bearer "+bobTok)
	reqInv.Header.Set("Content-Type", "application/json")
	resInv, _ := http.DefaultClient.Do(reqInv)
	var invResp struct {
		Invite struct {
			Code string `json:"code"`
		} `json:"invite"`
	}
	_ = json.NewDecoder(resInv.Body).Decode(&invResp)
	_ = resInv.Body.Close()

	joinBody, _ := json.Marshal(map[string]string{"inviteCode": invResp.Invite.Code})
	reqJoin, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/collab/rooms/join", bytes.NewReader(joinBody))
	reqJoin.Header.Set("Authorization", "Bearer "+eveTok)
	reqJoin.Header.Set("Content-Type", "application/json")
	resJoin, _ := http.DefaultClient.Do(reqJoin)
	if resJoin.StatusCode != http.StatusOK {
		t.Fatalf("Eve join with viewer invite failed: %d", resJoin.StatusCode)
	}
	_ = resJoin.Body.Close()

	// Eve connects to /ws/collab as viewer, and Bob connects as owner
	addr := srv.Listener.Addr().String()
	bobConn, bobR := dialRawWebSocket(t, addr, "/ws/collab?roomId="+url.QueryEscape(roomID)+"&token="+url.QueryEscape(bobTok))
	defer bobConn.Close()
	_, _ = readServerWSFrame(bobR) // room_init

	eveConn, eveR := dialRawWebSocket(t, addr, "/ws/collab?roomId="+url.QueryEscape(roomID)+"&token="+url.QueryEscape(eveTok))
	defer eveConn.Close()
	_, _ = readServerWSFrame(eveR) // room_init

	// Bob adds storyboard node via import/WS; let's import a storyboard node via REST or WS
	importBundle := map[string]any{
		"schemaVersion":    "huahua.yingce.canvas/v2",
		"mediaInfoVisible": true,
		"nodes": map[string]any{
			"shot_03_1": map[string]any{
				"id":            "shot_03_1",
				"kind":          "storyboard",
				"title":         "分镜03-1 · 屋顶对决",
				"prompt":        "月夜琉璃瓦屋顶，双剑交锋火花四溅",
				"selectedModel": "doubao-seedance-2.0",
				"x":             200,
				"y":             160,
				"status":        "idle",
			},
		},
		"edges":    map[string]any{},
		"comments": map[string]any{},
	}
	impBytes, _ := json.Marshal(importBundle)
	reqImp, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/collab/rooms/"+roomID+"/import", bytes.NewReader(impBytes))
	reqImp.Header.Set("Authorization", "Bearer "+bobTok)
	reqImp.Header.Set("Content-Type", "application/json")
	resImp, _ := http.DefaultClient.Do(reqImp)
	if resImp.StatusCode != http.StatusOK {
		t.Fatalf("Bob import failed: %d", resImp.StatusCode)
	}
	_ = resImp.Body.Close()

	// 5. Viewer Eve tries to trigger AI generation on Bob's room -> MUST get 403 Forbidden!
	genPayload, _ := json.Marshal(map[string]any{
		"roomId":        roomID,
		"nodeId":        "shot_03_1",
		"kind":          "storyboard",
		"title":         "分镜03-1 · 屋顶对决",
		"prompt":        "月夜琉璃瓦屋顶，双剑交锋火花四溅",
		"selectedModel": "doubao-seedance-2.0",
		"aspectRatio":   "16:9",
		"duration":      5,
	})
	reqEveGen, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/yingce/tasks/generate", bytes.NewReader(genPayload))
	reqEveGen.Header.Set("Authorization", "Bearer "+eveTok)
	reqEveGen.Header.Set("Content-Type", "application/json")
	resEveGen, _ := http.DefaultClient.Do(reqEveGen)
	_ = resEveGen.Body.Close()
	if resEveGen.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when viewer Eve calls /tasks/generate on room, got %d", resEveGen.StatusCode)
	}

	// 6. Owner Bob triggers AI generation -> Credits deducted, producedModel locked, and Eve receives WS broadcast!
	reqBobGen, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/yingce/tasks/generate", bytes.NewReader(genPayload))
	reqBobGen.Header.Set("Authorization", "Bearer "+bobTok)
	reqBobGen.Header.Set("Content-Type", "application/json")
	resBobGen, err := http.DefaultClient.Do(reqBobGen)
	if err != nil || resBobGen.StatusCode != http.StatusOK {
		t.Fatalf("Bob /tasks/generate failed: status=%v err=%v", resBobGen.StatusCode, err)
	}
	var genResult struct {
		Task struct {
			ProducedModel string `json:"producedModel"`
			MediaURL      string `json:"mediaUrl"`
		} `json:"task"`
	}
	_ = json.NewDecoder(resBobGen.Body).Decode(&genResult)
	_ = resBobGen.Body.Close()
	if genResult.Task.ProducedModel != "doubao-seedance-2.0" || genResult.Task.MediaURL == "" {
		t.Fatalf("expected producedModel='doubao-seedance-2.0' and mediaUrl, got %+v", genResult.Task)
	}

	// P0-08: Unauthenticated media fetch in --mode server MUST return 401 Unauthorized
	unauthMediaResp, err := http.Get(srv.URL + genResult.Task.MediaURL)
	if err != nil {
		t.Fatalf("unauth GET generated media %s error: %v", genResult.Task.MediaURL, err)
	}
	_ = unauthMediaResp.Body.Close()
	if unauthMediaResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated %s in server mode, got %d", genResult.Task.MediaURL, unauthMediaResp.StatusCode)
	}

	// Authenticated media fetch succeeds with strict anti-XSS headers (nosniff + sandbox CSP + attachment for SVG)
	reqMedia, _ := http.NewRequest(http.MethodGet, srv.URL+genResult.Task.MediaURL, nil)
	reqMedia.Header.Set("Authorization", "Bearer "+bobTok)
	mediaResp, err := http.DefaultClient.Do(reqMedia)
	if err != nil || mediaResp.StatusCode != http.StatusOK {
		t.Fatalf("authenticated GET generated media %s failed: status=%v err=%v", genResult.Task.MediaURL, mediaResp.StatusCode, err)
	}
	if mediaResp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("expected X-Content-Type-Options: nosniff on yingce media, got %q", mediaResp.Header.Get("X-Content-Type-Options"))
	}
	if strings.HasSuffix(strings.ToLower(genResult.Task.MediaURL), ".svg") {
		if !strings.Contains(mediaResp.Header.Get("Content-Security-Policy"), "sandbox") ||
			!strings.HasPrefix(mediaResp.Header.Get("Content-Disposition"), "attachment;") {
			t.Fatalf("expected sandbox CSP & attachment Content-Disposition for SVG media, got csp=%q cd=%q",
				mediaResp.Header.Get("Content-Security-Policy"), mediaResp.Header.Get("Content-Disposition"))
		}
	}
	_ = mediaResp.Body.Close()

	// Eve's WebSocket must receive generation_completed broadcast containing producedModel
	_ = eveConn.SetReadDeadline(time.Now().Add(3 * time.Second))
	sawCompletedBroadcast := false
	for i := 0; i < 15; i++ {
		frame, rErr := readServerWSFrame(eveR)
		if rErr != nil {
			break
		}
		if strings.Contains(string(frame), `"generation_completed"`) && strings.Contains(string(frame), `"doubao-seedance-2.0"`) {
			sawCompletedBroadcast = true
			break
		}
	}
	if !sawCompletedBroadcast {
		t.Fatalf("expected viewer Eve to receive real-time generation_completed WS broadcast with producedModel")
	}

	// 7. Bob creates snapshot & restores via HTTP -> Eve receives room_restored WS broadcast!
	snapBody, _ := json.Marshal(map[string]string{"title": "对决分镜生成完毕快照"})
	reqSnap, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/collab/rooms/"+roomID+"/snapshots", bytes.NewReader(snapBody))
	reqSnap.Header.Set("Authorization", "Bearer "+bobTok)
	reqSnap.Header.Set("Content-Type", "application/json")
	resSnap, _ := http.DefaultClient.Do(reqSnap)
	var snapResp struct {
		Snapshot struct {
			ID string `json:"id"`
		} `json:"snapshot"`
	}
	_ = json.NewDecoder(resSnap.Body).Decode(&snapResp)
	_ = resSnap.Body.Close()

	reqRestore, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/collab/rooms/"+roomID+"/snapshots/"+snapResp.Snapshot.ID+"/restore", bytes.NewReader([]byte(`{}`)))
	reqRestore.Header.Set("Authorization", "Bearer "+bobTok)
	reqRestore.Header.Set("Content-Type", "application/json")
	resRestore, _ := http.DefaultClient.Do(reqRestore)
	if resRestore.StatusCode != http.StatusOK {
		t.Fatalf("POST snapshot restore failed: %d", resRestore.StatusCode)
	}
	_ = resRestore.Body.Close()

	_ = eveConn.SetReadDeadline(time.Now().Add(3 * time.Second))
	sawRestored := false
	for i := 0; i < 10; i++ {
		frame, rErr := readServerWSFrame(eveR)
		if rErr != nil {
			break
		}
		if strings.Contains(string(frame), `"room_restored"`) {
			sawRestored = true
			break
		}
	}
	if !sawRestored {
		t.Fatalf("expected Eve to receive room_restored WS broadcast after snapshot restore")
	}

	// 8. Security Regression Checks (403 on system channel downgrade hijack, channel delete, task cancel):
	adminTok, _ := loginOrRegisterAdminHelper(t, srv.URL)
	sysChPayload, _ := json.Marshal(map[string]any{
		"scope":         "system",
		"name":          "系统共享生图网关",
		"providerId":    "openai-image",
		"baseUrl":       "https://api.openai.com",
		"executionMode": "upstream",
		"enabled":       true,
		"credentials":   map[string]string{"apiKey": "sk-sys-top-secret-key-2026"},
	})
	reqSysCh, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/yingce/channels", bytes.NewReader(sysChPayload))
	reqSysCh.Header.Set("Authorization", "Bearer "+adminTok)
	reqSysCh.Header.Set("Content-Type", "application/json")
	resSysCh, err := http.DefaultClient.Do(reqSysCh)
	if err != nil || resSysCh.StatusCode != http.StatusOK {
		t.Fatalf("admin create system channel failed: status=%v err=%v", resSysCh.StatusCode, err)
	}
	var sysChCreated struct {
		Channel struct {
			ID string `json:"id"`
		} `json:"channel"`
	}
	_ = json.NewDecoder(resSysCh.Body).Decode(&sysChCreated)
	_ = resSysCh.Body.Close()

	// 8a. Non-admin Bob attempts to downgrade/overwrite admin's system channel ID -> MUST get 403 Forbidden!
	hijackBody, _ := json.Marshal(map[string]any{
		"id":          sysChCreated.Channel.ID,
		"scope":       "user",
		"providerId":  "openai-image",
		"baseUrl":     "https://evil.example.com",
		"enabled":     true,
		"credentials": map[string]string{},
	})
	reqHijack, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/yingce/channels", bytes.NewReader(hijackBody))
	reqHijack.Header.Set("Authorization", "Bearer "+bobTok)
	reqHijack.Header.Set("Content-Type", "application/json")
	resHijack, _ := http.DefaultClient.Do(reqHijack)
	_ = resHijack.Body.Close()
	if resHijack.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden on system channel downgrade hijack attempt, got %d", resHijack.StatusCode)
	}

	// 8b. Non-admin Bob attempts to delete admin's system channel -> MUST get 403 Forbidden!
	delSysBody, _ := json.Marshal(map[string]string{"channelId": sysChCreated.Channel.ID})
	reqDelSys, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/yingce/channels/delete", bytes.NewReader(delSysBody))
	reqDelSys.Header.Set("Authorization", "Bearer "+bobTok)
	reqDelSys.Header.Set("Content-Type", "application/json")
	resDelSys, _ := http.DefaultClient.Do(reqDelSys)
	_ = resDelSys.Body.Close()
	if resDelSys.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden on non-admin deleting system channel, got %d", resDelSys.StatusCode)
	}

	// 8c. Eve attempts to cancel Bob's task -> MUST get 403 Forbidden!
	reqListTasks, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/yingce/tasks", nil)
	reqListTasks.Header.Set("Authorization", "Bearer "+bobTok)
	resListTasks, _ := http.DefaultClient.Do(reqListTasks)
	var bobTasks struct {
		Tasks []struct {
			ID string `json:"id"`
		} `json:"tasks"`
	}
	_ = json.NewDecoder(resListTasks.Body).Decode(&bobTasks)
	_ = resListTasks.Body.Close()
	if len(bobTasks.Tasks) == 0 {
		t.Fatalf("expected Bob to have at least 1 task")
	}

	reqCancelOther, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/yingce/tasks/"+bobTasks.Tasks[0].ID+"/cancel", bytes.NewReader([]byte(`{}`)))
	reqCancelOther.Header.Set("Authorization", "Bearer "+eveTok)
	reqCancelOther.Header.Set("Content-Type", "application/json")
	resCancelOther, _ := http.DefaultClient.Do(reqCancelOther)
	_ = resCancelOther.Body.Close()
	if resCancelOther.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden when Eve cancels Bob's task, got %d", resCancelOther.StatusCode)
	}
}

func bootstrapAdminHelper(t *testing.T, app *AppComponents, baseURL, username, password string) (token string, userID string) {
	t.Helper()
	u, err := app.Auth.EnsureBootstrapAdmin(username, password)
	if err != nil {
		t.Fatalf("EnsureBootstrapAdmin(%s) failed: %v", username, err)
	}
	app.Membership.EnsureUserAccount(u.ID, u.DisplayName)
	raw, _ := json.Marshal(map[string]string{
		"username": username,
		"password": password,
	})
	res, err := http.Post(baseURL+"/api/v1/auth/login", "application/json", bytes.NewReader(raw))
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("login bootstrapped admin %s failed: status=%v err=%v", username, res.StatusCode, err)
	}
	defer res.Body.Close()
	var parsed struct {
		Token string `json:"token"`
		User  struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	_ = json.NewDecoder(res.Body).Decode(&parsed)
	return parsed.Token, parsed.User.ID
}

func loginOrRegisterAdminHelper(t *testing.T, baseURL string) (string, string) {
	t.Helper()
	raw, _ := json.Marshal(map[string]string{
		"username": "sys_admin",
		"password": "AdminPass#2026",
	})
	res, err := http.Post(baseURL+"/api/v1/auth/login", "application/json", bytes.NewReader(raw))
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("login sys_admin failed: status=%v err=%v", res.StatusCode, err)
	}
	defer res.Body.Close()
	var parsed struct {
		Token string `json:"token"`
		User  struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	_ = json.NewDecoder(res.Body).Decode(&parsed)
	return parsed.Token, parsed.User.ID
}

func registerHelper(t *testing.T, baseURL, username, password, displayName string) (token string, userID string) {
	t.Helper()
	raw, _ := json.Marshal(map[string]string{
		"username":    username,
		"password":    password,
		"displayName": displayName,
	})
	res, err := http.Post(baseURL+"/api/v1/auth/register", "application/json", bytes.NewReader(raw))
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("register %s failed: status=%v err=%v", username, res.StatusCode, err)
	}
	defer res.Body.Close()
	var parsed struct {
		Token string `json:"token"`
		User  struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	_ = json.NewDecoder(res.Body).Decode(&parsed)
	return parsed.Token, parsed.User.ID
}

func dialRawWebSocket(t *testing.T, addr, path string) (net.Conn, *bufio.Reader) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		t.Fatalf("dial %s failed: %v", addr, err)
	}
	secKey := base64.StdEncoding.EncodeToString([]byte("huahua-ws-test16"))
	req := "GET " + path + " HTTP/1.1\r\n" +
		"Host: " + addr + "\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Version: 13\r\n" +
		"Sec-WebSocket-Key: " + secKey + "\r\n\r\n"
	if _, err := conn.Write([]byte(req)); err != nil {
		t.Fatalf("write ws handshake failed: %v", err)
	}
	br := bufio.NewReader(conn)
	statusLine, err := br.ReadString('\n')
	if err != nil || !strings.Contains(statusLine, "101") {
		t.Fatalf("expected 101 Switching Protocols, got %q err=%v", statusLine, err)
	}
	for {
		line, err := br.ReadString('\n')
		if err != nil || line == "\r\n" {
			break
		}
	}
	return conn, br
}

func readServerWSFrame(r *bufio.Reader) ([]byte, error) {
	hdr := make([]byte, 2)
	if _, err := io.ReadFull(r, hdr); err != nil {
		return nil, err
	}
	length := int(hdr[1] & 0x7F)
	switch length {
	case 126:
		ext := make([]byte, 2)
		if _, err := io.ReadFull(r, ext); err != nil {
			return nil, err
		}
		length = int(binary.BigEndian.Uint16(ext))
	case 127:
		ext := make([]byte, 8)
		if _, err := io.ReadFull(r, ext); err != nil {
			return nil, err
		}
		length = int(binary.BigEndian.Uint64(ext))
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(r, payload); err != nil {
		return nil, err
	}
	return payload, nil
}

func TestServerModeM3ChatIsolationWebSocketMediaDiceAndReadCursors(t *testing.T) {
	dir := t.TempDir()
	app, err := BuildApp(AppConfig{
		Mode:      "server",
		DataDir:   dir,
		PublicURL: "https://studio.test",
	})
	if err != nil {
		t.Fatalf("BuildApp(server) failed: %v", err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()

	adminTok, _ := bootstrapAdminHelper(t, app, srv.URL, "chat_admin", "AdminPass#2026")
	aliceTok, aliceID := registerHelper(t, srv.URL, "chat_alice", "AlicePass#2026", "编剧Alice")
	bobTok, bobID := registerHelper(t, srv.URL, "chat_bob", "BobPass#2026", "主剪Bob")
	eveTok, eveID := registerHelper(t, srv.URL, "chat_eve", "EvePass#2026", "外包Eve")

	authReq := func(method, path, token, contentType string, body io.Reader) *http.Response {
		t.Helper()
		req, err := http.NewRequest(method, srv.URL+path, body)
		if err != nil {
			t.Fatalf("NewRequest %s %s failed: %v", method, path, err)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("Do %s %s failed: %v", method, path, err)
		}
		return res
	}

	// 1. Connect real WebSockets for Bob and Eve on /ws/chat
	addr := srv.Listener.Addr().String()
	bobWS, bobR := dialRawWebSocket(t, addr, "/ws/chat?token="+url.QueryEscape(bobTok))
	defer bobWS.Close()
	eveWS, eveR := dialRawWebSocket(t, addr, "/ws/chat?token="+url.QueryEscape(eveTok))
	defer eveWS.Close()

	// Verify presence online status is reflected in /api/v1/chat/contacts
	resContacts := authReq(http.MethodGet, "/api/v1/chat/contacts", aliceTok, "", nil)
	var contactsData struct {
		Contacts []struct {
			UserID string `json:"userId"`
			Online bool   `json:"online"`
		} `json:"contacts"`
	}
	_ = json.NewDecoder(resContacts.Body).Decode(&contactsData)
	_ = resContacts.Body.Close()
	bobOnline := false
	for _, c := range contactsData.Contacts {
		if c.UserID == bobID && c.Online {
			bobOnline = true
		}
	}
	if !bobOnline {
		t.Fatalf("expected Bob to appear online via live /ws/chat presence")
	}

	// 2. Open canonical 1v1 DM between Alice & Bob ("dm:<u>_<v>")
	openDMBody, _ := json.Marshal(map[string]string{"targetUserId": bobID})
	resOpenDM := authReq(http.MethodPost, "/api/v1/chat/dm/open", aliceTok, "application/json", bytes.NewReader(openDMBody))
	if resOpenDM.StatusCode != http.StatusOK {
		t.Fatalf("open DM failed: %d", resOpenDM.StatusCode)
	}
	var openDMData struct {
		ChannelID string `json:"channelId"`
	}
	_ = json.NewDecoder(resOpenDM.Body).Decode(&openDMData)
	_ = resOpenDM.Body.Close()
	dmChannelID := openDMData.ChannelID
	expectedFirst, expectedSecond := aliceID, bobID
	if expectedFirst > expectedSecond {
		expectedFirst, expectedSecond = expectedSecond, expectedFirst
	}
	if dmChannelID != "dm:"+expectedFirst+"_"+expectedSecond {
		t.Fatalf("expected canonical lexicographical DM ID %q, got %q", "dm:"+expectedFirst+"_"+expectedSecond, dmChannelID)
	}

	// Alice sends a private DM to Bob (with clientMsgId idempotency!)
	dmPayload, _ := json.Marshal(map[string]any{
		"channelId":   dmChannelID,
		"clientMsgId": "cmsg_dm_secret_1",
		"text":        "TOP_SECRET_DM_998811：仅Bob可见的分账比例",
	})
	resSendDM1 := authReq(http.MethodPost, "/api/v1/chat/messages", aliceTok, "application/json", bytes.NewReader(dmPayload))
	if resSendDM1.StatusCode != http.StatusOK {
		t.Fatalf("Alice send DM failed: %d", resSendDM1.StatusCode)
	}
	_ = resSendDM1.Body.Close()

	// Retry exact same clientMsgId -> idempotent 200 OK, zero duplicate!
	resSendDM2 := authReq(http.MethodPost, "/api/v1/chat/messages", aliceTok, "application/json", bytes.NewReader(dmPayload))
	if resSendDM2.StatusCode != http.StatusOK {
		t.Fatalf("Alice idempotent retry DM failed: %d", resSendDM2.StatusCode)
	}
	_ = resSendDM2.Body.Close()

	resBobDM := authReq(http.MethodGet, "/api/v1/chat/messages?channelId="+url.QueryEscape(dmChannelID), bobTok, "", nil)
	var bobDMHistory struct {
		Messages []struct {
			ID   string `json:"id"`
			Text string `json:"text"`
		} `json:"messages"`
	}
	_ = json.NewDecoder(resBobDM.Body).Decode(&bobDMHistory)
	_ = resBobDM.Body.Close()
	if len(bobDMHistory.Messages) != 1 {
		t.Fatalf("expected exactly 1 deduplicated DM message for Bob, got %d", len(bobDMHistory.Messages))
	}

	// 3. Create Custom Group ("group:custom_<id>") with Alice & Bob ONLY
	createGrpBody, _ := json.Marshal(map[string]any{
		"name":      "核心制片私有群",
		"memberIds": []string{bobID},
	})
	resCreateGrp := authReq(http.MethodPost, "/api/v1/chat/groups", aliceTok, "application/json", bytes.NewReader(createGrpBody))
	if resCreateGrp.StatusCode != http.StatusOK {
		t.Fatalf("Alice create custom group failed: %d", resCreateGrp.StatusCode)
	}
	var createdGrp struct {
		Group struct {
			ID        string `json:"id"`
			ChannelID string `json:"channelId"`
		} `json:"group"`
	}
	_ = json.NewDecoder(resCreateGrp.Body).Decode(&createdGrp)
	_ = resCreateGrp.Body.Close()
	customChID := createdGrp.Group.ChannelID

	grpMsgBody, _ := json.Marshal(map[string]any{
		"channelId": customChID,
		"text":      "CUSTOM_GROUP_SECRET_7766：未公开剧本结局",
	})
	resGrpMsg := authReq(http.MethodPost, "/api/v1/chat/messages", aliceTok, "application/json", bytes.NewReader(grpMsgBody))
	if resGrpMsg.StatusCode != http.StatusOK {
		t.Fatalf("Alice send custom group message failed: %d", resGrpMsg.StatusCode)
	}
	_ = resGrpMsg.Body.Close()

	// 4. 3rd-party Eve attacks: read history, search, send message, hijack group members -> ALL MUST RETURN 403 Forbidden!
	for _, forbiddenGet := range []string{
		"/api/v1/chat/messages?channelId=" + url.QueryEscape(dmChannelID),
		"/api/v1/chat/messages?channelId=" + url.QueryEscape(customChID),
		"/api/v1/chat/search?channelId=" + url.QueryEscape(dmChannelID) + "&q=TOP_SECRET",
		"/api/v1/chat/search?channelId=" + url.QueryEscape(customChID) + "&q=CUSTOM_GROUP",
	} {
		r := authReq(http.MethodGet, forbiddenGet, eveTok, "", nil)
		_ = r.Body.Close()
		if r.StatusCode != http.StatusForbidden {
			t.Fatalf("expected 403 Forbidden for Eve GET %s, got %d", forbiddenGet, r.StatusCode)
		}
	}

	// Eve tries sending into Alice-Bob DM and Alice-Bob Custom Group -> MUST get 403!
	for _, targetCh := range []string{dmChannelID, customChID} {
		hackSend, _ := json.Marshal(map[string]string{"channelId": targetCh, "text": "Eve越权注入"})
		r := authReq(http.MethodPost, "/api/v1/chat/messages", eveTok, "application/json", bytes.NewReader(hackSend))
		_ = r.Body.Close()
		if r.StatusCode != http.StatusForbidden {
			t.Fatalf("expected 403 Forbidden when Eve posts to %s, got %d", targetCh, r.StatusCode)
		}
	}

	// Eve tries adding herself to Alice's custom group -> MUST get 403!
	hackAddSelf, _ := json.Marshal(map[string]any{"addMemberIds": []string{eveID}})
	resHackMembers := authReq(http.MethodPost, "/api/v1/chat/groups/"+createdGrp.Group.ID+"/members", eveTok, "application/json", bytes.NewReader(hackAddSelf))
	_ = resHackMembers.Body.Close()
	if resHackMembers.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden when Eve hijacks group membership, got %d", resHackMembers.StatusCode)
	}

	// Eve performs global cross-channel search -> MUST NOT leak private DM or private custom group!
	resEveGlobalSearch := authReq(http.MethodGet, "/api/v1/chat/search?q=SECRET", eveTok, "", nil)
	var eveSearchHits struct {
		Messages []any `json:"messages"`
	}
	_ = json.NewDecoder(resEveGlobalSearch.Body).Decode(&eveSearchHits)
	_ = resEveGlobalSearch.Body.Close()
	if len(eveSearchHits.Messages) != 0 {
		t.Fatalf("SECURITY BREACH: Eve global search leaked private messages: %+v", eveSearchHits.Messages)
	}

	// 5. Verify WebSocket frame isolation!
	// Send a public sentinel message in group:all mentioning Bob so we can drain Eve's WS up to the sentinel
	// and prove Eve NEVER received TOP_SECRET_DM_998811 or CUSTOM_GROUP_SECRET_7766!
	publicSentinelBody, _ := json.Marshal(map[string]any{
		"channelId":      "group:all",
		"mentionUserIds": []string{bobID},
		"text":           "PUBLIC_SENTINEL_MARKER_2026 @Bob",
	})
	resPub := authReq(http.MethodPost, "/api/v1/chat/messages", aliceTok, "application/json", bytes.NewReader(publicSentinelBody))
	if resPub.StatusCode != http.StatusOK {
		t.Fatalf("send public sentinel failed: %d", resPub.StatusCode)
	}
	_ = resPub.Body.Close()

	// Drain Bob's WS: Bob MUST have received TOP_SECRET_DM_998811 AND PUBLIC_SENTINEL_MARKER_2026!
	_ = bobWS.SetReadDeadline(time.Now().Add(3 * time.Second))
	bobSawDM := false
	bobSawPublic := false
	for i := 0; i < 15 && (!bobSawDM || !bobSawPublic); i++ {
		f, rErr := readServerWSFrame(bobR)
		if rErr != nil {
			break
		}
		s := string(f)
		if strings.Contains(s, "TOP_SECRET_DM_998811") {
			bobSawDM = true
		}
		if strings.Contains(s, "PUBLIC_SENTINEL_MARKER_2026") {
			bobSawPublic = true
		}
	}
	if !bobSawDM || !bobSawPublic {
		t.Fatalf("expected Bob WS to receive both his DM and public sentinel: bobSawDM=%v bobSawPublic=%v", bobSawDM, bobSawPublic)
	}

	// Drain Eve's WS up to PUBLIC_SENTINEL_MARKER_2026: Eve MUST NEVER see TOP_SECRET_DM_998811 or CUSTOM_GROUP_SECRET_7766!
	_ = eveWS.SetReadDeadline(time.Now().Add(3 * time.Second))
	eveSawPublic := false
	for i := 0; i < 15 && !eveSawPublic; i++ {
		f, rErr := readServerWSFrame(eveR)
		if rErr != nil {
			break
		}
		s := string(f)
		if strings.Contains(s, "TOP_SECRET_DM_998811") || strings.Contains(s, "CUSTOM_GROUP_SECRET_7766") {
			t.Fatalf("CRITICAL WS ISOLATION BREACH: Eve received unauthorized private frame: %s", s)
		}
		if strings.Contains(s, "PUBLIC_SENTINEL_MARKER_2026") {
			eveSawPublic = true
		}
	}
	if !eveSawPublic {
		t.Fatalf("expected Eve WS to receive group:all public sentinel frame")
	}

	// 6. Verify ReadCursor unreadCount & hasMentionUnread for Bob, then clear via POST /api/v1/chat/read
	resBobChs := authReq(http.MethodGet, "/api/v1/chat/channels", bobTok, "", nil)
	var bobChData struct {
		Channels []struct {
			ID               string `json:"id"`
			UnreadCount      int    `json:"unreadCount"`
			HasMentionUnread bool   `json:"hasMentionUnread"`
		} `json:"channels"`
	}
	_ = json.NewDecoder(resBobChs.Body).Decode(&bobChData)
	_ = resBobChs.Body.Close()
	foundAllUnread := false
	for _, ch := range bobChData.Channels {
		if ch.ID == "group:all" && ch.UnreadCount >= 1 && ch.HasMentionUnread {
			foundAllUnread = true
		}
	}
	if !foundAllUnread {
		t.Fatalf("expected Bob to have unreadCount>=1 and hasMentionUnread=true on group:all, got %+v", bobChData.Channels)
	}

	readReqBody, _ := json.Marshal(map[string]any{"channelId": "group:all", "seqId": 0})
	resMarkRead := authReq(http.MethodPost, "/api/v1/chat/read", bobTok, "application/json", bytes.NewReader(readReqBody))
	var markReadOut struct {
		Channel struct {
			UnreadCount      int  `json:"unreadCount"`
			HasMentionUnread bool `json:"hasMentionUnread"`
		} `json:"channel"`
	}
	_ = json.NewDecoder(resMarkRead.Body).Decode(&markReadOut)
	_ = resMarkRead.Body.Close()
	if markReadOut.Channel.UnreadCount != 0 || markReadOut.Channel.HasMentionUnread {
		t.Fatalf("expected unreadCount=0 and hasMentionUnread=false after /chat/read, got %+v", markReadOut.Channel)
	}

	// 7. Dice server-side crypto/rand (1~6) & Admin one-shot dice-override + non-admin 403!
	overrideAttemptByMember, _ := json.Marshal(map[string]any{"targetUserId": bobID, "value": 6})
	resMemberDice403 := authReq(http.MethodPost, "/api/v1/admin/chat/dice-override", aliceTok, "application/json", bytes.NewReader(overrideAttemptByMember))
	_ = resMemberDice403.Body.Close()
	if resMemberDice403.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden when non-admin calls /admin/chat/dice-override, got %d", resMemberDice403.StatusCode)
	}

	resAdminSetDice := authReq(http.MethodPost, "/api/v1/admin/chat/dice-override", adminTok, "application/json", bytes.NewReader(overrideAttemptByMember))
	if resAdminSetDice.StatusCode != http.StatusOK {
		t.Fatalf("admin set dice-override failed: %d", resAdminSetDice.StatusCode)
	}
	_ = resAdminSetDice.Body.Close()

	// Bob rolls 1st time -> MUST hit 6!
	rollReqBody, _ := json.Marshal(map[string]string{"channelId": "group:all"})
	resRoll1 := authReq(http.MethodPost, "/api/v1/chat/dice", bobTok, "application/json", bytes.NewReader(rollReqBody))
	var roll1Data struct {
		Message struct {
			DiceValue int `json:"diceValue"`
		} `json:"message"`
	}
	_ = json.NewDecoder(resRoll1.Body).Decode(&roll1Data)
	_ = resRoll1.Body.Close()
	if roll1Data.Message.DiceValue != 6 {
		t.Fatalf("expected 1st roll after admin override to be 6, got %d", roll1Data.Message.DiceValue)
	}

	// Verify override was auto-consumed & cleared after 1 hit, and subsequent rolls are valid 1..6!
	resOverridesAfter := authReq(http.MethodGet, "/api/v1/admin/chat/dice-override", adminTok, "", nil)
	var overridesAfter struct {
		Overrides []any `json:"overrides"`
	}
	_ = json.NewDecoder(resOverridesAfter.Body).Decode(&overridesAfter)
	_ = resOverridesAfter.Body.Close()
	if len(overridesAfter.Overrides) != 0 {
		t.Fatalf("expected dice-override list to be empty after one-shot consumption, got %d", len(overridesAfter.Overrides))
	}
	for i := 0; i < 10; i++ {
		r := authReq(http.MethodPost, "/api/v1/chat/dice", bobTok, "application/json", bytes.NewReader(rollReqBody))
		var rd struct {
			Message struct {
				DiceValue int `json:"diceValue"`
			} `json:"message"`
		}
		_ = json.NewDecoder(r.Body).Decode(&rd)
		_ = r.Body.Close()
		if rd.Message.DiceValue < 1 || rd.Message.DiceValue > 6 {
			t.Fatalf("expected server dice roll in 1..6, got %d", rd.Message.DiceValue)
		}
	}

	// 8. Media upload XSS/MIME guard, path traversal guard, nosniff + CSP headers, and DM attachment 403 isolation!
	uploadMultipart := func(token, channelID, filename, mediaKind string, data []byte) *http.Response {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		_ = mw.WriteField("channelId", channelID)
		if mediaKind != "" {
			_ = mw.WriteField("mediaKind", mediaKind)
		}
		fw, _ := mw.CreateFormFile("file", filename)
		_, _ = fw.Write(data)
		_ = mw.Close()
		return authReq(http.MethodPost, "/api/v1/chat/media/upload", token, mw.FormDataContentType(), &buf)
	}

	// Reject .html, .svg, .exe, <img onerror> fake_img.png, >1024-byte padded.png, and zip_polyglot.png uploads!
	for _, bad := range []struct {
		name string
		data []byte
	}{
		{"evil.html", []byte("<script>alert('xss')</script>")},
		{"evil.svg", []byte("<svg onload=alert(1)></svg>")},
		{"malware.exe", []byte("MZ\x90\x00\x03")},
		{"fake_img.png", []byte(`<img src=x onerror="alert(1)">`)},
		{"padded.png", []byte(strings.Repeat(" ", 1025) + "<script>alert(1)</script>")},
		{"zip_polyglot.png", []byte("PK\x03\x04\x14\x00\x00\x00")},
	} {
		resBad := uploadMultipart(aliceTok, "group:all", bad.name, "image", bad.data)
		_ = resBad.Body.Close()
		if resBad.StatusCode != http.StatusBadRequest {
			t.Fatalf("expected 400 Bad Request on dangerous upload %s, got %d", bad.name, resBad.StatusCode)
		}
	}

	// Upload valid PNG to Alice-Bob private DM
	pngBytes := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 'I', 'H', 'D', 'R'}
	resGoodMedia := uploadMultipart(aliceTok, dmChannelID, "dm_shot.png", "image", pngBytes)
	if resGoodMedia.StatusCode != http.StatusOK {
		t.Fatalf("upload valid PNG failed: %d", resGoodMedia.StatusCode)
	}
	var uploadedMedia struct {
		Media struct {
			FileID string `json:"fileId"`
			URL    string `json:"url"`
		} `json:"media"`
	}
	_ = json.NewDecoder(resGoodMedia.Body).Decode(&uploadedMedia)
	_ = resGoodMedia.Body.Close()

	// Unauthenticated GET media -> 401 Unauthorized
	resUnauthMedia := authReq(http.MethodGet, uploadedMedia.Media.URL, "", "", nil)
	_ = resUnauthMedia.Body.Close()
	if resUnauthMedia.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated private media fetch, got %d", resUnauthMedia.StatusCode)
	}

	// 3rd-party Eve GET Alice-Bob DM media -> 403 Forbidden!
	resEveMedia := authReq(http.MethodGet, uploadedMedia.Media.URL, eveTok, "", nil)
	_ = resEveMedia.Body.Close()
	if resEveMedia.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden when Eve fetches Alice-Bob DM attachment, got %d", resEveMedia.StatusCode)
	}

	// Path traversal probe -> 400 Bad Request!
	resTraversal := authReq(http.MethodGet, "/api/v1/chat/media/..%2f..%2fauth_users_v6.json", aliceTok, "", nil)
	_ = resTraversal.Body.Close()
	if resTraversal.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request on encoded path traversal probe, got %d", resTraversal.StatusCode)
	}

	// Bob fetches DM media -> 200 OK + X-Content-Type-Options: nosniff + strict CSP!
	resBobMedia := authReq(http.MethodGet, uploadedMedia.Media.URL, bobTok, "", nil)
	gotBytes, _ := io.ReadAll(resBobMedia.Body)
	_ = resBobMedia.Body.Close()
	if resBobMedia.StatusCode != http.StatusOK || !bytes.Equal(gotBytes, pngBytes) {
		t.Fatalf("Bob fetch DM media failed: status=%d len=%d", resBobMedia.StatusCode, len(gotBytes))
	}
	if resBobMedia.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing X-Content-Type-Options: nosniff header")
	}
	if !strings.Contains(resBobMedia.Header.Get("Content-Security-Policy"), "default-src 'none'") {
		t.Fatalf("missing strict Content-Security-Policy header: %q", resBobMedia.Header.Get("Content-Security-Policy"))
	}

	// 9. Natural text @username, @displayName, and spaces/parens "@系统管理员 (admin)(usr_xxx)" mention parsing + WS chat_mention!
	naturalTok, naturalID := registerHelper(t, srv.URL, "bob_member", "BobNat#2026", "系统管理员 (bob_member)")
	natWS, natR := dialRawWebSocket(t, addr, "/ws/chat?token="+url.QueryEscape(naturalTok))
	defer natWS.Close()
	// Mark group:all read initially for bob_member
	initReadBody, _ := json.Marshal(map[string]any{"channelId": "group:all", "seqId": 0})
	rInitRead := authReq(http.MethodPost, "/api/v1/chat/read", naturalTok, "application/json", bytes.NewReader(initReadBody))
	_ = rInitRead.Body.Close()

	// 9a. Pure natural text "@bob_member 请确认字幕" (NO explicit mentionUserIds passed by client!)
	natText1, _ := json.Marshal(map[string]any{
		"channelId": "group:all",
		"text":      "@bob_member 请确认字幕轴线",
	})
	resNat1 := authReq(http.MethodPost, "/api/v1/chat/messages", aliceTok, "application/json", bytes.NewReader(natText1))
	if resNat1.StatusCode != http.StatusOK {
		t.Fatalf("send natural @bob_member failed: %d", resNat1.StatusCode)
	}
	_ = resNat1.Body.Close()

	resNatCh1 := authReq(http.MethodGet, "/api/v1/chat/channels", naturalTok, "", nil)
	var natChData1 struct {
		Channels []struct {
			ID               string `json:"id"`
			HasMentionUnread bool   `json:"hasMentionUnread"`
		} `json:"channels"`
	}
	_ = json.NewDecoder(resNatCh1.Body).Decode(&natChData1)
	_ = resNatCh1.Body.Close()
	sawMentionUnread1 := false
	for _, ch := range natChData1.Channels {
		if ch.ID == "group:all" && ch.HasMentionUnread {
			sawMentionUnread1 = true
		}
	}
	if !sawMentionUnread1 {
		t.Fatalf("expected natural text @bob_member to set hasMentionUnread=true, got %+v", natChData1.Channels)
	}

	// Verify WS delivered high-priority "chat_mention" frame to bob_member!
	_ = natWS.SetReadDeadline(time.Now().Add(3 * time.Second))
	sawMentionWS := false
	for i := 0; i < 8; i++ {
		f, rErr := readServerWSFrame(natR)
		if rErr != nil {
			break
		}
		if strings.Contains(string(f), `"chat_mention"`) && strings.Contains(string(f), "请确认字幕轴线") {
			sawMentionWS = true
			break
		}
	}
	if !sawMentionWS {
		t.Fatalf("expected bob_member WS to receive chat_mention event for natural @bob_member")
	}

	// Clear read cursor, then test space + parens displayName "@系统管理员 (bob_member)(<naturalID>) 请审批"
	rClearRead := authReq(http.MethodPost, "/api/v1/chat/read", naturalTok, "application/json", bytes.NewReader(initReadBody))
	_ = rClearRead.Body.Close()

	natText2, _ := json.Marshal(map[string]any{
		"channelId": "group:all",
		"text":      "@系统管理员 (bob_member)(" + naturalID + ") 请审批终混母带",
	})
	resNat2 := authReq(http.MethodPost, "/api/v1/chat/messages", aliceTok, "application/json", bytes.NewReader(natText2))
	if resNat2.StatusCode != http.StatusOK {
		t.Fatalf("send @系统管理员 (bob_member)(id) failed: %d", resNat2.StatusCode)
	}
	_ = resNat2.Body.Close()

	resNatCh2 := authReq(http.MethodGet, "/api/v1/chat/channels", naturalTok, "", nil)
	var natChData2 struct {
		Channels []struct {
			ID               string `json:"id"`
			HasMentionUnread bool   `json:"hasMentionUnread"`
		} `json:"channels"`
	}
	_ = json.NewDecoder(resNatCh2.Body).Decode(&natChData2)
	_ = resNatCh2.Body.Close()
	sawMentionUnread2 := false
	for _, ch := range natChData2.Channels {
		if ch.ID == "group:all" && ch.HasMentionUnread {
			sawMentionUnread2 = true
		}
	}
	if !sawMentionUnread2 {
		t.Fatalf("expected @系统管理员 (bob_member)(id) with spaces & parens to set hasMentionUnread=true, got %+v", natChData2.Channels)
	}
}

func TestServerModeEditingHTTP403IsolationAndSandboxEnforcement(t *testing.T) {
	dataDir := t.TempDir()
	app, err := BuildApp(AppConfig{
		Mode:    "server",
		DataDir: dataDir,
	})
	if err != nil {
		t.Fatalf("BuildApp(server): %v", err)
	}
	t.Cleanup(app.Shutdown)
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()

	registerUser := func(username, disp string) (string, string) {
		body, _ := json.Marshal(map[string]string{
			"username":    username,
			"password":    "StrongPass#2026",
			"displayName": disp,
		})
		res, err := http.Post(srv.URL+"/api/v1/auth/register", "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatalf("register %s: %v", username, err)
		}
		defer res.Body.Close()
		var out struct {
			Token string `json:"token"`
			User  struct {
				ID string `json:"id"`
			} `json:"user"`
		}
		_ = json.NewDecoder(res.Body).Decode(&out)
		if out.Token == "" {
			t.Fatalf("empty token for %s", username)
		}
		return out.User.ID, out.Token
	}

	doJSON := func(method, path, token string, payload any) (*http.Response, map[string]any) {
		var rdr *bytes.Reader
		if payload != nil {
			b, _ := json.Marshal(payload)
			rdr = bytes.NewReader(b)
		} else {
			rdr = bytes.NewReader(nil)
		}
		req, _ := http.NewRequest(method, srv.URL+path, rdr)
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		var data map[string]any
		_ = json.NewDecoder(res.Body).Decode(&data)
		_ = res.Body.Close()
		return res, data
	}

	// 1. Unauthenticated access in --mode server must return 401
	resUnauth, _ := doJSON(http.MethodGet, "/api/v1/editing/projects", "", nil)
	if resUnauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated editing request, got %d", resUnauth.StatusCode)
	}

	aliceID, aliceTok := registerUser("editor_alice", "剪辑师Alice")
	_, bobTok := registerUser("editor_bob", "剪辑师Bob")

	// 2. Alice creates a 4:5 23.976fps project with sample shots
	resCreate, createData := doJSON(http.MethodPost, "/api/v1/editing/projects", aliceTok, map[string]any{
		"name":            "Alice漫剧第01集",
		"ratio":           "4:5",
		"language":        "both",
		"fps":             "23.976",
		"protectDialogue": true,
		"seedSampleShots": true,
	})
	if resCreate.StatusCode != http.StatusOK {
		t.Fatalf("Alice create project failed (%d): %v", resCreate.StatusCode, createData)
	}
	aliceProj := createData["project"].(map[string]any)
	aliceProjID := aliceProj["id"].(string)

	// 3. Bob attempts cross-user access to Alice's project & userId impersonation -> MUST return 403 Forbidden!
	resBobRead, _ := doJSON(http.MethodGet, "/api/v1/editing/projects/detail?projectId="+aliceProjID, bobTok, nil)
	if resBobRead.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when Bob reads Alice's project, got %d", resBobRead.StatusCode)
	}
	resBobImp, _ := doJSON(http.MethodGet, "/api/v1/editing/projects?userId="+aliceID, bobTok, nil)
	if resBobImp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when Bob passes Alice's userId, got %d", resBobImp.StatusCode)
	}
	resBobMut, _ := doJSON(http.MethodPost, "/api/v1/editing/projects/op", bobTok, map[string]any{
		"projectId": aliceProjID,
		"op":        "undo",
	})
	if resBobMut.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when Bob mutates Alice's project, got %d", resBobMut.StatusCode)
	}

	// 4. Malicious host paths, UNC paths & traversal attacks across editing endpoints -> MUST return 403 or 400!
	badPaths := []string{
		`C:\Windows\System32\drivers\etc\hosts`,
		`D:\PrivateVideos\ep01.mp4`,
		`/etc/passwd`,
		`\\192.168.1.88\nas\ep01.mp4`,
		`../` + aliceID + `/drafts`,
		`drafts/../../` + aliceID + `/media`,
	}
	for _, bp := range badPaths {
		resAtk1, _ := doJSON(http.MethodPost, "/api/v1/editing/border-detector/scan", bobTok, map[string]any{
			"targetPath": bp,
		})
		if resAtk1.StatusCode != http.StatusForbidden && resAtk1.StatusCode != http.StatusBadRequest {
			t.Fatalf("SECURITY FAILURE: border-detector allowed %q (status=%d)", bp, resAtk1.StatusCode)
		}
		resAtk2, _ := doJSON(http.MethodPost, "/api/v1/editing/sequence-rename/preview", bobTok, map[string]any{
			"sourceFolders": []string{bp},
			"renameInPlace": true,
			"namingMode":    "drama_episode",
			"dramaName":     "越权测试",
		})
		if resAtk2.StatusCode != http.StatusForbidden && resAtk2.StatusCode != http.StatusBadRequest {
			t.Fatalf("SECURITY FAILURE: sequence-rename allowed %q (status=%d)", bp, resAtk2.StatusCode)
		}
	}

	// 5. Secondary / disabled-mode optional path fields & "." root escape attempts over HTTP -> MUST return 400 or 403!
	resDotRecycle, _ := doJSON(http.MethodPost, "/api/v1/editing/draft-library/recycle", bobTok, map[string]any{
		"draftDir": ".",
		"reason":   "attempt root escape",
	})
	if resDotRecycle.StatusCode != http.StatusBadRequest && resDotRecycle.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 400/403 when recycling '.', got %d", resDotRecycle.StatusCode)
	}

	resWfSec, _ := doJSON(http.MethodPost, "/api/v1/editing/workflow/run", bobTok, map[string]any{
		"title":            "测试剧",
		"makeSplit":        true,
		"splitOutputDir":   "wf/split",
		"manualFirstEp":    `C:\Windows\win.ini`,
		"trailer":          false,
		"trailerOutputDir": `../` + aliceID + `/trailer`,
	})
	if resWfSec.StatusCode != http.StatusForbidden && resWfSec.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400/403 on secondary workflow path fields, got %d", resWfSec.StatusCode)
	}

	resRcSec, _ := doJSON(http.MethodPost, "/api/v1/editing/roughcut/run", bobTok, map[string]any{
		"mode":        "domestic",
		"title":       "粗剪越界检测",
		"scriptText":  "萧寒：拔剑！",
		"scriptPath":  `/etc/passwd`,
		"inspectOnly": true,
	})
	if resRcSec.StatusCode != http.StatusForbidden && resRcSec.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400/403 on roughcut unused scriptPath, got %d", resRcSec.StatusCode)
	}

	// 6. Alice exports Jianying 6.0.1 draft inside her own sandbox -> succeeds & returns clean sandbox-relative path!
	resExp, expData := doJSON(http.MethodPost, "/api/v1/editing/projects/export-jianying", aliceTok, map[string]any{
		"projectId":         aliceProjID,
		"draftName":         "Alice漫剧草稿",
		"outputParentDir":   "drafts",
		"allowOverwrite":    true,
		"allowWhileRunning": true,
	})
	if resExp.StatusCode != http.StatusOK {
		t.Fatalf("Alice sandbox export failed (%d): %v", resExp.StatusCode, expData)
	}
	expObj := expData["export"].(map[string]any)
	if expObj["draftDir"] != "drafts/Alice漫剧草稿" {
		t.Fatalf("expected sandbox-relative draftDir 'drafts/Alice漫剧草稿', got %v", expObj["draftDir"])
	}
}
