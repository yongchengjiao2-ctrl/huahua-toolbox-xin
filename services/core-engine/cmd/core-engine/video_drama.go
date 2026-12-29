package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const (
	failDramaMedia  = "drama_media"
	failDramaAccess = "drama_access"
)

var (
	dramaPath   = regexp.MustCompile(`^/shortdrama/episode/([0-9]{10,24})/([1-9][0-9]{0,3})/?$`)
	dramaItemID = regexp.MustCompile(`^[0-9]{10,24}$`)
	dramaAuthor = regexp.MustCompile(`^[\w.]{1,40}$`)
)

// Same catalog as the retired 1.3.23 host's tiktok-import.cjs. Keep 64-bit IDs as text
// throughout, including when the API returns JSON numbers instead of strings.
func scanDramaCatalog(ctx context.Context, client *http.Client, id, start string) (string, []scannedEpisode, error) {
	ref := "https://www.tiktok.com/shortdrama/episode/" + id + "/" + start
	cursor, title := "0", ""
	byNumber := map[int]scannedEpisode{}
	for page := 0; page < 50; page++ {
		q := url.Values{"dramaID": {id}, "cursor": {cursor}, "count": {"20"}, "aid": {"1988"}, "language": {"en"}, "region": {""}, "storeRegion": {""}}
		body, _, status, err := fetchVideoPage(ctx, client, "tiktok", "https://www.tiktok.com/api/drama/episode/item_list/?"+q.Encode(), map[string]string{"Referer": ref, "Accept": "application/json"})
		if err != nil {
			return "", nil, err
		}
		var data struct {
			StatusCode int
			Status     int `json:"status_code"`
			Cursor     json.Number
			HasMore    any
			ItemList   []struct {
				ID     json.Number
				Author struct{ UniqueID string }
				Video  struct {
					Duration     float64
					Cover        string
					PlayAddr     any
					DownloadAddr any
					BitrateInfo  []struct {
						Format   string
						Bitrate  int
						PlayAddr struct {
							Width, Height int
							URLList       []string
						}
					}
				}
				DramaInfo struct {
					DramaID        json.Number
					DramaName      string
					DramaVideoData struct{ EpisodeNumber json.Number }
				}
			}
		}
		if status == 401 || status == 403 {
			return "", nil, needLoginErr("tiktok")
		}
		if status != 200 || json.Unmarshal([]byte(body), &data) != nil || data.StatusCode != 0 || data.Status != 0 || data.ItemList == nil {
			return "", nil, fmt.Errorf("TikTok 未返回可用的短剧目录（HTTP %d），请检查网络和该剧的访问权限", status)
		}
		for _, item := range data.ItemList {
			d := item.DramaInfo
			n, err := strconv.Atoi(d.DramaVideoData.EpisodeNumber.String())
			if err != nil || n < 1 || n > 9999 || d.DramaID.String() != id || !dramaItemID.MatchString(item.ID.String()) {
				continue
			}
			author := item.Author.UniqueID
			if !dramaAuthor.MatchString(author) {
				author = "_"
			}
			link := "https://www.tiktok.com/@" + author + "/video/" + item.ID.String()
			if prev, ok := byNumber[n]; ok && prev.URL != link {
				return "", nil, fmt.Errorf("TikTok 第 %d 集信息冲突", n)
			}
			if title == "" {
				title = d.DramaName
			}
			// Keep fallback addresses local to a refresh, never send them to the UI.
			var fallback []string
			for _, field := range []any{item.Video.PlayAddr, item.Video.DownloadAddr} {
				if raw, ok := field.(string); ok && validDramaMedia(raw) {
					fallback = append(fallback, raw)
				}
			}
			play := ""
			if len(fallback) > 0 {
				play = fallback[0]
			}
			// The default playAddr can be 576p even when an HD MP4 is available.
			var mirrors []string
			bestPixels, bestRate := 0, 0
			for _, stream := range item.Video.BitrateInfo {
				addr := stream.PlayAddr
				pixels := addr.Width * addr.Height
				if !strings.EqualFold(stream.Format, "mp4") || pixels < bestPixels || (pixels == bestPixels && stream.Bitrate <= bestRate) {
					continue
				}
				var addresses []string
				for _, raw := range addr.URLList {
					if validDramaMedia(raw) {
						addresses = append(addresses, raw)
					}
				}
				if len(addresses) > 0 {
					play, bestPixels, bestRate = addresses[0], pixels, stream.Bitrate
					mirrors = addresses[1:]
				}
			}
			episodePage := fmt.Sprintf("https://www.tiktok.com/shortdrama/episode/%s/%d", id, n)
			byNumber[n] = scannedEpisode{Index: n, Title: fmt.Sprintf("第%d集", n), URL: link, DurationSec: item.Video.Duration, Thumbnail: item.Video.Cover, PlayURL: play, DramaPage: episodePage, dramaFallback: append(mirrors, fallback...)}
		}
		more := fmt.Sprint(data.HasMore)
		if more != "true" && more != "1" {
			wanted, _ := strconv.Atoi(start)
			if _, ok := byNumber[wanted]; !ok {
				return "", nil, fmt.Errorf("TikTok 目录中找不到第 %d 集，请检查该剧是否可播放", wanted)
			}
			eps := make([]scannedEpisode, 0, len(byNumber))
			// Guests may receive a complete catalogue with titles and durations
			// but no media URLs. Check all pages before offering a download.
			playable := 0
			for _, e := range byNumber {
				if e.PlayURL != "" {
					playable++
				} else {
					e.UnavailableReason = "TikTok 未提供本集播放地址"
				}
				eps = append(eps, e)
			}
			if playable == 0 {
				return "", nil, dramaAccessError(len(eps))
			}
			sort.Slice(eps, func(i, j int) bool { return eps[i].Index < eps[j].Index })
			return firstNonEmpty(title, "TikTok 短剧 "+id), eps, nil
		}
		next, err := data.Cursor.Int64()
		old, _ := strconv.ParseInt(cursor, 10, 64)
		if err != nil || next <= old {
			break
		}
		cursor = data.Cursor.String()
	}
	return "", nil, fmt.Errorf("TikTok 分集目录未完整返回，请重试")
}

func dramaAccessError(count int) error {
	prefix := fmt.Sprintf("TikTok 返回了 %d 集目录，但没有提供播放地址。", count)
	switch videoLoginState("tiktok") {
	case loginNone, loginGuest:
		return &videoLoginError{platform: "tiktok", msg: prefix + "请在这台电脑的工具箱内登录 TikTok，登录后会自动重试。"}
	case loginExpired:
		return &videoLoginError{platform: "tiktok", msg: prefix + "本机 TikTok 登录已过期，请重新登录。"}
	default:
		// A missing stream does not prove that a saved session has expired.
		return &videoFailure{code: failDramaAccess, platform: "tiktok", msg: prefix + "请确认同一账号能在本机播放该剧，再重新登录或检查代理设置。"}
	}
}

var dramaCDN = regexp.MustCompile(`(^|\.)(tiktok(cdn(-[a-z0-9]+)?|v)?\.com|byteoversea\.com|ibytedtos\.com|bytefcdn-oversea\.com|muscdn\.com)$`)

func validDramaMedia(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.User == nil && u.Port() == "" && dramaCDN.MatchString(strings.ToLower(u.Hostname()))
}

// Signed links can expire while a long queue is running. Refresh once using
// the source episode, never the queue index (which can span multiple series).
func saveDramaEpisode(ctx context.Context, page, video, media, dst string) (int64, error) {
	u, err := url.Parse(page)
	if err != nil || u.Host != "www.tiktok.com" || u.Scheme != "https" || u.User != nil {
		return 0, fmt.Errorf("短剧链接无效，请重新扫描")
	}
	m := dramaPath.FindStringSubmatch(u.Path)
	if m == nil {
		return 0, fmt.Errorf("分集编号无效，请重新扫描")
	}
	if validDramaMedia(media) {
		n, err := downloadURLToFile(ctx, media, dst, true)
		if err == nil || videoFailCode(err) != failDramaMedia {
			return n, err
		}
	}
	_, eps, err := scanDramaCatalog(ctx, proxyClient(ctx, videoHTTPClient("tiktok")), m[1], m[2])
	if err != nil {
		return 0, err
	}
	for _, ep := range eps {
		if ep.DramaPage != page || ep.URL != video {
			continue
		}
		if ep.PlayURL == "" {
			return 0, &videoFailure{code: failUnavailable, platform: "tiktok", msg: ep.UnavailableReason}
		}
		seen := make(map[string]bool)
		for _, raw := range append([]string{ep.PlayURL}, ep.dramaFallback...) {
			if len(seen) >= 4 {
				break
			}
			if seen[raw] {
				continue
			}
			seen[raw] = true
			var n int64
			n, err = downloadURLToFile(ctx, raw, dst, true)
			if err == nil || videoFailCode(err) != failDramaMedia || ctx.Err() != nil {
				return n, err
			}
		}
		return 0, err
	}
	return 0, &videoFailure{code: failUnavailable, platform: "tiktok", msg: "本集信息已变化，请重新扫描剧集"}
}
