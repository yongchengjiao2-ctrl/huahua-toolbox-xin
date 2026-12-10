package skillhub

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"huahua-toolbox/core-engine/internal/collab"
)

// =============================================================================
// Test Harness Helpers
// =============================================================================

type testEnv struct {
	svc        *Service
	mux        *http.ServeMux
	opts       RouteOptions
	mu         sync.Mutex
	importLogs []capturedImport
	importErr  error
}

type capturedImport struct {
	RoomID string
	UserID string
	Nodes  []CanvasImportNode
	Edges  []CanvasImportEdge
}

func newTestEnv(t *testing.T, withDisk bool) *testEnv {
	t.Helper()
	dataDir := ""
	if withDisk {
		dataDir = t.TempDir()
	}
	svc, err := NewService(dataDir)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	env := &testEnv{
		svc: svc,
		mux: http.NewServeMux(),
	}

	resolveHeaderActor := func(r *http.Request) (string, string, string, bool) {
		uid := strings.TrimSpace(r.Header.Get("X-Test-User-ID"))
		if uid == "" {
			return "", "", "", false
		}
		uname := strings.TrimSpace(r.Header.Get("X-Test-Username"))
		if uname == "" {
			uname = uid
		}
		role := strings.TrimSpace(r.Header.Get("X-Test-Role"))
		if role == "" {
			role = "user"
		}
		return uid, uname, role, true
	}

	env.opts = RouteOptions{
		RequireAuth: func(w http.ResponseWriter, r *http.Request) (string, string, string, bool) {
			return resolveHeaderActor(r)
		},
		OptionalAuth: resolveHeaderActor,
		OnImportToRoom: func(roomID, userID string, nodes []CanvasImportNode, edges []CanvasImportEdge) error {
			env.mu.Lock()
			defer env.mu.Unlock()
			if env.importErr != nil {
				return env.importErr
			}
			env.importLogs = append(env.importLogs, capturedImport{
				RoomID: roomID,
				UserID: userID,
				Nodes:  nodes,
				Edges:  edges,
			})
			return nil
		},
	}

	svc.RegisterRoutes(env.mux, env.opts)
	return env
}

func (e *testEnv) doJSON(method, target string, body any, userID, username, role string) *httptest.ResponseRecorder {
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, target, rdr)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if userID != "" {
		req.Header.Set("X-Test-User-ID", userID)
		req.Header.Set("X-Test-Username", username)
		req.Header.Set("X-Test-Role", role)
	}
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, req)
	return rec
}

// =============================================================================
// 1. Built-In 8 Curated Seeds, Categories & Persistence
// =============================================================================

func TestBuiltInSeedsAndCategories(t *testing.T) {
	dataDir := t.TempDir()
	svc, err := NewService(dataDir)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	items := svc.ListSkills(Actor{}, ListFilter{})
	if len(items) != 25 {
		t.Fatalf("expected 25 built-in seed skills/SOPs, got %d", len(items))
	}

	expectedIDs := []string{
		"seed-skill-seedance2-action-15s",
		"seed-skill-character-3view-lock",
		"seed-sop-overseas-comic-916",
		"seed-sop-831-v72-batch-qa",
		"seed-sop-ctr-cover-first3s",
		"seed-skill-tts-bgm-sync",
		"seed-sop-episode-split-bilingual",
		"seed-skill-collab-pipeline-template",
		"builtin_skill_bgm_recommender",
	}
	byID := make(map[string]SkillItem, len(items))
	for _, it := range items {
		byID[it.ID] = it
		if it.Name == "" || it.Purpose == "" || it.UsageGuide == "" {
			t.Fatalf("seed %s missing core required fields", it.ID)
		}
		if len(it.SOPSteps) == 0 {
			t.Fatalf("seed %s expected non-empty sopSteps", it.ID)
		}
		if len(it.CanvasNodes) == 0 || len(it.CanvasEdges) == 0 {
			t.Fatalf("seed %s expected canvasNodes and canvasEdges", it.ID)
		}
		for _, n := range it.CanvasNodes {
			if n.SelectedModel == "" {
				t.Fatalf("seed %s node %s must declare selectedModel", it.ID, n.ID)
			}
			if n.OutputModel != "" || n.ProducedModel != "" {
				t.Fatalf("seed %s idle node %s must keep outputModel/producedModel empty, got (%q, %q)", it.ID, n.ID, n.OutputModel, n.ProducedModel)
			}
		}
	}
	for _, id := range expectedIDs {
		if _, ok := byID[id]; !ok {
			t.Fatalf("missing required built-in seed %q", id)
		}
	}

	// Verify filtering by kind & query
	sops := svc.ListSkills(Actor{}, ListFilter{Kind: KindWorkflowSOP})
	if len(sops) != 4 {
		t.Fatalf("expected 4 workflow_sop seeds, got %d", len(sops))
	}
	hit831 := svc.ListSkills(Actor{}, ListFilter{Query: "831"})
	if len(hit831) != 1 || hit831[0].ID != "seed-sop-831-v72-batch-qa" {
		t.Fatalf("expected query '831' to match 831 v7.2 SOP, got %+v", hit831)
	}

	// Verify categories endpoint
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux, RouteOptions{})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/skills/categories", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/skills/categories status=%d body=%s", rec.Code, rec.Body.String())
	}
	var catResp struct {
		OK         bool              `json:"ok"`
		Categories []CategorySummary `json:"categories"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &catResp); err != nil {
		t.Fatalf("decode categories failed: %v", err)
	}
	if !catResp.OK || len(catResp.Categories) < len(DefaultCategories) {
		t.Fatalf("unexpected categories response: %+v", catResp)
	}

	// Verify reload from disk preserves exact state without duplicating seeds
	reloaded, err := NewService(dataDir)
	if err != nil {
		t.Fatalf("reload NewService failed: %v", err)
	}
	if got := len(reloaded.ListSkills(Actor{}, ListFilter{})); got != 25 {
		t.Fatalf("expected 25 skills after disk reload, got %d", got)
	}
}

// =============================================================================
// 2. Free Upload Form Validation & 2MB Bomb Guard
// =============================================================================

func TestFreeUploadValidationAndSizeBombGuard(t *testing.T) {
	env := newTestEnv(t, false)

	// Unauthenticated create -> 401
	rec := env.doJSON(http.MethodPost, "/api/v1/skills", CreateSkillInput{
		Name:       "测试技能",
		Purpose:    "测试用途",
		UsageGuide: "测试使用方法",
	}, "", "", "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for anonymous POST, got %d", rec.Code)
	}

	// Missing required fields -> 400
	badInputs := []CreateSkillInput{
		{Purpose: "有用途", UsageGuide: "有方法"}, // missing name
		{Name: "有名字", UsageGuide: "有方法"},    // missing purpose
		{Name: "有名字", Purpose: "有用途"},       // missing usageGuide
		{Name: "坏类型", Purpose: "有用途", UsageGuide: "有方法", Kind: "evil_kind"},
		{Name: "坏可见性", Purpose: "有用途", UsageGuide: "有方法", Visibility: "secret"},
		{
			Name: "坏节点类型", Purpose: "有用途", UsageGuide: "有方法",
			CanvasNodes: []CanvasTemplateNode{{ID: "n1", Kind: "unknown_kind", Title: "坏节点"}},
		},
	}
	for i, bad := range badInputs {
		r := env.doJSON(http.MethodPost, "/api/v1/skills", bad, "u1", "创作者A", "user")
		if r.Code != http.StatusBadRequest {
			t.Fatalf("case %d: expected 400, got %d body=%s", i, r.Code, r.Body.String())
		}
	}

	// Oversized payload (> 2MB) on POST /api/v1/skills -> 413 PAYLOAD_TOO_LARGE
	hugeBody := bytes.Repeat([]byte("A"), MaxPackageBytes+1024)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/skills", bytes.NewReader(hugeBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-User-ID", "u1")
	req.Header.Set("X-Test-Username", "创作者A")
	req.Header.Set("X-Test-Role", "user")
	recBig := httptest.NewRecorder()
	env.mux.ServeHTTP(recBig, req)
	if recBig.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for >2MB JSON body, got %d body=%s", recBig.Code, recBig.Body.String())
	}

	// Oversized payload (> 2MB) on POST /api/v1/skills/upload-package -> 413 PAYLOAD_TOO_LARGE
	reqPkgBig := httptest.NewRequest(http.MethodPost, "/api/v1/skills/upload-package?filename=bomb.md", bytes.NewReader(hugeBody))
	reqPkgBig.Header.Set("Content-Type", "text/markdown")
	reqPkgBig.Header.Set("X-Test-User-ID", "u1")
	reqPkgBig.Header.Set("X-Test-Username", "创作者A")
	reqPkgBig.Header.Set("X-Test-Role", "user")
	recPkgBig := httptest.NewRecorder()
	env.mux.ServeHTTP(recPkgBig, reqPkgBig)
	if recPkgBig.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for >2MB package upload, got %d body=%s", recPkgBig.Code, recPkgBig.Body.String())
	}

	// Valid free upload -> 201 Created
	recOK := env.doJSON(http.MethodPost, "/api/v1/skills", CreateSkillInput{
		Name:           "古风悬疑反转钩子生成器",
		Kind:           KindSkill,
		Category:       "分镜剧本",
		Purpose:        "30秒生成高完播古风悬疑反转剧情钩子与景别建议",
		UsageGuide:     "1. 粘贴人物矛盾\n2. 选择悬念强度\n3. 一键导入影策画布出片",
		PromptTemplate: "基于以下人物关系生成3个古风悬疑强反转开篇镜头...",
		Tags:           []string{"古风", "反转", "悬疑"},
	}, "u1", "创作者A", "user")
	if recOK.Code != http.StatusCreated {
		t.Fatalf("expected 201 for valid upload, got %d body=%s", recOK.Code, recOK.Body.String())
	}
	var createdResp struct {
		OK    bool      `json:"ok"`
		Skill SkillItem `json:"skill"`
	}
	if err := json.Unmarshal(recOK.Body.Bytes(), &createdResp); err != nil {
		t.Fatalf("decode created skill: %v", err)
	}
	if !createdResp.OK || createdResp.Skill.AuthorID != "u1" || createdResp.Skill.AuthorName != "创作者A" {
		t.Fatalf("unexpected created skill metadata: %+v", createdResp.Skill)
	}
}

// =============================================================================
// 3. Upload Package (.md YAML frontmatter & .json)
// =============================================================================

func TestUploadPackageMarkdownAndJSON(t *testing.T) {
	env := newTestEnv(t, false)

	// 3A. Multipart .md with YAML frontmatter + SOP table + prompt template
	mdContent := `---
name: "赛博朋克霓虹雨夜运镜 Skill"
kind: "workflow_sop"
category: "视频生图工作流"
purpose: "快速生成赛博雨夜高反射霓虹城市推轨镜头与配套分镜质检SOP"
version: "1.2.3"
tags:
  - 赛博朋克
  - 霓虹雨夜
  - 运镜
usageGuide: |
  1. 导入影策无限画布
  2. 填写主角赛博义体特征
  3. 生成9:16高对比雨夜视频
---

# 赛博朋克霓虹雨夜运镜 Skill

## 核心提示词模板

` + "```text" + `
Cyberpunk neon rain alley, wet asphalt reflection, low angle tracking shot, cyan-magenta rim light.
` + "```" + `

## 流程制作方式方法规范 (SOP)

| 步骤 | 节点名称 | 负责角色 | 输入规范 | 操作细则 | 输出产物 | 质检门禁 | 推荐模型 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 1 | 场景霓虹定调 | 场景美术 | 城市街道描述 | 确定青紫对比霓虹光源 | 9:16 场景锚点 | 倒影自然无畸变 | flux-pro-1.1 |
| 2 | 雨夜推轨出片 | AI视频师 | 场景锚点+角色 | 执行慢速低机位推镜头 | 10秒赛博视频 | 雨滴连贯无闪烁 | seedance-2.0 |
`

	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	fw, err := mw.CreateFormFile("file", "cyberpunk-rain.md")
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	_, _ = fw.Write([]byte(mdContent))
	_ = mw.Close()

	reqMD := httptest.NewRequest(http.MethodPost, "/api/v1/skills/upload-package", &mpBuf)
	reqMD.Header.Set("Content-Type", mw.FormDataContentType())
	reqMD.Header.Set("X-Test-User-ID", "u-md")
	reqMD.Header.Set("X-Test-Username", "霓虹导演")
	reqMD.Header.Set("X-Test-Role", "user")
	recMD := httptest.NewRecorder()
	env.mux.ServeHTTP(recMD, reqMD)
	if recMD.Code != http.StatusCreated {
		t.Fatalf("expected 201 for .md upload, got %d body=%s", recMD.Code, recMD.Body.String())
	}
	var mdResp struct {
		OK    bool      `json:"ok"`
		Skill SkillItem `json:"skill"`
	}
	if err := json.Unmarshal(recMD.Body.Bytes(), &mdResp); err != nil {
		t.Fatalf("unmarshal mdResp: %v", err)
	}
	sk := mdResp.Skill
	if sk.Name != "赛博朋克霓虹雨夜运镜 Skill" || sk.Kind != KindWorkflowSOP || sk.Category != "视频生图工作流" {
		t.Fatalf("unexpected parsed md skill: %+v", sk)
	}
	if len(sk.Tags) != 3 || len(sk.SOPSteps) != 2 || !strings.Contains(sk.PromptTemplate, "Cyberpunk neon rain") {
		t.Fatalf("expected 3 tags, 2 sopSteps, and promptTemplate, got tags=%v steps=%d prompt=%q",
			sk.Tags, len(sk.SOPSteps), sk.PromptTemplate)
	}

	// 3B. Multipart .json package with canvasNodes using collab producedModel alias
	jsonPkg := `{
  "name": "玄幻宗门大比多机位分镜包",
  "category": "打戏提示词",
  "purpose": "多机位切镜还原仙侠宗门比武灵力对轰场面",
  "usageGuide": "导入后填写两位弟子功法颜色并执行批量出片。",
  "tags": ["仙侠", "多机位"],
  "canvasNodes": [
    {
      "id": "j1",
      "kind": "script",
      "title": "宗门大比剧本",
      "prompt": "填写比武招式",
      "selectedModel": "deepseek-r1",
      "outputModel": "",
      "x": 10,
      "y": 20
    },
    {
      "id": "j2",
      "kind": "video",
      "title": "灵力对轰成片",
      "prompt": "剑气与雷法碰撞慢镜特写",
      "selectedModel": "seedance-2.0",
      "producedModel": "flux-pro-1.1",
      "x": 410,
      "y": 20
    }
  ],
  "canvasEdges": [
    {"fromId": "j1", "toId": "j2", "label": "分镜指令"}
  ]
}`
	var mpJSON bytes.Buffer
	mw2 := multipart.NewWriter(&mpJSON)
	fw2, _ := mw2.CreateFormFile("package", "xianxia-duel.json")
	_, _ = fw2.Write([]byte(jsonPkg))
	_ = mw2.Close()

	reqJSON := httptest.NewRequest(http.MethodPost, "/api/v1/skills/upload-package", &mpJSON)
	reqJSON.Header.Set("Content-Type", mw2.FormDataContentType())
	reqJSON.Header.Set("X-Test-User-ID", "u-json")
	reqJSON.Header.Set("X-Test-Username", "仙侠编导")
	reqJSON.Header.Set("X-Test-Role", "user")
	recJSON := httptest.NewRecorder()
	env.mux.ServeHTTP(recJSON, reqJSON)
	if recJSON.Code != http.StatusCreated {
		t.Fatalf("expected 201 for .json upload, got %d body=%s", recJSON.Code, recJSON.Body.String())
	}
	var jsonResp struct {
		OK    bool      `json:"ok"`
		Skill SkillItem `json:"skill"`
	}
	_ = json.Unmarshal(recJSON.Body.Bytes(), &jsonResp)
	if len(jsonResp.Skill.CanvasNodes) != 2 || jsonResp.Skill.CanvasNodes[1].SelectedModel != "seedance-2.0" || jsonResp.Skill.CanvasNodes[1].OutputModel != "flux-pro-1.1" {
		t.Fatalf("expected distinct selectedModel/outputModel preserved from JSON package, got %+v", jsonResp.Skill.CanvasNodes)
	}

	// 3C. .md missing purpose -> 400 INVALID_REQUEST
	badMD := "---\nname: 缺用途技能\n---\n\n## 使用方法\n随便写写"
	reqBad := httptest.NewRequest(http.MethodPost, "/api/v1/skills/upload-package?filename=bad.md", strings.NewReader(badMD))
	reqBad.Header.Set("Content-Type", "text/markdown")
	reqBad.Header.Set("X-Test-User-ID", "u-md")
	reqBad.Header.Set("X-Test-Role", "user")
	recBad := httptest.NewRecorder()
	env.mux.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for .md missing purpose, got %d body=%s", recBad.Code, recBad.Body.String())
	}
}

// =============================================================================
// 4. Author / Admin RBAC (403 for Non-Author Ordinary Users)
// =============================================================================

func TestUpdateDeleteRBACAuthorAndAdmin(t *testing.T) {
	env := newTestEnv(t, false)

	// Author creates skill
	recCreate := env.doJSON(http.MethodPost, "/api/v1/skills", CreateSkillInput{
		Name:       "作者私有测试技能",
		Purpose:    "验证作者与管理员权限隔离",
		UsageGuide: "直接调用即可",
	}, "author-1", "原作者", "user")
	if recCreate.Code != http.StatusCreated {
		t.Fatalf("create failed: %d %s", recCreate.Code, recCreate.Body.String())
	}
	var cr struct {
		Skill SkillItem `json:"skill"`
	}
	_ = json.Unmarshal(recCreate.Body.Bytes(), &cr)
	skillID := cr.Skill.ID

	// Another normal user attempts PUT -> 403 FORBIDDEN
	newName := "恶意篡改标题"
	recOtherPut := env.doJSON(http.MethodPut, "/api/v1/skills?id="+skillID, UpdateSkillInput{Name: &newName}, "other-user", "路人甲", "user")
	if recOtherPut.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when non-author updates skill, got %d body=%s", recOtherPut.Code, recOtherPut.Body.String())
	}

	// Another normal user attempts DELETE -> 403 FORBIDDEN
	recOtherDel := env.doJSON(http.MethodDelete, "/api/v1/skills/"+skillID, nil, "other-user", "路人甲", "user")
	if recOtherDel.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when non-author deletes skill, got %d body=%s", recOtherDel.Code, recOtherDel.Body.String())
	}

	// Normal user attempts to delete built-in seed -> 403 FORBIDDEN
	recSeedDel := env.doJSON(http.MethodDelete, "/api/v1/skills?id=seed-skill-seedance2-action-15s", nil, "other-user", "路人甲", "user")
	if recSeedDel.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when normal user deletes built-in seed, got %d", recSeedDel.Code)
	}

	// Original author updates own skill -> 200 OK
	authorNewName := "作者自更新版本 v1.1"
	recAuthorPut := env.doJSON(http.MethodPut, "/api/v1/skills/"+skillID, UpdateSkillInput{Name: &authorNewName}, "author-1", "原作者", "user")
	if recAuthorPut.Code != http.StatusOK {
		t.Fatalf("expected 200 for author update, got %d body=%s", recAuthorPut.Code, recAuthorPut.Body.String())
	}

	// Admin updates author's skill -> 200 OK
	adminNewName := "管理员审核修订版 v1.2"
	recAdminPut := env.doJSON(http.MethodPut, "/api/v1/skills?id="+skillID, UpdateSkillInput{Name: &adminNewName}, "admin-0", "超级管理员", "admin")
	if recAdminPut.Code != http.StatusOK {
		t.Fatalf("expected 200 for admin update, got %d body=%s", recAdminPut.Code, recAdminPut.Body.String())
	}

	// Admin deletes author's skill -> 200 OK
	recAdminDel := env.doJSON(http.MethodDelete, "/api/v1/skills?id="+skillID, nil, "admin-0", "超级管理员", "admin")
	if recAdminDel.Code != http.StatusOK {
		t.Fatalf("expected 200 for admin delete, got %d body=%s", recAdminDel.Code, recAdminDel.Body.String())
	}

	// Subsequent GET -> 404 NOT_FOUND
	recGone := env.doJSON(http.MethodGet, "/api/v1/skills/"+skillID, nil, "", "", "")
	if recGone.Code != http.StatusNotFound {
		t.Fatalf("expected 404 after delete, got %d", recGone.Code)
	}
}

// =============================================================================
// 5. One-Click Canvas Import (Template Graph + Collab Parity + Callback)
// =============================================================================

func TestCanvasImportTemplateAndCollabParity(t *testing.T) {
	env := newTestEnv(t, false)

	const (
		seedID  = "seed-skill-seedance2-action-15s"
		anchorX = 520.0
		anchorY = 340.0
	)

	seed, err := env.svc.GetSkill(Actor{}, seedID)
	if err != nil {
		t.Fatalf("GetSkill seed failed: %v", err)
	}
	origImports := seed.ImportsCount

	rec := env.doJSON(http.MethodPost, "/api/v1/skills/import-canvas", CanvasImportRequest{
		SkillID:      seedID,
		TargetRoomID: "room-action-01",
		AnchorX:      anchorX,
		AnchorY:      anchorY,
	}, "u-director", "张导演", "user")
	if rec.Code != http.StatusOK {
		t.Fatalf("import-canvas failed: %d body=%s", rec.Code, rec.Body.String())
	}

	var resp struct {
		OK     bool                `json:"ok"`
		Import CanvasImportPayload `json:"import"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode import response: %v", err)
	}
	imp := resp.Import
	if !resp.OK || imp.AutoSynthesized || !imp.ImportedToRoom {
		t.Fatalf("unexpected import flags: %+v", imp)
	}
	if imp.ImportsCount != origImports+1 {
		t.Fatalf("expected importsCount=%d, got %d", origImports+1, imp.ImportsCount)
	}
	if len(imp.Nodes) != len(seed.CanvasNodes) || len(imp.Edges) != len(seed.CanvasEdges) {
		t.Fatalf("node/edge count mismatch: got (%d,%d), want (%d,%d)",
			len(imp.Nodes), len(imp.Edges), len(seed.CanvasNodes), len(seed.CanvasEdges))
	}

	// Verify unique IDs, coordinate translation, model separation, Storyboard frame remapping,
	// AND 100% lossless JSON parity with collab.CanvasNode / collab.CanvasEdge!
	seenIDs := make(map[string]bool)
	for i, n := range imp.Nodes {
		tpl := seed.CanvasNodes[i]
		if n.ID == tpl.ID || n.ID == "" {
			t.Fatalf("node %d did not receive fresh unique ID: %q", i, n.ID)
		}
		if seenIDs[n.ID] {
			t.Fatalf("duplicate generated node ID: %q", n.ID)
		}
		seenIDs[n.ID] = true

		if n.X != tpl.X+anchorX || n.Y != tpl.Y+anchorY {
			t.Fatalf("node %d coordinate mismatch: got (%.1f, %.1f), want (%.1f, %.1f)",
				i, n.X, n.Y, tpl.X+anchorX, tpl.Y+anchorY)
		}
		if n.SelectedModel != tpl.SelectedModel {
			t.Fatalf("node %d selectedModel mismatch: got %q want %q", i, n.SelectedModel, tpl.SelectedModel)
		}
		if n.OutputModel != "" || n.ProducedModel != "" {
			t.Fatalf("node %d must NOT copy selectedModel into outputModel/producedModel", i)
		}
		if n.UpdatedBy != "张导演" {
			t.Fatalf("expected UpdatedBy='张导演', got %q", n.UpdatedBy)
		}

		// Verify storyboard FirstFrameNodeID & LastFrameNodeID remapped to new unique IDs
		if tpl.ID == "s1_sb" {
			wantFirst := imp.NodeIDMap["s1_kf_first"]
			wantLast := imp.NodeIDMap["s1_kf_last"]
			if n.Storyboard == nil || n.Storyboard.FirstFrameNodeID != wantFirst || n.Storyboard.LastFrameNodeID != wantLast {
				t.Fatalf("storyboard frame node IDs not remapped properly: got %+v want (%s, %s)", n.Storyboard, wantFirst, wantLast)
			}
		}

		// Prove 100% lossless unmarshaling into live collab.CanvasNode
		rawNode, err := json.Marshal(n)
		if err != nil {
			t.Fatalf("marshal import node: %v", err)
		}
		var liveNode collab.CanvasNode
		if err := json.Unmarshal(rawNode, &liveNode); err != nil {
			t.Fatalf("unmarshal into collab.CanvasNode failed: %v", err)
		}
		if liveNode.ID != n.ID || liveNode.Kind != n.Kind || liveNode.SelectedModel != n.SelectedModel ||
			liveNode.ProducedModel != n.OutputModel || liveNode.X != n.X || liveNode.Y != n.Y {
			t.Fatalf("collab.CanvasNode parity mismatch: live=%+v import=%+v", liveNode, n)
		}
	}

	for _, e := range imp.Edges {
		if !seenIDs[e.FromID] || !seenIDs[e.ToID] {
			t.Fatalf("edge references unknown node ID: %+v", e)
		}
		rawEdge, _ := json.Marshal(e)
		var liveEdge collab.CanvasEdge
		if err := json.Unmarshal(rawEdge, &liveEdge); err != nil {
			t.Fatalf("unmarshal into collab.CanvasEdge failed: %v", err)
		}
		if liveEdge.ID != e.ID || liveEdge.FromID != e.FromID || liveEdge.ToID != e.ToID || liveEdge.Label != e.Label {
			t.Fatalf("collab.CanvasEdge parity mismatch: live=%+v import=%+v", liveEdge, e)
		}
	}

	// Verify OnImportToRoom callback captured the exact import
	env.mu.Lock()
	if len(env.importLogs) != 1 || env.importLogs[0].RoomID != "room-action-01" || env.importLogs[0].UserID != "u-director" || len(env.importLogs[0].Nodes) != 7 {
		env.mu.Unlock()
		t.Fatalf("unexpected OnImportToRoom callback log: %+v", env.importLogs)
	}
	env.mu.Unlock()

	// Import a second time into same room -> every node ID must be distinct from the first import
	rec2 := env.doJSON(http.MethodPost, "/api/v1/skills/import-canvas", CanvasImportRequest{
		SkillID:      seedID,
		TargetRoomID: "room-action-01",
		AnchorX:      1800,
		AnchorY:      340,
	}, "u-director", "张导演", "user")
	var resp2 struct {
		Import CanvasImportPayload `json:"import"`
	}
	_ = json.Unmarshal(rec2.Body.Bytes(), &resp2)
	for _, n2 := range resp2.Import.Nodes {
		if seenIDs[n2.ID] {
			t.Fatalf("second import collided with first import node ID %q", n2.ID)
		}
	}

	// Simulate OnImportToRoom failure -> 502 and ImportsCount MUST NOT increment
	beforeFail, _ := env.svc.GetSkill(Actor{}, seedID)
	env.mu.Lock()
	env.importErr = errors.New("room write locked")
	env.mu.Unlock()

	recFail := env.doJSON(http.MethodPost, "/api/v1/skills/import-canvas", CanvasImportRequest{
		SkillID:      seedID,
		TargetRoomID: "room-action-01",
	}, "u-director", "张导演", "user")
	if recFail.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 when OnImportToRoom fails, got %d body=%s", recFail.Code, recFail.Body.String())
	}
	afterFail, _ := env.svc.GetSkill(Actor{}, seedID)
	if afterFail.ImportsCount != beforeFail.ImportsCount {
		t.Fatalf("importsCount should not increment on failed room write: before=%d after=%d", beforeFail.ImportsCount, afterFail.ImportsCount)
	}
}

// =============================================================================
// 6. Auto-Synthesis of Executable Canvas Pipeline for Plain-Text Skills & SOPs
// =============================================================================

func TestCanvasImportAutoSynthesisForPlainTextSkills(t *testing.T) {
	env := newTestEnv(t, false)

	// 6A. Pure plain-text Skill (NO canvasNodes, NO sopSteps)
	recCreate := env.doJSON(http.MethodPost, "/api/v1/skills", CreateSkillInput{
		Name:           "极速武侠连招打戏增强 Skill",
		Kind:           KindSkill,
		Category:       "打戏提示词",
		Purpose:        "将普通武侠对白改写为高张力短剧打戏镜头与动作提示词",
		UsageGuide:     "填入原始场次剧本，即可自动拆分起手、招式与高燃视频提示词",
		PromptTemplate: "按高燃武侠打戏节奏重构以下对白并生成连续镜头提示词：",
	}, "u-free", "自由创作者", "user")
	if recCreate.Code != http.StatusCreated {
		t.Fatalf("create plain-text skill failed: %d %s", recCreate.Code, recCreate.Body.String())
	}
	var cr struct {
		Skill SkillItem `json:"skill"`
	}
	_ = json.Unmarshal(recCreate.Body.Bytes(), &cr)

	recImp := env.doJSON(http.MethodPost, "/api/v1/skills/import-canvas", CanvasImportRequest{
		SkillID:      cr.Skill.ID,
		TargetRoomID: "room-plain-01",
		AnchorX:      200,
		AnchorY:      150,
	}, "u-free", "自由创作者", "user")
	if recImp.Code != http.StatusOK {
		t.Fatalf("import plain-text skill failed: %d body=%s", recImp.Code, recImp.Body.String())
	}
	var impResp struct {
		OK     bool                `json:"ok"`
		Import CanvasImportPayload `json:"import"`
	}
	_ = json.Unmarshal(recImp.Body.Bytes(), &impResp)
	imp := impResp.Import

	if !imp.AutoSynthesized || !imp.ImportedToRoom {
		t.Fatalf("expected autoSynthesized=true and importedToRoom=true, got %+v", imp)
	}
	if len(imp.Nodes) != 3 || len(imp.Edges) != 2 {
		t.Fatalf("expected 3 synthesized nodes and 2 edges, got (%d, %d)", len(imp.Nodes), len(imp.Edges))
	}
	if imp.Nodes[0].X != 200 || imp.Nodes[0].Y != 150 || imp.Nodes[1].X != 560 || imp.Nodes[2].X != 920 {
		t.Fatalf("unexpected synthesized node coordinates: %+v", imp.Nodes)
	}
	if imp.Nodes[2].Kind != "video" || imp.Nodes[2].SelectedModel != "seedance-2.0" {
		t.Fatalf("expected video/seedance-2.0 output node for action skill, got kind=%q model=%q",
			imp.Nodes[2].Kind, imp.Nodes[2].SelectedModel)
	}
	for _, n := range imp.Nodes {
		if n.OutputModel != "" || n.ProducedModel != "" {
			t.Fatalf("synthesized idle node must keep outputModel empty, got %+v", n)
		}
	}
	if imp.Edges[0].FromID != imp.Nodes[0].ID || imp.Edges[0].ToID != imp.Nodes[1].ID ||
		imp.Edges[1].FromID != imp.Nodes[1].ID || imp.Edges[1].ToID != imp.Nodes[2].ID {
		t.Fatalf("synthesized edge chain broken: %+v", imp.Edges)
	}

	// 6B. Plain SOP with sopSteps (NO canvasNodes)
	recSOP := env.doJSON(http.MethodPost, "/api/v1/skills", CreateSkillInput{
		Name:       "极简三步配音成片规范",
		Kind:       KindWorkflowSOP,
		Category:   "剪辑成片SOP",
		Purpose:    "快速规范三步配音到成片流程",
		UsageGuide: "按步骤逐一检查通过即可",
		SOPSteps: []SOPStep{
			{StepNo: 1, Title: "台词整理", Role: "编剧", ActionDetail: "拆分角色台词", OutputSpec: "对白表", RecommendedModel: "deepseek-r1"},
			{StepNo: 2, Title: "角色克隆配音", Role: "音频师", ActionDetail: "合成多情绪人声", OutputSpec: "WAV干声", RecommendedModel: "cosyvoice-v2"},
			{StepNo: 3, Title: "视频合成验收", Role: "剪辑", ActionDetail: "声画同步导出", OutputSpec: "MP4成片", RecommendedModel: "seedance-2.0"},
		},
	}, "u-free", "自由创作者", "user")
	var sopCr struct {
		Skill SkillItem `json:"skill"`
	}
	_ = json.Unmarshal(recSOP.Body.Bytes(), &sopCr)

	sopPayload, err := env.svc.BuildCanvasImportPayload(sopCr.Skill.ID, "room-sop", 100, 80)
	if err != nil {
		t.Fatalf("BuildCanvasImportPayload for SOP failed: %v", err)
	}
	if !sopPayload.AutoSynthesized || len(sopPayload.Nodes) != 4 || len(sopPayload.Edges) != 3 {
		t.Fatalf("expected 4 synthesized nodes (1 input + 3 steps) and 3 edges, got auto=%v nodes=%d edges=%d",
			sopPayload.AutoSynthesized, len(sopPayload.Nodes), len(sopPayload.Edges))
	}
	if sopPayload.Nodes[2].Kind != "audio" || sopPayload.Nodes[2].SelectedModel != "cosyvoice-v2" {
		t.Fatalf("expected step 2 synthesized as audio/cosyvoice-v2, got kind=%q model=%q",
			sopPayload.Nodes[2].Kind, sopPayload.Nodes[2].SelectedModel)
	}
}

// =============================================================================
// 7. Download (.zip / .md / .json), Real ZIP Inspection & Filename Sanitization
// =============================================================================

func TestExportDownloadZIPMDJSONAndFilenameSecurity(t *testing.T) {
	env := newTestEnv(t, false)

	// Create a skill with adversarial filename characters (path traversal + CRLF header injection attempt)
	recCreate := env.doJSON(http.MethodPost, "/api/v1/skills", CreateSkillInput{
		Name:           "../../etc/passwd\r\nX-Injected: evil; \"剧集分镜规范\"",
		Kind:           KindWorkflowSOP,
		Category:       "分镜剧本",
		Purpose:        "测试打包下载内容完整性与文件名清洗防注入",
		UsageGuide:     "下载 ZIP 后可直接导入任意花花工作站或影策画布。",
		PromptTemplate: "输出9:16高能分镜脚本。",
		SOPSteps: []SOPStep{
			{StepNo: 1, Title: "剧本拆镜", Role: "导演", InputSpec: "场次文本", ActionDetail: "拆分8镜", OutputSpec: "分镜表", QualityGate: "节奏紧凑", RecommendedModel: "deepseek-r1"},
		},
	}, "u-pack", "打包测试员", "user")
	if recCreate.Code != http.StatusCreated {
		t.Fatalf("create skill failed: %d %s", recCreate.Code, recCreate.Body.String())
	}
	var cr struct {
		Skill SkillItem `json:"skill"`
	}
	_ = json.Unmarshal(recCreate.Body.Bytes(), &cr)
	skillID := cr.Skill.ID

	// 7A. Download ZIP & verify all 4 entries with archive/zip.NewReader
	recZIP := env.doJSON(http.MethodGet, "/api/v1/skills/download?id="+skillID+"&format=zip", nil, "", "", "")
	if recZIP.Code != http.StatusOK {
		t.Fatalf("ZIP download failed: %d body=%s", recZIP.Code, recZIP.Body.String())
	}
	if ct := recZIP.Header().Get("Content-Type"); ct != "application/zip" {
		t.Fatalf("unexpected ZIP Content-Type: %q", ct)
	}
	if nosniff := recZIP.Header().Get("X-Content-Type-Options"); nosniff != "nosniff" {
		t.Fatalf("expected X-Content-Type-Options=nosniff, got %q", nosniff)
	}
	cd := recZIP.Header().Get("Content-Disposition")
	if !strings.HasPrefix(cd, "attachment; filename=") {
		t.Fatalf("expected attachment Content-Disposition, got %q", cd)
	}
	if strings.Contains(cd, "..") || strings.Contains(cd, "/") || strings.Contains(cd, "\\") ||
		strings.Contains(cd, "\r") || strings.Contains(cd, "\n") || recZIP.Header().Get("X-Injected") != "" {
		t.Fatalf("unsafe Content-Disposition header detected: %q", cd)
	}

	zr, err := zip.NewReader(bytes.NewReader(recZIP.Body.Bytes()), int64(recZIP.Body.Len()))
	if err != nil {
		t.Fatalf("zip.NewReader failed: %v", err)
	}
	entries := make(map[string][]byte)
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open zip entry %s: %v", f.Name, err)
		}
		data, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("read zip entry %s: %v", f.Name, err)
		}
		entries[f.Name] = data
	}

	requiredFiles := []string{"SKILL.md", "skill.json", "yingce-canvas-template.json", "SOP-规范清单.md"}
	for _, rf := range requiredFiles {
		data, ok := entries[rf]
		if !ok || len(data) == 0 {
			t.Fatalf("ZIP missing required entry %q (found keys: %v)", rf, entries)
		}
	}

	// Verify skill.json & yingce-canvas-template.json inside ZIP are valid JSON
	var zipSkillBundle ExportedSkillBundle
	if err := json.Unmarshal(entries["skill.json"], &zipSkillBundle); err != nil {
		t.Fatalf("invalid skill.json in ZIP: %v", err)
	}
	if zipSkillBundle.Skill.ID != skillID {
		t.Fatalf("zip skill.json ID mismatch: %q vs %q", zipSkillBundle.Skill.ID, skillID)
	}
	var zipCanvasTpl CanvasTemplateExport
	if err := json.Unmarshal(entries["yingce-canvas-template.json"], &zipCanvasTpl); err != nil {
		t.Fatalf("invalid yingce-canvas-template.json in ZIP: %v", err)
	}
	if len(zipCanvasTpl.Nodes) == 0 || len(zipCanvasTpl.Edges) == 0 {
		t.Fatalf("expected non-empty nodes & edges in yingce-canvas-template.json, got %+v", zipCanvasTpl)
	}
	if !strings.Contains(string(entries["SOP-规范清单.md"]), "剧本拆镜") {
		t.Fatalf("SOP-规范清单.md missing SOP step content: %s", string(entries["SOP-规范清单.md"]))
	}

	// 7B. Download .md and verify round-trip re-upload works cleanly
	recMD := env.doJSON(http.MethodGet, "/api/v1/skills/download?id=seed-skill-seedance2-action-15s&format=md", nil, "", "", "")
	if recMD.Code != http.StatusOK || !strings.Contains(recMD.Header().Get("Content-Type"), "text/markdown") {
		t.Fatalf("MD download failed: %d ct=%q", recMD.Code, recMD.Header().Get("Content-Type"))
	}
	reuploadedMD, err := env.svc.CreateSkillFromPackage(Actor{UserID: "u-re", Username: "复刻者", Role: "user", LoggedIn: true}, "SKILL.md", recMD.Body.Bytes(), nil)
	if err != nil {
		t.Fatalf("round-trip .md re-upload failed: %v", err)
	}
	if reuploadedMD.Name != "Seedance 2.0 连续15秒武侠/现代打戏分镜 Skill" || len(reuploadedMD.SOPSteps) != 4 {
		t.Fatalf("round-trip .md parsed mismatch: name=%q steps=%d", reuploadedMD.Name, len(reuploadedMD.SOPSteps))
	}

	// 7C. Download .json and verify round-trip re-upload works cleanly
	recJSON := env.doJSON(http.MethodGet, "/api/v1/skills/download?id=seed-skill-seedance2-action-15s&format=json", nil, "", "", "")
	if recJSON.Code != http.StatusOK || !strings.Contains(recJSON.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("JSON download failed: %d ct=%q", recJSON.Code, recJSON.Header().Get("Content-Type"))
	}
	reuploadedJSON, err := env.svc.CreateSkillFromPackage(Actor{UserID: "u-re", Username: "复刻者", Role: "user", LoggedIn: true}, "skill.json", recJSON.Body.Bytes(), nil)
	if err != nil {
		t.Fatalf("round-trip .json re-upload failed: %v", err)
	}
	if len(reuploadedJSON.CanvasNodes) != 7 || len(reuploadedJSON.CanvasEdges) != 9 {
		t.Fatalf("round-trip .json canvas graph mismatch: nodes=%d edges=%d", len(reuploadedJSON.CanvasNodes), len(reuploadedJSON.CanvasEdges))
	}

	// Verify download counter incremented accurately on custom skill (1 ZIP download)
	after, _ := env.svc.GetSkill(Actor{}, skillID)
	if after.Downloads != 1 {
		t.Fatalf("expected downloads=1, got %d", after.Downloads)
	}
}

// =============================================================================
// 8. Paid Cloud-Only Anti-Piracy Protection (403 CLOUD_CORE_PROTECTED)
// =============================================================================

func TestPaidCloudOnlyAntiPiracyProtection(t *testing.T) {
	env := newTestEnv(t, false)

	// Admin creates a commercial paid_cloud_only core Skill
	secretPrompt := "SECRET_COMMERCIAL_ENGINE_PROMPT_DO_NOT_LEAK_LOCAL_PLAINTEXT"
	recCreate := env.doJSON(http.MethodPost, "/api/v1/skills", CreateSkillInput{
		Name:           "花花商业云端爆款分镜核心引擎 Skill",
		Kind:           KindSkill,
		Category:       "分镜剧本",
		Purpose:        "商业付费云端核心分镜算法规范，仅支持影策云端画布受控调用",
		UsageGuide:     "登录后点击一键导入影策云端画布即可受控运行，禁止本地导出明文包。",
		PromptTemplate: secretPrompt,
		Visibility:     VisibilityPaidCloudOnly,
		CanvasNodes: []CanvasTemplateNode{
			{ID: "c1", Kind: "storyboard", Title: "云端核分镜节点", Prompt: secretPrompt, SelectedModel: "deepseek-r1", OutputModel: "", X: 0, Y: 0},
		},
	}, "admin-1", "平台管理员", "admin")
	if recCreate.Code != http.StatusCreated {
		t.Fatalf("create paid_cloud_only skill failed: %d %s", recCreate.Code, recCreate.Body.String())
	}
	var cr struct {
		Skill SkillItem `json:"skill"`
	}
	_ = json.Unmarshal(recCreate.Body.Bytes(), &cr)
	cloudSkillID := cr.Skill.ID

	// 8A. Anonymous download in ALL formats -> 403 CLOUD_CORE_PROTECTED
	for _, format := range []string{"zip", "md", "json"} {
		rec := env.doJSON(http.MethodGet, fmt.Sprintf("/api/v1/skills/download?id=%s&format=%s", cloudSkillID, format), nil, "", "", "")
		if rec.Code != http.StatusForbidden {
			t.Fatalf("anonymous download (%s) expected 403, got %d body=%s", format, rec.Code, rec.Body.String())
		}
		var errBody struct {
			OK   bool   `json:"ok"`
			Code string `json:"code"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &errBody)
		if errBody.Code != ErrCodeCloudCoreProtected {
			t.Fatalf("expected error code %s, got %q", ErrCodeCloudCoreProtected, errBody.Code)
		}
		if strings.Contains(rec.Body.String(), secretPrompt) {
			t.Fatalf("secret prompt leaked in 403 response!")
		}
	}

	// 8B. Regular logged-in user download -> 403 CLOUD_CORE_PROTECTED
	recUserDL := env.doJSON(http.MethodGet, "/api/v1/skills/download?id="+cloudSkillID+"&format=zip", nil, "u-normal", "普通会员", "user")
	if recUserDL.Code != http.StatusForbidden {
		t.Fatalf("normal user download expected 403, got %d", recUserDL.Code)
	}
	var errUser struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(recUserDL.Body.Bytes(), &errUser)
	if errUser.Code != ErrCodeCloudCoreProtected {
		t.Fatalf("expected %s for normal user download, got %q", ErrCodeCloudCoreProtected, errUser.Code)
	}

	// 8C. Regular user GET detail must redact raw secretPrompt (prevent scraping plaintext!)
	recUserGet := env.doJSON(http.MethodGet, "/api/v1/skills/"+cloudSkillID, nil, "u-normal", "普通会员", "user")
	if recUserGet.Code != http.StatusOK {
		t.Fatalf("normal user GET detail failed: %d", recUserGet.Code)
	}
	if strings.Contains(recUserGet.Body.String(), secretPrompt) {
		t.Fatalf("paid_cloud_only secretPrompt must be redacted from non-admin GET response")
	}

	// 8D. Downloads count MUST still be 0 after blocked attempts
	adminView, _ := env.svc.GetSkill(Actor{UserID: "admin-1", Role: "admin", LoggedIn: true}, cloudSkillID)
	if adminView.Downloads != 0 {
		t.Fatalf("blocked download attempts must not increment downloads, got %d", adminView.Downloads)
	}
	if adminView.PromptTemplate != secretPrompt {
		t.Fatalf("admin should still see full promptTemplate")
	}

	// 8E. Regular logged-in user CAN still invoke controlled cloud canvas import!
	recUserImp := env.doJSON(http.MethodPost, "/api/v1/skills/import-canvas", CanvasImportRequest{
		SkillID:      cloudSkillID,
		TargetRoomID: "cloud-room-88",
		AnchorX:      50,
		AnchorY:      50,
	}, "u-normal", "普通会员", "user")
	if recUserImp.Code != http.StatusOK {
		t.Fatalf("expected controlled cloud canvas import to succeed for logged-in user, got %d body=%s",
			recUserImp.Code, recUserImp.Body.String())
	}

	// 8F. Admin backup download allowed when CanDownloadCloudCore is default (nil)
	recAdminDL := env.doJSON(http.MethodGet, "/api/v1/skills/download?id="+cloudSkillID+"&format=json", nil, "admin-1", "平台管理员", "admin")
	if recAdminDL.Code != http.StatusOK {
		t.Fatalf("expected admin download to succeed, got %d body=%s", recAdminDL.Code, recAdminDL.Body.String())
	}

	// 8G. Strict custom CanDownloadCloudCore policy returning false blocks even admin
	strictMux := http.NewServeMux()
	strictOpts := env.opts
	strictOpts.CanDownloadCloudCore = func(userID, role string, skill *SkillItem) bool { return false }
	env.svc.RegisterRoutes(strictMux, strictOpts)
	reqStrict := httptest.NewRequest(http.MethodGet, "/api/v1/skills/download?id="+cloudSkillID+"&format=zip", nil)
	reqStrict.Header.Set("X-Test-User-ID", "admin-1")
	reqStrict.Header.Set("X-Test-Role", "admin")
	recStrict := httptest.NewRecorder()
	strictMux.ServeHTTP(recStrict, reqStrict)
	if recStrict.Code != http.StatusForbidden {
		t.Fatalf("expected 403 under strict CanDownloadCloudCore=false, got %d", recStrict.Code)
	}
}

// =============================================================================
// 9. Like Toggle & High-Concurrency Race-Safety Stress Test
// =============================================================================

func TestLikeToggleAndConcurrencySafety(t *testing.T) {
	env := newTestEnv(t, true) // enable atomic disk persistence during concurrency stress test

	const targetID = "seed-skill-character-3view-lock"
	before, _ := env.svc.GetSkill(Actor{}, targetID)

	// Toggle like ON -> OFF -> ON
	r1 := env.doJSON(http.MethodPost, "/api/v1/skills/like", map[string]string{"skillId": targetID}, "u-like", "点赞侠", "user")
	if r1.Code != http.StatusOK {
		t.Fatalf("like 1 failed: %d %s", r1.Code, r1.Body.String())
	}
	var lr1 LikeResult
	_ = json.Unmarshal(r1.Body.Bytes(), &lr1)
	if !lr1.Liked || lr1.Likes != before.Likes+1 {
		t.Fatalf("expected liked=true likes=%d, got %+v", before.Likes+1, lr1)
	}

	r2 := env.doJSON(http.MethodPost, "/api/v1/skills/like", map[string]string{"skillId": targetID}, "u-like", "点赞侠", "user")
	var lr2 LikeResult
	_ = json.Unmarshal(r2.Body.Bytes(), &lr2)
	if lr2.Liked || lr2.Likes != before.Likes {
		t.Fatalf("expected toggle unlike back to likes=%d, got %+v", before.Likes, lr2)
	}

	// Concurrent storm: 24 goroutines executing reads, creates, likes, canvas imports, and ZIP downloads simultaneously
	const workers = 24
	var wg sync.WaitGroup
	errCh := make(chan error, workers*6)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			actor := Actor{
				UserID:   fmt.Sprintf("worker-%d", idx),
				Username: fmt.Sprintf("并发用户%d", idx),
				Role:     "user",
				LoggedIn: true,
			}

			// Read
			if len(env.svc.ListSkills(actor, ListFilter{Sort: "popular"})) < 8 {
				errCh <- fmt.Errorf("worker %d saw fewer than 8 skills", idx)
				return
			}
			_ = env.svc.ListCategories()

			// Create
			created, err := env.svc.CreateSkill(actor, CreateSkillInput{
				Name:       fmt.Sprintf("并发上传技能-%d", idx),
				Category:   "通用工具",
				Purpose:    "并发压力验证用途",
				UsageGuide: "并发压力验证使用方法",
			})
			if err != nil {
				errCh <- fmt.Errorf("worker %d create failed: %w", idx, err)
				return
			}

			// Like
			if _, err := env.svc.LikeSkill(actor, targetID, "like"); err != nil {
				errCh <- fmt.Errorf("worker %d like failed: %w", idx, err)
				return
			}

			// Import into canvas
			if _, err := env.svc.ImportSkillToCanvas(actor, CanvasImportRequest{
				SkillID:      created.ID,
				TargetRoomID: "room-concurrent",
				AnchorX:      float64(idx * 100),
				AnchorY:      50,
			}, env.opts.OnImportToRoom); err != nil {
				errCh <- fmt.Errorf("worker %d import failed: %w", idx, err)
				return
			}

			// ZIP Export
			art, err := env.svc.ExportSkill(actor, created.ID, ExportFormatZIP, nil)
			if err != nil || len(art.Data) == 0 {
				errCh <- fmt.Errorf("worker %d export failed: %v", idx, err)
				return
			}
		}(i)
	}

	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrency error: %v", err)
	}

	// Verify final counts are exact with zero lost increments
	finalItems := env.svc.ListSkills(Actor{}, ListFilter{})
	if len(finalItems) != 25+workers {
		t.Fatalf("expected %d total skills after concurrent creates, got %d", 25+workers, len(finalItems))
	}
	afterLike, _ := env.svc.GetSkill(Actor{}, targetID)
	if afterLike.Likes != before.Likes+workers {
		t.Fatalf("expected exact likes=%d after %d distinct workers, got %d", before.Likes+workers, workers, afterLike.Likes)
	}
}
