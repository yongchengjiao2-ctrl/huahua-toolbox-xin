package usportal

import (
	"huahua-toolbox/core-engine/internal/payment"
	"os"
	"strings"
	"testing"
	"time"
)

func TestVerifiedEmailLifecycle(t *testing.T) {
	h := newTestHarness(t, nil)
	const reg = "/api/v1/portal/auth/register"
	const send = "/api/v1/portal/email/send"
	req := map[string]any{"username": "creator", "password": "Pass1234", "email": "Name@example.org"}
	if r, _ := h.doJSON("POST", reg, req, ""); r.Code != 400 {
		t.Fatal("missing code")
	}
	if r, _ := h.doJSON("POST", send, req, ""); r.Code != 503 {
		t.Fatal("no provider")
	}
	code := h.emailCode("name@example.org")
	req["emailCode"] = code
	if r, _ := h.doJSON("POST", send, req, ""); r.Code != 429 {
		t.Fatal("cooldown")
	}
	req["email"] = "different@example.org"
	if r, _ := h.doJSON("POST", reg, req, ""); r.Code != 400 {
		t.Fatal("address mismatch")
	}
	req["email"] = "Name@example.org"
	r, out := h.doJSON("POST", reg, req, "")
	if r.Code != 200 || out["user"].(map[string]any)["emailVerified"] != true {
		t.Fatal(r.Code)
	}
	if r, _ := h.doJSON("POST", reg, req, ""); r.Code != 400 {
		t.Fatal("replay")
	}
	if r, _ := h.doJSON("POST", "/api/v1/portal/auth/login", map[string]string{"account": "NAME@example.org", "password": "Pass1234"}, ""); r.Code != 200 {
		t.Fatal("email login", r.Code)
	}
	h.advance(6 * time.Minute)
	req["emailCode"] = h.emailCode("name@example.org")
	req["username"] = "someone_else"
	if r, _ := h.doJSON("POST", reg, req, ""); r.Code != 409 {
		t.Fatal("duplicate")
	}
	req["email"] = "old@example.org"
	req["emailCode"] = h.emailCode("old@example.org")
	h.advance(6 * time.Minute)
	if r, _ := h.doJSON("POST", reg, req, ""); r.Code != 400 {
		t.Fatal("expired")
	}
	u, _, err := h.authSvc.Register("oldname", "OldPass123", "old")
	if err != nil {
		t.Fatal(err)
	}
	req["bind"] = true
	req["username"] = "oldname"
	req["password"] = "OldPass123"
	req["emailCode"] = h.emailCode("old@example.org")
	if r, _ := h.doJSON("POST", reg, req, ""); r.Code != 200 || h.portalSvc.NeedsEmail(u.ID) {
		t.Fatal("legacy bind", r.Code)
	}
}

func TestPrivateConfigAndMedia(t *testing.T) {
	h := newTestHarness(t, nil)
	_, a := h.doJSON("POST", "/api/v1/portal/auth/login", map[string]string{"account": "rootadmin", "password": "AdminPass#2026"}, "")
	tok := a["accessToken"].(string)
	const media = "/api/v1/portal/admin/media"
	const mail = "/api/v1/portal/admin/email-config"
	const js = "/* @name example */\n// lx test"
	_, member, _ := h.authSvc.Register("member_test", "MemberPass123", "member")
	for _, p := range []string{media, mail} {
		if r, _ := h.doJSON("GET", p, nil, ""); r.Code != 401 {
			t.Fatal(r.Code)
		}
		if r, _ := h.doJSON("PUT", p, nil, member); r.Code != 403 {
			t.Fatal(r.Code)
		}
	}
	h.portalSvc.mail.deliver = func(payment.Config, string, string, string) error { return nil }
	if r, _ := h.doJSON("PUT", mail, map[string]string{"host": "smtp.qq.com", "sender": "user@qq.com", "password": "private-password"}, tok); r.Code != 200 || strings.Contains(r.Body.String(), "private-password") {
		t.Fatal("SMTP config")
	}
	if r, _ := h.doJSON("PUT", media, map[string]any{"music": js, "films": []string{"https://private.example.org/vod"}}, tok); r.Code != 200 {
		t.Fatal(r.Code)
	}
	if r, _ := h.doJSON("GET", "/api/v1/media/catalog", nil, ""); r.Code != 200 || strings.Contains(r.Body.String(), "private.example.org") {
		t.Fatal("catalog leak")
	}
	if r, _ := h.doJSON("GET", "/api/v1/media/music", nil, ""); r.Code != 401 {
		t.Fatal("anonymous")
	}
	if r, _ := h.doJSON("GET", "/api/v1/media/music", nil, member); r.Code != 200 || r.Body.String() != js {
		t.Fatal("player sync")
	}
	for _, path := range []string{h.portalSvc.mediaFile(), h.portalSvc.mailPath()} {
		raw, err := os.ReadFile(path)
		if err != nil || strings.Contains(string(raw), "private") || strings.Contains(string(raw), "@name") {
			t.Fatal("encrypted storage")
		}
	}
	loaded := &Service{cfg: h.portalSvc.cfg, oauthCfg: h.portalSvc.oauthCfg}
	if loaded.initMail() != nil || loaded.initMedia() != nil || !loaded.EmailReady() || loaded.media.data.Music != js || len(loaded.media.data.Films) != 1 {
		t.Fatal("reload")
	}
}

func TestChannelSettingsPrivate(t *testing.T) {
	h := newTestHarness(t, nil)
	_, a := h.doJSON("POST", "/api/v1/portal/auth/login", map[string]string{"account": "rootadmin", "password": "AdminPass#2026"}, "")
	token := a["accessToken"].(string)
	const path = "/api/v1/portal/admin/site-config"
	_, ov := h.doJSON("GET", "/api/v1/portal/admin/overview", nil, token)
	if ov["siteConfig"].(map[string]any)["musicSources"] != "flower,grass" {
		t.Fatal("defaults")
	}
	req := map[string]string{"musicSources": "lx,flower,lx", "filmSources": `[{"Name":"Test","Url":"https://example.org/vod"}]`}
	if r, _ := h.doJSON("PUT", path, req, token); r.Code != 200 {
		t.Fatal(r.Code)
	}
	_, ov = h.doJSON("GET", "/api/v1/portal/admin/overview", nil, token)
	if ov["siteConfig"].(map[string]any)["musicSources"] != "lx,flower" {
		t.Fatal("persist")
	}
	if r, _ := h.doJSON("GET", "/api/v1/portal/site-info", nil, ""); strings.Contains(r.Body.String(), "example.org/vod") || strings.Contains(r.Body.String(), "lx,flower") {
		t.Fatal("public leak")
	}
	r, manifest := h.doJSON("GET", "/api/v1/media/channels", nil, "")
	if r.Code != 200 || strings.Contains(r.Body.String(), "example.org") || !strings.Contains(r.Body.String(), filmID("https://example.org/vod")) || manifest["siteConfig"].(map[string]any)["musicSources"] != "lx,flower" {
		t.Fatal("player manifest")
	}
	req["musicSources"] = "unknown"
	if r, _ := h.doJSON("PUT", path, req, token); r.Code != 400 {
		t.Fatal(r.Code)
	}
}

func TestChangedPasswordPortalLogin(t *testing.T) {
	h := newTestHarness(t, nil)
	email := "changed@example.org"
	u := "changeduser"
	req := map[string]string{"username": u, "email": email, "emailCode": h.emailCode(email), "password": "Pass1234"}
	if r, _ := h.doJSON("POST", "/api/v1/portal/auth/register", req, ""); r.Code != 200 {
		t.Fatal(r.Code)
	}
	if _, _, err := h.authSvc.ChangePassword(u, "Pass1234", "NewPass5678"); err != nil {
		t.Fatal(err)
	}
	for _, account := range []string{u, email} {
		for _, password := range []string{"Pass1234", "NewPass5678"} {
			r, _ := h.doJSON("POST", "/api/v1/portal/auth/login", map[string]string{"account": account, "password": password}, "")
			if (password == "Pass1234" && r.Code != 401) || (password == "NewPass5678" && r.Code != 200) {
				t.Fatal(account, r.Code)
			}
		}
	}
}
