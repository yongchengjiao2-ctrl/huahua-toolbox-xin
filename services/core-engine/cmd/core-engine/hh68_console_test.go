package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
)

const hh68Console = "/api/v1/cut/admin-ui/"

func TestHH68Console(t *testing.T) {
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_CUT_BILLING", "0")
	app, err := BuildApp(AppConfig{Mode: "server", DataDir: t.TempDir(), AnchorDir: t.TempDir(), WebDir: resolveCanonicalWebDir(), PublicURL: "https://test.invalid"})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	// Two loopback origins, with a minimal parent instead of a modified admin UI.
	const parent = "/hh68-parent"
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == parent {
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, "<!doctype html><body></body>")
			return
		}
		// Emulate an intermediary that omits Fetch Metadata. CSP must still block this frame.
		if r.URL.Path == hh68Console && r.URL.Query().Has("omitMetadata") {
			r.Header.Del("Sec-Fetch-Site")
		}
		app.Handler.ServeHTTP(w, r)
	})
	server := httptest.NewServer(handler)
	defer server.Close()
	admin, _ := bootstrapAdminHelper(t, app, server.URL, "embed_root", "Test#2026!")
	user, _ := seedSiteMember(t, app, "embed_user", "Test#2026!", "Member")
	request := func(path, token, dest, site string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("GET", path, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		req.Header.Set("Sec-Fetch-Dest", dest)
		req.Header.Set("Sec-Fetch-Site", site)
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s (%s) HTTP %d want %d", path, site, w.Code, want)
		}
		return w
	}
	for _, tc := range []struct {
		query, dest, site string
		embed             bool
		code              int
	}{
		{"", "document", "none", false, 200},
		{"?view=bills", "iframe", "same-origin", false, 200},
		{"?embed=0", "iframe", "same-origin", false, 200},
		{"?embed=true", "iframe", "same-origin", false, 200},
		{"?embed=1&embed=0", "iframe", "same-origin", false, 200},
		{"?embed=1&embed=1", "iframe", "same-origin", false, 200},
		{"?embed=1&v=%zz", "iframe", "same-origin", false, 200},
		{"?embed=1", "iframe", "same-origin", true, 200},
		{"?embed=1&view=channels", "", "", true, 200},
		{"?embed=1", "iframe", "same-site", false, 403},
		{"?embed=1", "iframe", "cross-site", false, 403},
	} {
		w := request(hh68Console+tc.query, "", tc.dest, tc.site, tc.code)
		ancestor, xfo := "'none'", "DENY"
		if tc.embed {
			ancestor, xfo = "'self'", "SAMEORIGIN"
		}
		csp := "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; img-src data:; frame-ancestors " + ancestor + "; base-uri 'none'; form-action 'none'"
		h := w.Result().Header
		if len(h.Values("Content-Security-Policy")) != 1 || h.Get("Content-Security-Policy") != csp || h.Get("X-Frame-Options") != xfo || h.Get("Referrer-Policy") != "no-referrer" || h.Get("Cache-Control") != "no-store" {
			t.Fatalf("%+v: %v", tc, h)
		}
		if strings.HasPrefix(h.Get("Content-Type"), "text/html") != (tc.code == 200) {
			t.Fatal(tc)
		}
	}
	for _, path := range []string{"/api/v1/cut/admin/channels?embed=1", "/api/v1/cut/admin/edit-skills?embed=1", "/api/v1/cut/admin/skill-usage?embed=1"} {
		request(path, "", "iframe", "same-origin", 401)
		request(path, user, "iframe", "same-origin", 403)
		request(path, admin, "iframe", "same-origin", 200)
	}
	t.Run("Chromium", func(t *testing.T) {
		if os.Getenv("HH68_BROWSER") != "1" {
			t.Skip("set HH68_BROWSER=1 for loopback Playwright")
		}
		other := httptest.NewServer(handler)
		defer other.Close()
		cmd := exec.Command("python", "-B", "-X", "utf8", "-c", `
from playwright.sync_api import sync_playwright
import sys
base,other,path=sys.argv[1:]
assert base!=other and all(x.startswith("http://127.0.0.1:") for x in (base,other))
with sync_playwright() as pw:
    browser=pw.chromium.launch(headless=True)
    page=browser.new_page()
    page.set_default_timeout(5000)
    page.route("**/*",lambda route: route.continue_() if route.request.url.startswith((base+"/",other+"/")) else route.abort())
    for origin,query,expected in [(base,"?embed=1",True),(base,"",False),(other,"?embed=1",False),(other,"?embed=1&omitMetadata",False)]:
        page.goto(origin+"/hh68-parent")
        page.evaluate("""url => {const frame=document.createElement('iframe');frame.onload=()=>frame.dataset.loaded='yes';frame.src=url;document.body.append(frame)}""",base+path+query)
        page.wait_for_function("() => document.querySelector('iframe')?.dataset.loaded === 'yes'")
        assert len(page.frames)==2
        child=page.frames[1]
        assert child.url != "about:blank"
        rendered=child.locator("body").count()>0 and child.locator("script").count()>0 and child.url.startswith(base+path)
        print("same" if origin==base else "foreign",query,child.url,rendered)
        assert rendered==expected
    browser.close()
`, server.URL, other.URL, hh68Console)
		out, err := cmd.CombinedOutput()
		t.Log(string(out))
		if err != nil {
			t.Fatal(err)
		}
	})
}
