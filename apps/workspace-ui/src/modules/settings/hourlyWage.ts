import { useCallback, useEffect, useState } from "react";

export type WageMode = "monthly" | "daily" | "hourly";

export interface HourlyWageConfig {
  mode: WageMode;
  amount: number;
  workDaysPerMonth: number;
  startTime: string;
  endTime: string;
  showInHeader: boolean;
  privacyMask: boolean;
}

export interface HourlyWageSnapshot {
  hourlyRate: number;
  dailyRate: number;
  perSecondRate: number;
  earnedToday: number;
  progressPct: number;
  shiftHours: number;
  remainSeconds: number;
  untilStartSeconds: number;
  phase: "before" | "working" | "after";
}

export const HOURLY_WAGE_STORAGE_KEY = "huahua_hourly_wage_v1";
export const HOURLY_WAGE_EVENT = "huahua:wage-config-changed";

export const DEFAULT_HOURLY_WAGE_CONFIG: HourlyWageConfig = {
  mode: "monthly",
  amount: 12000,
  workDaysPerMonth: 21.75,
  startTime: "09:00",
  endTime: "18:00",
  showInHeader: true,
  privacyMask: false,
};

function parseHmToMinutes(raw: string, fallbackMin: number): number {
  const m = /^(\d{1,2}):(\d{2})$/.exec(String(raw || "").trim());
  if (!m) return fallbackMin;
  const hh = Math.max(0, Math.min(23, Number(m[1])));
  const mm = Math.max(0, Math.min(59, Number(m[2])));
  return hh * 60 + mm;
}

export function normalizeHourlyWageConfig(raw: Partial<HourlyWageConfig> | null | undefined): HourlyWageConfig {
  const mode: WageMode =
    raw?.mode === "daily" || raw?.mode === "hourly" || raw?.mode === "monthly" ? raw.mode : "monthly";
  const numAmount = Number(raw?.amount);
  const amount = Number.isFinite(numAmount) && numAmount >= 0 ? numAmount : DEFAULT_HOURLY_WAGE_CONFIG.amount;
  const numDays = Number(raw?.workDaysPerMonth);
  const workDaysPerMonth =
    Number.isFinite(numDays) && numDays >= 1 && numDays <= 31
      ? numDays
      : DEFAULT_HOURLY_WAGE_CONFIG.workDaysPerMonth;
  const startTime = /^\d{1,2}:\d{2}$/.test(String(raw?.startTime || ""))
    ? String(raw!.startTime)
    : DEFAULT_HOURLY_WAGE_CONFIG.startTime;
  const endTime = /^\d{1,2}:\d{2}$/.test(String(raw?.endTime || ""))
    ? String(raw!.endTime)
    : DEFAULT_HOURLY_WAGE_CONFIG.endTime;

  return {
    mode,
    amount,
    workDaysPerMonth,
    startTime,
    endTime,
    showInHeader: typeof raw?.showInHeader === "boolean" ? raw.showInHeader : DEFAULT_HOURLY_WAGE_CONFIG.showInHeader,
    privacyMask: Boolean(raw?.privacyMask),
  };
}

export function loadHourlyWageConfig(): HourlyWageConfig {
  if (typeof window === "undefined") return DEFAULT_HOURLY_WAGE_CONFIG;
  try {
    const raw = window.localStorage.getItem(HOURLY_WAGE_STORAGE_KEY);
    if (!raw) return DEFAULT_HOURLY_WAGE_CONFIG;
    return normalizeHourlyWageConfig(JSON.parse(raw));
  } catch {
    return DEFAULT_HOURLY_WAGE_CONFIG;
  }
}

export function saveHourlyWageConfig(patch: Partial<HourlyWageConfig>): HourlyWageConfig {
  const current = loadHourlyWageConfig();
  const next = normalizeHourlyWageConfig({ ...current, ...patch });
  if (typeof window !== "undefined") {
    try {
      window.localStorage.setItem(HOURLY_WAGE_STORAGE_KEY, JSON.stringify(next));
    } catch {
      /* ignore */
    }
    window.dispatchEvent(new CustomEvent(HOURLY_WAGE_EVENT, { detail: next }));
  }
  return next;
}

export function computeHourlyWageSnapshot(cfg: HourlyWageConfig, now = new Date()): HourlyWageSnapshot {
  const startMin = parseHmToMinutes(cfg.startTime, 9 * 60);
  const endMin = parseHmToMinutes(cfg.endTime, 18 * 60);
  const isOvernight = endMin <= startMin;
  const shiftMinutes = isOvernight
    ? endMin === startMin
      ? 8 * 60
      : 24 * 60 - startMin + endMin
    : endMin - startMin;
  const safeShiftMinutes = Math.max(30, shiftMinutes);
  const shiftHours = safeShiftMinutes / 60;
  const totalShiftSec = safeShiftMinutes * 60;

  let dailyRate = 0;
  let hourlyRate = 0;
  if (cfg.mode === "monthly") {
    dailyRate = cfg.amount / Math.max(1, cfg.workDaysPerMonth);
    hourlyRate = dailyRate / shiftHours;
  } else if (cfg.mode === "daily") {
    dailyRate = cfg.amount;
    hourlyRate = dailyRate / shiftHours;
  } else {
    hourlyRate = cfg.amount;
    dailyRate = hourlyRate * shiftHours;
  }
  const perSecondRate = dailyRate / totalShiftSec;

  const nowSec =
    now.getHours() * 3600 + now.getMinutes() * 60 + now.getSeconds() + now.getMilliseconds() / 1000;
  const startSec = startMin * 60;
  const endSec = endMin * 60;

  let elapsedSec = 0;
  let remainSeconds = 0;
  let untilStartSeconds = 0;
  let phase: "before" | "working" | "after" = "working";

  if (!isOvernight) {
    if (nowSec < startSec) {
      phase = "before";
      elapsedSec = 0;
      untilStartSeconds = Math.max(0, Math.ceil(startSec - nowSec));
      remainSeconds = totalShiftSec;
    } else if (nowSec >= endSec) {
      phase = "after";
      elapsedSec = totalShiftSec;
      remainSeconds = 0;
    } else {
      phase = "working";
      elapsedSec = nowSec - startSec;
      remainSeconds = Math.max(0, Math.ceil(endSec - nowSec));
    }
  } else {
    if (nowSec >= startSec) {
      phase = "working";
      elapsedSec = Math.min(totalShiftSec, nowSec - startSec);
      remainSeconds = Math.max(0, Math.ceil(totalShiftSec - elapsedSec));
    } else if (nowSec < endSec) {
      phase = "working";
      elapsedSec = Math.min(totalShiftSec, 24 * 3600 - startSec + nowSec);
      remainSeconds = Math.max(0, Math.ceil(endSec - nowSec));
    } else {
      phase = "before";
      elapsedSec = 0;
      untilStartSeconds = Math.max(0, Math.ceil(startSec - nowSec));
      remainSeconds = totalShiftSec;
    }
  }

  const ratio = Math.max(0, Math.min(1, elapsedSec / totalShiftSec));
  const earnedToday = dailyRate * ratio;
  const progressPct = ratio * 100;

  return {
    hourlyRate,
    dailyRate,
    perSecondRate,
    earnedToday,
    progressPct,
    shiftHours,
    remainSeconds,
    untilStartSeconds,
    phase,
  };
}

export function formatCountdownHms(totalSec: number): string {
  const s = Math.max(0, Math.floor(totalSec));
  const hh = Math.floor(s / 3600);
  const mm = Math.floor((s % 3600) / 60);
  const ss = s % 60;
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${pad(hh)}:${pad(mm)}:${pad(ss)}`;
}

export function formatCurrencyValue(val: number, masked = false): string {
  if (masked) return "****";
  if (!Number.isFinite(val)) return "0.00";
  return val.toLocaleString("zh-CN", {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  });
}

export function useHourlyWageLive(tickMs = 1000) {
  const [config, setConfig] = useState<HourlyWageConfig>(() => loadHourlyWageConfig());
  const [now, setNow] = useState<Date>(() => new Date());

  useEffect(() => {
    const sync = () => setConfig(loadHourlyWageConfig());
    const onStorage = (ev: StorageEvent) => {
      if (!ev.key || ev.key === HOURLY_WAGE_STORAGE_KEY) sync();
    };
    window.addEventListener(HOURLY_WAGE_EVENT, sync);
    window.addEventListener("storage", onStorage);
    return () => {
      window.removeEventListener(HOURLY_WAGE_EVENT, sync);
      window.removeEventListener("storage", onStorage);
    };
  }, []);

  useEffect(() => {
    const timer = window.setInterval(() => setNow(new Date()), tickMs);
    return () => window.clearInterval(timer);
  }, [tickMs]);

  const updateConfig = useCallback((patch: Partial<HourlyWageConfig>) => {
    const next = saveHourlyWageConfig(patch);
    setConfig(next);
  }, []);

  const togglePrivacyMask = useCallback(() => {
    const cur = loadHourlyWageConfig();
    const next = saveHourlyWageConfig({ privacyMask: !cur.privacyMask });
    setConfig(next);
  }, []);

  const snapshot = computeHourlyWageSnapshot(config, now);

  return {
    config,
    snapshot,
    updateConfig,
    togglePrivacyMask,
  };
}
