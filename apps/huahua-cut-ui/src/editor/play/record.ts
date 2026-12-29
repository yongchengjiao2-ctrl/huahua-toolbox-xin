// 播放诊断：默认关，在设置里打开。只记时间、数量、格式和播放器状态，不记文件名、路径、画面内容和账号。
import type { Project } from "@/lib/types";
import { useCut } from "@/lib/store";
import type { Pool, Slot } from "./pool";
import { playInfo } from "./source";
import { jumps } from "../sound/follow";

const KEY = "cut-play-log", MAX = 6000;
type Row = Record<string, unknown>;
const round = (v: number, k = 100) => Math.round(v * k) / k;

class Recorder {
  on = localStorage.getItem(KEY) === "1";
  private rows: Row[] = [];
  private ids = new Map<string, number>();
  private t0 = performance.now();
  private last = 0; private was = false; private stuck?: Row & { at: number };
  private sec = { at: 0, frames: 0, worst: 0 };
  constructor() { jumps.say = (row) => { if (this.on) this.push({ at: Math.round(performance.now() - this.t0), ...row }); }; }
  get size() { return this.rows.length; }
  turn(v: boolean) {
    this.on = v;
    localStorage.setItem(KEY, v ? "1" : "");
    if (v) { this.rows = []; this.ids.clear(); this.t0 = performance.now(); this.last = 0; }
  }
  private push(r: Row) {
    if (this.rows.length >= MAX) this.rows.splice(0, 500);
    this.rows.push(r);
  }
  /** 素材只记第几个 */
  private no(mid: string) {
    if (!this.ids.has(mid)) this.ids.set(mid, this.ids.size + 1);
    return this.ids.get(mid)!;
  }
  private look(s: Slot | undefined): Row {
    if (!s) return {};
    const { el } = s, b = el.buffered, now = el.currentTime;
    let left = 0;
    for (let i = 0; i < b.length; i++) if (b.start(i) <= now + 0.1 && b.end(i) >= now) left = b.end(i) - now;
    return { ready: el.readyState, net: el.networkState, seeking: el.seeking, paused: el.paused, buffered: round(left), original: s.source.own, age: Math.round(performance.now() - s.born), error: s.bad?.code };
  }
  /** 播放循环每帧调用 */
  frame(now: number, p: Project, t: number, playing: boolean, pool: Pool, pending: string, bad: string) {
    const gap = this.last ? now - this.last : 0, at = Math.round(now - this.t0), pos = round(t / 1e6, 1000);
    this.last = now;
    if (playing !== this.was) { this.push({ at, pos, event: playing ? "play" : "stop" }); this.was = playing; }
    if (playing && gap > 80) this.push({ at, pos, event: "slow-frame", ms: Math.round(gap) });
    if (pending && !this.stuck) {
      const s = [...pool.slots.values()].find((x) => x.kind === "video" && x.mid === pending && x.el.readyState < 2) || [...pool.slots.values()].find((x) => x.kind === "video" && x.mid === pending);
      this.stuck = { at, pos, event: playing ? "stall" : "seek", media: this.no(pending), ...this.look(s) };
    } else if (!pending && this.stuck) {
      const { at: from, ...row } = this.stuck;
      if (at - from > 40) this.push({ at: from, ...row, ms: at - from });
      this.stuck = undefined;
    }
    this.sec.frames++;
    this.sec.worst = Math.max(this.sec.worst, gap);
    if (now - this.sec.at < 1000) return;
    if (playing || bad) {
      const all = [...pool.slots.values()], run = all.filter((s) => !s.el.paused && s.kind === "video");
      const q = run.map((s) => (s.el as HTMLVideoElement).getVideoPlaybackQuality?.()).filter(Boolean);
      this.push({ at, pos, event: "second", fps: Math.round((this.sec.frames * 1000) / (now - this.sec.at)), worst: Math.round(this.sec.worst), video: all.filter((s) => s.kind === "video").length, audio: all.filter((s) => s.kind === "audio").length, running: run.length,
        dropped: q.reduce((n, x) => n + x.droppedVideoFrames, 0), decoded: q.reduce((n, x) => n + x.totalVideoFrames, 0), memory: Math.round(((performance as unknown as { memory?: { usedJSHeapSize: number } }).memory?.usedJSHeapSize || 0) / 1e6), ...(bad ? { bad: this.no(bad) } : {}) });
    }
    this.sec = { at: now, frames: 0, worst: 0 };
  }
  /** 导出的内容 */
  report(): string {
    const { project: p, info, settings } = useCut.getState();
    const media = p?.media.filter((m) => this.ids.has(m.id)).map((m) => {
      const v = playInfo(p, m.id), f = (v?.picture || []).map((x) => x.status);
      return { no: this.no(m.id), kind: m.kind, width: m.width, height: m.height, seconds: Math.round(m.durationUs / 1e6), sound: m.hasAudio, codec: v?.codec, why: v?.why, bad: v?.bad, preview: f, network: /^(\\\\|\/\/)/.test(m.path) };
    });
    return JSON.stringify({ app: "花花剪辑 播放诊断", version: info?.version, browser: navigator.userAgent, cores: navigator.hardwareConcurrency, screen: [screen.width, screen.height, devicePixelRatio], lanes: info?.lanes?.length || 0, previewFiles: settings.previewFiles || "auto",
      project: p && { width: p.width, height: p.height, fps: p.fps, clips: p.tracks.reduce((n, t) => n + t.clips.length, 0), tracks: p.tracks.length, media: p.media.length }, media, rows: this.rows }, null, 1);
  }
}
export const recorder = new Recorder();
/** 走查脚本取记录用 */
window.addEventListener("cut-play-log", (e) => { const give = (e as CustomEvent).detail; if (recorder.on && typeof give === "function") give(recorder.report()); });
