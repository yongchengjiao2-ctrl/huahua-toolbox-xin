import { ChevronLeft, Download, ListChecks, Scissors, Sparkles } from "lucide-react";
import { AvatarMenu } from "@/ui/AvatarMenu";
import { useCallback, useEffect, useRef, useState } from "react";
import { Button, Dot, IconButton, Logo, Seg } from "@hh/ui";
import { burst, TitleBar } from "@/fx/fx";
import { useCut, type DockTab } from "@/lib/store";
import { useShallow } from "zustand/react/shallow";
import { US } from "@/lib/util";
import { Dock } from "./Dock";
import { ExportModal } from "./ExportModal";
import { StoryboardPanel } from "./Storyboard";
import { ExportQueue } from "./ExportQueue";
import { Library, Rail } from "./Library";
import { SHORTCUTS_EVENT } from "./Shortcuts";
import { LocalStatus, McpButton, PointsPill } from "./TopBar";
import { Player } from "./Player";
import { RechargeDrawer } from "./RechargeDrawer";
import { Timeline } from "./Timeline";
import { CrewLayer } from "./crew/CrewLayer";
import { clipsAt, keyOps } from "./ops";
import { native } from "@/lib/native";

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

/** 预览与时间线之间的分隔条：默认 300，最小 220，最大为窗口高度的 55%；高度写入 localStorage（cut-tl-h） */
export const TL_DEFAULT = 300;
export const TL_MIN = 220;
export const tlMax = (viewportH: number) => Math.max(TL_MIN, Math.round(viewportH * 0.55));
export const clampTl = (h: number, viewportH: number) => Math.round(Math.min(tlMax(viewportH), Math.max(TL_MIN, h)));

function TimelineSplitter({ height, viewportH, onChange }: { height: number; viewportH: number; onChange: (h: number) => void }) {
  const [drag, setDrag] = useState(false);
  const set = (h: number) => onChange(clampTl(h, viewportH));
  return (
    <div
      className={`splitter h tl-splitter ${drag ? "drag" : ""}`}
      role="separator"
      aria-orientation="horizontal"
      aria-label="拖动调整预览与时间线高度"
      aria-valuemin={TL_MIN}
      aria-valuemax={tlMax(viewportH)}
      aria-valuenow={height}
      tabIndex={0}
      title="拖动调整时间线高度 · 双击恢复默认"
      onDoubleClick={() => set(TL_DEFAULT)}
      onKeyDown={(e) => {
        const step = e.shiftKey ? 64 : 16;
        const next = e.key === "ArrowUp" ? height + step : e.key === "ArrowDown" ? height - step : e.key === "Home" ? tlMax(viewportH) : e.key === "End" ? TL_MIN : NaN;
        if (Number.isNaN(next)) return;
        e.preventDefault();
        e.stopPropagation();
        set(next);
      }}
      onPointerDown={(e) => {
        if (e.button !== 0) return;
        (e.target as HTMLElement).setPointerCapture(e.pointerId);
        setDrag(true);
        const y0 = e.clientY, h0 = height;
        const move = (ev: PointerEvent) => set(h0 - (ev.clientY - y0));
        const up = () => {
          setDrag(false);
          window.removeEventListener("pointermove", move);
          window.removeEventListener("pointerup", up);
        };
        window.addEventListener("pointermove", move);
        window.addEventListener("pointerup", up);
      }}
    >
      <span className="tl-splitter__grip" aria-hidden />
    </div>
  );
}

export function Editor() {
  // 只订阅外壳需要的字段：播放时播放头每帧变化，不让整个剪辑台跟着重渲染
  const s = useCut(
    useShallow((x) => ({
      project: x.project, history: x.history, plans: x.plans, agentOpen: x.agentOpen, agentTab: x.agentTab, storyboardOpen: x.storyboardOpen, setStoryboardOpen: x.setStoryboardOpen,
      apply: x.apply, undo: x.undo, redo: x.redo, goHome: x.goHome, setAgentTab: x.setAgentTab, saving: x.busy,
    })),
  );
  const p = s.project!;
  const [viewport,resize]=useState(()=>({w:window.innerWidth,h:window.innerHeight}));
  useEffect(()=>{
    const measure=()=>resize({w:innerWidth,h:innerHeight});
    window.addEventListener("resize",measure);
    return ()=>window.removeEventListener("resize",measure);
  },[]);
  const [libW, setLibW] = useStoredSize("cut-lib-w2", 330);
  const [dockW, setDockW] = useStoredSize("cut-dock-w", 384);
  const [tlH, setTlH] = useStoredSize("cut-tl-h", TL_DEFAULT);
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
  const pendingPlans = s.plans.filter((x) => x.projectId === p.id && x.status === "pending").length;

  useEffect(() => setName(p.name), [p.name]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if(document.querySelector(".modal-mask, .hh-layer"))return;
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
      } else if (e.key === "?" && !ctrl) {
        e.preventDefault();
        window.dispatchEvent(new Event(SHORTCUTS_EVENT));
      } else if (ctrl && k === "a") {
        e.preventDefault();
        st.select(clipsAt(proj).map((c) => c.id));
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  // 三栏 + 停靠面板：左（图标栏 + 素材面板）、中（预览，自适应）、右（停靠面板）。
  // 窗口变窄时左右两栏按比例让出宽度，预览至少留 340；再窄（< 760）停靠面板改成浮在预览上。
  const narrow = viewport.w < 760;
  const rail = viewport.w < 940 ? 54 : 64;
  const avail = viewport.w - 16 - rail - 16;
  const dockOpen = s.agentOpen;
  const wantDock = dockOpen ? Math.min(520, Math.max(320, dockW)) : 48;
  let lib = Math.min(560, Math.max(240, libW));
  let dock = narrow ? 48 : wantDock;
  if (narrow) lib = Math.max(120, Math.min(lib, Math.round(avail * 0.42)));
  else if (lib + dock > avail - 340) {
    const k = Math.max(0, avail - 340) / (lib + dock);
    lib = Math.max(220, Math.floor(lib * k));
    if (dockOpen) dock = Math.max(280, Math.floor(dock * k));
  }
  const style = {
    "--rail-w": `${rail}px`,
    "--lib-w": `${lib}px`,
    "--dock-w": `${dock}px`,
    "--dock-float-w": `${Math.min(384, viewport.w - 24)}px`,
    "--tl-h": `${clampTl(tlH, viewport.h)}px`,
  } as React.CSSProperties;
  const mode: DockTab = s.agentTab;

  return (
    <div className="editor" style={style}>
      <TitleBar
        right={
          <div className="tb-right">
            <LocalStatus />
            <PointsPill />
            <McpButton />
            <ExportQueue />
            <Button
              data-cut-entry="top.export" variant="primary" icon={<Download />} className="export-btn"
              title="导出成片  Ctrl+E"
              onClick={(e) => {
                burst(e.clientX, e.clientY, 14);
                setExporting(true);
              }}
            >
              导出
            </Button>
            <AvatarMenu />
          </div>
        }
      >
        <IconButton label="返回首页" icon={<ChevronLeft />} onClick={s.goHome} />
        <Logo size={30} />
        <div className="tb-title">
          <input
            className="namebox"
            aria-label="草稿名称"
            value={name}
            onChange={(e) => setName(e.target.value)}
            onBlur={() => name.trim() && name !== p.name && s.apply([{ type: "set_project", args: { name } }], "重命名")}
            onKeyDown={(e) => e.key === "Enter" && (e.target as HTMLInputElement).blur()}
          />
          <span className="tb-save">
            <Dot tone={s.saving ? "warning" : "success"} />
            {s.saving ? "正在保存" : "已自动保存"} · {p.ratio === "original" ? "原始比例" : p.ratio} · {p.width}×{p.height} · {p.fps}fps
          </span>
        </div>
        <div className="drag" onMouseDown={(e) => e.button === 0 && e.detail === 1 && native.windowAction("drag")} onDoubleClick={() => native.windowAction("max")} />
        {/* 模式切换：切的是右侧停靠面板的标签（data-cut-entry 对应后台「粗剪 / 对话」入口） */}
        <div className="tb-modes" data-cut-entry="top.agent" title="切换右侧面板：剪辑属性 / AI 助手 / 粗剪向导">
          <Seg<DockTab>
            aria-label="工作模式"
            value={mode}
            onChange={(v) => s.setAgentTab(v)}
            options={[
              { value: "props", label: "剪辑", icon: <Scissors /> },
              { value: "chat", label: "AI 助手", icon: <Sparkles />, count: pendingPlans || undefined },
              { value: "rough", label: "粗剪向导", icon: <ListChecks /> },
            ]}
          />
        </div>
      </TitleBar>

      <div className={`upper ${narrow ? "is-narrow" : ""} ${dockOpen ? "" : "dock-closed"}`}>
        <Rail />
        <Library />
        <Splitter dir="v" onDrag={(d) => setLibW(Math.min(560, Math.max(240, libW + d)))} />
        <Player />
        <Splitter dir="v" onDrag={(d) => dockOpen && !narrow && setDockW(Math.min(520, Math.max(320, wantDock - d)))} />
        <Dock />
      </div>
      <TimelineSplitter height={clampTl(tlH, viewport.h)} viewportH={viewport.h} onChange={setTlH} />
      <Timeline />
      {exporting && <ExportModal onClose={() => setExporting(false)} />}
      {s.storyboardOpen && <StoryboardPanel />}
      <RechargeDrawer />
      <CrewLayer />
    </div>
  );
}

declare global {
  interface Window {
    chrome?: { webview?: { postMessage: (m: unknown) => void; addEventListener: (t: string, f: (e: MessageEvent) => void) => void } };
  }
}
