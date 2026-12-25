import { create } from "zustand";
import { api, errMsg, qs } from "@/core/api";
import { passwordChangePending, STORAGE_CONN_KEY, chatMediaUrl, chatEndpoint, chatNeedsCloudLogin, chatUser, chatUserId, useConn, AUTH_EXPIRED_MESSAGE } from "@/core/conn";
import { archiveMessages, archiveQuery, archiveRecall, mergeMessages } from "./chatArchive";
import { isInDesktopShell, openStandaloneChat, postDesktopShellMessage } from "@/core/desktop";
import { createSocket } from "@/core/hooks";
import { usePrefs } from "@/core/prefs";
import { navigate, useRoute } from "@/core/router";
import { useSession } from "@/core/session";
import { useUi } from "@/core/ui-store";
import { useWindows } from "@/core/window";
import { toast } from "@/ui";
import { setChatBannerOpenHandler, useChatNotifier } from "./ChatNotifier";
import type {
  ChatChannel,
  ChatDialog,
  ChatMessage,
  ChatProfile,
  DiceStageState,
  FriendProfile,
  FriendRequest,
  LANDiscoveryStatus,
  LANPeerView,
  PendingAttachment,
  ReplyTarget,
  SendFailure,
  SendPayload,
  UserSearchResult,
} from "./types";
import {
  MAX_ATTACHMENT_BYTES,
  PAGE_SIZE,
  createSyntheticVoiceWavFile,
  isDirectChannel,
  isSpoofedDiceText,
  makeClientMsgId,
  mentionsMe,
  messagePreviewText,
  probeMediaDurationSeconds,
} from "./utils";

type WsStatus = "disconnected" | "connecting" | "connected";

interface ChatStore {
  /** 实时连接状态 */
  wsStatus: WsStatus;
  /** 全局未读汇总（供 useChatUnread 消费） */
  unread: number;
  hasMention: boolean;

  /** 会话、联系人与个人名片 */
  lobbyMembership: boolean;
  channels: ChatChannel[];
  contacts: ChatProfile[];
  selfProfile: ChatProfile | null;
  bootstrapped: boolean;

  /** 个人好友、好友申请与局域网发现 */
  friends: FriendProfile[];
  incomingRequests: FriendRequest[];
  outgoingRequests: FriendRequest[];
  lanPeers: LANPeerView[];
  lanStatus: LANDiscoveryStatus | null;
  loadingLan: boolean;

  /** 当前激活频道与消息缓存 */
  activeChannelId: string;
  messagesByChannel: Record<string, ChatMessage[]>;
  hasMoreByChannel: Record<string, boolean>;
  loadingChannel: boolean;
  loadingOlder: boolean;
  channelError: string;
  channelQuery: string;

  /** 流滚动状态与下方新消息提示 */
  nearBottom: boolean;
  belowNewCount: number;
  belowHasMention: boolean;
  scrollToBottomNonce: number;
  highlightRequest: { msgId: string; nonce: number } | null;

  /** 输入框草稿（按频道保存）、引用、暂存附件、发送失败重试 */
  draftByChannel: Record<string, string>;
  replyTo: ReplyTarget | null;
  pendingAttachment: PendingAttachment | null;
  sendFailure: SendFailure | null;
  sending: boolean;

  /** 语音播放、转文字展开、语音录制 */
  playingVoiceId: string;
  voiceProgress: number;
  expandedTranscripts: Record<string, boolean>;
  recording: { active: boolean; elapsedSec: number };

  /** 骰子动画舞台 */
  diceStage: DiceStageState | null;

  /** 成员侧栏（默认在大窗可展开，窄窗自动隐藏；私聊强制关闭） */
  membersOpen: boolean;

  /** 全局唯一弹窗状态 */
  dialog: ChatDialog | null;

  /* ---- Actions ---- */
  bootstrap: (opts?: { preferredChannelId?: string }) => Promise<void>;
  connectRealtime: () => void;
  disconnectRealtime: () => void;

  switchChannel: (channelId: string, opts?: { focusSurface?: boolean }) => Promise<void>;
  openDirectChat: (targetUserId: string) => Promise<void>;
  loadChannelMessages: (channelId: string, opts?: { query?: string; silent?: boolean }) => Promise<ChatMessage[]>;
  loadOlderMessages: (channelId: string) => Promise<number>;
  setChannelQuery: (q: string) => Promise<void>;
  markChannelRead: (channelId: string, seqId?: number) => Promise<void>;
  markActiveChannelReadIfVisible: () => void;

  setNearBottom: (v: boolean) => void;
  requestScrollToBottom: () => void;
  requestJumpToMessage: (msgId: string) => void;

  setDraft: (channelId: string, text: string) => void;
  appendToDraft: (text: string) => void;
  setReplyTo: (target: ReplyTarget | null) => void;
  stageAttachment: (file: File) => void;
  clearAttachment: () => void;
  clearSendFailure: () => void;

  sendRichMessage: (payload: SendPayload, opts?: { preserveReply?: boolean }) => Promise<any>;
  submitComposer: () => Promise<boolean>;
  retryFailedSend: () => Promise<boolean>;
  sendQuickText: (text: string) => Promise<void>;
  sendSticker: (opts: { code?: string; url?: string; label?: string }) => Promise<void>;
  uploadAndSendFile: (file: File, requestedKind?: string, durationOverride?: number, transcript?: string) => Promise<void>;
  recallMessage: (messageId: string) => Promise<void>;
  rollDice: () => Promise<void>;
  triggerBurstTest: () => Promise<void>;

  toggleVoicePlay: (msgId: string, rawUrl: string) => void;
  toggleVoiceTranscript: (msgId: string) => void;
  toggleVoiceRecording: () => Promise<void>;
  cancelVoiceRecording: () => void;

  setMembersOpen: (v: boolean | ((prev: boolean) => boolean)) => void;
  openDialog: (d: ChatDialog) => void;
  closeDialog: () => void;
  setSelfProfile: (p: ChatProfile) => void;

  /* ---- 个人好友 / 搜索 / 局域网发现 / 个人建群 ---- */
  refreshFriends: () => Promise<FriendProfile[]>;
  refreshFriendRequests: () => Promise<void>;
  refreshLanPeers: (opts?: { silent?: boolean }) => Promise<void>;
  searchUsers: (q: string) => Promise<UserSearchResult[]>;
  sendFriendRequest: (input: {
    targetUserId?: string;
    friendCode?: string;
    greeting?: string;
    source?: string;
  }) => Promise<boolean>;
  respondFriendRequest: (requestId: string, accept: boolean) => Promise<void>;
  removeFriend: (friendId: string) => Promise<void>;
  createPersonalGroup: (name: string, friendIds: string[]) => Promise<ChatChannel | null>;
  inviteFriendsToGroup: (channelId: string, friendIds: string[]) => Promise<ChatChannel | null>;
  leavePersonalGroup: (channelId: string) => Promise<boolean>;
}

/* ============================================================================
   Module-level runtime handles (WS, Audio, MediaRecorder, Timers, Dedupe)
   ============================================================================ */
let socketHandle: ReturnType<typeof createSocket> | null = null;
let socketIdentity = "";
let hasEverOpenedSocket = false;
let activeAudio: HTMLAudioElement | null = null;
let diceAnimTimer: number | null = null;
let diceHideTimer: number | null = null;

interface RecorderRuntime {
  recorder: MediaRecorder | null;
  stream: MediaStream | null;
  speechRec: any;
  chunks: Blob[];
  startedAt: number;
  transcript: string;
  timer: number | null;
}

const recRuntime: RecorderRuntime = {
  recorder: null,
  stream: null,
  speechRec: null,
  chunks: [],
  startedAt: 0,
  transcript: "",
  timer: null,
};

const notifiedMsgIds = new Set<string>();
function markNotifiedOnce(msgId: string): boolean {
  if (!msgId) return true;
  if (notifiedMsgIds.has(msgId)) return false;
  notifiedMsgIds.add(msgId);
  if (notifiedMsgIds.size > 200) {
    const first = notifiedMsgIds.values().next().value;
    if (first) notifiedMsgIds.delete(first);
  }
  return true;
}

/** 窗口化适配：判断用户当前是否正在阅读指定频道 */
export function isActivelyReadingChannel(channelId: string): boolean {
  if (typeof document !== "undefined" && document.hidden) return false;
  const st = useChatStore.getState();
  if (st.activeChannelId !== channelId) return false;
  const route = useRoute.getState();
  if (route.form === "standaloneChat") return true;
  if (route.form === "detached" && route.toolId === "team-chat") return true;
  if (useUi.getState().chatDrawerOpen) return true;
  const winState = useWindows.getState();
  if (winState.focusedId === "team-chat") {
    const w = winState.wins.find((x) => x.id === "team-chat");
    if (!w || w.mode !== "min") return true;
  }
  return false;
}

type ChatFlag = "muted" | "pinned" | "left";
function chatKey() {
  return "hh.chat." + JSON.stringify([chatEndpoint().base, chatUserId()]) + ".";
}

export function chatFlag(id: string, flag: ChatFlag) {
  try { return localStorage.getItem(chatKey() + flag + id) === "1"; }
  catch { return false; }
}

function writeFlag(id: string, flag: ChatFlag, enabled: boolean) {
  const key = chatKey() + flag + id;
  if (enabled) localStorage.setItem(key, "1");
  else localStorage.removeItem(key);
}

export function toggleChatFlag(id: string, flag: "pinned" | "muted") {
  try {
    writeFlag(id, flag, !chatFlag(id, flag));
    const channels = [...useChatStore.getState().channels];
    const totals = summarizeUnreads(channels);
    useChatStore.setState({ channels, ...totals });
    syncAttentionClear(totals.unread);
  } catch { toast.error("无法保存会话设置"); }
}

export async function changeLobby(joined: boolean) {
  const st = useChatStore.getState();
  try {
    if (st.lobbyMembership) {
      const result = await api.post("/api/v1/chat/lobby", { joined });
      if (!(result as {ok?: boolean})?.ok) throw new Error("大厅成员状态未更新");
    }
    writeFlag("group:all", "left", !joined);
    await st.bootstrap({preferredChannelId: joined ? "group:all" : undefined});
    const id = useChatStore.getState().activeChannelId;
    if (id) await st.switchChannel(id);
    if (joined && !st.lobbyMembership) await st.markChannelRead("group:all");
  } catch (err) { toast.error(errMsg(err)); }
}

// 仅比对服务器序号。历史归档可能来自服务器重启前，不能用它推进当前游标。
function newestVisibleSeq(messages: ChatMessage[], channel?: ChatChannel) {
  const ceiling = channel?.lastSeqId || Infinity;
  return messages.reduce((seq, msg) => msg.seqId <= ceiling ? Math.max(seq, msg.seqId) : seq, 0);
}

let refreshingBadges = false;
export async function refreshChatBadges() {
  const state = useChatStore.getState();
  if (refreshingBadges || !state.bootstrapped || !useConn.getState().token || chatNeedsCloudLogin()) return;
  refreshingBadges = true;
  const token = chatEndpoint().token;
  try {
    const data = await api<{channels?: ChatChannel[]}>("/api/v1/chat/channels",
      {cache:"no-store", signal:AbortSignal.timeout(8000), skipAuthPrompt:true});
    if (token !== chatEndpoint().token || !Array.isArray(data.channels)) return;
    const byId = new Map(data.channels.map(ch => [ch.id, ch]));
    const channels = useChatStore.getState().channels.map(ch => {
      const fresh = byId.get(ch.id);
      if (!fresh || (fresh.lastSeqId || 0) < (ch.lastSeqId || 0) ||
          (fresh.lastReadSeqId || 0) < (ch.lastReadSeqId || 0)) return ch;
      return fresh;
    });
    const totals = summarizeUnreads(channels);
    useChatStore.setState({channels, ...totals});
    syncAttentionClear(totals.unread);
  } catch { /* 暂时离线时保留当前未读状态 */ }
  finally { refreshingBadges = false; }
}

export async function markAllChatsRead() {
  const st = useChatStore.getState();
  const key = chatKey();
  for (const ch of st.channels) {
    if (chatKey() !== key) return;
    if (ch.unreadCount && ch.lastSeqId) await st.markChannelRead(ch.id, ch.lastSeqId);
  }
  await refreshChatBadges();
  if (useChatStore.getState().unread) toast.warning("还有未读消息，请检查连接或查看新消息");
}

function applyRead(read: ChatChannel) {
  const channels = useChatStore.getState().channels.map(ch => ch.id === read.id &&
    (read.lastReadSeqId || 0) >= (ch.lastReadSeqId || 0) &&
    (read.lastSeqId || 0) >= (ch.lastSeqId || 0)
    ? {...ch, lastReadSeqId: read.lastReadSeqId, unreadCount: read.unreadCount, hasMentionUnread: read.hasMentionUnread} : ch);
  const totals = summarizeUnreads(channels);
  useChatStore.setState({channels, ...totals});
  syncAttentionClear(totals.unread);
}

// 独立聊天窗口与主窗口各自持有一份状态。仅在服务端确认已读后通知其他窗口。
if (typeof window !== "undefined") {
  window.addEventListener("storage", (e) => {
    if (!e.key?.startsWith(chatKey()) || !useConn.getState().token || chatNeedsCloudLogin()) return;
    if (e.key === chatKey() + "read" && e.newValue) {
      try {
        applyRead(JSON.parse(e.newValue));
        return;
      } catch { /* 兼容旧窗口 */ }
    }
    void useChatStore.getState().bootstrap();
  });
}

function summarizeUnreads(channels: ChatChannel[]): { unread: number; hasMention: boolean } {
  let unread = 0;
  let hasMention = false;
  for (const ch of channels) {
    if (chatFlag(ch.id, "muted")) continue;
    unread += Number(ch.unreadCount || 0);
    if (ch.hasMentionUnread) hasMention = true;
  }
  return { unread, hasMention };
}

function syncAttentionClear(unread: number) {
  if (unread <= 0) {
    postDesktopShellMessage({ type: "chat_clear_attention" });
  }
}

function currentRoleBadge(): string {
  const m = useSession.getState().membership;
  return (m && m.plan && m.plan.name) || "创作者";
}

function cleanupVoiceRecorder() {
  if (recRuntime.timer) {
    window.clearInterval(recRuntime.timer);
    recRuntime.timer = null;
  }
  if (recRuntime.speechRec) {
    try {
      recRuntime.speechRec.stop();
    } catch {
      /* ignore */
    }
    recRuntime.speechRec = null;
  }
  if (recRuntime.stream) {
    recRuntime.stream.getTracks().forEach((t) => t.stop());
    recRuntime.stream = null;
  }
  recRuntime.recorder = null;
  useChatStore.setState({ recording: { active: false, elapsedSec: 0 } });
}

function appendUniqueMessage(list: ChatMessage[] | undefined, msg: ChatMessage): ChatMessage[] {
  const cur = list || [];
  if (cur.some((x) => x.id === msg.id)) return cur;
  return [...cur, msg];
}

/** 跳转到对应频道并聚焦聊天界面 */
/** 桌面端主窗口：聊天统一在独立的任务栏窗口里打开 */
export function prefersStandaloneChatWindow(): boolean {
  return isInDesktopShell() && useRoute.getState().form === "main";
}

async function focusAndSwitchToChannel(channelId: string) {
  if (prefersStandaloneChatWindow()) {
    openStandaloneChat(channelId);
    return;
  }
  await useChatStore.getState().switchChannel(channelId);
  const route = useRoute.getState();
  if (route.form === "main") {
    const focused = useWindows.getState().focusedId;
    if (focused !== "team-chat" && !useUi.getState().chatDrawerOpen) {
      navigate("team-chat");
    }
  }
}

/** 新消息提醒：任何人发来的消息都在右上角横幅显示发送人与内容；@我 / 私聊额外推送桌面通知 */
function notifyStrongChatAlert(msg: ChatMessage, forceMention = false) {
  const myId = chatUserId();
  if (msg.senderId === myId || chatFlag(msg.channelId, "muted") ||
      (msg.channelId === "group:all" && chatFlag(msg.channelId, "left") && !useChatStore.getState().lobbyMembership)) return;
  const isMentioned = forceMention || mentionsMe(msg, myId);
  const isDM = String(msg.channelId || "").startsWith("dm:");
  if (!markNotifiedOnce(msg.id)) return;

  const activelyReading = isActivelyReadingChannel(msg.channelId);
  const preview = messagePreviewText(msg);
  const sender = msg.displayName || "好友";
  const ch = useChatStore.getState().channels.find((c) => c.id === msg.channelId);
  const where = isDM ? "私聊" : ch?.name || "群聊";

  if (!activelyReading) {
    useChatNotifier.getState().push({
      channelId: msg.channelId,
      sender,
      where,
      preview: preview.slice(0, 80),
      mention: isMentioned,
    });
  }

  if (!isMentioned && !isDM) return;
  const alertTitle = isMentioned ? `${sender} 在「${where}」@了你` : `${sender} 发来私聊消息`;
  const unfocused = typeof document !== "undefined" && (document.hidden || !document.hasFocus());
  if (!activelyReading || unfocused) {
    postDesktopShellMessage({
      type: "chat_attention",
      reason: isMentioned ? "mention" : "dm",
      badge: isMentioned ? `${sender} @了你` : `${sender} 私聊你`,
    });
    postDesktopShellMessage({
      type: "chat_toast",
      title: alertTitle,
      preview: `${sender}：${preview.slice(0, 64)}`,
      channelId: msg.channelId,
      themeId: usePrefs.getState().legacyThemeId(),
    });
  }
}

setChatBannerOpenHandler((channelId) => {
  void focusAndSwitchToChannel(channelId);
});

function extractExplicitMentionIds(text: string): string[] {
  const ids: string[] = [];
  const re = /@[^\s@()（）]{1,32}\(([^)\s]{1,64})\)/g;
  let m: RegExpExecArray | null;
  while ((m = re.exec(text))) {
    if (m[1] && !ids.includes(m[1])) ids.push(m[1]);
  }
  return ids;
}

/* ============================================================================
   Zustand Store
   ============================================================================ */
export const useChatStore = create<ChatStore>((set, get) => ({
  wsStatus: "disconnected",
  unread: 0,
  hasMention: false,

  lobbyMembership: false,
  channels: [],
  contacts: [],
  selfProfile: null,
  bootstrapped: false,

  friends: [],
  incomingRequests: [],
  outgoingRequests: [],
  lanPeers: [],
  lanStatus: null,
  loadingLan: false,

  activeChannelId: useRoute.getState().initialChannelId || "group:all",
  messagesByChannel: {},
  hasMoreByChannel: {},
  loadingChannel: false,
  loadingOlder: false,
  channelError: "",
  channelQuery: "",

  nearBottom: true,
  belowNewCount: 0,
  belowHasMention: false,
  scrollToBottomNonce: 0,
  highlightRequest: null,

  draftByChannel: {},
  replyTo: null,
  pendingAttachment: null,
  sendFailure: null,
  sending: false,

  playingVoiceId: "",
  voiceProgress: 0,
  expandedTranscripts: {},
  recording: { active: false, elapsedSec: 0 },

  diceStage: null,
  membersOpen: true,
  dialog: null,

  bootstrap: async (opts = {}) => {
    try {
      const session = chatEndpoint().token;
      const before = get().channels;
      const data = await api<{ lobbyMembership?: boolean; channels?: ChatChannel[]; contacts?: ChatProfile[]; profile?: ChatProfile | null }>(
        "/api/v1/chat/channels",
        { skipAuthPrompt: true }
      );
      if (session !== chatEndpoint().token) return;
      const channels = (data.channels || []).filter(c =>
        c.id !== "group:all" || data.lobbyMembership || !chatFlag(c.id, "left")).map(c => {
          if (before === get().channels) return c;
          const live = get().channels.find(ch => ch.id === c.id);
          return live && ((live.lastReadSeqId || 0) > (c.lastReadSeqId || 0) ||
            (live.lastSeqId || 0) > (c.lastSeqId || 0)) ? live : c;
        });
      const contacts = data.contacts || [];
      const selfProfile = data.profile || null;
      const curActive = opts.preferredChannelId || get().activeChannelId;
      const nextActive =
        channels.some((c) => c.id === curActive)
          ? curActive
          : channels[0]?.id || "";
      const totals = summarizeUnreads(channels);
      set({
        channels,
        contacts,
        lobbyMembership: !!data.lobbyMembership,
        selfProfile,
        activeChannelId: nextActive,
        unread: totals.unread,
        hasMention: totals.hasMention,
        bootstrapped: true,
      });
      syncAttentionClear(totals.unread);
      // 同步拉取个人好友列表与好友申请（静默容错）
      void Promise.allSettled([
        get().refreshFriends(),
        get().refreshFriendRequests(),
        get().refreshLanPeers({ silent: true }),
      ]);
    } catch {
      /* 静默失败：例如尚未登录或离线 */
    }
  },

  connectRealtime: () => {
    if (chatNeedsCloudLogin()) return;
    const health = useSession.getState().health;
    const tok = useConn.getState().token;
    if (health && health.authRequired && !tok) return;
    const ep = chatEndpoint();
    const identity = `${ep.base}|${ep.token}|${chatUserId()}`;
    if (socketHandle) {
      const ws = socketHandle.socket();
      if (socketIdentity === identity && ws && (ws.readyState === WebSocket.OPEN || ws.readyState === WebSocket.CONNECTING)) {
        return;
      }
      socketHandle.close();
      socketHandle = null;
      if (socketIdentity && socketIdentity !== identity) {
        hasEverOpenedSocket = false;
        set({ messagesByChannel: {}, hasMoreByChannel: {}, replyTo: null, sendFailure: null });
      }
    }
    socketIdentity = identity;

    set({ wsStatus: "connecting" });
    socketHandle = createSocket("/ws/chat", {
      pingMs: 25000,
      reconnect: true,
      onOpen: () => {
        const isReconnect = hasEverOpenedSocket;
        hasEverOpenedSocket = true;
        set({ wsStatus: "connected" });
        if (isReconnect) {
          void get()
            .bootstrap()
            .then(() => {
              const chId = get().activeChannelId;
              if (chId) return get().loadChannelMessages(chId, { silent: true });
              return undefined;
            });
        }
      },
      onClose: () => {
        set({ wsStatus: "disconnected" });
      },
      onMessage: async (data: any) => {
        if (!data || typeof data !== "object") return;

        if (data.type === "chat_read" && data.channel) {
          applyRead(data.channel);
          return;
        }
        if (data.type === "auth_revoked") {
          // 撤销通知属于建立此 WebSocket 的旧会话，不能清掉改密后新签发的凭证。
          for (let n = 0; n < 450 && passwordChangePending(); n++) {
            await new Promise(resolve => setTimeout(resolve, 100));
          }
          if (socketIdentity !== identity || chatEndpoint().token !== ep.token) return;
          if (!ep.cloud) {
            const saved = JSON.parse(localStorage.getItem(STORAGE_CONN_KEY) || "null");
            if (saved?.token && saved.token !== ep.token && saved.user?.id === useConn.getState().user?.id) {
              useConn.setState({token:saved.token,user:saved.user});
              get().connectRealtime();
              return;
            }
          }
          toast.warning(AUTH_EXPIRED_MESSAGE);
          get().disconnectRealtime();
          useConn.getState().clearAuth();
          useUi.getState().openLogin(AUTH_EXPIRED_MESSAGE);
          return;
        }

        if (data.type === "chat_presence" && data.profile) {
          const p: ChatProfile = data.profile;
          const myId = chatUserId();
          set((s) => {
            const exists = s.contacts.some((c) => c.userId === p.userId);
            const contacts = exists
              ? s.contacts.map((c) => (c.userId === p.userId ? p : c))
              : [...s.contacts, p];
            const channels = s.channels.map((ch) =>
              ch.kind === "direct" && ch.peerUserId === p.userId
                ? { ...ch, peerOnline: p.online, name: p.displayName || ch.name }
                : ch
            );
            return {
              contacts,
              channels,
              selfProfile: p.userId === myId ? p : s.selfProfile,
            };
          });
          return;
        }

        if (data.type === "chat_group_updated") {
          await get().bootstrap();
          return;
        }

        if (data.type === "chat_friend_request") {
          await get().refreshFriendRequests();
          const fromName = data.request?.fromName || "新朋友";
          toast.info(`${fromName} 请求添加你为好友`, { title: "收到好友申请" });
          return;
        }

        if (data.type === "chat_friend_updated") {
          await Promise.allSettled([get().refreshFriends(), get().refreshFriendRequests(), get().bootstrap()]);
          if (data.action === "accepted") {
            toast.success("好友已添加成功，可以开始私聊或拉群啦");
          }
          return;
        }

        if (data.type === "chat_burst_done" && data.channelId === get().activeChannelId) {
          await get().loadChannelMessages(get().activeChannelId, { silent: true });
          return;
        }

        if (data.type === "chat_recall" && data.messageId) {
          const chId: string = data.channelId || get().activeChannelId;
          set((s) => {
            const list = s.messagesByChannel[chId];
            if (!list) return s;
            const nextList = list.map((m) => {
              if (m.id !== data.messageId) return m;
              const recalledTxt =
                data.text ||
                (data.recalledBy
                  ? `${data.recalledBy} 撤回了一条消息`
                  : `${m.displayName || "成员"} 撤回了一条消息`);
              return {
                ...m,
                recalled: true,
                recalledBy: data.recalledBy || "",
                text: recalledTxt,
                mediaKind: "",
                mediaUrl: "",
                transcript: "",
                replyPreview: null,
              };
            });
            const recalled = nextList.find((m) => m.id === data.messageId);
            if (recalled) void archiveRecall(recalled);
            return {
              messagesByChannel: { ...s.messagesByChannel, [chId]: nextList },
            };
          });
          return;
        }

        if (data.type === "chat_mention" && data.message) {
          notifyStrongChatAlert(data.message as ChatMessage, true);
          return;
        }

        if (data.type === "chat_message" && data.message) {
          const msg: ChatMessage = data.message;
          if (msg.channelId === "group:all" && !get().lobbyMembership && chatFlag(msg.channelId, "left")) return;
          archiveMessages([msg]);
          const myId = chatUserId();
          const fromMe = msg.senderId === myId;
          const isMentioned = !fromMe && mentionsMe(msg, myId);

          if (!get().channels.some((c) => c.id === msg.channelId)) {
            await get().bootstrap();
          }

          const stateNow = get();
          const isActiveCh = msg.channelId === stateNow.activeChannelId;
          const activelyReading = isActivelyReadingChannel(msg.channelId);
          const autoFollow = fromMe || stateNow.nearBottom;

          set((s) => {
            const hasCache = Object.prototype.hasOwnProperty.call(s.messagesByChannel, msg.channelId);
            const nextMsgsByCh =
              hasCache || isActiveCh
                ? {
                    ...s.messagesByChannel,
                    [msg.channelId]: appendUniqueMessage(s.messagesByChannel[msg.channelId], msg),
                  }
                : s.messagesByChannel;

            const shouldAddUnread = !fromMe && (!activelyReading || !autoFollow);
            const channels = s.channels.map((ch) => {
              if (ch.id !== msg.channelId || msg.seqId <= (ch.lastReadSeqId || 0)) return ch;
              return {
                ...ch,
                lastSeqId: Math.max(ch.lastSeqId || 0, msg.seqId),
                lastPreview: messagePreviewText(msg),
                lastMessageAt: msg.createdAt,
                unreadCount: shouldAddUnread ? Number(ch.unreadCount || 0) + 1 : ch.unreadCount,
                hasMentionUnread: shouldAddUnread && isMentioned ? true : ch.hasMentionUnread,
              };
            });
            const totals = summarizeUnreads(channels);

            let belowNewCount = s.belowNewCount;
            let belowHasMention = s.belowHasMention;
            let scrollToBottomNonce = s.scrollToBottomNonce;

            if (isActiveCh) {
              if (autoFollow) {
                scrollToBottomNonce = s.scrollToBottomNonce + 1;
              } else {
                belowNewCount = s.belowNewCount + 1;
                if (isMentioned) belowHasMention = true;
              }
            }

            return {
              messagesByChannel: nextMsgsByCh,
              channels,
              unread: totals.unread,
              hasMention: totals.hasMention,
              belowNewCount,
              belowHasMention,
              scrollToBottomNonce,
            };
          });

          if (isActiveCh && activelyReading && autoFollow && !fromMe) {
            void get().markChannelRead(msg.channelId, msg.seqId);
          }

          notifyStrongChatAlert(msg, false);
        }
      },
    });
  },

  disconnectRealtime: () => {
    if (socketHandle) {
      socketHandle.close();
      socketHandle = null;
    }
    socketIdentity = "";
    hasEverOpenedSocket = false;
    set({ wsStatus: "disconnected" });
  },

  switchChannel: async (channelId, opts = {}) => {
    if (!channelId) return;
    set((s) => ({
      activeChannelId: channelId,
      channelQuery: "",
      replyTo: null,
      sendFailure: s.sendFailure && s.sendFailure.channelId === channelId ? s.sendFailure : null,
      belowNewCount: 0,
      belowHasMention: false,
      nearBottom: true,
      scrollToBottomNonce: s.scrollToBottomNonce + 1,
    }));

    const msgs = await get().loadChannelMessages(channelId);
    const seq = newestVisibleSeq(msgs, get().channels.find(c => c.id === channelId));
    if (seq && !get().channelError && get().activeChannelId === channelId && (isActivelyReadingChannel(channelId) || opts.focusSurface)) {
      await get().markChannelRead(channelId, seq);
    }
  },

  openDirectChat: async (targetUserId) => {
    if (!targetUserId || targetUserId === chatUserId()) return;
    try {
      const res = await api.post<{ channelId: string }>("/api/v1/chat/dm/open", { targetUserId });
      await get().bootstrap({ preferredChannelId: res.channelId });
      await get().switchChannel(res.channelId, { focusSurface: true });
    } catch (e) {
      toast.error(errMsg(e));
    }
  },

  loadChannelMessages: async (channelId, opts = {}) => {
    if (!channelId) return [];
    const query = opts.query !== undefined ? opts.query : channelId === get().activeChannelId ? get().channelQuery : "";
    const isActive = channelId === get().activeChannelId;
    if (isActive && !opts.silent) {
      set({ loadingChannel: true, channelError: "" });
    }
    try {
      // 服务器只临时中转最近的消息；更早的记录在本机
      const [res, local] = await Promise.all([
        api<{ messages?: ChatMessage[] }>(
          `/api/v1/chat/messages${qs({ channelId, limit: PAGE_SIZE, q: query || undefined })}`
        ).catch((e) => {
          if (!query) throw e;
          return { messages: [] as ChatMessage[] };
        }),
        archiveQuery(channelId, { limit: PAGE_SIZE, q: query || undefined }),
      ]);
      const fromServer = res.messages || [];
      if (!query) archiveMessages(fromServer);
      const msgs = mergeMessages(fromServer, local.messages).slice(-Math.max(PAGE_SIZE, fromServer.length));
      const more = !query && (fromServer.length >= PAGE_SIZE || local.hasMore);
      set((s) => ({
        messagesByChannel: { ...s.messagesByChannel, [channelId]: msgs },
        hasMoreByChannel: { ...s.hasMoreByChannel, [channelId]: more },
        loadingChannel: channelId === s.activeChannelId ? false : s.loadingChannel,
        channelError: channelId === s.activeChannelId ? "" : s.channelError,
        scrollToBottomNonce:
          channelId === s.activeChannelId && !opts.silent ? s.scrollToBottomNonce + 1 : s.scrollToBottomNonce,
      }));
      return msgs;
    } catch (e) {
      if (channelId === get().activeChannelId) {
        set({ loadingChannel: false, channelError: errMsg(e) });
      }
      return get().messagesByChannel[channelId] || [];
    }
  },

  loadOlderMessages: async (channelId) => {
    const st = get();
    if (st.loadingOlder || st.channelQuery || !st.hasMoreByChannel[channelId]) return 0;
    const current = st.messagesByChannel[channelId] || [];
    if (current.length === 0) return 0;
    const oldestSeq = current[0].seqId;
    if (!oldestSeq || oldestSeq <= 1) {
      set((s) => ({ hasMoreByChannel: { ...s.hasMoreByChannel, [channelId]: false } }));
      return 0;
    }

    set({ loadingOlder: true });
    try {
      const [res, local] = await Promise.all([
        api<{ messages?: ChatMessage[] }>(
          `/api/v1/chat/messages${qs({ channelId, beforeSeq: oldestSeq, limit: PAGE_SIZE })}`
        ).catch(() => ({ messages: [] as ChatMessage[] })),
        archiveQuery(channelId, { beforeSeq: oldestSeq, limit: PAGE_SIZE }),
      ]);
      archiveMessages(res.messages || []);
      const older = mergeMessages(res.messages || [], local.messages).slice(-PAGE_SIZE);
      const hasMore = (res.messages || []).length >= PAGE_SIZE || local.hasMore;
      let prependedCount = 0;
      set((s) => {
        const latestList = s.messagesByChannel[channelId] || [];
        const existingIds = new Set(latestList.map((x) => x.id));
        const freshOlder = older.filter((x) => !existingIds.has(x.id));
        prependedCount = freshOlder.length;
        return {
          loadingOlder: false,
          hasMoreByChannel: { ...s.hasMoreByChannel, [channelId]: hasMore },
          messagesByChannel:
            freshOlder.length > 0
              ? { ...s.messagesByChannel, [channelId]: [...freshOlder, ...latestList] }
              : s.messagesByChannel,
        };
      });
      return prependedCount;
    } catch {
      set({ loadingOlder: false });
      return 0;
    }
  },

  setChannelQuery: async (q) => {
    const trimmed = q.trim();
    set({ channelQuery: trimmed });
    await get().loadChannelMessages(get().activeChannelId, { query: trimmed });
  },

  markChannelRead: async (channelId, seqId = 0) => {
    if (!channelId) return;
    set((s) => {
      const channels = s.channels.map((ch) => {
        if (ch.id !== channelId || (seqId > 0 && seqId < (ch.lastSeqId || 0))) return ch;
        return {
          ...ch,
          unreadCount: 0,
          hasMentionUnread: false,
          lastReadSeqId: seqId > (ch.lastReadSeqId || 0) ? seqId : ch.lastReadSeqId,
        };
      });
      const totals = summarizeUnreads(channels);
      syncAttentionClear(totals.unread);
      return {
        channels,
        unread: totals.unread,
        hasMention: totals.hasMention,
        belowNewCount: channelId === s.activeChannelId ? 0 : s.belowNewCount,
        belowHasMention: channelId === s.activeChannelId ? false : s.belowHasMention,
      };
    });
    try {
      const key = chatKey();
      const {channel} = await api.post<{channel:ChatChannel}>("/api/v1/chat/read", { channelId, seqId }, { skipAuthPrompt: true });
      if (key !== chatKey() || !channel) return;
      applyRead(channel);
      const {id, lastReadSeqId, lastSeqId, unreadCount, hasMentionUnread} = channel;
      localStorage.setItem(key + "read", JSON.stringify({id, lastReadSeqId, lastSeqId, unreadCount, hasMentionUnread}));
    } catch {
      await get().bootstrap();
    }
  },

  markActiveChannelReadIfVisible: () => {
    const st = get();
    const chId = st.activeChannelId;
    if (!chId || !isActivelyReadingChannel(chId)) return;
    if (!st.nearBottom || st.channelError || st.channelQuery || st.loadingChannel) return;
    const ch = st.channels.find((c) => c.id === chId);
    const list = st.messagesByChannel[chId] || [];
    const last = list[list.length - 1];
    if ((ch && Number(ch.unreadCount || 0) > 0) || st.belowNewCount > 0) {
      const seq = newestVisibleSeq(list, ch);
      if (seq) void st.markChannelRead(chId, seq);
    }
  },

  setNearBottom: (v) => {
    const prev = get().nearBottom;
    if (prev !== v) set({ nearBottom: v });
    if (v && (get().belowNewCount > 0 || (get().channels.find((c) => c.id === get().activeChannelId)?.unreadCount || 0) > 0)) {
      const st = get();
      const chId = st.activeChannelId;
      const list = st.messagesByChannel[chId] || [];
      const last = list[list.length - 1];
      set({ belowNewCount: 0, belowHasMention: false });
      st.markActiveChannelReadIfVisible();
    }
  },

  requestScrollToBottom: () => {
    const st = get();
    const chId = st.activeChannelId;
    const list = st.messagesByChannel[chId] || [];
    const last = list[list.length - 1];
    set({
      nearBottom: true,
      belowNewCount: 0,
      belowHasMention: false,
      scrollToBottomNonce: st.scrollToBottomNonce + 1,
    });
    if (last && isActivelyReadingChannel(chId)) {
      void st.markChannelRead(chId, last.seqId);
    }
  },

  requestJumpToMessage: (msgId) => {
    if (!msgId) return;
    const list = get().messagesByChannel[get().activeChannelId] || [];
    if (!list.some((m) => m.id === msgId)) {
      toast.info("原引用消息在更早历史中，向上滚动即可自动加载");
      return;
    }
    set({ highlightRequest: { msgId, nonce: Date.now() } });
  },

  setDraft: (channelId, text) => {
    set((s) => ({
      draftByChannel: { ...s.draftByChannel, [channelId]: text },
    }));
  },

  appendToDraft: (token) => {
    const chId = get().activeChannelId;
    set((s) => ({
      draftByChannel: { ...s.draftByChannel, [chId]: (s.draftByChannel[chId] || "") + token },
    }));
  },

  setReplyTo: (target) => set({ replyTo: target }),

  stageAttachment: (file) => {
    if (!file) return;
    if (file.size > MAX_ATTACHMENT_BYTES) {
      toast.warning("单文件附件不能超过 32MB");
      return;
    }
    set({ pendingAttachment: { file, name: file.name || "附件", size: file.size } });
  },

  clearAttachment: () => set({ pendingAttachment: null }),
  clearSendFailure: () => set({ sendFailure: null }),

  sendRichMessage: async (payload, opts = {}) => {
    const st = get();
    const channelId = payload.channelId || st.activeChannelId;
    const clientMsgId = payload.clientMsgId || makeClientMsgId();
    const self = st.selfProfile;
    const user = chatUser();
    const body = {
      channelId,
      clientMsgId,
      displayName: (self && self.displayName) || (user && user.displayName) || "本机创作者",
      roleBadge: currentRoleBadge(),
      text: payload.text || "",
      replyToId: !opts.preserveReply && st.replyTo ? st.replyTo.id : "",
      mentionUserIds: payload.mentionUserIds || [],
      mentionAll: Boolean(payload.mentionAll),
      mediaKind: payload.mediaKind || "",
      mediaFileId: payload.mediaFileId || "",
      mediaUrl: payload.mediaUrl || "",
      mediaName: payload.mediaName || "",
      mediaDuration: payload.mediaDuration || 0,
      transcript: payload.transcript || "",
      stickerCode: payload.stickerCode || "",
    };

    let res: { message?: ChatMessage };
    try {
      res = await api.post("/api/v1/chat/messages", body);
    } catch (firstErr: any) {
      if (/Failed to fetch|NetworkError/i.test(String(firstErr?.message || ""))) {
        res = await api.post("/api/v1/chat/messages", body);
      } else {
        throw firstErr;
      }
    }

    if (!opts.preserveReply) {
      set({ replyTo: null });
    }

    if (res && res.message) {
      const m = res.message;
      archiveMessages([m]);
      set((s) => {
        const nextList = appendUniqueMessage(s.messagesByChannel[m.channelId], m);
        const channels = s.channels.map((ch) =>
          ch.id === m.channelId
            ? { ...ch, lastSeqId: m.seqId, lastPreview: messagePreviewText(m), lastMessageAt: m.createdAt }
            : ch
        );
        return {
          channels,
          messagesByChannel: { ...s.messagesByChannel, [m.channelId]: nextList },
          scrollToBottomNonce: m.channelId === s.activeChannelId ? s.scrollToBottomNonce + 1 : s.scrollToBottomNonce,
        };
      });
    }
    return res;
  },

  submitComposer: async () => {
    const st = get();
    if (st.sending) return false;
    const channelId = st.activeChannelId;
    const rawDraft = st.draftByChannel[channelId] || "";
    const txt = rawDraft.trim();
    const staged = st.pendingAttachment;
    if (!txt && !staged) return false;

    if (isSpoofedDiceText(txt)) {
      toast.warning("骰子结果不能复制或手动输入伪造，请点击工具栏「骰子」投掷");
      return false;
    }

    set({ sending: true, sendFailure: null });
    try {
      if (staged && staged.file) {
        await get().uploadAndSendFile(staged.file);
        set({ pendingAttachment: null });
      }
      if (txt) {
        const isDM = isDirectChannel(channelId, get().channels);
        const mentionIds = isDM ? [] : extractExplicitMentionIds(txt);
        await get().sendRichMessage({
          channelId,
          text: txt,
          mentionUserIds: mentionIds,
          mentionAll: !isDM && (txt.includes("@所有人") || txt.includes("@全员")),
        });
        set((s) => ({
          draftByChannel: { ...s.draftByChannel, [channelId]: "" },
        }));
      }
      set({ sending: false });
      return true;
    } catch (e) {
      // 发送失败：完整保留草稿与待发附件，供一键重试
      set({
        sending: false,
        sendFailure: { error: errMsg(e) || "网络异常", channelId },
      });
      toast.error("发送失败，草稿与待发附件已为您完整保留，可点击重试");
      return false;
    }
  },

  retryFailedSend: async () => {
    const fail = get().sendFailure;
    if (!fail) return false;
    if (fail.channelId && fail.channelId !== get().activeChannelId) {
      await get().switchChannel(fail.channelId);
    }
    return get().submitComposer();
  },

  /** 铁律：单击常用表情直接独立发送，绝不清空输入框草稿或暂存附件 */
  sendQuickText: async (text) => {
    if (!text) return;
    try {
      await get().sendRichMessage(
        { channelId: get().activeChannelId, text },
        { preserveReply: false }
      );
    } catch (e) {
      toast.error(`表情发送失败：${errMsg(e)}`);
    }
  },

  /** 铁律：单击自定义/内置贴纸直接独立发送，绝不清空输入框草稿或暂存附件 */
  sendSticker: async (opts) => {
    try {
      await get().sendRichMessage(
        {
          channelId: get().activeChannelId,
          mediaKind: "sticker",
          stickerCode: opts.code || "",
          mediaUrl: opts.url || "",
          mediaName: opts.label || "表情",
          text: `[表情] ${opts.label || opts.code || "贴纸"}`,
        },
        { preserveReply: false }
      );
    } catch (e) {
      toast.error(`表情发送失败：${errMsg(e)}`);
    }
  },

  uploadAndSendFile: async (file, requestedKind = "", durationOverride = 0, transcript = "") => {
    if (!file) return;
    if (file.size > MAX_ATTACHMENT_BYTES) {
      toast.warning("单文件大小不能超过 32MB");
      return;
    }
    const channelId = get().activeChannelId;
    const dur = durationOverride > 0 ? durationOverride : await probeMediaDurationSeconds(file);
    const fd = new FormData();
    fd.append("file", file, file.name || "paste.png");
    fd.append("channelId", channelId);
    if (requestedKind) fd.append("mediaKind", requestedKind);
    if (dur > 0) fd.append("duration", String(dur));
    if (transcript) fd.append("transcript", transcript);

    const data = await api.post<{ media: any }>("/api/v1/chat/media/upload", fd);
    const meta = data.media;
    await get().sendRichMessage({
      channelId,
      mediaKind: meta.mediaKind,
      mediaFileId: meta.fileId,
      mediaUrl: meta.url,
      mediaName: meta.originalName,
      mediaDuration: meta.durationSec || dur,
      transcript: meta.transcript || transcript,
      text:
        meta.mediaKind === "video"
          ? `[视频] ${meta.originalName}`
          : meta.mediaKind === "voice"
          ? "[语音]"
          : "[图片]",
    });
  },

  recallMessage: async (messageId) => {
    try {
      await api.post("/api/v1/chat/recall", { messageId });
      toast.success("消息已撤回");
    } catch (e) {
      toast.error(errMsg(e));
    }
  },

  rollDice: async () => {
    const channelId = get().activeChannelId;
    if (isDirectChannel(channelId, get().channels)) {
      toast.warning("1v1 私聊不支持掷骰子，请切换至群聊使用");
      return;
    }
    if (get().diceStage?.rolling) return;
    if (diceAnimTimer) window.clearInterval(diceAnimTimer);
    if (diceHideTimer) window.clearTimeout(diceHideTimer);

    let step = 0;
    set({ diceStage: { rolling: true, face: 1, finalValue: null } });
    diceAnimTimer = window.setInterval(() => {
      step++;
      const face = ((step * 5 + Math.floor(Math.random() * 6)) % 6) + 1;
      set((s) => (s.diceStage ? { diceStage: { ...s.diceStage, face } } : s));
    }, 40);

    try {
      const [res] = await Promise.all([
        api.post<{ message?: ChatMessage }>("/api/v1/chat/dice", {
          channelId,
          clientMsgId: makeClientMsgId(),
          roleBadge: currentRoleBadge(),
        }),
        new Promise((r) => window.setTimeout(r, 480)),
      ]);
      if (diceAnimTimer) {
        window.clearInterval(diceAnimTimer);
        diceAnimTimer = null;
      }
      const finalVal = (res && res.message && res.message.diceValue) || 6;
      set({ diceStage: { rolling: false, face: finalVal, finalValue: finalVal } });
      diceHideTimer = window.setTimeout(() => {
        set({ diceStage: null });
      }, 900);

      if (res && res.message) {
        const m = res.message;
        set((s) => ({
          messagesByChannel: {
            ...s.messagesByChannel,
            [m.channelId]: appendUniqueMessage(s.messagesByChannel[m.channelId], m),
          },
          scrollToBottomNonce: m.channelId === s.activeChannelId ? s.scrollToBottomNonce + 1 : s.scrollToBottomNonce,
        }));
      }
    } catch (e) {
      if (diceAnimTimer) {
        window.clearInterval(diceAnimTimer);
        diceAnimTimer = null;
      }
      set({ diceStage: null });
      toast.error(errMsg(e));
    }
  },

  triggerBurstTest: async () => {
    const channelId = get().activeChannelId;
    try {
      const t0 = performance.now();
      await api.post("/api/v1/chat/burst", { channelId, count: 2000 });
      await get().loadChannelMessages(channelId);
      toast.success(`2,000 条消息写入完成 (${(performance.now() - t0).toFixed(1)} ms)`);
    } catch (e) {
      toast.error(errMsg(e));
    }
  },

  toggleVoicePlay: (msgId, rawUrl) => {
    const url = chatMediaUrl(rawUrl);
    if (!url) return;
    if (activeAudio) {
      activeAudio.pause();
      activeAudio = null;
      const prevId = get().playingVoiceId;
      set({ playingVoiceId: "", voiceProgress: 0 });
      if (prevId === msgId) return;
    }

    const audio = new Audio(url);
    activeAudio = audio;
    set({ playingVoiceId: msgId, voiceProgress: 8 });

    audio.ontimeupdate = () => {
      if (!audio.duration || !Number.isFinite(audio.duration)) return;
      const pct = Math.min(100, Math.max(5, Math.round((audio.currentTime / audio.duration) * 100)));
      if (get().playingVoiceId === msgId) set({ voiceProgress: pct });
    };
    const finish = () => {
      if (get().playingVoiceId === msgId) {
        activeAudio = null;
        set({ playingVoiceId: "", voiceProgress: 0 });
      }
    };
    audio.onended = finish;
    audio.onerror = () => {
      finish();
      toast.error("语音加载失败");
    };
    audio.play().catch(() => finish());
  },

  toggleVoiceTranscript: (msgId) => {
    set((s) => ({
      expandedTranscripts: {
        ...s.expandedTranscripts,
        [msgId]: !s.expandedTranscripts[msgId],
      },
    }));
  },

  toggleVoiceRecording: async () => {
    if (get().recording.active) {
      const elapsedSec = Math.max(1, Number(((Date.now() - recRuntime.startedAt) / 1000).toFixed(1)));
      const capturedTranscript = recRuntime.transcript || "";
      const recorder = recRuntime.recorder;
      const chunks = recRuntime.chunks;
      cleanupVoiceRecorder();
      if (!recorder) return;
      await new Promise<void>((resolve) => {
        recorder.onstop = () => resolve();
        try {
          recorder.stop();
        } catch {
          resolve();
        }
      });
      if (chunks.length === 0) return;
      const blob = new Blob(chunks, { type: "audio/webm" });
      const file = new File([blob], `语音消息_${Date.now()}.webm`, { type: "audio/webm" });
      try {
        await get().uploadAndSendFile(file, "voice", elapsedSec, capturedTranscript);
      } catch (e) {
        toast.error(errMsg(e));
      }
      return;
    }

    if (!navigator.mediaDevices || !navigator.mediaDevices.getUserMedia || typeof MediaRecorder === "undefined") {
      toast.info("未检测到物理麦克风，已生成内置测试语音消息发送");
      const wav = createSyntheticVoiceWavFile(2.4);
      try {
        await get().uploadAndSendFile(wav, "voice", 2.4, "收到！分集镜头已经按最新节奏调整完毕。");
      } catch (e) {
        toast.error(errMsg(e));
      }
      return;
    }

    try {
      const stream = await navigator.mediaDevices.getUserMedia({ audio: true });
      const mime = MediaRecorder.isTypeSupported("audio/webm;codecs=opus")
        ? "audio/webm;codecs=opus"
        : MediaRecorder.isTypeSupported("audio/webm")
        ? "audio/webm"
        : "";
      const recorder = mime ? new MediaRecorder(stream, { mimeType: mime }) : new MediaRecorder(stream);
      recRuntime.recorder = recorder;
      recRuntime.stream = stream;
      recRuntime.chunks = [];
      recRuntime.transcript = "";
      recRuntime.startedAt = Date.now();

      recorder.ondataavailable = (ev) => {
        if (ev.data && ev.data.size > 0) recRuntime.chunks.push(ev.data);
      };

      const w = window as any;
      const SR = w.SpeechRecognition || w.webkitSpeechRecognition;
      if (SR) {
        try {
          const sr = new SR();
          sr.lang = "zh-CN";
          sr.continuous = true;
          sr.onresult = (ev: any) => {
            let txt = "";
            for (let i = 0; i < ev.results.length; i++) {
              txt += ev.results[i][0].transcript;
            }
            recRuntime.transcript = txt.trim();
          };
          sr.start();
          recRuntime.speechRec = sr;
        } catch {
          /* ignore */
        }
      }

      recorder.start(200);
      set({ recording: { active: true, elapsedSec: 0 } });
      recRuntime.timer = window.setInterval(() => {
        const sec = Math.floor((Date.now() - recRuntime.startedAt) / 1000);
        set({ recording: { active: true, elapsedSec: sec } });
        if (sec >= 180) {
          void get().toggleVoiceRecording();
        }
      }, 250);
    } catch {
      toast.info("当前设备未接入麦克风，已使用内置测试语音回退发送");
      const wav = createSyntheticVoiceWavFile(2.4);
      try {
        await get().uploadAndSendFile(
          wav,
          "voice",
          2.4,
          "收到！本机无麦克风设备回退测试语音，点击可正常播放与展开转文字。"
        );
      } catch (e) {
        toast.error(errMsg(e));
      }
    }
  },

  cancelVoiceRecording: () => {
    const rec = recRuntime.recorder;
    cleanupVoiceRecorder();
    if (rec && rec.state !== "inactive") {
      try {
        rec.onstop = null;
        rec.stop();
      } catch {
        /* ignore */
      }
    }
    toast("已取消录音");
  },

  setMembersOpen: (v) =>
    set((s) => ({
      membersOpen: typeof v === "function" ? v(s.membersOpen) : v,
    })),

  openDialog: (d) => set({ dialog: d }),
  closeDialog: () => set({ dialog: null }),
  setSelfProfile: (p) =>
    set((s) => ({
      selfProfile: p,
      contacts: s.contacts.map((c) => (c.userId === p.userId ? p : c)),
    })),

  refreshFriends: async () => {
    try {
      const res = await api<{ friends?: FriendProfile[] }>("/api/v1/chat/friends", { skipAuthPrompt: true });
      const list = res?.friends || [];
      set({ friends: list });
      return list;
    } catch {
      return get().friends;
    }
  },

  refreshFriendRequests: async () => {
    try {
      const res = await api<{ incoming?: FriendRequest[]; outgoing?: FriendRequest[] }>(
        "/api/v1/chat/friends/requests",
        { skipAuthPrompt: true }
      );
      set({
        incomingRequests: res?.incoming || [],
        outgoingRequests: res?.outgoing || [],
      });
    } catch {
      /* ignore */
    }
  },

  refreshLanPeers: async (opts = {}) => {
    if (!opts.silent) set({ loadingLan: true });
    try {
      const res = await api<{ peers?: LANPeerView[]; status?: LANDiscoveryStatus }>("/api/v1/chat/lan-peers", {
        skipAuthPrompt: true,
      });
      set({
        lanPeers: res?.peers || [],
        lanStatus: res?.status || null,
        loadingLan: false,
      });
    } catch {
      set({ loadingLan: false });
    }
  },

  searchUsers: async (q) => {
    const trimmed = q.trim();
    if (!trimmed) return [];
    const res = await api<{ users?: UserSearchResult[]; items?: UserSearchResult[] }>(
      `/api/v1/chat/users/search${qs({ q: trimmed })}`
    );
    return res?.users || res?.items || [];
  },

  sendFriendRequest: async (input) => {
    try {
      await api.post("/api/v1/chat/friends/request", {
        targetUserId: input.targetUserId || "",
        friendCode: input.friendCode || "",
        greeting: input.greeting || "你好，想加你为花花好友",
        source: input.source || "search",
      });
      toast.success("好友申请已发送，等待对方确认");
      await Promise.allSettled([get().refreshFriendRequests(), get().refreshLanPeers({ silent: true })]);
      return true;
    } catch (e) {
      toast.error(errMsg(e));
      return false;
    }
  },

  respondFriendRequest: async (requestId, accept) => {
    try {
      const res = await api.post<{ channel?: ChatChannel }>("/api/v1/chat/friends/respond", {
        requestId,
        accept,
        action: accept ? "accept" : "reject",
      });
      toast.success(accept ? "已同意好友申请，现在可以畅聊啦" : "已拒绝该好友申请");
      await Promise.allSettled([
        get().refreshFriends(),
        get().refreshFriendRequests(),
        get().refreshLanPeers({ silent: true }),
        get().bootstrap({ preferredChannelId: accept && res?.channel?.id ? res.channel.id : undefined }),
      ]);
      if (accept && res?.channel?.id) {
        await get().switchChannel(res.channel.id, { focusSurface: true });
      }
    } catch (e) {
      toast.error(errMsg(e));
    }
  },

  removeFriend: async (friendId) => {
    try {
      await api.post("/api/v1/chat/friends/remove", { friendId });
      toast.success("已删除该好友");
      await Promise.allSettled([
        get().refreshFriends(),
        get().refreshLanPeers({ silent: true }),
        get().bootstrap(),
      ]);
    } catch (e) {
      toast.error(errMsg(e));
    }
  },

  createPersonalGroup: async (name, friendIds) => {
    const res = await api.post<{ group?: ChatChannel; channel?: ChatChannel }>("/api/v1/chat/groups/personal", {
      name,
      friendIds,
      memberIds: friendIds,
    });
    const ch = res?.channel || res?.group || null;
    if (ch?.id) {
      await get().bootstrap({ preferredChannelId: ch.id });
      await get().switchChannel(ch.id, { focusSurface: true });
    } else {
      await get().bootstrap();
    }
    return ch;
  },

  inviteFriendsToGroup: async (channelId, friendIds) => {
    const res = await api.post<{ group?: ChatChannel; channel?: ChatChannel }>("/api/v1/chat/groups/invite", {
      channelId,
      friendIds,
      memberIds: friendIds,
    });
    await get().bootstrap();
    return res?.channel || res?.group || null;
  },

  leavePersonalGroup: async (channelId) => {
    try {
      await api.post("/api/v1/chat/groups/leave", { channelId });
      toast.success("已退出该群聊");
      await get().bootstrap();
      return true;
    } catch (e) {
      toast.error(errMsg(e));
      return false;
    }
  },
}));

/** 外壳消费的公共未读 Hook（签名不可改） */
export function useChatUnread() {
  const unread = useChatStore((s) => s.unread);
  const hasMention = useChatStore((s) => s.hasMention);
  return { unread, hasMention };
}
