// 花花画布 HC-10 无限画布走查发现并修复的问题（回归测试）。
import { describe, expect, test } from "bun:test";

import { NODE_DEFAULT_SIZE } from "@/constant/canvas";
import { searchCanvasNodes } from "@/lib/canvas/canvas-node-search";
import { useLocaleStore } from "@/stores/use-locale-store";
import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";

function textNode(id: string, content: string): CanvasNodeData {
    return { id, type: CanvasNodeType.Text, title: "文本", position: { x: 0, y: 0 }, width: 340, height: 240, metadata: { content } };
}

describe("HC-10 · 无限画布", () => {
    test("节点搜索能搜到文本节点正文（结果里显示的就是正文）", () => {
        const nodes = [textNode("a", "雨夜古宅，第三声钟响。"), textNode("b", "外卖员捡到会说话的猫")];
        expect(searchCanvasNodes(nodes, "第三声").map((n) => n.id)).toEqual(["a"]);
        expect(searchCanvasNodes(nodes, "说话的猫").map((n) => n.id)).toEqual(["b"]);
    });

    test("新建文本、音频节点的默认标题是中文", () => {
        expect(NODE_DEFAULT_SIZE[CanvasNodeType.Text].title).toBe("文本");
        expect(NODE_DEFAULT_SIZE[CanvasNodeType.Audio].title).toBe("音频");
    });

    test("首次进入界面语言默认简体中文（不跟浏览器语言），与花花工具箱一致", () => {
        expect(useLocaleStore.getInitialState().locale).toBe("zh-CN");
    });
});
