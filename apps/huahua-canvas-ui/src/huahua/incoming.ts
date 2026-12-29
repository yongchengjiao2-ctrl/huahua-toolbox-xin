// HC-27：工具箱里点「入画布」以后，宿主把要放的东西用 postMessage 交给画布（约定见 docs/huahua-canvas/reports/HC-27.md）。
//
//   宿主 → 画布  huahua:use-in-canvas         { request }
//   画布 → 宿主  huahua:canvas-ready          画布可以接收了（每次页面加载一次）
//   画布 → 宿主  huahua:use-in-canvas-result  { id, status, inserted, total }  真正放好以后才回 inserted
//
// 素材只传编号和显示用的信息，文件一律由画布自己向 /yingce-canvas/hh-assets/media/ 读取：
// 那个接口用画布 Cookie 认账号，权限规则和素材库一致，别人的私有素材传了编号也读不到。
import type { InsertAssetPayload } from "@/components/canvas/asset-picker-modal";
import type { HuahuaAsset, HuahuaAssetKind } from "./assets";
import { HUAHUA_ASSETS_BASE } from "./assets";

export type IncomingFile = { id: string; label?: string; fileName?: string; mimeType?: string; width?: number; height?: number; durationSec?: number };
export type IncomingAsset = { id: string; name: string; kind: HuahuaAssetKind; files: IncomingFile[] };
export type IncomingText = { title: string; content: string };
export type IncomingSkill = { id: string; name: string; markdown: string; notice?: string };
export type IncomingRequest = { id: string; title: string; assets: IncomingAsset[]; texts: IncomingText[]; skill?: IncomingSkill };
export type IncomingStatus = "inserted" | "cancelled" | "failed";

const MAX_FILES = 40;
const MAX_TEXTS = 60;
const MAX_TEXT_CHARS = 60_000;

const text = (value: unknown, max: number) => (typeof value === "string" ? value.trim().slice(0, max) : "");
const positive = (value: unknown) => (typeof value === "number" && Number.isFinite(value) && value > 0 ? value : undefined);
const list = (value: unknown): unknown[] => (Array.isArray(value) ? value : []);
const record = (value: unknown) => (value && typeof value === "object" ? (value as Record<string, unknown>) : {});

function parseAsset(value: unknown): IncomingAsset | null {
    const raw = record(value);
    const id = text(raw.id, 160);
    const kind = raw.kind;
    if (!id || (kind !== "image" && kind !== "video" && kind !== "audio")) return null;
    const files = list(raw.files).flatMap((entry) => {
        const file = record(entry);
        const fileId = text(file.id, 160);
        if (!fileId) return [];
        return [{ id: fileId, label: text(file.label, 60) || undefined, fileName: text(file.fileName, 200) || undefined, mimeType: text(file.mimeType, 100) || undefined, width: positive(file.width), height: positive(file.height), durationSec: positive(file.durationSec) }];
    });
    return files.length ? { id, name: text(raw.name, 120) || "素材", kind, files } : null;
}

/** 校验宿主消息；不认识或没有内容时返回 null。 */
export function parseIncomingRequest(data: unknown): IncomingRequest | null {
    const message = record(data);
    if (message.type !== "huahua:use-in-canvas") return null;
    const raw = record(message.request);
    const id = text(raw.id, 80);
    if (!id) return null;
    let room = MAX_FILES;
    const assets = list(raw.assets).flatMap((entry) => {
        const asset = parseAsset(entry);
        if (!asset || room <= 0) return [];
        const files = asset.files.slice(0, room);
        room -= files.length;
        return [{ ...asset, files }];
    });
    const texts = list(raw.texts)
        .slice(0, MAX_TEXTS)
        .flatMap((entry) => {
            const item = record(entry);
            const content = text(item.content, MAX_TEXT_CHARS);
            return content ? [{ title: text(item.title, 120) || "文本", content }] : [];
        });
    const rawSkill = record(raw.skill);
    const markdown = text(rawSkill.markdown, MAX_TEXT_CHARS);
    const skill = markdown ? { id: text(rawSkill.id, 160), name: text(rawSkill.name, 120) || "技能", markdown, notice: text(rawSkill.notice, 300) || undefined } : undefined;
    if (!assets.length && !texts.length && !skill) return null;
    const title = text(raw.title, 120) || assets[0]?.name || skill?.name || texts[0]?.title || "内容";
    return { id, title, assets, texts, ...(skill ? { skill } : {}) };
}

/** 一个素材可能有多张图（多视图），每个文件一个节点；地址只由编号拼出来，不用消息里的任何地址。 */
export function incomingAssetFiles(request: IncomingRequest): HuahuaAsset[] {
    return request.assets.flatMap((asset) =>
        asset.files.map((file, index) => ({
            id: asset.id,
            name: asset.files.length > 1 ? `${asset.name} · ${file.label || index + 1}` : asset.name,
            kind: asset.kind,
            visibility: "",
            shared: false,
            mine: false,
            width: file.width,
            height: file.height,
            durationSec: file.durationSec,
            mimeType: file.mimeType,
            fileName: file.fileName,
            mediaUrl: `${HUAHUA_ASSETS_BASE}/media/${encodeURIComponent(asset.id)}/${encodeURIComponent(file.id)}`,
        })),
    );
}

export function incomingTotal(request: IncomingRequest) {
    return request.assets.reduce((sum, asset) => sum + asset.files.length, 0) + request.texts.length + (request.skill ? 1 : 0);
}

const SKILL_PREFILL = /[ \t]*请按技能「[^」]*」@\[node:[^\]]+\] 的步骤来做：[ \t]*/gu;

/** 技能放好后预填到助手输入框的话。 */
export function skillPrefill(name: string, token: string) {
    // 名字写在前面：对话标题取开头几个字，不会显示成一串节点编号。
    return `请按技能「${name.replace(/[「」]/g, "").slice(0, 60)}」${token} 的步骤来做：`;
}

/** 又用了一个技能时，去掉上一条还没发出去的技能引用（它可能指着另一张画布的节点），用户自己写的字保留。 */
export function dropUnsentSkillPrefill(draft: string, next: string) {
    return next.match(SKILL_PREFILL) ? draft.replace(SKILL_PREFILL, " ").trim() : draft;
}

type Box = { position: { x: number; y: number }; width: number; height: number };

/** 画布里已有内容时放到最右边的空处，不盖住原来的节点；空画布返回 undefined，用默认的视野中央。 */
export function freeSpotBeside(nodes: readonly Box[] | undefined) {
    if (!nodes?.length) return undefined;
    const right = Math.max(...nodes.map((node) => node.position.x + node.width));
    const top = Math.min(...nodes.map((node) => node.position.y));
    return { x: right + 400, y: top + 260 };
}

export type InsertedNode = { nodeId: string };
export type IncomingCanvas = {
    insertAssets: (payloads: InsertAssetPayload[]) => Promise<InsertedNode[]>;
    insertMarkdown: (markdown: string, title: string) => string;
};
export type IncomingResult = { nodeIds: string[]; skillNodeId?: string; failures: string[] };

/** 把请求放进已经打开的画布。读不到的文件跳过并记下原因，返回的都是真正放好的节点。 */
export async function insertIncoming(request: IncomingRequest, canvas: IncomingCanvas, load: (asset: HuahuaAsset) => Promise<InsertAssetPayload>, stillOpen: () => boolean = () => true): Promise<IncomingResult> {
    const files = incomingAssetFiles(request);
    const loaded = await Promise.allSettled(files.map((file) => load(file)));
    if (!stillOpen()) throw new Error("画布已经切换，这次没有放入，请重新点一次「入画布」");
    const payloads: InsertAssetPayload[] = [];
    const failures: string[] = [];
    loaded.forEach((result) => {
        if (result.status === "fulfilled") payloads.push(result.value);
        else failures.push(result.reason instanceof Error ? result.reason.message : "读取素材失败");
    });
    payloads.push(...request.texts.map((item) => ({ kind: "text" as const, title: item.title, content: item.content })));
    const nodeIds = payloads.length ? (await canvas.insertAssets(payloads)).map((node) => node.nodeId) : [];
    let skillNodeId: string | undefined;
    if (request.skill) {
        skillNodeId = canvas.insertMarkdown(request.skill.markdown, `技能 · ${request.skill.name}`);
        nodeIds.push(skillNodeId);
    }
    return { nodeIds, skillNodeId, failures };
}
