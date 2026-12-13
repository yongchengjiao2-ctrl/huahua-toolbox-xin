export type TrackKind = "video" | "audio" | "text";

export interface Media {
  id: string; name: string; path: string; kind: "video" | "audio" | "image";
  durationUs: number; width?: number; height?: number; hasAudio: boolean; source?: string;
}
export interface Transform { x: number; y: number; scale: number; rotation: number; opacity: number; flipX?: boolean }
export interface Grade {
  look?: string; intensity: number; exposure: number; contrast: number; saturation: number;
  temperature: number; tint: number; highlights: number; shadows: number;
}
export interface Transition { kind: string; durationUs: number }
export interface TextStyle {
  font?: string; size: number; color: string; stroke?: string; strokeWidth?: number; background?: string;
  bold?: boolean; align?: string; animation?: string; highlight?: string;
}
export type KeyProp = "x" | "y" | "scale" | "rotation" | "opacity" | "volume";
/** 关键帧：atUs 相对片段起点（时间线时间）；ease 作用于本帧到下一帧 */
export interface Keyframe { atUs: number; property: KeyProp | string; value: number; ease?: string }
export interface RampPoint { t: number; speed: number }
/** 曲线变速：preset 或 points（t 0..1 为片段内归一化位置）；片段 speed = 曲线平均速度 */
export interface SpeedRamp { preset?: string; points?: RampPoint[]; startSpeed?: number; midSpeed?: number; endSpeed?: number }
export interface Clip {
  id: string; mediaId?: string; kind: string; name?: string;
  startUs: number; inUs: number; durationUs: number; speed: number; reversed?: boolean; volume: number;
  fadeInUs?: number; fadeOutUs?: number; transform: Transform; grade?: Grade; effects?: string[];
  transitionIn?: Transition; text?: string; style?: TextStyle; color?: string; linkedTo?: string;
  ramp?: SpeedRamp; keyframes?: Keyframe[];
}
export interface Track { id: string; kind: TrackKind; name: string; main?: boolean; muted?: boolean; locked?: boolean; hidden?: boolean; clips: Clip[] }
export interface Marker { id: string; atUs: number; label?: string; color?: string }
export interface Project {
  id: string; name: string; ratio: string; width: number; height: number; fps: number; cover?: string; rev: number;
  media: Media[]; tracks: Track[]; markers: Marker[]; updatedAt: string;
}
export interface ProjectSummary { id: string; name: string; ratio: string; cover?: string; durationUs: number; clipCount: number; updatedAt: string }
export interface HistoryInfo { canUndo: boolean; canRedo: boolean; undoLabel?: string; redoLabel?: string }
export interface Op { type: string; args?: Record<string, unknown> }
export interface OpResult { clipIds?: string[]; trackId?: string; atUs: number; info?: string }
export interface Actor { kind: "ui" | "mcp" | "agent"; name?: string; cursor?: number; color?: string }

export interface PlanStep {
  label: string; group?: string; ref?: string; op: Op; dependsOn?: number[];
  status: "waiting" | "running" | "done" | "failed" | "skipped"; cursor: number; result?: OpResult; error?: string;
}
export interface EditPlan {
  id: string; projectId: string; title: string; summary?: string; source: string;
  status: "pending" | "running" | "done" | "failed" | "discarded"; steps: PlanStep[]; cursors: number; pace: number; error?: string; createdAt: string;
}
export interface Settings {
  requirePlanApproval: boolean; cursors: number; pace: number; exportDir?: string; jianyingDir?: string;
  /** 图片放进时间线的默认时长 */
  imageDurUs?: number;
  /** 默认转场时长 */
  transitionDurUs?: number;
  snapOff?: boolean;
  splashOff?: boolean;
  /** 单次 AI 生成超过这么多积分先确认，0 = 不确认 */
  confirmCost?: number;
}

/** 新建向导的选项 */
export interface ProjectOptions { name?: string; ratio: string; shortSide?: number; fps?: number; script?: string; template?: string }
export interface StorageInfo { dataDir: string; projects: number; cacheBytes: number; aiBytes: number }

export interface ExportOptions {
  name?: string;
  dir?: string;
  resolution: "source" | "480" | "720" | "1080" | "1440" | "2160";
  fps: number;
  quality: "low" | "standard" | "high" | "max";
  format: "mp4" | "mov" | "mp3" | "wav" | "jianying";
  codec: "h264" | "hevc";
  hw: boolean;
  /** 剪映草稿：把素材复制进草稿文件夹 */
  copyMedia?: boolean;
}

export interface ExportJob {
  id: string;
  projectId: string;
  projectName: string;
  options: ExportOptions;
  output: string;
  width: number;
  height: number;
  fps: number;
  durationUs: number;
  status: "queued" | "running" | "done" | "failed" | "canceled";
  stage?: string;
  progress: number;
  speed?: number;
  etaSec?: number;
  encoder?: string;
  sizeBytes?: number;
  error?: string;
  warnings?: string[];
  by?: string;
  createdAt: string;
  startedAt?: string;
  finishedAt?: string;
}

export interface ExportInfo { jobs: ExportJob[]; defaultDir: string; hwEncoders?: string[] | null; hevc: boolean; mp3: boolean; jianyingDir?: string; jianyingApp?: boolean }

export interface SpriteRequest {
  jobId: string;
  width: number;
  height: number;
  fps: number;
  durationUs: number;
  groups: { key: string; clips: Clip[] }[];
}

export interface AIService { id: string; name: string; tags?: string[]; price: number; unit?: string; eta?: string; local?: boolean; cloud?: boolean; available: boolean; default?: boolean; reason?: string; skill?: string; prompt?: string }
export interface SkillInfo { name: string; description: string; source: "builtin" | "user" }
export interface AICapability { id: string; name: string; icon: string; group: string; services: AIService[] }
export interface AICatalog { version: string; source: string; groups: { id: string; name: string }[]; capabilities: AICapability[] }
export interface AITask {
  id: string; projectId: string; capability: string; serviceId: string; service?: string; cloud?: boolean; input?: AIInput;
  status: "queued" | "running" | "done" | "failed" | "paused"; progress: number; stage?: string; result?: any; error?: string;
  cost: number; applied?: string[]; runs: number; seq: number; createdAt: string; updatedAt: string;
}
/** 一键生成的参数（任务卡里可以改了再重新生成） */
export interface AIInput { prompt?: string; text?: string; voice?: string; speed?: number; lang?: string; atUs?: number; clipIds?: string[]; insert?: boolean }
export interface CloudUser { id: string; username: string; displayName?: string }
export interface CloudState { url: string; loggedIn: boolean; user?: CloudUser; balance?: number; error?: string }

export interface EngineEvent {
  type: string; projectId?: string; rev?: number; actor?: Actor; label?: string; ops?: Op[]; results?: OpResult[]; data?: any; at: number;
}
export interface EngineInfo { app: string; version: string; ffmpeg: boolean; mcp: { url: string; token: string; tools: string[] }; activeProjectId: string; settings: Settings; dataDir: string }
