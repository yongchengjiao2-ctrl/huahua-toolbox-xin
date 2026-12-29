// 与花花工具箱宿主的 postMessage 约定。宿主现有处理：huahua:open-standalone-canvas（EmbeddedYingceCanvasHost）。
// 其余消息类型是新增约定，宿主侧处理留给 HC-05（见 docs/huahua-canvas/reports/HC-04.md「需要宿主配合」）。
import { huahuaEntry } from "./sso";

export type HuahuaHostMessage =
    | { type: "huahua:open-standalone-canvas"; roomId: string }
    | { type: "huahua:open-recharge"; category: "all" | "credits" | "storage" }
    | { type: "huahua:request-login"; next: string }
    | { type: "huahua:open-team"; teamId: string }
    | { type: "huahua:canvas-ready"; path: string }
    | { type: "huahua:use-in-canvas-result"; id: string; status: "inserted" | "cancelled" | "failed"; inserted: number; total: number }
    | { type: "huahua:assets-changed"; assetId: string; kind: string };

function inIframe() {
    try {
        return window.self !== window.top;
    } catch {
        return true;
    }
}

/** 发给宿主；不在 iframe 里时返回 false。宿主与画布同源（都由 core-engine 托管），只发给同源窗口。 */
export function postToHost(message: HuahuaHostMessage): boolean {
    if (typeof window === "undefined" || !inIframe()) return false;
    try {
        window.parent.postMessage(message, window.location.origin);
        return true;
    } catch {
        return false;
    }
}

/** 宿主发来的消息：必须同源，并且来自外层的工具箱窗口。 */
export function isHostWindowMessage(event: Pick<MessageEvent, "origin" | "source">) {
    return inIframe() && event.origin === window.location.origin && event.source === window.parent;
}

/** 当前画布 id（地址 …/canvas/<id>）。 */
export function currentCanvasRoomId(pathname = typeof window === "undefined" ? "" : window.location.pathname) {
    const match = /\/canvas\/([^/?#]+)/.exec(pathname);
    return match ? decodeURIComponent(match[1]) : "";
}

/** 在独立任务栏大窗口中打开花花画布（与旧产物行为一致）。 */
export function openStandaloneCanvasWindow(roomId = currentCanvasRoomId()) {
    if (postToHost({ type: "huahua:open-standalone-canvas", roomId })) return;
    const query = roomId ? `?roomId=${encodeURIComponent(roomId)}&standaloneCanvas=1` : "?standaloneCanvas=1";
    const opened = window.open(`/canvas/${query}`, "HuahuaStandaloneCanvas");
    if (!opened) window.location.href = `/canvas/${query}`;
}

/** 是否显示「独立大窗」按钮：在工具箱里内嵌打开、且不是已经在独立大窗里。 */
export function canOpenStandaloneCanvas() {
    const entry = huahuaEntry();
    return entry.embedded && !entry.standalone;
}

/** HC-09b：素材库有变化（画布「存到花花素材库」成功）时通知工具箱「资产与 Skill 库」刷新。
 *  BroadcastChannel 覆盖内嵌与独立大窗（同源的所有窗口）；内嵌时再给宿主发一次 postMessage。 */
export const HUAHUA_ASSETS_CHANNEL = "huahua-assets";

export function notifyHuahuaAssetsChanged(assetId: string, kind: string) {
    const message: HuahuaHostMessage = { type: "huahua:assets-changed", assetId, kind };
    if (typeof BroadcastChannel !== "undefined") {
        try {
            const channel = new BroadcastChannel(HUAHUA_ASSETS_CHANNEL);
            channel.postMessage(message);
            channel.close();
        } catch {
            // 忽略：旧环境没有 BroadcastChannel 时，工具箱页面会在重新可见时刷新。
        }
    }
    postToHost(message);
}
