package creation

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"image/jpeg"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/editing"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/timeline"
)

func TestWave2RealAudioLibraryIndexHTTP206AndPathTraversalBlocked(t *testing.T) {
	dir := t.TempDir()
	audioRoot := filepath.Join(dir, "audio_root")
	outsideDir := filepath.Join(dir, "secret_outside")
	if err := os.MkdirAll(filepath.Join(audioRoot, "打斗音效"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outsideDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Write a genuine 1.5s PCM WAV inside allowed root
	wavBytes := synthesizeTestFixtureWAV(24000, 36000)
	realWavPath := filepath.Join(audioRoot, "打斗音效", "刀剑交锋_140bpm.wav")
	if err := os.WriteFile(realWavPath, wavBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	// Write a sensitive non-audio file inside root and a wav outside root to test security guards
	secretTxtInRoot := filepath.Join(audioRoot, "打斗音效", "secret.txt")
	_ = os.WriteFile(secretTxtInRoot, []byte("TOP_SECRET"), 0o644)
	outsideWav := filepath.Join(outsideDir, "outside.wav")
	_ = os.WriteFile(outsideWav, wavBytes, 0o644)

	// Build a custom index containing: 1 valid real wav, 1 traversal attempt, 1 outside-root wav, 1 non-audio .txt
	idxFile := filepath.Join(dir, "test_audio_index.json")
	idxPayload := map[string]any{
		"RootPath":  audioRoot,
		"RootPaths": []string{audioRoot},
		"UpdatedAt": "2026-12-05 20:00:00",
		"UpdatedBy": "test",
		"Items": []map[string]any{
			{
				"Name":            "刀剑交锋_140bpm",
				"FullPath":        realWavPath,
				"SourceRoot":      audioRoot,
				"RelativePath":    `打斗音效\刀剑交锋_140bpm.wav`,
				"Folder":          "打斗音效",
				"Extension":       "WAV",
				"Kind":            "音效",
				"DurationSeconds": 1.5,
			},
			{
				"Name":            "越界音频攻击",
				"FullPath":        filepath.Join(audioRoot, "..", "secret_outside", "outside.wav"),
				"SourceRoot":      audioRoot,
				"RelativePath":    `..\secret_outside\outside.wav`,
				"Folder":          "attack",
				"Extension":       "WAV",
				"Kind":            "音效",
				"DurationSeconds": 1.5,
			},
			{
				"Name":            "非音频后缀攻击",
				"FullPath":        secretTxtInRoot,
				"SourceRoot":      audioRoot,
				"RelativePath":    `打斗音效\secret.txt`,
				"Folder":          "attack",
				"Extension":       "TXT",
				"Kind":            "音效",
				"DurationSeconds": 1.0,
			},
			{
				"Name":            "绝对路径越界",
				"FullPath":        outsideWav,
				"SourceRoot":      "",
				"RelativePath":    "outside.wav",
				"Folder":          "attack",
				"Extension":       "WAV",
				"Kind":            "音效",
				"DurationSeconds": 1.5,
			},
		},
	}
	rawIdx, _ := json.Marshal(idxPayload)
	_ = os.WriteFile(idxFile, rawIdx, 0o644)

	svc, err := NewService(Config{DataDir: dir, Mode: "local", AudioIndexPath: idxFile})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	// 1. Paginated tokenized search + BPM filter
	page := svc.QueryAudioLibraryPaged(AudioQueryOptions{
		Query:    "刀剑 140",
		Kind:     "音效",
		MinBPM:   130,
		MaxBPM:   150,
		Page:     1,
		PageSize: 20,
	})
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0].BPM != 140 {
		t.Fatalf("expected 1 matched track with BPM=140, got total=%d items=%+v", page.Total, page.Items)
	}

	// 2. Real HTTP 206 Partial Content Range streaming!
	mux := http.NewServeMux()
	svc.RegisterWave2CreationRoutes(mux, nil)

	reqRange := httptest.NewRequest(http.MethodGet, "/api/v1/creation/audio-library/stream-v2/idx_00001", nil)
	reqRange.Header.Set("Range", "bytes=0-1023")
	recRange := httptest.NewRecorder()
	mux.ServeHTTP(recRange, reqRange)
	if recRange.Code != http.StatusPartialContent {
		t.Fatalf("expected HTTP 206 Partial Content, got %d body=%s", recRange.Code, recRange.Body.String())
	}
	if recRange.Body.Len() != 1024 || !bytes.HasPrefix(recRange.Body.Bytes(), []byte("RIFF")) {
		t.Fatalf("expected exact 1024-byte RIFF slice, got len=%d", recRange.Body.Len())
	}
	if !strings.HasPrefix(recRange.Header().Get("Content-Range"), "bytes 0-1023/") {
		t.Fatalf("missing Content-Range header: %q", recRange.Header().Get("Content-Range"))
	}

	// 3. Path traversal, non-audio extension, and outside-root attacks MUST be blocked with 403 Forbidden!
	for _, attackID := range []string{"idx_00002", "idx_00003", "idx_00004"} {
		reqAtk := httptest.NewRequest(http.MethodGet, "/api/v1/creation/audio-library/stream-v2/"+attackID, nil)
		recAtk := httptest.NewRecorder()
		mux.ServeHTTP(recAtk, reqAtk)
		if recAtk.Code != http.StatusForbidden {
			t.Fatalf("SECURITY REGRESSION: expected 403 Forbidden for %s, got %d (%s)", attackID, recAtk.Code, recAtk.Body.String())
		}
	}

	// 4. Cue points persistence + Copy-to-dir (Jianying material export)
	savedCues, err := svc.SaveAudioCues("idx_00001", []float64{1.25, 0.45, 0.46})
	if err != nil || len(savedCues) != 2 || savedCues[0] != 0.45 || savedCues[1] != 1.25 {
		t.Fatalf("unexpected saved cues: %v err=%v", savedCues, err)
	}
	jyDir := filepath.Join(dir, "jianying_materials")
	copyRes, err := svc.CopyAudioToDir("idx_00001", jyDir)
	if err != nil || copyRes["destPath"] == "" {
		t.Fatalf("CopyAudioToDir failed: res=%+v err=%v", copyRes, err)
	}
	if _, err := os.Stat(filepath.Join(jyDir, "刀剑交锋_140bpm.wav")); err != nil {
		t.Fatalf("copied audio missing: %v", err)
	}

	// 5. Local folder scanner on a clean service with no cache JSON
	scanDir := filepath.Join(dir, "fresh_sfx_folder")
	_ = os.MkdirAll(scanDir, 0o755)
	_ = os.WriteFile(filepath.Join(scanDir, "重击落雷.wav"), wavBytes, 0o644)
	freshSvc, _ := NewService(Config{DataDir: t.TempDir(), Mode: "local", AudioIndexPath: filepath.Join(dir, "nonexistent.json")})
	scanRes, err := freshSvc.ScanLocalAudioFolder(scanDir)
	if err != nil || scanRes["addedCount"].(int) != 1 {
		t.Fatalf("ScanLocalAudioFolder failed: res=%+v err=%v", scanRes, err)
	}
	scannedPage := freshSvc.QueryAudioLibraryPaged(AudioQueryOptions{Query: "重击落雷"})
	if scannedPage.Total != 1 || scannedPage.Items[0].DurationSeconds < 1.4 {
		t.Fatalf("expected scanned wav duration ~1.5s, got %+v", scannedPage.Items)
	}

	// 6. Real machine check: if 20.1MB %LOCALAPPDATA%\HuahuaToolbox\音乐音效索引只读缓存.json exists, verify ALL 26,942+ tracks load!
	realCache := filepath.Join(os.Getenv("LOCALAPPDATA"), "HuahuaToolbox", "音乐音效索引只读缓存.json")
	if fi, err := os.Stat(realCache); err == nil && fi.Size() > 10*1024*1024 {
		realSvc, err := NewService(Config{DataDir: t.TempDir(), Mode: "local"})
		if err != nil {
			t.Fatalf("NewService real cache: %v", err)
		}
		meta := realSvc.AudioLibraryMeta()
		totalCount := meta["totalCount"].(int)
		if totalCount < 26000 {
			t.Fatalf("expected >= 26,000 real tracks from 音乐音效索引只读缓存.json, got %d", totalCount)
		}
		t.Logf("Verified real machine audio cache loaded %d tracks (music=%d, sfx=%d) from %s",
			totalCount, meta["musicCount"].(int), meta["sfxCount"].(int), meta["mountedIndexLabel"])
	}
}

func TestWave2Copywriting55KBStateMachine18CharBreakAndOffsets(t *testing.T) {
	script := `剧名：风雪断魂刀
第1集
场次：1-1
时间：夜
地点：破庙庭院
人物：林风（22岁，冷峻刀客）、沈青衣（20岁，剑仙）、玄冥长老
人物状态：
林风：22岁，身穿玄色劲装，眼神冰冷
玄冥长老：60岁，黑袍披风，满脸阴鸷
---
正文：
画面：暴风雪呼啸，木门被震碎。
林风（冷冷按刀）：你以为凭你们这几个空架子就能吓唬人但是我告诉你现在走还来得及！
玄冥长老[怒斥]：“交出断魂残卷！”说完抬手挥出幽冥掌。沈青衣：“凭你也配染指师门信物！”
系统音：【叮，检测到敌方杀气暴涨，宿主修为突破！】
△ 林风猛地转身拔刀迎战。
第2集
场次：2-1
旁白（画外音）：风雪未歇，真正的死战才刚刚开始。`

	res, err := ExtractCopywritingFull("", script)
	if err != nil {
		t.Fatalf("ExtractCopywritingFull failed: %v", err)
	}
	if res.ChapterCount != 2 {
		t.Fatalf("expected 2 chapters (第1集, 第2集), got %d", res.ChapterCount)
	}
	if !res.AllVerified || res.FailedCount != 0 {
		t.Fatalf("character-level reverse verification MUST pass 100%%, failed=%d", res.FailedCount)
	}
	// 整句优先；超过 18 字的长句在转折词前断开，不切碎短句
	if !strings.Contains(res.PlainText, "你以为凭你们这几个空架子就能吓唬人\n但是我告诉你现在走还来得及") {
		t.Fatalf("long sentence should break before 但是:\n%s", res.PlainText)
	}
	if !strings.Contains(res.PlainText, "凭你也配染指师门信物") {
		t.Fatalf("short sentence should stay whole:\n%s", res.PlainText)
	}
	for _, ln := range res.Links {
		if ln.CharCount > 18 {
			t.Fatalf("line longer than 18: %q", ln.Segment)
		}
	}
	// Ensure scene cards, cast descriptions, stage directions, and pure sound-only text were stripped!
	for _, forbidden := range []string{"破庙庭院", "身穿玄色劲装", "暴风雪呼啸", "抬手挥出幽冥掌", "猛地转身拔刀"} {
		if strings.Contains(res.PlainText, forbidden) {
			t.Fatalf("non-dialogue content %q leaked into extracted plainText:\n%s", forbidden, res.PlainText)
		}
	}
	// Ensure all spoken turns (including multi-turn line, system voice, narrator) were captured!
	for _, expected := range []string{"空架子", "吓唬人", "交出断魂残卷", "师门信物", "修为突破", "风雪未歇"} {
		if !strings.Contains(res.PlainText, expected) {
			t.Fatalf("expected dialogue fragment %q missing from plainText:\n%s", expected, res.PlainText)
		}
	}
	// Verify every link carries exact sourceStart..sourceEnd offsets pointing back to original script!
	normRunes := []rune(res.NormalizedSource)
	for _, lnk := range res.Links {
		if lnk.SourceLine < 1 || lnk.SourceStart < 0 || lnk.SourceEnd <= lnk.SourceStart || lnk.SourceEnd > len(normRunes) {
			t.Fatalf("invalid source offset on link %+v", lnk)
		}
		if lnk.DocUtf16Start < 0 || lnk.DocUtf16End <= lnk.DocUtf16Start {
			t.Fatalf("invalid UTF-16 offset on link %+v", lnk)
		}
		sliced := string(normRunes[lnk.SourceStart:lnk.SourceEnd])
		if sliced != lnk.SourceExcerpt || subtitleLetters(sliced) != subtitleLetters(lnk.Segment) {
			t.Fatalf("offset mismatch on %q: sliced=%q excerpt=%q", lnk.Segment, sliced, lnk.SourceExcerpt)
		}
		if !lnk.Verified {
			t.Fatalf("link failed verification check: %+v", lnk)
		}
	}

	// Verify structured .docx export AND roundtrip decode via DecodeScriptBytes!
	docxBytes, err := BuildStructuredDialogueDocx("风雪断魂刀", res.Items)
	if err != nil {
		t.Fatalf("BuildStructuredDialogueDocx: %v", err)
	}
	decodedDocx, encDocx, err := DecodeScriptBytes("roundtrip.docx", docxBytes)
	if err != nil || encDocx != "DOCX-OpenXML" || !strings.Contains(decodedDocx, "交出断魂残卷") {
		t.Fatalf("DOCX roundtrip decode failed: enc=%q err=%v text=%q", encDocx, err, decodedDocx)
	}

	// Verify GBK (CP936) decoding ("林风：你好世界" in GBK bytes)
	gbkBytes := []byte{0xC1, 0xD6, 0xB7, 0xE7, 0xA3, 0xBA, 0xC4, 0xE3, 0xBA, 0xC3, 0xCA, 0xC0, 0xBD, 0xE7}
	decodedGBK, encGBK, err := DecodeScriptBytes("gbk_script.txt", gbkBytes)
	if err != nil || encGBK != "GBK-CP936" || decodedGBK != "林风：你好世界" {
		t.Fatalf("GBK CP936 decode failed: enc=%q got=%q err=%v", encGBK, decodedGBK, err)
	}

	// Verify SRT export format
	srt := BuildCopywritingSRT(strings.Split(res.PlainText, "\n"))
	if !strings.Contains(srt, "00:00:00,000 --> ") || !strings.Contains(srt, "交出断魂残卷") {
		t.Fatalf("unexpected SRT output:\n%s", srt)
	}
}

func TestWave2Skills27CombatGunTacticalAnd38BgmZipAndInstall(t *testing.T) {
	svc, err := NewService(Config{DataDir: t.TempDir(), Mode: "local"})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	// 1. Seedance Combat 27-file library check
	combatLib := svc.GetCombatLibrary()
	if !combatLib.Available || combatLib.FileCount != 27 || !combatLib.HasSD05Skill {
		t.Fatalf("expected 27 migrated seedance-combat-prompt files + SD-05 skill, got avail=%v count=%d sd05=%v dir=%s",
			combatLib.Available, combatLib.FileCount, combatLib.HasSD05Skill, combatLib.RootDir)
	}

	// 2. Fixed gun_tactical bug: MUST NOT fall through to wuxia_sword!
	gunRes, err := svc.GenerateCombatPrompts("local-admin", CombatPromptRequest{
		StoryText:      "特警小队破门冲入仓库，在集装箱掩体后与武装匪徒激烈交火，换弹后双人交叉掩护压制目标。",
		Style:          "gun_tactical",
		TargetTotalSec: 24,
		MaxSegmentSec:  15,
	})
	if err != nil {
		t.Fatalf("GenerateCombatPrompts gun_tactical: %v", err)
	}
	if !strings.Contains(gunRes.StyleLabel, "战术枪战") || strings.Contains(gunRes.StyleLabel, "武侠刀剑") {
		t.Fatalf("gun_tactical bug NOT fixed! styleLabel=%q", gunRes.StyleLabel)
	}
	if gunRes.SkillInvocation == "" {
		t.Fatalf("expected populated SkillInvocation from 27-file library")
	}

	// 3. BGM 38-file library check
	bgmLib := svc.GetBgmLibrary()
	if !bgmLib.Available || bgmLib.FileCount != 38 || len(bgmLib.Themes) != 16 || len(bgmLib.StoryBeats) != 7 {
		t.Fatalf("expected 38 migrated bgm-recommender files (16 themes + 7 beats), got avail=%v count=%d themes=%d beats=%d",
			bgmLib.Available, bgmLib.FileCount, len(bgmLib.Themes), len(bgmLib.StoryBeats))
	}
	bgmRes, err := svc.RecommendBGM("local-admin", BGMRecommendRequest{
		ScriptExcerpt: "宗门秘境之中，少年御剑突破金丹渡劫，天雷滚滚反杀宿敌长老！",
	})
	if err != nil {
		t.Fatalf("RecommendBGM: %v", err)
	}
	if !strings.Contains(bgmRes.ThemeMatched, "玄幻仙侠") || len(bgmRes.JianyingKeywords) == 0 || !strings.Contains(bgmRes.SkillInvocation, "剧本情绪BGM推荐") {
		t.Fatalf("BGM 38-file real rule matching failed: theme=%q jy=%v invLen=%d", bgmRes.ThemeMatched, bgmRes.JianyingKeywords, len(bgmRes.SkillInvocation))
	}

	// 4. Standard Skill ZIP export (verify exact 27 & 38 files inside ZIP!)
	for _, tc := range []struct {
		id    string
		count int
	}{{"combat", 27}, {"bgm", 38}} {
		zipBytes, zipName, n, _, err := svc.ExportSkillZip(tc.id, "")
		if err != nil || n != tc.count || !strings.HasSuffix(zipName, ".zip") {
			t.Fatalf("ExportSkillZip(%s) failed: n=%d name=%s err=%v", tc.id, n, zipName, err)
		}
		zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
		if err != nil || len(zr.File) != tc.count {
			t.Fatalf("ZIP archive for %s expected %d entries, got %d err=%v", tc.id, tc.count, len(zr.File), err)
		}
	}

	// 5. One-click Skill Install into custom directory (safe isolated TempDir)
	customInstallDir := filepath.Join(t.TempDir(), "custom_skills")
	instRes, err := svc.InstallSkillToPlatforms("bgm", nil, customInstallDir)
	if err != nil || instRes["fileCount"].(int) != 38 {
		t.Fatalf("InstallSkillToPlatforms failed: res=%+v err=%v", instRes, err)
	}
	if _, err := os.Stat(filepath.Join(customInstallDir, "script-bgm-recommender", "SKILL.md")); err != nil {
		t.Fatalf("installed SKILL.md missing: %v", err)
	}

	// 6. AI Manga Assistant 23-file Chrome MV3 extension status check
	mangaExt := svc.GetMangaExtensionStatus()
	if !mangaExt.Available || mangaExt.FileCount != 23 || !mangaExt.HasDoubaoDownloader {
		t.Fatalf("expected 23-file AI Manga MV3 extension with Doubao downloader, got %+v", mangaExt)
	}
}

func TestWave2PhotoshopProbeSilentJSXAndBuiltinJPGFallback(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewService(Config{DataDir: dir, Mode: "local"})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	// 1. Probe local Adobe Photoshop (should detect F:\文件\ps\Adobe Photoshop 2025\Photoshop.exe on this machine)
	probe := svc.DetectPhotoshop("")
	if _, err := os.Stat(`F:\文件\ps\Adobe Photoshop 2025\Photoshop.exe`); err == nil {
		if !probe.Detected || !strings.Contains(strings.ToLower(probe.ExecutablePath), "photoshop.exe") {
			t.Fatalf("expected Photoshop 2025 detected on host machine, got %+v", probe)
		}
		t.Logf("Detected real Adobe Photoshop: %s (%s via %s)", probe.ExecutablePath, probe.Version, probe.Source)
	}

	// 2. Verify silent ExtendScript .jsx generation + injection resistance
	jsx := BuildSilentPhotoshopBatchJSX(PhotoshopBatchRequest{
		PSDPath:              `D:\templates\封面母版.psd`,
		OutputDir:            `D:\out\covers`,
		LayerName:            `集数"; app.system("calc.exe"); //` + "\u2028",
		ExtraTextLayers:      map[string]string{"剧名": "风雪断魂刀"},
		SmartObjectLayer:     "主视觉智能对象",
		SmartObjectImagePath: `D:\assets\hero.png`,
		EpisodeStart:         1,
		EpisodeEnd:           5,
		Digits:               2,
		Quality:              95,
	})
	if !strings.Contains(jsx, "#target photoshop") || !strings.Contains(jsx, "ExportOptionsSaveForWeb") || !strings.Contains(jsx, "placedLayerReplaceContents") {
		t.Fatalf("generated silent JSX missing expected Photoshop ExtendScript commands")
	}
	if strings.ContainsRune(jsx, '\u2028') || strings.Contains(jsx, "\napp.system(") {
		t.Fatalf("JSX injection guard failed!")
	}

	// 3. Built-in transparent real JPG fallback exports genuine readable JPEG files!
	outDir := filepath.Join(dir, "jpg_covers")
	job, err := svc.StartPhotoshopCoverBatch(PhotoshopBatchRequest{
		OutputDir:          outDir,
		EpisodeStart:       1,
		EpisodeEnd:         3,
		Digits:             2,
		Quality:            92,
		FilePrefix:         "断魂刀",
		Palette:            "crimson_gold",
		AspectRatio:        "9:16",
		UseBuiltinFallback: true,
	})
	if err != nil {
		t.Fatalf("StartPhotoshopCoverBatch fallback failed: %v", err)
	}
	if job.Status != "completed" || job.EngineUsed != "builtin_jpg_fallback" || len(job.OutputFiles) != 3 {
		t.Fatalf("unexpected fallback cover job: %+v", job)
	}
	for _, fpath := range job.OutputFiles {
		f, err := os.Open(fpath)
		if err != nil {
			t.Fatalf("open generated jpg %s: %v", fpath, err)
		}
		cfg, decErr := jpeg.DecodeConfig(f)
		_ = f.Close()
		if decErr != nil || cfg.Width < 360 || cfg.Height < 360 {
			t.Fatalf("invalid JPEG output %s: err=%v cfg=%+v", fpath, decErr, cfg)
		}
	}

	// 4. Verify async Photoshop job status polling from .meow_generation_status.txt & .meow_generation_done.txt
	pollDir := filepath.Join(dir, "ps_poll")
	_ = os.MkdirAll(pollDir, 0o755)
	fakeJob := &CoverBatchJob{
		JobID:      "cov_poll_test",
		Status:     "running",
		EngineUsed: "adobe_photoshop",
		OutputDir:  pollDir,
		TotalCount: 2,
		statusFile: filepath.Join(pollDir, ".meow_generation_status.txt"),
		doneFile:   filepath.Join(pollDir, ".meow_generation_done.txt"),
	}
	svc.coverJobsMu.Lock()
	svc.coverJobs[fakeJob.JobID] = fakeJob
	svc.coverJobsMu.Unlock()

	_ = os.WriteFile(fakeJob.statusFile, []byte("已生成 01.jpg（1 / 2）"), 0o644)
	mid, _ := svc.GetCoverBatchJob(fakeJob.JobID)
	if mid.Status != "running" || !strings.Contains(mid.StatusMessage, "01.jpg") {
		t.Fatalf("expected running progress poll, got %+v", mid)
	}
	_ = os.WriteFile(filepath.Join(pollDir, "01.jpg"), []byte{0xFF, 0xD8, 0xFF}, 0o644)
	_ = os.WriteFile(filepath.Join(pollDir, "02.jpg"), []byte{0xFF, 0xD8, 0xFF}, 0o644)
	_ = os.WriteFile(fakeJob.doneFile, []byte("DONE"), 0o644)
	done, _ := svc.GetCoverBatchJob(fakeJob.JobID)
	if done.Status != "completed" || done.CompletedCount != 2 || len(done.OutputFiles) != 2 {
		t.Fatalf("expected completed poll with 2 files, got %+v", done)
	}
}

func TestWave2VSRProbeAndLocalFFmpegDelogoZeroCredits(t *testing.T) {
	dir := t.TempDir()
	mem, _ := membership.NewEngine(dir)
	code, _, _ := mem.GenerateRedeemCode(300, "pro_monthly", "vsr_zero_credit_test")
	_, _, _ = mem.Redeem("u_vsr", code)

	editSvc, err := editing.NewService(editing.Config{
		DataDir:            dir,
		Mode:               "local",
		WorkspaceConfigDir: filepath.Join("..", "..", "..", "..", "config"),
		Membership:         mem,
	})
	if err != nil {
		t.Fatalf("editing.NewService: %v", err)
	}
	svc, err := NewService(Config{
		DataDir:    dir,
		Mode:       "local",
		Membership: mem,
		Sandbox:    editSvc.Sandbox(),
		Toolchain:  editSvc.Toolchain(),
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	// 1. VSR runtime probe (detects real 74.4MB vsr-embedded.exe & vsr-20261013 on this machine!)
	probe := svc.ProbeVSRRuntime()
	if _, err := os.Stat(filepath.Join(os.Getenv("LOCALAPPDATA"), "花花的工具箱", "tools", "vsr-host", "vsr-embedded.exe")); err == nil {
		if !probe.Available || probe.LauncherSizeMB < 50 {
			t.Fatalf("expected real ~74MB vsr-embedded.exe detected, got %+v", probe)
		}
		t.Logf("Detected real VSR runtime: launcher=%s (%.1f MB) compDir=%s pytorch=%v paddle=%v sttn=%v propainter=%v lama=%v",
			probe.LauncherPath, probe.LauncherSizeMB, probe.ComponentDir,
			probe.Components.PyTorchCUDA, probe.Components.PaddleOCR,
			probe.Components.STTN, probe.Components.ProPainter, probe.Components.LaMa)
	}

	// 2. CRITICAL: Local FFmpeg delogo MUST deduct ZERO credits (no cloud video_inpaint billing!)
	if editSvc.Toolchain().Available {
		if _, err := editSvc.SeedDemoWorkspace(context.Background(), "u_vsr"); err != nil {
			t.Fatalf("SeedDemoWorkspace: %v", err)
		}
		balBefore, _, _, _ := mem.GetState("u_vsr")
		res, err := svc.ExecuteSubtitleRemoval(context.Background(), "u_vsr", SubtitleRemovalRequest{
			InputVideoPath: "media/ep02_letterbox_test.mp4",
			X:              10, Y: 74, Width: 80, Height: 14,
		})
		if err != nil {
			t.Fatalf("ExecuteSubtitleRemoval failed: %v", err)
		}
		balAfter, _, _, _ := mem.GetState("u_vsr")
		if res.ChargedMicros != 0 || res.ChargedPoints != 0 || res.BillingMode != BillingModeFreeOfflineFallback {
			t.Fatalf("REGRESSION: local FFmpeg delogo must charge 0 credits! got mode=%q micros=%d pts=%v",
				res.BillingMode, res.ChargedMicros, res.ChargedPoints)
		}
		if balAfter.TotalAvailableMicros() != balBefore.TotalAvailableMicros() {
			t.Fatalf("REGRESSION: local FFmpeg delogo deducted balance! before=%d after=%d",
				balBefore.TotalAvailableMicros(), balAfter.TotalAvailableMicros())
		}
	}

	// 3. Verify Wave2 HTTP route registration & authWrap wiring
	mux := http.NewServeMux()
	authCalls := 0
	svc.RegisterWave2CreationRoutes(mux, func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			authCalls++
			next(w, r)
		}
	})
	for _, ep := range []string{
		"/api/v1/creation/vsr/probe",
		"/api/v1/creation/skills/combat/library",
		"/api/v1/creation/skills/bgm/library",
		"/api/v1/creation/manga/extension-status",
		"/api/v1/creation/covers/photoshop/probe",
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, ep, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s returned %d: %s", ep, rec.Code, rec.Body.String())
		}
	}
	if authCalls != 5 {
		t.Fatalf("expected authWrap invoked 5 times, got %d", authCalls)
	}

	// Test copywriting extract HTTP endpoint end-to-end
	body := bytes.NewBufferString(`{"title":"测试集","inputText":"第1集\n林风：今日必破此局！"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/creation/copywriting/extract", body)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"allVerified":true`) {
		t.Fatalf("POST /api/v1/creation/copywriting/extract failed: %d %s", rec.Code, rec.Body.String())
	}

	// Test skill zip HTTP endpoint
	recZip := httptest.NewRecorder()
	mux.ServeHTTP(recZip, httptest.NewRequest(http.MethodGet, "/api/v1/creation/skills/export-zip?skill=combat", nil))
	if recZip.Code != http.StatusOK || !bytes.HasPrefix(recZip.Body.Bytes(), []byte("PK\x03\x04")) {
		t.Fatalf("GET export-zip failed: %d len=%d", recZip.Code, recZip.Body.Len())
	}
}

func TestAudioLibraryUNCFailoverBlankNameAndOfflineGraceful(t *testing.T) {
	dir := t.TempDir()
	uncRoot221 := `\\192.168.110.221\短剧项目\四组\音乐音效（全）`
	uncFile221 := uncRoot221 + `\我的短剧音效\短剧bgm及音效\女频\.mp3`
	uncFile220 := `\\192.168.110.220\短剧项目\四组\音乐音效（全）\我的短剧音效\短剧bgm及音效\女频\测试.mp3`

	// 1. validateAudioFileAccess accepts primary 221 AND dual-active failover 220 UNC paths,
	//    normalizes \\?\UNC\ prefix, and STILL blocks traversal & non-audio extensions!
	if got, mime, err := validateAudioFileAccess(uncFile221, uncRoot221, []string{uncRoot221}); err != nil || mime != "audio/mpeg" || got == "" {
		t.Fatalf("expected valid primary UNC path accepted, got path=%q mime=%q err=%v", got, mime, err)
	}
	if got, mime, err := validateAudioFileAccess(uncFile220, "", []string{uncRoot221}); err != nil || mime != "audio/mpeg" || got == "" {
		t.Fatalf("expected dual-active failover 220 UNC path accepted from 221 root, got path=%q mime=%q err=%v", got, mime, err)
	}
	if _, _, err := validateAudioFileAccess(uncRoot221+`\..\secret\evil.mp3`, uncRoot221, []string{uncRoot221}); err == nil {
		t.Fatalf("expected UNC traversal blocked")
	}
	if _, _, err := validateAudioFileAccess(uncRoot221+`\hack.exe`, uncRoot221, []string{uncRoot221}); err == nil {
		t.Fatalf("expected UNC non-audio extension blocked")
	}
	if got := normalizeComparablePath(`\\?\UNC\192.168.110.221\短剧项目\a.mp3`); got != `\\192.168.110.221\短剧项目\a.mp3` {
		t.Fatalf("unexpected normalized extended UNC path: %q", got)
	}

	// 2. Blank Name == "" with bare ".mp3" filename MUST fall back to parent folder + filename (never empty!)
	idxFile := filepath.Join(dir, "blank_name_unc_index.json")
	idxPayload := map[string]any{
		"RootPath":  uncRoot221,
		"RootPaths": []string{uncRoot221},
		"Items": []map[string]any{
			{
				"Name":            "",
				"FullPath":        uncFile221,
				"SourceRoot":      uncRoot221,
				"RelativePath":    `我的短剧音效\短剧bgm及音效\女频\.mp3`,
				"Folder":          `我的短剧音效\短剧bgm及音效\女频`,
				"Extension":       "MP3",
				"Kind":            "音乐",
				"DurationSeconds": 124.13,
			},
		},
	}
	raw, _ := json.Marshal(idxPayload)
	_ = os.WriteFile(idxFile, raw, 0o644)

	svc, err := NewService(Config{DataDir: dir, Mode: "local", AudioIndexPath: idxFile})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	page := svc.QueryAudioLibraryPaged(AudioQueryOptions{Page: 1, PageSize: 20})
	if page.Total != 1 || len(page.Items) != 1 {
		t.Fatalf("expected 1 normalized item, got total=%d", page.Total)
	}
	if strings.TrimSpace(page.Items[0].Name) == "" || !strings.Contains(page.Items[0].Name, "女频") {
		t.Fatalf("expected blank Name fallback containing parent folder '女频', got %q", page.Items[0].Name)
	}
	// Meta always carries reachability / offline fields cleanly without erroring
	if _, ok := page.Meta["reachable"].(bool); !ok {
		t.Fatalf("expected meta.reachable bool, got %+v", page.Meta)
	}
	if _, ok := page.Meta["offline"].(bool); !ok {
		t.Fatalf("expected meta.offline bool, got %+v", page.Meta)
	}
}

func TestCloudSharedAudioUploadDedupStreamDownloadDeleteAndPushLocal(t *testing.T) {
	dir := t.TempDir()
	localRoot := filepath.Join(dir, "local_sfx")
	outsideDir := filepath.Join(dir, "outside_secret")
	_ = os.MkdirAll(localRoot, 0o755)
	_ = os.MkdirAll(outsideDir, 0o755)

	wavA := synthesizeTestFixtureWAV(24000, 36000) // 1.5s
	wavB := synthesizeTestFixtureWAV(24000, 24000) // 1.0s
	localTrackPath := filepath.Join(localRoot, "破晓反击战鼓_132bpm.wav")
	_ = os.WriteFile(localTrackPath, wavB, 0o644)
	outsideWav := filepath.Join(outsideDir, "secret.wav")
	_ = os.WriteFile(outsideWav, wavB, 0o644)

	idxFile := filepath.Join(dir, "local_idx.json")
	idxRaw, _ := json.Marshal(map[string]any{
		"RootPath":  localRoot,
		"RootPaths": []string{localRoot},
		"Items": []map[string]any{
			{
				"Name":            "破晓反击战鼓_132bpm",
				"FullPath":        localTrackPath,
				"SourceRoot":      localRoot,
				"RelativePath":    "破晓反击战鼓_132bpm.wav",
				"Folder":          "",
				"Extension":       "WAV",
				"Kind":            "音乐",
				"DurationSeconds": 1.0,
			},
		},
	})
	_ = os.WriteFile(idxFile, idxRaw, 0o644)

	svc, err := NewService(Config{DataDir: dir, Mode: "local", AudioIndexPath: idxFile})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	mux := http.NewServeMux()
	svc.RegisterWave2CreationRoutes(mux, nil)

	uploadMultipart := func(filename string, data []byte, fields map[string]string, userID, userName string) *httptest.ResponseRecorder {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		fw, err := mw.CreateFormFile("file", filename)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write(data)
		for k, v := range fields {
			_ = mw.WriteField(k, v)
		}
		_ = mw.Close()

		req := httptest.NewRequest(http.MethodPost, "/api/v1/creation/audio-library/cloud/upload", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		if userID != "" {
			req.Header.Set("X-Huahua-User-Id", userID)
		}
		if userName != "" {
			req.Header.Set("X-Huahua-Username", userName)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	// 1. Reject non-audio / disguised executable & HTML script uploads!
	for _, bad := range []struct {
		name string
		data []byte
	}{
		{"malware.exe", []byte("MZ\x90\x00\x03\x00\x00\x00fakepe")},
		{"xss.html", []byte("<!DOCTYPE html><script>alert(1)</script>")},
		{"disguised_html.mp3", []byte("<!DOCTYPE html><html><script>alert(1)</script></html>")},
		{"disguised_pe.wav", []byte("MZ\x90\x00\x03\x00\x00\x00notawav")},
	} {
		rec := uploadMultipart(bad.name, bad.data, nil, "u_alice", "Alice")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("SECURITY: expected 400 rejecting %s, got %d (%s)", bad.name, rec.Code, rec.Body.String())
		}
	}

	// 2. Upload genuine WAV with rich metadata & verify persistence under <DataDir>/audio-cloud/
	recUp := uploadMultipart("逆袭高燃卡点.wav", wavA, map[string]string{
		"title":    "豪门逆袭高燃配乐\r\nEvil-Header: 1",
		"artist":   "花花剧音",
		"kind":     "音乐",
		"category": "逆袭高燃",
		"market":   "domestic",
		"dramaRef": "云端闪婚：顾总宠妻无度",
		"bpm":      "136",
		"tags":     "打脸,高燃,反转",
	}, "u_alice", "Alice")
	if recUp.Code != http.StatusOK {
		t.Fatalf("cloud upload failed: %d %s", recUp.Code, recUp.Body.String())
	}
	var upResp struct {
		OK           bool            `json:"ok"`
		Deduplicated bool            `json:"deduplicated"`
		Track        CloudAudioTrack `json:"track"`
	}
	if err := json.Unmarshal(recUp.Body.Bytes(), &upResp); err != nil || !upResp.OK || upResp.Deduplicated {
		t.Fatalf("unexpected upload resp: err=%v resp=%+v", err, upResp)
	}
	if upResp.Track.ID == "" || upResp.Track.SHA256 == "" || upResp.Track.DurationSeconds < 1.4 || upResp.Track.SampleRate != 24000 {
		t.Fatalf("unexpected uploaded track metadata: %+v", upResp.Track)
	}
	if _, err := os.Stat(filepath.Join(dir, "audio-cloud", "catalog.json")); err != nil {
		t.Fatalf("catalog.json missing: %v", err)
	}

	// 3. Re-upload exact same bytes -> SHA-256 deduplication MUST trigger!
	recDup := uploadMultipart("duplicate_copy.wav", wavA, map[string]string{"title": "重复上传"}, "u_bob", "Bob")
	var dupResp struct {
		Deduplicated bool            `json:"deduplicated"`
		Track        CloudAudioTrack `json:"track"`
	}
	_ = json.Unmarshal(recDup.Body.Bytes(), &dupResp)
	if recDup.Code != http.StatusOK || !dupResp.Deduplicated || dupResp.Track.ID != upResp.Track.ID {
		t.Fatalf("expected SHA-256 dedup hit returning original ID %s, got code=%d resp=%+v", upResp.Track.ID, recDup.Code, dupResp)
	}

	// 4. HTTP 206 Partial Content Range streaming!
	reqRange := httptest.NewRequest(http.MethodGet, upResp.Track.StreamURL, nil)
	reqRange.Header.Set("Range", "bytes=0-511")
	recRange := httptest.NewRecorder()
	mux.ServeHTTP(recRange, reqRange)
	if recRange.Code != http.StatusPartialContent || recRange.Body.Len() != 512 || !bytes.HasPrefix(recRange.Body.Bytes(), []byte("RIFF")) {
		t.Fatalf("expected HTTP 206 512-byte RIFF slice, got %d len=%d", recRange.Code, recRange.Body.Len())
	}

	// 5. Path traversal on cloud stream & download MUST be blocked with 403 Forbidden!
	for _, badURL := range []string{
		"/api/v1/creation/audio-library/cloud/stream/..%2F..%2Fcatalog.json",
		"/api/v1/creation/audio-library/cloud/download/..%2Fcatalog.json",
	} {
		recAtk := httptest.NewRecorder()
		mux.ServeHTTP(recAtk, httptest.NewRequest(http.MethodGet, badURL, nil))
		if recAtk.Code != http.StatusForbidden {
			t.Fatalf("SECURITY: expected 403 on %s, got %d (%s)", badURL, recAtk.Code, recAtk.Body.String())
		}
	}

	// 6. Attachment download (safe Content-Disposition without CRLF injection) + atomic downloadCount++!
	recDl := httptest.NewRecorder()
	mux.ServeHTTP(recDl, httptest.NewRequest(http.MethodGet, upResp.Track.DownloadURL, nil))
	cd := recDl.Header().Get("Content-Disposition")
	if recDl.Code != http.StatusOK || !strings.Contains(cd, "attachment;") || !strings.Contains(cd, "filename*=UTF-8''") || strings.ContainsAny(cd, "\r\n") {
		t.Fatalf("unexpected download response: code=%d cd=%q", recDl.Code, cd)
	}
	qRes := svc.QueryCloudAudio(CloudAudioQueryOptions{Query: "云端闪婚", Market: "domestic", Sort: "downloads"})
	if qRes.Total != 1 || qRes.Items[0].DownloadCount != 1 {
		t.Fatalf("expected downloadCount=1 after download, got total=%d items=%+v", qRes.Total, qRes.Items)
	}

	// 7. Push local track to cloud + reject outside-root filePath with 403!
	pushBody := bytes.NewBufferString(`{"trackId":"idx_00001","category":"逆袭高燃","market":"domestic","dramaRef":"离婚后她惊艳全球"}`)
	reqPush := httptest.NewRequest(http.MethodPost, "/api/v1/creation/audio-library/cloud/push-local", pushBody)
	reqPush.Header.Set("Content-Type", "application/json")
	recPush := httptest.NewRecorder()
	mux.ServeHTTP(recPush, reqPush)
	if recPush.Code != http.StatusOK || !strings.Contains(recPush.Body.String(), "破晓反击战鼓") {
		t.Fatalf("push-local failed: %d %s", recPush.Code, recPush.Body.String())
	}

	atkPushBody, _ := json.Marshal(map[string]any{"filePath": outsideWav})
	reqAtkPush := httptest.NewRequest(http.MethodPost, "/api/v1/creation/audio-library/cloud/push-local", bytes.NewReader(atkPushBody))
	recAtkPush := httptest.NewRecorder()
	mux.ServeHTTP(recAtkPush, reqAtkPush)
	if recAtkPush.Code != http.StatusForbidden {
		t.Fatalf("SECURITY: expected 403 pushing outside-root file, got %d (%s)", recAtkPush.Code, recAtkPush.Body.String())
	}

	// 8. Trending cross-matcher finds our newly pushed cloud track!
	matches := svc.MatchTrendingTracks([]TrendingMatchInput{{ID: "m1", Title: "破晓反击战鼓"}})
	if !matches["m1"].Matched || matches["m1"].SourceType != "cloud" || matches["m1"].CloudTrack == nil {
		t.Fatalf("expected trending match to hit cloud track, got %+v", matches["m1"])
	}

	wrong := svc.MatchTrendingTracks([]TrendingMatchInput{{ID: "partial", Title: "反击"}, {ID: "other", Title: "破晓反击战鼓", Artist: "不同歌手"}})
	if wrong["partial"].Matched || wrong["other"].Matched {
		t.Fatal("unrelated track matched", wrong)
	}

	// 9. Server-mode DELETE permission check: non-uploader non-admin gets 403, uploader succeeds!
	srvSvc, _ := NewService(Config{DataDir: dir, Mode: "server"})
	srvMux := http.NewServeMux()
	srvSvc.RegisterWave2CreationRoutes(srvMux, nil)

	reqDelForbidden := httptest.NewRequest(http.MethodDelete, "/api/v1/creation/audio-library/cloud/"+upResp.Track.ID, nil)
	reqDelForbidden.Header.Set("X-Huahua-User-Id", "u_bob")
	recDelForbidden := httptest.NewRecorder()
	srvMux.ServeHTTP(recDelForbidden, reqDelForbidden)
	if recDelForbidden.Code != http.StatusForbidden {
		t.Fatalf("SECURITY: expected 403 when non-uploader deletes cloud track, got %d (%s)", recDelForbidden.Code, recDelForbidden.Body.String())
	}

	reqDelOK := httptest.NewRequest(http.MethodDelete, "/api/v1/creation/audio-library/cloud/"+upResp.Track.ID, nil)
	reqDelOK.Header.Set("X-Huahua-User-Id", "u_alice")
	recDelOK := httptest.NewRecorder()
	srvMux.ServeHTTP(recDelOK, reqDelOK)
	if recDelOK.Code != http.StatusOK {
		t.Fatalf("expected uploader DELETE 200, got %d (%s)", recDelOK.Code, recDelOK.Body.String())
	}
}

func TestJianyingDirectConnectDraftDiscoveryAndLosslessAudioInsert(t *testing.T) {
	dir := t.TempDir()
	jyRoot := filepath.Join(dir, "JianyingPro Drafts")
	draftDir := filepath.Join(jyRoot, "第12集_高燃反转")
	if err := os.MkdirAll(draftDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Author a rich Jianying draft with existing video, effects, keyframes, and custom unknown fields!
	origDraft := map[string]any{
		"id":                       "draft_ep12_orig",
		"name":                     "第12集_高燃反转",
		"fps":                      30.0,
		"duration":                 5000000, // 5s
		"custom_v9_unknown_field":  map[string]any{"keep": true, "nested": []any{1, 2, "preserved"}},
		"extra_effects_metadata":   "MUST_REMAIN_100_PERCENT_INTACT",
		"canvas_config":            map[string]any{"width": 1080, "height": 1920, "ratio": "9:16"},
		"materials": map[string]any{
			"videos":        []any{map[string]any{"id": "v_mat_1", "material_name": "ep12.mp4", "path": "D:/ep12.mp4", "duration": 5000000}},
			"audios":        []any{},
			"video_effects": []any{map[string]any{"id": "fx_glow_1", "name": "高燃闪白特效"}},
			"stickers":      []any{map[string]any{"id": "stk_1", "name": "花花角标"}},
		},
		"tracks": []any{
			map[string]any{
				"id":   "trk_v_1",
				"type": "video",
				"segments": []any{
					map[string]any{
						"id":               "seg_v_1",
						"material_id":      "v_mat_1",
						"target_timerange": map[string]any{"start": 0, "duration": 5000000},
						"common_keyframes": []any{map[string]any{"property_type": "KFTypeScaleX", "keyframe_list": []any{map[string]any{"time_offset": 1000000, "values": []any{1.15}}}}},
					},
				},
			},
		},
	}
	origBytes, err := timeline.MarshalLosslessJSON(origDraft, true)
	if err != nil {
		t.Fatal(err)
	}
	contentPath := filepath.Join(draftDir, "draft_content.json")
	if err := os.WriteFile(contentPath, origBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	// Setup service with 1 cloud track and 1 local track
	localRoot := filepath.Join(dir, "sfx_root")
	_ = os.MkdirAll(localRoot, 0o755)
	wav1 := synthesizeTestFixtureWAV(24000, 48000) // 2.0s
	wav2 := synthesizeTestFixtureWAV(24000, 24000) // 1.0s
	localSfx := filepath.Join(localRoot, "刀剑重击.wav")
	_ = os.WriteFile(localSfx, wav2, 0o644)

	idxFile := filepath.Join(dir, "idx.json")
	idxBytes, _ := json.Marshal(map[string]any{
		"RootPath":  localRoot,
		"RootPaths": []string{localRoot},
		"Items": []map[string]any{
			{
				"Name":            "刀剑重击",
				"FullPath":        localSfx,
				"SourceRoot":      localRoot,
				"RelativePath":    "刀剑重击.wav",
				"Extension":       "WAV",
				"Kind":            "音效",
				"DurationSeconds": 1.0,
			},
		},
	})
	_ = os.WriteFile(idxFile, idxBytes, 0o644)

	svc, err := NewService(Config{DataDir: dir, Mode: "local", AudioIndexPath: idxFile})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	cloudTrack, _, err := svc.UploadCloudAudioFromReader(context.Background(), "local-admin", "admin", "高燃配乐.wav", bytes.NewReader(wav1), CloudAudioUploadMeta{
		Title:    "高燃配乐",
		Kind:     "音乐",
		Category: "逆袭高燃",
	})
	if err != nil {
		t.Fatalf("UploadCloudAudioFromReader: %v", err)
	}

	mux := http.NewServeMux()
	svc.RegisterWave2CreationRoutes(mux, nil)

	// 1. Discover drafts via HTTP GET /jianying/drafts
	recList := httptest.NewRecorder()
	mux.ServeHTTP(recList, httptest.NewRequest(http.MethodGet, "/api/v1/creation/audio-library/jianying/drafts?draftsRoot="+url.QueryEscape(jyRoot), nil))
	if recList.Code != http.StatusOK {
		t.Fatalf("GET jianying/drafts failed: %d %s", recList.Code, recList.Body.String())
	}
	var listResp JianyingDraftListResult
	if err := json.Unmarshal(recList.Body.Bytes(), &listResp); err != nil || !listResp.Detected || len(listResp.Drafts) != 1 {
		t.Fatalf("expected 1 discovered draft, got err=%v resp=%+v", err, listResp)
	}
	if listResp.Drafts[0].Name != "第12集_高燃反转" || listResp.Drafts[0].DurationSec != 5.0 || listResp.Drafts[0].HasEncryptedMeta {
		t.Fatalf("unexpected draft metadata: %+v", listResp.Drafts[0])
	}

	// 2. Insert cloud track into draft (append_end -> creates first audio track at 0s)
	ins1Body, _ := json.Marshal(map[string]any{
		"sourceType": "cloud",
		"trackId":    cloudTrack.ID,
		"draftDir":   draftDir,
		"mode":       "append_end",
		"volume":     0.85,
	})
	recIns1 := httptest.NewRecorder()
	mux.ServeHTTP(recIns1, httptest.NewRequest(http.MethodPost, "/api/v1/creation/audio-library/jianying/insert", bytes.NewReader(ins1Body)))
	if recIns1.Code != http.StatusOK {
		t.Fatalf("POST jianying/insert #1 failed: %d %s", recIns1.Code, recIns1.Body.String())
	}
	var res1 JianyingInsertAudioResult
	_ = json.Unmarshal(recIns1.Body.Bytes(), &res1)
	if !res1.OK || !res1.CreatedNewTrack || res1.InsertStartSec != 0 || res1.DurationSec < 1.9 {
		t.Fatalf("unexpected insert #1 result: %+v", res1)
	}
	// Verify audio was copied into Resources/huahua_audio/ and backup was written to .huahua-backup/
	if !strings.Contains(filepath.ToSlash(res1.CopiedAudioPath), "/Resources/huahua_audio/") {
		t.Fatalf("expected copied audio inside Resources/huahua_audio, got %q", res1.CopiedAudioPath)
	}
	if _, err := os.Stat(res1.CopiedAudioPath); err != nil {
		t.Fatalf("copied audio missing on disk: %v", err)
	}
	if !strings.Contains(filepath.ToSlash(res1.BackupPath), "/.huahua-backup/draft_content.") {
		t.Fatalf("expected backup inside .huahua-backup/draft_content.<ts>.json, got %q", res1.BackupPath)
	}
	bakBytes, err := os.ReadFile(res1.BackupPath)
	if err != nil || !bytes.Equal(bakBytes, origBytes) {
		t.Fatalf("backup content mismatch: err=%v len=%d vs %d", err, len(bakBytes), len(origBytes))
	}

	// 3. Insert local SFX track at overlapping time 0.5s -> MUST create an independent 2nd audio track!
	ins2Body, _ := json.Marshal(map[string]any{
		"sourceType":      "local",
		"trackId":         "idx_00001",
		"draftDir":        draftDir,
		"mode":            "at_time",
		"insertAtSeconds": 0.5,
		"volume":          1.2,
	})
	recIns2 := httptest.NewRecorder()
	mux.ServeHTTP(recIns2, httptest.NewRequest(http.MethodPost, "/api/v1/creation/audio-library/jianying/insert", bytes.NewReader(ins2Body)))
	if recIns2.Code != http.StatusOK {
		t.Fatalf("POST jianying/insert #2 failed: %d %s", recIns2.Code, recIns2.Body.String())
	}
	var res2 JianyingInsertAudioResult
	_ = json.Unmarshal(recIns2.Body.Bytes(), &res2)
	if !res2.OK || !res2.CreatedNewTrack || res2.InsertStartSec != 0.5 {
		t.Fatalf("expected overlapping at_time insert on independent track at 0.5s, got %+v", res2)
	}

	// 4. Verify lossless raw JSON integrity: ALL unknown keys, video effects, stickers, keyframes preserved 100%!
	updatedBytes, err := os.ReadFile(contentPath)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := timeline.DecodeLosslessJSONObject(updatedBytes)
	if err != nil {
		t.Fatalf("DecodeLosslessJSONObject after insert: %v", err)
	}
	if doc["extra_effects_metadata"] != "MUST_REMAIN_100_PERCENT_INTACT" {
		t.Fatalf("LOSSLESS REGRESSION: unknown top-level field lost!")
	}
	if customMap, ok := doc["custom_v9_unknown_field"].(map[string]any); !ok || customMap["keep"] != true {
		t.Fatalf("LOSSLESS REGRESSION: nested custom_v9_unknown_field lost: %+v", doc["custom_v9_unknown_field"])
	}
	mats := doc["materials"].(map[string]any)
	if len(mats["video_effects"].([]any)) != 1 || len(mats["stickers"].([]any)) != 1 {
		t.Fatalf("LOSSLESS REGRESSION: video_effects or stickers lost!")
	}
	audios := mats["audios"].([]any)
	if len(audios) != 2 {
		t.Fatalf("expected 2 inserted materials.audios entries, got %d", len(audios))
	}
	tracks := doc["tracks"].([]any)
	if len(tracks) != 3 { // 1 original video track + 2 independent audio tracks
		t.Fatalf("expected 3 tracks (1 video + 2 audio), got %d", len(tracks))
	}
	// Verify original video segment keyframes untouched
	vidSegs := tracks[0].(map[string]any)["segments"].([]any)
	if len(vidSegs[0].(map[string]any)["common_keyframes"].([]any)) != 1 {
		t.Fatalf("LOSSLESS REGRESSION: original video segment keyframes lost!")
	}

	// 5. Verify cloud track jianyingImportCount atomically incremented to 1!
	cloudPage := svc.QueryCloudAudio(CloudAudioQueryOptions{Sort: "jianying"})
	if cloudPage.Total != 1 || cloudPage.Items[0].JianyingImportCount != 1 {
		t.Fatalf("expected cloud jianyingImportCount=1, got %+v", cloudPage.Items)
	}

	// 6. Verify server mode forbids direct Jianying draft write!
	srvSvc, _ := NewService(Config{DataDir: dir, Mode: "server"})
	if _, sErr := srvSvc.InsertAudioIntoJianyingDraft(context.Background(), JianyingInsertAudioRequest{
		SourceType: "cloud",
		TrackID:    cloudTrack.ID,
		DraftDir:   draftDir,
	}); sErr == nil {
		t.Fatalf("SECURITY: server mode must block Jianying host draft writes")
	}
}
