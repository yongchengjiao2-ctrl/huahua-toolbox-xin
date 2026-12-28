package cut

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
)

const autoSoundLimit = 128

type autoSoundEvent struct {
	Score *scoreCue `json:"score,omitempty"`
	Music bool      `json:"music,omitempty"`
	soundEvent
	Confidence float64 `json:"confidence"`
	Volume     float64 `json:"volume"`
	DurationUs int64   `json:"durationUs"`
	LibraryID  string  `json:"libraryId,omitempty"`
	Name       string  `json:"name,omitempty"`
	SyncUs     int64   `json:"syncUs,omitempty"`
	MediaID    string  `json:"mediaId,omitempty"`
}

type autoSoundRequest struct {
	IncludeMusic   bool
	ProjectID      string
	Rev            *int64
	Mode, QuoteID  string
	StartUs, EndUs int64
	Events         []autoSoundEvent
}

func (s *Server) registerAutoSound(api func(string, http.HandlerFunc)) {
	api("GET /api/cut/sfx/score-preview", previewScore)
	for _, action := range []string{"auto-plan", "auto-apply"} {
		api("POST /api/cut/sfx/"+action, func(w http.ResponseWriter, r *http.Request) {
			var a autoSoundRequest
			if !readJSON(w, r, &a) {
				return
			}
			if a.ProjectID == "" || a.Rev == nil {
				fail(w, 400, errors.New("需要工程 ID 和版本号"))
				return
			}
			p, err := s.E.GetProject(a.ProjectID)
			if err != nil {
				fail(w, 404, err)
				return
			}
			var response any
			if *a.Rev != p.Rev {
				err = &RevisionConflict{Rev: p.Rev}
			} else if action == "auto-plan" {
				response, err = s.E.planAutoSound(r.Context(), p, a)
			} else {
				var results []*OpResult
				p, results, err = s.E.applyAutoSound(r.Context(), p, a.Events)
				if err == nil {
					response = map[string]any{"project": p, "history": s.E.HistoryInfo(p.ID), "results": results}
				}
			}
			var conflict *RevisionConflict
			if errors.As(err, &conflict) {
				writeJSON(w, 409, map[string]any{"error": err.Error(), "rev": conflict.Rev, "currentRev": conflict.Rev})
				return
			}
			reply(w, response, err)
		})
	}
}

func (e *Engine) planAutoSound(ctx context.Context, p *Project, a autoSoundRequest) (map[string]any, error) {
	start, end := a.StartUs, a.EndUs
	if end == 0 {
		end = p.DurationUs()
	}
	if start < 0 || end <= start || end > p.DurationUs() {
		return nil, errors.New("请选择有效的时间线范围")
	}
	var vision []soundEvent
	switch a.Mode {
	case "local":
	case "vision":
		if e.cloudLocked() {
			return nil, errMCPOnly
		}
		if strings.TrimSpace(a.QuoteID) == "" {
			return nil, errors.New("请先确认视觉分析报价")
		}
		paid, err := e.consumeSoundQuote(ctx, p, start, end, a.QuoteID)
		if err != nil {
			return nil, err
		}
		vision, err = e.sfxVisionEvents(paid, p, start, end)
		if err != nil {
			return nil, err
		}
	default:
		return nil, errors.New("声音设计模式必须为 local 或 vision")
	}
	warnings := []string{}
	events := e.autoSoundCues(p, start, end, vision)
	if len(events) > autoSoundLimit {
		events = events[:autoSoundLimit]
		warnings = append(warnings, "仅返回前 128 个事件，请分段继续设计")
	}
	misses := 0
	notes := e.soundAnnotations(p.ID)
	cache := map[string][]MusicItem{}
	used := map[string]int{}
	for i := range events {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		v := &events[i]
		if !e.matchAutoSound(p, v, notes, cache, used) {
			misses++
		}
	}
	if a.IncludeMusic {
		tracks, warning := e.planScore(p, start, end, events, autoSoundLimit-len(events))
		events = append(events, tracks...)
		if warning != "" {
			warnings = append(warnings, warning)
		}
	}
	if len(events) == 0 {
		warnings = append(warnings, "此范围内没有需要补充的音效")
	}
	if misses > 0 {
		warnings = append(warnings, fmt.Sprintf("%d 个事件未匹配到本地音效，请选音后应用", misses))
	}
	return map[string]any{"rev": p.Rev, "events": events, "warnings": warnings}, nil
}

func autoSoundProtected(p *Project, id string, at int64) bool {
	for _, t := range p.Tracks {
		for _, c := range t.Clips {
			if c.SFXMeta != nil && c.SFXMeta.EventID == id {
				return true
			}
			if (c.SFXMeta != nil || t.AudioRole == "sfx") && at >= c.StartUs-100000 && at-100000 < c.EndUs() {
				return true
			}
		}
	}
	return false
}

func (e *Engine) autoSoundCues(p *Project, start, end int64, vision []soundEvent) []autoSoundEvent {
	var cues []autoSoundEvent
	add := func(at int64, q, why string, score float64) {
		q = strings.TrimSpace(q)
		if at < start || at >= end || q == "" {
			return
		}
		id := fmt.Sprintf("snd_%x", sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%s", p.ID, at, q))))[:24]
		v := autoSoundEvent{soundEvent: soundEvent{id, at, q, why}, Confidence: score, Volume: .5, DurationUs: 1200000}
		switch q {
		case "转场":
			v.Volume = .32
			v.DurationUs = 550000
		case "雨声", "风声", "鸟鸣", "水声":
			v.Volume = .23
			v.DurationUs = 4 * Second
		case "脚步", "心跳":
			v.Volume = .38
			v.DurationUs = 1800000
		}
		cues = append(cues, v)
	}
	tags := func(at int64, msg, why string, score float64) {
		for _, q := range autoSFXTags(msg) {
			add(at, q, why, score)
		}
	}
	for _, v := range vision {
		add(v.TargetUs, v.Query, "视觉分析 · "+v.Reason, .95)
	}
	for _, m := range p.Markers {
		for _, prefix := range []string{"音效：", "音效:"} {
			if strings.HasPrefix(m.Label, prefix) {
				add(m.AtUs, strings.TrimPrefix(m.Label, prefix), "手动标记", 1)
			}
		}
	}
	sb, _ := e.GetStoryboard(p.ID)
	rows := map[string][]*SBRow{}
	if sb != nil {
		for _, r := range sb.Rows {
			if r != nil && r.Pick != nil {
				rows[r.Pick.MediaID] = append(rows[r.Pick.MediaID], r)
			}
		}
	}
	cache := map[string]*MediaAnalysis{}
	var speech []*Clip
	for _, t := range p.Tracks {
		if t.Hidden {
			continue
		}
		var prev *Clip
		for _, c := range t.Clips {
			if c.EndUs() <= start {
				prev = c
				continue
			}
			if c.StartUs >= end {
				continue
			}
			if c.Kind == "caption" || c.Kind == "text" {
				tags(c.StartUs, c.Text, "字幕动作", .77)
				speech = append(speech, c)
				continue
			}
			if (t.AudioRole == "dialogue" || (t.Kind == TrackAudio && t.AudioRole == "") || (c.Kind == "video" && c.Volume > 0)) && !t.Muted {
				speech = append(speech, c)
			}
			if c.Kind != "video" && c.Kind != "image" {
				continue
			}
			if c.Transition != nil && c.StartUs > 0 {
				add(c.StartUs, "转场", "画面转场", .84)
			} else if prev != nil && prev.EndUs() == c.StartUs {
				add(c.StartUs, "转场", "镜头切点", .51)
			}
			// Deliberately leave gaps between clips silent.
			prev = c
			tags(c.StartUs, c.Name, "画面素材名称", .62)
			if c.Anim != nil {
				if c.Anim.In != "" || c.Anim.Combo != "" {
					add(c.StartUs, "转场", "画面动画", .57)
				}
				if c.Anim.Out != "" && c.Anim.OutUs > 0 {
					add(c.EndUs()-c.Anim.OutUs, "转场", "画面出场", .58)
				}
			}
			for _, prop := range []string{"scale", "x", "y", "rotation"} {
				keys := propKeys(c, prop)
				threshold := .18
				if prop == "rotation" {
					threshold = 18
				}
				for i := 1; i < len(keys); i++ {
					a, b := keys[i-1], keys[i]
					if b.AtUs < c.DurationUs && b.AtUs > a.AtUs && b.AtUs-a.AtUs <= 700000 && math.Abs(b.Value-a.Value) >= threshold {
						add(c.StartUs+b.AtUs, "转场", "镜头快速运动", .72)
					}
				}
			}
			if c.Reversed || c.Ramp != nil {
				continue
			}
			speed := c.Speed
			if speed <= 0 {
				speed = 1
			}
			projectTime := func(in, out int64) int64 {
				if out <= c.InUs {
					return -1
				}
				off := int64(math.Round(float64(max(in, c.InUs)-c.InUs) / speed))
				if off >= c.DurationUs {
					return -1
				}
				return c.StartUs + off
			}
			for _, r := range rows[c.MediaID] {
				at := projectTime(r.Pick.InUs, r.Pick.OutUs)
				tags(at, r.Visual+" "+r.Text, "分镜动作", .81)
			}
			if _, ok := cache[c.MediaID]; !ok {
				cache[c.MediaID] = e.analysisOf(p.ID, c.MediaID)
			}
			if analysis := cache[c.MediaID]; analysis != nil {
				for _, sh := range analysis.Shots {
					at := projectTime(sh.InUs, sh.OutUs)
					if at < start || at >= end {
						continue
					}
					tags(at, sh.Desc+" "+strings.Join(sh.Tags, " "), "已有镜头分析", .89)
					if at > c.StartUs {
						add(at, "转场", "素材内镜头变化", .56)
					}
				}
			}
		}
	}
	sort.SliceStable(cues, func(i, j int) bool { return cues[i].Confidence > cues[j].Confidence })
	chosen := []autoSoundEvent{}
	for _, v := range cues {
		if autoSoundProtected(p, v.EventID, v.TargetUs) {
			continue
		}
		skip := false
		for _, old := range chosen {
			gap := max(old.TargetUs, v.TargetUs) - min(old.TargetUs, v.TargetUs)
			if gap < 350000 || v.Confidence < 1 && (gap < 950000 || old.Query == v.Query && gap < 2200000) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		for _, c := range speech {
			if c.StartUs <= v.TargetUs && v.TargetUs < c.EndUs() {
				v.Volume *= .65
				break
			}
		}
		chosen = append(chosen, v)
	}
	sort.Slice(chosen, func(i, j int) bool { return chosen[i].TargetUs < chosen[j].TargetUs })
	for i := range chosen {
		stop := end
		if i+1 < len(chosen) {
			stop = chosen[i+1].TargetUs - 100000
		}
		chosen[i].DurationUs = min(chosen[i].DurationUs, stop-chosen[i].TargetUs)
	}
	return chosen
}
