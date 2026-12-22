package main

import (
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Only use a locally configured Windows forwarder for official HTTPS updates.
// Team servers, loopback, explicit environment settings and injected clients keep their own transport.
func updateClient(base *http.Client, mode string) *http.Client {
	if base != nil || mode != "local" || os.Getenv("HTTPS_PROXY") != "" {
		return base
	}
	for _, v := range strings.Split(os.Getenv("NO_PROXY"), ",") {
		switch strings.TrimSpace(v) {
		case "", "localhost", "127.0.0.1", "::1":
		default:
			return nil
		}
	}
	proxy, err := url.Parse(windowsVideoProxy())
	if err != nil || !net.ParseIP(proxy.Hostname()).IsLoopback() || proxy.Port() == "" {
		return nil
	}
	t, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil
	}
	fast := t.Clone()
	fast.Proxy = http.ProxyURL(proxy)
	fast.ResponseHeaderTimeout = 12 * time.Second
	fast.DialContext = (&net.Dialer{Timeout: 4 * time.Second}).DialContext
	return &http.Client{Transport: updateRoutes{fast, t}}
}

type updateRoutes struct{ forward, direct http.RoundTripper }

func (rt updateRoutes) RoundTrip(req *http.Request) (*http.Response, error) {
	host := strings.ToLower(req.URL.Hostname())
	explicit, err := http.ProxyFromEnvironment(req)
	if err == nil && explicit == nil && req.Method == "GET" && req.URL.Scheme == "https" && req.URL.Port() == "" &&
		(host == "huahua-toolbox.duckdns.org" || host == "github.com" || host == "api.github.com" || host == "release-assets.githubusercontent.com") {
		resp, e := rt.forward.RoundTrip(req)
		if e == nil && resp.StatusCode < 400 {
			return resp, nil
		}
		if resp != nil {
			resp.Body.Close()
		}
		if req.Context().Err() != nil {
			return nil, req.Context().Err()
		}
	}
	return rt.direct.RoundTrip(req)
}
