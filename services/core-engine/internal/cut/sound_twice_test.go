package cut

import (
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// 同一段还没做完时，再下单一律挡住：不冻结、不扣费。同时到的也只成一个。
func TestSoundSameSpotOnce(t *testing.T) {
	for _, action := range []string{"design", "split"} {
		t.Run(action, func(t *testing.T) {
			f := newFakeSound(t)
			f.hold = true
			e := soundEngine(t, t.TempDir())
			p, clip := soundProject(t, e)
			f.login(e, "u1")
			quote := func(kinds ...string) *SoundQuote {
				q, err := e.Sound.Quote(soundQuoteArgs{ProjectID: p.ID, Rev: p.Rev, Action: action, Scope: "clip", ClipID: clip, Kinds: kinds})
				if err != nil {
					t.Fatal(err)
				}
				return q
			}
			// 十二份报价、十二个请求号，同时到
			const n = 12
			args := make([]soundJobArgs, n)
			for i := range args {
				args[i] = soundJobArgs{ProjectID: p.ID, Rev: p.Rev, QuoteID: quote("fx", "music").QuoteID, RequestID: fmt.Sprint("r", i)}
			}
			var wg sync.WaitGroup
			var mu sync.Mutex
			var made []*LocalJob
			var won soundJobArgs
			blocked := map[string]int{}
			go1 := make(chan struct{})
			for _, a := range args {
				wg.Go(func() {
					<-go1
					j, err := e.Sound.Create(a)
					mu.Lock()
					defer mu.Unlock()
					var run *soundRunning
					switch {
					case err == nil:
						made, won = append(made, j), a
					case errors.As(err, &run):
						blocked[run.JobID]++
					default:
						t.Error(err)
					}
				})
			}
			close(go1)
			wg.Wait()
			if len(made) != 1 || blocked[made[0].JobID] != n-1 {
				t.Fatalf("成了 %d 个，挡住 %v", len(made), blocked)
			}
			// 同一个请求号重发，还是原来那个
			if j, err := e.Sound.Create(won); err != nil || j.JobID != made[0].JobID {
				t.Fatal("重发要返回原任务", err)
			}
			// 接口：409、代码和正在做的任务号
			s := NewServer(e, "tok", "")
			var late soundJobArgs
			for _, a := range args {
				if a.RequestID != won.RequestID {
					late = a
				}
			}
			r := httptest.NewRequest("POST", "/api/cut/sound/jobs", strings.NewReader(string(mustJSON(late))))
			r.Header.Set("X-Cut-Token", "tok")
			r.Header.Set(uiKeyHeader, s.uiKey)
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, r)
			if out := w.Body.String(); w.Code != 409 || !strings.Contains(out, `"same_running"`) || !strings.Contains(out, made[0].JobID) {
				t.Fatal(w.Code, out)
			}
			// 画面在时间线上挪走，还是那一段
			now, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{mustOp("move_clip", map[string]any{"clipId": clip, "startUs": 20 * Second})})
			if err != nil {
				t.Fatal(err)
			}
			q, err := e.Sound.Quote(soundQuoteArgs{ProjectID: p.ID, Rev: now.Rev, Action: action, Scope: "clip", ClipID: clip, Kinds: []string{"fx"}})
			if err != nil {
				t.Fatal(err)
			}
			moved := soundJobArgs{ProjectID: p.ID, Rev: now.Rev, QuoteID: q.QuoteID, RequestID: "moved"}
			var run *soundRunning
			if _, err := e.Sound.Create(moved); !errors.As(err, &run) {
				t.Fatal("挪动后要认得是同一段", err)
			}
			// 明确确认才放行，刚才的报价还能用
			moved.ConfirmDuplicate = true
			two, err := e.Sound.Create(moved)
			if err != nil || two.JobID == made[0].JobID {
				t.Fatal("确认后要能另做一份", err)
			}
			f.set(func() { f.hold = false })
			waitSound(t, e, made[0].JobID, isStep(soundDone))
			waitSound(t, e, two.JobID, isStep(soundDone))
			if f.made() != 2 {
				t.Fatal("服务端单数不对", f.made())
			}
		})
	}
}

// 声音挪到别处以后再生成一版：换到新位置的画面上下单，时间和正在做的不重叠，也要认得是同一个设计。
func TestSoundRegenerateMovedOnce(t *testing.T) {
	f := newFakeSound(t)
	e := soundEngine(t, t.TempDir())
	p, clip := soundProject(t, e)
	f.login(e, "u1")
	one := order(t, e, p, "design", clip, "r1", "keep", "fx", "music")
	waitSound(t, e, one.JobID, isStep(soundDone))
	p = project(t, e, p.ID)
	var ops []Op
	for _, x := range p.soundPieces(one.DesignID) {
		ops = append(ops, mustOp("move_clip", map[string]any{"clipId": x.c.ID, "startUs": 30 * Second}))
	}
	p, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", ops)
	if err != nil {
		t.Fatal(err)
	}
	f.set(func() { f.hold = true })
	start := one.StartUs
	args := func(id string, from, to int64) soundJobArgs {
		q, err := e.Sound.Quote(soundQuoteArgs{ProjectID: p.ID, Rev: p.Rev, Action: "design", Scope: "range", StartUs: from, EndUs: to, Kinds: []string{"fx", "music"}})
		if err != nil {
			t.Fatal(err)
		}
		return soundJobArgs{ProjectID: p.ID, Rev: p.Rev, QuoteID: q.QuoteID, RequestID: id, ReplaceDesignID: one.DesignID}
	}
	var all []soundJobArgs
	for i := range 12 {
		all = append(all, args(fmt.Sprint("m", i), start, start+5*Second))
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	var made []*LocalJob
	gate := make(chan struct{})
	for _, a := range all {
		wg.Go(func() {
			<-gate
			j, err := e.Sound.Create(a)
			var run *soundRunning
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				made = append(made, j)
			} else if !errors.As(err, &run) {
				t.Error(err)
			}
		})
	}
	close(gate)
	wg.Wait()
	if len(made) != 1 || made[0].DesignID != one.DesignID || made[0].Version != 2 {
		t.Fatalf("应该只多一单 %s", mustJSON(made))
	}
	// 主画面往后加长一段，在不重叠的位置上再下单
	var media string
	for _, tr := range p.Tracks {
		for _, c := range tr.Clips {
			if c.ID == clip {
				media = c.MediaID
			}
		}
	}
	p, _, err = e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{mustOp("add_clip", map[string]any{"mediaId": media, "startUs": 30 * Second})})
	if err != nil {
		t.Fatal(err)
	}
	var run *soundRunning
	far := args("far", 30*Second, 35*Second)
	if _, err := e.Sound.Create(far); !errors.As(err, &run) || run.JobID != made[0].JobID {
		t.Fatal("位置不重叠也要认得是同一个设计", err)
	}
	// 不是换这个设计的，位置又不重叠，照常能做
	far.ReplaceDesignID = ""
	if _, err := e.Sound.Create(far); err != nil {
		t.Fatal(err)
	}
	f.set(func() { f.hold = false })
	waitSound(t, e, made[0].JobID, isStep(soundDone))
}

// 旧账号的任务停着等登录：换了账号的人要知道是谁的、怎么办，确认后能用自己的账号做。
func TestSoundRunningOtherAccount(t *testing.T) {
	f := newFakeSound(t)
	f.hold = true
	e := soundEngine(t, t.TempDir())
	p, clip := soundProject(t, e)
	f.login(e, "u1")
	old := order(t, e, p, "design", clip, "r1", "keep", "fx")
	f.login(e, "u2")
	waitSound(t, e, old.JobID, func(j *LocalJob) bool { return j.Paused && j.Error.Code == "other_account" })
	q, err := e.Sound.Quote(soundQuoteArgs{ProjectID: p.ID, Rev: p.Rev, Action: "design", Scope: "clip", ClipID: clip, Kinds: []string{"fx"}})
	if err != nil {
		t.Fatal(err)
	}
	a := soundJobArgs{ProjectID: p.ID, Rev: p.Rev, QuoteID: q.QuoteID, RequestID: "r2"}
	var run *soundRunning
	if _, err = e.Sound.Create(a); !errors.As(err, &run) || !run.Other || !strings.Contains(run.Error(), "另一个账号") {
		t.Fatal("要说清楚是另一个账号的", err)
	}
	a.ConfirmDuplicate = true
	mine, err := e.Sound.Create(a)
	if err != nil {
		t.Fatal(err)
	}
	// 自己的也在做了：再点先指给自己的那个
	q, _ = e.Sound.Quote(soundQuoteArgs{ProjectID: p.ID, Rev: p.Rev, Action: "design", Scope: "clip", ClipID: clip, Kinds: []string{"fx"}})
	if _, err = e.Sound.Create(soundJobArgs{ProjectID: p.ID, Rev: p.Rev, QuoteID: q.QuoteID, RequestID: "r3"}); !errors.As(err, &run) || run.Other || run.JobID != mine.JobID {
		t.Fatal("要先认自己账号的任务", err)
	}
	f.set(func() { f.hold = false })
	waitSound(t, e, mine.JobID, isStep(soundDone))
	f.login(e, "u1")
	waitSound(t, e, old.JobID, isStep(soundDone))
}
