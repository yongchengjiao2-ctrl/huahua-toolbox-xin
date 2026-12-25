package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type videoProxySettings struct {
	Address string `json:"address"`
	ForceUS bool   `json:"forceUS"`
}
type videoProxyKey struct{}

var proxySettingsMu sync.Mutex

func parseVideoProxy(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err == nil && (u.Scheme == "http" || u.Scheme == "socks5") && u.Hostname() != "" && u.User == nil && (u.Path == "" || u.Path == "/") && u.RawQuery == "" && !u.ForceQuery && u.Fragment == "" {
		if port, e := strconv.Atoi(u.Port()); e == nil && port > 0 && port <= 65535 {
			u.Path = ""
			return u, nil
		}
	}
	return nil, errors.New("请输入 HTTP 或 SOCKS5 代理地址和端口，例如 http://127.0.0.1:7890。请勿输入订阅链接或密码")
}

func (p *videoProxySettings) validate() error {
	if p.Address == "" && !p.ForceUS {
		return nil
	}
	u, err := parseVideoProxy(p.Address)
	if err != nil {
		return err
	}
	p.Address = u.String()
	return nil
}

func readVideoProxy() (videoProxySettings, error) {
	var p videoProxySettings
	if videoDataDir == "" {
		return p, nil
	}
	proxySettingsMu.Lock()
	defer proxySettingsMu.Unlock()
	b, err := os.ReadFile(filepath.Join(videoDataDir, "tiktok-proxy.json"))
	if os.IsNotExist(err) {
		return p, nil
	}
	if err != nil || json.Unmarshal(b, &p) != nil || p.validate() != nil {
		return p, errors.New("无法读取 TikTok 代理，请重新保存代理设置")
	}
	return p, nil
}

func writeVideoProxy(p videoProxySettings) error {
	proxySettingsMu.Lock()
	defer proxySettingsMu.Unlock()
	if videoDataDir == "" {
		return errors.New("本地数据目录未就绪")
	}
	f, err := os.CreateTemp(videoDataDir, ".proxy-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(p)
	if closeErr := f.Close(); closeErr != nil {
		return closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(videoDataDir, "tiktok-proxy.json"))
}

// Snapshot the proxy per operation so settings changes cannot split one
// download between two routes. A configured proxy has no direct fallback.
func videoTransport(proxy *url.URL) *http.Transport {
	return &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}
}
func proxyClient(ctx context.Context, c *http.Client) *http.Client {
	if u, ok := ctx.Value(videoProxyKey{}).(*url.URL); ok {
		copy := *c
		copy.Transport = videoTransport(u)
		return &copy
	}
	return c
}
func proxyArgs(ctx context.Context) []string {
	if u, ok := ctx.Value(videoProxyKey{}).(*url.URL); ok {
		address := u.String()
		if u.Scheme == "socks5" {
			address = "socks5h://" + u.Host
		}
		return []string{"--proxy", address, "--downloader", "native", "--no-plugin-dirs"}
	}
	return nil
}
func proxyCountry(ctx context.Context, client *http.Client) (string, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://www.cloudflare.com/cdn-cgi/trace", nil)
	resp, err := client.Do(req)
	if err != nil {
		return "", errors.New("代理出口检测失败，请检查代理地址、端口和网络")
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8192))
	if err == nil && resp.StatusCode == 200 {
		for _, line := range strings.Split(string(b), "\n") {
			if code, ok := strings.CutPrefix(strings.TrimSpace(line), "loc="); ok && len(code) == 2 {
				return code, nil
			}
		}
	}
	return "", errors.New("无法确认代理出口地区")
}
func checkUS(country string) error {
	if country != "US" {
		return fmt.Errorf("检测到出口为 %s，已停止请求。请在代理软件里切换到美国节点", country)
	}
	return nil
}

func videoContext(ctx context.Context, mode, platform string) (context.Context, error) {
	if mode == "server" || platform != "tiktok" {
		return ctx, nil
	}
	p, err := readVideoProxy()
	if err != nil {
		return ctx, &videoFailure{code: failRegion, platform: platform, msg: err.Error()}
	}
	if p.Address == "" {
		return ctx, nil
	}
	u, _ := parseVideoProxy(p.Address)
	ctx = context.WithValue(ctx, videoProxyKey{}, u)
	if p.ForceUS {
		country, err := proxyCountry(ctx, proxyClient(ctx, &http.Client{Timeout: 10 * time.Second}))
		if err == nil {
			err = checkUS(country)
		}
		if err != nil {
			return ctx, &videoFailure{code: failRegion, platform: platform, msg: err.Error()}
		}
		return ctx, nil
	}
	return ctx, nil
}

func registerVideoProxy(mux *http.ServeMux, mode string) {
	mux.HandleFunc("/api/v1/creation/video/proxy", func(w http.ResponseWriter, r *http.Request) {
		if mode == "server" {
			writeErr(w, 403, "代理仅限桌面客户端使用")
			return
		}
		if r.Method == http.MethodGet {
			p, err := readVideoProxy()
			if err != nil {
				writeErr(w, 400, err.Error())
				return
			}
			writeJSON(w, 200, map[string]any{"settings": p, "system": windowsVideoProxy()})
			return
		}
		if r.Method != http.MethodPost {
			writeErr(w, 405, "POST required")
			return
		}
		var p videoProxySettings
		if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") || json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&p) != nil {
			writeErr(w, 400, "代理参数无效")
			return
		}
		if err := p.validate(); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		if r.URL.Query().Get("test") == "1" {
			u, err := parseVideoProxy(p.Address)
			if err != nil {
				writeErr(w, 400, err.Error())
				return
			}
			client := &http.Client{Transport: videoTransport(u), Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			country, err := proxyCountry(r.Context(), client)
			if err == nil && p.ForceUS {
				err = checkUS(country)
			}
			if err != nil {
				writeErr(w, 400, err.Error())
				return
			}
			req, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, "https://www.tiktok.com/", nil)
			req.Header.Set("User-Agent", videoBrowserUA)
			resp, err := client.Do(req)
			if err != nil {
				writeErr(w, 400, "出口 "+country+"，但代理无法连接 TikTok")
				return
			}
			resp.Body.Close()
			writeJSON(w, 200, map[string]any{"country": country, "status": resp.StatusCode})
			return
		}
		if err := writeVideoProxy(p); err != nil {
			writeErr(w, 500, "代理设置保存失败")
			return
		}
		writeJSON(w, 200, map[string]any{"settings": p})
	})
}
