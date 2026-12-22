package cut

import (
	"encoding/json"
	"errors"
)

func opDetachAudio(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		ClipID string `json:"clipId"`
	}](raw)
	if err != nil {
		return nil, err
	}
	track, _, video := p.FindClip(a.ClipID)
	if video == nil || video.Kind != "video" || track.Locked || track.Muted {
		return nil, errors.New("请选择未锁定、未静音的视频轨片段")
	}
	media := p.FindMedia(video.MediaID)
	if media == nil || !media.HasAudio {
		return nil, errors.New("此视频没有原声")
	}
	audio := cloneClip(video)
	audio.Kind = "audio"
	audio.Name = "原声 · " + video.Name
	audio.Grade = nil
	audio.Effects = nil
	audio.Transition = nil
	audio.Transform = defaultTransform()
	audio.Anim = nil
	audio.Crop = nil
	audio.Background = nil
	audio.Blend = ""
	var visual, volume []Keyframe
	audible := video.Volume > 0
	for _, k := range video.Keyframes {
		if k.Property == "volume" {
			volume = append(volume, k)
			audible = audible || k.Value > 0
		} else {
			visual = append(visual, k)
		}
	}
	if !audible {
		return nil, errors.New("原声已静音或已分离")
	}
	var dst *Track
	for _, t := range p.Tracks {
		if t.Kind == TrackAudio && t.AudioRole == "dialogue" && t.Name == "视频原声" && !t.Locked && !t.Muted && !overlaps(t, video.StartUs, video.DurationUs, "") {
			dst = t
			break
		}
	}
	if dst == nil {
		dst = addTrack(p, TrackAudio, "视频原声")
		dst.AudioRole = "dialogue"
	}
	audio.Keyframes = volume
	video.Keyframes = visual
	video.Volume = 0
	dst.Clips = append(dst.Clips, audio)
	sortClips(dst)
	return &OpResult{ClipIDs: []string{audio.ID}, TrackID: dst.ID, AtUs: audio.StartUs}, nil
}
