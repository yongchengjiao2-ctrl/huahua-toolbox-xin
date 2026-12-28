// 字幕位置：有几句不在中间、全部居中、同一轨道跟这一句走。属性栏和右键菜单共用。
import { AlignCenterHorizontal, AlignHorizontalSpaceAround, X } from "lucide-react";
import { useMemo, useState } from "react";
import { captionPlace, captionsOf, centreOps, unifyOps } from "@/lib/captions";
import { findClip, livePlan, useCut } from "@/lib/store";
import type { Clip, Project, Track } from "@/lib/types";
import { measurePen } from "../stage/geometry";
import { valueAt } from "../stage/edit";
import { textInk } from "../textdraw";
import { trackLabels } from "../Timeline";
import { Section } from "./controls";

const say = (text: string, kind: "ok" | "info" = "info") => useCut.getState().toast(text, kind);
const names = (p: Project, list: Track[]) => list.map((t) => `「${trackLabels(p).get(t.id)}」`).join("、");
/** 选中的这一段是不是字幕 */
export const isCaptionClip = (p: Project | undefined, id: string | undefined) => { const hit = id ? findClip(p, id) : undefined; return !!hit && captionsOf(hit.track).some((c) => c.id === id); };

export async function centreCaptions() {
  const s = useCut.getState(), p = s.project;
  if (!p) return;
  const { ops, locked } = centreOps(p), left = locked.length ? `${names(p, locked)}已锁定，没有动` : "";
  if (!ops.length) return say(left || "字幕都已经在中间");
  if (await s.apply(ops, `全部字幕居中（${ops.length} 句）`)) say(`${ops.length} 句字幕已居中${left ? `；${left}` : ""}`, "ok");
}

export async function unifyCaptions(id: string) {
  const s = useCut.getState(), p = s.project, hit = findClip(p, id);
  if (!p || !hit) return;
  if (hit.track.locked) return say(`${names(p, [hit.track])}已锁定，先解锁`);
  const { ops, skipped, tracks, locked } = unifyOps(p, hit.clip, (c, k) => valueAt(c, k, s.playheadUs));
  const kept = (skipped ? `；${skipped} 句打了位置关键帧，没有动` : "") + (locked.length ? `；${names(p, locked)}已锁定，没有动` : "");
  if (!ops.length) return say(`字幕已经在同一位置${kept}`);
  if (!(await s.apply(ops, `全部字幕统一位置（${ops.length} 句）`))) return;
  const now = useCut.getState().project, wide = now ? tracks.reduce((n, t) => n + tooWide(now, t.track.id), 0) : 0;
  say(`${names(p, tracks.map((t) => t.track))}的 ${ops.length} 句已统一位置${kept}${wide ? `；有 ${wide} 句太长，超出画面，要断句或缩小` : ""}`, "ok");
}
/** 统一大小以后，长句子可能放不下 */
function tooWide(p: Project, trackId: string) {
  const t = p.tracks.find((x) => x.id === trackId), pen = measurePen();
  return t ? captionsOf(t).filter((c) => { const q = textInk(pen, c, c.text || "", p.height); return (q.r - q.l) * c.transform.scale > p.width; }).length : 0;
}

export function CaptionPlace({ clip }: { clip: Clip }) {
  const p = useCut((s) => s.project), { off, locked } = useMemo(() => captionPlace(p), [p]);
  const hit = findClip(p, clip.id);
  if (!p || !hit || !isCaptionClip(p, clip.id)) return null;
  const plan = unifyOps(p, clip, (c, k) => c.transform[k]), { tracks } = plan, pair = tracks.length + plan.locked.length > 1;
  const n = tracks.reduce((a, t) => a + t.count, 0), who = tracks.map((t) => `「${trackLabels(p).get(t.track.id)}」${t.count} 句`).join("、");
  return (
    <Section title="字幕位置">
      {off > 0 && (
        <div className="cap-off" role="status">
          <span>有 <b>{off}</b> 句字幕不在中间{locked > 0 && <small>{locked === off ? "，都在锁定的轨道上" : `，${locked} 句在锁定的轨道上`}</small>}</span>
          <button type="button" className="btn" onClick={() => void centreCaptions()}><AlignCenterHorizontal /> 全部居中</button>
        </div>
      )}
      <div className="cap-place">
        <button type="button" className="btn" disabled={n <= tracks.length} title={n <= tracks.length ? "没有别的字幕要跟着走" : "其他字幕跟这一句走，位置和大小一起"} onClick={() => void unifyCaptions(clip.id)}><AlignHorizontalSpaceAround /> 全部字幕统一位置</button>
        {!off && <button type="button" className="btn" title="所有字幕轨，只改左右，不动上下" onClick={() => void centreCaptions()}><AlignCenterHorizontal /> 全部居中</button>}
      </div>
      <p className="hint">「统一位置」会动{who || "不了，轨道已锁定"}，{pair ? "以这一对中英字幕为准，各跟各的那句，行距不变" : "都跟这一句，位置和大小一起"}。{plan.locked.length > 0 && `${names(p, plan.locked)}已锁定，不会动。`}「全部居中」管所有字幕轨，只改左右。</p>
    </Section>
  );
}

/** 时间线右键菜单里的两项 */
export function CaptionMenu({ id }: { id: string }) {
  return (
    <>
      <button role="menuitem" onClick={() => void unifyCaptions(id)}><AlignHorizontalSpaceAround /> 全部字幕统一位置</button>
      <button role="menuitem" onClick={() => void centreCaptions()}><AlignCenterHorizontal /> 全部字幕居中</button>
    </>
  );
}

const CLOSED = "cut-caption-notice-closed";
const closed = (): string[] => { try { const l = JSON.parse(localStorage.getItem(CLOSED) || "[]"); return Array.isArray(l) ? l : []; } catch { return []; } };
/** 打开时就偏着的片子：在时间线上提示一次，点了才改。关掉以后这个片子不再提示；打开以后用户自己挪的不提示 */
export function CaptionNotice() {
  const p = useCut((s) => s.whole ?? s.project), busy = useCut((s) => !!livePlan(s) || !!s.mcpPreview || s.inside.length > 0);
  const { off, locked } = useMemo(() => captionPlace(p), [p]);
  const [seen, setSeen] = useState<{ id: string; ask: boolean }>();
  if (p && seen?.id !== p.id) { setSeen({ id: p.id, ask: off > 0 && !closed().includes(p.id) }); return null; }
  if (!p || busy || !seen?.ask || !off) return null;
  const close = () => { localStorage.setItem(CLOSED, JSON.stringify([p.id, ...closed()].slice(0, 500))); setSeen({ id: p.id, ask: false }); };
  return (
    <div className="tl-echo tl-caps" role="status">
      <span>有 {off} 句字幕不在中间</span>
      {locked === off ? <em>轨道已锁定，解锁后可改</em> : <button type="button" className="btn" title="只改左右，不动上下，可撤销" onClick={() => void centreCaptions()}>全部居中</button>}
      <button type="button" className="tl-echo-x" aria-label="关闭字幕提示" title="这个片子不再提示" onClick={close}><X /></button>
    </div>
  );
}
