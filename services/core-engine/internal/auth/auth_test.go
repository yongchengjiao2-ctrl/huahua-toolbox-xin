package auth

import (
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPBKDF2RFC6070VectorAndAuthRevocationLifecycle(t *testing.T) {
	// Verify RFC 6070 PBKDF2-HMAC-SHA256 standard test vector (password="password", salt="salt", c=2, dkLen=32)
	dk := pbkdf2SHA256([]byte("password"), []byte("salt"), 2, 32)
	want := "ae4d0c95af6b46d32d0adff928f06dd02a303f8ef3c251dfd6e2d85a95474c43"
	if got := hex.EncodeToString(dk); got != want {
		t.Fatalf("PBKDF2 vector mismatch: got %s, want %s", got, want)
	}

	dir := t.TempDir()
	svc, err := NewService(dir, "server")
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	// 1. Initialize server admin explicitly via EnsureBootstrapAdmin (public Register can never seize admin!)
	bootAdmin, err := svc.EnsureBootstrapAdmin("StudioBoss", "StrongPass#2026")
	if err != nil {
		t.Fatalf("EnsureBootstrapAdmin failed: %v", err)
	}
	if bootAdmin.Role != RoleAdmin {
		t.Fatalf("expected bootstrap admin role, got %s", bootAdmin.Role)
	}
	adminUser, adminToken, err := svc.Login("StudioBoss", "StrongPass#2026")
	if err != nil || adminUser.Role != RoleAdmin {
		t.Fatalf("Login bootstrap admin failed: err=%v user=%+v", err, adminUser)
	}
	if _, _, err := svc.AuthenticateToken(adminToken); err != nil {
		t.Fatalf("AuthenticateToken admin failed: %v", err)
	}

	// 2. Second registered user gets member role
	memberUser, memberToken, err := svc.Register("editor01", "EditorPass#123", "剪辑师小李")
	if err != nil {
		t.Fatalf("Register second user failed: %v", err)
	}
	if memberUser.Role != RoleMember {
		t.Fatalf("expected second user to get member role, got %s", memberUser.Role)
	}

	// 3. Tampered JWT signature must be rejected
	parts := strings.Split(memberToken, ".")
	tampered := parts[0] + "." + parts[1] + ".invalidsignature123"
	if _, _, err := svc.AuthenticateToken(tampered); err == nil {
		t.Fatalf("expected tampered token to be rejected")
	}

	// 4. Instant revocation increments tokenVersion, fires hook, and invalidates existing token immediately!
	var hookedUser string
	svc.OnRevoke(func(uid string) {
		hookedUser = uid
	})

	revoked, err := svc.RevokeUser(memberUser.ID, "离职交接回收权限", "revoke")
	if err != nil {
		t.Fatalf("RevokeUser failed: %v", err)
	}
	if revoked.Status != StatusRevoked || revoked.TokenVersion != 2 {
		t.Fatalf("unexpected revoked user state: status=%s tokenVersion=%d", revoked.Status, revoked.TokenVersion)
	}
	if hookedUser != memberUser.ID {
		t.Fatalf("expected revoke hook to fire for %s, got %s", memberUser.ID, hookedUser)
	}

	if _, _, err := svc.AuthenticateToken(memberToken); err == nil {
		t.Fatalf("expected old JWT to be rejected immediately after revocation!")
	}
	if _, _, err := svc.Login("editor01", "EditorPass#123"); err == nil {
		t.Fatalf("expected revoked account login to fail")
	}

	// 5. Even if restored later, old JWT still fails because tokenVersion bumped again (3 != 1)!
	restored, err := svc.RevokeUser(memberUser.ID, "", "restore")
	if err != nil || restored.Status != StatusActive {
		t.Fatalf("Restore user failed: %v", err)
	}
	if _, _, err := svc.AuthenticateToken(memberToken); err == nil {
		t.Fatalf("expected pre-revocation JWT to stay invalid even after account restore!")
	}
	_, freshToken, err := svc.Login("editor01", "EditorPass#123")
	if err != nil {
		t.Fatalf("expected restored account to login and get fresh token: %v", err)
	}
	if _, _, err := svc.AuthenticateToken(freshToken); err != nil {
		t.Fatalf("fresh token after restore should succeed: %v", err)
	}
}

func TestEnvBootstrapAdmin(t *testing.T) {
	t.Setenv("HUAHUA_ADMIN_USER", "root_ops")
	t.Setenv("HUAHUA_ADMIN_PASSWORD", "OpsSecret#2026")
	svc, err := NewService(t.TempDir(), "server")
	if err != nil {
		t.Fatalf("NewService with env admin failed: %v", err)
	}
	u, tok, err := svc.Login("root_ops", "OpsSecret#2026")
	if err != nil || u.Role != RoleAdmin || tok == "" {
		t.Fatalf("expected env bootstrap admin login to succeed: user=%+v err=%v", u, err)
	}
	// Subsequent self-registered user should be member, not admin, since bootstrap admin already exists
	u2, _, err := svc.Register("newcomer", "MemberPass#1", "新成员")
	if err != nil || u2.Role != RoleMember {
		t.Fatalf("expected newcomer to get member role when bootstrap admin exists, got role=%s err=%v", u2.Role, err)
	}
}

// A restart with the same environment used to rotate the password and sign the
// administrator out, which hid every published Skill in their editor.
func TestEnvAdminSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HUAHUA_ADMIN_USER", "root_ops")
	t.Setenv("HUAHUA_ADMIN_PASSWORD", "Initial#2026")
	start := func() *Service {
		t.Helper()
		svc, err := NewService(dir, "server")
		if err != nil {
			t.Fatal(err)
		}
		return svc
	}
	svc := start()
	_, token, err := svc.Login("root_ops", "Initial#2026")
	if err != nil {
		t.Fatal(err)
	}
	svc = start()
	if _, _, err := svc.AuthenticateToken(token); err != nil {
		t.Fatalf("restart revoked the login: %v", err)
	}
	// Password changed in the console wins over the environment.
	if _, token, err = svc.SetupAdminAccount("root_ops", "Changed#2026"); err != nil {
		t.Fatal(err)
	}
	svc = start()
	if _, _, err := svc.AuthenticateToken(token); err != nil {
		t.Fatalf("restart revoked the new login: %v", err)
	}
	if _, _, err := svc.Login("root_ops", "Initial#2026"); err == nil {
		t.Fatal("restart restored the old password")
	}
	if _, _, err := svc.Login("root_ops", "Changed#2026"); err != nil {
		t.Fatal(err)
	}
	// Recovery needs the explicit switch and takes effect once.
	t.Setenv("HUAHUA_ADMIN_PASSWORD", "Recovered#2026")
	t.Setenv("HUAHUA_ADMIN_PASSWORD_RESET", "1")
	svc = start()
	if _, _, err := svc.AuthenticateToken(token); err == nil {
		t.Fatal("recovery kept the previous login")
	}
	if _, token, err = svc.Login("root_ops", "Recovered#2026"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := start().AuthenticateToken(token); err != nil {
		t.Fatalf("leaving the switch on signs the admin out again: %v", err)
	}
}

// An account someone else registered is never silently promoted.
func TestEnvAdminDoesNotPromoteMember(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewService(dir, "server")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.Register("root_ops", "Member#2026", ""); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HUAHUA_ADMIN_USER", "root_ops")
	t.Setenv("HUAHUA_ADMIN_PASSWORD", "Initial#2026")
	if svc, err = NewService(dir, "server"); err != nil {
		t.Fatal(err)
	}
	if u, _, err := svc.Login("root_ops", "Member#2026"); err != nil || u.Role != RoleMember {
		t.Fatalf("%+v %v", u, err)
	}
	t.Setenv("HUAHUA_ADMIN_PASSWORD_RESET", "1")
	if svc, err = NewService(dir, "server"); err != nil {
		t.Fatal(err)
	}
	if u, _, err := svc.Login("root_ops", "Initial#2026"); err != nil || u.Role != RoleAdmin {
		t.Fatalf("%+v %v", u, err)
	}
}

func TestP0_09_PublicRegisterNeverSeizesFirstAdmin(t *testing.T) {
	svc, err := NewService(t.TempDir(), "server")
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	// Brand-new server with ZERO admins: public Register MUST NOT grant RoleAdmin!
	u1, _, err := svc.Register("first_public_user", "Pass#123456", "公网抢注者")
	if err != nil {
		t.Fatalf("Register first public user: %v", err)
	}
	if u1.Role != RoleMember {
		t.Fatalf("P0-09 ADMIN HIJACK! First public registrant seized role %q, expected %q", u1.Role, RoleMember)
	}

	// Even if an explicit bootstrap admin is created and later revoked, subsequent public Register STILL gets RoleMember!
	adm, err := svc.EnsureBootstrapAdmin("ops_root", "RootPass#2026")
	if err != nil || adm.Role != RoleAdmin {
		t.Fatalf("EnsureBootstrapAdmin failed: %v", err)
	}
	if _, err := svc.RevokeUser(adm.ID, "maintenance", "disable"); err != nil {
		t.Fatalf("disable admin: %v", err)
	}
	u2, _, err := svc.Register("opportunist", "Pass#654321", "趁虚而入者")
	if err != nil {
		t.Fatalf("Register second public user: %v", err)
	}
	if u2.Role != RoleMember {
		t.Fatalf("P0-09 ADMIN HIJACK AFTER DISABLE! Registrant seized role %q, expected %q", u2.Role, RoleMember)
	}
}

func TestP0_09_PBKDF2RunsOutsideMutex_NoGlobalLockDoS(t *testing.T) {
	svc, err := NewService(t.TempDir(), "server")
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	// Raise rate limit threshold so all 10 concurrent wrong-password logins actually execute 100k-round PBKDF2 simultaneously!
	svc.SetLoginRateLimitConfig(100, 100, time.Minute, time.Second, time.Minute)

	_, validToken, err := svc.Register("online_user", "ValidPass#2026", "在线剪辑师")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}

	// Measure baseline single PBKDF2 verification cost
	tBase := time.Now()
	_, _, _ = svc.Login("online_user", "WrongPass#0")
	singlePBKDF2 := time.Since(tBase)

	// Launch 10 concurrent wrong-password login goroutines hammering PBKDF2
	startBarrier := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-startBarrier
			_, _, _ = svc.Login("online_user", fmt.Sprintf("BadGuess#%d", idx))
		}(i)
	}
	close(startBarrier)

	// Give workers a brief moment to enter PBKDF2 computation, then verify AuthenticateToken is NOT blocked by s.mu!
	time.Sleep(5 * time.Millisecond)
	var maxAuthLatency time.Duration
	for i := 0; i < 15; i++ {
		t0 := time.Now()
		if _, _, aErr := svc.AuthenticateToken(validToken); aErr != nil {
			t.Fatalf("AuthenticateToken failed under concurrent wrong-login flood: %v", aErr)
		}
		if d := time.Since(t0); d > maxAuthLatency {
			maxAuthLatency = d
		}
		time.Sleep(1 * time.Millisecond)
	}
	wg.Wait()

	// If PBKDF2 ran inside s.mu.Lock(), AuthenticateToken (which needs s.mu.RLock()) would block for multiple PBKDF2 rounds!
	// Even on slow CI VMs, running unlocked ensures maxAuthLatency stays vastly below 3x singlePBKDF2 (and < 100ms).
	budget := singlePBKDF2 * 2
	if budget < 25*time.Millisecond {
		budget = 25 * time.Millisecond
	}
	if maxAuthLatency > budget {
		t.Fatalf("P0-09 LOCK CONTENTION! AuthenticateToken stalled for %v during concurrent Login flood (single PBKDF2=%v, budget=%v)",
			maxAuthLatency, singlePBKDF2, budget)
	}
}

func TestP0_09_LoginFailureRateLimit_429_AccountAndIP(t *testing.T) {
	svc, err := NewService(t.TempDir(), "server")
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	svc.SetClock(func() time.Time { return now })
	svc.SetLoginRateLimitConfig(5, 8, 15*time.Minute, 30*time.Second, 15*time.Minute)

	_, _, err = svc.Register("victim_user", "CorrectPass#2026", "正常用户")
	if err != nil {
		t.Fatalf("Register victim: %v", err)
	}
	_, _, err = svc.Register("clean_user", "CleanPass#2026", "干净用户")
	if err != nil {
		t.Fatalf("Register clean_user: %v", err)
	}

	// 1. Per-account brute-force: 5 wrong passwords -> 6th attempt MUST return 429 ErrTooManyLoginAttempts!
	for i := 0; i < 5; i++ {
		_, _, lErr := svc.LoginWithIP("victim_user", "WrongPass#1", fmt.Sprintf("10.0.0.%d", i+1))
		if lErr == nil || errors.Is(lErr, ErrTooManyLoginAttempts) {
			t.Fatalf("attempt #%d expected plain credential error, got %v", i+1, lErr)
		}
	}
	// 6th attempt (even with CORRECT password and fresh IP!) must be blocked with 429!
	_, _, rlErr := svc.LoginWithIP("victim_user", "CorrectPass#2026", "10.0.0.99")
	if !errors.Is(rlErr, ErrTooManyLoginAttempts) || HTTPStatusFromError(rlErr) != http.StatusTooManyRequests {
		t.Fatalf("P0-09 RATE LIMIT FAILURE! Expected 429 ErrTooManyLoginAttempts on 6th attempt, got err=%v status=%d",
			rlErr, HTTPStatusFromError(rlErr))
	}
	var rateDetail *RateLimitError
	if !errors.As(rlErr, &rateDetail) || rateDetail.RetryAfter <= 0 {
		t.Fatalf("expected RateLimitError with positive RetryAfter, got %#v", rlErr)
	}

	// Advance clock past 30s backoff -> legitimate login succeeds and resets account failure counter
	now = now.Add(31 * time.Second)
	uOK, tokOK, err := svc.LoginWithIP("victim_user", "CorrectPass#2026", "10.0.0.99")
	if err != nil || uOK == nil || tokOK == "" {
		t.Fatalf("expected login to recover after backoff elapsed, got err=%v", err)
	}

	// 2. Per-IP credential spraying across 8 distinct usernames -> 9th attempt from SAME IP gets 429!
	attackerIP := "203.0.113.77"
	for i := 0; i < 8; i++ {
		_, _, lErr := svc.LoginWithIP(fmt.Sprintf("spray_target_%d", i), "GuessPass#1", attackerIP)
		if lErr == nil || errors.Is(lErr, ErrTooManyLoginAttempts) {
			t.Fatalf("IP spray #%d expected plain credential error, got %v", i+1, lErr)
		}
	}
	_, _, ipBlockedErr := svc.LoginWithIP("clean_user", "CleanPass#2026", attackerIP)
	if !errors.Is(ipBlockedErr, ErrTooManyLoginAttempts) || HTTPStatusFromError(ipBlockedErr) != http.StatusTooManyRequests {
		t.Fatalf("P0-09 IP RATE LIMIT FAILURE! Expected 429 from attackerIP on 9th attempt, got err=%v status=%d",
			ipBlockedErr, HTTPStatusFromError(ipBlockedErr))
	}

	// Legitimate user from a different IP is NOT affected by attackerIP lockout!
	if _, tokClean, err := svc.LoginWithIP("clean_user", "CleanPass#2026", "198.51.100.12"); err != nil || tokClean == "" {
		t.Fatalf("expected clean_user from clean IP to login normally, got err=%v", err)
	}
}

func TestP0_09_PasswordChangeImmediatelyRevokesHistoricalTokens(t *testing.T) {
	svc, err := NewService(t.TempDir(), "server")
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	var revokedIDs []string
	svc.OnRevoke(func(uid string) {
		revokedIDs = append(revokedIDs, uid)
	})

	u, tokSession1, err := svc.Register("alice_sec", "OldPass#2026", "Alice")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	_, tokSession2, err := svc.Login("alice_sec", "OldPass#2026")
	if err != nil {
		t.Fatalf("Login session 2: %v", err)
	}

	// Wrong old password must be rejected and keep existing sessions untouched
	if _, _, err := svc.ChangePassword(u.ID, "WrongOldPass", "NewPass#2026"); err == nil {
		t.Fatalf("expected ChangePassword with wrong oldPassword to fail")
	}
	if _, _, err := svc.AuthenticateToken(tokSession1); err != nil {
		t.Fatalf("failed ChangePassword must not revoke existing token: %v", err)
	}

	// 1. Valid ChangePassword MUST immediately invalidate BOTH tokSession1 and tokSession2 and issue fresh tokSession3!
	updated, tokSession3, err := svc.ChangePassword(u.ID, "OldPass#2026", "NewPass#2026")
	if err != nil {
		t.Fatalf("ChangePassword failed: %v", err)
	}
	if updated.TokenVersion != 2 {
		t.Fatalf("expected TokenVersion bumped to 2, got %d", updated.TokenVersion)
	}
	if _, _, err := svc.AuthenticateToken(tokSession1); !errors.Is(err, ErrAccountRevoked) {
		t.Fatalf("P0-09 TOKEN LEAK! Old session 1 token still accepted after ChangePassword: err=%v", err)
	}
	if _, _, err := svc.AuthenticateToken(tokSession2); !errors.Is(err, ErrAccountRevoked) {
		t.Fatalf("P0-09 TOKEN LEAK! Old session 2 token still accepted after ChangePassword: err=%v", err)
	}
	if _, _, err := svc.AuthenticateToken(tokSession3); err != nil {
		t.Fatalf("fresh post-password-change token should be valid, got err=%v", err)
	}
	if _, _, err := svc.Login("alice_sec", "OldPass#2026"); err == nil {
		t.Fatalf("old password must no longer work after ChangePassword")
	}
	if _, _, err := svc.Login("alice_sec", "NewPass#2026"); err != nil {
		t.Fatalf("new password login failed: %v", err)
	}

	// 2. Admin password reset MUST immediately revoke tokSession3 and fire revokeHooks!
	if _, err := svc.ResetPasswordByAdmin(u.ID, "AdminReset#2026"); err != nil {
		t.Fatalf("ResetPasswordByAdmin failed: %v", err)
	}
	if _, _, err := svc.AuthenticateToken(tokSession3); !errors.Is(err, ErrAccountRevoked) {
		t.Fatalf("P0-09 TOKEN LEAK! Session 3 token still accepted after ResetPasswordByAdmin: err=%v", err)
	}

	// 3. EnsureBootstrapAdmin password rotation MUST immediately revoke prior admin JWT!
	adm, err := svc.EnsureBootstrapAdmin("root_ops", "AdminPass#1")
	if err != nil {
		t.Fatalf("EnsureBootstrapAdmin 1: %v", err)
	}
	_, oldAdminTok, err := svc.Login("root_ops", "AdminPass#1")
	if err != nil {
		t.Fatalf("Login admin 1: %v", err)
	}
	if _, err := svc.EnsureBootstrapAdmin("root_ops", "AdminPass#2"); err != nil {
		t.Fatalf("EnsureBootstrapAdmin rotate: %v", err)
	}
	if _, _, err := svc.AuthenticateToken(oldAdminTok); !errors.Is(err, ErrAccountRevoked) {
		t.Fatalf("P0-09 ADMIN TOKEN LEAK! Pre-rotation admin token still accepted: err=%v", err)
	}
	if len(revokedIDs) < 3 || revokedIDs[len(revokedIDs)-1] != adm.ID {
		t.Fatalf("expected OnRevoke hooks to fire for password changes (got %v)", revokedIDs)
	}
}

func TestSingleDeviceSession_SecondMachineLoginReplacesFirst(t *testing.T) {
	svc, err := NewService(t.TempDir(), "server")
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	u, _, err := svc.Register("solo_user", "SoloPass#2026", "Solo")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	// 主机 A 登录
	_, tokA, _ := svc.Login("solo_user", "SoloPass#2026")
	tokA, replaced, err := svc.ClaimSingleDeviceSession(u.ID, "HHM-AAAA-0001", tokA)
	if err != nil || replaced {
		t.Fatalf("first machine claim: replaced=%v err=%v", replaced, err)
	}
	// 同一台主机再次登录不影响已有令牌
	_, tokA2, _ := svc.Login("solo_user", "SoloPass#2026")
	if _, replaced, _ = svc.ClaimSingleDeviceSession(u.ID, "HHM-AAAA-0001", tokA2); replaced {
		t.Fatalf("same machine must not replace session")
	}
	if _, _, err := svc.AuthenticateToken(tokA); err != nil {
		t.Fatalf("token A should still be valid: %v", err)
	}
	// 主机 B 登录 -> 主机 A 的令牌失效并返回 ErrSessionReplaced
	_, tokB, _ := svc.Login("solo_user", "SoloPass#2026")
	tokB, replaced, err = svc.ClaimSingleDeviceSession(u.ID, "HHM-BBBB-0002", tokB)
	if err != nil || !replaced {
		t.Fatalf("second machine claim: replaced=%v err=%v", replaced, err)
	}
	if _, _, err := svc.AuthenticateToken(tokA); !errors.Is(err, ErrSessionReplaced) {
		t.Fatalf("token A expected ErrSessionReplaced, got %v", err)
	}
	if _, _, err := svc.AuthenticateToken(tokB); err != nil {
		t.Fatalf("token B should be valid: %v", err)
	}
	// 网页登录（无机器码）不改变在线主机
	_, tokWeb, _ := svc.Login("solo_user", "SoloPass#2026")
	if tok, replaced, _ := svc.ClaimSingleDeviceSession(u.ID, "", tokWeb); replaced || tok != tokWeb {
		t.Fatalf("web login without machine must not replace")
	}
	if _, _, err := svc.AuthenticateToken(tokB); err != nil {
		t.Fatalf("token B should survive web login: %v", err)
	}
}
