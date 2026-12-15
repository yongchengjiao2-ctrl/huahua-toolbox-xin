package cutgw

import (
	"encoding/json"
	"net/http"
	"strings"
)

// Only a verified failure can be manually refunded. No endpoint can mark
// undelivered audio as settled or replay an uncertain supplier request.
func (g *Gateway) adminSFX(w http.ResponseWriter, r *http.Request, p string) {
	w.Header().Set("Cache-Control", "no-store")
	unavailable := func() { apiError(w, 503, "sfx", "对账队列不可用") }
	if g.initQueue() != nil {
		unavailable()
		return
	}
	if p == "/sfx/reconciliation" && r.Method == "GET" {
		rows, e := g.sfx.db.Query("SELECT id,phase FROM jobs WHERE phase IN ('unknown','poll','settle','refund') ORDER BY rowid LIMIT 200")
		if e != nil {
			unavailable()
			return
		}
		defer rows.Close()
		jobs := []map[string]string{}
		for rows.Next() {
			var id, phase string
			if rows.Scan(&id, &phase) != nil {
				unavailable()
				return
			}
			jobs = append(jobs, map[string]string{"jobId": id, "phase": phase})
		}
		if rows.Err() != nil {
			unavailable()
			return
		}
		rows.Close()
		for _, item := range jobs {
			j, e := g.readJob(item["jobId"])
			if e != nil {
				unavailable()
				return
			}
			item["providerId"] = j.ProviderID
			item["reservationId"] = j.Reservation
		}
		writeJSON(w, 200, map[string]any{"jobs": jobs})
		return
	}
	if r.Method == "POST" && strings.HasPrefix(p, "/sfx/confirm-failed/") {
		var a struct{ Evidence string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&a) != nil || strings.TrimSpace(a.Evidence) == "" {
			apiError(w, 400, "sfx", "需提供上游失败核实凭据编号")
			return
		}
		id := strings.TrimPrefix(p, "/sfx/confirm-failed/")
		conflict := func() { apiError(w, 409, "sfx", "任务正在处理或状态不允许退款") }
		if _, busy := g.sfx.active.LoadOrStore(id, true); busy {
			conflict()
			return
		}
		defer g.sfx.active.Delete(id)
		j, e := g.readJob(id)
		if e != nil || j.Phase != "unknown" && j.Phase != "poll" {
			conflict()
			return
		}
		j.Reviewer, _, _ = g.user(r)
		j.Evidence = a.Evidence
		if g.move(j, "refund") != nil {
			unavailable()
			return
		}
		if g.advance(id) != nil {
			writeJSON(w, 202, map[string]string{"phase": "refund"})
			return
		}
		writeJSON(w, 200, map[string]string{"phase": "failed"})
		return
	}
	apiError(w, 404, "sfx", "没有这个接口")
}
