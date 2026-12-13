import { FlipHorizontal, MousePointerClick, RotateCcw } from "lucide-react";
import { useEffect, useState } from "react";
import { findClip, useCut } from "@/lib/store";
import type { Clip } from "@/lib/types";
import { tc, US } from "@/lib/util";
import { DEFAULT_GRADE, TEXT_PRESETS } from "./looks";

function useSetClip(clip: Clip) {
  const apply = useCut((s) => s.apply);
  return (patch: Record<string, unknown>, label: string) => apply([{ type: "set_clip", args: { clipId: clip.id, patch } }], label);
}

/** 拖动时只改本地显示，松手才提交（一次拖动 = 一步撤销） */
function Slider({ label, value, min, max, step = 0.01, fmt, onCommit }: { label: string; value: number; min: number; max: number; step?: number; fmt?: (v: number) => string; onCommit: (v: number) => void }) {
  const [v, setV] = useState(value);
  useEffect(() => setV(value), [value]);
  const commit = () => v !== value && onCommit(v);
  return (
    <div className="field">
      <label>
        {label}
        <em onDoubleClick={() => onCommit(min < 0 ? 0 : value)}>{fmt ? fmt(v) : v.toFixed(2)}</em>
      </label>
      <input type="range" min={min} max={max} step={step} value={v} onChange={(e) => setV(Number(e.target.value))} onPointerUp={commit} onKeyUp={commit} />
    </div>
  );
}

const pct = (v: number) => `${Math.round(v * 100)}%`;
const signed = (v: number) => `${v > 0 ? "+" : ""}${Math.round(v * 100)}`;

export function AdjustFields({ clip }: { clip: Clip }) {
  const set = useSetClip(clip);
  const g = { ...DEFAULT_GRADE, ...(clip.grade || {}) };
  const keys: [keyof typeof g, string][] = [
    ["exposure", "亮度"], ["contrast", "对比度"], ["saturation", "饱和度"], ["temperature", "色温"], ["tint", "色调"], ["highlights", "高光"], ["shadows", "阴影"],
  ];
  return (
    <>
      {g.look && <Slider label="滤镜强度" value={g.intensity} min={0} max={1} fmt={pct} onCommit={(v) => set({ grade: { ...g, intensity: v } }, "滤镜强度")} />}
      {keys.map(([k, name]) => (
        <Slider key={k} label={name} value={g[k] as number} min={-1} max={1} fmt={signed} onCommit={(v) => set({ grade: { ...g, [k]: v } }, name)} />
      ))}
      <button className="btn" onClick={() => set({ grade: DEFAULT_GRADE }, "重置调节")}><RotateCcw /> 重置</button>
    </>
  );
}

function PictureFields({ clip }: { clip: Clip }) {
  const set = useSetClip(clip);
  const t = clip.transform;
  const put = (k: string, v: unknown, label: string) => set({ transform: { ...t, [k]: v } }, label);
  return (
    <>
      <Slider label="缩放" value={t.scale} min={0.1} max={4} fmt={pct} onCommit={(v) => put("scale", v, "缩放")} />
      <div className="row2">
        <Slider label="X" value={t.x} min={-1} max={1} fmt={signed} onCommit={(v) => put("x", v, "位置")} />
        <Slider label="Y" value={t.y} min={-1} max={1} fmt={signed} onCommit={(v) => put("y", v, "位置")} />
      </div>
      <Slider label="旋转" value={t.rotation} min={-180} max={180} step={1} fmt={(v) => `${Math.round(v)}°`} onCommit={(v) => put("rotation", v, "旋转")} />
      <Slider label="不透明度" value={t.opacity} min={0} max={1} fmt={pct} onCommit={(v) => put("opacity", v, "不透明度")} />
      <div style={{ display: "flex", gap: 8 }}>
        <button className={`btn ${t.flipX ? "on" : ""}`} onClick={() => put("flipX", !t.flipX, "镜像")}><FlipHorizontal /> 镜像</button>
        <button className="btn" onClick={() => set({ transform: { x: 0, y: 0, scale: 1, rotation: 0, opacity: 1 } }, "重置画面")}><RotateCcw /> 重置</button>
      </div>
      {clip.kind === "solid" && (
        <div className="field" style={{ marginTop: 14 }}>
          <label>颜色</label>
          <Swatches value={clip.color || "#000000"} onPick={(c) => set({ color: c }, "颜色")} />
        </div>
      )}
    </>
  );
}

function AudioFields({ clip }: { clip: Clip }) {
  const set = useSetClip(clip);
  return (
    <>
      <Slider label="音量" value={clip.volume} min={0} max={2} fmt={(v) => `${Math.round(v * 100)}%`} onCommit={(v) => set({ volume: v }, "音量")} />
      <Slider label="淡入" value={(clip.fadeInUs || 0) / US} min={0} max={5} step={0.1} fmt={(v) => `${v.toFixed(1)}s`} onCommit={(v) => set({ fadeInUs: Math.round(v * US) }, "淡入")} />
      <Slider label="淡出" value={(clip.fadeOutUs || 0) / US} min={0} max={5} step={0.1} fmt={(v) => `${v.toFixed(1)}s`} onCommit={(v) => set({ fadeOutUs: Math.round(v * US) }, "淡出")} />
    </>
  );
}

const SPEEDS = [0.5, 1, 1.5, 2, 3, 5];

function SpeedFields({ clip }: { clip: Clip }) {
  const set = useSetClip(clip);
  return (
    <>
      <div className="field">
        <label>常规变速<em>{clip.speed.toFixed(2)}x</em></label>
        <div className="seg" style={{ width: "100%", justifyContent: "space-between" }}>
          {SPEEDS.map((s) => <button key={s} className={Math.abs(clip.speed - s) < 0.001 ? "on" : ""} onClick={() => set({ speed: s }, "变速")}>{s}x</button>)}
        </div>
      </div>
      <Slider label="倍速" value={clip.speed} min={0.1} max={10} step={0.05} fmt={(v) => `${v.toFixed(2)}x`} onCommit={(v) => set({ speed: v }, "变速")} />
      <div className="field">
        <label>时长<em>{tc(clip.durationUs)}</em></label>
      </div>
      <button className={`btn ${clip.reversed ? "on" : ""}`} onClick={() => set({ reversed: !clip.reversed }, "倒放")}>倒放</button>
    </>
  );
}

const COLORS = ["#FFFFFF", "#000000", "#FF5FA2", "#A35BFF", "#22D3EE", "#FFB020", "#FFF04D", "#34D399", "#FB7185", "#60A5FA"];

function Swatches({ value, onPick }: { value: string; onPick: (c: string) => void }) {
  return (
    <div className="swatches">
      {COLORS.map((c) => <i key={c} className={value.toUpperCase() === c ? "on" : ""} style={{ background: c }} onClick={() => onPick(c)} />)}
    </div>
  );
}

function TextFields({ clip }: { clip: Clip }) {
  const set = useSetClip(clip);
  const [text, setText] = useState(clip.text || "");
  useEffect(() => setText(clip.text || ""), [clip.id, clip.text]);
  const st = clip.style || { size: 0.055, color: "#FFFFFF" };
  const put = (k: string, v: unknown, label: string) => set({ style: { ...st, [k]: v } }, label);
  return (
    <>
      <div className="field">
        <textarea className="txt" value={text} onChange={(e) => setText(e.target.value)} onBlur={() => text !== clip.text && set({ text }, "改文字")} />
      </div>
      <div className="field">
        <label>预设</label>
        <div className="preset-grid" style={{ gridTemplateColumns: "repeat(4,1fr)" }}>
          {TEXT_PRESETS.map((p) => (
            <div key={p.name} className="preset" style={{ aspectRatio: "auto", height: 40, fontSize: 11 }} onClick={() => set({ style: { ...st, ...p.style } }, "花字")}>{p.name}</div>
          ))}
        </div>
      </div>
      <Slider label="字号" value={st.size} min={0.02} max={0.2} step={0.002} fmt={(v) => `${Math.round(v * 1000)}`} onCommit={(v) => put("size", v, "字号")} />
      <div className="field"><label>颜色</label><Swatches value={st.color} onPick={(c) => put("color", c, "颜色")} /></div>
      <div className="field"><label>描边</label><Swatches value={st.stroke || ""} onPick={(c) => put("stroke", c, "描边")} /></div>
      <div className="field">
        <label>动画</label>
        <div className="seg" style={{ flexWrap: "wrap" }}>
          {[["", "无"], ["pop", "弹出"], ["bounce", "弹跳"], ["fade", "渐显"], ["typewriter", "打字"], ["karaoke", "卡拉OK"]].map(([k, n]) => (
            <button key={k} className={(st.animation || "") === k ? "on" : ""} onClick={() => put("animation", k, "文字动画")}>{n}</button>
          ))}
        </div>
      </div>
      <button className={`btn ${st.bold ? "on" : ""}`} onClick={() => put("bold", !st.bold, "加粗")}>B 加粗</button>
    </>
  );
}

const TAB_SETS: Record<string, string[]> = {
  video: ["画面", "音频", "变速", "调节"],
  image: ["画面", "调节"],
  freeze: ["画面", "调节"],
  solid: ["画面"],
  audio: ["音频", "变速"],
  text: ["文本", "画面"],
  caption: ["文本", "画面"],
};

function ProjectInfo() {
  const p = useCut((s) => s.project)!;
  const keys: [string, string][] = [["Space", "播放"], ["Ctrl+B", "分割"], ["Q / W", "裁到播放头"], ["Delete", "删除"], ["Ctrl+Z", "撤销"], ["← →", "逐帧"], ["Ctrl+滚轮", "缩放"], ["Ctrl+E", "导出"]];
  return (
    <div className="panel-body">
      <div className="placeholder" style={{ height: 120 }}><MousePointerClick /> 选中片段</div>
      <div className="field"><label>画幅<em>{p.ratio} · {p.width}×{p.height}</em></label></div>
      <div className="field"><label>帧率<em>{p.fps} fps</em></label></div>
      <div className="subhead">快捷键</div>
      {keys.map(([k, n]) => (
        <div key={k} style={{ display: "flex", justifyContent: "space-between", padding: "4px 0", color: "var(--text-2)" }}><span>{n}</span><span className="kbd">{k}</span></div>
      ))}
    </div>
  );
}

export function Inspector() {
  const project = useCut((s) => s.project);
  const selection = useCut((s) => s.selection);
  const hit = project && selection.length === 1 ? findClip(project, selection[0]) : undefined;
  const tabs = hit ? TAB_SETS[hit.clip.kind] || ["画面"] : [];
  const [tab, setTab] = useState("画面");
  const cur = tabs.includes(tab) ? tab : tabs[0];
  return (
    <div className="panel">
      {hit ? (
        <>
          <div className="insp-tabs">
            {tabs.map((t) => <button key={t} className={t === cur ? "on" : ""} onClick={() => setTab(t)}>{t}</button>)}
          </div>
          <div className="panel-body" key={hit.clip.id}>
            {cur === "画面" && <PictureFields clip={hit.clip} />}
            {cur === "音频" && <AudioFields clip={hit.clip} />}
            {cur === "变速" && <SpeedFields clip={hit.clip} />}
            {cur === "调节" && <AdjustFields clip={hit.clip} />}
            {cur === "文本" && <TextFields clip={hit.clip} />}
          </div>
        </>
      ) : (
        <>
          <div className="panel-head"><b>{selection.length > 1 ? `已选 ${selection.length}` : "草稿"}</b></div>
          <ProjectInfo />
        </>
      )}
    </div>
  );
}
