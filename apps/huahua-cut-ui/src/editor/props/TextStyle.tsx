// 文字样式的全部选项。选一条和多选共用：show 是显示谁的数值，onto 是改哪些；只写改动过的那一项。
import { AlignCenter, AlignLeft, AlignRight, Bold, Italic } from "lucide-react";
import { useCut } from "@/lib/store";
import type { Clip, TextStyle } from "@/lib/types";
import { TEXT_PRESETS } from "../looks";
import { trackLabels } from "../Timeline";
import { BASE_STYLE, commitEdit, copyLook, editStyle, presetPatch, sameTrack, showStyle, type StylePatch, useTextScope } from "../stage/edit";
import { MIXED, MixedNote, pct, Section, signed, Slider, Swatches } from "./controls";

const FONTS: [string, string][] = [["", "默认"], ["Microsoft YaHei UI", "微软雅黑"], ["SimHei", "黑体"], ["SimSun", "宋体"], ["KaiTi", "楷体"], ["FangSong", "仿宋"], ["STXingkai", "行楷"], ["Arial", "Arial"], ["Georgia", "Georgia"], ["Impact", "Impact"]];
const ANIMS = [["", "无"], ["pop", "弹出"], ["bounce", "弹跳"], ["fade", "渐显"], ["typewriter", "打字"], ["karaoke", "卡拉OK"]];

/** 用 8 向阴影模拟描边：小字号下 -webkit-text-stroke 会把字吃掉 */
const ring = (c: string) => [[-1, -1], [1, -1], [-1, 1], [1, 1], [0, -1.4], [0, 1.4], [-1.4, 0], [1.4, 0]].map(([x, y]) => `${x}px ${y}px 0 ${c}`).join(",");

/** 没写的项等于什么，和 textdraw 的画法一致；比较几条是否相同时用 */
const read: { [K in keyof Required<TextStyle>]: (s: TextStyle) => string | number | boolean } = {
  font: (s) => s.font || "", size: (s) => s.size, color: (s) => (s.color || "#FFFFFF").toUpperCase(),
  stroke: (s) => (s.stroke || "").toUpperCase(), strokeWidth: (s) => s.strokeWidth || 0.12, background: (s) => (s.background || "").toUpperCase(),
  bold: (s) => !!s.bold, italic: (s) => !!s.italic, align: (s) => s.align || "center", animation: (s) => s.animation || "", highlight: (s) => (s.highlight || "#FF5FA2").toUpperCase(),
  shadow: (s) => (s.shadow || "").toUpperCase(), shadowBlur: (s) => s.shadowBlur ?? 0.3, lineHeight: (s) => s.lineHeight || 1.25, letterSpacing: (s) => s.letterSpacing || 0,
};

export function StyleFields({ show, onto }: { show: Clip[]; onto: Clip[] }) {
  const st: TextStyle = show[0].style || BASE_STYLE;
  const mixed = (k: keyof TextStyle) => show.length > 1 && show.some((c) => read[k](c.style || BASE_STYLE) !== read[k](st));
  const set = (patch: StylePatch, label: string) => commitEdit(editStyle(onto, patch), onto.length > 1 ? `${label}（${onto.length} 条）` : label);
  /** 一个数值项的公共参数 */
  const num = (k: "size" | "strokeWidth" | "shadowBlur" | "letterSpacing" | "lineHeight", label: string) => ({
    label, value: read[k](st) as number, mixed: mixed(k), onLive: (v: number) => showStyle(onto, { [k]: v }), onCommit: (v: number) => set({ [k]: v }, label),
  });
  const color = (k: "color" | "shadow" | "background" | "highlight", label: string, blank = "") => ({
    mixed: mixed(k), onLive: (c: string) => showStyle(onto, { [k]: c || blank }), onPick: (c: string) => set({ [k]: c || blank }, label),
  });
  const stroke = (c: string): StylePatch => (x) => ({ stroke: c, ...(c && !x.style?.strokeWidth && { strokeWidth: 0.12 }) });
  const flag = (k: "bold" | "italic") => ({ className: `btn icon ${mixed(k) ? "mixed" : st[k] ? "on" : ""}`, "aria-pressed": mixed(k) ? ("mixed" as const) : !!st[k] });
  const align = read.align(st), font = read.font(st) as string;
  const some = (k: "stroke" | "shadow" | "animation", v?: string) => show.some((c) => (v ? c.style?.[k] === v : !!c.style?.[k]));
  return (
    <>
      <Section title="预设样式">
        <div className="tpreset-grid">
          {TEXT_PRESETS.map((p) => (
            <div key={p.name} className="tpreset" onClick={() => set(presetPatch(p.style), "花字")}
              style={{ color: p.style.color, textShadow: p.style.stroke ? ring(p.style.stroke) : undefined, background: (p.style as Partial<TextStyle>).background, fontWeight: p.style.bold ? 800 : 500 }}>
              {p.name}
            </div>
          ))}
        </div>
      </Section>
      <Section title="字体" right={<MixedNote on={mixed("bold") || mixed("italic") || mixed("align")} />}>
        <div className="font-row">
          <select className="sel" aria-label="字体" value={mixed("font") ? MIXED : font} onChange={(e) => set({ font: e.target.value }, "字体")}>
            {mixed("font") && <option value={MIXED} disabled>{MIXED}</option>}
            {!mixed("font") && !FONTS.some(([f]) => f === font) && <option value={font}>{font}</option>}
            {FONTS.map(([f, n]) => <option key={f} value={f} style={{ fontFamily: f || undefined }}>{n}</option>)}
          </select>
          <div className="btn-row tight">
            <button type="button" {...flag("bold")} title="加粗" aria-label="加粗" onClick={() => set({ bold: mixed("bold") || !st.bold }, "加粗")}><Bold /></button>
            <button type="button" {...flag("italic")} title="斜体" aria-label="斜体" onClick={() => set({ italic: mixed("italic") || !st.italic }, "斜体")}><Italic /></button>
            {([["left", AlignLeft, "左对齐"], ["center", AlignCenter, "居中"], ["right", AlignRight, "右对齐"]] as const).map(([k, Icon, n]) => (
              <button type="button" key={k} className={`btn icon ${!mixed("align") && align === k ? "on" : ""}`} title={`${n}（多行文字）`} aria-label={n} aria-pressed={!mixed("align") && align === k} onClick={() => set({ align: k }, "对齐")}><Icon /></button>
            ))}
          </div>
        </div>
        <Slider {...num("size", "字号")} min={0.02} max={0.2} step={0.001} reset={0.055} fmt={(v) => `${Math.round(v * 1000)}`} />
        <Slider {...num("letterSpacing", "字间距")} min={-0.2} max={1} fmt={signed} />
        <Slider {...num("lineHeight", "行间距")} min={0.8} max={3} step={0.05} reset={1.25} fmt={(v) => v.toFixed(2)} />
      </Section>
      <Section title="颜色" right={<MixedNote on={mixed("color")} />}><Swatches value={st.color} {...color("color", "颜色", "#FFFFFF")} /></Section>
      <Section title="描边" right={<MixedNote on={mixed("stroke")} />}>
        <Swatches allowNone value={st.stroke || ""} mixed={mixed("stroke")} onLive={(c) => showStyle(onto, stroke(c))} onPick={(c) => set(stroke(c), "描边")} />
        {some("stroke") && <Slider {...num("strokeWidth", "粗细")} min={0.02} max={0.4} reset={0.12} fmt={pct} />}
      </Section>
      <Section title="阴影" right={<MixedNote on={mixed("shadow")} />}>
        <Swatches allowNone value={st.shadow || ""} {...color("shadow", "阴影")} />
        {some("shadow") && <Slider {...num("shadowBlur", "模糊")} min={0.01} max={1} reset={0.3} fmt={pct} />}
      </Section>
      <Section title="底色" right={<MixedNote on={mixed("background")} />}>
        <Swatches allowNone value={st.background && st.background.startsWith("#") ? st.background : st.background ? "#000000" : ""} {...color("background", "文字底色")} />
      </Section>
      <Section title="文字动画" right={<MixedNote on={mixed("animation")} />}>
        <div className="chip-grid">
          {ANIMS.map(([k, n]) => (
            <button type="button" key={k} className={!mixed("animation") && (st.animation || "") === k ? "on" : ""} onClick={() => set({ animation: k }, "文字动画")}>{n}</button>
          ))}
        </div>
        {some("animation", "karaoke") && <div className="field" style={{ marginTop: 10 }}><label>高亮色<MixedNote on={mixed("highlight")} /></label><Swatches value={st.highlight || "#FF5FA2"} {...color("highlight", "高亮色", "#FF5FA2")} /></div>}
      </Section>
    </>
  );
}

/** 应用到：仅这条 / 同轨道全部。选择会记住，画面上拖动位置也按它来 */
export function ScopeBar({ clip }: { clip: Clip }) {
  const { scope, setScope } = useTextScope();
  const p = useCut((s) => s.project);
  const all = sameTrack(p, clip), n = all.length;
  const track = p?.tracks.find((t) => t.clips.some((c) => c.id === clip.id));
  if (n < 2) return null;
  return (
    <div className="scope" role="group" aria-label="应用到">
      <div className="scope__h">
        <span>应用到</span>
        <div className="seg">
          <button type="button" className={scope === "one" ? "on" : ""} aria-pressed={scope === "one"} onClick={() => setScope("one")}>仅这条</button>
          <button type="button" className={scope === "track" ? "on" : ""} aria-pressed={scope === "track"} onClick={() => setScope("track")}>同轨道全部</button>
        </div>
      </div>
      <p className="hint">{scope === "track" ? <>样式和位置会同时改「{track && p && trackLabels(p).get(track.id)}」轨道的 <b>{n}</b> 条，文字内容不变</> : "现在只改这 1 条"}</p>
      <button type="button" className="btn scope__copy" title="把字号、字体、颜色、位置等一次套给同轨道的其他文字，文字内容不变" onClick={() => void commitEdit(copyLook(clip, all), "套用到同轨道全部")}>把这条的样式应用到同轨道全部（{n} 条）</button>
    </div>
  );
}
