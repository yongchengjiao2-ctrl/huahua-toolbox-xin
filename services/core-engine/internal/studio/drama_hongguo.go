package studio

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ============================================================================
// Wave 2: Real Hongguo _ROUTER_DATA Fetcher (SSRF Guarded) & 30-Day Renewal Alerts
// ============================================================================

type HongguoFetchResult struct {
	Title                string `json:"title"`
	Season               int    `json:"season"`
	SeriesID             string `json:"seriesId,omitempty"`
	EpisodeID            string `json:"episodeId,omitempty"`
	Favorites            *int64 `json:"favorites,omitempty"`
	Heat                 *int64 `json:"heat,omitempty"`
	Reservations         *int64 `json:"reservations,omitempty"`
	ReservationAvailable bool   `json:"reservationAvailable"`
	ReservationReleased  bool   `json:"reservationReleased"`
	IsPlaybackPage       bool   `json:"isPlaybackPage"`
	PrimaryError         string `json:"primaryError,omitempty"`
	ReservationError     string `json:"reservationError,omitempty"`
	ResolvedURL          string `json:"resolvedUrl,omitempty"`
	SourceTitle          string `json:"sourceTitle,omitempty"`
}

type HongguoFetchRequest struct {
	DramaID        string `json:"dramaId,omitempty"`
	Group          string `json:"group,omitempty"`
	Title          string `json:"title,omitempty"`
	Season         int    `json:"season,omitempty"`
	ShareURL       string `json:"shareUrl"`
	ReservationURL string `json:"reservationUrl,omitempty"`
	Date           string `json:"date,omitempty"`
	SaveSnapshot   bool   `json:"saveSnapshot"`
}

type DramaRenewalAlert struct {
	DramaID        string `json:"dramaId"`
	Key            string `json:"key"`
	Group          string `json:"group"`
	Title          string `json:"title"`
	Season         int    `json:"season"`
	ReleaseDate    string `json:"releaseDate,omitempty"`
	RenewalDate    string `json:"renewalDate,omitempty"`
	MonitoringDay  int    `json:"monitoringDay,omitempty"`
	DaysUntilRenew int    `json:"daysUntilRenew"`
	AlertKind      string `json:"alertKind"` // renewal | monitoring
	Severity       string `json:"severity"`  // expired | urgent | warning | info
	SeverityLabel  string `json:"severityLabel"`
	Message        string `json:"message"`
	ShareLink      string `json:"shareLink,omitempty"`
	ReservationURL string `json:"reservationUrl,omitempty"`
}

var (
	reRouterAssign      = regexp.MustCompile(`(?:window\s*\.\s*)?_ROUTER_DATA\s*=\s*\{`)
	reScriptTag         = regexp.MustCompile(`(?is)<script\b[^>]*>`)
	reAttrFnName        = regexp.MustCompile(`(?is)\bdata-fn-name\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	reAttrFnArgs        = regexp.MustCompile(`(?is)\bdata-fn-args\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	reHumanReservation  = regexp.MustCompile(`(?i)([0-9]+(?:\.[0-9]+)?)\s*(万)?\s*人预约`)
	reHongguoHeatText   = regexp.MustCompile(`红果热度值\s*([0-9]+(?:\.[0-9]+)?)\s*(万|亿)?`)
	reDigitsOnly        = regexp.MustCompile(`^[0-9]+$`)
	hongguoAllowedHosts = []string{
		"novelquickapp.com",
		"hongguoduanju.com",
		"fanqienovel.com",
		"snssdk.com",
		"toutiao.com",
		"byteimg.com",
	}
	// Test-only override hook for httptest.Server unit tests (nil in production).
	hongguoTestHTTPClient   *http.Client
	hongguoAllowTestLocalIP bool
)

func isAllowedHongguoHost(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if h == "" {
		return false
	}
	if hongguoAllowTestLocalIP && (h == "127.0.0.1" || h == "localhost") {
		return true
	}
	for _, allowed := range hongguoAllowedHosts {
		if h == allowed || strings.HasSuffix(h, "."+allowed) {
			return true
		}
	}
	return false
}

func isPrivateOrLoopbackIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	return false
}

// ValidateHongguoURL enforces strict SSRF domain allowlist & scheme checks before any outbound HTTP call.
func ValidateHongguoURL(raw string) (*url.URL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, fmt.Errorf("%w: 请填写红果剧集分享链接", ErrStudioBadInput)
	}
	if strings.ContainsAny(trimmed, " \t\r\n\x00\"'<>") {
		return nil, fmt.Errorf("%w: 链接包含非法字符", ErrStudioBadInput)
	}
	u, err := url.Parse(trimmed)
	if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return nil, fmt.Errorf("%w: 链接格式不正确，请粘贴完整的 http/https 红果分享链接", ErrStudioBadInput)
	}
	host := u.Hostname()
	if !isAllowedHongguoHost(host) {
		return nil, fmt.Errorf("%w: SSRF 防护已拦截非白名单域名 %q（仅允许 novelquickapp.com / hongguoduanju.com / fanqienovel.com 等红果官方域名）", ErrStudioForbidden, host)
	}
	if ip := net.ParseIP(host); ip != nil && !hongguoAllowTestLocalIP && isPrivateOrLoopbackIP(ip) {
		return nil, fmt.Errorf("%w: SSRF 防护已拦截内网或回环地址", ErrStudioForbidden)
	}
	return u, nil
}

func newHongguoHTTPClient() *http.Client {
	if hongguoTestHTTPClient != nil {
		return hongguoTestHTTPClient
	}
	dialer := &net.Dialer{Timeout: 8 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			if !isAllowedHongguoHost(host) {
				return nil, fmt.Errorf("SSRF 防护拦截非白名单主机: %s", host)
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			for _, ipAddr := range ips {
				if !hongguoAllowTestLocalIP && isPrivateOrLoopbackIP(ipAddr.IP) {
					return nil, fmt.Errorf("SSRF 防护拦截解析到内网 IP: %s", ipAddr.IP.String())
				}
			}
			for _, ipAddr := range ips {
				conn, dErr := dialer.DialContext(ctx, network, net.JoinHostPort(ipAddr.IP.String(), port))
				if dErr == nil {
					return conn, nil
				}
			}
			return dialer.DialContext(ctx, network, addr)
		},
	}
	return &http.Client{
		Timeout:   15 * time.Second,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 6 {
				return fmt.Errorf("重定向次数过多")
			}
			if _, err := ValidateHongguoURL(req.URL.String()); err != nil {
				return err
			}
			return nil
		},
	}
}

func extractBalancedJSONObject(src string, start int) (string, error) {
	if start < 0 || start >= len(src) || src[start] != '{' {
		return "", fmt.Errorf("剧集数据 JSON 起始位置无效")
	}
	depth := 0
	inStr := false
	escaped := false
	for i := start; i < len(src); i++ {
		c := src[i]
		if inStr {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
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
				return src[start : i+1], nil
			}
		}
	}
	return "", fmt.Errorf("剧集数据 JSON 未完整闭合")
}

func readScriptAttr(tag string, re *regexp.Regexp) string {
	m := re.FindStringSubmatch(tag)
	if len(m) < 3 {
		return ""
	}
	val := m[1]
	if val == "" {
		val = m[2]
	}
	return html.UnescapeString(val)
}

func asMap(v any) map[string]any {
	if v == nil {
		return nil
	}
	m, _ := v.(map[string]any)
	return m
}

func getNestedMap(root map[string]any, keys ...string) map[string]any {
	var cur any = root
	for _, k := range keys {
		m := asMap(cur)
		if m == nil {
			return nil
		}
		cur = m[k]
	}
	return asMap(cur)
}

func readAnyString(m map[string]any, keys ...string) string {
	if m == nil {
		return ""
	}
	for _, k := range keys {
		v, ok := m[k]
		if !ok || v == nil {
			continue
		}
		s := strings.TrimSpace(fmt.Sprint(v))
		if s != "" && s != "<nil>" {
			return s
		}
	}
	return ""
}

func readAnyInt64(m map[string]any, keys ...string) (int64, bool) {
	if m == nil {
		return 0, false
	}
	for _, k := range keys {
		v, ok := m[k]
		if !ok || v == nil {
			continue
		}
		switch n := v.(type) {
		case float64:
			return int64(math.Round(n)), true
		case int64:
			return n, true
		case int:
			return int64(n), true
		case json.Number:
			if i, err := n.Int64(); err == nil {
				return i, true
			}
			if f, err := n.Float64(); err == nil {
				return int64(math.Round(f)), true
			}
		case string:
			clean := strings.TrimSpace(n)
			if i, err := strconv.ParseInt(clean, 10, 64); err == nil {
				return i, true
			}
			if parsed, ok2 := parseMetricCount(clean); ok2 && parsed != nil {
				return *parsed, true
			}
		}
	}
	return 0, false
}

func parseHumanReservationCount(raw string) (int64, bool) {
	m := reHumanReservation.FindStringSubmatch(raw)
	if len(m) < 2 {
		return 0, false
	}
	val, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, false
	}
	if len(m) >= 3 && m[2] == "万" {
		val *= 10000
	}
	return int64(math.Round(val)), true
}

// ParseHongguoMetricsHTML faithfully mirrors original DramaMetrics.cs ParseMetricsHtml + NormalizeRouterData:
// parses window._ROUTER_DATA and Modern.js streamed <script data-fn-name="r" data-fn-args="..."> blocks.
func ParseHongguoMetricsHTML(pageHTML string, resolvedURI *url.URL) (*HongguoFetchResult, error) {
	if strings.TrimSpace(pageHTML) == "" {
		return nil, fmt.Errorf("红果分享页返回了空内容")
	}

	var root map[string]any
	if loc := reRouterAssign.FindStringIndex(pageHTML); loc != nil {
		braceIdx := strings.IndexByte(pageHTML[loc[0]:], '{')
		if braceIdx >= 0 {
			if objText, err := extractBalancedJSONObject(pageHTML, loc[0]+braceIdx); err == nil {
				_ = json.Unmarshal([]byte(objText), &root)
			}
		}
	}

	// Merge Modern.js streamed pageData promises for official Hongguo share routes only
	for _, tag := range reScriptTag.FindAllString(pageHTML, -1) {
		if readScriptAttr(tag, reAttrFnName) != "r" {
			continue
		}
		argsRaw := readScriptAttr(tag, reAttrFnArgs)
		if argsRaw == "" {
			continue
		}
		var args []any
		if err := json.Unmarshal([]byte(argsRaw), &args); err != nil || len(args) < 3 {
			continue
		}
		routeName := strings.TrimSpace(fmt.Sprint(args[0]))
		fieldName := strings.TrimSpace(fmt.Sprint(args[1]))
		if fieldName != "pageData" {
			continue
		}
		if routeName != "video-animation-share_page" && routeName != "video-detail-share_page" && routeName != "video-remind-share_page" {
			continue
		}
		if len(args) > 3 && args[3] != nil && strings.TrimSpace(fmt.Sprint(args[3])) != "" {
			continue
		}
		pageMap := asMap(args[2])
		if pageMap == nil {
			continue
		}
		if root == nil {
			root = map[string]any{}
		}
		loaders := asMap(root["loaderData"])
		if loaders == nil {
			loaders = map[string]any{}
			root["loaderData"] = loaders
		}
		loaders[routeName] = map[string]any{"pageData": pageMap}
	}

	res := &HongguoFetchResult{}
	if resolvedURI != nil {
		res.ResolvedURL = resolvedURI.String()
		q := resolvedURI.Query()
		if sid := defaultStr(q.Get("video_series_id"), q.Get("video_id")); reDigitsOnly.MatchString(sid) {
			res.SeriesID = sid
		}
		if eid := q.Get("vid"); reDigitsOnly.MatchString(eid) {
			res.EpisodeID = eid
		}
	}

	if root == nil {
		if cnt, ok := parseHumanReservationCount(pageHTML); ok {
			res.ReservationAvailable = true
			res.Reservations = &cnt
			return res, nil
		}
		return nil, fmt.Errorf("分享链接仅返回了引导页，未包含 _ROUTER_DATA 剧集数据；请在目标剧或预约页重新复制链接")
	}

	var pageData map[string]any
	for _, routeKey := range []string{"video-animation-share_page", "video-detail-share_page", "video-remind-share_page"} {
		if pd := getNestedMap(root, "loaderData", routeKey, "pageData"); pd != nil {
			pageData = pd
			break
		}
	}
	if pageData == nil {
		return nil, fmt.Errorf("分享页缺少目标剧集 pageData 节点，未采用页面推荐剧数据")
	}

	seriesData := asMap(pageData["series_data"])
	detailData := asMap(pageData["video_detail_data"])

	rawTitle := readAnyString(seriesData, "title", "series_name")
	if rawTitle == "" {
		rawTitle = readAnyString(detailData, "title", "series_name")
	}
	res.SourceTitle = rawTitle
	normTitle, parsedSeason := normalizeDramaTitleAndSeason(rawTitle, 0)
	if parsedSeason <= 0 {
		parsedSeason = 1
	}
	res.Title = normTitle
	res.Season = parsedSeason

	if sid := readAnyString(seriesData, "series_id", "seriesId"); sid != "" {
		res.SeriesID = sid
	}

	if v, ok := readAnyInt64(seriesData, "popularity", "hot_score"); ok {
		res.Heat = &v
	} else if v, ok := readAnyInt64(detailData, "popularity", "hot_score"); ok {
		res.Heat = &v
	}

	if v, ok := readAnyInt64(seriesData, "favorite_count", "collect_count", "favorites"); ok && v > 0 {
		res.Favorites = &v
	} else if v, ok := readAnyInt64(detailData, "favorite_count", "collect_count", "favorites"); ok && v > 0 {
		res.Favorites = &v
	}

	if v, ok := readAnyInt64(seriesData, "reservation_count", "reserve_count", "remind_count", "appointment_count", "subscriber_count"); ok {
		res.ReservationAvailable = true
		res.Reservations = &v
	} else if v, ok := readAnyInt64(detailData, "reservation_count", "reserve_count", "remind_count"); ok {
		res.ReservationAvailable = true
		res.Reservations = &v
	}

	if subs, ok := detailData["series_subtitles"].([]any); ok {
		for _, item := range subs {
			txt := fmt.Sprint(item)
			if cnt, okR := parseHumanReservationCount(txt); okR {
				res.ReservationAvailable = true
				res.Reservations = &cnt
			}
			if hm := reHongguoHeatText.FindStringSubmatch(txt); len(hm) >= 2 {
				if val, err := strconv.ParseFloat(hm[1], 64); err == nil {
					mult := 1.0
					if len(hm) >= 3 && hm[2] == "亿" {
						mult = 100_000_000
					} else if len(hm) >= 3 && hm[2] == "万" {
						mult = 10_000
					}
					hv := int64(math.Round(val * mult))
					res.Heat = &hv
				}
			}
		}
	}

	if strings.TrimSpace(res.Title) == "" {
		return nil, fmt.Errorf("分享页未返回目标剧名，已拒绝采纳无关推荐数据")
	}

	epInfo := asMap(detailData["series_episode_info"])
	serialCnt, hasSerial := readAnyInt64(seriesData, "serial_count")
	epCnt, hasEp := readAnyInt64(epInfo, "episode_cnt")
	res.IsPlaybackPage = readAnyString(seriesData, "play_url") != "" || (hasSerial && serialCnt > 0) || (hasEp && epCnt > 0)
	return res, nil
}

func fetchHongguoPage(ctx context.Context, rawURL string) (*HongguoFetchResult, error) {
	parsed, err := ValidateHongguoURL(rawURL)
	if err != nil {
		return nil, err
	}
	client := newHongguoHTTPClient()
	var lastErr error
	for attempt := 1; attempt <= 2; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/140.0.0.0 Safari/537.36")
		req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
		req.Header.Set("Cache-Control", "no-cache")

		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			if attempt < 2 {
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(300 * time.Millisecond):
				}
			}
			continue
		}
		bodyBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
		_ = resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			lastErr = fmt.Errorf("红果页面返回 HTTP %d", resp.StatusCode)
			continue
		}
		return ParseHongguoMetricsHTML(string(bodyBytes), resp.Request.URL)
	}
	return nil, fmt.Errorf("红果页面读取失败（已保留历史数据）: %w", lastErr)
}

// FetchHongguoMetrics fetches real public Hongguo share & reservation pages, parses _ROUTER_DATA,
// never fabricates metrics on failure, and optionally persists the verified snapshot.
func (s *DramaScope) FetchHongguoMetrics(ctx context.Context, req HongguoFetchRequest) (*HongguoFetchResult, *DramaEntry, error) {
	if !s.canCollect(req.DramaID, "") {
		return nil, nil, ErrStudioNotFound
	}
	shareURL := strings.TrimSpace(req.ShareURL)
	resvURL := strings.TrimSpace(req.ReservationURL)
	if shareURL == "" && resvURL == "" {
		return nil, nil, fmt.Errorf("%w: 请至少提供剧集红果分享链接或预约链接", ErrStudioBadInput)
	}

	// Pre-validate SSRF allowlist on all supplied URLs immediately so blocked hosts return 403 synchronously!
	if shareURL != "" {
		if _, err := ValidateHongguoURL(shareURL); err != nil {
			return nil, nil, err
		}
	}
	if resvURL != "" {
		if _, err := ValidateHongguoURL(resvURL); err != nil {
			return nil, nil, err
		}
	}

	merged := &HongguoFetchResult{}
	var primaryErr error
	if shareURL != "" {
		res, err := fetchHongguoPage(ctx, shareURL)
		if err != nil {
			primaryErr = err
			merged.PrimaryError = err.Error()
		} else {
			merged = res
		}
	}

	// 分享页只带今日热度；累计收藏在红果详情页（按 series_id 读取）
	if merged.SeriesID != "" && reDigitsOnly.MatchString(merged.SeriesID) && merged.Favorites == nil {
		if det, dErr := FetchHongguoDetailBySeriesID(ctx, merged.SeriesID); dErr == nil && det != nil {
			if det.Favorites != nil {
				merged.Favorites = det.Favorites
			}
			if merged.Heat == nil && det.Heat != nil {
				merged.Heat = det.Heat
			}
		}
	}

	if resvURL != "" {
		resvPage, err := fetchHongguoPage(ctx, resvURL)
		if err != nil {
			merged.ReservationError = "预约页读取失败：" + err.Error()
		} else {
			merged.ReservationReleased = resvPage.IsPlaybackPage
			if !resvPage.IsPlaybackPage && resvPage.ReservationAvailable && resvPage.Reservations != nil {
				merged.ReservationAvailable = true
				v := *resvPage.Reservations
				merged.Reservations = &v
			}
			if merged.Title == "" && resvPage.Title != "" {
				merged.Title = resvPage.Title
				merged.Season = resvPage.Season
			}
		}
	}

	// If neither main page nor reservation page returned any real metric, NEVER fabricate success!
	if merged.Heat == nil && merged.Favorites == nil && merged.Reservations == nil {
		errMsg := defaultStr(merged.PrimaryError, merged.ReservationError)
		if errMsg == "" && primaryErr != nil {
			errMsg = primaryErr.Error()
		}
		if errMsg == "" {
			errMsg = "未能从红果页面提取到有效热度、收藏或预约数据"
		}
		// Record last error on existing drama if provided
		if strings.TrimSpace(req.DramaID) != "" {
			s.mu.Lock()
			if d := s.data.Dramas[strings.TrimSpace(req.DramaID)]; d != nil {
				d.LastFetchError = errMsg
				now := time.Now()
				d.LastFetchedAt = &now
				_ = s.saveLocked()
			}
			s.mu.Unlock()
		}
		return merged, nil, fmt.Errorf("%s", errMsg)
	}

	var saved *DramaEntry
	if req.SaveSnapshot {
		title := defaultStr(req.Title, merged.Title)
		season := req.Season
		if season <= 0 {
			season = merged.Season
		}
		if season <= 0 {
			season = 1
		}
		normTitle, normSeason := normalizeDramaTitleAndSeason(title, season)
		if normTitle != "" {
			dateStr := defaultStr(req.Date, time.Now().Format("2006-01-02"))
			s.mu.Lock()
			entry, _ := s.upsertDramaSnapshotLocked(
				defaultStr(req.Group, "连载主力剧"),
				normTitle,
				normSeason,
				shareURL,
				dateStr,
				merged.Favorites,
				merged.Heat,
				merged.Reservations,
				!merged.ReservationAvailable,
			)
			now := time.Now()
			if resvURL != "" {
				entry.ReservationURL = resvURL
			}
			if merged.SourceTitle != "" {
				entry.SourceTitle = merged.SourceTitle
			}
			entry.LastFetchError = strings.TrimSpace(merged.PrimaryError + " " + merged.ReservationError)
			entry.LastFetchedAt = &now
			_ = s.saveLocked()
			saved = sanitizeDramaForView(entry, false)
			s.mu.Unlock()
		}
	}

	return merged, saved, nil
}

type UpdateDramaMetaInput struct {
	DramaID        string `json:"dramaId"`
	Group          string `json:"group,omitempty"`
	ShareLink      string `json:"shareLink,omitempty"`
	ReservationURL string `json:"reservationUrl,omitempty"`
	ReleaseDate    string `json:"releaseDate,omitempty"`
	RenewalDate    string `json:"renewalDate,omitempty"`
}

func (s *DramaScope) UpdateDramaMeta(in UpdateDramaMetaInput) (*DramaEntry, error) {
	id := strings.TrimSpace(in.DramaID)
	if id == "" {
		return nil, ErrStudioBadInput
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.data.Dramas[id]
	if !ok || d == nil || !s.owns(d.OwnerUserID) {
		return nil, ErrStudioNotFound
	}
	if strings.TrimSpace(in.Group) != "" {
		d.Group = strings.TrimSpace(in.Group)
	}
	if strings.TrimSpace(in.ShareLink) != "" {
		d.ShareLink = strings.TrimSpace(in.ShareLink)
	}
	if strings.TrimSpace(in.ReservationURL) != "" {
		d.ReservationURL = strings.TrimSpace(in.ReservationURL)
	}
	if strings.TrimSpace(in.ReleaseDate) != "" {
		d.ReleaseDate = strings.TrimSpace(in.ReleaseDate)
	}
	if strings.TrimSpace(in.RenewalDate) != "" {
		d.RenewalDate = strings.TrimSpace(in.RenewalDate)
	}
	d.UpdatedAt = time.Now()
	_ = s.saveLocked()
	return sanitizeDramaForView(d, false), nil
}

// ListDramaRenewalAlerts returns all dramas expiring/renewing within windowDays (default 30 days)
// plus dramas currently within their 30-day post-release monitoring window.
func (s *DramaScope) ListDramaRenewalAlerts(now time.Time, windowDays int) []DramaRenewalAlert {
	if windowDays <= 0 {
		windowDays = 30
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())

	s.mu.RLock()
	defer s.mu.RUnlock()

	var alerts []DramaRenewalAlert
	for _, d := range s.data.Dramas {
		if d == nil || !s.owns(d.OwnerUserID) {
			continue
		}
		if d == nil {
			continue
		}
		var monitoringDay int
		if d.ReleaseDate != "" {
			if rel, err := time.ParseInLocation("2006-01-02", d.ReleaseDate, now.Location()); err == nil {
				daysSince := int(today.Sub(rel).Hours()/24) + 1
				if daysSince >= 1 {
					monitoringDay = daysSince
				}
			}
		}

		// 1. Explicit copyright / ad-campaign renewal deadline alert (within <= windowDays or already expired)
		if d.RenewalDate != "" {
			if renewAt, err := time.ParseInLocation("2006-01-02", d.RenewalDate, now.Location()); err == nil {
				daysLeft := int(math.Round(renewAt.Sub(today).Hours() / 24))
				if daysLeft <= windowDays {
					sev := "warning"
					sevLabel := "30天内续期"
					msg := fmt.Sprintf("距离版权/投放续期到期还有 %d 天（%s）", daysLeft, d.RenewalDate)
					if daysLeft < 0 {
						sev = "expired"
						sevLabel = "已逾期"
						msg = fmt.Sprintf("版权/投放续期已逾期 %d 天（原定 %s），请立即续签或下架核查", -daysLeft, d.RenewalDate)
					} else if daysLeft <= 7 {
						sev = "urgent"
						sevLabel = "7天内紧急"
						msg = fmt.Sprintf("紧急：距续期到期仅剩 %d 天（%s）", daysLeft, d.RenewalDate)
					}
					alerts = append(alerts, DramaRenewalAlert{
						DramaID:        d.ID,
						Key:            d.Key,
						Group:          d.Group,
						Title:          d.Title,
						Season:         d.Season,
						ReleaseDate:    d.ReleaseDate,
						RenewalDate:    d.RenewalDate,
						MonitoringDay:  monitoringDay,
						DaysUntilRenew: daysLeft,
						AlertKind:      "renewal",
						Severity:       sev,
						SeverityLabel:  sevLabel,
						Message:        msg,
						ShareLink:      d.ShareLink,
						ReservationURL: d.ReservationURL,
					})
					continue
				}
			}
		}

		// 2. Automatic 30-day post-release monitoring window alert (matching DramaMetrics.cs IsInMonitoringWindow)
		if monitoringDay >= 1 && monitoringDay <= windowDays {
			rem := windowDays - monitoringDay
			sev := "info"
			sevLabel := "30天监测期"
			if rem <= 5 {
				sev = "warning"
				sevLabel = "监测期将满"
			}
			alerts = append(alerts, DramaRenewalAlert{
				DramaID:        d.ID,
				Key:            d.Key,
				Group:          d.Group,
				Title:          d.Title,
				Season:         d.Season,
				ReleaseDate:    d.ReleaseDate,
				RenewalDate:    d.RenewalDate,
				MonitoringDay:  monitoringDay,
				DaysUntilRenew: rem,
				AlertKind:      "monitoring",
				Severity:       sev,
				SeverityLabel:  sevLabel,
				Message:        fmt.Sprintf("上线第 %d / %d 天追踪监测中（剩余 %d 天）", monitoringDay, windowDays, rem),
				ShareLink:      d.ShareLink,
				ReservationURL: d.ReservationURL,
			})
		}
	}

	severityRank := map[string]int{"expired": 0, "urgent": 1, "warning": 2, "info": 3}
	sort.Slice(alerts, func(i, j int) bool {
		ri, rj := severityRank[alerts[i].Severity], severityRank[alerts[j].Severity]
		if ri != rj {
			return ri < rj
		}
		if alerts[i].DaysUntilRenew != alerts[j].DaysUntilRenew {
			return alerts[i].DaysUntilRenew < alerts[j].DaysUntilRenew
		}
		return alerts[i].Key < alerts[j].Key
	})
	return alerts
}
