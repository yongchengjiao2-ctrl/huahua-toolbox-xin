package creation

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ---------------------------------------------------------------------------
// 去字幕批处理：直接调用 VSR 后端（无需打开 VSR 自带窗口）。
// 每个任务把一批视频交给 VSR 安装目录里的 Python 依次处理，逐行回传进度。
// ---------------------------------------------------------------------------

// VSRArea is a subtitle region expressed as fractions (0..1) of the frame.
type VSRArea struct {
	X0 float64 `json:"x0"`
	Y0 float64 `json:"y0"`
	X1 float64 `json:"x1"`
	Y1 float64 `json:"y1"`
}

// VSRJobItem is one video inside a job.
type VSRJobItem struct {
	Input    string `json:"input"`
	Output   string `json:"output"`
	State    string `json:"state"` // queued | running | done | error | cancelled
	Progress int    `json:"progress"`
	Message  string `json:"message,omitempty"`
}

// VSRJob is the public state of the current batch.
type VSRJob struct {
	ID         string       `json:"id"`
	State      string       `json:"state"` // running | done | error | cancelled
	PresetID   string       `json:"presetId"`
	Items      []VSRJobItem `json:"items"`
	StartedAt  string       `json:"startedAt"`
	FinishedAt string       `json:"finishedAt,omitempty"`
	Message    string       `json:"message,omitempty"`
}

// VSRRunRequest starts a batch.
type VSRRunRequest struct {
	Method      string    `json:"method,omitempty"`
	Strength    string    `json:"strength,omitempty"`
	ExpandPixel *int      `json:"expandPixel,omitempty"`
	Inputs      []string  `json:"inputs"`
	OutputDir   string    `json:"outputDir"`
	PresetID    string    `json:"presetId"`
	Areas       []VSRArea `json:"areas"`
}

var (
	vsrBatchMu     sync.Mutex
	vsrBatch       *VSRJob
	vsrBatchCancel context.CancelFunc
)

//go:embed vsr_legacy.py
var vsrLegacy string

var vsrRunnerScript = vsrLegacy + `
# 花花工具箱 · VSR 批处理入口（自动生成，请勿修改）
import os, sys, json, multiprocessing

def emit(**kw):
    sys.stdout.write("HHVSR " + json.dumps(kw, ensure_ascii=False) + "\n")
    sys.stdout.flush()

def main():
    with open(sys.argv[1], "r", encoding="utf-8") as f:
        job = json.load(f)
    root = os.path.dirname(os.path.abspath(__file__))
    os.chdir(root)
    sys.path.insert(0, root)
    sys.argv = sys.argv[:1]
    from backend import main as bm
    detector = None
    lama = None
    if hasattr(bm, "VideoInpaint") and not hasattr(bm.SubtitleRemover, "add_progress_listener"):
        bm.VideoInpaint = bounded_painter(bm.VideoInpaint)
        bm.LamaInpaint = bounded_painter(bm.LamaInpaint, single=True)
    for i, item in enumerate(job.get("items", [])):
        emit(event="start", index=i)
        try:
            sr = bm.SubtitleRemover(item["input"])
            if sr.frame_count <= 0 and not sr.is_picture:
                raise RuntimeError("无法读取视频")
            h, w = sr.frame_height, sr.frame_width
            areas = []
            for a in job.get("areas") or []:
                y0, y1 = int(a["y0"] * h), int(a["y1"] * h)
                x0, x1 = int(a["x0"] * w), int(a["x1"] * w)
                if y1 - y0 > 4 and x1 - x0 > 4:
                    areas.append((y0, y1, x0, x1))
            sr.sub_areas = areas
            if item.get("output"):
                os.makedirs(os.path.dirname(item["output"]), exist_ok=True)
                sr.video_out_path = item["output"]
            last = [-1]
            def on_progress(p, done, i=i, last=last):
                v = int(p)
                if v != last[0]:
                    last[0] = v
                    emit(event="progress", index=i, progress=v)
            if hasattr(sr, "add_progress_listener"):
                sr.add_progress_listener(on_progress)
            else:
                sr.video_out_name = sr.video_out_path
                if areas:
                    sr.sub_area = sr.sub_detector.sub_area = (min(a[0] for a in areas), max(a[1] for a in areas), min(a[2] for a in areas), max(a[3] for a in areas))
                cfg = job.get("settings") or {}
                mode = cfg.get("Main.InpaintMode", "sttn-auto").replace("-auto","")
                import torch
                if not torch.cuda.is_available():
                    torch.set_flush_denormal(True)
                    torch.set_num_threads(min(4, os.cpu_count() or 1))
                cpu_fine = mode == "propainter" and not (torch.cuda.is_available() and torch.backends.cudnn.is_available())
                if cpu_fine:
                    mode = "lama"
                    emit(event="notice", index=i, message="当前设备无法使用 CUDA 精细模式，已切换到 CPU 逐帧修补，耗时会更长")
                bm.config.MODE = bm.config.InpaintMode(mode)
                bm.config.STTN_SKIP_DETECTION = bool(areas)
                bm.config.SUBTITLE_AREA_DEVIATION_PIXEL = cfg.get("Main.SubtitleAreaDeviationPixel", 10)
                bm.config.STTN_MAX_LOAD_NUM = cfg.get("Sttn.MaxLoadNum", 50)
                bm.config.STTN_NEIGHBOR_STRIDE = cfg.get("Sttn.NeighborStride", 5)
                bm.config.STTN_REFERENCE_LENGTH = cfg.get("Sttn.ReferenceLength", 10)
                bm.config.PROPAINTER_MAX_LOAD_NUM = min(8, cfg.get("ProPainter.MaxLoadNum", 50))
                if mode == "propainter":
                    sr.sub_detector.split_range_by_scene = bounded_ranges(sr.sub_detector.split_range_by_scene)
                if mode in ("propainter", "lama"):
                    if lama is None:
                        lama = load_lama(bm.LamaInpaint, bm.config, cpu=cpu_fine or mode == "propainter")
                    sr.lama_inpaint = lama
                if mode == "lama":
                    sr.video_writer = ProgressWriter(sr.video_writer, sr.frame_count, on_progress)
                if mode != "sttn" or not areas:
                    if detector is None:
                        detector = prepare_detector(bm.config)
                    sr.sub_detector.text_detector = detector
                    detect = sr.sub_detector.detect_subtitle
                    count = [0]
                    def track(frame):
                        count[0] += 1
                        on_progress(50 * count[0] / max(1, sr.frame_count), False)
                        if sr.sub_area and getattr(detector, "hh_cpu", False):
                            return detect_region(detect, frame, sr.sub_area)
                        return detect(frame)
                    sr.sub_detector.detect_subtitle = track
                original = sr.update_progress
                def progress(*args, **kwargs):
                    original(*args, **kwargs)
                    on_progress(sr.progress_total, False)
                sr.update_progress = progress
            try:
                sr.run()
            finally:
                if hasattr(sr, "video_cap"):
                    sr.video_cap.release()
                if hasattr(sr, "video_writer"):
                    sr.video_writer.release()
            if not os.path.isfile(sr.video_out_path) or not os.path.getsize(sr.video_out_path):
                raise RuntimeError("去字幕未生成有效文件")
            emit(event="done", index=i, output=sr.video_out_path)
        except Exception as e:
            emit(event="error", index=i, message=(str(e).strip() or type(e).__name__)[-400:])

if __name__ == "__main__":
    multiprocessing.freeze_support()
    try:
        multiprocessing.set_start_method("spawn", force=True)
    except Exception:
        pass
    main()
`

func vsrConsolePython(py string) string {
	if py == "" {
		return ""
	}
	if strings.EqualFold(filepath.Base(py), "pythonw.exe") {
		alt := filepath.Join(filepath.Dir(py), "python.exe")
		if fi, err := os.Stat(alt); err == nil && !fi.IsDir() {
			return alt
		}
	}
	return py
}

func vsrOutputPath(input, outputDir string) string {
	base := strings.TrimSuffix(filepath.Base(input), filepath.Ext(input))
	dir := strings.TrimSpace(outputDir)
	if dir == "" {
		dir = filepath.Dir(input)
	}
	out := filepath.Join(dir, base+"_去字幕.mp4")
	for n := 2; n < 100; n++ {
		if _, err := os.Stat(out); os.IsNotExist(err) {
			break
		}
		out = filepath.Join(dir, fmt.Sprintf("%s_去字幕_%d.mp4", base, n))
	}
	return out
}

func cloneVSRJob(j *VSRJob) *VSRJob {
	if j == nil {
		return nil
	}
	c := *j
	c.Items = append([]VSRJobItem(nil), j.Items...)
	return &c
}

// VSRJobState returns a snapshot of the current / last batch (nil if none).
func (s *Service) VSRJobState() *VSRJob {
	vsrBatchMu.Lock()
	defer vsrBatchMu.Unlock()
	return cloneVSRJob(vsrBatch)
}

// CancelVSRJob stops the running batch.
func (s *Service) CancelVSRJob() *VSRJob {
	vsrBatchMu.Lock()
	cancel := vsrBatchCancel
	vsrBatchMu.Unlock()
	if cancel != nil {
		cancel()
	}
	return s.VSRJobState()
}

// StartVSRJob validates the request and starts processing in the background.
func (s *Service) StartVSRJob(req VSRRunRequest) (*VSRJob, error) {
	if s.mode == "server" {
		return nil, fmt.Errorf("%w: 去字幕只能在桌面客户端中使用", ErrCreationBadInput)
	}
	if req.ExpandPixel != nil && (*req.ExpandPixel < 0 || *req.ExpandPixel > 32) {
		return nil, fmt.Errorf("%w: 边缘扩展须在 0 到 32 像素之间", ErrCreationBadInput)
	}
	var items []VSRJobItem
	seen := map[string]bool{}
	for _, raw := range req.Inputs {
		p := filepath.Clean(strings.TrimSpace(raw))
		if p == "" || p == "." || seen[strings.ToLower(p)] {
			continue
		}
		fi, err := os.Stat(p)
		if err != nil || fi.IsDir() {
			return nil, fmt.Errorf("%w: 找不到文件 %s", ErrCreationBadInput, filepath.Base(p))
		}
		seen[strings.ToLower(p)] = true
		items = append(items, VSRJobItem{Input: p, Output: vsrOutputPath(p, req.OutputDir), State: "queued"})
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("%w: 请先添加视频", ErrCreationBadInput)
	}
	if len(items) > 200 {
		return nil, fmt.Errorf("%w: 单次最多 200 个视频", ErrCreationBadInput)
	}
	var areas []VSRArea
	for _, a := range req.Areas {
		clamp := func(v float64) float64 {
			if v < 0 {
				return 0
			}
			if v > 1 {
				return 1
			}
			return v
		}
		a = VSRArea{X0: clamp(a.X0), Y0: clamp(a.Y0), X1: clamp(a.X1), Y1: clamp(a.Y1)}
		if a.X1-a.X0 > 0.01 && a.Y1-a.Y0 > 0.01 {
			areas = append(areas, a)
		}
	}

	vsrBatchMu.Lock()
	defer vsrBatchMu.Unlock()
	if vsrBatch != nil && vsrBatch.State == "running" {
		return nil, fmt.Errorf("%w: 已有去字幕任务在进行中", ErrCreationBadInput)
	}
	switch req.Method {
	case "erase", "blur", "cover":
		if len(areas) != 1 || areas[0].X1-areas[0].X0 > .99 && areas[0].Y1-areas[0].Y0 > .99 {
			return nil, fmt.Errorf("%w: 请框选字幕区域，不能擦除整个画面", ErrCreationBadInput)
		}
		for _, it := range items {
			if !filepath.IsAbs(it.Input) {
				return nil, fmt.Errorf("%w: 请使用本机视频绝对路径", ErrCreationBadInput)
			}
		}
		return s.startLocalErase(req, items, areas[0]), nil
	case "", "ai":
	default:
		return nil, fmt.Errorf("%w: 未知修复方式", ErrCreationBadInput)
	}
	probe := s.ProbeVSRRuntime()
	py := vsrConsolePython(probe.PythonPath)
	root := probe.ComponentDir
	if py == "" || root == "" {
		return nil, fmt.Errorf("%w: 去字幕组件未安装或版本过旧，请先一键安装", ErrCreationBadInput)
	}
	if _, err := os.Stat(filepath.Join(root, "backend", "main.py")); err != nil {
		return nil, fmt.Errorf("%w: 去字幕组件不完整，请重新安装", ErrCreationBadInput)
	}

	if req.PresetID != "" {
		if _, err := s.applyVSRPreset(req.PresetID, req.ExpandPixel); err != nil {
			return nil, err
		}
	}

	script := filepath.Join(root, "huahua_vsr_run.py")
	if err := os.WriteFile(script, []byte(vsrRunnerScript), 0o644); err != nil {
		return nil, fmt.Errorf("写入任务脚本失败：%v", err)
	}
	jobFile := filepath.Join(os.TempDir(), fmt.Sprintf("huahua-vsr-job-%d.json", time.Now().UnixNano()))
	payload := map[string]any{"items": items, "areas": areas}
	for _, preset := range VSRPresets {
		if preset.ID == req.PresetID {
			payload["settings"] = preset.settings(req.ExpandPixel)
		}
	}
	raw, _ := json.Marshal(payload)
	if err := os.WriteFile(jobFile, raw, 0o600); err != nil {
		return nil, fmt.Errorf("写入任务文件失败：%v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	job := &VSRJob{
		ID:        fmt.Sprintf("vsr_%d", time.Now().UnixNano()),
		State:     "running",
		PresetID:  req.PresetID,
		Items:     items,
		StartedAt: time.Now().Format(time.RFC3339),
	}
	vsrBatch = job
	vsrBatchCancel = cancel

	go s.runVSRJob(ctx, cancel, py, root, script, jobFile)
	return cloneVSRJob(job), nil
}

func (s *Service) runVSRJob(ctx context.Context, cancel context.CancelFunc, py, root, script, jobFile string) {
	defer cancel()
	defer os.Remove(jobFile)

	update := func(fn func(j *VSRJob)) {
		vsrBatchMu.Lock()
		if vsrBatch != nil {
			fn(vsrBatch)
		}
		vsrBatchMu.Unlock()
	}
	finish := func(state, msg string) {
		update(func(j *VSRJob) {
			j.State = state
			j.Message = msg
			j.FinishedAt = time.Now().Format(time.RFC3339)
			for i := range j.Items {
				if j.Items[i].State == "queued" || j.Items[i].State == "running" {
					if state == "cancelled" {
						j.Items[i].State = "cancelled"
					} else {
						j.Items[i].State = "error"
						if j.Items[i].Message == "" {
							j.Items[i].Message = msg
						}
					}
				}
			}
		})
		vsrBatchMu.Lock()
		if vsrBatch != nil && vsrBatch.State != "running" {
			vsrBatchCancel = nil
		}
		vsrBatchMu.Unlock()
	}

	cmd := exec.CommandContext(ctx, py, "-X", "utf8", script, jobFile)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "PYTHONIOENCODING=utf-8", "PYTHONUNBUFFERED=1", "QPT_MODE=Running", "NO_ALBUMENTATIONS_UPDATE=1")
	applyVSRHiddenAttrs(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		finish("error", "无法启动去字幕："+err.Error())
		return
	}
	var tail []string
	var tailMu sync.Mutex
	stderr, _ := cmd.StderrPipe()
	if err := cmd.Start(); err != nil {
		finish("error", "无法启动去字幕："+err.Error())
		return
	}
	if stderr != nil {
		go func() {
			sc := bufio.NewScanner(stderr)
			sc.Buffer(make([]byte, 64<<10), 1<<20)
			for sc.Scan() {
				line := strings.TrimSpace(sc.Text())
				if line == "" {
					continue
				}
				tailMu.Lock()
				tail = append(tail, line)
				if len(tail) > 8 {
					tail = tail[len(tail)-8:]
				}
				tailMu.Unlock()
			}
		}()
	}

	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		pos := strings.Index(line, "HHVSR ")
		if pos < 0 {
			continue
		}
		line = line[pos:]
		var ev struct {
			Event    string `json:"event"`
			Index    int    `json:"index"`
			Progress int    `json:"progress"`
			Output   string `json:"output"`
			Message  string `json:"message"`
		}
		if json.Unmarshal([]byte(strings.TrimPrefix(line, "HHVSR ")), &ev) != nil {
			continue
		}
		update(func(j *VSRJob) {
			if ev.Index < 0 || ev.Index >= len(j.Items) {
				return
			}
			it := &j.Items[ev.Index]
			switch ev.Event {
			case "start":
				it.State = "running"
				it.Progress = 0
				j.Message = ""
			case "notice":
				j.Message = ev.Message
			case "progress":
				it.State = "running"
				if ev.Progress >= 0 && ev.Progress <= 100 {
					it.Progress = ev.Progress
				}
			case "done":
				it.State = "done"
				it.Progress = 100
				if ev.Output != "" {
					it.Output = ev.Output
				}
			case "error":
				it.State = "error"
				it.Message = ev.Message
			}
		})
	}
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		finish("cancelled", "已取消")
		return
	}
	if waitErr != nil {
		tailMu.Lock()
		msg := strings.Join(tail, " | ")
		tailMu.Unlock()
		if len(msg) > 400 {
			msg = msg[len(msg)-400:]
		}
		if msg == "" {
			msg = waitErr.Error()
		}
		finish("error", "去字幕中断："+msg)
		return
	}
	state := "done"
	snap := s.VSRJobState()
	if snap != nil {
		for _, it := range snap.Items {
			if it.State != "done" {
				if it.Message != "" {
					finish("error", filepath.Base(it.Input)+"："+it.Message)
					return
				}
				state = "error"
				break
			}
		}
	}
	if state == "done" {
		finish("done", "")
	} else {
		finish("error", "部分视频处理失败")
	}
}

// Called under vsrBatchMu. The original offline filters share the AI batch controls.
func (s *Service) startLocalErase(req VSRRunRequest, items []VSRJobItem, area VSRArea) *VSRJob {
	ctx, cancel := context.WithCancel(context.Background())
	job := &VSRJob{ID: fmt.Sprintf("erase_%d", time.Now().UnixNano()), State: "running", PresetID: req.Method, Items: items, StartedAt: time.Now().Format(time.RFC3339)}
	vsrBatch, vsrBatchCancel = job, cancel
	go func() {
		defer cancel()
		state, msg := "done", "处理完成"
		for i := range items {
			vsrBatchMu.Lock()
			if ctx.Err() != nil {
				vsrBatchMu.Unlock()
				break
			}
			it := &items[i]
			it.State = "running"
			job.Message = fmt.Sprintf("正在处理 %d / %d", i+1, len(items))
			vsrBatchMu.Unlock()
			res, err := s.ExecuteSubtitleRemoval(ctx, "", SubtitleRemovalRequest{
				InputVideoPath: it.Input, OutputDir: filepath.Dir(it.Output), Method: req.Method, Strength: req.Strength,
				Unit: "percent", X: area.X0 * 100, Y: area.Y0 * 100, Width: (area.X1 - area.X0) * 100, Height: (area.Y1 - area.Y0) * 100,
			})
			vsrBatchMu.Lock()
			if err == nil {
				it.Output = res.OutputDisplayPath
				it.Progress = 100
				it.State = "done"
			} else if ctx.Err() == nil {
				it.State = "error"
				it.Message = err.Error()
				state = "error"
				msg = it.Message
			}
			vsrBatchMu.Unlock()
		}
		vsrBatchMu.Lock()
		defer vsrBatchMu.Unlock()
		if ctx.Err() != nil {
			state, msg = "cancelled", "已取消"
			for i := range items {
				if items[i].State == "running" || items[i].State == "queued" {
					items[i].State = "cancelled"
				}
			}
		}
		job.State, job.Message, job.FinishedAt = state, msg, time.Now().Format(time.RFC3339)
		vsrBatchCancel = nil
	}()
	return cloneVSRJob(job)
}
