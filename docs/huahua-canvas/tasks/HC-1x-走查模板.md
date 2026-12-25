# 第 3 批 · 功能对齐走查（HC-10 ～ HC-17 通用）

分支：`claude/hc-XX-<简名>`（从 `claude/huahua-canvas` 拉出。HC-10/15/16 在第 2 批进行中提前开工：与积分、素材、团队相关的现象先记"待第 2 批"，交付前合并最新集成分支再复核一遍）

## 做什么
1. 在 Linux 上起整套：编出 `yingce-engine`（`services/yingce-engine/build-huahua.sh`），起 `core-engine --mode local`，前端用 `apps/workspace-ui` 预览，进入「花花画布」。模型调用用 core-engine 的演练/模拟网关（不需要真实上游 Key）。
2. 对照上游同功能（上游源码 `claude/upstream-open-ai-canvas` 分支可原样跑起来作对照：上游 `web` + `backend`，见上游 AGENTS.md 本地开发），把本模块**每一个用户能点的功能**列成清单，逐项在花花画布里操作，记录"正常 / 有问题 / 花花环境下按设计隐藏"。
3. 有问题的就修：优先修花花对接层；必须改上游代码时改动最小，并在报告列出文件。
4. 每项功能一张截图（花花画布），关键页面与上游并排对照图。
5. 能写自动化的写 Playwright 脚本放 `apps/huahua-canvas-ui/e2e/huahua/HC-XX-*.spec.ts`，可重复运行。

## 可以改
`apps/huahua-canvas-ui/`、`services/yingce-engine/`、`services/core-engine/`（只 yingce 相关）、报告。各走查任务改同一文件时，以总控的合并顺序为准，交付前先合并最新 `claude/huahua-canvas`。

## 验收
- 功能清单 100% 有结论；"有问题"的全部修掉或写明为什么做不到。
- 前端构建、单测、新 e2e 通过。
