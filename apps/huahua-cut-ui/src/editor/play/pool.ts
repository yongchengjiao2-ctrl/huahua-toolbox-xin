// 预览用的媒体元素。每个片段一个，提前几秒建好、跳到开头、读好画面，用完马上放掉。
import type { Clip, Project } from "@/lib/types";
import { laneFailed, laneless, mediaUrl, thumbUrl } from "@/lib/api";
import { US } from "@/lib/util";
import { srcAt } from "../anim";
import { quiet } from "../sound/level";
import { carries, type Need } from "./plan";
import { backAt, reportBroken, reportSlow, type Source, sourceOf } from "./source";

export type El = HTMLVideoElement | HTMLAudioElement;
/** 提前这么多秒先悄悄播起来，轮到它时已经在走了 */
export const ROLL = 0.4;

export interface Slot { el: El; source: Source; mid: string; clip: Clip; kind: "video" | "audio"; used: number; born: number; /** 从什么时候开始要它上屏 */ asked: number; /** 重新打开过几次 */ tries?: number; /** 跳转是什么时候开始的 */ sought?: number; /** 上次画到屏幕上是什么时候 */ drawn: number; /** 有一帧新画面还没画 */ fresh: boolean; /** 正在画面上，不是在待命 */ live: boolean; /** 放不了：什么时候、错误编号 */ bad?: { at: number; code: number } }

/** 画面在垫着、只放声音的，编号后面加这个 */
const SOUND = ":a";

/** 错误编号：只有声音没有画面，是格式的问题，再开也没用 */
const NO_PICTURE = 40;

/** 解出新的一帧就记一下。浏览器没有这个通知时一直当作有新的 */
function watch(s: Slot) {
  const v = s.el as HTMLVideoElement;
  if (!v.requestVideoFrameCallback) return;
  const on = () => { s.fresh = true; if (v.getAttribute("src")) v.requestVideoFrameCallback(on); };
  v.requestVideoFrameCallback(on);
}
/** 画过了 */
export const shown = (s: Slot) => { s.drawn = performance.now(); if ("requestVideoFrameCallback" in s.el) s.fresh = false; };

const drop = (el: El) => { quiet(el); el.pause(); el.removeAttribute("src"); el.load(); };

export class Pool {
  slots = new Map<string, Slot>();
  imgs = new Map<string, HTMLImageElement>();
  /** 复合片段里面画在这上面 */
  sheets = new Map<string, { cv: HTMLCanvasElement; used: number }>();
  stills = new Map<string, HTMLImageElement>();
  /** 提前读好、还没有主人的视频：最多 3 个，3 秒没用上就放掉 */
  spare = new Map<string, Slot>();

  sheet(id: string, w: number, h: number) {
    let s = this.sheets.get(id);
    if (!s) this.sheets.set(id, (s = { cv: document.createElement("canvas"), used: 0 }));
    s.used = performance.now();
    if (s.cv.width !== w || s.cv.height !== h) { s.cv.width = w; s.cv.height = h; }
    return s.cv;
  }

  private open(p: Project, clip: Clip, kind: "video" | "audio", source: Source): Slot {
    const el = document.createElement(kind), now = performance.now();
    el.preload = "auto";
    if (kind === "video") (el as HTMLVideoElement).playsInline = true;
    if (/^http/.test(source.src)) el.crossOrigin = "anonymous"; // 别的端口来的画面，写明了才能画到画布上
    const slot: Slot = { el, source, mid: clip.mediaId!, clip, kind, used: now, born: now, asked: now, drawn: -Infinity, fresh: true, live: false };
    if (kind === "video") watch(slot);
    el.addEventListener("error", () => {
      if (slot.el !== el || !el.getAttribute("src") || !el.error) return;
      const main = laneless(source.src);
      if (main !== source.src && el.src !== new URL(main, location.href).href) { // 先怀疑是素材端口的问题，换回主端口再试一次
        el.removeAttribute("crossorigin");
        el.addEventListener("loadedmetadata", laneFailed, { once: true });
        el.src = main;
        return;
      }
      if (!slot.tries) { // 偶尔一次没读上不算放不了：马上再开一次
        slot.tries = 1;
        window.setTimeout(() => { if (slot.el === el && el.getAttribute("src")) { const src = el.src; el.src = src; el.load(); } }, 200);
        return;
      }
      slot.bad = { at: performance.now(), code: el.error.code };
      if (source.own && el.error.code !== 2) reportBroken(p, slot.mid);
    });
    if (kind === "video") el.addEventListener("loadedmetadata", () => { // 画面格式不认识时浏览器不报错，只放声音，宽高是 0
      if (slot.el !== el || (el as HTMLVideoElement).videoWidth) return;
      slot.bad = { at: performance.now(), code: NO_PICTURE };
      if (source.own) reportBroken(p, slot.mid);
    });
    el.addEventListener("seeked", () => {
      const took = slot.sought ? performance.now() - slot.sought : 0;
      slot.sought = undefined;
      if (took > 600 && kind === "video" && source.own) reportSlow(p, slot.mid, 1);
    });
    el.src = source.src;
    return slot;
  }

  /** 片段的媒体元素。live：正在播，好好的就不为了换文件而中断 */
  get(p: Project, clip: Clip, kind: "video" | "audio", back: boolean, live: boolean): Slot {
    const now = performance.now(), source = sourceOf(p, clip, kind, back);
    let s = this.slots.get(clip.id);
    if (s) {
      const same = s.source.src === source.src;
      if (same) s.source = source;
      const fine = !s.bad && s.el.readyState >= 2 && s.mid === clip.mediaId && !back && !s.source.src.includes("/reversed/") && (s.source.covers?.(clip) ?? true);
      const again = s.bad && (backAt(s.mid) > s.bad.at || (now - s.bad.at > 3000 && s.bad.code !== NO_PICTURE));
      if (!(same && !again) && !(live && fine && !same)) { this.slots.delete(clip.id); drop(s.el); s = undefined; }
    }
    if (!s) s = this.take(clip, kind, source, now);
    if (!s) {
      const kept = kind === "video" ? this.spare.get(source.src) : undefined;
      if (kept && !kept.bad) { this.spare.delete(source.src); s = kept; } else s = this.open(p, clip, kind, source);
    }
    s.clip = clip;
    s.used = now;
    if (live && !s.live) s.asked = now;
    s.live = live;
    this.slots.set(clip.id, s);
    return s;
  }

  /** 画面还放不了的视频，自带的声音照常放 */
  sound(p: Project, clip: Clip): Slot { return this.get(p, { ...clip, id: clip.id + SOUND, kind: "audio" }, "audio", false, true); }

  /** 上一段切开后接着放的，直接接过来 */
  private take(clip: Clip, kind: string, source: Source, now: number): Slot | undefined {
    for (const [id, s] of this.slots) {
      if (id === clip.id || s.kind !== kind || s.bad || s.source.src !== source.src || now - s.used > 500 || !(carries(s.clip, clip) || carries(clip, s.clip))) continue;
      this.slots.delete(id);
      s.source = source;
      return s;
    }
  }

  /** 提前跳到要放的那一刻。roll：离开始还有几秒就位 */
  prime(n: Need) {
    const s = this.get(n.p, n.clip, n.kind, n.back, false), { el } = s;
    if (s.bad) { if (n.kind === "video") this.still(n.p, n.clip, n.from); return; }
    if (el.readyState < 1 || el.seeking) return;
    const v = n.clip, ahead = !n.exact && !n.back && v.kind !== "freeze" ? ROLL : 0;
    const first = Math.max(0, seconds(s, v, n.from) - ahead * (v.speed || 1));
    if (Math.abs(el.currentTime - first) > 0.02 && el.paused) { s.sought = performance.now(); el.currentTime = first; }
    if (!el.paused) el.pause();
  }

  /** 在等的视频，读到、解了多少。一点没动才是卡死，解得慢不算 */
  progress(mid: string): number {
    let n = 0;
    for (const s of this.slots.values()) if (s.mid === mid && s.live && s.kind === "video") {
      const b = s.el.buffered;
      n += ((s.el as unknown as { webkitVideoDecodedByteCount?: number }).webkitVideoDecodedByteCount || 0) + (b.length ? b.end(b.length - 1) : 0) + s.el.readyState;
    }
    return n;
  }
  /** 卡死了：关掉，下一帧重新打开 */
  reopen(mid: string) {
    for (const [id, s] of this.slots) if (s.mid === mid && s.live && (s.el.seeking || s.el.readyState < 2)) { this.slots.delete(id); drop(s.el); }
  }

  /** 播到这里等了很久：原片读不动 */
  slow(p: Project, mid: string, ms: number) {
    for (const s of this.slots.values()) if (s.mid === mid && s.live && s.source.own && s.kind === "video") return reportSlow(p, mid, ms > 1000 ? 100 : 2);
  }

  ready(p: Project, mid: string, at: number) {
    const clip = { id: "", mediaId: mid, kind: "video", startUs: 0, inUs: 0, durationUs: US, speed: 1 } as Clip, source = sourceOf(p, clip, "video", false);
    if (this.spare.has(source.src)) return;
    const s = this.open(p, clip, "video", source);
    s.el.muted = true;
    s.el.addEventListener("loadedmetadata", () => { if (Math.abs(s.el.currentTime - at) > 0.02) s.el.currentTime = at; }, { once: true });
    this.spare.set(source.src, s);
    this.trim();
  }
  trim(keep = 3) {
    for (const [k, old] of this.spare) if (this.spare.size > keep || performance.now() - old.born > 3000) { this.spare.delete(k); drop(old.el); }
  }

  img(pid: string, mediaId: string) {
    let im = this.imgs.get(mediaId);
    const src = mediaUrl(pid, mediaId);
    if (!im || im.getAttribute("src") !== src) {
      im = new Image();
      im.src = src;
      this.imgs.set(mediaId, im);
    }
    return im;
  }

  /** 放不了的素材：请引擎抽一张那一刻的画面垫着 */
  still(p: Project, c: Clip, t: number, step = 1e6): HTMLImageElement | undefined {
    const us = c.kind === "freeze" ? c.inUs : srcAt(c, t - c.startUs), url = thumbUrl(p.id, c.mediaId!, Math.floor(Math.max(0, us) / step) * step, 720);
    let im = this.stills.get(url);
    if (!im) {
      im = new Image();
      im.src = url;
      this.stills.set(url, im);
      if (this.stills.size > 12) this.stills.delete(this.stills.keys().next().value!);
    }
    if (im.complete && im.naturalWidth) return im;
    if (step < 1e6) return; // 停着看的是这一刻，不能拿别的时刻顶
    for (const [u, x] of [...this.stills].reverse()) if (u.includes(`/media/${c.mediaId}/`) && x.complete && x.naturalWidth) return x; // 新的还没到，先用同一份素材的上一张
  }

  /** 不在清单里的放掉：播放时过去了就放，停着时多留一会儿，来回看不用重读 */
  sweep(need: Set<string>, playing: boolean, p?: Project) {
    const now = performance.now(), keep = playing ? 250 : 2500, idle = [...this.slots].filter(([id, s]) => !need.has(id) && !(id.endsWith(SOUND) && now - s.used < 100)).sort((a, b) => a[1].used - b[1].used);
    idle.forEach(([id, s], i) => {
      if (!s.el.paused) s.el.pause();
      if (now - s.used > keep || idle.length - i > 8) { this.slots.delete(id); drop(s.el); }
    });
    for (const [id, s] of this.sheets) if (now - s.used > 2000) { s.cv.width = s.cv.height = 0; this.sheets.delete(id); }
    if (p) for (const id of this.imgs.keys()) if (!p.media.some((m) => m.id === id)) this.imgs.delete(id);
  }
  /** 画面上的视频有没有出新的一帧 */
  fresh() { for (const s of this.slots.values()) if (s.live && s.fresh && s.kind === "video") return true; return false; }
  pauseAll() { for (const s of this.slots.values()) if (!s.el.paused) s.el.pause(); }
  close() {
    for (const s of this.slots.values()) drop(s.el);
    this.slots.clear();
    this.trim(0);
    this.imgs.clear();
    this.stills.clear();
    this.sheets.clear();
  }
}

/** 时间线 t 对应的文件秒数（曲线变速、倒放与导出同一套映射） */
export function seconds(s: Slot, c: Clip, t: number): number {
  if (s.source.at) return s.source.at(c, t);
  return (c.kind === "freeze" ? c.inUs : srcAt(c, t - c.startUs)) / US;
}
