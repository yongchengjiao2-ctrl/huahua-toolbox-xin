package cut

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// 请求号、任务号要拼进路径，只收这些字符。
var requestIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

func soundFail(w http.ResponseWriter, err error) {
	var conflict *RevisionConflict
	var busy *planBusyError
	var he *soundHTTPError
	var se *SoundError
	var run *soundRunning
	switch {
	case errors.As(err, &run):
		writeJSON(w, 409, map[string]any{"error": run.Error(), "code": "same_running", "jobId": run.JobID, "otherAccount": run.Other})
	case errors.As(err, &conflict):
		writeJSON(w, 409, map[string]any{"error": "时间线刚刚改过，请再试一次", "code": "rev", "rev": conflict.Rev})
	case errors.As(err, &busy):
		writeJSON(w, 409, map[string]string{"error": err.Error(), "code": "busy"})
	case errors.As(err, &he):
		writeJSON(w, he.Status, map[string]string{"error": he.Message, "code": he.Code})
	case errors.As(err, &se):
		code := map[string]int{"login": 401, "expired": 401, "other_account": 401, "offline": 503, "server": 503, "not_found": 404, "project_gone": 404,
			"selection_changed": 409, "quote_expired": 409, "conflict": 409, "not_waiting": 409, "locked": 409, "disk_full": 507}[se.Code]
		if code == 0 {
			code = 400
		}
		writeJSON(w, code, map[string]string{"error": se.Message, "code": se.Code})
	default:
		if diskFull(err) {
			writeJSON(w, 507, map[string]string{"error": "磁盘空间不足，请清理后再试", "code": "disk_full"})
			return
		}
		writeJSON(w, 400, map[string]string{"error": "操作没有完成，请再试一次", "code": "failed"})
	}
}

// 界面口令：本机令牌是界面和 MCP 共用的，编程工具拿着它也能调本机接口。会扣积分的接口再要一个
// 只写进界面页面的口令，免得工具误下单。它防误用，不防本机恶意程序：页面本身谁都能读。
const uiKeyHeader = "X-Cut-UI-Key"

func newUIKey() string {
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}

// page 把口令写进 <head> 再给出界面。只对本机地址给，别的域名解析到本机时拿不到。
func (s *Server) page(w http.ResponseWriter, r *http.Request) {
	b, err := os.ReadFile(filepath.Join(s.UIDir, "index.html"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if ip := net.ParseIP(strings.Trim(host, "[]")); host == "localhost" || ip != nil && ip.IsLoopback() {
		b = bytes.Replace(b, []byte("</head>"), []byte(`<meta name="cut-ui-key" content="`+s.uiKey+`"></head>`), 1)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(b)
}

// fromUI 没带对口令就拒绝，不读请求内容，也不会报价或下单。
func (s *Server) fromUI(w http.ResponseWriter, r *http.Request) bool {
	if subtle.ConstantTimeCompare([]byte(r.Header.Get(uiKeyHeader)), []byte(s.uiKey)) == 1 {
		return true
	}
	writeJSON(w, http.StatusForbidden, map[string]string{"error": "请在花花剪辑里点生成", "code": "ui_only"})
	return false
}

func (s *Server) registerSound(api func(string, http.HandlerFunc)) {
	studio := s.E.Sound
	send := func(w http.ResponseWriter, v any, err error) {
		w.Header().Set("Cache-Control", "no-store")
		if err != nil {
			soundFail(w, err)
			return
		}
		writeJSON(w, 200, v)
	}
	api("GET /api/cut/sound/config", func(w http.ResponseWriter, r *http.Request) { send(w, studio.Config(), nil) })
	api("POST /api/cut/sound/quote", func(w http.ResponseWriter, r *http.Request) {
		var a soundQuoteArgs
		if readJSON(w, r, &a) {
			q, err := studio.Quote(a)
			send(w, q, err)
		}
	})
	api("POST /api/cut/sound/jobs", func(w http.ResponseWriter, r *http.Request) {
		var a soundJobArgs
		if s.fromUI(w, r) && readJSON(w, r, &a) {
			j, err := studio.Create(a)
			send(w, j, err)
		}
	})
	api("GET /api/cut/sound/jobs", func(w http.ResponseWriter, r *http.Request) {
		send(w, map[string]any{"items": studio.Jobs(r.URL.Query().Get("projectId"))}, nil)
	})
	api("GET /api/cut/sound/jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		j, err := studio.Job(r.PathValue("id"))
		send(w, j, err)
	})
	api("POST /api/cut/sound/jobs/{id}/place", func(w http.ResponseWriter, r *http.Request) {
		var a struct {
			Where   string `json:"where"`
			StartUs int64  `json:"startUs"`
		}
		if readJSON(w, r, &a) {
			j, err := studio.Place(r.PathValue("id"), a.Where, a.StartUs)
			send(w, j, err)
		}
	})
	edited := func(w http.ResponseWriter, p *Project, err error) {
		if err != nil {
			soundFail(w, err)
			return
		}
		s.replyProject(w, p, nil)
	}
	api("POST /api/cut/sound/versions", func(w http.ResponseWriter, r *http.Request) {
		var a struct {
			ProjectID, DesignID string
			Rev                 int64
			Version             int
		}
		if readJSON(w, r, &a) {
			p, err := s.E.editSound(a.ProjectID, "切换声音版本", &a.Rev, func(p *Project) (*OpResult, error) {
				d := p.soundDesign(a.DesignID)
				if d == nil {
					return nil, soundErr("no_design", "没有这个声音设计")
				}
				if d.Current == a.Version {
					return nil, nil
				}
				res, _, err := switchSound(p, d, a.Version, 0)
				return res, err
			})
			edited(w, p, err)
		}
	})
	api("POST /api/cut/sound/relabel", func(w http.ResponseWriter, r *http.Request) {
		var a struct {
			ProjectID, ClipID, Kind string
			Rev                     int64
		}
		if readJSON(w, r, &a) {
			p, err := s.E.editSound(a.ProjectID, "修改声音类别", &a.Rev, func(p *Project) (*OpResult, error) { return relabelSound(p, a.ClipID, a.Kind) })
			edited(w, p, err)
		}
	})
	api("POST /api/cut/sound/logout", func(w http.ResponseWriter, r *http.Request) {
		studio.link.clear(errSoundLogin)
		send(w, map[string]bool{"ok": true}, nil)
	})
	api("POST /api/cut/sound/recharge", func(w http.ResponseWriter, r *http.Request) {
		if err := studio.Recharge(); err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error(), "code": "no_browser"})
			return
		}
		send(w, map[string]bool{"ok": true}, nil)
	})
}
