package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func hc08PNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 32, 24))
	for x := 0; x < 32; x++ {
		for y := 0; y < 24; y++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 8), G: 120, B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func hc08Multipart(t *testing.T, fields map[string]string, fileField, fileName, mime string, data []byte) (*bytes.Buffer, string) {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	h := make(map[string][]string)
	h["Content-Disposition"] = []string{`form-data; name="` + fileField + `"; filename="` + fileName + `"`}
	h["Content-Type"] = []string{mime}
	part, err := mw.CreatePart(h)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(data)
	_ = mw.Close()
	return &body, mw.FormDataContentType()
}

// HC-08：工具箱素材库 ↔ 花花画布（/yingce-canvas/hh-assets/*）。云端模式下按工具箱账号区分「我的 / 共享」，
// 画布存回的结果带来源画布与模型，工具箱素材库接口能看到；别人的私存素材读不到；没有令牌 401；跨源写 403。
func TestHC08CanvasAssetBridge(t *testing.T) {
	app, err := BuildApp(AppConfig{Mode: "server", DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("BuildApp: %v", err)
	}
	t.Cleanup(app.Shutdown)
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()

	register := func(user string) (string, string) {
		t.Helper()
		res, err := http.Post(srv.URL+"/api/v1/auth/register", "application/json", strings.NewReader(`{"username":"`+user+`","password":"Hc08-pass-2026","displayName":"`+user+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out struct {
			Token string `json:"token"`
			User  struct {
				ID string `json:"id"`
			} `json:"user"`
		}
		_ = json.NewDecoder(res.Body).Decode(&out)
		if out.Token == "" {
			t.Fatalf("register %s: status %d", user, res.StatusCode)
		}
		return out.Token, out.User.ID
	}
	aliceTok, aliceID := register("hc08_alice")
	bobTok, _ := register("hc08_bob")

	do := func(method, path, token, cookieTok string, body io.Reader, ctype string, hdr map[string]string) (int, map[string]any, []byte) {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, body)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if cookieTok != "" {
			req.AddCookie(&http.Cookie{Name: "huahua_canvas_token", Value: cookieTok})
		}
		if ctype != "" {
			req.Header.Set("Content-Type", ctype)
		}
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		var out map[string]any
		_ = json.Unmarshal(raw, &out)
		return res.StatusCode, out, raw
	}

	// 1. 工具箱素材库（原接口，Bearer 令牌）上传一张私存图片
	pngData := hc08PNG(t)
	body, ctype := hc08Multipart(t, map[string]string{"kind": "image", "name": "HC08 工具箱角色图", "visibility": "local", "tags": "hc08"}, "file", "hc08.png", "image/png", pngData)
	if code, out, raw := do(http.MethodPost, "/api/v1/assets/upload", aliceTok, "", body, ctype, nil); code != http.StatusCreated {
		t.Fatalf("toolbox upload: %d %s %v", code, raw, out)
	}

	type item struct {
		ID, Name, Kind, MediaURL, Visibility string
		Mine, Shared                         bool
		Width, Height                        int
		Source                               map[string]any
	}
	list := func(query, cookieTok string) (int, []item, int) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/yingce-canvas/hh-assets/list"+query, nil)
		if cookieTok != "" {
			req.AddCookie(&http.Cookie{Name: "huahua_canvas_token", Value: cookieTok})
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out struct {
			Total int    `json:"total"`
			Items []item `json:"items"`
		}
		_ = json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out.Items, out.Total
	}

	// 2. 画布里（只带画布 Cookie）按「我的 + 图片 + 搜索」能找到
	code, items, total := list("?scope=mine&kind=image&q=HC08", aliceTok)
	if code != 200 || total != 1 || len(items) != 1 || !items[0].Mine || items[0].Kind != "image" || items[0].Width != 32 {
		t.Fatalf("alice mine list: code=%d total=%d items=%+v", code, total, items)
	}
	mediaURL := items[0].MediaURL
	if !strings.HasPrefix(mediaURL, "/yingce-canvas/hh-assets/media/") {
		t.Fatalf("media url = %s", mediaURL)
	}
	req, _ := http.NewRequest(http.MethodGet, srv.URL+mediaURL, nil)
	req.AddCookie(&http.Cookie{Name: "huahua_canvas_token", Value: aliceTok})
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !bytes.Equal(got, pngData) || res.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("alice media: %d %s len=%d", res.StatusCode, res.Header.Get("Content-Type"), len(got))
	}

	// 3. 共享 = 非私存；别人看不到 alice 的私存图，也读不到它的文件
	_, shared, _ := list("?scope=shared&q=HC08", aliceTok)
	if len(shared) != 0 {
		t.Fatalf("private asset leaked into shared: %+v", shared)
	}
	_, bobAll, _ := list("?q=HC08", bobTok)
	if len(bobAll) != 0 {
		t.Fatalf("bob sees alice private asset: %+v", bobAll)
	}
	req, _ = http.NewRequest(http.MethodGet, srv.URL+mediaURL, nil)
	req.AddCookie(&http.Cookie{Name: "huahua_canvas_token", Value: bobTok})
	res, _ = http.DefaultClient.Do(req)
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("bob media status = %d, want 403", res.StatusCode)
	}

	// 4. 分页：内置的共享样例素材（2 图 2 声音）按页返回
	_, p1, all := list("?scope=shared&page=1&pageSize=2", bobTok)
	_, p2, _ := list("?scope=shared&page=2&pageSize=2", bobTok)
	if all < 4 || len(p1) != 2 || len(p2) != 2 || p1[0].ID == p2[0].ID {
		t.Fatalf("paging: total=%d p1=%d p2=%d", all, len(p1), len(p2))
	}
	_, voices, _ := list("?kind=audio", bobTok)
	for _, v := range voices {
		if v.Kind != "audio" {
			t.Fatalf("audio filter returned %+v", v)
		}
	}
	if len(voices) < 2 {
		t.Fatalf("want seeded voices, got %d", len(voices))
	}

	// 5. 没有令牌：云端模式 401
	if code, _, _ := list("", ""); code != http.StatusUnauthorized {
		t.Fatalf("no token list = %d, want 401", code)
	}

	// 6. 画布生成结果存回素材库（带来源画布、模型），工具箱素材库接口里能看到
	fields := map[string]string{"kind": "image", "name": "HC08 画布生成图", "prompt": "一只花花小猫", "model": "gpt-image-1", "canvasId": "c-hc08", "canvasName": "HC08 联调画布", "nodeId": "image-1"}
	body, ctype = hc08Multipart(t, fields, "file", "gen.png", "image/png", pngData)
	if code, out, raw := do(http.MethodPost, "/yingce-canvas/hh-assets/save", "", aliceTok, body, ctype, map[string]string{"Origin": "http://evil.example"}); code != http.StatusForbidden {
		t.Fatalf("cross-origin save = %d %s %v", code, raw, out)
	}
	body, ctype = hc08Multipart(t, fields, "file", "gen.png", "image/png", pngData)
	code, out, raw := do(http.MethodPost, "/yingce-canvas/hh-assets/save", "", aliceTok, body, ctype, map[string]string{"Origin": srv.URL})
	if code != http.StatusCreated {
		t.Fatalf("canvas save: %d %s", code, raw)
	}
	saved := out["asset"].(map[string]any)
	if saved["visibility"] != "local" || saved["mine"] != true {
		t.Fatalf("saved = %v", saved)
	}
	_, tb, raw := do(http.MethodGet, "/api/v1/assets?q="+"HC08%20画布生成图", aliceTok, "", nil, "", nil)
	tbItems, _ := tb["items"].([]any)
	if len(tbItems) != 1 {
		t.Fatalf("toolbox list after canvas save: %s", raw)
	}
	a := tbItems[0].(map[string]any)
	src, _ := a["source"].(map[string]any)
	if a["authorId"] != aliceID || a["prompt"] != "一只花花小猫" || src["app"] != "huahua-canvas" || src["canvasId"] != "c-hc08" || src["canvasName"] != "HC08 联调画布" || src["model"] != "gpt-image-1" || src["nodeId"] != "image-1" {
		t.Fatalf("toolbox asset missing canvas source: %v", a)
	}
	if !strings.Contains(a["description"].(string), "HC08 联调画布") {
		t.Fatalf("description = %v", a["description"])
	}

	// 7. 视频也能存（HC-08 给素材库加了 video 类型）
	body, ctype = hc08Multipart(t, map[string]string{"kind": "video", "name": "HC08 视频", "durationSec": "5"}, "file", "clip.mp4", "video/mp4", []byte("\x00\x00\x00\x18ftypmp42fake-video-bytes"))
	if code, _, raw := do(http.MethodPost, "/yingce-canvas/hh-assets/save", "", aliceTok, body, ctype, nil); code != http.StatusCreated {
		t.Fatalf("video save: %d %s", code, raw)
	}
	_, vids, _ := list("?kind=video&scope=mine", aliceTok)
	if len(vids) != 1 || vids[0].Kind != "video" {
		t.Fatalf("video list = %+v", vids)
	}
}
