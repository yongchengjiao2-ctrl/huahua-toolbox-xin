package yingce

import (
	"bytes"
	"context"
	"encoding/base64"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// HC-11：带参考图的图片生成走 /v1/images/edits（multipart），网关要能受理、按报价扣一次费，参考图交给任务。
func TestHC11ImageEditsAcceptedAndChargedLikeGenerations(t *testing.T) {
	env := newHC06Env(t, "")
	uid := "hc11_user_edit"
	env.mem.EnsureUserAccount(uid, "花花测试员")
	before, _ := env.balance(uid)
	payable := env.quote(uid, map[string]any{"kind": "image", "model": "gpt-image-1", "prompt": "白底商品图", "resolution": "1024x1024"})

	png, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")
	body := &bytes.Buffer{}
	mw := multipart.NewWriter(body)
	_ = mw.WriteField("model", "CHANNEL_HUAHUA_OFFICIAL::gpt-image-1")
	_ = mw.WriteField("prompt", "白底商品图")
	_ = mw.WriteField("n", "1")
	_ = mw.WriteField("size", "1024x1024")
	part, _ := mw.CreateFormFile("image", "cup.png")
	_, _ = part.Write(png)
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18790/api/v1/yingce/official-gateway/v1/images/edits", body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	env.gw.ServeSubpath(rec, req, "/v1/images/edits", uid, "测试员", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("images/edits HTTP %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "/v1/media/") {
		t.Fatalf("expected signed media url in result: %s", rec.Body.String())
	}
	after, reserved := env.balance(uid)
	if before-after != payable || reserved != 0 {
		t.Fatalf("expected one charge of %d (quote), got delta=%d reserved=%d", payable, before-after, reserved)
	}

	// 没有参考图：400，可读原因，不扣费
	empty := &bytes.Buffer{}
	mw2 := multipart.NewWriter(empty)
	_ = mw2.WriteField("model", "gpt-image-1")
	_ = mw2.WriteField("prompt", "x")
	_ = mw2.Close()
	req2 := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18790/api/v1/yingce/official-gateway/v1/images/edits", empty)
	req2.Header.Set("Content-Type", mw2.FormDataContentType())
	rec2 := httptest.NewRecorder()
	env.gw.ServeSubpath(rec2, req2, "/v1/images/edits", uid, "测试员", "")
	if rec2.Code != http.StatusBadRequest || !strings.Contains(rec2.Body.String(), "参考图") {
		t.Fatalf("expected 400 missing image, got %d %s", rec2.Code, rec2.Body.String())
	}
	if again, _ := env.balance(uid); again != after {
		t.Fatalf("missing-image request must not charge: %d → %d", after, again)
	}
}

// HC-11：要 n 张图就回 n 张（演练网关按 n 生成不同的 PNG；真实上游多张输出逐张给签名地址）。
func TestHC11ImageItemsReturnAllRequestedImages(t *testing.T) {
	env := newHC06Env(t, "")
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18790/api/v1/yingce/official-gateway/v1/images/generations", nil)
	svg := "hc11-rehearsal.svg"
	if err := os.WriteFile(filepath.Join(env.tm.MediaDir(), svg), []byte("<svg/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	rehearsal := &GenerationTask{MediaURL: "/api/v1/yingce/media/" + svg, Capability: CapabilityImage, Prompt: "橘猫"}
	items := env.gw.imageItemsFor(req, rehearsal, "1024x1024", false, 3)
	if len(items) != 3 {
		t.Fatalf("rehearsal n=3: want 3 items, got %d", len(items))
	}
	seen := map[string]bool{}
	for _, it := range items {
		u, _ := it["url"].(string)
		if !strings.Contains(u, "/v1/media/") || seen[u] {
			t.Fatalf("bad or duplicate url %q in %v", u, items)
		}
		seen[u] = true
	}
	if one := env.gw.imageItemsFor(req, rehearsal, "1024x1024", false, 1); len(one) != 1 {
		t.Fatalf("n=1 should stay one item, got %d", len(one))
	}
	multi := &GenerationTask{MediaURL: "/api/v1/yingce/media/a.png", Capability: CapabilityImage, Outputs: []TaskMediaOutput{{Kind: "image", URL: "/api/v1/yingce/media/a.png"}, {Kind: "image", URL: "/api/v1/yingce/media/b.png"}}}
	for _, name := range []string{"a.png", "b.png"} {
		_ = os.WriteFile(filepath.Join(env.tm.MediaDir(), name), []byte("\x89PNG"), 0o644)
	}
	if got := env.gw.imageItemsFor(req, multi, "", false, 2); len(got) != 2 || got[0]["url"] == got[1]["url"] {
		t.Fatalf("upstream outputs: want 2 distinct items, got %v", got)
	}
}

// HC-11：只内联引擎签发的素材地址；其他端口、其他路径、重定向、超限都不抓取（防 SSRF）。
func TestHC11InlineLoopbackMediaOnlyTrustedEngineResources(t *testing.T) {
	var otherHits int
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		otherHits++
		_, _ = w.Write([]byte("secret"))
	}))
	defer other.Close()
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/public/resources/redirect/file":
			http.Redirect(w, r, other.URL+"/api/public/resources/x/file", http.StatusFound)
		case r.URL.Path == "/api/public/resources/huge/file":
			w.Header().Set("Content-Type", "video/mp4")
			chunk := bytes.Repeat([]byte{1}, 1<<20)
			for i := 0; i <= maxInlineMediaBytes>>20; i++ {
				_, _ = w.Write(chunk)
			}
		case strings.HasPrefix(r.URL.Path, "/api/public/resources/"):
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("PNG-frame"))
		default:
			_, _ = w.Write([]byte("internal-admin-page"))
		}
	}))
	defer engine.Close()
	SetTrustedMediaHosts(strings.TrimPrefix(engine.URL, "http://"))
	defer SetTrustedMediaHosts()

	ok := []MediaInput{{URL: engine.URL + "/api/public/resources/r1/file?expires=1&signature=s", Role: "first_frame"}, {URL: "https://cdn.example.com/a.png"}}
	if err := inlineLoopbackMedia(context.Background(), ok); err != nil {
		t.Fatal(err)
	}
	if ok[0].URL != "" || !strings.HasPrefix(ok[0].DataURL, "data:image/png;base64,") {
		t.Fatalf("engine resource should be inlined: %+v", ok[0])
	}
	if ok[1].URL != "https://cdn.example.com/a.png" || ok[1].DataURL != "" {
		t.Fatalf("public url must stay: %+v", ok[1])
	}
	// 其他端口、引擎上的其他路径、带 .. 的路径：原样保留，不发请求
	for _, raw := range []string{other.URL + "/api/public/resources/x/file", engine.URL + "/api/admin/users", engine.URL + "/api/public/resources/../admin", "http://localhost" + strings.TrimPrefix(other.URL, "http://127.0.0.1") + "/api/public/resources/x/file"} {
		items := []MediaInput{{URL: raw}}
		if err := inlineLoopbackMedia(context.Background(), items); err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if items[0].DataURL != "" || items[0].URL != raw {
			t.Fatalf("%s must not be fetched/inlined: %+v", raw, items[0])
		}
	}
	// 重定向：不跟随，报错
	redirect := []MediaInput{{URL: engine.URL + "/api/public/resources/redirect/file"}}
	if err := inlineLoopbackMedia(context.Background(), redirect); err == nil || redirect[0].DataURL != "" {
		t.Fatalf("redirect must not be followed: err=%v item=%+v", err, redirect[0])
	}
	if otherHits != 0 {
		t.Fatalf("untrusted server was contacted %d times", otherHits)
	}
	// 超限：明确报错，不截断
	huge := []MediaInput{{URL: engine.URL + "/api/public/resources/huge/file"}}
	if err := inlineLoopbackMedia(context.Background(), huge); err == nil || !strings.Contains(err.Error(), "上限") || huge[0].DataURL != "" {
		t.Fatalf("oversize media must fail clearly: err=%v", err)
	}
}

// HC-11：参考图超过上限明确报错（不截断后继续生成），不扣费。
func TestHC11ImageEditsRejectsOversizeImage(t *testing.T) {
	env := newHC06Env(t, "")
	uid := "hc11_user_big"
	env.mem.EnsureUserAccount(uid, "花花测试员")
	before, _ := env.balance(uid)
	body := &bytes.Buffer{}
	mw := multipart.NewWriter(body)
	_ = mw.WriteField("model", "gpt-image-1")
	_ = mw.WriteField("prompt", "x")
	part, _ := mw.CreateFormFile("image", "big.png")
	_, _ = part.Write(bytes.Repeat([]byte{0}, maxEditImageBytes+1))
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18790/api/v1/yingce/official-gateway/v1/images/edits", body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	env.gw.ServeSubpath(rec, req, "/v1/images/edits", uid, "测试员", "")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "上限") {
		t.Fatalf("want 400 with size message, got %d %s", rec.Code, rec.Body.String())
	}
	if after, _ := env.balance(uid); after != before {
		t.Fatalf("oversize request must not charge")
	}
}
