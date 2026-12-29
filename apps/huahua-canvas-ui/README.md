# 花花画布前端（apps/huahua-canvas-ui）

上游 Open AI Canvas `web/`（提交 `85e2cb91`，v1.9.2）改品牌后的源码，部署在花花工具箱的 `/yingce-canvas/` 下。
许可证见 `third_party/open-ai-canvas/LICENSE`、`NOTICE`（构建产物里也会带上这两份原文）。

## 安装与构建

上游用 bun（`bun.lock`），本目录照用 bun；没有 bun 时 npm 也能装（按 `package.json` 解析版本，不保证与 `bun.lock` 完全一致）。

```sh
cd apps/huahua-canvas-ui
bun install --frozen-lockfile      # 或：npm install
bun run typecheck                  # tsc --noEmit
bun run build                      # tsc --noEmit && vite build，产物在 dist/
npx vite preview --port 4173       # 本地预览：http://127.0.0.1:4173/yingce-canvas/
```

发布到工具箱（构建并替换 `apps/workspace-ui/public/yingce-canvas/`、`apps/workspace-web/yingce-canvas/`）：

```sh
apps/huahua-canvas-ui/scripts/publish-to-toolbox.sh            # 构建 + 自检 + 替换
apps/huahua-canvas-ui/scripts/publish-to-toolbox.sh --skip-build
```

## 部署约定

| 项 | 值 | 说明 |
| --- | --- | --- |
| 页面前缀 | `/yingce-canvas/` | vite `base`；路由 `basename` 同步。可用环境变量 `HUAHUA_CANVAS_BASE` 改 |
| 接口前缀 | `/yingce-canvas/api` | core-engine 反代到引擎 `/api` 并注入 `X-Huahua-*` 头；可用 `VITE_CANVAS_BACKEND_URL` 改 |
| 开发代理 | `VITE_API_PROXY_TARGET`（默认 `http://127.0.0.1:8080`） | `vite dev` 时 `/yingce-canvas/api/*` 转发到该地址的 `/api/*` |
| 进入参数 | `?embedded=1` / `standaloneCanvas=1` / `roomId` / `hh_token` / `hh_uid` / `hh_uname` / `hh_disp` / `hh_role` | 见 `src/huahua/sso.ts` |
| 发给宿主的消息 | `huahua:open-standalone-canvas`、`huahua:open-recharge`、`huahua:request-login` | 见 `src/huahua/host-bridge.ts` |

## 花花的改动放在哪里

为了以后合并上游更新时冲突最少，花花的改动尽量集中在新文件里：

- `src/huahua/`：品牌常量、单点登录与进入方式、宿主消息、功能开关兜底、外观与主题默认值、i18n 覆盖、关于与开源许可页、画布顶栏的「常用模型」「独立大窗」、全局样式覆盖；
- `src/themes/huahua/`：「花花」主题包（默认皮肤）；
- `build/huahua-deploy.ts`：给写死的 public 根路径补 `/yingce-canvas` 前缀、把源码里的「影策」换成「花花画布」、随产物输出 LICENSE/NOTICE、补上上游仓库根目录才有的文件；
- `public/brand/`、favicon、`site.webmanifest`：花花剪辑的小猫。

对上游原文件的改动只是挂钩子（一两行），清单见 `docs/huahua-canvas/reports/HC-04.md`。
