package creation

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

func TestNationwideCloudAudioMirrorSyncStreamAndJianyingCopyWithoutLAN(t *testing.T) {
	// 1. Simulate the official Huahua Cloud Server (Mode: "server") hosting /data/audio-library
	serverDataDir := t.TempDir()
	serverAudioMirrorDir := filepath.Join(serverDataDir, "hosted-mirror")
	if err := os.MkdirAll(filepath.Join(serverAudioMirrorDir, "热血配乐"), 0o755); err != nil {
		t.Fatal(err)
	}
	wavBytes := synthesizeTestFixtureWAV(24000, 36000)
	if err := os.WriteFile(filepath.Join(serverAudioMirrorDir, "热血配乐", "战神觉醒_150bpm.wav"), wavBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	// Server index still holds original Windows studio LAN UNC paths (\\192.168.110.221\音效库\...)
	serverIdxPath := filepath.Join(serverDataDir, "server_audio_index.json")
	idxPayload := map[string]any{
		"RootPath":  `\\192.168.110.221\音效库`,
		"RootPaths": []string{`\\192.168.110.221\音效库`},
		"UpdatedAt": "2026-12-07 20:00:00",
		"UpdatedBy": "studio-master",
		"Items": []map[string]any{
			{
				"Name":            "战神觉醒_150bpm",
				"FullPath":        `\\192.168.110.221\音效库\热血配乐\战神觉醒_150bpm.wav`,
				"SourceRoot":      `\\192.168.110.221\音效库`,
				"RelativePath":    `热血配乐\战神觉醒_150bpm.wav`,
				"Folder":          "热血配乐",
				"Extension":       "WAV",
				"Kind":            "音乐",
				"DurationSeconds": 1.5,
			},
		},
	}
	rawIdx, _ := json.Marshal(idxPayload)
	if err := os.WriteFile(serverIdxPath, rawIdx, 0o644); err != nil {
		t.Fatal(err)
	}

	cloudSvc, err := NewService(Config{
		DataDir:        serverDataDir,
		Mode:           "server",
		AudioIndexPath: serverIdxPath,
	})
	if err != nil {
		t.Fatalf("NewService cloudSvc: %v", err)
	}
	if _, err := cloudSvc.SaveAudioMirrorConfig(AudioMirrorConfig{
		ServerFilesDir: serverAudioMirrorDir,
		AutoSyncIndex:  true,
	}); err != nil {
		t.Fatalf("SaveAudioMirrorConfig on server: %v", err)
	}

	cloudMux := http.NewServeMux()
	cloudSvc.RegisterWave2CreationRoutes(cloudMux, nil)
	cloudHTTP := httptest.NewServer(cloudMux)
	defer cloudHTTP.Close()

	// 2. Simulate an external nationwide user's desktop client (Mode: "local") with NO LAN SMB share and NO local index
	clientDataDir := t.TempDir()
	clientSvc, err := NewService(Config{
		DataDir:        clientDataDir,
		Mode:           "local",
		AudioIndexPath: filepath.Join(clientDataDir, "nonexistent_local_cache.json"),
	})
	if err != nil {
		t.Fatalf("NewService clientSvc: %v", err)
	}

	// Sync catalog over HTTP from official cloud server
	syncRes, err := clientSvc.SyncAudioIndexFromCloud(context.Background(), cloudHTTP.URL)
	if err != nil {
		t.Fatalf("SyncAudioIndexFromCloud failed: %v", err)
	}
	if syncRes["syncedCount"].(int) != 1 {
		t.Fatalf("expected syncedCount=1, got %+v", syncRes)
	}

	// Search synced catalog on external client
	page := clientSvc.QueryAudioLibraryPaged(AudioQueryOptions{Query: "战神觉醒", Page: 1, PageSize: 20})
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0].BPM != 150 {
		t.Fatalf("expected 1 synced track on external client, got total=%d items=%+v", page.Total, page.Items)
	}

	// 3. External client streams track via HTTP 206 Range -> auto-fetches from cloud mirror & caches locally!
	clientMux := http.NewServeMux()
	clientSvc.RegisterWave2CreationRoutes(clientMux, nil)

	reqStream := httptest.NewRequest(http.MethodGet, "/api/v1/creation/audio-library/stream-v2/idx_00001", nil)
	reqStream.Header.Set("Range", "bytes=0-511")
	recStream := httptest.NewRecorder()
	clientMux.ServeHTTP(recStream, reqStream)
	if recStream.Code != http.StatusPartialContent {
		t.Fatalf("expected HTTP 206 from external client cloud fallback, got %d body=%s", recStream.Code, recStream.Body.String())
	}
	if recStream.Body.Len() != 512 || !bytes.HasPrefix(recStream.Body.Bytes(), []byte("RIFF")) {
		t.Fatalf("expected 512-byte RIFF audio stream, got len=%d", recStream.Body.Len())
	}

	// 4. External client exports track to Jianying material directory -> preserves original Chinese filename!
	jyMaterialDir := filepath.Join(clientDataDir, "jianying_export")
	copyRes, err := clientSvc.CopyAudioToDir("idx_00001", jyMaterialDir)
	if err != nil {
		t.Fatalf("CopyAudioToDir via cloud cache failed: %v", err)
	}
	expectedFile := filepath.Join(jyMaterialDir, "战神觉醒_150bpm.wav")
	copiedBytes, err := os.ReadFile(expectedFile)
	if err != nil {
		t.Fatalf("expected human-readable exported file %s, err=%v (copyRes=%+v)", expectedFile, err, copyRes)
	}
	if !bytes.Equal(copiedBytes, wavBytes) {
		t.Fatalf("copied WAV content mismatch: got %d bytes, want %d bytes", len(copiedBytes), len(wavBytes))
	}
}
