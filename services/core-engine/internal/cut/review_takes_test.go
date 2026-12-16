package cut

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestReviewTakes(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("ffmpeg")
	}
	f := filepath.Join(t.TempDir(), "take.mp4")
	synth(t, e, f, "-f", "lavfi", "-i", "color=c=black:s=160x120:r=25:d=1", "-f", "lavfi", "-i", "color=c=red:s=160x120:r=25:d=2", "-f", "lavfi", "-i", "anullsrc=d=3", "-filter_complex", "[0:v][1:v]concat=n=2:v=1[v]", "-map", "[v]", "-map", "2:a", "-c:v", "libx264", "-preset", "ultrafast")
	p, _ := e.CreateProject("sample", "original")
	p, added, _, err := e.ImportPaths(context.Background(), p.ID, Actor{Kind: "ui"}, []string{f})
	if err != nil {
		t.Fatal(err)
	}
	args, _ := json.Marshal(map[string]any{"projectId": p.ID, "mediaIds": []string{added[0].ID}, "context": "迟疑"})
	r, err := reviewTakesTool().run(context.Background(), e, "test", args)
	if err != nil {
		t.Fatal(err)
	}
	a := r.(map[string]any)["candidates"].([]takeChoice)
	if len(a) != 1 || a[0].In < 900000 || len(a[0].Pauses) != 1 || a[0].Caution == "" {
		t.Fatalf("%+v", a)
	}
}
