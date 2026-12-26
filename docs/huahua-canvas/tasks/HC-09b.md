# HC-09b · 第 2 批复验与产物重建

分支：`claude/hc-09b-batch2-verify`（从 `claude/huahua-canvas` 拉出；第 2 批 HC-06/07/08/09 已全部合并）

## 做什么
1. **重建产物并提交**（本任务是 README 第 11 条说的"总控统一重建"）：`apps/huahua-canvas-ui/scripts/publish-to-toolbox.sh` 更新 `apps/workspace-ui/public/yingce-canvas/`、`apps/workspace-web/yingce-canvas/`；再按 HC-05b 的方式重建 `apps/workspace-web/` 其余部分。
2. **HC-08 跟进**（`apps/workspace-ui` 的「资产与 Skill 库」）：认识 `video` 类型素材（卡片显示视频封面/可预览，不再是坏图）；画布存回素材后工具箱页面自动刷新（监听画布发出的消息或轮询，选简单可靠的）。
3. **全量复跑**：`scripts/huahua-canvas-e2e.cjs`、`scripts/huahua-canvas-hc09-e2e.cjs`、HC-06 的积分端到端脚本、`apps/huahua-canvas-ui/e2e/hc08-assets-e2e.cjs`、`scripts/huahua-canvas-proc-check.sh`；`services/yingce-engine/test-huahua.sh`；core-engine `go test ./...` 与 49 个基线失败对比；`apps/huahua-canvas-ui` 的 typecheck/build/单测。全部结果写进报告。
4. 失败的定位到具体任务改动，能在本任务范围内修就修，不能的写明。

## 可以改
`apps/workspace-ui/`、`apps/workspace-web/`、`scripts/`、报告；小修复可改 `apps/huahua-canvas-ui/`、`services/core-engine/cmd/core-engine/yingce_*`（逐条列出）。

## 验收
所有脚本通过；无新增失败；产物已提交；HC-08 两条跟进完成并截图。
