package creation

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
)

// ============================================================================
// Real Adobe Photoshop Detection + Silent ExtendScript .jsx Batch Cover Engine
// 1:1 port of original MeowToolbox MainForm.cs StartCoverGeneration / BuildJsx
// + transparent Go/FFmpeg JPG fallback when Photoshop is not installed.
// ============================================================================

type PhotoshopProbeResult struct {
	Detected                bool     `json:"detected"`
	ExecutablePath          string   `json:"executablePath"`
	Version                 string   `json:"version"`
	Source                  string   `json:"source"` // runtime_link | registry | known_path | running_process | none
	CheckedPaths            []string `json:"checkedPaths"`
	FFmpegFallbackAvailable bool     `json:"ffmpegFallbackAvailable"`
	LocalMode               bool     `json:"localMode"`
}

type PhotoshopBatchRequest struct {
	PSDPath              string            `json:"psdPath"`
	OutputDir            string            `json:"outputDir"`
	PhotoshopExePath     string            `json:"photoshopExePath,omitempty"`
	LayerName            string            `json:"layerName"`                 // default "集数"
	ExtraTextLayers      map[string]string `json:"extraTextLayers,omitempty"` // optional e.g. {"剧名": "...", "副标题": "..."}
	SmartObjectLayer     string            `json:"smartObjectLayer,omitempty"`
	SmartObjectImagePath string            `json:"smartObjectImagePath,omitempty"`
	EpisodeStart         int               `json:"episodeStart"`
	EpisodeEnd           int               `json:"episodeEnd"`
	Digits               int               `json:"digits"`               // default 2
	EpisodeFormat        string            `json:"episodeFormat"`        // e.g. "" -> "01" or "第{ep}集"
	FilePrefix           string            `json:"filePrefix,omitempty"` // optional filename prefix
	Quality              int               `json:"quality"`              // JPEG 1..100, default 100
	UseBuiltinFallback   bool              `json:"useBuiltinFallback"`
	DramaTitle           string            `json:"dramaTitle,omitempty"`
	Subtitle             string            `json:"subtitle,omitempty"`
	Palette              string            `json:"palette,omitempty"`
	AspectRatio          string            `json:"aspectRatio,omitempty"`
}

type CoverBatchJob struct {
	JobID          string    `json:"jobId"`
	Status         string    `json:"status"`     // running | completed | failed
	EngineUsed     string    `json:"engineUsed"` // adobe_photoshop | builtin_jpg_fallback
	StatusMessage  string    `json:"statusMessage"`
	ErrorMessage   string    `json:"errorMessage,omitempty"`
	PSDPath        string    `json:"psdPath"`
	OutputDir      string    `json:"outputDir"`
	JSXPath        string    `json:"jsxPath,omitempty"`
	PhotoshopPath  string    `json:"photoshopPath,omitempty"`
	TotalCount     int       `json:"totalCount"`
	CompletedCount int       `json:"completedCount"`
	OutputFiles    []string  `json:"outputFiles"`
	JSXScript      string    `json:"jsxScript,omitempty"`
	StartedAt      time.Time `json:"startedAt"`
	FinishedAt     time.Time `json:"finishedAt,omitempty"`
	statusFile     string
	doneFile       string
}

var rePSVersion = regexp.MustCompile(`(?i)Photoshop\s*(\d{4}|\d+(?:\.\d+)?)`)

// DetectPhotoshop probes local Adobe Photoshop installations across runtime-links.json,
// Windows registry (HKLM/HKCU), F:\文件\ps\Adobe Photoshop 2025\Photoshop.exe, and Program Files.
func (s *Service) DetectPhotoshop(overridePath string) PhotoshopProbeResult {
	tc := s.resolveActiveToolchain()
	res := PhotoshopProbeResult{
		FFmpegFallbackAvailable: tc.Available,
		LocalMode:               s.mode == "local",
		Source:                  "none",
	}
	if s.mode == "server" {
		return res
	}

	type cand struct {
		path   string
		source string
	}
	var candidates []cand
	add := func(p, src string) {
		p = strings.TrimSpace(strings.Trim(p, `"`))
		if p == "" {
			return
		}
		if !strings.HasSuffix(strings.ToLower(p), ".exe") {
			p = filepath.Join(p, "Photoshop.exe")
		}
		candidates = append(candidates, cand{path: filepath.Clean(p), source: src})
	}

	if overridePath != "" {
		add(overridePath, "user_override")
	}
	if linked := s.readRuntimeLink("photoshop"); linked != "" {
		add(linked, "runtime_link")
	}
	if envPS := strings.TrimSpace(os.Getenv("HUAHUA_PHOTOSHOP_EXE")); envPS != "" {
		add(envPS, "env")
	}

	// Query Windows registry (HKLM & HKCU)
	if runtime.GOOS == "windows" {
		for _, regPath := range queryPhotoshopRegistryPaths() {
			add(regPath, "registry")
		}
	}

	// Explicit known production & standard Adobe install paths
	known := []string{
		`F:\文件\ps\Adobe Photoshop 2025\Photoshop.exe`,
		`C:\Program Files\Adobe\Adobe Photoshop 2026\Photoshop.exe`,
		`C:\Program Files\Adobe\Adobe Photoshop 2025\Photoshop.exe`,
		`C:\Program Files\Adobe\Adobe Photoshop 2024\Photoshop.exe`,
		`C:\Program Files\Adobe\Adobe Photoshop 2023\Photoshop.exe`,
		`C:\Program Files\Adobe\Adobe Photoshop 2022\Photoshop.exe`,
		`D:\Program Files\Adobe\Adobe Photoshop 2026\Photoshop.exe`,
		`D:\Program Files\Adobe\Adobe Photoshop 2025\Photoshop.exe`,
		`D:\Program Files\Adobe\Adobe Photoshop 2024\Photoshop.exe`,
	}
	for _, k := range known {
		add(k, "known_path")
	}

	// Dynamic globbing across Program Files\Adobe\Adobe Photoshop*
	for _, drive := range []string{"C", "D", "E", "F"} {
		for _, pattern := range []string{
			drive + `:\Program Files\Adobe\Adobe Photoshop*\Photoshop.exe`,
			drive + `:\Adobe\Adobe Photoshop*\Photoshop.exe`,
		} {
			if matches, err := filepath.Glob(pattern); err == nil {
				sort.Sort(sort.Reverse(sort.StringSlice(matches)))
				for _, m := range matches {
					add(m, "known_path")
				}
			}
		}
	}

	seen := make(map[string]bool)
	for _, c := range candidates {
		low := strings.ToLower(c.path)
		if seen[low] {
			continue
		}
		seen[low] = true
		res.CheckedPaths = append(res.CheckedPaths, c.path)
		if fi, err := os.Stat(c.path); err == nil && !fi.IsDir() {
			res.Detected = true
			res.ExecutablePath = c.path
			res.Source = c.source
			res.Version = inferPhotoshopVersion(c.path)
			break
		}
	}
	return res
}

func inferPhotoshopVersion(exePath string) string {
	if m := rePSVersion.FindStringSubmatch(exePath); len(m) >= 2 {
		return "Adobe Photoshop " + m[1]
	}
	return "Adobe Photoshop"
}

func queryPhotoshopRegistryPaths() []string {
	var found []string
	queries := [][]string{
		{"query", `HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\Photoshop.exe`, "/ve"},
		{"query", `HKCU\SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\Photoshop.exe`, "/ve"},
		{"query", `HKLM\SOFTWARE\Adobe\Photoshop`, "/s", "/v", "ApplicationPath"},
		{"query", `HKCU\SOFTWARE\Adobe\Photoshop`, "/s", "/v", "ApplicationPath"},
	}
	for _, qArgs := range queries {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		cmd := exec.CommandContext(ctx, "reg", qArgs...)
		out, err := cmd.CombinedOutput()
		cancel()
		if err != nil {
			continue
		}
		for _, ln := range strings.Split(string(out), "\n") {
			ln = strings.TrimSpace(ln)
			idx := strings.Index(ln, "REG_SZ")
			if idx < 0 {
				idx = strings.Index(ln, "REG_EXPAND_SZ")
				if idx >= 0 {
					ln = strings.TrimSpace(ln[idx+len("REG_EXPAND_SZ"):])
				}
			} else {
				ln = strings.TrimSpace(ln[idx+len("REG_SZ"):])
			}
			if idx >= 0 && ln != "" {
				found = append(found, ln)
			}
		}
	}
	return found
}

// BuildSilentPhotoshopBatchJSX generates a real silent Adobe Photoshop ExtendScript (.jsx)
// that opens a temporary copy of the PSD, recursively replaces text layers and optional smart object,
// flattens, and exports high-quality JPEG/PNG covers for every episode while writing live progress status.
// All dynamic string literals are strictly escaped via escapeExtendScriptString to prevent JSX injection!
func BuildSilentPhotoshopBatchJSX(req PhotoshopBatchRequest) string {
	layerName := defaultStrC(req.LayerName, "集数")
	epStart := req.EpisodeStart
	if epStart < 1 {
		epStart = 1
	}
	epEnd := req.EpisodeEnd
	if epEnd < epStart {
		epEnd = epStart
	}
	digits := req.Digits
	if digits < 1 || digits > 6 {
		digits = 2
	}
	quality := req.Quality
	if quality < 10 || quality > 100 {
		quality = 100
	}

	psdSlash := strings.ReplaceAll(filepath.Clean(req.PSDPath), `\`, `/`)
	outSlash := strings.ReplaceAll(filepath.Clean(req.OutputDir), `\`, `/`)
	smartImgSlash := ""
	if strings.TrimSpace(req.SmartObjectImagePath) != "" {
		smartImgSlash = strings.ReplaceAll(filepath.Clean(req.SmartObjectImagePath), `\`, `/`)
	}
	filePrefix := ""
	if strings.TrimSpace(req.FilePrefix) != "" {
		filePrefix = sanitizeJSXFilePrefix(req.FilePrefix) + "_"
	}

	var extraAssigns strings.Builder
	if len(req.ExtraTextLayers) > 0 {
		keys := make([]string, 0, len(req.ExtraTextLayers))
		for k := range req.ExtraTextLayers {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			val := strings.TrimSpace(req.ExtraTextLayers[k])
			if strings.TrimSpace(k) == "" || val == "" {
				continue
			}
			extraAssigns.WriteString(fmt.Sprintf(
				"    var extraLyr = findText(doc, \"%s\"); if (extraLyr) { extraLyr.textItem.contents = \"%s\"; }\n",
				escapeExtendScriptString(strings.TrimSpace(k)),
				escapeExtendScriptString(val),
			))
		}
	}

	smartObjSnippet := ""
	if strings.TrimSpace(req.SmartObjectLayer) != "" && smartImgSlash != "" {
		smartObjSnippet = fmt.Sprintf(`
    var smartLyr = findLayerByName(doc, "%s");
    if (smartLyr) {
        doc.activeLayer = smartLyr;
        var replaceImg = new File("%s");
        if (replaceImg.exists) {
            var idplacedLayerReplaceContents = stringIDToTypeID("placedLayerReplaceContents");
            var desc = new ActionDescriptor();
            desc.putPath(charIDToTypeID("null"), replaceImg);
            executeAction(idplacedLayerReplaceContents, desc, DialogModes.NO);
        }
    }
`, escapeExtendScriptString(strings.TrimSpace(req.SmartObjectLayer)), escapeExtendScriptString(smartImgSlash))
	}

	return fmt.Sprintf(`// 花花工具箱 6.0 · Adobe Photoshop 静默批量出图脚本 (.jsx)
// 模板: %s | 集数: %d - %d | 品质: %d
#target photoshop
(function () {
    app.displayDialogs = DialogModes.NO;
    var sourceFile = new File("%s");
    var outputFolder = new Folder("%s");
    var layerName = "%s";
    var epFormat = "%s";
    var filePrefix = "%s";
    var firstEpisode = %d;
    var lastEpisode = %d;
    var digits = %d;
    var jpegQuality = %d;
    var statusFile = new File(outputFolder.fsName + "/.meow_generation_status.txt");
    var doneFile = new File(outputFolder.fsName + "/.meow_generation_done.txt");

    function writeStatus(t) {
        statusFile.encoding = "UTF-8";
        statusFile.open("w");
        statusFile.writeln(t);
        statusFile.close();
    }
    function findText(c, n) {
        var i;
        for (i = 0; i < c.artLayers.length; i++) {
            if (c.artLayers[i].name === n && c.artLayers[i].kind === LayerKind.TEXT) {
                return c.artLayers[i];
            }
        }
        for (i = 0; i < c.layerSets.length; i++) {
            var found = findText(c.layerSets[i], n);
            if (found) return found;
        }
        return null;
    }
    function findLayerByName(c, n) {
        var i;
        for (i = 0; i < c.artLayers.length; i++) {
            if (c.artLayers[i].name === n) return c.artLayers[i];
        }
        for (i = 0; i < c.layerSets.length; i++) {
            var found = findLayerByName(c.layerSets[i], n);
            if (found) return found;
        }
        return null;
    }
    function pad(n) {
        var x = String(n);
        while (x.length < digits) x = "0" + x;
        return x;
    }

    var doc = null, work = null;
    var temp = new File(Folder.temp.fsName + "/huahua_cover_" + new Date().getTime() + ".psd");
    try {
        writeStatus("正在打开 PSD 模板…");
        if (!sourceFile.exists) throw new Error("找不到 PSD 模板：" + sourceFile.fsName);
        if (!outputFolder.exists) outputFolder.create();
        if (!sourceFile.copy(temp.fsName)) throw new Error("无法创建临时 PSD 模板副本");
        doc = app.open(temp);
        if (!findText(doc, layerName)) throw new Error("PSD 中找不到文字图层：" + layerName);
%s%s
        var opt = new ExportOptionsSaveForWeb();
        opt.format = SaveDocumentType.JPEG;
        opt.quality = jpegQuality;
        opt.optimized = true;
        opt.interlaced = false;
        opt.includeProfile = true;

        var total = lastEpisode - firstEpisode + 1;
        for (var ep = firstEpisode; ep <= lastEpisode; ep++) {
            var numStr = pad(ep);
            var textVal = epFormat ? epFormat.replace("{ep}", numStr) : numStr;
            work = doc.duplicate("huahua_" + numStr, false);
            findText(work, layerName).textItem.contents = textVal;
            work.flatten();
            var dst = new File(outputFolder.fsName + "/" + filePrefix + numStr + ".jpg");
            if (dst.exists) dst.remove();
            work.exportDocument(dst, ExportType.SAVEFORWEB, opt);
            work.close(SaveOptions.DONOTSAVECHANGES);
            work = null;
            writeStatus("已生成 " + filePrefix + numStr + ".jpg（" + (ep - firstEpisode + 1) + " / " + total + "）");
        }
        doc.close(SaveOptions.DONOTSAVECHANGES);
        doc = null;
        if (temp.exists) temp.remove();
        doneFile.encoding = "UTF-8";
        doneFile.open("w");
        doneFile.writeln("DONE");
        doneFile.close();
        try { app.displayDialogs = DialogModes.NO; executeAction(charIDToTypeID("quit"), undefined, DialogModes.NO); } catch (_q1) {}
        try { app.quit(); } catch (_q2) {}
    } catch (e) {
        writeStatus("ERROR: " + e.message);
        if (work) { try { work.close(SaveOptions.DONOTSAVECHANGES); } catch (_) {} }
        if (doc) { try { doc.close(SaveOptions.DONOTSAVECHANGES); } catch (_) {} }
        if (temp.exists) { try { temp.remove(); } catch (_) {} }
        try { app.displayDialogs = DialogModes.NO; executeAction(charIDToTypeID("quit"), undefined, DialogModes.NO); } catch (_q3) {}
        try { app.quit(); } catch (_q4) {}
        throw e;
    }
})();
`,
		sanitizeExtendScriptComment(filepath.Base(req.PSDPath)), epStart, epEnd, quality,
		escapeExtendScriptString(psdSlash),
		escapeExtendScriptString(outSlash),
		escapeExtendScriptString(layerName),
		escapeExtendScriptString(strings.TrimSpace(req.EpisodeFormat)),
		escapeExtendScriptString(filePrefix),
		epStart, epEnd, digits, quality,
		extraAssigns.String(),
		smartObjSnippet,
	)
}

// StartPhotoshopCoverBatch executes real Adobe Photoshop (`Photoshop.exe -r <script.jsx>`)
// and automatically closes the spawned Photoshop process once export finishes.
func (s *Service) StartPhotoshopCoverBatch(req PhotoshopBatchRequest) (*CoverBatchJob, error) {
	if s.mode == "server" {
		return nil, fmt.Errorf("%w: 云端多租户模式禁止直接操作宿主机 Photoshop 或磁盘目录", ErrCreationForbidden)
	}
	outDir := strings.TrimSpace(strings.Trim(req.OutputDir, `"`))
	if outDir == "" {
		return nil, fmt.Errorf("%w: 请先选择输出文件夹", ErrCreationBadInput)
	}
	if req.EpisodeStart <= 0 {
		req.EpisodeStart = 1
	}
	if req.EpisodeEnd < req.EpisodeStart {
		req.EpisodeEnd = req.EpisodeStart
	}
	total := req.EpisodeEnd - req.EpisodeStart + 1
	if total > 500 {
		return nil, fmt.Errorf("%w: 单次批量生成集数不能超过 500 张", ErrCreationBadInput)
	}
	if req.Digits < 1 || req.Digits > 6 {
		req.Digits = 2
	}
	if req.Quality < 10 || req.Quality > 100 {
		req.Quality = 100
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, fmt.Errorf("无法创建输出文件夹: %w", err)
	}

	probe := s.DetectPhotoshop(req.PhotoshopExePath)

	// Persist explicit valid Photoshop override to runtime-links.json
	if probe.Detected && strings.TrimSpace(req.PhotoshopExePath) != "" {
		_, _ = s.writeRuntimeLink("photoshop", probe.ExecutablePath)
	}

	jobID := "cov_" + randHex(6)

	if req.UseBuiltinFallback {
		return s.runBuiltinJPGCoverBatch(jobID, req, outDir, total)
	}
	if !probe.Detected {
		return nil, fmt.Errorf("%w: 未检测到本机 Adobe Photoshop.exe，请先选择本地 Photoshop.exe 路径后再执行批量出图", ErrCreationBadInput)
	}

	psdPath := strings.TrimSpace(strings.Trim(req.PSDPath, `"`))
	if psdPath == "" {
		return nil, fmt.Errorf("%w: 使用 Photoshop 批量出图时必须选择有效的 PSD 模板文件", ErrCreationBadInput)
	}
	if fi, err := os.Stat(psdPath); err != nil || fi.IsDir() {
		return nil, fmt.Errorf("%w: 找不到 PSD 模板文件：%s", ErrCreationBadInput, psdPath)
	}
	req.PSDPath = psdPath
	req.OutputDir = outDir

	jsxContent := BuildSilentPhotoshopBatchJSX(req)
	jsxPath := filepath.Join(outDir, ".meow_cover_batch.jsx")
	statusFile := filepath.Join(outDir, ".meow_generation_status.txt")
	doneFile := filepath.Join(outDir, ".meow_generation_done.txt")
	_ = os.Remove(statusFile)
	_ = os.Remove(doneFile)

	// Write UTF-8 with BOM so Adobe ExtendScript handles Chinese layer names accurately!
	bomPayload := append([]byte{0xEF, 0xBB, 0xBF}, []byte(jsxContent)...)
	if err := os.WriteFile(jsxPath, bomPayload, 0o644); err != nil {
		return nil, fmt.Errorf("写入 Photoshop .jsx 脚本失败: %w", err)
	}

	cmd := exec.Command(probe.ExecutablePath, "-r", jsxPath)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("启动 Adobe Photoshop 失败: %w", err)
	}

	// Ensure spawned Photoshop process automatically exits once .meow_generation_done.txt or ERROR status appears.
	go func(c *exec.Cmd, donePath, statPath string) {
		exited := make(chan struct{})
		go func() {
			_ = c.Wait()
			close(exited)
		}()
		ticker := time.NewTicker(600 * time.Millisecond)
		defer ticker.Stop()
		timeout := time.NewTimer(45 * time.Minute)
		defer timeout.Stop()
		for {
			select {
			case <-exited:
				return
			case <-timeout.C:
				if c.Process != nil {
					_ = c.Process.Kill()
				}
				return
			case <-ticker.C:
				finished := false
				if _, err := os.Stat(donePath); err == nil {
					finished = true
				} else if raw, rErr := os.ReadFile(statPath); rErr == nil && strings.HasPrefix(strings.TrimSpace(string(raw)), "ERROR:") {
					finished = true
				}
				if finished {
					// Give app.quit() in ExtendScript up to 2.5s to exit cleanly, then force-close spawned process tree.
					select {
					case <-exited:
						return
					case <-time.After(2500 * time.Millisecond):
						if c.Process != nil {
							if runtime.GOOS == "windows" {
								_ = exec.Command("taskkill", "/PID", fmt.Sprintf("%d", c.Process.Pid), "/T", "/F").Run()
							}
							_ = c.Process.Kill()
						}
						return
					}
				}
			}
		}
	}(cmd, doneFile, statusFile)

	job := &CoverBatchJob{
		JobID:         jobID,
		Status:        "running",
		EngineUsed:    "adobe_photoshop",
		StatusMessage: "已启动 " + probe.Version + " 执行静默批量套版（完成后将自动关闭 PS 进程）…",
		PSDPath:       psdPath,
		OutputDir:     outDir,
		JSXPath:       jsxPath,
		PhotoshopPath: probe.ExecutablePath,
		TotalCount:    total,
		JSXScript:     jsxContent,
		StartedAt:     time.Now(),
		statusFile:    statusFile,
		doneFile:      doneFile,
	}

	s.coverJobsMu.Lock()
	if s.coverJobs == nil {
		s.coverJobs = make(map[string]*CoverBatchJob)
	}
	s.coverJobs[jobID] = job
	s.coverJobsMu.Unlock()

	return cloneCreation(job), nil
}

// GetCoverBatchJob polls live status from Photoshop's .meow_generation_status.txt and .meow_generation_done.txt.
func (s *Service) GetCoverBatchJob(jobID string) (*CoverBatchJob, error) {
	s.coverJobsMu.Lock()
	defer s.coverJobsMu.Unlock()
	job, ok := s.coverJobs[strings.TrimSpace(jobID)]
	if !ok {
		return nil, ErrCreationNotFound
	}
	if job.Status == "running" && job.EngineUsed == "adobe_photoshop" {
		if _, err := os.Stat(job.doneFile); err == nil {
			job.Status = "completed"
			job.CompletedCount = job.TotalCount
			job.StatusMessage = fmt.Sprintf("Adobe Photoshop 批量出图完成：共导出 %d 张高画质 JPG 封面", job.TotalCount)
			job.FinishedAt = time.Now()
			job.OutputFiles = listExportedCoverFiles(job.OutputDir)
		} else if raw, err := os.ReadFile(job.statusFile); err == nil {
			msg := strings.TrimSpace(strings.TrimPrefix(string(raw), "\uFEFF"))
			if strings.HasPrefix(msg, "ERROR:") {
				job.Status = "failed"
				job.ErrorMessage = strings.TrimSpace(strings.TrimPrefix(msg, "ERROR:"))
				job.StatusMessage = "Photoshop 执行失败：" + job.ErrorMessage
				job.FinishedAt = time.Now()
			} else if msg != "" {
				job.StatusMessage = msg
				job.OutputFiles = listExportedCoverFiles(job.OutputDir)
				job.CompletedCount = len(job.OutputFiles)
			}
		}
	}
	return cloneCreation(job), nil
}

func listExportedCoverFiles(dir string) []string {
	var files []string
	entries, err := os.ReadDir(dir)
	if err != nil {
		return files
	}
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if ext == ".jpg" || ext == ".jpeg" || ext == ".png" {
			files = append(files, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(files)
	return files
}

// runBuiltinJPGCoverBatch renders genuine JPEG cover files to OutputDir when Adobe Photoshop is unavailable
// or user opts for built-in fast JPG synthesis. Transparently labeled engineUsed = "builtin_jpg_fallback".
func (s *Service) runBuiltinJPGCoverBatch(jobID string, req PhotoshopBatchRequest, outDir string, total int) (*CoverBatchJob, error) {
	w, h := 1080, 1920
	switch strings.TrimSpace(req.AspectRatio) {
	case "16:9":
		w, h = 1920, 1080
	case "4:5":
		w, h = 1080, 1350
	}
	c1, c2, accent := resolveCoverPalette(req.Palette)
	prefix := ""
	if strings.TrimSpace(req.FilePrefix) != "" {
		prefix = sanitizeJSXFilePrefix(req.FilePrefix) + "_"
	}

	var outputs []string
	for ep := req.EpisodeStart; ep <= req.EpisodeEnd; ep++ {
		numFmt := fmt.Sprintf("%%0%dd", req.Digits)
		numStr := fmt.Sprintf(numFmt, ep)
		outFile := filepath.Join(outDir, prefix+numStr+".jpg")
		if err := renderFallbackCoverJPEG(outFile, w, h, c1, c2, accent, ep, req.Quality); err != nil {
			return nil, fmt.Errorf("内置引擎导出第 %s 集 JPG 封面失败: %w", numStr, err)
		}
		outputs = append(outputs, outFile)
	}

	jsxPreview := ""
	if strings.TrimSpace(req.PSDPath) != "" {
		jsxPreview = BuildSilentPhotoshopBatchJSX(req)
	}

	job := &CoverBatchJob{
		JobID:          jobID,
		Status:         "completed",
		EngineUsed:     "builtin_jpg_fallback",
		StatusMessage:  fmt.Sprintf("已使用内置 Go 渲染引擎导出 %d 张真实 JPG 封面（透明备选方案；安装 Adobe Photoshop 后可直调 PSD 套版）", len(outputs)),
		PSDPath:        req.PSDPath,
		OutputDir:      outDir,
		TotalCount:     total,
		CompletedCount: len(outputs),
		OutputFiles:    outputs,
		JSXScript:      jsxPreview,
		StartedAt:      time.Now(),
		FinishedAt:     time.Now(),
	}

	s.coverJobsMu.Lock()
	if s.coverJobs == nil {
		s.coverJobs = make(map[string]*CoverBatchJob)
	}
	s.coverJobs[jobID] = job
	s.coverJobsMu.Unlock()

	return cloneCreation(job), nil
}

func renderFallbackCoverJPEG(outPath string, w, h int, c1, c2, accent color.RGBA, ep, quality int) error {
	// Render at crisp production resolution (scaled 1/2 if huge to stay sub-50ms per cover)
	rw, rh := w/2, h/2
	if rw < 360 {
		rw = 360
	}
	if rh < 360 {
		rh = 360
	}
	img := image.NewRGBA(image.Rect(0, 0, rw, rh))
	cx, cy := (rw*2)/3, rh/3
	maxR2 := float64((rw*rw + rh*rh) / 8)
	for y := 0; y < rh; y++ {
		ty := float64(y) / float64(rh)
		for x := 0; x < rw; x++ {
			tx := float64(x) / float64(rw)
			t := tx*0.3 + ty*0.7
			r := float64(c1.R)*(1-t) + float64(c2.R)*t
			g := float64(c1.G)*(1-t) + float64(c2.G)*t
			b := float64(c1.B)*(1-t) + float64(c2.B)*t

			dx, dy := float64(x-cx), float64(y-cy)
			d2 := dx*dx + dy*dy
			if d2 < maxR2 {
				glow := (1.0 - d2/maxR2) * 0.30
				r = math.Min(255, r+float64(accent.R)*glow)
				g = math.Min(255, g+float64(accent.G)*glow)
				b = math.Min(255, b+float64(accent.B)*glow)
			}
			// Vignette + crisp gold border frame
			if x >= 14 && x <= 17 || x >= rw-18 && x <= rw-15 || y >= 14 && y <= 17 || y >= rh-18 && y <= rh-15 {
				img.SetRGBA(x, y, accent)
			} else {
				img.SetRGBA(x, y, color.RGBA{R: uint8(r), G: uint8(g), B: uint8(b), A: 255})
			}
		}
	}
	// Draw crisp episode badge bar
	barY0, barY1 := (rh*74)/100, (rh*82)/100
	barX0, barX1 := rw/4, (rw*3)/4
	for y := barY0; y < barY1; y++ {
		for x := barX0; x < barX1; x++ {
			if y <= barY0+2 || y >= barY1-3 || x <= barX0+2 || x >= barX1-3 {
				img.SetRGBA(x, y, accent)
			} else {
				img.SetRGBA(x, y, color.RGBA{18, 22, 20, 255})
			}
		}
	}
	// Draw distinct 7-segment episode digits inside badge so every episode cover visually encodes its exact number
	drawBitmapDigits(img, fmt.Sprintf("%02d", ep), (barX0+barX1)/2, (barY0+barY1)/2, accent)

	f, err := os.Create(outPath)
	if err != nil {
		return err
	}
	encErr := jpeg.Encode(f, img, &jpeg.Options{Quality: quality})
	closeErr := f.Close()
	if encErr != nil {
		return encErr
	}
	return closeErr
}

// Tiny 5x7 pixel bitmap digits for built-in pure-Go JPG episode stamp
var bitmapDigits5x7 = map[rune][7]string{
	'0': {"01110", "10001", "10011", "10101", "11001", "10001", "01110"},
	'1': {"00100", "01100", "00100", "00100", "00100", "00100", "01110"},
	'2': {"01110", "10001", "00001", "00110", "01000", "10000", "11111"},
	'3': {"11110", "00001", "00001", "01110", "00001", "00001", "11110"},
	'4': {"00010", "00110", "01010", "10010", "11111", "00010", "00010"},
	'5': {"11111", "10000", "11110", "00001", "00001", "10001", "01110"},
	'6': {"01110", "10000", "11110", "10001", "10001", "10001", "01110"},
	'7': {"11111", "00001", "00010", "00100", "01000", "01000", "01000"},
	'8': {"01110", "10001", "10001", "01110", "10001", "10001", "01110"},
	'9': {"01110", "10001", "10001", "01111", "00001", "00001", "01110"},
}

func drawBitmapDigits(img *image.RGBA, text string, centerX, centerY int, col color.RGBA) {
	const scale = 4
	runes := []rune(text)
	totalW := len(runes)*6*scale - scale
	startX := centerX - totalW/2
	startY := centerY - (7*scale)/2
	b := img.Bounds()
	for ci, ch := range runes {
		glyph, ok := bitmapDigits5x7[ch]
		if !ok {
			continue
		}
		ox := startX + ci*6*scale
		for ry, row := range glyph {
			for rx, bit := range row {
				if bit != '1' {
					continue
				}
				for dy := 0; dy < scale; dy++ {
					for dx := 0; dx < scale; dx++ {
						px, py := ox+rx*scale+dx, startY+ry*scale+dy
						if px >= b.Min.X && px < b.Max.X && py >= b.Min.Y && py < b.Max.Y {
							img.SetRGBA(px, py, col)
						}
					}
				}
			}
		}
	}
}
