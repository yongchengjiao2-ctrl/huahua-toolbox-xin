package cutgw

import (
	"errors"
	"math"
	"slices"
)

type ParameterRange struct {
	Min float64 `json:"min"`
	Max float64 `json:"max"`
}

// These are the semantics of the configured gateway protocol, not a claim
// that the provider has granted this account inference access.
type ModelSpec struct {
	Source   string                    `json:"source"`
	Disabled bool                      `json:"disabled,omitempty"`
	Status   string                    `json:"status"`
	Inputs   []string                  `json:"inputs"`
	Output   string                    `json:"output"`
	Unit     string                    `json:"unit"`
	Ranges   map[string]ParameterRange `json:"ranges,omitempty"`
}

func (m *ChannelModel) describe(directory string) error {
	if m.Source == "" {
		if m.Kind != "text" {
			m.Parameters = map[string]float64{}
		}
		m.Source = "legacy"
		if directory == "manual" {
			m.Source = "manual"
		}
	}
	if !slices.Contains([]string{"manual", "directory", "legacy"}, m.Source) || directory == "manual" && m.Source != "manual" {
		return errors.New("模型来源与渠道目录不匹配")
	}
	m.Inputs = []string{"text"}
	m.Output = "text"
	m.Unit = UnitCall
	switch m.Protocol {
	case "chat", "json":
		if m.Protocol == "json" {
			m.Output = "json"
		}
		if m.Capability == "vision" {
			m.Inputs = append(m.Inputs, "image")
			m.Unit = UnitImage
		}
	case "images":
		m.Output = "image"
		m.Unit = UnitImage
	case "video":
		m.Output = "video"
	case "speech":
		m.Output = "audio"
		m.Unit = UnitKChars
	case "transcriptions":
		m.Inputs = []string{"audio"}
		m.Unit = UnitMinute
	case "sfx":
		m.Output = "audio"
		m.Unit = UnitMinute
		if m.Mode == "video" {
			m.Inputs = []string{"video"}
		} else if m.Mode == "separate" {
			m.Inputs = []string{"audio"}
		}
	}
	if m.Kind != "text" {
		if len(m.Ranges) > 0 {
			return errors.New("当前协议不支持文本参数范围")
		}
		// Older drafts could contain text defaults on every protocol.
		if len(m.Parameters) > 0 {
			return errors.New("当前协议不支持文本参数")
		}
		return nil
	}
	limits := map[string]ParameterRange{"temperature": {0, 2}, "max_tokens": {1, 4096}}
	for k, v := range m.Ranges {
		bound, ok := limits[k]
		if !ok || v.Min > v.Max || v.Min < bound.Min || v.Max > bound.Max || k == "max_tokens" && (math.Trunc(v.Min) != v.Min || math.Trunc(v.Max) != v.Max) {
			return errors.New("模型参数范围无效")
		}
		limits[k] = v
	}
	m.Ranges = limits
	for k, v := range m.Parameters {
		if bound, ok := limits[k]; !ok || v < bound.Min || v > bound.Max {
			return errors.New("参数超出模型允许范围")
		}
	}
	return nil
}

// Only a successful public snapshot can change directory membership. A failed
// probe leaves the previous snapshot intact. Manual entries are independent.
func (c *Channel) applyDirectory(check channelCheck) {
	missing := map[string]bool{}
	for _, p := range check.Models {
		missing[p.ID] = p.Status == "missing"
	}
	for i := range c.Models {
		m := &c.Models[i]
		m.Status = "unverified"
		switch {
		case m.Disabled:
			m.Status = "disabled"
		case m.Source == "manual":
			m.Status = "manual"
		case len(check.DirectoryIDs) > 0:
			_, found := slices.BinarySearch(check.DirectoryIDs, m.ID)
			if found {
				m.Status = "listed"
			} else {
				m.Status = "missing"
			}
		case missing[m.ID]:
			m.Status = "missing"
		}
	}
}

func (m ChannelModel) matchesRoute(r Route) bool {
	if m.Disabled || m.Status == "disabled" || m.Status == "missing" || m.Source == "directory" && m.Status != "listed" || m.Product == "canvas" {
		return false
	}
	// Reuse is opt-in for a specific channel. Preserve strict matching for legacy and unbound services.
	if m.Reusable && r.ChannelID != "" && m.Kind == "text" && r.Kind == KindChat && (m.Protocol == "chat" || m.Protocol == "json") {
		switch defaultStr(r.Capability, defaultCap(r.Kind)) {
		case "copywrite", "title", "agent", "translate":
			return r.Unit == UnitCall
		case "vision":
			return r.Unit == UnitImage
		default:
			return false
		}
	}
	if m.Unit != r.Unit || m.Capability != defaultStr(r.Capability, defaultCap(r.Kind)) {
		return false
	}
	switch m.Protocol {
	case "chat", "json":
		return r.Kind == KindChat
	case "images":
		return r.Kind == KindImage
	case "speech":
		return r.Kind == KindSpeech
	case "transcriptions":
		return r.Kind == KindTranscription
	case "sfx":
		return r.Kind == KindSFX && (defaultStr(m.Mode, "text") == r.Mode || m.Reusable && r.ChannelID != "" && m.Mode != "separate" && (r.Mode == "video" || r.Mode == "text"))
	}
	return false
}

// Publishing never mutates already running routes. A key-only channel can
// still be used by legacy independent services until it adopts a catalogue.
func (d channelFile) validatePublication(r Route) error {
	if r.Capability != "" {
		allowed := map[string][]string{KindChat: {"copywrite", "vision", "agent", "title", "translate"}, KindImage: {"cover"}, KindSpeech: {"tts"}, KindTranscription: {"asr"}, KindSFX: {"sfx"}}
		if !slices.Contains(allowed[r.Kind], r.Capability) {
			return errors.New("服务协议与业务能力不匹配")
		}
	}
	// A key-only legacy account supplies no model metadata. Apply the
	// same endpoint checks as an independent route instead of bypassing them.
	unbound := r.ChannelID == ""
	if !unbound {
		for _, c := range d.Items {
			if c.ID == r.ChannelID && c.BaseURL == r.BaseURL && !c.ManagedModels && len(c.Models) == 0 {
				unbound = true
				break
			}
		}
	}
	invalid := errors.New("模型未登记、已失效或与服务地址、能力、协议、计价单位不匹配")
	known, matched := false, false
	for _, c := range d.Items {
		if c.BaseURL != r.BaseURL || !unbound && c.ID != r.ChannelID {
			continue
		}
		for _, m := range c.Models {
			if m.ID != r.Model {
				continue
			}
			known = true
			if m.Disabled || m.Status == "disabled" || m.Status == "missing" {
				return invalid
			}
			if m.matchesRoute(r) {
				matched = true
			}
		}
	}
	if matched {
		return nil
	}
	if unbound && !known {
		for _, c := range d.Items {
			if c.BaseURL != r.BaseURL {
				continue
			}
			for _, m := range d.Checks[c.ID].Models {
				if m.ID == r.Model && m.Status == "missing" {
					return invalid
				}
			}
		}
		return nil
	}
	return invalid
}
