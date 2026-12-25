package cut

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
)

// 从草稿里移除素材。只改草稿，电脑上的原文件一律不碰。

// opDeleteMedia：mediaIds 是要移除的素材。时间线上还在用时，要 removeClips 才连片段一起删（同一步撤销）。
func opDeleteMedia(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		MediaIDs    []string `json:"mediaIds"`
		RemoveClips bool     `json:"removeClips"`
	}](raw)
	if err != nil {
		return nil, err
	}
	return removeMedia(p, a.MediaIDs, a.RemoveClips)
}

func removeMedia(p *Project, ids []string, removeClips bool) (*OpResult, error) {
	gone := map[string]bool{}
	name := ""
	for _, id := range ids {
		m := p.FindMedia(id)
		if m == nil {
			return nil, errors.New("素材不存在，可能已经删除")
		}
		gone[id] = true
		if name == "" {
			name = m.Name
		}
	}
	if len(gone) == 0 {
		return nil, errors.New("没有要删除的素材")
	}
	what := "「" + name + "」"
	if len(gone) > 1 {
		what = fmt.Sprintf("这 %d 个素材", len(gone))
	}
	var clips, locked []string
	inside := 0
	for _, t := range p.Tracks {
		n := len(clips) + inside
		for _, c := range t.Clips {
			if gone[c.MediaID] {
				clips = append(clips, c.ID)
			} else if c.Compound != nil {
				eachClipIn(c.Compound.Tracks, func(_ *Track, x *Clip) {
					if gone[x.MediaID] {
						inside++
					}
				})
			}
		}
		if t.Locked && len(clips)+inside > n {
			locked = append(locked, "「"+t.Name+"」")
		}
	}
	if len(locked) > 0 {
		return nil, fmt.Errorf("锁定的轨道%s上还在用%s，先解锁再删除", strings.Join(locked, "、"), what)
	}
	res := &OpResult{}
	uses := len(clips) + inside
	if uses > 0 {
		if !removeClips {
			return nil, fmt.Errorf("时间线上有 %d 处在用%s。要连片段一起删除，请传 removeClips: true", uses, what)
		}
		clips = append(clips, dropInside(p.Tracks, gone)...) // 里面删空了的复合片段整段删掉
	}
	if len(clips) > 0 {
		b, _ := json.Marshal(map[string]any{"clipIds": clips})
		r, err := opDeleteClips(p, b)
		if err != nil {
			return nil, err
		}
		res = r
	}
	p.Media = slices.DeleteFunc(p.Media, func(m *Media) bool { return gone[m.ID] })
	if gone[p.Cover] {
		p.Cover = ""
		pickCover(p)
	}
	res.Info = fmt.Sprintf("移除 %d 个素材、%d 个片段，原文件没有动", len(gone), uses)
	return res, nil
}

// dropInside 删掉复合片段里用到这些素材的片段，返回里面因此空了的复合片段。
func dropInside(tracks []*Track, gone map[string]bool) (empty []string) {
	for _, t := range tracks {
		for _, c := range t.Clips {
			if c.Compound == nil {
				continue
			}
			was := c.Compound.endUs()
			void := dropInside(c.Compound.Tracks, gone)
			for _, in := range c.Compound.Tracks {
				in.Clips = slices.DeleteFunc(in.Clips, func(x *Clip) bool { return gone[x.MediaID] || slices.Contains(void, x.ID) })
				if in.Main {
					packMain(in, "")
				}
			}
			if c.Compound.endUs() <= 0 {
				empty = append(empty, c.ID)
				continue
			}
			fitCompound(t, c, was)
		}
	}
	return empty
}

// pickCover：没有封面时用第一个有画面的素材。
func pickCover(p *Project) {
	if p.Cover != "" {
		return
	}
	for _, m := range p.Media {
		if m.Kind == "video" || m.Kind == "image" {
			p.Cover = m.ID
			return
		}
	}
}

// ---------- 导入与撤销 ----------

// importMark 记下一次导入发生在哪个版本。导入不是撤销步骤，但撤销恢复的是整份草稿，
// 回到导入之前的版本时要把这些素材补回去，否则刚导入的素材会跟着消失。
type importMark struct {
	rev     int64
	media   []*Media
	folders []string
}

func (h *history) keepImports(p *Project) {
	for _, m := range p.Media {
		if now, ok := h.files[m.ID]; ok && now.Path == m.Path && now.Edition != m.Edition {
			m.takeFile(&now)
			m.Edition, m.Stamp = now.Edition, now.Stamp
		}
	}
	added := false
	for _, mark := range h.imports {
		if p.Rev >= mark.rev {
			continue // 这个版本里已经有了；没有说明是后来删掉的
		}
		for _, f := range mark.folders {
			ensureFolder(p, f)
		}
		for _, m := range mark.media {
			if p.FindMedia(m.ID) != nil || slices.ContainsFunc(p.Media, func(x *Media) bool { return x.Path == m.Path }) {
				continue
			}
			cp := *m
			p.Media = append(p.Media, &cp)
			ensureFolder(p, cp.Folder)
			adoptCanvas(p, &cp)
			added = true
		}
	}
	if added {
		pickCover(p)
	}
}

// replaces：m 是刚识别的，和草稿里的 old 路径相同。文件内容换过才算。
// 旧草稿没有记大小和修改时间，只能看时长；宽高可能是早先记反了，不作数。
func (m *Media) replaces(old *Media) bool {
	if m.Stamp == "" {
		return false
	}
	if old.Stamp != "" {
		return m.Stamp != old.Stamp
	}
	return old.DurationUs != m.DurationUs
}

// takeFile 换成新文件的信息；画面笔记作废。
func (m *Media) takeFile(now *Media) {
	m.Kind, m.DurationUs, m.Width, m.Height, m.HasAudio, m.Scene = now.Kind, now.DurationUs, now.Width, now.Height, now.HasAudio, nil
}

// renewAnalysis：文件换过，原来的镜头、节拍、台词都不对了。
func (e *Engine) renewAnalysis(pid, mid string) {
	_ = os.Remove(e.speechPart(pid, mid))
	a := e.an()
	a.mu.Lock()
	defer a.mu.Unlock()
	pa := e.paLocked(pid)
	it := pa.items[mid]
	if it == nil {
		return
	}
	*it = MediaAnalysis{MediaID: mid, Status: it.Status, Cost: it.Cost}
	if it.Status == "running" && pa.cancel != nil {
		pa.cancel() // 还在队列里，停下以后从头来
	} else if it.Status == "done" {
		it.Status = ""
	}
	e.saveAnalysisLocked(pid, pa)
}

// adoptCanvas：画幅「原始」时，第一个画面素材决定画布大小。
func adoptCanvas(p *Project, m *Media) {
	if p.AutoCanvas {
		if w, h, ok := canvasFromMedia(m, 0); ok {
			p.Width, p.Height, p.AutoCanvas = w, h, false
		}
	}
}

// ---------- 删除与素材分析 ----------

// mediaMoved 在素材被删掉或撤销回来以后核对分析：删掉的停下，回来的接着做。持有 e.mu 时调用。
func (e *Engine) mediaMoved(prev, next *Project) {
	var ids []string
	for _, m := range prev.Media {
		if next.FindMedia(m.ID) == nil {
			ids = append(ids, m.ID)
		}
	}
	for _, m := range next.Media {
		if prev.FindMedia(m.ID) == nil {
			ids = append(ids, m.ID)
		}
	}
	if len(ids) > 0 {
		go e.syncAnalysis(next.ID, ids)
	}
}

// syncAnalysis 只看草稿当前的样子，连续删除、撤销时先后到达也不会弄反。
func (e *Engine) syncAnalysis(pid string, ids []string) {
	p, err := e.GetProject(pid)
	if err != nil {
		return
	}
	a := e.an()
	a.mu.Lock()
	pa := e.paLocked(pid)
	var back []string
	changed := false
	for _, id := range ids {
		it := pa.items[id]
		if it == nil {
			continue
		}
		if p.FindMedia(id) != nil {
			switch {
			case pa.paused:
			case it.Status == "paused":
				back = append(back, id)
			case it.Status == "running" && !containsStr(pa.queue, id):
				pa.queue = append(pa.queue, id) // 刚叫停、还没停下来
			}
			continue
		}
		pa.queue = removeStr(pa.queue, id)
		switch it.Status {
		case "running":
			if pa.cancel != nil {
				pa.cancel()
			}
			changed = true
		case "waiting":
			it.Status, changed = "paused", true
		}
	}
	if changed {
		e.saveAnalysisLocked(pid, pa)
	}
	a.mu.Unlock()
	if changed {
		e.publishAnalysis(pid)
	}
	if len(back) > 0 && e.AutoAnalyze {
		_, _ = e.StartAnalysis(pid, back, false)
	}
}
