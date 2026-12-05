import { useEffect, useState } from "react";
import {
  AppWindow,
  ExternalLink,
  Maximize2,
  Minimize2,
  Search,
  User,
} from "lucide-react";
import { openStandaloneChat } from "@/core/desktop";
import { navigate } from "@/core/router";
import { useUi } from "@/core/ui-store";
import { Badge, Button, IconButton, Sheet } from "@/ui";
import { ChatDialogHost } from "./ChatDialogs";
import { ChatWorkspace } from "./ChatWorkspace";
import { useChatStore } from "./store";
import "./chat.css";

/** 全局右侧双栏聊天抽屉（会话列表 + 消息区；同时在 main 模式下承担唯一弹窗宿主） */
export function ChatDrawer() {
  const open = useUi((s) => s.chatDrawerOpen);
  const setOpen = useUi((s) => s.setChatDrawerOpen);
  const [wide, setWide] = useState(false);

  const unread = useChatStore((s) => s.unread);
  const activeChannelId = useChatStore((s) => s.activeChannelId);
  const openDialog = useChatStore((s) => s.openDialog);

  // 打开抽屉时：连接实时流、拉取最新频道，如有未读 @提醒/未读频道则优先切换并标记已读
  useEffect(() => {
    if (!open) return;
    const syncOnOpen = async () => {
      const st = useChatStore.getState();
      st.connectRealtime();
      await st.bootstrap();
      const after = useChatStore.getState();
      const urgent =
        after.channels.find((c) => c.hasMentionUnread) ||
        after.channels.find((c) => Number(c.unreadCount || 0) > 0);
      const targetId = urgent ? urgent.id : after.activeChannelId;
      if (targetId !== after.activeChannelId) {
        await after.switchChannel(targetId, { focusSurface: true });
      } else {
        const msgs = await after.loadChannelMessages(targetId, { silent: true });
        const last = msgs[msgs.length - 1];
        await after.markChannelRead(targetId, last ? last.seqId : 0);
      }
    };
    void syncOnOpen();
  }, [open]);

  return (
    <>
      <Sheet
        open={open}
        onClose={() => setOpen(false)}
        width={wide ? "min(960px, 92vw)" : "min(680px, 88vw)"}
        modeless
        flush
        className="hh-chat-drawer-sheet"
        title={
          <span className="hh-row hh-gap-2">
            <span>好友聊天</span>
            {unread > 0 && (
              <Badge tone="accent" solid>
                {unread > 99 ? "99+" : unread}
              </Badge>
            )}
          </span>
        }
        actions={
          <>
            <IconButton
              size="sm"
              label="跨会话搜索记录"
              onClick={() => openDialog({ kind: "globalSearch" })}
            >
              <Search size={14} />
            </IconButton>
            <IconButton
              size="sm"
              label="个人名片"
              onClick={() => openDialog({ kind: "editProfile" })}
            >
              <User size={14} />
            </IconButton>
            <IconButton
              size="sm"
              label={wide ? "切换紧凑宽度" : "切换宽屏抽屉"}
              onClick={() => setWide((v) => !v)}
            >
              {wide ? <Minimize2 size={14} /> : <Maximize2 size={14} />}
            </IconButton>
            <IconButton
              size="sm"
              label="在独立任务栏窗口打开"
              onClick={() => openStandaloneChat(activeChannelId)}
            >
              <ExternalLink size={14} />
            </IconButton>
            <Button
              size="sm"
              variant="soft"
              icon={<AppWindow size={13} />}
              onClick={() => {
                setOpen(false);
                navigate("team-chat");
              }}
            >
              进入聊天窗口
            </Button>
          </>
        }
      >
        <div className="hh-chat-root">
          <ChatWorkspace surface="drawer" />
        </div>
      </Sheet>

      <ChatDialogHost />
    </>
  );
}
