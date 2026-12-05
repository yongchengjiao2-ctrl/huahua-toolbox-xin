import { api } from "@/core/api";
import { effectiveUserId } from "@/core/conn";
import { usePrefs } from "@/core/prefs";
import { useRoute } from "@/core/router";
import { onWorkspaceReady } from "@/core/session";
import { toast } from "@/ui";
import { refreshSystemNotices } from "./notices";

const DEFAULT_OFF_WORK_MINUTE = 18 * 60 + 30; // 默认 18:30
const NOTICE_POLL_MS = 60_000;
const SALARY_SYNC_MS = 5 * 60_000;

let cachedEndMinute = DEFAULT_OFF_WORK_MINUTE;
let remindedDateInMemory = "";
let noticePollTimer: number | null = null;
let offWorkTickTimer: number | null = null;
let salarySyncTimer: number | null = null;

function offWorkStorageKey(): string {
  return `huahua_v7_offwork_reminded_${effectiveUserId()}`;
}

function getTodayKey(now: Date): string {
  return `${now.getFullYear()}-${now.getMonth() + 1}-${now.getDate()}`;
}

function hasRemindedToday(dateKey: string): boolean {
  if (remindedDateInMemory === dateKey) return true;
  try {
    return localStorage.getItem(offWorkStorageKey()) === dateKey;
  } catch {
    return false;
  }
}

function markRemindedToday(dateKey: string) {
  remindedDateInMemory = dateKey;
  try {
    localStorage.setItem(offWorkStorageKey(), dateKey);
  } catch {
    /* ignore */
  }
}

function formatMinuteOfDay(totalMinutes: number): string {
  const clamped = Math.max(0, Math.min(23 * 60 + 59, Math.floor(totalMinutes)));
  const hh = String(Math.floor(clamped / 60)).padStart(2, "0");
  const mm = String(clamped % 60).padStart(2, "0");
  return `${hh}:${mm}`;
}

async function syncOffWorkMinuteFromSalary(): Promise<void> {
  try {
    const res = await api<{ salary?: { config?: { endMinute?: number } } }>("/api/v1/studio/home", {
      skipAuthPrompt: true,
      skipLicensePrompt: true,
    });
    const endMin = Number(res?.salary?.config?.endMinute);
    if (Number.isFinite(endMin) && endMin > 0 && endMin < 24 * 60) {
      cachedEndMinute = Math.floor(endMin);
    }
  } catch {
    /* keep previous or default 18:30 */
  }
}

function tickOffWorkReminder() {
  if (!usePrefs.getState().offWorkReminderEnabled) return;
  if (useRoute.getState().form === "standaloneChat") return;

  const now = new Date();
  const dateKey = getTodayKey(now);
  if (hasRemindedToday(dateKey)) return;

  const endMin = cachedEndMinute || DEFAULT_OFF_WORK_MINUTE;
  const curMin = now.getHours() * 60 + now.getMinutes();
  if (curMin === endMin && now.getSeconds() <= 10) {
    markRemindedToday(dateKey);
    const label = formatMinuteOfDay(endMin);
    toast.info(`${label} 下班时间到啦！记得保存工程草稿，今天做剧辛苦了~`, {
      title: "下班提醒",
      duration: 7000,
    });
  }
}

/** 清理已有定时器，避免重新登录或重复引导时叠加 */
function resetTimers() {
  if (noticePollTimer !== null) {
    window.clearInterval(noticePollTimer);
    noticePollTimer = null;
  }
  if (offWorkTickTimer !== null) {
    window.clearInterval(offWorkTickTimer);
    offWorkTickTimer = null;
  }
  if (salarySyncTimer !== null) {
    window.clearInterval(salarySyncTimer);
    salarySyncTimer = null;
  }
}

/** 工作区就绪：拉取公告与 Bug 回执（未读新公告自动弹出）、同步薪资下班时间并启动定时轮询 */
onWorkspaceReady(async () => {
  resetTimers();
  remindedDateInMemory = "";

  await Promise.allSettled([
    refreshSystemNotices(true),
    syncOffWorkMinuteFromSalary(),
  ]);

  tickOffWorkReminder();

  noticePollTimer = window.setInterval(() => {
    refreshSystemNotices(true).catch(() => undefined);
  }, NOTICE_POLL_MS);

  offWorkTickTimer = window.setInterval(tickOffWorkReminder, 1000);

  salarySyncTimer = window.setInterval(() => {
    syncOffWorkMinuteFromSalary().catch(() => undefined);
  }, SALARY_SYNC_MS);
});
