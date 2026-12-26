// 花花素材库（工具箱素材库）在画布里的接入（HC-08）。
//
// 接口由 core-engine 提供，挂在画布同一前缀下：/yingce-canvas/hh-assets/*。画布页面没有工具箱令牌，
// 请求靠宿主写下的 HttpOnly Cookie（Path=/yingce-canvas）认出账号，所以这里只用 fetch + 同源 Cookie。
//   GET  list?kind=image|video|audio&scope=all|shared|mine&q=&page=&pageSize=
//   GET  media/<assetId>/<fileId>
//   POST save（multipart）
import { APP_BASE_PATH } from "./brand";
import { currentCanvasRoomId } from "./host-bridge";

export const HUAHUA_ASSET_SOURCE_NAME = "花花素材库";
// core-engine 的路由固定在 /yingce-canvas/hh-assets；根路径部署（开发、单测）时也指向它。
export const HUAHUA_ASSETS_BASE = `${APP_BASE_PATH || "/yingce-canvas"}/hh-assets`;

export type HuahuaAssetKind = "image" | "video" | "audio";
export type HuahuaAssetScope = "all" | "shared" | "mine";

export const HUAHUA_ASSET_SCOPE_LABELS: Record<HuahuaAssetScope, string> = {
    all: "全部",
    shared: "共享",
    mine: "我的",
};

export type HuahuaAsset = {
    id: string;
    name: string;
    kind: HuahuaAssetKind;
    category?: string;
    description?: string;
    prompt?: string;
    tags?: string[];
    visibility: "public" | "team" | "local" | string;
    shared: boolean;
    mine: boolean;
    authorName?: string;
    width?: number;
    height?: number;
    durationSec?: number;
    sizeBytes?: number;
    mimeType?: string;
    fileName?: string;
    mediaUrl: string;
    source?: { app?: string; canvasId?: string; canvasName?: string; nodeId?: string; model?: string };
    updatedAt?: string;
};

export type HuahuaAssetPage = { items: HuahuaAsset[]; total: number; page: number; pageSize: number };

export type HuahuaAssetQuery = {
    kind?: HuahuaAssetKind | "all";
    scope?: HuahuaAssetScope;
    q?: string;
    page?: number;
    pageSize?: number;
    signal?: AbortSignal;
};

async function readJSON<T>(response: Response): Promise<T> {
    const data = (await response.json().catch(() => ({}))) as T & { ok?: boolean; error?: string };
    if (!response.ok || data.ok === false) throw new Error(data.error || `${HUAHUA_ASSET_SOURCE_NAME}请求失败（${response.status}）`);
    return data;
}

export function huahuaAssetListUrl({ kind, scope, q, page, pageSize }: Omit<HuahuaAssetQuery, "signal">) {
    const params = new URLSearchParams();
    if (kind && kind !== "all") params.set("kind", kind);
    params.set("scope", scope || "all");
    if (q?.trim()) params.set("q", q.trim());
    params.set("page", String(page || 1));
    params.set("pageSize", String(pageSize || 40));
    return `${HUAHUA_ASSETS_BASE}/list?${params.toString()}`;
}

export async function listHuahuaAssets(query: HuahuaAssetQuery = {}): Promise<HuahuaAssetPage> {
    const response = await fetch(huahuaAssetListUrl(query), { credentials: "same-origin", cache: "no-store", signal: query.signal });
    const data = await readJSON<{ items?: HuahuaAsset[]; total?: number; page?: number; pageSize?: number }>(response);
    return { items: data.items || [], total: data.total || 0, page: data.page || 1, pageSize: data.pageSize || query.pageSize || 40 };
}

export async function fetchHuahuaAssetBlob(asset: Pick<HuahuaAsset, "mediaUrl" | "name">, signal?: AbortSignal): Promise<Blob> {
    const response = await fetch(asset.mediaUrl, { credentials: "same-origin", signal });
    if (!response.ok) throw new Error(`读取素材「${asset.name}」失败（${response.status}）`);
    return response.blob();
}

export function huahuaAssetKindLabel(kind: HuahuaAssetKind) {
    return kind === "video" ? "视频" : kind === "audio" ? "声音" : "图片";
}

export function huahuaAssetDescription(asset: HuahuaAsset) {
    const parts = [asset.mine ? "我的" : asset.authorName || "共享", asset.shared ? "共享" : "仅自己"];
    if (asset.kind === "image" && asset.width && asset.height) parts.push(`${asset.width}×${asset.height}`);
    if (asset.kind !== "image" && asset.durationSec) parts.push(`${Number(asset.durationSec).toFixed(1)}s`);
    return parts.join(" · ");
}

export type SaveToHuahuaInput = {
    blob: Blob;
    kind: HuahuaAssetKind;
    name: string;
    fileName?: string;
    prompt?: string;
    model?: string;
    canvasId?: string;
    canvasName?: string;
    nodeId?: string;
    durationSec?: number;
    visibility?: "local" | "team" | "public";
};

const EXT_BY_MIME: Record<string, string> = {
    "image/png": "png",
    "image/jpeg": "jpg",
    "image/webp": "webp",
    "image/gif": "gif",
    "video/mp4": "mp4",
    "video/webm": "webm",
    "video/quicktime": "mov",
    "audio/mpeg": "mp3",
    "audio/wav": "wav",
    "audio/x-wav": "wav",
    "audio/mp4": "m4a",
    "audio/ogg": "ogg",
    "audio/webm": "webm",
    "audio/flac": "flac",
};

/** 素材库按扩展名识别格式；生成结果常常没有文件名，按类型补一个。 */
export function huahuaUploadFileName(name: string, kind: HuahuaAssetKind, mimeType: string, fileName?: string) {
    if (fileName && /\.[a-z0-9]{2,5}$/i.test(fileName)) return fileName;
    const ext = EXT_BY_MIME[mimeType.split(";")[0].trim().toLowerCase()] || (kind === "video" ? "mp4" : kind === "audio" ? "mp3" : "png");
    const base = (name || "canvas").replace(/[\\/:*?"<>|\s]+/g, "_").slice(0, 60) || "canvas";
    return `${base}.${ext}`;
}

export async function saveToHuahuaAssets(input: SaveToHuahuaInput): Promise<HuahuaAsset> {
    const form = new FormData();
    const mimeType = input.blob.type || (input.kind === "video" ? "video/mp4" : input.kind === "audio" ? "audio/mpeg" : "image/png");
    form.append("file", new File([input.blob], huahuaUploadFileName(input.name, input.kind, mimeType, input.fileName), { type: mimeType }));
    form.append("kind", input.kind);
    form.append("name", input.name);
    form.append("visibility", input.visibility || "local");
    for (const [key, value] of Object.entries({ prompt: input.prompt, model: input.model, canvasId: input.canvasId ?? currentCanvasRoomId(), canvasName: input.canvasName, nodeId: input.nodeId })) {
        if (value) form.append(key, value);
    }
    if (input.durationSec) form.append("durationSec", String(input.durationSec));
    const response = await fetch(`${HUAHUA_ASSETS_BASE}/save`, { method: "POST", body: form, credentials: "same-origin" });
    const data = await readJSON<{ asset: HuahuaAsset }>(response);
    return data.asset;
}
