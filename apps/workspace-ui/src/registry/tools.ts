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
  Sparkles,
  Split,
  SquareTerminal,
  Swords,
  TrendingUp,
  Users,
  Wallet,
  WandSparkles,
  Waypoints,
  Workflow,
  Boxes,
  LayoutDashboard,
  type LucideIcon,
} from "lucide-react";
import type { CatalogTool } from "@/core/session";

export type SpaceId = "home" | "core" | "edit" | "script" | "create" | "eco" | "more";

export interface SpaceDef {
  id: SpaceId;
  name: string;
  /** 分类页英文眉标 */
  eyebrow: string;
  /** 分类一句话说明 */
  desc: string;
  /** 分类专属标识色（制造明确视觉重点） */
  color: string;
  color2: string;
  icon: LucideIcon;
  /** 侧栏中是否作为独立创作分类显示 */
  inSidebar: boolean;
}

/** 四大创作分类（各自有明确标识色）；原「生态与管理」整合进底部「设置」界面 */
export const SPACES: SpaceDef[] = [
  {
    id: "core",
    name: "核心工作台",
    eyebrow: "WORKSPACE",
    desc: "影策画布、剧查查情报、审片工作台与好友协作，个人与团队每天的核心阵地。",
    color: "#F4B04A",
    color2: "#FF785A",
    icon: LayoutDashboard,
    inSidebar: true,
  },
  {
    id: "edit",
    name: "剪辑与成片",
    eyebrow: "EDITING",
    desc: "多轨时间线、AI 对话剪辑、粗剪混剪与剪映批处理，把素材变成成片。",
    color: "#FF5E8A",
    color2: "#FF926B",
    icon: Clapperboard,
    inSidebar: true,
  },
  {
    id: "script",
    name: "831 助手与剧本",
    eyebrow: "SCRIPT",
    desc: "剧集下载续点、剧本解析、批量时长分析与资产图上传。",
    color: "#4F95FF",
    color2: "#38BDF8",
    icon: BookOpen,
    inSidebar: true,
  },
  {
    id: "create",
    name: "AI 创作与音频",
    eyebrow: "CREATE",
    desc: "TTS 配音、打戏提示词、封面生成、BGM 推荐与文案去字幕。",
    color: "#A78BFA",
    color2: "#EC6CE5",
    icon: Sparkles,
    inSidebar: true,
  },
  {
    id: "eco",
    name: "设置与生态",
    eyebrow: "SETTINGS",
    desc: "外观主题、账号授权、花花桌宠、休闲娱乐与系统管理。",
    color: "#2AD092",
    color2: "#38BDF8",
    icon: Settings,
    inSidebar: false,
  },
  {
    id: "more",
    name: "更多工具",
    eyebrow: "MORE",
    desc: "新版本新增的工具。",
    color: "#94A3B8",
    color2: "#CBD5E1",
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
  /** 侧栏/Dock 中显示的短名（缺省使用后端 name） */
  short?: string;
  /** 是否在分类启动台顶部作为「核心主打」重点展示 */
  featured?: boolean;
  /** 重点标签（如 主力剪辑 / 实时协作 / BI 选品） */
  highlight?: string;
  /** 页面布局：flush = 全屏无边距（画布 / 剪辑 / 聊天） */
  layout?: "page" | "flush";
  component: LazyExoticComponent<ComponentType<ToolPageProps>>;
}

export interface ResolvedTool extends CatalogTool {
  def: ToolDef | null;
  space: SpaceId;
  Icon: LucideIcon;
  short: string;
  featured: boolean;
  highlight?: string;
}

const L = (loader: () => Promise<{ default: ComponentType<ToolPageProps> }>) => lazy(loader);

/**
 * 45 个工具的前端注册表。
 * 注意：每个工具 ID 都必须以带引号的字符串字面量出现在 app.js 中（后端 m5 集成测试校验）。
 */
export const TOOL_DEFS: ToolDef[] = [
  // ---- 首页
  { id: "home", space: "home", icon: House, short: "首页", component: L(() => import("@/modules/workspace/Home")) },

  // ---- 协作与数据（核心工作台）
  { id: "team-chat", space: "core", icon: MessagesSquare, short: "好友聊天", featured: true, highlight: "好友·局域网·建群", layout: "flush", component: L(() => import("@/features/chat/TeamChatPage")) },
  { id: "yingce-collab-canvas", space: "core", icon: Waypoints, short: "无限画布", featured: true, highlight: "原版嵌入·协作", layout: "flush", component: L(() => import("@/modules/canvas/CollabCanvas")) },
  { id: "overseas-drama-ranking", space: "core", icon: Globe, short: "剧查查·短剧与音乐", featured: true, highlight: "日/周/月·爆款音乐", component: L(() => import("@/modules/overseas/OverseasRanking")) },
  { id: "daily-work", space: "core", icon: ListChecks, short: "今日任务", component: L(() => import("@/modules/workspace/DailyWork")) },
  { id: "personal-memo", space: "core", icon: NotebookPen, short: "备忘录", component: L(() => import("@/modules/workspace/PersonalMemo")) },
  { id: "drama-registry", space: "core", icon: ClipboardList, short: "剧集台账", component: L(() => import("@/modules/workspace/DramaRegistry")) },
  { id: "review-workspace", space: "core", icon: MonitorPlay, short: "审片工作台", component: L(() => import("@/modules/workspace/ReviewWorkspace")) },
  { id: "nas-files", space: "core", icon: HardDrive, short: "NAS 共享文件", component: L(() => import("@/modules/workspace/NasFiles")) },
  { id: "skill-hub", space: "core", icon: Puzzle, short: "Skill 技能库", component: L(() => import("@/modules/skills/SkillHub")) },
  { id: "drama-metrics", space: "core", icon: TrendingUp, short: "剧集数据日报", component: L(() => import("@/modules/workspace/DramaMetrics")) },
  { id: "cost-ledger", space: "core", icon: Wallet, short: "费用核算", component: L(() => import("@/modules/workspace/CostLedger")) },

  // ---- 剪辑
  { id: "huahua-edit", space: "edit", icon: Scissors, short: "花花剪辑", featured: true, highlight: "帧精确多轨", layout: "flush", component: L(() => import("@/modules/editing/HuahuaEdit")) },
  { id: "codex-edit", space: "edit", icon: SquareTerminal, short: "Codex 实时剪辑", featured: true, highlight: "AI 对话初剪", component: L(() => import("@/modules/editing/CodexEdit")) },
  { id: "drama-roughcut", space: "edit", icon: Film, short: "剧集粗剪", featured: true, highlight: "双语漫剧", component: L(() => import("@/modules/editing/DramaRoughCut")) },
  { id: "production-workflow", space: "edit", icon: Workflow, short: "制作工作流", component: L(() => import("@/modules/editing/ProductionWorkflow")) },
  { id: "series-workflow", space: "edit", icon: ListOrdered, short: "分集工作流", component: L(() => import("@/modules/editing/SeriesWorkflow")) },
  { id: "smart-mix", space: "edit", icon: Shuffle, short: "智能混剪", component: L(() => import("@/modules/editing/SmartMix")) },
  { id: "jianying-batch", space: "edit", icon: WandSparkles, short: "剪映一键处理", component: L(() => import("@/modules/editing/JianyingBatch")) },
  { id: "jianying-draft-split", space: "edit", icon: Split, short: "剪映草稿分集", component: L(() => import("@/modules/editing/JianyingDraftSplit")) },
  { id: "jianying-draft-library", space: "edit", icon: Library, short: "剪映草稿库", component: L(() => import("@/modules/editing/JianyingDraftLibrary")) },
  { id: "first-frame", space: "edit", icon: ImagePlus, short: "首帧封面替换", component: L(() => import("@/modules/editing/FirstFrame")) },
  { id: "video-border-detector", space: "edit", icon: ScanLine, short: "黑边检测", component: L(() => import("@/modules/editing/VideoBorderDetector")) },
  { id: "video-sequence-rename", space: "edit", icon: Replace, short: "顺序重命名", component: L(() => import("@/modules/editing/VideoSequenceRename")) },

  // ---- 剧本（831 助手）
  { id: "831-episode-download", space: "script", icon: Download, short: "剧集下载与续点", featured: true, highlight: "内置插件·采集", component: L(() => import("@/modules/script/EpisodeDownload")) },
  { id: "831-batch-analysis", space: "script", icon: ChartPie, short: "批量分析", featured: true, highlight: "智能分组", component: L(() => import("@/modules/script/BatchAnalysis")) },
  { id: "script-viewer", space: "script", icon: BookOpenText, short: "剧本查看器", featured: true, highlight: "分角色高亮", component: L(() => import("@/modules/script/ScriptViewer")) },
  { id: "831-add-script", space: "script", icon: FilePlus2, short: "添加剧本", component: L(() => import("@/modules/script/AddScript")) },
  { id: "831-asset-upload", space: "script", icon: ImageUp, short: "批量上传资产图", component: L(() => import("@/modules/script/AssetUpload")) },
  { id: "831-script-download", space: "script", icon: FileDown, short: "剧本一键下载", component: L(() => import("@/modules/script/ScriptDownload")) },

  // ---- AI 创作
  { id: "tts-studio", space: "create", icon: Mic, short: "TTS 配音", featured: true, highlight: "音色克隆", component: L(() => import("@/modules/create/TtsStudio")) },
  { id: "combat-prompt", space: "create", icon: Swords, short: "打戏提示词", featured: true, highlight: "Seedance 2.0", component: L(() => import("@/modules/create/CombatPrompt")) },
  { id: "cover-generator", space: "create", icon: Brush, short: "封面生成", featured: true, highlight: "批量出图", component: L(() => import("@/modules/create/CoverGenerator")) },
  { id: "bgm-recommender", space: "create", icon: Music, short: "BGM 推荐", component: L(() => import("@/modules/create/BgmRecommender")) },
  { id: "ai-manga-assistant", space: "create", icon: Palette, short: "AI 漫剧助手", component: L(() => import("@/modules/create/AiMangaAssistant")) },
  { id: "copywriting", space: "create", icon: PenLine, short: "文案处理", component: L(() => import("@/modules/create/Copywriting")) },
  { id: "subtitle-removal", space: "create", icon: Eraser, short: "去字幕", component: L(() => import("@/modules/create/SubtitleRemoval")) },
  { id: "audio-library", space: "create", icon: Headphones, short: "音乐音效库", component: L(() => import("@/modules/create/AudioLibrary")) },

  // ---- 生活
  { id: "desktop-pet", space: "eco", icon: PawPrint, short: "花花桌宠", component: L(() => import("@/modules/lounge/DesktopPet")) },
  { id: "entertainment-suite", space: "eco", icon: Gamepad2, short: "游戏与影视", component: L(() => import("@/modules/lounge/EntertainmentSuite")) },

  // ---- 系统
  { id: "membership-center", space: "eco", icon: Gem, short: "会员与积分", component: L(() => import("@/modules/account/MembershipCenter")) },
  { id: "recharge-center", space: "eco", icon: CreditCard, short: "充值与卡密", component: L(() => import("@/modules/account/RechargeCenter")) },
  { id: "bug-feedback", space: "eco", icon: Bug, short: "Bug 反馈", component: L(() => import("@/modules/admin/BugFeedback")) },
  { id: "usage-guide", space: "eco", icon: BookMarked, short: "使用教程", component: L(() => import("@/modules/admin/UsageGuide")) },
  { id: "admin-settings", space: "eco", icon: Settings, short: "管理后台", component: L(() => import("@/modules/admin/AdminSettings")) },
];

export const TOOL_DEF_MAP = new Map(TOOL_DEFS.map((d) => [d.id, d]));

const GenericPage = lazy(() => import("@/shell/GenericToolPage"));

/** 合并后端目录（名称/描述/徽标）与前端注册表（空间/图标/组件） */
export function resolveTools(catalog: CatalogTool[]): ResolvedTool[] {
  const out: ResolvedTool[] = [];
  const seen = new Set<string>();
  for (const t of catalog) {
    const def = TOOL_DEF_MAP.get(t.id) || null;
    seen.add(t.id);
    out.push({
      ...t,
      def,
      space: def ? def.space : "more",
      Icon: def ? def.icon : Boxes,
      short: (def && def.short) || t.name,
      featured: Boolean(def && def.featured),
      highlight: def?.highlight,
    });
  }
  // 后端目录尚未加载时，用注册表兜底（例如独立窗口快速渲染）
  if (catalog.length === 0) {
    for (const def of TOOL_DEFS) {
      if (seen.has(def.id)) continue;
      out.push({
        id: def.id,
        group: "",
        name: def.short || def.id,
        icon: "",
        def,
        space: def.space,
        Icon: def.icon,
        short: def.short || def.id,
        featured: Boolean(def.featured),
        highlight: def.highlight,
      });
    }
  }
  return out;
}

export function getToolComponent(t: ResolvedTool | undefined) {
  if (t && t.def) return t.def.component;
  return GenericPage;
}
