import { KIND_PATHS, LANE_PATHS, type Lane } from "./lanes";

/** 轨道头、素材面板用的分类小图标，颜色跟着分类 */
export function LaneIcon({ lane, kind = "" }: { lane: Lane; kind?: string }) {
  return (
    <svg className="lane-ic" data-lane={lane} viewBox="0 0 24 24" aria-hidden style={{ color: `var(--hh-lane-${lane})` }}>
      <path d={KIND_PATHS[kind] || LANE_PATHS[lane]} fill="none" stroke="currentColor" strokeWidth={2.2} strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  );
}
