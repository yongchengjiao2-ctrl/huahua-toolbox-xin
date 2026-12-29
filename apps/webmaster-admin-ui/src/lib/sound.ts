/* 声音设计后台：接口、类型和价格计算。约定见 docs/sound-design/约定.md。
 * 密钥只写不读：接口只返回 hasKey，这里也不保存、不打印密钥。 */
import { ApiError, request } from "@/api/client";
import { parseMicros } from "@/lib/billing";

export type Kind = "fx" | "foley" | "music" | "voice" | "ambience";
export type Mode = "off" | "test" | "live";
export type Action = "design" | "split";
/** 单价表的一行 */
export type RateId = "base" | Kind | "split";

/** 固定顺序，和报价明细、写轨一致 */
export const KINDS: { id: Kind; name: string; desc: string }[] = [
  { id: "fx", name: "特殊音效", desc: "转场、撞击、反转" },
  { id: "foley", name: "拟音", desc: "脚步、衣料、开门" },
  { id: "music", name: "音乐", desc: "按情绪配乐" },
  { id: "voice", name: "人声", desc: "呼吸、低语、人群" },
  { id: "ambience", name: "环境声", desc: "雨夜、街道、风声" },
];
export const RATES: { id: RateId; name: string; desc: string }[] = [
  { id: "base", name: "基础价", desc: "每次生成都收，对应视频配声" },
  ...KINDS,
  { id: "split", name: "拆分声音", desc: "每条轨道" },
];
export const MODE_LABEL: Record<Mode, string> = { off: "关闭", test: "管理员测试", live: "正式运营" };
export const LIMITS: Record<Action, { min: number; max: number }> = { design: { min: 4, max: 60 }, split: { min: 2, max: 60 } };

export interface Tester {
  id: string;
  username: string;
  displayName?: string;
}
export interface SoundConfig {
  version: string;
  mode: Mode;
  testers: Tester[];
  model: string;
  hasKey: boolean;
  /** external：服务器另外接了暂存服务，不填桶也能用 */
  storage: { bucket: string; hasKey: boolean; external: boolean };
  /** 服务器给站长的提醒，如没有开启积分计费 */
  warnings: string[];
  /** 服务端认为还缺的条件；能在页面上补的由 needsOf 按编辑中的内容算 */
  missing: { code: string; message: string }[];
  /** 微积分/秒；null = 没填，0 = 免费 */
  baseMicros: number | null;
  splitMicros: number | null;
  splitOpen: boolean;
  kinds: Record<Kind, { open: boolean; micros: number | null }>;
  cost: { generateYuanPerMin: number; splitYuanPerMin: number };
}
export interface SoundSecrets {
  apiKey?: string;
  accessKey?: string;
  secretKey?: string;
}
export interface SoundCheck {
  ok: boolean;
  checked: string[];
  skipped: string[];
  message: string;
}
export type OrderStatus = "queued" | "generating" | "splitting" | "settling" | "ready" | "partial" | "failed";
export interface SoundOrder {
  jobId: string;
  requestId: string;
  userId: string;
  username: string;
  action: Action;
  kinds: Kind[];
  durationUs: number;
  status: OrderStatus;
  tracks: { kind: Kind | "full"; durationUs: number; bytes: number }[];
  /** 拆出来全静音的类：不交付、不收费，不算失败 */
  empty: Kind[];
  lines: { id: string; micros: number }[];
  reservedMicros: number;
  chargedMicros: number;
  costYuanE6: number;
  needsReview: boolean;
  error?: { code: string; message: string } | null;
  createdMs: number;
}
export type OrderFilter = "all" | "failed" | "review";
export interface SoundUsage {
  days: number;
  orders: number;
  ready: number;
  partial: number;
  failed: number;
  review: number;
  chargedMicros: number;
  refundedMicros: number;
  costYuanE6: number;
  /** 单太多，只统计了最近一部分 */
  truncated?: boolean;
}

const BASE = "/api/v1/cut/admin/sound";
const micros = (v: unknown) => (typeof v === "number" ? v : null);

/** Go 的空切片会变成 null，没存过配置时字段也可能不全：统一补齐 */
function normalize(c: SoundConfig): SoundConfig {
  return {
    ...c,
    version: String(c.version ?? ""),
    mode: c.mode || "off",
    testers: c.testers || [],
    model: c.model || "",
    hasKey: !!c.hasKey,
    storage: { bucket: c.storage?.bucket || "", hasKey: !!c.storage?.hasKey, external: !!c.storage?.external },
    warnings: c.warnings || [],
    missing: c.missing || [],
    baseMicros: micros(c.baseMicros),
    splitMicros: micros(c.splitMicros),
    splitOpen: !!c.splitOpen,
    kinds: Object.fromEntries(KINDS.map(({ id }) => [id, { open: !!c.kinds?.[id]?.open, micros: micros(c.kinds?.[id]?.micros) }])) as SoundConfig["kinds"],
    cost: { generateYuanPerMin: c.cost?.generateYuanPerMin ?? 6, splitYuanPerMin: c.cost?.splitYuanPerMin ?? 0.35 },
  };
}

const normalizeOrder = (o: SoundOrder): SoundOrder => ({ ...o, kinds: o.kinds || [], tracks: o.tracks || [], empty: o.empty || [], lines: o.lines || [] });

export const soundApi = {
  config: () => request<SoundConfig>(BASE + "/config").then(normalize),
  /** 密钥留空 = 保留原来的；version 对不上时服务端返回 409，不会覆盖别人的修改 */
  save: (c: SoundConfig, secrets: SoundSecrets = {}, confirmLive = false) => {
    const { storage } = c;
    return request<SoundConfig>(BASE + "/config", {
      method: "PUT",
      json: {
        version: c.version,
        mode: c.mode,
        model: c.model,
        baseMicros: c.baseMicros,
        splitMicros: c.splitMicros,
        splitOpen: c.splitOpen,
        kinds: c.kinds,
        cost: c.cost,
        testerIds: c.testers.map((t) => t.id),
        storage: { bucket: storage.bucket, ...(secrets.accessKey ? { accessKey: secrets.accessKey } : {}), ...(secrets.secretKey ? { secretKey: secrets.secretKey } : {}) },
        ...(secrets.apiKey ? { apiKey: secrets.apiKey } : {}),
        ...(confirmLive ? { confirmLive: true } : {}),
      },
    }).then(normalize);
  },
  check: (target: "seed" | "storage") =>
    request<SoundCheck>(BASE + "/check", { json: { target } }).then((r) => ({ ok: !!r.ok, checked: r.checked || [], skipped: r.skipped || [], message: r.message || "" })),
  /** 选测试账号：按账号、昵称或 ID 搜，最多 30 个 */
  users: (q: string) => request<{ items: Tester[] | null }>(BASE + "/users", { query: { q } }).then((r) => r.items || []),
  usage: (days: number) => request<SoundUsage>(BASE + "/usage", { query: { days } }),
  orders: async (before: string, filter: OrderFilter, limit: number) => {
    const hit = (o: SoundOrder) => filter === "all" || (filter === "failed" ? o.status === "failed" : o.needsReview);
    const rows: SoundOrder[] = [];
    let cursor = before;
    // 服务端按 state 筛；不支持筛选时逐页往前找，最多翻 10 页，next 从停下的地方接着找
    for (let i = 0; i < 10; i++) {
      const items = ((await request<{ items: SoundOrder[] | null }>(BASE + "/orders", { query: { before: cursor, limit, state: filter === "all" ? "" : filter } })).items || []).map(normalizeOrder);
      for (const o of items) {
        cursor = o.jobId;
        if (hit(o) && rows.push(o) === limit) return { rows, next: cursor };
      }
      if (items.length < limit) return { rows, next: "" };
    }
    return { rows, next: cursor };
  },
};
export const isConflict = (e: unknown) => e instanceof ApiError && e.status === 409;

/* ---------------- 编辑中的配置 ---------------- */
export interface Draft {
  mode: Mode;
  testers: Tester[];
  /** 输入框原文；空 = 没填 */
  price: Record<RateId, string>;
  open: Record<Kind | "split", boolean>;
  cost: { generate: string; split: string };
}
const show = (m: number | null) => (m == null ? "" : String(m / 1e6));

export function draftOf(c: SoundConfig): Draft {
  return {
    mode: c.mode,
    testers: c.testers,
    price: { base: show(c.baseMicros), split: show(c.splitMicros), ...(Object.fromEntries(KINDS.map(({ id }) => [id, show(c.kinds[id].micros)])) as Record<Kind, string>) },
    open: { split: c.splitOpen, ...(Object.fromEntries(KINDS.map(({ id }) => [id, c.kinds[id].open])) as Record<Kind, boolean>) },
    cost: { generate: String(c.cost.generateYuanPerMin), split: String(c.cost.splitYuanPerMin) },
  };
}

/** 服务端上限：10000 积分/秒 */
const MAX_RATE = 10_000_000_000;
/** null = 没填，undefined = 格式不对 */
export function rateOf(text: string): number | null | undefined {
  if (!text.trim()) return null;
  const v = parseMicros(text);
  return v == null || v > MAX_RATE ? undefined : v;
}
export function costOf(text: string): number | undefined {
  return /^\d{1,5}(\.\d{1,4})?$/.test(text.trim()) ? Number(text) : undefined;
}

/** 真正会对用户开放：开关打开并且填了价格 */
export const isOpen = (d: Draft, id: Kind | "split") => d.open[id] && rateOf(d.price[id]) != null;

/** 有格式错误时返回 null */
export function applyDraft(c: SoundConfig, d: Draft): SoundConfig | null {
  const r = Object.fromEntries(RATES.map(({ id }) => [id, rateOf(d.price[id])])) as Record<RateId, number | null | undefined>;
  const gen = costOf(d.cost.generate);
  const split = costOf(d.cost.split);
  if (gen === undefined || split === undefined || Object.values(r).includes(undefined)) return null;
  return {
    ...c,
    mode: d.mode,
    testers: d.testers,
    baseMicros: r.base!,
    splitMicros: r.split!,
    splitOpen: isOpen(d, "split"),
    kinds: Object.fromEntries(KINDS.map(({ id }) => [id, { open: isOpen(d, id), micros: r[id]! }])) as SoundConfig["kinds"],
    cost: { generateYuanPerMin: gen, splitYuanPerMin: split },
  };
}

/** 改了哪几处，用中文列出来 */
export function changesOf(c: SoundConfig, d: Draft): string[] {
  const b = draftOf(c);
  const out: string[] = [];
  if (b.mode !== d.mode) out.push(`模式改为${MODE_LABEL[d.mode]}`);
  const ids = (x: Draft) => x.testers.map((t) => t.id).sort().join();
  if (ids(b) !== ids(d)) out.push("测试账号");
  for (const { id, name } of RATES) {
    const [x, y] = [rateOf(b.price[id]), rateOf(d.price[id])];
    if (x !== y) out.push(`${name}单价`);
    if (id !== "base" && b.open[id] !== d.open[id]) out.push(`${d.open[id] ? "开放" : "停用"}${name}`);
  }
  if (costOf(b.cost.generate) !== costOf(d.cost.generate) || costOf(b.cost.split) !== costOf(d.cost.split)) out.push("成本单价");
  return out;
}

/* ---------------- 开放条件 ---------------- */
export interface Need {
  key: string;
  label: string;
  /** 跳到页面里的哪个元素；空 = 不是站长能在这里补的 */
  target: string;
}
/** 服务器没开积分扣费：用户用了不扣积分，接口费用照出 */
export const noBilling = (c: SoundConfig) => c.missing.some((m) => m.code === "billing");
export const storageReady = (c: SoundConfig) => c.storage.external || (!!c.storage.bucket && c.storage.hasKey);

/** 切到测试或正式前还缺什么 */
export function needsOf(c: SoundConfig, d: Draft): Need[] {
  const out: Need[] = c.missing.filter((m) => m.code === "service").map((m) => ({ key: m.code, label: m.message, target: "" }));
  if (d.mode === "live" && noBilling(c)) out.push({ key: "billing", label: "先开积分扣费", target: "" });
  if (!c.hasKey) out.push({ key: "key", label: "填 API 密钥", target: "snd-key" });
  if (!c.model) out.push({ key: "model", label: "填模型编号", target: "snd-key" });
  if (!storageReady(c)) out.push({ key: "storage", label: "配置临时存放", target: "snd-storage" });
  if (rateOf(d.price.base) == null) out.push({ key: "base", label: "填基础价", target: "snd-rate-base" });
  if (!KINDS.some(({ id }) => isOpen(d, id))) {
    const priced = KINDS.find(({ id }) => rateOf(d.price[id]) != null);
    out.push({ key: "kinds", label: "至少开放一类声音", target: priced ? `snd-open-${priced.id}` : "snd-rate-fx" });
  }
  if (d.mode === "test" && !d.testers.length) out.push({ key: "testers", label: "选测试账号", target: "snd-testers" });
  return out;
}

/* ---------------- 功能目录里的两项 ---------------- */
/** 功能目录里归声音设计页管的功能：开关、单价、模型都不在功能编辑器里改 */
export const isSoundFeature = (f: { billing?: string }) => f.billing === "sound";
/** 真实的开放状态；读不到配置（没权限或失败）时返回 null */
export function soundFeatureState(c: SoundConfig | null, featureId: string): { text: string; tone: "neutral" | "info" | "success" | "warning" } | null {
  if (!c) return null;
  if (c.mode === "off") return { text: "已关闭", tone: "neutral" };
  const open = featureId === "cut.sound.split" ? c.splitOpen && c.splitMicros != null : c.baseMicros != null && KINDS.some(({ id }) => c.kinds[id].open && c.kinds[id].micros != null);
  if (!open) return { text: "没开放", tone: "warning" };
  return c.mode === "live" ? { text: MODE_LABEL.live, tone: "success" } : { text: MODE_LABEL.test, tone: "info" };
}

/* ---------------- 价格 ---------------- */
/** 每行 ceil(单价 × 时长)，和服务端相同，全程整数 */
export const lineMicros = (rate: number, durationUs: number) => Number((BigInt(rate) * BigInt(durationUs) + 999_999n) / 1_000_000n);

export interface Preview {
  totalMicros: number;
  costYuan: number;
  lines: { id: string; name: string; micros: number }[];
}
export function previewOf(d: Draft, action: Action, kinds: Kind[], durationUs: number): Preview | null {
  const gen = costOf(d.cost.generate);
  const sep = costOf(d.cost.split);
  const base = rateOf(d.price[action === "design" ? "base" : "split"]);
  if (gen === undefined || sep === undefined || base == null || !kinds.length) return null;
  const min = durationUs / 60e6;
  if (action === "split") {
    // 每类各一行、各自取整，和服务端相同
    const lines = kinds.map((id) => ({ id, name: kindName(id), micros: lineMicros(base, durationUs) }));
    return { totalMicros: lines.reduce((n, l) => n + l.micros, 0), costYuan: sep * min * kinds.length, lines };
  }
  const lines = [{ id: "base", name: "基础价", micros: lineMicros(base, durationUs) }];
  for (const { id, name } of KINDS) {
    if (!kinds.includes(id)) continue;
    const r = rateOf(d.price[id]);
    if (r == null) return null;
    lines.push({ id, name, micros: lineMicros(r, durationUs) });
  }
  // 只选一类时直接生成，不拆，没有拆分成本
  return { totalMicros: lines.reduce((n, l) => n + l.micros, 0), costYuan: gen * min + (kinds.length > 1 ? sep * min * kinds.length : 0), lines };
}

/** 至少两位、最多六位小数的积分数 */
export const credits = (m: number) => (m / 1e6).toLocaleString("zh-CN", { minimumFractionDigits: 2, maximumFractionDigits: 6 });
/** 列表和大数字用：两位小数；不到 0.01 的照实显示 */
export const creditsShort = (m: number) => (m > 0 && m < 10_000 ? credits(m) : (m / 1e6).toLocaleString("zh-CN", { minimumFractionDigits: 2, maximumFractionDigits: 2 }));
export const yuanE6 = (v: number) => (v / 1e6).toFixed(2) + " 元";
export const seconds = (us: number) => (us / 1e6).toFixed(2) + " 秒";

/* ---------------- 订单 ---------------- */
export const ORDER_STATUS: Record<OrderStatus, { label: string; tone: "success" | "warning" | "danger" | "info" }> = {
  queued: { label: "排队中", tone: "info" },
  generating: { label: "生成中", tone: "info" },
  splitting: { label: "拆分中", tone: "info" },
  settling: { label: "结算中", tone: "info" },
  ready: { label: "成功", tone: "success" },
  partial: { label: "没拆开", tone: "warning" },
  failed: { label: "失败", tone: "danger" },
};
export const isFinished = (o: SoundOrder) => o.status === "ready" || o.status === "partial" || o.status === "failed";
export const refunded = (o: SoundOrder) => (isFinished(o) ? Math.max(0, o.reservedMicros - o.chargedMicros) : 0);
export const kindName = (id: string) => (id === "full" ? "完整音轨" : RATES.find((k) => k.id === id)?.name || id);
export const kindsText = (o: SoundOrder) => (o.action === "split" ? "拆分 · " : "") + (o.kinds.length === KINDS.length ? "五类全选" : o.kinds.map(kindName).join("、"));
