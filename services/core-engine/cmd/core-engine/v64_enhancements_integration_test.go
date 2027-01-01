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

func TestV64_CleanMetrics_DramaDeleteCascade_CreditsAIPreReview_Workflow_AndJianyingClean(t *testing.T) {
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

	// 1. Item 15: Default GET /api/v1/studio/drama-metrics must NOT leak fake hongguo.demo dramas
	code, metRes := doJSON(http.MethodGet, "/api/v1/studio/drama-metrics", nil)
	if code != http.StatusOK {
		t.Fatalf("GET drama-metrics status=%d", code)
	}
	dramas, _ := metRes["dramas"].([]any)
	if len(dramas) != 0 {
		t.Fatalf("expected 0 fake demo dramas in default GET /api/v1/studio/drama-metrics, got %d: %+v", len(dramas), dramas)
	}

	// 2. Item 17: Create drama in registry + matching drama in metrics -> DELETE with deleteMetrics=true cascades both!
	code, regRes := doJSON(http.MethodPost, "/api/v1/studio/drama-registry", map[string]any{
		"title":         "星河战神",
		"season":        1,
		"totalEpisodes": 80,
		"stage":         "review",
	})
	if code != http.StatusOK {
		t.Fatalf("POST drama-registry status=%d res=%+v", code, regRes)
	}
	regItem, _ := regRes["item"].(map[string]any)
	regID, _ := regItem["id"].(string)
	if regID == "" {
		t.Fatalf("missing registry id: %+v", regRes)
	}

	heat := int64(26800000)
	fav := int64(42000)
	code, _ = doJSON(http.MethodPost, "/api/v1/studio/drama-metrics", map[string]any{
		"group":     "连载主力剧",
		"title":     "星河战神",
		"season":    1,
		"date":      "2026-12-08",
		"heat":      heat,
		"favorites": fav,
	})
	if code != http.StatusOK {
		t.Fatalf("POST drama-metrics status=%d", code)
	}

	code, delRes := doJSON(http.MethodDelete, "/api/v1/studio/dramas/"+regID+"?deleteMetrics=true", nil)
	if code != http.StatusOK || delRes["deletedRegistry"].(float64) < 1 || delRes["deletedMetrics"].(float64) < 1 {
		t.Fatalf("expected cascade delete of registry + metrics, got code=%d res=%+v", code, delRes)
	}
	_, metAfter := doJSON(http.MethodGet, "/api/v1/studio/drama-metrics", nil)
	if afterList, _ := metAfter["dramas"].([]any); len(afterList) != 0 {
		t.Fatalf("expected 0 metrics after cascade delete, got %+v", afterList)
	}

	// 3. Item 23: AI Pre-Review deducts independent recharged/available credits (20 pts) and returns 402 when points < cost
	code, aiRes := doJSON(http.MethodPost, "/api/v1/editing/reviews/ai-prereview", map[string]any{
		"dramaTitle":         "风雪断魂刀",
		"episodeLabel":       "第12集",
		"isLocalBlob":        true,
		"durationMs":         68000,
		"width":              1080,
		"height":             1920,
		"fps":                30,
		"hasAudio":           true,
		"costPoints":         20,
		"rechargePointsOnly": true,
	})
	if code != http.StatusOK || aiRes["pointsDeducted"].(float64) != 20 {
		t.Fatalf("AI pre-review expected 200 with 20 points deducted, got code=%d res=%+v", code, aiRes)
	}
	chk, _ := aiRes["checklist"].([]any)
	if len(chk) < 4 {
		t.Fatalf("expected >=4 AI pre-review checklist items, got %+v", aiRes)
	}

	// Requesting 500 points when local-admin welcome balance (100 - 20 = 80) is insufficient -> MUST return 402 Payment Required!
	// OC-05: 价格只认后台设置，所以先在后台改成 500；网页传的 costPoints 不起作用。
	if code, res := doJSON(http.MethodPut, "/api/v1/admin/membership/scene-pricing", map[string]any{"scene": "ai_video_prereview", "points": 500}); code != http.StatusOK {
		t.Fatalf("PUT scene-pricing status=%d res=%+v", code, res)
	}
	code402, _ := doJSON(http.MethodPost, "/api/v1/editing/reviews/ai-prereview", map[string]any{
		"dramaTitle":   "风雪断魂刀",
		"episodeLabel": "第13集",
		"isLocalBlob":  true,
		"costPoints":   500,
	})
	if code402 != http.StatusPaymentRequired {
		t.Fatalf("expected 402 Payment Required when credits insufficient, got %d", code402)
	}

	// 4. Item 22: Team Review Workflow handoff creates linked DailyWorkTask for assigned member
	code, wfRes := doJSON(http.MethodPost, "/api/v1/editing/reviews/workflow", map[string]any{
		"sessionId":       "rev_seed_ep01",
		"dramaTitle":      "风雪断魂刀",
		"episodeLabel":    "第01集",
		"status":          "needs_revision",
		"statusLabel":     "需返修",
		"actorRole":       "supervisor",
		"targetMember":    "陈子昂",
		"feedbackNote":    "请按时间轴 2 处打点调整字幕安全区与片尾卡点",
		"annotationCount": 2,
		"pendingFixCount": 2,
	})
	if code != http.StatusOK || wfRes["linkedTaskId"] == "" {
		t.Fatalf("review workflow handoff failed: code=%d res=%+v", code, wfRes)
	}

	// 5. Item 27: Jianying BatchMigrateDrafts with cleanSourceData=true exports draft & cleans source data
	srcRoot := filepath.Join(dataDir, "jy_src")
	dstRoot := filepath.Join(dataDir, "jy_dst")
	draftDir := filepath.Join(srcRoot, "测试短剧第01集")
	if err := os.MkdirAll(draftDir, 0o755); err != nil {
		t.Fatal(err)
	}
	payloadBytes := bytes.Repeat([]byte("A"), 64*1024)
	if err := os.WriteFile(filepath.Join(draftDir, "draft_content.json"), []byte(`{"id":"d1","duration":5000000,"tracks":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(draftDir, "heavy_cache.dat"), payloadBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	code, migRes := doJSON(http.MethodPost, "/api/v1/editing/draft-library/batch-migrate", map[string]any{
		"draftPaths":      []string{draftDir},
		"targetDir":       dstRoot,
		"mode":            "move",
		"cleanSourceData": true,
		"createJunction":  false,
	})
	if code != http.StatusOK || migRes["freedBytes"].(float64) < float64(len(payloadBytes)) {
		t.Fatalf("expected batch-migrate cleanSourceData to free >=64KB, got code=%d res=%+v", code, migRes)
	}
	if _, statErr := os.Stat(draftDir); !os.IsNotExist(statErr) {
		t.Fatalf("expected original draftDir to be cleaned out after move+clean, statErr=%v", statErr)
	}
	if _, statErr := os.Stat(filepath.Join(dstRoot, "测试短剧第01集", "draft_content.json")); statErr != nil {
		t.Fatalf("expected exported draft_content.json in dstRoot, err=%v", statErr)
	}
}
