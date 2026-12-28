package cut

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/cutgw"
	"huahua-toolbox/core-engine/internal/membership"
)

// Follow independent requests beyond the quote, with no local library or video.
func TestR1707IndependentAudio(t *testing.T) {
	e := openTestEngine(t)
	dir := t.TempDir()
	mem, err := membership.NewEngine(filepath.Join(dir, "ledger"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = mem.AdminGrantUserCredits("r17", 10, 0, "fixture", "admin"); err != nil {
		t.Fatal(err)
	}
	store, err := cutgw.NewStore(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	bill := cutgw.MembershipBilling{E: mem}
	gw := cutgw.New(store, cutgw.RouteOptions{AllowMockSFX: true, Billing: bill, ResolveUser: func(r *http.Request) (string, bool, bool) {
		return "r17", false, r.Header.Get("Authorization") == "Bearer local-test"
	}})
	defer gw.Close()
	if _, err = store.Upsert(cutgw.Route{ID: "fixture", Mode: "text", Kind: cutgw.KindSFX, BaseURL: "https://mock.invalid", APIKey: "fixture", Model: "mock-sfx", Price: 6, Enabled: true, Default: true}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(gw)
	defer srv.Close()
	e.AI.CloudURL, e.AI.CloudTok = srv.URL, "local-test"
	p, err := e.CreateProject("R17 independent", "16:9")
	if err != nil {
		t.Fatal(err)
	}
	var c AICatalog
	if err = json.Unmarshal(mustJSON(gw.Catalog()), &c); err != nil {
		t.Fatal(err)
	}
	e.AI.mu.Lock()
	e.AI.catalog = mergeCatalog(BuiltinCatalog(), &c)
	e.AI.mu.Unlock()
	seen := map[string]bool{}
	for _, mode := range []string{"music", "sound"} {
		p, err = e.GetProject(p.ID)
		if err != nil {
			t.Fatal(err)
		}
		d := designRequest{ProjectID: p.ID, Rev: p.Rev, Version: e.AI.Catalog(false).Version, Mode: mode, ServiceID: "fixture", DurationUs: 4 * Second, Count: 2, Prompt: map[string]string{"music": "轻柔钢琴", "sound": "木门关闭"}[mode]}
		q, err := e.designQuotes(t.Context(), d)
		if err != nil || len(q.Lines) != 2 || q.Max != 800000 {
			t.Fatalf("%s quote %v %+v", mode, err, q)
		}
		for i, line := range q.Lines {
			a := line.Input
			a.RequestID = fmt.Sprintf("independent-%s-%d", mode, i)
			if _, err = e.sfxRun(t.Context(), a, "", false); err != nil {
				t.Fatal(err)
			}
		}
		for i, line := range q.Lines {
			a := line.Input
			a.RequestID = fmt.Sprintf("independent-%s-%d", mode, i)
			var result sfxResult
			for j := 0; j < 100; j++ {
				raw, err := e.sfxDispatch(t.Context(), sfxInput{ProjectID: p.ID}, "", false, a.RequestID)
				if err != nil {
					t.Fatal(err)
				}
				if err = json.Unmarshal(mustJSON(raw), &result); err != nil {
					t.Fatal(err)
				}
				if result.Status != "pending" {
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
			if result.Status != "ready" || result.ID == "" || seen[result.ID] || len(result.Outputs) != 1 || result.Outputs[0].MediaID == "" || result.Outputs[0].DurationUs <= 0 {
				t.Fatalf("%s result %+v", mode, result)
			}
			seen[result.ID] = true
			t.Log(mode, line.Label, result.Status, result.Outputs[0].DurationUs)
		}
	}
	if left, err := bill.Balance("r17"); err != nil || left != 8400000 {
		t.Fatal(left, err)
	}
}
