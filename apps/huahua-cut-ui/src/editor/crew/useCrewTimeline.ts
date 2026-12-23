import { useLayoutEffect, type RefObject } from "react";
import { follow, timeline, type TimelineProbe } from "./state";

/** 时间线挂载时登记自己的几何信息；用户滚动、拖滚动条后暂停自动跟随 */
export function useCrewTimeline(scroll: RefObject<HTMLElement | null>, canvas: RefObject<HTMLElement | null>, rows: TimelineProbe["rows"], pad: number, ruler: number) {
  useLayoutEffect(() => {
    if (scroll.current && canvas.current) timeline.current = { scroller: scroll.current, canvas: canvas.current, rows, pad, ruler };
  });
  useLayoutEffect(() => {
    const el = scroll.current;
    if (!el) return;
    const user = () => follow.userScrolled(performance.now());
    const events = ["wheel", "pointerdown", "touchmove"] as const;
    for (const e of events) el.addEventListener(e, user, { passive: true });
    return () => {
      for (const e of events) el.removeEventListener(e, user);
      timeline.current = undefined;
    };
  }, [scroll]);
}
