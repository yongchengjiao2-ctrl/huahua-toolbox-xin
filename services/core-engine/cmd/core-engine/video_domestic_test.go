package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestVideoBiliShare(t *testing.T) {
	const bv = "BV1v8sm6sEF3"
	withFakeSites(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/short" {
			http.Redirect(w, r, biliHome+"video/"+bv+"/?p=2", 302)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/video/") {
			return
		}
		if r.Header.Get("Referer") != biliHome || r.URL.Query().Get("bvid") != bv {
			t.Errorf("wrong referrer or ID: %s", r.URL)
		}
		switch r.URL.Path {
		case "/x/web-interface/view":
			fmt.Fprint(w, `{"code":0,"data":{"title":"样片","pages":[{"page":1,"cid":111,"part":"上"},{"page":2,"cid":222,"part":"下"}]}}`)
		case "/x/player/playurl":
			if r.URL.Query().Get("cid") != "222" {
				t.Error(r.URL)
			}
			fmt.Fprint(w, `{"code":0,"data":{"format":"mp4","durl":[{"url":"https://media.example/2.mp4"}]}}`)
		default:
			t.Error(r.URL)
		}
	})
	_, eps, err := scanVideoLink(context.Background(), "", biliHome+"video/"+bv+"/?trackid=web_pegasus&vd_source=example")
	if err != nil || len(eps) != 2 || eps[1].URL != biliHome+"video/"+bv+"/?p=2" {
		t.Fatalf("%+v %v", eps, err)
	}
	_, eps, err = scanVideoLink(context.Background(), "", "https://b23.tv/short")
	if err != nil || len(eps) != 1 || eps[0].Index != 2 {
		t.Fatalf("%+v %v", eps, err)
	}
	if link, err := biliProgressive(context.Background(), eps[0].URL); err != nil || link != "https://media.example/2.mp4" {
		t.Fatalf("%v %v", link, err)
	}
}

func TestVideoDouyinJingxuan(t *testing.T) {
	withFakeSites(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/share/video/7712689263946501416/" {
			t.Error(r.URL)
		}
		fmt.Fprint(w, `<script>window._ROUTER_DATA = {"item_list":[{"aweme_id":7712689263946501417,"video":{"play_addr":{"url_list":["https://media.example/other"]}}},{"aweme_id":7712689263946501416,"desc":"视频","video":{"play_addr":{"url_list":["https://media.example/right"]}}}]}</script>`)
	})
	_, eps, err := scanVideoLink(context.Background(), "", "https://www.douyin.com/jingxuan?modal_id=7712689263946501416")
	if err != nil || len(eps) != 1 || eps[0].URL != "https://www.douyin.com/video/7712689263946501416" || eps[0].PlayURL != "https://media.example/right" {
		t.Fatalf("%+v %v", eps, err)
	}
}

func TestVideoHongguoNested(t *testing.T) {
	withFakeSites(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/s/ebto0hejkWI/" {
			t.Error(r.URL)
		}
		fmt.Fprint(w, `<script type="application/json">{"seriesData":{"seriesName":"每天变强亿点，我踏平仙界第一季"},"videoList":[{"itemId":"1"},{"ad":true},{"itemId":"3","videoInfo":{"playAddr":{"urlList":["//media.example/3.mp4?x=1&amp;y=2"]}}},{"itemId":"4","playUrl":"https://media.example/4.mp4"}]}</script>`)
	})
	title, eps, err := scanVideoLink(context.Background(), "", "https://novelquickapp.com/s/ebto0hejkWI/")
	if err != nil || title != "每天变强亿点，我踏平仙界第一季" || len(eps) != 2 || eps[0].Index != 3 || eps[0].URL != "https://media.example/3.mp4?x=1&y=2" {
		t.Fatalf("%+v %v", eps, err)
	}
}

// Exercise the same scan -> selection -> download HTTP payloads as the desktop UI.
// The public pages and CDN are local fixtures, the video and audio tracks are real.
func TestVideoDomesticRoundTrip(t *testing.T) {
	if os.Getenv("TEST_YTDLP") == "" {
		t.Skip("media integration test requires ffmpeg")
	}
	dir := t.TempDir()
	clip := filepath.Join(dir, "sample.mp4")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=size=160x120:duration=1", "-f", "lavfi", "-i", "sine=duration=1", "-c:v", "mpeg4", "-c:a", "aac", clip).CombinedOutput(); err != nil {
		t.Fatalf("%s %v", out, err)
	}
	media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ref := domesticReferer(strings.TrimPrefix(r.URL.Path, "/")); ref == "" || ref != r.Referer() {
			t.Errorf("wrong media referrer %q for %s", r.Referer(), r.URL)
		}
		http.ServeFile(w, r, clip)
	}))
	defer media.Close()
	withFakeSites(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/x/web-interface/view":
			fmt.Fprint(w, `{"code":0,"data":{"title":"B站视频","pages":[{"cid":100,"page":1}]}}`)
		case "/x/player/playurl":
			fmt.Fprintf(w, `{"code":0,"data":{"durl":[{"url":"%s/bilibili"}]}}`, media.URL)
		case "/s/ebto0hejkWI/":
			fmt.Fprintf(w, `<script>window._ROUTER_DATA={"video_list":[{"vid":"1","play_url":"%s/hongguo"}]}</script>`, media.URL)
		case "/share/video/7712689263946501416/":
			fmt.Fprintf(w, `<script>window._ROUTER_DATA={"item_list":[{"aweme_id":"7712689263946501416","video":{"play_addr":{"url_list":["%s/douyin"]}}}]}</script>`, media.URL)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})
	t.Setenv("HUAHUA_YTDLP", "")
	t.Setenv("PATH", dir)
	t.Setenv("LOCALAPPDATA", dir)
	mux := http.NewServeMux()
	registerV65Routes(mux, "local", nil)
	post := func(action string, params map[string]any) []byte {
		b, _ := json.Marshal(params)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/creation/video/"+action, bytes.NewReader(b)))
		if rec.Code != 200 {
			t.Fatal(rec.Body.String())
		}
		return rec.Body.Bytes()
	}
	links := []string{"https://novelquickapp.com/s/ebto0hejkWI/", "https://www.bilibili.com/video/BV1v8sm6sEF3/?trackid=web_pegasus", "https://www.douyin.com/jingxuan?modal_id=7712689263946501416"}
	var scan struct{ Episodes []scannedEpisode }
	raw := post("scan", map[string]any{"urls": links})
	if json.Unmarshal(raw, &scan) != nil || len(scan.Episodes) != 3 {
		t.Fatal(string(raw))
	}
	orig, _ := os.ReadFile(clip)
	for _, e := range scan.Episodes {
		var dl struct{ Items []tiktokDownloadItemResult }
		raw = post("download", map[string]any{"urls": []string{e.URL}, "playUrls": []string{e.PlayURL}, "directs": []bool{e.Direct}, "mediaPlatforms": []string{e.MediaPlatform}, "outputDir": dir, "autoNumbering": true, "startEpisode": e.Index})
		if json.Unmarshal(raw, &dl) != nil || len(dl.Items) != 1 || dl.Items[0].Status != "downloaded" {
			t.Fatal(string(raw))
		}
		file, err := os.ReadFile(dl.Items[0].SavedPath)
		if err != nil || !bytes.Equal(file, orig) {
			t.Fatalf("download incomplete: %v", err)
		}
	}
}
