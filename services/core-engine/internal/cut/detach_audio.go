package cut

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
)

// opDetachAudio 把视频的原声分离到「视频原声」轨。clipId 一段；clipIds 选中的几段；trackId 整条轨道。
// 批量时没有声音、已经静音或分离过的跳过并说明，一段都分离不了才报错。
func opDetachAudio(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		ClipID  string   `json:"clipId"`
		ClipIDs []string `json:"clipIds"`
		TrackID string   `json:"trackId"`
	}](raw)
	if err != nil {
		return nil, err
	}
	if a.TrackID != "" {
		t := p.FindTrack(a.TrackID)
		if t == nil || t.Kind != TrackVideo {
			return nil, errors.New("请选择视频轨道")
		}
		for _, c := range t.Clips {
			a.ClipIDs = append(a.ClipIDs, c.ID)
		}
	}
	batch := len(a.ClipIDs) > 0
	if a.ClipID != "" {
		a.ClipIDs = append(a.ClipIDs, a.ClipID)
	}
	want := map[string]bool{}
	for _, id := range a.ClipIDs {
		want[id] = true
	}
	const (
		noSound = "没有声音"
		silent  = "已静音或已分离"
		closed  = "所在轨道已锁定、静音或隐藏"
	)
	skipped := map[string]int{}
	res := &OpResult{}
	for _, src := range slices.Clone(p.Tracks) {
		var take []*Clip
		for _, c := range src.Clips {
			if !want[c.ID] || src.Kind == TrackAudio || textLike(src.Kind) || src.Kind == TrackEffect {
				continue
			}
			m := p.FindMedia(c.MediaID)
			switch {
			case src.Kind != TrackVideo || src.Locked || src.Muted || src.Hidden:
				skipped[closed]++
			case c.Kind != "video" || m == nil || !m.HasAudio:
				skipped[noSound]++
			case !audible(c):
				skipped[silent]++
			default:
				take = append(take, c)
			}
		}
		if len(take) == 0 {
			continue
		}
		sort.SliceStable(take, func(i, j int) bool { return take[i].StartUs < take[j].StartUs })
		dst := voiceTrackFor(p, src, take)
		for _, c := range take {
			n := detachClip(c)
			dst.Clips = append(dst.Clips, n)
			res.ClipIDs = append(res.ClipIDs, n.ID)
			if res.TrackID == "" {
				res.TrackID, res.AtUs = dst.ID, n.StartUs
			}
		}
		sortClips(dst)
	}
	if len(res.ClipIDs) == 0 {
		switch {
		case !batch && skipped[noSound] > 0:
			return nil, errors.New("此视频没有原声")
		case !batch && skipped[silent] > 0:
			return nil, errors.New("原声已静音或已分离")
		case len(skipped) == 0 || !batch:
			return nil, errors.New("请选择未锁定、未静音的视频轨片段")
		}
		return nil, errors.New("没有可以分离的原声：" + skipText(skipped, noSound, silent, closed))
	}
	if batch {
		res.Info = fmt.Sprintf("已分离 %d 段原声", len(res.ClipIDs))
		if len(skipped) > 0 {
			res.Info += "，跳过：" + skipText(skipped, noSound, silent, closed)
		}
	}
	return res, nil
}

func skipText(n map[string]int, order ...string) string {
	var out []string
	for _, k := range order {
		if n[k] > 0 {
			out = append(out, fmt.Sprintf("%s %d 段", k, n[k]))
		}
	}
	return strings.Join(out, "、")
}

func audible(c *Clip) bool {
	keys := propKeys(c, "volume")
	return len(keys) == 0 && c.Volume > 0 || slices.ContainsFunc(keys, func(k Keyframe) bool { return k.Value > 0 })
}

// voiceTrackFor 找一条能放下全部片段的「视频原声」轨，没有就新建。整轨音量、独奏要和原来的视频轨一样，分离前后才听起来一致。
func voiceTrackFor(p *Project, src *Track, clips []*Clip) *Track {
	i := slices.IndexFunc(p.Tracks, func(t *Track) bool {
		return t.Kind == TrackAudio && t.AudioRole == "dialogue" && t.Name == "视频原声" && !t.Locked && !t.Muted && t.VolumeDB == src.VolumeDB && t.Solo == src.Solo &&
			!slices.ContainsFunc(clips, func(c *Clip) bool { return overlaps(t, c.StartUs, c.DurationUs, "") })
	})
	var dst *Track
	if i >= 0 {
		dst = p.Tracks[i]
	} else {
		dst = addTrack(p, TrackAudio, "视频原声")
		dst.AudioRole, dst.VolumeDB, dst.Solo = "dialogue", src.VolumeDB, src.Solo
	}
	for _, t := range p.Tracks { // 指定在原视频轨有声时压低的音乐，改成也听新轨道
		for _, c := range t.Clips {
			if slices.Contains(c.DuckUnder, src.ID) && !slices.Contains(c.DuckUnder, dst.ID) {
				c.DuckUnder = append(c.DuckUnder, dst.ID)
			}
		}
	}
	return dst
}

// detachClip 复制出声音片段（保留时间、变速、淡入淡出、音量关键帧），原视频静音。
func detachClip(video *Clip) *Clip {
	audio := cloneClip(video)
	audio.Kind = "audio"
	audio.Name = "原声 · " + video.Name
	audio.Grade, audio.Effects, audio.Transition, audio.Anim = nil, nil, nil, nil
	audio.Crop, audio.Background, audio.Blend, audio.Mask, audio.FX = nil, nil, "", nil, nil
	audio.Transform = defaultTransform()
	var visual, volume []Keyframe
	for _, k := range video.Keyframes {
		if k.Property == "volume" {
			volume = append(volume, k)
		} else {
			visual = append(visual, k)
		}
	}
	audio.Keyframes, video.Keyframes = volume, visual
	video.Volume = 0
	return audio
}
