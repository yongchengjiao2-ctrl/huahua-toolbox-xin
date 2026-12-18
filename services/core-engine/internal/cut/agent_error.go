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
		e.message = "对话响应流不完整或格式无效，未应用修改"
	case "agent_empty_body":
		e.message = "对话接口返回空正文，未生成改片动作"
	case "agent_invalid_tool":
		e.message = "对话接口返回多个或不支持的工具调用，未应用修改"
	case "agent_invalid_response":
		e.message = "模型未返回完整的改片动作，请检查对话接口的结构化输出配置"
	case "agent_no_action":
		e.status = http.StatusUnprocessableEntity
		e.message = "未生成可执行动作，请说明要修改的片段、时间或字幕内容"
	case "agent_invalid_action":
		e.status = http.StatusUnprocessableEntity
		e.message = "改片动作与当前时间线或本轮指令不符，请检查片段、位置和时长"
	case "agent_shots_required":
		e.status = http.StatusUnprocessableEntity
		e.message = "按镜头分割需要本机分析视频，请使用智能分割或指定分割时间"
	default:
		return nil
	}
	return e
}
