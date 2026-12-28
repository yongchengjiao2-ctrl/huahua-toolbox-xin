/**
 * 剪辑台的版面：五个版块排成一棵「左右 / 上下」相间的树。
 * 这里只算位置，不碰界面：组件一直挂在同一个地方，移动版块只是换坐标，播放器和时间线不会重新加载。
 *
 * 每一层有一个版块吃剩下的宽或高（播放器优先，其次时间线），其余的用自己的尺寸：
 * 用户拖过就用拖出来的，没拖过用默认值；播放器两边多出来的宽度分给没拖过的素材栏和属性栏。
 */
export type Pane = "lib" | "player" | "insp" | "tl" | "agent";
export type Side = "left" | "right" | "up" | "down";
export type Dir = "row" | "col";
export interface Slot { node: Pane | Split; size?: number }
export interface Split { dir: Dir; kids: Slot[] }
export interface Rect { x: number; y: number; w: number; h: number }
/** 分界线：path 是到这一层的下标，a、b 是两边的版块（收起的不算） */
export interface Bar { path: number[]; a: number; b: number; dir: Dir; rect: Rect; now: number; min: number; max: number }
export interface View { w: number; h: number; hidden?: ReadonlySet<Pane>; ratio: number; /** 素材栏正开着声音设计：没拖过宽度时加宽到约 388，窗口小就收窄 */ sound?: boolean }
export interface Solved { panes: Partial<Record<Pane, Rect>>; bars: Bar[]; sizes: Map<Split, number[]> }

export const PANES: Pane[] = ["lib", "player", "insp", "tl", "agent"];
export const PANE_NAMES: Record<Pane, string> = { lib: "素材", player: "播放器", insp: "属性", tl: "时间线", agent: "计划" };
const clamp = (n: number, lo: number, hi: number) => Math.round(Math.min(hi, Math.max(lo, n)));
/**
 * 没拖过时的尺寸 [宽, 高]，按窗口大小取，省下来的都给画面：1920 宽时素材 250、属性 317、计划 384；1280 宽时 228、264、300。
 * 228 是素材栏刚好放下两列。时间线占高度的四成，和计划面板开没开无关，开关计划时上下不动。
 */
const defaults = (v: View): Record<Pane, [number, number]> => ({
  lib: [v.sound ? clamp(v.w * 0.243, 300, 388) : clamp(v.w * 0.13, 228, 252), 260], player: [640, 360], insp: [clamp(v.w * 0.165, 264, 320), 260],
  tl: [640, clamp(v.h * 0.4, 250, 400)], agent: [clamp(v.w * 0.2, 300, 400), 320],
});
export const MIN: Record<Pane, [number, number]> = { lib: [190, 150], player: [300, 200], insp: [260, 150], tl: [420, 170], agent: [300, 200] };
/** 自动加宽的上限：横屏 / 竖屏。竖屏画面窄，两边不跟着撑得太宽 */
const ROOM: Partial<Record<Pane, [number, number]>> = { lib: [500, 320], insp: [480, 360] };
/** 播放控制 36、画面四周留白：放大到超出画布时，选框的把手落在这一圈里 */
export const STAGE_PAD = 12;
const CHROME_H = 36 + STAGE_PAD * 2;
/** 两边自动加宽时，至少给播放器留这么宽，时间码和按钮才放得全 */
const ROOMY = 420;
/** 谁来吃剩下的地方，越靠前越优先 */
const GREEDY: Pane[] = ["player", "tl", "lib", "insp", "agent"];
export const GAP = 1;

export const defaultLayout = (sizes: Partial<Record<Pane, number>> = {}): Split => ({
  dir: "row",
  kids: [
    { node: { dir: "col", kids: [{ node: { dir: "row", kids: [slot("lib", sizes.lib), { node: "player" }, slot("insp", sizes.insp)] } }, slot("tl", sizes.tl)] } },
    slot("agent", sizes.agent),
  ],
});
const slot = (node: Pane, size?: number): Slot => (size ? { node, size } : { node });

const isSplit = (n: Pane | Split): n is Split => typeof n !== "string";
export const panesIn = (n: Pane | Split): Pane[] => (isSplit(n) ? n.kids.flatMap((k) => panesIn(k.node)) : [n]);
const clone = (t: Split): Split => structuredClone(t);
const shown = (n: Pane | Split, v: View) => panesIn(n).some((p) => !v.hidden?.has(p));
const visible = (s: Split, v: View) => s.kids.map((_, i) => i).filter((i) => shown(s.kids[i].node, v));
const rank = (n: Pane | Split, v: View) => Math.min(...panesIn(n).filter((p) => !v.hidden?.has(p)).map((p) => GREEDY.indexOf(p)));
const flexOf = (s: Split, v: View) => visible(s, v).reduce((best, i) => (best < 0 || rank(s.kids[i].node, v) < rank(s.kids[best].node, v) ? i : best), -1);

function measure(n: Pane | Split, axis: Dir, v: View, of: Record<Pane, [number, number]>): number {
  if (!isSplit(n)) return of[n][axis === "row" ? 0 : 1];
  const list = visible(n, v).map((i) => measure(n.kids[i].node, axis, v, of));
  return n.dir === axis ? list.reduce((a, b) => a + b, 0) + GAP * (list.length - 1) : Math.max(...list);
}
/** 这样排，窗口放得下吗 */
export const fits = (t: Split, v: View) => measure(t, "row", v, MIN) <= v.w && measure(t, "col", v, MIN) <= v.h;

/** 每个版块、每条分界线在哪里 */
export function solve(t: Split, v: View): Solved {
  const DEFAULT = defaults(v);
  const out: Solved = { panes: {}, bars: [], sizes: new Map() };
  const walk = (n: Pane | Split, r: Rect, path: number[]) => {
    if (!isSplit(n)) { out.panes[n] = r; return; }
    const row = n.dir === "row", list = visible(n, v), flex = flexOf(n, v);
    const total = (row ? r.w : r.h) - GAP * (list.length - 1);
    const min = list.map((i) => measure(n.kids[i].node, n.dir, v, MIN));
    const size = list.map((i, k) => (i === flex ? 0 : Math.max(min[k], n.kids[i].size ?? measure(n.kids[i].node, n.dir, v, DEFAULT))));
    const f = list.indexOf(flex);
    const rest = () => total - size.reduce((a, b) => a + b, 0);
    if (row && n.kids[flex].node === "player") { // 画面用不完的宽度分给两边，每边加到上限为止
      let spare = rest() - Math.max(ROOMY, Math.ceil((r.h - CHROME_H) * v.ratio) + STAGE_PAD * 2);
      const room = list.map((i) => {
        const p = n.kids[i].node, cap = !isSplit(p) && !(p === "lib" && v.sound) && n.kids[i].size === undefined ? ROOM[p]?.[v.ratio < 1 ? 1 : 0] : undefined;
        return cap ? Math.max(0, cap - size[list.indexOf(i)]) : 0;
      });
      for (let left = room.filter(Boolean).length, order = room.map((_, k) => k).filter((k) => room[k]).sort((a, b) => room[a] - room[b]); left > 0 && spare > 0; left--) {
        const k = order.shift()!, add = Math.min(room[k], Math.floor(spare / left));
        size[k] += add;
        spare -= add;
      }
    }
    if (rest() < min[f]) { // 放不下：先从别的版块里让，都到最小还不够就按比例一起缩，谁也不会消失
      const need = min[f] - rest(), slack = size.map((s, k) => (k === f ? 0 : s - min[k])), sum = slack.reduce((a, b) => a + b, 0);
      if (need <= sum) slack.forEach((s, k) => (size[k] -= Math.ceil((need * s) / sum)));
      else {
        const all = min.reduce((a, b) => a + b, 0);
        min.forEach((m, k) => (size[k] = k === f ? 0 : Math.floor((m * total) / all)));
      }
    }
    size[f] = Math.max(0, rest());
    const full = n.kids.map(() => 0);
    list.forEach((i, k) => (full[i] = size[k]));
    out.sizes.set(n, full);
    let at = row ? r.x : r.y;
    list.forEach((i, k) => {
      walk(n.kids[i].node, row ? { x: at, y: r.y, w: size[k], h: r.h } : { x: r.x, y: at, w: r.w, h: size[k] }, [...path, i]);
      at += size[k];
      if (k < list.length - 1) {
        out.bars.push({
          path, a: i, b: list[k + 1], dir: n.dir, rect: row ? { x: at, y: r.y, w: GAP, h: r.h } : { x: r.x, y: at, w: r.w, h: GAP },
          now: size[k], min: Math.min(size[k], min[k]), max: Math.max(size[k], size[k] + size[k + 1] - min[k + 1]),
        });
        at += GAP;
      }
    });
  };
  walk(t, { x: 0, y: 0, w: v.w, h: v.h }, []);
  return out;
}

const at = (t: Split, path: number[]) => path.reduce((s, i) => s.kids[i].node as Split, t);
/** 把这一层现在的尺寸定下来，之后只动要动的那两块 */
function freeze(s: Split, sizes: number[], v: View) {
  const f = flexOf(s, v);
  s.kids.forEach((k, i) => { if (i === f) delete k.size; else if (sizes[i]) k.size = sizes[i]; });
}
/** 分界线的某一边（不写就是两边）是不是正好这个版块 */
export const touches = (t: Split, b: Bar, p: Pane, side?: "a" | "b") => (side ? [b[side]] : [b.a, b.b]).some((i) => at(t, b.path).kids[i].node === p);
/** 分界线后一块现在多大 */
export const sizeOf = (t: Split, v: View, b: Bar) => solve(t, v).sizes.get(at(t, b.path))![b.b];
/** 分界线两边叫什么，读屏用 */
export const barNames = (t: Split, b: Bar) => [b.a, b.b].map((i) => PANE_NAMES[panesIn(at(t, b.path).kids[i].node)[0]]).join("和");
/** 拖分界线：前一块变成 to 这么大，后一块补上 */
export function resize(tree: Split, v: View, bar: Bar, to: number): Split {
  const t = clone(tree), s = at(t, bar.path), sizes = solve(t, v).sizes.get(s)!;
  const both = sizes[bar.a] + sizes[bar.b];
  sizes[bar.a] = Math.round(Math.min(bar.max, Math.max(bar.min, to)));
  sizes[bar.b] = both - sizes[bar.a];
  freeze(s, sizes, v);
  return t;
}
/** 双击分界线：这一层回到自动尺寸 */
export function unsize(tree: Split, bar: Bar): Split {
  const t = clone(tree);
  for (const k of at(t, bar.path).kids) delete k.size;
  return t;
}

function find(s: Split, p: Pane, path: number[] = []): number[] | undefined {
  for (let i = 0; i < s.kids.length; i++) {
    const n = s.kids[i].node;
    if (n === p) return [...path, i];
    const hit = isSplit(n) && find(n, p, [...path, i]);
    if (hit) return hit;
  }
}
/** 去掉只剩一个的层，把同方向的层并到一起 */
function tidy(s: Split): Split {
  s.kids = s.kids.flatMap((k): Slot[] => {
    if (!isSplit(k.node)) return [k];
    const n = tidy(k.node);
    if (!n.kids.length) return [];
    if (n.kids.length === 1) {
      const only = n.kids[0].node;
      return isSplit(only) && only.dir === s.dir ? only.kids : [k.size ? { node: only, size: k.size } : { node: only }];
    }
    return n.dir === s.dir ? n.kids : [{ ...k, node: n }];
  });
  const only = s.kids.length === 1 && s.kids[0].node;
  return only && isSplit(only) ? only : s;
}
const axisOf = (side: Side): Dir => (side === "left" || side === "right" ? "row" : "col");
const after = (side: Side) => side === "right" || side === "down";

export type Drop = { to: Pane; side: Side | "swap" } | { to: "edge"; side: Side };

/** 把版块放到另一块的旁边、窗口的一整边，或者和另一块对调 */
export function move(tree: Split, v: View, pane: Pane, drop: Drop): Split {
  let t = clone(tree);
  if (drop.to === pane) return t;
  if (drop.side === "swap") {
    const a = find(t, pane)!, b = find(t, drop.to as Pane)!;
    const pa = at(t, a.slice(0, -1)), pb = at(t, b.slice(0, -1)), ia = a.at(-1)!, ib = b.at(-1)!;
    if (pa === pb) [pa.kids[ia], pa.kids[ib]] = [pa.kids[ib], pa.kids[ia]]; // 同一排：连尺寸一起换
    else {
      const { sizes } = solve(t, v), layers: [Split, number][] = [];
      const visit = (s: Split) => { layers.push([s, flexOf(s, v)]); for (const k of s.kids) if (isSplit(k.node)) visit(k.node); };
      visit(t);
      [pa.kids[ia].node, pb.kids[ib].node] = [pb.kids[ib].node, pa.kids[ia].node];
      for (const [s, f] of layers) if (sizes.has(s) && flexOf(s, v) !== f) freeze(s, sizes.get(s)!, v); // 换了谁吃剩下的地方：先定住，格子大小不变
    }
    return t;
  }
  const side = drop.side, dir = axisOf(side), rects = solve(t, v).panes;
  const from = find(t, pane)!, home = at(t, from.slice(0, -1));
  const [mine] = home.kids.splice(from.at(-1)!, 1);
  const same = drop.to !== "edge" && home.dir === dir && home.kids.some((k) => k.node === drop.to);
  t = tidy(t);
  const me: Slot = same ? mine : { node: pane };
  if (drop.to === "edge") {
    if (t.dir !== dir) t = { dir, kids: [{ node: t }] };
    t.kids.splice(after(side) ? t.kids.length : 0, 0, me);
    return tidy(t);
  }
  const path = find(t, drop.to)!, i = path.at(-1)!, host = at(t, path.slice(0, -1));
  if (host.dir === dir) host.kids.splice(after(side) ? i + 1 : i, 0, me);
  else {
    const other: Slot = { node: drop.to }, r = rects[drop.to];
    const s: Split = { dir, kids: after(side) ? [other, me] : [me, other] };
    if (r && drop.to !== "player" && pane !== "player") s.kids[1 - flexOf(s, v)].size = Math.round((dir === "row" ? r.w : r.h) / 2); // 对半分
    host.kids[i].node = s;
  }
  return tidy(t);
}

/** 键盘移动：同一排里越过旁边那块；已经到头就出去一层，放到外面那一排。没有地方可去时返回空 */
function walk(tree: Split, v: View, pane: Pane, side: Side): Split {
  const t = clone(tree), dir = axisOf(side), d = after(side) ? 1 : -1, path = find(t, pane)!;
  for (let depth = path.length - 1; depth >= 0; depth--) {
    const s = at(t, path.slice(0, depth)), i = path[depth];
    if (s.dir !== dir) continue;
    const own = depth === path.length - 1;
    if (own) {
      const list = visible(s, v), next = list[list.indexOf(i) + d];
      if (next === undefined) continue;
      const [k] = s.kids.splice(i, 1);
      s.kids.splice(next, 0, k);
      return t;
    }
    const home = at(t, path.slice(0, -1));
    home.kids.splice(path.at(-1)!, 1);
    s.kids.splice(d > 0 ? i + 1 : i, 0, { node: pane });
    return tidy(t);
  }
  return move(tree, v, pane, { to: "edge", side });
}
export function step(tree: Split, v: View, pane: Pane, side: Side): Split | undefined {
  const next = walk(tree, v, pane, side);
  return same(next, tree, v) ? undefined : next;
}

const shape = (n: Pane | Split, v: View): unknown => {
  if (!isSplit(n)) return n;
  const kids = visible(n, v).map((i) => shape(n.kids[i].node, v));
  return kids.length === 1 ? kids[0] : [n.dir, ...kids.flatMap((k) => (Array.isArray(k) && k[0] === n.dir ? k.slice(1) : [k]))];
};
/** 看起来一样：不看尺寸，也不管收起的版块在哪 */
export const same = (a: Split, b: Split, v: View) => JSON.stringify(shape(a, v)) === JSON.stringify(shape(b, v));

/** 读回保存的版面。写坏了、少了或多了版块，都当没有保存过 */
export function restore(v: unknown): Split | undefined {
  const seen: Pane[] = [];
  const node = (n: any, deep: number): Pane | Split => {
    if (typeof n === "string") {
      if (!PANES.includes(n as Pane)) throw 0;
      seen.push(n as Pane);
      return n as Pane;
    }
    if (deep > 6 || (n?.dir !== "row" && n?.dir !== "col") || !Array.isArray(n.kids) || n.kids.length < 2) throw 0;
    return { dir: n.dir, kids: n.kids.map((k: any) => ({ node: node(k?.node, deep + 1), ...(k.size > 0 && k.size < 20000 ? { size: Math.round(k.size) } : {}) })) };
  };
  try {
    const t = node(v, 0);
    return isSplit(t) && seen.length === PANES.length && new Set(seen).size === PANES.length ? t : undefined;
  } catch {
    return undefined;
  }
}
