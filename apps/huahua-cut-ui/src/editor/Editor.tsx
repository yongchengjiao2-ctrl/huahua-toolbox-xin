import { Bot, ChevronLeft, Download } from "lucide-react";
import { AvatarMenu } from "@/ui/AvatarMenu";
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
  const [viewport,resize]=useState(()=>({w:window.innerWidth,h:window.innerHeight}));
  useEffect(()=>{
    const measure=()=>resize({w:innerWidth,h:innerHeight});
    window.addEventListener("resize",measure);
    return ()=>window.removeEventListener("resize",measure);
  },[]);
  const [libW, setLibW] = useStoredSize("cut-lib-w", 300);
  const [inspW, setInspW] = useStoredSize("cut-insp-w", 300);
  const [tlH, setTlH] = useStoredSize("cut-tl-h", 300);
  const [name, setName] = useState(p.name);
  const [exporting, setExporting] = useState(false);
  // Only focus a newly pending decision once. A refresh or an unrelated
  // plan update must not pull the user back from the rough-cut tab.
  const focused = useRef(new Set<string>());
  useEffect(() => {
    for (const plan of s.plans) {
      if (plan.projectId !== p.id || plan.status !== "pending" ||
          !(plan as {needsApproval?: boolean}).needsApproval || focused.current.has(plan.id)) continue;
      focused.current.add(plan.id);
      useCut.getState().setAgentTab("chat");
    }
  }, [p.id, s.plans]);
  const pendingPlans = s.plans.filter((x) => x.status === "pending").length;
  const liveClients = Object.entries(s.clients).filter(([, t]) => Date.now() - t < 10 * 60 * 1000).map(([n]) => n);

  useEffect(() => setName(p.name), [p.name]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if(document.querySelector(".modal-mask"))return;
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
      } else if (ctrl && k === "c" && st.selection.length) {
        e.preventDefault();
        st.copyClips(st.selection);
      } else if (ctrl && k === "v" && st.clipboard.length) {
        e.preventDefault();
        st.pasteClips();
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

  const overlay=s.agentOpen && viewport.w<1180;
  const chat=s.agentOpen&&!overlay?Math.min(340,Math.round(viewport.w*.235)):0;
  const budget=Math.max(330,viewport.w-chat-72-Math.min(340,Math.max(205,viewport.w*.235)));
  const scale=Math.min(1,budget/(libW+inspW));
  const widthA=Math.max(Math.min(220,budget*.5),Math.min(budget-175,Math.floor(libW*scale)));
  const style = {
    "--lib-w": `${widthA}px`,
    "--insp-w": `${Math.min(budget-widthA,Math.floor(inspW*scale))}px`,
    "--tl-h": `${Math.round(Math.min(tlH,viewport.h*.49))}px`,
    "--agent-w": `${chat}px`,
  } as React.CSSProperties;

  return (
    <div className="editor" style={style}>
      <TitleBar
        right={
          <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
        {liveClients.length > 0 && (
          <span className="chip cy" title="正在通过 MCP 连接的编程工具"><i className="dot" /> {liveClients.slice(0, 2).join(" · ")}</span>
        )}
        <button className={`btn ${s.agentOpen ? "on" : ""}`} data-cut-entry="top.agent" title="粗剪与对话" onClick={() => s.setAgentOpen(!s.agentOpen)}>
          <Bot /> 粗剪 / 对话 {pendingPlans > 0 && <span className="chip hot">{pendingPlans}</span>}
        </button>
        <ExportQueue />
        <button
          data-cut-entry="top.export" className="btn btn-glow export-btn"
          style={{ marginRight: 6 }}
          onClick={(e) => {
            burst(e.clientX, e.clientY, 14);
            setExporting(true);
          }}
        >
          <Download /> 导出
        </button>
        <AvatarMenu />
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
      </TitleBar>

      <div className={overlay?"upper agent-overlay":"upper"}>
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
