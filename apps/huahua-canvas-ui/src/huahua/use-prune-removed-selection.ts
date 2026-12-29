// HC-26：节点被助手撤销、或被协作者 / 其他窗口删掉后，同步只更新了节点，选区里还留着它的 id。
// 界面会一直显示「已选 1 个节点」，再和助手说话时每一句都被引擎拒绝（画布焦点节点已不存在）。
import { useEffect, useRef, type Dispatch, type SetStateAction } from "react";

/** 从选区去掉「刚才还在、现在没了」的节点；没有变化时返回原选区。还没进画布的新节点不动。 */
export function pruneRemovedSelection(selected: Set<string>, before: readonly { id: string }[], after: readonly { id: string }[]): Set<string> {
    if (!selected.size || before === after) return selected;
    const alive = new Set(after.map((node) => node.id));
    const removed = new Set(before.filter((node) => selected.has(node.id) && !alive.has(node.id)).map((node) => node.id));
    return removed.size ? new Set([...selected].filter((id) => !removed.has(id))) : selected;
}

export function usePruneRemovedSelection(nodes: readonly { id: string }[], setSelectedNodeIds: Dispatch<SetStateAction<Set<string>>>) {
    const previous = useRef(nodes);
    useEffect(() => {
        const before = previous.current;
        previous.current = nodes;
        if (before !== nodes) setSelectedNodeIds((current) => pruneRemovedSelection(current, before, nodes));
    }, [nodes, setSelectedNodeIds]);
}
