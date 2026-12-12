import { useEffect } from "react";
import { useRoute } from "@/core/router";
import { ChatDialogHost } from "./ChatDialogs";
import { ChatWorkspace } from "./ChatWorkspace";
import { useChatStore } from "./store";
import "./chat.css";
import "./messenger.css";

/** 独立聊天窗口（/?standaloneChat=1&channelId=...，全屏渲染完整聊天工作台） */
export function StandaloneChatApp() {
  const initialChannelId = useRoute((s) => s.initialChannelId);

  useEffect(() => {
    const init = async () => {
      const st = useChatStore.getState();
      st.connectRealtime();
      await st.bootstrap({ preferredChannelId: initialChannelId || undefined });
      const target = initialChannelId || useChatStore.getState().activeChannelId;
      await useChatStore.getState().switchChannel(target, { focusSurface: true });
    };
    void init();
  }, [initialChannelId]);

  return (
    <div className="hh-chat-standalone hh-chat-root">
      <ChatWorkspace surface="standalone" />
      <ChatDialogHost />
    </div>
  );
}
