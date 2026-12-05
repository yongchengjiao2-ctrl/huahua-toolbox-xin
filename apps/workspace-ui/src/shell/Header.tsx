import { useRef } from "react";
import {
  Bell,
  BookMarked,
  Bug,
  CheckCheck,
  Columns2,
  Film,
  Layers,
  LayoutGrid,
  LogIn,
  Megaphone,
  MessageCircle,
  Music,
  RefreshCw,
  Settings,
  X,
} from "lucide-react";
import { authMediaUrl, useConn } from "@/core/conn";
import { clsx, fmtRelative } from "@/core/format";
import { navigate } from "@/core/router";
import { useUi } from "@/core/ui-store";
import { useWindows } from "@/core/window";
import { SPACES } from "@/registry/tools";
import { Avatar, Button, EmptyState, IconButton, Menu, Popover, Tooltip } from "@/ui";
import { useChatUnread } from "@/features/chat";
import { useNotices } from "@/features/system";
import { useTools } from "./useTools";
import { showDesk, showSettings, useDesk } from "./deskStore";

/* ------------------------------------------------------------------ Avatar button (直达个人设置) */
function AccountButton() {
  const conn = useConn();
  const user = conn.user;
  const name = user ? user.displayName || user.username : "个人设置";
  const src = user?.avatarUrl ? authMediaUrl(user.avatarUrl) : undefined;
  return (
    <Tooltip content={`${name} · 点击直达个人资料设置`} side="bottom">
      <button
        type="button"
        className="hh-avatar-btn"
        aria-label="个人资料设置"
        onClick={() => showSettings("profile")}
      >
        <span style={{ pointerEvents: "none", display: "contents" }}>
          <Avatar name={name} size={28} src={src} />
        </span>
      </button>
    </Tooltip>
  );
}

/* ------------------------------------------------------------------ Notification center */
function NotificationButton() {
  const { items, unreadCount, markAllRead } = useNotices();
  const ref = useRef<HTMLButtonElement>(null);
  const open = useUi((s) => s.notifyOpen);
  const setOpen = useUi((s) => s.setNotifyOpen);
  return (
    <>
      <IconButton ref={ref} label="通知中心" badge={unreadCount} active={open} onClick={() => setOpen(!open)}>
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
              <EmptyState compact cat title="暂时没有新通知" description="系统公告、Bug 回执与 @ 提醒会汇总在这里" />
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

/* ------------------------------------------------------------------ Header */
export function Header() {
  const deskView = useDesk((s) => s.view);
  const wins = useWindows((s) => s.wins);
  const focusedId = useWindows((s) => s.focusedId);
  const tools = useTools();
  const conn = useConn();
  const chatOpen = useUi((s) => s.chatDrawerOpen);
  const setChatOpen = useUi((s) => s.setChatDrawerOpen);
  const openLogin = useUi((s) => s.openLogin);
  const openSheet = useUi((s) => s.openSheet);
  const chat = useChatUnread();

  const isLoggedIn = Boolean(conn.token && conn.user);
  const focusedTool = focusedId ? tools.find((t) => t.id === focusedId) : undefined;
  const activeSpace = SPACES.find((s) => s.id === (focusedTool ? focusedTool.space : deskView));
  const SpaceIcon = activeSpace?.icon;

  // 平铺当前未最小化的窗口：保证严格适配桌面宽高，不溢出
  const tileVisible = () => {
    const st = useWindows.getState();
    const vis = st.wins.filter((w) => w.mode !== "min");
    if (vis.length === 0) return;
    const { width, height } = st.desk;
    const gap = 10;
    const usableH = Math.max(320, height - 60);
    const canTwoCols = width >= 860 && vis.length > 1;
    const cols = canTwoCols ? 2 : 1;
    const rows = Math.ceil(vis.length / cols);
    const cellW = Math.max(360, Math.floor((width - gap * (cols + 1)) / cols));
    const cellH = Math.max(260, Math.floor((usableH - gap * (rows + 1)) / rows));
    vis.forEach((w, i) => {
      const col = i % cols;
      const row = Math.floor(i / cols);
      st.setRect(w.id, { x: gap + col * (cellW + gap), y: gap + row * (cellH + gap), w: cellW, h: cellH });
    });
    useWindows.setState((s) => ({
      wins: s.wins.map((w) => (w.mode === "max" ? { ...w, mode: "normal", prevMode: "normal" } : w)),
    }));
  };

  return (
    <header className="hh-header">
      <div className="hh-crumbs">
        {focusedTool && activeSpace ? (
          <>
            <button
              className="hh-crumbs__btn"
              onClick={() => (activeSpace.id === "eco" ? showSettings("general") : showDesk(activeSpace.id))}
              title={`回到「${activeSpace.name}」`}
            >
              {SpaceIcon && <SpaceIcon style={{ color: activeSpace.color }} />}
              {activeSpace.name}
            </button>
            <span className="hh-crumbs__sep">/</span>
            <span className="hh-crumbs__title">{focusedTool.name}</span>
          </>
        ) : deskView === "home" ? (
          <span className="hh-crumbs__title">首页桌面</span>
        ) : deskView === "settings" ? (
          <span className="hh-crumbs__space">
            <Settings />
            <span className="hh-crumbs__title">设置</span>
          </span>
        ) : (
          <span className="hh-crumbs__space">
            {SpaceIcon && <SpaceIcon style={{ color: activeSpace?.color }} />}
            <span className="hh-crumbs__title">{activeSpace?.name}</span>
          </span>
        )}
      </div>

      {wins.length > 0 && (
        <Menu
          align="start"
          width={230}
          items={[
            { section: `窗口管理（${wins.length}）` },
            {
              label: "平铺可见窗口",
              icon: <Columns2 />,
              onSelect: tileVisible,
              disabled: wins.filter((w) => w.mode !== "min").length === 0,
            },
            { label: "全部最小化（显示桌面）", icon: <LayoutGrid />, onSelect: () => useWindows.getState().minimizeAll() },
            { separator: true },
            { label: "关闭全部窗口", icon: <X />, danger: true, onSelect: () => useWindows.getState().closeAll() },
          ]}
          trigger={
            <button className="hh-win-pill" aria-label="窗口管理">
              <Layers size={13} />
              <span>{wins.length} 个窗口</span>
            </button>
          }
        />
      )}

      <div className="hh-header__spacer" />

      <div className="hh-header__right">
        <Menu
          width={220}
          items={[
            { section: "快捷应用" },
            { label: "洛雪音乐", icon: <Music />, onSelect: () => openSheet("lx-music") },
            { label: "花花影视", icon: <Film />, onSelect: () => openSheet("film") },
            { separator: true },
            { label: "系统公告", icon: <Megaphone />, onSelect: () => openSheet("announcement") },
            { label: "检查更新", icon: <RefreshCw />, onSelect: () => openSheet("check-update") },
            { label: "使用教程", icon: <BookMarked />, onSelect: () => navigate("usage-guide") },
            { label: "反馈问题", icon: <Bug />, onSelect: () => navigate("bug-feedback") },
          ]}
          trigger={
            <IconButton label="快捷应用">
              <LayoutGrid />
            </IconButton>
          }
        />
        <NotificationButton />
        <button
          className={clsx("hh-chat-pill-btn", chatOpen && "hh-chat-pill-btn--active")}
          onClick={() => setChatOpen(!chatOpen)}
          title="快捷打开好友聊天抽屉 (Ctrl+J)"
        >
          <MessageCircle size={15} />
          <span>聊天</span>
          {chat.unread > 0 && <span className="hh-chat-pill-btn__dot">{chat.unread > 99 ? "99+" : chat.unread}</span>}
        </button>
        {!isLoggedIn && (
          <button
            type="button"
            className="hh-login-pill-btn"
            onClick={() => openLogin()}
            title="账号密码、免费注册、短信验证码或微信扫码登录"
          >
            <LogIn size={14} />
            <span>登录 / 注册</span>
          </button>
        )}
        <AccountButton />
      </div>
    </header>
  );
}
