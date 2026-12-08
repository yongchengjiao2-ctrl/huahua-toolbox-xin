import { memo, useMemo } from "react";
import {
  ChevronDown,
  ChevronUp,
  CornerUpLeft,
  Dices,
  Film,
  Pause,
  Play,
} from "lucide-react";
import { authMediaUrl, effectiveUserId } from "@/core/conn";
import { clsx } from "@/core/format";
import { Avatar, Badge } from "@/ui";
import { DiceFaceSvg } from "./DiceSvg";
import { useChatStore } from "./store";
import type { ChatMessage } from "./types";
import {
  HUAHUA_STICKERS,
  clockLabel,
  durationLabel,
  mentionsMe,
  replyTargetId,
  tokenizeText,
} from "./utils";

interface MessageItemProps {
  message: ChatMessage;
  highlighted: boolean;
  playingVoice: boolean;
  voiceProgress: number;
  transcriptExpanded: boolean;
  multiSelectMode?: boolean;
  selected?: boolean;
  translatedText?: string;
  onToggleSelect?: (id: string) => void;
  onZoomRead?: (msg: ChatMessage) => void;
  onOpenContextMenu: (e: React.MouseEvent, msg: ChatMessage) => void;
  registerRowEl: (id: string, el: HTMLDivElement | null) => void;
}

export const MessageItem = memo(function MessageItem({
  message: m,
  highlighted,
  playingVoice,
  voiceProgress,
  transcriptExpanded,
  multiSelectMode = false,
  selected = false,
  translatedText,
  onToggleSelect,
  onZoomRead,
  onOpenContextMenu,
  registerRowEl,
}: MessageItemProps) {
  const openDialog = useChatStore((s) => s.openDialog);
  const requestJumpToMessage = useChatStore((s) => s.requestJumpToMessage);
  const toggleVoicePlay = useChatStore((s) => s.toggleVoicePlay);
  const toggleVoiceTranscript = useChatStore((s) => s.toggleVoiceTranscript);

  const myId = effectiveUserId();
  const mine = m.senderId === myId;
  const tokens = useMemo(() => tokenizeText(m.text || ""), [m.text]);

  if (m.recalled) {
    const label =
      m.text && m.text.includes("撤回了一条消息")
        ? m.text
        : `${m.displayName || "成员"} 撤回了一条消息`;
    return (
      <div
        ref={(el) => registerRowEl(m.id, el)}
        className={clsx("hh-chat-row hh-chat-row--recalled", highlighted && "hh-chat-row--flash")}
      >
        <span className="hh-chat-recalled-pill">{label}</span>
      </div>
    );
  }

  const avatarSrc = m.avatarUrl ? authMediaUrl(m.avatarUrl) : undefined;
  const mediaUrl = m.mediaUrl ? authMediaUrl(m.mediaUrl) : "";
  const quoteId = replyTargetId(m);
  const isMentionedMe = !mine && mentionsMe(m, myId);

  const renderReplyQuote = () => {
    if (!m.replyPreview) return null;
    return (
      <button
        type="button"
        className="hh-chat-quote"
        title="点击定位到原消息"
        onClick={(e) => {
          e.stopPropagation();
          requestJumpToMessage(quoteId);
        }}
      >
        <CornerUpLeft size={12} />
        <span className="hh-chat-quote__author">{m.replyPreview.displayName}</span>
        <span className="hh-chat-quote__text hh-ellipsis">{m.replyPreview.text}</span>
      </button>
    );
  };

  const renderTokenizedText = () => (
    <div className="hh-chat-text hh-selectable">
      {tokens.map((tok, idx) => {
        if (tok.type === "link") {
          return (
            <a
              key={idx}
              href={tok.value}
              target="_blank"
              rel="noopener noreferrer"
              className="hh-chat-link"
            >
              {tok.value}
            </a>
          );
        }
        if (tok.type === "mention") {
          const isMe = tok.all || tok.userId === myId;
          return (
            <span
              key={idx}
              className={clsx("hh-chat-mention-chip", isMe && "hh-chat-mention-chip--me")}
            >
              {tok.value}
            </span>
          );
        }
        return <span key={idx}>{tok.value}</span>;
      })}
    </div>
  );

  const renderBody = () => {
    if (m.mediaKind === "dice") {
      return (
        <div className="hh-chat-dice-card">
          <DiceFaceSvg value={m.diceValue || 1} size={46} />
          <div className="hh-chat-dice-card__meta">
            <div className="hh-chat-dice-card__label">
              <Dices size={12} />
              <span>官方防作弊骰子</span>
            </div>
            <div className="hh-chat-dice-card__val hh-num">{Number(m.diceValue || 1)} 点</div>
          </div>
        </div>
      );
    }

    if (m.mediaKind === "sticker") {
      if (mediaUrl) {
        return (
          <button
            type="button"
            className="hh-chat-sticker-img-btn"
            title="点击查看大图"
            onClick={() =>
              openDialog({
                kind: "lightbox",
                media: "image",
                url: mediaUrl,
                title: m.mediaName || m.text || "表情预览",
              })
            }
          >
            <img loading="lazy" src={mediaUrl} alt={m.text || "表情"} />
          </button>
        );
      }
      const st = HUAHUA_STICKERS.find((s) => s.code === m.stickerCode) || {
        emoji: m.stickerCode && m.stickerCode.length <= 4 ? m.stickerCode : "❀",
        label: (m.text || "").replace(/^\[表情\]\s*/, "") || "表情",
      };
      return (
        <div className="hh-chat-sticker-card">
          <div className="hh-chat-sticker-card__emoji">{st.emoji}</div>
          <div className="hh-chat-sticker-card__label">{st.label}</div>
        </div>
      );
    }

    if (m.mediaKind === "image") {
      return (
        <div className={clsx("hh-chat-bubble", mine && "hh-chat-bubble--mine")}>
          {renderReplyQuote()}
          {m.text && m.text !== "[图片]" && <div className="hh-chat-caption">{m.text}</div>}
          <button
            type="button"
            className="hh-chat-img-btn"
            onClick={() =>
              openDialog({
                kind: "lightbox",
                media: "image",
                url: mediaUrl,
                title: m.mediaName || "图片预览",
              })
            }
          >
            <img
              className="hh-chat-media-img"
              loading="lazy"
              src={mediaUrl}
              alt={m.mediaName || "聊天图片"}
              onLoad={() => {
                if (useChatStore.getState().nearBottom) {
                  useChatStore.getState().requestScrollToBottom();
                }
              }}
            />
          </button>
        </div>
      );
    }

    if (m.mediaKind === "video") {
      const durTxt = m.mediaDuration && m.mediaDuration > 0 ? durationLabel(m.mediaDuration) : "视频";
      return (
        <div className={clsx("hh-chat-bubble", mine && "hh-chat-bubble--mine")}>
          {renderReplyQuote()}
          {m.text && !m.text.startsWith("[视频]") && <div className="hh-chat-caption">{m.text}</div>}
          <button
            type="button"
            className="hh-chat-video-tile"
            onClick={() =>
              openDialog({
                kind: "lightbox",
                media: "video",
                url: mediaUrl,
                title: m.mediaName || "视频播放",
              })
            }
          >
            <span className="hh-chat-video-tile__play">
              <Play size={18} fill="currentColor" />
            </span>
            <span className="hh-chat-video-tile__meta">
              <span className="hh-chat-video-tile__name hh-ellipsis">
                <Film size={13} />
                <span>{m.mediaName || "视频附件"}</span>
              </span>
              <span className="hh-chat-video-tile__dur hh-num">{durTxt}</span>
            </span>
          </button>
        </div>
      );
    }

    if (m.mediaKind === "voice") {
      const secs = m.mediaDuration && m.mediaDuration > 0 ? Math.max(1, Math.ceil(m.mediaDuration)) : 3;
      const transText =
        m.transcript ||
        (m.text && !m.text.startsWith("[语音") ? m.text : "语音消息清晰，点击播放键按需流式试听原声。");
      return (
        <div className={clsx("hh-chat-voice-card", mine && "hh-chat-voice-card--mine")}>
          {renderReplyQuote()}
          <div className="hh-chat-voice-row">
            <button
              type="button"
              className={clsx("hh-chat-voice-play", playingVoice && "hh-chat-voice-play--active")}
              onClick={() => toggleVoicePlay(m.id, m.mediaUrl || "")}
            >
              {playingVoice ? <Pause size={13} /> : <Play size={13} fill="currentColor" />}
              <span>{playingVoice ? "暂停" : "播放"}</span>
            </button>
            <div className="hh-chat-voice-track">
              <div
                className="hh-chat-voice-fill"
                style={{ width: `${playingVoice ? voiceProgress : 0}%` }}
              />
            </div>
            <span className="hh-chat-voice-sec hh-num">{secs}″</span>
          </div>
          <div className="hh-chat-voice-foot">
            <span className="hh-xs hh-subtle">按需加载音频流</span>
            <button
              type="button"
              className="hh-chat-voice-trans-btn"
              onClick={() => toggleVoiceTranscript(m.id)}
            >
              {transcriptExpanded ? <ChevronUp size={12} /> : <ChevronDown size={12} />}
              <span>{transcriptExpanded ? "收起语音转文字" : "展开语音转文字"}</span>
            </button>
          </div>
          {transcriptExpanded && (
            <div className="hh-chat-transcript hh-selectable">{transText}</div>
          )}
        </div>
      );
    }

    return (
      <div
        className={clsx("hh-chat-bubble", mine && "hh-chat-bubble--mine")}
        onDoubleClick={() => onZoomRead?.(m)}
        title="右键查看更多操作 · 双击放大阅读"
      >
        {renderReplyQuote()}
        {renderTokenizedText()}
      </div>
    );
  };

  return (
    <div
      ref={(el) => registerRowEl(m.id, el)}
      className={clsx(
        "hh-chat-row",
        mine && "hh-chat-row--mine",
        highlighted && "hh-chat-row--flash",
        multiSelectMode && "hh-chat-row--selectable",
        selected && "hh-chat-row--selected"
      )}
      onClick={() => {
        if (multiSelectMode) onToggleSelect?.(m.id);
      }}
      onContextMenu={(e) => onOpenContextMenu(e, m)}
    >
      {multiSelectMode && (
        <input
          type="checkbox"
          className="wx-msg-checkbox"
          checked={selected}
          onChange={() => onToggleSelect?.(m.id)}
          onClick={(e) => e.stopPropagation()}
          aria-label="选择此消息"
        />
      )}

      <button
        type="button"
        className="hh-chat-msg-avatar"
        title="点击查看成员资料卡"
        onClick={(e) => {
          if (multiSelectMode) return;
          e.stopPropagation();
          if (mine) openDialog({ kind: "editProfile" });
          else openDialog({ kind: "memberProfile", userId: m.senderId, fallbackName: m.displayName });
        }}
      >
        <Avatar name={m.displayName || m.senderId} src={avatarSrc} size={36} square />
      </button>

      <div className="hh-chat-msg-col">
        <div className="hh-chat-msg-meta">
          <span className="hh-chat-msg-author">{m.displayName}</span>
          {m.roleBadge && <Badge tone="neutral">{m.roleBadge}</Badge>}
          {m.mentionAll ? (
            <Badge tone="warning" solid>
              @所有人
            </Badge>
          ) : isMentionedMe ? (
            <Badge tone="warning" solid>
              @我
            </Badge>
          ) : null}
          <span className="hh-chat-msg-time hh-num">{clockLabel(m.createdAt, true)}</span>
        </div>

        {renderBody()}

        {translatedText && (
          <div className="wx-msg-translation">
            <div className="wx-msg-translation__text">{translatedText}</div>
            <div className="wx-msg-translation__foot">花花翻译</div>
          </div>
        )}
      </div>
    </div>
  );
});
