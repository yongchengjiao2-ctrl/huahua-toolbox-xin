package main

import (
	"encoding/csv"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutgw"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/pricing"
)

type financeDetail struct {
	TestAccess bool  `json:"testAccess,omitempty"`
	RuntimeRev int64 `json:"runtimeRev,omitempty"`
	membership.ReportEntry
	Account, Name, Feature, Skill, Task, Result string
	Models                                      []string
	StartMs, EndMs, ElapsedMs                   int64
	Done, Total                                 int
	CostFen, ProfitFen                          *int64
}

type ledgerSummary struct {
	LifetimeReceivedFen, LifetimeRefundFen, LifetimeNetMicros                            int64
	Rows                                                                                 []financeDetail
	Total, Page                                                                          int
	ReceivedFen, RefundFen, PaidMicros, GiftMicros, Charged, Returned, Available, Frozen int64
}

// Only the terminal posting carries task economics. Retries, including failed
// ones, contribute their cost once. A later reversal invalidates stale net cash.
func (d *financeDetail) joinCalls(calls []cutgw.ReportCall, refund time.Time) {
	var cost, net int64
	known, checked := len(calls) > 0, true
	for _, c := range calls {
		if c.Model != "" && !slices.Contains(d.Models, c.Model) {
			d.Models = append(d.Models, c.Model)
		}
		if c.Cost == nil {
			known = false
		} else {
			cost += *c.Cost
		}
		if c.Net == nil || refund.After(c.Checked) {
			checked = false
		} else {
			net += *c.Net
		}
	}
	if known && (d.Kind == "settle" || d.Kind == "team_settle" || d.Kind == "refund" || d.Kind == "team_refund") {
		d.CostFen = &cost
		if checked {
			profit := net - cost
			d.ProfitFen = &profit
		}
	}
}

func serveLedger(w http.ResponseWriter, r *http.Request, p pricing.Service, f businessFilter, calls []cutgw.ReportCall) {
	q := r.URL.Query()
	events, err := p.Registry.LatestCutEvents()
	if err != nil {
		writeErr(w, 503, "任务进度不可用")
		return
	}
	progress := map[string]catalog.CutEvent{}
	for _, e := range events {
		progress[e.Task] = e
	}
	type key struct{ uid, res string }
	tasks := map[key]membership.CutTaskBinding{}
	for _, t := range p.Members.CutBindings() {
		tasks[key{t.UserID, t.ReservationID}] = t
	}
	refs := map[key][]cutgw.ReportCall{}
	for _, c := range calls {
		if c.ReservationID != "" {
			k := key{c.UserID, c.ReservationID}
			refs[k] = append(refs[k], c)
		}
	}
	entries := p.Members.LedgerEntries(f.user)
	sounds := map[string]string{}
	if p.SoundFeatures != nil {
		sounds = p.SoundFeatures()
	}
	refunds := map[key]time.Time{}
	for _, l := range entries {
		k := key{l.User, l.Reservation}
		if l.Returned > 0 && l.At.After(refunds[k]) {
			refunds[k] = l.At
		}
	}
	type identity struct {
		account, name string
		match         bool
	}
	users := map[string]identity{}
	search := strings.ToLower(strings.TrimSpace(q.Get("search")))
	result := ledgerSummary{Rows: []financeDetail{}, Page: f.page}
	for _, l := range entries {
		u, ok := users[l.User]
		if !ok {
			if a, found := p.Users.FindUser(l.User); found && a.ID == l.User {
				u.account, u.name = a.Username, a.DisplayName
				u.match = search != "" && a.Phone == search
			}
			u.match = u.match || strings.Contains(strings.ToLower(l.User+" "+u.account+" "+u.name), search)
			users[l.User] = u
		}
		if !u.match {
			continue
		}
		if l.Kind == "balance" {
			if f.app == "" && f.model == "" && q.Get("featureId") == "" && q.Get("skillId") == "" {
				result.Available += l.Available
				result.Frozen += l.Frozen
			}
			continue
		}

		d := financeDetail{ReportEntry: l, Account: u.account, Name: u.name}
		k := key{l.User, l.Reservation}
		if t, ok := tasks[k]; ok {
			d.TestAccess, d.RuntimeRev = t.RuntimeMode == "test", t.RuntimeRev
			d.Feature, d.Skill, d.Task = t.FeatureID, t.PlanID, t.TaskID
			e := progress[t.TaskID]
			d.StartMs, d.ElapsedMs, d.Done, d.Total, d.Result = e.Started, e.Elapsed, e.Done, e.Total, e.State
			if t.Settlement.LedgerID != "" {
				d.EndMs = t.Settlement.At.UnixMilli()
				if d.StartMs > 0 {
					d.EndMs = d.StartMs + d.ElapsedMs
				}
				d.Result = t.Settlement.Outcome
			}
		}
		if d.Feature == "" {
			d.Feature = sounds[l.Reservation]
		}
		d.joinCalls(refs[k], refunds[k])
		if f.app != "" && d.App != f.app || f.model != "" && !slices.Contains(d.Models, f.model) || q.Get("featureId") != "" && q.Get("featureId") != d.Feature || q.Get("skillId") != "" && q.Get("skillId") != d.Skill {
			continue
		}
		result.LifetimeReceivedFen += d.ReceivedFen
		result.LifetimeRefundFen += d.RefundFen
		result.LifetimeNetMicros += d.Charged - d.Returned
		if l.At.Before(f.start) || !l.At.Before(f.end) {
			continue
		}
		result.ReceivedFen += d.ReceivedFen
		result.RefundFen += d.RefundFen
		result.PaidMicros += d.PaidMicros
		result.GiftMicros += d.GiftMicros
		result.Charged += d.Charged
		result.Returned += d.Returned
		result.Rows = append(result.Rows, d)
	}
	sort.Slice(result.Rows, func(i, j int) bool {
		a, b := result.Rows[i], result.Rows[j]
		if a.At.Equal(b.At) {
			return a.Ledger > b.Ledger
		}
		return a.At.After(b.At)
	})
	result.Total = len(result.Rows)
	if q.Get("format") == "csv" {
		ledgerCSV(w, result.Rows)
		return
	}
	start := min((f.page-1)*50, result.Total)
	result.Rows = result.Rows[start:min(start+50, result.Total)]
	writeJSON(w, 200, result)
}

func ledgerCSV(w http.ResponseWriter, rows []financeDetail) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="ledger.csv"`)
	w.Write([]byte{0xef, 0xbb, 0xbf})
	out := csv.NewWriter(w)
	defer out.Flush()
	out.Write(strings.Split("时间,用户ID,账号,昵称,应用,功能,Skill,模型,任务,开始毫秒,结束毫秒,耗时毫秒,已完成,总步骤,结果,类型,流水,原流水,订单,冻结单,可用前微积分,可用后微积分,冻结前微积分,冻结后微积分,消费微积分,退分微积分,解冻返还微积分,实收分,退款分,付费微积分,赠送微积分,成本分,利润分,管理员,备注,异常", ","))
	n := func(v int64) string { return strconv.FormatInt(v, 10) }
	optional := func(v *int64) string {
		if v == nil {
			return ""
		}
		return n(*v)
	}
	safe := func(v string) string {
		if s := strings.TrimSpace(v); s != "" && strings.ContainsAny(s[:1], "=+-@") {
			return "'" + v
		}
		return v
	}
	for _, d := range rows {
		row := []string{d.At.Format(time.RFC3339Nano), safe(d.User), safe(d.Account), safe(d.Name), safe(d.App), safe(d.Feature), safe(d.Skill), safe(strings.Join(d.Models, "|")), safe(d.Task), n(d.StartMs), n(d.EndMs), n(d.ElapsedMs), strconv.Itoa(d.Done), strconv.Itoa(d.Total), safe(d.Result), safe(d.Kind), safe(d.Ledger), safe(d.Source), safe(d.Order), safe(d.Reservation), n(d.BeforeMicros), n(d.AfterMicros), n(d.FrozenBefore), n(d.FrozenAfter), n(d.Charged), n(d.Returned), n(d.ReleasedMicros), n(d.ReceivedFen), n(d.RefundFen), n(d.PaidMicros), n(d.GiftMicros), optional(d.CostFen), optional(d.ProfitFen), safe(d.Operator), safe(d.Remark), safe(d.Issue)}
		if out.Write(row) != nil {
			return
		}
	}
}
