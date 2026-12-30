import { type ReactNode, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { Seg } from "@hh/ui";
import { findClip, timelineEnd, useCut } from "@/lib/store";
import { useShallow } from "zustand/react/shallow";
import { US } from "@/lib/util";
import { barNames, type Pane, type Rect, resize, sizeOf, solve, touches, type View } from "@/lib/layout";
import { AGENT_MIN, setAgentW, stage, useLayout } from "@/lib/workspace";
import { AgentDrawer } from "./AgentDrawer";
import { PaneDrop, PaneGrip, PaneMenu, PaneSplitter, stepActive, usePaneDrag } from "./Panes";
import { ExportModal, OPEN_EXPORT } from "./ExportModal";
import { Inspector } from "./Inspector";
import { StoryboardPanel } from "./Storyboard";
import { Library } from "./Library";
import { comboOf, type EditorKeyId, keyDef } from "@/lib/keys";
import { keyAction, keyFree, SHORTCUTS_EVENT, useKeys } from "./Shortcuts";
import { AppBar } from "./TopBar";
import { Player } from "./Player";
import { SourcePreview } from "./media/SourcePreview";
import { PREVIEW_BIG } from "./stage/StageLayer";
import { Timeline } from "./Timeline";
import { CrewLayer } from "./crew/CrewLayer";
import { clipsAt, keyOps, sideClips } from "./ops";
import { clearRegion, duplicateOps, escapeStep, markIn, markOut, regionFrom } from "./region";
import { deletePicked } from "./mediaActions";
import { SavePreset } from "./presets";
import { enterCompound, makeCompound, openUp } from "./compoundOps";
import { isCompound } from "@/lib/compound";

/** 开着的菜单和弹出面板：Esc 先关它们 */
const POPUPS = ".player.big, .hh-pop, .hh-menu, .menu, .skill-pop, .cadd-pop, .avm-pop";

const NARROW = 760;
/** 手机宽度：预览 → 素材或属性 → 时间线，从上到下固定排，中间留一条切换按钮 */
const SEG_H = 40;
function stacked(w: number, h: number, pane: "lib" | "insp"): Partial<Record<Pane, Rect>> {
  const tl = Math.min(250, Math.round((h + 54) * 0.32)), up = h - tl - 1 - SEG_H, top = Math.round((up * 1.15) / 2.15);
  return { player: { x: 0, y: 0, w, h: top }, [pane]: { x: 0, y: top + SEG_H, w, h: up - top }, tl: { x: 0, y: h - tl, w, h: tl } };
}

// 内容固定不变：拖分界线、移动版块时只有外框换坐标，里面不跟着重新渲染
const LIBRARY = <Library />, PLAYER = <><Player /><SourcePreview /></>, INSPECTOR = <><PaneGrip id="insp" /><Inspector /></>, TIMELINE = <Timeline />;

export function Editor() {
  // 只订阅外壳需要的字段：播放时播放头每帧变化，不让整个剪辑台跟着重渲染
  const s = useCut(useShallow((x) => ({ project: x.project, plans: x.plans, agentOpen: x.agentOpen, storyboardOpen: x.storyboardOpen, picked: x.selection.length > 0, sound: x.leftTab === "music" })));
  const p = s.project!;
  const keys = useKeys();
  const root = useRef<HTMLDivElement>(null);
  const [box, setBox] = useState(() => ({ w: window.innerWidth, h: window.innerHeight - 54 }));
  useLayoutEffect(() => {
    const el = root.current!;
    const measure = () => setBox((b) => (b.w === el.clientWidth && b.h === el.clientHeight ? b : { w: el.clientWidth, h: el.clientHeight }));
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  const tree = useLayout((x) => x.tree), agentW = useLayout((x) => x.agentW), flash = useLayout((x) => x.flash);
  const [agFull, setAgFull] = useState(false);
  const [pane, setPane] = useState<"lib" | "insp">("lib");
  const [exporting, setExporting] = useState(false);
  useEffect(() => { // 计划卡上的「导出成片」
    const open = () => { useCut.getState().leave(0); setExporting(true); }; // 导出的总是整条时间线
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
      useCut.getState().setAgentTab(plan.source === "对话改片" ? "chat" : "mcp");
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
      "compound.new": () => void makeCompound(),
      "compound.dissolve": () => void openUp(),
      "compound.enter": () => { const id = st().selection.find((x) => isCompound(findClip(st().project, x)?.clip)); if (!id) return false; enterCompound(id); },
      "compound.leave": () => { if (!st().inside.length) return false; st().leave(); },
      "select.all": () => {
        const ids = st().selection;
        if (ids.length && ids.every(id => id.startsWith("tr:"))) {
          const clips = st().project!.tracks.filter(t => !t.locked && t.clips.some(c => ids.includes(`tr:${c.id}`)))
            .flatMap(t => t.clips.filter(c => c.transitionIn).map(c => `tr:${c.id}`));
          st().select(clips);
          return;
        }
        st().select(clipsAt(st().project!).map((c) => c.id));
      },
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
      export: () => { st().leave(0); setExporting(true); },
      help: () => window.dispatchEvent(new Event(SHORTCUTS_EVENT)),
      "pane.left": () => stepActive("left"),
      "pane.right": () => stepActive("right"),
      "pane.up": () => stepActive("up"),
      "pane.down": () => stepActive("down"),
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

  // 版块怎么排、多大由 lib/layout.ts 算。1200 以下计划面板浮在上面，不挤占剪辑区；760 以下从上到下固定排。
  const { w, h } = box;
  const phone = w < NARROW, floating = w < 1200;
  const over = floating && s.agentOpen;
  const view = useMemo<View>(() => ({ w, h, ratio: p.width / p.height, hidden: new Set<Pane>(floating || !s.agentOpen ? ["agent"] : []), sound: s.sound }), [w, h, p.width, p.height, floating, s.agentOpen, s.sound]);
  const { panes, bars, shape } = useMemo(() => {
    if (phone) return { panes: stacked(w, h, pane), bars: [], shape: tree };
    let t = tree;
    if (agFull && !floating) { // 计划面板临时展开：占到这一排的六成，不改保存的版面
      const bar = solve(t, view).bars.find((b) => touches(t, b, "agent"));
      if (bar) {
        const first = touches(t, bar, "agent", "a"), both = bar.now + sizeOf(t, view, bar);
        t = resize(t, view, bar, both * (first ? 0.62 : 0.38));
      }
    }
    return { ...solve(t, view), shape: t };
  }, [phone, w, h, pane, tree, view, agFull, floating]);
  stage.view = view;
  stage.fixed = phone;
  const agMax = phone ? w : Math.max(AGENT_MIN, Math.min(w - 60, 640));
  const agent = phone ? w : agFull ? agMax : Math.min(agMax, Math.max(AGENT_MIN, agentW));
  if (over) panes.agent = { x: w - agent, y: 0, w: agent, h };
  const drag = usePaneDrag(root);
  const show = (id: Pane, body: ReactNode) => {
    const r = panes[id];
    return (
      <div key={id} className={`pane${id === "agent" && over ? " is-over" : ""}${flash?.pane === id ? " flash" : ""}`} data-pane={id} hidden={!r}
        style={r && { left: r.x, top: r.y, width: r.w, height: r.h }}
        onAnimationEnd={(e) => { if (e.animationName === "pane-flash") useLayout.setState({ flash: undefined }); }}>{body}</div>
    );
  };

  return (
    <div className={`studio${phone ? " is-phone" : ""}${floating ? " is-floating" : ""}`}>
      <AppBar>
        <button type="button" className="pill w tb-agent" data-cut-entry="top.agent" aria-pressed={s.agentOpen} title={s.agentOpen ? "收起对话改片、MCP 和任务" : "打开对话改片、MCP 和任务"}
          onClick={() => useCut.getState().setAgentOpen(!s.agentOpen)}><span><span className="tb-long">{s.agentOpen ? "收起 " : "打开 "}</span>对话</span></button>
        <button type="button" className="pill tb-export" data-cut-entry="top.export" title={keys.tip("导出成片", "export")} onClick={() => { useCut.getState().leave(0); setExporting(true); }}>导出</button>
      </AppBar>
      <div className="studio-body">
        <div className="ed" ref={root} {...drag}>
          {show("lib", LIBRARY)}
          {show("player", PLAYER)}
          {phone && (
            <div className="up-seg" style={{ top: panes.player!.h, height: SEG_H }}>
              <Seg<"lib" | "insp"> size="sm" aria-label="下方面板" value={pane} onChange={setPane}
                options={[{ value: "lib", label: "素材面板" }, { value: "insp", label: s.picked ? "属性 · 已选中" : "属性" }]} />
            </div>
          )}
          {show("insp", INSPECTOR)}
          {show("tl", TIMELINE)}
          {show("agent", <AgentDrawer open={s.agentOpen} over={over} width={agent} full={agFull} onFull={setAgFull}
            onWidth={(n) => { setAgFull(false); setAgentW(Math.min(agMax, Math.max(AGENT_MIN, n))); }} />)}
          {bars.map((b) => <PaneSplitter key={`${b.path.join(".")}:${b.a}`} bar={b} names={barNames(shape, b)} className={b.dir === "col" && touches(shape, b, "tl") ? "tl-splitter" : ""} />)}
          <PaneDrop />
        </div>
      </div>
      <PaneMenu />
      {exporting && <ExportModal onClose={() => setExporting(false)} />}
      <SavePreset />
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
