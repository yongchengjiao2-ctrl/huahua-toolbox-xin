/** 聊天领域类型（与后端 internal/chat/types.go 字段保持一致） */

export type MediaKind = "" | "image" | "video" | "voice" | "sticker" | "dice";
export type ChannelKind = "group" | "custom" | "direct";

export interface ReplyPreview {
  messageId?: string;
  id?: string;
  senderId?: string;
  displayName: string;
  text: string;
  mediaKind?: string;
}

export interface ChatMessage {
  seqId: number;
  id: string;
  clientMsgId?: string;
  channelId: string;
  senderId: string;
  displayName: string;
  roleBadge?: string;
  groupName?: string;
  avatarUrl?: string;
  text: string;
  replyToId?: string;
  replyPreview?: ReplyPreview | null;
  mentionUserIds?: string[];
  mentionAll?: boolean;
  mediaKind?: MediaKind | string;
  mediaUrl?: string;
  mediaFileId?: string;
  mediaName?: string;
  mediaDuration?: number;
  transcript?: string;
  stickerCode?: string;
  diceValue?: number;
  recalled?: boolean;
  recalledBy?: string;
  createdAt: string;
}

export interface ChatChannel {
  id: string;
  groupId?: string;
  name: string;
  kind: ChannelKind | string;
  ownerId?: string;
  memberIds?: string[];
  peerUserId?: string;
  peerOnline?: boolean;
  lastSeqId?: number;
  lastReadSeqId?: number;
  unreadCount?: number;
  hasMentionUnread?: boolean;
  lastPreview?: string;
  lastMessageAt?: string;
}

export interface ChatProfile {
  userId: string;
  username?: string;
  displayName?: string;
  role?: string;
  avatarUrl?: string;
  statusText?: string;
  signature?: string;
  friendCode?: string;
  phoneMasked?: string;
  online?: boolean;
  lastSeenAt?: string;
}

export interface FriendProfile {
  userId: string;
  username: string;
  displayName: string;
  remark?: string;
  avatarUrl?: string;
  signature?: string;
  friendCode?: string;
  phoneMasked?: string;
  online: boolean;
  channelId: string;
  createdAt?: string;
}

export interface FriendRequest {
  id: string;
  fromUserId: string;
  fromName: string;
  fromAvatar?: string;
  fromFriendCode?: string;
  toUserId: string;
  greeting?: string;
  source: "search" | "lan" | "friend_code" | string;
  status: "pending" | "accepted" | "rejected" | string;
  createdAt: string;
  handledAt?: string;
}

export interface UserSearchResult {
  userId: string;
  username: string;
  displayName: string;
  avatarUrl?: string;
  signature?: string;
  friendCode?: string;
  phoneMasked?: string;
  online: boolean;
  isFriend: boolean;
  requestStatus: "" | "pending_outgoing" | "pending_incoming" | "accepted" | string;
  requestId?: string;
}

export interface LANPeerView {
  userId: string;
  username: string;
  displayName: string;
  friendCode?: string;
  avatarUrl?: string;
  lanIp: string;
  httpPort: number;
  machineId?: string;
  lastSeen: string;
  isFriend: boolean;
  requestPending: boolean;
  requestStatus?: string;
}

export interface LANDiscoveryStatus {
  enabled: boolean;
  running: boolean;
  degraded: boolean;
  port: number;
  peerCount: number;
  machineId?: string;
  notice?: string;
  lastError?: string;
}

export type ChatPaneTab = "chats" | "friends" | "lan" | "requests";

export interface StickerItem {
  id: string;
  code?: string;
  fileId?: string;
  name?: string;
  label: string;
  url?: string;
  emoji?: string;
  builtin: boolean;
}

export interface ReplyTarget {
  id: string;
  displayName: string;
  text: string;
}

export interface PendingAttachment {
  file: File;
  name: string;
  size: number;
}

export interface SendPayload {
  channelId?: string;
  text?: string;
  mentionUserIds?: string[];
  mentionAll?: boolean;
  mediaKind?: string;
  mediaFileId?: string;
  mediaUrl?: string;
  mediaName?: string;
  mediaDuration?: number;
  transcript?: string;
  stickerCode?: string;
  clientMsgId?: string;
}

export interface SendFailure {
  error: string;
  channelId: string;
}

export interface DiceOverrideItem {
  targetUserId: string;
  targetUsername?: string;
  value: number;
  setByUserId?: string;
  setAt?: string;
}

export interface DiceStageState {
  rolling: boolean;
  face: number;
  finalValue: number | null;
}

/** 聊天对话框（全局唯一宿主渲染） */
export type ChatDialog =
  | { kind: "createGroup" }
  | { kind: "manageGroup"; channelId: string }
  | { kind: "editProfile" }
  | { kind: "memberProfile"; userId: string; fallbackName?: string }
  | { kind: "globalSearch"; query?: string }
  | { kind: "adminDice" }
  | { kind: "stickers"; tab: "emoji" | "custom" }
  | { kind: "lightbox"; media: "image" | "video"; url: string; title: string };

export type SurfaceKind = "page" | "drawer" | "standalone";
