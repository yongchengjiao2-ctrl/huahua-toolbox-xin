package usportal

import (
	"bytes"
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/payment"
)

const (
	resetSend = "/api/v1/portal/password/send"
	resetDo   = "/api/v1/portal/password/reset"
	oldPass   = "OldPass#123"
	newPass   = "NewPass#456"
)

// resetCode 触发一次重置邮件，返回寄出的验证码；没有寄出时为空。
func (h *testHarness) resetCode(email string) string {
	h.t.Helper()
	var mu sync.Mutex
	code := ""
	h.portalSvc.mail.config = payment.Config{"password": "test"}
	h.portalSvc.mail.deliver = func(_ payment.Config, purpose, to, c string) error {
		mu.Lock()
		defer mu.Unlock()
		if purpose != mailReset || to != email {
			h.t.Errorf("wrong mail %s to %s", purpose, to)
		}
		code = c
		return nil
	}
	rec, _ := h.doJSON("POST", resetSend, map[string]string{"email": email}, "")
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"cooldownSec":60,"ok":true}` {
		h.t.Fatal("reset send", rec.Code, rec.Body.String())
	}
	h.portalSvc.mail.sending.Wait()
	mu.Lock()
	defer mu.Unlock()
	return code
}

func (h *testHarness) member(name string) (id, email, token string) {
	h.t.Helper()
	email = name + "@example.org"
	rec, out := h.doJSON("POST", "/api/v1/portal/auth/register", map[string]string{"username": name, "password": oldPass, "email": email, "emailCode": h.emailCode(email)}, "")
	if rec.Code != 200 {
		h.t.Fatal(rec.Body.String())
	}
	return out["user"].(map[string]any)["id"].(string), email, out["token"].(string)
}

func (h *testHarness) reset(email, code, password string) int {
	rec, out := h.doJSON("POST", resetDo, map[string]string{"email": email, "emailCode": code, "password": password}, "")
	if rec.Code == 200 && (len(out) != 1 || out["ok"] != true) {
		h.t.Error("reset must not return a session", out)
	}
	if rec.Code >= 400 && (out["ok"] != false || out["error"] == "") {
		h.t.Error("bad error shape", rec.Body.String())
	}
	return rec.Code
}

func (h *testHarness) login(account, password string) int {
	rec, _ := h.doJSON("POST", "/api/v1/portal/auth/login", map[string]string{"account": account, "password": password}, "")
	return rec.Code
}

func wrongCode(code string) string {
	if code[0] == '9' {
		return "0" + code[1:]
	}
	return "9" + code[1:]
}

func TestPasswordResetReplacesBothPasswordsAndSessions(t *testing.T) {
	h := newTestHarness(t, nil)
	id, email, token := h.member("resetuser")
	for range 5 {
		_, _, _ = h.authSvc.Login("resetuser", "bad-password")
	}
	if h.login(email, oldPass) == 200 {
		t.Fatal("failure lock expected before reset")
	}
	var logs bytes.Buffer
	log.SetOutput(&logs)
	defer log.SetOutput(os.Stderr)
	code := h.resetCode("resetuser@example.org")
	if got := h.reset("  ResetUser@Example.org ", code, newPass); got != 200 {
		t.Fatal(got)
	}
	if strings.Contains(logs.String(), code) || strings.Contains(logs.String(), newPass) {
		t.Fatal("secret logged")
	}
	for _, account := range []string{email, "resetuser"} {
		if h.login(account, newPass) != 200 || h.login(account, oldPass) != 401 {
			t.Fatal("portal login", account)
		}
	}
	if _, _, err := h.authSvc.Login("resetuser", newPass); err != nil {
		t.Fatal(err)
	}
	if _, _, err := h.authSvc.Login("resetuser", oldPass); err == nil {
		t.Fatal("old core password still works")
	}
	if _, _, err := h.authSvc.AuthenticateToken(token); err == nil {
		t.Fatal("old session still works")
	}
	u, _, _ := h.portalSvc.store.GetUserByID(context.Background(), id)
	if !verifyPasswordPBKDF2(newPass, u.PasswordSalt, u.PasswordHash, u.PasswordIterations) {
		t.Fatal("portal copy not updated")
	}
	if h.reset(email, code, "Another#789") != 400 {
		t.Fatal("code reused")
	}
	// 重启后仍然是新密码。
	reopened, err := NewLocalTransactionalStore(h.dir, DBDriverLocalStore, "", false, "", time.Now)
	if err != nil {
		t.Fatal(err)
	}
	u, _, _ = reopened.GetUserByID(context.Background(), id)
	if !verifyPasswordPBKDF2(newPass, u.PasswordSalt, u.PasswordHash, u.PasswordIterations) {
		t.Fatal("not persisted")
	}
}

func TestPasswordResetCodesAreIsolated(t *testing.T) {
	h := newTestHarness(t, nil)
	_, email, _ := h.member("isolated")
	h.advance(2 * time.Minute)
	verify := h.emailCode(email)
	reset := h.resetCode(email) // 同一分钟内：两种用途的冷却互不影响
	if reset == "" {
		t.Fatal("no reset mail")
	}
	if verify != reset && h.reset(email, verify, newPass) != 400 {
		t.Fatal("register code reset the password")
	}
	rec, _ := h.doJSON("POST", "/api/v1/portal/auth/register", map[string]string{"username": "second", "password": oldPass, "email": email, "emailCode": wrongCode(verify)}, "")
	if rec.Code != 400 {
		t.Fatal(rec.Code)
	}
	if verify != reset && h.portalSvc.consumeEmail(mailVerify, email, reset) {
		t.Fatal("reset code accepted for registration")
	}
	if !h.portalSvc.consumeEmail(mailVerify, email, verify) || h.reset(email, reset, newPass) != 200 {
		t.Fatal("one purpose cancelled the other")
	}
	// 刷重置邮件到上限，注册照常可用。
	h.advance(2 * time.Hour)
	for range 6 {
		h.resetCode("fresh@example.org")
		h.advance(time.Minute)
	}
	if rec, _ := h.doJSON("POST", resetSend, map[string]string{"email": "fresh@example.org"}, ""); rec.Code != 429 {
		t.Fatal("hourly limit", rec.Code)
	}
	if h.emailCode("fresh@example.org") == "" {
		t.Fatal("registration blocked by reset spam")
	}
}

func TestPasswordResetCodeLimits(t *testing.T) {
	h := newTestHarness(t, nil)
	_, email, _ := h.member("limited")
	code := h.resetCode(email)
	// 不合格的密码不消耗验证码，也不占用次数。
	for _, bad := range []string{"", "12345", strings.Repeat("a", 129)} {
		if h.reset(email, code, bad) != 400 {
			t.Fatal("weak password accepted")
		}
	}
	for range 4 {
		if h.reset(email, wrongCode(code), newPass) != 400 {
			t.Fatal("wrong code")
		}
	}
	if h.reset(email, code, newPass) != 200 {
		t.Fatal("fifth attempt should still work")
	}
	h.advance(2 * time.Minute)
	code = h.resetCode(email)
	for range 5 {
		h.reset(email, wrongCode(code), oldPass)
	}
	if h.reset(email, code, oldPass) != 400 {
		t.Fatal("sixth attempt accepted")
	}
	h.advance(2 * time.Minute)
	code = h.resetCode(email)
	h.advance(5 * time.Minute)
	if h.reset(email, code, oldPass) != 400 || h.login(email, newPass) != 200 {
		t.Fatal("expired code accepted")
	}
	h.advance(2 * time.Minute)
	code = h.resetCode(email)
	var wg sync.WaitGroup
	results := make(chan int, 8)
	for range 8 {
		wg.Add(1)
		go func() { defer wg.Done(); results <- h.reset(email, code, oldPass) }()
	}
	wg.Wait()
	close(results)
	ok := 0
	for c := range results {
		if c == 200 {
			ok++
		}
	}
	if ok != 1 {
		t.Fatal("concurrent uses accepted:", ok)
	}
}

func TestPasswordResetDoesNotRevealAccounts(t *testing.T) {
	h := newTestHarness(t, nil)
	if rec, _ := h.doJSON("POST", resetSend, map[string]string{"email": "a@example.org"}, ""); rec.Code != 503 {
		t.Fatal(rec.Code)
	}
	if _, out := h.doJSON("GET", "/api/v1/portal/site-info", nil, ""); out["passwordResetEnabled"] != false {
		t.Fatal("must be off without SMTP")
	}
	ctx := context.Background()
	disabledID, disabled, _ := h.member("disabled")
	revokedPortalID, revokedPortal, _ := h.member("portaloff")
	_, unverified, _ := h.member("unverified")
	_, active, _ := h.member("active")
	if _, err := h.authSvc.RevokeUser(disabledID, "", "disable"); err != nil {
		t.Fatal(err)
	}
	edit := func(id string, fn func(*PortalUser)) {
		u, _, _ := h.portalSvc.store.GetUserByID(ctx, id)
		fn(u)
		if err := h.portalSvc.store.UpdateUser(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	edit(revokedPortalID, func(u *PortalUser) { u.Status = "revoked" })
	u, _, _ := h.portalSvc.store.GetUserByEmail(ctx, unverified)
	edit(u.ID, func(u *PortalUser) { u.EmailVerified = false })
	// 站长绑定了邮箱也不能自助重置。
	root, _ := h.authSvc.FindUser("rootadmin")
	admin := "rootadmin@example.org"
	if err := h.portalSvc.store.CreateUser(ctx, &PortalUser{ID: root.ID, Username: root.Username, Email: admin, EmailVerified: true, Role: "member", Status: "active"}); err != nil {
		t.Fatal(err)
	}
	h.advance(2 * time.Minute)
	if _, out := h.doJSON("GET", "/api/v1/portal/site-info", nil, ""); out["passwordResetEnabled"] != true {
		t.Fatal("should be on")
	}
	want := `{"error":"验证码错误或已过期，请重新获取","ok":false}`
	for _, email := range []string{"nobody@example.org", disabled, revokedPortal, unverified, admin} {
		if h.resetCode(email) != "" {
			t.Fatal("mail sent to", email)
		}
		rec, _ := h.doJSON("POST", resetDo, map[string]string{"email": email, "emailCode": "123456", "password": newPass}, "")
		if rec.Code != 400 || strings.TrimSpace(rec.Body.String()) != want {
			t.Fatal(email, rec.Body.String())
		}
		if rec, _ := h.doJSON("POST", resetSend, map[string]string{"email": email}, ""); rec.Code != 429 {
			t.Fatal("cooldown differs for", email)
		}
	}
	// 发信慢或失败时，响应仍然立刻返回同样的内容。
	hold := make(chan struct{})
	h.portalSvc.mail.deliver = func(payment.Config, string, string, string) error { <-hold; return errors.New("smtp down") }
	rec, _ := h.doJSON("POST", resetSend, map[string]string{"email": active}, "")
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"cooldownSec":60,"ok":true}` {
		t.Fatal(rec.Body.String())
	}
	var logs bytes.Buffer
	log.SetOutput(&logs)
	close(hold)
	h.portalSvc.mail.sending.Wait()
	log.SetOutput(os.Stderr)
	if !strings.Contains(logs.String(), "smtp down") {
		t.Fatal("operator log missing")
	}
	if h.reset("not-an-email", "1", newPass) != 400 {
		t.Fatal("format")
	}
	// 拿到验证码之后才被停用，也不能重置。
	h.advance(2 * time.Minute)
	code := h.resetCode(active)
	a, _ := h.authSvc.FindUser("active")
	if _, err := h.authSvc.RevokeUser(a.ID, "", "revoke"); err != nil {
		t.Fatal(err)
	}
	if h.reset(active, code, newPass) != 400 {
		t.Fatal("revoked account recovered")
	}
	_, _ = h.authSvc.RevokeUser(a.ID, "", "restore")
	if h.login(active, oldPass) != 200 {
		t.Fatal("password changed while revoked")
	}
}

func TestPasswordResetSingleSidedAccounts(t *testing.T) {
	h := newTestHarness(t, nil)
	ctx := context.Background()
	salt, hash, _ := hashPasswordPBKDF2(oldPass, pbkdf2Iterations)
	mk := func(id, name, status string) string {
		email := name + "@example.org"
		if err := h.portalSvc.store.CreateUser(ctx, &PortalUser{ID: id, Username: name, DisplayName: name, Email: email, EmailVerified: true, PasswordHash: hash, PasswordSalt: salt, PasswordIterations: pbkdf2Iterations, Role: "member", Status: status}); err != nil {
			t.Fatal(err)
		}
		return email
	}
	// 只有官网记录
	email := mk("usr_portal_only", "portalonly", "active")
	if h.reset(email, h.resetCode(email), newPass) != 200 || h.login(email, newPass) != 200 || h.login(email, oldPass) != 401 {
		t.Fatal("portal-only")
	}
	if u, _, err := h.authSvc.Login("portalonly", newPass); err != nil || u.ID != "usr_portal_only" || u.Role != "member" {
		t.Fatal("client login after portal-only reset", err)
	}
	// 官网记录停用、又没有核心账号：站长重置不能顺带把它启用。
	mk("usr_portal_off", "portaloff", "disabled")
	if _, err := h.portalSvc.AdminResetPassword(ctx, "root", "usr_portal_off", newPass); err == nil {
		t.Fatal("disabled account revived")
	}
	if _, ok := h.authSvc.FindUser("usr_portal_off"); ok {
		t.Fatal("core account created")
	}
	// 核心账号没有密码（Google / 外部同步）
	email = mk("usr_synced", "synced", "active")
	if _, _, err := h.authSvc.SyncExternalUserAndIssueToken("usr_synced", "synced", "synced", "member"); err != nil {
		t.Fatal(err)
	}
	if h.login(email, oldPass) != 200 {
		t.Fatal("setup")
	}
	if h.reset(email, h.resetCode(email), newPass) != 200 || h.login(email, oldPass) != 401 || h.login(email, newPass) != 200 {
		t.Fatal("passwordless core account")
	}
	// 只有核心账号，站长重置
	core, tok, err := h.authSvc.Register("coreonly", oldPass, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.portalSvc.AdminResetPassword(ctx, "root", core.ID, newPass); err != nil {
		t.Fatal(err)
	}
	if _, _, err := h.authSvc.AuthenticateToken(tok); err == nil {
		t.Fatal("session")
	}
	// 没绑邮箱的账号密码正确时回 403「请先补绑邮箱」，密码错误才是 401。
	if h.login("coreonly", oldPass) != 401 || h.login("coreonly", newPass) != 403 {
		t.Fatal("core-only")
	}
	// 同名但不是同一个账号：两边都不动。
	email = mk("usr_other", "samename", "active")
	victim, _, _ := h.authSvc.Register("samename", oldPass, "")
	if h.resetCode(email) != "" {
		t.Fatal("mail for mismatched account")
	}
	for _, id := range []string{"usr_other", victim.ID} {
		if _, err := h.portalSvc.AdminResetPassword(ctx, "root", id, newPass); err == nil {
			t.Fatal("mismatched account changed")
		}
	}
	if _, _, err := h.authSvc.Login("samename", oldPass); err != nil {
		t.Fatal("victim changed")
	}
}

func TestPasswordResetRollsBack(t *testing.T) {
	h := newTestHarness(t, nil)
	id, email, token := h.member("rollback")
	block := func(name string) func() {
		p := filepath.Join(h.dir, name+".tmp")
		if err := os.Mkdir(p, 0o755); err != nil {
			t.Fatal(err)
		}
		return func() { _ = os.Remove(p) }
	}
	coreFile := "auth_users_v6.json"
	portalFile := filepath.Base(h.portalSvc.store.(*LocalTransactionalStore).storageFile)
	for _, name := range []string{coreFile, portalFile} {
		h.advance(2 * time.Minute)
		code := h.resetCode(email)
		unblock := block(name)
		if got := h.reset(email, code, newPass); got != 500 {
			t.Fatal(name, got)
		}
		if _, err := h.portalSvc.AdminResetPassword(context.Background(), "root", id, newPass); err == nil {
			t.Fatal("admin reset reported success")
		}
		unblock()
		u, _, _ := h.portalSvc.store.GetUserByID(context.Background(), id)
		if !verifyPasswordPBKDF2(oldPass, u.PasswordSalt, u.PasswordHash, u.PasswordIterations) {
			t.Fatal(name, "portal copy changed")
		}
		if _, _, err := h.authSvc.AuthenticateToken(token); err != nil {
			t.Fatal(name, "session revoked although nothing changed", err)
		}
		if h.login(email, oldPass) != 200 || h.login(email, newPass) != 401 {
			t.Fatal(name, "half changed")
		}
	}
	// 补建核心账号时写入失败，也不能留下半个账号。
	salt, hash, _ := hashPasswordPBKDF2(oldPass, pbkdf2Iterations)
	_ = h.portalSvc.store.CreateUser(context.Background(), &PortalUser{ID: "usr_half", Username: "half", PasswordHash: hash, PasswordSalt: salt, PasswordIterations: pbkdf2Iterations, Role: "member", Status: "active"})
	unblock := block(coreFile)
	if _, err := h.portalSvc.AdminResetPassword(context.Background(), "root", "usr_half", newPass); err == nil {
		t.Fatal("reported success")
	}
	unblock()
	if _, ok := h.authSvc.FindUser("usr_half"); ok || h.login("half", oldPass) != 403 {
		t.Fatal("half account")
	}
}

// 用户自己改密码只写核心那份；官网登录以核心为准，旧密码不能再用。
func TestSelfServiceChangeInvalidatesPortalPassword(t *testing.T) {
	h := newTestHarness(t, nil)
	id, email, _ := h.member("selfchange")
	if _, _, err := h.authSvc.ChangePassword(id, oldPass, newPass); err != nil {
		t.Fatal(err)
	}
	if h.login(email, oldPass) != 401 || h.login(email, newPass) != 200 {
		t.Fatal("old portal password still works")
	}
}

func TestResetMailWording(t *testing.T) {
	reset, verify := emailMessage(mailReset, "a@x.cn", "b@x.cn", "123456"), emailMessage(mailVerify, "a@x.cn", "b@x.cn", "123456")
	if !strings.Contains(reset, "重置") || !strings.Contains(reset, "123456") || strings.Contains(verify, "重置") {
		t.Fatal(reset, verify)
	}
	if verify != "From: Huahua Toolbox <a@x.cn>\r\nTo: <b@x.cn>\r\nSubject: =?UTF-8?B?6Iqx6Iqx5bel5YW3566x?= | Email verification\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n花花工具箱邮箱验证码：123456\r\n有效期 5 分钟，请勿转发。如非本人操作，请忽略本邮件。\r\n" {
		t.Fatal("registration mail changed")
	}
}

// SQL 版的 UpdateUser 不写密码列，重置必须走专用写入。
func TestSQLStoreSetsPassword(t *testing.T) {
	ctx := context.Background()
	st, err := NewSQLStoreAdapter("sqlite", "sqlite", filepath.Join(t.TempDir(), "portal.db"), time.Now)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.db.Exec(`CREATE TABLE users (id TEXT PRIMARY KEY, username TEXT, password_hash TEXT, password_salt TEXT, password_iterations INTEGER, updated_at TIMESTAMP);
INSERT INTO users(id,username,password_hash) VALUES('a','a','old'),('b','b','old')`); err != nil {
		t.Fatal(err)
	}
	if err := st.SetUserPassword(ctx, "a", "new", "salt", 7, time.Now()); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := st.db.QueryRow(`SELECT group_concat(password_hash||coalesce(password_salt,'')||coalesce(password_iterations,''),',') FROM users`).Scan(&got); err != nil || got != "newsalt7,old" {
		t.Fatal(got, err)
	}
	if st.SetUserPassword(ctx, "missing", "x", "y", 1, time.Now()) == nil {
		t.Fatal("missing user reported as saved")
	}
}
