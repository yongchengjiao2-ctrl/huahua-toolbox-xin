import { useEffect, useMemo, useRef, useState, type CSSProperties } from "react";
import { ArrowUpRight, ExternalLink, LayoutGrid, Maximize2, Sparkles, Star, X } from "lucide-react";
import { clsx } from "@/core/format";
import { usePrefs } from "@/core/prefs";
import { navigate } from "@/core/router";
import { openDetachedTool } from "@/core/desktop";
import { useWindows } from "@/core/window";
import { SPACES, type ResolvedTool, type SpaceId } from "@/registry/tools";
import { SettingsCenter } from "@/modules/settings/SettingsCenter";
import { Badge, EmptyState, SearchInput, Tooltip, useContextMenu } from "@/ui";
import { useTools } from "./useTools";
import { useDesk, showDesk } from "./deskStore";
import { WindowFrame } from "./WindowFrame";
import { ToolHost } from "./ToolHost";

/* ------------------------------------------------------------------ 工具卡片（支持核心主打 & 常规两级视觉重点） */
function ToolCard({ tool, spotlight = false }: { tool: ResolvedTool; spotlight?: boolean }) {
  const pinned = usePrefs((s) => s.pinned.includes(tool.id));
  const togglePinned = usePrefs((s) => s.togglePinned);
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
            { label: "打开窗口", icon: <Icon />, onSelect: () => navigate(tool.id) },
            { label: "最大化打开", icon: <Maximize2 />, onSelect: () => useWindows.getState().open(tool.id, { mode: "max" }) },
            { label: "在独立系统窗口打开", icon: <ExternalLink />, onSelect: () => openDetachedTool(tool.id, tool.name) },
            { separator: true },
            { label: pinned ? "从我的常用移除" : "添加到我的常用", icon: <Star />, onSelect: () => togglePinned(tool.id) },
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
              已打开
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
            togglePinned(tool.id);
          }}
        >
          <Star fill={pinned ? "currentColor" : "none"} />
        </span>
      </button>
      {ctx.node}
    </>
  );
}

/* ------------------------------------------------------------------ 分类启动台（带分类专属色 + 核心主打/专项分级） */
function CategoryView({ spaceId }: { spaceId: SpaceId }) {
  const tools = useTools();
  const space = SPACES.find((s) => s.id === spaceId) || SPACES[0];
  const [q, setQ] = useState("");
  const list = tools.filter((t) => t.space === space.id);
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
              {space.eyebrow}
            </div>
            <h1 className="hh-cat__title">
              {space.name}
              <span className="hh-cat__count">{list.length} 个工具</span>
            </h1>
            <p className="hh-cat__desc">{space.desc}</p>
          </div>
          <SearchInput value={q} onChange={setQ} placeholder={`在「${space.name}」中搜索`} style={{ width: 260 }} />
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

/* ------------------------------------------------------------------ 底部任务坞 */
function Dock() {
  const wins = useWindows((s) => s.wins);
  const focusedId = useWindows((s) => s.focusedId);
  const tools = useTools();
  const view = useDesk((s) => s.view);
  if (!wins.length) return null;
  const byId = new Map(tools.map((t) => [t.id, t]));
  const ordered = [...wins].sort((a, b) => a.openedAt - b.openedAt);
  return (
    <div className="hh-dock" role="toolbar" aria-label="已打开的窗口">
      <Tooltip content="显示桌面" side="top">
        <button className="hh-dock__item hh-dock__item--desk" onClick={() => showDesk(view)} aria-label="显示桌面">
          <LayoutGrid />
        </button>
      </Tooltip>
      <span className="hh-dock__sep" />
      {ordered.map((w) => {
        const t = byId.get(w.id);
        if (!t) return null;
        const I = t.Icon;
        const active = focusedId === w.id && w.mode !== "min";
        return (
          <div key={w.id} className={clsx("hh-dock__item", active && "hh-dock__item--active", w.mode === "min" && "hh-dock__item--min")}>
            <button
              className="hh-dock__btn"
              onClick={() => (active ? useWindows.getState().minimize(w.id) : useWindows.getState().focus(w.id))}
              title={t.name}
            >
              <I />
              <span className="hh-dock__label">{t.short}</span>
            </button>
            <button className="hh-dock__close" aria-label={`关闭 ${t.short}`} onClick={() => useWindows.getState().close(w.id)}>
              <X />
            </button>
          </div>
        );
      })}
    </div>
  );
}

/* ------------------------------------------------------------------ 桌面（首页 / 设置 / 分类启动台 + 窗口层） */
export function Desk() {
  const view = useDesk((s) => s.view);
  const settingsTab = useDesk((s) => s.settingsTab);
  const wins = useWindows((s) => s.wins);
  const setDeskRect = useWindows((s) => s.setDesk);
  const tools = useTools();
  const ref = useRef<HTMLDivElement>(null);
  const byId = useMemo(() => new Map(tools.map((t) => [t.id, t])), [tools]);
  const home = byId.get("home");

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

  return (
    <div className="hh-desk" ref={ref}>
      <div className="hh-desk__view">
        {view === "home" ? (
          <ToolHost tool={home} />
        ) : view === "settings" ? (
          <SettingsCenter key={settingsTab} initialTab={settingsTab} />
        ) : (
          <CategoryView spaceId={view} />
        )}
      </div>
      <div className="hh-snap-hint" aria-hidden="true" />
      <div className="hh-desk__windows">
        {wins.map((w) => {
          const t = byId.get(w.id);
          return t ? <WindowFrame key={w.id} win={w} tool={t} /> : null;
        })}
      </div>
      <Dock />
    </div>
  );
}
