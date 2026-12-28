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
