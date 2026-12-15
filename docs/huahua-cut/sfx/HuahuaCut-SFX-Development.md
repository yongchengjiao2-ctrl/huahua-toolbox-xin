# 花花剪辑｜智能音效库与按量生成开发方案

> 本文保留立项时的设计与初始状态。开发后的实现差异、回归数据及放行结论见[候选版本终审记录](README.md)。
**开发基线**　[claude/huahua-cut-rebuild](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/tree/claude/huahua-cut-rebuild) · 提交 [c84d831c](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/commit/c84d831c97b506247f19966bc0c17b3facc4cf0c) · 2026-12-15
**用途**　产品评审、开发拆单、接口联调与上线验收。本文依据该提交静态审阅，未执行生产扣费、构建或实机导出。代码链接固定到此提交。下文第 1 节为源码事实，后续新增字段、端点和阈值为设计建议。

## 结论与首个交付目标

保留独立客户端的「音乐音效 → 音效」，加上**波形选段、同步点对齐、相似替换、缺音生成**。沿用工具箱索引和账号，片段仍使用普通 audio 轨。先交付一个剪辑师反复要做的动作，再做整段生成。

> 镜头在 12.000 秒关门。剪辑师搜“木门 重关”，试听后框选一小段，把撞击点而非文件开头对到播放头。按回车落轨，原配乐与锁定轨保持原样。库里没有合适的声音时，可看报价生成一个候选。换声音不改变关门时刻，撤销只退回这次铺轨。

| 优先级 | 交付 | 进入下一阶段的条件 |
|---|---|---|
| P0 | 现有库精准卡点、专用音效轨分配、单步撤销 | 真素材在预览、重开、MP4、剪映都对齐，无云端扣费 |
| P1 | 文生音效、候选试听、入库及完整账单 | 断网、重试、重复点击和退款通过测试 |
| P2 | 选区视频拟音、局部分轨 | 只传选段，报价能覆盖多轨，结果可替换 |
| P3 | 对话改片与分镜驱动的批量匹配 | 有事件清单、预算上限、人工确认和批量撤销 |

## 1　这个分支已经有什么

工具箱的 [HuahuaEdit.tsx L1–18](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/apps/workspace-ui/src/modules/editing/HuahuaEdit.tsx#L1-L18) 调用 openHuahuaCut。主界面在 `apps/huahua-cut-ui`，桌面壳在 `apps/huahua-cut`，本地引擎在 `services/core-engine/internal/cut`，计费网关在 `internal/cutgw`。同仓库旧版 AiyouMovieStudio 的 A2/A3 逻辑和旧 Python MCP 都不作为本次改造依据。

| 已核对的代码 | 复用方式与边界 |
|---|---|
| [MusicTab.tsx L9–96](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/apps/huahua-cut-ui/src/editor/MusicTab.tsx#L9-L96)、[music.go L90–187](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/services/core-engine/internal/cut/music.go#L90-L187) | 已区分音乐、音效和洛雪，能真音频试听、按播放头添加。Search 调工具箱 QueryAudioLibraryPaged，普通素材先复制到 music-cache 再 ImportPaths。无需重建一套素材库。 |
| [server.go L436–459](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/services/core-engine/internal/cut/server.go#L436-L459)、[api.ts L71–98](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/apps/huahua-cut-ui/src/lib/api.ts#L71-L98) | 本地已有检索、流、导入和工程波形接口。**库条目 ID 与工程 mediaId 不能混用**。现有波形以工程素材为单位，导入前框选需要补支持。 |
| [model.go L177–190](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/services/core-engine/internal/cut/model.go#L177-L190)、[ops.go L353–402](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/services/core-engine/internal/cut/ops.go#L353-L402) | 时间为整数微秒，音量为线性值，原声为 1。add_clip 已接受 startUs、inUs、durationUs，创建时音量固定为 1。音效用 TrackAudio，不用 TrackEffect。 |
| [ops.go L256–291](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/services/core-engine/internal/cut/ops.go#L256-L291)、[MusicTab.tsx L86–93](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/apps/huahua-cut-ui/src/editor/MusicTab.tsx#L86-L93) | 非主轨发生重叠时会寻找任意同类空闲轨，音效有可能进入配乐或对白轨。新建轨后按名称重新查找时未再过滤 locked，同名锁轨可能被选中。新建轨与放片段还是两次提交。 |
| [engine.go L355–392](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/services/core-engine/internal/cut/engine.go#L355-L392)、[engine.go L517–533](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/services/core-engine/internal/cut/engine.go#L517-L533)、[plans.go L295–361](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/services/core-engine/internal/cut/plans.go#L295-L361) | Engine.Do 在副本执行操作组，成功后统一提交和记撤销。导入也会增加 Rev。计划按步执行，能跳过失败依赖，适合预演与审批。要求全成全败的铺轨应走一次 Do。 |
| [Player.tsx L55–69](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/apps/huahua-cut-ui/src/editor/Player.tsx#L55-L69)、[render.go L1005–1037](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/services/core-engine/internal/cut/render.go#L1005-L1037)、[jianying.go L887–925](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/services/core-engine/internal/cut/jianying.go#L887-L925) | 有试听音量包络、FFmpeg 淡化混音、剪映音频轨导出。播放器将线性值限制到 0～1，首版建议限制新增音效不超过 0 dB，实测导出一致性。 |
| [chat.go L389–392](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/services/core-engine/internal/cut/chat.go#L389-L392)、[mcp.go L166–177](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/services/core-engine/internal/cut/mcp.go#L166-L177) | AI 对话和 MCP 均有 search_music 和 import_music，接下来走 add_clip。扩展既有工具即可，不必另起搜索服务。 |
| [aihub.go L206–224](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/services/core-engine/internal/cut/aihub.go#L206-L224)、[aihub.go L554–574](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/services/core-engine/internal/cut/aihub.go#L554-L574)、[cloud_runners.go L32–40](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/services/core-engine/internal/cut/cloud_runners.go#L32-L40) | AIHub 显式筛选已实现能力，旧占位音效卡已移除。只在后台加模型不会自动出现生成入口。 |
| [store.go L23–56](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/services/core-engine/internal/cutgw/store.go#L23-L56)、[gateway.go L641–686](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/services/core-engine/internal/cutgw/gateway.go#L641-L686)、[billing.go L11–46](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/services/core-engine/internal/cutgw/billing.go#L11-L46) | 网关现有 chat、image、speech、transcription 四类。价格是积分/单位，已有分钟单位、团队预占、结算与退款。speech 属于配音，未见专用音效生成路由。 |

### 上线前先核对服务端

[toolbox.go L10–40](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/services/core-engine/internal/cut/toolbox.go#L10-L40) 和 [R7-调整与实测清单.md L8–18](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/docs/huahua-cut/R7-调整与实测清单.md#L8-L18) 给出了工具箱会话交接路径。独立启动没有有效登录时保留本地功能，云服务提示从工具箱登录。遵守既有会话机制，不再保存一份凭据。

[仓库 M6 上线说明](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/docs/huahua-cut/M6-cloud-ai.md#L131) 将生产挂载列为待确认。[mount.go L11–24](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/services/core-engine/internal/cutgw/mount.go#L11-L24) 提供 cutgw.Mount，本次在该提交的 [云端 main.go](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/services/core-engine/cmd/core-engine/main.go) 未找到直接挂载调用。**这不能证明现网没有部署**。另有 [cut-cloud/main.go L1–9](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/services/core-engine/cmd/cut-cloud/main.go#L1-L9) 供开发联调。

上线负责人先用测试账号验证云端 GET `/api/v1/cut/ai/catalog`、授权 GET `/api/v1/cut/v1/balance`、路由配置与账本归属。若云端另仓部署，在实际服务端实现并核对版本。若已挂载，不重复注册。未通过时仅发 P0，生成入口显示未开通。

## 2　P0 · 把现有音效库改成可精准落点的工作区

### 2.1 交互

- 左栏保留原有分类。在音效结果下方增加波形、源起止、同步点和「对齐播放头」。空格试听，拖拽框选，回车放入，左右键微调一帧。输入框聚焦时禁用编辑快捷键。
- 第一轮按库名称、分类和标签搜索。若要实现“木门 /金属”，在分页前处理排除词，不能只筛当前 40 条。无结果、索引不可用、NAS 文件不可读要分别提示。断网时保留可读缓存。
- 点击替换时，保留原片段的时间线同步点、轨、音量和淡化。只改选中的片段。锁定轨直接阻止替换，其他音频不动。
- 生成缺口只在用户点击后报价。默认不上传画面、原声或共享库内容，不因搜索失败自动消费。

### 2.2 现有接口及最小验证

| 本地接口 | 如何调用 |
|---|---|
| GET /api/cut/music?q=木门&kind=音效&page=1 | 取库条目 id，正式请求编码查询参数 |
| GET /api/cut/music/{id}/stream | 复用 musicUrl 做真实试听 |
| POST /api/cut/music/import | 传 projectId、id，取返回 Media.id。导入后重新读当前工程及 rev |
| GET /api/cut/projects/{id}/media/{mid}/waveform?pps=50 | 工程素材波形，可复用缓存。每秒 50 点适合概览，精调时用更密数据或本地解码 |
| POST /api/cut/projects/{id}/ops | [server.go L178–191](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/services/core-engine/internal/cut/server.go#L178-L191) 接收 label 和 ops。以下示例假设已有未锁定、空闲的音效轨 |

```json
{
  "label": "木门重关 · 对齐 12 秒",
  "ops": [{
    "type": "add_clip",
    "args": {
      "mediaId": "导入后返回的素材ID",
      "trackId": "现有音效轨ID",
      "startUs": 11800000,
      "inUs": 100000,
      "durationUs": 1200000
    }
  }]
}
```

**算例。** 播放头为 12,000,000 µs。源区间从 100,000 µs 开始，撞击在 300,000 µs，所以片段应从 11,800,000 µs 起播。公式为 `startUs = targetUs - (syncUs - inUs)`，首版按 1 倍速。如果起点为负，将越界量同时加到 inUs 并从 durationUs 扣除。同步点必须在选区内，选区不超素材尾部，时长须为正。换算帧时使用工程帧率和绝对时间，禁止累计四舍五入。

### 2.3 新增操作与数据（提案）

**先做无云端依赖的改动。** 在 MusicTab 抽出 SfxPicker。导入前可基于 stream 解码短音频，长音频再补 GET `/api/cut/music/{id}/waveform`，按内容指纹和波形精度缓存。试听不向工程导入整批候选。

| 位置 | 建议改动 |
|---|---|
| model.go、前端 lib/types.ts | Track 新增可选 audioRole，值为 sfx、music、dialogue、ambience。Clip 新增可选 sfxMeta，含来源、库 ID、同步点、事件 ID、任务 ID。旧工程不改写，首次由用户确认旧轨用途。 |
| ops.go | 新增 place_sfx，输入 mediaId、targetUs、inUs、syncUs、durationUs、volume、fadeInUs、fadeOutUs、eventId。校验媒体存在、角色、锁和区间。按指定轨、同角色空闲轨、新建同角色轨依次选择。复用底层片段操作，确保通用重叠逻辑不会再次跨角色选轨。 |
| engine.go、server.go、lib/api.ts | 为 ops 增加可选 expectedRev。持同一把工程锁校验，冲突返回 409 与当前 rev。一次 Do 完成建轨和全部放置，只产生一次铺轨撤销。导入的素材保留供复用。 |
| MusicTab.tsx、lib/store.ts | 导入后检查项目 ID 是否仍相同。使用提交返回的实际 trackId 和 clipId。避免异步返回时把声音加入用户新打开的草稿。 |
| music.go | 原索引保持只读。独立保存补充标签、同步点和常用片段，按内容哈希去重。不要把 music-cache 当长期素材仓，清理前检查工程引用并验证断开 NAS 后重开。 |

避免把所有导入引起的 rev 变化都判为外部冲突。记录候选生成时的镜头 ID、裁切范围、播放速度和目标位置摘要。导入后验证这些锚点，允许本任务仅新增素材。若画面已移动则要求重新定位，最后用刷新后的 rev 提交。

## 3　P1 · 生成缺失的声音，复用现有 AIHub 和 cutgw

### 3.1 开发顺序

| 层 | 落点与实现 |
|---|---|
| 云端路由 | 在 internal/cutgw/store.go 新增 KindSFX 和 validKind 校验。保留 UnitMinute，分文字、视频、分轨三条独立服务 ID 和单价。后台编辑器、服务目录和开发服务器配置同步更新。 |
| 能力目录 | 在 [gateway.go L641–686](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/services/core-engine/internal/cutgw/gateway.go#L641-L686) 的 capMetas 增加 sfx；在 [aihub.go L206–224](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/services/core-engine/internal/cut/aihub.go#L206-L224) 的 hasRunner、能力目录和 [cloud_runners.go L32–40](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/services/core-engine/internal/cut/cloud_runners.go#L32-L40) 同步注册。复用已有服务发现与余额刷新。未配置时只显示本地功能。 |
| 供应商适配 | 新增 cutgw/sfx.go，把三种模式映射到供应商 API，隔离鉴权、格式、任务状态与用量解析。精确绑定服务 ID、模式与报价版本。[store.go L150–175](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/services/core-engine/internal/cutgw/store.go#L150-L175) 允许回退到默认路由，收费音效必须禁用这种静默回退。 |
| 本地任务 | 复用 [server.go L396–434](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/services/core-engine/internal/cut/server.go#L396-L434) 的 AI 任务接口和 [cloud_runners.go L103–141](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/services/core-engine/internal/cut/cloud_runners.go#L103-L141) 的文件、导入能力。新增 runSFX，下载至临时文件，探测音频、校验时长与哈希后原子改名。先给候选，用户应用时再铺轨。 |
| 交互 | 入口放在 MusicTab 的“没有合适的声音？”旁，复用 AIGen 任务与取消交互。默认生成一条。展示来源、预计积分、最高扣费、可否重试。重新下载已有结果不产生新生成费。 |

### 3.2 接口划分（下表均为拟新增，沿用的任务入口另列）

| 边界 | 路由 | 核心契约 |
|---|---|---|
| 本地 | POST /api/cut/sfx/quote | 输入 projectId、serviceId、mode、选区或目标时长、输出轨数。只上传报价所需元数据。返回 quoteId、expiresAt、estimatedMicros、maxMicros、priceVersion。 |
| 云端 | POST /api/v1/cut/v1/sfx/quotes | 服务端根据登录主体、团队、实际路由和限额核价。报价绑定输入摘要，拒绝过期或变更。 |
| 云端 | POST /api/v1/cut/v1/sfx/jobs | 传 quoteId、requestId、输入及已授权素材引用，返回 jobId、状态。重复请求返回原任务。账本与供应商密钥仅云端持有。 |
| 云端 | GET /api/v1/cut/v1/sfx/jobs/{jobId} | 按账户授权返回状态、可续取产物、usageDurationMs、输出音轨数、settledMicros 和失败原因。禁止跨账户查询。 |

本地提交沿用 POST `/api/cut/ai/tasks`。以下是**扩展后的示例**，现有版本尚不认识 sfx。requestId 在用户确认本次报价时创建，网络重试沿用，用户主动重新生成才更换。

```json
{
  "projectId": "p_demo",
  "capability": "sfx",
  "serviceId": "sfx.text.v1",
  "input": {
    "quoteId": "q_demo",
    "requestId": "req_demo_01",
    "mode": "text",
    "prompt": "近景，厚木门快速关上，短促门闩声，无对白、无音乐",
    "durationUs": 4000000,
    "targetUs": 12000000,
    "applyMode": "candidate"
  }
}
```

### 3.3 扣费、重试与对账

[现有计费适配器](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/services/core-engine/internal/cutgw/billing.go#L11-L46) 以微积分为单位，1 积分等于 1,000,000 微积分。[gateway.go L173–220](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/blob/c84d831c97b506247f19966bc0c17b3facc4cf0c/services/core-engine/internal/cutgw/gateway.go#L173-L220) 能预占并按比例结算，但存在超额补扣和忽略结算错误的分支。新增长任务应显式处理结果，避免把短请求的处理方式直接照搬。

1. 用户确认后，服务器以账户、团队、requestId 唯一建任务，存输入摘要、报价、路由、预占 ID、供应商任务 ID、产物和账务状态。同键不同内容返回 409。账本预占也应传稳定业务键，弥补目前随机生成预占键在进程中断时的重放风险。
2. 预占通过才请求供应商。积分不足返回 402，无上游调用。状态依次为待预占、已预占、生成中、校验中、已交付。账务状态独立记录已冻结、待结算、已结算、待退款、已退款。
3. 可解码、时长合规且客户可再次取回才算可交付。以服务端核实的实际用量结算，释放差额。超过用户确认上限的部分不得自动补扣。明确失败全退，部分分轨默认整单失败，若允许用户选收则只结算已接收轨。
4. 网络超时或上游状态未知时，先查原单，禁止直接创建第二单。未实现可查询任务的供应商进入人工或定时对账。退款、结算失败均保留记录和重试，不能既扣又退。应用重启时按 jobId 恢复，不能只依赖 AIHub 内存任务表。
5. 用户取消应区分“停止等待”和“上游已取消”。已产出的可取结果保留，按已确认规则结算。撤销时间线与退费是两个独立动作。项目已关闭或镜头已变更，结果只进候选，不自动写轨。

## 4　P2 / P3 · 选区拟音和批量处理

**选区生成。** 本地按剪辑后的画面渲染轻量代理，保持选区实际时长、帧率和变速结果。默认移除原声。展示将要上传的区间、缩略图及费用，确认后才传输。短期签名引用只供该任务读取，缓存按保留策略清理。供应商密钥不得进入桌面包、草稿或日志。

**供应商映射。** Seed Audio 1.5 采用 Content Generation API。文字只传提示词，视频素材使用 reference_video，声音提取使用 separate_audio。参考画面生成通常得到一段音频，需要独立声部时再发分轨请求，最多六轨。音乐、配音和原对白默认不动。先支持单轨拟音，分轨是单独报价的可选步骤。返回音频比选区长时提供裁切试听，过短应显示缺口，不能静默变速。

**自动设计。** 先读分镜、字幕、剪辑点及用户指定范围。需要视觉理解时另行说明费用。模型只输出事件候选，包含镜头 ID、目标微秒、类型、描述、持续时长、置信度和依据。确定性程序再校验时间、已存在片段与锁轨。复用 search_music(kind=音效) 获取候选，初版按标签、长度与近期重复次数排序。每个事件给前三个候选或标成缺失。低置信度只建议，不擅自付费。

**计划确认。** 对话助手可以准备清单和报价。列表按本地可用、需生成、人工确认分组。用户勾选后才 import_music 或生成。付费确认与时间线确认分开。沿用 plans.go 的预演思路，最终提交一个批量操作，任何一项校验失败时保留候选与原时间线。生成结果默认项目私有，经过授权后才可共享到团队库。

## 5　成本与定价

[火山方舟官方价格](https://console.volcengine.com/ark/region%3Acn-beijing/docs/model-pricing) · [Seed Audio 1.5 官方教程](https://docs.volcengine.com/docs/ark/seed-audio-1-5?lang=zh)。下表为本次查阅的供应商价格快照，发布前由运营复核。花花积分零售价由后台决定，不把人民币和积分按 1 比 1 混算。

| 模式 | 供应商人民币单价 | 样例 |
|---|---:|---:|
| 自有授权素材复用 | 无生成费 | 直接检索与放置 0 元模型费 |
| 文字或不含视频的参考生成 | 1 元/输出分钟 | 生成 4 秒约 0.067 元 |
| 含视频参考的音效生成 | 6 元/输出分钟 | 生成 10 秒约 1 元 |
| 提取独立音轨 | 0.35 元/输出轨分钟 | 10 秒输出 3 轨约 0.175 元 |

供应商按原始输出用量计费。分轨若已返回所有输出的累计 duration_ms，直接计一次，不能再乘轨数。若返回各轨时长，先求和。订单保留原始用量口径与规范化结果。积分按服务端每分钟微积分单价乘累计毫秒再除以 60,000，在订单末统一取整，并与预占上限核对。

**两分钟漫剧预算示例。** 假设 23 处复用，5 个缺失音效各生成 4 秒，另 2 段视频各生成 5 秒，音频模型费用约 1.33 元。整集参考生成 120 秒约 12 元，再分 3 条等长轨约 2.10 元。此例不包含视觉理解、存储、带宽和主动重生成。上线后记录每集本地命中率、生成采纳率、每个采纳音效成本和退款失败数，再决定是否放开整集模式。

## 6　开发拆单与验收

| 单号 | 归属 | 必测结果 |
|---|---|---|
| S01 | 前端与素材库 | 试听真实源，框选不改变原文件。断网、索引为空、NAS 失效分别有可恢复提示。 |
| S02 | 本地引擎 | 同名锁轨、已有对白、两声重叠时只使用合规音效轨。第 2 条操作失败时第 1 条也不落盘。撤销和重做不动原配乐。 |
| S03 | 导出与回归 | 用已知脉冲 WAV 测 24、25、30 fps。重开、预览、MP4 及剪映重开后落点偏差不超过一帧。检查源入点、音量、淡化、静音和多轨同时播放。 |
| S04 | 云端与运营 | 测试账号能看到准确报价，未配置不展示可执行服务。团队和个人账本隔离。积分不足不请求模型，零价路由不冻结。 |
| S05 | 计费与恢复 | 同键并发十次只下一单。模拟超时、响应损坏、进程重启、下载失败、退款失败。可找回结果且不重复扣款。 |
| S06 | 视频与分轨 | 只上传用户确认的区间。十秒三轨按 30 轨秒计算。改变原镜头后任务返回，不自动放入错误位置。 |
| S07 | AI 与批处理 | 既有工具能查到真实库 ID。没有匹配时仅提示缺口，预算外不生成，未勾选和锁定项不变。 |

建议优先扩展现有 music_test.go、cut_test.go、gateway_test.go、export_test.go、jianying_test.go。用本地桩服务模拟成功、超时和畸形音频，不在自动化测试使用真实付费密钥。以下是交付给开发者的验证命令，本次未执行。

```powershell
# 在该分支仓库根目录
Push-Location services/core-engine
go test ./internal/cut ./internal/cutgw
Pop-Location
Push-Location apps/huahua-cut-ui
npm ci
npm run typecheck
npm run build
Pop-Location
```

**发布与回退。** 先对内部剪辑师开放精准放置，再对白名单账号开放文字生成，最后开启视频和自动规划。文字、视频、分轨分别可关闭。停用后仍可读取已入库素材、查历史账单和恢复在途任务。旧工程的普通 audio 轨保持兼容；回退前保留升级前工程副本，验证旧版保存会否丢弃新元数据。
