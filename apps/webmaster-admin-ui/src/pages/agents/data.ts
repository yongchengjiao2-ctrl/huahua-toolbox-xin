/* Agent Skill 页的数据：状态、成本与任务来自 webmaster/agent-skills；编辑沿用 edit-skills、model-binding、workflows 三个现有接口 */
import { request } from "@/api/client";

export const FEATURE = "cut.agent";
const ADMIN = "/api/v1/cut/admin/";

export type Status = "draft" | "pilot" | "published" | "changed";
export interface Tool {
  name: string;
  label: string;
  craft: string;
  readOnly: boolean;
}
export interface Pricing {
  unit: "free" | "call" | "minute" | "second";
  points: number;
  basis: "input" | "output";
  rounding: "ceil" | "exact";
  secondMicros?: number;
}
export interface Usage {
  tasks: number;
  applied: number;
  running: number;
  calls: number;
  images: number;
  costMicros: number;
  unpricedCalls: number;
  unpaidTasks: number;
  unpaidCostMicros: number;
}
export interface Source {
  name: string;
  url?: string;
  revision?: string;
  sha256?: string;
}
export interface AgentSkill {
  id: string;
  name: string;
  summary: string;
  version: number;
  enabled: boolean;
  preset: boolean;
  tools: string[];
  legacyTools: boolean;
  license?: string;
  source?: Source;
  pricing?: Pricing;
  /** 自带 Skill 还没定价时，表单里先填的价 */
  suggested?: Pricing;
  bound: boolean;
  model?: string;
  modelName?: string;
  channel?: string;
  servicePoints?: number;
  costKnown: boolean;
  apis: { label: string; path: string }[];
  status: Status;
  issue?: string;
  selected: boolean;
  publishedVersion?: number;
  usage: Usage;
}
export interface AgentTask {
  taskId: string;
  skillId: string;
  userId?: string;
  state: string;
  error?: string;
  testAccess?: boolean;
  confirmedAt: string;
  heldMicros: number;
  chargedMicros: number;
  releasedMicros: number;
  calls: number;
  images: number;
  costMicros: number;
  unpricedCalls: number;
  stoppable: boolean;
}
export interface AgentPage {
  items: AgentSkill[];
  tasks: AgentTask[];
  taskTotal: number;
  tools: Tool[];
  licenses: Record<string, string>;
}

/** edit-skills 里的一条；未列出的字段原样带回 */
export interface SkillRecord {
  id: string;
  featureId?: string;
  layer?: string;
  name: string;
  summary: string;
  description?: string;
  prompt: string;
  category: string;
  sort: number;
  enabled: boolean;
  selected?: boolean;
  pricing?: Pricing;
  tools?: string[];
  license?: string;
  source?: Source;
  [k: string]: unknown;
}
export interface SkillCatalog {
  rev: number;
  skills: SkillRecord[];
  notice?: string;
}
export interface FlowStep {
  id: string;
  featureId: string;
  skillId?: string;
  primary: Record<string, string>;
  onFailure: string;
  [k: string]: unknown;
}
export interface Flow {
  featureId: string;
  planId: string;
  revision?: number;
  steps: FlowStep[];
  [k: string]: unknown;
}
export interface Check {
  key: string;
  label: string;
  level: "ok" | "warn" | "fail";
  detail: string;
}

export const loadAgents = () => request<AgentPage>("/api/v1/webmaster/agent-skills");
export const stopTask = (taskId: string) => request<{ releasedMicros: number; settled: boolean; notice?: string }>("/api/v1/webmaster/agent-skills/stop", { json: { taskId } });
export const loadCatalog = () => request<SkillCatalog>(ADMIN + "edit-skills");
export const saveSkill = (rev: number, skill: SkillRecord) => request<SkillCatalog>(ADMIN + "edit-skills?draft=1", { method: "PUT", json: { rev, skill } });
export const checkSkill = (id: string) => request<{ items: Check[] }>(ADMIN + "edit-skills", { query: { check: id } }).then((r) => r.items);
export const loadFlows = () => request<{ items: Flow[] | null; issues: Record<string, string> }>(ADMIN + "workflows", { query: { featureId: FEATURE } });
export const saveFlow = (flow: Flow) => request<Flow & { notice?: string }>(ADMIN + "workflows", { method: "PUT", json: flow });
export const loadChannels = () => request<{ items: unknown[] }>(ADMIN + "channels").then((r) => r.items || []);
export const loadRoutes = () => request<{ routes: unknown[] }>(ADMIN + "routes").then((r) => r.routes || []);
export const bindModel = (binding: unknown) => request<{ target: Record<string, string> }>(ADMIN + "model-binding", { method: "PUT", json: binding });

export const STATUS: Record<Status, { label: string; tone: "neutral" | "info" | "success" | "warning" }> = {
  draft: { label: "草稿", tone: "neutral" },
  pilot: { label: "灰度", tone: "info" },
  published: { label: "已发布", tone: "success" },
  changed: { label: "有未发布的修改", tone: "warning" },
};
export const TASK_STATE: Record<string, { label: string; tone: "neutral" | "info" | "success" | "warning" | "danger" }> = {
  confirmed: { label: "待执行", tone: "info" },
  queued: { label: "排队中", tone: "info" },
  running: { label: "进行中", tone: "info" },
  ready: { label: "待用户应用", tone: "warning" },
  applied: { label: "已完成", tone: "success" },
  failed: { label: "失败", tone: "danger" },
  cancelled: { label: "已中止", tone: "neutral" },
  timed_out: { label: "超时", tone: "danger" },
  expired: { label: "过期未应用", tone: "neutral" },
  interrupted: { label: "已中断", tone: "danger" },
};

/** 站长看名称，悬停看模型 ID */
export const modelText = (v: { modelName?: string; model?: string }) => v.modelName || v.model || "";

/** 元的百万分之一 → ¥；小额保留到 4 位 */
export const money = (micros: number) => "¥" + (micros / 1e6).toLocaleString("zh-CN", { minimumFractionDigits: 2, maximumFractionDigits: 4 });
export function costText(micros: number, calls: number, unpriced: number) {
  if (!calls) return "没有调用";
  if (unpriced >= calls) return "未填成本价";
  return money(micros) + (unpriced ? `（另有 ${unpriced} 次未填成本价）` : "");
}
export function priceText(v: { pricing?: Pricing; servicePoints?: number; bound?: boolean }) {
  const p = v.pricing;
  if (!p) return v.bound ? `${v.servicePoints ?? 0} 积分/次（服务单价）` : "未定价";
  if (p.unit === "free") return "免费";
  if (p.unit === "second") return `${(p.secondMicros || 0) / 1e6} 积分/秒`;
  if (p.unit === "minute") return `${p.points} 积分/分钟（${BASIS[p.basis]}${p.rounding === "exact" ? "，按实际秒数" : ""}）`;
  return `${p.points} 积分/次`;
}
export const BASIS: Record<Pricing["basis"], string> = { output: "按时间线时长", input: "按素材时长" };
/** 3 分 20 秒要付多少，给站长核对 */
export function priceExample(points: number, rounding: Pricing["rounding"]) {
  return rounding === "exact" ? `3 分 20 秒按实际时长，付 ${Math.round((points * 200) / 0.6) / 100} 积分` : `3 分 20 秒按 4 分钟，付 ${points * 4} 积分`;
}
