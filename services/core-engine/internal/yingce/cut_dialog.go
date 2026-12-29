package yingce

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// The dialog is bound to an explicitly selected A6 text model. Never reroute
// the site's credential to a legacy editor channel or a client-supplied URL.
func (cs *ChannelStore) CutDialogModel(ps *PricingStore) string {
	if cs == nil {
		return ""
	}
	var fallback string
	defaults := CanvasDefaultModelMap(BuildCanvasModelCatalog(ps, cs, cs.registry))
	for _, rec := range cs.ListActiveUpstreamChannels() {
		if !rec.CanvasA6 || rec.Scope != ScopeSystem || rec.BaseURL != CanvasA6BaseURL {
			continue
		}
		for _, id := range rec.Models {
			if _, err := canvasA6Provider(id, CapabilityText, ps); err != nil {
				continue
			}
			if id == defaults["text"] {
				return id
			}
			if fallback == "" {
				fallback = id
			}
		}
	}
	return fallback
}

func (cs *ChannelStore) CompleteCutDialog(ctx context.Context, ps *PricingStore, model, system, input string) (string, error) {
	unavailable := errors.New("没有可用的对话改片模型")
	if model == "" || cs.CutDialogModel(ps) != model {
		return "", unavailable
	}
	var channelID string
	for _, rec := range cs.ListActiveUpstreamChannels() {
		if rec.CanvasA6 && rec.Scope == ScopeSystem && rec.BaseURL == CanvasA6BaseURL {
			for _, id := range rec.Models {
				if model == id {
					channelID = rec.ID
					break
				}
			}
		}
		if channelID != "" {
			break
		}
	}
	if channelID == "" {
		return "", unavailable
	}
	rec, creds, err := cs.ResolveForTaskWithModel("", channelID, "a6api-chat", model)
	if err != nil || !rec.CanvasA6 || rec.BaseURL != CanvasA6BaseURL || creds["apiKey"] == "" {
		return "", unavailable
	}
	key := creds["apiKey"]
	cs.mu.RLock()
	client := cs.httpClient
	cs.mu.RUnlock()
	if client == nil {
		client = http.DefaultClient
	}
	raw, _ := json.Marshal(map[string]any{"model": model, "messages": []map[string]string{{"role": "system", "content": system}, {"role": "user", "content": input}}, "stream": false, "max_tokens": 4096, "response_format": map[string]string{"type": "json_object"}})
	var result struct {
		Error   json.RawMessage `json:"error"`
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			}
			FinishReason string `json:"finish_reason"`
		}
	}
	if err := requestCanvasA6(ctx, client, key, http.MethodPost, "/chat/completions", bytes.NewReader(raw), &result); err != nil {
		if errors.Is(err, errA6CheckIn) {
			return "", errors.New("模型渠道今天还未打卡，请联系站长后再试")
		}
		return "", err
	}
	bad := errors.New("模型没有返回完整的改片方案")
	if len(result.Error) != 0 && string(result.Error) != "null" || len(result.Choices) != 1 {
		return "", bad
	}
	c := result.Choices[0]
	text := strings.TrimSpace(c.Message.Content)
	if (c.FinishReason != "" && c.FinishReason != "stop") || text == "" || len(text) > 65536 || strings.Contains(text, key) || strings.Contains(text, system) {
		return "", bad
	}
	// Check decoded strings too, including escaped characters in captions.
	var decoded any
	if json.Unmarshal([]byte(text), &decoded) == nil {
		check, _ := json.Marshal(decoded)
		if bytes.Contains(check, []byte(key)) {
			return "", bad
		}
	}
	return text, nil
}
