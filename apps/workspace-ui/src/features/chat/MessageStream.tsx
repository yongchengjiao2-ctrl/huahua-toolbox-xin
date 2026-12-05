import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { ArrowDown, Bell, Copy, CornerUpLeft, Loader2, Undo2 } from "lucide-react";
import { effectiveUserId } from "@/core/conn";
import { copyText } from "@/core/format";
import {
  Button,
  EmptyState,
  ErrorState,
  LoadingBlock,
  Spinner,
  confirm,
  toast,
  useContextMenu,
  type MenuItemDef,
} from "@/ui";
import { MessageItem } from "./MessageItem";
import { useChatStore } from "./store";
import type { ChatMessage } from "./types";
import { dayLabel, messagePreviewText, recallState, sameDay } from "./utils";

const EMPTY_LIST: ChatMessage[] = [];

export function MessageStream() {
  const activeChannelId = useChatStore((s) => s.activeChannelId);
  const messages = useChatStore((s) => s.messagesByChannel[s.activeChannelId] ?? EMPTY_LIST);
  const hasMore = useChatStore((s) => Boolean(s.hasMoreByChannel[s.activeChannelId]));
  const loadingChannel = useChatStore((s) => s.loadingChannel);
  const loadingOlder = useChatStore((s) => s.loadingOlder);
  const channelError = useChatStore((s) => s.channelError);
  const channelQuery = useChatStore((s) => s.channelQuery);
  const belowNewCount = useChatStore((s) => s.belowNewCount);
  const belowHasMention = useChatStore((s) => s.belowHasMention);
  const scrollToBottomNonce = useChatStore((s) => s.scrollToBottomNonce);
  const highlightRequest = useChatStore((s) => s.highlightRequest);
  const playingVoiceId = useChatStore((s) => s.playingVoiceId);
  const voiceProgress = useChatStore((s) => s.voiceProgress);
  const expandedTranscripts = useChatStore((s) => s.expandedTranscripts);

  const loadChannelMessages = useChatStore((s) => s.loadChannelMessages);
  const loadOlderMessages = useChatStore((s) => s.loadOlderMessages);
  const setNearBottom = useChatStore((s) => s.setNearBottom);
  const requestScrollToBottom = useChatStore((s) => s.requestScrollToBottom);
  const setReplyTo = useChatStore((s) => s.setReplyTo);
  const recallMessage = useChatStore((s) => s.recallMessage);

  const scrollRef = useRef<HTMLDivElement | null>(null);
  const rowElsRef = useRef<Map<string, HTMLDivElement>>(new Map());
  const prependAnchorRef = useRef<{ scrollHeight: number; scrollTop: number } | null>(null);
  const [highlightedId, setHighlightedId] = useState("");
  const ctxMenu = useContextMenu();

  const registerRowEl = useCallback((id: string, el: HTMLDivElement | null) => {
    if (el) rowElsRef.current.set(id, el);
    else rowElsRef.current.delete(id);
  }, []);

  // 加载更早历史后，无跳动保持当前阅读位置
  useLayoutEffect(() => {
    const anchor = prependAnchorRef.current;
    const host = scrollRef.current;
    if (!anchor || !host) return;
    prependAnchorRef.current = null;
    const delta = host.scrollHeight - anchor.scrollHeight;
    if (delta > 0) {
      host.scrollTop = anchor.scrollTop + delta;
    }
  }, [messages]);

  // 切频道、发消息或底部跟随时滚动到最新消息
  useLayoutEffect(() => {
    const host = scrollRef.current;
    if (!host) return;
    host.scrollTop = host.scrollHeight;
  }, [scrollToBottomNonce, activeChannelId]);

  // 点击引用预览后定位并高亮原消息
  useEffect(() => {
    if (!highlightRequest) return;
    const el = rowElsRef.current.get(highlightRequest.msgId);
    if (!el) return;
    el.scrollIntoView({ behavior: "smooth", block: "center" });
    setHighlightedId(highlightRequest.msgId);
    const t = window.setTimeout(() => setHighlightedId(""), 1800);
    return () => window.clearTimeout(t);
  }, [highlightRequest]);

  const triggerLoadOlder = useCallback(async () => {
    const host = scrollRef.current;
    if (!host) return;
    prependAnchorRef.current = { scrollHeight: host.scrollHeight, scrollTop: host.scrollTop };
    const added = await loadOlderMessages(activeChannelId);
    if (added === 0) {
      prependAnchorRef.current = null;
    }
  }, [activeChannelId, loadOlderMessages]);

  const handleScroll = useCallback(() => {
    const host = scrollRef.current;
    if (!host) return;
    const dist = host.scrollHeight - host.scrollTop - host.clientHeight;
    setNearBottom(dist <= 88);
    if (host.scrollTop < 72 && hasMore && !loadingOlder && messages.length > 0 && !channelQuery) {
      void triggerLoadOlder();
    }
  }, [setNearBottom, hasMore, loadingOlder, messages.length, channelQuery, triggerLoadOlder]);

  const handleOpenContextMenu = useCallback(
    (e: React.MouseEvent, m: ChatMessage) => {
      if (m.recalled) return;
      const myId = effectiveUserId();
      const mine = m.senderId === myId;
      const rState = recallState(m);
      const items: MenuItemDef[] = [];

      if (m.mediaKind !== "dice" && m.text) {
        items.push({
          key: "copy",
          label: "复制消息文本",
          icon: <Copy size={14} />,
          onSelect: async () => {
            const ok = await copyText(m.text);
            if (ok) toast.success("已复制消息文本");
          },
        });
      }

      items.push({
        key: "reply",
        label: "引用回复",
        icon: <CornerUpLeft size={14} />,
        onSelect: () => {
          setReplyTo({
            id: m.id,
            displayName: m.displayName,
            text: messagePreviewText(m).slice(0, 48),
          });
        },
      });

      if (rState.allowed) {
        items.push({ key: "sep1", separator: true });
        items.push({
          key: "recall",
          label: rState.asAdmin && !mine ? "管理员强制撤回" : "撤回消息 (3分钟内)",
          icon: <Undo2 size={14} />,
          danger: true,
          onSelect: async () => {
            if (rState.asAdmin && !mine) {
              const ok = await confirm({
                title: "强制撤回该成员消息？",
                message: `将撤回 ${m.displayName} 发送的这条消息，不可恢复。`,
                confirmText: "确认撤回",
                danger: true,
              });
              if (!ok) return;
            }
            await recallMessage(m.id);
          },
        });
      } else if (rState.expired) {
        items.push({ key: "sep1", separator: true });
        items.push({
          key: "expired",
          label: "发送超过 3 分钟，无法撤回",
          disabled: true,
        });
      }

      ctxMenu.open(e, items);
    },
    [ctxMenu, recallMessage, setReplyTo]
  );

  if (loadingChannel && messages.length === 0) {
    return (
      <div className="hh-chat-stream-wrap">
        <div className="hh-chat-stream-pad">
          <LoadingBlock rows={6} label="加载聊天记录" />
        </div>
      </div>
    );
  }

  if (channelError && messages.length === 0) {
    return (
      <div className="hh-chat-stream-wrap">
        <div className="hh-chat-stream-pad">
          <ErrorState error={channelError} onRetry={() => void loadChannelMessages(activeChannelId)} />
        </div>
      </div>
    );
  }

  return (
    <div className="hh-chat-stream-wrap">
      <div ref={scrollRef} className="hh-chat-stream" onScroll={handleScroll}>
        {messages.length === 0 ? (
          <div className="hh-chat-stream-empty">
            <EmptyState
              cat
              compact
              title={channelQuery ? `未找到包含「${channelQuery}」的消息` : "还没有聊天记录"}
              description={
                channelQuery
                  ? "清空顶部频道搜索框即可返回全部记录"
                  : "发一句问候、贴一张截图，或和花花一起开始协作吧"
              }
            />
          </div>
        ) : (
          <div className="hh-chat-stream-inner">
            {/* 顶部加载历史提示 */}
            <div className="hh-chat-history-top">
              {loadingOlder ? (
                <span className="hh-row hh-gap-1 hh-subtle hh-xs">
                  <Spinner />
                  <span>正在加载更早历史…</span>
                </span>
              ) : hasMore && !channelQuery ? (
                <Button size="sm" variant="ghost" onClick={() => void triggerLoadOlder()}>
                  加载更早消息
                </Button>
              ) : (
                <span className="hh-xs hh-subtle">
                  {channelQuery ? `搜索结果：共 ${messages.length} 条` : "已展示全部历史消息"}
                </span>
              )}
            </div>

            {messages.map((m, idx) => {
              const prev = idx > 0 ? messages[idx - 1] : null;
              const showDay = !prev || !sameDay(prev.createdAt, m.createdAt);
              const label = showDay ? dayLabel(m.createdAt) : "";
              return (
                <div key={m.id} className="hh-chat-row-group">
                  {label && (
                    <div className="hh-chat-day-sep">
                      <span>{label}</span>
                    </div>
                  )}
                  <MessageItem
                    message={m}
                    highlighted={highlightedId === m.id}
                    playingVoice={playingVoiceId === m.id}
                    voiceProgress={playingVoiceId === m.id ? voiceProgress : 0}
                    transcriptExpanded={Boolean(expandedTranscripts[m.id])}
                    onOpenContextMenu={handleOpenContextMenu}
                    registerRowEl={registerRowEl}
                  />
                </div>
              );
            })}
          </div>
        )}
      </div>

      {loadingChannel && messages.length > 0 && (
        <div className="hh-chat-sync-badge">
          <Loader2 size={12} className="hh-chat-spin" />
          <span>同步中…</span>
        </div>
      )}

      {belowNewCount > 0 && (
        <button
          type="button"
          className="hh-chat-new-pill"
          onClick={requestScrollToBottom}
        >
          {belowHasMention ? <Bell size={13} /> : <ArrowDown size={13} />}
          <span>
            {belowHasMention ? `有人@你 · 有 ${belowNewCount} 条新消息` : `有 ${belowNewCount} 条新消息`}
          </span>
        </button>
      )}

      {ctxMenu.node}
    </div>
  );
}
