// 光标层的状态：由引擎事件驱动，与剪辑台的主状态分开，动画过程不引起其他面板重渲染。
import { FollowGate, LAND } from "./motion.ts";

export interface CrewTarget { clipId?: string; trackId?: string; trackKind?: string; startUs: number; endUs: number; atUs: number }
export interface CrewStep { role: string; roleName: string; verb: string; from?: string; target?: CrewTarget; durationMs?: number; phase?: "travel" | "land" }

export interface Cursor extends CrewStep {
  key: string;
  /** 同工种里的序号，从 1 开始；同时有多个时才显示 */
  ordinal: number;
  born: number;
  travelMs: number;
  landed?: number;
  /** 什么时候撤走，撤走前淡出 */
  leaves?: number;
  /** 起点，第一帧时按素材卡片或落点附近算出 */
  origin?: { x: number; y: number };
  preview?: boolean;
  position?: { x: number; y: number };
}

export const crew = new Map<string, Cursor>();
export const follow = new FollowGate();

let version = 0;
const listeners = new Set<() => void>();
export const subscribe = (f: () => void) => { listeners.add(f); return () => void listeners.delete(f); };
export const snapshot = () => version;
function changed() { version++; listeners.forEach((f) => f()); }

/** 系统关掉动画、但用户在设置里要求仍然播放光标动画 */
export const FORCE_MOTION = "cut-crew-motion";
export const systemStill = () => typeof matchMedia !== "undefined" && matchMedia("(prefers-reduced-motion: reduce)").matches;
export const reducedMotion = () => systemStill() && localStorage.getItem(FORCE_MOTION) !== "1";
const still = reducedMotion;

/** 用户在执行中滚动了时间线，或者点了「恢复跟随」：让提示跟着出现、消失 */
export function userScrolled(working: boolean) {
  const was = follow.held;
  follow.userScrolled(performance.now(), working);
  if (was !== follow.held) changed();
}
export function resumeFollow() { follow.resume(); changed(); }
/** 最近一次改在哪里，恢复跟随时回到这里 */
export let lastTarget: CrewTarget | undefined;

function add(key: string, s: CrewStep, travelMs: number) {
  const used = new Set([...crew.values()].filter((c) => c.role === s.role && c.key !== key).map((c) => c.ordinal));
  let ordinal = 1;
  while (used.has(ordinal)) ordinal++;
  const c: Cursor = { ...s, key, ordinal, born: performance.now(), travelMs };
  crew.set(key, c);
  return c;
}

function leaveAfter(c: Cursor, ms: number) {
  c.leaves = performance.now() + ms;
  setTimeout(() => {
    if (crew.get(c.key) !== c) return; // 这个光标已经去做下一步
    crew.delete(c.key);
    changed();
  }, ms);
}

/** 光标出发时告诉播放器接下来要放哪段画面，它趁光标在路上先把视频读好 */
export const ahead: { want: { mediaId: string; inUs: number; durationUs?: number; at: number }[] } = { want: [] };

/** 计划的一步：travel 出发，land 写入（或失败） */
export function onPlanStep(d: CrewStep & { planId: string; cursor: number; status: string; op?: { type: string; args?: { mediaId?: string; inUs?: number; durationUs?: number; asAudio?: boolean } } }) {
  if (d.phase === "travel" && (d.op?.type === "add_clip" || d.op?.type === "add_overlay") && d.op.args?.mediaId && !d.op.args.asAudio) ahead.want = [...ahead.want.slice(-2), { mediaId: d.op.args.mediaId, inUs: d.op.args.inUs || 0, durationUs: d.op.args.durationUs, at: performance.now() }];
  if (!d.role) return;
  const key = `${d.planId}:${d.cursor}`;
  const total = d.durationMs ?? 0;
  if (d.phase === "travel") {
    add(key, d, still() ? 0 : total * LAND);
    changed();
    return;
  }
  const c = crew.get(key);
  if (!c) return;
  if (d.status === "failed") {
    crew.delete(key);
    changed();
    return;
  }
  // 换成新对象，等它停留结束再撤走；没有演示时长时也留一小会儿，看得到改在哪里
  const next = { ...c, target: d.target ?? c.target, landed: performance.now() };
  lastTarget = next.target ?? lastTarget;
  crew.set(key, next);
  leaveAfter(next, Math.max(total * (1 - LAND), still() || total === 0 ? 600 : 0));
  changed();
}

/** 外部工具直接修改时间线：事件到的时候已经写入，光标快速落到位 */
export function onDirectEdit(owner: string, slot: number, s: CrewStep) {
  if (!s?.role) return;
  const c = add(`mcp:${owner}:${slot}`, s, still() ? 0 : 160);
  c.landed = c.born + c.travelMs;
  lastTarget = s.target ?? lastTarget;
  leaveAfter(c, 900);
  changed();
}

/** 计划结束或切换草稿：撤走还在路上的光标。正在停留的自然结束 */
export function clearCrew(planId?: string, keepLanded = false) {
  let n = 0;
  for (const [k, c] of crew) {
    if (planId && !k.startsWith(planId + ":")) continue;
    if (keepLanded && c.landed !== undefined) continue;
    crew.delete(k);
    n++;
  }
  if (n) changed();
}

/** 时间线告诉光标层：轨道在哪、现在滚到哪。放在模块变量里，读取时总是最新的 */
export interface TimelineProbe {
  scroller: HTMLElement;
  canvas: HTMLElement;
  rows: { track: { id: string; kind: string; main?: boolean }; y: number; h: number }[];
  pad: number;
  ruler: number;
}
export const timeline: { current?: TimelineProbe } = {};

/** 跟随执行要缩放时，顺便告诉时间线缩完停在哪，同一帧里一起生效 */
export const afterZoom: { scroll?: number } = {};

// Preview cursors inspect existing clips or imported media; they do not
// emit landing events, move the playhead or compete with an approved plan.
export function previewDialogCrew(owner: string, steps: CrewStep[], travelMs: number) {
  if (still() || [...crew.values()].some(c => !c.preview)) {
    clearCrew(owner);
    return;
  }
  const keys = new Set<string>();
  steps.forEach((s, i) => {
    const key = `${owner}:${i}`;
    keys.add(key);
    const previous = crew.get(key)?.position;
    const c = add(key, s, travelMs);
    c.preview = true;
    c.origin = previous;
  });
  for (const key of crew.keys()) if (key.startsWith(owner + ":") && !keys.has(key)) crew.delete(key);
  changed();
}
