package cut

import (
	"encoding/json"
	"errors"
	"os"

	"huahua-toolbox/core-engine/internal/cutjob"
)

// 只出现在 Agent 计划里的两种步骤。它们不在 OpTypes 中，外部工具提交的计划用不了。
const (
	opAddMedia = "add_media" // 把已准备好的本机声音登记到草稿
	opExport   = "export"    // 整组执行并保存后再导出
)

func applyAddMedia(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		Media Media `json:"media"`
	}](raw)
	if err != nil {
		return nil, err
	}
	m := a.Media
	if m.ID == "" || m.Kind != "audio" || m.DurationUs <= 0 {
		return nil, errors.New("声音素材无效")
	}
	if _, err := os.Stat(m.Path); err != nil {
		return nil, errors.New("声音文件不存在")
	}
	if p.FindMedia(m.ID) == nil {
		p.Media = append(p.Media, &m)
	}
	return &OpResult{}, nil
}

func planExports(plan *EditPlan) (out []ExportOptions) {
	for _, s := range plan.Steps {
		var o ExportOptions
		if s.Op.Type == opExport && json.Unmarshal(s.Op.Args, &o) == nil {
			out = append(out, o)
		}
	}
	return out
}

func planDigest(steps []*PlanStep) string {
	type part struct {
		Ref string `json:"ref"`
		Op  Op     `json:"op"`
	}
	list := make([]part, len(steps))
	for i, s := range steps {
		list[i] = part{s.Ref, s.Op}
	}
	return cutjob.Hash(list)
}
