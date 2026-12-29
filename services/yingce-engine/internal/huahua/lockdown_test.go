package huahua_test

import (
	"net/http"
	"strings"
	"testing"

	"yingce/backend/internal/huahua"
	"yingce/backend/internal/model"
)

func TestLockedEntrypointsReturn403WithChineseMessage(t *testing.T) {
	e := newTestEngine(t)
	cases := []struct {
		method, path, want string
	}{
		{http.MethodPost, "/api/auth/register", "注册"},
		{http.MethodPost, "/api/auth/login", "登录"},
		{http.MethodPost, "/api/auth/email-code", "花花工具箱"},
		{http.MethodPost, "/api/auth/password-reset-code", "找回密码"},
		{http.MethodPost, "/api/auth/password-reset", "找回密码"},
		{http.MethodPost, "/api/auth/verification", "花花工具箱"},
		{http.MethodPost, "/api/auth/verification/login", "花花工具箱"},
		{http.MethodPost, "/api/auth/verification/bind", "花花工具箱"},
		{http.MethodGet, "/api/auth/linuxdo/start", "花花工具箱"},
		{http.MethodGet, "/api/auth/oidc/start", "花花工具箱"},
		{http.MethodGet, "/api/auth/wechat/start", "花花工具箱"},
		{http.MethodPost, "/api/auth/wechat/registration", "花花工具箱"},
		{http.MethodPost, "/api/auth/profile/password", "花花工具箱"},
		{http.MethodPost, "/api/auth/profile/email", "花花工具箱"},
		{http.MethodGet, "/api/payments/products", "充值"},
		{http.MethodPost, "/api/payments/orders", "充值"},
		{http.MethodGet, "/api/payments/membership", "充值"},
		{http.MethodPost, "/api/wallet/redeem", "充值"},
		{http.MethodPost, "/api/wallet/checkin", "充值"},
		{http.MethodGet, "/api/referral", "充值"},
		{http.MethodPost, "/api/ai/custom", "自建渠道"},
		{http.MethodPost, "/api/ai/models", "自填 Key"},
	}
	for _, who := range []actor{alice, boss} {
		for _, tc := range cases {
			r := e.do(tc.method, tc.path, who.headers(), map[string]any{})
			if r.Status != http.StatusForbidden || !strings.Contains(r.Msg, tc.want) {
				t.Fatalf("%s %s %s: want 403 containing %q, got %d %s", who.uid, tc.method, tc.path, tc.want, r.Status, r.Raw)
			}
		}
	}
	// 被关闭的入口没有建出任何上游账号。
	var count int64
	e.db.Model(&model.User{}).Where("username = ?", "x").Count(&count)
	if count != 0 {
		t.Fatal("register must not create users")
	}
}

func TestAuthSettingsReportEverythingClosed(t *testing.T) {
	e := newTestEngine(t)
	r := e.do(http.MethodGet, "/api/auth/settings", alice.headers(), nil)
	if r.Status != http.StatusOK {
		t.Fatalf("auth settings: %d %s", r.Status, r.Raw)
	}
	var settings map[string]any
	r.decode(t, &settings)
	for _, key := range []string{"registrationEnabled", "smsLogin", "emailLogin", "smsRegistration", "emailRegistration", "smsAndEmailRegistration", "linuxdoEnabled", "wechatEnabled", "oidcEnabled", "emailEnabled", "firstUser", "smsBindingAvailable", "emailBindingAvailable"} {
		if v, ok := settings[key].(bool); !ok || v {
			t.Fatalf("%s should be false: %s", key, r.Raw)
		}
	}
}

func TestFeatureFlagsReportedClosed(t *testing.T) {
	e := newTestEngine(t)
	check := func(label string) {
		t.Helper()
		var features struct {
			Features map[string]any `json:"features"`
		}
		r := e.do(http.MethodGet, "/api/features", alice.headers(), nil)
		if r.Status != http.StatusOK {
			t.Fatalf("%s features: %d %s", label, r.Status, r.Raw)
		}
		r.decode(t, &features)
		for _, key := range []string{"creditsEnabled", "customChannelsEnabled", "frontendModelsEnabled", "welcomeEnabled"} {
			if v, ok := features.Features[key].(bool); !ok || v {
				t.Fatalf("%s: %s should be false: %s", label, key, r.Raw)
			}
		}
		// /api/auth/session 里的 features 同样关闭，前端据此隐藏入口。
		var session sessionPayload
		e.do(http.MethodGet, "/api/auth/session", alice.headers(), nil).decode(t, &session)
		if v, _ := session.Features["creditsEnabled"].(bool); v {
			t.Fatalf("%s: session features credits enabled", label)
		}
		if v, _ := session.Features["customChannelsEnabled"].(bool); v {
			t.Fatalf("%s: session features custom channels enabled", label)
		}
	}
	check("startup")
	// 站长在画布后台把积分和自建渠道打开：保存后立即被重新锁定，其它开关保持站长的选择。
	r := e.do(http.MethodPatch, "/api/admin/settings/features", boss.headers(), map[string]any{"creditsEnabled": true, "customChannelsEnabled": true, "teamsEnabled": true})
	if r.Status != http.StatusOK {
		t.Fatalf("admin patch features: %d %s", r.Status, r.Raw)
	}
	check("after admin patch")
	var features struct {
		Features map[string]any `json:"features"`
	}
	e.do(http.MethodGet, "/api/features", alice.headers(), nil).decode(t, &features)
	if v, _ := features.Features["teamsEnabled"].(bool); !v {
		t.Fatal("other flags should keep the admin's choice")
	}
	// 同步也会重新锁定（防止有人直接改库）。
	if err := e.db.Model(&model.SystemSetting{}).Where("key = ?", "feature_availability").Update("value_json", `{"creditsEnabled":true,"customChannelsEnabled":true}`).Error; err != nil {
		t.Fatal(err)
	}
	e.sync(sampleSync())
	check("after sync")
}

func TestAdminPathsRequireHuahuaAdmin(t *testing.T) {
	e := newTestEngine(t)
	for _, path := range []string{"/api/admin/users", "/api/admin/channels", "/api/admin/settings/features", "/api/admin/logical-models"} {
		r := e.do(http.MethodGet, path, alice.headers(), nil)
		if r.Status != http.StatusForbidden || !strings.Contains(r.Msg, "站长") {
			t.Fatalf("user %s: want 403, got %d %s", path, r.Status, r.Raw)
		}
		r = e.do(http.MethodGet, path, boss.headers(), nil)
		if r.Status != http.StatusOK {
			t.Fatalf("admin %s: want 200, got %d %s", path, r.Status, r.Raw)
		}
	}
	// 普通用户写渠道：与 core-engine 相同的拦截。
	r := e.do(http.MethodPost, "/api/channels/system", alice.headers(), map[string]any{})
	if r.Status != http.StatusForbidden || !strings.Contains(r.Msg, "花花总控后台") {
		t.Fatalf("user channel write: %d %s", r.Status, r.Raw)
	}
	// 即使本地库里被人改成了管理员，花花角色是普通用户时仍按普通用户处理。
	e.do(http.MethodGet, "/api/auth/session", alice.headers(), nil)
	e.db.Model(&model.User{}).Where("id = ?", alice.uid).Update("role", model.UserRoleAdmin)
	if r := e.do(http.MethodGet, "/api/admin/users", alice.headers(), nil); r.Status != http.StatusForbidden {
		t.Fatalf("local role must not override huahua role: %d %s", r.Status, r.Raw)
	}
	// 任何一次正常请求都会把本地角色按花花角色改回去。
	if r := e.do(http.MethodGet, "/api/channels/system", alice.headers(), nil); r.Status != http.StatusForbidden {
		t.Fatalf("tampered local admin must not reach admin-only service routes: %d %s", r.Status, r.Raw)
	}
	var user model.User
	e.db.Where("id = ?", alice.uid).First(&user)
	if user.Role != model.UserRoleUser {
		t.Fatalf("role should be re-synced to user, got %s", user.Role)
	}
}

func TestIsAdminRole(t *testing.T) {
	for _, role := range []string{"admin", "Admin", " webmaster ", "superadmin", "super_admin", "owner", "站长"} {
		if !huahua.IsAdminRole(role) {
			t.Fatalf("%q should be admin", role)
		}
	}
	for _, role := range []string{"", "user", "member", "guest", "vip", "creator"} {
		if huahua.IsAdminRole(role) {
			t.Fatalf("%q should not be admin", role)
		}
	}
}

func TestParseIdentityDecodesURLEncodedHeaders(t *testing.T) {
	h := http.Header{}
	h.Set(huahua.HeaderUserID, "u1")
	h.Set(huahua.HeaderUsername, "%E8%8A%B1%E8%8A%B1")
	h.Set(huahua.HeaderDisplayName, "%E8%8A%B1%E8%8A%B1+%E5%B0%8F%E7%8C%AB")
	h.Set(huahua.HeaderRole, "WEBMASTER")
	ident, err := huahua.ParseIdentity(h)
	if err != nil {
		t.Fatal(err)
	}
	if ident.Username != "花花" || ident.DisplayName != "花花 小猫" || !ident.Admin {
		t.Fatalf("%+v", ident)
	}
	h.Del(huahua.HeaderUsername)
	h.Del(huahua.HeaderDisplayName)
	ident, _ = huahua.ParseIdentity(h)
	if ident.Username != "u1" || ident.DisplayName != "u1" {
		t.Fatalf("fallbacks %+v", ident)
	}
	if _, err := huahua.ParseIdentity(http.Header{}); err == nil {
		t.Fatal("missing uid must fail")
	}
}

func TestBrandSeededAsHuahuaCanvas(t *testing.T) {
	e := newTestEngine(t)
	r := e.do(http.MethodGet, "/api/public/appearance", alice.headers(), nil)
	if r.Status != http.StatusOK || !strings.Contains(r.Raw, `"brandName":"花花画布"`) || strings.Contains(r.Raw, `"brandName":"影策"`) {
		t.Fatalf("appearance: %d %s", r.Status, r.Raw[:min(len(r.Raw), 400)])
	}
	// 站长改过的品牌不会被再次覆盖。
	var setting model.SystemSetting
	if err := e.db.Where("key = ?", "appearance").First(&setting).Error; err != nil {
		t.Fatal(err)
	}
	if err := e.db.Model(&setting).Update("value_json", strings.Replace(setting.ValueJSON, "花花画布", "站长自定义", 1)).Error; err != nil {
		t.Fatal(err)
	}
	if err := e.bridge.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	r = e.do(http.MethodGet, "/api/public/appearance", alice.headers(), nil)
	if !strings.Contains(r.Raw, "站长自定义") {
		t.Fatalf("admin brand overwritten: %s", r.Raw[:min(len(r.Raw), 400)])
	}
}

// HC-11：图片 / 视频工作台在花花版默认打开（只写一次），站长关掉后同步和重启都不会再打开。
func TestWorkbenchesDefaultOnButAdminChoiceSticks(t *testing.T) {
	e := newTestEngine(t)
	read := func() map[string]any {
		var features struct {
			Features map[string]any `json:"features"`
		}
		e.do(http.MethodGet, "/api/features", alice.headers(), nil).decode(t, &features)
		return features.Features
	}
	f := read()
	if f["imageWorkbenchEnabled"] != true || f["videoWorkbenchEnabled"] != true {
		t.Fatalf("workbenches should default on in huahua mode: %v", f)
	}
	r := e.do(http.MethodPatch, "/api/admin/settings/features", boss.headers(), map[string]any{"imageWorkbenchEnabled": false, "videoWorkbenchEnabled": false})
	if r.Status != http.StatusOK {
		t.Fatalf("admin patch features: %d %s", r.Status, r.Raw)
	}
	e.sync(sampleSync())
	if err := e.bridge.EnforceFeatureLockdown(); err != nil {
		t.Fatal(err)
	}
	f = read()
	if f["imageWorkbenchEnabled"] != false || f["videoWorkbenchEnabled"] != false {
		t.Fatalf("admin's choice to close workbenches must stick: %v", f)
	}
}

type skinView struct {
	ID     string         `json:"id"`
	Name   string         `json:"name"`
	Tokens map[string]any `json:"tokens"`
}

func checkHuahuaSkin(t *testing.T, skin skinView) {
	t.Helper()
	light, _ := skin.Tokens["light"].(map[string]any)
	dark, _ := skin.Tokens["dark"].(map[string]any)
	comp, _ := skin.Tokens["components"].(map[string]any)
	if skin.ID != huahua.SkinID || skin.Name != "花花" || light["controlFocus"] != "#1f56b8" || dark["info"] != "#6aa9ff" || comp["cardRadius"] != float64(14) {
		t.Fatalf("huahua skin wrong: id=%s name=%s focus=%v comp=%v", skin.ID, skin.Name, light["controlFocus"], comp)
	}
}

func TestHuahuaSkinSeededAsDefault(t *testing.T) {
	e := newTestEngine(t)
	var public struct {
		Appearance struct {
			BrandName  string   `json:"brandName"`
			SkinID     string   `json:"skinId"`
			ActiveSkin skinView `json:"activeSkin"`
		} `json:"appearance"`
	}
	e.do(http.MethodGet, "/api/public/appearance", alice.headers(), nil).decode(t, &public)
	if public.Appearance.SkinID != huahua.SkinID || public.Appearance.BrandName != huahua.BrandName {
		t.Fatalf("appearance %+v", public.Appearance)
	}
	checkHuahuaSkin(t, public.Appearance.ActiveSkin)
	if r := e.do(http.MethodGet, "/api/public/appearance", alice.headers(), nil); !strings.Contains(r.Raw, `"logoUrl":"`+huahua.LogoURL+`"`) || !strings.Contains(r.Raw, `"darkLogoUrl":"`+huahua.LogoURL+`"`) {
		t.Fatalf("logo should be huahua cat: %s", r.Raw[:min(len(r.Raw), 400)])
	}
	// 站长后台的皮肤库里能看到「花花」，可以选回来。
	r := e.do(http.MethodGet, "/api/admin/settings/appearance", boss.headers(), nil)
	if r.Status != http.StatusOK || !strings.Contains(r.Raw, `"id":"huahua"`) {
		t.Fatalf("admin skin library: %d %s", r.Status, r.Raw[:min(len(r.Raw), 300)])
	}
	// 站长换成别的皮肤后再次启动：不改回花花，但花花皮肤仍在库里。
	var setting model.SystemSetting
	e.db.Where("key = ?", "appearance").First(&setting)
	e.db.Model(&setting).Update("value_json", strings.Replace(setting.ValueJSON, `"skinId":"huahua"`, `"skinId":"classic"`, 1))
	if err := e.bridge.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	e.do(http.MethodGet, "/api/public/appearance", alice.headers(), nil).decode(t, &public)
	if public.Appearance.SkinID != "classic" {
		t.Fatalf("admin skin choice overwritten: %s", public.Appearance.SkinID)
	}
	if r := e.do(http.MethodGet, "/api/admin/settings/appearance", boss.headers(), nil); !strings.Contains(r.Raw, `"id":"huahua"`) {
		t.Fatal("huahua skin should stay in library")
	}
}
