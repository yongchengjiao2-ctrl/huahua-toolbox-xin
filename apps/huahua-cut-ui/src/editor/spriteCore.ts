import type { Clip, SpriteRequest } from "@/lib/types";
import { animClamped, hasKeys, propKeys } from "./anim";
import { drawText } from "./textdraw";
import { withAnim } from "./clipanim";

const VIS_PROPS = ["x", "y", "scale", "rotation", "opacity"];

const US = 1_000_000;

// 导出时引擎请界面把文字 / 贴纸画成透明 PNG：直接复用预览的 drawText，字体、Emoji、动画与预览完全一致。
// 静止的时间段只画一张，动画时间段按导出帧率采样，状态不变的相邻帧合并。
// 在 Worker 里用 OffscreenCanvas 画并上传（主线程有预览循环在跑，toBlob 会慢几十倍）。

/** 片段内有动画的时间窗（秒，片段内时间），与 drawText 的动画定义对应 */
function animWindows(c: Clip): [number, number][] {
  const total = c.durationUs / US;
  const kw: [number, number][] = [];
  for (const p of VIS_PROPS) { // 关键帧：首帧到末帧之间逐帧
    const ks = propKeys(c, p);
    if (ks.length > 1) kw.push([Math.max(0, ks[0].atUs / US), Math.min(total, ks[ks.length - 1].atUs / US)]);
  }
  return [...kw, ...styleWindows(c, total)];
}

function styleWindows(c: Clip, total: number): [number, number][] {
  switch (c.style?.animation) {
    case "pop": return [[0, 0.35]];
    case "bounce": return [[0, 0.6]];
    case "fade": return [[0, 0.4], [Math.max(0, total - 0.4), total]];
    case "typewriter": return [[0, Math.max(0.3, total * 0.6)]];
    case "karaoke": return [[0, total]];
  }
  return [];
}

/** 片段在 t 时刻的画面状态（相同则无需重画） */
function stateKey(c: Clip, t: number): string {
  const s = styleKey(c, t);
  if (!hasKeys(c, ...VIS_PROPS)) return s;
  const lu = t - c.startUs;
  return s + "@" + VIS_PROPS.map((p) => Math.round(animClamped(c, p, lu) * 2000)).join(",");
}

function styleKey(c: Clip, t: number): string {
  const local = (t - c.startUs) / US;
  const total = c.durationUs / US;
  const r = (v: number) => Math.round(v * 500) / 500;
  switch (c.style?.animation) {
    case "pop": return local < 0.35 ? `p${r(local)}` : "s";
    case "bounce": return local < 0.6 ? `b${r(local)}` : "s";
    case "fade": return local < 0.4 || total - local < 0.4 ? `f${r(Math.min(1, local / 0.4, (total - local) / 0.4))}` : "s";
    case "typewriter": {
      const n = (c.text || "").length;
      return `t${Math.ceil(n * Math.min(1, local / Math.max(0.3, total * 0.6)))}`;
    }
    case "karaoke": return `k${r(Math.min(1, local / Math.max(0.01, total)))}`;
  }
  return "s";
}

interface Slot { t: number; key: string; clips: Clip[]; durUs: number }

/** from 之前留空：选定区域导出时那一段不会用到，也不用画 */
function plan(clips: Clip[], durUs: number, fps: number, from = 0): Slot[] {
  const pts = new Set<number>([0, from]);
  const frame = US / fps;
  for (const c of clips) {
    const s = Math.max(0, c.startUs), e = Math.min(durUs, c.startUs + c.durationUs);
    if (e <= s) continue;
    pts.add(s);
    pts.add(e);
    for (const [a, b] of animWindows(c)) {
      const ga = c.startUs + a * US, gb = Math.min(e, c.startUs + b * US);
      for (let t = Math.ceil(ga / frame) * frame; t < gb; t += frame) pts.add(Math.round(t));
    }
  }
  const ts = [...pts].filter((t) => t >= 0 && t < durUs).sort((a, b) => a - b);
  const out: Slot[] = [];
  for (let i = 0; i < ts.length; i++) {
    const t = ts[i];
    const next = i + 1 < ts.length ? ts[i + 1] : durUs;
    if (next <= t) continue;
    const act = t < from ? [] : clips.filter((c) => t >= c.startUs && t < c.startUs + c.durationUs);
    const key = act.map((c) => `${c.id}:${stateKey(c, t)}`).join("|");
    const last = out[out.length - 1];
    if (last && last.key === key) last.durUs += next - t;
    else out.push({ t, key, clips: act, durUs: next - t });
  }
  return out;
}

async function post(url: string, token: string, body: BodyInit, json = false) {
  const r = await fetch(url, { method: "POST", headers: json ? { "X-Cut-Token": token, "Content-Type": "application/json" } : { "X-Cut-Token": token }, body });
  if (!r.ok) throw new Error((await r.json().catch(() => ({}))).error || `上传失败 ${r.status}`);
}

export async function renderAndUpload(req: SpriteRequest, token: string): Promise<void> {
  const cv = new OffscreenCanvas(req.width, req.height);
  const ctx = cv.getContext("2d")!;
  const plans = req.groups.map((g) => ({ key: g.key, slots: plan(g.clips.map(withAnim), req.durationUs, Math.min(60, req.fps || 30), req.startUs) }));
  const total = plans.reduce((n, g) => n + g.slots.filter((s) => s.clips.length).length, 0);
  const base = `/api/cut/exports/${req.jobId}/sprites`;
  for (const g of plans) {
    const frames: { file: string; durUs: number }[] = [];
    let fd = new FormData();
    let count = 0, bytes = 0, n = 0;
    let pending: Promise<void> = Promise.resolve();
    const flush = () => {
      if (!count) return;
      const body = fd;
      fd = new FormData();
      count = bytes = 0;
      pending = pending.then(() => post(`${base}/${g.key}/batch?total=${total}`, token, body)); // 渲染与上传重叠
    };
    for (const s of g.slots) {
      if (!s.clips.length) {
        frames.push({ file: "", durUs: s.durUs });
        continue;
      }
      ctx.setTransform(1, 0, 0, 1, 0, 0);
      ctx.globalAlpha = 1;
      ctx.clearRect(0, 0, req.width, req.height);
      for (const c of s.clips) drawText(ctx, c, s.t, req.width, req.height);
      const file = `f${n++}.png`;
      frames.push({ file, durUs: s.durUs });
      const blob = await cv.convertToBlob({ type: "image/png" });
      fd.append(file, blob, file);
      count++;
      bytes += blob.size;
      if (count >= 48 || bytes > 6 << 20) flush();
    }
    flush();
    await pending;
    await post(`${base}/${g.key}`, token, JSON.stringify({ frames }), true);
  }
}
