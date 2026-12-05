package assistant831

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/membership"
)

func TestTemplateWhitelistAndFinalSecondDurationRules(t *testing.T) {
	// 1. Strict 5.5.91 template guard
	for _, badTpl := range []string{"", "831-no-music-7.2", "通用831没有音乐7.2版", "sep-19.937", "3d-ss7.9", "other"} {
		if _, err := RequireSupportedTemplate(badTpl); !errors.Is(err, ErrTemplateUnsupported) || !strings.Contains(err.Error(), "请联系管理员增加时长规则") {
			t.Fatalf("expected template %q to be blocked with admin rule hint, got %v", badTpl, err)
		}
	}
	if id, err := RequireSupportedTemplate("通用831专用分镜7.2版"); err != nil || id != SupportedTemplateID {
		t.Fatalf("expected 通用831专用分镜7.2版 to pass, got id=%q err=%v", id, err)
	}

	// 2. Exact final-second extraction (0-6秒, 0—6.5秒,波浪号, mid-shot typo 19—11.5 -> 11.5—13)
	cases := []struct {
		prompt string
		want   float64
	}{
		{"0-6秒：破门拔剑", 6.0},
		{"0—6.5秒：全角横线与小数末秒", 6.5},
		{"0~8.5秒：波浪号区间", 8.5},
		{"0-3秒：起势\n19—11.5秒：中段笔误\n11.5—13秒：最终收势定格", 13.0},
		{"总时长：9.5秒\n人物对峙特写", 9.5},
	}
	for _, tc := range cases {
		got := ParsePromptDuration(tc.prompt)
		if got.Seconds == nil || *got.Seconds != tc.want {
			t.Fatalf("ParsePromptDuration(%q) = %+v, want %v", tc.prompt, got, tc.want)
		}
	}

	// Missing duration must NEVER invent seconds
	if missing := ParsePromptDuration("玄冥长老退至崖边冷笑，无任何秒数标注"); missing.Seconds != nil {
		t.Fatalf("expected nil seconds for prompt without timestamp, got %v", *missing.Seconds)
	}

	// 3. Summary: 120/150/180 min targets + continuous non-overlapping person grouping + empty chapter handling
	chaps := []*ScriptChapter{
		{ID: "c1", Code: "1", Name: "第1章", Shots: []*ScriptShot{{ID: "s1", VideoPrompt: "0-900秒：长段测试A"}, {ID: "s2", VideoPrompt: "0—950.5秒：长段测试B"}}}, // 1850.5s (~30.8m)
		{ID: "c2", Code: "2", Name: "第2章(空章)", Shots: []*ScriptShot{}},                                                                              // Empty chapter must not fragment!
		{ID: "c3", Code: "3", Name: "第3章", Shots: []*ScriptShot{{ID: "s3", VideoPrompt: "0-1780秒：长段测试C"}}},                                          // 1780s (~29.6m)
		{ID: "c4", Code: "4", Name: "第4章", Shots: []*ScriptShot{{ID: "s4", VideoPrompt: "0-3600秒：长段测试D"}}},                                          // 3600s (60m) -> cumulative 7230.5s (>120m!)
	}
	sum, err := SummarizeChaptersDuration(SupportedTemplateID, chaps, 30)
	if err != nil {
		t.Fatalf("SummarizeChaptersDuration: %v", err)
	}
	if sum.TotalSeconds != 7230.5 {
		t.Fatalf("expected 7230.5s total, got %v", sum.TotalSeconds)
	}
	if len(sum.EmptyChapters) != 1 || sum.EmptyChapters[0] != "第2章(空章)" {
		t.Fatalf("expected empty chapter listed explicitly, got %+v", sum.EmptyChapters)
	}
	if len(sum.Targets) != 3 || sum.Targets[0].Minutes != 120 || sum.Targets[0].Status != "reached" {
		t.Fatalf("expected 120m target reached, got %+v", sum.Targets)
	}
	if len(sum.Groups) != 3 {
		t.Fatalf("expected 3 continuous non-overlapping 30m groups, got %d: %+v", len(sum.Groups), sum.Groups)
	}
}

func TestGatewayNormalizationBatchPrecheckBillingAndScriptArchive(t *testing.T) {
	// 1. Gateway normalization to https://w2.831xz.com
	for _, legacy := range []string{"", "http://831xz.com", "https://www.831xz.com", "w1.831xz.com/video"} {
		norm := NormalizeGatewayURL(legacy)
		if !strings.HasPrefix(norm, "https://w2.831xz.com") {
			t.Fatalf("expected %q to normalize to w2.831xz.com, got %q", legacy, norm)
		}
	}

	dir := t.TempDir()
	mem, err := membership.NewEngine(dir)
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	// Top up local-admin with 500 points via built-in test redeem card
	if _, _, err := mem.Redeem("local-admin", "HUAHUA-VIP-2026"); err != nil {
		t.Fatalf("Redeem: %v", err)
	}
	uBefore, _, _, _ := mem.GetState("local-admin")
	availBefore := uBefore.TotalAvailableMicros()

	svc, err := NewService(Config{DataDir: dir, Mode: "local", Membership: mem})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	// 2. Run batch on 40-1 ~ 40-3 with SimulateTransient=true:
	// Seeded 40-1..40-3 has:
	// - 40-1 shot1: already success -> skipped_success (0 charge)
	// - 40-1 shot2: ready (7.5s) -> succeeds
	// - 40-2 shot1: 10 ref images (>9) -> blocked_over_9_refs (0 charge)
	// - 40-2 shot2: missing seconds -> blocked_unknown_duration (0 charge)
	// - 40-2 shot3: ready (6s) -> succeeds
	// - 40-3 shot1: ready (8s) -> transient 429 fail on first run -> refunded automatically!
	batch, err := svc.CreateGenerationBatch("local-admin", CreateGenerationBatchRequest{
		ProjectID:         "scp_seed_831",
		GatewayURL:        "http://www.831xz.com",
		TemplateID:        SupportedTemplateID,
		StartChapter:      "40-1",
		EndChapter:        "40-3",
		Concurrency:       4,
		ContinuousRetry:   true,
		SimulateTransient: true,
	})
	if err != nil {
		t.Fatalf("CreateGenerationBatch: %v", err)
	}
	if batch.GatewayURL != "https://w2.831xz.com" {
		t.Fatalf("expected normalized gateway https://w2.831xz.com, got %s", batch.GatewayURL)
	}
	if batch.BlockedCount != 2 || batch.FailedCount != 1 || batch.SuccessCount != 3 {
		t.Fatalf("unexpected counts: success=%d failed=%d blocked=%d", batch.SuccessCount, batch.FailedCount, batch.BlockedCount)
	}
	// 3 actionable shots (75 pts reserved), 2 succeeded (50 pts settled), 1 failed (25 pts refunded!)
	expectedCharged := int64(50) * membership.MicrocreditScale
	uMid, _, _, _ := mem.GetState("local-admin")
	if availBefore-uMid.TotalAvailableMicros() != expectedCharged {
		t.Fatalf("expected 50 pts net deducted, got %d micros", availBefore-uMid.TotalAvailableMicros())
	}

	// 3. Trigger continuous retry -> recovers the 1 failed shot & settles its 25 pts!
	batch2, err := svc.ControlBatch("local-admin", batch.ID, "enable_continuous")
	if err != nil {
		t.Fatalf("ControlBatch(enable_continuous): %v", err)
	}
	if batch2.FailedCount != 0 || batch2.SuccessCount != 4 || batch2.State != "completed" {
		t.Fatalf("expected retry to recover failed shot, got %+v", batch2)
	}
	htmlBytes, _, err := svc.ExportBatchHTMLReport("local-admin", batch.ID)
	if err != nil || !strings.Contains(string(htmlBytes), "超过模型 9 张上限") {
		t.Fatalf("expected HTML report to explain >9 ref block, err=%v", err)
	}

	// 4. Add manuscript + Search + Archive export
	added, err := svc.SaveManuscriptProject("local-admin", AddScriptRequest{
		Title:      "测试多章新剧",
		Manuscript: "第1章 初遇\n苏沐：久仰大名！\n【镜头1】0-5秒：竹林拔剑。\n第2章 决战\n苏沐：看剑！\n【镜头1】0—7.5秒：剑气纵横。",
	})
	if err != nil || len(added.Chapters) != 2 {
		t.Fatalf("SaveManuscriptProject failed: %v", err)
	}
	hits, err := svc.SearchScript("local-admin", added.ID, "久仰")
	if err != nil || len(hits) != 1 {
		t.Fatalf("SearchScript expected 1 hit, got %d err=%v", len(hits), err)
	}
	mdBytes, fname, _, err := svc.ExportScriptArchive("local-admin", added.ID, "1", "2", "md")
	if err != nil || !strings.HasSuffix(fname, ".md") || !strings.Contains(string(mdBytes), "竹林拔剑") {
		t.Fatalf("ExportScriptArchive failed: fname=%s err=%v", fname, err)
	}
}

func TestBugFix1_ExportBatchHTMLReportNotFoundAndCrossUser403NoRWMutexCrash(t *testing.T) {
	dir := t.TempDir()
	mem, _ := membership.NewEngine(dir)
	mem.EnsureUserAccount("u_alice", "Alice")
	mem.EnsureUserAccount("u_bob", "Bob")

	svc, err := NewService(Config{DataDir: dir, Mode: "server", Membership: mem})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	// 1. Non-existent batchId must return ErrNotFound cleanly without RUnlock/Unlock fatal error
	for i := 0; i < 8; i++ {
		if _, _, err := svc.ExportBatchHTMLReport("u_alice", "b831_does_not_exist"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("expected ErrNotFound, got %v", err)
		}
	}

	// 2. Create a batch owned by Alice, then Bob attempts ExportBatchHTMLReport -> ErrForbidden without RWMutex crash!
	future := time.Now().Add(2 * time.Hour).Format(time.RFC3339)
	aliceBatch, err := svc.CreateGenerationBatch("u_alice", CreateGenerationBatchRequest{
		ProjectID:    "scp_seed_831",
		TemplateID:   SupportedTemplateID,
		StartChapter: "40-3",
		EndChapter:   "40-3",
		ScheduledAt:  future,
	})
	if err != nil {
		t.Fatalf("CreateGenerationBatch: %v", err)
	}

	for i := 0; i < 8; i++ {
		if _, _, err := svc.ExportBatchHTMLReport("u_bob", aliceBatch.ID); !errors.Is(err, ErrForbidden) {
			t.Fatalf("expected ErrForbidden for cross-tenant ExportBatchHTMLReport, got %v", err)
		}
	}

	// 3. Verify lock integrity: Alice can still read HTML report AND write/stop batch without deadlock!
	htmlBytes, _, err := svc.ExportBatchHTMLReport("u_alice", aliceBatch.ID)
	if err != nil || len(htmlBytes) == 0 {
		t.Fatalf("Alice ExportBatchHTMLReport failed: %v", err)
	}
	if _, err := svc.ControlBatch("u_alice", aliceBatch.ID, "stop"); err != nil {
		t.Fatalf("Alice ControlBatch(stop) after report error checks failed: %v", err)
	}
}

func TestBugFix2_Concurrent16GoroutinesControlBatchSingleBillingAndZeroRace(t *testing.T) {
	dir := t.TempDir()
	mem, err := membership.NewEngine(dir)
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	const userID = "u_concurrency"
	mem.EnsureUserAccount(userID, "并发压测员")
	// Redeem 500 permanent points on top of 100 welcome points = 600 points total
	if _, _, err := mem.Redeem(userID, "HUAHUA-VIP-2026"); err != nil {
		t.Fatalf("Redeem: %v", err)
	}
	uStart, _, _, _ := mem.GetState(userID)
	availStart := uStart.TotalAvailableMicros()

	svc, err := NewService(Config{DataDir: dir, Mode: "server", Membership: mem})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	// Project with exactly 1 actionable shot (25 points)
	proj, err := svc.SaveManuscriptProject(userID, AddScriptRequest{
		Title:      "单镜头并发扣费压测剧",
		Manuscript: "# 第1章 独战\n【镜头1】\n0-6秒：林风拔刀一闪。",
	})
	if err != nil {
		t.Fatalf("SaveManuscriptProject: %v", err)
	}

	future := time.Now().Add(1 * time.Hour).Format(time.RFC3339)
	batch, err := svc.CreateGenerationBatch(userID, CreateGenerationBatchRequest{
		ProjectID:    proj.ID,
		TemplateID:   SupportedTemplateID,
		StartChapter: "1",
		EndChapter:   "1",
		ScheduledAt:  future,
	})
	if err != nil {
		t.Fatalf("CreateGenerationBatch(scheduled): %v", err)
	}

	// Fire 16 concurrent ControlBatch("run_now" / "continue") + 8 concurrent readers (ListGenerationBatches & ExportBatchHTMLReport)
	startGate := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		act := "run_now"
		if i%2 == 1 {
			act = "continue"
		}
		go func(action string) {
			defer wg.Done()
			<-startGate
			_, _ = svc.ControlBatch(userID, batch.ID, action)
		}(act)
	}
	for r := 0; r < 8; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-startGate
			for k := 0; k < 5; k++ {
				_ = svc.ListGenerationBatches(userID)
				_, _, _ = svc.ExportBatchHTMLReport(userID, batch.ID)
			}
		}()
	}
	close(startGate)
	wg.Wait()

	uEnd, _, _, _ := mem.GetState(userID)
	netDeducted := availStart - uEnd.TotalAvailableMicros()
	expected25Pts := int64(25) * membership.MicrocreditScale
	if netDeducted != expected25Pts {
		t.Fatalf("DOUBLE-CHARGE FAILURE: expected strictly 25 points (%d micros) deducted for 1-shot batch, got %d micros!",
			expected25Pts, netDeducted)
	}
	if uEnd.ReservedMicros != 0 {
		t.Fatalf("expected 0 leftover reserved micros, got %d", uEnd.ReservedMicros)
	}

	batches := svc.ListGenerationBatches(userID)
	if len(batches) != 1 {
		t.Fatalf("expected 1 batch, got %d", len(batches))
	}
	finalBatch := batches[0]
	if finalBatch.SuccessCount != 1 || finalBatch.SettledMicros != expected25Pts || len(finalBatch.Items) != 1 || finalBatch.Items[0].Attempts != 1 {
		t.Fatalf("unexpected final batch state after 16x concurrent run_now: %+v item=%+v", finalBatch, finalBatch.Items[0])
	}
}

func TestBugFix3_MultiLineShotTimelinesNeverMisclassifiedAsBareSubChapters(t *testing.T) {
	dir := t.TempDir()
	mem, _ := membership.NewEngine(dir)
	svc, err := NewService(Config{DataDir: dir, Mode: "local", Membership: mem})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	manuscript := strings.Join([]string{
		"# 第1章 剑庐试锋",
		"【镜头1】",
		"0—6.5秒：风雪推门",
		"【镜头2】",
		"0-3秒 拔剑；2-9秒 收剑",
		"# 第2章 空章待补分镜",
		"林风：暂无分镜",
	}, "\n")

	proj, err := svc.SaveManuscriptProject("local-admin", AddScriptRequest{
		Title:      "剑庐试锋多行时间轴回归测试",
		Manuscript: manuscript,
	})
	if err != nil {
		t.Fatalf("SaveManuscriptProject: %v", err)
	}
	if len(proj.Chapters) != 2 {
		t.Fatalf("expected exactly 2 chapters (no fake sub-chapters from 0-3秒 / 0—6.5秒), got %d: %+v", len(proj.Chapters), proj.Chapters)
	}
	if len(proj.Chapters[0].Shots) != 2 {
		t.Fatalf("expected Chapter 1 to have 2 shots, got %d", len(proj.Chapters[0].Shots))
	}
	if len(proj.Chapters[1].Shots) != 0 {
		t.Fatalf("expected Chapter 2 to have 0 shots, got %d", len(proj.Chapters[1].Shots))
	}

	sum, err := svc.RunBatchAnalysis("local-admin", RunAnalysisRequest{
		ProjectID:        proj.ID,
		TemplateID:       SupportedTemplateID,
		MinutesPerPerson: 35,
	})
	if err != nil {
		t.Fatalf("RunBatchAnalysis: %v", err)
	}
	// 6.5s + 9.0s = 15.5s
	if sum.TotalSeconds != 15.5 || sum.KnownShots != 2 || sum.MissingShots != 0 {
		t.Fatalf("expected TotalSeconds=15.5 KnownShots=2 MissingShots=0, got total=%v known=%d missing=%d",
			sum.TotalSeconds, sum.KnownShots, sum.MissingShots)
	}
	if len(sum.EmptyChapters) != 1 || sum.EmptyChapters[0] != "第2章 空章待补分镜" {
		t.Fatalf("expected EmptyChapters=[\"第2章 空章待补分镜\"], got %+v", sum.EmptyChapters)
	}

	// Verify creating generation batch finds actionable == 2 and generates both!
	batch, err := svc.CreateGenerationBatch("local-admin", CreateGenerationBatchRequest{
		ProjectID:  proj.ID,
		TemplateID: SupportedTemplateID,
	})
	if err != nil {
		t.Fatalf("CreateGenerationBatch: %v", err)
	}
	if len(batch.Items) != 2 || batch.SuccessCount != 2 || batch.BlockedCount != 0 || batch.FailedCount != 0 {
		t.Fatalf("expected 2 succeeded shots in batch, got %+v", batch)
	}

	// Also verify legitimate bare sub-chapters ("34-1 寒江", "【34-2】断崖") DO split while "3-6.5秒：收招" / "0-5秒：拔刀" do NOT!
	subProj, err := svc.SaveManuscriptProject("local-admin", AddScriptRequest{
		Title: "子章节与小数时间轴混合校验",
		Manuscript: strings.Join([]string{
			"34-1 寒江竹筏",
			"【镜头1】",
			"0-3秒：起手",
			"3-6.5秒：收招",
			"【34-2】断崖决战",
			"【镜头1】",
			"0-5秒：林风拔刀",
		}, "\n"),
	})
	if err != nil {
		t.Fatalf("SaveManuscriptProject(subProj): %v", err)
	}
	if len(subProj.Chapters) != 2 || subProj.Chapters[0].Code != "34-1" || subProj.Chapters[1].Code != "34-2" {
		t.Fatalf("expected 2 sub-chapters 34-1 and 34-2, got %d: %+v", len(subProj.Chapters), subProj.Chapters)
	}
	subSum, err := svc.RunBatchAnalysis("local-admin", RunAnalysisRequest{
		ProjectID:        subProj.ID,
		TemplateID:       SupportedTemplateID,
		MinutesPerPerson: 30,
	})
	if err != nil || subSum.TotalSeconds != 11.5 {
		t.Fatalf("expected 6.5s + 5.0s = 11.5s, got %v err=%v", subSum.TotalSeconds, err)
	}
}
