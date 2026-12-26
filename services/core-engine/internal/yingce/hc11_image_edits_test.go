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

// HC-11：引擎签发的本机参考素材地址在转给上游前内联成 data URL；外网地址不动。
func TestHC11InlineLoopbackMedia(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("\\x89PNG-frame"))
	}))
	defer srv.Close()
	items := []MediaInput{{URL: srv.URL + "/api/public/resources/x/file?sig=1", Role: "first_frame"}, {URL: "https://cdn.example.com/a.png"}}
	inlineLoopbackMedia(context.Background(), items)
	if items[0].URL != "" || !strings.HasPrefix(items[0].DataURL, "data:image/png;base64,") {
		t.Fatalf("loopback media should be inlined: %+v", items[0])
	}
	if items[1].URL != "https://cdn.example.com/a.png" || items[1].DataURL != "" {
		t.Fatalf("public url must stay: %+v", items[1])
	}
}
