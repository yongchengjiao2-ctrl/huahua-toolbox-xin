package cut

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/cutgw"
	"huahua-toolbox/core-engine/internal/membership"
)

// Use the real desktop client, real gateway and a disposable membership ledger.
// Only the provider is simulated. Never reads operator keys.
func TestSFXGatewayToTimeline(t *testing.T) {
	e := openTestEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("FFmpeg required")
	}
	dir := t.TempDir()
	mem, err := membership.NewEngine(filepath.Join(dir, "accounts"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = mem.AdminGrantUserCredits("editor", 10, 0, "fixture", "admin"); err != nil {
		t.Fatal(err)
	}
	st, err := cutgw.NewStore(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	bill := cutgw.MembershipBilling{E: mem}
	g := cutgw.New(st, cutgw.RouteOptions{AllowMockSFX: true, Billing: bill, ResolveUser: func(r *http.Request) (string, bool, bool) {
		return "editor", false, r.Header.Get("Authorization") == "Bearer local-test"
	}})
	defer g.Close()
	if _, err = st.Upsert(cutgw.Route{ID: "fixture", Mode: "text", Kind: cutgw.KindSFX, BaseURL: "https://mock.invalid", APIKey: "fixture", Model: "mock-sfx", Price: 6, Enabled: true, Default: true}); err != nil {
		t.Fatal(err)
	}
	gw := httptest.NewServer(g)
	defer gw.Close()
	e.AI.CloudURL, e.AI.CloudTok = gw.URL, "local-test"
	p, err := e.CreateProject("拟音联调", "16:9")
	if err != nil {
		t.Fatal(err)
	}
	a := sfxInput{sfxParams: sfxParams{ServiceID: "fixture", Mode: "text", Prompt: "木门", DurationUs: 2 * Second, Tracks: 1}, ProjectID: p.ID, Rev: p.Rev}
	run := func(quote bool, id string, out any) {
		t.Helper()
		data, err := e.sfxRun(t.Context(), a, id, quote)
		if err != nil {
			t.Fatal(err)
		}
		if err = json.Unmarshal(mustJSON(data), out); err != nil {
			t.Fatal(err)
		}
	}
	var q sfxQuote
	run(true, "", &q)
	if q.Max != 200000 {
		t.Fatalf("报价应为 0.2 分，实际 %d 微积分", q.Max)
	}
	a.QuoteID, a.RequestID = q.ID, "fixture-1"
	var r sfxResult
	run(false, "", &r)
	for i := 0; i < 100 && r.Status == "pending"; i++ {
		time.Sleep(30 * time.Millisecond)
		run(false, r.ID, &r)
	}
	if r.Status != "ready" || r.Settled != q.Max || len(r.Outputs) != 1 {
		t.Fatalf("结果 %+v", r)
	}
	var again sfxResult
	run(false, r.ID, &again)
	if len(again.Outputs) != 1 || again.Outputs[0].MediaID != r.Outputs[0].MediaID {
		t.Fatal("重复取回产生了新素材")
	}
	if left, err := bill.Balance("editor"); err != nil || left != 9800000 {
		t.Fatalf("重复扣款或账差 %d %v", left, err)
	}
	op := Op{Type: "place_sfx", Args: mustJSON(map[string]any{"mediaId": r.Outputs[0].MediaID, "targetUs": Second, "durationUs": Second, "eventId": "hit"})}
	_, res, err := e.Do(p.ID, Actor{Kind: "ui"}, "测试落轨", []Op{op})
	if err != nil || len(res) != 1 || res[0].AtUs != Second {
		t.Fatalf("落轨失败 %+v %v", res, err)
	}
	if _, _, err = e.Undo(p.ID, Actor{Kind: "ui"}); err != nil {
		t.Fatal(err)
	}
	if left, err := bill.Balance("editor"); err != nil || left != 9800000 {
		t.Fatalf("撤销改变账单 %d %v", left, err)
	}
}
