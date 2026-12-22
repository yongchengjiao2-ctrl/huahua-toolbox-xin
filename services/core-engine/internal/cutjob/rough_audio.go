package cutjob

import (
	"encoding/json"
	"strings"
)

type RoughAudio struct {
	Feature  string `json:"featureId"`
	Start    int64  `json:"startUs"`
	Duration int64  `json:"durationUs"`
	Audio    []byte `json:"audio"`
}

func (e Edit) ValidCues() bool {
	voice, fx := false, false
	for _, c := range e.Cuts {
		if c.Narrate {
			if voice {
				return false
			}
			voice = true
		}
		if c.Sound != "" {
			if fx || len(c.Sound) > 2048 || strings.TrimSpace(c.Sound) == "" {
				return false
			}
			fx = true
		}
	}
	return true
}

func (e Edit) cue(feature string) (start, total int64, sound string) {
	for _, c := range e.Cuts {
		if feature == "cut.tts" && c.Narrate {
			start = total
		}
		if feature == "cut.sfx.text" && c.Sound != "" {
			start = total
			sound = c.Sound
		}
		total += c.Duration
	}
	return
}

// Only the already quoted script is eligible for narration, never the
// instruction envelope, upstream visual analysis, or arbitrary action data.
func RoughScript(text string) string {
	var wrapper struct {
		Script *string `json:"已保存剧本"`
		Advice *string `json:"本轮粗剪建议"`
	}
	if json.Unmarshal([]byte(text), &wrapper) == nil && wrapper.Script != nil && wrapper.Advice != nil {
		return *wrapper.Script
	}
	return text
}

// Invoked only for a frozen, priced sound step after the validated rough cut.
// Pass no source paths, audio, images, or previous model outputs.
func (r Result) RoughSoundInput(in Input, feature string) (Input, int64, bool) {
	var v Input
	if r.Feature != "cut.copywrite" || r.Edit == nil || !r.Edit.Valid(in, r.Feature) {
		return v, 0, false
	}
	start, total, sound := r.Edit.cue(feature)
	switch feature {
	case "cut.tts":
		v.Script = RoughScript(in.Script)
	case "cut.sfx.text":
		duration := min(total-start, in.Duration())
		if duration < 100000 || duration > 60000000 {
			return v, 0, false
		}
		v.Clips = []Clip{{Duration: duration}}
		if sound == "" {
			sound = RoughScript(in.Script)
		}
		v.Script = sound
	default:
		return v, 0, false
	}
	return v, start, strings.TrimSpace(v.Script) != ""
}

func (r *Result) AddRoughSound(v Result, start int64) bool {
	if r.Edit == nil || r.Feature != "cut.copywrite" || (v.Feature != "cut.tts" && v.Feature != "cut.sfx.text") {
		return false
	}
	for _, a := range r.AudioTracks {
		if a.Feature == v.Feature {
			return false
		}
	}
	expected, total, _ := r.Edit.cue(v.Feature)
	d := WAVDuration(v.Audio)
	if expected != start || start < 0 || start >= total || d <= 0 || len(v.Audio) > 16<<20 {
		return false
	}
	// Keep the complete WAV in the media bin, but never extend the approved edit.
	r.AudioTracks = append(r.AudioTracks, RoughAudio{Feature: v.Feature, Start: start, Duration: min(d, total-start), Audio: v.Audio})
	return true
}
