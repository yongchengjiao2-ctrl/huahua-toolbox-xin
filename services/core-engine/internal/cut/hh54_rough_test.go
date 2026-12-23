package cut

import (
	"context"
	"math"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestHH54RoughAnalysis(t *testing.T) {
	ce := newCloudEnv(t)
	e, p := ce.e, ce.p
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	e.Settings.Pace = 50
	file := filepath.Join(t.TempDir(), "synthetic.mp4")
	synth(t, e, file, "-f", "lavfi", "-i", "color=c=red:s=160x284:r=25:d=3", "-f", "lavfi", "-i", "color=c=green:s=160x284:r=25:d=3", "-f", "lavfi", "-i", "color=c=blue:s=160x284:r=25:d=3", "-f", "lavfi", "-i", "sine=f=300:d=9", "-filter_complex", "[0][1][2]concat=n=3:v=1:a=0[v]", "-map", "[v]", "-map", "3:a", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-shortest")
	if _, _, _, err := e.ImportPaths(ctx, p.ID, Actor{Kind: "ui"}, []string{file}); err != nil {
		t.Fatal(err)
	}
	start := ce.balance()
	for i := 0; i < 2; i++ {
		if _, err := e.StartAnalysis(p.ID, nil, true); err != nil {
			t.Fatal(err)
		}
		a, err := e.WaitAnalysis(ctx, p.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(a.Media) != 1 || a.Media[0].Status != "done" || len(a.Media[0].Shots) != 3 || len(a.Media[0].Speech) != 2 {
			t.Fatal("incomplete synthetic analysis")
		}
		if math.Abs(start-ce.balance()-.45) > 1e-6 || atomic.LoadInt32(&ce.calls) != 2 {
			t.Fatalf("pass=%d balance=%v calls=%d", i, ce.balance(), atomic.LoadInt32(&ce.calls))
		}
	}
	var history struct {
		Items []struct {
			ReceiptID, Route, BillingStatus string
			Micros                          int64
		}
	}
	if err := e.AI.cloudJSON(ctx, http.MethodGet, gwPrefix+"/v1/receipts", nil, &history, nil); err != nil {
		t.Fatal(err)
	}
	due := map[string]int64{"vision.std": 150000, "asr.pro": 300000}
	ids := map[string]bool{}
	for _, r := range history.Items {
		if r.ReceiptID == "" || ids[r.ReceiptID] || r.BillingStatus != "charged" || r.Micros <= 0 || due[r.Route] != r.Micros {
			t.Fatal(r)
		}
		ids[r.ReceiptID] = true
		delete(due, r.Route)
	}
	st, _, _, _, report := ce.mem.BillingState("u1")
	if len(due) != 0 || st.ReservedMicros != 0 || len(report.Issues) > 0 {
		t.Fatal(due, report)
	}
	t.Logf("balance %.2f -> %.2f; %d receipts after two passes", start, ce.balance(), len(ids))
}

func TestHH54RoughLocked(t *testing.T) {
	ce := newCloudEnv(t)
	h := ce.e.AI
	h.mu.Lock()
	locked := *h.catalog
	locked.BillingLocked = true
	h.catalog = &locked
	h.mu.Unlock()
	before := ce.balance()
	if _, err := ce.e.StartAnalysis(ce.p.ID, nil, true); err == nil || !strings.Contains(err.Error(), "没有开放收费") {
		t.Fatal(err)
	}
	if atomic.LoadInt32(&ce.calls) != 0 || ce.balance() != before {
		t.Fatal("locked analysis reached upstream or changed balance")
	}
}
