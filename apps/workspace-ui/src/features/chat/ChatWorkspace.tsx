import { useEffect, useRef, useState } from "react";
import {
  ExternalLink,
  HelpCircle,
  MessageCircle,
  MoreHorizontal,
  PanelLeft,
  Search,
  Smile,
  UploadCloud,
  UserPlus,
  Users,
  Wifi,
  WifiOff,
  X,
  Zap,
} from "lucide-react";
import { authMediaUrl, isAdmin, useConn } from "@/core/conn";
import { openStandaloneChat } from "@/core/desktop";
import { clsx } from "@/core/format";
import { useSession } from "@/core/session";
import { Avatar, Badge, IconButton, Popover, Tooltip } from "@/ui";
import { ChannelSidebar } from "./ChannelSidebar";
import { Composer } from "./Composer";
import { DiceStageBanner } from "./DiceSvg";
import { MembersSidebar } from "./MembersSidebar";
import { MessageStream } from "./MessageStream";
import { useChatStore } from "./store";
import type { ChatPaneTab, SurfaceKind } from "./types";
import { isDirectChannel } from "./utils";
import "./chat.css";

/** 微信 PC 端经典排版：最左功能图标条 + 中间会话/通讯录列 + 右侧消息舞台与底部输入区 + 按需滑出群详情栏 */
export function ChatWorkspace({ surface }: { surface: SurfaceKind }) {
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
  const connUser = useConn((s) => s.user);
  const dataDir = useSession((s) => s.health?.dataDir || "");

  const connectRealtime = useChatStore((s) => s.connectRealtime);
  const bootstrap = useChatStore((s) => s.bootstrap);
  const loadChannelMessages = useChatStore((s) => s.loadChannelMessages);
  const setChannelQuery = useChatStore((s) => s.setChannelQuery);
  const markActiveChannelReadIfVisible = useChatStore((s) => s.markActiveChannelReadIfVisible);
  const stageAttachment = useChatStore((s) => s.stageAttachment);
  const triggerBurstTest = useChatStore((s) => s.triggerBurstTest);
  const setMembersOpen = useChatStore((s) => s.setMembersOpen);
  const openDialog = useChatStore((s) => s.openDialog);

  const shellRef = useRef<HTMLDivElement | null>(null);
  const infoBtnRef = useRef<HTMLButtonElement | null>(null);
  const [paneTab, setPaneTab] = useState<ChatPaneTab>("chats");
  const [narrowNav, setNarrowNav] = useState(false);
  const [navDrawerOpen, setNavDrawerOpen] = useState(false);
  const [searchOpen, setSearchOpen] = useState(false);
  const [infoOpen, setInfoOpen] = useState(false);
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
      if (!messagesLoaded) {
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
  const admin = isAdmin();
  const showRail = surface !== "drawer" && !narrowNav;

  const memberCount = isDM
    ? 0
    : activeCh.kind === "custom"
      ? (activeCh.memberIds || []).length
      : Math.max(1, contacts.length + (selfProfile && !contacts.some((c) => c.userId === selfProfile.userId) ? 1 : 0));

  const selfName = (selfProfile && selfProfile.displayName) || (connUser && connUser.displayName) || "本机创作者";
  const selfRawAv = selfProfile?.avatarUrl || connUser?.avatarUrl;
  const selfAvatar = selfRawAv ? authMediaUrl(selfRawAv) : undefined;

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

          <Tooltip content="局域网发现" side="right">
            <button
              type="button"
              className={clsx("wx-rail__btn", paneTab === "lan" && "wx-rail__btn--active")}
              onClick={() => setPaneTab("lan")}
              aria-label="局域网发现"
            >
              <Wifi size={19} />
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

          <Tooltip content="表情包管理" side="right">
            <button
              type="button"
              className="wx-rail__btn"
              onClick={() => openDialog({ kind: "stickers", tab: "custom" })}
              aria-label="我的表情包"
            >
              <Smile size={20} />
            </button>
          </Tooltip>

          <Tooltip content="全局搜索聊天记录" side="right">
            <button
              type="button"
              className="wx-rail__btn"
              onClick={() => openDialog({ kind: "globalSearch" })}
              aria-label="全局搜索"
            >
              <Search size={19} />
            </button>
          </Tooltip>

          <div style={{ flex: 1 }} />

          {surface === "page" && (
            <Tooltip content="独立任务栏窗口打开" side="right">
              <button
                type="button"
                className="wx-rail__btn"
                onClick={() => openStandaloneChat(activeChannelId)}
                aria-label="独立窗口打开聊天"
              >
                <ExternalLink size={18} />
              </button>
            </Tooltip>
          )}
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
      <section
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

            <IconButton
              ref={infoBtnRef}
              size="sm"
              label="存储与加好友说明"
              active={infoOpen}
              onClick={() => setInfoOpen((v) => !v)}
            >
              <HelpCircle size={16} />
            </IconButton>
            <Popover
              open={infoOpen}
              anchorEl={infoBtnRef.current}
              onClose={() => setInfoOpen(false)}
              side="bottom"
              align="end"
              width={340}
            >
              <div className="wx-info-card">
                <div className="wx-info-card__title">聊天存储与加好友说明</div>
                <div className="wx-info-card__sec">
                  <div className="wx-info-card__label">消息存储路径与保留策略</div>
                  <p className="wx-info-card__text">
                    聊天记录持久化保存在 <code>{dataDir || "<dataDir>"}</code> 下的{" "}
                    <code>chat_state_v6.json</code>、<code>chat_journal_v6.jsonl</code> 与{" "}
                    <code>chat_media/</code> 目录中。
                  </p>
                  <p className="wx-info-card__text">
                    默认<b>永久保存，无自动定时删除</b>；单频道日志压缩保留最近 <b>25,000 条</b>，消息发送后 <b>3 分钟内</b>支持撤回。
                  </p>
                </div>
                <div className="wx-info-card__sec">
                  <div className="wx-info-card__label">3 种添加好友方式</div>
                  <ol className="wx-info-card__list">
                    <li>
                      <b>好友码 / 手机号搜索</b>：切至「好友」页签输入对方好友码（<code>HH-XXXXXX</code>）或手机号搜索添加。
                    </li>
                    <li>
                      <b>局域网自动发现</b>：切至「局域网」页签，同一局域网在线伙伴自动出现，一键发起好友申请。
                    </li>
                    <li>
                      <b>群成员头像直加</b>：在群聊或右侧群成员列表点击对方头像，即可快速添加好友或发起私聊。
                    </li>
                  </ol>
                </div>
              </div>
            </Popover>

            {surface !== "drawer" && admin && (
              <IconButton size="sm" label="压测：注入 2,000 条消息" onClick={() => void triggerBurstTest()}>
                <Zap size={15} />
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
            <div className="hh-strong">松开鼠标发送文件</div>
            <div className="hh-small hh-muted">支持图片、视频、音频，单文件最大 32MB</div>
          </div>
        )}
      </section>
    </div>
  );
}
