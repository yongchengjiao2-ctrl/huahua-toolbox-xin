package cut

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"huahua-toolbox/core-engine/internal/cutjob"
)

// Compile the plan on a detached working copy. Newly inserted and split clips
// get different IDs when replayed, so refer to the operation that made them.
type dialogDraft struct {
	hardwareExport bool
	cleanSpeech    bool
	// 一键成片：站长关掉了音乐或音效，filmSound 不要加
	skipMusic, skipSFX bool
	pacing         string
	p              *Project
	steps          []*PlanStep
	refs           map[string]string
	splits         map[string][]string
	notes          []string
}

func (d *dialogDraft) add(op Op, label string) error {
	if len(d.steps) >= 512 {
		return errors.New("这次操作超过 512 步，请缩小选区后分批处理")
	}
	result, err := Apply(d.p, op)
	if err != nil {
		return err
	}
	if result != nil && op.Type == "retime_main" && result.Info != "" {
		d.notes = append(d.notes, result.Info)
	}
	idx := len(d.steps)
	for id, ref := range d.refs {
		if !bytes.Contains(op.Args, []byte(id)) {
			continue
		}
		// Batch operations (detach, delete, compound) also target the right
		// halves of shots created earlier in this proposal.
		if bytes.Contains(op.Args, []byte(`"clipIds":`)) {
			op.Args = bytes.ReplaceAll(op.Args, []byte(`"`+id+`"`), []byte(`"`+ref+`"`))
		}
		for _, field := range []string{"clipId", "linkedTo"} {
			old := []byte(`"` + field + `":"` + id + `"`)
			op.Args = bytes.ReplaceAll(op.Args, old, []byte(`"`+field+`":"`+ref+`"`))
		}
	}
	st := &PlanStep{Label: label, Op: op}
	// layoutPlan derives dependencies from read/write footprints and refs.
	// Independent shots can fly in parallel. Export remains the last barrier.
	if op.Type == opExport {
		for i := range idx {
			st.DependsOn = append(st.DependsOn, i)
		}
	}
	if result != nil && (op.Type == "add_clip" || op.Type == "split_clip" || op.Type == opFilm && len(result.ClipIDs) > 0 && !bytes.Contains(op.Args, []byte(`"clipIds":`))) {
		st.Ref = fmt.Sprintf("dlg%d", idx)
		if op.Type == "split_clip" && len(result.ClipIDs) == 2 {
			if d.splits == nil {
				d.splits = make(map[string][]string)
			}
			left, right := result.ClipIDs[0], result.ClipIDs[1]
			d.splits[left] = append(d.splits[left], right)
		}
		for i, id := range result.ClipIDs {
			if op.Type == "split_clip" && i == 0 {
				continue
			}
			d.refs[id] = fmt.Sprintf("$%s#%d", st.Ref, i)
		}
	}
	d.steps = append(d.steps, st)
	return nil
}

var wantPreview = regexp.MustCompile(`(?i)(先|仅|只|要|需要|给我|让我|想)(看|给|要|一份|一下|一个|出|看下|看个|看一眼|个){0,3}(预览|计划|方案|确认|过目)|等我|确认后|别(直接)?(改|动|执行|写入|应用)|不(要|用|先|必|许|可以|能|可)?(直接|自动)?(改|动|执行|写入|应用)|preview|don.t apply|do not (apply|edit)|ask (me )?first`)
var keepPositions = regexp.MustCompile(`(?i)留空|空隙|空白|空位|间隙|间隔|留白|保留.{0,7}(位置|起点|时间)|不动|不变|不要动|位置.{0,6}不|起点.{0,6}不|不能改变|不要联动|关闭联动|keep.{0,10}(gap|position)|without moving`)
var joinGaps = regexp.MustCompile(`(?i)(不留|不要保留|去掉|消除|关闭|消掉|移除|填补|补齐|合并).{0,3}(间隙|空隙|空白|空位|空档|空当)|首尾相接|自动合拢|向前补齐|波纹删除|ripple|close.{0,4}gap`)

// A real gap is a property of the main track. Expose the change in the
// preview and the same undo record, never temporarily change the live UI.
func (d *dialogDraft) precise(a cutjob.Action, c *Clip, t *Track, command string) error {
	if !t.Main {
		return nil
	}
	if t.FreeOnly {
		return nil
	}
	if t.Free {
		if a.Kind == "speed" && joinGaps.MatchString(command) {
			d.notes = append(d.notes, "本次开启主轨联动以合拢空隙，撤销会一起恢复。")
			return d.add(mustOp("set_track", map[string]any{"trackId": t.ID, "free": false}), "开启主轨联动，变速后首尾相接")
		}
		return nil
	}
	gap := keepPositions.MatchString(command) && !joinGaps.MatchString(command)
	switch a.Kind {
	case "move":
		gap = a.At != c.StartUs
	case "delete":
		gap = !joinGaps.MatchString(command)
	case "speed":
		gap = gap && a.Rate != nil && *a.Rate != c.Speed
	case "trim":
	default:
		return nil
	}
	if !gap {
		return nil
	}
	if t.Locked {
		return errors.New("请先解锁主轨")
	}
	d.notes = append(d.notes, "本次关闭主轨联动以保留指定位置，撤销会一起恢复。")
	return d.add(mustOp("set_track", map[string]any{"trackId": t.ID, "free": true}), "关闭主轨联动，保留片段位置")
}

func dialogMain(p *Project) []string {
	var ids []string
	if main := p.MainTrack(); main != nil {
		for _, c := range main.Clips {
			ids = append(ids, c.ID)
		}
	}
	return ids
}

func (d *dialogDraft) classic(a cutjob.Action, command string) error {
	p := d.p
	t, _, c := p.FindClip(a.ClipID)
	if a.ClipID != "" {
		if c == nil || t == nil {
			return errors.New("指定的片段已不在时间线上")
		}
		if t.Locked {
			return errors.New("目标轨道已锁定，请解锁后重试")
		}
		if err := d.precise(a, c, t, command); err != nil {
			return err
		}
	}
	ops, err := dialogOps(p, cutjob.Edit{Actions: []cutjob.Action{a}})
	if err != nil {
		return err
	}
	label := dialogStep(p, a)
	op := ops[0]
	if a.Kind == "delete" && !t.FreeOnly && joinGaps.MatchString(command) {
		label = "删除 " + secs(c.StartUs) + " 处的片段并合拢"
		op = mustOp("delete_clips", map[string]any{"clipIds": []string{a.ClipID}, "ripple": true})
	}
	if a.Kind == "trim" && t.magnetic() {
		label += "，主轨后续片段自动衔接"
	}
	if a.Kind == "move" && t.Main && overlaps(t, a.At, c.DurationUs, c.ID) {
		return errors.New("目标位置与主轨其他片段重叠，请指定空闲位置或先移开其他片段")
	}
	if err = d.add(op, label); err != nil {
		return err
	}
	if a.Kind == "move" && c.StartUs != a.At || a.Kind == "trim" && c.EndUs() != a.At {
		return errors.New("片段边界无法准确落在指定时间，请检查相邻片段与素材范围")
	}
	return nil
}

func (e *Engine) planDialog(ctx context.Context, login soundSession, p *Project, t cutjob.DialogTurn, actions []cutjob.Action, stage func(string)) ([]*PlanStep, string, error) {
	d := &dialogDraft{p: cloneProject(p), refs: map[string]string{}}
	return e.extendDialog(ctx, login, d, t, actions, stage)
}

func (e *Engine) extendDialog(ctx context.Context, login soundSession, d *dialogDraft, t cutjob.DialogTurn, actions []cutjob.Action, stage func(string)) ([]*PlanStep, string, error) {
	// Transcription maps words onto the final timing, regardless of which order
	// the model listed the effects in. Export is always last.
	ordered := slices.Clone(actions)
	rank := func(kind string) int {
		switch kind {
		case "scenes":
			return 1
		case "grade", "beauty":
			return 2
		case "transcribe":
			return 3
		case "export":
			return 4
		}
		return 0
	}
	slices.SortStableFunc(ordered, func(a, b cutjob.Action) int { return rank(a.Kind) - rank(b.Kind) })
	for _, a := range ordered {
		if err := ctx.Err(); err != nil {
			return nil, "", err
		}
		var err error
		switch a.Kind {
		case "tighten":
			err = e.dialogTighten(ctx, d, t, stage)
		case "assemble":
			err = e.dialogAssembly(ctx, d, t, a.Scope == "dedupe", stage)
		case "export":
			if !e.FFmpeg.Available || e.Export == nil {
				return nil, "", errors.New("无法导出，请先检查本机 FFmpeg 组件")
			}
			if d.p.DurationUs() <= 0 || !cutjob.AllowsExport(t.Instruction) {
				return nil, "", errors.New("请确认时间线不为空，并明确说明要导出成片")
			}
			o := ExportOptions{Resolution: firstNonEmpty(a.Resolution, "source"), Format: "mp4", Quality: "high", Codec: "h264", HW: d.hardwareExport}
			size := dialogResolution(o.Resolution)
			label := "导出 " + size + " MP4 到本机导出目录"
			if o.HW {
				label = "硬件加速" + label
				d.notes = append(d.notes, "优先用显卡编码，硬件不支持时自动改用软件。分辨率和帧率跟随工程。")
			}
			if len(d.steps) == 0 {
				d.notes = append(d.notes, "确认后加入导出队列，不会覆盖同名文件。")
			} else {
				d.notes = append(d.notes, "仅应用会保留时间线改动，不生成文件。")
			}
			err = d.add(mustOp(opExport, o), label)
		case "scenes", "transcribe", "speed", "grade", "beauty":
			ids := t.Targets(a, dialogMain(d.p), func(id string) string {
				_, _, c := d.p.FindClip(id)
				if c != nil {
					return c.Kind
				}
				return ""
			})
			// A selected shot can become several pieces in the same plan. Keep
			// subsequent processing on the entire original selection, including
			// the right sides created by scene detection, without broadening it.
			if a.Scope != "main" && (a.Kind == "transcribe" || a.Kind == "grade" || a.Kind == "beauty") {
				ids = d.withSplits(ids)
			}
			if len(ids) == 0 {
				return nil, "", errors.New("找不到适用片段，请先选中要处理的素材")
			}
			for _, id := range ids {
				tr, _, _ := d.p.FindClip(id)
				if tr == nil || tr.Locked {
					return nil, "", errors.New("目标片段所在轨道已锁定，请解锁后再处理")
				}
			}
			// Apply the same atomic timing rules to model-generated speeds as
			// to local commands. Never turn on persistent linkage implicitly.
			if main := d.p.MainTrack(); a.Kind == "speed" && main != nil && (main.FreeOnly || main.AutoJoin) {
				if a.Rate == nil {
					return nil, "", errors.New("缺少播放倍率")
				}
				timing := studioCommand{closeGaps: joinGaps.MatchString(t.Instruction)}
				timing.keepGaps = !timing.closeGaps && keepPositions.MatchString(t.Instruction)
				err = timing.applyControl(ctx, d, t, studioEdit{kind: "speed", target: "speed", label: fmt.Sprintf("改为 %g 倍速", *a.Rate), args: map[string]any{"speed": *a.Rate}}, ids)
				break
			}
			switch a.Kind {
			case "scenes":
				stage("正在本机检测真实镜头切点")
				clips := editableVideos(d.p, ids)
				if len(clips) == 0 {
					return nil, "", errors.New("没有可检测的视频片段")
				}
				var steps []*PlanStep
				steps, err = e.sceneSteps(ctx, d.p, clips, clipInput{}, func(v float64) { stage(fmt.Sprintf("本机镜头检测 %.0f%%", v*100)) }, true)
				if err != nil {
					break
				}
				if len(steps) == 0 {
					d.notes = append(d.notes, "未发现新的镜头切点。")
					break
				}
				d.notes = append(d.notes, fmt.Sprintf("检测到 %d 个镜头切点。", len(steps)))
				for _, st := range dialogueSteps(d.p, clips, steps) {
					if err = d.add(st.Op, st.Label); err != nil {
						break
					}
				}
			case "transcribe":
				err = e.dialogCaptions(ctx, d, login, ids, a.Language, stage)
			default:
				for i, id := range ids {
					tr, _, c := d.p.FindClip(id)
					if err = d.precise(a, c, tr, t.Instruction); err != nil {
						break
					}
					patch := map[string]any{}
					label := secs(c.StartUs) + " 处"
					switch a.Kind {
					case "speed":
						patch["speed"] = *a.Rate
						label += fmt.Sprintf("改为 %g 倍速", *a.Rate)
						if tr.magnetic() {
							label += "，后续主轨片段自动衔接"
						}
					case "beauty":
						level := 0.38
						if a.Strength != nil {
							level = *a.Strength
						}
						patch["grade"] = map[string]any{"beauty": level}
						label += fmt.Sprintf("肤色区域柔肤 %.0f%%", 100*level)
					case "grade":
						level := 0.74
						if a.Strength != nil {
							level = *a.Strength
						}
						stage(fmt.Sprintf("正在本机测量亮度与色彩 %d/%d", i+1, len(ids)))
						var values map[string]float64
						values, err = e.dialogGrade(ctx, d.p, c, level)
						if err != nil {
							return nil, "", err
						}
						patch["grade"] = values
						label += fmt.Sprintf("自动调色，曝光 %+.0f、对比 %+.0f、饱和 %+.0f", 100*values["exposure"], 100*values["contrast"], 100*values["saturation"])
					}
					if err = d.add(mustOp("set_clip", map[string]any{"clipId": id, "patch": patch}), label); err != nil {
						break
					}
					if a.Kind == "speed" && !tr.magnetic() && overlaps(tr, c.StartUs, c.DurationUs, id) {
						return nil, "", errors.New("变速后会与其他片段重叠，请先预留时间，或明确指定所选片段首尾相接")
					}
				}
			}
		default:
			err = d.classic(a, t.Instruction)
		}
		if err != nil {
			return nil, "", err
		}
	}
	return d.steps, strings.Join(d.notes, " "), nil
}

func (d *dialogDraft) withSplits(ids []string) []string {
	if len(d.splits) == 0 {
		return ids
	}
	wanted := make(map[string]bool)
	var include func(string)
	include = func(id string) {
		if wanted[id] {
			return
		}
		wanted[id] = true
		for _, right := range d.splits[id] {
			include(right)
		}
	}
	for _, id := range ids {
		include(id)
	}
	var out []string
	for _, t := range d.p.Tracks {
		for _, c := range t.Clips {
			if wanted[c.ID] {
				out = append(out, c.ID)
			}
		}
	}
	return out
}
