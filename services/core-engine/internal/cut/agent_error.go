package cut

import "net/http"

// Keep the desktop independent of gateway code. Only stable codes select a
// message; never render provider output or diagnostics in the conversation.
type agentError struct {
	code    string
	status  int
	message string
}

func (e *agentError) Error() string { return e.message }

func agentFailure(code string) *agentError {
	e := &agentError{code: code, status: http.StatusBadGateway}
	switch code {
	case "agent_invalid_stream":
		e.message = "模型的回复中途断了，草稿没有改动"
	case "agent_empty_body":
		e.message = "模型没有给出内容，草稿没有改动"
	case "agent_invalid_tool":
		e.message = "模型用了这个 Skill 没有的工具，草稿没有改动"
	case "agent_invalid_response":
		e.message = "模型给的步骤不完整，草稿没有改动。可以重试，多次不行请站长换一个模型"
	case "agent_no_action":
		e.status = http.StatusUnprocessableEntity
		e.message = "未生成可执行动作，请说明要修改的片段、时间或字幕内容"
	case "agent_invalid_action":
		e.status = http.StatusUnprocessableEntity
		e.message = "改片动作与当前时间线或本轮指令不符，请检查片段、位置和时长"
	case "agent_shots_required":
		e.status = http.StatusUnprocessableEntity
		e.message = "按镜头分割需要本机分析视频，请使用智能分割或指定分割时间"
	case "agent_audio_required":
		e.status = http.StatusUnprocessableEntity
		e.message = "当前工程没有独立音频素材。请用本机音效库添加背景音乐或音效，或先导入音频。"
	case "agent_local_audio":
		e.status = http.StatusUnprocessableEntity
		e.message = "本地音效库只能在本机使用。请返回对话，用本机免费预览添加音乐或音效。"
	case "agent_target_required":
		e.status = http.StatusUnprocessableEntity
		e.message = "无法确定要修改的片段或素材。请选中目标片段，或指明轨道和片段位置。"
	case "agent_time_range":
		e.status = http.StatusUnprocessableEntity
		e.message = "操作时间超出片段或素材范围。请检查起止时间和时长，分割点须落在片段内部。"
	case "agent_unsupported":
		e.status = http.StatusUnprocessableEntity
		e.message = "当前不支持该操作。请尝试裁短、分割、移动、删除、字幕、音量、转场，或用本机添加音乐和音效。"
	case "agent_tool_denied":
		e.status = http.StatusUnprocessableEntity
		e.message = "所选 Skill 没有开放这项操作。请换一个 Skill，或联系站长开放。"
	case "agent_instruction_conflict":
		e.status = http.StatusUnprocessableEntity
		e.message = "返回的动作与本轮指令冲突。请拆分指令，逐项预览后再应用。"
	case "agent_action_limit":
		e.status = http.StatusUnprocessableEntity
		e.message = "一次最多处理 64 个动作，请减少操作数量或分批提交。"
	default:
		return nil
	}
	return e
}
