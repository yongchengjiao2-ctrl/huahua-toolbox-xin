package creation

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// DailyCuratedSyncResult summarizes a batch sync of daily curated music into the server-shared Cloud Audio Library.
type DailyCuratedSyncResult struct {
	SyncedAt     string            `json:"syncedAt"`
	CloudDir     string            `json:"cloudDir"`
	AddedCount   int               `json:"addedCount"`
	SkippedCount int               `json:"skippedCount"`
	FailedCount  int               `json:"failedCount"`
	SourcesUsed  []string          `json:"sourcesUsed"`
	Tracks       []CloudAudioTrack `json:"tracks"`
	Errors       []string          `json:"errors,omitempty"`
}

// SyncDailyCuratedToCloud downloads today's curated trending tracks (from local daily folder if present
// AND public Apple Music / iTunes chart previews) directly into the server-shared cloud audio library
// (<DataDir>/audio-cloud/files/) so every team member can play, download, or drag-and-drop them directly.
func (s *Service) SyncDailyCuratedToCloud(ctx context.Context, actorID, actorName string, maxTracks int, customTerms []string) (*DailyCuratedSyncResult, error) {
	if maxTracks <= 0 || maxTracks > 20 {
		maxTracks = 8
	}
	res := &DailyCuratedSyncResult{
		SyncedAt:    time.Now().Format(time.RFC3339),
		CloudDir:    s.audioCloudDir(),
		SourcesUsed: []string{},
		Tracks:      []CloudAudioTrack{},
	}

	// 1. Ingest any real local daily music files from HUAHUA_MUSIC_DAILY or lx-music-data/daily if present
	dailyDirs := []string{
		strings.TrimSpace(os.Getenv("HUAHUA_MUSIC_DAILY")),
	}
	if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
		dailyDirs = append(dailyDirs, filepath.Join(localApp, "HuahuaToolbox", "lx-music-data", "daily"))
	}
	for _, dir := range dailyDirs {
		if dir == "" {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		res.SourcesUsed = append(res.SourcesUsed, "本机每日精品目录: "+dir)
		for _, ent := range entries {
			if ent.IsDir() || len(res.Tracks) >= maxTracks {
				continue
			}
			ext := strings.ToLower(filepath.Ext(ent.Name()))
			if _, ok := cloudUploadAudioExts[ext]; !ok {
				continue
			}
			fullPath := filepath.Join(dir, ent.Name())
			f, fErr := os.Open(fullPath)
			if fErr != nil {
				res.FailedCount++
				continue
			}
			title := strings.TrimSuffix(ent.Name(), filepath.Ext(ent.Name()))
			track, dedup, uErr := s.UploadCloudAudioFromReader(ctx, actorID, actorName, ent.Name(), f, CloudAudioUploadMeta{
				Title:    title,
				Kind:     "音乐",
				Category: "热剧同款",
				Market:   "domestic",
				Tags:     []string{"每日精品", "服务器共享", time.Now().Format("2006-01-02")},
			})
			_ = f.Close()
			if uErr != nil {
				res.FailedCount++
				res.Errors = append(res.Errors, ent.Name()+": "+uErr.Error())
				continue
			}
			if dedup {
				res.SkippedCount++
			} else {
				res.AddedCount++
			}
			if track != nil {
				res.Tracks = append(res.Tracks, *track)
			}
		}
	}

	// 2. Pull live daily curated chart tracks from public iTunes Search / Apple Music previews into server cloud library
	terms := customTerms
	if len(terms) == 0 {
		terms = []string{
			"起风了",
			"古风 纯音乐",
			"悬疑 电影 配乐",
			"抒情 钢琴 纯音乐",
			"cinematic epic trailer",
			"dramatic orchestra ost",
		}
	}

	client := &http.Client{Timeout: 12 * time.Second}
	usedRemote := false
	for _, term := range terms {
		if len(res.Tracks) >= maxTracks {
			break
		}
		q := strings.TrimSpace(term)
		if q == "" {
			continue
		}
		var parsed struct {
			Results []struct {
				TrackName        string `json:"trackName"`
				ArtistName       string `json:"artistName"`
				PreviewURL       string `json:"previewUrl"`
				PrimaryGenreName string `json:"primaryGenreName"`
			} `json:"results"`
		}
		for _, country := range []string{"us", "hk", "cn"} {
			searchURL := "https://itunes.apple.com/search?term=" + url.QueryEscape(q) + "&media=music&entity=song&limit=2&country=" + country
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, searchURL, nil)
			if err != nil {
				continue
			}
			req.Header.Set("User-Agent", "HuahuaToolbox-DailyMusicSync/6.1")
			resp, err := client.Do(req)
			if err != nil {
				continue
			}
			body, rErr := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
			_ = resp.Body.Close()
			if rErr != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
				continue
			}
			parsed.Results = nil
			if json.Unmarshal(body, &parsed) == nil && len(parsed.Results) > 0 {
				break
			}
		}
		if len(parsed.Results) == 0 {
			continue
		}
		for _, item := range parsed.Results {
			if len(res.Tracks) >= maxTracks {
				break
			}
			pURL := strings.TrimSpace(item.PreviewURL)
			if pURL == "" || !strings.HasPrefix(strings.ToLower(pURL), "https://") {
				continue
			}
			aReq, aErr := http.NewRequestWithContext(ctx, http.MethodGet, pURL, nil)
			if aErr != nil {
				continue
			}
			aResp, aErr := client.Do(aReq)
			if aErr != nil {
				res.FailedCount++
				continue
			}
			if aResp.StatusCode < 200 || aResp.StatusCode >= 300 {
				_ = aResp.Body.Close()
				res.FailedCount++
				continue
			}
			usedRemote = true
			cleanTitle := strings.TrimSpace(item.TrackName)
			if cleanTitle == "" {
				cleanTitle = "每日精品配乐"
			}
			safeName := sanitizeDailyAudioFilename(cleanTitle) + ".m4a"
			track, dedup, uErr := s.UploadCloudAudioFromReader(ctx, actorID, actorName, safeName, aResp.Body, CloudAudioUploadMeta{
				Title:    cleanTitle,
				Artist:   strings.TrimSpace(item.ArtistName),
				Kind:     "音乐",
				Category: inferCloudAudioCategory(cleanTitle+" "+q, "音乐", []string{item.PrimaryGenreName, q}),
				Market:   "all",
				Tags:     []string{"每日精品", "服务器共享", time.Now().Format("2006-01-02")},
			})
			_ = aResp.Body.Close()
			if uErr != nil {
				res.FailedCount++
				res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", cleanTitle, uErr))
				continue
			}
			if dedup {
				res.SkippedCount++
			} else {
				res.AddedCount++
			}
			if track != nil {
				res.Tracks = append(res.Tracks, *track)
			}
		}
	}
	if usedRemote {
		res.SourcesUsed = append(res.SourcesUsed, "每日精品热歌自动拉取（已缓存至服务器共享曲库）")
	}
	return res, nil
}

func sanitizeDailyAudioFilename(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		if r == '/' || r == '\\' || r == ':' || r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|' {
			b.WriteRune('_')
		} else {
			b.WriteRune(r)
		}
	}
	out := strings.TrimSpace(b.String())
	if out == "" {
		return "daily_track"
	}
	return out
}
