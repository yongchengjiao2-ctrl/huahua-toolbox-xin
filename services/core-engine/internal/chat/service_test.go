package chat

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRecallAuthorizationOwnershipAndAdmin(t *testing.T) {
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	msgAlice := svc.Send("group:all", "usr_alice", "Alice", "成员", "这是 Alice 的分镜进度汇报")
	msgBob := svc.Send("group:all", "usr_bob", "Bob", "成员", "这是 Bob 的音频对轨说明")

	// 1. Bob (non-admin) CANNOT recall Alice's message -> ErrRecallForbidden
	if err := svc.RecallAuthorized(msgAlice.ID, "usr_bob", false); !errors.Is(err, ErrRecallForbidden) {
		t.Fatalf("expected ErrRecallForbidden when Bob recalls Alice's message, got %v", err)
	}

	// 2. Alice CAN recall her own message
	if err := svc.RecallAuthorized(msgAlice.ID, "usr_alice", false); err != nil {
		t.Fatalf("expected Alice to recall her own message, got %v", err)
	}

	// 3. Admin CAN recall Bob's message
	if err := svc.RecallAuthorized(msgBob.ID, "usr_admin", true); err != nil {
		t.Fatalf("expected admin to recall Bob's message, got %v", err)
	}
}

func TestServerModePrivateDMAndCustomGroupIsolation(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewServiceWithConfig(Config{
		DataDir: dir,
		Mode:    "server",
		UserDirectory: func() []UserDirectoryItem {
			return []UserDirectoryItem{
				{UserID: "usr_admin_01", Username: "admin", DisplayName: "Admin", IsAdmin: true},
				{UserID: "usr_alice_02", Username: "alice", DisplayName: "Alice", IsAdmin: false},
				{UserID: "usr_bob_03", Username: "bob", DisplayName: "Bob", IsAdmin: false},
				{UserID: "usr_eve_04", Username: "eve", DisplayName: "Eve", IsAdmin: false},
			}
		},
	})
	if err != nil {
		t.Fatalf("NewServiceWithConfig failed: %v", err)
	}

	admin := Actor{UserID: "usr_admin_01", Username: "admin", DisplayName: "Admin", IsAdmin: true}
	alice := Actor{UserID: "usr_alice_02", Username: "alice", DisplayName: "Alice"}
	bob := Actor{UserID: "usr_bob_03", Username: "bob", DisplayName: "Bob"}
	eve := Actor{UserID: "usr_eve_04", Username: "eve", DisplayName: "Eve"}

	// 1. Canonical DM ID regardless of order (handles userId containing underscores!)
	dmAB, err := DirectChannelID(bob.UserID, alice.UserID)
	if err != nil || dmAB != "dm:usr_alice_02_usr_bob_03" {
		t.Fatalf("unexpected canonical DM ID: %q err=%v", dmAB, err)
	}

	dmMsg, err := svc.SendRich(alice, SendInput{
		ChannelID: dmAB,
		Text:      "机密分镜预算 98000 元",
	})
	if err != nil {
		t.Fatalf("Alice send DM to Bob failed: %v", err)
	}

	// Bob CAN read the DM
	bobHistory, err := svc.QueryHistoryAuthorized(bob, dmAB, 0, 50, "")
	if err != nil || len(bobHistory) != 1 || bobHistory[0].ID != dmMsg.ID {
		t.Fatalf("Bob failed to read DM: len=%d err=%v", len(bobHistory), err)
	}

	// Eve CANNOT read DM, CANNOT send to DM, CANNOT search DM -> ErrChannelForbidden
	if _, err := svc.QueryHistoryAuthorized(eve, dmAB, 0, 50, ""); !errors.Is(err, ErrChannelForbidden) {
		t.Fatalf("expected ErrChannelForbidden when Eve reads Alice-Bob DM, got %v", err)
	}
	if _, err := svc.SendRich(eve, SendInput{ChannelID: dmAB, Text: "冒充插入"}); !errors.Is(err, ErrChannelForbidden) {
		t.Fatalf("expected ErrChannelForbidden when Eve sends to Alice-Bob DM, got %v", err)
	}
	if _, err := svc.SearchAuthorized(eve, dmAB, "98000", 20); !errors.Is(err, ErrChannelForbidden) {
		t.Fatalf("expected ErrChannelForbidden when Eve searches Alice-Bob DM, got %v", err)
	}
	// Even uninvolved Admin is NOT one of the 2 DM participants -> ErrChannelForbidden!
	if _, err := svc.QueryHistoryAuthorized(admin, dmAB, 0, 50, ""); !errors.Is(err, ErrChannelForbidden) {
		t.Fatalf("expected ErrChannelForbidden when non-participant admin probes 1v1 DM, got %v", err)
	}

	// Eve cannot leak Alice's DM content by quoting dmMsg.ID in group:all!
	quoteProbe, err := svc.SendRich(eve, SendInput{
		ChannelID: "group:all",
		ReplyToID: dmMsg.ID,
		Text:      "尝试跨频道引用探测",
	})
	if err != nil {
		t.Fatalf("Eve send group:all failed: %v", err)
	}
	if quoteProbe.ReplyPreview != nil {
		t.Fatalf("SECURITY BREACH: cross-channel replyToId leaked private DM preview: %+v", quoteProbe.ReplyPreview)
	}

	// 2. Custom Group Isolation ("group:custom_<id>")
	grp, err := svc.CreateGroup(alice, "S级漫剧核心组", []string{bob.UserID})
	if err != nil || !strings.HasPrefix(grp.ChannelID, "group:custom_") {
		t.Fatalf("CreateGroup failed: grp=%+v err=%v", grp, err)
	}
	if _, err := svc.SendRich(bob, SendInput{
		ChannelID: grp.ChannelID,
		Text:      "私有群核心大纲：暗影之刃反转结局",
	}); err != nil {
		t.Fatalf("Bob send to custom group failed: %v", err)
	}

	// Eve (non-member) CANNOT read history, send message, search, or add herself to custom group!
	if _, err := svc.QueryHistoryAuthorized(eve, grp.ChannelID, 0, 50, ""); !errors.Is(err, ErrChannelForbidden) {
		t.Fatalf("expected ErrChannelForbidden when Eve reads custom group, got %v", err)
	}
	if _, err := svc.SendRich(eve, SendInput{ChannelID: grp.ChannelID, Text: "越权发言"}); !errors.Is(err, ErrChannelForbidden) {
		t.Fatalf("expected ErrChannelForbidden when Eve sends to custom group, got %v", err)
	}
	if _, err := svc.UpdateGroup(eve, grp.ID, nil, nil, []string{eve.UserID}, nil); !errors.Is(err, ErrGroupManageForbidden) {
		t.Fatalf("expected ErrGroupManageForbidden when Eve tries adding herself to custom group, got %v", err)
	}

	// Eve's global search MUST NOT leak neither Alice-Bob DM ("98000") nor private custom group ("暗影之刃")!
	for _, secretKw := range []string{"98000", "暗影之刃"} {
		hits, err := svc.SearchAuthorized(eve, "", secretKw, 50)
		if err != nil {
			t.Fatalf("Eve global search error: %v", err)
		}
		if len(hits) != 0 {
			t.Fatalf("SECURITY BREACH: Eve global search for %q leaked %d private messages!", secretKw, len(hits))
		}
	}

	// Alice (group owner) adds Eve to custom group -> now Eve CAN read!
	if _, err := svc.UpdateGroup(alice, grp.ID, nil, nil, []string{eve.UserID}, nil); err != nil {
		t.Fatalf("Alice add Eve to custom group failed: %v", err)
	}
	eveGroupMsgs, err := svc.QueryHistoryAuthorized(eve, grp.ChannelID, 0, 50, "")
	if err != nil || len(eveGroupMsgs) != 1 {
		t.Fatalf("expected Eve to read custom group after being added by owner, len=%d err=%v", len(eveGroupMsgs), err)
	}
}

func TestIdempotencyReadCursorsMentionsAndJournalRecovery(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewServiceWithConfig(Config{DataDir: dir, Mode: "server"})
	if err != nil {
		t.Fatalf("NewServiceWithConfig failed: %v", err)
	}

	admin := Actor{UserID: "usr_admin", Username: "admin", DisplayName: "Admin", IsAdmin: true}
	alice := Actor{UserID: "usr_alice", Username: "alice", DisplayName: "Alice"}
	bob := Actor{UserID: "usr_bob", Username: "bob", DisplayName: "Bob"}

	// 1. clientMsgId idempotent deduplication across retries
	first, err := svc.SendRich(alice, SendInput{
		ChannelID:   "group:all",
		ClientMsgID: "cmsg_retry_001",
		Text:        "网络抖动幂等发信测试",
	})
	if err != nil {
		t.Fatalf("first send failed: %v", err)
	}
	second, err := svc.SendRich(alice, SendInput{
		ChannelID:   "group:all",
		ClientMsgID: "cmsg_retry_001",
		Text:        "网络抖动幂等发信测试",
	})
	if err != nil {
		t.Fatalf("second retry send failed: %v", err)
	}
	if first.ID != second.ID || first.SeqID != second.SeqID {
		t.Fatalf("expected idempotent clientMsgId to return identical message, got %+v vs %+v", first, second)
	}

	// 2. Non-admin mentionAll blocked by default in server mode; Admin mentionAll & @Bob tracked in ReadCursor
	if _, err := svc.SendRich(alice, SendInput{
		ChannelID:  "group:all",
		MentionAll: true,
		Text:       "@所有人 普通成员尝试全员提醒",
	}); !errors.Is(err, ErrMentionAllForbidden) {
		t.Fatalf("expected ErrMentionAllForbidden for regular member in server mode, got %v", err)
	}

	_, err = svc.SendRich(alice, SendInput{
		ChannelID:      "group:all",
		MentionUserIDs: []string{bob.UserID},
		Text:           "@Bob(usr_bob) 请核对第三镜口型",
	})
	if err != nil {
		t.Fatalf("Alice mention Bob failed: %v", err)
	}

	bobChannels := svc.ChannelsForActor(bob)
	var allCh *Channel
	for i := range bobChannels {
		if bobChannels[i].ID == "group:all" {
			allCh = &bobChannels[i]
			break
		}
	}
	if allCh == nil || allCh.UnreadCount != 2 || !allCh.HasMentionUnread {
		t.Fatalf("expected Bob unreadCount=2 and hasMentionUnread=true on group:all, got %+v", allCh)
	}

	// Mark read clears unreadCount and hasMentionUnread
	updatedCh, err := svc.MarkRead(bob, "group:all", 0)
	if err != nil || updatedCh.UnreadCount != 0 || updatedCh.HasMentionUnread {
		t.Fatalf("expected unreadCount=0 and hasMentionUnread=false after MarkRead, got %+v err=%v", updatedCh, err)
	}

	// 3. Dice 1~6 crypto/rand + Admin one-shot dice-override + non-admin 403
	if _, err := svc.SetDiceOverride(alice, bob.UserID, "", 6); !errors.Is(err, ErrDiceOverrideForbidden) {
		t.Fatalf("expected ErrDiceOverrideForbidden for non-admin, got %v", err)
	}
	if _, err := svc.SetDiceOverride(admin, bob.UserID, "", 99); !errors.Is(err, ErrDiceInvalidValue) {
		t.Fatalf("expected ErrDiceInvalidValue for value=99, got %v", err)
	}
	if _, err := svc.SetDiceOverride(admin, bob.UserID, "", 5); err != nil {
		t.Fatalf("admin SetDiceOverride(5) failed: %v", err)
	}

	// Bob tries cheating with DiceValue=1, but admin's one-shot override (5) wins!
	roll1, err := svc.SendRich(bob, SendInput{
		ChannelID: "group:all",
		MediaKind: "dice",
		DiceValue: 1,
	})
	if err != nil || roll1.DiceValue != 5 {
		t.Fatalf("expected 1st roll to hit one-shot override 5, got %+v err=%v", roll1, err)
	}

	// Override must be auto-consumed after 1 hit; next 30 rolls must all be valid 1..6!
	remOverrides, _ := svc.ListDiceOverrides(admin)
	if len(remOverrides) != 0 {
		t.Fatalf("expected one-shot dice override to be consumed & cleared, got %+v", remOverrides)
	}
	for i := 0; i < 30; i++ {
		r, err := svc.SendRich(bob, SendInput{ChannelID: "group:all", MediaKind: "dice", DiceValue: 999})
		if err != nil || r.DiceValue < 1 || r.DiceValue > 6 {
			t.Fatalf("expected server crypto/rand dice in [1,6], got %+v err=%v", r, err)
		}
	}

	// 4. Restart service on same DataDir -> verify WAL recovery of messages and read cursors!
	reloaded, err := NewServiceWithConfig(Config{DataDir: dir, Mode: "server"})
	if err != nil {
		t.Fatalf("reload NewServiceWithConfig failed: %v", err)
	}
	msgs, err := reloaded.QueryHistoryAuthorized(bob, "group:all", 0, 100, "")
	if err != nil || len(msgs) < 33 {
		t.Fatalf("expected WAL journal replay to recover >=33 messages, got %d err=%v", len(msgs), err)
	}
}

func TestMediaSecurityWhitelistMagicBytesSizeTraversalAndHeaders(t *testing.T) {
	svc, err := NewServiceWithConfig(Config{DataDir: t.TempDir(), Mode: "server"})
	if err != nil {
		t.Fatalf("NewServiceWithConfig failed: %v", err)
	}
	alice := Actor{UserID: "usr_alice", Username: "alice", DisplayName: "Alice"}
	bob := Actor{UserID: "usr_bob", Username: "bob", DisplayName: "Bob"}
	eve := Actor{UserID: "usr_eve", Username: "eve", DisplayName: "Eve"}

	// 1. Dangerous extensions & extension-spoofed polyglots MUST ALL be rejected by positive magic-byte verification!
	badFiles := []struct {
		name string
		body []byte
	}{
		{"xss.html", []byte("<html><script>alert(1)</script></html>")},
		{"xss.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"></svg>`)},
		{"payload.js", []byte("alert(document.cookie)")},
		{"trojan.exe", []byte("MZ\x90\x00\x03\x00\x00\x00")},
		{"disguised_svg.png", []byte(`<svg onload="alert(1)"></svg>`)},
		{"disguised_html.jpg", []byte(`<!DOCTYPE html><script>alert(1)</script>`)},
		{"disguised_pe.png", []byte("MZ\x90\x00\x03\x00\x00\x00binary")},
		// Regression: <img onerror>, >1024-byte whitespace-padded script, ZIP polyglot, plain text, fake MP4/MP3/WAV
		{"fake_img.png", []byte(`<img src=x onerror="alert(1)">`)},
		{"padded.png", []byte(strings.Repeat(" ", 1025) + "<script>alert(1)</script>")},
		{"zip_polyglot.png", []byte("PK\x03\x04\x14\x00\x00\x00\x08\x00archive")},
		{"plain_text.png", []byte("just plain ascii text pretending to be png")},
		{"fake_video.mp4", []byte("\x00\x00\x00\x18badboxtype123456")},
		{"fake_audio.mp3", []byte("not_an_id3_or_mpeg_frame")},
		{"fake_voice.wav", []byte("RIFF\x24\x00\x00\x00FAKEdata")},
	}
	for _, bf := range badFiles {
		if _, err := svc.SaveMedia(alice, "group:all", bf.name, "image", 0, "", bytes.NewReader(bf.body)); !errors.Is(err, ErrMediaInvalid) {
			t.Fatalf("expected ErrMediaInvalid for %s, got %v", bf.name, err)
		}
	}

	// Verify positive magic-byte valid formats succeed (.jpg, .gif, .webp, .bmp, .wav, .ogg, .webm, .mp4, .mp3)
	goodFormats := []struct {
		name string
		kind string
		body []byte
	}{
		{"ok.jpg", "image", []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 'J', 'F', 'I', 'F'}},
		{"ok.gif", "image", []byte("GIF89a\x01\x00\x01\x00")},
		{"ok.webp", "image", []byte("RIFF\x1a\x00\x00\x00WEBPVP8 ")},
		{"ok.bmp", "image", []byte("BM\x36\x00\x00\x00\x00\x00\x00\x00\x36\x00\x00\x00")},
		{"ok.wav", "voice", []byte("RIFF\x24\x00\x00\x00WAVEfmt ")},
		{"ok.ogg", "voice", []byte("OggS\x00\x02\x00\x00")},
		{"ok.webm", "voice", []byte{0x1a, 0x45, 0xdf, 0xa3, 0x9f, 0x42, 0x86, 0x81}},
		{"ok.mp4", "video", []byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'm', 'p', '4', '2'}},
		{"ok.mp3", "voice", []byte("ID3\x04\x00\x00\x00\x00\x00\x00")},
		{"ok_sync.aac", "voice", []byte{0xff, 0xf1, 0x50, 0x80}},
	}
	for _, gf := range goodFormats {
		if _, err := svc.SaveMedia(alice, "group:all", gf.name, gf.kind, 1.5, "", bytes.NewReader(gf.body)); err != nil {
			t.Fatalf("expected valid magic-byte format %s to succeed, got %v", gf.name, err)
		}
	}

	// 2. Oversized file (> 32MB) MUST be rejected with ErrMediaTooLarge!
	oversized := bytes.Repeat([]byte{0x89, 'P', 'N', 'G'}, (MaxMediaUploadBytes/4)+4)
	if _, err := svc.SaveMedia(alice, "group:all", "huge.png", "image", 0, "", bytes.NewReader(oversized)); !errors.Is(err, ErrMediaTooLarge) {
		t.Fatalf("expected ErrMediaTooLarge for >32MB upload, got %v", err)
	}

	// 3. Valid PNG uploaded to private DM between Alice & Bob
	dmID, _ := DirectChannelID(alice.UserID, bob.UserID)
	validPNG := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 'I', 'H', 'D', 'R'}
	meta, err := svc.SaveMedia(alice, dmID, "storyboard_frame.png", "image", 0, "", bytes.NewReader(validPNG))
	if err != nil {
		t.Fatalf("SaveMedia valid PNG failed: %v", err)
	}

	// 4. Path traversal checks MUST fail!
	for _, badID := range []string{"../chat_state_v6.json", "..\\secret.png", "med_../../evil.png", "med_1234567890ab.svg"} {
		if _, err := ValidateSafeMediaFileID(badID); err == nil {
			t.Fatalf("expected traversal/invalid fileId %q to be rejected", badID)
		}
	}

	// 5. Eve (3rd party) trying to ServeMedia from Alice-Bob DM MUST get ErrMediaForbidden!
	recEve := httptest.NewRecorder()
	reqEve := httptest.NewRequest(http.MethodGet, meta.URL, nil)
	if err := svc.ServeMedia(recEve, reqEve, eve, meta.FileID); !errors.Is(err, ErrMediaForbidden) {
		t.Fatalf("expected ErrMediaForbidden when Eve accesses private DM attachment, got %v", err)
	}

	// 6. Bob (DM participant) gets 206 Partial Content on Range request + mandatory nosniff & CSP headers!
	recBob := httptest.NewRecorder()
	reqBob := httptest.NewRequest(http.MethodGet, meta.URL, nil)
	reqBob.Header.Set("Range", "bytes=0-7")
	if err := svc.ServeMedia(recBob, reqBob, bob, meta.FileID); err != nil {
		t.Fatalf("Bob ServeMedia failed: %v", err)
	}
	if recBob.Code != http.StatusPartialContent {
		t.Fatalf("expected 206 Partial Content for Range request, got %d", recBob.Code)
	}
	if got := recBob.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("expected X-Content-Type-Options: nosniff, got %q", got)
	}
	if csp := recBob.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") {
		t.Fatalf("expected strict CSP header, got %q", csp)
	}
}

func TestNaturalMentionsUsernameDisplayNameSpacesParensAndBoundary(t *testing.T) {
	svc, err := NewServiceWithConfig(Config{
		DataDir: t.TempDir(),
		Mode:    "server",
		UserDirectory: func() []UserDirectoryItem {
			// Simulate newly registered accounts in authSvc that have NEVER sent any chat message yet!
			return []UserDirectoryItem{
				{UserID: "usr_sys_admin", Username: "admin", DisplayName: "系统管理员 (admin)", IsAdmin: true},
				{UserID: "usr_alice", Username: "alice_writer", DisplayName: "Alice", IsAdmin: false},
				{UserID: "usr_bob", Username: "bob", DisplayName: "Bob", IsAdmin: false},
				{UserID: "usr_bobby", Username: "bobby", DisplayName: "Bob Member", IsAdmin: false},
			}
		},
	})
	if err != nil {
		t.Fatalf("NewServiceWithConfig failed: %v", err)
	}

	admin := Actor{UserID: "usr_sys_admin", Username: "admin", DisplayName: "系统管理员 (admin)", IsAdmin: true}
	alice := Actor{UserID: "usr_alice", Username: "alice_writer", DisplayName: "Alice"}
	bob := Actor{UserID: "usr_bob", Username: "bob", DisplayName: "Bob"}
	bobby := Actor{UserID: "usr_bobby", Username: "bobby", DisplayName: "Bob Member"}

	hasGroupAllMentionUnread := func(a Actor) bool {
		for _, ch := range svc.ChannelsForActor(a) {
			if ch.ID == "group:all" {
				return ch.HasMentionUnread
			}
		}
		return false
	}

	// 1. Word-boundary + longest-match check: "@bobby 请确认字幕" MUST mention usr_bobby and MUST NOT falsely mention usr_bob!
	if _, err := svc.SendRich(alice, SendInput{
		ChannelID: "group:all",
		Text:      "@bobby 请确认字幕",
	}); err != nil {
		t.Fatalf("send @bobby failed: %v", err)
	}
	if !hasGroupAllMentionUnread(bobby) {
		t.Fatalf("expected @bobby natural username mention to set hasMentionUnread=true for bobby")
	}
	if hasGroupAllMentionUnread(bob) {
		t.Fatalf("expected @bobby NOT to falsely trigger hasMentionUnread for @bob")
	}
	_, _ = svc.MarkRead(bobby, "group:all", 0)
	_, _ = svc.MarkRead(bob, "group:all", 0)

	// 2. Natural @DisplayName with space ("@Bob Member 请看分镜") -> triggers bobby, NOT bob!
	if _, err := svc.SendRich(alice, SendInput{
		ChannelID: "group:all",
		Text:      "@Bob Member 请看分镜",
	}); err != nil {
		t.Fatalf("send @Bob Member failed: %v", err)
	}
	if !hasGroupAllMentionUnread(bobby) {
		t.Fatalf("expected @Bob Member (displayName with space) to set hasMentionUnread=true for bobby")
	}
	if hasGroupAllMentionUnread(bob) {
		t.Fatalf("expected @Bob Member longest-match NOT to trigger @Bob")
	}
	_, _ = svc.MarkRead(bobby, "group:all", 0)

	// 3. Natural @Bob followed immediately by CJK / space -> triggers bob!
	if _, err := svc.SendRich(alice, SendInput{
		ChannelID: "group:all",
		Text:      "@Bob 请确认配乐轨",
	}); err != nil {
		t.Fatalf("send @Bob failed: %v", err)
	}
	if !hasGroupAllMentionUnread(bob) {
		t.Fatalf("expected @Bob natural displayName mention to set hasMentionUnread=true for bob")
	}
	_, _ = svc.MarkRead(bob, "group:all", 0)

	// 4. DisplayName containing BOTH spaces and parentheses: "@系统管理员 (admin)(usr_sys_admin) 请审批"
	if _, err := svc.SendRich(alice, SendInput{
		ChannelID: "group:all",
		Text:      "@系统管理员 (admin)(usr_sys_admin) 请审批预算",
	}); err != nil {
		t.Fatalf("send @系统管理员 (admin)(usr_sys_admin) failed: %v", err)
	}
	if !hasGroupAllMentionUnread(admin) {
		t.Fatalf("expected @系统管理员 (admin)(usr_sys_admin) to set hasMentionUnread=true for admin")
	}
}

func TestPublicLobbyOptOut(t *testing.T) {
	cfg := Config{DataDir: t.TempDir(), Mode: "server"}
	svc, err := NewServiceWithConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	alice := Actor{UserID: "alice"}
	bob := Actor{UserID: "bob"}
	if err = svc.SetLobbyJoined(alice, false); err != nil {
		t.Fatal(err)
	}
	svc, err = NewServiceWithConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, ch := range svc.ChannelsForActor(alice) {
		if ch.ID == "group:all" {
			t.Fatal("left lobby still listed")
		}
	}
	if _, err = svc.AuthorizeChannel(alice, "group:all"); err == nil {
		t.Fatal("lobby still accessible")
	}
	if svc.canReceiveWSLocked(&subEntry{userID: "alice"}, "group:all") {
		t.Fatal("still subscribed")
	}
	if _, err = svc.AuthorizeChannel(bob, "group:all"); err != nil {
		t.Fatal(err)
	}
	if err = svc.SetLobbyJoined(alice, true); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.AuthorizeChannel(alice, "group:all"); err != nil {
		t.Fatal(err)
	}
}
