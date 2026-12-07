package ecosystem

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func lookupITunesAudioPreview(query string) (previewURL, artworkURL, trackName, artistName string) {
	q := strings.TrimSpace(query)
	if q == "" {
		return "", "", "", ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client := newPetDownloadClient()
	client.Timeout = 5 * time.Second

	for _, country := range []string{"cn", "us"} {
		u := "https://itunes.apple.com/search?term=" + url.QueryEscape(q) + "&media=music&entity=song&limit=3&country=" + country
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", "HuahuaToolbox-MusicBridge/6.1")
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
		_ = resp.Body.Close()
		if readErr != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
			continue
		}
		var parsed struct {
			Results []struct {
				TrackName     string `json:"trackName"`
				ArtistName    string `json:"artistName"`
				PreviewURL    string `json:"previewUrl"`
				ArtworkURL100 string `json:"artworkUrl100"`
			} `json:"results"`
		}
		if json.Unmarshal(body, &parsed) != nil {
			continue
		}
		for _, r := range parsed.Results {
			if strings.TrimSpace(r.PreviewURL) != "" {
				return strings.TrimSpace(r.PreviewURL), strings.TrimSpace(r.ArtworkURL100), strings.TrimSpace(r.TrackName), strings.TrimSpace(r.ArtistName)
			}
		}
	}
	return "", "", "", ""
}
