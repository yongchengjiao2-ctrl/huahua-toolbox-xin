package cutgw

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"sort"
	"time"
)

func (g *Gateway) logUsage(c *charge) error {
	rt := c.rt
	payer := "none"
	if c.id != "" {
		payer = "personal"
		if c.team != "" {
			payer = "team"
		}
	}
	row := map[string]any{
		"receiptId": c.receipt, "reservationId": c.id, "extraReservationId": c.extraID,
		"time": time.Now().UTC().Format(time.RFC3339Nano), "route": rt.ID, "userId": c.uid, "teamId": c.team, "payer": payer,
		"channelId": rt.ChannelID, "product": "cut", "capability": rt.Capability, "model": rt.Model, "provider": rt.Provider,
		"unit": rt.Unit, "units": c.units, "unitPrice": rt.Price, "points": points(c.paid), "micros": c.paid, "reservedMicros": c.reserved,
		"billingStatus": c.billing, "status": c.status, "success": c.success, "attempted": c.attempted, "simulated": g.opt.Preview,
	}
	g.usageMu.Lock()
	defer g.usageMu.Unlock()
	f, err := os.OpenFile(g.usageFile(), os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0600)
	if err != nil {
		return err
	}
	err = json.NewEncoder(f).Encode(row)
	return errors.Join(err, f.Close())
}

type timedUsage struct {
	when time.Time
	data json.RawMessage
}

// JSONL calls and SQLite jobs have independent append orders. Merge before
// applying the administrator's recent-usage limit.
func newestUsage(records []timedUsage) []json.RawMessage {
	sort.SliceStable(records, func(i, j int) bool { return records[i].when.After(records[j].when) })
	rows := make([]json.RawMessage, len(records))
	for i, record := range records {
		rows[i] = record.data
	}
	return rows
}

func (g *Gateway) allUsage() []json.RawMessage {
	var records []timedUsage
	err := g.scanUsage(func(row []byte) {
		var h struct{ Time time.Time }
		_ = json.Unmarshal(row, &h)
		records = append(records, timedUsage{h.Time, bytes.Clone(row)})
	})
	if err != nil {
		log.Printf("cutgw: incomplete usage: %v", err)
	}
	return newestUsage(records)
}

func (g *Gateway) scanUsage(fn func([]byte)) error {
	if err := g.scanChatUsage(fn); err != nil {
		return err
	}
	return g.scanSFXUsage(fn)
}
func (g *Gateway) scanChatUsage(fn func([]byte)) error {
	g.usageMu.Lock()
	f, err := os.Open(g.usageFile())
	var size int64
	if err == nil {
		defer f.Close()
		st, e := f.Stat()
		if e != nil {
			g.usageMu.Unlock()
			return e
		}
		size = st.Size()
	}
	g.usageMu.Unlock()
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	sc := bufio.NewScanner(io.NewSectionReader(f, 0, size))
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		if !json.Valid(sc.Bytes()) {
			return errors.New("invalid usage record")
		}
		fn(sc.Bytes())
	}
	return sc.Err()
}

func (g *Gateway) usage() []json.RawMessage {
	rows := g.allUsage()
	if len(rows) > 200 {
		rows = rows[:200]
	}
	return rows
}

// Only explicitly public fields may cross the customer boundary.
func (g *Gateway) receipts(w http.ResponseWriter, uid string) {
	w.Header().Set("Cache-Control", "private, no-store")
	var records []timedUsage
	collect := func(line []byte) {
		var owner struct {
			UserID        string
			Time          time.Time
			BillingStatus string
		}
		if json.Unmarshal(line, &owner) != nil || owner.UserID != uid {
			return
		}
		var raw map[string]json.RawMessage
		if json.Unmarshal(line, &raw) != nil {
			return
		}
		row := map[string]json.RawMessage{}
		for _, key := range []string{"payer", "receiptId", "time", "product", "capability", "points", "micros", "reservedMicros", "route", "unit", "units", "billingStatus", "status", "success", "attempted", "simulated", "byok", "skillName", "projectId", "projectName"} {
			if v, exists := raw[key]; exists {
				row[key] = v
			}
		}
		if row["payer"] == nil {
			row["payer"], _ = json.Marshal("unknown")
		}
		if row["status"] == nil {
			row["status"], _ = json.Marshal(map[string]string{"pending": "待核对", "charged": "已结算", "uncharged": "未扣费", "refunded": "已退款"}[owner.BillingStatus])
		}
		b, _ := json.Marshal(row)
		records = append(records, timedUsage{owner.Time, b})
	}
	if err := g.scanUsage(collect); err != nil {
		apiError(w, 500, "receipts_error", "回执读取失败，请稍后核对")
		return
	}
	if g.CanvasRows != nil {
		for _, line := range g.CanvasRows() {
			collect(line)
		}
	}
	if g.UserTasks != nil {
		for _, line := range g.UserTasks(uid) {
			collect(line)
		}
	}
	writeJSON(w, 200, map[string]any{"items": newestUsage(records)})
}
