// 属性栏里的特效、滤镜条、调节条、转场，以及片段上附着的特效清单。
import { Crosshair, SquareSplitVertical, Trash2 } from "lucide-react";
import { useEffect } from "react";
import { findClip, useCut } from "@/lib/store";
import { clipFx, isStrip, limitText, transitionMax } from "@/lib/fx";
import type { Clip, Mask, Track } from "@/lib/types";
import { US } from "@/lib/util";
import { DEFAULT_GRADE, EFFECTS, LOOKS, TRANSITIONS } from "../looks";
import { MaskParams } from "../mask/MaskFields";
import { useMaskEdit } from "../mask/edit";
import { pct, secs, Slider } from "../props/controls";
import { commitLive, setLive } from "../stage/live";
import "./fx.css";

const st = useCut.getState;
const patch = (c: Clip, p: Record<string, unknown>, label: string) => commitLive([{ type: "set_clip", args: { clipId: c.id, patch: p } }], label);
const remove = (c: Clip, label: string) => { void st().apply([{ type: "delete_clips", args: { clipIds: [c.id] } }], label); st().select([]); };

/** 这一段最长能拉到多少：附在片段上的到片段末尾，特效轨上的到后一个特效 */
export function fxRoom(track: Track, c: Clip): { us: number; why?: string } {
  if (c.host) return { us: c.host.startUs + c.host.durationUs - c.startUs, why: "片段到这里结束" };
  const next = track.clips.filter((x) => x.id !== c.id && x.startUs >= c.startUs + c.durationUs - 1000).sort((a, b) => a.startUs - b.startUs)[0];
  return next ? { us: next.startUs - c.startUs, why: "后面紧跟着另一个特效" } : { us: 600 * US };
}

function Length({ clip, track }: { clip: Clip; track: Track }) {
  const room = fxRoom(track, clip), max = Math.max(0.1, Math.floor(room.us / 1e5) / 10), now = clip.durationUs / US;
  return (
    <>
      <Slider label="时长" value={now} min={0.1} max={Math.max(max, now)} step={0.1} reset={Math.min(2, max)} log={max > 20} fmt={secs}
        onCommit={(v) => st().apply([{ type: "trim_clip", args: { clipId: clip.id, side: "right", toUs: Math.round(clip.startUs + (v >= max ? Math.min(room.us, v * US) : v * US)) } }], "特效时长")} />
      {room.why && now >= max - 0.05 && <p className="hint">最长 {max.toFixed(1)} 秒，{room.why}。</p>}
    </>
  );
}

export function EffectFields({ clip, track }: { clip: Clip; track: Track }) {
  const cur = clip.effects?.[0], strip = isStrip(clip), g = { ...DEFAULT_GRADE, ...clip.grade };
  return (
    <>
      <p className="hint fx-where">{clip.host ? "只作用于这一段画面，跟着片段走。" : "作用于它下面的所有画面。"}</p>
      {cur !== "adjust" && (
        <div className="preset-grid fx-kinds">
          {cur === "filter"
            ? LOOKS.map((l) => (
              <button type="button" key={l.id} className={`preset ${g.look === l.id ? "on" : ""}`} aria-pressed={g.look === l.id} onClick={() => g.look !== l.id && patch(clip, { grade: { look: l.id }, name: l.name }, `滤镜·${l.name}`)}>
                <div className="sw sw-sample" style={{ filter: l.css }} />{l.name}
              </button>))
            : EFFECTS.map((f) => (
              <button type="button" key={f.id} className={`preset ${cur === f.id ? "on" : ""}`} aria-pressed={cur === f.id} onClick={() => cur !== f.id && patch(clip, { effects: [f.id], name: f.name }, "换特效")}>
                <div className={`sw fxsw fx-${f.id}`} />{f.name}
              </button>))}
        </div>
      )}
      {cur === "filter" && <Slider label="强度" value={g.intensity} min={0} max={1} reset={1} fmt={pct} onLive={(v) => setLive({ [clip.id]: { grade: { ...g, intensity: v } } })} onCommit={(v) => patch(clip, { grade: { intensity: v } }, "滤镜强度")} />}
      {!strip && <Slider label="强弱" value={clip.strength ?? 0.5} min={0} max={1} reset={0.5} fmt={pct} onLive={(v) => setLive({ [clip.id]: { strength: v } })} onCommit={(v) => patch(clip, { strength: v }, "特效强弱")} />}
      <Length clip={clip} track={track} />
      <div className="btn-row fx-acts">
        {clip.host && <button type="button" className="btn" title="放回特效轨，作用于下面所有画面" onClick={() => void st().apply([{ type: "detach_effect", args: { clipId: clip.id } }], "拆回特效轨", (r) => r[0]?.clipIds && st().select(r[0].clipIds))}><SquareSplitVertical /> 拆回特效轨</button>}
        <button type="button" className="btn" onClick={() => remove(clip, "删除特效")}><Trash2 /> 删除</button>
      </div>
    </>
  );
}

const SHAPES: [string, string][] = [["", "整个画面"], ["rect", "矩形"], ["circle", "圆形"]];
export function AreaFields({ clip }: { clip: Clip }) {
  const m = clip.mask, t = useCut((s) => s.playheadUs), here = t >= clip.startUs && t < clip.startUs + clip.durationUs;
  useEffect(() => {
    useMaskEdit.setState({ clipId: clip.id });
    return () => useMaskEdit.setState({ clipId: undefined, draft: undefined });
  }, [clip.id]);
  const goto = () => { st().setPlaying(false); st().seek(clip.startUs); window.dispatchEvent(new Event("cut-show-playhead")); };
  const pick = (shape: string) => {
    if ((m?.shape || "") === shape) return;
    if (shape && !here) goto(); // 播放头不在特效上，画面里看不到框
    const next: Partial<Mask> | null = shape ? { shape, h: m?.h ?? 0.4, ...(shape === "rect" && { w: m?.w || 0.4 }) } : null;
    void patch(clip, { mask: next }, shape ? "特效区域" : "作用于整个画面");
  };
  return (
    <div className="mask-fields keyed">
      <div className="seg full" role="group" aria-label="作用区域">
        {SHAPES.map(([k, n]) => <button type="button" key={k} className={(m?.shape || "") === k ? "on" : ""} aria-pressed={(m?.shape || "") === k} onClick={() => pick(k)}>{n}</button>)}
      </div>
      {m ? (
        <>
          {here
            ? <p className="hint">在画面上拖动方框移动，拖边角改大小，拖下面的圆旋转。要跟着人走，就在不同时刻点 ◆ 记下位置。</p>
            : <button type="button" className="btn fx-goto" onClick={goto}><Crosshair /> 播放头不在特效上，点这里过去</button>}
          <MaskParams clip={clip} noun="区域" />
        </>
      ) : <p className="hint">选矩形或圆形，只处理画面的一块，例如给脸或招牌打码。</p>}
    </div>
  );
}

export function TransitionFields({ clip }: { clip: Clip }) {
  const project = useCut((s) => s.project), host = clip.host!, tr = host.transitionIn!;
  const track = findClip(project, host.id)?.track;
  if (!track) return null;
  const limit = transitionMax(track, host), max = Math.max(0.1, Math.floor(limit.us / 1e5) / 10);
  const put = (p: Partial<typeof tr>, label: string) => commitLive([{ type: "set_clip", args: { clipId: host.id, patch: { transitionIn: { ...tr, ...p } } } }], label);
  return (
    <>
      <div className="preset-grid fx-kinds">
        {TRANSITIONS.map((x) => (
          <button type="button" key={x.id} className={`preset ${tr.kind === x.id ? "on" : ""}`} aria-pressed={tr.kind === x.id} onClick={() => tr.kind !== x.id && put({ kind: x.id }, `转场·${x.name}`)}>
            <div className={`sw sw-sample smp-${x.id}`} />{x.name}
          </button>
        ))}
      </div>
      <Slider label="时长" value={Math.min(tr.durationUs, host.durationUs) / US} min={0.1} max={max} step={0.1} reset={Math.min(max, (st().settings.transitionDurUs || US / 2) / US)} fmt={secs}
        onLive={(v) => setLive({ [host.id]: { transitionIn: { ...tr, durationUs: Math.round(v * US) } } })} onCommit={(v) => put({ durationUs: Math.round(v * US) }, "转场时长")} />
      <p className="hint">{limitText(limit)}。</p>
      <div className="btn-row fx-acts"><button type="button" className="btn" onClick={() => remove(clip, "删除转场")}><Trash2 /> 删除</button></div>
    </>
  );
}

/** 片段上附着的特效：点名字去改，右边拆开、删除 */
export function AttachedList({ clip }: { clip: Clip }) {
  return (
    <ul className="fx-list">
      {clipFx(clip).map((f) => (
        <li key={f.id}>
          <button type="button" className="fx-list__n" title="选中它，调强弱、区域和时长" onClick={() => st().select([f.id])}>
            <b>{f.name}</b>{f.mask && <em>指定区域</em>}<span>{f.durationUs >= clip.durationUs - 1000 ? "整段" : `${((f.startUs - clip.startUs) / US).toFixed(1)}–${((f.startUs + f.durationUs - clip.startUs) / US).toFixed(1)} 秒`}</span>
          </button>
          <button type="button" className="ic" title="拆回特效轨" aria-label={`把${f.name}拆回特效轨`} onClick={() => void st().apply([{ type: "detach_effect", args: { clipId: f.id } }], "拆回特效轨")}><SquareSplitVertical /></button>
          <button type="button" className="ic" title="删除" aria-label={`删除${f.name}`} onClick={() => void st().apply([{ type: "delete_clips", args: { clipIds: [f.id] } }], "删除特效")}><Trash2 /></button>
        </li>
      ))}
    </ul>
  );
}
