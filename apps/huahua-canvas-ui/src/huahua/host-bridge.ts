// 与花花工具箱宿主的 postMessage 约定。宿主现有处理：huahua:open-standalone-canvas（EmbeddedYingceCanvasHost）。
// 其余消息类型是新增约定，宿主侧处理留给 HC-05（见 docs/huahua-canvas/reports/HC-04.md「需要宿主配合」）。
import { huahuaEntry } from "./sso";

export type HuahuaHostMessage =
    | { type: "huahua:open-standalone-canvas"; roomId: string }
    | { type: "huahua:open-recharge"; category: "all" | "credits" | "storage" }
    | { type: "huahua:request-login"; next: string }
    | { type: "huahua:open-team"; teamId: string }
    | { type: "huahua:canvas-ready"; path: string };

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
