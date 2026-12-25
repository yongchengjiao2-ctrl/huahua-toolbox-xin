// 花花工具箱单点登录约定（与 apps/workspace-ui 的 EmbeddedYingceCanvasHost 对齐）：
//
//   宿主用 iframe 或独立大窗打开 /yingce-canvas/canvas?embedded=1|standaloneCanvas=1&roomId=&hh_token=&hh_uid=&hh_uname=&hh_disp=&hh_role=
//
// - core-engine 在返回页面时已把 hh_* 写成 Path=/yingce-canvas 的 HttpOnly Cookie，之后的 /yingce-canvas/api 请求
//   由 core-engine 识别花花账号，并向引擎注入 X-Huahua-* 头。前端不需要、也不应该自己携带 token。
// - 前端只把 hh_uid / hh_uname / hh_disp / hh_role 存为「当前会话身份」（sessionStorage），供后端不可用时兜底显示；
//   随后把 hh_* 从地址栏去掉，避免 token 留在历史记录或被复制分享出去。
// - 进入方式（embedded / standaloneCanvas / roomId）也存进会话，刷新后仍然生效。

/** 旧编译产物使用的会话键，沿用以兼容已打开的窗口。 */
const IDENTITY_KEY = "huahua_canvas_sso_identity_v1";
const ENTRY_KEY = "huahua_canvas_entry_v1";
const HH_PARAMS = ["hh_token", "hh_uid", "hh_uname", "hh_disp", "hh_role"] as const;

export type HuahuaIdentity = { id: string; username: string; displayName: string; role: "admin" | "user" };

export type HuahuaEntry = {
    /** 嵌在花花工具箱 iframe 里（?embedded=1 或 window.top 不是自己）。 */
    embedded: boolean;
    /** 在独立任务栏大窗口里（?standaloneCanvas=1）。 */
    standalone: boolean;
    /** 宿主指定要打开的画布。 */
    roomId: string;
    /** 宿主入口首次落到 /canvas 时直接进入画布（最近一个或新建），只生效一次。 */
    autoOpenPending: boolean;
};

function storage(): Storage | undefined {
    try {
        return typeof window === "undefined" ? undefined : window.sessionStorage;
    } catch {
        return undefined;
    }
}

function readJSON<T>(key: string): T | undefined {
    try {
        const raw = storage()?.getItem(key);
        return raw ? (JSON.parse(raw) as T) : undefined;
    } catch {
        return undefined;
    }
}

function writeJSON(key: string, value: unknown) {
    try {
        storage()?.setItem(key, JSON.stringify(value));
    } catch {
        // 隐私模式下写不进会话存储时，仍按地址栏参数工作。
    }
}

function normalizeRole(value: unknown): "admin" | "user" {
    return String(value || "").trim().toLowerCase() === "admin" ? "admin" : "user";
}

function inIframe() {
    try {
        return window.self !== window.top;
    } catch {
        return true;
    }
}

/** 页面启动时调用一次（main.tsx 最前面）：记下身份与进入方式，再从地址栏去掉 hh_*。 */
export function captureHuahuaEntry(): void {
    if (typeof window === "undefined") return;
    const url = new URL(window.location.href);
    const params = url.searchParams;
    const uid = (params.get("hh_uid") || "").trim();
    const uname = (params.get("hh_uname") || "").trim();
    if (uid || uname) {
        const displayName = (params.get("hh_disp") || "").trim() || uname || uid;
        writeJSON(IDENTITY_KEY, { id: uid || `hh_${uname}`, username: uname || uid, displayName, role: normalizeRole(params.get("hh_role")) } satisfies HuahuaIdentity);
    }
    const hostEntry = params.get("embedded") === "1" || params.get("standaloneCanvas") === "1";
    if (hostEntry) {
        const previous = readJSON<HuahuaEntry>(ENTRY_KEY);
        writeJSON(ENTRY_KEY, {
            embedded: params.get("embedded") === "1" || inIframe(),
            standalone: params.get("standaloneCanvas") === "1",
            roomId: (params.get("roomId") || "").trim(),
            autoOpenPending: params.get("list") !== "1" || Boolean(previous?.autoOpenPending),
        } satisfies HuahuaEntry);
    }
    let changed = false;
    for (const key of HH_PARAMS) {
        if (params.has(key)) {
            params.delete(key);
            changed = true;
        }
    }
    if (changed) window.history.replaceState(window.history.state, "", `${url.pathname}${params.size ? `?${params}` : ""}${url.hash}`);
}

export function huahuaIdentity(): HuahuaIdentity | undefined {
    const value = readJSON<Partial<HuahuaIdentity>>(IDENTITY_KEY);
    if (!value || typeof value.id !== "string" || !value.id) return undefined;
    return {
        id: value.id,
        username: value.username || value.id,
        displayName: value.displayName || value.username || value.id,
        role: normalizeRole(value.role),
    };
}

export function huahuaEntry(): HuahuaEntry {
    const stored = readJSON<Partial<HuahuaEntry>>(ENTRY_KEY);
    const embedded = typeof window !== "undefined" && (Boolean(stored?.embedded) || inIframe());
    return { embedded, standalone: Boolean(stored?.standalone), roomId: stored?.roomId || "", autoOpenPending: Boolean(stored?.autoOpenPending) };
}

/** 宿主入口落到画布列表时，是否还有一次「自动进入画布」的请求（只读，不取走）。 */
export function peekHuahuaAutoOpen(): { roomId: string } | undefined {
    const entry = readJSON<HuahuaEntry>(ENTRY_KEY);
    return entry?.autoOpenPending ? { roomId: entry.roomId || "" } : undefined;
}

/** 真正进入画布时取走请求；之后回到列表不再自动跳转。 */
export function consumeHuahuaAutoOpen() {
    const entry = readJSON<HuahuaEntry>(ENTRY_KEY);
    if (entry?.autoOpenPending) writeJSON(ENTRY_KEY, { ...entry, autoOpenPending: false });
}
