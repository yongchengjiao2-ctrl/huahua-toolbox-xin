import { useEffect, useMemo, useRef, useState, type CSSProperties } from "react";
import { createPortal } from "react-dom";
import {
  ChevronRight,
  ExternalLink,
  Gem,
  House,
  LayoutGrid,
  LogIn,
  PanelLeftClose,
  PanelLeftOpen,
  Plus,
  Search,
  Settings,
  Sparkles,
  Star,
  Trash2,
  Users,
  X,
} from "lucide-react";
import { authMediaUrl, useConn } from "@/core/conn";
import { openDetachedTool } from "@/core/desktop";
import { clsx, fmtPoints } from "@/core/format";
import { usePrefs } from "@/core/prefs";
import { navigate } from "@/core/router";
import { useSession } from "@/core/session";
import { useTeamStore } from "@/core/team";
import { useUi } from "@/core/ui-store";
import { useWindows } from "@/core/window";
import { SPACES, type ResolvedTool, type SpaceDef, type SpaceId } from "@/registry/tools";
import { Avatar, HuahuaLogo, IconButton, Kbd, Tooltip, useContextMenu } from "@/ui";
import { useTools, useVisibleTools } from "./useTools";
import { getPreferredToolForSpace, openSpaceDirect, showDesk, showSettings, useDesk } from "./deskStore";
import { PinnedPickerPopover, togglePinnedSync } from "./PinnedPicker";

interface FlyoutState {
  key: "home" | SpaceId;
  top: number;
  left: number;
}

export function Sidebar() {
  const compact = usePrefs((s) => s.compactSidebar);
  const setCompact = usePrefs((s) => s.setCompactSidebar);
  const pinned = usePrefs((s) => s.pinned);
  const setPalette = useUi((s) => s.setPaletteOpen);
  const openLogin = useUi((s) => s.openLogin);
  const conn = useConn();
  const membership = useSession((s) => s.membership);
  const teamEnabled = useTeamStore((s) => s.enabled);
  const activeSeatName = useTeamStore((s) => s.activeSeat?.displayName || "");
  const allTools = useTools();
  const tools = useVisibleTools();
  const deskView = useDesk((s) => s.view);
  const settingsTab = useDesk((s) => s.settingsTab);
  const lastToolBySpace = useDesk((s) => s.lastToolBySpace);
  const focusedId = useWindows((s) => s.focusedId);
  const wins = useWindows((s) => s.wins);
  const ctx = useContextMenu();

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
  const orderedWins = useMemo(() => [...wins].sort((a, b) => a.openedAt - b.openedAt), [wins]);

  const pinnedTools = useMemo(
    () => pinned.map((id) => byId.get(id)).filter((t): t is ResolvedTool => Boolean(t && t.id !== "home")),
    [pinned, byId]
  );

  const toolsBySpace = useMemo(() => {
    const map = new Map<SpaceId, ResolvedTool[]>();
    for (const sp of SPACES) map.set(sp.id, []);
    for (const t of tools) {
      if (t.id === "home" || t.id === "team-chat") continue;
      const arr = map.get(t.space);
      if (arr) arr.push(t);
    }
    return map;
  }, [tools]);

  const totalMicros = membership?.user
    ? (membership.user.subAvailableMicros || 0) + (membership.user.topupAvailableMicros || 0)
    : 0;
  const points = membership ? fmtPoints(totalMicros, membership.scale) : "--";
  const tier = membership?.plan?.name || "免费体验版";
  const isLoggedIn = Boolean(conn.token && conn.user);
  const userName = conn.user ? conn.user.displayName || conn.user.username : "创作者";
  const avatarSrc = conn.user?.avatarUrl ? authMediaUrl(conn.user.avatarUrl) : undefined;

  // 7 大工作流分类（以及动态新增时的 more）；绝不在侧栏渲染独立的站长后台入口
  const spaces: SpaceDef[] = SPACES.filter(
    (s) => s.inSidebar && (s.id !== "more" || (toolsBySpace.get("more")?.length || 0) > 0)
  );
  const activeSpaceOfFocused = focusedId && focusedId !== "team-chat" ? allById.get(focusedId)?.space : null;

  const renderItem = (opts: {
    key: string;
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
    // 有悬停浮层菜单的分类项不再叠加 Tooltip，防止浮层遮挡碰撞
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
    const accent = sp?.color || "#F4B04A";
    const accent2 = sp?.color2 || "#FF785A";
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
              <span className="hh-flyout__name">首页总览</span>
              <span className="hh-flyout__tag">每日驾驶舱</span>
            </button>
          )}
          {isHome && list.length > 0 && <div className="hh-flyout__sep" />}

          {list.map((t) => {
            const Icon = t.Icon;
            const isActive = focusedId === t.id;
            const isRunning = openIds.has(t.id);
            const tag = t.highlight || t.badge;
            return (
              <button
                key={t.id}
                type="button"
                role="menuitem"
                className={clsx("hh-flyout__item", isActive && "hh-flyout__item--active")}
                onClick={() => {
                  closeFlyoutNow();
                  navigate(t.id);
                }}
              >
                <span className="hh-flyout__icon">
                  <Icon size={14} />
                </span>
                <span className="hh-flyout__name">{t.short}</span>
                {isRunning && !isActive && <span className="hh-flyout__dot" title="后台保活运行中" />}
                {tag && <span className="hh-flyout__tag">{tag}</span>}
              </button>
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
              <HuahuaLogo size={36} />
            </button>
          )
        ) : (
          <>
            <button type="button" className="hh-brand-logo-btn" aria-label="回到首页" onClick={() => showDesk("home")}>
              <HuahuaLogo size={36} />
            </button>
            <div className="hh-sidebar__brand-text" onClick={() => showDesk("home")} style={{ cursor: "pointer" }}>
              <span className="hh-sidebar__brand-name">花花工具箱</span>
              <span className="hh-sidebar__brand-sub">短剧漫剧 · 创作工作台</span>
            </div>
            <IconButton label="收起侧栏 (Ctrl+B)" size="sm" onClick={() => setCompact(true)}>
              <PanelLeftClose />
            </IconButton>
          </>
        )}
      </div>

      {compact ? (
        <div style={{ padding: "4px 10px 6px" }}>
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
        {/* 1. 首页入口（悬停弹出首页总览 + 数据汇总全部工具） */}
        {renderItem({
          key: "home",
          label: "首页桌面",
          icon: <House />,
          active: !focusedId && deskView === "home",
          accentColor: "#F4B04A",
          accentColor2: "#FF785A",
          flyoutKey: "home",
          onClick: () => showDesk("home"),
        })}

        {/* 2. 我的常用快捷小图标区 */}
        {compact ? (
          <>
            <div className="hh-compact-sep" />
            <div className="hh-pinned-rail hh-pinned-rail--compact" aria-label="我的常用">
              {pinnedTools.slice(0, 6).map((t) => {
                const Icon = t.Icon;
                const sp = spaceById.get(t.space);
                const isActive = focusedId === t.id;
                const isRunning = openIds.has(t.id);
                return (
                  <Tooltip key={t.id} content={`常用 · ${t.short}`} side="right">
                    <button
                      type="button"
                      className={clsx("hh-pin-mini", isActive && "hh-pin-mini--active")}
                      style={
                        {
                          ["--pm-c1" as any]: sp?.color || "#F4B04A",
                          ["--pm-c2" as any]: sp?.color2 || "#FF785A",
                        } as CSSProperties
                      }
                      aria-label={t.name}
                      onClick={() => navigate(t.id)}
                      onContextMenu={(e) =>
                        ctx.open(e, [
                          { label: `打开「${t.short}」`, icon: <Icon />, onSelect: () => navigate(t.id) },
                          { label: "在新窗口打开", icon: <ExternalLink />, onSelect: () => openDetachedTool(t.id, t.name) },
                          { separator: true },
                          { label: "从我的常用移除", icon: <Star />, onSelect: () => togglePinnedSync(t.id) },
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
                  onClick={(e) => setPinAnchor((cur) => (cur ? null : e.currentTarget))}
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
                  onClick={(e) => setPinAnchor((cur) => (cur ? null : e.currentTarget))}
                >
                  <Plus size={12} />
                </button>
              </Tooltip>
            </div>
            {pinnedTools.length === 0 ? (
              <button
                type="button"
                className="hh-pin-empty-btn"
                onClick={(e) => setPinAnchor((cur) => (cur ? null : e.currentTarget))}
              >
                <Plus size={13} />
                <span>添加常用工具</span>
              </button>
            ) : (
              <div className="hh-pin-grid">
                {pinnedTools.map((t) => {
                  const Icon = t.Icon;
                  const sp = spaceById.get(t.space);
                  const isActive = focusedId === t.id;
                  const isRunning = openIds.has(t.id);
                  return (
                    <Tooltip key={t.id} content={t.short} side="right">
                      <button
                        type="button"
                        className={clsx("hh-pin-mini", isActive && "hh-pin-mini--active")}
                        style={
                          {
                            ["--pm-c1" as any]: sp?.color || "#F4B04A",
                            ["--pm-c2" as any]: sp?.color2 || "#FF785A",
                          } as CSSProperties
                        }
                        aria-label={t.name}
                        onClick={() => navigate(t.id)}
                        onContextMenu={(e) =>
                          ctx.open(e, [
                            { label: `打开「${t.short}」`, icon: <Icon />, onSelect: () => navigate(t.id) },
                            { label: "在新窗口打开", icon: <ExternalLink />, onSelect: () => openDetachedTool(t.id, t.name) },
                            { separator: true },
                            { label: "从我的常用移除", icon: <Star />, onSelect: () => togglePinnedSync(t.id) },
                          ])
                        }
                      >
                        <Icon />
                        {isRunning && !isActive && <span className="hh-pin-mini__dot" />}
                      </button>
                    </Tooltip>
                  );
                })}
              </div>
            )}
          </section>
        )}

        {/* 3. 7 大工作流分类（悬停展开右侧浮层子菜单，点击直出主力工具） */}
        {!compact && <div className="hh-sidebar__section-label">工作流分类</div>}
        {compact && <div className="hh-compact-sep" />}

        {spaces.map((sp) => {
          const Icon = sp.icon;
          const spTools = toolsBySpace.get(sp.id) || [];
          const hasOpen = spTools.some((t) => openIds.has(t.id));
          const isCurrent = (!focusedId && deskView === sp.id) || activeSpaceOfFocused === sp.id;
          const preferred = getPreferredToolForSpace(sp.id, tools, lastToolBySpace);
          return renderItem({
            key: sp.id,
            label: sp.name,
            tooltip: preferred ? `${sp.name} · 直出「${preferred.short}」` : sp.name,
            icon: <Icon />,
            active: isCurrent,
            accentColor: sp.color,
            accentColor2: sp.color2,
            hasOpenWin: hasOpen,
            count: spTools.length,
            flyoutKey: sp.id,
            onClick: () => openSpaceDirect(sp.id),
            onContextMenu: (e) =>
              ctx.open(e, [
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
              ]),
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
                  const t = allById.get(w.id);
                  if (!t) return null;
                  const Icon = t.Icon;
                  const sp = spaceById.get(t.space);
                  const isActive = focusedId === w.id && w.mode !== "min";
                  const isPinned = pinned.includes(t.id);
                  const tileStyle = {
                    ["--run-c1" as any]: sp?.color || "#F4B04A",
                    ["--run-c2" as any]: sp?.color2 || "#FF785A",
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
                              onSelect: () => openDetachedTool(t.id, t.name),
                            },
                            {
                              label: isPinned ? "从我的常用移除" : "加入我的常用",
                              icon: <Star />,
                              onSelect: () => togglePinnedSync(t.id),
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
            {!isLoggedIn ? (
              <Tooltip content="账号登录" side="right">
                <button
                  type="button"
                  className="hh-sidebar-login-icon"
                  onClick={() => openLogin()}
                  aria-label="登录"
                >
                  <LogIn size={17} />
                </button>
              </Tooltip>
            ) : (
              <Tooltip content={`${userName} · 点击进入个人设置`} side="right">
                <button
                  type="button"
                  className="hh-sidebar-avatar-compact"
                  onClick={() => showSettings("profile")}
                  aria-label="个人资料设置"
                >
                  <Avatar name={userName} src={avatarSrc} size={32} />
                </button>
              </Tooltip>
            )}
            {renderItem({
              key: "team",
              label: teamEnabled && activeSeatName ? `团队 · ${activeSeatName}` : "团队模式",
              tooltip: teamEnabled ? `团队模式已开启 · ${activeSeatName || "查看费用账单"}` : "团队模式与每人费用账单",
              icon: <Users />,
              active: !focusedId && deskView === "settings" && settingsTab === "team",
              accentColor: "#F4B04A",
              accentColor2: "#FF785A",
              onClick: () => showSettings("team"),
            })}
            {renderItem({
              key: "settings",
              label: "设置",
              icon: <Settings />,
              active: !focusedId && deskView === "settings" && settingsTab !== "profile" && settingsTab !== "team",
              onClick: () => showSettings("general"),
            })}
            <Tooltip content={`${tier} · ${points} 积分`} side="right">
              <button type="button" className="hh-cat-nav" onClick={() => navigate("membership-center")} aria-label="会员与积分">
                <span className="hh-cat-nav__icon">
                  <Gem />
                </span>
              </button>
            </Tooltip>
          </div>
        ) : (
          <>
            {!isLoggedIn ? (
              <button type="button" className="hh-sidebar-login-btn" onClick={() => openLogin()}>
                <LogIn size={15} />
                <span>登录 / 注册</span>
              </button>
            ) : (
              <button
                type="button"
                className={clsx(
                  "hh-sidebar-profile",
                  !focusedId && deskView === "settings" && settingsTab === "profile" && "hh-sidebar-profile--active"
                )}
                onClick={() => showSettings("profile")}
                title="点击进入个人资料设置（头像 / 好友号 / 改密）"
              >
                <Avatar name={userName} src={avatarSrc} size={32} />
                <span className="hh-sidebar-profile__meta">
                  <span className="hh-sidebar-profile__name hh-ellipsis">{userName}</span>
                  <span className="hh-sidebar-profile__sub hh-ellipsis">
                    {conn.user?.friendCode || `@${conn.user?.username || ""}`}
                  </span>
                </span>
              </button>
            )}

            <div style={{ marginBottom: 8, display: "flex", flexDirection: "column", gap: 4 }}>
              {renderItem({
                key: "team",
                label: teamEnabled && activeSeatName ? `团队 · ${activeSeatName}` : "团队模式与费用",
                tooltip: "多人共享花花账号、共享资源池与每人花费统计",
                icon: <Users />,
                active: !focusedId && deskView === "settings" && settingsTab === "team",
                accentColor: "#F4B04A",
                accentColor2: "#FF785A",
                badge: teamEnabled ? "共享" : undefined,
                onClick: () => showSettings("team"),
              })}
              {renderItem({
                key: "settings",
                label: "设置",
                icon: <Settings />,
                active: !focusedId && deskView === "settings" && settingsTab !== "profile" && settingsTab !== "team",
                onClick: () => showSettings("general"),
              })}
            </div>

            <div className="hh-wallet" onClick={() => navigate("membership-center")} role="button" tabIndex={0}>
              <div className="hh-wallet__top">
                <span className="hh-wallet__badge">
                  <Sparkles size={12} />
                  {tier}
                </span>
                <button
                  type="button"
                  className="hh-btn hh-btn--sm hh-btn--soft"
                  onClick={(e) => {
                    e.stopPropagation();
                    navigate("recharge-center");
                  }}
                >
                  充值
                </button>
              </div>
              <div className="hh-wallet__points">
                {points}
                <small>可用积分</small>
              </div>
            </div>
          </>
        )}
      </div>

      {flyoutNode}
      <PinnedPickerPopover open={Boolean(pinAnchor)} anchorEl={pinAnchor} onClose={() => setPinAnchor(null)} />
      {ctx.node}
    </aside>
  );
}
