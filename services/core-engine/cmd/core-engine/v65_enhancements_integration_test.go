package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestV65_ZeroSeeds_ExternalDraftReconnect_VersionDowngrade_AndZeroLeakDialogues(t *testing.T) {
	t.Setenv("HUAHUA_LAN_DISCOVERY_PORT", "0")
	t.Setenv("HUAHUA_DISABLE_AUTO_SCHEDULER", "1")

	dataDir := t.TempDir()
	app, err := BuildApp(AppConfig{
		Mode:    "local",
		DataDir: dataDir,
		WebDir:  resolveCanonicalWebDir(),
	})
	if err != nil {
		t.Fatalf("BuildApp: %v", err)
	}
	defer app.Shutdown()

	srv := httptest.NewServer(app.Handler)
	defer srv.Close()

	doJSON := func(method, path string, body any) (int, map[string]any) {
		var rdr *bytes.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		} else {
			rdr = bytes.NewReader(nil)
		}
		req, err := http.NewRequest(method, srv.URL+path, rdr)
		if err != nil {
			t.Fatalf("NewRequest %s %s: %v", method, path, err)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("Do %s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}

	// 1. Items 12 & 13: Clean install must have ZERO pre-seeded user memos, tasks, registry items, review sessions, cost entries, and favorites!
	for _, check := range []struct {
		path string
		key  string
	}{
		{"/api/v1/studio/memos", "memos"},
		{"/api/v1/studio/daily-work", "tasks"},
		{"/api/v1/studio/drama-registry", "items"},
		{"/api/v1/studio/reviews", "sessions"},
		{"/api/v1/studio/drama-metrics", "dramas"},
		{"/api/v1/studio/cost-ledger", "entries"},
		{"/api/v1/studio/home", "favorites"},
	} {
		code, res := doJSON(http.MethodGet, check.path, nil)
		if code != http.StatusOK {
			t.Fatalf("GET %s failed: status=%d res=%+v", check.path, code, res)
		}
		arr, _ := res[check.key].([]any)
		if len(arr) != 0 {
			t.Fatalf("expected 0 default items for %s (%s), got %d: %+v", check.path, check.key, len(arr), arr)
		}
	}

	// 2. Item 1: External drive migrated Jianying draft scan & 0-space junction/symlink reconnect
	extDrive := filepath.Join(dataDir, "D_Drive_Backup")
	jyRoot := filepath.Join(dataDir, "C_JianyingPro_Drafts")
	extDraft := filepath.Join(extDrive, "霸总短剧第08集")
	if err := os.MkdirAll(extDraft, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(jyRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	highVerDraftJSON := `{
  "id": "draft_v66",
  "new_version": "126.0.0",
  "version": 360000,
  "platform": {"app_id": 3704, "app_version": "6.6.0", "os": "windows"},
  "last_modified_platform": {"app_id": 3704, "app_version": "6.6.0", "os": "windows"},
  "tracks": []
}`
	if err := os.WriteFile(filepath.Join(extDraft, "draft_content.json"), []byte(highVerDraftJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	code, scanRes := doJSON(http.MethodGet, "/api/v1/editing/draft-library/external-scan?externalRoot="+extDrive+"&jianyingRoot="+jyRoot, nil)
	if code != http.StatusOK {
		t.Fatalf("external-scan failed: %d %+v", code, scanRes)
	}
	scanItems, _ := scanRes["items"].([]any)
	if len(scanItems) != 1 {
		t.Fatalf("expected 1 external draft, got %+v", scanRes)
	}

	code, recRes := doJSON(http.MethodPost, "/api/v1/editing/draft-library/reconnect", map[string]any{
		"externalDraftPaths": []string{extDraft},
		"jianyingRoot":       jyRoot,
		"mode":               "junction",
	})
	if code != http.StatusOK || recRes["reconnectedCount"].(float64) != 1 {
		t.Fatalf("reconnect failed: %d %+v", code, recRes)
	}
	if _, err := os.Stat(filepath.Join(jyRoot, "霸总短剧第08集", "draft_content.json")); err != nil {
		t.Fatalf("reconnected link not readable inside Jianying root: %v", err)
	}

	// 3. Item 5: Jianying Draft Version Downgrader (6.6.0 -> 5.9.0 universal + backup restore)
	code, modRes := doJSON(http.MethodPost, "/api/v1/editing/jianying/version-modify", map[string]any{
		"draftPaths": []string{extDraft},
		"preset":     "5.9.0",
	})
	if code != http.StatusOK || modRes["modifiedCount"].(float64) != 1 || modRes["targetAppVersion"] != "5.9.0" {
		t.Fatalf("version-modify 5.9.0 failed: %d %+v", code, modRes)
	}
	code, inspRes := doJSON(http.MethodGet, "/api/v1/editing/jianying/version-inspect?draftsRoot="+extDrive, nil)
	if code != http.StatusOK {
		t.Fatalf("version-inspect failed: %d %+v", code, inspRes)
	}
	inspItems, _ := inspRes["items"].([]any)
	firstInsp, _ := inspItems[0].(map[string]any)
	if firstInsp["appVersion"] != "5.9.0" || firstInsp["newVersion"] != "110.0.0" || firstInsp["hasBackup"] != true {
		t.Fatalf("unexpected modified draft version info: %+v", firstInsp)
	}

	// 4. Item 7: Zero-Leak Raw Script Dialogue Extraction
	rawScript := `第04集 风雪破庙
场景：古刹庭院 夜 外景
人物：萧寒、苏晚
镜号 7.2-01
【屏幕字：大乾禁域·风雪古庙】
△狂风卷起积雪，萧寒猛地推开庙门。
萧寒：（拔剑音效）是谁在门外装神弄鬼？交出寒冰之冠！
镜号 7.2-02
【道具字：玄铁令牌】
苏晚（内心OS）：他战力竟然飙升了3.14倍！（倒吸凉气）
旁白：三年前的恩怨，终究在今夜了结。
△黑衣人冷哼一声：“想拿令牌，先过我这一关！”`

	code, extRes := doJSON(http.MethodPost, "/api/v1/editing/roughcut/extract-dialogues", map[string]any{
		"rawScript": rawScript,
	})
	if code != http.StatusOK {
		t.Fatalf("extract-dialogues failed: %d %+v", code, extRes)
	}
	lines, _ := extRes["lines"].([]any)
	expected := []string{
		"是谁在门外装神弄鬼？",
		"交出寒冰之冠！",
		"他战力竟然飙升了3.14倍！",
		"三年前的恩怨，终究在今夜了结。",
		"想拿令牌，先过我这一关！",
	}
	if len(lines) != len(expected) {
		t.Fatalf("expected %d extracted lines %v, got %d: %v", len(expected), expected, len(lines), lines)
	}
	for i, exp := range expected {
		if lines[i].(string) != exp {
			t.Fatalf("line[%d] mismatch: got %q, want %q", i, lines[i], exp)
		}
	}

	// 5. All-in-One Short Drama Downloader 3.1.0 route alias & yt-dlp discovery
	code, dlErrRes := doJSON(http.MethodPost, "/api/v1/creation/drama-downloader/download", map[string]any{
		"urls": []string{},
	})
	if code != http.StatusBadRequest {
		t.Fatalf("expected 400 on empty urls for /api/v1/creation/drama-downloader/download, got %d %+v", code, dlErrRes)
	}
}

func TestV65_ResolveDramaDownloader310BundledYtDlp(t *testing.T) {
	fakeLocalApp := t.TempDir()
	t.Setenv("LOCALAPPDATA", fakeLocalApp)
	t.Setenv("PATH", "")

	ytBinDir := filepath.Join(fakeLocalApp, "Programs", "全能短剧视频下载器", "resources", "bin")
	if err := os.MkdirAll(ytBinDir, 0o755); err != nil {
		t.Fatal(err)
	}
	fakeYt := filepath.Join(ytBinDir, "yt-dlp.exe")
	if err := os.WriteFile(fakeYt, []byte("stub"), 0o755); err != nil {
		t.Fatal(err)
	}

	got := resolveDramaDownloaderYtDlp()
	if got != fakeYt {
		t.Fatalf("resolveDramaDownloaderYtDlp() = %q, want %q", got, fakeYt)
	}
}

