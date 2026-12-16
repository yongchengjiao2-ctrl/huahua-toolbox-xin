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
	"sync"
	"time"
)

// ============================================================================
// Live Multi-Platform Drama Metrics Collector (With OR Without Share Link)
// Supports: Hongguo homepage SSR + Hongguo detail SSR (seriesSocialInfo) +
//           Hongguo share page + Sogou live web snippet search + Douban info
// ============================================================================

type HongguoHotDrama struct {
	SeriesID     string   `json:"seriesId"`
	Title        string   `json:"title"`
	TabType      string   `json:"tabType"` // all | human | comic | ai
	TabName      string   `json:"tabName"`
	Rank         int      `json:"rank"`
	EpisodeCount int      `json:"episodeCount"`
	CoverURL     string   `json:"coverUrl,omitempty"`
	Categories   []string `json:"categories,omitempty"`
	Heat         *int64   `json:"heat,omitempty"`
	HeatText     string   `json:"heatText,omitempty"`
	Favorites    *int64   `json:"favorites,omitempty"`
	Likes        *int64   `json:"likes,omitempty"`
	Rating       float64  `json:"rating,omitempty"`
	RankLabel    string   `json:"rankLabel,omitempty"`
	DetailURL    string   `json:"detailUrl"`
}

type HongguoHotSnapshot struct {
	FetchedAt time.Time                    `json:"fetchedAt"`
	Sections  map[string][]HongguoHotDrama `json:"sections"` // all | human | comic | ai
	AllItems  []HongguoHotDrama            `json:"allItems"`
	Error     string                       `json:"error,omitempty"`
}

type LiveDramaCollectRequest struct {
	DramaID      string `json:"dramaId,omitempty"`
	RegistryID   string `json:"registryId,omitempty"`
	Group        string `json:"group,omitempty"`
	Title        string `json:"title"`
	Season       int    `json:"season,omitempty"`
	ShareURL     string `json:"shareUrl,omitempty"`
	Date         string `json:"date,omitempty"`
	SaveSnapshot bool   `json:"saveSnapshot"`
}

type LiveDramaCollectResult struct {
	Found          bool     `json:"found"`
	Title          string   `json:"title"`
	Season         int      `json:"season"`
	SeriesID       string   `json:"seriesId,omitempty"`
	Heat           *int64   `json:"heat,omitempty"`
	HeatText       string   `json:"heatText,omitempty"`
	PlayCount      *int64   `json:"playCount,omitempty"`
	Favorites      *int64   `json:"favorites,omitempty"`
	Likes          *int64   `json:"likes,omitempty"`
	Reservations   *int64   `json:"reservations,omitempty"`
	Rating         float64  `json:"rating,omitempty"`
	EpisodeCount   int      `json:"episodeCount,omitempty"`
	RankLabel      string   `json:"rankLabel,omitempty"`
	CoverURL       string   `json:"coverUrl,omitempty"`
	SourcePlatform string   `json:"sourcePlatform,omitempty"`
	MatchedURL     string   `json:"matchedUrl,omitempty"`
	MatchedTitle   string   `json:"matchedTitle,omitempty"`
	PlatformsTried []string `json:"platformsTried"`
	Notes          string   `json:"notes,omitempty"`
	FetchedAt      string   `json:"fetchedAt"`
}

type HomeDramaCard struct {
	Key               string `json:"key"`
	DramaID           string `json:"dramaId,omitempty"`
	RegistryID        string `json:"registryId,omitempty"`
	Title             string `json:"title"`
	Season            int    `json:"season"`
	Group             string `json:"group,omitempty"`
	Stage             string `json:"stage,omitempty"`
	StageLabel        string `json:"stageLabel,omitempty"`
	DeliveredEpisodes int    `json:"deliveredEpisodes,omitempty"`
	TotalEpisodes     int    `json:"totalEpisodes,omitempty"`
	ShareLink         string `json:"shareLink,omitempty"`
	CoverURL          string `json:"coverUrl,omitempty"`
	SeriesID          string `json:"seriesId,omitempty"`
	RankLabel         string `json:"rankLabel,omitempty"`
	SourcePlatform    string `json:"sourcePlatform,omitempty"`
	Heat              *int64 `json:"heat,omitempty"`
	PlayCount         *int64 `json:"playCount,omitempty"`
	Favorites         *int64 `json:"favorites,omitempty"`
	Likes             *int64 `json:"likes,omitempty"`
	Reservations      *int64 `json:"reservations,omitempty"`
	LatestDate        string `json:"latestDate,omitempty"`
	LastFetchedAt     string `json:"lastFetchedAt,omitempty"`
	LastFetchError    string `json:"lastFetchError,omitempty"`
	HasMetrics        bool   `json:"hasMetrics"`
}

var (
	hongguoHotCacheMu  sync.Mutex
	hongguoHotCache    *HongguoHotSnapshot
	hongguoHotCacheExp time.Time

	reHongguoDetailSeriesID = regexp.MustCompile(`hongguoduanju\.com/detail\?[^"'\\s<>]*series_id=([0-9]{10,24})`)
	reHTMLTags              = regexp.MustCompile(`(?is)<script[^>]*>.*?</script>|<style[^>]*>.*?</style>|<[^>]+>`)
	reWhitespace            = regexp.MustCompile(`\s+`)
	reSearchHeat            = regexp.MustCompile(`(?:红果)?热度(?:值|高达|突破|破|达|峰值|超|为|是)?[^0-9]{0,8}([0-9]+(?:\.[0-9]+)?)\s*(万|亿)`)
	reSearchPlay            = regexp.MustCompile(`(?:总播放量?|累计播放量?|全网播放量?|播放量?|观看量?)[^0-9]{0,8}([0-9]+(?:\.[0-9]+)?)\s*(万|亿)`)
	reSearchFav             = regexp.MustCompile(`(?:收藏量?|追剧人数?|追剧量?|收藏)[^0-9]{0,8}([0-9]+(?:\.[0-9]+)?)\s*(万|亿)`)
	reNonTitleChars         = regexp.MustCompile(`[\s《》「」【】\[\]()（）:：,，.。!！?？·\-—_~` + "`" + `'"、]+`)
)

func newPublicScraperClient(timeout time.Duration) *http.Client {
	if hongguoTestHTTPClient != nil {
		return hongguoTestHTTPClient
	}
	if timeout <= 0 {
		timeout = 12 * time.Second
	}
	dialer := &net.Dialer{Timeout: 3 * time.Second}
	tr := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			var ipv4s, ipv6s []net.IPAddr
			for _, ipAddr := range ips {
				if !hongguoAllowTestLocalIP && isPrivateOrLoopbackIP(ipAddr.IP) {
					return nil, fmt.Errorf("SSRF 防护拦截内网 IP: %s", ipAddr.IP.String())
				}
				if ipAddr.IP.To4() != nil {
					ipv4s = append(ipv4s, ipAddr)
				} else {
					ipv6s = append(ipv6s, ipAddr)
				}
			}
			ordered := append(ipv4s, ipv6s...)
			for _, ipAddr := range ordered {
				if conn, dErr := dialer.DialContext(ctx, network, net.JoinHostPort(ipAddr.IP.String(), port)); dErr == nil {
					return conn, nil
				}
			}
			return dialer.DialContext(ctx, network, addr)
		},
	}
	return &http.Client{Timeout: timeout, Transport: tr}
}

func normalizeCompareTitle(raw string) string {
	t, _ := normalizeDramaTitleAndSeason(raw, 0)
	t = reNonTitleChars.ReplaceAllString(strings.ToLower(t), "")
	return t
}

func titlesMatch(queryTitle, candidateTitle string) bool {
	q := normalizeCompareTitle(queryTitle)
	c := normalizeCompareTitle(candidateTitle)
	if q == "" || c == "" {
		return false
	}
	if q == c {
		return true
	}
	if len([]rune(q)) >= 3 && (strings.Contains(c, q) || strings.Contains(q, c)) {
		return true
	}
	return false
}

func parseScaledUnit(numStr, unit string) (int64, bool) {
	v, err := strconv.ParseFloat(strings.TrimSpace(numStr), 64)
	if err != nil || v <= 0 {
		return 0, false
	}
	switch strings.TrimSpace(unit) {
	case "亿":
		v *= 100_000_000
	case "万":
		v *= 10_000
	}
	res := int64(math.Round(v))
	if res <= 0 {
		return 0, false
	}
	return res, true
}

func fetchURLBody(ctx context.Context, client *http.Client, rawURL, userAgent string) (string, *url.URL, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", nil, err
	}
	if userAgent == "" {
		userAgent = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1"
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	req.Header.Set("Cache-Control", "no-cache")

	resp, err := client.Do(req)
	if err != nil {
		return "", nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", resp.Request.URL, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 6<<20))
	if err != nil {
		return "", resp.Request.URL, err
	}
	return string(b), resp.Request.URL, nil
}

// ParseHongguoDetailPageHTML extracts real live seriesDetail & seriesSocialInfo from hongguoduanju.com/detail?series_id=...
func ParseHongguoDetailPageHTML(pageHTML string, resolvedURL string) (*LiveDramaCollectResult, error) {
	loc := reRouterAssign.FindStringIndex(pageHTML)
	if loc == nil {
		return nil, fmt.Errorf("未在红果详情页找到 _ROUTER_DATA")
	}
	braceIdx := strings.IndexByte(pageHTML[loc[0]:], '{')
	if braceIdx < 0 {
		return nil, fmt.Errorf("红果详情页 JSON 结构无效")
	}
	objText, err := extractBalancedJSONObject(pageHTML, loc[0]+braceIdx)
	if err != nil {
		return nil, err
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(objText), &root); err != nil {
		return nil, err
	}
	dp := getNestedMap(root, "loaderData", "detail_page")
	if dp == nil {
		return nil, fmt.Errorf("红果详情页缺少 detail_page 数据")
	}
	sd := asMap(dp["seriesDetail"])
	social := asMap(dp["seriesSocialInfo"])
	if sd == nil && social == nil {
		return nil, fmt.Errorf("红果详情页未返回剧集数据")
	}

	res := &LiveDramaCollectResult{
		Found:          true,
		SourcePlatform: "红果短剧",
		MatchedURL:     resolvedURL,
		FetchedAt:      time.Now().Format(time.RFC3339),
		PlatformsTried: []string{"红果短剧"},
	}
	if sd != nil {
		res.SeriesID = readAnyString(sd, "series_id", "seriesId")
		rawTitle := readAnyString(sd, "series_name", "series_title", "title")
		res.MatchedTitle = rawTitle
		normT, normS := normalizeDramaTitleAndSeason(rawTitle, 0)
		if normS <= 0 {
			normS = 1
		}
		res.Title = normT
		res.Season = normS
		res.CoverURL = readAnyString(sd, "series_cover", "cover_url")
		if ep, ok := readAnyInt64(sd, "episode_cnt", "serial_count"); ok && ep > 0 {
			res.EpisodeCount = int(ep)
		}
	}
	if social != nil {
		res.RankLabel = readAnyString(social, "rank_label")
		if rVal, ok := social["rating"].(float64); ok && rVal > 0 {
			res.Rating = math.Round(rVal*10) / 10
		}
		if fav, ok := readAnyInt64(social, "series_favorite_count", "favorite_count"); ok && fav > 0 {
			res.Favorites = &fav
		}
		if likes, ok := readAnyInt64(social, "series_like_count", "like_count"); ok && likes > 0 {
			res.Likes = &likes
		}
		if hotMap := asMap(social["hot_score_data"]); hotMap != nil {
			res.HeatText = readAnyString(hotMap, "text")
			if hs, ok := readAnyInt64(hotMap, "score"); ok && hs > 0 {
				res.Heat = &hs
			}
		}
		if res.Heat == nil {
			if hs, ok := readAnyInt64(social, "hot_score", "popularity"); ok && hs > 0 {
				res.Heat = &hs
			}
		}
	}
	if res.Heat == nil && res.Favorites == nil && res.Likes == nil && res.SeriesID == "" {
		return nil, fmt.Errorf("红果详情页未包含有效热度或收藏数据")
	}
	return res, nil
}

// FetchHongguoDetailBySeriesID fetches live metrics for a specific Hongguo series_id.
func FetchHongguoDetailBySeriesID(ctx context.Context, seriesID string) (*LiveDramaCollectResult, error) {
	sid := strings.TrimSpace(seriesID)
	if !reDigitsOnly.MatchString(sid) {
		return nil, fmt.Errorf("无效的红果 series_id: %s", sid)
	}
	target := "https://www.hongguoduanju.com/detail?series_id=" + url.QueryEscape(sid)
	client := newPublicScraperClient(22 * time.Second)
	var lastErr error
	for attempt := 1; attempt <= 2; attempt++ {
		body, finalURL, err := fetchURLBody(ctx, client, target, "")
		if err != nil {
			lastErr = err
			if attempt < 2 {
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(250 * time.Millisecond):
				}
			}
			continue
		}
		uStr := target
		if finalURL != nil {
			uStr = finalURL.String()
		}
		res, pErr := ParseHongguoDetailPageHTML(body, uStr)
		if pErr == nil {
			return res, nil
		}
		lastErr = pErr
	}
	return nil, lastErr
}

// FetchHongguoHotRankings scrapes real live hot ranking lists from https://www.hongguoduanju.com/
// and enriches top items with real social metrics (heat, favorites, likes, rank_label).
func FetchHongguoHotRankings(ctx context.Context, forceRefresh bool) (*HongguoHotSnapshot, error) {
	hongguoHotCacheMu.Lock()
	if !forceRefresh && hongguoHotCache != nil && time.Now().Before(hongguoHotCacheExp) {
		snap := hongguoHotCache
		hongguoHotCacheMu.Unlock()
		return snap, nil
	}
	hongguoHotCacheMu.Unlock()

	client := newPublicScraperClient(12 * time.Second)
	body, _, err := fetchURLBody(ctx, client, "https://www.hongguoduanju.com/", "")
	if err != nil {
		return nil, fmt.Errorf("红果热榜抓取失败: %w", err)
	}
	loc := reRouterAssign.FindStringIndex(body)
	if loc == nil {
		return nil, fmt.Errorf("红果首页未找到 _ROUTER_DATA")
	}
	braceIdx := strings.IndexByte(body[loc[0]:], '{')
	if braceIdx < 0 {
		return nil, fmt.Errorf("红果首页 JSON 格式无效")
	}
	objText, err := extractBalancedJSONObject(body, loc[0]+braceIdx)
	if err != nil {
		return nil, err
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(objText), &root); err != nil {
		return nil, err
	}
	page := getNestedMap(root, "loaderData", "page")
	if page == nil {
		return nil, fmt.Errorf("红果首页缺少 page 数据")
	}

	sections := map[string][]HongguoHotDrama{
		"all":   {},
		"human": {},
		"comic": {},
		"ai":    {},
	}
	seenByTab := map[string]map[string]bool{}
	seenAll := map[string]bool{}
	var allItems []HongguoHotDrama

	if rawSections, ok := page["homeSections"].([]any); ok {
		for _, rs := range rawSections {
			sm := asMap(rs)
			if sm == nil {
				continue
			}
			tabType := defaultStr(readAnyString(sm, "tab_type"), "all")
			tabName := defaultStr(readAnyString(sm, "tab_name"), "热播短剧")
			if seenByTab[tabType] == nil {
				seenByTab[tabType] = map[string]bool{}
			}
			vlist, _ := sm["video_list"].([]any)
			for idx, rv := range vlist {
				vm := asMap(rv)
				if vm == nil {
					continue
				}
				sid := readAnyString(vm, "series_id")
				title := readAnyString(vm, "series_title", "series_name", "title")
				if sid == "" || title == "" || seenByTab[tabType][sid] {
					continue
				}
				seenByTab[tabType][sid] = true
				rank := idx + 1
				if r64, okR := readAnyInt64(vm, "rank"); okR && r64 > 0 {
					rank = int(r64)
				}
				epCnt := 0
				if e64, okE := readAnyInt64(vm, "episode_cnt"); okE && e64 > 0 {
					epCnt = int(e64)
				}
				var cats []string
				if rawCats, okC := vm["category_list"].([]any); okC {
					for _, rc := range rawCats {
						if cm := asMap(rc); cm != nil {
							if cn := readAnyString(cm, "name", "category_name"); cn != "" {
								cats = append(cats, cn)
							}
						} else if s := strings.TrimSpace(fmt.Sprint(rc)); s != "" && s != "<nil>" {
							cats = append(cats, s)
						}
					}
				}
				item := HongguoHotDrama{
					SeriesID:     sid,
					Title:        title,
					TabType:      tabType,
					TabName:      tabName,
					Rank:         rank,
					EpisodeCount: epCnt,
					CoverURL:     readAnyString(vm, "series_cover"),
					Categories:   cats,
					DetailURL:    "https://www.hongguoduanju.com/detail?series_id=" + sid,
				}
				sections[tabType] = append(sections[tabType], item)
				if !seenAll[sid] {
					seenAll[sid] = true
					allItems = append(allItems, item)
				}
			}
		}
	}

	// Also append banner dramas into allItems lookup pool so title searches match banner hits too!
	for _, bKey := range []string{"bannerList", "mBannerList"} {
		if rawB, ok := page[bKey].([]any); ok {
			for _, rb := range rawB {
				bm := asMap(rb)
				if bm == nil {
					continue
				}
				sid := readAnyString(bm, "series_id")
				title := readAnyString(bm, "series_name", "series_title")
				if sid == "" || title == "" || seenAll[sid] {
					continue
				}
				seenAll[sid] = true
				allItems = append(allItems, HongguoHotDrama{
					SeriesID:  sid,
					Title:     title,
					TabType:   "banner",
					TabName:   "红果焦点推荐",
					CoverURL:  readAnyString(bm, "background_cover", "background_cover_pc"),
					DetailURL: "https://www.hongguoduanju.com/detail?series_id=" + sid,
				})
			}
		}
	}

	// Enrich top 5 dramas in each primary tab (concurrency-limited, fast ~1.5s total) with real detail social metrics!
	type enrichTarget struct {
		tab string
		idx int
		sid string
	}
	uniqueSIDs := map[string]bool{}
	var toFetch []string
	for _, tab := range []string{"all", "human", "comic", "ai"} {
		list := sections[tab]
		limit := len(list)
		if limit > 5 {
			limit = 5
		}
		for i := 0; i < limit; i++ {
			sid := list[i].SeriesID
			if !uniqueSIDs[sid] {
				uniqueSIDs[sid] = true
				toFetch = append(toFetch, sid)
			}
		}
	}

	detailMap := map[string]*LiveDramaCollectResult{}
	var dmMu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	detailCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	for _, sid := range toFetch {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if det, dErr := FetchHongguoDetailBySeriesID(detailCtx, id); dErr == nil && det != nil {
				dmMu.Lock()
				detailMap[id] = det
				dmMu.Unlock()
			}
		}(sid)
	}
	wg.Wait()

	for tab, list := range sections {
		for i := range list {
			if det := detailMap[list[i].SeriesID]; det != nil {
				list[i].Heat = det.Heat
				list[i].HeatText = det.HeatText
				list[i].Favorites = det.Favorites
				list[i].Likes = det.Likes
				list[i].Rating = det.Rating
				list[i].RankLabel = det.RankLabel
				if list[i].CoverURL == "" {
					list[i].CoverURL = det.CoverURL
				}
			}
		}
		sections[tab] = list
	}
	for i := range allItems {
		if det := detailMap[allItems[i].SeriesID]; det != nil {
			allItems[i].Heat = det.Heat
			allItems[i].HeatText = det.HeatText
			allItems[i].Favorites = det.Favorites
			allItems[i].Likes = det.Likes
			allItems[i].Rating = det.Rating
			allItems[i].RankLabel = det.RankLabel
		}
	}

	snap := &HongguoHotSnapshot{
		FetchedAt: time.Now(),
		Sections:  sections,
		AllItems:  allItems,
	}
	hongguoHotCacheMu.Lock()
	hongguoHotCache = snap
	hongguoHotCacheExp = time.Now().Add(10 * time.Minute)
	hongguoHotCacheMu.Unlock()
	return snap, nil
}

var (
	sogouThrottleMu  sync.Mutex
	sogouLastRequest time.Time
)

// searchSogouDramaMetrics queries Sogou web search for real reported heat / play count / Hongguo series_id
// for any drama title (even without a share link!).
func searchSogouDramaMetrics(ctx context.Context, title string) (seriesID string, heat, playCount, favs *int64, sourceURL string, err error) {
	sogouThrottleMu.Lock()
	if wait := 380*time.Millisecond - time.Since(sogouLastRequest); wait > 0 {
		select {
		case <-ctx.Done():
			sogouThrottleMu.Unlock()
			return "", nil, nil, nil, "", ctx.Err()
		case <-time.After(wait):
		}
	}
	sogouLastRequest = time.Now()
	sogouThrottleMu.Unlock()

	client := newPublicScraperClient(10 * time.Second)
	ua := "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

	query := url.QueryEscape(strings.TrimSpace(title) + " 红果 热度 播放量")
	searchURL := "https://www.sogou.com/web?query=" + query
	rawHTML, _, fetchErr := fetchURLBody(ctx, client, searchURL, ua)
	if fetchErr != nil {
		return "", nil, nil, nil, "", fetchErr
	}

	// 1. Check if Sogou returned a direct hongguoduanju.com/detail?series_id=... link
	if m := reHongguoDetailSeriesID.FindStringSubmatch(rawHTML); len(m) == 2 {
		seriesID = m[1]
	}

	// 2. Strip HTML tags to clean plain text and search near occurrences of the drama title
	cleanText := html.UnescapeString(reHTMLTags.ReplaceAllString(rawHTML, " "))
	cleanText = reWhitespace.ReplaceAllString(cleanText, " ")

	// Collect candidate values from text windows near the title (or whole page if title appears in page)
	coreTitle := strings.TrimSpace(title)
	if len([]rune(coreTitle)) > 8 {
		coreTitle = string([]rune(coreTitle)[:8])
	}
	if !strings.Contains(cleanText, coreTitle) && seriesID == "" {
		return "", nil, nil, nil, searchURL, nil
	}

	// Extract verified heat / playCount / favorites with explicit 万/亿 units (prevents matching years/episode numbers)
	var maxHeat, maxPlay, maxFav int64
	for _, m := range reSearchHeat.FindAllStringSubmatch(cleanText, 12) {
		if len(m) >= 3 {
			if val, ok := parseScaledUnit(m[1], m[2]); ok && val >= 50_000 && val <= 500_000_000 {
				if val > maxHeat {
					maxHeat = val
				}
			}
		}
	}
	for _, m := range reSearchPlay.FindAllStringSubmatch(cleanText, 12) {
		if len(m) >= 3 {
			if val, ok := parseScaledUnit(m[1], m[2]); ok && val >= 100_000 {
				if val > maxPlay {
					maxPlay = val
				}
			}
		}
	}
	for _, m := range reSearchFav.FindAllStringSubmatch(cleanText, 12) {
		if len(m) >= 3 {
			if val, ok := parseScaledUnit(m[1], m[2]); ok && val >= 10_000 && val <= 500_000_000 {
				if val > maxFav {
					maxFav = val
				}
			}
		}
	}
	if maxHeat > 0 {
		h := maxHeat
		heat = &h
	}
	if maxPlay > 0 {
		p := maxPlay
		playCount = &p
	}
	if maxFav > 0 {
		f := maxFav
		favs = &f
	}
	return seriesID, heat, playCount, favs, searchURL, nil
}

func fetchDoubanSuggestCover(ctx context.Context, title string) (coverURL, pageURL string) {
	client := newPublicScraperClient(6 * time.Second)
	u := "https://movie.douban.com/j/subject_suggest?q=" + url.QueryEscape(strings.TrimSpace(title))
	body, _, err := fetchURLBody(ctx, client, u, "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/131.0.0.0 Safari/537.36")
	if err != nil {
		return "", ""
	}
	var items []struct {
		Title string `json:"title"`
		Img   string `json:"img"`
		URL   string `json:"url"`
	}
	if json.Unmarshal([]byte(body), &items) != nil {
		return "", ""
	}
	for _, it := range items {
		if titlesMatch(title, it.Title) {
			return strings.TrimSpace(it.Img), strings.TrimSpace(it.URL)
		}
	}
	return "", ""
}

// SearchAndCollectDramaMetrics collects REAL live drama metrics from Hongguo & web search
// regardless of whether a share link was supplied. Persists verified snapshot when SaveSnapshot is true.
func (s *DramaScope) SearchAndCollectDramaMetrics(ctx context.Context, req LiveDramaCollectRequest) (*LiveDramaCollectResult, *DramaEntry, error) {
	if !s.canCollect(req.DramaID, req.RegistryID) {
		return nil, nil, ErrStudioNotFound
	}
	rawTitle := strings.TrimSpace(req.Title)
	shareURL := strings.TrimSpace(req.ShareURL)

	// Look up existing drama/registry item if ID was passed
	if (rawTitle == "" || shareURL == "") && (strings.TrimSpace(req.DramaID) != "" || strings.TrimSpace(req.RegistryID) != "") {
		s.mu.RLock()
		if d := s.data.Dramas[strings.TrimSpace(req.DramaID)]; d != nil {
			if rawTitle == "" {
				rawTitle = d.Title
			}
			if req.Season <= 0 {
				req.Season = d.Season
			}
			if shareURL == "" {
				shareURL = d.ShareLink
			}
			if req.Group == "" {
				req.Group = d.Group
			}
		}
		if reg := s.data.RegistryItems[strings.TrimSpace(req.RegistryID)]; reg != nil {
			if rawTitle == "" {
				rawTitle = reg.Title
			}
			if req.Season <= 0 {
				req.Season = reg.Season
			}
		}
		s.mu.RUnlock()
	}

	normTitle, normSeason := normalizeDramaTitleAndSeason(rawTitle, req.Season)
	if normSeason <= 0 {
		normSeason = 1
	}
	if normTitle == "" && shareURL == "" {
		return nil, nil, fmt.Errorf("%w: 请提供剧集名称或红果链接", ErrStudioBadInput)
	}

	res := &LiveDramaCollectResult{
		Title:          normTitle,
		Season:         normSeason,
		FetchedAt:      time.Now().Format(time.RFC3339),
		PlatformsTried: []string{},
	}

	// 1. Direct link path (supports both hongguoduanju.com/detail?series_id=... AND novelquickapp.com share links)
	if shareURL != "" {
		res.PlatformsTried = append(res.PlatformsTried, "直连链接")
		if u, uErr := url.Parse(shareURL); uErr == nil && u != nil {
			q := u.Query()
			sid := defaultStr(q.Get("series_id"), q.Get("video_series_id"))
			if strings.Contains(strings.ToLower(u.Hostname()), "hongguoduanju.com") && reDigitsOnly.MatchString(sid) {
				if det, dErr := FetchHongguoDetailBySeriesID(ctx, sid); dErr == nil && det != nil {
					mergeLiveResult(res, det)
				}
			} else if _, vErr := ValidateHongguoURL(shareURL); vErr == nil {
				hg, hErr := fetchHongguoPage(ctx, shareURL)
				if hErr == nil && hg != nil {
					res.Found = true
					res.SourcePlatform = "红果短剧"
					res.MatchedURL = defaultStr(hg.ResolvedURL, shareURL)
					res.SeriesID = defaultStr(hg.SeriesID, res.SeriesID)
					if hg.Heat != nil {
						res.Heat = hg.Heat
					}
					if hg.Favorites != nil {
						res.Favorites = hg.Favorites
					}
					if hg.Reservations != nil {
						res.Reservations = hg.Reservations
					}
					if res.Title == "" && hg.Title != "" {
						res.Title = hg.Title
						res.Season = hg.Season
					}
				}
				if hg != nil && hg.SeriesID != "" {
					sid = defaultStr(sid, hg.SeriesID)
				}
				if sid != "" && reDigitsOnly.MatchString(sid) && (res.Heat == nil || res.Favorites == nil) {
					if det, dErr := FetchHongguoDetailBySeriesID(ctx, sid); dErr == nil && det != nil {
						mergeLiveResult(res, det)
					}
				}
			}
		}
	}

	// 2. Title-only / enrichment path: match live Hongguo hot homepage & banners!
	if normTitle != "" && (res.Heat == nil || res.SeriesID == "") {
		res.PlatformsTried = append(res.PlatformsTried, "红果短剧榜单")
		if hotSnap, err := FetchHongguoHotRankings(ctx, false); err == nil && hotSnap != nil {
			for _, item := range hotSnap.AllItems {
				if titlesMatch(normTitle, item.Title) {
					res.SeriesID = defaultStr(res.SeriesID, item.SeriesID)
					res.CoverURL = defaultStr(res.CoverURL, item.CoverURL)
					res.MatchedTitle = defaultStr(res.MatchedTitle, item.Title)
					res.MatchedURL = defaultStr(res.MatchedURL, item.DetailURL)
					if item.Heat != nil || item.Favorites != nil {
						res.Found = true
						res.SourcePlatform = "红果短剧"
						if res.Heat == nil {
							res.Heat = item.Heat
							res.HeatText = item.HeatText
						}
						if res.Favorites == nil {
							res.Favorites = item.Favorites
						}
						if res.Likes == nil {
							res.Likes = item.Likes
						}
						if res.RankLabel == "" {
							res.RankLabel = item.RankLabel
						}
						if res.EpisodeCount == 0 {
							res.EpisodeCount = item.EpisodeCount
						}
					} else if det, dErr := FetchHongguoDetailBySeriesID(ctx, item.SeriesID); dErr == nil && det != nil {
						mergeLiveResult(res, det)
					}
					break
				}
			}
		}
	}

	// 3. Multi-platform web search (Sogou): finds real playCount (播放量) + heat (热度) + Hongguo detail link for dramas NOT currently in top 36!
	if normTitle != "" && (res.PlayCount == nil || res.Heat == nil) {
		res.PlatformsTried = append(res.PlatformsTried, "全网短剧数据检索")
		sid, sHeat, sPlay, sFav, sURL, sErr := searchSogouDramaMetrics(ctx, normTitle)
		if sErr == nil {
			if sid != "" && res.SeriesID == "" {
				if det, dErr := FetchHongguoDetailBySeriesID(ctx, sid); dErr == nil && det != nil {
					mergeLiveResult(res, det)
				}
			}
			if res.Heat == nil && sHeat != nil {
				res.Heat = sHeat
				res.Found = true
			}
			if res.PlayCount == nil && sPlay != nil {
				res.PlayCount = sPlay
				res.Found = true
			}
			if res.Favorites == nil && sFav != nil {
				res.Favorites = sFav
				res.Found = true
			}
			if res.SourcePlatform == "" && (sHeat != nil || sPlay != nil || sFav != nil) {
				res.SourcePlatform = "红果/全网检索"
				res.MatchedURL = defaultStr(res.MatchedURL, sURL)
			} else if res.SourcePlatform == "红果短剧" && sPlay != nil {
				res.SourcePlatform = "红果短剧 + 全网播放"
			}
		}
	}

	// 4. Optional Douban cover enrichment if no cover yet
	if normTitle != "" && res.CoverURL == "" {
		if cov, _ := fetchDoubanSuggestCover(ctx, normTitle); cov != "" {
			res.CoverURL = cov
		}
	}

	if res.Heat != nil && res.HeatText == "" {
		res.HeatText = formatChineseMetric(*res.Heat) + "热度"
	}
	if !res.Found {
		res.Notes = "已在红果榜单与全网公开渠道检索，暂未公开披露该剧实时热度/播放量（可补充红果分享链接提升匹配精度）"
	}

	var saved *DramaEntry
	if req.SaveSnapshot && normTitle != "" {
		dateStr := defaultStr(req.Date, time.Now().Format("2006-01-02"))
		now := time.Now()
		s.mu.Lock()
		entry, _ := s.upsertDramaSnapshotLocked(
			defaultStr(req.Group, "我做过的剧"),
			normTitle,
			normSeason,
			defaultStr(shareURL, res.MatchedURL),
			dateStr,
			res.Favorites,
			res.Heat,
			res.Reservations,
			false,
		)
		if res.CoverURL != "" {
			entry.CoverURL = res.CoverURL
		}
		if res.SeriesID != "" {
			entry.SeriesID = res.SeriesID
		}
		if res.SourcePlatform != "" {
			entry.SourcePlatform = res.SourcePlatform
		}
		if res.RankLabel != "" {
			entry.RankLabel = res.RankLabel
		}
		if res.MatchedTitle != "" {
			entry.SourceTitle = res.MatchedTitle
		}
		entry.LastFetchedAt = &now
		if res.Found {
			entry.LastFetchError = ""
		} else {
			entry.LastFetchError = res.Notes
		}
		// Attach verified PlayCount / Likes / SourcePlatform onto today's snapshot
		for _, snap := range entry.Snapshots {
			if snap.Date == dateStr {
				if res.PlayCount != nil {
					pv := *res.PlayCount
					snap.PlayCount = &pv
					snap.PlayCountVerified = true
				}
				if res.Likes != nil {
					lv := *res.Likes
					snap.Likes = &lv
				}
				if res.RankLabel != "" {
					snap.RankLabel = res.RankLabel
				}
				if res.SourcePlatform != "" {
					snap.SourcePlatform = res.SourcePlatform
				}
				if res.MatchedURL != "" {
					snap.MatchedURL = res.MatchedURL
				}
				snap.UpdatedAt = now
				break
			}
		}
		_ = s.saveLocked()
		saved = sanitizeDramaForView(entry, false)
		s.mu.Unlock()
	}

	return res, saved, nil
}

func mergeLiveResult(dst, src *LiveDramaCollectResult) {
	if dst == nil || src == nil {
		return
	}
	if src.Found {
		dst.Found = true
	}
	if dst.SeriesID == "" {
		dst.SeriesID = src.SeriesID
	}
	if dst.Title == "" {
		dst.Title = src.Title
		dst.Season = src.Season
	}
	if dst.MatchedTitle == "" {
		dst.MatchedTitle = src.MatchedTitle
	}
	if dst.MatchedURL == "" {
		dst.MatchedURL = src.MatchedURL
	}
	if dst.CoverURL == "" {
		dst.CoverURL = src.CoverURL
	}
	if dst.SourcePlatform == "" {
		dst.SourcePlatform = src.SourcePlatform
	}
	if dst.RankLabel == "" {
		dst.RankLabel = src.RankLabel
	}
	if dst.Heat == nil && src.Heat != nil {
		v := *src.Heat
		dst.Heat = &v
		dst.HeatText = src.HeatText
	}
	if dst.Favorites == nil && src.Favorites != nil {
		v := *src.Favorites
		dst.Favorites = &v
	}
	if dst.Likes == nil && src.Likes != nil {
		v := *src.Likes
		dst.Likes = &v
	}
	if dst.PlayCount == nil && src.PlayCount != nil {
		v := *src.PlayCount
		dst.PlayCount = &v
	}
	if dst.Rating == 0 && src.Rating > 0 {
		dst.Rating = src.Rating
	}
	if dst.EpisodeCount == 0 && src.EpisodeCount > 0 {
		dst.EpisodeCount = src.EpisodeCount
	}
}

func formatChineseMetric(v int64) string {
	if v >= 100_000_000 {
		return fmt.Sprintf("%.2f亿", float64(v)/100_000_000.0)
	}
	if v >= 10_000 {
		return fmt.Sprintf("%.1f万", float64(v)/10_000.0)
	}
	return strconv.FormatInt(v, 10)
}

// CollectAllRegisteredDramas iterates over EVERY drama registered in drama-registry & drama-metrics
// and runs real live scraping (with or without links) in bounded concurrency.
func (s *DramaScope) CollectAllRegisteredDramas(ctx context.Context) ([]*LiveDramaCollectResult, int) {
	cards := s.ListUnifiedMyDramas()
	if len(cards) == 0 {
		return []*LiveDramaCollectResult{}, 0
	}

	results := make([]*LiveDramaCollectResult, len(cards))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 3)
	matched := 0
	var mu sync.Mutex

	for i, c := range cards {
		wg.Add(1)
		go func(idx int, card HomeDramaCard) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			r, _, err := s.SearchAndCollectDramaMetrics(ctx, LiveDramaCollectRequest{
				DramaID:      card.DramaID,
				RegistryID:   card.RegistryID,
				Group:        card.Group,
				Title:        card.Title,
				Season:       card.Season,
				ShareURL:     card.ShareLink,
				SaveSnapshot: true,
			})
			if err != nil {
				r = &LiveDramaCollectResult{
					Found:  false,
					Title:  card.Title,
					Season: card.Season,
					Notes:  err.Error(),
				}
			}
			mu.Lock()
			results[idx] = r
			if r != nil && r.Found {
				matched++
			}
			mu.Unlock()
		}(i, c)
	}
	wg.Wait()
	return results, matched
}

// ListUnifiedMyDramas merges dramas from both DramaMetrics and DramaRegistry into a single Home-ready list.
func (s *DramaScope) ListUnifiedMyDramas() []HomeDramaCard {
	s.mu.RLock()
	defer s.mu.RUnlock()

	byKey := map[string]*HomeDramaCard{}

	// 1. Seed from DramaMetrics entries
	for _, d := range s.data.Dramas {
		if d == nil || !s.owns(d.OwnerUserID) {
			continue
		}
		if d == nil || isSyntheticDemoDramaEntry(d) {
			continue
		}
		san := sanitizeDramaForView(d, false)
		card := &HomeDramaCard{
			Key:            san.Key,
			DramaID:        san.ID,
			Title:          san.Title,
			Season:         san.Season,
			Group:          san.Group,
			ShareLink:      san.ShareLink,
			CoverURL:       san.CoverURL,
			SeriesID:       san.SeriesID,
			RankLabel:      san.RankLabel,
			SourcePlatform: san.SourcePlatform,
			LastFetchError: san.LastFetchError,
		}
		if san.LastFetchedAt != nil {
			card.LastFetchedAt = san.LastFetchedAt.Format(time.RFC3339)
		}
		if len(san.Snapshots) > 0 {
			latest := san.Snapshots[len(san.Snapshots)-1]
			card.LatestDate = latest.Date
			card.Heat = latest.Heat
			card.PlayCount = latest.PlayCount
			card.Favorites = latest.Favorites
			card.Likes = latest.Likes
			card.Reservations = latest.Reservations
			if card.RankLabel == "" {
				card.RankLabel = latest.RankLabel
			}
			if card.SourcePlatform == "" {
				card.SourcePlatform = latest.SourcePlatform
			}
			card.HasMetrics = latest.Heat != nil || latest.PlayCount != nil || latest.Favorites != nil || latest.Likes != nil
		}
		byKey[card.Key] = card
	}

	// 2. Merge DramaRegistry entries (so any drama registered in the toolbox appears immediately on Home!)
	for _, reg := range s.data.RegistryItems {
		if reg == nil || !s.owns(reg.OwnerUserID) {
			continue
		}
		if reg == nil {
			continue
		}
		normTitle, normSeason := normalizeDramaTitleAndSeason(reg.Title, reg.Season)
		if normSeason <= 0 {
			normSeason = 1
		}
		key := canonicalDramaKey(normTitle, normSeason)
		card, ok := byKey[key]
		if !ok {
			card = &HomeDramaCard{
				Key:    key,
				Title:  normTitle,
				Season: normSeason,
				Group:  "台账登记剧集",
			}
			byKey[key] = card
		}
		card.RegistryID = reg.ID
		card.Stage = normalizeStage(reg.Stage)
		card.StageLabel = stageLabelOf(card.Stage)
		card.DeliveredEpisodes = reg.DeliveredEpisodes
		card.TotalEpisodes = reg.TotalEpisodes
	}

	out := make([]HomeDramaCard, 0, len(byKey))
	for _, c := range byKey {
		out = append(out, *c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].HasMetrics != out[j].HasMetrics {
			return out[i].HasMetrics
		}
		var hi, hj int64
		if out[i].Heat != nil {
			hi = *out[i].Heat
		}
		if out[j].Heat != nil {
			hj = *out[j].Heat
		}
		if hi != hj {
			return hi > hj
		}
		return out[i].Title < out[j].Title
	})
	return out
}

// BuildHomeDashboard returns the focused daily cockpit payload for Home:
//   - myDramas: every drama registered in Huahua Toolbox with its real live metrics
//   - todayTasks: today's daily work checklist & pending summary
//   - recentMemos: pinned + most recent memos as reminders
//   - renewalAlerts: upcoming 30-day renewal/monitoring alerts
func (s *Service) BuildHomeDashboard(actor Actor) map[string]any {
	today := time.Now().Format("2006-01-02")
	myDramas := s.Reports(actor.UserID).ListUnifiedMyDramas()
	tasks, _ := s.ListDailyWork(actor, today, "")
	if tasks == nil {
		tasks = []*DailyWorkTask{}
	}
	memos := s.ListMemos(actor, "all", "", "")
	if len(memos) > 6 {
		memos = memos[:6]
	}
	alerts := s.Reports(actor.UserID).ListDramaRenewalAlerts(time.Now(), 30)

	pendingTasks := 0
	for _, t := range tasks {
		if t != nil && t.CheckedAt == nil && t.AfternoonVerifiedAt == nil {
			pendingTasks++
		}
	}

	return map[string]any{
		"ok":                true,
		"today":             today,
		"myDramas":          myDramas,
		"myDramasCount":     len(myDramas),
		"todayTasks":        tasks,
		"todayTasksTotal":   len(tasks),
		"todayTasksPending": pendingTasks,
		"recentMemos":       memos,
		"renewalAlerts":     alerts,
	}
}
