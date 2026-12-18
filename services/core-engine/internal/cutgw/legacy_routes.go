package cutgw

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"huahua-toolbox/core-engine/internal/adminaccess"
)

// Keep only a tombstone in the same atomic write as the active routes. A
// stale browser or an old seed must never silently re-use a historical ID.
type routeRecord struct {
	Route
	Archived bool `json:"archived,omitempty"`
}

var errArchived = errors.New("服务已归档，请使用新 ID")
var errNoRoute = errors.New("服务不存在")
var errDependencies = errors.New("无法核实服务依赖，请稍后再试")

func (s *Store) pinRoute(kind, model string) (Route, string, error) {
	channelMu.Lock()
	defer channelMu.Unlock()
	rt, key, err := s.Resolve(kind, model)
	if err == nil {
		s.mu.Lock()
		s.inflight[rt.ID]++
		s.mu.Unlock()
	}
	return rt, key, err
}
func (s *Store) unpinRoute(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.inflight[id] <= 1 {
		delete(s.inflight, id)
	} else {
		s.inflight[id]--
	}
}

func (g *Gateway) deleteLegacyRoute(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != "POST" {
		apiError(w, 405, "method", "仅支持 POST")
		return
	}
	var req struct {
		RouteID string `json:"routeId"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
	dec.DisallowUnknownFields()
	if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF || strings.TrimSpace(req.RouteID) == "" {
		apiError(w, 400, "route", "请选择服务")
		return
	}
	if err := g.archiveRoute(req.RouteID); err != nil {
		code := 409
		if errors.Is(err, errNoRoute) {
			code = 404
		}
		apiError(w, code, "route", err.Error())
		return
	}
	adminaccess.StateDiff(r, "inactive")
	writeJSON(w, 200, map[string]any{"ok": true, "archived": true, "routeId": req.RouteID})
}

func (g *Gateway) archiveRoute(id string) error {
	remove := func() error {
		channelMu.Lock()
		defer channelMu.Unlock()
		routes := g.store.Routes()
		i := slices.IndexFunc(routes, func(r Route) bool { return r.ID == id })
		if i < 0 {
			return errNoRoute
		}
		if routes[i].Kind == KindSFX {
			if !g.sfx.mu.TryLock() {
				return errors.New("音效队列正在处理请求，请稍后重试")
			}
			defer g.sfx.mu.Unlock()
			if err := g.checkSoundRoute(id); err != nil {
				return err
			}
		}
		if err := g.checkRouteRefs(id); err != nil {
			return err
		}
		s := g.store
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.inflight[id] > 0 {
			return errors.New("服务仍有在途请求")
		}
		before := s.routes
		s.routes = slices.Delete(slices.Clone(before), i, i+1)
		s.archived[id] = true
		if err := s.saveLocked(); err != nil {
			s.routes = before
			delete(s.archived, id)
			return errors.New("归档写入失败")
		}
		return nil
	}
	if g.releases != nil {
		return g.releases.WithRouteRemoval(remove)
	}
	return remove()
}

func (g *Gateway) checkSoundRoute(id string) error {
	if g.initQueue() != nil {
		return errDependencies
	}
	rows, err := g.sfx.db.Query("SELECT payload FROM jobs WHERE phase NOT IN ('ready','failed','denied')")
	if err != nil {
		return errDependencies
	}
	defer rows.Close()
	for rows.Next() {
		var sealed string
		if rows.Scan(&sealed) != nil || !strings.HasPrefix(sealed, "enc:") {
			return errDependencies
		}
		raw, err := g.store.open(sealed)
		var job sfxJob
		if err != nil || json.Unmarshal([]byte(raw), &job) != nil || job.Input.ServiceID == "" {
			return errDependencies
		}
		if job.Input.ServiceID == id {
			return errors.New("音效服务仍有未完成任务")
		}
	}
	if rows.Err() != nil {
		return errDependencies
	}
	return nil
}

func (g *Gateway) checkRouteRefs(id string) error {
	d, err := readChannels(filepath.Join(filepath.Dir(g.store.path), "channels.json"))
	if err != nil {
		return errDependencies
	}
	for _, f := range d.Workflows {
		for _, s := range f.Steps {
			if s.Primary.RouteID == id || s.Backup != nil && s.Backup.RouteID == id {
				return fmt.Errorf("请先解除流程绑定：%s / %s", f.FeatureID, f.PlanID)
			}
		}
	}
	for _, set := range []*editSkillSet{d.SkillDraft, d.SkillSet} {
		if set == nil {
			continue
		}
		for _, p := range set.Skills {
			if slices.Contains(p.ServiceIDs, id) {
				return fmt.Errorf("请先解除方案引用：%s", p.Name)
			}
		}
	}
	if g.releases == nil {
		return nil
	}
	live, err := g.releases.ReleaseState()
	if err != nil {
		return errDependencies
	}
	check := func(hashes []string, reason string) error {
		for _, h := range hashes {
			raw, err := g.releases.Compiled(h)
			var doc struct{ Workflow FrozenWorkflow }
			if err != nil || json.Unmarshal(raw, &doc) != nil || len(doc.Workflow.Steps) == 0 {
				return errDependencies
			}
			for _, step := range doc.Workflow.Steps {
				if step.Primary.Route.ID == id || step.Backup != nil && step.Backup.Route.ID == id {
					return fmt.Errorf("%s仍引用服务：%s / %s", reason, step.FeatureID, doc.Workflow.Plan.ID)
				}
			}
		}
		return nil
	}
	if err := check(live.Stable, "正式版本"); err != nil {
		return err
	}
	if live.Pilot() {
		if err := check(live.Candidate, "灰度版本"); err != nil {
			return err
		}
	}
	if live.CanRestore {
		if err := check(live.Previous, "可回滚版本"); err != nil {
			return err
		}
	}
	pending, err := g.releases.PendingCutHashes()
	if err != nil {
		return errDependencies
	}
	if g.store.pendingHashes != nil {
		pending = append(pending, g.store.pendingHashes()...)
	}
	slices.Sort(pending)
	return check(slices.Compact(pending), "在途任务")
}
