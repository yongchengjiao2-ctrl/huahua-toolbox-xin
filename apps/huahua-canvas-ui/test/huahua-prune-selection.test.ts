import { expect, test } from "bun:test";
import { pruneRemovedSelection } from "@/huahua/use-prune-removed-selection";

const nodes = (...ids: string[]) => ids.map((id) => ({ id }));

test("被删掉的节点从选区去掉，其余保留", () => {
    expect([...pruneRemovedSelection(new Set(["a", "b"]), nodes("a", "b", "c"), nodes("b", "c"))]).toEqual(["b"]);
});

test("没有变化时返回同一个选区，不触发多余渲染", () => {
    const selected = new Set(["a"]);
    expect(pruneRemovedSelection(selected, nodes("a", "b"), nodes("a"))).toBe(selected);
});

test("先选中、节点随后才进画布的不会被误删", () => {
    const selected = new Set(["new"]);
    expect(pruneRemovedSelection(selected, nodes("a"), nodes("a"))).toBe(selected);
});
