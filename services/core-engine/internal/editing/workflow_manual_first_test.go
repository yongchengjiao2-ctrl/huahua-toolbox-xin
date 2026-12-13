package editing

import (
	"context"
	"math"
	"os/exec"
	"path/filepath"
	"testing"
)

// 第 1 集已手动剪好：第 1 集原样使用，其余集从原片第 1 集之后接着均分。
func TestProductionWorkflowManualFirstEpisode(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	root := t.TempDir()
	rawDir := filepath.Join(root, "raw")
	mk := func(path string, sec string) {
		cmd := exec.Command("ffmpeg", "-loglevel", "error", "-y", "-f", "lavfi", "-i", "testsrc2=size=320x568:rate=25:duration="+sec,
			"-f", "lavfi", "-i", "sine=frequency=330:duration="+sec, "-shortest", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", path)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("ffmpeg: %v %s", err, out)
		}
	}
	if err := exec.Command("mkdir", "-p", rawDir).Run(); err != nil {
		t.Fatal(err)
	}
	mk(filepath.Join(rawDir, "全集.mp4"), "20")
	firstEp := filepath.Join(root, "第1集_手剪.mp4")
	mk(firstEp, "6")

	svc, err := NewService(Config{DataDir: filepath.Join(root, "data"), Mode: "local", CheckJianyingAlive: func() bool { return false }})
	if err != nil {
		t.Fatal(err)
	}
	if !svc.Toolchain().Available {
		t.Skip("ffmpeg toolchain not detected")
	}
	exportMP4 := true
	exportDraft := false
	cp, err := svc.RunProductionWorkflow(context.Background(), "local-admin", ProductionWorkflowRequest{
		Title:            "测试剧",
		InputDir:         rawDir,
		ManualFirstEp:    firstEp,
		MakeSplit:        true,
		SplitMode:        "legacy",
		EpisodeCount:     3,
		SkipEpisodeCover: true,
		SplitRatio:       "9:16",
		SplitOutputDir:   filepath.Join(root, "out"),
		ExportMP4:        &exportMP4,
		ExportDraft:      &exportDraft,
	})
	if err != nil {
		t.Fatalf("workflow: %v", err)
	}
	var durs []float64
	for _, st := range cp.Steps {
		if st.Lane == "split" {
			durs = append(durs, st.VerifiedDurationSec)
		}
	}
	if len(durs) != 3 {
		t.Fatalf("expected 3 episodes, got %v", durs)
	}
	want := []float64{6, 7, 7}
	for i := range want {
		if math.Abs(durs[i]-want[i]) > 0.6 {
			t.Fatalf("episode %d duration %.2f, want about %.0f (all %v)", i+1, durs[i], want[i], durs)
		}
	}
}
