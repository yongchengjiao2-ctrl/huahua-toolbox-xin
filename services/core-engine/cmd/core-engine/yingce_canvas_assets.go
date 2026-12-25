package main

// 花花画布 ↔ 工具箱素材库（HC-08）。
//
// 画布页面由 core-engine 托管在 /yingce-canvas/ 下，宿主交给画布的工具箱令牌以 HttpOnly Cookie
// huahua_canvas_token（Path=/yingce-canvas）保存，画布前端读不到、也不会带去 /api/v1/assets。
// 所以素材库给画布单开一组同源接口，挂在 /yingce-canvas/hh-assets/ 下（Cookie 自然带上），
// 由这里认出工具箱账号后直接调用 assethub 服务，权限规则与工具箱素材库完全一致：
//
//	GET  /yingce-canvas/hh-assets/list?kind=image|video|audio&scope=all|shared|mine&q=&page=&pageSize=
//	GET  /yingce-canvas/hh-assets/media/<assetId>/<fileId>
//	POST /yingce-canvas/hh-assets/save   multipart：file + name/kind/prompt/model/canvasId/canvasName/nodeId/visibility/tags
//
// 账号认定顺序：已认证的请求主体 → huahua_canvas_token → 请求自带的工具箱令牌；
// 本机模式都认不出时与工具箱素材库一样退回本机账号 local-admin；云端模式返回 401。

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"huahua-toolbox/core-engine/internal/assethub"
	"huahua-toolbox/core-engine/internal/auth"
)

const yingceCanvasAssetsPrefix = "/yingce-canvas/hh-assets/"

type yingceCanvasAssetItem struct {
	ID          string                `json:"id"`
	Name        string                `json:"name"`
	Kind        string                `json:"kind"` // image | video | audio（画布的叫法）
	Category    string                `json:"category,omitempty"`
	Description string                `json:"description,omitempty"`
	Prompt      string                `json:"prompt,omitempty"`
	Tags        []string              `json:"tags,omitempty"`
	Visibility  string                `json:"visibility"`
	Shared      bool                  `json:"shared"`
	Mine        bool                  `json:"mine"`
	AuthorName  string                `json:"authorName,omitempty"`
	Width       int                   `json:"width,omitempty"`
	Height      int                   `json:"height,omitempty"`
	DurationSec float64               `json:"durationSec,omitempty"`
	SizeBytes   int64                 `json:"sizeBytes,omitempty"`
	MIMEType    string                `json:"mimeType,omitempty"`
	FileName    string                `json:"fileName,omitempty"`
	MediaURL    string                `json:"mediaUrl"`
	Source      *assethub.AssetSource `json:"source,omitempty"`
	VoiceMeta   *assethub.VoiceMeta   `json:"voiceMeta,omitempty"`
	UpdatedAt   string                `json:"updatedAt,omitempty"`
}

func registerYingceCanvasAssetRoutes(mux *http.ServeMux, mode string, authSvc *auth.Service, svc *assethub.Service) {
	if mux == nil || svc == nil {
		return
	}
	mux.HandleFunc(yingceCanvasAssetsPrefix, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		actor, ok := yingceCanvasAssetActor(w, r, mode, authSvc)
		if !ok {
			return
		}
		sub := strings.TrimPrefix(r.URL.Path, yingceCanvasAssetsPrefix)
		switch {
		case sub == "list":
			if r.Method != http.MethodGet {
				writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "仅支持 GET"})
				return
			}
			serveYingceCanvasAssetList(w, r, svc, actor)
		case strings.HasPrefix(sub, "media/"):
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "仅支持 GET/HEAD"})
				return
			}
			serveYingceCanvasAssetMedia(w, r, svc, actor, strings.TrimPrefix(sub, "media/"))
		case sub == "save":
			if r.Method != http.MethodPost {
				writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "仅支持 POST"})
				return
			}
			if !yingceCanvasSameOrigin(r) {
				writeJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": "只接受花花画布页面发起的保存"})
				return
			}
			serveYingceCanvasAssetSave(w, r, svc, actor)
		default:
			writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "接口路径不存在"})
		}
	})
}

// yingceCanvasAssetActor 认出画布里的工具箱账号。
func yingceCanvasAssetActor(w http.ResponseWriter, r *http.Request, mode string, authSvc *auth.Service) (assethub.Actor, bool) {
	toActor := func(u *auth.UserAccount) assethub.Actor {
		name := strings.TrimSpace(u.DisplayName)
		if name == "" {
			name = u.Username
		}
		return assethub.Actor{UserID: u.ID, Username: name, Role: string(u.Role), LoggedIn: true}
	}
	if p := currentPrincipal(r); p != nil {
		return toActor(p), true
	}
	if authSvc != nil {
		if c, err := r.Cookie("huahua_canvas_token"); err == nil && strings.TrimSpace(c.Value) != "" {
			clone := r.Clone(r.Context())
			clone.Header.Set("Authorization", "Bearer "+strings.TrimSpace(c.Value))
			if u, aErr := authSvc.AuthenticateRequest(clone); aErr == nil && u != nil {
				return toActor(u), true
			}
		}
		if auth.ExtractTokenFromRequest(r) != "" {
			if u, aErr := authSvc.AuthenticateRequest(r); aErr == nil && u != nil {
				return toActor(u), true
			} else if errors.Is(aErr, auth.ErrSessionReplaced) {
				writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": aErr.Error(), "errorCode": "SESSION_REPLACED"})
				return assethub.Actor{}, false
			}
		}
	}
	if mode == "local" {
		// 与工具箱素材库（requireUserIdentity）一致：本机模式没有可验证的令牌时就是本机账号。
		return assethub.Actor{UserID: "local-admin", Username: "local-admin", Role: string(auth.RoleAdmin), LoggedIn: true}, true
	}
	writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "请从花花工具箱登录后再使用花花素材库", "errorCode": "UNAUTHORIZED"})
	return assethub.Actor{}, false
}

// yingceCanvasSameOrigin：带 Cookie 的写操作只接受同源页面（Origin/Referer 缺省时按 SameSite=Lax Cookie 兜底）。
func yingceCanvasSameOrigin(r *http.Request) bool {
	check := func(raw string) bool {
		u, err := url.Parse(raw)
		return err == nil && strings.EqualFold(u.Host, r.Host)
	}
	if o := strings.TrimSpace(r.Header.Get("Origin")); o != "" && o != "null" {
		return check(o)
	}
	if ref := strings.TrimSpace(r.Header.Get("Referer")); ref != "" {
		return check(ref)
	}
	return true
}

func yingceCanvasKindToHub(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "image":
		return assethub.KindImage
	case "video":
		return assethub.KindVideo
	case "audio", "voice", "sound":
		return assethub.KindVoice
	}
	return ""
}

func yingceCanvasKindFromHub(kind string) string {
	switch kind {
	case assethub.KindVoice:
		return "audio"
	case assethub.KindVideo:
		return "video"
	}
	return "image"
}

func yingceCanvasMediaURL(assetID, fileID string) string {
	return yingceCanvasAssetsPrefix + "media/" + url.PathEscape(assetID) + "/" + url.PathEscape(fileID)
}

func toYingceCanvasAssetItem(a assethub.MediaAsset, actor assethub.Actor) yingceCanvasAssetItem {
	item := yingceCanvasAssetItem{
		ID:          a.ID,
		Name:        a.Name,
		Kind:        yingceCanvasKindFromHub(a.Kind),
		Category:    a.Category,
		Description: a.Description,
		Prompt:      a.Prompt,
		Tags:        a.Tags,
		Visibility:  a.Visibility,
		Shared:      a.Visibility != assethub.VisibilityLocal,
		Mine:        actor.UserID != "" && strings.EqualFold(a.AuthorID, actor.UserID),
		AuthorName:  a.AuthorName,
		Width:       a.Width,
		Height:      a.Height,
		DurationSec: a.DurationSec,
		SizeBytes:   a.SizeBytes,
		Source:      a.Source,
		VoiceMeta:   a.VoiceMeta,
		UpdatedAt:   a.UpdatedAt.UTC().Format("2006-01-02T15:04:05Z"),
	}
	cover := a.CoverFileID
	for _, f := range a.Files {
		if cover == "" || f.ID == cover {
			item.MIMEType = f.MIMEType
			item.FileName = f.Filename
			item.MediaURL = yingceCanvasMediaURL(a.ID, f.ID)
			break
		}
	}
	return item
}

func serveYingceCanvasAssetList(w http.ResponseWriter, r *http.Request, svc *assethub.Service, actor assethub.Actor) {
	q := r.URL.Query()
	filter := assethub.ListFilter{Query: q.Get("q"), Category: q.Get("category"), Sort: q.Get("sort")}
	if k := strings.TrimSpace(q.Get("kind")); k != "" && k != "all" {
		filter.Kind = yingceCanvasKindToHub(k)
		if filter.Kind == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "kind 只能是 image、video 或 audio"})
			return
		}
	}
	scope := strings.ToLower(strings.TrimSpace(q.Get("scope")))
	switch scope {
	case "", "all":
		scope = "all"
	case "shared":
		filter.Scope = "shared"
	case "mine":
		filter.AuthorID = actor.UserID
	default:
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "scope 只能是 all、shared 或 mine"})
		return
	}
	page, _ := strconv.Atoi(q.Get("page"))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(q.Get("pageSize"))
	if pageSize < 1 {
		pageSize = 40
	}
	if pageSize > 100 {
		pageSize = 100
	}
	all := svc.ListAssets(actor, filter)
	if filter.Kind == "" {
		// 画布只认图片、视频、声音三类；以后素材库增加别的类型也不会混进来。
		kept := all[:0]
		for _, a := range all {
			if a.Kind == assethub.KindImage || a.Kind == assethub.KindVideo || a.Kind == assethub.KindVoice {
				kept = append(kept, a)
			}
		}
		all = kept
	}
	total := len(all)
	start := (page - 1) * pageSize
	if start > total {
		start = total
	}
	end := start + pageSize
	if end > total {
		end = total
	}
	items := make([]yingceCanvasAssetItem, 0, end-start)
	for _, a := range all[start:end] {
		items = append(items, toYingceCanvasAssetItem(a, actor))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"page":     page,
		"pageSize": pageSize,
		"total":    total,
		"scope":    scope,
		"items":    items,
	})
}

func serveYingceCanvasAssetMedia(w http.ResponseWriter, r *http.Request, svc *assethub.Service, actor assethub.Actor, rel string) {
	parts := strings.Split(strings.Trim(rel, "/"), "/")
	if len(parts) == 0 || parts[0] == "" || len(parts) > 2 {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "媒体路径无效"})
		return
	}
	assetID, _ := url.PathUnescape(parts[0])
	fileID := ""
	if len(parts) == 2 {
		fileID, _ = url.PathUnescape(parts[1])
	}
	fullPath, af, _, err := svc.ResolveMediaFile(actor, assetID, fileID)
	if err != nil {
		writeYingceCanvasAssetErr(w, err)
		return
	}
	f, err := os.Open(fullPath)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "无法打开媒体文件"})
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "读取媒体信息失败"})
		return
	}
	if af.MIMEType != "" {
		w.Header().Set("Content-Type", af.MIMEType)
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, af.Filename, fi.ModTime(), f)
}

func serveYingceCanvasAssetSave(w http.ResponseWriter, r *http.Request, svc *assethub.Service, actor assethub.Actor) {
	r.Body = http.MaxBytesReader(w, r.Body, assethub.MaxVideoFileBytes+(1<<20))
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": fmt.Sprintf("解析上传表单失败：%v", err)})
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()
	file, header, err := r.FormFile("file")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "缺少要保存的文件 file"})
		return
	}
	data, err := io.ReadAll(io.LimitReader(file, assethub.MaxVideoFileBytes+1))
	_ = file.Close()
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "读取上传文件失败"})
		return
	}
	kind := ""
	if k := strings.TrimSpace(r.FormValue("kind")); k != "" {
		if kind = yingceCanvasKindToHub(k); kind == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "kind 只能是 image、video 或 audio"})
			return
		}
	}
	duration, _ := strconv.ParseFloat(strings.TrimSpace(r.FormValue("durationSec")), 64)
	var tags []string
	for _, t := range strings.Split(r.FormValue("tags"), ",") {
		if t = strings.TrimSpace(t); t != "" {
			tags = append(tags, t)
		}
	}
	tags = append(tags, "花花画布")
	visibility := strings.TrimSpace(r.FormValue("visibility"))
	if visibility == "" {
		visibility = assethub.VisibilityLocal // 默认只给自己；要共享在工具箱素材库里改
	}
	model := strings.TrimSpace(r.FormValue("model"))
	canvasName := strings.TrimSpace(r.FormValue("canvasName"))
	desc := "来自花花画布"
	if canvasName != "" {
		desc += "「" + canvasName + "」"
	}
	if model != "" {
		desc += "，模型 " + model
	}
	created, err := svc.CreateAssetFromUploads(actor, assethub.CreateAssetInput{
		Kind:             kind,
		Name:             r.FormValue("name"),
		Category:         r.FormValue("category"),
		Description:      desc,
		Prompt:           r.FormValue("prompt"),
		RecommendedModel: model,
		Tags:             tags,
		Visibility:       visibility,
		Source: &assethub.AssetSource{
			App:        "huahua-canvas",
			CanvasID:   r.FormValue("canvasId"),
			CanvasName: canvasName,
			NodeID:     r.FormValue("nodeId"),
			Model:      model,
		},
	}, []assethub.UploadedMediaFile{{
		Filename:    header.Filename,
		MIMEType:    header.Header.Get("Content-Type"),
		Data:        data,
		DurationSec: duration,
	}})
	if err != nil {
		writeYingceCanvasAssetErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "asset": toYingceCanvasAssetItem(*created, actor)})
}

func writeYingceCanvasAssetErr(w http.ResponseWriter, err error) {
	var ae *assethub.AssetError
	if errors.As(err, &ae) && ae != nil {
		status := ae.Status
		if status == 0 {
			status = http.StatusBadRequest
		}
		writeJSON(w, status, map[string]any{"ok": false, "error": ae.Message, "code": ae.Code})
		return
	}
	writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
}
