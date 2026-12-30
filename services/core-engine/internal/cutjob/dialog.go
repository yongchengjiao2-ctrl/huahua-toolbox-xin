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
	Lines       []string           `json:"lines,omitempty"`
	EditVersion int                `json:"editVersion,omitempty"`
	Tighten     bool               `json:"tighten,omitempty"`
	Main        []string           `json:"main,omitempty"`
	Rates       map[string]float64 `json:"rates,omitempty"`
	Bin         []Source           `json:"bin,omitempty"`
	// Permission applies to just this round. Media bytes stay on the device.
	Translate   bool               `json:"translate,omitempty"`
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

type DialogLine struct {
	Index int    `json:"index"`
	EN    string `json:"en"`
	ZH    string `json:"zh"`
}
type DialogResult struct {
	Lines   []DialogLine `json:"lines,omitempty"`
	Actions []Action     `json:"actions,omitempty"`
	Reply   string       `json:"reply,omitempty"`
}

var dialogID = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{1,128}$`)

func (t DialogTurn) Valid() bool {
	if t.Lines != nil {
		if t.Tighten || !t.Translate || t.EditVersion != DialogV2 || len(t.Lines) == 0 || len(t.Lines) > 24 || t.Script != "" || t.Instruction != "" || t.PlayheadUs != 0 || len(t.Bin)+len(t.Clips)+len(t.Selected)+len(t.Main)+len(t.Sources)+len(t.Volumes)+len(t.Rates)+len(t.Context) != 0 {
			return false
		}
		total := 0
		for _, v := range t.Lines {
			if strings.TrimSpace(v) == "" || len(v) > 1000 {
				return false
			}
			total += len(v)
		}
		return total <= 8000
	}
	if (len(t.Clips) == 0 && len(t.Bin) == 0) || len(t.Clips) > 4096 || len(t.Sources) > 1000 || len(t.Selected) > 256 || t.PlayheadUs < 0 || t.PlayheadUs > 7*24*3600*1000000 || len(t.Context) > 4 || len(t.Script) > 60000 || strings.TrimSpace(t.Instruction) == "" || utf8.RuneCountInString(t.Instruction) > 4000 {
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
	if !t.validDialogMetadata(clips) {
		return false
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

func (v DialogLine) Valid(i int) bool {
	if v.Index != i {
		return false
	}
	for _, s := range []string{v.EN, v.ZH} {
		if strings.TrimSpace(s) == "" || utf8.RuneCountInString(s) > 400 || strings.ContainsAny(s, "\x00\r\n") || strings.HasPrefix(s, "$") {
			return false
		}
	}
	return true
}

// DialogEvent transports a non-executable preview. Only the final, fully
// validated result can enter the local planner. Sequence gaps fail closed.
type DialogEvent struct {
	Seq        int           `json:"seq"`
	Type       string        `json:"type"`
	Delta      string        `json:"delta,omitempty"`
	Kind       string        `json:"kind,omitempty"`
	Translated int           `json:"translated,omitempty"`
	Error      string        `json:"error,omitempty"`
	Result     *DialogResult `json:"result,omitempty"`
}
