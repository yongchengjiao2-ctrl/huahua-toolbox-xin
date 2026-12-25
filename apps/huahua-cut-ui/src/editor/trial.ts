// 点素材面板的卡片：先在播放器里看看样子，不写进草稿。点「+」才真的加上。
// 选别的片段、换分页、点别处、按 Esc 或改了草稿都会收起。
import { shownProject, useCut } from "@/lib/store";
import type { Clip, Grade, Project, TextStyle, Track, Transition } from "@/lib/types";
import { withFx } from "@/lib/fx";
import { US } from "@/lib/util";
import { DEFAULT_GRADE } from "./looks";
import { blocked, chosen, joinTargets, pictureTargets, say } from "./land";

/** 看过以后把播放头放回原处；播放头又被挪过就不动 */
let back: { from: number; to: number } | undefined;
let stop: (() => void) | undefined;

export function endTrial() {
  stop?.();
  stop = undefined;
  const s = useCut.getState();
  if (!s.trial) return;
  const home = back && Math.abs(s.playheadUs - back.to) < 1 ? back.from : undefined;
  back = undefined;
  useCut.setState({ trial: undefined, ...(home !== undefined ? { playheadUs: home } : {}) });
}

function show(key: string, project: Project, seek?: number) {
  const s = useCut.getState();
  endTrial();
  const from = useCut.getState().playheadUs;
  if (seek !== undefined && seek !== from) back = { from, to: seek };
  useCut.setState({ trial: { key, project }, playing: false, ...(seek !== undefined ? { playheadUs: seek } : {}) });
  const { selection, leftTab, project: base } = s;
  const off = useCut.subscribe((n) => { if (n.trial && (n.selection !== selection || n.leftTab !== leftTab || n.project !== base || n.view !== "editor")) endTrial(); });
  const down = (e: PointerEvent) => { if (!(e.target as Element).closest?.(".lib")) endTrial(); };
  const esc = (e: KeyboardEvent) => {
    if (e.key !== "Escape" || !useCut.getState().trial || document.querySelector(".modal-mask, .hh-layer, .menu, .hh-pop")) return;
    e.preventDefault();
    e.stopImmediatePropagation();
    endTrial();
  };
  window.addEventListener("pointerdown", down, true);
  window.addEventListener("keydown", esc, true);
  stop = () => { off(); window.removeEventListener("pointerdown", down, true); window.removeEventListener("keydown", esc, true); };
}

const patchClips = (p: Project, ids: string[], f: (c: Clip) => Clip): Project => ({ ...p, tracks: p.tracks.map((t) => (t.clips.some((c) => ids.includes(c.id)) ? { ...t, clips: t.clips.map((c) => (ids.includes(c.id) ? f(c) : c)) } : t)) });
const base = () => { const s = useCut.getState(); return blocked() || shownProject({ project: s.project, mcpPreview: s.mcpPreview }) !== s.project ? undefined : s.project; };

/** 滤镜、调节。看不到目标片段时，临时把播放头放到它上面 */
export function tryGrade(key: string, patch: Partial<Grade>) {
  const p = base(), s = useCut.getState();
  if (!p) return;
  const { clips, problem } = pictureTargets(p, chosen(s), s.playheadUs);
  if (problem) return say(problem);
  const c = clips.find((x) => s.playheadUs >= x.startUs && s.playheadUs < x.startUs + x.durationUs);
  show(key, patchClips(p, clips.map((x) => x.id), (x) => ({ ...x, grade: { ...DEFAULT_GRADE, ...(x.grade || {}), ...patch } })), c ? undefined : clips[0].startUs + Math.round(clips[0].durationUs / 2));
}

/** 选中的滤镜条、调节条换个样子看看 */
export function tryStrip(key: string, strip: Clip, patch: Partial<Grade>) {
  const p = base(), t = useCut.getState().playheadUs, host = strip.host;
  if (!p) return;
  const next = { ...strip, grade: { ...DEFAULT_GRADE, ...(strip.grade || {}), ...patch } };
  show(key, patchClips(p, [host?.id ?? strip.id], (x) => (host ? withFx(x, next) : next)), t >= strip.startUs && t < strip.startUs + strip.durationUs ? undefined : strip.startUs + Math.round(strip.durationUs / 2));
}

/** 我的预设：把要改的字段叠到这几段上看看 */
export function tryPatches(key: string, patches: Record<string, Record<string, unknown>>) {
  const p = base(), s = useCut.getState(), ids = Object.keys(patches);
  if (!p) return;
  const list = p.tracks.flatMap((t) => t.clips).filter((c) => ids.includes(c.id)), on = list.find((x) => s.playheadUs >= x.startUs && s.playheadUs < x.startUs + x.durationUs);
  if (list.length) show(key, patchClips(p, ids, (c) => ({ ...c, ...patches[c.id] }) as Clip), on ? undefined : list[0].startUs + Math.round(list[0].durationUs / 2));
}

/** 转场：从接缝前一点放到转场结束，再回到原处 */
export function tryTransition(key: string, transition: Transition) {
  const p = base(), s = useCut.getState();
  if (!p) return;
  const { clips, problem } = joinTargets(p, chosen(s), s.playheadUs);
  if (problem) return say(problem);
  const c = clips[0], from = Math.max(0, c.startUs - 0.4 * US), end = c.startUs + Math.min(transition.durationUs, c.durationUs) + 0.3 * US;
  show(key, patchClips(p, [c.id], (x) => ({ ...x, transitionIn: transition })), from);
  const home = back?.from ?? from;
  useCut.setState({ playing: true });
  const off = useCut.subscribe((n) => {
    if (n.trial?.key !== key) return off();
    if (n.playing && n.playheadUs < end) return;
    off();
    back = undefined;
    const paused = !n.playing && n.playheadUs < end; // 用户自己按了暂停：停在原地
    useCut.setState({ playing: false });
    endTrial();
    if (!paused) useCut.setState({ playheadUs: home });
    window.dispatchEvent(new Event("cut-show-playhead"));
  });
}

const added = (p: Project, kind: Track["kind"], c: Partial<Clip>): Project => {
  const at = useCut.getState().playheadUs;
  const clip = { id: "trial", kind: "text", startUs: Math.round(at - 1.2 * US), inUs: 0, durationUs: 4 * US, speed: 1, volume: 1, transform: { x: 0, y: 0, scale: 1, rotation: 0, opacity: 1 }, ...c } as Clip;
  return { ...p, tracks: [{ id: "trial", kind, name: "预览", clips: [clip] }, ...p.tracks] };
};
export function tryText(key: string, text: string, style: Partial<TextStyle>, y = -0.45, sticker = false) {
  const p = base();
  if (p) show(key, added(p, sticker ? "sticker" : "text", { text, style: style as TextStyle, transform: { x: 0, y, scale: 1, rotation: 0, opacity: 1 } }));
}
export function tryEffect(key: string, effect: string) {
  const p = base();
  if (p) show(key, added(p, "effect", { kind: "effect", effects: [effect], name: "" }));
}
