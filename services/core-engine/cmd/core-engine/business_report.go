package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/configdraft"
	"huahua-toolbox/core-engine/internal/cutgw"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/pricing"
)

// Match successful steps in execution order, including a successful backup.
// Missing or invalid step prices stay at order level.
func reportStepCharges(p pricing.Service, t membership.CutTaskBinding, calls []catalog.Attempt) map[int]int64 {
	if t.Settlement.Charged <= 0 {
		return nil
	}
	binding, ok := p.Members.CutTask(t.UserID, t.TaskID)
	var price configdraft.TaskPrice
	if !ok || fmt.Sprintf("%x", sha256.Sum256([]byte(binding.PriceJSON))) != t.RequestDigest || json.Unmarshal([]byte(binding.PriceJSON), &price) != nil || price.Input.Hash != t.ConfigHash {
		return nil
	}
	left := t.Settlement.Charged
	result := map[int]int64{}
	for _, a := range calls {
		if a.Status != "success" {
			continue
		}
		if len(result) >= len(price.Steps) {
			return nil
		}
		q := price.Steps[len(result)]
		if price.Retail != nil {
			return nil
		}
		if q.AppID != "cut" || q.UserID != t.UserID || q.FeatureID != a.Feature || q.SchemeID != t.PlanID || q.Final < 0 || q.Final > left {
			return nil
		}
		result[a.Number] = q.Final
		left -= q.Final
	}
	if len(result) != len(price.Steps) || left != 0 {
		return nil
	}
	return result
}

// Each physical attempt has its own reconciliation key. A retry can cost
// money even when no points were settled. Show order points only once.
func reportAttempts(p pricing.Service) ([]json.RawMessage, error) {
	var rows []json.RawMessage
	for _, t := range p.Members.CutBindings() {
		calls, err := p.Registry.CutAttempts(t.TaskID)
		if err != nil {
			return nil, err
		}
		charges := reportStepCharges(p, t, calls)
		for i, a := range calls {
			state := "pending"
			var charged int64
			if t.Settlement.LedgerID != "" && a.Finished != nil {
				state = "uncharged"
				if t.Settlement.Charged > 0 && a.Status == "success" {
					state = "charged"
					if charges != nil {
						charged = charges[a.Number]
					} else if i == len(calls)-1 {
						charged = t.Settlement.Charged
					}
				} else if t.Settlement.Released > 0 {
					state = "refunded"
				}
			}
			row, err := json.Marshal(map[string]any{
				"receiptId": fmt.Sprintf("task:%s:%d", t.TaskID, a.Number), "reservationId": t.ReservationID, "taskId": t.TaskID,
				"time": a.Started, "product": "cut", "userId": t.UserID, "model": a.Model, "channelId": a.Channel, "route": a.Route, "capability": a.Feature,
				"testAccess": t.RuntimeMode == "test", "runtimeRev": t.RuntimeRev, "stepPriced": charges != nil, "billingStatus": state, "attempted": true, "success": a.Status == "success", "micros": charged, "points": float64(charged) / float64(membership.MicrocreditScale),
			})
			if err != nil {
				return nil, err
			}
			rows = append(rows, row)
		}
	}
	return rows, nil
}

type businessRow struct {
	TestAccess bool  `json:"testAccess,omitempty"`
	RuntimeRev int64 `json:"runtimeRev,omitempty"`
	membership.ReportEntry
	Model, Receipt, Channel, Task, Status, ExtraReservation string
	CostFen, IncomeFen                                      *int64
}
type businessSummary struct {
	ReceivedFen, RefundFen, GiftFen, GiftMicros, Charged, Returned, NetMicros int64
	Available, Frozen                                                         int64
	WalletIncluded                                                            bool
	Calls, Issues, MissingCost, MissingIncome                                 int
	KnownIncomeFen, KnownCostFen                                              int64
	IncomeFen, CostFen, GrossFen                                              *int64
	Rows                                                                      []businessRow
	Total, Page                                                               int
	// Days is only present with groupBy=day; older callers see the same JSON.
	Days []businessDay `json:",omitempty"`
}

// businessDay is one Beijing calendar day of the same totals, computed by the
// unchanged businessReport over [day, day+1). Read-only, no new accounting.
type businessDay struct {
	Day                                       string
	ReceivedFen, RefundFen, Charged, Returned int64
	Calls                                     int
	IncomeFen, CostFen, GrossFen              *int64
}

const maxReportDays = 366

func businessDays(f businessFilter, entries []membership.ReportEntry, calls []cutgw.ReportCall) []businessDay {
	days := []businessDay{}
	for d := f.start; d.Before(f.end) && len(days) < maxReportDays; d = d.AddDate(0, 0, 1) {
		one := f
		one.start, one.end, one.page = d, d.AddDate(0, 0, 1), 1
		s := businessReport(one, entries, calls)
		days = append(days, businessDay{Day: d.Format(time.DateOnly), ReceivedFen: s.ReceivedFen, RefundFen: s.RefundFen, Charged: s.Charged, Returned: s.Returned, Calls: s.Calls, IncomeFen: s.IncomeFen, CostFen: s.CostFen, GrossFen: s.GrossFen})
	}
	return days
}

type businessFilter struct {
	start, end       time.Time
	user, app, model string
	page             int
}

func businessReport(f businessFilter, entries []membership.ReportEntry, calls []cutgw.ReportCall) businessSummary {
	out := businessSummary{Page: f.page, WalletIncluded: f.app == "" && f.model == "", Rows: []businessRow{}}
	type key struct{ uid, id string }
	type origin struct{ app, model, task string }
	sources := map[key]origin{}
	splits := map[key]map[string]int64{}
	refunds := map[key]time.Time{}
	for _, l := range entries {
		k := key{l.User, l.Reservation}
		if l.Returned > 0 && l.At.After(refunds[k]) {
			refunds[k] = l.At
		}
	}
	add := func(r businessRow) {
		if f.user != "" && r.User != f.user || f.app != "" && r.App != f.app || f.model != "" && r.Model != f.model {
			return
		}
		if r.Kind != "balance" && (r.At.Before(f.start) || !r.At.Before(f.end)) {
			return
		}
		if r.Kind == "call" {
			out.Calls++
			if r.CostFen == nil {
				out.MissingCost++
			} else {
				out.KnownCostFen += *r.CostFen
			}
			if r.IncomeFen == nil {
				out.MissingIncome++
			} else {
				out.KnownIncomeFen += *r.IncomeFen
			}
		} else if r.Charged > 0 && r.Model == "" {
			out.MissingCost++
			out.MissingIncome++
			r.Issue = "未关联调用，成本及收入未知"
		}
		if r.Issue != "" {
			out.Issues++
		}
		out.ReceivedFen += r.ReceivedFen
		out.RefundFen += r.RefundFen
		out.GiftFen += r.GiftFen
		out.GiftMicros += r.GiftMicros
		out.Charged += r.Charged
		out.Returned += r.Returned
		out.Available += r.Available
		out.Frozen += r.Frozen
		out.Rows = append(out.Rows, r)
	}
	for _, c := range calls {
		r := businessRow{TestAccess: c.TestAccess, RuntimeRev: c.RuntimeRev, ReportEntry: membership.ReportEntry{Kind: "call", At: c.Time, User: c.UserID, Team: c.TeamID, App: c.Product, Reservation: c.ReservationID}, Model: c.Model, Receipt: c.ReceiptID, Channel: c.ChannelID, Task: c.TaskID, ExtraReservation: c.ExtraReservationID, Status: c.BillingStatus, CostFen: c.Cost, IncomeFen: c.Net}
		if r.Model == "" {
			r.Model = "未知"
		}
		for _, id := range []string{c.ReservationID, c.ExtraReservationID} {
			if id == "" {
				continue
			}
			k := key{c.UserID, id}
			if refunds[k].After(c.Checked) && r.IncomeFen != nil {
				r.IncomeFen = nil
				r.Issue = "退分后需复核净实收"
			}
			if c.TaskID != "" && !c.Success {
				continue
			}
			if c.TaskID != "" && c.StepPriced {
				if splits[k] == nil {
					splits[k] = map[string]int64{}
				}
				splits[k][r.Model] += c.Micros
			}
			model := r.Model
			if old, ok := sources[k]; ok && old.model != model {
				model = "多模型"
			}
			sources[k] = origin{c.Product, model, c.TaskID}
		}
		add(r)
	}
	for _, l := range entries {
		r := businessRow{ReportEntry: l}
		if src, ok := sources[key{l.User, l.Reservation}]; ok {
			if r.App == "" || r.App == "toolbox" && src.app == "canvas" {
				r.App = src.app
			}
			if r.App == src.app {
				r.Model, r.Task = src.model, src.task
				if byModel := splits[key{l.User, l.Reservation}]; len(byModel) > 1 && l.Charged > 0 {
					var total int64
					for _, n := range byModel {
						total += n
					}
					if total == l.Charged {
						for model, n := range byModel {
							part := r
							part.Model, part.Charged = model, n
							add(part)
						}
						continue
					}
				}
			} else {
				r.Issue = "应用归属冲突"
			}
		}
		add(r)
	}
	out.NetMicros = out.Charged - out.Returned
	if out.MissingCost == 0 {
		v := out.KnownCostFen
		out.CostFen = &v
	}
	if out.MissingIncome == 0 {
		v := out.KnownIncomeFen
		out.IncomeFen = &v
	}
	if out.MissingCost == 0 && out.MissingIncome == 0 {
		v := out.KnownIncomeFen - out.KnownCostFen
		out.GrossFen = &v
	}
	sort.Slice(out.Rows, func(i, j int) bool {
		a, b := out.Rows[i], out.Rows[j]
		if !a.At.Equal(b.At) {
			return a.At.After(b.At)
		}
		return a.Ledger+a.Receipt+a.Order+a.User+a.Team+a.Model > b.Ledger+b.Receipt+b.Order+b.User+b.Team+b.Model
	})
	out.Total = len(out.Rows)
	start := min((f.page-1)*50, out.Total)
	out.Rows = out.Rows[start:min(start+50, out.Total)]
	return out
}

func registerBusinessReport(mux *http.ServeMux, p pricing.Service) {
	p.Gateway.TaskRows = func() ([]json.RawMessage, error) { return reportAttempts(p) }
	mux.HandleFunc(adminaccess.BusinessReport, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !requireAdmin(w, r) {
			return
		}
		if r.Method != "GET" {
			writeErr(w, 405, "仅支持查询")
			return
		}
		q := r.URL.Query()
		zone := time.FixedZone("CST", 8*3600)
		start, e1 := time.ParseInLocation(time.DateOnly, q.Get("from"), zone)
		end, e2 := time.ParseInLocation(time.DateOnly, q.Get("to"), zone)
		page := 1
		if q.Get("page") != "" {
			page, _ = strconv.Atoi(q.Get("page"))
		}
		if e1 != nil || e2 != nil || end.Before(start) || page < 1 || page > 10000000 {
			writeErr(w, 400, "请核对起止日期与页码")
			return
		}
		f := businessFilter{start, end.AddDate(0, 0, 1), strings.TrimSpace(q.Get("userId")), strings.TrimSpace(q.Get("appId")), strings.TrimSpace(q.Get("model")), page}
		calls, err := p.Gateway.ReportCalls()
		if err != nil {
			writeErr(w, 503, "调用或核账记录不可用，已停止汇总")
			return
		}
		if q.Get("view") == "ledger" || q.Get("format") == "csv" {
			serveLedger(w, r, p, f, calls)
			return
		}
		group := q.Get("groupBy")
		if group != "" && (group != "day" || end.Sub(start) >= maxReportDays*24*time.Hour) {
			writeErr(w, 400, "groupBy 仅支持 day，且最多 366 天")
			return
		}
		entries := p.Members.ReportEntries(f.user)
		out := businessReport(f, entries, calls)
		if group == "day" {
			out.Days = businessDays(f, entries, calls)
		}
		writeJSON(w, 200, out)
	})
}
