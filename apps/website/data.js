/* 花花工具箱官网 · 软件目录与商业策略数据
 * 数据来源：services/core-engine/internal/catalog/tools.go + entitlement/matrix.go + membership/engine.go
 * unlockTier:
 *   - 'free_forever'    永久免费（不扣试用次数，下载即用）
 *   - 'trial_then_paid' 试后付费（每机免费试用，耗尽后需会员/一机一码/积分）
 *   - 'paid_only'       付费专享（核心商业功能，未付费拦截 402 FEATURE_LOCKED_PAID_ONLY）
 * standalone: true 表示支持独立下载，可由管理员在后台或官网前台策略面板自由开关
 * tier: 'free' | 'pro' | 'studio' 表示对应建议会员等级
 */
window.HH = window.HH || {};

HH.brand = {
  name: '花花工具箱',
  version: '6.0',
  mascot: '金渐层小猫 · 花花',
  pluginsCount: 108,
  petsCount: 478
};

HH.groups = [
  { id: 'core', name: '核心工作台', en: 'Workspace', icon: '⌂', color: '#D9822B', desc: '串联立项排期、剧集台账、Skill 流程规范、逐帧审片、成本核算与团队通讯，统一掌控整部剧的进度与预算。' },
  { id: 'edit', name: '剪辑与成片', en: 'Editing', icon: '✂', color: '#E85D75', desc: '有理数帧精确时间线、离线语音粗剪、横竖屏同步分集与剪映草稿批量拆合，让日更交付稳定可控。' },
  { id: 's831', name: '831 助手与剧本', en: 'Script', icon: '📖', color: '#7C5CFF', desc: '面向短剧制片流程的 831 自动化套件：挂机续点下载、分镜时长排班与角色/场景资产精准归档。' },
  { id: 'ai', name: 'AI 创作与音频', en: 'AI Studio', icon: '✦', color: '#12A672', desc: '内置 108 个多模态模型接口：Seedance 打戏分镜编排、角色一致性资产、VoxCPM 情感配音与智能去字幕。' },
  { id: 'eco', name: '生态与管理', en: 'Ecosystem', icon: '🐾', color: '#3B82F6', desc: '多端协同桌宠提醒、新人半小时上手教程、团队休闲空间与企业级权限管理中心。' }
];

HH.mainPackage = {
  name: '花花工具箱 全功能套件',
  file: 'HuahuaToolbox-Setup-x64.exe',
  url: '../../build/dist/HuahuaToolbox-Setup-x64.exe',
  size: '约 8.5 MB',
  ver: '正式版',
  date: '2026-12-05',
  sha256: '', // 实时优先从 /api/v1/site/public-info 动态同步服务端最新安装包 SHA-256 与精确体积
  sha: 'SHA-256 增量校验 · 坏包熔断',
  os: 'Windows 10 1809+ / Windows 11 · x64'
};

HH.tools = [
  /* ───────────── 1. 核心工作台 (15 项) ───────────── */
  { id: 'home', g: 'core', name: '工具首页', icon: '⌂', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.0.0', size: '内置', mock: 'dash',
    tagline: '打开即是你的一天：概览、计时、常用工具一屏掌握。',
    desc: '工具首页把今日工作概览、薪资计时卡、常用工具收藏与本机运行库状态监控放在同一块画布上。支持拖拽排序常用工具，运行库缺失时会以红点提醒并给出一键修复入口。',
    feats: ['薪资计时卡：上下班自动计时并估算当日收入', '常用工具：拖拽排序、按使用频率自动推荐', '运行库体检：FFmpeg / WebView2 / VC++ 实时状态', '白天暖纸与黑夜深炭护眼双模式秒切'] },
  { id: 'membership-center', g: 'core', name: '会员与积分中心', icon: '💎', badge: 'NEW', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.0.0', size: '内置', mock: 'wallet',
    tagline: '双桶积分账本，每一分算力花在哪里都清清楚楚。',
    desc: '全新的会员中心采用“会员积分 + 永久积分”双桶账本，消费前预冻结、成功后结算、失败自动解冻退回。登录云端后可签发 Ed25519 签名的离线租约，出差断网也能识别你的会员权益。',
    feats: ['四档会员：免费 / 月卡 / 年卡 / 团队旗舰', '双桶账本：会员积分优先扣、永久积分兜底', '消费预冻结明细，失败任务自动退款', '离线租约 OfflineLease：防篡改 Ed25519 验签'] },
  { id: 'recharge-center', g: 'core', name: '充值与卡密兑换', icon: '💳', badge: '五渠道', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.0.0', size: '内置', mock: 'wallet',
    tagline: '微信、支付宝、易支付、虎皮椒、ZhiFuFM 五渠道直充。',
    desc: '服务端定价的不可变订单，杜绝前端改价。支持积分加油包、会员直购与卡密兑换三种方式，网页端与 Windows 工具箱账号互通，支付回调均经过真实签名校验并写入对账后台。',
    feats: ['五大真实支付渠道，异步回调验签', '积分加油包最高加赠 25%', '卡密批量生成与一次性兑换', '官网与桌面客户端统一账本实时到账'] },
  { id: 'yingce-collab-canvas', g: 'core', name: '无限画布（多人协作）', icon: '▧', badge: '协作升级', unlockTier: 'paid_only', tier: 'pro', credit: true, standalone: false, cloudCoreProtected: true, ver: '2.0.0', size: '内置', mock: 'canvas',
    tagline: '一张无限大的画布，整个剧组同时在上面编排镜头。',
    desc: '基于影策个人版全面升级：局域网或云端多人实时光标感知、节点锁防冲突、邀请码进房、快照回滚。节点可直接调用 108 个多模态图像 / 视频 / 语音模型插件生成内容。',
    feats: ['实时光标与选区感知，谁在改什么一目了然', '节点锁 + 快照回滚，误操作一键还原', '108 个多模态模型插件节点直接生成', '席位配额：月卡 8 人 / 年卡 16 人 / 旗舰 50 人'] },
  { id: 'team-chat', g: 'core', name: '即时聊天 2.0', icon: '💬', badge: '零卡顿', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '2.0.0', size: '内置', mock: 'chat',
    tagline: '十万条消息依然丝滑滚动的团队聊天。',
    desc: 'WebSocket 实时流 + 本地索引 + 虚拟视口列表，消息再多也不卡。支持全员群、自定义群与私聊，图片、语音、视频可直接预览；服务端防作弊骰子让午休互动更公平。',
    feats: ['虚拟视口列表：10 万条消息零卡顿', '严格 ACL 权限与 WAL 日志防丢消息', '富媒体：图片 / 语音 / 视频内联预览', '服务端防作弊骰子与群互动'] },
  { id: 'personal-memo', g: 'core', name: '个人与团队备忘录', icon: '📝', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.0.0', size: '内置', mock: 'doc',
    tagline: '随手记下灵感，团队共享也能一键撤回。',
    desc: '富文本编辑、粘贴贴图、PDF 预览，输入时防抖自动保存，再也不用担心忘记 Ctrl+S。团队备忘录支持共享与撤回，适合记录剧集交接要点。',
    feats: ['富文本 + 贴图 + PDF 内嵌预览', '防抖自动保存，断电不丢稿', '团队共享与撤回', '全文检索与标签分组'] },
  { id: 'drama-metrics', g: 'core', name: '剧集数据日报', icon: '📈', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.0.0', size: '内置', mock: 'chart',
    tagline: '收藏、热度、预约，一条曲线看懂剧集走势。',
    desc: '追踪红果平台剧集的收藏、热度与预约数据，自动生成历史曲线与日环比。数据保存在本机独立台账，可导出为表格用于周报复盘。',
    feats: ['收藏 / 热度 / 预约三指标追踪', '历史曲线与日环比自动计算', '本机独立台账，数据不出门', '一键导出 Excel 周报'] },
  { id: 'daily-work', g: 'core', name: '今日工作任务', icon: '📌', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.0.0', size: '内置', mock: 'list',
    tagline: '上午做什么、下午交什么，清单式排期。',
    desc: '按上下午拆分的排期清单，每项任务可标记核对状态。本地模式自己用，团队模式下组长可以统一查看进度。',
    feats: ['上下午双栏排期', '核对状态：待办 / 进行中 / 已核对', '本地 / 团队双模记录', '每日自动归档历史'] },
  { id: 'drama-registry', g: 'core', name: '剧集协作台账', icon: '■', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.0.0', size: '内置', mock: 'table',
    tagline: '每部剧谁负责、做到哪、交付了没，一张台账说清楚。',
    desc: '登记剧集进度、成员分工与资产交付状态，支持按剧集 / 成员 / 状态多维筛选，交付节点自动提醒。',
    feats: ['剧集进度登记与里程碑', '成员分工与工作量统计', '资产交付状态追踪', '逾期节点自动提醒'] },
  { id: 'review-workspace', g: 'core', name: '审片工作台', icon: '🎬', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.0.0', size: '内置', mock: 'video',
    tagline: '逐帧打点批注，返修意见不再口头传达。',
    desc: '在视频任意帧上标注问题并附上文字说明，生成返修清单；剪辑师修改后逐条核验关闭，审片流程完整可追溯。',
    feats: ['逐帧批注与画面圈选', '问题打点自动生成返修清单', '返修状态逐条核验', '批注导出为 PDF / 表格'] },
  { id: 'cost-ledger', g: 'core', name: '剧集费用核算', icon: '💰', badge: '成本日报', unlockTier: 'trial_then_paid', tier: 'pro', standalone: false, cloudCoreProtected: false, ver: '6.0.0', size: '内置', mock: 'chart',
    tagline: '算力、生视频、配音、人力，每部剧的成本实时汇总。',
    desc: '按组管理剧集算力 / 生视频 / 配音 / 人力成本明细，全剧集金额汇总扫描，标记异常重试造成的浪费，并每日导出成本核算日报。',
    feats: ['四类成本分组记账', '全剧集金额一键汇总扫描', '异常重试标记，揪出浪费', '每日成本核算日报导出'] },
  { id: 'bug-feedback', g: 'core', name: 'Bug 反馈与回执中心', icon: '🐞', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.0.0', size: '内置', mock: 'list',
    tagline: '遇到问题一键反馈，处理进度主动推送给你。',
    desc: '填写问题简述与复现步骤，系统自动附带环境诊断摘要与截图。管理员处理后，回执会自动推送提醒到你的工具箱。',
    feats: ['问题简述 + 复现步骤模板', '自动采集环境诊断摘要', '截图一键附带', '处理回执自动推送'] },
  { id: 'nas-files', g: 'core', name: 'NAS 与共享文件中心', icon: '🖧', unlockTier: 'trial_then_paid', tier: 'studio', standalone: false, cloudCoreProtected: false, ver: '6.0.0', size: '内置', mock: 'grid',
    tagline: '团队素材、剧集交接文件，沙箱保护下安全共享。',
    desc: '受沙箱根目录严格保护的团队共享素材浏览，支持剧集交接文件上传下载，并提供群晖 QuickConnect / SMB 映射指引。',
    feats: ['沙箱根目录，杜绝越权访问', '大文件断点上传下载', 'QuickConnect / SMB 映射向导', '素材缩略图快速预览'] },
  { id: 'overseas-drama-ranking', g: 'core', name: '海外剧榜单分析', icon: '🌍', badge: '四维 BI', unlockTier: 'paid_only', tier: 'pro', standalone: false, cloudCoreProtected: true, ver: '6.0.0', size: '内置', mock: 'heat',
    tagline: '平台 × 集数 × 时长 × 主题，四维交叉找到下一部爆款。',
    desc: '覆盖主流海外短剧平台，从平台、集数、时长、主题四个维度做交叉分析，热力矩阵直观呈现蓝海题材。支持 CSV / JSON 批量导入与选品报表导出。',
    feats: ['四维交叉分析', '题材热力矩阵', 'CSV / JSON 批量导入', '选品报表一键导出'] },
  { id: 'skill-hub', g: 'core', name: 'Skill 技能库与流程规范', icon: '🧩', badge: '一键入画布', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.0.0', size: '内置', mock: 'flow',
    tagline: '自由上传 Skill 与制作流程规范 SOP，一键合成节点图导入影策无限画布。',
    desc: '集中沉淀短剧与漫剧团队的 Skill 技能包与标准制作流程规范（SOP），支持 .zip / .md / .json 格式打包下载，并可将整套工作流一键合成为节点图导入影策无限画布执行。',
    feats: ['自由上传 Skill 技能包与制作流程 SOP', '支持 .zip / .md / .json 一键打包下载', '一键合成节点图直通影策无限画布', '社区免费模板 + 云端商业 SOP 分级管控'] },

  /* ───────────── 2. 剪辑与成片 (12 项) ───────────── */
  { id: 'huahua-edit', g: 'edit', name: '花花剪辑', icon: '✂', badge: '帧精确', unlockTier: 'paid_only', tier: 'pro', credit: true, standalone: true, cloudCoreProtected: true, ver: '3.2.0', size: '48.6 MB', mock: 'timeline',
    tagline: '有理数帧精确的多轨时间线，专为短剧而生。',
    desc: '采用整数有理数 RationalTime 计时，彻底告别 23.976 / 29.97 帧率下的累计漂移。音画显式编组、中英双语字幕轨、撤销重做命令栈，完成后可直接导出剪映草稿继续精修。',
    feats: ['RationalTime 帧精确，长片零漂移', '多轨时间线 + 音画显式编组', '中英双语字幕轨', '一键导出剪映草稿'] },
  { id: 'codex-edit', g: 'edit', name: 'Codex 实时剪辑工作台', icon: '⚡', unlockTier: 'paid_only', tier: 'pro', credit: true, standalone: false, cloudCoreProtected: true, ver: '6.0.0', size: '内置', mock: 'chat',
    tagline: '和 AI 聊着天就把初剪做完了。',
    desc: '通过 MCP 智能体对话完成初剪：自动挑选重复镜头中的最佳一条、自动配乐与音效，并在换段处给出复核提示。',
    feats: ['对话式初剪指令', '重复镜头自动优选', '自动配乐与音效铺设', '换段复核提示'] },
  { id: 'drama-roughcut', g: 'edit', name: '剧集粗剪（含海外漫剧）', icon: '🎞', unlockTier: 'paid_only', tier: 'pro', credit: true, standalone: true, cloudCoreProtected: true, ver: '2.4.1', size: '312 MB', mock: 'timeline',
    tagline: '离线语音对齐，一键生成横竖屏剪映草稿。',
    desc: '基于 FunASR 离线语音对齐自动粗剪；海外漫剧采用双英文模型匹配中英字幕。可同时生成 9:16 与 16:9 两套剪映草稿。安装包内含离线语音模型。',
    feats: ['FunASR 离线对齐，无需联网', '海外双英文模型字幕匹配', '9:16 / 16:9 双画幅草稿', '内置离线模型，开箱即用'] },
  { id: 'production-workflow', g: 'edit', name: '剧集制作工作流', icon: '🏭', unlockTier: 'paid_only', tier: 'pro', standalone: false, cloudCoreProtected: true, ver: '6.0.0', size: '内置', mock: 'flow',
    tagline: '分集、封面、预告、推剧，一条流水线全部产出。',
    desc: '2K 横竖屏分集、PSD 独立封面、预告片与推剧素材一次产出，支持仅裁剪无封面模式。任务中断后可断点续作，不必从头再来。',
    feats: ['2K 横竖屏同步分集', 'PSD 独立封面合成', '预告 / 推剧素材自动生成', '断点续作'] },
  { id: 'series-workflow', g: 'edit', name: '剧集分集工作流', icon: '🎞', unlockTier: 'paid_only', tier: 'pro', standalone: false, cloudCoreProtected: true, ver: '6.0.0', size: '内置', mock: 'flow',
    tagline: '只想快速分集裁剪？用这个轻量版就够了。',
    desc: '独立的快速分集与画幅裁剪工作流，与剧集制作工作流共享底层帧精确引擎，参数更少、出片更快。',
    feats: ['快速分集', '画幅裁剪预设', '共享帧精确引擎', '批量队列处理'] },
  { id: 'smart-mix', g: 'edit', name: '智能混剪', icon: '🔀', unlockTier: 'paid_only', tier: 'pro', standalone: true, cloudCoreProtected: true, ver: '1.8.0', size: '36.2 MB', mock: 'timeline',
    tagline: '多素材去重、卡点、高光拼装，投流素材批量产出。',
    desc: '导入多段素材，自动去重相似镜头，按音乐节奏卡点，并挑选高光片段拼装成片，适合投流素材的批量生产。',
    feats: ['相似镜头智能去重', '音乐节奏自动卡点', '高光片段识别拼装', '批量变体输出'] },
  { id: 'jianying-batch', g: 'edit', name: '剪映一键处理', icon: '🎯', unlockTier: 'trial_then_paid', tier: 'pro', standalone: false, cloudCoreProtected: false, ver: '6.0.0', size: '内置', mock: 'list',
    tagline: '剪映草稿离线批量识别与处理。',
    desc: '适配剪映 6.0.1.11779 草稿格式，离线完成草稿解析与批量识别，省去逐个打开草稿的时间。',
    feats: ['适配剪映 6.0.1.11779', '草稿离线解析', '批量识别处理', '处理结果核对表'] },
  { id: 'jianying-draft-split', g: 'edit', name: '剪映草稿分集', icon: '📂', unlockTier: 'trial_then_paid', tier: 'pro', standalone: true, cloudCoreProtected: false, ver: '1.5.2', size: '8.4 MB', mock: 'list',
    tagline: '一个大草稿，自动拆成逐集小草稿。',
    desc: '扫描集与集之间的接缝，自动合并 1-2 秒的续段，逐集生成独立剪映草稿并输出核对表。支持独立拆包下载，每机可免费试用。',
    feats: ['集段接缝自动扫描', '1-2 秒续段智能合并', '逐集独立草稿生成', '输出核对表'] },
  { id: 'jianying-draft-library', g: 'edit', name: '剪映草稿共享库', icon: '🗄', unlockTier: 'trial_then_paid', tier: 'studio', standalone: false, cloudCoreProtected: false, ver: '6.0.0', size: '内置', mock: 'grid',
    tagline: '团队共享草稿，SHA-256 校验确保一字节不差。',
    desc: '把草稿上传到团队共享库，同事一键还原到本机。上传与还原均进行 SHA-256 校验，缺失素材会被安全回收提示。',
    feats: ['SHA-256 校验上传 / 还原', '缺素材安全回收', '版本历史', '团队权限控制'] },
  { id: 'first-frame', g: 'edit', name: '首帧封面替换', icon: '🖼', unlockTier: 'trial_then_paid', tier: 'pro', standalone: true, cloudCoreProtected: false, ver: '2.1.0', size: '12.3 MB', mock: 'grid',
    tagline: '几百集视频的首帧封面，一分钟全部替换。',
    desc: '批量高速首帧注入，按连续编号自动匹配封面图与视频，不重新编码视频，速度极快。支持独立下载与每机免费试用。',
    feats: ['首帧注入，无需重编码', '连续编号自动匹配', '批量高速处理', '处理前后对比预览'] },
  { id: 'video-border-detector', g: 'edit', name: '视频黑边检测器', icon: '⬛', unlockTier: 'trial_then_paid', tier: 'pro', standalone: true, cloudCoreProtected: false, ver: '1.3.0', size: '9.7 MB', mock: 'video',
    tagline: '交付前扫一遍，黑帧黑边无处可藏。',
    desc: '自动扫描视频中的黑帧与黑边，生成问题报告并精确定位时间点，避免成片因黑边被平台打回。支持独立下载与免费试用。',
    feats: ['黑帧 / 黑边双重扫描', '问题时间点精确定位', '扫描报告导出', '文件夹批量检测'] },
  { id: 'video-sequence-rename', g: 'edit', name: '视频顺序重命名', icon: '🔢', unlockTier: 'free_forever', tier: 'free', standalone: true, cloudCoreProtected: false, ver: '1.2.4', size: '3.1 MB', mock: 'list',
    tagline: '第1集、第10集、第2集？自然排序一键改对。',
    desc: '按自然章节顺序排序（第 2 集排在第 10 集之前），并规范化批量改名，支持自定义前缀、位数补零与撤销。永久免费独立工具，体积仅 3.1 MB。',
    feats: ['自然章节排序', '自定义命名模板', '位数补零', '改名可撤销'] },

  /* ───────────── 3. 831 助手与剧本 (6 项) ───────────── */
  { id: '831-episode-download', g: 's831', name: '剧集下载 & 定时续点', icon: '⬇', unlockTier: 'paid_only', tier: 'pro', credit: true, standalone: false, cloudCoreProtected: false, ver: '6.0.0', size: '内置', mock: 'list',
    tagline: '下班挂机，失败的任务会自己续上。',
    desc: '剧集批量下载、7.2 分镜时长统计、定时生视频，失败任务持续自动续点，第二天来上班就能看到完整结果。',
    feats: ['剧集批量下载', '7.2 分镜时长统计', '定时生视频任务', '失败持续自动续点'] },
  { id: '831-add-script', g: 's831', name: '添加剧本', icon: '➕', unlockTier: 'trial_then_paid', tier: 'pro', standalone: false, cloudCoreProtected: false, ver: '6.0.0', size: '内置', mock: 'doc',
    tagline: '场次结构上传，分镜解析自动校验。',
    desc: '上传剧本后自动识别场次结构并解析分镜，格式不规范处会标红提示，减少后续返工。',
    feats: ['场次结构识别', '分镜自动解析', '格式校验标红', '批量导入'] },
  { id: '831-batch-analysis', g: 's831', name: '批量分析', icon: '📊', unlockTier: 'paid_only', tier: 'pro', standalone: false, cloudCoreProtected: true, ver: '6.0.0', size: '内置', mock: 'chart',
    tagline: '每人 30 / 35 分钟，自动分组不重叠。',
    desc: '把整部剧按每人 30 或 35 分钟连续不重叠地自动分组，并核验总时长，分工再也不用手算。',
    feats: ['连续不重叠分组', '30 / 35 分钟预设', '总时长核验', '分组结果导出'] },
  { id: '831-asset-upload', g: 's831', name: '批量上传资产图', icon: '🖼', unlockTier: 'paid_only', tier: 'pro', standalone: false, cloudCoreProtected: false, ver: '6.0.0', size: '内置', mock: 'grid',
    tagline: '角色、场景、道具图，按名字自动对号入座。',
    desc: '按命名规范自动相似度匹配角色图 / 场景图 / 道具图，SHA-256 去重后进入批量上传队列并逐项核验。',
    feats: ['命名相似度自动匹配', 'SHA-256 去重', '批量上传队列', '逐项结果核验'] },
  { id: '831-script-download', g: 's831', name: '831 剧本一键下载', icon: '📥', unlockTier: 'trial_then_paid', tier: 'pro', standalone: false, cloudCoreProtected: false, ver: '6.0.0', size: '内置', mock: 'doc',
    tagline: '整部剧本按章节归档导出。',
    desc: '一键下载整剧剧本，按章节自动拆分归档，支持导出 Word / TXT。',
    feats: ['整剧一键下载', '按章节自动归档', 'Word / TXT 导出', '下载历史记录'] },
  { id: 'script-viewer', g: 's831', name: '剧本查看器', icon: '📖', unlockTier: 'free_forever', tier: 'free', standalone: true, cloudCoreProtected: false, ver: '1.6.0', size: '5.8 MB', mock: 'doc',
    tagline: '多章节高亮阅读，按角色检索台词。',
    desc: '为剧本阅读优化的独立查看器：多章节目录、角色台词高亮、按角色检索与双版本对照。永久免费独立工具。',
    feats: ['多章节目录导航', '角色台词高亮', '按角色检索台词', '双版本对照阅读'] },

  /* ───────────── 4. AI 创作与音频 (8 项) ───────────── */
  { id: 'combat-prompt', g: 'ai', name: '打戏提示词', icon: '⚔', unlockTier: 'paid_only', tier: 'pro', credit: true, standalone: true, cloudCoreProtected: true, ver: '1.4.0', size: '6.5 MB', mock: 'doc',
    tagline: '一句剧情，生成 Seedance 2.0 连续动作分镜。',
    desc: '输入剧情事件，自动编排动作节点并拆分为每段 ≤15 秒的连续分镜提示词，适配 Seedance 2.0。核心词库云端加密保护，付费会员或激活码即可解锁使用。',
    feats: ['动作编舞自动编排', '≤15 秒连续分镜拆分', '适配 Seedance 2.0', '核心动作词库云端加密流式执行'] },
  { id: 'bgm-recommender', g: 'ai', name: 'BGM 智能推荐', icon: '🎵', unlockTier: 'paid_only', tier: 'pro', credit: true, standalone: false, cloudCoreProtected: true, ver: '6.0.0', size: '内置', mock: 'wave',
    tagline: '分析情绪和节奏，为每场戏找到对的音乐。',
    desc: '分析画面与台词的情绪、节奏，从本地曲库与在线曲库中匹配最合适的背景音乐，并给出入点建议。',
    feats: ['情绪 / 节奏分析', '本地 + 在线曲库匹配', '入点建议', '一键插入时间线'] },
  { id: 'ai-manga-assistant', g: 'ai', name: 'AI 漫剧助手', icon: '🎨', unlockTier: 'paid_only', tier: 'pro', credit: true, standalone: false, cloudCoreProtected: true, ver: '6.0.0', size: '内置', mock: 'canvas',
    tagline: '角色一致性资产，分镜提示词一键插入。',
    desc: '管理漫剧角色的一致性资产（三视图、表情、服装），在分镜中快速插入对应提示词，保证角色全剧不走样。',
    feats: ['角色一致性资产库', '三视图 / 表情 / 服装管理', '分镜提示词快速插入', '多模型适配'] },
  { id: 'cover-generator', g: 'ai', name: '剧集封面生成', icon: '🖌', unlockTier: 'trial_then_paid', tier: 'pro', credit: true, standalone: false, cloudCoreProtected: false, ver: '6.0.0', size: '内置', mock: 'grid',
    tagline: 'PSD 模板联动，AI 批量生成剧集海报。',
    desc: '联动 PSD 模板图层，AI 生成主视觉后自动套版，批量输出不同尺寸的剧集海报与封面。',
    feats: ['PSD 模板图层联动', 'AI 主视觉生成', '多尺寸批量输出', '标题字体自动排版'] },
  { id: 'tts-studio', g: 'ai', name: 'TTS 配音（VoxCPM）', icon: '🎙', unlockTier: 'paid_only', tier: 'pro', credit: true, standalone: true, cloudCoreProtected: true, ver: '2.0.3', size: '1.2 GB', mock: 'wave',
    tagline: '十秒参考音，克隆出会演戏的声音。',
    desc: '基于 VoxCPM 的参考音色克隆，多角色情感配音，波形实时预览。独立安装包内含本地推理模型，支持 GPU 加速。',
    feats: ['10 秒参考音色克隆', '多角色情感配音', '波形实时预览', '本地 GPU 加速推理'] },
  { id: 'copywriting', g: 'ai', name: '文案处理', icon: '✍', unlockTier: 'trial_then_paid', tier: 'pro', standalone: true, cloudCoreProtected: false, ver: '1.9.0', size: '4.2 MB', mock: 'doc',
    tagline: '台词提取、字幕清洗、Word 导出一条龙。',
    desc: '从 7.2 剧本中提取台词，清洗字幕中的多余符号与时间码，并导出为排版规范的 Word 文档。支持独立拆包下载与每机试用。',
    feats: ['7.2 台词提取', '字幕清洗去杂', 'Word 规范导出', '批量文件处理'] },
  { id: 'subtitle-removal', g: 'ai', name: '去字幕工具', icon: '🧼', unlockTier: 'paid_only', tier: 'pro', credit: true, standalone: true, cloudCoreProtected: false, ver: '1.7.0', size: '286 MB', mock: 'video',
    tagline: '框选字幕区域，AI 擦除并重绘画面。',
    desc: '框选视频硬字幕区域，AI 自动擦除并重绘背景，适合二次剪辑与海外发行。支持本地 GPU 或云端算力。',
    feats: ['字幕区域智能识别', 'AI 背景重绘', '本地 GPU / 云端双模式', '批量队列处理'] },
  { id: 'audio-library', g: 'ai', name: '音乐音效库 & 洛雪音乐', icon: '🎧', unlockTier: 'trial_then_paid', tier: 'pro', standalone: true, cloudCoreProtected: false, ver: '2.2.0', size: '24.8 MB', mock: 'wave',
    tagline: '波形秒级试听，分类检索海量音效。',
    desc: '本地音效按分类管理，波形秒级试听，拖拽即可放入剪辑软件；接入洛雪音乐在线检索。支持独立拆包下载。',
    feats: ['波形秒级试听', '分类标签检索', '拖拽到剪辑软件', '洛雪音乐在线接入'] },

  /* ───────────── 5. 生态与管理 (4 项) ───────────── */
  { id: 'desktop-pet', g: 'eco', name: '花花桌宠 & 鲸鱼娘', icon: '🐾', unlockTier: 'free_forever', tier: 'free', standalone: true, cloudCoreProtected: false, ver: '3.0.0', size: '18.5 MB', mock: 'pet',
    tagline: '金渐层小猫花花领衔，478 位桌宠角色透明置顶陪你剪片。',
    desc: '原生分层透明窗口桌面宠物，由招牌金渐层小猫花花领衔，内置 478 位角色自由切换、自由缩放、按需加载资源不占内存，并可与工具箱任务联动报喜提醒。永久免费独立下载。',
    feats: ['金渐层小猫花花 + 478 位角色自由切换', '透明置顶、鼠标穿透不挡剪辑', '自由缩放，按需加载极低内存', '与工具箱导出任务联动提醒'] },
  { id: 'entertainment-suite', g: 'eco', name: '游戏大厅 / 花花影视 / Piik 共享', icon: '🎮', unlockTier: 'free_forever', tier: 'free', standalone: true, cloudCoreProtected: false, ver: '2.5.0', size: '42.1 MB', mock: 'game',
    tagline: '午休来一局斗地主，排行榜见。',
    desc: '三人斗地主、大富翁桌游、坦克大战、贪吃蛇、2048、消消乐、俄罗斯方块，全部带团队排行榜；另有花花影视与局域网屏幕共享 Piik。永久免费独立下载。',
    feats: ['7 款小游戏 + 团队排行榜', '三人联机斗地主', '花花影视播放器', 'Piik 局域网屏幕共享'] },
  { id: 'usage-guide', g: 'eco', name: '新电脑使用教程', icon: '📘', unlockTier: 'free_forever', tier: 'free', standalone: true, cloudCoreProtected: false, ver: '6.0.0', size: '15.6 MB', mock: 'doc',
    tagline: '新同事入职第一天，跟着教程半小时上手。',
    desc: '离线图文交互式《花花工具箱新电脑开箱与全流程使用教程》，涵盖一机一码激活、831 助手、剪映配置与自检清单。永久免费独立下载。',
    feats: ['离线图文交互教程', '一机一码激活指引', '剪映配置手把手', '开箱自检清单'] },
  { id: 'admin-settings', g: 'eco', name: '管理员后台 & 环境设置', icon: '⚙', badge: '双模管控', unlockTier: 'free_forever', tier: 'studio', standalone: false, cloudCoreProtected: false, ver: '6.0.0', size: '内置', mock: 'table',
    tagline: '付费策略、支付渠道、公告、防破解，一个后台全部管住。',
    desc: '实时勾选全部 45 项工具的永久免费 / 试后付费 / 付费专享与独立下载上架策略；支持五大支付渠道 AES-GCM 加密配置、防机器人风控、系统公告与账号权限秒级撤销。',
    feats: ['45 项工具付费与上架策略热更新', '支付密钥 AES-GCM 加密与收款去向路由', '账号风控与权限秒级撤销', '本机 / 云端双模切换'] }
];

HH.plans = [
  { id: 'free', productId: '', planTier: 'free', name: '免费体验版', price: 0, bonusFen: 0, unit: '永久免费', points: '100 体验积分', discount: '原价', editors: 2, tasks: 2,
    feats: ['{free} 项永久免费工具全开放', '{trial} 项工具支持每机免费试用', '{freeSA} 款免费独立软件随意下载', '自备 API Key 本地零扣分'] },
  { id: 'pro_m', productId: 'sub_pro_m', planTier: 'pro_monthly', name: '个人专业 · 月卡', price: 39, bonusFen: 0, unit: '/ 月', points: '每月 1,000 积分', discount: '9.0 折', editors: 8, tasks: 6,
    feats: ['解锁全部 {total} 项专业工具与独立安装包', '全平台 AI 算力 9.0 折', '8 人实时画布协作房间', 'Web 与桌面端统一账单实时同步'] },
  { id: 'pro_y', productId: 'sub_pro_y', planTier: 'pro_yearly', name: '个人专业 · 年卡', price: 329, bonusFen: 3000, unit: '/ 年', points: '15,000 年度积分', discount: '8.0 折', editors: 16, tasks: 12, hot: true,
    feats: ['包含月卡全部权益 · 额外赠送 ¥30 赠金', '全平台 AI 算力 8.0 折', '16 人实时画布协作房间', '优先算力队列 + 离线 30 天租约'] },
  { id: 'studio', productId: 'sub_studio', planTier: 'studio_flagship', name: '团队旗舰工作室', price: 999, bonusFen: 10000, unit: '/ 年', points: '60,000 团队积分池', discount: '7.5 折', editors: 50, tasks: 32,
    feats: ['解锁全部团队旗舰与对账管理 · 额外赠送 ¥100 赠金', '全平台 AI 算力 7.5 折', '50 人大型团队画布实时协同', '专属收款路由与组长席位管理'] }
];

HH.packs = [
  { id: 'pack_30', name: '300 积分加油包', price: 30, points: 300, bonusPoints: 30, bonus: '+30 积分', bonusFen: 300, badge: '立赠 ¥3' },
  { id: 'pack_98', name: '1,000 积分加油包', price: 98, points: 1000, bonusPoints: 180, bonus: '+180 积分', bonusFen: 1800, badge: '热门 · 赠 ¥18' },
  { id: 'pack_298', name: '3,200 积分加油包', price: 298, points: 3200, bonusPoints: 800, bonus: '+800 积分', bonusFen: 8000, badge: '超值 · 赠 ¥80' }
];

HH.payChannels = [
  { id: 'wechat_native', name: '微信支付', color: '#07C160' },
  { id: 'alipay', name: '支付宝', color: '#1677FF' },
  { id: 'epay', name: '易支付', color: '#FF7A45' },
  { id: 'xunhupay', name: '虎皮椒', color: '#F59E0B' },
  { id: 'zhifufm', name: 'ZhiFuFM', color: '#7C5CFF' }
];

HH.models = ['OpenAI', 'Gemini', 'Veo', 'Imagen', 'Claude', 'DeepSeek', 'Kimi', '通义千问', '通义万相', '豆包 Seedance', 'Seedream', '即梦', '可灵 Kling', '海螺 MiniMax', 'Vidu', 'Runway', 'Luma', 'Pika', 'PixVerse', 'Flux', 'Midjourney', 'Stability', 'Ideogram', 'Recraft', '混元', '智谱 GLM', 'CogVideoX', 'Grok', 'Mistral', 'Ollama', 'vLLM', 'OpenRouter', 'SiliconFlow', 'Groq', 'Bedrock', 'Azure OpenAI', 'Firefly', 'RunningHub', 'fal.ai', 'Replicate'];

HH.accents = [
  { id: 'golden', name: '金渐层暖琥珀', swatch: '#E2952C' },
  { id: 'lilac', name: '淡雅丁香紫', swatch: '#7C5CFF' },
  { id: 'mint', name: '护眼翡翠绿', swatch: '#12A672' },
  { id: 'fog', name: '雾灰岩蓝', swatch: '#52627A' }
];

HH.changelog = [
  { ver: '6.0', date: '2026-12', title: '花花工具箱 6.0 正式版 · 全链路工业化升级', items: ['全量 45 项专业短剧/漫剧工具融合，串联剧本、831、无限画布、剪辑与交付', 'Web 端与 Windows 客户端全面打通：同一账号、同一套赠金余额、同一份实时账单', '支持微信扫码、Google 邮箱一键登录、手机验证码及五大真实支付通道', '全新充值赠金机制 + 白天暖纸 / 黑夜深炭双护眼视觉体系'] },
  { ver: '5.6.12', date: '2026-08', title: '海外漫剧与 831 套件', items: ['海外双英文模型字幕匹配', '831 定时续点与资产相似度上传', '剪映 6.0 草稿适配'] },
  { ver: '5.0.0', date: '2026-03', title: '花花桌宠生态与团队协作', items: ['478 位桌宠角色与任务报喜联动', '团队休闲大厅与实时排行榜', '多套护眼配色主题'] },
  { ver: '4.0.0', date: '2025-10', title: '影策画布首发', items: ['影策无限画布与节点编排', '108 个多模态模型插件协议', 'VoxCPM 情感配音工作室'] }
];

HH.faqs = [
  { q: '网页端和 Windows 桌面客户端是同一个账号与同一份账单吗？', a: '是的。无论你通过账号密码、手机验证码、微信扫码还是 Google 邮箱一键登录，Web 官网与 Windows 客户端共用完全相同的统一账号、会员等级、双桶积分、赠送金额余额以及同一份全端消费账单，任一端充值或消费都会毫秒级同步。' },
  { q: '充值赠送的积分和「赠送金额」怎么到账、在哪里查看？', a: '购买会员年卡、团队旗舰或任意积分加油包时，标注的赠送积分与赠送金额会在支付回调验签通过后自动计入你的账户。登录官网或客户端打开「统一账号中心 → 统一账单」，即可随时核对每笔实付、每笔获赠金额与网页/桌面端来源标记。' },
  { q: '哪些功能免费、哪些功能付费？', a: '全站 {total} 项工具清晰划分为「永久免费（当前 {free} 项）」「试后付费（当前 {trial} 项）」「付费专享（当前 {paid} 项）」三档。永久免费工具不限次使用，试后付费支持每机先试用后决定，付费专享开通专业会员即可全面解锁。' },
  { q: '独立软件和全功能套件有什么区别？', a: '全功能套件包含全部 {total} 项工具，统一登录、统一账单、数据无缝互通。独立软件是从套件中拆出来的轻量单品（当前开放 {standalone} 款），体积小、即下即用，且工程格式与主套件 100% 兼容。' },
  { q: '断网出差还能使用会员功能吗？', a: '可以。登录云端后客户端会自动缓存 Ed25519 防篡改离线租约：免费版 7 天、付费会员 30 天。断网期间本机引擎仍可离线验证你的会员权益与算力折扣。' },
  { q: '卸载会删掉我的画布、草稿和本地数据吗？', a: '不会。卸载程序严格按 SHA-256 托管清单仅移除程序本身，你的画布工程、团队聊天记录、剪映草稿与个人台账数据会被 100% 完整保留。' }
];
