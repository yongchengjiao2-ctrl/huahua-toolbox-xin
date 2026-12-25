package cut

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// 旧版不认识复合片段的内容，在旧版里改一下草稿，内容就从 project.json 里丢了。
// 所以另存一份 compounds.json（按片段编号）：新版再打开时，内容空了的从这里找回来。

func (e *Engine) compoundsPath(id string) string {
	return filepath.Join(e.ProjectDir(id), "compounds.json")
}

// keepCompounds 保存草稿时顺便存一份；没有复合片段时不留文件。存不进去不影响保存草稿。
func (e *Engine) keepCompounds(p *Project) {
	all := map[string]*Compound{}
	for _, t := range p.Tracks {
		for _, c := range t.Clips {
			if c.Compound != nil {
				all[c.ID] = c.Compound
			}
		}
	}
	path := e.compoundsPath(p.ID)
	if len(all) == 0 {
		_ = os.Remove(path)
		return
	}
	b, err := json.Marshal(all)
	if err != nil {
		return
	}
	tmp := path + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		_ = os.Rename(tmp, path)
	}
}

// recoverCompounds 打开草稿时补回丢掉的内容。
func (e *Engine) recoverCompounds(p *Project) {
	var all map[string]*Compound
	for _, t := range p.Tracks {
		for _, c := range t.Clips {
			if c.Compound != nil || c.Kind != "compound" {
				continue
			}
			if all == nil {
				b, err := os.ReadFile(e.compoundsPath(p.ID))
				if err != nil || json.Unmarshal(b, &all) != nil {
					return
				}
			}
			c.Compound = all[c.ID]
		}
	}
}
