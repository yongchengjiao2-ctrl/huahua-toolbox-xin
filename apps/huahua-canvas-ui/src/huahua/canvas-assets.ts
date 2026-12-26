// 花花素材库 ↔ 画布节点（HC-08）：选中素材插入画布、把节点结果存回素材库。
import { App } from "antd";
import { useCallback } from "react";

import type { InsertAssetPayload } from "@/components/canvas/asset-picker-modal";
import { resourceIdFromStorageKey } from "@/services/api/resources";
import { resolveBrowserMediaDownloadHref } from "@/services/browser-download";
import { resolveMediaUrl, uploadMediaFile } from "@/services/file-storage";
import { resolveImageUrl, uploadImage } from "@/services/image-storage";
import { useCanvasStore } from "@/stores/canvas/use-canvas-store";
import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";

import { fetchHuahuaAssetBlob, saveToHuahuaAssets, type HuahuaAsset, type HuahuaAssetKind } from "./assets";
import { currentCanvasRoomId, notifyHuahuaAssetsChanged } from "./host-bridge";

/**
 * 素材库文件先存进画布自己的资源（和本机上传同一条路），节点里存的是画布资源，不是素材库地址：
 * 这样它能当参考图交给模型、跟着画布同步，素材库里删掉原素材也不影响画布。
 */
export async function huahuaAssetToInsertPayload(asset: HuahuaAsset, signal?: AbortSignal): Promise<InsertAssetPayload> {
    const blob = await fetchHuahuaAssetBlob(asset, signal);
    const originalFileName = asset.fileName || undefined;
    if (asset.kind === "image") {
        const known = asset.width && asset.height ? { width: asset.width, height: asset.height } : undefined;
        const uploaded = await uploadImage(blob, undefined, known);
        return { kind: "image", dataUrl: uploaded.url, storageKey: uploaded.storageKey, title: asset.name, width: uploaded.width, height: uploaded.height, bytes: uploaded.bytes, mimeType: uploaded.mimeType, originalFileName };
    }
    const media = await uploadMediaFile(blob, asset.kind, undefined, { signal });
    const durationMs = media.durationMs || (asset.durationSec ? Math.round(asset.durationSec * 1000) : undefined);
    if (asset.kind === "video") {
        return { kind: "video", url: media.url, storageKey: media.storageKey, title: asset.name, width: media.width, height: media.height, durationMs, hasAudio: media.hasAudio, bytes: media.bytes, mimeType: media.mimeType, originalFileName };
    }
    return { kind: "audio", url: media.url, storageKey: media.storageKey, title: asset.name, durationMs, bytes: media.bytes, mimeType: media.mimeType, originalFileName };
}

export function huahuaNodeAssetKind(node?: CanvasNodeData | null): HuahuaAssetKind | null {
    if (!node) return null;
    if (node.type === CanvasNodeType.Image) return "image";
    if (node.type === CanvasNodeType.Video) return "video";
    if (node.type === CanvasNodeType.Audio) return "audio";
    return null;
}

export function canSaveNodeToHuahua(node?: CanvasNodeData | null) {
    const content = typeof node?.metadata?.content === "string" ? node.metadata.content : "";
    const storageKey = typeof node?.metadata?.storageKey === "string" ? node.metadata.storageKey : "";
    return Boolean(huahuaNodeAssetKind(node) && (content || storageKey) && node?.metadata?.status !== "loading");
}

async function readNodeMediaBlob(node: CanvasNodeData, kind: HuahuaAssetKind): Promise<Blob> {
    const storageKey = node.metadata?.storageKey?.trim() || "";
    const content = node.metadata?.content?.trim() || "";
    let href = "";
    if (storageKey && resourceIdFromStorageKey(storageKey)) href = await resolveBrowserMediaDownloadHref({ storageKey, url: content, fileName: node.title || "canvas" });
    else if (storageKey) href = kind === "image" ? await resolveImageUrl(storageKey, content) : await resolveMediaUrl(storageKey, content);
    else href = content;
    if (!href) throw new Error("这个节点还没有可保存的内容");
    const response = await fetch(href, { credentials: "include" });
    if (!response.ok) throw new Error(`读取节点内容失败（${response.status}）`);
    return response.blob();
}

function currentCanvasTitle(canvasId: string) {
    const project = useCanvasStore.getState().projects.find((item) => item.id === canvasId);
    return project?.title || "";
}

/** 节点右键「存到花花素材库」：带上来源画布、节点、提示词和模型，默认只给自己（在工具箱素材库里可改为共享）。 */
export async function saveCanvasNodeToHuahua(node: CanvasNodeData) {
    const kind = huahuaNodeAssetKind(node);
    if (!kind || !canSaveNodeToHuahua(node)) throw new Error("只有已生成或已上传的图片、视频、声音节点可以存到花花素材库");
    const blob = await readNodeMediaBlob(node, kind);
    const canvasId = currentCanvasRoomId();
    const meta = node.metadata || {};
    // 画布里的模型带渠道前缀（CHANNEL_HUAHUA_OFFICIAL::gpt-image-1），素材库只记模型名。
    const model = (meta.producedModel || meta.model || "").split("::").pop() || "";
    const prompt = typeof meta.prompt === "string" ? meta.prompt : "";
    const name = (node.title || prompt.slice(0, 32) || (kind === "image" ? "画布图片" : kind === "video" ? "画布视频" : "画布声音")).trim();
    const saved = await saveToHuahuaAssets({
        blob,
        kind,
        name,
        fileName: typeof meta.originalFileName === "string" ? meta.originalFileName : undefined,
        prompt,
        model,
        canvasId,
        canvasName: currentCanvasTitle(canvasId),
        nodeId: node.id,
        durationSec: meta.durationMs ? meta.durationMs / 1000 : undefined,
    });
    notifyHuahuaAssetsChanged(saved.id, kind);
    return saved;
}

/** 右键菜单用：保存并提示结果（菜单关闭后提示仍由 App 的 message 显示）。 */
export function useSaveNodeToHuahua() {
    const { message } = App.useApp();
    return useCallback(
        (node: CanvasNodeData | null | undefined) => {
            if (!node) return;
            const key = `huahua-save-${node.id}`;
            message.loading({ key, content: "正在存到花花素材库…", duration: 0 });
            void saveCanvasNodeToHuahua(node)
                .then((asset) => message.success({ key, content: `已存到花花素材库「${asset.name}」，可在花花工具箱「资产与 Skill 库」里查看或共享` }))
                .catch((error: unknown) => message.error({ key, content: error instanceof Error ? error.message : "存到花花素材库失败" }));
        },
        [message],
    );
}
