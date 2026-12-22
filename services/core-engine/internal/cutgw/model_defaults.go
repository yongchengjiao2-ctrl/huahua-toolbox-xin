package cutgw

import "strings"

// Fill omitted draft fields only. A name is never evidence of access,
// availability, or a successful inference.
func (m *ChannelModel) suggestProtocol() {
	if m.Kind != "" && m.Protocol != "" && m.Capability != "" {
		return
	}
	id := strings.ToLower(m.ID)
	has := func(words ...string) bool {
		for _, word := range words {
			if strings.Contains(id, word) {
				return true
			}
		}
		return false
	}
	if m.Protocol == "" {
		switch m.Capability {
		case "vision", "title", "agent", "copywrite", "translate":
			m.Protocol = "chat"
		case "video":
			m.Protocol = "video"
		case "tts":
			m.Protocol = "speech"
		case "asr":
			m.Protocol = "transcriptions"
		case "cover":
			m.Protocol = "images"
		case "sfx":
			m.Protocol = "sfx"
		default:
			switch {
			case has("seed-audio", "sound-effect", "foley", "sfx"):
				m.Protocol = "sfx"
			case m.Kind == "video" || has("video", "veo", "sora", "seedance", "kling", "viduq", "happyhorse"):
				m.Protocol = "video"
			case m.Kind == "image" || has("image", "flux", "dall-e", "seedream", "banana", "ideogram"):
				m.Protocol = "images"
			case has("whisper", "transcri", "asr"):
				m.Protocol = "transcriptions"
			case has("tts", "speech"):
				m.Protocol = "speech"
			case m.Kind == "text" || has("chat", "gpt", "gemini", "vision", "-vl", ".vl", "claude", "qwen", "deepseek", "llama", "mistral", "glm", "doubao", "kimi", "grok", "o1-", "o3-", "o4-"):
				m.Protocol = "chat"
			default:
				return
			}
		}
	}
	kind, capability := "", ""
	switch m.Protocol {
	case "speech":
		kind, capability = "audio", "tts"
	case "transcriptions":
		kind, capability = "audio", "asr"
	case "sfx":
		kind, capability = "audio", "sfx"
		if m.Mode == "" {
			m.Mode = "text"
		}
	case "images":
		kind, capability = "image", "cover"
	case "video":
		kind, capability = "video", "video"
	case "chat", "json":
		kind, capability = "text", "copywrite"
		if has("vision", "-vl", ".vl") {
			capability = "vision"
		}
		if m.Capability == "" {
			m.Reusable = true
		}
	}
	if m.Kind == "" {
		m.Kind = kind
	}
	if m.Capability == "" {
		m.Capability = capability
	}
}
