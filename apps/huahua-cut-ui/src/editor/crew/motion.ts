// 光标的纯计算：曲线、标签避让、跟随节流。参数照 docs/agent-edit/附录2-参数登记表.md 的 4.2、4.3。
export const LAND = 0.78; // 单步的 78% 移动，剩下停留
export const BOX_MS = 320; // 落点高亮
export const RING_MS = 360; // 落点圆圈
export const FOLLOW_GAP_MS = 280;
export const USER_SCROLL_MS = 1700;
export const LABEL_MAX = 145;

export type CursorStyle = "arrow" | "compact" | "crosshair";
export const CURSOR_SIZE: Record<CursorStyle, [number, number]> = { arrow: [19, 24], compact: [12, 16], crosshair: [19, 19] };

export const ROLE_COLORS: Record<string, string> = {
  media: "rgb(26 179 219)",
  edit: "rgb(250 120 89)",
  sound: "rgb(41 196 130)",
  color: "rgb(179 117 245)",
  title: "rgb(232 158 43)",
  caption: "rgb(194 196 51)",
  deliver: "rgb(245 107 168)",
};

/** 工种颜色。时间线光标、计划卡步骤都从这里取，不要再按光标序号上色 */
export const roleColor = (role?: string): string => (role && ROLE_COLORS[role]) || "rgb(154 154 150)";

function bezierAt(a: number, b: number, t: number) {
  const u = 1 - t;
  return 3 * u * u * t * a + 3 * u * t * t * b + t * t * t;
}

/** cubic-bezier(.25,.82,.35,1) */
export function ease(x: number): number {
  if (x <= 0) return 0;
  if (x >= 1) return 1;
  let lo = 0, hi = 1;
  for (let i = 0; i < 24; i++) {
    const m = (lo + hi) / 2;
    if (bezierAt(0.25, 0.35, m) < x) lo = m;
    else hi = m;
  }
  return bezierAt(0.82, 1, (lo + hi) / 2);
}

type Point = { x: number; y: number };
/** 走一道浅弧而不是直线；side 决定往哪边弯，几个光标不会挤在同一条线上 */
export function arc(from: Point, to: Point, e: number, side: number): Point {
  const dx = to.x - from.x, dy = to.y - from.y, len = Math.hypot(dx, dy) || 1;
  const bend = Math.min(70, len * 0.13) * Math.sin(Math.PI * e) * side;
  return { x: from.x + dx * e - (dy / len) * bend, y: from.y + dy * e + (dx / len) * bend };
}

/** 拖尾：光标在过去这段时间里走过的路，头粗尾细 */
export const TRAIL_MS = 280;
export const TRAIL_POINTS = 26;
/** 撤走前淡出 */
export const LEAVE_MS = 90;

/** 前 12% 从透明度 .35 到 1 */
export const fadeIn = (x: number) => (x >= 0.12 ? 1 : 0.35 + (0.65 * Math.max(0, x)) / 0.12);

export interface Box { x: number; y: number; w: number; h: number }
const hit = (a: Box, b: Box) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;

/**
 * 标签避让：依次放到光标右下方，碰到已放的标签就往下挪，下面没地方了往上找；靠右边缘时翻到左侧。
 * 返回与输入同序的左上角坐标。
 */
export function placeLabels(items: { x: number; y: number; w: number; h: number; dx: number; dy: number }[], width: number, height: number): Box[] {
  const placed: Box[] = [];
  return items.map((it) => {
    let x = it.x + it.dx;
    if (x + it.w > width - 4) x = it.x - it.w - 6;
    x = Math.max(4, Math.min(x, width - it.w - 4));
    const start = Math.max(4, Math.min(it.y + it.dy, height - it.h - 4));
    const scan = (from: number, dir: 1 | -1): Box | undefined => {
      const box = { x, y: from, w: it.w, h: it.h };
      for (let guard = 0; guard <= placed.length; guard++) {
        const other = placed.find((p) => hit(box, p));
        if (!other) return box;
        box.y = dir > 0 ? other.y + other.h + 2 : other.y - it.h - 2;
        if (box.y < 0 || box.y + it.h > height) return undefined;
      }
      return undefined;
    };
    const box = scan(start, 1) ?? scan(start, -1) ?? { x, y: start, w: it.w, h: it.h };
    placed.push(box);
    return box;
  });
}

/** 滚多少才看得全这一行；本来就看得全时原样返回。只滚刚好够的距离，上下几条轨道轮着落时不来回跳 */
export function scrollFor(row: { y: number; h: number }, top: number, height: number, ruler: number) {
  if (row.y < top + ruler) return Math.max(0, row.y - ruler);
  if (row.y + row.h > top + height) return Math.max(0, Math.min(row.y - ruler, row.y + row.h - height + 6));
  return top;
}

/** 自动跟随：两次至少隔 280 毫秒；用户自己滚动后停 1700 毫秒。执行中滚动的，一直停到点「恢复跟随」或下一次剪辑开始 */
export class FollowGate {
  private last: Record<string, number> = {};
  private user = -Infinity;
  private job = "";
  held = false;
  userScrolled(now: number, working = false) { this.user = now; if (working) this.held = true; }
  /** 播放头想跳到哪：刚放上去的画面。由播放器在上一帧画好以后再跳，不然一直在跳、画面永远解不出来 */
  to?: number;
  /** 这一批开始前播放头在哪，撤回时放回去 */
  private home?: { job: string; us: number };
  leaveHome(job: string, us: number) { if (this.home?.job !== job) this.home = { job, us }; }
  backHome(job: string): number | undefined {
    const h = this.home;
    this.to = undefined;
    if (h?.job !== job || this.held) return;
    this.home = undefined;
    return h.us;
  }
  resume() { this.held = false; this.user = -Infinity; this.last = {}; }
  /** 换了一次剪辑：重新跟随 */
  begin(job: string) { if (job !== this.job) { this.job = job; this.held = false; } }
  /** 时间线滚动和播放头各算各的间隔，不然播放头一动，时间线就跟不上了 */
  /** 用户正按着鼠标（拖片段、拖滚动条）：不管按多久都不抢 */
  pressed = false;
  /** 现在能不能替用户滚动；不算两次之间的间隔 */
  free(now: number) { return !this.held && !this.pressed && now - this.user >= USER_SCROLL_MS; }
  /** 片段落下时为它滚过一次，光标那边隔一会儿再滚 */
  moved(now: number) { this.last.view = now; }
  allow(now: number, who: "view" | "playhead" = "view"): boolean {
    if (!this.free(now) || now - (this.last[who] ?? -Infinity) < FOLLOW_GAP_MS) return false;
    this.last[who] = now;
    return true;
  }
}
