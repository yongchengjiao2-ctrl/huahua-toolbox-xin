import { api, token } from "./api";
import { useCut } from "./store";
import type { Project } from "./types";
import { parseLocalEdit, type LocalEdit } from "./localIntent";
export { parseLocalEdit } from "./localIntent";

type Preview = { message: string; planId?: string };
const pending = new Set<string>();

class LocalPreviewError extends Error {}

export function localEditError(error: unknown): string {
  return error instanceof LocalPreviewError ? error.message : "本机预览失败，请检查剪辑引擎和素材后再试";
}

function sceneTargets(project: Project, selection: string[], scope: LocalEdit["scope"]) {
  const selected = new Set(selection);
  const all = project.tracks.flatMap(track => track.clips.map(clip => ({ clip, track })));
  const videos = all.filter(v => v.clip.kind === "video" && v.clip.mediaId);
  const picked = videos.filter(v => selected.has(v.clip.id));
  const choose = "无法确定要分割的画面，请直接选中视频片段";
  if (!selected.size && scope === "selected") throw new LocalPreviewError(choose);
  if (selected.size && !picked.length) {
    // detach_audio clones the source media ID. Neither a shared filename nor track order proves a match.
    for (const id of selected) {
      const a = all.find(v => v.clip.id === id)?.clip;
      if (!a || a.kind !== "audio" || !a.mediaId) throw new LocalPreviewError(choose);
      const same = videos.filter(({ clip: c }) => a.mediaId === c.mediaId &&
        a.startUs < c.startUs + c.durationUs && c.startUs < a.startUs + a.durationUs);
      if (same.length !== 1) throw new LocalPreviewError(choose);
      if (!picked.includes(same[0])) picked.push(same[0]);
    }
  }
  const targets = selected.size ? picked : videos.filter(v => v.track.main);
  if (scope === "one" && targets.length > 1) throw new LocalPreviewError(choose);
  if (!targets.length) throw new LocalPreviewError("请先在主轨放入视频，或选中要分割的视频片段");
  if (targets.some(v => v.track.locked)) throw new LocalPreviewError("请先解锁要分割的视频轨道");
  return targets.map(v => v.clip.id);
}

export async function previewLocalEdit(input: string): Promise<Preview> {
  const intent = parseLocalEdit(input);
  if (!intent || intent.reason) throw new LocalPreviewError(intent?.reason || "请明确要执行的本机操作");
  const { project, selection, playheadUs, tasks } = useCut.getState();
  if (!project) throw new LocalPreviewError("请先打开草稿");
  const { id, rev } = project;
  if (pending.has(id)) throw new LocalPreviewError("本机正在生成预览，请稍候");
  if (intent.kind === "scenes" && Object.values(tasks).some(t => t.projectId === id &&
      t.capability === "scenes" && ["queued", "running"].includes(t.status))) {
    throw new LocalPreviewError("当前草稿正在分析镜头，请稍候");
  }
  const body = intent.kind === "scenes"
    ? { kind: "scenes" as const, revision: rev, clipIds: sceneTargets(project, selection, intent.scope) }
    : { kind: "caption" as const, revision: rev, clipIds: [], text: intent.text,
        atUs: intent.atUs ?? Math.max(0, Math.round(playheadUs)), durationUs: intent.durationUs ?? 3_000_000 };
  if (body.kind === "caption") {
    const end = project.tracks.reduce((n, t) => t.clips.reduce((m, c) => Math.max(m, c.startUs + c.durationUs), n), 0);
    if (end && body.atUs >= end) throw new LocalPreviewError("字幕起点超出时间线，请调整位置");
    if (end && intent.durationUs == null) body.durationUs = Math.min(body.durationUs, end - body.atUs);
  }
  pending.add(id);
  try {
    const response = await fetch("/api/cut/projects/" + encodeURIComponent(id) + "/local-edit", {
      method: "POST", redirect: "error",
      headers: { "Content-Type": "application/json", "X-Cut-Token": token },
      body: JSON.stringify(body),
    });
    const result = await response.json().catch(() => null);
    if (response.status === 409) throw new LocalPreviewError("草稿已变化，请重新生成预览");
    if (!response.ok || typeof result?.message !== "string") {
      throw new LocalPreviewError(intent.kind === "scenes" ? "镜头分析失败，请检查视频文件及轨道锁定状态" : "无法添加字幕，请检查文字、起点和时长");
    }
    const current = () => useCut.getState().project?.id === id;
    if (!current()) throw new LocalPreviewError("草稿已切换，请返回原草稿查看预览");
    const planId = result.planId;
    // SSE normally delivers the plan first. Recover just this one if the stream was interrupted.
    if (planId && !useCut.getState().plans.some(p => p.id === planId)) {
      const { plans } = await api.plans(id);
      const plan = plans.find(p => p.id === planId && p.projectId === id);
      if (!plan || !current()) throw new LocalPreviewError("请重新打开原草稿查看待应用计划");
      useCut.setState(s => s.plans.some(p => p.id === planId) ? s : { plans: [plan, ...s.plans] });
    }
    return { message: result.message, planId };
  } catch (error) {
    throw new LocalPreviewError(localEditError(error));
  } finally {
    pending.delete(id);
  }
}
