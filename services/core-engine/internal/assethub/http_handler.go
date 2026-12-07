package assethub

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// RegisterRoutes mounts all Unified Media Asset Hub (Image & Voice) REST endpoints onto mux.
func (s *Service) RegisterRoutes(mux *http.ServeMux, opts RouteOptions) {
	if mux == nil {
		return
	}
	if opts.OnImportToRoom != nil {
		s.SetOnImportToRoom(opts.OnImportToRoom)
	}
	if opts.LocalMediaResolver != nil {
		s.SetLocalMediaResolver(opts.LocalMediaResolver)
	}

	mux.HandleFunc("/api/v1/assets", func(w http.ResponseWriter, r *http.Request) {
		s.handleAssetsCollection(w, r, opts)
	})
	mux.HandleFunc("/api/v1/assets/upload", func(w http.ResponseWriter, r *http.Request) {
		s.handleUploadAsset(w, r, opts)
	})
	mux.HandleFunc("/api/v1/assets/from-canvas", func(w http.ResponseWriter, r *http.Request) {
		s.handleFromCanvas(w, r, opts)
	})
	mux.HandleFunc("/api/v1/assets/categories", func(w http.ResponseWriter, r *http.Request) {
		s.handleCategories(w, r, opts)
	})
	mux.HandleFunc("/api/v1/assets/like", func(w http.ResponseWriter, r *http.Request) {
		s.handleLike(w, r, opts)
	})
	mux.HandleFunc("/api/v1/assets/visibility", func(w http.ResponseWriter, r *http.Request) {
		s.handleVisibility(w, r, opts)
	})
	mux.HandleFunc("/api/v1/assets/save-local", func(w http.ResponseWriter, r *http.Request) {
		s.handleSaveLocal(w, r, opts)
	})
	mux.HandleFunc("/api/v1/assets/local-vault", func(w http.ResponseWriter, r *http.Request) {
		s.handleLocalVault(w, r, opts)
	})
	mux.HandleFunc("/api/v1/assets/import-canvas", func(w http.ResponseWriter, r *http.Request) {
		s.handleImportCanvas(w, r, opts)
	})
	mux.HandleFunc("/api/v1/assets/sync-yingce", func(w http.ResponseWriter, r *http.Request) {
		s.handleSyncYingce(w, r, opts)
	})
	mux.HandleFunc("/api/v1/assets/download", func(w http.ResponseWriter, r *http.Request) {
		s.handleDownload(w, r, opts)
	})
	mux.HandleFunc("/api/v1/assets/media/", func(w http.ResponseWriter, r *http.Request) {
		s.handleServeMedia(w, r, opts)
	})
	mux.HandleFunc("/api/v1/assets/", func(w http.ResponseWriter, r *http.Request) {
		s.handleAssetItemPath(w, r, opts)
	})
}

// =============================================================================
// Auth Helpers
// =============================================================================

type statusTracker struct {
	http.ResponseWriter
	written bool
}

func (st *statusTracker) WriteHeader(code int) {
	st.written = true
	st.ResponseWriter.WriteHeader(code)
}

func (st *statusTracker) Write(p []byte) (int, error) {
	st.written = true
	return st.ResponseWriter.Write(p)
}

func enforceAssetAuth(w http.ResponseWriter, r *http.Request, opts RouteOptions) (Actor, bool) {
	if opts.RequireAuth == nil {
		writeAssetErr(w, newAssetError(http.StatusUnauthorized, ErrCodeUnauthorized, "用户认证未配置，请先登录", nil))
		return Actor{}, false
	}
	tw := &statusTracker{ResponseWriter: w}
	uid, uname, role, allowed := opts.RequireAuth(tw, r)
	if !allowed {
		if !tw.written {
			writeAssetErr(w, newAssetError(http.StatusUnauthorized, ErrCodeUnauthorized, "请先登录后再执行该操作", nil))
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

func resolveOptionalAssetActor(r *http.Request, opts RouteOptions) Actor {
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
// Handlers
// =============================================================================

func (s *Service) handleAssetsCollection(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	switch r.Method {
	case http.MethodGet:
		actor := resolveOptionalAssetActor(r, opts)
		q := r.URL.Query()
		if id := strings.TrimSpace(q.Get("id")); id != "" {
			item, err := s.GetAsset(actor, id)
			if err != nil {
				writeAnyAssetErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "asset": item})
			return
		}
		items := s.ListAssets(actor, ListFilter{
			Kind:       q.Get("kind"),
			Category:   q.Get("category"),
			Query:      q.Get("q"),
			Tag:        q.Get("tag"),
			Visibility: q.Get("visibility"),
			Scope:      q.Get("scope"),
			AuthorID:   q.Get("authorId"),
			Sort:       q.Get("sort"),
		})
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":         true,
			"total":      len(items),
			"items":      items,
			"localVault": s.GetLocalVaultInfo(actor),
		})
	case http.MethodPut:
		s.handleUpdateAsset(w, r, opts, strings.TrimSpace(r.URL.Query().Get("id")))
	case http.MethodDelete:
		s.handleDeleteAsset(w, r, opts, strings.TrimSpace(r.URL.Query().Get("id")))
	default:
		writeAssetErr(w, newAssetError(http.StatusMethodNotAllowed, ErrCodeMethodNotAllowed, "不支持的 HTTP 方法", nil))
	}
}

func (s *Service) handleAssetItemPath(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	id := strings.TrimSpace(strings.TrimPrefix(r.URL.Path, "/api/v1/assets/"))
	if id == "" || strings.Contains(id, "/") {
		writeAssetErr(w, newAssetError(http.StatusNotFound, ErrCodeNotFound, "接口路径不存在", nil))
		return
	}
	switch r.Method {
	case http.MethodGet:
		actor := resolveOptionalAssetActor(r, opts)
		item, err := s.GetAsset(actor, id)
		if err != nil {
			writeAnyAssetErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "asset": item})
	case http.MethodPut:
		s.handleUpdateAsset(w, r, opts, id)
	case http.MethodDelete:
		s.handleDeleteAsset(w, r, opts, id)
	default:
		writeAssetErr(w, newAssetError(http.StatusMethodNotAllowed, ErrCodeMethodNotAllowed, "不支持的 HTTP 方法", nil))
	}
}

func (s *Service) handleUploadAsset(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	if r.Method != http.MethodPost {
		writeAssetErr(w, newAssetError(http.StatusMethodNotAllowed, ErrCodeMethodNotAllowed, "仅支持 POST", nil))
		return
	}
	actor, ok := enforceAssetAuth(w, r, opts)
	if !ok {
		return
	}

	const maxMultipartTotal = 128 << 20 // 128 MiB across up to 8 files
	r.Body = http.MaxBytesReader(w, r.Body, maxMultipartTotal)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeAssetErr(w, newAssetError(http.StatusBadRequest, ErrCodeInvalidRequest, fmt.Sprintf("解析上传表单失败: %v", err), nil))
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()

	var uploads []UploadedMediaFile
	roleLabels := r.MultipartForm.Value["roleLabels"]
	hintDuration, _ := strconv.ParseFloat(strings.TrimSpace(r.FormValue("durationSec")), 64)

	fileHeaders := append([]*http.Request(nil), r)
	_ = fileHeaders
	allHeaders := append(r.MultipartForm.File["files"], r.MultipartForm.File["file"]...)
	for idx, fh := range allHeaders {
		if fh == nil {
			continue
		}
		f, err := fh.Open()
		if err != nil {
			writeAssetErr(w, newAssetError(http.StatusBadRequest, ErrCodeInvalidRequest, fmt.Sprintf("打开上传文件失败: %v", err), nil))
			return
		}
		data, err := io.ReadAll(io.LimitReader(f, MaxVoiceFileBytes+1))
		_ = f.Close()
		if err != nil {
			writeAssetErr(w, newAssetError(http.StatusBadRequest, ErrCodeInvalidRequest, fmt.Sprintf("读取上传文件失败: %v", err), nil))
			return
		}
		roleLabel := ""
		if idx < len(roleLabels) {
			roleLabel = strings.TrimSpace(roleLabels[idx])
		}
		uploads = append(uploads, UploadedMediaFile{
			Filename:    fh.Filename,
			MIMEType:    fh.Header.Get("Content-Type"),
			Data:        data,
			RoleLabel:   roleLabel,
			DurationSec: hintDuration,
		})
	}

	var tags []string
	if rawTags := strings.TrimSpace(r.FormValue("tags")); rawTags != "" {
		if strings.HasPrefix(rawTags, "[") {
			_ = json.Unmarshal([]byte(rawTags), &tags)
		} else {
			for _, part := range strings.FieldsFunc(rawTags, func(c rune) bool {
				return c == ',' || c == '，' || c == ';' || c == '\n'
			}) {
				if t := strings.TrimSpace(part); t != "" {
					tags = append(tags, t)
				}
			}
		}
	}

	var vmeta *VoiceMeta
	if strings.EqualFold(strings.TrimSpace(r.FormValue("kind")), KindVoice) ||
		strings.TrimSpace(r.FormValue("voiceGender")) != "" ||
		strings.TrimSpace(r.FormValue("voiceStyle")) != "" ||
		strings.TrimSpace(r.FormValue("voiceSampleText")) != "" {
		vmeta = &VoiceMeta{
			Gender:      strings.TrimSpace(r.FormValue("voiceGender")),
			Style:       strings.TrimSpace(r.FormValue("voiceStyle")),
			Emotion:     strings.TrimSpace(r.FormValue("voiceEmotion")),
			Language:    strings.TrimSpace(r.FormValue("voiceLanguage")),
			SampleText:  strings.TrimSpace(r.FormValue("voiceSampleText")),
			DurationSec: hintDuration,
		}
	}

	saveLocal := strings.EqualFold(strings.TrimSpace(r.FormValue("saveLocal")), "true") ||
		strings.TrimSpace(r.FormValue("saveLocal")) == "1"

	created, err := s.CreateAssetFromUploads(actor, CreateAssetInput{
		Kind:             r.FormValue("kind"),
		Name:             r.FormValue("name"),
		Category:         r.FormValue("category"),
		Description:      r.FormValue("description"),
		Prompt:           r.FormValue("prompt"),
		RecommendedModel: r.FormValue("recommendedModel"),
		CanvasNodeKind:   r.FormValue("canvasNodeKind"),
		AspectRatio:      r.FormValue("aspectRatio"),
		VoiceMeta:        vmeta,
		Tags:             tags,
		Visibility:       r.FormValue("visibility"),
		SaveLocal:        saveLocal,
	}, uploads)
	if err != nil {
		writeAnyAssetErr(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"ok":    true,
		"asset": created,
	})
}

func (s *Service) handleFromCanvas(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	if r.Method != http.MethodPost {
		writeAssetErr(w, newAssetError(http.StatusMethodNotAllowed, ErrCodeMethodNotAllowed, "仅支持 POST", nil))
		return
	}
	actor, ok := enforceAssetAuth(w, r, opts)
	if !ok {
		return
	}
	raw, err := readLimitedBody(r.Body, 40<<20)
	if err != nil {
		writeAnyAssetErr(w, err)
		return
	}
	var payload struct {
		CreateAssetInput
		MediaURL string `json:"mediaUrl"`
		Filename string `json:"filename"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		writeAssetErr(w, newAssetError(http.StatusBadRequest, ErrCodeInvalidRequest, "JSON 请求体无效", nil))
		return
	}
	created, err := s.CreateAssetFromCanvas(actor, payload.CreateAssetInput, payload.MediaURL, payload.Filename)
	if err != nil {
		writeAnyAssetErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"ok":    true,
		"asset": created,
	})
}

func (s *Service) handleUpdateAsset(w http.ResponseWriter, r *http.Request, opts RouteOptions, idFromRoute string) {
	actor, ok := enforceAssetAuth(w, r, opts)
	if !ok {
		return
	}
	raw, err := readLimitedBody(r.Body, 512<<10)
	if err != nil {
		writeAnyAssetErr(w, err)
		return
	}
	var payload struct {
		ID string `json:"id"`
		UpdateAssetInput
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		writeAssetErr(w, newAssetError(http.StatusBadRequest, ErrCodeInvalidRequest, "JSON 解析失败", nil))
		return
	}
	id := strings.TrimSpace(idFromRoute)
	if id == "" {
		id = strings.TrimSpace(payload.ID)
	}
	updated, err := s.UpdateAsset(actor, id, payload.UpdateAssetInput)
	if err != nil {
		writeAnyAssetErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "asset": updated})
}

func (s *Service) handleDeleteAsset(w http.ResponseWriter, r *http.Request, opts RouteOptions, idFromRoute string) {
	actor, ok := enforceAssetAuth(w, r, opts)
	if !ok {
		return
	}
	id := strings.TrimSpace(idFromRoute)
	if id == "" {
		id = strings.TrimSpace(r.URL.Query().Get("id"))
	}
	if err := s.DeleteAsset(actor, id); err != nil {
		writeAnyAssetErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "deletedId": id})
}

func (s *Service) handleCategories(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	if r.Method != http.MethodGet {
		writeAssetErr(w, newAssetError(http.StatusMethodNotAllowed, ErrCodeMethodNotAllowed, "仅支持 GET", nil))
		return
	}
	actor := resolveOptionalAssetActor(r, opts)
	cats := s.ListCategories(actor, r.URL.Query().Get("kind"))
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"categories": cats,
	})
}

func (s *Service) handleLike(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	if r.Method != http.MethodPost {
		writeAssetErr(w, newAssetError(http.StatusMethodNotAllowed, ErrCodeMethodNotAllowed, "仅支持 POST", nil))
		return
	}
	actor, ok := enforceAssetAuth(w, r, opts)
	if !ok {
		return
	}
	raw, err := readLimitedBody(r.Body, 64<<10)
	if err != nil {
		writeAnyAssetErr(w, err)
		return
	}
	var req struct {
		AssetID string `json:"assetId"`
		ID      string `json:"id"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		writeAssetErr(w, newAssetError(http.StatusBadRequest, ErrCodeInvalidRequest, "请求体无效", nil))
		return
	}
	id := strings.TrimSpace(req.AssetID)
	if id == "" {
		id = strings.TrimSpace(req.ID)
	}
	item, liked, err := s.ToggleLike(actor, id)
	if err != nil {
		writeAnyAssetErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":    true,
		"liked": liked,
		"asset": item,
	})
}

func (s *Service) handleVisibility(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	if r.Method != http.MethodPost {
		writeAssetErr(w, newAssetError(http.StatusMethodNotAllowed, ErrCodeMethodNotAllowed, "仅支持 POST", nil))
		return
	}
	actor, ok := enforceAssetAuth(w, r, opts)
	if !ok {
		return
	}
	raw, err := readLimitedBody(r.Body, 64<<10)
	if err != nil {
		writeAnyAssetErr(w, err)
		return
	}
	var req struct {
		AssetID    string `json:"assetId"`
		ID         string `json:"id"`
		Visibility string `json:"visibility"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		writeAssetErr(w, newAssetError(http.StatusBadRequest, ErrCodeInvalidRequest, "请求体无效", nil))
		return
	}
	id := strings.TrimSpace(req.AssetID)
	if id == "" {
		id = strings.TrimSpace(req.ID)
	}
	updated, err := s.SetVisibility(actor, id, req.Visibility)
	if err != nil {
		writeAnyAssetErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "asset": updated})
}

func (s *Service) handleSaveLocal(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	if r.Method != http.MethodPost {
		writeAssetErr(w, newAssetError(http.StatusMethodNotAllowed, ErrCodeMethodNotAllowed, "仅支持 POST", nil))
		return
	}
	actor, ok := enforceAssetAuth(w, r, opts)
	if !ok {
		return
	}
	raw, err := readLimitedBody(r.Body, 64<<10)
	if err != nil {
		writeAnyAssetErr(w, err)
		return
	}
	var req struct {
		AssetID string `json:"assetId"`
		ID      string `json:"id"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		writeAssetErr(w, newAssetError(http.StatusBadRequest, ErrCodeInvalidRequest, "请求体无效", nil))
		return
	}
	id := strings.TrimSpace(req.AssetID)
	if id == "" {
		id = strings.TrimSpace(req.ID)
	}
	res, err := s.SaveToLocalVault(actor, id)
	if err != nil {
		writeAnyAssetErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":    true,
		"saved": res,
	})
}

func (s *Service) handleLocalVault(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	switch r.Method {
	case http.MethodGet:
		actor := resolveOptionalAssetActor(r, opts)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"vault": s.GetLocalVaultInfo(actor),
		})
	case http.MethodPost:
		actor, ok := enforceAssetAuth(w, r, opts)
		if !ok {
			return
		}
		raw, err := readLimitedBody(r.Body, 64<<10)
		if err != nil {
			writeAnyAssetErr(w, err)
			return
		}
		var req struct {
			Dir string `json:"dir"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			writeAssetErr(w, newAssetError(http.StatusBadRequest, ErrCodeInvalidRequest, "请求体无效", nil))
			return
		}
		info, err := s.SetLocalVaultDir(actor, req.Dir)
		if err != nil {
			writeAnyAssetErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"vault": info,
		})
	default:
		writeAssetErr(w, newAssetError(http.StatusMethodNotAllowed, ErrCodeMethodNotAllowed, "不支持的 HTTP 方法", nil))
	}
}

func (s *Service) handleImportCanvas(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	if r.Method != http.MethodPost {
		writeAssetErr(w, newAssetError(http.StatusMethodNotAllowed, ErrCodeMethodNotAllowed, "仅支持 POST", nil))
		return
	}
	actor, ok := enforceAssetAuth(w, r, opts)
	if !ok {
		return
	}
	raw, err := readLimitedBody(r.Body, 128<<10)
	if err != nil {
		writeAnyAssetErr(w, err)
		return
	}
	var req CanvasImportRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		writeAssetErr(w, newAssetError(http.StatusBadRequest, ErrCodeInvalidRequest, "导入参数无效", nil))
		return
	}
	res, err := s.ImportAssetToCanvas(actor, req, opts.OnImportToRoom)
	if err != nil {
		writeAnyAssetErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"import": res,
	})
}

func (s *Service) handleSyncYingce(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	if r.Method != http.MethodPost {
		writeAssetErr(w, newAssetError(http.StatusMethodNotAllowed, ErrCodeMethodNotAllowed, "仅支持 POST", nil))
		return
	}
	actor, ok := enforceAssetAuth(w, r, opts)
	if !ok {
		return
	}
	raw, err := readLimitedBody(r.Body, 64<<10)
	if err != nil {
		writeAnyAssetErr(w, err)
		return
	}
	var req struct {
		AssetID string `json:"assetId"`
		ID      string `json:"id"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		writeAssetErr(w, newAssetError(http.StatusBadRequest, ErrCodeInvalidRequest, "请求体无效", nil))
		return
	}
	id := strings.TrimSpace(req.AssetID)
	if id == "" {
		id = strings.TrimSpace(req.ID)
	}
	res, err := s.SyncAssetToYingceDisk(actor, id)
	if err != nil {
		writeAnyAssetErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":   true,
		"sync": res,
	})
}

func (s *Service) handleDownload(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	if r.Method != http.MethodGet {
		writeAssetErr(w, newAssetError(http.StatusMethodNotAllowed, ErrCodeMethodNotAllowed, "仅支持 GET", nil))
		return
	}
	actor := resolveOptionalAssetActor(r, opts)
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	fileID := strings.TrimSpace(r.URL.Query().Get("fileId"))
	filename, contentType, data, err := s.BuildDownloadPayload(actor, id, fileID)
	if err != nil {
		writeAnyAssetErr(w, err)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`,
		sanitizeFilename(filename, "asset"), url.PathEscape(filename)))
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Service) handleServeMedia(w http.ResponseWriter, r *http.Request, opts RouteOptions) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeAssetErr(w, newAssetError(http.StatusMethodNotAllowed, ErrCodeMethodNotAllowed, "仅支持 GET/HEAD", nil))
		return
	}
	actor := resolveOptionalAssetActor(r, opts)
	rel := strings.TrimPrefix(r.URL.Path, "/api/v1/assets/media/")
	parts := strings.Split(strings.Trim(rel, "/"), "/")
	if len(parts) < 1 || parts[0] == "" {
		writeAssetErr(w, newAssetError(http.StatusNotFound, ErrCodeNotFound, "媒体路径无效", nil))
		return
	}
	assetID := parts[0]
	fileID := ""
	if len(parts) >= 2 {
		fileID = parts[1]
	}

	fullPath, af, _, err := s.ResolveMediaFile(actor, assetID, fileID)
	if err != nil {
		writeAnyAssetErr(w, err)
		return
	}
	f, err := os.Open(fullPath)
	if err != nil {
		writeAssetErr(w, newAssetError(http.StatusNotFound, ErrCodeNotFound, "无法打开媒体文件", nil))
		return
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil {
		writeAssetErr(w, newAssetError(http.StatusInternalServerError, ErrCodeInternal, "读取媒体信息失败", nil))
		return
	}
	if af.MIMEType != "" {
		w.Header().Set("Content-Type", af.MIMEType)
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	// http.ServeContent natively supports HTTP 206 Partial Content Range requests for smooth audio seeking!
	http.ServeContent(w, r, af.Filename, fi.ModTime(), f)
}

// =============================================================================
// JSON & Error Helpers
// =============================================================================

func readLimitedBody(r io.Reader, limit int64) ([]byte, error) {
	if r == nil {
		return nil, nil
	}
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, newAssetError(http.StatusBadRequest, ErrCodeInvalidRequest, "读取请求体失败", nil)
	}
	if int64(len(data)) > limit {
		return nil, newAssetError(http.StatusRequestEntityTooLarge, ErrCodePayloadTooLarge, "请求体超出大小限制", nil)
	}
	return data, nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeAssetErr(w http.ResponseWriter, err *AssetError) {
	if err == nil {
		return
	}
	status := err.Status
	if status == 0 {
		status = http.StatusInternalServerError
	}
	writeJSON(w, status, map[string]any{
		"ok":      false,
		"code":    err.Code,
		"error":   err.Message,
		"details": err.Details,
	})
}

func writeAnyAssetErr(w http.ResponseWriter, err error) {
	var ae *AssetError
	if errors.As(err, &ae) {
		writeAssetErr(w, ae)
		return
	}
	writeAssetErr(w, newAssetError(http.StatusInternalServerError, ErrCodeInternal, err.Error(), nil))
}
