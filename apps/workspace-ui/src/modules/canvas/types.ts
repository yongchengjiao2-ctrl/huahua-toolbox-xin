import { AudioLines, Clapperboard, Crown, Eye, FileText, Film, Image, MessageSquare, Mountain, Pencil, UserRound, type LucideIcon } from "lucide-react";
import type { Tone } from "@/ui";

/* ============================================================== 后端数据结构（字段与旧版 / core-engine collab hub 保持一致） */
export type NodeKind = "script" | "character" | "scene" | "storyboard" | "image" | "video" | "audio";
export type CollabRole = "owner" | "editor" | "commenter" | "viewer";
export type CanvasTool = "select" | "pan" | "comment";
export type Capability = "text" | "image" | "video" | "audio";

export interface StoryboardSpec {
  firstFrameNodeId?: string;
  lastFrameNodeId?: string;
  cameraMotion?: string;
  shotSize?: string;
  durationSec?: number;
  aspectRatio?: string;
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
  genMode?: string;
  resolution?: string;
  quality?: string;
  aspectRatio?: string;
  imageCount?: number;
  durationSec?: number;
  generateAudio?: boolean;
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
  lockedBy?: string;
  lockedByPeerId?: string;
  lamport?: number;
  [k: string]: any;
}

export interface CanvasEdge {
  id: string;
  fromId: string;
  toId: string;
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
  nodes: Record<string, CanvasNode>;
  edges: Record<string, CanvasEdge>;
  comments?: Record<string, CanvasComment>;
  yingceBound?: { pluginCount?: number; [k: string]: any };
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
  [k: string]: any;
}

export interface YingceMeta {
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

export interface YingceDiagnostic {
  actionableHint?: string;
  stage?: string;
  httpStatus?: number | string;
  latencyMs?: number | string;
  resolvedUrl?: string;
  upstreamCode?: string;
  upstreamMessage?: string;
  [k: string]: any;
}

/* ============================================================== 节点类型元信息 */
export interface NodeKindMeta {
  Icon: LucideIcon;
  label: string;
  cap: Capability;
  /** 数据可视化系列色（--chart-*） */
  color: string;
  defaultTitle: string;
  defaultModel: string;
  defaultPrompt: string;
}

export const NODE_KIND_META: Record<NodeKind, NodeKindMeta> = {
  script: {
    Icon: FileText,
    label: "剧本",
    cap: "text",
    color: "var(--chart-2)",
    defaultTitle: "剧本段落",
    defaultModel: "deepseek-chat",
    defaultPrompt: "【夜·内景】人物眼神交汇，冲突一触即发，台词短促有力。",
  },
  character: {
    Icon: UserRound,
    label: "角色",
    cap: "image",
    color: "var(--chart-5)",
    defaultTitle: "角色资产卡",
    defaultModel: "jimeng-image-3.0",
    defaultPrompt: "主角三视图设定，服饰细节清晰，电影级柔和轮廓光，纯色参考底。",
  },
  scene: {
    Icon: Mountain,
    label: "场景",
    cap: "image",
    color: "var(--chart-3)",
    defaultTitle: "场景设定图",
    defaultModel: "flux-1.1-pro",
    defaultPrompt: "短剧核心场景概念图，16:9宽银幕空间纵深，冷暖光影对比。",
  },
  storyboard: {
    Icon: Clapperboard,
    label: "分镜",
    cap: "video",
    color: "var(--chart-1)",
    defaultTitle: "分镜卡",
    defaultModel: "doubao-seedance-2.0",
    defaultPrompt: "0-5秒：中景推近特写，人物转身拔剑，衣袂随风雪翻飞，动作连贯。",
  },
  image: {
    Icon: Image,
    label: "图片",
    cap: "image",
    color: "var(--chart-7)",
    defaultTitle: "关键帧画面",
    defaultModel: "gpt-image-1",
    defaultPrompt: "电影感高精关键帧剧照，戏剧性侧逆光，细节锐利。",
  },
  video: {
    Icon: Film,
    label: "视频",
    cap: "video",
    color: "var(--chart-6)",
    defaultTitle: "生成视频片段",
    defaultModel: "kling-v2-master",
    defaultPrompt: "5秒连续动态镜头，机位平稳跟拍，光影自然流转。",
  },
  audio: {
    Icon: AudioLines,
    label: "音频",
    cap: "audio",
    color: "var(--chart-4)",
    defaultTitle: "角色配音 / 音效",
    defaultModel: "gpt-4o-mini-tts",
    defaultPrompt: "低沉冷冽的旁白配音：风雪已至，这一剑无人能挡。",
  },
};

export const NODE_KINDS = Object.keys(NODE_KIND_META) as NodeKind[];

export function kindMeta(kind: string | undefined): NodeKindMeta {
  return NODE_KIND_META[(kind || "") as NodeKind] || NODE_KIND_META.storyboard;
}

/* ============================================================== 房间角色 */
export interface RoleMeta {
  label: string;
  tone: Tone;
  Icon: LucideIcon;
  desc: string;
}
export const ROLE_META: Record<CollabRole, RoleMeta> = {
  owner: { label: "房主", tone: "accent", Icon: Crown, desc: "可管理邀请码与全部内容" },
  editor: { label: "编辑者", tone: "success", Icon: Pencil, desc: "可编辑节点、连线并发起生成" },
  commenter: { label: "批注者", tone: "warning", Icon: MessageSquare, desc: "可浏览并添加批注" },
  viewer: { label: "只读", tone: "neutral", Icon: Eye, desc: "只读浏览，不占编辑席位" },
};
export function roleMeta(role: string | undefined): RoleMeta {
  return ROLE_META[(role || "editor") as CollabRole] || { label: role || "成员", tone: "neutral", Icon: Eye, desc: "" };
}

/** 与旧版 canEditCanvas / canCommentCanvas 完全一致：未知角色（尚未收到 room_init）视为可编辑 */
export function roleCanEdit(role: string | undefined): boolean {
  return !role || role === "owner" || role === "editor";
}
export function roleCanComment(role: string | undefined): boolean {
  return !role || role === "owner" || role === "editor" || role === "commenter";
}

/* ============================================================== 常量 */
export const NODE_W = 292;
/** 连线端口相对节点顶部的 Y 偏移（与 CSS .port 位置一致） */
export const PORT_Y = 22;
export const DEFAULT_NODE_H = 156;
export const ZOOM_MIN = 0.24;
export const ZOOM_MAX = 2.5;
export const DEFAULT_VIEW: View = { x: 48, y: 56, zoom: 0.94 };
export const DEFAULT_ROOM_ID = "room-main-studio";
export const CANVAS_SCHEMA = "huahua.yingce.canvas/v2";

export const CAMERA_MOTIONS = ["推镜头", "拉镜头", "环绕", "跟拍", "摇镜", "手持", "固定"];
export const SHOT_SIZES = ["特写", "近景", "中景", "全景", "远景"];
export const ASPECT_RATIOS = ["9:16", "16:9", "1:1", "3:4", "2.35:1"];
export const DEFAULT_STORYBOARD: StoryboardSpec = { cameraMotion: "推镜头", shotSize: "中景", durationSec: 5, aspectRatio: "9:16" };

export function isEditableTarget(t: EventTarget | null): boolean {
  const el = t as HTMLElement | null;
  if (!el) return false;
  const tag = el.tagName || "";
  return tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || Boolean(el.isContentEditable);
}

export function extractDiagnostic(err: any): YingceDiagnostic | null {
  if (!err) return null;
  if (err.diagnostic && typeof err.diagnostic === "object") return err.diagnostic;
  if (err.payload?.diagnostic && typeof err.payload.diagnostic === "object") return err.payload.diagnostic;
  if (err.payload?.task?.diagnostic && typeof err.payload.task.diagnostic === "object") return err.payload.task.diagnostic;
  return null;
}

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

export interface ProbeChannelResult {
  connected: boolean;
  latencyMs?: number;
  httpStatus?: number;
  probeMethod?: string;
  resolvedUrl?: string;
  discoveredModels?: string[];
  diagnostic?: YingceDiagnostic | null;
  [k: string]: any;
}

export interface DiagnosticAlertState {
  title: string;
  message: string;
  diagnostic: YingceDiagnostic;
}

export interface MediaPreviewState {
  title: string;
  url: string;
  kind: string;
}

export type CanvasSettingsTab = "canvas" | "defaults" | "account" | "pricing" | "shortcuts";

export type CanvasModalState =
  | null
  | { type: "create-room" }
  | { type: "join-room" }
  | { type: "invite" }
  | { type: "snapshots" }
  | { type: "yingce"; tab?: "channels" | "plugins" }
  | { type: "settings"; tab?: CanvasSettingsTab }
  | { type: "deploy" }
  | { type: "comment"; x: number; y: number }
  | { type: "diagnostic"; data: DiagnosticAlertState }
  | { type: "media"; data: MediaPreviewState };

