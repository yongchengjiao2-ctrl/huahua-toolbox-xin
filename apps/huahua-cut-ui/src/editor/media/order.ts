// 素材栏的视图和排序：记在这台电脑上，重开还在。
import { useEffect } from "react";
import { create } from "zustand";
import { api } from "@/lib/api";
import { useCut } from "@/lib/store";
import { DEFAULT_SORT, readSort, type Sort, sortMedia, type Times } from "@/lib/mediaOrder";
import type { Media } from "@/lib/types";

export type MediaView = "big" | "small" | "list";
export const VIEWS: { id: MediaView; name: string }[] = [{ id: "big", name: "大图" }, { id: "small", name: "小图" }, { id: "list", name: "列表" }];
const VIEW = "cut-media-view", SORT = "cut-media-sort";
const read = <T,>(f: () => T, or: T) => { try { return f(); } catch { return or; } };

interface Order { view: MediaView; sort: Sort; times: Times; setView(v: MediaView): void; setSort(s: Sort): void }
export const useOrder = create<Order>((set) => ({
  view: read(() => VIEWS.find((v) => v.id === localStorage.getItem(VIEW))?.id, undefined) ?? "big",
  sort: read(() => readSort(JSON.parse(localStorage.getItem(SORT) || "null")), DEFAULT_SORT),
  times: {},
  setView: (view) => { localStorage.setItem(VIEW, view); set({ view }); },
  setSort: (sort) => { localStorage.setItem(SORT, JSON.stringify(sort)); set({ sort }); },
}));

/** 按素材栏里看到的先后 */
export const shownOrder = (media: Media[]) => { const { sort, times } = useOrder.getState(); return sortMedia(media, sort, times); };

/** 按创建时间排时，把老素材的时间补上。引擎在后台读，这里隔一会儿来拿一次，不等 */
export function useMadeTimes() {
  const pid = useCut((s) => s.project?.id), need = useOrder((s) => s.sort.key === "made" || s.view === "list");
  const missing = useCut((s) => (need ? s.project?.media.filter((m) => !m.madeAt).length || 0 : 0));
  useEffect(() => {
    if (!pid || !missing) return;
    let timer = 0, on = true, tries = 0;
    const ask = async () => {
      const r = await api.mediaTimes(pid).catch(() => undefined);
      if (!on) return;
      if (r) useOrder.setState((s) => ({ times: { ...s.times, ...r.times } }));
      if ((!r || r.pending) && ++tries < 60) timer = window.setTimeout(ask, 700);
    };
    void ask();
    return () => { on = false; clearTimeout(timer); };
  }, [pid, missing]);
}
