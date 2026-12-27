package outbound

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"time"
)

// 花花画布（HC-14）：普通用户提交的网址（从网址导入素材、即梦转存、商品图网址等）使用的出口策略。
//
// 上游只有一套私网白名单（CANVAS_ALLOW_PRIVATE_UPSTREAMS / CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS），
// 是给模型渠道用的；花花的官方算力网关就在 127.0.0.1，白名单必须放行本机。用户网址若共用这套白名单，
// 任何登录用户都能让引擎去读本机或内网服务并把响应存成自己的素材（SSRF）。
// 所以花花模式下用户网址一律只允许公网地址，不看白名单；非花花模式保持上游行为。

const huahuaSSOSecretEnv = "HUAHUA_YINGCE_SSO_SECRET"

// 198.18.0.0/15 故意不拦：Clash 等 TUN 代理会把公网域名解析成这一段的 fake-ip，拦了国内用户就无法导入。
var blockedUserURLPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"), // 运营商级 NAT、Tailscale、阿里云元数据 100.100.100.200
	netip.MustParsePrefix("192.0.0.0/24"),  // 含 Oracle 云元数据 192.0.0.192
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
}

var (
	nat64Prefix       = netip.MustParsePrefix("64:ff9b::/96")
	sixToFourPrefix   = netip.MustParsePrefix("2002::/16")
	userURLTransport  = newOutboundTransport(resolveUserURLHost)
	githubHTTPSHosts  = map[string]bool{"github.com": true, "api.github.com": true, "codeload.github.com": true}
	githubContentHost = ".githubusercontent.com"
)

func huahuaMode() bool { return strings.TrimSpace(os.Getenv(huahuaSSOSecretEnv)) != "" }

func blockedUserURLIP(ip net.IP) bool {
	if blockedOutboundIP(ip) {
		return true
	}
	address, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	address = address.Unmap()
	for _, prefix := range blockedUserURLPrefixes {
		if prefix.Contains(address) {
			return true
		}
	}
	// IPv6 过渡地址里包着 IPv4，拆出来再判一次。
	raw := address.As16()
	switch {
	case nat64Prefix.Contains(address):
		return blockedUserURLIP(net.IPv4(raw[12], raw[13], raw[14], raw[15]))
	case sixToFourPrefix.Contains(address):
		return blockedUserURLIP(net.IPv4(raw[2], raw[3], raw[4], raw[5]))
	}
	return false
}

func resolveUserURLHost(ctx context.Context, host string) ([]net.IP, error) {
	if !huahuaMode() {
		return resolveOutboundHost(ctx, host)
	}
	addresses, err := resolveOutboundHostWithPolicy(ctx, normalizeOutboundHost(host), false)
	if err != nil {
		return nil, err
	}
	for _, ip := range addresses {
		if blockedUserURLIP(ip) {
			return nil, BadAuthRequest("不允许访问本机、内网或保留地址")
		}
	}
	return addresses, nil
}

// ValidateUserURL 校验用户提交的网址。
func ValidateUserURL(rawURL string) (*url.URL, error) {
	parsed, err := parseOutboundURL(rawURL)
	if err != nil {
		return nil, err
	}
	if _, err := resolveUserURLHost(context.Background(), parsed.Hostname()); err != nil {
		return nil, err
	}
	return parsed, nil
}

// UserURLHTTPClient 抓取用户提交的网址：每次重定向重新校验，拨号时再按实际解析到的地址校验并直连该地址（防 DNS 重绑定）。
func UserURLHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Transport: userURLTransport,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxOutboundRedirects {
				return errors.New("外部服务重定向次数过多")
			}
			_, err := ValidateUserURL(req.URL.String())
			return err
		},
	}
}

// GitHubHTTPClient 只用于读取 GitHub 技能仓库；请求与重定向都不能离开 GitHub 官方域名。
func GitHubHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxOutboundRedirects {
				return errors.New("GitHub 重定向次数过多")
			}
			if !isGitHubURL(req.URL) {
				return errors.New("GitHub 重定向到了非 GitHub 地址，已拒绝")
			}
			return nil
		},
	}
}

func isGitHubURL(target *url.URL) bool {
	if target == nil || target.Scheme != "https" || target.User != nil || (target.Port() != "" && target.Port() != "443") {
		return false
	}
	host := normalizeOutboundHost(target.Hostname())
	return githubHTTPSHosts[host] || strings.HasSuffix(host, githubContentHost)
}
