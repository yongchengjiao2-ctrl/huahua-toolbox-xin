package cutjob

import (
	"slices"
	"strings"
)

// Action is deliberately narrower than an editor Op. No URLs, files or custom patches.
type Action struct {
	Kind       string   `json:"kind"`
	ClipID     string   `json:"clipId,omitempty"`
	At         int64    `json:"atUs,omitempty"`
	Duration   int64    `json:"durationUs,omitempty"`
	Volume     *float64 `json:"volume,omitempty"`
	Text       string   `json:"text,omitempty"`
	MediaID    string   `json:"mediaId,omitempty"`
	Transition string   `json:"transition,omitempty"`
}

func ActionSchema() map[string]any {
	props := map[string]any{"kind": map[string]any{"type": "string", "description": "caption 新增字幕(text,atUs,durationUs)，subtitle 修改已有字幕(clipId,text)，split 分割视频(clipId,atUs)，仅填写该动作所需字段", "enum": strings.Fields("trim split move delete subtitle caption volume music sfx transition")}}
	for _, k := range []string{"clipId", "mediaId", "text", "transition"} {
		props[k] = map[string]string{"type": "string"}
	}
	for _, k := range []string{"atUs", "durationUs"} {
		props[k] = map[string]string{"type": "integer"}
	}
	props["volume"] = map[string]any{"type": "number", "minimum": 0, "maximum": 2}
	return map[string]any{"type": "object", "additionalProperties": false, "required": []string{"actions"}, "properties": map[string]any{"actions": map[string]any{"type": "array", "minItems": 0, "maxItems": 64, "items": map[string]any{"type": "object", "required": []string{"kind"}, "additionalProperties": false, "properties": props}}}}
}

func validActions(steps []Action, in Input) bool {
	if len(steps) > 64 {
		return false
	}
	clips := map[string]Clip{}
	for _, c := range in.Clips {
		clips[c.ID] = c
	}
	for _, a := range steps {
		c, ok := clips[a.ClipID]
		if a.At < 0 || a.At > in.Duration() || a.Duration < 0 || a.Duration > 3600000000 {
			return false
		}
		expected := Action{Kind: a.Kind, ClipID: a.ClipID}
		switch a.Kind {
		case "caption", "music", "sfx":
			if a.ClipID != "" || a.Duration == 0 {
				return false
			}
			expected.At, expected.Duration = a.At, a.Duration
			if a.Kind == "caption" {
				if a.Duration > in.Duration()-a.At {
					return false
				}
				if strings.TrimSpace(a.Text) == "" || len(a.Text) > 1024 {
					return false
				}
				expected.Text = a.Text
			} else {
				if a.MediaID == "" || !slices.ContainsFunc(in.Sources, func(m Source) bool { return m.ID == a.MediaID && m.Kind == "audio" && a.Duration <= m.Duration }) {
					return false
				}
				expected.MediaID = a.MediaID
			}
		default:
			if !ok || a.ClipID == "" {
				return false
			}
			switch a.Kind {
			case "trim", "split":
				if a.At <= c.Start || a.At >= c.Start+c.Duration {
					return false
				}
				expected.At = a.At
				// Split keeps the original ID on the left side. Later cuts against
				// the same ID must stay inside that remaining interval.
				c.Duration = a.At - c.Start
				clips[c.ID] = c
			case "move":
				c.Start = a.At
				clips[c.ID] = c
				expected.At = a.At
			case "delete":
				delete(clips, a.ClipID)
			case "subtitle":
				if c.Kind != "" && c.Kind != "caption" && c.Kind != "text" {
					return false
				}
				if strings.TrimSpace(a.Text) == "" || len(a.Text) > 1024 {
					return false
				}
				expected.Text = a.Text
			case "volume":
				if c.Kind != "" && c.Kind != "audio" && c.Kind != "video" {
					return false
				}
				if a.Volume == nil || !(*a.Volume >= 0 && *a.Volume <= 2) {
					return false
				}
				expected.Volume = a.Volume
			case "transition":
				if c.Kind != "" && c.Kind != "image" && c.Kind != "video" {
					return false
				}
				if a.Duration <= 0 || a.Duration > min(c.Duration, 5000000) || !slices.Contains(strings.Fields("dissolve fade_black wipe_left wipe_right zoom flash glitch"), a.Transition) {
					return false
				}
				expected.Duration, expected.Transition = a.Duration, a.Transition
			default:
				return false
			}
		}
		if expected != a {
			return false
		}
	}
	return true
}
