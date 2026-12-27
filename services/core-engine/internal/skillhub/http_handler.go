package skillhub

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// RegisterRoutes mounts all Skill Hub & Workflow SOP REST endpoints onto mux.
// Designed for 2-line integration in cmd/core-engine/main.go with zero route conflict.
func (s *Service) RegisterRoutes(mux *http.ServeMux, opts RouteOptions) {
	if mux == nil {
		return
	}
	if opts.OnImportToRoom != nil {
		s.SetOnImportToRoom(opts.OnImportToRoom)
	}

	mux.HandleFunc("/api/v1/skills", func(w http.ResponseWriter, r *http.Request) {
		s.handleSkillsCollection(w, r, opts)
	})
	mux.HandleFunc("/api/v1/skills/", func(w http.ResponseWriter, r *http.Request) {
		s.handleSkillItemPath(w, r, opts)
	})
	mux.HandleFunc("/api/v1/skills/upload-package", func(w http.ResponseWriter, r *http.Request) {
		s.handleUploadPackage(w, r, opts)
	})
	mux.HandleFunc("/api/v1/skills/import-canvas", func(w http.ResponseWriter, r *http.Request) {
		s.handleImportCanvas(w, r, opts)
	})
	mux.HandleFunc("/api/v1/skills/download", func(w http.ResponseWriter, r *http.Request) {
		s.handleDownload(w, r, opts)
	})
	mux.HandleFunc("/api/v1/skills/like", func(w http.ResponseWriter, r *http.Request) {
		s.handleLike(w, r, opts)
	})
	mux.HandleFunc("/api/v1/skills/categories", func(w http.ResponseWriter, r *http.Request) {
		s.handleCategories(w, r)
	})
	mux.HandleFunc("/api/v1/skills/sync-yingce", func(w http.ResponseWriter, r *http.Request) {
		s.handleSyncYingce(w, r, opts)
	})
	mux.HandleFunc("/api/v1/skills/yingce-status", func(w http.ResponseWriter, r *http.Request) {
		s.handleYingceStatus(w, r)
	})
	mux.HandleFunc("/api/v1/skills/ai-targets", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeSkillErr(w, newSkillError(http.StatusMethodNotAllowed, ErrCodeMethodNotAllowed, "仅支持 GET", nil))
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"targets": s.ListAIToolTargets(),
		})
	})
	mux.HandleFunc("/api/v1/skills/install-ai", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeSkillErr(w, newSkillError(http.StatusMethodNotAllowed, ErrCodeMethodNotAllowed, "仅支持 POST", nil))
			return
		}
		actor := resolveOptionalActor(r, opts)
		raw, err := readLimitedBody(r.Body, 128<<10)
		if err != nil {
			writeAnyErr(w, err)
			return
		}
		var req AIToolInstallRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			writeSkillErr(w, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest, "安装参数无效", nil))
			return
		}
		res, err := s.InstallSkillToAITools(actor, req)
		if err != nil {
			writeAnyErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"result": res,
		})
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

func enforceAuth(w http.ResponseWriter, r *http.Request, opts RouteOptions) (Actor, bool) {
	if opts.RequireAuth == nil {
		writeSkillErr(w, newSkillError(http.StatusUnauthorized, ErrCodeUnauthorized, "用户认证未配置，请先登录", nil))
		return Actor{}, false
	}
	tw := &statusTrackingWriter{ResponseWriter: w}
	uid, uname, role, allowed := opts.RequireAuth(tw, r)
	if !allowed {
		if !tw.written {
			writeSkillErr(w, newSkillError(http.StatusUnauthorized, ErrCodeUnauthorized, "请先登录后再执行该操作", nil))
		}
		return Actor{}, false
	}
	return Actor{
		UserID:   strings.TrimSpace(uid),
		Username: strings.TrimSpace(uname),
		Role:     strings.TrimSpace(role),
		LoggedIn: true,
	}, true
}

func resolveOptionalActor(r *http.Request, opts RouteOptions) Actor {
	if opts.OptionalAuth == nil {
		return Actor{}
	}
	uid, uname, role, loggedIn := opts.OptionalAuth(r)
	if !loggedIn {
		return Actor{}
	}
	return Actor{
		UserID:   strings.TrimSpace(uid),
		Username: strings.TrimSpace(uname),
		Role:     strings.TrimSpace(role),
		LoggedIn: true,
	}
}

// =============================================================================
// Route Handlers
// =============================================================================

func (s *Service) handleSkillsCollection(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	switch r.Method {
	case http.MethodGet:
		actor := resolveOptionalActor(r, opts)
		if id := strings.TrimSpace(r.URL.Query().Get("id")); id != "" {
			item, err := s.GetSkill(actor, id)
			if err != nil {
				writeAnyErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":    true,
				"skill": item,
			})
			return
		}
		q := r.URL.Query()
		items := s.ListSkills(actor, ListFilter{
			Kind:       q.Get("kind"),
			Category:   q.Get("category"),
			Query:      q.Get("q"),
			Tag:        q.Get("tag"),
			AuthorID:   q.Get("authorId"),
			Visibility: q.Get("visibility"),
			Sort:       q.Get("sort"),
		})
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"total": len(items),
			"items": items,
		})

	case http.MethodPost:
		actor, ok := enforceAuth(w, r, opts)
		if !ok {
			return
		}
		raw, err := readLimitedBody(r.Body, MaxPackageBytes)
		if err != nil {
			writeAnyErr(w, err)
			return
		}
		var input CreateSkillInput
		if err := json.Unmarshal(raw, &input); err != nil {
			writeSkillErr(w, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest, fmt.Sprintf("请求体 JSON 解析失败: %v", err), nil))
			return
		}
		created, err := s.CreateSkill(actor, input)
		if err != nil {
			writeAnyErr(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{
			"ok":    true,
			"skill": created,
		})

	case http.MethodPut:
		s.handleUpdateSkill(w, r, opts, strings.TrimSpace(r.URL.Query().Get("id")))

	case http.MethodDelete:
		s.handleDeleteSkill(w, r, opts, strings.TrimSpace(r.URL.Query().Get("id")))

	default:
		writeSkillErr(w, newSkillError(http.StatusMethodNotAllowed, ErrCodeMethodNotAllowed, "不支持的 HTTP 方法", nil))
	}
}

func (s *Service) handleSkillItemPath(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	id := strings.TrimPrefix(r.URL.Path, "/api/v1/skills/")
	id = strings.TrimSpace(id)
	if id == "" || strings.Contains(id, "/") {
		writeSkillErr(w, newSkillError(http.StatusNotFound, ErrCodeNotFound, "接口路径不存在", nil))
		return
	}

	switch r.Method {
	case http.MethodGet:
		actor := resolveOptionalActor(r, opts)
		item, err := s.GetSkill(actor, id)
		if err != nil {
			writeAnyErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"skill": item,
		})
	case http.MethodPut:
		s.handleUpdateSkill(w, r, opts, id)
	case http.MethodDelete:
		s.handleDeleteSkill(w, r, opts, id)
	default:
		writeSkillErr(w, newSkillError(http.StatusMethodNotAllowed, ErrCodeMethodNotAllowed, "不支持的 HTTP 方法", nil))
	}
}

func (s *Service) handleUpdateSkill(w http.ResponseWriter, r *http.Request, opts RouteOptions, idFromRoute string) {
	actor, ok := enforceAuth(w, r, opts)
	if !ok {
		return
	}
	raw, err := readLimitedBody(r.Body, MaxPackageBytes)
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	var payload struct {
		ID string `json:"id"`
		UpdateSkillInput
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		writeSkillErr(w, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest, fmt.Sprintf("请求体 JSON 解析失败: %v", err), nil))
		return
	}
	targetID := firstNonEmpty(idFromRoute, payload.ID)
	updated, err := s.UpdateSkill(actor, targetID, payload.UpdateSkillInput)
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":    true,
		"skill": updated,
	})
}

func (s *Service) handleDeleteSkill(w http.ResponseWriter, r *http.Request, opts RouteOptions, idFromRoute string) {
	actor, ok := enforceAuth(w, r, opts)
	if !ok {
		return
	}
	targetID := strings.TrimSpace(idFromRoute)
	if targetID == "" && r.Body != nil {
		raw, err := readLimitedBody(r.Body, 64<<10)
		if err == nil && len(bytes.TrimSpace(raw)) > 0 {
			var body struct {
				ID string `json:"id"`
			}
			if json.Unmarshal(raw, &body) == nil {
				targetID = strings.TrimSpace(body.ID)
			}
		}
	}
	if err := s.DeleteSkill(actor, targetID); err != nil {
		writeAnyErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"deleted": targetID,
	})
}

func (s *Service) handleUploadPackage(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	if r.Method != http.MethodPost {
		writeSkillErr(w, newSkillError(http.StatusMethodNotAllowed, ErrCodeMethodNotAllowed, "仅支持 POST 方法上传技能包", nil))
		return
	}
	actor, ok := enforceAuth(w, r, opts)
	if !ok {
		return
	}

	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	var (
		filename  string
		rawBytes  []byte
		overrides *CreateSkillInput
	)

	if strings.HasPrefix(ct, "multipart/form-data") {
		// Allow small overhead for multipart boundaries & form metadata while keeping uploaded file <= 2MB.
		r.Body = http.MaxBytesReader(w, r.Body, MaxPackageBytes+(128<<10))
		if err := r.ParseMultipartForm(MaxPackageBytes); err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) || strings.Contains(strings.ToLower(err.Error()), "request body too large") {
				writeSkillErr(w, newSkillError(http.StatusRequestEntityTooLarge, ErrCodePayloadTooLarge, "上传文件超过 2MB 上限，已拦截", nil))
				return
			}
			writeSkillErr(w, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest, fmt.Sprintf("multipart 表单解析失败: %v", err), nil))
			return
		}
		if r.MultipartForm != nil {
			defer func() { _ = r.MultipartForm.RemoveAll() }()
		}

		file, hdr, err := r.FormFile("file")
		if err != nil {
			file, hdr, err = r.FormFile("package")
		}
		if err != nil {
			writeSkillErr(w, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest, "请上传名为 file 或 package 的 .zip / .md / .json 技能包文件", nil))
			return
		}
		defer func() { _ = file.Close() }()

		filename = hdr.Filename
		rawBytes, err = readLimitedBody(file, MaxPackageBytes)
		if err != nil {
			writeAnyErr(w, err)
			return
		}

		ov := &CreateSkillInput{
			Name:       r.FormValue("name"),
			Purpose:    r.FormValue("purpose"),
			UsageGuide: r.FormValue("usageGuide"),
			Category:   r.FormValue("category"),
			Kind:       r.FormValue("kind"),
			Visibility: firstNonEmpty(r.FormValue("visibility"), r.URL.Query().Get("visibility")),
			Version:    r.FormValue("version"),
		}
		if rawTags := strings.TrimSpace(r.FormValue("tags")); rawTags != "" {
			for _, t := range strings.Split(rawTags, ",") {
				if ct := strings.TrimSpace(t); ct != "" {
					ov.Tags = append(ov.Tags, ct)
				}
			}
		}
		overrides = ov
	} else {
		var err error
		rawBytes, err = readLimitedBody(r.Body, MaxPackageBytes)
		if err != nil {
			writeAnyErr(w, err)
			return
		}
		filename = firstNonEmpty(r.URL.Query().Get("filename"), r.Header.Get("X-Filename"))
		visOverride := strings.TrimSpace(r.URL.Query().Get("visibility"))

		// Support JSON envelope {"filename": "demo.md", "content": "---\n...", "visibility": "local"} as well as direct JSON skill file.
		if strings.Contains(ct, "application/json") || (len(bytes.TrimSpace(rawBytes)) > 0 && bytes.TrimSpace(rawBytes)[0] == '{') {
			var env struct {
				Filename   string `json:"filename"`
				Content    string `json:"content"`
				Name       string `json:"name"`
				Visibility string `json:"visibility"`
			}
			if json.Unmarshal(rawBytes, &env) == nil {
				if visOverride == "" && strings.TrimSpace(env.Visibility) != "" {
					visOverride = strings.TrimSpace(env.Visibility)
				}
				if strings.TrimSpace(env.Content) != "" && strings.TrimSpace(env.Name) == "" {
					filename = firstNonEmpty(env.Filename, filename, "skill.md")
					rawBytes = []byte(env.Content)
				} else if filename == "" {
					filename = "skill.json"
				}
			} else if filename == "" {
				filename = "skill.json"
			}
		} else if filename == "" {
			filename = "skill.md"
		}
		if visOverride != "" {
			overrides = &CreateSkillInput{Visibility: visOverride}
		}
	}

	if overrides != nil && strings.TrimSpace(overrides.Visibility) != "" {
		switch strings.ToLower(strings.TrimSpace(overrides.Visibility)) {
		case VisibilityLocal, "private", "self":
			overrides.Visibility = VisibilityLocal
		case VisibilityTeam:
			overrides.Visibility = VisibilityTeam
		case VisibilityPublic:
			overrides.Visibility = VisibilityPublic
		}
	}

	created, err := s.CreateSkillFromPackage(actor, filename, rawBytes, overrides)
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"ok":    true,
		"skill": created,
	})
}

func (s *Service) handleImportCanvas(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	if r.Method != http.MethodPost {
		writeSkillErr(w, newSkillError(http.StatusMethodNotAllowed, ErrCodeMethodNotAllowed, "仅支持 POST 方法导入花花画布", nil))
		return
	}
	actor, ok := enforceAuth(w, r, opts)
	if !ok {
		return
	}
	raw, err := readLimitedBody(r.Body, 128<<10)
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	var req CanvasImportRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		writeSkillErr(w, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest, fmt.Sprintf("请求体 JSON 解析失败: %v", err), nil))
		return
	}
	payload, err := s.ImportSkillToCanvas(actor, req, opts.OnImportToRoom)
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"import": payload,
	})
}

func (s *Service) handleDownload(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	if r.Method != http.MethodGet {
		writeSkillErr(w, newSkillError(http.StatusMethodNotAllowed, ErrCodeMethodNotAllowed, "仅支持 GET 方法下载技能包", nil))
		return
	}
	actor := resolveOptionalActor(r, opts)
	q := r.URL.Query()
	id := strings.TrimSpace(q.Get("id"))
	format := strings.TrimSpace(q.Get("format"))

	artifact, err := s.ExportSkill(actor, id, format, opts.CanDownloadCloudCore)
	if err != nil {
		writeAnyErr(w, err)
		return
	}

	disposition := fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`,
		artifact.ASCIIFile, url.PathEscape(artifact.UTF8File))
	w.Header().Set("Content-Type", artifact.ContentType)
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", strconv.Itoa(len(artifact.Data)))
	w.Header().Set("X-Skill-Downloads", strconv.Itoa(artifact.Downloads))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(artifact.Data)
}

func (s *Service) handleLike(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	if r.Method != http.MethodPost {
		writeSkillErr(w, newSkillError(http.StatusMethodNotAllowed, ErrCodeMethodNotAllowed, "仅支持 POST 方法点赞", nil))
		return
	}
	actor, ok := enforceAuth(w, r, opts)
	if !ok {
		return
	}

	var req struct {
		SkillID string `json:"skillId"`
		ID      string `json:"id"`
		Action  string `json:"action"` // toggle | like | unlike
	}
	if r.Body != nil {
		raw, err := readLimitedBody(r.Body, 32<<10)
		if err != nil {
			writeAnyErr(w, err)
			return
		}
		if len(bytes.TrimSpace(raw)) > 0 {
			if err := json.Unmarshal(raw, &req); err != nil {
				writeSkillErr(w, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest, fmt.Sprintf("请求体 JSON 解析失败: %v", err), nil))
				return
			}
		}
	}
	targetID := firstNonEmpty(req.SkillID, req.ID, r.URL.Query().Get("id"))
	res, err := s.LikeSkill(actor, targetID, req.Action)
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"skillId": res.SkillID,
		"liked":   res.Liked,
		"likes":   res.Likes,
	})
}

func (s *Service) handleCategories(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeSkillErr(w, newSkillError(http.StatusMethodNotAllowed, ErrCodeMethodNotAllowed, "仅支持 GET 方法查询分类", nil))
		return
	}
	cats := s.ListCategories()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"categories": cats,
	})
}

func (s *Service) handleSyncYingce(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	if r.Method != http.MethodPost {
		writeSkillErr(w, newSkillError(http.StatusMethodNotAllowed, ErrCodeMethodNotAllowed, "仅支持 POST 方法同步至花花画布本地技能库", nil))
		return
	}
	actor, ok := enforceAuth(w, r, opts)
	if !ok {
		return
	}
	raw, err := readLimitedBody(r.Body, 64<<10)
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	var req struct {
		SkillID string `json:"skillId"`
		ID      string `json:"id"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		writeSkillErr(w, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest, fmt.Sprintf("请求体 JSON 解析失败: %v", err), nil))
		return
	}
	res, err := s.SyncSkillToYingceDisk(actor, firstNonEmpty(req.SkillID, req.ID))
	if err != nil {
		writeAnyErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":   true,
		"sync": res,
	})
}

func (s *Service) handleYingceStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeSkillErr(w, newSkillError(http.StatusMethodNotAllowed, ErrCodeMethodNotAllowed, "仅支持 GET 方法查询花花画布技能包同步状态", nil))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"yingce": s.GetYingceSyncStatus(),
	})
}

// =============================================================================
// HTTP Helpers
// =============================================================================

func readLimitedBody(r io.Reader, maxBytes int64) ([]byte, error) {
	if r == nil {
		return nil, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest, "请求体不能为空", nil)
	}
	limited := io.LimitReader(r, maxBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return nil, newSkillError(http.StatusRequestEntityTooLarge, ErrCodePayloadTooLarge,
				fmt.Sprintf("请求体超过上限 (%d 字节)", maxBytes), nil)
		}
		return nil, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest, fmt.Sprintf("读取请求体失败: %v", err), nil)
	}
	if int64(len(data)) > maxBytes {
		return nil, newSkillError(http.StatusRequestEntityTooLarge, ErrCodePayloadTooLarge,
			fmt.Sprintf("上传内容超过大小限制（最大 %d 字节 / 2MB），已拦截", maxBytes), nil)
	}
	return data, nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeSkillErr(w http.ResponseWriter, err *SkillError) {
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
	var skErr *SkillError
	if errors.As(err, &skErr) {
		writeSkillErr(w, skErr)
		return
	}
	writeSkillErr(w, newSkillError(http.StatusInternalServerError, ErrCodeInternal, err.Error(), nil))
}
