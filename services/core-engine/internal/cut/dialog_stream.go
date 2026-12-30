package cut

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"huahua-toolbox/core-engine/internal/cutjob"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

// DialogLive is transient display state. It is neither saved to the project's
// chat history nor interpreted as an edit. Only a terminal result can be planned.
type DialogLive struct {
	Text       string   `json:"text,omitempty"`
	Kinds      []string `json:"kinds,omitempty"`
	Translated int      `json:"translated,omitempty"`
}
type dialogLiveKey struct{}

func (e *Engine) withDialogLive(ctx context.Context, s *chatSession) context.Context {
	var last time.Time
	budget := 600 * time.Millisecond
	update := func(ev cutjob.DialogEvent) {
		if ctx.Err() != nil {
			return
		}
		chatMu.Lock()
		if !s.st.Busy || s.st.Live == nil {
			chatMu.Unlock()
			return
		}
		v := s.st.Live
		switch ev.Type {
		case "delta":
			v.Text += ev.Delta
		case "step":
			v.Kinds = append(v.Kinds, ev.Kind)
		case "translation":
			v.Translated = ev.Translated
		}
		chatMu.Unlock()
		// Backpressure for coalesced SSE packets. Each UI update is a real
		// provider delta; never split a finished response into simulated tokens.
		// Limit total pacing even on very long or very fast answers.
		if ev.Type == "delta" {
			gap := min(budget, 32*time.Millisecond-time.Since(last))
			if gap > 0 {
				timer := time.NewTimer(gap)
				select {
				case <-ctx.Done():
					timer.Stop()
					return
				case <-timer.C:
					budget -= gap
				}
			} else if time.Since(last) < 32*time.Millisecond {
				return
			}
		}
		last = time.Now()
		e.publishChat(s)
	}
	return context.WithValue(ctx, dialogLiveKey{}, update)
}

var errDialogCutOff = errors.New("流式输出已中断，草稿没有改动，请重新发送指令")

func (h *AIHub) readDialogEvents(ctx context.Context, resp *http.Response, login soundSession, turn *cutjob.DialogTurn, out *cutjob.DialogResult) error {
	typ, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if typ != "text/event-stream" {
		return errors.New("对话服务没有返回流式数据，请检查后台版本及渠道")
	}
	on, _ := ctx.Value(dialogLiveKey{}).(func(cutjob.DialogEvent))
	guard := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		current, err := h.currentDialogLogin()
		if err != nil || current != login {
			return errSoundExpired
		}
		return nil
	}
	return readDialogEvents(resp.Body, login.Token, turn, out, guard, on)
}

func readDialogEvents(r io.Reader, token string, turn *cutjob.DialogTurn, out *cutjob.DialogResult, guard func() error, on func(cutjob.DialogEvent)) error {
	scanner := bufio.NewScanner(io.LimitReader(r, 2<<20))
	scanner.Buffer(nil, 256<<10)
	seq, steps, translated := 0, 0, 0
	var text strings.Builder
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, ":") {
			continue
		}
		data, ok := strings.CutPrefix(line, "data:")
		if !ok || !utf8.ValidString(data) || strings.Contains(data, token) {
			return errDialogCutOff
		}
		var event cutjob.DialogEvent
		d := json.NewDecoder(strings.NewReader(data))
		d.DisallowUnknownFields()
		if d.Decode(&event) != nil || d.Decode(new(any)) != io.EOF || event.Seq != seq+1 || seq >= 8192 {
			return errDialogCutOff
		}
		if err := guard(); err != nil {
			return err
		}
		seq = event.Seq
		if seq == 1 {
			if event.Type != "start" || event.Result != nil {
				return errDialogCutOff
			}
			continue
		}
		if event.Type != "done" && event.Result != nil {
			return errDialogCutOff
		}
		switch event.Type {
		case "delta":
			if turn.Lines != nil || event.Delta == "" || text.Len()+len(event.Delta) > 8000 {
				return errDialogCutOff
			}
			text.WriteString(event.Delta)
			if strings.Contains(text.String(), token) {
				return errDialogCutOff
			}
		case "step":
			steps++
			if turn.Lines != nil || steps > 64 || !cutjob.DialogKind(event.Kind) {
				return errDialogCutOff
			}
		case "translation":
			if event.Translated != translated+1 || event.Translated > len(turn.Lines) {
				return errDialogCutOff
			}
			translated = event.Translated
		case "error":
			if safeSoundText(event.Error) && len(event.Error) > 0 && len(event.Error) <= 400 {
				return errors.New(event.Error)
			}
			return errDialogCutOff
		case "done":
			if event.Result == nil {
				return errDialogCutOff
			}
			v := event.Result
			if turn.Lines != nil {
				if len(v.Lines) != len(turn.Lines) || v.Reply != "" || len(v.Actions) != 0 {
					return errDialogCutOff
				}
			} else if len(v.Lines) > 0 || (v.Reply != "") == (len(v.Actions) > 0) || len(v.Actions) < steps || utf8.RuneCountInString(v.Reply) > 2000 {
				return errDialogCutOff
			}
			if b, err := json.Marshal(v); err != nil || bytes.Contains(b, []byte(token)) {
				return errDialogCutOff
			}
			if on != nil {
				on(event)
			}
			*out = *v
			return nil
		default:
			return errDialogCutOff
		}
		if on != nil {
			on(event)
		}
	}
	return errDialogCutOff
}
