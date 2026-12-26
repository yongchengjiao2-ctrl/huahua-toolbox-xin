export type MediaAssetKind = "image" | "voice" | "video";

/** 素材库默认分类（与 core-engine assethub 的默认分类一致）。 */
export function defaultAssetCategory(kind?: string): string {
  if (kind === "voice") return "角色配音";
  if (kind === "video") return "视频片段";
  return "角色设定";
}

/** 卡片上的类型短名。 */
export function assetKindLabel(kind?: string): string {
  if (kind === "voice") return "声音";
  if (kind === "video") return "视频";
  return "资产图";
}

/** 视频封面：浏览器按 #t= 取第一帧附近的画面作封面（只预读元数据与首帧，不整段下载）。 */
export function videoPosterSrc(url: string): string {
  return url.includes("#") ? url : `${url}#t=0.1`;
}
export type AssetVisibility = "public" | "team" | "local";
export type AssetScopeFilter = "all" | "shared" | "local";

export interface MediaAssetFile {
  id: string;
  filename: string;
  storedName?: string;
  mimeType: string;
  format: string;
  sizeBytes: number;
  sha256?: string;
  width?: number;
  height?: number;
  durationSec?: number;
  sampleRate?: number;
  channels?: number;
  mediaUrl: string;
  roleLabel?: string;
}

export interface VoiceMeta {
  gender?: string;
  style?: string;
  emotion?: string;
  language?: string;
  sampleText?: string;
  durationSec?: number;
  sampleRate?: number;
  channels?: number;
}

export interface MediaAsset {
  id: string;
  slug?: string;
  kind: MediaAssetKind;
  name: string;
  category: string;
  description?: string;
  prompt?: string;
  recommendedModel?: string;
  canvasNodeKind?: "character" | "scene" | "image" | "storyboard" | "audio" | string;
  aspectRatio?: string;
  voiceMeta?: VoiceMeta;
  tags?: string[];
  visibility: AssetVisibility;
  builtIn?: boolean;
  files: MediaAssetFile[];
  coverFileId?: string;
  mediaUrl: string;
  width?: number;
  height?: number;
  durationSec?: number;
  sizeBytes: number;
  authorId?: string;
  authorName?: string;
  downloads: number;
  importsCount: number;
  likes: number;
  likedByMe?: boolean;
  localSaved?: boolean;
  localVaultPath?: string;
  createdAt?: string;
  updatedAt?: string;
}

export interface AssetCategorySummary {
  name: string;
  kind: MediaAssetKind;
  totalCount: number;
}

export interface LocalVaultInfo {
  dir: string;
  imagesDir: string;
  voicesDir: string;
  savedCount: number;
  yingceDetected: boolean;
  yingceAssetsDir: string;
  yingceDirs?: string[];
}

export interface AssetLocalSaveResult {
  assetId: string;
  assetName: string;
  kind: MediaAssetKind;
  folderPath: string;
  savedFiles: string[];
  savedAt: string;
}

export interface AssetCanvasImportResult {
  assetId: string;
  assetName: string;
  assetKind: MediaAssetKind;
  targetRoomId: string;
  nodes: any[];
  edges: any[];
  importedToRoom: boolean;
  syncedToYingce: boolean;
  yingceAssetPath?: string;
  yingceSyncedPaths?: string[];
  yingceSyncWarning?: string;
  importsCount: number;
}

export const DEFAULT_IMAGE_CATEGORIES = [
  "角色设定",
  "场景原画",
  "道具武器",
  "分镜参考",
  "画风质感",
];

export const DEFAULT_VOICE_CATEGORIES = [
  "角色配音",
  "旁白解说",
  "情绪样本",
  "克隆参考干声",
  "专属音效",
];

export const ASSET_VISIBILITY_OPTIONS: Array<{ value: AssetVisibility; label: string; short: string }> = [
  { value: "public", label: "公开共享（社区所有创作者可见、保存与连画布）", short: "公开共享" },
  { value: "team", label: "团队共享（团队/登录成员共享使用）", short: "团队共享" },
  { value: "local", label: "仅自己本地私存（不对外公开，同时留存本机目录）", short: "本地私存" },
];

export const IMAGE_NODE_KIND_OPTIONS = [
  { value: "character", label: "角色设定卡 (Character)" },
  { value: "scene", label: "场景原画卡 (Scene)" },
  { value: "image", label: "视觉参考图 (Image)" },
  { value: "storyboard", label: "分镜参考卡 (Storyboard)" },
];

export const VOICE_GENDER_OPTIONS = [
  { value: "女声", label: "女声" },
  { value: "男声", label: "男声" },
  { value: "童声", label: "童声" },
  { value: "中性", label: "中性 / 旁白" },
  { value: "音效", label: "音效 / 环境声" },
];

export function formatDurationShort(sec?: number): string {
  const s = Math.max(0, Number(sec || 0));
  if (!s) return "00:00";
  const m = Math.floor(s / 60);
  const r = Math.round(s % 60);
  return `${String(m).padStart(2, "0")}:${String(r).padStart(2, "0")}`;
}

export function formatBytesShort(bytes?: number): string {
  const b = Number(bytes || 0);
  if (b <= 0) return "0 B";
  if (b < 1024) return `${b} B`;
  if (b < 1024 * 1024) return `${(b / 1024).toFixed(1)} KB`;
  return `${(b / (1024 * 1024)).toFixed(2)} MB`;
}

export function visibilityLabel(v?: string): string {
  if (v === "local") return "本地私存";
  if (v === "team") return "团队共享";
  if (v === "paid_cloud_only") return "云端核心";
  return "公开共享";
}
