import { api } from "@/core/api";
import { effectiveUserId, useConn } from "@/core/conn";
import { isInDesktopShell, postDesktopShellMessage } from "@/core/desktop";
import { usePrefs } from "@/core/prefs";
import { useRoute } from "@/core/router";
import { onWorkspaceReady } from "@/core/session";
import { useUi } from "@/core/ui-store";
import { toast } from "@/ui";
import { refreshSystemNotices } from "./notices";
import { resolveSuggestedServerUrl, useUpdaterStore } from "./updaterStore";

const DEFAULT_OFF_WORK_MINUTE = 18 * 60 + 30; // 默认 18:30
const DEFAULT_LEAD_MINUTES = 5;
const NOTICE_POLL_MS = 60_000;
const SALARY_SYNC_MS = 5 * 60_000;

interface LeaveReminderSyncCfg {
  enabled: boolean;
  endMinute: number;
  leadMinutes: number;
  autoShutdown: boolean;
  soundEnabled: boolean;
  snoozeMinutes: number;
}

let cachedLeaveCfg: LeaveReminderSyncCfg = {
  enabled: true,
  endMinute: DEFAULT_OFF_WORK_MINUTE,
  leadMinutes: DEFAULT_LEAD_MINUTES,
  autoShutdown: false,
  soundEnabled: true,
  snoozeMinutes: 10,
};
let remindedDateInMemory = "";
let noticePollTimer: number | null = null;
let offWorkTickTimer: number | null = null;
let salarySyncTimer: number | null = null;
let startupUpdateCheckTimer: number | null = null;
let startupUpdateNotifiedVersion = "";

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

function pushLeaveReminderToNativeHost(cfg: LeaveReminderSyncCfg) {
  if (!isInDesktopShell()) return;
  postDesktopShellMessage({
    type: "leave_reminder_sync",
    action: "leave_reminder_sync",
    enabled: cfg.enabled && usePrefs.getState().offWorkReminderEnabled,
    endMinute: cfg.endMinute,
    leadMinutes: cfg.leadMinutes,
    autoShutdown: cfg.autoShutdown,
    soundEnabled: cfg.soundEnabled,
    snoozeMinutes: cfg.snoozeMinutes,
  });
}

async function syncLeaveReminderAndSalary(): Promise<void> {
  try {
    const lrRes = await api<{ config?: Partial<LeaveReminderSyncCfg> }>("/api/v1/studio/leave-reminder", {
      skipAuthPrompt: true,
      skipLicensePrompt: true,
    });
    if (lrRes?.config) {
      const c = lrRes.config;
      cachedLeaveCfg = {
        enabled: c.enabled !== false,
        endMinute:
          Number.isFinite(Number(c.endMinute)) && Number(c.endMinute) > 0 && Number(c.endMinute) <= 1440
            ? Math.floor(Number(c.endMinute))
            : cachedLeaveCfg.endMinute,
        leadMinutes:
          Number.isFinite(Number(c.leadMinutes)) && Number(c.leadMinutes) >= 1 && Number(c.leadMinutes) <= 60
            ? Math.floor(Number(c.leadMinutes))
            : DEFAULT_LEAD_MINUTES,
        autoShutdown: Boolean(c.autoShutdown),
        soundEnabled: c.soundEnabled !== false,
        snoozeMinutes:
          Number.isFinite(Number(c.snoozeMinutes)) && Number(c.snoozeMinutes) >= 1
            ? Math.floor(Number(c.snoozeMinutes))
            : 10,
      };
      pushLeaveReminderToNativeHost(cachedLeaveCfg);
      return;
    }
  } catch {
    /* fallback to /api/v1/studio/home */
  }

  try {
    const res = await api<{ salary?: { config?: { endMinute?: number; reminderEnabled?: boolean } } }>("/api/v1/studio/home", {
      skipAuthPrompt: true,
      skipLicensePrompt: true,
    });
    const endMin = Number(res?.salary?.config?.endMinute);
    if (Number.isFinite(endMin) && endMin > 0 && endMin <= 1440) {
      cachedLeaveCfg = {
        ...cachedLeaveCfg,
        endMinute: Math.floor(endMin),
        enabled: res?.salary?.config?.reminderEnabled !== false,
      };
      pushLeaveReminderToNativeHost(cachedLeaveCfg);
    }
  } catch {
    /* keep previous or default 18:30 */
  }
}

function tickOffWorkReminder() {
  if (!usePrefs.getState().offWorkReminderEnabled || !cachedLeaveCfg.enabled) return;
  if (useRoute.getState().form === "standaloneChat") return;
  // In desktop shell, LeaveReminderHost.cs drives the native TopMost warm countdown window & bell!
  if (isInDesktopShell()) return;

  const now = new Date();
  const dateKey = getTodayKey(now);
  if (hasRemindedToday(dateKey)) return;

  const endMin = cachedLeaveCfg.endMinute || DEFAULT_OFF_WORK_MINUTE;
  const leadMin = cachedLeaveCfg.leadMinutes || DEFAULT_LEAD_MINUTES;
  const curMin = now.getHours() * 60 + now.getMinutes();
  const triggerMin = Math.max(0, endMin - leadMin);

  if (curMin >= triggerMin && curMin <= endMin && now.getSeconds() <= 10) {
    markRemindedToday(dateKey);
    const label = formatMinuteOfDay(endMin);
    const rem = Math.max(0, endMin - curMin);
    toast.info(
      rem > 0
        ? `距离 ${label} 下班还有 ${rem} 分钟，记得保存剪映与工程草稿！`
        : `${label} 下班时间到啦！记得保存工程草稿，今天做剧辛苦了~`,
      {
        title: "下班离屏提醒",
        duration: 8000,
      }
    );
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
  if (startupUpdateCheckTimer !== null) {
    window.clearTimeout(startupUpdateCheckTimer);
    startupUpdateCheckTimer = null;
  }
}

let runningCheck = false;
let updateGeneration = 0;
function scheduleCheck(delay: number) {
  if (startupUpdateCheckTimer !== null) window.clearTimeout(startupUpdateCheckTimer);
  startupUpdateCheckTimer = window.setTimeout(runStartupAutoUpdateCheck, delay);
}
function updaterBusy() {
  const store = useUpdaterStore.getState();
  return store.checking || ["checking", "downloading", "verifying", "ready_to_install", "installing"].includes(store.status?.state || "");
}
async function runStartupAutoUpdateCheck() {
  if (runningCheck || useRoute.getState().form === "standaloneChat") return;
  runningCheck = true;
  const generation = updateGeneration;
  let delay = 300_000;
  try {
    if (document.hidden || useUi.getState().sheet || updaterBusy()) {
      delay = 15_000;
      return;
    }
    const store = useUpdaterStore.getState();
    const st = await store.fetchStatus();
    if (!st) { delay = 30_000; return; }
    if (!st.autoCheckOnStartup || updaterBusy()) return;
    // v6.9.5：本机模式不再显式传入官方地址，由内核统一解析「官方服务器 + GitHub Releases」双源择新；
    // 仅在连接团队云端服务器时使用该服务器作为更新源。
    const serverUrl = useConn.getState().mode === "remote" ? resolveSuggestedServerUrl() : "";
    const checked = await store.checkNow({ serverUrl: serverUrl || undefined, silent: true });
    if (!checked || checked.state === "error") { delay = 30_000; return; }
    if (generation !== updateGeneration || document.hidden || useUi.getState().sheet || updaterBusy()) {
      delay = 10_000;
      return;
    }
    if (
      checked.state === "available" &&
      checked.hasUpdate &&
      (!checked.isIgnored || checked.release?.mandatory) &&
      checked.release?.version &&
      startupUpdateNotifiedVersion !== checked.release.version
    ) {
      startupUpdateNotifiedVersion = checked.release.version;
      useUi.getState().openSheet("check-update");
      toast.info(`发现新版本 v${checked.release.version}`, { duration: 6000 });
    }
  } catch {
    delay = 30_000;
  } finally {
    runningCheck = false;
    scheduleCheck(generation === updateGeneration ? delay : 1200);
  }
}

/** 工作区就绪：拉取公告与 Bug 回执、同步下班离屏提醒至原生宿主 LeaveReminderHost 并启动轮询 */
onWorkspaceReady(async () => {
  resetTimers();
  updateGeneration++;
  scheduleCheck(1200);
  remindedDateInMemory = "";

  await Promise.allSettled([
    refreshSystemNotices(true),
    syncLeaveReminderAndSalary(),
  ]);

  tickOffWorkReminder();

  noticePollTimer = window.setInterval(() => {
    refreshSystemNotices(true).catch(() => undefined);
  }, NOTICE_POLL_MS);

  offWorkTickTimer = window.setInterval(tickOffWorkReminder, 1000);

  salarySyncTimer = window.setInterval(() => {
    syncLeaveReminderAndSalary().catch(() => undefined);
  }, SALARY_SYNC_MS);

});

function resumeUpdateCheck() {
  if (updateGeneration && !document.hidden && !runningCheck) scheduleCheck(1200);
}
document.addEventListener("visibilitychange", resumeUpdateCheck);
window.addEventListener("online", resumeUpdateCheck);
