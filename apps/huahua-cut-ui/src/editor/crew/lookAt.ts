import { useCut } from "@/lib/store";
import type { EngineEvent, Track } from "@/lib/types";
import { scrollFor } from "./motion";
import { follow, timeline } from "./state";

/**
 * 有一段要落下（或刚落下）：它的轨道不在视野里就滚过去。返回有没有滚动。
 * 用户正在自己滚动、按着鼠标、播放，或关掉「跟随执行」时不动。
 */
export function lookAt(ev: EngineEvent): boolean {
  const tl = timeline.current, st = useCut.getState(), now = performance.now();
  if (!tl || st.settings.followOff || st.playing || st.inside.length || !follow.free(now)) return false;
  const patch = (ev.type === "mcp.step" ? ev.data?.patch : ev.data) as { tracks?: Record<string, Track> } | undefined;
  const made = ev.results?.[0], id = made?.clipIds?.at(-1);
  if (!id) return false; // 标记、导入素材，没有片段落下
  const on = Object.values(patch?.tracks ?? {}).find((t) => t.clips.some((c) => c.id === id))?.id ?? made!.trackId;
  const row = tl.rows.find((r) => r.track.id === on), el = tl.scroller;
  if (!row) return false; // 轨道还没建出来，放下去以后再看一次
  const was = el.scrollTop, to = scrollFor(row, was, el.clientHeight, tl.ruler);
  if (Math.abs(to - was) < 1) return false;
  el.scrollTop = to;
  if (Math.abs(el.scrollTop - was) < 1) return false; // 已经到头了
  follow.moved(now);
  return true;
}
