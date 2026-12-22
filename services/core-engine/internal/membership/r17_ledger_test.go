package membership

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestR17HundredPoints(t *testing.T) {
	dir := t.TempDir()
	e := reviewEngine(t, dir)
	pts := int64(100)
	if _, err := e.UpdateCatalogConfig(CatalogUpdateInput{WelcomePoints: &pts}, "fixture"); err != nil {
		t.Fatal(err)
	}
	const uid = "r17"
	const scale = MicrocreditScale
	if v := e.EnsureUserAccount(uid, "fixture"); v.TotalAvailableMicros() != 100*scale {
		t.Fatal(v.TotalAvailableMicros())
	}
	var used int64
	for i, n := range []int64{10, 10, 30, 30, 20, 5, 15} {
		id := strconv.Itoa(i)
		outcome := "applied"
		if i == 0 {
			outcome = "failed"
		} else if i == 1 {
			outcome = "cancelled"
		} else {
			used += n
		}
		task, err := e.ConfirmCut(uid, id, id, id, n*scale, func(PricingAccount, time.Time) (CutTaskBinding, error) {
			return CutTaskBinding{FeatureID: []string{"cut.title", "cut.title", "cut.copywrite", "cut.copywrite", "cut.sfx.text", "cut.agent", "cut.music"}[i], PlanID: "stub" + id, ConfigHash: "mock", RequestDigest: id, PriceJSON: "{}", Final: n * scale}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if _, err = e.FinalizeCut(uid, task.TaskID, outcome); err != nil {
				t.Fatal(err)
			}
		}
		if v := e.EnsureUserAccount(uid, "fixture"); v.TotalAvailableMicros() != (100-used)*scale || v.ReservedMicros != 0 {
			t.Fatal(i, v.TotalAvailableMicros())
		}
	}
	e, err := NewEngine(dir)
	if err != nil {
		t.Fatal(err)
	}
	var charged, returned int64
	for _, l := range e.LedgerEntries(uid) {
		charged += l.Charged
		returned += l.ReleasedMicros
		if l.Kind == "reserve" && l.BeforeMicros-l.AfterMicros != l.FrozenAfter-l.FrozenBefore {
			t.Fatal(l)
		}
		if l.Kind == "settle" && l.FrozenBefore-l.FrozenAfter != l.Charged {
			t.Fatal(l)
		}
	}
	if charged != 100*scale || returned != 20*scale {
		t.Fatal(charged, returned)
	}
	req := pendingReview(t, e, uid)
	req.Reason = "fixture note"
	if _, err = e.ReviewManual("finance", req); err != nil {
		t.Fatal(err)
	}
	for _, l := range e.LedgerEntries(uid) {
		if l.Kind == "credited" && l.Order == req.OrderID {
			if l.ReceivedFen != req.ReceivedFen || l.PaidMicros <= 0 || l.PaidMicros+l.GiftMicros != l.AfterMicros-l.BeforeMicros || l.Remark != req.Reason || l.Operator != "finance" {
				t.Fatal(l)
			}
			return
		}
	}
	t.Fatal("missing paid order")
}

func TestR17DirectNote(t *testing.T) {
	dir := t.TempDir()
	e := reviewEngine(t, dir)
	req := ReviewRequest{Action: "direct", UserID: "target", ProductID: "pack_30", Channel: "alipay", TradeNo: "local-only-r274", ReceivedFen: 3000, ReceivedAt: time.Now().UTC(), Reason: strings.Repeat("字", 201)}
	if _, err := e.ReviewManual("fixture", req); err == nil {
		t.Fatal("overlong reason")
	}
	req.Reason = "INTERNAL-R274"
	r, err := e.ReviewManual("fixture", req)
	if err != nil || r.Replay || r.Review.Reason != req.Reason {
		t.Fatal(err)
	}
	e, err = NewEngine(dir)
	if err != nil {
		t.Fatal(err)
	}
	again, err := e.ReviewManual("other", req)
	if err != nil || !again.Replay || again.Review.ActorID != "fixture" {
		t.Fatal(err)
	}
	_, _, ledger, orders, _ := e.BillingState(req.UserID)
	public, err := json.Marshal([]any{ledger, orders})
	if err != nil || len(orders) != 1 || strings.Contains(string(public), req.Reason) {
		t.Fatal("private note visible in wallet or wrong order count")
	}
	for _, row := range e.LedgerEntries(req.UserID) {
		if row.Kind == "credited" && row.Operator == "fixture" && row.Remark == req.Reason {
			return
		}
	}
	t.Fatal("missing private note")
}
