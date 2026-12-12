package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"time"
)

// 主流视频下载：按链接识别平台，扫描出剧集列表供用户勾选后再下载。

type videoPlatform struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

var videoPlatformHosts = []struct {
	key, label string
	hosts      []string
}{
	{"douyin", "抖音", []string{"douyin.com", "iesdouyin.com"}},
	{"kuaishou", "快手", []string{"kuaishou.com", "kuaishouapp.com", "gifshow.com", "chenzhongtech.com"}},
	{"tiktok", "TikTok", []string{"tiktok.com"}},
	{"bilibili", "哔哩哔哩", []string{"bilibili.com", "b23.tv"}},
	{"youtube", "YouTube", []string{"youtube.com", "youtu.be"}},
	{"xiaohongshu", "小红书", []string{"xiaohongshu.com", "xhslink.com"}},
	{"ixigua", "西瓜视频", []string{"ixigua.com"}},
	{"weibo", "微博", []string{"weibo.com", "weibo.cn"}},
}

func detectVideoPlatform(raw string) videoPlatform {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return videoPlatform{Key: "other", Label: "其他网站"}
	}
	host := strings.ToLower(u.Hostname())
	for _, p := range videoPlatformHosts {
		for _, h := range p.hosts {
			if host == h || strings.HasSuffix(host, "."+h) {
				return videoPlatform{Key: p.key, Label: p.label}
			}
		}
	}
	return videoPlatform{Key: "other", Label: "其他网站"}
}

type scannedEpisode struct {
	Index       int     `json:"index"`
	Title       string  `json:"title"`
	URL         string  `json:"url"`
	DurationSec float64 `json:"durationSec,omitempty"`
	Thumbnail   string  `json:"thumbnail,omitempty"`
}

type ytdlpFlat struct {
	Type       string      `json:"_type"`
	Title      string      `json:"title"`
	WebpageURL string      `json:"webpage_url"`
	URL        string      `json:"url"`
	Duration   float64     `json:"duration"`
	Thumbnail  string      `json:"thumbnail"`
	Entries    []ytdlpFlat `json:"entries"`
}

func isHTTPURL(s string) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	return strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://")
}

// scanVideoLink lists the episodes behind one link (a collection / playlist / multi-part video
// yields many; a single video yields one). Without the downloader component, the link itself is
// returned as one episode so downloading still works.
func scanVideoLink(ctx context.Context, ytDlp, link string) (title string, eps []scannedEpisode, err error) {
	if ytDlp == "" {
		return "", []scannedEpisode{{Title: "", URL: link}}, nil
	}
	cctx, cancel := context.WithTimeout(ctx, 75*time.Second)
	defer cancel()
	out, runErr := exec.CommandContext(cctx, ytDlp, "--flat-playlist", "-J", "--no-warnings", link).Output()
	if runErr != nil {
		return "", nil, fmt.Errorf("这个链接暂时识别不了，请确认链接能在浏览器里正常打开")
	}
	var info ytdlpFlat
	if err := json.Unmarshal(out, &info); err != nil {
		return "", nil, fmt.Errorf("识别结果解析失败")
	}
	if len(info.Entries) == 0 {
		u := info.WebpageURL
		if !isHTTPURL(u) {
			u = link
		}
		return info.Title, []scannedEpisode{{Title: info.Title, URL: u, DurationSec: info.Duration, Thumbnail: info.Thumbnail}}, nil
	}
	for _, e := range info.Entries {
		u := e.URL
		if !isHTTPURL(u) {
			u = e.WebpageURL
		}
		if !isHTTPURL(u) {
			continue
		}
		eps = append(eps, scannedEpisode{Title: e.Title, URL: u, DurationSec: e.Duration, Thumbnail: e.Thumbnail})
	}
	if len(eps) == 0 {
		return info.Title, []scannedEpisode{{Title: info.Title, URL: link}}, nil
	}
	return info.Title, eps, nil
}

func registerVideoScanRoutes(mux *http.ServeMux, mode string) {
	mux.HandleFunc("/api/v1/creation/video/scan", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		if mode == "server" && currentPrincipal(r) == nil {
			writeErr(w, http.StatusUnauthorized, "请先登录账号")
			return
		}
		var req struct {
			URLs []string `json:"urls"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "参数格式无效")
			return
		}
		var links []string
		seen := map[string]bool{}
		for _, u := range req.URLs {
			u = strings.TrimSpace(u)
			if isHTTPURL(u) && !seen[u] {
				seen[u] = true
				links = append(links, u)
			}
		}
		if len(links) == 0 {
			writeErr(w, http.StatusBadRequest, "请先粘贴视频链接")
			return
		}
		if len(links) > 200 {
			links = links[:200]
		}
		ytDlp := resolveDramaDownloaderYtDlp()
		type linkResult struct {
			URL      string        `json:"url"`
			Platform videoPlatform `json:"platform"`
			Title    string        `json:"title,omitempty"`
			Count    int           `json:"count"`
			Error    string        `json:"error,omitempty"`
		}
		var (
			all      []scannedEpisode
			perLink  []linkResult
			seriesTi string
		)
		for _, link := range links {
			plat := detectVideoPlatform(link)
			title, eps, err := scanVideoLink(r.Context(), ytDlp, link)
			lr := linkResult{URL: link, Platform: plat, Title: title, Count: len(eps)}
			if err != nil {
				lr.Error = err.Error()
			}
			if seriesTi == "" && len(eps) > 1 {
				seriesTi = title
			}
			all = append(all, eps...)
			perLink = append(perLink, lr)
		}
		for i := range all {
			all[i].Index = i + 1
		}
		platform := videoPlatform{Key: "other", Label: "其他网站"}
		if len(perLink) > 0 {
			platform = perLink[0].Platform
			for _, lr := range perLink[1:] {
				if lr.Platform.Key != platform.Key {
					platform = videoPlatform{Key: "mixed", Label: "多个平台"}
					break
				}
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"platform":    platform,
			"seriesTitle": seriesTi,
			"episodes":    all,
			"links":       perLink,
			"deepScan":    ytDlp != "",
		})
	})
}
