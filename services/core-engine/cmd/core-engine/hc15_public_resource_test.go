package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"
)

// HC-15：引擎签名的资源地址是根路径 /api/public/resources/…，core-engine 要原样转给引擎（GET/HEAD、带查询串、支持 Range），
// 不带上用户的 Cookie / 令牌 / 花花身份头，其他方法拒绝。
func TestYingcePublicResourceRoute(t *testing.T) {
	var seen *http.Request
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Clone(r.Context())
		if r.Header.Get("Range") != "" {
			w.Header().Set("Content-Range", "bytes 0-1/4")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = io.WriteString(w, "ok")
			return
		}
		_, _ = io.WriteString(w, "body")
	}))
	defer engine.Close()
	target, _ := url.Parse(engine.URL)
	proxy := httputil.NewSingleHostReverseProxy(target)

	mux := http.NewServeMux()
	ready := true
	mux.HandleFunc(yingcePublicResourcePrefix, yingcePublicResourceHandler(func(*http.Request) (*httputil.ReverseProxy, error) {
		if !ready {
			return nil, io.EOF
		}
		return proxy, nil
	}))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	path := "/api/public/resources/abc123/file?expires=1798239600&signature=sig&variant=original"
	req, _ := http.NewRequest(http.MethodGet, srv.URL+path, nil)
	req.Header.Set("Range", "bytes=0-1")
	req.Header.Set("Cookie", "huahua_canvas_token=secret")
	req.Header.Set("Authorization", "Bearer secret")
	req.Header.Set("X-Huahua-SSO-Secret", "forged")
	req.Header.Set("X-Huahua-User-ID", "forged")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusPartialContent || string(body) != "ok" {
		t.Fatalf("Range 请求应原样转给引擎：status=%d body=%q", res.StatusCode, body)
	}
	if seen == nil || seen.URL.Path != "/api/public/resources/abc123/file" || seen.URL.Query().Get("signature") != "sig" || seen.URL.Query().Get("variant") != "original" {
		t.Fatalf("转给引擎的地址不对：%+v", seen)
	}
	for _, h := range []string{"Cookie", "Authorization", "X-Huahua-SSO-Secret", "X-Huahua-User-ID"} {
		if v := seen.Header.Get(h); v != "" {
			t.Fatalf("不应把 %s 转给引擎：%q", h, v)
		}
	}

	res, err = http.Post(srv.URL+path, "text/plain", strings.NewReader("x"))
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST 应返回 405，实际 %d", res.StatusCode)
	}

	ready = false
	res, err = http.Get(srv.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("引擎没起来时应返回 503，实际 %d", res.StatusCode)
	}
}
