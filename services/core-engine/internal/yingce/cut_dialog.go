package yingce

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// The dialog uses the shared, enabled text catalog and its default. Never reroute
// the site's credential to a legacy editor channel or a client-supplied URL.
func (cs *ChannelStore) CutDialogModel(ps *PricingStore) string {
	if cs == nil {
		return ""
	}
	var fallback string
	defaults := CanvasDefaultModelMap(BuildCanvasModelCatalog(ps, cs, cs.registry))
	for _, rec := range cs.ListActiveUpstreamChannels() {
		if !rec.CanvasA6 || rec.Scope != ScopeSystem || rec.ExecutionMode != "upstream" {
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

type dialogRoute struct {
	channelID, base, model string
	version                int64
}

// Resolve a channel and its credential together. No client-provided host or
// channel can take part in server-side failover.
func (cs *ChannelStore) dialogRoutes(ps *PricingStore, model string) []dialogRoute {
	if model == "" || cs.CutDialogModel(ps) != model {
		return nil
	}
	var primary dialogRoute
	var others []dialogRoute
	for _, rec := range cs.ListActiveUpstreamChannels() {
		if !rec.CanvasA6 || rec.Scope != ScopeSystem || rec.ExecutionMode != "upstream" {
			continue
		}
		if base, err := sharedChannelBase(rec.BaseURL); err != nil || base != rec.BaseURL {
			continue
		}
		for _, id := range rec.Models {
			if _, err := canvasA6Provider(id, CapabilityText, ps); err != nil {
				continue
			}
			r := dialogRoute{rec.ID, rec.BaseURL, id, rec.Version}
			if id == model && primary.model == "" {
				primary = r
			} else {
				others = append(others, r)
			}
		}
	}
	if primary.model == "" {
		return nil
	}
	out := []dialogRoute{primary}
	// Prefer other explicitly bound models under the same credential. A
	// duplicate channel at the identical endpoint may have a different key.
	for _, same := range []bool{true, false} {
		for _, r := range others {
			if r.base == primary.base && (r.channelID == primary.channelID) == same {
				out = append(out, r)
			}
		}
	}
	return out
}

func (cs *ChannelStore) dialogCredentials(route dialogRoute) (*http.Client, string, error) {
	rec, creds, err := cs.ResolveForTaskWithModel("", route.channelID, "a6api-chat", route.model)
	if err != nil || rec == nil || !rec.CanvasA6 || !rec.Enabled || rec.Version != route.version || rec.BaseURL != route.base || creds["apiKey"] == "" {
		return nil, "", errSharedChanged
	}
	cs.mu.RLock()
	client := cs.httpClient
	cs.mu.RUnlock()
	if client == nil {
		client = http.DefaultClient
	}
	return client, creds["apiKey"], nil
}

func cutDialogBody(model, system, input string, stream bool) *bytes.Reader {
	raw, _ := json.Marshal(map[string]any{"model": model, "messages": []map[string]string{{"role": "system", "content": system}, {"role": "user", "content": input}}, "stream": stream, "max_tokens": 4096, "response_format": map[string]string{"type": "json_object"}})
	return bytes.NewReader(raw)
}

// Keep the original single-response contract for installed pre-v2 clients.
func (cs *ChannelStore) CompleteCutDialog(ctx context.Context, ps *PricingStore, model, system, input string) (string, error) {
	routes := cs.dialogRoutes(ps, model)
	if len(routes) == 0 {
		return "", errors.New("没有可用的对话改片模型")
	}
	client, key, err := cs.dialogCredentials(routes[0])
	if err != nil {
		return "", err
	}
	var result struct {
		Error   json.RawMessage `json:"error"`
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			}
			FinishReason string `json:"finish_reason"`
		}
	}
	if err := requestCanvasA6(ctx, client, routes[0].base, key, http.MethodPost, "/chat/completions", cutDialogBody(model, system, input, false), &result); err != nil {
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
	return checkedDialogContent(text, c.FinishReason, key, system)
}

func checkedDialogContent(text, finish, key, system string) (string, error) {
	bad := errors.New("模型没有返回完整的改片方案")
	if (finish != "" && finish != "stop") || text == "" || len(text) > 65536 || strings.Contains(text, key) || strings.Contains(text, system) {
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
