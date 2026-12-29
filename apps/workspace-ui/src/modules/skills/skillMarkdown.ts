import type { SkillItem } from "./types";

/** 服务端对没有权限的账号隐藏「云端核心」技能的提示词，用这段固定开头的文字代替。 */
const PROTECTED_PREFIX = "[云端核心受控";

export const PROTECTED_SKILL_NOTICE = "这个技能的核心提示词受保护，没有带进画布，只带了用途、说明和步骤";

export function isProtectedSkill(skill: SkillItem): boolean {
  return (
    (skill.promptTemplate || "").startsWith(PROTECTED_PREFIX) ||
    (skill.canvasNodes || []).some((node) => (node.prompt || "").startsWith(PROTECTED_PREFIX))
  );
}

/** 技能正文，给网页版 AI 复制和花花画布助手用。隐藏的提示词不写进去。 */
export function skillToMarkdown(skill: SkillItem): string {
  const lines: string[] = [`# ${skill.name}`, ""];
  if (skill.purpose) lines.push("## 适用场景与目标", skill.purpose, "");
  if (skill.usageGuide) lines.push("## 使用说明与执行规范", skill.usageGuide, "");
  if (skill.sopSteps && skill.sopSteps.length > 0) {
    lines.push("## 标准执行步骤 (SOP)");
    skill.sopSteps.forEach((st, idx) => {
      lines.push(`${st.stepNo || idx + 1}. **${st.title}**${st.role ? ` (${st.role})` : ""}`);
      if (st.inputSpec) lines.push(`   - 输入：${st.inputSpec}`);
      if (st.actionDetail) lines.push(`   - 动作：${st.actionDetail}`);
      if (st.outputSpec) lines.push(`   - 输出：${st.outputSpec}`);
      if (st.qualityGate) lines.push(`   - 验收：${st.qualityGate}`);
    });
    lines.push("");
  }
  if (skill.promptTemplate && !skill.promptTemplate.startsWith(PROTECTED_PREFIX)) {
    lines.push("## 核心系统提示词", skill.promptTemplate, "");
  }
  const nodes = (skill.canvasNodes || []).filter((node) => node.prompt && !node.prompt.startsWith(PROTECTED_PREFIX));
  if (nodes.length > 0) {
    lines.push("## 画布节点模板");
    nodes.forEach((node, idx) => lines.push(`${idx + 1}. **${node.title || node.kind}**（${node.kind}）：${node.prompt}`));
  }
  return lines.join("\n").trim();
}
