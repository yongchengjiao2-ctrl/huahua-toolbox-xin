/**
 * 桌面壳（HuahuaToolbox.exe · WebView2 原生宿主）消息桥。
 * 协议严格对齐 apps/desktop-shell/Program.cs OnWebMessageReceived。
 *
 * 发出：chat_attention / chat_clear_attention / chat_toast / open_standalone_chat /
 *       open_detached_tool / desktop_pet_update /
 *       open_real_yingce / open_831_browser / update_overlay_bounds / hide_embedded_overlays /
 *       open_huahua_film / open_lx_music / open_lx_music_sources /
 *       pick_runtime_folder / get_native_capabilities
 * 接收：desktop_pet_native_sync / switch_chat_channel /
 *       native_overlay_state / native_app_launched / lx_music_sources_closed /
 *       runtime_folder_picked / native_capabilities
 */

type Handler = (msg: any) => void;

export type RuntimeComponentKey = "yingce" | "lx-music" | "libvlc" | "ffmpeg" | "tts";

export interface NativeOverlayBounds {
  x: number;
  y: number;
  width: number;
  height: number;
  cssX: number;
  cssY: number;
  cssWidth: number;
  cssHeight: number;
  dpr: number;
  unit: "physical";
}

export interface PickRuntimeFolderResult {
  ok: boolean;
  cancelled?: boolean;
  component?: string;
  path?: string;
  error?: string;
}

export interface NativeCapabilities {
  shellVersion?: string;
  yingceDetected: boolean;
  yingcePath: string;
  yingceHostDetected: boolean;
  ext831Detected: boolean;
  ext831Path: string;
  filmExeDetected: boolean;
  filmExePath: string;
  lxMusicDetected: boolean;
  lxMusicPath: string;
  libvlcDetected: boolean;
  libvlcPath: string;
  runtimeLinksPath: string;
}

export interface NativeOverlayState {
  target: "yingce" | "browser831" | "all" | string;
  mode?: "dock" | "window";
  visible: boolean;
  detected?: boolean;
  path?: string;
  extDetected?: boolean;
  extId?: string;
}

export interface NativeAppLaunchedEvent {
  app: "huahua-film" | "lx-music" | string;
  ok: boolean;
  path?: string;
  error?: string;
}

const DEFAULT_831_URL = "https://w2.831xz.com/";

export function isInDesktopShell(): boolean {
  if (typeof window === "undefined") return false;
  const w = window as any;
  return Boolean(w.chrome && w.chrome.webview && typeof w.chrome.webview.postMessage === "function");
}

export function postDesktopShellMessage(payload: Record<string, any>): boolean {
  try {
    if (!isInDesktopShell()) return false;
    const w = window as any;
    w.chrome.webview.postMessage(JSON.stringify(payload));
    return true;
  } catch {
    return false;
  }
}

const handlers = new Map<string, Set<Handler>>();
let bound = false;
let reqSeq = 0;
let cachedCapabilities: NativeCapabilities | null = null;

function nextRequestId(prefix: string): string {
  reqSeq += 1;
  return `${prefix}_${Date.now()}_${reqSeq}`;
}

function normalizeCapabilities(raw: any): NativeCapabilities {
  return {
    shellVersion: typeof raw?.shellVersion === "string" ? raw.shellVersion : undefined,
    yingceDetected: Boolean(raw?.yingceDetected),
    yingcePath: String(raw?.yingcePath || ""),
    yingceHostDetected: Boolean(raw?.yingceHostDetected),
    ext831Detected: Boolean(raw?.ext831Detected),
    ext831Path: String(raw?.ext831Path || ""),
    filmExeDetected: Boolean(raw?.filmExeDetected),
    filmExePath: String(raw?.filmExePath || ""),
    lxMusicDetected: Boolean(raw?.lxMusicDetected),
    lxMusicPath: String(raw?.lxMusicPath || ""),
    libvlcDetected: Boolean(raw?.libvlcDetected),
    libvlcPath: String(raw?.libvlcPath || ""),
    runtimeLinksPath: String(raw?.runtimeLinksPath || ""),
  };
}

function ensureBound() {
  if (bound || typeof window === "undefined") return;
  bound = true;
  const w = window as any;
  if (!(w.chrome && w.chrome.webview && w.chrome.webview.addEventListener)) return;
  w.chrome.webview.addEventListener("message", (ev: any) => {
    let data = ev && ev.data;
    if (typeof data === "string") {
      try {
        data = JSON.parse(data);
      } catch {
        return;
      }
    }
    const msgType = data && (data.type || data.action);
    if (!data || !msgType) return;
    if (msgType === "native_capabilities") {
      cachedCapabilities = normalizeCapabilities(data);
    }
    handlers.get(msgType)?.forEach((h) => {
      try {
        h(data);
      } catch (e) {
        console.warn(e);
      }
    });
  });
}

/** 订阅桌面壳消息，返回取消订阅函数 */
export function onDesktopMessage(type: string, handler: Handler): () => void {
  ensureBound();
  if (!handlers.has(type)) handlers.set(type, new Set());
  handlers.get(type)!.add(handler);
  return () => {
    handlers.get(type)?.delete(handler);
  };
}

/** 在独立任务栏窗口打开工具（桌面壳）或新浏览器窗口（Web） */
export function openDetachedTool(toolId: string, title: string) {
  if (isInDesktopShell()) {
    postDesktopShellMessage({
      type: "open_detached_tool",
      action: "open_detached_tool",
      toolId,
      title,
    });
    return;
  }
  const url = `${location.origin}/?tool=${encodeURIComponent(toolId)}&detached=1`;
  window.open(url, `HuahuaDetached_${toolId}`, "width=1280,height=840,resizable=yes");
}

/** 打开独立聊天窗口 */
export function openStandaloneChat(channelId: string) {
  const ch = channelId || "group:all";
  if (isInDesktopShell()) {
    postDesktopShellMessage({
      type: "open_standalone_chat",
      action: "open_standalone_chat",
      channelId: ch,
    });
    return;
  }
  const url = `${location.origin}/?standaloneChat=1&channelId=${encodeURIComponent(ch)}`;
  window.open(url, "HuahuaStandaloneChat", "width=1080,height=760,resizable=yes");
}

/**
 * 测量容器 DOM 矩形并换算为高 DPI 物理像素坐标。
 * 同时附带 unit="physical"、dpr 与 cssX/cssY/cssWidth/cssHeight，与桌面壳 ParseOverlayBounds 完全对齐。
 */
export function measureElementBounds(el: HTMLElement): NativeOverlayBounds {
  const dpr = typeof window !== "undefined" && Number(window.devicePixelRatio) > 0 ? Number(window.devicePixelRatio) : 1;
  if (!el || typeof el.getBoundingClientRect !== "function") {
    return {
      x: 0,
      y: 0,
      width: 0,
      height: 0,
      cssX: 0,
      cssY: 0,
      cssWidth: 0,
      cssHeight: 0,
      dpr,
      unit: "physical",
    };
  }
  const r = el.getBoundingClientRect();
  return {
    x: Math.round(r.left * dpr),
    y: Math.round(r.top * dpr),
    width: Math.max(0, Math.round(r.width * dpr)),
    height: Math.max(0, Math.round(r.height * dpr)),
    cssX: Math.round(r.left),
    cssY: Math.round(r.top),
    cssWidth: Math.max(0, Math.round(r.width)),
    cssHeight: Math.max(0, Math.round(r.height)),
    dpr,
    unit: "physical",
  };
}

/** 嵌入或独立大窗打开原版「影策个人版画布」 */
export function openRealYingce(mode: "dock" | "window", el?: HTMLElement | null): boolean {
  if (!isInDesktopShell()) return false;
  const safeMode = mode === "window" ? "window" : "dock";
  const bounds = safeMode === "dock" && el ? measureElementBounds(el) : null;
  return postDesktopShellMessage({
    type: "open_real_yingce",
    action: "open_real_yingce",
    mode: safeMode,
    bounds,
  });
}

/** 嵌入或独立大窗打开原版「831 内置 Chrome 扩展浏览器」 */
export function open831Browser(
  mode: "dock" | "window",
  url: string = DEFAULT_831_URL,
  el?: HTMLElement | null
): boolean {
  if (!isInDesktopShell()) return false;
  const safeMode = mode === "window" ? "window" : "dock";
  const safeUrl = String(url || DEFAULT_831_URL).trim() || DEFAULT_831_URL;
  const bounds = safeMode === "dock" && el ? measureElementBounds(el) : null;
  return postDesktopShellMessage({
    type: "open_831_browser",
    action: "open_831_browser",
    mode: safeMode,
    url: safeUrl,
    bounds,
  });
}

/** 实时同步已停靠原生嵌入层的屏幕物理矩形 */
export function updateOverlayBounds(target: "yingce" | "browser831", el: HTMLElement | null): boolean {
  if (!isInDesktopShell() || !el) return false;
  const bounds = measureElementBounds(el);
  if (bounds.width < 20 || bounds.height < 20) return false;
  return postDesktopShellMessage({
    type: "update_overlay_bounds",
    action: "update_overlay_bounds",
    target,
    bounds,
  });
}

/** 隐藏当前所有停靠在主窗体内的原生嵌入层（影策 / 831 浏览器） */
export function hideEmbeddedOverlays(): boolean {
  if (!isInDesktopShell()) return false;
  return postDesktopShellMessage({
    type: "hide_embedded_overlays",
    action: "hide_embedded_overlays",
  });
}

/** 独立窗口启动原版「花花影视 (HuahuaFilm.exe)」 */
export function openHuahuaFilm(): boolean {
  if (!isInDesktopShell()) return false;
  return postDesktopShellMessage({
    type: "open_huahua_film",
    action: "open_huahua_film",
  });
}

/** 独立窗口启动原版「洛雪音乐 (lx-music-desktop.exe)」 */
export function openLxMusic(): boolean {
  if (!isInDesktopShell()) return false;
  return postDesktopShellMessage({
    type: "open_lx_music",
    action: "open_lx_music",
  });
}

/** 打开原版「洛雪音乐 · 10 音源管理与自定义脚本导入」原生对话框 */
export function openLxMusicSources(): boolean {
  if (!isInDesktopShell()) return false;
  return postDesktopShellMessage({
    type: "open_lx_music_sources",
    action: "open_lx_music_sources",
  });
}

/** 调用 Windows 原生文件夹选择对话框挂载外置运行库 / 软件目录 */
export function pickRuntimeFolder(
  component: RuntimeComponentKey
): Promise<PickRuntimeFolderResult> {
  if (!isInDesktopShell()) {
    return Promise.resolve({
      ok: false,
      cancelled: false,
      component,
      error: "当前处于浏览器模式，无法打开系统目录弹窗；请在桌面端操作或直接在下方粘贴本地绝对路径。",
    });
  }

  return new Promise<PickRuntimeFolderResult>((resolve) => {
    const requestId = nextRequestId("pick");
    let settled = false;

    const finish = (res: PickRuntimeFolderResult) => {
      if (settled) return;
      settled = true;
      window.clearTimeout(timer);
      unsub();
      resolve(res);
    };

    const unsub = onDesktopMessage("runtime_folder_picked", (msg) => {
      const msgReqId = String(msg?.requestId || "");
      const msgComp = String(msg?.component || "").toLowerCase();
      if (msgReqId) {
        if (msgReqId !== requestId) return;
      } else if (msgComp && msgComp !== component.toLowerCase()) {
        return;
      }
      finish({
        ok: Boolean(msg?.ok),
        cancelled: Boolean(msg?.cancelled),
        component: msgComp || component,
        path: String(msg?.path || ""),
        error: String(msg?.error || ""),
      });
    });

    const timer = window.setTimeout(() => {
      finish({
        ok: false,
        cancelled: true,
        component,
        error: "等待目录选择超时，请重试。",
      });
    }, 300_000);

    const sent = postDesktopShellMessage({
      type: "pick_runtime_folder",
      action: "pick_runtime_folder",
      component,
      requestId,
    });
    if (!sent) {
      finish({
        ok: false,
        cancelled: false,
        component,
        error: "未能与桌面壳通信，请确认正在桌面客户端中运行。",
      });
    }
  });
}

/** 查询桌面壳本地外置软件与运行库探测能力 */
export function getNativeCapabilities(): Promise<NativeCapabilities | null> {
  if (!isInDesktopShell()) {
    return Promise.resolve(null);
  }

  return new Promise<NativeCapabilities | null>((resolve) => {
    const requestId = nextRequestId("caps");
    let settled = false;

    const finish = (caps: NativeCapabilities | null) => {
      if (settled) return;
      settled = true;
      window.clearTimeout(timer);
      unsub();
      resolve(caps);
    };

    const unsub = onDesktopMessage("native_capabilities", (msg) => {
      const msgReqId = String(msg?.requestId || "");
      if (msgReqId && msgReqId !== requestId) return;
      const normalized = normalizeCapabilities(msg);
      cachedCapabilities = normalized;
      finish(normalized);
    });

    const timer = window.setTimeout(() => {
      finish(cachedCapabilities);
    }, 3500);

    const sent = postDesktopShellMessage({
      type: "get_native_capabilities",
      action: "get_native_capabilities",
      requestId,
    });
    if (!sent) {
      finish(cachedCapabilities);
    }
  });
}

export function getCachedNativeCapabilities(): NativeCapabilities | null {
  return cachedCapabilities;
}

export function onNativeCapabilities(handler: (caps: NativeCapabilities) => void): () => void {
  return onDesktopMessage("native_capabilities", (msg) => {
    const normalized = normalizeCapabilities(msg);
    cachedCapabilities = normalized;
    handler(normalized);
  });
}

export function onNativeOverlayState(handler: (state: NativeOverlayState) => void): () => void {
  return onDesktopMessage("native_overlay_state", (msg) => {
    handler({
      target: String(msg?.target || ""),
      mode: msg?.mode === "window" ? "window" : msg?.mode === "dock" ? "dock" : undefined,
      visible: Boolean(msg?.visible),
      detected: typeof msg?.detected === "boolean" ? msg.detected : undefined,
      path: typeof msg?.path === "string" ? msg.path : undefined,
      extDetected: typeof msg?.extDetected === "boolean" ? msg.extDetected : undefined,
      extId: typeof msg?.extId === "string" ? msg.extId : undefined,
    });
  });
}

export function onNativeAppLaunched(handler: (ev: NativeAppLaunchedEvent) => void): () => void {
  return onDesktopMessage("native_app_launched", (msg) => {
    handler({
      app: String(msg?.app || ""),
      ok: Boolean(msg?.ok),
      path: typeof msg?.path === "string" ? msg.path : undefined,
      error: typeof msg?.error === "string" ? msg.error : undefined,
    });
  });
}
