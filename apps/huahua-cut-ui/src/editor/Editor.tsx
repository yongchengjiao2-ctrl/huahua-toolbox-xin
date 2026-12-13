import { Bot, ChevronLeft, Download, Redo2, Settings2, Undo2, Clapperboard } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { burst, Logo, TitleBar } from "@/fx/fx";
import { useCut } from "@/lib/store";
import { useShallow } from "zustand/react/shallow";
import { US } from "@/lib/util";
import { AgentPanel } from "./AgentPanel";
import { ExportModal } from "./ExportModal";
import { StoryboardPanel } from "./Storyboard";
import { ExportQueue } from "./ExportQueue";
import { Inspector } from "./Inspector";
import { Library, Rail } from "./Library";
import { Player } from "./Player";
import { Timeline } from "./Timeline";
import { clipsAt, keyOps } from "./ops";

function useStoredSize(key: string, def: number) {
  const [v, setV] = useState(() => Number(localStorage.getItem(key)) || def);
  const save = useCallback((n: number) => {
    setV(n);
    localStorage.setItem(key, String(Math.round(n)));
  }, [key]);
  return [v, save] as const;
}

function Splitter({ dir, onDrag }: { dir: "v" | "h"; onDrag: (delta: number) => void }) {
  const [drag, setDrag] = useState(false);
  const cb = useRef(onDrag);
  cb.current = onDrag;
  return (
    <div
      className={`splitter ${dir} ${drag ? "drag" : ""}`}
      onPointerDown={(e) => {
        (e.target as HTMLElement).setPointerCapture(e.pointerId);
        setDrag(true);
        let last = dir === "v" ? e.clientX : e.clientY;
        const move = (ev: PointerEvent) => {
          const cur = dir === "v" ? ev.clientX : ev.clientY;
          cb.current(cur - last);
          last = cur;
        };
        const up = () => {
          setDrag(false);
          window.removeEventListener("pointermove", move);
          window.removeEventListener("pointerup", up);
        };
        window.addEventListener("pointermove", move);
        window.addEventListener("pointerup", up);
      }}
    />
  );
}

export function Editor() {
  // 只订阅外壳需要的字段：播放时播放头每帧变化，不让整个剪辑台跟着重渲染
  const s = useCut(
    useShallow((x) => ({
      project: x.project, history: x.history, plans: x.plans, clients: x.clients, agentOpen: x.agentOpen, storyboardOpen: x.storyboardOpen, setStoryboardOpen: x.setStoryboardOpen,
      apply: x.apply, undo: x.undo, redo: x.redo, goHome: x.goHome, setAgentOpen: x.setAgentOpen,
    })),
  );
  const p = s.project!;
  const [libW, setLibW] = useStoredSize("cut-lib-w", 300);
  const [inspW, setInspW] = useStoredSize("cut-insp-w", 300);
  const [tlH, setTlH] = useStoredSize("cut-tl-h", 300);
  const [name, setName] = useState(p.name);
  const [exporting, setExporting] = useState(false);
  const pendingPlans = s.plans.filter((x) => x.status === "pending").length;
  const liveClients = Object.entries(s.clients).filter(([, t]) => Date.now() - t < 10 * 60 * 1000).map(([n]) => n);

  useEffect(() => setName(p.name), [p.name]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const el = e.target as HTMLElement;
      if (el && (el.tagName === "INPUT" || el.tagName === "TEXTAREA" || el.isContentEditable)) return;
      const st = useCut.getState();
      const proj = st.project;
      if (!proj) return;
      const ctrl = e.ctrlKey || e.metaKey;
      const frame = US / (proj.fps || 30);
      const k = e.key.toLowerCase();
      if (k === " ") {
        e.preventDefault();
        st.setPlaying(!st.playing);
      } else if (ctrl && k === "z") {
        e.preventDefault();
        e.shiftKey ? st.redo() : st.undo();
      } else if (ctrl && k === "y") {
        e.preventDefault();
        st.redo();
      } else if (ctrl && k === "b") {
        e.preventDefault();
        const ops = keyOps.split(proj, st.selection, st.playheadUs);
        if (ops.length) st.apply(ops, "分割");
      } else if (!ctrl && (k === "q" || k === "w")) {
        const ops = keyOps.trimTo(proj, st.selection, st.playheadUs, k === "q" ? "left" : "right");
        if (ops.length) st.apply(ops, k === "q" ? "向左裁剪" : "向右裁剪");
      } else if (k === "delete" || k === "backspace") {
        if (st.selection.length) {
          e.preventDefault();
          st.apply([{ type: "delete_clips", args: { clipIds: st.selection, ripple: e.shiftKey } }], "删除");
          st.select([]);
        }
      } else if (k === "arrowleft" || k === "arrowright") {
        e.preventDefault();
        const step = e.shiftKey ? US : frame;
        st.seek(st.playheadUs + (k === "arrowleft" ? -step : step));
      } else if (ctrl && (k === "=" || k === "+")) {
        e.preventDefault();
        st.setZoom(st.pxPerSec * 1.25);
      } else if (ctrl && k === "-") {
        e.preventDefault();
        st.setZoom(st.pxPerSec / 1.25);
      } else if (ctrl && k === "e") {
        e.preventDefault();
        setExporting(true);
      } else if (ctrl && k === "d" && st.selection.length === 1) {
        e.preventDefault();
        st.apply([{ type: "duplicate_clip", args: { clipId: st.selection[0] } }], "复制");
      } else if (k === "home") {
        st.seek(0);
      } else if (k === "escape") {
        st.select([]);
      } else if (ctrl && k === "a") {
        e.preventDefault();
        st.select(clipsAt(proj).map((c) => c.id));
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  const style = {
    "--lib-w": `${libW}px`,
    "--insp-w": `${inspW}px`,
    "--tl-h": `${tlH}px`,
    "--agent-w": s.agentOpen ? "340px" : "0px",
  } as React.CSSProperties;

  return (
    <div className="editor" style={style}>
      <TitleBar
        right={
          <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
        {liveClients.length > 0 && (
          <span className="chip cy" title="正在通过 MCP 连接的编程工具"><i className="dot" /> {liveClients.slice(0, 2).join(" · ")}</span>
        )}
        <div className="seg" title="画幅">
          {["9:16", "16:9", "1:1"].map((r) => (
            <button key={r} className={p.ratio === r ? "on" : ""} onClick={() => s.apply([{ type: "set_project", args: { ratio: r } }], "画幅")}>{r}</button>
          ))}
        </div>
        <button className="btn ghost icon" title="设置" onClick={() => useCut.getState().openSettings()}><Settings2 /></button>
        <button className={`btn ${s.storyboardOpen ? "on" : ""}`} title="按剧本匹配素材，生成粗剪" onClick={() => s.setStoryboardOpen(true)}>
          <Clapperboard /> AI 粗剪
        </button>
        <button className={`btn ${s.agentOpen ? "on" : ""}`} title="用一句话改片" onClick={() => s.setAgentOpen(!s.agentOpen)}>
          <Bot /> AI 对话 {pendingPlans > 0 && <span className="chip hot">{pendingPlans}</span>}
        </button>
        <ExportQueue />
        <button
          className="btn btn-glow"
          style={{ marginRight: 6 }}
          onClick={(e) => {
            burst(e.clientX, e.clientY, 14);
            setExporting(true);
          }}
        >
          <Download /> 导出
        </button>
          </div>
        }
      >
        <button className="btn ghost icon" title="首页" onClick={s.goHome}><ChevronLeft /></button>
        <Logo />
        <input
          className="namebox"
          value={name}
          onChange={(e) => setName(e.target.value)}
          onBlur={() => name.trim() && name !== p.name && s.apply([{ type: "set_project", args: { name } }], "重命名")}
          onKeyDown={(e) => e.key === "Enter" && (e.target as HTMLInputElement).blur()}
        />
        <div style={{ display: "flex", gap: 2, marginLeft: 6 }}>
          <button className="btn ghost icon" disabled={!s.history.canUndo} title={`撤销 ${s.history.undoLabel || ""}  Ctrl+Z`} onClick={s.undo}><Undo2 /></button>
          <button className="btn ghost icon" disabled={!s.history.canRedo} title={`重做 ${s.history.redoLabel || ""}  Ctrl+Shift+Z`} onClick={s.redo}><Redo2 /></button>
        </div>
      </TitleBar>

      <div className="upper">
        <Rail />
        <Library />
        <Splitter dir="v" onDrag={(d) => setLibW(Math.min(560, Math.max(220, libW + d)))} />
        <Player />
        <Splitter dir="v" onDrag={(d) => setInspW(Math.min(520, Math.max(240, inspW - d)))} />
        <Inspector />
        {s.agentOpen ? <AgentPanel /> : <div />}
      </div>
      <Splitter dir="h" onDrag={(d) => setTlH(Math.min(window.innerHeight - 260, Math.max(170, tlH - d)))} />
      <Timeline />
      {exporting && <ExportModal onClose={() => setExporting(false)} />}
      {s.storyboardOpen && <StoryboardPanel />}
    </div>
  );
}

declare global {
  interface Window {
    chrome?: { webview?: { postMessage: (m: unknown) => void; addEventListener: (t: string, f: (e: MessageEvent) => void) => void } };
  }
}
