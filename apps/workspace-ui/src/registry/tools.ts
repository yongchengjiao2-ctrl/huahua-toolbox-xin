import { lazy, type ComponentType, type LazyExoticComponent } from "react";
import {
  BarChart3,
  BookMarked,
  BookOpenText,
  Brush,
  Bug,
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
  Package,
  Palette,
  PawPrint,
  PenLine,
  Puzzle,
  Replace,
  ScanLine,
  Scissors,
  Settings,
  Shuffle,
  Sparkles,
  Split,
  SquareTerminal,
  Swords,
  TrendingUp,
  Wallet,
  WandSparkles,
  Waypoints,
  Workflow,
  Boxes,
  Zap,
  type LucideIcon,
} from "lucide-react";
import type { CatalogTool } from "@/core/session";

export type SpaceId = "data" | "create" | "a831" | "assets" | "episode" | "lounge" | "eco" | "more";

export interface SpaceDef {
  id: SpaceId;
  name: string;
  eyebrow: string;
  desc: string;
  color: string;
  color2: string;
  icon: LucideIcon;
  inSidebar: boolean;
}

/** 六大一体化主板块（底部设置与后台独立固定） */
export const SPACES: SpaceDef[] = [
  {
    id: "data",
    name: "数据汇总",
    eyebrow: "DATA",
    desc: "项目进度、榜单选品与成本日报",
    color: "#F4B04A",
    color2: "#FF785A",
    icon: BarChart3,
    inSidebar: true,
  },
  {
    id: "create",
    name: "漫剧创作",
    eyebrow: "CREATE",
    desc: "项目分集多人协作画布、小说剧本与配音封面",
    color: "#A78BFA",
    color2: "#EC6CE5",
    icon: Sparkles,
    inSidebar: true,
  },
  {
    id: "a831",
    name: "831 助手",
    eyebrow: "831",
    desc: "加剧本、批量分析、资产管理、生视频与下载统计",
    color: "#4F95FF",
    color2: "#38BDF8",
    icon: Zap,
    inSidebar: true,
  },
  {
    id: "assets",
    name: "资产与Skill",
    eyebrow: "ASSETS",
    desc: "专用资产安装包、Skill 汇总与角色音效库",
    color: "#2AD092",
    color2: "#38BDF8",
    icon: Package,
    inSidebar: true,
  },
  {
    id: "episode",
    name: "分集成片",
    eyebrow: "EPISODE",
    desc: "智能分集、多轨精剪、批处理与审片交付",
    color: "#FF5E8A",
    color2: "#FF926B",
    icon: Clapperboard,
    inSidebar: true,
  },
  {
    id: "lounge",
    name: "休闲娱乐",
    eyebrow: "LOUNGE",
    desc: "游戏影音、团队聊天与桌面萌宠",
    color: "#F59E0B",
    color2: "#F97316",
    icon: Gamepad2,
    inSidebar: true,
  },
  {
    id: "eco",
    name: "账户与后台",
    eyebrow: "SYSTEM",
    desc: "会员充值、个人设置与后台管控",
    color: "#64748B",
    color2: "#94A3B8",
    icon: Settings,
    inSidebar: false,
  },
  {
    id: "more",
    name: "更多工具",
    eyebrow: "MORE",
    desc: "扩展模块",
    color: "#94A3B8",
    color2: "#CBD5E1",
    icon: Boxes,
    inSidebar: false,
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
  short?: string;
  featured?: boolean;
  highlight?: string;
  layout?: "page" | "flush";
  /** 收入「批处理」折叠菜单的辅助工具 */
  batchGroup?: boolean;
  component: LazyExoticComponent<ComponentType<ToolPageProps>>;
}

export interface ResolvedTool extends CatalogTool {
  def: ToolDef | null;
  space: SpaceId;
  Icon: LucideIcon;
  short: string;
  featured: boolean;
  highlight?: string;
  batchGroup?: boolean;
}

const L = (loader: () => Promise<{ default: ComponentType<ToolPageProps> }>) => lazy(loader);

/**
 * 全部 45 项工具注册表（完整保留全部 ID，按六大业务板块重组）。
 */
export const TOOL_DEFS: ToolDef[] = [
  // ---- 1. 数据汇总
  { id: "home", space: "data", icon: House, short: "数据总览", featured: true, component: L(() => import("@/modules/workspace/Home")) },
  { id: "overseas-drama-ranking", space: "data", icon: Globe, short: "榜单选品", featured: true, component: L(() => import("@/modules/overseas/OverseasRanking")) },
  { id: "drama-metrics", space: "data", icon: TrendingUp, short: "热度日报", component: L(() => import("@/modules/workspace/DramaMetrics")) },
  { id: "cost-ledger", space: "data", icon: Wallet, short: "费用核算", component: L(() => import("@/modules/workspace/CostLedger")) },
  { id: "drama-registry", space: "data", icon: ClipboardList, short: "剧集台账", component: L(() => import("@/modules/workspace/DramaRegistry")) },
  { id: "daily-work", space: "data", icon: ListChecks, short: "今日任务", component: L(() => import("@/modules/workspace/DailyWork")) },
  { id: "personal-memo", space: "data", icon: NotebookPen, short: "备忘录", component: L(() => import("@/modules/workspace/PersonalMemo")) },

  // ---- 2. 漫剧创作（账号密码 · 项目分集多人协作）
  { id: "yingce-collab-canvas", space: "create", icon: Waypoints, short: "分集画布", featured: true, layout: "flush", component: L(() => import("@/modules/canvas/CollabCanvas")) },
  { id: "tts-studio", space: "create", icon: Mic, short: "AI 配音", featured: true, component: L(() => import("@/modules/create/TtsStudio")) },
  { id: "cover-generator", space: "create", icon: Brush, short: "剧集封面", component: L(() => import("@/modules/create/CoverGenerator")) },
  { id: "combat-prompt", space: "create", icon: Swords, short: "打戏提示词", component: L(() => import("@/modules/create/CombatPrompt")) },
  { id: "copywriting", space: "create", icon: PenLine, short: "剧本文案", component: L(() => import("@/modules/create/Copywriting")) },

  // ---- 3. 831 助手（独立大分类）
  { id: "831-add-script", space: "a831", icon: FilePlus2, short: "添加剧本", featured: true, component: L(() => import("@/modules/script/AddScript")) },
  { id: "831-batch-analysis", space: "a831", icon: Workflow, short: "批量分析", featured: true, component: L(() => import("@/modules/script/BatchAnalysis")) },
  { id: "831-asset-upload", space: "a831", icon: ImageUp, short: "资产管理", featured: true, component: L(() => import("@/modules/script/AssetUpload")) },
  { id: "831-episode-download", space: "a831", icon: Download, short: "生视频与下载", featured: true, component: L(() => import("@/modules/script/EpisodeDownload")) },
  { id: "831-script-download", space: "a831", icon: FileDown, short: "剧本下载", component: L(() => import("@/modules/script/ScriptDownload")) },
  { id: "script-viewer", space: "a831", icon: BookOpenText, short: "剧本阅读", component: L(() => import("@/modules/script/ScriptViewer")) },

  // ---- 4. 资产与Skill
  { id: "skill-hub", space: "assets", icon: Puzzle, short: "Skill 汇总", featured: true, component: L(() => import("@/modules/skills/SkillHub")) },
  { id: "ai-manga-assistant", space: "assets", icon: Palette, short: "角色视觉库", featured: true, component: L(() => import("@/modules/create/AiMangaAssistant")) },
  { id: "audio-library", space: "assets", icon: Headphones, short: "音效配乐库", featured: true, component: L(() => import("@/modules/create/AudioLibrary")) },
  { id: "bgm-recommender", space: "assets", icon: Music, short: "BGM 推荐", component: L(() => import("@/modules/create/BgmRecommender")) },

  // ---- 5. 分集成片
  { id: "series-workflow", space: "episode", icon: ListOrdered, short: "智能分集", featured: true, component: L(() => import("@/modules/editing/SeriesWorkflow")) },
  { id: "huahua-edit", space: "episode", icon: Scissors, short: "多轨精剪", featured: true, layout: "flush", component: L(() => import("@/modules/editing/HuahuaEdit")) },
  { id: "drama-roughcut", space: "episode", icon: Film, short: "剧集粗剪", featured: true, component: L(() => import("@/modules/editing/DramaRoughCut")) },
  { id: "codex-edit", space: "episode", icon: SquareTerminal, short: "AI 剪辑", component: L(() => import("@/modules/editing/CodexEdit")) },
  { id: "production-workflow", space: "episode", icon: Workflow, short: "全套成片", component: L(() => import("@/modules/editing/ProductionWorkflow")) },
  { id: "review-workspace", space: "episode", icon: MonitorPlay, short: "审片交付", component: L(() => import("@/modules/workspace/ReviewWorkspace")) },
  { id: "nas-files", space: "episode", icon: HardDrive, short: "共享网盘", component: L(() => import("@/modules/workspace/NasFiles")) },
  { id: "smart-mix", space: "episode", icon: Shuffle, short: "智能混剪", batchGroup: true, component: L(() => import("@/modules/editing/SmartMix")) },
  { id: "jianying-batch", space: "episode", icon: WandSparkles, short: "剪映批处理", batchGroup: true, component: L(() => import("@/modules/editing/JianyingBatch")) },
  { id: "jianying-draft-split", space: "episode", icon: Split, short: "草稿分集", batchGroup: true, component: L(() => import("@/modules/editing/JianyingDraftSplit")) },
  { id: "jianying-draft-library", space: "episode", icon: Library, short: "草稿共享库", batchGroup: true, component: L(() => import("@/modules/editing/JianyingDraftLibrary")) },
  { id: "first-frame", space: "episode", icon: ImagePlus, short: "首帧替换", batchGroup: true, component: L(() => import("@/modules/editing/FirstFrame")) },
  { id: "subtitle-removal", space: "episode", icon: Eraser, short: "去字幕", batchGroup: true, component: L(() => import("@/modules/create/SubtitleRemoval")) },
  { id: "video-border-detector", space: "episode", icon: ScanLine, short: "黑边检测", batchGroup: true, component: L(() => import("@/modules/editing/VideoBorderDetector")) },
  { id: "video-sequence-rename", space: "episode", icon: Replace, short: "顺序重命名", batchGroup: true, component: L(() => import("@/modules/editing/VideoSequenceRename")) },

  // ---- 6. 休闲娱乐
  { id: "entertainment-suite", space: "lounge", icon: Gamepad2, short: "游戏影音", featured: true, component: L(() => import("@/modules/lounge/EntertainmentSuite")) },
  { id: "team-chat", space: "lounge", icon: MessagesSquare, short: "团队聊天", layout: "flush", component: L(() => import("@/features/chat/TeamChatPage")) },
  { id: "desktop-pet", space: "lounge", icon: PawPrint, short: "花花桌宠", component: L(() => import("@/modules/lounge/DesktopPet")) },

  // ---- 7. 账户与后台
  { id: "membership-center", space: "eco", icon: Gem, short: "会员积分", component: L(() => import("@/modules/account/MembershipCenter")) },
  { id: "recharge-center", space: "eco", icon: CreditCard, short: "充值兑换", component: L(() => import("@/modules/account/RechargeCenter")) },
  { id: "admin-settings", space: "eco", icon: Settings, short: "站长后台", component: L(() => import("@/modules/admin/AdminSettings")) },
  { id: "bug-feedback", space: "eco", icon: Bug, short: "问题反馈", component: L(() => import("@/modules/admin/BugFeedback")) },
  { id: "usage-guide", space: "eco", icon: BookMarked, short: "使用帮助", component: L(() => import("@/modules/admin/UsageGuide")) },
];

export const TOOL_DEF_MAP = new Map(TOOL_DEFS.map((d) => [d.id, d]));

const GenericPage = lazy(() => import("@/shell/GenericToolPage"));

/** 合并后端目录与前端注册表 */
export function resolveTools(catalog: CatalogTool[]): ResolvedTool[] {
  const out: ResolvedTool[] = [];
  const seen = new Set<string>();
  const catalogById = new Map(catalog.map((c) => [c.id, c]));

  // 按前端 TOOL_DEFS 顺序产出，确保导航胶囊按产品流程排列
  for (const def of TOOL_DEFS) {
    const t = catalogById.get(def.id);
    seen.add(def.id);
    out.push({
      id: def.id,
      group: t?.group || "",
      name: (def.short || t?.name || def.id),
      icon: t?.icon || "",
      badge: t?.badge,
      localSupported: t?.localSupported ?? true,
      creditScene: t?.creditScene,
      description: t?.description || "",
      def,
      space: def.space,
      Icon: def.icon,
      short: def.short || t?.name || def.id,
      featured: Boolean(def.featured),
      highlight: def.highlight,
      batchGroup: def.batchGroup,
    });
  }
  for (const t of catalog) {
    if (seen.has(t.id)) continue;
    out.push({
      ...t,
      def: null,
      space: "more",
      Icon: Boxes,
      short: t.name,
      featured: false,
    });
  }
  return out;
}

export function getToolComponent(t: ResolvedTool | undefined) {
  if (t && t.def) return t.def.component;
  return GenericPage;
}
