import { Pin, BellOff, LogOut } from "lucide-react";
import { confirm } from "@/ui";
import { changeLobby, chatFlag, toggleChatFlag } from "./store";
import { useEffect, useRef, useState } from "react";
import {
  MessageCircle,
  MoreHorizontal,
  PanelLeft,
  Search,
  UploadCloud,
  UserPlus,
  Users,
  WifiOff,
  X,
} from "lucide-react";
import { CLOUD_SESSION_EVENT, chatLoginReason, chatMediaUrl, chatNeedsCloudLogin, chatUser, useConn } from "@/core/conn";
import { clsx } from "@/core/format";
import { Avatar, Badge, IconButton, Tooltip } from "@/ui";
import { ChannelSidebar } from "./ChannelSidebar";
import { Composer } from "./Composer";
import { DiceStageBanner } from "./DiceSvg";
import { MembersSidebar } from "./MembersSidebar";
import { MessageStream } from "./MessageStream";
import { useChatStore } from "./store";
import type { ChatPaneTab, SurfaceKind } from "./types";
import { isDirectChannel } from "./utils";
import "./chat.css";
import "./messenger.css";

/** 桌面端没有官网登录时（老版本沿用的登录、离线登录），聊天只显示连接失败原因，不再读本机旧数据。 */
function useChatNeedsCloudLogin(): boolean {
  useConn((s) => s.token);
  useConn((s) => s.mode);
  const [, bump] = useState(0);
  useEffect(() => {
    const refresh = () => bump((n) => n + 1);
    window.addEventListener(CLOUD_SESSION_EVENT, refresh);
    window.addEventListener("storage", refresh);
    return () => {
      window.removeEventListener(CLOUD_SESSION_EVENT, refresh);
      window.removeEventListener("storage", refresh);
    };
  }, []);
  return chatNeedsCloudLogin();
}

export function ChatWorkspace({ surface }: { surface: SurfaceKind }) {
  const needsLogin = useChatNeedsCloudLogin();
  if (needsLogin) return <div className="hh-chat-login-gate" role="status"><p>{chatLoginReason()}</p></div>;
  return <ChatWorkspaceInner surface={surface} />;
}

/** 微信 PC 端经典排版：最左功能图标条 + 中间会话/通讯录列 + 右侧消息舞台与底部输入区 + 按需滑出群详情栏 */
function ChatWorkspaceInner({ surface }: { surface: SurfaceKind }) {
  const serverLobby = useChatStore(s => s.lobbyMembership);
  const channels = useChatStore((s) => s.channels);
  const contacts = useChatStore((s) => s.contacts);
  const selfProfile = useChatStore((s) => s.selfProfile);
  const activeChannelId = useChatStore((s) => s.activeChannelId);
  const unreadTotal = useChatStore((s) => s.unread);
  const pendingReqCount = useChatStore((s) => s.incomingRequests.filter((r) => r.status === "pending").length);
  const messagesLoaded = useChatStore((s) => Object.prototype.hasOwnProperty.call(s.messagesByChannel, s.activeChannelId));
  const bootstrapped = useChatStore((s) => s.bootstrapped);
  const wsStatus = useChatStore((s) => s.wsStatus);
  const channelQuery = useChatStore((s) => s.channelQuery);
  const diceStage = useChatStore((s) => s.diceStage);
  const membersOpen = useChatStore((s) => s.membersOpen);
  const connUserLocal = useConn((s) => s.user);
  const connUser = chatUser() || connUserLocal;

  const connectRealtime = useChatStore((s) => s.connectRealtime);
  const bootstrap = useChatStore((s) => s.bootstrap);
  const loadChannelMessages = useChatStore((s) => s.loadChannelMessages);
  const setChannelQuery = useChatStore((s) => s.setChannelQuery);
  const markActiveChannelReadIfVisible = useChatStore((s) => s.markActiveChannelReadIfVisible);
  const stageAttachment = useChatStore((s) => s.stageAttachment);
  const setMembersOpen = useChatStore((s) => s.setMembersOpen);
  const openDialog = useChatStore((s) => s.openDialog);

  const shellRef = useRef<HTMLDivElement | null>(null);
  const [paneTab, setPaneTab] = useState<ChatPaneTab>("chats");
  const [narrowNav, setNarrowNav] = useState(false);
  const [navDrawerOpen, setNavDrawerOpen] = useState(false);
  const [searchOpen, setSearchOpen] = useState(false);
  const [inChSearch, setInChSearch] = useState(channelQuery);
  const [dragOver, setDragOver] = useState(false);
  const dragDepthRef = useRef(0);

  useEffect(() => {
    setInChSearch(channelQuery);
  }, [channelQuery, activeChannelId]);

  useEffect(() => {
    connectRealtime();
    const run = async () => {
      if (!bootstrapped) await bootstrap();
      if (!messagesLoaded && useChatStore.getState().activeChannelId) {
        await loadChannelMessages(useChatStore.getState().activeChannelId);
      }
      markActiveChannelReadIfVisible();
    };
    void run();
    // 微信风格默认收起右侧群详情栏，点右上角 "..." 按需滑出
    setMembersOpen(false);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    const el = shellRef.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    const update = (w: number) => {
      if (w <= 0) return;
      const isNarrow = w < 580;
      setNarrowNav(isNarrow);
      if (!isNarrow) setNavDrawerOpen(false);
    };
    update(el.clientWidth);
    const ro = new ResizeObserver((entries) => {
      update(entries[0]?.contentRect.width || el.clientWidth);
    });
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const activeCh = channels.find((c) => c.id === activeChannelId) || {
    id: activeChannelId,
    name: activeChannelId === "group:all" ? "公共交流大厅" : activeChannelId,
    kind: isDirectChannel(activeChannelId, channels) ? "direct" : "group",
  };
  const isDM = isDirectChannel(activeChannelId, channels);
  const showRail = surface !== "drawer" && !narrowNav;

  const memberCount = isDM
    ? 0
    : activeCh.kind === "custom"
      ? (activeCh.memberIds || []).length
      : Math.max(1, contacts.length + (selfProfile && !contacts.some((c) => c.userId === selfProfile.userId) ? 1 : 0));

  const selfName = (selfProfile && selfProfile.displayName) || (connUser && connUser.displayName) || "本机创作者";
  const selfRawAv = selfProfile?.avatarUrl || connUser?.avatarUrl;
  const selfAvatar = selfRawAv ? chatMediaUrl(selfRawAv) : undefined;

  return (
    <div
      ref={shellRef}
      className={clsx(
        "wx-shell",
        `wx-shell--${surface}`,
        showRail && "wx-shell--rail",
        narrowNav && "wx-shell--narrow"
      )}
    >
      {/* 1. 微信最左深色功能条（头像 + 聊天 + 通讯录 + 表情 + 搜索 + 独立窗口） */}
      {showRail && (
        <nav className="wx-rail" aria-label="聊天导航条">
          <Tooltip content={`${selfName} · 点击编辑名片`} side="right">
            <button type="button" className="wx-rail__avatar" onClick={() => openDialog({ kind: "editProfile" })}>
              <Avatar name={selfName} src={selfAvatar} size={36} square />
            </button>
          </Tooltip>

          <Tooltip content="消息" side="right">
            <button
              type="button"
              className={clsx("wx-rail__btn", paneTab === "chats" && "wx-rail__btn--active")}
              onClick={() => setPaneTab("chats")}
              aria-label="消息列表"
            >
              <MessageCircle size={20} />
              {unreadTotal > 0 && <span className="wx-rail__badge">{unreadTotal > 99 ? "99+" : unreadTotal}</span>}
            </button>
          </Tooltip>

          <Tooltip content="好友与搜索加好友" side="right">
            <button
              type="button"
              className={clsx("wx-rail__btn", paneTab === "friends" && "wx-rail__btn--active")}
              onClick={() => setPaneTab("friends")}
              aria-label="好友"
            >
              <Users size={20} />
            </button>
          </Tooltip>

          <Tooltip content="好友申请" side="right">
            <button
              type="button"
              className={clsx("wx-rail__btn", paneTab === "requests" && "wx-rail__btn--active")}
              onClick={() => setPaneTab("requests")}
              aria-label="好友申请"
            >
              <UserPlus size={19} />
              {pendingReqCount > 0 && (
                <span className="wx-rail__badge">{pendingReqCount > 99 ? "99+" : pendingReqCount}</span>
              )}
            </button>
          </Tooltip>

          <div style={{ flex: 1 }} />

        </nav>
      )}

      {/* 2. 中间会话 / 通讯录列 */}
      {(!narrowNav || navDrawerOpen) && (
        <div className={clsx("wx-list-slot", narrowNav && "wx-list-slot--overlay")}>
          <ChannelSidebar
            surface={surface}
            paneTab={paneTab}
            onChangePaneTab={setPaneTab}
            onPickedChannel={() => {
              if (narrowNav) setNavDrawerOpen(false);
            }}
          />
          {narrowNav && <div className="wx-scrim" onClick={() => setNavDrawerOpen(false)} />}
        </div>
      )}

      {/* 3. 右侧主聊天舞台 */}
      {!activeChannelId ? <div className="wx-stage" style={{placeContent:"center",textAlign:"center"}}>请选择会话或加入公共大厅</div> : <section
        className="wx-stage"
        onDragEnter={(e) => {
          if (!Array.from(e.dataTransfer?.types || []).includes("Files")) return;
          e.preventDefault();
          dragDepthRef.current++;
          setDragOver(true);
        }}
        onDragOver={(e) => {
          if (!Array.from(e.dataTransfer?.types || []).includes("Files")) return;
          e.preventDefault();
        }}
        onDragLeave={() => {
          if (dragDepthRef.current <= 0) return;
          dragDepthRef.current = Math.max(0, dragDepthRef.current - 1);
          if (dragDepthRef.current === 0) setDragOver(false);
        }}
        onDrop={(e) => {
          const f = e.dataTransfer?.files?.[0];
          dragDepthRef.current = 0;
          setDragOver(false);
          if (!f) return;
          e.preventDefault();
          stageAttachment(f);
        }}
      >
        {/* 经典微信极简顶栏：左聊天名(人数)，右搜索与 ... 详情按钮 */}
        <header className="wx-header">
          <div className="wx-header__left">
            {narrowNav && (
              <IconButton
                size="sm"
                label={navDrawerOpen ? "收起会话列表" : "展开会话列表"}
                active={navDrawerOpen}
                onClick={() => setNavDrawerOpen((v) => !v)}
              >
                <PanelLeft size={16} />
              </IconButton>
            )}
            <h2 className="wx-header__title hh-ellipsis">
              {activeCh.name || activeCh.id}
              {!isDM && memberCount > 0 && <span className="wx-header__cnt">({memberCount})</span>}
            </h2>
            {isDM && (
              <span className={clsx("wx-header__status", activeCh.peerOnline && "wx-header__status--on")}>
                {activeCh.peerOnline ? "在线" : "离线"}
              </span>
            )}
            {wsStatus !== "connected" && (
              <Badge tone={wsStatus === "connecting" ? "warning" : "danger"} icon={<WifiOff size={11} />}>
                {wsStatus === "connecting" ? "连接中" : "重连中"}
              </Badge>
            )}
          </div>

          <div className="wx-header__right">
            <IconButton size="sm" active={chatFlag(activeChannelId,"pinned")}
              label={chatFlag(activeChannelId,"pinned") ? "取消置顶" : "置顶会话"}
              onClick={() => toggleChatFlag(activeChannelId,"pinned")}><Pin size={16}/></IconButton>
            <IconButton size="sm" active={chatFlag(activeChannelId,"muted")}
              label={chatFlag(activeChannelId,"muted") ? "恢复消息提醒" : "消息免打扰"}
              onClick={() => toggleChatFlag(activeChannelId,"muted")}><BellOff size={16}/></IconButton>
            {activeChannelId === "group:all" && <IconButton size="sm" label="退出公共大厅"
              onClick={async () => {
                if (await confirm({title:"退出花花公共大厅？", message:serverLobby
                  ? "退出后不再接收大厅消息，可从消息列表重新加入。"
                  : "当前服务器暂不支持同步退群。仅在本机移除大厅并停止显示新消息，其他设备不受影响。",
                  confirmText:serverLobby ? "确认退出" : "仅在本机移除",danger:true})) await changeLobby(false);
              }}><LogOut size={16}/></IconButton>}
            {searchOpen ? (
              <form
                className="wx-inline-search"
                onSubmit={(e) => {
                  e.preventDefault();
                  void setChannelQuery(inChSearch);
                }}
              >
                <Search size={13} />
                <input
                  autoFocus
                  value={inChSearch}
                  onChange={(e) => setInChSearch(e.target.value)}
                  placeholder="搜索本会话记录，回车确认"
                />
                <button
                  type="button"
                  aria-label="关闭搜索"
                  onClick={() => {
                    setInChSearch("");
                    setSearchOpen(false);
                    void setChannelQuery("");
                  }}
                >
                  <X size={13} />
                </button>
              </form>
            ) : (
              <IconButton size="sm" label="查找聊天记录" onClick={() => setSearchOpen(true)}>
                <Search size={16} />
              </IconButton>
            )}

            {!isDM && (
              <IconButton
                size="sm"
                label="聊天信息与群成员"
                active={membersOpen}
                onClick={() => setMembersOpen((v) => !v)}
              >
                <MoreHorizontal size={18} />
              </IconButton>
            )}
          </div>
        </header>

        <DiceStageBanner stage={diceStage} />

        <div className="wx-body">
          <div className="wx-stream-col">
            <MessageStream />
            <Composer />
          </div>
          <MembersSidebar />
        </div>

        {dragOver && (
          <div className="hh-chat-drop-overlay">
            <UploadCloud size={32} />
            <div className="hh-strong">松开发送</div>
            <div className="hh-small hh-muted">图片、视频、语音都可以，最大 32MB</div>
          </div>
        )}
      </section>}
    </div>
  );
}
