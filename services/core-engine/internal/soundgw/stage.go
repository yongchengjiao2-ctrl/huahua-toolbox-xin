package soundgw

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"
)

// storageConfig 是站长在后台填的对象存储，必须是北京地域的私有专用桶。
type storageConfig struct{ Bucket, AccessKey, SecretKey string }

func (c ProviderConfig) storage() storageConfig {
	return storageConfig{c.Bucket, c.AccessKey, c.SecretKey}
}

func (c storageConfig) filled() bool { return c.Bucket != "" && c.AccessKey != "" && c.SecretKey != "" }

const (
	stageTTL   = 15 * time.Minute
	checkEvery = 5 * time.Minute // 权限多久重新核对一次
)

type staged struct {
	store    objectStore
	deadline int64 // 秒
	failed   bool  // 到期后删除失败过
}

// Stage 临时存放要给供应商看的无声画面：私有、随机名、最多 15 分钟。
// 到期时间写在对象名里，所以重启后能接着清理上次留下的。
type Stage struct {
	config func() storageConfig
	open   func(storageConfig) (objectStore, error)
	now    func() time.Time

	mu      sync.Mutex
	current storageConfig
	store   objectStore
	checked time.Time // 上次核对通过的时间
	pending map[string]*staged

	cancel context.CancelFunc
	wake   chan struct{}
	done   chan struct{}
}

// NewStage 立即清理残留，之后在后台持续清理。config 每次使用时读取。
func NewStage(config func() ProviderConfig) *Stage {
	s := newStage(func() storageConfig { return config().storage() }, openTOS, time.Now)
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	go s.loop(ctx)
	return s
}

func newStage(config func() storageConfig, open func(storageConfig) (objectStore, error), now func() time.Time) *Stage {
	return &Stage{config: config, open: open, now: now, pending: map[string]*staged{}, wake: make(chan struct{}, 1), done: make(chan struct{})}
}

// Close 停止后台清理；没到期的由下次启动清理。要在 Jobs.Close 之后调用。
func (s *Stage) Close() error { s.cancel(); <-s.done; return nil }

func (s *Stage) loop(ctx context.Context) {
	defer close(s.done)
	var scanned time.Time
	for {
		if time.Since(scanned) >= time.Minute {
			scanned = time.Now()
			s.scan(ctx)
		}
		s.clean(ctx)
		select {
		case <-ctx.Done():
			// 关闭前把已经用完的删掉。
			last, stop := context.WithTimeout(context.Background(), 3*time.Second)
			s.clean(last)
			stop()
			return
		case <-s.wake:
		case <-time.After(5 * time.Second):
		}
	}
}

// bucket 返回当前配置对应的桶；换了配置就重新打开，旧桶里没删完的继续用旧凭据删。
func (s *Stage) bucket() (objectStore, error) {
	c := s.config()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.store != nil && c == s.current {
		return s.store, nil
	}
	s.store, s.checked = nil, time.Time{}
	if !c.filled() {
		return nil, storageError("还没配好存储桶")
	}
	st, err := s.open(c)
	if err != nil {
		return nil, err
	}
	s.current, s.store = c, st
	return st, nil
}

func (s *Stage) track(st objectStore, key string, deadline int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.pending[key]; p == nil {
		s.pending[key] = &staged{store: st, deadline: deadline}
	} else {
		p.deadline = min(p.deadline, deadline)
	}
}

func (s *Stage) scan(ctx context.Context) {
	st, err := s.bucket()
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err = st.list(ctx, func(key string, at int64) { s.track(st, key, at) }); err != nil && ctx.Err() == nil {
		log.Printf("声音设计：检查临时画面失败：%v", err)
	}
}

func (s *Stage) clean(ctx context.Context) {
	now := s.now().Unix()
	s.mu.Lock()
	due := map[string]*staged{}
	for k, p := range s.pending {
		if p.deadline <= now {
			due[k] = p
		}
	}
	s.mu.Unlock()
	for key, p := range due {
		if ctx.Err() != nil {
			return
		}
		one, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := p.store.remove(one, key)
		cancel()
		s.mu.Lock()
		if err == nil {
			delete(s.pending, key)
		} else if !p.failed {
			p.failed = true
			log.Printf("声音设计：临时画面删除失败，继续重试：%v", err)
		}
		s.mu.Unlock()
	}
}

// Overdue 是到期后还没删掉的画面数，给后台显示。大于 0 时不再上传新的。
func (s *Stage) Overdue() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, p := range s.pending {
		if p.failed {
			n++
		}
	}
	return n
}

// Put 核对画面和桶权限后上传。用完调用 release，会马上删除；不调用的话 15 分钟后删除。
func (s *Stage) Put(ctx context.Context, video []byte, durationUs int64) (uri string, release func(), err error) {
	if err = checkVideo(video, durationUs); err != nil {
		return "", nil, err
	}
	st, err := s.bucket()
	if err != nil {
		return "", nil, err
	}
	if s.Overdue() > 0 {
		log.Print("声音设计：有临时画面删不掉，暂停上传")
		return "", nil, storageError("有临时画面删不掉，已暂停上传，请检查删除权限")
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	s.mu.Lock()
	fresh := s.now().Sub(s.checked) < checkEvery
	s.mu.Unlock()
	if !fresh {
		if err = st.check(ctx); err != nil {
			log.Printf("声音设计：存储桶没通过检查：%v", err)
			return "", nil, err
		}
		s.mu.Lock()
		if s.store == st {
			s.checked = s.now()
		}
		s.mu.Unlock()
	}
	deadline := s.now().Add(stageTTL).Unix()
	key := newStageKey(deadline)
	s.track(st, key, deadline) // 先登记再上传：上传结果不明也会去删
	release = func() {
		s.track(st, key, 0)
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
	if err = st.put(ctx, key, video); err != nil {
		log.Printf("声音设计：上传临时画面失败：%v", err)
		release()
		return "", nil, err
	}
	return "tos://" + s.bucketNameOf(st) + "/" + key, release, nil
}

func (s *Stage) bucketNameOf(st objectStore) string {
	if t, ok := st.(*tosStore); ok {
		return t.bucket
	}
	return s.config().Bucket
}

func newStageKey(deadline int64) string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%s%010d-%x.mp4", stagePrefix, deadline, b)
}

// CheckStorage 给后台检测用：核对私有权限，写入一个很小的测试文件再删掉。不产生模型费用。
func CheckStorage(ctx context.Context, c ProviderConfig) CheckResult {
	return checkStorage(ctx, c.storage(), openTOS)
}

func checkStorage(ctx context.Context, c storageConfig, open func(storageConfig) (objectStore, error)) CheckResult {
	r := CheckResult{Checked: []string{}, Skipped: []string{"生成服务能否读取这个桶"}}
	bad := func(err error) CheckResult {
		r.Message = errStorage.Error()
		var e storageError
		if errors.As(err, &e) {
			r.Message = e.Error()
		}
		return r
	}
	st, err := open(c)
	if err != nil {
		return bad(err)
	}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	if err = st.check(ctx); err != nil {
		return bad(err)
	}
	r.Checked = append(r.Checked, "桶是私有的")
	if err = st.list(ctx, func(string, int64) {}); err != nil {
		return bad(err)
	}
	r.Checked = append(r.Checked, "可以列出临时文件")
	key := newStageKey(time.Now().Add(time.Minute).Unix())
	err = st.put(ctx, key, []byte("huahua storage check"))
	gone := st.remove(context.WithoutCancel(ctx), key) // 上传结果不明也删一次
	if err != nil {
		return bad(err)
	}
	r.Checked = append(r.Checked, "可以上传")
	if gone != nil {
		return bad(gone)
	}
	r.Checked = append(r.Checked, "可以删除")
	r.OK, r.Message = true, "存储桶可以使用；生成服务能否读取要到第一次生成才知道"
	return r
}
