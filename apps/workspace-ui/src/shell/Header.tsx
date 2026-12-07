import { useMemo, useRef } from "react";
import {
  Bell,
  BookMarked,
  Bot,
  Bug,
  CheckCheck,
  ExternalLink,
  Film,
  Headset,
  LayoutGrid,
  LogIn,
  Mail,
  Maximize2,
  Megaphone,
  MessageCircle,
  Minimize2,
  Music,
  RefreshCw,
  Settings,
  SlidersHorizontal,
  Star,
} from "lucide-react";
import { authMediaUrl, isAdmin, useConn } from "@/core/conn";
import { openDetachedTool } from "@/core/desktop";
import { clsx, fmtRelative } from "@/core/format";
import { usePrefs } from "@/core/prefs";
import { navigate } from "@/core/router";
import { useUi } from "@/core/ui-store";
import { useWindows } from "@/core/window";
import { SPACES } from "@/registry/tools";
import { Avatar, Badge, Button, EmptyState, IconButton, Menu, Popover, Tooltip } from "@/ui";
import { useChatUnread } from "@/features/chat";
import { usePetAgentStore } from "@/features/pet";
import { useNotices, useUpdaterStore } from "@/features/system";
import { useTools } from "./useTools";
import { showDesk, showSettings, useDesk } from "./deskStore";
import { togglePinnedSync } from "./PinnedPicker";
import { TeamSeatSwitcher } from "@/modules/team/TeamSeatSwitcher";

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

/* ------------------------------------------------------------------ Header（清爽面包屑 + 星标常用 + 中屏/全屏切换 + 快捷操作） */
export function Header() {
  const deskView = useDesk((s) => s.view);
  const focusedId = useWindows((s) => s.focusedId);
  const tools = useTools();
  const conn = useConn();
  const pinned = usePrefs((s) => s.pinned);
  const stageSize = usePrefs((s) => s.stageSize);
  const setStageSize = usePrefs((s) => s.setStageSize);
  const chatOpen = useUi((s) => s.chatDrawerOpen);
  const setChatOpen = useUi((s) => s.setChatDrawerOpen);
  const openLogin = useUi((s) => s.openLogin);
  const openSheet = useUi((s) => s.openSheet);
  const chat = useChatUnread();
  const petHudOpen = usePetAgentStore((s) => s.hudOpen);
  const petRealtimeOn = usePetAgentStore((s) => s.realtimeState !== "idle");
  const hasNewUpdate = useUpdaterStore((s) => Boolean(s.hasUpdate && !s.status?.isIgnored));
  const latestUpdateVersion = useUpdaterStore((s) => s.latestVersion);

  const byId = useMemo(() => new Map(tools.map((t) => [t.id, t])), [tools]);
  const isLoggedIn = Boolean(conn.token && conn.user);
  const focusedTool = focusedId ? byId.get(focusedId) : undefined;
  const activeSpace = SPACES.find((s) => s.id === (focusedTool ? focusedTool.space : deskView));
  const SpaceIcon = activeSpace?.icon;
  const ToolIcon = focusedTool?.Icon;
  const isFocusedPinned = focusedTool ? pinned.includes(focusedTool.id) : false;

  const handleOpenSpaceOverview = () => {
    if (activeSpace) {
      if (activeSpace.id === "eco") showSettings("general");
      else showDesk(activeSpace.id);
    } else {
      showDesk("home");
    }
  };

  return (
    <header className="hh-header">
      <div className="hh-header__left">
        <div className="hh-crumbs">
          {focusedTool && activeSpace ? (
            <>
              <Tooltip content={`查看「${activeSpace.name}」板块总览`} side="bottom">
                <button
                  type="button"
                  className="hh-crumbs__btn"
                  onClick={handleOpenSpaceOverview}
                >
                  {SpaceIcon && <SpaceIcon style={{ color: activeSpace.color }} />}
                  <span>{activeSpace.name}</span>
                </button>
              </Tooltip>
              <span className="hh-crumbs__sep">/</span>
              <span className="hh-crumbs__tool">
                {ToolIcon && <ToolIcon style={{ color: activeSpace.color }} />}
                <span className="hh-crumbs__title" title={focusedTool.name}>
                  {focusedTool.name}
                </span>
              </span>
            </>
          ) : focusedTool ? (
            <span className="hh-crumbs__tool">
              {ToolIcon && <ToolIcon />}
              <span className="hh-crumbs__title" title={focusedTool.name}>
                {focusedTool.name}
              </span>
            </span>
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
              <Badge tone="neutral">板块总览</Badge>
            </span>
          )}
        </div>

        {focusedTool && (
          <Tooltip content={isFocusedPinned ? "已加入我的常用（点击移除）" : "加入我的常用"} side="bottom">
            <button
              type="button"
              className={clsx("hh-crumb-star", isFocusedPinned && "hh-crumb-star--on")}
              aria-label={isFocusedPinned ? "从我的常用移除" : "加入我的常用"}
              aria-pressed={isFocusedPinned}
              onClick={() => togglePinnedSync(focusedTool.id)}
            >
              <Star size={14} fill={isFocusedPinned ? "currentColor" : "none"} />
            </button>
          </Tooltip>
        )}
      </div>

      <div className="hh-header__right">
        <div id="hh-page-actions" className="hh-page-actions" />

        {focusedTool && (
          <div className="hh-header__tool-ctrls">
            <div className="hh-stage-toggle" role="group" aria-label="屏幕显示尺寸">
              <Tooltip content="中等屏幕（展开板块子工具快切条，数据完整保留 · Alt+F）" side="bottom">
                <button
                  type="button"
                  className={clsx("hh-stage-toggle__btn", stageSize === "medium" && "hh-stage-toggle__btn--active")}
                  aria-pressed={stageSize === "medium"}
                  onClick={() => setStageSize("medium")}
                >
                  <Minimize2 size={13} />
                  <span>中屏</span>
                </button>
              </Tooltip>
              <Tooltip content="全屏放大（100% 沉浸铺满工作区，数据完整保留 · Alt+F）" side="bottom">
                <button
                  type="button"
                  className={clsx("hh-stage-toggle__btn", stageSize === "full" && "hh-stage-toggle__btn--active")}
                  aria-pressed={stageSize === "full"}
                  onClick={() => setStageSize("full")}
                >
                  <Maximize2 size={13} />
                  <span>全屏</span>
                </button>
              </Tooltip>
            </div>

            <Tooltip content={`在独立系统窗口打开「${focusedTool.name}」`} side="bottom">
              <button
                type="button"
                className="hh-detach-btn"
                onClick={() => openDetachedTool(focusedTool.id, focusedTool.name)}
              >
                <ExternalLink size={13} />
                <span>新窗口</span>
              </button>
            </Tooltip>
          </div>
        )}

        <Menu
          width={230}
          items={[
            { section: "快捷应用" },
            { label: "洛雪音乐", icon: <Music />, onSelect: () => openSheet("lx-music") },
            { label: "花花影视", icon: <Film />, onSelect: () => openSheet("film") },
            ...(conn.user?.role === "admin"
              ? [{ separator: true as const }, { label: "管理后台", icon: <Settings />, onSelect: () => showSettings("admin") }]
              : []),
            { separator: true },
            { section: "客服与支持" },
            { label: "在线客服（实时沟通）", icon: <Headset />, onSelect: () => openSheet("live-support") },
            { label: "联系我们", icon: <Mail />, onSelect: () => openSheet("contact-us") },
            { label: "反馈问题（Bug）", icon: <Bug />, onSelect: () => navigate("bug-feedback") },
            { label: "使用教程", icon: <BookMarked />, onSelect: () => navigate("usage-guide") },
            { separator: true },
            { label: "系统公告", icon: <Megaphone />, onSelect: () => openSheet("announcement") },
            {
              label: "检查更新",
              icon: <RefreshCw />,
              hint: hasNewUpdate ? (
                <Badge tone="accent">{latestUpdateVersion ? `v${latestUpdateVersion}` : "发现新版本"}</Badge>
              ) : undefined,
              onSelect: () => openSheet("check-update"),
            },
            ...(isAdmin()
              ? [
                  { separator: true } as const,
                  {
                    label: "站长总控后台",
                    icon: <SlidersHorizontal />,
                    onSelect: () => navigate("admin-settings"),
                  },
                ]
              : []),
          ]}
          trigger={
            <IconButton label={hasNewUpdate ? "快捷应用（发现新版本）" : "快捷应用"} badge={hasNewUpdate}>
              <LayoutGrid />
            </IconButton>
          }
        />
        <NotificationButton />
        <TeamSeatSwitcher />
        <button
          type="button"
          className={clsx("hh-chat-pill-btn", (petHudOpen || petRealtimeOn) && "hh-chat-pill-btn--active")}
          onClick={() => usePetAgentStore.getState().toggleHud()}
          title="召唤花花桌宠 AI 智能体与实时语音 (Ctrl+Shift+A)"
        >
          <Bot size={15} />
          <span>桌宠AI</span>
          {petRealtimeOn && <span className="hh-chat-pill-btn__dot">语音</span>}
        </button>
        <button
          type="button"
          className={clsx("hh-chat-pill-btn", chatOpen && "hh-chat-pill-btn--active")}
          onClick={() => setChatOpen(!chatOpen)}
          title="打开好友聊天 (Ctrl+J)"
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
            title="账号登录、官网一机一码注册绑定或微信扫码"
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
