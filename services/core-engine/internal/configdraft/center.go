package configdraft

import (
	"errors"
	"slices"
	"strings"

	"huahua-toolbox/core-engine/internal/catalog"
)

type PlanKey struct{ FeatureID, PlanID string }
type ReleaseRequest struct {
	FeatureID      string
	Action, Tester string
	Revision, Seq  int64
	Plans          []PlanKey
}
type Impact struct {
	PlanKey
	Status  string
	Changes []Change
}
type Center struct {
	Live    catalog.ReleaseEvent
	History []catalog.ReleaseEvent
	Seq     int64
	Client  Client
	Current []PlanKey
	Impact  []Impact
	Preview *catalog.ClientRelease
}

func (s Service) manifest(hashes []string) ([]PlanKey, map[PlanKey]Document, error) {
	keys := []PlanKey{}
	docs := map[PlanKey]Document{}
	for _, h := range hashes {
		snap, err := s.Load(h)
		if err != nil {
			return nil, nil, err
		}
		d, err := snap.Internal()
		if err != nil {
			return nil, nil, err
		}
		k := PlanKey{d.Feature.ID, d.Workflow.Plan.ID}
		keys = append(keys, k)
		docs[k] = d
	}
	return keys, docs, nil
}

func (s Service) Center(c Client) (Center, error) {
	reg := s.Prices.Registry
	out := Center{Client: c}
	var err error
	out.History, err = reg.ReleaseHistory()
	if err != nil {
		return out, err
	}
	out.Live, err = reg.ReleaseState()
	if err != nil {
		return out, err
	}
	keys, old, err := s.manifest(out.Live.Stable)
	if err != nil {
		return out, err
	}
	out.Current = keys
	if len(out.History) == 0 {
		return out, nil
	}
	e := out.History[0]
	out.Seq = e.Seq
	if e.Revision != out.Live.Revision || (!e.Pilot() && e.Action != "preview") {
		return out, nil
	}
	next, docs, err := s.manifest(e.Candidate)
	if err != nil {
		return out, err
	}
	for _, k := range keys {
		if _, ok := docs[k]; !ok {
			next = append(next, k)
		}
	}
	for _, k := range next {
		item := Impact{PlanKey: k, Status: "变更"}
		a, b := map[string]string{}, map[string]string{}
		if d, ok := old[k]; ok {
			a = fields(d)
		} else {
			item.Status = "新增"
		}
		if d, ok := docs[k]; ok {
			b = fields(d)
		} else {
			item.Status = "下线"
		}
		for key, val := range a {
			if b[key] != val {
				item.Changes = append(item.Changes, Change{key, val, b[key]})
			}
			delete(b, key)
		}
		for key, val := range b {
			item.Changes = append(item.Changes, Change{key, "", val})
		}
		slices.SortFunc(item.Changes, func(a, b Change) int { return strings.Compare(a.Field, b.Field) })
		if len(item.Changes) == 0 {
			item.Status = "保留"
		}
		out.Impact = append(out.Impact, item)
	}
	view, err := s.view(e.Tester, c, e.Revision, e.Candidate)
	out.Preview = &view
	return out, err
}

func (s Service) Release(q ReleaseRequest, actor string, c Client) error {
	reg := s.Prices.Registry
	live, err := reg.ReleaseState()
	if err != nil {
		return err
	}
	history, err := reg.ReleaseHistory()
	if err != nil {
		return err
	}
	var last catalog.ReleaseEvent
	if len(history) > 0 {
		last = history[0]
	}
	if live.Revision != q.Revision || last.Seq != q.Seq {
		return catalog.ErrConflict
	}
	e := live
	e.Seq = q.Seq
	e.Action = q.Action
	e.Actor = actor
	e.FeatureID = ""
	switch q.Action {
	case "rollback":
		if !live.Pilot() && live.CanRestore {
			e.CanRestore = false
			e.Stable, e.Legacy = live.Previous, live.PreviousLegacy
		} else if !live.Pilot() {
			return ErrRelease
		}
		if err := s.validateManifest("cut", live.Revision, e.Stable); err != nil {
			return err
		}
		e.Tester = ""
		e.Candidate = nil
		return reg.AppendRelease(e)
	case "preview":
		e.FeatureID = q.FeatureID
		if e.FeatureID != "" && (q.Plans == nil || !slices.Contains(c.Features, e.FeatureID)) {
			return ErrRelease
		}
		if live.Pilot() || len(q.Plans) == 0 && e.FeatureID == "" || len(q.Plans) > 100 || q.Tester == "" {
			return ErrRelease
		}
		e.Tester = q.Tester
		e.Candidate = nil
	case "pilot", "pass", "full":
		if last.Revision != live.Revision || last.Action != map[string]string{"pilot": "preview", "pass": "pilot", "full": "pass"}[q.Action] {
			return errors.New("请依次完成兼容预览、测试账号灰度和测试验收")
		}
		e.FeatureID = last.FeatureID
		e.Tester = last.Tester
		q.Plans, _, err = s.manifest(last.Candidate)
		if err != nil {
			return err
		}
		e.Candidate = nil
	default:
		return ErrRelease
	}
	if e.FeatureID != "" {
		// Only the selected feature is recompiled. Keep even hidden and legacy
		// snapshots byte-for-byte across every subsequent review transition.
		keys, _, err := s.manifest(live.Stable)
		if err != nil {
			return err
		}
		removed := false
		for i, k := range keys {
			if k.FeatureID == e.FeatureID {
				removed = true
				continue
			}
			e.Candidate = append(e.Candidate, live.Stable[i])
		}
		if !removed && len(q.Plans) == 0 {
			return ErrRelease
		}
	}
	for _, k := range q.Plans {
		if e.FeatureID != "" && k.FeatureID != e.FeatureID {
			if q.Action == "preview" {
				return ErrRelease
			}
			continue
		}
		if !slices.Contains(c.Features, k.FeatureID) {
			return errors.New("当前剪辑端不支持入口")
		}
		snap, err := s.Compile(Request{AppID: "cut", FeatureID: k.FeatureID, PlanID: k.PlanID, Client: c})
		if err != nil {
			return err
		}
		e.Candidate = append(e.Candidate, snap.Hash())
	}
	if q.Action != "preview" && !slices.Equal(last.Candidate, e.Candidate) {
		return errors.New("草稿已变化，请撤回灰度并重新预览")
	}
	if err = s.validateManifest("cut", e.Revision, e.Candidate); err != nil {
		return err
	}
	view, err := s.view(e.Tester, c, e.Revision, e.Candidate)
	if err != nil || view.Restricted {
		return errors.New("测试账号不存在、停用或无剪辑权限")
	}
	if q.Action == "pass" && !reg.PilotChecked(live.Revision, e.Tester, view.Version) {
		return errors.New("请先用测试账号在兼容剪辑端同步本次灰度，核对方案后再验收")
	}
	if q.Action == "full" {
		e.CanRestore = true
		e.Previous, e.PreviousLegacy = live.Stable, live.Legacy
		e.Stable, e.Legacy = e.Candidate, false
	}
	return reg.AppendRelease(e)
}
