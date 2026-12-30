/** transition 是界面里的转场行（由主轨片段的入场转场生成），引擎里没有这种轨道 */
export type TrackKind = "video" | "audio" | "text" | "sticker" | "effect" | "transition";

export interface Media {
  id: string; name: string; path: string; kind: "video" | "audio" | "image";
  durationUs: number; width?: number; height?: number; hasAudio: boolean; source?: string; note?: string;
  /** 看过画面后记下的笔记，只供剪辑参考 */
  scene?: { text: string };
  /** 素材面板里所在的文件夹，空 = 最外层 */
  folder?: string;
  /** 同一路径的文件内容换过几次 */
  edition?: number;
  /** 什么时候导进这份草稿（毫秒），老素材没有 */
  addedAt?: number;
  /** 文件的创建时间；madeByMod：取不到创建时间，是修改时间。老素材没有，见 lib/mediaOrder.ts */
  madeAt?: number; madeByMod?: boolean;
}
/** 检查器「素材信息」 */
export interface MediaDetail {
  id: string; name: string; path: string; kind: string; exists: boolean; sizeBytes: number; modTime?: string; durationUs: number;
  width?: number; height?: number; fps?: number; container?: string; vcodec?: string; pixFmt?: string; rotate?: number;
  acodec?: string; sampleRate?: number; channels?: number; bitRate?: number; source?: string; uses: number;
}
export interface Transform { x: number; y: number; scale: number; rotation: number; opacity: number; flipX?: boolean; flipY?: boolean }
/** 裁剪：四边各裁掉的比例 0..0.9 */
export interface Crop { l: number; t: number; r: number; b: number }
export interface Background { kind: "blur" | "color"; color?: string; blur?: number }
/** 蒙版：x、y 是中心（相对画面半宽、半高，y 向上），w、h 是占画面宽高的比例，羽化和圆角 0..1；镜面的 w 为 0 或不填 = 两端不限 */
export interface Mask { shape: string; x: number; y: number; w?: number; h?: number; rotation?: number; feather?: number; round?: number; invert?: boolean }
/** 片段动画：入场 / 出场，或整段组合动画（互斥） */
export interface ClipAnim { in?: string; inUs?: number; out?: string; outUs?: number; combo?: string }
/** 色轮位置：x 向右、y 向下，半径不超过 1；红 0°、绿 120°、蓝 240° */
export interface WheelPoint { x: number; y: number }
export interface Grade {
  look?: string; intensity: number; /** 滤镜按 intensity 打折；没有的是老数据，照旧全强度。用 looks.ts 的 lookLevel 读 */ lookMix?: boolean; exposure: number; contrast: number; saturation: number;
  temperature: number; tint: number; highlights: number; midtones?: number; shadows: number;
  shadowWheel?: WheelPoint | null; midtoneWheel?: WheelPoint | null; highlightWheel?: WheelPoint | null;
  sharpen?: number; vignette?: number; beauty?: number;
}
export interface Transition { kind: string; durationUs: number }
export interface TextStyle {
  font?: string; size: number; color: string; stroke?: string; strokeWidth?: number; background?: string;
  bold?: boolean; align?: string; animation?: string; highlight?: string;
  italic?: boolean; shadow?: string; shadowBlur?: number; lineHeight?: number; letterSpacing?: number;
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
  /** 有人声时压低多少分贝（-60..0），0 = 不压低 */
  duckDb?: number; duckUnder?: string[]; sfxMeta?: unknown;
  /** 声音设计写进来的：哪一次设计、第几版、哪一类（full 是完整音轨） */ soundDesign?: { designId: string; version: number; kind: string };
  ramp?: SpeedRamp; keyframes?: Keyframe[];
  crop?: Crop | null; blend?: string; background?: Background | null; anim?: ClipAnim | null; mask?: Mask | null;
  denoise?: boolean; enhance?: boolean; voice?: string;
  /** 附在这一段上的特效，startUs 相对片段；读取用 lib/fx.ts */ fx?: Clip[];
  /** 特效强弱 0..1，不写 = 0.5 */ strength?: number;
  /** 只在界面里有：附着的特效、转场所在的片段 */ host?: Clip;
  /** 只在界面里有：写在 effects 列表里的特效 */ old?: boolean;
  /** 复合片段（kind 是 compound）的内容 */
  compound?: Compound;
}
/** 复合片段里面的几条轨道，时间从它的开头算 */
export interface Compound { width: number; height: number; tracks: Track[] }
export interface Track { audioRole?:string; /** 声音设计的类别，轨道头按它显示中文名和图标 */ soundKind?: string; id: string; kind: TrackKind; name: string; main?: boolean; /** 主轨关掉磁吸：片段之间可以留空 */ free?: boolean; muted?: boolean; locked?: boolean; hidden?: boolean; /** 独奏：只听这条 */ solo?: boolean; /** 整轨音量，分贝 */ volumeDb?: number; clips: Clip[] }
export interface Marker { id: string; atUs: number; label?: string; color?: string }
export interface Project {
  id: string; name: string; ratio: string; width: number; height: number; fps: number; cover?: string; rev: number;
  script?: string; template?: string;
  media: Media[]; tracks: Track[]; markers: Marker[]; updatedAt: string;
  /** 素材面板的文件夹（「a/b」形式） */
  folders?: string[];
  /** 声音设计：同一选区的几版都在这里，current 是时间线上那一版 */
  soundDesigns?: SoundDesignInfo[];
}
export interface SoundDesignInfo {
  id: string; action: "design" | "split"; source?: string; startUs: number; durationUs: number; current: number; original?: string;
  versions: { version: number; kinds: string[]; partial?: boolean; tracks: { kind: string; mediaId: string; durationUs: number; volume: number }[]; createdAt: string }[];
}
export interface ProjectSummary { id: string; name: string; ratio: string; cover?: string; durationUs: number; clipCount: number; updatedAt: string }
export interface HistoryInfo { canUndo: boolean; canRedo: boolean; undoLabel?: string; redoLabel?: string; undoPlanId?: string }
export interface Op { type: string; args?: Record<string, unknown> }
export interface OpResult { clipIds?: string[]; trackId?: string; atUs: number; info?: string }
export interface Actor { kind: "ui" | "mcp" | "agent"; name?: string; cursor?: number; color?: string }

export interface PlanStep {
  previewSound?: string;
  /** 工种与动作：role 配合 crew/RoleDot 取色 */
  role?: string; roleName?: string; verb?: string;
  label: string; group?: string; ref?: string; op: Op; dependsOn?: number[];
  status: "waiting" | "running" | "done" | "failed" | "skipped"; cursor: number; result?: OpResult; error?: string;
}
/** 计划会改动的地方（预演得出），时间线上高亮 */
export interface PlanMark { kind: "change" | "delete" | "add" | "shift"; clipId?: string; trackId?: string; startUs: number; endUs: number; label?: string }
export interface EditPlan {
  id: string; projectId: string; title: string; summary?: string; source: string;
  status: "pending" | "queued" | "running" | "paused" | "done" | "failed" | "stopped" | "discarded"; steps: PlanStep[]; cursors: number; pace: number; error?: string; createdAt: string; doneAt?: string;
  /** 空 = 剪辑计划；其余来自外接工具的批量操作、单个操作、声音设计 */
  kind?: "batch" | "single" | "sound";
  /** 外接工具接连提交的几批属于同一次剪辑，合成一张卡 */
  streamId?: string;
  /** 必须点「应用」才执行（对话改片的计划） */
  manual?: boolean;
  /** 所属的 Agent 任务，完整执行后才结算 */
  taskId?: string;
  /** 每场用了哪条、弃掉哪条，还缺什么 */
  notes?: { title: string; text: string }[];
  /** 从空时间线剪出了成片，完成后提示导出 */
  offerExport?: boolean;
  notice?: string; dialogExport?: boolean; dialogDirect?: boolean; exportLater?: string; exportJobId?: string; exportError?: string;
  /** 已整组撤销 */
  undone?: boolean;
  marks?: PlanMark[];
}

/** 规划时看过的一帧画面：素材编号 + 时间；成片画面没有素材编号，直接给图片地址 */
export interface LookedFrame { mediaId: string; atUs: number; src?: string }

/** 会看画面的多轮 Agent 的一次任务，由引擎推送（事件 agent） */
export interface AgentRun {
  id: string; projectId: string; skill: string; instruction: string; selection?: string[];
  status: "planning" | "interrupted" | "waiting" | "running" | "done" | "stopped" | "answered" | "failed" | "cancelled";
  /** 此刻在做什么、正在输出的文字 */
  doing?: string; typing?: string; reply?: string; error?: string; notice?: string;
  turn: number; looks: number; stagedSteps: number; planId?: string;
  /** 同一步（同样的参数、同样的错误）连续重试了几次 */
  retries?: number;
  activity: { at: number; kind: "text" | "look" | "read" | "edit" | "plan"; tool?: string; text: string; look?: number; mediaId?: string; atUs?: number; timesUs?: number[]; error?: boolean }[];
  billing: "held" | "charging" | "charged" | "returning" | "returned";
  createdAt: string; updatedAt: string;
}

/** 对话改片 */
export interface ChatMsg {
  local?: boolean; choices?: string[]; choiceRev?: number;
  /** 这一轮看过的画面，按看的先后排（AE-04 提供；没有时不显示缩略图行） */
  frames?: LookedFrame[];
  id: string; role: "user" | "assistant"; text: string; planId?: string; looked?: string[]; selection?: string[]; cost?: number; error?: string; at: string;
}
export interface ChatState {
  live?: { text?: string; kinds?: string[]; translated?: number };
  /** 正在规划时已经看过的画面、排到第几步（AE-04 提供） */
  frames?: LookedFrame[]; draftSteps?: number; interrupted?: boolean;
  projectId: string; messages: ChatMsg[]; busy: boolean; stage?: string; cost: number; service?: AIService; loggedIn: boolean;
}
export interface Settings {
  soundMode?: "cloud" | "local" | "lx"; confirmMethod?: boolean; editingSkill?: string; requirePlanApproval: boolean; dialogAutoApply?: boolean; cursors: number; pace: number;
  /** 执行时的光标样式 */
  cursorStyle?: "arrow" | "compact" | "crosshair";
  /** 执行时时间线不自动跟随 */
  followOff?: boolean;
  exportDir?: string; jianyingDir?: string;
  /** 图片放进时间线的默认时长 */
  imageDurUs?: number;
  /** 默认转场时长 */
  transitionDurUs?: number;
  snapOff?: boolean;
  /** 预览文件：不写 = 读不动的素材才做，all 全部视频，off 不做 */
  previewSurround?: string;
  previewFiles?: "" | "all" | "off";
  /** 预览文件最多占多少 GB */
  previewLimitGB?: number;
  splashOff?: boolean;
  /** 单次 AI 生成超过这么多积分先确认，0 = 不确认 */
  confirmCost?: number;
  /** 导入时复制一份到 mediaDir\草稿名（默认关 = 直接用原位置的文件） */
  mediaCopy?: boolean;
  mediaDir?: string;
  /** 改过的快捷键，见 lib/keys.ts */
  shortcuts?: Record<string, string>;
}

/** 新建向导的选项 */
export interface ProjectOptions { name?: string; ratio: string; shortSide?: number; fps?: number; script?: string; template?: string }
export interface StorageInfo { dataDir: string; projects: number; cacheBytes: number; /** 预览文件，已算在缓存里 */ playBytes: number; aiBytes: number; uploadBytes: number; unusedBytes: number }

export interface ExportOptions {
  name?: string;
  dir?: string;
  resolution: "source" | "480" | "720" | "1080" | "1440" | "2160";
  /** 0 = 跟随工程 */
  fps: number;
  /** 画面比例，不填 = 跟随工程；只影响这次导出 */
  ratio?: string;
  /** 比例和工程不同时：裁切填满 / 完整显示 */
  fit?: "crop" | "contain";
  /** 完整显示时的空白处 */
  fill?: "black" | "blur";
  quality: "low" | "standard" | "high" | "max";
  format: "mp4" | "mov" | "mp3" | "wav" | "jianying";
  codec: "h264" | "hevc";
  hw: boolean;
  /** 剪映草稿：把素材复制进草稿文件夹 */
  copyMedia?: boolean;
  /** 复制素材时：草稿要拷去的那台电脑的剪映草稿目录 */
  draftRoot?: string;
  /** 选定区域的入点、出点（微秒）；都不填 = 整条 */
  startUs?: number;
  endUs?: number;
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
  /** 实际的画面比例，声音没有 */
  ratio?: string;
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

/** 导出页预览：换比例以后的成片大小，和按新画幅摆好文字的轨道 */
export interface ExportFrame { width: number; height: number; tracks: Track[]; notes?: string[]; /** 折行、缩小后仍放不下的文字有几条 */ longText?: number; /** 会被裁到的画中画有几段 */ cutPictures?: number }

export interface ExportInfo { jobs: ExportJob[]; defaultDir: string; hwEncoders?: string[] | null; hevc: boolean; mp3: boolean; jianyingDir?: string; jianyingApp?: boolean }

export interface SpriteRequest {
  jobId: string;
  width: number;
  height: number;
  fps: number;
  /** 选定区域导出：这之前的不用画 */
  startUs?: number;
  durationUs: number;
  groups: { key: string; clips: Clip[] }[];
}

export interface AIService { id: string; featureId?: string; name: string; tags?: string[]; price: number; unit?: string; eta?: string; local?: boolean; cloud?: boolean; available: boolean; default?: boolean; reason?: string; skill?: string; prompt?: string }
export interface SkillInfo { name: string; description: string; source: "builtin" | "user" }
export interface AICapability { id: string; name: string; icon: string; group: string; services: AIService[] }
export interface ClientPlan {
  voiceId?:string; category?:string;
  pricing?: {unit:string;points:number;basis:string;rounding:string;secondMicros?:number;ttsExtraPoints?:number;sfxExtraPoints?:number};
  hash: string; featureId: string; name: string; sort: number;
  planId: string; planName: string; summary: string; planSort: number;
  rates: { featureId: string; unit: string; micros: number }[];
}
export interface AICatalog {
  runtimeMode?:"off"|"test"|"live";runtimeRev?:number;testAccess?:boolean;
  release?: { revision: number; version: string; restricted?: boolean; plans: ClientPlan[] };
  configOffline?: boolean;
  configOwner?: string;
  /** 云端支持会看画面的多轮 Agent */
  agentTurns?: boolean;
  billingLocked?: boolean; version: string; source: string; groups: { id: string; name: string }[]; capabilities: AICapability[] }
export interface AITask {
  id: string; projectId: string; capability: string; serviceId: string; service?: string; cloud?: boolean; input?: AIInput;
  status: "queued" | "running" | "done" | "failed" | "paused"; progress: number; stage?: string; result?: any; error?: string;
  cost: number; applied?: string[]; runs: number; seq: number; createdAt: string; updatedAt: string;
}
/** 一键生成的参数（任务卡里可以改了再重新生成） */
export interface AIInput { prompt?: string; text?: string; voice?: string; speed?: number; lang?: string; atUs?: number; clipIds?: string[]; insert?: boolean; look?: string; redo?: boolean }
/** role 来自云端 /api/v1/auth/me（admin＝站长），旧云端可能不带 */
export interface CloudUser { id: string; username: string; displayName?: string; role?: string }
export interface CloudState { balanceStatus?:"loading"|"ready"|"offline"|"signedOut"|"unknown"; url: string; loggedIn: boolean; user?: CloudUser; balance?: number; error?: string; signIn?: boolean; toolbox?: boolean; toolboxUser?: { username: string; displayName?: string } }

export interface EngineEvent {
  type: string; projectId?: string; rev?: number; actor?: Actor; label?: string; ops?: Op[]; results?: OpResult[]; data?: any; at: number;
}
export interface EngineInfo { exe?: string; app: string; version: string; ffmpeg: boolean; mcp: { url: string; token: string; tools: string[] }; activeProjectId: string; settings: Settings; dataDir: string; defaultMediaDir?: string; /** 只读素材的端口 */ lanes?: string[]; workspace?: import("./workspace").Workspace }

/* ---------- 素材分析 / 分镜表（AI 粗剪） ---------- */
export interface Shot { inUs: number; outUs: number; desc?: string; tags?: string[] }
export interface SpeechSeg { startUs: number; endUs: number; text: string }
export interface MediaAnalysis {
  mediaId: string; status?: "waiting" | "running" | "paused" | "done" | "failed"; stage?: string; progress: number;
  shots?: Shot[]; speech?: SpeechSeg[]; beats?: number[]; bpm?: number; done?: string[]; skipped?: Record<string, string>;
  cost: number; error?: string;
}
export interface AnalysisState { projectId: string; running: boolean; paused: boolean; cloud: boolean; media: MediaAnalysis[]; cost: number }
export interface AnalysisEstimate { loggedIn: boolean; shots: number; speechMinutes: number; vision?: AIService; asr?: AIService; cost: number; notes?: string[]; /** 人声在本机识别，不计费 */ localSpeech?: boolean }
export interface SBPick { mediaId: string; inUs: number; outUs: number; score?: number; why?: string }
export interface SBRow {
  id: string; text: string; visual?: string; durUs: number; kind: "talk" | "broll"; pick?: SBPick; alts?: SBPick[]; locked?: boolean;
  voiceMediaId?: string; voiceText?: string; voiceUs?: number;
}
export interface Storyboard {
  projectId: string; template: string; script: string; rows: SBRow[]; voice: boolean; voiceName?: string; captions: boolean; music?: string;
  status: "draft" | "generating" | "done"; planId?: string; cost: number; notes?: string[]; updatedAt?: string;
}

/* ---------- 音乐音效（工具箱音乐音效库 + 洛雪音乐） ---------- */
export interface MusicItem { tags?:string[]; syncUs?:number; id: string; name: string; kind: string; category?: string; durationSec: number; bpm?: number; source: "library" | "lx" }
export interface MusicPage { items: MusicItem[] | null; total: number; page: number; meta: Record<string, any> }
