package soundgw_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	. "huahua-toolbox/core-engine/internal/soundgw"
	"huahua-toolbox/core-engine/internal/soundgw/soundmock"
)

const (
	start     = int64(1_000_000_000)
	base      = int64(2_400_001)
	perKind   = int64(1_200_001)
	secretAsk = "雨夜霓虹街-绝密要求"
)

var (
	clipOnce sync.Once
	clip     []byte
	key      = bytes.Repeat([]byte{7}, 32)
	five     = Kinds
)

func video(t *testing.T) []byte {
	t.Helper()
	clipOnce.Do(func() {
		file := filepath.Join(os.TempDir(), fmt.Sprintf("sd01-%d.mp4", os.Getpid()))
		defer os.Remove(file)
		if out, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc=size=640x360:rate=25:duration=4", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", file).CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
		clip, _ = os.ReadFile(file)
	})
	if len(clip) == 0 {
		t.Fatal("没有测试画面")
	}
	return clip
}

func order(id, user, request string, action Action, kinds ...Kind) Order {
	o := Order{ID: id, RequestID: request, UserID: user, Action: action, Kinds: kinds, DurationUs: 4_000_000}
	if action == Split {
		o.Lines = []Line{{ID: "split", Micros: perKind * int64(len(kinds))}}
	} else {
		o.Lines = []Line{{ID: "base", Micros: base}}
		for _, k := range kinds {
			o.Lines = append(o.Lines, Line{ID: string(k), Micros: perKind})
		}
	}
	for _, l := range o.Lines {
		o.TotalMicros += l.Micros
	}
	return o
}

// 每次对外调用都追加写进文件，杀进程后仍数得出。
type counted struct {
	Provider
	path string
}

func (c counted) mark(s string) {
	f, err := os.OpenFile(c.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err == nil {
		_, _ = f.WriteString(s)
		f.Close()
	}
}
func (c counted) Generate(ctx context.Context, in GenerateInput) (Audio, error) {
	c.mark("g")
	return c.Provider.Generate(ctx, in)
}
func (c counted) Separate(ctx context.Context, in SeparateInput) ([]Audio, error) {
	c.mark("s")
	return c.Provider.Separate(ctx, in)
}

type rig struct {
	Jobs
	provider *soundmock.Provider
	ledger   *soundmock.Ledger
	dir      string
}

func openRig(t *testing.T, dir string, f soundmock.Faults, tune func(*Options)) *rig {
	t.Helper()
	ledger, err := soundmock.OpenLedger(filepath.Join(dir, "ledger.json"), start, 850_000)
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{provider: soundmock.NewProvider(f), ledger: ledger, dir: dir}
	o := Options{Dir: dir, Key: key, Provider: counted{r.provider, filepath.Join(dir, "calls")}, Ledger: ledger, Drain: 50 * time.Millisecond,
		Cost: func() Cost { return Cost{GenerateE6: 6_000_000, SplitE6: 350_000} }}.Tune(nil, nil, time.Millisecond)
	if tune != nil {
		tune(&o)
	}
	if r.Jobs, err = NewJobs(o); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	return r
}

func ok() soundmock.Faults { return soundmock.Faults{Generate: "ok", Split: "ok"} }

func (r *rig) wait(t *testing.T, user, id string) Job {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(3 * time.Millisecond) {
		j, err := r.Get(t.Context(), user, id)
		if err != nil {
			t.Fatal(err)
		}
		if j.Status == Ready || j.Status == Partial || j.Status == Failed {
			return j
		}
	}
	t.Fatal("任务没有结束")
	return Job{}
}

func kindsOf(j Job) string {
	var s []string
	for _, t := range j.Tracks {
		s = append(s, string(t.Kind))
	}
	return strings.Join(s, ",")
}

// reconcile：每一笔都有结局，余额等于初始减去各笔实扣。
func (r *rig) reconcile(t *testing.T, users ...string) {
	t.Helper()
	spent := map[string]int64{}
	for _, e := range r.ledger.Entries() {
		if e.State == "active" || e.Charged < 0 || e.Charged > e.Reserved || e.State == "refunded" && e.Charged != 0 {
			t.Errorf("账目不对：%+v", e)
		}
		spent[e.User] += e.Charged
	}
	for _, u := range users {
		if got := r.ledger.Balance(u); got != start-spent[u] {
			t.Errorf("%s 余额 %d，应为 %d", u, got, start-spent[u])
		}
	}
}

// 账本和任务库各自独立地用同一套整数公式，这里再独立算一遍。
func up(a, b, c int64) int64 { return (a*b + c - 1) / c }

func TestOutcomes(t *testing.T) {
	v := video(t)
	full := order("x", "u", "x", Design, five...).TotalMicros
	reserved := up(full, 85, 100)
	for _, c := range []struct {
		name     string
		f        soundmock.Faults
		kinds    []Kind
		status   Status
		tracks   string
		charged  int64
		calls    string
		review   bool
		costE6   int64
		failCode string
	}{
		{"全部成功", ok(), five, Ready, "full,fx,foley,music,voice,ambience", reserved, "gs", false, 400_000 + 116_666, ""},
		{"单类不拆", ok(), []Kind{Foley}, Ready, "foley", up(base+perKind, 85, 100), "g", false, 400_000, ""},
		{"生成被拒", soundmock.Faults{Generate: "reject", Split: "ok"}, five, Failed, "", 0, "g", false, 0, "rejected"},
		{"生成不确定", soundmock.Faults{Generate: "uncertain", Split: "ok"}, five, Failed, "", 0, "g", true, 400_000, "no_result"},
		{"拆分拒绝一次", soundmock.Faults{Generate: "ok", Split: "reject-once"}, five, Ready, "full,fx,foley,music,voice,ambience", reserved, "gss", false, 400_000 + 116_666, ""},
		{"拆分两次被拒", soundmock.Faults{Generate: "ok", Split: "reject"}, five, Partial, "full", up(reserved, base, full), "gss", false, 400_000, "split_failed"},
		{"拆分不确定", soundmock.Faults{Generate: "ok", Split: "uncertain"}, five, Partial, "full", up(reserved, base, full), "gs", true, 400_000 + 116_666, "split_failed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := openRig(t, t.TempDir(), c.f, nil)
			o := order("job1", "u", "r1", Design, c.kinds...)
			if _, err := r.Create(t.Context(), o, secretAsk, v); err != nil {
				t.Fatal(err)
			}
			j := r.wait(t, "u", "job1")
			if j.Status != c.status || kindsOf(j) != c.tracks || j.ChargedMicros != c.charged {
				t.Fatalf("得到 %s %q 扣 %d", j.Status, kindsOf(j), j.ChargedMicros)
			}
			if (j.Error == nil) != (c.failCode == "") || j.Error != nil && j.Error.Code != c.failCode {
				t.Fatalf("错误 %+v", j.Error)
			}
			if b, _ := os.ReadFile(filepath.Join(r.dir, "calls")); string(b) != c.calls {
				t.Fatalf("调用 %q", b)
			}
			a, err := r.Recent(t.Context(), "", "", 10)
			if err != nil || len(a) != 1 || a[0].NeedsReview != c.review || a[0].CostYuanE6 != c.costE6 {
				t.Fatalf("后台 %+v %v", a, err)
			}
			for state, want := range map[string]bool{"failed": c.status == Failed, "review": c.review} {
				if list, err := r.Recent(t.Context(), "", state, 10); err != nil || (len(list) == 1) != want {
					t.Fatalf("筛选 %s：%d 条 %v", state, len(list), err)
				}
			}
			for _, tr := range j.Tracks {
				a, err := r.Track(t.Context(), "u", "job1", tr.Kind)
				if err != nil || int64(len(a.Data)) != tr.Bytes {
					t.Fatal(err)
				}
			}
			r.reconcile(t, "u")
			clean(t, r.dir, len(j.Tracks))
		})
	}
}

// clean：画面已删，库和文件里找不到明文要求，文件数正好等于交付的声音。
func clean(t *testing.T, dir string, audio int) {
	t.Helper()
	files, _ := os.ReadDir(filepath.Join(dir, "sound-audio"))
	if len(files) != audio {
		t.Errorf("留下 %d 个文件，应为 %d", len(files), audio)
	}
	for _, f := range files {
		b, _ := os.ReadFile(filepath.Join(dir, "sound-audio", f.Name()))
		if strings.HasSuffix(f.Name(), ".media") || bytes.Contains(b, []byte("WAVEfmt")) {
			t.Errorf("%s 没清理或没加密", f.Name())
		}
	}
	b, _ := os.ReadFile(filepath.Join(dir, "sound.sqlite"))
	if bytes.Contains(b, []byte(secretAsk)) || len(b) == 0 {
		t.Error("任务库里有明文")
	}
}

func TestSplitAction(t *testing.T) {
	v := video(t)
	r := openRig(t, t.TempDir(), ok(), nil)
	if _, err := r.Create(t.Context(), order("a", "u", "a", Design, Music, Voice), "", v); err != nil {
		t.Fatal(err)
	}
	r.wait(t, "u", "a")
	full, err := r.Track(t.Context(), "u", "a", Full)
	if err != nil {
		t.Fatal(err)
	}
	for i, mode := range []string{"ok", "reject", "uncertain"} {
		_ = r.provider.Set(soundmock.Faults{Generate: "ok", Split: mode})
		id := fmt.Sprintf("s%d", i)
		if _, err = r.Create(t.Context(), order(id, "u", id, Split, Music, Voice), "", full.Data); err != nil {
			t.Fatal(err)
		}
		j := r.wait(t, "u", id)
		if mode == "ok" && (j.Status != Ready || kindsOf(j) != "music,voice" || j.ChargedMicros != j.ReservedMicros) ||
			mode != "ok" && (j.Status != Failed || j.ChargedMicros != 0) {
			t.Fatalf("%s %+v", mode, j)
		}
	}
	r.reconcile(t, "u")
}

func TestSameRequestOnce(t *testing.T) {
	v := video(t)
	r := openRig(t, t.TempDir(), ok(), nil)
	var wg sync.WaitGroup
	ids := make([]string, 20)
	for i := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			j, err := r.Create(t.Context(), order(fmt.Sprintf("job%d", i), "u", "same", Design, five...), "", v)
			if err != nil {
				t.Error(err)
			}
			ids[i] = j.ID
		}()
	}
	wg.Wait()
	for _, id := range ids {
		if id == "" || id != ids[0] {
			t.Fatal("出现了两单", ids)
		}
	}
	r.wait(t, "u", ids[0])
	if g, s := r.provider.Calls(); g != 1 || s != 1 || len(r.ledger.Entries()) != 1 {
		t.Fatal(g, s, r.ledger.Entries())
	}
	if _, err := r.Create(t.Context(), order("other", "u", "same", Design, five...), "变了", v); !errors.Is(err, ErrConflict) {
		t.Fatal("内容变了没有拒绝", err)
	}
	if _, err := r.Create(t.Context(), order(ids[0], "u", "again", Design, five...), "", v); !errors.Is(err, ErrConflict) {
		t.Fatal("同一报价用了两次", err)
	}
	// 别的用户用同一个 requestId 互不影响，也看不到别人的任务。
	if _, err := r.Create(t.Context(), order("mine", "v", "same", Design, FX), "", v); err != nil {
		t.Fatal(err)
	}
	r.wait(t, "v", "mine")
	for _, err := range []error{second(r.Get(t.Context(), "v", ids[0])), second(r.Track(t.Context(), "v", ids[0], Full)), r.Ack(t.Context(), "v", ids[0]), second(r.Get(t.Context(), "", ids[0]))} {
		if !errors.Is(err, ErrNotFound) {
			t.Fatal("越权", err)
		}
	}
	r.reconcile(t, "u", "v")
}

func second[T any](_ T, err error) error { return err }

func TestInsufficientAndInvalid(t *testing.T) {
	v := video(t)
	r := openRig(t, t.TempDir(), ok(), nil)
	o := order("p", "poor", "p", Design, five...)
	need := up(o.TotalMicros, 85, 100)
	_ = r.ledger.SetBalance("poor", need-1)
	for range 2 {
		if _, err := r.Create(t.Context(), o, "", v); !errors.Is(err, ErrInsufficient) {
			t.Fatal(err)
		}
	}
	if j, err := r.ByRequest(t.Context(), "poor", "p"); err != nil || j.Status != Failed || j.Error.Code != "insufficient" {
		t.Fatal(j, err)
	}
	clean(t, r.dir, 0)
	_ = r.ledger.SetBalance("poor", need)
	if _, err := r.Create(t.Context(), order("p2", "poor", "p2", Design, five...), "", v); err != nil {
		t.Fatal(err)
	}
	if j := r.wait(t, "poor", "p2"); j.Status != Ready || r.ledger.Balance("poor") != 0 {
		t.Fatal(j.Status, r.ledger.Balance("poor"))
	}
	for name, change := range map[string]func(*Order){
		"时长不符":  func(o *Order) { o.DurationUs = 5_000_000 },
		"顺序不对":  func(o *Order) { o.Kinds = []Kind{Foley, FX} },
		"重复":    func(o *Order) { o.Kinds = []Kind{FX, FX} },
		"不能选完整": func(o *Order) { o.Kinds = []Kind{Full} },
		"总价不符":  func(o *Order) { o.TotalMicros++ },
		"路径":    func(o *Order) { o.ID = "../x" },
		"拿画面拆分": func(o *Order) { o.Action = Split },
	} {
		o := order("bad", "u", name, Design, FX, Foley)
		change(&o)
		if _, err := r.Create(t.Context(), o, "", v); !errors.Is(err, ErrInvalid) {
			t.Error(name, err)
		}
	}
	if len(r.ledger.Entries()) != 1 {
		t.Fatal("无效请求冻结了积分")
	}
}

func TestLimitsAndQueue(t *testing.T) {
	v := video(t)
	f := ok()
	f.GenerateMs = 250
	r := openRig(t, t.TempDir(), f, nil)
	for i := range 9 {
		u := fmt.Sprintf("u%d", i/3) // 三个账号各三单
		id := fmt.Sprintf("q%d", i)
		if _, err := r.Create(t.Context(), order(id, u, id, Design, FX), "", v); err != nil {
			t.Fatal(err)
		}
	}
	peak, queued := 0, false
	for {
		total, live := 0, 0
		for u := range 3 {
			list, err := r.Active(t.Context(), fmt.Sprintf("u%d", u))
			if err != nil {
				t.Fatal(err)
			}
			mine := 0
			for _, j := range list {
				live++
				if j.Status == Generating {
					mine++
				}
				queued = queued || j.Status == Queued
			}
			if mine > 2 {
				t.Fatal("一个账号同时跑了", mine)
			}
			total += mine
		}
		peak = max(peak, total)
		if live == 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if peak != 4 || !queued {
		t.Fatal("并发", peak, "看到排队", queued)
	}
	r.reconcile(t, "u0", "u1", "u2")
}

// flaky：前几次调用失败；一半情况下其实已经生效，只是没收到答复。
type flaky struct {
	*soundmock.Ledger
	n atomic.Int32
}

var errDown = errors.New("数据库忙")

func (f *flaky) Reserve(ctx context.Context, o Order) (string, int64, error) {
	if n := f.n.Add(1); n%3 != 0 {
		if n%3 == 2 {
			_, _, _ = f.Ledger.Reserve(ctx, o)
		}
		return "", 0, errDown
	}
	return f.Ledger.Reserve(ctx, o)
}
func (f *flaky) Settle(ctx context.Context, o Order, id string, m int64, d []string) (int64, error) {
	if n := f.n.Add(1); n%3 != 0 {
		if n%3 == 2 {
			_, _ = f.Ledger.Settle(ctx, o, id, m, d)
		}
		return 0, errDown
	}
	return f.Ledger.Settle(ctx, o, id, m, d)
}
func (f *flaky) Refund(ctx context.Context, id, why string) error {
	if n := f.n.Add(1); n%3 != 0 {
		if n%3 == 2 {
			_ = f.Ledger.Refund(ctx, id, why)
		}
		return errDown
	}
	return f.Ledger.Refund(ctx, id, why)
}

func TestLedgerRetries(t *testing.T) {
	v := video(t)
	r := openRig(t, t.TempDir(), ok(), func(o *Options) { o.Ledger = &flaky{Ledger: o.Ledger.(*soundmock.Ledger)} })
	for i, mode := range []string{"ok", "reject", "uncertain", "ok"} {
		_ = r.provider.Set(soundmock.Faults{Generate: mode, Split: "ok"})
		id := fmt.Sprintf("f%d", i)
		if _, err := r.Create(t.Context(), order(id, "u", id, Design, FX, Music), "", v); err != nil {
			t.Fatal(err)
		}
		if j := r.wait(t, "u", id); (j.Status == Ready) != (mode == "ok") {
			t.Fatal(mode, j.Status, j.Error)
		}
	}
	if len(r.ledger.Entries()) != 4 {
		t.Fatal(r.ledger.Entries())
	}
	r.reconcile(t, "u")
}

type stubLedger struct {
	Ledger
	id      string
	err     error
	refunds atomic.Int32
}

func (l *stubLedger) Reserve(context.Context, Order) (string, int64, error) { return l.id, 5, l.err }
func (l *stubLedger) Refund(context.Context, string, string) error {
	l.refunds.Add(1)
	return nil
}

func TestReserveRefusals(t *testing.T) {
	v := video(t)
	for _, c := range []struct {
		l      *stubLedger
		want   error
		code   string
		review bool
	}{
		{&stubLedger{err: ErrRequote}, ErrRequote, "price_changed", false},
		{&stubLedger{id: "held", err: errDown}, nil, "billing", true},
		{&stubLedger{id: "held", err: ErrRequote}, nil, "price_changed", false},
		{&stubLedger{err: errDown}, nil, "billing", true},
	} {
		r := openRig(t, t.TempDir(), ok(), func(o *Options) { o.Ledger = c.l })
		if _, err := r.Create(t.Context(), order("a", "u", "a", Design, FX), "", v); !errors.Is(err, c.want) {
			t.Fatal(err)
		}
		j := r.wait(t, "u", "a")
		a, _ := r.Recent(t.Context(), "", "", 1)
		if j.Error.Code != c.code || a[0].NeedsReview != c.review || (c.l.id != "") != (c.l.refunds.Load() == 1) {
			t.Fatal(j.Error, a[0].NeedsReview, c.l.refunds.Load())
		}
		if g, _ := r.provider.Calls(); g != 0 {
			t.Fatal("没冻结就调用了供应商")
		}
	}
}

func TestAckAndExpiry(t *testing.T) {
	v := video(t)
	var skew atomic.Int64
	dir := t.TempDir()
	clock := func(o *Options) {
		*o = o.Tune(func() time.Time { return time.Now().Add(time.Duration(skew.Load())) }, nil, time.Millisecond)
	}
	f := ok()
	f.GenerateMs = 100
	r := openRig(t, dir, f, clock)
	for _, id := range []string{"a", "b"} {
		if _, err := r.Create(t.Context(), order(id, "u", id, Design, FX, Music), "", v); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Ack(t.Context(), "u", "a"); !errors.Is(err, ErrConflict) {
		t.Fatal("没做完就能确认", err)
	}
	r.wait(t, "u", "a")
	r.wait(t, "u", "b")
	for range 2 {
		if err := r.Ack(t.Context(), "u", "a"); err != nil {
			t.Fatal(err)
		}
	}
	if err := second(r.Track(t.Context(), "u", "a", Full)); !errors.Is(err, ErrExpired) {
		t.Fatal(err)
	}
	clean(t, dir, 3)
	skew.Store(int64(23*time.Hour + 50*time.Minute))
	Expire(r.Jobs)
	if err := second(r.Track(t.Context(), "u", "b", Music)); err != nil {
		t.Fatal("提前删了", err)
	}
	skew.Store(int64(24*time.Hour + time.Second))
	Expire(r.Jobs)
	if err := second(r.Track(t.Context(), "u", "b", Music)); !errors.Is(err, ErrExpired) {
		t.Fatal(err)
	}
	clean(t, dir, 0)
}

func TestCloseDuringCall(t *testing.T) {
	v := video(t)
	dir := t.TempDir()
	f := ok()
	f.GenerateMs = 60_000
	r := openRig(t, dir, f, nil)
	if _, err := r.Create(t.Context(), order("a", "u", "a", Design, five...), "", v); err != nil {
		t.Fatal(err)
	}
	for g := 0; g == 0; g, _ = r.provider.Calls() {
		time.Sleep(time.Millisecond)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	r = openRig(t, dir, ok(), nil)
	if j := r.wait(t, "u", "a"); j.Status != Failed || j.Error.Code != "no_result" {
		t.Fatal(j)
	}
	if g, _ := r.provider.Calls(); g != 0 {
		t.Fatal("重发了")
	}
	r.reconcile(t, "u")
}

// 在每个关键位置真的杀掉进程，再用同一个目录启动，核对结果、调用次数和积分。
func TestKillEverywhere(t *testing.T) {
	if point := os.Getenv("SD01_KILL"); point != "" {
		killChild(t, point)
		return
	}
	v := video(t)
	media := filepath.Join(t.TempDir(), "v.mp4")
	if err := os.WriteFile(media, v, 0o600); err != nil {
		t.Fatal(err)
	}
	total := order("x", "u", "x", Design, five...).TotalMicros
	all := up(total, 85, 100)
	part := up(all, base, total)
	for _, c := range []struct {
		point, mode string
		status      Status
		calls       string
		charged     int64
		review      bool
	}{
		{"inserted", "ok/ok", Ready, "gs", all, false},
		{"reserve:before", "ok/ok", Ready, "gs", all, false},
		{"reserve:after", "ok/ok", Ready, "gs", all, false},
		{"generate:before", "ok/ok", Failed, "", 0, true},
		{"generate:after", "ok/ok", Failed, "g", 0, true},
		{"generate:saved", "ok/ok", Failed, "g", 0, true},
		{"generate:committed", "ok/ok", Ready, "gs", all, false},
		{"split1:before", "ok/ok", Partial, "g", part, true},
		{"split1:after", "ok/ok", Partial, "gs", part, true},
		{"split:saved", "ok/ok", Partial, "gs", part, true},
		{"split:committed", "ok/ok", Ready, "gs", all, false},
		{"split2:before", "ok/reject-once", Partial, "gs", part, true},
		{"split2:after", "ok/reject-once", Partial, "gss", part, true},
		{"settle:before", "ok/ok", Ready, "gs", all, false},
		{"settle:after", "ok/ok", Ready, "gs", all, false},
		{"settle:after", "ok/reject", Partial, "gss", part, false},
		{"refund:before", "reject/ok", Failed, "g", 0, false},
		{"refund:after", "reject/ok", Failed, "g", 0, false},
		{"refund:after", "uncertain/ok", Failed, "g", 0, true},
	} {
		t.Run(c.point+" "+c.mode, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			cmd := exec.Command(os.Args[0], "-test.run=^TestKillEverywhere$", "-test.timeout=30s")
			cmd.Env = append(os.Environ(), "SD01_KILL="+c.point, "SD01_DIR="+dir, "SD01_MODE="+c.mode, "SD01_MEDIA="+media)
			out, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(out), "KILL "+c.point) {
				t.Fatalf("没有在这个位置停下：%v\n%s", err, out)
			}
			for round := range 2 { // 第二次重启不应再有任何变化
				r := openRig(t, dir, ok(), nil)
				j := r.wait(t, "u", "job1")
				b, _ := os.ReadFile(filepath.Join(dir, "calls"))
				a, _ := r.Recent(t.Context(), "", "", 1)
				if j.Status != c.status || string(b) != c.calls || j.ChargedMicros != c.charged || a[0].NeedsReview != c.review {
					t.Fatalf("第 %d 次：%s 调用 %q 扣 %d 待核对 %v", round+1, j.Status, b, j.ChargedMicros, a[0].NeedsReview)
				}
				if e := r.ledger.Entries(); len(e) != 1 || r.ledger.Balance("u") != start-c.charged {
					t.Fatal(e)
				}
				// 客户端拿同一个请求再提交，得到的是原来那一单。
				if again, err := r.Create(t.Context(), order("new", "u", "r1", Design, five...), secretAsk, v); err != nil || again.ID != "job1" {
					t.Fatal(again.ID, err)
				}
				r.reconcile(t, "u")
				clean(t, dir, len(j.Tracks))
				r.Close()
			}
		})
	}
}

func killChild(t *testing.T, point string) {
	g, s, _ := strings.Cut(os.Getenv("SD01_MODE"), "/")
	v, err := os.ReadFile(os.Getenv("SD01_MEDIA"))
	if err != nil {
		t.Fatal(err)
	}
	r := openRig(t, os.Getenv("SD01_DIR"), soundmock.Faults{Generate: g, Split: s}, func(o *Options) {
		*o = o.Tune(nil, func(at string) {
			if at == point {
				os.Stdout.WriteString("KILL " + point + "\n")
				p, _ := os.FindProcess(os.Getpid())
				_ = p.Kill()
				select {}
			}
		}, time.Millisecond)
	})
	_, _ = r.Create(t.Context(), order("job1", "u", "r1", Design, five...), secretAsk, v)
	r.wait(t, "u", "job1")
	time.Sleep(time.Second)
}

// 正式程序不引用模拟供应商。
func TestFormalBinariesHaveNoMock(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "../../cmd/core-engine", "../../cmd/cut-engine").Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "soundmock") {
		t.Fatal("正式程序引用了模拟供应商")
	}
}

// 拆出来全静音的类：不交付、不收费；全部静音当作没拆成。
func TestEmptyTracks(t *testing.T) {
	v := video(t)
	r := openRig(t, t.TempDir(), ok(), nil)
	total := order("x", "u", "x", Design, five...).TotalMicros
	all := up(total, 85, 100)
	run := func(id string, action Action, media []byte, kinds []Kind, silent ...Kind) Job {
		t.Helper()
		f := ok()
		f.Silent = silent
		if err := r.provider.Set(f); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Create(t.Context(), order(id, "u", id, action, kinds...), "", media); err != nil {
			t.Fatal(err)
		}
		return r.wait(t, "u", id)
	}
	j := run("a", Design, v, five, Voice, FX)
	if j.Status != Ready || kindsOf(j) != "full,foley,music,ambience" || fmt.Sprint(j.Empty) != "[fx voice]" || j.ChargedMicros != up(all, total-2*perKind, total) {
		t.Fatal(j)
	}
	if err := second(r.Track(t.Context(), "u", "a", Voice)); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if j = run("b", Design, v, five, five...); j.Status != Partial || len(j.Empty) != 0 || j.ChargedMicros != up(all, base, total) {
		t.Fatal(j)
	}
	full, err := r.Track(t.Context(), "u", "a", Full)
	if err != nil {
		t.Fatal(err)
	}
	split := up(3*perKind, 85, 100)
	if j = run("c", Split, full.Data, []Kind{FX, Music, Voice}, Voice); j.Status != Ready || kindsOf(j) != "fx,music" || j.ChargedMicros != up(split, up(3*perKind, 2, 3), 3*perKind) {
		t.Fatal(j)
	}
	if len(j.Lines) != 1 || j.Lines[0].Micros != 3*perKind {
		t.Fatal("报价明细被改了", j.Lines)
	}
	if j = run("d", Split, full.Data, []Kind{FX, Music}, FX, Music); j.Status != Failed || j.ChargedMicros != 0 {
		t.Fatal(j)
	}
	r.reconcile(t, "u")
}
