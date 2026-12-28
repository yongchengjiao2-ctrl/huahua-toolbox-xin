// 时间线分类：视频、原声、音乐、音效、字幕、贴纸、特效、滤镜、转场各有自己的颜色和图标。
// 颜色写在 packages/huahua-ui/src/tokens.css 的 --hh-lane-*，图标在这里，时间线画布和轨道头共用。
import type { Clip, Media, Track } from "@/lib/types";

export type Lane = "video" | "voice" | "music" | "sfx" | "caption" | "sticker" | "effect" | "filter" | "transition" | "foley" | "ambience" | "full";
export const LANE_NAMES: Record<Lane, string> = {
  video: "画面", voice: "原声", music: "音乐", sfx: "音效", caption: "字幕", sticker: "贴纸", effect: "特效", filter: "滤镜", transition: "转场", foley: "拟音", ambience: "环境声", full: "完整音轨",
};
export const LANES = Object.keys(LANE_NAMES) as Lane[];
export const SOUND_LANES: Lane[] = ["full", "sfx", "foley", "music", "voice", "ambience"];
/** 声音设计的类别 → 时间线分类 */
const KIND_LANE: Record<string, Lane> = { full: "full", fx: "sfx", foley: "foley", music: "music", voice: "voice", ambience: "ambience" };
export const laneOfKind = (kind?: string): Lane | undefined => (kind && Object.hasOwn(KIND_LANE, kind) ? KIND_LANE[kind] : undefined);

const circle = (x: number, y: number, r: number) => `M${x - r} ${y}a${r} ${r} 0 1 0 ${2 * r} 0a${r} ${r} 0 1 0 ${-2 * r} 0z`;
/** 24×24 的线条图标 */
export const LANE_PATHS: Record<Lane, string> = {
  video: "M3 5h18v14H3zM8 5v14M16 5v14",
  voice: "M12 3a3 3 0 0 0-3 3v6a3 3 0 0 0 6 0V6a3 3 0 0 0-3-3zM5 11a7 7 0 0 0 14 0M12 18v3",
  music: `M9 18V5l11-2v13${circle(6, 18, 3)}${circle(17, 16, 3)}`,
  sfx: "M3 10v4M7.5 6v12M12 3v18M16.5 7v10M21 10v4",
  caption: "M5 7V4h14v3M12 4v16M9 20h6",
  sticker: `${circle(12, 12, 9)}M8 14a4.5 4.5 0 0 0 8 0M9 9v.5M15 9v.5`,
  effect: "M12 3l2.2 6.8L21 12l-6.8 2.2L12 21l-2.2-6.8L3 12l6.8-2.2z",
  filter: `${circle(12, 8.5, 5)}${circle(8, 15, 5)}${circle(16, 15, 5)}`,
  transition: "M3 5l18 14V5L3 19z",
  foley: "M4 16v-2.38C4 11.5 2.97 10.5 3 8c.03-2.72 1.49-6 4.5-6C9.37 2 10 3.8 10 5.5c0 3.11-2 5.66-2 8.68V16a2 2 0 1 1-4 0zM20 20v-2.38c0-2.12 1.03-3.12 1-5.62-.03-2.72-1.49-6-4.5-6C14.63 6 14 7.8 14 9.5c0 3.11 2 5.66 2 8.68V20a2 2 0 1 0 4 0zM16 17h4M4 13h4",
  ambience: "M12.8 19.6A2 2 0 1 0 14 16H2M17.5 8a2.5 2.5 0 1 1 2 4H2M9.8 4.4A2 2 0 1 1 11 8H2",
  full: "M2 10v3M6 6v11M10 3v18M14 8v7M18 5v13M22 10v3",
};
/** 声音设计的特殊音效用闪电，和普通音效分得开 */
export const KIND_PATHS: Record<string, string | undefined> = { fx: "M13 2L4.5 13.5H11L10 22l9-12h-6.5z" };
/** 复合片段用叠起来的图标，颜色仍按画面或声音 */
export const COMPOUND_PATH = "M12 3l9 5-9 5-9-5zM3 12.5l9 5 9-5M3 16.8l9 5 9-5";
export type Mark = "muted" | "hidden" | "locked";
export const MARK_NAMES: Record<Mark, string> = { muted: "静音", hidden: "隐藏", locked: "锁定" };
export const MARK_PATHS: Record<Mark, string> = {
  muted: "M11 5L6 9H3v6h3l5 4zM16 9.5l5 5M21 9.5l-5 5",
  hidden: `M2.5 12S6 6 12 6s9.5 6 9.5 6-3.5 6-9.5 6-9.5-6-9.5-6zM4 20L20 4`,
  locked: "M6 11h12v9H6zM8.5 11V8a3.5 3.5 0 0 1 7 0v3",
};

const MUSIC = /音乐|配乐|伴奏|背景乐|bgm|music/i, SFX = /音效|sfx|sound.?effect/i;
const byName = (s: string): Lane | undefined => (SFX.test(s) ? "sfx" : MUSIC.test(s) ? "music" : undefined);
const byRole = (role?: string): Lane | undefined => (role === "music" ? "music" : role === "ambience" ? "ambience" : role === "sfx" ? "sfx" : role === "dialogue" ? "voice" : undefined);

/**
 * 这一段是哪一类。声音先看它自己（音效信息、从视频里来的），再看轨道的用途，最后看名字；
 * 都看不出来的（例如随手导入的 wav）算原声，不去猜。
 */
export function laneOf(c: Clip, t: Pick<Track, "kind" | "name" | "audioRole" | "soundKind">, m?: Pick<Media, "kind" | "name">): Lane {
  if (t.kind === "audio" || c.kind === "audio") {
    const made = laneOfKind(c.soundDesign?.kind);
    if (made) return made;
    if (c.sfxMeta) return "sfx";
    return byRole(t.audioRole) || (m?.kind === "video" ? "voice" : undefined) || byName(t.name || "") || byName(`${c.name || ""} ${m?.name || ""}`) || "voice";
  }
  return c.kind === "effect" ? (c.effects?.[0] === "filter" || c.effects?.[0] === "adjust" ? "filter" : "effect") : laneOfTrack(t);
}

/** 轨道头用的分类；传素材表时，没写用途的声音轨看里面多数是什么 */
export function laneOfTrack(t: Pick<Track, "kind" | "name" | "audioRole" | "soundKind"> & { clips?: Clip[] }, media: Media[] = []): Lane {
  if (t.kind === "audio") {
    const known = laneOfKind(t.soundKind) || byRole(t.audioRole) || byName(t.name || "");
    if (known || !t.clips?.length) return known || "voice";
    const count = new Map<Lane, number>();
    for (const c of t.clips) { const l = laneOf(c, t, media.find((m) => m.id === c.mediaId)); count.set(l, (count.get(l) || 0) + 1); }
    return [...count].sort((a, b) => b[1] - a[1])[0][0];
  }
  return t.kind === "video" ? "video" : t.kind === "text" ? "caption" : (LANE_NAMES as Record<string, string>)[t.kind] ? (t.kind as Lane) : "video";
}

export type LaneColors = Record<Lane, string> & { tint: number };
/** 画布不能用 var()，从文档读出实际色值 */
export function readLanes(read: (name: string, fallback: string) => string): LaneColors {
  const out = Object.fromEntries(LANES.map((l) => [l, read(`--hh-lane-${l}`, "#8d8d89")])) as unknown as LaneColors;
  out.tint = (parseFloat(read("--hh-lane-tint", "16%")) || 16) / 100;
  return out;
}

const rgb = (hex: string) => { const n = parseInt(hex.slice(1), 16); return [n >> 16, (n >> 8) & 255, n & 255]; };
const mixed = new Map<string, string>();
/** 两个 #rrggbb 按比例混合，画片段底色用 */
export function mix(base: string, over: string, k: number): string {
  if (!/^#[0-9a-f]{6}$/i.test(base) || !/^#[0-9a-f]{6}$/i.test(over)) return base;
  const key = base + over + k;
  let v = mixed.get(key);
  if (!v) { const a = rgb(base), b = rgb(over); mixed.set(key, (v = `rgb(${a.map((x, i) => Math.round(x + (b[i] - x) * k)).join(",")})`)); }
  return v;
}

const shapes = new Map<string, Path2D>();
/** 在画布上画一个图标 */
export function drawIcon(ctx: CanvasRenderingContext2D, d: string, x: number, y: number, size: number, color: string, weight = 2.2) {
  let path = shapes.get(d);
  if (!path) shapes.set(d, (path = new Path2D(d)));
  ctx.save();
  ctx.translate(x, y);
  ctx.scale(size / 24, size / 24);
  ctx.strokeStyle = color;
  ctx.lineWidth = weight;
  ctx.lineCap = ctx.lineJoin = "round";
  ctx.stroke(path);
  ctx.restore();
}
