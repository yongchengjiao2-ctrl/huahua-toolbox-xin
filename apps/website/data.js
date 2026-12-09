/* 花花工具箱官网 · 真实软件目录与商业策略数据 (v6.2)
 * 对齐桌面端真实工作流空间：apps/workspace-ui/src/registry/tools.ts + services/core-engine/internal/catalog/tools.go
 * unlockTier:
 *   - 'free_forever'    永久免费（不扣试用次数，安装即用）
 *   - 'trial_then_paid' 试后付费（每机免费试用，耗尽后需会员/一机一码/积分）
 *   - 'paid_only'       付费专享（核心商业功能，开通会员解锁）
 */
window.HH = window.HH || {};

HH.brand = {
  name: '花花工具箱',
  version: '6.8',
  mascot: '金渐层小猫 · 花花',
  pluginsCount: 108,
  petsCount: 478
};

HH.groups = [
  {
    id: 'preselect',
    name: '前期选片',
    en: 'PRE-SELECTION',
    icon: '⬇',
    color: '#FFB020',
    desc: '内置全能短剧无水印直连批量下载引擎，自动集数编号并一键送入去字幕或花花剪辑 Pro。'
  },
  {
    id: 'data',
    name: '数据汇总',
    en: 'DATA HUB',
    icon: '📊',
    color: '#F4B04A',
    desc: '红果与海外 TikTok 热榜直达、TK 商业数据分析、剧集数据日报、在制协作台账与今日排期任务。'
  },
  {
    id: 'create',
    name: '花花画布',
    en: 'HUAHUA CANVAS',
    icon: '🎨',
    color: '#A78BFA',
    desc: '内置完整影策画布引擎、秒开无中间页、独立大窗模式、站长统管通道与用户一键常用模型选择。'
  },
  {
    id: 'script',
    name: '831 工具箱',
    en: '831 TOOLBOX',
    icon: '📖',
    color: '#4F95FF',
    desc: '内置 831 工具箱网页采集与定时续点工作台、智能不重叠批量分组、分角色高亮剧本查看器与资产图批量上传。'
  },
  {
    id: 'aiedit',
    name: '花花剪辑',
    en: 'HUAHUA EDIT',
    icon: '✂',
    color: '#FF5E8A',
    desc: '全新多光标 AI 导演剪辑台（内置 4 大开源剪辑 Skills）、比例直建封面、VoxCPM 配音、云端音效库与去字幕。'
  },
  {
    id: 'post',
    name: '后期成片',
    en: 'POST PRODUCTION',
    icon: '🎬',
    color: '#2AD092',
    desc: '智能分集、批量去重混剪、首帧替换、视频重命名、剪映版本降级/外部盘零空间回连与帧级审片交付。'
  },
  {
    id: 'skills',
    name: '资产与 Skill',
    en: 'SKILLS',
    icon: '🧩',
    color: '#38BDF8',
    desc: '统一图像与音色资产库、Skill 技能规范库，支持 SOP 工作流一键合成节点图导入花花画布与 BGM 情绪推荐。'
  },
  {
    id: 'lounge',
    name: '休闲与账号生态',
    en: 'LOUNGE & ECO',
    icon: '🐾',
    color: '#FB923C',
    desc: '花花影视、洛雪音乐、单机小游戏与金渐层花花桌宠陪伴；集成好友建群聊天、双桶积分会员与新机使用教程。'
  }
];

HH.mainPackage = {
  name: '花花工具箱 客户端安装包',
  file: 'HuahuaToolbox-Setup-x64.exe',
  url: '../../build/dist/HuahuaToolbox-Setup-x64.exe',
  size: '62.0 MB',
  ver: 'v6.8.0 正式版',
  date: '2026-12-09',
  sha256: '', // 实时优先从 /api/v1/site/public-info 动态同步服务端最新安装包 SHA-256 与精确体积
  sha: 'SHA-256 增量校验 · 卸载保留个人数据',
  os: 'Windows 10 1809+ / Windows 11 · x64'
};

HH.tools = [
  /* ───────────── 0. 前期选片 · PRE-SELECTION ───────────── */
  { id: 'tiktok-drama-downloader', g: 'preselect', name: '全能短剧视频下载 3.1.0', short: '全能短剧下载', icon: '⬇', badge: '内置直连', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '3.1.0', size: '内置直连', mock: 'video',
    tagline: '打开即内置客户端：直连批量解析无水印高清短剧并自动集数编号，无需额外启动外部软件。',
    desc: '内置花花无水印直连批量下载客户端引擎，支持单集或剧集主页批量解析、01/02/03 自动编号归档，下载完一键送入去字幕或花花剪辑。',
    feats: ['内置客户端直连免外部启动器', '无水印高清短剧批量直连下载', '01 / 02 / 03 自动剧集归档编号', '一键流转至视频去字幕与花花剪辑'] },

  /* ───────────── 1. 数据汇总 · DATA HUB (8 项) ───────────── */
  { id: 'home', g: 'data', name: '工作台首页', short: '工作台首页', icon: '⌂', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.8.0', size: '内置', mock: 'dash',
    tagline: '今日工作概览、薪资计时、常用固定工具与运行库状态一屏掌握。',
    desc: '打开客户端即可查看今日排期、上下班薪资计时卡、自定义固定的常用创作工具与本机 FFmpeg / WebView2 运行库体检状态。',
    feats: ['上下班计时与当日薪资估算卡', '常用工具自由固定与拖拽排序', 'FFmpeg / WebView2 运行库实时体检', '深炭护眼与暖纸浅色双主题切换'] },
  { id: 'overseas-drama-ranking', g: 'data', name: '剧查查热榜 & 海外选品', short: '剧查查热榜', icon: '🌍', badge: '热榜·BI', unlockTier: 'paid_only', tier: 'pro', standalone: false, cloudCoreProtected: true, ver: '6.2.0', size: '内置', mock: 'heat',
    tagline: '红果与海外主流短剧平台热榜，四维交叉热力矩阵辅助立项选品。',
    desc: '聚合红果与海外短剧平台榜单走势，从平台、集数、时长、题材四维交叉分析蓝海赛道，支持 CSV / JSON 导入导出与在线听歌联动。',
    feats: ['红果与海外短剧平台实时热榜', '平台 × 题材 × 集数四维热力矩阵', 'CSV / JSON 选品数据批量导入', '一键导出立项选品分析报表'] },
  { id: 'drama-metrics', g: 'data', name: '剧集数据日报', short: '剧集数据日报', icon: '📈', badge: '实采曲线', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.2.0', size: '内置', mock: 'chart',
    tagline: '追踪收藏、热度与预约走势，自动绘制日环比曲线。',
    desc: '集中记录在播与待播剧集的收藏、热度、预约三大核心指标，自动生成历史趋势曲线与日环比变化，可一键导出周报复盘表格。',
    feats: ['收藏 / 热度 / 预约三指标追踪', '历史趋势曲线与日环比计算', '本机独立存储，商业数据安全', '一键导出 Excel 数据日报'] },
  { id: 'drama-registry', g: 'data', name: '剧集台账', short: '剧集台账', icon: '📋', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.2.0', size: '内置', mock: 'table',
    tagline: '每部在制剧集谁负责、做到哪一步、是否交付，一张台账管到底。',
    desc: '登记在制剧集的集数进度、环节分工与资产交付状态，支持按剧名、成员、阶段快速筛选，关键交付节点高亮提醒。',
    feats: ['在制剧集全环节进度登记', '成员分工与产能统计', '分镜 / 配音 / 成片交付追踪', '逾期节点自动高亮预警'] },
  { id: 'daily-work', g: 'data', name: '今日任务', short: '今日任务', icon: '📌', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.2.0', size: '内置', mock: 'list',
    tagline: '按上下午拆分的创作排期清单，核对状态清晰可查。',
    desc: '将每日剪辑、分镜、审片任务按上下午时段拆解排期，逐项勾选待办、进行中与已核对状态，支持个人本地与团队协同记录。',
    feats: ['上下午双时段清晰排期', '待办 / 进行中 / 已核对状态流转', '个人本地与团队协同双模式', '历史工作日记自动归档'] },
  { id: 'personal-memo', g: 'data', name: '个人备忘录', short: '个人备忘录', icon: '📝', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.2.0', size: '内置', mock: 'doc',
    tagline: '富文本、粘贴截图与 PDF 内嵌预览，防抖自动保存不丢稿。',
    desc: '随手记录分镜灵感、导演返修要点与交接说明，支持直接粘贴剪贴板图片与 PDF 预览，毫秒级防抖自动保存并支持团队共享。',
    feats: ['富文本编辑 + 剪贴板直接贴图', 'PDF 文档内嵌快速预览', '输入防抖自动保存，断电不丢稿', '标签归类与全文关键词检索'] },
  { id: 'cost-ledger', g: 'data', name: '剧集费用核算', short: '费用核算', icon: '💰', badge: '成本日报', unlockTier: 'trial_then_paid', tier: 'pro', standalone: false, cloudCoreProtected: false, ver: '6.2.0', size: '内置', mock: 'chart',
    tagline: '算力、生视频、配音、人力四类成本按剧汇总核算。',
    desc: '细化统计每部剧集的 AI 算力、生视频、配音与人力开支明细，自动标记异常高频重试损耗并导出每日成本核算报表。',
    feats: ['算力 / 视频 / 配音 / 人力分类记账', '单剧与全盘成本一键汇总', '异常重试损耗自动标记', '每日成本核算日报导出'] },
  { id: 'nas-files', g: 'data', name: '共享网盘与素材中心', short: '共享网盘', icon: '🖧', unlockTier: 'trial_then_paid', tier: 'studio', standalone: false, cloudCoreProtected: false, ver: '6.2.0', size: '内置', mock: 'grid',
    tagline: '受沙箱目录保护的剧组素材共享与大文件断点收发。',
    desc: '在严格沙箱路径保护下浏览与收发剧组工程素材、成片交接包，内置群晖 QuickConnect 与局域网 SMB 盘符映射向导。',
    feats: ['沙箱根目录隔离防越权', '大型视频素材断点上传下载', 'QuickConnect / SMB 映射指引', '视频与图片缩略图快速预览'] },

  /* ───────────── 2. 漫剧创作 · CREATION (5 项) ───────────── */
  { id: 'yingce-collab-canvas', g: 'create', name: '影策多人无限画布', short: '影策画布', icon: '▧', badge: '原版嵌入·协作', unlockTier: 'paid_only', tier: 'pro', credit: true, standalone: false, cloudCoreProtected: true, ver: '6.2.0', size: '内置', mock: 'canvas',
    tagline: '原版嵌入无限节点画布，整个剧组实时同屏编排分镜与生视频。',
    desc: '完整内嵌影策工作台并升级多人实时协作：支持局域网或云端光标选区感知、节点防冲突锁、快照回滚，节点直连 108+ 多模态生图生视频模型。',
    feats: ['多人实时光标感知与邀请码进房', '节点锁防冲突 + 历史快照一键回滚', '直连 108+ 多模态图像/视频/音频模型', '支持导入 Skill SOP 自动铺设节点流'] },
  { id: 'ai-manga-assistant', g: 'create', name: 'AI 漫剧助手', short: 'AI 漫剧助手', icon: '🎨', badge: '分镜出图', unlockTier: 'paid_only', tier: 'pro', credit: true, standalone: false, cloudCoreProtected: true, ver: '6.2.0', size: '内置', mock: 'canvas',
    tagline: '锁定角色三视图与服化道一致性，分镜提示词一键注入出图。',
    desc: '专为 AI 漫剧打造的角色与场景一致性资产库，统一管理角色三视图、表情与服装锚点，在拆解分镜时自动带入特征词防止画面走样。',
    feats: ['角色三视图 / 表情 / 服装一致性资产库', '分镜脚本一键关联角色特征词', '批量分镜连续出图与重绘抽卡', '无缝衔接影策画布与粗剪工作流'] },
  { id: 'combat-prompt', g: 'create', name: '打戏提示词 (Seedance 2.0)', short: '打戏提示词', icon: '⚔', badge: 'Seedance 2.0', unlockTier: 'paid_only', tier: 'pro', credit: true, standalone: false, cloudCoreProtected: true, ver: '6.2.0', size: '内置', mock: 'doc',
    tagline: '输入一句剧情冲突，自动拆解 ≤15 秒连续动作运镜提示词。',
    desc: '针对武侠、仙侠、都市格斗与赛博追逐等高难动作戏，自动编排攻防招式、机位景别与快慢门节奏，输出适配 Seedance 2.0 的分段连续提示词。',
    feats: ['攻防动作招式与运镜自动编排', '按 ≤15 秒生视频窗口连续拆分', '深度适配 Seedance 2.0 / 可灵等模型', '内置多流派动作导演词库'] },
  { id: 'cover-generator', g: 'create', name: '剧集封面生成', short: '封面生成', icon: '🖌', badge: '批量出图', unlockTier: 'trial_then_paid', tier: 'pro', credit: true, standalone: false, cloudCoreProtected: false, ver: '6.2.0', size: '内置', mock: 'grid',
    tagline: '联动 PSD 海报图层模板，AI 主视觉生成后自动排版多尺寸封面。',
    desc: '将 AI 生成的剧集主视觉与标准 PSD 封面模板自动套版合成，一键输出竖屏投流海报、平台推荐位横图与分集封面。',
    feats: ['PSD 图层与剧名花字模板联动', 'AI 主视觉批量抽卡与替换', '横竖屏多平台尺寸同步输出', '自动按集数序号命名归档'] },
  { id: 'copywriting', g: 'create', name: '文案处理', short: '文案处理', icon: '✍', unlockTier: 'trial_then_paid', tier: 'pro', standalone: false, cloudCoreProtected: false, ver: '6.2.0', size: '内置', mock: 'doc',
    tagline: '7.2 剧本台词提取、字幕时间码清洗与标准 Word 导出。',
    desc: '从多版本剧本或字幕文件中批量提取纯台词文本，一键清除时间轴、冗余标点与场记符号，导出排版规整的配音稿或送审 Word 文档。',
    feats: ['7.2 格式剧本台词精准提取', 'SRT / ASS 字幕时间码一键清洗', '按角色拆分台词与字数统计', '规范排版 Word / TXT 批量导出'] },

  /* ───────────── 3. 831 助手 · 831 SCRIPT (6 项) ───────────── */
  { id: '831-episode-download', g: 'script', name: '831 助手工作台', short: '831 工作台', icon: '⬇', badge: '内置插件·采集', unlockTier: 'paid_only', tier: 'pro', credit: true, standalone: false, cloudCoreProtected: false, ver: '6.2.0', size: '内置', mock: 'list',
    tagline: '内置 831 采集插件、7.2 分镜时长统计与夜间定时自动续点。',
    desc: '原生集成 831 助手工作台：支持整剧分镜素材批量采集下载、7.2 分镜时长汇总、定时触发视频生成，遇到失败任务自动重连持续续点。',
    feats: ['内置 831 插件免装浏览器扩展', '整剧视频与分镜素材批量采集', '7.2 分镜总时长与集均时长统计', '夜间挂机定时生视频与失败自动续点'] },
  { id: '831-batch-analysis', g: 'script', name: '批量分析与智能分组', short: '批量分析', icon: '📊', badge: '智能分组', unlockTier: 'paid_only', tier: 'pro', standalone: false, cloudCoreProtected: true, ver: '6.2.0', size: '内置', mock: 'chart',
    tagline: '按每人 30 / 35 分钟连续不重叠自动排班分组，零手工漏算。',
    desc: '自动扫描全剧场次与分镜预估时长，按每位制作人员 30 或 35 分钟工作量连续不重叠切分任务包，并交叉核验总时长一致性。',
    feats: ['30 / 35 分钟标准工作包自动切分', '连续场次不重叠、不拆碎剧情段落', '全剧分镜总时长双向核验', '一键导出剧组分工排班表'] },
  { id: 'script-viewer', g: 'script', name: '剧本查看器', short: '剧本查看器', icon: '📖', badge: '分角色高亮', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.2.0', size: '内置', mock: 'doc',
    tagline: '多章节快速跳转、分角色台词专属着色与双版本剧本对照。',
    desc: '专为制片、配音与剪辑阅读长篇短剧剧本优化：自动生成章节目录，为不同角色分配醒目高亮色，支持按角色筛选台词及修改前后双栏比对。',
    feats: ['整剧多章节目录秒级跳转', '角色台词自动着色高亮区分', '按角色名称聚合检索全部戏份', '修订版与原版剧本双栏差异对照'] },
  { id: '831-add-script', g: 'script', name: '添加剧本', short: '添加剧本', icon: '➕', unlockTier: 'trial_then_paid', tier: 'pro', standalone: false, cloudCoreProtected: false, ver: '6.2.0', size: '内置', mock: 'doc',
    tagline: '导入剧本自动识别场次结构，格式异常与漏场即时标红校验。',
    desc: '上传新剧本文档后自动解析集数、场次号、内外景与角色对白结构，在进入 831 生成流程前提前拦截编号断层与格式错误。',
    feats: ['集数与场次结构自动识别解析', '角色名与对白格式规范性校验', '断集、重号与空场自动标红提示', '支持多集文档一次性批量导入'] },
  { id: '831-asset-upload', g: 'script', name: '批量上传资产图', short: '上传资产图', icon: '🖼', unlockTier: 'paid_only', tier: 'pro', standalone: false, cloudCoreProtected: false, ver: '6.2.0', size: '内置', mock: 'grid',
    tagline: '角色、场景、道具设定图按命名自动匹配入库，SHA-256 去重。',
    desc: '拖入整套美术设定文件夹，自动根据命名相似度将角色立绘、场景气氛图、关键道具图对号入座，经 SHA-256 哈希去重后批量队列上传并核验。',
    feats: ['角色 / 场景 / 道具图智能命名匹配', 'SHA-256 内容哈希自动过滤重复图', '高并发上传队列与失败单项重试', '上传完成后生成资产齐套核验单'] },
  { id: '831-script-download', g: 'script', name: '剧本一键下载', short: '剧本下载', icon: '📥', unlockTier: 'trial_then_paid', tier: 'pro', standalone: false, cloudCoreProtected: false, ver: '6.2.0', size: '内置', mock: 'doc',
    tagline: '整部 831 在线剧本按章节自动拆分归档为本地 Word / TXT。',
    desc: '一键拉取 831 项目整剧定稿剧本，自动按集数或章节拆分建立本地归档目录，方便离线备份、审阅与下游剪辑字幕导入。',
    feats: ['整剧在线剧本一键批量拉取', '按集/按章节自动建立本地归档', '支持标准 Word (.docx) 与 TXT 格式', '保留完整拉取历史与版本时间戳'] },

  /* ───────────── 4. 花花剪辑 · AI EDITING (8 项) ───────────── */
  { id: 'codex-edit', g: 'aiedit', name: '花花剪辑 (AI 实时剪辑)', short: '花花剪辑', icon: '⚡', badge: 'AI 实时剪辑', unlockTier: 'paid_only', tier: 'pro', credit: true, standalone: false, cloudCoreProtected: true, ver: '6.2.0', size: '内置', mock: 'chat',
    tagline: '对话式智能初剪、重复废片优选、自动铺设配乐音效与换段复核。',
    desc: '花花剪辑核心实时工作台：通过自然语言与智能体协作完成初剪，自动从多条重拍素材中挑选最佳表演镜头，智能对齐卡点音效并在转场处标记人工复核点。',
    feats: ['自然语言指令驱动智能初剪', '多条NG/重拍镜头自动优选最佳条', '情绪配乐与动作音效自动铺轨', '关键换段处自动打标提示剪辑师复核'] },
  { id: 'drama-roughcut', g: 'aiedit', name: '剧集粗剪 (双语漫剧)', short: '剧集粗剪', icon: '🎞', badge: '双语漫剧', unlockTier: 'paid_only', tier: 'pro', credit: true, standalone: false, cloudCoreProtected: true, ver: '6.2.0', size: '内置', mock: 'timeline',
    tagline: 'FunASR 离线语音对齐 + 海外双英文字幕匹配，直出横竖屏剪映草稿。',
    desc: '利用离线 FunASR 语音识别将配音与分镜画面毫秒级自动对齐粗剪；针对出海漫剧支持双英文模型精准对齐中英双语字幕，同步输出 9:16 与 16:9 剪映草稿。',
    feats: ['FunASR 本机离线语音对齐免上传', '出海短剧/漫剧双英文模型字幕匹配', '9:16 竖屏与 16:9 横屏双草稿直出', '大幅压缩百集漫剧日更粗剪耗时'] },
  { id: 'tts-studio', g: 'aiedit', name: 'TTS 配音 1/2 (VoxCPM)', short: 'TTS 配音 1/2', icon: '🎙', badge: '音色克隆', unlockTier: 'paid_only', tier: 'pro', credit: true, standalone: false, cloudCoreProtected: true, ver: '6.2.0', size: '内置', mock: 'wave',
    tagline: '双引擎 TTS 配音工作室：10 秒参考音频克隆角色音色与情绪张力。',
    desc: '集成 TTS 配音 1 与 VoxCPM 配音 2 双引擎：仅需数秒参考干音即可克隆专属角色声线，支持多角色对话剧本批量合成、情绪语速调节与实时波形试听。',
    feats: ['TTS 1 与 VoxCPM 2 双引擎自由切换', '10 秒参考音频高保真角色音色克隆', '按剧本角色分配声线一键批量配音', '内置波形实时试听与静音首尾修剪'] },
  { id: 'audio-library', g: 'aiedit', name: '音乐音效库', short: '音乐音效库', icon: '🎧', unlockTier: 'trial_then_paid', tier: 'pro', standalone: false, cloudCoreProtected: false, ver: '6.2.0', size: '内置', mock: 'wave',
    tagline: '短剧高频转场、打斗、悬疑音效分类秒级试听，直拖剪辑时间线。',
    desc: '内置短剧与漫剧常用卡点、耳光、剑气、悬疑氛围等分类音效库，点击波形即刻零延迟试听，支持一键拖拽至花花剪辑或剪映轨道。',
    feats: ['短剧高频剧情音效精细标签分类', '可视化音频波形零延迟点击试听', '支持直接拖拽文件进入剪辑时间线', '收藏夹管理剧组固定套用音效包'] },
  { id: 'subtitle-removal', g: 'aiedit', name: '去字幕工具', short: '去字幕', icon: '🧼', unlockTier: 'paid_only', tier: 'pro', credit: true, standalone: false, cloudCoreProtected: false, ver: '6.2.0', size: '内置', mock: 'video',
    tagline: '框选画面硬字幕区域，AI 时空重绘无痕擦除用于二创与出海译制。',
    desc: '针对压制在画面上的硬字幕与台标区域，利用 AI 视频修复算法擦除文字并结合前后帧纹理自然重绘背景，非常适合海外多语种译制换字幕。',
    feats: ['可视化框选硬字幕擦除区域', '前后帧时空纹理自然补全重绘', '支持本机显卡加速与云端算力模式', '多集成片队列无人值守批量处理'] },
  { id: 'video-border-detector', g: 'aiedit', name: '黑边检测', short: '黑边检测', icon: '⬛', unlockTier: 'trial_then_paid', tier: 'pro', standalone: false, cloudCoreProtected: false, ver: '6.2.0', size: '内置', mock: 'video',
    tagline: '上线交付前全片高速质检，精准揪出每一处黑帧与裁切漏黑边。',
    desc: '对整部剧成片文件夹执行高速抽帧扫描，自动检测转场漏黑帧、画幅缩放残留的单侧细微黑边，输出精确到帧的时间码质检报告，杜绝平台审核打回。',
    feats: ['夹帧黑屏与四周细微黑边双重检测', '问题位置精确到帧级时间码定位', '整部剧数十集视频批量高速质检', '一键导出质检核对清单供剪辑返修'] },
  { id: 'huahua-edit', g: 'aiedit', name: '多轨精剪时间线', short: '多轨精剪', icon: '✂', badge: '帧精确', unlockTier: 'paid_only', tier: 'pro', credit: true, standalone: false, cloudCoreProtected: true, ver: '6.2.0', size: '内置', mock: 'timeline',
    tagline: 'RationalTime 有理数帧精确多轨时间线，长片零音画漂移。',
    desc: '底层采用整数有理数时间基（RationalTime），彻底消除 23.976 / 29.97 帧率累计误差。支持音画显式编组、双语字幕轨与完整撤销栈，可无损导出剪映草稿。',
    feats: ['RationalTime 有理数帧精确零漂移', '多轨音视频显式编组与波纹剪辑', '原生中英双语上下字幕轨支持', '工程一键无损导出为剪映本地草稿'] },
  { id: 'production-workflow', g: 'aiedit', name: '剧集全链路制作流', short: '制作工作流', icon: '🏭', unlockTier: 'paid_only', tier: 'pro', standalone: false, cloudCoreProtected: true, ver: '6.2.0', size: '内置', mock: 'flow',
    tagline: '2K 横竖屏分集、PSD 独立封面、预告与推剧素材流水线一次产出。',
    desc: '将长片母带按集切分、2K 横竖屏画幅转换、PSD 分集封面合成及投流推剧切片串联为自动化流水线，支持任务中断后原位断点续作。',
    feats: ['2K 横竖屏分集成片同步渲染', '每集独立 PSD 封面自动套版合成', '预告片与投流切片同步拆条产出', '异常断电/中断后精准断点续作'] },

  /* ───────────── 5. 后期成片 · POST PRODUCTION (8 项) ───────────── */
  { id: 'series-workflow', g: 'post', name: '智能分集 (含草稿分集)', short: '智能分集', icon: '🎞', badge: '含草稿分集', unlockTier: 'paid_only', tier: 'pro', standalone: false, cloudCoreProtected: true, ver: '6.2.0', size: '内置', mock: 'flow',
    tagline: '长母带快速分集裁剪与剪映大草稿自动拆集二合一。',
    desc: '融合视频快速分集裁剪与剪映长草稿按集拆分能力：自动识别集间黑场或标记接缝，合并零碎尾段，批量输出规范命名的分集成片或独立剪映子草稿。',
    feats: ['母带视频高速按集切分与画幅预设', '内置剪映长草稿自动扫描接缝拆集', '1~2 秒零碎续段智能合并防碎集', '自动输出分集时长与帧数核对表'] },
  { id: 'smart-mix', g: 'post', name: '智能混剪', short: '智能混剪', icon: '🔀', badge: '批量混剪', unlockTier: 'paid_only', tier: 'pro', standalone: false, cloudCoreProtected: true, ver: '6.2.0', size: '内置', mock: 'timeline',
    tagline: '多素材镜头去重、BGM 鼓点卡点与高光钩子批量拼装。',
    desc: '专为买量投流素材打造：导入多组高光片段与解说配乐，自动剔除重复相似画面，按音乐节拍智能卡点混排，一次批量裂变多条差异化投流成片。',
    feats: ['视觉特征比对自动剔除重复镜头', 'BGM 节拍检测与画面自动卡点', '黄金前 3 秒钩子随机组合裂变', '批量队列输出差异化买量素材'] },
  { id: 'review-workspace', g: 'post', name: '审片交付工作台', short: '审片交付', icon: '🖥', badge: '帧级批注', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.2.0', size: '内置', mock: 'video',
    tagline: '视频任意帧圈选打点批注，返修意见逐条闭环核验。',
    desc: '制片人与导演可在成片任意帧直接画框圈选穿帮、字幕错字或节奏问题，自动汇总为带时间码的返修清单；剪辑修改后逐条打勾销项，交付链路清晰可溯。',
    feats: ['帧级时间码暂停与画面画框批注', '自动汇总生成带缩略图返修清单', '待修改 / 已返修 / 已通过三态核验', '审片批注单支持导出 PDF 与表格'] },
  { id: 'first-frame', g: 'post', name: '首帧替换', short: '首帧替换', icon: '🖼', unlockTier: 'trial_then_paid', tier: 'pro', standalone: false, cloudCoreProtected: false, ver: '6.2.0', size: '内置', mock: 'grid',
    tagline: '免重编码极速首帧封面注入，百集视频一分钟批量换完。',
    desc: '按集数序号自动将设计好的封面图与整部剧成片一一配对，采用流式首帧封装注入技术，无需漫长重编码即可保持原片画质完成百集首帧封面替换。',
    feats: ['免重编码极速注入，零画质损失', '按 EP01/第1集自然序号自动配对封面', '百集视频分钟级批量处理完成', '替换前后首帧缩略图直观对比核验'] },
  { id: 'video-sequence-rename', g: 'post', name: '视频重命名', short: '视频重命名', icon: '🔢', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.2.0', size: '内置', mock: 'list',
    tagline: '自然章节智能排序（第2集排第10集前），一键规范补零改名。',
    desc: '解决 Windows 默认按字符排序导致“第10集排在第2集前面”的痛点：自动识别中文数字与阿拉伯集数进行自然排序，支持自定义前缀、位数补零与一键撤销还原。',
    feats: ['中文集数与阿拉伯数字自然章节排序', '自定义剧名前缀与 2/3 位自动补零', '改名前后对照预览防误改', '支持历史记录一键原名撤销回滚'] },
  { id: 'jianying-batch', g: 'post', name: '剪映小工具 · 批处理', short: '剪映批处理', icon: '🎯', unlockTier: 'trial_then_paid', tier: 'pro', standalone: false, cloudCoreProtected: false, ver: '6.2.0', size: '内置', mock: 'list',
    tagline: '适配剪映 6.0+ 草稿结构离线解析、字体字幕与路径批量处理。',
    desc: '无需启动剪映客户端，直接离线解析剪映 6.0+ 加密草稿结构，支持批量替换丢失素材路径、统一字幕样式、清理冗余缓存与导出字幕文本。',
    feats: ['深度兼容剪映 6.0+ 新版草稿格式', '异地交接草稿一键重连素材路径', '多草稿字幕字体与字号批量统一', '无需打开剪映离线秒级解析处理'] },
  { id: 'jianying-draft-library', g: 'post', name: '剪映小工具 · 草稿库', short: '剪映草稿库', icon: '🗄', unlockTier: 'trial_then_paid', tier: 'studio', standalone: false, cloudCoreProtected: false, ver: '6.2.0', size: '内置', mock: 'grid',
    tagline: '团队剪映草稿打包共享与 SHA-256 完整性校验还原。',
    desc: '将本机剪映草稿连同引用的散落素材自动归拢打包上传至团队共享草稿库，同事下载后一键还原至本机剪映草稿目录，全程 SHA-256 校验杜绝缺素材红叹号。',
    feats: ['自动归拢草稿引用的全盘散落素材', '上传与还原双向 SHA-256 完整性校验', '缺失素材自动预警与安全回收', '支持草稿版本历史回溯与协同交接'] },
  { id: 'jianying-draft-split', g: 'post', name: '剪映草稿分集器', short: '草稿分集', icon: '📂', unlockTier: 'trial_then_paid', tier: 'pro', standalone: false, cloudCoreProtected: false, ver: '6.2.0', size: '内置', mock: 'list',
    tagline: '把数十集合并精修的大草稿，一键无损拆成逐集独立草稿。',
    desc: '许多剪辑师习惯在一个长草稿里统一调色配乐，交付时用本工具扫描集段分割点，自动将长时间线无损拆分为 EP01~EP80 独立剪映草稿并保留全部轨道特效。',
    feats: ['保留全部音频、字幕、滤镜与关键帧', '集段接缝自动识别与短尾段智能合并', '逐集生成独立可用的标准剪映草稿', '同步生成每集起止时间码核对清单'] },

  /* ───────────── 6. 资产与 Skill · SKILLS (2 项) ───────────── */
  { id: 'skill-hub', g: 'skills', name: '资产与 Skill 技能库', short: '资产与 Skill 库', icon: '🧩', badge: '技能·SOP·扩展', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.2.0', size: '内置', mock: 'flow',
    tagline: '沉淀短剧漫剧 SOP 技能包，支持 AI 扩展一键安装与直通影策画布。',
    desc: '集中管理团队标准制作流程（SOP）、提示词模板与 AI 扩展插件：支持 .zip / .md / .json 技能包导入导出，并可将标准工作流一键合成为节点图送入影策画布执行。',
    feats: ['短剧粗剪 / 漫剧一致分镜等标准 SOP 库', '一键将 Skill 合成为影策画布节点图', '内置 AI 辅助扩展工具向导式安装', '支持团队私有技能包沉淀与分级共享'] },
  { id: 'bgm-recommender', g: 'skills', name: 'BGM 情绪智能推荐', short: 'BGM 推荐', icon: '🎵', unlockTier: 'paid_only', tier: 'pro', credit: true, standalone: false, cloudCoreProtected: true, ver: '6.2.0', size: '内置', mock: 'wave',
    tagline: '识别场次剧情情绪与反转节奏，自动匹配曲库 BGM 与切入点。',
    desc: '分析剧本对白冲突或画面情绪曲线（压迫、虐恋、高燃逆袭、悬疑反转），从本地资产曲库中智能推荐契合度最高的配乐并标注高潮入点。',
    feats: ['剧本与画面情绪曲线自动识别', '逆袭 / 悬疑 / 甜宠等短剧曲风精准匹配', '智能标注音乐高潮卡点与淡入切入点', '试听满意后一键发送至剪辑轨道'] },

  /* ───────────── 7. 休闲与账号生态 · LOUNGE & ECO (7 项) ───────────── */
  { id: 'entertainment-suite', g: 'lounge', name: '影音与单机游戏大厅', short: '影音与游戏', icon: '🎮', badge: '影视·音乐·游戏', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.2.0', size: '内置', mock: 'game',
    tagline: '花花影视、洛雪音乐与 7 款经典休闲游戏，渲染等待时轻松一刻。',
    desc: '内置花花影视播放器、洛雪音乐在线畅听，以及斗地主、大富翁、坦克大战、2048、消消乐、俄罗斯方块等休闲游戏与局域网屏幕共享工具，导出长片等待时随时放松。',
    feats: ['花花影视高清播放与洛雪音乐畅听', '7 款休闲小游戏 + 团队积分趣味榜', '局域网联机互动与屏幕共享预览', '永久免费内置，零广告清爽体验'] },
  { id: 'desktop-pet', g: 'lounge', name: '金渐层花花桌宠', short: '花花桌宠', icon: '🐾', badge: '桌面陪伴', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.2.0', size: '内置', mock: 'pet',
    tagline: '招牌金渐层小猫花花领衔，478 位桌宠角色置顶陪伴并联动报喜。',
    desc: '原生分层透明置顶桌面精灵，由星尘金渐层小猫“花花”领衔，支持 478 位角色切换、自由无级缩放与鼠标穿透模式；后台分集导出或续点完成时会主动跳出气泡报喜。',
    feats: ['招牌金渐层花花 + 478 位角色自由切换', '窗口透明置顶与剪辑时自动鼠标穿透', '自由缩放尺寸，按需加载超低内存占用', '联动后台导出与 831 任务完成主动报喜'] },
  { id: 'team-chat', g: 'lounge', name: '好友与剧组即时聊天', short: '好友聊天', icon: '💬', badge: '好友·局域网·建群', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.2.0', size: '内置', mock: 'chat',
    tagline: '好友号秒加好友、局域网与云端建群沟通，十万消息丝滑滚动。',
    desc: '客户端顶栏与独立页随时唤起的好友与剧组通讯中心：每位注册用户拥有专属好友号，支持私聊、剧组建群、截图粘贴与音视频内联预览，虚拟列表十万条记录零卡顿。',
    feats: ['专属好友号一键加好友与剧组建群', '虚拟视口引擎支撑十万条消息零卡顿', '截图、表情包、语音与审片视频内联预览', '局域网内网与云端双模式实时互通'] },
  { id: 'membership-center', g: 'lounge', name: '会员与双桶积分中心', short: '会员与积分', icon: '💎', badge: '双端同账', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.2.0', size: '内置', mock: 'wallet',
    tagline: '会员积分 + 永久积分双桶账本，官网与客户端余额毫秒级同步。',
    desc: '透明展示当前会员档位、会员周期积分、永久加油包积分与充值赠金余额。AI 任务采用预冻结—成功结算—失败自动退回机制，并支持签发 Ed25519 防篡改离线租约。',
    feats: ['免费 / 月卡 / 年卡 / 团队旗舰四档权益', '会员积分优先抵扣、永久积分不过期兜底', '任务失败自动解冻退分，每一笔流水可查', 'Ed25519 离线权益租约支持断网出差使用'] },
  { id: 'recharge-center', g: 'lounge', name: '充值与卡密兑换', short: '充值与卡密', icon: '💳', badge: '五渠道', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.2.0', size: '内置', mock: 'wallet',
    tagline: '五大真实支付渠道直充与卡密兑换，网页充值客户端即刻到账。',
    desc: '支持微信支付、支付宝、易支付、虎皮椒与 ZhiFuFM 五大渠道购买会员或积分加油包，同时支持激活卡密一键兑换，官网与 Windows 客户端共用同一份实时账单。',
    feats: ['五大支付通道服务端定价与回调验签', '积分加油包与年卡专享额外赠金', '支持工作室批量发放卡密一键兑换', '官网与客户端统一账单实时同步核对'] },
  { id: 'usage-guide', g: 'lounge', name: '新电脑开箱使用教程', short: '使用教程', icon: '📘', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.2.0', size: '内置', mock: 'doc',
    tagline: '新同事入职第一天，跟着交互式图文清单半小时跑通全流程。',
    desc: '内置离线交互式《花花工具箱全流程上手指南》，手把手讲解官网一机一码绑定注册、831 助手采集、影策画布协作、剪映草稿路径配置与常见运行库自检。',
    feats: ['一机一码注册绑定图文分步指引', '831 助手与影策画布新人快速上手', '剪映草稿目录与运行库配置自检清单', '离线内置随时查阅，降低团队培训成本'] },
  { id: 'bug-feedback', g: 'lounge', name: '问题反馈与修复回执', short: 'Bug 反馈', icon: '🐞', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.2.0', size: '内置', mock: 'list',
    tagline: '客户端与官网一键粘贴截图提单，站长修复回执实时推送。',
    desc: '遇到异常或有新功能建议时，可直接粘贴现场截图并附带环境诊断摘要提交工单；站长处理回复后，修复回执将直接推送至你的客户端与网页记录列表。',
    feats: ['支持 Ctrl+V 直接粘贴多张现场截图', '自动附带系统与运行库环境摘要便于排查', '官网与客户端反馈记录双向互通', '站长处理进度与修复回执主动通知'] }
];

HH.plans = [
  { id: 'free', productId: '', planTier: 'free', name: '免费体验版', price: 0, bonusFen: 0, unit: '永久免费', points: '100 体验积分', discount: '原价', editors: 2, tasks: 2,
    feats: ['{free} 项永久免费工具开箱即用', '{trial} 项工具支持每机免费试用', '客户端主程序完整安装与自动校验更新', '自备 API Key 本地调用零扣分'] },
  { id: 'pro_m', productId: 'sub_pro_m', planTier: 'pro_monthly', name: '个人专业 · 月卡', price: 39, bonusFen: 0, unit: '/ 月', points: '每月 1,000 积分', discount: '9.0 折', editors: 8, tasks: 6,
    feats: ['解锁客户端全部 {total} 项专业创作工具', '全平台 AI 算力 9.0 折', '8 人影策画布实时协作房间', '官网与客户端统一账单实时同步'] },
  { id: 'pro_y', productId: 'sub_pro_y', planTier: 'pro_yearly', name: '个人专业 · 年卡', price: 329, bonusFen: 3000, unit: '/ 年', points: '15,000 年度积分', discount: '8.0 折', editors: 16, tasks: 12, hot: true,
    feats: ['包含月卡全部权益 · 额外赠送 ¥30 赠金', '全平台 AI 算力 8.0 折', '16 人影策画布实时协作房间', '优先算力队列 + 离线 30 天权益租约'] },
  { id: 'studio', productId: 'sub_studio', planTier: 'studio_flagship', name: '团队旗舰工作室', price: 999, bonusFen: 10000, unit: '/ 年', points: '60,000 团队积分池', discount: '7.5 折', editors: 50, tasks: 32,
    feats: ['解锁全部团队协同与成本核算 · 额外赠送 ¥100 赠金', '全平台 AI 算力 7.5 折', '50 人大型剧组画布实时协同', '团队共享草稿库与多席位协同管理'] }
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
  { ver: '6.8', date: '2026-12', title: '花花工具箱 6.8 正式版 · 苹果圆角界面、实操交互引导与免登秒开画布', items: ['开机圆角小猫呼吸光环与苹果风圆角登录窗口（配备红黄绿关闭/最小化/缩放控制栏）', '全新镂空实操交互新手引导（高亮真实界面按钮、点击实际功能自动进入下一步）', '花花画布彻底复用工具箱账号密码免二次登录并后台预热秒开，修复 831 工具箱收起侧栏左侧留白', '前期选片自动加载并原生内嵌最新本地 TikTok 短剧下载器，热门配乐单窗口直连洛雪自动搜播且底部提示 5 秒渐隐'] },
  { ver: '6.7', date: '2026-12', title: '花花工具箱 6.7 正式版 · 内置影策画布引擎与多光标 AI 花花剪辑 Pro', items: ['内置完整影策画布引擎（秒开无中间页、独立大窗模式、站长统管通道与用户一键常用模型选择）', '全新多光标 AI 导演级「花花剪辑 Pro」（直达比例新建封面、内置 4 大开源剪辑 Skills 与会员积分联动）', '恢复 Claude 玻璃质感工作台与黑色花花 Logo，新增深邃曜石黑外观、修复开机小猫耳朵遮挡与顶栏配色融合', '海外 TikTok 热榜原剧直达修复并新增「TK 数据分析」看板，全能短剧下载升级为纯内置直连客户端'] },
  { ver: '6.6', date: '2026-12', title: '花花工具箱 6.6 正式版 · 花花金玻璃工作台与全能短剧视频下载 3.1.0', items: ['全新「花花金」玻璃质感工作台、新版金渐层花花头像、Mac 风格侧边栏与全功能一览页', '前期选片全面升级「全能短剧视频下载 3.1.0」，自动识别本机全能短剧视频下载器 / TikTokDramaDownloader 3.1.0 并内置无水印批量直连', '自研原生「花花画布」、独立「花花剪辑」、剪映草稿版本降级与外部盘零空间回连、全网云端音效库镜像', '站长专用「花花后台」桌面直登单文件工具 (HuahuaAdmin-x64.exe) 同步上线'] },
  { ver: '6.2', date: '2026-12', title: '花花工具箱 6.2 正式版 · 七大创作工作流空间焕新', items: ['重构为数据汇总、漫剧创作、831 助手、花花剪辑、后期成片、资产与 Skill、休闲生态七大清晰工作流空间', '官网与 Windows 客户端一机一码安全注册绑定、统一账号登录与同一份实时账单全面打通', '原版嵌入影策多人无限画布、内置 831 采集续点插件与双引擎 VoxCPM 配音工作室', '默认深炭护眼视觉 + 星尘金渐层花花形象与悬浮实时在线客服体验升级'] },
  { ver: '6.0', date: '2026-11', title: '花花工具箱 6.0 架构升级 · 双模微内核与双桶账本', items: ['Go 本机微内核与 WebView2 桌面壳融合，卸载完整保留个人作品数据', '会员积分 + 永久积分双桶账本与 Ed25519 防篡改离线权益租约', '五大真实支付通道与充值加赠机制上线'] },
  { ver: '5.6.12', date: '2026-08', title: '海外漫剧与 831 自动化套件', items: ['海外双英文模型字幕匹配与 FunASR 离线语音粗剪', '831 定时续点与角色场景资产图相似度批量上传', '剪映 6.0+ 草稿离线批处理与拆集适配'] },
  { ver: '5.0.0', date: '2026-03', title: '花花桌宠陪伴与剧组协同生态', items: ['478 位桌宠角色与后台导出任务报喜联动', '好友建群即时聊天与休闲影音游戏大厅', '多套护眼配色主题'] }
];

HH.faqs = [
  { q: '网页端和 Windows 桌面客户端是同一个账号与同一份账单吗？', a: '是的。您在官网或客户端注册绑定后，双端共用完全相同的统一账号、会员等级、双桶积分、赠送金额以及同一份消费账单，任一端充值或消耗都会实时同步。' },
  { q: '如何下载安装并在客户端完成一机一码注册？', a: '下载并安装花花工具箱主程序（HuahuaToolbox-Setup-x64.exe）后打开客户端，在「注册绑定」页复制显示的本机设备码（HHM-...），粘贴到官网「一机一码安全注册」区即可生成专属绑定验证码（HHV-...），返回客户端提交即刻完成注册并登录。' },
  { q: '为什么只提供一个主软件安装包，需要单独装各个小工具吗？', a: '不需要单独安装散装插件。花花工具箱采用一体化微内核架构，一次安装主程序即内置全部 {total} 项创作工具（涵盖七大工作流空间），工程格式、账号权限与剪映草稿配置在同一个窗口内无缝互通。' },
  { q: '哪些功能免费、哪些功能付费？', a: '客户端内置的全部 {total} 项工具清晰划分为「永久免费（当前 {free} 项）」「试后付费（当前 {trial} 项）」「付费专享（当前 {paid} 项）」三档。永久免费功能不限次使用，试后付费支持每机先试用体验，付费专享开通专业会员即可全部解锁。' },
  { q: '断网出差还能使用已开通的会员功能吗？', a: '可以。联网登录一次后，客户端会自动缓存 Ed25519 签名的防篡改离线权益租约（免费版 7 天、付费会员 30 天），断网环境下本机微内核仍可离线核验您的会员权限。' },
  { q: '升级或卸载会删掉我的影策画布、聊天记录和剪映草稿吗？', a: '不会。安装与卸载程序严格按 SHA-256 托管文件清单仅更新程序文件本身，您的影策画布工程、好友聊天记录、剪映草稿与剧集台账数据均 100% 安全保留。' }
];
