package cutjob

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// DialogTurn is the entire network contract for editing a draft. No media
// bytes, local paths, credentials, model selection or executable operations.
type DialogTurn struct {
	Instruction string             `json:"instruction"`
	Selected    []string           `json:"selected,omitempty"`
	PlayheadUs  int64              `json:"playheadUs"`
	Volumes     map[string]float64 `json:"volumes,omitempty"`
	Script      string             `json:"script,omitempty"`
	Clips       []Clip             `json:"clips"`
	Sources     []Source           `json:"sources,omitempty"`
	// Only recent instructions from this draft, for resolving follow-ups.
	Context []string `json:"context,omitempty"`
}

type DialogResult struct {
	Actions []Action `json:"actions,omitempty"`
	Reply   string   `json:"reply,omitempty"`
}

var dialogID = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{1,128}$`)

func (t DialogTurn) Valid() bool {
	if len(t.Clips) == 0 || len(t.Clips) > 4096 || len(t.Sources) > 1000 || len(t.Selected) > 256 || t.PlayheadUs < 0 || t.PlayheadUs > 7*24*3600*1000000 || len(t.Context) > 4 || len(t.Script) > 60000 || strings.TrimSpace(t.Instruction) == "" || utf8.RuneCountInString(t.Instruction) > 4000 {
		return false
	}
	for _, prev := range t.Context {
		if utf8.RuneCountInString(prev) > 500 {
			return false
		}
	}
	clips := make(map[string]bool, len(t.Clips))
	for _, clip := range t.Clips {
		if !dialogID.MatchString(clip.ID) || clips[clip.ID] || (clip.MediaID != "" && !dialogID.MatchString(clip.MediaID)) || clip.Start < 0 || clip.Duration <= 0 || clip.Start > 7*24*3600*1000000 || clip.Duration > 7*24*3600*1000000 || !slices.Contains([]string{"audio", "image", "video", "text", "caption", "solid", "freeze", "sticker", "adjustment", "effect", "overlay", "compound", "shape"}, clip.Kind) {
			return false
		}
		clips[clip.ID] = true
	}
	for id, level := range t.Volumes {
		if !clips[id] || !(level >= 0 && level <= 100) {
			return false
		}
	}
	for _, id := range t.Selected {
		if !clips[id] {
			return false
		}
	}
	ids := map[string]bool{}
	for _, m := range t.Sources {
		if !dialogID.MatchString(m.ID) || ids[m.ID] || m.Kind != "audio" || m.Duration <= 0 || m.Duration > 7*24*3600*1000000 {
			return false
		}
		ids[m.ID] = true
	}
	return true
}

func (t DialogTurn) Input() Input {
	data, _ := json.Marshal(map[string]any{"本轮改片指令": t.Instruction, "已保存剧本": t.Script, "selected": t.Selected})
	return Input{Clips: t.Clips, Sources: t.Sources, Script: string(data)}
}
