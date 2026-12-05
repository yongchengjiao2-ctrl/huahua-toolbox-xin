import { useCallback, useEffect, useRef, useState } from "react";
import { api } from "@/core/api";

export interface SalaryConfig {
  configured?: boolean;
  monthlySalary: number;
  workDays: number;
  dailyHours: number;
  startMinute: number;
  endMinute: number;
  lunchStartMinute?: number;
  lunchEndMinute?: number;
  pausedAt?: string | null;
  reminderEnabled?: boolean;
}

export interface SalaryView {
  config: SalaryConfig;
  perSecond: number;
  dailySalary: number;
  hourlySalary: number;
  workedSeconds: number;
  earnedToday: number;
  remainingSeconds: number;
  statusLabel: string;
}

export interface LiveSalary extends SalaryView {
  liveWorked: number;
  liveEarned: number;
  liveRemaining: number;
}

/** 旧版 liveSalarySnapshot：基于拉取时刻做本地外推（仅「工作中」且未暂停时累加） */
export function liveSalarySnapshot(s: SalaryView | null, fetchedAt: number, now = Date.now()): LiveSalary | null {
  if (!s || !s.config) return null;
  const elapsed = Math.max(0, (now - fetchedAt) / 1000);
  const working = s.statusLabel === "工作中" && !s.config.pausedAt;
  return {
    ...s,
    liveWorked: (s.workedSeconds || 0) + (working ? elapsed : 0),
    liveEarned: (s.earnedToday || 0) + (working ? elapsed * (s.perSecond || 0) : 0),
    liveRemaining: Math.max(0, (s.remainingSeconds || 0) - elapsed),
  };
}

/** 首页状态：秒薪计时器 + 旧版服务端常用收藏（/api/v1/studio/home） */
export function useHomeStudio() {
  const [salary, setSalaryRaw] = useState<SalaryView | null>(null);
  const [fetchedAt, setFetchedAt] = useState(0);
  const [favorites, setFavorites] = useState<string[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<Error | null>(null);
  const alive = useRef(true);

  const setSalary = useCallback((s: SalaryView | null) => {
    setSalaryRaw(s);
    setFetchedAt(Date.now());
  }, []);

  const reload = useCallback(async (silent = false) => {
    if (!silent) setLoading(true);
    try {
      const res = await api("/api/v1/studio/home");
      if (!alive.current) return;
      setSalary(res.salary || null);
      setFavorites(res.favorites || []);
      setError(null);
    } catch (e: any) {
      if (alive.current && !silent) setError(e instanceof Error ? e : new Error(String(e)));
    } finally {
      if (alive.current) setLoading(false);
    }
  }, [setSalary]);

  useEffect(() => {
    alive.current = true;
    reload();
    // 每 2 分钟静默校准一次（午休 / 下班等状态切换由服务端判定）
    const id = window.setInterval(() => reload(true), 120000);
    return () => {
      alive.current = false;
      window.clearInterval(id);
    };
  }, [reload]);

  return { salary, fetchedAt, favorites, loading, error, reload, setSalary };
}
