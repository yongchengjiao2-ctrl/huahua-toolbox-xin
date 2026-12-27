# HC-17b · 第 3 批复验（产物重建 + 全量回归）

分支：`claude/hc-17b-batch3-verify`（从最新 `claude/huahua-canvas` 拉出）。做法参照 `HC-09b.md` 与 `reports/HC-09b.md`。本任务允许提交编译产物。

## 要做的事
1. 重建并提交三份前端产物中仓库已跟踪的部分：画布前端、工具箱前端（workspace-web）、站长后台（若其产物按仓库约定不入库，则只构建验证，不提交，并在报告写明打包脚本会不会自动构建）。
2. 用重建后的产物、全新数据目录，依次跑全部端到端：主流程、HC-06、HC-08、HC-09、HC-09b，以及 `e2e/huahua/` 的 HC-10～HC-17。失败要查清原因并修复，不能只靠重跑通过；偶发失败要说明根因。
3. 全量单测与基线逐个对比：core-engine（与基线 49 个对比）、引擎 `test-huahua.sh`（Go 1.25；先在 `agent-runtime/pi` 执行 `npm ci`；含 internal/app 全量）、`bun test`（基线 17 fail + 1 error）。只允许存量失败。
4. 补测 HC-16 的 A6：短剧剧情段 →"世界引擎"打开。
5. 全局搜用户可见的"影策""出彩"文案（画布前端、引擎返回的提示、导出文件名、短剧导出包名），改为花花画布；内部标识、来源署名、LICENSE/NOTICE 不动。core-engine 的文案由 HC-20 处理，不要改。
6. 安全回归：普通用户、伪造 hh_role / hh_uid 访问 `/admin/*`、`/internal/*` 全部被拒；网址导入访问本机或内网被拒；伪造 `X-Huahua-Acting-User` 无效。
7. 与 HC-20、HC-21 并行，避免改 `yingce_canvas_sidecar.go`、`teams_gateway_routes.go`；确需修改时改动最小并在报告说明。

## 验收
以上 7 项在报告 `docs/huahua-canvas/reports/HC-17b.md` 中逐条有结论和原始输出；没有验证的如实写明。
