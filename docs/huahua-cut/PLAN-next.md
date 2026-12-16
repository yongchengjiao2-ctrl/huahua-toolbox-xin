# 花花剪辑 · 后续三项规划

1. 关键帧动画与曲线变速（预览与导出一致）——已完成
2. 导出剪映草稿——已完成，待在 Windows 剪映专业版里实测
3. M6 云端 AI 路由与后台 Skill 下发，基于 `claude/v699-fixes` 的后台部署——OpenAI 兼容按次计费网关与花花剪辑一键生成已完成（见 `M6-cloud-ai.md`），待挂进云端 core-engine 并部署

另含 Skill 体系：内置 Skill 不公开、放在后台，用户可自行添加 Skill 自用（第一步已完成，见第 4 节）。

## 1. 关键帧动画与曲线变速

数据模型已存在：`Clip.Keyframes []Keyframe{AtUs, Property, Value, Ease}`、`Clip.Ramp *SpeedRamp{StartSpeed, MidSpeed, EndSpeed}`，只是还没有界面、预览和导出。

**关键帧**

- 属性：`x`、`y`、`scale`、`rotation`、`opacity`、`volume`；缓动 `linear`、`ease-in`、`ease-out`、`ease-in-out`、`hold`。
- 求值：共用一个 `evalKeyframes(clip, property, t)`，Go 与 TypeScript 各一份，用同一组测试数据核对。
- 预览：`Player.tsx` 每帧按播放头求值后绘制。
- 导出：
  - `overlay` 的 x、y 用 `eval=frame` 和分段表达式（`if(between(t,a,b), lerp…)`）。
  - `scale`、`rotation` 用 `scale=eval=frame`、`rotate` 的表达式。
  - `opacity` 用 `geq` 或 `colorchannelmixer` 加 `sendcmd`；`volume` 用 `volume=eval=frame`。
  - 关键帧超过 64 个时，改用 `sendcmd` 文件，避免表达式过长。
- 界面：检查器每个属性旁加「◆」按钮，在播放头处打关键帧；时间线片段上显示菱形标记，可拖动和删除。
- MCP：`set_clip` 的 patch 支持 `keyframes`；新增 `add_keyframe` / `delete_keyframes` 两个操作。

**曲线变速**

- 预设：蒙太奇、英雄时刻、子弹时间、跳接、闪进、闪出，以及自定义三点（开始 / 中间 / 结束）。
- 时间映射：`源时间 = ∫ speed(t) dt`，用分段线性插值做数值积分。片段时长按积分反解，保证源素材区间不变。
- 预览：视频 `currentTime` 按映射设置；声音变调问题先用静音或 `preservesPitch` 处理。
- 导出：
  - 视频把片段切成约 0.25 秒的小段，每段一个 `setpts` 系数，再 `concat`。
  - 音频同样分段，用 `atempo` 处理。
- 验收：导出帧号与预览帧号逐帧对比，误差不超过 1 帧。

## 2. 导出剪映草稿

**完成情况**（`internal/cut/jianying.go`，导出队列格式 `jianying`）：
- 字段结构参照 pyJianYingDraft（Apache-2.0，支持剪映 5.9–10.8 打开明文草稿）；转场、滤镜资源 ID 取自其元数据，均为免费素材。
- 写入：轨道与片段、常规与曲线变速（`curve_speed`）、倒放（预先生成正放文件放进草稿 `Resources/huahua/`）、定格与色块（生成 PNG）、
  画面变换与翻转、关键帧（缓动展开成折线，定格用前一帧表示跳变）、亮度 / 对比度 / 饱和度、滤镜（相近的免费滤镜）、
  转场（挂到前一个片段上）、音量与淡入淡出、文字与字幕（字号、颜色、描边、背景、对齐、加粗）。
- 不写入并在导出记录里列出：特效、文字动画、色温 / 色调 / 高光 / 阴影。
- 默认目录：设置里的「剪映草稿目录」→ 自动发现（699 的 `DiscoverJianyingDraftRoot`）→ 导出目录下的「剪映草稿」；
  目录里已有 `root_meta_info.json` 时顺带登记（699 的 `UpsertDraftInRootMetaInfo`，未改动 699 代码）。
- 待实测：曲线变速的 `speed_points` 含义、文字字号换算（0.055 ≈ 剪映 8）、描边粗细、滤镜观感。

**原计划：**

仓库已有 `tools/jianying-draft-library/library.py`，以及工具箱 699 线的剪映草稿写入经验。

- 引擎新增 `jianying.go`：把花花剪辑工程转成剪映草稿文件夹，包含 `draft_content.json`、`draft_meta_info.json` 和素材引用。
  - 素材按绝对路径引用，或复制到草稿目录（可选）。
  - 轨道和片段按原样转换，包括时间、速度、倒放、音量、淡入淡出、位置、缩放、旋转、不透明度、翻转。
  - 文字与字幕转成剪映文本素材，保留字号、颜色、描边和背景。
  - 转场按名称映射到剪映内置转场；映射不到的写成淡化。
  - 滤镜和调节：调节参数按剪映的参数范围换算；滤镜映射不到的就略过，并在结果里列出。
  - 关键帧和曲线变速：剪映有对应字段，第 1 项完成后一并写入。
- 导出位置：默认是剪映草稿目录 `%LOCALAPPDATA%\JianyingPro\User Data\Projects\com.lveditor.draft`，可在设置里修改。
- 入口：导出弹窗格式加一项「剪映草稿」；MCP 的 `export_video` 增加 `format: "jianying"`。
- 验收：用剪映专业版最新版本打开生成的草稿，时间线、文字和转场与花花剪辑一致。需要你在 Windows 上实测。

## 3. M6 云端 AI 路由与后台部署

**完成情况**（详见 `M6-cloud-ai.md`）：
- 新增 `internal/cutgw`，没改 699 原有代码：
  - OpenAI 兼容接口：chat、images、audio/speech、audio/transcriptions、models、balance。
  - 后台录入第三方 API 并设单价（次 / 千字 / 分钟 / 张），Key 加密保存。
  - 每次调用先冻结积分，成功后结算；失败或暂停全额退回。
  - `/api/v1/cut/ai/catalog` 向花花剪辑下发服务目录。
- 花花剪辑：
  - 登录花花账号，显示余额。
  - 一键生成：文案、标题、配音、识别字幕、字幕翻译、AI 图片，结果直接放进时间线。
  - 每次生成都可以暂停、继续、改参数重新生成（替换上次结果）、定位、撤销；可以随时新建项目。
- 本地联调用 `cmd/cut-cloud -mock`。
- 还剩：在 `claude/v699-fixes` 的 core-engine 加一行 `cutgw.Mount`（需确认），然后部署、录入真实第三方 Key 和单价。


### 后台现状（`claude/v699-fixes`）

- 统一后端就是 `core-engine`，以 `HUAHUA_MODE=server` 运行。
- 部署方案在 `deploy/aws-us-east-2/`：Lightsail 一键脚本或 CloudFormation，Caddy 2 自动 HTTPS，PostgreSQL 16，安装包放 S3 / CloudFront。
- 官方算力网关 `/api/v1/yingce/official-gateway/v1/*`：
  - 已有 chat、images、videos、audio/speech 接口。
  - 上游 Key 加密存在服务端（ScopeSystem 渠道），不下发到客户端。
  - 每次调用按场景价格 `ReserveCredits` → `SettleReservation` / `RefundReservation` 扣积分。
- 桌面端本地 `core-engine`（`127.0.0.1:18660`）在登录后会把官方网关请求透明转发到云端（`resolveRemoteOfficialServerURL`），携带用户 JWT 和机器码。
- 管理后台 `/portal/admin`：渠道、场景价格、会员、支付、设备。

### 花花剪辑接入方式（不另起后台）

1. **鉴权**：花花剪辑引擎不保存账号。从本机工具箱引擎读取登录状态，转发请求时带上用户 JWT；没登录时界面提示「登录花花工具箱后可用」。
2. **路由**：`aihub` 的云端服务改为调用本机工具箱引擎的 `official-gateway`，再由它转发到云端。
   - 配音 → `/v1/audio/speech`
   - 文案、标题、字幕翻译 → `/v1/chat/completions`
   - AI 图片和贴纸 → `/v1/images/generations`
3. **后端需要新增**（在 v699 后台补齐）：
   - `/v1/audio/transcriptions`：云端识别字幕，场景 `cut_asr`。
   - 剪辑专用场景价格：`cut_tts`、`cut_asr`、`cut_translate`、`cut_matting`、`cut_upscale`、`cut_denoise` 等，在后台「场景价格」里可调。
   - `/api/v1/cut/catalog`：服务目录，即每个能力有哪些服务、价格和标签。后台可编辑，客户端定时拉取，替换现在写死的目录。
   - `/api/v1/cut/skills`：内置 Skill 下发，见第 4 节。
4. **计费展示**：服务卡片显示「x 积分 / 次」；扣费以服务端结算为准，失败自动退款（后端已有）。

### 部署步骤（v699 后台上线时一起做）

1. 在 `us-east-2` 按 `AWS_US_EAST_2_LAUNCH_GUIDE.md` 方案 A（Lightsail，约 $12/月）建站，绑定域名，自动签发 HTTPS 证书。
2. `.env.aws` 设置以下变量（`MASTER_KEY` 和 `JWT_SECRET` 随机生成 64 位十六进制）：
   - `HUAHUA_PUBLIC_URL`
   - `HUAHUA_MASTER_KEY`
   - `HUAHUA_JWT_SECRET`
   - `HUAHUA_ADMIN_PASSWORD`
   - `HUAHUA_ENABLE_POINTS_BILLING`
3. 合并花花剪辑相关后端改动：网关 transcriptions、剪辑场景价格、目录接口、Skill 下发。镜像重新构建。
4. 在管理后台录入官方渠道（TTS、ASR、LLM、图像各至少一个），并设置剪辑场景价格。
5. 客户端在安装包里写入官方服务器地址（`HUAHUA_OFFICIAL_API_SERVER` 或 `account-server.json`），发版前用测试账号走一遍：登录 → 配音 → 扣积分 → 失败退款。
6. 安装包传到 S3，在官网下载页更新版本。

**需要你提供或决定**：域名、AWS 账号、各家模型的 Key（录入后台，不进代码）、各场景定价。

## 4. Skill 体系（内置不公开，用户可自建）

**已完成**

- 内置 Skill `huahua-cut` 打包进引擎（`internal/cut/skillpack`），不出现在安装目录，也不在界面上列出。
  - 使用时解压到 `数据目录/skills/.builtin`（隐藏目录）。
  - 编程工具通过 MCP 的 `list_skills` / `get_skill` 读取，MCP 的说明里会提示先读剪辑方法。
- 用户 Skill 存放在 `数据目录/skills/user/<名称>`。Agent 面板「我的 Skill」可以导入文件夹或新建、删除，编程工具同样通过 MCP 使用。不能与内置 Skill 重名。

**随 M6 上线**

- 后台「Skill 管理」：上传 Skill 压缩包、设置可见范围（全部用户 / 会员 / 指定用户）和版本。
- 客户端登录后拉取 `/api/v1/cut/skills` 清单，校验 SHA-256 后解压到 `skills/.builtin/cloud/<名称>`，界面不展示。
- 会员到期或下架后，客户端在下次同步时删除。

## 顺序

| 顺序 | 内容 | 依赖 |
|---|---|---|
| 1 | 关键帧与曲线变速：Go 与 TS 求值和测试 → 预览 → 导出 → 界面 → MCP | 无 |
| 2 | 剪映草稿导出 | 关键帧完成后一起写入 |
| 3 | M6 客户端：鉴权、路由、目录拉取，先接 v699 本地开发服（已完成，改为独立网关 `cutgw` + `cut-cloud` 联调） | 无 |
| 4 | M6 后端：transcriptions、按次单价、目录已在 `cutgw` 完成；挂进 core-engine 只需一行（Skill 下发待做） | 需在 699 分支加一行，需你确认 |
| 5 | 部署上线 | 域名、AWS 账号、各家 Key |
