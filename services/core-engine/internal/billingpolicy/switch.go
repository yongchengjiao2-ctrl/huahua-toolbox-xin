// Package billingpolicy 保存站长后台的「积分收费」开关（HC-28）。
//
// 会员（membership）、授权（licensing）、权益（entitlement）共用同一个 Flag，
// 所以开关只有一份状态，不会出现只切了一部分的情况。
package billingpolicy

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Flag 是「首月全开放、不扣积分」标志。零值和 nil 都表示正常扣费。
type Flag struct{ free atomic.Bool }

func (f *Flag) Free() bool { return f != nil && f.free.Load() }

func (f *Flag) SetFree(free bool) { f.free.Store(free) }

const (
	FileName = "points_billing.json"

	SourceEnv     = "env"     // 后台没有设置过，由环境变量 HUAHUA_ENABLE_POINTS_BILLING 决定
	SourceAdmin   = "admin"   // 后台设置过，以后台为准
	SourceDamaged = "damaged" // 设置文件读不出来：先不扣积分，等站长重新设置
)

var (
	// ErrConflict：页面看到的不是最新状态（别人刚改过），需要重新读取。
	ErrConflict = errors.New("积分收费设置已被修改，请重新读取后再切换")
	ErrActor    = errors.New("缺少操作人")
)

// State 是开关当前状态。
type State struct {
	Enabled   bool       `json:"enabled"`
	Source    string     `json:"source"`
	Rev       int64      `json:"rev"`
	UpdatedBy string     `json:"updatedBy,omitempty"`
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
}

type stored struct {
	Enabled   *bool     `json:"enabled"`
	Rev       int64     `json:"rev"`
	UpdatedBy string    `json:"updatedBy"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Switch 读写开关并立即应用。
type Switch struct {
	mu    sync.Mutex
	file  string
	state State
	apply func(free bool)
	// notice 不为空时，打开收费要先让用户确认再扣（见 notice.go）。
	notice *Notice
}

// Open 读取后台设置；没有设置过时用 envEnabled。apply 在打开时和每次切换时调用，必须让所有计费入口立即生效。
func Open(dataDir string, envEnabled bool, apply func(free bool)) (*Switch, error) {
	s := &Switch{file: filepath.Join(dataDir, FileName), apply: apply, state: State{Enabled: envEnabled, Source: SourceEnv}}
	raw, err := os.ReadFile(s.file)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, fmt.Errorf("read points billing setting: %w", err)
	default:
		if saved, ok := parse(raw); ok {
			at := saved.UpdatedAt
			s.state = State{Enabled: *saved.Enabled, Source: SourceAdmin, Rev: saved.Rev, UpdatedBy: saved.UpdatedBy, UpdatedAt: &at}
		} else {
			// 站长设置过但读不出来。退回环境变量可能把站长关掉的收费重新打开，所以一律先不扣。
			s.state = State{Source: SourceDamaged}
		}
	}
	apply(!s.state.Enabled)
	return s, nil
}

func parse(raw []byte) (stored, bool) {
	var v stored
	d := json.NewDecoder(strings.NewReader(string(raw)))
	if d.Decode(&v) != nil || d.Decode(new(any)) != io.EOF || v.Enabled == nil || v.Rev < 1 {
		return stored{}, false
	}
	return v, true
}

// BindNotice 让开关切换时更新用户确认状态，并把当前状态记下来（用来发现改环境变量后重启）。
func (s *Switch) BindNotice(n *Notice) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notice = n
	return n.Observe(s.state.Enabled)
}

func (s *Switch) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// Set 先落盘再生效；落盘失败时状态不变。rev 是调用方看到的版本，不一致时返回 ErrConflict。
func (s *Switch) Set(enabled bool, rev int64, actor string) (before, after State, err error) {
	actor = strings.TrimSpace(actor)
	s.mu.Lock()
	defer s.mu.Unlock()
	before = s.state
	if actor == "" {
		return before, before, ErrActor
	}
	if rev != before.Rev {
		return before, before, ErrConflict
	}
	now := time.Now().UTC()
	raw, err := json.MarshalIndent(stored{Enabled: &enabled, Rev: before.Rev + 1, UpdatedBy: actor, UpdatedAt: now}, "", "  ")
	if err != nil {
		return before, before, err
	}
	if s.notice != nil {
		// 先进入新的一期，再开始收费：看得到新价格的请求一定也看得到新的一期。
		if err = s.notice.Observe(enabled); err != nil {
			return before, before, err
		}
	}
	if before.Source == SourceDamaged {
		if err = os.Rename(s.file, s.file+".damaged"); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return before, before, err
		}
	}
	if err = writeFile(s.file, raw); err != nil {
		return before, before, err
	}
	s.state = State{Enabled: enabled, Source: SourceAdmin, Rev: before.Rev + 1, UpdatedBy: actor, UpdatedAt: &now}
	s.apply(!enabled)
	return before, s.state, nil
}

func writeFile(path string, raw []byte) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(raw)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}
