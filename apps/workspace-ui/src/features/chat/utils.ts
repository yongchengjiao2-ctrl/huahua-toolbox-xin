import { effectiveUserId, isAdmin } from "@/core/conn";
import { isServerMode } from "@/core/session";
import type { ChatChannel, ChatMessage, ChatProfile } from "./types";

/** 常用表情（单击立即独立发送，不清空草稿） */
export const COMMON_EMOJIS = [
  "😀", "😁", "😂", "🤣", "😊", "😍", "😘", "😎",
  "🤩", "🥳", "🤔", "🫡", "😭", "😤", "🤯", "😴",
  "👍", "👎", "👏", "🙌", "🙏", "🤝", "💪", "👌",
  "❤️", "🔥", "✨", "🎉", "💯", "✅", "⚡", "🎬",
  "🎤", "🎨", "🚀", "💰", "☕", "🍀", "🐱", "❀",
  "收到", "好的", "辛苦了", "哈哈哈",
];

/** 内置花花贴纸（旧版消息中 stickerCode 的回退展示） */
export const HUAHUA_STICKERS = [
  { code: "huahua_like", emoji: "❀", label: "花花点赞" },
  { code: "one_take", emoji: "🎬", label: "一次过稿" },
  { code: "power_max", emoji: "🔥", label: "算力拉满" },
  { code: "frame_exact", emoji: "✂", label: "帧精确对齐" },
  { code: "wrap_party", emoji: "🎉", label: "杀青大吉" },
  { code: "coffee_boost", emoji: "☕", label: "灵感续命" },
  { code: "frame_review", emoji: "👀", label: "盯帧审片" },
  { code: "fast_render", emoji: "🚀", label: "秒级出片" },
  { code: "idea_spark", emoji: "💡", label: "灵感暴击" },
  { code: "roger_that", emoji: "🫡", label: "收到马上改" },
  { code: "hit_drama", emoji: "💎", label: "爆款预定" },
  { code: "cat_chill", emoji: "🐱", label: "喘口气先" },
];

export const PROFILE_STATUSES = ["在线", "专注工作", "忙碌", "审片中", "暂时离开", "休息中"];

export const MAX_ATTACHMENT_BYTES = 32 * 1024 * 1024;
export const MAX_STICKER_BYTES = 20 * 1024 * 1024;
export const PAGE_SIZE = 80;

export function makeClientMsgId(): string {
  const rand = Math.random().toString(36).slice(2, 10);
  return `cmsg_${Date.now()}_${rand}`;
}

export function isDirectChannel(channelId: string, channels: ChatChannel[]): boolean {
  const id = String(channelId || "");
  if (id.startsWith("dm:")) return true;
  const ch = channels.find((c) => c.id === id);
  return Boolean(ch && ch.kind === "direct");
}

/** 所有个人用户均可自由拉好友发起群聊 */
export function canCreateCustomGroup(_self?: ChatProfile | null): boolean {
  return true;
}

/** 可 @所有人：管理员 / 群主 / 本机模式 */
export function canMentionAll(ch: ChatChannel | undefined): boolean {
  if (isAdmin()) return true;
  if (ch && ch.ownerId && ch.ownerId === effectiveUserId()) return true;
  return !isServerMode();
}

export function contactName(c: Partial<ChatProfile>): string {
  return (c.displayName || c.username || c.userId || "成员").trim();
}

/** 重名成员追加 (@username) 消歧 */
export function disambiguatedName(contact: Partial<ChatProfile>, all: Partial<ChatProfile>[]): string {
  const base = contactName(contact);
  const dup = (all || []).filter((x) => (x.displayName || x.username || "").trim() === base).length;
  if (dup > 1 && contact.username) return `${base} (@${contact.username})`;
  return base;
}

export function roleBadgeCn(sysRole?: string): string {
  if (sysRole === "admin") return "管理员";
  return "个人账号";
}

export interface RecallState {
  allowed: boolean;
  expired: boolean;
  asAdmin?: boolean;
}

/** 管理员可随时撤回；成员仅可撤回自己 3 分钟内的消息 */
export function recallState(m: ChatMessage | undefined): RecallState {
  if (!m || m.recalled) return { allowed: false, expired: false };
  if (isAdmin()) return { allowed: true, expired: false, asAdmin: true };
  if (m.senderId !== effectiveUserId()) return { allowed: false, expired: false };
  const created = new Date(m.createdAt || 0).getTime();
  if (!created || Number.isNaN(created)) return { allowed: true, expired: false };
  if (Date.now() - created > 180 * 1000) return { allowed: false, expired: true };
  return { allowed: true, expired: false };
}

/** 防伪造骰子文本：去除零宽/控制/空白字符并把半角冒号规范为全角后检测 */
export function isSpoofedDiceText(raw: string): boolean {
  if (!raw) return false;
  const cleaned = String(raw)
    .replace(/[\s\u0000-\u001F\u007F-\u009F\u00AD\u200B-\u200F\u202A-\u202E\u2060-\u206F\uFE00-\uFE0F\uFEFF]/g, "")
    .replace(/:/g, "：");
  return cleaned.includes("🎲掷骰子：") || cleaned.includes("掷骰子：");
}

export function mentionsMe(m: Pick<ChatMessage, "mentionAll" | "mentionUserIds">, myId = effectiveUserId()): boolean {
  return Boolean(m.mentionAll || (Array.isArray(m.mentionUserIds) && m.mentionUserIds.includes(myId)));
}

export function replyTargetId(m: ChatMessage): string {
  return m.replyToId || (m.replyPreview && (m.replyPreview.messageId || m.replyPreview.id)) || "";
}

export function messagePreviewText(m: ChatMessage): string {
  if (m.recalled) return "[已撤回]";
  switch (m.mediaKind) {
    case "image":
      return "[图片]";
    case "video":
      return `[视频] ${m.mediaName || ""}`.trim();
    case "voice":
      return "[语音]";
    case "sticker":
      return m.text || "[表情]";
    case "dice":
      return `[骰子] ${m.diceValue || ""} 点`;
    default:
      return m.text || `[${m.mediaKind || "消息"}]`;
  }
}

export function sameDay(a: string, b: string): boolean {
  const x = new Date(a);
  const y = new Date(b);
  return x.getFullYear() === y.getFullYear() && x.getMonth() === y.getMonth() && x.getDate() === y.getDate();
}

const WEEK = ["日", "一", "二", "三", "四", "五", "六"];
export function dayLabel(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  const now = new Date();
  const y = new Date(now);
  y.setDate(now.getDate() - 1);
  if (d.toDateString() === now.toDateString()) return "今天";
  if (d.toDateString() === y.toDateString()) return "昨天";
  const base = `${d.getMonth() + 1}月${d.getDate()}日 周${WEEK[d.getDay()]}`;
  return d.getFullYear() === now.getFullYear() ? base : `${d.getFullYear()}年${base}`;
}

export function clockLabel(iso: string, withSeconds = false): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  const p = (n: number) => String(n).padStart(2, "0");
  return withSeconds ? `${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}` : `${p(d.getHours())}:${p(d.getMinutes())}`;
}

export function durationLabel(sec?: number): string {
  const s = Math.max(0, Math.round(sec || 0));
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
}

/** 探测音视频时长（秒），最多等待 1.5s */
export function probeMediaDurationSeconds(file: File): Promise<number> {
  return new Promise((resolve) => {
    const isMedia = /\.(mp4|m4v|mov|webm|wav|mp3|m4a|aac|ogg)$/i.test(file.name || "") || /^(video|audio)\//i.test(file.type || "");
    if (!isMedia) return resolve(0);
    const isVideo = (file.type || "").startsWith("video/") || /\.(mp4|m4v|mov)$/i.test(file.name || "");
    const el = document.createElement(isVideo ? "video" : "audio");
    const objUrl = URL.createObjectURL(file);
    let settled = false;
    const finish = (sec: number) => {
      if (settled) return;
      settled = true;
      URL.revokeObjectURL(objUrl);
      resolve(Number.isFinite(sec) && sec > 0 ? Number(sec.toFixed(1)) : 0);
    };
    const timer = window.setTimeout(() => finish(0), 1500);
    el.preload = "metadata";
    el.onloadedmetadata = () => {
      window.clearTimeout(timer);
      finish(el.duration);
    };
    el.onerror = () => {
      window.clearTimeout(timer);
      finish(0);
    };
    el.src = objUrl;
  });
}

/** 无麦克风时生成内置测试语音（16kHz 单声道 WAV 三音阶） */
export function createSyntheticVoiceWavFile(durationSec = 2.4): File {
  const sampleRate = 16000;
  const numSamples = Math.floor(sampleRate * durationSec);
  const buffer = new ArrayBuffer(44 + numSamples * 2);
  const view = new DataView(buffer);
  const writeStr = (off: number, s: string) => {
    for (let i = 0; i < s.length; i++) view.setUint8(off + i, s.charCodeAt(i));
  };
  writeStr(0, "RIFF");
  view.setUint32(4, 36 + numSamples * 2, true);
  writeStr(8, "WAVE");
  writeStr(12, "fmt ");
  view.setUint32(16, 16, true);
  view.setUint16(20, 1, true);
  view.setUint16(22, 1, true);
  view.setUint32(24, sampleRate, true);
  view.setUint32(28, sampleRate * 2, true);
  view.setUint16(32, 2, true);
  view.setUint16(34, 16, true);
  writeStr(36, "data");
  view.setUint32(40, numSamples * 2, true);
  for (let i = 0; i < numSamples; i++) {
    const t = i / sampleRate;
    const freq = t < 0.8 ? 440 : t < 1.6 ? 523.25 : 659.25;
    const env = Math.min(1, i / 800) * Math.max(0, 1 - i / numSamples);
    const sample = Math.sin(2 * Math.PI * freq * t) * 0.28 * env;
    view.setInt16(44 + i * 2, Math.max(-32767, Math.min(32767, Math.floor(sample * 32767))), true);
  }
  return new File([buffer], `花花测试语音_${Date.now()}.wav`, { type: "audio/wav" });
}

/** 消息文本分词：普通文本 / @提及 / 链接 */
export type TextToken = { type: "text"; value: string } | { type: "mention"; value: string; userId?: string; all?: boolean } | { type: "link"; value: string };

const TOKEN_RE = /(@所有人|@全员|@[^\s@()（）]{1,32}\(([^)\s]{1,64})\)|https?:\/\/[^\s<>"']+)/g;

export function tokenizeText(text: string): TextToken[] {
  const out: TextToken[] = [];
  if (!text) return out;
  let last = 0;
  TOKEN_RE.lastIndex = 0;
  let m: RegExpExecArray | null;
  while ((m = TOKEN_RE.exec(text))) {
    if (m.index > last) out.push({ type: "text", value: text.slice(last, m.index) });
    const tok = m[1];
    if (tok.startsWith("http")) out.push({ type: "link", value: tok });
    else if (tok === "@所有人" || tok === "@全员") out.push({ type: "mention", value: tok, all: true });
    else {
      const name = tok.slice(0, tok.lastIndexOf("("));
      out.push({ type: "mention", value: name, userId: m[2] });
    }
    last = m.index + tok.length;
  }
  if (last < text.length) out.push({ type: "text", value: text.slice(last) });
  return out;
}
