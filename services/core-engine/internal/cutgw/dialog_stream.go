package cutgw

import (
	"bufio"
	"context"
	"encoding/json"
	"huahua-toolbox/core-engine/internal/cutjob"
	"io"
	"strings"
)

type agentDelta struct {
	ID, Model string
	Choices   []struct {
		Index  int
		Finish string `json:"finish_reason"`
		Delta  struct {
			Content string
			Calls   []struct {
				Index    int
				Type     string
				Function struct{ Name, Arguments string }
			} `json:"tool_calls"`
		}
	}
	Error json.RawMessage
}

// Parse only complete array members. Unfinished JSON, tool names and raw provider
// strings never become executable operations. Verify the whole response again at EOF.
func readAgentStream(ctx context.Context, r io.Reader, in cutjob.Input, key, prompt string) ([]byte, error) {
	stream := cutjob.Streaming(ctx)
	scan := bufio.NewScanner(io.LimitReader(r, 4<<20))
	scan.Buffer(nil, 256<<10)
	var text, name strings.Builder
	var id, model, finish string
	var shown []cutjob.Action
	tool, done := false, false
	for scan.Scan() {
		if ctx.Err() != nil {
			return nil, ErrFrozenResponse
		}
		line := strings.TrimSpace(scan.Text())
		if line == "" || strings.HasPrefix(line, ":") || strings.HasPrefix(line, "event:") {
			continue
		}
		if !strings.HasPrefix(line, "data:") {
			return nil, ErrFrozenResponse
		}
		line = strings.TrimSpace(line[5:])
		if line == "[DONE]" {
			done = true
			break
		}
		var d agentDelta
		if json.Unmarshal([]byte(line), &d) != nil || len(d.Error) > 0 || len(d.Choices) > 1 {
			return nil, ErrFrozenResponse
		}
		if d.ID != "" {
			id = d.ID
		}
		if d.Model != "" {
			model = d.Model
		}
		if len(d.Choices) == 0 {
			continue
		}
		c := d.Choices[0]
		if c.Index != 0 || finish != "" || len(c.Delta.Calls) > 1 {
			return nil, ErrFrozenResponse
		}
		fragment := c.Delta.Content
		if len(c.Delta.Calls) == 1 {
			call := c.Delta.Calls[0]
			if (!tool && text.Len() > 0) || fragment != "" || call.Index != 0 || (call.Type != "" && call.Type != "function") {
				return nil, ErrFrozenResponse
			}
			tool = true
			name.WriteString(call.Function.Name)
			if !strings.HasPrefix("edit_timeline", name.String()) {
				return nil, ErrFrozenResponse
			}
			fragment = call.Function.Arguments
		} else if tool && fragment != "" {
			return nil, ErrFrozenResponse
		}
		text.WriteString(fragment)
		if text.Len() > 65536 {
			return nil, ErrFrozenResponse
		}
		finish = c.Finish
		if !strings.Contains(fragment, "}") || tool && name.String() != "edit_timeline" {
			continue
		}
		dec := json.NewDecoder(strings.NewReader(text.String()))
		dec.DisallowUnknownFields()
		first, _ := dec.Token()
		field, _ := dec.Token()
		array, _ := dec.Token()
		if first != json.Delim('{') || field != "actions" || array != json.Delim('[') {
			continue
		}
		for i := 0; dec.More(); i++ {
			var a cutjob.Action
			if dec.Decode(&a) != nil {
				break
			}
			if i < len(shown) {
				continue
			}
			shown = append(shown, a)
			if !(cutjob.Edit{Actions: shown}).Valid(in, "cut.agent") {
				return nil, ErrFrozenResponse
			}
			for _, v := range []string{a.Text, a.MediaID, a.ClipID} {
				if (key != "" && strings.Contains(v, key)) || (prompt != "" && strings.Contains(v, prompt)) {
					return nil, ErrFrozenResponse
				}
			}
			stream.Push(a)
		}
	}
	if !done || (finish != "stop" && finish != "tool_calls") || tool && name.String() != "edit_timeline" {
		return nil, ErrFrozenResponse
	}
	var edit cutjob.Edit
	if json.Unmarshal([]byte(text.String()), &edit) != nil || len(shown) == 0 || cutjob.Hash(shown) != cutjob.Hash(edit.Actions) {
		return nil, ErrFrozenResponse
	}
	msg := map[string]any{"content": text.String()}
	if tool {
		msg = map[string]any{"tool_calls": []any{map[string]any{"type": "function", "function": map[string]string{"name": name.String(), "arguments": text.String()}}}}
	}
	return json.Marshal(map[string]any{"id": id, "model": model, "choices": []any{map[string]any{"message": msg}}})
}
