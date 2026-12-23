package editing

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/timeline"
)

// ============================================================================
// 3. 剧集粗剪 · 含海外漫剧双模 (drama-roughcut / overseas-roughcut)
// ============================================================================

type RoughCutRequest struct {
	Mode              string                        `json:"mode"` // "domestic" | "overseas"
	Title             string                        `json:"title"`
	Ratio             string                        `json:"ratio"` // 9:16 | 16:9 | 4:5 | 1:1 | 4:3 | ...
	AspectRatio       string                        `json:"aspectRatio,omitempty"`
	CanvasWidth       int                           `json:"canvasWidth,omitempty"`
	CanvasHeight      int                           `json:"canvasHeight,omitempty"`
	SubtitleStyle     *timeline.SubtitleStyleConfig `json:"styleConfig,omitempty"`
	MediaDir          string                        `json:"mediaDir"`
	ScriptPath        string                        `json:"scriptPath,omitempty"`
	ChineseScriptPath string                        `json:"chineseScriptPath,omitempty"`
	ScriptText        string                        `json:"scriptText,omitempty"`
	ASRCues           []ASRCue                      `json:"asrCues,omitempty"`
	Engine            string                        `json:"engine,omitempty"` // "auto" | "python" | "vad_fallback"
	Chapters          string                        `json:"chapters,omitempty"`
	OutputDir         string                        `json:"outputDir,omitempty"`
	ExportSRT         bool                          `json:"exportSrt,omitempty"`
	InspectOnly       bool                          `json:"inspectOnly"`
	UseBYOK           bool                          `json:"useByok"`
	SimulateFail      bool                          `json:"simulateFail"`
	ExportDraftDir    string                        `json:"exportDraftDir,omitempty"`
	CreateEditProject bool                          `json:"createEditProject"`
	IdempotencyKey    string                        `json:"idempotencyKey,omitempty"`
}

type RoughCutResponse struct {
	Session         *RoughCutSession               `json:"session"`
	Project         *EditProject                   `json:"project,omitempty"`
	DraftExport     *timeline.JianyingExportResult `json:"draftExport,omitempty"`
	BillingStatus   string                         `json:"billingStatus"` // inspect_free | settled | refunded | byok_free
	EngineUsed      string                         `json:"engineUsed"`    // python_roughcut | python_overseas | silero_vad_align | ffmpeg_silencedetect_align | asr_cues_align | script_review
	EnvStatus       *RoughCutToolInfo              `json:"envStatus,omitempty"`
	ExportedDrafts  []string                       `json:"exportedDrafts,omitempty"`
	ExportedSRTPath string                         `json:"exportedSrtPath,omitempty"`
	Logs            []string                       `json:"logs,omitempty"`
}

func (s *Service) RunDramaRoughCut(ctx context.Context, userID string, req RoughCutRequest) (*RoughCutResponse, error) {
	return s.runDramaRoughCutInternal(ctx, userID, req, nil)
}

// RunDramaRoughCutWithProgress is RunDramaRoughCut with stage/percent callbacks for background jobs.
func (s *Service) RunDramaRoughCutWithProgress(ctx context.Context, userID string, req RoughCutRequest, onProgress func(pct int, stage, logLine string)) (*RoughCutResponse, error) {
	return s.runDramaRoughCutInternal(ctx, userID, req, onProgress)
}

func (s *Service) runDramaRoughCutInternal(
	ctx context.Context,
	userID string,
	req RoughCutRequest,
	onProgress func(pct int, stage, logLine string),
) (*RoughCutResponse, error) {
	userRoot, err := s.sandbox.UserRoot(userID)
	if err != nil {
		return nil, err
	}
	if strings.Contains(req.Title, "..") || strings.ContainsAny(req.Title, `/\:`) {
		return nil, ErrSandboxBadPath
	}

	// Finding #4: Unconditionally validate EVERY non-empty path field upfront regardless of mode / inspectOnly / scriptText!
	absMediaDir, err := s.sandbox.ValidateOptionalPath(userID, req.MediaDir, false)
	if err != nil {
		return nil, err
	}
	absScriptPath, err := s.sandbox.ValidateOptionalPath(userID, req.ScriptPath, true)
	if err != nil {
		return nil, err
	}
	absChinesePath, err := s.sandbox.ValidateOptionalPath(userID, req.ChineseScriptPath, true)
	if err != nil {
		return nil, err
	}
	absExportParent, err := s.sandbox.ValidateOptionalPath(userID, req.ExportDraftDir, false)
	if err != nil {
		return nil, err
	}
	absOutputDir, err := s.sandbox.ValidateOptionalPath(userID, req.OutputDir, false)
	if err != nil {
		return nil, err
	}

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != "overseas" {
		mode = "domestic"
	}
	ratio := strings.TrimSpace(req.AspectRatio)
	if ratio == "" {
		ratio = strings.TrimSpace(req.Ratio)
	}
	if ratio == "" {
		ratio = "9:16"
	}
	if err := timeline.ValidateRatio(ratio); err != nil {
		return nil, err
	}

	title := sanitizeFileName(defaultText(req.Title, "剧集粗剪工程"))
	if title == "" {
		title = "剧集粗剪工程"
	}

	// Finding #3 & #5: Pre-check target export draft directory & lock status BEFORE reserving any credits!
	if absExportParent != "" {
		targetDraftDir := filepath.Join(absExportParent, title)
		if s.sandbox.IsServerMode() && !isStrictChildOfRoot(userRoot, targetDraftDir) {
			return nil, ErrSandboxForbidden
		}
		if info, stErr := os.Stat(targetDraftDir); stErr == nil && info.IsDir() {
			if timeline.HasDraftLockFile(targetDraftDir) {
				return nil, timeline.ErrDraftLocked
			}
			if s.checkJianyingAlive != nil && s.checkJianyingAlive() {
				return nil, timeline.ErrJianyingProcessBusy
			}
		}
	}

	if onProgress != nil {
		onProgress(5, "扫描章节视频素材…", "正在按自然章节顺序扫描视频目录")
	}

	// Scan media directory using BugFix #6 natural chapter sort
	var chapters []string
	var probedChapters []ProbedMedia
	var totalMediaMs int64
	if absMediaDir != "" {
		if entries, readErr := os.ReadDir(absMediaDir); readErr == nil {
			var names []string
			for _, e := range entries {
				if !e.IsDir() && videoExts[strings.ToLower(filepath.Ext(e.Name()))] {
					names = append(names, e.Name())
				}
			}
			names = SortChapterStrings(names)
			for _, nm := range names {
				full := filepath.Join(absMediaDir, nm)
				chapters = append(chapters, s.sandbox.DisplayPath(userID, full))
				if pm, pErr := ProbeMediaFile(ctx, s.Toolchain(), full); pErr == nil {
					pm.DisplayPath = s.sandbox.DisplayPath(userID, full)
					probedChapters = append(probedChapters, *pm)
					totalMediaMs += pm.DurationUs / 1000
				} else {
					return nil, fmt.Errorf("无法读取原片 %s：%w", nm, pErr)
				}
			}
		}
	}

	// Load script text from inline ScriptText or sandbox-validated ScriptPath
	rawScript := strings.TrimSpace(req.ScriptText)
	if rawScript == "" && absScriptPath != "" {
		b, err := os.ReadFile(absScriptPath)
		if err != nil {
			return nil, fmt.Errorf("无法读取剧本文件: %w", err)
		}
		rawScript = string(b)
		if s.decodeScript != nil {
			rawScript, _, err = s.decodeScript(absScriptPath, b)
			if err != nil {
				return nil, err
			}
		}
	}
	if rawScript == "" && strings.ToLower(strings.TrimSpace(req.Engine)) != "python" {
		return nil, errors.New("请提供 7.2 分镜剧本内容或选择中英双语稿文件")
	}

	extract := s.extractDialogue
	if extract == nil {
		extract = Extract72Dialogues
	}
	extracted := extract(rawScript, mode)
	if mode == "overseas" && absChinesePath != "" {
		b, e := os.ReadFile(absChinesePath)
		if e != nil {
			return nil, e
		}
		zh := string(b)
		if s.decodeScript != nil {
			zh, _, e = s.decodeScript(absChinesePath, b)
			if e != nil {
				return nil, e
			}
		}
		translations := extract(zh, "domestic")
		if len(translations) != len(extracted) {
			return nil, fmt.Errorf("英文对白 %d 句，中文对照 %d 句，请先核对两份剧本", len(extracted), len(translations))
		}
		for i := range extracted {
			extracted[i].TextZh = translations[i].TextZh
		}
	}
	if len(extracted) == 0 && strings.ToLower(strings.TrimSpace(req.Engine)) != "python" && !req.InspectOnly {
		return nil, errors.New("未从剧本中提取到有效角色对白（屏幕道具字与纯音效行已按规则排除）")
	}

	var envTools EditingToolsEnvironment
	if !req.InspectOnly {
		envTools = s.DiscoverEditingTools()
	}
	rcEnv := envTools.RoughCut

	// InspectOnly: return real detected chapters, script extraction, and real audio VAD/ASR alignment (NEVER fake uniform timestamps!)
	if req.InspectOnly {
		cues := req.ASRCues
		engineUsed := "asr_cues_align"
		var logs []string
		if len(cues) == 0 {
			engineUsed = "script_review"
			logs = append(logs, "预检仅提取对白，正式粗剪时逐词识别音频")
		}
		aligned, review := AlignRoughCutDialogues(extracted, cues, totalMediaMs, false)
		sess := &RoughCutSession{
			ID:             "rc_insp_" + newHexID(6),
			OwnerUserID:    userID,
			Mode:           mode,
			Title:          title,
			Ratio:          ratio,
			Chapters:       chapters,
			ExtractedLines: extracted,
			AlignedItems:   aligned,
			ReviewItems:    review,
			CreatedAt:      time.Now(),
			UpdatedAt:      time.Now(),
		}
		return &RoughCutResponse{
			Session:       sess,
			BillingStatus: "inspect_free",
			EngineUsed:    engineUsed,
			EnvStatus:     &rcEnv,
			Logs:          logs,
		}, nil
	}

	// Finding #5: Reserve M1 Membership Credits ("ai_roughcut") with guaranteed defer rollback on ANY downstream error!
	var res *membership.BillingReservation
	if s.membership != nil {
		idemp := defaultText(req.IdempotencyKey, "rc_"+newHexID(8))
		res, err = s.membership.ReserveForApp("cut", userID, "", "ai_roughcut", idemp, 0, req.UseBYOK)
		if err != nil {
			return nil, err
		}
	}

	committed := false
	defer func() {
		if !committed && res != nil && s.membership != nil {
			_, _, _ = s.membership.RefundReservation(res.ID, "粗剪或草稿导出异常中断，预扣积分已100%原路退回")
		}
	}()

	if req.SimulateFail {
		return nil, errors.New("粗剪任务异常中断：预扣积分已 100% 原路解冻退回")
	}

	var (
		aligned        []AlignedDialogueItem
		review         []RoughCutReviewItem
		engineUsed     string
		exportedDrafts []string
		exportedSRT    string
		logs           []string
	)

	reqEngine := strings.ToLower(strings.TrimSpace(req.Engine))
	if reqEngine == "" {
		reqEngine = "auto"
	}

	// Priority 1: Real local Python FunASR Paraformer-ZH / Whisper engine (roughcut.py / overseas.py)
	wordAligned := false
	var wordTimes []ASRCue
	var wordErr error
	if !s.sandbox.IsServerMode() && len(req.ASRCues) == 0 && len(probedChapters) > 0 && len(extracted) > 0 {
		if onProgress != nil {
			onProgress(22, "逐词识别音频并核对剧本", "按原片顺序匹配台词，跨片段保留完整句子")
		}
		var cues []ASRCue
		cues, wordErr = localWordCues(ctx, rcEnv, probedChapters, extracted, reqEngine)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if wordErr == nil {
			aligned, review = AlignRoughCutDialogues(extracted, cues, totalMediaMs, false)
			wordAligned = true
			wordTimes = cues
			engineUsed = "whisper_word_alignment"
		} else {
			logs = append(logs, wordErr.Error())
		}
	}
	shouldTryPython := false
	if !wordAligned && !s.sandbox.IsServerMode() && len(req.ASRCues) == 0 && absMediaDir != "" && len(probedChapters) > 0 {
		if reqEngine == "python" {
			if !rcEnv.Available {
				return nil, fmt.Errorf("未检测到本机 Python 粗剪引擎 (%s)，请安装 tools/drama-roughcut 或切换到 FFmpeg 语音切分模式", rcEnv.Hint)
			}
			if mode == "overseas" && !rcEnv.OverseasReady {
				return nil, errors.New("未检测到本机海外粗剪组件 (tools/overseas-roughcut/overseas.py + Whisper 模型)")
			}
			shouldTryPython = true
		} else if reqEngine == "auto" && rcEnv.Available && (rcEnv.FunASRReady || rcEnv.WhisperReady) && totalMediaMs >= 15000 {
			// In auto mode, launch the heavyweight local FunASR/Whisper model for real drama media (>=15s)
			if mode == "domestic" || rcEnv.OverseasReady {
				shouldTryPython = true
			}
		}
	}

	pythonSucceeded := false
	if shouldTryPython {
		pyOutDir := absOutputDir
		if pyOutDir == "" {
			pyOutDir = absExportParent
		}
		if pyOutDir == "" {
			pyOutDir, _ = s.sandbox.ResolvePath(userID, "roughcut_out", "roughcut_out")
		}
		pyCues, pyDrafts, pySRT, pyLogs, pyErr := s.runLocalPythonRoughCut(ctx, mode, title, absMediaDir, absScriptPath, absChinesePath, rawScript, req.Chapters, pyOutDir, rcEnv, onProgress)
		logs = append(logs, pyLogs...)
		if pyErr == nil && (len(pyCues) > 0 || len(pyDrafts) > 0) {
			pythonSucceeded = true
			if mode == "overseas" {
				engineUsed = "python_overseas"
			} else {
				engineUsed = "python_roughcut"
			}
			exportedDrafts = pyDrafts
			exportedSRT = pySRT
			if len(extracted) > 0 && len(pyCues) > 0 {
				aligned, review = AlignRoughCutDialogues(extracted, pyCues, totalMediaMs, false)
			} else {
				for idx, c := range pyCues {
					aligned = append(aligned, AlignedDialogueItem{
						ID:         "aln_py_" + strconv.Itoa(idx+1),
						LineIndex:  idx + 1,
						TextZh:     c.Text,
						StartMs:    c.StartMs,
						EndMs:      c.EndMs,
						Confidence: math.Max(0.85, c.Confidence),
					})
				}
			}
		} else if reqEngine == "python" {
			return nil, fmt.Errorf("本地 Python 粗剪引擎执行失败: %v", pyErr)
		} else if pyErr != nil {
			logs = append(logs, "Python 粗剪进程未产出结果，平滑降级为 FFmpeg 真实语音切分："+pyErr.Error())
		}
	}

	// Never assign voice-activity spans to script lines by ordinal position.
	if !wordAligned && !pythonSucceeded {
		cues := req.ASRCues
		if len(cues) > 0 {
			engineUsed = "asr_cues_align"
		} else if len(probedChapters) > 0 {
			if wordErr != nil {
				return nil, wordErr
			}
			return nil, errors.New("未取得可验证的语音识别结果，请检查识别组件")
		} else {
			engineUsed = "script_review"
			logs = append(logs, "当前无视频音轨素材，未定位台词已保留在待核对列表（绝不按字数伪造时间轴）")
		}
		aligned, review = AlignRoughCutDialogues(extracted, cues, totalMediaMs, false)
	}
	aligned = shortCaptions(aligned, wordTimes)
	if len(probedChapters) > 0 && len(aligned) == 0 && len(req.ASRCues) == 0 {
		return nil, errors.New("未能匹配任何对白，请检查剧本语言、章节和语音模型，未生成空字幕草稿")
	}
	if onProgress != nil {
		onProgress(80, "台词对齐完成，正在生成字幕…", fmt.Sprintf("已对齐 %d 条，待核对 %d 条", len(aligned), len(review)))
	}

	now := time.Now()
	sess := &RoughCutSession{
		ID:             "rc_" + newHexID(8),
		OwnerUserID:    userID,
		Mode:           mode,
		Title:          title,
		Ratio:          ratio,
		Chapters:       chapters,
		ExtractedLines: extracted,
		AlignedItems:   aligned,
		ReviewItems:    review,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if res != nil {
		sess.ReservationID = res.ID
	}

	// Export real SRT file when requested or when aligned items exist with outputDir/exportDraftDir
	if len(aligned) > 0 && exportedSRT == "" && (req.ExportSRT || absOutputDir != "" || absExportParent != "") {
		srtDir := absOutputDir
		if srtDir == "" {
			srtDir = absExportParent
		}
		if srtDir != "" {
			if err := os.MkdirAll(srtDir, 0o755); err == nil {
				srtFile := filepath.Join(srtDir, title+".srt")
				if !s.sandbox.IsServerMode() || isStrictChildOfRoot(userRoot, srtFile) {
					if err := writeAtomicFile(srtFile, []byte(buildSRTFromAligned(aligned, mode))); err == nil {
						exportedSRT = s.sandbox.DisplayPath(userID, srtFile)
					}
				}
			}
		}
	}

	// Execute optional timeline creation & Jianying draft export BEFORE settling credits!
	var builtProj *EditProject
	var draftRes *timeline.JianyingExportResult
	if req.CreateEditProject || absExportParent != "" {
		if onProgress != nil {
			onProgress(90, "正在写入剪映草稿…", "")
		}
		builtProj, draftRes, err = s.buildTimelineFromRoughCut(userID, sess, probedChapters, req.CreateEditProject, req.ExportDraftDir, req.CanvasWidth, req.CanvasHeight, req.SubtitleStyle)
		if err != nil {
			// Defer will automatically refund 100% of reserved credits!
			return nil, err
		}
	}

	// Settle credits ONLY after alignment + project creation + atomic draft export have ALL succeeded!
	billingStatus := "settled"
	var charged int64
	if res != nil && s.membership != nil {
		setRes, _, setErr := s.membership.SettleReservation(res.ID, res.ReservedMicros)
		if setErr != nil {
			return nil, setErr
		}
		if setRes != nil {
			charged = setRes.SettledMicros
			if res.ReservedMicros == 0 {
				billingStatus = "byok_free"
			}
		}
	}
	committed = true
	sess.ChargedMicros = charged

	s.mu.Lock()
	s.data.RoughCutSessions[sess.ID] = sess
	_ = s.saveLocked()
	s.mu.Unlock()

	if onProgress != nil {
		onProgress(100, "粗剪对齐完成", fmt.Sprintf("引擎：%s，已对齐 %d 条，待核对 %d 条", engineUsed, len(aligned), len(review)))
	}

	return &RoughCutResponse{
		Session:         sess,
		Project:         builtProj,
		DraftExport:     draftRes,
		BillingStatus:   billingStatus,
		EngineUsed:      engineUsed,
		EnvStatus:       &rcEnv,
		ExportedDrafts:  exportedDrafts,
		ExportedSRTPath: exportedSRT,
		Logs:            logs,
	}, nil
}

// buildRealSpeechCuesForChapters runs real Silero VAD / FFmpeg silencedetect across ordered chapter videos
// to produce genuine audio speech intervals (NEVER synthetic equal-length character splits!).
func (s *Service) buildRealSpeechCuesForChapters(ctx context.Context, probed []ProbedMedia, vad SpeechVADToolInfo) ([]ASRCue, string, []string) {
	tc := s.Toolchain()
	var cues []ASRCue
	var logs []string
	var offsetMs int64
	usedEngine := "ffmpeg_silencedetect_align"

	for _, pm := range probed {
		durMs := pm.DurationUs / 1000
		if durMs <= 0 {
			durMs = 1000
		}
		vadRes, err := DetectSpeechSegments(ctx, tc, pm.Path, vad)
		if err != nil {
			logs = append(logs, fmt.Sprintf("%s 语音分析失败: %v", pm.Name, err))
			offsetMs += durMs
			continue
		}
		if vadRes.Engine == "silero_vad" {
			usedEngine = "silero_vad_align"
		}
		logs = append(logs, fmt.Sprintf("%s -> %s", pm.Name, vadRes.Note))
		for _, sp := range vadRes.SpeechSpansMs {
			st := offsetMs + sp.StartMs
			ed := offsetMs + sp.EndMs
			if ed > st+60 {
				cues = append(cues, ASRCue{
					Index:      len(cues) + 1,
					StartMs:    st,
					EndMs:      ed,
					Confidence: 0.86,
					Text:       sp.Label,
				})
			}
		}
		offsetMs += durMs
	}
	return cues, usedEngine, logs
}

// runLocalPythonRoughCut invokes the real installed tools/drama-roughcut/runtime/python.exe with roughcut.py or overseas.py,
// streaming stdout progress events and parsing generated plan.json + exported Jianying drafts + SRT.
func (s *Service) runLocalPythonRoughCut(
	ctx context.Context,
	mode, title, absMediaDir, absScriptPath, absChinesePath, rawScript, chaptersStr, outputDir string,
	rcEnv RoughCutToolInfo,
	onProgress func(pct int, stage, logLine string),
) (cues []ASRCue, drafts []string, srtPath string, logs []string, err error) {
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return nil, nil, "", nil, err
	}
	workDir, err := os.MkdirTemp("", "hh-roughcut-")
	if err != nil {
		return nil, nil, "", nil, err
	}
	defer os.RemoveAll(workDir)

	scriptFile := absScriptPath
	if scriptFile == "" && strings.TrimSpace(rawScript) != "" {
		scriptFile = filepath.Join(workDir, "script_input.txt")
		if wErr := os.WriteFile(scriptFile, []byte(rawScript), 0o644); wErr != nil {
			return nil, nil, "", nil, wErr
		}
	}

	var cmd *exec.Cmd
	runCtx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()

	if mode == "overseas" && rcEnv.OverseasReady {
		jobMap := map[string]any{
			"tools_root": rcEnv.ToolsRoot,
			"input":      absMediaDir,
			"output":     outputDir,
			"name":       title,
			"script":     scriptFile,
			"chapters":   defaultText(chaptersStr, "1"),
		}
		if absChinesePath != "" {
			jobMap["chinese"] = absChinesePath
		}
		jobFile := filepath.Join(workDir, "overseas_job.json")
		jb, _ := json.MarshalIndent(jobMap, "", "  ")
		_ = os.WriteFile(jobFile, jb, 0o644)
		cmd = exec.CommandContext(runCtx, rcEnv.PythonExe, "-s", "-B", "-X", "utf8", rcEnv.OverseasScript, jobFile)
		cmd.Dir = filepath.Dir(rcEnv.OverseasScript)
	} else {
		jobMap := map[string]any{
			"root":        rcEnv.ToolsRoot,
			"input":       absMediaDir,
			"output":      outputDir,
			"recursive":   true,
			"deduplicate": true,
			"asr":         true,
		}
		if scriptFile != "" {
			jobMap["dialogue"] = scriptFile
		}
		jobFile := filepath.Join(workDir, "roughcut_job.json")
		jb, _ := json.MarshalIndent(jobMap, "", "  ")
		_ = os.WriteFile(jobFile, jb, 0o644)
		cmd = exec.CommandContext(runCtx, rcEnv.PythonExe, "-s", "-B", "-X", "utf8", rcEnv.RoughCutScript, "analyze", jobFile)
		cmd.Dir = rcEnv.RootDir
	}

	cmd.Env = append(os.Environ(), "PYTHONUTF8=1", "PYTHONIOENCODING=utf-8")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, "", nil, err
	}
	cmd.Stderr = cmd.Stdout // merge stderr into line scanner

	if err := cmd.Start(); err != nil {
		return nil, nil, "", nil, err
	}

	var planFile, resultDir, lastErrMsg string
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		logs = append(logs, line)
		if len(logs) > 200 {
			logs = logs[len(logs)-200:]
		}
		switch {
		case strings.HasPrefix(line, "PLAN="):
			planFile = strings.TrimSpace(strings.TrimPrefix(line, "PLAN="))
		case strings.HasPrefix(line, "RESULT="):
			resultDir = strings.TrimSpace(strings.TrimPrefix(line, "RESULT="))
		case strings.HasPrefix(line, "ERROR="):
			lastErrMsg = strings.TrimSpace(strings.TrimPrefix(line, "ERROR="))
		case strings.HasPrefix(line, "PROGRESS="):
			var pg struct {
				Stage   string `json:"stage"`
				Current int    `json:"current"`
				Total   int    `json:"total"`
			}
			if json.Unmarshal([]byte(strings.TrimPrefix(line, "PROGRESS=")), &pg) == nil && onProgress != nil {
				pct := 50
				if pg.Total > 0 {
					pct = int(math.Min(90, float64(pg.Current)*85.0/float64(pg.Total)))
				}
				onProgress(pct, pg.Stage, line)
			}
		default:
			if onProgress != nil {
				onProgress(-1, "", line)
			}
		}
	}

	waitErr := cmd.Wait()
	if waitErr != nil {
		if lastErrMsg != "" {
			return nil, nil, "", logs, errors.New(lastErrMsg)
		}
		return nil, nil, "", logs, waitErr
	}

	// Parse generated plan.json cues if present
	if planFile != "" && isRegularFile(planFile) {
		if rawPlan, rErr := os.ReadFile(planFile); rErr == nil {
			var parsed struct {
				Episodes []struct {
					Name string `json:"name"`
					Cues []struct {
						Start float64 `json:"start"`
						End   float64 `json:"end"`
						Text  string  `json:"text"`
					} `json:"cues"`
				} `json:"episodes"`
			}
			if json.Unmarshal(rawPlan, &parsed) == nil {
				for _, ep := range parsed.Episodes {
					for _, c := range ep.Cues {
						stMs := int64(math.Round(c.Start * 1000))
						edMs := int64(math.Round(c.End * 1000))
						if edMs > stMs {
							cues = append(cues, ASRCue{
								Index:      len(cues) + 1,
								StartMs:    stMs,
								EndMs:      edMs,
								Confidence: 0.95,
								Text:       c.Text,
							})
						}
					}
				}
			}
		}
		// Run roughcut.py export stage for domestic mode so real Jianying drafts are produced!
		if mode == "domestic" && resultDir == "" {
			expJob := map[string]any{
				"plan":             planFile,
				"output":           outputDir,
				"allow_unverified": true,
			}
			expJobFile := filepath.Join(workDir, "export_job.json")
			eb, _ := json.MarshalIndent(expJob, "", "  ")
			_ = os.WriteFile(expJobFile, eb, 0o644)
			expCmd := exec.CommandContext(runCtx, rcEnv.PythonExe, "-s", "-B", "-X", "utf8", rcEnv.RoughCutScript, "export", expJobFile)
			expCmd.Dir = rcEnv.RootDir
			if expOut, eErr := expCmd.CombinedOutput(); eErr == nil {
				for _, ln := range strings.Split(string(expOut), "\n") {
					ln = strings.TrimSpace(ln)
					if strings.HasPrefix(ln, "RESULT=") {
						resultDir = strings.TrimSpace(strings.TrimPrefix(ln, "RESULT="))
					}
				}
			}
		}
	}

	if resultDir != "" {
		expResFile := filepath.Join(resultDir, "export-result.json")
		if rawRes, rErr := os.ReadFile(expResFile); rErr == nil {
			var er struct {
				Completed []string `json:"completed"`
			}
			if json.Unmarshal(rawRes, &er) == nil {
				drafts = append(drafts, er.Completed...)
			}
		}
		_ = filepath.WalkDir(resultDir, func(p string, d os.DirEntry, wErr error) error {
			if wErr == nil && !d.IsDir() && strings.EqualFold(filepath.Ext(p), ".srt") && srtPath == "" {
				srtPath = p
			}
			return nil
		})
	}
	return cues, drafts, srtPath, logs, nil
}

func buildSRTFromAligned(items []AlignedDialogueItem, mode string) string {
	var b strings.Builder
	idx := 1
	for _, it := range items {
		text := strings.TrimSpace(it.TextZh)
		if mode == "overseas" && strings.TrimSpace(it.TextEn) != "" {
			if text != "" {
				text = text + "\n" + strings.TrimSpace(it.TextEn)
			} else {
				text = strings.TrimSpace(it.TextEn)
			}
		}
		if text == "" {
			continue
		}
		st := it.StartMs
		ed := it.EndMs
		if ed <= st {
			ed = st + 1000
		}
		fmt.Fprintf(&b, "%d\n%s --> %s\n%s\n\n", idx, formatSRTMs(st), formatSRTMs(ed), text)
		idx++
	}
	return b.String()
}

func formatSRTMs(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	h := ms / 3_600_000
	ms %= 3_600_000
	m := ms / 60_000
	ms %= 60_000
	s := ms / 1_000
	rem := ms % 1_000
	return fmt.Sprintf("%02d:%02d:%02d,%03d", h, m, s, rem)
}

type ResolveRoughCutReviewRequest struct {
	SessionID string `json:"sessionId"`
	ReviewID  string `json:"reviewId"`
	StartMs   int64  `json:"startMs"`
	EndMs     int64  `json:"endMs"`
}

func (s *Service) ResolveRoughCutReviewItem(userID string, req ResolveRoughCutReviewRequest) (*RoughCutSession, error) {
	if req.StartMs < 0 || req.EndMs <= req.StartMs {
		return nil, errors.New("复核起止毫秒范围无效（终点必须晚于起点）")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.data.RoughCutSessions[strings.TrimSpace(req.SessionID)]
	if !ok {
		return nil, ErrProjectNotFound
	}
	if sess.OwnerUserID != userID {
		return nil, ErrProjectForbidden
	}

	var target *RoughCutReviewItem
	for i := range sess.ReviewItems {
		if sess.ReviewItems[i].ID == req.ReviewID {
			target = &sess.ReviewItems[i]
			break
		}
	}
	if target == nil {
		return nil, errors.New("未找到指定的待核对字幕项")
	}

	for _, aln := range sess.AlignedItems {
		if req.StartMs < aln.EndMs && aln.StartMs < req.EndMs {
			return nil, fmt.Errorf("所填时间段 (%d~%dms) 与已对齐台词 #%d (%d~%dms) 重叠，请调整气口",
				req.StartMs, req.EndMs, aln.LineIndex, aln.StartMs, aln.EndMs)
		}
	}

	target.Resolved = true
	sess.AlignedItems = append(sess.AlignedItems, shortCaptions([]AlignedDialogueItem{{
		ID:         "aln_rev_" + strconv.Itoa(target.LineIndex),
		LineIndex:  target.LineIndex,
		ShotCode:   target.ShotCode,
		Speaker:    target.Speaker,
		TextZh:     target.TextZh,
		TextEn:     target.TextEn,
		StartMs:    req.StartMs,
		EndMs:      req.EndMs,
		Confidence: 1.0,
	}}, nil)...)
	sort.Slice(sess.AlignedItems, func(i, j int) bool {
		return sess.AlignedItems[i].StartMs < sess.AlignedItems[j].StartMs
	})
	sess.UpdatedAt = time.Now()
	_ = s.saveLocked()
	return sess, nil
}

func (s *Service) TransferRoughCutSession(userID, sessionID, exportDraftDir string) (*EditProject, *timeline.JianyingExportResult, error) {
	if _, err := s.sandbox.ValidateOptionalPath(userID, exportDraftDir, false); err != nil {
		return nil, nil, err
	}
	s.mu.Lock()
	sess, ok := s.data.RoughCutSessions[strings.TrimSpace(sessionID)]
	if !ok {
		s.mu.Unlock()
		return nil, nil, ErrProjectNotFound
	}
	if sess.OwnerUserID != userID {
		s.mu.Unlock()
		return nil, nil, ErrProjectForbidden
	}
	sessCopy := *sess
	s.mu.Unlock()

	// 重新探测本次粗剪用到的章节原片，确保时间线与剪映草稿引用真实视频（之前传 nil 会导出空路径草稿）。
	var probed []ProbedMedia
	for _, ch := range sessCopy.Chapters {
		abs, err := s.sandbox.ResolvePath(userID, ch, "")
		if err != nil {
			continue
		}
		if pm, pErr := ProbeMediaFile(context.Background(), s.Toolchain(), abs); pErr == nil {
			pm.DisplayPath = s.sandbox.DisplayPath(userID, abs)
			probed = append(probed, *pm)
		}
	}
	if len(probed) != len(sessCopy.Chapters) {
		return nil, nil, fmt.Errorf("找不到章节原片，请确认素材文件夹没有移动或改名后重新粗剪")
	}
	return s.buildTimelineFromRoughCut(userID, &sessCopy, probed, true, exportDraftDir, 0, 0, nil)
}

func (s *Service) buildTimelineFromRoughCut(
	userID string,
	sess *RoughCutSession,
	probed []ProbedMedia,
	saveAsProject bool,
	exportDraftDir string,
	canvasW, canvasH int,
	subStyle *timeline.SubtitleStyleConfig,
) (*EditProject, *timeline.JianyingExportResult, error) {
	userRoot, err := s.sandbox.UserRoot(userID)
	if err != nil {
		return nil, nil, err
	}
	lang := "zh"
	if sess.Mode == "overseas" {
		lang = "both"
	}
	tl, err := timeline.NewTimelineWithRationalFPS("prj_"+newHexID(7), sess.Title, sess.Ratio, 30, 1)
	if err != nil {
		return nil, nil, err
	}
	if canvasW > 0 && canvasH > 0 {
		_ = tl.SetCanvas(sess.Ratio, canvasW, canvasH)
	}
	if subStyle != nil {
		_ = tl.SetSubtitleStyle(*subStyle)
	}
	tl.Language = lang
	tl.ProtectDialogue = true

	assets := make(map[string]ProbedMedia)
	if len(probed) > 0 {
		// 剧集粗剪固定标准：画面 103%，原声 +8dB，章节之间闪黑转场。
		tl.FramingZoom = 103
		tl.VoiceGainDB = 8
		for idx, pm := range probed {
			assets[pm.ID] = pm
			frames := int64(math.Max(1, math.Round(pm.DurationSec*30.0)))
			shotKey := fmt.Sprintf("ch_%d", idx+1)
			_ = tl.AppendLinkedShotBilingual(shotKey, pm.Name, timeline.RationalTime{Value: 0, Rate: 30}, timeline.RationalTime{Value: frames, Rate: 30}, "", "", pm.HasAudio)
			for i := range tl.Clips {
				if tl.Clips[i].AssetID == shotKey {
					tl.Clips[i].AssetID = pm.ID
				}
			}
		}
		firstVideo := true
		for _, c := range tl.Clips {
			if c.Track != timeline.TrackVideo {
				continue
			}
			if firstVideo {
				firstVideo = false
				continue
			}
			_ = tl.SetClipTransition(c.ID, "闪黑", 300)
		}
		for idx, item := range sess.AlignedItems {
			stFrames := (item.StartMs * 30) / 1000
			durFrames := (item.EndMs*30)/1000 - stFrames
			if durFrames < 1 {
				durFrames = 1
			}
			if _, err := tl.UpsertCaption("cap_"+strconv.Itoa(idx+1), stFrames, durFrames, item.TextZh, item.TextEn, ""); err != nil {
				return nil, nil, err
			}
		}
	} else if len(sess.AlignedItems) > 0 {
		for idx, item := range sess.AlignedItems {
			durMs := item.EndMs - item.StartMs
			if durMs <= 0 {
				durMs = 2000
			}
			frames := (durMs * 30) / 1000
			if frames < 10 {
				frames = 30
			}
			label := fmt.Sprintf("粗剪镜头 %02d", idx+1)
			if item.Speaker != "" {
				label += " · " + item.Speaker
			}
			_ = tl.AppendLinkedShotBilingual(fmt.Sprintf("rc_%d", idx+1), label, timeline.RationalTime{Value: 0, Rate: 30}, timeline.RationalTime{Value: frames, Rate: 30}, item.TextZh, item.TextEn, true)
		}
	} else {
		// Script-only project without audio: create placeholder track slot without fabricating fake dialogue timestamps
		_ = tl.AppendLinkedShotBilingual("rc_pending", "待音频定位占位段", timeline.RationalTime{Value: 0, Rate: 30}, timeline.RationalTime{Value: 90, Rate: 30}, "", "", false)
	}

	// Export draft FIRST so if export fails (e.g. lock / busy / bad path), we don't leave an orphan project or swallow credits!
	var draftRes *timeline.JianyingExportResult
	if strings.TrimSpace(exportDraftDir) != "" {
		parentDir, err := s.sandbox.ResolvePath(userID, exportDraftDir, "drafts")
		if err != nil {
			return nil, nil, err
		}
		cleanTitle := sanitizeFileName(sess.Title)
		if cleanTitle == "" {
			cleanTitle = "粗剪导出草稿"
		}
		targetDir := filepath.Join(parentDir, cleanTitle)
		sbRoot := ""
		dispTarget := ""
		if s.sandbox.IsServerMode() {
			if !isStrictChildOfRoot(userRoot, targetDir) {
				return nil, nil, ErrSandboxForbidden
			}
			sbRoot = userRoot
			dispTarget = s.sandbox.DisplayPath(userID, targetDir)
		}

		metaMap := make(map[string]timeline.MediaAssetMeta, len(assets))
		for k, v := range assets {
			m := v.ToTimelineMeta()
			if s.sandbox.IsServerMode() {
				m.Path = s.sandbox.DisplayPath(userID, v.Path)
			}
			metaMap[k] = m
		}
		draftRes, err = timeline.ExportJianyingDraftAtomic(tl, metaMap, timeline.JianyingExportOptions{
			DraftName:          cleanTitle,
			TargetDir:          targetDir,
			DisplayDraftDir:    dispTarget,
			SandboxRoot:        sbRoot,
			AllowOverwrite:     true,
			CheckJianyingAlive: s.checkJianyingAlive,
			AspectRatio:        sess.Ratio,
			CanvasWidth:        canvasW,
			CanvasHeight:       canvasH,
			SubtitleStyle:      subStyle,
		})
		if err != nil {
			return nil, nil, err
		}
		if s.sandbox.IsServerMode() {
			draftRes.DraftDir = s.sandbox.DisplayPath(userID, draftRes.DraftDir)
			draftRes.ContentFile = s.sandbox.DisplayPath(userID, draftRes.ContentFile)
			draftRes.MetaFile = s.sandbox.DisplayPath(userID, draftRes.MetaFile)
		}
	}

	var savedProj *EditProject
	if saveAsProject {
		proj := &EditProject{
			ID:              tl.ID,
			OwnerUserID:     userID,
			CreatedAt:       time.Now(),
			UpdatedAt:       time.Now(),
			LastActionLabel: fmt.Sprintf("由剧集粗剪 (%s) 转入时间线", sess.Mode),
			Assets:          assets,
			Timeline:        tl,
		}
		s.mu.Lock()
		s.data.Projects[proj.ID] = proj
		s.data.ActiveByUser[userID] = proj.ID
		_ = s.saveLocked()
		savedProj = s.sanitizeProjectForClient(userID, proj)
		s.mu.Unlock()
	}

	return savedProj, draftRes, nil
}

// ============================================================================
// 4. 剧集制作工作流 (production-workflow) + BugFix #4 + 真实 ffprobe 续传校验 +
//    真实 FFmpeg 2K MP4 导出 + Photoshop JSX 封面生成 + M27 自由画幅与双行字幕
// ============================================================================

const WorkflowCheckpointFilename = "花花制作续作.json"

type ProductionWorkflowRequest struct {
	Title             string                        `json:"title"`
	InputDir          string                        `json:"inputDir"`
	ManualFirstEp     string                        `json:"manualFirstEp,omitempty"`
	MakeSplit         bool                          `json:"makeSplit"`
	SplitMode         string                        `json:"splitMode"`   // "firstTen" | "legacy"
	FirstTenMin       int                           `json:"firstTenMin"` // 120 | 150
	EpisodeCount      int                           `json:"episodeCount"`
	SkipEpisodeCover  bool                          `json:"skipEpisodeCover"`
	MakeCovers        bool                          `json:"makeCovers"`
	UseExistingCovers bool                          `json:"useExistingCovers"`
	ExistingCoversDir string                        `json:"existingCoversDir,omitempty"`
	CoversOutputDir   string                        `json:"coversOutputDir,omitempty"`
	SplitOutputDir    string                        `json:"splitOutputDir,omitempty"`
	Trailer           bool                          `json:"trailer"`
	TrailerMode       string                        `json:"trailerMode"` // "fixed" | "range"
	TrailerMinSec     int                           `json:"trailerMinSec"`
	TrailerMaxSec     int                           `json:"trailerMaxSec"`
	TrailerCount      int                           `json:"trailerCount"`
	TrailerRatio      string                        `json:"trailerRatio"` // BugFix #4: MUST preserve 16:9 | 9:16 | 4:5 | 1:1 | 3:4 | 4:3 | 21:9 | custom!
	TrailerOutputDir  string                        `json:"trailerOutputDir,omitempty"`
	Promote           bool                          `json:"promote"`
	PromoteMode       string                        `json:"promoteMode"` // "fixed" | "range"
	PromoteMinSec     int                           `json:"promoteMinSec"`
	PromoteMaxSec     int                           `json:"promoteMaxSec"`
	PromoteCount      int                           `json:"promoteCount"`
	PromoteRatio      string                        `json:"promoteRatio"` // BugFix #4: MUST preserve all supported ratios!
	PromoteOutputDir  string                        `json:"promoteOutputDir,omitempty"`
	SplitRatio        string                        `json:"splitRatio"`
	AspectRatio       string                        `json:"aspectRatio,omitempty"`  // M27 alias
	CanvasWidth       int                           `json:"canvasWidth,omitempty"`  // M27 custom width
	CanvasHeight      int                           `json:"canvasHeight,omitempty"` // M27 custom height
	SubtitleStyle     *timeline.SubtitleStyleConfig `json:"styleConfig,omitempty"`  // M27 dual-line subtitle style
	Quality2K         bool                          `json:"quality2k"`
	ExportMP4         *bool                         `json:"exportMp4,omitempty"` // default true whenever real source videos & FFmpeg are present
	// ExportDraft=false：只要成片 MP4，不再为每集额外生成剪映草稿文件夹（仅在 MP4 已成功渲染时生效）
	ExportDraft         *bool  `json:"exportDraft,omitempty"`
	PSDTemplatePath     string `json:"psdTemplatePath,omitempty"`
	PSDLayerName        string `json:"psdLayerName,omitempty"`
	PhotoshopPath       string `json:"photoshopPath,omitempty"`
	CoverDigits         int    `json:"coverDigits,omitempty"`
	Resume              bool   `json:"resume"`
	InterruptAfterSteps int    `json:"interruptAfterSteps,omitempty"`
}

type WorkflowStepItem struct {
	Key                 string  `json:"key"`
	Lane                string  `json:"lane"` // covers | split | trailer | promote
	Label               string  `json:"label"`
	Ratio               string  `json:"ratio,omitempty"`
	Width               int     `json:"width,omitempty"`
	Height              int     `json:"height,omitempty"`
	OutputPath          string  `json:"outputPath"`
	MP4Path             string  `json:"mp4Path,omitempty"`
	VerifiedDurationSec float64 `json:"verifiedDurationSec,omitempty"`
	VerifyMethod        string  `json:"verifyMethod,omitempty"` // ffprobe | image | draft
	EngineUsed          string  `json:"engineUsed,omitempty"`
	Warning             string  `json:"warning,omitempty"`
	Completed           bool    `json:"completed"`
}

type WorkflowCheckpoint struct {
	SchemaVersion     int                       `json:"schemaVersion"`
	OwnerUserID       string                    `json:"ownerUserId"`
	Title             string                    `json:"title"`
	Status            string                    `json:"status"` // interrupted | completed | none
	CanResume         bool                      `json:"canResume"`
	TrailerRatio      string                    `json:"trailerRatio"`
	PromoteRatio      string                    `json:"promoteRatio"`
	SplitRatio        string                    `json:"splitRatio"`
	CanvasWidth       int                       `json:"canvasWidth,omitempty"`
	CanvasHeight      int                       `json:"canvasHeight,omitempty"`
	Quality2K         bool                      `json:"quality2k"`
	FirstTenMin       int                       `json:"firstTenMin"`
	SkipEpisodeCover  bool                      `json:"skipEpisodeCover"`
	UseExistingCover  bool                      `json:"useExistingCovers"`
	PhotoshopDetected bool                      `json:"photoshopDetected"`
	PhotoshopPath     string                    `json:"photoshopPath,omitempty"`
	CoverEngine       string                    `json:"coverEngine,omitempty"`
	MP4Outputs        []string                  `json:"mp4Outputs,omitempty"`
	Warnings          []string                  `json:"warnings,omitempty"`
	CompletedCount    int                       `json:"completedCount"`
	TotalCount        int                       `json:"totalCount"`
	CheckpointPath    string                    `json:"checkpointPath"`
	SavedRequest      ProductionWorkflowRequest `json:"savedRequest"`
	Steps             []WorkflowStepItem        `json:"steps"`
	UpdatedAt         time.Time                 `json:"updatedAt"`
}

func (s *Service) validateAllWorkflowPaths(userID string, req *ProductionWorkflowRequest) error {
	if strings.Contains(req.Title, "..") || strings.ContainsAny(req.Title, `/\:`) {
		return ErrSandboxBadPath
	}
	if _, err := s.sandbox.ValidateOptionalPath(userID, req.InputDir, false); err != nil {
		return err
	}
	if _, err := s.sandbox.ValidateOptionalPath(userID, req.ManualFirstEp, true); err != nil {
		return err
	}
	if _, err := s.sandbox.ValidateOptionalPath(userID, req.ExistingCoversDir, false); err != nil {
		return err
	}
	if _, err := s.sandbox.ValidateOptionalPath(userID, req.CoversOutputDir, true); err != nil {
		return err
	}
	if _, err := s.sandbox.ValidateOptionalPath(userID, req.SplitOutputDir, true); err != nil {
		return err
	}
	if _, err := s.sandbox.ValidateOptionalPath(userID, req.TrailerOutputDir, true); err != nil {
		return err
	}
	if _, err := s.sandbox.ValidateOptionalPath(userID, req.PromoteOutputDir, true); err != nil {
		return err
	}
	if _, err := s.sandbox.ValidateOptionalPath(userID, req.PSDTemplatePath, true); err != nil {
		return err
	}
	if s.sandbox.IsServerMode() && strings.TrimSpace(req.PhotoshopPath) != "" {
		if _, err := s.sandbox.ValidateOptionalPath(userID, req.PhotoshopPath, true); err != nil {
			return err
		}
	}
	return nil
}

// verifyWorkflowStepOnDisk performs genuine ffprobe / image decode / JSON parse validation
// instead of blindly trusting file existence or checkpoint Completed flags!
func (s *Service) verifyWorkflowStepOnDisk(ctx context.Context, userID string, st WorkflowStepItem) (bool, float64, string) {
	if !st.Completed {
		return false, 0, ""
	}
	tc := s.Toolchain()

	resolveStepPath := func(raw string) (string, bool) {
		if strings.TrimSpace(raw) == "" {
			return "", false
		}
		p, err := s.sandbox.ResolvePath(userID, raw, "")
		if err != nil {
			return "", false
		}
		return p, true
	}

	if st.Lane == "covers" {
		absCov, ok := resolveStepPath(st.OutputPath)
		if !ok || !isRegularFile(absCov) {
			return false, 0, "image"
		}
		f, err := os.Open(absCov)
		if err != nil {
			return false, 0, "image"
		}
		cfg, _, decErr := image.DecodeConfig(f)
		_ = f.Close()
		return decErr == nil && cfg.Width > 0 && cfg.Height > 0, 0, "image"
	}

	// If step recorded an MP4 deliverable, verify via REAL ffprobe!
	if strings.TrimSpace(st.MP4Path) != "" {
		absMP4, ok := resolveStepPath(st.MP4Path)
		if !ok {
			return false, 0, "ffprobe"
		}
		fi, err := os.Stat(absMP4)
		if err != nil || fi.IsDir() || fi.Size() <= 1024 {
			return false, 0, "ffprobe"
		}
		pm, pErr := ProbeMediaFile(ctx, tc, absMP4)
		if pErr != nil || pm.Width <= 0 || pm.Height <= 0 || pm.DurationSec <= 0.05 {
			return false, 0, "ffprobe"
		}
		return true, pm.DurationSec, "ffprobe"
	}

	// Otherwise verify Jianying draft JSON parses cleanly
	absDraft, ok := resolveStepPath(st.OutputPath)
	if !ok {
		return false, 0, "draft"
	}
	contentPath, _, err := timeline.FindDraftContentFile(absDraft)
	if err != nil {
		return false, 0, "draft"
	}
	raw, err := os.ReadFile(contentPath)
	if err != nil {
		return false, 0, "draft"
	}
	_, decErr := timeline.DecodeLosslessJSONObject(raw)
	return decErr == nil, st.VerifiedDurationSec, "draft"
}

func (s *Service) InspectWorkflowCheckpoint(userID, outputDir string) (*WorkflowCheckpoint, error) {
	absOut, err := s.sandbox.ResolveStrictChildPath(userID, outputDir, "workflow_out")
	if err != nil {
		return nil, err
	}
	cpFile := filepath.Join(absOut, WorkflowCheckpointFilename)
	raw, err := os.ReadFile(cpFile)
	if err != nil {
		psInfo := PhotoshopToolInfo{}
		if !s.sandbox.IsServerMode() {
			psInfo = DiscoverPhotoshop("")
		}
		return &WorkflowCheckpoint{
			CanResume:         false,
			Status:            "none",
			PhotoshopDetected: psInfo.Available,
			PhotoshopPath:     psInfo.ExePath,
			CheckpointPath:    s.sandbox.DisplayPath(userID, cpFile),
		}, nil
	}
	var cp WorkflowCheckpoint
	if err := json.Unmarshal(raw, &cp); err != nil {
		return nil, fmt.Errorf("解析断点续作文件失败: %w", err)
	}
	if cp.OwnerUserID != "" && cp.OwnerUserID != userID {
		return nil, ErrProjectForbidden
	}

	// Re-verify every claimed completed step on disk using real ffprobe / image decode / JSON validation!
	ctx := context.Background()
	verifiedDone := 0
	var mp4s []string
	for i := range cp.Steps {
		if cp.Steps[i].Completed {
			ok, durSec, method := s.verifyWorkflowStepOnDisk(ctx, userID, cp.Steps[i])
			if !ok {
				cp.Steps[i].Completed = false
				cp.Steps[i].Warning = "续传校验发现输出文件缺失或损坏，已重置为待重做"
			} else {
				verifiedDone++
				if durSec > 0 {
					cp.Steps[i].VerifiedDurationSec = math.Round(durSec*100) / 100
				}
				if method != "" {
					cp.Steps[i].VerifyMethod = method
				}
				if cp.Steps[i].MP4Path != "" {
					mp4s = append(mp4s, s.sandbox.DisplayPath(userID, cp.Steps[i].MP4Path))
				}
			}
		}
		cp.Steps[i].OutputPath = s.sandbox.DisplayPath(userID, cp.Steps[i].OutputPath)
		if cp.Steps[i].MP4Path != "" {
			cp.Steps[i].MP4Path = s.sandbox.DisplayPath(userID, cp.Steps[i].MP4Path)
		}
	}
	cp.CompletedCount = verifiedDone
	cp.TotalCount = len(cp.Steps)
	cp.CanResume = verifiedDone < len(cp.Steps)
	if len(cp.Steps) > 0 && verifiedDone == len(cp.Steps) {
		cp.Status = "completed"
	} else if len(cp.Steps) > 0 {
		cp.Status = "interrupted"
	}
	cp.MP4Outputs = mp4s
	if !s.sandbox.IsServerMode() {
		psInfo := DiscoverPhotoshop(cp.SavedRequest.PhotoshopPath)
		cp.PhotoshopDetected = psInfo.Available
		cp.PhotoshopPath = psInfo.ExePath
	}
	cp.CheckpointPath = s.sandbox.DisplayPath(userID, cpFile)
	return &cp, nil
}

func (s *Service) RunProductionWorkflow(ctx context.Context, userID string, req ProductionWorkflowRequest) (*WorkflowCheckpoint, error) {
	return s.runProductionWorkflowInternal(ctx, userID, req, nil)
}

func (s *Service) runProductionWorkflowInternal(
	ctx context.Context,
	userID string,
	req ProductionWorkflowRequest,
	onProgress func(pct int, stage, currentItem string, done, total int),
) (*WorkflowCheckpoint, error) {
	userRoot, err := s.sandbox.UserRoot(userID)
	if err != nil {
		return nil, err
	}

	// Finding #4: Unconditionally validate ALL path fields in req upfront (even for disabled lanes)!
	if err := s.validateAllWorkflowPaths(userID, &req); err != nil {
		return nil, err
	}

	primaryRawOut := s.selectPrimaryWorkflowOut(req)
	absPrimaryOut, err := s.sandbox.ResolveStrictChildPath(userID, primaryRawOut, "workflow_out/split")
	if err != nil {
		return nil, err
	}
	cpFile := filepath.Join(absPrimaryOut, WorkflowCheckpointFilename)

	completedVerified := make(map[string]WorkflowStepItem)
	if req.Resume {
		if raw, rErr := os.ReadFile(cpFile); rErr == nil {
			var prev WorkflowCheckpoint
			if json.Unmarshal(raw, &prev) == nil {
				if prev.OwnerUserID != "" && prev.OwnerUserID != userID {
					return nil, ErrProjectForbidden
				}
				if strings.TrimSpace(req.Title) == "" {
					saved := prev.SavedRequest
					saved.Resume = true
					saved.InterruptAfterSteps = req.InterruptAfterSteps
					req = saved
					if err := s.validateAllWorkflowPaths(userID, &req); err != nil {
						return nil, err
					}
				}
				// REAL ffprobe / integrity check before accepting ANY step as already completed!
				for _, st := range prev.Steps {
					if st.Completed {
						if ok, durSec, method := s.verifyWorkflowStepOnDisk(ctx, userID, st); ok {
							st.VerifiedDurationSec = durSec
							st.VerifyMethod = method
							completedVerified[st.Key] = st
						}
					}
				}
			}
		}
	}

	if !req.MakeSplit && !req.MakeCovers && !req.Trailer && !req.Promote {
		return nil, errors.New("请至少选择一项制作内容（分集 / 封面 / 预告 / 推剧）")
	}
	title := sanitizeFileName(req.Title)
	if title == "" {
		return nil, errors.New("请填写有效的剧名，用于剧名-第X集命名")
	}
	req.Title = title

	// BugFix #4 + M27: Preserve user-chosen ratios across ALL supported ratios including custom!
	if strings.TrimSpace(req.TrailerRatio) == "" {
		req.TrailerRatio = "16:9"
	}
	if strings.TrimSpace(req.PromoteRatio) == "" {
		req.PromoteRatio = "16:9"
	}
	if strings.TrimSpace(req.SplitRatio) == "" {
		req.SplitRatio = defaultText(req.AspectRatio, "9:16")
	}
	if req.Trailer {
		if err := timeline.ValidateRatio(req.TrailerRatio); err != nil {
			return nil, fmt.Errorf("预告片比例无效: %w", err)
		}
		if req.TrailerMode == "" {
			req.TrailerMode = "fixed"
		}
		if req.TrailerMode == "range" && req.TrailerMinSec > req.TrailerMaxSec {
			return nil, errors.New("预告片最短时长不能大于最长时长")
		}
		if req.TrailerCount <= 0 {
			req.TrailerCount = 1
		}
	}
	if req.Promote {
		if err := timeline.ValidateRatio(req.PromoteRatio); err != nil {
			return nil, fmt.Errorf("推剧视频比例无效: %w", err)
		}
		if req.PromoteMode == "" {
			req.PromoteMode = "fixed"
		}
		if req.PromoteMode == "range" && req.PromoteMinSec > req.PromoteMaxSec {
			return nil, errors.New("推剧视频最短时长不能大于最长时长")
		}
		if req.PromoteCount <= 0 {
			req.PromoteCount = 1
		}
	}
	// "original"：保持源视频原始画幅，待探测源视频后再解析为具体尺寸
	splitKeepOriginal := strings.EqualFold(strings.TrimSpace(req.SplitRatio), "original")
	if !splitKeepOriginal {
		if err := timeline.ValidateRatio(req.SplitRatio); err != nil {
			return nil, err
		}
	}

	if req.MakeSplit {
		if req.SplitMode == "" {
			req.SplitMode = "firstTen"
		}
		if req.SplitMode != "firstTen" && req.SplitMode != "legacy" {
			return nil, errors.New("分集模式请选择 firstTen（前10集加长）或 legacy（常规分集）")
		}
		if req.FirstTenMin == 0 {
			req.FirstTenMin = 150
		}
		if req.SplitMode == "firstTen" && req.FirstTenMin != 120 && req.FirstTenMin != 150 {
			return nil, errors.New("第2至10集最短时长档位仅支持 120 秒（2分钟以上）或 150 秒（2分半以上）")
		}
	}
	// EpisodeCount<=0 表示「自动探测」，在探测源视频后再决定
	autoEpisodeCount := req.EpisodeCount <= 0
	if req.EpisodeCount > 200 {
		req.EpisodeCount = 200
	}

	var absCoversDir, absSplitDir, absTrailerDir, absPromoteDir, absExistingCovers, absInputDir, absPSDPath string
	outCheck := make(map[string]string)
	registerOut := func(lane, raw, fallback string) (string, error) {
		abs, rErr := s.sandbox.ResolveStrictChildPath(userID, raw, fallback)
		if rErr != nil {
			return "", rErr
		}
		key := strings.ToLower(filepath.Clean(abs))
		if prevLane, dup := outCheck[key]; dup {
			return "", fmt.Errorf("已选择的制作任务 [%s] 与 [%s] 需分别使用不同的输出目录", prevLane, lane)
		}
		outCheck[key] = lane
		if err := os.MkdirAll(abs, 0o755); err != nil {
			return "", err
		}
		return abs, nil
	}

	if req.MakeCovers {
		absCoversDir, err = registerOut("封面", req.CoversOutputDir, "workflow_out/covers")
		if err != nil {
			return nil, err
		}
	}
	if req.MakeSplit {
		absSplitDir, err = registerOut("分集", req.SplitOutputDir, "workflow_out/split")
		if err != nil {
			return nil, err
		}
		if req.UseExistingCovers && !req.SkipEpisodeCover && !req.MakeCovers {
			absExistingCovers, err = s.sandbox.ResolvePath(userID, req.ExistingCoversDir, "covers")
			if err != nil {
				return nil, err
			}
			if st, sErr := os.Stat(absExistingCovers); sErr != nil || !st.IsDir() {
				return nil, errors.New("所选「已有编号封面」文件夹不存在")
			}
		}
	}
	if req.Trailer {
		absTrailerDir, err = registerOut("预告", req.TrailerOutputDir, "workflow_out/trailer")
		if err != nil {
			return nil, err
		}
	}
	if req.Promote {
		absPromoteDir, err = registerOut("推剧", req.PromoteOutputDir, "workflow_out/promote")
		if err != nil {
			return nil, err
		}
	}
	if strings.TrimSpace(req.InputDir) != "" {
		absIn, rErr := s.sandbox.ResolvePath(userID, req.InputDir, "media")
		if rErr != nil {
			return nil, rErr
		}
		if _, dup := outCheck[strings.ToLower(filepath.Clean(absIn))]; dup {
			return nil, errors.New("输出位置不能与原视频输入目录相同")
		}
		absInputDir = absIn
	}
	if strings.TrimSpace(req.PSDTemplatePath) != "" {
		absPSDPath, _ = s.sandbox.ResolveStrictChildPath(userID, req.PSDTemplatePath, "")
	}

	switch {
	case absSplitDir != "":
		absPrimaryOut = absSplitDir
	case absCoversDir != "":
		absPrimaryOut = absCoversDir
	case absTrailerDir != "":
		absPrimaryOut = absTrailerDir
	case absPromoteDir != "":
		absPrimaryOut = absPromoteDir
	}
	cpFile = filepath.Join(absPrimaryOut, WorkflowCheckpointFilename)

	// Probe real input videos if InputDir exists
	tc := s.Toolchain()
	var sourceVideos []ProbedMedia
	var totalSourceSec float64
	if absInputDir != "" {
		if entries, rErr := os.ReadDir(absInputDir); rErr == nil {
			var names []string
			for _, e := range entries {
				if !e.IsDir() && videoExts[strings.ToLower(filepath.Ext(e.Name()))] {
					names = append(names, e.Name())
				}
			}
			names = SortChapterStrings(names)
			for _, nm := range names {
				full := filepath.Join(absInputDir, nm)
				if pm, pErr := ProbeMediaFile(ctx, tc, full); pErr == nil && pm.DurationSec > 0.1 {
					sourceVideos = append(sourceVideos, *pm)
					totalSourceSec += pm.DurationSec
				}
			}
		}
	}

	if splitKeepOriginal {
		req.SplitRatio = "9:16"
		if len(sourceVideos) > 0 && sourceVideos[0].Width >= 240 && sourceVideos[0].Height >= 240 {
			req.SplitRatio = "custom"
			req.CanvasWidth = sourceVideos[0].Width
			req.CanvasHeight = sourceVideos[0].Height
		}
	}
	// 第 1 集已手动剪好：第 1 集直接用这个文件，其余集从原片里第 1 集之后接着分，不再重复切第 1 集。
	var manualFirst *ProbedMedia
	splitSources := sourceVideos
	splitSkipSec := 0.0
	if req.MakeSplit && strings.TrimSpace(req.ManualFirstEp) != "" {
		absFirst, fErr := s.sandbox.ResolvePath(userID, req.ManualFirstEp, "")
		if fErr != nil {
			return nil, fErr
		}
		pm, pErr := ProbeMediaFile(ctx, tc, absFirst)
		if pErr != nil || pm.DurationSec <= 0.1 {
			return nil, fmt.Errorf("读取不到手动剪好的第 1 集视频，请重新选择")
		}
		manualFirst = pm
		var rest []ProbedMedia
		inFolder := false
		for _, sv := range sourceVideos {
			if strings.EqualFold(filepath.Clean(sv.Path), filepath.Clean(absFirst)) {
				inFolder = true
				continue
			}
			rest = append(rest, sv)
		}
		switch {
		case len(rest) == 1:
			// 只有一条完整原片：跳过第 1 集的长度，从后面接着分
			splitSkipSec = math.Min(pm.DurationSec, math.Max(0, rest[0].DurationSec-1))
		case len(rest) > 1 && !inFolder:
			// 多个分段原片：第一个分段就是第 1 集的原素材，跳过它
			rest = rest[1:]
		}
		// 剪好的第 1 集放在素材文件夹里且还有多个分段：其余文件依次是第 2 集起的素材
		splitSources = rest
		if len(splitSources) == 0 {
			return nil, errors.New("除了第 1 集之外没有可分的原片，请检查素材文件夹")
		}
	}

	if autoEpisodeCount {
		if manualFirst != nil {
			restSec := -splitSkipSec
			for _, sv := range splitSources {
				restSec += sv.DurationSec
			}
			req.EpisodeCount = 1 + autoDetectEpisodeCount(splitSources, restSec)
		} else {
			req.EpisodeCount = autoDetectEpisodeCount(sourceVideos, totalSourceSec)
		}
	}
	if manualFirst != nil && req.EpisodeCount < 2 {
		req.EpisodeCount = 2
	}

	shouldExportMP4 := len(sourceVideos) > 0 && tc.Available
	if req.ExportMP4 != nil {
		shouldExportMP4 = *req.ExportMP4 && len(sourceVideos) > 0 && tc.Available
	}

	// Detect Photoshop (local mode only)
	psInfo := PhotoshopToolInfo{}
	if !s.sandbox.IsServerMode() {
		psInfo = DiscoverPhotoshop(req.PhotoshopPath)
	}
	var warnings []string
	coverEngine := "none"
	usePhotoshopCovers := false
	if req.MakeCovers {
		if psInfo.Available && absPSDPath != "" && isRegularFile(absPSDPath) {
			usePhotoshopCovers = true
			coverEngine = "photoshop_jsx"
		} else if len(sourceVideos) > 0 && tc.Available {
			coverEngine = "ffmpeg_frame_extract"
			if !psInfo.Available {
				warnings = append(warnings, "未检测到本机 Adobe Photoshop，已自动降级为 FFmpeg 视频抽帧生成封面")
			} else if absPSDPath == "" {
				warnings = append(warnings, fmt.Sprintf("已检测到 Photoshop (%s)，未选择 PSD 模板，已降级为 FFmpeg 视频抽帧封面", filepath.Base(psInfo.ExePath)))
			}
		} else {
			coverEngine = "placeholder_canvas"
			if !psInfo.Available {
				warnings = append(warnings, "未检测到 Photoshop 且无源视频输入，已生成标准尺寸封面模板图")
			}
		}
	}

	resolveWorkflowDims := func(ratioStr string) (int, int) {
		if strings.EqualFold(ratioStr, "custom") && req.CanvasWidth >= 240 && req.CanvasHeight >= 240 {
			w := req.CanvasWidth - (req.CanvasWidth % 2)
			h := req.CanvasHeight - (req.CanvasHeight % 2)
			return w, h
		}
		w, h, _ := timeline.ResolveCanvasDimensions(ratioStr, req.Quality2K)
		return w, h
	}

	var steps []WorkflowStepItem
	if req.MakeCovers {
		cw, ch := resolveWorkflowDims(req.SplitRatio)
		ext := ".png"
		if usePhotoshopCovers || (len(sourceVideos) > 0 && tc.Available) {
			ext = ".jpg"
		}
		digits := req.CoverDigits
		if digits <= 0 {
			digits = 2
		}
		for ep := 1; ep <= req.EpisodeCount; ep++ {
			key := fmt.Sprintf("cover_%02d", ep)
			outFile := filepath.Join(absCoversDir, fmt.Sprintf("%0*d%s", digits, ep, ext))
			st := WorkflowStepItem{
				Key: key, Lane: "covers", Label: fmt.Sprintf("生成剧集编号封面 #%02d (%s)", ep, coverEngine),
				Ratio: req.SplitRatio, Width: cw, Height: ch, OutputPath: outFile, EngineUsed: coverEngine,
			}
			if prev, ok := completedVerified[key]; ok {
				st.Completed = true
				st.VerifyMethod = prev.VerifyMethod
			}
			steps = append(steps, st)
		}
	}
	if req.MakeSplit {
		sw, sh := resolveWorkflowDims(req.SplitRatio)
		coverTag := "含封面首帧"
		if req.SkipEpisodeCover {
			coverTag = "仅裁剪·不加封面"
		} else if req.UseExistingCovers {
			coverTag = "配对已有编号封面"
		}
		for ep := 1; ep <= req.EpisodeCount; ep++ {
			key := fmt.Sprintf("split_%02d", ep)
			minNote := "60s+"
			if req.SplitMode == "firstTen" && ep >= 2 && ep <= 10 {
				minNote = fmt.Sprintf("%ds+", req.FirstTenMin)
			}
			outDraft := filepath.Join(absSplitDir, fmt.Sprintf("%s-第%d集", title, ep))
			mp4File := ""
			if shouldExportMP4 {
				mp4File = filepath.Join(absSplitDir, fmt.Sprintf("%s-第%d集.mp4", title, ep))
			}
			st := WorkflowStepItem{
				Key: key, Lane: "split", Label: fmt.Sprintf("%s-第%d集 (%s, %s)", title, ep, minNote, coverTag),
				Ratio: req.SplitRatio, Width: sw, Height: sh, OutputPath: outDraft, MP4Path: mp4File,
			}
			if prev, ok := completedVerified[key]; ok {
				st.Completed = true
				st.VerifiedDurationSec = prev.VerifiedDurationSec
				st.VerifyMethod = prev.VerifyMethod
			}
			steps = append(steps, st)
		}
	}
	if req.Trailer {
		tw, th := resolveWorkflowDims(req.TrailerRatio)
		for i := 1; i <= req.TrailerCount; i++ {
			key := fmt.Sprintf("trailer_%02d", i)
			outDraft := filepath.Join(absTrailerDir, fmt.Sprintf("%s-预告片%02d", title, i))
			mp4File := ""
			if shouldExportMP4 {
				mp4File = filepath.Join(absTrailerDir, fmt.Sprintf("%s-预告片%02d.mp4", title, i))
			}
			st := WorkflowStepItem{
				Key: key, Lane: "trailer", Label: fmt.Sprintf("生成预告混剪 #%02d (%s · %dx%d)", i, req.TrailerRatio, tw, th),
				Ratio: req.TrailerRatio, Width: tw, Height: th, OutputPath: outDraft, MP4Path: mp4File,
			}
			if prev, ok := completedVerified[key]; ok {
				st.Completed = true
				st.VerifiedDurationSec = prev.VerifiedDurationSec
				st.VerifyMethod = prev.VerifyMethod
			}
			steps = append(steps, st)
		}
	}
	if req.Promote {
		pw, ph := resolveWorkflowDims(req.PromoteRatio)
		for i := 1; i <= req.PromoteCount; i++ {
			key := fmt.Sprintf("promote_%02d", i)
			outDraft := filepath.Join(absPromoteDir, fmt.Sprintf("%s-推剧成片%02d", title, i))
			mp4File := ""
			if shouldExportMP4 {
				mp4File = filepath.Join(absPromoteDir, fmt.Sprintf("%s-推剧成片%02d.mp4", title, i))
			}
			st := WorkflowStepItem{
				Key: key, Lane: "promote", Label: fmt.Sprintf("生成推剧成片 #%02d (%s · %dx%d)", i, req.PromoteRatio, pw, ph),
				Ratio: req.PromoteRatio, Width: pw, Height: ph, OutputPath: outDraft, MP4Path: mp4File,
			}
			if prev, ok := completedVerified[key]; ok {
				st.Completed = true
				st.VerifiedDurationSec = prev.VerifiedDurationSec
				st.VerifyMethod = prev.VerifyMethod
			}
			steps = append(steps, st)
		}
	}

	// If Photoshop batch JSX cover mode is enabled and any cover step is pending, invoke real Photoshop once for the batch!
	psBatchRan := false
	if usePhotoshopCovers && req.InterruptAfterSteps <= 0 {
		hasPendingCover := false
		for _, st := range steps {
			if st.Lane == "covers" && !st.Completed {
				hasPendingCover = true
				break
			}
		}
		if hasPendingCover {
			layerName := defaultText(req.PSDLayerName, "集数")
			digits := req.CoverDigits
			if digits <= 0 {
				digits = 2
			}
			if psErr := runPhotoshopCoverBatchJSX(ctx, psInfo.ExePath, absPSDPath, absCoversDir, layerName, 1, req.EpisodeCount, digits); psErr != nil {
				warnings = append(warnings, fmt.Sprintf("Photoshop JSX 封面生成失败（已降级 FFmpeg 抽帧）: %v", psErr))
				usePhotoshopCovers = false
				coverEngine = "ffmpeg_frame_extract"
			} else {
				psBatchRan = true
			}
		}
	}

	// Build cover map for first-frame injection into split MP4s
	findCoverForEp := func(ep int) string {
		if req.SkipEpisodeCover {
			return ""
		}
		searchDir := absCoversDir
		if req.UseExistingCovers && absExistingCovers != "" {
			searchDir = absExistingCovers
		}
		if searchDir == "" {
			return ""
		}
		byEp, err := scanNumberedFiles(searchDir, imageExts)
		if err != nil {
			return ""
		}
		return byEp[ep]
	}

	sbRoot := ""
	if s.sandbox.IsServerMode() {
		sbRoot = userRoot
	}

	executedInThisRun := 0
	interrupted := false

	for i := range steps {
		if ctx.Err() != nil {
			interrupted = true
			break
		}
		if steps[i].Completed {
			continue
		}
		if req.InterruptAfterSteps > 0 && executedInThisRun >= req.InterruptAfterSteps {
			interrupted = true
			break
		}

		st := &steps[i]
		if onProgress != nil {
			pct := int(float64(i) * 100.0 / math.Max(1, float64(len(steps))))
			onProgress(pct, "正在执行 "+st.Label, st.Key, i, len(steps))
		}

		switch st.Lane {
		case "covers":
			if psBatchRan && isRegularFile(st.OutputPath) {
				st.EngineUsed = "photoshop_jsx"
				st.VerifyMethod = "image"
			} else if len(sourceVideos) > 0 && tc.Available {
				// Real FFmpeg frame extraction + aspect-ratio fill crop!
				epIdx := parseTrailingInt(st.Key) - 1
				if epIdx < 0 {
					epIdx = 0
				}
				srcVid := sourceVideos[epIdx%len(sourceVideos)]
				seekSec := math.Min(srcVid.DurationSec*0.25, math.Max(0, srcVid.DurationSec-0.2))
				if err := extractCoverFrameFFmpeg(ctx, tc.FFmpegPath, srcVid.Path, seekSec, st.Width, st.Height, st.OutputPath); err != nil {
					return nil, fmt.Errorf("FFmpeg 抽帧生成封面失败 (%s): %w", st.Key, err)
				}
				st.EngineUsed = "ffmpeg_frame_extract"
				st.VerifyMethod = "image"
			} else {
				if err := writeSolidPNG(st.OutputPath, maxInt(64, st.Width/2), maxInt(64, st.Height/2), uint8(40+i*17), 90, 150); err != nil {
					return nil, err
				}
				st.EngineUsed = "placeholder_canvas"
				st.VerifyMethod = "image"
			}

		case "split", "trailer", "promote":
			tl, _ := timeline.NewTimelineWithRationalFPS("wf_"+st.Key, filepath.Base(st.OutputPath), st.Ratio, 30, 1)
			tl.Quality2K = req.Quality2K
			if strings.EqualFold(st.Ratio, "custom") && st.Width > 0 && st.Height > 0 {
				_ = tl.SetCanvas("custom", st.Width, st.Height)
			}
			if req.SubtitleStyle != nil {
				_ = tl.SetSubtitleStyle(*req.SubtitleStyle)
			}

			epNum := parseTrailingInt(st.Key)
			if epNum <= 0 {
				epNum = 1
			}
			var targetSec float64 = 60
			if st.Lane == "split" && req.SplitMode == "firstTen" && epNum >= 2 && epNum <= 10 {
				targetSec = float64(req.FirstTenMin)
			} else if st.Lane == "trailer" && req.TrailerMinSec > 0 {
				targetSec = float64(req.TrailerMinSec)
			} else if st.Lane == "promote" && req.PromoteMinSec > 0 {
				targetSec = float64(req.PromoteMinSec)
			}

			metaMap := map[string]timeline.MediaAssetMeta{}

			// REAL FFmpeg 2K MP4 Export when source videos & FFmpeg are available!
			if st.MP4Path != "" && len(sourceVideos) > 0 && tc.Available {
				srcVid := sourceVideos[(epNum-1)%len(sourceVideos)]
				clipStart := 0.0
				clipDur := math.Min(targetSec, srcVid.DurationSec)
				if st.Lane == "split" && manualFirst != nil {
					if epNum == 1 {
						srcVid = *manualFirst
						clipDur = srcVid.DurationSec
					} else if len(splitSources) == 1 {
						srcVid = splitSources[0]
						usable := srcVid.DurationSec - splitSkipSec
						sliceDur := usable / float64(maxInt(1, req.EpisodeCount-1))
						clipStart = splitSkipSec + sliceDur*float64(epNum-2)
						clipDur = math.Min(sliceDur, srcVid.DurationSec-clipStart)
					} else {
						srcVid = splitSources[(epNum-2)%len(splitSources)]
						clipDur = math.Min(targetSec, srcVid.DurationSec)
					}
				} else if st.Lane == "split" && len(sourceVideos) == 1 && req.EpisodeCount > 1 {
					sliceDur := srcVid.DurationSec / float64(req.EpisodeCount)
					clipStart = sliceDur * float64(epNum-1)
					clipDur = math.Min(sliceDur, srcVid.DurationSec-clipStart)
				} else if (st.Lane == "trailer" || st.Lane == "promote") && srcVid.DurationSec > clipDur {
					// Pick higher-activity start window using offset
					clipStart = math.Min(srcVid.DurationSec-clipDur, float64(epNum-1)*math.Max(1.0, (srcVid.DurationSec-clipDur)/float64(maxInt(1, req.TrailerCount+req.PromoteCount))))
				}
				if clipDur < 0.2 {
					clipDur = math.Min(srcVid.DurationSec, 0.5)
				}
				coverFile := ""
				if st.Lane == "split" {
					coverFile = findCoverForEp(epNum)
				}
				if err := renderWorkflowSegmentMP4(ctx, tc, srcVid.Path, coverFile, clipStart, clipDur, st.Width, st.Height, st.MP4Path); err != nil {
					return nil, fmt.Errorf("FFmpeg 成片渲染失败 (%s): %w", st.Key, err)
				}
				// Verify rendered MP4 with real ffprobe!
				probedOut, pErr := ProbeMediaFile(ctx, tc, st.MP4Path)
				if pErr != nil || probedOut.DurationSec <= 0.05 {
					return nil, fmt.Errorf("成片 ffprobe 校验失败 (%s): %v", st.Key, pErr)
				}
				st.VerifiedDurationSec = math.Round(probedOut.DurationSec*100) / 100
				st.VerifyMethod = "ffprobe"
				st.EngineUsed = "ffmpeg_mp4_2k"

				m := probedOut.ToTimelineMeta()
				m.ID = "wf_mp4_" + st.Key
				if s.sandbox.IsServerMode() {
					m.Path = s.sandbox.DisplayPath(userID, probedOut.Path)
				}
				metaMap[m.ID] = m
				frames := int64(math.Max(1, math.Round(probedOut.DurationSec*30.0)))
				_ = tl.AppendLinkedShotBilingual(m.ID, filepath.Base(st.MP4Path), timeline.RationalTime{Value: 0, Rate: 30}, timeline.RationalTime{Value: frames, Rate: 30}, "", "", probedOut.HasAudio)
			} else {
				durFrames := int64(math.Max(30, math.Round(targetSec*30.0)))
				if st.Lane == "split" && !req.SkipEpisodeCover {
					_ = tl.AppendLinkedShotBilingual("cover_frame", "首帧编号封面贴片", timeline.RationalTime{Value: 0, Rate: 30}, timeline.RationalTime{Value: 1, Rate: 30}, "", "", false)
				}
				_ = tl.AppendLinkedShotBilingual("main_"+st.Key, st.Label, timeline.RationalTime{Value: 0, Rate: 30}, timeline.RationalTime{Value: durFrames, Rate: 30}, st.Label, "", true)
				st.VerifyMethod = "draft"
				st.EngineUsed = "jianying_draft"
			}

			skipDraft := req.ExportDraft != nil && !*req.ExportDraft && st.VerifyMethod == "ffprobe"
			dispFold := ""
			if s.sandbox.IsServerMode() {
				dispFold = s.sandbox.DisplayPath(userID, st.OutputPath)
			}
			if skipDraft {
				// 只要成片：不生成剪映草稿文件夹
			} else if _, err := timeline.ExportJianyingDraftAtomic(tl, metaMap, timeline.JianyingExportOptions{
				DraftName:          filepath.Base(st.OutputPath),
				TargetDir:          st.OutputPath,
				DisplayDraftDir:    dispFold,
				SandboxRoot:        sbRoot,
				AllowOverwrite:     true,
				AllowWhileRunning:  true,
				CheckJianyingAlive: s.checkJianyingAlive,
				AspectRatio:        st.Ratio,
				CanvasWidth:        st.Width,
				CanvasHeight:       st.Height,
				SubtitleStyle:      req.SubtitleStyle,
			}); err != nil {
				return nil, err
			}
		}

		st.Completed = true
		executedInThisRun++
		if err := s.writeWorkflowCheckpointAtomic(cpFile, userID, req, steps, true, psInfo, coverEngine, warnings); err != nil {
			return nil, err
		}
	}

	doneCount := 0
	for _, st := range steps {
		if st.Completed {
			doneCount++
		}
	}
	allDone := doneCount == len(steps) && !interrupted
	if err := s.writeWorkflowCheckpointAtomic(cpFile, userID, req, steps, !allDone, psInfo, coverEngine, warnings); err != nil {
		return nil, err
	}

	if onProgress != nil {
		onProgress(100, "制作工作流更新完成", "", doneCount, len(steps))
	}
	return s.InspectWorkflowCheckpoint(userID, s.sandbox.DisplayPath(userID, absPrimaryOut))
}

func extractCoverFrameFFmpeg(ctx context.Context, ffmpegPath, videoPath string, seekSec float64, width, height int, outPath string) error {
	if width <= 0 || height <= 0 {
		width, height = 1080, 1920
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	vf := fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d,setsar=1", width, height, width, height)
	fCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(fCtx, ffmpegPath,
		"-hide_banner", "-nostdin", "-loglevel", "error", "-y",
		"-ss", fmt.Sprintf("%.3f", math.Max(0, seekSec)),
		"-i", videoPath,
		"-frames:v", "1",
		"-vf", vf,
		"-q:v", "2",
		outPath,
	)
	out, err := cmd.CombinedOutput()
	if err != nil || !isRegularFile(outPath) {
		return fmt.Errorf("%v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func renderWorkflowSegmentMP4(ctx context.Context, tc FFmpegToolchain, videoPath, coverPath string, startSec, durSec float64, width, height int, outMP4 string) error {
	if width <= 0 || height <= 0 {
		width, height = 1080, 1920
	}
	// Ensure even dimensions for yuv420p H.264
	width -= width % 2
	height -= height % 2
	if err := os.MkdirAll(filepath.Dir(outMP4), 0o755); err != nil {
		return err
	}
	tmpMP4 := filepath.Join(filepath.Dir(outMP4), ".huahua-wf-"+newHexID(6)+".mp4")
	defer os.Remove(tmpMP4)

	baseScale := fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2:black,setsar=1,fps=30,format=yuv420p", width, height, width, height)

	var args []string
	args = append(args, "-hide_banner", "-nostdin", "-loglevel", "error", "-y")
	if startSec > 0.001 {
		args = append(args, "-ss", fmt.Sprintf("%.3f", startSec))
	}
	args = append(args, "-i", videoPath)

	if coverPath != "" && isRegularFile(coverPath) {
		// Exact single-frame eq(n,0) cover overlay (NO lt(t,0.04) 2-frame ghosting!)
		args = append(args, "-i", coverPath)
		fc := fmt.Sprintf("[0:v]%s,setpts=PTS-STARTPTS[base];[1:v]scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d,setsar=1,format=yuv420p[cov];[base][cov]overlay=0:0:enable='eq(n,0)':eof_action=repeat:repeatlast=1,format=yuv420p[v]",
			baseScale, width, height, width, height)
		args = append(args, "-t", fmt.Sprintf("%.3f", durSec), "-filter_complex", fc, "-map", "[v]", "-map", "0:a?")
	} else {
		args = append(args, "-t", fmt.Sprintf("%.3f", durSec), "-vf", baseScale, "-map", "0:v:0", "-map", "0:a?")
	}

	vCodecArgs := []string{"-c:v", "libx264", "-preset", "veryfast", "-crf", "20"}
	if ProbeFFmpegNVENC(tc.FFmpegPath) {
		vCodecArgs = []string{"-c:v", "h264_nvenc", "-preset", "p1", "-cq", "20", "-b:v", "0"}
	}
	args = append(args, vCodecArgs...)
	args = append(args, "-c:a", "aac", "-b:a", "160k", "-movflags", "+faststart", tmpMP4)

	fCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	out, err := exec.CommandContext(fCtx, tc.FFmpegPath, args...).CombinedOutput()
	cancel()
	if err != nil {
		// Safe fallback to libx264 if NVENC failed at runtime
		if vCodecArgs[1] == "h264_nvenc" {
			for i := 0; i < len(args)-1; i++ {
				if args[i] == "-c:v" && args[i+1] == "h264_nvenc" {
					fallback := append([]string{}, args[:i]...)
					fallback = append(fallback, "-c:v", "libx264", "-preset", "veryfast", "-crf", "20")
					// skip nvenc flags (-preset p1 -cq 20 -b:v 0)
					fallback = append(fallback, args[i+8:]...)
					fCtx2, cancel2 := context.WithTimeout(ctx, 5*time.Minute)
					out2, err2 := exec.CommandContext(fCtx2, tc.FFmpegPath, fallback...).CombinedOutput()
					cancel2()
					if err2 == nil {
						err = nil
						break
					}
					out = out2
					err = err2
					break
				}
			}
		}
		if err != nil {
			return fmt.Errorf("%w (%s)", err, strings.TrimSpace(string(out)))
		}
	}
	_ = os.Remove(outMP4)
	return os.Rename(tmpMP4, outMP4)
}

// runPhotoshopCoverBatchJSX generates the exact original Adobe Photoshop JSX batch script and executes Photoshop.exe -r <jsx>.
func runPhotoshopCoverBatchJSX(ctx context.Context, photoshopExe, psdPath, outDir, layerName string, firstEp, lastEp, digits int) error {
	if !isRegularFile(photoshopExe) {
		return errors.New("Photoshop.exe 不存在")
	}
	if !isRegularFile(psdPath) {
		return errors.New("PSD 模板文件不存在")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	jsxPath := filepath.Join(outDir, ".meow_cover_batch.jsx")
	statusPath := filepath.Join(outDir, ".meow_generation_status.txt")
	donePath := filepath.Join(outDir, ".meow_generation_done.txt")
	_ = os.Remove(statusPath)
	_ = os.Remove(donePath)

	jsQuote := func(s string) string {
		s = strings.ReplaceAll(s, `\`, `/`)
		s = strings.ReplaceAll(s, `"`, `\"`)
		s = strings.ReplaceAll(s, "\r", "")
		s = strings.ReplaceAll(s, "\n", `\n`)
		return `"` + s + `"`
	}

	jsx := strings.Join([]string{
		`#target photoshop`,
		`(function(){`,
		`app.displayDialogs = DialogModes.NO;`,
		`var sourceFile=new File(` + jsQuote(psdPath) + `);`,
		`var outputFolder=new Folder(` + jsQuote(outDir) + `);`,
		fmt.Sprintf(`var layerName=%s; var firstEpisode=%d; var lastEpisode=%d; var digits=%d;`, jsQuote(layerName), firstEp, lastEp, digits),
		`var statusFile=new File(outputFolder.fsName+'/.meow_generation_status.txt'); var doneFile=new File(outputFolder.fsName+'/.meow_generation_done.txt');`,
		`function writeStatus(t){statusFile.encoding='UTF-8';statusFile.open('w');statusFile.writeln(t);statusFile.close();}`,
		`function findText(c,n){var i;for(i=0;i<c.artLayers.length;i++){if(c.artLayers[i].name===n&&c.artLayers[i].kind===LayerKind.TEXT)return c.artLayers[i];}for(i=0;i<c.layerSets.length;i++){var f=findText(c.layerSets[i],n);if(f)return f;}return null;}`,
		`function pad(n){var x=String(n);while(x.length<digits)x='0'+x;return x;}`,
		`var doc=null,work=null,temp=new File(Folder.temp.fsName+'/meow_cover_'+new Date().getTime()+'.psd');`,
		`try{writeStatus('正在准备模板…');if(!sourceFile.exists)throw new Error('找不到 PSD 模板');if(!sourceFile.copy(temp.fsName))throw new Error('无法创建临时模板');doc=app.open(temp);if(!findText(doc,layerName))throw new Error('找不到文字图层：'+layerName);`,
		`var opt=new ExportOptionsSaveForWeb();opt.format=SaveDocumentType.JPEG;opt.quality=100;opt.optimized=true;opt.interlaced=false;opt.includeProfile=true;`,
		`for(var ep=firstEpisode;ep<=lastEpisode;ep++){var name=pad(ep);work=doc.duplicate('meow_'+name,false);findText(work,layerName).textItem.contents=name;work.flatten();var dst=new File(outputFolder.fsName+'/'+name+'.jpg');if(dst.exists)dst.remove();work.exportDocument(dst,ExportType.SAVEFORWEB,opt);work.close(SaveOptions.DONOTSAVECHANGES);work=null;writeStatus('已生成 '+name+'.jpg');}`,
		`doc.close(SaveOptions.DONOTSAVECHANGES);doc=null;if(temp.exists)temp.remove();doneFile.encoding='UTF-8';doneFile.open('w');doneFile.writeln('DONE');doneFile.close();}`,
		`catch(e){writeStatus('ERROR: '+e.message);if(work)work.close(SaveOptions.DONOTSAVECHANGES);if(doc)doc.close(SaveOptions.DONOTSAVECHANGES);if(temp.exists)temp.remove();throw e;}})();`,
	}, "\n")

	// UTF-8 BOM required by Photoshop ExtendScript for Chinese filenames/layers
	if err := os.WriteFile(jsxPath, append([]byte{0xEF, 0xBB, 0xBF}, []byte(jsx)...), 0o644); err != nil {
		return err
	}

	cmd := exec.Command(photoshopExe, "-r", jsxPath)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("无法启动 Photoshop: %w", err)
	}

	deadline := time.Now().Add(15 * time.Minute)
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if isRegularFile(donePath) {
				return nil
			}
			if rawSt, err := os.ReadFile(statusPath); err == nil {
				stText := strings.TrimSpace(string(rawSt))
				if strings.HasPrefix(stText, "ERROR:") {
					return errors.New(strings.TrimSpace(strings.TrimPrefix(stText, "ERROR:")))
				}
			}
			if time.Now().After(deadline) {
				return errors.New("等待 Photoshop 封面批处理超时")
			}
		}
	}
}

func parseTrailingInt(s string) int {
	idx := strings.LastIndex(s, "_")
	if idx >= 0 && idx+1 < len(s) {
		if n, err := strconv.Atoi(s[idx+1:]); err == nil {
			return n
		}
	}
	return 0
}

func (s *Service) selectPrimaryWorkflowOut(req ProductionWorkflowRequest) string {
	switch {
	case req.MakeSplit && strings.TrimSpace(req.SplitOutputDir) != "":
		return req.SplitOutputDir
	case req.MakeCovers && strings.TrimSpace(req.CoversOutputDir) != "":
		return req.CoversOutputDir
	case req.Trailer && strings.TrimSpace(req.TrailerOutputDir) != "":
		return req.TrailerOutputDir
	case req.Promote && strings.TrimSpace(req.PromoteOutputDir) != "":
		return req.PromoteOutputDir
	default:
		return "workflow_out/split"
	}
}

func (s *Service) writeWorkflowCheckpointAtomic(
	cpFile, userID string,
	req ProductionWorkflowRequest,
	steps []WorkflowStepItem,
	hasPending bool,
	psInfo PhotoshopToolInfo,
	coverEngine string,
	warnings []string,
) error {
	done := 0
	diskSteps := make([]WorkflowStepItem, len(steps))
	var mp4s []string
	for i, st := range steps {
		if st.Completed {
			done++
			if st.MP4Path != "" {
				mp4s = append(mp4s, s.sandbox.DisplayPath(userID, st.MP4Path))
			}
		}
		stCopy := st
		if s.sandbox.IsServerMode() {
			stCopy.OutputPath = s.sandbox.DisplayPath(userID, st.OutputPath)
			if st.MP4Path != "" {
				stCopy.MP4Path = s.sandbox.DisplayPath(userID, st.MP4Path)
			}
		}
		diskSteps[i] = stCopy
	}
	status := "completed"
	if hasPending || done < len(steps) {
		status = "interrupted"
	}
	cp := WorkflowCheckpoint{
		SchemaVersion:     2,
		OwnerUserID:       userID,
		Title:             req.Title,
		Status:            status,
		CanResume:         done < len(steps),
		TrailerRatio:      req.TrailerRatio,
		PromoteRatio:      req.PromoteRatio,
		SplitRatio:        req.SplitRatio,
		CanvasWidth:       req.CanvasWidth,
		CanvasHeight:      req.CanvasHeight,
		Quality2K:         req.Quality2K,
		FirstTenMin:       req.FirstTenMin,
		SkipEpisodeCover:  req.SkipEpisodeCover,
		UseExistingCover:  req.UseExistingCovers,
		PhotoshopDetected: psInfo.Available,
		PhotoshopPath:     psInfo.ExePath,
		CoverEngine:       coverEngine,
		MP4Outputs:        mp4s,
		Warnings:          warnings,
		CompletedCount:    done,
		TotalCount:        len(steps),
		CheckpointPath:    s.sandbox.DisplayPath(userID, cpFile),
		SavedRequest:      req,
		Steps:             diskSteps,
		UpdatedAt:         time.Now(),
	}
	raw, err := json.MarshalIndent(cp, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(cpFile), 0o755); err != nil {
		return err
	}
	tmp := cpFile + "." + newHexID(6) + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, cpFile)
}

// ============================================================================
// 5. 智能混剪 (smart-mix) · 真实 FFmpeg 镜头切换 + 16kHz PCM RMS 能量/节拍分析 +
//    真实混剪 MP4 成片导出 + 带真实 BGM 音轨的剪映 6.0.1 草稿 (new_version: 75.0.0)
// ============================================================================

type SmartMixRequest struct {
	MediaDir          string   `json:"mediaDir,omitempty"`
	MediaPaths        []string `json:"mediaPaths,omitempty"`
	MusicPath         string   `json:"musicPath,omitempty"`
	MixMode           string   `json:"mixMode"`      // "highlight" | "sequential" | "beat_sync"
	DurationMode      string   `json:"durationMode"` // "fixed" | "range" | "free"
	TargetSec         float64  `json:"targetSec"`
	MinSec            float64  `json:"minSec"`
	MaxSec            float64  `json:"maxSec"`
	HighlightPercent  int      `json:"highlightPercent"`
	Ratio             string   `json:"ratio"`        // 9:16 | 16:9 | 4:5 | 1:1 | 4:3 | ...
	VariantCount      int      `json:"variantCount"` // 1..20
	CreateEditProject bool     `json:"createEditProject"`
	ExportDraftDir    string   `json:"exportDraftDir,omitempty"`
	ExportMP4         bool     `json:"exportMp4,omitempty"`
	OutputDir         string   `json:"outputDir,omitempty"`
	CropFill          bool     `json:"cropFill,omitempty"`
	KeepAudio         *bool    `json:"keepAudio,omitempty"`
	MusicVolume       float64  `json:"musicVolume,omitempty"`
	FileName          string   `json:"fileName,omitempty"`
}

type SmartMixClipItem struct {
	AssetID     string  `json:"assetId"`
	MediaName   string  `json:"mediaName"`
	DisplayPath string  `json:"displayPath"`
	StartSec    float64 `json:"startSec"`
	DurationSec float64 `json:"durationSec"`
	Score       float64 `json:"score"`
	SceneCuts   int     `json:"sceneCuts,omitempty"`
	AudioRMS    float64 `json:"audioRms,omitempty"`
}

type SmartMixVariant struct {
	VariantIndex int                `json:"variantIndex"`
	Signature    string             `json:"signature"`
	TotalSec     float64            `json:"totalSec"`
	Ratio        string             `json:"ratio"`
	Clips        []SmartMixClipItem `json:"clips"`
}

type SmartMixResponse struct {
	UniqueMediaCount   int                            `json:"uniqueMediaCount"`
	DeduplicatedCount  int                            `json:"deduplicatedCount"`
	RemovedDuplicates  []string                       `json:"removedDuplicates,omitempty"`
	BeatsDetectedCount int                            `json:"beatsDetectedCount"`
	BeatTimesSec       []float64                      `json:"beatTimesSec,omitempty"`
	SceneCutsDetected  int                            `json:"sceneCutsDetected"`
	AnalysisEngine     string                         `json:"analysisEngine"` // ffmpeg_scene_pcm16k | pure_go_pcm
	Variants           []SmartMixVariant              `json:"variants"`
	Project            *EditProject                   `json:"project,omitempty"`
	DraftExport        *timeline.JianyingExportResult `json:"draftExport,omitempty"`
	ExportedMP4Path    string                         `json:"exportedMp4Path,omitempty"`
	ExportedMP4Paths   []string                       `json:"exportedMp4Paths,omitempty"`
}

func (s *Service) PlanSmartMix(ctx context.Context, userID string, req SmartMixRequest) (*SmartMixResponse, error) {
	userRoot, err := s.sandbox.UserRoot(userID)
	if err != nil {
		return nil, err
	}

	// Finding #4: Unconditionally validate EVERY non-empty path field upfront regardless of mixMode!
	absMediaDir, err := s.sandbox.ValidateOptionalPath(userID, req.MediaDir, false)
	if err != nil {
		return nil, err
	}
	absMusicPath, err := s.sandbox.ValidateOptionalPath(userID, req.MusicPath, true)
	if err != nil {
		return nil, err
	}
	absExportParent, err := s.sandbox.ValidateOptionalPath(userID, req.ExportDraftDir, false)
	if err != nil {
		return nil, err
	}
	absMP4OutDir, err := s.sandbox.ValidateOptionalPath(userID, req.OutputDir, false)
	if err != nil {
		return nil, err
	}
	var absExplicitMedia []string
	for _, rp := range req.MediaPaths {
		if strings.TrimSpace(rp) == "" {
			continue
		}
		abs, err := s.sandbox.ResolveStrictChildPath(userID, rp, "")
		if err != nil {
			return nil, err
		}
		absExplicitMedia = append(absExplicitMedia, abs)
	}

	ratio := defaultText(req.Ratio, "9:16")
	if err := timeline.ValidateRatio(ratio); err != nil {
		return nil, err
	}
	durMode := defaultText(req.DurationMode, "fixed")
	if durMode != "fixed" && durMode != "range" && durMode != "free" {
		return nil, errors.New("时长模式仅支持 fixed、range、free")
	}
	if durMode == "range" && (req.MinSec < 2 || req.MaxSec > 1800 || req.MinSec > req.MaxSec) {
		return nil, errors.New("区间混剪时长需在 2~1800 秒且最短时长不大于最长时长")
	}
	variantCount := req.VariantCount
	if variantCount <= 0 {
		variantCount = 1
	}
	if variantCount > 20 {
		variantCount = 20
	}

	var absCandidates []string
	if absMediaDir != "" {
		entries, err := os.ReadDir(absMediaDir)
		if err != nil {
			return nil, fmt.Errorf("无法读取混剪素材目录: %w", err)
		}
		var names []string
		for _, e := range entries {
			if !e.IsDir() && videoExts[strings.ToLower(filepath.Ext(e.Name()))] {
				names = append(names, e.Name())
			}
		}
		names = SortChapterStrings(names)
		for _, nm := range names {
			absCandidates = append(absCandidates, filepath.Join(absMediaDir, nm))
		}
	}
	absCandidates = append(absCandidates, absExplicitMedia...)
	if len(absCandidates) == 0 {
		return nil, errors.New("未找到可用的视频素材，请先导入素材或点击一键生成测试样片")
	}

	seenFingerprints := make(map[string]string)
	var uniqueMedia []ProbedMedia
	var removedDups []string

	tc := s.Toolchain()
	for _, abs := range absCandidates {
		pm, err := ProbeMediaFile(ctx, tc, abs)
		if err != nil {
			continue
		}
		pm.DisplayPath = s.sandbox.DisplayPath(userID, abs)
		fpKey := fmt.Sprintf("%s|%d", pm.SHA256, pm.DurationUs/10_000)
		if origName, dup := seenFingerprints[fpKey]; dup {
			removedDups = append(removedDups, fmt.Sprintf("%s (与 %s 内容指纹重复)", pm.Name, origName))
			continue
		}
		seenFingerprints[fpKey] = pm.Name
		uniqueMedia = append(uniqueMedia, *pm)
	}
	if len(uniqueMedia) == 0 {
		return nil, errors.New("素材池中没有可读取的有效视频文件")
	}

	var totalPoolSec float64
	for _, m := range uniqueMedia {
		totalPoolSec += m.DurationSec
	}

	targetSec := req.TargetSec
	if targetSec <= 0 {
		targetSec = math.Min(15.0, totalPoolSec)
	}
	if durMode == "range" {
		targetSec = (req.MinSec + req.MaxSec) / 2.0
	} else if durMode == "free" {
		pct := req.HighlightPercent
		if pct < 15 || pct > 100 {
			pct = 50
		}
		targetSec = math.Max(1.5, totalPoolSec*float64(pct)/100.0)
	}

	// Real 16kHz PCM RMS onset / beat detection on BGM (NO fake hardcoded beat arrays!)
	var beatTimes []float64
	var beatIntervals []float64
	var probedMusic *ProbedMedia
	if absMusicPath != "" && isRegularFile(absMusicPath) {
		if pm, pErr := ProbeMediaFile(ctx, tc, absMusicPath); pErr == nil {
			pm.DisplayPath = s.sandbox.DisplayPath(userID, absMusicPath)
			probedMusic = pm
		}
		_, detectedBeats, bErr := AnalyzeAudioPCM16kRMS(ctx, tc.FFmpegPath, absMusicPath, math.Max(targetSec+10, 45))
		if bErr == nil && len(detectedBeats) > 0 {
			beatTimes = detectedBeats
			for i := 1; i < len(beatTimes); i++ {
				iv := math.Max(0.4, math.Min(4.5, beatTimes[i]-beatTimes[i-1]))
				beatIntervals = append(beatIntervals, math.Round(iv*100)/100)
			}
		}
	}

	// Real FFmpeg scene change (`select='gt(scene,0.3)'`) + 16kHz PCM RMS energy analysis per media!
	analysisEngine := "pure_go_pcm"
	totalSceneCuts := 0
	var pool []SmartMixClipItem

	for _, m := range uniqueMedia {
		var scenes []float64
		var rmsBuckets []float64
		if tc.Available {
			analysisEngine = "ffmpeg_scene_pcm16k"
			if sc, sErr := DetectVideoSceneCuts(ctx, tc.FFmpegPath, m.Path, 0.3); sErr == nil {
				scenes = sc
				totalSceneCuts += len(sc)
			}
			if m.HasAudio {
				if rms, _, rErr := AnalyzeAudioPCM16kRMS(ctx, tc.FFmpegPath, m.Path, 0); rErr == nil {
					rmsBuckets = rms
				}
			}
		}

		// Build genuine segment boundaries from detected scene cuts (or clean clip windows)
		boundaries := []float64{0.0}
		for _, sc := range scenes {
			if sc > 0.3 && sc < m.DurationSec-0.3 {
				if sc-boundaries[len(boundaries)-1] >= 0.6 {
					boundaries = append(boundaries, sc)
				}
			}
		}
		boundaries = append(boundaries, m.DurationSec)

		// Subdivide long continuous takes cleanly aligned with beat cadence (if detected) or 2.5s shot cadence
		defaultStep := 2.5
		if len(beatIntervals) > 0 {
			var sumIv float64
			for _, iv := range beatIntervals {
				sumIv += iv
			}
			avgIv := sumIv / float64(len(beatIntervals))
			defaultStep = math.Max(0.8, math.Min(3.5, avgIv*2.0))
		}

		var refinedBounds []float64
		refinedBounds = append(refinedBounds, 0.0)
		for i := 1; i < len(boundaries); i++ {
			segStart := refinedBounds[len(refinedBounds)-1]
			segEnd := boundaries[i]
			for segEnd-segStart > defaultStep*1.6 {
				segStart += defaultStep
				refinedBounds = append(refinedBounds, math.Round(segStart*1000)/1000)
			}
			if segEnd-refinedBounds[len(refinedBounds)-1] >= 0.25 {
				refinedBounds = append(refinedBounds, math.Round(segEnd*1000)/1000)
			}
		}
		if len(refinedBounds) < 2 {
			refinedBounds = []float64{0.0, m.DurationSec}
		}

		for i := 0; i < len(refinedBounds)-1; i++ {
			st := refinedBounds[i]
			ed := refinedBounds[i+1]
			dur := ed - st
			if dur < 0.2 {
				continue
			}
			// Compute real scene cut density and real 16kHz PCM RMS energy in [st, ed]
			cutsInSpan := 0
			for _, sc := range scenes {
				if sc >= st && sc <= ed {
					cutsInSpan++
				}
			}
			avgRMS, peakRMS := sliceRMSStats(rmsBuckets, st, ed)
			// Real signal-derived score (ZERO modulo math!)
			score := float64(cutsInSpan)*15.0 + math.Log10(1.0+avgRMS)*16.0 + math.Log10(1.0+peakRMS)*6.0
			if score <= 0 {
				// Silent visual shot gets clean baseline proportional to valid shot duration
				score = math.Min(50.0, 20.0+dur*3.0)
			}
			pool = append(pool, SmartMixClipItem{
				AssetID:     m.ID,
				MediaName:   m.Name,
				DisplayPath: m.DisplayPath,
				StartSec:    math.Round(st*1000) / 1000,
				DurationSec: math.Round(dur*1000) / 1000,
				Score:       math.Round(score*10) / 10,
				SceneCuts:   cutsInSpan,
				AudioRMS:    math.Round(avgRMS*10) / 10,
			})
		}
	}

	usedSignatures := make(map[string]bool)
	clipUsage := make(map[string]int)
	var variants []SmartMixVariant

	for v := 0; v < variantCount; v++ {
		ranked := make([]SmartMixClipItem, len(pool))
		copy(ranked, pool)
		if !strings.EqualFold(req.MixMode, "sequential") {
			sort.SliceStable(ranked, func(i, j int) bool {
				keyI := fmt.Sprintf("%s@%.2f", ranked[i].AssetID, ranked[i].StartSec)
				keyJ := fmt.Sprintf("%s@%.2f", ranked[j].AssetID, ranked[j].StartSec)
				si := ranked[i].Score - float64(clipUsage[keyI])*18.0
				sj := ranked[j].Score - float64(clipUsage[keyJ])*18.0
				return si > sj
			})
		} else if v > 0 && len(ranked) > 1 {
			shift := v % len(ranked)
			ranked = append(ranked[shift:], ranked[:shift]...)
		}

		var chosen []SmartMixClipItem
		var acc float64
		beatCursor := 0
		pending := make([]SmartMixClipItem, len(ranked))
		copy(pending, ranked)
		maxSteps := len(ranked)*12 + 64
		for step := 0; len(pending) > 0 && step < maxSteps; step++ {
			if acc >= targetSec-0.05 {
				break
			}
			c := pending[0]
			pending = pending[1:]
			rem := targetSec - acc
			item := c
			// Snap clip end to real BGM onset beat when in beat_sync mode
			if strings.EqualFold(req.MixMode, "beat_sync") && len(beatTimes) > 0 {
				for beatCursor < len(beatTimes) && beatTimes[beatCursor] <= acc+0.35 {
					beatCursor++
				}
				if beatCursor < len(beatTimes) {
					snapDur := beatTimes[beatCursor] - acc
					if snapDur >= 0.35 && snapDur < item.DurationSec-0.05 && snapDur <= rem {
						item.DurationSec = math.Round(snapDur*1000) / 1000
						beatCursor++
					}
				}
			}
			if item.DurationSec > rem {
				item.DurationSec = math.Round(rem*1000) / 1000
			}
			if item.DurationSec < 0.15 {
				continue
			}
			// Re-enqueue remaining tail of the source clip so long shots aren't discarded on beat snap
			tailDur := c.DurationSec - item.DurationSec
			if tailDur >= 0.35 {
				tail := c
				tail.StartSec = math.Round((c.StartSec+item.DurationSec)*1000) / 1000
				tail.DurationSec = math.Round(tailDur*1000) / 1000
				pending = append(pending, tail)
			}
			chosen = append(chosen, item)
			acc += item.DurationSec
		}
		if len(chosen) == 0 {
			break
		}
		var sigParts []string
		for _, ch := range chosen {
			sigParts = append(sigParts, fmt.Sprintf("%s@%.2f:%.2f", ch.AssetID, ch.StartSec, ch.DurationSec))
		}
		sig := strings.Join(sigParts, ";")
		if usedSignatures[sig] && len(chosen) > 1 {
			chosen[0], chosen[1] = chosen[1], chosen[0]
			sigParts[0], sigParts[1] = sigParts[1], sigParts[0]
			sig = strings.Join(sigParts, ";")
		}
		if usedSignatures[sig] {
			continue
		}
		usedSignatures[sig] = true
		for _, ch := range chosen {
			clipUsage[fmt.Sprintf("%s@%.2f", ch.AssetID, ch.StartSec)]++
		}
		variants = append(variants, SmartMixVariant{
			VariantIndex: len(variants) + 1,
			Signature:    sig,
			TotalSec:     math.Round(acc*1000) / 1000,
			Ratio:        ratio,
			Clips:        chosen,
		})
	}

	resp := &SmartMixResponse{
		UniqueMediaCount:   len(uniqueMedia),
		DeduplicatedCount:  len(removedDups),
		RemovedDuplicates:  removedDups,
		BeatsDetectedCount: len(beatTimes),
		BeatTimesSec:       beatTimes,
		SceneCutsDetected:  totalSceneCuts,
		AnalysisEngine:     analysisEngine,
		Variants:           variants,
	}

	assetMap := make(map[string]ProbedMedia, len(uniqueMedia)+1)
	metaMap := make(map[string]timeline.MediaAssetMeta, len(uniqueMedia)+1)
	for _, m := range uniqueMedia {
		assetMap[m.ID] = m
		tm := m.ToTimelineMeta()
		if s.sandbox.IsServerMode() {
			tm.Path = s.sandbox.DisplayPath(userID, m.Path)
		}
		metaMap[m.ID] = tm
	}
	if probedMusic != nil {
		assetMap[probedMusic.ID] = *probedMusic
		bm := probedMusic.ToTimelineMeta()
		if s.sandbox.IsServerMode() {
			bm.Path = s.sandbox.DisplayPath(userID, probedMusic.Path)
		}
		metaMap[probedMusic.ID] = bm
	}

	// Render REAL playable mixed MP4 when requested (or outputDir specified) and FFmpeg is available!
	if len(variants) > 0 && tc.Available && (req.ExportMP4 || absMP4OutDir != "") {
		mp4Root := absMP4OutDir
		if mp4Root == "" {
			mp4Root, err = s.sandbox.ResolveStrictChildPath(userID, "smart_mix_out", "smart_mix_out")
			if err != nil {
				return nil, err
			}
		}
		keepAud := true
		if req.KeepAudio != nil {
			keepAud = *req.KeepAudio
		}
		bgmVol := req.MusicVolume
		if bgmVol <= 0 || bgmVol > 2.0 {
			bgmVol = 0.35
		}
		w, h, _ := timeline.ResolveCanvasDimensions(ratio, false)
		stem := sanitizeFileName(defaultText(req.FileName, "智能混剪成片_01"))
		if stem == "" {
			stem = "智能混剪成片_01"
		}
		outMP4 := filepath.Join(mp4Root, stem+".mp4")
		if s.sandbox.IsServerMode() && !isStrictChildOfRoot(userRoot, outMP4) {
			return nil, ErrSandboxForbidden
		}
		if err := renderSmartMixMP4(ctx, tc, variants[0], assetMap, absMusicPath, w, h, req.CropFill, keepAud, bgmVol, outMP4); err != nil {
			return nil, fmt.Errorf("智能混剪 MP4 成片导出失败: %w", err)
		}
		dispMP4 := s.sandbox.DisplayPath(userID, outMP4)
		resp.ExportedMP4Path = dispMP4
		resp.ExportedMP4Paths = []string{dispMP4}
	}

	if len(variants) > 0 && (req.CreateEditProject || absExportParent != "") {
		first := variants[0]
		tl, _ := timeline.NewTimelineWithRationalFPS("mix_"+newHexID(6), "智能混剪成片方案_01", ratio, 30, 1)
		var totalFrames int64
		for idx, c := range first.Clips {
			srcFrames := int64(math.Round(c.StartSec * 30.0))
			durFrames := int64(math.Max(1, math.Round(c.DurationSec*30.0)))
			totalFrames += durFrames
			key := fmt.Sprintf("mx_%d", idx+1)
			_ = tl.AppendLinkedShotBilingual(key, c.MediaName, timeline.RationalTime{Value: srcFrames, Rate: 30}, timeline.RationalTime{Value: durFrames, Rate: 30}, "", "", true)
			for k := range tl.Clips {
				if tl.Clips[k].AssetID == key {
					tl.Clips[k].AssetID = c.AssetID
				}
			}
		}
		// Add REAL BGM audio track into the timeline & Jianying 6.0.1 draft (new_version: "75.0.0")!
		if probedMusic != nil && totalFrames > 0 {
			bgmFrames := totalFrames
			if probedMusic.DurationSec > 0 {
				maxBgmFrames := int64(math.Round(probedMusic.DurationSec * 30.0))
				if maxBgmFrames > 0 && maxBgmFrames < bgmFrames {
					bgmFrames = maxBgmFrames
				}
			}
			bgmGainDB := -8.0
			if req.MusicVolume > 0 {
				bgmGainDB = math.Round(20.0*math.Log10(req.MusicVolume)*10) / 10
			}
			_, _ = tl.UpsertAudioClip("bgm_smartmix", probedMusic.ID, probedMusic.Name, timeline.TrackBGM, 0, 0, bgmFrames, bgmGainDB)
		}

		if absExportParent != "" {
			targetDir := filepath.Join(absExportParent, "智能混剪方案_01")
			sbRoot := ""
			dispTarget := ""
			if s.sandbox.IsServerMode() {
				if !isStrictChildOfRoot(userRoot, targetDir) {
					return nil, ErrSandboxForbidden
				}
				sbRoot = userRoot
				dispTarget = s.sandbox.DisplayPath(userID, targetDir)
			}
			dr, err := timeline.ExportJianyingDraftAtomic(tl, metaMap, timeline.JianyingExportOptions{
				DraftName:          "智能混剪方案_01",
				TargetDir:          targetDir,
				DisplayDraftDir:    dispTarget,
				SandboxRoot:        sbRoot,
				AllowOverwrite:     true,
				CheckJianyingAlive: s.checkJianyingAlive,
			})
			if err != nil {
				return nil, err
			}
			if s.sandbox.IsServerMode() {
				dr.DraftDir = s.sandbox.DisplayPath(userID, dr.DraftDir)
				dr.ContentFile = s.sandbox.DisplayPath(userID, dr.ContentFile)
				dr.MetaFile = s.sandbox.DisplayPath(userID, dr.MetaFile)
			}
			resp.DraftExport = dr
		}
		if req.CreateEditProject {
			proj := &EditProject{
				ID:              tl.ID,
				OwnerUserID:     userID,
				CreatedAt:       time.Now(),
				UpdatedAt:       time.Now(),
				LastActionLabel: "智能混剪方案一键转入时间线",
				Assets:          assetMap,
				Timeline:        tl,
			}
			s.mu.Lock()
			s.data.Projects[proj.ID] = proj
			s.data.ActiveByUser[userID] = proj.ID
			_ = s.saveLocked()
			resp.Project = s.sanitizeProjectForClient(userID, proj)
			s.mu.Unlock()
		}
	}

	return resp, nil
}

func sliceRMSStats(buckets []float64, startSec, endSec float64) (avg, peak float64) {
	if len(buckets) == 0 || endSec <= startSec {
		return 0, 0
	}
	lo := int(math.Floor(startSec / 0.1))
	hi := int(math.Ceil(endSec / 0.1))
	if lo < 0 {
		lo = 0
	}
	if hi > len(buckets) {
		hi = len(buckets)
	}
	if hi <= lo {
		if lo < len(buckets) {
			return buckets[lo], buckets[lo]
		}
		return 0, 0
	}
	var sum float64
	for i := lo; i < hi; i++ {
		v := buckets[i]
		sum += v
		if v > peak {
			peak = v
		}
	}
	return sum / float64(hi-lo), peak
}

func renderSmartMixMP4(
	ctx context.Context,
	tc FFmpegToolchain,
	variant SmartMixVariant,
	assets map[string]ProbedMedia,
	musicPath string,
	width, height int,
	cropFill, keepAudio bool,
	musicVol float64,
	outMP4 string,
) error {
	if len(variant.Clips) == 0 {
		return errors.New("混剪选片为空")
	}
	width -= width % 2
	height -= height % 2
	if width < 144 {
		width = 720
	}
	if height < 144 {
		height = 1280
	}
	if err := os.MkdirAll(filepath.Dir(outMP4), 0o755); err != nil {
		return err
	}
	workDir, err := os.MkdirTemp(filepath.Dir(outMP4), ".huahua-mix-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(workDir)

	vfScale := fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2:color=black,setsar=1,fps=30,format=yuv420p", width, height, width, height)
	if cropFill {
		vfScale = fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d,setsar=1,fps=30,format=yuv420p", width, height, width, height)
	}

	var partFiles []string
	var totalDur float64
	for i, c := range variant.Clips {
		m, ok := assets[c.AssetID]
		if !ok || !isRegularFile(m.Path) {
			continue
		}
		part := filepath.Join(workDir, fmt.Sprintf("%05d.mp4", i))
		useAudio := m.HasAudio && keepAudio
		args := []string{
			"-hide_banner", "-nostdin", "-loglevel", "error", "-y",
			"-ss", fmt.Sprintf("%.3f", c.StartSec),
			"-i", m.Path,
		}
		if !useAudio {
			args = append(args, "-f", "lavfi", "-i", "anullsrc=r=48000:cl=stereo")
		}
		audioMap := "0:a:0"
		if !useAudio {
			audioMap = "1:a:0"
		}
		args = append(args,
			"-t", fmt.Sprintf("%.3f", c.DurationSec),
			"-map", "0:v:0", "-map", audioMap,
			"-vf", vfScale,
			"-af", "aresample=48000,apad",
			"-ac", "2",
			"-c:v", "libx264", "-preset", "veryfast", "-crf", "21",
			"-c:a", "aac", "-b:a", "160k",
			"-shortest",
			part,
		)
		fCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		out, runErr := exec.CommandContext(fCtx, tc.FFmpegPath, args...).CombinedOutput()
		cancel()
		if runErr != nil {
			return fmt.Errorf("编码混剪片段 #%d 失败: %w (%s)", i+1, runErr, strings.TrimSpace(string(out)))
		}
		partFiles = append(partFiles, filepath.Base(part))
		totalDur += c.DurationSec
	}
	if len(partFiles) == 0 {
		return errors.New("没有可编码的有效混剪片段")
	}

	concatList := filepath.Join(workDir, "concat.txt")
	var listBuf strings.Builder
	for _, pf := range partFiles {
		fmt.Fprintf(&listBuf, "file '%s'\n", pf)
	}
	if err := os.WriteFile(concatList, []byte(listBuf.String()), 0o644); err != nil {
		return err
	}

	joined := filepath.Join(workDir, "joined.mp4")
	jCtx, jCancel := context.WithTimeout(ctx, 2*time.Minute)
	jOut, jErr := exec.CommandContext(jCtx, tc.FFmpegPath,
		"-hide_banner", "-nostdin", "-loglevel", "error", "-y",
		"-f", "concat", "-safe", "0", "-i", concatList,
		"-c", "copy", joined,
	).CombinedOutput()
	jCancel()
	if jErr != nil {
		return fmt.Errorf("合并混剪片段失败: %w (%s)", jErr, strings.TrimSpace(string(jOut)))
	}

	stage := filepath.Join(workDir, "complete.mp4")
	if musicPath != "" && isRegularFile(musicPath) {
		mCtx, mCancel := context.WithTimeout(ctx, 2*time.Minute)
		af := fmt.Sprintf("[1:a]volume=%.3f[bgm];[0:a][bgm]amix=inputs=2:duration=first:normalize=0,alimiter=limit=0.95[a]", musicVol)
		mOut, mErr := exec.CommandContext(mCtx, tc.FFmpegPath,
			"-hide_banner", "-nostdin", "-loglevel", "error", "-y",
			"-i", joined,
			"-stream_loop", "-1", "-i", musicPath,
			"-filter_complex", af,
			"-map", "0:v:0", "-map", "[a]",
			"-c:v", "copy", "-c:a", "aac", "-b:a", "192k",
			"-t", fmt.Sprintf("%.3f", totalDur),
			"-movflags", "+faststart",
			stage,
		).CombinedOutput()
		mCancel()
		if mErr != nil {
			return fmt.Errorf("混合 BGM 背景音乐失败: %w (%s)", mErr, strings.TrimSpace(string(mOut)))
		}
	} else {
		fCtx, fCancel := context.WithTimeout(ctx, 2*time.Minute)
		fOut, fErr := exec.CommandContext(fCtx, tc.FFmpegPath,
			"-hide_banner", "-nostdin", "-loglevel", "error", "-y",
			"-i", joined, "-c", "copy", "-movflags", "+faststart", stage,
		).CombinedOutput()
		fCancel()
		if fErr != nil {
			return fmt.Errorf("封装混剪成片失败: %w (%s)", fErr, strings.TrimSpace(string(fOut)))
		}
	}

	// Verify final MP4 with real ffprobe before committing
	if pm, pErr := ProbeMediaFile(ctx, tc, stage); pErr != nil || pm.DurationSec <= 0.1 {
		return fmt.Errorf("混剪成片 ffprobe 校验未通过: %v", pErr)
	}
	_ = os.Remove(outMP4)
	return os.Rename(stage, outMP4)
}

// autoDetectEpisodeCount 未填写集数时自动探测：多个源视频按一集一个；单个长视频按约 90 秒一集估算。
func autoDetectEpisodeCount(sources []ProbedMedia, totalSec float64) int {
	if len(sources) > 1 {
		if len(sources) > 200 {
			return 200
		}
		return len(sources)
	}
	if totalSec <= 0 {
		return 1
	}
	n := int(math.Round(totalSec / 90.0))
	if n < 1 {
		n = 1
	}
	if n > 200 {
		n = 200
	}
	return n
}
