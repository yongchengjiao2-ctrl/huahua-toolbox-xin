package app

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// HC-14：花花模式下「从网址导入」不能读本机服务，即使本机在模型渠道白名单里。
func TestHuahuaImportResourceURLBlocksLoopback(t *testing.T) {
	t.Setenv("HUAHUA_YINGCE_SSO_SECRET", "secret")
	t.Setenv("CANVAS_ALLOW_PRIVATE_UPSTREAMS", "true")
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1,localhost")
	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(mediaTestPNG(t))
	}))
	defer server.Close()
	s := newResourceTestService(t)
	if _, err := s.ImportResourceURL("user", server.URL+"/a.png", "image", 0, 0, 0); err == nil {
		t.Fatal("导入本机地址应拒绝")
	}
	if hits != 0 {
		t.Fatalf("本机服务被访问 %d 次", hits)
	}
	// 模型渠道产物（本机官方网关签名地址）不受影响。
	if _, err := downloadRemoteResource(server.URL+"/a.png", 1<<20); err != nil {
		t.Fatalf("网关产物下载被误拦：%v", err)
	}
}
