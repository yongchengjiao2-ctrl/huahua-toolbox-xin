import { memo, useEffect, useLayoutEffect, useMemo, useRef, useState, type CSSProperties } from "react";
import {
  ArrowLeftRight,
  ChevronDown,
  ExternalLink,
  GripVertical,
  Maximize2,
  Move,
  X,
} from "lucide-react";
import { isInDesktopShell, openDetachedTool } from "@/core/desktop";
import { clsx } from "@/core/format";
import { useWindows, WindowContext, type WinState } from "@/core/window";
import { SPACES, type ResolvedTool, type SpaceId } from "@/registry/tools";
import { Menu, type MenuItemDef } from "@/ui";
import {
  launchHuahuaEditIfDesktop,
  SPLIT_PRESETS,
  SPLIT_PRESET_MAP,
  useDesk,
  type NamedSlotPosition,
} from "./deskStore";
import { ToolHost } from "./ToolHost";

/** 工具内容：memo 隔离，切换工具、台前调度或自由分屏换位时不无谓重渲染工具内部树，100% DOM 保活 */
const StageBody = memo(function StageBody({ tool }: { tool: ResolvedTool }) {
  return <ToolHost tool={tool} />;
});

const NAMED_DIRECTIONS: Array<{ pos: NamedSlotPosition; label: string }> = [
  { pos: "left", label: "移至左侧" },
  { pos: "right", label: "移至右侧" },
  { pos: "top-left", label: "移至左上" },
  { pos: "top-right", label: "移至右上" },
  { pos: "bottom-left", label: "移至左下" },
  { pos: "bottom-right", label: "移至右下" },
];

export interface WindowFrameProps {
  win: WinState;
  tool: ResolvedTool;
  selectableTools?: ResolvedTool[];
  openIds?: Set<string>;
  draggingSlot?: number | null;
  onSlotDragStart?: (slotIdx: number) => void;
  onSlotDragEnd?: () => void;
}

export const WindowFrame = memo(function WindowFrame({
  win,
  tool,
  selectableTools = [],
  openIds,
  draggingSlot = null,
  onSlotDragStart,
  onSlotDragEnd,
}: WindowFrameProps) {
  const focused = useWindows((s) => s.focusedId === win.id);
  const focusWin = useWindows((s) => s.focus);
  const closeWin = useWindows((s) => s.close);

  const layoutMode = useDesk((s) => s.layoutMode);
  const splitPreset = useDesk((s) => s.splitPreset);
  const splitSlots = useDesk((s) => s.splitSlots);
  const activeSlotIndex = useDesk((s) => s.activeSlotIndex);
  const stageSwapSeq = useDesk((s) => s.stageSwapSeq);

  const setSplitSlotTool = useDesk((s) => s.setSplitSlotTool);
  const swapSplitSlots = useDesk((s) => s.swapSplitSlots);
  const moveSplitSlotToNamedPos = useDesk((s) => s.moveSplitSlotToNamedPos);
  const setActiveSlotIndex = useDesk((s) => s.setActiveSlotIndex);
  const maximizeSlotAsMain = useDesk((s) => s.maximizeSlotAsMain);
  const exitMultiMode = useDesk((s) => s.exitMultiMode);

  const [dragOver, setDragOver] = useState(false);
  const [animatingSwap, setAnimatingSwap] = useState(false);
  const prevSwapSeqRef = useRef(stageSwapSeq);

  const presetDef = useMemo(
    () => SPLIT_PRESET_MAP.get(splitPreset) || SPLIT_PRESETS[0],
    [splitPreset]
  );

  const slotIndex = useMemo(() => {
    if (layoutMode !== "split") return -1;
    return splitSlots.slice(0, presetDef.slotCount).indexOf(win.id);
  }, [layoutMode, splitSlots, presetDef.slotCount, win.id]);

  const inSplit = layoutMode === "split" && slotIndex >= 0 && win.mode !== "min";
  const inMacStage = layoutMode === "stage" && focused && win.mode !== "min";
  const activeSingle = layoutMode === "single" && focused && win.mode !== "min";
  const visible = layoutMode === "split" ? inSplit : layoutMode === "stage" ? inMacStage : activeSingle;

  // 苹果 Mac 台前调度切入主舞台时的平滑弹簧过渡
  useEffect(() => {
    if (!inMacStage) return;
    if (prevSwapSeqRef.current !== stageSwapSeq) {
      prevSwapSeqRef.current = stageSwapSeq;
    }
    setAnimatingSwap(true);
    const t = window.setTimeout(() => setAnimatingSwap(false), 310);
    return () => window.clearTimeout(t);
  }, [inMacStage, stageSwapSeq]);

  const slotCell = inSplit ? presetDef.slots[slotIndex] : undefined;

  const gridStyle = useMemo<CSSProperties | undefined>(() => {
    if (!inSplit || !slotCell) return undefined;
    return {
      gridColumn: slotCell.gridColumn,
      gridRow: slotCell.gridRow,
    };
  }, [inSplit, slotCell]);

  // 6.9.6：每个窗口独占一个稳定的操作按钮插槽，仅在前台时挂到顶栏；
  // 之前所有窗口直接 portal 到同一个顶栏节点，切换窗口后会残留出重复按钮。
  const [actionsSlot] = useState<HTMLElement | null>(() => {
    if (typeof document === "undefined") return null;
    const el = document.createElement("div");
    el.className = "hh-page-actions__slot";
    el.dataset.win = win.id;
    return el;
  });

  const isForeground = focused && win.mode !== "min";

  useLayoutEffect(() => {
    if (!actionsSlot) return;
    if (!isForeground) {
      actionsSlot.remove();
      return;
    }
    const attach = () => {
      const host = document.getElementById("hh-page-actions");
      if (!host) return;
      // 顶栏只属于前台窗口：清掉其它（含残留的）插槽
      host.querySelectorAll(".hh-page-actions__slot").forEach((el) => {
        if (el !== actionsSlot) el.remove();
      });
      if (actionsSlot.parentElement !== host) host.appendChild(actionsSlot);
    };
    attach();
    // 顶栏可能稍后才渲染出插槽宿主
    const t = window.setTimeout(attach, 60);
    return () => {
      window.clearTimeout(t);
      actionsSlot.remove();
    };
  }, [actionsSlot, isForeground]);

  const ctx = useMemo(
    () => ({
      id: win.id,
      actionsHost: isForeground ? actionsSlot : null,
    }),
    [win.id, isForeground, actionsSlot]
  );

  const groupedTools = useMemo(() => {
    const bySpace = new Map<SpaceId, ResolvedTool[]>();
    for (const sp of SPACES) bySpace.set(sp.id, []);
    for (const t of selectableTools) {
      if (t.id === "home" || t.hidden) continue;
      bySpace.get(t.space)?.push(t);
    }
    return SPACES.filter((sp) => sp.id !== "home")
      .map((sp) => ({ space: sp, items: bySpace.get(sp.id) || [] }))
      .filter((g) => g.items.length > 0);
  }, [selectableTools]);

  const moveMenuItems = useMemo<MenuItemDef[]>(() => {
    if (!inSplit) return [];
    const items: MenuItemDef[] = [{ section: `当前布局（${presetDef.label}）槽位互换` }];
    for (const cell of presetDef.slots) {
      const isHere = cell.index === slotIndex;
      items.push({
        label: isHere ? `${cell.title}（当前位置）` : `${cell.moveLabel}（${cell.title}）`,
        icon: <ArrowLeftRight size={13} />,
        disabled: isHere,
        onSelect: () => swapSplitSlots(slotIndex, cell.index),
      });
    }
    items.push({ separator: true }, { section: "自由指定屏幕方位" });
    for (const dir of NAMED_DIRECTIONS) {
      const isCurrentDir = slotCell?.posKey === dir.pos;
      items.push({
        label: dir.label,
        icon: <Move size={13} />,
        disabled: isCurrentDir,
        onSelect: () => moveSplitSlotToNamedPos(slotIndex, dir.pos),
      });
    }
    return items;
  }, [inSplit, presetDef, slotIndex, slotCell?.posKey, swapSplitSlots, moveSplitSlotToNamedPos]);

  const handleDetach = () => {
    if (tool.id === "huahua-edit" && isInDesktopShell()) {
      launchHuahuaEditIfDesktop();
      return;
    }
    openDetachedTool(tool.id, tool.name);
  };

  const Icon = tool.Icon;
  const isActiveSlot = inSplit && (activeSlotIndex === slotIndex || focused);

  return (
    <section
      style={gridStyle}
      className={clsx(
        "hh-stage-pane",
        "hh-stage-pane--full",
        inMacStage && "hh-stage-pane--mac-main",
        inMacStage && animatingSwap && "hh-stage-pane--mac-swap",
        inSplit && "hh-stage-pane--split-slot",
        inSplit && isActiveSlot && "hh-stage-pane--split-active",
        inSplit && dragOver && "hh-stage-pane--split-dropover",
        inSplit && draggingSlot === slotIndex && "hh-stage-pane--split-dragging",
        tool.def?.layout === "flush" && "hh-stage-pane--flush",
        !visible && "hh-stage-pane--hidden"
      )}
      aria-label={tool.name}
      aria-hidden={!visible}
      onPointerDownCapture={() => {
        if (inSplit) {
          if (activeSlotIndex !== slotIndex) setActiveSlotIndex(slotIndex);
          else if (!focused) focusWin(win.id);
        }
      }}
      onDragOver={
        inSplit
          ? (e) => {
              if (e.dataTransfer.types.includes("text/x-hh-slot")) {
                e.preventDefault();
                e.dataTransfer.dropEffect = "move";
                if (!dragOver) setDragOver(true);
              }
            }
          : undefined
      }
      onDragLeave={
        inSplit
          ? () => {
              if (dragOver) setDragOver(false);
            }
          : undefined
      }
      onDrop={
        inSplit
          ? (e) => {
              e.preventDefault();
              setDragOver(false);
              const rawFrom = e.dataTransfer.getData("text/x-hh-slot");
              const fromIdx = Number.parseInt(rawFrom, 10);
              if (!Number.isNaN(fromIdx) && fromIdx !== slotIndex) {
                swapSplitSlots(fromIdx, slotIndex);
              }
              onSlotDragEnd?.();
            }
          : undefined
      }
    >
      {/* ① 苹果 Mac 台前调度主舞台窗口顶栏 */}
      {inMacStage && (
        <div className="hh-mac-main-chrome">
          <div className="hh-mac-main-chrome__left">
            <div className="hh-mac-dots" aria-label="窗口控制">
              <button
                type="button"
                className="hh-mac-dot hh-mac-dot--close"
                title={`关闭「${tool.name}」`}
                onClick={() => closeWin(win.id)}
              />
              <button
                type="button"
                className="hh-mac-dot hh-mac-dot--min"
                title="退回单窗视图"
                onClick={() => exitMultiMode(win.id)}
              />
              <button
                type="button"
                className="hh-mac-dot hh-mac-dot--max"
                title="放大铺满全屏工作区"
                onClick={() => exitMultiMode(win.id)}
              />
            </div>

            <span className="hh-mac-main-chrome__title">
              <Icon size={13} />
              <span className="hh-ellipsis">{tool.name}</span>
            </span>
            <span className="hh-mac-main-chrome__pill">台前主舞台</span>
          </div>

          <div className="hh-mac-main-chrome__ops">
            <button
              type="button"
              className="hh-frame-chrome__text-btn"
              title="拎出为独立窗口"
              onClick={handleDetach}
            >
              <ExternalLink size={11} />
              <span>拎出</span>
            </button>
            <button
              type="button"
              className="hh-frame-chrome__text-btn hh-frame-chrome__text-btn--primary"
              onClick={() => exitMultiMode(win.id)}
            >
              <Maximize2 size={11} />
              <span>单窗铺满</span>
            </button>
          </div>
        </div>
      )}

      {/* ② 自由分屏槽位标题栏（支持拖拽换位 + 内联切工具 + 移至任意方位 + 一键放大为主窗口） */}
      {inSplit && slotCell && (
        <div
          className={clsx("hh-split-chrome", isActiveSlot && "hh-split-chrome--active")}
          draggable
          onDragStart={(e) => {
            e.dataTransfer.setData("text/x-hh-slot", String(slotIndex));
            e.dataTransfer.effectAllowed = "move";
            onSlotDragStart?.(slotIndex);
          }}
          onDragEnd={() => {
            setDragOver(false);
            onSlotDragEnd?.();
          }}
        >
          <div className="hh-split-chrome__left">
            <span
              className="hh-split-chrome__grip"
              title="按住标题栏拖拽到其他分屏槽位即可自由互换位置"
            >
              <GripVertical size={13} />
            </span>

            <span className="hh-split-chrome__pos-badge">{slotCell.title}</span>

            {/* 内联工具切换选择器 */}
            <div className="hh-split-chrome__switcher" onClick={(e) => e.stopPropagation()}>
              <Icon size={12} className="hh-split-chrome__tool-icon" />
              <select
                className="hh-split-chrome__select"
                value={tool.id}
                aria-label={`${slotCell.title}工具选择`}
                onChange={(e) => setSplitSlotTool(slotIndex, e.target.value || null)}
              >
                {groupedTools.map(({ space, items }) => (
                  <optgroup key={space.id} label={space.name}>
                    {items.map((cand) => (
                      <option key={cand.id} value={cand.id}>
                        {openIds?.has(cand.id) ? "● " : ""}
                        {cand.short || cand.name}
                      </option>
                    ))}
                  </optgroup>
                ))}
              </select>
            </div>
          </div>

          <div className="hh-split-chrome__ops" onClick={(e) => e.stopPropagation()}>
            {/* 双屏快捷互换 */}
            {presetDef.slotCount === 2 && (
              <button
                type="button"
                className="hh-frame-chrome__text-btn"
                title={
                  splitPreset === "lr-2"
                    ? slotIndex === 0
                      ? "移至右侧"
                      : "移至左侧"
                    : slotIndex === 0
                      ? "移至下侧"
                      : "移至上侧"
                }
                onClick={() => swapSplitSlots(0, 1)}
              >
                <ArrowLeftRight size={11} />
                <span>
                  {splitPreset === "lr-2"
                    ? slotIndex === 0
                      ? "移至右侧"
                      : "移至左侧"
                    : slotIndex === 0
                      ? "移至下侧"
                      : "移至上侧"}
                </span>
              </button>
            )}

            {/* 任意方位移动下拉菜单 */}
            <Menu
              width={216}
              items={moveMenuItems}
              trigger={
                <button
                  type="button"
                  className="hh-frame-chrome__text-btn"
                  title="自由选择将该窗口移至哪个位置"
                >
                  <Move size={11} />
                  <span>位置</span>
                  <ChevronDown size={11} />
                </button>
              }
            />

            {/* 一键放大为主窗口 */}
            <button
              type="button"
              className="hh-frame-chrome__text-btn hh-frame-chrome__text-btn--primary"
              title="将该槽位工具放大为主窗口"
              onClick={() => maximizeSlotAsMain(slotIndex)}
            >
              <Maximize2 size={11} />
              <span>放大为主窗口</span>
            </button>

            <button
              type="button"
              className="hh-frame-chrome__btn"
              title="拎出为独立窗口"
              onClick={handleDetach}
            >
              <ExternalLink size={12} />
            </button>

            <button
              type="button"
              className="hh-frame-chrome__btn"
              title="清空此分屏槽位（工具保持后台运行）"
              onClick={() => setSplitSlotTool(slotIndex, null)}
            >
              <X size={12} />
            </button>
          </div>
        </div>
      )}

      <WindowContext.Provider value={ctx}>
        <StageBody tool={tool} />
      </WindowContext.Provider>
    </section>
  );
});
