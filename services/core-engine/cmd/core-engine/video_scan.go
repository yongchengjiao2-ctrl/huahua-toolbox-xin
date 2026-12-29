package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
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
	{"hongguo", "红果短剧", []string{"novelquickapp.com", "hongguoduanju.com"}},
	{"tiktok", "TikTok", []string{"tiktok.com"}},
	{"bilibili", "哔哩哔哩", []string{"bilibili.com", "b23.tv"}},
	{"youtube", "YouTube", []string{"youtube.com", "youtu.be"}},
	{"xiaohongshu", "小红书", []string{"xiaohongshu.com", "xhslink.com"}},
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
	UnavailableReason string  `json:"unavailableReason,omitempty"`
	Index             int     `json:"index"`
	Title             string  `json:"title"`
	URL               string  `json:"url"`
	DurationSec       float64 `json:"durationSec,omitempty"`
	Thumbnail         string  `json:"thumbnail,omitempty"`
	// Direct marks a plain media address that is saved as-is instead of going through the downloader.
	PlayURL       string `json:"playUrl,omitempty"`
	DramaPage     string `json:"dramaPage,omitempty"`
	dramaFallback []string
	MediaPlatform string `json:"mediaPlatform,omitempty"`
	Direct        bool   `json:"direct,omitempty"`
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
	u, err := url.Parse(s)
	return err == nil && u.Hostname() != "" && u.User == nil && (u.Scheme == "http" || u.Scheme == "https")
}

// scanVideoLink lists the episodes behind one link (a collection / playlist / multi-part video
// yields many; a single video yields one). TikTok can also use the legacy single-video resolver.
func scanVideoLink(ctx context.Context, ytDlp, link string) (title string, eps []scannedEpisode, err error) {
	switch detectVideoPlatform(link).Key {
	case "tiktok":
		t, e, handled, tErr := scanTikTok(ctx, link)
		if handled && (tErr == nil || errors.Is(tErr, errVideoNeedLogin) || !reTikTokVideo.MatchString(link)) {
			return t, e, tErr
		}
	case "bilibili":
		canonical, id, part := biliVideo(ctx, link)
		link = canonical
		if id != "" {
			if title, eps, err := biliParts(ctx, id, part); err == nil {
				return title, eps, nil
			}
		}
	case "douyin":
		link = douyinPlaybackLink(ctx, link)
		if title, eps, _ := douyinShare(ctx, link); len(eps) > 0 {
			return title, eps, nil
		}
	case "hongguo":
		return scanHongguo(ctx, link)
	}
	if u, err := url.Parse(link); err == nil && strings.HasSuffix(strings.ToLower(u.Path), ".mp4") {
		return "", []scannedEpisode{{URL: link, Direct: true}}, nil
	}
	title, eps, err = scanWithYtDlp(ctx, ytDlp, link)
	// A metadata failure must not block the legacy single-video resolver.
	if err != nil && detectVideoPlatform(link).Key == "tiktok" && reTikTokVideo.MatchString(link) && !errors.Is(err, errVideoNeedLogin) {
		return "", []scannedEpisode{{URL: link}}, nil
	}
	return title, eps, err
}

var ytdlpLoginHints = []string{"log in", "login", "cookies", "sign in", "private", "verify you", "captcha"}

func scanWithYtDlp(ctx context.Context, ytDlp, link string) (title string, eps []scannedEpisode, err error) {
	if ytDlp == "" {
		if detectVideoPlatform(link).Key == "tiktok" {
			return "", []scannedEpisode{{URL: link}}, nil
		}
		return "", nil, fmt.Errorf("未找到 yt-dlp 下载组件，请安装完整客户端")
	}
	plat := detectVideoPlatform(link).Key
	cctx, cancel := context.WithTimeout(ctx, 75*time.Second)
	defer cancel()
	cookieArgs, cleanup := ytdlpCookieArgs(plat)
	defer cleanup()
	args := append([]string{"--ignore-config", "--encoding", "utf-8", "--flat-playlist", "-J", "--no-warnings"}, cookieArgs...)
	args = append(args, proxyArgs(ctx)...)
	args = append(args, domesticArgs(plat)...)
	args = append(args, link)
	cmd := exec.CommandContext(cctx, ytDlp, args...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, runErr := cmd.Output()
	if runErr != nil {
		msg := strings.ToLower(stderr.String())
		if _, canLogin := loginPlatforms[plat]; canLogin {
			for _, h := range ytdlpLoginHints {
				if strings.Contains(msg, h) {
					return "", nil, needLoginErr(plat)
				}
			}
		}
		return "", nil, fmt.Errorf("这个链接暂时识别不了，请确认链接能在浏览器里正常打开")
	}
	var info ytdlpFlat
	if err := json.Unmarshal(out, &info); err != nil {
		return "", nil, fmt.Errorf("识别结果解析失败")
	}
	if len(info.Entries) == 0 && info.Type != "playlist" && info.Type != "multi_video" {
		u := info.WebpageURL
		if !isHTTPURL(u) {
			u = link
		}
		return info.Title, []scannedEpisode{{Title: info.Title, URL: u, DurationSec: info.Duration, Thumbnail: info.Thumbnail}}, nil
	}
	for _, e := range info.Entries {
		u := e.WebpageURL
		if !isHTTPURL(u) {
			u = e.URL
		}
		if !isHTTPURL(u) {
			continue
		}
		eps = append(eps, scannedEpisode{Title: e.Title, URL: u, DurationSec: e.Duration, Thumbnail: e.Thumbnail})
	}
	if len(eps) == 0 {
		return info.Title, nil, fmt.Errorf("没有找到可下载的分集，请检查播放列表和访问权限")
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
			URL       string        `json:"url"`
			Platform  videoPlatform `json:"platform"`
			Title     string        `json:"title,omitempty"`
			Count     int           `json:"count"`
			Error     string        `json:"error,omitempty"`
			ErrorCode string        `json:"errorCode,omitempty"`
			NeedLogin string        `json:"needLogin,omitempty"`
		}
		var (
			all       []scannedEpisode
			perLink   []linkResult
			seriesTi  string
			needLogin string
		)
		seenEpisode := map[string]bool{}
		for _, link := range links {
			plat := detectVideoPlatform(link)
			ctx, err := videoContext(r.Context(), mode, plat.Key)
			var title string
			var eps []scannedEpisode
			if err == nil {
				title, eps, err = scanWithWorker(ctx, mode, ytDlp, link)
			}
			lr := linkResult{URL: link, Platform: plat, Title: title, Count: len(eps)}
			if err != nil {
				lr.Error, lr.ErrorCode = err.Error(), videoFailCode(err)
				var le *videoLoginError
				if errors.As(err, &le) {
					lr.NeedLogin = le.platform
					if needLogin == "" {
						needLogin = le.platform
					}
				}
			}
			if seriesTi == "" && (len(eps) > 1 || (len(eps) == 1 && eps[0].Index > 0)) {
				seriesTi = title
			}
			for _, ep := range eps {
				if ep.Direct && domesticReferer(plat.Key) != "" {
					ep.MediaPlatform = plat.Key
				}
				key := ep.URL
				if strings.HasPrefix(ep.PlayURL, workerEpisode) {
					key += "\x00" + ep.PlayURL
				}
				if !seenEpisode[key] {
					seenEpisode[key] = true
					all = append(all, ep)
				}
			}
			perLink = append(perLink, lr)
		}
		for i := range all {
			if len(links) > 1 || all[i].Index == 0 {
				all[i].Index = i + 1
			}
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
			"needLogin":   needLogin,
		})
	})
}

var douyinVideoPath = regexp.MustCompile(`^/(?:share/)?video/([0-9]+)/?$`)
var douyinVideoID = regexp.MustCompile(`^[0-9]+$`)

// The Douyin extractor accepts /video/ID, while mobile shares redirect to
// iesdouyin.com/share/video/ID or open a video modal on the user's profile.
func douyinPlaybackLink(ctx context.Context, link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return link
	}
	if strings.EqualFold(u.Hostname(), "v.douyin.com") {
		cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		_, final, _, err := fetchVideoPage(cctx, videoHTTPClient("douyin"), "douyin", link, nil)
		if err != nil {
			return link
		}
		u = final
	}
	if m := douyinVideoPath.FindStringSubmatch(u.Path); m != nil {
		return "https://www.douyin.com/video/" + m[1]
	}
	if id := u.Query().Get("modal_id"); douyinVideoID.MatchString(id) {
		return "https://www.douyin.com/video/" + id
	}
	return link
}
