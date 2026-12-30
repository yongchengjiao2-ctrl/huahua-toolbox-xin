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
	// Only enabled by the versioned, user-confirmed dialog contract.
	Scope      string   `json:"scope,omitempty"`
	Rate       *float64 `json:"rate,omitempty"`
	Strength   *float64 `json:"strength,omitempty"`
	Resolution string   `json:"resolution,omitempty"`
	Language   string   `json:"language,omitempty"`
}

var actionKinds = strings.Fields("trim split move delete subtitle caption volume music sfx transition")

// ActionSchema offers only the actions covered by the frozen whitelist.
func ActionSchema(tools ...string) map[string]any {
	props := map[string]any{"kind": map[string]any{"type": "string", "description": "caption 新增字幕(text,atUs,durationUs)，subtitle 修改已有字幕(clipId,text)，split 分割视频(clipId,atUs)，仅填写该动作所需字段", "enum": AllowedActions(EffectiveTools(tools))}}
	for _, k := range []string{"clipId", "mediaId", "text", "transition"} {
		props[k] = map[string]string{"type": "string"}
	}
	for _, k := range []string{"atUs", "durationUs"} {
		props[k] = map[string]string{"type": "integer"}
	}
	props["volume"] = map[string]any{"type": "number", "minimum": 0, "maximum": 2}
	return map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"actions"},
		"properties": map[string]any{
			"actions": map[string]any{"type": "array", "minItems": 0, "maxItems": 64, "items": map[string]any{"type": "object", "required": []string{"kind"}, "additionalProperties": false, "properties": props}},
			"reason":  map[string]any{"type": "string", "description": "仅当 actions 为空时填写原因，禁止返回其他文字", "enum": []string{"target", "time", "unsupported", "audio"}},
		},
	}
}

// ActionIssue exposes only a category, never user input or provider content.
type ActionIssue uint8

const (
	ActionOK ActionIssue = iota
	ActionInvalid
	ActionTooMany
	ActionTarget
	ActionTime
	ActionAudio
	ActionUnsupported
)

func validActions(steps []Action, in Input) bool { return ValidateActions(steps, in) == ActionOK }

func (in Input) HasAudioSource() bool {
	return slices.ContainsFunc(in.Sources, func(m Source) bool { return m.Kind == "audio" && m.ID != "" && m.Duration > 0 })
}

func ValidateActions(steps []Action, in Input) ActionIssue {
	if len(steps) == 0 {
		return ActionInvalid
	}
	if len(steps) > 64 {
		return ActionTooMany
	}
	duration := in.Duration()
	clips := map[string]Clip{}
	for _, c := range in.Clips {
		if _, exists := clips[c.ID]; exists {
			return ActionTarget
		}
		clips[c.ID] = c
	}
	for _, a := range steps {
		if !slices.Contains(actionKinds, a.Kind) {
			return ActionUnsupported
		}
		c, ok := clips[a.ClipID]
		if a.At < 0 || a.At > duration || a.Duration < 0 || a.Duration > 3600000000 {
			return ActionTime
		}
		expected := Action{Kind: a.Kind, ClipID: a.ClipID}
		switch a.Kind {
		case "caption", "music", "sfx":
			if a.Kind != "caption" && !in.HasAudioSource() {
				return ActionAudio
			}
			if a.ClipID != "" {
				return ActionTarget
			}
			if a.Duration == 0 {
				return ActionTime
			}
			expected.At, expected.Duration = a.At, a.Duration
			if a.Kind == "caption" {
				if a.Duration > duration-a.At {
					return ActionTime
				}
				if strings.TrimSpace(a.Text) == "" || len(a.Text) > 1024 {
					return ActionInvalid
				}
				expected.Text = a.Text
			} else {
				if a.MediaID == "" {
					return ActionTarget
				}
				index := slices.IndexFunc(in.Sources, func(m Source) bool { return m.ID == a.MediaID && m.Kind == "audio" })
				if index < 0 {
					return ActionTarget
				}
				if a.Duration > in.Sources[index].Duration || a.Duration > duration-a.At {
					return ActionTime
				}
				expected.MediaID = a.MediaID
			}
		default:
			if !ok || a.ClipID == "" {
				return ActionTarget
			}
			switch a.Kind {
			case "trim", "split":
				if a.At <= c.Start || a.At >= c.Start+c.Duration {
					return ActionTime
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
					return ActionTarget
				}
				if strings.TrimSpace(a.Text) == "" || len(a.Text) > 1024 {
					return ActionInvalid
				}
				expected.Text = a.Text
			case "volume":
				if c.Kind != "" && c.Kind != "audio" && c.Kind != "video" {
					return ActionTarget
				}
				if a.Volume == nil || !(*a.Volume >= 0 && *a.Volume <= 2) {
					return ActionInvalid
				}
				expected.Volume = a.Volume
			case "transition":
				if c.Kind != "" && c.Kind != "image" && c.Kind != "video" {
					return ActionTarget
				}
				if a.Duration <= 0 || a.Duration > min(c.Duration, 5000000) {
					return ActionTime
				}
				if !slices.Contains(strings.Fields("dissolve fade_black wipe_left wipe_right zoom flash glitch"), a.Transition) {
					return ActionUnsupported
				}
				expected.Duration, expected.Transition = a.Duration, a.Transition
			default:
				return ActionInvalid
			}
		}
		if expected != a {
			return ActionInvalid
		}
	}
	return ActionOK
}
