package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestDetectVideoPlatform(t *testing.T) {
	cases := map[string]string{
		"https://v.douyin.com/abc/":                     "douyin",
		"https://www.kuaishou.com/short-video/1":        "other",
		"https://novelquickapp.com/s/abc":               "hongguo",
		"https://www.tiktok.com/@a/video/1":             "tiktok",
		"https://b23.tv/xyz":                            "bilibili",
		"https://www.bilibili.com/video/BV1?p=2":        "bilibili",
		"https://youtu.be/x":                            "youtube",
		"http://xhslink.com/a":                          "xiaohongshu",
		"https://www.ixigua.com/123":                    "other",
		"https://example.com/v.mp4":                     "other",
		"https://notdouyin.com.evil.example/douyin.com": "other",
	}
	for in, want := range cases {
		if got := detectVideoPlatform(in).Key; got != want {
			t.Errorf("%s: got %s want %s", in, got, want)
		}
	}
}

func TestVideoScanListsEpisodes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as the fake downloader")
	}
	dir := t.TempDir()
	fake := filepath.Join(dir, "yt-dlp")
	script := `#!/bin/sh
cat <<'JSON'
{"_type":"playlist","title":"霸总短剧","entries":[
 {"title":"第1集","url":"https://www.douyin.com/video/1","duration":61},
 {"title":"第2集","url":"https://www.douyin.com/video/2","duration":58},
 {"title":"无效","url":"7329"},
 {"title":"第3集","webpage_url":"https://www.douyin.com/video/3"}
]}
JSON
`
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HUAHUA_YTDLP", fake)

	mux := http.NewServeMux()
	registerVideoScanRoutes(mux, "local")
	body, _ := json.Marshal(map[string]any{"urls": []string{"https://www.douyin.com/collection/9", "  ", "ftp://x"}})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/creation/video/scan", bytes.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("scan: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Platform    videoPlatform    `json:"platform"`
		SeriesTitle string           `json:"seriesTitle"`
		Episodes    []scannedEpisode `json:"episodes"`
		DeepScan    bool             `json:"deepScan"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out.Platform.Key != "douyin" || out.SeriesTitle != "霸总短剧" || !out.DeepScan {
		t.Fatalf("unexpected: %+v", out)
	}
	if len(out.Episodes) != 3 || out.Episodes[2].URL != "https://www.douyin.com/video/3" || out.Episodes[2].Index != 3 {
		t.Fatalf("episodes: %+v", out.Episodes)
	}

	// 没有下载组件时，仅 TikTok 有独立的备用下载方式
	t.Setenv("HUAHUA_YTDLP", "")
	t.Setenv("PATH", dir+"/none")
	t.Setenv("LOCALAPPDATA", "")
	body, _ = json.Marshal(map[string]any{"urls": []string{"https://www.tiktok.com/@a/video/1", "https://b23.tv/x"}})
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/creation/video/scan", bytes.NewReader(body)))
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if len(out.Episodes) != 1 || out.Platform.Key != "mixed" || !bytes.Contains(rec.Body.Bytes(), []byte("未找到 yt-dlp")) {
		t.Fatalf("fallback: %s", rec.Body.String())
	}
}
