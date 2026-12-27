package studio

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"html"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	MaxBugScreenshotBytes int64 = 10 * 1024 * 1024
	MaxNASUploadBytes     int64 = 128 * 1024 * 1024
	DefaultVideoUnitRate        = 0.28 // 15秒 ¥4.20 = ¥0.28/秒 (CostDailyReport.cs)
)

// ============================================================================
// 1. Five Per-Account Themes & User Preferences (MainForm.Themes.cs)
// ============================================================================

type ThemeSpec struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

var SupportedThemes = []ThemeSpec{
	{ID: "warm", Name: "暖阳黄"},
	{ID: "dark", Name: "夜间黑"},
	{ID: "slate", Name: "雾灰"},
	{ID: "green", Name: "护眼绿"},
	{ID: "purple", Name: "淡雅紫"},
}

func NormalizeTheme(raw string) (themeID, themeName string, ok bool) {
	v := strings.ToLower(strings.TrimSpace(raw))
	switch v {
	case "warm", "暖阳黄":
		return "warm", "暖阳黄", true
	case "dark", "夜间黑":
		return "dark", "夜间黑", true
	case "slate", "雾灰":
		return "slate", "雾灰", true
	case "green", "护眼绿":
		return "green", "护眼绿", true
	case "purple", "淡雅紫":
		return "purple", "淡雅紫", true
	default:
		return "", "", false
	}
}

type UserPreferences struct {
	UserID                      string    `json:"userId"`
	ThemeID                     string    `json:"themeId"`
	ThemeName                   string    `json:"themeName"`
	CompactSidebar              bool      `json:"compactSidebar"`
	OffWorkReminderEnabled      bool      `json:"offWorkReminderEnabled"`
	LastReadAnnouncementVersion int       `json:"lastReadAnnouncementVersion"`
	OnboardingDone              bool      `json:"onboardingDone"`
	UpdatedAt                   time.Time `json:"updatedAt"`
}

type UpdateUserPreferencesInput struct {
	TargetUserID           string  `json:"userId,omitempty"`
	Theme                  *string `json:"theme,omitempty"` // accepts themeId or Chinese themeName
	CompactSidebar         *bool   `json:"compactSidebar,omitempty"`
	OffWorkReminderEnabled *bool   `json:"offWorkReminderEnabled,omitempty"`
	OnboardingDone         *bool   `json:"onboardingDone,omitempty"`
}

func defaultUserPreferences(userID string) *UserPreferences {
	return &UserPreferences{
		UserID:                      userID,
		ThemeID:                     "warm",
		ThemeName:                   "暖阳黄",
		CompactSidebar:              false,
		OffWorkReminderEnabled:      true,
		LastReadAnnouncementVersion: 0,
		UpdatedAt:                   time.Now(),
	}
}

func (s *Service) GetUserPreferences(actor Actor, targetUserID string) (*UserPreferences, error) {
	uid, err := s.checkPersonalAccess(actor, targetUserID)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	pref, ok := s.data.UserPreferences[uid]
	if !ok || pref == nil {
		pref = defaultUserPreferences(uid)
		s.data.UserPreferences[uid] = pref
		_ = s.saveLocked()
	}
	return cloneJSON(pref), nil
}

func (s *Service) UpdateUserPreferences(actor Actor, in UpdateUserPreferencesInput) (*UserPreferences, error) {
	uid, err := s.checkPersonalAccess(actor, in.TargetUserID)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	pref, ok := s.data.UserPreferences[uid]
	if !ok || pref == nil {
		pref = defaultUserPreferences(uid)
		s.data.UserPreferences[uid] = pref
	}
	if in.Theme != nil {
		tID, tName, valid := NormalizeTheme(*in.Theme)
		if !valid {
			return nil, fmt.Errorf("%w: 不支持的配色主题 %q（可选：暖阳黄/夜间黑/雾灰/护眼绿/淡雅紫）", ErrStudioBadInput, *in.Theme)
		}
		pref.ThemeID = tID
		pref.ThemeName = tName
	}
	if in.CompactSidebar != nil {
		pref.CompactSidebar = *in.CompactSidebar
	}
	if in.OffWorkReminderEnabled != nil {
		pref.OffWorkReminderEnabled = *in.OffWorkReminderEnabled
		if sal := s.data.SalaryConfigs[uid]; sal != nil {
			sal.ReminderEnabled = *in.OffWorkReminderEnabled
		}
	}
	if in.OnboardingDone != nil {
		pref.OnboardingDone = *in.OnboardingDone
	}
	pref.UpdatedAt = time.Now()
	_ = s.saveLocked()
	return cloneJSON(pref), nil
}

// ============================================================================
// 2. System Announcements & Topbar Marquee (MainForm.SystemAnnouncement.cs)
// ============================================================================

type SystemAnnouncement struct {
	Version      int       `json:"version"`
	Title        string    `json:"title"`
	Content      string    `json:"content"`
	MarqueeText  string    `json:"marqueeText"`
	PopupOnBoot  bool      `json:"popupOnBoot"`
	PopupEnabled bool      `json:"popupEnabled"`
	UpdatedBy    string    `json:"updatedBy"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

type UpdateAnnouncementInput struct {
	Title        string `json:"title"`
	Content      string `json:"content"`
	MarqueeText  string `json:"marqueeText"`
	PopupOnBoot  *bool  `json:"popupOnBoot,omitempty"`
	PopupEnabled *bool  `json:"popupEnabled,omitempty"`
}

func (s *Service) GetAnnouncement(actor Actor) (SystemAnnouncement, bool) {
	uid := strings.TrimSpace(actor.UserID)
	if uid == "" {
		uid = "local-admin"
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var ann SystemAnnouncement
	if s.data.Announcement != nil {
		ann = *s.data.Announcement
		ann.PopupEnabled = ann.PopupOnBoot
	}
	lastSeen := 0
	if p := s.data.UserPreferences[uid]; p != nil {
		lastSeen = p.LastReadAnnouncementVersion
	}
	unreadPopup := ann.PopupOnBoot && ann.Version > lastSeen && strings.TrimSpace(ann.Content) != ""
	return ann, unreadPopup
}

func (s *Service) UpdateAnnouncement(actor Actor, in UpdateAnnouncementInput) (*SystemAnnouncement, error) {
	if !actor.IsAdmin {
		return nil, fmt.Errorf("%w: 仅管理员可发布或修改系统公告与跑马灯", ErrStudioForbidden)
	}
	content := strings.TrimSpace(in.Content)
	if len([]rune(content)) > 20000 {
		return nil, fmt.Errorf("%w: 系统公告内容不能超过 20000 字", ErrStudioBadInput)
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = "花花工作室系统公告"
	}
	marquee := strings.TrimSpace(in.MarqueeText)
	if marquee == "" && content != "" {
		r := []rune(strings.ReplaceAll(content, "\n", " · "))
		if len(r) > 88 {
			marquee = string(r[:88]) + "…"
		} else {
			marquee = string(r)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	nextVer := 1
	popup := true
	if s.data.Announcement != nil {
		nextVer = s.data.Announcement.Version + 1
		popup = s.data.Announcement.PopupOnBoot
	}
	if in.PopupOnBoot != nil {
		popup = *in.PopupOnBoot
	} else if in.PopupEnabled != nil {
		popup = *in.PopupEnabled
	}
	ann := &SystemAnnouncement{
		Version:      nextVer,
		Title:        title,
		Content:      content,
		MarqueeText:  marquee,
		PopupOnBoot:  popup,
		PopupEnabled: popup,
		UpdatedBy:    defaultStr(actor.DisplayName, actor.UserID),
		UpdatedAt:    time.Now(),
	}
	s.data.Announcement = ann
	_ = s.saveLocked()
	return cloneJSON(ann), nil
}

func (s *Service) AckAnnouncement(actor Actor, version int) error {
	uid, err := s.checkPersonalAccess(actor, "")
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	pref := s.data.UserPreferences[uid]
	if pref == nil {
		pref = defaultUserPreferences(uid)
		s.data.UserPreferences[uid] = pref
	}
	targetVer := version
	if targetVer <= 0 && s.data.Announcement != nil {
		targetVer = s.data.Announcement.Version
	}
	if targetVer > pref.LastReadAnnouncementVersion {
		pref.LastReadAnnouncementVersion = targetVer
		pref.UpdatedAt = time.Now()
		_ = s.saveLocked()
	}
	return nil
}

// ============================================================================
// 3. Episode Cost Ledger & Daily Cost Report (cost-ledger · CostDailyReport.cs)
// ============================================================================

type CostLedgerEntry struct {
	ID            string    `json:"id"`
	GroupName     string    `json:"groupName"`     // 1组 ~ 8组
	ProjectID     string    `json:"projectId"`     // e.g. "831_1024"
	ProjectName   string    `json:"projectName"`   // e.g. "风雪断魂刀"
	Chapter       string    `json:"chapter"`       // e.g. "30"
	SceneOrder    string    `json:"sceneOrder"`    // e.g. "01"
	Category      string    `json:"category"`      // video | compute | tts | labor
	CategoryLabel string    `json:"categoryLabel"` // 生视频算力 | 画布算力 | 配音音频 | 人力制作
	VideoID       string    `json:"videoId,omitempty"`
	Description   string    `json:"description"`
	DurationSec   float64   `json:"durationSec"`
	UnitRate      float64   `json:"unitRate"`
	Amount        float64   `json:"amount"`
	Estimated     bool      `json:"estimated"`
	Status        string    `json:"status"` // ok | retry_pending | anomaly
	StatusLabel   string    `json:"statusLabel"`
	ErrorNote     string    `json:"errorNote,omitempty"`
	GeneratedDate string    `json:"generatedDate"` // YYYY-MM-DD (Beijing time)
	CreatedBy     string    `json:"createdBy"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

type CostScanSummary struct {
	CalculationVersion string    `json:"calculationVersion"`
	LastScanSlot       string    `json:"lastScanSlot"`
	LastCompletedAt    time.Time `json:"lastCompletedAt"`
	RunnerName         string    `json:"runnerName"`
	ScannedProjects    int       `json:"scannedProjects"`
	ScannedItems       int       `json:"scannedItems"`
	RetryPendingCount  int       `json:"retryPendingCount"`
	TotalAmount        float64   `json:"totalAmount"`
	SummaryNote        string    `json:"summaryNote"`
}

type CostGroupBreakdown struct {
	GroupName         string  `json:"groupName"`
	ItemCount         int     `json:"itemCount"`
	TotalSeconds      float64 `json:"totalSeconds"`
	TotalAmount       float64 `json:"totalAmount"`
	VideoAmount       float64 `json:"videoAmount"`
	ComputeAmount     float64 `json:"computeAmount"`
	TTSAmount         float64 `json:"ttsAmount"`
	LaborAmount       float64 `json:"laborAmount"`
	RetryPendingCount int     `json:"retryPendingCount"`
}

type External831CostItem struct {
	ProjectID   string
	ProjectName string
	Chapter     string
	SceneOrder  string
	VideoID     string
	Description string
	DurationSec float64
	Date        string
	Failed      bool
	FailReason  string
}

func costCategoryLabel(cat string) string {
	switch strings.ToLower(strings.TrimSpace(cat)) {
	case "compute":
		return "画布/生图算力"
	case "tts":
		return "配音音频"
	case "labor":
		return "人力制作"
	default:
		return "生视频算力"
	}
}

func costStatusLabel(st string) string {
	switch st {
	case "retry_pending":
		return "核算待重试"
	case "anomaly":
		return "异常待核"
	default:
		return "已核算"
	}
}

func roundMoney(v float64) float64 {
	return math.Round(v*100) / 100
}

func (s *Service) UpsertCostEntry(actor Actor, req CostLedgerEntry) (*CostLedgerEntry, error) {
	projName := strings.TrimSpace(req.ProjectName)
	if projName == "" {
		return nil, fmt.Errorf("%w: 剧集项目名称不能为空", ErrStudioBadInput)
	}
	grp := strings.TrimSpace(req.GroupName)
	if grp == "" {
		grp = "1组"
	}
	cat := strings.ToLower(strings.TrimSpace(req.Category))
	switch cat {
	case "video", "compute", "tts", "labor":
	default:
		cat = "video"
	}
	rate := req.UnitRate
	if rate <= 0 {
		if cat == "video" {
			rate = DefaultVideoUnitRate
		} else {
			rate = 1.0
		}
	}
	amt := req.Amount
	if amt <= 0 && req.DurationSec > 0 {
		amt = roundMoney(req.DurationSec * rate)
	} else {
		amt = roundMoney(amt)
	}
	if amt < 0 || req.DurationSec < 0 {
		return nil, fmt.Errorf("%w: 时长与金额不能为负数", ErrStudioBadInput)
	}

	st := strings.ToLower(strings.TrimSpace(req.Status))
	switch st {
	case "ok", "retry_pending", "anomaly":
	default:
		if cat == "video" && req.DurationSec <= 0 && amt <= 0 {
			st = "retry_pending"
		} else {
			st = "ok"
		}
	}

	dateStr := strings.TrimSpace(req.GeneratedDate)
	if dateStr == "" {
		dateStr = time.Now().Format("2006-01-02")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()

	var entry *CostLedgerEntry
	if strings.TrimSpace(req.ID) != "" {
		existing, ok := s.data.CostEntries[strings.TrimSpace(req.ID)]
		if !ok {
			return nil, ErrStudioNotFound
		}
		entry = existing
	} else {
		entry = &CostLedgerEntry{
			ID:        "cost_" + randHex(6),
			CreatedBy: defaultStr(actor.DisplayName, actor.UserID),
		}
		s.data.CostEntries[entry.ID] = entry
	}

	entry.GroupName = grp
	entry.ProjectID = defaultStr(req.ProjectID, "PRJ_"+strings.ToUpper(randHex(3)))
	entry.ProjectName = projName
	entry.Chapter = defaultStr(req.Chapter, "01")
	entry.SceneOrder = defaultStr(req.SceneOrder, "01")
	entry.Category = cat
	entry.CategoryLabel = costCategoryLabel(cat)
	entry.VideoID = strings.TrimSpace(req.VideoID)
	entry.Description = strings.TrimSpace(req.Description)
	entry.DurationSec = req.DurationSec
	entry.UnitRate = rate
	entry.Amount = amt
	entry.Estimated = req.Estimated
	entry.Status = st
	entry.StatusLabel = costStatusLabel(st)
	entry.ErrorNote = strings.TrimSpace(req.ErrorNote)
	entry.GeneratedDate = dateStr
	entry.UpdatedAt = now
	_ = s.saveLocked()
	return cloneJSON(entry), nil
}

func normalizeCostGroupFilter(raw string, entries map[string]*CostLedgerEntry) string {
	g := strings.TrimSpace(raw)
	switch strings.ToLower(g) {
	case "", "all", "全部", "全部项目", "全部制作组":
		return ""
	}
	if g == "默认项目" {
		// Backward-compatibility fix: legacy UI sent "默认项目" when no group was chosen,
		// causing 0-row / ¥0.00 queries against real group records ("1组", "2组", ...).
		// Only filter by "默认项目" if an entry with that literal group name actually exists.
		for _, it := range entries {
			if it != nil && strings.TrimSpace(it.GroupName) == "默认项目" {
				return "默认项目"
			}
		}
		return ""
	}
	return g
}

func (s *Service) ListCostLedger(groupFilter, dateFilter, statusFilter string) ([]*CostLedgerEntry, []*CostGroupBreakdown, *CostScanSummary) {
	return s.listCostLedgerInternal(groupFilter, dateFilter, statusFilter, false)
}

func (s *Service) ListUserCostLedger(groupFilter, dateFilter, statusFilter string) ([]*CostLedgerEntry, []*CostGroupBreakdown, *CostScanSummary) {
	return s.listCostLedgerInternal(groupFilter, dateFilter, statusFilter, true)
}

func (s *Service) listCostLedgerInternal(groupFilter, dateFilter, statusFilter string, excludeSeed bool) ([]*CostLedgerEntry, []*CostGroupBreakdown, *CostScanSummary) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	grpF := normalizeCostGroupFilter(groupFilter, s.data.CostEntries)
	dateF := strings.TrimSpace(dateFilter)
	stF := strings.ToLower(strings.TrimSpace(statusFilter))

	var entries []*CostLedgerEntry
	byGroup := make(map[string]*CostGroupBreakdown)

	for _, it := range s.data.CostEntries {
		if it == nil || (excludeSeed && strings.HasPrefix(it.ID, "cost_seed_")) {
			continue
		}
		if dateF != "" && it.GeneratedDate != dateF {
			continue
		}
		gb := byGroup[it.GroupName]
		if gb == nil {
			gb = &CostGroupBreakdown{GroupName: it.GroupName}
			byGroup[it.GroupName] = gb
		}
		gb.ItemCount++
		gb.TotalSeconds = roundMoney(gb.TotalSeconds + it.DurationSec)
		gb.TotalAmount = roundMoney(gb.TotalAmount + it.Amount)
		switch it.Category {
		case "compute":
			gb.ComputeAmount = roundMoney(gb.ComputeAmount + it.Amount)
		case "tts":
			gb.TTSAmount = roundMoney(gb.TTSAmount + it.Amount)
		case "labor":
			gb.LaborAmount = roundMoney(gb.LaborAmount + it.Amount)
		default:
			gb.VideoAmount = roundMoney(gb.VideoAmount + it.Amount)
		}
		if it.Status == "retry_pending" || it.Status == "anomaly" {
			gb.RetryPendingCount++
		}

		if grpF != "" && grpF != "all" && it.GroupName != grpF {
			continue
		}
		if stF != "" && stF != "all" && it.Status != stF {
			continue
		}
		entries = append(entries, cloneJSON(it))
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].GeneratedDate != entries[j].GeneratedDate {
			return entries[i].GeneratedDate > entries[j].GeneratedDate
		}
		if entries[i].Status != entries[j].Status && (entries[i].Status == "retry_pending" || entries[j].Status == "retry_pending") {
			return entries[i].Status == "retry_pending"
		}
		return entries[i].UpdatedAt.After(entries[j].UpdatedAt)
	})

	var groups []*CostGroupBreakdown
	for _, g := range byGroup {
		groups = append(groups, g)
	}
	sort.Slice(groups, func(i, j int) bool {
		return groups[i].GroupName < groups[j].GroupName
	})

	var scanCp *CostScanSummary
	if s.data.CostScanState != nil && (!excludeSeed || len(byGroup) > 0) {
		cp := *s.data.CostScanState
		scanCp = &cp
	}
	return entries, groups, scanCp
}

// RunCostScan aggregates all cost items + optional 831 batch video items, recalculates missing video amounts
// at ¥0.28/sec, flags incomplete items as retry_pending, and updates CostScanState ("api-snapshot-v2").
func (s *Service) RunCostScan(actor Actor, groupFilter string, retryResolve bool, extItems []External831CostItem) (*CostScanSummary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	effectiveGroupFilter := normalizeCostGroupFilter(groupFilter, s.data.CostEntries)
	grpTarget := effectiveGroupFilter
	if grpTarget == "" {
		grpTarget = "1组"
	}

	// Merge any 831 video generation shots into CostEntries idempotently by VideoID
	existingVid := make(map[string]*CostLedgerEntry)
	for _, it := range s.data.CostEntries {
		if it != nil && it.VideoID != "" {
			existingVid[it.VideoID] = it
		}
	}
	for _, ext := range extItems {
		if ext.VideoID == "" {
			continue
		}
		if cur, ok := existingVid[ext.VideoID]; ok {
			if ext.DurationSec > 0 && cur.DurationSec <= 0 {
				cur.DurationSec = ext.DurationSec
				cur.Amount = roundMoney(ext.DurationSec * DefaultVideoUnitRate)
				cur.Status = "ok"
				cur.StatusLabel = costStatusLabel("ok")
				cur.ErrorNote = ""
				cur.UpdatedAt = now
			}
			continue
		}
		st := "ok"
		errNote := ""
		amt := roundMoney(ext.DurationSec * DefaultVideoUnitRate)
		if ext.Failed || ext.DurationSec <= 0 {
			st = "retry_pending"
			errNote = defaultStr(ext.FailReason, "视频时长待回读核验")
			amt = 0
		}
		id := "cost_" + randHex(6)
		created := &CostLedgerEntry{
			ID:            id,
			GroupName:     grpTarget,
			ProjectID:     defaultStr(ext.ProjectID, "831_SYNC"),
			ProjectName:   defaultStr(ext.ProjectName, "831联动剧集"),
			Chapter:       defaultStr(ext.Chapter, "01"),
			SceneOrder:    defaultStr(ext.SceneOrder, "01"),
			Category:      "video",
			CategoryLabel: costCategoryLabel("video"),
			VideoID:       ext.VideoID,
			Description:   ext.Description,
			DurationSec:   ext.DurationSec,
			UnitRate:      DefaultVideoUnitRate,
			Amount:        amt,
			Status:        st,
			StatusLabel:   costStatusLabel(st),
			ErrorNote:     errNote,
			GeneratedDate: defaultStr(ext.Date, now.Format("2006-01-02")),
			CreatedBy:     defaultStr(actor.DisplayName, "自动核算扫描"),
			UpdatedAt:     now,
		}
		s.data.CostEntries[id] = created
		existingVid[ext.VideoID] = created
	}

	projSet := make(map[string]bool)
	scannedItems := 0
	retryCount := 0
	totalAmt := 0.0

	for _, it := range s.data.CostEntries {
		if it == nil {
			continue
		}
		if effectiveGroupFilter != "" && it.GroupName != effectiveGroupFilter {
			continue
		}
		scannedItems++
		projSet[it.ProjectID+"|"+it.ProjectName] = true
		if it.Category == "video" && it.DurationSec > 0 && it.Amount <= 0 {
			it.UnitRate = DefaultVideoUnitRate
			it.Amount = roundMoney(it.DurationSec * DefaultVideoUnitRate)
		}
		if retryResolve && it.Status == "retry_pending" && it.DurationSec > 0 {
			it.Amount = roundMoney(it.DurationSec * it.UnitRate)
			it.Status = "ok"
			it.StatusLabel = costStatusLabel("ok")
			it.ErrorNote = ""
			it.UpdatedAt = now
		} else if it.Category == "video" && it.DurationSec <= 0 && it.Amount <= 0 {
			it.Status = "retry_pending"
			it.StatusLabel = costStatusLabel("retry_pending")
			if it.ErrorNote == "" {
				it.ErrorNote = "缺少有效成片秒数，待重试扫描"
			}
		}
		if it.Status == "retry_pending" || it.Status == "anomaly" {
			retryCount++
		}
		totalAmt = roundMoney(totalAmt + it.Amount)
	}

	note := fmt.Sprintf("全剧集金额汇总扫描完成：共核算 %d 个剧集项目 / %d 条明细，总金额 ¥%.2f", len(projSet), scannedItems, totalAmt)
	if retryCount > 0 {
		note += fmt.Sprintf("（含 %d 项待重试/异常核对）", retryCount)
	}
	summary := &CostScanSummary{
		CalculationVersion: "api-snapshot-v2",
		LastScanSlot:       now.Format("2006-01-02") + "-manual-scan",
		LastCompletedAt:    now,
		RunnerName:         defaultStr(actor.DisplayName, actor.UserID),
		ScannedProjects:    len(projSet),
		ScannedItems:       scannedItems,
		RetryPendingCount:  retryCount,
		TotalAmount:        totalAmt,
		SummaryNote:        note,
	}
	s.data.CostScanState = summary
	_ = s.saveLocked()
	cp := *summary
	return &cp, nil
}

func sanitizeSafeExportDateToken(raw string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		if (r >= '0' && r <= '9') || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func sanitizeCSVCell(val string) string {
	if val == "" {
		return ""
	}
	isDangerStart := func(b byte) bool {
		return b == '=' || b == '+' || b == '-' || b == '@' || b == '\t' || b == '\r'
	}
	if isDangerStart(val[0]) {
		return "'" + val
	}
	trimmed := strings.TrimLeft(val, " \t\r\n")
	if trimmed != "" && isDangerStart(trimmed[0]) {
		return "'" + val
	}
	return val
}

func (s *Service) ExportCostReport(format, dateFilter, groupFilter string) ([]byte, string, string, error) {
	entries, groups, scan := s.ListCostLedger(groupFilter, dateFilter, "")
	dayLabel := sanitizeSafeExportDateToken(dateFilter)
	if dayLabel == "" {
		dayLabel = time.Now().Format("2006-01-02")
	}
	fmtLower := strings.ToLower(strings.TrimSpace(format))

	if fmtLower == "html" {
		var totalSec, totalAmt float64
		retryCnt := 0
		byProj := make(map[string][]*CostLedgerEntry)
		var projOrder []string
		for _, e := range entries {
			totalSec += e.DurationSec
			totalAmt += e.Amount
			if e.Status != "ok" {
				retryCnt++
			}
			key := e.ProjectName + " (" + e.GroupName + ")"
			if _, ok := byProj[key]; !ok {
				projOrder = append(projOrder, key)
			}
			byProj[key] = append(byProj[key], e)
		}
		sort.Strings(projOrder)

		var sb strings.Builder
		sb.WriteString("<!doctype html><html lang='zh-CN'><meta charset='utf-8'><meta name='viewport' content='width=device-width,initial-scale=1'>")
		sb.WriteString("<title>每日成本核算汇总日报 - " + html.EscapeString(dayLabel) + "</title>")
		sb.WriteString("<style>body{font:15px/1.6 'Microsoft YaHei',sans-serif;max-width:1260px;margin:32px auto;padding:0 24px;background:#f4f7f5;color:#183c30}h1{font-size:26px}section,.hero{background:#fff;padding:22px;border-radius:12px;margin:18px 0;border:1px solid #dce6e0}table{width:100%;border-collapse:collapse;background:#fff}td,th{padding:9px 10px;border-bottom:1px solid #dce6e0;text-align:left}th{background:#e8f4ec}.money{color:#087e50;font-weight:700}.warn{color:#b45309;font-weight:600}</style><body>")
		sb.WriteString(fmt.Sprintf("<h1>%s 剧集成本核算汇总日报 · 共 %d 条明细 · %.1f 秒 · ¥%.2f</h1>", html.EscapeString(dayLabel), len(entries), totalSec, totalAmt))
		sb.WriteString("<div class='hero'><b>核算标准说明：生视频统一基准价 15 秒 ¥4.20（即 ¥0.28/秒），含画布算力、TTS配音与人力制作分账。</b>")
		if scan != nil {
			sb.WriteString(fmt.Sprintf("<p>最近全量扫描版本：<code>%s</code> · 执行人：%s · 待重试项：<span class='warn'>%d 项</span></p>", html.EscapeString(scan.CalculationVersion), html.EscapeString(scan.RunnerName), retryCnt))
		}
		sb.WriteString("</div>")

		sb.WriteString("<section><h2>一、各制作组汇总统计</h2><table><tr><th>制作组</th><th>明细条数</th><th>累计秒数</th><th>生视频</th><th>画布算力</th><th>配音音频</th><th>人力成本</th><th>合计金额</th><th>待重试</th></tr>")
		for _, g := range groups {
			sb.WriteString(fmt.Sprintf("<tr><td><b>%s</b></td><td>%d</td><td>%.1fs</td><td>¥%.2f</td><td>¥%.2f</td><td>¥%.2f</td><td>¥%.2f</td><td class='money'>¥%.2f</td><td>%d</td></tr>",
				html.EscapeString(g.GroupName), g.ItemCount, g.TotalSeconds, g.VideoAmount, g.ComputeAmount, g.TTSAmount, g.LaborAmount, g.TotalAmount, g.RetryPendingCount))
		}
		sb.WriteString("</table></section>")

		for _, pk := range projOrder {
			rows := byProj[pk]
			var pSum float64
			for _, r := range rows {
				pSum += r.Amount
			}
			sb.WriteString(fmt.Sprintf("<section><h2>%s · 小计 ¥%.2f</h2><table><tr><th>日期</th><th>章节/镜号</th><th>类别</th><th>描述与视频ID</th><th>时长</th><th>单价</th><th>金额</th><th>状态</th></tr>", html.EscapeString(pk), pSum))
			for _, r := range rows {
				sb.WriteString(fmt.Sprintf("<tr><td>%s</td><td>%s / #%s</td><td>%s</td><td>%s %s</td><td>%.1fs</td><td>¥%.2f</td><td class='money'>¥%.2f</td><td class='%s'>%s %s</td></tr>",
					html.EscapeString(r.GeneratedDate),
					html.EscapeString(r.Chapter),
					html.EscapeString(r.SceneOrder),
					html.EscapeString(r.CategoryLabel),
					html.EscapeString(r.Description),
					html.EscapeString(r.VideoID),
					r.DurationSec,
					r.UnitRate,
					r.Amount,
					map[bool]string{true: "warn", false: ""}[r.Status != "ok"],
					html.EscapeString(r.StatusLabel),
					html.EscapeString(r.ErrorNote),
				))
			}
			sb.WriteString("</table></section>")
		}
		sb.WriteString("</body></html>")
		return []byte(sb.String()), dayLabel + "-每日成本核算汇总日报.html", "text/html; charset=utf-8", nil
	}

	// Default CSV export (with UTF-8 BOM for Excel on Windows!)
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"日期", "制作组", "项目编号", "剧集名称", "章节", "分镜号", "费用类别", "视频/任务标识", "描述说明", "时长(秒)", "单价(元)", "金额(元)", "状态", "异常备注"})
	for _, r := range entries {
		_ = w.Write([]string{
			sanitizeCSVCell(r.GeneratedDate),
			sanitizeCSVCell(r.GroupName),
			sanitizeCSVCell(r.ProjectID),
			sanitizeCSVCell(r.ProjectName),
			sanitizeCSVCell(r.Chapter),
			sanitizeCSVCell(r.SceneOrder),
			sanitizeCSVCell(r.CategoryLabel),
			sanitizeCSVCell(r.VideoID),
			sanitizeCSVCell(r.Description),
			fmt.Sprintf("%.2f", r.DurationSec),
			fmt.Sprintf("%.2f", r.UnitRate),
			fmt.Sprintf("%.2f", r.Amount),
			sanitizeCSVCell(r.StatusLabel),
			sanitizeCSVCell(r.ErrorNote),
		})
	}
	w.Flush()
	return buf.Bytes(), dayLabel + "-剧集费用核算台账.csv", "text/csv; charset=utf-8", w.Error()
}

// ============================================================================
// 4. Bug Feedback & Admin Reply Receipt Center (BugReportStore.cs)
// ============================================================================

type BugScreenshot struct {
	FileID       string    `json:"fileId"`
	OwnerUserID  string    `json:"ownerUserId"`
	OriginalName string    `json:"originalName"`
	ContentType  string    `json:"contentType"`
	SizeBytes    int64     `json:"sizeBytes"`
	URL          string    `json:"url"`
	CreatedAt    time.Time `json:"createdAt"`
}

type BugReport struct {
	ID                string          `json:"id"`
	AuthorID          string          `json:"authorId"`
	AuthorUsername    string          `json:"authorUsername"`
	AuthorName        string          `json:"authorName"`
	GroupName         string          `json:"groupName"`
	Title             string          `json:"title"`
	Module            string          `json:"module"`
	Severity          string          `json:"severity,omitempty"`      // low | normal | high | critical
	ContactWay        string          `json:"contactWay,omitempty"`    // optional WeChat / phone / email
	ClientSurface     string          `json:"clientSurface,omitempty"` // website | desktop_app | workspace_web
	Steps             string          `json:"steps"`
	DiagSummary       string          `json:"diagSummary"`
	Screenshots       []BugScreenshot `json:"screenshots"`
	Status            string          `json:"status"` // open | in_progress | fixed | closed
	StatusLabel       string          `json:"statusLabel"`
	AdminReply        string          `json:"adminReply,omitempty"`
	RepliedBy         string          `json:"repliedBy,omitempty"`
	RepliedAt         *time.Time      `json:"repliedAt,omitempty"`
	AuthorUnreadReply bool            `json:"authorUnreadReply"`
	CreatedAt         time.Time       `json:"createdAt"`
	UpdatedAt         time.Time       `json:"updatedAt"`
}

type SubmitBugReportInput struct {
	Title         string   `json:"title"`
	Module        string   `json:"module"`
	Severity      string   `json:"severity"`
	ContactWay    string   `json:"contactWay"`
	ClientSurface string   `json:"clientSurface"`
	GroupName     string   `json:"groupName"`
	Steps         string   `json:"steps"`
	DiagSummary   string   `json:"diagSummary"`
	ScreenshotIDs []string `json:"screenshotIds"`
}

type ReplyBugReportInput struct {
	ReportID string `json:"reportId"`
	Status   string `json:"status"` // open | in_progress | fixed | closed
	Reply    string `json:"reply"`
}

func bugStatusLabel(st string) string {
	switch st {
	case "fixed":
		return "已修复"
	case "in_progress":
		return "处理中"
	case "closed":
		return "已归档"
	default:
		return "待处理"
	}
}

func normalizeBugSeverity(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "low", "suggestion", "建议":
		return "low"
	case "high", "重要":
		return "high"
	case "critical", "urgent", "紧急":
		return "critical"
	default:
		return "normal"
	}
}

func validateBugImageMagic(ext string, data []byte) (string, bool) {
	switch ext {
	case ".png":
		return "image/png", len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a})
	case ".jpg", ".jpeg":
		return "image/jpeg", len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff
	case ".gif":
		return "image/gif", len(data) >= 6 && (bytes.Equal(data[:6], []byte("GIF87a")) || bytes.Equal(data[:6], []byte("GIF89a")))
	case ".webp":
		return "image/webp", len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP"))
	case ".bmp":
		return "image/bmp", len(data) >= 14 && data[0] == 'B' && data[1] == 'M'
	default:
		return "", false
	}
}

func (s *Service) UploadBugScreenshot(actor Actor, originalName string, r io.Reader) (*BugScreenshot, error) {
	uid, err := s.checkPersonalAccess(actor, "")
	if err != nil {
		return nil, err
	}
	limited := io.LimitReader(r, MaxBugScreenshotBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, ErrMediaInvalid
	}
	if int64(len(data)) > MaxBugScreenshotBytes {
		return nil, fmt.Errorf("%w: 单张问题截图不能超过 10MB", ErrMediaTooLarge)
	}
	cleanOrig := filepath.Base(strings.ReplaceAll(strings.TrimSpace(originalName), `\`, "/"))
	ext := strings.ToLower(filepath.Ext(cleanOrig))
	if ext == "" {
		ext = ".png"
	}
	cType, ok := validateBugImageMagic(ext, data)
	if !ok {
		return nil, ErrMediaInvalid
	}
	if ext == ".jpeg" {
		ext = ".jpg"
	}

	fileID := "bugimg_" + randHex(10) + ext
	fullPath := filepath.Join(s.bugMediaDir, fileID)
	if err := os.WriteFile(fullPath, data, 0o600); err != nil {
		return nil, err
	}
	shot := &BugScreenshot{
		FileID:       fileID,
		OwnerUserID:  uid,
		OriginalName: cleanOrig,
		ContentType:  cType,
		SizeBytes:    int64(len(data)),
		URL:          "/api/v1/studio/bug-reports/media/" + fileID,
		CreatedAt:    time.Now(),
	}
	s.mu.Lock()
	s.data.BugMedia[fileID] = cloneJSON(shot)
	_ = s.saveLocked()
	s.mu.Unlock()
	return shot, nil
}

// legacyCanvasBugModule 是花花画布改名前的反馈分类。旧反馈库里不改；旧客户端和旧网页仍会提交它。
const (
	legacyCanvasBugModule = "影策协作无限画布"
	canvasBugModule       = "花花画布"
)

// displayBugModule 把旧分类换成现在的名字，新旧反馈因此显示一致、能一起筛选。
func displayBugModule(module string) string {
	if strings.TrimSpace(module) == legacyCanvasBugModule {
		return canvasBugModule
	}
	return module
}

// bugReportView 返回给界面的副本，不改库里的原值。
func bugReportView(rep *BugReport) *BugReport {
	cp := cloneJSON(rep)
	cp.Module = displayBugModule(cp.Module)
	return cp
}

func (s *Service) SubmitBugReport(actor Actor, in SubmitBugReportInput) (*BugReport, error) {
	uid, err := s.checkPersonalAccess(actor, "")
	if err != nil {
		return nil, err
	}
	title := strings.TrimSpace(in.Title)
	steps := strings.TrimSpace(in.Steps)
	if title == "" || steps == "" {
		return nil, fmt.Errorf("%w: 问题标题与详细复现步骤均为必填项", ErrStudioBadInput)
	}
	if len([]rune(title)) > 150 || len([]rune(steps)) > 10000 {
		return nil, fmt.Errorf("%w: 标题最多150字，详细描述最多10000字", ErrStudioBadInput)
	}
	if len(in.ScreenshotIDs) > 5 {
		return nil, fmt.Errorf("%w: 最多添加 5 张问题截图", ErrStudioBadInput)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	var shots []BugScreenshot
	for _, rawID := range in.ScreenshotIDs {
		fid := strings.TrimSpace(rawID)
		if fid == "" {
			continue
		}
		meta := s.data.BugMedia[fid]
		if meta == nil {
			return nil, fmt.Errorf("%w: 截图附件 %s 不存在", ErrStudioNotFound, fid)
		}
		if s.mode == "server" && meta.OwnerUserID != uid && !actor.IsAdmin {
			return nil, ErrStudioForbidden
		}
		shots = append(shots, *meta)
	}

	now := time.Now()
	rep := &BugReport{
		ID:             "bug_" + randHex(8),
		AuthorID:       uid,
		AuthorUsername: defaultStr(actor.Username, uid),
		AuthorName:     defaultStr(actor.DisplayName, uid),
		GroupName:      defaultStr(in.GroupName, "1组"),
		Title:          title,
		Module:         displayBugModule(defaultStr(in.Module, "工作台综合")),
		Severity:       normalizeBugSeverity(in.Severity),
		ContactWay:     strings.TrimSpace(in.ContactWay),
		ClientSurface:  strings.TrimSpace(in.ClientSurface),
		Steps:          steps,
		DiagSummary:    defaultStr(in.DiagSummary, "HuahuaToolbox v6.0.0 · "+s.mode),
		Screenshots:    shots,
		Status:         "open",
		StatusLabel:    bugStatusLabel("open"),
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	s.data.BugReports[rep.ID] = rep
	_ = s.saveLocked()
	return cloneJSON(rep), nil
}

func (s *Service) ListBugReports(actor Actor) (reports []*BugReport, unreadReplies []*BugReport, err error) {
	uid, err := s.checkPersonalAccess(actor, "")
	if err != nil {
		return nil, nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, rep := range s.data.BugReports {
		if rep == nil {
			continue
		}
		isAuthor := rep.AuthorID == uid
		if !actor.IsAdmin && !isAuthor {
			continue
		}
		cp := bugReportView(rep)
		reports = append(reports, cp)
		if isAuthor && cp.AuthorUnreadReply && strings.TrimSpace(cp.AdminReply) != "" {
			unreadReplies = append(unreadReplies, cp)
		}
	}
	sort.Slice(reports, func(i, j int) bool {
		return reports[i].UpdatedAt.After(reports[j].UpdatedAt)
	})
	sort.Slice(unreadReplies, func(i, j int) bool {
		return unreadReplies[i].UpdatedAt.After(unreadReplies[j].UpdatedAt)
	})
	return reports, unreadReplies, nil
}

func (s *Service) ReplyBugReport(actor Actor, in ReplyBugReportInput) (*BugReport, error) {
	if !actor.IsAdmin {
		return nil, fmt.Errorf("%w: 仅管理员可处理 Bug 反馈并发送修复回执", ErrStudioForbidden)
	}
	reply := strings.TrimSpace(in.Reply)
	if reply == "" || len([]rune(reply)) > 10000 {
		return nil, fmt.Errorf("%w: 请填写 1 至 10000 字的处理回执内容", ErrStudioBadInput)
	}
	st := strings.ToLower(strings.TrimSpace(in.Status))
	switch st {
	case "fixed", "已修复":
		st = "fixed"
	case "in_progress", "处理中":
		st = "in_progress"
	case "closed", "已归档":
		st = "closed"
	case "open", "待处理":
		st = "open"
	default:
		st = "fixed"
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	rep, ok := s.data.BugReports[strings.TrimSpace(in.ReportID)]
	if !ok || rep == nil {
		return nil, ErrStudioNotFound
	}
	now := time.Now()
	rep.Status = st
	rep.StatusLabel = bugStatusLabel(st)
	rep.AdminReply = reply
	rep.RepliedBy = defaultStr(actor.DisplayName, actor.UserID)
	rep.RepliedAt = &now
	rep.AuthorUnreadReply = true
	rep.UpdatedAt = now
	_ = s.saveLocked()
	return bugReportView(rep), nil
}

func (s *Service) AckBugReply(actor Actor, reportID string) error {
	uid, err := s.checkPersonalAccess(actor, "")
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rep, ok := s.data.BugReports[strings.TrimSpace(reportID)]
	if !ok || rep == nil {
		return ErrStudioNotFound
	}
	if rep.AuthorID != uid && !actor.IsAdmin {
		return ErrStudioForbidden
	}
	rep.AuthorUnreadReply = false
	_ = s.saveLocked()
	return nil
}

func (s *Service) ServeBugMedia(w http.ResponseWriter, r *http.Request, actor Actor, rawFileID string) error {
	uid, err := s.checkPersonalAccess(actor, "")
	if err != nil {
		return err
	}
	cleanID := filepath.Base(strings.TrimSpace(rawFileID))
	if !strings.HasPrefix(cleanID, "bugimg_") || strings.Contains(rawFileID, "..") || strings.Contains(rawFileID, "/") || strings.Contains(rawFileID, `\`) {
		return ErrStudioNotFound
	}
	s.mu.RLock()
	meta := s.data.BugMedia[cleanID]
	s.mu.RUnlock()
	if meta == nil {
		return ErrStudioNotFound
	}
	if !actor.IsAdmin && meta.OwnerUserID != uid {
		return ErrStudioForbidden
	}
	fullPath := filepath.Join(s.bugMediaDir, cleanID)
	f, err := os.Open(fullPath)
	if err != nil {
		return ErrStudioNotFound
	}
	defer f.Close()
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self'")
	w.Header().Set("Content-Type", meta.ContentType)
	http.ServeContent(w, r, cleanID, meta.CreatedAt, f)
	return nil
}

// ============================================================================
// 5. NAS Remote & Team Shared File Center (nas-files · Strict Traversal Guard)
// ============================================================================

type NASRemoteConfig struct {
	PortalURL     string    `json:"portalUrl"`
	SMBMountHint  string    `json:"smbMountHint"`
	LocalSyncHint string    `json:"localSyncHint"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

type NASFileItem struct {
	Name        string    `json:"name"`
	RelPath     string    `json:"relPath"`
	IsDir       bool      `json:"isDir"`
	SizeBytes   int64     `json:"sizeBytes"`
	DownloadURL string    `json:"downloadUrl,omitempty"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// ResolveSafeNASPath enforces strict sandbox containment inside s.nasRootDir.
// Any '..', encoded traversal, drive prefix, UNC path, leading '/' or '\' absolute path, null byte, or symlink escape returns ErrNASTraversal!
func (s *Service) ResolveSafeNASPath(rawRel string) (absPath, cleanRel string, err error) {
	return s.resolveSafeNASPathInternal(rawRel, false)
}

func (s *Service) resolveSafeNASPathInternal(rawRel string, allowRootSlash bool) (absPath, cleanRel string, err error) {
	trimmed := strings.TrimSpace(rawRel)
	lower := strings.ToLower(trimmed)
	if strings.Contains(lower, "%2e") ||
		strings.Contains(lower, "%2f") ||
		strings.Contains(lower, "%5c") ||
		strings.Contains(trimmed, ":") ||
		strings.ContainsRune(trimmed, 0) {
		return "", "", ErrNASTraversal
	}

	rootClean := filepath.Clean(s.nasRootDir)
	if trimmed == "" || trimmed == "." {
		return rootClean, "", nil
	}
	if trimmed == "/" && allowRootSlash {
		return rootClean, "", nil
	}
	// Reject any Unix/Windows absolute or UNC path starting with '/' or '\' (e.g. /etc/passwd, \\server\share, \Windows)
	if strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, `\`) {
		return "", "", ErrNASTraversal
	}

	normSlash := strings.ReplaceAll(trimmed, `\`, "/")
	for _, seg := range strings.Split(normSlash, "/") {
		if seg == ".." {
			return "", "", ErrNASTraversal
		}
	}
	normSlash = strings.Trim(normSlash, "/")
	if normSlash == "" || normSlash == "." {
		return rootClean, "", nil
	}

	target := filepath.Clean(filepath.Join(rootClean, filepath.FromSlash(normSlash)))
	relCheck, relErr := filepath.Rel(rootClean, target)
	if relErr != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(os.PathSeparator)) || filepath.IsAbs(relCheck) {
		return "", "", ErrNASTraversal
	}
	if !strings.HasPrefix(target, rootClean+string(os.PathSeparator)) {
		return "", "", ErrNASTraversal
	}

	// Symlink escape guard on existing ancestor
	if evalRoot, rErr := filepath.EvalSymlinks(rootClean); rErr == nil {
		checkPath := target
		for {
			if evalTarget, tErr := filepath.EvalSymlinks(checkPath); tErr == nil {
				if evalTarget != evalRoot && !strings.HasPrefix(evalTarget, evalRoot+string(os.PathSeparator)) {
					return "", "", ErrNASTraversal
				}
				break
			}
			parent := filepath.Dir(checkPath)
			if parent == checkPath {
				break
			}
			checkPath = parent
		}
	}

	return target, filepath.ToSlash(relCheck), nil
}

func sanitizeNASFileName(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.Contains(trimmed, "..") || strings.Contains(trimmed, "/") || strings.Contains(trimmed, `\`) || strings.Contains(trimmed, ":") || strings.ContainsRune(trimmed, 0) {
		return "", ErrNASTraversal
	}
	base := filepath.Base(trimmed)
	if base == "" || base == "." || base == ".." || strings.HasPrefix(base, ".") {
		return "", ErrNASTraversal
	}
	return base, nil
}

func (s *Service) ListNASFiles(relDir string) ([]NASFileItem, string, NASRemoteConfig, error) {
	absDir, cleanRel, err := s.resolveSafeNASPathInternal(relDir, true)
	if err != nil {
		return nil, "", NASRemoteConfig{}, err
	}
	info, statErr := os.Stat(absDir)
	if statErr != nil || !info.IsDir() {
		return nil, "", NASRemoteConfig{}, ErrStudioNotFound
	}
	entries, err := os.ReadDir(absDir)
	if err != nil {
		return nil, "", NASRemoteConfig{}, err
	}

	items := make([]NASFileItem, 0, len(entries))
	for _, ent := range entries {
		if strings.HasPrefix(ent.Name(), ".") {
			continue
		}
		fi, fErr := ent.Info()
		if fErr != nil {
			continue
		}
		itemRel := ent.Name()
		if cleanRel != "" {
			itemRel = cleanRel + "/" + ent.Name()
		}
		dlURL := ""
		if !ent.IsDir() {
			dlURL = "/api/v1/studio/nas/download?path=" + url.QueryEscape(itemRel)
		}
		items = append(items, NASFileItem{
			Name:        ent.Name(),
			RelPath:     itemRel,
			IsDir:       ent.IsDir(),
			SizeBytes:   fi.Size(),
			DownloadURL: dlURL,
			UpdatedAt:   fi.ModTime(),
		})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].IsDir != items[j].IsDir {
			return items[i].IsDir
		}
		return items[i].Name < items[j].Name
	})

	s.mu.RLock()
	cfg := NASRemoteConfig{
		PortalURL:     "https://quickconnect.cn/zzdy-nas",
		SMBMountHint:  `\\NAS-STUDIO\短剧项目\剧集素材共享`,
		LocalSyncHint: `D:\花花NAS素材`,
	}
	if s.data.NASConfig != nil {
		cfg = *s.data.NASConfig
	}
	s.mu.RUnlock()
	return items, cleanRel, cfg, nil
}

func (s *Service) MakeNASDir(actor Actor, relDir string) (string, error) {
	if s.mode == "server" && strings.TrimSpace(actor.UserID) == "" {
		return "", ErrStudioForbidden
	}
	if strings.TrimSpace(relDir) == "" {
		return "", fmt.Errorf("%w: 新建目录名称不能为空", ErrStudioBadInput)
	}
	absDir, cleanRel, err := s.ResolveSafeNASPath(relDir)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(absDir, 0o755); err != nil {
		return "", err
	}
	return cleanRel, nil
}

func (s *Service) UploadNASFile(actor Actor, relDir, rawFileName string, r io.Reader) (*NASFileItem, error) {
	if s.mode == "server" && strings.TrimSpace(actor.UserID) == "" {
		return nil, ErrStudioForbidden
	}
	absDir, cleanDirRel, err := s.ResolveSafeNASPath(relDir)
	if err != nil {
		return nil, err
	}
	safeName, err := sanitizeNASFileName(rawFileName)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(absDir, 0o755); err != nil {
		return nil, err
	}

	targetRel := safeName
	if cleanDirRel != "" {
		targetRel = cleanDirRel + "/" + safeName
	}
	absFile, finalRel, err := s.ResolveSafeNASPath(targetRel)
	if err != nil {
		return nil, err
	}

	tmp := absFile + "." + randHex(4) + ".tmp"
	outFile, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, err
	}
	copyBuf := make([]byte, 256*1024)
	written, copyErr := io.CopyBuffer(outFile, io.LimitReader(r, MaxNASUploadBytes+1), copyBuf)
	closeErr := outFile.Close()
	if copyErr != nil {
		_ = os.Remove(tmp)
		return nil, copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tmp)
		return nil, closeErr
	}
	if written > MaxNASUploadBytes {
		_ = os.Remove(tmp)
		return nil, fmt.Errorf("%w: 上传共享文件超过 128MB 上限", ErrMediaTooLarge)
	}
	if err := os.Rename(tmp, absFile); err != nil {
		_ = os.Remove(tmp)
		return nil, err
	}
	fi, _ := os.Stat(absFile)
	modAt := time.Now()
	if fi != nil {
		modAt = fi.ModTime()
	}
	return &NASFileItem{
		Name:        safeName,
		RelPath:     finalRel,
		IsDir:       false,
		SizeBytes:   written,
		DownloadURL: "/api/v1/studio/nas/download?path=" + url.QueryEscape(finalRel),
		UpdatedAt:   modAt,
	}, nil
}

func (s *Service) ServeNASDownload(w http.ResponseWriter, r *http.Request, actor Actor, rawPath string) error {
	if s.mode == "server" && strings.TrimSpace(actor.UserID) == "" {
		return ErrStudioForbidden
	}
	if strings.TrimSpace(rawPath) == "" {
		return ErrStudioBadInput
	}
	absFile, _, err := s.ResolveSafeNASPath(rawPath)
	if err != nil {
		return err
	}
	fi, err := os.Stat(absFile)
	if err != nil || fi.IsDir() {
		return ErrStudioNotFound
	}
	f, err := os.Open(absFile)
	if err != nil {
		return ErrStudioNotFound
	}
	defer f.Close()

	baseName := filepath.Base(absFile)
	safeASCII := strings.NewReplacer(`"`, "", "\r", "", "\n", "", `\`, "_", "/", "_").Replace(baseName)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, safeASCII, url.PathEscape(baseName)))
	http.ServeContent(w, r, baseName, fi.ModTime(), f)
	return nil
}

func validateNASPortalURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "https://quickconnect.cn/zzdy-nas", nil
	}
	if strings.ContainsAny(trimmed, " \t\r\n\x00\"'<>") {
		return "", fmt.Errorf("%w: NAS外网地址包含非法空白或控制字符", ErrStudioBadInput)
	}
	lower := strings.ToLower(trimmed)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return "", fmt.Errorf("%w: NAS外网地址必须以 http:// 或 https:// 开头", ErrStudioBadInput)
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", fmt.Errorf("%w: NAS外网地址格式无效", ErrStudioBadInput)
	}
	return parsed.String(), nil
}

func (s *Service) UpdateNASConfig(actor Actor, in NASRemoteConfig) (NASRemoteConfig, error) {
	if s.mode == "server" && !actor.IsAdmin {
		return NASRemoteConfig{}, ErrStudioForbidden
	}
	safePortalURL, err := validateNASPortalURL(in.PortalURL)
	if err != nil {
		return NASRemoteConfig{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg := &NASRemoteConfig{
		PortalURL:     safePortalURL,
		SMBMountHint:  defaultStr(in.SMBMountHint, `\\NAS-STUDIO\短剧项目\剧集素材共享`),
		LocalSyncHint: defaultStr(in.LocalSyncHint, `D:\花花NAS素材`),
		UpdatedAt:     time.Now(),
	}
	s.data.NASConfig = cfg
	_ = s.saveLocked()
	return *cfg, nil
}

// ============================================================================
// Seed M8 Defaults
// ============================================================================

func (s *Service) seedM8DefaultsIfEmpty() {
	s.mu.Lock()
	changed := false
	now := time.Now()
	today := now.Format("2006-01-02")

	if s.data.Announcement == nil {
		s.data.Announcement = &SystemAnnouncement{
			Version:     1,
			Title:       "花花工具箱 v6.0（兼容 v5.6.12 全量工作台）升级通知",
			Content:     "欢迎使用花花工具箱 6.0！\n1. 即时聊天已升级为最新版三栏独立窗口 + 12px 圆角左对齐气泡 + 独立表情面板 + 3分钟撤回规则。\n2. 831 助手已补齐「批量上传资产图」命名自动匹配，费用核算支持 ¥0.28/秒全量扫描与日报导出。\n3. 顶栏随时可提交「Bug反馈」，管理员处理回执将自动推送至您的桌面。",
			MarqueeText: "📢 花花工作室公告：v6.0 双模工作台已全量就绪 · 831 生视频按 ¥0.28/秒自动核算日报 · 剪映草稿认准 6.0.1.11779 · 18:30 准点保存草稿温馨下班！",
			PopupOnBoot: false, // becomes true whenever admin publishes a new announcement!
			UpdatedBy:   "系统管理员",
			UpdatedAt:   now,
		}
		changed = true
	}

	if len(s.data.CostEntries) == 0 {
		seeds := []*CostLedgerEntry{
			{
				ID: "cost_seed_01", GroupName: "1组", ProjectID: "831_901", ProjectName: "风雪断魂刀",
				Chapter: "30", SceneOrder: "01", Category: "video", CategoryLabel: "生视频算力",
				VideoID: "vid_901_30_01", Description: "破庙风雪拔剑对峙 15秒成片",
				DurationSec: 15, UnitRate: 0.28, Amount: 4.20, Status: "ok", StatusLabel: "已核算",
				GeneratedDate: today, CreatedBy: "组长·陈子昂", UpdatedAt: now.Add(-2 * time.Hour),
			},
			{
				ID: "cost_seed_02", GroupName: "1组", ProjectID: "831_901", ProjectName: "风雪断魂刀",
				Chapter: "30", SceneOrder: "02", Category: "tts", CategoryLabel: "配音音频",
				VideoID: "tts_901_30", Description: "第30集多角色 VoxCPM 克隆配音",
				DurationSec: 42, UnitRate: 0.08, Amount: 3.36, Status: "ok", StatusLabel: "已核算",
				GeneratedDate: today, CreatedBy: "配音·陆小棠", UpdatedAt: now.Add(-90 * time.Minute),
			},
			{
				ID: "cost_seed_03", GroupName: "2组", ProjectID: "831_908", ProjectName: "寒江孤影录",
				Chapter: "12", SceneOrder: "04", Category: "video", CategoryLabel: "生视频算力",
				VideoID: "vid_908_12_04", Description: "水上轻功追逐特写（平台时长回读超时）",
				DurationSec: 0, UnitRate: 0.28, Amount: 0, Status: "retry_pending", StatusLabel: "核算待重试",
				ErrorNote: "待重新扫描回读成片秒数", GeneratedDate: today, CreatedBy: "组长·苏沐晴", UpdatedAt: now.Add(-40 * time.Minute),
			},
			{
				ID: "cost_seed_04", GroupName: "4组", ProjectID: "831_915", ProjectName: "星河烬明",
				Chapter: "05", SceneOrder: "01", Category: "compute", CategoryLabel: "画布/生图算力",
				VideoID: "canvas_915_05", Description: "主角团三视图一致性锚点资产图生成",
				DurationSec: 10, UnitRate: 0.65, Amount: 6.50, Status: "ok", StatusLabel: "已核算",
				GeneratedDate: today, CreatedBy: "资产·林鹿", UpdatedAt: now.Add(-25 * time.Minute),
			},
		}
		for _, it := range seeds {
			s.data.CostEntries[it.ID] = it
		}
		s.data.CostScanState = &CostScanSummary{
			CalculationVersion: "api-snapshot-v2",
			LastScanSlot:       today + "-morning",
			LastCompletedAt:    now.Add(-20 * time.Minute),
			RunnerName:         "系统初检",
			ScannedProjects:    3,
			ScannedItems:       4,
			RetryPendingCount:  1,
			TotalAmount:        14.06,
			SummaryNote:        "包含 3 个剧集项目，1 项待重试核验",
		}
		changed = true
	}

	if s.data.NASConfig == nil {
		s.data.NASConfig = &NASRemoteConfig{
			PortalURL:     "https://quickconnect.cn/zzdy-nas",
			SMBMountHint:  `\\NAS-STUDIO\短剧项目\剧集素材共享`,
			LocalSyncHint: `D:\花花NAS素材`,
			UpdatedAt:     now,
		}
		changed = true
	}

	if changed {
		_ = s.saveLocked()
	}
	s.mu.Unlock()

	// Seed default NAS shared folders & readme guide inside sandboxed nasRootDir
	for _, sub := range []string{"01_剧集交接素材", "02_粗剪与分集工程包", "03_PSD封面与三视图资产"} {
		_ = os.MkdirAll(filepath.Join(s.nasRootDir, sub), 0o755)
	}
	readmePath := filepath.Join(s.nasRootDir, "README_NAS团队交接说明.txt")
	if _, err := os.Stat(readmePath); os.IsNotExist(err) {
		_ = os.WriteFile(readmePath, []byte("花花工作室 NAS 与团队共享文件中心\r\n1. 外网/居家请点击「打开 QuickConnect NAS 网页」登录 File Station 下载原片至本机磁盘后再混剪。\r\n2. 内网团队交接可直接在本页面新建剧集目录、上传分镜包/字幕稿并供同组成员安全下载。\r\n"), 0o600)
	}
}
