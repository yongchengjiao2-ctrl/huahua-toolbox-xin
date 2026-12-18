package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/configdraft"
	"huahua-toolbox/core-engine/internal/membership"
)

// Project only historical pricing and routing identifiers. Never serialize the
// archived document, client input, prompts, endpoint paths or account material.
func cutPriceHistory(s configdraft.Service, o membership.CutOrder) map[string]any {
	t, ok := s.Prices.Members.CutTask(o.User, o.Task)
	var p configdraft.TaskPrice
	if !ok || fmt.Sprintf("%x", sha256.Sum256([]byte(t.PriceJSON))) != t.RequestDigest || json.Unmarshal([]byte(t.PriceJSON), &p) != nil || p.Input.Hash != o.Hash || p.Input.ProjectID != t.ProjectID || p.Input.ProjectRev != t.ProjectRev {
		return nil
	}
	snap, err := s.Load(o.Hash)
	if err != nil {
		return nil
	}
	d, err := snap.Internal()
	if err != nil || d.Feature.ID != o.Feature || d.Feature.AppID != "cut" || d.Workflow.Plan.ID != t.PlanID || len(p.Steps) == 0 || len(p.Steps) != len(d.Workflow.Steps) {
		return nil
	}
	lines := []any{}
	remaining := o.Price
	for i, q := range p.Steps {
		if t.RuntimeMode == "test" {
			q.Final = 0
		}
		step := d.Workflow.Steps[i]
		r := step.Primary.Route
		price, ok := d.Prices[r.ID]
		if !ok || q.ServiceID != r.ID || q.FeatureID != step.FeatureID || q.UserID != o.User || q.SchemeID != t.PlanID || q.AppID != "cut" || q.Final < 0 || q.Final > remaining {
			return nil
		}
		remaining -= q.Final
		if p.Retail != nil && p.Retail.Unit == "second" && len(p.Lines) > 0 {
			lines = append(lines, map[string]any{"step": step.ID, "feature": step.FeatureID, "model": r.Model, "route": r.ID, "channel": r.ChannelID, "voiceId": p.Lines[0].VoiceID, "category": p.Lines[0].Category, "rate": p.Retail.SecondMicros, "unit": "秒", "durationUs": t.Settlement.AudioUs, "quantity": t.Settlement.AudioUs, "held": t.Final, "final": t.Settlement.Charged, "released": t.Settlement.Released})
			continue
		}
		lines = append(lines, map[string]any{"step": step.ID, "feature": step.FeatureID, "skills": step.Skills, "model": r.Model, "route": r.ID, "channel": r.ChannelID, "rate": price.Rate, "unit": q.Unit, "quantity": q.Quantity, "final": q.Final, "ruleRevision": q.Revision})
	}
	if remaining != 0 {
		return nil
	}
	return map[string]any{"name": d.Feature.Name, "plan": d.Workflow.Plan, "revision": p.Revision, "steps": lines, "quoteId": t.QuoteID}
}

func registerCutOrders(mux *http.ServeMux, s configdraft.Service) {
	mux.HandleFunc(adminaccess.CutOrders, func(w http.ResponseWriter, r *http.Request) {
		if !requireAdmin(w, r) {
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != "GET" {
			writeErr(w, 405, "仅支持查询")
			return
		}
		q := r.URL.Query()
		uid, key := strings.TrimSpace(q.Get("userId")), strings.TrimSpace(q.Get("id"))
		page := 1
		if raw := q.Get("page"); raw != "" {
			v, err := strconv.Atoi(raw)
			if err != nil || v < 1 || v > 10000000 {
				writeErr(w, 400, "页码无效")
				return
			}
			page = v
		}
		if (uid == "" && key == "") || len(uid) > 256 || len(key) > 128 {
			writeErr(w, 400, "需要用户或准确编号")
			return
		}
		orders := s.Prices.Members.CutOrders(uid, key)
		if key == "" {
			var charged, returned int64
			for _, o := range orders {
				charged += o.Bill.Charged
				returned += o.Returned
			}
			start := min(len(orders), (page-1)*20)
			rows := orders[start:min(len(orders), start+20)]
			names := map[string]string{}
			for _, o := range rows {
				if _, seen := names[o.Hash]; seen {
					continue
				}
				if snap, err := s.Load(o.Hash); err == nil {
					if d, err := snap.Internal(); err == nil && d.Feature.ID == o.Feature {
						names[o.Hash] = d.Feature.Name
					}
				}
			}
			writeJSON(w, 200, map[string]any{"rows": rows, "names": names, "total": len(orders), "charged": charged, "returned": returned, "net": charged - returned})
			return
		}
		if len(orders) != 1 {
			writeErr(w, 404, "未找到对应的剪辑消费订单")
			return
		}
		o := orders[0]
		events, err := s.Prices.Registry.CutTimeline(o.Task, o.User)
		if err != nil {
			writeErr(w, 503, "读取时间线失败")
			return
		}
		attempts, err := s.Prices.Registry.CutAttempts(o.Task)
		if err != nil {
			writeErr(w, 503, "读取调用失败")
			return
		}
		calls := []any{}
		for _, a := range attempts {
			supplier := ""
			if u, err := url.Parse(a.Supplier); err == nil {
				supplier = u.Hostname()
			}
			calls = append(calls, map[string]any{"number": a.Number, "step": a.Step, "feature": a.Feature, "route": a.Route, "channel": a.Channel, "supplier": supplier, "model": a.Model, "reported": a.ReportedModel, "receipt": a.ProviderID, "status": a.Status, "http": a.HTTP, "start": a.Started, "end": a.Finished})
		}
		writeJSON(w, 200, map[string]any{"order": o, "snapshot": cutPriceHistory(s, o), "events": events, "calls": calls})
	})
}
