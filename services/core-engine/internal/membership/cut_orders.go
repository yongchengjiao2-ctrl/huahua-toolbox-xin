package membership

import (
	"sort"
	"strings"
	"time"
)

type CutMovement struct {
	ID        string    `json:"id"`
	Type      string    `json:"type"`
	At        time.Time `json:"at"`
	Available int64     `json:"available"`
	Reserved  int64     `json:"reserved"`
	Source    string    `json:"source,omitempty"`
}
type CutOrder struct {
	RuntimeMode string        `json:"runtimeMode,omitempty"`
	RuntimeRev  int64         `json:"runtimeRev,omitempty"`
	ID          string        `json:"orderId"`
	Task        string        `json:"taskId"`
	User        string        `json:"userId"`
	Feature     string        `json:"featureId"`
	Hash        string        `json:"hash"`
	At          time.Time     `json:"at"`
	Price       int64         `json:"price"`
	Bill        CutSettlement `json:"bill"`
	Returned    int64         `json:"returned"`
	Movements   []CutMovement `json:"movements,omitempty"`
}

// The reservation is the immutable order number. Refunds reference the
// settlement ledger, never the task, a feature label or an approximate time.
func (e *Engine) CutOrders(uid, key string) []CutOrder {
	e.mu.Lock()
	orders := []CutOrder{}
	byReservation, bySettlement := map[string]int{}, map[string]int{}
	for _, t := range e.data.CutTasks {
		if uid != "" && uid != t.UserID {
			continue
		}
		if key != "" && key != t.TaskID && key != t.ReservationID && !strings.HasPrefix(key, "led_") {
			continue
		}
		i := len(orders)
		byReservation[t.ReservationID] = i
		if t.Settlement.LedgerID != "" {
			bySettlement[t.Settlement.LedgerID] = i
		}
		orders = append(orders, CutOrder{RuntimeMode: t.RuntimeMode, RuntimeRev: t.RuntimeRev, ID: t.ReservationID, Task: t.TaskID, User: t.UserID, Feature: t.FeatureID, Hash: t.ConfigHash, At: t.ConfirmedAt, Price: t.Final, Bill: t.Settlement})
	}
	for _, l := range e.data.Ledgers {
		i, ok := byReservation[l.ReferenceID]
		switch l.Type {
		case "points_refund":
			i, ok = bySettlement[l.ReversalRef]
		case "reserve", "settle", "refund":
		default:
			continue
		}
		if !ok || l.UserID != orders[i].User {
			continue
		}
		o := &orders[i]
		if l.Type == "points_refund" {
			o.Returned += l.DeltaMicros
		}
		if key != "" {
			o.Movements = append(o.Movements, CutMovement{l.ID, l.Type, l.CreatedAt, l.DeltaMicros, l.DeltaReservedMicros, l.ReversalRef})
		}
	}
	e.mu.Unlock()
	if key != "" {
		for _, o := range orders {
			if key == o.ID || key == o.Task {
				return []CutOrder{o}
			}
			for _, m := range o.Movements {
				if m.ID == key {
					return []CutOrder{o}
				}
			}
		}
		return []CutOrder{}
	}
	sort.Slice(orders, func(i, j int) bool {
		if orders[i].At.Equal(orders[j].At) {
			return orders[i].ID < orders[j].ID
		}
		return orders[i].At.After(orders[j].At)
	})
	return orders
}
