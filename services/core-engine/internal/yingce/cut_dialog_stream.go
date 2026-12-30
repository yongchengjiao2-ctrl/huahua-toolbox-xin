package yingce

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"unicode/utf8"
)

// A streaming failure can use one standby model at the same approved endpoint.
// A partial response, cancellation or revoked session must never start a retry.
func (cs *ChannelStore) StreamCutDialog(ctx context.Context, ps *PricingStore, model, system, input string, preview func(string, func(string) bool) error) (string, error) {
	return cs.StreamCutDialogChecked(ctx, ps, model, system, input, preview, nil)
}

func (cs *ChannelStore) StreamCutDialogChecked(ctx context.Context, ps *PricingStore, model, system, input string, preview func(string, func(string) bool) error, valid func() bool) (string, error) {
	routes := cs.dialogRoutes(ps, model)
	if len(routes) == 0 {
		return "", errors.New("没有可用的对话改片模型")
	}
	var last error
	for i, r := range routes[:min(2, len(routes))] {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if i > 0 && (valid != nil && !valid() || cs.CutDialogModel(ps) != model) {
			return "", errSharedChanged
		}
		if _, err := canvasA6Provider(r.model, CapabilityText, ps); err != nil {
			return "", errSharedChanged
		}
		client, key, err := cs.dialogCredentials(r)
		if err != nil {
			return "", err
		}
		began := false
		out, err := streamSharedModel(ctx, client, r.base, key, r.model, system, input, func(s string, allow func(string) bool) error {
			began = true
			if preview != nil {
				return preview(s, allow)
			}
			return nil
		})
		if err == nil || began || ctx.Err() != nil {
			return out, err
		}
		last = err
	}
	return "", last
}

func streamSharedModel(ctx context.Context, client *http.Client, base, key, model, system, input string, preview func(string, func(string) bool) error) (string, error) {
	resp, err := openCanvasA6(ctx, client, base, key, http.MethodPost, "/chat/completions", cutDialogBody(model, system, input, true), "text/event-stream")
	if err != nil {
		if errors.Is(err, errA6CheckIn) {
			return "", errors.New("模型渠道今天还未打卡，请联系站长后再试")
		}
		return "", err
	}
	defer resp.Body.Close()
	media, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if media != "text/event-stream" {
		return "", errors.New("模型未返回流式内容，请在渠道与模型里测试或更换文本模型")
	}
	return readCutDialogSSE(ctx, resp.Body, key, system, preview)
}

var errDialogStream = errors.New("模型流式响应不完整，请重新发送指令")

// Never release a prefix of a credential split between two chunks. The
// predicate is also applied to JSON-decoded display strings by the caller.
func canDisplayDialog(s, key, system string) bool {
	for _, secret := range []string{key, system} {
		if secret == "" {
			continue
		}
		if strings.Contains(s, secret) {
			return false
		}
		for n := min(len(s), len(secret)-1, 256); n > 0; n-- {
			if strings.HasSuffix(s, secret[:n]) {
				return false
			}
		}
	}
	return true
}

func readCutDialogSSE(ctx context.Context, r io.Reader, key, system string, preview func(string, func(string) bool) error) (string, error) {
	scan := bufio.NewScanner(io.LimitReader(r, 4<<20))
	scan.Buffer(nil, 256<<10)
	var content strings.Builder
	var finish string
	displayable := func(s string) bool { return canDisplayDialog(s, key, system) }
	for scan.Scan() {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		line := strings.TrimSpace(scan.Text())
		if line == "" || strings.HasPrefix(line, ":") || strings.HasPrefix(line, "event:") || strings.HasPrefix(line, "id:") {
			continue
		}
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			return "", errDialogStream
		}
		data = strings.TrimSpace(data)
		if data == "[DONE]" {
			if finish != "stop" {
				return "", errDialogStream
			}
			return checkedDialogContent(strings.TrimSpace(content.String()), finish, key, system)
		}
		var chunk struct {
			Error   json.RawMessage `json:"error"`
			Choices []struct {
				Index  int    `json:"index"`
				Finish string `json:"finish_reason"`
				Delta  struct {
					Content  string            `json:"content"`
					Calls    []json.RawMessage `json:"tool_calls"`
					Function json.RawMessage   `json:"function_call"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if !utf8.ValidString(data) || json.Unmarshal([]byte(data), &chunk) != nil || len(chunk.Choices) > 1 || (len(chunk.Error) > 0 && string(chunk.Error) != "null") {
			return "", errDialogStream
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		part := chunk.Choices[0]
		if part.Index != 0 || finish != "" || part.Finish != "" && part.Finish != "stop" || len(part.Delta.Calls) > 0 || len(part.Delta.Function) > 0 && string(part.Delta.Function) != "null" {
			return "", errDialogStream
		}
		finish = part.Finish
		if part.Delta.Content == "" {
			continue
		}
		content.WriteString(part.Delta.Content)
		if content.Len() > 65536 {
			return "", errDialogStream
		}
		if preview != nil && displayable(content.String()) {
			if err := preview(content.String(), displayable); err != nil {
				return "", err
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return "", errDialogStream
}
