import test from "node:test";
import assert from "node:assert/strict";
import { isProtectedSkill, skillToMarkdown } from "../src/modules/skills/skillMarkdown.ts";

const base = { id: "s1", name: "分镜技能", kind: "skill", category: "分镜剧本", downloads: 0, importsCount: 0, likes: 0 };

test("技能正文带上说明、步骤、提示词和画布节点模板", () => {
  const md = skillToMarkdown({
    ...base,
    purpose: "拆分镜",
    usageGuide: "先读剧本",
    sopSteps: [{ stepNo: 1, title: "读剧本", role: "编剧", inputSpec: "剧本", actionDetail: "通读", outputSpec: "梗概", qualityGate: "无遗漏" }],
    promptTemplate: "你是分镜师",
    canvasNodes: [{ id: "n1", kind: "image", title: "首帧", prompt: "夜景" }, { id: "n2", kind: "video", title: "空节点" }],
  });
  for (const part of ["# 分镜技能", "拆分镜", "先读剧本", "1. **读剧本** (编剧)", "验收：无遗漏", "你是分镜师", "**首帧**（image）：夜景"]) assert.ok(md.includes(part), part);
  assert.ok(!md.includes("空节点"));
});

test("受保护的提示词不写进正文，并能识别出来", () => {
  const skill = { ...base, purpose: "用途", promptTemplate: "[云端核心受控资产：已隐藏本地明文提示词]", canvasNodes: [{ id: "n", kind: "image", title: "节点", prompt: "[云端核心受控节点：仅限受控运行]" }] };
  assert.equal(isProtectedSkill(skill), true);
  assert.ok(!skillToMarkdown(skill).includes("云端核心受控"));
  assert.equal(isProtectedSkill({ ...base, promptTemplate: "普通" }), false);
});
