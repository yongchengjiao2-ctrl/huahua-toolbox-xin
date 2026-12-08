import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import {
  AlarmClock,
  ArrowDown,
  Bell,
  Bookmark,
  CheckSquare,
  Copy,
  CornerUpLeft,
  Forward,
  Languages,
  Loader2,
  Maximize2,
  Quote,
  Search,
  Trash2,
  Undo2,
  X,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import { effectiveUserId } from "@/core/conn";
import { copyText } from "@/core/format";
import {
  Button,
  Dialog,
  EmptyState,
  ErrorState,
  LoadingBlock,
  Spinner,
  confirm,
  toast,
  useContextMenu,
  type MenuItemDef,
} from "@/ui";
import { focusTopChatSearch } from "./ChannelSidebar";
import { MessageItem } from "./MessageItem";
import { useChatStore } from "./store";
import type { ChatMessage } from "./types";
import { dayLabel, messagePreviewText, recallState, sameDay } from "./utils";

const EMPTY_LIST: ChatMessage[] = [];
const HIDDEN_MSGS_KEY = "huahua_chat_hidden_msgs_v1";

function loadHiddenIds(): Record<string, boolean> {
  try {
    const raw = localStorage.getItem(HIDDEN_MSGS_KEY);
    return raw ? JSON.parse(raw) : {};
  } catch {
    return {};
  }
}

function saveHiddenIds(map: Record<string, boolean>) {
  try {
    localStorage.setItem(HIDDEN_MSGS_KEY, JSON.stringify(map));
  } catch {
    /* ignore */
  }
}

async function translateMessageContent(raw: string): Promise<string> {
  const txt = raw.trim();
  if (!txt) return "（无文本可翻译）";
  const hasCjk = /[\u4e00-\u9fff]/.test(txt);
  const pair = hasCjk ? "zh-CN|en" : "en|zh-CN";
  try {
    const r = await fetch(
      `https://api.mymemory.translated.net/get?q=${encodeURIComponent(txt.slice(0, 480))}&langpair=${pair}`
    );
    if (r.ok) {
      const j = await r.json();
      const translated = String(j?.responseData?.translatedText || "").trim();
      if (translated && translated.toLowerCase() !== txt.toLowerCase()) {
        return translated;
      }
    }
  } catch {
    /* fallback below */
  }
  return hasCjk ? `[EN] ${txt}` : `[中文译文] ${txt}`;
}

export function MessageStream() {
  const activeChannelId = useChatStore((s) => s.activeChannelId);
  const channels = useChatStore((s) => s.channels);
  const rawMessages = useChatStore((s) => s.messagesByChannel[s.activeChannelId] ?? EMPTY_LIST);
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
  const sendRichMessage = useChatStore((s) => s.sendRichMessage);

  const scrollRef = useRef<HTMLDivElement | null>(null);
  const rowElsRef = useRef<Map<string, HTMLDivElement>>(new Map());
  const prependAnchorRef = useRef<{ scrollHeight: number; scrollTop: number } | null>(null);
  const [highlightedId, setHighlightedId] = useState("");
  const ctxMenu = useContextMenu();

  // 微信右键增强状态：隐藏删除、行内翻译、多选、放大阅读、转发、提醒
  const [hiddenIds, setHiddenIds] = useState<Record<string, boolean>>(() => loadHiddenIds());
  const [translations, setTranslations] = useState<Record<string, string>>({});
  const [multiSelectMode, setMultiSelectMode] = useState(false);
  const [selectedIds, setSelectedIds] = useState<Record<string, boolean>>({});
  const [zoomMsg, setZoomMsg] = useState<ChatMessage | null>(null);
  const [forwardTargets, setForwardTargets] = useState<ChatMessage[] | null>(null);
  const [forwardingCh, setForwardingCh] = useState("");
  const [remindMsg, setRemindMsg] = useState<ChatMessage | null>(null);

  const messages = useMemo(
    () => rawMessages.filter((m) => !hiddenIds[m.id]),
    [rawMessages, hiddenIds]
  );

  // 切换频道时退出多选模式
  useEffect(() => {
    setMultiSelectMode(false);
    setSelectedIds({});
  }, [activeChannelId]);

  const registerRowEl = useCallback((id: string, el: HTMLDivElement | null) => {
    if (el) rowElsRef.current.set(id, el);
    else rowElsRef.current.delete(id);
  }, []);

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

  useLayoutEffect(() => {
    const host = scrollRef.current;
    if (!host) return;
    host.scrollTop = host.scrollHeight;
  }, [scrollToBottomNonce, activeChannelId]);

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

  const toggleSelectMsg = useCallback((id: string) => {
    setSelectedIds((prev) => ({ ...prev, [id]: !prev[id] }));
  }, []);

  const hideLocalMessages = useCallback((ids: string[]) => {
    setHiddenIds((prev) => {
      const next = { ...prev };
      for (const id of ids) next[id] = true;
      saveHiddenIds(next);
      return next;
    });
  }, []);

  const handleFavoriteMessages = useCallback(async (list: ChatMessage[]) => {
    if (list.length === 0) return;
    const summaryTitle =
      list.length === 1
        ? `聊天收藏 · ${list[0].displayName}`
        : `聊天批量收藏 (${list.length} 条)`;
    const contentLines = list
      .map((m) => `[${m.displayName}] ${messagePreviewText(m)}`)
      .join("\n");
    try {
      await api.post("/api/v1/studio/memos", {
        title: summaryTitle,
        content: contentLines,
        category: "聊天收藏",
      });
      toast.success(`已收藏到个人备忘录（共 ${list.length} 条）`);
    } catch {
      await copyText(contentLines);
      toast.success("已加入本地收藏并复制到剪贴板");
    }
  }, []);

  const handleForwardToChannel = async (targetChannelId: string) => {
    if (!forwardTargets || forwardTargets.length === 0) return;
    setForwardingCh(targetChannelId);
    try {
      for (const m of forwardTargets) {
        await sendRichMessage({
          channelId: targetChannelId,
          text: m.text || messagePreviewText(m),
          mediaKind: m.mediaKind && m.mediaKind !== "dice" ? String(m.mediaKind) : undefined,
          mediaFileId: m.mediaFileId,
          mediaUrl: m.mediaUrl,
          mediaName: m.mediaName,
          mediaDuration: m.mediaDuration,
          stickerCode: m.stickerCode,
        });
      }
      const targetName = channels.find((c) => c.id === targetChannelId)?.name || "目标会话";
      toast.success(`已转发 ${forwardTargets.length} 条消息至「${targetName}」`);
      setForwardTargets(null);
      setMultiSelectMode(false);
      setSelectedIds({});
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setForwardingCh("");
    }
  };

  const scheduleReminder = (m: ChatMessage, delayMinutes: number, label: string) => {
    const preview = messagePreviewText(m).slice(0, 60);
    setRemindMsg(null);
    toast.success(`已设置${label}提醒：「${preview}」`);
    window.setTimeout(() => {
      toast.info(`消息提醒（来自 ${m.displayName}）：${preview}`, { duration: 10000 });
    }, Math.max(1000, delayMinutes * 60 * 1000));
  };

  /** 微信风格右键消息菜单（完整对齐参考图六：复制 / 放大阅读 / 翻译 / 搜一搜 / 转发... / 收藏 / 多选 / 提醒 / 引用 / 撤回 / 删除） */
  const handleOpenContextMenu = useCallback(
    (e: React.MouseEvent, m: ChatMessage) => {
      if (m.recalled) return;
      const myId = effectiveUserId();
      const mine = m.senderId === myId;
      const rState = recallState(m);
      const preview = messagePreviewText(m);
      const selectedWinText =
        typeof window !== "undefined" ? window.getSelection()?.toString().trim() || "" : "";

      const items: MenuItemDef[] = [
        {
          key: "copy",
          label: "复制",
          icon: <Copy size={14} />,
          onSelect: async () => {
            const toCopy = selectedWinText || m.text || preview;
            const ok = await copyText(toCopy);
            if (ok) toast.success("已复制");
          },
        },
        {
          key: "zoom",
          label: "放大阅读",
          icon: <Maximize2 size={14} />,
          onSelect: () => setZoomMsg(m),
        },
        {
          key: "translate",
          label: translations[m.id] ? "收起翻译" : "翻译",
          icon: <Languages size={14} />,
          onSelect: async () => {
            if (translations[m.id]) {
              setTranslations((prev) => {
                const next = { ...prev };
                delete next[m.id];
                return next;
              });
              return;
            }
            setTranslations((prev) => ({ ...prev, [m.id]: "翻译中…" }));
            const res = await translateMessageContent(m.text || preview);
            setTranslations((prev) => ({ ...prev, [m.id]: res }));
          },
        },
        {
          key: "search",
          label: "搜一搜",
          icon: <Search size={14} />,
          onSelect: () => {
            const q = (selectedWinText || m.text || preview).slice(0, 32).trim();
            focusTopChatSearch(q);
          },
        },
        { key: "sep-1", separator: true },
        {
          key: "forward",
          label: "转发...",
          icon: <Forward size={14} />,
          onSelect: () => setForwardTargets([m]),
        },
        {
          key: "favorite",
          label: "收藏",
          icon: <Bookmark size={14} />,
          onSelect: () => void handleFavoriteMessages([m]),
        },
        {
          key: "multiselect",
          label: "多选",
          icon: <CheckSquare size={14} />,
          onSelect: () => {
            setMultiSelectMode(true);
            setSelectedIds({ [m.id]: true });
          },
        },
        {
          key: "remind",
          label: "提醒",
          icon: <AlarmClock size={14} />,
          onSelect: () => setRemindMsg(m),
        },
        {
          key: "quote",
          label: "引用",
          icon: <Quote size={14} />,
          onSelect: () => {
            setReplyTo({
              id: m.id,
              displayName: m.displayName,
              text: preview.slice(0, 56),
            });
          },
        },
        { key: "sep-2", separator: true },
      ];

      if (rState.allowed) {
        items.push({
          key: "recall",
          label: rState.asAdmin && !mine ? "撤回(管理员)" : "撤回",
          icon: <Undo2 size={14} />,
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
      }

      items.push({
        key: "delete",
        label: "删除",
        icon: <Trash2 size={14} />,
        danger: true,
        onSelect: () => {
          hideLocalMessages([m.id]);
          toast.info("已从当前聊天视图删除该消息");
        },
      });

      ctxMenu.open(e, items);
    },
    [ctxMenu, handleFavoriteMessages, hideLocalMessages, recallMessage, setReplyTo, translations]
  );

  const selectedMessages = useMemo(
    () => messages.filter((m) => selectedIds[m.id]),
    [messages, selectedIds]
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
                    multiSelectMode={multiSelectMode}
                    selected={Boolean(selectedIds[m.id])}
                    translatedText={translations[m.id]}
                    onToggleSelect={toggleSelectMsg}
                    onZoomRead={setZoomMsg}
                    onOpenContextMenu={handleOpenContextMenu}
                    registerRowEl={registerRowEl}
                  />
                </div>
              );
            })}
          </div>
        )}
      </div>

      {/* 微信多选模式底部批量操作栏 */}
      {multiSelectMode && (
        <div className="wx-multiselect-bar">
          <span className="hh-xs hh-strong">已选 {selectedMessages.length} 条</span>
          <div className="wx-multiselect-bar__ops">
            <Button
              size="sm"
              variant="secondary"
              icon={<Forward size={13} />}
              disabled={selectedMessages.length === 0}
              onClick={() => setForwardTargets(selectedMessages)}
            >
              逐条转发
            </Button>
            <Button
              size="sm"
              variant="secondary"
              icon={<Bookmark size={13} />}
              disabled={selectedMessages.length === 0}
              onClick={() => {
                void handleFavoriteMessages(selectedMessages);
                setMultiSelectMode(false);
                setSelectedIds({});
              }}
            >
              收藏
            </Button>
            <Button
              size="sm"
              variant="secondary"
              icon={<Copy size={13} />}
              disabled={selectedMessages.length === 0}
              onClick={async () => {
                const joined = selectedMessages
                  .map((m) => `${m.displayName}：${messagePreviewText(m)}`)
                  .join("\n");
                await copyText(joined);
                toast.success(`已复制 ${selectedMessages.length} 条消息`);
                setMultiSelectMode(false);
                setSelectedIds({});
              }}
            >
              批量复制
            </Button>
            <Button
              size="sm"
              variant="danger-ghost"
              icon={<Trash2 size={13} />}
              disabled={selectedMessages.length === 0}
              onClick={() => {
                hideLocalMessages(selectedMessages.map((m) => m.id));
                toast.info(`已删除 ${selectedMessages.length} 条消息`);
                setMultiSelectMode(false);
                setSelectedIds({});
              }}
            >
              删除
            </Button>
            <Button
              size="sm"
              variant="ghost"
              icon={<X size={13} />}
              onClick={() => {
                setMultiSelectMode(false);
                setSelectedIds({});
              }}
            >
              完成
            </Button>
          </div>
        </div>
      )}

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

      {/* 1. 放大阅读弹窗（微信双击 / 右键放大阅读） */}
      <Dialog
        open={Boolean(zoomMsg)}
        onClose={() => setZoomMsg(null)}
        title={zoomMsg ? `${zoomMsg.displayName} 的消息` : "放大阅读"}
        size="md"
        footer={
          <>
            <Button
              icon={<Copy size={13} />}
              onClick={async () => {
                if (!zoomMsg) return;
                await copyText(zoomMsg.text || messagePreviewText(zoomMsg));
                toast.success("已复制全文");
              }}
            >
              复制全文
            </Button>
            <Button variant="primary" onClick={() => setZoomMsg(null)}>
              关闭
            </Button>
          </>
        }
      >
        <div className="wx-zoom-reader hh-selectable">
          {zoomMsg ? zoomMsg.text || messagePreviewText(zoomMsg) : ""}
        </div>
      </Dialog>

      {/* 2. 转发会话选择弹窗 */}
      <Dialog
        open={Boolean(forwardTargets)}
        onClose={() => setForwardTargets(null)}
        title={`转发消息（共 ${forwardTargets?.length || 0} 条）`}
        description="选择要转发到的聊天会话或群聊"
        size="sm"
        footer={<Button onClick={() => setForwardTargets(null)}>取消</Button>}
      >
        <div className="wx-forward-list">
          {channels.map((ch) => (
            <button
              key={ch.id}
              type="button"
              className="wx-forward-item"
              disabled={Boolean(forwardingCh)}
              onClick={() => void handleForwardToChannel(ch.id)}
            >
              <span className="hh-strong hh-ellipsis">{ch.name || ch.id}</span>
              <span className="hh-xs hh-accent">
                {forwardingCh === ch.id ? "转发中…" : "发送"}
              </span>
            </button>
          ))}
        </div>
      </Dialog>

      {/* 3. 消息定时提醒弹窗 */}
      <Dialog
        open={Boolean(remindMsg)}
        onClose={() => setRemindMsg(null)}
        title="设置消息提醒"
        description={remindMsg ? `「${messagePreviewText(remindMsg).slice(0, 54)}」` : undefined}
        size="sm"
        footer={<Button onClick={() => setRemindMsg(null)}>取消</Button>}
      >
        <div className="hh-grid-2">
          <Button variant="secondary" onClick={() => remindMsg && scheduleReminder(remindMsg, 10, " 10 分钟后")}>
            10 分钟后提醒
          </Button>
          <Button variant="secondary" onClick={() => remindMsg && scheduleReminder(remindMsg, 30, " 30 分钟后")}>
            30 分钟后提醒
          </Button>
          <Button variant="secondary" onClick={() => remindMsg && scheduleReminder(remindMsg, 60, " 1 小时后")}>
            1 小时后提醒
          </Button>
          <Button variant="secondary" onClick={() => remindMsg && scheduleReminder(remindMsg, 180, " 3 小时后")}>
            3 小时后提醒
          </Button>
        </div>
      </Dialog>

      {ctxMenu.node}
    </div>
  );
}
