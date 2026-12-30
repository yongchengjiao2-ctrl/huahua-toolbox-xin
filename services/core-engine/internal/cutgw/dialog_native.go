package cutgw

import (
	"encoding/json"
	"io"
	"regexp"
	"strings"

	"huahua-toolbox/core-engine/internal/cutjob"
)

const nativeDialogGuide = `
当前是第 2 版对话，以下本机能力已开放。你只决定需要的动作和目标，花花剪辑将在本机分析真实素材。绝不猜测镜头、转写内容或路径。可按顺序组合多种动作，不要遗漏同一句里的其他要求。
main 是主轨片段 ID，rates 是当前播放倍率。以下五种动作必须指定唯一 clipId，或改用 scope:"selected"（已选全部）、scope:"main"（整条主轨）。两者不可同时提供。用户说全部、整片、全片时优先 main。没有明确目标时有选区用 selected，否则用 main。这些字段和 kind 同级。
1. 按镜头变化自动识别、切分、分镜一律用 {"kind":"scenes","scope":"main"}，由本机检测真实切点，不要编造 split 时间。普通指定时间分割仍用 split。
2. 语音转字幕、听写、人声识别、自动字幕用 {"kind":"transcribe","scope":"main","language":"original"}，不可用 caption 猜台词。仅当 translate=true 时，用户要求中文字幕用 language:"zh"，中英双语用 language:"bilingual"。否则始终用 original。
3. 变速用 speed，rate 是最终播放倍率（0.1 到 16）。如选中的两倍速 {"kind":"speed","scope":"selected","rate":2}，恢复原速 rate:1。
4. 自动调色、校色用 grade。美颜、磨皮用 beauty。调色美颜必须给两个动作。均可选 strength 数值 0 到 1，默认不填，0 表示关闭。例 {"actions":[{"kind":"grade","scope":"main"},{"kind":"beauty","scope":"main","strength":0.35}]}。
5. 用户本轮确实要导出时在最后放一个 {"kind":"export","resolution":"1080"}。不需要 clipId 或 scope，默认 resolution:"source"，可用 "480","720","1080","1440","2160"（4K）。只支持整片本地 MP4，请勿传文件名或路径。用户询问、否定、提起以前的导出或字幕台词里提到导出时禁止执行导出。
6. 时间线为空且 bin 含已经导入的视频素材时，用户要求剪片、排片、拼接或制作成片，先返回 {"kind":"assemble","scope":"all"}，按导入顺序组装。若要求去掉重复对白、重复素材或智能选片，改为 scope:"dedupe"，使用本机听写避免重复镜次。后续动作使用 scope:"main"。不能把素材 ID 当片段 ID。
7. 本轮为实时流式对话。编辑时 JSON 的第一个字段写 "summary"，用一至两句简明的中文说明即将如何按要求处理素材，之后再写 "actions"。格式 {"summary":"将按素材顺序排片，随后逐镜调色。","actions":[...]}。用户没有要求导出就绝不导出。不要声称操作已完成，不要展示推理过程。纯问答只写 {"reply":"简短的中文回答"}。
`

func CheckDialogTurn(t cutjob.DialogTurn) error {
	in := t.Input()
	if t.EditVersion != cutjob.DialogV2 {
		return CheckAgentTurn(in)
	}
	if !t.Valid() {
		return ErrAgentTarget
	}
	if t.Lines != nil || t.Tighten {
		return nil
	}
	return checkAgentTarget(readTurn(in), in)
}

var (
	hearRequest = regexp.MustCompile(`(?i)听写|语音转(文字|字幕)|转写|识别.{0,10}(声音|字幕|人声|台词|对白|语音)|自动.{0,5}(生成|添加|上)?字幕|transcrib|speech.to.text`)
	cutRequest  = regexp.MustCompile(`(?i)自动识别(视频)?(镜头|场景)|镜头变化|场景切换|detect.{0,8}(shots|scenes)`)
)

// Keep this parsing path separate from Skill operations and previously issued
// tasks. A server responding to an older client never emits these directives.
func nativeDialogResult(raw string, t cutjob.DialogTurn) (cutjob.DialogResult, bool, error) {
	var empty cutjob.DialogResult
	var obj struct {
		Actions []cutjob.Action `json:"actions"`
	}
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&obj) != nil || len(obj.Actions) == 0 {
		return empty, false, nil
	}
	if d.Decode(new(any)) != io.EOF {
		return empty, true, ErrAgentFormat
	}
	set := map[string]bool{}
	extended := false
	for _, a := range obj.Actions {
		set[a.Kind] = true
		if !cutjob.KnownAction(a.Kind) {
			extended = true
		}
		if a.Kind == "delete" && (!deleteIntent.MatchString(t.Instruction) || negativeDelete.MatchString(t.Instruction)) {
			return empty, true, ErrAgentConflict
		}
		if a.Kind == "export" && !cutjob.AllowsExport(t.Instruction) {
			return empty, true, ErrAgentConflict
		}
	}
	if (sceneRequest.MatchString(t.Instruction) || cutRequest.MatchString(t.Instruction)) && set["split"] && !set["scenes"] {
		return empty, true, ErrAgentConflict
	}
	if hearRequest.MatchString(t.Instruction) && set["caption"] && !set["transcribe"] {
		return empty, true, ErrAgentConflict
	}
	if t.Tighten && !set["tighten"] {
		return empty, true, ErrAgentConflict
	}
	if !extended {
		return empty, false, nil
	}
	d = json.NewDecoder(strings.NewReader(raw))
	if !checkAgentKeys(d, 0, true) {
		return empty, true, ErrAgentFormat
	}
	if err := actionIssue(t.ValidateActions(obj.Actions)); err != nil {
		return empty, true, err
	}
	return cutjob.DialogResult{Actions: obj.Actions}, true, nil
}
