import { useEffect, useMemo, useRef, useState, type CSSProperties } from "react";
import { createPortal } from "react-dom";
import {
  ChevronRight,
  Coins,
  Compass,
  ExternalLink,
  House,
  LayoutGrid,
  PanelLeftClose,
  PanelLeftOpen,
  Plus,
  Search,
  Settings,
  Star,
  Trash2,
  X,
} from "lucide-react";
import { isInDesktopShell, openDetachedTool } from "@/core/desktop";
import { clsx } from "@/core/format";
import { usePrefs } from "@/core/prefs";
import { navigate } from "@/core/router";
import { useUi } from "@/core/ui-store";
import { useWindows } from "@/core/window";
import { SPACES, type ResolvedTool, type SpaceDef, type SpaceId } from "@/registry/tools";
import { HuahuaLogo, IconButton, Kbd, Tooltip } from "@/ui";
import { useTools, useVisibleTools } from "./useTools";
import {
  getPreferredToolForSpace,
  launchHuahuaEditIfDesktop,
  openSpaceDirect,
  showDesk,
  showSettings,
  useDesk,
} from "./deskStore";
import { PinnedPickerPopover, togglePinnedSync, useShellContextMenu } from "./PinnedPicker";

interface FlyoutState {
  key: "home" | SpaceId;
  top: number;
  left: number;
}

function openToolNewWindow(t: ResolvedTool) {
  if (t.id === "huahua-edit" && isInDesktopShell()) {
    launchHuahuaEditIfDesktop();
    return;
  }
  openDetachedTool(t.id, t.name);
}

export function Sidebar() {
  const compact = usePrefs((s) => s.compactSidebar);
  const setCompact = usePrefs((s) => s.setCompactSidebar);
  const pinned = usePrefs((s) => s.pinned);
  const setPalette = useUi((s) => s.setPaletteOpen);
  const allTools = useTools();
  const tools = useVisibleTools();
  const deskView = useDesk((s) => s.view);
  const lastToolBySpace = useDesk((s) => s.lastToolBySpace);
  const focusedId = useWindows((s) => s.focusedId);
  const wins = useWindows((s) => s.wins);
  const ctx = useShellContextMenu();

  const [hoverBrand, setHoverBrand] = useState(false);
  const [pinAnchor, setPinAnchor] = useState<HTMLElement | null>(null);
  const [flyout, setFlyout] = useState<FlyoutState | null>(null);
  const closeTimerRef = useRef<number | null>(null);

  useEffect(() => {
    return () => {
      if (closeTimerRef.current) window.clearTimeout(closeTimerRef.current);
    };
  }, []);

  const cancelCloseFlyout = () => {
    if (closeTimerRef.current) {
      window.clearTimeout(closeTimerRef.current);
      closeTimerRef.current = null;
    }
  };

  const openFlyout = (key: "home" | SpaceId, el: HTMLElement) => {
    cancelCloseFlyout();
    const rect = el.getBoundingClientRect();
    const estHeight = 320;
    const top = Math.max(12, Math.min(rect.top - 6, window.innerHeight - estHeight));
    setFlyout({ key, top, left: rect.right + 8 });
  };

  const scheduleCloseFlyout = () => {
    cancelCloseFlyout();
    closeTimerRef.current = window.setTimeout(() => {
      closeTimerRef.current = null;
      setFlyout(null);
    }, 140);
  };

  const closeFlyoutNow = () => {
    cancelCloseFlyout();
    setFlyout(null);
  };

  const allById = useMemo(() => new Map(allTools.map((t) => [t.id, t])), [allTools]);
  const byId = useMemo(() => new Map(tools.map((t) => [t.id, t])), [tools]);
  const spaceById = useMemo(() => new Map(SPACES.map((sp) => [sp.id, sp])), []);
  const openIds = useMemo(() => new Set(wins.map((w) => w.id)), [wins]);
  const orderedWins = useMemo(
    () =>
      [...wins]
        .filter((w) => {
          const t = byId.get(w.id);
          return Boolean(t && !t.hidden);
        })
        .sort((a, b) => a.openedAt - b.openedAt),
    [wins, byId]
  );

  const pinnedTools = useMemo(() => {
    const out: ResolvedTool[] = [];
    const seen = new Set<string>();
    for (const rawId of pinned) {
      const id = rawId === "codex-edit" ? "huahua-edit" : rawId;
      if (!id || id === "home" || seen.has(id)) continue;
      const t = byId.get(id);
      if (t && !t.hidden) {
        seen.add(id);
        out.push(t);
      }
    }
    return out;
  }, [pinned, byId]);

  const toolsBySpace = useMemo(() => {
    const map = new Map<SpaceId, ResolvedTool[]>();
    for (const sp of SPACES) map.set(sp.id, []);
    for (const t of tools) {
      if (t.id === "home" || t.id === "team-chat" || t.hidden) continue;
      const arr = map.get(t.space);
      if (arr) arr.push(t);
    }
    return map;
  }, [tools]);

  // 8 大工作流分类（以及动态新增时的 more）；绝不在侧栏渲染独立的站长后台入口
  const spaces: SpaceDef[] = SPACES.filter(
    (s) => s.inSidebar && (s.id !== "more" || (toolsBySpace.get("more")?.length || 0) > 0)
  );
  const activeSpaceOfFocused = focusedId && focusedId !== "team-chat" ? allById.get(focusedId)?.space : null;

  const togglePinPopover = (e: React.MouseEvent<HTMLElement>) => {
    const el = e.currentTarget;
    setPinAnchor((cur) => (cur === el ? null : el));
  };

  const renderItem = (opts: {
    key: string;
    tourId?: string;
    label: string;
    tooltip?: string;
    icon: React.ReactNode;
    active: boolean;
    accentColor?: string;
    accentColor2?: string;
    hasOpenWin?: boolean;
    badge?: number | string;
    badgeDanger?: boolean;
    count?: number;
    flyoutKey?: "home" | SpaceId;
    onClick: () => void;
    onContextMenu?: (e: React.MouseEvent) => void;
  }) => {
    const style = opts.accentColor
      ? ({
          ["--item-c1" as any]: opts.accentColor,
          ["--item-c2" as any]: opts.accentColor2 || opts.accentColor,
        } as CSSProperties)
      : undefined;
    const isFlyoutTarget = Boolean(opts.flyoutKey && flyout?.key === opts.flyoutKey);
    const btn = (
      <button
        key={opts.key}
        type="button"
        data-tour-id={opts.tourId}
        style={style}
        className={clsx(
          "hh-cat-nav",
          opts.active && "hh-cat-nav--active",
          opts.accentColor && "hh-cat-nav--tinted",
          isFlyoutTarget && "hh-cat-nav--hovering"
        )}
        onClick={() => {
          closeFlyoutNow();
          opts.onClick();
        }}
        onContextMenu={opts.onContextMenu}
        onMouseEnter={opts.flyoutKey ? (e) => openFlyout(opts.flyoutKey!, e.currentTarget) : undefined}
        onMouseLeave={opts.flyoutKey ? scheduleCloseFlyout : undefined}
        aria-label={opts.label}
        aria-current={opts.active ? "page" : undefined}
        title={!compact && !opts.flyoutKey ? opts.tooltip : undefined}
      >
        <span className="hh-cat-nav__icon">{opts.icon}</span>
        {!compact && <span className="hh-cat-nav__label">{opts.label}</span>}
        {opts.badge ? (
          <span className={clsx("hh-nav-item__badge", opts.badgeDanger && "hh-nav-item__badge--danger")}>{opts.badge}</span>
        ) : !compact && opts.hasOpenWin ? (
          <span className="hh-cat-nav__dot" title="该板块有后台运行中的工具" />
        ) : !compact && opts.count !== undefined ? (
          <span className="hh-cat-nav__count">{opts.count}</span>
        ) : null}
      </button>
    );
    if (compact && !opts.flyoutKey) {
      return (
        <Tooltip key={opts.key} content={opts.tooltip || opts.label} side="right">
          {btn}
        </Tooltip>
      );
    }
    return btn;
  };

  const flyoutNode = (() => {
    if (!flyout) return null;
    const isHome = flyout.key === "home";
    const sp = isHome ? spaceById.get("data") : spaceById.get(flyout.key);
    const list = isHome ? toolsBySpace.get("data") || [] : toolsBySpace.get(flyout.key) || [];
    const accent = sp?.color || "#D9822B";
    const accent2 = sp?.color2 || "#E85D4A";
    const title = isHome ? "首页与数据汇总" : sp?.name || "工具列表";
    const SpaceIcon = isHome ? House : sp?.icon || LayoutGrid;

    return createPortal(
      <div
        className="hh-flyout"
        role="menu"
        aria-label={`${title}快捷工具菜单`}
        style={
          {
            top: flyout.top,
            left: flyout.left,
            ["--fo-c1" as any]: accent,
            ["--fo-c2" as any]: accent2,
          } as CSSProperties
        }
        onMouseEnter={cancelCloseFlyout}
        onMouseLeave={scheduleCloseFlyout}
      >
        <div className="hh-flyout__head">
          <span className="hh-flyout__badge">
            <SpaceIcon size={13} />
          </span>
          <span className="hh-flyout__title">{title}</span>
          {!isHome && sp && list.length > 1 && (
            <button
              type="button"
              className="hh-flyout__overview"
              onClick={() => {
                closeFlyoutNow();
                showDesk(sp.id);
              }}
            >
              总览
              <ChevronRight size={11} />
            </button>
          )}
        </div>

        <div className="hh-flyout__list">
          {isHome && (
            <button
              type="button"
              role="menuitem"
              className={clsx("hh-flyout__item", !focusedId && deskView === "home" && "hh-flyout__item--active")}
              onClick={() => {
                closeFlyoutNow();
                showDesk("home");
              }}
            >
              <span className="hh-flyout__icon">
                <House size={14} />
              </span>
              <span className="hh-flyout__name">首页工作室</span>
              <span className="hh-flyout__tag">创作总览</span>
            </button>
          )}
          {isHome && list.length > 0 && <div className="hh-flyout__sep" />}

          {list.map((t) => {
            const Icon = t.Icon;
            const isActive = focusedId === t.id;
            const isRunning = openIds.has(t.id);
            const isPinned = pinned.includes(t.id);
            const tag = t.highlight || t.badge;
            return (
              <div
                key={t.id}
                className={clsx("hh-flyout__item", isActive && "hh-flyout__item--active")}
                role="menuitem"
                tabIndex={0}
                onClick={() => {
                  closeFlyoutNow();
                  navigate(t.id);
                }}
                onKeyDown={(e) => {
                  if (e.key === "Enter" || e.key === " ") {
                    e.preventDefault();
                    closeFlyoutNow();
                    navigate(t.id);
                  }
                }}
                onContextMenu={(e) =>
                  ctx.open(e, [
                    {
                      label: `打开「${t.short}」`,
                      icon: <Icon />,
                      onSelect: () => {
                        closeFlyoutNow();
                        navigate(t.id);
                      },
                    },
                    {
                      label: "在新窗口打开",
                      icon: <ExternalLink />,
                      onSelect: () => {
                        closeFlyoutNow();
                        openToolNewWindow(t);
                      },
                    },
                    { separator: true },
                    {
                      label: isPinned ? "从我的常用移除" : "添加到我的常用",
                      icon: <Star />,
                      onSelect: () => togglePinnedSync(t.id, { notify: true, toolName: t.short }),
                    },
                  ])
                }
              >
                <span className="hh-flyout__icon">
                  <Icon size={14} />
                </span>
                <span className="hh-flyout__name">{t.short}</span>
                {isRunning && !isActive && <span className="hh-flyout__dot" title="后台保活运行中" />}
                {tag && <span className="hh-flyout__tag">{tag}</span>}
                <button
                  type="button"
                  className={clsx("hh-flyout__star", isPinned && "hh-flyout__star--on")}
                  title={isPinned ? "从我的常用移除" : "添加到我的常用"}
                  aria-label={isPinned ? "从我的常用移除" : "添加到我的常用"}
                  onClick={(e) => {
                    e.stopPropagation();
                    togglePinnedSync(t.id, { notify: true, toolName: t.short });
                  }}
                >
                  <Star size={12} fill={isPinned ? "currentColor" : "none"} />
                </button>
              </div>
            );
          })}
        </div>
      </div>,
      document.body
    );
  })();

  return (
    <aside className="hh-sidebar" aria-label="主导航">
      <div
        className="hh-sidebar__brand"
        onMouseEnter={() => setHoverBrand(true)}
        onMouseLeave={() => setHoverBrand(false)}
      >
        {compact ? (
          hoverBrand ? (
            <IconButton label="展开侧栏 (Ctrl+B)" tooltipSide="right" onClick={() => setCompact(false)}>
              <PanelLeftOpen />
            </IconButton>
          ) : (
            <button type="button" className="hh-brand-logo-btn" aria-label="回到首页" onClick={() => showDesk("home")}>
              <HuahuaLogo size={34} />
            </button>
          )
        ) : (
          <>
            <button type="button" className="hh-brand-logo-btn" aria-label="回到首页" onClick={() => showDesk("home")}>
              <HuahuaLogo size={34} />
            </button>
            <div className="hh-sidebar__brand-text" onClick={() => showDesk("home")} style={{ cursor: "pointer" }}>
              <span className="hh-sidebar__brand-name">花花工具箱</span>
              <span className="hh-sidebar__brand-sub">短剧漫剧 · 暖白创作台</span>
            </div>
            <IconButton label="收起侧栏 (Ctrl+B)" size="sm" onClick={() => setCompact(true)}>
              <PanelLeftClose />
            </IconButton>
          </>
        )}
      </div>

      {compact ? (
        <div className="hh-sidebar__compact-search">
          <Tooltip content="搜索工具或操作 (Ctrl+K)" side="right">
            <button type="button" className="hh-cat-nav" onClick={() => setPalette(true)} aria-label="搜索工具">
              <span className="hh-cat-nav__icon">
                <Search />
              </span>
            </button>
          </Tooltip>
        </div>
      ) : (
        <button type="button" className="hh-sidebar__search" onClick={() => setPalette(true)}>
          <Search />
          <span className="hh-grow">搜索全部工具…</span>
          <Kbd>Ctrl</Kbd>
          <Kbd>K</Kbd>
        </button>
      )}

      <nav className="hh-sidebar__scroll">
        {/* 1. 首页入口 */}
        {renderItem({
          key: "home",
          tourId: "tour-nav-home",
          label: "首页桌面",
          icon: <House />,
          active: !focusedId && deskView === "home",
          accentColor: "#D9822B",
          accentColor2: "#E85D4A",
          flyoutKey: "home",
          onClick: () => showDesk("home"),
        })}

        {/* 2. 我的常用快捷小图标区（Item 12：未添加任何常用工具时完全不显示，返回 null） */}
        {pinnedTools.length === 0 ? null : compact ? (
          <>
            <div className="hh-compact-sep" />
            <div className="hh-pinned-rail hh-pinned-rail--compact" aria-label="我的常用">
              {pinnedTools.slice(0, 6).map((t) => {
                const Icon = t.Icon;
                const sp = spaceById.get(t.space);
                const isActive = focusedId === t.id;
                const isRunning = openIds.has(t.id);
                return (
                  <Tooltip key={t.id} content={`常用 · ${t.short}（右键管理）`} side="right">
                    <button
                      type="button"
                      className={clsx("hh-pin-mini", isActive && "hh-pin-mini--active")}
                      style={
                        {
                          ["--pm-c1" as any]: sp?.color || "#D9822B",
                          ["--pm-c2" as any]: sp?.color2 || "#E85D4A",
                        } as CSSProperties
                      }
                      aria-label={t.name}
                      onClick={() => navigate(t.id)}
                      onContextMenu={(e) =>
                        ctx.open(e, [
                          { label: `切换到「${t.short}」`, icon: <Icon />, onSelect: () => navigate(t.id) },
                          { label: "在新窗口打开", icon: <ExternalLink />, onSelect: () => openToolNewWindow(t) },
                          { separator: true },
                          {
                            label: "从我的常用移除",
                            icon: <Star />,
                            onSelect: () => togglePinnedSync(t.id, { notify: true, toolName: t.short }),
                          },
                        ])
                      }
                    >
                      <Icon />
                      {isRunning && !isActive && <span className="hh-pin-mini__dot" />}
                    </button>
                  </Tooltip>
                );
              })}
              <Tooltip content="添加或管理我的常用" side="right">
                <button
                  type="button"
                  className="hh-pin-mini hh-pin-mini--add"
                  aria-label="管理我的常用"
                  onClick={togglePinPopover}
                >
                  <Plus />
                </button>
              </Tooltip>
            </div>
          </>
        ) : (
          <section className="hh-pinned-rail" aria-label="我的常用">
            <div className="hh-rail-head">
              <span className="hh-rail-head__title">
                <Star size={11} />
                我的常用
              </span>
              <Tooltip content="添加或管理常用工具" side="right">
                <button
                  type="button"
                  className="hh-rail-head__btn"
                  aria-label="添加常用工具"
                  onClick={togglePinPopover}
                >
                  <Plus size={12} />
                </button>
              </Tooltip>
            </div>
            <div className="hh-pin-grid">
              {pinnedTools.map((t) => {
                const Icon = t.Icon;
                const sp = spaceById.get(t.space);
                const isActive = focusedId === t.id;
                const isRunning = openIds.has(t.id);
                return (
                  <Tooltip key={t.id} content={t.short} side="right">
                    <div
                      className="hh-pin-mini-wrap"
                      onContextMenu={(e) =>
                        ctx.open(e, [
                          { label: `切换到「${t.short}」`, icon: <Icon />, onSelect: () => navigate(t.id) },
                          { label: "在新窗口打开", icon: <ExternalLink />, onSelect: () => openToolNewWindow(t) },
                          { separator: true },
                          {
                            label: "从我的常用移除",
                            icon: <Star />,
                            onSelect: () => togglePinnedSync(t.id, { notify: true, toolName: t.short }),
                          },
                        ])
                      }
                    >
                      <button
                        type="button"
                        className={clsx("hh-pin-mini", isActive && "hh-pin-mini--active")}
                        style={
                          {
                            ["--pm-c1" as any]: sp?.color || "#D9822B",
                            ["--pm-c2" as any]: sp?.color2 || "#E85D4A",
                          } as CSSProperties
                        }
                        aria-label={t.name}
                        onClick={() => navigate(t.id)}
                      >
                        <Icon />
                        {isRunning && !isActive && <span className="hh-pin-mini__dot" />}
                      </button>
                      <button
                        type="button"
                        className="hh-pin-mini__unpin"
                        aria-label={`从我的常用移除 ${t.short}`}
                        title={`从我的常用移除「${t.short}」`}
                        onClick={(e) => {
                          e.stopPropagation();
                          togglePinnedSync(t.id, { notify: true, toolName: t.short });
                        }}
                      >
                        <X size={10} />
                      </button>
                    </div>
                  </Tooltip>
                );
              })}
            </div>
          </section>
        )}

        {/* 3. 8 大工作流分类（单工具板块直出无多余切换条，多工具板块悬停展开右侧浮层子菜单） */}
        {!compact && <div className="hh-sidebar__section-label">工作流分类</div>}
        {compact && <div className="hh-compact-sep" />}

        {spaces.map((sp) => {
          const Icon = sp.icon;
          const spTools = toolsBySpace.get(sp.id) || [];
          const hasOpen = spTools.some((t) => openIds.has(t.id));
          const isCurrent = (!focusedId && deskView === sp.id) || activeSpaceOfFocused === sp.id;
          const preferred = getPreferredToolForSpace(sp.id, tools, lastToolBySpace);
          const hasMultiple = spTools.length > 1;
          const isPreferredPinned = preferred ? pinned.includes(preferred.id) : false;

          return renderItem({
            key: sp.id,
            tourId: `tour-nav-${sp.id}`,
            label: sp.name,
            tooltip: preferred && hasMultiple ? `${sp.name} · 直出「${preferred.short}」` : sp.name,
            icon: <Icon />,
            active: isCurrent,
            accentColor: sp.color,
            accentColor2: sp.color2,
            hasOpenWin: hasOpen,
            count: hasMultiple ? spTools.length : undefined,
            flyoutKey: hasMultiple ? sp.id : undefined,
            onClick: () => openSpaceDirect(sp.id),
            onContextMenu: (e) =>
              ctx.open(
                e,
                hasMultiple
                  ? [
                      {
                        label: preferred ? `直出「${preferred.short}」` : `进入「${sp.name}」`,
                        icon: <Icon />,
                        onSelect: () => openSpaceDirect(sp.id),
                      },
                      {
                        label: `查看板块总览 (${spTools.length} 项)`,
                        icon: <LayoutGrid />,
                        onSelect: () => showDesk(sp.id),
                      },
                      ...(preferred
                        ? [
                            { separator: true as const },
                            {
                              label: isPreferredPinned
                                ? `将「${preferred.short}」从我的常用移除`
                                : `添加到我的常用（${preferred.short}）`,
                              icon: <Star />,
                              onSelect: () =>
                                togglePinnedSync(preferred.id, { notify: true, toolName: preferred.short }),
                            },
                          ]
                        : []),
                    ]
                  : [
                      {
                        label: `打开「${sp.name}」`,
                        icon: <Icon />,
                        onSelect: () => openSpaceDirect(sp.id),
                      },
                      ...(preferred
                        ? [
                            {
                              label: "在新窗口打开",
                              icon: <ExternalLink />,
                              onSelect: () => openToolNewWindow(preferred),
                            },
                            { separator: true as const },
                            {
                              label: isPreferredPinned ? "从我的常用移除" : "添加到我的常用",
                              icon: <Star />,
                              onSelect: () =>
                                togglePinnedSync(preferred.id, { notify: true, toolName: preferred.short }),
                            },
                          ]
                        : []),
                    ]
              ),
          });
        })}

        {/* 4. 左侧「运行中 · 快速切换」小图标栏 */}
        {orderedWins.length > 0 && (
          <>
            {compact && <div className="hh-compact-sep" />}
            <section
              className={clsx("hh-running-rail", compact && "hh-running-rail--compact")}
              aria-label="运行中工具快速切换"
            >
              {!compact && (
                <div className="hh-running-rail__head">
                  <span className="hh-running-rail__title">
                    <span className="hh-running-rail__pulse" />
                    运行中
                    <span className="hh-running-rail__count">{orderedWins.length}</span>
                  </span>
                  <Tooltip content="关闭全部运行中工具" side="right">
                    <button
                      type="button"
                      className="hh-running-rail__clear"
                      onClick={() => useWindows.getState().closeAll()}
                    >
                      清空
                    </button>
                  </Tooltip>
                </div>
              )}

              <div className={clsx("hh-running-grid", compact && "hh-running-grid--compact")}>
                {orderedWins.map((w) => {
                  const t = byId.get(w.id);
                  if (!t || t.hidden) return null;
                  const Icon = t.Icon;
                  const sp = spaceById.get(t.space);
                  const isActive = focusedId === w.id && w.mode !== "min";
                  const isPinned = pinned.includes(t.id);
                  const tileStyle = {
                    ["--run-c1" as any]: sp?.color || "#D9822B",
                    ["--run-c2" as any]: sp?.color2 || "#E85D4A",
                  } as CSSProperties;

                  return (
                    <Tooltip
                      key={w.id}
                      content={`${t.short} · ${isActive ? "正在使用中" : "后台保活 · 点击秒切"}`}
                      side="right"
                    >
                      <div
                        className={clsx("hh-running-tile", isActive && "hh-running-tile--active")}
                        style={tileStyle}
                        onContextMenu={(e) =>
                          ctx.open(e, [
                            {
                              label: isActive ? `当前使用：${t.short}` : `秒切到「${t.short}」`,
                              icon: <Icon />,
                              disabled: isActive,
                              onSelect: () => useWindows.getState().focus(w.id),
                            },
                            {
                              label: "在新窗口打开",
                              icon: <ExternalLink />,
                              onSelect: () => openToolNewWindow(t),
                            },
                            {
                              label: isPinned ? "从我的常用移除" : "添加到我的常用",
                              icon: <Star />,
                              onSelect: () => togglePinnedSync(t.id, { notify: true, toolName: t.short }),
                            },
                            { separator: true },
                            {
                              label: `关闭「${t.short}」`,
                              icon: <X />,
                              onSelect: () => useWindows.getState().close(w.id),
                            },
                            {
                              label: `关闭全部 (${orderedWins.length})`,
                              icon: <Trash2 />,
                              danger: true,
                              onSelect: () => useWindows.getState().closeAll(),
                            },
                          ])
                        }
                      >
                        <button
                          type="button"
                          className="hh-running-tile__btn"
                          aria-label={`切换到 ${t.name}`}
                          aria-current={isActive ? "page" : undefined}
                          onClick={() => useWindows.getState().focus(w.id)}
                        >
                          <Icon />
                        </button>
                        {!isActive && <span className="hh-running-tile__live" aria-hidden="true" />}
                        <button
                          type="button"
                          className="hh-running-tile__close"
                          aria-label={`关闭 ${t.short}`}
                          title={`关闭 ${t.name}`}
                          onClick={(e) => {
                            e.stopPropagation();
                            useWindows.getState().close(w.id);
                          }}
                        >
                          <X size={10} />
                        </button>
                      </div>
                    </Tooltip>
                  );
                })}
              </div>
            </section>
          </>
        )}
      </nav>

      <div className="hh-sidebar__foot">
        {compact ? (
          <div className="hh-sidebar__foot-compact">
            {renderItem({
              key: "settings",
              label: "设置",
              tooltip: "系统设置与每日时薪",
              icon: <Settings />,
              active: !focusedId && deskView === "settings",
              onClick: () => showSettings("general"),
              onContextMenu: (e) =>
                ctx.open(e, [
                  { label: "通用与外观设置", icon: <Settings />, onSelect: () => showSettings("general") },
                  { label: "每日时薪计算器", icon: <Coins />, onSelect: () => showSettings("wage") },
                  {
                    label: "新手五步引导",
                    icon: <Compass />,
                    onSelect: () => window.dispatchEvent(new CustomEvent("huahua:open-onboarding")),
                  },
                ]),
            })}
          </div>
        ) : (
          renderItem({
            key: "settings",
            label: "设置",
            icon: <Settings />,
            active: !focusedId && deskView === "settings",
            onClick: () => showSettings("general"),
            onContextMenu: (e) =>
              ctx.open(e, [
                { label: "通用与外观设置", icon: <Settings />, onSelect: () => showSettings("general") },
                { label: "每日时薪计算器", icon: <Coins />, onSelect: () => showSettings("wage") },
                {
                  label: "新手五步引导",
                  icon: <Compass />,
                  onSelect: () => window.dispatchEvent(new CustomEvent("huahua:open-onboarding")),
                },
              ]),
          })
        )}
      </div>

      {flyoutNode}
      <PinnedPickerPopover open={Boolean(pinAnchor)} anchorEl={pinAnchor} onClose={() => setPinAnchor(null)} />
      {ctx.node}
    </aside>
  );
}
