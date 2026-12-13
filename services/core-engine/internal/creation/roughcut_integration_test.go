package creation

import (
	"context"
	"encoding/json"
	"huahua-toolbox/core-engine/internal/editing"
	"os"
	"path/filepath"
	"testing"
)

func TestLocalRoughCutIntegration(t *testing.T) {
	dir := os.Getenv("HH_TEST_ROUGH_MEDIA")
	if dir == "" {
		t.Skip("set HH_TEST_ROUGH_MEDIA and HH_TEST_ROUGH_SCRIPT for a local run")
	}
	out := os.Getenv("HH_TEST_ROUGH_OUT")
	if out == "" {
		out = t.TempDir()
	}
	svc, e := editing.NewService(editing.Config{DataDir: t.TempDir(), Mode: "local", ExtractDialogue: RoughCutDialogues, DecodeScript: DecodeScriptBytes})
	if e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()
	r, e := svc.RunDramaRoughCut(ctx, "local-admin", editing.RoughCutRequest{Title: "逐句匹配测试", Mode: "overseas", MediaDir: dir, ScriptPath: os.Getenv("HH_TEST_ROUGH_SCRIPT"), Engine: "auto", ExportSRT: true, OutputDir: out})
	if e != nil {
		t.Fatal(e)
	}
	t.Log(len(r.Session.Chapters), len(r.Session.AlignedItems), len(r.Session.ReviewItems))
	j, _ := json.MarshalIndent(r.Session, "", "  ")
	if e = os.WriteFile(filepath.Join(out, "session.json"), j, 0600); e != nil {
		t.Fatal(e)
	}
	if len(r.Session.AlignedItems) == 0 {
		t.Fatal("no aligned speech")
	}
	p, _, e := svc.TransferRoughCutSession("local-admin", r.Session.ID, "")
	if e != nil {
		t.Fatal(e)
	}
	root := filepath.Join(out, "com.lveditor.draft")
	os.MkdirAll(root, 0755)
	reg, e := svc.RegisterProjectDraftToJianying(ctx, "local-admin", editing.RegisterJianyingRequest{ProjectID: p.ID, DraftName: "逐句匹配测试", OutputParentDir: filepath.Join(out, "drafts"), JianyingRootDir: root})
	if e != nil {
		t.Fatal(e)
	}
	t.Log(reg.RegisteredDir)
	for _, file := range []string{reg.RootMetaInfoFile, filepath.Join(reg.RegisteredDir, "draft_content.json")} {
		if b, e := os.ReadFile(file); e != nil || !json.Valid(b) {
			t.Fatal(file, e)
		}
	}
}
