package cut

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"

	"huahua-toolbox/core-engine/internal/speech"
)

// 一键成片写入时间线的三个动作，只由引擎自己生成，外接工具不能提交：
// build 排主轨并清掉上次一键成片放的内容；grade 写入调色；mark 给这次新放的内容做标记。
const opFilm = "film"

// Clip.Film 非空就是一键成片放的。用户手动加的没有这个标记，再做一次时不动。

type filmClipArg struct {
	ClipID     string `json:"clipId,omitempty"` // 保留用户自己加在主轨上的片段
	MediaID    string `json:"mediaId,omitempty"`
	InUs       int64  `json:"inUs,omitempty"`
	DurationUs int64  `json:"durationUs,omitempty"`
	Mark       string `json:"mark,omitempty"`
}

type filmOpArg struct {
	Action   string        `json:"action"`
	KeepMain bool          `json:"keepMain,omitempty"`
	Clips    []filmClipArg `json:"clips,omitempty"`
	ClipIDs  []string      `json:"clipIds,omitempty"`
	Grades   []*Grade      `json:"grades,omitempty"`
}

func hasFilm(t *Track) bool {
	return t != nil && slices.ContainsFunc(t.Clips, func(c *Clip) bool { return c.Film != "" })
}

func applyFilm(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[filmOpArg](raw)
	if err != nil {
		return nil, err
	}
	switch a.Action {
	case "build":
		return filmBuild(p, a)
	case "grade":
		if len(a.ClipIDs) == 0 || len(a.ClipIDs) != len(a.Grades) {
			return nil, errors.New("调色参数不完整")
		}
		res := &OpResult{}
		for i, id := range a.ClipIDs {
			t, _, c := p.FindClip(id)
			if c == nil || t.Locked || a.Grades[i] == nil {
				return nil, errors.New("要调色的片段已变化")
			}
			g := *a.Grades[i]
			c.Grade = &g
			if res.TrackID == "" {
				res.TrackID, res.AtUs = t.ID, c.StartUs
			}
			res.ClipIDs = append(res.ClipIDs, id)
		}
		return res, nil
	case "mark":
		old := make(map[string]bool, len(a.ClipIDs))
		for _, id := range a.ClipIDs {
			old[id] = true
		}
		for _, t := range p.Tracks {
			for _, c := range t.Clips {
				if c.Film == "" && !old[c.ID] {
					c.Film = "auto"
				}
			}
		}
		return &OpResult{}, nil
	}
	return nil, fmt.Errorf("%w: film %s", ErrUnknownOp, a.Action)
}

// filmStale 这条轨上的哪些片段要清掉。keepMain 时主轨和原声留着，只换字幕和配乐音效。
func filmStale(p *Project, keepMain bool) map[string]bool {
	out := map[string]bool{}
	main := p.MainTrack()
	first := !hasFilm(main)
	var old []*Clip // 第一次做时主轨上的是原始素材，由剪好的片子替换
	if !keepMain && first && main != nil {
		old = main.Clips
	}
	gone := map[string]bool{}
	for _, c := range old {
		gone[c.ID] = true
		out[c.ID] = true
	}
	for _, t := range p.Tracks {
		if t.Locked {
			continue
		}
		for _, c := range t.Clips {
			switch {
			case c.Film != "":
				if !keepMain || t.Kind == TrackText || t.Kind == TrackAudio && (t.AudioRole == "music" || t.AudioRole == "sfx" || c.SFXMeta != nil) {
					out[c.ID] = true
				}
			case t == main:
			case t.Kind == TrackAudio && slices.ContainsFunc(old, func(v *Clip) bool { return matchDetached(c, v) }),
				timedLabel(t, c) && (gone[c.LinkedTo] || len(old) > 0 && (c.Kind == "caption" || t.Name == trackChinese || t.Name == trackEnglish)):
				out[c.ID] = true // 跟着原来画面走的原声和逐句字幕，画面换了就对不上了
			}
		}
	}
	return out
}

func filmBuild(p *Project, a filmOpArg) (*OpResult, error) {
	main := p.MainTrack()
	if main == nil || main.Locked {
		return nil, errors.New("请先解锁视频主轨")
	}
	stale := filmStale(p, a.KeepMain)
	keep := map[string]*Clip{}
	for _, c := range main.Clips {
		if !stale[c.ID] {
			keep[c.ID] = c
		}
	}
	res := &OpResult{TrackID: main.ID}
	var list []*Clip
	shift := map[*Clip]int64{}
	if !a.KeepMain {
		if len(a.Clips) == 0 {
			return nil, errors.New("没有可用的画面")
		}
		fps := int64(max(1, p.FPS))
		at := func(frame int64) int64 { return int64(math.Round(float64(frame) * float64(Second) / float64(fps))) }
		var frame int64
		for _, v := range a.Clips {
			var c *Clip
			var n int64
			if v.ClipID != "" {
				if c = keep[v.ClipID]; c == nil {
					return nil, errors.New("主轨片段已变化，请重新生成")
				}
				delete(keep, v.ClipID)
				n = max(1, int64(math.Ceil(float64(c.DurationUs*fps)/float64(Second)-1e-6)))
				shift[c] = at(frame) - c.StartUs
			} else {
				m := p.FindMedia(v.MediaID)
				if m == nil || m.Kind != "video" || v.InUs < 0 || v.DurationUs <= 0 || v.InUs+v.DurationUs > m.DurationUs+1000 {
					return nil, errors.New("素材已变化，请重新生成")
				}
				n = max(1, v.DurationUs*fps/Second)
				c = &Clip{ID: newID("c"), MediaID: m.ID, Kind: "video", Name: m.Name, InUs: v.InUs, Speed: 1, Volume: 1, Transform: defaultTransform(), Film: firstNonEmpty(v.Mark, "auto")}
				c.DurationUs = min(at(frame+n)-at(frame), m.DurationUs-v.InUs)
				res.ClipIDs = append(res.ClipIDs, c.ID)
			}
			c.StartUs = at(frame)
			frame += n
			list = append(list, c)
		}
		if len(keep) > 0 {
			return nil, errors.New("主轨片段已变化，请重新生成")
		}
	}
	// 用户自己加的画面挪了位置，已经分离出来的原声跟着走
	for c, d := range shift {
		if d == 0 {
			continue
		}
		before := *c
		before.StartUs -= d
		for _, t := range p.Tracks {
			if t == main || t.Locked || t.Kind != TrackAudio {
				continue
			}
			for _, v := range t.Clips {
				if v.Film == "" && matchDetached(v, &before) {
					v.StartUs += d
				}
			}
		}
	}
	tracks := p.Tracks[:0:0]
	for _, t := range p.Tracks {
		if t == main {
			if !a.KeepMain {
				t.Clips = list
			}
			tracks = append(tracks, t)
			continue
		}
		had := hasFilm(t)
		t.Clips = slices.DeleteFunc(t.Clips, func(c *Clip) bool { return stale[c.ID] })
		if had && len(t.Clips) == 0 && !t.Locked {
			continue // 上次自己建的轨，空了就收掉
		}
		sortClips(t)
		tracks = append(tracks, t)
	}
	p.Tracks = tracks
	return res, nil
}

// ---------- 剪点 ----------

const (
	filmJoinGap = 600_000   // 两句之间停得比这短就连着用，不剪
	filmLongGap = 1_500_000 // 一句话中间停得比这长，剪掉多余的
)

// filmShot 是成片里的一个镜头。Keep 是用户自己放在主轨上的片段。
type filmShot struct {
	Media      *Media
	InUs       int64
	OutUs      int64
	Units      []int
	Scene      int
	Mark       string
	Keep       *Clip
	wordS      int64
	wordE      int64
	prev, next int64
	scan       *filmScan
	spoken     bool
}

// speechShots 把选好的几遍换成镜头：去掉头尾和过长的停顿，不切断词；连着说的几句不剪开。
func speechShots(units []filmUnit, chosen []*filmTake, scan func(*Media) *filmScan) []*filmShot {
	var out []*filmShot
	for i, t := range chosen {
		if t == nil {
			continue
		}
		add := func(words []speech.Word, prev, next int64) {
			a, b := words[0].S, words[len(words)-1].E
			if n := len(out); n > 0 {
				s := out[n-1]
				if s.spoken && s.Media == t.Media && s.Scene == units[i].Scene && a >= s.wordE && a-s.wordE <= filmJoinGap && s.next == a {
					s.wordE, s.next = b, next
					if s.Units[len(s.Units)-1] != i {
						s.Units = append(s.Units, i)
					}
					return
				}
			}
			out = append(out, &filmShot{Media: t.Media, Units: []int{i}, Scene: units[i].Scene, wordS: a, wordE: b, prev: prev, next: next, scan: scan(t.Media), spoken: true})
		}
		from, prev := 0, t.PrevUs
		if !longBeat.MatchString(units[i].Text) {
			for k := 1; k < len(t.Words); k++ {
				if t.Words[k].S-t.Words[k-1].E > filmLongGap {
					add(t.Words[from:k], prev, t.Words[k].S)
					from, prev = k, t.Words[k-1].E
				}
			}
		}
		add(t.Words[from:], prev, t.NextUs)
	}
	for _, s := range out {
		// 最多剪到和旁边那个字的正中间，绝不带上别的字
		lo, hi := max(0, s.wordS-600_000), min(s.Media.DurationUs, s.wordE+700_000)
		if s.prev > 0 {
			lo = max(lo, min(s.wordS, (s.prev+s.wordS)/2))
		}
		if s.next < s.Media.DurationUs {
			hi = min(hi, max(s.wordE, (s.next+s.wordE)/2))
		}
		s.InUs, s.OutUs = s.scan.headCut(s.wordS, lo), s.scan.tailCut(s.wordE, hi)
		if s.OutUs-s.InUs < 200_000 {
			s.OutUs = min(s.Media.DurationUs, s.InUs+200_000)
		}
	}
	return out
}

// brollShot 取空镜里最能用的一段，最长 4 秒。
func brollShot(src *filmSource, scene int) *filmShot {
	m := src.Media
	a, b := int64(0), m.DurationUs
	if src.Scan != nil { // 避开黑场
		for _, r := range src.Scan.black {
			if r.In <= a+50_000 {
				a = max(a, r.Out)
			}
		}
		for _, r := range src.Scan.black {
			if r.In > a {
				b = min(b, r.In)
			}
		}
	}
	if b-a < Second {
		a, b = 0, m.DurationUs
	}
	const length = 4 * Second
	if b-a > length+Second {
		a += 300_000 // 开机时常有晃动
	}
	return &filmShot{Media: m, InUs: a, OutUs: min(b, a+length), Scene: scene, scan: src.Scan}
}

// keepUserClips 把用户自己加在主轨上的片段放回原来的位置：跟在它原来前面那句台词后面。
func keepUserClips(p *Project, shots []*filmShot, marks []string) []*filmShot {
	main := p.MainTrack()
	if !hasFilm(main) {
		return shots
	}
	where := map[string]int{}
	for i, s := range shots {
		where[s.Mark] = i
		for _, u := range s.Units {
			where[marks[u]] = i
		}
	}
	after := map[int][]*filmShot{}
	at := -1
	for _, c := range main.Clips {
		if c.Film != "" {
			if i, ok := where[c.Film]; ok {
				at = i
			}
			continue
		}
		after[at] = append(after[at], &filmShot{Keep: c, Scene: -1})
	}
	if len(after) == 0 {
		return shots
	}
	out := slices.Clone(after[-1])
	for i, s := range shots {
		out = append(append(out, s), after[i]...)
	}
	return out
}
