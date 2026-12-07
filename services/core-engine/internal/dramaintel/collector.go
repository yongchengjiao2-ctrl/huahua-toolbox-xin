package dramaintel

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	defaultCollectHTTPTimeout = 8 * time.Second
	maxUpstreamBodyBytes      = 4 << 20 // 4 MiB per external feed
)

type builtInPublicFeed struct {
	ID          string
	Name        string
	URL         string
	FallbackURL string
	Market      string
	Language    string
}

func defaultBuiltInFeeds() []builtInPublicFeed {
	return []builtInPublicFeed{
		{
			ID:          "apple_music_us_top",
			Name:        "Apple Music 美国热门单曲 RSS",
			URL:         "https://rss.applemarketingtools.com/api/v2/us/music/most-played/15/songs.json",
			FallbackURL: "https://itunes.apple.com/us/rss/topsongs/limit=15/json",
			Market:      MarketOverseas,
			Language:    "英语",
		},
		{
			ID:          "apple_music_cn_top",
			Name:        "Apple Music 中国大陆热门单曲 RSS",
			URL:         "https://rss.applemarketingtools.com/api/v2/cn/music/most-played/15/songs.json",
			FallbackURL: "https://itunes.apple.com/cn/rss/topsongs/limit=15/json",
			Market:      MarketDomestic,
			Language:    "中文",
		},
		{
			ID:          "apple_music_jp_top",
			Name:        "Apple Music 日本热门单曲 RSS",
			URL:         "https://rss.applemarketingtools.com/api/v2/jp/music/most-played/10/songs.json",
			FallbackURL: "https://itunes.apple.com/jp/rss/topsongs/limit=10/json",
			Market:      MarketOverseas,
			Language:    "日语",
		},
	}
}

// LiveCollector fetches real public music/drama feeds and custom external sources with SSRF protection.
type LiveCollector struct {
	httpClient          *http.Client
	publicFeeds         []builtInPublicFeed
	allowPrivateForTest bool // test-only hook; always false in production
}

// NewLiveCollector constructs a production SSRF-protected LiveCollector.
func NewLiveCollector() *LiveCollector {
	c := &LiveCollector{
		publicFeeds: defaultBuiltInFeeds(),
	}
	c.httpClient = c.buildHTTPClient(false)
	return c
}

func (c *LiveCollector) buildHTTPClient(allowPrivate bool) *http.Client {
	dialer := &net.Dialer{
		Timeout:   5 * time.Second,
		KeepAlive: 15 * time.Second,
	}
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		MaxIdleConns:          16,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if allowPrivate {
				return dialer.DialContext(ctx, network, addr)
			}
			return safeDialContext(ctx, dialer, network, addr)
		},
	}
	return &http.Client{
		Timeout:   defaultCollectHTTPTimeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return fmt.Errorf("%w: 重定向次数过多", ErrUnsafeSourceURL)
			}
			if !allowPrivate {
				if err := ValidateSourceURL(req.URL.String()); err != nil {
					return err
				}
			}
			return nil
		},
	}
}

// ValidateSourceURL verifies an external source URL is public HTTP/HTTPS and blocks SSRF targets.
func ValidateSourceURL(rawURL string) error {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return fmt.Errorf("%w: 数据源 URL 不能为空", ErrUnsafeSourceURL)
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return fmt.Errorf("%w: URL 格式非法: %v", ErrUnsafeSourceURL, err)
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("%w: 仅允许 http/https 协议，拒绝 %q", ErrUnsafeSourceURL, scheme)
	}
	if u.User != nil {
		return fmt.Errorf("%w: URL 不允许携带内嵌认证凭据", ErrUnsafeSourceURL)
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" {
		return fmt.Errorf("%w: 缺少主机名", ErrUnsafeSourceURL)
	}
	if isBlockedHostname(host) {
		return fmt.Errorf("%w: 禁止访问本机或内网域名 %q", ErrUnsafeSourceURL, host)
	}
	if ip := net.ParseIP(host); ip != nil {
		if isBlockedIP(ip) {
			return fmt.Errorf("%w: 禁止访问回环、私网或保留 IP %q", ErrUnsafeSourceURL, ip.String())
		}
		return nil
	}

	// Best-effort DNS pre-check with short timeout; dial-time check still enforces unconditionally.
	ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
	defer cancel()
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err == nil {
		for _, a := range addrs {
			if isBlockedIP(a.IP) {
				return fmt.Errorf("%w: 域名 %q 解析到了内网或回环地址 %s", ErrUnsafeSourceURL, host, a.IP.String())
			}
		}
	}
	return nil
}

func isBlockedHostname(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if host == "localhost" || host == "ip6-localhost" || host == "ip6-loopback" || host == "metadata" || host == "metadata.google.internal" {
		return true
	}
	for _, suffix := range []string{".localhost", ".local", ".internal", ".localdomain", ".home.arpa"} {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return false
}

func isBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		ip = ip4
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		// 0.0.0.0/8 ("this network")
		if ip4[0] == 0 {
			return true
		}
		// 100.64.0.0/10 (Carrier-Grade NAT / RFC 6598)
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
			return true
		}
		// 192.0.0.0/24, 192.0.2.0/24, 240.0.0.0/4, 255.255.255.255
		// Note: 198.18.0.0/15 is intentionally not blocked for DNS-resolved domains
		// because desktop/server Fake-IP TUN proxies (e.g., Clash/Mihomo/Sing-box)
		// legitimately map public domains into 198.18.0.0/15 for outbound routing.
		if ip4[0] == 192 && ip4[1] == 0 && (ip4[2] == 0 || ip4[2] == 2) {
			return true
		}
		if ip4[0] >= 240 {
			return true
		}
	}
	return false
}

func safeDialContext(ctx context.Context, dialer *net.Dialer, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("%w: 地址解析失败: %v", ErrUnsafeSourceURL, err)
	}
	if isBlockedHostname(host) {
		return nil, fmt.Errorf("%w: 禁止连接内网主机 %q", ErrUnsafeSourceURL, host)
	}
	if ip := net.ParseIP(host); ip != nil {
		if isBlockedIP(ip) {
			return nil, fmt.Errorf("%w: 禁止连接内网或回环 IP %s", ErrUnsafeSourceURL, ip.String())
		}
		return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("无法解析域名 %q", host)
	}
	for _, a := range ips {
		if isBlockedIP(a.IP) {
			return nil, fmt.Errorf("%w: 域名 %q 解析包含内网地址 %s", ErrUnsafeSourceURL, host, a.IP.String())
		}
	}
	var lastErr error
	for _, a := range ips {
		conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(a.IP.String(), port))
		if dialErr == nil {
			return conn, nil
		}
		lastErr = dialErr
	}
	return nil, lastErr
}

// CollectResult holds the synthesized daily snapshot and per-source execution audit logs.
type CollectResult struct {
	Snapshot        DailySnapshot
	Sources         []SourceCollectStatus
	LiveItemsMerged int
}

// Collect concurrently pulls enabled public feeds + custom sources, gracefully tolerates offline errors,
// and synthesizes a clean DailySnapshot for targetDate.
func (c *LiveCollector) Collect(ctx context.Context, cfg SchedulerConfig, prev *DailySnapshot, targetDate string, trigger string) CollectResult {
	var (
		mu         sync.Mutex
		wg         sync.WaitGroup
		statuses   []SourceCollectStatus
		liveDramas []DramaItem
		liveMusic  []MusicItem
	)

	// 1. Built-in public Apple Music RSS feeds + Real Live Hongguo Hot Dramas
	if cfg.EnablePublicFeeds {
		wg.Add(1)
		go func() {
			defer wg.Done()
			start := time.Now()
			items, err := c.fetchHongguoLiveHotDramas(ctx, targetDate)
			st := SourceCollectStatus{
				SourceID:   "hongguo_live_hot",
				SourceName: "红果短剧实时热榜（短剧/真人/漫剧/AI剧）",
				URL:        "https://www.hongguoduanju.com/",
				Kind:       "drama",
				Market:     MarketDomestic,
				OK:         err == nil,
				ItemsCount: len(items),
				DurationMs: time.Since(start).Milliseconds(),
			}
			if err != nil {
				st.Error = err.Error()
			}
			mu.Lock()
			statuses = append(statuses, st)
			if err == nil {
				liveDramas = append(liveDramas, items...)
			}
			mu.Unlock()
		}()

		for _, feed := range c.publicFeeds {
			f := feed
			wg.Add(1)
			go func() {
				defer wg.Done()
				start := time.Now()
				items, err := c.fetchAppleMusicFeed(ctx, f, targetDate)
				st := SourceCollectStatus{
					SourceID:   f.ID,
					SourceName: f.Name,
					URL:        f.URL,
					Kind:       "music",
					Market:     f.Market,
					OK:         err == nil,
					ItemsCount: len(items),
					DurationMs: time.Since(start).Milliseconds(),
				}
				if err != nil {
					st.Error = err.Error()
				}
				mu.Lock()
				statuses = append(statuses, st)
				if err == nil {
					liveMusic = append(liveMusic, items...)
				}
				mu.Unlock()
			}()
		}
	}

	// 2. User-configured custom external sources
	for _, src := range cfg.CustomSources {
		if !src.Enabled {
			continue
		}
		s := src
		wg.Add(1)
		go func() {
			defer wg.Done()
			start := time.Now()
			dramas, music, err := c.fetchCustomSource(ctx, s, targetDate)
			st := SourceCollectStatus{
				SourceID:   s.ID,
				SourceName: s.Name,
				URL:        s.URL,
				Kind:       s.Kind,
				Market:     s.Market,
				OK:         err == nil,
				ItemsCount: len(dramas) + len(music),
				DurationMs: time.Since(start).Milliseconds(),
			}
			if err != nil {
				st.Error = err.Error()
			}
			mu.Lock()
			statuses = append(statuses, st)
			if err == nil {
				liveDramas = append(liveDramas, dramas...)
				liveMusic = append(liveMusic, music...)
			}
			mu.Unlock()
		}()
	}

	wg.Wait()

	sort.Slice(statuses, func(i, j int) bool {
		return statuses[i].SourceID < statuses[j].SourceID
	})

	// 3. Build today's snapshot: evolve previous day + merge newly collected live items
	snap := synthesizeDailySnapshot(prev, liveDramas, liveMusic, targetDate, trigger)
	return CollectResult{
		Snapshot:        snap,
		Sources:         statuses,
		LiveItemsMerged: len(liveDramas) + len(liveMusic),
	}
}

func (c *LiveCollector) fetchRawURL(ctx context.Context, rawURL string) ([]byte, string, error) {
	if !c.allowPrivateForTest {
		if err := ValidateSourceURL(rawURL); err != nil {
			return nil, "", err
		}
	}
	reqCtx, cancel := context.WithTimeout(ctx, defaultCollectHTTPTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "HuahuaToolbox-DramaIntel/1.0")
	req.Header.Set("Accept", "application/json, application/rss+xml, application/xml, text/csv, text/plain, */*")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("上游返回 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxUpstreamBodyBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(body) > maxUpstreamBodyBytes {
		return nil, "", fmt.Errorf("响应体超过 %d 字节上限", maxUpstreamBodyBytes)
	}
	return body, resp.Header.Get("Content-Type"), nil
}

func (c *LiveCollector) fetchAppleMusicFeed(ctx context.Context, feed builtInPublicFeed, targetDate string) ([]MusicItem, error) {
	body, _, err := c.fetchRawURL(ctx, feed.URL)
	if err == nil {
		if items, pErr := parseAppleMusicRSSJSON(body, feed.Market, feed.Language, feed.Name, targetDate); pErr == nil && len(items) > 0 {
			return items, nil
		}
	}
	if feed.FallbackURL != "" {
		fbBody, _, fbErr := c.fetchRawURL(ctx, feed.FallbackURL)
		if fbErr == nil {
			if items, pErr := parseAppleMusicRSSJSON(fbBody, feed.Market, feed.Language, feed.Name, targetDate); pErr == nil && len(items) > 0 {
				return items, nil
			}
		}
	}
	if err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("无法解析 Apple Music / iTunes RSS 响应")
}

type appleMarketingRSS struct {
	Feed struct {
		Title   string `json:"title"`
		Results []struct {
			ID         string `json:"id"`
			Name       string `json:"name"`
			ArtistName string `json:"artistName"`
			URL        string `json:"url"`
			Genres     []struct {
				Name string `json:"name"`
			} `json:"genres"`
		} `json:"results"`
	} `json:"feed"`
}

type itunesLegacyRSS struct {
	Feed struct {
		Entry []struct {
			IMName struct {
				Label string `json:"label"`
			} `json:"im:name"`
			IMArtist struct {
				Label string `json:"label"`
			} `json:"im:artist"`
			Category struct {
				Attributes struct {
					Label string `json:"label"`
				} `json:"attributes"`
			} `json:"category"`
			Link json.RawMessage `json:"link"`
			ID   struct {
				Label string `json:"label"`
			} `json:"id"`
		} `json:"entry"`
	} `json:"feed"`
}

func parseAppleMusicRSSJSON(body []byte, market, language, sourceName, targetDate string) ([]MusicItem, error) {
	var v2 appleMarketingRSS
	if err := json.Unmarshal(body, &v2); err == nil && len(v2.Feed.Results) > 0 {
		out := make([]MusicItem, 0, len(v2.Feed.Results))
		for i, r := range v2.Feed.Results {
			title := strings.TrimSpace(r.Name)
			if title == "" {
				continue
			}
			var genreNames []string
			for _, g := range r.Genres {
				if strings.TrimSpace(g.Name) != "" {
					genreNames = append(genreNames, g.Name)
				}
			}
			mood := inferMusicMood(title, strings.Join(genreNames, " "))
			heat := round1(math.Max(180.0, 560.0-float64(i)*22.5))
			item := MusicItem{
				ID:             makeStableID("apple", market, r.ID, title),
				Title:          title,
				Artist:         strings.TrimSpace(r.ArtistName),
				Market:         market,
				Language:       language,
				SourcePlatform: "Apple Music Top",
				MoodCategory:   mood,
				PlotScenes:     defaultPlotScenesForMood(mood),
				DropHookHint:   defaultHookHintForMood(mood),
				BPM:            defaultBPMForMood(mood),
				DurationSec:    165,
				CommercialSafe: false, // Apple Music chart tracks require commercial licensing
				HeatScore:      heat,
				GrowthPct:      round1(12.0 + float64(maxInt(10-i, 0))*2.4),
				LinkedDramas:   defaultLinkedDramasForMarketMood(market, mood),
				PreviewURL:     strings.TrimSpace(r.URL),
				SnapshotDate:   targetDate,
				SourceName:     sourceName,
			}
			NormalizeMusicItem(&item)
			out = append(out, item)
		}
		if len(out) > 0 {
			return out, nil
		}
	}

	var legacy itunesLegacyRSS
	if err := json.Unmarshal(body, &legacy); err == nil && len(legacy.Feed.Entry) > 0 {
		out := make([]MusicItem, 0, len(legacy.Feed.Entry))
		for i, e := range legacy.Feed.Entry {
			title := strings.TrimSpace(e.IMName.Label)
			if title == "" {
				continue
			}
			mood := inferMusicMood(title, e.Category.Attributes.Label)
			heat := round1(math.Max(160.0, 540.0-float64(i)*20.0))
			item := MusicItem{
				ID:             makeStableID("itunes", market, e.ID.Label, title),
				Title:          title,
				Artist:         strings.TrimSpace(e.IMArtist.Label),
				Market:         market,
				Language:       language,
				SourcePlatform: "Apple Music Top",
				MoodCategory:   mood,
				PlotScenes:     defaultPlotScenesForMood(mood),
				DropHookHint:   defaultHookHintForMood(mood),
				BPM:            defaultBPMForMood(mood),
				DurationSec:    170,
				CommercialSafe: false,
				HeatScore:      heat,
				GrowthPct:      round1(10.0 + float64(maxInt(10-i, 0))*2.1),
				LinkedDramas:   defaultLinkedDramasForMarketMood(market, mood),
				PreviewURL:     strings.TrimSpace(e.ID.Label),
				SnapshotDate:   targetDate,
				SourceName:     sourceName,
			}
			NormalizeMusicItem(&item)
			out = append(out, item)
		}
		if len(out) > 0 {
			return out, nil
		}
	}

	return nil, fmt.Errorf("无法解析 Apple Music / iTunes RSS 响应")
}

func (c *LiveCollector) fetchCustomSource(ctx context.Context, src ExternalSource, targetDate string) ([]DramaItem, []MusicItem, error) {
	body, contentType, err := c.fetchRawURL(ctx, src.URL)
	if err != nil {
		return nil, nil, err
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil, nil, fmt.Errorf("外部源返回内容为空")
	}

	format := strings.ToLower(strings.TrimSpace(src.Format))
	if format == "" || format == "auto" {
		ct := strings.ToLower(contentType)
		switch {
		case bytes.HasPrefix(trimmed, []byte("{")) || bytes.HasPrefix(trimmed, []byte("[")) || strings.Contains(ct, "json"):
			format = "json"
		case bytes.HasPrefix(trimmed, []byte("<")) || strings.Contains(ct, "xml") || strings.Contains(ct, "rss"):
			format = "rss"
		default:
			format = "csv"
		}
	}

	kind := strings.ToLower(strings.TrimSpace(src.Kind))
	if kind == "" {
		kind = "mixed"
	}
	srcName := strings.TrimSpace(src.Name)
	if srcName == "" {
		srcName = src.ID
	}

	switch format {
	case "json":
		return parseCustomJSONFeed(trimmed, kind, src.Market, srcName, src.URL, targetDate)
	case "rss":
		return parseCustomRSSFeed(trimmed, kind, src.Market, srcName, targetDate)
	case "csv":
		if kind == "music" {
			items, _, err := ParseMusicCSV(string(trimmed), srcName, targetDate)
			return nil, applyMusicMarketDefault(items, src.Market), err
		}
		items, _, err := ParseDramasCSV(string(trimmed), srcName, targetDate)
		return applyDramaMarketDefault(items, src.Market), nil, err
	default:
		return nil, nil, fmt.Errorf("不支持的外部源格式 %q", format)
	}
}

func parseCustomJSONFeed(raw []byte, kind, market, sourceName, sourceURL, targetDate string) ([]DramaItem, []MusicItem, error) {
	// 1. Try Apple Music RSS JSON if music/mixed
	if kind == "music" || kind == "mixed" {
		if items, err := parseAppleMusicRSSJSON(raw, NormalizeMarket(market), "", sourceName, targetDate); err == nil && len(items) > 0 {
			return nil, items, nil
		}
	}

	// 2. Try native envelope {"dramas":[...], "music":[...]} or {"items":[...]} or {"data":[...]}
	var env struct {
		Dramas []DramaItem     `json:"dramas"`
		Music  []MusicItem     `json:"music"`
		Items  json.RawMessage `json:"items"`
		Data   json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err == nil {
		if len(env.Dramas) > 0 || len(env.Music) > 0 {
			return finalizeImportedDramas(env.Dramas, market, sourceName, sourceURL, targetDate),
				finalizeImportedMusic(env.Music, market, sourceName, targetDate), nil
		}
		sub := env.Items
		if len(sub) == 0 {
			sub = env.Data
		}
		if len(sub) > 0 {
			return parseJSONArrayByKind(sub, kind, market, sourceName, sourceURL, targetDate)
		}
	}

	// 3. Direct JSON array [...]
	if bytes.HasPrefix(bytes.TrimSpace(raw), []byte("[")) {
		return parseJSONArrayByKind(raw, kind, market, sourceName, sourceURL, targetDate)
	}

	return nil, nil, fmt.Errorf("无法识别 JSON 外部源结构")
}

func parseJSONArrayByKind(raw []byte, kind, market, sourceName, sourceURL, targetDate string) ([]DramaItem, []MusicItem, error) {
	if kind == "music" {
		var list []MusicItem
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil, nil, err
		}
		return nil, finalizeImportedMusic(list, market, sourceName, targetDate), nil
	}
	var list []DramaItem
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, nil, err
	}
	return finalizeImportedDramas(list, market, sourceName, sourceURL, targetDate), nil, nil
}

type genericRSS struct {
	Channel struct {
		Items []struct {
			Title       string `xml:"title"`
			Link        string `xml:"link"`
			Description string `xml:"description"`
			PubDate     string `xml:"pubDate"`
		} `xml:"item"`
	} `xml:"channel"`
	Entries []struct {
		Title   string `xml:"title"`
		Summary string `xml:"summary"`
		Link    struct {
			Href string `xml:"href,attr"`
		} `xml:"link"`
	} `xml:"entry"`
}

func parseCustomRSSFeed(raw []byte, kind, market, sourceName, targetDate string) ([]DramaItem, []MusicItem, error) {
	var feed genericRSS
	if err := xml.Unmarshal(raw, &feed); err != nil {
		return nil, nil, fmt.Errorf("RSS/Atom XML 解析失败: %v", err)
	}
	type rssEntry struct {
		title string
		link  string
		desc  string
	}
	var entries []rssEntry
	for _, it := range feed.Channel.Items {
		if strings.TrimSpace(it.Title) != "" {
			entries = append(entries, rssEntry{title: strings.TrimSpace(it.Title), link: strings.TrimSpace(it.Link), desc: strings.TrimSpace(it.Description)})
		}
	}
	for _, it := range feed.Entries {
		if strings.TrimSpace(it.Title) != "" {
			entries = append(entries, rssEntry{title: strings.TrimSpace(it.Title), link: strings.TrimSpace(it.Link.Href), desc: strings.TrimSpace(it.Summary)})
		}
	}
	if len(entries) == 0 {
		return nil, nil, fmt.Errorf("RSS 源未包含有效条目")
	}

	normMarket := NormalizeMarket(market)
	if normMarket == MarketAll {
		normMarket = MarketDomestic
	}
	if kind == "music" {
		out := make([]MusicItem, 0, len(entries))
		for i, e := range entries {
			mood := inferMusicMood(e.title, e.desc)
			m := MusicItem{
				Title:        e.title,
				Market:       normMarket,
				MoodCategory: mood,
				PlotScenes:   defaultPlotScenesForMood(mood),
				HeatScore:    round1(math.Max(140, 420-float64(i)*18)),
				GrowthPct:    round1(15.0 + float64(maxInt(8-i, 0))*2.0),
				PreviewURL:   e.link,
				SnapshotDate: targetDate,
				SourceName:   sourceName,
				IsNew:        true,
			}
			NormalizeMusicItem(&m)
			out = append(out, m)
		}
		return nil, out, nil
	}

	out := make([]DramaItem, 0, len(entries))
	for i, e := range entries {
		d := DramaItem{
			Title:        e.title,
			Market:       normMarket,
			HeatScore:    round1(math.Max(180, 480-float64(i)*16)),
			GrowthPct:    round1(18.0 + float64(maxInt(8-i, 0))*2.5),
			ReleaseDate:  targetDate,
			SnapshotDate: targetDate,
			SourceName:   sourceName,
			SourceURL:    e.link,
			IsNew:        true,
		}
		NormalizeDramaItem(&d)
		out = append(out, d)
	}
	return out, nil, nil
}

func finalizeImportedDramas(items []DramaItem, market, sourceName, sourceURL, targetDate string) []DramaItem {
	out := make([]DramaItem, 0, len(items))
	for _, d := range items {
		if strings.TrimSpace(d.Title) == "" && strings.TrimSpace(d.OriginalTitle) == "" {
			continue
		}
		if d.Title == "" {
			d.Title = d.OriginalTitle
		}
		if d.Market == "" && market != "" && market != MarketAll {
			d.Market = market
		}
		if d.SourceName == "" {
			d.SourceName = sourceName
		}
		if d.SourceURL == "" {
			d.SourceURL = sourceURL
		}
		if d.SnapshotDate == "" {
			d.SnapshotDate = targetDate
		}
		if d.ReleaseDate == "" {
			d.ReleaseDate = targetDate
		}
		NormalizeDramaItem(&d)
		out = append(out, d)
	}
	return out
}

func finalizeImportedMusic(items []MusicItem, market, sourceName, targetDate string) []MusicItem {
	out := make([]MusicItem, 0, len(items))
	for _, m := range items {
		if strings.TrimSpace(m.Title) == "" {
			continue
		}
		if m.Market == "" && market != "" && market != MarketAll {
			m.Market = market
		}
		if m.SourceName == "" {
			m.SourceName = sourceName
		}
		if m.SnapshotDate == "" {
			m.SnapshotDate = targetDate
		}
		NormalizeMusicItem(&m)
		out = append(out, m)
	}
	return out
}

func applyDramaMarketDefault(items []DramaItem, market string) []DramaItem {
	if market == "" || market == MarketAll {
		return items
	}
	for i := range items {
		items[i].Market = NormalizeMarket(market)
		NormalizeDramaItem(&items[i])
	}
	return items
}

func applyMusicMarketDefault(items []MusicItem, market string) []MusicItem {
	if market == "" || market == MarketAll {
		return items
	}
	for i := range items {
		items[i].Market = NormalizeMarket(market)
		NormalizeMusicItem(&items[i])
	}
	return items
}

func inferMusicMood(title, genre string) MoodCategory {
	text := strings.ToLower(title + " " + genre)
	switch {
	case strings.Contains(text, "hip-hop") || strings.Contains(text, "rap") || strings.Contains(text, "rock") ||
		strings.Contains(text, "electronic") || strings.Contains(text, "dance") || strings.Contains(text, "phonk") ||
		strings.Contains(text, "battle") || strings.Contains(text, "战") || strings.Contains(text, "燃") || strings.Contains(text, "逆袭"):
		return MoodReverseEpic
	case strings.Contains(text, "dark") || strings.Contains(text, "thriller") || strings.Contains(text, "mystery") ||
		strings.Contains(text, "shadow") || strings.Contains(text, "night") || strings.Contains(text, "metal") ||
		strings.Contains(text, "悬疑") || strings.Contains(text, "暗"):
		return MoodSuspenseTwist
	case strings.Contains(text, "ballad") || strings.Contains(text, "r&b") || strings.Contains(text, "soul") ||
		strings.Contains(text, "sad") || strings.Contains(text, "cry") || strings.Contains(text, "rain") ||
		strings.Contains(text, "tear") || strings.Contains(text, "泪") || strings.Contains(text, "雨") || strings.Contains(text, "爱") || strings.Contains(text, "心"):
		return MoodEmotionalTear
	default:
		return MoodSweetComedy
	}
}

func defaultPlotScenesForMood(mood MoodCategory) []string {
	switch mood {
	case MoodReverseEpic:
		return []string{"亮明身份", "绝地反击", "当众打脸"}
	case MoodSuspenseTwist:
		return []string{"阴谋揭露", "黑化眼神", "悬念卡点"}
	case MoodEmotionalTear:
		return []string{"误会决裂", "追妻火葬场", "泪点回忆"}
	case MoodSweetComedy:
		return []string{"契约撒糖", "反差搞笑", "轻松转场"}
	default:
		return []string{"高能转场"}
	}
}

func defaultLinkedDramasForMarketMood(market string, mood MoodCategory) []string {
	if market == MarketOverseas {
		switch mood {
		case MoodReverseEpic:
			return []string{"离婚后，我是继承百亿的真千金", "背叛之后：复仇玫瑰归来"}
		case MoodSuspenseTwist:
			return []string{"禁忌阿尔法的宿命新娘", "黑手党教父的契约新娘"}
		case MoodEmotionalTear:
			return []string{"亿万总裁的双面婚姻", "东京财阀的秘密契约妻"}
		default:
			return []string{"被退婚后，我嫁给了华尔街之狼", "校园女王的秘密身份"}
		}
	}
	switch mood {
	case MoodReverseEpic:
		return []string{"龙殿归来：隐世战神护千金", "复仇女王：夺回属于我的一切"}
	case MoodSuspenseTwist:
		return []string{"七日反转：失踪新娘的秘密日记", "霜降深宫：庶女权谋录"}
	case MoodEmotionalTear:
		return []string{"错爱三年：陆先生追妻火葬场", "重生八零：厂长太太带娃逆袭"}
	default:
		return []string{"云端闪婚：顾总宠妻无度", "替嫁后，京圈太子爷夜夜哄"}
	}
}

// synthesizeDailySnapshot evolves the prior snapshot to targetDate and merges newly fetched live items.
func synthesizeDailySnapshot(prev *DailySnapshot, liveDramas []DramaItem, liveMusic []MusicItem, targetDate string, trigger string) DailySnapshot {
	prevDramaRank := make(map[string]int)
	prevDramaHeat := make(map[string]float64)
	prevMusicRank := make(map[string]int)
	prevMusicHeat := make(map[string]float64)

	dramaMap := make(map[string]DramaItem)
	musicMap := make(map[string]MusicItem)

	dateStep := int(makeDateStep(targetDate))
	if prev != nil {
		isNextDay := prev.Date != targetDate
		for _, d := range prev.Dramas {
			prevDramaRank[d.ID] = d.Rank
			prevDramaHeat[d.ID] = d.HeatScore

			evolved := d
			evolved.SnapshotDate = targetDate
			if isNextDay {
				evolved.RunningDays = d.RunningDays + 1
				evolved.IsNew = evolved.RunningDays <= 7
				delta := (deterministicNoise(d.ID, dateStep) - 0.46) * 0.14 // gentle organic daily movement
				evolved.HeatScore = round1(math.Max(45.0, d.HeatScore*(1.0+delta)))
				evolved.ViewsDelta = int64(math.Round(float64(maxInt64(d.ViewsDelta, 500000)) * (1.0 + delta)))
				if d.HeatScore > 0 {
					evolved.GrowthPct = round1(((evolved.HeatScore - d.HeatScore) / d.HeatScore) * 100.0)
				}
			}
			NormalizeDramaItem(&evolved)
			dramaMap[evolved.ID] = evolved
		}
		for _, m := range prev.Music {
			prevMusicRank[m.ID] = m.Rank
			prevMusicHeat[m.ID] = m.HeatScore

			evolved := m
			evolved.SnapshotDate = targetDate
			if isNextDay {
				delta := (deterministicNoise(m.ID, dateStep) - 0.46) * 0.14
				evolved.HeatScore = round1(math.Max(40.0, m.HeatScore*(1.0+delta)))
				if m.HeatScore > 0 {
					evolved.GrowthPct = round1(((evolved.HeatScore - m.HeatScore) / m.HeatScore) * 100.0)
				}
			}
			NormalizeMusicItem(&evolved)
			musicMap[evolved.ID] = evolved
		}
	}

	// Merge live dramas
	for _, ld := range liveDramas {
		item := ld
		item.SnapshotDate = targetDate
		if item.ReleaseDate == "" {
			item.ReleaseDate = targetDate
		}
		if existing, ok := dramaMap[item.ID]; ok {
			item.RunningDays = maxInt(existing.RunningDays, item.RunningDays)
			item.ChartTypes = dedupeChartTypes(append(existing.ChartTypes, item.ChartTypes...))
			if prevH := prevDramaHeat[item.ID]; prevH > 0 && item.GrowthPct == 0 {
				item.GrowthPct = round1(((item.HeatScore - prevH) / prevH) * 100.0)
			}
		} else {
			item.IsNew = true
		}
		NormalizeDramaItem(&item)
		dramaMap[item.ID] = item
	}

	// Merge live music
	for _, lm := range liveMusic {
		item := lm
		item.SnapshotDate = targetDate
		if existing, ok := musicMap[item.ID]; ok {
			item.LinkedDramas = mergeUniqueStrings(existing.LinkedDramas, item.LinkedDramas)
			if prevH := prevMusicHeat[item.ID]; prevH > 0 && item.GrowthPct == 0 {
				item.GrowthPct = round1(((item.HeatScore - prevH) / prevH) * 100.0)
			}
		} else {
			item.IsNew = true
		}
		NormalizeMusicItem(&item)
		musicMap[item.ID] = item
	}

	dramas := make([]DramaItem, 0, len(dramaMap))
	for _, d := range dramaMap {
		dramas = append(dramas, d)
	}
	sort.SliceStable(dramas, func(i, j int) bool {
		if dramas[i].HeatScore != dramas[j].HeatScore {
			return dramas[i].HeatScore > dramas[j].HeatScore
		}
		return dramas[i].ID < dramas[j].ID
	})
	for idx := range dramas {
		dramas[idx].Rank = idx + 1
		if pr, ok := prevDramaRank[dramas[idx].ID]; ok {
			dramas[idx].RankDelta = pr - dramas[idx].Rank
		} else {
			dramas[idx].RankDelta = 0
		}
		dramas[idx].RankDeltaLabel = FormatRankDelta(dramas[idx].RankDelta, dramas[idx].IsNew)
	}

	music := make([]MusicItem, 0, len(musicMap))
	for _, m := range musicMap {
		music = append(music, m)
	}
	sort.SliceStable(music, func(i, j int) bool {
		if music[i].HeatScore != music[j].HeatScore {
			return music[i].HeatScore > music[j].HeatScore
		}
		return music[i].ID < music[j].ID
	})
	for idx := range music {
		music[idx].Rank = idx + 1
		if pr, ok := prevMusicRank[music[idx].ID]; ok {
			music[idx].RankDelta = pr - music[idx].Rank
		} else {
			music[idx].RankDelta = 0
		}
		music[idx].RankDeltaLabel = FormatRankDelta(music[idx].RankDelta, music[idx].IsNew)
	}

	return DailySnapshot{
		Date:        targetDate,
		GeneratedAt: time.Now().Format(time.RFC3339),
		Trigger:     trigger,
		Dramas:      dramas,
		Music:       music,
	}
}

func makeDateStep(dateStr string) int64 {
	t, err := time.Parse("2006-01-02", dateStr)
	if err != nil {
		return 1
	}
	return t.Unix() / 86400
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func mergeUniqueStrings(a, b []string) []string {
	seen := make(map[string]bool, len(a)+len(b))
	out := make([]string, 0, len(a)+len(b))
	for _, list := range [][]string{a, b} {
		for _, s := range list {
			s = strings.TrimSpace(s)
			if s != "" && !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	return out
}
