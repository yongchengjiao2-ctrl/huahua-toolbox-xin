package editing

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/timeline"
)

// ============================================================================
// 6. 剪映一键处理 · 100% 无损 Raw JSON + jy-draftc.exe 加解密适配 (jianying-batch)
// ============================================================================

type JianyingDraftHealthItem struct {
	DraftName         string   `json:"draftName"`
	DraftPath         string   `json:"draftPath"`
	Ratio             string   `json:"ratio"`
	Width             int      `json:"width"`
	Height            int      `json:"height"`
	DurationUs        int64    `json:"durationUs"`
	VideoSegments     int      `json:"videoSegments"`
	AudioSegments     int      `json:"audioSegments"`
	SubtitleSegments  int      `json:"subtitleSegments"`
	MissingInUseCount int      `json:"missingInUseCount"`
	MissingPaths      []string `json:"missingPaths,omitempty"`
	Locked            bool     `json:"locked"`
	Encrypted         bool     `json:"encrypted,omitempty"`
	ContentFile       string   `json:"contentFile,omitempty"`
	LibraryStatus     string   `json:"libraryStatus,omitempty"`
	BundleSHA256      string   `json:"bundleSha256,omitempty"`
	IsJunction        bool     `json:"isJunction,omitempty"`
	LinkedTarget      string   `json:"linkedTarget,omitempty"`
	SizeBytes         int64    `json:"sizeBytes,omitempty"`
	ModifiedAt        string   `json:"modifiedAt,omitempty"`
}

func (s *Service) resolveDefaultOrExplicitDraftsRoot(userID, rawDraftsRoot string) (absRoot, userRoot string, err error) {
	userRoot, err = s.sandbox.UserRoot(userID)
	if err != nil {
		return "", "", err
	}
	absRoot, err = s.sandbox.ResolvePath(userID, rawDraftsRoot, "drafts")
	if err != nil {
		return "", "", err
	}
	if !s.sandbox.IsServerMode() && strings.TrimSpace(rawDraftsRoot) == "" {
		existing, _ := discoverDraftDirectories(absRoot, userRoot, false)
		if len(existing) == 0 {
			if autoRoot := timeline.DiscoverJianyingDraftRoot(); autoRoot != "" {
				absRoot = autoRoot
			}
		}
	}
	return absRoot, userRoot, nil
}

func draftScanWorkerCount(total int) int {
	if total <= 1 {
		return 1
	}
	w := runtime.NumCPU()
	if w < 2 {
		w = 2
	}
	if w > 8 {
		w = 8
	}
	if total < w {
		w = total
	}
	return w
}

func (s *Service) ScanJianyingDrafts(userID, rawDraftsRoot string) ([]JianyingDraftHealthItem, error) {
	absRoot, userRoot, err := s.resolveDefaultOrExplicitDraftsRoot(userID, rawDraftsRoot)
	if err != nil {
		return nil, err
	}
	draftDirs, err := discoverDraftDirectories(absRoot, userRoot, s.sandbox.IsServerMode())
	if err != nil {
		return nil, err
	}
	if len(draftDirs) == 0 {
		return []JianyingDraftHealthItem{}, nil
	}

	searchRoots := collectToolSearchRoots(s.stateDir)
	rootIndexMeta := loadParentRootMetaLookup(absRoot)
	results := make([]JianyingDraftHealthItem, len(draftDirs))
	valid := make([]bool, len(draftDirs))

	workers := draftScanWorkerCount(len(draftDirs))
	jobs := make(chan int, len(draftDirs))
	for i := range draftDirs {
		jobs <- i
	}
	close(jobs)

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				item, _, iErr := s.inspectSingleDraftDetailed(userID, draftDirs[idx], searchRoots, rootIndexMeta)
				if iErr == nil {
					results[idx] = item
					valid[idx] = true
				}
			}
		}()
	}
	wg.Wait()

	items := make([]JianyingDraftHealthItem, 0, len(draftDirs))
	for i := range results {
		if valid[i] {
			items = append(items, results[i])
		}
	}
	return items, nil
}

type JianyingBatchApplyRequest struct {
	DraftsRoot        string   `json:"draftsRoot"`
	TargetDraftNames  []string `json:"targetDraftNames,omitempty"`
	CreateBackup      bool     `json:"createBackup"`
	TargetRatio       string   `json:"targetRatio,omitempty"` // optional: 9:16 | 16:9 | 4:5 | 1:1 | 3:4 | 4:3 | 21:9
	Quality2K         bool     `json:"quality2k"`
	UniformScalePct   int      `json:"uniformScalePct,omitempty"` // e.g. 103 or 105
	VoiceGainDB       *float64 `json:"voiceGainDb,omitempty"`     // e.g. +8
	CleanSubtitles    bool     `json:"cleanSubtitles"`
	UnifiedFontSize   float64  `json:"unifiedFontSize,omitempty"` // e.g. 8 or 10
	RelocateOldPrefix string   `json:"relocateOldPrefix,omitempty"`
	RelocateNewDir    string   `json:"relocateNewDir,omitempty"`
	AllowWhileRunning bool     `json:"allowWhileRunning"`
}

type JianyingBatchApplyResult struct {
	ProcessedCount   int      `json:"processedCount"`
	RelocatedCount   int      `json:"relocatedCount"`
	CleanedSubtitles int      `json:"cleanedSubtitles"`
	EncryptedCount   int      `json:"encryptedCount,omitempty"`
	LosslessMode     bool     `json:"losslessMode"`
	BackupPaths      []string `json:"backupPaths,omitempty"`
	UpdatedDrafts    []string `json:"updatedDrafts"`
}

// ApplyJianyingBatch edits Jianying drafts in-place using 100% lossless raw map[string]any JSON
// (preserving ALL effects, filters, animations, stickers, keyframes, curves, and unknown keys)
// and transparently handles encrypted drafts via jy-draftc.exe when available.
func (s *Service) ApplyJianyingBatch(userID string, req JianyingBatchApplyRequest) (*JianyingBatchApplyResult, error) {
	userRoot, err := s.sandbox.UserRoot(userID)
	if err != nil {
		return nil, err
	}
	absRoot, err := s.sandbox.ResolvePath(userID, req.DraftsRoot, "drafts")
	if err != nil {
		return nil, err
	}
	// Unconditionally validate RelocateNewDir and TargetDraftNames upfront
	absRelocateDir, err := s.sandbox.ValidateOptionalPath(userID, req.RelocateNewDir, false)
	if err != nil {
		return nil, err
	}
	nameFilter := make(map[string]bool)
	for _, n := range req.TargetDraftNames {
		trimmed := strings.TrimSpace(n)
		if trimmed == "" {
			continue
		}
		if strings.Contains(trimmed, "..") || strings.ContainsAny(trimmed, `/\:`) {
			return nil, ErrSandboxBadPath
		}
		nameFilter[trimmed] = true
	}

	if req.TargetRatio != "" {
		if err := timeline.ValidateRatio(req.TargetRatio); err != nil {
			return nil, err
		}
	}

	if !req.AllowWhileRunning && s.checkJianyingAlive != nil && s.checkJianyingAlive() {
		return nil, timeline.ErrJianyingProcessBusy
	}

	draftDirs, err := discoverDraftDirectories(absRoot, userRoot, s.sandbox.IsServerMode())
	if err != nil {
		return nil, err
	}
	if len(draftDirs) == 0 {
		return nil, errors.New("所选目录下未找到包含 draft_content.json / draft_info.json 的有效剪映草稿子目录")
	}

	// Build filename index in absRelocateDir if provided (strictly inside sandbox)
	mediaByBase := make(map[string]string)
	if absRelocateDir != "" {
		if entries, rErr := os.ReadDir(absRelocateDir); rErr == nil {
			for _, e := range entries {
				if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
					cand := filepath.Join(absRelocateDir, e.Name())
					if s.sandbox.IsServerMode() {
						if !isStrictChildOfRoot(userRoot, cand) || verifySymlinkConfinement(userRoot, cand) != nil {
							continue
						}
					}
					if isRegularFile(cand) {
						mediaByBase[strings.ToLower(e.Name())] = cand
					}
				}
			}
		}
	}

	res := &JianyingBatchApplyResult{LosslessMode: true}
	searchRoots := collectToolSearchRoots(s.stateDir)

	for _, dir := range draftDirs {
		if s.sandbox.IsServerMode() && !isStrictChildOfRoot(userRoot, dir) {
			return nil, ErrSandboxForbidden
		}
		baseName := filepath.Base(dir)
		if len(nameFilter) > 0 && !nameFilter[baseName] {
			continue
		}
		if timeline.HasDraftLockFile(dir) {
			return nil, fmt.Errorf("%w: %s", timeline.ErrDraftLocked, baseName)
		}

		// Load 100% lossless raw JSON (auto-decrypts via jy-draftc.exe if encrypted!)
		rawDraft, err := timeline.LoadRawJianyingDraft(dir, searchRoots...)
		if err != nil {
			return nil, fmt.Errorf("解析草稿 [%s] 失败: %w", baseName, err)
		}
		if rawDraft.Encrypted {
			res.EncryptedCount++
		}

		// 1. Optional safety backup before modification (High #3: strictly confined inside userRoot in server mode!)
		if req.CreateBackup {
			var bakRoot string
			if s.sandbox.IsServerMode() {
				bakRoot = filepath.Join(userRoot, ".huahua-batch-backups")
			} else {
				bakRoot = filepath.Join(filepath.Dir(dir), ".huahua-batch-backups")
			}
			bakDir := filepath.Join(bakRoot, fmt.Sprintf("%s_%s_%s", sanitizeFileName(baseName), time.Now().Format("20060102_150405"), newHexID(3)))
			if s.sandbox.IsServerMode() && !isStrictChildOfRoot(userRoot, bakDir) {
				return nil, ErrSandboxForbidden
			}
			if err := copyDirectoryRecursive(dir, bakDir); err != nil {
				return nil, fmt.Errorf("创建草稿安全备份失败: %w", err)
			}
			res.BackupPaths = append(res.BackupPaths, s.sandbox.DisplayPath(userID, bakDir))
		}

		// 2. Relocate missing video & audio material paths losslessly (Critical #1 & #2 sandbox enforced!)
		relocated := timeline.RawRelocateMaterials(rawDraft.Doc, func(_, _, origPath string) (string, bool) {
			return relocateMaterialPath(s.sandbox, userID, origPath, req.RelocateOldPrefix, absRelocateDir, mediaByBase)
		})
		res.RelocatedCount += relocated

		// 3. Update canvas ratio losslessly if requested
		if req.TargetRatio != "" {
			w, h, _ := timeline.ResolveCanvasDimensions(req.TargetRatio, req.Quality2K)
			timeline.RawSetCanvas(rawDraft.Doc, req.TargetRatio, w, h)
		}

		// 4. Batch scale & audio gain losslessly on track segments (preserving clip transform, keyframes, effects!)
		if req.UniformScalePct >= 50 && req.UniformScalePct <= 250 {
			sc := float64(req.UniformScalePct) / 100.0
			timeline.RawApplyVideoScale(rawDraft.Doc, sc)
		}
		if req.VoiceGainDB != nil {
			timeline.RawApplyAudioGain(rawDraft.Doc, *req.VoiceGainDB)
		}

		// 5. Batch subtitle punctuation cleaning & unified font size losslessly
		if req.CleanSubtitles || req.UnifiedFontSize > 0 {
			cleaned := timeline.RawCleanSubtitles(rawDraft.Doc, req.CleanSubtitles, req.UnifiedFontSize)
			res.CleanedSubtitles += cleaned
		}

		if err := timeline.SaveRawJianyingDraft(rawDraft); err != nil {
			return nil, fmt.Errorf("无损保存草稿 [%s] 失败: %w", baseName, err)
		}
		res.ProcessedCount++
		res.UpdatedDrafts = append(res.UpdatedDrafts, baseName)
	}

	return res, nil
}

// ============================================================================
// 7. 剪映草稿分集 · 无损 Raw JSON 切分 + Silero VAD 防切嘴间隙对齐 (jianying-draft-split)
// ============================================================================

type DraftSplitInspectRequest struct {
	DraftDir               string `json:"draftDir"`
	MergeFirstContinuation bool   `json:"mergeFirstContinuation"`
	FirstTenMinSec         int    `json:"firstTenMinSec"`
	StartEpisodeNumber     int    `json:"startEpisodeNumber"`
	EnableVAD              bool   `json:"enableVad,omitempty"`
}

type DraftSplitEpisodeRow struct {
	EpisodeNumber int     `json:"episodeNumber"`
	StartUs       int64   `json:"startUs"`
	EndUs         int64   `json:"endUs"`
	DurationSec   float64 `json:"durationSec"`
	State         string  `json:"state"`
	Reason        string  `json:"reason"`
	VADSaved      bool    `json:"vadSaved,omitempty"`
}

type DraftSplitInspectResponse struct {
	DraftName          string                 `json:"draftName"`
	DraftPath          string                 `json:"draftPath"`
	TotalUs            int64                  `json:"totalUs"`
	SeamCount          int                    `json:"seamCount"`
	CutSeamsUs         []int64                `json:"cutSeamsUs"`
	SafeSeamsUs        []int64                `json:"safeSeamsUs,omitempty"`
	VADEngine          string                 `json:"vadEngine,omitempty"`
	SpeechSpansCount   int                    `json:"speechSpansCount,omitempty"`
	AvoidedSpeechCount int                    `json:"avoidedSpeechCount,omitempty"`
	Encrypted          bool                   `json:"encrypted,omitempty"`
	Episodes           []DraftSplitEpisodeRow `json:"episodes"`
}

func (s *Service) InspectDraftSplit(userID string, req DraftSplitInspectRequest) (*DraftSplitInspectResponse, error) {
	absDraft, err := s.sandbox.ResolveStrictChildPath(userID, req.DraftDir, "drafts/风雪长歌_合集母稿")
	if err != nil {
		return nil, err
	}
	searchRoots := collectToolSearchRoots(s.stateDir)
	rawDraft, err := timeline.LoadRawJianyingDraft(absDraft, searchRoots...)
	if err != nil {
		return nil, err
	}

	videoSegs, totalUs := timeline.RawExtractMainVideoSegments(rawDraft.Doc)
	if len(videoSegs) == 0 {
		return nil, errors.New("该草稿主画面轨为空，没有可分集的视频片段")
	}

	startEp := req.StartEpisodeNumber
	if startEp <= 0 {
		startEp = 1
	}

	var seams []int64
	for _, seg := range videoSegs {
		if seg.EndUs > 0 && seg.EndUs < totalUs {
			seams = append(seams, seg.EndUs)
		}
	}

	// Optional or real-audio VAD anti-speech-cut analysis (Silero v5.1.2 -> FFmpeg silencedetect fallback)
	vadEngine := ""
	var occupiedSpeech [][2]int64
	var safeSeams []int64
	if req.EnableVAD {
		occupiedSpeech, vadEngine = s.detectDraftTimelineSpeechUs(context.Background(), userID, rawDraft.Doc, videoSegs)
		safeSeams = filterVADSafedSeams(seams, occupiedSpeech, totalUs)
	}
	safeSeamSet := make(map[int64]bool, len(safeSeams))
	for _, ss := range safeSeams {
		safeSeamSet[ss] = true
	}

	var rows []DraftSplitEpisodeRow
	cursorUs := int64(0)
	epNum := startEp
	segIdx := 0
	avoidedSpeechCount := 0

	if req.MergeFirstContinuation && epNum == 1 && len(videoSegs) >= 2 {
		secondName := videoSegs[1].MaterialName
		if IsFirstEpisodeContinuation(secondName) {
			mergedEnd := videoSegs[1].EndUs
			rows = append(rows, DraftSplitEpisodeRow{
				EpisodeNumber: epNum,
				StartUs:       0,
				EndUs:         mergedEnd,
				DurationSec:   float64(mergedEnd) / 1e6,
				State:         "预检通过",
				Reason:        fmt.Sprintf("已按首集续段规则将第1集与「%s」自动合并", secondName),
			})
			cursorUs = mergedEnd
			epNum++
			segIdx = 2
		}
	}

	for segIdx < len(videoSegs) {
		targetMinUs := int64(60_000_000)
		targetMaxUs := int64(75_000_000)
		ruleLabel := "60–75 秒标准切点规则"
		if req.FirstTenMinSec >= 120 && epNum <= 10 {
			targetMinUs = int64(req.FirstTenMinSec) * 1_000_000
			targetMaxUs = 180_000_000
			ruleLabel = fmt.Sprintf("%d–180 秒前10集加长规则", req.FirstTenMinSec)
		}

		chosenIdx := segIdx
		vadAvoided := false
		for j := segIdx; j < len(videoSegs); j++ {
			candEnd := videoSegs[j].EndUs
			span := candEnd - cursorUs
			chosenIdx = j
			if span >= targetMinUs {
				// If VAD is active and this seam cuts across speech, try the next safe seam within targetMaxUs
				if req.EnableVAD && len(safeSeamSet) > 0 && !safeSeamSet[candEnd] && j+1 < len(videoSegs) {
					nextEnd := videoSegs[j+1].EndUs
					if nextEnd-cursorUs <= targetMaxUs && safeSeamSet[nextEnd] {
						chosenIdx = j + 1
						vadAvoided = true
						avoidedSpeechCount++
					}
				}
				break
			}
		}

		endUs := videoSegs[chosenIdx].EndUs
		remUs := totalUs - endUs
		if remUs > 0 && remUs < 50_000_000 && chosenIdx < len(videoSegs)-1 && epNum > 1 {
			endUs = totalUs
			rows = append(rows, DraftSplitEpisodeRow{
				EpisodeNumber: epNum,
				StartUs:       cursorUs,
				EndUs:         endUs,
				DurationSec:   float64(endUs-cursorUs) / 1e6,
				State:         "预检通过",
				Reason:        ruleLabel + "；片尾不足 50 秒已自动并入本集",
			})
			break
		}

		spanUs := endUs - cursorUs
		state := "预检通过"
		reason := "符合 " + ruleLabel + "，接缝位于安全镜头边界"
		if vadAvoided {
			reason += fmt.Sprintf("（%s 防切嘴避让人声）", vadEngine)
		}
		if spanUs < targetMinUs && chosenIdx == len(videoSegs)-1 && len(videoSegs) == 1 {
			state = "待核对"
			reason = fmt.Sprintf("片段时长 %.1fs 短于 %ds，完整保留供人工核对", float64(spanUs)/1e6, targetMinUs/1_000_000)
		} else if spanUs > targetMaxUs {
			state = "待核对"
			reason = fmt.Sprintf("单镜头跨度 %.1fs 超过上限 %ds，请在核对表微调切点", float64(spanUs)/1e6, targetMaxUs/1_000_000)
		}

		rows = append(rows, DraftSplitEpisodeRow{
			EpisodeNumber: epNum,
			StartUs:       cursorUs,
			EndUs:         endUs,
			DurationSec:   float64(spanUs) / 1e6,
			State:         state,
			Reason:        reason,
			VADSaved:      vadAvoided,
		})
		cursorUs = endUs
		epNum++
		segIdx = chosenIdx + 1
	}

	return &DraftSplitInspectResponse{
		DraftName:          filepath.Base(absDraft),
		DraftPath:          s.sandbox.DisplayPath(userID, absDraft),
		TotalUs:            totalUs,
		SeamCount:          len(seams),
		CutSeamsUs:         seams,
		SafeSeamsUs:        safeSeams,
		VADEngine:          vadEngine,
		SpeechSpansCount:   len(occupiedSpeech),
		AvoidedSpeechCount: avoidedSpeechCount,
		Encrypted:          rawDraft.Encrypted,
		Episodes:           rows,
	}, nil
}

// detectDraftTimelineSpeechUs projects real Silero VAD / FFmpeg silencedetect speech intervals
// from referenced audio/video materials onto the draft timeline (matching original split.py occupied()).
func (s *Service) detectDraftTimelineSpeechUs(ctx context.Context, userID string, doc map[string]any, videoSegs []timeline.RawVideoSegmentInfo) ([][2]int64, string) {
	tc := s.Toolchain()
	if !tc.Available {
		return nil, "none"
	}
	tools := s.DiscoverEditingTools()
	cache := make(map[string]*SpeechVADResult)
	var ranges [][2]int64
	usedEngine := "ffmpeg_silencedetect"

	for _, seg := range videoSegs {
		if !seg.Visible || seg.Volume == 0 || strings.TrimSpace(seg.MediaPath) == "" {
			continue
		}
		absPath, exists := s.sandbox.CheckEmbeddedMaterialFile(userID, seg.MediaPath)
		if !exists {
			continue
		}
		vadRes, ok := cache[absPath]
		if !ok {
			var err error
			vadRes, err = DetectSpeechSegments(ctx, tc, absPath, tools.SpeechVAD)
			if err != nil {
				cache[absPath] = nil
				continue
			}
			cache[absPath] = vadRes
		}
		if vadRes == nil {
			continue
		}
		if vadRes.Engine == "silero_vad" {
			usedEngine = "silero_vad"
		}
		srcStart := seg.SrcStartUs
		srcDur := seg.SrcDurUs
		if !seg.HasSource || srcDur <= 0 {
			srcStart = 0
			srcDur = seg.EndUs - seg.StartUs
		}
		srcEnd := srcStart + srcDur
		ratio := float64(seg.EndUs-seg.StartUs) / float64(srcDur)
		for _, sp := range vadRes.SpeechSpansMs {
			a := sp.StartMs * 1000
			b := sp.EndMs * 1000
			if a < srcStart {
				a = srcStart
			}
			if b > srcEnd {
				b = srcEnd
			}
			if b > a {
				tlStart := seg.StartUs + int64(float64(a-srcStart)*ratio)
				tlEnd := seg.StartUs + int64(float64(b-srcStart)*ratio)
				ranges = append(ranges, [2]int64{tlStart, tlEnd})
			}
		}
	}

	sort.Slice(ranges, func(i, j int) bool { return ranges[i][0] < ranges[j][0] })
	return ranges, usedEngine
}

// filterVADSafedSeams filters candidate seams using the exact original 0.65s pause / 0.18s edge clearance rule.
func filterVADSafedSeams(seams []int64, occupied [][2]int64, totalUs int64) []int64 {
	if len(occupied) == 0 {
		return seams
	}
	var gaps [][2]int64
	var cursor int64
	for _, occ := range occupied {
		if occ[0]-cursor >= 650_000 {
			gaps = append(gaps, [2]int64{cursor, occ[0]})
		}
		if occ[1] > cursor {
			cursor = occ[1]
		}
	}
	if totalUs-cursor >= 650_000 {
		gaps = append(gaps, [2]int64{cursor, totalUs})
	}
	var safe []int64
	for _, cut := range seams {
		for _, g := range gaps {
			if cut >= g[0]+180_000 && cut <= g[1]-180_000 {
				safe = append(safe, cut)
				break
			}
		}
	}
	return safe
}

type DraftSplitExecuteRequest struct {
	DraftDir       string                 `json:"draftDir"`
	OutputDir      string                 `json:"outputDir"`
	DramaTitle     string                 `json:"dramaTitle"`
	Episodes       []DraftSplitEpisodeRow `json:"episodes"`
	AllowOverwrite bool                   `json:"allowOverwrite"`
}

type DraftSplitExecuteResult struct {
	GeneratedCount int      `json:"generatedCount"`
	OutputRoot     string   `json:"outputRoot"`
	LosslessMode   bool     `json:"losslessMode"`
	DraftNames     []string `json:"draftNames"`
}

// ExecuteDraftSplit splits a mother Jianying draft using 100% lossless RawSliceDraftWindow,
// preserving every effect, filter, animation, sticker, keyframe, and unknown field!
func (s *Service) ExecuteDraftSplit(userID string, req DraftSplitExecuteRequest) (*DraftSplitExecuteResult, error) {
	userRoot, err := s.sandbox.UserRoot(userID)
	if err != nil {
		return nil, err
	}
	if strings.Contains(req.DramaTitle, "..") || strings.ContainsAny(req.DramaTitle, `/\:`) {
		return nil, ErrSandboxBadPath
	}
	absDraft, err := s.sandbox.ResolveStrictChildPath(userID, req.DraftDir, "drafts/风雪长歌_合集母稿")
	if err != nil {
		return nil, err
	}
	absOut, err := s.sandbox.ResolveStrictChildPath(userID, req.OutputDir, "drafts_split_out")
	if err != nil {
		return nil, err
	}
	if len(req.Episodes) == 0 {
		return nil, errors.New("逐集切点核对表不能为空")
	}

	searchRoots := collectToolSearchRoots(s.stateDir)
	rawMother, err := timeline.LoadRawJianyingDraft(absDraft, searchRoots...)
	if err != nil {
		return nil, err
	}
	motherSum := timeline.SummarizeRawDraft(rawMother)

	dramaTitle := sanitizeFileName(defaultText(req.DramaTitle, motherSum.Name))
	if dramaTitle == "" {
		dramaTitle = "分集草稿"
	}
	if err := os.MkdirAll(absOut, 0o755); err != nil {
		return nil, err
	}

	var names []string
	for _, ep := range req.Episodes {
		if ep.EndUs <= ep.StartUs || ep.StartUs < 0 {
			return nil, fmt.Errorf("第 %d 集切点范围无效 (%d ~ %d us)", ep.EpisodeNumber, ep.StartUs, ep.EndUs)
		}
		epName := fmt.Sprintf("%s-第%02d集", dramaTitle, ep.EpisodeNumber)
		epDir := filepath.Join(absOut, epName)
		stageDir := filepath.Join(absOut, ".huahua-split-stage-"+newHexID(6))
		if s.sandbox.IsServerMode() && (!isStrictChildOfRoot(userRoot, epDir) || !isStrictChildOfRoot(userRoot, stageDir)) {
			return nil, ErrSandboxForbidden
		}

		// 100% lossless raw map slice!
		slicedDoc := timeline.RawSliceDraftWindow(rawMother.Doc, epName, ep.StartUs, ep.EndUs)
		if s.sandbox.IsServerMode() {
			sanitizeRawDraftMaterialPathsForServer(s.sandbox, userID, slicedDoc)
		}
		contentBytes, err := timeline.MarshalLosslessJSON(slicedDoc, true)
		if err != nil {
			return nil, err
		}

		nowUs := time.Now().UnixMicro()
		foldDisp := filepath.ToSlash(epDir)
		rootDisp := filepath.ToSlash(absOut)
		if s.sandbox.IsServerMode() {
			foldDisp = s.sandbox.DisplayPath(userID, epDir)
			rootDisp = s.sandbox.DisplayPath(userID, absOut)
		}
		epID, _ := slicedDoc["id"].(string)
		meta := timeline.JianyingDraftMetaInfo{
			DraftID:         epID,
			DraftName:       epName,
			DraftNewVersion: "75.0.0",
			DraftFoldPath:   foldDisp,
			DraftRootPath:   rootDisp,
			TmDuration:      ep.EndUs - ep.StartUs,
			TmDraftCreate:   nowUs,
			TmDraftModified: nowUs,
		}
		metaBytes, _ := json.MarshalIndent(&meta, "", "  ")

		if err := os.MkdirAll(stageDir, 0o755); err != nil {
			return nil, err
		}
		contentTarget := filepath.Join(stageDir, defaultText(rawMother.FileName, "draft_content.json"))
		if rawMother.Encrypted && rawMother.Codec.CanCrypto {
			if err := timeline.EncryptDraftFileWithCodec(context.Background(), rawMother.Codec, contentBytes, contentTarget); err != nil {
				_ = os.RemoveAll(stageDir)
				return nil, fmt.Errorf("加密写出分集草稿 [%s] 失败: %w", epName, err)
			}
		} else {
			if err := writeAtomicFile(contentTarget, contentBytes); err != nil {
				_ = os.RemoveAll(stageDir)
				return nil, err
			}
		}
		// Ensure draft_content.json also exists for Jianying 6.0.1 compatibility if source was draft_info.json
		if rawMother.FileName != "draft_content.json" {
			_ = writeAtomicFile(filepath.Join(stageDir, "draft_content.json"), contentBytes)
		}
		_ = writeAtomicFile(filepath.Join(stageDir, "draft_meta_info.json"), metaBytes)

		if req.AllowOverwrite {
			_ = os.RemoveAll(epDir)
		}
		if err := os.Rename(stageDir, epDir); err != nil {
			_ = os.RemoveAll(stageDir)
			return nil, fmt.Errorf("生成分集草稿 [%s] 失败: %w", epName, err)
		}
		names = append(names, epName)
	}

	return &DraftSplitExecuteResult{
		GeneratedCount: len(names),
		OutputRoot:     s.sandbox.DisplayPath(userID, absOut),
		LosslessMode:   true,
		DraftNames:     names,
	}, nil
}

func sanitizeRawDraftMaterialPathsForServer(sb *SandboxResolver, userID string, doc map[string]any) {
	timeline.RawRelocateMaterials(doc, func(_, _, origPath string) (string, bool) {
		if safeAbs, ok := sb.CheckEmbeddedMaterialFile(userID, origPath); ok {
			return sb.DisplayPath(userID, safeAbs), true
		}
		if strings.TrimSpace(origPath) != "" {
			return filepath.Base(strings.ReplaceAll(origPath, `\`, "/")), true
		}
		return origPath, false
	})
}

func sanitizeDraftMaterialPathsForServer(sb *SandboxResolver, userID string, doc *timeline.JianyingDraftContent) {
	for i := range doc.Materials.Videos {
		if safeAbs, ok := sb.CheckEmbeddedMaterialFile(userID, doc.Materials.Videos[i].Path); ok {
			doc.Materials.Videos[i].Path = sb.DisplayPath(userID, safeAbs)
		} else if doc.Materials.Videos[i].Path != "" {
			doc.Materials.Videos[i].Path = filepath.Base(strings.ReplaceAll(doc.Materials.Videos[i].Path, `\`, "/"))
		}
	}
	for i := range doc.Materials.Audios {
		if safeAbs, ok := sb.CheckEmbeddedMaterialFile(userID, doc.Materials.Audios[i].Path); ok {
			doc.Materials.Audios[i].Path = sb.DisplayPath(userID, safeAbs)
		} else if doc.Materials.Audios[i].Path != "" {
			doc.Materials.Audios[i].Path = filepath.Base(strings.ReplaceAll(doc.Materials.Audios[i].Path, `\`, "/"))
		}
	}
}

func sliceJianyingDraftWindow(mother *timeline.JianyingDraftContent, epName string, winStartUs, winEndUs int64) *timeline.JianyingDraftContent {
	usedMatIDs := make(map[string]bool)
	var tracks []timeline.JianyingTrack

	for _, trk := range mother.Tracks {
		var segs []timeline.JianyingSegment
		for _, seg := range trk.Segments {
			sStart := seg.TargetTimerange.Start
			sEnd := sStart + seg.TargetTimerange.Duration
			ovStart := sStart
			if winStartUs > ovStart {
				ovStart = winStartUs
			}
			ovEnd := sEnd
			if winEndUs < ovEnd {
				ovEnd = winEndUs
			}
			if ovEnd <= ovStart {
				continue
			}
			cutHead := ovStart - sStart
			dur := ovEnd - ovStart
			cloned := seg
			cloned.ID = seg.ID + "_ep"
			cloned.TargetTimerange = timeline.JianyingTimeRange{
				Start:    ovStart - winStartUs,
				Duration: dur,
			}
			if seg.SourceTimerange != nil {
				cloned.SourceTimerange = &timeline.JianyingTimeRange{
					Start:    seg.SourceTimerange.Start + cutHead,
					Duration: dur,
				}
			}
			usedMatIDs[seg.MaterialID] = true
			segs = append(segs, cloned)
		}
		tracks = append(tracks, timeline.JianyingTrack{
			ID:       trk.ID,
			Type:     trk.Type,
			Name:     trk.Name,
			Segments: segs,
		})
	}

	var vids []timeline.JianyingVideoMaterial
	for _, v := range mother.Materials.Videos {
		if usedMatIDs[v.ID] {
			vids = append(vids, v)
		}
	}
	var auds []timeline.JianyingAudioMaterial
	for _, a := range mother.Materials.Audios {
		if usedMatIDs[a.ID] {
			auds = append(auds, a)
		}
	}
	var txts []timeline.JianyingTextMaterial
	for _, t := range mother.Materials.Texts {
		if usedMatIDs[t.ID] {
			txts = append(txts, t)
		}
	}

	return &timeline.JianyingDraftContent{
		ID:           "jy6_ep_" + newHexID(6),
		Name:         epName,
		Version:      mother.Version,
		NewVersion:   defaultText(mother.NewVersion, "75.0.0"),
		Platform:     mother.Platform,
		FPS:          mother.FPS,
		Duration:     winEndUs - winStartUs,
		CanvasConfig: mother.CanvasConfig,
		Materials: timeline.JianyingMaterials{
			Videos: vids,
			Audios: auds,
			Texts:  txts,
			Speeds: []map[string]any{},
		},
		Tracks: tracks,
	}
}

// ============================================================================
// 8. 剪映草稿搬家共享库 (jianying-draft-library) ·
//    外部素材完整归集 + 路径重映射 + library.py 调用 + SHA-256 清单与 .huahua-草稿回收
// ============================================================================

const (
	SafeDraftRecycleFolder     = ".huahua-草稿回收"
	PortableAssetsSubdir       = "huahua_portable_assets"
	PortableManifestFilename   = "huahua_portable_manifest.json"
	PortableAssetPlaceholder   = "@@huahua/asset/"
	RestoredCollectedAssetDir  = "归集素材"
)

type PortableAssetManifest struct {
	SchemaVersion int               `json:"schemaVersion"`
	AssetMap      map[string]string `json:"assetMap"`   // original normalized path -> portable filename (<sha256><ext>)
	AssetSHA256   map[string]string `json:"assetSha256"` // portable filename -> sha256
	AssetBytes    int64             `json:"assetBytes"`
	CollectedAt   time.Time         `json:"collectedAt"`
}

type DraftLibraryOverview struct {
	LocalDrafts      []JianyingDraftHealthItem `json:"localDrafts"`
	ArchivedItems    []*LibraryArchiveEntry    `json:"archivedItems"`
	RecycledItems    []*RecycledDraftRecord    `json:"recycledItems"`
	LibraryScriptReady bool                    `json:"libraryScriptReady,omitempty"`
}

func (s *Service) ScanDraftLibraryOverview(userID, rawDraftsRoot string) (*DraftLibraryOverview, error) {
	absRoot, userRoot, err := s.resolveDefaultOrExplicitDraftsRoot(userID, rawDraftsRoot)
	if err != nil {
		return nil, err
	}
	allDirs, err := discoverDraftDirectories(absRoot, userRoot, s.sandbox.IsServerMode())
	if err != nil {
		return nil, err
	}
	var dirs []string
	for _, d := range allDirs {
		if strings.Contains(d, SafeDraftRecycleFolder) || strings.Contains(d, ".huahua-batch-backups") {
			continue
		}
		dirs = append(dirs, d)
	}

	s.mu.Lock()
	archivedByName := make(map[string][]*LibraryArchiveEntry)
	var archivedList []*LibraryArchiveEntry
	for _, a := range s.data.LibraryArchives {
		if a.OwnerUserID == userID || !s.sandbox.IsServerMode() {
			cp := *a
			archivedList = append(archivedList, &cp)
			key := strings.ToLower(strings.TrimSpace(cp.DraftName))
			archivedByName[key] = append(archivedByName[key], &cp)
		}
	}
	var recycledList []*RecycledDraftRecord
	for _, r := range s.data.RecycledDrafts {
		if (r.OwnerUserID == userID || !s.sandbox.IsServerMode()) && !r.Restored {
			cp := *r
			recycledList = append(recycledList, &cp)
		}
	}
	s.mu.Unlock()

	sort.Slice(archivedList, func(i, j int) bool { return archivedList[i].CreatedAt.After(archivedList[j].CreatedAt) })
	sort.Slice(recycledList, func(i, j int) bool { return recycledList[i].RecycledAt.After(recycledList[j].RecycledAt) })

	scanned := make([]JianyingDraftHealthItem, 0, len(dirs))
	if len(dirs) > 0 {
		searchRoots := collectToolSearchRoots(s.stateDir)
		rootIndexMeta := loadParentRootMetaLookup(absRoot)
		results := make([]JianyingDraftHealthItem, len(dirs))
		valid := make([]bool, len(dirs))

		workers := draftScanWorkerCount(len(dirs))
		jobs := make(chan int, len(dirs))
		for i := range dirs {
			jobs <- i
		}
		close(jobs)

		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for idx := range jobs {
					d := dirs[idx]
					item, missUnused, iErr := s.inspectSingleDraftDetailed(userID, d, searchRoots, rootIndexMeta)
					if iErr != nil {
						continue
					}
					matchedBundleHash := matchArchivedDraftFast(d, archivedByName)
					if matchedBundleHash != "" {
						item.BundleSHA256 = matchedBundleHash
					}
					switch {
					case item.MissingInUseCount > 0:
						item.LibraryStatus = "缺在用素材"
					case missUnused > 0:
						item.LibraryStatus = "待补素材"
					case matchedBundleHash != "":
						item.LibraryStatus = "已有同步"
					default:
						item.LibraryStatus = "新增"
					}
					results[idx] = item
					valid[idx] = true
				}
			}()
		}
		wg.Wait()

		for i := range results {
			if valid[i] {
				scanned = append(scanned, results[i])
			}
		}
	}

	libReady := false
	if !s.sandbox.IsServerMode() {
		libReady = s.DiscoverEditingTools().DraftLibrary.Available
	}

	return &DraftLibraryOverview{
		LocalDrafts:        scanned,
		ArchivedItems:      archivedList,
		RecycledItems:      recycledList,
		LibraryScriptReady: libReady,
	}, nil
}

// matchArchivedDraftFast checks whether draftDir matches an archived entry by hashing ONLY its small
// JSON metadata files (<8MB) against LibraryArchiveEntry.FileHashes (avoiding multi-GB video hashing on scan).
func matchArchivedDraftFast(draftDir string, archivedByName map[string][]*LibraryArchiveEntry) string {
	if len(archivedByName) == 0 {
		return ""
	}
	candKey := strings.ToLower(sanitizeFileName(filepath.Base(draftDir)))
	candidates := archivedByName[candKey]
	if len(candidates) == 0 {
		rawKey := strings.ToLower(strings.TrimSpace(filepath.Base(draftDir)))
		candidates = archivedByName[rawKey]
	}
	if len(candidates) == 0 {
		return ""
	}
	var jsonHashes map[string]string
	for _, marker := range []string{"draft_content.json", "draft_info.json", "draft_meta_info.json"} {
		p := filepath.Join(draftDir, marker)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Size() <= 16<<20 {
			if h, _, hErr := fullFileSHA256(p); hErr == nil {
				if jsonHashes == nil {
					jsonHashes = make(map[string]string, 3)
				}
				jsonHashes[marker] = h
			}
		}
	}
	for _, arch := range candidates {
		if len(arch.FileHashes) == 0 {
			return arch.BundleSHA256
		}
		checkedAny := false
		allMatch := true
		for marker, gotHash := range jsonHashes {
			if wantHash, ok := arch.FileHashes[marker]; ok && wantHash != "" {
				checkedAny = true
				if !strings.EqualFold(wantHash, gotHash) {
					allMatch = false
					break
				}
			}
		}
		if checkedAny && allMatch {
			return arch.BundleSHA256
		}
	}
	return ""
}

type ArchiveDraftRequest struct {
	DraftDir     string `json:"draftDir"`
	DramaTitle   string `json:"dramaTitle"`
	EpisodeLabel string `json:"episodeLabel"`
	Author       string `json:"author"`
}

// ArchiveDraftToLibrary archives a Jianying draft with full SHA-256 verification AND collects all
// referenced external media files into `huahua_portable_assets/` with portable path remap metadata
// so cross-PC restore NEVER drops external videos/audios/images!
func (s *Service) ArchiveDraftToLibrary(userID string, req ArchiveDraftRequest) (*LibraryArchiveEntry, error) {
	if strings.TrimSpace(req.DraftDir) == "" {
		return nil, ErrSandboxBadPath
	}
	// High #3: Forbid archiving userRoot (".") itself!
	absDraft, err := s.sandbox.ResolveStrictChildPath(userID, req.DraftDir, "")
	if err != nil {
		return nil, err
	}
	if !hasAnyDraftContentFile(absDraft) {
		return nil, errors.New("所选目录不是有效的剪映草稿（缺少 draft_content.json / draft_info.json / draft_meta_info.json）")
	}

	userRoot, err := s.sandbox.UserRoot(userID)
	if err != nil {
		return nil, err
	}
	bundleHash, fileHashes, totalBytes, _ := computeDraftManifestAndMissing(s.sandbox, userID, absDraft)
	draftName := sanitizeFileName(filepath.Base(absDraft))
	if draftName == "" {
		draftName = "归档草稿"
	}
	epLabel := strings.TrimSpace(req.EpisodeLabel)
	if epLabel == "" {
		if epNum, ok := ParseEpisodeNumber(draftName); ok {
			epLabel = fmt.Sprintf("第%02d集", epNum)
		} else {
			epLabel = "单集"
		}
	}

	entryID := "lib_" + newHexID(7)
	archiveDir := filepath.Join(userRoot, "draft_library", entryID+"_"+draftName)
	if s.sandbox.IsServerMode() && !isStrictChildOfRoot(userRoot, archiveDir) {
		return nil, ErrSandboxForbidden
	}
	if err := copyDirectoryRecursive(absDraft, archiveDir); err != nil {
		return nil, fmt.Errorf("归档复制草稿包失败: %w", err)
	}

	// Collect ALL referenced external media assets into `huahua_portable_assets/` using 8MB streaming copy!
	portableManifest := PortableAssetManifest{
		SchemaVersion: 1,
		AssetMap:      make(map[string]string),
		AssetSHA256:   make(map[string]string),
		CollectedAt:   time.Now(),
	}
	searchRoots := collectToolSearchRoots(s.stateDir)
	if rawDraft, rErr := timeline.LoadRawJianyingDraft(absDraft, searchRoots...); rErr == nil {
		assetsDir := filepath.Join(archiveDir, PortableAssetsSubdir)
		for _, entry := range timeline.RawExtractMediaEntries(rawDraft.Doc) {
			origPath := strings.TrimSpace(entry.Path)
			if origPath == "" {
				continue
			}
			safeAbs, exists := s.sandbox.CheckEmbeddedMaterialFile(userID, origPath)
			if !exists {
				continue
			}
			// Skip files already inside absDraft (they were copied by copyDirectoryRecursive)
			if isWithinRoot(absDraft, safeAbs) {
				continue
			}
			shaHex, sz, hErr := fullFileSHA256(safeAbs)
			if hErr != nil {
				continue
			}
			ext := strings.ToLower(filepath.Ext(safeAbs))
			if len(ext) > 12 {
				ext = ""
			}
			portableName := shaHex + ext
			dstAsset := filepath.Join(assetsDir, portableName)
			if !isRegularFile(dstAsset) {
				if cErr := copyFileBuffer8MB(safeAbs, dstAsset); cErr != nil {
					return nil, fmt.Errorf("归集外部素材 [%s] 失败: %w", filepath.Base(safeAbs), cErr)
				}
				portableManifest.AssetBytes += sz
			}
			portableManifest.AssetMap[origPath] = portableName
			portableManifest.AssetMap[filepath.ToSlash(origPath)] = portableName
			portableManifest.AssetSHA256[portableName] = shaHex
		}
		if len(portableManifest.AssetSHA256) > 0 {
			pmBytes, _ := json.MarshalIndent(portableManifest, "", "  ")
			_ = writeAtomicFile(filepath.Join(archiveDir, PortableManifestFilename), pmBytes)
		}
	}

	manifestData, _ := json.MarshalIndent(map[string]any{
		"bundleSha256":        bundleHash,
		"files":               fileHashes,
		"totalBytes":          totalBytes + portableManifest.AssetBytes,
		"collectedAssetCount": len(portableManifest.AssetSHA256),
		"collectedAssetBytes": portableManifest.AssetBytes,
	}, "", "  ")
	_ = os.WriteFile(filepath.Join(archiveDir, "huahua_sha256_manifest.json"), manifestData, 0o644)

	item, _ := s.inspectSingleDraft(userID, absDraft)
	entry := &LibraryArchiveEntry{
		ID:             entryID,
		OwnerUserID:    userID,
		DramaTitle:     defaultText(req.DramaTitle, draftName),
		EpisodeLabel:   epLabel,
		DraftName:      draftName,
		Author:         defaultText(req.Author, userID),
		BundleSHA256:   bundleHash,
		FileHashes:     fileHashes,
		TotalBytes:     totalBytes + portableManifest.AssetBytes,
		DurationUs:     item.DurationUs,
		ArchiveDir:     archiveDir,
		ArchiveDisplay: s.sandbox.DisplayPath(userID, archiveDir),
		CreatedAt:      time.Now(),
	}

	s.mu.Lock()
	s.data.LibraryArchives[entry.ID] = entry
	_ = s.saveLocked()
	s.mu.Unlock()
	return entry, nil
}

// RestoreDraftFromLibrary verifies SHA-256 integrity, unpacks collected external assets into `归集素材/`,
// and losslessly remaps every material path inside draft_content.json so the draft opens cleanly on ANY machine!
func (s *Service) RestoreDraftFromLibrary(userID, archiveID, targetDraftsRoot string) (string, error) {
	userRoot, err := s.sandbox.UserRoot(userID)
	if err != nil {
		return "", err
	}
	absTargetRoot, err := s.sandbox.ResolvePath(userID, targetDraftsRoot, "drafts")
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	entry, ok := s.data.LibraryArchives[strings.TrimSpace(archiveID)]
	if !ok {
		s.mu.Unlock()
		return "", ErrProjectNotFound
	}
	if s.sandbox.IsServerMode() && entry.OwnerUserID != userID {
		s.mu.Unlock()
		return "", ErrProjectForbidden
	}
	entryCopy := *entry
	s.mu.Unlock()

	safeName := sanitizeFileName(entryCopy.DraftName)
	if safeName == "" {
		safeName = "还原草稿_" + entryCopy.ID
	}
	destDir := filepath.Join(absTargetRoot, safeName)
	stageDir := filepath.Join(absTargetRoot, ".huahua-lib-restore-"+newHexID(6))
	if s.sandbox.IsServerMode() && (!isStrictChildOfRoot(userRoot, destDir) || !isStrictChildOfRoot(userRoot, stageDir)) {
		return "", ErrSandboxForbidden
	}

	if err := os.MkdirAll(absTargetRoot, 0o755); err != nil {
		return "", err
	}
	if err := copyDirectoryRecursive(entryCopy.ArchiveDir, stageDir); err != nil {
		return "", fmt.Errorf("还原草稿包失败: %w", err)
	}
	_ = os.Remove(filepath.Join(stageDir, "huahua_sha256_manifest.json"))

	// Verify core draft bundle SHA-256 integrity BEFORE relocating collected external assets
	restoredHash, _, _, _ := computeDraftManifestAndMissing(s.sandbox, userID, stageDir)
	if restoredHash != entryCopy.BundleSHA256 {
		_ = os.RemoveAll(stageDir)
		return "", errors.New("SHA-256 完整性校验未通过，已中止还原")
	}

	// Restore collected external assets into `归集素材/` and losslessly remap paths in draft JSON!
	portableManifestPath := filepath.Join(stageDir, PortableManifestFilename)
	portableAssetsSrc := filepath.Join(stageDir, PortableAssetsSubdir)
	if pmRaw, pErr := os.ReadFile(portableManifestPath); pErr == nil {
		var pm PortableAssetManifest
		if json.Unmarshal(pmRaw, &pm) == nil && len(pm.AssetSHA256) > 0 {
			collectedDir := filepath.Join(stageDir, RestoredCollectedAssetDir)
			if err := os.MkdirAll(collectedDir, 0o755); err != nil {
				_ = os.RemoveAll(stageDir)
				return "", err
			}
			for assetName, wantSHA := range pm.AssetSHA256 {
				srcF := filepath.Join(portableAssetsSrc, assetName)
				gotSHA, _, hErr := fullFileSHA256(srcF)
				if hErr != nil || gotSHA != wantSHA {
					_ = os.RemoveAll(stageDir)
					return "", fmt.Errorf("归集外部素材 SHA-256 校验失败: %s", assetName)
				}
				dstF := filepath.Join(collectedDir, assetName)
				if err := os.Rename(srcF, dstF); err != nil {
					if cErr := copyFileBuffer8MB(srcF, dstF); cErr != nil {
						_ = os.RemoveAll(stageDir)
						return "", cErr
					}
				}
			}

			// Losslessly remap material paths inside restored draft_content.json to point to destDir/归集素材/<asset>
			searchRoots := collectToolSearchRoots(s.stateDir)
			if rawDraft, rErr := timeline.LoadRawJianyingDraft(stageDir, searchRoots...); rErr == nil {
				timeline.RawRemapAllPathFields(rawDraft.Doc, func(_, orig string) string {
					mapped, ok := pm.AssetMap[orig]
					if !ok {
						mapped, ok = pm.AssetMap[filepath.ToSlash(orig)]
					}
					if !ok {
						return orig
					}
					finalAssetAbs := filepath.Join(destDir, RestoredCollectedAssetDir, mapped)
					if s.sandbox.IsServerMode() {
						return s.sandbox.DisplayPath(userID, finalAssetAbs)
					}
					return filepath.ToSlash(finalAssetAbs)
				})
				_ = timeline.SaveRawJianyingDraft(rawDraft)
			}
		}
		_ = os.Remove(portableManifestPath)
		_ = os.RemoveAll(portableAssetsSrc)
	}

	// Update draft_meta_info.json folder paths losslessly
	metaPath := filepath.Join(stageDir, "draft_meta_info.json")
	if mRaw, mErr := os.ReadFile(metaPath); mErr == nil {
		if mDoc, decErr := timeline.DecodeLosslessJSONObject(mRaw); decErr == nil {
			if s.sandbox.IsServerMode() {
				mDoc["draft_fold_path"] = s.sandbox.DisplayPath(userID, destDir)
				mDoc["draft_root_path"] = s.sandbox.DisplayPath(userID, absTargetRoot)
			} else {
				mDoc["draft_fold_path"] = filepath.ToSlash(destDir)
				mDoc["draft_root_path"] = filepath.ToSlash(absTargetRoot)
			}
			mDoc["tm_draft_modified"] = time.Now().UnixMicro()
			if enc, eErr := timeline.MarshalLosslessJSON(mDoc, true); eErr == nil {
				_ = writeAtomicFile(metaPath, enc)
			}
		}
	}

	_ = os.RemoveAll(destDir)
	if err := os.Rename(stageDir, destDir); err != nil {
		_ = os.RemoveAll(stageDir)
		return "", err
	}
	// If restoring into a Jianying root (or a directory already carrying root_meta_info.json), auto-register in all_draft_store
	if !s.sandbox.IsServerMode() {
		if isRegularFile(filepath.Join(absTargetRoot, "root_meta_info.json")) || isKnownJianyingDraftRoot(absTargetRoot) {
			_ = timeline.UpsertDraftInRootMetaInfo(destDir, absTargetRoot)
		}
	} else if isRegularFile(filepath.Join(absTargetRoot, "root_meta_info.json")) {
		_ = timeline.UpsertDraftInRootMetaInfo(destDir, absTargetRoot)
	}
	return s.sandbox.DisplayPath(userID, destDir), nil
}

func isKnownJianyingDraftRoot(absDir string) bool {
	for _, r := range timeline.DiscoverAllJianyingDraftRoots() {
		if strings.EqualFold(filepath.Clean(r), filepath.Clean(absDir)) {
			return true
		}
	}
	return false
}

// RunPortableLibraryPython invokes the migrated original `tools/jianying-draft-library/library.py`
// in local desktop mode when Python + library.py are present.
func (s *Service) RunPortableLibraryPython(ctx context.Context, request map[string]any) (any, error) {
	if s.sandbox.IsServerMode() {
		return nil, ErrSandboxForbidden
	}
	env := s.DiscoverEditingTools()
	if !env.DraftLibrary.Available {
		return nil, errors.New("未检测到可用的 tools/jianying-draft-library/library.py 或 Python 运行时")
	}
	tmpDir, err := os.MkdirTemp("", "hh-draftlib-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	reqFile := filepath.Join(tmpDir, "req.json")
	rb, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(reqFile, rb, 0o644); err != nil {
		return nil, err
	}

	runCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(runCtx, env.DraftLibrary.PythonExe, "-s", "-B", "-X", "utf8", env.DraftLibrary.ScriptPath, reqFile)
	cmd.Dir = filepath.Dir(env.DraftLibrary.ScriptPath)
	pyPath := env.DraftLibrary.DraftSplitDir
	if existing := os.Getenv("PYTHONPATH"); existing != "" && pyPath != "" {
		pyPath = pyPath + string(os.PathListSeparator) + existing
	}
	cmdEnv := append(os.Environ(), "PYTHONUTF8=1", "PYTHONIOENCODING=utf-8")
	if pyPath != "" {
		cmdEnv = append(cmdEnv, "PYTHONPATH="+pyPath)
	}
	cmd.Env = cmdEnv

	outBytes, runErr := cmd.CombinedOutput()
	lines := strings.Split(strings.TrimSpace(string(outBytes)), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		var parsed map[string]any
		if json.Unmarshal([]byte(line), &parsed) == nil {
			if errMsg, ok := parsed["error"].(string); ok && errMsg != "" {
				return nil, errors.New(errMsg)
			}
			if res, ok := parsed["result"]; ok {
				return res, nil
			}
		}
	}
	if runErr != nil {
		return nil, fmt.Errorf("library.py 执行失败: %w (%s)", runErr, strings.TrimSpace(string(outBytes)))
	}
	return nil, errors.New("library.py 未返回有效 JSON 结果")
}

// RecycleDraftSafely moves a draft into `.huahua-草稿回收` strictly inside userRoot (never touching userRoot itself!).
func (s *Service) RecycleDraftSafely(userID, rawDraftDir, reason string) (*RecycledDraftRecord, error) {
	if strings.TrimSpace(rawDraftDir) == "" {
		return nil, ErrSandboxBadPath
	}
	userRoot, err := s.sandbox.UserRoot(userID)
	if err != nil {
		return nil, err
	}
	// High #3: Reject "." / userRoot itself so userRoot can NEVER be moved or escaped!
	absDraft, err := s.sandbox.ResolveStrictChildPath(userID, rawDraftDir, "")
	if err != nil {
		return nil, err
	}
	isJunc, _ := detectJunctionOrSymlink(absDraft)
	if !isJunc && !hasAnyDraftContentFile(absDraft) {
		return nil, errors.New("目标草稿目录不存在或非有效剪映草稿")
	}
	if timeline.HasDraftLockFile(absDraft) {
		return nil, timeline.ErrDraftLocked
	}

	var recycleRoot string
	if s.sandbox.IsServerMode() {
		recycleRoot = filepath.Join(userRoot, SafeDraftRecycleFolder)
	} else {
		recycleRoot = filepath.Join(filepath.Dir(absDraft), SafeDraftRecycleFolder)
	}
	if err := os.MkdirAll(recycleRoot, 0o755); err != nil {
		return nil, err
	}
	recID := "rec_" + newHexID(6)
	draftName := sanitizeFileName(filepath.Base(absDraft))
	if draftName == "" {
		draftName = "draft"
	}
	recycleDest := filepath.Join(recycleRoot, recID+"_"+draftName)
	if s.sandbox.IsServerMode() && (!isStrictChildOfRoot(userRoot, absDraft) || !isStrictChildOfRoot(userRoot, recycleDest)) {
		return nil, ErrSandboxForbidden
	}

	if err := os.Rename(absDraft, recycleDest); err != nil {
		return nil, fmt.Errorf("移入安全草稿回收站失败: %w", err)
	}
	_ = timeline.RemoveDraftFromRootMetaInfo(absDraft, "", filepath.Dir(absDraft))

	rec := &RecycledDraftRecord{
		ID:              recID,
		OwnerUserID:     userID,
		DraftName:       draftName,
		OriginalPath:    absDraft,
		OriginalDisplay: s.sandbox.DisplayPath(userID, absDraft),
		RecyclePath:     recycleDest,
		RecycleDisplay:  s.sandbox.DisplayPath(userID, recycleDest),
		Reason:          defaultText(reason, "缺在用素材安全移入回收区"),
		RecycledAt:      time.Now(),
	}
	s.mu.Lock()
	s.data.RecycledDrafts[rec.ID] = rec
	_ = s.saveLocked()
	s.mu.Unlock()
	return rec, nil
}

// RecoverRecycledDraft restores a recycled draft from `.huahua-草稿回收` back to its exact original directory.
func (s *Service) RecoverRecycledDraft(userID, recycleID string) (*RecycledDraftRecord, error) {
	userRoot, err := s.sandbox.UserRoot(userID)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	rec, ok := s.data.RecycledDrafts[strings.TrimSpace(recycleID)]
	if !ok {
		s.mu.Unlock()
		return nil, ErrProjectNotFound
	}
	if rec.OwnerUserID != userID {
		s.mu.Unlock()
		return nil, ErrProjectForbidden
	}
	if rec.Restored {
		s.mu.Unlock()
		return nil, errors.New("该回收草稿已完成恢复")
	}
	origPath := rec.OriginalPath
	recPath := rec.RecyclePath
	s.mu.Unlock()

	if s.sandbox.IsServerMode() && (!isStrictChildOfRoot(userRoot, origPath) || !isStrictChildOfRoot(userRoot, recPath)) {
		return nil, ErrSandboxForbidden
	}

	if _, err := os.Stat(origPath); err == nil {
		return nil, fmt.Errorf("原位置已存在同名草稿 (%s)，为防覆盖请先移开同名目录", filepath.Base(origPath))
	}
	if err := os.MkdirAll(filepath.Dir(origPath), 0o755); err != nil {
		return nil, err
	}
	if err := os.Rename(recPath, origPath); err != nil {
		return nil, fmt.Errorf("从 .huahua-草稿回收 恢复原稿失败: %w", err)
	}
	if isRegularFile(filepath.Join(filepath.Dir(origPath), "root_meta_info.json")) {
		_ = timeline.UpsertDraftInRootMetaInfo(origPath, filepath.Dir(origPath))
	}

	s.mu.Lock()
	rec.Restored = true
	_ = s.saveLocked()
	cp := *rec
	s.mu.Unlock()
	return &cp, nil
}

// ============================================================================
// Batch Migrate (Zero-Space NTFS Junction), Multi-Delete & Open in Jianying
// ============================================================================

type BatchMigrateDraftsRequest struct {
	DraftPaths       []string `json:"draftPaths"`
	TargetRoot       string   `json:"targetRoot"`
	TargetDir        string   `json:"targetDir,omitempty"`
	Mode             string   `json:"mode,omitempty"`
	CleanSourceData  *bool    `json:"cleanSourceData,omitempty"`
	AutoCleanSource  *bool    `json:"autoCleanSource,omitempty"`
	CreateJunction   bool     `json:"createJunction"`
	RegisterJianying bool     `json:"registerJianying"`
}

type MigratedDraftItem struct {
	DraftName      string    `json:"draftName"`
	SourcePath     string    `json:"sourcePath"`
	TargetPath     string    `json:"targetPath"`
	IsJunction     bool      `json:"isJunction"`
	SourceCleaned  bool      `json:"sourceCleaned"`
	RegisteredRoot string    `json:"registeredRoot,omitempty"`
	SizeBytes      int64     `json:"sizeBytes"`
	MigratedAt     time.Time `json:"migratedAt"`
}

type BatchMigrateDraftsResult struct {
	OK            bool                `json:"ok"`
	MigratedCount int                 `json:"migratedCount"`
	FreedBytes    int64               `json:"freedBytes"`
	CleanedBytes  int64               `json:"cleanedBytes"`
	IndexFile     string              `json:"indexFile,omitempty"`
	Items         []MigratedDraftItem `json:"items"`
	Errors        []string            `json:"errors,omitempty"`
}

func createDirectoryJunctionOrSymlink(linkPath, targetDir string) error {
	if runtime.GOOS == "windows" {
		cmd := exec.Command("cmd", "/c", "mklink", "/J", linkPath, targetDir)
		if out, err := cmd.CombinedOutput(); err == nil {
			return nil
		} else {
			if sErr := os.Symlink(targetDir, linkPath); sErr == nil {
				return nil
			}
			return fmt.Errorf("创建目录软链接(mklink /J)失败: %v (%s)", err, strings.TrimSpace(string(out)))
		}
	}
	return os.Symlink(targetDir, linkPath)
}

func copyDraftDirectoryVerified(srcDir, dstDir string) (int64, error) {
	srcSize, _ := fastDraftSizeAndModTime(srcDir)
	stageDst := dstDir + ".copying-" + newHexID(4)
	_ = os.RemoveAll(stageDst)
	if err := copyDirectoryRecursive(srcDir, stageDst); err != nil {
		_ = os.RemoveAll(stageDst)
		return 0, fmt.Errorf("拷贝草稿失败: %w", err)
	}
	dstSize, _ := fastDraftSizeAndModTime(stageDst)
	if !hasAnyDraftContentFile(stageDst) || dstSize < srcSize {
		_ = os.RemoveAll(stageDst)
		return 0, fmt.Errorf("拷贝完整性校验未通过 (原大小 %d, 目标 %d)", srcSize, dstSize)
	}
	if err := os.Rename(stageDst, dstDir); err != nil {
		_ = os.RemoveAll(stageDst)
		return 0, fmt.Errorf("提交目标草稿目录失败: %w", err)
	}
	return dstSize, nil
}

func moveDraftDirectoryVerified(srcDir, dstDir string) (int64, error) {
	srcSize, _ := fastDraftSizeAndModTime(srcDir)
	if err := os.Rename(srcDir, dstDir); err == nil {
		return srcSize, nil
	}
	// Cross-volume fallback: copy with 8MB buffer -> verify size & content markers -> delete original
	dstSize, err := copyDraftDirectoryVerified(srcDir, dstDir)
	if err != nil {
		return 0, err
	}
	if err := os.RemoveAll(srcDir); err != nil {
		return dstSize, fmt.Errorf("草稿已安全拷贝至目标盘，但清理原目录失败: %w", err)
	}
	return dstSize, nil
}

// BatchMigrateDrafts moves one or more Jianying draft folders to targetRoot (e.g. D:\ or E:\ drive),
// optionally leaving an NTFS directory junction (`mklink /J`) at the original C:\ path so Jianying Pro
// keeps editing seamlessly while freeing 100% of C:\ disk space, and writes `huahua_migrated_index.json`.
func (s *Service) BatchMigrateDrafts(userID string, req BatchMigrateDraftsRequest) (*BatchMigrateDraftsResult, error) {
	if len(req.DraftPaths) == 0 {
		return nil, errors.New("请至少选择一个要迁移的剪映草稿")
	}
	if strings.TrimSpace(req.TargetRoot) == "" && strings.TrimSpace(req.TargetDir) != "" {
		req.TargetRoot = req.TargetDir
	}
	if strings.TrimSpace(req.TargetRoot) == "" {
		return nil, errors.New("请选择目标迁移磁盘目录 (targetRoot)")
	}
	userRoot, err := s.sandbox.UserRoot(userID)
	if err != nil {
		return nil, err
	}
	absTargetRoot, err := s.sandbox.ResolveStrictChildPath(userID, req.TargetRoot, "")
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(absTargetRoot, 0o755); err != nil {
		return nil, fmt.Errorf("创建目标迁移目录失败: %w", err)
	}

	res := &BatchMigrateDraftsResult{
		OK:    true,
		Items: []MigratedDraftItem{},
	}

	for _, rawPath := range req.DraftPaths {
		if strings.TrimSpace(rawPath) == "" {
			continue
		}
		absSrc, rErr := s.sandbox.ResolveStrictChildPath(userID, rawPath, "")
		if rErr != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", rawPath, rErr))
			continue
		}
		if s.sandbox.IsServerMode() && !isStrictChildOfRoot(userRoot, absSrc) {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", rawPath, ErrSandboxForbidden))
			continue
		}
		baseName := filepath.Base(absSrc)
		if isJunc, existingTarget := detectJunctionOrSymlink(absSrc); isJunc {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: 已是目录软链接/联接点 (%s)，无需重复迁移", baseName, existingTarget))
			continue
		}
		if !hasAnyDraftContentFile(absSrc) {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: 不是有效的剪映草稿目录", baseName))
			continue
		}
		if timeline.HasDraftLockFile(absSrc) {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", baseName, timeline.ErrDraftLocked))
			continue
		}
		if strings.EqualFold(filepath.Clean(filepath.Dir(absSrc)), filepath.Clean(absTargetRoot)) {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: 已位于目标目录中", baseName))
			continue
		}

		dstDir := filepath.Join(absTargetRoot, baseName)
		if _, statErr := os.Stat(dstDir); statErr == nil {
			dstDir = filepath.Join(absTargetRoot, fmt.Sprintf("%s_%s", baseName, time.Now().Format("20060102_150405")))
		}
		if s.sandbox.IsServerMode() && !isStrictChildOfRoot(userRoot, dstDir) {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", baseName, ErrSandboxForbidden))
			continue
		}

		cleanSource := true
		if req.CleanSourceData != nil {
			cleanSource = *req.CleanSourceData
		} else if req.AutoCleanSource != nil {
			cleanSource = *req.AutoCleanSource
		}
		if strings.EqualFold(strings.TrimSpace(req.Mode), "copy") && !req.CreateJunction && req.CleanSourceData == nil && req.AutoCleanSource == nil {
			cleanSource = false
		}

		origParent := filepath.Dir(absSrc)
		var movedBytes int64
		var mErr error
		if cleanSource || req.CreateJunction {
			movedBytes, mErr = moveDraftDirectoryVerified(absSrc, dstDir)
		} else {
			movedBytes, mErr = copyDraftDirectoryVerified(absSrc, dstDir)
		}
		if mErr != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", baseName, mErr))
			continue
		}

		juncCreated := false
		if req.CreateJunction && (cleanSource || req.CreateJunction) {
			if jErr := createDirectoryJunctionOrSymlink(absSrc, dstDir); jErr != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: 已迁移至 %s，但创建原位联接点失败: %v", baseName, s.sandbox.DisplayPath(userID, dstDir), jErr))
			} else {
				juncCreated = true
			}
		}

		regRootDisp := ""
		if req.RegisterJianying {
			regDraftDir := dstDir
			regRoot := origParent
			if juncCreated || !cleanSource {
				regDraftDir = absSrc
			} else {
				_ = timeline.RemoveDraftFromRootMetaInfo(absSrc, "", origParent)
			}
			if isRegularFile(filepath.Join(regRoot, "root_meta_info.json")) || (!s.sandbox.IsServerMode() && isKnownJianyingDraftRoot(regRoot)) {
				if uErr := timeline.UpsertDraftInRootMetaInfo(regDraftDir, regRoot); uErr == nil {
					regRootDisp = s.sandbox.DisplayPath(userID, regRoot)
				}
			} else if !s.sandbox.IsServerMode() {
				if autoRoot := timeline.DiscoverJianyingDraftRoot(); autoRoot != "" {
					if uErr := timeline.UpsertDraftInRootMetaInfo(regDraftDir, autoRoot); uErr == nil {
						regRootDisp = autoRoot
					}
				}
			}
		}

		freedForItem := int64(0)
		if cleanSource || req.CreateJunction {
			freedForItem = movedBytes
		}
		item := MigratedDraftItem{
			DraftName:      baseName,
			SourcePath:     s.sandbox.DisplayPath(userID, absSrc),
			TargetPath:     s.sandbox.DisplayPath(userID, dstDir),
			IsJunction:     juncCreated,
			SourceCleaned:  cleanSource || req.CreateJunction,
			RegisteredRoot: regRootDisp,
			SizeBytes:      movedBytes,
			MigratedAt:     time.Now(),
		}
		res.Items = append(res.Items, item)
		res.MigratedCount++
		res.FreedBytes += freedForItem
		res.CleanedBytes += freedForItem
	}

	if len(res.Items) > 0 {
		idxPath := filepath.Join(absTargetRoot, "huahua_migrated_index.json")
		var existing []MigratedDraftItem
		if rawIdx, rErr := os.ReadFile(idxPath); rErr == nil {
			_ = json.Unmarshal(rawIdx, &existing)
		}
		existing = append(res.Items, existing...)
		if idxBytes, mErr := json.MarshalIndent(existing, "", "  "); mErr == nil {
			_ = writeAtomicFile(idxPath, idxBytes)
			res.IndexFile = s.sandbox.DisplayPath(userID, idxPath)
		}
	}
	if res.MigratedCount == 0 && len(res.Errors) > 0 {
		res.OK = false
		return res, errors.New(res.Errors[0])
	}
	return res, nil
}

type BatchDeleteDraftsRequest struct {
	DraftPaths []string `json:"draftPaths"`
	ArchiveIDs []string `json:"archiveIds,omitempty"`
	RecycleIDs []string `json:"recycleIds,omitempty"`
	Permanent  bool     `json:"permanent"`
	DraftsRoot string   `json:"draftsRoot,omitempty"`
	Reason     string   `json:"reason,omitempty"`
}

type BatchDeleteDraftsResult struct {
	OK            bool     `json:"ok"`
	DeletedCount  int      `json:"deletedCount"`
	RecycledCount int      `json:"recycledCount"`
	FreedBytes    int64    `json:"freedBytes"`
	DeletedPaths  []string `json:"deletedPaths"`
	Errors        []string `json:"errors,omitempty"`
}

// BatchDeleteDrafts performs multi-select safe recycle (`Permanent: false`) or permanent deletion (`Permanent: true`).
// CRITICAL SAFETY: When deleting a junction/symlink permanently, ONLY the junction link itself (`os.Remove`) is removed
// so the migrated target draft on D:/E: drive is NEVER destroyed!
func (s *Service) BatchDeleteDrafts(userID string, req BatchDeleteDraftsRequest) (*BatchDeleteDraftsResult, error) {
	if len(req.DraftPaths) == 0 && len(req.ArchiveIDs) == 0 && len(req.RecycleIDs) == 0 {
		return nil, errors.New("请至少选择一项要删除或移入回收站的草稿")
	}
	userRoot, err := s.sandbox.UserRoot(userID)
	if err != nil {
		return nil, err
	}
	var explicitRoot string
	if strings.TrimSpace(req.DraftsRoot) != "" {
		if r, rErr := s.sandbox.ResolvePath(userID, req.DraftsRoot, ""); rErr == nil {
			explicitRoot = r
		}
	}

	res := &BatchDeleteDraftsResult{
		OK:           true,
		DeletedPaths: []string{},
	}

	for _, rawPath := range req.DraftPaths {
		if strings.TrimSpace(rawPath) == "" {
			continue
		}
		if !req.Permanent {
			rec, rErr := s.RecycleDraftSafely(userID, rawPath, defaultText(req.Reason, "批量移入安全草稿回收区"))
			if rErr != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", rawPath, rErr))
				continue
			}
			res.RecycledCount++
			res.DeletedPaths = append(res.DeletedPaths, rec.OriginalDisplay)
			continue
		}

		absDraft, rErr := s.sandbox.ResolveStrictChildPath(userID, rawPath, "")
		if rErr != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", rawPath, rErr))
			continue
		}
		if s.sandbox.IsServerMode() && !isStrictChildOfRoot(userRoot, absDraft) {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", rawPath, ErrSandboxForbidden))
			continue
		}
		isJunc, _ := detectJunctionOrSymlink(absDraft)
		if !isJunc {
			if timeline.HasDraftLockFile(absDraft) {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", filepath.Base(absDraft), timeline.ErrDraftLocked))
				continue
			}
		}

		var sz int64
		if isJunc {
			// Unlink ONLY the junction/symlink; NEVER delete the linked target folder!
			if err := os.Remove(absDraft); err != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: 移除目录软链接失败: %v", filepath.Base(absDraft), err))
				continue
			}
		} else {
			sz, _ = fastDraftSizeAndModTime(absDraft)
			if err := os.RemoveAll(absDraft); err != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: 彻底删除失败: %v", filepath.Base(absDraft), err))
				continue
			}
		}
		_ = timeline.RemoveDraftFromRootMetaInfo(absDraft, "", filepath.Dir(absDraft))
		if explicitRoot != "" && !strings.EqualFold(explicitRoot, filepath.Dir(absDraft)) {
			_ = timeline.RemoveDraftFromRootMetaInfo(absDraft, "", explicitRoot)
		}
		res.DeletedCount++
		res.FreedBytes += sz
		res.DeletedPaths = append(res.DeletedPaths, s.sandbox.DisplayPath(userID, absDraft))
	}

	// Optional batch delete of archived entries
	if len(req.ArchiveIDs) > 0 {
		s.mu.Lock()
		for _, aid := range req.ArchiveIDs {
			aid = strings.TrimSpace(aid)
			entry, ok := s.data.LibraryArchives[aid]
			if !ok {
				continue
			}
			if s.sandbox.IsServerMode() && entry.OwnerUserID != userID {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", aid, ErrProjectForbidden))
				continue
			}
			if entry.ArchiveDir != "" && isStrictChildOfRoot(userRoot, entry.ArchiveDir) {
				sz, _ := fastDraftSizeAndModTime(entry.ArchiveDir)
				_ = os.RemoveAll(entry.ArchiveDir)
				res.FreedBytes += sz
			}
			delete(s.data.LibraryArchives, aid)
			res.DeletedCount++
			res.DeletedPaths = append(res.DeletedPaths, entry.ArchiveDisplay)
		}
		_ = s.saveLocked()
		s.mu.Unlock()
	}

	// Optional batch permanent purge of recycled entries
	if len(req.RecycleIDs) > 0 {
		s.mu.Lock()
		for _, rid := range req.RecycleIDs {
			rid = strings.TrimSpace(rid)
			rec, ok := s.data.RecycledDrafts[rid]
			if !ok {
				continue
			}
			if s.sandbox.IsServerMode() && rec.OwnerUserID != userID {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", rid, ErrProjectForbidden))
				continue
			}
			if rec.RecyclePath != "" && (!s.sandbox.IsServerMode() || isStrictChildOfRoot(userRoot, rec.RecyclePath)) {
				if isJ, _ := detectJunctionOrSymlink(rec.RecyclePath); isJ {
					_ = os.Remove(rec.RecyclePath)
				} else {
					sz, _ := fastDraftSizeAndModTime(rec.RecyclePath)
					_ = os.RemoveAll(rec.RecyclePath)
					res.FreedBytes += sz
				}
			}
			delete(s.data.RecycledDrafts, rid)
			res.DeletedCount++
			res.DeletedPaths = append(res.DeletedPaths, rec.RecycleDisplay)
		}
		_ = s.saveLocked()
		s.mu.Unlock()
	}

	if res.DeletedCount == 0 && res.RecycledCount == 0 && len(res.Errors) > 0 {
		res.OK = false
		return res, errors.New(res.Errors[0])
	}
	return res, nil
}

type OpenDraftInJianyingRequest struct {
	DraftPath  string `json:"draftPath"`
	DraftsRoot string `json:"draftsRoot,omitempty"`
	Launch     *bool  `json:"launch,omitempty"`
}

type OpenDraftInJianyingResult struct {
	OK         bool   `json:"ok"`
	DraftName  string `json:"draftName"`
	DraftPath  string `json:"draftPath"`
	DraftsRoot string `json:"draftsRoot"`
	Registered bool   `json:"registered"`
	Launched   bool   `json:"launched"`
	ExePath    string `json:"exePath,omitempty"`
	Message    string `json:"message"`
}

// OpenDraftInJianying ensures draftPath is registered at the top of Jianying Pro's `root_meta_info.json`
// (`all_draft_store`) and launches `JianyingPro.exe` if installed on the local workstation.
func (s *Service) OpenDraftInJianying(userID string, req OpenDraftInJianyingRequest) (*OpenDraftInJianyingResult, error) {
	if strings.TrimSpace(req.DraftPath) == "" {
		return nil, ErrSandboxBadPath
	}
	userRoot, err := s.sandbox.UserRoot(userID)
	if err != nil {
		return nil, err
	}
	absDraft, err := s.sandbox.ResolveStrictChildPath(userID, req.DraftPath, "")
	if err != nil {
		return nil, err
	}
	if s.sandbox.IsServerMode() && !isStrictChildOfRoot(userRoot, absDraft) {
		return nil, ErrSandboxForbidden
	}
	if !hasAnyDraftContentFile(absDraft) {
		return nil, errors.New("目标目录不是有效的剪映草稿")
	}

	var absRoot string
	if strings.TrimSpace(req.DraftsRoot) != "" {
		absRoot, err = s.sandbox.ResolvePath(userID, req.DraftsRoot, "")
		if err != nil {
			return nil, err
		}
	} else {
		parent := filepath.Dir(absDraft)
		if isRegularFile(filepath.Join(parent, "root_meta_info.json")) || s.sandbox.IsServerMode() {
			absRoot = parent
		} else if autoRoot := timeline.DiscoverJianyingDraftRoot(); autoRoot != "" {
			absRoot = autoRoot
		} else {
			absRoot = parent
		}
	}
	if s.sandbox.IsServerMode() && !isWithinRoot(userRoot, absRoot) {
		return nil, ErrSandboxForbidden
	}

	if err := timeline.UpsertDraftInRootMetaInfo(absDraft, absRoot); err != nil {
		return nil, fmt.Errorf("注册剪映草稿索引 root_meta_info.json 失败: %w", err)
	}

	shouldLaunch := !s.sandbox.IsServerMode()
	if req.Launch != nil {
		shouldLaunch = *req.Launch && !s.sandbox.IsServerMode()
	}

	launched := false
	exePath := ""
	msg := fmt.Sprintf("草稿「%s」已同步至剪映草稿列表顶部", filepath.Base(absDraft))
	if !s.sandbox.IsServerMode() {
		exePath = timeline.DiscoverJianyingProExe()
		if shouldLaunch && exePath != "" {
			if _, lErr := timeline.LaunchJianyingPro(); lErr == nil {
				launched = true
				msg = fmt.Sprintf("草稿「%s」已置顶登记并成功拉起剪映专业版", filepath.Base(absDraft))
			} else {
				msg = fmt.Sprintf("草稿「%s」已登记至剪映索引（拉起剪映提示：%v）", filepath.Base(absDraft), lErr)
			}
		}
	}

	return &OpenDraftInJianyingResult{
		OK:         true,
		DraftName:  filepath.Base(absDraft),
		DraftPath:  s.sandbox.DisplayPath(userID, absDraft),
		DraftsRoot: s.sandbox.DisplayPath(userID, absRoot),
		Registered: true,
		Launched:   launched,
		ExePath:    exePath,
		Message:    msg,
	}, nil
}

// ============================================================================
// Helpers for Jianying Draft Inspection & Atomic Operations
// ============================================================================

func hasAnyDraftContentFile(dir string) bool {
	return isRegularFile(filepath.Join(dir, "draft_content.json")) ||
		isRegularFile(filepath.Join(dir, "draft_info.json")) ||
		isRegularFile(filepath.Join(dir, "draft_meta_info.json"))
}

func isSkippedDraftSubfolderName(name string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	switch strings.ToLower(name) {
	case strings.ToLower(SafeDraftRecycleFolder),
		"resources",
		"common_attachment",
		"matting",
		"smart_crop",
		"subdraft",
		"adjust_mask",
		"qr_upload",
		strings.ToLower(PortableAssetsSubdir),
		strings.ToLower(RestoredCollectedAssetDir):
		return true
	}
	return false
}

func isDirOrLinkedDir(path string, entry os.DirEntry) bool {
	if entry.IsDir() {
		return true
	}
	if entry.Type()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		if fi, err := os.Stat(path); err == nil && fi.IsDir() {
			return true
		}
	}
	return false
}

func detectJunctionOrSymlink(path string) (bool, string) {
	lfi, err := os.Lstat(path)
	if err != nil {
		return false, ""
	}
	if lfi.Mode()&(os.ModeSymlink|os.ModeIrregular) == 0 {
		return false, ""
	}
	if target, rErr := os.Readlink(path); rErr == nil && strings.TrimSpace(target) != "" {
		// Strip Windows NT prefix `\??\` if returned by Readlink on an NTFS junction
		cleanTarget := strings.TrimPrefix(strings.TrimSpace(target), `\??\`)
		return true, cleanTarget
	}
	if resolved, eErr := filepath.EvalSymlinks(path); eErr == nil && !strings.EqualFold(filepath.Clean(resolved), filepath.Clean(path)) {
		return true, resolved
	}
	return true, ""
}

func discoverDraftDirectories(absRoot, userRoot string, isServerMode bool) ([]string, error) {
	info, err := os.Stat(absRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return []string{}, nil
		}
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("所选路径不是文件夹")
	}

	// High #3: In --mode server, userRoot itself is NEVER allowed to act as a single draft directory!
	canBeSingleDraft := !isServerMode || isStrictChildOfRoot(userRoot, absRoot)
	if canBeSingleDraft && hasAnyDraftContentFile(absRoot) {
		return []string{absRoot}, nil
	}

	entries, err := os.ReadDir(absRoot)
	if err != nil {
		return nil, err
	}
	var out []string
	seen := make(map[string]bool)
	addDir := func(p string) {
		key := strings.ToLower(filepath.Clean(p))
		if !seen[key] {
			seen[key] = true
			out = append(out, p)
		}
	}

	for _, e := range entries {
		if isSkippedDraftSubfolderName(e.Name()) {
			continue
		}
		sub := filepath.Join(absRoot, e.Name())
		if !isDirOrLinkedDir(sub, e) {
			continue
		}
		if isServerMode {
			if !isStrictChildOfRoot(userRoot, sub) || verifySymlinkConfinement(userRoot, sub) != nil {
				continue
			}
		}
		if hasAnyDraftContentFile(sub) {
			addDir(sub)
			continue
		}
		// Depth-2 scan for grouped draft folders (e.g. drama project subfolders containing episode drafts)
		subEntries, subErr := os.ReadDir(sub)
		if subErr != nil {
			continue
		}
		for _, se := range subEntries {
			if isSkippedDraftSubfolderName(se.Name()) {
				continue
			}
			sub2 := filepath.Join(sub, se.Name())
			if !isDirOrLinkedDir(sub2, se) {
				continue
			}
			if isServerMode {
				if !isStrictChildOfRoot(userRoot, sub2) || verifySymlinkConfinement(userRoot, sub2) != nil {
					continue
				}
			}
			if hasAnyDraftContentFile(sub2) {
				addDir(sub2)
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

type fallbackDraftMeta struct {
	DraftName  string
	DurationUs int64
	ModifiedAt string
}

func loadParentRootMetaLookup(absRoot string) map[string]fallbackDraftMeta {
	lookup := make(map[string]fallbackDraftMeta)
	raw, err := os.ReadFile(filepath.Join(absRoot, "root_meta_info.json"))
	if err != nil || len(raw) == 0 {
		return lookup
	}
	var doc map[string]any
	if json.Unmarshal(raw, &doc) != nil || doc == nil {
		return lookup
	}
	store, _ := doc["all_draft_store"].([]any)
	for _, item := range store {
		row, ok := item.(map[string]any)
		if !ok {
			continue
		}
		fold, _ := row["draft_fold_path"].(string)
		name, _ := row["draft_name"].(string)
		dur := parseMetaInt64(row["tm_duration"])
		modMicro := parseMetaInt64(row["tm_draft_modified"])
		var modStr string
		if modMicro > 0 {
			modStr = parseTimestampMicroOrSec(modMicro).UTC().Format(time.RFC3339)
		}
		entry := fallbackDraftMeta{
			DraftName:  strings.TrimSpace(name),
			DurationUs: dur,
			ModifiedAt: modStr,
		}
		if strings.TrimSpace(fold) != "" {
			cleanSlash := strings.ToLower(filepath.ToSlash(filepath.Clean(filepath.FromSlash(fold))))
			lookup[cleanSlash] = entry
			base := strings.ToLower(filepath.Base(filepath.FromSlash(fold)))
			if base != "" && base != "." {
				if _, exists := lookup["base:"+base]; !exists {
					lookup["base:"+base] = entry
				}
			}
		}
	}
	return lookup
}

func parseMetaInt64(v any) int64 {
	switch x := v.(type) {
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i
		}
		if f, err := x.Float64(); err == nil {
			return int64(f)
		}
	case float64:
		return int64(x)
	case int64:
		return x
	case int:
		return int64(x)
	case string:
		var parsed int64
		_, _ = fmt.Sscanf(strings.TrimSpace(x), "%d", &parsed)
		return parsed
	}
	return 0
}

func parseTimestampMicroOrSec(ts int64) time.Time {
	if ts > 1e14 {
		return time.UnixMicro(ts)
	}
	if ts > 1e11 {
		return time.UnixMilli(ts)
	}
	return time.Unix(ts, 0)
}

func fastDraftSizeAndModTime(dir string) (int64, time.Time) {
	var total int64
	var latest time.Time
	if fi, err := os.Stat(dir); err == nil {
		latest = fi.ModTime()
	}
	// Resolve symlink/junction root so WalkDir measures actual draft contents cleanly
	walkRoot := dir
	if isJ, target := detectJunctionOrSymlink(dir); isJ && target != "" {
		if fi, err := os.Stat(target); err == nil && fi.IsDir() {
			walkRoot = target
		}
	}
	_ = filepath.WalkDir(walkRoot, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			nameLower := strings.ToLower(d.Name())
			if nameLower == ".cache" || nameLower == "cache" || nameLower == ".locks" || nameLower == PortableAssetsSubdir {
				return filepath.SkipDir
			}
			return nil
		}
		if info, iErr := d.Info(); iErr == nil {
			total += info.Size()
			if info.ModTime().After(latest) {
				latest = info.ModTime()
			}
		}
		return nil
	})
	return total, latest
}

// inspectSingleDraft checks embedded material paths strictly via CheckEmbeddedMaterialFile (Critical #2: zero os.Stat oracle!)
// and reads the draft losslessly via LoadRawJianyingDraft (with draft_meta_info.json fallback for encrypted drafts).
func (s *Service) inspectSingleDraft(userID, dir string) (JianyingDraftHealthItem, error) {
	item, _, err := s.inspectSingleDraftDetailed(userID, dir, collectToolSearchRoots(s.stateDir), nil)
	return item, err
}

func (s *Service) inspectSingleDraftDetailed(userID, dir string, searchRoots []string, rootIndexMeta map[string]fallbackDraftMeta) (JianyingDraftHealthItem, int, error) {
	isJunc, linkedTarget := detectJunctionOrSymlink(dir)
	if s.sandbox.IsServerMode() && linkedTarget != "" {
		linkedTarget = s.sandbox.DisplayPath(userID, linkedTarget)
	}
	sizeBytes, modTime := fastDraftSizeAndModTime(dir)
	modAt := ""
	if !modTime.IsZero() {
		modAt = modTime.UTC().Format(time.RFC3339)
	}

	rawDraft, err := timeline.LoadRawJianyingDraft(dir, searchRoots...)
	if err != nil {
		// Fallback for encrypted Jianying 6+/7+ drafts (when jy-draftc.exe / videoeditor.dll is absent)
		// or drafts whose metadata lives in draft_meta_info.json / root_meta_info.json!
		metaItem, ok := s.fallbackInspectEncryptedOrMetaDraft(userID, dir, isJunc, linkedTarget, sizeBytes, modAt, rootIndexMeta)
		if ok {
			return metaItem, 0, nil
		}
		return JianyingDraftHealthItem{}, 0, err
	}
	sum := timeline.SummarizeRawDraft(rawDraft)

	var missingPaths []string
	missingUnused := 0
	for _, m := range timeline.RawExtractMediaEntries(rawDraft.Doc) {
		if strings.TrimSpace(m.Path) == "" {
			continue
		}
		if m.Category != "videos" && m.Category != "audios" {
			continue
		}
		_, exists := s.sandbox.CheckEmbeddedMaterialFile(userID, m.Path)
		if !exists {
			if sum.InUseMaterialIDs[m.ID] {
				disp := m.Path
				if s.sandbox.IsServerMode() {
					disp = filepath.Base(strings.ReplaceAll(m.Path, `\`, "/"))
				}
				missingPaths = append(missingPaths, disp)
			} else {
				missingUnused++
			}
		}
	}

	return JianyingDraftHealthItem{
		DraftName:         filepath.Base(dir),
		DraftPath:         s.sandbox.DisplayPath(userID, dir),
		Ratio:             sum.Ratio,
		Width:             sum.Width,
		Height:            sum.Height,
		DurationUs:        sum.DurationUs,
		VideoSegments:     sum.VideoSegments,
		AudioSegments:     sum.AudioSegments,
		SubtitleSegments:  sum.SubtitleSegments,
		MissingInUseCount: len(missingPaths),
		MissingPaths:      missingPaths,
		Locked:            timeline.HasDraftLockFile(dir),
		Encrypted:         sum.Encrypted,
		ContentFile:       sum.ContentFileName,
		IsJunction:        isJunc,
		LinkedTarget:      linkedTarget,
		SizeBytes:         sizeBytes,
		ModifiedAt:        modAt,
	}, missingUnused, nil
}

func (s *Service) fallbackInspectEncryptedOrMetaDraft(
	userID, dir string,
	isJunc bool,
	linkedTarget string,
	sizeBytes int64,
	defaultModAt string,
	rootIndexMeta map[string]fallbackDraftMeta,
) (JianyingDraftHealthItem, bool) {
	if !hasAnyDraftContentFile(dir) {
		return JianyingDraftHealthItem{}, false
	}
	contentFile := ""
	encrypted := false
	for _, cname := range []string{"draft_content.json", "draft_info.json"} {
		cp := filepath.Join(dir, cname)
		if isRegularFile(cp) {
			contentFile = cname
			if raw, err := os.ReadFile(cp); err == nil && len(strings.TrimSpace(string(raw))) > 0 {
				if _, decErr := timeline.DecodeLosslessJSONObject(raw); decErr != nil {
					encrypted = true
				}
			}
			break
		}
	}
	if contentFile == "" && isRegularFile(filepath.Join(dir, "draft_meta_info.json")) {
		contentFile = "draft_meta_info.json"
		encrypted = true
	}

	draftName := filepath.Base(dir)
	var durationUs int64
	modAt := defaultModAt

	if metaRaw, err := os.ReadFile(filepath.Join(dir, "draft_meta_info.json")); err == nil {
		if mDoc, decErr := timeline.DecodeLosslessJSONObject(metaRaw); decErr == nil {
			if n, _ := mDoc["draft_name"].(string); strings.TrimSpace(n) != "" {
				draftName = strings.TrimSpace(n)
			}
			if d := parseMetaInt64(mDoc["tm_duration"]); d > 0 {
				durationUs = d
			}
			if modMicro := parseMetaInt64(mDoc["tm_draft_modified"]); modMicro > 0 {
				modAt = parseTimestampMicroOrSec(modMicro).UTC().Format(time.RFC3339)
			}
		}
	}
	if rootIndexMeta != nil {
		slashKey := strings.ToLower(filepath.ToSlash(filepath.Clean(dir)))
		fb, ok := rootIndexMeta[slashKey]
		if !ok {
			fb, ok = rootIndexMeta["base:"+strings.ToLower(filepath.Base(dir))]
		}
		if ok {
			if draftName == filepath.Base(dir) && fb.DraftName != "" {
				draftName = fb.DraftName
			}
			if durationUs == 0 && fb.DurationUs > 0 {
				durationUs = fb.DurationUs
			}
			if fb.ModifiedAt != "" && modAt == defaultModAt {
				modAt = fb.ModifiedAt
			}
		}
	}

	return JianyingDraftHealthItem{
		DraftName:    draftName,
		DraftPath:    s.sandbox.DisplayPath(userID, dir),
		Ratio:        "9:16",
		DurationUs:   durationUs,
		Locked:       timeline.HasDraftLockFile(dir),
		Encrypted:    encrypted,
		ContentFile:  contentFile,
		IsJunction:   isJunc,
		LinkedTarget: linkedTarget,
		SizeBytes:    sizeBytes,
		ModifiedAt:   modAt,
	}, true
}

// computeDraftManifestAndMissing computes SHA-256 over draft files (excluding portable metadata/cache folders)
// and checks unused materials strictly via CheckEmbeddedMaterialFile (Critical #2).
func computeDraftManifestAndMissing(sb *SandboxResolver, userID, draftDir string) (bundleSHA256 string, fileHashes map[string]string, totalBytes int64, missingUnused int) {
	fileHashes = make(map[string]string)
	var relKeys []string

	_ = filepath.WalkDir(draftDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if d.Name() == PortableAssetsSubdir {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() == "huahua_sha256_manifest.json" || d.Name() == PortableManifestFilename {
			return nil
		}
		rel, rErr := filepath.Rel(draftDir, path)
		if rErr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		h, sz, hErr := fullFileSHA256(path)
		if hErr == nil {
			fileHashes[relSlash] = h
			totalBytes += sz
			relKeys = append(relKeys, relSlash)
		}
		return nil
	})

	sort.Strings(relKeys)
	agg := sha256.New()
	for _, k := range relKeys {
		_, _ = io.WriteString(agg, k+":"+fileHashes[k]+"\n")
	}
	bundleSHA256 = hex.EncodeToString(agg.Sum(nil))

	if rawDraft, rErr := timeline.LoadRawJianyingDraft(draftDir); rErr == nil {
		sum := timeline.SummarizeRawDraft(rawDraft)
		for _, m := range timeline.RawExtractMediaEntries(rawDraft.Doc) {
			if (m.Category == "videos" || m.Category == "audios") && strings.TrimSpace(m.Path) != "" && !sum.InUseMaterialIDs[m.ID] {
				if _, exists := sb.CheckEmbeddedMaterialFile(userID, m.Path); !exists {
					missingUnused++
				}
			}
		}
	}
	return bundleSHA256, fileHashes, totalBytes, missingUnused
}

// relocateMaterialPath safely relocates missing material paths inside absNewDir without ".." traversal or host path leakage (Critical #1).
func relocateMaterialPath(sb *SandboxResolver, userID, origPath, oldPrefix, absNewDir string, mediaByBase map[string]string) (string, bool) {
	p := strings.TrimSpace(origPath)
	if p == "" {
		return origPath, false
	}
	if _, alreadyValid := sb.CheckEmbeddedMaterialFile(userID, p); alreadyValid {
		return origPath, false
	}
	if oldPrefix != "" && absNewDir != "" {
		normP := strings.ReplaceAll(p, `\`, "/")
		normOld := strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(oldPrefix), `\`, "/"), "/")
		if normOld != "" && strings.HasPrefix(strings.ToLower(normP), strings.ToLower(normOld)) {
			rem := normP[len(normOld):]
			if rem == "" || strings.HasPrefix(rem, "/") {
				if cand, ok := sb.ResolveSafeRelocationCandidate(userID, absNewDir, rem); ok {
					return sb.DisplayPath(userID, cand), true
				}
			}
		}
	}
	normSlash := strings.ReplaceAll(p, `\`, "/")
	// Do not auto-match by basename if the embedded path explicitly attempted ".." traversal!
	for _, seg := range strings.Split(normSlash, "/") {
		if seg == ".." {
			return origPath, false
		}
	}
	baseLower := strings.ToLower(filepath.Base(normSlash))
	if baseLower != "" && baseLower != "." && baseLower != "/" {
		if matchedAbs, ok := mediaByBase[baseLower]; ok {
			return sb.DisplayPath(userID, matchedAbs), true
		}
	}
	return origPath, false
}

func extractTextFromJianyingMaterial(tm timeline.JianyingTextMaterial) string {
	if strings.TrimSpace(tm.RecognizeText) != "" {
		return tm.RecognizeText
	}
	var parsed struct {
		Text string `json:"text"`
	}
	if json.Unmarshal([]byte(tm.Content), &parsed) == nil && parsed.Text != "" {
		return parsed.Text
	}
	return tm.Content
}

func copyDirectoryRecursive(srcDir, dstDir string) error {
	buf := make([]byte, 8*1024*1024)
	return filepath.WalkDir(srcDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, rErr := filepath.Rel(srcDir, path)
		if rErr != nil {
			return rErr
		}
		target := filepath.Join(dstDir, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			return err
		}
		if _, err := io.CopyBuffer(out, in, buf); err != nil {
			_ = out.Close()
			return err
		}
		return out.Close()
	})
}

func writeAtomicFile(path string, data []byte) error {
	tmp := path + "." + newHexID(6) + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	_ = f.Sync()
	_ = f.Close()
	return os.Rename(tmp, path)
}
