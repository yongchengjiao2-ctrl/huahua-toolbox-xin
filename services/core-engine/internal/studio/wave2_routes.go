package studio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ============================================================================
// Wave 2: DailyWork Templates / Receipts / Read-Ack, LeaveReminder & HTTP Routes
// ============================================================================

type actorContextKey struct{}

// WithActorContext attaches an authenticated studio.Actor onto r.Context() for RegisterWave2StudioRoutes.
func WithActorContext(ctx context.Context, actor Actor) context.Context {
	return context.WithValue(ctx, actorContextKey{}, actor)
}

func actorFromRequest(r *http.Request, mode string) Actor {
	if r != nil {
		if a, ok := r.Context().Value(actorContextKey{}).(Actor); ok && (a.UserID != "" || a.Username != "") {
			return a
		}
		if uid := strings.TrimSpace(r.Header.Get("X-Huahua-Actor-Id")); uid != "" {
			return Actor{
				UserID:      uid,
				Username:    defaultStr(r.Header.Get("X-Huahua-Actor-Username"), uid),
				DisplayName: defaultStr(r.Header.Get("X-Huahua-Actor-Name"), uid),
				IsAdmin:     strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Huahua-Actor-Admin")), "true") || r.Header.Get("X-Huahua-Actor-Admin") == "1",
			}
		}
	}
	if mode == "server" {
		return Actor{}
	}
	return Actor{
		UserID:      "local-admin",
		Username:    "local-admin",
		DisplayName: "本机创作者",
		IsAdmin:     true,
	}
}

// --- Daily Work Templates & Receipts ---

func defaultDailyTemplates(roleType string) []DailyWorkTemplateItem {
	if strings.EqualFold(strings.TrimSpace(roleType), "asset") {
		return []DailyWorkTemplateItem{
			{ID: "tpl_asset_1", RoleType: "asset", Phase: "asset", ScheduleTime: "前日18:00—12:00", Title: "831剧本一键下载 → 上传飞书文档 → 831一键生资产"},
			{ID: "tpl_asset_2", RoleType: "asset", Phase: "asset", ScheduleTime: "14:00", Title: "封面集数比例与横竖屏校验"},
			{ID: "tpl_asset_3", RoleType: "asset", Phase: "asset", ScheduleTime: "15:00", Title: "剧集分集工作流交付"},
			{ID: "tpl_asset_4", RoleType: "asset", Phase: "asset", ScheduleTime: "15:00", Title: "智能混剪（各 10 条）"},
			{ID: "tpl_asset_5", RoleType: "asset", Phase: "asset", ScheduleTime: "时间可修改", Title: "工作截图（人物 / 场景 / 道具 / 生物，共 8 张）"},
		}
	}
	return []DailyWorkTemplateItem{
		{ID: "tpl_anim_1", RoleType: "animator", Phase: "morning", ScheduleTime: "09:00—12:00", Title: "完成视频剪辑工作并上午提交"},
		{ID: "tpl_anim_2", RoleType: "animator", Phase: "afternoon", ScheduleTime: "13:00—18:30", Title: "核对资产、填写视频集数并点击核对通过"},
	}
}

func (s *Service) ListDailyTemplates(actor Actor, targetUserID, roleType string) ([]DailyWorkTemplateItem, error) {
	uid, err := s.checkPersonalAccess(actor, targetUserID)
	if err != nil {
		if s.mode == "server" && actor.IsAdmin && strings.TrimSpace(targetUserID) != "" {
			uid = strings.TrimSpace(targetUserID)
		} else {
			return nil, err
		}
	}
	s.mu.RLock()
	items := s.data.DailyTemplates[uid]
	s.mu.RUnlock()
	if len(items) == 0 {
		return defaultDailyTemplates(roleType), nil
	}
	out := make([]DailyWorkTemplateItem, len(items))
	copy(out, items)
	return out, nil
}

func (s *Service) SaveDailyTemplates(actor Actor, targetUserID string, items []DailyWorkTemplateItem) ([]DailyWorkTemplateItem, error) {
	uid := strings.TrimSpace(targetUserID)
	if uid == "" {
		uid = defaultStr(actor.UserID, "local-admin")
	}
	if s.mode == "server" {
		if strings.TrimSpace(actor.UserID) == "" {
			return nil, ErrStudioForbidden
		}
		if !actor.IsAdmin && uid != actor.UserID {
			return nil, ErrStudioForbidden
		}
	}
	clean := make([]DailyWorkTemplateItem, 0, len(items))
	for i, it := range items {
		t := strings.TrimSpace(it.Title)
		if t == "" {
			continue
		}
		id := strings.TrimSpace(it.ID)
		if id == "" {
			id = fmt.Sprintf("tpl_%s_%d", randHex(4), i+1)
		}
		clean = append(clean, DailyWorkTemplateItem{
			ID:           id,
			RoleType:     defaultStr(it.RoleType, "animator"),
			Phase:        defaultStr(it.Phase, "morning"),
			ScheduleTime: defaultStr(it.ScheduleTime, "09:00—18:30"),
			Title:        t,
			Detail:       strings.TrimSpace(it.Detail),
		})
	}
	s.mu.Lock()
	s.data.DailyTemplates[uid] = clean
	_ = s.saveLocked()
	s.mu.Unlock()
	return clean, nil
}

func (s *Service) ApplyDailyTemplatesForDate(actor Actor, targetUserID, targetName, dateStr, roleType string) ([]*DailyWorkTask, error) {
	uid := strings.TrimSpace(targetUserID)
	if uid == "" {
		uid = defaultStr(actor.UserID, "local-admin")
	}
	if s.mode == "server" {
		if strings.TrimSpace(actor.UserID) == "" {
			return nil, ErrStudioForbidden
		}
		if !actor.IsAdmin && uid != actor.UserID {
			return nil, ErrStudioForbidden
		}
	}
	day := defaultStr(dateStr, time.Now().Format("2006-01-02"))
	tpls, err := s.ListDailyTemplates(actor, uid, roleType)
	if err != nil {
		return nil, err
	}
	name := defaultStr(targetName, defaultStr(actor.DisplayName, uid))

	s.mu.Lock()
	defer s.mu.Unlock()
	existingTitles := make(map[string]bool)
	for _, t := range s.data.DailyTasks {
		if t != nil && t.Date == day && t.AssigneeID == uid {
			existingTitles[strings.TrimSpace(t.Title)] = true
		}
	}
	now := time.Now()
	var created []*DailyWorkTask
	for _, tpl := range tpls {
		if existingTitles[strings.TrimSpace(tpl.Title)] {
			continue
		}
		task := &DailyWorkTask{
			ID:           "dw_" + randHex(8),
			Date:         day,
			AssigneeID:   uid,
			AssigneeName: name,
			Title:        tpl.Title,
			Detail:       tpl.Detail,
			Priority:     "normal",
			Phase:        tpl.Phase,
			ScheduleTime: tpl.ScheduleTime,
			Revision:     1,
			UpdatedAt:    now,
		}
		task.recomputeStatus()
		s.data.DailyTasks[task.ID] = task
		created = append(created, cloneJSON(task))
	}
	if len(created) > 0 {
		_ = s.saveLocked()
	}
	return created, nil
}

// SubmitDailyReceipt records a formal phase receipt (work location/result + episodes count)
// matching original DailyWork.cs Submit().
func (s *Service) SubmitDailyReceipt(actor Actor, dateStr, phase, resultText, episodes string) (*DailyWorkReceipt, error) {
	if s.mode == "server" && strings.TrimSpace(actor.UserID) == "" {
		return nil, ErrStudioForbidden
	}
	res := strings.TrimSpace(resultText)
	if res == "" {
		return nil, fmt.Errorf("%w: 请填写作品位置或工作结果后再提交回执", ErrStudioBadInput)
	}
	ph := strings.ToLower(strings.TrimSpace(phase))
	switch ph {
	case "morning", "上午":
		ph = "morning"
	case "afternoon", "下午":
		ph = "afternoon"
	case "asset", "资产":
		ph = "asset"
	default:
		return nil, fmt.Errorf("%w: 无效的日报阶段 %q", ErrStudioBadInput, phase)
	}
	if ph == "afternoon" && strings.TrimSpace(episodes) == "" {
		return nil, fmt.Errorf("%w: 下午核对回执请填写已核对视频集数", ErrStudioBadInput)
	}

	day := defaultStr(dateStr, time.Now().Format("2006-01-02"))
	uid := defaultStr(actor.UserID, "local-admin")
	uname := defaultStr(actor.DisplayName, uid)
	now := time.Now()

	s.mu.Lock()
	defer s.mu.Unlock()
	rec := &DailyWorkReceipt{
		ID:          "dwr_" + randHex(6),
		Date:        day,
		UserID:      uid,
		UserName:    uname,
		Phase:       ph,
		ResultText:  res,
		Episodes:    strings.TrimSpace(episodes),
		SubmittedAt: now,
	}
	s.data.DailyReceipts[rec.ID] = rec
	// Also sync timestamp & result onto matching day tasks of this user
	for _, t := range s.data.DailyTasks {
		if t == nil || t.Date != day || t.AssigneeID != uid {
			continue
		}
		t.ResultText = res
		if strings.TrimSpace(episodes) != "" {
			t.Episodes = strings.TrimSpace(episodes)
		}
		if t.CheckedAt == nil {
			t.CheckedAt = &now
		}
		switch ph {
		case "morning":
			t.MorningSubmittedAt = &now
		case "afternoon":
			t.AfternoonVerifiedAt = &now
			t.VerifiedBy = uname
		case "asset":
			t.AssetSubmittedAt = &now
			t.AssetConfirmNote = res
		}
		t.UpdatedAt = now
		t.recomputeStatus()
	}
	_ = s.saveLocked()
	return cloneJSON(rec), nil
}

func (s *Service) ListDailyReceipts(actor Actor, dateFilter string) ([]*DailyWorkReceipt, error) {
	if s.mode == "server" && strings.TrimSpace(actor.UserID) == "" {
		return nil, ErrStudioForbidden
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*DailyWorkReceipt
	for _, r := range s.data.DailyReceipts {
		if r == nil {
			continue
		}
		if s.mode == "server" && !actor.IsAdmin && r.UserID != actor.UserID {
			continue
		}
		if dateFilter != "" && r.Date != dateFilter {
			continue
		}
		out = append(out, cloneJSON(r))
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].SubmittedAt.After(out[j].SubmittedAt)
	})
	return out, nil
}

// AckDailyReceipt marks an employee's daily receipt as read/acknowledged by an admin/team lead.
func (s *Service) AckDailyReceipt(actor Actor, receiptID string) (*DailyWorkReceipt, error) {
	if !actor.IsAdmin {
		return nil, fmt.Errorf("%w: 仅管理员或组长可执行日报回执已读确认", ErrStudioForbidden)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.data.DailyReceipts[strings.TrimSpace(receiptID)]
	if !ok || rec == nil {
		return nil, ErrStudioNotFound
	}
	now := time.Now()
	rec.ReadByAdmin = true
	rec.ReadByID = actor.UserID
	rec.ReadByName = defaultStr(actor.DisplayName, actor.UserID)
	rec.ReadAt = &now
	for _, t := range s.data.DailyTasks {
		if t != nil && t.Date == rec.Date && t.AssigneeID == rec.UserID {
			t.ReceiptAcked = true
			t.ReceiptAckedBy = rec.ReadByName
			t.ReceiptAckedAt = &now
		}
	}
	_ = s.saveLocked()
	return cloneJSON(rec), nil
}

// --- Leave / Off-Work Reminder Config ---

func defaultLeaveReminderConfig(userID string, endMin int) *LeaveReminderConfig {
	if endMin <= 0 || endMin > 1440 {
		endMin = 18*60 + 30
	}
	return &LeaveReminderConfig{
		UserID:        userID,
		Enabled:       true,
		EndMinute:     endMin,
		LeadMinutes:   5,
		AutoShutdown:  false, // Safety red-line: NEVER auto-shutdown unless user explicitly turns it on!
		FollowSalary:  true,
		SoundEnabled:  true,
		SnoozeMinutes: 10,
		UpdatedAt:     time.Now(),
	}
}

func (s *Service) GetLeaveReminderConfig(actor Actor, targetUserID string) (*LeaveReminderConfig, error) {
	uid, err := s.checkPersonalAccess(actor, targetUserID)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg := s.data.LeaveReminderConfigs[uid]
	if cfg == nil {
		endMin := 18*60 + 30
		if sal := s.data.SalaryConfigs[uid]; sal != nil && sal.EndMinute > 0 {
			endMin = sal.EndMinute
		}
		cfg = defaultLeaveReminderConfig(uid, endMin)
		s.data.LeaveReminderConfigs[uid] = cfg
		_ = s.saveLocked()
	}
	cp := *cfg
	if cp.FollowSalary {
		if sal := s.data.SalaryConfigs[uid]; sal != nil && sal.EndMinute > 0 {
			cp.EndMinute = sal.EndMinute
		}
	}
	return &cp, nil
}

func (s *Service) UpdateLeaveReminderConfig(actor Actor, in LeaveReminderConfig) (*LeaveReminderConfig, error) {
	uid, err := s.checkPersonalAccess(actor, in.UserID)
	if err != nil {
		return nil, err
	}
	endMin := in.EndMinute
	if endMin <= 0 {
		endMin = 18*60 + 30
	}
	if endMin > 1440 {
		return nil, fmt.Errorf("%w: 下班时刻必须在 00:01 至 24:00 之间", ErrStudioBadInput)
	}
	lead := in.LeadMinutes
	if lead <= 0 {
		lead = 5
	}
	if lead > 60 {
		lead = 60
	}
	snooze := in.SnoozeMinutes
	if snooze <= 0 {
		snooze = 10
	}
	if snooze > 60 {
		snooze = 60
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	cfg := &LeaveReminderConfig{
		UserID:        uid,
		Enabled:       in.Enabled,
		EndMinute:     endMin,
		LeadMinutes:   lead,
		AutoShutdown:  in.AutoShutdown,
		FollowSalary:  in.FollowSalary,
		SoundEnabled:  in.SoundEnabled,
		SnoozeMinutes: snooze,
		UpdatedAt:     time.Now(),
	}
	s.data.LeaveReminderConfigs[uid] = cfg
	if sal := s.data.SalaryConfigs[uid]; sal != nil {
		sal.ReminderEnabled = cfg.Enabled
	}
	if pref := s.data.UserPreferences[uid]; pref != nil {
		pref.OffWorkReminderEnabled = cfg.Enabled
	}
	_ = s.saveLocked()
	cp := *cfg
	return &cp, nil
}

// ============================================================================
// HTTP Route Registration Entrypoint for Core-Engine Wiring
// ============================================================================

func writeStudioJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeStudioHTTPErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNASTraversal):
		writeStudioJSON(w, http.StatusForbidden, map[string]any{
			"error":     err.Error(),
			"errorCode": "NAS_PATH_TRAVERSAL",
		})
	case errors.Is(err, ErrStudioForbidden):
		writeStudioJSON(w, http.StatusForbidden, map[string]any{"error": err.Error()})
	case errors.Is(err, ErrStudioNotFound):
		writeStudioJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
	case errors.Is(err, ErrMemoConflict):
		writeStudioJSON(w, http.StatusConflict, map[string]any{"error": err.Error()})
	case errors.Is(err, ErrMediaTooLarge):
		writeStudioJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": err.Error()})
	default:
		writeStudioJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
}

// RegisterWave2StudioRoutes exposes all Wave 2 R7 Studio endpoints on mux without conflicting
// with existing M5/M8 routes. Callers can pass an optional authWrap middleware.
func (s *Service) RegisterWave2StudioRoutes(mux *http.ServeMux, authWrap func(http.HandlerFunc) http.HandlerFunc) {
	wrap := func(h http.HandlerFunc) http.HandlerFunc {
		if authWrap != nil {
			return authWrap(h)
		}
		return h
	}

	// 1. Review Center: full-format folder scan, Range/FFmpeg streaming, snapshots, links, report export
	mux.HandleFunc("/api/v1/studio/reviews/local-folder", wrap(func(w http.ResponseWriter, r *http.Request) {
		actor := actorFromRequest(r, s.mode)
		folder := strings.TrimSpace(r.URL.Query().Get("folder"))
		if folder == "" && r.Method == http.MethodPost {
			var req struct {
				Folder string `json:"folder"`
			}
			_ = json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req)
			folder = req.Folder
		}
		resolved, items, err := s.ScanLocalReviewFolder(actor, folder)
		if err != nil {
			writeStudioHTTPErr(w, err)
			return
		}
		writeStudioJSON(w, http.StatusOK, map[string]any{
			"folder": resolved,
			"videos": items,
			"count":  len(items),
		})
	}))

	mux.HandleFunc("/api/v1/studio/reviews/local-stream", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeStudioJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "GET required"})
			return
		}
		q := r.URL.Query()
		if err := s.ServeLocalReviewVideo(w, r, actorFromRequest(r, s.mode), q.Get("path"), q.Get("transcode")); err != nil {
			writeStudioHTTPErr(w, err)
		}
	}))

	mux.HandleFunc("/api/v1/studio/reviews/links", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeStudioJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req struct {
			SessionID         string `json:"sessionId"`
			FeishuScriptURL   string `json:"feishuScriptUrl"`
			FeishuFeedbackURL string `json:"feishuFeedbackUrl"`
			LocalFolderPath   string `json:"localFolderPath"`
			VideoPath         string `json:"videoPath"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 128<<10)).Decode(&req); err != nil {
			writeStudioJSON(w, http.StatusBadRequest, map[string]any{"error": "审片链接参数无效"})
			return
		}
		sess, err := s.UpdateReviewSessionLinks(actorFromRequest(r, s.mode), req.SessionID, req.FeishuScriptURL, req.FeishuFeedbackURL, req.LocalFolderPath, req.VideoPath)
		if err != nil {
			writeStudioHTTPErr(w, err)
			return
		}
		writeStudioJSON(w, http.StatusOK, map[string]any{"session": sess})
	}))

	mux.HandleFunc("/api/v1/studio/reviews/snapshot", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeStudioJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 22<<20)
		if err := r.ParseMultipartForm(4 << 20); err != nil {
			writeStudioJSON(w, http.StatusBadRequest, map[string]any{"error": "截图上传表单无效: " + err.Error()})
			return
		}
		defer func() {
			if r.MultipartForm != nil {
				_ = r.MultipartForm.RemoveAll()
			}
		}()
		file, hdr, err := r.FormFile("file")
		if err != nil {
			writeStudioJSON(w, http.StatusBadRequest, map[string]any{"error": "缺少截图文件字段 file"})
			return
		}
		defer file.Close()
		ms, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("timestampMs")), 10, 64)
		shot, sess, err := s.SaveReviewSnapshot(
			actorFromRequest(r, s.mode),
			r.FormValue("sessionId"),
			ms,
			r.FormValue("note"),
			r.FormValue("localPath"),
			hdr.Filename,
			file,
		)
		if err != nil {
			writeStudioHTTPErr(w, err)
			return
		}
		writeStudioJSON(w, http.StatusOK, map[string]any{"snapshot": shot, "session": sess})
	}))

	mux.HandleFunc("/api/v1/studio/reviews/snapshot-media/", wrap(func(w http.ResponseWriter, r *http.Request) {
		fileID := strings.TrimPrefix(r.URL.Path, "/api/v1/studio/reviews/snapshot-media/")
		if err := s.ServeReviewSnapshotMedia(w, r, actorFromRequest(r, s.mode), fileID); err != nil {
			writeStudioHTTPErr(w, err)
		}
	}))

	mux.HandleFunc("/api/v1/studio/reviews/export", wrap(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		raw, name, ct, err := s.ExportReviewReport(actorFromRequest(r, s.mode), q.Get("sessionId"), q.Get("format"))
		if err != nil {
			writeStudioHTTPErr(w, err)
			return
		}
		safeASCII := strings.NewReplacer(`"`, "", "\r", "", "\n", "", `\`, "_", "/", "_").Replace(name)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, safeASCII, url.PathEscape(name)))
		_, _ = w.Write(raw)
	}))

	// 2. Memo & Knowledge Base v2: atomic rev save, 100MB upload with RemoveAll(), recycle bin, TXT/DOCX/PDF export
	mux.HandleFunc("/api/v1/studio/memos/v2/save", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeStudioJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req SaveMemoRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&req); err != nil {
			writeStudioJSON(w, http.StatusBadRequest, map[string]any{"error": "备忘录请求格式无效"})
			return
		}
		m, err := s.SaveMemo(actorFromRequest(r, s.mode), req)
		if err != nil {
			writeStudioHTTPErr(w, err)
			return
		}
		writeStudioJSON(w, http.StatusOK, map[string]any{"memo": m})
	}))

	mux.HandleFunc("/api/v1/studio/memos/v2/upload", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeStudioJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, MaxMemoAttachmentBytes+(2<<20))
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			writeStudioJSON(w, http.StatusBadRequest, map[string]any{"error": "知识库附件上传表单无效: " + err.Error()})
			return
		}
		defer func() {
			if r.MultipartForm != nil {
				_ = r.MultipartForm.RemoveAll()
			}
		}()
		file, hdr, err := r.FormFile("file")
		if err != nil {
			writeStudioJSON(w, http.StatusBadRequest, map[string]any{"error": "缺少附件字段 file"})
			return
		}
		defer file.Close()
		memoID := defaultStr(r.FormValue("memoId"), r.URL.Query().Get("memoId"))
		att, memo, err := s.UploadMemoAttachment(actorFromRequest(r, s.mode), memoID, hdr.Filename, file)
		if err != nil {
			writeStudioHTTPErr(w, err)
			return
		}
		writeStudioJSON(w, http.StatusOK, map[string]any{"attachment": att, "memo": memo})
	}))

	mux.HandleFunc("/api/v1/studio/memos/v2/trash", wrap(func(w http.ResponseWriter, r *http.Request) {
		actor := actorFromRequest(r, s.mode)
		if r.Method == http.MethodPost {
			var req struct {
				MemoID string `json:"memoId"`
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&req); err != nil {
				writeStudioJSON(w, http.StatusBadRequest, map[string]any{"error": "参数无效"})
				return
			}
			m, err := s.SoftDeleteMemo(actor, req.MemoID)
			if err != nil {
				writeStudioHTTPErr(w, err)
				return
			}
			writeStudioJSON(w, http.StatusOK, map[string]any{"memo": m})
			return
		}
		writeStudioJSON(w, http.StatusOK, map[string]any{"memos": s.ListTrashMemos(actor)})
	}))

	mux.HandleFunc("/api/v1/studio/memos/v2/restore", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeStudioJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req struct {
			MemoID string `json:"memoId"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&req)
		m, err := s.RestoreMemo(actorFromRequest(r, s.mode), req.MemoID)
		if err != nil {
			writeStudioHTTPErr(w, err)
			return
		}
		writeStudioJSON(w, http.StatusOK, map[string]any{"memo": m})
	}))

	mux.HandleFunc("/api/v1/studio/memos/v2/empty-trash", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeStudioJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		purged, err := s.EmptyMemoTrash(actorFromRequest(r, s.mode))
		if err != nil {
			writeStudioHTTPErr(w, err)
			return
		}
		writeStudioJSON(w, http.StatusOK, map[string]any{"purged": purged})
	}))

	mux.HandleFunc("/api/v1/studio/memos/v2/export", wrap(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		raw, name, ct, err := s.ExportMemo(actorFromRequest(r, s.mode), q.Get("id"), q.Get("format"))
		if err != nil {
			writeStudioHTTPErr(w, err)
			return
		}
		safeASCII := strings.NewReplacer(`"`, "", "\r", "", "\n", "", `\`, "_", "/", "_").Replace(name)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, safeASCII, url.PathEscape(name)))
		_, _ = w.Write(raw)
	}))

	// 3. Enterprise NAS v2: Mount Whitelist, Dual-Active 221/220 Probe, Streaming Upload & Escaped Download
	mux.HandleFunc("/api/v1/studio/nas/v2/mounts", wrap(func(w http.ResponseWriter, r *http.Request) {
		actor := actorFromRequest(r, s.mode)
		if r.Method == http.MethodPost {
			var req struct {
				Name     string `json:"name"`
				RootPath string `json:"rootPath"`
				ReadOnly bool   `json:"readOnly"`
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
				writeStudioJSON(w, http.StatusBadRequest, map[string]any{"error": "挂载配置无效"})
				return
			}
			m, err := s.AddNASMount(actor, req.Name, req.RootPath, req.ReadOnly)
			if err != nil {
				writeStudioHTTPErr(w, err)
				return
			}
			writeStudioJSON(w, http.StatusOK, map[string]any{"mount": m, "mounts": s.ListNASMounts()})
			return
		}
		writeStudioJSON(w, http.StatusOK, map[string]any{
			"mounts":     s.ListNASMounts(),
			"dualActive": s.GetDualActiveNASStatus(),
		})
	}))

	mux.HandleFunc("/api/v1/studio/nas/v2/mounts/remove", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeStudioJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req struct {
			MountID string `json:"mountId"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&req)
		if err := s.RemoveNASMount(actorFromRequest(r, s.mode), req.MountID); err != nil {
			writeStudioHTTPErr(w, err)
			return
		}
		writeStudioJSON(w, http.StatusOK, map[string]any{"ok": true, "mounts": s.ListNASMounts()})
	}))

	mux.HandleFunc("/api/v1/studio/nas/v2/dual-active", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var req struct {
				Group string `json:"group"`
			}
			_ = json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&req)
			st := s.ProbeDualActiveNAS(req.Group, 2500*time.Millisecond)
			writeStudioJSON(w, http.StatusOK, map[string]any{"dualActive": st})
			return
		}
		writeStudioJSON(w, http.StatusOK, map[string]any{"dualActive": s.GetDualActiveNASStatus()})
	}))

	mux.HandleFunc("/api/v1/studio/nas/v2/list", wrap(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		items, curDir, mount, cfg, err := s.ListNASFilesInMount(q.Get("mountId"), q.Get("dir"))
		if err != nil {
			writeStudioHTTPErr(w, err)
			return
		}
		writeStudioJSON(w, http.StatusOK, map[string]any{
			"mount":      mount,
			"currentDir": curDir,
			"items":      items,
			"config":     cfg,
			"mounts":     s.ListNASMounts(),
			"dualActive": s.GetDualActiveNASStatus(),
		})
	}))

	mux.HandleFunc("/api/v1/studio/nas/v2/mkdir", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeStudioJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req struct {
			MountID string `json:"mountId"`
			Dir     string `json:"dir"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
			writeStudioJSON(w, http.StatusBadRequest, map[string]any{"error": "参数无效"})
			return
		}
		created, err := s.MakeNASDirInMount(actorFromRequest(r, s.mode), req.MountID, req.Dir)
		if err != nil {
			writeStudioHTTPErr(w, err)
			return
		}
		writeStudioJSON(w, http.StatusOK, map[string]any{"dir": created})
	}))

	mux.HandleFunc("/api/v1/studio/nas/v2/upload", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeStudioJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, MaxNASUploadBytes+(2<<20))
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			writeStudioJSON(w, http.StatusBadRequest, map[string]any{"error": "共享文件上传表单无效: " + err.Error()})
			return
		}
		defer func() {
			if r.MultipartForm != nil {
				_ = r.MultipartForm.RemoveAll()
			}
		}()
		file, hdr, err := r.FormFile("file")
		if err != nil {
			writeStudioJSON(w, http.StatusBadRequest, map[string]any{"error": "缺少上传文件字段 file"})
			return
		}
		defer file.Close()
		mountID := defaultStr(r.FormValue("mountId"), r.URL.Query().Get("mountId"))
		dir := defaultStr(r.FormValue("dir"), r.URL.Query().Get("dir"))
		if dir == "." {
			dir = ""
		}
		item, err := s.UploadNASFileInMount(actorFromRequest(r, s.mode), mountID, dir, hdr.Filename, file)
		if err != nil {
			writeStudioHTTPErr(w, err)
			return
		}
		writeStudioJSON(w, http.StatusOK, map[string]any{"item": item})
	}))

	mux.HandleFunc("/api/v1/studio/nas/v2/download", wrap(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if err := s.ServeNASDownloadInMount(w, r, actorFromRequest(r, s.mode), q.Get("mountId"), q.Get("path")); err != nil {
			writeStudioHTTPErr(w, err)
		}
	}))

	// 4. Drama Metrics v2: Hongguo _ROUTER_DATA Fetcher & 30-Day Renewal Alerts
	mux.HandleFunc("/api/v1/studio/drama-metrics/v2/fetch-hongguo", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeStudioJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req HongguoFetchRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 128<<10)).Decode(&req); err != nil {
			writeStudioJSON(w, http.StatusBadRequest, map[string]any{"error": "红果采集参数无效"})
			return
		}
		res, saved, err := s.Reports(reportUser(r)).FetchHongguoMetrics(r.Context(), req)
		if err != nil {
			writeStudioHTTPErr(w, err)
			return
		}
		writeStudioJSON(w, http.StatusOK, map[string]any{"fetched": res, "drama": saved})
	}))

	mux.HandleFunc("/api/v1/studio/drama-metrics/v2/renewal-alerts", wrap(func(w http.ResponseWriter, r *http.Request) {
		days, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("days")))
		if days <= 0 {
			days = 30
		}
		alerts := s.Reports(reportUser(r)).ListDramaRenewalAlerts(time.Now(), days)
		writeStudioJSON(w, http.StatusOK, map[string]any{
			"windowDays": days,
			"alerts":     alerts,
			"count":      len(alerts),
		})
	}))

	mux.HandleFunc("/api/v1/studio/drama-metrics/v2/meta", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeStudioJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req UpdateDramaMetaInput
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
			writeStudioJSON(w, http.StatusBadRequest, map[string]any{"error": "剧目元数据参数无效"})
			return
		}
		d, err := s.Reports(reportUser(r)).UpdateDramaMeta(req)
		if err != nil {
			writeStudioHTTPErr(w, err)
			return
		}
		writeStudioJSON(w, http.StatusOK, map[string]any{"drama": d})
	}))

	// 4b. Live Multi-Platform Drama Search Collect (works WITH or WITHOUT share links) + Home Cockpit + Live Hongguo Hot
	mux.HandleFunc("/api/v1/studio/drama-metrics/v2/search-collect", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeStudioJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req LiveDramaCollectRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 128<<10)).Decode(&req); err != nil {
			writeStudioJSON(w, http.StatusBadRequest, map[string]any{"error": "剧集全网采集参数无效"})
			return
		}
		res, saved, err := s.Reports(reportUser(r)).SearchAndCollectDramaMetrics(r.Context(), req)
		if err != nil {
			writeStudioHTTPErr(w, err)
			return
		}
		writeStudioJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"fetched": res,
			"drama":   saved,
		})
	}))

	mux.HandleFunc("/api/v1/studio/drama-metrics/v2/collect-all", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeStudioJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		results, matched := s.Reports(reportUser(r)).CollectAllRegisteredDramas(r.Context())
		writeStudioJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"total":    len(results),
			"matched":  matched,
			"results":  results,
			"myDramas": s.Reports(reportUser(r)).ListUnifiedMyDramas(),
		})
	}))

	mux.HandleFunc("/api/v1/studio/hongguo-hot", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodPost {
			writeStudioJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "GET/POST required"})
			return
		}
		force := r.Method == http.MethodPost || r.URL.Query().Get("refresh") == "1"
		snap, err := FetchHongguoHotRankings(r.Context(), force)
		if err != nil {
			writeStudioJSON(w, http.StatusOK, map[string]any{
				"ok":       false,
				"error":    err.Error(),
				"sections": map[string][]HongguoHotDrama{"all": {}, "human": {}, "comic": {}, "ai": {}},
				"allItems": []HongguoHotDrama{},
			})
			return
		}
		writeStudioJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"fetchedAt": snap.FetchedAt.Format(time.RFC3339),
			"sections":  snap.Sections,
			"allItems":  snap.AllItems,
		})
	}))

	mux.HandleFunc("/api/v1/studio/home-dashboard", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeStudioJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "GET required"})
			return
		}
		actor := actorFromRequest(r, s.mode)
		writeStudioJSON(w, http.StatusOK, s.BuildHomeDashboard(actor))
	}))

	// 5. Cost Ledger v2: Real ffprobe Folder Scanner & 831 Remote Duration Import
	mux.HandleFunc("/api/v1/studio/cost-ledger/v2/scan-folder", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeStudioJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req CostFolderScanRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 128<<10)).Decode(&req); err != nil {
			writeStudioJSON(w, http.StatusBadRequest, map[string]any{"error": "目录扫描参数无效"})
			return
		}
		res, err := s.ScanLocalCostFolder(r.Context(), actorFromRequest(r, s.mode), req)
		if err != nil {
			writeStudioHTTPErr(w, err)
			return
		}
		writeStudioJSON(w, http.StatusOK, map[string]any{"result": res})
	}))

	mux.HandleFunc("/api/v1/studio/cost-ledger/v2/import-831", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeStudioJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req struct {
			GroupName string                  `json:"groupName"`
			Items     []Import831DurationItem `json:"items"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&req); err != nil {
			writeStudioJSON(w, http.StatusBadRequest, map[string]any{"error": "831 时长导入格式无效"})
			return
		}
		summary, err := s.Import831DurationItems(actorFromRequest(r, s.mode), req.GroupName, req.Items)
		if err != nil {
			writeStudioHTTPErr(w, err)
			return
		}
		writeStudioJSON(w, http.StatusOK, map[string]any{"scan": summary})
	}))

	// 6. Daily Work v2: Templates, Phase Receipts, Admin Read-Ack
	mux.HandleFunc("/api/v1/studio/daily-work/v2/templates", wrap(func(w http.ResponseWriter, r *http.Request) {
		actor := actorFromRequest(r, s.mode)
		if r.Method == http.MethodPost {
			var req struct {
				UserID   string                  `json:"userId"`
				UserName string                  `json:"userName"`
				Date     string                  `json:"date"`
				RoleType string                  `json:"roleType"`
				Apply    bool                    `json:"apply"`
				Items    []DailyWorkTemplateItem `json:"items"`
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&req); err != nil {
				writeStudioJSON(w, http.StatusBadRequest, map[string]any{"error": "模板参数无效"})
				return
			}
			if req.Apply {
				created, err := s.ApplyDailyTemplatesForDate(actor, req.UserID, req.UserName, req.Date, req.RoleType)
				if err != nil {
					writeStudioHTTPErr(w, err)
					return
				}
				writeStudioJSON(w, http.StatusOK, map[string]any{"created": created, "count": len(created)})
				return
			}
			saved, err := s.SaveDailyTemplates(actor, req.UserID, req.Items)
			if err != nil {
				writeStudioHTTPErr(w, err)
				return
			}
			writeStudioJSON(w, http.StatusOK, map[string]any{"templates": saved})
			return
		}
		q := r.URL.Query()
		tpls, err := s.ListDailyTemplates(actor, q.Get("userId"), q.Get("roleType"))
		if err != nil {
			writeStudioHTTPErr(w, err)
			return
		}
		writeStudioJSON(w, http.StatusOK, map[string]any{"templates": tpls})
	}))

	mux.HandleFunc("/api/v1/studio/daily-work/v2/receipt", wrap(func(w http.ResponseWriter, r *http.Request) {
		actor := actorFromRequest(r, s.mode)
		if r.Method == http.MethodPost {
			var req struct {
				Date       string `json:"date"`
				Phase      string `json:"phase"`
				ResultText string `json:"resultText"`
				Episodes   string `json:"episodes"`
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 128<<10)).Decode(&req); err != nil {
				writeStudioJSON(w, http.StatusBadRequest, map[string]any{"error": "回执参数无效"})
				return
			}
			rec, err := s.SubmitDailyReceipt(actor, req.Date, req.Phase, req.ResultText, req.Episodes)
			if err != nil {
				writeStudioHTTPErr(w, err)
				return
			}
			writeStudioJSON(w, http.StatusOK, map[string]any{"receipt": rec})
			return
		}
		recs, err := s.ListDailyReceipts(actor, r.URL.Query().Get("date"))
		if err != nil {
			writeStudioHTTPErr(w, err)
			return
		}
		writeStudioJSON(w, http.StatusOK, map[string]any{"receipts": recs})
	}))

	mux.HandleFunc("/api/v1/studio/daily-work/v2/receipt/ack", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeStudioJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req struct {
			ReceiptID string `json:"receiptId"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&req)
		rec, err := s.AckDailyReceipt(actorFromRequest(r, s.mode), req.ReceiptID)
		if err != nil {
			writeStudioHTTPErr(w, err)
			return
		}
		writeStudioJSON(w, http.StatusOK, map[string]any{"receipt": rec})
	}))

	// 7. Leave / Off-Work Reminder Config Persistence
	mux.HandleFunc("/api/v1/studio/leave-reminder", wrap(func(w http.ResponseWriter, r *http.Request) {
		actor := actorFromRequest(r, s.mode)
		if r.Method == http.MethodPost {
			var req LeaveReminderConfig
			if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
				writeStudioJSON(w, http.StatusBadRequest, map[string]any{"error": "下班提醒配置无效"})
				return
			}
			cfg, err := s.UpdateLeaveReminderConfig(actor, req)
			if err != nil {
				writeStudioHTTPErr(w, err)
				return
			}
			writeStudioJSON(w, http.StatusOK, map[string]any{"config": cfg})
			return
		}
		cfg, err := s.GetLeaveReminderConfig(actor, r.URL.Query().Get("userId"))
		if err != nil {
			writeStudioHTTPErr(w, err)
			return
		}
		writeStudioJSON(w, http.StatusOK, map[string]any{"config": cfg})
	}))
}

func reportUser(r *http.Request) string {
	a, _ := r.Context().Value(actorContextKey{}).(Actor)
	return a.UserID
}
