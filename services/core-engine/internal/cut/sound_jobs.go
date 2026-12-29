package cut

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// 声音设计的本机任务。每一步做完就落盘，关掉软件、断网、换账号以后都从停下的地方接着走。
// 完成以前不改工程；同一个请求号只会下一次单。

type soundPhase string

const (
	phaseRead   soundPhase = "read"   // 渲染无声画面 / 取声音
	phaseSubmit soundPhase = "submit" // 下单
	phaseRemote soundPhase = "remote" // 等服务端
	phaseFetch  soundPhase = "fetch"  // 下载
	phaseMix    soundPhase = "mix"    // 对齐、混音、进素材库
	phaseWrite  soundPhase = "write"  // 写入时间线
	phasePlace  soundPhase = "place"  // 等用户选放哪
	phaseEnd    soundPhase = "end"
)

type remoteTrack struct {
	Kind       string `json:"kind"`
	DurationUs int64  `json:"durationUs"`
	Bytes      int64  `json:"bytes"`
	SHA256     string `json:"sha256"`
}

type remoteJob struct {
	ID             string        `json:"jobId"`
	RequestID      string        `json:"requestId"`
	Status         string        `json:"status"`
	ExpectedMs     int64         `json:"expectedMs"`
	Tracks         []remoteTrack `json:"tracks"`
	Empty          []string      `json:"empty"`
	ReservedMicros int64         `json:"reservedMicros"`
	ChargedMicros  int64         `json:"chargedMicros"`
	Error          *SoundError   `json:"error"`
}

type soundJob struct {
	LocalJob
	Owner    string            `json:"owner"`
	Pick     soundPick         `json:"pick"`
	QuoteID  string            `json:"quoteId"`
	Prompt   string            `json:"prompt,omitempty"` // 下单成功后就删
	Original string            `json:"original"`
	Phase    soundPhase        `json:"phase"`
	RemoteID string            `json:"remoteId,omitempty"`
	SentOnce bool              `json:"sentOnce,omitempty"` // 可能已经下过单：先查再发
	SHA      string            `json:"sha,omitempty"`
	Status   string            `json:"status,omitempty"` // 服务端上次的状态
	StageAt  time.Time         `json:"stageAt"`          // 本机第一次看到这个状态的时间
	Expected int64             `json:"expectedMs,omitempty"`
	Remote   []remoteTrack     `json:"remote,omitempty"`
	Partial  bool              `json:"partial,omitempty"`
	Takes    []SoundTake       `json:"takes,omitempty"` // 已存进素材库的声音
	Clips    map[string]string `json:"clips,omitempty"` // 类别 → 写入的片段
	Loaded   map[string]int    `json:"-"`               // 下载进度
	Acked    bool              `json:"acked,omitempty"`
	Replace  bool              `json:"replace,omitempty"` // 指明换这个设计的版本：落在声音现在的位置，不看画面
	Kept     map[string]string `json:"kept,omitempty"`    // 草稿被删后存进本机库的编号
	At       *int64            `json:"at,omitempty"`      // 用户选定的位置

	wake    chan struct{}
	running bool
}

type heldQuote struct {
	SoundQuote
	pick  soundPick
	proj  string
	owner string
	at    time.Time
}

// SoundStudio 管登录、报价和任务。
type SoundStudio struct {
	e      *Engine
	link   *soundLink
	mu     sync.Mutex
	jobs   map[string]*soundJob
	quotes map[string]*heldQuote
	config *SoundConfig // 上次取到的，离线时照样能看
	cfgOf  string
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	local  chan struct{} // 本机渲染同时最多两个
	poll   time.Duration
	retry  time.Duration
}

func newSoundStudio(e *Engine) *SoundStudio {
	s := &SoundStudio{e: e, jobs: map[string]*soundJob{}, quotes: map[string]*heldQuote{}, local: make(chan struct{}, 2), poll: 2 * time.Second, retry: 8 * time.Second}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	s.link = newSoundLink(e.DataDir, func() {
		e.Hub.Publish(Event{Type: "sound.config"})
		s.wakeAll()
	})
	return s
}

func (s *SoundStudio) dir(id string) string { return filepath.Join(s.e.DataDir, "sound-jobs", id) }

// resume 启动时把没做完的任务接着做。工程都读进来以后才调用。
func (s *SoundStudio) resume() {
	list, _ := os.ReadDir(filepath.Join(s.e.DataDir, "sound-jobs"))
	var done []*soundJob
	s.mu.Lock()
	for _, d := range list {
		b, err := os.ReadFile(filepath.Join(s.dir(d.Name()), "job.json"))
		var j soundJob
		if err != nil || json.Unmarshal(b, &j) != nil || j.JobID != d.Name() {
			if errors.Is(err, os.ErrNotExist) && d.IsDir() && strings.HasPrefix(d.Name(), "sj_") {
				_ = os.RemoveAll(s.dir(d.Name())) // 还没落单就中断的半成品
			}
			continue
		}
		j.wake = make(chan struct{}, 1)
		s.jobs[j.JobID] = &j
		if j.Phase == phaseEnd {
			done = append(done, &j)
		}
	}
	slices.SortFunc(done, func(a, b *soundJob) int { return b.CreatedAt.Compare(a.CreatedAt) })
	for _, j := range done[min(len(done), 200):] {
		delete(s.jobs, j.JobID)
		_ = os.RemoveAll(s.dir(j.JobID))
	}
	for _, j := range s.jobs {
		if j.Phase != phaseEnd || !j.Acked && j.RemoteID != "" && j.Step != soundFailed {
			s.start(j)
		} else {
			s.clean(j) // 上次刚做完就被关掉时，大文件还没来得及删
		}
	}
	s.mu.Unlock()
}

func (s *SoundStudio) stop() { s.cancel(); s.wg.Wait() }

// start 持有 s.mu 时调用。已经在跑的只叫醒。
func (s *SoundStudio) start(j *soundJob) {
	if j.running {
		j.poke()
		return
	}
	j.running = true
	s.wg.Add(1)
	go func() { defer s.wg.Done(); s.run(j) }()
}

func (s *SoundStudio) wakeAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, j := range s.jobs {
		j.poke()
	}
}

func (j *soundJob) poke() {
	select {
	case j.wake <- struct{}{}:
	default:
	}
}

// save 改任务并落盘，再告诉界面。存不下时把错误交回去，这一步会重做。
func (s *SoundStudio) save(j *soundJob, change func()) error {
	unlock := holdLock(&s.mu)
	defer unlock() // change 里崩溃时锁也会放开
	change()
	b, err := json.Marshal(j)
	view := j.view()
	unlock()
	if err == nil {
		err = sfxWrite(filepath.Join(s.dir(j.JobID), "job.json"), b)
	}
	s.e.Hub.Publish(Event{Type: "sound.job", ProjectID: view.ProjectID, Data: view})
	return err
}

func (j *soundJob) view() *LocalJob {
	v := j.LocalJob
	v.Kinds, v.Empty, v.Tracks = slices.Clone(v.Kinds), append([]string{}, v.Empty...), []LocalTrack{}
	for _, k := range j.delivers() {
		t := LocalTrack{Kind: k, ClipID: j.Clips[k], LibraryID: j.Kept[k]}
		if n, ok := j.Loaded[k]; ok {
			t.Percent = &n
		}
		if i := slices.IndexFunc(j.Takes, func(x SoundTake) bool { return x.Kind == k }); i >= 0 {
			t.MediaID = j.Takes[i].MediaID
		}
		v.Tracks = append(v.Tracks, t)
	}
	if v.Error != nil {
		e := *v.Error
		v.Error = &e
	}
	return &v
}

// delivers 会交付哪些轨道：服务端给出结果以前按选的来，之后按实际的来。
func (j *soundJob) delivers() (out []string) {
	for _, k := range append([]string{soundFull}, soundKinds...) {
		want := k == soundFull && j.Action == "design" && len(j.Kinds) > 1 || slices.Contains(j.Kinds, k)
		if len(j.Remote) > 0 {
			want = slices.ContainsFunc(j.Remote, func(t remoteTrack) bool { return t.Kind == k })
		}
		if want {
			out = append(out, k)
		}
	}
	return out
}

func (s *SoundStudio) snap(j *soundJob) soundJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	return *j
}

// progress 只告诉界面，不落盘；百分比不往回走。
func (s *SoundStudio) progress(j *soundJob, step string, pct float64, estimated bool) {
	s.mu.Lock()
	n := min(95, max(j.Percent, int(pct)))
	same := j.Step == step && j.Percent == n && j.Estimated == estimated && !j.Paused
	j.Step, j.Percent, j.Estimated, j.Paused, j.Error = step, n, estimated, false, nil
	view := j.view()
	s.mu.Unlock()
	if !same {
		s.e.Hub.Publish(Event{Type: "sound.job", ProjectID: view.ProjectID, Data: view})
	}
}

// run 一步一步往下走。能等好的（离线、登录、磁盘满）停在原地等，其余的才算失败。
func (s *SoundStudio) run(j *soundJob) {
	for s.ctx.Err() == nil {
		var err error
		now := s.snap(j)
		if now.Phase != phaseEnd && !s.hasProject(now.ProjectID) {
			err = s.stepGone(j, now)
		} else {
			switch now.Phase {
			case phaseRead:
				err = s.stepRead(j)
			case phaseSubmit:
				err = s.stepSubmit(j)
			case phaseRemote:
				err = s.stepRemote(j)
			case phaseFetch:
				err = s.stepFetch(j)
			case phaseMix:
				err = s.stepMix(j)
			case phaseWrite:
				err = s.stepWrite(j)
			case phasePlace:
				s.ack(j)
				s.wait(j, 0) // 等用户选，或下次打开
				continue
			case phaseEnd:
				if !now.Acked && now.RemoteID != "" && now.Step != soundFailed && !s.ack(j) {
					s.wait(j, 10*s.retry)
					continue
				}
				s.clean(j)
				s.mu.Lock()
				over := j.Phase == phaseEnd
				j.running = !over
				s.mu.Unlock()
				if over {
					return
				}
			}
		}
		if err == nil || s.ctx.Err() != nil || errors.Is(err, errSoundGone) && !s.hasProject(now.ProjectID) { // 刚被删掉：下一轮按删掉的走
			continue
		}
		if why := pausedBy(err); why != nil {
			_ = s.save(j, func() { j.Paused, j.Error, j.Estimated = true, why, false })
			s.wait(j, s.retry)
			s.e.AI.toolboxIdentity() // 工具箱可能刚交来新的登录
			continue
		}
		s.fail(j, err)
	}
}

// stepGone 草稿已删除。没下单的取消；下了单的服务端照样会做完、扣费，声音要留下来。
func (s *SoundStudio) stepGone(j *soundJob, now soundJob) error {
	switch now.Phase {
	case phaseSubmit:
		if now.SentOnce {
			return s.stepSubmit(j)
		}
	case phaseRemote:
		return s.stepRemote(j)
	case phaseFetch:
		return s.stepFetch(j)
	case phaseMix, phaseWrite, phasePlace:
		return s.stepKeep(j)
	}
	return errSoundCanceled
}

func (s *SoundStudio) hasProject(id string) bool {
	s.e.mu.Lock()
	defer s.e.mu.Unlock()
	return s.e.projects[id] != nil
}

func (s *SoundStudio) wait(j *soundJob, d time.Duration) {
	var tick <-chan time.Time
	if d > 0 {
		t := time.NewTimer(d)
		defer t.Stop()
		tick = t.C
	}
	select {
	case <-s.ctx.Done():
	case <-j.wake:
	case <-tick:
	}
}

// pausedBy 这个错误等一等能不能好。
func pausedBy(err error) *SoundError {
	var busy *planBusyError
	var se *SoundError
	switch {
	case errors.As(err, &se) && slices.Contains([]string{"offline", "login", "expired", "other_account", "server"}, se.Code):
		return se
	case errors.As(err, &busy):
		return &SoundError{"busy", "时间线正在执行剪辑计划，结束后自动写入"}
	case diskFull(err):
		return &SoundError{"disk_full", "磁盘空间不足，清理后会自动继续"}
	}
	return nil
}

func (s *SoundStudio) fail(j *soundJob, err error) {
	var se *SoundError
	var he *soundHTTPError
	out := &SoundError{"failed", "处理声音时出错，请重试"}
	switch {
	case errors.As(err, &he):
		out = &SoundError{he.Code, he.Message}
	case errors.As(err, &se):
		out = &SoundError{se.Code, se.Message}
	case strings.HasPrefix(err.Error(), "素材丢失"):
		out = &SoundError{"media_lost", "有素材找不到了，没有提交，也没有扣积分"}
	case s.snap(j).Phase == phaseRead:
		out = &SoundError{"render", "画面渲染失败，没有提交，也没有扣积分"}
	}
	if s.save(j, func() {
		j.Step, j.Phase, j.Paused, j.Estimated, j.Error, j.Prompt = soundFailed, phaseEnd, false, false, out, ""
	}) != nil {
		s.wait(j, s.retry)
	}
}

func (s *SoundStudio) clean(j *soundJob) {
	list, _ := os.ReadDir(s.dir(j.JobID))
	for _, f := range list {
		if f.Name() != "job.json" {
			_ = os.RemoveAll(filepath.Join(s.dir(j.JobID), f.Name()))
		}
	}
}

// ---------- 各步骤 ----------

func (j *soundJob) single() bool { return j.Action == "design" && len(j.Kinds) == 1 }

func (s *SoundStudio) inputPath(j *soundJob) string {
	if j.Action == "split" {
		return filepath.Join(s.dir(j.JobID), "input.wav")
	}
	return filepath.Join(s.dir(j.JobID), "input.mp4")
}

func (s *SoundStudio) stepRead(j *soundJob) error {
	select {
	case s.local <- struct{}{}:
		defer func() { <-s.local }()
	case <-s.ctx.Done():
		return s.ctx.Err()
	}
	s.progress(j, soundRead, 0, false)
	b, err := os.ReadFile(filepath.Join(s.dir(j.JobID), "project.json"))
	if err != nil {
		return soundErr("snapshot", "时间线快照丢失，没有提交，也没有扣积分")
	}
	p, now := restore(b), s.snap(j)
	out, work := s.inputPath(j), filepath.Join(s.dir(j.JobID), "work")
	defer os.RemoveAll(work)
	if j.Action == "split" {
		err = s.e.extractSoundWAV(s.ctx, p, now.Pick, out, work)
	} else {
		err = s.e.renderSoundVideo(s.ctx, p, now.StartUs, now.StartUs+now.DurationUs, out, func(f float64) { s.progress(j, soundRead, 8*f, false) })
	}
	if err != nil {
		return err
	}
	sum, err := fileSHA(out)
	if err != nil {
		return err
	}
	return s.save(j, func() { j.SHA, j.Phase = sum, phaseSubmit })
}

func fileSHA(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func (s *SoundStudio) findRemote(j *soundJob) (*remoteJob, error) {
	var out remoteJob
	err := s.link.json(s.ctx, j.Owner, http.MethodGet, "requests/"+j.RequestID, nil, nil, &out)
	var he *soundHTTPError
	if errors.As(err, &he) && he.Status == 404 {
		return nil, nil
	}
	if err == nil && (!validRemoteID(out.ID) || out.RequestID != j.RequestID) {
		err = errSoundServer
	}
	return &out, err
}

func validRemoteID(id string) bool { return requestIDRe.MatchString(id) }

// stepSubmit 下单。上次发出去没收到回应时先按请求号查，查不到才用同一个请求号再发。
func (s *SoundStudio) stepSubmit(j *soundJob) error {
	now := s.snap(j)
	first := soundGenerate
	if j.Action == "split" {
		first = soundSplit
	}
	s.progress(j, first, 8, false)
	accept := func(r *remoteJob) error {
		return s.save(j, func() {
			j.RemoteID, j.Phase, j.Prompt, j.Status, j.Paused, j.Error = r.ID, phaseRemote, "", "", false, nil
			if r.ReservedMicros > 0 {
				j.PayableMicros = r.ReservedMicros
			}
		})
	}
	if now.SentOnce {
		if r, err := s.findRemote(j); err != nil {
			return err
		} else if r != nil {
			return accept(r)
		}
	}
	// 草稿这时已经删掉就不下单。标记和检查在同一把锁里，删除后说的「扣不扣」才准
	if err := s.save(j, func() { j.SentOnce = s.hasProject(j.ProjectID) }); err != nil {
		return err
	}
	if !s.snap(j).SentOnce {
		return errSoundCanceled
	}
	meta, _ := json.Marshal(map[string]string{"quoteId": now.QuoteID, "requestId": now.RequestID, "prompt": now.Prompt, "sha256": now.SHA})
	var head bytes.Buffer
	mw := multipart.NewWriter(&head)
	_ = mw.WriteField("meta", string(meta))
	name, input := "media.mp4", s.inputPath(j) // 固定名字，不带本机路径
	if j.Action == "split" {
		name = "media.wav"
	}
	if _, err := mw.CreateFormFile("media", name); err != nil {
		return err
	}
	pre := bytes.Clone(head.Bytes())
	head.Reset()
	_ = mw.Close()
	tail := bytes.Clone(head.Bytes())
	ctx, cancel := context.WithTimeout(s.ctx, 5*time.Minute)
	defer cancel()
	resp, err := s.link.send(ctx, soundRequest{method: http.MethodPost, path: "jobs", ctype: mw.FormDataContentType(), owner: j.Owner,
		headers: map[string]string{"Accept": "application/json"},
		body: func() (io.ReadCloser, int64, error) {
			f, err := os.Open(input)
			if err != nil {
				return nil, 0, err
			}
			st, err := f.Stat()
			if err != nil {
				f.Close()
				return nil, 0, err
			}
			return struct {
				io.Reader
				io.Closer
			}{io.MultiReader(bytes.NewReader(pre), f, bytes.NewReader(tail)), f}, int64(len(pre)+len(tail)) + st.Size(), nil
		}})
	if err != nil {
		var he *soundHTTPError
		if errors.As(err, &he) && he.Code == "media_damaged" { // 路上断了，没有接下，重发即可
			return errSoundServer
		}
		if errors.As(err, &he) && now.SentOnce { // 上一次可能其实收到了，再确认一遍才算失败
			if r, e2 := s.findRemote(j); e2 != nil {
				return e2
			} else if r != nil {
				return accept(r)
			}
		}
		if errors.Is(err, os.ErrNotExist) { // 渲染好的文件没了，重做
			return s.save(j, func() { j.Phase = phaseRead })
		}
		return err
	}
	defer resp.Body.Close()
	var r remoteJob
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil || json.Unmarshal(b, &r) != nil || !validRemoteID(r.ID) || r.RequestID != now.RequestID {
		return errSoundServer // 回应不完整：下一轮按请求号查
	}
	return accept(&r)
}

// stepRemote 查一次进度。
func (s *SoundStudio) stepRemote(j *soundJob) error {
	now := s.snap(j)
	var r remoteJob
	if err := s.link.json(s.ctx, j.Owner, http.MethodGet, "jobs/"+now.RemoteID, nil, nil, &r); err != nil {
		var he *soundHTTPError
		if errors.As(err, &he) && he.Status == 404 {
			return soundErr("not_found", "服务端找不到这个任务，请到积分明细核对")
		}
		return err
	}
	if r.ID != now.RemoteID {
		return errSoundServer
	}
	switch r.Status {
	case "failed":
		why := &SoundError{"failed", "没有生成出可用的声音，积分已退回"}
		if r.Error != nil && safeSoundText(r.Error.Message) {
			why = &SoundError{firstNonEmpty(soundCode(r.Error.Code, 0), "failed"), r.Error.Message}
		}
		if err := s.save(j, func() {
			j.ChargedMicros, j.Step, j.Phase, j.Estimated, j.Paused, j.Error = r.ChargedMicros, soundFailed, phaseEnd, false, false, why
		}); err != nil {
			return err
		}
		s.refreshBalance(j)
		return nil
	case "ready", "partial":
		var list []remoteTrack
		for _, t := range r.Tracks {
			known := t.Kind == soundFull || slices.Contains(j.Kinds, t.Kind)
			if known && !slices.ContainsFunc(list, func(x remoteTrack) bool { return x.Kind == t.Kind }) {
				list = append(list, t)
			}
		}
		if len(list) == 0 {
			return soundErr("no_tracks", "服务端没有交付声音，请到积分明细核对")
		}
		return s.save(j, func() {
			j.Empty = slices.DeleteFunc(slices.Clone(j.Kinds), func(k string) bool { return !slices.Contains(r.Empty, k) })
			j.Loaded = map[string]int{}
			j.Remote, j.ChargedMicros, j.Partial, j.Status, j.Phase, j.Estimated = list, r.ChargedMicros, r.Status == "partial", r.Status, phaseFetch, false
		})
	}
	if now.Status != r.Status || now.Expected != r.ExpectedMs {
		if err := s.save(j, func() {
			if j.Status != r.Status {
				j.StageAt = time.Now()
			}
			j.Status, j.Expected = r.Status, r.ExpectedMs
		}); err != nil {
			return err
		}
		now = s.snap(j)
	}
	step, from, to := soundGenerate, 10.0, 55.0
	switch {
	case j.Action == "split":
		step, to = soundSplit, 88
	case j.single():
		to = 85
	case r.Status == "splitting" || r.Status == "settling":
		step, from, to = soundSplit, 55, 85
	}
	expected := time.Duration(now.Expected) * time.Millisecond
	if expected <= 0 {
		expected = 90 * time.Second
	}
	f := min(1, float64(time.Since(now.StageAt))/float64(expected))
	switch r.Status {
	case "queued":
		f = 0
	case "settling":
		f = 1
	}
	s.progress(j, step, from+(to-from)*f, true)
	s.wait(j, s.poll)
	return nil
}

func (s *SoundStudio) downloadPath(j *soundJob, kind string) string {
	return filepath.Join(s.dir(j.JobID), "dl-"+kind+".wav")
}

func (s *SoundStudio) stepFetch(j *soundJob) error {
	step := soundSplit
	if j.single() || s.snap(j).Partial {
		step = soundGenerate
	}
	s.progress(j, step, 88, false)
	for _, t := range s.snap(j).Remote {
		for try := 0; ; try++ {
			err := s.fetchTrack(j, t)
			if err == nil {
				break
			}
			var he *soundHTTPError
			if errors.As(err, &he) && (he.Status == 404 || he.Status == 410) {
				return soundErr("audio_expired", "声音已过保存期，没能取回，请联系客服核对积分")
			}
			if !errors.Is(err, errBadAudio) {
				return err
			}
			if try >= 2 {
				return errSoundServer
			}
		}
	}
	return s.save(j, func() { j.Phase = phaseMix })
}

var errBadAudio = errors.New("下载的声音不完整")

// fetchTrack 下载一条，断了从断点续传，摘要对上才算数。
func (s *SoundStudio) fetchTrack(j *soundJob, t remoteTrack) error {
	dst := s.downloadPath(j, t.Kind)
	loaded := func(n int) {
		s.mu.Lock()
		if j.Loaded == nil {
			j.Loaded = map[string]int{}
		}
		same := j.Loaded[t.Kind] == n
		j.Loaded[t.Kind] = n
		view := j.view()
		s.mu.Unlock()
		if !same {
			s.e.Hub.Publish(Event{Type: "sound.job", ProjectID: view.ProjectID, Data: view})
		}
	}
	if sum, err := fileSHA(dst); err == nil && strings.EqualFold(sum, t.SHA256) {
		loaded(100)
		return nil
	}
	part := dst + ".part"
	var have int64
	if st, err := os.Stat(part); err == nil {
		have = st.Size()
	}
	const most = 64 << 20
	if t.Bytes <= 0 || t.Bytes > most || have >= t.Bytes {
		_ = os.Remove(part)
		have = 0
	}
	ctx, cancel := context.WithTimeout(s.ctx, 5*time.Minute)
	defer cancel()
	q := soundRequest{method: http.MethodGet, path: "jobs/" + s.snap(j).RemoteID + "/tracks/" + t.Kind, owner: j.Owner}
	if have > 0 {
		q.headers = map[string]string{"Range": fmt.Sprintf("bytes=%d-", have)}
	}
	resp, err := s.link.send(ctx, q)
	if err != nil {
		var he *soundHTTPError
		if errors.As(err, &he) && he.Status == http.StatusRequestedRangeNotSatisfiable {
			_ = os.Remove(part)
			return errBadAudio
		}
		return err
	}
	defer resp.Body.Close()
	flag := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	if have > 0 && resp.StatusCode == http.StatusPartialContent && strings.HasPrefix(resp.Header.Get("Content-Range"), fmt.Sprintf("bytes %d-", have)) {
		flag = os.O_WRONLY | os.O_APPEND
	}
	f, err := os.OpenFile(part, flag, 0o600)
	if err != nil {
		return err
	}
	if flag&os.O_TRUNC != 0 {
		have = 0
	}
	last := time.Time{}
	body := &netReader{r: io.LimitReader(resp.Body, most+1), on: func(n int64) {
		if time.Since(last) > 200*time.Millisecond {
			last = time.Now()
			loaded(int(min(99, (have+n)*100/max(1, t.Bytes))))
		}
	}}
	_, err = io.Copy(f, body)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		if body.failed && !diskFull(err) { // 网断在半路，留着接着下
			s.link.setOnline(false)
			return errSoundOffline
		}
		return err
	}
	sum, err := fileSHA(part)
	if err != nil {
		return err
	}
	if !strings.EqualFold(sum, t.SHA256) {
		_ = os.Remove(part)
		return errBadAudio
	}
	if err := os.Rename(part, dst); err != nil {
		return err
	}
	loaded(100)
	return nil
}

// netReader 区分是网断了还是本机写不进去。
type netReader struct {
	r      io.Reader
	on     func(int64)
	n      int64
	failed bool
}

func (n *netReader) Read(b []byte) (int, error) {
	k, err := n.r.Read(b)
	n.n += int64(k)
	n.on(n.n)
	n.failed = n.failed || err != nil && err != io.EOF
	return k, err
}

func (s *SoundStudio) stepMix(j *soundJob) error {
	now := s.snap(j)
	step := soundMix
	if j.Action == "split" {
		step = soundWrite
	}
	s.progress(j, step, 90, false)
	dir := filepath.Join(s.e.ProjectDir(j.ProjectID), "sound", j.DesignID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	files := map[string]string{}
	for _, t := range now.Remote {
		src, dst := s.downloadPath(j, t.Kind), filepath.Join(dir, fmt.Sprintf("v%d-%s.wav", j.Version, t.Kind))
		if err := s.e.normalizeSound(s.ctx, src, dst, j.DurationUs); err != nil {
			if s.ctx.Err() != nil || diskFull(err) {
				return err
			}
			if _, e2 := os.Stat(src); e2 != nil { // 下载的文件没了
				return s.save(j, func() { j.Phase = phaseFetch })
			}
			return soundErr("bad_audio", "声音文件打不开，请到积分明细核对")
		}
		files[t.Kind] = dst
	}
	gains, err := s.e.mixSound(s.ctx, files, j.Action, j.Original == "keep")
	if err != nil {
		return err
	}
	var takes []SoundTake
	var media []*Media
	kinds := append([]string{soundFull}, soundKinds...)
	for _, k := range kinds {
		if files[k] == "" {
			continue
		}
		// 编号由任务决定：中途退出再来一遍，进素材库的还是同一份
		m := &Media{ID: "m_" + sfxHash([]string{j.JobID, k})[:12], Name: fmt.Sprintf("%s 第 %d 版", soundTitles[k], j.Version), Path: files[k], Kind: "audio",
			DurationUs: j.DurationUs, HasAudio: true, Source: "ai", Folder: "声音设计"}
		media = append(media, m)
		takes = append(takes, SoundTake{Kind: k, MediaID: m.ID, DurationUs: j.DurationUs, Volume: gains[k]})
	}
	if err := s.addMedia(j.ProjectID, media); err != nil {
		return err
	}
	for i := range takes {
		takes[i].MediaID = media[i].ID
	}
	return s.save(j, func() { j.Takes, j.Phase, j.Loaded = takes, phaseWrite, nil })
}

func (s *SoundStudio) addMedia(project string, items []*Media) error {
	s.e.mu.Lock()
	defer s.e.mu.Unlock()
	p := s.e.projects[project]
	if p == nil {
		return errSoundGone
	}
	if err := s.e.planBusyLocked(project); err != nil {
		return err
	}
	if !slices.ContainsFunc(items, func(m *Media) bool { return p.FindMedia(m.ID) == nil }) {
		return nil
	}
	_, err := s.e.addMediaLocked(project, Actor{Kind: "ui", Name: "声音设计"}, items, nil)
	return err
}

// stepWrite 一次写进时间线。画面挪过就跟着挪；被裁过或删掉就停下来让用户选。
func (s *SoundStudio) stepWrite(j *soundJob) error {
	now := s.snap(j)
	s.progress(j, soundWrite, 93, false)
	s.ack(j)
	lost, note, why := false, "", "选中的画面被裁过或删掉了，声音已存进素材库，请选放在哪里"
	after, err := s.e.editSound(j.ProjectID, map[string]string{"design": "声音设计", "split": "拆分声音"}[j.Action], nil, func(p *Project) (*OpResult, error) {
		if d := p.soundDesign(j.DesignID); d != nil && d.version(j.Version) != nil {
			return nil, nil // 写完还没来得及记就退出了
		}
		for _, t := range now.Takes {
			if p.FindMedia(t.MediaID) == nil {
				return nil, errSoundMedia
			}
		}
		start, original, replace := now.StartUs, now.Original, false
		if now.At != nil {
			start, original = *now.At, ""
		} else if now.Replace && len(p.soundPieces(j.DesignID)) > 0 {
			replace = true
		} else if shift, ok := anchorShift(p, now.Pick.Anchors); ok {
			start = max(0, start+shift)
		} else {
			lost = true
			return nil, nil
		}
		d := &SoundDesign{ID: j.DesignID, Action: j.Action, StartUs: start, DurationUs: j.DurationUs}
		if j.Action == "split" {
			d.Source = now.Pick.ClipID
		}
		var res *OpResult
		var err error
		res, note, err = writeSound(p, d, newSoundVersion(j.Version, j.Kinds, now.Partial, now.Takes), start, original, replace)
		if now.At != nil && now.Original != "keep" {
			note = joinNotes(note, "画面变了，原声没有调整")
		}
		if err != nil && errors.Is(err, errSoundLocked) { // 声音已经付过钱：等解锁，不能算失败
			lost, why = true, "声音所在的轨道已锁定，声音已存进素材库，解锁后再选放在哪里"
			return nil, nil
		}
		return res, err
	})
	if errors.Is(err, errSoundMedia) {
		return s.save(j, func() { j.Phase = phaseMix })
	}
	if err != nil {
		return err
	}
	if lost {
		return s.save(j, func() {
			j.Step, j.Phase, j.Paused, j.Percent, j.Error = soundNeeds, phasePlace, false, 95, &SoundError{"needs_place", why}
		})
	}
	clips := map[string]string{}
	for _, x := range after.soundPieces(j.DesignID) {
		if m := x.c.SoundDesign; m.Version == j.Version && clips[m.Kind] == "" {
			clips[m.Kind] = x.c.ID
		}
	}
	err = s.save(j, func() {
		j.Clips = clips
		j.Step, j.Phase, j.Percent, j.Paused, j.Error, j.Note = soundDone, phaseEnd, 100, false, nil, note
		if now.At != nil {
			j.StartUs = *now.At
		}
		if now.Partial {
			j.Step = soundPartial
			j.Note = joinNotes(note, partialNote)
		}
	})
	s.refreshBalance(j)
	return err
}

const partialNote = "没拆成分轨，只扣了基础价"

var errSoundMedia = errors.New("素材不在草稿里")

// ack 告诉服务端都存好了。发不出去也不耽误写入，之后再补。
func (s *SoundStudio) ack(j *soundJob) bool {
	now := s.snap(j)
	if now.Acked || now.RemoteID == "" {
		return true
	}
	err := s.link.json(s.ctx, j.Owner, http.MethodPost, "jobs/"+now.RemoteID+"/ack", nil, nil, nil)
	var he *soundHTTPError
	if err != nil && !(errors.As(err, &he) && (he.Status == 404 || he.Status == 410)) {
		return false
	}
	return s.save(j, func() { j.Acked = true }) == nil
}

func (s *SoundStudio) refreshBalance(j *soundJob) {
	if c, err := s.fetchConfig(j.Owner); err == nil {
		_ = s.save(j, func() { j.BalanceMicros = c.BalanceMicros })
		s.e.Hub.Publish(Event{Type: "sound.config"})
	}
}

// ---------- 报价和下单 ----------

func (s *SoundStudio) fetchConfig(owner string) (*SoundConfig, error) {
	var c SoundConfig
	if err := s.link.json(s.ctx, owner, http.MethodGet, "config", nil, nil, &c); err != nil {
		return nil, err
	}
	if !safeSoundText(c.Reason) && c.Reason != "" {
		c.Reason = "声音设计暂时不能用"
	}
	list := c.Kinds
	c.Kinds = nil
	for _, k := range soundKinds {
		info := SoundKindInfo{ID: k}
		if i := slices.IndexFunc(list, func(x SoundKindInfo) bool { return x.ID == k }); i >= 0 {
			info = list[i]
		}
		info.Name = soundTitles[k]
		c.Kinds = append(c.Kinds, info)
	}
	c.LoggedIn, c.Online = true, true
	if owner != "" {
		s.mu.Lock()
		s.config, s.cfgOf = &c, owner
		s.mu.Unlock()
	}
	return &c, nil
}

// Config 没登录、离线也给出能显示的内容。
func (s *SoundStudio) Config() SoundConfig {
	s.e.AI.toolboxIdentity()
	sess, why := s.link.session()
	base := SoundConfig{MinDesignUs: soundMinDesignUs, MinSplitUs: soundMinSplitUs, MaxUs: soundMaxUs, Online: s.link.isOnline()}
	for _, k := range soundKinds {
		base.Kinds = append(base.Kinds, SoundKindInfo{ID: k, Name: soundTitles[k]})
	}
	if why != nil {
		base.Reason = why.Message
		return base
	}
	c, err := s.fetchConfig(sess.owner())
	if err == nil {
		return *c
	}
	var se *SoundError
	var he *soundHTTPError
	if errors.As(err, &he) {
		se = &he.SoundError
	} else if !errors.As(err, &se) {
		se = errSoundServer
	}
	_, why = s.link.session()
	base.LoggedIn, base.Online, base.Reason = why == nil, s.link.isOnline(), se.Message
	if se == errSoundOffline {
		base.Reason = "网络连不上，暂时不能生成"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.config != nil && s.cfgOf == sess.owner() && base.LoggedIn {
		c := *s.config
		c.Open, c.SplitOpen, c.Online, c.Reason = false, false, base.Online, base.Reason
		return c
	}
	return base
}

type soundQuoteArgs struct {
	ProjectID string   `json:"projectId"`
	Rev       int64    `json:"rev"`
	Action    string   `json:"action"`
	Scope     string   `json:"scope"`
	ClipID    string   `json:"clipId"`
	StartUs   int64    `json:"startUs"`
	EndUs     int64    `json:"endUs"`
	Kinds     []string `json:"kinds"`
}

func (s *SoundStudio) Quote(a soundQuoteArgs) (*SoundQuote, error) {
	if a.Action != "design" && a.Action != "split" {
		return nil, soundErr("bad_action", "请选择生成声音或拆分声音")
	}
	kinds, err := cleanKinds(a.Kinds)
	if err != nil {
		return nil, err
	}
	p, err := s.e.GetProject(a.ProjectID)
	if err != nil || a.ProjectID == "" {
		return nil, errSoundGone
	}
	if p.Rev != a.Rev {
		return nil, &RevisionConflict{Rev: p.Rev}
	}
	pick, err := pickSound(p, soundPick{Action: a.Action, Scope: a.Scope, ClipID: a.ClipID, StartUs: a.StartUs, EndUs: a.EndUs, Kinds: kinds})
	if err != nil {
		return nil, err
	}
	s.e.AI.toolboxIdentity()
	sess, why := s.link.session()
	if why != nil {
		return nil, why
	}
	s.mu.Lock()
	ver := ""
	if s.config != nil && s.cfgOf == sess.owner() {
		ver = s.config.Version
	}
	s.mu.Unlock()
	if ver == "" {
		c, err := s.fetchConfig(sess.owner())
		if err != nil {
			return nil, err
		}
		ver = c.Version
	}
	var q SoundQuote
	if err := s.link.json(s.ctx, sess.owner(), http.MethodPost, "quotes", nil, map[string]any{"action": a.Action, "kinds": kinds, "durationUs": pick.dur(), "configVersion": ver}, &q); err != nil {
		var he *soundHTTPError
		if errors.As(err, &he) && he.Code == "price_changed" {
			s.mu.Lock()
			s.config = nil // 下次用新价格
			s.mu.Unlock()
			s.e.Hub.Publish(Event{Type: "sound.config"})
		}
		return nil, err
	}
	if q.QuoteID == "" || q.PayableMicros < 0 || q.TotalMicros < 0 {
		return nil, errSoundServer
	}
	q.StartUs, q.DurationUs = pick.StartUs, pick.dur()
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, old := range s.quotes {
		if time.Since(old.at) > 10*time.Minute {
			delete(s.quotes, id)
		}
	}
	s.quotes[q.QuoteID] = &heldQuote{q, pick, p.ID, sess.owner(), time.Now()}
	return &q, nil
}

type soundJobArgs struct {
	ProjectID       string `json:"projectId"`
	Rev             int64  `json:"rev"`
	QuoteID         string `json:"quoteId"`
	RequestID       string `json:"requestId"`
	Prompt          string `json:"prompt"`
	Original        string `json:"original"`
	ReplaceDesignID string `json:"replaceDesignId"`
	// ConfirmDuplicate 用户在确认框里同意了：这一段正在做，还要另外再做一份、再扣一次
	ConfirmDuplicate bool `json:"confirmDuplicate"`
}

// soundRunning：这一段已经有一个没做完的任务。没有下单，也没有扣积分。
type soundRunning struct {
	JobID string
	Other bool // 那个任务是另一个账号的，要换回去才会继续
}

func (r *soundRunning) Error() string {
	if r.Other {
		return "这一段有另一个账号的任务没做完，换回原账号会自动继续。这次没有下单，也没有扣积分"
	}
	return "这一段正在生成，没有重复下单，也没有再扣积分"
}

// runningOn 同一草稿、同一动作、还没做完，并且时间有重叠或者做的是同一个设计（design，再生成一版时带着）的任务。
// 有自己账号的先给自己的。调用时要拿着 s.mu。
func (s *SoundStudio) runningOn(p *Project, pick soundPick, design, owner string) *soundJob {
	var other *soundJob
	for _, j := range s.jobs {
		if !j.busyOn(p, pick, design) {
			continue
		}
		if j.Owner == owner {
			return j
		}
		other = j
	}
	return other
}

func (j *soundJob) busyOn(p *Project, pick soundPick, design string) bool {
	if j.ProjectID != p.ID || j.Action != pick.Action || slices.Contains([]string{soundDone, soundPartial, soundFailed, soundNeeds}, j.Step) {
		return false
	}
	if design != "" && j.DesignID == design { // 声音挪走了、换了一段画面，也还是同一个设计的下一版
		return true
	}
	// 画面挪过，声音会跟过去：按现在的位置比。被裁过、切开的，只要还是那段画面也算
	start := j.StartUs
	shift, ok := anchorShift(p, j.Pick.Anchors)
	if ok {
		start = max(0, start+shift)
	}
	return start < pick.EndUs && pick.StartUs < start+j.DurationUs || !ok && slices.ContainsFunc(j.Pick.Anchors, func(a soundAnchor) bool {
		return slices.ContainsFunc(pick.Anchors, func(b soundAnchor) bool { return a.ClipID == b.ClipID })
	})
}

// Create 收下任务并落盘，之后都在后台做。
func (s *SoundStudio) Create(a soundJobArgs) (*LocalJob, error) {
	if !requestIDRe.MatchString(a.RequestID) {
		return nil, soundErr("bad_request", "请求号无效")
	}
	a.Prompt = strings.TrimSpace(a.Prompt)
	if len([]rune(a.Prompt)) > 2000 {
		return nil, soundErr("prompt_long", "额外要求最多 2000 字")
	}
	if a.Original == "" {
		a.Original = "keep"
	}
	if !slices.Contains([]string{"keep", "low", "mute"}, a.Original) {
		return nil, soundErr("bad_original", "请选择保留、压低或静音原声")
	}
	sess, why := s.link.session()
	if why != nil {
		return nil, why
	}
	p, err := s.e.GetProject(a.ProjectID)
	if err != nil || a.ProjectID == "" {
		return nil, errSoundGone
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, j := range s.jobs {
		if j.RequestID == a.RequestID && j.Owner == sess.owner() {
			if j.QuoteID != a.QuoteID || j.ProjectID != a.ProjectID {
				return nil, soundErr("conflict", "这个请求已经用在别的任务上")
			}
			return j.view(), nil
		}
	}
	q := s.quotes[a.QuoteID]
	if q == nil || q.proj != a.ProjectID || q.owner != sess.owner() {
		return nil, soundErr("quote_expired", "报价已失效，没有扣积分，请重新报价")
	}
	if p.Rev != a.Rev {
		return nil, &RevisionConflict{Rev: p.Rev}
	}
	pick, err := pickSound(p, q.pick)
	if err != nil {
		return nil, err
	}
	if pick.StartUs != q.StartUs || pick.dur() != q.DurationUs {
		return nil, soundErr("selection_changed", "选区变了，请重新报价")
	}
	// 检查和下面的登记在同一把锁里：连点、开两个窗口、两个请求同时到，都只成一个。报价留着，确认后还能用
	if !a.ConfirmDuplicate {
		if j := s.runningOn(p, pick, a.ReplaceDesignID, sess.owner()); j != nil {
			return nil, &soundRunning{j.JobID, j.Owner != sess.owner()}
		}
	}
	if pick.Action == "split" && a.Prompt != "" {
		a.Prompt = ""
	}
	j := &soundJob{Owner: sess.owner(), Pick: pick, QuoteID: a.QuoteID, Prompt: a.Prompt, Original: a.Original, Phase: phaseRead, StageAt: time.Now(), wake: make(chan struct{}, 1)}
	j.LocalJob = LocalJob{JobID: newID("sj"), RequestID: a.RequestID, ProjectID: p.ID, Action: pick.Action, Kinds: pick.Kinds, StartUs: pick.StartUs, DurationUs: pick.dur(),
		Step: soundRead, PayableMicros: q.PayableMicros, BalanceMicros: q.BalanceMicros, CreatedAt: time.Now()}
	j.DesignID, j.Version, j.Replace = s.nextVersion(p, pick, a.ReplaceDesignID)
	dir := s.dir(j.JobID)
	err = os.MkdirAll(dir, 0o700)
	if err == nil {
		err = sfxWrite(filepath.Join(dir, "project.json"), snapshot(p))
	}
	if err == nil {
		err = sfxWrite(filepath.Join(dir, "job.json"), mustJSON(j))
	}
	if err != nil {
		_ = os.RemoveAll(dir)
		if diskFull(err) {
			return nil, soundErr("disk_full", "磁盘空间不足，没有提交，也没有扣积分")
		}
		return nil, soundErr("save", "任务保存失败，没有提交，也没有扣积分")
	}
	delete(s.quotes, a.QuoteID)
	s.jobs[j.JobID] = j
	s.start(j)
	return j.view(), nil
}

// nextVersion 同一选区再做一次是同一个设计的下一版。撤销过、正在做的版本号都不重复用。
func (s *SoundStudio) nextVersion(p *Project, pick soundPick, want string) (string, int, bool) {
	id, replace := "", false
	for _, d := range p.SoundDesigns {
		if p.sameSoundSpot(d, pick) && (id == "" || d.ID == want) {
			id = d.ID
		}
	}
	// 指明了换哪个设计，声音被挪过也还是它的下一版；时间线上已经没有它了才当新的
	if d := p.soundDesign(want); d != nil && d.ID != id && d.Action == pick.Action && len(p.soundPieces(d.ID)) > 0 {
		id, replace = d.ID, true
	}
	if id == "" { // 上一版还在做，或者写入被撤销了
		for _, j := range s.jobs {
			if j.ProjectID == p.ID && j.Action == pick.Action && j.StartUs == pick.StartUs && j.DurationUs == pick.dur() && j.Pick.ClipID == pick.ClipID && j.Step != soundFailed && p.soundDesign(j.DesignID) == nil {
				id = j.DesignID
			}
		}
	}
	if id == "" {
		return newID("sd"), 1, false
	}
	n := 0
	if d := p.soundDesign(id); d != nil {
		for _, v := range d.Versions {
			n = max(n, v.Version)
		}
	}
	for _, j := range s.jobs {
		if j.DesignID == id {
			n = max(n, j.Version)
		}
	}
	return id, n + 1, replace
}

func (s *SoundStudio) Jobs(project string) []*LocalJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []*LocalJob{}
	for _, j := range s.jobs {
		if project == "" || j.ProjectID == project {
			out = append(out, j.view())
		}
	}
	slices.SortFunc(out, func(a, b *LocalJob) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return out
}

func (s *SoundStudio) Job(id string) (*LocalJob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if j := s.jobs[id]; j != nil {
		return j.view(), nil
	}
	return nil, soundErr("not_found", "没有找到这个任务")
}

// Place 用户选好了放哪。写入被撤销以后也能用它重新放一次。
func (s *SoundStudio) Place(id, where string, startUs int64) (*LocalJob, error) {
	s.mu.Lock()
	j := s.jobs[id]
	s.mu.Unlock()
	if j == nil {
		return nil, soundErr("not_found", "没有找到这个任务")
	}
	now := s.snap(j)
	p, err := s.e.GetProject(now.ProjectID)
	if err != nil {
		return nil, errSoundGone
	}
	d := p.soundDesign(now.DesignID)
	written := d != nil && d.version(now.Version) != nil
	if now.Phase != phasePlace && !(now.Phase == phaseEnd && len(now.Takes) > 0 && !written) {
		return nil, soundErr("not_waiting", "这个任务不需要选位置")
	}
	at := now.Pick.StartUs
	switch where {
	case "original":
	case "playhead":
		if startUs < 0 || startUs > maxTimeUs {
			return nil, soundErr("bad_time", "位置无效")
		}
		at = startUs
		if validFPS(p.FPS) {
			at = frameUs(frameOf(startUs, p.FPS), p.FPS)
		}
	default:
		return nil, soundErr("bad_where", "请选择放回原位置或播放头")
	}
	if err := s.save(j, func() { j.At, j.Phase, j.Step, j.Error = &at, phaseWrite, soundWrite, nil }); err != nil {
		if diskFull(err) {
			return nil, soundErr("disk_full", "磁盘空间不足，请清理后再试")
		}
		return nil, soundErr("save", "保存失败，请再试一次")
	}
	s.mu.Lock()
	s.start(j)
	s.mu.Unlock()
	return s.Job(id)
}

func (s *SoundStudio) Recharge() error {
	sess, _ := s.link.session()
	base := DefaultCloudURL
	if u, err := url.Parse(sess.Base); err == nil && u.Host != "" {
		base = u.Scheme + "://" + u.Host
	}
	if openBrowser(base+"/") != nil {
		return errNoBrowser
	}
	return nil
}
