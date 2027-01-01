package cutgw

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/auth"
)

// RuntimeStamp is persisted with the server's price snapshot. Never embed
// the selected account in public catalog data or client-visible quotes.
type RuntimeStamp struct {
	Mode string `json:"mode"`
	Rev  int64  `json:"rev"`
}
type runtimeState struct {
	RuntimeStamp
	TesterID   string   `json:"testerId"` // 兼容只识别一位测试会员的后台
	TesterIDs  []string `json:"testerIds"`
	Managed    bool     `json:"managed"`
	HardLocked bool     `json:"hardLocked"`
	DialogOnly bool     `json:"dialogOnly,omitempty"`
}
type runtimeGate struct {
	sync.RWMutex
	state   runtimeState
	users   *auth.Service
	db      *sql.DB
	allowed func(string) bool
	changed func()
}

func (g *Gateway) initRuntime(dir string, users *auth.Service, managed bool) error {
	r := &runtimeGate{users: users}
	g.runtime = r
	r.state = runtimeState{RuntimeStamp: RuntimeStamp{Mode: "off"}, Managed: managed, DialogOnly: g.dialogOnly, HardLocked: (g.opt.Locked && !g.dialogOnly) || g.opt.Preview}
	// A deployment that once opted in must not fall back to fixed live if
	// the management variable disappears during a restart.
	path := filepath.Join(dir, "cut-runtime.db")
	if !managed {
		_, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) || g.opt.AllowMockSFX {
			if !r.state.HardLocked {
				r.state.Mode = "live"
			}
			return nil
		}
		if err != nil {
			return err
		}
		g.opt.Locked = true
		r.state.HardLocked = true
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return err
	}
	db.SetMaxOpenConns(1)
	r.db = db
	if _, err = db.Exec(`CREATE TABLE IF NOT EXISTS runtime_audit (rev INTEGER PRIMARY KEY,mode TEXT NOT NULL,tester TEXT NOT NULL,actor TEXT NOT NULL,at_ms INTEGER NOT NULL)`); err != nil {
		db.Close()
		return err
	}
	err = db.QueryRow("SELECT rev,mode,tester FROM runtime_audit ORDER BY rev DESC LIMIT 1").Scan(&r.state.Rev, &r.state.Mode, &r.state.TesterID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		db.Close()
		return err
	}
	if err == nil && (r.state.Rev < 1 || (r.state.Mode != "off" && r.state.Mode != "test" && r.state.Mode != "live") || (r.state.Mode == "test") != (r.state.TesterID != "")) {
		db.Close()
		return errors.New("invalid runtime audit")
	}
	// The first member stays in the legacy audit record, so a rollback
	// cannot grant access to anyone outside the selected list. The remaining
	// IDs are stored in the same transaction, scoped to this revision.
	if _, err = db.Exec(`CREATE TABLE IF NOT EXISTS runtime_extra_testers (rev INTEGER NOT NULL,position INTEGER NOT NULL,user_id TEXT NOT NULL,PRIMARY KEY(rev,position),UNIQUE(rev,user_id))`); err != nil {
		db.Close()
		return err
	}
	if err = r.loadTesters(); err != nil {
		db.Close()
		return err
	}
	if r.state.HardLocked {
		// Persist a barrier so lifting a deployment lock cannot resurrect access.
		if r.state.Mode != "off" {
			if err = r.save("off", "", "deployment-lock"); err != nil {
				db.Close()
				return err
			}
		}
	}
	return nil
}
func (r *runtimeGate) loadTesters() error {
	r.state.TesterIDs = []string{}
	if r.state.Mode != "test" {
		return nil
	}
	r.state.TesterIDs = append(r.state.TesterIDs, r.state.TesterID)
	rows, err := r.db.Query("SELECT position,user_id FROM runtime_extra_testers WHERE rev=? ORDER BY position", r.state.Rev)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var position int
		var id string
		if err := rows.Scan(&position, &id); err != nil {
			return err
		}
		if position != len(r.state.TesterIDs) || id == "" || id == r.state.TesterID {
			return errors.New("invalid runtime audience")
		}
		r.state.TesterIDs = append(r.state.TesterIDs, id)
	}
	return rows.Err()
}

func (r *runtimeGate) save(mode, tester, actor string) error {
	ids := []string{}
	if tester != "" {
		ids = append(ids, tester)
	}
	return r.saveTesters(mode, ids, actor)
}

func (r *runtimeGate) saveTesters(mode string, ids []string, actor string) error {
	first := ""
	if len(ids) > 0 {
		first = ids[0]
	}
	next := r.state.Rev + 1
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("INSERT INTO runtime_audit(rev,mode,tester,actor,at_ms) VALUES(?,?,?,?,?)", next, mode, first, actor, time.Now().UnixMilli()); err != nil {
		return err
	}
	for i := 1; i < len(ids); i++ {
		if _, err = tx.Exec("INSERT INTO runtime_extra_testers(rev,position,user_id) VALUES(?,?,?)", next, i, ids[i]); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	r.state.RuntimeStamp = RuntimeStamp{mode, next}
	// Readers may be authorizing an earlier snapshot without the lock.
	r.state.TesterID, r.state.TesterIDs = first, slices.Clone(ids)
	return nil
}

// Names and IDs may only leave the gateway through the site owner's
// authenticated endpoint. Clients and quotes only receive RuntimeStamp.
func (r *runtimeGate) writeAdmin(w http.ResponseWriter, s runtimeState) {
	type member struct {
		ID          string `json:"id"`
		Username    string `json:"username,omitempty"`
		DisplayName string `json:"displayName,omitempty"`
		Inactive    bool   `json:"inactive,omitempty"`
	}
	r.RLock()
	allowed := r.allowed
	r.RUnlock()
	list := make([]member, 0, len(s.TesterIDs))
	for _, id := range s.TesterIDs {
		m := member{ID: id, Inactive: true}
		if u, ok := r.users.FindUser(id); ok && u.ID == id {
			m.Username, m.DisplayName, m.Inactive = u.Username, u.DisplayName, u.Status != auth.StatusActive
			// 会员到期没了剪辑权限的也要标出来，否则保存名单时只会笼统报错，找不到是谁。
			m.Inactive = m.Inactive || allowed != nil && !allowed(id)
		}
		list = append(list, m)
	}
	writeJSON(w, 200, struct {
		runtimeState
		Testers []member `json:"testers"`
	}{s, list})
}
func (g *Gateway) BindRuntime(allowed func(string) bool, changed func()) {
	if r := g.runtime; r != nil {
		r.Lock()
		r.allowed, r.changed = allowed, changed
		r.Unlock()
	}
}
func (g *Gateway) managedRuntime() bool { return g.runtime != nil && g.runtime.db != nil }
func (g *Gateway) legacyLocked() bool   { return g.opt.Locked || g.managedRuntime() }

// DialogRuntime authorizes only the uncharged dialog endpoint. A mode change
// invalidates previously issued stamps, even when the same mode is reselected.
func (g *Gateway) DialogRuntime(uid string) (RuntimeStamp, bool) {
	if g == nil || !g.dialogOnly || !g.managedRuntime() {
		return RuntimeStamp{Mode: "off"}, false
	}
	r := g.runtime
	r.RLock()
	s, allowed := r.state, r.allowed
	r.RUnlock()
	if !s.Managed || s.HardLocked || uid == "" || s.Mode == "off" || allowed == nil {
		return s.RuntimeStamp, false
	}
	if s.Mode == "test" && !slices.Contains(s.TesterIDs, uid) {
		if r.users == nil {
			return s.RuntimeStamp, false
		}
		u, ok := r.users.FindUser(uid)
		if !ok || u.ID != uid || u.Role != auth.RoleAdmin || u.Status != auth.StatusActive {
			return s.RuntimeStamp, false
		}
	}
	return s.RuntimeStamp, (s.Mode == "test" || s.Mode == "live") && allowed(uid)
}

// PinRuntime serializes the short wallet/ack commit with mode changes. Never
// hold a lease over an upstream call. The cancellation hook stops running jobs.
func (g *Gateway) PinRuntime(uid string) (RuntimeStamp, bool, func()) {
	done := func() {}
	if !g.deploymentEnabled() {
		return RuntimeStamp{Mode: "off"}, false, done
	}
	if !g.managedRuntime() {
		return RuntimeStamp{Mode: "live"}, uid != "", done
	}
	r := g.runtime
	r.RLock()
	s := r.state
	ok := uid != "" && (s.Mode == "live" || s.Mode == "test" && slices.Contains(s.TesterIDs, uid))
	if ok {
		ok = r.allowed != nil && r.allowed(uid)
	}
	return s.RuntimeStamp, ok, r.RUnlock
}
func (g *Gateway) RuntimeFor(uid string) (RuntimeStamp, bool) {
	s, ok, done := g.PinRuntime(uid)
	done()
	return s, ok
}
func (s RuntimeStamp) Matches(mode string, rev int64) bool {
	return s.Mode == mode && s.Rev == rev || mode == "" && rev == 0 && s.Mode == "live" && s.Rev == 0
}

type executionPermit struct {
	uid, task string
	stamp     RuntimeStamp
}
type permitKey struct{}

func (g *Gateway) WithRuntime(ctx context.Context, uid, task string, stamp RuntimeStamp) context.Context {
	return context.WithValue(ctx, permitKey{}, executionPermit{uid, task, stamp})
}
func (g *Gateway) permits(ctx context.Context, task string) bool {
	if !g.managedRuntime() {
		return g.TaskBillingEnabled()
	}
	p, ok := ctx.Value(permitKey{}).(executionPermit)
	if !ok || p.task != task || ctx.Err() != nil {
		return false
	}
	stamp, allowed := g.RuntimeFor(p.uid)
	return allowed && stamp == p.stamp
}

func (g *Gateway) runtimeAdmin(w http.ResponseWriter, req *http.Request, path, actor string) {
	w.Header().Set("Cache-Control", "no-store")
	r := g.runtime
	if r == nil || r.users == nil || adminaccess.Granted(req, actor) {
		apiError(w, 403, "forbidden", "仅超级管理员可操作")
		return
	}
	u, ok := r.users.FindUser(actor)
	if !ok || u.ID != actor || u.Role != auth.RoleAdmin || u.Status != auth.StatusActive {
		apiError(w, 403, "forbidden", "仅超级管理员可操作")
		return
	}
	if path == "/runtime-users" {
		if req.Method != "GET" {
			w.WriteHeader(405)
			return
		}
		q := strings.ToLower(strings.TrimSpace(req.URL.Query().Get("q")))
		rows := []map[string]string{}
		for _, v := range r.users.ListUsers() {
			if v.Status != auth.StatusActive || !strings.Contains(strings.ToLower(v.Username+" "+v.ID+" "+v.DisplayName), q) {
				continue
			}
			rows = append(rows, map[string]string{"id": v.ID, "username": v.Username, "displayName": v.DisplayName})
		}
		sort.Slice(rows, func(i, j int) bool {
			a, b := rows[i], rows[j]
			exact := func(v map[string]string) bool {
				return strings.EqualFold(v["id"], q) || strings.EqualFold(v["username"], q)
			}
			if exact(a) != exact(b) {
				return exact(a)
			}
			return a["id"] < b["id"]
		})
		writeJSON(w, 200, map[string]any{"items": rows[:min(30, len(rows))]})
		return
	}
	if req.Method == "GET" {
		r.RLock()
		s := r.state
		r.RUnlock()
		r.writeAdmin(w, s)
		return
	}
	if req.Method != "PUT" {
		w.WriteHeader(405)
		return
	}
	var in struct {
		Mode        string   `json:"mode"`
		TesterID    string   `json:"testerId"`
		TesterIDs   []string `json:"testerIds"`
		Rev         *int64   `json:"rev"`
		ConfirmLive bool     `json:"confirmLive"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, req.Body, 64<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF || in.Rev == nil || (in.Mode != "off" && in.Mode != "live" && in.Mode != "test") || in.Mode != "test" && (in.TesterID != "" || len(in.TesterIDs) > 0) || in.TesterIDs != nil && in.TesterID != "" || in.Mode == "live" && !in.ConfirmLive {
		apiError(w, 400, "invalid_mode", "请核对模式、修订号和正式运营确认")
		return
	}
	r.Lock()
	if !r.state.Managed || r.state.HardLocked {
		r.Unlock()
		apiError(w, 423, "billing_locked", "部署未授权后台切换运行模式")
		return
	}
	if *in.Rev != r.state.Rev {
		r.Unlock()
		apiError(w, 409, "revision_conflict", "运行模式已变更，请刷新")
		return
	}
	ids := []string{}
	if in.Mode == "test" {
		if in.TesterIDs == nil {
			if len(r.state.TesterIDs) > 1 {
				r.Unlock()
				apiError(w, 409, "audience_changed", "当前有多名测试会员，请更新站长后台后编辑完整名单")
				return
			}
			in.TesterIDs = []string{in.TesterID}
		}
		if len(in.TesterIDs) == 0 || r.allowed == nil {
			r.Unlock()
			apiError(w, 400, "tester_denied", "请至少选择一名启用且有剪辑权限的账号")
			return
		}
		seen := make(map[string]bool, len(in.TesterIDs))
		for _, id := range in.TesterIDs {
			if seen[id] {
				continue
			}
			if id == "" || strings.TrimSpace(id) != id || !r.allowed(id) {
				r.Unlock()
				apiError(w, 400, "tester_denied", "名单包含未启用或没有剪辑权限的账号，请核对后再保存")
				return
			}
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if err := r.saveTesters(in.Mode, ids, actor); err != nil {
		r.Unlock()
		apiError(w, 503, "runtime_save", "运行模式保存失败")
		return
	}
	next, changed := r.state, r.changed
	r.Unlock()
	adminaccess.RevisionDiff(req, *in.Rev, next.Rev)
	if changed != nil {
		changed()
	}
	r.writeAdmin(w, next)
}
