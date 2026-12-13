package dramaintel

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var previewCountry = regexp.MustCompile("^[a-z]{2}$")
var previewLookup = NewLiveCollector()

func libraryMusic(items []MusicItem) []MusicItem {
	out := make([]MusicItem, 0, len(items))
	seen := map[string]bool{}
	for _, m := range items {
		u, err := url.Parse(m.PreviewURL)
		if err != nil || strings.HasSuffix(u.Hostname(), ".invalid") || strings.Contains(m.SourceName, "日更基线") || strings.TrimSpace(m.Title) == "" {
			continue
		}
		if u.Hostname() == "music.apple.com" || strings.HasPrefix(m.ID, "itunes_") || strings.HasPrefix(m.ID, "apple_") {
			m.LinkedDramas = nil
			m.PlotScenes = nil
			m.DropHookHint = ""
			m.DurationSec, m.BPM = 0, 0
			m.MoodLabel = ""
			m.CommercialSafe = false
		}
		m.HeatScore, m.GrowthPct, m.RankDelta = 0, 0, 0
		m.HeatDisplay, m.RankDeltaLabel, m.IsNew = "", "", false
		key := strings.ToLower(strings.TrimSpace(m.Title) + "|" + strings.TrimSpace(m.Artist))
		if seen[key] {
			continue
		}
		seen[key] = true
		m.PreviewURL = ""
		if u.Hostname() == "music.apple.com" {
			country := strings.Split(strings.TrimPrefix(u.Path, "/"), "/")[0]
			id := u.Query().Get("i")
			if id == "" && strings.Contains(u.Path, "/song/") {
				id = path.Base(u.Path)
			}
			if n, e := strconv.ParseUint(id, 10, 64); e == nil && n > 0 && previewCountry.MatchString(country) {
				m.PreviewURL = "/api/v1/drama-intel/music/preview?country=" + country + "&id=" + strconv.FormatUint(n, 10)
			}
		}
		out = append(out, m)
	}
	return out
}

func applePreview(body []byte, id uint64) string {
	var data struct {
		Results []struct {
			TrackID    uint64
			PreviewURL string
		}
	}
	if json.Unmarshal(body, &data) != nil {
		return ""
	}
	for _, track := range data.Results {
		u, e := url.Parse(track.PreviewURL)
		if e == nil && track.TrackID == id && u.Scheme == "https" && u.User == nil && u.Port() == "" && (u.Hostname() == "audio-ssl.itunes.apple.com" || strings.HasSuffix(u.Hostname(), ".mzstatic.com")) {
			return u.String()
		}
	}
	return ""
}

func handleMusicPreview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.WriteHeader(405)
		return
	}
	country := r.URL.Query().Get("country")
	id, e := strconv.ParseUint(r.URL.Query().Get("id"), 10, 64)
	if e != nil || id == 0 || !previewCountry.MatchString(country) {
		w.WriteHeader(400)
		return
	}
	target := ""
	for attempt := 0; attempt < 2 && r.Context().Err() == nil; attempt++ {
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		body, _, err := previewLookup.fetchRawURL(ctx, "https://itunes.apple.com/lookup?id="+strconv.FormatUint(id, 10)+"&country="+country)
		cancel()
		if err == nil {
			target = applePreview(body, id)
			break
		}
	}
	if target == "" {
		writeJSONError(w, 502, "暂时无法获取该曲试听，请打开洛雪搜索")
		return
	}
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "private, max-age=300")
	http.Redirect(w, r, target, http.StatusFound)
}
