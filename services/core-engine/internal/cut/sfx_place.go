package cut

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
)

// SyncUs 是素材绝对时间。移动或修剪后按片段当前位置重新计算时间线锚点。
type SFXMeta struct {
	Source    string `json:"source,omitempty"`
	LibraryID string `json:"libraryId,omitempty"`
	JobID     string `json:"jobId,omitempty"`
	EventID   string `json:"eventId"`
	SyncUs    int64  `json:"syncUs"`
}

type placeSFXArgs struct {
	MediaID       string   `json:"mediaId"`
	TrackID       string   `json:"trackId"`
	ReplaceClipID string   `json:"replaceClipId"`
	TargetUs      *int64   `json:"targetUs"`
	InUs          int64    `json:"inUs"`
	DurationUs    int64    `json:"durationUs"`
	Volume        *float64 `json:"volume"`
	FadeInUs      int64    `json:"fadeInUs"`
	FadeOutUs     int64    `json:"fadeOutUs"`
	SFXMeta
}

func validAudioRole(kind TrackKind, role string) bool {
	return role == "" || kind == TrackAudio && (role == "sfx" || role == "music" || role == "dialogue" || role == "ambience")
}

func writableSFX(t *Track) bool {
	return t != nil && t.Kind == TrackAudio && t.AudioRole == "sfx" && !t.Locked && !t.Main
}

func opPlaceSFX(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[placeSFXArgs](raw)
	if err != nil {
		return nil, err
	}
	m := p.FindMedia(a.MediaID)
	if m == nil || m.Kind != "audio" {
		return nil, errors.New("音效需要已导入的音频素材")
	}
	if a.InUs < 0 || a.DurationUs <= 0 || a.InUs > m.DurationUs || a.DurationUs > m.DurationUs-a.InUs || a.SyncUs < a.InUs || a.SyncUs-a.InUs >= a.DurationUs {
		return nil, errors.New("音效选区越界或同步点不在选区内")
	}
	a.EventID = strings.TrimSpace(a.EventID)
	if a.Source == "" {
		a.Source = m.Source
	}
	var t *Track
	var target int64
	c := &Clip{ID: newID("c"), Kind: "audio", Speed: 1, Volume: 1, Transform: defaultTransform(), FadeInUs: a.FadeInUs, FadeOutUs: a.FadeOutUs}
	if a.ReplaceClipID != "" {
		var old *Clip
		t, _, old = p.FindClip(a.ReplaceClipID)
		if !writableSFX(t) || old == nil || old.Kind != "audio" || old.SFXMeta == nil || a.TrackID != "" && a.TrackID != t.ID {
			return nil, errors.New("只能在原未锁定音效轨上替换音效")
		}
		offset := old.SFXMeta.SyncUs - old.InUs
		if old.Speed != 1 || old.Reversed || old.Ramp != nil || offset < 0 || offset >= old.DurationUs {
			return nil, errors.New("原音效已变速、倒放或同步点已被裁掉")
		}
		target = old.StartUs + offset
		c = old
		if a.EventID == "" {
			a.EventID = old.SFXMeta.EventID
		}
	} else {
		if a.TargetUs == nil || *a.TargetUs < 0 {
			return nil, errors.New("需要非负的音效目标时间")
		}
		target = *a.TargetUs
		if a.Volume != nil {
			c.Volume = *a.Volume
		}
		if c.Volume < 0 || c.Volume > 1 {
			return nil, errors.New("音效线性音量须在 0 到 1 之间")
		}
		if a.TrackID != "" {
			t = p.FindTrack(a.TrackID)
			if !writableSFX(t) {
				return nil, errors.New("指定轨不是可写的音效轨")
			}
		}
	}
	if a.EventID == "" {
		return nil, errors.New("缺少音效事件 ID")
	}
	start := target - (a.SyncUs - a.InUs)
	if start < 0 {
		a.InUs -= start
		a.DurationUs += start
		start = 0
	}
	if start > math.MaxInt64-a.DurationUs || c.FadeInUs < 0 || c.FadeOutUs < 0 || c.FadeInUs > a.DurationUs || c.FadeOutUs > a.DurationUs-c.FadeInUs {
		return nil, errors.New("音效时间或淡化时长越界")
	}
	if t != nil && overlaps(t, start, a.DurationUs, c.ID) {
		if a.ReplaceClipID != "" {
			return nil, errors.New("替换音效将覆盖同轨其他片段")
		}
		t = nil
	}
	if t == nil {
		for _, candidate := range p.Tracks {
			if writableSFX(candidate) && !candidate.Muted && !candidate.Hidden && !overlaps(candidate, start, a.DurationUs, "") {
				t = candidate
				break
			}
		}
		if t == nil {
			t = addTrack(p, TrackAudio, "音效")
			t.AudioRole = "sfx"
		}
	}
	c.MediaID, c.Name, c.InUs, c.StartUs, c.DurationUs = m.ID, m.Name, a.InUs, start, a.DurationUs
	c.SFXMeta = &a.SFXMeta
	if a.ReplaceClipID == "" {
		t.Clips = append(t.Clips, c)
	}
	sortClips(t)
	return &OpResult{ClipIDs: []string{c.ID}, TrackID: t.ID, AtUs: target}, nil
}
