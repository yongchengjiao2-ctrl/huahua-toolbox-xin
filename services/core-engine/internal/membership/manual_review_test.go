package membership

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func reviewEngine(t *testing.T, dir string) *Engine {
	t.Helper()
	e, err := NewEngine(dir)
	if err != nil {
		t.Fatal(err)
	}
	enabled, contact := true, "test@example.invalid"
	if _, err = e.UpdateCatalogConfig(CatalogUpdateInput{ManualEnabled: &enabled, AdminContact: &contact}, "test"); err != nil {
		t.Fatal(err)
	}
	return e
}

func pendingReview(t *testing.T, e *Engine, uid string) ReviewRequest {
	t.Helper()
	o, err := e.CreateManualOrder(uid, "pack_30", "web", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.ApplyManualAction(uid, o.ID, "report"); err != nil {
		t.Fatal(err)
	}
	return ReviewRequest{Action: "confirm", OrderID: o.ID, Channel: "wechat_native", TradeNo: "fixture-001", ReceivedFen: o.AmountFen, ReceivedAt: time.Now().UTC()}
}

func TestHH10ConcurrentReceipts(t *testing.T) {
	dir := t.TempDir()
	e := reviewEngine(t, dir)
	req := pendingReview(t, e, "a")
	var applied atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 24; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := e.ReviewManual("finance", req)
			if err != nil {
				t.Error(err)
				return
			}
			if !result.Replay {
				applied.Add(1)
			}
		}()
	}
	wg.Wait()
	if applied.Load() != 1 {
		t.Fatal("multiple applications")
	}
	e, err := NewEngine(dir)
	if err != nil {
		t.Fatal(err)
	}
	result, err := e.ReviewManual("other", req)
	if err != nil || !result.Replay || result.Review.ActorID != "finance" {
		t.Fatal("failed replay", err)
	}
	changed := req
	changed.TradeNo = "other-trade"
	if _, err = e.ReviewManual("finance", changed); err == nil {
		t.Fatal("reused order")
	}
	second := pendingReview(t, e, "b")
	if _, err = e.ReviewManual("finance", second); err == nil {
		t.Fatal("reused receipt")
	}
	online, err := e.CreateRechargeOrder("c", "pack_30", req.Channel)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = e.ConfirmPaymentCallback(online.ID, " "+req.TradeNo+" "); err == nil {
		t.Fatal("gateway reused receipt")
	}
	if _, _, err = e.ConfirmPaymentCallback(online.ID, "online"); err != nil {
		t.Fatal(err)
	}
	second.TradeNo = "online"
	if _, err = e.ReviewManual("finance", second); err == nil {
		t.Fatal("manual reused online receipt")
	}
	second.Channel = "alipay"
	if _, err = e.ReviewManual("finance", second); err != nil {
		t.Fatal(err)
	}
	for _, uid := range []string{"a", "b", "c"} {
		w := e.AdminWallet(uid)
		_, _, ls, _ := e.GetState(uid)
		if w.Topup != 330*MicrocreditScale || w.GiftFen != 300 || len(ls) != 1 || w.Reconciliation.ReceivedFen != 3000 || len(w.Reconciliation.Issues) > 0 {
			t.Fatalf("%s %+v", uid, w)
		}
	}
}

func TestHH10ReviewValidationAndRollback(t *testing.T) {
	e := reviewEngine(t, t.TempDir())
	req := pendingReview(t, e, "a")
	for _, change := range []func(*ReviewRequest){
		func(r *ReviewRequest) { r.ReceivedFen = 30 }, func(r *ReviewRequest) { r.Channel = "manual" },
		func(r *ReviewRequest) { r.TradeNo = "  " }, func(r *ReviewRequest) { r.ReceivedAt = time.Time{} },
		func(r *ReviewRequest) { r.ReceivedAt = time.Now().Add(time.Hour) }, func(r *ReviewRequest) { r.Action = "reject" },
	} {
		bad := req
		change(&bad)
		if _, err := e.ReviewManual("finance", bad); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
	direct := ReviewRequest{Action: "direct", UserID: "b", ProductID: "pack_30", ReceivedFen: 3000, Channel: "bank_transfer", TradeNo: "bank-1", ReceivedAt: req.ReceivedAt}
	path := e.storageFile
	e.storageFile += "/invalid"
	for _, r := range []ReviewRequest{req, direct, {Action: "reject", OrderID: req.OrderID, Reason: "unmatched"}} {
		if _, err := e.ReviewManual("staff", r); err == nil {
			t.Fatal("storage failure ignored")
		}
	}
	if len(e.data.ManualReviews) != 0 || e.AdminWallet("b") != nil || len(e.ReviewQueue()) != 1 || e.AdminWallet("a").Topup != 0 {
		t.Fatal("partial commit")
	}
	e.storageFile = path
	rejection := ReviewRequest{Action: "reject", OrderID: req.OrderID, Reason: "unmatched"}
	if result, err := e.ReviewManual("staff", rejection); err != nil || result.Order.Status != "rejected" {
		t.Fatal(result, err)
	}
	if _, err := e.ReviewManual("staff", req); err == nil {
		t.Fatal("credited rejected order")
	}
	for i := 0; i < 2; i++ {
		result, err := e.ReviewManual("staff", direct)
		if err != nil || result.Replay != (i == 1) {
			t.Fatal(result, err)
		}
	}
	if e.AdminWallet("b").Topup != 330*MicrocreditScale || len(e.data.Orders) != 2 {
		t.Fatal("duplicate direct")
	}
}
