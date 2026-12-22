package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"huahua-toolbox/core-engine/internal/adminaccess"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/cutjob"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/configdraft"

	"huahua-toolbox/core-engine/internal/cutgw"

	"huahua-toolbox/core-engine/internal/planquote"
	"huahua-toolbox/core-engine/internal/pricing"
)

func TestR17RetailLedger(t *testing.T) {
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_CUT_BILLING", "0")
	t.Setenv("HUAHUA_FIRST_MONTH_TRIAL_DAYS", "0")
	dir, web := t.TempDir(), resolveCanonicalWebDir()
	app, err := BuildApp(AppConfig{Mode: "server", DataDir: dir, AnchorDir: t.TempDir(), WebDir: web, AdminDir: filepath.Join(web, "..", "webmaster-admin"), PublicURL: "https://test.invalid"})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	base := httptest.NewServer(app.Handler)
	defer base.Close()
	root, uid := bootstrapAdminHelper(t, app, base.URL, "quote_root", "Test#2026!")
	other, _ := seedSiteMember(t, app, "quote_other", "Staff#2026!", "Other")
	wallet := app.Membership
	wallet.SetFirstMonthFreeNoPoints(false)
	if _, err = wallet.AdminGrantUserCredits(uid, 100, 0, "fixture", "fixture"); err != nil {
		t.Fatal(err)
	}
	reg, err := catalog.OpenRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	stub := &hh27Transport{}
	gateway := cutgw.New(app.CutGateway.Store(), cutgw.RouteOptions{AllowMockSFX: true, Client: &http.Client{Transport: stub}, Billing: cutgw.MembershipBilling{E: wallet}})
	mux := http.NewServeMux()
	svc := registerTaskQuotes(mux, pricing.Service{Users: app.Auth, Gateway: gateway, Members: wallet, Access: app.Entitlement, Registry: reg})
	step := func(cap, host, kind, protocol, unit string) cutgw.FrozenStep {
		id := "cut." + cap
		route := cutgw.Route{ID: cap + "." + host, BaseURL: "https://" + host + ".invalid", Model: cap + "-old", Kind: kind, Unit: unit, Capability: cap, Price: 1, Enabled: true, APIKey: "synthetic-test-only"}
		if cap == "sfx" {
			id += ".text"
			route.Model = "mock-sfx"
			route.Mode = "text"
		}
		saved, e := gateway.Store().Upsert(route)
		if e != nil {
			t.Fatal(e)
		}
		return cutgw.FrozenStep{ID: cap, FeatureID: id, Primary: cutgw.FrozenTarget{Route: saved, Protocol: protocol, Parameters: map[string]float64{"temperature": 0.4}}, Skills: []cutgw.SkillRef{{ID: "fixture", Version: 7}}, Prompt: "PRIVATE EDIT RULE", OnFailure: "stop"}
	}
	vision := step("vision", "alpha", "chat", "chat", "张")
	asr := step("asr", "beta", "transcription", "transcriptions", "分钟")
	rough := step("copywrite", "beta", "chat", "chat", "次")
	rate := &catalog.PlanPricing{Unit: "minute", Basis: "input", Rounding: "exact", Points: 30}
	var rev int64
	publish := func(steps ...cutgw.FrozenStep) string {
		id := "cut.copywrite"
		f := catalog.Features(catalog.FeatureQuery{AppID: "cut", FeatureID: id}, false)[0]
		d := configdraft.Document{Feature: catalog.FeatureDraft{Feature: f}, Requires: configdraft.Requirement{Schema: 1, MinVersion: "0.1.0"}, Workflow: cutgw.FrozenWorkflow{Pricing: rate, Plan: cutgw.SkillRef{ID: "talk-clear", Version: 7}, Steps: steps}, Prices: map[string]configdraft.Price{}}
		for _, st := range steps {
			d.Requires.Features = append(d.Requires.Features, st.FeatureID)
			for _, target := range []*cutgw.FrozenTarget{&st.Primary, st.Backup} {
				if target == nil {
					continue
				}
				r := target.Route
				price := int64(1000000)
				cfg := pricing.Config{ToolID: "huahua-edit", Rule: catalog.PriceRule{AppID: "cut", FeatureID: st.FeatureID, Unit: r.Unit, Base: &price}, Models: []cutgw.PriceSource{{ID: r.ID, Unit: r.Unit, Micros: price, Enabled: true}}, Schemes: []cutgw.PriceScheme{{ID: "talk-clear", Enabled: true, ServiceIDs: []string{r.ID}}}}
				d.Prices[r.ID] = configdraft.Price{Rate: price, Config: cfg}
			}
		}
		b, _ := json.Marshal(d)
		hash := fmt.Sprintf("%x", sha256.Sum256(b))
		if err := reg.StoreCompiled("cut", id, "talk-clear", hash, b); err != nil {
			t.Fatal(err)
		}
		if err := svc.Activate("cut", rev, []string{hash}); err != nil {
			t.Fatal(err)
		}
		rev++
		return hash
	}
	var jpg bytes.Buffer
	_ = jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 8, 8)), nil)
	input := cutjob.Input{Project: "draft", Script: "剪掉最后一秒", Sources: []cutjob.Source{{ID: "src", Kind: "video", Duration: 1000000}}, Clips: []cutjob.Clip{{ID: "piece", MediaID: "src", Duration: 1000000}}, Frames: [][]byte{jpg.Bytes()}, Audio: hh27WAV()}

	hash := publish(vision, asr, rough)
	in := configdraft.TaskInput{ProjectID: input.Project, InputHash: cutjob.Hash(input), Hash: hash, Images: 1, DurationUs: input.Duration(), SourceDurationUs: 1000000, TimelineDurationUs: 1000000, Characters: int64(len([]rune(input.Script))), Client: configdraft.Client{Schema: 1, Version: "0.1.0", Features: []string{"cut.vision", "cut.asr", "cut.copywrite"}}}
	q, err := svc.Quote(uid, in)
	if err != nil || q.Final != 500000 || len(q.Lines) != 4 || q.Lines[3].Kind != "included" {
		t.Fatal(q, err)
	}
	c := configdraft.TaskConfirmation{QuoteID: q.QuoteID, RequestID: "request_" + q.QuoteID, RequestDigest: q.RequestDigest, Accepted: &q.Final}
	hold, err := svc.Confirm(uid, c)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := svc.Confirm(uid, c)
	if err != nil || replay.TaskID != hold.TaskID {
		t.Fatal(err)
	}
	rate.Points = 60
	in.Hash = publish(vision, asr, rough)
	q2, err := svc.Quote(uid, in)
	if err != nil || q2.Final != 1000000 {
		t.Fatal(q2, err)
	}
	out, err := svc.Execute(context.Background(), uid, cutjob.Request{Task: hold.TaskID, Input: input})
	if err != nil || len(stub.calls) != 3 {
		t.Fatal(err, len(stub.calls))
	}
	if err = svc.Acknowledge(uid, cutjob.Ack{Task: hold.TaskID, Project: input.Project, Rev: 1, Digest: cutjob.Hash(out)}); err != nil {
		t.Fatal(err)
	}
	today := time.Now().In(time.FixedZone("CST", 8*3600)).Format(time.DateOnly)
	path := adminaccess.BusinessReport + "?view=ledger&from=" + today + "&to=" + today + "&search=quote_ro&featureId=cut.copywrite&skillId=talk-clear&appId=cut&model=asr-old"
	get := func(token, extra string, status int) string {
		r := httptest.NewRequest("GET", path+extra, nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatal(w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	get(other, "", 403)
	var report ledgerSummary
	raw := get(root, "", 200)
	if json.Unmarshal([]byte(raw), &report) != nil || report.Total != 2 || report.LifetimeNetMicros != 500000 || report.Charged != 500000 || strings.Contains(raw, "PRIVATE") {
		t.Fatal(raw)
	}
	for _, r := range report.Rows {
		if r.StartMs == 0 || r.EndMs < r.StartMs || r.Done != 3 || r.Total != 3 || r.Result != "applied" || r.Task != hold.TaskID || r.ProfitFen != nil || len(r.Models) != 3 {
			t.Fatal(r)
		}
	}
	data, err := csv.NewReader(strings.NewReader(get(root, "&format=csv", 200))).ReadAll()
	if err != nil || len(data) != 3 {
		t.Fatal(data, err)
	}
	if raw = get(root, "&userId=missing", 200); json.Unmarshal([]byte(raw), &report) != nil || report.Total != 0 {
		t.Fatal(raw)
	}
	if os.Getenv("R17_LEDGER_BROWSER") == "1" {
		cmd := exec.Command("python", "-B", "-X", "utf8", "testdata/r17_ledger.py", base.URL)
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, b)
		}
	}
	rate.Basis = "output"
	rate.Rounding = "ceil"
	rate.Points = 2
	in.Hash = publish(vision, asr, rough)
	in.TimelineDurationUs = 1
	bad, err := svc.Quote(uid, in)
	if err != nil || bad.Final != 2000000 {
		t.Fatal(bad, err)
	}
	forged, err := svc.Confirm(uid, configdraft.TaskConfirmation{QuoteID: bad.QuoteID, RequestID: "tampered_" + bad.QuoteID, RequestDigest: bad.RequestDigest, Accepted: &bad.Final})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = svc.Execute(context.Background(), uid, cutjob.Request{Task: forged.TaskID, Input: input}); err != configdraft.ErrTask || len(stub.calls) != 3 {
		t.Fatal("wrong timeline", err)
	}
	if err = reg.CancelCut(forged.TaskID, uid); err != nil {
		t.Fatal(err)
	}
	if err = svc.ReconcileCut(uid, forged.TaskID); err != nil {
		t.Fatal(err)
	}
	if v, _ := wallet.CutTask(uid, forged.TaskID); v.Settlement.Released != bad.Final {
		t.Fatal(v.Settlement)
	}
	in.TimelineDurationUs = 1000000
	rate.Unit, rate.Points = "free", 0
	in.Hash = publish(vision, asr, rough)
	free, err := svc.Quote(uid, in)
	if err != nil || free.Final != 0 {
		t.Fatal(free, err)
	}
	speech := step("tts", "beta", "speech", "speech", "千字")
	sound := step("sfx", "mock", "sfx", "sfx", "分钟")
	rate.Unit, rate.Points = "call", 5
	in.Hash = publish(vision, asr, rough, speech, sound)
	in.Client.Features = append(in.Client.Features, "cut.tts", "cut.sfx.text")
	in.NarrationCharacters = &in.Characters
	bundle, err := svc.Quote(uid, in)
	if err != nil || bundle.Final != 5000000 || len(bundle.Lines) != 6 || bundle.Lines[4].Kind != "included" || bundle.Lines[5].Kind != "included" {
		t.Fatal(bundle, err)
	}
	multi, err := svc.Confirm(uid, configdraft.TaskConfirmation{QuoteID: bundle.QuoteID, RequestID: "audio_" + bundle.QuoteID, RequestDigest: bundle.RequestDigest, Accepted: &bundle.Final})
	if err != nil {
		t.Fatal(err)
	}
	result, err := svc.Execute(context.Background(), uid, cutjob.Request{Task: multi.TaskID, Input: input})
	if err != nil || len(result.Result.AudioTracks) != 2 {
		t.Fatal(err, len(result.Result.AudioTracks))
	}
	if err = svc.Acknowledge(uid, cutjob.Ack{Task: multi.TaskID, Project: input.Project, Rev: 1, Digest: cutjob.Hash(result)}); err != nil {
		t.Fatal(err)
	}
	if v, _ := wallet.CutTask(uid, multi.TaskID); v.Settlement.Charged != bundle.Final {
		t.Fatal(v.Settlement)
	}
	rate.TTSExtraPoints = 2
	rate.SFXExtraPoints = 3
	in.Hash = publish(vision, asr, rough, speech, sound)
	plan := catalog.ClientPlan{FeatureID: "cut.copywrite", PlanID: "talk-clear", Pricing: rate}
	for _, id := range []string{"cut.vision", "cut.asr", "cut.copywrite", "cut.tts", "cut.sfx.text"} {
		plan.Rates = append(plan.Rates, catalog.PublicRate{FeatureID: id})
	}
	for _, badSelection := range [][]string{{"cut.tts", "cut.tts"}, {"cut.title"}, {"cut.copywrite"}} {
		in.SelectedExtras = badSelection
		if _, err = svc.Quote(uid, in); err == nil {
			t.Fatal("unexpected selection", badSelection)
		}
	}
	for _, tc := range []struct {
		selected []string
		points   int64
	}{
		{nil, 5}, {[]string{"cut.tts"}, 7}, {[]string{"cut.sfx.text"}, 8}, {[]string{"cut.tts", "cut.sfx.text"}, 10},
	} {
		in.SelectedExtras = tc.selected
		validate := func(q configdraft.TaskQuote) error {
			return planquote.Validate(plan, planquote.Dimensions{SelectedExtras: tc.selected}, planquote.TaskQuote(q))
		}
		offer, err := svc.Quote(uid, in)
		if err != nil || offer.Final != tc.points*1000000 || len(offer.Lines) != 4+len(tc.selected) || validate(offer) != nil {
			t.Fatal(tc, err, offer)
		}
		altered := offer
		altered.Final++
		if validate(altered) == nil {
			t.Fatal("altered amount")
		}
		altered = offer
		altered.Lines = append([]configdraft.TaskLine(nil), offer.Lines...)
		altered.Lines[len(altered.Lines)-1].Final++
		if validate(altered) == nil {
			t.Fatal("altered line")
		}
		binding, err := svc.Confirm(uid, configdraft.TaskConfirmation{QuoteID: offer.QuoteID, RequestID: "options_" + offer.QuoteID, RequestDigest: offer.RequestDigest, Accepted: &offer.Final})
		if err != nil {
			t.Fatal(err)
		}
		result, err := svc.Execute(context.Background(), uid, cutjob.Request{Task: binding.TaskID, Input: input})
		if err != nil || len(result.Result.AudioTracks) != len(tc.selected) {
			t.Fatal(tc, err, len(result.Result.AudioTracks))
		}
		attempts, err := reg.CutAttempts(binding.TaskID)
		if err != nil || len(attempts) != 3+len(tc.selected) {
			t.Fatal(err, len(attempts))
		}
		for i, id := range tc.selected {
			if attempts[3+i].Feature != id || result.Result.AudioTracks[i].Feature != id {
				t.Fatal("unexpected audio", id)
			}
		}
		if err = svc.Acknowledge(uid, cutjob.Ack{Task: binding.TaskID, Project: input.Project, Rev: 1, Digest: cutjob.Hash(result)}); err != nil {
			t.Fatal(err)
		}
		if v, _ := wallet.CutTask(uid, binding.TaskID); v.Settlement.Charged != offer.Final {
			t.Fatal(v.Settlement)
		}
	}
	in.SelectedExtras = nil
	rate = nil
	in.Hash = publish(vision, asr, rough)
	legacy, err := svc.Quote(uid, in)
	if err != nil || legacy.Lines[2].Kind != "plan" || legacy.Lines[1].Kind != "extra" || legacy.Final != 3000000 {
		t.Fatal(legacy, err)
	}
	in.Hash = publish(vision, asr, rough, speech, sound)
	extras, err := svc.Quote(uid, in)
	if err != nil || extras.Final != legacy.Final+2000000 || extras.Lines[3].Kind != "extra" || extras.Lines[4].Kind != "extra" {
		t.Fatal(err, extras)
	}
	held, err := svc.Confirm(uid, configdraft.TaskConfirmation{QuoteID: extras.QuoteID, RequestID: "extras_" + extras.QuoteID, RequestDigest: extras.RequestDigest, Accepted: &extras.Final})
	if err != nil || held.Final != extras.Final {
		t.Fatal(err, held.Final)
	}
	tracks, err := svc.Execute(context.Background(), uid, cutjob.Request{Task: held.TaskID, Input: input})
	if err != nil || len(tracks.Result.AudioTracks) != 2 {
		t.Fatal(err)
	}
	if err = svc.Acknowledge(uid, cutjob.Ack{Task: held.TaskID, Project: input.Project, Rev: 1, Digest: cutjob.Hash(tracks)}); err != nil {
		t.Fatal(err)
	}
	if v, _ := wallet.CutTask(uid, held.TaskID); v.Settlement.Charged != extras.Final {
		t.Fatal(v.Settlement)
	}

}

func TestR17CostAndProfit(t *testing.T) {
	cost, net := int64(2), int64(5)
	d := financeDetail{}
	d.Kind = "settle"
	c := cutgw.ReportCall{Cost: &cost, Net: &net, Checked: time.Now()}
	d.joinCalls([]cutgw.ReportCall{c, c}, time.Time{})
	if *d.CostFen != 4 || *d.ProfitFen != 6 {
		t.Fatal(d)
	}
	d = financeDetail{}
	d.Kind = "settle"
	d.joinCalls([]cutgw.ReportCall{c}, c.Checked.Add(time.Second))
	if d.ProfitFen != nil || *d.CostFen != 2 {
		t.Fatal(d)
	}
	d.Account = " =1+1"
	w := httptest.NewRecorder()
	ledgerCSV(w, []financeDetail{d})
	if !strings.Contains(w.Body.String(), "' =1+1") {
		t.Fatal("unsafe csv")
	}
}
