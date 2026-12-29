import { BookmarkPlus, Pencil, Trash2, X } from "lucide-react";
import { useEffect, useState } from "react";
import { create } from "zustand";
import { api } from "@/lib/api";
import { applyOps, fits, partNames, PARTS, type Part, type Preset, take, touched } from "@/lib/presets";
import { findClip, useCut } from "@/lib/store";
import type { Clip, Grade, Project, TextStyle, Track } from "@/lib/types";
import { ask } from "@/fx/confirm";
import { ContextMenu } from "./ContextMenu";
import { chosen, hostsOf, landed, pictureTargets, say } from "./land";
import { FX_DRAG, PRESET_DRAG } from "./fx/lane";
import { LibCard } from "./LibCard";
import { gradeCss } from "./looks";
import { endTrial, tryPatches } from "./trial";

interface Store { list?: Preset[]; error?: string; /** 正在给哪个片段存预设 */ from?: string }
const usePresets = create<Store>(() => ({}));

async function load() {
  try { usePresets.setState({ list: (await api.presets()).presets, error: undefined }); }
  catch (e) { usePresets.setState({ error: (e as Error).message }); }
}
/** 先读最新的一份再改，不会盖掉别处刚存的 */
async function change(f: (list: Preset[]) => Preset[]): Promise<boolean> {
  try {
    const now = (await api.presets()).presets;
    usePresets.setState({ list: (await api.savePresets(f(now))).presets, error: undefined });
    return true;
  } catch (e) {
    useCut.getState().toast((e as Error).message, "err");
    return false;
  }
}

/** 右键「存为预设」、属性栏都从这里打开 */
export const savePresetFrom = (clipId: string) => usePresets.setState({ from: clipId });

type Target = { clip: Clip; track: Track };
/** 套到哪几段：选中的；没选就是主轨播放头下的那一段，播放头在片尾时是最后一段 */
function targets(p: Project): Target[] {
  const s = useCut.getState(), picked = hostsOf(p, chosen(s)), ids = picked.length ? picked : pictureTargets(p, [], s.playheadUs).clips.map((c) => c.id);
  return ids.map((id) => findClip(p, id)).filter((x): x is NonNullable<typeof x> => !!x);
}
const KIND: Record<string, string> = { video: "视频", image: "图片", audio: "声音", text: "文字", caption: "字幕", solid: "色块", freeze: "定格画面", effect: "特效条", compound: "复合片段" };
/** 每部分要用在什么片段上 */
const NEEDS: Record<Part, string> = { picture: "画面或文字", grade: "视频或图片", effects: "视频或图片", anim: "画面或文字", sound: "有声音的片段", text: "文字或字幕" };
function why(preset: Preset, list: Target[]) {
  if (!list.length) return useCut.getState().project?.tracks.some((t) => t.clips.length) ? "播放头下没有画面。先在时间线上点选一段，再点「＋」" : "时间线上还没有片段，先放一段进去再用预设";
  if (list.every((x) => x.track.locked)) return "轨道已锁定，先解锁";
  const has = PARTS.filter((x) => preset.parts[x.id]), kinds = [...new Set(list.map((x) => KIND[x.clip.kind] || "片段"))].join("、");
  return `用不上：「${preset.name}」只存了${partNames(preset).join("、")}，选中的是${kinds}。换选${[...new Set(has.map((x) => NEEDS[x.id]))].join("，或")}`;
}

/** 从素材面板把预设拖到了时间线上的某一段 */
export async function dropPreset(id: string, clipId?: string) {
  const s = useCut.getState(), preset = usePresets.getState().list?.find((x) => x.id === id), hit = clipId ? findClip(s.project, clipId) : undefined;
  if (!preset) return;
  if (!hit) return say("把预设拖到片段上，松开就用到那一段");
  await useIt(preset, [hit]);
}

async function useIt(preset: Preset, onto?: Target[]): Promise<boolean> {
  endTrial();
  const s = useCut.getState(), list = onto ?? (s.project ? targets(s.project) : []), { ops, ids } = applyOps(preset, list);
  if (!ops.length) { say(why(preset, list)); return false; }
  const ok = await s.apply(ops, `用预设「${preset.name}」`);
  if (ok) {
    landed(ids);
    if (list.length > ids.length) say(`用在 ${ids.length} 段上，另外 ${list.length - ids.length} 段锁着或用不上`);
  }
  return ok;
}

function preview(preset: Preset) {
  const s = useCut.getState(), list = s.project ? targets(s.project) : [], { ops } = applyOps(preset, list);
  if (!ops.length) return say(why(preset, list));
  const patches: Record<string, Record<string, unknown>> = {};
  for (const o of ops) { const a = o.args as { clipId: string; patch: Record<string, unknown> }; patches[a.clipId] = { ...patches[a.clipId], ...a.patch }; }
  tryPatches(`preset:${preset.id}`, patches);
}

function Sample({ preset }: { preset: Preset }) {
  const style = (preset.parts.text?.style || undefined) as TextStyle | undefined, grade = (preset.parts.grade?.grade || undefined) as Grade | undefined;
  if (style) return <div className="sw" style={{ color: style.color, fontStyle: style.italic ? "italic" : undefined, fontWeight: style.bold ? 800 : 500, WebkitTextStroke: style.stroke ? `3px ${style.stroke}` : undefined, paintOrder: "stroke fill", background: style.background || undefined }}>字</div>;
  if (Object.keys(preset.parts).length === 1 && preset.parts.sound) return <div className="sw stk">🔊</div>;
  return <div className="sw sw-sample" style={{ filter: gradeCss(grade) || undefined }} />;
}

/** 素材面板的「我的预设」 */
export function PresetTab() {
  const { list, error } = usePresets();
  const picked = useCut((s) => (s.selection.length ? s.selection[0] : ""));
  const [menu, setMenu] = useState<{ x: number; y: number; id: string } | null>(null);
  const [renaming, setRenaming] = useState("");
  useEffect(() => { void load(); }, []);
  const rename = (p: Preset, name: string) => { setRenaming(""); if (name.trim() && name.trim() !== p.name) void change((l) => l.map((x) => (x.id === p.id ? { ...x, name: name.trim() } : x))); };
  const remove = async (p: Preset) => { if (await ask({ title: `删除预设「${p.name}」？`, body: "已经用过它的片段不受影响。删掉以后找不回来。", ok: "删除预设", danger: true })) void change((l) => l.filter((x) => x.id !== p.id)); };
  const at = list?.find((p) => p.id === menu?.id);
  return (
    <>
      <button type="button" className="btn ps-save" disabled={!picked} title={picked ? undefined : "先在时间线上选中一个片段"} onClick={() => savePresetFrom(picked)}><BookmarkPlus /> 把选中的片段存为预设</button>
      {error && <div className="lib-hint" role="alert">{error}</div>}
      {list && !list.length && !error && <div className="media-empty"><BookmarkPlus /><b>还没有预设</b><span>选中一个调好的片段，存下来以后随时再用</span></div>}
      {!!list?.length && (
        <>
          <div className="lib-hint">点一下预览，点「＋」用到选中的片段上，可以一次用到多段；也可以拖到片段上</div>
          <div className="preset-grid" role="listbox" aria-label="我的预设">
            {list.map((p) => renaming === p.id ? (
              <div key={p.id} className="preset lib-card"><div className="lib-card__pic"><Sample preset={p} /></div>
                <input className="fname-in" autoFocus aria-label="预设名字" defaultValue={p.name} maxLength={40} onFocus={(e) => e.target.select()} onBlur={(e) => rename(p, e.target.value)}
                  onKeyDown={(e) => { e.stopPropagation(); if (e.key === "Enter") e.currentTarget.blur(); if (e.key === "Escape") { e.currentTarget.value = p.name; e.currentTarget.blur(); } }} />
              </div>
            ) : (
              <LibCard key={p.id} id={`preset:${p.id}`} name={p.name} addTitle="用到选中的片段上" onPreview={() => preview(p)} onAdd={() => useIt(p)}
                drag={{ draggable: true, onDragStart: (e) => { endTrial(); e.dataTransfer.setData(FX_DRAG, JSON.stringify({ preset: p.id, name: p.name })); e.dataTransfer.setData(PRESET_DRAG, p.id); e.dataTransfer.effectAllowed = "copy"; }, onContextMenu: (e) => { e.preventDefault(); setMenu({ x: e.clientX, y: e.clientY, id: p.id }); } }}
                extra={<><small className="ps-parts" title={partNames(p).join("、")}>{partNames(p).join("、")}</small>
                  <span className="ps-acts"><button type="button" title="改名" aria-label={`改名 ${p.name}`} onClick={(e) => { e.stopPropagation(); setRenaming(p.id); }}><Pencil /></button><button type="button" title="删除" aria-label={`删除预设 ${p.name}`} onClick={(e) => { e.stopPropagation(); void remove(p); }}><Trash2 /></button></span></>}>
                <Sample preset={p} />
              </LibCard>
            ))}
          </div>
        </>
      )}
      {menu && at && (
        <ContextMenu x={menu.x} y={menu.y} label="预设操作" onClose={() => setMenu(null)}>
          <button role="menuitem" onClick={() => void useIt(at)}><BookmarkPlus /> 用到选中的片段上</button>
          <button role="menuitem" onClick={() => setRenaming(at.id)}><Pencil /> 改名</button>
          <hr />
          <button role="menuitem" className="danger" onClick={() => void remove(at)}><Trash2 /> 删除</button>
        </ContextMenu>
      )}
    </>
  );
}

/** 「存为预设」：起名字，勾选存哪些 */
export function SavePreset() {
  const from = usePresets((s) => s.from);
  const project = useCut((s) => (from ? s.project : undefined)), hit = from ? findClip(project, from) : undefined;
  if (!from || !hit) return null;
  return <SaveBox key={from} clip={hit.clip} track={hit.track} />;
}

function SaveBox({ clip, track }: { clip: Clip; track: Track }) {
  const parts = PARTS.filter((p) => fits(p.id, clip, track));
  const [on, setOn] = useState<Set<Part>>(() => { const t = parts.filter((p) => touched(p.id, clip)).map((p) => p.id); return new Set(t.length ? t : parts.slice(0, 1).map((p) => p.id)); });
  const [name, setName] = useState("");
  const [busy, setBusy] = useState(false);
  const close = () => usePresets.setState({ from: undefined });
  const auto = parts.filter((p) => on.has(p.id)).map((p) => p.name).join("、");
  const save = async () => {
    if (!on.size || busy) return;
    setBusy(true);
    const preset: Preset = { id: `ps_${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`, name: name.trim() || auto, kind: clip.kind, durationUs: clip.durationUs, parts: Object.fromEntries([...on].map((p) => [p, take(p, clip)])) };
    const ok = await change((l) => [preset, ...l]);
    setBusy(false);
    if (!ok) return;
    close();
    useCut.getState().toast(`已存为预设「${preset.name}」，在素材面板的「预设」里`, "ok");
  };
  useEffect(() => {
    const k = (e: KeyboardEvent) => { if (e.key === "Escape") { e.stopPropagation(); close(); } };
    window.addEventListener("keydown", k, true);
    return () => window.removeEventListener("keydown", k, true);
  }, []);
  return (
    <div className="modal-mask" onClick={close}>
      <form className="modal ps-box" role="dialog" aria-label="存为预设" onClick={(e) => e.stopPropagation()} onSubmit={(e) => { e.preventDefault(); void save(); }} onKeyDown={(e) => e.stopPropagation()}>
        <div className="hd">存为预设<button type="button" className="btn ghost icon" aria-label="关闭" onClick={close}><X /></button></div>
        <div className="bd">
          <input autoFocus aria-label="预设名字" placeholder={auto || "起个名字"} value={name} maxLength={40} onChange={(e) => setName(e.target.value)} />
          <fieldset>
            <legend>存哪些参数</legend>
            {parts.map((p) => (
              <label key={p.id}>
                <input type="checkbox" checked={on.has(p.id)} onChange={(e) => { const n = new Set(on); if (e.target.checked) n.add(p.id); else n.delete(p.id); setOn(n); }} />
                <span><b>{p.name}</b>{!touched(p.id, clip) && <em>没调过，用上会恢复默认</em>}<small>{p.hint}</small></span>
              </label>
            ))}
          </fieldset>
        </div>
        <div className="ft"><button type="button" className="btn" onClick={close}>取消</button><button type="submit" className="btn btn-glow" disabled={!on.size || busy}>保存</button></div>
      </form>
    </div>
  );
}
