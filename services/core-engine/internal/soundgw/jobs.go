package soundgw

import (
	"context"
	"errors"
	"log"
	"math"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	maxRunning  = 4 // 同时最多几个任务在调用供应商
	maxPerUser  = 2
	maxPrompt   = 2000 // 用户要求最多多少个字
	keepAudioMs = 24 * 3600 * 1000
	callTimeout = 16 * time.Minute
)

var (
	// ErrInvalid：选项、时长或上传的内容不对，没有冻结积分。
	ErrInvalid = errors.New("提交的内容不对")
	// ErrRequote 由 Ledger.Reserve 返回：付款账户或折扣变了，要重新报价。不会重试。
	ErrRequote = errors.New("报价已经失效，请重新报价")
)

// Cost 是供应商成本，百万分之一元/分钟。拆分按「条数 × 分钟」算。只用于后台估算毛利。
type Cost struct{ GenerateE6, SplitE6 int64 }

type Options struct {
	Dir      string // 任务库 sound.sqlite 和 sound-audio/ 放在这里
	Key      []byte // 32 字节，加密任务内容和声音文件
	Provider Provider
	Ledger   Ledger
	Cost     func() Cost // 可以为空
	// Drain 是 Close 等待正在进行的调用的时间，到时仍没完成就按不确定处理。默认 6 秒，短于容器停止的宽限期。
	Drain time.Duration
	// 没有历史记录时各阶段的预计用时。
	ExpectGenerate, ExpectSplit time.Duration

	now   func() time.Time
	hook  func(point string) // 测试用：在关键位置杀进程
	retry time.Duration      // 结算、退款失败后第一次重试的间隔
}

type jobs struct {
	opt    Options
	store  *jobStore
	ctx    context.Context // Close 等够之后取消
	cancel context.CancelFunc
	stop   chan struct{} // Close 一开始就关闭
	wg     sync.WaitGroup

	mu      sync.Mutex
	closed  bool
	running map[string]string // 任务 → 用户
	perUser map[string]int
	keys    [64]sync.Mutex // 同一请求串行
}

// NewJobs 打开任务库、恢复没做完的任务，并开始处理。
func NewJobs(opt Options) (Jobs, error) {
	if opt.Provider == nil || opt.Ledger == nil {
		return nil, errors.New("声音设计缺少供应商或计费")
	}
	if opt.now == nil {
		opt.now = time.Now
	}
	if opt.hook == nil {
		opt.hook = func(string) {}
	}
	if opt.Cost == nil {
		opt.Cost = func() Cost { return Cost{} }
	}
	if opt.retry == 0 {
		opt.retry = time.Second
	}
	if opt.Drain == 0 {
		opt.Drain = 6 * time.Second
	}
	if opt.ExpectGenerate == 0 {
		opt.ExpectGenerate = 2 * time.Minute
	}
	if opt.ExpectSplit == 0 {
		opt.ExpectSplit = time.Minute
	}
	st, err := openStore(opt.Dir, opt.Key)
	if err != nil {
		return nil, err
	}
	j := &jobs{opt: opt, store: st, stop: make(chan struct{}), running: map[string]string{}, perUser: map[string]int{}}
	j.ctx, j.cancel = context.WithCancel(context.Background())
	if err = j.recover(); err != nil {
		j.cancel()
		st.db.Close()
		return nil, err
	}
	j.spawn(j.housekeep)
	j.pump()
	return j, nil
}

func (j *jobs) nowMs() int64 { return j.opt.now().UnixMilli() }

// spawn 在关闭后不再启动新的后台工作；没做完的留给下次启动。
func (j *jobs) spawn(f func()) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed {
		return false
	}
	j.wg.Add(1)
	go func() { defer j.wg.Done(); f() }()
	return true
}

func (j *jobs) lockRequest(user, request string) func() {
	h := hash(user, request)
	m := &j.keys[(int(h[0])*16+int(h[1]))%len(j.keys)]
	m.Lock()
	return m.Unlock
}

var safeID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

func validate(o Order, prompt string, media []byte) error {
	if !safeID.MatchString(o.ID) || o.UserID == "" || o.RequestID == "" || len(o.RequestID) > 128 || len(o.Kinds) == 0 || len(o.Lines) == 0 {
		return ErrInvalid
	}
	last := -1
	for _, k := range o.Kinds { // 必须是固定顺序、没有重复
		at := -1
		for i, v := range Kinds {
			if v == k {
				at = i
			}
		}
		if at <= last {
			return ErrInvalid
		}
		last = at
	}
	var sum int64
	for _, l := range o.Lines {
		if l.Micros < 0 || sum > math.MaxInt64-l.Micros {
			return ErrInvalid
		}
		sum += l.Micros
	}
	if sum != o.TotalMicros || !utf8.ValidString(prompt) || utf8.RuneCountInString(prompt) > maxPrompt {
		return ErrInvalid
	}
	switch o.Action {
	case Design:
		if checkVideo(media, o.DurationUs) != nil {
			return ErrInvalid
		}
	case Split:
		p, err := parseWAV(media)
		d := p.durationUs - o.DurationUs
		if err != nil || o.DurationUs < MinSplitUs || o.DurationUs > MaxUs || d > 50_000 || d < -50_000 || p.silent() {
			return ErrInvalid
		}
	default:
		return ErrInvalid
	}
	return nil
}

// Create：Order.ID 就是任务 ID，也是计费的幂等键。同一个 Order.ID 不能用于两个请求。
func (j *jobs) Create(ctx context.Context, o Order, prompt string, media []byte) (Job, error) {
	prompt = strings.TrimSpace(prompt)
	unlock := j.lockRequest(o.UserID, o.RequestID)
	defer unlock()
	print := fingerprint(o, prompt, media)
	r, err := j.store.one("req=?", hash(o.UserID, o.RequestID))
	switch {
	case err == nil:
		if r.Fingerprint != print {
			return Job{}, ErrConflict
		}
	case errors.Is(err, ErrNotFound):
		if err = validate(o, prompt, media); err != nil {
			return Job{}, err
		}
		if _, err = j.store.one("id=?", o.ID); err == nil {
			return Job{}, ErrConflict
		} else if !errors.Is(err, ErrNotFound) {
			return Job{}, err
		}
		r = &record{Job: Job{ID: o.ID, RequestID: o.RequestID, Action: o.Action, Kinds: o.Kinds, DurationUs: o.DurationUs, Lines: o.Lines, CreatedMs: j.nowMs(), StartedMs: j.nowMs()},
			Order: o, Prompt: prompt, Phase: pReserve, Fingerprint: print, Media: true}
		if err = j.store.writeFile(r.ID, mediaName, media); err != nil {
			return Job{}, err
		}
		if err = j.store.insert(r); err != nil {
			_ = j.store.removeFile(r.ID, mediaName)
			return Job{}, err
		}
		j.opt.hook("inserted")
		if err = j.reserve(context.WithoutCancel(ctx), r); err != nil {
			// 冻结结果不明：任务已经收下，后台接着冻结。
			j.spawn(func() { j.reserveLater(r.ID) })
		}
		j.pump()
	default:
		return Job{}, err
	}
	if r.Phase == pDone && r.Fail != nil {
		switch r.Fail.Code {
		case codeInsufficient:
			return r.view(), ErrInsufficient
		case codeRequote:
			return r.view(), ErrRequote
		}
	}
	return r.view(), nil
}

func (j *jobs) owned(userID, jobID string) (*record, error) {
	r, err := j.store.one("id=? AND user=?", jobID, hash(userID))
	if err != nil {
		return nil, err
	}
	if userID == "" || r.Order.UserID != userID {
		return nil, ErrNotFound
	}
	return r, nil
}

func (j *jobs) Get(_ context.Context, userID, jobID string) (Job, error) {
	r, err := j.owned(userID, jobID)
	if err != nil {
		return Job{}, err
	}
	return r.view(), nil
}

func (j *jobs) ByRequest(_ context.Context, userID, requestID string) (Job, error) {
	r, err := j.store.one("req=?", hash(userID, requestID))
	if err != nil {
		return Job{}, err
	}
	return r.view(), nil
}

func (j *jobs) Active(_ context.Context, userID string) ([]Job, error) {
	rows, err := j.store.many("user=? AND phase<>'done' ORDER BY seq", hash(userID))
	out := []Job{}
	for _, r := range rows {
		out = append(out, r.view())
	}
	return out, err
}

func (j *jobs) Track(_ context.Context, userID, jobID string, kind Kind) (Audio, error) {
	r, err := j.owned(userID, jobID)
	if err != nil {
		return Audio{}, err
	}
	for _, t := range r.view().Tracks {
		if t.Kind != kind {
			continue
		}
		if r.Gone {
			return Audio{}, ErrExpired
		}
		b, err := j.store.readFile(r.ID, string(kind))
		if err != nil {
			return Audio{}, err
		}
		if mediaDigest(b) != t.SHA256 {
			return Audio{}, errors.New("保存的声音损坏")
		}
		return Audio{Kind: kind, Data: b, DurationUs: t.DurationUs}, nil
	}
	return Audio{}, ErrNotFound
}

// Ack 可以重复调用。任务没结束时返回 ErrConflict。
func (j *jobs) Ack(_ context.Context, userID, jobID string) error {
	r, err := j.owned(userID, jobID)
	if err != nil {
		return err
	}
	if r.Phase != pDone {
		return ErrConflict
	}
	return j.dropAudio(r)
}

// dropAudio 先记下「已删除」，再删文件；删到一半崩溃，剩下的由启动时的清理删掉。
func (j *jobs) dropAudio(r *record) error {
	if r.Gone || r.Outcome == Failed {
		return nil
	}
	names := r.files()
	r.Gone = true
	if err := j.store.save(r, pDone); err != nil {
		return err
	}
	for _, n := range names {
		if j.store.removeFile(r.ID, n) != nil {
			log.Printf("声音设计：任务 %s 的声音文件暂时删不掉，稍后再清理", r.ID)
		}
	}
	return nil
}

// Recent：before 是上一页最后一个任务的 ID，空表示从最新开始。
func (j *jobs) Recent(_ context.Context, before, state string, limit int) ([]AdminJob, error) {
	if limit < 1 || limit > 200 {
		limit = 50
	}
	where, args := "1=1", []any{}
	if before != "" {
		where, args = "seq<(SELECT seq FROM jobs WHERE id=?)", []any{before}
	}
	switch state {
	case "":
	case "failed":
		where += " AND failed=1"
	case "review":
		where += " AND review=1"
	default:
		return nil, ErrInvalid
	}
	rows, err := j.store.many(where+" ORDER BY seq DESC LIMIT ?", append(args, limit)...)
	out := []AdminJob{}
	for _, r := range rows {
		out = append(out, AdminJob{Job: r.view(), UserID: r.Order.UserID, CostYuanE6: r.CostE6, NeedsReview: r.Review})
	}
	return out, err
}

// Close 先停止接新任务，等正在进行的调用；等不到就取消，按不确定记录。
func (j *jobs) Close() error {
	j.mu.Lock()
	if j.closed {
		j.mu.Unlock()
		return nil
	}
	j.closed = true
	close(j.stop)
	j.mu.Unlock()
	done := make(chan struct{})
	go func() { j.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(j.opt.Drain):
	}
	j.cancel()
	<-done
	return j.store.db.Close()
}
