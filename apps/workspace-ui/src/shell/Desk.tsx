import { useEffect, useMemo, useRef, useState, type CSSProperties, type WheelEvent } from "react";
import { ArrowUpRight, ExternalLink, LayoutGrid, Sparkles, Star } from "lucide-react";
import { clsx } from "@/core/format";
import { usePrefs } from "@/core/prefs";
import { navigate } from "@/core/router";
import { openDetachedTool } from "@/core/desktop";
import { useWindows } from "@/core/window";
import { SPACES, type ResolvedTool, type SpaceDef, type SpaceId } from "@/registry/tools";
import { SettingsCenter } from "@/modules/settings/SettingsCenter";
import { Badge, Button, EmptyState, SearchInput, Tooltip, useContextMenu } from "@/ui";
import { useTools } from "./useTools";
import { openSpaceDirect, showDesk, useDesk } from "./deskStore";
import { togglePinnedSync } from "./PinnedPicker";
import { WindowFrame } from "./WindowFrame";
import { ToolHost } from "./ToolHost";

/* ------------------------------------------------------------------ 板块内子工具快速切换条（中等屏幕展开，1 秒直切兄弟工具） */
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
  const ctx = useContextMenu();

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
    <div className="hh-space-bar" style={barStyle} role="navigation" aria-label={`${space.name}子工具快速切换`}>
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
                isRunning && !isActive && "hh-space-bar__item--running"
              )}
              title={t.description ? `${t.name} · ${t.description}` : t.name}
              aria-current={isActive ? "page" : undefined}
              onClick={() => navigate(t.id)}
              onContextMenu={(e) =>
                ctx.open(e, [
                  { label: `切换到「${t.short}」`, icon: <Icon />, onSelect: () => navigate(t.id) },
                  { label: "在新窗口打开", icon: <ExternalLink />, onSelect: () => openDetachedTool(t.id, t.name) },
                  { separator: true },
                  {
                    label: isPinned ? "从我的常用移除" : "加入我的常用",
                    icon: <Star />,
                    onSelect: () => togglePinnedSync(t.id),
                  },
                ])
              }
            >
              <span className="hh-space-bar__icon">
                <Icon />
              </span>
              <span className="hh-space-bar__label">{t.short}</span>
              {isRunning && !isActive && <span className="hh-space-bar__dot" title="后台保活运行中" />}
            </button>
          );
        })}
      </div>

      <div className="hh-space-bar__right">
        <Tooltip content={`查看「${space.name}」全部工具卡片、搜索与批量收藏`} side="bottom">
          <button
            type="button"
            className="hh-space-bar__overview"
            onClick={() => showDesk(space.id)}
            aria-label="板块总览"
          >
            <LayoutGrid size={13} />
            <span>板块总览</span>
          </button>
        </Tooltip>
      </div>
      {ctx.node}
    </div>
  );
}

/* ------------------------------------------------------------------ 工具卡片（支持核心主打 & 常规两级视觉重点） */
function ToolCard({ tool, spotlight = false }: { tool: ResolvedTool; spotlight?: boolean }) {
  const pinned = usePrefs((s) => s.pinned.includes(tool.id));
  const isOpen = useWindows((s) => s.wins.some((w) => w.id === tool.id));
  const ctx = useContextMenu();
  const Icon = tool.Icon;
  return (
    <>
      <button
        className={clsx("hh-tool-card", spotlight && "hh-tool-card--spot")}
        onClick={() => navigate(tool.id)}
        onContextMenu={(e) =>
          ctx.open(e, [
            { label: "打开工具", icon: <Icon />, onSelect: () => navigate(tool.id) },
            { label: "在新窗口打开", icon: <ExternalLink />, onSelect: () => openDetachedTool(tool.id, tool.name) },
            { separator: true },
            { label: pinned ? "从我的常用移除" : "添加到我的常用", icon: <Star />, onSelect: () => togglePinnedSync(tool.id) },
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
            togglePinnedSync(tool.id);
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

/* ------------------------------------------------------------------ 主工作舞台（首页 / 设置 / 板块总览 + 零卸载保活工具舞台 & 自由分框） */
export function Desk() {
  const view = useDesk((s) => s.view);
  const settingsTab = useDesk((s) => s.settingsTab);
  const wins = useWindows((s) => s.wins);
  const focusedId = useWindows((s) => s.focusedId);
  const multiFrame = useWindows((s) => s.multiFrame);
  const frameIds = useWindows((s) => s.frameIds);
  const setDeskRect = useWindows((s) => s.setDesk);
  const tools = useTools();
  const ref = useRef<HTMLDivElement>(null);
  const byId = useMemo(() => new Map(tools.map((t) => [t.id, t])), [tools]);
  const openIds = useMemo(() => new Set(wins.map((w) => w.id)), [wins]);
  const home = byId.get("home");

  const isMulti = multiFrame && frameIds.length >= 2;
  const hasActiveTool = Boolean(focusedId && wins.some((w) => w.id === focusedId && w.mode !== "min"));
  const focusedTool = hasActiveTool && focusedId ? byId.get(focusedId) : undefined;
  const activeSpace = useMemo(
    () => (focusedTool ? SPACES.find((sp) => sp.id === focusedTool.space) : undefined),
    [focusedTool]
  );
  const activeSpaceTools = useMemo(
    () => (activeSpace ? tools.filter((t) => t.space === activeSpace.id && t.id !== "home" && !t.hidden) : []),
    [activeSpace, tools]
  );

  // 休闲娱乐已整合为统一的四合一卡片门户（含桌宠），免去顶部切换条避免困惑
  const showSpaceBar = Boolean(
    !isMulti &&
      hasActiveTool &&
      activeSpace &&
      activeSpace.inSidebar &&
      activeSpace.id !== "lounge" &&
      activeSpaceTools.length > 1 &&
      focusedId !== "831-episode-download"
  );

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
    if (!hasActiveTool) return;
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
  }, [isMulti, frameIds.length, showSpaceBar, focusedId, hasActiveTool]);

  const multiGridStyle = useMemo<CSSProperties | undefined>(() => {
    if (!isMulti) return undefined;
    const sideCount = Math.max(1, frameIds.length - 1);
    return {
      gridTemplateColumns: "minmax(0, 2.28fr) minmax(300px, 1fr)",
      gridTemplateRows: `repeat(${sideCount}, minmax(0, 1fr))`,
    };
  }, [isMulti, frameIds.length]);

  return (
    <div className="hh-desk" ref={ref}>
      <div className={clsx("hh-desk__view", hasActiveTool && "hh-desk__view--hidden")} aria-hidden={hasActiveTool}>
        {view === "home" ? (
          <ToolHost tool={home} />
        ) : view === "settings" ? (
          <SettingsCenter key={settingsTab} initialTab={settingsTab} />
        ) : (
          <CategoryView spaceId={view} />
        )}
      </div>

      {wins.length > 0 && (
        <div
          className={clsx(
            "hh-desk__stage",
            "hh-desk__stage--full",
            isMulti && "hh-desk__stage--multiframe",
            !hasActiveTool && "hh-desk__stage--idle"
          )}
        >
          {showSpaceBar && activeSpace ? (
            <SpaceToolBar space={activeSpace} tools={activeSpaceTools} focusedId={focusedId} openIds={openIds} />
          ) : null}

          <div
            key="stage-body"
            style={multiGridStyle}
            className={clsx(
              "hh-stage-body",
              "hh-stage-body--full",
              isMulti && "hh-stage-body--multiframe"
            )}
          >
            {wins.map((w) => {
              const t = byId.get(w.id);
              return t ? <WindowFrame key={w.id} win={w} tool={t} /> : null;
            })}
          </div>
        </div>
      )}
    </div>
  );
}
