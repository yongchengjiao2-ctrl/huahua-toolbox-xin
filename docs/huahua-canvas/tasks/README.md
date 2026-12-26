# 花花画布 · 子窗口通用规则（每张任务卡都适用）

1. 先读 `docs/huahua-canvas/PLAN.md` 和自己的任务卡 `docs/huahua-canvas/tasks/HC-XX.md`。
2. 从 `origin/claude/huahua-canvas` 拉出，在任务卡指定的分支 `claude/hc-XX-<简名>` 上开发，只推这条分支。不要推 `main` 和 `claude/huahua-canvas`。
3. 只改任务卡"可以改"里列出的目录；"不要碰"的一律不动。
4. 用户能看到的名字一律叫"花花画布"；代码内部名 `yingce-*`（目录、接口路径、环境变量）保持不变，它们是已有的对接约定。
5. 上游源码：`https://github.com/ddcat-ai/open-ai-canvas`，固定在提交 `85e2cb91300eb8aa5bdeb808bf5633bc7999afbd`。许可证 MITNC-1.1：必须保留 `LICENSE`、`NOTICE` 原文。
6. 提交信息用中文，说清楚改了什么。每个可工作的阶段就提交并推送，不要攒到最后。
7. 交付时写报告 `docs/huahua-canvas/reports/HC-XX.md`：做了什么、跑了哪些命令、结果原样贴出、截图路径、没做完或做不到的事（写原因，不许略过）。
8. 本机是 Linux 容器，没有 Windows 和 .NET 运行环境：Windows 产物用 Go 交叉编译（`GOOS=windows`）；.NET 只要求代码能通过阅读审查，不要求在本机编译。
9. 做完后用 `send_message` 给总控会话 `session_01W2kuWgxR5vy7o7uE9emRdL` 发一条消息：`HC-XX 完成，分支 <分支名>，提交 <hash>，报告 <路径>`；做不下去也要发消息说明卡在哪里。
10. 不得自行同步影策上游的新版本（不更新 `claude/upstream-open-ai-canvas`，不把上游新代码合进来）。同步需要用户本人同意，由总控执行。
11. 画布前端编译产物（`apps/workspace-ui/public/yingce-canvas/`、`apps/workspace-web/yingce-canvas/`）和工具箱前端产物（`apps/workspace-web/` 其余部分）一律不提交，以免和其他子窗口冲突；由总控在每批合并后统一重建提交。本地测试照常构建。
