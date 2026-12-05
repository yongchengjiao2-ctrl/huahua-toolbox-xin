import { useEffect, useMemo, useRef, useState } from "react";
import {
  AlertTriangle,
  AtSign,
  CornerUpLeft,
  Dices,
  FolderOpen,
  Mic,
  Music,
  Paperclip,
  RotateCcw,
  SlidersHorizontal,
  Smile,
  Square,
  X,
} from "lucide-react";
import { effectiveUserId, isAdmin } from "@/core/conn";
import { clsx, fmtBytes } from "@/core/format";
import { Button, IconButton, Popover, toast, useFilePicker } from "@/ui";
import { useChatStore } from "./store";
import {
  canMentionAll,
  contactName,
  disambiguatedName,
  durationLabel,
  isDirectChannel,
} from "./utils";

/** 微信 PC 端底部输入区：上排极简图标工具栏 + 中部无框留白输入区 + 右下角微信绿「发送(S)」按钮 */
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
  const uploadAndSendFile = useChatStore((s) => s.uploadAndSendFile);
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

  const [pickMedia, mediaInputNode] = useFilePicker(
    (files) => {
      if (files[0]) stageAttachment(files[0]);
    },
    { accept: ".png,.jpg,.jpeg,.gif,.webp,.bmp,.mp4,.m4v,.mov,.webm" }
  );

  const [pickAudio, audioInputNode] = useFilePicker(
    async (files) => {
      const f = files[0];
      if (!f) return;
      try {
        await uploadAndSendFile(f, "voice");
      } catch (e: any) {
        toast.error(e?.message || "音频上传失败");
      }
    },
    { accept: ".wav,.mp3,.m4a,.aac,.ogg,.webm" }
  );

  const insertMention = (token: string) => {
    appendToDraft(token);
    setMentionOpen(false);
    textareaRef.current?.focus();
  };

  const canSend = Boolean(draft.trim() || pendingAttachment);

  return (
    <div className="wx-composer">
      {replyTo && (
        <div className="hh-chat-bar hh-chat-bar--reply">
          <CornerUpLeft size={13} />
          <span className="hh-ellipsis hh-grow">
            回复 <strong>{replyTo.displayName}</strong>：{replyTo.text}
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
            待发文件：<strong>{pendingAttachment.name}</strong> ({fmtBytes(pendingAttachment.size)})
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

      {/* 微信风极简纯图标工具栏 */}
      <div className="wx-composer__tools">
        <IconButton size="sm" label="表情与贴纸" onClick={() => openDialog({ kind: "stickers", tab: "emoji" })}>
          <Smile size={18} />
        </IconButton>
        <IconButton size="sm" label="发送图片 / 视频文件" onClick={pickMedia}>
          <FolderOpen size={18} />
        </IconButton>
        <IconButton size="sm" label="发送音频文件" onClick={pickAudio}>
          <Music size={17} />
        </IconButton>
        <IconButton
          size="sm"
          label={recording.active ? "停止并发送语音" : "录制语音消息"}
          active={recording.active}
          onClick={() => void toggleVoiceRecording()}
        >
          {recording.active ? <Square size={15} fill="currentColor" style={{ color: "var(--danger)" }} /> : <Mic size={18} />}
        </IconButton>
        {recording.active && (
          <div className="wx-rec-pill">
            <span>录音中 {durationLabel(recording.elapsedSec)}</span>
            <button type="button" onClick={cancelVoiceRecording}>
              取消
            </button>
          </div>
        )}
        {!isDM && (
          <IconButton
            ref={mentionBtnRef}
            size="sm"
            label="@ 提醒群成员"
            active={mentionOpen}
            onClick={() => setMentionOpen((v) => !v)}
          >
            <AtSign size={18} />
          </IconButton>
        )}
        {!isDM && (
          <IconButton size="sm" label="掷防作弊骰子 (1–6点)" disabled={diceRolling} onClick={() => void rollDice()}>
            <Dices size={18} />
          </IconButton>
        )}
        {!isDM && admin && (
          <IconButton size="sm" label="管理员一次性控骰" onClick={() => openDialog({ kind: "adminDice" })}>
            <SlidersHorizontal size={17} />
          </IconButton>
        )}
      </div>

      {/* 宽敞无框输入区 */}
      <textarea
        ref={textareaRef}
        className="wx-textarea"
        value={draft}
        onChange={(e) => setDraft(activeChannelId, e.target.value)}
        placeholder=""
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

      {/* 右下角微信绿发送条 */}
      <div className="wx-composer__foot">
        <span className="wx-composer__hint">Enter 发送 · Shift+Enter 换行</span>
        <button
          type="button"
          className={clsx("wx-send-btn", canSend && "wx-send-btn--ready")}
          disabled={!canSend || sending}
          onClick={() => void submitComposer()}
        >
          {sending ? "发送中…" : "发送(S)"}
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

      {mediaInputNode}
      {audioInputNode}
    </div>
  );
}
