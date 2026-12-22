# 花花 UI 重构 · 任务表

2026-12-22 立项。用户已确认[重构方案](方案.md)。

本目录是唯一的任务来源。每个任务卡都写明了目标、范围、交付物和验收标准。

## 分工与流程

- **总控会话**负责三件事：派发任务、审核交付、合并到集成分支。总控不直接写业务代码。
- **执行会话**负责实施：
  - 一次只做一张任务卡。
  - 做完后推送到自己的任务分支，并写一份交付报告 `docs/ui-refactor/reports/UI-xx.md`。
  - 报告写好后停下，等待审核。
- **审核**由总控完成：拉取任务分支，构建，运行测试，截图对照效果图，逐条核对验收标准。
  - 通过：合并进集成分支。
  - 不通过：退回，并写明原因。
- **集成分支**是 `claude/dreamy-rubin-0re0hf`，以 main 6.9.21 为基线。**不推送 main，不发版，不部署。**

## 硬性约束（所有任务）

1. 只改界面层，包括 `packages/huahua-ui`、`apps/huahua-cut-ui` 和 `apps/webmaster-admin-ui`。
   - **不改** Go 计费、账本、接口语义和数据格式。
   - 确实缺字段或接口时，先在报告里写明，等待审核同意。
2. 视觉以 `mockups/` 下的效果图为准（`cut.png`、`admin.png`、`orders.png`，源码在同目录的 html）。
   - 设计令牌见 `mockups/hh.css`。
   - 所有颜色、圆角、间距都从令牌取值，**禁止**硬写粉紫渐变。
3. 全屏最多两个花花金主按钮：顶栏「导出」，加当前面板里唯一的提交操作。其余确认按钮用 secondary（见 REVIEW 裁定）。状态色统一：绿＝成功 / 已到账，黄＝待处理，红＝失败 / 退款，蓝＝信息。
4. **不用躺着的花花造型。** 以下图片禁止使用：huahua-wave、huahua-head、hero、sleepy、stardust-cat 系列，以及摇尾巴 GIF。品牌位用「花」字标。
5. 不出现「—」「价格待定」「暂无方案」这类占位文字。不可用的功能要写明原因，并给出下一步操作（开通、联系站长、去后台发布）。
6. 已有功能、快捷键、MCP 和接口调用一个都不能少。
   - 现有测试必须全部通过：
     - `apps/huahua-cut-ui/scripts/*.test.mjs`
     - `npm run build`
     - `go test ./...`（`services/core-engine`）
   - 浏览器脚本因选择器变化而失败时，只能更新选择器，不能改断言的含义。
7. 页面在 1440、925、390 px 三种宽度下，主区都不能有横向溢出。
8. 不提交密钥、生产数据、`node_modules`、`dist`。

## 本地运行（已在云端容器实测）

```bash
cd services/core-engine && go build -o /tmp/hh/core-engine ./cmd/core-engine && go build -o /tmp/hh/cut-engine ./cmd/cut-engine
```

后台（server 模式，带测试站长）：

```bash
HUAHUA_ADMIN_USER=siteadmin HUAHUA_ADMIN_PASSWORD='Admin@2026x' /tmp/hh/core-engine --mode server --addr 127.0.0.1:18661 --data-dir /tmp/hh/data --web-dir apps/workspace-web --website-dir apps/website --admin-dir apps/webmaster-admin --plugins-dir plugins
```

打开 `http://127.0.0.1:18661/admin/`，用 siteadmin / Admin@2026x 登录。

花花剪辑：

```bash
cd apps/huahua-cut-ui && npm ci && npx vite build && /tmp/hh/cut-engine --data /tmp/hh/cut --ui $PWD/dist
```

- 打开界面时要带令牌：`http://127.0.0.1:18688/?token=<令牌>`。令牌在 `/tmp/hh/cut/engine.json` 里。
- 登录云端：`POST /api/cut/cloud/login`，请求体 `{"url":"http://127.0.0.1:18661","username":"siteadmin","password":"Admin@2026x"}`。登录后积分和计费面板会显示真实数据。
- 测试素材可以用 ffmpeg 从 `apps/workspace-web/yingce-canvas/short-drama-styles/*.jpg` 生成短片。导入接口是 `POST /api/cut/projects/{id}/media`。
- 网络代理会拦截 `huahua-toolbox.duckdns.org`，属于正常现象，用本机后台代替。

截图统一用 Playwright（已预装），viewport 1600×1000。

## 任务卡

| 编号 | 任务 | 依赖 | 任务分支 | 状态 |
|---|---|---|---|---|
| [UI-01](tasks/UI-01.md) | 共享设计系统 `packages/huahua-ui` | — | `claude/ui-01-design-system` | ✅ 已合入 |
| [UI-02](tasks/UI-02.md) | 花花剪辑外壳：顶栏、布局、停靠面板、时间线、首页 | UI-01 | `claude/ui-02-cut-shell` | ✅ 已合入 |
| [UI-03](tasks/UI-03.md) | 花花剪辑 AI：声音设计、对话、粗剪、AI 工具、就地充值 | UI-02 | `claude/ui-03-cut-ai` | ✅ 已合入 |
| [UI-07a](tasks/UI-07a.md) | 花花剪辑浏览器脚本回归修复 | UI-03 | `claude/ui-07a-cut-browser-tests` | ✅ 已合入 |
| [UI-03b](tasks/UI-03b.md) | 花花剪辑就地充值：代理接口和购买流程 | UI-03 | `claude/ui-03b-cut-recharge` | ✅ 已合入 |
| [UI-04](tasks/UI-04.md) | 后台新框架：导航、全局搜索、总览、用户与会员 | UI-01 | `claude/ui-04-admin-shell` | ✅ 已合入 |
| [UI-05](tasks/UI-05.md) | 后台财务：订单、账本、价格中心、收款渠道、收费上线检查 | UI-04 | `claude/ui-05-admin-billing` | ✅ 已合入 |
| [UI-06](tasks/UI-06.md) | 后台其余页面迁移，新后台成为 `/admin/` 默认入口 | UI-04 | `claude/ui-06-admin-rest` | ✅ 已合入 |
| UI-07 | 总控全量回归：六个收费场景、三种宽度、截图对比 | 全部 | 集成分支 | 总控执行 |

[审核记录](REVIEW.md)
