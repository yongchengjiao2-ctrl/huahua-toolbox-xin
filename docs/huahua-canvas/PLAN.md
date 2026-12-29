# 花花画布 · 总体规划（v1）

> 来源：影策开源仓库 `ddcat-ai/open-ai-canvas` v1.9.2（下称「上游」）。
> 目标：把功能、界面都和影策画布一致的**完整画布**装进花花工具箱里已有的「花花画布」位置。对外名字是花花画布，Logo 是花花小猫。
> 工作方式：第 1 批打地基；从第 2 批起，总控窗口只负责拆任务、发任务、审核合并，子窗口负责开发。

---

## 0. 现状：位置和接口都有了，缺的是"工具本体"

### 0.1 已有的（不用重做，直接对接）

| 层 | 位置 | 现状 |
| --- | --- | --- |
| 工具箱入口 | `apps/workspace-ui/src/registry/tools.ts` → `yingce-collab-canvas`（短名"花花画布"） | `comingSoon: true` 灰态"敬请期待" |
| 前端宿主 | `modules/canvas/CollabCanvas.tsx` → `EmbeddedYingceCanvasHost.tsx` | iframe 打开 `/yingce-canvas/canvas?hh_token=&hh_uid=&hh_uname=&hh_disp=&hh_role=`，支持内嵌 / 独立大窗 |
| 独立大窗 | `core/desktop.ts` `openStandaloneCanvas`；`packaging/installer-src/YingceLauncherProgram.cs`（花花画布.exe → `HuahuaToolbox.exe --canvas`） | 已有 |
| 后端 sidecar | `services/core-engine/cmd/core-engine/yingce_canvas_sidecar.go` | 找 `tools/yingce-engine/yingce-engine(.exe)` 并拉起；环境变量 `CANVAS_BACKEND_ADDR / CANVAS_BACKEND_DATA_DIR / CANVAS_OFFICIAL_PLUGIN_DIR / CANVAS_DATABASE_DRIVER=sqlite / HUAHUA_YINGCE_SSO_SECRET / HUAHUA_YINGCE_FAST_BOOT`；反代 `/yingce-canvas/api/*`，注入 `X-Huahua-SSO-Secret / X-Huahua-User-ID / -Username / -Display-Name / -Role`；拦截用户侧 `/admin/*` 和渠道写操作；启动后 `POST /api/internal/huahua-sync` 下发"花花官方统一算力网关"与模型列表；引擎没起来时有兜底 API |
| 后端业务接口 | `canvas_routes.go` | `/api/v1/yingce/canvas-bootstrap`、`/pricing`、`/pricing/estimate`、`/channels/toggle`、`/script/breakdown`、站长侧 `/api/v1/portal/admin/yingce/{pricing,channels,channels/probe,channels/delete}` |
| 官方算力网关 | `/api/v1/yingce/official-gateway/v1` | 画布的所有模型请求经此走花花积分 |
| 站长后台 | `apps/webmaster-admin` / `webmaster-admin-ui`、`workspace-ui` 的 `YingceChannelsTab` | 已有渠道/定价管理 |
| 前端静态包 | `apps/workspace-ui/public/yingce-canvas/`（及 `apps/workspace-web/yingce-canvas/`） | **只有编译产物，没有源码**，没法继续改 |

### 0.2 缺的（本规划要补上的"完整工具"）

1. **`yingce-engine` 程序本体**：`tools/yingce-engine/` 只有 README。上游后端里**没有** sidecar 约定的花花对接（`X-Huahua-*` 单点登录、`/api/internal/huahua-sync`、官方渠道锁定），要我们自己加进去再编译。
2. **画布前端源码**：要用上游 `web/` 源码改品牌、改成 `/yingce-canvas/` 路径部署、读 `hh_token` 自动登录，再产出静态包，替换现在那份来源不明的产物。
3. **打通与放开入口**：把两者装进安装包，把 `yingce-collab-canvas` 从"敬请期待"改为可用。

### 0.3 为什么直接改影策，不重写

上游前端约 33.7 万行 TS、后端约 43.6 万行 Go，还有 137 个模型插件包。直接改就和影策完全一致，以后还能合并影策的更新。重写要几个月起步，细节也永远对不齐。`modules/canvas/workbench/` 下现有的自研画布工作台（约 1.4 万行）不再继续扩展，第 4 批决定保留还是下线。

### 0.4 许可证：可以改名，但有两条必须守

上游是 `MIT + No Capture License (MITNC-1.1)`，对普通使用者等同 MIT，可以修改、改名、商用、分发。必须做到：

1. 安装目录带上原 `LICENSE`、`NOTICE`；「花花画布 → 关于 → 开源许可」里写明"基于 Open AI Canvas（ddcat 及贡献者）"和世界引擎的 MIT 声明。其他界面可以不出现"影策"。
2. 许可文本不得删改。`web/public/icons` 下各厂商 Logo 只能当模型图标用。

### 0.5 模型归哪个后台管：花花站长后台统一管

| 内容 | 归属 |
| --- | --- |
| 模型渠道、上游 Key、请求协议、售价 | 花花站长后台（已有 `/api/v1/portal/admin/yingce/*`），经 `huahua-sync` 下发给画布 |
| 账号登录 | 花花账号（`X-Huahua-*` 头单点），画布不单独注册 |
| 积分、充值、会员 | 花花积分账本，经官方算力网关扣费；画布里的钱包/充值跳花花充值中心 |
| 画布自身运维（公告、灵感、官方素材、技能审核、提示词模板、姿势库等） | 待你拍板（见 §5） |

> 代码里的内部名 `yingce-*`（目录、接口路径、环境变量）**不改**，因为它们是已有的对接约定，用户也看不到。用户看得到的名字全部叫"花花画布"。

---

## 1. 目标架构

```text
花花工具箱（workspace-ui）
  └─ 工具「花花画布」yingce-collab-canvas
       └─ EmbeddedYingceCanvasHost  iframe → /yingce-canvas/canvas?hh_token=…
                                      │
core-engine（已有）                    ▼
  ├─ /yingce-canvas/*        静态包 ← 【新】由上游 web/ 改品牌后编译产出
  ├─ /yingce-canvas/api/*    反代 + 注入 X-Huahua-* ─┐
  ├─ /api/v1/yingce/*        定价、报价、渠道（已有）   │
  └─ official-gateway/v1     模型请求 → 花花积分      │
                                                    ▼
       yingce-engine.exe ← 【新】上游 backend/ + 花花对接补丁，纯 Go 编译
         ├─ 中间件：校验 X-Huahua-SSO-Secret → 按 X-Huahua-User-ID 自动建/对应用户
         ├─ POST /api/internal/huahua-sync：写入只读官方渠道与模型
         └─ 数据目录 CANVAS_BACKEND_DATA_DIR（SQLite）
```

源码放法（建议）：

```text
services/yingce-engine/          # = 上游 backend/（+ internal/huahua 对接包）
apps/huahua-canvas-ui/           # = 上游 web/（改品牌，base=/yingce-canvas/）
services/yingce-engine-agent/    # = 上游 yingce-agent/ + agent-runtime（Agent 需要 Node）
plugins/yingce-core/             # 已有目录；放上游 plugin-packages（第 4 批精简）
third_party/open-ai-canvas/      # LICENSE、NOTICE、UPSTREAM_VERSION
```

**怎么跟进影策后续更新**：开一条 `claude/upstream-open-ai-canvas` 分支，只放原样的上游代码，每次影策发版先更新这条分支再合并过来。花花的改动集中写在新文件里（`internal/huahua/*`、品牌常量、主题包、Logo、文案覆盖），尽量不改上游原有的函数，这样合并时冲突最少。

---

## 2. 分批计划

### 第 1 批 · 地基（先做这一批）：点「花花画布」能打开完整画布，并且是花花账号、花花名字

| 编号 | 任务 | 交付 | 验收 |
| --- | --- | --- | --- |
| HC-01 | **源码引入** | 按 §1 放入上游 v1.9.2；建 `claude/upstream-open-ai-canvas` 分支；`third_party/open-ai-canvas` | 和上游的差异只有我们的改动 |
| HC-02 | **yingce-engine 编译跑通** | 上游后端在 Windows/Linux 纯 Go 编出 `yingce-engine(.exe)`。上游生产构建用的是需要 CGO 的 sqlite，这里评估切到依赖里已有的 `modernc.org/sqlite`，切不了就用 mingw 编译。读取 sidecar 给的 `CANVAS_*` 环境变量启动 | `core-engine` 能找到并拉起它，`/yingce-canvas/api/health` 返回正常 |
| HC-03 | **花花对接补丁** | 新包 `internal/huahua`：①SSO 中间件（校验密钥头、按 `X-Huahua-*` 建/对应用户、角色映射站长=管理员）②`POST /api/internal/huahua-sync`（写只读官方渠道"花花官方统一算力网关"+ 模型列表）③关闭注册、找回密码、用户自建渠道、上游支付 | 工具箱登录后打开画布不出现登录框；站长后台改模型后画布模型列表同步；普通用户看不到渠道 Key |
| HC-04 | **前端源码化 + 品牌** | 上游 `web/` 改 `base=/yingce-canvas/`；进入时读 `hh_token` 等参数；名字全改"花花画布"，Logo/favicon/登录与空状态换小猫，加"花花"主题包，关于页放开源许可；构建产物替换 `public/yingce-canvas/` | 界面搜不到"影策/Yingce"（许可页除外）；和上游同一页面截图对照，布局一致；保留 `EmbeddedYingceCanvasHost` 现有的 postMessage 约定 |
| HC-05 | **放开入口 + 打包** | `yingce-collab-canvas` 去掉 `comingSoon`；安装包带上 `tools/yingce-engine/yingce-engine.exe`、前端包、插件目录、Agent 运行时；`花花画布.exe` 启动器走通 | 在工具箱里点击和双击 `花花画布.exe` 都能打开；关闭工具箱后不留下 yingce-engine 进程 |

顺序：HC-01 → HC-02 →（HC-03 ∥ HC-04）→ HC-05。HC-01 和 HC-02 是一切的前提，由总控亲自做或只派一个子窗口，避免多人同时改同一批文件。

### 第 2 批 · 接花花（子窗口并行）

| 编号 | 任务 |
| --- | --- |
| HC-06 | 积分统一：上游的积分、钱包、兑换码改为读花花账本；生成前报价走 `/api/v1/yingce/pricing/estimate`，按冻结、成功扣费、失败退回处理；充值跳花花充值中心 |
| HC-07 | 站长后台"花花画布"分组：在已有的渠道/定价页基础上补齐默认模型、模型开关、上下架，并核对与 `huahua-sync` 的字段 |
| HC-08 | 素材互通：画布素材与工具箱素材库、聊天、团队共享互相引用（现在 v1.3.23 的桥接 `huahua-yingce-bridge.js` 里有素材和声音抽屉，要迁移成原生能力） |
| HC-09 | 团队：花花团队、席位映射到画布团队和协作权限 |

### 第 3 批 · 功能逐项对齐走查（按模块派子窗口）

每个子窗口负责一个模块：在花花环境里逐项操作，和上游演示对照，修掉不能用的地方，并出走查报告。

| 编号 | 模块 |
| --- | --- |
| HC-10 | 无限画布：节点、连线、框选、小地图、撤销重做、导入、只读分享、协作层 |
| HC-11 | 创作首页、灵感大厅、图片和视频工作台 |
| HC-12 | 短剧流水线：小说 → 拆集 → 剧本 → 设定 → 分镜 → 逐段视频 → 成片 |
| HC-13 | 画布 Agent：对话、`@技能`、审批、额度 |
| HC-14 | 技能库、插件中心、素材库、创作历史与任务 |
| HC-15 | 时间线剪辑、字幕转写、成片导出 |
| HC-16 | 世界引擎（3D 摆场、机位、白模与深度图导出） |
| HC-17 | 团队页、电商模块 |

### 第 4 批 · 收尾

| 编号 | 任务 |
| --- | --- |
| HC-18 | 画布运维页的去向落地（按 §5 的决定） |
| HC-19 | 插件精简：只保留站长后台实际接入的模型协议 |
| HC-20 | 旧版下线：内嵌的影策个人版 v1.3.23（`tools/yingce-host`、`YingceHost.cs`、`YingceNativePanel`、`YingceDocDeployPanel`）；旧画布数据迁移；自研 `workbench` 保留还是删除 |
| HC-21 | 云端模式：`--mode server` 下 sidecar 多人协作 |
| HC-22 | 上游同步手册与只读演练：只在临时分支上试合并、记录冲突点，**不合并进集成分支**；真正同步要等你同意 |

### 第 5 批 · 总验收与发布

全量页面对照上游、安装/升级/卸载冒烟、大画布（500+ 节点）性能、发布说明。

---

## 3. 总控与子窗口的工作规则（第 2 批起）

1. 一张任务卡对应一个子窗口。任务卡放在 `docs/huahua-canvas/tasks/HC-XX.md`，格式和 `docs/agent-edit/tasks` 一样，分四段：做什么、接口约定、不要碰、验收。
2. 一个子窗口一条分支，命名 `claude/hc-XX-<简名>`；只改任务卡里写明的目录。
3. 交付代码，同时交报告 `docs/huahua-canvas/reports/HC-XX.md`：做了什么、截图、测试命令和结果，没做完的要写明。
4. 总控审核：看改动、跑构建和测试、逐条核对验收。不合格就退回并写明原因；合格就合进集成分支，再通知相关的子窗口同步。
5. 同时开工的子窗口不碰同一批文件；有交叉的地方，先在任务卡的"接口约定"里写死。

---

## 4. 风险

| 风险 | 对策 |
| --- | --- |
| 上游后端依赖 CGO sqlite | HC-02 先评估纯 Go 驱动 |
| 上游表结构变化快 | 花花改动集中在 `internal/huahua`；按版本做同步演练 |
| 安装包体积（插件、3D、Live2D、ffmpeg.wasm） | 第 4 批精简；大资源首次使用时再下载 |
| 上游自带支付/积分与花花账本重复 | 第 1 批先关闭上游支付，第 2 批统一走花花账本 |
| 现有 `public/yingce-canvas` 产物里可能有我们不知道的改动 | HC-04 先对比旧产物和上游构建的差异，把有用的改动列出来移植 |

---

## 5. 已定事项

1. **Logo**：用花花剪辑现在的小猫 Logo（`apps/huahua-cut-ui/public/brand/huahua-logo-{64,128,256}.png`，与 `packages/huahua-ui` 的 `LOGO_URL` 同图）。
2. **分支**：所有花花画布内容放在集成分支 `claude/huahua-canvas`；子窗口各自在 `claude/hc-XX-<简名>` 开发，总控审核后合并进集成分支。
3. **画布运维页**：第 1 批起在画布里保留只有站长（`X-Huahua-Role` 为管理员）可见的入口；第 4 批 HC-18 迁入花花站长后台。
4. **电商模块、世界引擎**：第一版保留（功能与上游一致），走查排在第 3 批。
5. **跟进影策更新需你同意**：`claude/upstream-open-ai-canvas` 只是原样快照。任何"把影策新版本同步进来"的操作（更新快照分支、合并进 `claude/huahua-canvas`）都要先向你说明影策这次改了什么，等你同意后才执行。子窗口一律不得自行同步。
6. **并行**：没有文件冲突的任务尽量多开子窗口同时做。
7. **上游版本**：`ddcat-ai/open-ai-canvas` 提交 `85e2cb91300eb8aa5bdeb808bf5633bc7999afbd`（v1.9.2）。
