package cut

import (
	"errors"
	"net/http"
	"regexp"
)

// 请求号、任务号要拼进路径，只收这些字符。
var requestIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

func soundFail(w http.ResponseWriter, err error) {
	var conflict *RevisionConflict
	var busy *planBusyError
	var he *soundHTTPError
	var se *SoundError
	switch {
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
		if readJSON(w, r, &a) {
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
				return switchSound(p, d, a.Version, 0)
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
