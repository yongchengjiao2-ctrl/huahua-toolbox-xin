package creation

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/membership"
)

// A stand-in for VSR's backend.main so the batch runner can be exercised without the real models.
const fakeVSRBackend = `
import os, shutil
class SubtitleRemover:
    def __init__(self, path, gui_mode=False):
        self.video_path = path
        self.frame_height, self.frame_width, self.frame_count = 1080, 1920, 10
        self.is_picture = False
        self.sub_areas = []
        self.video_out_path = os.path.splitext(path)[0] + "_no_sub.mp4"
        self._l = []
        if "broken" in path:
            raise RuntimeError("bad video")
    def add_progress_listener(self, fn):
        self._l.append(fn)
    def run(self):
        assert self.sub_areas == [(810, 1080, 0, 1920)], self.sub_areas
        for p in (10, 50, 100):
            for fn in self._l:
                fn(p, p == 100)
        shutil.copy(self.video_path, self.video_out_path)
`

func TestVSRBatchRunner(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available")
	}
	dir := t.TempDir()
	root := filepath.Join(dir, "vsr")
	_ = os.MkdirAll(filepath.Join(root, "backend"), 0o755)
	_ = os.MkdirAll(filepath.Join(root, "Python"), 0o755)
	_ = os.WriteFile(filepath.Join(root, "gui.py"), []byte(""), 0o644)
	_ = os.WriteFile(filepath.Join(root, "backend", "__init__.py"), []byte(""), 0o644)
	_ = os.WriteFile(filepath.Join(root, "backend", "main.py"), []byte(fakeVSRBackend), 0o644)
	if err := os.Symlink(py, filepath.Join(root, "Python", "python.exe")); err != nil {
		t.Skip("symlink unsupported")
	}
	mem, _ := membership.NewEngine(dir)
	svc, err := NewService(Config{DataDir: dir, Mode: "local", Membership: mem})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.LinkVSRPath(root); err != nil {
		t.Fatalf("link: %v", err)
	}
	in1 := filepath.Join(dir, "ep1.mp4")
	in2 := filepath.Join(dir, "broken.mp4")
	_ = os.WriteFile(in1, []byte("video"), 0o644)
	_ = os.WriteFile(in2, []byte("video"), 0o644)
	outDir := filepath.Join(dir, "out")

	if _, err := svc.StartVSRJob(VSRRunRequest{Inputs: []string{in1, in2}, OutputDir: outDir,
		Areas: []VSRArea{{X0: 0, Y0: 0.75, X1: 1, Y1: 1}}}); err != nil {
		t.Fatalf("start: %v", err)
	}
	if _, err := svc.StartVSRJob(VSRRunRequest{Inputs: []string{in1}}); err == nil {
		t.Fatal("second job should be refused while running")
	}
	var job *VSRJob
	for i := 0; i < 100; i++ {
		job = svc.VSRJobState()
		if job.State != "running" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if job.State != "error" {
		t.Fatalf("want error (one broken input), got %s %+v", job.State, job)
	}
	if job.Items[0].State != "done" || job.Items[0].Progress != 100 {
		t.Fatalf("item0: %+v", job.Items[0])
	}
	if !strings.HasSuffix(job.Items[0].Output, "ep1_去字幕.mp4") {
		t.Fatalf("output name: %s", job.Items[0].Output)
	}
	if b, err := os.ReadFile(job.Items[0].Output); err != nil || string(b) != "video" {
		t.Fatalf("output not written: %v", err)
	}
	if job.Items[1].State != "error" || !strings.Contains(job.Items[1].Message, "bad video") {
		t.Fatalf("item1: %+v", job.Items[1])
	}
}
