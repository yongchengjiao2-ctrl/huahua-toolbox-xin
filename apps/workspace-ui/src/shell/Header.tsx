import { useMemo, useRef, type CSSProperties } from "react";
import {
  Bell,
  BookMarked,
  Bug,
  CheckCheck,
  ChevronDown,
  Film,
  LayoutGrid,
  LogIn,
  Megaphone,
  MessageCircle,
  Music,
  RefreshCw,
  Settings,
  Wrench,
} from "lucide-react";
import { authMediaUrl, useConn } from "@/core/conn";
import { clsx, fmtRelative } from "@/core/format";
import { navigate } from "@/core/router";
import { useUi } from "@/core/ui-store";
import { useWindows } from "@/core/window";
import { SPACES, type SpaceId } from "@/registry/tools";
import { Avatar, Badge, Button, EmptyState, IconButton, Menu, Popover, Tooltip } from "@/ui";
import { useChatUnread } from "@/features/chat";
import { useNotices, useUpdaterStore } from "@/features/system";
import { useTools } from "./useTools";
import { showDesk, showSettings, useDesk } from "./deskStore";

function AccountButton() {
  const conn = useConn();
  const user = conn.user;
  const name = user ? user.displayName || user.username : "个人资料";
  const src = user?.avatarUrl ? authMediaUrl(user.avatarUrl) : undefined;
  return (
    <Tooltip content={name} side="bottom">
      <button type="button" className="hh-avatar-btn" aria-label="个人资料" onClick={() => showSettings("profile")}>
        <span style={{ pointerEvents: "none", display: "contents" }}>
          <Avatar name={name} size={28} src={src} />
        </span>
      </button>
    </Tooltip>
  );
}

function NotificationButton() {
  const { items, unreadCount, markAllRead } = useNotices();
  const ref = useRef<HTMLButtonElement>(null);
  const open = useUi((s) => s.notifyOpen);
  const setOpen = useUi((s) => s.setNotifyOpen);
  return (
    <>
      <IconButton ref={ref} label="通知" badge={unreadCount} active={open} onClick={() => setOpen(!open)}>
        <Bell />
      </IconButton>
      <Popover open={open} anchorEl={ref.current} onClose={() => setOpen(false)} align="end">
        <div className="hh-notify">
          <div className="hh-notify__head">
            <strong>通知</strong>
            <Button size="sm" variant="ghost" icon={<CheckCheck />} onClick={markAllRead} disabled={!unreadCount}>
              全部已读
            </Button>
          </div>
          <div className="hh-notify__list">
            {items.length === 0 ? (
              <EmptyState compact cat title="暂无新通知" />
            ) : (
              items.map((n) => (
                <div
                  key={n.id}
                  className={clsx("hh-notify__item", n.unread && "hh-notify__item--unread")}
                  onClick={() => {
                    setOpen(false);
                    n.onOpen?.();
                  }}
                >
                  <div className="hh-notify__icon">
                    {n.kind === "announcement" ? (
                      <Megaphone />
                    ) : n.kind === "bug" ? (
                      <Bug />
                    ) : n.kind === "chat" ? (
                      <MessageCircle />
                    ) : (
                      <Bell />
                    )}
                  </div>
                  <div style={{ minWidth: 0, flex: 1 }}>
                    <div className="hh-notify__title">{n.title}</div>
                    {n.body && <div className="hh-notify__body">{n.body}</div>}
                    {n.time && <div className="hh-notify__time">{fmtRelative(n.time)}</div>}
                  </div>
                </div>
              ))
            )}
          </div>
        </div>
      </Popover>
    </>
  );
}

export function Header() {
  const deskView = useDesk((s) => s.view);
  const settingsTab = useDesk((s) => s.settingsTab);
  const focusedId = useWindows((s) => s.focusedId);
  const tools = useTools();
  const conn = useConn();
  const chatOpen = useUi((s) => s.chatDrawerOpen);
  const setChatOpen = useUi((s) => s.setChatDrawerOpen);
  const openLogin = useUi((s) => s.openLogin);
  const openSheet = useUi((s) => s.openSheet);
  const chat = useChatUnread();
  const hasNewUpdate = useUpdaterStore((s) => Boolean(s.hasUpdate && !s.status?.isIgnored));
  const latestUpdateVersion = useUpdaterStore((s) => s.latestVersion);

  const byId = useMemo(() => new Map(tools.map((t) => [t.id, t])), [tools]);
  const isLoggedIn = Boolean(conn.token && conn.user);
  const focusedTool = focusedId ? byId.get(focusedId) : undefined;

  // 当前板块判定：聚焦工具所属板块 > 桌面当前视图板块
  const resolvedSpaceId: SpaceId | "settings" = useMemo(() => {
    if (focusedTool) return focusedTool.space;
    if (deskView === "settings") return "settings";
    if (deskView === "home") return "data";
    return deskView;
  }, [focusedTool, deskView]);

  const activeSpace = SPACES.find((s) => s.id === resolvedSpaceId);
  const SpaceIcon = activeSpace?.icon;

  // 当前板块顶部单行胶囊列表（2~4 字短词直切，批处理收入折叠菜单）
  const spaceTools = useMemo(() => {
    if (resolvedSpaceId === "settings") return [];
    return tools.filter((t) => t.space === resolvedSpaceId);
  }, [tools, resolvedSpaceId]);

  const mainPills = useMemo(() => spaceTools.filter((t) => !t.batchGroup), [spaceTools]);
  const batchPills = useMemo(() => spaceTools.filter((t) => t.batchGroup), [spaceTools]);
  const activeBatchTool = focusedTool && focusedTool.batchGroup ? focusedTool : null;

  const pillStyle = activeSpace
    ? ({
        ["--ht-c1" as any]: activeSpace.color,
        ["--ht-c2" as any]: activeSpace.color2,
      } as CSSProperties)
    : undefined;

  return (
    <header className="hh-header">
      <div className="hh-header__left">
        {resolvedSpaceId === "settings" ? (
          <div className="hh-crumbs__space">
            <Settings size={15} />
            <span className="hh-crumbs__title">{settingsTab === "admin" ? "站长后台" : settingsTab === "profile" ? "个人资料" : "系统设置"}</span>
          </div>
        ) : (
          <>
            {activeSpace && (
              <div className="hh-header__space-badge" style={pillStyle}>
                {SpaceIcon && <SpaceIcon size={14} />}
                <span>{activeSpace.name}</span>
              </div>
            )}

            {mainPills.length > 0 && (
              <nav className="hh-header-tabs" style={pillStyle} aria-label="子功能切换">
                {mainPills.map((t) => {
                  const isActive =
                    t.id === "home"
                      ? !focusedId && (deskView === "home" || deskView === "data")
                      : focusedId === t.id;
                  return (
                    <button
                      key={t.id}
                      type="button"
                      className={clsx("hh-header-pill", isActive && "hh-header-pill--active")}
                      onClick={() => (t.id === "home" ? showDesk("home") : navigate(t.id))}
                    >
                      {t.short}
                    </button>
                  );
                })}

                {batchPills.length > 0 && (
                  <Menu
                    width={176}
                    items={batchPills.map((bt) => {
                      const BIcon = bt.Icon;
                      return {
                        label: bt.short,
                        icon: <BIcon />,
                        onSelect: () => navigate(bt.id),
                      };
                    })}
                    trigger={
                      <button
                        type="button"
                        className={clsx("hh-header-pill", activeBatchTool && "hh-header-pill--active")}
                      >
                        <Wrench size={12} />
                        <span>{activeBatchTool ? activeBatchTool.short : "批处理"}</span>
                        <ChevronDown size={12} />
                      </button>
                    }
                  />
                )}
              </nav>
            )}
          </>
        )}
      </div>

      <div className="hh-header__right">
        <div id="hh-page-actions" className="hh-page-actions" />

        <Menu
          width={200}
          items={[
            { label: "洛雪音乐", icon: <Music />, onSelect: () => openSheet("lx-music") },
            { label: "花花影视", icon: <Film />, onSelect: () => openSheet("film") },
            { separator: true },
            { label: "系统公告", icon: <Megaphone />, onSelect: () => openSheet("announcement") },
            {
              label: "检查更新",
              icon: <RefreshCw />,
              hint: hasNewUpdate ? <Badge tone="accent">{latestUpdateVersion ? `v${latestUpdateVersion}` : "新版本"}</Badge> : undefined,
              onSelect: () => openSheet("check-update"),
            },
            { label: "使用帮助", icon: <BookMarked />, onSelect: () => navigate("usage-guide") },
            { label: "问题反馈", icon: <Bug />, onSelect: () => navigate("bug-feedback") },
          ]}
          trigger={
            <IconButton label="更多应用" badge={hasNewUpdate}>
              <LayoutGrid />
            </IconButton>
          }
        />
        <NotificationButton />
        <button
          type="button"
          className={clsx("hh-chat-pill-btn", chatOpen && "hh-chat-pill-btn--active")}
          onClick={() => setChatOpen(!chatOpen)}
          title="聊天 (Ctrl+J)"
        >
          <MessageCircle size={15} />
          <span>聊天</span>
          {chat.unread > 0 && <span className="hh-chat-pill-btn__dot">{chat.unread > 99 ? "99+" : chat.unread}</span>}
        </button>
        {!isLoggedIn && (
          <button type="button" className="hh-login-pill-btn" onClick={() => openLogin()}>
            <LogIn size={14} />
            <span>登录</span>
          </button>
        )}
        <AccountButton />
      </div>
    </header>
  );
}
