# 花花工具箱 6.0：功能分级付费解锁矩阵 & 防 AI 破解云端核心资产保护体系架构文档

> **所属后端包**：`services/core-engine/internal/entitlement/`（纯 Go 标准库实现，零外部依赖）
> **覆盖范围**：全平台 **46 项核心能力**（全部 44 项 `catalog` 工具模块 + 2 项 Skill 技能库生态能力）
> **核心目标**：
> 1. 清晰界定「哪些功能一直免费可用」「哪些功能可免费试用」「哪些核心商业功能不付费绝对禁止解锁」，并支持管理员在后台**实时热调整并持久化落盘**；
> 2. 建立商业级 **L1 / L2 / L3 三级防 AI 逆向与反破解体系**，确保所有核心商业内容（打戏精品词库、徒手技法库、核心商业 Prompt、商业制作 SOP、海外剧算法权重、高级剪辑规则、付费 Skill 蓝图）**零本地存储、绝不打包进桌面客户端磁盘、全程云端 AES-256-GCM 加密保管并在内存执行后单次流式下发**。

---

## 一、三层功能解锁权限矩阵（46 项全量对照表）

服务端裁决引擎 `EvaluateAccess(req)` 与矩阵接口 `GetMatrixForUser(userState)` 强制执行 3 级解锁策略，前端展示统一中文标签：
- **`永久免费`**（`free_forever`）：一直处于解锁状态，无需付费、不扣机器免费试用次数；
- **`免费试用中`**（`trial_then_paid` 且剩余次数 > 0）：每台新设备享有默认 N 次（默认 10 次）免费体验，用完后切换为 `需付费解锁`；
- **`需付费解锁`**（`paid_only` 未付费，或 `trial_then_paid` 试用已耗尽）：服务端强制拦截返回 **HTTP `402 Payment Required`**（`FEATURE_LOCKED_PAID_ONLY` 或 `TRIAL_EXHAUSTED`）；
- **`已付费解锁`**（拥有有效一机一码激活码 / 有效专业月卡·年卡·旗舰会员 / 管理员权限）：立即全功能解锁，不消耗试用次数。

> 💡 **管理员后台热调整提示**：下列任何一项功能的 `unlockTier`（免费/试用/付费）、`cloudCoreProtected`（是否禁止本地落盘）、`allowTrialOverride`（核心付费功能是否临时开放试用）、`enabled`（紧急停用开关）均可通过 `POST /api/v1/admin/entitlement/rules` **热修改并立即落盘生效**，无需重新编译客户端或重启服务端！

### 1.1 永久免费解锁（`free_forever` · 共 17 项 · 一直可用、不扣次数）

| # | Feature ID | 功能名称 | 所属分组 | 默认策略 | 云端零本地保护 | 说明与定位 |
|---|---|---|---|---|---|---|
| 1 | `home` | 工具首页 | 核心工作台 | 永久免费 | 否 | 工作概览、薪资计时卡、常用工具与本机环境监控 |
| 2 | `team-chat` | 即时聊天 2.0 | 核心工作台 | 永久免费 | 否 | 团队实时沟通核心基础设施，全员永久开放 |
| 3 | `personal-memo` | 个人与团队备忘录 | 核心工作台 | 永久免费 | 否 | 富文本、贴图、PDF 预览与共享备忘录 |
| 4 | `daily-work` | 今日工作任务 | 核心工作台 | 永久免费 | 否 | 上下午排期与团队任务核对清单 |
| 5 | `drama-registry` | 剧集协作台账 | 核心工作台 | 永久免费 | 否 | 剧集进度登记、成员分工与交付状态追踪 |
| 6 | `review-workspace` | 审片工作台 | 核心工作台 | 永久免费 | 否 | 逐帧批注、问题打点与返修状态核验 |
| 7 | `drama-metrics` | 剧集数据日报 | 核心工作台 | 永久免费 | 否 | 红果收藏/热度/预约追踪与本机台账 |
| 8 | `usage-guide` | 新电脑使用教程 | 生态与管理 | 永久免费 | 否 | 开箱全流程图文交互教程与自检清单 |
| 9 | `bug-feedback` | Bug 反馈与回执中心 | 核心工作台 | 永久免费 | 否 | 问题提交、诊断摘要与管理员回执提醒 |
| 10 | `entertainment-suite` | 游戏大厅 / 花花影视 / Piik 共享 | 生态与管理 | 永久免费 | 否 | 团队休闲娱乐与局域网共享工具 |
| 11 | `desktop-pet` | 花花桌宠 & 鲸鱼娘 | 生态与管理 | 永久免费 | 否 | 桌面伴侣形象与透明置顶桌宠 |
| 12 | `video-sequence-rename` | 视频顺序重命名 | 剪辑与成片 | 永久免费 | 否 | 基础自然章节排序与规范化批量改名 |
| 13 | `script-viewer` | 剧本查看器 | 831 助手与剧本 | 永久免费 | 否 | 基础多章节高亮阅读、台词检索与对照 |
| 14 | `membership-center` | 会员与积分中心 | 核心工作台 | 永久免费 | 否 | 会员套餐展示、积分账本与权益租约查看 |
| 15 | `recharge-center` | 充值与卡密兑换 | 核心工作台 | 永久免费 | 否 | 五大支付渠道充值、会员直购与卡密兑换入口 |
| 16 | `admin-settings` | 管理员后台 & 环境设置 | 生态与管理 | 永久免费 | 否 | 界面主题、环境配置与管理后台入口（写操作严控管理员角色） |
| 17 | `skill-hub-browse` | Skill 技能库浏览与分享 | Skill 技能生态 | 永久免费 | 否 | 社区公开工作流 Skill 浏览、收藏与创作者上传分享 |

---

### 1.2 每机免费试用 N 次后付费（`trial_then_paid` · 共 12 项 · 耗尽后需付费解锁）

| # | Feature ID | 功能名称 | 所属分组 | 默认策略 | 云端零本地保护 | 试用耗尽后行为 |
|---|---|---|---|---|---|---|
| 18 | `first-frame` | 首帧封面替换 | 剪辑与成片 | 试用后付费 | 否 | 返回 `402 TRIAL_EXHAUSTED`，引导一机一码/会员/积分充值 |
| 19 | `video-border-detector` | 视频黑边检测器 | 剪辑与成片 | 试用后付费 | 否 | 返回 `402 TRIAL_EXHAUSTED`，引导解锁 |
| 20 | `cover-generator` | 剧集封面生成 | AI 创作与音频 | 试用后付费 | 否 | 返回 `402 TRIAL_EXHAUSTED`，引导解锁 |
| 21 | `copywriting` | 文案处理 | AI 创作与音频 | 试用后付费 | 否 | 返回 `402 TRIAL_EXHAUSTED`，引导解锁 |
| 22 | `audio-library` | 音乐音效库 & 洛雪音乐 | AI 创作与音频 | 试用后付费 | 否 | 返回 `402 TRIAL_EXHAUSTED`，引导解锁 |
| 23 | `cost-ledger` | 剧集费用核算 | 核心工作台 | 试用后付费 | 否 | 返回 `402 TRIAL_EXHAUSTED`，引导解锁 |
| 24 | `nas-files` | NAS 与共享文件中心 | 核心工作台 | 试用后付费 | 否 | 返回 `402 TRIAL_EXHAUSTED`，引导解锁 |
| 25 | `jianying-batch` | 剪映一键处理 | 剪辑与成片 | 试用后付费 | 否 | 返回 `402 TRIAL_EXHAUSTED`，引导解锁 |
| 26 | `jianying-draft-split` | 剪映草稿分集 | 剪辑与成片 | 试用后付费 | 否 | 返回 `402 TRIAL_EXHAUSTED`，引导解锁 |
| 27 | `jianying-draft-library` | 剪映草稿共享库 | 剪辑与成片 | 试用后付费 | 否 | 返回 `402 TRIAL_EXHAUSTED`，引导解锁 |
| 28 | `831-add-script` | 831 添加剧本 | 831 助手与剧本 | 试用后付费 | 否 | 返回 `402 TRIAL_EXHAUSTED`，引导解锁 |
| 29 | `831-script-download` | 831 剧本一键下载 | 831 助手与剧本 | 试用后付费 | 否 | 返回 `402 TRIAL_EXHAUSTED`，引导解锁 |

---

### 1.3 核心商业付费专享（`paid_only` · 共 17 项 · 不付费绝对禁止解锁）

> **强保护原则**：免费用户（即使机器还有剩余免费次数，或仅有注册赠送体验积分）访问以下功能均会被服务端强制返回 **`HTTP 402 FEATURE_LOCKED_PAID_ONLY`**，绝不允许通过免费次数白嫖核心商业资产。管理员如遇营销活动，可在后台针对单项功能单独打开 `allowTrialOverride: true` 限时开放试用。

| # | Feature ID | 功能名称 | 所属分组 | 默认策略 | 云端零本地保护 (`cloudCoreProtected`) | 核心商业价值与受保护资产 |
|---|---|---|---|---|---|---|
| 30 | `overseas-drama-ranking` | 海外剧榜单分析 | 核心工作台 | **付费专享** | ✅ **是（零本地）** | 海外短剧四维 BI 选品评分算法权重与商业报表导出 |
| 31 | `yingce-collab-canvas` | 无限画布 (多人协作) | 核心工作台 | **付费专享** | ✅ **是（零本地）** | 多人实时画布协同、35+ 模型商业编排模板与路由规则 |
| 32 | `huahua-edit` | 花花剪辑 (分轨时间线) | 剪辑与成片 | **付费专享** | ✅ **是（零本地）** | 帧精确多轨时间线与高光剪辑节奏规则库 |
| 33 | `codex-edit` | Codex 实时剪辑工作台 | 剪辑与成片 | **付费专享** | ✅ **是（零本地）** | MCP 智能体对话初剪核心规则 Prompt 与优选策略 |
| 34 | `drama-roughcut` | 剧集粗剪 (含海外漫剧) | 剪辑与成片 | **付费专享** | ✅ **是（零本地）** | 海外双英文模型中英字幕对齐策略与粗剪 Prompt 规则 |
| 35 | `production-workflow` | 剧集制作工作流 (2K 成片) | 剪辑与成片 | **付费专享** | ✅ **是（零本地）** | 2K 横竖屏分集、预告推剧与交付质检商业 SOP |
| 36 | `series-workflow` | 剧集分集工作流 | 剪辑与成片 | **付费专享** | ✅ **是（零本地）** | 商业自由分集与画幅封装流水线 SOP |
| 37 | `smart-mix` | 智能混剪 | 剪辑与成片 | **付费专享** | ✅ **是（零本地）** | 多素材去重权重、节奏卡点与高光拼装规则 |
| 38 | `831-episode-download` | 831 剧集下载 & 定时续点 | 831 助手与剧本 | **付费专享** | 否（服务端授权门禁） | 批量剧集自动下载、定时生视频与失败持续续点自动化 |
| 39 | `831-batch-analysis` | 831 批量分析 | 831 助手与剧本 | **付费专享** | ✅ **是（零本地）** | 30/35 分钟连续不重叠分组算法与时长风控规则 |
| 40 | `831-asset-upload` | 831 批量上传资产图 | 831 助手与剧本 | **付费专享** | 否（服务端授权门禁） | 角色/场景/道具相似度自动匹配与 SHA-256 去重批量队列 |
| 41 | `combat-prompt` | 打戏提示词 (Seedance 2.0) | AI 创作与音频 | **付费专享** | ✅ **是（零本地）** | **核心打戏精品词库、徒手技法力学规则与 <=15s 连续锚点引擎** |
| 42 | `bgm-recommender` | BGM 智能推荐 | AI 创作与音频 | **付费专享** | ✅ **是（零本地）** | 商业短剧情绪曲线、BPM 跃迁规则与人声避让混音参数库 |
| 43 | `ai-manga-assistant` | AI 漫剧助手 | AI 创作与音频 | **付费专享** | ✅ **是（零本地）** | 角色一致性锁定与漫剧分镜商业 Prompt 模板 |
| 44 | `tts-studio` | TTS 配音 1 & 2 (VoxCPM) | AI 创作与音频 | **付费专享** | ✅ **是（零本地）** | 多角色情感配音克隆控制预设 Prompt 与声学调优参数 |
| 45 | `subtitle-removal` | 去字幕工具 | AI 创作与音频 | **付费专享** | 否（服务端授权门禁） | 硬字幕擦除与重绘商业计算引擎 |
| 46 | `skill-hub-import-pro` | 商业 Skill 一键导入画布 & 云端 SOP | Skill 技能生态 | **付费专享** | ✅ **是（零本地）** | **官方付费商业 Skill 蓝图与团队云端 SOP，绝不下发可复用原文** |

---

## 二、平台防 AI 破解三级安全体系（L1 / L2 / L3）

随着 AI 辅助逆向（反编译本地安装包、提取 Electron/WebView 资源、脚本批量遍历 Prompt 词库）门槛大幅降低，平台内置可由管理员一键切换的 **三级防 AI 破解安全等级（`AntiCrackLevel`）**：

```mermaid
flowchart LR
    Client["客户端 / 桌面壳<br/>(零核心模板落盘)"] -->|"1. 仅传业务参数 + JWT<br/>(L3 附加 <=15m 滚动令牌+Nonce)"| GW["EnforceMiddleware &<br/>Entitlement Gateway"]
    GW -->|"2. 权限矩阵校验<br/>未付费 paid_only -> 402"| Matrix["3-Tier Matrix<br/>(46+ 功能规则)"]
    GW -->|"3. 防 AI 抓爬滑动窗口<br/>超限 -> 429 + 风控告警"| Guard["Anti-Scrape Limiter<br/>(userId + machineId + IP)"]
    Guard -->|"4. 瞬态内存 AES-256-GCM 解密"| Vault[("CloudVault<br/>AES-256-GCM 密文库")]
    Vault -->|"5. 安全渲染单次结果<br/>剥离 SystemDirective & 密文"| Render["内存渲染 + 泄密防线"]
    Render -->|"6. L3 注入隐形零宽水印<br/>(userId+machineId+ts+HMAC)"| WM["Zero-Width Forensic<br/>Watermark Engine"]
    WM -->|"7. 附 no-store + cloud-only-no-disk<br/>流式返回单次最终结果"| Client
```

### 2.1 三级安全能力对照表

| 安全维度 | `L1_STANDARD`（标准级） | `L2_CLOUD_CORE`（商业推荐默认 ★） | `L3_STRICT_DRM`（最高防 AI 逆向级） |
|---|---|---|---|
| **身份与设备绑定** | 一机一码 + JWT 校验 | 一机一码 + JWT 校验 | 一机一码 + JWT + **<=15 分钟滚动短效会话令牌**（强绑定 `userId + machineId + nonce`，可选一次性防重放） |
| **核心资产存储位置** | 允许受控本地缓存 | **严格零本地落盘**：全部 `AES-256-GCM` 加密存云端 `CloudVault` | **严格零本地落盘**：全部 `AES-256-GCM` 加密存云端 `CloudVault` |
| **原始模板/词库导出** | 允许受控访问 | **严禁导出**（探测 `?rawTemplate=1` 直接 `403 CLOUD_CORE_LOCAL_FORBIDDEN`） | **严禁导出**（`403 CLOUD_CORE_LOCAL_FORBIDDEN`） |
| **反缓存与传输响应头** | 基础 `nosniff` | 强制 `Cache-Control: no-store, no-cache, must-revalidate, private`、`Pragma: no-cache`、`X-Huahua-Protection: cloud-only-no-disk` | 同 L2 + 附加 `X-Huahua-DRM-Policy: disable-devtools;disable-context-menu;block-local-cache-dump` |
| **反 AI 批量抓爬限流** | 关闭 | 开启（温和阈值，默认 60 次/60s） | **强制严苛限流**（按 `userId+machineId+IP` 双桶滑动窗口 + 5 秒突发脚本检测，超限即刻 `429 ANTI_SCRAPE_THROTTLED` + 落盘风控告警） |
| **隐形零宽溯源水印** | 关闭 | 可选开启 | **强制开启**：每次输出自动嵌入加密 HMAC 零宽指纹，肉眼零感知，外泄文本 1 秒揪出泄密账号与机器码 |
| **桌面壳安全指令** | `allowOfflineCoreCache: true` | `blockLocalCacheDump: true`、`allowOfflineCoreCache: false` | `disableDevTools: true`、`disableContextMenu: true`、`blockLocalCacheDump: true`、`disablePrintScreen: true` |

---

## 三、本地零落盘核心资产清单（CloudVault 加密保险箱）

在 **`L2_CLOUD_CORE`（默认）** 与 **`L3_STRICT_DRM`** 等级下，所有标记 `cloudCoreProtected: true` 的核心资产**绝对不会随客户端安装包分发，也不会写入用户电脑任何磁盘目录或浏览器缓存**：

| 预置 CloudVault 资产 ID | 归属功能 (`featureId`) | 资产类别 | 云端保护机制（绝不泄露给客户端的内容） | 客户端收到的内容 |
|---|---|---|---|---|
| `combat-seedance-v2-core` | `combat-prompt` | `combat_lexicon` | 专有 `SystemDirective`、全量武侠/搏击/追逐/战术词库、`[[PRIVATE:...]]` 物理运镜参数、打分权重矩阵 | 仅针对当前输入 `{hero, scene, style}` 在内存单次渲染出的最终分镜方案与综合分 |
| `overseas-bi-scoring-weights` | `overseas-drama-ranking` | `ranking_weights` | 平台流速/题材 CPM/集数留存/本地化四维保密权重与付费卡点校准系数 | 仅针对当前剧目参数实时计算出的综合潜力分、评级（S/A/B）与选品建议 |
| `huahua-edit-pacing-rules` | `huahua-edit` | `editing_rules` | 气口压缩毫秒阈值、J-Cut 提前帧数、高潮节拍锁定内部规则书 | 仅单次剧集类型的分轨节奏建议 |
| `production-2k-commercial-sop` | `production-workflow` | `production_sop` | 商业 2K 码率阶梯、LUFS 响度标准与交付质检保密细则 | 仅针对当前剧目画幅渲染的单次执行清单 |
| `skill-pro-manga-pipeline` | `skill-hub-import-pro` | `commercial_skill` | 商业漫剧 IP-Adapter 权重、锁帧与光影矩阵原始蓝图 | 仅单次受控执行路径，绝不下发可转卖原始 Skill 文件 |
| `bgm-emotion-scoring-engine` | `bgm-recommender` | `prompt_template` | 人声频段闪避参数、前奏拉升时间与商业情绪配方 | 仅单次情绪场景的选曲与混音落点建议 |

### 密码学与防泄露多重保障
1. **静态加密（AES-256-GCM）**：主密钥 32 字节由环境变量 `HUAHUA_ENTITLEMENT_MASTER_KEY` / `HUAHUA_MASTER_KEY` 或 `<dataDir>/.entitlement-master-key`（权限 `0600`）提供，经 SHA-256 域分离派生独立的 `vaultKey`、`sessionKey`、`watermarkKey`；每条资产均绑定 `AAD = "huahua:cloud-vault:asset:" + assetID` 与随机 12 字节 Nonce，密文篡改 1 bit 即认证失败（`VAULT_DECRYPTION_FAILED`）。
2. **内存即用即清**：每次 `cloud-exec` 仅在局部函数栈内存中解密，执行渲染结束后 `defer zeroBytes(rawPlain)` 立即清零明文缓冲区。
3. **深度防泄露守卫（Leak Guard）**：渲染引擎强制剥离所有 `[[PRIVATE:...]]` / `<!--SECRET:...-->` 块与未替换的 `{{...}}` 占位符，并二次校验 `SystemDirective` 绝不出现在最终响应文本中。
4. **反缓存传输头**：每次响应强制附带 `Cache-Control: no-store, no-cache, must-revalidate, private`、`Pragma: no-cache`、`Expires: 0`、`X-Huahua-Protection: cloud-only-no-disk`。

---

## 四、L3 隐形零宽字符溯源水印技术说明

当平台处于 `L3_STRICT_DRM`（或管理员在 `L2` 手动开启 `invisibleWatermarkEnabled: true`）时，云端返回的每一份核心提示词、SOP 与商业分析文案均会无感嵌入 **加密认证的零宽 Unicode 隐形水印**：

- **编码字符集**：使用 6 个零宽不可见控制符（起止定界符 `\u2062\u2063` / `\u2063\u2062`，2-bit 载荷符号 `\u200B`、`\u200C`、`\u200D`、`\u2060`），肉眼完全不可见，不影响复制到 Seedance 2.0、无限画布或文档中使用；
- **防伪造与防嫁祸**：二进制帧结构为 `[Version(1B) | RandomNonce(4B) | StreamXOR(Timestamp + UserID + MachineID) | HMAC-SHA256-Tag(4B)]`。由于引入随机 Nonce 与服务端密钥流混淆，攻击者无法直接读取或篡改零宽字符来嫁祸他人；任何篡改都会被 32-bit HMAC 校验识别并拒绝；
- **抗截断多锚点嵌入**：对于多行文本，系统在首行换行后及文末分别嵌入独立加盐的水印帧，即使泄密者删掉开头或截断结尾后转卖，管理员将疑似外泄文本粘贴至 `POST /api/v1/admin/anticrack/trace-watermark`，仍可在 **1 毫秒内** 精准定位泄密 `userId`、`machineId` 与精确下发时间戳！

---

## 五、HTTP API 接口清单 & 总控 2 行挂接指南

### 5.1 公开 / 用户端接口

| 方法与路径 | 鉴权要求 | 功能说明 |
|---|---|---|
| `GET /api/v1/entitlement/matrix` | 可选/用户登录 | 获取当前账号视角的 46 项全量功能解锁状态矩阵（支持 `?tier=` 与 `?group=` 过滤），返回中文标签与当前 `desktopPolicy` |
| `POST /api/v1/entitlement/check` | 可选/用户登录 | 单功能准入探测（`{"featureId":"combat-prompt","enforce":false}`；传 `enforce:true` 时未授权直接返回 `402`） |
| `POST /api/v1/entitlement/session-token` | 必须登录 | 签发 L3 滚动短效会话令牌（最长 15 分钟，绑定 `userId + machineId + nonce`） |
| `POST /api/v1/entitlement/cloud-exec` | 必须登录 | 云端核心资产受控内存执行接口：按 `assetId` + `params` 执行权限校验 → L3 令牌校验 → 防爬限流(`429`) → 内存解密渲染 → L3 隐形水印注入 → `no-store` 下发 |

### 5.2 管理员后台接口（严格 `RequireAdmin`：未登录 `401` / 非管理员 `403`）

| 方法与路径 | 鉴权要求 | 功能说明 |
|---|---|---|
| `GET / POST /api/v1/admin/entitlement/rules` | **仅管理员** | 查询全部 46+ 功能规则；热修改单个或批量功能的 `unlockTier`、`cloudCoreProtected`、`allowTrialOverride`、`enabled`，或一键重置默认矩阵 |
| `GET / POST /api/v1/admin/anticrack/config` | **仅管理员** | 查看当前 `L1`/`L2`/`L3` 安全配置与最近 50 条防爬风控告警；实时切换防破解等级与限流/水印/桌面壳策略 |
| `GET / POST / DELETE /api/v1/admin/anticrack/vault` | **仅管理员** | 列出 CloudVault 资产元数据（绝不暴露明文或密文）；AES-256-GCM 加密上传/更新或删除云端核心商业资产 |
| `POST /api/v1/admin/anticrack/trace-watermark` | **仅管理员** | 粘贴疑似外泄文本，1 秒提取并验签隐形零宽水印，精准锁定泄密 `userId`、`machineId` 与时间 |

### 5.3 总控 `cmd/core-engine/main.go` 极简 2 行挂接示例

```go
// 1) 初始化服务并注册用户/管理员路由
entSvc, _ := entitlement.NewService(entitlement.Config{DataDir: cfg.DataDir})
entSvc.RegisterRoutes(mux, entitlementOpts)

// 2) 在 HTTP 网关中间件链中挂接全局 3 层权限拦截与 L2/L3 防破解守卫
handler := entSvc.EnforceMiddleware(entitlementOpts)(mux)
```
