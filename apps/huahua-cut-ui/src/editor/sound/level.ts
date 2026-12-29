import type { Clip } from "@/lib/types";
import { animClamped } from "../anim";

/** 淡入淡出在片段内 local 处的倍数，和导出相同 */
export function fadeFactor(c: Clip, local: number): number {
  let g = 1;
  if (c.fadeInUs && local < c.fadeInUs) g *= Math.max(0, local / c.fadeInUs);
  const left = c.durationUs - local;
  if (c.fadeOutUs && left < c.fadeOutUs) g *= Math.max(0, left / c.fadeOutUs);
  return g;
}
/** 片段自身的音量：关键帧 × 淡入淡出 */
export const levelAt = (c: Clip, local: number) => animClamped(c, "volume", local) * fadeFactor(c, local);

// ---------- 比原声更响 ----------
// 媒体元素自己的音量最高只到原声。要更响时接上增益节点；接上以后一直走它。
type El = HTMLMediaElement;
let ctx: AudioContext | undefined;
const nodes = new WeakMap<El, GainNode>();
/** 元素不用了：从声音输出上摘下来，不然一直占着 */
export function quiet(el: El) {
  nodes.get(el)?.disconnect();
}
export function setLoud(el: El, gain: number) {
  let n = nodes.get(el);
  if (!n) {
    if (gain <= 1) { el.volume = Math.max(0, gain); return; }
    try {
      ctx ??= new AudioContext({ latencyHint: "interactive" });
      n = ctx.createGain();
      ctx.createMediaElementSource(el).connect(n);
      n.connect(ctx.destination);
      nodes.set(el, n);
    } catch { el.volume = 1; return; } // 声音设备用不了：至少按原声播
  }
  if (ctx!.state === "suspended" && !el.paused) void ctx!.resume();
  el.volume = 1;
  if (Math.abs(n.gain.value - gain) > 1e-4) n.gain.setTargetAtTime(gain, ctx!.currentTime, 0.008); // 直接跳会有爆音
}
