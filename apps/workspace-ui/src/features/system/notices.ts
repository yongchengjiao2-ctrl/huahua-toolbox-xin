import { create } from "zustand";
import { api } from "@/core/api";
import { effectiveUserId } from "@/core/conn";
import { navigate, useRoute } from "@/core/router";
import { useUi } from "@/core/ui-store";
import { toast } from "@/ui";

export interface NoticeItem {
  id: string;
  kind: "announcement" | "bug" | "chat" | "system";
  title: string;
  body?: string;
  time?: string | number;
  unread: boolean;
  /** 点击通知时执行（例如打开公告详情 / 跳转 Bug 回执） */
  onOpen?: () => void;
}

export interface SystemAnnouncement {
  id?: string;
  version: number;
  title: string;
  content: string;
  marqueeText?: string;
  popupOnBoot?: boolean;
  popupEnabled?: boolean;
  level?: string;
  updatedBy?: string;
  updatedAt?: string;
}

export interface BugReplyNotice {
  id: string;
  title: string;
  status: string;
  statusLabel?: string;
  adminReply?: string;
  repliedBy?: string;
  repliedAt?: string;
  updatedAt?: string;
}

interface NoticeStore {
  items: NoticeItem[];
  announcement: SystemAnnouncement | null;
  announcementUnread: boolean;
  unreadBugReplies: BugReplyNotice[];
  loading: boolean;
  lastSyncedAt: number;
  setItems: (items: NoticeItem[]) => void;
  setAnnouncement: (ann: SystemAnnouncement | null, unread?: boolean) => void;
  refresh: (opts?: { autoPopup?: boolean }) => Promise<void>;
  ackAnnouncement: (version?: number) => Promise<void>;
  markAllRead: () => Promise<void>;
}

/** 防止同一用户的同一公告版本或同一批 Bug 回执在轮询期间重复弹窗/提示 */
let lastTrackedUserId = "";
let lastAutoPoppedAnnVersion = 0;
let lastToastedBugSignature = "";

function resetDedupeIfUserChanged() {
  const uid = effectiveUserId();
  if (uid !== lastTrackedUserId) {
    lastTrackedUserId = uid;
    lastAutoPoppedAnnVersion = 0;
    lastToastedBugSignature = "";
  }
}

function buildNoticeItems(
  ann: SystemAnnouncement | null,
  annUnread: boolean,
  unreadBugReplies: BugReplyNotice[]
): NoticeItem[] {
  const items: NoticeItem[] = [];

  if (ann && (ann.title || ann.content || ann.marqueeText)) {
    items.push({
      id: `ann:${ann.version || 1}`,
      kind: "announcement",
      title: ann.title || "系统公告",
      body: ann.marqueeText || ann.content || "",
      time: ann.updatedAt,
      unread: annUnread,
      onOpen: () => useUi.getState().openSheet("announcement"),
    });
  }

  for (const r of unreadBugReplies) {
    const statusText = r.statusLabel || (r.status === "fixed" ? "已修复" : r.status === "in_progress" ? "处理中" : "已回复");
    items.push({
      id: `bug:${r.id}`,
      kind: "bug",
      title: `Bug 回执 · ${r.title}`,
      body: r.adminReply ? `【${statusText}】${r.adminReply}` : `状态已更新为「${statusText}」`,
      time: r.repliedAt || r.updatedAt,
      unread: true,
      onOpen: () => navigate("bug-feedback"),
    });
  }

  return items;
}

export const useNoticeStore = create<NoticeStore>((set, get) => ({
  items: [],
  announcement: null,
  announcementUnread: false,
  unreadBugReplies: [],
  loading: false,
  lastSyncedAt: 0,

  setItems: (items) => set({ items }),

  setAnnouncement: (ann, unread) => {
    const nextUnread = unread ?? get().announcementUnread;
    const replies = get().unreadBugReplies;
    set({
      announcement: ann,
      announcementUnread: nextUnread,
      items: buildNoticeItems(ann, nextUnread, replies),
    });
  },

  refresh: async (opts = {}) => {
    resetDedupeIfUserChanged();
    set({ loading: true });

    let nextAnn: SystemAnnouncement | null = get().announcement;
    let nextAnnUnread = get().announcementUnread;
    let nextReplies: BugReplyNotice[] = get().unreadBugReplies;

    const [annResult, bugResult] = await Promise.allSettled([
      api<{ announcement?: SystemAnnouncement; unreadPopup?: boolean; unread?: boolean }>("/api/v1/studio/announcements", {
        skipAuthPrompt: true,
        skipLicensePrompt: true,
      }),
      api<{ unreadReplies?: BugReplyNotice[] }>("/api/v1/studio/bug-reports", {
        skipAuthPrompt: true,
        skipLicensePrompt: true,
      }),
    ]);

    const isStandaloneChat = useRoute.getState().form === "standaloneChat";

    if (annResult.status === "fulfilled" && annResult.value?.announcement) {
      const annRes = annResult.value;
      nextAnn = annRes.announcement || null;
      nextAnnUnread = Boolean(annRes.unreadPopup || annRes.unread);
      const popupFlag = Boolean(nextAnn?.popupOnBoot ?? nextAnn?.popupEnabled ?? false);
      const annVer = Number(nextAnn?.version || 0);

      if (
        opts.autoPopup &&
        nextAnnUnread &&
        popupFlag &&
        !isStandaloneChat &&
        annVer > 0 &&
        annVer !== lastAutoPoppedAnnVersion
      ) {
        lastAutoPoppedAnnVersion = annVer;
        const curSheet = useUi.getState().sheet;
        if (!curSheet || curSheet.key !== "announcement") {
          useUi.getState().openSheet("announcement");
        }
      }
    }

    if (bugResult.status === "fulfilled" && bugResult.value) {
      nextReplies = Array.isArray(bugResult.value.unreadReplies) ? bugResult.value.unreadReplies : [];
      if (opts.autoPopup && nextReplies.length > 0 && !isStandaloneChat) {
        const sig = nextReplies.map((r) => `${r.id}:${r.updatedAt || r.repliedAt || ""}`).join("|");
        if (sig !== lastToastedBugSignature) {
          lastToastedBugSignature = sig;
          const latest = nextReplies[0];
          const statusText = latest.statusLabel || latest.status || "已处理";
          toast.info(`管理员已回执您的 Bug 反馈「${latest.title}」（${statusText}）`, {
            title: nextReplies.length > 1 ? `有 ${nextReplies.length} 条新 Bug 回执` : "Bug 修复回执",
            duration: 5500,
            action: {
              label: "查看回执",
              onClick: () => navigate("bug-feedback"),
            },
          });
        }
      }
    }

    set({
      announcement: nextAnn,
      announcementUnread: nextAnnUnread,
      unreadBugReplies: nextReplies,
      items: buildNoticeItems(nextAnn, nextAnnUnread, nextReplies),
      loading: false,
      lastSyncedAt: Date.now(),
    });
  },

  ackAnnouncement: async (version) => {
    const ann = get().announcement;
    const ver = Number(version ?? ann?.version ?? 1);
    if (ver > 0) {
      lastAutoPoppedAnnVersion = Math.max(lastAutoPoppedAnnVersion, ver);
    }
    set((s) => ({
      announcementUnread: false,
      items: buildNoticeItems(s.announcement, false, s.unreadBugReplies),
    }));
    try {
      await api.post(
        "/api/v1/studio/announcements/ack",
        { version: ver },
        { skipAuthPrompt: true, skipLicensePrompt: true }
      );
    } catch {
      /* ignore network ack error */
    }
  },

  markAllRead: async () => {
    const { announcement, announcementUnread, unreadBugReplies } = get();
    set((s) => ({
      announcementUnread: false,
      unreadBugReplies: [],
      items: s.items.map((x) => ({ ...x, unread: false })),
    }));

    const tasks: Promise<unknown>[] = [];
    if (announcementUnread && announcement) {
      const ver = Number(announcement.version || 1);
      lastAutoPoppedAnnVersion = Math.max(lastAutoPoppedAnnVersion, ver);
      tasks.push(
        api
          .post("/api/v1/studio/announcements/ack", { version: ver }, { skipAuthPrompt: true, skipLicensePrompt: true })
          .catch(() => undefined)
      );
    }
    for (const rep of unreadBugReplies) {
      tasks.push(
        api
          .post("/api/v1/studio/bug-reports/ack", { reportId: rep.id }, { skipAuthPrompt: true, skipLicensePrompt: true })
          .catch(() => undefined)
      );
    }
    if (tasks.length > 0) {
      await Promise.allSettled(tasks);
      await get().refresh({ autoPopup: false });
    }
  },
}));

export function refreshSystemNotices(autoPopup = false): Promise<void> {
  return useNoticeStore.getState().refresh({ autoPopup });
}

export function useNotices() {
  const items = useNoticeStore((s) => s.items);
  const markAllRead = useNoticeStore((s) => s.markAllRead);
  return { items, unreadCount: items.filter((x) => x.unread).length, markAllRead };
}
