// HC-27：接收工具箱「入画布」的内容，让用户选放进哪张画布，然后真正放进去。
import { useEffect } from "react";
import { App, Modal } from "antd";
import { useQuery } from "@tanstack/react-query";
import { FilePlus2, PanelsTopLeft } from "lucide-react";
import { useNavigate } from "react-router";
import { create } from "zustand";

import { canvasNodeMentionToken } from "@/lib/canvas/canvas-resource-references";
import { workspacePath, workspaceTeamId } from "@/lib/workspace-routes";
import { listRemoteCanvasProjectsPage } from "@/services/api/user-data";
import { canvasDraftNavigationState, useCanvasStore } from "@/stores/canvas/use-canvas-store";
import { useGlobalAgentStore } from "@/stores/use-global-agent-store";
import { useUserStore } from "@/stores/use-user-store";
import { huahuaAssetToInsertPayload } from "./canvas-assets";
import { isHostWindowMessage, postToHost } from "./host-bridge";
import { freeSpotBeside, incomingTotal, insertIncoming, parseIncomingRequest, skillPrefill, type IncomingRequest, type IncomingStatus } from "./incoming";
import { consumeHuahuaAutoOpen } from "./sso";

const OPEN_TIMEOUT_MS = 45_000;
const RECENT_COUNT = 6;

/** 等目标画布真正载入（画布编辑器把上下文发布出来）。 */
function waitForCanvas(canvasId: string): Promise<void> {
    const ready = () => useGlobalAgentStore.getState().canvas?.canvasId === canvasId;
    if (ready()) return Promise.resolve();
    return new Promise((resolve, reject) => {
        const timer = window.setTimeout(() => {
            stop();
            reject(new Error("画布打开超时，内容没有放入，请重新点一次「入画布」"));
        }, OPEN_TIMEOUT_MS);
        const stop = useGlobalAgentStore.subscribe(() => {
            if (!ready()) return;
            window.clearTimeout(timer);
            stop();
            resolve();
        });
    });
}

// 从画布列表进到画布时整个工作台会重新挂载，队列放在组件外面，选择框和进行中的放入才不会丢。
const useIncomingStore = create<{ queue: IncomingRequest[]; busy: boolean }>(() => ({ queue: [], busy: false }));
const handled = new Set<string>();

export function HuahuaIncomingHost() {
    const { message } = App.useApp();
    const navigate = useNavigate();
    const request = useIncomingStore((state) => state.queue[0]);
    const busy = useIncomingStore((state) => state.busy);
    const hydrated = useCanvasStore((state) => state.hydrated);
    const sessionHydrated = useUserStore((state) => state.hydrated);
    const userId = useUserStore((state) => state.user?.id);
    const currentId = useGlobalAgentStore((state) => state.canvas?.canvasId ?? "");
    const currentTitle = useCanvasStore((state) => (currentId ? (state.projects.find((project) => project.id === currentId)?.title ?? state.drafts[currentId]?.project.title ?? "") : ""));
    const recent = useQuery({
        queryKey: ["huahua-incoming-canvases", userId, request?.id],
        queryFn: ({ signal }) => listRemoteCanvasProjectsPage({ page: 1, pageSize: RECENT_COUNT + 1, sort: "updated", signal }),
        enabled: Boolean(request && userId && sessionHydrated),
        staleTime: 0,
    });

    useEffect(() => {
        const onMessage = (event: MessageEvent) => {
            if (!isHostWindowMessage(event)) return;
            const incoming = parseIncomingRequest(event.data);
            if (!incoming || handled.has(incoming.id)) return;
            handled.add(incoming.id);
            useIncomingStore.setState((state) => ({ queue: [...state.queue, incoming] }));
        };
        window.addEventListener("message", onMessage);
        postToHost({ type: "huahua:canvas-ready", path: window.location.pathname });
        return () => window.removeEventListener("message", onMessage);
    }, []);

    const finish = (target: IncomingRequest, status: IncomingStatus, inserted = 0) => {
        postToHost({ type: "huahua:use-in-canvas-result", id: target.id, status, inserted, total: incomingTotal(target) });
        useIncomingStore.setState((state) => ({ queue: state.queue.filter((item) => item.id !== target.id) }));
    };

    const place = async (target: IncomingRequest, canvasId: string) => {
        if (useIncomingStore.getState().busy) return;
        useIncomingStore.setState({ busy: true });
        const key = `huahua-incoming-${target.id}`;
        message.loading({ key, content: `正在把「${target.title}」放进画布…`, duration: 0 });
        try {
            consumeHuahuaAutoOpen();
            const id = canvasId || useCanvasStore.getState().createDraftProject(target.title.slice(0, 40));
            if (id !== useGlobalAgentStore.getState().canvas?.canvasId) navigate(workspacePath(`/canvas/${encodeURIComponent(id)}`), { state: canvasDraftNavigationState(id) });
            await waitForCanvas(id);
            const live = () => {
                const canvas = useGlobalAgentStore.getState().canvas;
                return canvas?.canvasId === id ? canvas : null;
            };
            const result = await insertIncoming(
                target,
                {
                    insertAssets: async (payloads) => {
                        const insert = live()?.insertAgentAssets;
                        if (!insert) throw new Error("这张画布现在不能放入内容");
                        return insert(payloads, freeSpotBeside(live()?.canvasNodes));
                    },
                    insertMarkdown: (markdown, title) => {
                        const insert = live()?.insertAgentMarkdown;
                        if (!insert) throw new Error("这张画布现在不能放入内容");
                        return insert(markdown, title, freeSpotBeside(live()?.canvasNodes));
                    },
                },
                huahuaAssetToInsertPayload,
                () => Boolean(live()),
            );
            if (!result.nodeIds.length) throw new Error(result.failures[0] || "没有放入任何内容");
            const [first] = result.nodeIds;
            // 新节点要等画布渲染一次才能定位。
            window.setTimeout(() => live()?.onFocusNode?.(first), 300);
            const canUseAgent = Boolean(result.skillNodeId) && !workspaceTeamId;
            if (result.skillNodeId && canUseAgent) useGlobalAgentStore.getState().requestPrefill({ text: skillPrefill(target.skill!.name, canvasNodeMentionToken(result.skillNodeId)) });
            const notes = [
                result.failures.length ? `有 ${result.failures.length} 个没有放入：${result.failures[0]}` : "",
                target.skill?.notice || "",
                target.skill ? (canUseAgent ? "助手输入框里已经引用好这个技能，写上要做的内容就能发送" : "团队空间里暂时不能用助手，技能内容已放成文本节点") : "",
            ].filter(Boolean);
            const content = `已把「${target.title}」放进画布${notes.length ? `。${notes.join("；")}` : ""}`;
            if (result.failures.length || target.skill?.notice) message.warning({ key, content, duration: 8 });
            else message.success({ key, content, duration: target.skill ? 6 : 3 });
            finish(target, "inserted", result.nodeIds.length);
        } catch (error) {
            message.error({ key, content: error instanceof Error ? error.message : "放入画布失败", duration: 8 });
            finish(target, "failed");
        } finally {
            useIncomingStore.setState({ busy: false });
        }
    };

    if (!request || !hydrated || !sessionHydrated || !userId) return null;
    const others = (recent.data?.projects ?? []).filter((project) => project.id !== currentId).slice(0, RECENT_COUNT);
    return (
        <Modal open={!busy} title={`把「${request.title}」放进哪张画布？`} footer={null} width={460} centered onCancel={() => finish(request, "cancelled")} destroyOnHidden>
            <div className="huahua-incoming" data-testid="huahua-incoming">
                <button type="button" className="huahua-incoming-item is-primary" autoFocus onClick={() => void place(request, "")}>
                    <FilePlus2 aria-hidden="true" />
                    <span>新建一张画布</span>
                </button>
                {currentId ? (
                    <button type="button" className="huahua-incoming-item" onClick={() => void place(request, currentId)}>
                        <PanelsTopLeft aria-hidden="true" />
                        <span>{currentTitle || "未命名画布"}</span>
                        <small>正在打开的画布</small>
                    </button>
                ) : null}
                {others.length ? <p className="huahua-incoming-label">最近的画布</p> : null}
                {others.map((project) => (
                    <button key={project.id} type="button" className="huahua-incoming-item" onClick={() => void place(request, project.id)}>
                        <PanelsTopLeft aria-hidden="true" />
                        <span>{project.title || "未命名画布"}</span>
                        <small>{project.nodeCount} 个节点</small>
                    </button>
                ))}
                {recent.isError ? <p className="huahua-incoming-label">最近的画布没有读到，可以先放进新画布</p> : null}
            </div>
        </Modal>
    );
}
