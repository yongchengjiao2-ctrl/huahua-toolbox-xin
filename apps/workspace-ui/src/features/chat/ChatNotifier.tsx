import { useEffect } from "react";
import { create } from "zustand";
import { AtSign, MessageCircle, X } from "lucide-react";

/** 新消息横幅：右上角卡片，显示「谁 · 在哪 · 说了什么」，同一会话的连续消息合并计数。 */
export interface ChatBanner {
  key: string; // channelId
  channelId: string;
  sender: string;
  where: string; // 群名 / 私聊
  preview: string;
  mention: boolean;
  count: number;
  at: number;
}

interface NotifierState {
  banners: ChatBanner[];
  push: (b: Omit<ChatBanner, "key" | "count" | "at">) => void;
  dismiss: (key: string) => void;
}

const MAX_BANNERS = 3;
const LIFETIME_MS = 7000;

export const useChatNotifier = create<NotifierState>((set) => ({
  banners: [],
  push: (b) =>
    set((st) => {
      const prev = st.banners.find((x) => x.key === b.channelId);
      const next: ChatBanner = {
        ...b,
        key: b.channelId,
        count: prev ? prev.count + 1 : 1,
        mention: b.mention || Boolean(prev?.mention),
        at: Date.now(),
      };
      const rest = st.banners.filter((x) => x.key !== b.channelId);
      return { banners: [next, ...rest].slice(0, MAX_BANNERS) };
    }),
  dismiss: (key) => set((st) => ({ banners: st.banners.filter((x) => x.key !== key) })),
}));

let openHandler: ((channelId: string) => void) | null = null;
export function setChatBannerOpenHandler(fn: (channelId: string) => void) {
  openHandler = fn;
}

function BannerCard({ b }: { b: ChatBanner }) {
  const dismiss = useChatNotifier((s) => s.dismiss);
  useEffect(() => {
    const t = window.setTimeout(() => dismiss(b.key), b.mention ? LIFETIME_MS * 2 : LIFETIME_MS);
    return () => window.clearTimeout(t);
  }, [b.key, b.at, b.mention, dismiss]);

  const open = () => {
    dismiss(b.key);
    openHandler?.(b.channelId);
  };

  return (
    <div
      className={"hh-chat-banner" + (b.mention ? " is-mention" : "")}
      role="alert"
      onClick={open}
      title="点击查看"
    >
      <div className="hh-chat-banner__av">
        <img src="/brand/huahua-logo-64.png" alt="" draggable={false} />
        <span className="hh-chat-banner__kind">{b.mention ? <AtSign size={10} /> : <MessageCircle size={10} />}</span>
      </div>
      <div className="hh-chat-banner__body">
        <div className="hh-chat-banner__head">
          <strong>{b.sender}</strong>
          <span className="hh-chat-banner__where">{b.mention ? `在「${b.where}」@了你` : b.where}</span>
          {b.count > 1 && <span className="hh-chat-banner__count">{b.count > 99 ? "99+" : b.count} 条</span>}
        </div>
        <div className="hh-chat-banner__text">{b.preview || "[新消息]"}</div>
      </div>
      <button
        type="button"
        className="hh-chat-banner__close"
        aria-label="关闭"
        onClick={(e) => {
          e.stopPropagation();
          dismiss(b.key);
        }}
      >
        <X size={14} />
      </button>
    </div>
  );
}

export function ChatNotifierHost() {
  const banners = useChatNotifier((s) => s.banners);
  if (!banners.length) return null;
  return (
    <div className="hh-chat-banners" aria-live="polite">
      {banners.map((b) => (
        <BannerCard key={b.key} b={b} />
      ))}
    </div>
  );
}
