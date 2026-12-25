import { useLayoutEffect } from "react";
import { landedAt, shownProject, useCut, type MCPPreview } from "@/lib/store";
import type { EngineEvent, Project, Track } from "@/lib/types";
import { follow } from "./crew/state";

type Step = Pick<MCPPreview, "batch" | "index" | "total"> & {
  patch: { base: number; order: string[]; tracks: Record<string, Track> };
};

// Observe the existing SSE dispatch while the timeline is mounted. Tentative tracks
// live in their own store field: the timeline, player and draft info read them,
// while the project itself, history, edits and exports never do.
export function useMCPPreview(project: Project) {
  const preview = useCut((s) => s.mcpPreview);
  useLayoutEffect(() => {
    const forward = useCut.getState().onEvent;
    let timer = 0;
    const clear = (batch?: string) => {
      if (!batch || useCut.getState().mcpPreview?.batch === batch) useCut.setState({ mcpPreview: undefined });
    };
    const onEvent = (ev: EngineEvent) => {
      forward(ev);
      if (ev.projectId !== project.id) return;
      if (ev.type === "mcp.cancel") return clear(ev.data);
      if (ev.type === "plan" && ["stopped","failed"].includes(ev.data?.status)) clear(ev.data.id);
      if (ev.type !== "mcp.step") return;
      const step = ev.data as Step | undefined;
      const state = useCut.getState();
      const base = state.whole;
      if (!base || base.id !== project.id || step?.patch?.base !== base.rev) return;
      const { batch, index, total, patch } = step;
      const old = new Map(base.tracks.map(t => [t.id, t]));
      const tracks = patch.order.map(id => patch.tracks[id] ?? old.get(id));
      if (!tracks.every((t): t is Track => !!t)) return;
      const clipIds = ev.results?.[0]?.clipIds ?? [], next = { ...base, tracks };
      if (!state.settings.followOff && !state.inside.length) follow.to = landedAt(shownProject(state) ?? base, next, clipIds) ?? follow.to;
      useCut.setState({ mcpPreview: { clipIds, batch, index, total, project: next } });
      // A dropped cancellation or disconnected event stream cannot leave
      // the timeline stuck in preview mode.
      clearTimeout(timer);
      const expire = () => {
        // 等上一个落点、测量响度时可能好几秒没有新的一步，只要还在执行就留着
        const live = useCut.getState().plans.find(p => p.id === batch);
        if (live?.status === "paused" || live?.status === "running") timer = window.setTimeout(expire, 1800);
        else clear(batch);
      };
      timer = window.setTimeout(expire, 1800);
    };
    useCut.setState({ onEvent });
    return () => {
      clearTimeout(timer);
      clear();
      if (useCut.getState().onEvent === onEvent) useCut.setState({ onEvent: forward });
    };
  }, [project.id]);
  const inside = useCut((s) => s.inside.length > 0);
  return !inside && preview?.project.id === project.id && preview.project.rev === project.rev ? preview : undefined;
}
