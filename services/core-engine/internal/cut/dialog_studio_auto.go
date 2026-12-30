package cut

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"huahua-toolbox/core-engine/internal/cutjob"
)

var (
	studioFilmType = regexp.MustCompile(`^片型(?:短剧|剧情片|口播访谈|旅行记录|产品展示|其他)$`)
	studioAuto     = regexp.MustCompile(`^(?:这些|视频|影片|素材|这个文件|当前|整条|主轨|整段|所有|的|一下|一键|自动|进行|智能)*(?:自动剪辑|智能剪辑|一键剪辑|自动精剪|智能精剪|自动剪片|自动改片|剪辑|剪片|粗剪|精剪|剪一下|剪好)(?:一下|好|这个|该|这段|这条|整个|全部|所有|文件夹|文件|里|里面|的|视频|影片|片子|素材|内容|片段|短剧|时间线|成片|主轨|一遍|下)*$`)
	studioAssemble = regexp.MustCompile(`^(?:按|按照|导入|素材|当前|视频|先后|的|顺序|自动|智能|进行|主轨|在|所有|已|里|到|上|这个|文件夹|文件)*(?:排片|排列|排好|放上时间线|排到时间线|拼接|拼起来|拼在一起|拼接成片|放到主轨|放入主轨|合成一条视频)(?:视频|素材|主轨|时间线|成片|一遍|一下)*$`)
	studioDedupe   = regexp.MustCompile(`^(?:并|自动|把|将|帮我|为我|请|跳过|去除|去掉|移除|删除|排除|忽略)*(?:重复对白|对白重复|相同对白|对白相同)(?:的|视频|素材|镜头|片段|部分|跳过|去掉|删除)*$`)
	studioTight    = regexp.MustCompile(`^(?:主轨|里|视频|镜头|所选|清理|移除|把|帮我|将|剪掉|去掉|删掉|去除|精简|删除|去|无用|没用|多余|空白|重复|不好|的|所有|部分|片段|停顿|停留|黑场|黑屏|静音|空镜|冷场|为我|给我|和|切掉|加快|加速|节奏|需要|要|快速|快|更快|一点|提速|紧凑|再|些|点|一下|快剪|利落|一些|拖沓|无效|冗余|太长|内容)*$`)
)

// Auto-editing is a conservative rough cut. Inspect the actual source
// files locally; never invent an edit for footage that cannot be read.
func (e *Engine) studioAutoEdit(ctx context.Context, d *dialogDraft, t cutjob.DialogTurn, s *studioCommand, a studioEdit, stage func(string)) error {
	main := d.p.MainTrack()
	if main == nil || main.Locked {
		return errors.New("请先解锁视频主轨")
	}
	if len(main.Clips) == 0 {
		if a.kind == "tighten" || len(t.Bin) == 0 {
			return errors.New("请先导入要剪辑的视频，或选中主轨画面")
		}
		stage("正在按素材导入顺序排片")
		if err := e.dialogAssembly(ctx, d, t, s.dedupe, stage); err != nil {
			return err
		}
		d.notes = append(d.notes, fmt.Sprintf("已按导入顺序安排 %d 段视频，原文件保留。", len(main.Clips)))
		if a.kind == "assemble" {
			return nil
		}
	} else if a.kind == "assemble" {
		return errors.New("主轨已有画面。请说「自动剪辑视频」精简现有片段，或在新工程中按导入顺序排片")
	} else if s.dedupe {
		return errors.New("按对白跳过重复素材用于空时间线排片。当前主轨可使用「自动剪辑视频」检查重复画面和停顿")
	}
	if s.all {
		t.Selected = nil
	}
	if len(t.Selected) > 0 {
		for _, id := range t.Selected {
			tr, _, c := d.p.FindClip(id)
			if tr != main || c == nil || c.Kind != "video" {
				return errors.New("自动剪辑请只选择主轨视频，或取消选择后处理整条主轨")
			}
		}
	}
	t.Main = dialogMain(d.p)
	linked := main.AutoJoin && s.pacing != "保留原节奏"
	if linked {
		if err := d.add(mustOp("set_track", map[string]any{"trackId": main.ID, "linkage": false}), "暂时固定主轨，避免多次合拢"); err != nil {
			return err
		}
	}
	if !main.FreeOnly && !main.Free && s.pacing != "保留原节奏" {
		return errors.New("请关闭主轨联动再试")
	}
	if s.genre != "" {
		d.notes = append(d.notes, fmt.Sprintf("按%s方案预览，%s，%s。", s.genre, s.sceneMode, s.pacing))
	}
	if s.pacing != "保留原节奏" {
		d.pacing = s.pacing
		if err := e.tightenRange(ctx, d, t, stage); err != nil {
			return err
		}
	} else {
		d.notes = append(d.notes, "保留时长与原片段顺序，不删镜头或缩短停顿。")
	}
	if linked {
		if err := d.add(mustOp("set_track", map[string]any{"trackId": main.ID, "linkage": true}), "恢复主轨联动"); err != nil {
			return err
		}
		for i, text := range d.notes {
			d.notes[i] = strings.ReplaceAll(text, "主轨联动保持关闭。", "已恢复主轨联动。")
		}
	}
	if a.kind == "auto" && s.sceneMode != "保留原分镜" && !slices.ContainsFunc(s.edits, func(v studioEdit) bool { return v.kind == "scenes" }) {
		t.Main = dialogMain(d.p)
		var ids []string
		for _, c := range main.Clips {
			if c.Kind == "video" && (len(t.Selected) == 0 || slices.Contains(t.Selected, c.ID)) {
				ids = append(ids, c.ID)
			}
		}
		if len(ids) == 0 {
			return errors.New("选区内没有可继续剪辑的视频")
		}
		stage("正在核对精简后的镜头切点")
		t.Selected = ids
		_, _, err := e.extendDialog(ctx, soundSession{}, d, t, []cutjob.Action{{Kind: "scenes", Scope: "selected"}}, stage)
		if err != nil {
			return err
		}
	}
	return nil
}
