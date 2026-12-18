import { api, token } from "./api";
import { useCut } from "./store";
import type { Project } from "./types";
import { parseLocalEdit, type LocalEdit } from "./localIntent";
export { parseLocalEdit } from "./localIntent";

export type LocalAudioItem = { name: string; atUs: number; durationUs: number; libraryId?: string };
type Preview = { message: string; planId?: string; items?: LocalAudioItem[] };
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

function timelineEnd(project: Project) {
  return project.tracks.reduce((n, t) => t.clips.reduce((m, c) => Math.max(m, c.startUs + c.durationUs), n), 0);
}

function audioBody(intent: LocalEdit, project: Project, selection: string[], playheadUs: number) {
  const end = timelineEnd(project);
  if (intent.kind !== "music" && intent.kind !== "sfx") throw new LocalPreviewError("请明确音频类型");
  const atUs = intent.atPlayhead ? Math.round(playheadUs)
    : intent.fromEnd ? end - (intent.durationUs ?? 0) : intent.atUs;
  if ((atUs != null && (!Number.isSafeInteger(atUs) || atUs < 0 || atUs >= end)) ||
      (atUs ?? 0) + (intent.durationUs ?? 0) > end) {
    throw new LocalPreviewError("音频范围超出时间线，请调整起点或时长");
  }
  if (intent.scope === "selected" && !selection.length) throw new LocalPreviewError("请先选中要配声的视频片段");
  return {
    kind: intent.kind, revision: project.rev,
    clipIds: intent.scope === "selected" ? selection : [],
    count: intent.count, query: intent.query, atUs, durationUs: intent.durationUs, libraryOnly: intent.libraryOnly,
  } as const;
}

function audioError(code: unknown, error: unknown, kind: string, available: unknown, requested = 1) {
  if (code === "audio_locked") return "轨道已锁定，请先解锁对应轨道";
  if (code === "audio_conflict") return "选区已有同类声音，请调整范围，原轨已保留";
  if (code === "audio_invalid") return "请检查选区、音频数量及时间范围";
  const library = kind === "music" ? "本地音乐库" : "本地音效库";
  const hint = "请到「音乐音效 → 本地库」绑定或补充素材后重新扫描";
  if (code === "audio_unavailable" && typeof error === "string") {
    const count = typeof available === "number" ? available : Number(error.match(/(?:仅有|仅找到|只有|可用|找到|实际有|匹配到)\s*(\d+)\s*[首个条段]/)?.[1]);
    if (Number.isSafeInteger(count) && count >= 0 && count < requested)
      return library + "匹配数量不足，只有 " + count + " 条，需要 " + requested + " 条。" + hint;
    if (/不足|不够/.test(error)) return library + "可用条目不足，请减少数量或在「音乐音效」中补充素材";
    if (/匹配|关键词/.test(error)) return library + "没有匹配项，请更换关键词";
  }
  return library + "暂不可用。" + hint;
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
  const body = intent.kind === "music" || intent.kind === "sfx"
    ? audioBody(intent, project, selection, playheadUs)
    : intent.kind === "scenes"
    ? { kind: "scenes" as const, revision: rev, clipIds: sceneTargets(project, selection, intent.scope) }
    : { kind: "caption" as const, revision: rev, clipIds: [], text: intent.text,
        atUs: intent.atUs ?? Math.max(0, Math.round(playheadUs)), durationUs: intent.durationUs ?? 3_000_000 };
  if (body.kind === "caption") {
    const end = timelineEnd(project);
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
      if (body.kind === "music" || body.kind === "sfx") {
        throw new LocalPreviewError(audioError(result?.code, result?.error, body.kind, result?.available, body.count));
      }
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
    if (body.kind === "music" || body.kind === "sfx") {
      if (!planId || !Array.isArray(result.items) || result.items.length !== body.count ||
          !result.items.every((item: LocalAudioItem) => item && typeof item.name === "string" &&
            Number.isSafeInteger(item.atUs) && item.atUs >= 0 &&
            Number.isSafeInteger(item.durationUs) && item.durationUs > 0 &&
            (!body.libraryOnly || !!item.libraryId) &&
            (item.libraryId == null || typeof item.libraryId === "string"))) {
        throw new LocalPreviewError("音频预览不完整，请检查本机素材库后重试");
      }
      return { message: result.message, planId, items: result.items };
    }
    return { message: result.message, planId };
  } catch (error) {
    throw new LocalPreviewError(localEditError(error));
  } finally {
    pending.delete(id);
  }
}
