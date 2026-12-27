package outbound

import (
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/outbound/outboundtest"
)

// 花花环境的真实配置：白名单放行本机（官方算力网关在 127.0.0.1），甚至整体放开私网。
func huahuaUserURLEnv(t *testing.T) {
	t.Helper()
	t.Setenv(huahuaSSOSecretEnv, "secret")
	t.Setenv("CANVAS_ALLOW_PRIVATE_UPSTREAMS", "true")
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1,localhost")
	for _, name := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy"} {
		t.Setenv(name, "")
	}
}

func TestValidateUserURLIgnoresUpstreamPrivateAllowlist(t *testing.T) {
	huahuaUserURLEnv(t)
	for _, raw := range []string{
		"http://127.0.0.1:18790/api/v1/assets", "http://localhost/", "http://a.localhost/", "http://127.1.2.3/",
		"http://10.0.0.5/", "http://192.168.1.1/", "http://172.16.3.4/", "http://169.254.169.254/latest/meta-data/",
		"http://100.100.100.200/latest/meta-data/", "http://192.0.0.192/", "http://0.0.0.0/", "http://[::1]/",
		"http://[::ffff:127.0.0.1]/", "http://[fe80::1]/", "http://[fd00:ec2::254]/",
		"http://[64:ff9b::7f00:1]/", "http://[2002:7f00:1::]/",
		"file:///etc/passwd", "gopher://1.1.1.1/", "http://user:pass@1.1.1.1/",
	} {
		if _, err := ValidateUserURL(raw); err == nil {
			t.Errorf("ValidateUserURL(%q) 应拒绝", raw)
		}
	}
	for _, raw := range []string{"https://1.1.1.1/a.png", "http://198.18.0.7/a.png"} {
		if _, err := ValidateUserURL(raw); err != nil {
			t.Errorf("ValidateUserURL(%q) = %v", raw, err)
		}
	}
	// 模型渠道仍能访问本机网关。
	if _, err := ValidateOutboundURL("http://127.0.0.1:18790/v1"); err != nil {
		t.Fatalf("官方网关被误拦：%v", err)
	}
}

func TestValidateUserURLRejectsPublicNameResolvingToPrivate(t *testing.T) {
	huahuaUserURLEnv(t)
	outboundtest.DNS(t, [4]byte{10, 1, 2, 3}, "evil.example")
	if _, err := ValidateUserURL("https://evil.example/a.png"); err == nil {
		t.Fatal("解析到内网的域名应拒绝")
	}
}

func TestUserURLHTTPClientBlocksDialAndRedirect(t *testing.T) {
	huahuaUserURLEnv(t)
	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits++ }))
	defer server.Close()
	client := UserURLHTTPClient(3 * time.Second)
	// 绕过前置校验直接发请求，也必须在拨号时拦下（DNS 重绑定场景）。
	if response, err := client.Get(server.URL); err == nil {
		response.Body.Close()
		t.Fatal("拨号本机应失败")
	}
	target, _ := url.Parse(server.URL)
	if err := client.CheckRedirect(&http.Request{URL: target}, nil); err == nil || !strings.Contains(err.Error(), "不允许") {
		t.Fatalf("重定向到本机应拒绝：%v", err)
	}
	if hits != 0 {
		t.Fatalf("本机服务被访问 %d 次", hits)
	}
}

func TestUserURLKeepsUpstreamPolicyOutsideHuahua(t *testing.T) {
	huahuaUserURLEnv(t)
	t.Setenv(huahuaSSOSecretEnv, "")
	if _, err := ValidateUserURL("http://127.0.0.1:1/a.png"); err != nil {
		t.Fatalf("非花花模式应沿用上游白名单：%v", err)
	}
}

func TestGitHubHTTPClientStaysOnGitHub(t *testing.T) {
	check := GitHubHTTPClient(time.Second).CheckRedirect
	for raw, allowed := range map[string]bool{
		"https://api.github.com/repositories/1/commits/main": true,
		"https://codeload.github.com/a/b/zip/x":              true,
		"https://objects.githubusercontent.com/x":            true,
		"http://api.github.com/x":                            false,
		"https://api.github.com:8443/x":                      false,
		"https://api.github.com.evil.example/x":              false,
		"https://evilgithubusercontent.com/x":                false,
		"http://127.0.0.1/x":                                 false,
		"https://169.254.169.254/x":                          false,
	} {
		target, _ := url.Parse(raw)
		if err := check(&http.Request{URL: target}, nil); (err == nil) != allowed {
			t.Errorf("重定向 %s allowed=%v err=%v", raw, allowed, err)
		}
	}
}

func TestBlockedUserURLIPRejectsInvalid(t *testing.T) {
	if !blockedUserURLIP(nil) || !blockedUserURLIP(net.IP{1, 2}) {
		t.Fatal("无效地址应拒绝")
	}
}
