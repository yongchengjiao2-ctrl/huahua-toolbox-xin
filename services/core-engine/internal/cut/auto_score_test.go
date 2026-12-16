package cut

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestAutoSoundScore(t *testing.T) {
	root := t.TempDir()
	idx := filepath.Join(root, "score.json")
	t.Setenv("HUAHUA_AUDIO_INDEX_PATH", idx)
	e := testEngine(t)
	var items []any
	for i := 0; i < 2; i++ {
		name := fmt.Sprintf("氛围%d.wav", i)
		path := filepath.Join(root, name)
		synth(t, e, path, "-f", "lavfi", "-i", fmt.Sprintf("sine=frequency=%d:duration=10:sample_rate=48000", 520+i*100))
		items = append(items, map[string]any{"Name": name, "FullPath": path, "SourceRoot": root, "RelativePath": name, "Extension": ".wav", "Kind": "音乐", "DurationSeconds": 10})
	}
	if err := os.WriteFile(idx, mustJSON(map[string]any{"RootPath": root, "Items": items}), 0600); err != nil {
		t.Fatal(err)
	}
	p := withMedia(t, e, 8, 8)
	p, _, err := e.Do(p.ID, Actor{}, "", []Op{op("add_clip", map[string]string{"mediaId": "ma"}), op("add_clip", map[string]string{"mediaId": "mb"})})
	if err != nil {
		t.Fatal(err)
	}
	score, warning := e.planScore(p, 0, 16*Second, nil, 128)
	if len(score) != 2 || score[0].LibraryID == score[1].LibraryID || score[1].TargetUs != 8*Second {
		t.Fatalf("unexpected score %+v %s", score, warning)
	}
	tool := designSoundTool()
	req := map[string]any{"projectId": p.ID}
	preview, err := tool.run(context.Background(), e, "test", mustJSON(req))
	if err != nil {
		t.Fatal(err)
	}
	req["confirm"] = true
	if _, err = tool.run(context.Background(), e, "test", mustJSON(req)); err == nil {
		t.Fatal("missing preview")
	}
	req["previewId"] = preview.(map[string]any)["previewId"]
	if _, err = tool.run(context.Background(), e, "test", mustJSON(req)); err != nil {
		t.Fatal(err)
	}
	if _, err = tool.run(context.Background(), e, "test", mustJSON(req)); err == nil {
		t.Fatal("replay")
	}
	p, err = e.GetProject(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if more, _ := e.planScore(p, 0, 16*Second, nil, 128); len(more) != 0 {
		t.Fatal("overwrote existing music")
	}
	for _, tr := range p.Tracks {
		if tr.AudioRole == "music" && len(tr.Clips) == 2 && tr.Clips[0].Volume == .1 && tr.Clips[1].FadeInUs > 0 {
			return
		}
	}
	t.Fatal("missing score")
}
