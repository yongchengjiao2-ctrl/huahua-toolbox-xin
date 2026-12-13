package dramaintel

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestLibraryMusic(t *testing.T) {
	data := []MusicItem{
		{Title: "Example", PreviewURL: "https://music.example.invalid/preview/a"},
		{Title: "Example2", SourceName: "日更基线"},
		{Title: "Song", Artist: "Artist", PreviewURL: "https://music.apple.com/us/album/a/1?i=42", BPM: 120, DurationSec: 165, LinkedDramas: []string{"demo"}, HeatScore: 30},
		{Title: "Song", Artist: "Artist", PreviewURL: "https://music.apple.com/us/album/a/1?i=42"},
	}
	items := libraryMusic(data)
	if len(items) != 1 || items[0].BPM != 0 || items[0].DurationSec != 0 || len(items[0].LinkedDramas) != 0 || items[0].HeatScore != 0 || items[0].PreviewURL != "/api/v1/drama-intel/music/preview?country=us&id=42" {
		t.Fatalf("%+v", items)
	}
	if data[2].BPM != 120 {
		t.Fatal("source changed")
	}
	body := []byte(`{"results":[{"trackId":1,"previewUrl":"https://audio.mzstatic.com/1.m4a"},{"trackId":42,"previewUrl":"https://audio.mzstatic.com/42.m4a"},{"trackId":2,"previewUrl":"https://other.invalid/file"}]}`)
	if applePreview(body, 42) != "https://audio.mzstatic.com/42.m4a" || applePreview(body, 2) != "" || applePreview(body, 3) != "" {
		t.Fatal("preview mismatch")
	}
}

func TestMusicPreviewLive(t *testing.T) {
	if os.Getenv("HH_MUSIC_LIVE") == "" {
		t.Skip("network test")
	}
	w := httptest.NewRecorder()
	handleMusicPreview(w, httptest.NewRequest("GET", "/api/v1/drama-intel/music/preview?id=585972803&country=us", nil))
	if w.Code != http.StatusFound {
		t.Fatal(w.Code, w.Body.String())
	}
	req, err := http.NewRequest(http.MethodGet, w.Header().Get("Location"), nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Range", "bytes=0-255")
	resp, err := previewLookup.httpClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 206 && resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode)
	}
	t.Log(resp.StatusCode, resp.Header.Get("Content-Type"), resp.Header.Get("Content-Range"))
}
