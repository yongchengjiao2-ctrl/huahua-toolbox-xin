package cut

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/timeline"
)

// Server 是花花剪辑引擎的 HTTP 入口：界面 REST、SSE 事件、MCP、素材文件、静态界面。
type Server struct {
	E     *Engine
	MCP   *MCPServer
	Token string
	UIDir string
	URL   string
	Lanes []string // 只读素材的端口，见 LaneHandler
	uiKey string   // 每次启动新生成，只写进界面页面，见 sound_api.go
}

func NewServer(e *Engine, token, uiDir string) *Server {
	return &Server{E: e, MCP: NewMCPServer(e), Token: token, UIDir: uiDir, uiKey: newUIKey()}
}

func (s *Server) authed(r *http.Request) bool {
	if s.Token == "" {
		return true
	}
	tok := ""
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		tok = strings.TrimPrefix(h, "Bearer ")
	} else if h := r.Header.Get("X-Cut-Token"); h != "" {
		tok = h
	} else {
		tok = r.URL.Query().Get("token")
	}
	return subtle.ConstantTimeCompare([]byte(tok), []byte(s.Token)) == 1
}

// 只接受本机来源，防止网页跨站调用本机引擎。
func sameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	u, err := url.Parse(o)
	if err != nil || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	return (u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost")) || o == "https://cut.huahua.local"
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	api := func(pattern string, h http.HandlerFunc) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if !sameOrigin(r) {
				http.Error(w, "forbidden origin", http.StatusForbidden)
				return
			}
			if !s.authed(r) {
				writeJSON(w, 401, map[string]string{"error": "未授权"})
				return
			}
			if s.E.cloudLocked() && s.localReleaseRoute(pattern, w) {
				return
			}
			h(w, r)
		})
	}
	mux.HandleFunc("GET /api/cut/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"ok": true, "app": "huahua-cut", "version": s.E.Version})
	})
	api("GET /api/cut/info", s.info)
	s.speechAPI(api)
	// 漫剧预设与本地 Skill，共用 MCP 的读取路径
	api("GET /api/cut/skills", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"skills": s.E.Skills.Methods()})
	})
	api("POST /api/cut/skills", func(w http.ResponseWriter, r *http.Request) {
		var a struct {
			Path    string `json:"path"`
			Content string `json:"content"`
		}
		if !readJSON(w, r, &a) {
			return
		}
		var info *SkillInfo
		var err error
		if strings.TrimSpace(a.Path) != "" {
			info, err = s.E.Skills.ImportDir(a.Path)
		} else {
			info, err = s.E.Skills.Create(a.Content)
		}
		if err != nil {
			fail(w, 400, err)
			return
		}
		writeJSON(w, 200, info)
	})
	api("GET /api/cut/skills/{name}", func(w http.ResponseWriter, r *http.Request) {
		info, content, err := s.E.Skills.Get(r.PathValue("name"), "")
		if err != nil {
			fail(w, 404, errors.New("没有这个 Skill"))
			return
		}
		writeJSON(w, 200, map[string]any{"skill": info, "content": content})
	})
	api("PUT /api/cut/skills/{name}", func(w http.ResponseWriter, r *http.Request) {
		var a struct {
			Content string `json:"content"`
		}
		if !readJSON(w, r, &a) {
			return
		}
		info, err := s.E.Skills.Update(r.PathValue("name"), a.Content)
		if err != nil {
			fail(w, 400, err)
			return
		}
		writeJSON(w, 200, info)
	})
	api("DELETE /api/cut/skills/{name}", func(w http.ResponseWriter, r *http.Request) {
		if err := s.E.Skills.Delete(r.PathValue("name")); err != nil {
			fail(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	})
	api("GET /api/cut/events", func(w http.ResponseWriter, r *http.Request) {
		// 仅在剪辑客户端连接期间刷新已登录的云端目录。
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		go s.E.AI.watchCatalog(ctx, 10*time.Second)
		s.E.Hub.ServeSSE(w, r, s.E.askAgain)
	})
	api("GET /api/cut/settings", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, s.E.GetSettings()) })
	api("PUT /api/cut/settings", func(w http.ResponseWriter, r *http.Request) {
		var st Settings
		if !readJSON(w, r, &st) {
			return
		}
		writeJSON(w, 200, s.E.UpdateSettings(st))
	})

	api("PUT /api/cut/workspace", func(w http.ResponseWriter, r *http.Request) {
		var b json.RawMessage
		if !readJSON(w, r, &b) {
			return
		}
		reply(w, map[string]bool{"ok": true}, s.E.SaveWorkspace(b))
	})

	api("GET /api/cut/presets", func(w http.ResponseWriter, r *http.Request) {
		l, err := s.E.Presets()
		reply(w, map[string]any{"presets": l}, err)
	})
	api("PUT /api/cut/presets", func(w http.ResponseWriter, r *http.Request) {
		var a struct {
			Presets []Preset `json:"presets"`
		}
		if !readJSON(w, r, &a) {
			return
		}
		l, err := s.E.SavePresets(a.Presets)
		reply(w, map[string]any{"presets": l}, err)
	})

	api("GET /api/cut/projects", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"projects": s.E.ListProjects(), "activeProjectId": s.E.Active()})
	})
	api("POST /api/cut/projects", func(w http.ResponseWriter, r *http.Request) {
		var a ProjectOptions
		if !readJSON(w, r, &a) {
			return
		}
		p, err := s.E.CreateProjectWith(a)
		reply(w, p, err)
	})
	// 剧本：上传 txt / md / srt / docx，取出纯文本
	api("POST /api/cut/script/extract", func(w http.ResponseWriter, r *http.Request) {
		var a struct {
			Name string `json:"name"`
			Data []byte `json:"data"` // base64
		}
		if !readJSON(w, r, &a) {
			return
		}
		text, err := ExtractScript(a.Name, a.Data)
		reply(w, map[string]string{"text": text}, err)
	})
	// AI 帮写剧本 / 文案（按次扣积分）
	api("POST /api/cut/ai/write", func(w http.ResponseWriter, r *http.Request) {
		var a struct{ Prompt, Template string }
		if !readJSON(w, r, &a) {
			return
		}
		text, cost, err := s.E.AI.WriteScript(r.Context(), a.Prompt, a.Template)
		reply(w, map[string]any{"text": text, "cost": cost}, err)
	})
	api("GET /api/cut/storage", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, s.E.StorageInfo())
	})
	api("POST /api/cut/storage/clear-previews", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]int64{"freed": s.E.ClearPlayFiles()})
	})
	api("POST /api/cut/storage/clear-cache", func(w http.ResponseWriter, r *http.Request) {
		n, err := s.E.ClearCache()
		reply(w, map[string]int64{"freed": n}, err)
	})
	api("POST /api/cut/projects/{id}/copy", func(w http.ResponseWriter, r *http.Request) {
		p, err := s.E.CopyProject(r.PathValue("id"))
		reply(w, p, err)
	})
	api("GET /api/cut/projects/{id}", func(w http.ResponseWriter, r *http.Request) {
		p, err := s.E.GetProject(r.PathValue("id"))
		if err != nil {
			fail(w, 404, err)
			return
		}
		writeJSON(w, 200, map[string]any{"project": p, "history": s.E.HistoryInfo(p.ID)})
	})
	api("DELETE /api/cut/projects/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		err := s.E.DeleteProject(id)
		reply(w, s.E.Sound.Left(id, false).reply(), err) // 外接工具删草稿也会看到「仍会扣多少」
	})
	api("GET /api/cut/projects/{id}/sound-left", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, s.E.Sound.Left(r.PathValue("id"), true))
	})
	api("POST /api/cut/projects/{id}/open", func(w http.ResponseWriter, r *http.Request) {
		s.E.uiOpened()
		id := r.PathValue("id")
		err := s.E.SetActive(id)
		if err == nil {
			go func() { _, _ = s.E.PlayMedia(id, 0, nil, nil) }() // 界面还在画的时候就开始准备预览，早两秒
		}
		reply(w, map[string]bool{"ok": true}, err)
	})
	api("POST /api/cut/projects/{id}/local-edit", s.localEdit)
	api("POST /api/cut/projects/{id}/ops", func(w http.ResponseWriter, r *http.Request) {
		var a struct {
			Label       string `json:"label"`
			Ops         []Op   `json:"ops"`
			ExpectedRev *int64 `json:"expectedRev"`
		}
		if !readJSON(w, r, &a) {
			return
		}
		for i := range a.Ops {
			a.Ops[i].hand = true // 界面上的都是用户自己改的
		}
		p, res, err := s.E.DoExpected(r.PathValue("id"), Actor{Kind: "ui"}, a.Label, a.Ops, a.ExpectedRev)
		var conflict *RevisionConflict
		if errors.As(err, &conflict) {
			writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "rev": conflict.Rev, "currentRev": conflict.Rev})
			return
		}
		if err != nil {
			fail(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"project": p, "results": res, "history": s.E.HistoryInfo(p.ID)})
	})
	api("POST /api/cut/projects/{id}/undo", func(w http.ResponseWriter, r *http.Request) {
		var expected []int64
		if raw := r.URL.Query().Get("rev"); raw != "" {
			n, err := strconv.ParseInt(raw, 10, 64)
			if err != nil {
				fail(w, 400, err)
				return
			}
			expected = append(expected, n)
		}
		p, _, err := s.E.stepHistory(r.PathValue("id"), Actor{Kind: "ui"}, true, expected...)
		if _, ok := err.(*RevisionConflict); ok {
			fail(w, 409, err)
			return
		}
		s.replyProject(w, p, err)
	})
	api("POST /api/cut/projects/{id}/redo", func(w http.ResponseWriter, r *http.Request) {
		p, _, err := s.E.Redo(r.PathValue("id"), Actor{Kind: "ui"})
		s.replyProject(w, p, err)
	})
	api("POST /api/cut/uploads", s.upload)
	api("POST /api/cut/uploads/discard", func(w http.ResponseWriter, r *http.Request) {
		var a struct {
			Paths []string `json:"paths"`
		}
		if !readJSON(w, r, &a) {
			return
		}
		reply(w, map[string]bool{"ok": true}, s.E.DiscardUploads(a.Paths))
	})
	api("POST /api/cut/storage/clean-uploads", func(w http.ResponseWriter, r *http.Request) {
		n, err := s.E.CleanUploads()
		reply(w, map[string]int64{"freed": n}, err)
	})
	api("POST /api/cut/projects/{id}/recover-media", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Rev int64 `json:"rev"`
		}
		if !readJSON(w, r, &body) {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
		defer cancel()
		report, err := s.E.RecoverMedia(ctx, r.PathValue("id"), body.Rev)
		reply(w, report, err)
	})
	api("POST /api/cut/projects/{id}/media", func(w http.ResponseWriter, r *http.Request) {
		var a struct {
			Paths  []string     `json:"paths"`
			Folder string       `json:"folder"`
			Items  []ImportItem `json:"items"` // 重试失败的素材，各自放回原来的文件夹
			Batch  string       `json:"batch"`
		}
		if !readJSON(w, r, &a) {
			return
		}
		res, err := s.E.Import(r.Context(), r.PathValue("id"), Actor{Kind: "ui"}, ImportRequest{Paths: a.Paths, Folder: a.Folder, Items: a.Items, Batch: a.Batch})
		var busy *planBusyError
		if errors.As(err, &busy) { // 界面会等计划结束再导，读入的文件先留着
			writeJSON(w, 409, map[string]any{"error": err.Error(), "busy": true})
			return
		}
		s.E.uploadsImported(a.Paths) // 没有进草稿的读入文件不留下
		failed := append([]ImportFailure{}, res.Failed...)
		if err != nil {
			writeJSON(w, 400, map[string]any{"error": err.Error(), "failed": failed})
			return
		}
		writeJSON(w, 200, map[string]any{"project": res.Project, "imported": append([]*Media{}, res.Imported...), "failed": failed, "existing": res.Existing, "updated": append([]string{}, res.Updated...), "known": res.known()}) // 空的也给 []，界面不用判断 null
	})
	api("GET /api/cut/projects/{id}/media/{mid}/file", func(w http.ResponseWriter, r *http.Request) {
		m, err := s.E.mediaFor(r.PathValue("id"), r.PathValue("mid"))
		if err != nil {
			fail(w, 404, err)
			return
		}
		w.Header().Set("Cache-Control", "private, max-age=3600")
		http.ServeFile(w, r, m.Path)
	})
	api("GET /api/cut/projects/{id}/media-times", func(w http.ResponseWriter, r *http.Request) {
		times, pending, err := s.E.MediaTimes(r.PathValue("id"))
		reply(w, map[string]any{"times": times, "pending": pending}, err)
	})
	api("GET /api/cut/projects/{id}/media/{mid}/info", func(w http.ResponseWriter, r *http.Request) {
		d, err := s.E.MediaDetail(r.Context(), r.PathValue("id"), r.PathValue("mid"))
		if err != nil {
			fail(w, 404, errors.New("素材不存在"))
			return
		}
		writeJSON(w, 200, d)
	})
	// 倒放片段的预览文件，没有的开始在后台准备
	api("GET /api/cut/projects/{id}/reversed", s.reverseProxies)
	api("GET /api/cut/projects/{id}/reversed/{name}", s.reverseFile)
	// 播放器该读原片还是预览文件
	api("GET /api/cut/projects/{id}/play", s.playMedia)
	api("GET /api/cut/projects/{id}/play/{name}", s.playFile)
	api("POST /api/cut/playing", func(w http.ResponseWriter, r *http.Request) {
		var a struct {
			On    bool `json:"on"`
			Agent bool `json:"agent"`
		}
		if readJSON(w, r, &a) {
			s.E.SetPlaying(a.On, a.Agent)
			writeJSON(w, 200, map[string]bool{"ok": true})
		}
	})
	// 视频自带的声音和声音轨上的同一段原声同时响
	api("GET /api/cut/projects/{id}/echoes", func(w http.ResponseWriter, r *http.Request) {
		p, err := s.E.GetProject(r.PathValue("id"))
		if err != nil {
			fail(w, 404, err)
			return
		}
		writeJSON(w, 200, echoReport(p))
	})
	// 预览压低音乐用的人声区间，与导出同一个结果。wait=1 时没有波形就先生成
	api("GET /api/cut/projects/{id}/voice-spans", func(w http.ResponseWriter, r *http.Request) {
		p, err := s.E.GetProject(r.PathValue("id"))
		if err != nil {
			fail(w, 404, err)
			return
		}
		if id := r.URL.Query().Get("inside"); id != "" { // 复合片段里面的
			path := compoundPath(p.Tracks, id)
			if path == nil {
				fail(w, 404, errors.New("复合片段不存在"))
				return
			}
			p = p.inside(path[len(path)-1].clip)
		}
		wait := r.URL.Query().Get("wait") == "1"
		spans, rough, err := s.E.duckSpans(r.Context(), p, wait)
		if err != nil {
			fail(w, 500, err)
			return
		}
		pairs := func(spans []timeSpan) [][2]int64 {
			out := make([][2]int64, len(spans))
			for i, v := range spans {
				out[i] = [2]int64{v.a, v.b}
			}
			return out
		}
		under := map[string][][2]int64{} // 指定了轨道的音乐，键是轨道编号用逗号连起来
		for k, v := range spans.under {
			under[k] = pairs(v)
		}
		writeJSON(w, 200, map[string]any{"rev": p.Rev, "spans": pairs(spans.auto), "under": under, "pending": !wait && len(rough) > 0})
	})
	// ---- 素材分析 / 分镜表（AI 粗剪） ----
	api("GET /api/cut/projects/{id}/analysis", func(w http.ResponseWriter, r *http.Request) {
		st, err := s.E.Analysis(r.PathValue("id"))
		reply(w, st, err)
	})
	api("POST /api/cut/projects/{id}/analysis/estimate", func(w http.ResponseWriter, r *http.Request) {
		var a struct {
			MediaIDs []string `json:"mediaIds"`
		}
		if !readJSON(w, r, &a) {
			return
		}
		est, err := s.E.EstimateAnalysis(r.PathValue("id"), a.MediaIDs)
		reply(w, est, err)
	})
	api("POST /api/cut/projects/{id}/analysis", func(w http.ResponseWriter, r *http.Request) {
		var a struct {
			MediaIDs []string `json:"mediaIds"`
			Cloud    bool     `json:"cloud"`
		}
		if !readJSON(w, r, &a) {
			return
		}
		st, err := s.E.StartAnalysis(r.PathValue("id"), a.MediaIDs, a.Cloud)
		reply(w, st, err)
	})
	api("POST /api/cut/projects/{id}/analysis/pause", func(w http.ResponseWriter, r *http.Request) {
		st, err := s.E.PauseAnalysis(r.PathValue("id"))
		reply(w, st, err)
	})
	api("POST /api/cut/projects/{id}/analysis/resume", func(w http.ResponseWriter, r *http.Request) {
		st, err := s.E.ResumeAnalysis(r.PathValue("id"))
		reply(w, st, err)
	})
	api("GET /api/cut/projects/{id}/storyboard", func(w http.ResponseWriter, r *http.Request) {
		sb, err := s.E.GetStoryboard(r.PathValue("id"))
		reply(w, sb, err)
	})
	api("PUT /api/cut/projects/{id}/storyboard", func(w http.ResponseWriter, r *http.Request) {
		var sb Storyboard
		if !readJSON(w, r, &sb) {
			return
		}
		out, err := s.E.SaveStoryboard(r.PathValue("id"), &sb)
		reply(w, out, err)
	})
	api("POST /api/cut/projects/{id}/storyboard/build", func(w http.ResponseWriter, r *http.Request) {
		var o BuildOptions
		if !readJSON(w, r, &o) {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		sb, err := s.E.BuildStoryboard(ctx, r.PathValue("id"), o)
		reply(w, sb, err)
	})
	api("POST /api/cut/projects/{id}/storyboard/match", func(w http.ResponseWriter, r *http.Request) {
		var a struct {
			RowIDs []string `json:"rowIds"`
			UseAI  bool     `json:"useAI"`
		}
		if !readJSON(w, r, &a) {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		sb, err := s.E.RematchStoryboard(ctx, r.PathValue("id"), a.RowIDs, a.UseAI)
		reply(w, sb, err)
	})
	api("POST /api/cut/projects/{id}/storyboard/generate", func(w http.ResponseWriter, r *http.Request) {
		var o GenerateOptions
		if !readJSON(w, r, &o) {
			return
		}
		// 不跟着请求取消：关掉页面后配音和计划照常完成
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		plan, sb, err := s.E.GenerateRoughCut(ctx, r.PathValue("id"), o)
		if err != nil {
			writeJSON(w, 400, map[string]any{"error": err.Error(), "storyboard": sb})
			return
		}
		writeJSON(w, 200, map[string]any{"plan": plan, "storyboard": sb})
	})
	api("GET /api/cut/projects/{id}/cover", func(w http.ResponseWriter, r *http.Request) {
		path, err := s.E.HighlightCover(r.Context(), r.PathValue("id"))
		if err != nil {
			fail(w, 404, err)
			return
		}
		w.Header().Set("Cache-Control", "private, max-age=300")
		http.ServeFile(w, r, path)
	})
	api("GET /api/cut/projects/{id}/media/{mid}/thumb", func(w http.ResponseWriter, r *http.Request) {
		at, _ := strconv.ParseInt(r.URL.Query().Get("t"), 10, 64)
		hgt, _ := strconv.Atoi(r.URL.Query().Get("h"))
		path, err := s.E.Thumbnail(r.Context(), r.PathValue("id"), r.PathValue("mid"), at, hgt)
		if err != nil {
			fail(w, 404, err)
			return
		}
		w.Header().Set("Cache-Control", "private, max-age=86400")
		http.ServeFile(w, r, path)
	})
	api("GET /api/cut/projects/{id}/media/{mid}/waveform", func(w http.ResponseWriter, r *http.Request) {
		pps, _ := strconv.Atoi(r.URL.Query().Get("pps"))
		peaks, err := s.E.Waveform(r.Context(), r.PathValue("id"), r.PathValue("mid"), pps)
		if err != nil {
			fail(w, 500, err)
			return
		}
		if pps <= 0 {
			pps = 50
		}
		writeJSON(w, 200, map[string]any{"pps": pps, "peaks": peaks})
	})

	api("GET /api/cut/plans", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"plans": s.E.ListPlans(r.URL.Query().Get("projectId"))})
	})
	api("GET /api/cut/plans/{id}/sounds/{n}", s.planSound)
	api("POST /api/cut/plans/{id}/approve", func(w http.ResponseWriter, r *http.Request) {
		var a struct {
			Cursors    int     `json:"cursors"`
			Pace       float64 `json:"pace"`
			WithExport bool    `json:"withExport"`
			Still      bool    `json:"still"` // 系统开启了减少动态效果：不演示移动
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&a); err != nil && err != io.EOF {
			fail(w, 400, errors.New("确认参数有误"))
			return
		}
		reply(w, map[string]bool{"ok": true}, s.E.approvePlan(r.PathValue("id"), a.Cursors, a.Pace, a.Still, a.WithExport))
	})
	api("POST /api/cut/plans/{id}/dialog-export", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]bool{"ok": true}, s.E.confirmDialogExport(r.PathValue("id")))
	})
	api("POST /api/cut/plans/{id}/film", s.filmSwap)
	api("POST /api/cut/plans/{id}/discard", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]bool{"ok": true}, s.E.DiscardPlan(r.PathValue("id")))
	})
	api("POST /api/cut/plans/{id}/pause", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]bool{"ok": true}, s.E.PausePlan(r.PathValue("id")))
	})
	api("POST /api/cut/plans/{id}/resume", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]bool{"ok": true}, s.E.ResumePlan(r.PathValue("id")))
	})
	api("POST /api/cut/plans/{id}/stop", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]bool{"ok": true}, s.E.StopPlan(r.PathValue("id")))
	})
	api("POST /api/cut/plans/{id}/undo", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]bool{"ok": true}, s.E.UndoPlan(r.PathValue("id"), Actor{Kind: "ui"}))
	})

	// 外接工具接连提交的几批算一次剪辑，按钮作用于整次：pause resume stop finish pace approve undo
	api("POST /api/cut/streams/{id}/{action}", func(w http.ResponseWriter, r *http.Request) {
		var a StreamOptions
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&a)
		reply(w, map[string]bool{"ok": true}, s.E.ControlStream(r.PathValue("id"), r.PathValue("action"), a))
	})
	api("POST /api/cut/plans/{id}/finish", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]bool{"ok": true}, s.E.FinishPlan(r.PathValue("id")))
	})
	api("POST /api/cut/plans/{id}/pace", func(w http.ResponseWriter, r *http.Request) {
		var a struct {
			Pace float64 `json:"pace"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&a)
		reply(w, map[string]bool{"ok": true}, s.E.SetPlanPace(r.PathValue("id"), a.Pace))
	})

	// 对话改片
	api("GET /api/cut/dialog", s.dialogStatus)
	api("POST /api/cut/projects/{id}/dialog", s.sendDialog)
	api("GET /api/cut/projects/{id}/chat", func(w http.ResponseWriter, r *http.Request) {
		st, err := s.E.GetChat(r.PathValue("id"))
		reply(w, st, err)
	})
	api("POST /api/cut/projects/{id}/chat", func(w http.ResponseWriter, r *http.Request) {
		var a struct {
			Text string `json:"text"`
			ChatContext
		}
		if !readJSON(w, r, &a) {
			return
		}
		st, err := s.E.SendChat(r.PathValue("id"), a.Text, a.ChatContext)
		if errors.Is(err, ErrNeedLogin) {
			writeJSON(w, 401, map[string]any{"error": err.Error(), "needLogin": true})
			return
		}
		reply(w, st, err)
	})
	api("POST /api/cut/projects/{id}/chat/stop", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]bool{"ok": true}, s.E.StopChat(r.PathValue("id")))
	})
	api("POST /api/cut/projects/{id}/chat/reset", func(w http.ResponseWriter, r *http.Request) {
		st, err := s.E.ResetChat(r.PathValue("id"))
		reply(w, st, err)
	})

	api("GET /api/cut/task-progress", s.publishedProgress)
	api("POST /api/cut/task-cancel", s.cancelPublished)
	api("POST /api/cut/task-preview", s.previewPublished)
	api("POST /api/cut/task-run", s.runPublished)
	api("POST /api/cut/task-apply", s.applyPublished)
	api("POST /api/cut/task-quotes", s.taskQuote)
	api("POST /api/cut/task-confirmations", s.taskConfirm)
	api("GET /api/cut/ai/catalog", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, s.E.AI.Catalog(r.URL.Query().Get("refresh") == "1"))
	})
	api("POST /api/cut/ai/tasks", func(w http.ResponseWriter, r *http.Request) {
		var a struct {
			ProjectID  string          `json:"projectId"`
			Capability string          `json:"capability"`
			ServiceID  string          `json:"serviceId"`
			Input      json.RawMessage `json:"input"`
		}
		if !readJSON(w, r, &a) {
			return
		}
		if s.E.cloudLocked() && !localSceneRequest(a.Capability, a.ServiceID, a.Input) {
			denyCutRequest(w)
			return
		}
		t, err := s.E.AI.StartTask(a.ProjectID, a.Capability, a.ServiceID, a.Input)
		reply(w, t, err)
	})
	api("GET /api/cut/ai/tasks", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"tasks": s.E.AI.Tasks(r.URL.Query().Get("projectId"))})
	})
	api("GET /api/cut/ai/tasks/{id}", func(w http.ResponseWriter, r *http.Request) {
		t, err := s.E.AI.Task(r.PathValue("id"))
		reply(w, t, err)
	})
	api("POST /api/cut/ai/tasks/{id}/pause", func(w http.ResponseWriter, r *http.Request) {
		t, err := s.E.AI.Pause(r.PathValue("id"))
		reply(w, t, err)
	})
	api("POST /api/cut/ai/tasks/{id}/rerun", func(w http.ResponseWriter, r *http.Request) {
		var a struct {
			Input json.RawMessage `json:"input"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&a)
		t, err := s.E.AI.Rerun(r.PathValue("id"), a.Input)
		reply(w, t, err)
	})
	api("DELETE /api/cut/ai/tasks/{id}", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]bool{"ok": true}, s.E.AI.Dismiss(r.PathValue("id")))
	})

	// ---------- 音乐音效（工具箱音乐音效库 + 洛雪音乐） ----------
	s.registerAgent(api)
	s.registerSFXLibrary(api)
	s.registerListener(api)
	s.registerAutoSound(api)
	s.registerMusicBind(api)
	api("GET /api/cut/edit-skills", s.editCatalog)
	s.registerLXFolder(api)
	s.registerSoundVision(api)
	s.registerSound(api)
	s.registerSFXCloud(api)
	s.registerCloudRecharge(api)
	s.registerCloudOrderActions(api)
	api("GET /api/cut/music", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		page, _ := strconv.Atoi(q.Get("page"))
		writeJSON(w, 200, s.E.Music.Search(q.Get("q"), q.Get("kind"), page, 40))
	})
	api("GET /api/cut/music/{id}/stream", func(w http.ResponseWriter, r *http.Request) {
		if err := s.E.Music.ServeStream(w, r, r.PathValue("id")); err != nil {
			writeJSON(w, 404, map[string]string{"error": err.Error()})
		}
	})
	api("POST /api/cut/music/import", func(w http.ResponseWriter, r *http.Request) {
		var a struct{ ProjectID, ID string }
		if !readJSON(w, r, &a) {
			return
		}
		m, err := s.E.Music.Import(r.Context(), a.ProjectID, Actor{Kind: "ui", Name: "花花剪辑"}, a.ID)
		reply(w, m, err)
	})
	api("POST /api/cut/music/lx", func(w http.ResponseWriter, r *http.Request) {
		var a struct{ Query string }
		if !readJSON(w, r, &a) {
			return
		}
		reply(w, map[string]bool{"ok": true}, s.E.Music.OpenLX(a.Query))
	})

	// ---------- 花花云端账号（按次扣积分） ----------
	api("GET /api/cut/cloud", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, s.E.AI.CloudStatus(r.Context()))
	})
	api("GET /api/cut/cloud/receipts", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		data, err := s.E.AI.CloudReceipts(r.Context())
		s.E.nameReceipts(&data)
		reply(w, data, err)
	})
	api("POST /api/cut/cloud/login", func(w http.ResponseWriter, r *http.Request) {
		var a struct{ URL, Username, Password, Token string }
		if !readJSON(w, r, &a) {
			return
		}
		var st *CloudState
		var err error
		if a.Token != "" {
			st, err = s.E.AI.CloudUseToken(r.Context(), a.URL, a.Token)
		} else {
			st, err = s.E.AI.CloudLogin(r.Context(), a.URL, a.Username, a.Password)
		}
		reply(w, st, err)
	})
	api("POST /api/cut/cloud/logout", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]bool{"ok": true}, s.E.AI.CloudLogout())
	})

	// ---------- 导出 ----------
	api("GET /api/cut/exports", func(w http.ResponseWriter, r *http.Request) {
		c := s.E.caps(r.Context(), r.URL.Query().Get("hw") == "1")
		writeJSON(w, 200, map[string]any{"jobs": s.E.Export.List(), "defaultDir": s.E.exportDir(),
			"hwEncoders": c.HWEncoders, "hevc": c.Encoders["libx265"] || len(c.HWEncoders) > 0, "mp3": c.Encoders["libmp3lame"],
			"jianyingDir": s.E.JianyingRoot(), "jianyingApp": timeline.DiscoverJianyingProExe() != ""})
	})
	api("POST /api/cut/jianying/launch", func(w http.ResponseWriter, r *http.Request) {
		if _, err := timeline.LaunchJianyingPro(); err != nil {
			fail(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	api("POST /api/cut/exports", func(w http.ResponseWriter, r *http.Request) {
		var a struct {
			ProjectID string        `json:"projectId"`
			Options   ExportOptions `json:"options"`
		}
		if !readJSON(w, r, &a) {
			return
		}
		j, err := s.E.Export.Enqueue(a.ProjectID, "ui", a.Options)
		reply(w, j, err)
	})
	// 导出页的预览：换比例以后的大小，和重新摆好文字的轨道
	api("POST /api/cut/exports/frame", func(w http.ResponseWriter, r *http.Request) {
		var a struct {
			ProjectID string        `json:"projectId"`
			Options   ExportOptions `json:"options"`
		}
		if !readJSON(w, r, &a) {
			return
		}
		f, err := s.E.ExportFrame(a.ProjectID, a.Options)
		reply(w, f, err)
	})
	api("GET /api/cut/projects/{id}/source-fps", func(w http.ResponseWriter, r *http.Request) {
		v, err := s.E.SourceFPS(r.Context(), r.PathValue("id"))
		reply(w, map[string]float64{"fps": v}, err)
	})
	api("POST /api/cut/exports/clear", func(w http.ResponseWriter, r *http.Request) {
		s.E.Export.ClearFinished()
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	api("POST /api/cut/exports/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]bool{"ok": true}, s.E.Export.Cancel(r.PathValue("id")))
	})
	api("POST /api/cut/exports/{id}/retry", func(w http.ResponseWriter, r *http.Request) {
		j, err := s.E.Export.Retry(r.PathValue("id"))
		reply(w, j, err)
	})
	api("DELETE /api/cut/exports/{id}", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]bool{"ok": true}, s.E.Export.Remove(r.PathValue("id")))
	})
	api("GET /api/cut/exports/{id}/file", func(w http.ResponseWriter, r *http.Request) {
		j, err := s.E.Export.Get(r.PathValue("id"))
		if err != nil || j.Status != "done" {
			fail(w, 404, errors.New("文件不存在"))
			return
		}
		http.ServeFile(w, r, j.Output)
	})
	// 批量上传：multipart，每个文件字段名 = 文件名（预览里的媒体连接占着浏览器并发，逐张上传会很慢）
	api("POST /api/cut/exports/{id}/sprites/{key}/batch", func(w http.ResponseWriter, r *http.Request) {
		total, _ := strconv.Atoi(r.URL.Query().Get("total"))
		mr, err := r.MultipartReader()
		if err != nil {
			fail(w, 400, err)
			return
		}
		n := 0
		for {
			part, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				fail(w, 400, err)
				return
			}
			data, err := io.ReadAll(io.LimitReader(part, 64<<20))
			if err != nil {
				fail(w, 400, err)
				return
			}
			if err := s.E.Export.PutSprite(r.PathValue("id"), r.PathValue("key"), part.FormName(), data, total); err != nil {
				fail(w, 400, err)
				return
			}
			n++
		}
		writeJSON(w, 200, map[string]int{"saved": n})
	})
	api("POST /api/cut/exports/{id}/sprites/{key}", func(w http.ResponseWriter, r *http.Request) {
		var a struct {
			Frames []SpriteFrame `json:"frames"`
		}
		if !readJSON(w, r, &a) {
			return
		}
		reply(w, map[string]bool{"ok": true}, s.E.Export.FinishSprites(r.PathValue("id"), r.PathValue("key"), a.Frames))
	})

	api("POST /mcp", s.MCP.ServeHTTP)
	api("DELETE /mcp", s.MCP.ServeHTTP)
	mux.HandleFunc("GET /mcp", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Allow", "POST, DELETE")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	})

	mux.HandleFunc("GET /", s.static)
	return mux
}

func (s *Server) info(w http.ResponseWriter, r *http.Request) {
	exe, _ := os.Executable()
	writeJSON(w, 200, map[string]any{
		"exe": exe,
		"app": "花花剪辑", "version": s.E.Version, "ffmpeg": s.E.FFmpeg.Available,
		"mcp":             map[string]any{"url": s.URL + "/mcp", "token": s.Token, "tools": s.MCP.ToolNames()},
		"activeProjectId": s.E.Active(), "settings": s.E.GetSettings(), "dataDir": s.E.DataDir,
		"defaultMediaDir": DefaultMediaDir(), "lanes": s.Lanes, "workspace": s.E.Workspace(),
	})
}

func (s *Server) replyProject(w http.ResponseWriter, p *Project, err error) {
	if err != nil {
		fail(w, 400, err)
		return
	}
	writeJSON(w, 200, map[string]any{"project": p, "history": s.E.HistoryInfo(p.ID)})
}

func (s *Server) static(w http.ResponseWriter, r *http.Request) {
	if s.UIDir == "" {
		http.NotFound(w, r)
		return
	}
	clean := filepath.Clean("/" + r.URL.Path)
	full := filepath.Join(s.UIDir, filepath.FromSlash(clean))
	if st, err := os.Stat(full); err == nil && !st.IsDir() {
		if strings.HasPrefix(clean, "/assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		http.ServeFile(w, r, full)
		return
	}
	s.page(w, r)
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<20)).Decode(v); err != nil {
		fail(w, 400, err)
		return false
	}
	return true
}

func fail(w http.ResponseWriter, code int, err error) {
	var issue *agentError
	if errors.As(err, &issue) {
		writeJSON(w, issue.status, map[string]string{"code": issue.code, "error": issue.Error()})
		return
	}
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func reply(w http.ResponseWriter, v any, err error) {
	if err != nil {
		fail(w, 400, err)
		return
	}
	writeJSON(w, 200, v)
}
