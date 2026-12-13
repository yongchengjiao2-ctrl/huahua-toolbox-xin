import { chatFlag, changeLobby, markAllChatsRead } from "./store";
import { useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import {
  Check,
  Copy,
  Hash,
  MessageCircle,
  Plus,
  RefreshCw,
  Search,
  Trash2,
  UserCheck,
  UserPlus,
  Users,
  X,
} from "lucide-react";
import { api, errMsg, qs } from "@/core/api";
import { chatMediaUrl, chatUser, chatUserId, useConn } from "@/core/conn";
import { clsx, copyText, fmtRelative } from "@/core/format";
import { Avatar, Badge, Button, IconButton, Spinner, confirm, toast } from "@/ui";
import { useChatStore } from "./store";
import type { ChatChannel, ChatMessage, ChatPaneTab, SurfaceKind, UserSearchResult } from "./types";
import { messagePreviewText } from "./utils";

interface ChannelSidebarProps {
  surface: SurfaceKind;
  paneTab?: ChatPaneTab;
  onChangePaneTab?: (t: ChatPaneTab) => void;
  onPickedChannel?: () => void;
}

function sourceLabel(src?: string): string {
  if (src === "lan") return "附近的人";
  if (src === "friend_code") return "好友号";
  return "账号搜索";
}

/** 供右键「搜一搜」直接聚焦顶部下拉搜索框 */
let externalSearchSetter: ((q: string) => void) | null = null;
export function focusTopChatSearch(query: string) {
  externalSearchSetter?.(query);
}

/** 微信 PC 端风格中间通讯栏：顶部输入直接下拉检索跨会话记录（无需全屏中央弹窗） */
export function ChannelSidebar({
  surface: _surface,
  paneTab = "chats",
  onChangePaneTab,
  onPickedChannel,
}: ChannelSidebarProps) {
  const [filter, setFilter] = useState("");
  const [dropOpen, setDropOpen] = useState(false);
  const [msgHits, setMsgHits] = useState<ChatMessage[]>([]);
  const [searchingMsgs, setSearchingMsgs] = useState(false);
  const searchWrapRef = useRef<HTMLDivElement | null>(null);
  const searchInputRef = useRef<HTMLInputElement | null>(null);

  const [userQuery, setUserQuery] = useState("");
  const [searchingUsers, setSearchingUsers] = useState(false);
  const [searchResults, setSearchResults] = useState<UserSearchResult[] | null>(null);
  const [sendingToId, setSendingToId] = useState("");
  const [respondingId, setRespondingId] = useState("");

  const channels = useChatStore((s) => s.channels);
  const contacts = useChatStore((s) => s.contacts);
  const friends = useChatStore((s) => s.friends);
  const incomingRequests = useChatStore((s) => s.incomingRequests);
  const outgoingRequests = useChatStore((s) => s.outgoingRequests);
  const loadingLan = useChatStore((s) => s.loadingLan);
  const activeChannelId = useChatStore((s) => s.activeChannelId);

  const switchChannel = useChatStore((s) => s.switchChannel);
  const requestJumpToMessage = useChatStore((s) => s.requestJumpToMessage);
  const openDirectChat = useChatStore((s) => s.openDirectChat);
  const openDialog = useChatStore((s) => s.openDialog);
  const refreshFriends = useChatStore((s) => s.refreshFriends);
  const refreshFriendRequests = useChatStore((s) => s.refreshFriendRequests);
  const searchUsers = useChatStore((s) => s.searchUsers);
  const sendFriendRequest = useChatStore((s) => s.sendFriendRequest);
  const respondFriendRequest = useChatStore((s) => s.respondFriendRequest);
  const removeFriend = useChatStore((s) => s.removeFriend);

  const connUserLocal = useConn((s) => s.user);
  const connUser = chatUser() || connUserLocal;
  const myId = chatUserId();
  const myFriendCode = connUser?.friendCode || "";

  useEffect(() => {
    externalSearchSetter = (q: string) => {
      setFilter(q);
      setDropOpen(true);
      searchInputRef.current?.focus();
    };
    return () => {
      if (externalSearchSetter) externalSearchSetter = null;
    };
  }, []);

  // 点击外部收起顶部搜索下拉框
  useEffect(() => {
    if (!dropOpen) return;
    const onDocDown = (e: MouseEvent) => {
      if (searchWrapRef.current && !searchWrapRef.current.contains(e.target as Node)) {
        setDropOpen(false);
      }
    };
    document.addEventListener("mousedown", onDocDown);
    return () => document.removeEventListener("mousedown", onDocDown);
  }, [dropOpen]);

  // 输入关键词时自动跨会话检索聊天记录并在下拉框展示
  useEffect(() => {
    const q = filter.trim();
    if (!q) {
      setMsgHits([]);
      setSearchingMsgs(false);
      return;
    }
    let cancelled = false;
    setSearchingMsgs(true);
    const timer = window.setTimeout(async () => {
      try {
        const res = await api<{ results?: ChatMessage[]; messages?: ChatMessage[] }>(
          `/api/v1/chat/search${qs({ q, limit: 24 })}`,
          { skipAuthPrompt: true }
        );
        if (!cancelled) {
          setMsgHits(res.results || res.messages || []);
        }
      } catch {
        if (!cancelled) setMsgHits([]);
      } finally {
        if (!cancelled) setSearchingMsgs(false);
      }
    }, 180);
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [filter]);

  const pendingIncomingCount = useMemo(
    () => incomingRequests.filter((r) => r.status === "pending").length,
    [incomingRequests]
  );

  // 切换页签时按需刷新最新数据
  useEffect(() => {
    if (paneTab === "friends") void refreshFriends();
    else if (paneTab === "requests") void refreshFriendRequests();
  }, [paneTab, refreshFriends, refreshFriendRequests]);

  const channelNameById = useMemo(() => {
    const m = new Map<string, string>();
    for (const c of channels) m.set(c.id, c.name || c.id);
    return m;
  }, [channels]);

  const orderedChannels = useMemo(() => {
    const q = filter.trim().toLowerCase();
    const matchCh = (ch: ChatChannel) =>
      !q ||
      (ch.name || "").toLowerCase().includes(q) ||
      (ch.lastPreview || "").toLowerCase().includes(q) ||
      (ch.id || "").toLowerCase().includes(q);

    return channels.filter(matchCh).sort((a, b) => {
      const priority = Number(chatFlag(b.id, "pinned")) - Number(chatFlag(a.id, "pinned"));
      if (priority) return priority;
      const aUnread = !chatFlag(a.id,"muted") && Number(a.unreadCount || 0) > 0 ? 1 : 0;
      const bUnread = !chatFlag(b.id,"muted") && Number(b.unreadCount || 0) > 0 ? 1 : 0;
      if (aUnread !== bUnread) return bUnread - aUnread;
      return String(b.lastMessageAt || "").localeCompare(String(a.lastMessageAt || ""));
    });
  }, [channels, filter]);

  const filteredFriends = useMemo(() => {
    const q = filter.trim().toLowerCase();
    const sorted = [...friends].sort((a, b) => Number(Boolean(b.online)) - Number(Boolean(a.online)));
    if (!q) return sorted;
    return sorted.filter((f) =>
      `${f.displayName} ${f.username} ${f.friendCode || ""} ${f.remark || ""} ${f.signature || ""}`
        .toLowerCase()
        .includes(q)
    );
  }, [friends, filter]);

  const handleSelectChannel = (chId: string) => {
    void switchChannel(chId, { focusSurface: true });
    onPickedChannel?.();
  };

  const handlePickSearchHit = async (m: ChatMessage) => {
    setDropOpen(false);
    onChangePaneTab?.("chats");
    await switchChannel(m.channelId, { focusSurface: true });
    window.setTimeout(() => {
      requestJumpToMessage(m.id);
    }, 60);
    onPickedChannel?.();
  };

  const handleOpenDM = (userId: string) => {
    void openDirectChat(userId);
    onChangePaneTab?.("chats");
    onPickedChannel?.();
  };

  const handleSearchUsers = async (e?: FormEvent) => {
    e?.preventDefault();
    const q = userQuery.trim();
    if (!q) {
      setSearchResults(null);
      return;
    }
    setSearchingUsers(true);
    try {
      const list = await searchUsers(q);
      setSearchResults(list);
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setSearchingUsers(false);
    }
  };

  const handleAddFriend = async (opts: { targetUserId: string; source: "search" | "lan" | "friend_code" }) => {
    setSendingToId(opts.targetUserId);
    try {
      const ok = await sendFriendRequest({
        targetUserId: opts.targetUserId,
        source: opts.source,
      });
      if (ok && searchResults) {
        setSearchResults((prev) =>
          prev
            ? prev.map((u) => (u.userId === opts.targetUserId ? { ...u, requestStatus: "pending_outgoing" } : u))
            : prev
        );
      }
    } finally {
      setSendingToId("");
    }
  };

  const handleRespond = async (requestId: string, accept: boolean) => {
    setRespondingId(requestId);
    try {
      await respondFriendRequest(requestId, accept);
      if (accept) {
        onChangePaneTab?.("chats");
        onPickedChannel?.();
      }
    } finally {
      setRespondingId("");
    }
  };

  const handleRemoveFriend = async (userId: string, name: string) => {
    const ok = await confirm({
      title: `删除好友「${name}」？`,
      message: "删除后将解除双方好友关系，如需聊天可重新搜索或通过好友号添加。",
      confirmText: "确认删除",
      danger: true,
    });
    if (!ok) return;
    await removeFriend(userId);
  };

  const tabs: Array<{ id: ChatPaneTab; label: string; badge?: number }> = [
    { id: "chats", label: "消息" },
    { id: "friends", label: "好友", badge: friends.length > 0 ? friends.length : undefined },
    { id: "requests", label: "申请", badge: pendingIncomingCount > 0 ? pendingIncomingCount : undefined },
  ];

  return (
    <aside className="wx-list-col" aria-label="好友消息与发现栏">
      {/* 顶部栏：跨会话下拉检索框 + 发起群聊按钮 */}
      <div className="wx-list-head" ref={searchWrapRef} style={{ position: "relative" }}>
        <div className="wx-search-box">
          <Search size={13} />
          <input
            ref={searchInputRef}
            value={filter}
            onFocus={() => {
              if (filter.trim()) setDropOpen(true);
            }}
            onChange={(e) => {
              setFilter(e.target.value);
              setDropOpen(Boolean(e.target.value.trim()));
            }}
            onKeyDown={(e) => {
              if (e.key === "Escape") setDropOpen(false);
            }}
            placeholder={paneTab === "friends" ? "筛选我的好友" : "搜索会话 / 聊天记录"}
            aria-label="跨会话搜索"
          />
          {filter && (
            <button
              type="button"
              className="wx-search-clear"
              onClick={() => {
                setFilter("");
                setDropOpen(false);
              }}
              aria-label="清空搜索"
            >
              <X size={12} />
            </button>
          )}
        </div>
        <IconButton
          size="sm"
          variant="outline"
          label="发起群聊（自由拉好友建群）"
          className="wx-plus-btn"
          onClick={() => openDialog({ kind: "createGroup" })}
        >
          <Plus size={15} />
        </IconButton>

        {/* 顶部跨会话检索下拉面板 */}
        {dropOpen && filter.trim() && (
          <div className="wx-search-dropdown" role="listbox" aria-label="跨会话搜索结果">
            {orderedChannels.length > 0 && (
              <div className="wx-search-drop-sec">
                <div className="wx-search-drop-label">匹配会话 ({orderedChannels.length})</div>
                {orderedChannels.slice(0, 5).map((ch) => (
                  <button
                    key={ch.id}
                    type="button"
                    className="wx-search-drop-item"
                    onClick={() => {
                      setDropOpen(false);
                      onChangePaneTab?.("chats");
                      handleSelectChannel(ch.id);
                    }}
                  >
                    <span className="wx-search-drop-title hh-ellipsis">{ch.name}</span>
                    {ch.lastPreview && (
                      <span className="wx-search-drop-sub hh-ellipsis">{ch.lastPreview}</span>
                    )}
                  </button>
                ))}
              </div>
            )}

            <div className="wx-search-drop-sec">
              <div className="wx-search-drop-label">
                跨会话聊天记录 {searchingMsgs ? "· 检索中…" : `(${msgHits.length})`}
              </div>
              {searchingMsgs && msgHits.length === 0 ? (
                <div className="wx-search-drop-empty">
                  <Spinner /> 正在搜索历史消息…
                </div>
              ) : msgHits.length === 0 ? (
                <div className="wx-search-drop-empty">未找到包含「{filter.trim()}」的消息</div>
              ) : (
                msgHits.map((m) => (
                  <button
                    key={m.id}
                    type="button"
                    className="wx-search-drop-item"
                    onClick={() => void handlePickSearchHit(m)}
                  >
                    <div className="hh-between hh-row" style={{ gap: 6 }}>
                      <span className="wx-search-drop-title hh-ellipsis">
                        {channelNameById.get(m.channelId) || m.groupName || m.displayName}
                      </span>
                      <span className="hh-xs hh-subtle" style={{ flexShrink: 0 }}>
                        {m.createdAt ? fmtRelative(m.createdAt) : ""}
                      </span>
                    </div>
                    <span className="wx-search-drop-sub hh-ellipsis">
                      {m.displayName}：{messagePreviewText(m)}
                    </span>
                  </button>
                ))
              )}
            </div>
          </div>
        )}
      </div>

      {/* 页签：消息 | 好友 | 申请 */}
      {onChangePaneTab && (
        <div className="wx-pane-tabs" role="tablist" aria-label="聊天通讯栏">
          {tabs.map((t) => {
            const active = paneTab === t.id;
            const isAlert = t.id === "requests" && pendingIncomingCount > 0;
            return (
              <button
                key={t.id}
                type="button"
                role="tab"
                aria-selected={active}
                className={clsx("wx-pane-tab", active && "wx-pane-tab--active")}
                onClick={() => onChangePaneTab(t.id)}
              >
                <span>{t.label}</span>
                {t.badge !== undefined && (
                  <span className={clsx("wx-pane-tab__cnt", isAlert && "wx-pane-tab__cnt--alert")}>
                    {t.badge > 99 ? "99+" : t.badge}
                  </span>
                )}
              </button>
            );
          })}
        </div>
      )}

      <div className="wx-list-scroll">
        {paneTab === "chats" && channels.some(ch => ch.unreadCount) &&
          <button className="wx-rejoin" onClick={() => void markAllChatsRead()}>全部标为已读</button>}
        {paneTab === "chats" && !channels.some(c => c.id === "group:all") &&
          <button className="wx-rejoin" onClick={() => void changeLobby(true)}>＋ 加入花花公共大厅</button>}
        {/* ==================== 1. 消息（好友私聊 + 我的群聊） ==================== */}
        {paneTab === "chats" &&
          (orderedChannels.length === 0 ? (
            <div className="wx-list-empty">
              <div>暂无聊天会话</div>
              <div className="hh-xs hh-subtle" style={{ marginTop: 6 }}>
                去「好友」里搜索添加，或点「＋」建群
              </div>
            </div>
          ) : (
            orderedChannels.map((ch) => {
              const active = ch.id === activeChannelId;
              const isDM = ch.kind === "direct";
              const isAllGroup = ch.kind === "group";
              const unreadCnt = chatFlag(ch.id,"muted") ? 0 : Number(ch.unreadCount || 0);
              const peer = isDM
                ? friends.find((f) => ch.peerUserId === f.userId || ch.id.includes(f.userId)) ||
                  contacts.find((c) => ch.id.includes(c.userId) && c.userId !== myId)
                : undefined;
              const avSrc = peer?.avatarUrl ? chatMediaUrl(peer.avatarUrl) : undefined;
              const preview =
                ch.lastPreview ||
                (isDM
                  ? ch.peerOnline
                    ? "在线 · 点击开始私聊"
                    : "点击发送私聊消息"
                  : isAllGroup
                    ? "公共交流大厅"
                    : `${(ch.memberIds || []).length} 人群聊`);
              const timeStr = ch.lastMessageAt ? fmtRelative(ch.lastMessageAt) : "";

              return (
                <button
                  key={ch.id}
                  type="button"
                  className={clsx("wx-conv", isAllGroup && "wx-conv--pin", active && "wx-conv--active")}
                  onClick={() => handleSelectChannel(ch.id)}
                >
                  <span className="wx-conv__av">
                    {isDM ? (
                      <Avatar name={ch.name} src={avSrc} size={40} square />
                    ) : (
                      <span className={clsx("wx-group-av", isAllGroup && "wx-group-av--all")}>
                        {isAllGroup ? <Hash size={18} /> : <Users size={18} />}
                      </span>
                    )}
                    {unreadCnt > 0 && <span className="wx-av-badge">{unreadCnt > 99 ? "99+" : unreadCnt}</span>}
                    {isDM && ch.peerOnline && <span className="wx-av-online" />}
                  </span>

                  <span className="wx-conv__body">
                    <span className="wx-conv__row1">
                      <span className="wx-conv__name hh-ellipsis">{ch.name}</span>
                      {chatFlag(ch.id,"pinned") && <span className="hh-xs hh-accent">置顶</span>}
                      {chatFlag(ch.id,"muted") && <span className="hh-xs hh-subtle">免打扰</span>}
                      {timeStr && <span className="wx-conv__time">{timeStr}</span>}
                    </span>
                    <span className="wx-conv__row2 hh-ellipsis">
                      {!chatFlag(ch.id,"muted") && ch.hasMentionUnread && <span className="wx-conv__mention">[有人@我] </span>}
                      {preview}
                    </span>
                  </span>
                </button>
              );
            })
          ))}

        {/* ==================== 2. 好友（搜索加好友 + 我的好友列表） ==================== */}
        {paneTab === "friends" && (
          <div className="wx-friend-pane">
            {/* 按账号 / 手机号 / 好友号 / 昵称搜索加好友 */}
            <form className="wx-add-box" onSubmit={handleSearchUsers}>
              <div className="wx-add-box__label">搜索账号 / 手机号 / 好友号 / 昵称加好友</div>
              <div className="wx-add-box__row">
                <input
                  className="wx-add-box__input"
                  value={userQuery}
                  onChange={(e) => {
                    setUserQuery(e.target.value);
                    if (!e.target.value.trim()) setSearchResults(null);
                  }}
                  placeholder="输入 HH-XXXXXX / 手机号 / 用户名"
                />
                <Button type="submit" size="sm" variant="primary" loading={searchingUsers}>
                  搜索
                </Button>
              </div>
              {myFriendCode && (
                <button
                  type="button"
                  className="wx-my-code-btn"
                  onClick={async () => {
                    await copyText(myFriendCode);
                    toast.success(`已复制我的好友号 ${myFriendCode}`);
                  }}
                >
                  <span>我的好友号：{myFriendCode}</span>
                  <Copy size={11} />
                </button>
              )}
            </form>

            {/* 搜索结果区 */}
            {searchResults !== null && (
              <div className="wx-subsec">
                <div className="wx-subsec__head">
                  <span>搜索结果 ({searchResults.length})</span>
                  <button
                    type="button"
                    className="wx-link-btn"
                    onClick={() => {
                      setUserQuery("");
                      setSearchResults(null);
                    }}
                  >
                    关闭
                  </button>
                </div>
                {searchResults.length === 0 ? (
                  <div className="wx-list-empty" style={{ padding: "14px 10px" }}>
                    未找到匹配用户，请检查好友号或用户名
                  </div>
                ) : (
                  searchResults.map((u) => (
                    <div key={u.userId} className="wx-peer-card">
                      <span className="wx-conv__av">
                        <Avatar
                          name={u.displayName || u.username}
                          src={u.avatarUrl ? chatMediaUrl(u.avatarUrl) : undefined}
                          size={34}
                          square
                        />
                        {u.online && <span className="wx-av-online" />}
                      </span>
                      <div className="wx-conv__body">
                        <div className="wx-conv__name hh-ellipsis">{u.displayName || u.username}</div>
                        <div className="wx-conv__row2 hh-ellipsis">
                          @{u.username}
                          {u.friendCode ? ` · ${u.friendCode}` : ""}
                          {u.phoneMasked ? ` · ${u.phoneMasked}` : ""}
                        </div>
                      </div>
                      {u.isFriend || u.requestStatus === "accepted" ? (
                        <Button size="sm" variant="soft" onClick={() => handleOpenDM(u.userId)}>
                          发消息
                        </Button>
                      ) : u.requestStatus === "pending_outgoing" ? (
                        <Badge tone="neutral">已申请</Badge>
                      ) : u.requestStatus === "pending_incoming" && u.requestId ? (
                        <Button
                          size="sm"
                          variant="primary"
                          loading={respondingId === u.requestId}
                          onClick={() => void handleRespond(u.requestId!, true)}
                        >
                          同意
                        </Button>
                      ) : (
                        <Button
                          size="sm"
                          variant="primary"
                          icon={<UserPlus size={12} />}
                          loading={sendingToId === u.userId}
                          onClick={() => void handleAddFriend({ targetUserId: u.userId, source: "search" })}
                        >
                          加好友
                        </Button>
                      )}
                    </div>
                  ))
                )}
              </div>
            )}

            {/* 我的好友列表 */}
            <div className="wx-subsec">
              <div className="wx-subsec__head">
                <span>我的好友 ({filteredFriends.length})</span>
                <button
                  type="button"
                  className="wx-link-btn"
                  onClick={() => openDialog({ kind: "createGroup" })}
                >
                  ＋ 建群
                </button>
              </div>
              {filteredFriends.length === 0 ? (
                <div className="wx-list-empty">
                  <div>还没有添加好友</div>
                  <div className="hh-xs hh-subtle" style={{ marginTop: 6 }}>
                    在上方输入好友号或账号搜索添加
                  </div>
                </div>
              ) : (
                filteredFriends.map((f) => {
                  const label = f.remark || f.displayName || f.username;
                  const avSrc = f.avatarUrl ? chatMediaUrl(f.avatarUrl) : undefined;
                  return (
                    <div key={f.userId} className="wx-friend-row">
                      <button
                        type="button"
                        className="wx-friend-row__main"
                        onClick={() => handleOpenDM(f.userId)}
                        title={`点击与 ${label} 私聊`}
                      >
                        <span className="wx-conv__av">
                          <Avatar name={label} src={avSrc} size={36} square />
                          {f.online && <span className="wx-av-online" />}
                        </span>
                        <span className="wx-conv__body">
                          <span className="wx-conv__name hh-ellipsis">{label}</span>
                          <span className="wx-conv__row2 hh-ellipsis">
                            {f.signature || f.friendCode || `@${f.username}`}
                          </span>
                        </span>
                      </button>
                      <div className="wx-friend-row__ops">
                        <IconButton size="sm" label="发私聊消息" onClick={() => handleOpenDM(f.userId)}>
                          <MessageCircle size={13} />
                        </IconButton>
                        <IconButton
                          size="sm"
                          label="删除好友"
                          onClick={() => void handleRemoveFriend(f.userId, label)}
                        >
                          <Trash2 size={13} />
                        </IconButton>
                      </div>
                    </div>
                  );
                })
              )}
            </div>
          </div>
        )}

        {paneTab === "requests" && (
          <div className="wx-friend-pane">
            <div className="wx-subsec">
              <div className="wx-subsec__head">
                <span>收到的申请 ({incomingRequests.length})</span>
                <button type="button" className="wx-link-btn" onClick={() => void refreshFriendRequests()}>
                  刷新
                </button>
              </div>
              {incomingRequests.length === 0 ? (
                <div className="wx-list-empty" style={{ padding: "18px 12px" }}>
                  暂无收到的好友申请
                </div>
              ) : (
                incomingRequests.map((req) => (
                  <div key={req.id} className="wx-req-card">
                    <div className="hh-row hh-gap-2" style={{ alignItems: "flex-start" }}>
                      <Avatar
                        name={req.fromName || req.fromUserId}
                        src={req.fromAvatar ? chatMediaUrl(req.fromAvatar) : undefined}
                        size={36}
                        square
                      />
                      <div className="wx-conv__body">
                        <div className="hh-row hh-gap-1">
                          <span className="wx-conv__name hh-ellipsis">{req.fromName || req.fromUserId}</span>
                          <Badge tone="neutral">{sourceLabel(req.source)}</Badge>
                        </div>
                        {req.fromFriendCode && (
                          <div className="hh-xs hh-subtle">好友号：{req.fromFriendCode}</div>
                        )}
                        {req.greeting && <div className="wx-req-greeting">{req.greeting}</div>}
                      </div>
                    </div>
                    <div className="wx-req-actions">
                      {req.status === "pending" ? (
                        <>
                          <Button
                            size="sm"
                            variant="ghost"
                            disabled={respondingId === req.id}
                            onClick={() => void handleRespond(req.id, false)}
                          >
                            拒绝
                          </Button>
                          <Button
                            size="sm"
                            variant="primary"
                            icon={<Check size={12} />}
                            loading={respondingId === req.id}
                            onClick={() => void handleRespond(req.id, true)}
                          >
                            同意
                          </Button>
                        </>
                      ) : (
                        <Badge tone={req.status === "accepted" ? "success" : "neutral"} icon={req.status === "accepted" ? <UserCheck size={11} /> : undefined}>
                          {req.status === "accepted" ? "已同意" : "已拒绝"}
                        </Badge>
                      )}
                    </div>
                  </div>
                ))
              )}
            </div>

            <div className="wx-subsec">
              <div className="wx-subsec__head">
                <span>我发出的申请 ({outgoingRequests.length})</span>
              </div>
              {outgoingRequests.length === 0 ? (
                <div className="wx-list-empty" style={{ padding: "14px 12px" }}>
                  暂无发出的好友申请
                </div>
              ) : (
                outgoingRequests.map((req) => (
                  <div key={req.id} className="wx-peer-card">
                    <div className="wx-conv__body">
                      <div className="wx-conv__name hh-ellipsis">发送给：{req.toUserId}</div>
                      <div className="wx-conv__row2 hh-ellipsis">
                        {sourceLabel(req.source)}
                        {req.greeting ? ` · ${req.greeting}` : ""}
                      </div>
                    </div>
                    <Badge tone={req.status === "accepted" ? "success" : req.status === "rejected" ? "danger" : "warning"}>
                      {req.status === "accepted" ? "已通过" : req.status === "rejected" ? "已拒绝" : "等待验证"}
                    </Badge>
                  </div>
                ))
              )}
            </div>
          </div>
        )}
      </div>
    </aside>
  );
}
