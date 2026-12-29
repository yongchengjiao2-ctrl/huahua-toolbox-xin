package huahua_test

import (
	"net/http"
	"strings"
	"testing"
)

// HC-15：引擎签名的匿名资源地址不带花花密钥也能到达上游处理器，由上游校验签名；其他方法和其他接口仍然要密钥。
func TestSignedResourcePathSkipsSecretButKeepsSignatureCheck(t *testing.T) {
	e := newTestEngine(t)
	path := "/api/public/resources/res_missing/file?expires=9999999999&signature=forged&variant=original"
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		r := e.do(method, path, nil, nil)
		if r.Status == http.StatusUnauthorized || r.Status < 400 {
			t.Fatalf("%s 签名资源：应由上游按签名拒绝（403），不是花花 401 或放行，实际 %d %s", method, r.Status, r.Raw)
		}
		if method == http.MethodGet && !strings.Contains(r.Msg, "匿名下载链接") {
			t.Fatalf("应由上游签名校验返回，实际 %d %s", r.Status, r.Raw)
		}
	}
	if r := e.do(http.MethodGet, "/api/public/resources/res_missing/file?expires=1&signature=x", nil, nil); r.Status != http.StatusForbidden {
		t.Fatalf("过期链接应 403，实际 %d %s", r.Status, r.Raw)
	}
	if r := e.do(http.MethodPost, "/api/public/resources/res_missing/file", nil, nil); r.Status != http.StatusUnauthorized {
		t.Fatalf("非 GET/HEAD 仍要密钥：want 401, got %d %s", r.Status, r.Raw)
	}
	if r := e.do(http.MethodGet, "/api/resources/res_missing/file", nil, nil); r.Status != http.StatusUnauthorized {
		t.Fatalf("登录态资源接口仍要密钥：want 401, got %d %s", r.Status, r.Raw)
	}
}
