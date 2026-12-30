package speech

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

func errorIs(err, target error) bool { return errors.Is(err, target) }

// 状态。界面按它决定显示「下载」「继续下载」「重新安装」还是「可以用」。
const (
	StateNone        = "none"        // 没有安装
	StatePartial     = "partial"     // 下载到一半
	StateDownloading = "downloading" // 正在下载
	StateInstalling  = "installing"  // 正在解压和检查
	StateReady       = "ready"
	StateBroken      = "broken"      // 装过，但文件缺了或大小不对
	StateUnsupported = "unsupported" // 这个系统没有对应的程序
)

// 识别方式。
const (
	EngineStandard = "standard" // 中英日韩粤
	EngineEnglish  = "english"  // 英文句子再用英文模型听一遍
)

var (
	ErrNotInstalled = errors.New("本机语音识别还没有安装")
	ErrBusy         = errors.New("正在下载或安装，请等它完成或先取消")
	ErrInUse        = errors.New("正在识别，请等它完成或先停止")
	ErrDisk         = errors.New("磁盘空间不够")
	ErrDamaged      = errors.New("下载的文件不完整或被改过，已经删掉。请重新下载")
	ErrUnsupported  = errors.New("本机识别暂时不支持这个系统")
)

// Status 给界面看。
type Status struct {
	State   string  `json:"state"`
	Engine  string  `json:"engine"`  // 正在用的识别方式
	English string  `json:"english"` // 英文增强的状态
	Dir     string  `json:"dir"`
	Used    int64   `json:"usedBytes"`
	Need    int64   `json:"needBytes"`        // 基础部分还要下载多少
	NeedEN  int64   `json:"needEnglishBytes"` // 英文增强还要下载多少
	Total   int64   `json:"totalBytes,omitempty"`
	Done    int64   `json:"doneBytes,omitempty"`
	Error   string  `json:"error,omitempty"`
	Running bool    `json:"running,omitempty"` // 正在识别
	Mirror  bool    `json:"mirror,omitempty"`  // 从站长给的地址下载
	Speed   float64 `json:"bytesPerSecond,omitempty"`
}

type config struct {
	Dir    string `json:"dir,omitempty"`
	Engine string `json:"engine,omitempty"`
}

// Manager 管理安装和识别。识别同时只跑一个，其余排队。
type Manager struct {
	base     string // 默认位置和设置文件所在目录
	platform string
	// Mirror 返回站长设的下载地址，没有就返回空
	Mirror func() string
	// Changed 在状态变化时调用，可为空
	Changed func(Status)

	free func(string) (int64, bool)
	slot chan struct{}

	mu       sync.Mutex
	cfg      config
	phase    string // downloading | installing
	total    int64
	done     int64
	speed    float64
	lastErr  string
	cancel   context.CancelFunc
	finished chan struct{}
	running  bool
	lastPush time.Time
	meter    meter
}

// New 的 base 是数据目录下的 speech 目录。
func New(base string) *Manager {
	m := &Manager{base: base, platform: ThisPlatform(), free: freeSpace, slot: make(chan struct{}, 1)}
	if b, err := os.ReadFile(m.configFile()); err == nil {
		_ = json.Unmarshal(b, &m.cfg)
	}
	if m.cfg.Engine != EngineEnglish {
		m.cfg.Engine = EngineStandard
	}
	// 清理上次没来得及删的临时声音。刚用过的不动，可能是另一个窗口正在识别
	work := filepath.Join(m.root(), "work")
	left, _ := os.ReadDir(work)
	for _, d := range left {
		if st, err := d.Info(); err == nil && time.Since(st.ModTime()) > time.Hour {
			_ = os.RemoveAll(filepath.Join(work, d.Name()))
		}
	}
	return m
}

func (m *Manager) configFile() string { return filepath.Join(m.base, "settings.json") }

func (m *Manager) saveConfigLocked() error {
	if err := os.MkdirAll(m.base, 0o755); err != nil {
		return err
	}
	b, _ := json.Marshal(m.cfg)
	tmp := m.configFile() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, m.configFile())
}

func (m *Manager) root() string {
	if m.cfg.Dir != "" {
		return m.cfg.Dir
	}
	return filepath.Join(m.base, "files")
}

func (m *Manager) packDir(p Pack) string { return packDir(m.root(), p) }

func packDir(root string, p Pack) string {
	name := p.ID
	if p.ID == packEngine {
		name += "-" + engineVersion
	}
	return filepath.Join(root, name)
}

func (p Pack) installed() []packFile {
	if len(p.Files) == 0 {
		return []packFile{{filepath.Base(p.Path), p.Size}}
	}
	return p.Files
}

// check 看一个文件包装好了没有：每个文件都在，大小也对。
func installedPack(root string, p Pack) Pack {
	if p.ID == packEnglish && p.Path == previousEnglish.Path && checkFiles(root, previousEnglish) == StateReady {
		return previousEnglish
	}
	return p
}
func check(root string, p Pack) string { return checkFiles(root, installedPack(root, p)) }
func checkFiles(root string, p Pack) string {
	dir := packDir(root, p)
	if _, err := os.Stat(dir); err != nil {
		return StateNone
	}
	for _, f := range p.installed() {
		if st, err := os.Stat(filepath.Join(dir, f.Base)); err != nil || !st.Mode().IsRegular() || st.Size() != f.Size {
			return StateBroken
		}
	}
	return StateReady
}

func (m *Manager) partFile(p Pack) string {
	return filepath.Join(m.root(), "download", filepath.Base(p.Path)+".part")
}

// missing 还要装哪些，以及还要下载多少字节。
func (m *Manager) missingLocked(packs []Pack) (need []Pack, bytes int64, state string) {
	state = StateReady
	for _, p := range packs {
		s := check(m.root(), p)
		if s == StateReady {
			continue
		}
		need = append(need, p)
		have := int64(0)
		if st, err := os.Stat(m.partFile(p)); err == nil {
			have = min(st.Size(), p.Size)
		}
		bytes += p.Size - have
		switch {
		case s == StateBroken:
			state = StateBroken
		case have > 0 && state != StateBroken:
			state = StatePartial
		case state == StateReady:
			state = StateNone
		}
	}
	return
}

func (m *Manager) splitPacks() (basic []Pack, english []Pack, ok bool) {
	all, ok := Packs(m.platform, true)
	for _, p := range all {
		if p.ID == packEnglish {
			english = append(english, p)
		} else {
			basic = append(basic, p)
		}
	}
	return basic, english, ok
}

// Ready 表示现在就能识别。
func (m *Manager) Ready() bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	basic, _, ok := m.splitPacks()
	if !ok || m.phase == "installing" {
		return false
	}
	need, _, _ := m.missingLocked(basic)
	return len(need) == 0
}

func (m *Manager) Status() Status {
	if m == nil {
		return Status{State: StateUnsupported, English: StateNone, Engine: EngineStandard}
	}
	mirror := m.mirror() != "" // 会去拿别的锁，不能在自己的锁里调用
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.statusLocked()
	s.Mirror = mirror
	return s
}

func (m *Manager) statusLocked() Status {
	out := Status{Engine: m.cfg.Engine, Dir: m.root(), Error: m.lastErr, Running: m.running, English: StateNone}
	basic, english, ok := m.splitPacks()
	if !ok {
		out.State = StateUnsupported
		return out
	}
	_, out.Need, out.State = m.missingLocked(basic)
	_, out.NeedEN, out.English = m.missingLocked(english)
	for _, p := range append(basic, english...) {
		if check(m.root(), p) != StateNone {
			for _, f := range installedPack(m.root(), p).installed() {
				if st, err := os.Stat(filepath.Join(m.packDir(p), f.Base)); err == nil {
					out.Used += st.Size()
				}
			}
		}
	}
	if m.phase != "" {
		out.Total, out.Done, out.Speed = m.total, m.done, m.speed
		if out.State == StateReady {
			out.English = m.phase
		} else {
			out.State = m.phase
		}
	}
	return out
}

func (m *Manager) mirror() string {
	if m.Mirror == nil {
		return ""
	}
	return m.Mirror()
}

func (m *Manager) push(force bool) {
	m.mu.Lock()
	if !force && time.Since(m.lastPush) < 300*time.Millisecond {
		m.mu.Unlock()
		return
	}
	m.lastPush = time.Now()
	f := m.Changed
	m.mu.Unlock()
	if f != nil {
		f(m.Status())
	}
}

// Use 切换识别方式。英文增强要先装好。
func (m *Manager) Use(engine string) error {
	if engine != EngineStandard && engine != EngineEnglish {
		return errors.New("没有这种识别方式")
	}
	m.mu.Lock()
	if engine == EngineEnglish {
		_, english, ok := m.splitPacks()
		if need, _, _ := m.missingLocked(english); !ok || len(need) > 0 {
			m.mu.Unlock()
			return errors.New("请先下载英文增强")
		}
	}
	old := m.cfg
	m.cfg.Engine = engine
	err := m.saveConfigLocked()
	if err != nil {
		m.cfg = old
	}
	m.mu.Unlock()
	m.push(true)
	return err
}

// Engine 是现在会用的识别方式；英文模型丢了就用标准的。
func (m *Manager) Engine() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cfg.Engine == EngineEnglish {
		_, english, _ := m.splitPacks()
		if need, _, _ := m.missingLocked(english); len(need) == 0 {
			return EngineEnglish
		}
	}
	return EngineStandard
}

// begin 占住安装流程；识别进行中不能动文件。
func (m *Manager) begin(phase string) (context.Context, func(error), error) {
	select {
	case m.slot <- struct{}{}:
	default:
		return nil, nil, m.busy()
	}
	m.mu.Lock()
	ctx, cancel := context.WithCancel(context.Background())
	m.phase, m.cancel, m.lastErr, m.total, m.done, m.speed, m.meter = phase, cancel, "", 0, 0, 0, meter{}
	fin := make(chan struct{})
	m.finished = fin
	m.mu.Unlock()
	return ctx, func(err error) {
		cancel()
		m.mu.Lock()
		m.phase, m.cancel, m.finished = "", nil, nil
		if err != nil && !errors.Is(err, context.Canceled) {
			m.lastErr = err.Error()
		}
		m.mu.Unlock()
		<-m.slot
		close(fin)
		m.push(true)
	}, nil
}

func (m *Manager) busy() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.phase != "" {
		return ErrBusy
	}
	return ErrInUse
}

// Cancel 停止下载。下好的部分留着，下次接着下。
func (m *Manager) Cancel() {
	m.mu.Lock()
	cancel, fin := m.cancel, m.finished
	m.mu.Unlock()
	if cancel == nil {
		return
	}
	cancel()
	select {
	case <-fin:
	case <-time.After(5 * time.Second):
	}
}

// Remove 删除识别程序和模型。only 为 english 时只删英文增强。只删自己装的目录。
func (m *Manager) Remove(only string) error {
	_, end, err := m.begin("installing")
	if err != nil {
		return err
	}
	m.mu.Lock()
	root := m.root()
	if only == EngineEnglish || m.cfg.Engine == EngineEnglish {
		m.cfg.Engine = EngineStandard
		_ = m.saveConfigLocked()
	}
	m.mu.Unlock()
	err = removeFiles(root, only == EngineEnglish)
	end(err)
	return err
}

func removeFiles(root string, english bool) error {
	names := []string{packEnglish}
	if !english {
		names = []string{packEnglish, packModel, packVAD, packEngine + "-" + engineVersion, "download", "work"}
	}
	var err error
	for _, n := range names {
		err = errors.Join(err, os.RemoveAll(filepath.Join(root, n)))
	}
	if !english {
		_ = os.Remove(root) // 空了才会删掉
	}
	if err != nil {
		return fmt.Errorf("有文件没有删掉，可能正被占用：%w", err)
	}
	return nil
}

// Folder 是用户选的目录里真正存放文件的子目录。
const Folder = "huahua-speech"

// Move 把已经装好的文件搬到别的位置。先复制、核对，再切换，最后删旧的；中途失败时原来的照常能用。
func (m *Manager) Move(dir string) error {
	if !filepath.IsAbs(dir) {
		return errors.New("请填写完整的文件夹路径")
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return errors.New("没有这个文件夹")
	}
	ctx, end, err := m.begin("installing")
	if err != nil {
		return err
	}
	err = m.move(ctx, filepath.Join(filepath.Clean(dir), Folder))
	end(err)
	return err
}

func (m *Manager) move(ctx context.Context, to string) error {
	m.mu.Lock()
	from := m.root()
	m.mu.Unlock()
	if to == from {
		return nil
	}
	if err := os.MkdirAll(to, 0o755); err != nil {
		return errors.New("这个文件夹不能写入")
	}
	basic, english, _ := m.splitPacks()
	var have []Pack
	total := int64(0)
	for _, p := range append(basic, english...) {
		p = installedPack(from, p)
		if check(from, p) == StateReady {
			have = append(have, p)
			total += p.Unpacked
		}
	}
	if n, ok := m.free(to); ok && n < total+spare {
		return fmt.Errorf("%w：还需要 %s", ErrDisk, size(total+spare-n))
	}
	m.mu.Lock()
	m.total = total
	m.mu.Unlock()
	for _, p := range have {
		if err := m.copyPack(ctx, from, to, p); err != nil {
			_ = removeFiles(to, false)
			return err
		}
	}
	m.mu.Lock()
	old := m.cfg
	m.cfg.Dir = to
	err := m.saveConfigLocked()
	if err != nil {
		m.cfg = old
	}
	m.mu.Unlock()
	if err != nil {
		return errors.New("设置没有保存，仍在原来的位置")
	}
	_ = removeFiles(from, false)
	return nil
}

func (m *Manager) copyPack(ctx context.Context, from, to string, p Pack) error {
	dst := packDir(to, p)
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return errors.New("这个文件夹不能写入")
	}
	for _, f := range p.installed() {
		src, err := os.Open(filepath.Join(packDir(from, p), f.Base))
		if err != nil {
			return errors.New("原来的文件读不出来")
		}
		err = m.write(ctx, filepath.Join(dst, f.Base), src, f.Size)
		src.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func size(n int64) string {
	if n >= 1<<30 {
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	}
	return fmt.Sprintf("%d MB", max(1, n/1000000))
}
