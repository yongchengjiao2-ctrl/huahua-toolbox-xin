package main

import (
	"golang.org/x/sys/windows/registry"
	"strings"
)

func windowsVideoProxy() string {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	enabled, _, _ := k.GetIntegerValue("ProxyEnable")
	if enabled == 0 {
		return ""
	}
	raw, _, _ := k.GetStringValue("ProxyServer")
	entries := strings.Split(raw, ";")
	for _, kind := range []string{"https", "http", "socks"} {
		for _, entry := range entries {
			key, value, ok := strings.Cut(strings.TrimSpace(entry), "=")
			if !ok {
				value = key
			} else if key != kind {
				continue
			}
			if kind == "socks" && ok && !strings.Contains(value, "://") {
				value = "socks5://" + value
			}
			if u, err := parseVideoProxy(value); err == nil {
				return u.String()
			}
		}
	}
	return ""
}
