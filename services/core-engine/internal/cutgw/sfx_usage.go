package cutgw

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Snapshot public routing metadata only. Never copy prompts, audio or keys.
type sfxUsageSnapshot struct {
	Model, Channel, Provider string
	Price                    float64
	Preview, Attempted       bool
}

func (j *sfxJob) usageRecord() ([]byte, error) {
	payer := "personal"
	if j.PayerTeam != "" {
		payer = "team"
	}
	paid := int64(0)
	status, label := "refunded", "已退款"
	success := j.Phase == "ready"
	if success {
		paid = j.Due
		status, label = "charged", "已结算"
		if paid == 0 {
			status, label = "uncharged", "未扣费"
		}
	}
	return json.Marshal(map[string]any{
		"receiptId": j.ReceiptID, "taskId": j.ID, "reservationId": j.Reservation,
		"time": time.Now().UTC(), "userId": j.User, "teamId": j.PayerTeam, "payer": payer,
		"product": "cut", "route": j.Input.ServiceID, "capability": "sfx", "mode": j.Input.Mode,
		"model": j.Usage.Model, "channelId": j.Usage.Channel, "provider": j.Usage.Provider,
		"unit": UnitMinute, "units": float64(j.DurationMs) / 60000, "unitPrice": j.Usage.Price,
		"points": points(paid), "micros": paid, "reservedMicros": j.Reserved,
		"billingStatus": status, "status": label, "success": success, "attempted": j.Usage.Attempted,
		"simulated": j.Mock || j.Usage.Preview,
	})
}

// Terminal receipts share the SQLite transaction with the job transition.
// Queue recovery can retry a settlement without appending a second receipt.
func (g *Gateway) scanSFXUsage(fn func([]byte)) error {
	if _, err := os.Stat(filepath.Join(filepath.Dir(g.store.path), "sfx.sqlite")); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	if err := g.initQueue(); err != nil {
		return err
	}
	rows, err := g.sfx.db.Query("SELECT job,payload FROM sfx_usage ORDER BY rowid")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, data string
		if err = rows.Scan(&id, &data); err != nil {
			return err
		}
		raw, err := g.store.open(data)
		var row struct{ ReceiptID string }
		if err != nil || !strings.HasPrefix(data, "enc:") || json.Unmarshal([]byte(raw), &row) != nil || row.ReceiptID != "sfx:"+id {
			return errors.New("invalid SFX receipt")
		}
		fn([]byte(raw))
	}
	return rows.Err()
}
