package main

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var biliVideoPath = regexp.MustCompile(`^/video/(BV[0-9a-zA-Z]{10}|av[0-9]+)/?$`)

const biliHome = "https://www.bilibili.com/"

func biliVideo(ctx context.Context, link string) (string, string, int) {
	u, err := url.Parse(link)
	if err != nil {
		return link, "", 0
	}
	if strings.EqualFold(u.Hostname(), "b23.tv") {
		_, final, _, err := fetchVideoPage(ctx, videoHTTPClient("bilibili"), "bilibili", link, nil)
		if err != nil {
			return link, "", 0
		}
		u = final
	}
	m := biliVideoPath.FindStringSubmatch(u.Path)
	if m == nil {
		return link, "", 0
	}
	base := biliHome + "video/" + m[1] + "/"
	part, _ := strconv.Atoi(u.Query().Get("p"))
	if part > 0 {
		base += "?p=" + strconv.Itoa(part)
	}
	return base, m[1], part
}

func biliAPI(ctx context.Context, path, id string, query url.Values, out any) error {
	if strings.HasPrefix(id, "av") {
		query.Set("aid", id[2:])
	} else {
		query.Set("bvid", id)
	}
	body, _, status, err := fetchVideoPage(ctx, videoHTTPClient("bilibili"), "bilibili", "https://api.bilibili.com/x/"+path+"?"+query.Encode(), map[string]string{"Referer": biliHome})
	if err != nil {
		return err
	}
	if status != 200 || json.Unmarshal([]byte(body), out) != nil {
		return fmt.Errorf("B 站接口暂不可用（HTTP %d）", status)
	}
	return nil
}

func biliParts(ctx context.Context, id string, part int) (string, []scannedEpisode, error) {
	var info struct {
		Code int
		Data struct {
			Title string
			Pages []struct {
				Page     int
				Part     string
				Duration float64
				CID      int64
			}
		}
	}
	err := biliAPI(ctx, "web-interface/view", id, url.Values{}, &info)
	if err != nil {
		return "", nil, err
	}
	if info.Code != 0 {
		return "", nil, fmt.Errorf("B 站视频信息不可用（%d）", info.Code)
	}
	var eps []scannedEpisode
	for _, v := range info.Data.Pages {
		if v.Page <= 0 || part > 0 && v.Page != part {
			continue
		}
		title := firstNonEmpty(v.Part, info.Data.Title)
		if len(info.Data.Pages) == 1 {
			title = firstNonEmpty(info.Data.Title, title)
		}
		eps = append(eps, scannedEpisode{Title: title, Index: v.Page, DurationSec: v.Duration, URL: biliHome + "video/" + id + "/?p=" + strconv.Itoa(v.Page)})
	}
	if len(eps) == 0 {
		return "", nil, fmt.Errorf("B 站没有返回此分 P")
	}
	return info.Data.Title, eps, nil
}

// When the general extractor fails, request a single progressive MP4.
// Never treat one segment of a multi-part response as a complete download.
func biliProgressive(ctx context.Context, link string) (string, error) {
	_, id, part := biliVideo(ctx, link)
	if id == "" {
		return "", fmt.Errorf("无法识别 BV 或 AV 号")
	}
	if part == 0 {
		part = 1
	}
	var info struct {
		Code int
		Data struct {
			Pages []struct {
				Page int
				CID  int64
			}
		}
	}
	if err := biliAPI(ctx, "web-interface/view", id, url.Values{}, &info); err != nil {
		return "", err
	}
	for _, v := range info.Data.Pages {
		if v.Page != part || v.CID <= 0 {
			continue
		}
		var play struct {
			Code int
			Data struct {
				Durl   []struct{ URL string }
				Format string
			}
		}
		q := url.Values{"cid": {strconv.FormatInt(v.CID, 10)}, "qn": {"64"}, "fnval": {"1"}, "platform": {"html5"}}
		if err := biliAPI(ctx, "player/playurl", id, q, &play); err != nil {
			return "", err
		}
		if play.Code == 0 && len(play.Data.Durl) == 1 && isHTTPURL(play.Data.Durl[0].URL) && !strings.Contains(play.Data.Format, "flv") {
			return play.Data.Durl[0].URL, nil
		}
		break
	}
	return "", fmt.Errorf("B 站未提供可用的单文件视频，请登录后重试")
}

var scriptData = regexp.MustCompile(`(?is)<script\b[^>]*(?:application/json|__NEXT_DATA__|RENDER_DATA)[^>]*>(.*?)</script>`)
var videoTag = regexp.MustCompile(`(?is)<(?:video|source)\b[^>]*?\ssrc=["']([^"']+)["']`)

func mediaAddress(raw string) string {
	raw = html.UnescapeString(strings.TrimSpace(raw))
	if strings.HasPrefix(raw, "//") {
		raw = "https:" + raw
	}
	if isHTTPURL(raw) {
		return raw
	}
	return ""
}

// Restrict recursive descent to video fields so posters and profile links
// are never selected as an episode.
func publicMedia(v any, depth int) string {
	if depth > 7 {
		return ""
	}
	switch x := v.(type) {
	case string:
		if u := mediaAddress(x); u != "" {
			return u
		}
		if strings.HasPrefix(x, "{") {
			var nested any
			if json.Unmarshal([]byte(x), &nested) == nil {
				return publicMedia(nested, depth+1)
			}
		}
	case []any:
		for _, child := range x {
			if u := publicMedia(child, depth+1); u != "" {
				return u
			}
		}
	case map[string]any:
		for _, k := range []string{"play_url", "playUrl", "main_url", "mainUrl", "video_url", "videoUrl", "play_addr", "playAddr", "url_list", "urlList", "video", "video_info", "videoInfo", "video_model", "videoModel", "video_list", "video_1", "video_2"} {
			if child, ok := x[k]; ok {
				if u := publicMedia(child, depth+1); u != "" {
					return u
				}
			}
		}
		if depth > 0 {
			return mediaAddress(mapStr(x, "url"))
		}
	}
	return ""
}

func douyinShare(ctx context.Context, link string) (string, []scannedEpisode, error) {
	u, _ := url.Parse(link)
	if u == nil {
		return "", nil, nil
	}
	m := douyinVideoPath.FindStringSubmatch(u.Path)
	if m == nil {
		return "", nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	body, _, _, err := fetchVideoPage(ctx, videoHTTPClient("douyin"), "douyin", "https://www.iesdouyin.com/share/video/"+m[1]+"/", nil)
	if err != nil {
		return "", nil, err
	}
	var find func(any) (string, string)
	find = func(v any) (string, string) {
		switch x := v.(type) {
		case map[string]any:
			if mapStr(x, "aweme_id", "awemeId") == m[1] {
				if play := publicMedia(x["video"], 0); play != "" {
					return mapStr(x, "desc", "title"), play
				}
			}
			for _, child := range x {
				if t, p := find(child); p != "" {
					return t, p
				}
			}
		case []any:
			for _, child := range x {
				if t, p := find(child); p != "" {
					return t, p
				}
			}
		}
		return "", ""
	}
	for _, blob := range pageJSONBlobs(body) {
		if title, play := find(blob); play != "" {
			return title, []scannedEpisode{{Title: title, URL: link, PlayURL: play}}, nil
		}
	}
	return "", nil, nil
}

func domesticReferer(plat string) string {
	switch plat {
	case "bilibili":
		return biliHome
	case "douyin":
		return "https://www.douyin.com/"
	case "hongguo":
		return "https://www.hongguoduanju.com/"
	case "xiaohongshu":
		return "https://www.xiaohongshu.com/"
	}
	return ""
}
func domesticArgs(plat string) []string {
	if ref := domesticReferer(plat); ref != "" {
		return []string{"--referer", ref, "--user-agent", videoBrowserUA, "--proxy", ""}
	}
	return nil
}

type mediaPlatformKey struct{}

func mediaPlatform(ctx context.Context, link string) string {
	if plat, ok := ctx.Value(mediaPlatformKey{}).(string); ok {
		return plat
	}
	return detectVideoPlatform(link).Key
}
