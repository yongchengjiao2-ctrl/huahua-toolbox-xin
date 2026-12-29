package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const sampleDrama = "https://www.tiktok.com/shortdrama/episode/7709884180855460871/1"

func TestVideoDramaRefreshAndSave(t *testing.T) {
	const video = "https://www.tiktok.com/@test/video/7709884180855460872"
	const hd = "https://v.us.tiktok.com/hd"
	clip := []byte("\x00\x00\x00\x18ftypisom0000")
	withFakeSites(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/drama/episode/item_list/" {
			fmt.Fprintf(w, `{"itemList":[{"id":"7709884180855460872","author":{"uniqueId":"test"},
				"video":{"playAddr":"https://v.tiktok.com/normal","bitrateInfo":[
					{"Format":"mp4","PlayAddr":{"Width":1080,"Height":1920,"UrlList":["https://invalid.example/hd","%s"]}},
					{"Format":"mp4","PlayAddr":{"Width":720,"Height":1280,"UrlList":["https://v.tiktok.com/low"]}}]},
				"dramaInfo":{"dramaID":"7709884180855460871","DramaVideoData":{"EpisodeNumber":1}}}]}`, hd)
			return
		}
		if r.Header.Get("Range") != "bytes=0-" || r.Referer() != "https://www.tiktok.com/" || r.Header.Get("Cookie") != "sessionid=sample" {
			t.Errorf("missing playback headers")
		}
		switch r.URL.Path {
		case "/expired":
			w.WriteHeader(http.StatusForbidden)
		case "/hd":
			w.Header().Set("Content-Range", fmt.Sprintf("bytes 0-%d/%d", len(clip)-1, len(clip)))
			w.WriteHeader(http.StatusPartialContent)
			w.Write(clip)
		default:
			t.Errorf("unexpected stream %s", r.URL.Path)
			http.NotFound(w, r)
		}
	})
	clientFactory := videoHTTPClient
	videoHTTPClient = func(platform string) *http.Client {
		client := clientFactory(platform)
		client.Jar, _ = cookiejar.New(nil)
		u, _ := url.Parse(sampleDrama)
		client.Jar.SetCookies(u, []*http.Cookie{{Name: "sessionid", Value: "sample", Domain: ".tiktok.com", Path: "/", Secure: true}})
		return client
	}
	dir := t.TempDir()
	mux := http.NewServeMux()
	registerV65Routes(mux, "local", nil)
	body, _ := json.Marshal(map[string]any{
		"urls": []string{video}, "playUrls": []string{"https://v.us.tiktok.com/expired"},
		"dramaPages": []string{sampleDrama}, "outputDir": dir, "autoNumbering": true, "startEpisode": 7,
	})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/creation/video/download", bytes.NewReader(body)))
	got, err := os.ReadFile(filepath.Join(dir, "EP07.mp4"))
	if err != nil || !bytes.Equal(got, clip) || !strings.Contains(rec.Body.String(), `"downloadedCount":1`) {
		t.Fatal(err, rec.Body.String())
	}
	if _, err := saveDramaEpisode(context.Background(), sampleDrama, video+"1", "", filepath.Join(dir, "wrong.mp4")); videoFailCode(err) != failUnavailable {
		t.Fatal("accepted a different episode", err)
	}
}

func TestVideoDramaCatalog(t *testing.T) {
	withFakeSites(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/drama/episode/item_list/" || r.URL.Query().Get("dramaID") != "7709884180855460871" || r.Referer() != sampleDrama {
			t.Errorf("unexpected request %s", r.URL)
		}
		if r.URL.Query().Get("cursor") == "0" {
			fmt.Fprint(w, `{"hasMore":true,"cursor":"20","itemList":[{"id":"7709884180855460873","dramaInfo":{"dramaID":"7709884180855460871","dramaName":"短剧","DramaVideoData":{"EpisodeNumber":3}}},{"id":"7709884180855460874","dramaInfo":{"dramaID":"7709884180855460872","DramaVideoData":{"EpisodeNumber":2}}}]}`)
		} else {
			fmt.Fprint(w, `{"hasMore":0,"itemList":[{"id":7709884180855460872,"author":{"uniqueId":"test"},"video":{"playAddr":"https://v.tiktokcdn.com/media","duration":45},"dramaInfo":{"dramaID":7709884180855460871,"DramaVideoData":{"EpisodeNumber":"1"}}}]}`)
		}
	})
	mux := http.NewServeMux()
	registerVideoScanRoutes(mux, "local")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/creation/video/scan", strings.NewReader(`{"urls":["`+sampleDrama+`?share=1"]}`)))
	var result struct {
		SeriesTitle string
		Episodes    []scannedEpisode
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || result.SeriesTitle != "短剧" || len(result.Episodes) != 2 || result.Episodes[1].Index != 3 || result.Episodes[0].URL != "https://www.tiktok.com/@test/video/7709884180855460872" || result.Episodes[0].PlayURL == "" {
		t.Fatal(rec.Body.String())
	}
}

func TestVideoDramaRejectIncomplete(t *testing.T) {
	withFakeSites(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"hasMore":1,"cursor":0,"itemList":[]}`) })
	if _, eps, err := scanVideoLink(context.Background(), "", sampleDrama); err == nil || len(eps) > 0 {
		t.Fatal("accepted truncated catalog")
	}
	if validDramaMedia("https://tiktokcdn.com.example.org/video") {
		t.Fatal("unexpected CDN")
	}
}

func TestVideoRejectHTML(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "<html>Please log in</html>") }))
	defer srv.Close()
	dst := filepath.Join(t.TempDir(), "out.mp4")
	if _, err := downloadURLToFile(context.Background(), srv.URL, dst, false); err == nil {
		t.Fatal("saved HTML")
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatal("left partial file")
	}
}

// Optional integration test with a generated clip and the real yt-dlp/ffmpeg binaries.
func TestVideoLocalDownload(t *testing.T) {
	exe := os.Getenv("TEST_YTDLP")
	if exe == "" {
		t.Skip("set TEST_YTDLP to exercise the media binaries")
	}
	t.Setenv("HUAHUA_YTDLP", exe)
	dir := t.TempDir()
	clip := filepath.Join(dir, "clip.mp4")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=size=160x120:duration=1", "-f", "lavfi", "-i", "sine=duration=1", "-c:v", "mpeg4", "-c:a", "aac", clip).CombinedOutput(); err != nil {
		t.Fatalf("%s %v", out, err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/clip.mp4" {
			http.ServeFile(w, r, clip)
			return
		}
		fmt.Fprint(w, `<html><title>测试</title><video src="/clip.mp4"></video></html>`)
	}))
	defer srv.Close()
	// This host cannot resolve directly. Only the local proxy can serve it.
	proxy, err := parseVideoProxy(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.WithValue(context.Background(), videoProxyKey{}, proxy)
	_, proxied, err := scanWithYtDlp(ctx, exe, "http://video.invalid/watch")
	if err != nil || len(proxied) != 1 {
		t.Fatalf("proxy scan: %v %+v", err, proxied)
	}
	if _, size, err := saveWithYtDlp(ctx, exe, proxied[0].URL, filepath.Join(dir, "proxy"), false); err != nil || size == 0 {
		t.Fatalf("proxy download: %v", err)
	}
	_, eps, err := scanVideoLink(context.Background(), exe, srv.URL+"/watch")
	if err != nil || len(eps) != 1 {
		t.Fatalf("scan: %v %+v", err, eps)
	}
	mux := http.NewServeMux()
	registerV65Routes(mux, "local", nil)
	for _, tc := range []struct {
		audio, direct bool
		want          string
	}{{false, false, "video"}, {true, false, "audio"}, {false, true, "video"}} {
		link := eps[0].URL
		if tc.direct {
			link = srv.URL + "/clip.mp4"
		}
		body, _ := json.Marshal(map[string]any{"urls": []string{link}, "directs": []bool{tc.direct}, "outputDir": dir, "titles": []string{"100% 测试"}, "audioOnly": tc.audio})
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/creation/video/download", bytes.NewReader(body)))
		var result struct{ Items []tiktokDownloadItemResult }
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || len(result.Items) != 1 || result.Items[0].Status != "downloaded" {
			t.Fatal(rec.Body.String())
		}
		out, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=codec_type", "-of", "csv=p=0", result.Items[0].SavedPath).CombinedOutput()
		if err != nil || !strings.Contains(string(out), tc.want) || tc.audio && strings.Contains(string(out), "video") {
			t.Fatalf("%s %v", out, err)
		}
	}
}

func TestVideoDouyinPlayback(t *testing.T) {
	withFakeSites(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/abc/" {
			http.Redirect(w, r, "https://www.iesdouyin.com/share/video/12345/?from=share", 302)
		}
	})
	for _, link := range []string{"https://v.douyin.com/abc/", "https://www.douyin.com/user/test?modal_id=12345", "https://www.iesdouyin.com/share/video/12345/"} {
		if got := douyinPlaybackLink(context.Background(), link); got != "https://www.douyin.com/video/12345" {
			t.Errorf("%s -> %s", link, got)
		}
	}
}
