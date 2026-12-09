import { useEffect, useMemo, useRef, useState, type CSSProperties, type WheelEvent } from "react";
import {
  ArrowUpRight,
  Columns2,
  ExternalLink,
  Grid2x2,
  Layers,
  LayoutPanelLeft,
  LayoutPanelTop,
  Maximize2,
  Plus,
  Rows2,
  Sparkles,
  Star,
  X,
} from "lucide-react";
import { clsx } from "@/core/format";
import { usePrefs } from "@/core/prefs";
import { navigate } from "@/core/router";
import { isInDesktopShell, openDetachedTool } from "@/core/desktop";
import { useWindows } from "@/core/window";
import { SPACES, type ResolvedTool, type SpaceDef, type SpaceId } from "@/registry/tools";
import { SettingsCenter } from "@/modules/settings/SettingsCenter";
import { Badge, Button, EmptyState, Popover, SearchInput } from "@/ui";
import { useTools, useVisibleTools } from "./useTools";
import {
  launchHuahuaEditIfDesktop,
  openSpaceDirect,
  SPLIT_PRESETS,
  SPLIT_PRESET_MAP,
  useDesk,
  type SplitPreset,
  type SplitSlotCellDef,
} from "./deskStore";
import { togglePinnedSync, useShellContextMenu } from "./PinnedPicker";
import { WindowFrame } from "./WindowFrame";
import { useMac } from "./mac/macStore";
import { AllToolsPage } from "./mac/AllToolsPage";
import { ToolHost } from "./ToolHost";

function openToolNewWindow(t: ResolvedTool) {
  if (t.id === "huahua-edit" && isInDesktopShell()) {
    launchHuahuaEditIfDesktop();
    return;
  }
  openDetachedTool(t.id, t.name);
}

function splitPresetIcon(id: SplitPreset) {
  switch (id) {
    case "lr-2":
      return <Columns2 size={13} />;
    case "tb-2":
      return <Rows2 size={13} />;
    case "l1-r2":
      return <LayoutPanelLeft size={13} />;
    case "l2-r1":
      return <LayoutPanelTop size={13} />;
    case "grid-4":
      return <Grid2x2 size={13} />;
  }
}

/* ------------------------------------------------------------------ 板块内紧凑 34px 步骤切换条（仅单窗口模式下 >= 2 个可见工具的板块显示） */
function SpaceToolBar({
  space,
  tools,
  focusedId,
  openIds,
}: {
  space: SpaceDef;
  tools: ResolvedTool[];
  focusedId: string | null;
  openIds: Set<string>;
}) {
  const pinned = usePrefs((s) => s.pinned);
  const stripRef = useRef<HTMLDivElement>(null);
  const ctx = useShellContextMenu();

  useEffect(() => {
    const strip = stripRef.current;
    if (!strip || !focusedId) return;
    const activeBtn = strip.querySelector<HTMLElement>(".hh-space-bar__item--active");
    activeBtn?.scrollIntoView({ behavior: "smooth", block: "nearest", inline: "nearest" });
  }, [focusedId, space.id]);

  const handleWheel = (e: WheelEvent<HTMLDivElement>) => {
    const el = stripRef.current;
    if (!el || el.scrollWidth <= el.clientWidth) return;
    if (Math.abs(e.deltaY) > Math.abs(e.deltaX)) {
      el.scrollLeft += e.deltaY;
      e.preventDefault();
    }
  };

  const barStyle = {
    ["--sb-c1" as any]: space.color,
    ["--sb-c2" as any]: space.color2,
  } as CSSProperties;

  return (
    <div className="hh-space-bar" style={barStyle} role="navigation" aria-label={`${space.name}步骤快速切换`}>
      <div ref={stripRef} className="hh-space-bar__strip" onWheel={handleWheel}>
        {tools.map((t) => {
          const Icon = t.Icon;
          const isActive = focusedId === t.id;
          const isRunning = openIds.has(t.id);
          const isPinned = pinned.includes(t.id);
          return (
            <button
              key={t.id}
              type="button"
              className={clsx(
                "hh-space-bar__item",
                isActive && "hh-space-bar__item--active",
                isRunning && !isActive && !t.comingSoon && "hh-space-bar__item--running"
              )}
              style={t.comingSoon ? { opacity: 0.54, filter: "grayscale(0.9)" } : undefined}
              title={t.comingSoon ? `${t.name} · 敬请期待` : t.description ? `${t.name} · ${t.description}` : t.name}
              aria-current={isActive ? "page" : undefined}
              onClick={() => navigate(t.id)}
              onContextMenu={(e) =>
                ctx.open(
                  e,
                  t.comingSoon
                    ? [{ label: `${t.short}（敬请期待）`, icon: <Icon />, onSelect: () => navigate(t.id) }]
                    : [
                        { label: `切换到「${t.short}」`, icon: <Icon />, onSelect: () => navigate(t.id) },
                        { label: "在新窗口打开", icon: <ExternalLink />, onSelect: () => openToolNewWindow(t) },
                        { separator: true },
                        {
                          label: isPinned ? "从我的常用移除" : "添加到我的常用",
                          icon: <Star />,
                          onSelect: () => togglePinnedSync(t.id, { notify: true, toolName: t.short }),
                        },
                      ]
                )
              }
            >
              <span className="hh-space-bar__icon">
                <Icon />
              </span>
              <span className="hh-space-bar__label">{t.comingSoon ? `${t.short} · 敬请期待` : t.short}</span>
              {isRunning && !isActive && !t.comingSoon && <span className="hh-space-bar__dot" title="后台保活运行中" />}
            </button>
          );
        })}
      </div>
      {ctx.node}
    </div>
  );
}

/* ------------------------------------------------------------------ ① 苹果 Mac 台前调度（Stage Manager）左侧 190px 3D 卡片条 */
function MacStageManagerStrip({
  sideTools,
  focusedTool,
  visibleTools,
  openIds,
}: {
  sideTools: ResolvedTool[];
  focusedTool: ResolvedTool | undefined;
  visibleTools: ResolvedTool[];
  openIds: Set<string>;
}) {
  const swapStageMain = useDesk((s) => s.swapStageMain);
  const closeWin = useWindows((s) => s.close);
  const openWin = useWindows((s) => s.open);
  const focusWin = useWindows((s) => s.focus);

  const addBtnRef = useRef<HTMLButtonElement>(null);
  const [addOpen, setAddOpen] = useState(false);
  const [searchQ, setSearchQ] = useState("");

  const spaceById = useMemo(() => new Map(SPACES.map((sp) => [sp.id, sp])), []);

  const addableTools = useMemo(() => {
    const q = searchQ.trim().toLowerCase();
    return visibleTools.filter((t) => {
      if (t.id === "home" || t.hidden) return false;
      if (!q) return true;
      return `${t.name} ${t.short} ${t.description || ""}`.toLowerCase().includes(q);
    });
  }, [visibleTools, searchQ]);

  // 将新增工具以保活后台形式加入左侧台前调度条，或直接切入主舞台
  const handleAddWindowToStrip = (toolId: string, makeMain: boolean) => {
    const prevFocused = useWindows.getState().focusedId;
    if (makeMain || !prevFocused) {
      swapStageMain(toolId);
    } else {
      openWin(toolId);
      if (prevFocused !== toolId) focusWin(prevFocused);
    }
    setAddOpen(false);
    setSearchQ("");
  };

  return (
    <aside className="hh-mac-strip" aria-label="苹果台前调度窗口列表">
      <div className="hh-mac-strip__head">
        <span className="hh-mac-strip__eyebrow">
          <Layers size={12} />
          <span>台前调度</span>
        </span>
        <span className="hh-mac-strip__count">{sideTools.length + (focusedTool ? 1 : 0)} 窗</span>
      </div>

      <div className="hh-mac-strip__cards">
        {sideTools.length === 0 ? (
          <div className="hh-mac-strip__empty">
            <span>点击下方「+ 添加窗口」打开更多工具，点击侧边 3D 卡片即可秒切至主舞台</span>
          </div>
        ) : (
          sideTools.map((t) => {
            const Icon = t.Icon;
            const sp = spaceById.get(t.space);
            const c1 = sp?.color || "#D9822B";
            const c2 = sp?.color2 || "#E85D4A";
            return (
              <div
                key={t.id}
                role="button"
                tabIndex={0}
                className="hh-mac-card"
                style={{ ["--mc-c1" as any]: c1, ["--mc-c2" as any]: c2 } as CSSProperties}
                title={`点击将「${t.name}」平滑切换至中心主舞台`}
                onClick={() => swapStageMain(t.id)}
                onKeyDown={(e) => {
                  if (e.key === "Enter" || e.key === " ") {
                    e.preventDefault();
                    swapStageMain(t.id);
                  }
                }}
              >
                <div className="hh-mac-card__chrome">
                  <span className="hh-mac-card__dots" aria-hidden="true">
                    <i style={{ background: "#FF5F57" }} />
                    <i style={{ background: "#FEBC2E" }} />
                    <i style={{ background: "#28C840" }} />
                  </span>
                  <span className="hh-mac-card__live">
                    <i />
                    运行中
                  </span>
                  <button
                    type="button"
                    className="hh-mac-card__close"
                    title={`关闭「${t.name}」`}
                    aria-label={`关闭 ${t.name}`}
                    onClick={(e) => {
                      e.stopPropagation();
                      closeWin(t.id);
                    }}
                  >
                    <X size={11} />
                  </button>
                </div>

                <div className="hh-mac-card__preview">
                  <div className="hh-mac-card__icon">
                    <Icon size={17} />
                  </div>
                  <div className="hh-mac-card__meta">
                    <strong className="hh-mac-card__title">{t.short || t.name}</strong>
                    <span className="hh-mac-card__space">{sp?.name || "创作工具"}</span>
                  </div>
                </div>
              </div>
            );
          })
        )}
      </div>

      <button
        ref={addBtnRef}
        type="button"
        className="hh-mac-strip__add-pill"
        onClick={() => setAddOpen((v) => !v)}
      >
        <Plus size={13} />
        <span>添加窗口</span>
      </button>

      <Popover
        open={addOpen}
        anchorEl={addBtnRef.current}
        onClose={() => {
          setAddOpen(false);
          setSearchQ("");
        }}
        side="right"
        align="end"
        width={296}
      >
        <div className="hh-stage-picker-pop">
          <div className="hh-stage-picker-pop__head">
            <strong>添加工具窗口至台前调度</strong>
            <SearchInput
              size="sm"
              value={searchQ}
              onChange={setSearchQ}
              placeholder="搜索要打开的工具…"
              autoFocus
            />
          </div>
          <div className="hh-stage-picker-pop__list">
            {addableTools.map((t) => {
              const Icon = t.Icon;
              const isOpen = openIds.has(t.id);
              const isMain = focusedTool?.id === t.id;
              return (
                <div key={t.id} className="hh-stage-picker-row">
                  <button
                    type="button"
                    className="hh-stage-picker-row__main"
                    disabled={isMain}
                    onClick={() => handleAddWindowToStrip(t.id, true)}
                  >
                    <Icon size={14} />
                    <span className="hh-ellipsis">{t.short || t.name}</span>
                    {isMain ? (
                      <Badge tone="accent">主舞台</Badge>
                    ) : isOpen ? (
                      <Badge tone="success">已驻留</Badge>
                    ) : null}
                  </button>
                  {!isOpen && (
                    <button
                      type="button"
                      className="hh-stage-picker-row__side"
                      title="仅加入左侧台前调度侧栏待命，不打断当前主舞台"
                      onClick={() => handleAddWindowToStrip(t.id, false)}
                    >
                      +侧栏
                    </button>
                  )}
                </div>
              );
            })}
          </div>
        </div>
      </Popover>
    </aside>
  );
}

/* ------------------------------------------------------------------ ② 自由分屏模式顶部布局选择栏 + 空槽位选工具卡 */
function SplitLayoutTopBar() {
  const splitPreset = useDesk((s) => s.splitPreset);
  const setSplitPreset = useDesk((s) => s.setSplitPreset);
  const enterStageMode = useDesk((s) => s.enterStageMode);
  const exitMultiMode = useDesk((s) => s.exitMultiMode);

  return (
    <div className="hh-split-bar" role="toolbar" aria-label="自由分屏布局选择栏">
      <div className="hh-split-bar__presets">
        <span className="hh-split-bar__label">自由分屏布局：</span>
        {SPLIT_PRESETS.map((p) => {
          const active = splitPreset === p.id;
          return (
            <button
              key={p.id}
              type="button"
              className={clsx("hh-split-bar__btn", active && "hh-split-bar__btn--active")}
              onClick={() => setSplitPreset(p.id)}
            >
              {splitPresetIcon(p.id)}
              <span>{p.label}</span>
            </button>
          );
        })}
      </div>

      <div className="hh-split-bar__right">
        <span className="hh-split-bar__hint">拖拽标题栏或点「位置」可任选摆放方位</span>
        <button
          type="button"
          className="hh-split-bar__action"
          onClick={() => enterStageMode()}
          title="切换到苹果 Mac 台前调度 3D 切屏模式"
        >
          <Layers size={12} />
          <span>切至台前调度</span>
        </button>
        <button
          type="button"
          className="hh-split-bar__action hh-split-bar__action--exit"
          onClick={() => exitMultiMode()}
        >
          <Maximize2 size={12} />
          <span>退出分屏</span>
        </button>
      </div>
    </div>
  );
}

function EmptySplitSlotCard({
  cell,
  visibleTools,
  openIds,
  usedSlotIds,
  onSlotDragEnd,
}: {
  cell: SplitSlotCellDef;
  visibleTools: ResolvedTool[];
  openIds: Set<string>;
  usedSlotIds: Set<string>;
  onSlotDragEnd: () => void;
}) {
  const setSplitSlotTool = useDesk((s) => s.setSplitSlotTool);
  const swapSplitSlots = useDesk((s) => s.swapSplitSlots);
  const activeSlotIndex = useDesk((s) => s.activeSlotIndex);
  const setActiveSlotIndex = useDesk((s) => s.setActiveSlotIndex);

  const [q, setQ] = useState("");
  const [dragOver, setDragOver] = useState(false);

  const spaceById = useMemo(() => new Map(SPACES.map((sp) => [sp.id, sp])), []);

  const candidates = useMemo(() => {
    const query = q.trim().toLowerCase();
    return visibleTools
      .filter((t) => {
        if (t.id === "home" || t.hidden) return false;
        if (!query) return true;
        const spName = spaceById.get(t.space)?.name || "";
        return `${t.name} ${t.short} ${spName} ${t.description || ""}`.toLowerCase().includes(query);
      })
      .sort((a, b) => {
        const aRun = Number(openIds.has(a.id) && !usedSlotIds.has(a.id));
        const bRun = Number(openIds.has(b.id) && !usedSlotIds.has(b.id));
        return bRun - aRun;
      });
  }, [visibleTools, q, spaceById, openIds, usedSlotIds]);

  const isSelected = activeSlotIndex === cell.index;

  return (
    <div
      style={{ gridColumn: cell.gridColumn, gridRow: cell.gridRow }}
      className={clsx(
        "hh-split-empty",
        isSelected && "hh-split-empty--active",
        dragOver && "hh-split-empty--dropover"
      )}
      onClick={() => setActiveSlotIndex(cell.index)}
      onDragOver={(e) => {
        if (e.dataTransfer.types.includes("text/x-hh-slot")) {
          e.preventDefault();
          e.dataTransfer.dropEffect = "move";
          if (!dragOver) setDragOver(true);
        }
      }}
      onDragLeave={() => {
        if (dragOver) setDragOver(false);
      }}
      onDrop={(e) => {
        e.preventDefault();
        setDragOver(false);
        const fromIdx = Number.parseInt(e.dataTransfer.getData("text/x-hh-slot"), 10);
        if (!Number.isNaN(fromIdx) && fromIdx !== cell.index) {
          swapSplitSlots(fromIdx, cell.index);
        }
        onSlotDragEnd();
      }}
    >
      <div className="hh-split-empty__head">
        <div className="hh-row hh-gap-2">
          <span className="hh-split-chrome__pos-badge">{cell.title}</span>
          <span className="hh-xs hh-subtle">选择放入此分屏位置的工具（或拖拽其他窗口至此）</span>
        </div>
        <div style={{ width: 200 }} onClick={(e) => e.stopPropagation()}>
          <SearchInput size="sm" value={q} onChange={setQ} placeholder="搜索工具放入此位置…" />
        </div>
      </div>

      <div className="hh-split-empty__grid" onClick={(e) => e.stopPropagation()}>
        {candidates.slice(0, 16).map((t) => {
          const Icon = t.Icon;
          const sp = spaceById.get(t.space);
          const running = openIds.has(t.id);
          const inOtherSlot = usedSlotIds.has(t.id);
          return (
            <button
              key={t.id}
              type="button"
              className={clsx("hh-split-pick-card", running && "hh-split-pick-card--running")}
              style={{ ["--spc" as any]: sp?.color || "#D9822B" } as CSSProperties}
              onClick={() => setSplitSlotTool(cell.index, t.id)}
            >
              <span className="hh-split-pick-card__icon">
                <Icon size={14} />
              </span>
              <span className="hh-split-pick-card__body">
                <strong className="hh-ellipsis">{t.short || t.name}</strong>
                <span className="hh-ellipsis">
                  {inOtherSlot ? "点击移至此位置" : running ? "运行中 · 秒放" : sp?.name || "工具"}
                </span>
              </span>
            </button>
          );
        })}
      </div>
    </div>
  );
}

/* ------------------------------------------------------------------ 工具卡片（支持核心主打 & 常规两级视觉重点） */
function ToolCard({ tool, spotlight = false }: { tool: ResolvedTool; spotlight?: boolean }) {
  const pinned = usePrefs((s) => s.pinned.includes(tool.id));
  const isOpen = useWindows((s) => s.wins.some((w) => w.id === tool.id));
  const ctx = useShellContextMenu();
  const Icon = tool.Icon;
  return (
    <>
      <button
        className={clsx("hh-tool-card", spotlight && "hh-tool-card--spot")}
        onClick={() => navigate(tool.id)}
        onContextMenu={(e) =>
          ctx.open(e, [
            { label: "打开工具", icon: <Icon />, onSelect: () => navigate(tool.id) },
            { label: "在新窗口打开", icon: <ExternalLink />, onSelect: () => openToolNewWindow(tool) },
            { separator: true },
            {
              label: pinned ? "从我的常用移除" : "添加到我的常用",
              icon: <Star />,
              onSelect: () => togglePinnedSync(tool.id, { notify: true, toolName: tool.short }),
            },
          ])
        }
      >
        <div className="hh-tool-card__top">
          <span className="hh-tool-card__icon">
            <Icon />
          </span>
          {spotlight && (tool.highlight || tool.badge) && (
            <span className="hh-spot-pill">
              <Sparkles size={11} />
              {tool.highlight || tool.badge}
            </span>
          )}
        </div>
        <span className="hh-tool-card__name">{tool.name}</span>
        <span className="hh-tool-card__desc">{tool.description}</span>
        <span className="hh-tool-card__meta">
          {isOpen ? (
            <Badge tone="accent" dot>
              运行中
            </Badge>
          ) : !spotlight && tool.badge ? (
            <Badge>{tool.badge}</Badge>
          ) : null}
          {spotlight && (
            <span className="hh-spot-cta">
              立即打开 <ArrowUpRight size={13} />
            </span>
          )}
        </span>
        <span
          className={clsx("hh-tool-card__pin", pinned && "hh-tool-card__pin--on")}
          role="button"
          title={pinned ? "从我的常用移除" : "添加到我的常用"}
          onClick={(e) => {
            e.stopPropagation();
            togglePinnedSync(tool.id, { notify: true, toolName: tool.short });
          }}
        >
          <Star fill={pinned ? "currentColor" : "none"} />
        </span>
      </button>
      {ctx.node}
    </>
  );
}

/* ------------------------------------------------------------------ 板块总览（按需切出搜索与批量点星收藏） */
function CategoryView({ spaceId }: { spaceId: SpaceId }) {
  const tools = useTools();
  const space = SPACES.find((s) => s.id === spaceId) || SPACES[0];
  const [q, setQ] = useState("");
  const list = tools.filter((t) => t.space === space.id && !t.hidden);
  const query = q.trim().toLowerCase();
  const shown = query ? list.filter((t) => (t.name + t.short + (t.description || "")).toLowerCase().includes(query)) : list;
  const featured = !query ? shown.filter((t) => t.featured) : [];
  const rest = !query ? shown.filter((t) => !t.featured) : shown;
  const SpaceIcon = space.icon;

  const catStyle = {
    ["--cat-c1" as any]: space.color,
    ["--cat-c2" as any]: space.color2,
  } as CSSProperties;

  return (
    <div className="hh-cat" style={catStyle}>
      <div className="hh-cat__banner">
        <div className="hh-cat__head">
          <div>
            <div className="hh-cat__eyebrow">
              <SpaceIcon />
              {space.eyebrow} · 板块总览
            </div>
            <h1 className="hh-cat__title">
              {space.name}
              <span className="hh-cat__count">{list.length} 个工具</span>
            </h1>
            <p className="hh-cat__desc">{space.desc}</p>
          </div>
          <div className="hh-row-wrap hh-gap-2">
            <SearchInput value={q} onChange={setQ} placeholder={`在「${space.name}」中搜索`} style={{ width: 240 }} />
            <Button variant="primary" size="sm" iconRight={<ArrowUpRight size={14} />} onClick={() => openSpaceDirect(space.id)}>
              直出主力工具
            </Button>
          </div>
        </div>
      </div>

      {shown.length === 0 ? (
        <EmptyState cat title="没有找到相关工具" description="换个关键词试试，或按 Ctrl+K 全局搜索" />
      ) : (
        <>
          {featured.length > 0 && (
            <section className="hh-cat-sec">
              <div className="hh-cat-sec__label">
                <span className="hh-cat-sec__dot" />
                核心主打 · 高频主力工作台
              </div>
              <div className="hh-spot-grid">
                {featured.map((t) => (
                  <ToolCard key={t.id} tool={t} spotlight />
                ))}
              </div>
            </section>
          )}

          {rest.length > 0 && (
            <section className="hh-cat-sec">
              {featured.length > 0 && (
                <div className="hh-cat-sec__label hh-cat-sec__label--sub">
                  专项工具与批处理 ({rest.length})
                </div>
              )}
              <div className="hh-tool-grid">
                {rest.map((t) => (
                  <ToolCard key={t.id} tool={t} />
                ))}
              </div>
            </section>
          )}
        </>
      )}
    </div>
  );
}

/* ------------------------------------------------------------------ 主工作舞台（单窗保活 + 苹果 Mac 台前调度 3D 切屏 + 5 布局自由分屏位置任选） */
export function Desk() {
  const view = useDesk((s) => s.view);
  const settingsTab = useDesk((s) => s.settingsTab);
  const layoutMode = useDesk((s) => s.layoutMode);
  const splitPreset = useDesk((s) => s.splitPreset);
  const splitSlots = useDesk((s) => s.splitSlots);

  const wins = useWindows((s) => s.wins);
  const focusedId = useWindows((s) => s.focusedId);
  const setDeskRect = useWindows((s) => s.setDesk);

  const tools = useTools();
  const visibleTools = useVisibleTools();
  const ref = useRef<HTMLDivElement>(null);
  const [draggingSlot, setDraggingSlot] = useState<number | null>(null);

  const byId = useMemo(() => new Map(tools.map((t) => [t.id, t])), [tools]);
  const openIds = useMemo(() => new Set(wins.filter((w) => w.mode !== "min").map((w) => w.id)), [wins]);
  const home = byId.get("home");

  const isStageMode = layoutMode === "stage";
  const isSplitMode = layoutMode === "split";
  const isMultiLayout = isStageMode || isSplitMode;

  const hasFocusedSingle = Boolean(
    focusedId && wins.some((w) => w.id === focusedId && w.mode !== "min")
  );
  const hasActiveStage = isMultiLayout || hasFocusedSingle;

  const focusedTool = hasFocusedSingle && focusedId ? byId.get(focusedId) : undefined;
  const activeSpace = useMemo(
    () => (focusedTool ? SPACES.find((sp) => sp.id === focusedTool.space) : undefined),
    [focusedTool]
  );
  const activeSpaceTools = useMemo(
    () => (activeSpace ? tools.filter((t) => t.space === activeSpace.id && t.id !== "home" && !t.hidden) : []),
    [activeSpace, tools]
  );

  // 单工具板块及多窗口模式下隐藏二级步骤条，释放最大垂直工作区高度
  const shellStyle = useMac((s) => s.shellStyle);
  // Mac 风格下板块内工具切换收进顶栏下拉框，不再单独占一行
  const showSpaceBar = Boolean(
    shellStyle !== "mac" &&
    layoutMode === "single" &&
      hasFocusedSingle &&
      activeSpace &&
      activeSpace.inSidebar &&
      activeSpace.id !== "lounge" &&
      activeSpaceTools.length >= 2
  );

  // 台前调度左侧卡片列表（按打开时间稳定排序，排除当前中心主舞台工具）
  const stageSideTools = useMemo(() => {
    if (!isStageMode) return [];
    return [...wins]
      .filter((w) => w.id !== focusedId && w.id !== "home")
      .sort((a, b) => a.openedAt - b.openedAt)
      .map((w) => byId.get(w.id))
      .filter((t): t is ResolvedTool => Boolean(t && !t.hidden));
  }, [isStageMode, wins, focusedId, byId]);

  const splitPresetDef = useMemo(
    () => SPLIT_PRESET_MAP.get(splitPreset) || SPLIT_PRESETS[0],
    [splitPreset]
  );

  const usedSplitIds = useMemo(() => {
    const s = new Set<string>();
    for (let i = 0; i < splitPresetDef.slotCount; i++) {
      const tid = splitSlots[i];
      if (tid) s.add(tid);
    }
    return s;
  }, [splitSlots, splitPresetDef.slotCount]);

  const splitGridStyle = useMemo<CSSProperties | undefined>(() => {
    if (!isSplitMode) return undefined;
    return {
      gridTemplateColumns: splitPresetDef.gridTemplateColumns,
      gridTemplateRows: splitPresetDef.gridTemplateRows,
    };
  }, [isSplitMode, splitPresetDef]);

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const ro = new ResizeObserver(([entry]) => {
      const r = entry.contentRect;
      setDeskRect({ width: Math.round(r.width), height: Math.round(r.height) });
    });
    ro.observe(el);
    return () => ro.disconnect();
  }, [setDeskRect]);

  useEffect(() => {
    if (!hasActiveStage) return;
    let raf2 = 0;
    const raf1 = window.requestAnimationFrame(() => {
      window.dispatchEvent(new Event("resize"));
      raf2 = window.requestAnimationFrame(() => {
        window.dispatchEvent(new Event("resize"));
      });
    });
    return () => {
      window.cancelAnimationFrame(raf1);
      window.cancelAnimationFrame(raf2);
    };
  }, [layoutMode, splitPreset, splitSlots, showSpaceBar, focusedId, hasActiveStage]);

  return (
    <div className="hh-desk" ref={ref}>
      <div className={clsx("hh-desk__view", hasActiveStage && "hh-desk__view--hidden")} aria-hidden={hasActiveStage}>
        {view === "home" ? (
          <ToolHost tool={home} />
        ) : view === "settings" ? (
          <SettingsCenter key={settingsTab} initialTab={settingsTab} />
        ) : view === "all" ? (
          <AllToolsPage />
        ) : (
          <CategoryView spaceId={view} />
        )}
      </div>

      {(wins.length > 0 || isMultiLayout) && (
        <div
          className={clsx(
            "hh-desk__stage",
            "hh-desk__stage--full",
            isStageMode && "hh-desk__stage--mac-stage",
            isSplitMode && "hh-desk__stage--split",
            !hasActiveStage && "hh-desk__stage--idle"
          )}
        >
          {showSpaceBar && activeSpace ? (
            <SpaceToolBar space={activeSpace} tools={activeSpaceTools} focusedId={focusedId} openIds={openIds} />
          ) : null}

          {isSplitMode && <SplitLayoutTopBar />}

          <div className={clsx("hh-stage-workspace", isStageMode && "hh-stage-workspace--mac")}>
            {isStageMode && (
              <MacStageManagerStrip
                sideTools={stageSideTools}
                focusedTool={focusedTool}
                visibleTools={visibleTools}
                openIds={openIds}
              />
            )}

            <div
              key="stage-body"
              style={splitGridStyle}
              className={clsx(
                "hh-stage-body",
                "hh-stage-body--full",
                isStageMode && "hh-stage-body--mac-stage",
                isSplitMode && "hh-stage-body--split"
              )}
            >
              {wins.map((w) => {
                const t = byId.get(w.id);
                return t ? (
                  <WindowFrame
                    key={w.id}
                    win={w}
                    tool={t}
                    selectableTools={visibleTools}
                    openIds={openIds}
                    draggingSlot={draggingSlot}
                    onSlotDragStart={setDraggingSlot}
                    onSlotDragEnd={() => setDraggingSlot(null)}
                  />
                ) : null;
              })}

              {isSplitMode &&
                splitPresetDef.slots.map((cell) => {
                  const assignedId = splitSlots[cell.index];
                  const hasLiveWin = Boolean(
                    assignedId &&
                      byId.has(assignedId) &&
                      wins.some((w) => w.id === assignedId && w.mode !== "min")
                  );
                  if (hasLiveWin) return null;
                  return (
                    <EmptySplitSlotCard
                      key={`empty-slot-${cell.index}`}
                      cell={cell}
                      visibleTools={visibleTools}
                      openIds={openIds}
                      usedSlotIds={usedSplitIds}
                      onSlotDragEnd={() => setDraggingSlot(null)}
                    />
                  );
                })}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
