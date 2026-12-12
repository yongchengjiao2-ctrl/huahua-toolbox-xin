package main

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/studio"
)

// 剧查查热榜：单部剧详情（真实数据 + 剧情简介 + 核心爆点）。
// 简介只取来源页面公开的内容；取不到就如实返回空，不编造剧情。

type dramaHook struct {
	Label  string `json:"label"`
	Detail string `json:"detail"`
}

type dramaProfile struct {
	Title       string      `json:"title"`
	Synopsis    string      `json:"synopsis"`
	SynopsisSrc string      `json:"synopsisSource,omitempty"`
	Tags        []string    `json:"tags,omitempty"`
	Hooks       []dramaHook `json:"hooks"`
	CoverURL    string      `json:"coverUrl,omitempty"`
	Episodes    int         `json:"episodes,omitempty"`
	Favorites   *int64      `json:"favorites,omitempty"`
	Likes       *int64      `json:"likes,omitempty"`
	Heat        *int64      `json:"heat,omitempty"`
	HeatText    string      `json:"heatText,omitempty"`
	Rating      float64     `json:"rating,omitempty"`
	RankLabel   string      `json:"rankLabel,omitempty"`
	DetailURL   string      `json:"detailUrl,omitempty"`
	FetchedAt   string      `json:"fetchedAt"`
}

// hookRules: 题材关键词 → 爆点说明（中英文都认）。
var hookRules = []struct {
	label, detail string
	words         []string
}{
	{"重生逆袭", "主角带着前世记忆重来，开局就翻盘，爽点前置、节奏快", []string{"重生", "回到", "前世", "reborn", "rebirth", "second chance"}},
	{"身份反转", "隐藏身份被看不起，关键时刻亮出底牌，打脸极其解气", []string{"隐藏", "身份", "战神", "首富", "千金", "真千金", "假千金", "龙王", "hidden", "secret identity", "heiress", "disguise"}},
	{"复仇打脸", "被背叛或陷害后一步步复仇，每集都有反击，情绪持续拉满", []string{"复仇", "报复", "背叛", "打脸", "虐渣", "revenge", "betray", "payback"}},
	{"豪门霸总", "强势霸总与普通女主的身份落差，宠溺与误会交替推进", []string{"总裁", "霸总", "豪门", "boss", "ceo", "billionaire", "tycoon", "mafia"}},
	{"契约婚恋", "先婚后爱 / 契约关系，假戏真做的拉扯感是核心追剧动力", []string{"契约", "闪婚", "先婚", "替嫁", "联姻", "contract", "marriage", "fake", "arranged", "bride", "wife"}},
	{"萌宝带球跑", "带娃归来、萌宝助攻，亲情+爱情双线，女性观众黏性高", []string{"萌宝", "孩子", "带球", "带娃", "宝宝", "baby", "son", "daughter", "pregnant", "kids"}},
	{"狼人吸血鬼", "Alpha 与命定伴侣设定，强宿命感和占有欲，北美女性用户最爱", []string{"狼人", "alpha", "luna", "werewolf", "vampire", "lycan", "mate"}},
	{"甜宠", "高糖互动密集，几乎无虐点，适合碎片时间连续刷", []string{"甜宠", "宠妻", "甜", "sweet", "love", "romance", "crush"}},
	{"虐恋追妻", "前期虐女主、后期男主追妻火葬场，情绪反差大", []string{"虐", "追妻", "火葬场", "离婚", "divorce", "regret", "ex-wife", "ex-husband"}},
	{"穿越古风", "穿越/古装宫斗，权谋与爱情交织，世界观带来新鲜感", []string{"穿越", "古代", "王爷", "皇", "宫", "将军", "time travel", "empress", "emperor"}},
	{"战神归来", "强者落难归来，一路碾压反派，男性向爽感最强", []string{"归来", "兵王", "战神", "神医", "至尊", "return of", "war god", "legend"}},
	{"悬疑反转", "层层设谜、结尾反转，靠好奇心驱动完播", []string{"悬疑", "真相", "谜", "案", "mystery", "secret", "truth", "murder"}},
}

func analyzeDramaHooks(text string) []dramaHook {
	low := strings.ToLower(text)
	var out []dramaHook
	for _, r := range hookRules {
		for _, w := range r.words {
			if strings.Contains(low, strings.ToLower(w)) {
				out = append(out, dramaHook{Label: r.label, Detail: r.detail})
				break
			}
		}
		if len(out) >= 4 {
			break
		}
	}
	return out
}

var (
	reMetaDesc = regexp.MustCompile(`(?is)<meta\s+[^>]*(?:name|property)\s*=\s*["'](?:og:description|description|twitter:description)["'][^>]*>`)
	reMetaCont = regexp.MustCompile(`(?is)\bcontent\s*=\s*["']([^"']*)["']`)
)

func metaDescription(page string) string {
	best := ""
	for _, tag := range reMetaDesc.FindAllString(page, -1) {
		if m := reMetaCont.FindStringSubmatch(tag); m != nil {
			d := strings.TrimSpace(html.UnescapeString(m[1]))
			if len([]rune(d)) > len([]rune(best)) {
				best = d
			}
		}
	}
	return best
}

// publicPageClient refuses private / loopback addresses so a source link cannot reach the local network.
func publicPageClient() *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	return &http.Client{
		Timeout: 15 * time.Second,
		Transport: &http.Transport{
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
				for _, ip := range ips {
					if ip.IP.IsLoopback() || ip.IP.IsPrivate() || ip.IP.IsLinkLocalUnicast() || ip.IP.IsUnspecified() || ip.IP.IsMulticast() {
						return nil, fmt.Errorf("blocked address")
					}
				}
				return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
			},
		},
	}
}

var dramaPageClient = publicPageClient

func fetchPublicPage(ctx context.Context, raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return "", fmt.Errorf("bad url")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	resp, err := dramaPageClient().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 6<<20))
	return string(b), err
}

func anyInt64(v any) (int64, bool) {
	switch t := v.(type) {
	case json.Number:
		n, err := t.Int64()
		return n, err == nil && n > 0
	case float64:
		return int64(t), t > 0
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(t), 10, 64)
		return n, err == nil && n > 0
	}
	return 0, false
}

// fillFromHongguoPage reads seriesDetail / seriesSocialInfo of a 红果 detail page.
func fillFromHongguoPage(p *dramaProfile, page string) {
	var walk func(v any)
	walk = func(v any) {
		switch t := v.(type) {
		case map[string]any:
			if sd, ok := t["seriesDetail"].(map[string]any); ok {
				if p.Synopsis == "" {
					p.Synopsis = mapStr(sd, "series_intro", "series_abstract", "abstract", "intro", "desc", "description")
					if p.Synopsis != "" {
						p.SynopsisSrc = "红果短剧"
					}
				}
				p.CoverURL = firstNonEmpty(p.CoverURL, mapStr(sd, "series_cover", "cover_url"))
				if n, ok := anyInt64(sd["episode_cnt"]); ok && p.Episodes == 0 {
					p.Episodes = int(n)
				}
				for _, k := range []string{"category_schema", "categories", "tags", "category"} {
					switch c := sd[k].(type) {
					case []any:
						for _, it := range c {
							if m, ok := it.(map[string]any); ok {
								if n := mapStr(m, "name", "category_name", "tag"); n != "" {
									p.Tags = append(p.Tags, n)
								}
							} else if s, ok := it.(string); ok && s != "" {
								p.Tags = append(p.Tags, s)
							}
						}
					case string:
						for _, s := range strings.FieldsFunc(c, func(r rune) bool { return r == ',' || r == '，' || r == '|' || r == '、' }) {
							if s = strings.TrimSpace(s); s != "" {
								p.Tags = append(p.Tags, s)
							}
						}
					}
				}
			}
			if so, ok := t["seriesSocialInfo"].(map[string]any); ok {
				if n, ok := anyInt64(so["series_favorite_count"]); ok {
					p.Favorites = &n
				}
				if n, ok := anyInt64(so["series_like_count"]); ok {
					p.Likes = &n
				}
				if r, err := strconv.ParseFloat(mapStr(so, "rating"), 64); err == nil && r > 0 {
					p.Rating = float64(int(r*10+0.5)) / 10
				}
				p.RankLabel = firstNonEmpty(p.RankLabel, mapStr(so, "rank_label"))
				if hs, ok := so["hot_score_data"].(map[string]any); ok {
					p.HeatText = firstNonEmpty(p.HeatText, mapStr(hs, "text"))
					if n, ok := anyInt64(hs["score"]); ok {
						p.Heat = &n
					}
				}
			}
			for _, c := range t {
				walk(c)
			}
		case []any:
			for _, c := range t {
				walk(c)
			}
		}
	}
	for _, blob := range pageJSONBlobs(page) {
		walk(blob)
	}
}

var (
	dramaProfileCacheMu sync.Mutex
	dramaProfileCache   = map[string]struct {
		at time.Time
		p  *dramaProfile
	}{}
	reSeriesIDParam = regexp.MustCompile(`series_id=(\d{8,24})`)
)

func buildDramaProfile(ctx context.Context, title, market, seriesID, sourceURL, theme string) *dramaProfile {
	p := &dramaProfile{Title: title, FetchedAt: time.Now().Format(time.RFC3339)}
	if seriesID == "" {
		if m := reSeriesIDParam.FindStringSubmatch(sourceURL); m != nil {
			seriesID = m[1]
		}
	}
	if market == "domestic" && seriesID == "" && title != "" {
		if snap, err := studio.FetchHongguoHotRankings(ctx, false); err == nil && snap != nil {
			for _, it := range snap.AllItems {
				if strings.Contains(it.Title, title) || strings.Contains(title, it.Title) {
					seriesID = it.SeriesID
					p.Tags = append(p.Tags, it.Categories...)
					break
				}
			}
		}
	}
	if seriesID != "" {
		detail := "https://www.hongguoduanju.com/detail?series_id=" + seriesID
		p.DetailURL = detail
		if page, err := fetchPublicPage(ctx, detail); err == nil {
			fillFromHongguoPage(p, page)
			if p.Synopsis == "" {
				if d := metaDescription(page); d != "" {
					p.Synopsis, p.SynopsisSrc = d, "红果短剧"
				}
			}
		}
	}
	if p.Synopsis == "" && sourceURL != "" && !strings.Contains(sourceURL, "tiktok.com/search") {
		if page, err := fetchPublicPage(ctx, sourceURL); err == nil {
			if d := metaDescription(page); len([]rune(d)) >= 12 {
				p.Synopsis = d
				if u, err := url.Parse(sourceURL); err == nil {
					p.SynopsisSrc = u.Hostname()
				}
			}
		}
	}
	p.Hooks = analyzeDramaHooks(strings.Join(append([]string{title, theme, p.Synopsis}, p.Tags...), " "))
	return p
}

func registerDramaProfileRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/v1/drama-intel/profile", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeErr(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		q := r.URL.Query()
		title := strings.TrimSpace(q.Get("title"))
		if title == "" {
			writeErr(w, http.StatusBadRequest, "缺少剧名")
			return
		}
		market := q.Get("market")
		key := strings.Join([]string{title, market, q.Get("seriesId"), q.Get("sourceUrl"), q.Get("theme")}, "|")
		dramaProfileCacheMu.Lock()
		if c, ok := dramaProfileCache[key]; ok && (time.Since(c.at) < 10*time.Minute || (c.p.Synopsis != "" && time.Since(c.at) < 6*time.Hour)) {
			dramaProfileCacheMu.Unlock()
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "profile": c.p})
			return
		}
		dramaProfileCacheMu.Unlock()
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		p := buildDramaProfile(ctx, title, market, strings.TrimSpace(q.Get("seriesId")), strings.TrimSpace(q.Get("sourceUrl")), q.Get("theme"))
		dramaProfileCacheMu.Lock()
		if len(dramaProfileCache) > 500 {
			dramaProfileCache = map[string]struct {
				at time.Time
				p  *dramaProfile
			}{}
		}
		dramaProfileCache[key] = struct {
			at time.Time
			p  *dramaProfile
		}{time.Now(), p}
		dramaProfileCacheMu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "profile": p})
	})
}
