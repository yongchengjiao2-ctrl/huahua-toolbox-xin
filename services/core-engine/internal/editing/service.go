package editing

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/runtimehub"
	"huahua-toolbox/core-engine/internal/timeline"
)

type Config struct {
	ExtractDialogue    func(string, string) []ExtractedDialogueLine
	DecodeScript       func(string, []byte) (string, string, error)
	DataDir            string
	Mode               string
	WorkspaceConfigDir string
	Membership         *membership.Engine
	CheckJianyingAlive func() bool
}

type EditProject struct {
	ID              string                      `json:"id"`
	OwnerUserID     string                      `json:"ownerUserId"`
	CreatedAt       time.Time                   `json:"createdAt"`
	UpdatedAt       time.Time                   `json:"updatedAt"`
	LastActionLabel string                      `json:"lastActionLabel,omitempty"`
	Assets          map[string]ProbedMedia      `json:"assets"`
	Timeline        *timeline.CanonicalTimeline `json:"timeline"`
	CodexLogs       []CodexRunRecord            `json:"codexLogs,omitempty"`
}

type CodexRunRecord struct {
	ID             string               `json:"id"`
	Instruction    string               `json:"instruction"`
	Preset         string               `json:"preset,omitempty"`
	Status         string               `json:"status"` // settled | refunded | byok_free
	Summary        string               `json:"summary"`
	ActiveDriver   string               `json:"activeDriver,omitempty"` // cli | llm_api | builtin_nle
	FallbackReason string               `json:"fallbackReason,omitempty"`
	ReplyText      string               `json:"replyText,omitempty"`
	PlannedActions []CodexPlannedAction `json:"plannedActions,omitempty"`
	AppliedDiff    *CodexTimelineDiff   `json:"appliedDiff,omitempty"`
	CanUndo        bool                 `json:"canUndo"`
	CanRedo        bool                 `json:"canRedo"`
	LatencyMs      int64                `json:"latencyMs,omitempty"`
	ExtraPayload   map[string]any       `json:"extraPayload,omitempty"`
	ReservationID  string               `json:"reservationId,omitempty"`
	ChargedMicros  int64                `json:"chargedMicros"`
	RefundedMicros int64                `json:"refundedMicros"`
	CreatedAt      time.Time            `json:"createdAt"`
}

type RenamePair struct {
	OriginalPath string `json:"originalPath"`
	TargetPath   string `json:"targetPath"`
	DisplayOrig  string `json:"displayOrig"`
	DisplayDest  string `json:"displayDest"`
}

type RenameTransaction struct {
	ID            string       `json:"id"`
	OwnerUserID   string       `json:"ownerUserId"`
	RenameInPlace bool         `json:"renameInPlace"`
	Status        string       `json:"status"` // committed | rolled_back
	ItemCount     int          `json:"itemCount"`
	Pairs         []RenamePair `json:"pairs"`
	CreatedAt     time.Time    `json:"createdAt"`
	RolledBackAt  *time.Time   `json:"rolledBackAt,omitempty"`
}

type LibraryArchiveEntry struct {
	ID             string            `json:"id"`
	OwnerUserID    string            `json:"ownerUserId"`
	DramaTitle     string            `json:"dramaTitle"`
	EpisodeLabel   string            `json:"episodeLabel"`
	DraftName      string            `json:"draftName"`
	Author         string            `json:"author"`
	BundleSHA256   string            `json:"bundleSha256"`
	FileHashes     map[string]string `json:"fileHashes"`
	TotalBytes     int64             `json:"totalBytes"`
	DurationUs     int64             `json:"durationUs"`
	ArchiveDir     string            `json:"-"`
	ArchiveDisplay string            `json:"archiveDisplay"`
	CreatedAt      time.Time         `json:"createdAt"`
}

type RecycledDraftRecord struct {
	ID              string    `json:"id"`
	OwnerUserID     string    `json:"ownerUserId"`
	DraftName       string    `json:"draftName"`
	OriginalPath    string    `json:"-"`
	OriginalDisplay string    `json:"originalDisplay"`
	RecyclePath     string    `json:"-"`
	RecycleDisplay  string    `json:"recycleDisplay"`
	Reason          string    `json:"reason"`
	RecycledAt      time.Time `json:"recycledAt"`
	Restored        bool      `json:"restored"`
}

type RoughCutSession struct {
	ID             string                  `json:"id"`
	OwnerUserID    string                  `json:"ownerUserId"`
	Mode           string                  `json:"mode"` // domestic | overseas
	Title          string                  `json:"title"`
	Ratio          string                  `json:"ratio"`
	Chapters       []string                `json:"chapters"`
	ExtractedLines []ExtractedDialogueLine `json:"extractedLines"`
	AlignedItems   []AlignedDialogueItem   `json:"alignedItems"`
	ReviewItems    []RoughCutReviewItem    `json:"reviewItems"`
	ReservationID  string                  `json:"reservationId,omitempty"`
	ChargedMicros  int64                   `json:"chargedMicros"`
	CreatedAt      time.Time               `json:"createdAt"`
	UpdatedAt      time.Time               `json:"updatedAt"`
}

type persistentEditingState struct {
	Projects         map[string]*EditProject         `json:"projects"`
	ActiveByUser     map[string]string               `json:"activeByUser"`
	RenameTx         map[string]*RenameTransaction   `json:"renameTx"`
	LibraryArchives  map[string]*LibraryArchiveEntry `json:"libraryArchives"`
	RecycledDrafts   map[string]*RecycledDraftRecord `json:"recycledDrafts"`
	RoughCutSessions map[string]*RoughCutSession     `json:"roughCutSessions"`
}

type Service struct {
	billingBusy            sync.Map // 正在处理的请求编号，见 reserveOnce
	extractDialogue        func(string, string) []ExtractedDialogueLine
	decodeScript           func(string, []byte) (string, string, error)
	mu                     sync.Mutex
	mode                   string
	stateDir               string
	stateFile              string
	sandbox                *SandboxResolver
	toolchain              FFmpegToolchain
	initToolchainAvailable bool
	membership             *membership.Engine
	checkJianyingAlive     func() bool
	borderCache            map[string]*VideoBorderScanResult
	data                   persistentEditingState
}

func NewService(cfg Config) (*Service, error) {
	sb, err := NewSandboxResolver(cfg.DataDir, cfg.Mode)
	if err != nil {
		return nil, err
	}
	stateDir := filepath.Join(cfg.DataDir, "editing_v6")
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		return nil, err
	}
	mode := strings.ToLower(strings.TrimSpace(cfg.Mode))
	if mode != "server" {
		mode = "local"
	}
	tc := DetectFFmpegToolchain(cfg.WorkspaceConfigDir)
	chk := cfg.CheckJianyingAlive
	if chk == nil {
		chk = timeline.DefaultIsJianyingRunning
	}

	svc := &Service{
		extractDialogue: cfg.ExtractDialogue, decodeScript: cfg.DecodeScript,
		mode:                   mode,
		stateDir:               stateDir,
		stateFile:              filepath.Join(stateDir, "editing_state.json"),
		sandbox:                sb,
		toolchain:              tc,
		initToolchainAvailable: tc.Available,
		membership:             cfg.Membership,
		checkJianyingAlive:     chk,
		borderCache:            make(map[string]*VideoBorderScanResult),
		data: persistentEditingState{
			Projects:         make(map[string]*EditProject),
			ActiveByUser:     make(map[string]string),
			RenameTx:         make(map[string]*RenameTransaction),
			LibraryArchives:  make(map[string]*LibraryArchiveEntry),
			RecycledDrafts:   make(map[string]*RecycledDraftRecord),
			RoughCutSessions: make(map[string]*RoughCutSession),
		},
	}
	_ = svc.loadLocked()
	if mode == "local" {
		_, _ = svc.ensureDefaultProjectForUser("local-admin")
	}
	return svc, nil
}

func (s *Service) Sandbox() *SandboxResolver {
	return s.sandbox
}

func (s *Service) Toolchain() FFmpegToolchain {
	// Respect explicit test-time override when a previously available toolchain is cleared to Available=false.
	if s.initToolchainAvailable && !s.toolchain.Available && s.toolchain.FFmpegPath == "" {
		return s.toolchain
	}
	if ff, fp, ok := runtimehub.ResolveFFmpegPath(); ok && isRegularFile(ff) {
		return FFmpegToolchain{FFmpegPath: ff, FFprobePath: fp, Available: true}
	}
	return s.toolchain
}

func (s *Service) RuntimeInfo(userID string) (map[string]any, error) {
	root, err := s.sandbox.UserRoot(userID)
	if err != nil {
		return nil, err
	}
	dispRoot := root
	if s.sandbox.IsServerMode() {
		dispRoot = "workspaces/" + userID + " (多租户隔离沙箱)"
	}
	tc := s.Toolchain()
	return map[string]any{
		"mode":            s.mode,
		"sandboxEnforced": s.sandbox.IsServerMode(),
		"workspaceRoot":   dispRoot,
		"ffmpegAvailable": tc.Available,
		"supportedRatios": timeline.SupportedRatios,
	}, nil
}

func (s *Service) SeedDemoWorkspace(ctx context.Context, userID string) (map[string]any, error) {
	userRoot, err := s.sandbox.UserRoot(userID)
	if err != nil {
		return nil, err
	}
	seedInfo, err := SeedSandboxDemoAssets(ctx, s.Toolchain(), userRoot, s.sandbox.IsServerMode())
	if err != nil {
		return nil, err
	}
	// Ensure user has an active project and import seeded assets if empty
	proj, err := s.ensureDefaultProjectForUser(userID)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"seeded":        true,
		"mediaPath":     s.sandbox.DisplayPath(userID, filepath.Join(userRoot, "media")),
		"coversPath":    s.sandbox.DisplayPath(userID, filepath.Join(userRoot, "covers")),
		"scriptsPath":   s.sandbox.DisplayPath(userID, filepath.Join(userRoot, "scripts")),
		"draftsPath":    s.sandbox.DisplayPath(userID, filepath.Join(userRoot, "drafts")),
		"ffmpegReady":   seedInfo["ffmpegAvailable"],
		"activeProject": s.sanitizeProjectForClient(userID, proj),
	}, nil
}

func (s *Service) UploadSandboxFile(ctx context.Context, userID, subdir, fileName string, content []byte) (*ProbedMedia, string, error) {
	if len(content) == 0 {
		return nil, "", errors.New("上传文件内容为空")
	}
	if len(content) > 256*1024*1024 {
		return nil, "", errors.New("单文件上传大小超过 256MB 限制")
	}
	cleanSub := strings.TrimSpace(subdir)
	if cleanSub == "" {
		cleanSub = "media"
	}
	rawTrimmedName := strings.TrimSpace(fileName)
	if rawTrimmedName == "" || strings.Contains(rawTrimmedName, "..") || strings.ContainsAny(rawTrimmedName, `/\:*?"<>|`) {
		return nil, "", ErrSandboxBadPath
	}
	baseName := filepath.Base(rawTrimmedName)
	if baseName == "" || baseName == "." || baseName == ".." {
		return nil, "", ErrSandboxBadPath
	}
	destDir, err := s.sandbox.ResolvePath(userID, cleanSub, "media")
	if err != nil {
		return nil, "", err
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return nil, "", err
	}
	destPath := filepath.Join(destDir, baseName)
	if !isWithinRoot(destDir, destPath) {
		return nil, "", ErrSandboxForbidden
	}
	if s.sandbox.IsServerMode() {
		userRoot, uErr := s.sandbox.UserRoot(userID)
		if uErr != nil || !isStrictChildOfRoot(userRoot, destPath) {
			return nil, "", ErrSandboxForbidden
		}
	}
	if err := os.WriteFile(destPath, content, 0o644); err != nil {
		return nil, "", err
	}
	disp := s.sandbox.DisplayPath(userID, destPath)
	if classifyExt(destPath) != "" {
		if pm, pErr := ProbeMediaFile(ctx, s.Toolchain(), destPath); pErr == nil {
			pm.DisplayPath = disp
			if s.sandbox.IsServerMode() {
				pm.Path = disp
			}
			return pm, disp, nil
		}
	}
	return nil, disp, nil
}

// ============================================================================
// 1.的花花剪辑 (huahua-edit) · Multi-Project & 5-Track Frame-Accurate Engine
// ============================================================================

type CreateProjectRequest struct {
	Name            string                        `json:"name"`
	Ratio           string                        `json:"ratio"`                  // 9:16 | 16:9 | 4:5 | 1:1 | 3:4 | 4:3 | 21:9 | custom
	AspectRatio     string                        `json:"aspectRatio,omitempty"`  // M27 alias for ratio
	CanvasWidth     int                           `json:"canvasWidth,omitempty"`  // M27 custom pixel width (240..7680 even)
	CanvasHeight    int                           `json:"canvasHeight,omitempty"` // M27 custom pixel height (240..7680 even)
	StyleConfig     *timeline.SubtitleStyleConfig `json:"styleConfig,omitempty"`  // M27 dual-line subtitle style config
	Language        string                        `json:"language"`               // zh | en | both
	FPS             string                        `json:"fps"`                    // 24 | 25 | 30 | 23.976 | 29.97 | 60
	Quality2K       bool                          `json:"quality2k"`
	ProtectDialogue bool                          `json:"protectDialogue"`
	SeedSampleShots bool                          `json:"seedSampleShots"`
}

func (s *Service) CreateProject(userID string, req CreateProjectRequest) (*EditProject, error) {
	if _, err := s.sandbox.UserRoot(userID); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len([]rune(name)) > 64 {
		return nil, errors.New("请填写 1 至 64 字的工程名称")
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
	lang := strings.ToLower(strings.TrimSpace(req.Language))
	if lang == "" {
		lang = "zh"
	}
	if lang != "zh" && lang != "en" && lang != "both" {
		return nil, errors.New("字幕语言仅支持 zh、en、both")
	}
	fpsNum, fpsDen, err := timeline.ParseFPSString(req.FPS)
	if err != nil {
		return nil, err
	}

	projID := "prj_" + newHexID(8)
	tl, err := timeline.NewTimelineWithRationalFPS(projID, name, ratio, fpsNum, fpsDen)
	if err != nil {
		return nil, err
	}
	if req.CanvasWidth > 0 && req.CanvasHeight > 0 {
		if cErr := tl.SetCanvas(ratio, req.CanvasWidth, req.CanvasHeight); cErr != nil {
			return nil, cErr
		}
	}
	if req.StyleConfig != nil {
		if sErr := tl.SetSubtitleStyle(*req.StyleConfig); sErr != nil {
			return nil, sErr
		}
	}
	tl.Language = lang
	tl.Quality2K = req.Quality2K
	tl.ProtectDialogue = req.ProtectDialogue

	if req.SeedSampleShots {
		_ = tl.AppendLinkedShotBilingual("s01", "01 破门拔剑", tl.FramesToTime(0), tl.FramesToTime(90), "是谁在门外装神弄鬼？", "Who's lurking outside the gate?", true)
		_ = tl.AppendLinkedShotBilingual("s02", "02 寒芒对峙", tl.FramesToTime(0), tl.FramesToTime(120), "战力飙升3.14倍，交出寒冰之冠！", "Power rose 3.14 times, hand over the crown!", true)
		_ = tl.AppendLinkedShotBilingual("s03", "02-备选同机位", tl.FramesToTime(0), tl.FramesToTime(115), "战力飙升3.14倍，交出寒冰之冠！", "Power rose 3.14 times, hand over the crown!", true)
		_ = tl.AppendLinkedShotBilingual("s04", "03 剑气横扫", tl.FramesToTime(0), tl.FramesToTime(75), "凭你也配拦我！", "You're no match for me!", true)
	}

	now := time.Now()
	proj := &EditProject{
		ID:              projID,
		OwnerUserID:     userID,
		CreatedAt:       now,
		UpdatedAt:       now,
		LastActionLabel: "新建帧精确剪辑工程",
		Assets:          make(map[string]ProbedMedia),
		Timeline:        tl,
	}

	s.mu.Lock()
	s.data.Projects[projID] = proj
	s.data.ActiveByUser[userID] = projID
	_ = s.saveLocked()
	out := s.sanitizeProjectForClient(userID, proj)
	s.mu.Unlock()
	return out, nil
}

func (s *Service) ListProjects(userID string) ([]*EditProject, string, error) {
	if _, err := s.sandbox.UserRoot(userID); err != nil {
		return nil, "", err
	}
	_, _ = s.ensureDefaultProjectForUser(userID)

	s.mu.Lock()
	defer s.mu.Unlock()
	var list []*EditProject
	for _, p := range s.data.Projects {
		if p.OwnerUserID == userID {
			list = append(list, s.sanitizeProjectForClient(userID, p))
		}
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].UpdatedAt.After(list[j].UpdatedAt)
	})
	return list, s.data.ActiveByUser[userID], nil
}

func (s *Service) GetProject(userID, projectID string) (*EditProject, error) {
	if _, err := s.sandbox.UserRoot(userID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(projectID) == "" {
		return s.ensureDefaultProjectForUser(userID)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	proj, ok := s.data.Projects[strings.TrimSpace(projectID)]
	if !ok {
		return nil, ErrProjectNotFound
	}
	if proj.OwnerUserID != userID {
		return nil, ErrProjectForbidden
	}
	s.data.ActiveByUser[userID] = proj.ID
	_ = s.saveLocked()
	return s.sanitizeProjectForClient(userID, proj), nil
}

func (s *Service) DeleteProject(userID, projectID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	proj, ok := s.data.Projects[strings.TrimSpace(projectID)]
	if !ok {
		return ErrProjectNotFound
	}
	if proj.OwnerUserID != userID {
		return ErrProjectForbidden
	}
	delete(s.data.Projects, proj.ID)
	if s.data.ActiveByUser[userID] == proj.ID {
		delete(s.data.ActiveByUser, userID)
		for _, other := range s.data.Projects {
			if other.OwnerUserID == userID {
				s.data.ActiveByUser[userID] = other.ID
				break
			}
		}
	}
	return s.saveLocked()
}

func (s *Service) ImportProjectMedia(ctx context.Context, userID, projectID string, rawPaths []string, appendToTimeline bool) (*EditProject, []ProbedMedia, error) {
	if len(rawPaths) == 0 || len(rawPaths) > 100 {
		return nil, nil, errors.New("请提供 1 至 100 个媒体文件路径")
	}

	resolvedPaths := make([]string, 0, len(rawPaths))
	for _, rp := range rawPaths {
		if strings.TrimSpace(rp) == "" {
			return nil, nil, ErrSandboxBadPath
		}
		abs, err := s.sandbox.ResolveStrictChildPath(userID, rp, "")
		if err != nil {
			return nil, nil, err
		}
		resolvedPaths = append(resolvedPaths, abs)
	}

	tc := s.Toolchain()
	probedList := make([]ProbedMedia, 0, len(resolvedPaths))
	for _, abs := range resolvedPaths {
		pm, err := ProbeMediaFile(ctx, tc, abs)
		if err != nil {
			return nil, nil, err
		}
		pm.DisplayPath = s.sandbox.DisplayPath(userID, abs)
		probedList = append(probedList, *pm)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	proj, err := s.requireOwnedProjectLocked(userID, projectID)
	if err != nil {
		return nil, nil, err
	}
	if proj.Assets == nil {
		proj.Assets = make(map[string]ProbedMedia)
	}

	for _, pm := range probedList {
		proj.Assets[pm.ID] = pm
		if appendToTimeline && pm.Kind == "video" {
			var dur timeline.RationalTime
			if pm.FPSNum > 0 && pm.FPSDen > 0 {
				frames := int64((float64(pm.DurationUs)/1_000_000.0)*(float64(pm.FPSNum)/float64(pm.FPSDen)) + 0.5)
				if frames < 1 {
					frames = 1
				}
				dur, _ = timeline.NewFrameTime(frames, pm.FPSNum, pm.FPSDen)
			} else {
				dur = timeline.RationalTime{Value: pm.DurationUs, Rate: 1_000_000}
			}
			shotKey := fmt.Sprintf("%s_%d", pm.ID, proj.Timeline.Revision+1)
			_ = proj.Timeline.AppendLinkedShotBilingual(shotKey, pm.Name, timeline.RationalTime{Value: 0, Rate: dur.Rate}, dur, "", "", pm.HasAudio)
			// Bind clip AssetID back to pm.ID so Jianying draft maps exact probed media path
			for i := range proj.Timeline.Clips {
				if proj.Timeline.Clips[i].AssetID == shotKey {
					proj.Timeline.Clips[i].AssetID = pm.ID
				}
			}
		}
	}
	proj.UpdatedAt = time.Now()
	proj.LastActionLabel = fmt.Sprintf("导入 %d 个媒体素材", len(probedList))
	_ = s.saveLocked()

	clientProbed := make([]ProbedMedia, len(probedList))
	copy(clientProbed, probedList)
	if s.sandbox.IsServerMode() {
		for i := range clientProbed {
			clientProbed[i].Path = clientProbed[i].DisplayPath
		}
	}
	return s.sanitizeProjectForClient(userID, proj), clientProbed, nil
}

type TimelineOpRequest struct {
	ProjectID               string                        `json:"projectId"`
	Op                      string                        `json:"op"` // append_shot | split | trim | reorder | delete | link_toggle | upsert_caption | upsert_audio | undo | redo | set_settings
	ClipID                  string                        `json:"clipId,omitempty"`
	AssetID                 string                        `json:"assetId,omitempty"`
	Name                    string                        `json:"name,omitempty"`
	Track                   string                        `json:"track,omitempty"`
	StartFrames             int64                         `json:"startFrames,omitempty"`
	SourceInFrames          int64                         `json:"sourceInFrames,omitempty"`
	DurationFrames          int64                         `json:"durationFrames,omitempty"`
	HeadTrimFrames          int64                         `json:"headTrimFrames,omitempty"`
	SplitOffsetFrame        int64                         `json:"splitOffsetFrames,omitempty"`
	TargetIndex             int                           `json:"targetIndex,omitempty"`
	Linked                  bool                          `json:"linked"`
	Force                   bool                          `json:"force"`
	TextZh                  string                        `json:"textZh,omitempty"`
	TextEn                  string                        `json:"textEn,omitempty"`
	LinkGroupID             string                        `json:"linkGroupId,omitempty"`
	GainDB                  float64                       `json:"gainDb,omitempty"`
	Ratio                   string                        `json:"ratio,omitempty"`
	Language                string                        `json:"language,omitempty"`
	Quality2K               bool                          `json:"quality2k"`
	ProtectDialogue         *bool                         `json:"protectDialogue,omitempty"`
	StripPunctuation        *bool                         `json:"stripPunctuation,omitempty"`
	CaptionSize             string                        `json:"captionSize,omitempty"`
	FramingZoom             int                           `json:"framingZoom,omitempty"`
	VoiceGainDB             *float64                      `json:"voiceGainDb,omitempty"`
	ShotSize                string                        `json:"shotSize,omitempty"`
	OverlapPolicy           string                        `json:"overlapPolicy,omitempty"` // reject | ripple | overwrite
	Speed                   float64                       `json:"speed,omitempty"`
	Transition              string                        `json:"transition,omitempty"`
	TransitionDurationMs    int64                         `json:"transitionDurationMs,omitempty"`
	SeparateBilingualTracks *bool                         `json:"separateBilingualTracks,omitempty"`
	AspectRatio             string                        `json:"aspectRatio,omitempty"`
	CanvasWidth             int                           `json:"canvasWidth,omitempty"`
	CanvasHeight            int                           `json:"canvasHeight,omitempty"`
	StyleConfig             *timeline.SubtitleStyleConfig `json:"styleConfig,omitempty"`
	SubtitleStyle           *timeline.SubtitleStyleConfig `json:"subtitleStyle,omitempty"`
}

func (s *Service) ApplyProjectOperation(userID string, req TimelineOpRequest) (*EditProject, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	proj, err := s.requireOwnedProjectLocked(userID, req.ProjectID)
	if err != nil {
		return nil, err
	}
	tl := proj.Timeline
	op := strings.ToLower(strings.TrimSpace(req.Op))
	label := op

	switch op {
	case "append_shot":
		shotID := strings.TrimSpace(req.AssetID)
		if shotID == "" {
			shotID = fmt.Sprintf("shot_%d", tl.Revision+1)
		}
		dur := req.DurationFrames
		if dur <= 0 {
			dur = 90
		}
		nm := strings.TrimSpace(req.Name)
		if nm == "" {
			nm = "新增分镜 " + shotID
		}
		uniqueShot := fmt.Sprintf("%s_%d", shotID, tl.Revision+1)
		if err := tl.AppendLinkedShotBilingual(uniqueShot, nm, tl.FramesToTime(req.SourceInFrames), tl.FramesToTime(dur), req.TextZh, req.TextEn, true); err != nil {
			return nil, err
		}
		if req.AssetID != "" {
			for i := range tl.Clips {
				if tl.Clips[i].AssetID == uniqueShot {
					tl.Clips[i].AssetID = req.AssetID
				}
			}
		}
		label = "追加音画字编组分镜"

	case "split":
		if _, err := tl.SplitClip(req.ClipID, req.SplitOffsetFrame); err != nil {
			return nil, err
		}
		label = "帧精确同步拆分片段"

	case "trim":
		protect := tl.ProtectDialogue
		if req.ProtectDialogue != nil {
			protect = *req.ProtectDialogue
		}
		if err := tl.RippleTrimClipWithOptions(req.ClipID, req.HeadTrimFrames, req.DurationFrames, protect, req.Force); err != nil {
			return nil, err
		}
		label = "波纹裁剪与关联组同步"

	case "reorder":
		if err := tl.ReorderVideoClip(req.ClipID, req.TargetIndex); err != nil {
			return nil, err
		}
		label = "移动重排镜头顺序"

	case "delete":
		protect := tl.ProtectDialogue
		if req.ProtectDialogue != nil {
			protect = *req.ProtectDialogue
		}
		if err := tl.RemoveClipWithOptions(req.ClipID, protect, req.Force); err != nil {
			return nil, err
		}
		label = "波纹删除片段"

	case "link_toggle":
		if err := tl.SetClipLink(req.ClipID, req.Linked); err != nil {
			return nil, err
		}
		if req.Linked {
			label = "重新绑定音画字幕关联组"
		} else {
			label = "显式解绑音画字幕关联组"
		}

	case "upsert_caption":
		if _, err := tl.UpsertCaption(req.ClipID, req.StartFrames, req.DurationFrames, req.TextZh, req.TextEn, req.LinkGroupID); err != nil {
			return nil, err
		}
		label = "更新双语字幕轨"

	case "upsert_audio":
		trk := timeline.TrackKind(strings.ToLower(strings.TrimSpace(req.Track)))
		if trk == "" {
			trk = timeline.TrackBGM
		}
		nm := strings.TrimSpace(req.Name)
		if nm == "" {
			nm = string(trk) + " 音频片段"
		}
		astID := strings.TrimSpace(req.AssetID)
		if astID == "" {
			astID = "aud_" + newHexID(4)
		}
		if _, err := tl.UpsertAudioClip(req.ClipID, astID, nm, trk, req.StartFrames, req.SourceInFrames, req.DurationFrames, req.GainDB); err != nil {
			return nil, err
		}
		label = "铺设配乐/音效轨"

	case "label_shot":
		found := false
		for i := range tl.Clips {
			if tl.Clips[i].ID == req.ClipID {
				tl.Clips[i].ShotSize = strings.TrimSpace(req.ShotSize)
				found = true
				break
			}
		}
		if !found {
			return nil, errors.New("未找到目标镜头")
		}
		tl.Revision++
		label = "标注镜头景别"

	case "move":
		pol := timeline.OverlapPolicy(strings.ToLower(strings.TrimSpace(req.OverlapPolicy)))
		if err := tl.MoveClipFrames(req.ClipID, req.StartFrames, pol); err != nil {
			return nil, err
		}
		label = "移动片段并执行同轨重叠保护"

	case "close_gaps":
		closed := tl.CloseVideoGaps()
		label = fmt.Sprintf("自动闭合 %d 处视频黑缝", closed)

	case "set_speed":
		if strings.TrimSpace(req.ClipID) != "" {
			if err := tl.SetClipSpeed(req.ClipID, req.Speed); err != nil {
				return nil, err
			}
		} else {
			if err := tl.SetGlobalSpeed(req.Speed); err != nil {
				return nil, err
			}
		}
		label = fmt.Sprintf("调整时间线倍速 (%.2fx)", req.Speed)

	case "set_transition":
		if err := tl.SetClipTransition(req.ClipID, req.Transition, req.TransitionDurationMs); err != nil {
			return nil, err
		}
		label = "添加转场特效"

	case "set_settings":
		err := tl.UpdateSettings(func(t *timeline.CanonicalTimeline) error {
			reqRatio := strings.TrimSpace(req.AspectRatio)
			if reqRatio == "" {
				reqRatio = strings.TrimSpace(req.Ratio)
			}
			if reqRatio != "" {
				if vErr := timeline.ValidateRatio(reqRatio); vErr != nil {
					return vErr
				}
				t.Ratio = reqRatio
			}
			if req.CanvasWidth > 0 && req.CanvasHeight > 0 {
				w, h, normR := timeline.ResolveCustomCanvasDimensions(t.Ratio, req.CanvasWidth, req.CanvasHeight)
				t.Ratio = normR
				t.CanvasWidth = w
				t.CanvasHeight = h
			}
			styleCfg := req.StyleConfig
			if styleCfg == nil {
				styleCfg = req.SubtitleStyle
			}
			if styleCfg != nil {
				norm := timeline.NormalizeSubtitleStyleConfig(styleCfg, t.Ratio, t.CanvasWidth, t.CanvasHeight)
				t.SubtitleStyle = &norm
				if norm.AspectRatio != "" {
					t.Ratio = norm.AspectRatio
				}
				if norm.CanvasWidth > 0 && norm.CanvasHeight > 0 {
					t.CanvasWidth = norm.CanvasWidth
					t.CanvasHeight = norm.CanvasHeight
				}
			}
			t.Quality2K = req.Quality2K
			if req.Language != "" {
				l := strings.ToLower(strings.TrimSpace(req.Language))
				if l != "zh" && l != "en" && l != "both" {
					return errors.New("语言仅支持 zh / en / both")
				}
				t.Language = l
			}
			if req.ProtectDialogue != nil {
				t.ProtectDialogue = *req.ProtectDialogue
			}
			if req.StripPunctuation != nil {
				t.StripPunctuation = *req.StripPunctuation
			}
			if req.SeparateBilingualTracks != nil {
				t.SeparateBilingualTracks = *req.SeparateBilingualTracks
			}
			if req.CaptionSize != "" {
				t.CaptionSize = req.CaptionSize
			}
			if req.FramingZoom >= 100 && req.FramingZoom <= 180 {
				t.FramingZoom = req.FramingZoom
			}
			if req.VoiceGainDB != nil {
				t.VoiceGainDB = *req.VoiceGainDB
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		label = "更新工程画幅与字幕出片设置"

	case "undo":
		if !tl.Undo() {
			return nil, errors.New("当前没有可撤销的历史步骤")
		}
		label = "撤销上一步 (Undo)"

	case "redo":
		if !tl.Redo() {
			return nil, errors.New("当前没有可重做的步骤")
		}
		label = "重做下一步 (Redo)"

	default:
		return nil, fmt.Errorf("不支持的时间线操作类型: %s", req.Op)
	}

	proj.UpdatedAt = time.Now()
	proj.LastActionLabel = label
	_ = s.saveLocked()
	return s.sanitizeProjectForClient(userID, proj), nil
}

type ExportDraftRequest struct {
	ProjectID         string                        `json:"projectId"`
	DraftName         string                        `json:"draftName"`
	OutputParentDir   string                        `json:"outputParentDir"`
	AllowOverwrite    bool                          `json:"allowOverwrite"`
	AllowWhileRunning bool                          `json:"allowWhileRunning"`
	AspectRatio       string                        `json:"aspectRatio,omitempty"`
	CanvasWidth       int                           `json:"canvasWidth,omitempty"`
	CanvasHeight      int                           `json:"canvasHeight,omitempty"`
	StyleConfig       *timeline.SubtitleStyleConfig `json:"styleConfig,omitempty"`
	SubtitleStyle     *timeline.SubtitleStyleConfig `json:"subtitleStyle,omitempty"`
}

func (s *Service) ExportProjectJianyingDraft(userID string, req ExportDraftRequest) (*timeline.JianyingExportResult, error) {
	parentDir, err := s.sandbox.ResolvePath(userID, req.OutputParentDir, "drafts")
	if err != nil {
		return nil, err
	}
	if strings.Contains(req.DraftName, "..") || strings.ContainsAny(req.DraftName, `/\:`) {
		return nil, ErrSandboxBadPath
	}

	s.mu.Lock()
	proj, err := s.requireOwnedProjectLocked(userID, req.ProjectID)
	if err != nil {
		s.mu.Unlock()
		return nil, err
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

	draftName := sanitizeFileName(req.DraftName)
	if draftName == "" {
		draftName = sanitizeFileName(tlClone.Name)
	}
	if draftName == "" {
		draftName = "花花剪辑导出草稿"
	}
	targetDir := filepath.Join(parentDir, draftName)
	sbRoot := ""
	dispTarget := ""
	if s.sandbox.IsServerMode() {
		userRoot, uErr := s.sandbox.UserRoot(userID)
		if uErr != nil || !isStrictChildOfRoot(userRoot, targetDir) {
			return nil, ErrSandboxForbidden
		}
		sbRoot = userRoot
		dispTarget = s.sandbox.DisplayPath(userID, targetDir)
	}

	styleCfg := req.StyleConfig
	if styleCfg == nil {
		styleCfg = req.SubtitleStyle
	}
	aspectRatio := strings.TrimSpace(req.AspectRatio)
	canvasW := req.CanvasWidth
	canvasH := req.CanvasHeight
	if styleCfg != nil {
		if aspectRatio == "" {
			aspectRatio = strings.TrimSpace(styleCfg.AspectRatio)
		}
		if canvasW <= 0 && styleCfg.CanvasWidth > 0 {
			canvasW = styleCfg.CanvasWidth
		}
		if canvasH <= 0 && styleCfg.CanvasHeight > 0 {
			canvasH = styleCfg.CanvasHeight
		}
	}

	res, err := timeline.ExportJianyingDraftAtomic(tlClone, assetMap, timeline.JianyingExportOptions{
		DraftName:          draftName,
		TargetDir:          targetDir,
		DisplayDraftDir:    dispTarget,
		SandboxRoot:        sbRoot,
		AllowOverwrite:     req.AllowOverwrite,
		AllowWhileRunning:  req.AllowWhileRunning,
		CheckJianyingAlive: s.checkJianyingAlive,
		AspectRatio:        aspectRatio,
		CanvasWidth:        canvasW,
		CanvasHeight:       canvasH,
		SubtitleStyle:      styleCfg,
	})
	if err != nil {
		return nil, err
	}

	if s.sandbox.IsServerMode() {
		res.DraftDir = s.sandbox.DisplayPath(userID, res.DraftDir)
		res.ContentFile = s.sandbox.DisplayPath(userID, res.ContentFile)
		res.MetaFile = s.sandbox.DisplayPath(userID, res.MetaFile)
	}
	return res, nil
}

// ============================================================================
// 2. Codex 实时剪辑工作台 (codex-edit) + M1 Membership Billing Loop
// ============================================================================

type CodexExecuteRequest struct {
	ProjectID      string `json:"projectId"`
	Instruction    string `json:"instruction"`
	Preset         string `json:"preset"` // rough_cut_preset | tighten_pauses | auto_bgm_sfx | auto_shot_size | clean_captions | simulate_fail
	UseBYOK        bool   `json:"useByok"`
	IdempotencyKey string `json:"idempotencyKey"`
	DriverMode     string `json:"driverMode,omitempty"` // auto | cli | llm_api | builtin_nle
	CLIPath        string `json:"cliPath,omitempty"`
	BaseURL        string `json:"baseUrl,omitempty"`
	APIKey         string `json:"apiKey,omitempty"`
	Model          string `json:"model,omitempty"`
	Provider       string `json:"provider,omitempty"`
	DryRun         bool   `json:"dryRun,omitempty"`
	Force          bool   `json:"force,omitempty"`
	ZhSubtitle     string `json:"zhSubtitle,omitempty"`
	EnSubtitle     string `json:"enSubtitle,omitempty"`
	ExportDraftDir string `json:"exportDraftDir,omitempty"`
}

func (s *Service) ExecuteCodexInstruction(userID string, req CodexExecuteRequest) (*EditProject, *CodexRunRecord, error) {
	return s.executeCodex(context.Background(), userID, req)
}

// executeCodex 的 ctx 被取消时按失败处理：不改时间线，积分退回。
func (s *Service) executeCodex(ctx context.Context, userID string, req CodexExecuteRequest) (*EditProject, *CodexRunRecord, error) {
	if _, err := s.sandbox.UserRoot(userID); err != nil {
		return nil, nil, err
	}
	absExportDir, err := s.sandbox.ValidateOptionalPath(userID, req.ExportDraftDir, false)
	if err != nil {
		return nil, nil, err
	}

	s.mu.Lock()
	proj, err := s.requireOwnedProjectLocked(userID, req.ProjectID)
	if err != nil {
		s.mu.Unlock()
		return nil, nil, err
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
	projID := proj.ID
	s.mu.Unlock()

	instr := strings.TrimSpace(req.Instruction)
	preset := strings.ToLower(strings.TrimSpace(req.Preset))
	if instr == "" && preset == "" {
		return nil, nil, errors.New("请输入自然语言剪辑指令或选择一项初剪预设")
	}

	// Step 1: Pre-authorize M1 Membership Credits ("codex_mcp_edit")
	var res *membership.BillingReservation
	if s.membership != nil {
		var done func()
		res, done, err = s.reserveOnce(userID, "codex_mcp_edit", req.IdempotencyKey, "codex_", req.UseBYOK)
		if err != nil {
			return nil, nil, err
		}
		defer done()
		// 兜底：中途崩溃也退回。已经结算或退回过的不受影响。
		defer func() { _, _, _ = s.membership.RefundReservation(res.ID, "智能剪辑没有完成，原路退回") }()
	}

	// Step 2: Execute Tri-Mode Codex Engine (cli -> llm_api -> builtin_nle) OUTSIDE the service lock
	// so network/CLI timeouts never stall concurrent requests!
	sessionRes, execErr := RunCodexSession(ctx, CodexSessionRequest{
		ProjectID:   projID,
		Timeline:    tlClone,
		Assets:      assetMap,
		Instruction: instr,
		Preset:      preset,
		Bridge: CodexBridgeConfig{
			DriverMode: req.DriverMode,
			CLIPath:    req.CLIPath,
			BaseURL:    req.BaseURL,
			APIKey:     req.APIKey,
			Model:      req.Model,
			Provider:   req.Provider,
		},
		DryRun:         req.DryRun,
		Force:          req.Force,
		ZhSubtitle:     req.ZhSubtitle,
		EnSubtitle:     req.EnSubtitle,
		ExportDraftDir: absExportDir,
	})

	s.mu.Lock()
	defer s.mu.Unlock()
	if execErr == nil && ctx.Err() != nil {
		execErr = errors.New("任务已中止")
	}
	proj, err = s.requireOwnedProjectLocked(userID, projID)
	if err != nil {
		if res != nil && s.membership != nil {
			_, _, _ = s.membership.RefundReservation(res.ID, err.Error())
		}
		return nil, nil, err
	}

	if execErr != nil {
		// Step 3a: Failure -> 100% immediate refund back to original subscription/topup buckets!
		var refunded int64
		if res != nil && s.membership != nil {
			refRes, _, _ := s.membership.RefundReservation(res.ID, execErr.Error())
			if refRes != nil {
				refunded = refRes.RefundedMicros
			}
		}
		rec := CodexRunRecord{
			ID:             "cdx_" + newHexID(6),
			Instruction:    defaultText(instr, preset),
			Preset:         preset,
			Status:         "refunded",
			Summary:        "执行中断并已100%退回预扣积分：" + execErr.Error(),
			ReplyText:      "执行中断：" + execErr.Error(),
			RefundedMicros: refunded,
			CreatedAt:      time.Now(),
		}
		if res != nil {
			rec.ReservationID = res.ID
		}
		proj.CodexLogs = append([]CodexRunRecord{rec}, proj.CodexLogs...)
		if len(proj.CodexLogs) > 30 {
			proj.CodexLogs = proj.CodexLogs[:30]
		}
		_ = s.saveLocked()
		return nil, &rec, execErr
	}

	// Step 3b: Success -> Settle actual usage (e.g. 100% of reserved, or 0 in BYOK)
	var charged, refunded int64
	status := "settled"
	if res != nil && s.membership != nil {
		actual := res.ReservedMicros
		setRes, _, setErr := s.membership.SettleReservation(res.ID, actual)
		if setErr != nil {
			_, _, _ = s.membership.RefundReservation(res.ID, setErr.Error())
			return nil, nil, setErr
		}
		if setRes != nil {
			charged = setRes.SettledMicros
			refunded = setRes.RefundedMicros
			if res.ReservedMicros == 0 {
				status = "byok_free"
			}
		}
	}
	if !req.DryRun && sessionRes.Timeline != nil {
		proj.Timeline = sessionRes.Timeline
	}

	rec := CodexRunRecord{
		ID:             "cdx_" + newHexID(6),
		Instruction:    defaultText(instr, preset),
		Preset:         preset,
		Status:         status,
		Summary:        sessionRes.ReplyText,
		ActiveDriver:   sessionRes.ActiveDriver,
		FallbackReason: sessionRes.FallbackReason,
		ReplyText:      sessionRes.ReplyText,
		PlannedActions: sessionRes.PlannedActions,
		AppliedDiff:    sessionRes.AppliedDiff,
		CanUndo:        sessionRes.CanUndo,
		CanRedo:        sessionRes.CanRedo,
		LatencyMs:      sessionRes.LatencyMs,
		ExtraPayload:   sessionRes.ExtraPayload,
		ChargedMicros:  charged,
		RefundedMicros: refunded,
		CreatedAt:      time.Now(),
	}
	if res != nil {
		rec.ReservationID = res.ID
	}
	proj.CodexLogs = append([]CodexRunRecord{rec}, proj.CodexLogs...)
	if len(proj.CodexLogs) > 30 {
		proj.CodexLogs = proj.CodexLogs[:30]
	}
	proj.UpdatedAt = time.Now()
	proj.LastActionLabel = "Codex智能剪辑：" + truncatePreview(sessionRes.ReplyText, 48)
	_ = s.saveLocked()
	return s.sanitizeProjectForClient(userID, proj), &rec, nil
}

type ResolveDuplicateRequest struct {
	ProjectID       string `json:"projectId"`
	FirstClipID     string `json:"firstClipId"`
	AlternateClipID string `json:"alternateClipId"`
	KeepClipID      string `json:"keepClipId"`
	Evidence        string `json:"evidence"`
}

func (s *Service) CodexResolveDuplicate(userID string, req ResolveDuplicateRequest) (*EditProject, *timeline.DuplicateDecisionRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	proj, err := s.requireOwnedProjectLocked(userID, req.ProjectID)
	if err != nil {
		return nil, nil, err
	}
	rec, err := proj.Timeline.ResolveAdjacentDuplicate(req.FirstClipID, req.AlternateClipID, req.KeepClipID, req.Evidence)
	if err != nil {
		return nil, nil, err
	}
	proj.UpdatedAt = time.Now()
	proj.LastActionLabel = "重复候选比对优选：" + rec.KeptName
	_ = s.saveLocked()
	return s.sanitizeProjectForClient(userID, proj), rec, nil
}

type ShotReviewActionRequest struct {
	ProjectID   string `json:"projectId"`
	Action      string `json:"action"` // add | resolve | remove
	ReviewID    string `json:"reviewId,omitempty"`
	AtFrames    int64  `json:"atFrames"`
	Kind        string `json:"kind"`     // continuity | duplicate | visual | cut
	Decision    string `json:"decision"` // resolved | cut | keep
	Evidence    string `json:"evidence"`
	Description string `json:"description"`
}

func (s *Service) CodexManageShotReview(userID string, req ShotReviewActionRequest) (*EditProject, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	proj, err := s.requireOwnedProjectLocked(userID, req.ProjectID)
	if err != nil {
		return nil, err
	}
	tl := proj.Timeline

	switch strings.ToLower(strings.TrimSpace(req.Action)) {
	case "add":
		desc := strings.TrimSpace(req.Description)
		if desc == "" {
			return nil, errors.New("请填写镜头换段复核说明")
		}
		kind := strings.TrimSpace(req.Kind)
		if kind == "" {
			kind = "continuity"
		}
		if req.AtFrames < 0 {
			req.AtFrames = 0
		}
		tl.ShotReviews = append(tl.ShotReviews, timeline.ShotReviewMark{
			ID:   "rev_" + newHexID(5),
			At:   tl.FramesToTime(req.AtFrames),
			Kind: kind,
			Text: desc,
		})
		tl.Revision++
		proj.LastActionLabel = "新增镜头换段复核标记"

	case "resolve":
		found := false
		ev := strings.TrimSpace(req.Evidence)
		if ev == "" {
			return nil, errors.New("请填写复核确认依据")
		}
		dec := strings.TrimSpace(req.Decision)
		if dec == "" {
			dec = "resolved"
		}
		for i := range tl.ShotReviews {
			if tl.ShotReviews[i].ID == req.ReviewID {
				tl.ShotReviews[i].Decision = dec
				tl.ShotReviews[i].Evidence = ev
				found = true
				break
			}
		}
		if !found {
			return nil, errors.New("未找到指定的复核标记")
		}
		tl.Revision++
		proj.LastActionLabel = "完成镜头复核确认"

	case "remove":
		kept := make([]timeline.ShotReviewMark, 0, len(tl.ShotReviews))
		for _, r := range tl.ShotReviews {
			if r.ID != req.ReviewID {
				kept = append(kept, r)
			}
		}
		tl.ShotReviews = kept
		tl.Revision++
		proj.LastActionLabel = "移除已完成复核标记"

	default:
		return nil, errors.New("不支持的复核操作")
	}

	proj.UpdatedAt = time.Now()
	_ = s.saveLocked()
	return s.sanitizeProjectForClient(userID, proj), nil
}

// ============================================================================
// Internal Persistence & Ownership Helpers
// ============================================================================

func (s *Service) ensureDefaultProjectForUser(userID string) (*EditProject, error) {
	if _, err := s.sandbox.UserRoot(userID); err != nil {
		return nil, err
	}
	s.mu.Lock()
	if actID := s.data.ActiveByUser[userID]; actID != "" {
		if p, ok := s.data.Projects[actID]; ok && p.OwnerUserID == userID {
			out := s.sanitizeProjectForClient(userID, p)
			s.mu.Unlock()
			return out, nil
		}
	}
	for _, p := range s.data.Projects {
		if p.OwnerUserID == userID {
			s.data.ActiveByUser[userID] = p.ID
			_ = s.saveLocked()
			out := s.sanitizeProjectForClient(userID, p)
			s.mu.Unlock()
			return out, nil
		}
	}
	s.mu.Unlock()

	return s.CreateProject(userID, CreateProjectRequest{
		Name:            "第01集·风雪破庙帧精确初剪",
		Ratio:           "9:16",
		Language:        "both",
		FPS:             "30",
		ProtectDialogue: true,
		SeedSampleShots: true,
	})
}

func (s *Service) requireOwnedProjectLocked(userID, projectID string) (*EditProject, error) {
	pid := strings.TrimSpace(projectID)
	if pid == "" {
		pid = s.data.ActiveByUser[userID]
	}
	if pid == "" {
		return nil, ErrProjectNotFound
	}
	proj, ok := s.data.Projects[pid]
	if !ok {
		return nil, ErrProjectNotFound
	}
	if proj.OwnerUserID != userID {
		return nil, ErrProjectForbidden
	}
	return proj, nil
}

func (s *Service) sanitizeProjectForClient(userID string, proj *EditProject) *EditProject {
	cp := &EditProject{
		ID:              proj.ID,
		OwnerUserID:     proj.OwnerUserID,
		CreatedAt:       proj.CreatedAt,
		UpdatedAt:       proj.UpdatedAt,
		LastActionLabel: proj.LastActionLabel,
		Assets:          make(map[string]ProbedMedia, len(proj.Assets)),
		Timeline:        proj.Timeline.Clone(),
		CodexLogs:       append([]CodexRunRecord(nil), proj.CodexLogs...),
	}
	for k, v := range proj.Assets {
		vCopy := v
		vCopy.DisplayPath = s.sandbox.DisplayPath(userID, v.Path)
		if s.sandbox.IsServerMode() {
			vCopy.Path = vCopy.DisplayPath
		}
		cp.Assets[k] = vCopy
	}
	return cp
}

func (s *Service) loadLocked() error {
	raw, err := os.ReadFile(s.stateFile)
	if err != nil {
		return err
	}
	var loaded persistentEditingState
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return err
	}
	if loaded.Projects != nil {
		s.data.Projects = loaded.Projects
	}
	if loaded.ActiveByUser != nil {
		s.data.ActiveByUser = loaded.ActiveByUser
	}
	if loaded.RenameTx != nil {
		s.data.RenameTx = loaded.RenameTx
	}
	if loaded.LibraryArchives != nil {
		s.data.LibraryArchives = loaded.LibraryArchives
	}
	if loaded.RecycledDrafts != nil {
		s.data.RecycledDrafts = loaded.RecycledDrafts
	}
	if loaded.RoughCutSessions != nil {
		s.data.RoughCutSessions = loaded.RoughCutSessions
	}
	return nil
}

func (s *Service) saveLocked() error {
	raw, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.stateFile + "." + newHexID(6) + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.stateFile)
}

func newHexID(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func sanitizeFileName(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	replacer := strings.NewReplacer(`<`, "_", `>`, "_", `:`, "_", `"`, "_", `/`, "_", `\`, "_", `|`, "_", `?`, "_", `*`, "_")
	s = strings.Trim(replacer.Replace(s), " .")
	if len([]rune(s)) > 80 {
		s = string([]rune(s)[:80])
	}
	return s
}

func defaultText(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return strings.TrimSpace(v)
}

func (s *Service) ProbeUserMedia(ctx context.Context, userID, rawPath string) (*ProbedMedia, error) {
	abs, err := s.sandbox.ResolveStrictChildPath(userID, rawPath, "")
	if err != nil {
		return nil, err
	}
	return ProbeMediaFile(ctx, s.Toolchain(), abs)
}
