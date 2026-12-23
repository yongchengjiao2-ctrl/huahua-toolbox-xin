// Package cutjob defines the data actually submitted for a confirmed task.
// No paths, routing choices, credentials or arbitrary editor operations.
package cutjob

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
)

type Source struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Duration int64  `json:"durationUs"`
}
type Clip struct {
	Kind     string `json:"kind,omitempty"`
	ID       string `json:"id"`
	MediaID  string `json:"mediaId"`
	Start    int64  `json:"startUs"`
	Duration int64  `json:"durationUs"`
}
type FrameRef struct {
	MediaID string `json:"mediaId"`
	Start   int64  `json:"startUs"`
	End     int64  `json:"endUs"`
	At      int64  `json:"atUs"`
}
type FrameRange struct {
	MediaID string `json:"mediaId"`
	Start   int64  `json:"startUs"`
	End     int64  `json:"endUs"`
	Count   int    `json:"count"`
}
type Input struct {
	SoundVideo []byte     `json:"soundVideo,omitempty"`
	FrameRefs  []FrameRef `json:"frameRefs,omitempty"`
	Project    string     `json:"projectId"`
	Rev        int64      `json:"projectRev"`
	Script     string     `json:"script"`
	Sources    []Source   `json:"sources"`
	Clips      []Clip     `json:"clips"`
	Frames     [][]byte   `json:"frames,omitempty"`
	Audio      []byte     `json:"audio,omitempty"`
}

func Hash(v any) string {
	b, _ := json.Marshal(v)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func (in Input) Duration() int64 {
	var duration int64
	for _, c := range in.Clips {
		duration = max(duration, c.Start+c.Duration)
	}
	if duration == 0 {
		for _, m := range in.Sources {
			duration += m.Duration
		}
	}
	return duration
}

type Request struct {
	Task  string `json:"taskId"`
	Input Input  `json:"input"`
}
type Cut struct {
	Sound    string `json:"sound,omitempty"`
	Narrate  bool   `json:"narrate,omitempty"`
	Caption  string `json:"caption,omitempty"`
	MediaID  string `json:"mediaId"`
	In       int64  `json:"inUs"`
	Duration int64  `json:"durationUs"`
}
type Edit struct {
	Actions     []Action     `json:"actions,omitempty"`
	FrameRanges []FrameRange `json:"frameRanges,omitempty"`
	Cuts        []Cut        `json:"cuts,omitempty"`
	ClipID      string       `json:"clipId,omitempty"`
	To          int64        `json:"toUs,omitempty"`
}

// Segment 是识别结果的一段。MediaID 为空时是时间线时间，否则是该素材自己的时间。
type Segment struct {
	MediaID string `json:"mediaId,omitempty"`
	Start   int64  `json:"startUs"`
	End     int64  `json:"endUs"`
	Text    string `json:"text"`
}
type Result struct {
	Segments    []Segment    `json:"segments,omitempty"`
	AudioTracks []RoughAudio `json:"audioTracks,omitempty"`
	Feature     string       `json:"featureId"`
	Text        string       `json:"text,omitempty"`
	Edit        *Edit        `json:"edit,omitempty"`
	Audio       []byte       `json:"audio,omitempty"`
}
type Output struct {
	Task      string `json:"taskId"`
	Project   string `json:"projectId"`
	Rev       int64  `json:"projectRev"`
	InputHash string `json:"inputHash"`
	Result    Result `json:"result"`
}
type Ack struct {
	Task    string `json:"taskId"`
	Project string `json:"projectId"`
	Rev     int64  `json:"revision"`
	Digest  string `json:"digest"`
}

func (e Edit) Valid(in Input, feature string) bool {
	if len(e.Actions) > 0 {
		return feature == "cut.agent" && e.To == 0 && e.ClipID == "" && len(e.Cuts) == 0 && len(e.FrameRanges) == 0 && validActions(e.Actions, in)
	}
	if feature == "cut.agent" {
		if len(e.Cuts) != 0 || len(e.FrameRanges) != 0 {
			return false
		}
		for _, c := range in.Clips {
			if c.ID == e.ClipID && e.To > c.Start && e.To < c.Start+c.Duration {
				return true
			}
		}
		return false
	}
	if !in.ValidRanges(e.FrameRanges) || e.To != 0 || feature != "cut.copywrite" || len(e.Cuts) < 1 || len(e.Cuts) > 128 || e.ClipID != "" {
		return false
	}
	if !e.ValidCues() {
		return false
	}
	for _, cut := range e.Cuts {
		if len(cut.Caption) > 1024 {
			return false
		}
		valid := false
		for _, m := range in.Sources {
			if m.ID == cut.MediaID && (m.Kind == "video" || m.Kind == "image") && cut.In >= 0 && cut.In <= 86400000000 && cut.Duration > 0 && cut.Duration <= 3600000000 && ((m.Kind == "image" && cut.In == 0) || cut.In+cut.Duration <= m.Duration) {
				valid = true
				break
			}
		}
		if !valid {
			return false
		}
	}
	return true
}
