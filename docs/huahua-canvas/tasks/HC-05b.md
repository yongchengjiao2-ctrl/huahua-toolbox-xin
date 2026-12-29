# HC-05b · 集成分支复验与工具箱前端产物更新

分支：`claude/hc-05b-integration-verify`（从 `claude/huahua-canvas` 拉出）

## 做什么
1. 重新构建 `apps/workspace-ui`，用产物更新入库的 `apps/workspace-web/`（先读 `packaging/build-installer*.{ps1,sh}` 与 `apps/workspace-ui` 的构建配置，确认产物如何落到 `apps/workspace-web`，照原方式生成；不要动 `apps/workspace-web/yingce-canvas/`，那是画布前端产物，由 `apps/huahua-canvas-ui/scripts/publish-to-toolbox.sh` 负责）。确认新产物里「花花画布」不再是"敬请期待"。
2. 在集成分支（已含 HC-02/03/04/05/07）上用 `scripts/huahua-canvas-e2e.cjs` 完整复跑端到端，`scripts/huahua-canvas-proc-check.sh` 复跑进程收尾检查；全部结果和截图写进报告。失败的定位到哪个任务的改动，能在本任务范围内修的就修，不能的写明。
3. `services/core-engine` 跑 `go test ./...`，失败集合与 HC-07 报告里的基线对比（只允许相同）。

## 可以改
`apps/workspace-web/`（除 `yingce-canvas/`）、`scripts/`、报告；确需修复的小问题可改 `apps/workspace-ui/src/modules/canvas/`、`services/core-engine/cmd/core-engine/yingce_*`，在报告逐条列出。

## 验收
端到端全部通过；进程检查通过；core-engine 无新增失败；workspace-web 产物已更新。
