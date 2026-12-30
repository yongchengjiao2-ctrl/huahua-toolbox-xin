package cutgw

import (
	"errors"
	"huahua-toolbox/core-engine/internal/cutjob"
	"regexp"
	"slices"
	"strings"
)

var (
	ErrAgentAudio       = errors.New("当前工程没有独立音频素材。请用本机音效库添加背景音乐或音效，或先导入音频。")
	ErrAgentLibrary     = errors.New("本地音效库只能在本机使用。请返回对话，用本机免费预览添加音乐或音效。")
	ErrAgentTarget      = errors.New("无法确定要修改的片段或素材。请选中目标片段，或指明轨道和片段位置。")
	ErrAgentTime        = errors.New("操作时间超出片段或素材范围。请检查起止时间和时长，分割点须落在片段内部。")
	ErrAgentUnsupported = errors.New("当前不支持该操作。请尝试裁短、分割、移动、删除、字幕、音量、转场，或用本机添加音乐和音效。")
	ErrAgentTools       = errors.New("所选 Skill 没有开放这项操作。请换一个 Skill，或联系站长开放。")
	ErrAgentConflict    = errors.New("返回的动作与本轮指令冲突。请拆分指令，逐项预览后再应用。")
	ErrAgentLimit       = errors.New("一次最多处理 64 个动作，请减少操作数量或分批提交。")
)

// AgentCode is an allowlist shared by the HTTP, SSE and task-progress paths.
// Only sentinel errors may contribute text to a public response.
func AgentCode(err error) string {
	switch err {
	case ErrAgentAudio:
		return "agent_audio_required"
	case ErrAgentLibrary:
		return "agent_local_audio"
	case ErrAgentTarget:
		return "agent_target_required"
	case ErrAgentTime:
		return "agent_time_range"
	case ErrAgentUnsupported:
		return "agent_unsupported"
	case ErrAgentTools:
		return "agent_tool_denied"
	case ErrAgentConflict:
		return "agent_instruction_conflict"
	case ErrAgentLimit:
		return "agent_action_limit"
	case ErrAgentEmpty:
		return "agent_no_action"
	case ErrAgentAction:
		return "agent_invalid_action"
	case ErrAgentScenes:
		return "agent_shots_required"
	case ErrAgentFormat:
		return "agent_invalid_response"
	case ErrAgentStream:
		return "agent_invalid_stream"
	case ErrAgentTool:
		return "agent_invalid_tool"
	case ErrAgentBody:
		return "agent_empty_body"
	case ErrAgentVision:
		return "agent_no_vision"
	case ErrAgentNoTools:
		return "agent_no_tools"
	case ErrAgentRefused:
		return "agent_model_refused"
	case ErrAgentContext:
		return "agent_context_long"
	case ErrAgentPictures:
		return "agent_pictures"
	case ErrAgentUpdate:
		return "agent_update_required"
	}
	return ""
}

var (
	audioAdd        = regexp.MustCompile(`(?i)(添加|增加|新增|插入|加上|放入|配上|铺上|加|来|配|放).{0,30}(音乐|音效|配乐|背景音|bgm|sfx)`)
	audioLibrary    = regexp.MustCompile(`(?i)(本地|本机).{0,12}(库|音乐|音效|配乐|bgm|sfx)|(音效|音乐|音频|配乐)库`)
	importedAudio   = regexp.MustCompile(`(已导入|已添加|已选中|选中的|现有|已有|项目中|工程中|素材中|素材里)`)
	targetReference = regexp.MustCompile(`(当前选中|选中片段|选中的|所选|选区内)`)
)

// The server has no local library access. Do not infer an audio asset from
// a video soundtrack, a past conversation or a caption mentioning music.
func checkAgentTarget(t agentTurn, in cutjob.Input) error {
	command := strings.Join(strings.Fields(t.Instruction), "")
	if audioAdd.MatchString(command) && !strings.Contains(command, "字幕") && !strings.Contains(command, "文字") && !strings.Contains(command, "音量") {
		if audioLibrary.MatchString(command) {
			return ErrAgentLibrary
		}
		if !in.HasAudioSource() {
			return ErrAgentAudio
		}
		if !importedAudio.MatchString(command) && !slices.ContainsFunc(in.Sources, func(m cutjob.Source) bool {
			return m.Kind == "audio" && m.ID != "" && strings.Contains(command, m.ID)
		}) {
			return ErrAgentLibrary
		}
	}
	// Older clients send only plain text, without selection metadata.
	if t.Instruction != in.Script && len(t.Selected) == 0 && targetReference.MatchString(command) {
		return ErrAgentTarget
	}
	for _, id := range t.Selected {
		if id == "" || !slices.ContainsFunc(in.Clips, func(c cutjob.Clip) bool { return c.ID == id }) {
			return ErrAgentTarget
		}
	}
	return nil
}

func agentActionError(actions []cutjob.Action, in cutjob.Input) error {
	return actionIssue(cutjob.ValidateActions(actions, in))
}

func actionIssue(issue cutjob.ActionIssue) error {
	switch issue {
	case cutjob.ActionOK:
		return nil
	case cutjob.ActionTooMany:
		return ErrAgentLimit
	case cutjob.ActionAudio:
		return ErrAgentAudio
	case cutjob.ActionTarget:
		return ErrAgentTarget
	case cutjob.ActionTime:
		return ErrAgentTime
	case cutjob.ActionUnsupported:
		return ErrAgentUnsupported
	default:
		return ErrAgentAction
	}
}
