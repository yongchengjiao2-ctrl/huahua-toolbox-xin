export type HuahuaGlobalRailTab =
  | "create"
  | "projects"
  | "free-canvas"
  | "canvas-editor"
  | "assets"
  | "skills"
  | "history";

export type ProjectDetailTab =
  | "overview"
  | "chapters"
  | "storyboard"
  | "canvases"
  | "edit-cut"
  | "assets"
  | "settings";

export interface DramaStylePreset {
  id: string;
  name: string;
  badge: string;
  medium: string;
  era: string;
  promptBlock: string;
  accentColor: string;
}

export interface ExtractionTemplateSpec {
  id: "original" | "four-panel" | "side-portrait" | string;
  name: string;
  shortName: string;
  layoutBadge: string;
  description: string;
  systemPrompt: string;
}

export interface StoryboardTemplateSpec {
  schemaVersion: number;
  id: string;
  name: string;
  version: string;
  singleModelCall: boolean;
  assetReferencePolicy: string;
  timeLabel: string;
  content: string;
}

export interface WorkshopOptionMeta {
  id: string;
  label: string;
  description?: string;
}

export interface StudioTemplatesPayload {
  ok: boolean;
  stylePresets: DramaStylePreset[];
  extractionTemplates: ExtractionTemplateSpec[];
  storyboardTemplate: StoryboardTemplateSpec;
  workshop: {
    modes: WorkshopOptionMeta[];
    adaptations: WorkshopOptionMeta[];
    languages: WorkshopOptionMeta[];
    formats: WorkshopOptionMeta[];
    englishSampleFormat: string;
  };
  materialTypes: Record<string, string>;
  shotTableFields: string[];
  shotTableWidths: number[];
}

export interface DramaProjectStats {
  chapterCount: number;
  screenplayReadyCount: number;
  confirmedAssetCount: number;
  pendingCandidateCount: number;
  materialCount: number;
  shotCount: number;
  storyboardImageCount: number;
  videoReadyShotCount: number;
  linkedCanvasCount: number;
}

export interface DramaProjectView {
  id: string;
  ownerId: string;
  name: string;
  description: string;
  aspectRatio: "9:16" | "16:9" | "1:1" | string;
  stylePresetId: string;
  customStylePrompt?: string;
  coverUrl?: string;
  defaultTextModel: string;
  defaultImageModel: string;
  defaultVideoModel: string;
  status: "active" | "archived" | string;
  styleProfile: string;
  stats: DramaProjectStats;
  createdAt: string;
  updatedAt: string;
}

export interface DramaChapter {
  id: string;
  projectId: string;
  position: number;
  title: string;
  summary?: string;
  sourceText: string;
  screenplayText: string;
  rhythmPlan?: string;
  previousSourceText?: string;
  previousScreenplayText?: string;
  shotTableRows?: string[][];
  shotTableWidths?: number[];
  createdAt: string;
  updatedAt: string;
}

export interface MaterialRevision {
  revision: number;
  title: string;
  content: string;
  updatedAt: string;
}

export interface ConfirmedMaterial {
  id: string;
  projectId: string;
  type: "character" | "setting" | "outline" | "episode" | "rule" | string;
  title: string;
  content: string;
  enabled: boolean;
  revision: number;
  revisions?: MaterialRevision[];
  sourceConversationId?: string;
  sourceMessageId?: string;
  updatedAt: string;
}

export interface AssetCandidate {
  id: string;
  projectId: string;
  chapterId: string;
  category: "character" | "scene" | "prop" | string;
  templateId: string;
  name: string;
  aliases?: string[];
  role?: string;
  appearance?: string;
  physique?: string;
  clothing?: string;
  personality?: string;
  props?: string;
  description?: string;
  consistencyPrompt?: string;
  multiViewPrompt?: string;
  prompt: string;
  voiceLanguage?: string;
  voiceAge?: string;
  voiceTimbre?: string;
  sourceFacts?: string;
  suggestions?: string;
  quote?: string;
  status: "pending" | "confirmed" | "merged" | "rejected" | string;
  confirmedAssetId?: string;
  createdAt: string;
}

export interface AssetVersion {
  version: number;
  label: string;
  prompt: string;
  consistencyPrompt?: string;
  mediaUrl?: string;
  producedModel?: string;
  taskId?: string;
  voiceAssetId?: string;
  voiceName?: string;
  voiceSampleUrl?: string;
  voiceTimbre?: string;
  voicePerformanceNote?: string;
  createdAt: string;
}

export interface ProjectAsset {
  id: string;
  projectId: string;
  folder: string;
  category: "character" | "scene" | "prop" | "other" | string;
  templateId?: string;
  name: string;
  aliases?: string[];
  role?: string;
  appearance?: string;
  physique?: string;
  clothing?: string;
  personality?: string;
  props?: string;
  description?: string;
  consistencyPrompt?: string;
  prompt: string;
  coverUrl?: string;
  voiceAssetId?: string;
  voiceName?: string;
  voiceSampleUrl?: string;
  voiceLanguage?: string;
  voiceAge?: string;
  voiceTimbre?: string;
  voicePerformanceNote?: string;
  currentVersion: number;
  versions: AssetVersion[];
  createdAt: string;
  updatedAt: string;
}

export interface ShotBoundAsset {
  assetId: string;
  assetName: string;
  category: string;
  assetVersion: number;
  coverUrl?: string;
  prompt?: string;
}

export interface ShotRevision {
  revision: number;
  script: string;
  note?: string;
  createdAt: string;
}

export type ShotStage = "storyboard" | "previz" | "video";

export interface ShotArtifact {
  id: string;
  stage: ShotStage | string;
  version: number;
  taskId?: string;
  prompt: string;
  selectedModel: string;
  producedModel: string;
  mediaUrl: string;
  aspectRatio?: string;
  durationSec?: number;
  settledMicros?: number;
  waived?: boolean;
  createdAt: string;
}

export interface DramaShot {
  id: string;
  projectId: string;
  chapterId: string;
  seqNo: number;
  shotNo: number;
  position: number;
  title: string;
  durationSec: number;
  cumulativeSec: number;
  aspectRatio: string;
  cameraSize: string;
  cameraAngle: string;
  cameraMovement: string;
  lighting: string;
  actionNote: string;
  dialogue: string;
  soundEffect: string;
  transitionNote: string;
  nineGridNote: string;
  spatialAscii: string;
  script: string;
  pureVideoPrompt: string;
  selectedImageModel: string;
  selectedVideoModel: string;
  boundAssets: ShotBoundAsset[];
  ambiguousAssetWarning?: string;
  revisions?: ShotRevision[];
  artifacts: Record<string, ShotArtifact[]>;
  activeArtifactIds: Record<string, string>;
  dialogueAudioUrl?: string;
  createdAt: string;
  updatedAt: string;
}

export interface StudioCanvasView {
  roomId: string;
  name: string;
  ownerId: string;
  nodeCount: number;
  edgeCount: number;
  projectId?: string;
  projectName?: string;
  isPrimaryProjectCanvas?: boolean;
  chapterIds?: string[];
  chapterTitles?: string[];
  starred?: boolean;
  trashed?: boolean;
  updatedAt: string;
}

export interface LinkedCanvasContextPayload {
  ok: boolean;
  linked: boolean;
  roomId: string;
  project?: DramaProjectView;
  chapters?: DramaChapter[];
  assets?: ProjectAsset[];
  chapterIds?: string[];
}

export interface ProjectDetailPayload {
  ok: boolean;
  project: DramaProjectView;
  chapters: DramaChapter[];
  materials: ConfirmedMaterial[];
  candidates: AssetCandidate[];
  assets: ProjectAsset[];
  shots: DramaShot[];
  canvases: StudioCanvasView[];
}

export interface DiffLine {
  kind: "same" | "added" | "removed";
  text: string;
}

export interface WorkshopJobResult {
  chapterId: string;
  chapterTitle: string;
  number: number;
  isNewChapter: boolean;
  beforeText: string;
  afterText: string;
  continuity: string;
  diff: DiffLine[];
}

export interface CreationMessage {
  id: string;
  role: "user" | "assistant";
  modality: "text" | "image" | "video" | "audio";
  content: string;
  mediaUrl?: string;
  selectedModel?: string;
  producedModel?: string;
  taskId?: string;
  skillNames?: string[];
  settledMicros?: number;
  waived?: boolean;
  createdAt: string;
}

export interface CreationConversation {
  id: string;
  ownerId: string;
  projectId?: string;
  chapterId?: string;
  title: string;
  skillIds?: string[];
  messages: CreationMessage[];
  createdAt: string;
  updatedAt: string;
}

export interface HistoryJumpTarget {
  jumpKind:
    | "canvas_node"
    | "shot_workbench"
    | "chapter_editor"
    | "project_asset"
    | "conversation"
    | "archived_canvas"
    | string;
  label: string;
  projectId?: string;
  projectName?: string;
  chapterId?: string;
  chapterTitle?: string;
  shotId?: string;
  shotTitle?: string;
  stage?: ShotStage | string;
  canvasId?: string;
  canvasName?: string;
  canvasDeleted?: boolean;
  nodeId?: string;
  assetId?: string;
  conversationId?: string;
}

export interface UnifiedHistoryItem {
  id: string;
  taskId: string;
  modality: "text" | "image" | "video" | "audio" | string;
  sourceType: string;
  sourceBadge: string;
  title: string;
  prompt: string;
  selectedModel: string;
  producedModel: string;
  status: string;
  mediaUrl?: string;
  textPreview?: string;
  aspectRatio?: string;
  durationSec?: number;
  reservedMicros: number;
  settledMicros: number;
  refundedMicros: number;
  waived: boolean;
  billingLabel: string;
  jump: HistoryJumpTarget;
  createdAt: string;
}
