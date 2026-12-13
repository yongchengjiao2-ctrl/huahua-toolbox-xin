package creation

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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

func runLegacyVSRTest(t *testing.T, script string) {
	t.Helper()
	py, err := exec.LookPath("python")
	if err != nil {
		py, err = exec.LookPath("python3")
		if err != nil {
			t.Skip("Python unavailable")
		}
	}
	cmd := exec.Command(py, "-c", vsrLegacy+script)
	cmd.Dir = t.TempDir()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("legacy VSR: %v %s", err, out)
	}
}

func TestVSRLaMaStreamAndRepair(t *testing.T) {
	runLegacyVSRTest(t, `
import sys
from pathlib import Path
from types import SimpleNamespace as NS
sys.modules["torch"] = NS(device=lambda s:s)
folder = Path.cwd() / "火山 2.0" / "big-lama"
folder.mkdir(parents=True)
cfg = NS(LAMA_MODEL_PATH=folder)
target = folder / "big-lama.pt"
first, second = folder/"big-lama_1.pt", folder/"big-lama_2.pt"
first.write_bytes(b"A"*1024)
second.write_bytes(b"B"*512)
(folder/"fs_manifest.csv").write_text("filename,filesize,encoding,header\nbig-lama_1.pt,1024,,\nbig-lama_2.pt,512,,\n")
def load(model_path, device=None):
    assert model_path.seekable() and model_path.read() == b"A"*1024 + b"B"*512
    model_path.seek(0)
    return device
assert load_lama(load,cfg,cpu=True) == "cpu"
target.write_bytes(b"partial")
assert load_lama(load,cfg) is None
second.unlink()
assert load_lama(load,cfg,cpu=True) == "cpu"
target.write_bytes(b"partial")
try:
    load_lama(load,cfg)
    raise AssertionError("missing part accepted")
except RuntimeError:
    assert target.read_bytes() == b"partial"
`)
}

func TestVSROCRCacheRepair(t *testing.T) {
	runLegacyVSRTest(t, `
import os, sys, pathlib
from types import SimpleNamespace as NS
root = pathlib.Path.cwd()
folder = root / "组件 数据"
folder.mkdir()
cfg = NS(DET_MODEL_PATH=folder, ONNX_PROVIDERS=["broken-provider"])
cache = folder / "model.onnx"
cache.touch()
valid = b"onnx" * 1024
exports = []
def export(model_filename, params_filename, save_file, **kwargs):
    assert pathlib.Path.cwd() == folder
    assert all(p.isascii() and not os.path.isabs(p) for p in [model_filename, params_filename, save_file])
    exports.append(save_file)
    pathlib.Path(save_file).write_bytes(valid)
def check(path, providers):
    if pathlib.Path(path).read_bytes() != valid or providers != ["CPUExecutionProvider"]:
        raise ValueError("invalid graph or provider")
    return True
sys.modules["paddle"] = NS(disable_signal_handler=lambda:None)
sys.modules["paddle2onnx"] = NS(export=export)
sys.modules["onnxruntime"] = NS(InferenceSession=check, SessionOptions=lambda:NS(add_session_config_entry=lambda k,v:None))
sys.modules["paddleocr.tools.infer"] = NS(utility=NS(parse_args=NS))
sys.modules["paddleocr.tools.infer.predict_det"] = NS(TextDetector=lambda args:NS(valid=check(args.det_model_dir,args.onnx_providers)))
assert prepare_detector(cfg) and cache.read_bytes()==valid and pathlib.Path.cwd()==root
assert prepare_detector(cfg) and len(exports)==1
cache.write_bytes(b"bad"*1024)
assert prepare_detector(cfg) and len(exports)==2
cache.write_bytes(b"bad")
sys.modules["paddle2onnx"].export = lambda **kw: pathlib.Path(kw["save_file"]).touch()
try:
    prepare_detector(cfg)
    raise AssertionError("empty export accepted")
except RuntimeError:
    assert cache.read_bytes()==b"bad" and pathlib.Path.cwd()==root and list(folder.iterdir())==[cache]
split = bounded_ranges(lambda intervals, points: intervals)
ranges = split([(1, 161)], [])
assert max(b-a+1 for a,b in ranges)<=16
assert [i for a,b in ranges for i in range(a,b+1)]==list(range(1,162))
`)
}

func TestVSRFineVideo(t *testing.T) {
	root, input := os.Getenv("HH_VSR_ROOT"), os.Getenv("HH_VSR_VIDEO")
	if root == "" || input == "" {
		t.Skip("optional full video test")
	}
	dir := t.TempDir()
	t.Setenv("HUAHUA_DATA_DIR", dir)
	mem, _ := membership.NewEngine(dir)
	svc, err := NewService(Config{DataDir: dir, Mode: "local", Membership: mem})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = svc.LinkVSRPath(root); err != nil {
		t.Fatal(err)
	}
	_, err = svc.StartVSRJob(VSRRunRequest{Inputs: []string{input}, PresetID: "3d-fine",
		Areas: []VSRArea{{X0: 0.096, Y0: 0.635, X1: 0.905, Y1: 0.893}}})
	if err != nil {
		t.Fatal(err)
	}
	last := -1
	for {
		job := svc.VSRJobState()
		item := job.Items[0]
		if item.Progress != last {
			t.Log(item.Progress)
			last = item.Progress
		}
		if job.State != "running" {
			if job.State != "done" {
				t.Fatal(job.Message)
			}
			t.Log(item.Output)
			return
		}
		time.Sleep(time.Second)
	}
}

func TestVSRBatchRunner(t *testing.T) {
	py, err := exec.LookPath("python")
	if err != nil {
		py, err = exec.LookPath("python3")
	}
	if err != nil {
		t.Skip("python3 not available")
	}
	dir := t.TempDir()
	t.Setenv("HUAHUA_DATA_DIR", dir)
	root := filepath.Join(dir, "vsr")
	_ = os.MkdirAll(filepath.Join(root, "backend"), 0o755)
	_ = os.MkdirAll(filepath.Join(root, "Python"), 0o755)
	_ = os.WriteFile(filepath.Join(root, "gui.py"), []byte(""), 0o644)
	_ = os.WriteFile(filepath.Join(root, "backend", "__init__.py"), []byte(""), 0o644)
	_ = os.WriteFile(filepath.Join(root, "backend", "main.py"), []byte(fakeVSRBackend), 0o644)
	target := filepath.Join(root, "Python", "python.exe")
	if err := os.Symlink(py, target); err != nil {
		if runtime.GOOS != "windows" || os.Link(py, target) != nil {
			t.Skip("Python link unsupported")
		}
		t.Setenv("PYTHONHOME", filepath.Dir(py))
		t.Setenv("PATH", filepath.Dir(py)+";"+os.Getenv("PATH"))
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
	if !strings.Contains(job.Message, "broken.mp4") || !strings.Contains(job.Message, "bad video") {
		t.Fatalf("missing failure detail: %q", job.Message)
	}
}

func TestVSREdgeExpansion(t *testing.T) {
	n := 28
	for _, p := range VSRPresets {
		const key = "Main.SubtitleAreaDeviationPixel"
		initial := p.Values[key]
		if p.settings(&n)[key] != 28 || p.settings(nil)[key] != initial {
			t.Fatal(p.ID)
		}
	}
}

func TestVSRRestoreErase(t *testing.T) {
	if _, e := exec.LookPath("ffmpeg"); e != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	mem, _ := membership.NewEngine(dir)
	svc, err := NewService(Config{DataDir: dir, Mode: "local", Membership: mem})
	if err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(dir, "测试.mp4")
	if b, e := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=black:s=320x180:d=1", "-f", "lavfi", "-i", "anullsrc=d=1", "-vf", "drawbox=x=100:y=132:w=120:h=10:color=white:t=fill", "-c:v", "libx264", "-c:a", "aac", input).CombinedOutput(); e != nil {
		t.Fatalf("%v %s", e, b)
	}
	for _, method := range []string{"erase", "blur", "cover"} {
		req := VSRRunRequest{Inputs: []string{input}, Method: method, Strength: "fine", Areas: []VSRArea{{X0: .25, Y0: .67, X1: .75, Y1: .86}}}
		job, e := svc.StartVSRJob(req)
		if e != nil {
			t.Fatal(e)
		}
		deadline := time.Now().Add(30 * time.Second)
		for job.State == "running" && time.Now().Before(deadline) {
			time.Sleep(50 * time.Millisecond)
			job = svc.VSRJobState()
		}
		if job.State != "done" {
			t.Fatalf("%s: %+v", method, job)
		}
		if method == "erase" {
			b, e := exec.Command("ffmpeg", "-v", "error", "-i", job.Items[0].Output, "-frames:v", "1", "-pix_fmt", "gray", "-f", "rawvideo", "-").Output()
			if e != nil || len(b) != 320*180 || b[136*320+150] > 15 {
				t.Fatal("subtitle still visible", e)
			}
		}
	}
}
