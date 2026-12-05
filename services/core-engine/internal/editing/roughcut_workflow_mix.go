package editing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/timeline"
)

// ============================================================================
// 3. 剧集粗剪 · 含海外漫剧双模 (drama-roughcut)
// ============================================================================

type RoughCutRequest struct {
	Mode              string   `json:"mode"`  // "domestic" | "overseas"
	Title             string   `json:"title"`
	Ratio             string   `json:"ratio"` // 9:16 | 16:9 | 4:5 | 1:1 | 4:3
	MediaDir          string   `json:"mediaDir"`
	ScriptPath        string   `json:"scriptPath,omitempty"`
	ChineseScriptPath string   `json:"chineseScriptPath,omitempty"`
	ScriptText        string   `json:"scriptText,omitempty"`
	ASRCues           []ASRCue `json:"asrCues,omitempty"`
	InspectOnly       bool     `json:"inspectOnly"`
	UseBYOK           bool     `json:"useByok"`
	SimulateFail      bool     `json:"simulateFail"`
	ExportDraftDir    string   `json:"exportDraftDir,omitempty"`
	CreateEditProject bool     `json:"createEditProject"`
	IdempotencyKey    string   `json:"idempotencyKey,omitempty"`
}

type RoughCutResponse struct {
	Session       *RoughCutSession               `json:"session"`
	Project       *EditProject                   `json:"project,omitempty"`
	DraftExport   *timeline.JianyingExportResult `json:"draftExport,omitempty"`
	BillingStatus string                         `json:"billingStatus"` // inspect_free | settled | refunded | byok_free
}

func (s *Service) RunDramaRoughCut(ctx context.Context, userID string, req RoughCutRequest) (*RoughCutResponse, error) {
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

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != "overseas" {
		mode = "domestic"
	}
	ratio := strings.TrimSpace(req.Ratio)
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
	}
	if mode == "overseas" && absChinesePath != "" {
		if bZh, rErr := os.ReadFile(absChinesePath); rErr == nil && strings.TrimSpace(string(bZh)) != "" {
			rawScript = rawScript + "\n" + string(bZh)
		}
	}
	if rawScript == "" {
		return nil, errors.New("请提供 7.2 分镜剧本内容或选择中英双语稿文件")
	}

	extracted := Extract72Dialogues(rawScript, mode)
	if len(extracted) == 0 {
		return nil, errors.New("未从剧本中提取到有效角色对白（屏幕道具字与纯音效行已按规则排除）")
	}

	if totalMediaMs <= 0 {
		totalMediaMs = int64(len(extracted)) * 2800
	}

	// If InspectOnly, return extracted lines & sorted chapters without billing
	if req.InspectOnly {
		aligned, review := AlignRoughCutDialogues(extracted, req.ASRCues, totalMediaMs, len(req.ASRCues) == 0)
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
		}, nil
	}

	// Finding #5: Reserve M1 Membership Credits ("ai_roughcut") with guaranteed defer rollback on ANY downstream error!
	var res *membership.BillingReservation
	if s.membership != nil {
		idemp := defaultText(req.IdempotencyKey, "rc_"+newHexID(8))
		res, err = s.membership.ReserveCreditsForChannel(userID, "ai_roughcut", idemp, 0, req.UseBYOK)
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

	aligned, review := AlignRoughCutDialogues(extracted, req.ASRCues, totalMediaMs, len(req.ASRCues) == 0)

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

	// Execute optional timeline creation & Jianying draft export BEFORE settling credits!
	var builtProj *EditProject
	var draftRes *timeline.JianyingExportResult
	if req.CreateEditProject || absExportParent != "" {
		builtProj, draftRes, err = s.buildTimelineFromRoughCut(userID, sess, probedChapters, req.CreateEditProject, req.ExportDraftDir)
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

	return &RoughCutResponse{
		Session:       sess,
		Project:       builtProj,
		DraftExport:   draftRes,
		BillingStatus: billingStatus,
	}, nil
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
	sess.AlignedItems = append(sess.AlignedItems, AlignedDialogueItem{
		ID:         "aln_rev_" + strconv.Itoa(target.LineIndex),
		LineIndex:  target.LineIndex,
		ShotCode:   target.ShotCode,
		Speaker:    target.Speaker,
		TextZh:     target.TextZh,
		TextEn:     target.TextEn,
		StartMs:    req.StartMs,
		EndMs:      req.EndMs,
		Confidence: 1.0,
	})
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

	return s.buildTimelineFromRoughCut(userID, &sessCopy, nil, true, exportDraftDir)
}

func (s *Service) buildTimelineFromRoughCut(userID string, sess *RoughCutSession, probed []ProbedMedia, saveAsProject bool, exportDraftDir string) (*EditProject, *timeline.JianyingExportResult, error) {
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
	tl.Language = lang
	tl.ProtectDialogue = true

	assets := make(map[string]ProbedMedia)
	if len(probed) > 0 {
		for idx, pm := range probed {
			assets[pm.ID] = pm
			frames := int64(math.Max(1, math.Round(pm.DurationSec*30.0)))
			shotKey := fmt.Sprintf("ch_%d", idx+1)
			_ = tl.AppendLinkedShotBilingual(shotKey, pm.Name, timeline.RationalTime{0, 30}, timeline.RationalTime{frames, 30}, "", "", pm.HasAudio)
			for i := range tl.Clips {
				if tl.Clips[i].AssetID == shotKey {
					tl.Clips[i].AssetID = pm.ID
				}
			}
		}
		for _, item := range sess.AlignedItems {
			stFrames := (item.StartMs * 30) / 1000
			durFrames := ((item.EndMs - item.StartMs) * 30) / 1000
			if durFrames < 5 {
				durFrames = 15
			}
			_, _ = tl.UpsertCaption("cap_"+strconv.Itoa(item.LineIndex), stFrames, durFrames, item.TextZh, item.TextEn, "")
		}
	} else {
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
			_ = tl.AppendLinkedShotBilingual(fmt.Sprintf("rc_%d", idx+1), label, timeline.RationalTime{0, 30}, timeline.RationalTime{frames, 30}, item.TextZh, item.TextEn, true)
		}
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
// 4. 剧集制作工作流 (production-workflow) + BugFix #4 + 花花制作续作.json 断点续作
// ============================================================================

const WorkflowCheckpointFilename = "花花制作续作.json"

type ProductionWorkflowRequest struct {
	Title               string `json:"title"`
	InputDir            string `json:"inputDir"`
	ManualFirstEp       string `json:"manualFirstEp,omitempty"`
	MakeSplit           bool   `json:"makeSplit"`
	SplitMode           string `json:"splitMode"`   // "firstTen" | "legacy"
	FirstTenMin         int    `json:"firstTenMin"` // 120 | 150
	EpisodeCount        int    `json:"episodeCount"`
	SkipEpisodeCover    bool   `json:"skipEpisodeCover"`
	MakeCovers          bool   `json:"makeCovers"`
	UseExistingCovers   bool   `json:"useExistingCovers"`
	ExistingCoversDir   string `json:"existingCoversDir,omitempty"`
	CoversOutputDir     string `json:"coversOutputDir,omitempty"`
	SplitOutputDir      string `json:"splitOutputDir,omitempty"`
	Trailer             bool   `json:"trailer"`
	TrailerMode         string `json:"trailerMode"` // "fixed" | "range"
	TrailerMinSec       int    `json:"trailerMinSec"`
	TrailerMaxSec       int    `json:"trailerMaxSec"`
	TrailerCount        int    `json:"trailerCount"`
	TrailerRatio        string `json:"trailerRatio"` // BugFix #4: MUST preserve 16:9 | 9:16 | 4:5 | 1:1 | 4:3!
	TrailerOutputDir    string `json:"trailerOutputDir,omitempty"`
	Promote             bool   `json:"promote"`
	PromoteMode         string `json:"promoteMode"` // "fixed" | "range"
	PromoteMinSec       int    `json:"promoteMinSec"`
	PromoteMaxSec       int    `json:"promoteMaxSec"`
	PromoteCount        int    `json:"promoteCount"`
	PromoteRatio        string `json:"promoteRatio"` // BugFix #4: MUST preserve 16:9 | 9:16 | 4:5 | 1:1 | 4:3!
	PromoteOutputDir    string `json:"promoteOutputDir,omitempty"`
	SplitRatio          string `json:"splitRatio"` // 9:16 | 16:9 | 4:5 | 1:1 | 4:3
	Quality2K           bool   `json:"quality2k"`
	Resume              bool   `json:"resume"`
	InterruptAfterSteps int    `json:"interruptAfterSteps,omitempty"`
}

type WorkflowStepItem struct {
	Key        string `json:"key"`
	Lane       string `json:"lane"` // covers | split | trailer | promote
	Label      string `json:"label"`
	Ratio      string `json:"ratio,omitempty"`
	Width      int    `json:"width,omitempty"`
	Height     int    `json:"height,omitempty"`
	OutputPath string `json:"outputPath"`
	Completed  bool   `json:"completed"`
}

type WorkflowCheckpoint struct {
	SchemaVersion    int                       `json:"schemaVersion"`
	OwnerUserID      string                    `json:"ownerUserId"`
	Title            string                    `json:"title"`
	Status           string                    `json:"status"` // interrupted | completed
	CanResume        bool                      `json:"canResume"`
	TrailerRatio     string                    `json:"trailerRatio"`
	PromoteRatio     string                    `json:"promoteRatio"`
	SplitRatio       string                    `json:"splitRatio"`
	Quality2K        bool                      `json:"quality2k"`
	FirstTenMin      int                       `json:"firstTenMin"`
	SkipEpisodeCover bool                      `json:"skipEpisodeCover"`
	UseExistingCover bool                      `json:"useExistingCovers"`
	CompletedCount   int                       `json:"completedCount"`
	TotalCount       int                       `json:"totalCount"`
	CheckpointPath   string                    `json:"checkpointPath"`
	SavedRequest     ProductionWorkflowRequest `json:"savedRequest"`
	Steps            []WorkflowStepItem        `json:"steps"`
	UpdatedAt        time.Time                 `json:"updatedAt"`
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
	return nil
}

func (s *Service) InspectWorkflowCheckpoint(userID, outputDir string) (*WorkflowCheckpoint, error) {
	absOut, err := s.sandbox.ResolveStrictChildPath(userID, outputDir, "workflow_out")
	if err != nil {
		return nil, err
	}
	cpFile := filepath.Join(absOut, WorkflowCheckpointFilename)
	raw, err := os.ReadFile(cpFile)
	if err != nil {
		return &WorkflowCheckpoint{
			CanResume:      false,
			Status:         "none",
			CheckpointPath: s.sandbox.DisplayPath(userID, cpFile),
		}, nil
	}
	var cp WorkflowCheckpoint
	if err := json.Unmarshal(raw, &cp); err != nil {
		return nil, fmt.Errorf("解析断点续作文件失败: %w", err)
	}
	if cp.OwnerUserID != "" && cp.OwnerUserID != userID {
		return nil, ErrProjectForbidden
	}
	cp.CheckpointPath = s.sandbox.DisplayPath(userID, cpFile)
	for i := range cp.Steps {
		cp.Steps[i].OutputPath = s.sandbox.DisplayPath(userID, cp.Steps[i].OutputPath)
	}
	return &cp, nil
}

func (s *Service) RunProductionWorkflow(ctx context.Context, userID string, req ProductionWorkflowRequest) (*WorkflowCheckpoint, error) {
	userRoot, err := s.sandbox.UserRoot(userID)
	if err != nil {
		return nil, err
	}

	// Finding #4: Unconditionally validate ALL 7 path fields in req upfront (even for disabled lanes)!
	if err := s.validateAllWorkflowPaths(userID, &req); err != nil {
		return nil, err
	}

	primaryRawOut := s.selectPrimaryWorkflowOut(req)
	absPrimaryOut, err := s.sandbox.ResolveStrictChildPath(userID, primaryRawOut, "workflow_out/split")
	if err != nil {
		return nil, err
	}
	cpFile := filepath.Join(absPrimaryOut, WorkflowCheckpointFilename)

	completedSet := make(map[string]bool)
	if req.Resume {
		if raw, rErr := os.ReadFile(cpFile); rErr == nil {
			var prev WorkflowCheckpoint
			if json.Unmarshal(raw, &prev) == nil {
				if prev.OwnerUserID != "" && prev.OwnerUserID != userID {
					return nil, ErrProjectForbidden
				}
				for _, st := range prev.Steps {
					if st.Completed {
						completedSet[st.Key] = true
					}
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

	// BugFix #4: Preserve user-chosen trailerRatio & promoteRatio across ALL 5 supported ratios!
	if strings.TrimSpace(req.TrailerRatio) == "" {
		req.TrailerRatio = "16:9"
	}
	if strings.TrimSpace(req.PromoteRatio) == "" {
		req.PromoteRatio = "16:9"
	}
	if strings.TrimSpace(req.SplitRatio) == "" {
		req.SplitRatio = "9:16"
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
	if err := timeline.ValidateRatio(req.SplitRatio); err != nil {
		return nil, err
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
	if req.EpisodeCount <= 0 {
		req.EpisodeCount = 3
	}
	if req.EpisodeCount > 200 {
		req.EpisodeCount = 200
	}

	var absCoversDir, absSplitDir, absTrailerDir, absPromoteDir, absExistingCovers string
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

	var steps []WorkflowStepItem
	if req.MakeCovers {
		cw, ch, _ := timeline.ResolveCanvasDimensions(req.SplitRatio, req.Quality2K)
		for ep := 1; ep <= req.EpisodeCount; ep++ {
			key := fmt.Sprintf("cover_%02d", ep)
			outFile := filepath.Join(absCoversDir, fmt.Sprintf("%02d.png", ep))
			steps = append(steps, WorkflowStepItem{
				Key: key, Lane: "covers", Label: fmt.Sprintf("生成剧集编号封面 #%02d", ep),
				Ratio: req.SplitRatio, Width: cw, Height: ch, OutputPath: outFile, Completed: completedSet[key],
			})
		}
	}
	if req.MakeSplit {
		sw, sh, _ := timeline.ResolveCanvasDimensions(req.SplitRatio, req.Quality2K)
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
			steps = append(steps, WorkflowStepItem{
				Key: key, Lane: "split", Label: fmt.Sprintf("%s-第%d集 (%s, %s)", title, ep, minNote, coverTag),
				Ratio: req.SplitRatio, Width: sw, Height: sh, OutputPath: outDraft, Completed: completedSet[key],
			})
		}
	}
	if req.Trailer {
		tw, th, _ := timeline.ResolveCanvasDimensions(req.TrailerRatio, req.Quality2K)
		for i := 1; i <= req.TrailerCount; i++ {
			key := fmt.Sprintf("trailer_%02d", i)
			outDraft := filepath.Join(absTrailerDir, fmt.Sprintf("%s-预告片%02d", title, i))
			steps = append(steps, WorkflowStepItem{
				Key: key, Lane: "trailer", Label: fmt.Sprintf("生成预告混剪 #%02d (%s · %dx%d)", i, req.TrailerRatio, tw, th),
				Ratio: req.TrailerRatio, Width: tw, Height: th, OutputPath: outDraft, Completed: completedSet[key],
			})
		}
	}
	if req.Promote {
		pw, ph, _ := timeline.ResolveCanvasDimensions(req.PromoteRatio, req.Quality2K)
		for i := 1; i <= req.PromoteCount; i++ {
			key := fmt.Sprintf("promote_%02d", i)
			outDraft := filepath.Join(absPromoteDir, fmt.Sprintf("%s-推剧成片%02d", title, i))
			steps = append(steps, WorkflowStepItem{
				Key: key, Lane: "promote", Label: fmt.Sprintf("生成推剧成片 #%02d (%s · %dx%d)", i, req.PromoteRatio, pw, ph),
				Ratio: req.PromoteRatio, Width: pw, Height: ph, OutputPath: outDraft, Completed: completedSet[key],
			})
		}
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
		switch st.Lane {
		case "covers":
			if err := writeSolidPNG(st.OutputPath, st.Width/2, st.Height/2, uint8(40+i*17), 90, 150); err != nil {
				return nil, err
			}
		case "split", "trailer", "promote":
			tl, _ := timeline.NewTimelineWithRationalFPS("wf_"+st.Key, filepath.Base(st.OutputPath), st.Ratio, 30, 1)
			tl.Quality2K = req.Quality2K
			durFrames := int64(60 * 30)
			if st.Lane == "split" && req.SplitMode == "firstTen" && strings.HasPrefix(st.Key, "split_") && st.Key != "split_01" {
				durFrames = int64(req.FirstTenMin * 30)
			} else if st.Lane == "trailer" && req.TrailerMinSec > 0 {
				durFrames = int64(req.TrailerMinSec * 30)
			} else if st.Lane == "promote" && req.PromoteMinSec > 0 {
				durFrames = int64(req.PromoteMinSec * 30)
			}
			if st.Lane == "split" && !req.SkipEpisodeCover {
				_ = tl.AppendLinkedShotBilingual("cover_frame", "首帧编号封面贴片", timeline.RationalTime{0, 30}, timeline.RationalTime{1, 30}, "", "", false)
			}
			_ = tl.AppendLinkedShotBilingual("main_"+st.Key, st.Label, timeline.RationalTime{0, 30}, timeline.RationalTime{durFrames, 30}, st.Label, "", true)
			dispFold := ""
			if s.sandbox.IsServerMode() {
				dispFold = s.sandbox.DisplayPath(userID, st.OutputPath)
			}
			if _, err := timeline.ExportJianyingDraftAtomic(tl, nil, timeline.JianyingExportOptions{
				DraftName:          filepath.Base(st.OutputPath),
				TargetDir:          st.OutputPath,
				DisplayDraftDir:    dispFold,
				SandboxRoot:        sbRoot,
				AllowOverwrite:     true,
				AllowWhileRunning:  true,
				CheckJianyingAlive: s.checkJianyingAlive,
			}); err != nil {
				return nil, err
			}
		}

		st.Completed = true
		executedInThisRun++
		if err := s.writeWorkflowCheckpointAtomic(cpFile, userID, req, steps, true); err != nil {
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
	if err := s.writeWorkflowCheckpointAtomic(cpFile, userID, req, steps, !allDone); err != nil {
		return nil, err
	}

	return s.InspectWorkflowCheckpoint(userID, s.sandbox.DisplayPath(userID, absPrimaryOut))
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

func (s *Service) writeWorkflowCheckpointAtomic(cpFile, userID string, req ProductionWorkflowRequest, steps []WorkflowStepItem, hasPending bool) error {
	done := 0
	diskSteps := make([]WorkflowStepItem, len(steps))
	for i, st := range steps {
		if st.Completed {
			done++
		}
		stCopy := st
		if s.sandbox.IsServerMode() {
			stCopy.OutputPath = s.sandbox.DisplayPath(userID, st.OutputPath)
		}
		diskSteps[i] = stCopy
	}
	status := "completed"
	if hasPending || done < len(steps) {
		status = "interrupted"
	}
	cp := WorkflowCheckpoint{
		SchemaVersion:    1,
		OwnerUserID:      userID,
		Title:            req.Title,
		Status:           status,
		CanResume:        done < len(steps),
		TrailerRatio:     req.TrailerRatio,
		PromoteRatio:     req.PromoteRatio,
		SplitRatio:       req.SplitRatio,
		Quality2K:        req.Quality2K,
		FirstTenMin:      req.FirstTenMin,
		SkipEpisodeCover: req.SkipEpisodeCover,
		UseExistingCover: req.UseExistingCovers,
		CompletedCount:   done,
		TotalCount:       len(steps),
		CheckpointPath:   s.sandbox.DisplayPath(userID, cpFile),
		SavedRequest:     req,
		Steps:            diskSteps,
		UpdatedAt:        time.Now(),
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
// 5. 智能混剪 (smart-mix) · Content-Fingerprint Deduplication & Beat/Highlight Mix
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
	Ratio             string   `json:"ratio"`        // 9:16 | 16:9 | 4:5 | 1:1 | 4:3
	VariantCount      int      `json:"variantCount"` // 1..20
	CreateEditProject bool     `json:"createEditProject"`
	ExportDraftDir    string   `json:"exportDraftDir,omitempty"`
}

type SmartMixClipItem struct {
	AssetID     string  `json:"assetId"`
	MediaName   string  `json:"mediaName"`
	DisplayPath string  `json:"displayPath"`
	StartSec    float64 `json:"startSec"`
	DurationSec float64 `json:"durationSec"`
	Score       float64 `json:"score"`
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
	Variants           []SmartMixVariant              `json:"variants"`
	Project            *EditProject                   `json:"project,omitempty"`
	DraftExport        *timeline.JianyingExportResult `json:"draftExport,omitempty"`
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

	var beatIntervals []float64
	if strings.EqualFold(req.MixMode, "beat_sync") && absMusicPath != "" {
		beatIntervals = detectWAVBeatsOrGrid(absMusicPath)
	} else if strings.EqualFold(req.MixMode, "beat_sync") {
		beatIntervals = []float64{1.2, 1.5, 1.8, 1.2, 2.0}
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

	var pool []SmartMixClipItem
	for mIdx, m := range uniqueMedia {
		segLen := 2.0
		if len(beatIntervals) > 0 {
			segLen = beatIntervals[mIdx%len(beatIntervals)]
		}
		if segLen > m.DurationSec {
			segLen = m.DurationSec
		}
		for st := 0.0; st+0.25 < m.DurationSec; st += segLen {
			d := math.Min(segLen, m.DurationSec-st)
			score := 60.0 + float64((mIdx*13+int(st*10))%35)
			pool = append(pool, SmartMixClipItem{
				AssetID:     m.ID,
				MediaName:   m.Name,
				DisplayPath: m.DisplayPath,
				StartSec:    math.Round(st*1000) / 1000,
				DurationSec: math.Round(d*1000) / 1000,
				Score:       score,
			})
		}
	}

	usedSignatures := make(map[string]bool)
	var variants []SmartMixVariant

	for v := 0; v < variantCount; v++ {
		ranked := make([]SmartMixClipItem, len(pool))
		copy(ranked, pool)
		if !strings.EqualFold(req.MixMode, "sequential") {
			sort.SliceStable(ranked, func(i, j int) bool {
				si := ranked[i].Score + float64(((i+1)*(v+3)*17)%23)
				sj := ranked[j].Score + float64(((j+1)*(v+3)*17)%23)
				return si > sj
			})
		} else if v > 0 && len(ranked) > 1 {
			shift := v % len(ranked)
			ranked = append(ranked[shift:], ranked[:shift]...)
		}

		var chosen []SmartMixClipItem
		var acc float64
		for _, c := range ranked {
			if acc >= targetSec-0.05 {
				break
			}
			rem := targetSec - acc
			item := c
			if item.DurationSec > rem {
				item.DurationSec = math.Round(rem*1000) / 1000
			}
			if item.DurationSec < 0.15 {
				continue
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
		BeatsDetectedCount: len(beatIntervals),
		Variants:           variants,
	}

	if len(variants) > 0 && (req.CreateEditProject || absExportParent != "") {
		first := variants[0]
		tl, _ := timeline.NewTimelineWithRationalFPS("mix_"+newHexID(6), "智能混剪成片方案_01", ratio, 30, 1)
		assetMap := make(map[string]ProbedMedia, len(uniqueMedia))
		metaMap := make(map[string]timeline.MediaAssetMeta, len(uniqueMedia))
		for _, m := range uniqueMedia {
			assetMap[m.ID] = m
			tm := m.ToTimelineMeta()
			if s.sandbox.IsServerMode() {
				tm.Path = s.sandbox.DisplayPath(userID, m.Path)
			}
			metaMap[m.ID] = tm
		}
		for idx, c := range first.Clips {
			srcFrames := int64(math.Round(c.StartSec * 30.0))
			durFrames := int64(math.Max(1, math.Round(c.DurationSec*30.0)))
			key := fmt.Sprintf("mx_%d", idx+1)
			_ = tl.AppendLinkedShotBilingual(key, c.MediaName, timeline.RationalTime{srcFrames, 30}, timeline.RationalTime{durFrames, 30}, "", "", true)
			for k := range tl.Clips {
				if tl.Clips[k].AssetID == key {
					tl.Clips[k].AssetID = c.AssetID
				}
			}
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

func detectWAVBeatsOrGrid(absPath string) []float64 {
	raw, err := os.ReadFile(absPath)
	if err != nil || len(raw) < 4000 || string(raw[:4]) != "RIFF" {
		return []float64{1.25, 1.25, 1.5, 1.25}
	}
	pcm := raw[44:]
	const winBytes = 3200 // 0.1s @ 16kHz 16-bit mono
	var energies []float64
	for p := 0; p+winBytes <= len(pcm); p += winBytes {
		var sum float64
		for j := p; j+1 < p+winBytes; j += 2 {
			sample := int16(uint16(pcm[j]) | uint16(pcm[j+1])<<8)
			v := float64(sample)
			sum += v * v
		}
		energies = append(energies, sum/float64(winBytes/2))
	}
	var beatTimes []float64
	lastBeat := -1.0
	for i := 2; i < len(energies)-2; i++ {
		avg := (energies[i-2] + energies[i-1] + energies[i+1] + energies[i+2]) / 4.0
		t := float64(i) * 0.1
		if energies[i] > avg*1.15 && t-lastBeat >= 0.4 {
			beatTimes = append(beatTimes, t)
			lastBeat = t
		}
	}
	if len(beatTimes) < 2 {
		return []float64{1.2, 1.5, 1.2, 1.8}
	}
	var intervals []float64
	for i := 1; i < len(beatTimes); i++ {
		iv := math.Max(0.8, math.Min(4.0, beatTimes[i]-beatTimes[i-1]))
		intervals = append(intervals, math.Round(iv*100)/100)
	}
	return intervals
}
