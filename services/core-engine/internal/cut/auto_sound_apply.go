package cut

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/creation"
)

func (e *Engine) matchAutoSound(p *Project, v *autoSoundEvent, notes map[string]sfxNote, cache map[string][]MusicItem, used map[string]int) bool {
	q := strings.ToLower(v.Query)
	words := []string{q}
	for _, g := range soundNames {
		for _, alias := range g {
			if alias == q {
				words = g
				break
			}
		}
	}
	best := math.Inf(-1)
	key := ""
	consider := func(mid, lid, name string, sync, d int64, score float64) {
		if sync < 0 || d > 0 && sync >= d {
			return
		}
		k := mid + "|" + lid
		score -= float64(used[k]) * 1.5
		if d > 0 {
			score -= .35 * math.Abs(float64(d-v.DurationUs)) / float64(max(d, v.DurationUs))
		}
		if sync > 0 {
			score += .1
		}
		if score <= best {
			return
		}
		best, key = score, k
		v.MediaID, v.LibraryID, v.Name, v.SyncUs = mid, lid, name, sync
	}
	for _, m := range p.Media {
		n, ok := notes[m.ID]
		if !ok || m.Kind != "audio" || m.DurationUs <= 0 {
			continue
		}
		if containsSound(strings.ToLower(strings.Join(n.Tags, " ")+" "+n.Description+" "+m.Name), words) {
			consider(m.ID, "", m.Name, n.SyncUs, m.DurationUs, 2)
		}
	}
	if key == "" || used[key] > 0 {
		items, ok := cache[q]
		if !ok {
			items = e.Music.Search(q, "音效", 1, 24).Items
			cache[q] = items
		}
		for _, it := range items {
			score := 1.
			if containsSound(strings.ToLower(strings.Join(it.Tags, " ")), words) {
				score += .2
			}
			consider("", it.ID, it.Name, it.SyncUs, int64(it.DurationSec*1e6), score)
		}
	}
	if key == "" {
		return false
	}
	used[key]++
	return true
}

// Music.Import commits its own revision. Stage in an isolated cache instead,
// so equal filenames cannot overwrite one another and the batch has one undo.
func (e *Engine) stageAutoSound(ctx context.Context, p *Project, id, name, kind string) (*Media, error) {
	if strings.HasPrefix(id, "local_") || strings.HasPrefix(id, "lx_") {
		resolve := e.Music.localPath
		if strings.HasPrefix(id, "lx_") {
			resolve = e.Music.lxPath
		}
		path, err := resolve(id, name, kind)
		if err != nil {
			return nil, err
		}
		for _, m := range p.Media {
			if m.Path == path && m.Kind == "audio" {
				return m, nil
			}
		}
		m, err := e.probe(ctx, path)
		if err != nil {
			return nil, err
		}
		if m.Kind != "audio" {
			return nil, errors.New("本机素材不是音频")
		}
		p.Media = append(p.Media, m)
		return m, nil
	}
	e.Music.init()
	if e.Music.lib == nil {
		return nil, errors.New("音效库不可用")
	}
	// Index IDs are ordinal and may have been reassigned by a library rescan.
	page := e.Music.lib.QueryAudioLibraryPaged(creation.AudioQueryOptions{Kind: kind, PageSize: 1, Match: func(it *creation.AudioLibraryItem, _ string) bool { return it.ID == id }})
	if len(page.Items) != 1 || name != "" && name != page.Items[0].Name {
		return nil, errors.New("音效索引已变化，请重新规划")
	}
	root := filepath.Join(e.DataDir, "music-cache")
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(root, "auto-sound-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	result, err := e.Music.lib.CopyAudioToDir(id, dir)
	if err != nil {
		return nil, err
	}
	path, _ := result["destPath"].(string)
	m, err := e.probe(ctx, path)
	if err != nil {
		return nil, err
	}
	if m.Kind != "audio" {
		return nil, errors.New("需要音频素材")
	}
	m.Source = "library"
	if err = e.persistMusicCache(p.ID, m); err != nil {
		return nil, err
	}
	for _, old := range p.Media {
		if old.Path == m.Path {
			return old, nil
		}
	}
	p.Media = append(p.Media, m)
	return m, nil
}

// p is an unpublished GetProject snapshot. Only publish it after every
// placement succeeds and the revision is checked again under the engine lock.
func (e *Engine) applyAutoSound(ctx context.Context, p *Project, events []autoSoundEvent) (*Project, []*OpResult, error) {
	ops, results, err := e.stageAutoSounds(ctx, p, events)
	if err != nil {
		return nil, nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	current := e.projects[p.ID]
	if current == nil {
		return nil, nil, errors.New("工程已删除")
	}
	if current.Rev != p.Rev {
		return nil, nil, &RevisionConflict{Rev: current.Rev}
	}
	if e.planBusy[p.ID] != "" {
		return nil, nil, errors.New("请等待当前剪辑计划结束")
	}
	p.Rev++
	p.UpdatedAt = time.Now()
	if err := e.saveLocked(p); err != nil {
		return nil, nil, err
	}
	e.histFor(p.ID).pushUndo(snapshot(current), autoSoundLabel, "")
	e.projects[p.ID] = p
	e.Hub.Publish(Event{Type: "project.changed", ProjectID: p.ID, Rev: p.Rev, Actor: &Actor{Kind: "ui"}, Label: autoSoundLabel, Ops: ops, Results: results})
	return cloneProject(p), results, nil
}

const autoSoundLabel = "自动声音设计"

// stageAutoSounds 把每一段声音放到副本 p 上，不写入草稿。
func (e *Engine) stageAutoSounds(ctx context.Context, p *Project, events []autoSoundEvent) ([]Op, []*OpResult, error) {
	if len(events) == 0 || len(events) > autoSoundLimit {
		return nil, nil, errors.New("请选择 1 到 128 个音效事件")
	}
	end := p.DurationUs()
	ids := map[string]bool{}
	targets := map[int64]bool{}
	var spans [][2]int64
	for i, v := range events {
		if strings.TrimSpace(v.EventID) == "" || ids[v.EventID] || (!v.Music && targets[v.TargetUs]) || v.TargetUs < 0 || v.TargetUs >= end || v.DurationUs <= 0 || v.SyncUs < 0 || v.Volume < 0 || v.Volume > 1 || v.Score == nil && v.LibraryID == "" && v.MediaID == "" || v.Score != nil && (!v.Music || v.LibraryID != "" || !v.Score.valid(v.DurationUs)) {
			return nil, nil, fmt.Errorf("第 %d 个音效参数无效、重复或未选音", i+1)
		}
		if v.Music {
			if v.Score == nil && v.LibraryID == "" || v.MediaID != "" || v.Volume > .25 || v.DurationUs > end-v.TargetUs || existingMusic(p, v.TargetUs, v.TargetUs+v.DurationUs) {
				return nil, nil, errors.New("配乐参数无效或已有配乐")
			}
			for _, s := range spans {
				if s[0] < v.TargetUs+v.DurationUs && v.TargetUs < s[1] {
					return nil, nil, errors.New("配乐区间重叠")
				}
			}
			spans = append(spans, [2]int64{v.TargetUs, v.TargetUs + v.DurationUs})
			ids[v.EventID] = true
			continue
		}
		if autoSoundProtected(p, v.EventID, v.TargetUs) {
			return nil, nil, fmt.Errorf("第 %d 个事件与已有音效冲突", i+1)
		}
		ids[v.EventID] = true
		targets[v.TargetUs] = true
	}
	// Avoid sounding over manual effects, including when only the tail would overlap.
	var protected []*Clip
	for _, t := range p.Tracks {
		for _, c := range t.Clips {
			if t.AudioRole == "sfx" || c.SFXMeta != nil {
				protected = append(protected, c)
			}
		}
	}
	imported := map[string]*Media{}
	var ops []Op
	var results []*OpResult
	var scoreTrack *Track
	for i, v := range events {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		m := p.FindMedia(v.MediaID)
		if v.Score != nil {
			var err error
			m, err = e.stageScore(ctx, p, *v.Score, v.DurationUs)
			if err != nil {
				return nil, nil, err
			}
		} else if v.MediaID == "" {
			kind := "音效"
			if v.Music {
				kind = "音乐"
			}
			m = imported[kind+v.LibraryID]
			if m == nil {
				var err error
				m, err = e.stageAutoSound(ctx, p, v.LibraryID, v.Name, kind)
				if err != nil {
					return nil, nil, fmt.Errorf("第 %d 个音效导入失败: %w", i+1, err)
				}
				imported[kind+v.LibraryID] = m
			}
		}
		if m == nil || m.Kind != "audio" || v.SyncUs >= m.DurationUs {
			return nil, nil, fmt.Errorf("第 %d 个音效素材或同步点无效", i+1)
		}
		if v.Music {
			if scoreTrack == nil {
				scoreTrack = addTrack(p, TrackAudio, "配乐 · 自动设计")
				scoreTrack.AudioRole = "music"
			}
			d := min(m.DurationUs, v.DurationUs)
			op := mustOp("add_clip", map[string]any{"mediaId": m.ID, "trackId": scoreTrack.ID, "startUs": v.TargetUs, "durationUs": d})
			result, err := Apply(p, op)
			if err != nil {
				return nil, nil, err
			}
			_, _, clip := p.FindClip(result.ClipIDs[0])
			clip.Volume = v.Volume
			clip.FadeInUs = min(d/4, 700000)
			clip.FadeOutUs = min(d/4, 1000000)
			ops = append(ops, op)
			results = append(results, result)
			continue
		}
		// Reserve part of the window for the attack; never crop out the sync point.
		lead := min(v.SyncUs, v.TargetUs, v.DurationUs/3)
		stop := end
		for _, c := range protected {
			if c.EndUs() <= v.TargetUs {
				lead = min(lead, v.TargetUs-c.EndUs())
			}
			if c.StartUs > v.TargetUs {
				stop = min(stop, c.StartUs)
			}
		}
		in := v.SyncUs - lead
		d := min(v.DurationUs, m.DurationUs-in, stop-(v.TargetUs-lead))
		a := placeSFXArgs{
			MediaID: m.ID, TargetUs: &v.TargetUs, InUs: in, DurationUs: d, Volume: &v.Volume,
			FadeInUs: min(lead/2, 10000), FadeOutUs: min((d-lead)/3, 80000),
			SFXMeta: SFXMeta{EventID: v.EventID, LibraryID: v.LibraryID, SyncUs: v.SyncUs, Source: m.Source},
		}
		op := mustOp("place_sfx", a)
		result, err := Apply(p, op)
		if err != nil {
			return nil, nil, err
		}
		ops = append(ops, op)
		results = append(results, result)
	}
	return ops, results, nil
}
