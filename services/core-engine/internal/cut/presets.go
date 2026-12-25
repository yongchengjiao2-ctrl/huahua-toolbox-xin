package cut

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// 我的预设：把片段的参数存起来，在别的片段、别的草稿上再用。存在本机，不进草稿。
// 存哪些参数、怎么套用由界面决定（editor/presets.ts），这里只负责存取，并挡住坏数据。

const (
	presetsMax   = 4 << 20
	presetsCount = 500
)

type Preset struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind,omitempty"` // 从哪种片段存的，只用来画示例
	// DurationUs 存的时候原片段多长，套到更短的片段上时按它压缩关键帧；老预设没有
	DurationUs int64 `json:"durationUs,omitempty"`
	// Parts：画面、调色、特效、动画、声音、文字各存了什么
	Parts map[string]json.RawMessage `json:"parts"`
}

var presetsFile sync.Mutex

func (e *Engine) presetsPath() string { return filepath.Join(e.DataDir, "presets.json") }

// Presets 读回全部预设；还没存过时是空的。文件坏了报错，不能当成空的让下一次保存把它盖掉。
func (e *Engine) Presets() ([]Preset, error) {
	presetsFile.Lock()
	defer presetsFile.Unlock()
	b, err := os.ReadFile(e.presetsPath())
	if errors.Is(err, os.ErrNotExist) {
		return []Preset{}, nil
	}
	if err != nil {
		return nil, errors.New("预设读不出来：" + err.Error())
	}
	var list []Preset
	if json.Unmarshal(b, &list) != nil {
		return nil, errors.New("预设文件损坏，没有动它：" + e.presetsPath())
	}
	return list, nil
}

func (e *Engine) SavePresets(list []Preset) ([]Preset, error) {
	if _, err := e.Presets(); err != nil {
		return nil, err
	}
	if len(list) > presetsCount {
		return nil, errors.New("预设最多存 500 个，先删掉一些")
	}
	seen := map[string]bool{}
	out := make([]Preset, 0, len(list))
	for _, p := range list {
		p.Name = strings.TrimSpace(p.Name)
		if p.ID == "" || seen[p.ID] || p.Name == "" || len(p.Parts) == 0 {
			return nil, errors.New("预设要有名字，并且至少存一样参数")
		}
		if r := []rune(p.Name); len(r) > 40 {
			p.Name = string(r[:40])
		}
		for _, v := range p.Parts {
			if !isObject(v) {
				return nil, errors.New("预设内容格式不对")
			}
		}
		seen[p.ID] = true
		out = append(out, p)
	}
	b, err := json.MarshalIndent(out, "", " ")
	if err != nil {
		return nil, err
	}
	if len(b) > presetsMax {
		return nil, errors.New("预设太大了，存不下")
	}
	presetsFile.Lock()
	defer presetsFile.Unlock()
	tmp := e.presetsPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return nil, err
	}
	return out, os.Rename(tmp, e.presetsPath())
}
