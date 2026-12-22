package cutgw

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"
)

func readMoney(path string) (map[string]reconciliation, error) {
	out := map[string]reconciliation{}
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	d := json.NewDecoder(f)
	for {
		v := reconciliation{Cost: -1, Net: -1}
		err = d.Decode(&v)
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		if v.ID == "" || v.Cost < 0 || v.Net < 0 || v.Rev <= out[v.ID].Rev {
			return nil, errors.New("invalid reconciliation")
		}
		out[v.ID] = v
	}
}

type ReportCall struct {
	TestAccess                                                                                                     bool
	RuntimeRev                                                                                                     int64
	StepPriced                                                                                                     bool
	Micros                                                                                                         int64
	Time                                                                                                           time.Time
	ReceiptID, ReservationID, ExtraReservationID, TaskID, UserID, TeamID, Product, Model, ChannelID, BillingStatus string
	Attempted                                                                                                      *bool
	Simulated, Success                                                                                             bool
	Cost, Net                                                                                                      *int64    `json:"-"`
	Checked                                                                                                        time.Time `json:"-"`
}

// ReportCalls reads the full ledger, including archived dates. Never infer an
// actual cost from route list prices, points, or a missing reconciliation.
func (g *Gateway) ReportCalls() ([]ReportCall, error) {
	g.reportMu.Lock()
	defer g.reportMu.Unlock()
	cash, err := readMoney(filepath.Join(filepath.Dir(g.store.path), "reconciled.jsonl"))
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	rows := []ReportCall{}
	invalid := false
	add := func(raw []byte) {
		var v ReportCall
		if json.Unmarshal(raw, &v) != nil || v.Time.IsZero() {
			invalid = true
			return
		}
		if v.Simulated {
			return
		}
		if v.ReceiptID != "" {
			if seen[v.ReceiptID] {
				invalid = true
				return
			}
			seen[v.ReceiptID] = true
		}
		if m, ok := cash[v.ReceiptID]; ok {
			v.Cost, v.Net = &m.Cost, &m.Net
			v.Checked, _ = time.Parse(time.RFC3339Nano, m.At)
		} else if v.Attempted != nil && !*v.Attempted && v.BillingStatus == "uncharged" {
			return
		}
		if v.TestAccess {
			v.Net = new(int64)
		}
		rows = append(rows, v)
	}
	if err = g.scanUsage(add); err != nil {
		return nil, err
	}
	if g.CanvasRows != nil {
		for _, b := range g.CanvasRows() {
			add(b)
		}
	}
	if g.TaskRows != nil {
		tasks, err := g.TaskRows()
		if err != nil {
			return nil, err
		}
		for _, b := range tasks {
			add(b)
		}
	}
	if invalid {
		return nil, errors.New("invalid usage")
	}
	return rows, nil
}
