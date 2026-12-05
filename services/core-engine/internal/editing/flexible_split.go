package editing

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/timeline"
)

// ============================================================================
// M16: 自由分集引擎 (5-Mode Flexible Episode Splitter + Dialogue-Safe Snapping)
// ============================================================================

const (
	SplitModeByCount         = "by_count"
	SplitModeByDuration      = "by_duration"
	SplitModeByMarkers       = "by_markers"
	SplitModeByChapters      = "by_chapters"
	SplitModeByCompanyPreset = "by_company_preset"
)

type TimeSpanMs struct {
	StartMs int64  `json:"startMs"`
	EndMs   int64  `json:"endMs"`
	Label   string `json:"label,omitempty"`
}

type timeSpanUs struct {
	StartUs int64
	EndUs   int64
	Text    string
}

type FlexibleClipRef struct {
	ID         string `json:"id"`
	MaterialID string `json:"materialId,omitempty"`
	Name       string `json:"name"`
	StartUs    int64  `json:"startUs"`
	EndUs      int64  `json:"endUs"`
}

type FlexibleSplitRequest struct {
	Mode                   string                             `json:"mode"` // by_count | by_duration | by_markers | by_chapters | by_company_preset
	DraftDir               string                             `json:"draftDir,omitempty"`
	ProjectID              string                             `json:"projectId,omitempty"`
	Timeline               *timeline.CanonicalTimeline        `json:"timeline,omitempty"`
	DraftContent           *timeline.JianyingDraftContent     `json:"draftContent,omitempty"`
	Assets                 map[string]timeline.MediaAssetMeta `json:"assets,omitempty"`
	DramaTitle             string                             `json:"dramaTitle,omitempty"`
	StartEpisodeNumber     int                                `json:"startEpisodeNumber,omitempty"`
	SnapToSilenceMs        int64                              `json:"snapToSilenceMs,omitempty"`   // search window around theoretical cut (default 3000ms)
	ProtectDialogueMs      int64                              `json:"protectDialogueMs,omitempty"` // min dialogue margin (default 60ms)
	DisableSnap            bool                               `json:"disableSnap,omitempty"`
	SilenceSpans           []TimeSpanMs                       `json:"silenceSpans,omitempty"`
	DialogueSpans          []TimeSpanMs                       `json:"dialogueSpans,omitempty"`

	// Mode 1: by_count
	TargetCount int `json:"targetCount,omitempty"`

	// Mode 2: by_duration
	TargetDurationSec float64  `json:"targetDurationSec,omitempty"`
	MinTailSec        *float64 `json:"minTailSec,omitempty"` // default min(15s, targetDuration*0.25)

	// Mode 3: by_markers
	Markers       []string  `json:"markers,omitempty"`       // HH:MM:SS.mmm | MM:SS | 90.5 | 90s | 90000ms
	MarkerSeconds []float64 `json:"markerSeconds,omitempty"`
	MarkerUs      []int64   `json:"markerUs,omitempty"`
	SnapMarkers   bool      `json:"snapMarkers,omitempty"` // optional gentle dialogue-safe snapping on markers

	// Mode 4: by_chapters
	ChapterRegex string     `json:"chapterRegex,omitempty"` // e.g. `EP(\d+)` or `第(\d+)集`
	CustomGroups [][]string `json:"customGroups,omitempty"` // e.g. [["clip1","clip2"], ["clip3"]]

	// Mode 5: by_company_preset (legacy company 1-2 continuation + firstTen rule)
	MergeFirstContinuation *bool `json:"mergeFirstContinuation,omitempty"`
	FirstTenMinSec         int   `json:"firstTenMinSec,omitempty"`
}

type FlexibleRangeWindow struct {
	StartUs int64 `json:"startUs"`
	EndUs   int64 `json:"endUs"`
}

type FlexibleEpisodeRow struct {
	EpisodeNumber     int                   `json:"episodeNumber"`
	Title             string                `json:"title"`
	ChapterKey        string                `json:"chapterKey,omitempty"`
	StartUs           int64                 `json:"startUs"`
	EndUs             int64                 `json:"endUs"`
	StartTimecode     string                `json:"startTimecode"`
	EndTimecode       string                `json:"endTimecode"`
	DurationSec       float64               `json:"durationSec"`
	ClipCount         int                   `json:"clipCount"`
	ClipIDs           []string              `json:"clipIds,omitempty"`
	ClipNames         []string              `json:"clipNames,omitempty"`
	Ranges            []FlexibleRangeWindow `json:"ranges,omitempty"` // supports non-contiguous customGroups splice!
	BoundaryPreview   string                `json:"boundaryPreview"`
	DialogueProtected bool                  `json:"dialogueProtected"`
	SnapKind          string                `json:"snapKind,omitempty"` // silence | shot_seam | dialogue_gap | exact | chapter_boundary | company_rule
	SnapShiftMs       int64                 `json:"snapShiftMs,omitempty"`
	TailMerged        bool                  `json:"tailMerged,omitempty"`
	State             string                `json:"state"` // 预检通过 | 已保护微调 | 待核对
	Reason            string                `json:"reason"`
}

type FlexibleSplitPlan struct {
	Mode                   string               `json:"mode"`
	DramaTitle             string               `json:"dramaTitle"`
	SourceName             string               `json:"sourceName"`
	SourcePath             string               `json:"sourcePath,omitempty"`
	TotalUs                int64                `json:"totalUs"`
	TotalDurationSec       float64              `json:"totalDurationSec"`
	TotalClips             int                  `json:"totalClips"`
	SeamCount              int                  `json:"seamCount"`
	CutSeamsUs             []int64              `json:"cutSeamsUs"`
	DialogueProtectedCount int                  `json:"dialogueProtectedCount"`
	EpisodeCount           int                  `json:"episodeCount"`
	Episodes               []FlexibleEpisodeRow `json:"episodes"`
}

type FlexibleSplitExecuteRequest struct {
	FlexibleSplitRequest
	OutputDir          string               `json:"outputDir"`
	Episodes           []FlexibleEpisodeRow `json:"episodes,omitempty"` // optional user-tweaked episode manifest
	AllowOverwrite     bool                 `json:"allowOverwrite"`
	AllowWhileRunning  bool                 `json:"allowWhileRunning"`
	SandboxRoot        string               `json:"-"`
	CheckJianyingAlive func() bool          `json:"-"`
}

type FlexibleSplitExecuteResult struct {
	Mode              string               `json:"mode"`
	DramaTitle        string               `json:"dramaTitle"`
	GeneratedCount    int                  `json:"generatedCount"`
	OutputRoot        string               `json:"outputRoot"`
	DraftNames        []string             `json:"draftNames"`
	DraftDirs         []string             `json:"draftDirs"`
	ManifestJSONPath  string               `json:"manifestJsonPath"`
	ManifestCSVPath   string               `json:"manifestCsvPath"`
	Episodes          []FlexibleEpisodeRow `json:"episodes"`
	Plan              *FlexibleSplitPlan   `json:"plan"`
}

type splitSourceModel struct {
	SourceName    string
	TotalUs       int64
	Clips         []FlexibleClipRef
	SeamsUs       []int64
	Dialogues     []timeSpanUs
	Silences      []timeSpanUs
	MotherDraft   *timeline.JianyingDraftContent
}

// PlanFlexibleEpisodeSplit generates a real-time split preview plan supporting all 5 flexible modes
// (by_count, by_duration, by_markers, by_chapters, by_company_preset) directly on a Timeline or JianyingDraftContent.
func PlanFlexibleEpisodeSplit(req FlexibleSplitRequest) (*FlexibleSplitPlan, error) {
	model, err := buildSplitSourceModel(req)
	if err != nil {
		return nil, err
	}
	return planFlexibleOnModel(model, req)
}

// ExecuteFlexibleEpisodeSplit plans (if Episodes not pre-supplied) and atomically exports independent
// Jianying 6.0.1 drafts + JSON/CSV split verification manifests for every episode.
func ExecuteFlexibleEpisodeSplit(req FlexibleSplitExecuteRequest) (*FlexibleSplitExecuteResult, error) {
	outDir := strings.TrimSpace(req.OutputDir)
	if outDir == "" {
		return nil, errors.New("分集导出输出目录不能为空")
	}
	model, err := buildSplitSourceModel(req.FlexibleSplitRequest)
	if err != nil {
		return nil, err
	}
	plan, err := planFlexibleOnModel(model, req.FlexibleSplitRequest)
	if err != nil {
		return nil, err
	}
	episodes := req.Episodes
	if len(episodes) == 0 {
		episodes = plan.Episodes
	}
	if len(episodes) == 0 {
		return nil, errors.New("分集核对表为空，无法导出")
	}
	return exportFlexibleSplitDrafts(model, plan, episodes, outDir, req.AllowOverwrite, req.AllowWhileRunning, req.SandboxRoot, req.CheckJianyingAlive, nil, "")
}

// PlanFlexibleEpisodeSplit (Service method) resolves sandboxed DraftDir or owned ProjectID and returns a live split preview.
func (s *Service) PlanFlexibleEpisodeSplit(userID string, req FlexibleSplitRequest) (*FlexibleSplitPlan, error) {
	if _, err := s.sandbox.UserRoot(userID); err != nil {
		return nil, err
	}
	if strings.Contains(req.DramaTitle, "..") || strings.ContainsAny(req.DramaTitle, `/\:`) {
		return nil, ErrSandboxBadPath
	}
	model, dispSource, err := s.loadSplitSourceForUser(userID, req)
	if err != nil {
		return nil, err
	}
	plan, err := planFlexibleOnModel(model, req)
	if err != nil {
		return nil, err
	}
	plan.SourcePath = dispSource
	return plan, nil
}

// ExecuteFlexibleEpisodeSplit (Service method) enforces multi-tenant sandbox confinement, exports atomic
// per-episode Jianying 6.0.1 drafts and writes JSON + UTF-8 BOM CSV split checklists.
func (s *Service) ExecuteFlexibleEpisodeSplit(userID string, req FlexibleSplitExecuteRequest) (*FlexibleSplitExecuteResult, error) {
	userRoot, err := s.sandbox.UserRoot(userID)
	if err != nil {
		return nil, err
	}
	if strings.Contains(req.DramaTitle, "..") || strings.ContainsAny(req.DramaTitle, `/\:`) {
		return nil, ErrSandboxBadPath
	}
	absOut, err := s.sandbox.ResolveStrictChildPath(userID, req.OutputDir, "drafts_flexible_split")
	if err != nil {
		return nil, err
	}
	model, dispSource, err := s.loadSplitSourceForUser(userID, req.FlexibleSplitRequest)
	if err != nil {
		return nil, err
	}
	plan, err := planFlexibleOnModel(model, req.FlexibleSplitRequest)
	if err != nil {
		return nil, err
	}
	plan.SourcePath = dispSource

	episodes := req.Episodes
	if len(episodes) == 0 {
		episodes = plan.Episodes
	}
	if len(episodes) == 0 {
		return nil, errors.New("分集核对表为空，无法导出")
	}

	sbRoot := ""
	if s.sandbox.IsServerMode() {
		sbRoot = userRoot
	}
	chk := req.CheckJianyingAlive
	if chk == nil {
		chk = s.checkJianyingAlive
	}

	res, err := exportFlexibleSplitDrafts(model, plan, episodes, absOut, req.AllowOverwrite, req.AllowWhileRunning, sbRoot, chk, s.sandbox, userID)
	if err != nil {
		return nil, err
	}
	res.OutputRoot = s.sandbox.DisplayPath(userID, absOut)
	res.ManifestJSONPath = s.sandbox.DisplayPath(userID, res.ManifestJSONPath)
	res.ManifestCSVPath = s.sandbox.DisplayPath(userID, res.ManifestCSVPath)
	for i := range res.DraftDirs {
		res.DraftDirs[i] = s.sandbox.DisplayPath(userID, res.DraftDirs[i])
	}
	return res, nil
}

func (s *Service) loadSplitSourceForUser(userID string, req FlexibleSplitRequest) (*splitSourceModel, string, error) {
	if req.Timeline != nil || req.DraftContent != nil {
		m, err := buildSplitSourceModel(req)
		return m, "", err
	}
	if strings.TrimSpace(req.ProjectID) != "" {
		s.mu.Lock()
		proj, err := s.requireOwnedProjectLocked(userID, req.ProjectID)
		if err != nil {
			s.mu.Unlock()
			return nil, "", err
		}
		tlClone := proj.Timeline.Clone()
		assetMap := make(map[string]timeline.MediaAssetMeta, len(proj.Assets))
		for k, v := range proj.Assets {
			m := v.ToTimelineMeta()
			if s.sandbox.IsServerMode() {
				m.Path = s.sandbox.DisplayPath(userID, v.Path)
			}
			assetMap[k] = m
		}
		s.mu.Unlock()
		subReq := req
		subReq.Timeline = tlClone
		subReq.Assets = assetMap
		m, err := buildSplitSourceModel(subReq)
		return m, "project:" + proj.ID, err
	}

	absDraft, err := s.sandbox.ResolveStrictChildPath(userID, req.DraftDir, "drafts/风雪长歌_合集母稿")
	if err != nil {
		return nil, "", err
	}
	raw, err := os.ReadFile(filepath.Join(absDraft, "draft_content.json"))
	if err != nil {
		return nil, "", fmt.Errorf("未找到母草稿 draft_content.json (%s)", filepath.Base(absDraft))
	}
	var doc timeline.JianyingDraftContent
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, "", fmt.Errorf("解析母草稿失败: %w", err)
	}
	subReq := req
	subReq.DraftContent = &doc
	m, err := buildSplitSourceModel(subReq)
	if err != nil {
		return nil, "", err
	}
	if m.SourceName == "" {
		m.SourceName = filepath.Base(absDraft)
	}
	return m, s.sandbox.DisplayPath(userID, absDraft), nil
}

func buildSplitSourceModel(req FlexibleSplitRequest) (*splitSourceModel, error) {
	var doc *timeline.JianyingDraftContent
	sourceName := ""

	if req.Timeline != nil {
		compiled, _, err := timeline.BuildJianyingDraft(req.Timeline, req.Assets, defaultText(req.DramaTitle, req.Timeline.Name), "")
		if err != nil {
			return nil, fmt.Errorf("编译时间线草稿失败: %w", err)
		}
		doc = compiled
		sourceName = req.Timeline.Name
	} else if req.DraftContent != nil {
		doc = req.DraftContent
		sourceName = doc.Name
	} else if strings.TrimSpace(req.DraftDir) != "" {
		raw, err := os.ReadFile(filepath.Join(req.DraftDir, "draft_content.json"))
		if err != nil {
			return nil, fmt.Errorf("无法读取母草稿 draft_content.json: %w", err)
		}
		var loaded timeline.JianyingDraftContent
		if err := json.Unmarshal(raw, &loaded); err != nil {
			return nil, fmt.Errorf("解析母草稿失败: %w", err)
		}
		doc = &loaded
		sourceName = filepath.Base(req.DraftDir)
	} else {
		return nil, errors.New("请提供分集来源（timeline、projectId、draftDir 或 draftContent）")
	}

	matNameByID := make(map[string]string, len(doc.Materials.Videos))
	for _, vm := range doc.Materials.Videos {
		matNameByID[vm.ID] = vm.MaterialName
	}
	textByMatID := make(map[string]string, len(doc.Materials.Texts))
	for _, tm := range doc.Materials.Texts {
		textByMatID[tm.ID] = extractTextFromJianyingMaterial(tm)
	}

	var videoSegs []timeline.JianyingSegment
	var dialogues []timeSpanUs
	for _, trk := range doc.Tracks {
		switch trk.Type {
		case "video":
			if len(videoSegs) == 0 && len(trk.Segments) > 0 {
				videoSegs = append(videoSegs, trk.Segments...)
			}
		case "text":
			for _, seg := range trk.Segments {
				if seg.TargetTimerange.Duration > 0 {
					dialogues = append(dialogues, timeSpanUs{
						StartUs: seg.TargetTimerange.Start,
						EndUs:   seg.TargetTimerange.Start + seg.TargetTimerange.Duration,
						Text:    strings.ReplaceAll(strings.TrimSpace(textByMatID[seg.MaterialID]), "\n", " "),
					})
				}
			}
		}
	}
	sort.SliceStable(videoSegs, func(i, j int) bool {
		return videoSegs[i].TargetTimerange.Start < videoSegs[j].TargetTimerange.Start
	})

	// Allow splitting purely on Timeline/Duration even if a synthetic draft has video clips
	if len(videoSegs) == 0 {
		return nil, errors.New("母工程主画面轨为空，没有可分集的视频片段")
	}

	totalUs := doc.Duration
	lastEnd := videoSegs[len(videoSegs)-1].TargetTimerange.Start + videoSegs[len(videoSegs)-1].TargetTimerange.Duration
	if lastEnd > totalUs {
		totalUs = lastEnd
	}
	if totalUs <= 0 {
		return nil, errors.New("母工程总时长无效（<= 0）")
	}

	// Build clip list (preserve original timeline Clip IDs if compiled from CanonicalTimeline)
	origClipNameBySegID := make(map[string]string)
	origClipIDBySegID := make(map[string]string)
	if req.Timeline != nil {
		for _, c := range req.Timeline.Clips {
			if c.Track == timeline.TrackVideo {
				segKey := "seg_" + sanitizeClipSegID(c.ID)
				origClipNameBySegID[segKey] = c.Name
				origClipIDBySegID[segKey] = c.ID
			}
		}
	}

	clips := make([]FlexibleClipRef, 0, len(videoSegs))
	seamsSet := make(map[int64]bool)
	for _, seg := range videoSegs {
		st := seg.TargetTimerange.Start
		ed := st + seg.TargetTimerange.Duration
		name := matNameByID[seg.MaterialID]
		if n2, ok := origClipNameBySegID[seg.ID]; ok && n2 != "" {
			name = n2
		}
		if name == "" {
			name = seg.ID
		}
		cid := seg.ID
		if origID, ok := origClipIDBySegID[seg.ID]; ok && origID != "" {
			cid = origID
		}
		clips = append(clips, FlexibleClipRef{
			ID:         cid,
			MaterialID: seg.MaterialID,
			Name:       name,
			StartUs:    st,
			EndUs:      ed,
		})
		if ed > 0 && ed < totalUs {
			seamsSet[ed] = true
		}
	}

	seams := make([]int64, 0, len(seamsSet))
	for s := range seamsSet {
		seams = append(seams, s)
	}
	sort.Slice(seams, func(i, j int) bool { return seams[i] < seams[j] })

	// Merge optional external DialogueSpans and SilenceSpans
	for _, d := range req.DialogueSpans {
		if d.EndMs > d.StartMs && d.StartMs >= 0 {
			dialogues = append(dialogues, timeSpanUs{
				StartUs: d.StartMs * 1000,
				EndUs:   d.EndMs * 1000,
				Text:    d.Label,
			})
		}
	}
	sort.SliceStable(dialogues, func(i, j int) bool {
		if dialogues[i].StartUs != dialogues[j].StartUs {
			return dialogues[i].StartUs < dialogues[j].StartUs
		}
		return dialogues[i].EndUs < dialogues[j].EndUs
	})
	// Deduplicate identical time spans (e.g. separate zh & en tracks covering identical range)
	dialogues = mergeOverlappingDialogueSpans(dialogues)

	var silences []timeSpanUs
	for _, s := range req.SilenceSpans {
		if s.EndMs > s.StartMs && s.StartMs >= 0 {
			silences = append(silences, timeSpanUs{
				StartUs: s.StartMs * 1000,
				EndUs:   s.EndMs * 1000,
				Text:    s.Label,
			})
		}
	}
	sort.SliceStable(silences, func(i, j int) bool { return silences[i].StartUs < silences[j].StartUs })

	return &splitSourceModel{
		SourceName:  sourceName,
		TotalUs:     totalUs,
		Clips:       clips,
		SeamsUs:     seams,
		Dialogues:   dialogues,
		Silences:    silences,
		MotherDraft: doc,
	}, nil
}

func sanitizeClipSegID(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "id"
	}
	return b.String()
}

func mergeOverlappingDialogueSpans(in []timeSpanUs) []timeSpanUs {
	if len(in) <= 1 {
		return in
	}
	out := []timeSpanUs{in[0]}
	for i := 1; i < len(in); i++ {
		last := &out[len(out)-1]
		if in[i].StartUs <= last.EndUs+20_000 { // <=20ms micro-gap treated as continuous speech
			if in[i].EndUs > last.EndUs {
				last.EndUs = in[i].EndUs
			}
			if last.Text == "" {
				last.Text = in[i].Text
			}
		} else {
			out = append(out, in[i])
		}
	}
	return out
}

func planFlexibleOnModel(m *splitSourceModel, req FlexibleSplitRequest) (*FlexibleSplitPlan, error) {
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = SplitModeByDuration
	}
	startEp := req.StartEpisodeNumber
	if startEp <= 0 {
		startEp = 1
	}
	dramaTitle := sanitizeFileName(defaultText(req.DramaTitle, m.SourceName))
	if dramaTitle == "" {
		dramaTitle = "自由分集工程"
	}

	snapWindowUs := req.SnapToSilenceMs * 1000
	if req.DisableSnap {
		snapWindowUs = 0
	} else if req.SnapToSilenceMs == 0 {
		snapWindowUs = 3_000_000 // default 3s search window
	}
	protectUs := req.ProtectDialogueMs * 1000
	if req.ProtectDialogueMs <= 0 {
		protectUs = 60_000 // default 60ms vocal breath margin
	}

	var rows []FlexibleEpisodeRow
	var err error

	switch mode {
	case SplitModeByCount:
		rows, err = planSplitByCount(m, req, startEp, dramaTitle, snapWindowUs, protectUs)
	case SplitModeByDuration:
		rows, err = planSplitByDuration(m, req, startEp, dramaTitle, snapWindowUs, protectUs)
	case SplitModeByMarkers:
		rows, err = planSplitByMarkers(m, req, startEp, dramaTitle, snapWindowUs, protectUs)
	case SplitModeByChapters:
		rows, err = planSplitByChapters(m, req, startEp, dramaTitle)
	case SplitModeByCompanyPreset:
		rows, err = planSplitByCompanyPreset(m, req, startEp, dramaTitle)
	default:
		return nil, fmt.Errorf("不支持的自由分集模式 %q（仅支持 by_count | by_duration | by_markers | by_chapters | by_company_preset）", req.Mode)
	}
	if err != nil {
		return nil, err
	}

	protCount := 0
	for i := range rows {
		if rows[i].DialogueProtected {
			protCount++
		}
	}

	return &FlexibleSplitPlan{
		Mode:                   mode,
		DramaTitle:             dramaTitle,
		SourceName:             m.SourceName,
		TotalUs:                m.TotalUs,
		TotalDurationSec:       round2(float64(m.TotalUs) / 1e6),
		TotalClips:             len(m.Clips),
		SeamCount:              len(m.SeamsUs),
		CutSeamsUs:             m.SeamsUs,
		DialogueProtectedCount: protCount,
		EpisodeCount:           len(rows),
		Episodes:               rows,
	}, nil
}

// ============================================================================
// Mode 1: by_count (自由指定总集数 N + 静音/镜头缝吸附 + 对白防腰斩)
// ============================================================================

func planSplitByCount(m *splitSourceModel, req FlexibleSplitRequest, startEp int, title string, snapWindowUs, protectUs int64) ([]FlexibleEpisodeRow, error) {
	n := req.TargetCount
	if n <= 0 || n > 500 {
		return nil, errors.New("by_count 模式的目标集数 targetCount 必须在 1 ~ 500 之间")
	}
	if n == 1 {
		row := buildEpisodeRowFromWindow(m, startEp, title, "", 0, m.TotalUs, snapDecision{kind: "exact"}, false, "单集完整输出")
		return []FlexibleEpisodeRow{row}, nil
	}
	if m.TotalUs < int64(n)*500_000 { // require at least 0.5s per episode
		return nil, fmt.Errorf("视频总时长 %.2fs 过短，无法合理分成 %d 集（每集至少需 0.5 秒）", float64(m.TotalUs)/1e6, n)
	}

	avgDurUs := m.TotalUs / int64(n)
	minEpUs := avgDurUs / 4
	if minEpUs < 500_000 {
		minEpUs = 500_000
	}

	cuts := make([]int64, 0, n-1)
	decisions := make([]snapDecision, 0, n-1)
	prevCut := int64(0)

	for k := 1; k < n; k++ {
		idealUs := (m.TotalUs * int64(k)) / int64(n)
		remainingEps := int64(n - k)
		minBound := prevCut + minEpUs
		maxBound := m.TotalUs - remainingEps*minEpUs
		if maxBound <= minBound {
			minBound = prevCut + 200_000
			maxBound = m.TotalUs - remainingEps*200_000
		}
		if idealUs < minBound {
			idealUs = minBound
		}
		if idealUs > maxBound {
			idealUs = maxBound
		}

		dec := snapCutPoint(m, idealUs, minBound, maxBound, snapWindowUs, protectUs)
		cuts = append(cuts, dec.chosenUs)
		decisions = append(decisions, dec)
		prevCut = dec.chosenUs
	}

	rows := make([]FlexibleEpisodeRow, 0, n)
	cursor := int64(0)
	for i := 0; i < n; i++ {
		var endUs int64
		var dec snapDecision
		if i < len(cuts) {
			endUs = cuts[i]
			dec = decisions[i]
		} else {
			endUs = m.TotalUs
			dec = snapDecision{chosenUs: m.TotalUs, kind: "exact"}
		}
		reason := fmt.Sprintf("按目标总集数 %d 集均分（单集均长 %.1fs）", n, float64(avgDurUs)/1e6)
		if dec.note != "" {
			reason += "；" + dec.note
		}
		rows = append(rows, buildEpisodeRowFromWindow(m, startEp+i, title, "", cursor, endUs, dec, false, reason))
		cursor = endUs
	}
	return rows, nil
}

// ============================================================================
// Mode 2: by_duration (按自定义单集时长 + 最小尾集保护时长防碎集)
// ============================================================================

func planSplitByDuration(m *splitSourceModel, req FlexibleSplitRequest, startEp int, title string, snapWindowUs, protectUs int64) ([]FlexibleEpisodeRow, error) {
	targetSec := req.TargetDurationSec
	if targetSec <= 0 {
		targetSec = 90
	}
	if targetSec < 1.0 || targetSec > 7200 {
		return nil, errors.New("by_duration 模式的单集目标时长 targetDurationSec 必须在 1 ~ 7200 秒之间")
	}
	targetUs := int64(math.Round(targetSec * 1e6))

	var minTailSec float64
	if req.MinTailSec != nil {
		minTailSec = *req.MinTailSec
		if minTailSec < 0 {
			minTailSec = 0
		}
	} else {
		minTailSec = math.Min(15.0, targetSec*0.25)
	}
	minTailUs := int64(math.Round(minTailSec * 1e6))

	var rows []FlexibleEpisodeRow
	cursor := int64(0)
	epNum := startEp

	for cursor < m.TotalUs {
		rem := m.TotalUs - cursor
		if rem <= targetUs+minTailUs && rem <= targetUs {
			reason := fmt.Sprintf("按单集 %.0fs 自由切分（收尾集）", targetSec)
			rows = append(rows, buildEpisodeRowFromWindow(m, epNum, title, "", cursor, m.TotalUs, snapDecision{chosenUs: m.TotalUs, kind: "exact"}, false, reason))
			break
		}

		idealEnd := cursor + targetUs
		if idealEnd >= m.TotalUs {
			reason := fmt.Sprintf("按单集 %.0fs 自由切分（收尾集）", targetSec)
			rows = append(rows, buildEpisodeRowFromWindow(m, epNum, title, "", cursor, m.TotalUs, snapDecision{chosenUs: m.TotalUs, kind: "exact"}, false, reason))
			break
		}

		minBound := cursor + maxInt64(500_000, targetUs/3)
		maxBound := m.TotalUs - 200_000
		if minBound >= maxBound {
			rows = append(rows, buildEpisodeRowFromWindow(m, epNum, title, "", cursor, m.TotalUs, snapDecision{chosenUs: m.TotalUs, kind: "exact"}, false, "完整保留剩余片段"))
			break
		}

		dec := snapCutPoint(m, idealEnd, minBound, maxBound, snapWindowUs, protectUs)
		cutUs := dec.chosenUs
		tailRem := m.TotalUs - cutUs

		// MinTailSec protection: merge embarrassingly short tail into current episode!
		if tailRem > 0 && tailRem < minTailUs {
			reason := fmt.Sprintf("按单集 %.0fs 切分；片尾剩余 %.1fs 小于最小尾集保护 %.1fs，已自动并入本集避免碎集",
				targetSec, float64(tailRem)/1e6, minTailSec)
			rows = append(rows, buildEpisodeRowFromWindow(m, epNum, title, "", cursor, m.TotalUs, snapDecision{chosenUs: m.TotalUs, kind: "exact"}, true, reason))
			break
		}

		reason := fmt.Sprintf("按自定义单集时长 %.0fs 切分", targetSec)
		if dec.note != "" {
			reason += "；" + dec.note
		}
		rows = append(rows, buildEpisodeRowFromWindow(m, epNum, title, "", cursor, cutUs, dec, false, reason))
		cursor = cutUs
		epNum++
	}
	return rows, nil
}

// ============================================================================
// Mode 3: by_markers (按手动自由时间点/标记点切分 + 排序去重 + 越界校验)
// ============================================================================

func planSplitByMarkers(m *splitSourceModel, req FlexibleSplitRequest, startEp int, title string, snapWindowUs, protectUs int64) ([]FlexibleEpisodeRow, error) {
	rawPoints := make([]int64, 0, len(req.Markers)+len(req.MarkerSeconds)+len(req.MarkerUs))

	for _, s := range req.Markers {
		us, err := ParseFlexibleTimecodeToUs(s)
		if err != nil {
			return nil, fmt.Errorf("标记点时间码 %q 格式无效: %w", s, err)
		}
		rawPoints = append(rawPoints, us)
	}
	for _, sec := range req.MarkerSeconds {
		if math.IsNaN(sec) || math.IsInf(sec, 0) {
			return nil, errors.New("标记点秒数包含无效数值 (NaN/Inf)")
		}
		rawPoints = append(rawPoints, int64(math.Round(sec*1e6)))
	}
	rawPoints = append(rawPoints, req.MarkerUs...)

	if len(rawPoints) == 0 {
		return nil, errors.New("by_markers 模式请至少传入 1 个分集时间标记点（支持 HH:MM:SS.mmm / MM:SS / 秒数 / 微秒）")
	}

	// Bounds validation: reject negative or strictly out-of-range (> totalUs) markers!
	validPoints := make([]int64, 0, len(rawPoints))
	for _, pt := range rawPoints {
		if pt < 0 {
			return nil, fmt.Errorf("标记点不能为负数 (%d us)", pt)
		}
		if pt > m.TotalUs {
			return nil, fmt.Errorf("标记点 %s (%.2fs) 超出视频总时长 %s (%.2fs)",
				FormatTimecodeUs(pt), float64(pt)/1e6, FormatTimecodeUs(m.TotalUs), float64(m.TotalUs)/1e6)
		}
		// Ignore boundary 0 or totalUs so we never emit zero-length episodes
		if pt == 0 || pt == m.TotalUs {
			continue
		}
		validPoints = append(validPoints, pt)
	}

	// Sort & deduplicate points within 10ms tolerance
	sort.Slice(validPoints, func(i, j int) bool { return validPoints[i] < validPoints[j] })
	dedup := make([]int64, 0, len(validPoints))
	for _, pt := range validPoints {
		if len(dedup) == 0 || pt-dedup[len(dedup)-1] >= 10_000 {
			dedup = append(dedup, pt)
		}
	}

	rows := make([]FlexibleEpisodeRow, 0, len(dedup)+1)
	cursor := int64(0)
	for i, mk := range dedup {
		var dec snapDecision
		if req.SnapMarkers && snapWindowUs > 0 {
			maxBound := m.TotalUs - 100_000
			if i+1 < len(dedup) {
				maxBound = dedup[i+1] - 100_000
			}
			dec = snapCutPoint(m, mk, cursor+100_000, maxBound, snapWindowUs, protectUs)
		} else {
			dec = snapDecision{chosenUs: mk, kind: "exact"}
			if hit, d := hitsDialogueInterior(m.Dialogues, mk, protectUs); hit {
				dec.note = fmt.Sprintf("手动标记点 %s 位于台词「%s」内部（未启用自动微调，请确认气口）", FormatTimecodeUs(mk), truncatePreview(d.Text, 14))
			}
		}
		reason := fmt.Sprintf("按手动自由标记点 %s 切分", FormatTimecodeUs(mk))
		if dec.note != "" {
			reason += "；" + dec.note
		}
		rows = append(rows, buildEpisodeRowFromWindow(m, startEp+i, title, "", cursor, dec.chosenUs, dec, false, reason))
		cursor = dec.chosenUs
	}
	// Final segment [lastMarker, totalUs]
	rows = append(rows, buildEpisodeRowFromWindow(m, startEp+len(dedup), title, "", cursor, m.TotalUs,
		snapDecision{chosenUs: m.TotalUs, kind: "exact"}, false, "手动标记点收尾段"))
	return rows, nil
}

// ============================================================================
// Mode 4: by_chapters (按剧本章节 / 自定义正则 / 手动片段任意分组)
// ============================================================================

func planSplitByChapters(m *splitSourceModel, req FlexibleSplitRequest, startEp int, title string) ([]FlexibleEpisodeRow, error) {
	// 4a) Explicit CustomGroups: [["clip1", "clip2"], ["clip3"]]
	if len(req.CustomGroups) > 0 {
		clipByKey := make(map[string]FlexibleClipRef, len(m.Clips)*3)
		for _, c := range m.Clips {
			clipByKey[c.ID] = c
			if c.MaterialID != "" {
				clipByKey[c.MaterialID] = c
			}
			clipByKey[c.Name] = c
			clipByKey[strings.ToLower(c.Name)] = c
		}

		rows := make([]FlexibleEpisodeRow, 0, len(req.CustomGroups))
		for gIdx, grp := range req.CustomGroups {
			if len(grp) == 0 {
				return nil, fmt.Errorf("自定义分组 #%d 不能为空", gIdx+1)
			}
			var matched []FlexibleClipRef
			for _, rawRef := range grp {
				ref := strings.TrimSpace(rawRef)
				c, ok := clipByKey[ref]
				if !ok {
					c, ok = clipByKey[strings.ToLower(ref)]
				}
				if !ok {
					return nil, fmt.Errorf("自定义分组 #%d 中的片段 %q 不存在", gIdx+1, rawRef)
				}
				matched = append(matched, c)
			}
			rows = append(rows, buildEpisodeRowFromClipGroup(m, startEp+gIdx, title, fmt.Sprintf("group_%02d", gIdx+1), matched,
				fmt.Sprintf("按手动自定义分组聚合 %d 个片段", len(matched))))
		}
		return rows, nil
	}

	// 4b) Custom Regex Grouping (e.g. `EP(\d+)` or `第(\d+)集`)
	if strings.TrimSpace(req.ChapterRegex) != "" {
		re, err := regexp.Compile(req.ChapterRegex)
		if err != nil {
			return nil, fmt.Errorf("自定义章节正则 %q 编译失败: %w", req.ChapterRegex, err)
		}
		type regexGroup struct {
			key   string
			clips []FlexibleClipRef
		}
		var groups []regexGroup
		groupIdx := make(map[string]int)

		for _, c := range m.Clips {
			key := ""
			if sub := re.FindStringSubmatch(c.Name); len(sub) > 1 && strings.TrimSpace(sub[1]) != "" {
				key = strings.TrimSpace(sub[1])
			} else if len(sub) == 1 && strings.TrimSpace(sub[0]) != "" {
				key = strings.TrimSpace(sub[0])
			} else if len(groups) > 0 {
				// Clip without explicit chapter label attaches cleanly to current chapter
				key = groups[len(groups)-1].key
			} else {
				key = "未分组"
			}
			if idx, exists := groupIdx[key]; exists {
				groups[idx].clips = append(groups[idx].clips, c)
			} else {
				groupIdx[key] = len(groups)
				groups = append(groups, regexGroup{key: key, clips: []FlexibleClipRef{c}})
			}
		}

		rows := make([]FlexibleEpisodeRow, 0, len(groups))
		for i, g := range groups {
			rows = append(rows, buildEpisodeRowFromClipGroup(m, startEp+i, title, g.key, g.clips,
				fmt.Sprintf("按正则「%s」匹配章节 [%s]（含 %d 个片段）", req.ChapterRegex, g.key, len(g.clips))))
		}
		return rows, nil
	}

	// 4c) Built-in Smart Chapter Grouping via ParseChapterSortKey (main chapter + sub-chapters grouped together)
	type smartGroup struct {
		key   string
		clips []FlexibleClipRef
	}
	var groups []smartGroup
	groupIdx := make(map[string]int)

	for _, c := range m.Clips {
		k := ParseChapterSortKey(c.Name)
		gKey := ""
		if k.HasMainNumber {
			gKey = fmt.Sprintf("第%d章", k.MainNumber)
		} else if len(groups) > 0 {
			gKey = groups[len(groups)-1].key
		} else {
			gKey = c.Name
		}
		if idx, exists := groupIdx[gKey]; exists {
			groups[idx].clips = append(groups[idx].clips, c)
		} else {
			groupIdx[gKey] = len(groups)
			groups = append(groups, smartGroup{key: gKey, clips: []FlexibleClipRef{c}})
		}
	}

	rows := make([]FlexibleEpisodeRow, 0, len(groups))
	for i, g := range groups {
		rows = append(rows, buildEpisodeRowFromClipGroup(m, startEp+i, title, g.key, g.clips,
			fmt.Sprintf("按智能章节编号识别归组 [%s]（含 %d 个片段）", g.key, len(g.clips))))
	}
	return rows, nil
}

// ============================================================================
// Mode 5: by_company_preset (100% 保留原公司标准 1-2 续段合并 + 前10集加长规则)
// ============================================================================

func planSplitByCompanyPreset(m *splitSourceModel, req FlexibleSplitRequest, startEp int, title string) ([]FlexibleEpisodeRow, error) {
	mergeFirst := true
	if req.MergeFirstContinuation != nil {
		mergeFirst = *req.MergeFirstContinuation
	}

	var rows []FlexibleEpisodeRow
	cursorUs := int64(0)
	epNum := startEp
	segIdx := 0

	if mergeFirst && epNum == 1 && len(m.Clips) >= 2 {
		secondName := m.Clips[1].Name
		if IsFirstEpisodeContinuation(secondName) {
			mergedEnd := m.Clips[1].EndUs
			rows = append(rows, buildEpisodeRowFromWindow(m, epNum, title, "", 0, mergedEnd,
				snapDecision{chosenUs: mergedEnd, kind: "company_rule"}, false,
				fmt.Sprintf("公司标准规则：已将第1集与「%s」自动合并", secondName)))
			cursorUs = mergedEnd
			epNum++
			segIdx = 2
		}
	}

	for segIdx < len(m.Clips) {
		targetMinUs := int64(60_000_000)
		targetMaxUs := int64(75_000_000)
		ruleLabel := "60–75 秒标准切点规则"
		if req.FirstTenMinSec >= 120 && epNum <= 10 {
			targetMinUs = int64(req.FirstTenMinSec) * 1_000_000
			targetMaxUs = 180_000_000
			ruleLabel = fmt.Sprintf("%d–180 秒前10集加长规则", req.FirstTenMinSec)
		}

		chosenIdx := segIdx
		for j := segIdx; j < len(m.Clips); j++ {
			candEnd := m.Clips[j].EndUs
			span := candEnd - cursorUs
			chosenIdx = j
			if span >= targetMinUs {
				break
			}
		}

		endUs := m.Clips[chosenIdx].EndUs
		remUs := m.TotalUs - endUs
		if remUs > 0 && remUs < 50_000_000 && chosenIdx < len(m.Clips)-1 && epNum > 1 {
			rows = append(rows, buildEpisodeRowFromWindow(m, epNum, title, "", cursorUs, m.TotalUs,
				snapDecision{chosenUs: m.TotalUs, kind: "company_rule"}, true,
				ruleLabel+"；片尾不足 50 秒已自动并入本集"))
			break
		}

		spanUs := endUs - cursorUs
		row := buildEpisodeRowFromWindow(m, epNum, title, "", cursorUs, endUs,
			snapDecision{chosenUs: endUs, kind: "company_rule"}, false,
			"符合 "+ruleLabel+"，接缝位于安全镜头边界")
		if spanUs < targetMinUs && chosenIdx == len(m.Clips)-1 && len(m.Clips) == 1 {
			row.State = "待核对"
			row.Reason = fmt.Sprintf("片段时长 %.1fs 短于 %ds，完整保留供人工核对", float64(spanUs)/1e6, targetMinUs/1_000_000)
		} else if spanUs > targetMaxUs {
			row.State = "待核对"
			row.Reason = fmt.Sprintf("单镜头跨度 %.1fs 超过上限 %ds，请在核对表微调切点", float64(spanUs)/1e6, targetMaxUs/1_000_000)
		}
		rows = append(rows, row)
		cursorUs = endUs
		epNum++
		segIdx = chosenIdx + 1
	}
	return rows, nil
}

// ============================================================================
// Dialogue-Safe Cut Point Snapping Engine
// ============================================================================

type snapDecision struct {
	chosenUs          int64
	kind              string // silence | shot_seam | dialogue_gap | exact | chapter_boundary | company_rule
	shiftMs           int64
	dialogueProtected bool
	note              string
}

func snapCutPoint(m *splitSourceModel, idealUs, minBound, maxBound, snapWindowUs, protectUs int64) snapDecision {
	if idealUs < minBound {
		idealUs = minBound
	}
	if idealUs > maxBound {
		idealUs = maxBound
	}

	idealHitsDialogue, hitDlg := hitsDialogueInterior(m.Dialogues, idealUs, protectUs)

	if snapWindowUs <= 0 && !idealHitsDialogue {
		return snapDecision{chosenUs: idealUs, kind: "exact"}
	}

	winStart := maxInt64(minBound, idealUs-snapWindowUs)
	winEnd := minInt64(maxBound, idealUs+snapWindowUs)

	type candidate struct {
		pos      int64
		kind     string
		priority float64 // higher is better
	}
	var cands []candidate

	// 1. Explicit silence spans inside search window (highest preference)
	for _, sil := range m.Silences {
		ovS := maxInt64(sil.StartUs, winStart)
		ovE := minInt64(sil.EndUs, winEnd)
		if ovE > ovS {
			mid := (ovS + ovE) / 2
			cands = append(cands, candidate{pos: mid, kind: "silence", priority: 300})
			if idealUs >= ovS && idealUs <= ovE {
				cands = append(cands, candidate{pos: idealUs, kind: "silence", priority: 320})
			}
		}
	}

	// 2. Clean video shot seams inside search window
	for _, seam := range m.SeamsUs {
		if seam >= winStart && seam <= winEnd {
			cands = append(cands, candidate{pos: seam, kind: "shot_seam", priority: 200})
		}
	}

	// 3. Dialogue boundary edges & inter-dialogue gaps inside search window
	for i, d := range m.Dialogues {
		leftSafe := d.StartUs - protectUs
		if leftSafe >= winStart && leftSafe <= winEnd {
			cands = append(cands, candidate{pos: leftSafe, kind: "dialogue_gap", priority: 150})
		}
		rightSafe := d.EndUs + protectUs
		if rightSafe >= winStart && rightSafe <= winEnd {
			cands = append(cands, candidate{pos: rightSafe, kind: "dialogue_gap", priority: 150})
		}
		if i+1 < len(m.Dialogues) && m.Dialogues[i+1].StartUs > d.EndUs+2*protectUs {
			gapMid := (d.EndUs + m.Dialogues[i+1].StartUs) / 2
			if gapMid >= winStart && gapMid <= winEnd {
				cands = append(cands, candidate{pos: gapMid, kind: "dialogue_gap", priority: 180})
			}
		}
	}

	// 4. Exact ideal point itself if it does NOT slice through dialogue
	if !idealHitsDialogue {
		cands = append(cands, candidate{pos: idealUs, kind: "exact", priority: 120})
	}

	// Score all dialogue-safe candidates
	bestIdx := -1
	bestScore := -1e18
	for i, c := range cands {
		if hit, _ := hitsDialogueInterior(m.Dialogues, c.pos, protectUs); hit {
			continue
		}
		distSec := float64(absInt64(c.pos-idealUs)) / 1e6
		sc := c.priority - distSec*45.0
		if sc > bestScore {
			bestScore = sc
			bestIdx = i
		}
	}

	if bestIdx >= 0 {
		chosen := cands[bestIdx]
		shiftMs := (chosen.pos - idealUs) / 1000
		note := ""
		if idealHitsDialogue {
			note = fmt.Sprintf("原切点 %s 命中台词「%s」，已自动避让并吸附至 %s (%+dms) 保护人声",
				FormatTimecodeUs(idealUs), truncatePreview(hitDlg.Text, 12), FormatTimecodeUs(chosen.pos), shiftMs)
		} else if chosen.kind == "silence" && shiftMs != 0 {
			note = fmt.Sprintf("已吸附至静音间隙 %s (%+dms)", FormatTimecodeUs(chosen.pos), shiftMs)
		} else if chosen.kind == "shot_seam" && shiftMs != 0 {
			note = fmt.Sprintf("已吸附至镜头接缝 %s (%+dms)", FormatTimecodeUs(chosen.pos), shiftMs)
		}
		return snapDecision{
			chosenUs:          chosen.pos,
			kind:              chosen.kind,
			shiftMs:           shiftMs,
			dialogueProtected: idealHitsDialogue,
			note:              note,
		}
	}

	// Fallback when idealUs sits inside a very long dialogue exceeding snapWindowUs:
	// Expand cleanly to the nearest dialogue outer edge within (minBound, maxBound) so vocal is NEVER sliced!
	if idealHitsDialogue {
		edgeLeft := hitDlg.StartUs - protectUs
		edgeRight := hitDlg.EndUs + protectUs
		var safeEdge int64 = -1
		bestDist := int64(math.MaxInt64)
		for _, edge := range []int64{edgeLeft, edgeRight} {
			if edge >= minBound && edge <= maxBound {
				if hit, _ := hitsDialogueInterior(m.Dialogues, edge, protectUs); !hit {
					dist := absInt64(edge - idealUs)
					if dist < bestDist {
						bestDist = dist
						safeEdge = edge
					}
				}
			}
		}
		if safeEdge >= 0 {
			shiftMs := (safeEdge - idealUs) / 1000
			return snapDecision{
				chosenUs:          safeEdge,
				kind:              "dialogue_gap",
				shiftMs:           shiftMs,
				dialogueProtected: true,
				note: fmt.Sprintf("原切点 %s 位于长台词「%s」内部，已自动跨窗移至对白边界 %s (%+dms) 避免腰斩人声",
					FormatTimecodeUs(idealUs), truncatePreview(hitDlg.Text, 12), FormatTimecodeUs(safeEdge), shiftMs),
			}
		}
	}

	return snapDecision{
		chosenUs:          idealUs,
		kind:              "exact",
		dialogueProtected: false,
	}
}

func hitsDialogueInterior(dialogues []timeSpanUs, posUs, protectUs int64) (bool, timeSpanUs) {
	for _, d := range dialogues {
		if posUs <= d.StartUs {
			break
		}
		// Inside dialogue interior if strictly past start+margin and strictly before end-margin
		// (if dialogue is very short <= 2*protectUs, protect its whole interior (start, end))
		innerStart := d.StartUs + protectUs
		innerEnd := d.EndUs - protectUs
		if innerEnd <= innerStart {
			innerStart = d.StartUs
			innerEnd = d.EndUs
		}
		if posUs > innerStart && posUs < innerEnd {
			return true, d
		}
	}
	return false, timeSpanUs{}
}

// ============================================================================
// Episode Row Builders & Timecode Parsers
// ============================================================================

func buildEpisodeRowFromWindow(m *splitSourceModel, epNum int, dramaTitle, chapterKey string, startUs, endUs int64, dec snapDecision, tailMerged bool, reason string) FlexibleEpisodeRow {
	var clipIDs, clipNames []string
	for _, c := range m.Clips {
		if c.EndUs > startUs && c.StartUs < endUs {
			clipIDs = append(clipIDs, c.ID)
			clipNames = append(clipNames, c.Name)
		}
	}
	preview := buildBoundaryPreview(m, startUs, endUs, clipNames)
	state := "预检通过"
	if dec.dialogueProtected {
		state = "已保护微调"
	}
	return FlexibleEpisodeRow{
		EpisodeNumber:     epNum,
		Title:             fmt.Sprintf("%s-第%02d集", dramaTitle, epNum),
		ChapterKey:        chapterKey,
		StartUs:           startUs,
		EndUs:             endUs,
		StartTimecode:     FormatTimecodeUs(startUs),
		EndTimecode:       FormatTimecodeUs(endUs),
		DurationSec:       round2(float64(endUs-startUs) / 1e6),
		ClipCount:         len(clipIDs),
		ClipIDs:           clipIDs,
		ClipNames:         clipNames,
		Ranges:            []FlexibleRangeWindow{{StartUs: startUs, EndUs: endUs}},
		BoundaryPreview:   preview,
		DialogueProtected: dec.dialogueProtected,
		SnapKind:          dec.kind,
		SnapShiftMs:       dec.shiftMs,
		TailMerged:        tailMerged,
		State:             state,
		Reason:            reason,
	}
}

func buildEpisodeRowFromClipGroup(m *splitSourceModel, epNum int, dramaTitle, chapterKey string, clips []FlexibleClipRef, reason string) FlexibleEpisodeRow {
	var clipIDs, clipNames []string
	var ranges []FlexibleRangeWindow
	var totalDurUs int64
	minStart := clips[0].StartUs
	maxEnd := clips[0].EndUs

	for _, c := range clips {
		clipIDs = append(clipIDs, c.ID)
		clipNames = append(clipNames, c.Name)
		totalDurUs += c.EndUs - c.StartUs
		if c.StartUs < minStart {
			minStart = c.StartUs
		}
		if c.EndUs > maxEnd {
			maxEnd = c.EndUs
		}
		// Coalesce adjacent contiguous ranges
		if len(ranges) > 0 && absInt64(ranges[len(ranges)-1].EndUs-c.StartUs) <= 10_000 {
			ranges[len(ranges)-1].EndUs = c.EndUs
		} else {
			ranges = append(ranges, FlexibleRangeWindow{StartUs: c.StartUs, EndUs: c.EndUs})
		}
	}
	preview := fmt.Sprintf("分组片段：%s", strings.Join(clipNames, " + "))
	if len([]rune(preview)) > 80 {
		preview = string([]rune(preview)[:77]) + "..."
	}
	return FlexibleEpisodeRow{
		EpisodeNumber:   epNum,
		Title:           fmt.Sprintf("%s-第%02d集", dramaTitle, epNum),
		ChapterKey:      chapterKey,
		StartUs:         minStart,
		EndUs:           maxEnd,
		StartTimecode:   FormatTimecodeUs(minStart),
		EndTimecode:     FormatTimecodeUs(maxEnd),
		DurationSec:     round2(float64(totalDurUs) / 1e6),
		ClipCount:       len(clips),
		ClipIDs:         clipIDs,
		ClipNames:       clipNames,
		Ranges:          ranges,
		BoundaryPreview: preview,
		SnapKind:        "chapter_boundary",
		State:           "预检通过",
		Reason:          reason,
	}
}

func buildBoundaryPreview(m *splitSourceModel, startUs, endUs int64, clipNames []string) string {
	var parts []string
	if len(clipNames) == 1 {
		parts = append(parts, "片段:"+clipNames[0])
	} else if len(clipNames) > 1 {
		parts = append(parts, fmt.Sprintf("首[%s]→尾[%s]", clipNames[0], clipNames[len(clipNames)-1]))
	}
	// Find closing dialogue right before endUs & opening dialogue right after endUs
	var prevDlg, nextDlg string
	for _, d := range m.Dialogues {
		if d.EndUs <= endUs+100_000 && d.StartUs >= startUs {
			if d.Text != "" {
				prevDlg = d.Text
			}
		}
		if nextDlg == "" && d.StartUs >= endUs-50_000 && d.Text != "" {
			nextDlg = d.Text
		}
	}
	if prevDlg != "" {
		parts = append(parts, "尾句「"+truncatePreview(prevDlg, 14)+"」")
	}
	if nextDlg != "" && endUs < m.TotalUs {
		parts = append(parts, "下集起「"+truncatePreview(nextDlg, 14)+"」")
	}
	if len(parts) == 0 {
		return fmt.Sprintf("%s ~ %s", FormatTimecodeUs(startUs), FormatTimecodeUs(endUs))
	}
	return strings.Join(parts, " | ")
}

func truncatePreview(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes]) + "…"
}

// ParseFlexibleTimecodeToUs parses "HH:MM:SS.mmm", "HH:MM:SS", "MM:SS.mmm", "MM:SS", "90.5", "90s", or "90000ms" into microseconds.
func ParseFlexibleTimecodeToUs(raw string) (int64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, errors.New("空时间码")
	}
	lower := strings.ToLower(s)
	if strings.HasSuffix(lower, "ms") {
		v, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(lower, "ms")), 64)
		if err != nil {
			return 0, err
		}
		return int64(math.Round(v * 1000)), nil
	}
	if strings.HasSuffix(lower, "s") && !strings.Contains(lower, ":") {
		v, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(lower, "s")), 64)
		if err != nil {
			return 0, err
		}
		return int64(math.Round(v * 1e6)), nil
	}
	if !strings.Contains(s, ":") {
		v, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return 0, err
		}
		return int64(math.Round(v * 1e6)), nil
	}

	s = strings.ReplaceAll(s, ",", ".")
	parts := strings.Split(s, ":")
	if len(parts) != 2 && len(parts) != 3 {
		return 0, fmt.Errorf("无法识别的时间码: %s", raw)
	}
	var h, m int64
	var sec float64
	var err error
	if len(parts) == 2 {
		m, err = strconv.ParseInt(strings.TrimSpace(parts[0]), 10, 64)
		if err != nil {
			return 0, err
		}
		sec, err = strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
		if err != nil {
			return 0, err
		}
	} else {
		h, err = strconv.ParseInt(strings.TrimSpace(parts[0]), 10, 64)
		if err != nil {
			return 0, err
		}
		m, err = strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
		if err != nil {
			return 0, err
		}
		sec, err = strconv.ParseFloat(strings.TrimSpace(parts[2]), 64)
		if err != nil {
			return 0, err
		}
	}
	if h < 0 || m < 0 || sec < 0 {
		return -1, nil
	}
	totalSec := float64(h*3600+m*60) + sec
	return int64(math.Round(totalSec * 1e6)), nil
}

// FormatTimecodeUs formats microseconds as "HH:MM:SS.mmm".
func FormatTimecodeUs(us int64) string {
	if us < 0 {
		us = 0
	}
	ms := us / 1000
	h := ms / 3_600_000
	ms %= 3_600_000
	m := ms / 60_000
	ms %= 60_000
	s := ms / 1_000
	rem := ms % 1_000
	return fmt.Sprintf("%02d:%02d:%02d.%03d", h, m, s, rem)
}

// ============================================================================
// Atomic Per-Episode Jianying 6.0.1 Draft Export + JSON/CSV Checklists
// ============================================================================

func exportFlexibleSplitDrafts(
	model *splitSourceModel,
	plan *FlexibleSplitPlan,
	episodes []FlexibleEpisodeRow,
	absOut string,
	allowOverwrite bool,
	allowWhileRunning bool,
	sandboxRoot string,
	checkAlive func() bool,
	sb *SandboxResolver,
	userID string,
) (*FlexibleSplitExecuteResult, error) {
	if checkAlive == nil {
		checkAlive = timeline.DefaultIsJianyingRunning
	}
	if !allowWhileRunning && checkAlive() {
		return nil, timeline.ErrJianyingProcessBusy
	}
	if err := os.MkdirAll(absOut, 0o755); err != nil {
		return nil, fmt.Errorf("创建分集输出目录失败: %w", err)
	}

	dramaTitle := sanitizeFileName(plan.DramaTitle)
	if dramaTitle == "" {
		dramaTitle = "自由分集"
	}

	var draftNames []string
	var draftDirs []string

	for _, ep := range episodes {
		ranges := ep.Ranges
		if len(ranges) == 0 {
			if ep.EndUs <= ep.StartUs || ep.StartUs < 0 {
				return nil, fmt.Errorf("第 %d 集切点范围无效 (%d ~ %d us)", ep.EpisodeNumber, ep.StartUs, ep.EndUs)
			}
			ranges = []FlexibleRangeWindow{{StartUs: ep.StartUs, EndUs: ep.EndUs}}
		}
		epName := sanitizeFileName(ep.Title)
		if epName == "" {
			epName = fmt.Sprintf("%s-第%02d集", dramaTitle, ep.EpisodeNumber)
		}
		epDir := filepath.Join(absOut, epName)
		stageDir := filepath.Join(absOut, ".huahua-flex-stage-"+newHexID(6))
		if sandboxRoot != "" && (!isStrictChildOfRoot(sandboxRoot, epDir) || !isStrictChildOfRoot(sandboxRoot, stageDir)) {
			return nil, ErrSandboxForbidden
		}

		if info, stErr := os.Stat(epDir); stErr == nil && info.IsDir() {
			if timeline.HasDraftLockFile(epDir) {
				return nil, fmt.Errorf("%w: %s", timeline.ErrDraftLocked, epName)
			}
			if !allowOverwrite {
				return nil, fmt.Errorf("目标分集草稿已存在 (%s)，请开启允许覆盖", epName)
			}
		}

		var sliced *timeline.JianyingDraftContent
		if len(ranges) == 1 {
			sliced = sliceJianyingDraftWindow(model.MotherDraft, epName, ranges[0].StartUs, ranges[0].EndUs)
		} else {
			sliced = sliceJianyingDraftMultiWindows(model.MotherDraft, epName, ranges)
		}
		if sb != nil && sb.IsServerMode() {
			sanitizeDraftMaterialPathsForServer(sb, userID, sliced)
		}

		contentBytes, err := json.MarshalIndent(sliced, "", "  ")
		if err != nil {
			return nil, err
		}
		nowUs := time.Now().UnixMicro()
		foldDisp := filepath.ToSlash(epDir)
		rootDisp := filepath.ToSlash(absOut)
		if sb != nil && sb.IsServerMode() {
			foldDisp = sb.DisplayPath(userID, epDir)
			rootDisp = sb.DisplayPath(userID, absOut)
		}
		meta := timeline.JianyingDraftMetaInfo{
			DraftID:         sliced.ID,
			DraftName:       epName,
			DraftFoldPath:   foldDisp,
			DraftRootPath:   rootDisp,
			TmDuration:      sliced.Duration,
			TmDraftCreate:   nowUs,
			TmDraftModified: nowUs,
			DraftMaterials:  []map[string]any{{"type": 0, "value": []any{}}},
		}
		metaBytes, err := json.MarshalIndent(&meta, "", "  ")
		if err != nil {
			return nil, err
		}

		if err := os.MkdirAll(stageDir, 0o755); err != nil {
			return nil, err
		}
		if err := writeAtomicFile(filepath.Join(stageDir, "draft_content.json"), contentBytes); err != nil {
			_ = os.RemoveAll(stageDir)
			return nil, err
		}
		if err := writeAtomicFile(filepath.Join(stageDir, "draft_meta_info.json"), metaBytes); err != nil {
			_ = os.RemoveAll(stageDir)
			return nil, err
		}

		if info, stErr := os.Stat(epDir); stErr == nil && info.IsDir() {
			bakDir := filepath.Join(absOut, ".huahua-flex-bak-"+newHexID(6))
			if err := os.Rename(epDir, bakDir); err != nil {
				_ = os.RemoveAll(stageDir)
				return nil, fmt.Errorf("无法安全替换已有分集草稿 [%s]: %w", epName, err)
			}
			if err := os.Rename(stageDir, epDir); err != nil {
				_ = os.Rename(bakDir, epDir)
				_ = os.RemoveAll(stageDir)
				return nil, fmt.Errorf("提交分集草稿 [%s] 失败，已自动回滚: %w", epName, err)
			}
			_ = os.RemoveAll(bakDir)
		} else {
			if err := os.Rename(stageDir, epDir); err != nil {
				_ = os.RemoveAll(stageDir)
				return nil, fmt.Errorf("提交分集草稿 [%s] 失败: %w", epName, err)
			}
		}

		draftNames = append(draftNames, epName)
		draftDirs = append(draftDirs, epDir)
	}

	// Write JSON & UTF-8 BOM CSV verification checklists atomically
	manifestJSONPath := filepath.Join(absOut, dramaTitle+"_分集核对表.json")
	manifestCSVPath := filepath.Join(absOut, dramaTitle+"_分集核对表.csv")

	manifestDoc := map[string]any{
		"mode":            plan.Mode,
		"dramaTitle":      dramaTitle,
		"generatedAt":     time.Now().Format(time.RFC3339),
		"totalDurationUs": plan.TotalUs,
		"episodeCount":    len(episodes),
		"episodes":        episodes,
	}
	if mBytes, err := json.MarshalIndent(manifestDoc, "", "  "); err == nil {
		_ = writeAtomicFile(manifestJSONPath, mBytes)
	}
	if csvBytes, err := buildFlexibleSplitChecklistCSV(episodes); err == nil {
		_ = writeAtomicFile(manifestCSVPath, csvBytes)
	}

	return &FlexibleSplitExecuteResult{
		Mode:             plan.Mode,
		DramaTitle:       dramaTitle,
		GeneratedCount:   len(draftNames),
		OutputRoot:       absOut,
		DraftNames:       draftNames,
		DraftDirs:        draftDirs,
		ManifestJSONPath: manifestJSONPath,
		ManifestCSVPath:  manifestCSVPath,
		Episodes:         episodes,
		Plan:             plan,
	}, nil
}

// sliceJianyingDraftMultiWindows splices multiple (possibly non-contiguous) ranges from mother into a gapless 0-based Jianying 6.0.1 draft.
func sliceJianyingDraftMultiWindows(mother *timeline.JianyingDraftContent, epName string, windows []FlexibleRangeWindow) *timeline.JianyingDraftContent {
	usedMatIDs := make(map[string]bool)
	tracks := make([]timeline.JianyingTrack, len(mother.Tracks))
	for i, trk := range mother.Tracks {
		tracks[i] = timeline.JianyingTrack{
			ID:       trk.ID,
			Type:     trk.Type,
			Name:     trk.Name,
			Segments: make([]timeline.JianyingSegment, 0),
		}
	}

	var outCursorUs int64
	for wIdx, win := range windows {
		if win.EndUs <= win.StartUs {
			continue
		}
		winDur := win.EndUs - win.StartUs
		for tIdx, trk := range mother.Tracks {
			for _, seg := range trk.Segments {
				sStart := seg.TargetTimerange.Start
				sEnd := sStart + seg.TargetTimerange.Duration
				ovStart := maxInt64(sStart, win.StartUs)
				ovEnd := minInt64(sEnd, win.EndUs)
				if ovEnd <= ovStart {
					continue
				}
				cutHead := ovStart - sStart
				dur := ovEnd - ovStart
				cloned := seg
				cloned.ID = fmt.Sprintf("%s_w%d", seg.ID, wIdx+1)
				cloned.TargetTimerange = timeline.JianyingTimeRange{
					Start:    outCursorUs + (ovStart - win.StartUs),
					Duration: dur,
				}
				if seg.SourceTimerange != nil {
					cloned.SourceTimerange = &timeline.JianyingTimeRange{
						Start:    seg.SourceTimerange.Start + cutHead,
						Duration: dur,
					}
				}
				usedMatIDs[seg.MaterialID] = true
				tracks[tIdx].Segments = append(tracks[tIdx].Segments, cloned)
			}
		}
		outCursorUs += winDur
	}

	vids := make([]timeline.JianyingVideoMaterial, 0)
	for _, v := range mother.Materials.Videos {
		if usedMatIDs[v.ID] {
			vids = append(vids, v)
		}
	}
	auds := make([]timeline.JianyingAudioMaterial, 0)
	for _, a := range mother.Materials.Audios {
		if usedMatIDs[a.ID] {
			auds = append(auds, a)
		}
	}
	txts := make([]timeline.JianyingTextMaterial, 0)
	for _, t := range mother.Materials.Texts {
		if usedMatIDs[t.ID] {
			txts = append(txts, t)
		}
	}

	return &timeline.JianyingDraftContent{
		ID:           "jy6_flex_" + newHexID(6),
		Name:         epName,
		Version:      mother.Version,
		NewVersion:   mother.NewVersion,
		Platform:     mother.Platform,
		FPS:          mother.FPS,
		Duration:     outCursorUs,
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

func buildFlexibleSplitChecklistCSV(episodes []FlexibleEpisodeRow) ([]byte, error) {
	var buf bytes.Buffer
	// Write UTF-8 BOM so Excel opens Chinese headers without garbling
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"集号", "分集草稿名", "起点时间码", "终点时间码", "时长(秒)", "片段数", "卡点预览", "对白保护", "吸附方式", "状态", "说明"})
	for _, ep := range episodes {
		prot := "否"
		if ep.DialogueProtected {
			prot = "是"
		}
		_ = w.Write([]string{
			strconv.Itoa(ep.EpisodeNumber),
			ep.Title,
			ep.StartTimecode,
			ep.EndTimecode,
			fmt.Sprintf("%.2f", ep.DurationSec),
			strconv.Itoa(ep.ClipCount),
			ep.BoundaryPreview,
			prot,
			ep.SnapKind,
			ep.State,
			ep.Reason,
		})
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}
