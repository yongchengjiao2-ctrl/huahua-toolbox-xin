import { useEffect, useMemo, useRef, useState } from "react";
import {
  AlertTriangle,
  AtSign,
  CornerUpLeft,
  Dices,
  Clapperboard,
  Image as ImageIcon,
  Mic,
  Paperclip,
  RotateCcw,
  SendHorizontal,
  SlidersHorizontal,
  Smile,
  Square,
  X,
} from "lucide-react";
import { effectiveUserId, isAdmin } from "@/core/conn";
import { clsx, fmtBytes } from "@/core/format";
import { Button, IconButton, Popover, Tooltip, useFilePicker } from "@/ui";
import { useChatStore } from "./store";
import {
  canMentionAll,
  contactName,
  disambiguatedName,
  durationLabel,
  isDirectChannel,
} from "./utils";

/** 微信 PC 端底部输入区：顶部可拖拽调节高度分隔条 + 极简纯图标工具栏 + 无边框舒适输入区 + 右下角「发送(S)」 */
export function Composer() {
  const activeChannelId = useChatStore((s) => s.activeChannelId);
  const channels = useChatStore((s) => s.channels);
  const contacts = useChatStore((s) => s.contacts);
  const draft = useChatStore((s) => s.draftByChannel[s.activeChannelId] || "");
  const replyTo = useChatStore((s) => s.replyTo);
  const pendingAttachment = useChatStore((s) => s.pendingAttachment);
  const sendFailure = useChatStore((s) => s.sendFailure);
  const sending = useChatStore((s) => s.sending);
  const recording = useChatStore((s) => s.recording);
  const diceRolling = useChatStore((s) => Boolean(s.diceStage?.rolling));

  const setDraft = useChatStore((s) => s.setDraft);
  const appendToDraft = useChatStore((s) => s.appendToDraft);
  const setReplyTo = useChatStore((s) => s.setReplyTo);
  const stageAttachment = useChatStore((s) => s.stageAttachment);
  const clearAttachment = useChatStore((s) => s.clearAttachment);
  const submitComposer = useChatStore((s) => s.submitComposer);
  const retryFailedSend = useChatStore((s) => s.retryFailedSend);
  const rollDice = useChatStore((s) => s.rollDice);
  const toggleVoiceRecording = useChatStore((s) => s.toggleVoiceRecording);
  const cancelVoiceRecording = useChatStore((s) => s.cancelVoiceRecording);
  const openDialog = useChatStore((s) => s.openDialog);

  const textareaRef = useRef<HTMLTextAreaElement | null>(null);
  const mentionBtnRef = useRef<HTMLButtonElement | null>(null);
  const [mentionOpen, setMentionOpen] = useState(false);

  const activeCh = channels.find((c) => c.id === activeChannelId);
  const isDM = isDirectChannel(activeChannelId, channels);
  const admin = isAdmin();
  const myId = effectiveUserId();
  const allowAll = canMentionAll(activeCh);

  useEffect(() => {
    if (replyTo) textareaRef.current?.focus();
  }, [replyTo]);

  useEffect(() => {
    if (isDM) setMentionOpen(false);
  }, [isDM, activeChannelId]);

  const mentionCandidates = useMemo(() => {
    let list = contacts.filter((c) => c.userId !== myId);
    if (activeCh && activeCh.kind === "custom" && Array.isArray(activeCh.memberIds)) {
      const set = new Set(activeCh.memberIds);
      list = list.filter((c) => set.has(c.userId));
    }
    return list;
  }, [contacts, activeCh, myId]);

  const [pickImage, imageInputNode] = useFilePicker(
    (files) => {
      if (files[0]) stageAttachment(files[0]);
    },
    { accept: ".png,.jpg,.jpeg,.gif,.webp,.bmp" }
  );

  const [pickVideo, videoInputNode] = useFilePicker(
    (files) => {
      if (files[0]) stageAttachment(files[0]);
    },
    { accept: ".mp4,.m4v,.mov,.webm" }
  );

  const insertMention = (token: string) => {
    appendToDraft(token);
    setMentionOpen(false);
    textareaRef.current?.focus();
  };

  const canSend = Boolean(draft.trim() || pendingAttachment);

  return (
    <div className="wx-composer hh-msgr-composer">

      {replyTo && (
        <div className="hh-chat-bar hh-chat-bar--reply">
          <CornerUpLeft size={13} />
          <span className="hh-ellipsis hh-grow">
            引用 <strong>{replyTo.displayName}</strong>：{replyTo.text}
          </span>
          <IconButton size="sm" label="取消引用" onClick={() => setReplyTo(null)}>
            <X size={13} />
          </IconButton>
        </div>
      )}

      {pendingAttachment && (
        <div className="hh-chat-bar hh-chat-bar--attach">
          <Paperclip size={13} />
          <span className="hh-ellipsis hh-grow">
            <strong>{pendingAttachment.name}</strong> · {fmtBytes(pendingAttachment.size)}
          </span>
          <IconButton size="sm" label="移除文件" onClick={clearAttachment}>
            <X size={13} />
          </IconButton>
        </div>
      )}

      {sendFailure && (
        <div className="hh-chat-bar hh-chat-bar--fail">
          <AlertTriangle size={14} />
          <span className="hh-ellipsis hh-grow">发送失败（{sendFailure.error}），内容已保留</span>
          <Button size="sm" variant="danger" icon={<RotateCcw size={12} />} loading={sending} onClick={() => void retryFailedSend()}>
            重试
          </Button>
        </div>
      )}

      {/* 微信 PC 端经典顶排图标工具栏 */}
      <div className="wx-composer__tools">
        <div className="wx-composer__tools-left">
          <Tooltip content="表情与贴纸" side="top">
            <button
              type="button"
              className="wx-tool-icon"
              aria-label="表情与贴纸"
              onClick={() => openDialog({ kind: "stickers", tab: "emoji" })}
            >
              <Smile size={19} strokeWidth={1.75} />
            </button>
          </Tooltip>
          <Tooltip content="图片（也可以 Ctrl+V 粘贴截图）" side="top">
            <button type="button" className="wx-tool-icon" aria-label="发送图片" onClick={pickImage}>
              <ImageIcon size={19} strokeWidth={1.75} />
            </button>
          </Tooltip>
          <Tooltip content="视频" side="top">
            <button type="button" className="wx-tool-icon" aria-label="发送视频" onClick={pickVideo}>
              <Clapperboard size={19} strokeWidth={1.75} />
            </button>
          </Tooltip>
          <Tooltip content={recording.active ? "停止并发送语音" : "语音消息"} side="top">
            <button
              type="button"
              className={clsx("wx-tool-icon", recording.active && "wx-tool-icon--active")}
              aria-label="语音消息"
              onClick={() => void toggleVoiceRecording()}
            >
              {recording.active ? <Square size={15} fill="currentColor" style={{ color: "var(--danger)" }} /> : <Mic size={19} strokeWidth={1.75} />}
            </button>
          </Tooltip>

          {recording.active && (
            <div className="wx-rec-pill">
              <span className="hh-msgr-rec-dot" />
              <span>{durationLabel(recording.elapsedSec)}</span>
              <span className="hh-msgr-rec-wave" aria-hidden="true">
                <i />
                <i />
                <i />
                <i />
                <i />
              </span>
              <button type="button" onClick={cancelVoiceRecording}>
                取消
              </button>
            </div>
          )}

          {!isDM && (
            <Tooltip content="@ 提醒群成员" side="top">
              <button
                ref={mentionBtnRef}
                type="button"
                className={clsx("wx-tool-icon", mentionOpen && "wx-tool-icon--active")}
                aria-label="提醒群成员"
                onClick={() => setMentionOpen((v) => !v)}
              >
                <AtSign size={18} strokeWidth={1.75} />
              </button>
            </Tooltip>
          )}
          {!isDM && (
            <Tooltip content="掷骰子" side="top">
              <button
                type="button"
                className="wx-tool-icon"
                disabled={diceRolling}
                aria-label="掷骰子"
                onClick={() => void rollDice()}
              >
                <Dices size={18} strokeWidth={1.75} />
              </button>
            </Tooltip>
          )}
          {!isDM && admin && (
            <Tooltip content="管理员控骰" side="top">
              <button
                type="button"
                className="wx-tool-icon"
                aria-label="管理员控骰"
                onClick={() => openDialog({ kind: "adminDice" })}
              >
                <SlidersHorizontal size={17} strokeWidth={1.75} />
              </button>
            </Tooltip>
          )}
        </div>

      </div>

      {/* 纯净无边框微信输入区 */}
      <div className="wx-composer__editor" onClick={() => textareaRef.current?.focus()}>
        <textarea
          ref={textareaRef}
          className="wx-textarea"
          value={draft}
          onChange={(e) => setDraft(activeChannelId, e.target.value)}
          placeholder="说点什么… Enter 发送，Shift+Enter 换行"
          aria-label="聊天消息输入框"
          onKeyDown={(e) => {
            if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
              e.preventDefault();
              void submitComposer();
            }
          }}
          onPaste={(e) => {
            const items = e.clipboardData?.items;
            if (!items) return;
            for (const item of Array.from(items)) {
              if (item.kind === "file") {
                const f = item.getAsFile();
                if (f) {
                  e.preventDefault();
                  stageAttachment(f);
                  return;
                }
              }
            }
          }}
        />
      </div>

      {/* 右下角微信发送按钮 */}
      <div className="wx-composer__foot">
        <button
          type="button"
          className={clsx("wx-send-btn", "hh-msgr-send", canSend && "wx-send-btn--ready")}
          disabled={!canSend || sending}
          title="发送 (Enter)"
          aria-label="发送"
          onClick={() => void submitComposer()}
        >
          <SendHorizontal size={17} />
        </button>
      </div>

      <Popover open={mentionOpen && !isDM} onClose={() => setMentionOpen(false)} anchorEl={mentionBtnRef.current} side="top" align="start" width={340}>
        <div className="hh-chat-mention-pop">
          <div className="hh-chat-mention-pop__title">选择要提醒的群成员</div>
          <div className="hh-chat-mention-pop__list">
            {allowAll && (
              <Button size="sm" variant="primary" icon={<AtSign size={13} />} onClick={() => insertMention("@所有人 ")}>
                @所有人
              </Button>
            )}
            {mentionCandidates.length > 0 ? (
              mentionCandidates.map((c) => (
                <Button
                  key={c.userId}
                  size="sm"
                  variant="secondary"
                  onClick={() => insertMention(`@${contactName(c)}(${c.userId}) `)}
                >
                  @{disambiguatedName(c, contacts)}
                </Button>
              ))
            ) : (
              <span className="hh-xs hh-subtle">当前群聊暂无其他可提醒成员</span>
            )}
          </div>
        </div>
      </Popover>

      {imageInputNode}
      {videoInputNode}
    </div>
  );
}
