package webmaster

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/studio"
	"huahua-toolbox/core-engine/internal/ws"
)

const maxJSONBytes = 1 << 20 // 1 MiB

type trackingWriter struct {
	http.ResponseWriter
	written bool
}

func (tw *trackingWriter) WriteHeader(code int) {
	tw.written = true
	tw.ResponseWriter.WriteHeader(code)
}

func (tw *trackingWriter) Write(p []byte) (int, error) {
	tw.written = true
	return tw.ResponseWriter.Write(p)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"ok": false, "error": msg})
}

func writeDomainErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrUnauthorized):
		writeErr(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, ErrForbidden), errors.Is(err, studio.ErrStudioForbidden):
		writeErr(w, http.StatusForbidden, err.Error())
	case errors.Is(err, ErrNotFound), errors.Is(err, studio.ErrStudioNotFound):
		writeErr(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrMediaTooBig), errors.Is(err, studio.ErrMediaTooLarge):
		writeErr(w, http.StatusRequestEntityTooLarge, err.Error())
	default:
		writeErr(w, http.StatusBadRequest, err.Error())
	}
}

func extractClientIP(r *http.Request) string {
	if r == nil {
		return ""
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		first := strings.TrimSpace(strings.Split(xff, ",")[0])
		if first != "" {
			return first
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

func extractVisitorID(r *http.Request) string {
	if r == nil {
		return ""
	}
	if h := sanitizeVisitorID(r.Header.Get("X-Huahua-Session-Token")); h != "" {
		return h
	}
	return sanitizeVisitorID(r.URL.Query().Get("visitorId"))
}

func enforceAdmin(w http.ResponseWriter, r *http.Request, opts RouteOptions) (string, string, bool) {
	if opts.RequireAdmin == nil {
		writeErr(w, http.StatusUnauthorized, "管理员认证未配置")
		return "", "", false
	}
	tw := &trackingWriter{ResponseWriter: w}
	uid, uname, ok := opts.RequireAdmin(tw, r)
	if !ok {
		if !tw.written {
			writeErr(w, http.StatusUnauthorized, "需要站长管理员登录鉴权")
		}
		return "", "", false
	}
	return uid, uname, true
}

func resolveCaller(r *http.Request, opts RouteOptions) (userID, username, displayName, avatarURL, tierName, visitorID string, isAdmin bool) {
	visitorID = extractVisitorID(r)
	if opts.OptionalAuth != nil {
		uid, uname, role, loggedIn := opts.OptionalAuth(r)
		if loggedIn && strings.TrimSpace(uid) != "" {
			userID = strings.TrimSpace(uid)
			username = strings.TrimSpace(uname)
			isAdmin = strings.EqualFold(strings.TrimSpace(role), "admin")
			if opts.ResolveUserDetail != nil {
				displayName, avatarURL, tierName = opts.ResolveUserDetail(userID)
			}
			if displayName == "" {
				displayName = username
			}
			return
		}
	}
	if opts.Mode == "local" && visitorID == "" {
		userID = "local-admin"
		username = "local-admin"
		displayName = "本机创作者"
		tierName = "本机微内核"
		isAdmin = true
	}
	return
}

// SyncInitialStudioAnnouncement imports any existing studio announcement on startup if webmaster has only default seed.
func (s *Service) SyncFromStudioIfNeeded(st *studio.Service) {
	if st == nil {
		return
	}
	ann, _ := st.GetAnnouncement(studio.Actor{UserID: "local-admin", IsAdmin: true})
	if strings.TrimSpace(ann.Title) == "" && strings.TrimSpace(ann.Content) == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.state.Announcements) == 1 && s.state.Announcements[0].ID == "ann_init_1" && ann.Version > 1 {
		s.state.Announcements[0].Version = ann.Version
		s.state.Announcements[0].Title = ann.Title
		s.state.Announcements[0].MarqueeText = ann.MarqueeText
		s.state.Announcements[0].Content = ann.Content
		s.state.Announcements[0].PopupOnBoot = ann.PopupOnBoot
		s.state.Announcements[0].Author = cleanStr(ann.UpdatedBy, "站长")
		if !ann.UpdatedAt.IsZero() {
			s.state.Announcements[0].UpdatedAt = ann.UpdatedAt
		}
		_ = s.saveLocked()
	}
}

// RegisterRoutes mounts all /api/v1/webmaster/* (strict admin), /api/v1/site/* (public/visitor/user), and /ws/support routes.
func (s *Service) RegisterRoutes(mux *http.ServeMux, opts RouteOptions) {
	if mux == nil {
		return
	}
	s.SyncFromStudioIfNeeded(opts.Studio)

	// =========================================================================
	// A. Strict Admin Routes (/api/v1/webmaster/*)
	// =========================================================================

	mux.HandleFunc("/api/v1/webmaster/dashboard", func(w http.ResponseWriter, r *http.Request) {
		if _, _, ok := enforceAdmin(w, r, opts); !ok {
			return
		}
		if r.Method != http.MethodGet {
			writeErr(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		var ext ExternalTelemetry
		if opts.TelemetryProvider != nil {
			ext = opts.TelemetryProvider()
		}
		if opts.Studio != nil && len(ext.AllBugReports) == 0 {
			reps, _, _ := opts.Studio.ListBugReports(studio.Actor{UserID: "admin", IsAdmin: true})
			ext.AllBugReports = reps
		}
		dash := s.BuildDashboard(ext)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":             true,
			"dashboard":      dash,
			"contactProfile": s.GetContactProfile(),
		})
	})

	mux.HandleFunc("/api/v1/webmaster/announcements", func(w http.ResponseWriter, r *http.Request) {
		adminID, adminName, ok := enforceAdmin(w, r, opts)
		if !ok {
			return
		}
		switch r.Method {
		case http.MethodGet:
			items := s.ListAnnouncements(false)
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":            true,
				"announcements": items,
			})
		case http.MethodPost:
			var req PublishAnnouncementInput
			if err := json.NewDecoder(io.LimitReader(r.Body, maxJSONBytes)).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "公告参数 JSON 格式无效")
				return
			}
			actorLabel := cleanStr(adminName, adminID)
			if opts.ResolveUserDetail != nil {
				if disp, _, _ := opts.ResolveUserDetail(adminID); disp != "" {
					actorLabel = disp
				}
			}

			// Sync with studio.Service first when published so version numbers stay monotonically aligned!
			forcedVer := 0
			pubFlag := req.Published == nil || *req.Published
			if pubFlag && opts.Studio != nil {
				popup := true
				if req.PopupOnBoot != nil {
					popup = *req.PopupOnBoot
				}
				stAnn, stErr := opts.Studio.UpdateAnnouncement(
					studio.Actor{UserID: adminID, Username: adminName, DisplayName: actorLabel, IsAdmin: true},
					studio.UpdateAnnouncementInput{
						Title:        strings.TrimSpace(req.Title),
						Content:      strings.TrimSpace(req.Content),
						MarqueeText:  strings.TrimSpace(req.MarqueeText),
						PopupOnBoot:  &popup,
						PopupEnabled: &popup,
					},
				)
				if stErr == nil && stAnn != nil {
					forcedVer = stAnn.Version
				}
			}

			post, err := s.PublishAnnouncement(actorLabel, req, forcedVer)
			if err != nil {
				writeDomainErr(w, err)
				return
			}
			if post.Published {
				adminaccess.StateDiff(r, "published")
			} else {
				adminaccess.StateDiff(r, "draft")
			}
			if post.Published && post.ShowOnWebsite && opts.OnSyncSiteAnn != nil {
				summary := post.Title
				if post.MarqueeText != "" {
					summary = post.Title + "：" + post.MarqueeText
				}
				opts.OnSyncSiteAnn(summary)
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":            true,
				"announcement":  post,
				"announcements": s.ListAnnouncements(false),
			})
		case http.MethodDelete:
			id := strings.TrimSpace(r.URL.Query().Get("id"))
			if id == "" {
				var body struct {
					ID string `json:"id"`
				}
				_ = json.NewDecoder(io.LimitReader(r.Body, maxJSONBytes)).Decode(&body)
				id = body.ID
			}
			if err := s.DeleteAnnouncement(id); err != nil {
				writeDomainErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":            true,
				"announcements": s.ListAnnouncements(false),
			})
		default:
			writeErr(w, http.StatusMethodNotAllowed, "GET, POST or DELETE required")
		}
	})

	mux.HandleFunc("/api/v1/webmaster/contact/config", func(w http.ResponseWriter, r *http.Request) {
		adminID, adminName, ok := enforceAdmin(w, r, opts)
		if !ok {
			return
		}
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":     true,
				"config": s.GetContactProfile(),
			})
		case http.MethodPut, http.MethodPost:
			var req ContactProfile
			if err := json.NewDecoder(io.LimitReader(r.Body, maxJSONBytes)).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "联系我们配置 JSON 格式无效")
				return
			}
			saved, err := s.UpdateContactProfile(cleanStr(adminName, adminID), req)
			if err != nil {
				writeDomainErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":     true,
				"config": saved,
			})
		default:
			writeErr(w, http.StatusMethodNotAllowed, "GET or PUT required")
		}
	})

	mux.HandleFunc("/api/v1/webmaster/contact/tickets", func(w http.ResponseWriter, r *http.Request) {
		adminID, adminName, ok := enforceAdmin(w, r, opts)
		if !ok {
			return
		}
		switch r.Method {
		case http.MethodGet:
			statusFilter := r.URL.Query().Get("status")
			items := s.ListContactTickets(true, "", "", statusFilter)
			if r.URL.Query().Has("summaryUserId") {
				uid := r.URL.Query().Get("summaryUserId")
				result := []conversationSummary{}
				for _, item := range items {
					if uid != "" && item != nil && item.UserID == uid {
						result = append(result, conversationSummary{ID: item.ID, Title: item.Subject, Status: item.Status, UpdatedAt: item.UpdatedAt.UTC()})
					}
				}
				w.Header().Set("Cache-Control", "no-store")
				writeJSON(w, 200, map[string]any{"items": result})
				return
			}

			writeJSON(w, http.StatusOK, map[string]any{
				"ok":      true,
				"tickets": items,
			})
		case http.MethodPost:
			var req ReplyContactTicketInput
			if err := json.NewDecoder(io.LimitReader(r.Body, maxJSONBytes)).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "工单回复 JSON 格式无效")
				return
			}
			actorLabel := cleanStr(adminName, adminID)
			if opts.ResolveUserDetail != nil {
				if disp, _, _ := opts.ResolveUserDetail(adminID); disp != "" {
					actorLabel = disp
				}
			}
			updated, err := s.ReplyContactTicket(actorLabel, req)
			if err != nil {
				writeDomainErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":     true,
				"ticket": updated,
			})
		default:
			writeErr(w, http.StatusMethodNotAllowed, "GET or POST required")
		}
	})

	mux.HandleFunc("/api/v1/webmaster/bugs", func(w http.ResponseWriter, r *http.Request) {
		adminID, adminName, ok := enforceAdmin(w, r, opts)
		if !ok {
			return
		}
		if opts.Studio == nil {
			writeErr(w, http.StatusServiceUnavailable, "Bug 反馈服务未挂载")
			return
		}
		actorLabel := cleanStr(adminName, adminID)
		if opts.ResolveUserDetail != nil {
			if disp, _, _ := opts.ResolveUserDetail(adminID); disp != "" {
				actorLabel = disp
			}
		}
		adminActor := studio.Actor{
			UserID:      adminID,
			Username:    adminName,
			DisplayName: actorLabel,
			IsAdmin:     true,
		}
		switch r.Method {
		case http.MethodGet:
			reports, _, err := opts.Studio.ListBugReports(adminActor)
			if err != nil {
				writeDomainErr(w, err)
				return
			}

			if r.URL.Query().Has("summaryUserId") {
				uid := r.URL.Query().Get("summaryUserId")
				result := []conversationSummary{}
				for _, item := range reports {
					if uid != "" && item != nil && item.AuthorID == uid {
						result = append(result, conversationSummary{ID: item.ID, Title: item.Title, Status: item.Status, UpdatedAt: item.UpdatedAt.UTC()})
					}
				}
				w.Header().Set("Cache-Control", "no-store")
				writeJSON(w, 200, map[string]any{"items": result})
				return
			}
			openCnt, progCnt, fixedCnt := 0, 0, 0
			for _, rep := range reports {
				if rep == nil {
					continue
				}
				switch rep.Status {
				case "fixed", "closed":
					fixedCnt++
				case "in_progress":
					progCnt++
				default:
					openCnt++
				}
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":      true,
				"reports": reports,
				"counts": map[string]int{
					"total":      len(reports),
					"open":       openCnt,
					"inProgress": progCnt,
					"fixed":      fixedCnt,
				},
			})
		case http.MethodPost:
			var req studio.ReplyBugReportInput
			if err := json.NewDecoder(io.LimitReader(r.Body, maxJSONBytes)).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "Bug 回执参数 JSON 无效")
				return
			}
			updated, err := opts.Studio.ReplyBugReport(adminActor, req)
			if err != nil {
				writeDomainErr(w, err)
				return
			}
			s.hub.BroadcastAll(map[string]any{
				"type":   "bug.replied",
				"report": updated,
			})
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":     true,
				"report": updated,
			})
		default:
			writeErr(w, http.StatusMethodNotAllowed, "GET or POST required")
		}
	})

	mux.HandleFunc("/api/v1/webmaster/support/sessions", func(w http.ResponseWriter, r *http.Request) {
		if _, _, ok := enforceAdmin(w, r, opts); !ok {
			return
		}
		if r.Method != http.MethodGet {
			writeErr(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		q := r.URL.Query()
		sessions := s.ListSupportSessions(q.Get("status"), q.Get("q"))
		if r.URL.Query().Has("summaryUserId") {
			uid := r.URL.Query().Get("summaryUserId")
			result := []conversationSummary{}
			for _, item := range sessions {
				if uid != "" && item != nil && item.UserID == uid {
					result = append(result, conversationSummary{ID: item.ID, Title: "客服会话", Status: item.Status, UpdatedAt: item.UpdatedAt.UTC()})
				}
			}
			w.Header().Set("Cache-Control", "no-store")
			writeJSON(w, 200, map[string]any{"items": result})
			return
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":            true,
			"sessions":      sessions,
			"cannedReplies": s.GetContactProfile().CannedReplies,
		})
	})

	mux.HandleFunc("/api/v1/webmaster/support/messages", func(w http.ResponseWriter, r *http.Request) {
		if _, _, ok := enforceAdmin(w, r, opts); !ok {
			return
		}
		if r.Method != http.MethodGet {
			writeErr(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		sessionID := strings.TrimSpace(r.URL.Query().Get("sessionId"))
		sess, msgs, err := s.GetSupportMessages(sessionID, true, "", "")
		if err != nil {
			writeDomainErr(w, err)
			return
		}
		if r.URL.Query().Get("ack") != "0" && sess.UnreadForAdmin > 0 {
			if acked, ackErr := s.MarkSessionRead(sessionID, true, "", ""); ackErr == nil && acked != nil {
				sess = acked
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"session":  sess,
			"messages": msgs,
		})
	})

	mux.HandleFunc("/api/v1/webmaster/support/reply", func(w http.ResponseWriter, r *http.Request) {
		adminID, adminName, ok := enforceAdmin(w, r, opts)
		if !ok {
			return
		}
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			SessionID string `json:"sessionId"`
			Content   string `json:"content"`
			ImageURL  string `json:"imageUrl"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, maxJSONBytes)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "消息请求 JSON 格式无效")
			return
		}
		actorLabel := cleanStr(adminName, "花花站长")
		if opts.ResolveUserDetail != nil {
			if disp, _, _ := opts.ResolveUserDetail(adminID); disp != "" {
				actorLabel = disp
			}
		}
		sess, msg, err := s.SendSupportMessage(req.SessionID, "admin", adminID, actorLabel, req.Content, req.ImageURL, true, adminID, "")
		if err != nil {
			writeDomainErr(w, err)
			return
		}
		adminaccess.StateDiff(r, sess.Status)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"session": sess,
			"message": msg,
		})
	})

	mux.HandleFunc("/api/v1/webmaster/support/status", func(w http.ResponseWriter, r *http.Request) {
		if _, _, ok := enforceAdmin(w, r, opts); !ok {
			return
		}
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			SessionID string `json:"sessionId"`
			Status    string `json:"status"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, maxJSONBytes)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "状态请求 JSON 格式无效")
			return
		}
		sess, err := s.UpdateSessionStatus(req.SessionID, req.Status)
		if err != nil {
			writeDomainErr(w, err)
			return
		}
		adminaccess.StateDiff(r, sess.Status)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"session": sess,
		})
	})

	mux.HandleFunc("/api/v1/webmaster/support/upload", func(w http.ResponseWriter, r *http.Request) {
		adminID, _, ok := enforceAdmin(w, r, opts)
		if !ok {
			return
		}
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		s.handleMultipartMediaUpload(w, r, "admin:"+adminID)
	})

	// =========================================================================
	// B. Public, Website Visitor & Logged-in User Routes (/api/v1/site/*)
	// =========================================================================

	mux.HandleFunc("/api/v1/site/announcements", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeErr(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		webAnn, cliAnn, hist := s.GetPublicAnnouncements()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":                  true,
			"websiteAnnouncement": webAnn,
			"clientAnnouncement":  cliAnn,
			"announcements":       hist,
		})
	})

	mux.HandleFunc("/api/v1/site/contact", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeErr(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"contact": s.GetPublicContactView(),
		})
	})

	mux.HandleFunc("/api/v1/site/contact/tickets", func(w http.ResponseWriter, r *http.Request) {
		uid, uname, dispName, _, _, visID, isAdmin := resolveCaller(r, opts)
		switch r.Method {
		case http.MethodGet:
			if uid == "" && visID == "" {
				writeJSON(w, http.StatusOK, map[string]any{"ok": true, "tickets": []*ContactTicket{}})
				return
			}
			items := s.ListContactTickets(isAdmin, uid, visID, r.URL.Query().Get("status"))
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":      true,
				"tickets": items,
			})
		case http.MethodPost:
			var req SubmitContactTicketInput
			if err := json.NewDecoder(io.LimitReader(r.Body, maxJSONBytes)).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "留言参数 JSON 格式无效")
				return
			}
			if strings.TrimSpace(req.AuthorName) == "" {
				req.AuthorName = dispName
			}
			tkt, err := s.SubmitContactTicket(uid, uname, visID, extractClientIP(r), req)
			if err != nil {
				writeDomainErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":     true,
				"ticket": tkt,
			})
		default:
			writeErr(w, http.StatusMethodNotAllowed, "GET or POST required")
		}
	})

	// Unified Bug Feedback Endpoint for Website & Desktop Clients
	mux.HandleFunc("/api/v1/site/bug-reports", func(w http.ResponseWriter, r *http.Request) {
		if opts.Studio == nil {
			writeErr(w, http.StatusServiceUnavailable, "Bug 反馈服务未启用")
			return
		}
		uid, uname, dispName, _, _, visID, isAdmin := resolveCaller(r, opts)
		effUID := uid
		if effUID == "" && visID != "" {
			effUID = "vis_" + visID
			uname = effUID
			if dispName == "" {
				dispName = "官网访客"
			}
		}

		switch r.Method {
		case http.MethodGet:
			if effUID == "" {
				writeJSON(w, http.StatusOK, map[string]any{
					"ok":            true,
					"reports":       []*studio.BugReport{},
					"unreadReplies": []*studio.BugReport{},
				})
				return
			}
			actor := studio.Actor{UserID: effUID, Username: uname, DisplayName: dispName, IsAdmin: isAdmin}
			reports, unread, err := opts.Studio.ListBugReports(actor)
			if err != nil {
				writeDomainErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":            true,
				"reports":       reports,
				"unreadReplies": unread,
			})
		case http.MethodPost:
			var body struct {
				studio.SubmitBugReportInput
				AuthorName string `json:"authorName"`
				VisitorID  string `json:"visitorId"`
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, maxJSONBytes)).Decode(&body); err != nil {
				writeErr(w, http.StatusBadRequest, "Bug 反馈参数 JSON 格式无效")
				return
			}
			if effUID == "" {
				if bodyVis := sanitizeVisitorID(body.VisitorID); bodyVis != "" {
					effUID = "vis_" + bodyVis
					uname = effUID
				}
			}
			if effUID == "" {
				effUID = "vis_" + randHex(6)
				uname = effUID
			}
			authorDisplay := cleanStr(body.AuthorName, cleanStr(dispName, "官网访客"))
			if strings.TrimSpace(body.ClientSurface) == "" {
				body.ClientSurface = SurfaceWebsite
			}
			if strings.TrimSpace(body.GroupName) == "" {
				body.GroupName = "官网反馈"
			}
			actor := studio.Actor{UserID: effUID, Username: uname, DisplayName: authorDisplay, IsAdmin: isAdmin}
			rep, err := opts.Studio.SubmitBugReport(actor, body.SubmitBugReportInput)
			if err != nil {
				writeDomainErr(w, err)
				return
			}
			s.hub.BroadcastToAdmins(map[string]any{
				"type":   "bug.created",
				"report": rep,
			})
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":     true,
				"report": rep,
			})
		default:
			writeErr(w, http.StatusMethodNotAllowed, "GET or POST required")
		}
	})

	mux.HandleFunc("/api/v1/site/bug-reports/upload", func(w http.ResponseWriter, r *http.Request) {
		if opts.Studio == nil {
			writeErr(w, http.StatusServiceUnavailable, "Bug 反馈服务未启用")
			return
		}
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		uid, uname, dispName, _, _, visID, isAdmin := resolveCaller(r, opts)
		effUID := uid
		if effUID == "" && visID != "" {
			effUID = "vis_" + visID
			uname = effUID
		}
		if effUID == "" {
			writeErr(w, http.StatusUnauthorized, "缺少会话标识")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, (10<<20)+(1<<20))
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			writeErr(w, http.StatusBadRequest, "截图表单格式无效或文件超过 10MB")
			return
		}
		defer func() {
			if r.MultipartForm != nil {
				_ = r.MultipartForm.RemoveAll()
			}
		}()
		file, hdr, err := r.FormFile("file")
		if err != nil {
			writeErr(w, http.StatusBadRequest, "缺少图片字段 file")
			return
		}
		defer file.Close()
		shot, err := opts.Studio.UploadBugScreenshot(
			studio.Actor{UserID: effUID, Username: uname, DisplayName: cleanStr(dispName, "访客"), IsAdmin: isAdmin},
			hdr.Filename,
			file,
		)
		if err != nil {
			writeDomainErr(w, err)
			return
		}
		// Expose site-compatible media URL so website visitors can preview their own uploaded bug screenshots
		shotCopy := *shot
		shotCopy.URL = "/api/v1/site/bug-reports/media/" + shot.FileID
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":         true,
			"screenshot": shotCopy,
		})
	})

	mux.HandleFunc("/api/v1/site/bug-reports/media/", func(w http.ResponseWriter, r *http.Request) {
		if opts.Studio == nil {
			writeErr(w, http.StatusNotFound, "not found")
			return
		}
		rawID := strings.TrimPrefix(r.URL.Path, "/api/v1/site/bug-reports/media/")
		uid, uname, dispName, _, _, visID, isAdmin := resolveCaller(r, opts)
		effUID := uid
		if effUID == "" && visID != "" {
			effUID = "vis_" + visID
		}
		if effUID == "" {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		err := opts.Studio.ServeBugMedia(w, r, studio.Actor{
			UserID:      effUID,
			Username:    uname,
			DisplayName: dispName,
			IsAdmin:     isAdmin,
		}, rawID)
		if err != nil {
			writeDomainErr(w, err)
		}
	})

	mux.HandleFunc("/api/v1/site/bug-reports/ack", func(w http.ResponseWriter, r *http.Request) {
		if opts.Studio == nil || r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		uid, uname, dispName, _, _, visID, isAdmin := resolveCaller(r, opts)
		effUID := uid
		if effUID == "" && visID != "" {
			effUID = "vis_" + visID
		}
		if effUID == "" {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		var req struct {
			ReportID string `json:"reportId"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, maxJSONBytes)).Decode(&req)
		if err := opts.Studio.AckBugReply(studio.Actor{UserID: effUID, Username: uname, DisplayName: dispName, IsAdmin: isAdmin}, req.ReportID); err != nil {
			writeDomainErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	// Live Support Session & Messages (User / Visitor Side)
	mux.HandleFunc("/api/v1/site/support/session", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost && r.Method != http.MethodGet {
			writeErr(w, http.StatusMethodNotAllowed, "GET or POST required")
			return
		}
		uid, uname, dispName, avatarURL, tierName, visID, _ := resolveCaller(r, opts)
		var body struct {
			VisitorID     string `json:"visitorId"`
			DisplayName   string `json:"displayName"`
			ContactHint   string `json:"contactHint"`
			ClientSurface string `json:"clientSurface"`
			MachineID     string `json:"machineId"`
			AppVersion    string `json:"appVersion"`
			SubjectTag    string `json:"subjectTag"`
		}
		if r.Method == http.MethodPost && r.Body != nil {
			_ = json.NewDecoder(io.LimitReader(r.Body, maxJSONBytes)).Decode(&body)
		}
		if visID == "" && body.VisitorID != "" {
			visID = sanitizeVisitorID(body.VisitorID)
		}
		if uid == "" && visID == "" {
			visID = "vis_" + randHex(8)
		}
		sess, msgs, err := s.EnsureSupportSession(StartSessionInput{
			UserID:         uid,
			VisitorID:      visID,
			Username:       uname,
			DisplayName:    cleanStr(dispName, body.DisplayName),
			AvatarURL:      avatarURL,
			ContactHint:    body.ContactHint,
			MembershipTier: tierName,
			ClientSurface:  cleanStr(body.ClientSurface, r.URL.Query().Get("surface")),
			MachineID:      cleanStr(body.MachineID, r.Header.Get("X-Huahua-Machine-Id")),
			AppVersion:     body.AppVersion,
			ClientIP:       extractClientIP(r),
			SubjectTag:     body.SubjectTag,
		})
		if err != nil {
			writeDomainErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"visitorId": visID,
			"session":   sess,
			"messages":  msgs,
			"contact":   s.GetPublicContactView(),
		})
	})

	mux.HandleFunc("/api/v1/site/support/messages", func(w http.ResponseWriter, r *http.Request) {
		uid, uname, dispName, _, _, visID, isAdmin := resolveCaller(r, opts)
		switch r.Method {
		case http.MethodGet:
			sessionID := strings.TrimSpace(r.URL.Query().Get("sessionId"))
			sess, msgs, err := s.GetSupportMessages(sessionID, isAdmin, uid, visID)
			if err != nil {
				writeDomainErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":          true,
				"session":     sess,
				"messages":    msgs,
				"adminOnline": s.hub.IsAdminOnline(),
			})
		case http.MethodPost:
			var req struct {
				SessionID  string `json:"sessionId"`
				VisitorID  string `json:"visitorId"`
				SenderName string `json:"senderName"`
				Content    string `json:"content"`
				ImageURL   string `json:"imageUrl"`
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, maxJSONBytes)).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "消息 JSON 格式无效")
				return
			}
			if visID == "" && req.VisitorID != "" {
				visID = sanitizeVisitorID(req.VisitorID)
			}
			senderLabel := cleanStr(dispName, cleanStr(req.SenderName, uname))
			// Note: when sending from /api/v1/site/support/messages, sender is ALWAYS treated as user side
			// (even in local mode where local-admin tests user widget), while /api/v1/webmaster/support/reply sends as admin!
			sess, msg, err := s.SendSupportMessage(req.SessionID, "user", cleanStr(uid, visID), senderLabel, req.Content, req.ImageURL, false, uid, visID)
			if err != nil {
				writeDomainErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":      true,
				"session": sess,
				"message": msg,
			})
		default:
			writeErr(w, http.StatusMethodNotAllowed, "GET or POST required")
		}
	})

	mux.HandleFunc("/api/v1/site/support/read", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		uid, _, _, _, _, visID, _ := resolveCaller(r, opts)
		var req struct {
			SessionID string `json:"sessionId"`
			VisitorID string `json:"visitorId"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, maxJSONBytes)).Decode(&req)
		if visID == "" && req.VisitorID != "" {
			visID = sanitizeVisitorID(req.VisitorID)
		}
		sess, err := s.MarkSessionRead(req.SessionID, false, uid, visID)
		if err != nil {
			writeDomainErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "session": sess})
	})

	mux.HandleFunc("/api/v1/site/support/upload", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		uid, _, _, _, _, visID, _ := resolveCaller(r, opts)
		ownerKey := buildOwnerKey(uid, visID)
		if ownerKey == "" {
			writeErr(w, http.StatusUnauthorized, "缺少会话身份标识")
			return
		}
		s.handleMultipartMediaUpload(w, r, ownerKey)
	})

	mux.HandleFunc("/api/v1/site/support/media/", func(w http.ResponseWriter, r *http.Request) {
		rawID := strings.TrimPrefix(r.URL.Path, "/api/v1/site/support/media/")
		if err := s.ServeSupportMedia(w, r, rawID); err != nil {
			writeDomainErr(w, err)
		}
	})

	// =========================================================================
	// C. Real-Time WebSocket Endpoint (/ws/support)
	// =========================================================================
	mux.HandleFunc("/ws/support", func(w http.ResponseWriter, r *http.Request) {
		roleParam := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("role")))
		if roleParam == "admin" {
			adminID, adminName, ok := enforceAdmin(w, r, opts)
			if !ok {
				return
			}
			conn, err := ws.Upgrade(w, r)
			if err != nil {
				return
			}
			cl := &wsClient{
				conn:    conn,
				isAdmin: true,
				adminID: adminID,
			}
			admCount, _ := s.hub.register(cl)
			s.hub.BroadcastAll(map[string]any{
				"type":        "support.presence",
				"adminOnline": admCount > 0,
			})
			defer func() {
				remAdm, _ := s.hub.unregister(cl)
				s.hub.BroadcastAll(map[string]any{
					"type":        "support.presence",
					"adminOnline": remAdm > 0,
				})
			}()

			actorLabel := cleanStr(adminName, "花花站长")
			if opts.ResolveUserDetail != nil {
				if disp, _, _ := opts.ResolveUserDetail(adminID); disp != "" {
					actorLabel = disp
				}
			}
			for {
				raw, err := conn.ReadMessage()
				if err != nil {
					return
				}
				var frame struct {
					Type      string `json:"type"`
					SessionID string `json:"sessionId"`
					Content   string `json:"content"`
					ImageURL  string `json:"imageUrl"`
				}
				if json.Unmarshal(raw, &frame) != nil {
					continue
				}
				switch frame.Type {
				case "ping":
					_ = conn.WriteText([]byte(`{"type":"pong"}`))
				case "send":
					if frame.SessionID != "" {
						_, _, _ = s.SendSupportMessage(frame.SessionID, "admin", adminID, actorLabel, frame.Content, frame.ImageURL, true, adminID, "")
					}
				case "read":
					if frame.SessionID != "" {
						_, _ = s.MarkSessionRead(frame.SessionID, true, adminID, "")
					}
				case "typing":
					if frame.SessionID != "" {
						s.hub.BroadcastToSession(frame.SessionID, map[string]any{
							"type":       "support.typing",
							"sessionId":  frame.SessionID,
							"senderRole": "admin",
						})
					}
				}
			}
		}

		// User / Visitor WS connection
		sessionID := strings.TrimSpace(r.URL.Query().Get("sessionId"))
		uid, uname, dispName, _, _, visID, _ := resolveCaller(r, opts)
		sess, err := s.AuthorizeSessionAccess(sessionID, false, uid, visID)
		if err != nil {
			writeDomainErr(w, err)
			return
		}
		conn, err := ws.Upgrade(w, r)
		if err != nil {
			return
		}
		cl := &wsClient{
			conn:      conn,
			isAdmin:   false,
			sessionID: sess.ID,
			ownerKey:  sess.OwnerKey,
		}
		admCount, sessOnline := s.hub.register(cl)
		s.hub.BroadcastToSession(sess.ID, map[string]any{
			"type":        "support.presence",
			"sessionId":   sess.ID,
			"userOnline":  sessOnline,
			"adminOnline": admCount > 0,
		})
		defer func() {
			remAdm, remUserOnline := s.hub.unregister(cl)
			s.hub.BroadcastToSession(sess.ID, map[string]any{
				"type":        "support.presence",
				"sessionId":   sess.ID,
				"userOnline":  remUserOnline,
				"adminOnline": remAdm > 0,
			})
		}()

		senderLabel := cleanStr(dispName, cleanStr(sess.DisplayName, uname))
		for {
			raw, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var frame struct {
				Type     string `json:"type"`
				Content  string `json:"content"`
				ImageURL string `json:"imageUrl"`
			}
			if json.Unmarshal(raw, &frame) != nil {
				continue
			}
			switch frame.Type {
			case "ping":
				_ = conn.WriteText([]byte(`{"type":"pong"}`))
			case "send":
				_, _, _ = s.SendSupportMessage(sess.ID, "user", cleanStr(uid, visID), senderLabel, frame.Content, frame.ImageURL, false, uid, visID)
			case "read":
				_, _ = s.MarkSessionRead(sess.ID, false, uid, visID)
			case "typing":
				s.hub.BroadcastToAdmins(map[string]any{
					"type":       "support.typing",
					"sessionId":  sess.ID,
					"senderRole": "user",
					"senderName": senderLabel,
				})
			}
		}
	})
}

func (s *Service) handleMultipartMediaUpload(w http.ResponseWriter, r *http.Request, ownerKey string) {
	r.Body = http.MaxBytesReader(w, r.Body, MaxSupportMediaBytes+(1<<20))
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "图片上传表单无效或大小超过 10MB")
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "缺少图片文件字段 file")
		return
	}
	defer file.Close()
	meta, err := s.UploadSupportMedia(ownerKey, hdr.Filename, file)
	if err != nil {
		writeDomainErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":    true,
		"media": meta,
	})
}

type conversationSummary struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Status    string    `json:"status"`
	UpdatedAt time.Time `json:"updatedAt"`
}
