# 花花画布现状排查（2026-12）

分支：`claude/huahua-canvas-research`（基于 `claude/v698-overhaul`）

## 一、结构：其实有两套画布

| | A. 正在使用的「影策画布」 | B. 自研「花花画布工作台」 |
|---|---|---|
| 前端 | `apps/workspace-ui/public/yingce-canvas/`（第三方预编译包，v1.3.23，无源码） | `apps/workspace-ui/src/modules/canvas/workbench/*` 等，约 1 万行 React |
| 后端 | `tools/yingce-engine/yingce-engine(.exe)` 独立进程（无源码），由 core-engine 在 `/yingce-canvas/api/*` 反向代理 | core-engine 自带 `/api/v1/yingce/studio/*`、`/api/v1/collab/*` |
| 入口 | 侧栏「花花画布」→ `CollabCanvas` → `EmbeddedYingceCanvasHost` 内嵌 iframe | **没有入口**：`HuahuaCanvasStudio` 没被任何地方引用 |

结论：用户看到的是 A；B 基本是写了没接上的代码。

## 二、发现的问题

### 1. 画布引擎缺失时，整个画布不能用（最严重）
- A 的全部接口（画布列表、项目、模型目录、存储用量、插件状态、Agent 等）都要靠 `yingce-engine` 进程。没有它，每个接口都返回 **503 「花花画布本地引擎组件 (yingce-engine) 未就绪」**，页面只剩“画布列表读取失败”。
- 仓库里**没有** `yingce-engine` 的源码，也没有 Linux 版二进制。release 工作流每次都从上一个 Release 的绿色版 zip 里把 `yingce-engine.exe` 拷过来。
- 云端服务器（`deploy/server/Dockerfile`）**没有打包** Linux 版 `yingce-engine`。所以网页端 / 云端模式下花花画布必然 503。
- 风险：一旦某次 Release 漏了这个 exe，后面所有版本都会一起丢失，而且无法从源码重新构建。

### 2. 前后端接口对不上（已在本分支修复）
- 前端调用 `POST /api/v1/assets/{id}/import-to-canvas`、`POST /api/v1/skills/{id}/import-to-canvas`，后端没有这两个路由（404「接口路径不存在」）。
- 后端实际是 `POST /api/v1/assets/import-canvas`（`{assetId, targetRoomId}`）和 `POST /api/v1/skills/import-canvas`（`{skillId, targetRoomId}`），字段名也不同（前端传的是 `roomId`）。
- 已改为调用正确的接口和字段，并用本地引擎实测两条都返回成功。（注：这段代码在 B 里，目前没有入口。）

### 3. 看板娘素材 404（已在本分支修复）
- 画布前端包里写死请求根路径 `/doll/avatar.json`、`/doll/mascot-idle.webp`，实际文件在 `/yingce-canvas/doll/`。
- 已在 core-engine 增加 `/doll/*` 别名，实测 200。

### 4. 身份显示不对
- 引擎未就绪时，画布左下角显示“本机创作者 (管理员) @local-admin”，而不是当前登录的花花账号。

### 5. 界面不统一
- A 的界面大部分是英文（Create / Assets / Canvas / Short dramas / TOOLS / Image generation…），黑白配色，和花花工具箱的暖橙风格、中文界面不一致。
- 因为没有源码，只能改编译后的包，或者在外面包一层，维护成本很高。

### 6. 登录先连云端
- 画布登录流程会先请求 `huahua-toolbox.duckdns.org/api/v1/auth/login`。云端不可达时要等超时，才回落到本地，首次进入会慢。

## 三、接口实测汇总（本地模式）

65 个前端引用的接口中：
- 2 个路由不存在（见第 2 条，已修）。
- `/api/v1/yingce/studio/*`、`/api/v1/collab/*`、`/api/v1/yingce/channels*`、`/pricing`、`/plugins`、`/canvas-bootstrap` 都存在，参数错误时返回 400/404/405，路由正常。
- `/yingce-canvas/api/*` 全部依赖 `yingce-engine` 进程；没有它就 503。

## 四、建议（需要你拍板）

1. **选一套。** 建议二选一，不要两套并存：
   - **保 A（影策）：** 要拿到 `yingce-engine` 的源码或 Linux 版，把它放进服务器镜像；界面汉化、换花花配色只能改编译后的包。
   - **改用 B（自研）：** 后端接口已经在 core-engine 里，前端约 1 万行已写好，主要工作是接上入口、补齐画布编辑交互、统一风格。长期可控。
2. 不论选哪套，都先把 `yingce-engine.exe` 作为固定附件存一份（如单独的 Release 资产），避免链式丢失。
3. 选定后再决定是否从侧栏取消「敬请期待」灰态。
