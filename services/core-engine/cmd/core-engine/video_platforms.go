package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 主流视频下载：平台账号（登录状态）+ TikTok 合集 / 红果短剧剧集识别。

// videoDataDir is set from main once the data directory is known.
var videoDataDir string

// errVideoNeedLogin marks a scan that failed because the platform wants a signed-in session.
var errVideoNeedLogin = errors.New("need login")

type videoLoginError struct {
	platform string
	msg      string
}

func (e *videoLoginError) Error() string { return e.msg }
func (e *videoLoginError) Unwrap() error { return errVideoNeedLogin }

func needLoginErr(platform string) error {
	label := videoPlatformLabel(platform)
	if videoLoginState(platform) == loginExpired {
		return &videoLoginError{platform: platform, msg: label + " 登录已过期，请重新登录后再识别剧集"}
	}
	return &videoLoginError{platform: platform, msg: label + " 需要登录后才能识别剧集，请先登录账号"}
}

// ---------------------------------------------------------------- 账号（cookies）

var loginPlatforms = map[string][]string{
	"tiktok":      {"tiktok.com"},
	"bilibili":    {"bilibili.com", "b23.tv"},
	"xiaohongshu": {"xiaohongshu.com", "xhslink.com"},
	"douyin":      {"douyin.com", "iesdouyin.com"},
	"hongguo":     {"novelquickapp.com", "hongguoduanju.com"},
}

var videoCookieMu sync.Mutex

type videoCookie struct {
	Name     string  `json:"name"`
	Value    string  `json:"value"`
	Domain   string  `json:"domain"`
	Path     string  `json:"path"`
	Expires  float64 `json:"expires"`
	Secure   bool    `json:"secure"`
	HTTPOnly bool    `json:"httpOnly"`
}

func videoCookieFile(platform string) string {
	if videoDataDir == "" {
		return ""
	}
	return filepath.Join(videoDataDir, "video-accounts", platform+".cookies.txt")
}

func cookieDomainAllowed(platform, domain string) bool {
	d := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(domain), "."))
	for _, h := range loginPlatforms[platform] {
		if d == h || strings.HasSuffix(d, "."+h) {
			return true
		}
	}
	return false
}

// writeNetscapeCookies stores cookies in the cookies.txt format the downloader understands.
func writeNetscapeCookies(platform string, cookies []videoCookie) (int, error) {
	path := videoCookieFile(platform)
	if path == "" {
		return 0, fmt.Errorf("数据目录不可用")
	}
	var b strings.Builder
	b.WriteString("# Netscape HTTP Cookie File\n")
	n := 0
	for _, c := range cookies {
		if c.Name == "" || !cookieDomainAllowed(platform, c.Domain) || strings.ContainsAny(c.Name+c.Value+c.Domain, "\t\r\n") {
			continue
		}
		// 不带点的域名只属于这一个主机，加上点会让 __Host- 这类 cookie 失效
		domain, subdomains := strings.TrimSpace(c.Domain), "FALSE"
		if strings.HasPrefix(domain, ".") {
			subdomains = "TRUE"
		}
		p := c.Path
		if p == "" {
			p = "/"
		}
		exp := int64(c.Expires)
		if exp <= 0 {
			exp = time.Now().Add(30 * 24 * time.Hour).Unix()
		}
		secure := "FALSE"
		if c.Secure {
			secure = "TRUE"
		}
		prefix := ""
		if c.HTTPOnly {
			prefix = "#HttpOnly_"
		}
		fmt.Fprintf(&b, "%s%s\t%s\t%s\t%s\t%d\t%s\t%s\n", prefix, domain, subdomains, p, secure, exp, c.Name, c.Value)
		n++
	}
	if n == 0 {
		return 0, fmt.Errorf("没有拿到这个平台的登录信息，请确认已经登录成功")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return 0, err
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		return 0, err
	}
	_ = os.Remove(rejectedLoginFile(platform))
	return n, nil
}

// parseNetscapeCookies reads a cookies.txt file (also used for a pasted export).
func parseNetscapeCookies(text string) []videoCookie {
	var out []videoCookie
	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		httpOnly := false
		if strings.HasPrefix(line, "#HttpOnly_") {
			line = strings.TrimPrefix(line, "#HttpOnly_")
			httpOnly = true
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) < 7 {
			continue
		}
		exp, _ := strconv.ParseFloat(f[4], 64)
		if strings.EqualFold(f[1], "TRUE") && !strings.HasPrefix(f[0], ".") {
			f[0] = "." + f[0]
		}
		out = append(out, videoCookie{Domain: f[0], Path: f[2], Secure: strings.EqualFold(f[3], "TRUE"), Expires: exp, Name: f[5], Value: f[6], HTTPOnly: httpOnly})
	}
	return out
}

func loadVideoCookies(platform string) []videoCookie {
	path := videoCookieFile(platform)
	if path == "" {
		return nil
	}
	videoCookieMu.Lock()
	defer videoCookieMu.Unlock()
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return parseNetscapeCookies(string(b))
}

// ytdlpCookieArgs passes a copy of the saved login to the downloader (it rewrites the file it is given).
func ytdlpCookieArgs(platform string) (args []string, cleanup func()) {
	cleanup = func() {}
	src := videoCookieFile(platform)
	if src == "" || platform == "" {
		return nil, cleanup
	}
	videoCookieMu.Lock()
	b, err := os.ReadFile(src)
	videoCookieMu.Unlock()
	if err != nil || len(b) == 0 {
		return nil, cleanup
	}
	tmp, err := os.CreateTemp("", "hh-cookies-*.txt")
	if err != nil {
		return nil, cleanup
	}
	_, _ = tmp.Write(b)
	_ = tmp.Close()
	return []string{"--cookies", tmp.Name()}, func() { _ = os.Remove(tmp.Name()) }
}

func videoAccountStatus() map[string]any {
	out := map[string]any{}
	for p := range loginPlatforms {
		state := videoLoginState(p)
		st := map[string]any{"loggedIn": state == loginValid, "state": state}
		if state != loginNone {
			if fi, err := os.Stat(videoCookieFile(p)); err == nil {
				st["updatedAt"] = fi.ModTime().Format(time.RFC3339)
			}
		}
		out[p] = st
	}
	return out
}

func registerVideoAccountRoutes(mux *http.ServeMux, mode string) {
	mux.HandleFunc("/api/v1/creation/video/accounts", func(w http.ResponseWriter, r *http.Request) {
		if mode == "server" {
			writeErr(w, http.StatusForbidden, "平台账号只保存在本机客户端")
			return
		}
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "accounts": videoAccountStatus()})
		case http.MethodPost:
			var req struct {
				Platform   string        `json:"platform"`
				Cookies    []videoCookie `json:"cookies"`
				CookiesTxt string        `json:"cookiesTxt"`
				// 「网页识别」带回的网页信息：不要求登录，也不会替换有效登录
				Visitor bool `json:"visitor"`
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "参数格式无效")
				return
			}
			if _, ok := loginPlatforms[req.Platform]; !ok {
				writeErr(w, http.StatusBadRequest, "不支持的平台")
				return
			}
			cookies := req.Cookies
			fromFile := strings.TrimSpace(req.CookiesTxt) != ""
			if fromFile {
				cookies = append(cookies, parseNetscapeCookies(req.CookiesTxt)...)
			}
			if err := checkNewLogin(req.Platform, cookies, fromFile); err != nil {
				if !req.Visitor {
					writeErr(w, http.StatusBadRequest, err.Error())
					return
				}
				if videoLoginState(req.Platform) == loginValid {
					writeJSON(w, http.StatusOK, map[string]any{"ok": true, "count": 0, "accounts": videoAccountStatus()})
					return
				}
			}
			videoCookieMu.Lock()
			n, err := writeNetscapeCookies(req.Platform, cookies)
			videoCookieMu.Unlock()
			if err != nil {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "count": n, "accounts": videoAccountStatus()})
		case http.MethodDelete:
			p := r.URL.Query().Get("platform")
			if _, ok := loginPlatforms[p]; !ok {
				writeErr(w, http.StatusBadRequest, "不支持的平台")
				return
			}
			videoCookieMu.Lock()
			_ = os.Remove(videoCookieFile(p))
			_ = os.Remove(rejectedLoginFile(p))
			videoCookieMu.Unlock()
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "accounts": videoAccountStatus()})
		default:
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	})
}

// ---------------------------------------------------------------- HTTP helpers

const videoBrowserUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36"

// videoHTTPClient is overridable in tests.
var videoHTTPClient = func(platform string) *http.Client {
	jar, _ := cookiejar.New(nil)
	for _, c := range loadVideoCookies(platform) {
		host := strings.TrimPrefix(c.Domain, ".")
		u := &url.URL{Scheme: "https", Host: host, Path: "/"}
		jar.SetCookies(u, []*http.Cookie{{Name: c.Name, Value: c.Value, Path: c.Path, Domain: c.Domain, Secure: c.Secure}})
	}
	return &http.Client{
		Timeout: 25 * time.Second,
		Jar:     jar,
		Transport: &http.Transport{
			Proxy: func(r *http.Request) (*url.URL, error) {
				if domesticReferer(platform) != "" {
					return nil, nil
				}
				return http.ProxyFromEnvironment(r)
			},
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 8 {
				return fmt.Errorf("too many redirects")
			}
			if !hostAllowedForPlatform(platform, req.URL.Hostname()) {
				return fmt.Errorf("跳转到了不支持的网站")
			}
			return nil
		},
	}
}

var videoScanHosts = map[string][]string{
	"douyin":      {"douyin.com", "iesdouyin.com"},
	"tiktok":      {"tiktok.com"},
	"bilibili":    {"bilibili.com", "b23.tv"},
	"xiaohongshu": {"xiaohongshu.com", "xhslink.com"},
	"hongguo":     {"novelquickapp.com", "hongguoduanju.com", "fanqienovel.com", "snssdk.com", "toutiao.com"},
}

func hostAllowedForPlatform(platform, host string) bool {
	h := strings.ToLower(host)
	for _, a := range videoScanHosts[platform] {
		if h == a || strings.HasSuffix(h, "."+a) {
			return true
		}
	}
	return false
}

func fetchVideoPage(ctx context.Context, client *http.Client, platform, rawURL string, headers map[string]string) (string, *url.URL, int, error) {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || !hostAllowedForPlatform(platform, u.Hostname()) {
		return "", nil, 0, fmt.Errorf("链接无效")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", nil, 0, err
	}
	req.Header.Set("User-Agent", videoBrowserUA)
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		if platform == "tiktok" {
			if len(proxyArgs(ctx)) > 0 {
				return "", nil, 0, fmt.Errorf("代理无法连接 TikTok，请在代理设置中测试出口和连接")
			}
			return "", nil, 0, fmt.Errorf("无法连接 TikTok，请点击「TikTok 代理」导入系统代理或填写代理地址")
		}
		return "", nil, 0, fmt.Errorf("打不开这个链接，请检查网络是否能访问该平台")
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	return string(b), resp.Request.URL, resp.StatusCode, nil
}

// ---------------------------------------------------------------- TikTok

var (
	reTikTokList    = regexp.MustCompile(`tiktok\.com/@([\w.-]+)/(playlist|collection)/(?:[^/?#]*-)?(\d{10,})`)
	reTikTokVideo   = regexp.MustCompile(`tiktok\.com/(?:@([\w.-]+)/)?video/(\d{10,})`)
	reTikTokMixID   = regexp.MustCompile(`"playlistId"\s*:\s*"(\d{10,})"`)
	reTikTokMixName = regexp.MustCompile(`"(?:playlistName|mixName)"\s*:\s*"((?:[^"\\]|\\.)*)"`)
)

type tiktokItem struct {
	ID     string `json:"id"`
	Desc   string `json:"desc"`
	Author struct {
		UniqueID string `json:"uniqueId"`
	} `json:"author"`
	Video struct {
		Duration float64 `json:"duration"`
		Cover    string  `json:"cover"`
	} `json:"video"`
}

func jsonUnquote(s string) string {
	var out string
	if err := json.Unmarshal([]byte(`"`+s+`"`), &out); err == nil {
		return out
	}
	return s
}

// scanTikTok resolves a TikTok link to the series (playlist / collection) it belongs to.
// ok=false means the link is a plain video or profile: let the generic downloader handle it.
func scanTikTok(ctx context.Context, link string) (title string, eps []scannedEpisode, ok bool, err error) {
	client := proxyClient(ctx, videoHTTPClient("tiktok"))
	hasLogin := videoLoginState("tiktok") == loginValid
	target := link
	low := strings.ToLower(link)
	if strings.Contains(low, "vm.tiktok.com") || strings.Contains(low, "vt.tiktok.com") || strings.Contains(low, "tiktok.com/t/") {
		_, final, _, fErr := fetchVideoPage(ctx, client, "tiktok", link, nil)
		if fErr != nil {
			return "", nil, true, fErr
		}
		target = final.String()
	}

	if u, err := url.Parse(target); err == nil {
		if m := dramaPath.FindStringSubmatch(u.Path); m != nil {
			title, eps, err = scanDramaCatalog(ctx, client, m[1], m[2])
			return title, eps, true, err
		}
	}

	listKind, listID, user := "", "", ""
	if m := reTikTokList.FindStringSubmatch(target); m != nil {
		user, listKind, listID = m[1], m[2], m[3]
		if listKind == "playlist" {
			listKind = "mix"
		}
	} else if m := reTikTokVideo.FindStringSubmatch(target); m != nil {
		page, _, status, fErr := fetchVideoPage(ctx, client, "tiktok", target, nil)
		if fErr != nil {
			return "", nil, true, fErr
		}
		if mm := reTikTokMixID.FindStringSubmatch(page); mm != nil {
			listKind, listID, user = "mix", mm[1], m[1]
			if nm := reTikTokMixName.FindStringSubmatch(page); nm != nil {
				title = jsonUnquote(nm[1])
			}
		} else if status == http.StatusForbidden || (strings.Contains(page, "loginContainer") && !hasLogin) {
			return "", nil, true, needLoginErr("tiktok")
		} else {
			return "", nil, false, nil
		}
	} else {
		return "", nil, false, nil
	}

	api := "https://www.tiktok.com/api/mix/item_list/"
	idKey := "mixId"
	if listKind == "collection" {
		api = "https://www.tiktok.com/api/collection/item_list/"
		idKey = "collectionId"
	}
	cursor := "0"
	seen := map[string]bool{}
	for page := 0; page < 40; page++ {
		q := url.Values{}
		q.Set("aid", "1988")
		q.Set("app_name", "tiktok_web")
		q.Set("device_platform", "web_pc")
		q.Set(idKey, listID)
		q.Set("count", "30")
		q.Set("cursor", cursor)
		if listKind == "collection" {
			q.Set("sourceType", "113")
		}
		body, _, status, fErr := fetchVideoPage(ctx, client, "tiktok", api+"?"+q.Encode(), map[string]string{"Referer": "https://www.tiktok.com/"})
		if fErr != nil {
			return "", nil, true, fErr
		}
		var resp struct {
			StatusCode int          `json:"statusCode"`
			ItemList   []tiktokItem `json:"itemList"`
			HasMore    any          `json:"hasMore"`
			Cursor     any          `json:"cursor"`
		}
		if status != http.StatusOK || json.Unmarshal([]byte(body), &resp) != nil || resp.StatusCode != 0 {
			if len(eps) > 0 {
				break
			}
			return "", nil, true, needLoginErr("tiktok")
		}
		for _, it := range resp.ItemList {
			if it.ID == "" || seen[it.ID] {
				continue
			}
			seen[it.ID] = true
			author := firstNonEmpty(it.Author.UniqueID, user, "_")
			eps = append(eps, scannedEpisode{
				Title:       strings.TrimSpace(it.Desc),
				URL:         "https://www.tiktok.com/@" + author + "/video/" + it.ID,
				DurationSec: it.Video.Duration,
				Thumbnail:   it.Video.Cover,
			})
		}
		more := fmt.Sprint(resp.HasMore)
		next := fmt.Sprint(resp.Cursor)
		if len(resp.ItemList) == 0 || (more != "true" && more != "1") || next == cursor || next == "" || next == "<nil>" {
			break
		}
		cursor = next
	}
	if len(eps) == 0 {
		return "", nil, true, needLoginErr("tiktok")
	}
	if title == "" {
		title = strings.TrimSpace(firstNonEmpty(user) + " 合集")
	}
	return title, eps, true, nil
}

// ---------------------------------------------------------------- 红果短剧

var (
	reVideoRouterData = regexp.MustCompile(`(?:window\s*\.\s*)?(?:_ROUTER_DATA|__INITIAL_STATE__|__DATA__)\s*=\s*\{`)
	reVideoFnArgs     = regexp.MustCompile(`(?is)\bdata-fn-args\s*=\s*"([^"]*)"`)
)

func balancedJSON(src string, start int) string {
	depth, inStr, esc := 0, false, false
	for i := start; i < len(src); i++ {
		c := src[i]
		if inStr {
			if esc {
				esc = false
			} else if c == '\\' {
				esc = true
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		switch c {
		case '"':
			inStr = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return src[start : i+1]
			}
		}
	}
	return ""
}

func pageJSONBlobs(page string) []any {
	var out []any
	add := func(raw string) {
		dec := json.NewDecoder(strings.NewReader(raw))
		dec.UseNumber()
		var v any
		if dec.Decode(&v) == nil {
			out = append(out, v)
		}
	}
	for _, loc := range reVideoRouterData.FindAllStringIndex(page, 16) {
		if s := balancedJSON(page, loc[1]-1); s != "" {
			add(s)
		}
	}
	for _, m := range reVideoFnArgs.FindAllStringSubmatch(page, -1) {
		add(html.UnescapeString(m[1]))
	}
	for _, m := range scriptData.FindAllStringSubmatch(page, 32) {
		raw := strings.TrimSpace(m[1])
		if strings.HasPrefix(raw, "%") {
			raw, _ = url.PathUnescape(raw)
		}
		add(raw)
	}
	return out
}

func mapStr(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			switch t := v.(type) {
			case string:
				if strings.TrimSpace(t) != "" {
					return strings.TrimSpace(t)
				}
			case json.Number:
				return t.String()
			case float64:
				return strconv.FormatFloat(t, 'f', -1, 64)
			}
		}
	}
	return ""
}

type hongguoEpisode struct {
	order    int
	vid      string
	title    string
	playURL  string
	cover    string
	duration float64
}

// collectHongguoEpisodes walks the page data looking for the episode list (objects with a vid).
func collectHongguoEpisodes(v any, best *[]hongguoEpisode, seriesTitle *string) {
	switch t := v.(type) {
	case map[string]any:
		for _, key := range []string{"series_data", "seriesDetail", "seriesData", "series_info"} {
			if sd, ok := t[key].(map[string]any); ok && *seriesTitle == "" {
				*seriesTitle = mapStr(sd, "series_name", "seriesName", "series_title", "title")
			}
		}
		for _, child := range t {
			collectHongguoEpisodes(child, best, seriesTitle)
		}
		if len(*best) == 0 {
			if vid := mapStr(t, "vid", "videoId", "itemId", "item_id", "video_id"); vid != "" {
				if play := publicMedia(t, 0); play != "" {
					*best = []hongguoEpisode{{order: 1, title: mapStr(t, "title", "name"), vid: vid, playURL: play}}
				}
			}
		}
	case []any:
		var eps []hongguoEpisode
		for i, el := range t {
			m, ok := el.(map[string]any)
			if !ok {
				continue
			}
			vid := mapStr(m, "vid", "video_id", "item_id", "videoId", "itemId", "episodeId", "episode_id")
			play := publicMedia(m, 0)
			if vid != "" && play == "" {
				play = mediaAddress(mapStr(m, "url"))
			}
			if play == "" {
				continue
			}
			ep := hongguoEpisode{order: i + 1, vid: vid, playURL: play, title: mapStr(m, "title", "name", "episode_title", "episodeTitle"), cover: mapStr(m, "cover", "cover_url", "thumb_url")}
			if n, err := strconv.Atoi(mapStr(m, "vid_index", "vidIndex", "episode", "episodeNumber", "episode_index", "index", "order")); err == nil && n > 0 && n <= 9999 {
				ep.order = n
			}
			ep.duration, _ = strconv.ParseFloat(mapStr(m, "duration"), 64)
			eps = append(eps, ep)
		}
		if len(eps) > len(*best) {
			*best = eps
		}
		for _, child := range t {
			collectHongguoEpisodes(child, best, seriesTitle)
		}
	}
}

func scanHongguo(ctx context.Context, link string) (string, []scannedEpisode, error) {
	client := videoHTTPClient("hongguo")
	headers := map[string]string{}
	if u, e := url.Parse(link); e == nil && strings.HasSuffix(u.Hostname(), "novelquickapp.com") {
		headers["User-Agent"] = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1"
	}
	page, _, status, err := fetchVideoPage(ctx, client, "hongguo", link, headers)
	if err != nil {
		return "", nil, err
	}
	if status == 401 || status == 403 {
		return "", nil, needLoginErr("hongguo")
	}
	if status != http.StatusOK {
		return "", nil, fmt.Errorf("红果页面打不开（%d），请重新复制分享链接", status)
	}
	var best []hongguoEpisode
	title := ""
	for _, blob := range pageJSONBlobs(page) {
		collectHongguoEpisodes(blob, &best, &title)
	}
	if len(best) == 0 {
		if m := videoTag.FindStringSubmatch(page); m != nil {
			if media := mediaAddress(m[1]); media != "" {
				best = []hongguoEpisode{{order: 1, playURL: media}}
			}
		}
	}
	if len(best) == 0 {
		return title, nil, fmt.Errorf("红果分享页没有提供可下载的视频地址，请用「网页识别」打开并播放一集")
	}
	sort.SliceStable(best, func(i, j int) bool { return best[i].order < best[j].order })
	var eps []scannedEpisode
	seen := map[int]bool{}
	for _, e := range best {
		t := e.title
		if t == "" {
			t = fmt.Sprintf("第%d集", e.order)
		}
		if seen[e.order] {
			continue
		}
		seen[e.order] = true
		eps = append(eps, scannedEpisode{Index: e.order, Title: t, URL: e.playURL, Direct: true, Thumbnail: e.cover, DurationSec: e.duration})
	}
	return title, eps, nil
}
