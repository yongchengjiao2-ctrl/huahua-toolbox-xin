// 字幕位置：有几句不在中间、全部居中、同一轨道跟这一句走。属性栏和右键菜单共用。
import { AlignCenterHorizontal, AlignHorizontalSpaceAround } from "lucide-react";
import { useMemo } from "react";
import { captionPlace, captionsOf, centreOps, unifyOps } from "@/lib/captions";
import { findClip, useCut } from "@/lib/store";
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
  const { ops, skipped } = unifyOps(hit.track, hit.clip, (k) => valueAt(hit.clip, k, s.playheadUs)), kept = skipped ? `；${skipped} 句打了位置关键帧，没有动` : "";
  if (!ops.length) return say(`这条轨道的字幕已经在同一位置${kept}`);
  if (!(await s.apply(ops, `全部字幕统一位置（${ops.length} 句）`))) return;
  const now = useCut.getState().project, wide = now ? tooWide(now, hit.track.id) : 0;
  say(`${ops.length} 句字幕已和这一句对齐${kept}${wide ? `；有 ${wide} 句太长，超出画面，要断句或缩小` : ""}`, "ok");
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
  const n = captionsOf(hit.track).length;
  return (
    <Section title="字幕位置">
      {off > 0 && (
        <div className="cap-off" role="status">
          <span>有 <b>{off}</b> 句字幕不在中间{locked > 0 && <small>{locked === off ? "，都在锁定的轨道上" : `，${locked} 句在锁定的轨道上`}</small>}</span>
          <button type="button" className="btn" onClick={() => void centreCaptions()}><AlignCenterHorizontal /> 全部居中</button>
        </div>
      )}
      <div className="cap-place">
        <button type="button" className="btn" disabled={n < 2} title={n < 2 ? "这条轨道只有这一句" : "同一轨道的其他字幕跟这一句走，位置和大小一起"} onClick={() => void unifyCaptions(clip.id)}><AlignHorizontalSpaceAround /> 全部字幕统一位置</button>
        {!off && <button type="button" className="btn" title="所有字幕轨，只改左右，不动上下" onClick={() => void centreCaptions()}><AlignCenterHorizontal /> 全部居中</button>}
      </div>
      <p className="hint">「统一位置」让「{trackLabels(p).get(hit.track.id)}」的 {n} 句都跟这一句，位置和大小一起。「全部居中」管所有字幕轨，只改左右。</p>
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
