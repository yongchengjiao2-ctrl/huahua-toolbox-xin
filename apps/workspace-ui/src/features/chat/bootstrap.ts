import { CLOUD_SESSION_EVENT, STORAGE_CLOUD_SESSION_KEY, chatNeedsCloudLogin, cloudChatRoute, saveCloudChatUser } from "@/core/conn";
import { onDesktopMessage, openStandaloneChat } from "@/core/desktop";
import { navigate, useRoute } from "@/core/router";
import { onWorkspaceReady } from "@/core/session";
import { setChatOpenInterceptor, useUi } from "@/core/ui-store";
import { useWindows } from "@/core/window";
import { chatFlag, refreshChatBadges, prefersStandaloneChatWindow, useChatStore } from "./store";

let listenersBound = false;

/** 聊天里的“我”是官网账号：旧版本记下的官网会话没有账号信息时补拉一次。 */
async function ensureCloudChatUser() {
  const r = cloudChatRoute();
  if (!r || (r.user && r.user.id)) return;
  try {
    const res = await fetch(`${r.base}/api/v1/auth/me`, { headers: { Authorization: `Bearer ${r.token}` }, cache: "no-store" });
    if (!res.ok) return;
    const data = await res.json();
    if (data?.user?.id && cloudChatRoute()?.token === r.token) saveCloudChatUser(data.user);
  } catch {
    /* 官网暂时不可达：下次打开聊天再补 */
  }
}

async function startChat(preferredChannelId?: string) {
  await ensureCloudChatUser();
  const store = useChatStore.getState();
  if (chatNeedsCloudLogin()) {
    // 不再显示本机里的旧聊天数据，界面提示重新登录
    store.disconnectRealtime();
    useChatStore.setState({
      channels: [],
      contacts: [],
      selfProfile: null,
      friends: [],
      incomingRequests: [],
      outgoingRequests: [],
      lanPeers: [],
      messagesByChannel: {},
      unread: 0,
      hasMention: false,
      bootstrapped: false,
    });
    return;
  }
  store.connectRealtime();
  await store.bootstrap({ preferredChannelId });
}

function bindGlobalChatListeners() {
  if (listenersBound) return;
  listenersBound = true;

  // 监听桌面壳通知：点击系统托盘/气泡跳转至对应聊天频道
  onDesktopMessage("switch_chat_channel", (msg) => {
    const chId = msg && msg.channelId;
    if (!chId) return;
    if (prefersStandaloneChatWindow()) {
      openStandaloneChat(String(chId));
      return;
    }
    void useChatStore.getState().switchChannel(String(chId), { focusSurface: true });
    if (useRoute.getState().form === "main") {
      const focused = useWindows.getState().focusedId;
      if (focused !== "team-chat" && !useUi.getState().chatDrawerOpen) {
        navigate("team-chat");
      }
    }
  });

  // 桌面独立 WebView 可能错过 storage 通知，切回主窗口时向服务器核对。
  if (useRoute.getState().form === "main") {
    window.addEventListener("focus", () => void refreshChatBadges());
    window.setInterval(() => {
      if (!document.hidden && useChatStore.getState().unread > 0) void refreshChatBadges();
    }, 8000);
  }

  // 窗口/页面重新获得焦点或从后台切回时，自动把正在阅读的频道标记已读
  if (typeof document !== "undefined") {
    document.addEventListener("visibilitychange", () => {
      if (!document.hidden) {
        useChatStore.getState().markActiveChannelReadIfVisible();
      }
    });
  }
  if (typeof window !== "undefined") {
    window.addEventListener("focus", () => {
      useChatStore.getState().markActiveChannelReadIfVisible();
    });
  }

  // 登录官网（或退出）后，聊天连接切到对应的服务器
  if (typeof window !== "undefined") {
    const reconnect = () => {
      void startChat(useChatStore.getState().activeChannelId || undefined);
    };
    window.addEventListener(CLOUD_SESSION_EVENT, reconnect);
    // WebView2 独立窗口不接收另一个窗口的自定义事件。
    window.addEventListener("storage", event => {
      if (event.key === STORAGE_CLOUD_SESSION_KEY || event.key === null) reconnect();
    });
  }

  // 桌面端：顶栏聊天按钮 / 快捷键 / 程序坞都改为打开独立的聊天窗口（任务栏单独一项）
  setChatOpenInterceptor(() => {
    if (!prefersStandaloneChatWindow()) return false;
    const st = useChatStore.getState();
    const unread = st.channels.find(c => c.unreadCount && !chatFlag(c.id, "muted"));
    openStandaloneChat(unread?.id || st.activeChannelId);
    return true;
  });

  // 当 team-chat 窗口被聚焦时自动标记当前频道已读
  useWindows.subscribe((state, prev) => {
    if (state.focusedId === "team-chat" && prev.focusedId !== "team-chat" && prefersStandaloneChatWindow()) {
      // 桌面端不在主窗口里开聊天页，转去独立聊天窗口
      useWindows.getState().close("team-chat");
      openStandaloneChat(useChatStore.getState().activeChannelId);
      return;
    }
    if (state.focusedId === "team-chat" && prev.focusedId !== "team-chat") {
      useChatStore.getState().markActiveChannelReadIfVisible();
    }
  });
}

/** 工作区就绪后建立聊天实时连接、拉取频道与未读数 */
onWorkspaceReady(async () => {
  bindGlobalChatListeners();
  const initialCh = useRoute.getState().initialChannelId || undefined;
  await startChat(initialCh);
  const store = useChatStore.getState();

  const route = useRoute.getState();
  if (!chatNeedsCloudLogin() && (route.form === "standaloneChat" || (route.form === "detached" && route.toolId === "team-chat"))) {
    const active = useChatStore.getState().activeChannelId;
    if (!active) return;
    await store.loadChannelMessages(active);
    store.markActiveChannelReadIfVisible();
  }
});
