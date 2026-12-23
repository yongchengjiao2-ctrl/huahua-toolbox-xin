package cutjob

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"regexp"
	"slices"
	"unicode/utf8"
)

// The multi-turn agent. The desktop executes tools locally and reports typed
// results; the server owns the system prompt, the instruction, the model and
// every tool definition. There is no field through which a client could
// replace any of those, and no limit on the number of turns or pictures.

type AgentImage struct {
	MIME string `json:"mime"`
	Data []byte `json:"data"`
}

// AgentCall is one tool call of the model. A call with a Problem must not be
// executed: "denied" is outside the frozen whitelist, "incomplete" was cut off.
type AgentCall struct {
	ID      string          `json:"id"`
	Name    string          `json:"name"`
	Args    json.RawMessage `json:"args"`
	Problem string          `json:"problem,omitempty"`
}

const (
	CallDenied     = "denied"
	CallIncomplete = "incomplete"
	// NoteUnsubmitted asks the server to remind the model of its open draft.
	NoteUnsubmitted = "unsubmitted"
)

type AgentResult struct {
	Call   string       `json:"callId"`
	Text   string       `json:"text"`
	Images []AgentImage `json:"images,omitempty"`
}

type AgentRound struct {
	Text    string        `json:"text,omitempty"`
	Calls   []AgentCall   `json:"calls,omitempty"`
	Results []AgentResult `json:"results,omitempty"`
	Note    string        `json:"note,omitempty"`
}

type AgentRequest struct {
	Task string `json:"taskId"`
	// Seq starts at 1. Repeating a finished one returns the stored answer.
	Seq   int   `json:"seq"`
	Input Input `json:"input"`
	// Tools names what this client can execute. It can only narrow the grant.
	Tools []string `json:"tools"`
	// Overview is a first look at the material, sent before the model asks.
	Overview *AgentResult `json:"overview,omitempty"`
	// Earlier summarizes rounds which no longer fit the model's context.
	Earlier string       `json:"earlier,omitempty"`
	Rounds  []AgentRound `json:"rounds,omitempty"`
}

type AgentUsage struct {
	Prompt     int64 `json:"promptTokens,omitempty"`
	Completion int64 `json:"completionTokens,omitempty"`
}

// AgentTurn is one stored answer of the model.
type AgentTurn struct {
	Task  string      `json:"taskId"`
	Seq   int         `json:"seq"`
	Text  string      `json:"text,omitempty"`
	Calls []AgentCall `json:"calls,omitempty"`
	// Tools is the effective whitelist of the task.
	Tools []string   `json:"tools"`
	Usage AgentUsage `json:"usage"`
}

// Submitted returns the id of an executable submit_plan call.
func (t AgentTurn) Submitted() string {
	for _, c := range t.Calls {
		if c.Name == ToolSubmitPlan && c.Problem == "" {
			return c.ID
		}
	}
	return ""
}

// AgentDelta is progress for the user interface. It never contains arguments.
type AgentDelta struct {
	Text string `json:"text,omitempty"`
	Tool string `json:"tool,omitempty"`
}

// AgentRecord is one NDJSON line of the agent-turn response.
type AgentRecord struct {
	Ping  bool        `json:"ping,omitempty"`
	Delta *AgentDelta `json:"delta,omitempty"`
	Final *AgentTurn  `json:"final,omitempty"`
	Error string      `json:"error,omitempty"`
	Code  string      `json:"code,omitempty"`
}

// AgentPlan reports that the submitted draft was staged and waits for the
// user. Digest identifies the exact steps that will later be acknowledged.
type AgentPlan struct {
	Task   string `json:"taskId"`
	Seq    int    `json:"seq"`
	Digest string `json:"digest"`
}

type AgentSpeech struct {
	Task  string `json:"taskId"`
	Audio []byte `json:"audio"`
}
type AgentTranscript struct {
	Task     string    `json:"taskId"`
	Text     string    `json:"text"`
	Segments []Segment `json:"segments,omitempty"`
}

// AgentSound asks for one sound effect of a confirmed task.
type AgentSound struct {
	Task     string `json:"taskId"`
	Text     string `json:"text"`
	Duration int64  `json:"durationUs"`
}
type AgentSoundFile struct {
	Task  string `json:"taskId"`
	Audio []byte `json:"audio"`
}

// AgentCancelReasons are the only explanations a client may attach.
var AgentCancelReasons = map[string]string{
	"no_plan":   "没有排出计划",
	"failed":    "计划没有完整执行",
	"stopped":   "用户停止了执行",
	"stale":     "时间线已变化，计划作废",
	"discarded": "用户放弃了计划",
}

var (
	ErrAgentRequest = errors.New("Agent 请求格式无效")
	callID          = regexp.MustCompile(`^c[0-9]{1,9}_[0-9]{1,3}$`)
	callName        = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

const (
	agentImageBytes = 6 << 20
	agentTextBytes  = 1 << 20
)

// Valid checks the shape only. The binding to a confirmed task and to stored
// answers is verified by the server afterwards.
func (r AgentRequest) Valid() bool {
	if r.Task == "" || r.Seq < 1 || len(r.Tools) == 0 || len(UnknownTools(r.Tools)) > 0 || len(r.Input.Frames)+len(r.Input.Audio)+len(r.Input.SoundVideo) > 0 {
		return false
	}
	if (r.Seq == 1) != (len(r.Rounds) == 0 && r.Earlier == "") || !agentText(r.Earlier) {
		return false
	}
	if r.Overview != nil && !r.Overview.valid() {
		return false
	}
	for _, round := range r.Rounds {
		if !agentText(round.Text) || len(round.Calls) != len(round.Results) || round.Note != "" && round.Note != NoteUnsubmitted {
			return false
		}
		if len(round.Calls) == 0 && round.Note == "" {
			return false
		}
		for i, c := range round.Calls {
			if !callID.MatchString(c.ID) || !callName.MatchString(c.Name) || round.Results[i].Call != c.ID || !round.Results[i].valid() {
				return false
			}
			var args map[string]any
			if len(c.Args) > agentTextBytes || json.Unmarshal(c.Args, &args) != nil || args == nil {
				return false
			}
		}
	}
	return true
}

func agentText(s string) bool { return len(s) <= agentTextBytes && utf8.ValidString(s) }

func (r AgentResult) valid() bool {
	return agentText(r.Text) && !slices.ContainsFunc(r.Images, func(v AgentImage) bool { return !v.valid() })
}

func (v AgentImage) valid() bool {
	if len(v.Data) == 0 || len(v.Data) > agentImageBytes {
		return false
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(v.Data))
	return err == nil && "image/"+format == v.MIME && cfg.Width <= 4096 && cfg.Height <= 4096
}

// Images counts the pictures of one request, for the attempt record.
func (r AgentRequest) Images() (n int) {
	if r.Overview != nil {
		n = len(r.Overview.Images)
	}
	for _, round := range r.Rounds {
		for _, v := range round.Results {
			n += len(v.Images)
		}
	}
	return n
}

// AgentGrant intersects the frozen whitelist with the abilities of a client.
func AgentGrant(whitelist, client []string) []string {
	return slices.DeleteFunc(slices.Clone(whitelist), func(name string) bool { return !slices.Contains(client, name) })
}
