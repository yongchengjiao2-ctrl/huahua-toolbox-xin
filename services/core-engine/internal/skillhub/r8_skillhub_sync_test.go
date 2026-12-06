package skillhub

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func buildTestSkillZIP(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create %s: %v", name, err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func TestR8SkillHubZIPUploadValidationAndYingceDiskSync(t *testing.T) {
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	// 1. Verify read-only discovery finds real YingceCanvas\data\skill-packages on this machine
	detectedDirs := svc.DetectYingceSkillPackagesDirs()
	foundYingce := false
	for _, d := range detectedDirs {
		if strings.Contains(strings.ToLower(d), strings.ToLower(filepath.Join("YingceCanvas", "data", "skill-packages"))) {
			foundYingce = true
		}
	}
	if !foundYingce {
		t.Fatalf("expected DetectYingceSkillPackagesDirs to include YingceCanvas\\data\\skill-packages, got %v", detectedDirs)
	}

	// 2. Isolate sync target to temp YingceCanvas\data\skill-packages so tests never pollute real user disk
	tempYingceSkillDir := filepath.Join(t.TempDir(), "YingceCanvas", "data", "skill-packages")
	svc.SetYingceSkillPackagesDirs([]string{tempYingceSkillDir})

	actor := Actor{UserID: "u_director", Username: "导演小花", Role: "member", LoggedIn: true}

	// 3. Upload a real Yingce-format ZIP (SKILL.md frontmatter + template.md) -> parses name/purpose/usageGuide & creates skill
	validZip := buildTestSkillZIP(t, map[string]string{
		"SKILL.md": `---
name: 影策古装武侠分镜技能包
description: 将武侠对决剧本转为高燃 15 秒 Seedance 2.0 镜头提示词，保证服装武器跨镜一致。
category: 打戏提示词
version: "1.2.0"
tags:
  - 武侠打戏
  - Seedance
---

# 影策古装武侠分镜技能包

## 使用方法
1. 粘贴本集武侠打斗剧本与角色定妆图。
2. 一键导入影策无限画布后，按节点顺序执行脚本拆分与首尾帧视频生成。
`,
		"template.md": "镜头语言：低机位跟拍，剑气破风，4K 电影质感，保持主角青衣长剑一致。",
	})

	created, err := svc.CreateSkillFromPackage(actor, "wuxia-action.zip", validZip, nil)
	if err != nil {
		t.Fatalf("CreateSkillFromPackage(.zip) failed: %v", err)
	}
	if created.Name != "影策古装武侠分镜技能包" || !strings.Contains(created.Purpose, "武侠对决剧本") || !strings.Contains(created.UsageGuide, "一键导入影策无限画布") {
		t.Fatalf("unexpected parsed ZIP skill: %+v", created)
	}
	if !strings.Contains(created.PromptTemplate, "青衣长剑一致") {
		t.Fatalf("expected template.md to populate PromptTemplate, got %q", created.PromptTemplate)
	}

	// 4. Invalid ZIP missing required purpose/name must fail validation cleanly
	badZip := buildTestSkillZIP(t, map[string]string{
		"notes.txt": "just random text without skill metadata",
	})
	if _, err := svc.CreateSkillFromPackage(actor, "broken.zip", badZip, nil); err == nil {
		t.Fatalf("expected invalid ZIP without SKILL.md or skill.json to be rejected")
	}

	// 5. ImportSkillToCanvas must inject nodes AND sync <slug>/<md5>.zip to YingceCanvas\data\skill-packages\
	var importedNodes []CanvasImportNode
	imp, err := svc.ImportSkillToCanvas(actor, CanvasImportRequest{
		SkillID:      created.ID,
		TargetRoomID: "room-main-studio",
		AnchorX:      120,
		AnchorY:      180,
	}, func(roomID, userID string, nodes []CanvasImportNode, edges []CanvasImportEdge) error {
		importedNodes = nodes
		return nil
	})
	if err != nil {
		t.Fatalf("ImportSkillToCanvas failed: %v", err)
	}
	if !imp.ImportedToRoom || len(importedNodes) == 0 {
		t.Fatalf("expected nodes imported into collab room, got imported=%v len=%d", imp.ImportedToRoom, len(importedNodes))
	}
	if !imp.SyncedToYingce || imp.YingcePackagePath == "" {
		t.Fatalf("expected SyncedToYingce=true and YingcePackagePath populated, got %+v", imp)
	}
	if !strings.HasPrefix(imp.YingcePackagePath, tempYingceSkillDir) || !strings.HasSuffix(imp.YingcePackagePath, ".zip") {
		t.Fatalf("unexpected YingcePackagePath: %s", imp.YingcePackagePath)
	}

	// Verify the synced ZIP file on disk is real, valid, and contains Yingce-compatible SKILL.md + skill.json + template.md
	diskBytes, err := os.ReadFile(imp.YingcePackagePath)
	if err != nil || len(diskBytes) < 100 {
		t.Fatalf("failed reading synced ZIP on disk: err=%v len=%d", err, len(diskBytes))
	}
	zr, err := zip.NewReader(bytes.NewReader(diskBytes), int64(len(diskBytes)))
	if err != nil {
		t.Fatalf("synced ZIP on disk is corrupt: %v", err)
	}
	entryNames := make(map[string]bool)
	for _, f := range zr.File {
		entryNames[f.Name] = true
	}
	for _, mustHave := range []string{"SKILL.md", "skill.json", "yingce-canvas-template.json", "template.md"} {
		if !entryNames[mustHave] {
			t.Fatalf("synced Yingce ZIP missing %s, entries=%v", mustHave, entryNames)
		}
	}

	// 6. Verify HTTP routes /api/v1/skills/sync-yingce & /api/v1/skills/yingce-status & /download
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux, RouteOptions{
		RequireAuth: func(w http.ResponseWriter, r *http.Request) (string, string, string, bool) {
			return actor.UserID, actor.Username, actor.Role, true
		},
		OptionalAuth: func(r *http.Request) (string, string, string, bool) {
			return actor.UserID, actor.Username, actor.Role, true
		},
	})

	recStatus := httptest.NewRecorder()
	mux.ServeHTTP(recStatus, httptest.NewRequest(http.MethodGet, "/api/v1/skills/yingce-status", nil))
	if recStatus.Code != http.StatusOK {
		t.Fatalf("GET /yingce-status failed: %d %s", recStatus.Code, recStatus.Body.String())
	}
	var stBody struct {
		OK     bool             `json:"ok"`
		Yingce YingceSyncStatus `json:"yingce"`
	}
	if err := json.Unmarshal(recStatus.Body.Bytes(), &stBody); err != nil || !stBody.Yingce.Detected || stBody.Yingce.ExistingPkgCount < 1 {
		t.Fatalf("unexpected /yingce-status body: %s err=%v", recStatus.Body.String(), err)
	}

	recSync := httptest.NewRecorder()
	reqSync := httptest.NewRequest(http.MethodPost, "/api/v1/skills/sync-yingce", strings.NewReader(`{"skillId":"`+created.ID+`"}`))
	reqSync.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(recSync, reqSync)
	if recSync.Code != http.StatusOK || !strings.Contains(recSync.Body.String(), ".zip") {
		t.Fatalf("POST /sync-yingce failed: %d %s", recSync.Code, recSync.Body.String())
	}
}
