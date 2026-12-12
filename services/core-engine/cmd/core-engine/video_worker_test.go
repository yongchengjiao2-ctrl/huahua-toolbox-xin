package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestVideoWorkerSelection(t *testing.T) {
	original := invokeVideoWorker
	t.Cleanup(func() { invokeVideoWorker = original })
	links := []string{"https://b23.tv/one", "https://b23.tv/two"}
	root := t.TempDir()
	invokeVideoWorker = func(ctx context.Context, link string, episode int, dir string, audio bool) (workerReply, error) {
		if episode == 0 {
			return workerReply{Episodes: []scannedEpisode{{Index: 1}, {Index: 7}}}, nil
		}
		if episode != 7 || link != links[1] || !audio {
			t.Fatalf("wrong source: %s, episode %d, audio %v", link, episode, audio)
		}
		path := filepath.Join(dir, "sample.mp3")
		return workerReply{File: path}, os.WriteFile(path, []byte("sample"), 0600)
	}
	mux := http.NewServeMux()
	registerV65Routes(mux, "local", nil)
	post := func(action string, body any, result any) {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/creation/video/"+action, bytes.NewReader(data)))
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), result) != nil {
			t.Fatal(rec.Body.String())
		}
	}
	var scan struct{ Episodes []scannedEpisode }
	post("scan", map[string]any{"urls": links}, &scan)
	if len(scan.Episodes) != 4 || scan.Episodes[3].Index != 4 {
		t.Fatalf("episodes: %+v", scan.Episodes)
	}
	selected := scan.Episodes[3]
	var saved struct{ Items []tiktokDownloadItemResult }
	post("download", map[string]any{"urls": []string{selected.URL}, "playUrls": []string{selected.PlayURL}, "audioOnly": true, "autoNumbering": true, "startEpisode": selected.Index, "outputDir": root}, &saved)
	if len(saved.Items) != 1 || saved.Items[0].SavedPath != filepath.Join(root, "EP04.mp3") || saved.Items[0].SizeBytes != 6 {
		t.Fatalf("download: %+v", saved)
	}
}
