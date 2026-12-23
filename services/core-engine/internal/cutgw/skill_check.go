package cutgw

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutjob"
)

// draftNotice is returned by every save, so no console can mistake a stored
// draft for a release.
func draftNotice(feature string) string {
	if issue := catalog.PublishIssue(feature); issue != "" {
		return "已保存草稿。" + issue
	}
	return "已保存草稿，还没发布，剪辑端仍是旧版"
}

type SkillCheck struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Level  string `json:"level"` // ok | warn | fail
	Detail string `json:"detail"`
}

// checkSkill inspects one saved Skill of any feature. It never contacts a
// provider. The caller holds channelMu.
func (g *Gateway) checkSkill(d channelFile, set *editSkillSet, id string) ([]SkillCheck, error) {
	i := slices.IndexFunc(set.Skills, func(v editSkill) bool { return v.ID == id })
	if i < 0 {
		return nil, errors.New("没有找到这个 Skill，请刷新")
	}
	v := set.Skills[i]
	out := []SkillCheck{}
	add := func(key, label, level, detail string) { out = append(out, SkillCheck{key, label, level, detail}) }

	chain, err := set.preview(id)
	if err != nil {
		add("refs", "引用规则", "fail", err.Error())
		chain = []editSkill{v}
	} else if off := slices.IndexFunc(chain, func(s editSkill) bool { return !s.Enabled }); off >= 0 {
		add("refs", "引用规则", "fail", "「"+chain[off].Name+"」已停用")
	} else {
		add("refs", "引用规则", "ok", fmt.Sprintf("共 %d 段正文，全部启用", len(chain)))
	}

	var open, unused []string
	total := 0
	text := ""
	for _, s := range chain {
		total += len([]rune(s.Prompt))
		text += s.Prompt + "\n"
		for _, m := range placeholder.FindAllStringSubmatch(s.Prompt, -1) {
			if !slices.Contains(open, m[1]) {
				open = append(open, m[1])
			}
		}
	}
	raw := ""
	for _, s := range set.all() {
		if slices.ContainsFunc(chain, func(c editSkill) bool { return c.ID == s.ID }) {
			raw += s.Prompt
		}
	}
	for k := range v.Variables {
		if !strings.Contains(raw, "{{"+k+"}}") {
			unused = append(unused, k)
		}
	}
	slices.Sort(unused)
	switch {
	case len(open) > 0:
		add("variables", "变量", "fail", "没有填值："+strings.Join(open, "、"))
	case len(unused) > 0:
		add("variables", "变量", "warn", "正文没有用到："+strings.Join(unused, "、"))
	case len(v.Variables) == 0:
		add("variables", "变量", "ok", "没有使用变量")
	default:
		add("variables", "变量", "ok", fmt.Sprintf("%d 个变量都有值", len(v.Variables)))
	}

	own := len([]rune(v.Prompt))
	switch {
	case strings.TrimSpace(v.Prompt) == "":
		add("length", "长度", "fail", "正文是空的")
	case own > 8000:
		add("length", "长度", "fail", fmt.Sprintf("正文 %d 字，最多 8000 字", own))
	default:
		add("length", "长度", "ok", fmt.Sprintf("正文 %d 字，连同引用规则共 %d 字，上限 8000 字", own, total))
	}

	if v.FeatureID == agentFeature {
		granted := cutjob.EffectiveTools(v.Tools)
		var missing []string
		for _, t := range cutjob.Tools() {
			if strings.Contains(text, t.Name) && !slices.Contains(granted, t.Name) {
				missing = append(missing, t.Label)
			}
		}
		switch bad := cutjob.UnknownTools(v.Tools); {
		case len(bad) > 0:
			add("tools", "工具", "fail", "没有这些工具："+strings.Join(bad, "、"))
		case len(missing) > 0:
			add("tools", "工具", "warn", "正文提到但没有勾选，执行时用不了："+strings.Join(missing, "、"))
		case len(v.Tools) == 0:
			add("tools", "工具", "warn", "没有设置工具，按旧版的 10 种剪辑动作处理")
		default:
			add("tools", "工具", "ok", fmt.Sprintf("已勾选 %d 个：%s", len(granted), cutjob.ToolLabels(granted)))
		}
	}

	if v.FeatureID == agentFeature && slices.Contains(cutjob.EffectiveTools(v.Tools), "get_transcript") {
		n := d.workflowIndex(v.FeatureID, v.ID)
		if n >= 0 && slices.ContainsFunc(d.Workflows[n].activeSteps(), func(s WorkflowStep) bool { return s.FeatureID == "cut.asr" }) {
			// The material length is reported by the client. Only a price per
			// minute makes a longer one cost more.
			if v.Pricing != nil && v.Pricing.Unit == "call" {
				add("speech", "识别台词", "warn", "已选识别服务，但这个 Skill 按次收费。用户没装本机识别时，识别按素材时长花钱，素材越长你付得越多，建议改用按分钟收费")
			} else {
				detail := "用户电脑上本机识别，免费。没有安装时才用你选的识别服务"
				if v.Pricing != nil && v.Pricing.Unit == "minute" && v.Pricing.Basis == "output" {
					detail += "。识别按素材时长花钱，这个 Skill 按时间线时长收费，素材比成片长出来的部分由你承担"
				}
				add("speech", "识别台词", "ok", detail)
			}
		} else {
			add("speech", "识别台词", "ok", "用户电脑上本机识别，免费。用户第一次用时会提示下载，只下载一次")
		}
	}

	if v.FeatureID == agentFeature && slices.Contains(cutjob.EffectiveTools(v.Tools), cutjob.ToolMakeSound) {
		n := d.workflowIndex(v.FeatureID, v.ID)
		if n >= 0 && slices.ContainsFunc(d.Workflows[n].activeSteps(), func(s WorkflowStep) bool { return s.FeatureID == "cut.sfx.text" }) {
			add("sound", "生成音效", "ok", "已选音效模型。用户的音效库里没有合适的才会生成，总时长不超过收费的时长，费用由你承担")
		} else {
			add("sound", "生成音效", "warn", "没配音效模型：只用用户自己的音效库，缺的音效会列在计划里")
		}
	}

	level, detail := g.checkModel(d, set, v)
	add("model", "模型", level, detail)
	if err := v.Pricing.Validate(); err != nil {
		add("price", "价格", "fail", err.Error())
	} else if v.Pricing == nil {
		add("price", "价格", "warn", "没有单独定价，按所绑服务的单价收费")
	} else {
		add("price", "价格", "ok", "已定价")
	}
	if issue := catalog.PublishIssue(v.FeatureID); issue != "" {
		add("publish", "发布", "fail", issue)
	}
	return out, nil
}

func (g *Gateway) checkModel(d channelFile, set *editSkillSet, v editSkill) (level, detail string) {
	n := d.workflowIndex(v.FeatureID, v.ID)
	if n < 0 {
		return "fail", "还没有选模型。没有对话模型不能发布"
	}
	flow := d.Workflows[n]
	g.store.mu.RLock()
	defer g.store.mu.RUnlock()
	if err := flow.validate(g, d, set); err != nil {
		return "fail", err.Error()
	}
	var models []string
	for _, step := range flow.activeSteps() {
		for _, t := range []*StepTarget{&step.Primary, step.Backup} {
			if t == nil {
				continue
			}
			// Opens the sealed credential locally to prove it exists. The key
			// itself is discarded.
			if _, _, err := g.stepTarget(d, step, *t, true); err != nil {
				return "fail", t.Model + "：" + err.Error()
			}
			name := t.Model
			for _, c := range d.Items {
				for _, m := range c.Models {
					if "channel:"+c.ID == t.AccountID && m.ID == t.Model && m.DisplayName != "" {
						name = m.DisplayName
					}
				}
			}
			if !slices.Contains(models, name) {
				models = append(models, name)
			}
		}
	}
	detail = "已绑定 " + strings.Join(models, "、") + "，地址和密钥齐全"
	if v.FeatureID == agentFeature {
		tested, weak := true, ""
		for _, step := range flow.activeSteps() {
			for _, t := range []*StepTarget{&step.Primary, step.Backup} {
				if t == nil || step.FeatureID != agentFeature {
					continue
				}
				channel := strings.TrimPrefix(t.AccountID, "channel:")
				p, ok := d.probeOf(channel, t.Model)
				tested = tested && ok && p.Vision.Known && p.Vision.OK && p.Tools.Known
				if ok && p.Tools.Known && !p.Tools.OK {
					weak = "。模型不支持工具调用，会改用文字方式下达剪辑步骤，建议换成支持工具调用的"
				}
			}
		}
		if tested {
			if weak != "" {
				return "warn", detail + "，测过能看图" + weak
			}
			return "ok", detail + "，测过能看图、能调用工具"
		}
		return "warn", detail + "。还没有测过能不能看图、能不能调用工具，请到「渠道、模型与成本」点模型旁边的「测试」"
	}
	return "ok", detail
}
