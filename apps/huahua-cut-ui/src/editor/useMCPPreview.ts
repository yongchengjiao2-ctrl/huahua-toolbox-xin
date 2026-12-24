import { useLayoutEffect, useState } from "react";
import { useCut } from "@/lib/store";
import type { EngineEvent, Project, Track } from "@/lib/types";

type Preview = { clipIds: string[]; batch: string; project: Project; index: number; total: number };
type Step = Pick<Preview, "batch" | "index" | "total"> & {
  patch: { base: number; order: string[]; tracks: Record<string, Track> };
};

// Observe the existing SSE dispatch while the timeline is mounted. Never
// install tentative tracks in the editor store, history, player or exports.
export function useMCPPreview(project: Project) {
  const [preview, show] = useState<Preview>();
  useLayoutEffect(() => {
    const forward = useCut.getState().onEvent;
    let timer = 0;
    const onEvent = (ev: EngineEvent) => {
      forward(ev);
      if (ev.projectId !== project.id) return;
      if (ev.type === "mcp.cancel") {
        show(old => old?.batch === ev.data ? undefined : old);
        return;
      }
      if (ev.type === "plan" && ["stopped","failed"].includes(ev.data?.status)) {
        show(old => old?.batch === ev.data.id ? undefined : old);
      }
      if (ev.type !== "mcp.step") return;
      const step = ev.data as Step | undefined;
      const base = useCut.getState().project;
      if (!base || base.id !== project.id || step?.patch?.base !== base.rev) return;
      const { batch, index, total, patch } = step;
      const old = new Map(base.tracks.map(t => [t.id, t]));
      const tracks = patch.order.map(id => patch.tracks[id] ?? old.get(id));
      if (!tracks.every((t): t is Track => !!t)) return;
      show({ clipIds: ev.results?.[0]?.clipIds ?? [], batch, index, total, project: { ...base, tracks } });
      // A dropped cancellation or disconnected event stream cannot leave
      // the timeline stuck in preview mode.
      clearTimeout(timer);
      const expire = () => {
        // 等上一个落点、测量响度时可能好几秒没有新的一步，只要还在执行就留着
        const live = useCut.getState().plans.find(p => p.id === batch);
        if (live?.status === "paused" || live?.status === "running") timer = window.setTimeout(expire, 1800);
        else show(undefined);
      };
      timer = window.setTimeout(expire, 1800);
    };
    useCut.setState({ onEvent });
    return () => {
      clearTimeout(timer);
      if (useCut.getState().onEvent === onEvent) useCut.setState({ onEvent: forward });
    };
  }, [project.id]);
  return preview?.project.id === project.id && preview.project.rev === project.rev ? preview : undefined;
}
