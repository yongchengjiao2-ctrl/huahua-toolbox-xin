package cutgw

import (
	"encoding/json"
	"io"
	"strings"
	"unicode/utf8"

	"huahua-toolbox/core-engine/internal/cutjob"
)

// Both dialog paths use exactly the same action vocabulary and validator.
// A question or clarification is a text reply, never an executable plan.
func DialogMessages(turn cutjob.DialogTurn) (system, input string) {
	system = agentGuide + `
每个动作必须是对象，用字段 "kind" 表示动作名。严禁把 kind 写成 type、action、op 或 name。所有参数与 kind 同级，不要用 args、params、target 包裹。音量值必须是数值倍率，不是百分数字符串。
例如，在示例片段 ex1 上设置音量 65% 应返回 {"actions":[{"kind":"volume","clipId":"ex1","volume":0.65}]}。在 1 秒添加 2 秒字幕示例 {"actions":[{"kind":"caption","atUs":1000000,"durationUs":2000000,"text":"示例"}]}。本轮只能使用用户提供的实际 ID、时间和内容，不得照抄示例。
对话模式补充规则：playheadUs 是播放头时间。volumes 是按片段 ID 给出的当前音量，1 等于 100%，相对调整按当前值计算。context 只是同一草稿近期对话的背景，用于理解“再、刚才、继续”，绝不重复之前的动作，只执行当前 instruction。以最新 clips 和 selected 为准。当用户只是在提问、打招呼或需要进一步说明时，改为仅返回 {"reply":"简短中文回答或澄清问题"}，不要包含 actions，不得声称已执行。其余编辑指令必须只返回 actions 或约定的空动作原因。用户可在本机预览确认后应用。`
	raw, _ := json.Marshal(turn)
	return system, string(raw)
}

func ParseDialogResult(raw string, turn cutjob.DialogTurn) (cutjob.DialogResult, error) {
	var empty cutjob.DialogResult
	raw = strings.TrimSpace(raw)
	if !turn.Valid() || len(raw) > 65536 || !utf8.ValidString(raw) {
		return empty, ErrAgentFormat
	}
	if strings.HasPrefix(raw, "```") && strings.HasSuffix(raw, "```") {
		if first, rest, ok := strings.Cut(raw, "\n"); ok && (strings.EqualFold(strings.TrimSpace(first), "```json") || strings.TrimSpace(first) == "```") {
			raw = strings.TrimSpace(strings.TrimSuffix(rest, "```"))
		}
	}
	var answer struct {
		Reply string `json:"reply"`
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&answer) == nil && dec.Decode(new(any)) == io.EOF && strings.TrimSpace(answer.Reply) != "" {
		if utf8.RuneCountInString(answer.Reply) > 2000 || !singleReply(raw) {
			return empty, ErrAgentFormat
		}
		return cutjob.DialogResult{Reply: strings.TrimSpace(answer.Reply)}, nil
	}
	edit, err := agentEdit(raw, "edit_timeline", turn.Input(), "", "")
	if err != nil {
		if AgentCode(err) == "" {
			err = ErrAgentFormat
		}
		return empty, err
	}
	return cutjob.DialogResult{Actions: edit.Actions}, nil
}

func singleReply(s string) bool {
	d := json.NewDecoder(strings.NewReader(s))
	start, _ := d.Token()
	key, _ := d.Token()
	_, err := d.Token()
	return start == json.Delim('{') && key == "reply" && err == nil && !d.More()
}
