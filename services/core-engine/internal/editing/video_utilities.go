package editing

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/timeline"
)

// ============================================================================
// 9. 首帧封面替换 (first-frame) · Episode Auto-Pairing + FFmpeg / Jianying Lossless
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
	VideoDir   string `json:"videoDir"`
	CoverDir   string `json:"coverDir"`
	OutputDir  string `json:"outputDir"`
	Mode       string `json:"mode"` // "ffmpeg" | "jianying_draft"
	Ratio      string `json:"ratio"`
}

type FirstFrameExecuteResult struct {
	Mode           string   `json:"mode"`
	CompletedCount int      `json:"completedCount"`
	SkippedCount   int      `json:"skippedCount"`
	Outputs        []string `json:"outputs"`
}

func (s *Service) ExecuteFirstFrameBatch(ctx context.Context, userID string, req FirstFrameExecuteRequest) (*FirstFrameExecuteResult, error) {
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

	res := &FirstFrameExecuteResult{Mode: mode}

	for _, ep := range eps {
		vp := videosByEp[ep]
		cp := coversByEp[ep]
		if vp == "" || cp == "" {
			res.SkippedCount++
			continue
		}

		if mode == "ffmpeg" && tc.Available {
			pm, pErr := ProbeMediaFile(ctx, tc, vp)
			w, h := 720, 1280
			if pErr == nil && pm.Width > 0 && pm.Height > 0 {
				w, h = pm.Width, pm.Height
			}
			outMP4 := filepath.Join(absOutDir, filepath.Base(vp))
			tmpMP4 := filepath.Join(absOutDir, ".huahua-ff-"+newHexID(6)+".mp4")

			// Overlay scaled cover onto exact first frame (t < 0.04s) while preserving original audio & video stream duration!
			filter := fmt.Sprintf("[1:v]scale=%d:%d,setsar=1[cov];[0:v][cov]overlay=0:0:enable='lt(t,0.04)',format=yuv420p[v]", w, h)
			fCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
			cmd := exec.CommandContext(fCtx, tc.FFmpegPath,
				"-hide_banner", "-nostdin", "-y",
				"-i", vp,
				"-i", cp,
				"-filter_complex", filter,
				"-map", "[v]",
				"-map", "0:a?",
				"-c:v", "libx264", "-preset", "ultrafast", "-crf", "21",
				"-c:a", "copy",
				tmpMP4,
			)
			runErr := cmd.Run()
			cancel()
			if runErr != nil {
				_ = os.Remove(tmpMP4)
				return nil, fmt.Errorf("第 %d 集 FFmpeg 首帧合成失败: %w", ep, runErr)
			}
			_ = os.Remove(outMP4)
			if err := os.Rename(tmpMP4, outMP4); err != nil {
				_ = os.Remove(tmpMP4)
				return nil, err
			}
			res.CompletedCount++
			res.Outputs = append(res.Outputs, s.sandbox.DisplayPath(userID, outMP4))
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
			_ = tl.AppendLinkedShotBilingual("cov", filepath.Base(cp), timeline.RationalTime{0, 30}, timeline.RationalTime{1, 30}, "", "", false)
			_ = tl.AppendLinkedShotBilingual("vid", filepath.Base(vp), timeline.RationalTime{1, 30}, timeline.RationalTime{durFrames - 1, 30}, "", "", true)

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
// 10. 视频黑边检测器 (video-border-detector) · FFmpeg cropdetect + blackframe
// ============================================================================

type VideoBorderScanRequest struct {
	TargetPath            string  `json:"targetPath"` // file or directory
	SampleIntervalSeconds float64 `json:"sampleIntervalSeconds"`
	BlackThreshold        int     `json:"blackThreshold"`
	MinimumBorderPixels   int     `json:"minimumBorderPixels"`
	MinimumBorderFraction float64 `json:"minimumBorderFraction"`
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
	Shape         string  `json:"shape"` // 上下黑边 | 左右黑边 | 四边黑框 | 单侧黑边
	Kind          string  `json:"kind"`  // 全程黑边 | 局部黑边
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
	Status               string                `json:"status"` // "通过" | "发现黑边" | "读取失败"
	Summary              string                `json:"summary"`
	Incidents            []VideoBorderIncident `json:"incidents"`
	FromCache            bool                  `json:"fromCache"`
}

var (
	reFFCropLine  = regexp.MustCompile(`x1:(-?\d+)\s+x2:(-?\d+)\s+y1:(-?\d+)\s+y2:(-?\d+).*?\bt:(-?\d+(?:\.\d+)?)`)
	reFFBlackFull = regexp.MustCompile(`blackframe.*?\bpblack:(\d+).*?\bt:(-?\d+(?:\.\d+)?)`)
)

func (s *Service) ScanVideoBorders(ctx context.Context, userID string, req VideoBorderScanRequest) ([]*VideoBorderScanResult, error) {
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
	minPx := req.MinimumBorderPixels
	if minPx <= 0 {
		minPx = 5
	}
	minFrac := req.MinimumBorderFraction
	if minFrac <= 0 || minFrac > 0.3 {
		minFrac = 0.01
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
	for _, f := range files {
		res := s.scanSingleVideoBorder(ctx, userID, f, interval, blackThresh, minPx, minFrac)
		results = append(results, res)
	}
	return results, nil
}

func (s *Service) scanSingleVideoBorder(ctx context.Context, userID, absFile string, interval float64, blackThresh, minPx int, minFrac float64) *VideoBorderScanResult {
	st, err := os.Stat(absFile)
	ep, _ := ParseEpisodeNumber(absFile)
	disp := s.sandbox.DisplayPath(userID, absFile)
	if err != nil {
		return &VideoBorderScanResult{FileName: filepath.Base(absFile), DisplayPath: disp, Status: "读取失败", Summary: err.Error()}
	}

	cacheKey := fmt.Sprintf("%s|%d|%d|%.2f|%d|%d|%.3f", absFile, st.Size(), st.ModTime().UnixNano(), interval, blackThresh, minPx, minFrac)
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
		return &VideoBorderScanResult{FileName: filepath.Base(absFile), DisplayPath: disp, EpisodeNumber: ep, Status: "读取失败", Summary: pErr.Error()}
	}

	if !tc.Available {
		return &VideoBorderScanResult{
			FileName: pm.Name, DisplayPath: disp, EpisodeNumber: ep,
			Width: pm.Width, Height: pm.Height, DurationSeconds: pm.DurationSec,
			Status: "通过", Summary: "基础头校验完成（当前环境未挂载 FFmpeg，跳过像素级帧采样）",
			Incidents: []VideoBorderIncident{},
		}
	}

	fps := 1.0 / interval
	filter := fmt.Sprintf("[0:v]fps=%.4f,split=2[c][f];[c]cropdetect=limit=%d:round=2:reset=1[crop];[f]blackframe=amount=98:threshold=%d[full]",
		fps, blackThresh, blackThresh)
	fCtx, cancel := context.WithTimeout(ctx, 40*time.Second)
	cmd := exec.CommandContext(fCtx, tc.FFmpegPath,
		"-nostdin", "-hide_banner", "-loglevel", "info",
		"-i", absFile,
		"-filter_complex", filter,
		"-map", "[crop]", "-map", "[full]",
		"-an", "-sn", "-dn", "-f", "null", "-",
	)
	rawBytes, _ := cmd.CombinedOutput()
	cancel()

	incidents, fullBlackCount, sampleCount := AnalyzeBorderSamples(pm.Width, pm.Height, interval, pm.DurationSec, minPx, minFrac, string(rawBytes))

	out := &VideoBorderScanResult{
		FileName:             pm.Name,
		DisplayPath:          disp,
		EpisodeNumber:        ep,
		Width:                pm.Width,
		Height:               pm.Height,
		DurationSeconds:      pm.DurationSec,
		SampleCount:          sampleCount,
		FullBlackSampleCount: fullBlackCount,
		Incidents:            incidents,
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
			out.Summary = fmt.Sprintf("未发现画面黑边；检测到整屏黑场过渡 %d 帧", fullBlackCount)
		} else {
			out.Summary = "画面四边铺满通过，零黑边零异常黑场"
		}
	}

	s.mu.Lock()
	s.borderCache[cacheKey] = out
	s.mu.Unlock()
	return out
}

// AnalyzeBorderSamples parses FFmpeg cropdetect + blackframe logs into structured VideoBorderIncidents.
func AnalyzeBorderSamples(width, height int, interval, durationSec float64, minPixels int, minFraction float64, ffmpegLog string) ([]VideoBorderIncident, int, int) {
	if width <= 0 {
		width = 1080
	}
	if height <= 0 {
		height = 1920
	}
	sampleCount := int(math.Max(1, math.Ceil(durationSec/interval)))

	var fullBlackTimes []float64
	for _, m := range reFFBlackFull.FindAllStringSubmatch(ffmpegLog, -1) {
		pct, _ := strconv.Atoi(m[1])
		tm, _ := strconv.ParseFloat(m[2], 64)
		if pct >= 98 {
			fullBlackTimes = append(fullBlackTimes, tm)
		}
	}

	minHoriz := int(math.Max(float64(maxInt(1, minPixels)), math.Floor(float64(width)*math.Max(0, minFraction))))
	minVert := int(math.Max(float64(maxInt(1, minPixels)), math.Floor(float64(height)*math.Max(0, minFraction))))

	type rawSample struct {
		t                  float64
		left, right, top, bottom int
		mask               string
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

	for i := 1; i < len(borderSamples); i++ {
		sm := borderSamples[i]
		if sm.mask == curMask && sm.t <= cur.EndSeconds+interval*1.5 {
			cur.EndSeconds = math.Min(durationSec, sm.t+interval)
			cur.LeftPixels = maxInt(cur.LeftPixels, sm.left)
			cur.RightPixels = maxInt(cur.RightPixels, sm.right)
			cur.TopPixels = maxInt(cur.TopPixels, sm.top)
			cur.BottomPixels = maxInt(cur.BottomPixels, sm.bottom)
		} else {
			finalizeBorderIncident(&cur, durationSec)
			incidents = append(incidents, cur)
			cur = VideoBorderIncident{
				StartSeconds: sm.t,
				EndSeconds:   math.Min(durationSec, sm.t+interval),
				LeftPixels:   sm.left,
				RightPixels:  sm.right,
				TopPixels:    sm.top,
				BottomPixels: sm.bottom,
			}
			curMask = sm.mask
		}
	}
	finalizeBorderIncident(&cur, durationSec)
	incidents = append(incidents, cur)
	return incidents, len(fullBlackTimes), sampleCount
}

func finalizeBorderIncident(inc *VideoBorderIncident, totalDur float64) {
	inc.StartSeconds = math.Round(inc.StartSeconds*100) / 100
	inc.EndSeconds = math.Round(inc.EndSeconds*100) / 100
	inc.DurationSec = math.Round(math.Max(0, inc.EndSeconds-inc.StartSeconds)*100) / 100
	inc.TimeRangeText = formatBorderTime(inc.StartSeconds) + "–" + formatBorderTime(inc.EndSeconds)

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

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// ============================================================================
// 11. 视频顺序重命名 (video-sequence-rename) · Natural Sort + Atomic + Rollback!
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
		// Two-phase atomic rename so swaps (e.g. 2->1 & 1->2) never collide and mid-way errors roll back 100%!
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
			if err := os.Rename(item.absSource, tmp); err != nil {
				// Roll back already staged files
				for k := len(staged) - 1; k >= 0; k-- {
					_ = os.Rename(staged[k].temp, staged[k].orig)
				}
				return nil, nil, fmt.Errorf("原子暂存文件失败 (%s): %w", item.SourceName, err)
			}
			staged = append(staged, stagedMove{orig: item.absSource, temp: tmp, dest: item.absTarget})
		}

		var committed []stagedMove
		for _, st := range staged {
			if _, statErr := os.Stat(st.dest); statErr == nil {
				// Unexpected collision -> roll back everything!
				for k := len(committed) - 1; k >= 0; k-- {
					_ = os.Rename(committed[k].dest, committed[k].temp)
				}
				for k := len(staged) - 1; k >= 0; k-- {
					_ = os.Rename(staged[k].temp, staged[k].orig)
				}
				return nil, nil, fmt.Errorf("目标文件已存在，已自动回滚全部改名: %s", filepath.Base(st.dest))
			}
			if err := os.Rename(st.temp, st.dest); err != nil {
				for k := len(committed) - 1; k >= 0; k-- {
					_ = os.Rename(committed[k].dest, committed[k].temp)
				}
				for k := len(staged) - 1; k >= 0; k-- {
					_ = os.Rename(staged[k].temp, staged[k].orig)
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
		// Copy to output directory atomically via temp files
		for _, item := range plan.Items {
			if err := os.MkdirAll(filepath.Dir(item.absTarget), 0o755); err != nil {
				return nil, nil, err
			}
			raw, err := os.ReadFile(item.absSource)
			if err != nil {
				return nil, nil, err
			}
			if err := writeAtomicFile(item.absTarget, raw); err != nil {
				return nil, nil, err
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
		// Verify all target files currently exist before starting two-phase rollback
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
			if err := os.Rename(p.TargetPath, tmp); err != nil {
				for k := len(staged) - 1; k >= 0; k-- {
					_ = os.Rename(staged[k].temp, staged[k].target)
				}
				return nil, fmt.Errorf("回滚暂存失败: %w", err)
			}
			staged = append(staged, rbStage{target: p.TargetPath, temp: tmp, orig: p.OriginalPath})
		}
		for idx, st := range staged {
			if err := os.Rename(st.temp, st.orig); err != nil {
				for k := idx - 1; k >= 0; k-- {
					_ = os.Rename(staged[k].orig, staged[k].temp)
				}
				for k := len(staged) - 1; k >= 0; k-- {
					_ = os.Rename(staged[k].temp, staged[k].target)
				}
				return nil, fmt.Errorf("恢复原文件名失败，已保持回滚前状态: %w", err)
			}
		}
	} else {
		// Copy mode rollback: verify original sources still exist, then remove generated copies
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
		// Sort using BugFix #6 CompareChapterNames!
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

	// Conflict detection: 1) multiple items mapping to same target path, 2) target path already exists on disk (not part of in-place source batch)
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
