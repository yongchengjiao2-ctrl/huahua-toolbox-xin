import { useMemo, useState, type CSSProperties } from "react";
import {
  Gem,
  House,
  LogIn,
  MessageCircle,
  PanelLeftClose,
  PanelLeftOpen,
  Search,
  Settings,
  Sparkles,
} from "lucide-react";
import { authMediaUrl, useConn } from "@/core/conn";
import { clsx, fmtPoints } from "@/core/format";
import { usePrefs } from "@/core/prefs";
import { navigate } from "@/core/router";
import { useSession } from "@/core/session";
import { useUi } from "@/core/ui-store";
import { useWindows } from "@/core/window";
import { SPACES, type SpaceDef } from "@/registry/tools";
import { Avatar, HuahuaLogo, IconButton, Kbd, Tooltip } from "@/ui";
import { useChatUnread } from "@/features/chat";
import { useTools } from "./useTools";
import { showDesk, showSettings, useDesk } from "./deskStore";

export function Sidebar() {
  const compact = usePrefs((s) => s.compactSidebar);
  const setCompact = usePrefs((s) => s.setCompactSidebar);
  const setPalette = useUi((s) => s.setPaletteOpen);
  const openLogin = useUi((s) => s.openLogin);
  const conn = useConn();
  const membership = useSession((s) => s.membership);
  const tools = useTools();
  const chat = useChatUnread();
  const deskView = useDesk((s) => s.view);
  const settingsTab = useDesk((s) => s.settingsTab);
  const focusedId = useWindows((s) => s.focusedId);
  const wins = useWindows((s) => s.wins);
  const openIds = useMemo(() => new Set(wins.map((w) => w.id)), [wins]);
  const [hoverBrand, setHoverBrand] = useState(false);

  const totalMicros = membership?.user
    ? (membership.user.subAvailableMicros || 0) + (membership.user.topupAvailableMicros || 0)
    : 0;
  const points = membership ? fmtPoints(totalMicros, membership.scale) : "--";
  const tier = membership?.plan?.name || "免费体验版";
  const isLoggedIn = Boolean(conn.token && conn.user);
  const userName = conn.user ? conn.user.displayName || conn.user.username : "本机创作者";
  const avatarSrc = conn.user?.avatarUrl ? authMediaUrl(conn.user.avatarUrl) : undefined;

  // 只展示 4 大创作分类（以及动态新增时的 more）；生态与管理已升级为底部「设置」
  const spaces: SpaceDef[] = SPACES.filter(
    (s) => s.inSidebar && (s.id !== "more" || tools.some((t) => t.space === "more"))
  );
  const activeSpaceOfFocused = focusedId && focusedId !== "team-chat" ? tools.find((t) => t.id === focusedId)?.space : null;
  const chatActive = focusedId === "team-chat";
  const chatBadge = chat.unread > 0 ? (chat.hasMention ? "@" : chat.unread > 99 ? "99+" : chat.unread) : undefined;

  const renderItem = (opts: {
    key: string;
    label: string;
    icon: React.ReactNode;
    active: boolean;
    accentColor?: string;
    accentColor2?: string;
    hasOpenWin?: boolean;
    badge?: number | string;
    badgeDanger?: boolean;
    count?: number;
    onClick: () => void;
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
        style={style}
        className={clsx("hh-cat-nav", opts.active && "hh-cat-nav--active", opts.accentColor && "hh-cat-nav--tinted")}
        onClick={opts.onClick}
        aria-label={opts.label}
        aria-current={opts.active ? "page" : undefined}
      >
        <span className="hh-cat-nav__icon">{opts.icon}</span>
        {!compact && <span className="hh-cat-nav__label">{opts.label}</span>}
        {opts.badge ? (
          <span className={clsx("hh-nav-item__badge", opts.badgeDanger && "hh-nav-item__badge--danger")}>{opts.badge}</span>
        ) : !compact && opts.hasOpenWin ? (
          <span className="hh-cat-nav__dot" title="该分类下有打开的窗口" />
        ) : !compact && opts.count !== undefined ? (
          <span className="hh-cat-nav__count">{opts.count}</span>
        ) : null}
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
            <button className="hh-brand-logo-btn" aria-label="回到首页" onClick={() => showDesk("home")}>
              <HuahuaLogo size={36} />
            </button>
          )
        ) : (
          <>
            <button className="hh-brand-logo-btn" aria-label="回到首页" onClick={() => showDesk("home")}>
              <HuahuaLogo size={36} />
            </button>
            <div className="hh-sidebar__brand-text" onClick={() => showDesk("home")} style={{ cursor: "pointer" }}>
              <span className="hh-sidebar__brand-name">花花工具箱</span>
              <span className="hh-sidebar__brand-sub">金渐层花花 · 创作工作台</span>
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
            <button className="hh-cat-nav" onClick={() => setPalette(true)} aria-label="搜索工具">
              <span className="hh-cat-nav__icon">
                <Search />
              </span>
            </button>
          </Tooltip>
        </div>
      ) : (
        <button className="hh-sidebar__search" onClick={() => setPalette(true)}>
          <Search />
          <span className="hh-grow">搜索全部工具…</span>
          <Kbd>Ctrl</Kbd>
          <Kbd>K</Kbd>
        </button>
      )}

      <nav className="hh-sidebar__scroll">
        {renderItem({
          key: "home",
          label: "首页桌面",
          icon: <House />,
          active: !focusedId && deskView === "home",
          accentColor: "#F4B04A",
          accentColor2: "#FF785A",
          onClick: () => showDesk("home"),
        })}
        {renderItem({
          key: "team-chat",
          label: "好友聊天",
          icon: <MessageCircle />,
          active: chatActive,
          accentColor: "#2BA245",
          accentColor2: "#3EC98A",
          hasOpenWin: openIds.has("team-chat") && !chatActive,
          badge: chatBadge,
          badgeDanger: chat.hasMention || Boolean(chat.unread),
          onClick: () => navigate("team-chat"),
        })}

        {!compact && <div className="hh-sidebar__section-label">创作分类</div>}
        {compact && <div className="hh-compact-sep" />}

        {spaces.map((sp) => {
          const Icon = sp.icon;
          const spTools = tools.filter((t) => t.space === sp.id && t.id !== "team-chat");
          const hasOpen = spTools.some((t) => openIds.has(t.id));
          const isCurrent = (!focusedId && deskView === sp.id) || activeSpaceOfFocused === sp.id;
          return renderItem({
            key: sp.id,
            label: sp.name,
            icon: <Icon />,
            active: isCurrent,
            accentColor: sp.color,
            accentColor2: sp.color2,
            hasOpenWin: hasOpen,
            count: spTools.length,
            onClick: () => showDesk(sp.id),
          });
        })}
      </nav>

      <div className="hh-sidebar__foot">
        {/* 未登录时提供醒目的「登录 / 注册」入口；已登录展示点击直达「个人资料」的头像卡 */}
        {compact ? (
          <div className="hh-sidebar__foot-compact">
            {!isLoggedIn ? (
              <Tooltip content="登录 / 免费注册" side="right">
                <button
                  type="button"
                  className="hh-sidebar-login-icon"
                  onClick={() => openLogin()}
                  aria-label="登录 / 注册"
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
              key: "settings",
              label: "设置",
              icon: <Settings />,
              active: !focusedId && deskView === "settings" && settingsTab !== "profile",
              onClick: () => showSettings("general"),
            })}
            <Tooltip content={`${tier} · ${points} 积分`} side="right">
              <button className="hh-cat-nav" onClick={() => navigate("membership-center")} aria-label="会员与积分">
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

            <div style={{ marginBottom: 8 }}>
              {renderItem({
                key: "settings",
                label: "设置",
                icon: <Settings />,
                active: !focusedId && deskView === "settings" && settingsTab !== "profile",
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
    </aside>
  );
}
