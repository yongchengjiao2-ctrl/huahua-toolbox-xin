package studio

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/editing"
)

var (
	ErrStudioForbidden = errors.New("权限不足：无权访问或修改其他成员的私有数据")
	ErrStudioNotFound  = errors.New("请求的记录或附件不存在")
	ErrStudioBadInput  = errors.New("请求参数不合法")
	ErrMediaInvalid    = errors.New("不支持的附件类型或文件头魔数校验未通过")
	ErrMediaTooLarge   = errors.New("附件大小超出 100MB 限制")
	ErrNASTraversal    = errors.New("非法共享文件路径：禁止越界或目录遍历访问")
	ErrMemoConflict    = errors.New("备忘录版本冲突：存在更新的修订版本，请刷新合并")
)

const MaxMemoAttachmentBytes int64 = 100 * 1024 * 1024

type Actor struct {
	UserID      string `json:"userId"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	IsAdmin     bool   `json:"isAdmin"`
}

// ============================================================================
// 1. Home Enhancements: SalaryTimerCard & Favorite Pinned Tools
// ============================================================================

type SalaryTimerConfig struct {
	UserID           string     `json:"userId"`
	Configured       bool       `json:"configured"`
	MonthlySalary    float64    `json:"monthlySalary"`
	WorkDays         float64    `json:"workDays"`
	DailyHours       float64    `json:"dailyHours"`
	StartMinute      int        `json:"startMinute"`      // e.g. 540 = 09:00
	EndMinute        int        `json:"endMinute"`        // e.g. 1110 = 18:30
	LunchStartMinute int        `json:"lunchStartMinute"` // 750 = 12:30
	LunchEndMinute   int        `json:"lunchEndMinute"`   // 840 = 14:00
	Day              string     `json:"day"`              // YYYY-MM-DD
	PausedAt         *time.Time `json:"pausedAt,omitempty"`
	PausedSeconds    float64    `json:"pausedSeconds"`
	ReminderEnabled  bool       `json:"reminderEnabled"`
	UpdatedAt        time.Time  `json:"updatedAt"`
}

type SalaryTimerView struct {
	Config           SalaryTimerConfig `json:"config"`
	PerSecond        float64           `json:"perSecond"`
	DailySalary      float64           `json:"dailySalary"`
	HourlySalary     float64           `json:"hourlySalary"`
	WorkedSeconds    float64           `json:"workedSeconds"`
	EarnedToday      float64           `json:"earnedToday"`
	RemainingSeconds float64           `json:"remainingSeconds"`
	StatusLabel      string            `json:"statusLabel"`
	ServerNow        time.Time         `json:"serverNow"`
}

func defaultSalaryConfig(userID string) *SalaryTimerConfig {
	return &SalaryTimerConfig{
		UserID:           userID,
		Configured:       true,
		MonthlySalary:    8800,
		WorkDays:         22,
		DailyHours:       8,
		StartMinute:      9 * 60,     // 09:00
		EndMinute:        18*60 + 30, // 18:30
		LunchStartMinute: 12*60 + 30, // 12:30
		LunchEndMinute:   14 * 60,    // 14:00
		Day:              time.Now().Format("2006-01-02"),
		ReminderEnabled:  true,
		UpdatedAt:        time.Now(),
	}
}

func timeOverlapSeconds(from, to, winStart, winEnd time.Time) float64 {
	start := maxTime(from, winStart)
	end := minTime(to, winEnd)
	if !end.After(start) {
		return 0
	}
	return end.Sub(start).Seconds()
}

// paidOverlapSeconds mirrors original SalaryTimerState.cs PaidOverlap exactly:
// computes payable seconds in [from, to] clipped to [workStart, workEnd] minus the lunch break overlap.
// This prevents double-deduction when a pause overlaps lunch (12:30-14:00), before-work, or after-work hours.
func paidOverlapSeconds(cfg *SalaryTimerConfig, from, to, refNow time.Time) float64 {
	if cfg == nil || !to.After(from) {
		return 0
	}
	dayStart := time.Date(refNow.Year(), refNow.Month(), refNow.Day(), 0, 0, 0, 0, refNow.Location())
	startAt := dayStart.Add(time.Duration(cfg.StartMinute) * time.Minute)
	endMin := cfg.EndMinute
	if endMin <= 0 {
		endMin = 1440
	}
	endAt := dayStart.Add(time.Duration(endMin) * time.Minute)

	first := maxTime(from, startAt)
	last := minTime(to, endAt)
	if !last.After(first) {
		return 0
	}

	lunchStartMin := cfg.LunchStartMinute
	lunchEndMin := cfg.LunchEndMinute
	if lunchStartMin <= 0 && lunchEndMin <= 0 {
		lunchStartMin = 12*60 + 30
		lunchEndMin = 14 * 60
	}
	total := last.Sub(first).Seconds()
	if lunchEndMin > lunchStartMin {
		lunchStart := dayStart.Add(time.Duration(lunchStartMin) * time.Minute)
		lunchEnd := dayStart.Add(time.Duration(lunchEndMin) * time.Minute)
		total -= timeOverlapSeconds(first, last, lunchStart, lunchEnd)
	}
	if total < 0 {
		return 0
	}
	return total
}

func toggleSalaryPauseAt(cfg *SalaryTimerConfig, now time.Time) {
	today := now.Format("2006-01-02")
	if cfg.Day != today {
		cfg.Day = today
		cfg.PausedSeconds = 0
		cfg.PausedAt = nil
	}
	if cfg.PausedAt != nil {
		// Only accumulate pause seconds that actually overlapped payable work hours!
		delta := paidOverlapSeconds(cfg, *cfg.PausedAt, now, now)
		if delta > 0 {
			cfg.PausedSeconds += delta
		}
		cfg.PausedAt = nil
	} else {
		nowCp := now
		cfg.PausedAt = &nowCp
	}
	cfg.UpdatedAt = now
}

func computeSalaryView(cfg *SalaryTimerConfig, now time.Time) SalaryTimerView {
	cp := *cfg
	today := now.Format("2006-01-02")
	if cp.Day != today {
		cp.Day = today
		cp.PausedSeconds = 0
		cp.PausedAt = nil
	}
	var perSec, daily, hourly float64
	if cp.Configured && cp.MonthlySalary > 0 && cp.WorkDays > 0 && cp.DailyHours > 0 {
		daily = cp.MonthlySalary / cp.WorkDays
		hourly = daily / cp.DailyHours
		perSec = hourly / 3600.0
	}

	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	startAt := dayStart.Add(time.Duration(cp.StartMinute) * time.Minute)
	endMin := cp.EndMinute
	if endMin <= 0 {
		endMin = 1440
	}
	endAt := dayStart.Add(time.Duration(endMin) * time.Minute)
	lunchStartMin := cp.LunchStartMinute
	lunchEndMin := cp.LunchEndMinute
	if lunchStartMin <= 0 && lunchEndMin <= 0 {
		lunchStartMin = 12*60 + 30
		lunchEndMin = 14 * 60
	}
	lunchStart := dayStart.Add(time.Duration(lunchStartMin) * time.Minute)
	lunchEnd := dayStart.Add(time.Duration(lunchEndMin) * time.Minute)

	var worked float64
	if cp.Configured && now.After(startAt) {
		pauseTotal := cp.PausedSeconds
		if cp.PausedAt != nil && now.After(*cp.PausedAt) {
			pauseTotal += paidOverlapSeconds(&cp, *cp.PausedAt, now, now)
		}
		worked = paidOverlapSeconds(&cp, startAt, now, now) - pauseTotal
		if worked < 0 {
			worked = 0
		}
	}

	var rem float64
	if now.Before(endAt) {
		rem = endAt.Sub(now).Seconds()
	}

	status := "秒薪计时器"
	if cp.Configured {
		switch {
		case cp.PausedAt != nil:
			status = "休息中"
		case now.Before(startAt):
			status = "等待上班"
		case !now.Before(endAt):
			status = "今日已下班"
		case lunchEndMin > lunchStartMin && !now.Before(lunchStart) && now.Before(lunchEnd):
			status = "午休中 · 14:00继续"
		default:
			status = "工作中"
		}
	}

	return SalaryTimerView{
		Config:           cp,
		PerSecond:        perSec,
		DailySalary:      daily,
		HourlySalary:     hourly,
		WorkedSeconds:    math.Floor(worked),
		EarnedToday:      worked * perSec,
		RemainingSeconds: math.Floor(rem),
		StatusLabel:      status,
		ServerNow:        now,
	}
}

// ============================================================================
// 2. Daily Work Tasks (今日工作任务 · DESIGN.md 5.5.83)
// ============================================================================

type DailyWorkTask struct {
	ID                  string     `json:"id"`
	Date                string     `json:"date"` // YYYY-MM-DD
	AssigneeID          string     `json:"assigneeId"`
	AssigneeName        string     `json:"assigneeName"`
	Title               string     `json:"title"`
	Detail              string     `json:"detail"`
	DramaName           string     `json:"dramaName,omitempty"`
	Priority            string     `json:"priority"`               // normal | high | urgent
	Phase               string     `json:"phase,omitempty"`        // morning | afternoon | asset
	ScheduleTime        string     `json:"scheduleTime,omitempty"` // e.g. 09:00-12:00
	ResultText          string     `json:"resultText,omitempty"`
	Episodes            string     `json:"episodes,omitempty"`
	CheckedAt           *time.Time `json:"checkedAt,omitempty"`
	MorningSubmittedAt  *time.Time `json:"morningSubmittedAt,omitempty"`
	AfternoonVerifiedAt *time.Time `json:"afternoonVerifiedAt,omitempty"`
	VerifiedBy          string     `json:"verifiedBy,omitempty"`
	AssetSubmittedAt    *time.Time `json:"assetSubmittedAt,omitempty"`
	AssetConfirmNote    string     `json:"assetConfirmNote,omitempty"`
	ReceiptAcked        bool       `json:"receiptAcked,omitempty"`
	ReceiptAckedBy      string     `json:"receiptAckedBy,omitempty"`
	ReceiptAckedAt      *time.Time `json:"receiptAckedAt,omitempty"`
	Revision            int        `json:"revision,omitempty"`
	Approved            bool       `json:"approved"`
	StatusLabel         string     `json:"statusLabel"`
	UpdatedAt           time.Time  `json:"updatedAt"`
}

type DailyWorkTemplateItem struct {
	ID           string `json:"id"`
	RoleType     string `json:"roleType"`     // animator | asset | custom
	Phase        string `json:"phase"`        // morning | afternoon | asset
	ScheduleTime string `json:"scheduleTime"` // e.g. 09:00-12:00
	Title        string `json:"title"`
	Detail       string `json:"detail,omitempty"`
}

type DailyWorkReceipt struct {
	ID          string     `json:"id"`
	Date        string     `json:"date"`
	UserID      string     `json:"userId"`
	UserName    string     `json:"userName"`
	Phase       string     `json:"phase"` // morning | afternoon | asset
	ResultText  string     `json:"resultText"`
	Episodes    string     `json:"episodes,omitempty"`
	SubmittedAt time.Time  `json:"submittedAt"`
	ReadByAdmin bool       `json:"readByAdmin"`
	ReadByID    string     `json:"readById,omitempty"`
	ReadByName  string     `json:"readByName,omitempty"`
	ReadAt      *time.Time `json:"readAt,omitempty"`
}

type LeaveReminderConfig struct {
	UserID        string    `json:"userId"`
	Enabled       bool      `json:"enabled"`
	EndMinute     int       `json:"endMinute"`    // e.g. 1110 = 18:30
	LeadMinutes   int       `json:"leadMinutes"`  // default 5
	AutoShutdown  bool      `json:"autoShutdown"` // MUST default false until user explicitly enables
	FollowSalary  bool      `json:"followSalary"`
	SoundEnabled  bool      `json:"soundEnabled"`
	SnoozeMinutes int       `json:"snoozeMinutes"` // default 10
	UpdatedAt     time.Time `json:"updatedAt"`
}

func (t *DailyWorkTask) recomputeStatus() {
	hasValidSubmit := t.MorningSubmittedAt != nil || t.AfternoonVerifiedAt != nil || t.AssetSubmittedAt != nil
	t.Approved = hasValidSubmit
	switch {
	case t.AfternoonVerifiedAt != nil && t.AssetSubmittedAt != nil:
		t.StatusLabel = "已通过 · 资产已交付"
	case t.AfternoonVerifiedAt != nil:
		t.StatusLabel = "已通过"
	case t.AssetSubmittedAt != nil:
		t.StatusLabel = "已通过 · 资产已提交"
	case t.MorningSubmittedAt != nil:
		t.StatusLabel = "已通过 · 上午已提交"
	case t.CheckedAt != nil:
		t.StatusLabel = "已勾选 · 待阶段提交"
	default:
		t.StatusLabel = "排期进行中"
	}
}

// ============================================================================
// 3. Drama Collaboration Registry (剧集协作台账)
// ============================================================================

type DramaRegistryItem struct {
	OwnerUserID       string    `json:"ownerUserId,omitempty"`
	ID                string    `json:"id"`
	Title             string    `json:"title"`
	Season            int       `json:"season"`
	TotalEpisodes     int       `json:"totalEpisodes"`
	DeliveredEpisodes int       `json:"deliveredEpisodes"`
	AssetArtist       string    `json:"assetArtist"`
	Animator          string    `json:"animator"`
	Reviewer          string    `json:"reviewer"`
	Stage             string    `json:"stage"` // pending | roughcut | review | completed
	StageLabel        string    `json:"stageLabel"`
	DueDate           string    `json:"dueDate"` // YYYY-MM-DD
	IsOverdue         bool      `json:"isOverdue"`
	ShareLink         string    `json:"shareLink,omitempty"`
	SourceURL         string    `json:"sourceUrl,omitempty"`
	Notes             string    `json:"notes"`
	CreatedBy         string    `json:"createdBy"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

func stageLabelOf(stage string) string {
	switch stage {
	case "roughcut":
		return "粗剪中"
	case "review":
		return "审片中"
	case "completed":
		return "已成片"
	default:
		return "待制作"
	}
}

func normalizeStage(stage string) string {
	switch strings.ToLower(strings.TrimSpace(stage)) {
	case "roughcut", "粗剪中":
		return "roughcut"
	case "review", "审片中":
		return "review"
	case "completed", "已成片":
		return "completed"
	default:
		return "pending"
	}
}

// ============================================================================
// 4. Review Workspace (审片工作台 · Frame-Accurate Annotations)
// ============================================================================

type ReviewAnnotation struct {
	ID           string    `json:"id"`
	TimestampMs  int64     `json:"timestampMs"`
	FrameNumber  int64     `json:"frameNumber"`
	Timecode     string    `json:"timecode"`
	Category     string    `json:"category"`
	Content      string    `json:"content"`
	PinX         *float64  `json:"pinX,omitempty"`
	PinY         *float64  `json:"pinY,omitempty"`
	AuthorID     string    `json:"authorId"`
	AuthorName   string    `json:"authorName"`
	Status       string    `json:"status"` // pending_fix | fixed | approved
	StatusLabel  string    `json:"statusLabel"`
	RevisionNote string    `json:"revisionNote,omitempty"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

type ReviewSnapshot struct {
	ID          string    `json:"id"`
	TimestampMs int64     `json:"timestampMs"`
	Timecode    string    `json:"timecode"`
	FileID      string    `json:"fileId"`
	URL         string    `json:"url"`
	LocalPath   string    `json:"localPath,omitempty"`
	Note        string    `json:"note,omitempty"`
	AuthorName  string    `json:"authorName,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
}

type ReviewSession struct {
	ID                string              `json:"id"`
	OwnerUserID       string              `json:"ownerUserId"`
	TeamMemberIDs     []string            `json:"teamMemberIds,omitempty"`
	DramaTitle        string              `json:"dramaTitle"`
	EpisodeLabel      string              `json:"episodeLabel"`
	VideoPath         string              `json:"videoPath"`
	LocalFolderPath   string              `json:"localFolderPath,omitempty"`
	FeishuScriptURL   string              `json:"feishuScriptUrl,omitempty"`
	FeishuFeedbackURL string              `json:"feishuFeedbackUrl,omitempty"`
	ScriptText        string              `json:"scriptText,omitempty"`
	ReviewDocText     string              `json:"reviewDocText,omitempty"`
	MediaURL          string              `json:"mediaUrl,omitempty"`
	SharedMediaFile   string              `json:"sharedMediaFile,omitempty"`
	FPS               int                 `json:"fps"`
	Annotations       []*ReviewAnnotation `json:"annotations"`
	Snapshots         []*ReviewSnapshot   `json:"snapshots,omitempty"`
	CreatedAt         time.Time           `json:"createdAt"`
	UpdatedAt         time.Time           `json:"updatedAt"`
}

const MaxReviewVideoBytes int64 = 2 * 1024 * 1024 * 1024 // 2 GiB safety limit

var (
	validReviewSessionIDPattern = regexp.MustCompile(`^rev_[a-zA-Z0-9_-]{1,48}$`)
	reviewVideoMIME             = map[string]string{
		".mp4":  "video/mp4",
		".m4v":  "video/mp4",
		".webm": "video/webm",
		".mov":  "video/quicktime",
		".mkv":  "video/x-matroska",
		".avi":  "video/x-msvideo",
		".flv":  "video/x-flv",
		".wmv":  "video/x-ms-wmv",
		".ts":   "video/mp2t",
		".m2ts": "video/mp2t",
	}
)

func annotationStatusLabel(st string) string {
	switch st {
	case "fixed":
		return "已返修"
	case "approved":
		return "核验通过"
	default:
		return "待修改"
	}
}

func formatFrameTimecode(ms int64, fps int) (int64, string) {
	if ms < 0 {
		ms = 0
	}
	if fps <= 0 {
		fps = 30
	}
	frame := int64(math.Round(float64(ms) * float64(fps) / 1000.0))
	totalSec := ms / 1000
	remMs := ms % 1000
	hh := totalSec / 3600
	mm := (totalSec % 3600) / 60
	ss := totalSec % 60
	return frame, fmt.Sprintf("%02d:%02d:%02d.%03d (F%d)", hh, mm, ss, remMs, frame)
}

// ============================================================================
// Studio Service Core
// ============================================================================

type Config struct {
	DataDir string
	Mode    string
	Sandbox *editing.SandboxResolver
}

type persistentStudioState struct {
	SalaryConfigs        map[string]*SalaryTimerConfig      `json:"salaryConfigs"`
	Favorites            map[string][]string                `json:"favorites"`
	Memos                map[string]*MemoItem               `json:"memos"`
	MemoMedia            map[string]*MemoAttachment         `json:"memoMedia"`
	Dramas               map[string]*DramaEntry             `json:"dramas"`
	DailyTasks           map[string]*DailyWorkTask          `json:"dailyTasks"`
	DailyTemplates       map[string][]DailyWorkTemplateItem `json:"dailyTemplates,omitempty"`
	DailyReceipts        map[string]*DailyWorkReceipt       `json:"dailyReceipts,omitempty"`
	RegistryItems        map[string]*DramaRegistryItem      `json:"registryItems"`
	ReviewSessions       map[string]*ReviewSession          `json:"reviewSessions"`
	UserPreferences      map[string]*UserPreferences        `json:"userPreferences,omitempty"`
	Announcement         *SystemAnnouncement                `json:"announcement,omitempty"`
	CostEntries          map[string]*CostLedgerEntry        `json:"costEntries,omitempty"`
	CostScanState        *CostScanSummary                   `json:"costScanState,omitempty"`
	BugReports           map[string]*BugReport              `json:"bugReports,omitempty"`
	BugMedia             map[string]*BugScreenshot          `json:"bugMedia,omitempty"`
	NASConfig            *NASRemoteConfig                   `json:"nasConfig,omitempty"`
	NASMounts            []*NASMountRoot                    `json:"nasMounts,omitempty"`
	LeaveReminderConfigs map[string]*LeaveReminderConfig    `json:"leaveReminderConfigs,omitempty"`
	V65SeedsPurged       bool                               `json:"v65SeedsPurged,omitempty"`
}

type Service struct {
	mu             sync.RWMutex
	mode           string
	stateDir       string
	mediaDir       string
	bugMediaDir    string
	reviewMediaDir string
	nasRootDir     string
	stateFile      string
	sandbox        *editing.SandboxResolver
	data           persistentStudioState
}

func NewService(cfg Config) (*Service, error) {
	mode := strings.ToLower(strings.TrimSpace(cfg.Mode))
	if mode != "server" {
		mode = "local"
	}
	stateDir := filepath.Join(cfg.DataDir, "studio_v6")
	mediaDir := filepath.Join(stateDir, "memo_media")
	bugMediaDir := filepath.Join(stateDir, "bug_media")
	reviewMediaDir := filepath.Join(stateDir, "review_media")
	nasRootDir := filepath.Join(cfg.DataDir, "nas_shared")
	for _, d := range []string{mediaDir, bugMediaDir, reviewMediaDir, nasRootDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}
	sb := cfg.Sandbox
	if sb == nil {
		var err error
		sb, err = editing.NewSandboxResolver(cfg.DataDir, mode)
		if err != nil {
			return nil, err
		}
	}

	s := &Service{
		mode:           mode,
		stateDir:       stateDir,
		mediaDir:       mediaDir,
		bugMediaDir:    bugMediaDir,
		reviewMediaDir: reviewMediaDir,
		nasRootDir:     nasRootDir,
		stateFile:      filepath.Join(stateDir, "studio_state.json"),
		sandbox:        sb,
		data: persistentStudioState{
			SalaryConfigs:        make(map[string]*SalaryTimerConfig),
			Favorites:            make(map[string][]string),
			Memos:                make(map[string]*MemoItem),
			MemoMedia:            make(map[string]*MemoAttachment),
			Dramas:               make(map[string]*DramaEntry),
			DailyTasks:           make(map[string]*DailyWorkTask),
			DailyTemplates:       make(map[string][]DailyWorkTemplateItem),
			DailyReceipts:        make(map[string]*DailyWorkReceipt),
			RegistryItems:        make(map[string]*DramaRegistryItem),
			ReviewSessions:       make(map[string]*ReviewSession),
			UserPreferences:      make(map[string]*UserPreferences),
			CostEntries:          make(map[string]*CostLedgerEntry),
			BugReports:           make(map[string]*BugReport),
			BugMedia:             make(map[string]*BugScreenshot),
			LeaveReminderConfigs: make(map[string]*LeaveReminderConfig),
		},
	}
	_ = s.load()
	s.seedDefaultsIfEmpty()
	s.seedM8DefaultsIfEmpty()
	s.purgeLegacySeedDataIfNeeded()
	return s, nil
}

func (s *Service) purgeLegacySeedDataIfNeeded() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.data.V65SeedsPurged {
		return
	}
	delete(s.data.Memos, "memo_seed_team")
	delete(s.data.Memos, "memo_seed_priv")
	delete(s.data.DailyTasks, "dw_seed_1")
	delete(s.data.RegistryItems, "reg_seed_1")
	delete(s.data.RegistryItems, "reg_seed_2")
	delete(s.data.ReviewSessions, "rev_seed_ep01")
	for uid, favs := range s.data.Favorites {
		if len(favs) == 6 && favs[0] == "yingce-collab-canvas" && favs[1] == "huahua-edit" && favs[5] == "tts-studio" {
			s.data.Favorites[uid] = []string{}
		}
	}
	s.data.V65SeedsPurged = true
	_ = s.saveLocked()
}

func (s *Service) checkPersonalAccess(actor Actor, targetUserID string) (string, error) {
	uid := strings.TrimSpace(actor.UserID)
	if uid == "" {
		if s.mode == "server" {
			return "", ErrStudioForbidden
		}
		uid = "local-admin"
	}
	reqTarget := strings.TrimSpace(targetUserID)
	if reqTarget != "" && reqTarget != uid {
		if s.mode == "server" {
			return "", ErrStudioForbidden
		}
		uid = reqTarget
	}
	return uid, nil
}

// --- Home: Salary Timer & Favorites ---

func (s *Service) GetHomeState(actor Actor, targetUserID string) (SalaryTimerView, []string, error) {
	uid, err := s.checkPersonalAccess(actor, targetUserID)
	if err != nil {
		return SalaryTimerView{}, nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	cfg, ok := s.data.SalaryConfigs[uid]
	if !ok {
		cfg = defaultSalaryConfig(uid)
		s.data.SalaryConfigs[uid] = cfg
		_ = s.saveLocked()
	}
	favs, ok := s.data.Favorites[uid]
	if !ok {
		favs = []string{}
		s.data.Favorites[uid] = favs
		_ = s.saveLocked()
	}
	cpFav := append([]string(nil), favs...)
	return computeSalaryView(cfg, time.Now()), cpFav, nil
}

type UpdateSalaryRequest struct {
	TargetUserID    string  `json:"userId,omitempty"`
	MonthlySalary   float64 `json:"monthlySalary"`
	WorkDays        float64 `json:"workDays"`
	DailyHours      float64 `json:"dailyHours"`
	StartMinute     int     `json:"startMinute"`
	EndMinute       int     `json:"endMinute"`
	ReminderEnabled bool    `json:"reminderEnabled"`
}

func (s *Service) UpdateSalaryConfig(actor Actor, req UpdateSalaryRequest) (SalaryTimerView, error) {
	uid, err := s.checkPersonalAccess(actor, req.TargetUserID)
	if err != nil {
		return SalaryTimerView{}, err
	}
	if req.MonthlySalary <= 0 || req.WorkDays <= 0 || req.WorkDays > 31 || req.DailyHours <= 0 || req.DailyHours > 24 {
		return SalaryTimerView{}, fmt.Errorf("%w: 请填写有效的月薪、每月上班天数(1~31)与日计薪小时数(1~24)", ErrStudioBadInput)
	}
	startMin := req.StartMinute
	endMin := req.EndMinute
	if endMin == 0 {
		endMin = 1440
	}
	if startMin < 0 || startMin >= 1440 || endMin <= startMin || endMin > 1440 {
		return SalaryTimerView{}, fmt.Errorf("%w: 下班时间必须晚于上班时间", ErrStudioBadInput)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	cfg := &SalaryTimerConfig{
		UserID:           uid,
		Configured:       true,
		MonthlySalary:    req.MonthlySalary,
		WorkDays:         req.WorkDays,
		DailyHours:       req.DailyHours,
		StartMinute:      startMin,
		EndMinute:        endMin,
		LunchStartMinute: 12*60 + 30,
		LunchEndMinute:   14 * 60,
		Day:              now.Format("2006-01-02"),
		ReminderEnabled:  req.ReminderEnabled,
		UpdatedAt:        now,
	}
	s.data.SalaryConfigs[uid] = cfg
	_ = s.saveLocked()
	return computeSalaryView(cfg, now), nil
}

func (s *Service) ToggleSalaryPause(actor Actor, targetUserID string) (SalaryTimerView, error) {
	uid, err := s.checkPersonalAccess(actor, targetUserID)
	if err != nil {
		return SalaryTimerView{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg, ok := s.data.SalaryConfigs[uid]
	if !ok {
		cfg = defaultSalaryConfig(uid)
		s.data.SalaryConfigs[uid] = cfg
	}
	now := time.Now()
	toggleSalaryPauseAt(cfg, now)
	_ = s.saveLocked()
	return computeSalaryView(cfg, now), nil
}

func (s *Service) ToggleFavoriteTool(actor Actor, targetUserID, toolID string) ([]string, error) {
	uid, err := s.checkPersonalAccess(actor, targetUserID)
	if err != nil {
		return nil, err
	}
	tid := strings.TrimSpace(toolID)
	if tid == "" {
		return nil, ErrStudioBadInput
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.data.Favorites[uid]
	idx := -1
	for i, v := range cur {
		if v == tid {
			idx = i
			break
		}
	}
	if idx >= 0 {
		cur = append(cur[:idx], cur[idx+1:]...)
	} else {
		cur = append(cur, tid)
	}
	s.data.Favorites[uid] = cur
	_ = s.saveLocked()
	return append([]string(nil), cur...), nil
}

// --- Daily Work (5.5.83) ---

func (s *Service) ListDailyWork(actor Actor, dateFilter, assigneeFilter string) ([]*DailyWorkTask, error) {
	if s.mode == "server" && strings.TrimSpace(actor.UserID) == "" {
		return nil, ErrStudioForbidden
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var list []*DailyWorkTask
	for _, t := range s.data.DailyTasks {
		if s.mode == "server" && !actor.IsAdmin && t.AssigneeID != actor.UserID {
			continue
		}
		if dateFilter != "" && t.Date != dateFilter {
			continue
		}
		if assigneeFilter != "" && t.AssigneeID != assigneeFilter && t.AssigneeName != assigneeFilter {
			continue
		}
		cp := cloneJSON(t)
		cp.recomputeStatus()
		list = append(list, cp)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Date != list[j].Date {
			return list[i].Date > list[j].Date
		}
		return list[i].UpdatedAt.After(list[j].UpdatedAt)
	})
	return list, nil
}

type UpsertDailyTaskRequest struct {
	ID           string `json:"id,omitempty"`
	Date         string `json:"date"`
	AssigneeID   string `json:"assigneeId"`
	AssigneeName string `json:"assigneeName"`
	Title        string `json:"title"`
	Detail       string `json:"detail"`
	DramaName    string `json:"dramaName"`
	Priority     string `json:"priority"`
	Phase        string `json:"phase,omitempty"`
	ScheduleTime string `json:"scheduleTime,omitempty"`
}

func (s *Service) UpsertDailyTask(actor Actor, req UpsertDailyTaskRequest) (*DailyWorkTask, error) {
	title := strings.TrimSpace(req.Title)
	if title == "" {
		return nil, fmt.Errorf("%w: 任务标题不能为空", ErrStudioBadInput)
	}
	dateStr := strings.TrimSpace(req.Date)
	if dateStr == "" {
		dateStr = time.Now().Format("2006-01-02")
	}
	assigneeID := strings.TrimSpace(req.AssigneeID)
	if assigneeID == "" {
		assigneeID = actor.UserID
	}
	assigneeName := strings.TrimSpace(req.AssigneeName)
	if assigneeName == "" {
		assigneeName = defaultStr(actor.DisplayName, assigneeID)
	}

	// Server mode RBAC: regular members can only create/modify their own tasks!
	if s.mode == "server" && !actor.IsAdmin && assigneeID != actor.UserID {
		return nil, ErrStudioForbidden
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()

	if strings.TrimSpace(req.ID) != "" {
		existing, ok := s.data.DailyTasks[req.ID]
		if !ok {
			return nil, ErrStudioNotFound
		}
		if s.mode == "server" && !actor.IsAdmin && existing.AssigneeID != actor.UserID {
			return nil, ErrStudioForbidden
		}
		existing.Title = title
		existing.Detail = strings.TrimSpace(req.Detail)
		existing.DramaName = strings.TrimSpace(req.DramaName)
		existing.Date = dateStr
		if actor.IsAdmin {
			existing.AssigneeID = assigneeID
			existing.AssigneeName = assigneeName
		}
		if req.Priority != "" {
			existing.Priority = req.Priority
		}
		if strings.TrimSpace(req.Phase) != "" {
			existing.Phase = strings.TrimSpace(req.Phase)
		}
		if strings.TrimSpace(req.ScheduleTime) != "" {
			existing.ScheduleTime = strings.TrimSpace(req.ScheduleTime)
		}
		existing.Revision++
		existing.UpdatedAt = now
		existing.recomputeStatus()
		_ = s.saveLocked()
		return cloneJSON(existing), nil
	}

	prio := strings.TrimSpace(req.Priority)
	if prio == "" {
		prio = "normal"
	}
	task := &DailyWorkTask{
		ID:           "dw_" + randHex(8),
		Date:         dateStr,
		AssigneeID:   assigneeID,
		AssigneeName: assigneeName,
		Title:        title,
		Detail:       strings.TrimSpace(req.Detail),
		DramaName:    strings.TrimSpace(req.DramaName),
		Priority:     prio,
		Phase:        defaultStr(req.Phase, "morning"),
		ScheduleTime: strings.TrimSpace(req.ScheduleTime),
		Revision:     1,
		UpdatedAt:    now,
	}
	task.recomputeStatus()
	s.data.DailyTasks[task.ID] = task
	_ = s.saveLocked()
	return cloneJSON(task), nil
}

// RecordDailyStage records one of the 4 independent timestamps:
// "check" (勾选), "morning_submit" (上午提交), "afternoon_verify" (下午核对通过), "asset_submit" (资产提交).
func (s *Service) RecordDailyStage(actor Actor, taskID, stage, note string) (*DailyWorkTask, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	task, ok := s.data.DailyTasks[strings.TrimSpace(taskID)]
	if !ok {
		return nil, ErrStudioNotFound
	}
	now := time.Now()
	st := strings.ToLower(strings.TrimSpace(stage))

	if s.mode == "server" {
		if strings.TrimSpace(actor.UserID) == "" {
			return nil, ErrStudioForbidden
		}
		// Fixed inverted RBAC bug:
		// Both the task owner (regular employee) AND group lead/admin can record their own/team task stages
		// (check, morning_submit, afternoon_verify, asset_submit), while any other non-admin colleague is strictly 403 Forbidden.
		// Admin-only oversight receipt acknowledgement is enforced separately in AckDailyReceipt.
		if !actor.IsAdmin && task.AssigneeID != actor.UserID {
			return nil, fmt.Errorf("%w: 仅任务本人或管理员/组长可操作该排期阶段", ErrStudioForbidden)
		}
	}

	switch st {
	case "check":
		if task.CheckedAt != nil {
			task.CheckedAt = nil
		} else {
			task.CheckedAt = &now
		}
	case "morning_submit":
		if task.CheckedAt == nil {
			task.CheckedAt = &now
		}
		task.MorningSubmittedAt = &now
	case "afternoon_verify":
		if task.CheckedAt == nil {
			task.CheckedAt = &now
		}
		task.AfternoonVerifiedAt = &now
		task.VerifiedBy = defaultStr(actor.DisplayName, actor.UserID)
	case "asset_submit":
		if task.CheckedAt == nil {
			task.CheckedAt = &now
		}
		task.AssetSubmittedAt = &now
		if strings.TrimSpace(note) != "" {
			task.AssetConfirmNote = strings.TrimSpace(note)
		}
	default:
		return nil, fmt.Errorf("%w: 未知阶段动作 %s", ErrStudioBadInput, stage)
	}

	task.UpdatedAt = now
	task.recomputeStatus()
	_ = s.saveLocked()
	return cloneJSON(task), nil
}

// --- Drama Registry (剧集协作台账) ---

func (s *DramaScope) ListDramaRegistry(stageFilter string, overdueOnly bool) []*DramaRegistryItem {
	s.mu.RLock()
	defer s.mu.RUnlock()
	today := time.Now().Format("2006-01-02")
	var out []*DramaRegistryItem
	for _, item := range s.data.RegistryItems {
		if item == nil || !s.owns(item.OwnerUserID) {
			continue
		}
		cp := cloneJSON(item)
		cp.Stage = normalizeStage(cp.Stage)
		cp.StageLabel = stageLabelOf(cp.Stage)
		cp.IsOverdue = cp.DueDate != "" && cp.DueDate < today && cp.Stage != "completed"
		if stageFilter != "" && stageFilter != "all" && cp.Stage != stageFilter {
			continue
		}
		if overdueOnly && !cp.IsOverdue {
			continue
		}
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IsOverdue != out[j].IsOverdue {
			return out[i].IsOverdue
		}
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out
}

func (s *Service) UpsertDramaRegistry(actor Actor, req DramaRegistryItem) (*DramaRegistryItem, error) {
	if strings.TrimSpace(actor.UserID) == "" {
		return nil, ErrStudioNotFound
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		return nil, fmt.Errorf("%w: 剧集名称不能为空", ErrStudioBadInput)
	}
	if req.Season <= 0 {
		req.Season = 1
	}
	if req.TotalEpisodes <= 0 {
		req.TotalEpisodes = 60
	}
	if req.DeliveredEpisodes < 0 {
		req.DeliveredEpisodes = 0
	}
	if req.DeliveredEpisodes > req.TotalEpisodes {
		req.DeliveredEpisodes = req.TotalEpisodes
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	today := now.Format("2006-01-02")

	var item *DramaRegistryItem
	if strings.TrimSpace(req.ID) != "" {
		existing, ok := s.data.RegistryItems[req.ID]
		if !ok || existing == nil || !s.Reports(actor.UserID).owns(existing.OwnerUserID) {
			return nil, ErrStudioNotFound
		}
		item = existing
	} else {
		item = &DramaRegistryItem{OwnerUserID: strings.TrimSpace(actor.UserID),
			ID:        "reg_" + randHex(8),
			CreatedBy: defaultStr(actor.DisplayName, actor.UserID),
		}
		s.data.RegistryItems[item.ID] = item
	}

	item.Title = title
	item.Season = req.Season
	item.TotalEpisodes = req.TotalEpisodes
	item.DeliveredEpisodes = req.DeliveredEpisodes
	item.AssetArtist = defaultStr(req.AssetArtist, "待指派")
	item.Animator = defaultStr(req.Animator, "待指派")
	item.Reviewer = defaultStr(req.Reviewer, "待指派")
	item.Stage = normalizeStage(req.Stage)
	item.StageLabel = stageLabelOf(item.Stage)
	item.DueDate = strings.TrimSpace(req.DueDate)
	if sl := strings.TrimSpace(req.ShareLink); sl != "" {
		item.ShareLink = sl
	} else if su := strings.TrimSpace(req.SourceURL); su != "" {
		item.ShareLink = su
	}
	if su := strings.TrimSpace(req.SourceURL); su != "" {
		item.SourceURL = su
	} else if sl := strings.TrimSpace(req.ShareLink); sl != "" {
		item.SourceURL = sl
	}
	item.Notes = strings.TrimSpace(req.Notes)
	item.IsOverdue = item.DueDate != "" && item.DueDate < today && item.Stage != "completed"
	item.UpdatedAt = now
	_ = s.saveLocked()
	return cloneJSON(item), nil
}

// isSyntheticDemoDramaEntry identifies legacy initial seed records (hongguo.demo) so user-facing UIs never display fake metrics.
func isSyntheticDemoDramaEntry(d *DramaEntry) bool {
	if d == nil {
		return false
	}
	if strings.Contains(strings.ToLower(d.ShareLink), "hongguo.demo") {
		return true
	}
	if d.Title == "开局捡了把噬魂刀" && d.ShareLink == "" && d.SourcePlatform == "" && d.LastFetchedAt == nil {
		return true
	}
	return false
}

func (s *DramaScope) ListDramaMetricsExcludingDemo(groupFilter string, showUnverifiedPlayCount bool) []*DramaEntry {
	all := s.ListDramaMetrics(groupFilter, showUnverifiedPlayCount)
	out := make([]*DramaEntry, 0, len(all))
	for _, d := range all {
		if isSyntheticDemoDramaEntry(d) {
			continue
		}
		out = append(out, d)
	}
	return out
}

func (s *DramaScope) DeleteDramaMetrics(id, title string, season int) (int, error) {
	cleanID := strings.TrimSpace(id)
	cleanTitle := strings.TrimSpace(title)
	if cleanID == "" && cleanTitle == "" {
		return 0, fmt.Errorf("%w: 请提供要删除的剧集监测标识或剧名", ErrStudioBadInput)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	deleted := 0
	for k, d := range s.data.Dramas {
		if d == nil || !s.owns(d.OwnerUserID) {
			continue
		}
		if d == nil {
			continue
		}
		matchID := cleanID != "" && (strings.EqualFold(k, cleanID) || strings.EqualFold(d.ID, cleanID) || strings.EqualFold(d.Key, cleanID))
		matchTitle := cleanTitle != "" && strings.EqualFold(strings.TrimSpace(d.Title), cleanTitle) && (season <= 0 || d.Season == season)
		if matchID || matchTitle {
			delete(s.data.Dramas, k)
			deleted++
		}
	}
	if deleted > 0 {
		_ = s.saveLocked()
	}
	return deleted, nil
}

func (s *DramaScope) DeleteDramaRegistry(id, title string, season int, deleteMetrics bool) (int, int, error) {
	cleanID := strings.TrimSpace(id)
	cleanTitle := strings.TrimSpace(title)
	if cleanID == "" && cleanTitle == "" {
		return 0, 0, fmt.Errorf("%w: 请提供要删除的剧集台账 ID 或剧名", ErrStudioBadInput)
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	deletedReg := 0
	var matchedTitles []struct {
		title  string
		season int
	}
	if cleanTitle != "" {
		matchedTitles = append(matchedTitles, struct {
			title  string
			season int
		}{title: cleanTitle, season: season})
	}

	for k, item := range s.data.RegistryItems {
		if item == nil || !s.owns(item.OwnerUserID) {
			continue
		}
		if item == nil {
			continue
		}
		byID := cleanID != "" && (k == cleanID || item.ID == cleanID)
		byTitle := cleanID == "" && cleanTitle != "" && strings.EqualFold(strings.TrimSpace(item.Title), cleanTitle) && (season <= 0 || item.Season == season)
		if byID || byTitle {
			matchedTitles = append(matchedTitles, struct {
				title  string
				season int
			}{title: strings.TrimSpace(item.Title), season: item.Season})
			delete(s.data.RegistryItems, k)
			deletedReg++
		}
	}

	deletedMetrics := 0
	if deleteMetrics && len(matchedTitles) > 0 {
		for mk, md := range s.data.Dramas {
			if md == nil || !s.owns(md.OwnerUserID) {
				continue
			}
			if md == nil {
				continue
			}
			for _, mt := range matchedTitles {
				if mt.title != "" && strings.EqualFold(strings.TrimSpace(md.Title), mt.title) && (mt.season <= 0 || md.Season == mt.season) {
					delete(s.data.Dramas, mk)
					deletedMetrics++
					break
				}
			}
		}
	}

	if deletedReg == 0 && deletedMetrics == 0 {
		return 0, 0, ErrStudioNotFound
	}
	_ = s.saveLocked()
	return deletedReg, deletedMetrics, nil
}

// --- Review Workspace (审片工作台) ---

func canAccessReviewSession(mode string, actor Actor, sess *ReviewSession) bool {
	if sess == nil {
		return false
	}
	if mode != "server" {
		return true
	}
	uid := strings.TrimSpace(actor.UserID)
	if uid == "" {
		// Unauthenticated callers MUST NEVER access review sessions or video streams in server mode.
		return false
	}
	if actor.IsAdmin || sess.OwnerUserID == uid {
		return true
	}
	if len(sess.TeamMemberIDs) == 0 {
		// Workspace-wide team review project: any authenticated JWT team member is allowed.
		return true
	}
	for _, mid := range sess.TeamMemberIDs {
		if strings.TrimSpace(mid) == uid {
			return true
		}
	}
	return false
}

func isStrictPathWithinDir(rootDir, targetPath string) bool {
	absRoot, err1 := filepath.Abs(rootDir)
	absTarget, err2 := filepath.Abs(targetPath)
	if err1 != nil || err2 != nil {
		return false
	}
	rel, err := filepath.Rel(absRoot, absTarget)
	if err != nil {
		return false
	}
	cleanRel := filepath.Clean(rel)
	if cleanRel == "." || cleanRel == ".." || strings.HasPrefix(cleanRel, ".."+string(filepath.Separator)) || filepath.IsAbs(cleanRel) {
		return false
	}
	// Symlink escape guard when target exists on disk
	if realRoot, errR := filepath.EvalSymlinks(absRoot); errR == nil {
		if realTarget, errT := filepath.EvalSymlinks(absTarget); errT == nil {
			realRel, errRel := filepath.Rel(realRoot, realTarget)
			if errRel != nil || realRel == "." || realRel == ".." || strings.HasPrefix(realRel, ".."+string(filepath.Separator)) || filepath.IsAbs(realRel) {
				return false
			}
		}
	}
	return true
}

func copyOrLinkReviewFile(srcPath, dstPath string) error {
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return err
	}
	if srcInfo, err := os.Stat(srcPath); err != nil || srcInfo.IsDir() {
		return ErrStudioNotFound
	} else if srcInfo.Size() > MaxReviewVideoBytes {
		return ErrMediaTooLarge
	}
	// Skip work if destination already exists with matching file content/size
	if dstInfo, err := os.Stat(dstPath); err == nil && !dstInfo.IsDir() {
		if srcInfo, sErr := os.Stat(srcPath); sErr == nil && os.SameFile(srcInfo, dstInfo) {
			return nil
		}
	}
	tmp := dstPath + "." + randHex(4) + ".tmp"
	if err := os.Link(srcPath, tmp); err == nil {
		if renErr := os.Rename(tmp, dstPath); renErr == nil {
			return nil
		}
		_ = os.Remove(tmp)
	}
	in, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	written, copyErr := io.Copy(out, io.LimitReader(in, MaxReviewVideoBytes+1))
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(tmp)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tmp)
		return closeErr
	}
	if written > MaxReviewVideoBytes {
		_ = os.Remove(tmp)
		return ErrMediaTooLarge
	}
	if err := os.Rename(tmp, dstPath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// resolveReviewSessionSourceMedia locates the verified video file for sess within strict vault or owner sandbox boundaries.
func (s *Service) resolveReviewSessionSourceMedia(sess *ReviewSession) (string, string, error) {
	if sess == nil {
		return "", "", ErrStudioNotFound
	}
	// 1. Preferred: shared review vault file inside reviewMediaDir
	if sf := strings.TrimSpace(sess.SharedMediaFile); sf != "" {
		if filepath.Base(sf) == sf && !strings.Contains(sf, "..") && !strings.ContainsAny(sf, `/\:%`) {
			ext := strings.ToLower(filepath.Ext(sf))
			if mime, ok := reviewVideoMIME[ext]; ok {
				cand := filepath.Clean(filepath.Join(s.reviewMediaDir, sf))
				if isStrictPathWithinDir(s.reviewMediaDir, cand) {
					if fi, err := os.Stat(cand); err == nil && !fi.IsDir() {
						return cand, mime, nil
					}
				}
			}
		}
	}

	// 2. Fallback: in local mode allow verified absolute local media paths; in server mode resolve strictly inside owner sandbox.
	if strings.TrimSpace(sess.VideoPath) != "" {
		if s.mode != "server" && filepath.IsAbs(sess.VideoPath) {
			cleanLocal := filepath.Clean(sess.VideoPath)
			ext := strings.ToLower(filepath.Ext(cleanLocal))
			if mime, ok := reviewVideoMIME[ext]; ok {
				if fi, statErr := os.Stat(cleanLocal); statErr == nil && !fi.IsDir() {
					return cleanLocal, mime, nil
				}
			}
		}
		if strings.TrimSpace(sess.OwnerUserID) != "" {
			var absOwnerPath string
			var err error
			if s.mode == "server" {
				absOwnerPath, err = s.sandbox.ResolveStrictChildPath(sess.OwnerUserID, sess.VideoPath, "")
			} else {
				absOwnerPath, err = s.sandbox.ResolvePath(sess.OwnerUserID, sess.VideoPath, "")
			}
			if err != nil {
				return "", "", err
			}
			ext := strings.ToLower(filepath.Ext(absOwnerPath))
			mime, ok := reviewVideoMIME[ext]
			if !ok {
				return "", "", ErrMediaInvalid
			}
			if fi, statErr := os.Stat(absOwnerPath); statErr == nil && !fi.IsDir() {
				return absOwnerPath, mime, nil
			}
		}
	}
	return "", "", ErrStudioNotFound
}

// buildReviewSessionView clones sess for actor, hides internal vault paths, attaches MediaURL,
// and in --mode server safely mirrors the shared review video into an authorized collaborator's
// sandbox (review_shared/<sessionId><ext>) so existing /api/v1/sandbox/media playback never 404s!
func (s *Service) buildReviewSessionView(sess *ReviewSession, actor Actor) *ReviewSession {
	cp := cloneJSON(sess)
	cp.SharedMediaFile = ""
	if cp.VideoPath != "" || sess.SharedMediaFile != "" {
		cp.MediaURL = "/api/v1/studio/reviews/media/" + cp.ID
	}
	if s.mode == "server" && strings.TrimSpace(actor.UserID) != "" && actor.UserID != sess.OwnerUserID {
		if srcAbs, _, err := s.resolveReviewSessionSourceMedia(sess); err == nil && validReviewSessionIDPattern.MatchString(sess.ID) {
			ext := strings.ToLower(filepath.Ext(srcAbs))
			if _, ok := reviewVideoMIME[ext]; ok {
				mirrorRel := "review_shared/" + sess.ID + ext
				if dstAbs, rErr := s.sandbox.ResolveStrictChildPath(actor.UserID, mirrorRel, ""); rErr == nil {
					if copyOrLinkReviewFile(srcAbs, dstAbs) == nil {
						cp.VideoPath = mirrorRel
					}
				}
			}
		}
	}
	return cp
}

func (s *Service) ListReviewSessions(actor Actor) []*ReviewSession {
	if s.mode == "server" && strings.TrimSpace(actor.UserID) == "" {
		return []*ReviewSession{}
	}
	s.mu.RLock()
	var snapshots []*ReviewSession
	for _, sess := range s.data.ReviewSessions {
		if canAccessReviewSession(s.mode, actor, sess) {
			snapshots = append(snapshots, cloneJSON(sess))
		}
	}
	s.mu.RUnlock()

	out := make([]*ReviewSession, 0, len(snapshots))
	for _, sess := range snapshots {
		out = append(out, s.buildReviewSessionView(sess, actor))
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out
}

func (s *Service) GetReviewSession(actor Actor, sessionID string) (*ReviewSession, error) {
	if s.mode == "server" && strings.TrimSpace(actor.UserID) == "" {
		return nil, ErrStudioForbidden
	}
	sid := strings.TrimSpace(sessionID)
	if !validReviewSessionIDPattern.MatchString(sid) {
		return nil, fmt.Errorf("%w: 非法的审片会话标识", ErrStudioBadInput)
	}
	s.mu.RLock()
	sess, ok := s.data.ReviewSessions[sid]
	var snap *ReviewSession
	if ok {
		snap = cloneJSON(sess)
	}
	s.mu.RUnlock()
	if !ok || snap == nil {
		return nil, ErrStudioNotFound
	}
	if !canAccessReviewSession(s.mode, actor, snap) {
		return nil, ErrStudioForbidden
	}
	return s.buildReviewSessionView(snap, actor), nil
}

func (s *Service) SetReviewCollaborators(actor Actor, sessionID string, memberUserIDs []string) (*ReviewSession, error) {
	if s.mode == "server" && strings.TrimSpace(actor.UserID) == "" {
		return nil, ErrStudioForbidden
	}
	sid := strings.TrimSpace(sessionID)
	if !validReviewSessionIDPattern.MatchString(sid) {
		return nil, fmt.Errorf("%w: 非法的审片会话标识", ErrStudioBadInput)
	}
	s.mu.Lock()
	sess, ok := s.data.ReviewSessions[sid]
	if !ok {
		s.mu.Unlock()
		return nil, ErrStudioNotFound
	}
	if s.mode == "server" && !actor.IsAdmin && sess.OwnerUserID != actor.UserID {
		s.mu.Unlock()
		return nil, ErrStudioForbidden
	}
	seen := make(map[string]bool)
	clean := make([]string, 0, len(memberUserIDs))
	for _, id := range memberUserIDs {
		tid := strings.TrimSpace(id)
		if tid == "" || seen[tid] {
			continue
		}
		seen[tid] = true
		clean = append(clean, tid)
	}
	sess.TeamMemberIDs = clean
	sess.UpdatedAt = time.Now()
	_ = s.saveLocked()
	snap := cloneJSON(sess)
	s.mu.Unlock()
	return s.buildReviewSessionView(snap, actor), nil
}

// ResolveReviewMediaPath verifies authentication, team membership, and strict directory sandbox confinement,
// returning the absolute file path and MIME type for an authorized team member's review video playback.
func (s *Service) ResolveReviewMediaPath(actor Actor, sessionID string) (string, string, error) {
	if s.mode == "server" && strings.TrimSpace(actor.UserID) == "" {
		return "", "", ErrStudioForbidden
	}
	sid := strings.TrimSpace(sessionID)
	if !validReviewSessionIDPattern.MatchString(sid) {
		return "", "", fmt.Errorf("%w: 非法的审片会话标识", ErrStudioBadInput)
	}
	s.mu.RLock()
	sess, ok := s.data.ReviewSessions[sid]
	var snap *ReviewSession
	if ok {
		snap = cloneJSON(sess)
	}
	s.mu.RUnlock()
	if !ok || snap == nil {
		return "", "", ErrStudioNotFound
	}
	if !canAccessReviewSession(s.mode, actor, snap) {
		return "", "", ErrStudioForbidden
	}
	return s.resolveReviewSessionSourceMedia(snap)
}

// ServeReviewMedia streams a team review video with HTTP Range support after enforcing JWT auth,
// team collaboration membership, and strict directory sandbox checks (P1-19).
// For non-browser containers (.mov/.mkv/.avi/.flv/.wmv/.ts), automatically serves a cached faststart H.264 MP4 when FFmpeg succeeds.
func (s *Service) ServeReviewMedia(w http.ResponseWriter, r *http.Request, actor Actor, sessionID string) error {
	absPath, contentType, err := s.ResolveReviewMediaPath(actor, sessionID)
	if err != nil {
		return err
	}
	info, err := os.Stat(absPath)
	if err != nil || info.IsDir() {
		return ErrStudioNotFound
	}
	ext := strings.ToLower(filepath.Ext(absPath))
	if r.URL.Query().Get("raw") != "1" && !isBrowserNativeVideoExt(ext) {
		if ffmpegExe := findFFmpegBinary("ffmpeg"); ffmpegExe != "" {
			if cachedMP4, cErr := s.ensureCachedCompatibleMP4(r.Context(), ffmpegExe, absPath, info); cErr == nil {
				if cf, oErr := os.Open(cachedMP4); oErr == nil {
					defer cf.Close()
					cInfo, _ := cf.Stat()
					modTime := info.ModTime()
					if cInfo != nil {
						modTime = cInfo.ModTime()
					}
					w.Header().Set("X-Content-Type-Options", "nosniff")
					w.Header().Set("Content-Security-Policy", "default-src 'none'; media-src 'self'")
					w.Header().Set("Accept-Ranges", "bytes")
					w.Header().Set("Content-Type", "video/mp4")
					w.Header().Set("X-Review-Transcoded", "ffmpeg-faststart-cache")
					http.ServeContent(w, r, strings.TrimSuffix(filepath.Base(absPath), ext)+".mp4", modTime, cf)
					return nil
				}
			}
		}
	}
	f, err := os.Open(absPath)
	if err != nil {
		return ErrStudioNotFound
	}
	defer f.Close()
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; media-src 'self'")
	w.Header().Set("Content-Type", contentType)
	http.ServeContent(w, r, filepath.Base(absPath), info.ModTime(), f)
	return nil
}

func (s *Service) CreateReviewSession(actor Actor, dramaTitle, episodeLabel, rawVideoPath string, fps int) (*ReviewSession, error) {
	if s.mode == "server" && strings.TrimSpace(actor.UserID) == "" {
		return nil, ErrStudioForbidden
	}
	title := strings.TrimSpace(dramaTitle)
	if title == "" {
		return nil, fmt.Errorf("%w: 审片剧名不能为空", ErrStudioBadInput)
	}
	if fps <= 0 || fps > 120 {
		fps = 30
	}
	uid := defaultStr(actor.UserID, "local-admin")
	sessID := "rev_" + randHex(8)
	dispPath := ""
	sharedFile := ""
	mediaURL := ""

	if strings.TrimSpace(rawVideoPath) != "" {
		var absPath string
		var err error
		if s.mode == "server" {
			absPath, err = s.sandbox.ResolveStrictChildPath(uid, rawVideoPath, "")
		} else if filepath.IsAbs(strings.TrimSpace(rawVideoPath)) {
			absPath = filepath.Clean(strings.TrimSpace(rawVideoPath))
		} else {
			absPath, err = s.sandbox.ResolvePath(uid, rawVideoPath, "")
		}
		if err != nil {
			return nil, err
		}
		ext := strings.ToLower(filepath.Ext(absPath))
		if _, ok := reviewVideoMIME[ext]; !ok {
			return nil, fmt.Errorf("%w: 审片视频仅支持 .mp4 / .m4v / .mov / .webm / .mkv / .avi / .flv / .wmv / .ts / .m2ts 格式", ErrMediaInvalid)
		}
		if s.mode != "server" && filepath.IsAbs(strings.TrimSpace(rawVideoPath)) {
			dispPath = absPath
		} else {
			dispPath = s.sandbox.DisplayPath(uid, absPath)
		}
		mediaURL = "/api/v1/studio/reviews/media/" + sessID
		// Archive video into shared team review vault so other authorized collaborators can stream without 404!
		if s.mode == "server" {
			if fi, statErr := os.Stat(absPath); statErr == nil && !fi.IsDir() {
				vaultName := "revmedia_" + sessID + "_" + randHex(4) + ext
				vaultDst := filepath.Clean(filepath.Join(s.reviewMediaDir, vaultName))
				if isStrictPathWithinDir(s.reviewMediaDir, vaultDst) {
					if copyErr := copyOrLinkReviewFile(absPath, vaultDst); copyErr != nil {
						return nil, copyErr
					}
					sharedFile = vaultName
				}
			}
		}
	}

	now := time.Now()
	sess := &ReviewSession{
		ID:              sessID,
		OwnerUserID:     uid,
		DramaTitle:      title,
		EpisodeLabel:    defaultStr(episodeLabel, "第01集"),
		VideoPath:       dispPath,
		MediaURL:        mediaURL,
		SharedMediaFile: sharedFile,
		FPS:             fps,
		Annotations:     []*ReviewAnnotation{},
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	s.mu.Lock()
	s.data.ReviewSessions[sess.ID] = sess
	_ = s.saveLocked()
	snap := cloneJSON(sess)
	s.mu.Unlock()
	return s.buildReviewSessionView(snap, actor), nil
}

func sanitizePinCoord(v *float64) *float64 {
	if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) {
		return nil
	}
	c := *v
	if c < 0 {
		c = 0
	}
	if c > 100 {
		c = 100
	}
	cp := math.Round(c*10000) / 10000
	return &cp
}

func (s *Service) AddReviewAnnotation(actor Actor, sessionID string, timestampMs int64, category, content string) (*ReviewSession, *ReviewAnnotation, error) {
	return s.AddReviewAnnotationWithPin(actor, sessionID, timestampMs, category, content, nil, nil)
}

func (s *Service) AddReviewAnnotationWithPin(actor Actor, sessionID string, timestampMs int64, category, content string, pinX, pinY *float64) (*ReviewSession, *ReviewAnnotation, error) {
	if s.mode == "server" && strings.TrimSpace(actor.UserID) == "" {
		return nil, nil, ErrStudioForbidden
	}
	txt := strings.TrimSpace(content)
	if txt == "" {
		return nil, nil, fmt.Errorf("%w: 审片批注内容不能为空", ErrStudioBadInput)
	}
	s.mu.Lock()
	sess, ok := s.data.ReviewSessions[strings.TrimSpace(sessionID)]
	if !ok {
		s.mu.Unlock()
		return nil, nil, ErrStudioNotFound
	}
	if !canAccessReviewSession(s.mode, actor, sess) {
		s.mu.Unlock()
		return nil, nil, ErrStudioForbidden
	}
	frame, tc := formatFrameTimecode(timestampMs, sess.FPS)
	now := time.Now()
	ann := &ReviewAnnotation{
		ID:          "ann_" + randHex(6),
		TimestampMs: maxInt64(0, timestampMs),
		FrameNumber: frame,
		Timecode:    tc,
		Category:    defaultStr(category, "画面细节"),
		Content:     txt,
		PinX:        sanitizePinCoord(pinX),
		PinY:        sanitizePinCoord(pinY),
		AuthorID:    actor.UserID,
		AuthorName:  defaultStr(actor.DisplayName, actor.UserID),
		Status:      "pending_fix",
		StatusLabel: "待修改",
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	sess.Annotations = append(sess.Annotations, ann)
	sort.Slice(sess.Annotations, func(i, j int) bool {
		return sess.Annotations[i].TimestampMs < sess.Annotations[j].TimestampMs
	})
	sess.UpdatedAt = now
	_ = s.saveLocked()
	snap := cloneJSON(sess)
	annCopy := cloneJSON(ann)
	s.mu.Unlock()
	return s.buildReviewSessionView(snap, actor), annCopy, nil
}

func (s *Service) UpdateReviewSessionDoc(actor Actor, sessionID string, scriptText, reviewDocText *string) (*ReviewSession, error) {
	if s.mode == "server" && strings.TrimSpace(actor.UserID) == "" {
		return nil, ErrStudioForbidden
	}
	s.mu.Lock()
	sess, ok := s.data.ReviewSessions[strings.TrimSpace(sessionID)]
	if !ok {
		s.mu.Unlock()
		return nil, ErrStudioNotFound
	}
	if !canAccessReviewSession(s.mode, actor, sess) {
		s.mu.Unlock()
		return nil, ErrStudioForbidden
	}
	if scriptText != nil {
		sess.ScriptText = *scriptText
	}
	if reviewDocText != nil {
		sess.ReviewDocText = *reviewDocText
	}
	sess.UpdatedAt = time.Now()
	_ = s.saveLocked()
	snap := cloneJSON(sess)
	s.mu.Unlock()
	return s.buildReviewSessionView(snap, actor), nil
}

func (s *Service) DeleteReviewAnnotation(actor Actor, sessionID, annotationID string) (*ReviewSession, error) {
	if s.mode == "server" && strings.TrimSpace(actor.UserID) == "" {
		return nil, ErrStudioForbidden
	}
	aid := strings.TrimSpace(annotationID)
	if aid == "" {
		return nil, fmt.Errorf("%w: 缺少批注 ID", ErrStudioBadInput)
	}
	s.mu.Lock()
	sess, ok := s.data.ReviewSessions[strings.TrimSpace(sessionID)]
	if !ok {
		s.mu.Unlock()
		return nil, ErrStudioNotFound
	}
	if !canAccessReviewSession(s.mode, actor, sess) {
		s.mu.Unlock()
		return nil, ErrStudioForbidden
	}
	if s.mode == "server" && !actor.IsAdmin {
		// In multi-tenant server mode, only session owner or annotation author may delete an annotation
		allowed := sess.OwnerUserID == actor.UserID
		for _, a := range sess.Annotations {
			if a.ID == aid && a.AuthorID == actor.UserID {
				allowed = true
				break
			}
		}
		if !allowed {
			s.mu.Unlock()
			return nil, ErrStudioForbidden
		}
	}
	kept := make([]*ReviewAnnotation, 0, len(sess.Annotations))
	removed := false
	for _, a := range sess.Annotations {
		if a.ID == aid {
			removed = true
			continue
		}
		kept = append(kept, a)
	}
	if !removed {
		s.mu.Unlock()
		return nil, ErrStudioNotFound
	}
	sess.Annotations = kept
	sess.UpdatedAt = time.Now()
	_ = s.saveLocked()
	snap := cloneJSON(sess)
	s.mu.Unlock()
	return s.buildReviewSessionView(snap, actor), nil
}

func (s *Service) UpdateReviewAnnotationStatus(actor Actor, sessionID, annotationID, status, revisionNote string) (*ReviewSession, error) {
	if s.mode == "server" && strings.TrimSpace(actor.UserID) == "" {
		return nil, ErrStudioForbidden
	}
	st := strings.ToLower(strings.TrimSpace(status))
	switch st {
	case "pending_fix", "待修改":
		st = "pending_fix"
	case "fixed", "已返修":
		st = "fixed"
	case "approved", "核验通过":
		st = "approved"
	default:
		return nil, fmt.Errorf("%w: 无效的返修状态 %s", ErrStudioBadInput, status)
	}
	s.mu.Lock()
	sess, ok := s.data.ReviewSessions[strings.TrimSpace(sessionID)]
	if !ok {
		s.mu.Unlock()
		return nil, ErrStudioNotFound
	}
	if !canAccessReviewSession(s.mode, actor, sess) {
		s.mu.Unlock()
		return nil, ErrStudioForbidden
	}
	found := false
	now := time.Now()
	for _, a := range sess.Annotations {
		if a.ID == annotationID {
			if s.mode == "server" && st == "approved" && !actor.IsAdmin && sess.OwnerUserID != "" && actor.UserID == sess.OwnerUserID && a.AuthorID != actor.UserID {
				s.mu.Unlock()
				return nil, fmt.Errorf("%w: 审片提交人不可自行核验通过他人提出的修改批注，请由审片人或组长核验", ErrStudioForbidden)
			}
			a.Status = st
			a.StatusLabel = annotationStatusLabel(st)
			if strings.TrimSpace(revisionNote) != "" {
				a.RevisionNote = strings.TrimSpace(revisionNote)
			}
			a.UpdatedAt = now
			found = true
			break
		}
	}
	if !found {
		s.mu.Unlock()
		return nil, ErrStudioNotFound
	}
	sess.UpdatedAt = now
	_ = s.saveLocked()
	snap := cloneJSON(sess)
	s.mu.Unlock()
	return s.buildReviewSessionView(snap, actor), nil
}

// --- Persistence & Helpers ---

func (s *Service) load() error {
	raw, err := os.ReadFile(s.stateFile)
	if err != nil {
		return err
	}
	var loaded persistentStudioState
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return err
	}
	if loaded.SalaryConfigs != nil {
		s.data.SalaryConfigs = loaded.SalaryConfigs
	}
	if loaded.Favorites != nil {
		s.data.Favorites = loaded.Favorites
	}
	if loaded.Memos != nil {
		s.data.Memos = loaded.Memos
	}
	if loaded.MemoMedia != nil {
		s.data.MemoMedia = loaded.MemoMedia
	}
	if loaded.Dramas != nil {
		s.data.Dramas = loaded.Dramas
	}
	if loaded.DailyTasks != nil {
		s.data.DailyTasks = loaded.DailyTasks
	}
	if loaded.DailyTemplates != nil {
		s.data.DailyTemplates = loaded.DailyTemplates
	}
	if loaded.DailyReceipts != nil {
		s.data.DailyReceipts = loaded.DailyReceipts
	}
	if loaded.RegistryItems != nil {
		s.data.RegistryItems = loaded.RegistryItems
	}
	if loaded.ReviewSessions != nil {
		s.data.ReviewSessions = loaded.ReviewSessions
	}
	if loaded.UserPreferences != nil {
		s.data.UserPreferences = loaded.UserPreferences
	}
	if loaded.Announcement != nil {
		s.data.Announcement = loaded.Announcement
	}
	if loaded.CostEntries != nil {
		s.data.CostEntries = loaded.CostEntries
	}
	if loaded.CostScanState != nil {
		s.data.CostScanState = loaded.CostScanState
	}
	if loaded.BugReports != nil {
		s.data.BugReports = loaded.BugReports
	}
	if loaded.BugMedia != nil {
		s.data.BugMedia = loaded.BugMedia
	}
	if loaded.NASConfig != nil {
		s.data.NASConfig = loaded.NASConfig
	}
	if loaded.NASMounts != nil {
		s.data.NASMounts = loaded.NASMounts
	}
	if loaded.LeaveReminderConfigs != nil {
		s.data.LeaveReminderConfigs = loaded.LeaveReminderConfigs
	}
	s.data.V65SeedsPurged = loaded.V65SeedsPurged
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

func cloneJSON[T any](v T) T {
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

func defaultStr(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return strings.TrimSpace(v)
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

// DramaScope shares the service lock and persistence. Missing ownership never grants access.
type DramaScope struct {
	*Service
	owner string
}

func (s *Service) Reports(userID string) *DramaScope {
	return &DramaScope{s, strings.TrimSpace(userID)}
}
func (s *DramaScope) owns(id string) bool { return s.owner != "" && s.owner == id }
func (s *DramaScope) canCollect(dramaID, registryID string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if id := strings.TrimSpace(dramaID); id != "" {
		d := s.data.Dramas[id]
		if d == nil || !s.owns(d.OwnerUserID) {
			return false
		}
	}
	if id := strings.TrimSpace(registryID); id != "" {
		r := s.data.RegistryItems[id]
		if r == nil || !s.owns(r.OwnerUserID) {
			return false
		}
	}
	return s.owner != ""
}
func (s *Service) DramaOwnerIDs() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	seen := map[string]bool{}
	for _, d := range s.data.Dramas {
		if d != nil {
			seen[d.OwnerUserID] = true
		}
	}
	for _, r := range s.data.RegistryItems {
		if r != nil {
			seen[r.OwnerUserID] = true
		}
	}
	var ids []string
	for id := range seen {
		if id != "" && id != "__seed__" {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}
