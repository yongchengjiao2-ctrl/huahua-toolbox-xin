package editing

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/timeline"
)

// ============================================================================
// 6. 剪映一键处理 · 适配 6.0.1 (jianying-batch)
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
	LibraryStatus     string   `json:"libraryStatus,omitempty"`
	BundleSHA256      string   `json:"bundleSha256,omitempty"`
}

func (s *Service) ScanJianyingDrafts(userID, rawDraftsRoot string) ([]JianyingDraftHealthItem, error) {
	userRoot, err := s.sandbox.UserRoot(userID)
	if err != nil {
		return nil, err
	}
	absRoot, err := s.sandbox.ResolvePath(userID, rawDraftsRoot, "drafts")
	if err != nil {
		return nil, err
	}
	draftDirs, err := discoverDraftDirectories(absRoot, userRoot, s.sandbox.IsServerMode())
	if err != nil {
		return nil, err
	}

	var items []JianyingDraftHealthItem
	for _, dir := range draftDirs {
		item, err := s.inspectSingleDraft(userID, dir)
		if err != nil {
			continue
		}
		items = append(items, item)
	}
	return items, nil
}

type JianyingBatchApplyRequest struct {
	DraftsRoot        string   `json:"draftsRoot"`
	TargetDraftNames  []string `json:"targetDraftNames,omitempty"`
	CreateBackup      bool     `json:"createBackup"`
	TargetRatio       string   `json:"targetRatio,omitempty"` // optional: 9:16 | 16:9 | 4:5 | 1:1 | 4:3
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
	BackupPaths      []string `json:"backupPaths,omitempty"`
	UpdatedDrafts    []string `json:"updatedDrafts"`
}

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
		return nil, errors.New("所选目录下未找到包含 draft_content.json 的有效剪映 6.0.1 草稿子目录")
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

	res := &JianyingBatchApplyResult{}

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

		contentPath := filepath.Join(dir, "draft_content.json")
		rawBytes, err := os.ReadFile(contentPath)
		if err != nil {
			continue
		}
		var doc timeline.JianyingDraftContent
		if err := json.Unmarshal(rawBytes, &doc); err != nil {
			return nil, fmt.Errorf("解析草稿 [%s] 失败: %w", baseName, err)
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

		// 2. Relocate missing video & audio material paths (Critical #1 & #2: sandbox-checked, zero traversal, no host path leak)
		for i := range doc.Materials.Videos {
			newP, changed := relocateMaterialPath(s.sandbox, userID, doc.Materials.Videos[i].Path, req.RelocateOldPrefix, absRelocateDir, mediaByBase)
			if changed {
				doc.Materials.Videos[i].Path = newP
				res.RelocatedCount++
			}
		}
		for i := range doc.Materials.Audios {
			newP, changed := relocateMaterialPath(s.sandbox, userID, doc.Materials.Audios[i].Path, req.RelocateOldPrefix, absRelocateDir, mediaByBase)
			if changed {
				doc.Materials.Audios[i].Path = newP
				res.RelocatedCount++
			}
		}

		// 3. Update canvas ratio if requested
		if req.TargetRatio != "" {
			w, h, _ := timeline.ResolveCanvasDimensions(req.TargetRatio, req.Quality2K)
			doc.CanvasConfig.Ratio = req.TargetRatio
			doc.CanvasConfig.Width = w
			doc.CanvasConfig.Height = h
		}

		// 4. Batch scale & audio gain on track segments
		for tIdx := range doc.Tracks {
			trk := &doc.Tracks[tIdx]
			if trk.Type == "video" && req.UniformScalePct >= 50 && req.UniformScalePct <= 250 {
				sc := float64(req.UniformScalePct) / 100.0
				for sIdx := range trk.Segments {
					if trk.Segments[sIdx].Clip == nil {
						trk.Segments[sIdx].Clip = &timeline.JianyingClipTransform{Alpha: 1.0}
					}
					trk.Segments[sIdx].Clip.Scale.X = sc
					trk.Segments[sIdx].Clip.Scale.Y = sc
				}
			}
			if trk.Type == "audio" && req.VoiceGainDB != nil {
				vol := dbToGainHelper(*req.VoiceGainDB)
				for sIdx := range trk.Segments {
					trk.Segments[sIdx].Volume = vol
				}
			}
		}

		// 5. Batch subtitle punctuation cleaning & unified font size
		for i := range doc.Materials.Texts {
			tm := &doc.Materials.Texts[i]
			origText := extractTextFromJianyingMaterial(*tm)
			newText := origText
			if req.CleanSubtitles && origText != "" {
				newText = timeline.FormatSubtitleLine(origText, true)
				if newText != origText {
					res.CleanedSubtitles++
				}
			}
			fSize := tm.FontSize
			if req.UnifiedFontSize > 0 {
				fSize = req.UnifiedFontSize
				tm.FontSize = fSize
			}
			if newText != origText || req.UnifiedFontSize > 0 {
				tm.RecognizeText = newText
				payload, _ := json.Marshal(map[string]any{
					"text": newText,
					"styles": []map[string]any{
						{
							"fill":  map[string]any{"content": map[string]any{"solid": map[string]any{"color": []float64{1, 1, 1}}}},
							"size":  fSize,
							"range": []int{0, len([]rune(newText))},
						},
					},
				})
				tm.Content = string(payload)
			}
		}

		updatedBytes, err := json.MarshalIndent(&doc, "", "  ")
		if err != nil {
			return nil, err
		}
		if err := writeAtomicFile(contentPath, updatedBytes); err != nil {
			return nil, err
		}
		res.ProcessedCount++
		res.UpdatedDrafts = append(res.UpdatedDrafts, baseName)
	}

	return res, nil
}

// ============================================================================
// 7. 剪映草稿分集 (jianying-draft-split)
// ============================================================================

type DraftSplitInspectRequest struct {
	DraftDir               string `json:"draftDir"`
	MergeFirstContinuation bool   `json:"mergeFirstContinuation"`
	FirstTenMinSec         int    `json:"firstTenMinSec"`
	StartEpisodeNumber     int    `json:"startEpisodeNumber"`
}

type DraftSplitEpisodeRow struct {
	EpisodeNumber int     `json:"episodeNumber"`
	StartUs       int64   `json:"startUs"`
	EndUs         int64   `json:"endUs"`
	DurationSec   float64 `json:"durationSec"`
	State         string  `json:"state"`
	Reason        string  `json:"reason"`
}

type DraftSplitInspectResponse struct {
	DraftName  string                 `json:"draftName"`
	DraftPath  string                 `json:"draftPath"`
	TotalUs    int64                  `json:"totalUs"`
	SeamCount  int                    `json:"seamCount"`
	CutSeamsUs []int64                `json:"cutSeamsUs"`
	Episodes   []DraftSplitEpisodeRow `json:"episodes"`
}

func (s *Service) InspectDraftSplit(userID string, req DraftSplitInspectRequest) (*DraftSplitInspectResponse, error) {
	absDraft, err := s.sandbox.ResolveStrictChildPath(userID, req.DraftDir, "drafts/风雪长歌_合集母稿")
	if err != nil {
		return nil, err
	}
	contentPath := filepath.Join(absDraft, "draft_content.json")
	raw, err := os.ReadFile(contentPath)
	if err != nil {
		return nil, fmt.Errorf("未找到母草稿 draft_content.json (%s)", filepath.Base(absDraft))
	}
	var doc timeline.JianyingDraftContent
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("解析母草稿失败: %w", err)
	}

	matNameByID := make(map[string]string)
	for _, vm := range doc.Materials.Videos {
		matNameByID[vm.ID] = vm.MaterialName
	}

	var videoSegs []timeline.JianyingSegment
	for _, trk := range doc.Tracks {
		if trk.Type == "video" && len(trk.Segments) > 0 {
			videoSegs = append(videoSegs, trk.Segments...)
			break
		}
	}
	sort.Slice(videoSegs, func(i, j int) bool {
		return videoSegs[i].TargetTimerange.Start < videoSegs[j].TargetTimerange.Start
	})
	if len(videoSegs) == 0 {
		return nil, errors.New("该草稿主画面轨为空，没有可分集的视频片段")
	}

	totalUs := doc.Duration
	lastSegEnd := videoSegs[len(videoSegs)-1].TargetTimerange.Start + videoSegs[len(videoSegs)-1].TargetTimerange.Duration
	if lastSegEnd > totalUs {
		totalUs = lastSegEnd
	}

	startEp := req.StartEpisodeNumber
	if startEp <= 0 {
		startEp = 1
	}

	var seams []int64
	for _, seg := range videoSegs {
		end := seg.TargetTimerange.Start + seg.TargetTimerange.Duration
		if end > 0 && end < totalUs {
			seams = append(seams, end)
		}
	}

	var rows []DraftSplitEpisodeRow
	cursorUs := int64(0)
	epNum := startEp
	segIdx := 0

	if req.MergeFirstContinuation && epNum == 1 && len(videoSegs) >= 2 {
		secondName := matNameByID[videoSegs[1].MaterialID]
		if IsFirstEpisodeContinuation(secondName) {
			mergedEnd := videoSegs[1].TargetTimerange.Start + videoSegs[1].TargetTimerange.Duration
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
		for j := segIdx; j < len(videoSegs); j++ {
			candEnd := videoSegs[j].TargetTimerange.Start + videoSegs[j].TargetTimerange.Duration
			span := candEnd - cursorUs
			chosenIdx = j
			if span >= targetMinUs {
				break
			}
		}

		endUs := videoSegs[chosenIdx].TargetTimerange.Start + videoSegs[chosenIdx].TargetTimerange.Duration
		remUs := totalUs - endUs
		if remUs > 0 && remUs < 50_000_000 && chosenIdx < len(videoSegs)-1 && epNum > 1 {
			chosenIdx = len(videoSegs) - 1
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
		})
		cursorUs = endUs
		epNum++
		segIdx = chosenIdx + 1
	}

	return &DraftSplitInspectResponse{
		DraftName:  filepath.Base(absDraft),
		DraftPath:  s.sandbox.DisplayPath(userID, absDraft),
		TotalUs:    totalUs,
		SeamCount:  len(seams),
		CutSeamsUs: seams,
		Episodes:   rows,
	}, nil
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
	DraftNames     []string `json:"draftNames"`
}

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

	raw, err := os.ReadFile(filepath.Join(absDraft, "draft_content.json"))
	if err != nil {
		return nil, err
	}
	var mother timeline.JianyingDraftContent
	if err := json.Unmarshal(raw, &mother); err != nil {
		return nil, err
	}

	dramaTitle := sanitizeFileName(defaultText(req.DramaTitle, mother.Name))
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

		sliced := sliceJianyingDraftWindow(&mother, epName, ep.StartUs, ep.EndUs)
		if s.sandbox.IsServerMode() {
			sanitizeDraftMaterialPathsForServer(s.sandbox, userID, sliced)
		}
		contentBytes, _ := json.MarshalIndent(sliced, "", "  ")
		nowUs := time.Now().UnixMicro()
		foldDisp := filepath.ToSlash(epDir)
		rootDisp := filepath.ToSlash(absOut)
		if s.sandbox.IsServerMode() {
			foldDisp = s.sandbox.DisplayPath(userID, epDir)
			rootDisp = s.sandbox.DisplayPath(userID, absOut)
		}
		meta := timeline.JianyingDraftMetaInfo{
			DraftID:         sliced.ID,
			DraftName:       epName,
			DraftFoldPath:   foldDisp,
			DraftRootPath:   rootDisp,
			TmDuration:      sliced.Duration,
			TmDraftCreate:   nowUs,
			TmDraftModified: nowUs,
		}
		metaBytes, _ := json.MarshalIndent(&meta, "", "  ")

		if err := os.MkdirAll(stageDir, 0o755); err != nil {
			return nil, err
		}
		_ = os.WriteFile(filepath.Join(stageDir, "draft_content.json"), contentBytes, 0o644)
		_ = os.WriteFile(filepath.Join(stageDir, "draft_meta_info.json"), metaBytes, 0o644)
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
		DraftNames:     names,
	}, nil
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
		NewVersion:   mother.NewVersion,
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
// 8. 剪映草稿共享库 (jianying-draft-library) · SHA-256 清单与 .huahua-草稿回收
// ============================================================================

const SafeDraftRecycleFolder = ".huahua-草稿回收"

type DraftLibraryOverview struct {
	LocalDrafts   []JianyingDraftHealthItem `json:"localDrafts"`
	ArchivedItems []*LibraryArchiveEntry    `json:"archivedItems"`
	RecycledItems []*RecycledDraftRecord    `json:"recycledItems"`
}

func (s *Service) ScanDraftLibraryOverview(userID, rawDraftsRoot string) (*DraftLibraryOverview, error) {
	userRoot, err := s.sandbox.UserRoot(userID)
	if err != nil {
		return nil, err
	}
	absRoot, err := s.sandbox.ResolvePath(userID, rawDraftsRoot, "drafts")
	if err != nil {
		return nil, err
	}
	dirs, err := discoverDraftDirectories(absRoot, userRoot, s.sandbox.IsServerMode())
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	archivedByHash := make(map[string]*LibraryArchiveEntry)
	var archivedList []*LibraryArchiveEntry
	for _, a := range s.data.LibraryArchives {
		if a.OwnerUserID == userID || !s.sandbox.IsServerMode() {
			archivedByHash[a.BundleSHA256] = a
			cp := *a
			archivedList = append(archivedList, &cp)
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

	var scanned []JianyingDraftHealthItem
	for _, d := range dirs {
		if strings.Contains(d, SafeDraftRecycleFolder) || strings.Contains(d, ".huahua-batch-backups") {
			continue
		}
		item, iErr := s.inspectSingleDraft(userID, d)
		if iErr != nil {
			continue
		}
		bundleHash, _, _, missUnused := computeDraftManifestAndMissing(s.sandbox, userID, d)
		item.BundleSHA256 = bundleHash

		switch {
		case item.MissingInUseCount > 0:
			item.LibraryStatus = "缺在用素材"
		case missUnused > 0:
			item.LibraryStatus = "待补素材"
		case archivedByHash[bundleHash] != nil:
			item.LibraryStatus = "已有同步"
		default:
			item.LibraryStatus = "新增"
		}
		scanned = append(scanned, item)
	}

	return &DraftLibraryOverview{
		LocalDrafts:   scanned,
		ArchivedItems: archivedList,
		RecycledItems: recycledList,
	}, nil
}

type ArchiveDraftRequest struct {
	DraftDir     string `json:"draftDir"`
	DramaTitle   string `json:"dramaTitle"`
	EpisodeLabel string `json:"episodeLabel"`
	Author       string `json:"author"`
}

func (s *Service) ArchiveDraftToLibrary(userID string, req ArchiveDraftRequest) (*LibraryArchiveEntry, error) {
	if strings.TrimSpace(req.DraftDir) == "" {
		return nil, ErrSandboxBadPath
	}
	// High #3: Forbid archiving userRoot (".") itself!
	absDraft, err := s.sandbox.ResolveStrictChildPath(userID, req.DraftDir, "")
	if err != nil {
		return nil, err
	}
	if !isRegularFile(filepath.Join(absDraft, "draft_content.json")) {
		return nil, errors.New("所选目录不是有效的剪映草稿（缺少 draft_content.json）")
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

	manifestData, _ := json.MarshalIndent(map[string]any{
		"bundleSha256": bundleHash,
		"files":        fileHashes,
		"totalBytes":   totalBytes,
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
		TotalBytes:     totalBytes,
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

	restoredHash, _, _, _ := computeDraftManifestAndMissing(s.sandbox, userID, stageDir)
	if restoredHash != entryCopy.BundleSHA256 {
		_ = os.RemoveAll(stageDir)
		return "", errors.New("SHA-256 完整性校验未通过，已中止还原")
	}

	_ = os.RemoveAll(destDir)
	if err := os.Rename(stageDir, destDir); err != nil {
		_ = os.RemoveAll(stageDir)
		return "", err
	}
	return s.sandbox.DisplayPath(userID, destDir), nil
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
	if !isRegularFile(filepath.Join(absDraft, "draft_content.json")) {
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

	s.mu.Lock()
	rec.Restored = true
	_ = s.saveLocked()
	cp := *rec
	s.mu.Unlock()
	return &cp, nil
}

// ============================================================================
// Helpers for Jianying Draft Inspection & Atomic Operations
// ============================================================================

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
	if canBeSingleDraft && isRegularFile(filepath.Join(absRoot, "draft_content.json")) {
		return []string{absRoot}, nil
	}

	entries, err := os.ReadDir(absRoot)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		sub := filepath.Join(absRoot, e.Name())
		if isServerMode {
			if !isStrictChildOfRoot(userRoot, sub) || verifySymlinkConfinement(userRoot, sub) != nil {
				continue
			}
		}
		if isRegularFile(filepath.Join(sub, "draft_content.json")) {
			out = append(out, sub)
		}
	}
	sort.Strings(out)
	return out, nil
}

// inspectSingleDraft checks embedded material paths strictly via CheckEmbeddedMaterialFile (Critical #2: zero os.Stat oracle!).
func (s *Service) inspectSingleDraft(userID, dir string) (JianyingDraftHealthItem, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "draft_content.json"))
	if err != nil {
		return JianyingDraftHealthItem{}, err
	}
	var doc timeline.JianyingDraftContent
	if err := json.Unmarshal(raw, &doc); err != nil {
		return JianyingDraftHealthItem{}, err
	}

	inUseMats := make(map[string]bool)
	vSegs, aSegs, tSegs := 0, 0, 0
	for _, trk := range doc.Tracks {
		switch trk.Type {
		case "video":
			vSegs += len(trk.Segments)
		case "audio":
			aSegs += len(trk.Segments)
		case "text":
			tSegs += len(trk.Segments)
		}
		for _, seg := range trk.Segments {
			inUseMats[seg.MaterialID] = true
		}
	}

	var missingPaths []string
	checkMat := func(id, p string) {
		if strings.TrimSpace(p) == "" {
			return
		}
		if _, exists := s.sandbox.CheckEmbeddedMaterialFile(userID, p); !exists && inUseMats[id] {
			disp := p
			if s.sandbox.IsServerMode() {
				disp = filepath.Base(strings.ReplaceAll(p, `\`, "/"))
			}
			missingPaths = append(missingPaths, disp)
		}
	}
	for _, v := range doc.Materials.Videos {
		checkMat(v.ID, v.Path)
	}
	for _, a := range doc.Materials.Audios {
		checkMat(a.ID, a.Path)
	}

	return JianyingDraftHealthItem{
		DraftName:         filepath.Base(dir),
		DraftPath:         s.sandbox.DisplayPath(userID, dir),
		Ratio:             doc.CanvasConfig.Ratio,
		Width:             doc.CanvasConfig.Width,
		Height:            doc.CanvasConfig.Height,
		DurationUs:        doc.Duration,
		VideoSegments:     vSegs,
		AudioSegments:     aSegs,
		SubtitleSegments:  tSegs,
		MissingInUseCount: len(missingPaths),
		MissingPaths:      missingPaths,
		Locked:            timeline.HasDraftLockFile(dir),
	}, nil
}

// computeDraftManifestAndMissing computes SHA-256 over draft files and checks unused materials strictly via CheckEmbeddedMaterialFile (Critical #2).
func computeDraftManifestAndMissing(sb *SandboxResolver, userID, draftDir string) (bundleSHA256 string, fileHashes map[string]string, totalBytes int64, missingUnused int) {
	fileHashes = make(map[string]string)
	var relKeys []string

	_ = filepath.WalkDir(draftDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if d.Name() == "huahua_sha256_manifest.json" {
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

	if raw, err := os.ReadFile(filepath.Join(draftDir, "draft_content.json")); err == nil {
		var doc timeline.JianyingDraftContent
		if json.Unmarshal(raw, &doc) == nil {
			inUse := make(map[string]bool)
			for _, trk := range doc.Tracks {
				for _, seg := range trk.Segments {
					inUse[seg.MaterialID] = true
				}
			}
			for _, v := range doc.Materials.Videos {
				if strings.TrimSpace(v.Path) != "" && !inUse[v.ID] {
					if _, exists := sb.CheckEmbeddedMaterialFile(userID, v.Path); !exists {
						missingUnused++
					}
				}
			}
			for _, a := range doc.Materials.Audios {
				if strings.TrimSpace(a.Path) != "" && !inUse[a.ID] {
					if _, exists := sb.CheckEmbeddedMaterialFile(userID, a.Path); !exists {
						missingUnused++
					}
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

func dbToGainHelper(db float64) float64 {
	if db == 0 {
		return 1.0
	}
	tl := timeline.NewTimeline("tmp", "tmp", "9:16", 30)
	_, _ = tl.UpsertAudioClip("a", "a", "a", timeline.TrackVoice, 0, 0, 30, db)
	c, _, err := timeline.BuildJianyingDraft(tl, nil, "tmp", "/tmp")
	if err == nil {
		for _, trk := range c.Tracks {
			if trk.Type == "audio" && len(trk.Segments) > 0 {
				return trk.Segments[0].Volume
			}
		}
	}
	return 1.0
}

func copyDirectoryRecursive(srcDir, dstDir string) error {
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
		if _, err := io.Copy(out, in); err != nil {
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
