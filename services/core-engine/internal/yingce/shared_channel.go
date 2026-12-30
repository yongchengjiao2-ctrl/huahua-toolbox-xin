package yingce

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"strings"
	"time"
)

// The legacy /a6 route remains pinned. Only the webmaster-only /shared route
// accepts a destination, and it never sends a saved key to a new URL.
type SharedChannelRequest struct {
	CanvasA6Request
	ID       string `json:"channelId"`
	SourceID string `json:"sourceChannelId"`
	Name     string `json:"name"`
	BaseURL  string `json:"baseUrl"`
	Version  int64  `json:"version"`
}

var errSharedBase = errors.New("请填写公开的 HTTPS 接口根地址，不能包含账号、密钥、查询参数或本机地址")
var errSharedChanged = errors.New("渠道配置已更改，请重新加载后再试")

func sharedChannelBase(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 512 || strings.ContainsAny(raw, "?#@\\%\r\n\t ") {
		return "", errSharedBase
	}
	base, err := NormalizeBaseURL(raw)
	if err != nil || ValidateEndpointURL(base, false) != nil {
		return "", errSharedBase
	}
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Hostname() == "" ||
		strings.HasSuffix(u.Hostname(), ".") || u.Path != "" && path.Clean(u.Path) != u.Path {
		return "", errSharedBase
	}
	u.Host = strings.ToLower(u.Host)
	if u.Path == "" {
		u.Path = "/v1"
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil && !publicChannelAddress(ip) {
		return "", errSharedBase
	}
	if !strings.Contains(u.Hostname(), ".") && !strings.Contains(u.Hostname(), ":") {
		return "", errSharedBase
	}
	return u.String(), nil
}

func publicChannelAddress(addr netip.Addr) bool {
	a := addr.Unmap()
	return a.IsGlobalUnicast() && !a.IsPrivate() && !a.IsLoopback() && !a.IsLinkLocalUnicast() &&
		!netip.MustParsePrefix("100.64.0.0/10").Contains(a) && !netip.MustParsePrefix("198.18.0.0/15").Contains(a) &&
		!netip.MustParsePrefix("64:ff9b::/96").Contains(a) && a.Zone() == ""
}

// Resolve inside DialContext and dial the validated numeric address so DNS
// cannot change the destination between checking and connecting. TLS still
// verifies the configured host. No forwarding proxies or HTTP redirects.
func dialSharedChannel(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, errSharedBase
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil || len(ips) == 0 {
		return nil, errors.New("渠道域名解析失败")
	}
	for _, ip := range ips {
		if !publicChannelAddress(ip) {
			return nil, errSharedBase
		}
	}
	d := net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	for _, ip := range ips {
		conn, dialErr := d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if dialErr == nil {
			return conn, nil
		}
		err = dialErr
	}
	return nil, err
}

func sharedHTTPClient(client *http.Client, base string) *http.Client {
	if client == nil {
		client = http.DefaultClient
	}
	c := noRedirectClient(client)
	if base == CanvasA6BaseURL {
		return c
	}
	tr := c.Transport
	if tr == nil {
		tr = http.DefaultTransport
	}
	if t, ok := tr.(*http.Transport); ok {
		safe := t.Clone()
		safe.Proxy = nil
		safe.DialTLSContext = nil
		safe.DialTLS = nil
		safe.DialContext = dialSharedChannel
		safe.DisableKeepAlives = true
		c.Transport = safe
	}
	return c
}
