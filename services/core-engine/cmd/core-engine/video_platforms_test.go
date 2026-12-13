package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
)

// rewriteTransport sends every request to a local test server, keeping the original path/query.
type rewriteTransport struct{ target *url.URL }

func (t rewriteTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r2 := r.Clone(r.Context())
	r2.URL.Scheme = t.target.Scheme
	r2.URL.Host = t.target.Host
	r2.Host = r.URL.Host
	return http.DefaultTransport.RoundTrip(r2)
}

func withFakeSites(t *testing.T, h http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	target, _ := url.Parse(srv.URL)
	old := videoHTTPClient
	videoHTTPClient = func(platform string) *http.Client {
		return &http.Client{Transport: rewriteTransport{target}}
	}
	t.Cleanup(func() { videoHTTPClient = old })
}

func TestScanTikTokPlaylistFromVideoLink(t *testing.T) {
	var gotCookie string
	withFakeSites(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/video/"):
			w.Write([]byte(`<script>{"itemStruct":{"id":"1","playlistId":"7400000000000000001","playlistName":"Billionaire Bride"}}</script>`))
		case r.URL.Path == "/api/mix/item_list/":
			gotCookie = r.Header.Get("Cookie")
			if r.URL.Query().Get("mixId") != "7400000000000000001" {
				w.Write([]byte(`{"statusCode":10201}`))
				return
			}
			if r.URL.Query().Get("cursor") == "0" {
				w.Write([]byte(`{"statusCode":0,"hasMore":true,"cursor":"2","itemList":[{"id":"11","desc":"EP1","author":{"uniqueId":"dramas"},"video":{"duration":70}},{"id":"12","desc":"EP2","author":{"uniqueId":"dramas"}}]}`))
				return
			}
			w.Write([]byte(`{"statusCode":0,"hasMore":false,"cursor":"3","itemList":[{"id":"13","desc":"EP3","author":{"uniqueId":"dramas"}}]}`))
		default:
			http.NotFound(w, r)
		}
	})
	title, eps, handled, err := scanTikTok(context.Background(), "https://www.tiktok.com/@dramas/video/7400000000000000099")
	if err != nil || !handled {
		t.Fatalf("scan: handled=%v err=%v", handled, err)
	}
	if title != "Billionaire Bride" || len(eps) != 3 || eps[2].URL != "https://www.tiktok.com/@dramas/video/13" || eps[0].DurationSec != 70 {
		t.Fatalf("unexpected: %q %+v", title, eps)
	}
	_ = gotCookie
}

func TestScanTikTokNeedsLogin(t *testing.T) {
	withFakeSites(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"statusCode":10201,"itemList":[]}`))
	})
	_, _, handled, err := scanTikTok(context.Background(), "https://www.tiktok.com/@dramas/playlist/Bride-7400000000000000001")
	if !handled || !errors.Is(err, errVideoNeedLogin) {
		t.Fatalf("want need-login, got handled=%v err=%v", handled, err)
	}
	// 普通单条视频（不在合集里）交给通用下载组件
	withFakeSites(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`<html>plain</html>`)) })
	if _, _, handled, err := scanTikTok(context.Background(), "https://www.tiktok.com/@a/video/7400000000000000002"); handled || err != nil {
		t.Fatalf("plain video should fall through: %v %v", handled, err)
	}
}

func TestScanHongguoEpisodes(t *testing.T) {
	withFakeSites(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<script>window._ROUTER_DATA = {"loaderData":{"video-detail-share_page":{"pageData":{"series_data":{"title":"契约新娘"},"video_list":[{"vid":"2","vid_index":2,"title":"第2集","play_url":"https://v.example.com/2.mp4"},{"vid":"1","vid_index":1,"play_url":"https://v.example.com/1.mp4"},{"vid":"3","vid_index":3}]}}}};</script>`))
	})
	title, eps, err := scanHongguo(context.Background(), "https://novelquickapp.com/s/abc")
	if err != nil {
		t.Fatal(err)
	}
	if title != "契约新娘" || len(eps) != 2 || eps[0].Title != "第1集" || !eps[0].Direct || eps[1].URL != "https://v.example.com/2.mp4" {
		t.Fatalf("unexpected: %q %+v", title, eps)
	}
	if _, _, err := scanHongguo(context.Background(), "https://evil.example.com/s/abc"); err == nil {
		t.Fatal("non-hongguo host must be refused")
	}
}

func TestVideoAccountsSaveAndClear(t *testing.T) {
	old := videoDataDir
	videoDataDir = t.TempDir()
	t.Cleanup(func() { videoDataDir = old })
	mux := http.NewServeMux()
	registerVideoAccountRoutes(mux, "local")

	body, _ := json.Marshal(map[string]any{"platform": "tiktok", "cookies": []map[string]any{
		{"name": "sessionid", "value": "abc", "domain": ".tiktok.com", "path": "/", "secure": true, "httpOnly": true},
		{"name": "evil", "value": "x", "domain": ".example.com"},
	}})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/creation/video/accounts", bytes.NewReader(body)))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"count":1`) {
		t.Fatalf("save: %d %s", rec.Code, rec.Body.String())
	}
	cs := loadVideoCookies("tiktok")
	if len(cs) != 1 || cs[0].Name != "sessionid" || !cs[0].HTTPOnly {
		t.Fatalf("cookies: %+v", cs)
	}
	args, cleanup := ytdlpCookieArgs("tiktok")
	if len(args) != 2 || args[0] != "--cookies" {
		t.Fatalf("args: %v", args)
	}
	if _, err := os.Stat(args[1]); err != nil {
		t.Fatal(err)
	}
	cleanup()

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/v1/creation/video/accounts?platform=tiktok", nil))
	if rec.Code != 200 || len(loadVideoCookies("tiktok")) != 0 {
		t.Fatalf("clear: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	registerVideoAccountRoutesServer := http.NewServeMux()
	registerVideoAccountRoutes(registerVideoAccountRoutesServer, "server")
	registerVideoAccountRoutesServer.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/creation/video/accounts", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("server mode should refuse: %d", rec.Code)
	}
}
