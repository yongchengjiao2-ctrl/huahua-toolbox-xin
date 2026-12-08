package yingce

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/membership"
)

type mockStudioCanvasBridge struct {
	mu      sync.Mutex
	rooms   map[string]StudioCanvasSummary
	nodes   map[string][]StudioCanvasNodeSpec
	edges   map[string][]StudioCanvasEdgeSpec
	bundles map[string][]byte
	seq     int
}

func newMockStudioCanvasBridge() *mockStudioCanvasBridge {
	return &mockStudioCanvasBridge{
		rooms: map[string]StudioCanvasSummary{
			"room-main-studio": {
				ID:        "room-main-studio",
				Name:      "影策·第一集多人协同分镜主画布",
				OwnerID:   "local-admin",
				NodeCount: 5,
				EdgeCount: 4,
				MaxX:      410,
				MaxY:      510,
				UpdatedAt: time.Now(),
			},
		},
		nodes:   make(map[string][]StudioCanvasNodeSpec),
		edges:   make(map[string][]StudioCanvasEdgeSpec),
		bundles: make(map[string][]byte),
	}
}

func (m *mockStudioCanvasBridge) ListCanvasRooms(userID string, isAdmin bool) []StudioCanvasSummary {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []StudioCanvasSummary
	for _, r := range m.rooms {
		out = append(out, r)
	}
	return out
}

func (m *mockStudioCanvasBridge) CreateCanvasRoom(name, userID, displayName string) (StudioCanvasSummary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.seq++
	id := fmt.Sprintf("room-mock-%d", m.seq)
	s := StudioCanvasSummary{
		ID:        id,
		Name:      name,
		OwnerID:   userID,
		UpdatedAt: time.Now(),
	}
	m.rooms[id] = s
	return s, nil
}

func (m *mockStudioCanvasBridge) RenameCanvasRoom(roomID, newName, userID string, isAdmin bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.rooms[roomID]
	if !ok {
		return ErrStudioNotFound
	}
	r.Name = newName
	m.rooms[roomID] = r
	return nil
}

func (m *mockStudioCanvasBridge) DeleteCanvasRoom(roomID, userID string, isAdmin bool) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.rooms[roomID]
	if !ok {
		return "", ErrStudioNotFound
	}
	delete(m.rooms, roomID)
	return r.Name, nil
}

func (m *mockStudioCanvasBridge) ExportCanvasBundle(roomID, userID string, isAdmin bool) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return json.Marshal(map[string]any{
		"roomId": roomID,
		"nodes":  m.nodes[roomID],
		"edges":  m.edges[roomID],
	})
}

func (m *mockStudioCanvasBridge) ImportCanvasBundle(roomID, userID, actor string, isAdmin bool, rawJSON []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.bundles[roomID] = rawJSON
	return nil
}

func (m *mockStudioCanvasBridge) ImportNodesToCanvas(roomID, userID, actor string, isAdmin bool, nodes []StudioCanvasNodeSpec, edges []StudioCanvasEdgeSpec) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.rooms[roomID]
	if !ok {
		return nil, ErrStudioNotFound
	}
	var ids []string
	for _, n := range nodes {
		m.nodes[roomID] = append(m.nodes[roomID], n)
		ids = append(ids, n.ID)
		if n.X > r.MaxX {
			r.MaxX = n.X
		}
		if n.Y > r.MaxY {
			r.MaxY = n.Y
		}
	}
	m.edges[roomID] = append(m.edges[roomID], edges...)
	r.NodeCount += len(nodes)
	r.EdgeCount += len(edges)
	m.rooms[roomID] = r
	return ids, nil
}

func setupTestDramaStudio(t *testing.T) (*DramaStudioStore, *TaskManager, *mockStudioCanvasBridge) {
	t.Helper()
	dir := t.TempDir()
	reg, err := NewRegistry(RegistryOptions{})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	channels, err := NewChannelStore(dir, reg)
	if err != nil {
		t.Fatalf("NewChannelStore: %v", err)
	}
	mem, err := membership.NewEngine(dir)
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	mem.EnsureUserAccount("user_director", "测试导演")
	tm, err := NewTaskManager(dir, reg, channels, mem, nil)
	if err != nil {
		t.Fatalf("NewTaskManager: %v", err)
	}
	cb := newMockStudioCanvasBridge()
	sb := func(ids []string) []StudioSkillSummary {
		var out []StudioSkillSummary
		for _, id := range ids {
			out = append(out, StudioSkillSummary{
				ID:             id,
				Name:           "短剧黄金3秒钩子Skill",
				Category:       "分镜剧本",
				Purpose:        "强化开场冲突",
				PromptTemplate: "前三秒必须出现动作爆点",
			})
		}
		return out
	}
	ds, err := NewDramaStudioStore(dir, tm, cb, sb)
	if err != nil {
		t.Fatalf("NewDramaStudioStore: %v", err)
	}
	return ds, tm, cb
}

func TestYingceStudioTemplatesExtractionAndPurePromptInvariants(t *testing.T) {
	ds, _, _ := setupTestDramaStudio(t)
	ctx := context.Background()

	// 1. Novel import auto-splits chapters
	proj, err := ds.CreateProject("user_director", "测试导演", CreateProjectInput{
		Mode:          "novel_text",
		Name:          "《寒渊试剑》",
		AspectRatio:   "9:16",
		StylePresetID: "style-xianxia-3d",
		NovelText: `第1章 破庙论剑
荒山古庙内，无尘大师捻动檀木佛珠道：“张无忌施主，门外围观群众已散，唯有黑衣护卫仍在窥伺。”
张无忌按住霜华古剑冷声道：“既然来了，何必藏头露尾！”

第2章 剑气破云
山巅风雪之中，两人并肩迎敌。`,
	})
	if err != nil {
		t.Fatalf("CreateProject novel_text: %v", err)
	}
	if proj.Stats.ChapterCount != 2 {
		t.Fatalf("expected 2 split chapters, got %d", proj.Stats.ChapterCount)
	}

	detail, err := ds.GetProjectDetail(proj.ID, "user_director", false)
	if err != nil {
		t.Fatalf("GetProjectDetail: %v", err)
	}
	chapters := detail["chapters"].([]*DramaChapter)
	ch1ID := chapters[0].ID

	// 2. Test all 3 character extraction templates ("four-panel", "side-portrait", "original")
	// and verify bug-fix invariants: "无尘大师" / "张无忌" names preserved, "围观群众" / "黑衣护卫" preserved!
	cands, _, err := ds.ExtractChapterAssets(ctx, proj.ID, ch1ID, "four-panel", "", "user_director", "测试导演", false)
	if err != nil {
		t.Fatalf("ExtractChapterAssets four-panel: %v", err)
	}
	foundWuchen := false
	foundGroup := false
	for _, c := range cands {
		if strings.Contains(c.Name, "无尘") {
			foundWuchen = true
			if !strings.Contains(c.MultiViewPrompt, "[22.摄影排版指令]：横向四栏") {
				t.Fatalf("expected four-panel [22.摄影排版指令] in prompt, got: %s", c.MultiViewPrompt)
			}
		}
		if c.Name == "围观群众" || c.Name == "黑衣护卫" {
			foundGroup = true
		}
	}
	if !foundWuchen {
		t.Fatalf("expected character name starting with '无' (无尘大师) to be preserved intact")
	}
	if !foundGroup {
		t.Fatalf("expected group characters (围观群众 / 黑衣护卫) to be extracted as independent role cards")
	}

	// Verify side-portrait template prompt contract
	spPrompt := FormatCharacterMultiViewPrompt("side-portrait", proj.StyleProfile, "无尘大师", "苦行僧", "方脸", "高大", "僧袍", "佛珠")
	if !strings.Contains(spPrompt, "同一角色两视图") || !strings.Contains(spPrompt, "约占画面50%") {
		t.Fatalf("side-portrait prompt contract mismatch: %s", spPrompt)
	}

	// 3. Confirm candidate -> formal ProjectAsset, then merge a second candidate into it (v1 -> v2)
	var charCandID string
	for _, c := range cands {
		if c.Category == "character" {
			charCandID = c.ID
			break
		}
	}
	confirmedAsset, err := ds.ReviewCandidate(proj.ID, charCandID, "user_director", false, ReviewCandidateInput{
		Action: "confirm_new",
	})
	if err != nil || confirmedAsset == nil {
		t.Fatalf("ReviewCandidate confirm_new: %v", err)
	}
	if confirmedAsset.CurrentVersion != 1 || len(confirmedAsset.Versions) != 1 {
		t.Fatalf("expected v1 asset, got v%d", confirmedAsset.CurrentVersion)
	}

	// Isolated Turnaround Sheet Image Generation -> v2 with mediaUrl!
	genAsset, imgTask, err := ds.GenerateAssetImage(ctx, proj.ID, confirmedAsset.ID, "", "16:9", "user_director", "测试导演", false)
	if err != nil {
		t.Fatalf("GenerateAssetImage: %v", err)
	}
	if genAsset.CurrentVersion != 2 || genAsset.CoverURL == "" || imgTask.MediaURL == "" {
		t.Fatalf("expected v2 with generated coverUrl, got v%d url=%q", genAsset.CurrentVersion, genAsset.CoverURL)
	}

	// 4. Test DerivePureVideoPrompt bug-fix invariant: dialogue containing '─' or '│' MUST NOT be stripped!
	scriptWithBoxCharsInDialogue := `镜头1（预估本镜：4.0秒 ｜ 本Seq累加: 约4.0秒）：
【全息周边环境、光源投影、坐标体态锁、180度轴线站位与机位俯视图】：
┌──────────┐
│  (无尘)  │
└──────────┘
【分镜详情】：
- 🎥 机位与构图：近景推特写。
- 💬 台词：无尘大师：生死界限──就在这一线│之间！`
	pure := DerivePureVideoPrompt(scriptWithBoxCharsInDialogue)
	if !strings.Contains(pure, "生死界限──就在这一线│之间！") {
		t.Fatalf("DerivePureVideoPrompt stripped dialogue containing ─ or │! got: %s", pure)
	}
	if strings.Contains(pure, "┌──") {
		t.Fatalf("DerivePureVideoPrompt failed to strip ASCII diagram box border: %s", pure)
	}
}

func TestContinuousCinemaStoryboard3StageSendToCanvasZipAnd5DHistory(t *testing.T) {
	ds, _, cb := setupTestDramaStudio(t)
	ctx := context.Background()

	// Create two assets sharing an alias "黑衣客" plus a distinct character "沈青璃" to verify:
	// (a) valid @[asset:ID] binding
	// (b) negated mention exclusion ("不见沈青璃" must NOT bind @[asset:...])
	// (c) shared alias ambiguity warning ("【素材引用待核对】")
	proj, err := ds.CreateProject("user_director", "测试导演", CreateProjectInput{
		Mode:        "blank",
		Name:        "《夜雨江湖》",
		AspectRatio: "9:16",
	})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	detail, _ := ds.GetProjectDetail(proj.ID, "user_director", false)
	ch1 := detail["chapters"].([]*DramaChapter)[0]

	src := "古庙大殿内，沈青璃拔剑而立。\n窗外空巷寂静，不见沈青璃的踪影，黑衣客一闪而过。"
	_, err = ds.UpsertChapter(proj.ID, "user_director", false, UpsertChapterInput{
		ID:         ch1.ID,
		Title:      "第1集：夜雨惊变",
		SourceText: &src,
	})
	if err != nil {
		t.Fatalf("UpsertChapter: %v", err)
	}

	aShen, _ := ds.UpsertProjectAsset(proj.ID, "user_director", false, UpsertProjectAssetInput{
		Category: "character",
		Name:     "沈青璃",
		Prompt:   "玄衣女剑客沈青璃",
	})
	_, _ = ds.UpsertProjectAsset(proj.ID, "user_director", false, UpsertProjectAssetInput{
		Category: "character",
		Name:     "玄冥左使",
		Aliases:  []string{"黑衣客"},
		Prompt:   "左使设定",
	})
	_, _ = ds.UpsertProjectAsset(proj.ID, "user_director", false, UpsertProjectAssetInput{
		Category: "character",
		Name:     "暗影刺客",
		Aliases:  []string{"黑衣客"},
		Prompt:   "刺客设定",
	})

	// Convert to screenplay & test Drama Workshop + Backup Restore
	scrCh, _, err := ds.ConvertChapterToScreenplay(ctx, proj.ID, ch1.ID, "user_director", "测试导演", "", false)
	if err != nil || scrCh.ScreenplayText == "" {
		t.Fatalf("ConvertChapterToScreenplay: %v", err)
	}

	wsRes, _, err := ds.RunDramaWorkshop(ctx, proj.ID, "user_director", "测试导演", false, DramaWorkshopRequest{
		ChapterIDs:    []string{ch1.ID},
		Mode:          "continue",
		TotalChapters: 2,
		Format:        "screenplay",
	})
	if err != nil || len(wsRes) != 2 || !wsRes[1].IsNewChapter {
		t.Fatalf("RunDramaWorkshop continue expected 2 jobs, got %d err=%v", len(wsRes), err)
	}
	_, err = ds.ApplyWorkshopWriteback(proj.ID, "user_director", false, ApplyWorkshopWritebackInput{
		TargetField: "sourceText",
		Results:     wsRes,
	})
	if err != nil {
		t.Fatalf("ApplyWorkshopWriteback: %v", err)
	}
	restoredCh, err := ds.RestoreChapterBackup(proj.ID, ch1.ID, "user_director", false)
	if err != nil || restoredCh.SourceText != src {
		t.Fatalf("RestoreChapterBackup expected original text restored, got %q err=%v", restoredCh.SourceText, err)
	}

	// Generate continuous-cinema storyboard
	shots, _, err := ds.GenerateChapterStoryboard(ctx, proj.ID, ch1.ID, "", "user_director", "测试导演", true, false)
	if err != nil || len(shots) < 2 {
		t.Fatalf("GenerateChapterStoryboard expected >=2 shots, got %d err=%v", len(shots), err)
	}

	// Shot 1 has "沈青璃拔剑而立" -> must bind aShen
	if !strings.Contains(shots[0].Script, "@[asset:"+aShen.ID+"]") {
		t.Fatalf("expected Shot 1 to bind @[asset:%s], script: %s", aShen.ID, shots[0].Script)
	}
	// Shot 2 has "不见沈青璃" (negated!) + "黑衣客" (shared ambiguous alias!)
	for _, ba := range shots[1].BoundAssets {
		if ba.AssetID == aShen.ID {
			t.Fatalf("negated mention '不见沈青璃' must NOT bind Shen Qingli into Shot 2!")
		}
	}
	if !strings.Contains(shots[1].AmbiguousAssetWarning, "【素材引用待核对】") {
		t.Fatalf("expected ambiguous alias warning for 黑衣客, got: %q", shots[1].AmbiguousAssetWarning)
	}

	// 3-Stage Shot Production (storyboard -> previz -> video)
	for _, stg := range []string{"storyboard", "previz", "video"} {
		shUpd, art, _, sErr := ds.GenerateShotStage(ctx, proj.ID, shots[0].ID, "user_director", "测试导演", false, GenerateShotStageInput{
			Stage: stg,
		})
		if sErr != nil || art == nil || art.MediaURL == "" || len(shUpd.Artifacts[stg]) != 1 {
			t.Fatalf("GenerateShotStage(%s) failed: err=%v art=%+v", stg, sErr, art)
		}
	}

	// Send Shot to Linked Canvas -> places reference card + storyboard keyframe card + shot video card + edges!
	sendRes, err := ds.SendShotToCanvas(proj.ID, shots[0].ID, "user_director", "测试导演", false, SendShotToCanvasInput{})
	if err != nil || sendRes.CanvasID == "" || len(sendRes.FocusedNodeIDs) < 3 {
		t.Fatalf("SendShotToCanvas failed: err=%v res=%+v", err, sendRes)
	}
	if len(cb.edges[sendRes.CanvasID]) < 2 {
		t.Fatalf("expected >=2 directed edges in linked canvas, got %d", len(cb.edges[sendRes.CanvasID]))
	}

	// Project ZIP Bundle Export & Safe ID-Remapped Import
	rawZip, zipName, err := ds.ExportProjectZip(proj.ID, "user_director", false)
	if err != nil || len(rawZip) == 0 || !strings.HasSuffix(zipName, ".yingce.zip") {
		t.Fatalf("ExportProjectZip failed: err=%v len=%d name=%s", err, len(rawZip), zipName)
	}
	importedProj, err := ds.ImportProjectZip("user_director", "测试导演", rawZip)
	if err != nil || importedProj == nil || importedProj.ID == proj.ID {
		t.Fatalf("ImportProjectZip failed or collided ID: err=%v imported=%+v", err, importedProj)
	}
	impDetail, _ := ds.GetProjectDetail(importedProj.ID, "user_director", false)
	impShots := impDetail["shots"].([]*DramaShot)
	if len(impShots) == 0 || strings.Contains(impShots[0].Script, "@[asset:"+aShen.ID+"]") {
		t.Fatalf("expected @[asset:OLD_ID] inside imported shot to be remapped to new asset ID!")
	}

	// Creation Conversation with Skill injection + Save to Chapter (split_headings)
	conv, msg, _, err := ds.SendConversationMessage(ctx, "user_director", "测试导演", false, SendConversationMessageInput{
		ProjectID: proj.ID,
		Prompt:    "策划两集新反转大纲",
		Modality:  "text",
		SkillIDs:  []string{"skill-hook-01"},
	})
	if err != nil || conv == nil || msg == nil || len(msg.SkillNames) != 1 {
		t.Fatalf("SendConversationMessage failed: err=%v msg=%+v", err, msg)
	}
	splitSaved, err := ds.SaveMessageToChapters("user_director", false, SaveMessageToChapterInput{
		ProjectID: proj.ID,
		Mode:      "split_headings",
		Content:   msg.Content,
	})
	if err != nil || len(splitSaved) < 2 {
		t.Fatalf("SaveMessageToChapters split_headings expected >=2 chapters, got %d err=%v", len(splitSaved), err)
	}

	// Create a Free Canvas task, delete the Free Canvas permanently, and verify Unified 5-D History
	// preserves the task under "已删除画布：<名称>" AND has shot_workbench jump coordinates!
	freeCv, err := ds.CreateStudioCanvas("user_director", "测试导演", false, CreateStudioCanvasInput{
		Name: "临时测试自由画布",
	})
	if err != nil {
		t.Fatalf("CreateStudioCanvas: %v", err)
	}
	_, err = ds.tasks.Submit(ctx, SubmitTaskInput{
		UserID:   "user_director",
		RoomID:   freeCv.RoomID,
		NodeID:   "node_img_99",
		Title:    "自由画布概念图",
		NodeKind: "image",
		Prompt:   "赛博仙侠古庙奇观",
	})
	if err != nil {
		t.Fatalf("Submit free canvas task: %v", err)
	}
	if err := ds.PermanentDeleteCanvas(freeCv.RoomID, "user_director", false); err != nil {
		t.Fatalf("PermanentDeleteCanvas: %v", err)
	}

	hist := ds.ListUnifiedHistory("user_director", false, "", "", "", "", "")
	foundArchivedCanvas := false
	foundShotJump := false
	for _, h := range hist {
		if h.Jump.CanvasID == freeCv.RoomID && h.Jump.CanvasDeleted && strings.Contains(h.Jump.Label, "已删除画布：临时测试自由画布") {
			foundArchivedCanvas = true
		}
		if h.Jump.JumpKind == "shot_workbench" && h.Jump.ProjectID == proj.ID && h.Jump.Stage == "video" {
			foundShotJump = true
		}
	}
	if !foundArchivedCanvas {
		t.Fatalf("expected deleted canvas output to remain in unified history with 已删除画布 label")
	}
	if !foundShotJump {
		t.Fatalf("expected 5-D shot_workbench jump-back item in unified history")
	}
}
