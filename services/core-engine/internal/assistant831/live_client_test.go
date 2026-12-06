package assistant831

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestLegacyDomainAutoRewriteAndOriginNormalization(t *testing.T) {
	cases := []struct {
		raw        string
		wantURL    string
		wantOrigin string
		wantRewr   bool
	}{
		{"", "https://w2.831xz.com", "https://w2.831xz.com", false},
		{"831xz.com", "https://w2.831xz.com", "https://w2.831xz.com", true},
		{"http://831xz.com", "https://w2.831xz.com", "https://w2.831xz.com", true},
		{"https://www.831xz.com/works", "https://w2.831xz.com/works", "https://w2.831xz.com", true},
		{"http://w1.831xz.com/section?id=1539", "https://w2.831xz.com/section?id=1539", "https://w2.831xz.com", true},
		{"https://user:pass@w1.831xz.com/video-generation/1539/clip-manage/", "https://w2.831xz.com/video-generation/1539/clip-manage", "https://w2.831xz.com", true},
		{"https://w2.831xz.com/section?id=1539", "https://w2.831xz.com/section?id=1539", "https://w2.831xz.com", false},
	}
	for _, tc := range cases {
		gotURL := NormalizeGatewayURL(tc.raw)
		if gotURL != tc.wantURL {
			t.Fatalf("NormalizeGatewayURL(%q) = %q, want %q", tc.raw, gotURL, tc.wantURL)
		}
		gotOrigin := NormalizeGatewayOrigin(tc.raw)
		if gotOrigin != tc.wantOrigin {
			t.Fatalf("NormalizeGatewayOrigin(%q) = %q, want %q", tc.raw, gotOrigin, tc.wantOrigin)
		}
		if gotRewr := isLegacy831DomainRewritten(tc.raw, gotOrigin); gotRewr != tc.wantRewr {
			t.Fatalf("isLegacy831DomainRewritten(%q) = %v, want %v", tc.raw, gotRewr, tc.wantRewr)
		}
	}
}

func TestProbe831Connectivity_MockValidSession302ExpiredAnd502Failure(t *testing.T) {
	// 1. Valid authenticated session mock server
	validSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/", "/section":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("<!doctype html><html><title>831 动画助手</title><body>ok</body></html>"))
		case "/api/getLoginUserInfo",
			"/api/creation/queryByPage",
			"/api/chapter/getAll",
			"/api/modelDetail/getAll",
			"/api/chapterMaterial/queryByType":
			if r.Header.Get("Authorization") != "Bearer valid-jwt-831" {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"code":30007,"msg":"未登录或登录已失效"}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"code":0,"data":{"id":"u831","list":[]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer validSrv.Close()

	client := NewLiveClient(validSrv.URL, validSrv.Client())
	repValid := client.ProbeConnectivity(context.Background(), validSrv.URL, "JSESSIONID=abc; token=valid-jwt-831")
	if !repValid.NetworkReachable || !repValid.SessionValid || repValid.ErrorCode != "" {
		t.Fatalf("expected reachable & valid session, got %+v", repValid)
	}
	if len(repValid.EndpointsChecked) != 7 {
		t.Fatalf("expected 7 endpoints checked across 831 features, got %d", len(repValid.EndpointsChecked))
	}

	// Same server with wrong/missing token -> code 30007 -> SESSION_EXPIRED
	repCode30007 := client.ProbeConnectivity(context.Background(), validSrv.URL, "JSESSIONID=expired")
	if !repCode30007.NetworkReachable || repCode30007.SessionValid || repCode30007.ErrorCode != ErrorCodeSessionExpired {
		t.Fatalf("expected SESSION_EXPIRED on code 30007, got %+v", repCode30007)
	}
	if repCode30007.Message != SessionExpiredChineseMessage {
		t.Fatalf("unexpected session expired message: %q", repCode30007.Message)
	}

	// 2. HTTP 302 redirect to /login mock server -> SESSION_EXPIRED
	redirectSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("<html><body>831 Home</body></html>"))
			return
		}
		http.Redirect(w, r, "https://w2.831xz.com/login?redirect="+r.URL.Path, http.StatusFound)
	}))
	defer redirectSrv.Close()

	client302 := NewLiveClient(redirectSrv.URL, redirectSrv.Client())
	rep302 := client302.ProbeConnectivity(context.Background(), redirectSrv.URL, "JSESSIONID=stale")
	if !rep302.NetworkReachable || rep302.SessionValid || rep302.ErrorCode != ErrorCodeSessionExpired {
		t.Fatalf("expected reachable + SESSION_EXPIRED on 302 /login, got %+v", rep302)
	}
	if !strings.Contains(rep302.Message, "831 登录态已失效") {
		t.Fatalf("expected Chinese login-expired guidance, got %q", rep302.Message)
	}

	// 3. HTTP 502 Bad Gateway network/upstream failure mock server
	badGwSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("502 Bad Gateway"))
	}))
	defer badGwSrv.Close()

	client502 := NewLiveClient(badGwSrv.URL, badGwSrv.Client())
	rep502 := client502.ProbeConnectivity(context.Background(), badGwSrv.URL, "Bearer any")
	if rep502.NetworkReachable || rep502.SessionValid || rep502.ErrorCode != ErrorCodeUpstreamError {
		t.Fatalf("expected unreachable + UPSTREAM_ERROR on 502, got %+v", rep502)
	}
}

func TestLiveClient_FullWorkflow_EpisodesScriptUploadAssetsAnalysisAndRetryBackoff(t *testing.T) {
	var mu sync.Mutex
	chapters := map[string]RemoteChapter{
		"1001": {ID: "1001", CreationID: "1539", Name: "第一章-1", Content: "风雪夜归人", WordCount: 5},
	}
	var nextChapID int64 = 1002
	var mediaAttempts atomic.Int32
	var committedAssetURL string
	var committedAssetImgs string
	assetCards := map[string]map[string]any{
		"card_99": {
			"id":          "card_99",
			"name":        "林风",
			"imgs":        `[{"id":"old_img_1","url":"https://oss.831xz.com/assets/old_linfeng.png","thumbnail":"https://oss.831xz.com/assets/old_linfeng.png","status":2}]`,
			"selectedImg": "https://oss.831xz.com/assets/old_linfeng.png",
		},
	}
	var batchAnalysisChapters []string

	mockMP4 := append([]byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'm', 'p', '4', '2'}, bytes.Repeat([]byte("VIDEOSTREAM"), 1024)...)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Verify auth token header parsed from Cookie or Bearer
		if r.Header.Get("Authorization") != "Bearer tok_live_831" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":30007,"msg":"未登录"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/creation/queryByPage":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"list": []map[string]any{
						{"id": "1539", "creationName": "风雪断魂刀", "chapterCount": len(chapters)},
					},
				},
			})

		case "/api/chapter/getAll":
			mu.Lock()
			list := make([]RemoteChapter, 0, len(chapters))
			for _, ch := range chapters {
				list = append(list, ch)
			}
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": list})

		case "/api/chapter/getDetail":
			id := r.URL.Query().Get("id")
			mu.Lock()
			ch, ok := chapters[id]
			mu.Unlock()
			if !ok {
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 404, "msg": "not found"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": ch})

		case "/api/chapter/add":
			var body struct {
				CreationID string `json:"creationId"`
				Name       string `json:"name"`
				Content    string `json:"content"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			id := atomic.AddInt64(&nextChapID, 1) - 1
			idStr := anyToString(id)
			mu.Lock()
			chapters[idStr] = RemoteChapter{
				ID:         idStr,
				CreationID: body.CreationID,
				Name:       body.Name,
				Content:    body.Content,
				WordCount:  count831Words(body.Content),
			}
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"id": idStr}})

		case "/api/chapterSence/queryByChapterId":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": []map[string]any{
					{"id": "sh_1", "chapterId": r.URL.Query().Get("chapterId"), "title": "镜头1", "videoPrompt": "0-6秒：拔刀", "videoUrl": "https://cdn.example/1.mp4"},
				},
			})

		case "/media/ep1_shot1.mp4":
			// First attempt simulates 502 transient jitter; second attempt succeeds!
			if mediaAttempts.Add(1) == 1 {
				w.WriteHeader(http.StatusBadGateway)
				_, _ = w.Write([]byte("transient 502"))
				return
			}
			w.Header().Set("Content-Type", "video/mp4")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(mockMP4)

		case "/media/login_redirect.mp4":
			http.Redirect(w, r, "/login", http.StatusFound)

		case "/api/support/file/upload":
			if err := r.ParseMultipartForm(4 << 20); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			f, _, err := r.FormFile("file")
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = io.ReadAll(f)
			_ = f.Close()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"fileUrl": "https://oss.831xz.com/assets/hero_linfeng.png"},
			})

		case "/api/chapterMaterial/getDetail":
			id := r.URL.Query().Get("id")
			mu.Lock()
			card, ok := assetCards[id]
			var cardCopy map[string]any
			if ok {
				cardCopy = make(map[string]any, len(card))
				for k, v := range card {
					cardCopy[k] = v
				}
			}
			mu.Unlock()
			if !ok {
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 404, "msg": "asset not found"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": cardCopy})

		case "/api/chapterMaterial/saveOrUpdate":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			id := anyToString(body["id"])
			mu.Lock()
			committedAssetURL = anyToString(body["selectedImg"])
			committedAssetImgs = anyToString(body["imgs"])
			if card, ok := assetCards[id]; ok {
				card["selectedImg"] = committedAssetURL
				card["imgs"] = committedAssetImgs
			}
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": true})

		case "/api/ai/chapter/batchExtractMaterial":
			var body struct {
				ChapterIDs []string `json:"chapterIds"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			batchAnalysisChapters = body.ChapterIDs
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"submitted": body.ChapterIDs}})

		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cli := NewLiveClient(srv.URL, srv.Client())
	cli.BaseBackoff = 15 * time.Millisecond
	cred := "CookieKey=1; token=tok_live_831"
	ctx := context.Background()

	// 1. Works / Chapters / Shots fetch
	works, err := cli.FetchWorks(ctx, cred)
	if err != nil || len(works) != 1 || works[0].ID != "1539" {
		t.Fatalf("FetchWorks failed: works=%+v err=%v", works, err)
	}
	chaps, err := cli.FetchChapters(ctx, "1539", cred)
	if err != nil || len(chaps) != 1 {
		t.Fatalf("FetchChapters failed: %+v err=%v", chaps, err)
	}
	shots, err := cli.FetchChapterShots(ctx, "1001", cred)
	if err != nil || len(shots) != 1 || shots[0].ID != "sh_1" {
		t.Fatalf("FetchChapterShots failed: %+v err=%v", shots, err)
	}

	// 2. Script upload + read-back verification + idempotent skip + conflict guard + default name guard
	upRes, err := cli.UploadScriptChapter(ctx, "1539", "第一章-2", "林风：看刀！风雪骤停。", cred)
	if err != nil || !upRes.Verified || upRes.Skipped || upRes.ChapterID == "" {
		t.Fatalf("UploadScriptChapter failed: res=%+v err=%v", upRes, err)
	}
	// Re-uploading identical content auto-skips cleanly
	skipRes, err := cli.UploadScriptChapter(ctx, "1539", "第一章-2", "林风：看刀！风雪骤停。", cred)
	if err != nil || !skipRes.Skipped || !skipRes.Verified {
		t.Fatalf("expected idempotent skip on identical chapter, got %+v err=%v", skipRes, err)
	}
	// Conflicting content for same title must be blocked
	if _, err := cli.UploadScriptChapter(ctx, "1539", "第一章-2", "完全不同的正文内容", cred); err == nil {
		t.Fatalf("expected conflict error when uploading different content to existing chapter title")
	}
	// Default "第1章" title must be blocked
	if _, err := cli.UploadScriptChapter(ctx, "1539", "第1章", "正文", cred); err == nil {
		t.Fatalf("expected default chapter title 第1章 to be blocked")
	}

	// 3. Episode download with 502 transient jitter -> backoff retry -> succeeds + progress callback!
	destMP4 := filepath.Join(t.TempDir(), "ep1_shot1.mp4")
	var lastDownloaded int64
	dlRes, err := cli.DownloadEpisodeMedia(ctx, srv.URL+"/media/ep1_shot1.mp4", cred, destMP4, func(downloaded, _ int64) {
		lastDownloaded = downloaded
	})
	if err != nil || dlRes.Attempts != 2 || dlRes.BytesWritten != int64(len(mockMP4)) || lastDownloaded != int64(len(mockMP4)) {
		t.Fatalf("DownloadEpisodeMedia backoff retry failed: res=%+v last=%d err=%v", dlRes, lastDownloaded, err)
	}
	savedBytes, err := os.ReadFile(destMP4)
	if err != nil || !bytes.Equal(savedBytes, mockMP4) {
		t.Fatalf("downloaded MP4 mismatch: err=%v len=%d", err, len(savedBytes))
	}
	// Login redirect on media download must return ErrSessionExpired and NOT save HTML!
	badMP4 := filepath.Join(t.TempDir(), "bad.mp4")
	if _, err := cli.DownloadEpisodeMedia(ctx, srv.URL+"/media/login_redirect.mp4", cred, badMP4, nil); !errors.Is(err, ErrSessionExpired) {
		t.Fatalf("expected ErrSessionExpired on media login redirect, got %v", err)
	}
	if _, statErr := os.Stat(badMP4); statErr == nil {
		t.Fatalf("must not write corrupt media file on login redirect")
	}

	// 4. Asset image remote upload + commit + preserve existing imgs + SHA-256 dedup + fail-closed when detail missing
	pngBytes := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d}
	imgURL, marker, skipped, err := cli.UploadAssetImage(ctx, "card_99", "林风.png", pngBytes, "", cred)
	if err != nil || skipped || imgURL != "https://oss.831xz.com/assets/hero_linfeng.png" || committedAssetURL != imgURL {
		t.Fatalf("UploadAssetImage failed: url=%q marker=%q skipped=%v committed=%q err=%v", imgURL, marker, skipped, committedAssetURL, err)
	}
	if !strings.Contains(committedAssetImgs, "old_linfeng.png") || !strings.Contains(committedAssetImgs, "hero_linfeng.png") {
		t.Fatalf("UploadAssetImage must preserve existing images while appending new image, got imgs=%s", committedAssetImgs)
	}
	_, _, skipped2, err := cli.UploadAssetImage(ctx, "card_99", "林风.png", pngBytes, marker, cred)
	if err != nil || !skipped2 {
		t.Fatalf("expected SHA-256 dedup skip, got skipped=%v err=%v", skipped2, err)
	}
	if _, _, _, err := cli.UploadAssetImage(ctx, "card_missing_404", "林风.png", pngBytes, "", cred); err == nil {
		t.Fatalf("UploadAssetImage must fail-closed when /api/chapterMaterial/getDetail fails or card is missing")
	}

	// 5. Batch analysis 1..5 cap enforcement + submit
	if err := cli.TriggerBatchAnalysis(ctx, []string{"1", "2", "3", "4", "5", "6"}, "p1", "m1", "s1", cred); err == nil {
		t.Fatalf("expected >5 chapters batch analysis to be rejected")
	}
	if err := cli.TriggerBatchAnalysis(ctx, []string{"1001", upRes.ChapterID}, "p1", "m1", "s1", cred); err != nil || len(batchAnalysisChapters) != 2 {
		t.Fatalf("TriggerBatchAnalysis failed: chaps=%v err=%v", batchAnalysisChapters, err)
	}
}

func TestBugFixes_ChapterRangeDigitBoundary_SceneMarkers_FullWorkURL_AndAssetConcurrency(t *testing.T) {
	// 1. Chapter range boundary bug: "40-1" must NOT match "40-10"!
	chaps := []*ScriptChapter{
		{ID: "c1", Code: "40-1", Name: "40-1 破阵"},
		{ID: "c2", Code: "40-2", Name: "40-2 交锋"},
		{ID: "c10", Code: "40-10", Name: "40-10 终战"},
	}
	gotRange, err := ResolveChapterRange(chaps, "40-1", "40-1")
	if err != nil || len(gotRange) != 1 || gotRange[0].Code != "40-1" {
		t.Fatalf("ResolveChapterRange(40-1..40-1) leaked into 40-10: got %d chapters (%+v) err=%v", len(gotRange), gotRange, err)
	}

	// 2. Manuscript parsing with BOM, zero-width chars, fullwidth digits, and **场次：1 - 01** markers
	manuscript := "\ufeff\u200b**场次：１ - 01**\n林风：风雪来了。\n【镜头1】0-5秒：雪夜推门。\n场次：1-02\n沈青衣：小心埋伏！\n【镜头1】0-6秒：拔剑戒备。"
	proj, err := ParseManuscriptToProject("local-admin", AddScriptRequest{
		Title:      "场次格式兼容测试",
		Manuscript: manuscript,
	})
	if err != nil || len(proj.Chapters) != 2 || proj.Chapters[0].Code != "1-1" || proj.Chapters[1].Code != "1-2" {
		t.Fatalf("expected 2 chapters 1-1 and 1-2 from 场次 markers, got %+v err=%v", proj, err)
	}
	valRep := ValidateManuscriptForUpload(proj)
	if !valRep.Valid || valRep.ChapterCount != 2 || valRep.TotalWordCount <= 0 {
		t.Fatalf("expected valid manuscript upload report, got %+v", valRep)
	}

	// 3. Full legacy work URL as GatewayURL must NOT corrupt /media/... URLs and must report progress!
	dir := t.TempDir()
	svc, err := NewService(Config{DataDir: dir, Mode: "local"})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	savedProj, err := svc.SaveManuscriptProject("local-admin", AddScriptRequest{
		Title:      "旧作品网址网关测试",
		Manuscript: manuscript,
	})
	if err != nil {
		t.Fatalf("SaveManuscriptProject: %v", err)
	}
	batch, err := svc.CreateGenerationBatch("local-admin", CreateGenerationBatchRequest{
		ProjectID:  savedProj.ID,
		GatewayURL: "http://w1.831xz.com/video-generation/1539/clip-manage/",
		TemplateID: SupportedTemplateID,
	})
	if err != nil {
		t.Fatalf("CreateGenerationBatch: %v", err)
	}
	if batch.GatewayURL != "https://w2.831xz.com/video-generation/1539/clip-manage" {
		t.Fatalf("expected normalized work URL, got %q", batch.GatewayURL)
	}
	if len(batch.Items) != 2 || batch.Items[0].VideoURL != "" || batch.SettledMicros != 0 {
		t.Fatalf("expected NO fabricated media URL and zero fake billing, got url=%q settled=%d", batch.Items[0].VideoURL, batch.SettledMicros)
	}
	if batch.TotalCount != 2 || batch.CompletedCount != 2 || batch.ProgressPercent != 100 || batch.RetryRound != 1 {
		t.Fatalf("unexpected progress fields: total=%d completed=%d pct=%v round=%d",
			batch.TotalCount, batch.CompletedCount, batch.ProgressPercent, batch.RetryRound)
	}

	// 4. Asset upload concurrency + extension-less magic sniffing + whitespace base64 + category scoping
	pngBytes := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x11, 0x22, 0x33, 0x44}
	b64WithNewlines := base64.StdEncoding.EncodeToString(pngBytes)[:6] + "\r\n" + base64.StdEncoding.EncodeToString(pngBytes)[6:]
	cardChar, err := svc.UpsertAssetCard("local-admin", savedProj.ID, "character", "竹林")
	if err != nil {
		t.Fatalf("UpsertAssetCard(character): %v", err)
	}
	cardScene, err := svc.UpsertAssetCard("local-admin", savedProj.ID, "background", "竹林")
	if err != nil {
		t.Fatalf("UpsertAssetCard(background): %v", err)
	}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, _ = svc.ExecuteAssetBatchUpload("local-admin", savedProj.ID, []AssetUploadQueueItem{
				{
					CardName: "竹林",
					Category: "background", // Must only update background card, NOT character card!
					FileName: "scene_no_ext",
					Base64:   b64WithNewlines,
				},
			})
		}()
	}
	wg.Wait()

	cards, err := svc.ListProjectAssets("local-admin", savedProj.ID, "")
	if err != nil {
		t.Fatalf("ListProjectAssets: %v", err)
	}
	var gotChar, gotScene *AssetCard
	for _, c := range cards {
		if c.ID == cardChar.ID {
			gotChar = c
		}
		if c.ID == cardScene.ID {
			gotScene = c
		}
	}
	if gotChar == nil || gotScene == nil {
		t.Fatalf("cards missing after concurrent upload")
	}
	if gotChar.HasImage {
		t.Fatalf("category isolation violated: character card was overwritten by background upload")
	}
	if !gotScene.HasImage || gotScene.Busy || !strings.HasSuffix(gotScene.FileID, ".png") {
		t.Fatalf("expected background card uploaded & not stuck busy, got %+v", gotScene)
	}
}

func TestRealLiveProbe_W2831xzConnectivity(t *testing.T) {
	// Real live network probe against https://w2.831xz.com (also exercises legacy rewrite from http://w1.831xz.com).
	// Automatically bypasses Clash Meta TUN via PhysicalLANDirectHTTPClient when system default routing resets TLS.
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	rep := Probe831Connectivity(ctx, "http://w1.831xz.com/works", "")
	if rep.NormalizedOrigin != DefaultGatewayOrigin || !rep.DomainRewritten {
		t.Fatalf("expected legacy w1.831xz.com rewritten to %s, got origin=%q rewritten=%v",
			DefaultGatewayOrigin, rep.NormalizedOrigin, rep.DomainRewritten)
	}
	t.Logf("LIVE 831 PROBE | original=%s -> normalized=%s | dnsMs=%d ips=%v | reachable=%v viaPhysicalLanDirect=%v physicalLanIp=%s connectedIp=%s httpStatus=%d sessionValid=%v latencyMs=%d tls=%s errCode=%s msg=%s",
		rep.OriginalURL, rep.NormalizedOrigin, rep.DNSLatencyMs, rep.ResolvedIPs,
		rep.NetworkReachable, rep.ViaPhysicalLANDirect, rep.PhysicalLANIP, rep.ConnectedIP, rep.HTTPStatus,
		rep.SessionValid, rep.LatencyMs, rep.TLSVersion, rep.ErrorCode, rep.Message)
	for _, ep := range rep.EndpointsChecked {
		t.Logf("  EP [%s] %s -> reachable=%v http=%d viaLan=%v ip=%s loc=%q apiCode=%q session=%s latency=%dms err=%q detail=%q",
			ep.FeatureKey, ep.Path, ep.Reachable, ep.HTTPStatus, ep.ViaPhysicalLANDirect, ep.ConnectedIP,
			ep.RedirectLocation, ep.APICode, ep.SessionStatus, ep.LatencyMs, ep.Error, ep.Detail)
	}
}
