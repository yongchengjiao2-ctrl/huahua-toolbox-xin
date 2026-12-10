import { lazy, type ComponentType, type LazyExoticComponent } from "react";
import {
  BookMarked,
  BookOpen,
  BookOpenText,
  Brush,
  Bug,
  ChartColumn,
  ChartPie,
  Clapperboard,
  ClipboardList,
  CreditCard,
  Download,
  Eraser,
  FileDown,
  FilePlus2,
  Film,
  Gamepad2,
  Gem,
  Globe,
  HardDrive,
  Headphones,
  House,
  ImagePlus,
  ImageUp,
  Library,
  ListChecks,
  ListOrdered,
  MessagesSquare,
  Mic,
  MonitorPlay,
  Music,
  NotebookPen,
  Palette,
  PawPrint,
  PenLine,
  Puzzle,
  Replace,
  ScanLine,
  Scissors,
  Settings,
  Shuffle,
  Split,
  SquareTerminal,
  Swords,
  TrendingUp,
  Wallet,
  WandSparkles,
  Waypoints,
  Workflow,
  Boxes,
  type LucideIcon,
} from "lucide-react";
import type { CatalogTool } from "@/core/session";

export type SpaceId =
  | "home"
  | "preselect"
  | "data"
  | "create"
  | "script"
  | "aiedit"
  | "post"
  | "skills"
  | "lounge"
  | "eco"
  | "more";

export interface SpaceDef {
  id: SpaceId;
  name: string;
  /** 分类页英文眉标 */
  eyebrow: string;
  enLabel?: string;
  /** 分类一句话说明 */
  desc: string;
  /** 分类专属标识色（制造明确视觉重点） */
  color: string;
  color2: string;
  icon: LucideIcon;
  /** 侧栏中是否作为独立创作分类显示 */
  inSidebar: boolean;
}

/** 8 大清晰创作工作流分类（前期选片置顶）；831 工具箱置于休闲娱乐下方；生态与系统配置整合进顶部/底部设置界面 */
export const SPACES: SpaceDef[] = [
  {
    id: "preselect",
    name: "前期选片",
    eyebrow: "PRE-SELECTION",
    enLabel: "PRE-SELECTION",
    desc: "全能短剧视频下载 3.1.0 无水印批量选片下载、本地客户端联动与一键送入去字幕或花花剪辑。",
    color: "#FFB020",
    color2: "#FFD36B",
    icon: Download,
    inSidebar: true,
  },
  {
    id: "data",
    name: "数据汇总",
    eyebrow: "DATA HUB",
    enLabel: "DATA HUB",
    desc: "海外 TikTok 与国内短剧热榜、剧集数据日报、在制台账、今日任务与个人备忘提醒。",
    color: "#FF8A3D",
    color2: "#FFB37A",
    icon: ChartColumn,
    inSidebar: true,
  },
  {
    id: "create",
    name: "花花画布",
    eyebrow: "HUAHUA CANVAS",
    enLabel: "HUAHUA CANVAS",
    desc: "AI 短剧漫剧分镜与无限节点协同画布（正在深度打磨升级 · 敬请期待）。",
    color: "#8E939E",
    color2: "#B6BAC3",
    icon: Waypoints,
    inSidebar: true,
  },
  {
    id: "aiedit",
    name: "花花剪辑",
    eyebrow: "HUAHUA EDIT",
    enLabel: "HUAHUA EDIT",
    desc: "封面生成、文案处理、剧集粗剪、双模型 TTS 配音、音乐音效库、去字幕与黑边检测（花花剪辑主引擎深度打磨中 · 敬请期待）。",
    color: "#E9A23B",
    color2: "#F6CB7A",
    icon: Scissors,
    inSidebar: true,
  },
  {
    id: "post",
    name: "后期成片",
    eyebrow: "POST PRODUCTION",
    enLabel: "POST PRODUCTION",
    desc: "严格步骤智能分集、一屏智能混剪、AI 智能初审与联动审片、首帧替换、重命名与剪映版本修改及批处理。",
    color: "#FF9466",
    color2: "#FFC09E",
    icon: Clapperboard,
    inSidebar: true,
  },
  {
    id: "skills",
    name: "资产与 Skill",
    eyebrow: "SKILLS",
    enLabel: "SKILLS",
    desc: "内置 16+ 项短剧/漫剧全链路实战 Skills、四路成片横评、1,019 部爆款拉片解析、333 种动画视觉提示词与 BGM 推荐库。",
    color: "#D98A3A",
    color2: "#EDB574",
    icon: Puzzle,
    inSidebar: true,
  },
  {
    id: "lounge",
    name: "休闲娱乐",
    eyebrow: "LOUNGE",
    enLabel: "LOUNGE",
    desc: "花花影视、洛雪音乐、休闲单机小游戏与摇尾巴金渐层花花桌宠。",
    color: "#FF7F8E",
    color2: "#FFB3BA",
    icon: Gamepad2,
    inSidebar: true,
  },
  {
    id: "script",
    name: "831 工具箱",
    eyebrow: "831 TOOLBOX",
    enLabel: "831 TOOLBOX",
    desc: "831 网页内嵌工作台与右侧配套辅助工具箱。",
    color: "#F2B33D",
    color2: "#FFDA85",
    icon: BookOpen,
    inSidebar: true,
  },
  {
    id: "eco",
    name: "设置与生态",
    eyebrow: "SETTINGS",
    enLabel: "SETTINGS",
    desc: "好友聊天、首月免费权益、使用教程与系统管理。",
    color: "#B0957A",
    color2: "#D2BDA6",
    icon: Settings,
    inSidebar: false,
  },
  {
    id: "more",
    name: "更多工具",
    eyebrow: "MORE",
    enLabel: "MORE",
    desc: "新版本扩展工具。",
    color: "#A8977F",
    color2: "#CCBFAE",
    icon: Boxes,
    inSidebar: true,
  },
];

/** 每个工具页组件接收的属性 */
export interface ToolPageProps {
  tool: ResolvedTool;
}

export interface ToolDef {
  id: string;
  space: SpaceId;
  icon: LucideIcon;
  /** 工具完整展示名（前端新增扩展工具或覆盖后端默认名） */
  name?: string;
  /** 侧栏/Dock 中显示的短名（兼容 shortName 与 short） */
  shortName?: string;
  /** 侧栏/Dock 中显示的短名（缺省使用后端 name） */
  short?: string;
  /** 工具简介兜底说明 */
  description?: string;
  /** 是否在分类启动台顶部作为「核心主打」重点展示 */
  featured?: boolean;
  /** 重点标签（如 主力剪辑 / 无限画布 / BI 选品） */
  highlight?: string;
  /** 页面布局：flush = 全屏无边距（画布 / 剪辑 / 聊天） */
  layout?: "page" | "flush";
  /** 在导航、切换条与命令面板中隐藏（但仍保留路由契约以兼容后端测试与历史直链） */
  hidden?: boolean;
  /** 保留基础占位但灰态显示「敬请期待」（源码完整保留在仓库中继续打磨） */
  comingSoon?: boolean;
  component: LazyExoticComponent<ComponentType<ToolPageProps>>;
}

export interface ResolvedTool extends CatalogTool {
  def: ToolDef | null;
  space: SpaceId;
  Icon: LucideIcon;
  short: string;
  featured: boolean;
  highlight?: string;
  hidden?: boolean;
  comingSoon?: boolean;
}

const lazyLoaders = new WeakMap<
  LazyExoticComponent<ComponentType<ToolPageProps>>,
  () => Promise<{ default: ComponentType<ToolPageProps> }>
>();
const lazyOverrides = new Map<string, LazyExoticComponent<ComponentType<ToolPageProps>>>();

async function importWithRetry<T>(loader: () => Promise<T>, retries = 2): Promise<T> {
  let lastErr: unknown;
  for (let i = 0; i <= retries; i++) {
    try {
      return await loader();
    } catch (err) {
      lastErr = err;
      if (i < retries) {
        await new Promise((r) => setTimeout(r, 250 * (i + 1)));
      }
    }
  }
  throw lastErr;
}

const L = (loader: () => Promise<{ default: ComponentType<ToolPageProps> }>) => {
  const comp = lazy(() => importWithRetry(loader, 2));
  lazyLoaders.set(comp, loader);
  return comp;
};

/**
 * 核心与扩展工具前端注册表（完整保留全部 45 个既有目录工具 ID + 新增前期选片与剪映版本修改）。
 * 注意：每个工具 ID 都必须以带引号的字符串字面量出现在 app.js 中（后端 m5 集成测试与 legacyContractPlugin 校验）。
 */
export const TOOL_DEFS: ToolDef[] = [
  // ---- 首页
  { id: "home", space: "home", icon: House, short: "工作台", component: L(() => import("@/modules/workspace/HomeWorkbench")) },

  // ---- 0. 前期选片（置顶工作流分类）
  {
    id: "tiktok-drama-downloader",
    name: "TikTok 短剧视频下载",
    shortName: "TikTok 视频下载",
    short: "TikTok 视频下载",
    description: "内置花花无水印直连批量下载引擎，粘贴 TikTok 或海外短剧链接即可自动解析高清剧集并按 01, 02, 03 集数归档编号。",
    space: "preselect",
    icon: Download,
    featured: true,
    highlight: "无水印直连",
    layout: "flush",
    component: L(() => import("@/modules/create/TiktokDownloader")),
  },

  // ---- 1. 数据汇总
  { id: "overseas-drama-ranking", space: "data", icon: Globe, short: "剧查查热榜", featured: true, highlight: "TikTok·热榜", component: L(() => import("@/modules/overseas/OverseasRanking")) },
  { id: "drama-metrics", space: "data", icon: TrendingUp, short: "剧集数据日报", featured: true, highlight: "全网无链实采", component: L(() => import("@/modules/workspace/DramaMetrics")) },
  { id: "drama-registry", space: "data", icon: ClipboardList, short: "剧集台账", component: L(() => import("@/modules/workspace/DramaRegistry")) },
  { id: "daily-work", space: "data", icon: ListChecks, short: "今日任务", component: L(() => import("@/modules/workspace/DailyWork")) },
  { id: "personal-memo", space: "data", icon: NotebookPen, short: "个人备忘录", component: L(() => import("@/modules/workspace/PersonalMemo")) },
  { id: "nas-files", space: "data", icon: HardDrive, short: "共享网盘", hidden: true, component: L(() => import("@/modules/workspace/NasFiles")) },
  { id: "cost-ledger", space: "data", icon: Wallet, short: "费用核算", hidden: true, component: L(() => import("@/modules/workspace/CostLedger")) },

  // ---- 2. 花花画布（保留完整源码于 Git 仓库继续深度打磨，当前显示灰态「敬请期待」占位）
  { id: "yingce-collab-canvas", space: "create", icon: Waypoints, short: "花花画布", featured: false, highlight: "敬请期待", comingSoon: true, layout: "flush", component: L(() => import("@/modules/canvas/CollabCanvas")) },
  { id: "ai-manga-assistant", space: "create", icon: Palette, short: "AI 漫剧助手", hidden: true, layout: "flush", component: L(() => import("@/modules/create/AiMangaAssistant")) },
  { id: "combat-prompt", space: "create", icon: Swords, short: "打戏提示词", hidden: true, component: L(() => import("@/modules/create/CombatPrompt")) },

  // ---- 3. 花花剪辑（花花剪辑主引擎保留源码深度打磨中显示「敬请期待」；其余 7 款工具全部直接可用）
  { id: "huahua-edit", space: "aiedit", icon: Scissors, short: "花花剪辑", featured: false, highlight: "敬请期待", comingSoon: true, layout: "flush", component: L(() => import("@/modules/editing/HuahuaEdit")) },
  { id: "cover-generator", space: "aiedit", icon: Brush, short: "封面生成", featured: true, highlight: "批量出图", component: L(() => import("@/modules/create/CoverGenerator")) },
  { id: "copywriting", space: "aiedit", icon: PenLine, short: "文案处理", featured: true, highlight: "台词清洗", component: L(() => import("@/modules/create/Copywriting")) },
  { id: "drama-roughcut", space: "aiedit", icon: Film, short: "剧集粗剪", featured: true, highlight: "FFmpeg·语音粗剪", layout: "flush", component: L(() => import("@/modules/editing/DramaRoughCut")) },
  { id: "tts-studio", space: "aiedit", icon: Mic, short: "TTS 配音 1/2", featured: true, highlight: "双模型配音", layout: "flush", component: L(() => import("@/modules/create/TtsStudio")) },
  { id: "audio-library", space: "aiedit", icon: Headphones, short: "音乐音效库", layout: "flush", component: L(() => import("@/modules/create/AudioLibrary")) },
  { id: "subtitle-removal", space: "aiedit", icon: Eraser, short: "去字幕", layout: "flush", component: L(() => import("@/modules/create/SubtitleRemoval")) },
  { id: "video-border-detector", space: "aiedit", icon: ScanLine, short: "黑边检测", layout: "flush", component: L(() => import("@/modules/editing/VideoBorderDetector")) },
  { id: "codex-edit", space: "aiedit", icon: SquareTerminal, short: "花花剪辑", hidden: true, comingSoon: true, layout: "flush", component: L(() => import("@/modules/editing/CodexEdit")) },
  { id: "production-workflow", space: "aiedit", icon: Workflow, short: "制作工作流", layout: "flush", hidden: true, component: L(() => import("@/modules/editing/ProductionWorkflow")) },

  // ---- 4. 后期成片（剪映版本修改置于剪映批处理与剪映草稿库之前，保持剪映批处理与剪映草稿库在最末尾）
  { id: "series-workflow", space: "post", icon: ListOrdered, short: "智能分集", featured: true, highlight: "严格步骤分集", layout: "flush", component: L(() => import("@/modules/editing/SeriesWorkflow")) },
  { id: "smart-mix", space: "post", icon: Shuffle, short: "智能混剪", featured: true, highlight: "一屏混剪", layout: "flush", component: L(() => import("@/modules/editing/SmartMix")) },
  { id: "review-workspace", space: "post", icon: MonitorPlay, short: "审片交付", featured: true, highlight: "AI初审·联动", layout: "flush", component: L(() => import("@/modules/workspace/ReviewWorkspace")) },
  { id: "first-frame", space: "post", icon: ImagePlus, short: "首帧替换", layout: "flush", component: L(() => import("@/modules/editing/FirstFrame")) },
  { id: "video-sequence-rename", space: "post", icon: Replace, short: "视频重命名", layout: "flush", component: L(() => import("@/modules/editing/VideoSequenceRename")) },
  {
    id: "jianying-version-tool",
    name: "剪映草稿版本修改",
    shortName: "版本修改",
    short: "版本修改",
    description: "剪映草稿高低版本无损降级与跨版本互转，解决高版本草稿在低版本剪映无法打开的问题。",
    space: "post",
    icon: Replace,
    highlight: "版本降级/互转",
    layout: "flush",
    component: L(() => import("@/modules/editing/JianyingVersionTool")),
  },
  { id: "jianying-batch", space: "post", icon: WandSparkles, short: "剪映批处理", hidden: true, layout: "flush", component: L(() => import("@/modules/editing/JianyingBatch")) },
  { id: "jianying-draft-library", space: "post", icon: Library, short: "剪映草稿库", layout: "flush", component: L(() => import("@/modules/editing/JianyingDraftLibrary")) },
  { id: "jianying-draft-split", space: "post", icon: Split, short: "剪映草稿分集", layout: "flush", hidden: true, component: L(() => import("@/modules/editing/JianyingDraftSplit")) },

  // ---- 5. 资产与 Skill
  { id: "skill-hub", space: "skills", icon: Puzzle, short: "资产与 Skill 库", featured: true, highlight: "25项Skills·1019拉片", layout: "flush", component: L(() => import("@/modules/skills/SkillHub")) },
  { id: "bgm-recommender", space: "skills", icon: Music, short: "BGM 推荐", hidden: true, component: L(() => import("@/modules/create/BgmRecommender")) },

  // ---- 6. 休闲娱乐
  { id: "entertainment-suite", space: "lounge", icon: Gamepad2, short: "影音与单机游戏", featured: true, highlight: "影视·音乐·游戏", layout: "flush", component: L(() => import("@/modules/lounge/EntertainmentSuite")) },
  { id: "desktop-pet", space: "lounge", icon: PawPrint, short: "花花桌宠", featured: true, highlight: "摇尾陪伴", layout: "flush", component: L(() => import("@/modules/lounge/DesktopPet")) },

  // ---- 7. 831 工具箱（置于休闲娱乐下方，内嵌 831 网页 + 右侧内置全套辅助小工具）
  { id: "831-episode-download", space: "script", icon: Download, short: "831 工具箱", featured: true, highlight: "网页工具箱", layout: "flush", component: L(() => import("@/modules/script/EpisodeDownload")) },
  { id: "831-batch-analysis", space: "script", icon: ChartPie, short: "批量分析", hidden: true, layout: "flush", component: L(() => import("@/modules/script/BatchAnalysis")) },
  { id: "script-viewer", space: "script", icon: BookOpenText, short: "章节查看", hidden: true, layout: "flush", component: L(() => import("@/modules/script/ScriptViewer")) },
  { id: "831-add-script", space: "script", icon: FilePlus2, short: "分场上传", hidden: true, layout: "flush", component: L(() => import("@/modules/script/AddScript")) },
  { id: "831-asset-upload", space: "script", icon: ImageUp, short: "批量上传资产图", hidden: true, layout: "flush", component: L(() => import("@/modules/script/AssetUpload")) },
  { id: "831-script-download", space: "script", icon: FileDown, short: "章节归档导出", hidden: true, layout: "flush", component: L(() => import("@/modules/script/ScriptDownload")) },

  // ---- 生态与系统（非侧栏分类）
  { id: "team-chat", space: "eco", icon: MessagesSquare, short: "好友聊天", featured: true, highlight: "好友·局域网·建群", layout: "flush", component: L(() => import("@/features/chat/TeamChatPage")) },
  { id: "membership-center", space: "eco", icon: Gem, short: "首月免费权益", component: L(() => import("@/modules/account/MembershipCenter")) },
  { id: "recharge-center", space: "eco", icon: CreditCard, short: "授权与激活", component: L(() => import("@/modules/account/RechargeCenter")) },
  { id: "bug-feedback", space: "eco", icon: Bug, short: "Bug 反馈", component: L(() => import("@/modules/admin/BugFeedback")) },
  { id: "usage-guide", space: "eco", icon: BookMarked, short: "使用教程", component: L(() => import("@/modules/admin/UsageGuide")) },
  { id: "admin-settings", space: "eco", icon: Settings, short: "管理后台", component: L(() => import("@/modules/admin/AdminSettings")) },
];

export const TOOL_DEF_MAP = new Map(TOOL_DEFS.map((d) => [d.id, d]));
const TOOL_DEF_ORDER = new Map(TOOL_DEFS.map((d, idx) => [d.id, idx]));

const GenericPage = lazy(() => import("@/shell/GenericToolPage"));

/** 合并后端目录（名称/描述/徽标）与前端注册表（空间/图标/组件），并严格按 TOOL_DEFS 规定顺序排列 */
export function resolveTools(catalog: CatalogTool[]): ResolvedTool[] {
  const out: ResolvedTool[] = [];
  const seen = new Set<string>();
  for (const t of catalog) {
    const def = TOOL_DEF_MAP.get(t.id) || null;
    seen.add(t.id);
    const isSoon = Boolean(def?.comingSoon);
    out.push({
      ...t,
      name: (def && def.name) || t.name,
      description: isSoon
        ? `${(def && def.name) || t.name} 正在深度打磨升级中，敬请期待。`
        : t.description || def?.description || "",
      badge: isSoon ? "敬请期待" : t.badge,
      def,
      space: def ? def.space : "more",
      Icon: def ? def.icon : Boxes,
      short: (def && (def.shortName || def.short)) || t.name,
      featured: Boolean(def && def.featured),
      highlight: def?.highlight,
      hidden: Boolean(def && def.hidden),
      comingSoon: isSoon,
    });
  }
  // 补齐前端注册表中尚未出现在后端目录的工具（如新增的前期选片下载器、剪映版本修改，或独立窗未加载目录时）
  for (const def of TOOL_DEFS) {
    if (seen.has(def.id)) continue;
    const displayName = def.name || def.shortName || def.short || def.id;
    const shortLabel = def.shortName || def.short || displayName;
    out.push({
      id: def.id,
      group: "",
      name: displayName,
      description: def.comingSoon ? `${displayName} 正在深度打磨升级中，敬请期待。` : def.description || "",
      badge: def.comingSoon ? "敬请期待" : undefined,
      icon: "",
      def,
      space: def.space,
      Icon: def.icon,
      short: shortLabel,
      featured: Boolean(def.featured),
      highlight: def.highlight,
      hidden: Boolean(def.hidden),
      comingSoon: Boolean(def.comingSoon),
    });
  }
  // 保持 TOOL_DEFS 严格顺序（确保剪映批处理与剪映草稿库固定在后期成片最末尾），未知动态扩展工具排在末尾
  out.sort((a, b) => {
    const ia = TOOL_DEF_ORDER.get(a.id);
    const ib = TOOL_DEF_ORDER.get(b.id);
    if (ia !== undefined && ib !== undefined) return ia - ib;
    if (ia !== undefined) return -1;
    if (ib !== undefined) return 1;
    return 0;
  });
  return out;
}

export function resetToolLazyComponent(toolId: string) {
  const def = TOOL_DEF_MAP.get(toolId);
  if (!def) return;
  const loader = lazyLoaders.get(def.component);
  if (loader) {
    const fresh = lazy(() => importWithRetry(loader, 2));
    lazyLoaders.set(fresh, loader);
    lazyOverrides.set(toolId, fresh);
  }
}

export function getToolComponent(t: ResolvedTool | undefined) {
  if (t && t.def) return lazyOverrides.get(t.id) || t.def.component;
  return GenericPage;
}
