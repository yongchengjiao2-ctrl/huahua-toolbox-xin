import { useCallback, useEffect, useRef, useState } from "react";
import { Seg } from "@hh/ui";
import { timelineEnd, useCut } from "@/lib/store";
import { useShallow } from "zustand/react/shallow";
import { US } from "@/lib/util";
import { AGENT_DEFAULT, AGENT_MIN, AgentDrawer } from "./AgentDrawer";
import { ExportModal, OPEN_EXPORT } from "./ExportModal";
import { Inspector } from "./Inspector";
import { StoryboardPanel } from "./Storyboard";
import { Library } from "./Library";
import { comboOf, type EditorKeyId, keyDef } from "@/lib/keys";
import { keyAction, keyFree, SHORTCUTS_EVENT, useKeys } from "./Shortcuts";
import { AppBar } from "./TopBar";
import { Player } from "./Player";
import { PREVIEW_BIG } from "./stage/StageLayer";
import { Timeline } from "./Timeline";
import { CrewLayer } from "./crew/CrewLayer";
import { clipsAt, keyOps, sideClips } from "./ops";
import { clearRegion, duplicateOps, escapeStep, markIn, markOut, regionFrom } from "./region";
import { deletePicked } from "./mediaActions";

/** 开着的菜单和弹出面板：Esc 先关它们 */
const POPUPS = ".player.big, .hh-pop, .hh-menu, .menu, .skill-pop, .cadd-pop, .avm-pop";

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

/** 尺寸照附录 2 的 4.8：素材栏 252（190–440）、属性栏 320、时间线 360（最小 170）、Agent 462（最小 320） */
const LIB_DEFAULT = 252;
const LIB_MIN = 190;
const LIB_MAX = 440;
const INSP_W = 320;
export const TL_DEFAULT = 360;
export const TL_MIN = 170;
export const tlMax = (viewportH: number) => Math.max(TL_MIN, Math.round(viewportH * 0.62));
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
      </div>
  );
}

export function Editor() {
  // 只订阅外壳需要的字段：播放时播放头每帧变化，不让整个剪辑台跟着重渲染
  const s = useCut(useShallow((x) => ({ project: x.project, plans: x.plans, agentOpen: x.agentOpen, storyboardOpen: x.storyboardOpen, picked: x.selection.length > 0 })));
  const p = s.project!;
  const keys = useKeys();
  const [viewport, resize] = useState(() => ({ w: window.innerWidth, h: window.innerHeight }));
  useEffect(() => {
    const measure = () => resize({ w: innerWidth, h: innerHeight });
    window.addEventListener("resize", measure);
    return () => window.removeEventListener("resize", measure);
  }, []);
  const [libW, setLibW] = useStoredSize("cut-lib-w3", LIB_DEFAULT);
  const [agW, setAgW] = useStoredSize("cut-agent-w", AGENT_DEFAULT);
  const [tlH, setTlH] = useStoredSize("cut-tl-h2", TL_DEFAULT);
  const [agFull, setAgFull] = useState(false);
  const [pane, setPane] = useState<"lib" | "insp">("lib");
  const [exporting, setExporting] = useState(false);
  useEffect(() => { // 计划卡上的「导出成片」
    const open = () => setExporting(true);
    window.addEventListener(OPEN_EXPORT, open);
    return () => window.removeEventListener(OPEN_EXPORT, open);
  }, []);
  // 新的待确认计划只跳转一次；之后刷新或别的计划更新，不把用户从粗剪向导里拉走
  const focused = useRef(new Set<string>());
  useEffect(() => {
    for (const plan of s.plans) {
      if (plan.projectId !== p.id || plan.status !== "pending" ||
          !(plan as {needsApproval?: boolean}).needsApproval || focused.current.has(plan.id)) continue;
      focused.current.add(plan.id);
      useCut.getState().setAgentTab("chat");
    }
  }, [p.id, s.plans]);

  useEffect(() => {
    /** 每个快捷键做什么。返回 false 表示现在用不上，按键照常交给浏览器（例如没选片段时 Ctrl+C 复制文字） */
    const st = useCut.getState;
    const seek = (us: number) => { st().seek(us); window.dispatchEvent(new Event("cut-show-playhead")); };
    const step = (us: number) => seek(st().playheadUs + us);
    const frame = () => US / (st().project!.fps || 30);
    const trim = (side: "left" | "right") => {
      const ops = keyOps.trimTo(st().project!, st().selection, st().playheadUs, side);
      if (ops.length) st().apply(ops, side === "left" ? "向左裁剪" : "向右裁剪");
    };
    const remove = (ripple: boolean) => {
      if (!st().selection.length) return false;
      st().apply([{ type: "delete_clips", args: { clipIds: st().selection, ripple } }], "删除");
      st().select([]);
    };
    const selectSide = (side: "left" | "right") => {
      const ids = sideClips(st().project!, st().playheadUs, side);
      if (!ids.length) return st().toast(`播放头${side === "left" ? "左" : "右"}侧没有可以选的片段`, "info");
      st().select(ids);
    };
    const run: Record<EditorKeyId, () => unknown> = {
      play: () => st().setPlaying(!st().playing),
      "frame.prev": () => step(-frame()),
      "frame.next": () => step(frame()),
      "second.prev": () => step(-US),
      "second.next": () => step(US),
      "go.start": () => seek(0),
      "go.end": () => { st().setPlaying(false); seek(timelineEnd(st().project!)); },
      "preview.big": () => window.dispatchEvent(new Event(PREVIEW_BIG)),
      split: () => {
        const ops = keyOps.split(st().project!, st().selection, st().playheadUs);
        if (ops.length) st().apply(ops, "分割");
      },
      "trim.left": () => trim("left"),
      "trim.right": () => trim("right"),
      delete: () => remove(false),
      "delete.alt": () => remove(false),
      ripple: () => remove(true),
      "ripple.alt": () => remove(true),
      duplicate: () => {
        if (st().selection.length) st().apply(duplicateOps(st().project!, st().selection), "复制");
      },
      copy: () => { if (!st().selection.length) return false; st().copyClips(st().selection); },
      paste: () => { if (!st().clipboard.length) return false; st().pasteClips(); },
      "select.all": () => st().select(clipsAt(st().project!).map((c) => c.id)),
      "select.none": () => escapeStep(),
      "select.left": () => selectSide("left"),
      "select.right": () => selectSide("right"),
      "tool.select": () => st().setTool("select"),
      "tool.blade": () => st().setTool("blade"),
      "tool.left": () => st().setTool("left"),
      "tool.right": () => st().setTool("right"),
      "track.up": () => false, // 焦点在轨道头上时由 TrackHead 处理
      "track.down": () => false,
      undo: () => st().undo(),
      redo: () => st().redo(),
      "redo.alt": () => st().redo(),
      "zoom.in": () => st().setZoom(st().pxPerSec * 1.25),
      "zoom.out": () => st().setZoom(st().pxPerSec / 1.25),
      "region.in": () => markIn(),
      "region.out": () => markOut(),
      "region.clip": () => void regionFrom(st().selection),
      "region.clip.alt": () => void regionFrom(st().selection),
      "region.clear": () => clearRegion(),
      export: () => setExporting(true),
      help: () => window.dispatchEvent(new Event(SHORTCUTS_EVENT)),
    };
    // 这些组合没有分给任何操作时，也不让浏览器全选网页、存网页或缩放界面
    const swallow = new Set(["Mod+a", "Mod+s", "Mod+d", "Mod+e", "Mod+=", "Mod+-", "Mod+Shift+="]);
    const onKey = (e: KeyboardEvent) => {
      if (document.querySelector(".modal-mask, .hh-layer") || !st().project) return;
      if ((st().mediaSel.length || st().folderSel.length) && keyAction(e, "media")?.startsWith("media.delete")) { // 选着素材时，素材的键优先；和片段的选中互斥
        e.preventDefault();
        if (!e.repeat) void deletePicked();
        return;
      }
      const id = keyAction(e);
      if (comboOf(e) === "Escape") { // 菜单、面板先关；再放下选中的素材；然后一次退一步。「取消选择」改成别的键以后，Esc 仍能取消区域
        if (!keyFree(e) || document.querySelector(POPUPS)) return;
        e.preventDefault();
        if (e.repeat) return;
        if (st().mediaSel.length || st().folderSel.length) st().selectMedia([]);
        else escapeStep(id === "select.none");
        return;
      }
      if (!id) {
        const typing = (e.target as HTMLElement | null)?.closest?.("input, textarea, select, [contenteditable]");
        if (!typing && swallow.has(comboOf(e))) e.preventDefault();
        return;
      }
      if (e.repeat && !keyDef(id).repeat) return e.preventDefault(); // 按住空格不会反复播放暂停
      if (run[id as EditorKeyId]() !== false) e.preventDefault();
    };
    // 点到素材栏以外的地方，素材就不再是选中状态：在时间线上按 Del 不会删到素材
    const onDown = (e: PointerEvent) => {
      if ((useCut.getState().mediaSel.length || useCut.getState().folderSel.length) && !(e.target as Element).closest?.(".lib, .menu, .modal-mask, .hh-layer")) useCut.getState().selectMedia([]);
    };
    window.addEventListener("keydown", onKey);
    window.addEventListener("pointerdown", onDown, true);
    return () => {
      window.removeEventListener("keydown", onKey);
      window.removeEventListener("pointerdown", onDown, true);
    };
  }, []);

  // 宽屏：素材 | 预览 | 属性，Agent 抽屉从上到下占最右一列。
  // 1200 以下抽屉浮在上面，不挤占剪辑区；760 以下改成上下排：预览 → 素材或属性 → 时间线。
  const { w: vw, h: vh } = viewport;
  const phone = vw < 760;
  const floating = vw < 1200;
  const agMax = phone ? vw : Math.max(AGENT_MIN, Math.min(vw - 60, floating ? 640 : Math.round(vw * 0.62)));
  const agent = phone ? vw : agFull ? agMax : Math.min(agMax, Math.max(AGENT_MIN, agW));
  const main = s.agentOpen && !floating ? vw - agent : vw;
  // 先保证预览 300，再从属性栏、素材栏里让
  const insp = Math.max(260, Math.min(INSP_W, main - 300 - LIB_MIN));
  const lib = Math.max(LIB_MIN, Math.min(LIB_MAX, libW, main - insp - 300));
  const style = {
    "--lib-w": `${lib}px`,
    "--insp-w": `${insp}px`,
    "--tl-h": `${phone ? Math.min(250, Math.round(vh * 0.32)) : clampTl(tlH, vh)}px`,
  } as React.CSSProperties;

  return (
    <div className={`studio${phone ? " is-phone" : ""}${floating ? " is-floating" : ""}`} style={style}>
      <AppBar>
        <button type="button" className="pill w tb-agent" data-cut-entry="top.agent" aria-pressed={s.agentOpen} title={s.agentOpen ? "收起MCP 计划和任务" : "打开MCP 计划和任务"}
          onClick={() => useCut.getState().setAgentOpen(!s.agentOpen)}><span><span className="tb-long">{s.agentOpen ? "收起 " : "打开 "}</span>计划</span></button>
        <button type="button" className="pill tb-export" data-cut-entry="top.export" title={keys.tip("导出成片", "export")} onClick={() => setExporting(true)}>导出</button>
      </AppBar>
      <div className="studio-body">
        <div className="ed">
          <div className="up" data-pane={pane}>
            <Library />
            {!phone && <Splitter dir="v" onDrag={(d) => setLibW(Math.min(LIB_MAX, Math.max(LIB_MIN, lib + d)))} />}
            <Player />
            {phone && (
              <Seg<"lib" | "insp"> className="up-seg" size="sm" aria-label="下方面板" value={pane} onChange={setPane}
                options={[{ value: "lib", label: "素材面板" }, { value: "insp", label: s.picked ? "属性 · 已选中" : "属性" }]} />
            )}
            <Inspector />
          </div>
          <TimelineSplitter height={clampTl(tlH, vh)} viewportH={vh} onChange={setTlH} />
          <Timeline />
        </div>
        <AgentDrawer open={s.agentOpen} width={agent} full={agFull} onFull={setAgFull}
          onWidth={(w) => { setAgFull(false); setAgW(Math.min(agMax, Math.max(AGENT_MIN, w))); }} />
      </div>
      {exporting && <ExportModal onClose={() => setExporting(false)} />}
      {s.storyboardOpen && <StoryboardPanel />}
      <CrewLayer />
    </div>
  );
}

declare global {
  interface Window {
    chrome?: { webview?: { postMessage: (m: unknown) => void; addEventListener: (t: string, f: (e: MessageEvent) => void) => void } };
  }
}
