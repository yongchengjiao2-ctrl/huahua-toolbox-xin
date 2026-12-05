package auth

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

var reFriendCode = regexp.MustCompile(`^HH-[A-Z0-9]{6}$`)

func TestFriendCodeAutoBackfillAndPersistence(t *testing.T) {
	dir := t.TempDir()
	// Simulate a legacy auth_users_v6.json without friendCode / avatarUrl / signature / phone fields.
	legacy := map[string]any{
		"users": map[string]any{
			"usr_legacy_01": map[string]any{
				"id":           "usr_legacy_01",
				"username":     "legacy_alice",
				"displayName":  "老用户爱丽丝",
				"role":         "member",
				"status":       "active",
				"tokenVersion": 1,
				"createdAt":    time.Now().Add(-24 * time.Hour),
				"updatedAt":    time.Now().Add(-24 * time.Hour),
			},
		},
	}
	raw, _ := json.MarshalIndent(legacy, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "auth_users_v6.json"), raw, 0o600); err != nil {
		t.Fatalf("write legacy store: %v", err)
	}

	svc1, err := NewService(dir, "server")
	if err != nil {
		t.Fatalf("NewService load legacy: %v", err)
	}
	u1, ok := svc1.FindUser("usr_legacy_01")
	if !ok || !reFriendCode.MatchString(u1.FriendCode) {
		t.Fatalf("expected backfilled HH-XXXXXX friendCode, got ok=%v user=%+v", ok, u1)
	}

	// Reload from disk and verify persisted friendCode remains identical!
	svc2, err := NewService(dir, "server")
	if err != nil {
		t.Fatalf("NewService reload: %v", err)
	}
	u2, ok := svc2.FindUser("usr_legacy_01")
	if !ok || u2.FriendCode != u1.FriendCode {
		t.Fatalf("expected persisted friendCode %q after reload, got %+v", u1.FriendCode, u2)
	}

	// Newly registered user also gets a distinct HH-XXXXXX friendCode
	regUser, _, err := svc2.Register("fresh_bob", "Pass#123456", "新用户鲍勃")
	if err != nil {
		t.Fatalf("Register fresh_bob: %v", err)
	}
	if !reFriendCode.MatchString(regUser.FriendCode) || regUser.FriendCode == u1.FriendCode {
		t.Fatalf("expected unique HH-XXXXXX friendCode for fresh_bob, got %q", regUser.FriendCode)
	}
}

func TestProfileUpdateAvatarSecurityAndResolvePath(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewService(dir, "server")
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	u1, _, err := svc.Register("creator_a", "Strong#123", "创作者A")
	if err != nil {
		t.Fatalf("Register creator_a: %v", err)
	}
	u2, _, err := svc.Register("creator_b", "Strong#456", "创作者B")
	if err != nil {
		t.Fatalf("Register creator_b: %v", err)
	}

	// 1. Update profile fields (displayName, preset avatar, signature, phone)
	updated, err := svc.UpdateProfile(u1.ID, "阿花剪辑师", "preset:cat_orange", "专注漫剧分镜与配音", "+86 138-0013-8888")
	if err != nil {
		t.Fatalf("UpdateProfile valid: %v", err)
	}
	if updated.DisplayName != "阿花剪辑师" || updated.AvatarURL != "preset:cat_orange" ||
		updated.Signature != "专注漫剧分镜与配音" || updated.Phone != "13800138888" {
		t.Fatalf("unexpected updated profile: %+v", updated)
	}

	// 2. Duplicate phone binding on another account MUST be rejected
	if _, err := svc.UpdateProfile(u2.ID, "B", "", "", "13800138888"); !errors.Is(err, ErrPhoneAlreadyUsed) {
		t.Fatalf("expected ErrPhoneAlreadyUsed for duplicate phone, got %v", err)
	}
	// Unsafe avatar URL scheme MUST be rejected
	if _, err := svc.UpdateProfile(u1.ID, "", "javascript:alert(1)", "", ""); !errors.Is(err, ErrAvatarInvalid) {
		t.Fatalf("expected ErrAvatarInvalid for javascript: URL, got %v", err)
	}

	// 3. Avatar upload security: block traversal, disallowed extensions, spoofed magic bytes, and >2MB
	validPNG := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 'I', 'H', 'D', 'R'}
	badUploads := []struct {
		name string
		data []byte
		want error
	}{
		{"../escape.png", validPNG, ErrAvatarInvalid},
		{"..\\escape.png", validPNG, ErrAvatarInvalid},
		{"sub/dir.png", validPNG, ErrAvatarInvalid},
		{"xss.svg", []byte(`<svg onload="alert(1)"></svg>`), ErrAvatarInvalid},
		{"shell.html", []byte(`<html><script>alert(1)</script></html>`), ErrAvatarInvalid},
		{"virus.exe", []byte("MZ\x90\x00\x03\x00"), ErrAvatarInvalid},
		{"fake_png.png", []byte("<html>not a png</html>"), ErrAvatarInvalid},
		{"huge.png", append(validPNG, bytes.Repeat([]byte{0x41}, MaxAvatarBytes)...), ErrAvatarTooLarge},
	}
	for _, tc := range badUploads {
		if _, err := svc.SaveAvatar(u1.ID, tc.name, tc.data); !errors.Is(err, tc.want) {
			t.Fatalf("SaveAvatar(%q): expected %v, got %v", tc.name, tc.want, err)
		}
	}

	// 4. Valid PNG / JPEG / WebP / GIF upload succeeds & persists under <dataDir>/avatars/
	avatarURL, err := svc.SaveAvatar(u1.ID, "my_head.png", validPNG)
	if err != nil {
		t.Fatalf("SaveAvatar valid PNG: %v", err)
	}
	if !strings.HasPrefix(avatarURL, "/api/v1/auth/avatar/avt_") || !strings.HasSuffix(avatarURL, ".png") {
		t.Fatalf("unexpected avatarURL: %q", avatarURL)
	}
	fname := strings.TrimPrefix(avatarURL, "/api/v1/auth/avatar/")
	resolvedPath, err := svc.ResolveAvatarPath(fname)
	if err != nil {
		t.Fatalf("ResolveAvatarPath(%q): %v", fname, err)
	}
	gotBytes, err := os.ReadFile(resolvedPath)
	if err != nil || !bytes.Equal(gotBytes, validPNG) {
		t.Fatalf("saved avatar file mismatch: err=%v len=%d", err, len(gotBytes))
	}

	// 5. ResolveAvatarPath strictly blocks traversal and illegal filenames
	for _, bad := range []string{"../auth_users_v6.json", "..\\auth_users_v6.json", "a/b.png", "bad.svg", ""} {
		if _, err := svc.ResolveAvatarPath(bad); !errors.Is(err, ErrAvatarInvalid) {
			t.Fatalf("ResolveAvatarPath(%q) expected ErrAvatarInvalid, got %v", bad, err)
		}
	}
	if _, err := svc.ResolveAvatarPath("avt_nonexistent_123.png"); !errors.Is(err, ErrAvatarNotFound) {
		t.Fatalf("ResolveAvatarPath nonexistent expected ErrAvatarNotFound, got %v", err)
	}

	// Also verify JPEG / GIF / WebP magic validation passes
	for _, okCase := range []struct {
		name string
		data []byte
	}{
		{"a.jpg", []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10}},
		{"b.gif", []byte("GIF89a\x01\x00\x01\x00")},
		{"c.webp", []byte("RIFF\x18\x00\x00\x00WEBPVP8 ")},
	} {
		if _, err := svc.SaveAvatar(u2.ID, okCase.name, okCase.data); err != nil {
			t.Fatalf("SaveAvatar(%s) failed: %v", okCase.name, err)
		}
	}
}

func TestEnsurePersonalUserByPhoneAndSearchMasking(t *testing.T) {
	svc, err := NewService(t.TempDir(), "server")
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	// 1. EnsurePersonalUserByPhone creates a new member account + valid JWT + FriendCode
	uPhone, tok1, err := svc.EnsurePersonalUserByPhone("+86 138-0013-8888", "小林导演", "xiaolin_dir")
	if err != nil {
		t.Fatalf("EnsurePersonalUserByPhone create: %v", err)
	}
	if uPhone.Role != RoleMember || uPhone.Phone != "13800138888" || !reFriendCode.MatchString(uPhone.FriendCode) {
		t.Fatalf("unexpected phone user: %+v", uPhone)
	}
	if _, authU, err := svc.AuthenticateToken(tok1); err != nil || authU.ID != uPhone.ID {
		t.Fatalf("AuthenticateToken failed for phone user JWT: err=%v user=%+v", err, authU)
	}

	// 2. Second call with same phone reuses the exact same account ID & FriendCode
	uPhoneAgain, tok2, err := svc.EnsurePersonalUserByPhone("13800138888", "", "")
	if err != nil {
		t.Fatalf("EnsurePersonalUserByPhone reuse: %v", err)
	}
	if uPhoneAgain.ID != uPhone.ID || uPhoneAgain.FriendCode != uPhone.FriendCode || tok2 == "" {
		t.Fatalf("expected idempotent phone account reuse, got %+v vs %+v", uPhoneAgain, uPhone)
	}

	// 3. Search by username, displayName, friendCode, and phone -> ALWAYS mask phone as 138****8888!
	searcher, _, err := svc.Register("searcher_one", "Pass#123456", "搜索者")
	if err != nil {
		t.Fatalf("Register searcher: %v", err)
	}

	queries := []string{"xiaolin_dir", "小林导演", uPhone.FriendCode, strings.ToLower(uPhone.FriendCode), "13800138888"}
	for _, q := range queries {
		cards := svc.SearchPublicUsers(q, searcher.ID, 10)
		if len(cards) != 1 || cards[0].ID != uPhone.ID {
			t.Fatalf("SearchPublicUsers(%q) expected 1 match (%s), got %+v", q, uPhone.ID, cards)
		}
		if cards[0].PhoneMasked != "138****8888" {
			t.Fatalf("SearchPublicUsers(%q) phone must be masked as 138****8888, got %q", q, cards[0].PhoneMasked)
		}
		// Double-check serialized JSON NEVER leaks plaintext phone!
		rawCard, _ := json.Marshal(cards[0])
		if strings.Contains(string(rawCard), "13800138888") {
			t.Fatalf("SECURITY BREACH: PublicUserCard leaked raw phone in JSON: %s", string(rawCard))
		}
	}

	// Exclude self
	if selfHits := svc.SearchPublicUsers("xiaolin_dir", uPhone.ID, 10); len(selfHits) != 0 {
		t.Fatalf("expected self to be excluded from SearchPublicUsers, got %+v", selfHits)
	}

	// GetPublicUser & ListPublicUsers
	card, ok := svc.GetPublicUser(uPhone.ID)
	if !ok || card.PhoneMasked != "138****8888" || card.FriendCode != uPhone.FriendCode {
		t.Fatalf("GetPublicUser mismatch: ok=%v card=%+v", ok, card)
	}
	allCards := svc.ListPublicUsers()
	if len(allCards) != 2 {
		t.Fatalf("ListPublicUsers expected 2 users, got %d", len(allCards))
	}
}
