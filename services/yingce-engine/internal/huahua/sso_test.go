package huahua_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"yingce/backend/internal/huahua"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

type sessionPayload struct {
	User *struct {
		ID          string `json:"id"`
		Username    string `json:"username"`
		DisplayName string `json:"displayName"`
		Role        string `json:"role"`
		UserGroup   string `json:"userGroup"`
	} `json:"user"`
	Features map[string]any `json:"features"`
}

func TestDisabledWithoutSecret(t *testing.T) {
	t.Setenv(huahua.EnvSSOSecret, "")
	b, err := huahua.New(nil, nil, huahua.ConfigFromEnv())
	if err != nil || b != nil {
		t.Fatalf("bridge must stay disabled without secret: %v %v", b, err)
	}
}

func TestRejectsMissingOrWrongSecret(t *testing.T) {
	e := newTestEngine(t)
	if r := e.do(http.MethodGet, "/api/auth/session", nil, nil); r.Status != http.StatusUnauthorized {
		t.Fatalf("no secret: want 401, got %d %s", r.Status, r.Raw)
	}
	h := alice.headers()
	h.Set(huahua.HeaderSSOSecret, testSecret+"x")
	if r := e.do(http.MethodGet, "/api/auth/session", h, nil); r.Status != http.StatusUnauthorized || !strings.Contains(r.Msg, "花花工具箱") {
		t.Fatalf("wrong secret: want 401, got %d %s", r.Status, r.Raw)
	}
	// 密钥不对时不能回退到上游账号密码登录。
	h2 := http.Header{}
	if r := e.do(http.MethodPost, "/api/auth/login", h2, map[string]string{"username": "x", "password": "y"}); r.Status != http.StatusUnauthorized {
		t.Fatalf("login without secret: want 401, got %d %s", r.Status, r.Raw)
	}
	// 密钥正确但没有账号头：拒绝。
	if r := e.do(http.MethodGet, "/api/auth/session", secretOnly(), nil); r.Status != http.StatusUnauthorized {
		t.Fatalf("secret without identity: want 401, got %d %s", r.Status, r.Raw)
	}
	// 探活接口不需要密钥。
	if r := e.do(http.MethodGet, "/api/health/live", nil, nil); r.Status != http.StatusOK {
		t.Fatalf("health: want 200, got %d %s", r.Status, r.Raw)
	}
}

func TestSSOCreatesAndReusesUser(t *testing.T) {
	e := newTestEngine(t)
	r := e.do(http.MethodGet, "/api/auth/session", alice.headers(), nil)
	if r.Status != http.StatusOK {
		t.Fatalf("session: %d %s", r.Status, r.Raw)
	}
	var payload sessionPayload
	r.decode(t, &payload)
	if payload.User == nil {
		t.Fatalf("expected logged-in user, got %s", r.Raw)
	}
	if payload.User.ID != alice.uid || payload.User.Username != alice.username || payload.User.DisplayName != alice.display || payload.User.Role != "user" {
		t.Fatalf("unexpected user %+v", *payload.User)
	}
	if payload.User.UserGroup != huahua.UserGroupCode {
		t.Fatalf("user group = %q", payload.User.UserGroup)
	}
	// 再次请求复用同一个用户与会话。
	for i := 0; i < 3; i++ {
		if r := e.do(http.MethodGet, "/api/auth/session", alice.headers(), nil); r.Status != http.StatusOK {
			t.Fatalf("repeat session: %d %s", r.Status, r.Raw)
		}
	}
	var users, identities, sessions int64
	e.db.Model(&model.User{}).Where("id = ?", alice.uid).Count(&users)
	e.db.Model(&model.UserIdentity{}).Where("provider = ? AND subject = ?", huahua.IdentityProvider, alice.uid).Count(&identities)
	e.db.Model(&model.AuthSession{}).Where("user_id = ?", alice.uid).Count(&sessions)
	if users != 1 || identities != 1 || sessions != 1 {
		t.Fatalf("users=%d identities=%d sessions=%d", users, identities, sessions)
	}
	// 资料变化同步到本地用户。
	renamed := alice
	renamed.display = "新名字"
	r = e.do(http.MethodGet, "/api/auth/session", renamed.headers(), nil)
	r.decode(t, &payload)
	if payload.User.DisplayName != "新名字" {
		t.Fatalf("display name not synced: %s", r.Raw)
	}
}

func TestSSORoleMapping(t *testing.T) {
	e := newTestEngine(t)
	for _, role := range []string{"admin", "webmaster", "WebMaster", "superadmin"} {
		a := actor{uid: "u_" + strings.ToLower(role), username: "n_" + strings.ToLower(role), display: role, role: role}
		var payload sessionPayload
		e.do(http.MethodGet, "/api/auth/session", a.headers(), nil).decode(t, &payload)
		if payload.User == nil || payload.User.Role != string(model.UserRoleAdmin) {
			t.Fatalf("role %s should map to admin: %+v", role, payload.User)
		}
	}
	// 降级：同一账号改为普通角色后不再是管理员。
	demoted := actor{uid: "u_admin", username: "n_admin", display: "admin", role: "user"}
	var payload sessionPayload
	e.do(http.MethodGet, "/api/auth/session", demoted.headers(), nil).decode(t, &payload)
	if payload.User.Role != string(model.UserRoleUser) {
		t.Fatalf("demoted user still %s", payload.User.Role)
	}
	if r := e.do(http.MethodGet, "/api/admin/users", demoted.headers(), nil); r.Status != http.StatusForbidden {
		t.Fatalf("demoted admin path: %d %s", r.Status, r.Raw)
	}
}

func TestSSOLongOrUnsafeUserIDGetsLocalID(t *testing.T) {
	e := newTestEngine(t)
	a := actor{uid: "huahua/" + strings.Repeat("x", 50), username: "alice", display: "另一个 alice", role: "user"}
	// 先占用用户名 alice。
	e.do(http.MethodGet, "/api/auth/session", alice.headers(), nil)
	var payload sessionPayload
	r := e.do(http.MethodGet, "/api/auth/session", a.headers(), nil)
	r.decode(t, &payload)
	if payload.User == nil || payload.User.ID == a.uid || payload.User.Username == "alice" {
		t.Fatalf("expected generated id and distinct username: %s", r.Raw)
	}
	var link model.UserIdentity
	if err := e.db.Where("provider = ? AND subject = ?", huahua.IdentityProvider, a.uid).First(&link).Error; err != nil || link.UserID != payload.User.ID {
		t.Fatalf("identity link missing: %v %+v", err, link)
	}
}

func TestSSOReplacesStaleBrowserCookie(t *testing.T) {
	e := newTestEngine(t)
	h := alice.headers()
	h.Set("Cookie", service.SessionCookieName+"=stale.cookie; other=1")
	var payload sessionPayload
	r := e.do(http.MethodGet, "/api/auth/session", h, nil)
	r.decode(t, &payload)
	if payload.User == nil || payload.User.ID != alice.uid {
		t.Fatalf("stale cookie should be replaced: %s", r.Raw)
	}
}

func TestSSOExpectedUserHeader(t *testing.T) {
	e := newTestEngine(t)
	// core-engine 只放行等于花花用户 ID 的期望账号头。
	h := alice.headers()
	h.Set(huahua.HeaderExpectedUser, alice.uid)
	if r := e.do(http.MethodGet, "/api/features", h, nil); r.Status != http.StatusOK {
		t.Fatalf("matching expected user: %d %s", r.Status, r.Raw)
	}
	// 本地 ID 与花花 ID 不同的账号：花花 ID 会被换算成本地 ID。
	long := actor{uid: strings.Repeat("y", 40), username: "longid", display: "long", role: "user"}
	h = long.headers()
	h.Set(huahua.HeaderExpectedUser, long.uid)
	if r := e.do(http.MethodGet, "/api/features", h, nil); r.Status != http.StatusOK {
		t.Fatalf("translated expected user: %d %s", r.Status, r.Raw)
	}
	// 头被保留但指向别人时，上游按账号切换拒绝。
	h = alice.headers()
	h.Set(huahua.HeaderExpectedUser, "someone-else")
	if r := e.do(http.MethodGet, "/api/features", h, nil); r.Status != http.StatusForbidden {
		t.Fatalf("mismatched expected user: want 403, got %d %s", r.Status, r.Raw)
	}
}

func TestSSOLogoutIsManagedByHuahua(t *testing.T) {
	e := newTestEngine(t)
	e.do(http.MethodGet, "/api/auth/session", alice.headers(), nil)
	if r := e.do(http.MethodPost, "/api/auth/logout", alice.headers(), nil); r.Status != http.StatusOK {
		t.Fatalf("logout: %d %s", r.Status, r.Raw)
	}
	var payload sessionPayload
	e.do(http.MethodGet, "/api/auth/session", alice.headers(), nil).decode(t, &payload)
	if payload.User == nil {
		t.Fatal("user should stay signed in after canvas logout")
	}
}

func TestSSORecoversRevokedSession(t *testing.T) {
	e := newTestEngine(t)
	e.do(http.MethodGet, "/api/auth/session", alice.headers(), nil)
	// 管理员踢下线 / 会话被清理：下一次请求自动换新会话。
	if err := e.db.Where("user_id = ?", alice.uid).Delete(&model.AuthSession{}).Error; err != nil {
		t.Fatal(err)
	}
	var payload sessionPayload
	r := e.do(http.MethodGet, "/api/auth/session", alice.headers(), nil)
	r.decode(t, &payload)
	if payload.User == nil {
		t.Fatalf("session should be re-created: %s", r.Raw)
	}
}

func TestSSODisabledUserStaysDisabled(t *testing.T) {
	e := newTestEngine(t)
	e.do(http.MethodGet, "/api/auth/session", alice.headers(), nil)
	if err := e.db.Model(&model.User{}).Where("id = ?", alice.uid).Update("status", model.UserStatusDisabled).Error; err != nil {
		t.Fatal(err)
	}
	r := e.do(http.MethodGet, "/api/features", alice.headers(), nil)
	if r.Status != http.StatusForbidden || !strings.Contains(r.Msg, "禁用") {
		t.Fatalf("disabled user: want 403 禁用, got %d %s", r.Status, r.Raw)
	}
}

func TestSSOAdoptsLegacyEngineUsers(t *testing.T) {
	e := newTestEngine(t)
	// 旧版引擎：本地用户 ID 就是花花用户 ID；站长是 huahua-admin。没有 user_identities 记录。
	legacy := model.User{ID: "u_legacy", Username: "u_legacy", DisplayName: "旧用户", Role: model.UserRoleUser, Status: model.UserStatusActive}
	legacyAdmin := model.User{ID: "legacy-admin-id", Username: huahua.LegacyAdminUsername, DisplayName: "花花系统管理员", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	for _, u := range []*model.User{&legacy, &legacyAdmin} {
		if err := e.db.Create(u).Error; err != nil {
			t.Fatal(err)
		}
	}
	var payload sessionPayload
	e.do(http.MethodGet, "/api/auth/session", actor{uid: "u_legacy", username: "legacy", display: "旧用户新名", role: "user"}.headers(), nil).decode(t, &payload)
	if payload.User == nil || payload.User.ID != "u_legacy" || payload.User.DisplayName != "旧用户新名" {
		t.Fatalf("legacy user not adopted: %+v", payload.User)
	}
	e.do(http.MethodGet, "/api/auth/session", boss.headers(), nil).decode(t, &payload)
	if payload.User == nil || payload.User.ID != "legacy-admin-id" || payload.User.Role != "admin" {
		t.Fatalf("legacy admin not adopted: %+v", payload.User)
	}
	// 第二个站长不能再认领同一个旧账号。
	other := actor{uid: "u_boss2", username: "boss2", display: "第二站长", role: "admin"}
	e.do(http.MethodGet, "/api/auth/session", other.headers(), nil).decode(t, &payload)
	if payload.User == nil || payload.User.ID == "legacy-admin-id" {
		t.Fatalf("legacy admin claimed twice: %+v", payload.User)
	}
}

func TestSSOConcurrentFirstRequests(t *testing.T) {
	e := newTestEngine(t)
	// 与 core-engine 的集成测试一致：同一账号 12 个并发首请求都必须拿到用户。
	errs := make(chan string, 12)
	done := make(chan struct{})
	for i := 0; i < 12; i++ {
		go func() {
			defer func() { done <- struct{}{} }()
			var payload sessionPayload
			r := e.do(http.MethodGet, "/api/auth/session", alice.headers(), nil)
			if r.Status != http.StatusOK {
				errs <- r.Raw
				return
			}
			_ = json.Unmarshal(r.Data, &payload)
			if payload.User == nil {
				errs <- "null user: " + r.Raw
			}
		}()
	}
	for i := 0; i < 12; i++ {
		<-done
	}
	close(errs)
	for msg := range errs {
		t.Fatal(msg)
	}
	var users int64
	e.db.Model(&model.UserIdentity{}).Where("subject = ?", alice.uid).Count(&users)
	if users != 1 {
		t.Fatalf("identities = %d", users)
	}
}
