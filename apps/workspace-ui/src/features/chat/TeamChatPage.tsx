import { useEffect } from "react";
import { ExternalLink, Search, User } from "lucide-react";
import { openStandaloneChat } from "@/core/desktop";
import { useRoute } from "@/core/router";
import { useIsActiveWindow } from "@/core/window";
import type { ToolPageProps } from "@/registry/tools";
import { IconButton, Page, PageActions } from "@/ui";
import { ChatDialogHost } from "./ChatDialogs";
import { ChatWorkspace } from "./ChatWorkspace";
import { useChatStore } from "./store";
import "./chat.css";
import "./messenger.css";

/** 即时聊天工作台（flush 布局：会话列表 + 消息区 + 成员侧栏） */
export default function TeamChatPage({ tool: _tool }: ToolPageProps) {
  const form = useRoute((s) => s.form);
  const active = useIsActiveWindow();
  const activeChannelId = useChatStore((s) => s.activeChannelId);
  const openDialog = useChatStore((s) => s.openDialog);
  const markActiveChannelReadIfVisible = useChatStore((s) => s.markActiveChannelReadIfVisible);

  // 窗口获得激活态时标记当前频道已读
  useEffect(() => {
    if (active) markActiveChannelReadIfVisible();
  }, [active, markActiveChannelReadIfVisible]);

  // 仅在激活窗口响应 Ctrl+F 跨会话检索
  useEffect(() => {
    if (!active) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "f") {
        e.preventDefault();
        openDialog({ kind: "globalSearch" });
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [active, openDialog]);

  return (
    <Page width="flush" className="hh-chat-root">
      <PageActions>
        <IconButton
          size="sm"
          label="跨频道全文搜索 (Ctrl+F)"
          onClick={() => openDialog({ kind: "globalSearch" })}
        >
          <Search size={14} />
        </IconButton>
        <IconButton
          size="sm"
          label="编辑个人名片"
          onClick={() => openDialog({ kind: "editProfile" })}
        >
          <User size={14} />
        </IconButton>
        {form !== "detached" && (
          <IconButton
            size="sm"
            label="独立聊天窗口"
            onClick={() => openStandaloneChat(activeChannelId)}
          >
            <ExternalLink size={14} />
          </IconButton>
        )}
      </PageActions>

      <ChatWorkspace surface="page" />

      {/* 独立工具窗口模式下无 AppShell / ChatDrawer，由本页挂载唯一弹窗宿主 */}
      {form === "detached" && <ChatDialogHost />}
    </Page>
  );
}
