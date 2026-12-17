package cut

import (
	"context"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"huahua-toolbox/core-engine/internal/cutjob"
)

func TestHH27Timeline(t *testing.T) {
	e, err := NewEngine(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	p, err := e.CreateProjectWith(ProjectOptions{Name: "fixture", Script: "镜头"})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(e.DataDir, "source.jpg")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = jpeg.Encode(f, image.NewRGBA(image.Rect(0, 0, 16, 16)), nil); err != nil {
		t.Fatal(err)
	}
	f.Close()
	p, err = e.AddMedia(p.ID, Actor{Kind: "ui"}, []*Media{{ID: "src", Kind: "image", Name: "image", Path: path}})
	if err != nil {
		t.Fatal(err)
	}
	in, err := e.publishedInput(context.Background(), p, []string{"cut.vision", "cut.copywrite"})
	if err != nil || len(in.Frames) != 1 {
		t.Fatal(err)
	}
	apply := func(v cutjob.Result) {
		t.Helper()
		out := cutjob.Output{Task: v.Feature, Project: p.ID, Rev: p.Rev, Result: v}
		if err := e.commitPublished(out); err != nil {
			t.Fatal(err)
		}
		if err := e.commitPublished(out); err != nil {
			t.Fatal(err)
		}
		updated, _ := e.GetProject(p.ID)
		if updated.Rev != p.Rev+1 || updated.AppliedTasks[out.Task] != cutjob.Hash(out) {
			t.Fatal("duplicate edit")
		}
		p = updated
	}
	apply(cutjob.Result{Feature: "cut.copywrite", Edit: &cutjob.Edit{Cuts: []cutjob.Cut{{MediaID: "src", Duration: 2 * Second}}}})
	if p.DurationUs() != 2*Second {
		t.Fatal("cuts")
	}
	apply(cutjob.Result{Feature: "cut.agent", Edit: &cutjob.Edit{ClipID: p.MainTrack().Clips[0].ID, To: Second}})
	if p.DurationUs() != Second {
		t.Fatal("trim")
	}
	apply(cutjob.Result{Feature: "cut.asr", Text: "测试文字"})
	apply(cutjob.Result{Feature: "cut.vision", Text: "画面描述"})
	apply(cutjob.Result{Feature: "cut.tts", Audio: testWAV(1)})
	apply(cutjob.Result{Feature: "cut.sfx.text", Audio: testWAV(1)})
	if len(p.Media) != 3 {
		t.Fatal("generated tracks")
	}
	if err = e.commitPublished(cutjob.Output{Task: "stale", Project: p.ID, Rev: p.Rev - 1, Result: cutjob.Result{Feature: "cut.title", Text: "old"}}); err == nil {
		t.Fatal("stale project")
	}
}
