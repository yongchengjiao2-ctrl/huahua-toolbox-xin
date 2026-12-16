package creation

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/editing"
	"huahua-toolbox/core-engine/internal/membership"
)

var (
	ErrCreationBadInput  = errors.New("AI创作参数不合法")
	ErrCreationForbidden = errors.New("权限不足：无权访问其他成员的创作资产或越界沙箱路径")
	ErrCreationNotFound  = errors.New("指定的创作记录或音频文件不存在")
)

const (
	BillingModeFreeOfflineFallback = "free_offline_fallback"
	BillingModeStandardCredits     = "standard_credits"
	BillingModeVerifiedBYOK        = "verified_byok"
)

type Config struct {
	DataDir                string
	Mode                   string
	WorkspaceConfigDir     string
	Membership             *membership.Engine
	Sandbox                *editing.SandboxResolver
	Toolchain              editing.FFmpegToolchain
	PrivateAudioIndex      bool                                // 使用指定的本地索引，不回退到工具箱共享库
	AudioIndexPath         string                              // Optional override; defaults to HUAHUA_AUDIO_INDEX_PATH or dataDir/audio-index.json
	PlatformVoxCPMEndpoint string                              // Optional server-configured real VoxCPM TTS endpoint; defaults to HUAHUA_VOXCPM_ENDPOINT
	BYOKChannelVerifier    func(userID, channelID string) bool // Optional server-side private BYOK channel ownership verifier
}

// ============================================================================
// 1. Combat Prompt (Seedance 2.0 打戏提示词 · <=15s Continuous Storyboard)
// ============================================================================

type MaterialRef struct {
	Name      string `json:"name"`      // e.g. "character_main", "scene_ref"
	Usage     string `json:"usage"`     // e.g. "主角外形与服装参考", "场景光影与构图参考"
	MediaType string `json:"mediaType"` // "image" | "video"
}

type CombatPromptRequest struct {
	StoryText       string        `json:"storyText"`
	Style           string        `json:"style"` // wuxia_sword | modern_mma | super_chase | gun_tactical
	Environment     string        `json:"environment"`
	TargetTotalSec  int           `json:"targetTotalSec"`
	MaxSegmentSec   int           `json:"maxSegmentSec"` // Strictly capped <= 15
	Materials       []MaterialRef `json:"materials,omitempty"`
	TechniqueFile   string        `json:"techniqueFile,omitempty"`
	VisualStyle     string        `json:"visualStyle,omitempty"`
	DurationMode    string        `json:"durationMode,omitempty"`
	CameraPreset    string        `json:"cameraPreset,omitempty"`
	RhythmPreset    string        `json:"rhythmPreset,omitempty"`
	ExcludeSound    bool          `json:"excludeSound,omitempty"`
	ExcludeNegative bool          `json:"excludeNegative,omitempty"`
	BYOK            bool          `json:"byok"`
	ChannelID       string        `json:"channelId,omitempty"`
	SimulateFail    bool          `json:"simulateFail,omitempty"`
}

type CombatSegment struct {
	Index          int    `json:"index"`
	Title          string `json:"title"`
	StartSec       int    `json:"startSec"`
	EndSec         int    `json:"endSec"`
	DurationSec    int    `json:"durationSec"` // Guaranteed 1..15
	TimeRangeLabel string `json:"timeRangeLabel"`
	TurningPoint   string `json:"turningPoint"`
	PrevAnchor     string `json:"prevAnchor,omitempty"`
	NextAnchor     string `json:"nextAnchor"`
	CameraWork     string `json:"cameraWork"`
	StrikePhysics  string `json:"strikePhysics"`
	EnvironmentVFX string `json:"environmentVfx"`
	FullPrompt     string `json:"fullPrompt"`
}

type CombatPromptResult struct {
	Overview             string          `json:"overview"`
	StyleLabel           string          `json:"styleLabel"`
	TotalSec             int             `json:"totalSec"`
	SegmentCount         int             `json:"segmentCount"`
	MaxSegmentUsed       int             `json:"maxSegmentUsed"`
	Segments             []CombatSegment `json:"segments"`
	CombinedMarkdown     string          `json:"combinedMarkdown"`
	MatchedTechnique     string          `json:"matchedTechnique,omitempty"`
	MatchedTechniqueFile string          `json:"matchedTechniqueFile,omitempty"`
	TechniqueExcerpt     string          `json:"techniqueExcerpt,omitempty"`
	SkillInvocation      string          `json:"skillInvocation,omitempty"`
	ReservationID        string          `json:"reservationId,omitempty"`
	ChargedMicros        int64           `json:"chargedMicros"`
	ChargedPoints        float64         `json:"chargedPoints"`
	BillingMode          string          `json:"billingMode"`
	EngineNotice         string          `json:"engineNotice,omitempty"`
}

// ============================================================================
// 2. BGM Recommender (BGM 智能推荐)
// ============================================================================

type BGMRecommendRequest struct {
	ScriptExcerpt  string   `json:"scriptExcerpt"`
	MoodTags       []string `json:"moodTags"`
	SceneType      string   `json:"sceneType"`
	Theme          string   `json:"theme,omitempty"`
	StoryBeat      string   `json:"storyBeat,omitempty"`
	DurationLabel  string   `json:"durationLabel,omitempty"`
	FullEpisode    bool     `json:"fullEpisode,omitempty"`
	SingleClipOnly bool     `json:"singleClipOnly,omitempty"`
	OmitTiming     bool     `json:"omitTiming,omitempty"`
	BYOK           bool     `json:"byok"`
	ChannelID      string   `json:"channelId,omitempty"`
}

type BGMCuePhase struct {
	Phase      string `json:"phase"`
	TimeWindow string `json:"timeWindow"`
	Emotion    string `json:"emotion"`
	TargetBPM  int    `json:"targetBpm"`
	MixAdvice  string `json:"mixAdvice"`
}

type BGMRecommendResult struct {
	DominantMood     string             `json:"dominantMood"`
	RecommendedBPM   string             `json:"recommendedBpm"`
	CuePointSummary  string             `json:"cuePointSummary"`
	EmotionCurve     []BGMCuePhase      `json:"emotionCurve"`
	MatchedTracks    []AudioLibraryItem `json:"matchedTracks"`
	ThemeMatched     string             `json:"themeMatched,omitempty"`
	StoryBeatMatched string             `json:"storyBeatMatched,omitempty"`
	MusicElements    string             `json:"musicElements,omitempty"`
	JianyingKeywords []string           `json:"jianyingKeywords,omitempty"`
	AigeiKeywords    []string           `json:"aigeiKeywords,omitempty"`
	SkillInvocation  string             `json:"skillInvocation,omitempty"`
	ReservationID    string             `json:"reservationId,omitempty"`
	ChargedMicros    int64              `json:"chargedMicros"`
	ChargedPoints    float64            `json:"chargedPoints"`
	BillingMode      string             `json:"billingMode"`
	EngineNotice     string             `json:"engineNotice,omitempty"`
}

// ============================================================================
// 3. AI Manga Assistant (AI 漫剧助手 · Character Consistency Anchors)
// ============================================================================

type MangaCharacterCard struct {
	ID             string    `json:"id"`
	OwnerUserID    string    `json:"ownerUserId"`
	Name           string    `json:"name"`
	MaterialTag    string    `json:"materialTag"` // e.g. "@material[char_linfeng]"
	RoleType       string    `json:"roleType"`
	Hair           string    `json:"hair"`
	Eyes           string    `json:"eyes"`
	Outfit         string    `json:"outfit"`
	WeaponOrProp   string    `json:"weaponOrProp"`
	ArtStyle       string    `json:"artStyle"`
	NegativeTokens string    `json:"negativeTokens"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

type MangaGenerateRequest struct {
	CharacterIDs   []string `json:"characterIds"`
	GlobalArtStyle string   `json:"globalArtStyle"`
	RawShots       []string `json:"rawShots"`
	Ratio          string   `json:"ratio"`
	BYOK           bool     `json:"byok"`
	ChannelID      string   `json:"channelId,omitempty"`
}

type MangaInjectedShot struct {
	ShotIndex        int      `json:"shotIndex"`
	OriginalLine     string   `json:"originalLine"`
	MatchedRoles     []string `json:"matchedRoles"`
	ConsistentPrompt string   `json:"consistentPrompt"`
}

type MangaGenerateResult struct {
	Shots         []MangaInjectedShot `json:"shots"`
	ReservationID string              `json:"reservationId,omitempty"`
	ChargedMicros int64               `json:"chargedMicros"`
	ChargedPoints float64             `json:"chargedPoints"`
	BillingMode   string              `json:"billingMode"`
	EngineNotice  string              `json:"engineNotice,omitempty"`
}

// ============================================================================
// 4. Cover Generator (剧集封面生成 · SVG/PNG + Photoshop .jsx)
// ============================================================================

type CoverGenerateRequest struct {
	DramaTitle   string `json:"dramaTitle"`
	Subtitle     string `json:"subtitle"`
	TagBadge     string `json:"tagBadge"`
	EpisodeStart int    `json:"episodeStart"`
	EpisodeEnd   int    `json:"episodeEnd"`
	AspectRatio  string `json:"aspectRatio"` // 9:16 | 16:9 | 4:5
	Palette      string `json:"palette"`     // crimson_gold | jade_wuxia | night_neon | royal_purple
	VisualPrompt string `json:"visualPrompt"`
	BYOK         bool   `json:"byok"`
	ChannelID    string `json:"channelId,omitempty"`
}

type GeneratedCoverPoster struct {
	Episode     int    `json:"episode"`
	AspectRatio string `json:"aspectRatio"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	SVGMarkup   string `json:"svgMarkup"`
	PNGDataURI  string `json:"pngDataUri"`
}

type CoverGenerateResult struct {
	DramaTitle    string                 `json:"dramaTitle"`
	AspectRatio   string                 `json:"aspectRatio"`
	Posters       []GeneratedCoverPoster `json:"posters"`
	PhotoshopJSX  string                 `json:"photoshopJsx"`
	ReservationID string                 `json:"reservationId,omitempty"`
	ChargedMicros int64                  `json:"chargedMicros"`
	ChargedPoints float64                `json:"chargedPoints"`
	BillingMode   string                 `json:"billingMode"`
	EngineNotice  string                 `json:"engineNotice,omitempty"`
}

// ============================================================================
// Creation Service State
// ============================================================================

type persistentCreationState struct {
	Characters map[string]*MangaCharacterCard `json:"characters"`
	Voices     map[string]*TTSVoiceProfile    `json:"voices"`
	Syntheses  map[string]*TTSSynthesisRecord `json:"syntheses"`
}

type Service struct {
	mu                     sync.RWMutex
	mode                   string
	stateDir               string
	ttsDir                 string
	stateFile              string
	workspaceConfigDir     string
	membership             *membership.Engine
	sandbox                *editing.SandboxResolver
	toolchain              editing.FFmpegToolchain
	privateAudioIndex      bool
	audioIndexPath         string
	platformVoxCPMEndpoint string
	byokVerifier           func(userID, channelID string) bool
	audioMu                sync.RWMutex
	audioLoaded            bool
	indexedItems           []AudioLibraryItem
	audioIndexByID         map[string]*AudioLibraryItem
	audioAllowedRoots      []string
	audioCustomRoots       []string
	audioUpdatedAt         string
	audioUpdatedBy         string
	indexLoadedFrom        string
	coverJobsMu            sync.RWMutex
	coverJobs              map[string]*CoverBatchJob
	data                   persistentCreationState
}

func NewService(cfg Config) (*Service, error) {
	mode := strings.ToLower(strings.TrimSpace(cfg.Mode))
	if mode != "server" {
		mode = "local"
	}
	stateDir := filepath.Join(cfg.DataDir, "creation_v6")
	ttsDir := filepath.Join(stateDir, "tts_audio")
	if err := os.MkdirAll(ttsDir, 0o755); err != nil {
		return nil, err
	}
	sb := cfg.Sandbox
	if sb == nil {
		var err error
		sb, err = editing.NewSandboxResolver(cfg.DataDir, mode)
		if err != nil {
			return nil, err
		}
	}
	tc := cfg.Toolchain
	if !tc.Available && cfg.WorkspaceConfigDir != "" {
		tc = editing.DiscoverFFmpeg(cfg.WorkspaceConfigDir)
	}
	idxPath := strings.TrimSpace(cfg.AudioIndexPath)
	if idxPath == "" {
		idxPath = strings.TrimSpace(os.Getenv("HUAHUA_AUDIO_INDEX_PATH"))
	}

	voxEndpoint := strings.TrimSpace(cfg.PlatformVoxCPMEndpoint)
	if voxEndpoint == "" {
		voxEndpoint = strings.TrimSpace(os.Getenv("HUAHUA_VOXCPM_ENDPOINT"))
	}

	s := &Service{
		mode:                   mode,
		stateDir:               stateDir,
		ttsDir:                 ttsDir,
		stateFile:              filepath.Join(stateDir, "creation_state.json"),
		workspaceConfigDir:     cfg.WorkspaceConfigDir,
		membership:             cfg.Membership,
		sandbox:                sb,
		toolchain:              tc,
		privateAudioIndex:      cfg.PrivateAudioIndex,
		audioIndexPath:         idxPath,
		platformVoxCPMEndpoint: voxEndpoint,
		byokVerifier:           cfg.BYOKChannelVerifier,
		audioIndexByID:         make(map[string]*AudioLibraryItem),
		coverJobs:              make(map[string]*CoverBatchJob),
		data: persistentCreationState{
			Characters: make(map[string]*MangaCharacterCard),
			Voices:     make(map[string]*TTSVoiceProfile),
			Syntheses:  make(map[string]*TTSSynthesisRecord),
		},
	}
	_ = s.load()
	s.seedDefaultsIfEmpty()
	return s, nil
}

func microsToPoints(micros int64) float64 {
	if micros <= 0 {
		return 0
	}
	return math.Round((float64(micros)/float64(membership.MicrocreditScale))*1000) / 1000
}

// resolveVerifiedBYOK strictly refuses untrusted client-supplied byok=true flags unless the
// server-side verifier confirms userID owns a genuinely bound private BYOK channel.
func (s *Service) resolveVerifiedBYOK(userID string, requestedBYOK bool, channelID string) bool {
	if !requestedBYOK {
		return false
	}
	cid := strings.TrimSpace(channelID)
	if cid == "" || s.byokVerifier == nil {
		return false
	}
	return s.byokVerifier(strings.TrimSpace(userID), cid)
}

// withBilling executes fn inside strict Reserve -> Settle / defer Refund transaction semantics.
// Only used for operations executing real compute or real external paid models; client-spoofed byok=true is ignored!
func (s *Service) withBilling(userID, scene string, customBaseMicros int64, requestedBYOK bool, channelID string, fn func() error) (string, int64, string, error) {
	uid := strings.TrimSpace(userID)
	if uid == "" {
		uid = "local-admin"
	}
	verifiedBYOK := s.resolveVerifiedBYOK(uid, requestedBYOK, channelID)
	if s.membership == nil {
		if err := fn(); err != nil {
			return "", 0, BillingModeFreeOfflineFallback, err
		}
		if verifiedBYOK {
			return "", 0, BillingModeVerifiedBYOK, nil
		}
		return "", 0, BillingModeStandardCredits, nil
	}
	idemKey := fmt.Sprintf("cre_%s_%s_%d", scene, randHex(6), time.Now().UnixNano())
	res, err := s.membership.ReserveCreditsForChannel(uid, scene, idemKey, customBaseMicros, verifiedBYOK)
	if err != nil {
		return "", 0, BillingModeStandardCredits, err
	}
	settled := false
	defer func() {
		if !settled {
			_, _, _ = s.membership.RefundReservation(res.ID, "任务执行异常，100% 原路退回预冻结积分")
		}
	}()

	if runErr := fn(); runErr != nil {
		return res.ID, 0, BillingModeStandardCredits, runErr
	}
	stl, _, sErr := s.membership.SettleReservation(res.ID, res.ReservedMicros)
	if sErr != nil {
		return res.ID, 0, BillingModeStandardCredits, sErr
	}
	settled = true
	bMode := BillingModeStandardCredits
	if verifiedBYOK {
		bMode = BillingModeVerifiedBYOK
	}
	return stl.ID, stl.SettledMicros, bMode, nil
}

// ============================================================================
// Implementation: 1. Combat Prompt (Seedance 2.0 <= 15s Continuous Sequence)
// ============================================================================

var reBeatSplit = regexp.MustCompile(`[。！？!?；;\n]+`)

func (s *Service) GenerateCombatPrompts(userID string, req CombatPromptRequest) (*CombatPromptResult, error) {
	story := strings.TrimSpace(req.StoryText)
	if story == "" {
		return nil, fmt.Errorf("%w: 原剧情打斗描述不能为空", ErrCreationBadInput)
	}
	// Enforce Higgsfield reference media ceiling (max 9 images + 3 videos) BEFORE billing!
	imgCount, vidCount := 0, 0
	for i, m := range req.Materials {
		name := strings.TrimSpace(m.Name)
		if name == "" {
			req.Materials[i].Name = fmt.Sprintf("ref_%d", i+1)
		}
		if strings.ToLower(strings.TrimSpace(m.MediaType)) == "video" {
			vidCount++
		} else {
			imgCount++
		}
	}
	if imgCount > 9 || vidCount > 3 {
		return nil, fmt.Errorf("%w: Seedance 2.0 参考素材最多支持 9 张图片 + 3 段视频（当前 %d 图 %d 视频）", ErrCreationBadInput, imgCount, vidCount)
	}

	maxSeg := req.MaxSegmentSec
	if maxSeg <= 0 || maxSeg > 15 {
		maxSeg = 15 // Hard ceiling <= 15 seconds per SKILL.md!
	}

	styleSpec := resolveCombatStyle(req.Style)
	env := strings.TrimSpace(req.Environment)
	if env == "" {
		env = styleSpec.defaultEnv
	}

	if req.SimulateFail {
		return nil, errors.New("模拟上游动作编舞引擎超时")
	}

	// Local Seedance 2.0 deterministic choreography template (no external paid LLM invoked) -> FREE offline fallback (0 credits).
	beats := extractNarrativeBeats(story)
	targetTotal := req.TargetTotalSec
	if targetTotal <= 0 {
		targetTotal = len(beats) * 9
		if targetTotal < 12 {
			targetTotal = 12
		}
	}

	// Ensure enough segments so EVERY segment is strictly <= maxSeg (<=15s)!
	minSegCount := (targetTotal + maxSeg - 1) / maxSeg
	if minSegCount < 1 {
		minSegCount = 1
	}
	groupedBeats := groupBeatsIntoSegments(beats, maxInt(minSegCount, len(beats)))
	// Re-ensure if targetTotal / len(groupedBeats) > maxSeg, subdivide further so each segment <= 15s!
	for (targetTotal+len(groupedBeats)-1)/len(groupedBeats) > maxSeg {
		groupedBeats = subdivideLargestBeatGroup(groupedBeats)
	}

	segCount := len(groupedBeats)
	segments := make([]CombatSegment, 0, segCount)
	cursorSec := 0
	maxUsed := 0
	prevAnchor := ""

	matHeader := buildMaterialManifest(req.Materials)
	charMat := findMaterialTag(req.Materials, "character", "角色")
	sceneMat := findMaterialTag(req.Materials, "scene", "场景")
	styleMat := findMaterialTag(req.Materials, "style", "风格")

	var mdBuilder strings.Builder
	var nodeLabels []string

	for idx, beatText := range groupedBeats {
		remShots := segCount - idx
		remSec := targetTotal - cursorSec
		dur := remSec / remShots
		if dur > maxSeg {
			dur = maxSeg
		}
		if dur < 4 {
			dur = minInt(maxSeg, 6)
		}
		// Final guard: NEVER exceed 15 seconds!
		if dur > 15 {
			dur = 15
		}
		if dur > maxUsed {
			maxUsed = dur
		}

		startS := cursorSec
		endS := cursorSec + dur
		cursorSec = endS

		turning := summarizeTurningPoint(beatText, idx+1)
		nodeLabels = append(nodeLabels, turning)

		cam := styleSpec.cameras[idx%len(styleSpec.cameras)]
		phys := styleSpec.physics[idx%len(styleSpec.physics)]
		vfx := styleSpec.vfx[idx%len(styleSpec.vfx)]

		nextAnchor := fmt.Sprintf("第%02d镜末帧定格——双方保持「%s」后的位移、伤势喘息与武器朝向，地面残迹与%s光影持续保留", idx+1, turning, env)
		timeRange := fmt.Sprintf("%s–%s", fmtMMSS(startS), fmtMMSS(endS))

		// Internal sub-beats within 0..dur seconds (2-second hook + escalation + climax)
		hookEnd := minInt(2, dur/2)
		if hookEnd < 1 {
			hookEnd = 1
		}
		midEnd := minInt(dur-2, maxInt(hookEnd+2, (dur*2)/3))
		if midEnd <= hookEnd {
			midEnd = minInt(dur-1, hookEnd+1)
		}

		var fp strings.Builder
		if matHeader != "" {
			fp.WriteString(matHeader + "\n")
		}
		if idx > 0 && prevAnchor != "" {
			fp.WriteString("承接上一镜：" + prevAnchor + "\n")
		}
		roleAnchor := ""
		if charMat != "" {
			roleAnchor = "（人物外貌与服装严格锚定 " + charMat + "）"
		}
		envAnchor := env
		if sceneMat != "" {
			envAnchor = env + "（空间构图锚定 " + sceneMat + "）"
		}
		moodAnchor := styleSpec.lighting
		if styleMat != "" {
			moodAnchor += "，色调质感沿用 " + styleMat
		}

		fp.WriteString(fmt.Sprintf("[战斗风格]: %s · [环境与打光]: %s，%s\n", styleSpec.label, envAnchor, moodAnchor))
		fp.WriteString(fmt.Sprintf("0–%d秒（2秒黄金钩子）：建立对峙空间与距离%s，双方重心下沉蓄力，眼神锁定，初始快速试探突进。\n", hookEnd, roleAnchor))
		if midEnd > hookEnd && midEnd < dur {
			fp.WriteString(fmt.Sprintf("%d–%d秒（攻防交锋）：围绕剧情「%s」展开核心动作，%s，受击瞬间呈现真实物理缓冲与肌肉发力。\n", hookEnd, midEnd, beatText, phys))
			fp.WriteString(fmt.Sprintf("%d–%d秒（节点落定）：完成关键转折「%s」，%s，将末秒动态势能留给下一镜自然接续。\n", midEnd, dur, turning, vfx))
		} else {
			fp.WriteString(fmt.Sprintf("%d–%d秒（核心爆发与落定）：演绎「%s」，%s，伴随%s。\n", hookEnd, dur, beatText, phys, vfx))
		}
		fp.WriteString(fmt.Sprintf("[运镜与视听]: %s；音效同步打击接触点（%s，配乐 %d BPM）。\n", cam, styleSpec.sfx, styleSpec.bpm))
		fp.WriteString("下一镜衔接点：" + nextAnchor)

		seg := CombatSegment{
			Index:          idx + 1,
			Title:          fmt.Sprintf("分镜%02d", idx+1),
			StartSec:       startS,
			EndSec:         endS,
			DurationSec:    dur,
			TimeRangeLabel: timeRange,
			TurningPoint:   turning,
			PrevAnchor:     prevAnchor,
			NextAnchor:     nextAnchor,
			CameraWork:     cam,
			StrikePhysics:  phys,
			EnvironmentVFX: vfx,
			FullPrompt:     fp.String(),
		}
		segments = append(segments, seg)
		prevAnchor = nextAnchor
	}

	techName, techRel, techExcerpt, _ := s.matchCombatTechniqueFile(req.TechniqueFile, story, req.Style)
	skillInv, _, _, _ := s.BuildCombatSkillInvocation(req)

	overview := fmt.Sprintf("分镜总览：共 %d 段；每段严格 ≤15 秒（最大单段 %d 秒）；总时长 %d 秒；动作流派：%s；切分节点依次为：%s。",
		len(segments), maxUsed, cursorSec, styleSpec.label, strings.Join(nodeLabels, " → "))
	if techName != "" {
		overview += fmt.Sprintf("（已联动内置武学专项：%s）", techName)
	}

	mdBuilder.WriteString(overview + "\n\n")
	for _, seg := range segments {
		mdBuilder.WriteString(fmt.Sprintf("## %s（%s · %d秒）\n%s\n\n", seg.Title, seg.TimeRangeLabel, seg.DurationSec, seg.FullPrompt))
	}

	return &CombatPromptResult{
		Overview:             overview,
		StyleLabel:           styleSpec.label,
		TotalSec:             cursorSec,
		SegmentCount:         len(segments),
		MaxSegmentUsed:       maxUsed,
		Segments:             segments,
		CombinedMarkdown:     strings.TrimSpace(mdBuilder.String()),
		MatchedTechnique:     techName,
		MatchedTechniqueFile: techRel,
		TechniqueExcerpt:     techExcerpt,
		SkillInvocation:      skillInv,
		ChargedMicros:        0,
		ChargedPoints:        0,
		BillingMode:          BillingModeFreeOfflineFallback,
		EngineNotice:         "已联动本地 27 文件 Seedance 2.0 武学资料库生成分镜与完整 Skill 调用词，本次免费（0 积分）",
	}, nil
}

type combatStyleSpec struct {
	label      string
	defaultEnv string
	lighting   string
	sfx        string
	bpm        int
	cameras    []string
	physics    []string
	vfx        []string
}

func resolveCombatStyle(raw string) combatStyleSpec {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "modern_mma", "现代近身格斗":
		return combatStyleSpec{
			label:      "现代近身格斗 (拳击/MMA实战)",
			defaultEnv: "潮湿霓虹暗巷水泥地",
			lighting:   "高对比冷暖侧逆光，汗水反光清晰",
			sfx:        "拳肉闷响、急促呼吸、鞋底摩擦地面",
			bpm:        148,
			cameras:    []string{"手持紧贴肩部跟踪推进，命中瞬间微震", "中近景高速绕行 180 度保持轴线一致", "低机位仰拍推进特写，关键重击升格慢放"},
			physics:    []string{"刺拳虚晃接转胯重勾拳，防守方曲臂硬扛后滑半步", "潜闪躲过横扫踢，贴身抱摔撞向侧墙", "连续三拳组合压制，受击头部后仰汗珠飞溅"},
			vfx:        []string{"冲击闪光、汗珠飞散与墙皮碎屑剥落", "积水踩踏水花四溅与急促白气", "铁丝网震颤与地面尘土扬起"},
		}
	case "super_chase", "超能追逐":
		return combatStyleSpec{
			label:      "高能超凡追逐与特效战斗",
			defaultEnv: "崩塌高架桥与城市天台群",
			lighting:   "戏剧性风暴雷光与能量自发光阴影",
			sfx:        "低频冲击音爆、能量嗡鸣、钢筋碎裂声",
			bpm:        172,
			cameras:    []string{"超广角高速跟拍穿梭障碍物，保留强烈速度感", "360度环绕锁定空中交锋，碰撞瞬间推至极特写", "大远景拉回展现冲击波规模后急速推进"},
			physics:    []string{"高速俯冲重拳对撞，冲击力将双方震退数米", "借天台边缘翻滚卸力，反手甩出能量弧斩", "腾空蓄力下劈，地面承受全重龟裂凹陷"},
			vfx:        []string{"环形气浪掀翻碎石与耀眼冲击闪光", "蓝色电弧残影与玻璃幕墙震碎飞溅", "浓烟拖尾与柏油路面犁出焦痕"},
		}
	case "gun_tactical", "战术枪战与掩体对抗", "枪械战术":
		return combatStyleSpec{
			label:      "战术枪战与掩体对抗 (CQB/实弹火拼)",
			defaultEnv: "雨夜废弃工业仓库与集装箱掩体区",
			lighting:   "冷蓝钠灯配合枪口炽橙瞬闪光，硝烟体积光分层清晰",
			sfx:        "高频清脆点射枪声、黄铜弹壳落地叮当声、子弹击穿铁皮火星声、战术换弹清脆卡扣声",
			bpm:        156,
			cameras:    []string{"肩扛战术第一/第三人称过肩低机位切角，开火瞬间微震反馈", "沿掩体走廊横向低速滑移，精准跟拍闪身点射与换弹动线", "120fps 高速特写捕捉弹壳抛壳、枪口焰与掩体碎屑爆裂"},
			physics:    []string{"双脚前后错步贴近柱体掩体，探身三发短点射后坐力带动肩部清晰回弹", "滑步切换低掩体躲过火力压制，单手退弹匣快速战术换弹并反手压枪还击", "破门近距 CQB 缴械切入，枪身格挡偏转枪口并借势肘击拉开射击距离"},
			vfx:        []string{"炽亮枪口焰照亮侧脸、滚烫弹壳抛飞与混凝土掩体碎块崩裂", "子弹擦过钢架迸射橘红火星与弥漫硝烟拉丝", "战术激光红点划破雨幕与碎玻璃飞溅"},
		}
	default: // wuxia_sword
		return combatStyleSpec{
			label:      "武侠刀剑冷兵器对决",
			defaultEnv: "风雪古刹青石庭院",
			lighting:   "冷冽月光斜射配合火盆暖色侧光，刀锋寒芒清晰",
			sfx:        "金属清脆叮当声、剑刃破风声、踏雪碎石声",
			bpm:        140,
			cameras:    []string{"中景横移跟踪拔剑突进，刀剑交击瞬间推进特写", "围绕双人圆周绕行展现步法走位与空间压迫", "低角度仰拍跃起劈斩，接触瞬间 120fps 慢动作放大火花"},
			physics:    []string{"沉腰拧身挥出弧形重剑，金属硬碰撞弹开震麻虎口", "侧身滑步避开直刺，剑脊贴刃卸力反削", "连续快剑封死退路，防守方横剑格挡被震退三步犁出雪痕"},
			vfx:        []string{"刀剑碰撞迸射炽亮金属火花与积雪炸开", "凌厉剑气扫落枯叶与青砖裂纹", "衣袂破损翻飞与火盆火星四散"},
		}
	}
}

func buildMaterialManifest(mats []MaterialRef) string {
	if len(mats) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("参考资料清单：\n")
	for _, m := range mats {
		tag := m.Name
		if !strings.HasPrefix(tag, "@material[") {
			tag = "@material[" + strings.Trim(tag, "[]@ ") + "]"
		}
		usage := strings.TrimSpace(m.Usage)
		if usage == "" {
			usage = "角色/场景一致性视觉锚点"
		}
		sb.WriteString(fmt.Sprintf("- %s：%s\n", tag, usage))
	}
	return strings.TrimRight(sb.String(), "\n")
}

func findMaterialTag(mats []MaterialRef, kwEn, kwCn string) string {
	for _, m := range mats {
		hay := strings.ToLower(m.Name + " " + m.Usage)
		if strings.Contains(hay, kwEn) || strings.Contains(hay, kwCn) {
			if strings.HasPrefix(m.Name, "@material[") {
				return m.Name
			}
			return "@material[" + strings.Trim(m.Name, "[]@ ") + "]"
		}
	}
	if len(mats) > 0 {
		n := mats[0].Name
		if strings.HasPrefix(n, "@material[") {
			return n
		}
		return "@material[" + strings.Trim(n, "[]@ ") + "]"
	}
	return ""
}

func extractNarrativeBeats(story string) []string {
	parts := reBeatSplit.Split(story, -1)
	var beats []string
	for _, p := range parts {
		t := strings.TrimSpace(p)
		if t == "" {
			continue
		}
		// Further split very long clauses on commas near turning-point verbs
		if len([]rune(t)) > 48 && (strings.Contains(t, "，") || strings.Contains(t, ",")) {
			sub := strings.FieldsFunc(t, func(r rune) bool { return r == '，' || r == ',' })
			var acc string
			for _, s := range sub {
				s = strings.TrimSpace(s)
				if s == "" {
					continue
				}
				if acc == "" {
					acc = s
				} else if len([]rune(acc))+len([]rune(s)) > 36 {
					beats = append(beats, acc)
					acc = s
				} else {
					acc += "，" + s
				}
			}
			if acc != "" {
				beats = append(beats, acc)
			}
		} else {
			beats = append(beats, t)
		}
	}
	if len(beats) == 0 {
		beats = []string{story}
	}
	return beats
}

func groupBeatsIntoSegments(beats []string, desiredCount int) []string {
	if desiredCount <= 0 {
		desiredCount = 1
	}
	for len(beats) < desiredCount {
		beats = subdivideLargestBeatGroup(beats)
	}
	if len(beats) <= desiredCount {
		return beats
	}
	out := make([]string, 0, desiredCount)
	for i := 0; i < desiredCount; i++ {
		start := (i * len(beats)) / desiredCount
		end := ((i + 1) * len(beats)) / desiredCount
		out = append(out, strings.Join(beats[start:end], "；"))
	}
	return out
}

func subdivideLargestBeatGroup(groups []string) []string {
	maxIdx := 0
	maxLen := 0
	for i, g := range groups {
		l := len([]rune(g))
		if l > maxLen {
			maxLen = l
			maxIdx = i
		}
	}
	target := groups[maxIdx]
	runes := []rune(target)
	if len(runes) < 8 {
		// Split into establishing phase & impact result phase of the same event without inventing plot!
		p1 := target + "（起势突进与交锋碰撞）"
		p2 := target + "（受击反馈与落位收势）"
		res := make([]string, 0, len(groups)+1)
		res = append(res, groups[:maxIdx]...)
		res = append(res, p1, p2)
		res = append(res, groups[maxIdx+1:]...)
		return res
	}
	mid := len(runes) / 2
	// Prefer splitting at comma/semicolon near middle
	for off := 0; off < len(runes)/3; off++ {
		for _, pos := range []int{mid + off, mid - off} {
			if pos > 2 && pos < len(runes)-2 && (runes[pos] == '，' || runes[pos] == '；' || runes[pos] == ',') {
				mid = pos + 1
				goto doSplit
			}
		}
	}
doSplit:
	left := strings.Trim(string(runes[:mid]), "，；, ")
	right := strings.Trim(string(runes[mid:]), "，；, ")
	res := make([]string, 0, len(groups)+1)
	res = append(res, groups[:maxIdx]...)
	res = append(res, left, right)
	res = append(res, groups[maxIdx+1:]...)
	return res
}

func summarizeTurningPoint(beat string, idx int) string {
	runes := []rune(strings.TrimSpace(beat))
	if len(runes) > 18 {
		return string(runes[:18]) + "…"
	}
	if len(runes) == 0 {
		return fmt.Sprintf("阶段节点%d", idx)
	}
	return string(runes)
}

func fmtMMSS(sec int) string {
	return fmt.Sprintf("%02d:%02d", sec/60, sec%60)
}

// ============================================================================
// Implementation: 2. BGM Recommender (BGM 智能推荐)
// ============================================================================

func (s *Service) RecommendBGM(userID string, req BGMRecommendRequest) (*BGMRecommendResult, error) {
	txt := strings.TrimSpace(req.ScriptExcerpt)
	if txt == "" && len(req.MoodTags) == 0 {
		return nil, fmt.Errorf("%w: 请输入剧本片段或至少选择一个情绪标签", ErrCreationBadInput)
	}

	// Pure offline mood keyword & local audio catalog matching (no external paid LLM invoked) -> FREE offline fallback (0 credits).
	combined := strings.ToLower(txt + " " + strings.Join(req.MoodTags, " ") + " " + req.SceneType)
	mood := "古风悬疑对峙"
	bpmMin, bpmMax := 112, 128
	filterCat := "古风悬疑配乐"
	switch {
	case containsAny(combined, "打", "剑", "杀", "战", "爆", "追", "拳", "action", "combat"):
		mood = "高燃动作交锋"
		bpmMin, bpmMax = 142, 168
		filterCat = "打斗音效"
	case containsAny(combined, "泪", "悲", "痛", "别", "死", "遗憾", "sad"):
		mood = "温暖悲伤宿命感"
		bpmMin, bpmMax = 68, 84
		filterCat = "都市情感配乐"
	case containsAny(combined, "甜", "笑", "喜", "宠", "搞笑", "日常"):
		mood = "轻快灵动喜剧"
		bpmMin, bpmMax = 116, 132
		filterCat = "综艺卡点音效"
	}

	curve := []BGMCuePhase{
		{Phase: "前段入戏 (0%–25%)", TimeWindow: "00:00–00:08", Emotion: mood + " · 氛围潜入", TargetBPM: bpmMin, MixAdvice: "BGM -18dB 低切垫底，突出人物首句台词钩子"},
		{Phase: "中段拉扯 (25%–70%)", TimeWindow: "00:08–00:24", Emotion: "冲突递进 · 节奏加密", TargetBPM: (bpmMin + bpmMax) / 2, MixAdvice: "叠加鼓点与转场重音音效，在动作起手前 0.2s 预埋"},
		{Phase: "高潮卡点 (70%–100%)", TimeWindow: "00:24–结尾", Emotion: "情绪顶点 · 悬念留白", TargetBPM: bpmMax, MixAdvice: "关键台词前骤停 0.5 秒（Drop），尾帧拉起混响收尾"},
	}

	themeDef, beatDef, jianyingKws, aigeiKws, musicElements := s.detectBgmThemeAndBeat(req)
	skillInv, _ := s.BuildBgmSkillInvocation(req)

	tracks := s.QueryAudioLibrary(filterCat, "", 6)
	if len(tracks) < 3 {
		more := s.QueryAudioLibrary("", "", 6)
		tracks = append(tracks, more...)
		if len(tracks) > 6 {
			tracks = tracks[:6]
		}
	}

	return &BGMRecommendResult{
		DominantMood:     mood,
		RecommendedBPM:   fmt.Sprintf("%d–%d BPM", bpmMin, bpmMax),
		CuePointSummary:  fmt.Sprintf("题材「%s」· 节点「%s」· 核心情绪「%s」。建议在前 1.5 秒钩子台词后切入铺垫旋律，高潮冲突处配合转场重击做 0.5 秒断奏留白。", themeDef.Label, beatDef.Label, mood),
		EmotionCurve:     curve,
		MatchedTracks:    tracks,
		ThemeMatched:     themeDef.Label,
		StoryBeatMatched: beatDef.Label,
		MusicElements:    musicElements,
		JianyingKeywords: jianyingKws,
		AigeiKeywords:    aigeiKws,
		SkillInvocation:  skillInv,
		ChargedMicros:    0,
		ChargedPoints:    0,
		BillingMode:      BillingModeFreeOfflineFallback,
		EngineNotice:     "已联动本地 38 文件 BGM Skill 规则库与真实本地音效曲库离线分析，本次免费（0 积分）",
	}, nil
}

// ============================================================================
// Implementation: 3. AI Manga Assistant (AI 漫剧助手)
// ============================================================================

func (s *Service) ListMangaCharacters(userID string) []*MangaCharacterCard {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*MangaCharacterCard
	for _, c := range s.data.Characters {
		if c.OwnerUserID != "public-seed" && s.mode == "server" && c.OwnerUserID != userID {
			continue
		}
		out = append(out, cloneCreation(c))
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out
}

func (s *Service) UpsertMangaCharacter(userID string, req MangaCharacterCard) (*MangaCharacterCard, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, fmt.Errorf("%w: 角色姓名不能为空", ErrCreationBadInput)
	}
	uid := strings.TrimSpace(userID)
	if uid == "" {
		uid = "local-admin"
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()

	var card *MangaCharacterCard
	if strings.TrimSpace(req.ID) != "" {
		existing, ok := s.data.Characters[strings.TrimSpace(req.ID)]
		if !ok {
			return nil, ErrCreationNotFound
		}
		if existing.OwnerUserID != "public-seed" && s.mode == "server" && existing.OwnerUserID != uid {
			return nil, ErrCreationForbidden
		}
		if existing.OwnerUserID == "public-seed" && s.mode == "server" {
			card = &MangaCharacterCard{ID: "mchar_" + randHex(6), OwnerUserID: uid}
			s.data.Characters[card.ID] = card
		} else {
			card = existing
		}
	} else {
		card = &MangaCharacterCard{
			ID:          "mchar_" + randHex(6),
			OwnerUserID: uid,
		}
		s.data.Characters[card.ID] = card
	}

	tag := strings.TrimSpace(req.MaterialTag)
	if tag == "" {
		tag = "@material[char_" + card.ID[len(card.ID)-4:] + "]"
	}
	card.Name = name
	card.MaterialTag = tag
	card.RoleType = defaultStrC(req.RoleType, "主角")
	card.Hair = defaultStrC(req.Hair, "高马尾墨色长发")
	card.Eyes = defaultStrC(req.Eyes, "冷冽琥珀色双瞳")
	card.Outfit = defaultStrC(req.Outfit, "玄色暗金纹窄袖劲装")
	card.WeaponOrProp = strings.TrimSpace(req.WeaponOrProp)
	card.ArtStyle = defaultStrC(req.ArtStyle, "国风高精度赛璐璐漫剧厚涂，电影级冷暖边缘光")
	card.NegativeTokens = defaultStrC(req.NegativeTokens, "服装变色, 发型突变, 多余手指, 画面模糊, 跳轴")
	card.UpdatedAt = now
	_ = s.saveLocked()
	return cloneCreation(card), nil
}

func (s *Service) GenerateConsistentMangaPrompts(userID string, req MangaGenerateRequest) (*MangaGenerateResult, error) {
	var cleanLines []string
	for _, ln := range req.RawShots {
		if t := strings.TrimSpace(ln); t != "" {
			cleanLines = append(cleanLines, t)
		}
	}
	if len(cleanLines) == 0 {
		return nil, fmt.Errorf("%w: 请至少输入一条分镜描述", ErrCreationBadInput)
	}

	cards := s.ListMangaCharacters(userID)
	selected := make([]*MangaCharacterCard, 0)
	idSet := make(map[string]bool)
	for _, id := range req.CharacterIDs {
		idSet[strings.TrimSpace(id)] = true
	}
	for _, c := range cards {
		if len(idSet) == 0 || idSet[c.ID] {
			selected = append(selected, c)
		}
	}
	if len(selected) == 0 {
		return nil, fmt.Errorf("%w: 未找到可用的漫剧角色外貌锚点卡", ErrCreationBadInput)
	}

	// Pure offline character-card anchor injection template (no external paid model invoked) -> FREE offline fallback (0 credits).
	globalStyle := defaultStrC(req.GlobalArtStyle, selected[0].ArtStyle)
	ratio := defaultStrC(req.Ratio, "9:16")
	shots := make([]MangaInjectedShot, 0, len(cleanLines))

	for idx, line := range cleanLines {
		var matched []*MangaCharacterCard
		for _, c := range selected {
			if strings.Contains(line, c.Name) {
				matched = append(matched, c)
			}
		}
		if len(matched) == 0 {
			matched = selected[:minInt(2, len(selected))]
		}

		var roleNames []string
		var anchorSpecs []string
		var negSet []string
		for _, c := range matched {
			roleNames = append(roleNames, c.Name)
			propPart := ""
			if c.WeaponOrProp != "" {
				propPart = "，佩带" + c.WeaponOrProp
			}
			anchorSpecs = append(anchorSpecs, fmt.Sprintf("%s %s（固定外貌：%s，%s，身穿%s%s）",
				c.Name, c.MaterialTag, c.Hair, c.Eyes, c.Outfit, propPart))
			if c.NegativeTokens != "" {
				negSet = append(negSet, c.NegativeTokens)
			}
		}

		prompt := fmt.Sprintf("【漫剧分镜#%02d · 画幅 %s】[画风锁定]: %s。[角色一致性锚点]: %s。[本镜画面与动作]: %s。[负面约束]: %s。",
			idx+1, ratio, globalStyle, strings.Join(anchorSpecs, "；"), line, defaultStrC(strings.Join(negSet, ", "), "人物崩坏, 服装不一致"))
		shots = append(shots, MangaInjectedShot{
			ShotIndex:        idx + 1,
			OriginalLine:     line,
			MatchedRoles:     roleNames,
			ConsistentPrompt: prompt,
		})
	}

	return &MangaGenerateResult{
		Shots:         shots,
		ChargedMicros: 0,
		ChargedPoints: 0,
		BillingMode:   BillingModeFreeOfflineFallback,
		EngineNotice:  "当前使用本地漫剧角色一致性提示词组装模板（未调用外部付费 AI 绘图/大模型），本次免费（0 积分）",
	}, nil
}

// ============================================================================
// Implementation: 4. Cover Generator (剧集封面生成 · SVG/PNG + Photoshop .jsx)
// ============================================================================

func (s *Service) GenerateCovers(userID string, req CoverGenerateRequest) (*CoverGenerateResult, error) {
	title := strings.TrimSpace(req.DramaTitle)
	if title == "" {
		return nil, fmt.Errorf("%w: 剧名不能为空", ErrCreationBadInput)
	}
	ratio := strings.TrimSpace(req.AspectRatio)
	if ratio == "" {
		ratio = "9:16"
	}
	w, h := 720, 1280
	switch ratio {
	case "9:16":
		w, h = 720, 1280
	case "16:9":
		w, h = 1280, 720
	case "4:5":
		w, h = 960, 1200
	default:
		return nil, fmt.Errorf("%w: 不支持的封面比例 %s（支持 9:16 / 16:9 / 4:5）", ErrCreationBadInput, ratio)
	}

	epStart := req.EpisodeStart
	if epStart <= 0 {
		epStart = 1
	}
	epEnd := req.EpisodeEnd
	if epEnd < epStart {
		epEnd = epStart
	}
	if epEnd-epStart+1 > 30 {
		return nil, fmt.Errorf("%w: 单次批量生成集数不超过 30 张", ErrCreationBadInput)
	}

	// Pure offline SVG/PNG gradient & Photoshop .jsx template generation (no external paid image model invoked) -> FREE offline fallback (0 credits).
	sub := defaultStrC(req.Subtitle, "一剑霜寒十四州 · 高燃反转")
	badge := defaultStrC(req.TagBadge, "热播精品漫剧")
	c1, c2, accent := resolveCoverPalette(req.Palette)

	posters := make([]GeneratedCoverPoster, 0, epEnd-epStart+1)
	for ep := epStart; ep <= epEnd; ep++ {
		svgStr := buildPosterSVG(title, sub, badge, req.VisualPrompt, ep, w, h, c1, c2, accent)
		pngURI := buildPosterPNGDataURI(w/3, h/3, c1, c2, accent, ep)
		posters = append(posters, GeneratedCoverPoster{
			Episode:     ep,
			AspectRatio: ratio,
			Width:       w,
			Height:      h,
			SVGMarkup:   svgStr,
			PNGDataURI:  pngURI,
		})
	}

	jsx := buildPhotoshopJSXScript(title, sub, badge, ratio, w, h, epStart, epEnd)
	return &CoverGenerateResult{
		DramaTitle:    title,
		AspectRatio:   ratio,
		Posters:       posters,
		PhotoshopJSX:  jsx,
		ChargedMicros: 0,
		ChargedPoints: 0,
		BillingMode:   BillingModeFreeOfflineFallback,
		EngineNotice:  "当前使用本地封面矢量排版、渐变占位图与 Photoshop 套版脚本模板（未调用外部付费生图模型），本次免费（0 积分）",
	}, nil
}

func resolveCoverPalette(p string) (color.RGBA, color.RGBA, color.RGBA) {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case "crimson_gold":
		return color.RGBA{48, 12, 18, 255}, color.RGBA{132, 24, 38, 255}, color.RGBA{245, 198, 92, 255}
	case "night_neon":
		return color.RGBA{14, 20, 42, 255}, color.RGBA{34, 62, 118, 255}, color.RGBA{94, 234, 212, 255}
	case "royal_purple":
		return color.RGBA{32, 16, 52, 255}, color.RGBA{88, 44, 132, 255}, color.RGBA{236, 188, 112, 255}
	default: // jade_wuxia
		return color.RGBA{18, 42, 34, 255}, color.RGBA{38, 96, 74, 255}, color.RGBA{236, 196, 108, 255}
	}
}

func rgbaHex(c color.RGBA) string {
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}

func buildPosterSVG(title, subtitle, badge, visualHint string, ep, w, h int, c1, c2, accent color.RGBA) string {
	h1 := rgbaHex(c1)
	h2 := rgbaHex(c2)
	ac := rgbaHex(accent)
	hint := strings.TrimSpace(visualHint)
	if hint == "" {
		hint = "AI 视觉构图 · 电影级体积光"
	}
	titleFont := maxInt(36, w/11)
	subFont := maxInt(20, w/24)
	epLabel := fmt.Sprintf("第 %02d 集", ep)

	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d">
  <defs>
    <linearGradient id="bgGrad" x1="0" y1="0" x2="1" y2="1">
      <stop offset="0%%" stop-color="%s"/>
      <stop offset="100%%" stop-color="%s"/>
    </linearGradient>
  </defs>
  <rect width="%d" height="%d" fill="url(#bgGrad)"/>
  <circle cx="%d" cy="%d" r="%d" fill="%s" fill-opacity="0.14"/>
  <rect x="28" y="28" width="%d" height="%d" rx="18" fill="none" stroke="%s" stroke-opacity="0.65" stroke-width="3"/>
  <rect x="56" y="56" width="210" height="44" rx="22" fill="%s"/>
  <text x="161" y="85" font-family="Microsoft YaHei UI, sans-serif" font-size="20" font-weight="bold" fill="#18201c" text-anchor="middle">%s</text>
  <text x="%d" y="%d" font-family="Microsoft YaHei UI, sans-serif" font-size="%d" font-weight="900" fill="#ffffff" text-anchor="middle">%s</text>
  <text x="%d" y="%d" font-family="Microsoft YaHei UI, sans-serif" font-size="%d" font-weight="600" fill="%s" text-anchor="middle">%s</text>
  <rect x="%d" y="%d" width="220" height="58" rx="12" fill="#000000" fill-opacity="0.45" stroke="%s" stroke-width="2"/>
  <text x="%d" y="%d" font-family="Microsoft YaHei UI, sans-serif" font-size="28" font-weight="bold" fill="%s" text-anchor="middle">%s</text>
  <text x="%d" y="%d" font-family="Microsoft YaHei UI, sans-serif" font-size="16" fill="#d8e6de" fill-opacity="0.82" text-anchor="middle">%s</text>
</svg>`,
		w, h, w, h,
		h1, h2,
		w, h,
		(w*3)/4, h/3, minInt(w, h)/3, ac,
		w-56, h-56, ac,
		ac, html.EscapeString(badge),
		w/2, (h*58)/100, titleFont, html.EscapeString(title),
		w/2, (h*67)/100, subFont, ac, html.EscapeString(subtitle),
		(w-220)/2, (h*74)/100, ac,
		w/2, (h*74)/100+39, ac, html.EscapeString(epLabel),
		w/2, h-58, html.EscapeString(hint))
}

func buildPosterPNGDataURI(w, h int, c1, c2, accent color.RGBA, ep int) string {
	if w < 64 {
		w = 64
	}
	if h < 64 {
		h = 64
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	cx, cy := (w*2)/3, h/3
	maxR2 := float64((w*w + h*h) / 9)
	for y := 0; y < h; y++ {
		ty := float64(y) / float64(h)
		for x := 0; x < w; x++ {
			tx := float64(x) / float64(w)
			t := (tx*0.35 + ty*0.65)
			r := uint8(float64(c1.R)*(1-t) + float64(c2.R)*t)
			g := uint8(float64(c1.G)*(1-t) + float64(c2.G)*t)
			b := uint8(float64(c1.B)*(1-t) + float64(c2.B)*t)

			// Soft radial glow + border frame
			dx, dy := float64(x-cx), float64(y-cy)
			d2 := dx*dx + dy*dy
			if d2 < maxR2 {
				glow := (1.0 - d2/maxR2) * 0.28
				r = uint8(math.Min(255, float64(r)+float64(accent.R)*glow))
				g = uint8(math.Min(255, float64(g)+float64(accent.G)*glow))
				b = uint8(math.Min(255, float64(b)+float64(accent.B)*glow))
			}
			isBorder := x == 8 || x == w-9 || y == 8 || y == h-9 || (y >= (h*72)/100 && y <= (h*72)/100+3 && x > w/5 && x < (w*4)/5)
			if isBorder {
				img.SetRGBA(x, y, accent)
			} else {
				img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
			}
		}
	}
	// Encode episode bar ticks at bottom for distinct visual verification
	for i := 0; i < (ep%8)+1; i++ {
		bx := 20 + i*10
		for yy := h - 22; yy < h-14 && yy > 0; yy++ {
			for xx := bx; xx < bx+6 && xx < w-12; xx++ {
				img.SetRGBA(xx, yy, accent)
			}
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

// escapeExtendScriptString strictly escapes dynamic string parameters embedded inside ExtendScript/JS literals,
// escaping \, ", ', \r, \n, \t, \u2028, \u2029 and stripping all other control characters to block JSX code injection.
func escapeExtendScriptString(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 16)
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\'':
			b.WriteString(`\'`)
		case '\r':
			b.WriteString(`\r`)
		case '\n':
			b.WriteString(`\n`)
		case '\t':
			b.WriteString(`\t`)
		case '\u2028':
			b.WriteString(`\u2028`)
		case '\u2029':
			b.WriteString(`\u2029`)
		default:
			// Strictly forbid all remaining C0/DEL/C1 control characters
			if r < 0x20 || r == 0x7F || (r >= 0x80 && r <= 0x9F) {
				continue
			}
			b.WriteRune(r)
		}
	}
	return b.String()
}

// sanitizeExtendScriptComment ensures no newline, Unicode line separator, control char, or block comment delimiter
// can break out of a single-line // comment in generated .jsx scripts.
func sanitizeExtendScriptComment(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch r {
		case '\r', '\n', '\t', '\u2028', '\u2029':
			b.WriteByte(' ')
		default:
			if r < 0x20 || r == 0x7F || (r >= 0x80 && r <= 0x9F) {
				continue
			}
			b.WriteRune(r)
		}
	}
	cleaned := strings.ReplaceAll(b.String(), "*/", "* /")
	cleaned = strings.ReplaceAll(cleaned, "/*", "/ *")
	return strings.TrimSpace(cleaned)
}

// sanitizeJSXFilePrefix creates a path-safe filename prefix (blocking /, \, .., control chars, and invalid FS chars).
func sanitizeJSXFilePrefix(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 0x20 || r == 0x7F || (r >= 0x80 && r <= 0x9F) || r == '\u2028' || r == '\u2029' {
			continue
		}
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|', '\'':
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	clean := strings.TrimSpace(b.String())
	for strings.Contains(clean, "..") {
		clean = strings.ReplaceAll(clean, "..", "_")
	}
	clean = strings.Trim(clean, ". _")
	if clean == "" {
		return "huahua_cover"
	}
	return clean
}

func buildPhotoshopJSXScript(title, subtitle, badge, ratio string, w, h, epStart, epEnd int) string {
	safeCommentTitle := sanitizeExtendScriptComment(title)
	safeCommentRatio := sanitizeExtendScriptComment(ratio)
	safeFilePrefix := sanitizeJSXFilePrefix(title)
	return fmt.Sprintf(`// 花花工具箱 6.0 · Photoshop 剧集封面批量套版自动化脚本 (.jsx)
// 剧名: %s | 比例: %s (%dx%d) | 集数范围: 第%d集 - 第%d集
#target photoshop
app.bringToFront();

(function () {
    var dramaTitle     = "%s";
    var subTitle       = "%s";
    var badgeText      = "%s";
    var safeFilePrefix = "%s";
    var aspectRatio    = "%s";
    var epStart        = %d;
    var epEnd          = %d;
    var targetW        = %d;
    var targetH        = %d;

    var psdFile = File.openDialog("请选择花花剧集封面母版 PSD 文件", "PSD Files:*.psd");
    if (!psdFile) { return; }
    var outFolder = Folder.selectDialog("请选择批量封面 PNG 输出目录");
    if (!outFolder) { return; }

    var doc = app.open(psdFile);
    function setTextLayer(layerContainer, layerName, newText) {
        for (var i = 0; i < layerContainer.layers.length; i++) {
            var lyr = layerContainer.layers[i];
            if (lyr.typename === "LayerSet") {
                setTextLayer(lyr, layerName, newText);
            } else if (lyr.kind === LayerKind.TEXT && lyr.name === layerName) {
                lyr.textItem.contents = newText;
            }
        }
    }

    setTextLayer(doc, "剧名", dramaTitle);
    setTextLayer(doc, "副标题", subTitle);
    setTextLayer(doc, "角标", badgeText);

    var pngOpts = new ExportOptionsSaveForWeb();
    pngOpts.format = SaveDocumentType.PNG;
    pngOpts.PNG8 = false;

    for (var ep = epStart; ep <= epEnd; ep++) {
        var epStr = "第" + (ep < 10 ? "0" + ep : ep) + "集";
        setTextLayer(doc, "集数", epStr);
        var outFile = new File(outFolder.fsName + "/" + safeFilePrefix + "_" + epStr + ".png");
        doc.exportDocument(outFile, ExportType.SAVEFORWEB, pngOpts);
    }
    alert("花花工具箱批量套版完成：共导出 " + (epEnd - epStart + 1) + " 张剧集封面 (" + aspectRatio + ")！");
})();
`, safeCommentTitle, safeCommentRatio, w, h, epStart, epEnd,
		escapeExtendScriptString(title),
		escapeExtendScriptString(subtitle),
		escapeExtendScriptString(badge),
		escapeExtendScriptString(safeFilePrefix),
		escapeExtendScriptString(ratio),
		epStart, epEnd, w, h)
}

// --- Helpers & Persistence ---

func (s *Service) load() error {
	raw, err := os.ReadFile(s.stateFile)
	if err != nil {
		return err
	}
	var loaded persistentCreationState
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return err
	}
	if loaded.Characters != nil {
		s.data.Characters = loaded.Characters
	}
	if loaded.Voices != nil {
		s.data.Voices = loaded.Voices
	}
	if loaded.Syntheses != nil {
		s.data.Syntheses = loaded.Syntheses
	}
	return nil
}

func (s *Service) saveLocked() error {
	raw, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.stateFile + "." + randHex(4) + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.stateFile)
}

func cloneCreation[T any](v T) T {
	raw, _ := json.Marshal(v)
	var out T
	_ = json.Unmarshal(raw, &out)
	return out
}

func randHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func defaultStrC(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return strings.TrimSpace(v)
}

func containsAny(hay string, needles ...string) bool {
	for _, n := range needles {
		if strings.Contains(hay, n) {
			return true
		}
	}
	return false
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
