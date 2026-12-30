package yingce

import (
	"huahua-toolbox/core-engine/internal/membership"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestCanvasUnitRates(t *testing.T) {
	root := t.TempDir()
	ps, err := NewPricingStore(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		key, cap string
		timed    bool
	}{
		{"gpt-4.1", "text", false}, {"gpt-image-1", "image", false}, {"gpt-4o-mini-tts", "audio", true}, {"doubao-seedance-2.0", "video", true},
	} {
		c := BuildCanvasModelCatalog(ps, nil, nil)
		quote := func(d int) PriceQuote {
			return ps.EstimateQuote(QuoteInput{SelectedModel: tc.key, NodeKind: tc.cap, DurationSec: d, ImageCount: 5, PromptChars: 100000, Resolution: "1080p", Quality: "hd", ChannelRateMultiplier: 2, GenerateAudio: true})
		}
		if err := ps.SetCanvasModelRate(c, tc.key, 20, "per_hour", "test"); err == nil {
			t.Error("accepted unknown unit")
		}
		if err := ps.SetCanvasModelRate(c, tc.key, 20, CanvasPerCall, "test"); err != nil {
			t.Fatal(err)
		}
		for _, d := range []int{0, 1, 90} {
			if q := quote(d); q.FormalMicros != 20*membership.MicrocreditScale || q.PriceUnit != CanvasPerCall || q.NeedsDuration {
				t.Fatalf("%s %d fixed: %+v", tc.key, d, q)
			}
		}
		err := ps.SetCanvasModelRate(c, tc.key, 20, CanvasPerMinute, "test")
		if !tc.timed {
			if err == nil || quote(30).PriceUnit != CanvasPerCall {
				t.Errorf("allowed minute billing for %s", tc.key)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if e := ps.SetCanvasModelPrice(c, tc.key, 20, "compat"); e != nil {
			t.Fatal(e)
		}
		next, err := NewPricingStore(root)
		if err != nil {
			t.Fatal(err)
		}
		ps = next
		m := catalogByKey(t, BuildCanvasModelCatalog(ps, nil, nil), tc.key)
		if m.BillingMode != "per_second" || m.UnitLabel != "分钟" || m.BasePoints != 20 || m.UnitPriceMicrocredits != 333333 {
			t.Errorf("sync %+v", m)
		}
		for _, d := range []int{-1, 0, 1, 2, 30, 59, 60, 61, 90, 3600} {
			q := quote(d)
			if d <= 0 {
				if !q.NeedsDuration {
					t.Errorf("missing duration treated as known: %+v", q)
				}
				continue
			}
			if q.FormalMicros != (20*membership.MicrocreditScale*int64(d)+30)/60 || q.PriceUnit != CanvasPerMinute || q.NeedsDuration {
				t.Errorf("%s %ds: %+v", tc.key, d, q)
			}
		}
	}
}

func TestCanvasMinuteLedgerAgreesWithQuote(t *testing.T) {
	env := newHC06Env(t, BillingModeEnforced)
	const uid, model = "time-rates", "doubao-seedance-2.0"
	env.mem.EnsureUserAccount(uid, "时长计价")
	before, _ := env.balance(uid)
	cat := BuildCanvasModelCatalog(env.ps, nil, nil)
	if err := env.ps.SetCanvasModelRate(cat, model, 20, CanvasPerMinute, "test"); err != nil {
		t.Fatal(err)
	}
	input := map[string]any{"kind": "video", "model": model, "prompt": "测试", "resolution": "1080p"}
	if status, _, _ := env.call(http.MethodPost, "/huahua/quote", uid, input); status != 400 {
		t.Fatalf("missing seconds %d", status)
	}
	if status, _, _ := env.call(http.MethodPost, "/v1/videos/generations", uid, input); status == 200 {
		t.Fatal("accepted unpriced duration")
	}
	if after, reserved := env.balance(uid); after != before || reserved != 0 {
		t.Fatal("charged incomplete task")
	}
	input["channelId"] = "sys-yingce-studio"
	input["duration"] = 90
	total := env.quote(uid, input)
	if total != 30*membership.MicrocreditScale {
		t.Fatalf("90s %d", total)
	}
	input["duration"] = 5
	total = env.quote(uid, input)
	if total != 1666667 {
		t.Fatalf("5s %d", total)
	}
	status, item, raw := env.call(http.MethodPost, "/v1/videos/generations", uid, input)
	if status != 200 {
		t.Fatalf("submit %d %s", status, raw)
	}
	for i := 0; i < 200; i++ {
		_, state, _ := env.call(http.MethodGet, "/v1/videos/"+item["request_id"].(string), uid, nil)
		if state["status"] == "failed" {
			t.Fatalf("render failed %+v", state)
		}
		if state["status"] == "succeeded" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if after, reserved := env.balance(uid); before-after != total || reserved != 0 {
		t.Fatalf("billed %d, reserved %d, quoted %d", before-after, reserved, total)
	}
	if types := env.ledgerTypes(uid); types["reserve"] != 1 || types["settle"] != 1 {
		t.Fatal(types)
	}
}
func TestCanvasPriceUnitRaise(t *testing.T) {
	ps, err := NewPricingStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	flag := 0
	ps.SetRaiseObserver(func() { flag++ })
	c := BuildCanvasModelCatalog(ps, nil, nil)
	for _, unit := range []string{CanvasPerCall, CanvasPerMinute, CanvasPerCall} {
		if err := ps.SetCanvasModelRate(c, "doubao-seedance-2.0", 20, unit, "test"); err != nil {
			t.Fatal(err)
		}
	}
	if flag != 3 {
		t.Fatal("unit change requires reconfirmation", flag)
	}
	for _, m := range ps.GetConfig().ModelRules {
		if strings.EqualFold(m.ModelID, "gpt-4.1") {
			m.PriceUnit = CanvasPerMinute
			if _, err := ps.UpdateConfig(UpdatePricingInput{ModelRules: []ModelPricingRule{m}}, "test"); err == nil {
				t.Fatal("batch wrongly allows timed text")
			}
		}
	}
}
