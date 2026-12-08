package team

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// RouteOptions injects auth, machine resolution, shared wallet balance, and live shared resource counts.
type RouteOptions struct {
	RequireAuth      func(w http.ResponseWriter, r *http.Request) (userID, username, displayName, role string, ok bool)
	ResolveMachineID func(r *http.Request) string
	ResolveClientIP  func(r *http.Request) string
	GetSharedBalance func(ownerUserID string, pointsPerYuan int64) *SharedBalanceSnapshot
	GetLiveResources func(ownerUserID string, t *Team) []LiveResourceBucket
}

// RegisterRoutes mounts all /api/v1/team/* REST endpoints onto mux.
func (s *Service) RegisterRoutes(mux *http.ServeMux, opts RouteOptions) {
	if mux == nil || s == nil {
		return
	}

	resolveMachine := func(r *http.Request) string {
		if opts.ResolveMachineID != nil {
			if m := strings.TrimSpace(opts.ResolveMachineID(r)); m != "" {
				return m
			}
		}
		return strings.TrimSpace(r.Header.Get(HeaderMachineID))
	}
	resolveIP := func(r *http.Request) string {
		if opts.ResolveClientIP != nil {
			return strings.TrimSpace(opts.ResolveClientIP(r))
		}
		return strings.TrimSpace(r.RemoteAddr)
	}
	resolveBalance := func(ownerUID string, ppy int64) *SharedBalanceSnapshot {
		if opts.GetSharedBalance != nil && ownerUID != "" {
			return opts.GetSharedBalance(ownerUID, ppy)
		}
		return nil
	}
	canManage := func(t *Team, callerUID, callerRole string, r *http.Request) bool {
		if t == nil {
			return true
		}
		if callerUID == t.OwnerUserID || strings.EqualFold(callerRole, "admin") {
			return true
		}
		if op, ok := OperatorFromContext(r.Context()); ok && op.TeamID == t.ID && op.Verified {
			return op.Role == RoleOwner || op.Role == RoleAdmin
		}
		return false
	}

	// GET /api/v1/team/state
	mux.HandleFunc("/api/v1/team/state", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeTeamErr(w, http.StatusMethodNotAllowed, "GET required", "")
			return
		}
		uid, _, _, _, ok := opts.RequireAuth(w, r)
		if !ok {
			return
		}
		isPersonal := strings.EqualFold(strings.TrimSpace(r.Header.Get(HeaderWorkspaceMode)), "personal") || s.IsPersonalMode(uid)
		t, isOwner, err := s.ResolveTeamForUser(uid)
		if errors.Is(err, ErrTeamNotFound) {
			writeTeamJSON(w, http.StatusOK, TeamStateResponse{
				OK:            true,
				Enabled:       false,
				PersonalMode:  isPersonal,
				Team:          nil,
				Members:       []TeamMember{},
				Devices:       []DeviceSeat{},
				Database:      s.DatabaseStatus(),
				SharedBalance: resolveBalance(uid, 100),
				CallerUserID:  uid,
				OwnerUserID:   uid,
				IsOwner:       true,
			})
			return
		}
		if err != nil {
			writeTeamErr(w, http.StatusInternalServerError, err.Error(), "")
			return
		}

		members, _ := s.ListMembers(t.ID)
		devices, _ := s.ListDeviceSeats(t.ID)
		var activeSeat *TeamMember
		if !isPersonal {
			op := s.ResolveRequestOperator(t, uid, r.Header.Get(HeaderTeamMemberID), r.Header.Get(HeaderTeamSeatToken), resolveMachine(r))
			if op.MemberID != "" {
				if m, mErr := s.GetMember(t.ID, op.MemberID); mErr == nil {
					activeSeat = m
				}
			}
		}

		writeTeamJSON(w, http.StatusOK, TeamStateResponse{
			OK:            true,
			Enabled:       t.Enabled,
			PersonalMode:  isPersonal,
			Team:          t,
			Members:       members,
			ActiveSeat:    activeSeat,
			Devices:       devices,
			Database:      s.DatabaseStatus(),
			SharedBalance: resolveBalance(t.OwnerUserID, t.PointsPerYuan),
			CallerUserID:  uid,
			OwnerUserID:   t.OwnerUserID,
			IsOwner:       isOwner,
		})
	})

	// POST /api/v1/team/personal-mode
	mux.HandleFunc("/api/v1/team/personal-mode", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeTeamErr(w, http.StatusMethodNotAllowed, "POST required", "")
			return
		}
		uid, _, _, _, ok := opts.RequireAuth(w, r)
		if !ok {
			return
		}
		var req struct {
			Personal     *bool `json:"personal"`
			PersonalMode *bool `json:"personalMode"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && err.Error() != "EOF" {
			writeTeamErr(w, http.StatusBadRequest, "请求参数 JSON 格式错误", "")
			return
		}
		personal := true
		if req.Personal != nil {
			personal = *req.Personal
		} else if req.PersonalMode != nil {
			personal = *req.PersonalMode
		}
		if err := s.SetPersonalMode(uid, personal); err != nil {
			writeTeamErr(w, http.StatusInternalServerError, err.Error(), "")
			return
		}
		writeTeamJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"personalMode": personal,
		})
	})

	// POST /api/v1/team/leave
	mux.HandleFunc("/api/v1/team/leave", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeTeamErr(w, http.StatusMethodNotAllowed, "POST required", "")
			return
		}
		uid, _, _, _, ok := opts.RequireAuth(w, r)
		if !ok {
			return
		}
		if err := s.LeaveTeam(uid); err != nil {
			writeTeamErr(w, http.StatusInternalServerError, err.Error(), "")
			return
		}
		writeTeamJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"personalMode": true,
			"message":      "已退出团队并切回个人模式",
		})
	})

	// POST /api/v1/team/enable
	mux.HandleFunc("/api/v1/team/enable", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeTeamErr(w, http.StatusMethodNotAllowed, "POST required", "")
			return
		}
		uid, uname, dispName, role, ok := opts.RequireAuth(w, r)
		if !ok {
			return
		}
		var req UpsertTeamInput
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && err.Error() != "EOF" {
			writeTeamErr(w, http.StatusBadRequest, "请求参数 JSON 格式错误", "")
			return
		}
		if req.MachineID == "" {
			req.MachineID = resolveMachine(r)
		}
		if req.ClientIP == "" {
			req.ClientIP = resolveIP(r)
		}

		ownerUID := uid
		if existing, isOwner, err := s.ResolveTeamForUser(uid); err == nil && existing != nil {
			if !isOwner && !canManage(existing, uid, role, r) {
				writeTeamErr(w, http.StatusForbidden, ErrForbiddenAction.Error(), "FORBIDDEN")
				return
			}
			ownerUID = existing.OwnerUserID
		}

		label := strings.TrimSpace(dispName)
		if label == "" {
			label = strings.TrimSpace(uname)
		}
		t, ownerSeat, err := s.UpsertTeam(ownerUID, label, req)
		if err != nil {
			writeTeamErr(w, http.StatusBadRequest, err.Error(), "")
			return
		}
		if req.Enabled != nil {
			_ = s.SetPersonalMode(uid, !*req.Enabled)
		} else if t.Enabled {
			_ = s.SetPersonalMode(uid, false)
		}

		members, _ := s.ListMembers(t.ID)
		devices, _ := s.ListDeviceSeats(t.ID)
		var seatToken string
		if ownerSeat != nil {
			seatToken = s.SignSeatToken(t.ID, ownerSeat.ID, t.OwnerUserID)
		}
		writeTeamJSON(w, http.StatusOK, map[string]any{
			"ok":            true,
			"team":          t,
			"ownerSeat":     ownerSeat,
			"seatToken":     seatToken,
			"personalMode":  s.IsPersonalMode(uid),
			"members":       members,
			"devices":       devices,
			"database":      s.DatabaseStatus(),
			"sharedBalance": resolveBalance(t.OwnerUserID, t.PointsPerYuan),
		})
	})

	// POST /api/v1/team/invite/rotate
	mux.HandleFunc("/api/v1/team/invite/rotate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeTeamErr(w, http.StatusMethodNotAllowed, "POST required", "")
			return
		}
		uid, _, _, role, ok := opts.RequireAuth(w, r)
		if !ok {
			return
		}
		t, _, err := s.ResolveTeamForUser(uid)
		if err != nil {
			writeTeamErr(w, http.StatusNotFound, ErrTeamNotFound.Error(), "TEAM_NOT_FOUND")
			return
		}
		if !canManage(t, uid, role, r) {
			writeTeamErr(w, http.StatusForbidden, ErrForbiddenAction.Error(), "FORBIDDEN")
			return
		}
		code, err := s.RotateInviteCode(t.ID)
		if err != nil {
			writeTeamErr(w, http.StatusInternalServerError, err.Error(), "")
			return
		}
		writeTeamJSON(w, http.StatusOK, map[string]any{
			"ok":         true,
			"inviteCode": code,
		})
	})

	// POST /api/v1/team/join
	mux.HandleFunc("/api/v1/team/join", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeTeamErr(w, http.StatusMethodNotAllowed, "POST required", "")
			return
		}
		uid, uname, dispName, _, ok := opts.RequireAuth(w, r)
		if !ok {
			return
		}
		var req struct {
			InviteCode  string `json:"inviteCode"`
			DisplayName string `json:"displayName"`
			MachineID   string `json:"machineId"`
			DeviceLabel string `json:"deviceLabel"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeTeamErr(w, http.StatusBadRequest, "请求参数 JSON 格式错误", "")
			return
		}
		if strings.TrimSpace(req.DisplayName) == "" {
			req.DisplayName = defaultNonEmpty(dispName, uname)
		}
		if strings.TrimSpace(req.MachineID) == "" {
			req.MachineID = resolveMachine(r)
		}
		t, member, token, err := s.JoinByInviteCode(uid, req.InviteCode, req.DisplayName, req.MachineID, req.DeviceLabel, resolveIP(r))
		if err != nil {
			code := http.StatusBadRequest
			errCode := ""
			if errors.Is(err, ErrInviteNotFound) {
				code = http.StatusNotFound
				errCode = "INVITE_NOT_FOUND"
			} else if errors.Is(err, ErrSeatLimitReached) {
				code = http.StatusForbidden
				errCode = "SEAT_LIMIT_REACHED"
			}
			writeTeamErr(w, code, err.Error(), errCode)
			return
		}
		_ = s.SetPersonalMode(uid, false)
		members, _ := s.ListMembers(t.ID)
		writeTeamJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"team":         t,
			"member":       member,
			"seatToken":    token,
			"personalMode": false,
			"members":      members,
		})
	})

	// GET & POST /api/v1/team/members
	mux.HandleFunc("/api/v1/team/members", func(w http.ResponseWriter, r *http.Request) {
		uid, _, _, role, ok := opts.RequireAuth(w, r)
		if !ok {
			return
		}
		t, _, err := s.ResolveTeamForUser(uid)
		if err != nil {
			if r.Method == http.MethodGet && errors.Is(err, ErrTeamNotFound) {
				writeTeamJSON(w, http.StatusOK, map[string]any{"ok": true, "members": []TeamMember{}})
				return
			}
			writeTeamErr(w, http.StatusNotFound, ErrTeamNotFound.Error(), "TEAM_NOT_FOUND")
			return
		}

		switch r.Method {
		case http.MethodGet:
			members, err := s.ListMembers(t.ID)
			if err != nil {
				writeTeamErr(w, http.StatusInternalServerError, err.Error(), "")
				return
			}
			writeTeamJSON(w, http.StatusOK, map[string]any{"ok": true, "members": members})

		case http.MethodPost:
			if !canManage(t, uid, role, r) {
				writeTeamErr(w, http.StatusForbidden, ErrForbiddenAction.Error(), "FORBIDDEN")
				return
			}
			var req AddMemberInput
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeTeamErr(w, http.StatusBadRequest, "请求参数 JSON 格式错误", "")
				return
			}
			m, err := s.AddMember(t.ID, req)
			if err != nil {
				code := http.StatusBadRequest
				if errors.Is(err, ErrSeatLimitReached) {
					code = http.StatusForbidden
				}
				writeTeamErr(w, code, err.Error(), "")
				return
			}
			writeTeamJSON(w, http.StatusOK, map[string]any{"ok": true, "member": m})

		default:
			writeTeamErr(w, http.StatusMethodNotAllowed, "GET or POST required", "")
		}
	})

	// PUT & DELETE /api/v1/team/members/{id}
	mux.HandleFunc("/api/v1/team/members/", func(w http.ResponseWriter, r *http.Request) {
		uid, _, _, role, ok := opts.RequireAuth(w, r)
		if !ok {
			return
		}
		memberID := strings.TrimSpace(strings.TrimPrefix(r.URL.Path, "/api/v1/team/members/"))
		if memberID == "" || strings.Contains(memberID, "/") {
			writeTeamErr(w, http.StatusBadRequest, "无效的成员 ID", "")
			return
		}
		t, _, err := s.ResolveTeamForUser(uid)
		if err != nil {
			writeTeamErr(w, http.StatusNotFound, ErrTeamNotFound.Error(), "TEAM_NOT_FOUND")
			return
		}
		if !canManage(t, uid, role, r) {
			writeTeamErr(w, http.StatusForbidden, ErrForbiddenAction.Error(), "FORBIDDEN")
			return
		}

		switch r.Method {
		case http.MethodPut, http.MethodPatch:
			var req UpdateMemberInput
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeTeamErr(w, http.StatusBadRequest, "请求参数 JSON 格式错误", "")
				return
			}
			m, err := s.UpdateMember(t.ID, memberID, req)
			if err != nil {
				code := http.StatusBadRequest
				if errors.Is(err, ErrMemberNotFound) {
					code = http.StatusNotFound
				}
				writeTeamErr(w, code, err.Error(), "")
				return
			}
			writeTeamJSON(w, http.StatusOK, map[string]any{"ok": true, "member": m})

		case http.MethodDelete:
			deleted, err := s.RemoveOrDisableMember(t.ID, memberID)
			if err != nil {
				code := http.StatusBadRequest
				if errors.Is(err, ErrMemberNotFound) {
					code = http.StatusNotFound
				}
				writeTeamErr(w, code, err.Error(), "")
				return
			}
			msg := "已停用成员席位（保留历史消费账单）"
			if deleted {
				msg = "已移除成员席位"
			}
			writeTeamJSON(w, http.StatusOK, map[string]any{
				"ok":      true,
				"deleted": deleted,
				"message": msg,
			})

		default:
			writeTeamErr(w, http.StatusMethodNotAllowed, "PUT or DELETE required", "")
		}
	})

	// POST /api/v1/team/seat/select
	mux.HandleFunc("/api/v1/team/seat/select", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeTeamErr(w, http.StatusMethodNotAllowed, "POST required", "")
			return
		}
		uid, _, _, _, ok := opts.RequireAuth(w, r)
		if !ok {
			return
		}
		t, _, err := s.ResolveTeamForUser(uid)
		if err != nil {
			writeTeamErr(w, http.StatusNotFound, ErrTeamNotFound.Error(), "TEAM_NOT_FOUND")
			return
		}
		var req struct {
			MemberID    string `json:"memberId"`
			PIN         string `json:"pin"`
			MachineID   string `json:"machineId"`
			DeviceLabel string `json:"deviceLabel"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeTeamErr(w, http.StatusBadRequest, "请求参数 JSON 格式错误", "")
			return
		}
		if strings.TrimSpace(req.MachineID) == "" {
			req.MachineID = resolveMachine(r)
		}
		member, token, err := s.SelectSeat(t.ID, req.MemberID, req.PIN, req.MachineID, req.DeviceLabel, resolveIP(r))
		if err != nil {
			code := http.StatusBadRequest
			errCode := ""
			switch {
			case errors.Is(err, ErrInvalidPIN):
				code = http.StatusForbidden
				errCode = "INVALID_PIN"
			case errors.Is(err, ErrMemberNotFound):
				code = http.StatusNotFound
				errCode = "MEMBER_NOT_FOUND"
			case errors.Is(err, ErrMemberDisabled), errors.Is(err, ErrSeatLimitReached), errors.Is(err, ErrTeamDisabled):
				code = http.StatusForbidden
				errCode = "SEAT_FORBIDDEN"
			}
			writeTeamErr(w, code, err.Error(), errCode)
			return
		}
		_ = s.SetPersonalMode(uid, false)
		devices, _ := s.ListDeviceSeats(t.ID)
		writeTeamJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"member":       member,
			"seatToken":    token,
			"personalMode": false,
			"devices":      devices,
		})
	})

	// GET /api/v1/team/expenses/summary
	mux.HandleFunc("/api/v1/team/expenses/summary", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeTeamErr(w, http.StatusMethodNotAllowed, "GET required", "")
			return
		}
		uid, _, _, _, ok := opts.RequireAuth(w, r)
		if !ok {
			return
		}
		t, _, err := s.ResolveTeamForUser(uid)
		if errors.Is(err, ErrTeamNotFound) {
			writeTeamJSON(w, http.StatusOK, map[string]any{
				"ok":      true,
				"enabled": false,
				"summary": ExpenseSummary{
					Range:      defaultNonEmpty(r.URL.Query().Get("range"), "month"),
					Members:    []MemberSpendSummary{},
					Tools:      []ToolSpendSummary{},
					DailyTrend: []DailySpendPoint{},
				},
			})
			return
		}
		if err != nil {
			writeTeamErr(w, http.StatusInternalServerError, err.Error(), "")
			return
		}
		q := r.URL.Query()
		summary, err := s.GetExpenseSummary(t.ID, q.Get("range"), q.Get("from"), q.Get("to"))
		if err != nil {
			writeTeamErr(w, http.StatusInternalServerError, err.Error(), "")
			return
		}
		writeTeamJSON(w, http.StatusOK, map[string]any{
			"ok":            true,
			"enabled":       t.Enabled,
			"summary":       summary,
			"sharedBalance": resolveBalance(t.OwnerUserID, t.PointsPerYuan),
		})
	})

	// GET /api/v1/team/expenses/ledger
	mux.HandleFunc("/api/v1/team/expenses/ledger", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeTeamErr(w, http.StatusMethodNotAllowed, "GET required", "")
			return
		}
		uid, _, _, _, ok := opts.RequireAuth(w, r)
		if !ok {
			return
		}
		t, _, err := s.ResolveTeamForUser(uid)
		if errors.Is(err, ErrTeamNotFound) {
			writeTeamJSON(w, http.StatusOK, map[string]any{"ok": true, "items": []SpendLedgerEntry{}, "total": 0})
			return
		}
		if err != nil {
			writeTeamErr(w, http.StatusInternalServerError, err.Error(), "")
			return
		}
		f := parseLedgerFilter(r)
		items, total, err := s.ListLedger(t.ID, f)
		if err != nil {
			writeTeamErr(w, http.StatusInternalServerError, err.Error(), "")
			return
		}
		writeTeamJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"items":  items,
			"total":  total,
			"limit":  f.Limit,
			"offset": f.Offset,
		})
	})

	// POST /api/v1/team/expenses/record
	mux.HandleFunc("/api/v1/team/expenses/record", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeTeamErr(w, http.StatusMethodNotAllowed, "POST required", "")
			return
		}
		uid, _, _, _, ok := opts.RequireAuth(w, r)
		if !ok {
			return
		}
		t, _, err := s.ResolveTeamForUser(uid)
		if err != nil {
			writeTeamErr(w, http.StatusNotFound, ErrTeamNotFound.Error(), "TEAM_NOT_FOUND")
			return
		}
		var req RecordExpenseInput
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeTeamErr(w, http.StatusBadRequest, "请求参数 JSON 格式错误", "")
			return
		}
		req.TeamID = t.ID
		req.OwnerUserID = t.OwnerUserID
		if strings.TrimSpace(req.MachineID) == "" {
			req.MachineID = resolveMachine(r)
		}
		entry, dedup, err := s.RecordExpense(r.Context(), req)
		if err != nil {
			writeTeamErr(w, http.StatusBadRequest, err.Error(), "")
			return
		}
		writeTeamJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"entry":        entry,
			"deduplicated": dedup,
		})
	})

	// GET /api/v1/team/expenses/export.csv
	mux.HandleFunc("/api/v1/team/expenses/export.csv", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeTeamErr(w, http.StatusMethodNotAllowed, "GET required", "")
			return
		}
		uid, _, _, _, ok := opts.RequireAuth(w, r)
		if !ok {
			return
		}
		t, _, err := s.ResolveTeamForUser(uid)
		if err != nil {
			writeTeamErr(w, http.StatusNotFound, ErrTeamNotFound.Error(), "TEAM_NOT_FOUND")
			return
		}
		data, err := s.ExportLedgerCSV(t.ID, parseLedgerFilter(r))
		if err != nil {
			writeTeamErr(w, http.StatusInternalServerError, err.Error(), "")
			return
		}
		filename := fmt.Sprintf("huahua-team-expenses-%s.csv", s.now().Format("20060102"))
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	})

	// GET & POST /api/v1/team/resources
	mux.HandleFunc("/api/v1/team/resources", func(w http.ResponseWriter, r *http.Request) {
		uid, _, _, _, ok := opts.RequireAuth(w, r)
		if !ok {
			return
		}
		t, _, err := s.ResolveTeamForUser(uid)
		if err != nil {
			if r.Method == http.MethodGet && errors.Is(err, ErrTeamNotFound) {
				var buckets []LiveResourceBucket
				if opts.GetLiveResources != nil {
					buckets = opts.GetLiveResources(uid, nil)
				}
				writeTeamJSON(w, http.StatusOK, map[string]any{
					"ok":        true,
					"buckets":   buckets,
					"resources": []SharedResource{},
				})
				return
			}
			writeTeamErr(w, http.StatusNotFound, ErrTeamNotFound.Error(), "TEAM_NOT_FOUND")
			return
		}

		switch r.Method {
		case http.MethodGet:
			resType := r.URL.Query().Get("type")
			items, err := s.ListSharedResources(t.ID, resType)
			if err != nil {
				writeTeamErr(w, http.StatusInternalServerError, err.Error(), "")
				return
			}
			var buckets []LiveResourceBucket
			if opts.GetLiveResources != nil {
				buckets = opts.GetLiveResources(t.OwnerUserID, t)
			}
			writeTeamJSON(w, http.StatusOK, map[string]any{
				"ok":        true,
				"buckets":   buckets,
				"resources": items,
			})

		case http.MethodPost:
			var req RegisterResourceInput
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeTeamErr(w, http.StatusBadRequest, "请求参数 JSON 格式错误", "")
				return
			}
			if req.OwnerMemberID == "" {
				if op, found := OperatorFromContext(r.Context()); found && op.TeamID == t.ID {
					req.OwnerMemberID = op.MemberID
					if req.OwnerMemberName == "" {
						req.OwnerMemberName = op.MemberName
					}
				}
			}
			item, err := s.RegisterSharedResource(t.ID, req)
			if err != nil {
				writeTeamErr(w, http.StatusBadRequest, err.Error(), "")
				return
			}
			writeTeamJSON(w, http.StatusOK, map[string]any{"ok": true, "resource": item})

		default:
			writeTeamErr(w, http.StatusMethodNotAllowed, "GET or POST required", "")
		}
	})

	// DELETE /api/v1/team/resources/{id}
	mux.HandleFunc("/api/v1/team/resources/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			writeTeamErr(w, http.StatusMethodNotAllowed, "DELETE required", "")
			return
		}
		uid, _, _, _, ok := opts.RequireAuth(w, r)
		if !ok {
			return
		}
		resID := strings.TrimSpace(strings.TrimPrefix(r.URL.Path, "/api/v1/team/resources/"))
		if resID == "" || strings.Contains(resID, "/") {
			writeTeamErr(w, http.StatusBadRequest, "无效的资源 ID", "")
			return
		}
		t, _, err := s.ResolveTeamForUser(uid)
		if err != nil {
			writeTeamErr(w, http.StatusNotFound, ErrTeamNotFound.Error(), "TEAM_NOT_FOUND")
			return
		}
		if err := s.DeleteSharedResource(t.ID, resID); err != nil {
			writeTeamErr(w, http.StatusNotFound, err.Error(), "")
			return
		}
		writeTeamJSON(w, http.StatusOK, map[string]any{"ok": true})
	})
}

func parseLedgerFilter(r *http.Request) LedgerFilter {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 {
		limit = 50
	}
	offset, _ := strconv.Atoi(q.Get("offset"))
	if offset < 0 {
		offset = 0
	}
	return LedgerFilter{
		MemberID:  strings.TrimSpace(q.Get("memberId")),
		ToolID:    strings.TrimSpace(q.Get("toolId")),
		EntryType: strings.TrimSpace(q.Get("entryType")),
		Query:     strings.TrimSpace(q.Get("q")),
		From:      strings.TrimSpace(q.Get("from")),
		To:        strings.TrimSpace(q.Get("to")),
		Limit:     limit,
		Offset:    offset,
	}
}

func writeTeamJSON(w http.ResponseWriter, code int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeTeamErr(w http.ResponseWriter, code int, msg, errCode string) {
	body := map[string]any{"ok": false, "error": msg}
	if errCode != "" {
		body["errorCode"] = errCode
	}
	writeTeamJSON(w, code, body)
}
