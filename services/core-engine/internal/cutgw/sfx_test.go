package cutgw

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/sfxseed"
)

const sfxPath = "/v1/sfx/"

func callFX(t *testing.T, g *Gateway, user, team, p string, v any, code int) map[string]any {
	t.Helper()
	b, _ := json.Marshal(v)
	method := "POST"
	if v == nil {
		method = "GET"
	}
	r := httptest.NewRequest(method, Prefix+p, bytes.NewReader(b))
	r.Header.Set("Authorization", "Bearer "+user)
	r.Header.Set("X-Huahua-Team-Id", team)
	w := httptest.NewRecorder()
	g.ServeHTTP(w, r)
	var m map[string]any
	if w.Code != code || json.Unmarshal(w.Body.Bytes(), &m) != nil {
		t.Errorf("%s expected %d, got %d", p, code, w.Code)
	}
	return m
}
func setupFX(t *testing.T) (*env, sfxRequest) {
	e := newEnv(t)
	opt := e.gw.opt
	opt.AllowMockSFX = true
	e.gw = New(e.gw.store, opt)
	for _, mode := range []string{"text", "video", "separate"} {
		_, err := e.gw.store.Upsert(Route{ID: mode, Mode: mode, Kind: KindSFX, BaseURL: "https://mock.invalid", APIKey: "key", Model: "mock-sfx", Price: 6, Enabled: true, Default: true})
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := e.gw.initQueue(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.gw.Close() })
	a := sfxRequest{sfxSpec: sfxSpec{"text", "text", "door", 4000000, 1}, RequestID: "id"}
	a.QuoteID = callFX(t, e.gw, "alice", "", sfxPath+"quotes", a.sfxSpec, 200)["quoteId"].(string)
	return e, a
}
func idleFX(t *testing.T, g *Gateway, id string) *sfxJob {
	t.Helper()
	for i := 0; i < 500; i++ {
		if _, ok := g.sfx.active.Load(id); !ok {
			j, e := g.readJob(id)
			if e != nil {
				t.Fatal(e)
			}
			return j
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("worker timeout")
	return nil
}
func checkFX(t *testing.T, g *Gateway, amount int64) {
	t.Helper()
	b, err := g.opt.Billing.Balance("alice")
	if err != nil || b != amount {
		t.Fatalf("balance %d want %d (%v)", b, amount, err)
	}
}
func TestSFXConcurrent(t *testing.T) {
	e, a := setupFX(t)
	g := e.gw
	var count atomic.Int32
	g.sfx.submit = func(_ context.Context, in sfxseed.Input) (sfxseed.Result, error) {
		count.Add(1)
		r := mockAudio(in)
		r.DurationMs = 2000
		return r, nil
	}
	var wg sync.WaitGroup
	ids := make([]any, 10)
	for i := range ids {
		wg.Add(1)
		go func() { defer wg.Done(); ids[i] = callFX(t, g, "alice", "", sfxPath+"jobs", a, 200)["jobId"] }()
	}
	wg.Wait()
	for _, v := range ids {
		if v != ids[0] {
			t.Fatal(ids)
		}
	}
	id := ids[0].(string)
	j := idleFX(t, g, id)
	if j.Phase != "ready" || count.Load() != 1 || j.Due != 200000 {
		t.Fatalf("phase=%s count=%d due=%d", j.Phase, count.Load(), j.Due)
	}
	checkFX(t, g, 9800000)
	callFX(t, g, "alice", "other", sfxPath+"jobs/"+id, nil, 404)
	callFX(t, g, "poor", "", sfxPath+"jobs/"+id, nil, 404)
	m := callFX(t, g, "alice", "", sfxPath+"jobs/"+id, nil, 200)
	lookup := sfxPath + "requests/" + a.RequestID
	recovered := callFX(t, g, "alice", "", lookup, nil, 200)
	if digest(recovered) != digest(m) {
		t.Fatal("request lookup mismatch")
	}
	callFX(t, g, "alice", "other", lookup, nil, 404)
	callFX(t, g, "poor", "", lookup, nil, 404)
	callFX(t, g, "alice", "", lookup+"-missing", nil, 404)
	callFX(t, g, "unknown", "", lookup, nil, 401)
	if count.Load() != 1 {
		t.Fatal("lookup resubmitted job")
	}
	if len(m["outputs"].([]any)) != 1 {
		t.Fatal("missing output")
	}
	a.Prompt = "changed"
	callFX(t, g, "alice", "", sfxPath+"jobs", a, 409)
	a.Prompt = "door"
	a.RequestID = "another"
	callFX(t, g, "alice", "", sfxPath+"jobs", a, 409)
}
func TestSFXBinding(t *testing.T) {
	e, a := setupFX(t)
	g := e.gw
	g.sfx.submit = func(context.Context, sfxseed.Input) (sfxseed.Result, error) {
		t.Error("unexpected upstream")
		return sfxseed.Result{}, nil
	}
	for _, id := range []string{"missing", "mock-sfx", "video", "separate"} {
		s := a.sfxSpec
		s.ServiceID = id
		callFX(t, g, "alice", "", sfxPath+"quotes", s, 422)
	}
	callFX(t, g, "poor", "", sfxPath+"jobs", a, 409)
	callFX(t, g, "alice", "team", sfxPath+"jobs", a, 409)
	bad := a
	bad.DurationUs++
	callFX(t, g, "alice", "", sfxPath+"jobs", bad, 409)
	q, _ := g.quoteFor(a.sfxSpec, digest([]string{"alice", ""}))
	q.Expires = 1
	raw, _ := json.Marshal(q)
	bad = a
	bad.QuoteID = g.store.seal("quote:" + string(raw))
	callFX(t, g, "alice", "", sfxPath+"jobs", bad, 409)
	poor := a
	poor.QuoteID = callFX(t, g, "poor", "", sfxPath+"quotes", a.sfxSpec, 200)["quoteId"].(string)
	denied := callFX(t, g, "poor", "", sfxPath+"jobs", poor, 402)
	if denied["jobId"] == "" || denied["status"] != "failed" || denied["settledMicros"] != float64(0) {
		t.Fatal("denial lacks terminal billing receipt")
	}
	rt, _, _ := g.store.Resolve(KindSFX, "text")
	rt.Price++
	if _, err := g.store.Upsert(rt); err != nil {
		t.Fatal(err)
	}
	callFX(t, g, "alice", "", sfxPath+"jobs", a, 409)
	checkFX(t, g, 10000000)
}

type interrupted struct{ MembershipBilling }

func (b interrupted) Settle(string, int64) error  { return errors.New("offline") }
func (b interrupted) Refund(string, string) error { return errors.New("offline") }
func TestSFXRestart(t *testing.T) {
	for _, phase := range []string{"settle", "refund", "poll", "unknown", "reserve"} {
		t.Run(phase, func(t *testing.T) {
			e, a := setupFX(t)
			g := e.gw
			g.opt.Billing = interrupted{MembershipBilling{e.mem}}
			var calls atomic.Int32
			g.sfx.submit = func(_ context.Context, in sfxseed.Input) (sfxseed.Result, error) {
				calls.Add(1)
				switch phase {
				case "refund":
					return sfxseed.Result{Status: "ready", Outputs: []sfxseed.Output{{MIME: "audio/wav", DataBase64: "ZGF0YQ=="}}}, nil
				case "poll":
					return sfxseed.Result{JobID: "remote"}, context.DeadlineExceeded
				case "unknown":
					return sfxseed.Result{}, context.DeadlineExceeded
				}
				return mockAudio(in), nil
			}
			var id string
			if phase == "reserve" {
				owner := digest([]string{"alice", ""})
				id = digest([]string{owner, a.RequestID})
				q, _ := g.quoteFor(a.sfxSpec, owner)
				j := &sfxJob{ID: id, User: "alice", Hash: digest(a), Input: a, Phase: "reserve", sfxQuote: q}
				if err := g.insertJob(j); err != nil {
					t.Fatal(err)
				}
				if _, _, err := g.opt.Billing.(stableBilling).ReserveOnce("alice", "", "cutgw.sfx.text", "cutgw_sfx_"+id, q.Max); err != nil {
					t.Fatal(err)
				}
			} else {
				id = callFX(t, g, "alice", "", sfxPath+"jobs", a, 200)["jobId"].(string)
			}
			if got := idleFX(t, g, id).Phase; got != phase {
				t.Fatal(got)
			}
			checkFX(t, g, 9600000)
			g.Close()
			mem, err := membership.NewEngine(filepath.Join(e.dir, "mem"))
			if err != nil {
				t.Fatal(err)
			}
			st, err := NewStore(e.dir, "")
			if err != nil {
				t.Fatal(err)
			}
			opt := g.opt
			opt.Billing = MembershipBilling{mem}
			h := New(st, opt)
			if err = h.initQueue(); err != nil {
				t.Fatal(err)
			}
			defer h.Close()
			h.sfx.submit = g.sfx.submit
			h.sfx.query = func(_ context.Context, in sfxseed.Input, provider string) (sfxseed.Result, error) {
				if phase == "unknown" {
					return sfxseed.Result{}, context.DeadlineExceeded
				}
				if provider != "remote" {
					t.Error("missing remote ID")
				}
				return mockAudio(in), nil
			}
			h.reconcile()
			j := idleFX(t, h, id)
			if phase == "unknown" {
				if j.Phase != "unknown" {
					t.Fatal(j.Phase)
				}
				p := "/admin/sfx/confirm-failed/" + id
				callFX(t, h, "alice", "", p, map[string]string{"evidence": "ticket"}, 403)
				callFX(t, h, "admin", "", p, map[string]string{"evidence": "ticket"}, 200)
				callFX(t, h, "admin", "", p, map[string]string{"evidence": "ticket"}, 409)
				j = idleFX(t, h, id)
			}
			if phase == "refund" || phase == "unknown" {
				if j.Phase != "failed" {
					t.Fatal(j.Phase)
				}
				checkFX(t, h, 10000000)
			} else {
				if j.Phase != "ready" || j.Due != 400000 {
					t.Fatal(j.Phase, j.Due)
				}
				checkFX(t, h, 9600000)
			}
			if calls.Load() != 1 {
				t.Fatal("replayed provider")
			}
			if err = h.advance(id); err != nil {
				t.Fatal(err)
			}
		})
	}
}
func TestSFXTeamTracks(t *testing.T) {
	e, a := setupFX(t)
	g := e.gw
	team, err := e.mem.CreateTeam("admin", true, membership.CreateTeamInput{Name: "audio", LeaderUserID: "alice", AdminGrantPoints: 10, DiscountBps: 5000})
	if err != nil {
		t.Fatal(err)
	}
	a.Mode = "separate"
	a.ServiceID = a.Mode
	a.Tracks = 3
	a.MIME = "audio/wav"
	a.MediaBase64 = mockAudio(sfxseed.Input{DurationUs: a.DurationUs, Tracks: 1}).Outputs[0].DataBase64
	a.QuoteID = callFX(t, g, "alice", team.ID, sfxPath+"quotes", a.sfxSpec, 200)["quoteId"].(string)
	id := callFX(t, g, "alice", team.ID, sfxPath+"jobs", a, 200)["jobId"].(string)
	j := idleFX(t, g, id)
	if j.Phase != "ready" || len(j.Outputs) != 3 || j.Due != 600000 {
		t.Fatal(j.Phase, j.Due)
	}
	v, _, err := e.mem.GetTeamDetail("alice", false, team.ID)
	if err != nil || v.PoolAvailableMicros != 9400000 || v.PoolReservedMicros != 0 {
		t.Fatal(v, err)
	}
	checkFX(t, g, 10000000)
}
func TestSFXVideo(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg unavailable")
	}
	e, a := setupFX(t)
	g := e.gw
	a.Mode = "video"
	a.ServiceID = a.Mode
	a.MIME = "video/mp4"
	a.QuoteID = callFX(t, g, "alice", "", sfxPath+"quotes", a.sfxSpec, 200)["quoteId"].(string)
	for _, audio := range []bool{true, false} {
		path := filepath.Join(t.TempDir(), "proxy.mp4")
		args := []string{"-v", "error", "-f", "lavfi", "-i", "color=black:s=64x64:r=25"}
		if audio {
			args = append(args, "-f", "lavfi", "-i", "anullsrc")
		}
		args = append(args, "-t", "4", "-c:v", "libx264", path)
		if b, e := exec.Command(ff, args...).CombinedOutput(); e != nil {
			t.Fatal(e, string(b))
		}
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		a.MediaBase64 = base64.StdEncoding.EncodeToString(b)
		if audio {
			callFX(t, g, "alice", "", sfxPath+"jobs", a, 400)
			continue
		}
		if videoProxy(b, 1000000) {
			t.Fatal("duration mismatch")
		}
		id := callFX(t, g, "alice", "", sfxPath+"jobs", a, 200)["jobId"].(string)
		if j := idleFX(t, g, id); j.Phase != "ready" || j.Input.MediaBase64 != "" {
			t.Fatal(j.Phase)
		}
	}
	checkFX(t, g, 9600000)
}
func TestSFXProduction(t *testing.T) {
	e, a := setupFX(t)
	st, err := NewStore(e.dir, "")
	if err != nil {
		t.Fatal(err)
	}
	opt := e.gw.opt
	opt.AllowMockSFX = false
	g := New(st, opt)
	defer g.Close()
	rt, _, err := st.Resolve(KindSFX, "text")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = st.Upsert(rt); err == nil {
		t.Fatal("accepted mock route")
	}
	callFX(t, g, "alice", "", sfxPath+"quotes", a.sfxSpec, 422)
	callFX(t, g, "alice", "", sfxPath+"jobs", a, 409)
	rt.BaseURL = "https://example.org"
	rt.Model = "prod"
	rt.APIKey = "secret"
	if _, err = st.Upsert(rt); err == nil {
		t.Fatal("accepted untrusted host")
	}
	rt.BaseURL = seedURL
	if _, err = st.Upsert(rt); err != nil {
		t.Fatal(err)
	}
	callFX(t, g, "alice", "", sfxPath+"quotes", a.sfxSpec, 200)
	rt.Mode = "video"
	rt.ID = "video"
	t.Setenv("CUT_SFX_STAGE_URL", "")
	if _, err = st.Upsert(rt); err != nil {
		t.Fatal(err)
	}
	a.Mode = "video"
	a.ServiceID = "video"
	callFX(t, g, "alice", "", sfxPath+"quotes", a.sfxSpec, 422)
	checkFX(t, g, 10000000)
}
func TestSFXMissingStemAndCap(t *testing.T) {
	e, a := setupFX(t)
	g := e.gw
	a.Mode = "separate"
	a.ServiceID = a.Mode
	a.Tracks = 2
	a.MIME = "audio/wav"
	full := mockAudio(sfxseed.Input{Tracks: 1, DurationUs: a.DurationUs})
	a.MediaBase64 = full.Outputs[0].DataBase64
	g.sfx.submit = func(context.Context, sfxseed.Input) (sfxseed.Result, error) { return full, nil }
	a.QuoteID = callFX(t, g, "alice", "", sfxPath+"quotes", a.sfxSpec, 200)["quoteId"].(string)
	id := callFX(t, g, "alice", "", sfxPath+"jobs", a, 200)["jobId"].(string)
	if j := idleFX(t, g, id); j.Phase != "failed" || len(j.Outputs) > 0 {
		t.Fatal(j.Phase)
	}
	checkFX(t, g, 10000000)
	a.Tracks = 1
	a.RequestID = "new"
	g.sfx.submit = func(context.Context, sfxseed.Input) (sfxseed.Result, error) {
		return mockAudio(sfxseed.Input{Tracks: 1, DurationUs: 8000000}), nil
	}
	a.QuoteID = callFX(t, g, "alice", "", sfxPath+"quotes", a.sfxSpec, 200)["quoteId"].(string)
	id = callFX(t, g, "alice", "", sfxPath+"jobs", a, 200)["jobId"].(string)
	if j := idleFX(t, g, id); j.Phase != "ready" || j.Due != j.Max {
		t.Fatal(j.Phase, j.Due)
	}
	checkFX(t, g, 9600000)
}
