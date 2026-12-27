// 花花画布：精简安装包里，几类大文件由 core-engine 在首次使用时下载（HC-19）。
// 这里只负责把「正在下载」「下载失败」用中文告诉用户；完整安装包里查询结果都是 bundled，不会有任何提示。
// 本模块也在 Worker 里用，不能依赖 window 和 React。

const APP_BASE = "/yingce-canvas/";
const STATUS_URL = `${APP_BASE}hh-resources/status`;
const POLL_MS = 1000;

export type HuahuaResourceStatus = { state: "bundled" | "ready" | "missing" | "downloading" | "failed"; label?: string; received?: number; total?: number; message?: string };
export type HuahuaResourceNotice = { type: "loading" | "error"; content: string } | { type: "done" };

/** 资源没下载成功；message 是可以直接给用户看的中文原因。 */
export class HuahuaResourceError extends Error {}

const listeners = new Set<(notice: HuahuaResourceNotice) => void>();

export function onHuahuaResourceNotice(listener: (notice: HuahuaResourceNotice) => void) {
    listeners.add(listener);
    return () => void listeners.delete(listener);
}

function notify(notice: HuahuaResourceNotice) {
    listeners.forEach((listener) => listener(notice));
}

/** 画布自己的静态文件路径；接口、素材库和站外地址返回空。 */
export function huahuaResourcePath(url: string) {
    let path: string;
    try {
        path = new URL(url, self.location.href).pathname;
    } catch {
        return "";
    }
    return path.startsWith(APP_BASE) && !/^\/yingce-canvas\/(?:api|hh-[a-z]+)\//.test(path) ? path.slice(APP_BASE.length) : "";
}

async function readStatus(url: string): Promise<HuahuaResourceStatus | null> {
    const path = huahuaResourcePath(url);
    if (!path) return null;
    try {
        const response = await fetch(`${STATUS_URL}?path=${encodeURIComponent(path)}`, { cache: "no-store" });
        return response.ok ? ((await response.json()) as HuahuaResourceStatus) : null;
    } catch {
        return null;
    }
}

/** 加载失败时，如果是资源没下载成功，换成说明原因的中文错误；否则原样返回。 */
export async function explainHuahuaResourceError(urls: string[], cause: unknown): Promise<unknown> {
    const statuses = await Promise.all(urls.map(readStatus));
    const failed = statuses.find((status) => status?.state === "failed" && status.message);
    return failed ? new HuahuaResourceError(failed.message, { cause }) : cause;
}

export function describeHuahuaResourceProgress(statuses: Array<HuahuaResourceStatus | null>) {
    const active = statuses.filter((status) => status?.state === "downloading");
    if (!active.length) return "";
    const total = active.reduce((sum, status) => sum + (status?.total || 0), 0);
    const received = active.reduce((sum, status) => sum + (status?.received || 0), 0);
    const percent = total ? Math.min(99, Math.floor((received / total) * 100)) : 0;
    return `首次使用，正在下载${active[0]?.label || "资源"} ${percent}%`;
}

/** 执行一次加载；超过 1 秒还没好就显示下载进度，失败时给出下载失败的原因。 */
export async function withHuahuaResources<T>(urls: string[], load: () => Promise<T>): Promise<T> {
    let timer: ReturnType<typeof setTimeout> | undefined;
    let finished = false;
    let shown = false;
    const poll = async () => {
        const statuses = await Promise.all(urls.map(readStatus));
        if (finished) return;
        const content = describeHuahuaResourceProgress(statuses);
        if (content) {
            shown = true;
            notify({ type: "loading", content });
        }
        if (statuses.some((status) => status?.state === "downloading" || status?.state === "missing")) timer = setTimeout(() => void poll(), POLL_MS);
    };
    timer = setTimeout(() => void poll(), POLL_MS);
    try {
        return await load();
    } catch (error) {
        throw await explainHuahuaResourceError(urls, error);
    } finally {
        finished = true;
        clearTimeout(timer);
        if (shown) notify({ type: "done" });
    }
}

/** 图片、视频加载失败时查一次原因；同一个原因短时间内只提示一次。 */
export function watchHuahuaMediaErrors(target: Window) {
    let last = "";
    let lastAt = 0;
    const handle = (event: Event) => {
        const element = event.target;
        if (!(element instanceof HTMLImageElement || element instanceof HTMLVideoElement)) return;
        const url = element.currentSrc || element.src;
        if (!url || !huahuaResourcePath(url)) return;
        void readStatus(url).then((status) => {
            if (status?.state !== "failed" || !status.message) return;
            if (status.message === last && Date.now() - lastAt < 15_000) return;
            last = status.message;
            lastAt = Date.now();
            notify({ type: "error", content: status.message });
        });
    };
    target.addEventListener("error", handle, true);
    return () => target.removeEventListener("error", handle, true);
}
