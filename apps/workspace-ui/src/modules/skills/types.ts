export type SkillKind = "skill" | "workflow_sop";

export interface SOPStep {
  stepNo: number;
  title: string;
  role?: string;
  inputSpec?: string;
  actionDetail?: string;
  outputSpec?: string;
  qualityGate?: string;
  recommendedModel?: string;
}

export interface CanvasTemplateNode {
  id: string;
  kind: string;
  title: string;
  prompt?: string;
  selectedModel?: string;
  outputModel?: string;
  x?: number;
  y?: number;
}

export interface CanvasTemplateEdge {
  id?: string;
  fromId: string;
  toId: string;
  label?: string;
}

export interface SkillItem {
  id: string;
  name: string;
  slug?: string;
  kind: SkillKind | string;
  category: string;
  purpose: string;
  usageGuide?: string;
  sopSteps?: SOPStep[];
  promptTemplate?: string;
  canvasNodes?: CanvasTemplateNode[];
  canvasEdges?: CanvasTemplateEdge[];
  tags?: string[];
  version?: string;
  authorId?: string;
  authorName?: string;
  visibility?: "public" | "team" | "paid_cloud_only" | string;
  builtIn?: boolean;
  downloads: number;
  importsCount: number;
  likes: number;
  createdAt?: string;
  updatedAt?: string;
}

export interface SkillCategorySummary {
  name: string;
  totalCount: number;
  skillCount?: number;
  sopCount?: number;
}

export interface CollabRoomSummary {
  id: string;
  name?: string;
}

export interface CanvasImportResult {
  skillId?: string;
  skillName?: string;
  targetRoomId?: string;
  nodes?: any[];
  edges?: any[];
  importedToRoom?: boolean;
  syncedToYingce?: boolean;
  yingcePackagePath?: string;
  yingceSyncedPaths?: string[];
  yingceSyncWarning?: string;
  importsCount?: number;
}

export interface YingceSyncStatus {
  detected: boolean;
  primaryDir: string;
  detectedDirs?: string[];
  existingPkgCount: number;
}

export interface AIToolTarget {
  id: string;
  name: string;
  description: string;
  skillsDir: string;
  detected: boolean;
  kind: "disk" | "yingce" | "prompt" | string;
}

export interface AIToolInstallOutcome {
  targetId: string;
  targetName: string;
  ok: boolean;
  installedDir?: string;
  filesWritten?: number;
  error?: string;
}

export interface AIToolInstallResult {
  skillId: string;
  skillName: string;
  slug: string;
  installedAt: string;
  succeededCount: number;
  totalTargets: number;
  outcomes: AIToolInstallOutcome[];
  promptBundle: string;
}

export type SkillViewMode = "grid" | "list";

export const DEFAULT_SKILL_CATEGORIES = [
  "分镜剧本",
  "打戏提示词",
  "角色一致性",
  "视频生图工作流",
  "剪辑成片SOP",
  "海外漫剧规范",
  "通用工具",
];
