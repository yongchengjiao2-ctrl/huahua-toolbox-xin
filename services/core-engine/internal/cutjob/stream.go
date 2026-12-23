package cutjob

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
)

// Stream is negotiated per task. A partial record is never a result or a receipt.
const StreamType = "application/x-ndjson"

type streamKey struct{}
type Stream struct {
	w            http.ResponseWriter
	task         string
	steps        []Action
	disconnected bool
}
type record struct {
	Task  string          `json:"taskId"`
	Seq   int             `json:"seq"`
	Step  *Action         `json:"action,omitempty"`
	Final json.RawMessage `json:"final,omitempty"`
	Error string          `json:"error,omitempty"`
}

func NewStream(ctx context.Context, w http.ResponseWriter, task string) (context.Context, *Stream) {
	s := &Stream{w: w, task: task}
	return context.WithValue(ctx, streamKey{}, s), s
}
func Streaming(ctx context.Context) *Stream { s, _ := ctx.Value(streamKey{}).(*Stream); return s }
func (s *Stream) send(r record) {
	if s.disconnected {
		return
	}
	r.Task = s.task
	if err := json.NewEncoder(s.w).Encode(r); err != nil {
		s.disconnected = true
		return
	}
	// A disconnected reader can recover the result using task-result without replaying upstream.
	_ = http.NewResponseController(s.w).Flush()
}
func (s *Stream) Push(a Action) {
	if len(s.steps) == 0 {
		h := s.w.Header()
		h.Set("Content-Type", StreamType)
		h.Set("Cache-Control", "no-store, no-transform")
		h.Set("X-Accel-Buffering", "no")
	}
	s.steps = append(s.steps, a)
	s.send(record{Seq: len(s.steps), Step: &a})
}

// No header is sent until the first complete validated action, preserving legacy JSON errors.
func (s *Stream) End(final any, err error) bool {
	if s == nil || len(s.steps) == 0 {
		return false
	}
	r := record{Seq: len(s.steps) + 1}
	if err == nil {
		r.Final, err = json.Marshal(final)
	}
	if err != nil {
		r.Error = "本轮预览已撤回，请查看任务进度"
	}
	s.send(r)
	return true
}

var ErrStream = errors.New("和模型服务的连接中断了，请看看任务进度")

func (s *Stream) Receive(reader io.Reader) ([]byte, error) {
	scan := bufio.NewScanner(io.LimitReader(reader, 2<<20))
	scan.Buffer(nil, 1<<20)
	for scan.Scan() {
		var r record
		if json.Unmarshal(scan.Bytes(), &r) != nil || r.Task != s.task || r.Error != "" || r.Seq != len(s.steps)+1 {
			return nil, ErrStream
		}
		if r.Step != nil && len(r.Final) == 0 && len(s.steps) < 64 {
			s.Push(*r.Step)
			continue
		}
		var out Output
		if r.Step != nil || len(s.steps) == 0 || json.Unmarshal(r.Final, &out) != nil || out.Task != s.task || out.Result.Feature != "cut.agent" || out.Result.Edit == nil || Hash(out.Result.Edit.Actions) != Hash(s.steps) {
			return nil, ErrStream
		}
		return r.Final, nil
	}
	return nil, ErrStream
}
func IsStream(v string) bool { return strings.TrimSpace(strings.SplitN(v, ";", 2)[0]) == StreamType }
