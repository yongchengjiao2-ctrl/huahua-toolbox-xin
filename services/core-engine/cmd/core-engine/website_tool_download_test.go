package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestWebsiteStandaloneToolDownload_LiveEntitlementAndZipIntegrity(t *testing.T) {
	app, err := BuildApp(AppConfig{
		Mode:                   "server",
		FirstMonthFreeNoPoints: true,
		DataDir:                t.TempDir(),
		AnchorDir:              t.TempDir(),
		WebDir:                 resolveCanonicalWebDir(),
		WebsiteDir:             filepath.Join("..", "..", "..", "..", "apps", "website"),
		PublicURL:              "http://127.0.0.1:18668",
	})
	if err != nil {
		t.Fatalf("BuildApp failed: %v", err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()

	adminTok, _ := bootstrapAdminHelper(t, app, srv.URL, "dl_admin", "AdminPass#2026!")
	memberTok, _ := seedSiteMember(t, app, "dl_member", "MemberPass#2026!", "测试成员")

	// 1. Free standalone tool (desktop-pet) -> 200 OK without login, valid ZIP with matching SHA-256 header
	resFree, err := http.Get(srv.URL + "/api/v1/site/download/tool?id=desktop-pet")
	if err != nil {
		t.Fatalf("GET desktop-pet: %v", err)
	}
	freeBody, _ := io.ReadAll(resFree.Body)
	_ = resFree.Body.Close()
	if resFree.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for free standalone desktop-pet, got %d body=%s", resFree.StatusCode, string(freeBody))
	}
	gotSha := resFree.Header.Get("X-Huahua-Package-SHA256")
	sum := sha256.Sum256(freeBody)
	if gotSha == "" || gotSha != hex.EncodeToString(sum[:]) {
		t.Fatalf("SHA-256 header mismatch: header=%q actual=%q", gotSha, hex.EncodeToString(sum[:]))
	}
	zr, err := zip.NewReader(bytes.NewReader(freeBody), int64(len(freeBody)))
	if err != nil || len(zr.File) < 4 {
		t.Fatalf("invalid zip payload: err=%v files=%d", err, len(zr.File))
	}

	// 2. Paid-only standalone tool (huahua-edit) -> 402 for guest and unpaid member, 200 for admin
	resGuestPaid, _ := http.Get(srv.URL + "/api/v1/site/download/tool?id=huahua-edit")
	if resGuestPaid.StatusCode != http.StatusPaymentRequired {
		t.Fatalf("expected 402 for guest huahua-edit, got %d", resGuestPaid.StatusCode)
	}
	_ = resGuestPaid.Body.Close()

	reqMem, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/site/download/tool?id=huahua-edit", nil)
	reqMem.Header.Set("Authorization", "Bearer "+memberTok)
	resMemPaid, _ := http.DefaultClient.Do(reqMem)
	// v6.9.8：新注册账号处于首月免费期（按账号计时 30 天），期内可下载全部工具
	if resMemPaid.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for first-month trial member huahua-edit, got %d", resMemPaid.StatusCode)
	}
	_ = resMemPaid.Body.Close()

	reqAdm, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/site/download/tool?id=huahua-edit", nil)
	reqAdm.Header.Set("Authorization", "Bearer "+adminTok)
	resAdmPaid, _ := http.DefaultClient.Do(reqAdm)
	admBody, _ := io.ReadAll(resAdmPaid.Body)
	_ = resAdmPaid.Body.Close()
	if resAdmPaid.StatusCode != http.StatusOK || len(admBody) < 100 {
		t.Fatalf("expected 200 valid zip for admin huahua-edit, got %d len=%d", resAdmPaid.StatusCode, len(admBody))
	}

	// 3. Non-standalone tool (home) -> 404 STANDALONE_DISABLED
	resNonSA, _ := http.Get(srv.URL + "/api/v1/site/download/tool?id=home")
	nonSABody, _ := io.ReadAll(resNonSA.Body)
	_ = resNonSA.Body.Close()
	if resNonSA.StatusCode != http.StatusNotFound || !strings.Contains(string(nonSABody), "STANDALONE_DISABLED") {
		t.Fatalf("expected 404 STANDALONE_DISABLED for home, got %d body=%s", resNonSA.StatusCode, string(nonSABody))
	}

	// 4. Website /website/styles.css emits Cache-Control: no-cache
	resCSS, _ := http.Get(srv.URL + "/website/styles.css")
	_ = resCSS.Body.Close()
	if resCSS.StatusCode != http.StatusOK || !strings.Contains(resCSS.Header.Get("Cache-Control"), "no-cache") {
		t.Fatalf("expected Cache-Control: no-cache on /website/styles.css, got status=%d cc=%q", resCSS.StatusCode, resCSS.Header.Get("Cache-Control"))
	}
}
