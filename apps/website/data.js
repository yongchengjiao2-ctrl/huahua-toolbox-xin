/* 花花工具箱官网 · 真实软件目录与商业策略数据 (v6.2)
 * 对齐桌面端真实工作流空间：apps/workspace-ui/src/registry/tools.ts + services/core-engine/internal/catalog/tools.go
 * unlockTier:
 *   - 'free_forever'    永久免费（不扣试用次数，安装即用）
 *   - 'trial_then_paid' 试后付费（每机免费试用，耗尽后需会员/激活码/积分）
 *   - 'paid_only'       付费专享（核心商业功能，开通会员解锁）
 */
window.HH = window.HH || {};

HH.brand = {
  name: '花花工具箱',
  version: '6.9.32',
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
    desc: '内置全能短剧无水印直连批量下载引擎，自动集数编号，导出目录保存一次永久记忆。'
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
    color: '#94A3B8',
    desc: '无限节点 AI 分镜与多人协同画布（正在开发中 · 敬请期待，开发完成后在花花工具箱内点击直出独立窗口）。'
  },
  {
    id: 'aiedit',
    name: '花花剪辑',
    en: 'HUAHUA EDIT',
    icon: '✂',
    color: '#FF5E8A',
    desc: 'PS 静默封面生成（出图完自动关进程）、全屏 FFmpeg+离线语音粗剪、双模型配音与原版 VSR 去字幕，支持剧本剪辑与分段配乐。'
  },
  {
    id: 'post',
    name: '后期成片',
    en: 'POST PRODUCTION',
    icon: '🎬',
    color: '#2AD092',
    desc: '智能分集、批量去重混剪、首帧替换、视频重命名、剪映版本降级与帧级审片交付，所有导出目录保存一次永久生效。'
  },
  {
    id: 'skills',
    name: '资产与 Skill',
    en: 'ASSETS & SKILLS',
    icon: '🧩',
    color: '#38BDF8',
    desc: '本地内置 25 项短剧漫剧实战 Skills、四路成片 78 镜横评、1,019 部爆款拉片拆解与 333 种动画视觉提示词库。'
  },
  {
    id: 'lounge',
    name: '休闲娱乐',
    en: 'LOUNGE & ECO',
    icon: '🐾',
    color: '#FB923C',
    desc: '花花影视、洛雪音乐、休闲单机小游戏与摇尾巴金渐层花花桌宠，「花花星点开屏」动画可在设置中随时开启欣赏。'
  },
  {
    id: 'script',
    name: '831 工具箱',
    en: '831 TOOLBOX',
    icon: '📖',
    color: '#4F95FF',
    desc: '内置 831 工具箱网页采集与定时续点工作台、智能不重叠批量分组、分角色高亮剧本查看器与资产图批量上传。'
  }
];

HH.mainPackage = {
  name: '花花工具箱 客户端安装包',
  file: 'HuahuaToolbox-Setup-x64.exe',
  url: '/api/v1/site/download/latest',
  size: '以下载页为准',
  ver: 'v6.9.32 正式版',
  date: '2026-12-30',
  sha256: '', // 实时优先从 /api/v1/site/public-info 动态同步服务端最新安装包 SHA-256 与精确体积
  sha: '自动复用本机组件 · 按需补齐缺失资源',
  os: 'Windows 10 1809+ / Windows 11 · x64'
};

HH.tools = [
  /* ───────────── 0. 前期选片 · PRE-SELECTION ───────────── */
  { id: 'tiktok-drama-downloader', g: 'preselect', name: '全能短剧视频下载 3.1.0', short: '全能短剧下载', icon: '⬇', badge: '首月免费', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '3.1.0', size: '内置直连', mock: 'video',
    tagline: '打开即内置客户端：直连批量解析无水印高清短剧并自动集数编号，导出目录保存一次即可。',
    desc: '内置花花无水印直连批量下载客户端引擎，支持单集或剧集主页批量解析、01/02/03 自动编号归档，下载完一键送入去字幕或粗剪。',
    feats: ['内置客户端直连免外部启动器', '无水印高清短剧批量直连下载', '01 / 02 / 03 自动剧集归档编号', '保存目录设置一次永久记忆'] },

  /* ───────────── 1. 数据汇总 · DATA HUB (8 项) ───────────── */
  { id: 'home', g: 'data', name: '工作台首页', short: '工作台首页', icon: '⌂', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.9.0', size: '内置', mock: 'dash',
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

  /* ───────────── 2. 花花画布 · HUAHUA CANVAS (5 项) ───────────── */
  { id: 'yingce-collab-canvas', g: 'create', name: '花花画布（无限节点协同画布）', short: '花花画布', icon: '▧', badge: '敬请期待', comingSoon: true, unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.9.0', size: '敬请期待', mock: 'canvas',
    tagline: '基础席位已保留，当前正在闭关重构与性能深度打磨中，敬请期待。',
    desc: '花花画布完整底层源码已保留于仓库继续深度打磨优化，将在打磨完成后以更丝滑的无限节点创作体验重新开放。',
    feats: ['无限节点分镜与多模态工作流（深度打磨中）', '当前版本保留基础灰态占位 · 敬请期待', '其余全部已上线工具首月免费畅享', '源码完整保留持续迭代升级'] },
  { id: 'ai-manga-assistant', g: 'create', name: 'AI 漫剧助手', short: 'AI 漫剧助手', icon: '🎨', badge: '分镜出图', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.9.0', size: '内置', mock: 'canvas',
    tagline: '锁定角色三视图与服化道一致性，分镜提示词一键注入出图。',
    desc: '专为 AI 漫剧打造的角色与场景一致性资产库，统一管理角色三视图、表情与服装锚点，在拆解分镜时自动带入特征词防止画面走样。',
    feats: ['角色三视图 / 表情 / 服装一致性资产库', '分镜脚本一键关联角色特征词', '批量分镜连续出图与重绘抽卡', '首月全功能免费开放'] },
  { id: 'combat-prompt', g: 'create', name: '打戏提示词 (Seedance 2.0)', short: '打戏提示词', icon: '⚔', badge: 'Seedance 2.0', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.9.0', size: '内置', mock: 'doc',
    tagline: '输入一句剧情冲突，自动拆解 ≤15 秒连续动作运镜提示词。',
    desc: '针对武侠、仙侠、都市格斗与赛博追逐等高难动作戏，自动编排攻防招式、机位景别与快慢门节奏，输出适配 Seedance 2.0 的分段连续提示词。',
    feats: ['攻防动作招式与运镜自动编排', '按 ≤15 秒生视频窗口连续拆分', '深度适配 Seedance 2.0 / 可灵等模型', '内置多流派动作导演词库'] },
  { id: 'cover-generator', g: 'aiedit', name: '剧集封面生成（PS 静默批量）', short: '封面生成', icon: '🖌', badge: '完结自动关PS', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.9.0', size: '内置', mock: 'grid',
    tagline: '直连本机 Adobe Photoshop 静默批量出图，全部导出结束后自动关闭 PS 进程。',
    desc: '自动探测本机 Photoshop 生成静默 ExtendScript (.jsx) 批量替换集数与剧名图层导出高画质 JPG；出图完成后自动优雅退出 PS 进程，导出目录保存一次永久记忆。',
    feats: ['直连本机 Photoshop 真实 PSD 图层批量替换', '出图结束后自动关闭 Photoshop 进程不占内存', '移除低画质内置导出干扰，专注高品控 PSD 出图', '导出目录保存一次永久记忆'] },
  { id: 'copywriting', g: 'aiedit', name: '文案处理', short: '文案处理', icon: '✍', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.9.0', size: '内置', mock: 'doc',
    tagline: '7.2 剧本台词提取、字幕时间码清洗与标准 Word 导出。',
    desc: '从多版本剧本或字幕文件中批量提取纯台词文本，一键清除时间轴、冗余标点与场记符号，导出排版规整的配音稿或送审 Word 文档。',
    feats: ['7.2 格式剧本台词精准提取', 'SRT / ASS 字幕时间码一键清洗', '按角色拆分台词与字数统计', '规范排版 Word / TXT 批量导出'] },

  /* ───────────── 3. 831 工具箱 · 831 SCRIPT (6 项) ───────────── */
  { id: '831-episode-download', g: 'script', name: '831 工具箱工作台', short: '831 工具箱', icon: '⬇', badge: '内置插件·采集', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.9.0', size: '内置', mock: 'list',
    tagline: '内置 831 采集插件、7.2 分镜时长统计与夜间定时自动续点。',
    desc: '原生集成 831 工具箱工作台：支持整剧分镜素材批量采集下载、7.2 分镜时长汇总、定时触发视频生成，遇到失败任务自动重连持续续点。',
    feats: ['内置 831 插件免装浏览器扩展', '整剧视频与分镜素材批量采集', '7.2 分镜总时长与集均时长统计', '夜间挂机定时生视频与失败自动续点'] },
  { id: '831-batch-analysis', g: 'script', name: '批量分析与智能分组', short: '批量分析', icon: '📊', badge: '智能分组', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.9.0', size: '内置', mock: 'chart',
    tagline: '按每人 30 / 35 分钟连续不重叠自动排班分组，零手工漏算。',
    desc: '自动扫描全剧场次与分镜预估时长，按每位制作人员 30 或 35 分钟工作量连续不重叠切分任务包，并交叉核验总时长一致性。',
    feats: ['30 / 35 分钟标准工作包自动切分', '连续场次不重叠、不拆碎剧情段落', '全剧分镜总时长双向核验', '一键导出剧组分工排班表'] },
  { id: 'script-viewer', g: 'script', name: '剧本查看器', short: '剧本查看器', icon: '📖', badge: '分角色高亮', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.9.0', size: '内置', mock: 'doc',
    tagline: '多章节快速跳转、分角色台词专属着色与双版本剧本对照。',
    desc: '专为制片、配音与剪辑阅读长篇短剧剧本优化：自动生成章节目录，为不同角色分配醒目高亮色，支持按角色筛选台词及修改前后双栏比对。',
    feats: ['整剧多章节目录秒级跳转', '角色台词自动着色高亮区分', '按角色名称聚合检索全部戏份', '修订版与原版剧本双栏差异对照'] },
  { id: '831-add-script', g: 'script', name: '添加剧本', short: '添加剧本', icon: '➕', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.9.0', size: '内置', mock: 'doc',
    tagline: '导入剧本自动识别场次结构，格式异常与漏场即时标红校验。',
    desc: '上传新剧本文档后自动解析集数、场次号、内外景与角色对白结构，在进入 831 生成流程前提前拦截编号断层与格式错误。',
    feats: ['集数与场次结构自动识别解析', '角色名与对白格式规范性校验', '断集、重号与空场自动标红提示', '支持多集文档一次性批量导入'] },
  { id: '831-asset-upload', g: 'script', name: '批量上传资产图', short: '上传资产图', icon: '🖼', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.9.0', size: '内置', mock: 'grid',
    tagline: '角色、场景、道具设定图按命名自动匹配入库，SHA-256 去重。',
    desc: '拖入整套美术设定文件夹，自动根据命名相似度将角色立绘、场景气氛图、关键道具图对号入座，经 SHA-256 哈希去重后批量队列上传并核验。',
    feats: ['角色 / 场景 / 道具图智能命名匹配', 'SHA-256 内容哈希自动过滤重复图', '高并发上传队列与失败单项重试', '上传完成后生成资产齐套核验单'] },
  { id: '831-script-download', g: 'script', name: '剧本一键下载', short: '剧本下载', icon: '📥', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.9.0', size: '内置', mock: 'doc',
    tagline: '整部 831 在线剧本按章节自动拆分归档为本地 Word / TXT。',
    desc: '一键拉取 831 项目整剧定稿剧本，自动按集数或章节拆分建立本地归档目录，方便离线备份、审阅与下游剪辑字幕导入。',
    feats: ['整剧在线剧本一键批量拉取', '按集/按章节自动建立本地归档', '支持标准 Word (.docx) 与 TXT 格式', '保留完整拉取历史与版本时间戳'] },

  /* ───────────── 4. 花花剪辑 · AI EDITING ───────────── */
  { id: 'huahua-edit', g: 'aiedit', name: '花花剪辑', short: '花花剪辑', icon: '⚡', badge: '新版', unlockTier: 'free_forever', tier: 'free', standalone: true, cloudCoreProtected: false, ver: '6.9.32', size: '内置', mock: 'timeline',
    tagline: '导入剧本，选声音和剪辑方法，生成可修改的多轨草稿。',
    desc: '在 Windows 客户端选择口播、带货、短剧等剪辑方法，按镜头分段配乐。获得对话改片权限后，可查看实时方案并选择预览后应用或直接写入时间线。',
    feats: ['六类剪辑方法', '对白去重和镜头匹配', '本机音乐库及分段配乐', '本机语音字幕与成片导出'] },
  { id: 'tts-studio', g: 'aiedit', name: 'TTS 配音 1/2 (Index-TTS2 & VoxCPM2)', short: 'TTS 配音 1/2', icon: '🎙', badge: '一屏全览·双模型', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.9.0', size: '内置', mock: 'wave',
    tagline: '精简顶栏 + 自适应缩放视口，Index-TTS2 与 VoxCPM2 全界面一屏看全。',
    desc: '集成 Index-TTS2 (7860) 与 VoxCPM2 (8808) 双引擎：全新单行紧凑控制条与 0.82 自适应高密度视口，所有参数与合成控件一屏完整呈现，支持独立大窗与目录热切换。',
    feats: ['单行紧凑顶栏 + 自适应缩放，一屏看全全部控件', 'Index-TTS2 与 VoxCPM2 双引擎保活切换', '10 秒参考音频自动 24kHz 单声道转码克隆', '配音输出目录保存一次免重启生效'] },
  { id: 'audio-library', g: 'aiedit', name: '音乐音效库', short: '音乐音效库', icon: '🎧', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.9.0', size: '内置', mock: 'wave',
    tagline: '短剧高频转场、打斗、悬疑音效分类秒级试听，直拖剪辑时间线。',
    desc: '内置短剧与漫剧常用卡点、耳光、剑气、悬疑氛围等分类音效库，点击波形即刻零延迟试听，支持一键导出或拖拽至剪映轨道。',
    feats: ['短剧高频剧情音效精细标签分类', '可视化音频波形零延迟点击试听', '支持直接拖拽文件进入剪辑时间线', '收藏夹管理剧组固定套用音效包'] },
  { id: 'subtitle-removal', g: 'aiedit', name: '视频去字幕（原版花花 VSR 系统）', short: '去字幕', icon: '🧼', badge: '原版VSR·八向选框', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.9.0', size: '内置', mock: 'video',
    tagline: '恢复原版花花 VSR 深度去字幕系统，同步升级 1:1 流畅视频播放与八向精准选框。',
    desc: '桌面端默认对接原版花花 VSR 系统（PaddleOCR + STTN / ProPainter / LaMa 时空无痕重绘），同时内置 1:1 真实画幅播放器（独立播放进度条 + 八向拉伸选框 + 画面直接画框）。',
    feats: ['恢复原版花花 VSR 深度模型去字幕系统', '独立视频播放控制条，点击即播、拖拽进度顺滑', '1:1 真实画幅比例 + 八向手柄拉伸与直接画框', '输出目录保存一次永久记忆'] },
  { id: 'video-border-detector', g: 'aiedit', name: '黑边检测', short: '黑边检测', icon: '⬛', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.9.0', size: '内置', mock: 'video',
    tagline: '上线交付前全片高速质检，精准揪出每一处黑帧与裁切漏黑边。',
    desc: '对整部剧成片文件夹执行高速抽帧扫描，自动检测转场漏黑帧、画幅缩放残留的单侧细微黑边，输出精确到帧的时间码质检报告，杜绝平台审核打回。',
    feats: ['夹帧黑屏与四周细微黑边双重检测', '问题位置精确到帧级时间码定位', '整部剧数十集视频批量高速质检', '一键导出质检核对清单供剪辑返修'] },
  { id: 'production-workflow', g: 'aiedit', name: '剧集全链路制作流', short: '制作工作流', icon: '🏭', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.9.0', size: '内置', mock: 'flow',
    tagline: '2K 横竖屏分集、PSD 独立封面、预告与推剧素材流水线一次产出。',
    desc: '将长片母带按集切分、2K 横竖屏画幅转换、PSD 分集封面合成及投流推剧切片串联为自动化流水线，支持任务中断后原位断点续作。',
    feats: ['2K 横竖屏分集成片同步渲染', '每集独立 PSD 封面自动套版合成', '预告片与投流切片同步拆条产出', '异常断电/中断后精准断点续作'] },

  /* ───────────── 5. 后期成片 · POST PRODUCTION (8 项) ───────────── */
  { id: 'series-workflow', g: 'post', name: '智能分集 (含草稿分集)', short: '智能分集', icon: '🎞', badge: '含草稿分集', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.9.0', size: '内置', mock: 'flow',
    tagline: '长母带快速分集裁剪与剪映大草稿自动拆集二合一，所有导出目录保存一次即可。',
    desc: '融合视频快速分集裁剪与剪映长草稿按集拆分能力：自动识别集间黑场或标记接缝，合并零碎尾段，批量输出规范命名的分集成片或独立剪映子草稿，导出目录自动记忆无需重复选择。',
    feats: ['母带视频高速按集切分与画幅预设', '内置剪映长草稿自动扫描接缝拆集', '所有输入/导出目录自动持久化保存一次即可', '自动输出分集时长与帧数核对表'] },
  { id: 'smart-mix', g: 'post', name: '智能混剪', short: '智能混剪', icon: '🔀', badge: '批量混剪', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.9.0', size: '内置', mock: 'timeline',
    tagline: '多素材镜头去重、BGM 鼓点卡点与高光钩子批量拼装。',
    desc: '专为买量投流素材打造：导入多组高光片段与解说配乐，自动剔除重复相似画面，按音乐节拍智能卡点混排，一次批量裂变多条差异化投流成片，输出目录持久化记忆。',
    feats: ['视觉特征比对自动剔除重复镜头', 'BGM 节拍检测与画面自动卡点', '黄金前 3 秒钩子随机组合裂变', '输出目录保存一次永久记忆'] },
  { id: 'review-workspace', g: 'post', name: '审片交付工作台', short: '审片交付', icon: '🖥', badge: '帧级批注', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.9.0', size: '内置', mock: 'video',
    tagline: '视频任意帧圈选打点批注，返修意见逐条闭环核验。',
    desc: '制片人与导演可在成片任意帧直接画框圈选穿帮、字幕错字或节奏问题，自动汇总为带时间码的返修清单；剪辑修改后逐条打勾销项，交付链路清晰可溯。',
    feats: ['帧级时间码暂停与画面画框批注', '自动汇总生成带缩略图返修清单', '待修改 / 已返修 / 已通过三态核验', '审片批注单支持导出 PDF 与表格'] },
  { id: 'first-frame', g: 'post', name: '首帧替换', short: '首帧替换', icon: '🖼', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.9.0', size: '内置', mock: 'grid',
    tagline: '免重编码极速首帧封面注入，百集视频一分钟批量换完。',
    desc: '按集数序号自动将设计好的封面图与整部剧成片一一配对，采用流式首帧封装注入技术，无需漫长重编码即可保持原片画质完成百集首帧封面替换，导出目录自动记忆。',
    feats: ['免重编码极速注入，零画质损失', '按 EP01/第1集自然序号自动配对封面', '百集视频分钟级批量处理完成', '替换前后首帧缩略图直观对比核验'] },
  { id: 'video-sequence-rename', g: 'post', name: '视频重命名', short: '视频重命名', icon: '🔢', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.9.0', size: '内置', mock: 'list',
    tagline: '自然章节智能排序（第2集排第10集前），一键规范补零改名。',
    desc: '解决 Windows 默认按字符排序导致“第10集排在第2集前面”的痛点：自动识别中文数字与阿拉伯集数进行自然排序，支持自定义前缀、位数补零与一键撤销还原。',
    feats: ['中文集数与阿拉伯数字自然章节排序', '自定义剧名前缀与 2/3 位自动补零', '改名前后对照预览防误改', '支持历史记录一键原名撤销回滚'] },
  { id: 'jianying-batch', g: 'post', name: '剪映小工具 · 批处理', short: '剪映批处理', icon: '🎯', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.9.0', size: '内置', mock: 'list',
    tagline: '适配剪映 6.0+ 草稿结构离线解析、字体字幕与路径批量处理。',
    desc: '无需启动剪映客户端，直接离线解析剪映 6.0+ 加密草稿结构，支持批量替换丢失素材路径、统一字幕样式、清理冗余缓存与导出字幕文本，草稿目录保存一次即可。',
    feats: ['深度兼容剪映 6.0+ 新版草稿格式', '异地交接草稿一键重连素材路径', '多草稿字幕字体与字号批量统一', '无需打开剪映离线秒级解析处理'] },
  { id: 'jianying-draft-library', g: 'post', name: '剪映小工具 · 草稿库', short: '剪映草稿库', icon: '🗄', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.9.0', size: '内置', mock: 'grid',
    tagline: '团队剪映草稿打包共享与 SHA-256 完整性校验还原。',
    desc: '将本机剪映草稿连同引用的散落素材自动归拢打包上传至团队共享草稿库，同事下载后一键还原至本机剪映草稿目录，全程 SHA-256 校验杜绝缺素材红叹号。',
    feats: ['自动归拢草稿引用的全盘散落素材', '上传与还原双向 SHA-256 完整性校验', '缺失素材自动预警与安全回收', '支持草稿版本历史回溯与协同交接'] },
  { id: 'jianying-draft-split', g: 'post', name: '剪映草稿分集器', short: '草稿分集', icon: '📂', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.9.0', size: '内置', mock: 'list',
    tagline: '把数十集合并精修的大草稿，一键无损拆成逐集独立草稿。',
    desc: '许多剪辑师习惯在一个长草稿里统一调色配乐，交付时用本工具扫描集段分割点，自动将长时间线无损拆分为 EP01~EP80 独立剪映草稿并保留全部轨道特效。',
    feats: ['保留全部音频、字幕、滤镜与关键帧', '集段接缝自动识别与短尾段智能合并', '逐集生成独立可用的标准剪映草稿', '同步生成每集起止时间码核对清单'] },

  /* ───────────── 6. 资产与 Skill · SKILLS (2 项) ───────────── */
  { id: 'skill-hub', g: 'skills', name: '资产与 Skill · 精选拉片与提示词库', short: '资产与 Skill 库', icon: '🧩', badge: '25 Skills·千部拉片', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.9.4', size: '内置', mock: 'flow',
    tagline: '本地内置 25 项实战创作 Skills、四路成片 78 镜横评、1,019 部爆款拉片与 333 种动画视觉提示词。',
    desc: '将短剧与 AI 漫剧全链路核心创作干货完整离线内置到客户端：包含小说拆书、15大题材钩子、去AI腔剧本写作、分镜调度、Seedance/Kling多模型视频提示词、冷热兵器视觉导演等 25 项可一键导入本地 AI 工具的 Skills，配套四套短剧 Skills 78 镜真实成片横评、1,019 部短剧/漫剧拉片解析与 333 种动画运镜提示词。',
    feats: ['内置 25 项短剧漫剧全链路实战 Skills（支持一键导入本地 AI 工具）', '内置 1,019 部爆款短剧与 AI 漫剧深度拉片解析及万字逐集拆解报告', '内置四路短剧 Skills 78 条真实视频提示词横评与三大防翻车铁律', '内置 333 种动画运镜提示词与 480 项动态交互灵感一键复制'] },
  { id: 'bgm-recommender', g: 'skills', name: 'BGM 情绪智能推荐', short: 'BGM 推荐', icon: '🎵', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.9.0', size: '内置', mock: 'wave',
    tagline: '识别场次剧情情绪与反转节奏，自动匹配曲库 BGM 与切入点。',
    desc: '分析剧本对白冲突或画面情绪曲线（压迫、虐恋、高燃逆袭、悬疑反转），从本地资产曲库中智能推荐契合度最高的配乐并标注高潮入点，首月免费开放无积分门槛。',
    feats: ['剧本与画面情绪曲线自动识别', '逆袭 / 悬疑 / 甜宠等短剧曲风精准匹配', '智能标注音乐高潮卡点与淡入切入点', '首月全功能免费开放 · 零积分消耗'] },

  /* ───────────── 7. 休闲与账号生态 · LOUNGE & ECO (7 项) ───────────── */
  { id: 'entertainment-suite', g: 'lounge', name: '影音与单机游戏大厅', short: '影音与游戏', icon: '🎮', badge: '影视·音乐·游戏', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.9.0', size: '内置', mock: 'game',
    tagline: '花花影视、洛雪音乐与 7 款经典休闲游戏，渲染等待时轻松一刻。',
    desc: '内置花花影视播放器、洛雪音乐在线畅听，以及斗地主、大富翁、坦克大战、2048、消消乐、俄罗斯方块等休闲游戏与局域网屏幕共享工具，导出长片等待时随时放松。',
    feats: ['花花影视高清播放与洛雪音乐畅听', '7 款休闲小游戏 + 团队趣味排行榜', '局域网联机互动与屏幕共享预览', '永久免费内置，零广告清爽体验'] },
  { id: 'desktop-pet', g: 'lounge', name: '金渐层花花桌宠', short: '花花桌宠', icon: '🐾', badge: '桌面陪伴', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.9.0', size: '内置', mock: 'pet',
    tagline: '招牌金渐层小猫花花领衔，478 位桌宠角色置顶陪伴并联动报喜。',
    desc: '原生分层透明置顶桌面精灵，由星尘金渐层小猫“花花”领衔，支持 478 位角色切换、自由无级缩放与鼠标穿透模式；后台分集导出或续点完成时会主动跳出气泡报喜。',
    feats: ['招牌金渐层花花 + 478 位角色自由切换', '窗口透明置顶与剪辑时自动鼠标穿透', '自由缩放尺寸，按需加载超低内存占用', '联动后台导出与 831 任务完成主动报喜'] },
  { id: 'team-chat', g: 'lounge', name: '好友与剧组即时聊天', short: '好友聊天', icon: '💬', badge: '好友·局域网·建群', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.9.0', size: '内置', mock: 'chat',
    tagline: '好友号秒加好友、局域网与云端建群沟通，十万消息丝滑滚动。',
    desc: '客户端顶栏与独立页随时唤起的好友与剧组通讯中心：每位注册用户拥有专属好友号，支持私聊、剧组建群、截图粘贴与音视频内联预览，虚拟列表十万条记录零卡顿。',
    feats: ['专属好友号一键加好友与剧组建群', '虚拟视口引擎支撑十万条消息零卡顿', '截图、表情包、语音与审片视频内联预览', '局域网内网与云端双模式实时互通'] },
  { id: 'membership-center', g: 'lounge', name: '首月免费权益中心', short: '免费权益中心', icon: '🎁', badge: '首月全免', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.9.0', size: '内置', mock: 'wallet',
    tagline: '首月全功能免费开放 · 当前暂不启用积分制，网页与客户端权益实时同步。',
    desc: '首月上线福利期内，客户端与官网已上线的所有短剧漫剧工具均免费不限次开放使用，无积分扣减、无试用次数门槛；支持 Ed25519 离线权益租约断网畅用，积分系统将在后续版本另行规划开发。',
    feats: ['首月全功能免费开放 · 畅享全部已上线模块', '当前无积分制 · 零积分消耗零次数限制', '网页端与 Windows 客户端统一账号状态同步', 'Ed255519 离线权益租约支持断网出差畅用'] },
  { id: 'recharge-center', g: 'lounge', name: '账号绑定与权益兑换', short: '权益与兑换', icon: '💳', badge: '首月免充', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.9.0', size: '内置', mock: 'wallet',
    tagline: '首月全功能免费无需充值购买积分，支持激活卡密核验。',
    desc: '当前版本处于首月全功能免费开放阶段，暂未开启积分计费，无需购买积分加油包即可直接使用全部已上线功能；同时保留激活码激活与工作室权益卡密兑换通道。',
    feats: ['首月免费期无需充值即可畅用全部已上线功能', '当前无积分制（积分体系后续版本再行规划）', '支持工作室授权码与卡密一键核验绑定', '官网与客户端统一账号信息实时同步'] },
  { id: 'usage-guide', g: 'lounge', name: '新电脑开箱使用教程', short: '使用教程', icon: '📘', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.9.0', size: '内置', mock: 'doc',
    tagline: '新同事入职第一天，跟着交互式图文清单半小时跑通全流程。',
    desc: '内置离线交互式《花花工具箱全流程上手指南》，手把手讲解官网注册、831 助手采集、原版 VSR 去字幕、FFmpeg 语音识别粗剪与剪映草稿路径配置。',
    feats: ['注册绑定图文分步指引', '831 助手、VSR 去字幕与粗剪新人快速上手', '剪映草稿目录与运行库配置自检清单', '离线内置随时查阅，降低团队培训成本'] },
  { id: 'bug-feedback', g: 'lounge', name: '问题反馈与修复回执', short: 'Bug 反馈', icon: '🐞', unlockTier: 'free_forever', tier: 'free', standalone: false, cloudCoreProtected: false, ver: '6.9.0', size: '内置', mock: 'list',
    tagline: '客户端与官网一键粘贴截图提单，站长修复回执实时推送。',
    desc: '遇到异常或有新功能建议时，可直接粘贴现场截图并附带环境诊断摘要提交工单；站长处理回复后，修复回执将直接推送至你的客户端与网页记录列表。',
    feats: ['支持 Ctrl+V 直接粘贴多张现场截图', '自动附带系统与运行库环境摘要便于排查', '官网与客户端反馈记录双向互通', '站长处理进度与修复回执主动通知'] }
];

HH.plans = [
  { id: 'free', productId: '', planTier: 'free', name: '首月免费', badge: '新用户', price: 0, bonusFen: 0, unit: '/ 首 30 天', points: '注册即享 · 全部功能免费', editors: 16, tasks: 12,
    feats: ['注册登录即开始计时 30 天', '全部已上线功能免费使用', '选片下载、去字幕、配音、分集、粗剪全流程', '同一账号同时只能在一台电脑登录'] },
  { id: 'pro_m_auto', productId: 'sub_pro_m_auto', planTier: 'pro_monthly', name: '连续包月', badge: '最划算', price: 30, bonusFen: 0, unit: '/ 月', points: '每月自动续费 · 可随时取消', editors: 16, tasks: 12, hot: true,
    feats: ['全部已上线功能不限次使用', '每月到期自动扣费 ¥30 续订，可随时取消', '比单月购买每月省 ¥9', '同一账号同时只能在一台电脑登录'] },
  { id: 'pro_m', productId: 'sub_pro_m', planTier: 'pro_monthly', name: '单月', badge: '', price: 39, bonusFen: 0, unit: '/ 30 天', points: '一次购买 · 到期不自动续费', editors: 16, tasks: 12,
    feats: ['全部已上线功能不限次使用', '短剧下载、数据汇总、VSR 去字幕、TTS 配音', '智能分集、粗剪、剪映草稿与审片交付', '到期不自动续费，需要时再买'] }
];

HH.packs = [
  { id: 'pack_30', name: '300 积分（AI 服务）', price: 30, points: 300, bonusPoints: 30, bonus: '加赠 30 积分', bonusFen: 0, badge: '积分' }
];

HH.payChannels = [
  { id: 'wechat_native', name: '微信支付', color: '#07C160' },
  { id: 'alipay', name: '支付宝', color: '#1677FF' },
];

HH.models = ['OpenAI', 'Gemini', 'Veo', 'Imagen', 'Claude', 'DeepSeek', 'Kimi', '通义千问', '通义万相', '豆包 Seedance', 'Seedream', '即梦', '可灵 Kling', '海螺 MiniMax', 'Vidu', 'Runway', 'Luma', 'Pika', 'PixVerse', 'Flux', 'Midjourney', 'Stability', 'Ideogram', 'Recraft', '混元', '智谱 GLM', 'CogVideoX', 'Grok', 'Mistral', 'Ollama', 'vLLM', 'OpenRouter', 'SiliconFlow', 'Groq', 'Bedrock', 'Azure OpenAI', 'Firefly', 'RunningHub', 'fal.ai', 'Replicate'];

HH.accents = [
  { id: 'golden', name: '金渐层暖琥珀', swatch: '#E2952C' },
  { id: 'lilac', name: '淡雅丁香紫', swatch: '#7C5CFF' },
  { id: 'mint', name: '护眼翡翠绿', swatch: '#12A672' },
  { id: 'fog', name: '雾灰岩蓝', swatch: '#52627A' }
];

HH.changelog = [
  { ver: '6.9.32', date: '2026-12-30', title: '花花工具箱 6.9.32 · 从对话排片到导出', items: [
    '花花剪辑可从素材库直接排片，在对话中按镜头分割、用本机语音识别生成字幕、调整倍速、自动调色和柔肤。',
    '对话改片实时显示方案和多个光标的操作进度。默认预览后应用，可在执行设置里改为直接应用。',
    '可仅应用到时间线。要求导出时可另行确认，随后在对话里查看导出进度与结果。保留原素材和已有导出文件。',
    '修复主轨联动造成的位置偏差。要求留空时，方案会明确提示关闭联动，支持整组撤销。',
    '修复英文增强语音包重复下载，保留既有安装。对话改片权限仍由站长控制，软件更新面向全部用户。'
  ]},
  { ver: '6.9.31', date: '2026-12-30', title: '花花工具箱 6.9.31 · 对话改片与画布余额同步', items: [
    '花花剪辑支持在右侧对话中调整字幕、音量、分割点和转场。先预览方案，再确认应用，支持整组撤销。',
    '站长可以在 AI 运行模式中切换关闭、管理员测试和正式运营，并用已绑定的 A6 模型测试改片。',
    '画布登录后按官网账号同步个人积分和团队额度，回到画布时刷新余额。',
    '6.9.30 客户端有匹配安装包缓存时优先下载差量。校验失败会自动回退。'
  ]},
  { ver: '6.9.30', date: '2026-12-29', title: '花花工具箱 6.9.30 · 独立画布与 TikTok 登录修复', items: ['花花画布改为独立窗口，增加专属启动动画，重复打开时保留编辑进度。','站长可在花花画布后台绑定 A6 API、测试文本生成并选择开放模型。','TikTok 登录使用本机已保存的代理，支持验证弹窗、白屏恢复和网络错误重试。','花花剪辑修复撤销记录保存与片尾抽帧。','新版更新器支持差量包、暂停续传和完整性校验，找不到匹配的差量包时自动使用完整包。'] },
  { ver: '6.9.29', date: '2026-12-29', title: '花花工具箱 6.9.29 · 画布与剪辑更新', items: ['花花画布支持素材库、团队协作和价格变动确认。','花花剪辑优化导入后的播放预览，素材恢复连接后自动重试。','站长后台新增画布管理与音效配置。'] },
  { ver: '6.9.28', date: '2026-12-29', title: '花花工具箱 6.9.28 · TikTok 换机下载修复', items: [
    '新电脑只能获取剧集目录时，提示在本机登录 TikTok，登录后自动重新扫描。已开始的队列可继续下载失败的分集。',
    '高清地址失效时自动刷新并尝试同一分集的备用地址，区分登录、播放地址和视频服务器错误。'
  ] },
  { ver: '6.9.27', date: '2026-12-29', title: '花花工具箱 6.9.27 · TikTok 短剧下载修复', items: [
    '修复扫描出剧集后下载失败的问题。桌面端使用本机 TikTok 登录状态和代理设置，视频保存到所选目录。',
    '优先下载可用的高清 MP4。排队期间播放地址过期时，自动重新获取对应分集的地址。'
  ] },
  { ver: '6.9.26', date: '2026-12-26', title: '花花工具箱 6.9.26 · 边剪边看与片段调整', items: [
    '剪辑时逐段显示新增片段，预览画面跟随播放头更新。',
    '改进倒放、滤镜强度和预设关键帧，缩短片段时按比例调整关键帧位置。',
    '修复 TikTok 登录状态识别问题。'
  ] },
  { ver: '6.9.25', date: '2026-12-25', title: '花花工具箱 6.9.25 · 找回密码与后台查看', items: [
    '忘记密码时，可从客户端或官网进入找回密码页面，通过邮箱验证码重置密码。',
    '站长可为用户重置密码。密码变更后，原有登录会话失效。',
    '云端剪辑关闭时，站长仍可查看已有配置与 Agent Skill，付费调用保持关闭。'
  ] },
  { ver: '6.9.24', date: '2026-12-24', title: '花花工具箱 6.9.24 · 画面调整与蒙版', items: [
    '剪辑工作区可调整面板宽度与时间线高度，竖屏预览更清晰。',
    '支持框选片段，在播放器中拖动画面或按住 Ctrl 滚动鼠标滚轮缩放。',
    '可在预览画面中拖动手柄调整蒙版，锁定轨道时会提示操作限制。'
  ] },
  { ver: '6.9.23', date: '2026-12-24', title: '花花工具箱 6.9.23 · 素材导入与时间线剪辑', items: [
    '重复导入素材时可查看每次导入的结果，素材删除键也可以自定义。',
    '时间线可围绕播放头缩放，支持批量分离原声、标记入点和出点并导出选定区域。',
    '本机 MCP 执行剪辑计划时，可查看每批操作的步骤，并跟随时间线预览进度。'
  ] },
  { ver: '6.9.22', date: '2026-12-24', title: '花花工具箱 6.9.22 · 本机字幕识别与多轨剪辑', items: [
    '安装可选语音模型后，可在本机识别字幕，并按剧本对齐台词。',
    '支持调整轨道顺序和整轨音量。导出剪映草稿时，可指定另一台电脑的素材目录。'
  ] },
  { ver: '6.9.21', date: '2026-12-18', title: '花花工具箱 6.9.21 · 对话配乐与本地音效', items: [
    '可在剪辑对话中添加背景音乐和音效，先预览，手动应用后可整组撤销。',
    '指定本地音效库时只使用库内素材，可用数量不足时提示补充素材。'
  ]},
  { ver: '6.9.20', date: '2026-12-18', title: '花花工具箱 6.9.20 · 剪辑对话与本机编辑', items: [
    '剪辑对话支持在本机处理部分编辑指令，改进每轮对话的操作反馈。',
    '优化对话改片的动作校验和失败提示，云端功能仍受服务状态及账号权限限制。'
  ]},
  { ver: '6.9.19', date: '2026-12-18', title: '花花工具箱 6.9.19 · 剪辑对话与服务配置', items: [
    '优化剪辑对话的发送操作和服务可用状态提示。',
    '改进后台渠道绑定和功能配置同步，实际可用范围以服务状态及账号权限为准。'
  ]},
  { ver: '6.9.18', date: '2026-12-18', title: '花花工具箱 6.9.18 · 剪辑与声音设计', items: [
    '视频配声可按类别选择方案，生成前查看分项价格、合计与账户余额。',
    '音乐音效按 AI 声音设计、本地库和洛雪音乐分组，优化窄栏操作。',
    '优化粗剪与对话的方案选择和费用提示，云端功能以账户权限和服务配置为准。'
  ]},
  { ver: '6.9.16', date: '2026-12-17', title: '花花工具箱 6.9.16 · 剪辑联机与操作进度', items: [
    '花花剪辑逐步展示 Codex 操作光标，批量编辑仍可一次撤销。',
    '对话、粗剪和音乐音效分开匹配服务，云端可用性以站长配置和计费状态为准。',
    '官网下载前重新核对版本和安装包校验值。'
  ]},
  { ver: '6.9.15', date: '2026-12-16', title: '花花工具箱 6.9.15 · 剪辑与工作台更新', items: [
    '声音和字幕方案记住上次选择，工具箱同步已登录的同名云端账号。',
    '快剪按画面换镜切分，声音精修保留同步画面。预加载相邻镜头，解码时保留上一帧。',
    '文件夹内视频可按自然顺序拖入轨道。最近项目从主轨选择高光封面，失效素材自动回退。',
    '工作台自动检查新版本，更新下载校验完整性。'
  ] },
  { ver: '6.9.14', date: '2026-12-16', title: '花花工具箱 6.9.14 · 统一剪辑入口', items: [
    '花花剪辑统一打开新版独立软件，移除旧版剧集粗剪分类。旧收藏和快捷入口同步跳转。',
    '导入剧本后选择声音与剪辑方法，支持分段配乐、多轨拖动和字幕调整。移除时间线总进度条。',
    '后台按渠道管理剪辑方法，云端计费保持锁定。'
  ] },
  { ver: '6.9.13', date: '2026-12-16', title: '花花工具箱 6.9.13 · 花花剪辑', items: [
    '新增独立花花剪辑窗口，导入剧本、选声音、选剪辑方法后生成可编辑草稿。',
    '支持本机试剪、分段配乐、字幕批量调整和多轨拖动，移除时间线总进度条。',
    '站长后台支持按渠道管理剪辑方法。云端 AI 剪辑暂未开放，不扣费。'
  ] },
  { ver: '6.9.12', date: '2026-12-13', title: '花花工具箱 6.9.12 · 本机组件自动识别', items: [
    '组件检查窗口显示本机已就绪项目、待安装项目和预计下载量，支持重新检测。',
    '复用通过检测的配音模型和旧版粗剪、剪辑运行库，全部就绪直接进入工具箱。'
  ] },
  { ver: '6.9.11', date: '2026-12-13', title: '花花工具箱 6.9.11 · 全员更新', items: [
    '新装、旧版升级和绿色版首次启动统一核对所选组件，支持分卷重试。全部资源下载约 25 GB。',
    '会员显示按登录账号同步套餐名称和剩余天数，剧集日报按账号隔离。'
  ] },
  { ver: '6.9.10', date: '2026-12-13', title: '花花工具箱 6.9.10 正式版 · 私人日报与组件安装', items: [
    '剧集日报、台账、导出及每日采集按账号隔离。无法确认归属的旧记录保留在原存储中，不会公开显示。',
    '安装时可选择两套 TTS、语音识别与粗剪、AI 剪辑、洛雪音乐和影视播放库。所选组件校验通过后才能启动。',
    '大文件分卷校验，失败后重新运行安装器可复用已验证分卷。已安装用户也可以在运行库中心补装。'
  ] },
  { ver: '6.9.9', date: '2026-12-13', title: '花花工具箱 6.9.9 正式版 · 好友聊天与短剧剪辑更新', items: [
    '聊天窗口沿用工作台登录状态，新增会话置顶、消息免打扰、退出和重新加入公共大厅。',
    '修复工作台未读角标不同步，支持全部标为已读。修改登录密码时可在弹窗中查看结果。',
    '改进剧集粗剪的台词提取、字幕分行与剪映草稿导出，增加去字幕处理选项。',
    '更新 831 助手的剧集下载、时长统计与分工功能，优化主流视频选集下载。',
    '改进花花影视播放控制、洛雪音乐启动以及桌面端与站长的消息同步。'
  ]},
  { ver: '6.9.8', date: '2026-12', title: '花花工具箱 6.9.8 正式版 · 首月优惠、单机登录、去字幕 VSR、花花影视新播放器', items: [
    '首次使用自动开始首月计时，首月全部功能免费；会员价格：连续包月 ¥30（自动续费）/ 单月 ¥39',
    '同一账号同时只允许一台电脑登录，取消一机一码限制',
    '去字幕只保留 VSR，内置 2D / 3D × 快速 / 均衡 / 精细预设，一键安装',
    '花花影视：YouTube 风格播放器、玻璃质感主界面，首次播放自动补齐播放组件',
    '爆款音乐：修复重复提示、后台残留播放、进度条消失',
    '831 工具箱重新设计；去掉独立窗口 / 大窗 / 浏览器打开；精简全部界面说明文字'
  ] },
  { ver: '6.9.7', date: '2026-12', title: '花花工具箱 6.9.7 正式版 · 统一安装包与一键更新', items: [
    '包含 6.9.6 全部界面与功能更新，重新构建完整安装包（安装版 / 绿色版 / 后台管理）',
    '前端资源缓存标识升级，更新后自动加载新界面'
  ] },
  { ver: '6.9.6', date: '2026-12', title: '花花工具箱 6.9.6 正式版 · 程序坞重做、去字幕多模式、花花影视新界面', items: [
    '程序坞重做：开机常驻、用过的功能自动加入可再次打开、不用时自动隐藏、当前功能高亮；窗口按钮移到右上角',
    '去字幕修复并新增无痕擦除 / 柔化模糊 / 压暗遮挡条三种方式；智能分集集数可留空自动探测，按原比例导出只出成片',
    '花花影视全新视频站式界面；花花聊天、Skill 库、前期选片下载器统一花花配色，深色模式不再出现白卡片',
    '音乐一键播放洛雪后台运行、主题跟随、空格播放暂停；修复休闲娱乐卡片再次打开失效与窗口层级错乱'
  ] },
  { ver: '6.9.5', date: '2026-12', title: '花花工具箱 6.9.5 正式版 · 暖白首屏、TTS 配音与智能分集界面重设计', items: [
    '首次打开桌面端与官网统一为暖白外观：桌面启动画面改为奶油暖白 + 花花徽标，深色「星点开屏」动画改为在设置中手动开启或点击欣赏',
    'TTS 配音 1/2 重设计：顶部引擎切换与状态工具条、环境体检清单 + 一键补齐面板、居中启动卡；Index-TTS2 原生配音页改为「音色 → 情感 → 台词 → 结果」双栏暖白布局，VoxCPM2 同步换肤',
    '智能分集重设计：全套成片 / 自由分集 / 草稿分集三模式卡片、连线式六步进度条、8 种分集方式两列紧凑网格',
    '官网新增真实客户端界面截图展示，与桌面端界面保持一致'
  ] },
  { ver: '6.9.4', date: '2026-12', title: '花花工具箱 6.9.4 正式版 · 彻底修复打开白屏与重制 6 步顺序实操引导', items: [
    '彻底修复客户端打开白屏问题：主窗口句柄创建前预启用圆角无边框外框（零中途样式抖动）、WebView2 后台预渲染就绪后再无缝切换、移除外部字体阻塞与误触发重载逻辑，并增加全局界面异常自愈兜底',
    '重制 6 步实操交互引导：严格等待星点开机动画结束后再弹出，按侧栏从上到下真实顺序依次引导（前期选片 → 数据汇总 → 花花剪辑工具组 → 后期成片 → 资产与 Skill → 831 工具箱），修复气泡与卡片重叠及曜石黑深色模式显示问题',
    '安装与自动升级进一步扩展清理 WebView2 历史脚本与网络缓存，保留全部本地账号、导出目录记忆与项目数据'
  ] },
  { ver: '6.9.3', date: '2026-12', title: '花花工具箱 6.9.3 正式版 · 全量离线内置 25 项实战 Skills、1,019 部拉片库与 333 种动画提示词', items: [
    '「资产与 Skill」全面升级为本地离线内置干货库（移除全部外部网站跳转）：预置短剧全流程 11 阶、冷热兵器视觉导演、知识卡片生成、产品拆解 PRD、肖像防撞脸筛查等 25 项完整 Agent Skills（支持一键导入本地 AI 工具）',
    '内置四路短剧 Skills 同一剧本 78 镜真实成片横评（含 78 条真实视频提示词、80 项角色场景资产提示词与三大防穿帮铁律）',
    '离线内置 1,019 部短剧与 AI 漫剧深度拉片解析库（含 18 部万字逐集拆解全文与一键对标仿写指令）、333 种动画与奥斯卡经典视觉提示词及 480 项动态交互词典'
  ] },
  { ver: '6.9.2', date: '2026-12', title: '花花工具箱 6.9.2 正式版 · 统一单桌面客户端极简架构（移除多余独立子桌面图标）', items: [
    '桌面与开始菜单精简为唯一客户端「花花工具箱」，安装与在线自动更新时自动清理多余的「花花画布」「花花剪辑」独立桌面快捷方式与启动器',
    '「花花画布」与「花花剪辑」正在专项开发中（敬请期待），开发完成后直接在花花工具箱内点击即可弹出独立窗口，无需安装多个桌面端',
    '内置启动自动检测更新弹窗、一键下载完自动关闭当前窗口并直接打开新版本，零白屏无锁覆盖升级'
  ] },
  { ver: '6.9.1', date: '2026-12', title: '花花工具箱 6.9.1 正式版 · 启动自动弹窗提示更新、一键下载关闭重启与零白屏无锁覆盖修复', items: [
    '启动自动检测并弹窗提示新版本：点击「立即一键更新」即可自动完成高速下载、自动关闭当前窗口并直接打开新版本',
    '彻底修复云端账号登录态下软件内检查/下载更新 401 失败的问题',
    '彻底根治覆盖更新失败与重开白屏：安装器全目录进程树无遗漏释放 + NTFS 占用文件智能改名替换 + 先完整写入新文件再清理旧分包 + 自动刷新 WebView2 缓存'
  ] },
  { ver: '6.9', date: '2026-12', title: '花花工具箱 6.9 正式版 · 首月全功能免费无积分与核心剪辑去字幕体验全面升级', items: [
    '首月全功能免费开放 & 暂不启用积分制：所有已上线模块零积分、零试用次数门槛畅享；官网与桌面客户端版本信息实时同步',
    '保留「花花星点开屏」开机粒子小猫动画；「花花画布」与「花花剪辑」显示「开发中 · 敬请期待」，其余全部工具率先正式上线',
    '视频去字幕恢复原版花花 VSR 系统（PaddleOCR + STTN/ProPainter/LaMa）并修复内置播放器与八向拖拽选框；剧集粗剪全屏铺满、采用纯 FFmpeg + 离线语音识别对齐；TTS 配音 1/2 紧凑一屏全览；PS 封面批量出图结束后自动关闭 Photoshop 进程；全站所有导出目录保存一次即可永久记忆'
  ] },
  { ver: '6.8', date: '2026-12', title: '花花工具箱 6.8 正式版 · 苹果圆角界面、实操交互引导与免登秒开画布', items: ['开机圆角小猫呼吸光环与苹果风圆角登录窗口（配备红黄绿关闭/最小化/缩放控制栏）', '全新镂空实操交互新手引导（高亮真实界面按钮、点击实际功能自动进入下一步）', '前期选片自动加载并原生内嵌最新本地 TikTok 短剧下载器，热门配乐单窗口直连洛雪自动搜播且底部提示 5 秒渐隐'] },
  { ver: '6.7', date: '2026-12', title: '花花工具箱 6.7 正式版 · 多模态工作台与海外 TK 数据看板', items: ['恢复玻璃质感工作台与黑色花花 Logo，新增深邃曜石黑外观、修复开机小猫耳朵遮挡与顶栏配色融合', '海外 TikTok 热榜原剧直达修复并新增「TK 数据分析」看板，全能短剧下载升级为纯内置直连客户端'] },
  { ver: '6.6', date: '2026-12', title: '花花工具箱 6.6 正式版 · 花花金玻璃工作台与全能短剧视频下载 3.1.0', items: ['全新「花花金」玻璃质感工作台、新版金渐层花花头像、Mac 风格侧边栏与全功能一览页', '前期选片全面升级「全能短剧视频下载 3.1.0」，自动识别本机全能短剧视频下载器并内置无水印批量直连', '站长专用「花花后台」桌面直登单文件工具 (HuahuaAdmin-x64.exe) 同步上线'] },
  { ver: '6.2', date: '2026-12', title: '花花工具箱 6.2 正式版 · 七大创作工作流空间焕新', items: ['重构为数据汇总、漫剧创作、831 助手、花花剪辑、后期成片、资产与 Skill、休闲生态七大清晰工作流空间', '官网与 Windows 客户端账号注册、统一账号登录与同一份实时账单全面打通', '默认深炭护眼视觉 + 星尘金渐层花花形象与悬浮实时在线客服体验升级'] },
  { ver: '6.0', date: '2026-11', title: '花花工具箱 6.0 架构升级 · 双模微内核与双桶账本', items: ['Go 本机微内核与 WebView2 桌面壳融合，卸载完整保留个人作品数据', '会员积分 + 永久积分双桶账本与 Ed25519 防篡改离线权益租约', '微信支付、支付宝和充值加赠功能上线'] },
  { ver: '5.6.12', date: '2026-08', title: '海外漫剧与 831 自动化套件', items: ['海外双英文模型字幕匹配与 FunASR 离线语音粗剪', '831 定时续点与角色场景资产图相似度批量上传', '剪映 6.0+ 草稿离线批处理与拆集适配'] },
  { ver: '5.0.0', date: '2026-03', title: '花花桌宠陪伴与剧组协同生态', items: ['478 位桌宠角色与后台导出任务报喜联动', '好友建群即时聊天与休闲影音游戏大厅', '多套护眼配色主题'] }
];

HH.faqs = [
  { q: '怎么收费？', a: '新用户首次使用起 30 天内全部功能免费。之后开通会员即可继续使用：连续包月 ¥30/月（每月到期自动扣费续订，可随时取消），或单月 ¥39（30 天，到期不自动续费）。同一账号同时只能在一台电脑登录。' },
  { q: '为什么「花花画布」和「花花剪辑」显示灰色「开发中 · 敬请期待」？', a: '为了追求极致体验，「花花画布」与「花花剪辑」当前正在专项开发中（不单独生成多个桌面端，开发完成后直接在「花花工具箱」内点击即可弹出独立大窗工作台），其余全部功能已率先正式上线供大家免费使用。' },
  { q: '「资产与 Skill」模块里内置了哪些核心干货？', a: '花花工具箱已在客户端本地离线内置了 25 项短剧漫剧全流程实战 Skills（涵盖小说拆书、15大题材钩子、分镜、多模型视频提示词、兵器视觉导演等，支持一键导入本地 AI 工具）、四套短剧 Skills 78 镜真实成片横评、1,019 部爆款短剧/AI漫剧深度拉片解析以及 333 种可一键复制的动画运镜提示词。' },
  { q: '软件有新版本时如何升级？', a: '打开花花工具箱时会自动检测官网与云端最新版本并弹出提示框；点击「立即一键更新」，软件会自动下载校验安装包、自动关闭当前窗口完成无锁升级并重新打开新版本，您的所有导出目录记忆、草稿与账号数据均 100% 保留。' },
  { q: '如何下载安装并在客户端完成注册？', a: '下载并安装花花工具箱主程序（HuahuaToolbox-Setup-x64.exe）后打开客户端，在「注册绑定」页复制显示的本机设备码（HHM-...），粘贴到官网「激活码安全注册」区即可生成专属绑定验证码（HHV-...），返回客户端提交即刻完成注册并免费畅用全部功能。' },
  { q: '所有导出目录每次打开软件都要重新选一遍吗？', a: '不需要！全站所有创作、粗剪、分集、混剪、去字幕、封面与剪映小工具均已支持本地持久化目录记忆——所有导出目录只需选择保存一次即可永久生效。' }
];
