package siteadmin

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/releaseblocks"
)

const (
	maxJSONBodyBytes      = 1 << 20   // 1 MiB
	maxReleaseUploadBytes = 512 << 20 // 512 MiB
)

// RegisterRoutes mounts all /api/v1/site-admin/* (strict admin RBAC) and /api/v1/site/* (public/user) routes.
func (s *Service) RegisterRoutes(mux *http.ServeMux, opts RouteOptions) {
	if mux == nil {
		return
	}
	if opts.OnUserAction != nil {
		s.SetOnUserAction(opts.OnUserAction)
	}

	// Admin-only routes (strictly gated by opts.RequireAdmin)
	mux.HandleFunc("/api/v1/site-admin/overview", func(w http.ResponseWriter, r *http.Request) {
		s.handleAdminOverview(w, r, opts)
	})
	mux.HandleFunc("/api/v1/site-admin/login-logs", func(w http.ResponseWriter, r *http.Request) {
		s.handleAdminLoginLogs(w, r, opts)
	})
	mux.HandleFunc("/api/v1/site-admin/users/risk", func(w http.ResponseWriter, r *http.Request) {
		s.handleAdminUsersRisk(w, r, opts)
	})
	mux.HandleFunc("/api/v1/site-admin/users/action", func(w http.ResponseWriter, r *http.Request) {
		s.handleAdminUserAction(w, r, opts)
	})
	mux.HandleFunc("/api/v1/site-admin/payment-destinations", func(w http.ResponseWriter, r *http.Request) {
		s.handleAdminPaymentDestinations(w, r, opts)
	})
	mux.HandleFunc("/api/v1/site-admin/payment-destinations/", func(w http.ResponseWriter, r *http.Request) {
		s.handleAdminPaymentDestinations(w, r, opts)
	})
	mux.HandleFunc("/api/v1/site-admin/payment-ledger", func(w http.ResponseWriter, r *http.Request) {
		s.handleAdminPaymentLedger(w, r, opts)
	})
	mux.HandleFunc("/api/v1/site-admin/antibot/config", func(w http.ResponseWriter, r *http.Request) {
		s.handleAdminAntiBotConfig(w, r, opts)
	})
	mux.HandleFunc("/api/v1/site-admin/antibot/events", func(w http.ResponseWriter, r *http.Request) {
		s.handleAdminAntiBotEvents(w, r, opts)
	})
	mux.HandleFunc("/api/v1/site-admin/releases", func(w http.ResponseWriter, r *http.Request) {
		s.handleAdminReleases(w, r, opts)
	})
	mux.HandleFunc("/api/v1/site-admin/releases/upload", func(w http.ResponseWriter, r *http.Request) {
		s.handleAdminReleaseUpload(w, r, opts)
	})
	mux.HandleFunc("/api/v1/site-admin/download-logs", func(w http.ResponseWriter, r *http.Request) {
		s.handleAdminDownloadLogs(w, r, opts)
	})

	// Public & Unified User routes
	mux.HandleFunc("/api/v1/site/public-info", func(w http.ResponseWriter, r *http.Request) {
		s.handlePublicInfo(w, r, opts)
	})
	mux.HandleFunc("/api/v1/site/updates/check", func(w http.ResponseWriter, r *http.Request) {
		s.handleCheckUpdates(w, r, opts)
	})
	mux.HandleFunc("/api/v1/site/antibot/challenge", func(w http.ResponseWriter, r *http.Request) {
		s.handleAntiBotChallenge(w, r)
	})
	mux.HandleFunc("/api/v1/site/antibot/verify", func(w http.ResponseWriter, r *http.Request) {
		s.handleAntiBotVerify(w, r, opts)
	})
	mux.HandleFunc("/api/v1/site/download/latest", func(w http.ResponseWriter, r *http.Request) {
		s.handleDownloadLatest(w, r, opts)
	})
}

// =============================================================================
// Auth Gate Wrappers (Fail-Closed)
// =============================================================================

type statusTrackingWriter struct {
	http.ResponseWriter
	written bool
}

func (tw *statusTrackingWriter) WriteHeader(code int) {
	tw.written = true
	tw.ResponseWriter.WriteHeader(code)
}

func (tw *statusTrackingWriter) Write(p []byte) (int, error) {
	tw.written = true
	return tw.ResponseWriter.Write(p)
}

func enforceAdmin(w http.ResponseWriter, r *http.Request, opts RouteOptions) (userID, username string, ok bool) {
	if opts.RequireAdmin == nil {
		writeSiteErr(w, newSiteError(http.StatusUnauthorized, ErrCodeUnauthorized, "管理员认证未配置，拒绝访问", nil))
		return "", "", false
	}
	tw := &statusTrackingWriter{ResponseWriter: w}
	uid, uname, allowed := opts.RequireAdmin(tw, r)
	if !allowed {
		if !tw.written {
			writeSiteErr(w, newSiteError(http.StatusUnauthorized, ErrCodeUnauthorized, "需要管理员登录鉴权", nil))
		}
		return "", "", false
	}
	return uid, uname, true
}

func enforceAuth(w http.ResponseWriter, r *http.Request, opts RouteOptions) (userID, username, role string, ok bool) {
	if opts.RequireAuth == nil {
		writeSiteErr(w, newSiteError(http.StatusUnauthorized, ErrCodeUnauthorized, "用户认证未配置，请先登录", nil))
		return "", "", "", false
	}
	tw := &statusTrackingWriter{ResponseWriter: w}
	uid, uname, rRole, allowed := opts.RequireAuth(tw, r)
	if !allowed {
		if !tw.written {
			writeSiteErr(w, newSiteError(http.StatusUnauthorized, ErrCodeUnauthorized, "请先登录统一账号后再执行下载", nil))
		}
		return "", "", "", false
	}
	return uid, uname, rRole, true
}

// =============================================================================
// Admin Handlers (/api/v1/site-admin/*)
// =============================================================================

func (s *Service) handleAdminOverview(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	if _, _, ok := enforceAdmin(w, r, opts); !ok {
		return
	}
	if r.Method != http.MethodGet {
		writeSiteErr(w, newSiteError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET 请求", nil))
		return
	}
	var ext ExternalOverviewStats
	if opts.StatsProvider != nil {
		ext = opts.StatsProvider()
	}
	overview := s.GetOverview(ext)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"overview": overview,
	})
}

func (s *Service) handleAdminLoginLogs(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	if _, _, ok := enforceAdmin(w, r, opts); !ok {
		return
	}
	if r.Method != http.MethodGet {
		writeSiteErr(w, newSiteError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET 请求", nil))
		return
	}
	q := r.URL.Query()
	res := s.ListLoginLogs(LoginLogFilter{
		Username:       q.Get("username"),
		UserID:         q.Get("userId"),
		IP:             q.Get("ip"),
		MachineID:      q.Get("machineId"),
		ClientSurface:  q.Get("clientSurface"),
		OnlyBotSuspect: parseQueryBool(q.Get("onlyBotSuspect")),
		OnlyFailed:     parseQueryBool(q.Get("onlyFailed")),
		Page:           parseQueryInt(q.Get("page"), 1),
		PageSize:       parseQueryInt(q.Get("pageSize"), 20),
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"items":    res.Items,
		"total":    res.Total,
		"page":     res.Page,
		"pageSize": res.PageSize,
	})
}

func (s *Service) handleAdminUsersRisk(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	if _, _, ok := enforceAdmin(w, r, opts); !ok {
		return
	}
	if r.Method != http.MethodGet {
		writeSiteErr(w, newSiteError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET 请求", nil))
		return
	}
	q := r.URL.Query()
	res := s.ListUserRisks(UserRiskFilter{
		UserID:     q.Get("userId"),
		Username:   q.Get("username"),
		OnlyBot:    parseQueryBool(q.Get("onlyBot")),
		OnlyBanned: parseQueryBool(q.Get("onlyBanned")),
		Page:       parseQueryInt(q.Get("page"), 1),
		PageSize:   parseQueryInt(q.Get("pageSize"), 20),
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"items":    res.Items,
		"total":    res.Total,
		"page":     res.Page,
		"pageSize": res.PageSize,
	})
}

func (s *Service) handleAdminUserAction(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	_, adminName, ok := enforceAdmin(w, r, opts)
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		writeSiteErr(w, newSiteError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 POST 请求", nil))
		return
	}
	var req AdminUserActionRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeSiteErr(w, newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "请求体 JSON 格式无效", nil))
		return
	}
	req.Actor = defaultNonEmpty(adminName, "admin")

	rec, err := s.adminOperateUserWithCallback(req, opts.OnUserAction)
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":   true,
		"risk": rec,
	})
}

func (s *Service) handleAdminPaymentDestinations(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	if _, _, ok := enforceAdmin(w, r, opts); !ok {
		return
	}

	switch r.Method {
	case http.MethodGet:
		channel := r.URL.Query().Get("channel")
		items := s.ListPaymentDestinations(channel)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"items": items,
			"total": len(items),
		})

	case http.MethodPost, http.MethodPut:
		var dto struct {
			ID               string            `json:"id"`
			Channel          string            `json:"channel"`
			Label            string            `json:"label"`
			BeneficiaryName  string            `json:"beneficiaryName"`
			AccountMasked    string            `json:"accountMasked"`
			SettlementTarget string            `json:"settlementTarget"`
			MerchantID       string            `json:"merchantId"`
			NotifyURL        string            `json:"notifyUrl"`
			Environment      string            `json:"environment"`
			IsDefault        bool              `json:"isDefault"`
			Enabled          *bool             `json:"enabled"`
			SecretConfig     map[string]string `json:"secretConfig"`
		}
		if err := decodeJSONBody(r, &dto); err != nil {
			writeSiteErr(w, newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "收款位置 JSON 格式无效", nil))
			return
		}
		enabled := true
		if dto.Enabled != nil {
			enabled = *dto.Enabled
		}
		dest, err := s.UpsertPaymentDestination(PaymentDestination{
			ID:               dto.ID,
			Channel:          dto.Channel,
			Label:            dto.Label,
			BeneficiaryName:  dto.BeneficiaryName,
			AccountMasked:    dto.AccountMasked,
			SettlementTarget: dto.SettlementTarget,
			MerchantID:       dto.MerchantID,
			NotifyURL:        dto.NotifyURL,
			Environment:      dto.Environment,
			IsDefault:        dto.IsDefault,
			Enabled:          enabled,
			SecretConfig:     dto.SecretConfig,
		})
		if err != nil {
			writeAnyErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"destination": dest,
		})

	case http.MethodDelete:
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id == "" {
			const prefix = "/api/v1/site-admin/payment-destinations/"
			if strings.HasPrefix(r.URL.Path, prefix) {
				id = strings.TrimSpace(strings.TrimPrefix(r.URL.Path, prefix))
			}
		}
		if id == "" && r.Body != nil {
			var body struct {
				ID string `json:"id"`
			}
			_ = decodeJSONBody(r, &body)
			id = strings.TrimSpace(body.ID)
		}
		if err := s.DeletePaymentDestination(id); err != nil {
			writeAnyErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"deletedId": id,
		})

	default:
		writeSiteErr(w, newSiteError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET/POST/DELETE 请求", nil))
	}
}

func (s *Service) handleAdminPaymentLedger(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	if _, _, ok := enforceAdmin(w, r, opts); !ok {
		return
	}
	if r.Method != http.MethodGet {
		writeSiteErr(w, newSiteError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET 请求", nil))
		return
	}
	q := r.URL.Query()
	ledger := s.BuildPayoutLedger(PayoutLedgerFilter{
		DestinationID: q.Get("destinationId"),
		Channel:       q.Get("channel"),
		Status:        q.Get("status"),
		ClientSurface: q.Get("clientSurface"),
		UserID:        q.Get("userId"),
		OrderNo:       q.Get("orderNo"),
		Page:          parseQueryInt(q.Get("page"), 1),
		PageSize:      parseQueryInt(q.Get("pageSize"), 20),
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"ledger": ledger,
	})
}

func (s *Service) handleAdminAntiBotConfig(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	_, adminName, ok := enforceAdmin(w, r, opts)
	if !ok {
		return
	}

	switch r.Method {
	case http.MethodGet:
		cfg := s.GetAntiBotConfig()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"config": cfg,
		})
	case http.MethodPost, http.MethodPut:
		var upd AntiBotConfigUpdate
		if err := decodeJSONBody(r, &upd); err != nil {
			writeSiteErr(w, newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "防机器人配置 JSON 格式无效", nil))
			return
		}
		cfg, err := s.UpdateAntiBotConfig(upd, defaultNonEmpty(adminName, "admin"))
		if err != nil {
			writeAnyErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"config": cfg,
		})
	default:
		writeSiteErr(w, newSiteError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET/POST 请求", nil))
	}
}

func (s *Service) handleAdminAntiBotEvents(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	if _, _, ok := enforceAdmin(w, r, opts); !ok {
		return
	}
	if r.Method != http.MethodGet {
		writeSiteErr(w, newSiteError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET 请求", nil))
		return
	}
	q := r.URL.Query()
	res := s.ListAntiBotEvents(AntiBotEventFilter{
		Scene:       q.Get("scene"),
		IP:          q.Get("ip"),
		UserID:      q.Get("userId"),
		Action:      q.Get("action"),
		OnlySuspect: parseQueryBool(q.Get("onlySuspect")),
		Page:        parseQueryInt(q.Get("page"), 1),
		PageSize:    parseQueryInt(q.Get("pageSize"), 20),
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"items":    res.Items,
		"total":    res.Total,
		"page":     res.Page,
		"pageSize": res.PageSize,
	})
}

func (s *Service) handleAdminReleases(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	if _, _, ok := enforceAdmin(w, r, opts); !ok {
		return
	}

	switch r.Method {
	case http.MethodGet:
		channel := r.URL.Query().Get("channel")
		items := s.ListSoftwareReleases(channel)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"items": items,
			"total": len(items),
		})
	case http.MethodPost, http.MethodPut:
		var dto struct {
			ID                     string `json:"id"`
			Version                string `json:"version"`
			Channel                string `json:"channel"`
			FileName               string `json:"fileName"`
			SHA256                 string `json:"sha256"`
			SizeBytes              int64  `json:"sizeBytes"`
			ReleaseNotes           string `json:"releaseNotes"`
			DownloadMode           string `json:"downloadMode"`
			PrimaryDownloadURL     string `json:"primaryDownloadUrl"`
			FallbackDownloadURL    string `json:"fallbackDownloadUrl"`
			Mandatory              bool   `json:"mandatory"`
			RequireLoginToDownload bool   `json:"requireLoginToDownload"`
			IsActive               *bool  `json:"isActive"`
		}
		if err := decodeJSONBody(r, &dto); err != nil {
			writeSiteErr(w, newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "软件版本配置 JSON 格式无效", nil))
			return
		}
		isActive := true
		if dto.IsActive != nil {
			isActive = *dto.IsActive
		}
		rel, err := s.UpsertSoftwareRelease(SoftwareRelease{
			ID:                     dto.ID,
			Version:                dto.Version,
			Channel:                dto.Channel,
			FileName:               dto.FileName,
			SHA256:                 dto.SHA256,
			SizeBytes:              dto.SizeBytes,
			ReleaseNotes:           dto.ReleaseNotes,
			DownloadMode:           dto.DownloadMode,
			PrimaryDownloadURL:     dto.PrimaryDownloadURL,
			FallbackDownloadURL:    dto.FallbackDownloadURL,
			Mandatory:              dto.Mandatory,
			RequireLoginToDownload: dto.RequireLoginToDownload,
			IsActive:               isActive,
		})
		if err != nil {
			writeAnyErr(w, err)
			return
		}
		if rel.IsActive {
			adminaccess.StateDiff(r, "active")
		} else {
			adminaccess.StateDiff(r, "inactive")
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"release": rel,
		})
	default:
		writeSiteErr(w, newSiteError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET/POST 请求", nil))
	}
}

func (s *Service) handleAdminReleaseUpload(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	if _, _, ok := enforceAdmin(w, r, opts); !ok {
		return
	}
	if r.Method != http.MethodPost {
		writeSiteErr(w, newSiteError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 POST 请求", nil))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxReleaseUploadBytes)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) || strings.Contains(strings.ToLower(err.Error()), "request body too large") {
			writeSiteErr(w, newSiteError(http.StatusRequestEntityTooLarge, ErrCodeInvalidRequest, "安装包体积超过 512MB 上传上限", nil))
			return
		}
		writeSiteErr(w, newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "上传表单解析失败: "+err.Error(), nil))
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()

	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeSiteErr(w, newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "缺少安装包文件字段 file", nil))
		return
	}
	defer file.Close()

	rel, err := s.SaveUploadedRelease(UploadReleaseInput{
		Version:                r.FormValue("version"),
		Channel:                r.FormValue("channel"),
		OriginalFileName:       hdr.Filename,
		ReleaseNotes:           r.FormValue("releaseNotes"),
		Mandatory:              parseQueryBool(r.FormValue("mandatory")),
		RequireLoginToDownload: parseQueryBool(r.FormValue("requireLoginToDownload")),
	}, file)
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	if rel.IsActive {
		adminaccess.StateDiff(r, "active")
	} else {
		adminaccess.StateDiff(r, "inactive")
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"release": rel,
	})
}

func (s *Service) handleAdminDownloadLogs(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	if _, _, ok := enforceAdmin(w, r, opts); !ok {
		return
	}
	if r.Method != http.MethodGet {
		writeSiteErr(w, newSiteError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET 请求", nil))
		return
	}
	q := r.URL.Query()
	res := s.ListDownloadLogs(DownloadLogFilter{
		Version:  q.Get("version"),
		UserID:   q.Get("userId"),
		IP:       q.Get("ip"),
		Page:     parseQueryInt(q.Get("page"), 1),
		PageSize: parseQueryInt(q.Get("pageSize"), 20),
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"items":    res.Items,
		"total":    res.Total,
		"page":     res.Page,
		"pageSize": res.PageSize,
	})
}

// =============================================================================
// Public & Unified User Handlers (/api/v1/site/*)
// =============================================================================

func (s *Service) handlePublicInfo(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	if r.Method != http.MethodGet {
		writeSiteErr(w, newSiteError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET 请求", nil))
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	info := s.GetPublicSiteInfo(opts.LocalInstallerPath)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":   true,
		"site": info,
	})
}

func (s *Service) handleCheckUpdates(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	if r.Method != http.MethodGet {
		writeSiteErr(w, newSiteError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET 请求", nil))
		return
	}
	q := r.URL.Query()
	if cv := strings.TrimSpace(q.Get("currentVersion")); cv != "" && opts.OnUpdateCheck != nil {
		opts.OnUpdateCheck(r, cv)
	}
	res, err := s.CheckSoftwareUpdate(q.Get("currentVersion"), q.Get("channel"), opts.LocalInstallerPath)
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, res)
}

func (s *Service) handleAntiBotChallenge(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeSiteErr(w, newSiteError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 POST 请求", nil))
		return
	}
	var req AntiBotChallengeRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeSiteErr(w, newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "请求体 JSON 格式无效", nil))
		return
	}
	clientIP := extractClientIP(r)
	ch, err := s.IssueChallenge(req.Scene, clientIP)
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"challenge": ch,
	})
}

func (s *Service) handleAntiBotVerify(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	if r.Method != http.MethodPost {
		writeSiteErr(w, newSiteError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 POST 请求", nil))
		return
	}
	var req VerifyChallengeRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeSiteErr(w, newSiteError(http.StatusBadRequest, ErrCodeInvalidRequest, "请求体 JSON 格式无效", nil))
		return
	}
	if req.UserID == "" && opts.OptionalAuth != nil {
		if uid, uname, _, loggedIn := opts.OptionalAuth(r); loggedIn {
			req.UserID = uid
			req.Username = uname
		}
	}
	clientIP := extractClientIP(r)
	res, err := s.VerifyChallenge(r.Context(), req, clientIP)
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Service) handleDownloadLatest(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeSiteErr(w, newSiteError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET 请求", nil))
		return
	}

	channel := r.URL.Query().Get("channel")
	rel, found := s.GetLatestSoftwareRelease(channel)
	if !found || rel == nil {
		writeSiteErr(w, newSiteError(http.StatusNotFound, ErrCodeDownloadNotFound, "暂无可下载的软件版本", nil))
		return
	}

	var userID, username string
	// 官网下载客户端（surface=website）始终要求登录统一账号，
	// 不受发布记录 requireLoginToDownload 开关影响。
	websiteSurface := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("surface")), "website")
	if rel.RequireLoginToDownload || websiteSurface {
		uid, uname, _, ok := enforceAuth(w, r, opts)
		if !ok {
			return
		}
		userID = uid
		username = uname
	} else if opts.OptionalAuth != nil {
		if uid, uname, _, loggedIn := opts.OptionalAuth(r); loggedIn {
			userID = uid
			username = uname
		}
	}

	clientIP := extractClientIP(r)
	riskCheck := s.IsUserBlockedOrBot(userID, clientIP)
	if riskCheck.Blocked {
		action := "blocked_bot"
		code := ErrCodeBotBlocked
		if riskCheck.IPBlacklisted {
			action = "blocked_blacklist"
		}
		if riskCheck.IsBanned {
			code = ErrCodeUserBanned
		}
		s.antibot.recordEvent(AntiBotEvent{
			Scene:      SceneDownload,
			IP:         clientIP,
			UserID:     userID,
			Username:   username,
			Action:     action,
			Passed:     false,
			BotSuspect: riskCheck.IsBot || riskCheck.IPBlacklisted,
			Provider:   s.GetAntiBotConfig().Provider,
			Reason:     riskCheck.Reason,
			CreatedAt:  s.now(),
		})
		writeSiteErr(w, newSiteError(http.StatusForbidden, code, riskCheck.Reason, nil))
		return
	}

	humanVerified := false
	if s.ShouldRequireHumanCheck(SceneDownload, userID, clientIP) {
		token := strings.TrimSpace(r.Header.Get("X-Human-Pass-Token"))
		if token == "" {
			token = strings.TrimSpace(r.URL.Query().Get("humanPassToken"))
		}
		if err := s.ConsumeHumanPassToken(token, SceneDownload, clientIP); err != nil {
			writeAnyErr(w, err)
			return
		}
		humanVerified = true
		if userID != "" {
			s.ClearUserForceHumanCheck(userID)
		}
	}

	surface := defaultNonEmpty(r.URL.Query().Get("surface"), SurfaceDownloadCenter)
	verified, err := s.VerifiedRelease(channel, opts.LocalInstallerPath, false)
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	q := r.URL.Query()
	if rel.ID != verified.ID || !rel.UpdatedAt.Equal(verified.UpdatedAt) || q.Get("version") != "" && q.Get("version") != verified.Version || q.Get("sha256") != "" && !strings.EqualFold(q.Get("sha256"), verified.SHA256) {
		writeAnyErr(w, mismatch("安装包清单已变化，请重新检查版本"))
		return
	}
	rel = verified

	if rel.DownloadMode == DownloadModeCDNRedirect {
		safeURL, err := ValidateDownloadURL(rel.PrimaryDownloadURL, true)
		if err != nil {
			writeAnyErr(w, err)
			return
		}
		_, _ = s.RecordDownload(DownloadLog{
			ReleaseID:     rel.ID,
			Version:       rel.Version,
			Channel:       rel.Channel,
			FileName:      rel.FileName,
			DownloadMode:  rel.DownloadMode,
			UserID:        userID,
			Username:      username,
			IP:            clientIP,
			UserAgent:     r.UserAgent(),
			ClientSurface: surface,
			HumanVerified: humanVerified,
		})
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Huahua-Release-Version", rel.Version)
		http.Redirect(w, r, safeURL, http.StatusFound)
		return
	}

	// local_file mode: secure zero-traversal file streaming (prioritize admin-uploaded managed package, fallback to LocalInstallerPath)
	resolvedPath, err := s.resolveReleaseFilePath(rel, opts.LocalInstallerPath)
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	f, err := os.Open(resolvedPath)
	if err != nil {
		writeSiteErr(w, newSiteError(http.StatusNotFound, ErrCodeDownloadNotFound, "无法打开托管安装包文件", nil))
		return
	}
	defer f.Close()
	if err := s.streams.verify(f, rel); err != nil {
		writeAnyErr(w, err)
		return
	}
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		writeSiteErr(w, newSiteError(http.StatusNotFound, ErrCodeDownloadNotFound, "安装包目标无效", nil))
		return
	}

	if q.Get("blockmap") == "1" && rel.SHA256 != "" && strings.EqualFold(rel.SHA256, q.Get("sha256")) {
		if s.serveReleaseDelta(w, r, rel.Version, rel.SHA256, st.Size()) {
			return
		}
		blocks, e := releaseblocks.Index(f)
		if e != nil {
			writeAnyErr(w, e)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"sha256": rel.SHA256, "blocks": blocks})
		return
	}
	if rel.SHA256 != "" {
		w.Header().Set("ETag", strconv.Quote(rel.SHA256))
	}
	if r.Method == "GET" && r.Header.Get("Range") == "" {
		_, _ = s.RecordDownload(DownloadLog{
			ReleaseID:     rel.ID,
			Version:       rel.Version,
			Channel:       rel.Channel,
			FileName:      rel.FileName,
			DownloadMode:  rel.DownloadMode,
			UserID:        userID,
			Username:      username,
			IP:            clientIP,
			UserAgent:     r.UserAgent(),
			ClientSurface: surface,
			HumanVerified: humanVerified,
		})

	}
	safeFileName, _ := ValidateReleaseFileName(rel.FileName)
	if safeFileName == "" {
		safeFileName = "HuahuaToolbox-Setup.exe"
	}
	shaHeader := strings.TrimSpace(rel.SHA256)
	if shaHeader == "" {
		if _, computedSha, dErr := s.inspectLocalFileDigestCached(resolvedPath); dErr == nil {
			shaHeader = computedSha
		}
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, safeFileName))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Huahua-Release-Version", rel.Version)
	if shaHeader != "" {
		w.Header().Set("X-Huahua-SHA256", shaHeader)
	}
	http.ServeContent(w, r, safeFileName, st.ModTime(), f)
}

// =============================================================================
// HTTP & JSON Helpers
// =============================================================================

func extractClientIP(r *http.Request) string {
	if r == nil {
		return "127.0.0.1"
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		parts := strings.Split(xff, ",")
		if first := strings.TrimSpace(parts[0]); first != "" {
			return normalizeIP(first)
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return normalizeIP(xri)
	}
	return normalizeIP(r.RemoteAddr)
}

func decodeJSONBody(r *http.Request, dst any) error {
	if r == nil || r.Body == nil {
		return errors.New("empty request body")
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, maxJSONBodyBytes))
	return dec.Decode(dst)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeSiteErr(w http.ResponseWriter, err *SiteAdminError) {
	if err == nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{
			"ok":    false,
			"code":  ErrCodeInternal,
			"error": "未知内部错误",
		})
		return
	}
	status := err.Status
	if status == 0 {
		status = http.StatusBadRequest
	}
	body := map[string]any{
		"ok":    false,
		"code":  err.Code,
		"error": err.Message,
	}
	if err.Details != nil {
		body["details"] = err.Details
	}
	writeJSON(w, status, body)
}

func writeAnyErr(w http.ResponseWriter, err error) {
	if err == nil {
		return
	}
	var saErr *SiteAdminError
	if errors.As(err, &saErr) {
		writeSiteErr(w, saErr)
		return
	}
	writeSiteErr(w, newSiteError(http.StatusInternalServerError, ErrCodeInternal, err.Error(), nil))
}

func parseQueryInt(raw string, fallback int) int {
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return fallback
	}
	return v
}

func parseQueryBool(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
