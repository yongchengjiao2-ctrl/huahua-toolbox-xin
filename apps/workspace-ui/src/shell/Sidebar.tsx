import { useMemo, useState, type CSSProperties } from "react";
import {
  CreditCard,
  Gem,
  LogIn,
  PanelLeftClose,
  PanelLeftOpen,
  Search,
  Settings,
  ShieldCheck,
  Sparkles,
  Trash2,
  X,
} from "lucide-react";
import { authMediaUrl, isAdmin, useConn } from "@/core/conn";
import { clsx, fmtPoints } from "@/core/format";
import { usePrefs } from "@/core/prefs";
import { navigate } from "@/core/router";
import { useSession } from "@/core/session";
import { useUi } from "@/core/ui-store";
import { useWindows } from "@/core/window";
import { SPACES, type SpaceDef } from "@/registry/tools";
import { Avatar, HuahuaLogo, IconButton, Kbd, Tooltip, useContextMenu } from "@/ui";
import { useTools } from "./useTools";
import { openSpaceDirect, showDesk, showSettings, useDesk } from "./deskStore";

export function Sidebar() {
  const compact = usePrefs((s) => s.compactSidebar);
  const setCompact = usePrefs((s) => s.setCompactSidebar);
  const setPalette = useUi((s) => s.setPaletteOpen);
  const openLogin = useUi((s) => s.openLogin);
  const conn = useConn();
  const membership = useSession((s) => s.membership);
  const tools = useTools();
  const deskView = useDesk((s) => s.view);
  const settingsTab = useDesk((s) => s.settingsTab);
  const focusedId = useWindows((s) => s.focusedId);
  const wins = useWindows((s) => s.wins);
  const ctx = useContextMenu();

  const [hoverBrand, setHoverBrand] = useState(false);

  const byId = useMemo(() => new Map(tools.map((t) => [t.id, t])), [tools]);
  const spaceById = useMemo(() => new Map(SPACES.map((sp) => [sp.id, sp])), []);
  const openIds = useMemo(() => new Set(wins.map((w) => w.id)), [wins]);
  const orderedWins = useMemo(() => [...wins].sort((a, b) => a.openedAt - b.openedAt), [wins]);

  const totalMicros = membership?.user
    ? (membership.user.subAvailableMicros || 0) + (membership.user.topupAvailableMicros || 0)
    : 0;
  const points = membership ? fmtPoints(totalMicros, membership.scale) : "--";
  const tier = membership?.plan?.name || "免费版";
  const isLoggedIn = Boolean(conn.token && conn.user);
  const adminAccess = isAdmin();
  const userName = conn.user ? conn.user.displayName || conn.user.username : "未登录";
  const avatarSrc = conn.user?.avatarUrl ? authMediaUrl(conn.user.avatarUrl) : undefined;

  const spaces: SpaceDef[] = SPACES.filter((s) => s.inSidebar);
  const activeSpaceOfFocused = focusedId ? byId.get(focusedId)?.space : null;

  const renderItem = (opts: {
    key: string;
    label: string;
    icon: React.ReactNode;
    active: boolean;
    accentColor?: string;
    accentColor2?: string;
    hasOpenWin?: boolean;
    onClick: () => void;
    onContextMenu?: (e: React.MouseEvent) => void;
  }) => {
    const style = opts.accentColor
      ? ({
          ["--item-c1" as any]: opts.accentColor,
          ["--item-c2" as any]: opts.accentColor2 || opts.accentColor,
        } as CSSProperties)
      : undefined;
    const btn = (
      <button
        key={opts.key}
        type="button"
        style={style}
        className={clsx("hh-cat-nav", opts.active && "hh-cat-nav--active", opts.accentColor && "hh-cat-nav--tinted")}
        onClick={opts.onClick}
        onContextMenu={opts.onContextMenu}
        aria-label={opts.label}
        aria-current={opts.active ? "page" : undefined}
      >
        <span className="hh-cat-nav__icon">{opts.icon}</span>
        {!compact && <span className="hh-cat-nav__label">{opts.label}</span>}
        {!compact && opts.hasOpenWin ? <span className="hh-cat-nav__dot" /> : null}
      </button>
    );
    return compact ? (
      <Tooltip key={opts.key} content={opts.label} side="right">
        {btn}
      </Tooltip>
    ) : (
      btn
    );
  };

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
            <button type="button" className="hh-brand-logo-btn" aria-label="回到数据总览" onClick={() => showDesk("home")}>
              <HuahuaLogo size={34} />
            </button>
          )
        ) : (
          <>
            <button type="button" className="hh-brand-logo-btn" aria-label="回到数据总览" onClick={() => showDesk("home")}>
              <HuahuaLogo size={34} />
            </button>
            <div className="hh-sidebar__brand-text" onClick={() => showDesk("home")} style={{ cursor: "pointer" }}>
              <span className="hh-sidebar__brand-name">花花漫剧</span>
            </div>
            <IconButton label="收起侧栏 (Ctrl+B)" size="sm" onClick={() => setCompact(true)}>
              <PanelLeftClose />
            </IconButton>
          </>
        )}
      </div>

      {compact ? (
        <div style={{ padding: "4px 10px 6px" }}>
          <Tooltip content="搜索工具 (Ctrl+K)" side="right">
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
          <span className="hh-grow">搜索工具…</span>
          <Kbd>Ctrl</Kbd>
          <Kbd>K</Kbd>
        </button>
      )}

      <nav className="hh-sidebar__scroll">
        {spaces.map((sp) => {
          const Icon = sp.icon;
          const spTools = tools.filter((t) => t.space === sp.id);
          const hasOpen = spTools.some((t) => openIds.has(t.id));
          const isCurrent =
            sp.id === "data"
              ? (!focusedId && (deskView === "home" || deskView === "data")) || activeSpaceOfFocused === "data"
              : (!focusedId && deskView === sp.id) || activeSpaceOfFocused === sp.id;
          return renderItem({
            key: sp.id,
            label: sp.name,
            icon: <Icon />,
            active: isCurrent,
            accentColor: sp.color,
            accentColor2: sp.color2,
            hasOpenWin: hasOpen,
            onClick: () => openSpaceDirect(sp.id),
          });
        })}

        {orderedWins.length > 0 && (
          <>
            <div className="hh-compact-sep" />
            <section
              className={clsx("hh-running-rail", compact && "hh-running-rail--compact")}
              aria-label="后台运行中"
            >
              {!compact && (
                <div className="hh-running-rail__head">
                  <span className="hh-running-rail__title">
                    <span className="hh-running-rail__pulse" />
                    已开启
                    <span className="hh-running-rail__count">{orderedWins.length}</span>
                  </span>
                  <button
                    type="button"
                    className="hh-running-rail__clear"
                    onClick={() => useWindows.getState().closeAll()}
                  >
                    清空
                  </button>
                </div>
              )}

              <div className={clsx("hh-running-grid", compact && "hh-running-grid--compact")}>
                {orderedWins.map((w) => {
                  const t = byId.get(w.id);
                  if (!t) return null;
                  const Icon = t.Icon;
                  const sp = spaceById.get(t.space);
                  const isActive = focusedId === w.id && w.mode !== "min";
                  const tileStyle = {
                    ["--run-c1" as any]: sp?.color || "#F4B04A",
                    ["--run-c2" as any]: sp?.color2 || "#FF785A",
                  } as CSSProperties;

                  return (
                    <Tooltip key={w.id} content={t.short} side="right">
                      <div
                        className={clsx("hh-running-tile", isActive && "hh-running-tile--active")}
                        style={tileStyle}
                        onContextMenu={(e) =>
                          ctx.open(e, [
                            { label: `切换到「${t.short}」`, icon: <Icon />, onSelect: () => useWindows.getState().focus(w.id) },
                            { label: `关闭「${t.short}」`, icon: <X />, onSelect: () => useWindows.getState().close(w.id) },
                            { label: "关闭全部", icon: <Trash2 />, danger: true, onSelect: () => useWindows.getState().closeAll() },
                          ])
                        }
                      >
                        <button
                          type="button"
                          className="hh-running-tile__btn"
                          aria-label={t.short}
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
                <button type="button" className="hh-sidebar-login-icon" onClick={() => openLogin()} aria-label="账号登录">
                  <LogIn size={17} />
                </button>
              </Tooltip>
            ) : (
              <Tooltip content={`${userName}`} side="right">
                <button type="button" className="hh-sidebar-avatar-compact" onClick={() => showSettings("profile")} aria-label="个人资料">
                  <Avatar name={userName} src={avatarSrc} size={32} />
                </button>
              </Tooltip>
            )}
            <Tooltip content={`充值会员 (${points})`} side="right">
              <button type="button" className="hh-cat-nav" onClick={() => navigate("recharge-center")} aria-label="充值会员">
                <span className="hh-cat-nav__icon">
                  <Gem />
                </span>
              </button>
            </Tooltip>
            {renderItem({
              key: "settings",
              label: "个人设置",
              icon: <Settings />,
              active: !focusedId && deskView === "settings" && settingsTab !== "admin" && settingsTab !== "profile",
              onClick: () => showSettings("general"),
            })}
            {adminAccess &&
              renderItem({
                key: "admin",
                label: "站长后台",
                icon: <ShieldCheck />,
                active: !focusedId && deskView === "settings" && settingsTab === "admin",
                accentColor: "#F4B04A",
                onClick: () => showSettings("admin"),
              })}
          </div>
        ) : (
          <>
            {!isLoggedIn ? (
              <button type="button" className="hh-sidebar-login-btn" onClick={() => openLogin()}>
                <LogIn size={15} />
                <span>账号密码登录</span>
              </button>
            ) : (
              <button
                type="button"
                className={clsx(
                  "hh-sidebar-profile",
                  !focusedId && deskView === "settings" && settingsTab === "profile" && "hh-sidebar-profile--active"
                )}
                onClick={() => showSettings("profile")}
              >
                <Avatar name={userName} src={avatarSrc} size={30} />
                <span className="hh-sidebar-profile__meta">
                  <span className="hh-sidebar-profile__name hh-ellipsis">{userName}</span>
                  <span className="hh-sidebar-profile__sub hh-ellipsis">@{conn.user?.username || ""}</span>
                </span>
              </button>
            )}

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
                  <CreditCard size={12} />
                  充值
                </button>
              </div>
              <div className="hh-wallet__points">
                {points}
                <small>积分</small>
              </div>
            </div>

            <div style={{ display: "flex", flexDirection: "column", gap: 2, marginTop: 6 }}>
              {renderItem({
                key: "settings",
                label: "个人设置",
                icon: <Settings />,
                active: !focusedId && deskView === "settings" && settingsTab !== "admin" && settingsTab !== "profile",
                onClick: () => showSettings("general"),
              })}
              {adminAccess &&
                renderItem({
                  key: "admin",
                  label: "站长后台",
                  icon: <ShieldCheck />,
                  active: !focusedId && deskView === "settings" && settingsTab === "admin",
                  accentColor: "#F4B04A",
                  onClick: () => showSettings("admin"),
                })}
            </div>
          </>
        )}
      </div>

      {ctx.node}
    </aside>
  );
}
