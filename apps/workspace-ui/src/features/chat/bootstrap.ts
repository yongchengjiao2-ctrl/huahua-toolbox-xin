import { onDesktopMessage, openStandaloneChat } from "@/core/desktop";
import { navigate, useRoute } from "@/core/router";
import { onWorkspaceReady } from "@/core/session";
import { setChatOpenInterceptor, useUi } from "@/core/ui-store";
import { useWindows } from "@/core/window";
import { prefersStandaloneChatWindow, useChatStore } from "./store";

let listenersBound = false;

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

  // 桌面端：顶栏聊天按钮 / 快捷键 / 程序坞都改为打开独立的聊天窗口（任务栏单独一项）
  setChatOpenInterceptor(() => {
    if (!prefersStandaloneChatWindow()) return false;
    openStandaloneChat(useChatStore.getState().activeChannelId);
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
  const store = useChatStore.getState();
  store.connectRealtime();
  await store.bootstrap({ preferredChannelId: initialCh });

  const route = useRoute.getState();
  if (route.form === "standaloneChat" || (route.form === "detached" && route.toolId === "team-chat")) {
    const active = useChatStore.getState().activeChannelId;
    const msgs = await store.loadChannelMessages(active);
    const last = msgs[msgs.length - 1];
    await store.markChannelRead(active, last ? last.seqId : 0);
  }
});
