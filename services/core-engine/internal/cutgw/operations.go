package cutgw

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Amounts are reconciled CNY fen, independent of points and provider price lists.
type reconciliation struct {
	ID    string `json:"receiptId"`
	Cost  int64  `json:"costFen"`
	Net   int64  `json:"netFen"`
	Ref   string `json:"reference"`
	Rev   int    `json:"rev"`
	Actor string `json:"actor,omitempty"`
	At    string `json:"at,omitempty"`
}

func (g *Gateway) operations(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	actor, admin, ok := g.user(r)
	if !ok || !admin {
		apiError(w, 403, "forbidden", "仅站长可查账")
		return
	}
	if r.Method != "GET" && r.Method != "PUT" {
		apiError(w, 405, "method", "请求方式无效")
		return
	}
	g.reportMu.Lock()
	defer g.reportMu.Unlock()
	path := filepath.Join(filepath.Dir(g.store.path), "reconciled.jsonl")
	fail := func() { apiError(w, 500, "ledger", "账本不可用，请勿按零收入结算") }
	cash := map[string]reconciliation{}
	f, err := os.Open(path)
	if err == nil {
		defer f.Close()
		d := json.NewDecoder(f)
		for {
			var v reconciliation
			err = d.Decode(&v)
			if err == io.EOF {
				break
			}
			if err != nil {
				fail()
				return
			}
			cash[v.ID] = v
		}
	} else if !os.IsNotExist(err) {
		fail()
		return
	}
	var input reconciliation
	if r.Method == "PUT" {
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		d.DisallowUnknownFields()
		input.Cost = -1
		input.Net = -1
		if d.Decode(&input) != nil || d.Decode(new(any)) != io.EOF || input.ID == "" || input.Cost < 0 || input.Net < 0 || input.Net > 1e9 || input.Cost > 1e9 || strings.TrimSpace(input.Ref) == "" || len(input.Ref) > 160 {
			apiError(w, 400, "invalid", "请提供有效凭据编号、成本及净实收（分）")
			return
		}
		if cash[input.ID].Rev != input.Rev {
			apiError(w, 409, "conflict", "对账记录已更新，请刷新")
			return
		}
	}
	now := time.Now().In(time.FixedZone("CST", 8*3600))
	date := r.URL.Query().Get("date")
	if date == "" {
		date = now.Format("2006-01-02")
	}
	if _, err := time.Parse("2006-01-02", date); err != nil {
		apiError(w, 400, "date", "日期无效")
		return
	}
	rows := []map[string]any{}
	seen := map[string]bool{}
	valid := false
	broken := false
	consume := func(raw []byte) {
		var h struct {
			Time      time.Time
			Simulated bool
		}
		if json.Unmarshal(raw, &h) != nil || h.Time.IsZero() {
			broken = true
			return
		}
		if h.Simulated {
			return
		}
		today := h.Time.In(now.Location()).Format("2006-01-02") == date
		recent := !h.Time.Before(now.Add(-24*time.Hour)) && !h.Time.After(now)
		if !today && !recent {
			return
		}
		var v map[string]any
		if json.Unmarshal(raw, &v) != nil {
			broken = true
			return
		}
		id, _ := v["receiptId"].(string)
		if id != "" {
			if seen[id] {
				broken = true
				return
			}
			seen[id] = true
		}
		if today && id != "" && id == input.ID && v["billingStatus"] != "pending" && (input.Net == 0 || v["billingStatus"] == "charged") {
			valid = true
		}
		delete(v, "reservationId")
		delete(v, "extraReservationId")
		if value, ok := cash[id]; ok {
			v["money"] = value
		}
		v["inDay"] = today
		v["recent"] = recent
		rows = append(rows, v)
	}
	if err = g.scanUsage(consume); err != nil {
		fail()
		return
	}
	if g.CanvasRows != nil {
		for _, raw := range g.CanvasRows() {
			consume(raw)
		}
	}
	if broken {
		fail()
		return
	}
	if r.Method == "PUT" {
		if !valid {
			apiError(w, 409, "unknown", "回执未确认或与实收冲突，未扣费与退款的净实收须为零")
			return
		}
		input.Rev++
		input.Actor = actor
		input.At = now.UTC().Format(time.RFC3339Nano)
		out, e := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
		if e != nil {
			fail()
			return
		}
		e = json.NewEncoder(out).Encode(input)
		if e == nil {
			e = out.Sync()
		}
		if out.Close() != nil || e != nil {
			fail()
			return
		}
		writeJSON(w, 200, input)
		return
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i]["time"].(string) > rows[j]["time"].(string) })
	writeJSON(w, 200, map[string]any{"items": rows, "date": date})
}
