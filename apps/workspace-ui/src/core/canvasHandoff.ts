import { api, errMsg } from "./api";
import { navigate, useRoute } from "./router";
import type { SkillItem } from "@/modules/skills/types";
import type { MediaAsset } from "@/modules/skills/mediaTypes";
import { PROTECTED_SKILL_NOTICE, isProtectedSkill, skillToMarkdown } from "@/modules/skills/skillMarkdown";

/**
 * HC-27：「入画布」的统一入口。
 *
 * 点按钮只负责打开花花画布，并在路由参数里带上素材 / 技能编号；内容由画布宿主（EmbeddedYingceCanvasHost）
 * 用当前账号读取后交给画布，画布里选好放进哪张画布、真正放好以后才算成功。
 * 只传编号，所以内嵌窗口、独立大窗、桌面壳另开的窗口都走同一条路。
 */
const CANVAS_TOOL = "yingce-collab-canvas";
const TEXT_KEY_PREFIX = "huahua:canvas-text:";
const PARAMS = ["useAsset", "useAssetFile", "useSkill", "useText"] as const;

export type CanvasUseParams = Partial<Record<(typeof PARAMS)[number], string>>;
export type CanvasText = { title: string; content: string };

/** 画布能接收的请求，字段与 apps/huahua-canvas-ui/src/huahua/incoming.ts 一致。 */
export type CanvasUseRequest = {
  id: string;
  title: string;
  assets: Array<{
    id: string;
    name: string;
    kind: "image" | "video" | "audio";
    files: Array<{ id: string; label?: string; fileName?: string; mimeType?: string; width?: number; height?: number; durationSec?: number }>;
  }>;
  texts: CanvasText[];
  skill?: { id: string; name: string; markdown: string; notice?: string };
};

const newId = () => `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;

export function openCanvas() {
  navigate(CANVAS_TOOL);
}

export function openAssetInCanvas(assetId: string, fileId?: string) {
  navigate(CANVAS_TOOL, { sub: { useAsset: assetId, ...(fileId ? { useAssetFile: fileId } : {}) } });
}

export function openSkillInCanvas(skillId: string) {
  navigate(CANVAS_TOOL, { sub: { useSkill: skillId } });
}

/** 文本没有编号，先存到本机，画布窗口取走后立即删掉。 */
export function openTextsInCanvas(title: string, texts: CanvasText[]) {
  const key = newId();
  localStorage.setItem(TEXT_KEY_PREFIX + key, JSON.stringify({ title, texts }));
  navigate(CANVAS_TOOL, { sub: { useText: key } });
}

/** 取出路由里的请求并立刻从地址里去掉：刷新页面不会重复放入。 */
export function takeCanvasUseParams(): CanvasUseParams | null {
  const { sub, setSub } = useRoute.getState();
  const taken: CanvasUseParams = {};
  const rest = { ...sub };
  for (const key of PARAMS) {
    const value = String(rest[key] || "").trim();
    if (value) taken[key] = value;
    delete rest[key];
  }
  if (!taken.useAsset && !taken.useSkill && !taken.useText) return null;
  setSub(rest);
  return taken;
}

export function assetToCanvasRequest(asset: MediaAsset, fileId?: string): CanvasUseRequest {
  const files = (asset.files || []).filter((file) => !fileId || file.id === fileId);
  if (!files.length) throw new Error(`「${asset.name}」没有可以放进画布的文件`);
  return {
    id: newId(),
    title: asset.name,
    texts: [],
    assets: [
      {
        id: asset.id,
        name: asset.name,
        kind: asset.kind === "voice" ? "audio" : asset.kind === "video" ? "video" : "image",
        files: files.map((file) => ({
          id: file.id,
          label: file.roleLabel,
          fileName: file.filename,
          mimeType: file.mimeType,
          width: file.width,
          height: file.height,
          durationSec: file.durationSec,
        })),
      },
    ],
  };
}

export function skillToCanvasRequest(skill: SkillItem): CanvasUseRequest {
  const markdown = skillToMarkdown(skill);
  return {
    id: newId(),
    title: skill.name,
    assets: [],
    texts: [],
    skill: { id: skill.id, name: skill.name, markdown, ...(isProtectedSkill(skill) ? { notice: PROTECTED_SKILL_NOTICE } : {}) },
  };
}

/** 用当前账号读取内容。没有权限、已删除时抛出原因，由宿主提示。 */
export async function loadCanvasUseRequest(params: CanvasUseParams): Promise<CanvasUseRequest> {
  try {
    if (params.useAsset) {
      const res = await api<{ asset?: MediaAsset }>(`/api/v1/assets/${encodeURIComponent(params.useAsset)}`);
      if (!res?.asset) throw new Error("素材不存在或已删除");
      return assetToCanvasRequest(res.asset, params.useAssetFile);
    }
    if (params.useSkill) {
      const res = await api<{ skill?: SkillItem }>(`/api/v1/skills/${encodeURIComponent(params.useSkill)}`);
      if (!res?.skill) throw new Error("技能不存在或已删除");
      return skillToCanvasRequest(res.skill);
    }
    const key = TEXT_KEY_PREFIX + (params.useText || "");
    const raw = localStorage.getItem(key);
    localStorage.removeItem(key);
    const data = raw ? (JSON.parse(raw) as { title?: string; texts?: CanvasText[] }) : null;
    if (!data?.texts?.length) throw new Error("要放进画布的文本已经失效，请回到原页面重新点一次");
    return { id: newId(), title: data.title || "文本", assets: [], texts: data.texts };
  } catch (e) {
    throw new Error(`没有放进画布：${errMsg(e)}`);
  }
}

/** 真正放好以后才记一次「入画布」次数，并让素材库刷新。 */
export async function recordCanvasUse(request: CanvasUseRequest) {
  const jobs = [
    ...request.assets.map((asset) => api("/api/v1/assets/import-canvas", { method: "POST", body: { assetId: asset.id, recordOnly: true } })),
    ...(request.skill ? [api("/api/v1/skills/import-canvas", { method: "POST", body: { skillId: request.skill.id, recordOnly: true } })] : []),
  ];
  if (!jobs.length) return;
  await Promise.allSettled(jobs);
  if (typeof BroadcastChannel === "undefined") return;
  const channel = new BroadcastChannel("huahua-assets");
  channel.postMessage({ type: "huahua:assets-changed" });
  channel.close();
}
