package cut

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 素材文件的创建时间，素材栏按它排序时用。新导入的记在素材上；老素材没有记，界面用到时在后台补读，
// 只放在内存里，不写进草稿。网络盘可能很慢甚至断开，所以每个文件有时限，一处读不动就不再试同一个位置。

// FileTime：At 毫秒；ByMod 表示取不到创建时间，用的是修改时间。都没有时 At 为 0。
type FileTime struct {
	At    int64 `json:"at"`
	ByMod bool  `json:"byMod,omitempty"`
}

const (
	timeLimit = 4 * time.Second        // 一个文件最多等多久
	timeRetry = time.Minute            // 没读到的，过多久可以再试
	timeWait  = 250 * time.Millisecond // 一次请求最多等多久，没读完的下次再来拿
)

func fileTime(st os.FileInfo) FileTime {
	if at := bornAt(st); at > 0 {
		return FileTime{At: at}
	}
	return FileTime{At: st.ModTime().UnixMilli(), ByMod: true}
}

type timeEntry struct {
	FileTime
	until time.Time // 零值 = 一直有效
	busy  bool
}

type mediaTimes struct {
	mu    sync.Mutex
	known map[string]*timeEntry
	dead  map[string]time.Time // 读不动的位置（盘符、共享目录）
	slots chan struct{}
	stat  func(string) (os.FileInfo, error)
}

func newMediaTimes() *mediaTimes {
	return &mediaTimes{known: map[string]*timeEntry{}, dead: map[string]time.Time{}, slots: make(chan struct{}, 4), stat: os.Stat}
}

// placeOf 文件在哪个盘或哪个共享上。
func placeOf(p string) string {
	if v := filepath.VolumeName(p); v != "" {
		return strings.ToLower(v)
	}
	return filepath.Dir(p)
}

// stampTime 导入时记下的修改时间。文件现在打不开时用它。
func stampTime(m *Media) FileTime {
	_, ms, _ := strings.Cut(m.Stamp, ":")
	at, _ := strconv.ParseInt(ms, 10, 64)
	return FileTime{At: at, ByMod: at > 0}
}

func (t *mediaTimes) read(m *Media, e *timeEntry) {
	t.slots <- struct{}{}
	defer func() { <-t.slots }()
	place := placeOf(m.Path)
	t.mu.Lock()
	skip := time.Now().Before(t.dead[place])
	t.mu.Unlock()
	var got FileTime
	err := errTooSlow
	if !skip {
		var st os.FileInfo
		if st, err = limited(context.Background(), timeLimit, func(context.Context) (os.FileInfo, error) { return t.stat(m.Path) }); err == nil {
			got = fileTime(st)
		}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	e.busy = false
	if err != nil {
		got, e.until = stampTime(m), time.Now().Add(timeRetry)
		if errors.Is(err, errTooSlow) && !skip {
			t.dead[place] = e.until
		}
	}
	e.FileTime = got
}

// MediaTimes 返回这些素材的创建时间，以及还有几个没读完。不会因为网络盘慢而一直等。
func (e *Engine) MediaTimes(projectID string) (map[string]FileTime, int, error) {
	p, err := e.GetProject(projectID)
	if err != nil {
		return nil, 0, err
	}
	t, out := e.times, map[string]FileTime{}
	collect := func() (pending int) {
		t.mu.Lock()
		defer t.mu.Unlock()
		for _, m := range p.Media {
			if m.MadeAt > 0 {
				out[m.ID] = FileTime{At: m.MadeAt, ByMod: m.MadeByMod}
				continue
			}
			key := m.Path + "|" + m.Stamp
			have := t.known[key]
			if have == nil || !have.busy && !have.until.IsZero() && time.Now().After(have.until) {
				have = &timeEntry{busy: true}
				t.known[key] = have
				go t.read(m, have)
			}
			if have.busy {
				pending++
			} else {
				out[m.ID] = have.FileTime
			}
		}
		return pending
	}
	pending := collect()
	for end := time.Now().Add(timeWait); pending > 0 && time.Now().Before(end); pending = collect() {
		time.Sleep(15 * time.Millisecond)
	}
	return out, pending, nil
}
