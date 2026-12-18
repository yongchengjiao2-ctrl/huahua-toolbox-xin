package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/cutjob"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/configdraft"

	"huahua-toolbox/core-engine/internal/cutgw"

	"huahua-toolbox/core-engine/internal/pricing"
)

type boundedVoiceStub struct {
	hh27Transport
	over bool
}

func (s *boundedVoiceStub) RoundTrip(r *http.Request) (*http.Response, error) {
	res, err := s.hh27Transport.RoundTrip(r)
	if err != nil || !s.over {
		return res, err
	}
	res.Body.Close()
	wav := hh27WAV()
	wav = append(wav, bytes.Repeat(wav[44:], 4)...)
	binary.LittleEndian.PutUint32(wav[4:], uint32(len(wav)-8))
	binary.LittleEndian.PutUint32(wav[40:], uint32(len(wav)-44))
	res.Body = io.NopCloser(bytes.NewReader(wav))
	return res, nil
}

func TestFix17Audio(t *testing.T) {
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
	_, uid := bootstrapAdminHelper(t, app, base.URL, "quote_root", "Test#2026!")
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
	stub := &boundedVoiceStub{}
	gateway := cutgw.New(app.CutGateway.Store(), cutgw.RouteOptions{AllowMockSFX: true, Client: &http.Client{Transport: stub}, Billing: cutgw.MembershipBilling{E: wallet}})
	mux := http.NewServeMux()
	svc := registerTaskQuotes(mux, pricing.Service{Users: app.Auth, Gateway: gateway, Members: wallet, Access: app.Entitlement, Registry: reg})

	var rev int64
	category := ""
	publish := func(voice string, unit int64) string {
		id := "cut.tts"
		route := cutgw.Route{ID: "tts." + voice, Model: "voice-v1", Voice: voice, Kind: "speech", Capability: "tts", Unit: "千字", Enabled: true, BaseURL: "https://beta.invalid", APIKey: "synthetic-test-only", Price: 1}
		protocol := "speech"
		if category != "" {
			id = "cut.sfx.text"
			protocol = "sfx"
			route.ID, route.Model, route.Voice, route.Kind, route.Capability, route.Mode, route.Unit, route.BaseURL = "fx.shared", "mock-sfx", "", "sfx", "sfx", "text", "分钟", "https://mock.invalid"
		}
		saved, err := gateway.Store().Upsert(route)
		if err != nil {
			t.Fatal(err)
		}
		step := cutgw.FrozenStep{ID: "voice", FeatureID: id, Primary: cutgw.FrozenTarget{Route: saved, Protocol: protocol}, Skills: []cutgw.SkillRef{{ID: voice, Version: 1}}, Prompt: "fixture", OnFailure: "stop"}
		rate := &catalog.PlanPricing{Unit: "second", SecondMicros: unit, Basis: "output", Rounding: "exact"}
		price := int64(1000000)
		cfg := pricing.Config{ToolID: "huahua-edit", Rule: catalog.PriceRule{AppID: "cut", FeatureID: id, Unit: route.Unit, Base: &price}, Models: []cutgw.PriceSource{{ID: saved.ID, Unit: route.Unit, Micros: price, Enabled: true}}, Schemes: []cutgw.PriceScheme{{ID: voice, Enabled: true, ServiceIDs: []string{saved.ID}}}}
		d := configdraft.Document{Feature: catalog.FeatureDraft{Feature: catalog.Features(catalog.FeatureQuery{AppID: "cut", FeatureID: id}, false)[0]}, Requires: configdraft.Requirement{Schema: 1, MinVersion: "0.1.0", Features: []string{id}}, Workflow: cutgw.FrozenWorkflow{Category: category, Plan: cutgw.SkillRef{ID: voice, Version: 1}, Pricing: rate, Steps: []cutgw.FrozenStep{step}}, Prices: map[string]configdraft.Price{saved.ID: {Rate: price, Config: cfg}}}
		b, _ := json.Marshal(d)
		hash := fmt.Sprintf("%x", sha256.Sum256(b))
		if err = reg.StoreCompiled("cut", id, voice, hash, b); err != nil {
			t.Fatal(err)
		}
		if err = svc.Activate("cut", rev, []string{hash}); err != nil {
			t.Fatal(err)
		}
		rev++
		return hash
	}
	input := cutjob.Input{Project: "mock", Script: "ABCD"}
	in := configdraft.TaskInput{ProjectID: input.Project, InputHash: cutjob.Hash(input), Characters: 4, Client: configdraft.Client{Schema: 1, Version: "6.9.17", Features: []string{"cut.tts"}}}
	confirm := func(q configdraft.TaskQuote) configdraft.TaskConfirmation {
		return configdraft.TaskConfirmation{QuoteID: q.QuoteID, RequestID: "voice_" + q.QuoteID, RequestDigest: q.RequestDigest, Accepted: &q.Final}
	}
	balance := func() int64 { v, _, _, _ := wallet.GetState(uid); return v.TotalAvailableMicros() }
	start := balance()
	locked := configdraft.TaskQuotes{Service: svc.Service}
	locked.Prices.Gateway = app.CutGateway
	if _, err = locked.Quote(uid, in); err != configdraft.ErrBillingLocked || balance() != start {
		t.Fatal("lock", err)
	}
	if _, err = locked.Confirm(uid, configdraft.TaskConfirmation{}); err != configdraft.ErrBillingLocked || balance() != start {
		t.Fatal("lock confirm", err)
	}
	in.Hash = publish("nova", 100000)
	stale, err := svc.Quote(uid, in)
	if err != nil {
		t.Fatal(err)
	}
	in.Hash = publish("nova", 120000)
	if _, err = svc.Confirm(uid, confirm(stale)); err == nil || balance() != start {
		t.Fatal("stale pricing")
	}
	svc.MaxAge = time.Nanosecond
	expired, err := svc.Quote(uid, in)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Millisecond)
	if _, err = svc.Confirm(uid, confirm(expired)); err == nil || balance() != start {
		t.Fatal("expired quote")
	}
	svc.MaxAge = 0
	for i, v := range []struct {
		voice string
		price int64
	}{{"nova", 120000}, {"echo", 350000}} {
		if i > 0 {
			in.Hash = publish(v.voice, v.price)
		}
		before := balance()
		q, err := svc.Quote(uid, in)
		if err != nil || q.Final != 4*v.price || q.Lines[0].VoiceID != v.voice || balance() != before || len(stub.calls) != i {
			t.Fatal(q, err)
		}
		h, err := svc.Confirm(uid, confirm(q))
		if err != nil || balance() != before-q.Final {
			t.Fatal(err)
		}
		result, err := svc.Execute(context.Background(), uid, cutjob.Request{Task: h.TaskID, Input: input})
		if err != nil || len(stub.calls) != i+1 || !strings.Contains(stub.calls[i], `"voice":"`+v.voice+`"`) || cutjob.WAVDuration(result.Result.Audio) != 1000000 {
			t.Fatal(err, len(stub.calls))
		}
		if err = svc.Acknowledge(uid, cutjob.Ack{Task: h.TaskID, Project: "mock", Rev: 1, Digest: cutjob.Hash(result)}); err != nil {
			t.Fatal(err)
		}
		svc.RecoverCuts(time.Now(), true)
		task, _ := wallet.CutTask(uid, h.TaskID)
		if task.Settlement.Charged != v.price || task.Settlement.Released != 3*v.price || task.Settlement.AudioUs != 1000000 || balance() != before-v.price {
			t.Fatal(task.Settlement, balance(), before)
		}
		_, _, _, _, reconciliation := wallet.BillingState(uid)
		if len(reconciliation.Issues) > 0 {
			t.Fatal("ledger mismatch", reconciliation.Issues)
		}
		t.Logf("%s: held %d charged %d released %d", v.voice, q.Final, task.Settlement.Charged, task.Settlement.Released)
	}

	stub.over = true
	before := balance()
	capped, err := svc.Quote(uid, in)
	if err != nil {
		t.Fatal(err)
	}
	excess, err := svc.Confirm(uid, confirm(capped))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = svc.Execute(context.Background(), uid, cutjob.Request{Task: excess.TaskID, Input: input}); err == nil || balance() != before {
		t.Fatal("overlong audio delivered or charged", err, balance())
	}
	failed, _ := wallet.CutTask(uid, excess.TaskID)
	if failed.Settlement.Released != capped.Final || failed.Settlement.Charged != 0 || failed.Settlement.Outcome != "failed" {
		t.Fatal(failed.Settlement)
	}
	stub.over = false
	for i, k := range []string{"拟音", "环境声", "人声", "特殊音效", "背景音乐"} {
		category = k
		unit := []int64{50000, 270000, 330000, 510000, 430000}[i]
		hash := publish(fmt.Sprintf("sound-%d", i), unit)
		sound := cutjob.Input{Project: "fixture-sfx", Script: k, Clips: []cutjob.Clip{{ID: "track", Duration: 4500000}}}
		dims := configdraft.TaskInput{ProjectID: sound.Project, InputHash: cutjob.Hash(sound), Hash: hash, Characters: int64(len([]rune(k))), DurationUs: sound.Duration(), SourceDurationUs: sound.Duration(), TimelineDurationUs: sound.Duration(), SoundDesign: true, BatchSize: 1, Client: configdraft.Client{Schema: 1, Version: "6.9.17", Features: []string{"cut.sfx.text"}}}
		q, err := svc.Quote(uid, dims)
		if err != nil || q.Final != unit*9/2 || q.Lines[0].Category != k {
			t.Fatal(k, q, err)
		}
		h, err := svc.Confirm(uid, confirm(q))
		if err != nil {
			t.Fatal(err)
		}
		result, err := svc.Execute(context.Background(), uid, cutjob.Request{Task: h.TaskID, Input: sound})
		if err != nil {
			t.Fatal(k, err)
		}
		if err = svc.Acknowledge(uid, cutjob.Ack{Task: h.TaskID, Project: sound.Project, Rev: 1, Digest: cutjob.Hash(result)}); err != nil {
			t.Fatal(k, err)
		}
		task, _ := wallet.CutTask(uid, h.TaskID)
		measured := cutjob.WAVDuration(result.Result.Audio)
		if measured <= 0 || task.Settlement.Charged != (unit*measured+500000)/1000000 || task.Settlement.Released+task.Settlement.Charged != q.Final {
			t.Fatal(k, task.Settlement)
		}
		t.Logf("%s: rate %d held %d duration %d charged %d", k, unit, q.Final, measured, task.Settlement.Charged)
	}
}
