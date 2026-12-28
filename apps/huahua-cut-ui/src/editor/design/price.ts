// 本地估价：拖动时马上能看到，松手后以服务端报价为准。单位是微积分，1 积分 = 1,000,000。
import type { Kind } from "./kinds";

export type Action = "design" | "split";
export interface Config {
  version: string; mode: string; open: boolean; reason: string; minDesignUs: number; minSplitUs: number; maxUs: number;
  baseMicros: number | null; splitMicros: number | null; splitOpen: boolean;
  kinds: { id: Kind; name: string; open: boolean; micros: number | null }[];
  discountPpm: number; balanceMicros: number | null; loggedIn: boolean; online: boolean;
}
export interface Line { id: string; micros: number }

/** 每行单独向上取整：ceil(单价 × 时长 / 1 秒) */
export const lineMicros = (micros: number, durationUs: number) => Number((BigInt(micros) * BigInt(Math.max(0, Math.round(durationUs))) + 999_999n) / 1_000_000n);
export const kindRate = (c: Config | undefined, k: Kind) => c?.kinds.find((x) => x.id === k)?.micros ?? null;
export const kindOpen = (c: Config | undefined, k: Kind, action: Action) =>
  !!c && (action === "split" ? c.splitOpen && c.splitMicros != null : !!c.kinds.find((x) => x.id === k)?.open && kindRate(c, k) != null);

export function estimate(c: Config | undefined, action: Action, kinds: Kind[], durationUs: number) {
  if (!c || !kinds.length || (action === "split" ? c.splitMicros : c.baseMicros) == null) return undefined;
  const lines: Line[] = action === "split"
    ? [{ id: "split", micros: lineMicros(c.splitMicros! * kinds.length, durationUs) }]
    : [{ id: "base", micros: lineMicros(c.baseMicros!, durationUs) }, ...kinds.map((k) => ({ id: k, micros: lineMicros(kindRate(c, k) ?? 0, durationUs) }))];
  const totalMicros = lines.reduce((n, l) => n + l.micros, 0), ppm = c.discountPpm > 0 ? Math.min(1_000_000, c.discountPpm) : 1_000_000;
  return { lines, totalMicros, payableMicros: Number((BigInt(totalMicros) * BigInt(ppm)) / 1_000_000n), tracks: tracksOf(action, kinds.length) };
}
/** 多类时多一条完整音轨；只选一类、或拆分时，选几条就是几条 */
export const tracksOf = (action: Action, n: number) => (action === "design" && n > 1 ? n + 1 : n);

/** 20.92 */
export const pts = (micros: number) => (micros / 1e6).toFixed(2);
/** 单价：0.3，不补零 */
export const rate = (micros: number) => String(Number((micros / 1e6).toFixed(4)));
