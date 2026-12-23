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
				ID       string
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
func readAgentStream(ctx context.Context, r io.Reader, in cutjob.Input, key, prompt string, tools ...string) ([]byte, error) {
	stream := cutjob.Streaming(ctx)
	scan := bufio.NewScanner(io.LimitReader(r, 4<<20))
	scan.Buffer(nil, 256<<10)
	var text, name, commentary strings.Builder
	var id, model, finish, toolID string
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
		if json.Unmarshal([]byte(line), &d) != nil || len(d.Error) > 0 && string(d.Error) != "null" || len(d.Choices) > 1 {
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
		if len(c.Delta.Calls) > 1 {
			return nil, ErrAgentTool
		}
		if c.Index != 0 || finish != "" {
			return nil, ErrFrozenResponse
		}
		// Some compatible providers narrate before a tool call. Never concatenate
		// that untrusted text to the tool arguments or execute a second command.
		commentary.WriteString(c.Delta.Content)
		if commentary.Len() > 65536 {
			return nil, ErrFrozenResponse
		}
		finish = c.Finish
		if len(c.Delta.Calls) == 0 {
			continue
		}
		call := c.Delta.Calls[0]
		if call.Index != 0 || (call.Type != "" && call.Type != "function") {
			return nil, ErrAgentTool
		}
		if call.ID != "" {
			if toolID != "" && toolID != call.ID {
				return nil, ErrAgentTool
			}
			toolID = call.ID
		}
		tool = true
		if call.Function.Name != name.String() {
			name.WriteString(call.Function.Name)
		}
		if !strings.HasPrefix("edit_timeline", name.String()) && !strings.HasPrefix("trim_clip", name.String()) {
			return nil, ErrAgentTool
		}
		fragment := call.Function.Arguments
		text.WriteString(fragment)
		if text.Len() > 65536 {
			return nil, ErrFrozenResponse
		}
		if !strings.Contains(fragment, "}") || name.String() != "edit_timeline" {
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
			var raw json.RawMessage
			if dec.Decode(&raw) != nil {
				break
			}
			if i < len(shown) {
				continue
			}
			if i >= 64 {
				return nil, ErrAgentLimit
			}
			// Reuse the final decoder for previews. A later operation must not
			// rewrite the meaning of an action already shown.
			preview, err := agentEdit(`{"actions":[`+string(raw)+`]}`, "edit_timeline", in, key, prompt, tools...)
			if err != nil {
				return nil, err
			}
			a := preview.Actions[0]
			shown = append(shown, a)
			if err := agentActionError(shown, in); err != nil {
				return nil, err
			}
			stream.Push(a)
		}
	}
	if scan.Err() != nil || !done || (finish != "stop" && finish != "tool_calls") {
		return nil, ErrFrozenResponse
	}
	if tool && name.String() != "edit_timeline" && name.String() != "trim_clip" || !tool && finish == "tool_calls" {
		return nil, ErrAgentTool
	}
	if !tool {
		text.WriteString(commentary.String())
	}
	edit, err := agentEdit(text.String(), name.String(), in, key, prompt, tools...)
	if err != nil {
		return nil, err
	}
	if len(shown) > len(edit.Actions) {
		return nil, ErrFrozenResponse
	}
	if len(shown) > 0 && cutjob.Hash(shown) != cutjob.Hash(edit.Actions[:len(shown)]) {
		return nil, ErrFrozenResponse
	}
	for _, a := range edit.Actions[len(shown):] {
		stream.Push(a)
	}
	msg := map[string]any{"content": text.String()}
	if tool {
		msg = map[string]any{"tool_calls": []any{map[string]any{"type": "function", "function": map[string]string{"name": name.String(), "arguments": text.String()}}}}
	}
	return json.Marshal(map[string]any{"id": id, "model": model, "choices": []any{map[string]any{"message": msg}}})
}
