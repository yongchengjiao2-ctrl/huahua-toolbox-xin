import {
  AudioLines,
  Clapperboard,
  Crown,
  Eye,
  FileText,
  Film,
  Image,
  Layers,
  MessageSquare,
  Mountain,
  Pencil,
  Swords,
  UserRound,
  type LucideIcon,
} from "lucide-react";
import type { Tone } from "@/ui";

/* ============================================================== 导航与工作区模式 */
export type HuahuaSection = "home" | "storyboard" | "canvas" | "skills" | "assets" | "history";
export type CanvasStorageMode = "personal" | "collab";
export type CanvasSubView = "manager" | "editor";
export type ComposerMode = "video" | "image" | "storyboard" | "agent";

/* ============================================================== 节点与协作数据结构 */
export type PrimaryNodeKind =
  | "script"
  | "character"
  | "combat"
  | "image"
  | "video"
  | "audio"
  | "assembly";

export type LegacyNodeKind = "scene" | "storyboard";
export type NodeKind = PrimaryNodeKind | LegacyNodeKind;
export type CollabRole = "owner" | "editor" | "commenter" | "viewer";
export type CanvasTool = "select" | "pan" | "marquee" | "comment";
export type Capability = "text" | "image" | "video" | "audio";

export interface StoryboardSpec {
  firstFrameNodeId?: string;
  lastFrameNodeId?: string;
  cameraMotion?: string;
  shotSize?: string;
  durationSec?: number;
  aspectRatio?: string;
  resolution?: string;
  stylePreset?: string;
}

export interface CombatNodeSpec {
  actionStyle?: string;
  weaponElement?: string;
  cameraMovement?: string;
  rhythm?: string;
  environment?: string;
  durationSec?: number;
}

export interface AudioNodeSpec {
  sourceType?: "tts" | "library" | "vault";
  voiceId?: string;
  voiceName?: string;
  emotion?: string;
  speed?: number;
  trackId?: string;
  trackCategory?: string;
}

export interface MediaMeta {
  width?: number;
  height?: number;
  sizeBytes?: number;
  durationSec?: number;
  mimeType?: string;
  format?: string;
}

export interface CanvasNode {
  id: string;
  kind: string;
  title: string;
  prompt: string;
  selectedModel?: string;
  selectedChannelId?: string;
  producedModel?: string;
  x: number;
  y: number;
  status?: string; // idle | generating | ready | failed
  progress?: number;
  activeTaskId?: string;
  lastError?: string;
  mediaUrl?: string;
  mediaMeta?: MediaMeta | null;
  textContent?: string;
  storyboard?: StoryboardSpec | null;
  combatSpec?: CombatNodeSpec | null;
  audioSpec?: AudioNodeSpec | null;
  assetId?: string;
  lockedBy?: string;
  lockedByPeerId?: string;
  lamport?: number;
  [k: string]: any;
}

export interface CanvasEdge {
  id: string;
  fromId: string;
  toId: string;
  label?: string;
  [k: string]: any;
}

export interface CanvasComment {
  id: string;
  x: number;
  y: number;
  content: string;
  authorName: string;
  color?: string;
  resolved?: boolean;
  [k: string]: any;
}

export interface RoomState {
  id: string;
  name: string;
  lamport: number;
  mediaInfoVisible?: boolean;
  updatedAt?: string;
  createdAt?: string;
  nodes: Record<string, CanvasNode>;
  edges: Record<string, CanvasEdge>;
  comments?: Record<string, CanvasComment>;
  [k: string]: any;
}

export interface Peer {
  peerId: string;
  displayName: string;
  color: string;
  role?: string;
  cursorX: number;
  cursorY: number;
  selectedNode?: string;
  [k: string]: any;
}

export interface SelfInfo {
  peerId: string;
  role?: CollabRole | string;
  displayName?: string;
  color?: string;
  [k: string]: any;
}

export interface CollabQuota {
  maxCollabEditors: number;
  planName: string;
  editorSeatsUsed: number;
}

export interface RoomSummary {
  id: string;
  name: string;
  nodes?: Record<string, unknown>;
  updatedAt?: string;
  [k: string]: any;
}

export interface GatewayMeta {
  plugins: any[];
  providers: any[];
  models: any[];
  stats: any;
  channels: any[];
  discoveredModels: string[];
}

export interface View {
  x: number;
  y: number;
  zoom: number;
}

export interface GatewayDiagnostic {
  actionableHint?: string;
  stage?: string;
  httpStatus?: number | string;
  latencyMs?: number | string;
  resolvedUrl?: string;
  upstreamCode?: string;
  upstreamMessage?: string;
  [k: string]: any;
}

/* ============================================================== 创作历史与分镜类型 */
export interface CreationHistoryItem {
  id: string;
  kind: "image" | "video" | "text" | "audio";
  nodeKind: NodeKind;
  title: string;
  prompt: string;
  mediaUrl?: string;
  textContent?: string;
  model?: string;
  aspectRatio?: string;
  durationSec?: number;
  canvasId?: string;
  canvasName?: string;
  createdAt: string;
}

export interface CharacterAnchor {
  id: string;
  name: string;
  roleTag: string;
  descriptor: string;
  mediaUrl?: string;
  assetId?: string;
}

export interface StoryboardShotRow {
  id: string;
  shotNo: number;
  shotSize: string;
  cameraMotion: string;
  characterIds: string[];
  visualPrompt: string;
  dialogue: string;
  durationSec: number;
}

export interface ComposerRefAsset {
  id: string;
  name: string;
  kind: "image" | "voice";
  mediaUrl: string;
  prompt?: string;
  category?: string;
}

/* ============================================================== 节点类型元信息（全工具服务画布） */
export interface NodeKindMeta {
  Icon: LucideIcon;
  label: string;
  shortLabel: string;
  cap: Capability;
  color: string;
  softBg: string;
  defaultTitle: string;
  defaultModel: string;
  defaultPrompt: string;
  portInLabel: string;
  portOutLabel: string;
}

export const PRIMARY_NODE_KINDS: PrimaryNodeKind[] = [
  "script",
  "character",
  "combat",
  "image",
  "video",
  "audio",
  "assembly",
];

export const NODE_KIND_META: Record<NodeKind, NodeKindMeta> = {
  script: {
    Icon: FileText,
    label: "文本 / 剧本节点",
    shortLabel: "文本剧本",
    cap: "text",
    color: "#4F46E5",
    softBg: "rgba(79, 70, 229, 0.10)",
    defaultTitle: "剧情与提示词",
    defaultModel: "deepseek-chat",
    defaultPrompt: "【夜·古风庭院】红衣剑客缓步走入风雪，冷月映照长剑寒芒，目光坚定凌厉。",
    portInLabel: "上下文输入",
    portOutLabel: "提示词输出",
  },
  character: {
    Icon: UserRound,
    label: "角色 / 参考图节点",
    shortLabel: "角色参考",
    cap: "image",
    color: "#DB2777",
    softBg: "rgba(219, 39, 119, 0.10)",
    defaultTitle: "角色锚点参考",
    defaultModel: "jimeng-image-3.0",
    defaultPrompt: "主角视觉锚点设定：玄色鎏金劲装，五官立体锐利，冷暖电影轮廓光，保持服饰与面部特征一致。",
    portInLabel: "设定输入",
    portOutLabel: "参考图锚点",
  },
  combat: {
    Icon: Swords,
    label: "打戏运镜强化节点",
    shortLabel: "打戏强化",
    cap: "text",
    color: "#DC2626",
    softBg: "rgba(220, 38, 38, 0.10)",
    defaultTitle: "打戏动作运镜强化",
    defaultModel: "seedance-combat-enhancer",
    defaultPrompt: "两人在暴雨屋脊拔刀对决，火花四溅，低机位贴身环绕跟拍后急推剑锋特写。",
    portInLabel: "原始动作输入",
    portOutLabel: "专业运镜词",
  },
  image: {
    Icon: Image,
    label: "AI 图像生成节点",
    shortLabel: "图像生成",
    cap: "image",
    color: "#D97706",
    softBg: "rgba(217, 119, 6, 0.12)",
    defaultTitle: "AI 关键帧画面",
    defaultModel: "jimeng-image-3.0",
    defaultPrompt: "电影级高精关键帧剧照，戏剧性侧逆光，细腻皮肤与织物质感，景深层次分明。",
    portInLabel: "提示词 / 参考图",
    portOutLabel: "首帧画面输出",
  },
  video: {
    Icon: Film,
    label: "AI 视频生成节点",
    shortLabel: "视频生成",
    cap: "video",
    color: "#7C3AED",
    softBg: "rgba(124, 58, 237, 0.10)",
    defaultTitle: "AI 动态视频镜头",
    defaultModel: "doubao-seedance-2.0",
    defaultPrompt: "5秒连续动态电影镜头，基于首帧平稳推镜跟拍，人物发丝与衣袂随风自然摆动，光影流转真实。",
    portInLabel: "首帧图 / 动态词",
    portOutLabel: "视频片段输出",
  },
  audio: {
    Icon: AudioLines,
    label: "配音 / 音效节点",
    shortLabel: "配音音效",
    cap: "audio",
    color: "#059669",
    softBg: "rgba(5, 150, 105, 0.10)",
    defaultTitle: "角色配音与音效",
    defaultModel: "huahua-tts-v2",
    defaultPrompt: "风雪已至，这一战，我绝不退后半步。",
    portInLabel: "台词输入",
    portOutLabel: "音轨输出",
  },
  assembly: {
    Icon: Layers,
    label: "成片汇总节点",
    shortLabel: "成片汇总",
    cap: "video",
    color: "#B45309",
    softBg: "rgba(180, 83, 9, 0.12)",
    defaultTitle: "分镜成片汇总",
    defaultModel: "huahua-shot-assembler",
    defaultPrompt: "自动按序汇总上游画面、视频与配音节点，一键预览序列或直达花花剪辑合成。",
    portInLabel: "多镜头汇入",
    portOutLabel: "成片包",
  },
  scene: {
    Icon: Mountain,
    label: "场景参考节点",
    shortLabel: "场景参考",
    cap: "image",
    color: "#0284C7",
    softBg: "rgba(2, 132, 199, 0.10)",
    defaultTitle: "场景设定参考",
    defaultModel: "flux-1.1-pro",
    defaultPrompt: "短剧核心场景空间设定图，光影氛围统一，景深层次清晰。",
    portInLabel: "提示词输入",
    portOutLabel: "场景参考图",
  },
  storyboard: {
    Icon: Clapperboard,
    label: "分镜镜头节点",
    shortLabel: "分镜镜头",
    cap: "video",
    color: "#C26A1B",
    softBg: "rgba(194, 106, 27, 0.12)",
    defaultTitle: "分镜动态卡",
    defaultModel: "doubao-seedance-2.0",
    defaultPrompt: "中景推近特写，人物转身凝视，光影细腻连贯。",
    portInLabel: "参考输入",
    portOutLabel: "镜头输出",
  },
};

export const NODE_KINDS = Object.keys(NODE_KIND_META) as NodeKind[];

export function kindMeta(kind: string | undefined): NodeKindMeta {
  return NODE_KIND_META[(kind || "") as NodeKind] || NODE_KIND_META.image;
}

export function mapToBackendNodeKind(kind: string): string {
  if (kind === "combat" || kind === "assembly") return "script";
  if (
    kind === "script" ||
    kind === "character" ||
    kind === "scene" ||
    kind === "storyboard" ||
    kind === "image" ||
    kind === "video" ||
    kind === "audio"
  ) {
    return kind;
  }
  return "image";
}

/* ============================================================== 房间角色 */
export interface RoleMeta {
  label: string;
  tone: Tone;
  Icon: LucideIcon;
  desc: string;
}

export const ROLE_META: Record<CollabRole, RoleMeta> = {
  owner: { label: "房主", tone: "accent", Icon: Crown, desc: "可管理邀请码与全部画布内容" },
  editor: { label: "编辑者", tone: "success", Icon: Pencil, desc: "可编辑节点、连线并发起生成" },
  commenter: { label: "批注者", tone: "warning", Icon: MessageSquare, desc: "可浏览并添加审片批注" },
  viewer: { label: "只读", tone: "neutral", Icon: Eye, desc: "只读浏览，不占编辑席位" },
};

export function roleMeta(role: string | undefined): RoleMeta {
  return ROLE_META[(role || "editor") as CollabRole] || {
    label: role || "成员",
    tone: "neutral",
    Icon: Eye,
    desc: "",
  };
}

export function roleCanEdit(role: string | undefined): boolean {
  return !role || role === "owner" || role === "editor";
}

export function roleCanComment(role: string | undefined): boolean {
  return !role || role === "owner" || role === "editor" || role === "commenter";
}

/* ============================================================== 画布几何与常量 */
export const NODE_W = 284;
export const PORT_Y = 24;
export const DEFAULT_NODE_H = 156;
export const ZOOM_MIN = 0.25;
export const ZOOM_MAX = 2.5;
export const GRID_SNAP_PX = 16;
export const DEFAULT_VIEW: View = { x: 48, y: 56, zoom: 0.95 };
export const DEFAULT_ROOM_ID = "room-main-studio";
export const CANVAS_SCHEMA = "huahua.canvas/v3";

export const CAMERA_MOTIONS = [
  "推镜头",
  "拉镜头",
  "环绕跟拍",
  "贴身手持",
  "低角度仰拍",
  "过肩对拍",
  "摇镜平移",
  "固定机位",
];

export const SHOT_SIZES = ["大特写", "特写", "近景", "中景", "全景", "大远景"];

export const ASPECT_RATIO_OPTIONS = [
  { value: "9:16", label: "9:16 竖屏短剧" },
  { value: "16:9", label: "16:9 横屏漫剧" },
  { value: "1:1", label: "1:1 方形构图" },
  { value: "4:3", label: "4:3 经典画幅" },
];

export const ASPECT_RATIOS = ASPECT_RATIO_OPTIONS.map((o) => o.value);

export const RESOLUTION_OPTIONS = [
  { value: "1080P", label: "1080P 高清" },
  { value: "2K", label: "2K 精绘" },
  { value: "720P", label: "720P 极速" },
];

export const DURATION_OPTIONS = [
  { value: 5, label: "5 秒标准镜头" },
  { value: 10, label: "10 秒长镜头" },
  { value: 15, label: "15 秒连续动作" },
];

export const DEFAULT_STORYBOARD: StoryboardSpec = {
  cameraMotion: "推镜头",
  shotSize: "中景",
  durationSec: 5,
  aspectRatio: "9:16",
  resolution: "1080P",
  stylePreset: "电影短剧写实",
};

export const DEFAULT_COMBAT_SPEC: CombatNodeSpec = {
  actionStyle: "wuxia_sword",
  weaponElement: "断魂唐刀 · 寒霜剑气",
  cameraMovement: "贴身手持跟拍 + 急推刀锋特写",
  rhythm: "15秒高密度快打（前2秒接敌）",
  environment: "暴风雪古刹青石庭院",
  durationSec: 10,
};

export function snapCoord(val: number, enabled: boolean): number {
  if (!enabled) return Math.round(val);
  return Math.round(val / GRID_SNAP_PX) * GRID_SNAP_PX;
}

export function isEditableTarget(t: EventTarget | null): boolean {
  const el = t as HTMLElement | null;
  if (!el) return false;
  const tag = el.tagName || "";
  return tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || Boolean(el.isContentEditable);
}

export function extractDiagnostic(err: any): GatewayDiagnostic | null {
  if (!err) return null;
  if (err.diagnostic && typeof err.diagnostic === "object") return err.diagnostic;
  if (err.payload?.diagnostic && typeof err.payload.diagnostic === "object") return err.payload.diagnostic;
  if (err.payload?.task?.diagnostic && typeof err.payload.task.diagnostic === "object") return err.payload.task.diagnostic;
  return null;
}

/* ============================================================== 灵感大厅高精预设 */
export interface InspirationShotItem {
  id: string;
  title: string;
  category: "竖屏短剧" | "国风漫剧" | "高燃打戏" | "悬疑都市" | "角色设定";
  aspectRatio: "9:16" | "16:9" | "1:1" | "4:3";
  cameraTag: string;
  styleTag: string;
  prompt: string;
  motionPrompt: string;
  dialogue?: string;
  gradient: string;
  accentHex: string;
  includeCombat?: boolean;
}

export const INSPIRATION_GALLERY: InspirationShotItem[] = [
  {
    id: "insp-vertical-revenge",
    title: "豪门雨夜执伞回眸 · 竖屏高张力开场",
    category: "竖屏短剧",
    aspectRatio: "9:16",
    cameraTag: "中近景慢推面部特写",
    styleTag: "电影冷暖霓虹雨夜",
    prompt:
      "9:16竖屏短剧首镜，黑色宾利车门推开，身着剪裁利落黑色风衣的女主撑黑伞踏入积水路面，车灯暖金逆光勾勒侧脸轮廓与飘落雨丝，眼神克制而锋利，浅景深电影质感。",
    motionPrompt:
      "镜头从积水倒影缓慢上摇并推近女主双眼特写，黑伞微抬露出冷冽目光，雨滴在伞沿飞溅，背景霓虹柔和虚化流转。",
    dialogue: "三年了，属于我的一切，今晚连本带利拿回来。",
    gradient: "linear-gradient(145deg, #2D241E 0%, #7C4A21 52%, #E09F5A 100%)",
    accentHex: "#D97706",
  },
  {
    id: "insp-wuxia-snow-duel",
    title: "风雪古刹竹林拔剑 · Seedance 连续打戏",
    category: "高燃打戏",
    aspectRatio: "16:9",
    cameraTag: "低角度环绕 + 刀锋急推",
    styleTag: "东方武侠电影质感",
    prompt:
      "16:9宽银幕国风武侠，暴风雪古刹青石庭院，白衣剑客单膝撑地横剑格挡玄甲刀客劈斩，冷冽剑气震碎漫天雪花，火星飞溅照亮两人紧绷神情，高动态范围电影布光。",
    motionPrompt:
      "0-2秒贴身手持跟拍双刃交击火花炸裂；2-5秒360度高速环绕两人旋身换位，白衣剑客借力腾空反手一剑破开风雪气浪。",
    dialogue: "这一剑，替朔风城三千冤魂问你！",
    gradient: "linear-gradient(145deg, #1E293B 0%, #475569 50%, #D97706 100%)",
    accentHex: "#DC2626",
    includeCombat: true,
  },
  {
    id: "insp-xianxia-cloud-palace",
    title: "云海天阙飞舟破晓 · 国风修仙世界观",
    category: "国风漫剧",
    aspectRatio: "16:9",
    cameraTag: "大远景航拍穿云推镜",
    styleTag: "国风仙侠厚涂CG",
    prompt:
      "国风修仙漫剧大远景，晨曦金光穿透万丈云海，鎏金仙门悬浮于群峰瀑布之上，少年修士立于古木飞舟船首衣袂飘飞，仙鹤掠过金色丁达尔光束，史诗级空间纵深。",
    motionPrompt:
      "航拍机位跟随仙鹤穿过云层缝隙，飞舟平稳破开金色云浪驶向悬浮天阙，衣袍与发丝随高空劲风自然翻飞。",
    gradient: "linear-gradient(145deg, #312E81 0%, #7C3AED 48%, #F59E0B 100%)",
    accentHex: "#7C3AED",
  },
  {
    id: "insp-suspense-interrogation",
    title: "暗房百叶窗光影对峙 · 悬疑心理博弈",
    category: "悬疑都市",
    aspectRatio: "9:16",
    cameraTag: "过肩轴线切近景呼吸感",
    styleTag: "高反差胶片悬疑",
    prompt:
      "9:16悬疑短剧内景，午后斜阳穿过百叶窗在审讯桌上投下明暗条纹，年轻刑警双手交叠前倾凝视对面嫌疑人，空气中微尘浮动，冷青与暖琥珀撞色布光，颗粒胶片质感。",
    motionPrompt:
      "轻微手持呼吸感机位缓慢拉近，百叶窗光影随风微晃，人物手指轻敲桌面后抬头直视镜头，悬念氛围拉满。",
    dialogue: "监控少掉的那十七分钟，你究竟在天台见了谁？",
    gradient: "linear-gradient(145deg, #1C1917 0%, #57534E 55%, #CA8A04 100%)",
    accentHex: "#B45309",
  },
  {
    id: "insp-char-anchor-sheet",
    title: "古风女主三视图角色锚点卡 · 跨镜头一致",
    category: "角色设定",
    aspectRatio: "16:9",
    cameraTag: "正侧背标准设定构图",
    styleTag: "角色资产锚点标准卡",
    prompt:
      "影视漫剧角色一致性三视图设定卡（正面全身、侧面全身、面部特写），清冷古风女剑客，月白暗纹交领劲装束银丝腰封，乌发高束配白玉发冠，暖白纯净背景，无杂物干扰，服饰纹理与五官高度统一。",
    motionPrompt: "角色轻微转身展示衣袍垂坠质感与白玉发冠细节，神情清冷坚定。",
    gradient: "linear-gradient(145deg, #831843 0%, #DB2777 55%, #FBBF24 100%)",
    accentHex: "#DB2777",
  },
  {
    id: "insp-cyber-chase",
    title: "赛博霓虹高架摩托追逐 · 动态速度感",
    category: "高燃打戏",
    aspectRatio: "16:9",
    cameraTag: "贴地超广角高速跟拍",
    styleTag: "赛博动漫高帧动作",
    prompt:
      "日式动漫电影感，雨夜霓虹高架桥，机能风少女驾驶赤红重型机车压弯漂移，轮胎摩擦湿滑沥青拉出湛蓝电弧与水雾，远处无人机探照灯光束交错，强烈速度线与体积光。",
    motionPrompt:
      "贴地超广角高速跟随车身倾斜压弯，镜头急速推向头盔护目镜反射出的追兵导弹尾焰，少女拧动油门氮气喷射冲出画面。",
    gradient: "linear-gradient(145deg, #0F172A 0%, #0284C7 52%, #F97316 100%)",
    accentHex: "#0284C7",
    includeCombat: true,
  },
];

/* ============================================================== 扩展状态与弹窗类型 */
export type WsConnStatus = "connecting" | "open" | "reconnecting" | "closed";

export interface StageSize {
  width: number;
  height: number;
}

export interface RoomMember {
  userId: string;
  displayName: string;
  role: CollabRole | string;
  joinedAt: string;
  [k: string]: any;
}

export interface RoomInvite {
  code: string;
  role: CollabRole | string;
  usedCount: number;
  maxUses?: number;
  expiresAt?: string;
  ExpiresAt?: string;
  [k: string]: any;
}

export interface RoomDetailResponse {
  room: RoomState & {
    members?: Record<string, RoomMember>;
    invites?: Record<string, RoomInvite>;
  };
  role: CollabRole | string;
  maxCollabEditors: number;
  planName: string;
}

export interface RoomSnapshotSummary {
  id: string;
  title: string;
  reason: string;
  nodeCount: number;
  edgeCount: number;
  lamport: number;
  createdBy: string;
  createdAt: string;
  [k: string]: any;
}

export interface MediaPreviewState {
  title: string;
  url: string;
  kind: string;
  prompt?: string;
}

export type CanvasModalState =
  | null
  | { type: "create-room" }
  | { type: "join-room" }
  | { type: "invite" }
  | { type: "snapshots" }
  | { type: "comment"; x: number; y: number }
  | { type: "media"; data: MediaPreviewState }
  | { type: "asset-picker"; target: "composer" | "node" | "storyboard"; nodeId?: string };
