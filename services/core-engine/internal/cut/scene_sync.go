package cut

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"time"
)

func editableVideos(p *Project, ids []string) []*Clip {
	seen := map[string]bool{}
	var videos []*Clip
	for _, c := range targetClips(p, ids) {
		tr, _, _ := p.FindClip(c.ID)
		m := p.FindMedia(c.MediaID)
		if tr != nil && !tr.Locked && tr.Kind == TrackVideo && c.Kind == "video" && m != nil && m.Kind == "video" && !seen[c.ID] {
			videos = append(videos, c)
			seen[c.ID] = true
		}
	}
	return videos
}

// Invert the same source mapping used by trim, preview and export.
func scenePosition(c *Clip, offset int64) int64 {
	if c.Reversed {
		offset = sourceSpan(c) - offset
	}
	local := sort.Search(int(c.DurationUs), func(i int) bool { return srcOffset(c, float64(i)) >= float64(offset) })
	return c.StartUs + int64(local)
}

var voiceName = regexp.MustCompile(`(?i)原声|对白|配音|旁白|人声|解说|dialog(ue)?|voice|speech|narration`)
var musicName = regexp.MustCompile(`(?i)音乐|配乐|音效|环境音|背景音|伴奏|拟音|bgm|music|sfx|ambience|ambient|foley|soundtrack`)

func dialogueClip(p *Project, tr *Track, c *Clip) bool {
	if c.SFXMeta != nil {
		return false
	}
	if tr.AudioRole != "" {
		return tr.AudioRole == "dialogue"
	}
	name := tr.Name + " " + c.Name
	if m := p.FindMedia(c.MediaID); m != nil {
		name += " " + m.Name
	}
	return voiceName.MatchString(name) && !musicName.MatchString(name)
}

// Existing cuts also matter when narration was imported after the picture edit.
func dialogueSteps(p *Project, clips []*Clip, steps []*PlanStep) []*PlanStep {
	main := p.MainTrack()
	if main == nil {
		return steps
	}
	ids := map[string]bool{}
	times := map[int64]bool{}
	for _, c := range clips {
		if tr, _, _ := p.FindClip(c.ID); tr == main {
			ids[c.ID] = true
			if c.StartUs > 0 {
				times[c.StartUs] = true
			}
			if c.EndUs() < main.Clips[len(main.Clips)-1].EndUs() {
				times[c.EndUs()] = true
			}
		}
	}
	for _, step := range steps {
		var arg struct {
			ClipID string
			AtUs   int64
		}
		if json.Unmarshal(step.Op.Args, &arg) == nil && ids[arg.ClipID] {
			times[arg.AtUs] = true
		}
	}
	var sorted []int64
	for t := range times {
		sorted = append(sorted, t)
	}
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] > sorted[j] })
	for _, track := range p.Tracks {
		if track.Kind != TrackAudio || track.Locked {
			continue
		}
		for _, c := range track.Clips {
			if !dialogueClip(p, track, c) {
				continue
			}
			prev := -1
			for _, at := range sorted {
				if at <= c.StartUs || at >= c.EndUs() {
					continue
				}
				step := &PlanStep{Label: "同步原声 " + fmtTC(at), Group: "原声", Op: mustOp("split_clip", map[string]any{"clipId": c.ID, "atUs": at})}
				if prev >= 0 {
					step.DependsOn = []int{prev}
				}
				steps = append(steps, step)
				prev = len(steps) - 1
			}
		}
	}
	return steps
}

func submitSceneCuts(e *Engine, p *Project, clips []*Clip, steps []*PlanStep, source string) (json.RawMessage, error) {
	return finishSceneCuts(e, p, clips, steps, source, false)
}

func finishSceneCuts(e *Engine, p *Project, clips []*Clip, steps []*PlanStep, source string, manual bool) (json.RawMessage, error) {
	n := len(steps)
	steps = dialogueSteps(p, clips, steps)
	if len(steps) == 0 {
		return json.Marshal(map[string]any{"message": "未发现新镜头切点或需要同步的原声"})
	}
	latest, err := e.GetProject(p.ID)
	if err != nil {
		return nil, err
	}
	if latest.Rev != p.Rev {
		return nil, &RevisionConflict{Rev: latest.Rev}
	}
	title := fmt.Sprintf("画面切点 %d 处 · 同步原声 %d 处", n, len(steps)-n)
	var expected *int64
	if manual {
		expected = &p.Rev
	}
	plan, err := e.submitPlanAt(p.ID, source, title, "仅切开片段，保留原声、气口与总时长。", steps, manual, expected)
	if err != nil {
		return nil, err
	}
	if manual {
		title += "，请预览后应用"
	} else if plan.Status == "pending" {
		title += "，请在右侧计划点执行"
	}
	return json.Marshal(map[string]any{"planId": plan.ID, "cuts": n, "audioCuts": len(steps) - n, "message": title})
}

// 原声按画面只做无损拆分，不移动任何原声或字幕。已有项目通过独立按钮补齐切点。
func splitVoice(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		ClipIDs []string `json:"clipIds"`
	}](raw)
	if err != nil {
		return nil, err
	}
	ids := map[string]bool{}
	for _, id := range a.ClipIDs {
		ids[id] = true
	}
	r := cutVoice(p, nil, ids)
	if len(r.ClipIDs) == 0 {
		return nil, fmt.Errorf("%s", r.Info)
	}
	return r, nil
}

func voiceTarget(p *Project, t *Track, c *Clip, selected map[string]bool) bool {
	name := t.Name + " " + c.Name
	if m := p.FindMedia(c.MediaID); m != nil {
		name += " " + m.Name
	}
	if c.SFXMeta != nil || musicName.MatchString(name) || (t.AudioRole != "" && t.AudioRole != "dialogue") {
		return false
	}
	if len(selected) > 0 {
		return selected[c.ID]
	}
	return englishName.MatchString(name)
}

var englishName = regexp.MustCompile("(?i)英文|英语|english|原声|(^|[^a-z])en([^a-z]|$)")

func cutVoice(p, before *Project, ids map[string]bool) *OpResult {
	res := &OpResult{Info: "没有需要切开的原声，请检查音轨锁定状态，或选中配音片段再试"}
	main := p.MainTrack()
	if main == nil || len(main.Clips) == 0 {
		return res
	}
	old := map[string]bool{}
	if before != nil {
		for _, t := range before.Tracks {
			for _, c := range t.Clips {
				old[c.ID] = true
			}
		}
	}
	boundaries := map[int64]bool{}
	for _, c := range main.Clips {
		for _, at := range []int64{c.StartUs, c.EndUs()} {
			boundaries[at] = boundaries[at] || !old[c.ID]
		}
	}
	times := make([]int64, 0, len(boundaries))
	for at := range boundaries {
		times = append(times, at)
	}
	sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
	for _, t := range p.Tracks {
		if t.Kind != TrackAudio || t.Locked {
			continue
		}
		for i := len(t.Clips) - 1; i >= 0; i-- {
			c := t.Clips[i]
			if !voiceTarget(p, t, c, ids) {
				continue
			}
			j := sort.Search(len(times), func(j int) bool { return times[j] >= c.EndUs() })
			for j--; j >= 0 && times[j] > c.StartUs; j-- {
				if old[c.ID] && !boundaries[times[j]] {
					continue
				}
				right := splitAt(t, i, c, times[j])
				res.ClipIDs = append(res.ClipIDs, right.ID)
			}
		}
	}
	if len(res.ClipIDs) > 0 {
		res.Info = fmt.Sprintf("原声已按主轨切开 %d 处，保留原时长", len(res.ClipIDs))
	}
	return res
}

func voiceEdit(op Op) bool {
	switch op.Type {
	case "add_clip", "split_clip", "detach_audio":
		return true
	}
	return false
}

// 等计划内引用和显式音频编辑完成，再补齐切点，与整轮剪辑共用一次撤销。
func (e *Engine) syncPlanVoiceLocked(projectID string, before []byte, steps []*PlanStep, done []bool) {
	for i, step := range steps {
		if done[i] && voiceEdit(step.Op) {
			current := e.projects[projectID]
			if current == nil {
				return
			}
			work := cloneProject(current)
			r := cutVoice(work, restore(before), nil)
			if len(r.ClipIDs) == 0 {
				return
			}
			work.Rev++
			work.UpdatedAt = time.Now()
			if err := e.saveLocked(work); err != nil {
				return
			}
			e.projects[projectID] = work
			actor := Actor{Kind: "agent", Name: "同步原声"}
			e.Hub.Publish(Event{Type: "project.changed", ProjectID: projectID, Rev: work.Rev, Actor: &actor, Label: r.Info, Results: []*OpResult{r}})
			if e.Hub.Count() > 0 {
				if patch := trackPatch(current, work); patch != nil {
					e.Hub.Publish(Event{Type: "plan.patch", ProjectID: projectID, Rev: work.Rev, Data: patch, Results: []*OpResult{r}})
				}
			}
			return
		}
	}
}
