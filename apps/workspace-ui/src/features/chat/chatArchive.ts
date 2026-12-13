import { api } from "@/core/api";
import { chatEndpoint, chatUser, useConn } from "@/core/conn";
import type { ChatMessage } from "./types";

/**
 * 本机聊天记录。服务器只中转消息、不保存聊天内容，所以这里保存的就是唯一的一份：
 * - 桌面端：保存在本机文件夹（可在设置里换位置），图片/语音等附件也复制到本机；
 * - 网页端：保存在当前浏览器里。
 * 清除后无法找回。
 */

export interface ArchiveInfo {
  dir: string;
  defaultDir: string;
  isDefault: boolean;
  sizeBytes: number;
  messageCount: number;
  mediaCount: number;
}

const CLOUD_MEDIA_PREFIX = "/api/v1/chat/media/";
const LOCAL_MEDIA_PREFIX = "/api/v1/chat-archive/media/";

/** 桌面端（本机内核）用文件夹保存；网页端用浏览器存储。 */
export function archiveOnDisk(): boolean {
  return useConn.getState().mode === "local";
}

function ownerKey(): string {
  const u = chatUser();
  return String((u && (u.username || u.id)) || "").toLowerCase();
}

// ---------------------------------------------------------------- 网页端：IndexedDB
const DB_NAME = "huahua_chat_archive";
const STORE = "messages";
let dbPromise: Promise<IDBDatabase> | null = null;

function openDb(): Promise<IDBDatabase> {
  if (dbPromise) return dbPromise;
  dbPromise = new Promise((resolve, reject) => {
    const req = indexedDB.open(DB_NAME, 1);
    req.onupgradeneeded = () => {
      const db = req.result;
      if (!db.objectStoreNames.contains(STORE)) {
        const os = db.createObjectStore(STORE, { keyPath: "k" });
        os.createIndex("oc", "oc");
        os.createIndex("o", "o");
      }
    };
    req.onsuccess = () => resolve(req.result);
    req.onerror = () => {
      dbPromise = null;
      reject(req.error);
    };
  });
  return dbPromise;
}

function idbDone(tx: IDBTransaction): Promise<void> {
  return new Promise((resolve, reject) => {
    tx.oncomplete = () => resolve();
    tx.onerror = () => reject(tx.error);
    tx.onabort = () => reject(tx.error);
  });
}

async function idbPut(owner: string, msgs: ChatMessage[]) {
  const db = await openDb();
  const tx = db.transaction(STORE, "readwrite");
  const os = tx.objectStore(STORE);
  for (const m of msgs) os.put({ k: `${owner}|${m.id}`, o: owner, oc: `${owner}|${m.channelId}`, m });
  await idbDone(tx);
}

async function idbChannel(owner: string, channelId: string): Promise<ChatMessage[]> {
  const db = await openDb();
  const tx = db.transaction(STORE, "readonly");
  const req = tx.objectStore(STORE).index("oc").getAll(`${owner}|${channelId}`);
  const rows: any[] = await new Promise((resolve, reject) => {
    req.onsuccess = () => resolve(req.result || []);
    req.onerror = () => reject(req.error);
  });
  return rows.map((r) => r.m as ChatMessage);
}

async function idbClear(owner: string) {
  const db = await openDb();
  const tx = db.transaction(STORE, "readwrite");
  const idx = tx.objectStore(STORE).index("o");
  const req = idx.openKeyCursor(IDBKeyRange.only(owner));
  req.onsuccess = () => {
    const cur = req.result;
    if (!cur) return;
    tx.objectStore(STORE).delete(cur.primaryKey);
    cur.continue();
  };
  await idbDone(tx);
}

// ---------------------------------------------------------------- 写入（合并批量）
let queue: ChatMessage[] = [];
let flushTimer: number | null = null;

async function flush() {
  flushTimer = null;
  const batch = queue;
  queue = [];
  if (batch.length === 0) return;
  const owner = ownerKey();
  if (!owner) return;
  try {
    if (archiveOnDisk()) {
      const route = chatEndpoint();
      await api.post(
        "/api/v1/chat-archive/append",
        { messages: batch, media: route.cloud ? { base: route.base, token: route.token } : null },
        { skipAuthPrompt: true, skipLicensePrompt: true }
      );
    } else {
      await idbPut(owner, batch);
    }
  } catch {
    /* 保存失败不打扰聊天 */
  }
}

/** 把消息存进本机记录（按消息 ID 去重）。 */
export function archiveMessages(msgs: ChatMessage[] | null | undefined) {
  const list = (msgs || []).filter((m) => m && m.id && m.channelId && !String(m.id).startsWith("tmp_"));
  if (list.length === 0) return;
  queue.push(...list);
  if (flushTimer === null) flushTimer = window.setTimeout(() => void flush(), 300);
}

/** 本机记录里的附件改用本机副本（服务器上的附件只临时保留）。 */
function useLocalMedia(m: ChatMessage): ChatMessage {
  if (!archiveOnDisk() || !m.mediaUrl || !m.mediaUrl.startsWith(CLOUD_MEDIA_PREFIX)) return m;
  return { ...m, mediaUrl: LOCAL_MEDIA_PREFIX + m.mediaUrl.slice(CLOUD_MEDIA_PREFIX.length) };
}

function matches(m: ChatMessage, q: string): boolean {
  const k = q.toLowerCase();
  return [m.text, m.mediaName, m.transcript, m.displayName].some((v) => String(v || "").toLowerCase().includes(k));
}

/** 读取本机记录（按序号升序）。 */
export async function archiveQuery(
  channelId: string,
  opts: { beforeSeq?: number; limit?: number; q?: string } = {}
): Promise<{ messages: ChatMessage[]; hasMore: boolean }> {
  const owner = ownerKey();
  const limit = opts.limit || 50;
  if (!owner || !channelId) return { messages: [], hasMore: false };
  await flush();
  try {
    let list: ChatMessage[];
    if (archiveOnDisk()) {
      const params = new URLSearchParams({ channelId, limit: String(opts.q ? 500 : limit) });
      if (opts.beforeSeq) params.set("beforeSeq", String(opts.beforeSeq));
      const res = await api<{ messages?: ChatMessage[]; hasMore?: boolean }>(
        `/api/v1/chat-archive/messages?${params.toString()}`,
        { skipAuthPrompt: true, skipLicensePrompt: true }
      );
      list = res.messages || [];
      if (!opts.q) return { messages: list.map(useLocalMedia), hasMore: Boolean(res.hasMore) };
    } else {
      list = (await idbChannel(owner, channelId)).sort((a, b) => a.seqId - b.seqId);
      if (opts.beforeSeq) list = list.filter((m) => m.seqId < (opts.beforeSeq as number));
    }
    if (opts.q) list = list.filter((m) => matches(m, opts.q as string));
    const hasMore = list.length > limit;
    return { messages: list.slice(-limit).map(useLocalMedia), hasMore };
  } catch {
    return { messages: [], hasMore: false };
  }
}

/** 撤回：本机记录里也改成撤回状态。 */
export async function archiveRecall(m: ChatMessage) {
  const owner = ownerKey();
  if (!owner || !m || !m.id) return;
  await flush();
  try {
    if (archiveOnDisk()) {
      await api.post("/api/v1/chat-archive/recall", { message: m }, { skipAuthPrompt: true, skipLicensePrompt: true });
    } else {
      await idbPut(owner, [m]);
    }
  } catch {
    /* ignore */
  }
}

/** 合并服务器与本机的消息（按 ID 去重，服务器版本优先，按序号排序）。 */
export function mergeMessages(server: ChatMessage[], local: ChatMessage[]): ChatMessage[] {
  const byId = new Map<string, ChatMessage>();
  for (const m of local) byId.set(m.id, m);
  for (const m of server) byId.set(m.id, m);
  return [...byId.values()].sort((a, b) => (a.seqId || 0) - (b.seqId || 0));
}

// ---------------------------------------------------------------- 设置页
export async function archiveInfo(): Promise<ArchiveInfo | null> {
  if (!archiveOnDisk()) return null;
  const res = await api<{ archive: ArchiveInfo }>("/api/v1/chat-archive/config", { skipAuthPrompt: true });
  return res.archive;
}

export async function archiveSetDir(dir: string): Promise<ArchiveInfo> {
  await flush();
  const res = await api.post<{ archive: ArchiveInfo }>("/api/v1/chat-archive/config", { dir });
  return res.archive;
}

/** 永久清除本账号在这台电脑上的聊天记录。 */
export async function archiveClear(): Promise<void> {
  queue = [];
  if (archiveOnDisk()) {
    await api.post("/api/v1/chat-archive/clear", {});
    return;
  }
  const owner = ownerKey();
  if (owner) await idbClear(owner);
}
