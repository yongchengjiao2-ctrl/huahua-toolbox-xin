package cutgw

import (
	"golang.org/x/sys/windows/registry"
	"net/url"
	"strings"
)

// Honor an explicitly configured local Windows HTTP proxy without changing system DNS.
func a6Proxy() *url.URL {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer k.Close()
	on, _, _ := k.GetIntegerValue("ProxyEnable")
	if on != 1 {
		return nil
	}
	raw, _, _ := k.GetStringValue("ProxyServer")
	for _, part := range strings.Split(raw, ";") {
		if proto, addr, ok := strings.Cut(part, "="); ok {
			if proto != "https" {
				continue
			}
			part = addr
		}
		if !strings.Contains(part, "://") {
			part = "http://" + part
		}
		u, err := url.Parse(part)
		if err == nil && u.Scheme == "http" && u.User == nil && u.Path == "" && u.Port() != "" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost" || u.Hostname() == "::1") {
			return u
		}
	}
	return nil
}
