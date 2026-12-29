import { describe, expect, test } from "bun:test";
import { dropUnsentSkillPrefill, freeSpotBeside, incomingAssetFiles, incomingTotal, insertIncoming, parseIncomingRequest, skillPrefill } from "../src/huahua/incoming";

const message = (request: unknown) => ({ type: "huahua:use-in-canvas", request });
const image = { id: "ast_1", name: "女主", kind: "image", files: [{ id: "f1", label: "正面", width: 640, height: 480 }, { id: "f 2", label: "侧面" }] };

describe("HC-27 入画布消息", () => {
    test("只认约定的消息，空内容和不认识的类型丢弃", () => {
        expect(parseIncomingRequest(null)).toBeNull();
        expect(parseIncomingRequest({ type: "other", request: { id: "r", assets: [image] } })).toBeNull();
        expect(parseIncomingRequest(message({ assets: [image] }))).toBeNull();
        expect(parseIncomingRequest(message({ id: "r", assets: [{ ...image, kind: "script" }, { ...image, files: [] }] }))).toBeNull();
        expect(parseIncomingRequest(message({ id: "r", skill: { name: "空", markdown: "  " } }))).toBeNull();
    });

    test("多视图素材每个文件一个节点，地址只由编号拼出，不采用消息里的地址", () => {
        const request = parseIncomingRequest(message({ id: "r", assets: [{ ...image, mediaUrl: "https://evil.example/a.png", files: image.files.map((file) => ({ ...file, mediaUrl: "https://evil.example/b.png" })) }] }))!;
        const files = incomingAssetFiles(request);
        expect(files.map((file) => file.name)).toEqual(["女主 · 正面", "女主 · 侧面"]);
        expect(files.map((file) => file.mediaUrl)).toEqual(["/yingce-canvas/hh-assets/media/ast_1/f1", "/yingce-canvas/hh-assets/media/ast_1/f%202"]);
        expect(incomingTotal(request)).toBe(2);
        const escaped = parseIncomingRequest(message({ id: "r", assets: [{ id: "../../api", name: "x", kind: "image", files: [{ id: "../x" }] }] }))!;
        expect(incomingAssetFiles(escaped)[0].mediaUrl).toBe("/yingce-canvas/hh-assets/media/..%2F..%2Fapi/..%2Fx");
    });

    test("读不到的文件跳过并留下原因，只报告真正放好的节点", async () => {
        const request = parseIncomingRequest(message({ id: "r", assets: [image], texts: [{ title: "镜头 1", content: "雨夜" }], skill: { id: "s", name: "分镜", markdown: "# 分镜" } }))!;
        const inserted: string[] = [];
        const canvas = {
            insertAssets: async (payloads: Array<{ kind: string; title: string }>) => payloads.map((payload, index) => (inserted.push(`${payload.kind}:${payload.title}`), { nodeId: `n${index}` })),
            insertMarkdown: (_markdown: string, title: string) => (inserted.push(title), "skill-node"),
        };
        const load = async (asset: { name: string }) => {
            if (asset.name.includes("侧面")) throw new Error("没有权限");
            return { kind: "image" as const, dataUrl: "blob:x", title: asset.name };
        };
        const result = await insertIncoming(request, canvas, load);
        expect(inserted).toEqual(["image:女主 · 正面", "text:镜头 1", "技能 · 分镜"]);
        expect(result).toEqual({ nodeIds: ["n0", "n1", "skill-node"], skillNodeId: "skill-node", failures: ["没有权限"] });
    });

    test("读取期间切走了画布就不放，不会放错地方", async () => {
        const request = parseIncomingRequest(message({ id: "r", assets: [image] }))!;
        let calls = 0;
        const canvas = { insertAssets: async () => (calls++, []), insertMarkdown: () => "x" };
        await expect(insertIncoming(request, canvas, async (asset) => ({ kind: "image", dataUrl: "", title: asset.name }), () => false)).rejects.toThrow("画布已经切换");
        expect(calls).toBe(0);
    });

    test("画布里已有内容时放到右边空处", () => {
        expect(freeSpotBeside([])).toBeUndefined();
        const spot = freeSpotBeside([
            { position: { x: 0, y: 100 }, width: 400, height: 300 },
            { position: { x: -200, y: -50 }, width: 300, height: 300 },
        ])!;
        expect(spot).toEqual({ x: 800, y: 210 });
    });

    test("再用一个技能时去掉上一条没发的引用，用户自己写的字保留", () => {
        const first = skillPrefill("分镜", "@[node:a]");
        expect(dropUnsentSkillPrefill(first, skillPrefill("配「乐」", "@[node:b]"))).toBe("");
        expect(dropUnsentSkillPrefill(`${first} 给我三个镜头`, skillPrefill("配「乐」", "@[node:b]"))).toBe("给我三个镜头");
        expect(dropUnsentSkillPrefill(first, "@[node:c] ")).toBe(first);
    });
});
