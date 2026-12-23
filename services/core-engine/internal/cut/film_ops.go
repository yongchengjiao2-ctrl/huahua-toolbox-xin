package cut

import (
	"encoding/json"
	"errors"
)

// 成片用到的两种放置：空镜盖在主画面上，配乐放进音乐轨。

// opAddOverlay 把画面放到主轨上方，主轨的顺序和时长都不变。默认不出声，免得和对白混在一起。
func opAddOverlay(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		MediaID    string  `json:"mediaId"`
		StartUs    int64   `json:"startUs"`
		InUs       int64   `json:"inUs"`
		DurationUs int64   `json:"durationUs"`
		Volume     float64 `json:"volume"`
	}](raw)
	if err != nil {
		return nil, err
	}
	m := p.FindMedia(a.MediaID)
	if m == nil || m.Kind != "video" && m.Kind != "image" {
		return nil, errors.New("空镜要用视频或图片素材")
	}
	if m.Kind == "image" {
		a.InUs = 0
	} else if left := m.DurationUs - a.InUs; a.InUs < 0 || left <= 0 {
		return nil, errors.New("入点超出素材时长")
	} else if a.DurationUs <= 0 || a.DurationUs > left {
		a.DurationUs = left
	}
	if a.StartUs < 0 || a.DurationUs <= 0 || a.Volume < 0 || a.Volume > 4 {
		return nil, errors.New("空镜的时间或音量不对")
	}
	var t *Track
	for _, v := range p.Tracks {
		if v.Kind == TrackVideo && !v.Main && !v.Locked && !v.Hidden && !overlaps(v, a.StartUs, a.DurationUs, "") {
			t = v
			break
		}
	}
	if t == nil {
		t = addTrack(p, TrackVideo, "空镜")
	}
	c := &Clip{ID: newID("c"), MediaID: m.ID, Kind: m.Kind, Name: m.Name, StartUs: a.StartUs, InUs: a.InUs, DurationUs: a.DurationUs, Speed: 1, Volume: a.Volume, Transform: defaultTransform()}
	t.Clips = append(t.Clips, c)
	sortClips(t)
	return &OpResult{ClipIDs: []string{c.ID}, TrackID: t.ID, AtUs: c.StartUs}, nil
}

// opPlaceMusic 放一段配乐：音量、淡入淡出和人声下压低一次设好。
func opPlaceMusic(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		MediaID    string  `json:"mediaId"`
		StartUs    int64   `json:"startUs"`
		InUs       int64   `json:"inUs"`
		DurationUs int64   `json:"durationUs"`
		Volume     float64 `json:"volume"`
		FadeInUs   int64   `json:"fadeInUs"`
		FadeOutUs  int64   `json:"fadeOutUs"`
		DuckDB     float64 `json:"duckDb"`
	}](raw)
	if err != nil {
		return nil, err
	}
	m := p.FindMedia(a.MediaID)
	if m == nil || m.Kind != "audio" {
		return nil, errors.New("配乐要用声音素材")
	}
	if a.StartUs < 0 || a.InUs < 0 || a.DurationUs <= 0 || a.DurationUs > m.DurationUs-a.InUs || a.Volume <= 0 || a.Volume > 1 || a.DuckDB > 0 || a.DuckDB < duckMinDB || a.FadeInUs < 0 || a.FadeOutUs < 0 || a.FadeInUs+a.FadeOutUs > a.DurationUs {
		return nil, errors.New("配乐的时间或音量不对")
	}
	var t *Track
	for _, v := range p.Tracks {
		if v.Kind == TrackAudio && v.AudioRole == "music" && !v.Locked && !v.Muted && !overlaps(v, a.StartUs, a.DurationUs, "") {
			t = v
			break
		}
	}
	if t == nil {
		t = addTrack(p, TrackAudio, "配乐")
		t.AudioRole = "music"
	}
	c := &Clip{ID: newID("c"), MediaID: m.ID, Kind: "audio", Name: m.Name, StartUs: a.StartUs, InUs: a.InUs, DurationUs: a.DurationUs, Speed: 1, Volume: a.Volume, FadeInUs: a.FadeInUs, FadeOutUs: a.FadeOutUs, DuckDB: a.DuckDB, Transform: defaultTransform()}
	t.Clips = append(t.Clips, c)
	sortClips(t)
	return &OpResult{ClipIDs: []string{c.ID}, TrackID: t.ID, AtUs: c.StartUs}, nil
}
