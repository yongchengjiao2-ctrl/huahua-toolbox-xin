package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

func TestVideoProxySettings(t *testing.T) {
	old := videoDataDir
	videoDataDir = t.TempDir()
	t.Cleanup(func() { videoDataDir = old })
	mux := http.NewServeMux()
	registerVideoProxy(mux, "local")
	post := func(raw string) int {
		r := httptest.NewRequest("POST", "/api/v1/creation/video/proxy", strings.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w.Code
	}
	for _, raw := range []string{`{"address":"http://user:password@localhost:1234"}`, `{"address":"https://example.com/sub?token=abc"}`, `{"address":"host:65536"}`, `{"forceUS":true}`} {
		if post(raw) != 400 {
			t.Fatal(raw)
		}
	}
	if post(`{"address":"socks5://127.0.0.1:1080"}`) != 200 {
		t.Fatal("save")
	}
	ctx, err := videoContext(context.Background(), "local", "tiktok")
	if err != nil || !strings.Contains(strings.Join(proxyArgs(ctx), " "), "--proxy socks5h://127.0.0.1:1080") {
		t.Fatal(proxyArgs(ctx), err)
	}
	for _, target := range [][2]string{{"local", "douyin"}, {"server", "tiktok"}} {
		ctx, err := videoContext(context.Background(), target[0], target[1])
		if err != nil || len(proxyArgs(ctx)) != 0 {
			t.Fatal("proxy leaked", target)
		}
	}
	if post(`{"address":""}`) != 200 {
		t.Fatal("clear")
	}
	p, err := readVideoProxy()
	if err != nil || p.Address != "" {
		t.Fatal(p, err)
	}
	if checkUS("US") != nil || checkUS("CN") == nil || checkUS("") == nil {
		t.Fatal("country check")
	}
}

func TestVideoProxyForceUSStopsBeforeTikTok(t *testing.T) {
	old := videoDataDir
	videoDataDir = t.TempDir()
	t.Cleanup(func() { videoDataDir = old })
	var requests atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != "CONNECT" || r.Host != "www.cloudflare.com:443" {
			t.Errorf("unexpected request %s %s", r.Method, r.Host)
		}
		w.WriteHeader(502)
	}))
	defer proxy.Close()
	if err := writeVideoProxy(videoProxySettings{Address: proxy.URL, ForceUS: true}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerV65Routes(mux, "local", nil)
	for _, op := range []string{"scan", "download"} {
		body, _ := json.Marshal(map[string]any{"urls": []string{sampleDrama}, "outputDir": t.TempDir()})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/creation/video/"+op, strings.NewReader(string(body))))
		if !strings.Contains(w.Body.String(), "代理出口检测失败") {
			t.Fatal(w.Body.String())
		}
	}
	if requests.Load() != 2 {
		t.Fatal(requests.Load())
	}
}

func TestVideoProxyRoutes(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "unit.invalid" {
			t.Error(r.Host)
		}
		w.Write([]byte("proxied"))
	}))
	defer proxy.Close()
	u, _ := url.Parse(proxy.URL)
	ctx := context.WithValue(context.Background(), videoProxyKey{}, u)
	client := proxyClient(ctx, videoHTTPClient("tiktok"))
	resp, err := client.Get("http://unit.invalid/test")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatal(resp.Status)
	}
}
