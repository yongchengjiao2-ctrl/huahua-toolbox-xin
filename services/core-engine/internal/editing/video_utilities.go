package editing

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/timeline"
)

// ============================================================================
// 9. 首帧封面替换 (first-frame) · 精确 eq(n,0) / lt(n,N) + 3 缩放模式 +
//    Smart GOP 极速无损拼接 + NVENC 硬件加速自动探测与回退 + 异步批量进度
// ============================================================================

type FirstFramePairItem struct {
	EpisodeNumber int    `json:"episodeNumber"`
	VideoName     string `json:"videoName"`
	VideoPath     string `json:"videoPath"`
	CoverName     string `json:"coverName"`
	CoverPath     string `json:"coverPath"`
	Status        string `json:"status"` // "已配对" | "缺封面" | "缺视频"
}

func (s *Service) PreviewFirstFramePairs(userID, rawVideoDir, rawCoverDir string) ([]FirstFramePairItem, error) {
	absVidDir, err := s.sandbox.ResolvePath(userID, rawVideoDir, "media")
	if err != nil {
		return nil, err
	}
	absCovDir, err := s.sandbox.ResolvePath(userID, rawCoverDir, "covers")
	if err != nil {
		return nil, err
	}

	videosByEp, err := scanNumberedFiles(absVidDir, videoExts)
	if err != nil {
		return nil, fmt.Errorf("读取视频目录失败: %w", err)
	}
	coversByEp, err := scanNumberedFiles(absCovDir, imageExts)
	if err != nil {
		return nil, fmt.Errorf("读取封面目录失败: %w", err)
	}

	epSet := make(map[int]bool)
	for ep := range videosByEp {
		epSet[ep] = true
	}
	for ep := range coversByEp {
		epSet[ep] = true
	}
	var eps []int
	for ep := range epSet {
		eps = append(eps, ep)
	}
	sort.Ints(eps)

	var items []FirstFramePairItem
	for _, ep := range eps {
		vp := videosByEp[ep]
		cp := coversByEp[ep]
		st := "已配对"
		if vp == "" {
			st = "缺视频"
		} else if cp == "" {
			st = "缺封面"
		}
		items = append(items, FirstFramePairItem{
			EpisodeNumber: ep,
			VideoName:     filepath.Base(vp),
			VideoPath:     s.sandbox.DisplayPath(userID, vp),
			CoverName:     filepath.Base(cp),
			CoverPath:     s.sandbox.DisplayPath(userID, cp),
			Status:        st,
		})
	}
	return items, nil
}

type FirstFrameExecuteRequest struct {
	VideoDir                string `json:"videoDir"`
	CoverDir                string `json:"coverDir"`
	OutputDir               string `json:"outputDir"`
	Mode                    string `json:"mode"` // "ffmpeg" | "jianying_draft"
	Ratio                   string `json:"ratio"`
	ScaleMode               string `json:"scaleMode,omitempty"`     // "fit" (等比留黑边) | "fill" (裁切铺满) | "stretch" (拉伸)
	OperationMode           string `json:"operationMode,omitempty"` // "replace" (替换首帧) | "prepend" (前置插入1帧)
	CoverFrames             int    `json:"coverFrames,omitempty"`   // default 1 -> exact eq(n,0); >1 -> lt(n,coverFrames)
	AutoDetectOpeningFrames bool   `json:"autoDetectOpeningFrames,omitempty"`
	SmartGOP                *bool  `json:"smartGop,omitempty"` // default true (only re-encode first GOP, -c copy remainder)
	UseNVENC                *bool  `json:"useNvenc,omitempty"` // default true (auto-probe h264_nvenc, fallback libx264)
}

type FirstFrameExecuteResult struct {
	Mode           string   `json:"mode"`
	ScaleMode      string   `json:"scaleMode"`
	OperationMode  string   `json:"operationMode"`
	EncoderUsed    string   `json:"encoderUsed"` // "h264_nvenc" | "libx264" | "jianying_draft"
	SmartGOPCount  int      `json:"smartGopCount"`
	CompletedCount int      `json:"completedCount"`
	SkippedCount   int      `json:"skippedCount"`
	Outputs        []string `json:"outputs"`
}

// BuildFirstFrameFilter builds the exact FFmpeg filter_complex string for first-frame cover injection.
// Uses strict frame-index gating (`eq(n,0)` for 1 frame or `lt(n,coverFrames)` for multi-frame),
// completely eliminating the legacy `lt(t,0.04)` 2-frame ghosting bug!
func BuildFirstFrameFilter(width, height int, scaleMode, operationMode string, coverFrames int) string {
	if width <= 0 {
		width = 720
	}
	if height <= 0 {
		height = 1280
	}
	width -= width % 2
	height -= height % 2
	if coverFrames <= 0 {
		coverFrames = 1
	}

	var coverChain string
	switch strings.ToLower(strings.TrimSpace(scaleMode)) {
	case "fill":
		coverChain = fmt.Sprintf("[1:v]scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d,setsar=1,format=yuv420p[cov]", width, height, width, height)
	case "stretch":
		coverChain = fmt.Sprintf("[1:v]scale=%d:%d,setsar=1,format=yuv420p[cov]", width, height)
	default: // "fit"
		coverChain = fmt.Sprintf("[1:v]scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2:black,setsar=1,format=yuv420p[cov]", width, height, width, height)
	}

	if strings.EqualFold(strings.TrimSpace(operationMode), "prepend") {
		return coverChain + ";[cov]setpts=PTS-STARTPTS[covReady];[0:v]setpts=PTS-STARTPTS,format=yuv420p,setsar=1[base];[covReady][base]concat=n=2:v=1:a=0,format=yuv420p[v]"
	}

	enableExpr := "eq(n,0)"
	if coverFrames > 1 {
		enableExpr = fmt.Sprintf("lt(n,%d)", coverFrames)
	}
	return coverChain + fmt.Sprintf(";[0:v]setpts=PTS-STARTPTS,format=yuv420p[base];[base][cov]overlay=0:0:enable='%s':eof_action=repeat:repeatlast=1,format=yuv420p[v]", enableExpr)
}

func (s *Service) ExecuteFirstFrameBatch(ctx context.Context, userID string, req FirstFrameExecuteRequest) (*FirstFrameExecuteResult, error) {
	return s.ExecuteFirstFrameBatchWithProgress(ctx, userID, req, nil)
}

func (s *Service) ExecuteFirstFrameBatchWithProgress(
	ctx context.Context,
	userID string,
	req FirstFrameExecuteRequest,
	onProgress func(progress int, stage, currentItem string, done, total int, logLine string),
) (*FirstFrameExecuteResult, error) {
	userRoot, err := s.sandbox.UserRoot(userID)
	if err != nil {
		return nil, err
	}
	absVidDir, err := s.sandbox.ResolvePath(userID, req.VideoDir, "media")
	if err != nil {
		return nil, err
	}
	absCovDir, err := s.sandbox.ResolvePath(userID, req.CoverDir, "covers")
	if err != nil {
		return nil, err
	}
	absOutDir, err := s.sandbox.ResolveStrictChildPath(userID, req.OutputDir, "first_frame_out")
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(filepath.Clean(absVidDir), filepath.Clean(absOutDir)) {
		return nil, errors.New("输出目录不能与源视频目录相同，以保护原始成片")
	}
	if err := os.MkdirAll(absOutDir, 0o755); err != nil {
		return nil, err
	}

	tc := s.Toolchain()
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" || (mode == "ffmpeg" && !tc.Available) {
		if tc.Available {
			mode = "ffmpeg"
		} else {
			mode = "jianying_draft"
		}
	}
	ratio := defaultText(req.Ratio, "9:16")
	if err := timeline.ValidateRatio(ratio); err != nil {
		return nil, err
	}
	scaleMode := strings.ToLower(strings.TrimSpace(req.ScaleMode))
	if scaleMode != "fill" && scaleMode != "stretch" {
		scaleMode = "fit"
	}
	opMode := strings.ToLower(strings.TrimSpace(req.OperationMode))
	if opMode != "prepend" {
		opMode = "replace"
	}
	coverFrames := req.CoverFrames
	if coverFrames <= 0 {
		coverFrames = 1
	}
	if coverFrames > 30 {
		coverFrames = 30
	}
	useSmartGOP := true
	if req.SmartGOP != nil {
		useSmartGOP = *req.SmartGOP
	}
	wantNVENC := true
	if req.UseNVENC != nil {
		wantNVENC = *req.UseNVENC
	}
	nvencAvailable := mode == "ffmpeg" && tc.Available && wantNVENC && ProbeFFmpegNVENC(tc.FFmpegPath)

	videosByEp, err := scanNumberedFiles(absVidDir, videoExts)
	if err != nil {
		return nil, err
	}
	coversByEp, err := scanNumberedFiles(absCovDir, imageExts)
	if err != nil {
		return nil, err
	}

	var eps []int
	for ep := range videosByEp {
		eps = append(eps, ep)
	}
	sort.Ints(eps)

	encoderUsed := "jianying_draft"
	if mode == "ffmpeg" && tc.Available {
		if nvencAvailable {
			encoderUsed = "h264_nvenc"
		} else {
			encoderUsed = "libx264"
		}
	}

	res := &FirstFrameExecuteResult{
		Mode:          mode,
		ScaleMode:     scaleMode,
		OperationMode: opMode,
		EncoderUsed:   encoderUsed,
	}

	total := len(eps)
	for idx, ep := range eps {
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		vp := videosByEp[ep]
		cp := coversByEp[ep]
		if vp == "" || cp == "" {
			res.SkippedCount++
			continue
		}
		if onProgress != nil {
			pct := int(float64(idx) * 100.0 / math.Max(1, float64(total)))
			onProgress(pct, fmt.Sprintf("正在处理第 %d 集首帧 (%d/%d)", ep, idx+1, total), filepath.Base(vp), idx, total,
				fmt.Sprintf("开始处理 %s + %s (mode=%s, scale=%s, enc=%s)", filepath.Base(vp), filepath.Base(cp), opMode, scaleMode, encoderUsed))
		}

		if mode == "ffmpeg" && tc.Available {
			pm, pErr := ProbeMediaFile(ctx, tc, vp)
			w, h := 720, 1280
			fps := 30.0
			if pErr == nil && pm.Width > 0 && pm.Height > 0 {
				w, h = pm.Width, pm.Height
				if pm.FPSNum > 0 && pm.FPSDen > 0 {
					fps = float64(pm.FPSNum) / float64(pm.FPSDen)
				}
			}
			framesToReplace := coverFrames
			if opMode == "replace" && req.AutoDetectOpeningFrames && framesToReplace == 1 {
				if detected := detectOpeningCoverFrames(ctx, tc.FFmpegPath, vp, fps); detected > 1 {
					framesToReplace = detected
				}
			}

			outMP4 := filepath.Join(absOutDir, filepath.Base(vp))
			tmpMP4 := filepath.Join(absOutDir, ".huahua-ff-"+newHexID(6)+".mp4")
			filter := BuildFirstFrameFilter(w, h, scaleMode, opMode, framesToReplace)

			// Priority 1: Smart GOP lossless head-only re-encode + -c copy remainder!
			usedSmart := false
			if useSmartGOP && opMode == "replace" && strings.EqualFold(filepath.Ext(vp), ".mp4") && pm != nil && pm.DurationSec >= 1.5 {
				if ok := trySmartGOPFirstFrameReplace(ctx, tc, vp, cp, tmpMP4, filter, pm, nvencAvailable); ok {
					usedSmart = true
					res.SmartGOPCount++
				}
			}

			// Priority 2: Full-file exact frame encode (with NVENC -> libx264 automatic fallback)
			if !usedSmart {
				encUsed, runErr := encodeFirstFrameFull(ctx, tc, vp, cp, tmpMP4, filter, fps, opMode == "prepend", nvencAvailable)
				if runErr != nil {
					_ = os.Remove(tmpMP4)
					return nil, fmt.Errorf("第 %d 集 FFmpeg 首帧合成失败: %w", ep, runErr)
				}
				if encUsed != "" {
					res.EncoderUsed = encUsed
				}
			}

			_ = os.Remove(outMP4)
			if err := os.Rename(tmpMP4, outMP4); err != nil {
				_ = os.Remove(tmpMP4)
				return nil, err
			}
			res.CompletedCount++
			res.Outputs = append(res.Outputs, s.sandbox.DisplayPath(userID, outMP4))
			if onProgress != nil {
				modeTag := res.EncoderUsed
				if usedSmart {
					modeTag += " + SmartGOP"
				}
				onProgress(int(float64(idx+1)*100.0/math.Max(1, float64(total))), fmt.Sprintf("第 %d 集完成", ep), filepath.Base(vp), idx+1, total,
					fmt.Sprintf("✓ 完成 %s [%s]", filepath.Base(outMP4), modeTag))
			}
		} else {
			// Lossless Jianying 6.0.1 first-frame cover patch draft
			pmVid, _ := ProbeMediaFile(ctx, tc, vp)
			pmCov, _ := ProbeMediaFile(ctx, tc, cp)
			durFrames := int64(90)
			if pmVid != nil && pmVid.DurationSec > 0 {
				durFrames = int64(math.Max(2, math.Round(pmVid.DurationSec*30.0)))
			}
			draftName := fmt.Sprintf("首帧贴片_第%02d集_%s", ep, strings.TrimSuffix(filepath.Base(vp), filepath.Ext(vp)))
			tl, _ := timeline.NewTimelineWithRationalFPS("ff_"+strconv.Itoa(ep), draftName, ratio, 30, 1)
			_ = tl.AppendLinkedShotBilingual("cov", filepath.Base(cp), timeline.RationalTime{Value: 0, Rate: 30}, timeline.RationalTime{Value: 1, Rate: 30}, "", "", false)
			_ = tl.AppendLinkedShotBilingual("vid", filepath.Base(vp), timeline.RationalTime{Value: 1, Rate: 30}, timeline.RationalTime{Value: durFrames - 1, Rate: 30}, "", "", true)

			assets := map[string]timeline.MediaAssetMeta{}
			if pmCov != nil {
				m := pmCov.ToTimelineMeta()
				m.ID = "cov"
				if s.sandbox.IsServerMode() {
					m.Path = s.sandbox.DisplayPath(userID, m.Path)
				}
				assets["cov"] = m
			}
			if pmVid != nil {
				m := pmVid.ToTimelineMeta()
				m.ID = "vid"
				if s.sandbox.IsServerMode() {
					m.Path = s.sandbox.DisplayPath(userID, m.Path)
				}
				assets["vid"] = m
			}
			for i := range tl.Clips {
				if strings.HasPrefix(tl.Clips[i].ID, "vid_cov") {
					tl.Clips[i].AssetID = "cov"
				} else {
					tl.Clips[i].AssetID = "vid"
				}
			}
			draftDir := filepath.Join(absOutDir, draftName)
			sbRoot := ""
			dispTarget := ""
			if s.sandbox.IsServerMode() {
				if !isStrictChildOfRoot(userRoot, draftDir) {
					return nil, ErrSandboxForbidden
				}
				sbRoot = userRoot
				dispTarget = s.sandbox.DisplayPath(userID, draftDir)
			}
			_, err := timeline.ExportJianyingDraftAtomic(tl, assets, timeline.JianyingExportOptions{
				DraftName:          draftName,
				TargetDir:          draftDir,
				DisplayDraftDir:    dispTarget,
				SandboxRoot:        sbRoot,
				AllowOverwrite:     true,
				AllowWhileRunning:  true,
				CheckJianyingAlive: s.checkJianyingAlive,
			})
			if err != nil {
				return nil, err
			}
			res.CompletedCount++
			res.Outputs = append(res.Outputs, s.sandbox.DisplayPath(userID, draftDir))
		}
	}
	return res, nil
}

// trySmartGOPFirstFrameReplace re-encodes ONLY the opening GOP [0, firstKeyframe) with the cover overlay
// and losslessly stream-copies [firstKeyframe, end) + audio/subtitles via ffconcat, matching original FirstFrameTool!
func trySmartGOPFirstFrameReplace(ctx context.Context, tc FFmpegToolchain, video, cover, outMP4, filter string, pm *ProbedMedia, useNVENC bool) bool {
	if !isRegularFile(tc.FFprobePath) || !isRegularFile(tc.FFmpegPath) {
		return false
	}
	// 1. Inspect stream codec, pix_fmt, b-frames, timescale, r_frame_rate, start_time
	pCtx, pCancel := context.WithTimeout(ctx, 15*time.Second)
	metaOut, err := exec.CommandContext(pCtx, tc.FFprobePath,
		"-v", "error", "-select_streams", "v:0",
		"-show_entries", "stream=index,codec_name,has_b_frames,pix_fmt,sample_aspect_ratio,r_frame_rate,time_base,start_time,field_order",
		"-of", "default=nw=1", video,
	).CombinedOutput()
	pCancel()
	if err != nil {
		return false
	}
	fields := parseKeyValueLines(string(metaOut))
	if fields["codec_name"] != "h264" || fields["index"] != "0" || fields["has_b_frames"] != "0" || fields["pix_fmt"] != "yuv420p" {
		return false
	}
	if fields["sample_aspect_ratio"] != "" && fields["sample_aspect_ratio"] != "1:1" && fields["sample_aspect_ratio"] != "N/A" {
		return false
	}
	if fields["field_order"] != "" && fields["field_order"] != "progressive" && fields["field_order"] != "unknown" {
		return false
	}
	fps := parseRationalRate(fields["r_frame_rate"])
	if fps <= 0 {
		return false
	}
	startSec, err := strconv.ParseFloat(defaultText(fields["start_time"], "0"), 64)
	if err != nil || startSec < 0 || startSec > 0.1 {
		return false
	}
	tbParts := strings.Split(fields["time_base"], "/")
	if len(tbParts) != 2 || tbParts[0] != "1" {
		return false
	}
	timescale, err := strconv.Atoi(tbParts[1])
	if err != nil || timescale <= 0 {
		return false
	}

	// 2. Find first non-zero keyframe timestamp
	kCtx, kCancel := context.WithTimeout(ctx, 20*time.Second)
	keyOut, err := exec.CommandContext(kCtx, tc.FFprobePath,
		"-v", "error", "-select_streams", "v:0",
		"-read_intervals", "%+#400",
		"-skip_frame", "nokey",
		"-show_entries", "frame=pts_time",
		"-of", "csv=p=0", video,
	).CombinedOutput()
	kCancel()
	if err != nil {
		return false
	}
	var cutSec float64
	for _, line := range strings.Split(string(keyOut), "\n") {
		line = strings.TrimSpace(strings.TrimRight(line, ","))
		if v, e := strconv.ParseFloat(line, 64); e == nil && v > startSec+0.4 {
			cutSec = v
			break
		}
	}
	if cutSec <= 0 {
		return false
	}
	headFrames := int(math.Round((cutSec - startSec) * fps))
	headDur := float64(headFrames) / fps
	if headFrames < 5 || headDur < 0.4 || headDur > 12.0 || headDur > pm.DurationSec*0.6 || math.Abs((cutSec-startSec)-headDur) > 0.002 {
		return false
	}

	workDir, err := os.MkdirTemp(filepath.Dir(outMP4), ".huahua-sgop-*")
	if err != nil {
		return false
	}
	defer os.RemoveAll(workDir)

	headMP4 := filepath.Join(workDir, "head.mp4")
	tailMP4 := filepath.Join(workDir, "tail.mp4")
	rateStr := fields["r_frame_rate"]

	// 3. Re-encode ONLY opening GOP [0, headFrames) with cover overlay
	baseHeadArgs := []string{
		"-y", "-hide_banner", "-nostdin", "-loglevel", "error",
		"-i", video,
		"-framerate", rateStr, "-i", cover,
		"-filter_complex", filter,
		"-map", "[v]", "-an",
		"-frames:v", strconv.Itoa(headFrames),
		"-pix_fmt", "yuv420p", "-r", rateStr, "-bf", "0",
		"-video_track_timescale", strconv.Itoa(timescale),
	}
	headOK := false
	if useNVENC {
		nvArgs := append(append([]string{}, baseHeadArgs...), "-c:v", "h264_nvenc", "-preset", "p1", "-cq", "19", "-b:v", "0", headMP4)
		hCtx, hCancel := context.WithTimeout(ctx, 60*time.Second)
		if exec.CommandContext(hCtx, tc.FFmpegPath, nvArgs...).Run() == nil && isRegularFile(headMP4) {
			headOK = true
		}
		hCancel()
	}
	if !headOK {
		cpuArgs := append(append([]string{}, baseHeadArgs...), "-c:v", "libx264", "-preset", "ultrafast", "-crf", "20", headMP4)
		hCtx, hCancel := context.WithTimeout(ctx, 60*time.Second)
		if exec.CommandContext(hCtx, tc.FFmpegPath, cpuArgs...).Run() == nil && isRegularFile(headMP4) {
			headOK = true
		}
		hCancel()
	}
	if !headOK {
		return false
	}

	// 4. Lossless stream-copy tail [cutSec, end)
	tCtx, tCancel := context.WithTimeout(ctx, 90*time.Second)
	tErr := exec.CommandContext(tCtx, tc.FFmpegPath,
		"-y", "-hide_banner", "-nostdin", "-loglevel", "error",
		"-ss", fmt.Sprintf("%.6f", cutSec),
		"-i", video,
		"-map", "0:v:0", "-c", "copy", "-an",
		"-avoid_negative_ts", "make_zero",
		"-video_track_timescale", strconv.Itoa(timescale),
		tailMP4,
	).Run()
	tCancel()
	if tErr != nil || !isRegularFile(tailMP4) {
		return false
	}

	// 5. Lossless concat head + tail with original audio & metadata
	concatFile := filepath.Join(workDir, "join.ffconcat")
	concatContent := fmt.Sprintf("ffconcat version 1.0\nfile 'head.mp4'\nduration %.9f\nfile 'tail.mp4'\n", headDur)
	if err := os.WriteFile(concatFile, []byte(concatContent), 0o644); err != nil {
		return false
	}
	jCtx, jCancel := context.WithTimeout(ctx, 2*time.Minute)
	jErr := exec.CommandContext(jCtx, tc.FFmpegPath,
		"-y", "-hide_banner", "-nostdin", "-loglevel", "error",
		"-itsoffset", fmt.Sprintf("%.6f", startSec),
		"-safe", "0", "-i", concatFile,
		"-i", video,
		"-map", "0:v:0", "-map", "1:a?", "-map", "1:s?",
		"-map_metadata", "1", "-map_chapters", "1",
		"-c", "copy", "-video_track_timescale", strconv.Itoa(timescale),
		"-movflags", "+faststart",
		outMP4,
	).Run()
	jCancel()
	if jErr != nil || !isRegularFile(outMP4) {
		return false
	}

	// 6. Verify output duration & decode splice point cleanly before accepting fast Smart GOP result!
	outProbe, pErr := ProbeMediaFile(ctx, tc, outMP4)
	if pErr != nil || outProbe.Width != pm.Width || outProbe.Height != pm.Height || math.Abs(outProbe.DurationSec-pm.DurationSec) > math.Max(0.12, 2.0/fps) {
		return false
	}
	vCtx, vCancel := context.WithTimeout(ctx, 20*time.Second)
	vErr := exec.CommandContext(vCtx, tc.FFmpegPath,
		"-hide_banner", "-nostdin", "-v", "error", "-xerror",
		"-ss", fmt.Sprintf("%.6f", cutSec+0.001),
		"-i", outMP4, "-t", "0.4", "-an", "-f", "null", "-",
	).Run()
	vCancel()
	return vErr == nil
}

func encodeFirstFrameFull(ctx context.Context, tc FFmpegToolchain, video, cover, outMP4, filter string, fps float64, prependMode, useNVENC bool) (string, error) {
	if fps <= 0 {
		fps = 30.0
	}
	runWithCodec := func(codecName string, codecFlags []string) error {
		args := []string{
			"-hide_banner", "-nostdin", "-loglevel", "error", "-y",
			"-i", video,
			"-framerate", fmt.Sprintf("%.3f", fps), "-i", cover,
		}
		if prependMode {
			args = append(args, "-itsoffset", fmt.Sprintf("%.6f", 1.0/fps), "-i", video)
		}
		args = append(args, "-filter_complex", filter, "-map", "[v]")
		if prependMode {
			args = append(args, "-map", "2:a?", "-map", "2:s?", "-fps_mode", "cfr", "-r", fmt.Sprintf("%.6f", fps))
		} else {
			args = append(args, "-map", "0:a?", "-map", "0:s?", "-fps_mode", "passthrough")
		}
		args = append(args, codecFlags...)
		args = append(args,
			"-pix_fmt", "yuv420p",
			"-c:a", "copy", "-c:s", "copy",
			"-map_metadata", "0", "-map_chapters", "0",
			"-max_muxing_queue_size", "4096",
			"-movflags", "+faststart",
			outMP4,
		)
		// Generous 10-minute timeout (NO 45s trap on long episodes!) while immediately respecting ctx cancellation
		fCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		defer cancel()
		out, err := exec.CommandContext(fCtx, tc.FFmpegPath, args...).CombinedOutput()
		if err != nil {
			return fmt.Errorf("%s 编码失败: %w (%s)", codecName, err, strings.TrimSpace(string(out)))
		}
		return nil
	}

	if useNVENC {
		if err := runWithCodec("h264_nvenc", []string{"-c:v", "h264_nvenc", "-preset", "p1", "-tune", "hq", "-rc", "vbr", "-cq", "19", "-b:v", "0"}); err == nil {
			return "h264_nvenc", nil
		}
		// Safely fall back to libx264 if NVENC fails at runtime
		_ = os.Remove(outMP4)
	}
	if err := runWithCodec("libx264", []string{"-c:v", "libx264", "-preset", "veryfast", "-crf", "20"}); err != nil {
		return "", err
	}
	return "libx264", nil
}

// detectOpeningCoverFrames mirrors original FirstFrameTool DetectOpeningCoverFrames:
// detects if the source video starts with a short multi-frame static cover (2..8 frames).
func detectOpeningCoverFrames(ctx context.Context, ffmpegPath, videoPath string, fps float64) int {
	if fps <= 0 {
		fps = 30
	}
	limit := int(math.Ceil(fps * 0.25))
	if limit < 2 {
		limit = 2
	}
	if limit > 8 {
		limit = 8
	}
	const pixels = 128 * 72 * 3
	fCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(fCtx, ffmpegPath,
		"-hide_banner", "-nostdin", "-loglevel", "error",
		"-i", videoPath,
		"-vf", "scale=128:72,format=rgb24",
		"-frames:v", strconv.Itoa(limit+1),
		"-fps_mode", "passthrough",
		"-f", "rawvideo", "pipe:1",
	).Output()
	if err != nil || len(out) < pixels*2 {
		return 1
	}
	frames := len(out) / pixels
	for f := 1; f < frames; f++ {
		var diffSum int64
		changed := 0
		baseOff := f * pixels
		for p := 0; p < pixels; p++ {
			d := int(out[p]) - int(out[baseOff+p])
			if d < 0 {
				d = -d
			}
			diffSum += int64(d)
			if d > 8 {
				changed++
			}
		}
		if float64(diffSum)/float64(pixels) > 1.0 || float64(changed)/float64(pixels) > 0.01 {
			return f
		}
	}
	return 1
}

func parseKeyValueLines(text string) map[string]string {
	out := make(map[string]string)
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		idx := strings.Index(line, "=")
		if idx > 0 {
			k := strings.TrimSpace(line[:idx])
			v := strings.TrimSpace(line[idx+1:])
			if _, exists := out[k]; !exists {
				out[k] = v
			}
		}
	}
	return out
}

func parseRationalRate(s string) float64 {
	parts := strings.Split(strings.TrimSpace(s), "/")
	if len(parts) == 2 {
		n, err1 := strconv.ParseFloat(parts[0], 64)
		d, err2 := strconv.ParseFloat(parts[1], 64)
		if err1 == nil && err2 == nil && d > 0 {
			return n / d
		}
	}
	v, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return v
}

func scanNumberedFiles(absDir string, allowedExts map[string]bool) (map[int]string, error) {
	out := make(map[int]string)
	entries, err := os.ReadDir(absDir)
	if err != nil {
		if os.IsNotExist(err) {
			return out, nil
		}
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && allowedExts[strings.ToLower(filepath.Ext(e.Name()))] {
			names = append(names, e.Name())
		}
	}
	names = SortChapterStrings(names)
	for idx, nm := range names {
		ep, ok := ParseEpisodeNumber(nm)
		if !ok {
			ep = idx + 1
		}
		if _, exists := out[ep]; !exists {
			out[ep] = filepath.Join(absDir, nm)
		}
	}
	return out, nil
}

// ============================================================================
// 10. 视频黑边检测器 (video-border-detector) · 6 点位 split=6 精确纯黑检测 +
//     Fail-Closed 超时/错误强拦 + 真实抽帧对比 JPG 预览 + 可下载 HTML 检测报告
// ============================================================================

type VideoBorderScanRequest struct {
	TargetPath            string  `json:"targetPath"` // file or directory
	SampleIntervalSeconds float64 `json:"sampleIntervalSeconds"`
	BlackThreshold        int     `json:"blackThreshold"`
	PureBlackThreshold    int     `json:"pureBlackThreshold,omitempty"` // default 18 (rejects dark scenes/clothing!)
	MinimumBorderPixels   int     `json:"minimumBorderPixels"`
	MinimumBorderFraction float64 `json:"minimumBorderFraction"`
	GeneratePreviews      *bool   `json:"generatePreviews,omitempty"` // default true when border found
	TimeoutSeconds        int     `json:"timeoutSeconds,omitempty"`   // default 120s (fail-closed on timeout!)
}

type VideoBorderIncident struct {
	StartSeconds  float64 `json:"startSeconds"`
	EndSeconds    float64 `json:"endSeconds"`
	DurationSec   float64 `json:"durationSec"`
	TimeRangeText string  `json:"timeRangeText"`
	LeftPixels    int     `json:"leftPixels"`
	RightPixels   int     `json:"rightPixels"`
	TopPixels     int     `json:"topPixels"`
	BottomPixels  int     `json:"bottomPixels"`
	Sides         string  `json:"sides,omitempty"`
	Shape         string  `json:"shape"` // 上下黑边 | 左右黑边 | 四边黑框 | 单侧黑边 | 不对称黑边
	Kind          string  `json:"kind"`  // 全程黑边 | 局部黑边
	PreviewID     string  `json:"previewId,omitempty"`
	PreviewURL    string  `json:"previewUrl,omitempty"`
	PreviewPath   string  `json:"previewPath,omitempty"`
}

type VideoBorderScanResult struct {
	FileName             string                `json:"fileName"`
	DisplayPath          string                `json:"displayPath"`
	EpisodeNumber        int                   `json:"episodeNumber"`
	Width                int                   `json:"width"`
	Height               int                   `json:"height"`
	DurationSeconds      float64               `json:"durationSeconds"`
	SampleCount          int                   `json:"sampleCount"`
	FullBlackSampleCount int                   `json:"fullBlackSampleCount"`
	Status               string                `json:"status"`              // "通过" | "发现黑边" | "读取失败"
	ErrorCode            string                `json:"errorCode,omitempty"` // "" | "timeout" | "ffmpeg_error" | "probe_error"
	Error                string                `json:"error,omitempty"`
	Summary              string                `json:"summary"`
	DetectionMode        string                `json:"detectionMode,omitempty"` // "split6_pure_black" | "header_only"
	Incidents            []VideoBorderIncident `json:"incidents"`
	PreviewURLs          []string              `json:"previewUrls,omitempty"`
	FromCache            bool                  `json:"fromCache"`
	ScannedAt            string                `json:"scannedAt,omitempty"`
}

type borderArtifactEntry struct {
	OwnerUserID string
	AbsPath     string
	ContentType string
	FileName    string
}

var (
	borderArtMu sync.Mutex
	borderArts  = make(map[string]borderArtifactEntry)

	reFFCropLine  = regexp.MustCompile(`x1:(-?\d+)\s+x2:(-?\d+)\s+y1:(-?\d+)\s+y2:(-?\d+).*?\bt:(-?\d+(?:\.\d+)?)`)
	reFFBlackFull = regexp.MustCompile(`blackframe(?:@full)?.*?\bpblack:(\d+).*?\bt:(-?\d+(?:\.\d+)?)`)
	reFFBlackEdge = regexp.MustCompile(`blackframe@(left|right|top|bottom).*?\bpblack:(\d+).*?\bt:(-?\d+(?:\.\d+)?)`)
)

func registerBorderArtifact(userID, absPath, contentType, fileName string) string {
	id := "ba_" + newHexID(8)
	borderArtMu.Lock()
	if len(borderArts) > 500 {
		// Evict arbitrary old entries to bound memory
		for k := range borderArts {
			delete(borderArts, k)
			if len(borderArts) <= 300 {
				break
			}
		}
	}
	borderArts[id] = borderArtifactEntry{
		OwnerUserID: userID,
		AbsPath:     absPath,
		ContentType: contentType,
		FileName:    fileName,
	}
	borderArtMu.Unlock()
	return id
}

func (s *Service) LookupBorderArtifact(userID, id string) (absPath, contentType, fileName string, err error) {
	borderArtMu.Lock()
	ent, ok := borderArts[strings.TrimSpace(id)]
	borderArtMu.Unlock()
	if !ok {
		return "", "", "", ErrProjectNotFound
	}
	if ent.OwnerUserID != userID {
		return "", "", "", ErrProjectForbidden
	}
	if !isRegularFile(ent.AbsPath) {
		return "", "", "", ErrProjectNotFound
	}
	return ent.AbsPath, ent.ContentType, ent.FileName, nil
}

// BuildSplit6BorderFilter constructs the exact 6-way split=6 FFmpeg filtergraph (full + cropdetect + 4 pure-black edge strips)
// matching original VideoBorderDetectorEngine.cs so dark scenery/clothing is never false-positived as black bars!
func BuildSplit6BorderFilter(interval float64, blackThresh, pureThresh int, minFrac float64) string {
	fps := 1.0 / math.Max(0.1, interval)
	edgeFrac := math.Max(0.01, math.Min(0.25, minFrac))
	if blackThresh < 0 || blackThresh > 255 {
		blackThresh = 24
	}
	if pureThresh < 0 || pureThresh > 255 {
		pureThresh = 18
	}
	return fmt.Sprintf(
		"[0:v]fps=%.6f,split=6[c][f][l][r][t][b];"+
			"[c]cropdetect=limit=%d:round=2:reset=1[crop];"+
			"[f]blackframe@full=amount=98:threshold=%d[full];"+
			"[l]crop=max(1\\,floor(iw*%.6f)):ih:0:0,blackframe@left=amount=98:threshold=%d[left];"+
			"[r]crop=max(1\\,floor(iw*%.6f)):ih:iw-ow:0,blackframe@right=amount=98:threshold=%d[right];"+
			"[t]crop=iw:max(1\\,floor(ih*%.6f)):0:0,blackframe@top=amount=98:threshold=%d[top];"+
			"[b]crop=iw:max(1\\,floor(ih*%.6f)):0:ih-oh,blackframe@bottom=amount=98:threshold=%d[bottom]",
		fps, blackThresh, blackThresh,
		edgeFrac, pureThresh,
		edgeFrac, pureThresh,
		edgeFrac, pureThresh,
		edgeFrac, pureThresh,
	)
}

func (s *Service) ScanVideoBorders(ctx context.Context, userID string, req VideoBorderScanRequest) ([]*VideoBorderScanResult, error) {
	return s.ScanVideoBordersWithProgress(ctx, userID, req, nil)
}

func (s *Service) ScanVideoBordersWithProgress(
	ctx context.Context,
	userID string,
	req VideoBorderScanRequest,
	onProgress func(progress int, stage, currentItem string, done, total int, logLine string),
) ([]*VideoBorderScanResult, error) {
	absTarget, err := s.sandbox.ResolvePath(userID, req.TargetPath, "media")
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(absTarget)
	if err != nil {
		return nil, fmt.Errorf("待检测路径不存在: %w", err)
	}

	interval := req.SampleIntervalSeconds
	if interval <= 0 {
		interval = 0.4
	}
	if interval < 0.1 {
		interval = 0.1
	}
	if interval > 5.0 {
		interval = 5.0
	}
	blackThresh := req.BlackThreshold
	if blackThresh <= 0 || blackThresh > 255 {
		blackThresh = 24
	}
	pureThresh := req.PureBlackThreshold
	if pureThresh <= 0 || pureThresh > 255 {
		pureThresh = 18
	}
	minPx := req.MinimumBorderPixels
	if minPx <= 0 {
		minPx = 5
	}
	minFrac := req.MinimumBorderFraction
	if minFrac <= 0 || minFrac > 0.3 {
		minFrac = 0.01
	}
	genPrev := true
	if req.GeneratePreviews != nil {
		genPrev = *req.GeneratePreviews
	}
	timeoutSec := req.TimeoutSeconds
	if timeoutSec <= 0 {
		timeoutSec = 120
	}

	var files []string
	if info.IsDir() {
		entries, rErr := os.ReadDir(absTarget)
		if rErr != nil {
			return nil, rErr
		}
		var names []string
		for _, e := range entries {
			if !e.IsDir() && videoExts[strings.ToLower(filepath.Ext(e.Name()))] {
				names = append(names, e.Name())
			}
		}
		names = SortChapterStrings(names)
		for _, nm := range names {
			files = append(files, filepath.Join(absTarget, nm))
		}
	} else {
		if !videoExts[strings.ToLower(filepath.Ext(absTarget))] {
			return nil, errors.New("所选文件不是受支持的视频文件")
		}
		files = []string{absTarget}
	}
	if len(files) == 0 {
		return []*VideoBorderScanResult{}, nil
	}

	var results []*VideoBorderScanResult
	for idx, f := range files {
		if ctx.Err() != nil {
			return results, ctx.Err()
		}
		if onProgress != nil {
			pct := int(float64(idx) * 100.0 / math.Max(1, float64(len(files))))
			onProgress(pct, fmt.Sprintf("正在执行 6 点位纯黑扫描 (%d/%d)", idx+1, len(files)), filepath.Base(f), idx, len(files),
				"扫描 "+filepath.Base(f))
		}
		res := s.scanSingleVideoBorder(ctx, userID, f, interval, blackThresh, pureThresh, minPx, minFrac, genPrev, time.Duration(timeoutSec)*time.Second)
		results = append(results, res)
	}
	if onProgress != nil {
		onProgress(100, "黑边扫描完成", "", len(files), len(files), fmt.Sprintf("共完成 %d 个视频的 6 点位黑边核验", len(results)))
	}
	return results, nil
}

func (s *Service) scanSingleVideoBorder(
	ctx context.Context,
	userID, absFile string,
	interval float64,
	blackThresh, pureThresh, minPx int,
	minFrac float64,
	genPreviews bool,
	timeout time.Duration,
) *VideoBorderScanResult {
	nowStr := time.Now().Format("2006-01-02 15:04:05")
	st, err := os.Stat(absFile)
	ep, _ := ParseEpisodeNumber(absFile)
	disp := s.sandbox.DisplayPath(userID, absFile)
	if err != nil {
		return &VideoBorderScanResult{
			FileName: filepath.Base(absFile), DisplayPath: disp, Status: "读取失败",
			ErrorCode: "stat_error", Error: err.Error(), Summary: err.Error(), ScannedAt: nowStr,
		}
	}

	cacheKey := fmt.Sprintf("v2|%s|%d|%d|%.2f|%d|%d|%d|%.3f", absFile, st.Size(), st.ModTime().UnixNano(), interval, blackThresh, pureThresh, minPx, minFrac)
	s.mu.Lock()
	if cached, ok := s.borderCache[cacheKey]; ok {
		cp := *cached
		cp.DisplayPath = disp
		cp.FromCache = true
		s.mu.Unlock()
		return &cp
	}
	s.mu.Unlock()

	tc := s.Toolchain()
	pm, pErr := ProbeMediaFile(ctx, tc, absFile)
	if pErr != nil {
		return &VideoBorderScanResult{
			FileName: filepath.Base(absFile), DisplayPath: disp, EpisodeNumber: ep,
			Status: "读取失败", ErrorCode: "probe_error", Error: pErr.Error(), Summary: pErr.Error(), ScannedAt: nowStr,
		}
	}

	if !tc.Available {
		return &VideoBorderScanResult{
			FileName: pm.Name, DisplayPath: disp, EpisodeNumber: ep,
			Width: pm.Width, Height: pm.Height, DurationSeconds: pm.DurationSec,
			Status: "通过", DetectionMode: "header_only",
			Summary:   "基础头校验完成（当前环境未挂载 FFmpeg，跳过像素级帧采样）",
			Incidents: []VideoBorderIncident{}, ScannedAt: nowStr,
		}
	}

	filter := BuildSplit6BorderFilter(interval, blackThresh, pureThresh, minFrac)
	fCtx, cancel := context.WithTimeout(ctx, timeout)
	cmd := exec.CommandContext(fCtx, tc.FFmpegPath,
		"-nostdin", "-hide_banner", "-loglevel", "info",
		"-i", absFile,
		"-filter_complex", filter,
		"-map", "[crop]", "-map", "[full]",
		"-map", "[left]", "-map", "[right]", "-map", "[top]", "-map", "[bottom]",
		"-an", "-sn", "-dn", "-f", "null", "-",
	)
	rawBytes, runErr := cmd.CombinedOutput()
	fCtxErr := fCtx.Err()
	cancel()

	// FAIL-CLOSED: Timeout or non-zero FFmpeg exit MUST report "读取失败" (NEVER falsely pass as "通过"!)
	if errors.Is(fCtxErr, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		msg := fmt.Sprintf("黑边检测超时（超过 %v），已按安全策略拦截放行，请检查视频完整性或增大超时阈值", timeout)
		return &VideoBorderScanResult{
			FileName: pm.Name, DisplayPath: disp, EpisodeNumber: ep,
			Width: pm.Width, Height: pm.Height, DurationSeconds: pm.DurationSec,
			Status: "读取失败", ErrorCode: "timeout", Error: msg, Summary: msg,
			DetectionMode: "split6_pure_black", Incidents: []VideoBorderIncident{}, ScannedAt: nowStr,
		}
	}
	if errors.Is(fCtxErr, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
		msg := "黑边检测已取消（未完成全片校验）"
		return &VideoBorderScanResult{
			FileName: pm.Name, DisplayPath: disp, EpisodeNumber: ep,
			Width: pm.Width, Height: pm.Height, DurationSeconds: pm.DurationSec,
			Status: "读取失败", ErrorCode: "cancelled", Error: msg, Summary: msg,
			DetectionMode: "split6_pure_black", Incidents: []VideoBorderIncident{}, ScannedAt: nowStr,
		}
	}
	if runErr != nil {
		lastLine := lastNonEmptyLine(string(rawBytes))
		msg := fmt.Sprintf("FFmpeg 6 点位黑边检测异常退出 (%v): %s", runErr, lastLine)
		return &VideoBorderScanResult{
			FileName: pm.Name, DisplayPath: disp, EpisodeNumber: ep,
			Width: pm.Width, Height: pm.Height, DurationSeconds: pm.DurationSec,
			Status: "读取失败", ErrorCode: "ffmpeg_error", Error: msg, Summary: msg,
			DetectionMode: "split6_pure_black", Incidents: []VideoBorderIncident{}, ScannedAt: nowStr,
		}
	}

	incidents, fullBlackCount, sampleCount := AnalyzeBorderSamples(pm.Width, pm.Height, interval, pm.DurationSec, minPx, minFrac, string(rawBytes))

	// Extract real frame-comparison JPG previews with highlighted border indicator boxes for detected incidents!
	var previewURLs []string
	if genPreviews && len(incidents) > 0 {
		if userRoot, uErr := s.sandbox.UserRoot(userID); uErr == nil {
			prevDir := filepath.Join(userRoot, ".huahua-border-previews")
			_ = os.MkdirAll(prevDir, 0o755)
			maxPrev := len(incidents)
			if maxPrev > 4 {
				maxPrev = 4
			}
			for i := 0; i < maxPrev; i++ {
				inc := &incidents[i]
				midSec := (inc.StartSeconds + inc.EndSeconds) / 2.0
				prevName := fmt.Sprintf("border_%s_%d.jpg", newHexID(5), i+1)
				prevPath := filepath.Join(prevDir, prevName)
				if err := extractBorderComparisonJPG(ctx, tc.FFmpegPath, absFile, midSec, pm.Width, pm.Height, *inc, prevPath); err == nil {
					artID := registerBorderArtifact(userID, prevPath, "image/jpeg", prevName)
					inc.PreviewID = artID
					inc.PreviewURL = "/api/v1/editing/border-detector/preview?id=" + artID
					inc.PreviewPath = s.sandbox.DisplayPath(userID, prevPath)
					previewURLs = append(previewURLs, inc.PreviewURL)
				}
			}
		}
	}

	out := &VideoBorderScanResult{
		FileName:             pm.Name,
		DisplayPath:          disp,
		EpisodeNumber:        ep,
		Width:                pm.Width,
		Height:               pm.Height,
		DurationSeconds:      pm.DurationSec,
		SampleCount:          sampleCount,
		FullBlackSampleCount: fullBlackCount,
		DetectionMode:        "split6_pure_black",
		Incidents:            incidents,
		PreviewURLs:          previewURLs,
		ScannedAt:            nowStr,
	}
	if len(incidents) > 0 {
		out.Status = "发现黑边"
		var parts []string
		for idx, inc := range incidents {
			if idx >= 3 {
				break
			}
			parts = append(parts, fmt.Sprintf("%s·%s %s (上%d/下%d/左%d/右%dpx)",
				inc.Kind, inc.Shape, inc.TimeRangeText, inc.TopPixels, inc.BottomPixels, inc.LeftPixels, inc.RightPixels))
		}
		out.Summary = strings.Join(parts, "；")
	} else {
		out.Status = "通过"
		if fullBlackCount > 0 {
			out.Summary = fmt.Sprintf("未发现纯黑边框；检测到整屏黑场过渡 %d 帧（已排除暗场误报）", fullBlackCount)
		} else {
			out.Summary = "6 点位纯黑核验通过，四边铺满零黑边"
		}
	}

	// Only cache successful verified results (never cache transient errors/timeouts!)
	s.mu.Lock()
	s.borderCache[cacheKey] = out
	s.mu.Unlock()
	return out
}

func extractBorderComparisonJPG(ctx context.Context, ffmpegPath, videoPath string, atSec float64, w, h int, inc VideoBorderIncident, outJPG string) error {
	// Draw crisp red boundary overlay boxes marking the exact detected black bars, then scale to <=960px wide
	var filters []string
	if inc.TopPixels > 0 {
		filters = append(filters, fmt.Sprintf("drawbox=x=0:y=0:w=%d:h=%d:color=red@0.45:t=fill", w, inc.TopPixels))
	}
	if inc.BottomPixels > 0 {
		filters = append(filters, fmt.Sprintf("drawbox=x=0:y=%d:w=%d:h=%d:color=red@0.45:t=fill", maxInt(0, h-inc.BottomPixels), w, inc.BottomPixels))
	}
	if inc.LeftPixels > 0 {
		filters = append(filters, fmt.Sprintf("drawbox=x=0:y=0:w=%d:h=%d:color=red@0.45:t=fill", inc.LeftPixels, h))
	}
	if inc.RightPixels > 0 {
		filters = append(filters, fmt.Sprintf("drawbox=x=%d:y=0:w=%d:h=%d:color=red@0.45:t=fill", maxInt(0, w-inc.RightPixels), inc.RightPixels, h))
	}
	filters = append(filters, "scale='min(960,iw)':-2")

	fCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	cmd := exec.CommandContext(fCtx, ffmpegPath,
		"-hide_banner", "-nostdin", "-loglevel", "error", "-y",
		"-ss", fmt.Sprintf("%.3f", math.Max(0, atSec)),
		"-i", videoPath,
		"-map", "0:v:0", "-frames:v", "1",
		"-vf", strings.Join(filters, ","),
		"-q:v", "3",
		outJPG,
	)
	if err := cmd.Run(); err != nil || !isRegularFile(outJPG) {
		return fmt.Errorf("抽帧生成黑边对比图失败: %v", err)
	}
	return nil
}

// GenerateVideoBorderHTMLReport generates a self-contained interactive HTML report (with embedded comparison JPGs)
// matching original VideoBorderReportWriter.cs and saves it to `<userRoot>/reports/`.
func (s *Service) GenerateVideoBorderHTMLReport(userID, scanTarget string, results []*VideoBorderScanResult) (reportID, reportURL, displayPath string, err error) {
	if len(results) == 0 {
		return "", "", "", errors.New("没有可导出的黑边检测结果")
	}
	userRoot, err := s.sandbox.UserRoot(userID)
	if err != nil {
		return "", "", "", err
	}
	repDir := filepath.Join(userRoot, "reports")
	if err := os.MkdirAll(repDir, 0o755); err != nil {
		return "", "", "", err
	}

	var hitCnt, passCnt, failCnt int
	var rowsHTML strings.Builder
	for _, item := range results {
		if item == nil {
			continue
		}
		statusCls := "passed"
		if item.Status == "读取失败" || item.Error != "" {
			statusCls = "failed"
			failCnt++
		} else if len(item.Incidents) > 0 || item.Status == "发现黑边" {
			statusCls = "error"
			hitCnt++
		} else {
			passCnt++
		}
		epLabel := "未识别集数"
		if item.EpisodeNumber > 0 {
			epLabel = fmt.Sprintf("第%d集", item.EpisodeNumber)
		}
		searchText := strings.ToLower(epLabel + " " + item.FileName + " " + item.Summary)
		fmt.Fprintf(&rowsHTML, `<article class="result %s" data-status="%s" data-search="%s">`,
			statusCls, statusCls, html.EscapeString(searchText))
		fmt.Fprintf(&rowsHTML, `<div class="result-head"><div><span class="episode">%s</span><h2>%s</h2><p class="path">%s</p></div><span class="badge %s">%s</span></div>`,
			html.EscapeString(epLabel), html.EscapeString(item.FileName), html.EscapeString(item.DisplayPath), statusCls, html.EscapeString(item.Status))
		fmt.Fprintf(&rowsHTML, `<div class="facts"><span>画面 <b>%d×%d</b></span><span>时长 <b>%.1fs</b></span><span>抽样 <b>%d</b></span><span>整屏黑场 <b>%d</b></span></div>`,
			item.Width, item.Height, item.DurationSeconds, item.SampleCount, item.FullBlackSampleCount)

		if statusCls == "failed" {
			fmt.Fprintf(&rowsHTML, `<div class="message failed">%s</div>`, html.EscapeString(defaultText(item.Error, item.Summary)))
		} else if statusCls == "passed" {
			fmt.Fprintf(&rowsHTML, `<div class="message passed">%s</div>`, html.EscapeString(item.Summary))
		} else {
			rowsHTML.WriteString(`<div class="issues">`)
			for _, inc := range item.Incidents {
				fmt.Fprintf(&rowsHTML, `<section class="issue"><div class="issue-text"><div><span class="type">%s</span><b>%s</b></div><p class="time">%s <small>持续 %.1fs</small></p><p>黑边厚度：上 %dpx / 下 %dpx / 左 %dpx / 右 %dpx</p></div>`,
					html.EscapeString(inc.Kind), html.EscapeString(inc.Shape), html.EscapeString(inc.TimeRangeText), inc.DurationSec,
					inc.TopPixels, inc.BottomPixels, inc.LeftPixels, inc.RightPixels)
				if inc.PreviewID != "" {
					if absJPG, _, _, lErr := s.LookupBorderArtifact(userID, inc.PreviewID); lErr == nil {
						if jb, rErr := os.ReadFile(absJPG); rErr == nil {
							fmt.Fprintf(&rowsHTML, `<img class="preview" src="data:image/jpeg;base64,%s" alt="黑边对比帧"/>`, base64.StdEncoding.EncodeToString(jb))
						}
					}
				}
				rowsHTML.WriteString(`</section>`)
			}
			rowsHTML.WriteString(`</div>`)
		}
		rowsHTML.WriteString(`</article>`)
	}

	doc := fmt.Sprintf(`<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>视频黑边检测报告</title>
<style>:root{--ink:#142a46;--muted:#7386a2;--blue:#176bff;--line:#e0e7f2;--soft:#f6f8fc;--green:#00a95c;--red:#e5484d}*{box-sizing:border-box}body{margin:0;background:var(--soft);color:var(--ink);font:14px/1.55 "Microsoft YaHei UI","Microsoft YaHei",sans-serif}.top{background:#fff;border-bottom:1px solid var(--line);padding:24px 32px}.wrap{max-width:1180px;margin:24px auto;padding:0 24px 50px}.summary{display:grid;grid-template-columns:repeat(4,1fr);gap:14px;margin-bottom:18px}.card{background:#fff;border:1px solid var(--line);border-radius:10px;padding:16px 20px}.card strong{font-size:28px;display:block}.card.red strong{color:var(--red)}.card.green strong{color:var(--green)}.toolbar{display:flex;gap:12px;margin-bottom:16px}.toolbar input,.toolbar select{height:40px;border:1px solid var(--line);border-radius:8px;padding:0 12px;background:#fff}.toolbar input{flex:1}.result{background:#fff;border:1px solid var(--line);border-left:4px solid var(--line);border-radius:10px;padding:18px;margin-bottom:14px}.result.error{border-left-color:var(--red)}.result.passed{border-left-color:var(--green)}.result.failed{border-left-color:#94a3b8}.result-head{display:flex;justify-content:space-between;gap:16px}.result h2{display:inline;margin:0 0 0 8px;font-size:17px}.episode{color:var(--blue);font-weight:700}.path{color:var(--muted);margin:4px 0 0;font-size:12px;word-break:break-all}.badge{padding:4px 12px;border-radius:14px;font-weight:700;height:28px}.badge.error{color:var(--red);background:#fff0f0}.badge.passed{color:var(--green);background:#eaf9f0}.badge.failed{color:#475569;background:#f1f5f9}.facts{display:flex;gap:20px;color:var(--muted);padding:10px 0;border-bottom:1px solid var(--line)}.facts b{color:var(--ink)}.message{margin-top:12px;padding:10px 14px;border-radius:8px}.message.passed{background:#effbf4;color:#087c47}.message.failed{background:#fff5f5;color:#b4232b}.issue{display:flex;justify-content:space-between;align-items:center;gap:16px;padding:12px 0;border-bottom:1px solid var(--line)}.issue:last-child{border-bottom:0}.type{background:#fff7e6;color:#b45309;padding:2px 8px;border-radius:10px;margin-right:8px}.time{color:var(--red);font-weight:700;margin:8px 0 4px}.preview{max-width:260px;max-height:180px;border-radius:6px;border:1px solid var(--line)}</style></head>
<body><header class="top"><h1>视频黑边检测报告（6 点位纯黑核验）</h1><p style="color:#7386a2;margin:4px 0 0">扫描位置：%s　生成时间：%s</p></header>
<main class="wrap"><section class="summary"><div class="card"><strong>%d</strong><span>检测视频</span></div><div class="card red"><strong>%d</strong><span>发现黑边</span></div><div class="card green"><strong>%d</strong><span>检测通过</span></div><div class="card"><strong>%d</strong><span>读取失败</span></div></section>
<div class="toolbar"><input id="q" placeholder="搜索集数、文件名或问题…"><select id="f"><option value="all">全部结果</option><option value="error">仅看发现黑边</option><option value="passed">仅看通过</option><option value="failed">仅看读取失败</option></select></div>
<div id="rows">%s</div></main>
<script>const q=document.querySelector('#q'),f=document.querySelector('#f'),rows=[...document.querySelectorAll('.result')];function apply(){const s=q.value.trim().toLowerCase(),v=f.value;rows.forEach(r=>{r.style.display=(!s||r.dataset.search.includes(s))&&(v==='all'||r.dataset.status===v)?'block':'none'});}q.addEventListener('input',apply);f.addEventListener('change',apply);</script></body></html>`,
		html.EscapeString(defaultText(scanTarget, "未记录")),
		time.Now().Format("2006-01-02 15:04:05"),
		len(results), hitCnt, passCnt, failCnt,
		rowsHTML.String(),
	)

	fileName := fmt.Sprintf("视频黑边检测报告_%s_%s.html", time.Now().Format("20060102_150405"), newHexID(3))
	absReport := filepath.Join(repDir, fileName)
	if err := writeAtomicFile(absReport, []byte(doc)); err != nil {
		return "", "", "", err
	}
	reportID = registerBorderArtifact(userID, absReport, "text/html; charset=utf-8", fileName)
	reportURL = "/api/v1/editing/border-detector/report?id=" + reportID
	displayPath = s.sandbox.DisplayPath(userID, absReport)
	return reportID, reportURL, displayPath, nil
}

// AnalyzeBorderSamples parses FFmpeg split=6 cropdetect + blackframe(@full + @left/@right/@top/@bottom) logs
// into structured VideoBorderIncidents. When split=6 pure-black edge logs are present, an edge is ONLY accepted
// if at least 98% of that edge strip is confirmed pure black (eliminating dark-scene false positives!).
func AnalyzeBorderSamples(width, height int, interval, durationSec float64, minPixels int, minFraction float64, ffmpegLog string) ([]VideoBorderIncident, int, int) {
	if width <= 0 {
		width = 1080
	}
	if height <= 0 {
		height = 1920
	}
	sampleCount := int(math.Max(1, math.Ceil(durationSec/interval)))

	var fullBlackTimes []float64
	edgeTimes := map[string][]float64{
		"left": {}, "right": {}, "top": {}, "bottom": {},
	}
	hasEdgeStreamLogs := strings.Contains(ffmpegLog, "blackframe@")
	for _, m := range reFFBlackEdge.FindAllStringSubmatch(ffmpegLog, -1) {
		edge := strings.ToLower(m[1])
		pct, _ := strconv.Atoi(m[2])
		tm, _ := strconv.ParseFloat(m[3], 64)
		if pct >= 98 {
			edgeTimes[edge] = append(edgeTimes[edge], tm)
		}
	}
	for _, line := range strings.Split(ffmpegLog, "\n") {
		if strings.Contains(line, "blackframe@left") || strings.Contains(line, "blackframe@right") ||
			strings.Contains(line, "blackframe@top") || strings.Contains(line, "blackframe@bottom") {
			continue
		}
		if m := reFFBlackFull.FindStringSubmatch(line); m != nil {
			pct, _ := strconv.Atoi(m[1])
			tm, _ := strconv.ParseFloat(m[2], 64)
			if pct >= 98 {
				fullBlackTimes = append(fullBlackTimes, tm)
			}
		}
	}

	isPureEdgeAt := func(edge string, tm float64) bool {
		if !hasEdgeStreamLogs {
			return true
		}
		tol := math.Max(0.05, interval*0.45)
		for _, et := range edgeTimes[edge] {
			if math.Abs(et-tm) <= tol {
				return true
			}
		}
		return false
	}

	minHoriz := int(math.Max(float64(maxInt(1, minPixels)), math.Floor(float64(width)*math.Max(0, minFraction))))
	minVert := int(math.Max(float64(maxInt(1, minPixels)), math.Floor(float64(height)*math.Max(0, minFraction))))

	type rawSample struct {
		t                        float64
		left, right, top, bottom int
		mask                     string
	}
	var borderSamples []rawSample

	for _, m := range reFFCropLine.FindAllStringSubmatch(ffmpegLog, -1) {
		x1, _ := strconv.Atoi(m[1])
		x2, _ := strconv.Atoi(m[2])
		y1, _ := strconv.Atoi(m[3])
		y2, _ := strconv.Atoi(m[4])
		tm, _ := strconv.ParseFloat(m[5], 64)
		if x2 < x1 || y2 < y1 {
			continue
		}
		// Skip full-black frames so fade-to-black transitions aren't misreported as letterbox borders!
		isBlack := false
		for _, bt := range fullBlackTimes {
			if math.Abs(bt-tm) <= math.Max(0.05, interval*0.45) {
				isBlack = true
				break
			}
		}
		if isBlack {
			continue
		}

		l := maxInt(0, x1)
		r := maxInt(0, width-1-x2)
		tp := maxInt(0, y1)
		bt := maxInt(0, height-1-y2)
		if l < minHoriz {
			l = 0
		}
		if r < minHoriz {
			r = 0
		}
		if tp < minVert {
			tp = 0
		}
		if bt < minVert {
			bt = 0
		}
		// Enforce 6-way split pure-black verification per side to eliminate dark-scene false positives!
		if l > 0 && !isPureEdgeAt("left", tm) {
			l = 0
		}
		if r > 0 && !isPureEdgeAt("right", tm) {
			r = 0
		}
		if tp > 0 && !isPureEdgeAt("top", tm) {
			tp = 0
		}
		if bt > 0 && !isPureEdgeAt("bottom", tm) {
			bt = 0
		}
		if float64(l+r) >= float64(width)*0.9 || float64(tp+bt) >= float64(height)*0.9 {
			continue
		}

		mask := ""
		if l > 0 {
			mask += "L"
		}
		if r > 0 {
			mask += "R"
		}
		if tp > 0 {
			mask += "T"
		}
		if bt > 0 {
			mask += "B"
		}
		if mask != "" {
			borderSamples = append(borderSamples, rawSample{t: tm, left: l, right: r, top: tp, bottom: bt, mask: mask})
		}
	}

	if len(borderSamples) == 0 {
		return []VideoBorderIncident{}, len(fullBlackTimes), sampleCount
	}

	// Merge contiguous samples with same mask into incidents
	var incidents []VideoBorderIncident
	cur := VideoBorderIncident{
		StartSeconds: borderSamples[0].t,
		EndSeconds:   math.Min(durationSec, borderSamples[0].t+interval),
		LeftPixels:   borderSamples[0].left,
		RightPixels:  borderSamples[0].right,
		TopPixels:    borderSamples[0].top,
		BottomPixels: borderSamples[0].bottom,
	}
	curMask := borderSamples[0].mask
	curHits := 1

	for i := 1; i < len(borderSamples); i++ {
		sm := borderSamples[i]
		if sm.mask == curMask && sm.t <= cur.EndSeconds+interval*1.65 {
			cur.EndSeconds = math.Min(durationSec, sm.t+interval)
			cur.LeftPixels = maxInt(cur.LeftPixels, sm.left)
			cur.RightPixels = maxInt(cur.RightPixels, sm.right)
			cur.TopPixels = maxInt(cur.TopPixels, sm.top)
			cur.BottomPixels = maxInt(cur.BottomPixels, sm.bottom)
			curHits++
		} else {
			if curHits >= 2 || len(borderSamples) == 1 {
				finalizeBorderIncident(&cur, durationSec)
				incidents = append(incidents, cur)
			}
			cur = VideoBorderIncident{
				StartSeconds: sm.t,
				EndSeconds:   math.Min(durationSec, sm.t+interval),
				LeftPixels:   sm.left,
				RightPixels:  sm.right,
				TopPixels:    sm.top,
				BottomPixels: sm.bottom,
			}
			curMask = sm.mask
			curHits = 1
		}
	}
	if curHits >= 2 || len(borderSamples) == 1 {
		finalizeBorderIncident(&cur, durationSec)
		incidents = append(incidents, cur)
	}
	return incidents, len(fullBlackTimes), sampleCount
}

func finalizeBorderIncident(inc *VideoBorderIncident, totalDur float64) {
	inc.StartSeconds = math.Round(inc.StartSeconds*100) / 100
	inc.EndSeconds = math.Round(inc.EndSeconds*100) / 100
	inc.DurationSec = math.Round(math.Max(0, inc.EndSeconds-inc.StartSeconds)*100) / 100
	inc.TimeRangeText = formatBorderTime(inc.StartSeconds) + "–" + formatBorderTime(inc.EndSeconds)

	var sides []string
	if inc.TopPixels > 0 {
		sides = append(sides, "上")
	}
	if inc.BottomPixels > 0 {
		sides = append(sides, "下")
	}
	if inc.LeftPixels > 0 {
		sides = append(sides, "左")
	}
	if inc.RightPixels > 0 {
		sides = append(sides, "右")
	}
	inc.Sides = strings.Join(sides, "、")

	switch {
	case (inc.LeftPixels > 0 || inc.RightPixels > 0) && (inc.TopPixels > 0 || inc.BottomPixels > 0):
		inc.Shape = "四边黑框"
	case inc.TopPixels > 0 && inc.BottomPixels > 0:
		inc.Shape = "上下黑边"
	case inc.LeftPixels > 0 && inc.RightPixels > 0:
		inc.Shape = "左右黑边"
	default:
		inc.Shape = "单侧黑边"
	}
	if totalDur > 0 && inc.DurationSec >= totalDur*0.8 {
		inc.Kind = "全程黑边"
	} else {
		inc.Kind = "局部黑边"
	}
}

func formatBorderTime(sec float64) string {
	if sec < 0 {
		sec = 0
	}
	mins := int(sec) / 60
	rem := sec - float64(mins*60)
	return fmt.Sprintf("%02d:%04.1f", mins, rem)
}

func lastNonEmptyLine(text string) string {
	lines := strings.Split(text, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if t := strings.TrimSpace(lines[i]); t != "" {
			return t
		}
	}
	return "未知错误"
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// ============================================================================
// 11. 视频顺序重命名 (video-sequence-rename) · Natural Sort + 8MB 流式拷贝零 OOM +
//     同盘 os.Rename 零拷贝 + 手工逐条自定义序号 + 事务回滚!
// ============================================================================

type SequenceRenameRequest struct {
	SourceFolders []string       `json:"sourceFolders"`
	OutputFolder  string         `json:"outputFolder,omitempty"`
	RenameInPlace bool           `json:"renameInPlace"`
	NamingMode    string         `json:"namingMode"` // "drama_episode" | "prefix_number"
	DramaName     string         `json:"dramaName,omitempty"`
	Prefix        string         `json:"prefix,omitempty"`
	StartNumber   int            `json:"startNumber"`
	Padding       int            `json:"padding"` // 0..10
	ManualNumbers map[string]int `json:"manualNumbers,omitempty"`
}

type SequenceRenamePreviewItem struct {
	RowIndex    int            `json:"rowIndex"`
	Number      int            `json:"number"`
	FolderOrder int            `json:"folderOrder"`
	SourceName  string         `json:"sourceName"`
	SourcePath  string         `json:"sourcePath"`
	TargetName  string         `json:"targetName"`
	TargetPath  string         `json:"targetPath"`
	SortKey     ChapterSortKey `json:"sortKey"`
	Status      string         `json:"status"` // "待改名" | "待复制" | "已完成" | "冲突"
	Error       string         `json:"error,omitempty"`

	absSource string
	absTarget string
}

type SequenceRenamePreviewPlan struct {
	RenameInPlace bool                        `json:"renameInPlace"`
	HasConflict   bool                        `json:"hasConflict"`
	ConflictCount int                         `json:"conflictCount"`
	Items         []SequenceRenamePreviewItem `json:"items"`
}

func (s *Service) PreviewSequenceRename(userID string, req SequenceRenameRequest) (*SequenceRenamePreviewPlan, error) {
	return s.buildSequenceRenamePlanInternal(userID, req)
}

// MoveOrCopyStreaming8MB moves a file via zero-copy os.Rename when on the same volume,
// or falls back to 8MB streaming io.CopyBuffer + fsync + source cleanup across volumes.
func MoveOrCopyStreaming8MB(src, dst string, copyOnly bool) error {
	if !copyOnly {
		if err := os.Rename(src, dst); err == nil {
			return nil
		}
	}
	if err := copyFileBuffer8MB(src, dst); err != nil {
		return err
	}
	if !copyOnly {
		_ = os.Remove(src)
	}
	return nil
}

func (s *Service) ExecuteSequenceRename(userID string, req SequenceRenameRequest) (*RenameTransaction, *SequenceRenamePreviewPlan, error) {
	plan, err := s.buildSequenceRenamePlanInternal(userID, req)
	if err != nil {
		return nil, nil, err
	}
	if len(plan.Items) == 0 {
		return nil, nil, errors.New("所选文件夹中没有找到可重命名的视频文件")
	}
	if plan.HasConflict {
		return nil, plan, errors.New("重命名预览存在同名冲突，已硬性拦截执行，请先调整起始序号或前缀")
	}

	var txPairs []RenamePair

	if req.RenameInPlace {
		// Two-phase atomic rename (zero-copy os.Rename on same volume) so swaps (e.g. 2->1 & 1->2) never collide!
		type stagedMove struct {
			orig string
			temp string
			dest string
		}
		var staged []stagedMove
		for _, item := range plan.Items {
			if strings.EqualFold(filepath.Clean(item.absSource), filepath.Clean(item.absTarget)) {
				continue
			}
			tmp := filepath.Join(filepath.Dir(item.absSource), ".花花顺序改名中-"+newHexID(8)+filepath.Ext(item.absSource))
			if err := MoveOrCopyStreaming8MB(item.absSource, tmp, false); err != nil {
				for k := len(staged) - 1; k >= 0; k-- {
					_ = MoveOrCopyStreaming8MB(staged[k].temp, staged[k].orig, false)
				}
				return nil, nil, fmt.Errorf("原子暂存文件失败 (%s): %w", item.SourceName, err)
			}
			staged = append(staged, stagedMove{orig: item.absSource, temp: tmp, dest: item.absTarget})
		}

		var committed []stagedMove
		for _, st := range staged {
			if _, statErr := os.Stat(st.dest); statErr == nil {
				for k := len(committed) - 1; k >= 0; k-- {
					_ = MoveOrCopyStreaming8MB(committed[k].dest, committed[k].temp, false)
				}
				for k := len(staged) - 1; k >= 0; k-- {
					_ = MoveOrCopyStreaming8MB(staged[k].temp, staged[k].orig, false)
				}
				return nil, nil, fmt.Errorf("目标文件已存在，已自动回滚全部改名: %s", filepath.Base(st.dest))
			}
			if err := MoveOrCopyStreaming8MB(st.temp, st.dest, false); err != nil {
				for k := len(committed) - 1; k >= 0; k-- {
					_ = MoveOrCopyStreaming8MB(committed[k].dest, committed[k].temp, false)
				}
				for k := len(staged) - 1; k >= 0; k-- {
					_ = MoveOrCopyStreaming8MB(staged[k].temp, staged[k].orig, false)
				}
				return nil, nil, fmt.Errorf("提交目标文件名失败，已自动回滚: %w", err)
			}
			committed = append(committed, st)
			txPairs = append(txPairs, RenamePair{
				OriginalPath: st.orig,
				TargetPath:   st.dest,
				DisplayOrig:  s.sandbox.DisplayPath(userID, st.orig),
				DisplayDest:  s.sandbox.DisplayPath(userID, st.dest),
			})
		}
	} else {
		// Copy to output directory using 8MB streaming io.CopyBuffer (ZERO OOM even on 50GB 4K master videos!)
		for _, item := range plan.Items {
			if err := os.MkdirAll(filepath.Dir(item.absTarget), 0o755); err != nil {
				return nil, nil, err
			}
			if err := copyFileBuffer8MB(item.absSource, item.absTarget); err != nil {
				return nil, nil, fmt.Errorf("流式复制视频 [%s] 失败: %w", item.SourceName, err)
			}
			txPairs = append(txPairs, RenamePair{
				OriginalPath: item.absSource,
				TargetPath:   item.absTarget,
				DisplayOrig:  s.sandbox.DisplayPath(userID, item.absSource),
				DisplayDest:  s.sandbox.DisplayPath(userID, item.absTarget),
			})
		}
	}

	tx := &RenameTransaction{
		ID:            "rtx_" + newHexID(7),
		OwnerUserID:   userID,
		RenameInPlace: req.RenameInPlace,
		Status:        "committed",
		ItemCount:     len(txPairs),
		Pairs:         txPairs,
		CreatedAt:     time.Now(),
	}

	s.mu.Lock()
	s.data.RenameTx[tx.ID] = tx
	_ = s.saveLocked()
	txOut := sanitizeRenameTx(tx, s.sandbox.IsServerMode())
	s.mu.Unlock()

	for i := range plan.Items {
		if req.RenameInPlace {
			plan.Items[i].Status = "已改名"
		} else {
			plan.Items[i].Status = "已复制"
		}
	}
	return txOut, plan, nil
}

func (s *Service) ListRenameTransactions(userID string) ([]*RenameTransaction, error) {
	if _, err := s.sandbox.UserRoot(userID); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var list []*RenameTransaction
	for _, tx := range s.data.RenameTx {
		if tx.OwnerUserID == userID {
			list = append(list, sanitizeRenameTx(tx, s.sandbox.IsServerMode()))
		}
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].CreatedAt.After(list[j].CreatedAt)
	})
	return list, nil
}

// RollbackSequenceRename reverses a committed RenameTransaction back to 100% original filenames!
func (s *Service) RollbackSequenceRename(userID, txID string) (*RenameTransaction, error) {
	userRoot, err := s.sandbox.UserRoot(userID)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	tx, ok := s.data.RenameTx[strings.TrimSpace(txID)]
	if !ok {
		s.mu.Unlock()
		return nil, ErrProjectNotFound
	}
	if tx.OwnerUserID != userID {
		s.mu.Unlock()
		return nil, ErrProjectForbidden
	}
	if tx.Status == "rolled_back" {
		s.mu.Unlock()
		return nil, errors.New("该重命名事务已回滚，无需重复操作")
	}
	pairs := make([]RenamePair, len(tx.Pairs))
	copy(pairs, tx.Pairs)
	inPlace := tx.RenameInPlace
	s.mu.Unlock()

	if s.sandbox.IsServerMode() {
		for _, p := range pairs {
			if !isStrictChildOfRoot(userRoot, p.OriginalPath) || !isStrictChildOfRoot(userRoot, p.TargetPath) {
				return nil, ErrSandboxForbidden
			}
		}
	}

	if inPlace {
		for _, p := range pairs {
			if !isRegularFile(p.TargetPath) {
				return nil, fmt.Errorf("回滚预检失败：改名后的文件不存在 (%s)", filepath.Base(p.TargetPath))
			}
		}
		type rbStage struct {
			target string
			temp   string
			orig   string
		}
		var staged []rbStage
		for _, p := range pairs {
			tmp := filepath.Join(filepath.Dir(p.TargetPath), ".花花回滚暂存-"+newHexID(8)+filepath.Ext(p.TargetPath))
			if err := MoveOrCopyStreaming8MB(p.TargetPath, tmp, false); err != nil {
				for k := len(staged) - 1; k >= 0; k-- {
					_ = MoveOrCopyStreaming8MB(staged[k].temp, staged[k].target, false)
				}
				return nil, fmt.Errorf("回滚暂存失败: %w", err)
			}
			staged = append(staged, rbStage{target: p.TargetPath, temp: tmp, orig: p.OriginalPath})
		}
		for idx, st := range staged {
			if err := MoveOrCopyStreaming8MB(st.temp, st.orig, false); err != nil {
				for k := idx - 1; k >= 0; k-- {
					_ = MoveOrCopyStreaming8MB(staged[k].orig, staged[k].temp, false)
				}
				for k := len(staged) - 1; k >= 0; k-- {
					_ = MoveOrCopyStreaming8MB(staged[k].temp, staged[k].target, false)
				}
				return nil, fmt.Errorf("恢复原文件名失败，已保持回滚前状态: %w", err)
			}
		}
	} else {
		for _, p := range pairs {
			if !isRegularFile(p.OriginalPath) {
				return nil, fmt.Errorf("原文件不存在 (%s)，为保护数据已中止删除复制件", filepath.Base(p.OriginalPath))
			}
		}
		for _, p := range pairs {
			_ = os.Remove(p.TargetPath)
		}
	}

	now := time.Now()
	s.mu.Lock()
	tx.Status = "rolled_back"
	tx.RolledBackAt = &now
	_ = s.saveLocked()
	out := sanitizeRenameTx(tx, s.sandbox.IsServerMode())
	s.mu.Unlock()
	return out, nil
}

func (s *Service) buildSequenceRenamePlanInternal(userID string, req SequenceRenameRequest) (*SequenceRenamePreviewPlan, error) {
	// Finding #4: Unconditionally validate OutputFolder even if RenameInPlace == true!
	validatedOptOut, err := s.sandbox.ValidateOptionalPath(userID, req.OutputFolder, true)
	if err != nil {
		return nil, err
	}

	folders := req.SourceFolders
	if len(folders) == 0 {
		folders = []string{"media"}
	}
	var absFolders []string
	for _, rawF := range folders {
		if strings.TrimSpace(rawF) == "" {
			continue
		}
		abs, err := s.sandbox.ResolveStrictChildPath(userID, rawF, "media")
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(abs)
		if err != nil || !info.IsDir() {
			return nil, fmt.Errorf("视频来源文件夹不存在: %s", filepath.Base(abs))
		}
		absFolders = append(absFolders, abs)
	}
	if len(absFolders) == 0 {
		return nil, errors.New("请至少添加一个有效的视频来源文件夹")
	}

	var absOutput string
	if !req.RenameInPlace {
		if validatedOptOut != "" {
			absOutput = validatedOptOut
		} else {
			absOutput, err = s.sandbox.ResolveStrictChildPath(userID, req.OutputFolder, "renamed_out")
			if err != nil {
				return nil, err
			}
		}
		for _, sf := range absFolders {
			if strings.EqualFold(filepath.Clean(sf), filepath.Clean(absOutput)) {
				return nil, errors.New("输出文件夹不能与来源文件夹相同，请选择独立输出目录或勾选原地重命名")
			}
		}
	}

	if req.StartNumber < 0 {
		return nil, errors.New("起始序号不能小于 0")
	}
	startNum := req.StartNumber
	if startNum == 0 && req.NamingMode == "drama_episode" {
		startNum = 1
	}
	if req.Padding < 0 || req.Padding > 10 {
		return nil, errors.New("序号补零位数必须在 0 至 10 之间")
	}
	namingMode := defaultText(req.NamingMode, "drama_episode")
	dramaName := strings.TrimSpace(req.DramaName)
	prefix := strings.TrimSpace(req.Prefix)
	if namingMode == "drama_episode" {
		if dramaName == "" || strings.ContainsAny(dramaName, `/\:*?"<>|`) {
			return nil, errors.New("剧集模式下请填写合法剧名")
		}
	} else if strings.ContainsAny(prefix, `/\:*?"<>|`) {
		return nil, errors.New("命名前缀包含非法文件名字符")
	}

	var items []SequenceRenamePreviewItem
	num := startNum
	sourceSet := make(map[string]bool)

	for fIdx, folder := range absFolders {
		entries, err := os.ReadDir(folder)
		if err != nil {
			return nil, err
		}
		var names []string
		for _, e := range entries {
			if !e.IsDir() && videoExts[strings.ToLower(filepath.Ext(e.Name()))] && !strings.HasPrefix(e.Name(), ".") {
				names = append(names, e.Name())
			}
		}
		names = SortChapterStrings(names)

		for _, nm := range names {
			absSrc := filepath.Join(folder, nm)
			sourceSet[strings.ToLower(filepath.Clean(absSrc))] = true
			dispSrc := s.sandbox.DisplayPath(userID, absSrc)

			curNum := num
			num++
			if req.ManualNumbers != nil {
				if override, ok := req.ManualNumbers[dispSrc]; ok && override >= 0 {
					curNum = override
				} else if override2, ok2 := req.ManualNumbers[nm]; ok2 && override2 >= 0 {
					curNum = override2
				} else if override3, ok3 := req.ManualNumbers[strconv.Itoa(len(items)+1)]; ok3 && override3 >= 0 {
					curNum = override3
				}
			}

			ext := filepath.Ext(nm)
			targetName := formatTargetVideoName(namingMode, prefix, dramaName, curNum, req.Padding, ext)
			var absDest string
			if req.RenameInPlace {
				absDest = filepath.Join(folder, targetName)
			} else {
				absDest = filepath.Join(absOutput, targetName)
			}

			st := "待复制"
			if req.RenameInPlace {
				st = "待改名"
			}
			if strings.EqualFold(filepath.Clean(absSrc), filepath.Clean(absDest)) {
				st = "已完成"
			}

			items = append(items, SequenceRenamePreviewItem{
				RowIndex:    len(items) + 1,
				Number:      curNum,
				FolderOrder: fIdx + 1,
				SourceName:  nm,
				SourcePath:  dispSrc,
				TargetName:  targetName,
				TargetPath:  s.sandbox.DisplayPath(userID, absDest),
				SortKey:     ParseChapterSortKey(nm),
				Status:      st,
				absSource:   absSrc,
				absTarget:   absDest,
			})
		}
	}

	targetFreq := make(map[string]int)
	for _, it := range items {
		targetFreq[strings.ToLower(filepath.Clean(it.absTarget))]++
	}
	conflictCount := 0
	for i := range items {
		key := strings.ToLower(filepath.Clean(items[i].absTarget))
		if targetFreq[key] > 1 {
			items[i].Status = "冲突"
			items[i].Error = "多个源视频生成了相同的目标文件名"
			conflictCount++
			continue
		}
		if items[i].Status == "已完成" {
			continue
		}
		if _, statErr := os.Stat(items[i].absTarget); statErr == nil {
			if !req.RenameInPlace || !sourceSet[key] {
				items[i].Status = "冲突"
				items[i].Error = "目标目录已存在同名文件：" + items[i].TargetName
				conflictCount++
			}
		}
	}

	return &SequenceRenamePreviewPlan{
		RenameInPlace: req.RenameInPlace,
		HasConflict:   conflictCount > 0,
		ConflictCount: conflictCount,
		Items:         items,
	}, nil
}

func formatTargetVideoName(mode, prefix, drama string, number, padding int, ext string) string {
	numStr := strconv.Itoa(number)
	if padding > 0 {
		numStr = fmt.Sprintf("%0*d", padding, number)
	}
	if mode == "drama_episode" {
		return fmt.Sprintf("%s-第%s集%s", drama, numStr, ext)
	}
	return prefix + numStr + ext
}

func sanitizeRenameTx(tx *RenameTransaction, isServer bool) *RenameTransaction {
	cp := *tx
	cp.Pairs = make([]RenamePair, len(tx.Pairs))
	for i, p := range tx.Pairs {
		pCopy := p
		if isServer {
			pCopy.OriginalPath = p.DisplayOrig
			pCopy.TargetPath = p.DisplayDest
		}
		cp.Pairs[i] = pCopy
	}
	return &cp
}
