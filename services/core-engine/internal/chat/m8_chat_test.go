package chat

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func makeValidPNGBytes(w, h int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.NRGBA{R: uint8((x * 17) % 255), G: 180, B: 120, A: 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func makeValidGIFBytes(w, h int) []byte {
	pal := color.Palette{color.Black, color.White, color.RGBA{R: 38, G: 116, B: 78, A: 255}}
	frame := image.NewPaletted(image.Rect(0, 0, w, h), pal)
	frame.SetColorIndex(0, 0, 2)
	var buf bytes.Buffer
	_ = gif.EncodeAll(&buf, &gif.GIF{
		Image: []*image.Paletted{frame},
		Delay: []int{10},
	})
	return buf.Bytes()
}

func makeValidBMPHeader(w, h int32) []byte {
	buf := make([]byte, 54)
	buf[0] = 'B'
	buf[1] = 'M'
	binary.LittleEndian.PutUint32(buf[2:6], 54)
	binary.LittleEndian.PutUint32(buf[10:14], 54)
	binary.LittleEndian.PutUint32(buf[14:18], 40)
	binary.LittleEndian.PutUint32(buf[18:22], uint32(w))
	binary.LittleEndian.PutUint32(buf[22:26], uint32(h))
	binary.LittleEndian.PutUint16(buf[26:28], 1)
	binary.LittleEndian.PutUint16(buf[28:30], 24)
	return buf
}

func TestM8RecallThreeMinuteWindowAndAdminUnlimited(t *testing.T) {
	svc, err := NewServiceWithConfig(Config{DataDir: t.TempDir(), Mode: "server"})
	if err != nil {
		t.Fatalf("NewServiceWithConfig: %v", err)
	}

	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	svc.SetNowFuncForTest(func() time.Time { return now })

	alice := Actor{UserID: "usr_alice", Username: "alice", DisplayName: "苏沐晴"}
	admin := Actor{UserID: "usr_admin", Username: "admin", DisplayName: "张总控", IsAdmin: true}

	// 1. Regular member recalls own message within 3 minutes (179s) -> SUCCEEDS
	msg1, err := svc.SendRich(alice, SendInput{ChannelID: "group:all", Text: "第12集粗剪已提交"})
	if err != nil {
		t.Fatalf("SendRich msg1: %v", err)
	}
	now = now.Add(179 * time.Second)
	if err := svc.RecallByActor(alice, msg1.ID); err != nil {
		t.Fatalf("expected recall at 179s to succeed, got %v", err)
	}
	hist, _ := svc.QueryHistoryAuthorized(alice, "group:all", 0, 20, "")
	last1 := hist[len(hist)-1]
	if !last1.Recalled || !strings.Contains(last1.Text, "苏沐晴 撤回了一条消息") {
		t.Fatalf("unexpected recalled message state: %+v", last1)
	}

	// 2. Regular member recalls own message AFTER 3 minutes (181s) -> ErrRecallExpired!
	msg2, err := svc.SendRich(alice, SendInput{ChannelID: "group:all", Text: "超时无法由普通成员撤回的消息"})
	if err != nil {
		t.Fatalf("SendRich msg2: %v", err)
	}
	now = now.Add(181 * time.Second)
	if err := svc.RecallByActor(alice, msg2.ID); !errors.Is(err, ErrRecallExpired) {
		t.Fatalf("expected ErrRecallExpired at 181s for regular member, got %v", err)
	}

	// 3. Admin recalls Alice's expired message even 2 hours later -> SUCCEEDS!
	now = now.Add(2 * time.Hour)
	if err := svc.RecallByActor(admin, msg2.ID); err != nil {
		t.Fatalf("expected Admin to recall expired message without time limit, got %v", err)
	}
	hist2, _ := svc.QueryHistoryAuthorized(alice, "group:all", 0, 20, "")
	last2 := hist2[len(hist2)-1]
	if !last2.Recalled || !strings.Contains(last2.Text, "管理员(张总控) 撤回了一条消息") {
		t.Fatalf("expected msg2 recalled by admin, got %+v", last2)
	}
}

func TestM8GroupOnlyDiceAndAntiSpoof(t *testing.T) {
	svc, err := NewServiceWithConfig(Config{
		DataDir: t.TempDir(),
		Mode:    "server",
		UserDirectory: func() []UserDirectoryItem {
			return []UserDirectoryItem{
				{UserID: "usr_alice", Username: "alice", DisplayName: "Alice"},
				{UserID: "usr_bob", Username: "bob", DisplayName: "Bob"},
			}
		},
	})
	if err != nil {
		t.Fatalf("NewServiceWithConfig: %v", err)
	}
	alice := Actor{UserID: "usr_alice", Username: "alice", DisplayName: "Alice"}
	bob := Actor{UserID: "usr_bob", Username: "bob", DisplayName: "Bob"}

	// 1. Group dice roll succeeds (1..6)
	diceMsg, err := svc.SendRich(alice, SendInput{ChannelID: "group:all", MediaKind: "dice"})
	if err != nil || diceMsg.MediaKind != "dice" || diceMsg.DiceValue < 1 || diceMsg.DiceValue > 6 {
		t.Fatalf("expected group dice roll in [1,6], got %+v err=%v", diceMsg, err)
	}

	// 2. 1v1 private DM dice roll MUST be rejected with ErrDiceDirectForbidden!
	dmID, _ := DirectChannelID(alice.UserID, bob.UserID)
	if _, err := svc.SendRich(alice, SendInput{ChannelID: dmID, MediaKind: "dice"}); !errors.Is(err, ErrDiceDirectForbidden) {
		t.Fatalf("expected ErrDiceDirectForbidden in 1v1 DM, got %v", err)
	}

	// 3. Plain-text spoofing / pasting "🎲 掷骰子：6 点" MUST be rejected with ErrDiceSpoofForbidden!
	for _, fake := range []string{"🎲 掷骰子：6 点", "🎲掷骰子：6点", "看我手气 🎲 掷骰子：6 点"} {
		if _, err := svc.SendRich(alice, SendInput{ChannelID: "group:all", Text: fake}); !errors.Is(err, ErrDiceSpoofForbidden) {
			t.Fatalf("expected ErrDiceSpoofForbidden for spoofed text %q, got %v", fake, err)
		}
	}
}

func TestM8StickersMagicValidationDeduplicationPaginationAndWechatImport(t *testing.T) {
	svc, err := NewServiceWithConfig(Config{DataDir: t.TempDir(), Mode: "local"})
	if err != nil {
		t.Fatalf("NewServiceWithConfig: %v", err)
	}
	actor := Actor{UserID: "usr_creator", Username: "creator", DisplayName: "花花成员"}

	// 1. Reject fake/corrupted images & disguised HTML/SVG
	badPayloads := []struct {
		name string
		data []byte
	}{
		{"evil.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"></svg>`)},
		{"spoof.gif", []byte("GIF89a_corrupted_not_real_gif_dimensions")},
		{"spoof.png", []byte("\x89PNG\r\n\x1a\ncorrupted")},
		{"zero_dim.bmp", makeValidBMPHeader(0, 100)},
	}
	for _, bp := range badPayloads {
		if _, _, err := svc.UploadSticker(actor, bp.name, bytes.NewReader(bp.data)); !errors.Is(err, ErrStickerInvalid) {
			t.Fatalf("expected ErrStickerInvalid for %s, got %v", bp.name, err)
		}
	}

	// 2. Upload valid GIF, PNG, BMP + verify SHA-256 deduplication
	gifData := makeValidGIFBytes(64, 64)
	stk1, existed, err := svc.UploadSticker(actor, "开心猫猫.gif", bytes.NewReader(gifData))
	if err != nil || existed || !stk1.IsAnimated || stk1.Width != 64 || stk1.Height != 64 {
		t.Fatalf("UploadSticker GIF failed: stk=%+v existed=%v err=%v", stk1, existed, err)
	}
	stk1Dup, existedDup, err := svc.UploadSticker(actor, "重复上传.gif", bytes.NewReader(gifData))
	if err != nil || !existedDup || stk1Dup.FileID != stk1.FileID {
		t.Fatalf("expected SHA-256 deduplication on identical GIF, got dup=%+v existed=%v err=%v", stk1Dup, existedDup, err)
	}

	pngData := makeValidPNGBytes(48, 36)
	stk2, _, err := svc.UploadSticker(actor, "收到印章.png", bytes.NewReader(pngData))
	if err != nil || stk2.Width != 48 || stk2.Height != 36 {
		t.Fatalf("UploadSticker PNG failed: %+v err=%v", stk2, err)
	}

	bmpData := makeValidBMPHeader(32, 32)
	if _, _, err := svc.UploadSticker(actor, "像素贴纸.bmp", bytes.NewReader(bmpData)); err != nil {
		t.Fatalf("UploadSticker BMP failed: %v", err)
	}

	// 3. Pagination: 30 items on page 1, remaining items on page 2!
	page1 := svc.ListStickers(actor, 0, 30)
	if len(page1.Items) != 30 || !page1.HasMore || page1.NextOffset != 30 || page1.Total < 38 {
		t.Fatalf("expected page1 of 30 items with hasMore=true, got len=%d total=%d hasMore=%v", len(page1.Items), page1.Total, page1.HasMore)
	}
	if page1.Items[0].IsBuiltin {
		t.Fatalf("expected user-uploaded custom stickers to appear first before builtin pack")
	}
	page2 := svc.ListStickers(actor, page1.NextOffset, 30)
	if len(page2.Items) == 0 || page2.HasMore {
		t.Fatalf("expected page2 to contain remaining stickers with hasMore=false, got len=%d hasMore=%v", len(page2.Items), page2.HasMore)
	}

	// 4. Send custom sticker message in chat without consuming text draft
	sentSticker, err := svc.SendRich(actor, SendInput{
		ChannelID: "group:all",
		MediaKind: "sticker",
		MediaURL:  stk1.URL,
		MediaName: stk1.Name,
	})
	if err != nil || sentSticker.MediaURL != stk1.URL {
		t.Fatalf("SendRich custom sticker URL failed: %+v err=%v", sentSticker, err)
	}

	// 5. WeChat CustomEmotion directory import
	wxDir := filepath.Join(t.TempDir(), "CustomEmotion")
	_ = os.MkdirAll(wxDir, 0o755)
	_ = os.WriteFile(filepath.Join(wxDir, "wx_emo_01"), makeValidPNGBytes(40, 40), 0o600) // even extensionless WeChat cache file!
	_ = os.WriteFile(filepath.Join(wxDir, "encrypted.dat"), []byte("not_an_image_cache"), 0o600)

	wxRes, err := svc.ImportWechatStickers(actor, wxDir)
	if err != nil || wxRes.Imported != 1 || wxRes.Skipped != 1 {
		t.Fatalf("unexpected WeChat import result: %+v err=%v", wxRes, err)
	}
}
