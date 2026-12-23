package configdraft

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutgw"
	"huahua-toolbox/core-engine/internal/membership"
)

const agentFeature = "cut.agent"

// ErrNoTask covers unknown, finished and already delivered tasks alike.
var ErrNoTask = errors.New("任务已经结束，不能中止")

// AgentUsage describes provider work, not user charges. Cost is in millionths
// of CNY and only covers calls whose cost price is known; Unpriced counts the
// others and must be shown next to the amount.
type AgentUsage struct {
	Tasks       int   `json:"tasks"`
	Applied     int   `json:"applied"`
	Running     int   `json:"running"`
	Calls       int   `json:"calls"`
	Images      int   `json:"images"`
	CostMicros  int64 `json:"costMicros"`
	Unpriced    int   `json:"unpricedCalls"`
	WastedTasks int   `json:"unpaidTasks"`
	WastedCost  int64 `json:"unpaidCostMicros"`
}

type AgentTask struct {
	Task      string    `json:"taskId"`
	Skill     string    `json:"skillId"`
	User      string    `json:"userId,omitempty"`
	State     string    `json:"state"`
	Phase     string    `json:"phase,omitempty"`
	Error     string    `json:"error,omitempty"`
	Test      bool      `json:"testAccess,omitempty"`
	Confirmed time.Time `json:"confirmedAt"`
	Held      int64     `json:"heldMicros"`
	Charged   int64     `json:"chargedMicros"`
	Released  int64     `json:"releasedMicros"`
	Calls     int       `json:"calls"`
	Images    int       `json:"images"`
	Cost      int64     `json:"costMicros"`
	Unpriced  int       `json:"unpricedCalls"`
	Stoppable bool      `json:"stoppable"`
}

type AgentAPI struct {
	Label string `json:"label"`
	Path  string `json:"path"`
}

type AgentSkill struct {
	cutgw.AgentDraft
	APIs []AgentAPI `json:"apis"`
	// Status is one of draft, pilot, published, changed.
	Status string `json:"status"`
	// Issue is the reason the saved draft cannot be compiled yet.
	Issue     string     `json:"issue,omitempty"`
	Selected  bool       `json:"selected"`
	Published int64      `json:"publishedVersion,omitempty"`
	Usage     AgentUsage `json:"usage"`
}

func stoppable(state string) bool {
	return state == "confirmed" || state == "queued" || state == "running"
}

// AgentSkills joins the working copy, the live release and stored attempts.
// It archives nothing and never contacts a provider.
func (s Service) AgentSkills(ctx context.Context, client Client) ([]AgentSkill, []AgentTask, error) {
	drafts, err := s.Prices.Gateway.AgentDrafts()
	if err != nil {
		return nil, nil, err
	}
	selected, err := s.Prices.Gateway.SelectedPlans(agentFeature)
	if err != nil {
		return nil, nil, err
	}
	live, err := s.Prices.Registry.ReleaseState()
	if err != nil {
		return nil, nil, err
	}
	stable, versions, err := s.agentHashes(live.Stable)
	if err != nil {
		return nil, nil, err
	}
	pilot := map[string]string{}
	if live.Pilot() {
		if pilot, _, err = s.agentHashes(live.Candidate); err != nil {
			return nil, nil, err
		}
	}
	usage, tasks, err := s.agentUsage(ctx)
	if err != nil {
		return nil, nil, err
	}
	out := []AgentSkill{}
	for _, d := range drafts {
		v := AgentSkill{AgentDraft: d, Status: "draft", Selected: slices.Contains(selected, d.ID), Published: versions[d.ID], Usage: usage[d.ID]}
		v.APIs = []AgentAPI{{"对话接口（看图、工具调用）", "/chat/completions"}}
		if slices.Contains(d.Tools, "get_transcript") {
			v.APIs = append(v.APIs, AgentAPI{"云端识别接口（可选，默认在用户电脑上识别）", "/audio/transcriptions"})
		}
		if slices.Contains(d.Tools, "make_sound") {
			v.APIs = append(v.APIs, AgentAPI{"音效接口（可选，火山方舟）", "/contents/generations"})
		}
		fresh := ""
		var saved Document
		if raw, err := s.build(Request{AppID: "cut", FeatureID: agentFeature, PlanID: d.ID, Client: client}); err != nil {
			v.Issue = err.Error()
			if !d.Bound {
				v.Issue = "还没有选模型"
			}
		} else {
			fresh = Snapshot{string(raw)}.Hash()
			if err := json.Unmarshal(raw, &saved); err != nil {
				return nil, nil, err
			}
		}
		if hash := stable[d.ID]; hash != "" {
			v.Status = "published"
			if !v.Selected || fresh == "" {
				v.Status = "changed"
			} else if hash != fresh {
				released, err := s.document(hash)
				if err != nil {
					return nil, nil, err
				}
				if !sameForClients(released, saved) {
					v.Status = "changed"
				}
			}
		}
		if hash := pilot[d.ID]; hash != "" && hash != stable[d.ID] {
			v.Status = "pilot"
		}
		out = append(out, v)
	}
	return out, tasks, nil
}

func (s Service) document(hash string) (Document, error) {
	snap, err := s.Load(hash)
	if err != nil {
		return Document{}, err
	}
	return snap.Internal()
}

// sameForClients ignores the channel revision. Entering a cost price or an
// unrelated model raises it without changing anything a release contains.
func sameForClients(a, b Document) bool {
	plain := func(d Document) map[string]string {
		m := fields(d)
		for k := range m {
			if strings.HasSuffix(k, "渠道版本") {
				delete(m, k)
			}
		}
		return m
	}
	return maps.Equal(plain(a), plain(b))
}

func (s Service) agentHashes(hashes []string) (map[string]string, map[string]int64, error) {
	out, versions := map[string]string{}, map[string]int64{}
	for _, hash := range hashes {
		d, err := s.document(hash)
		if err != nil {
			return nil, nil, err
		}
		if d.Feature.ID == agentFeature {
			out[d.Workflow.Plan.ID] = hash
			versions[d.Workflow.Plan.ID] = d.Workflow.Plan.Version
		}
	}
	return out, versions, nil
}

func (s Service) agentUsage(ctx context.Context) (map[string]AgentUsage, []AgentTask, error) {
	cost, err := s.Prices.Gateway.AttemptCosts()
	if err != nil {
		return nil, nil, err
	}
	events, err := s.Prices.Registry.LatestCutEvents()
	if err != nil {
		return nil, nil, err
	}
	progress := map[string]catalog.CutEvent{}
	for _, e := range events {
		progress[e.Task] = e
	}
	tasks := map[string]*AgentTask{}
	for _, t := range s.Prices.Members.CutBindings() {
		if t.FeatureID != agentFeature {
			continue
		}
		e := progress[t.TaskID]
		row := &AgentTask{Task: t.TaskID, Skill: t.PlanID, User: t.UserID, State: e.State, Phase: e.Phase, Error: e.Error, Test: t.RuntimeMode == "test",
			Confirmed: t.ConfirmedAt, Held: t.Final, Charged: t.Settlement.Charged, Released: t.Settlement.Released}
		if row.State == "" {
			row.State = "confirmed"
		}
		if t.Settlement.Outcome != "" {
			row.State = t.Settlement.Outcome
		}
		row.Stoppable = t.Settlement.LedgerID == "" && (stoppable(row.State) || row.State == "ready" && e.Turns > 0)
		tasks[t.TaskID] = row
	}
	err = s.Prices.Registry.WalkAttempts(ctx, func(task string, a catalog.Attempt) error {
		row := tasks[task]
		if row == nil || !a.Called() || cutgw.SimulatedSupplier(a.Supplier) {
			return nil
		}
		row.Calls++
		row.Images += a.Images
		if micros, ok := cost(task, a); ok {
			row.Cost += micros
		} else {
			row.Unpriced++
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	usage := map[string]AgentUsage{}
	list := []AgentTask{}
	for _, row := range tasks {
		list = append(list, *row)
		u := usage[row.Skill]
		if row.Stoppable {
			u.Running++
		}
		if row.Calls > 0 {
			u.Tasks++
			u.Calls += row.Calls
			u.Images += row.Images
			u.CostMicros += row.Cost
			u.Unpriced += row.Unpriced
			switch row.State {
			case "applied":
				u.Applied++
			case "failed", "cancelled", "timed_out", "expired", "interrupted":
				u.WastedTasks++
				u.WastedCost += row.Cost
			}
		}
		usage[row.Skill] = u
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Stoppable != list[j].Stoppable {
			return list[i].Stoppable
		}
		return list[i].Confirmed.After(list[j].Confirmed)
	})
	return usage, list, nil
}

// StopTask lets the operator end an unfinished task. It is the user's own
// cancellation path: the running request is aborted, then the existing
// reconciliation returns the hold. No wallet entry is written here.
func (s Service) StopTask(id string) (membership.CutTaskBinding, error) {
	for _, t := range s.Prices.Members.CutBindings() {
		if t.TaskID != id {
			continue
		}
		if err := s.Prices.Registry.StopCut(id, t.UserID, "站长中止了任务"); err != nil {
			if errors.Is(err, catalog.ErrConflict) {
				err = ErrNoTask
			}
			return t, err
		}
		err := s.ReconcileCut(t.UserID, id)
		t, _ = s.Prices.Members.CutTask(t.UserID, id)
		return t, err
	}
	return membership.CutTaskBinding{}, ErrNoTask
}
