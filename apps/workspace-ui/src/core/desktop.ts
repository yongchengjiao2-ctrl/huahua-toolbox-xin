/**
 * 桌面壳（HuahuaToolbox.exe · WebView2 原生宿主）消息桥。
 * 协议严格对齐 apps/desktop-shell/Program.cs OnWebMessageReceived。
 *
 * 发出：chat_attention / chat_clear_attention / chat_toast / open_standalone_chat /
 *       open_detached_tool / desktop_pet_update /
 *       open_real_yingce / open_831_browser / update_overlay_bounds / hide_embedded_overlays /
 *       open_huahua_film / restore_huahua_film / open_lx_music / open_lx_music_sources /
 *       pick_runtime_folder / get_native_capabilities /
 *       pick_folder / pick_folders / pick_file / pick_files / save_file / open_in_explorer /
 *       open_codex_edit / float_codex_edit / open_weftcut / open_tts_webview / reload_tts_webview / open_script_viewer /
 *       open_vsr_host / open_manga_assistant / queue_manga_prompt / open_manga_credentials /
 *       open_review_player / review_player_load_folder / review_player_seek / review_player_capture /
 *       review_player_dock_jianying / hide_review_player /
 *       open_nas_remote / probe_nas_dual_active /
 *       leave_reminder_sync / leave_reminder_preview / leave_reminder_snooze /
 *       leave_reminder_cancel_shutdown / leave_reminder_lock_screen /
 *       open_arcade_window / open_fc_window / open_republic_window /
 *       boss_key_hide_arcade / boss_key_restore_arcade / boss_key_toggle /
 *       apply_self_update
 * 接收：desktop_pet_native_sync / switch_chat_channel / 831_session_synced /
 *       native_overlay_state / native_app_launched / lx_music_sources_closed /
 *       runtime_folder_picked / native_capabilities / native_dialog_result /
 *       review_player_capture / review_player_state / nas_download_progress /
 *       nas_download_completed / nas_use_folder_for_mix / nas_dual_active_result /
 *       leave_reminder_state / arcade_score_recorded / self_update_result
 */

type Handler = (msg: any) => void;

export type RuntimeComponentKey =
  | "yingce"
  | "lx-music"
  | "libvlc"
  | "ffmpeg"
  | "tts"
  | "tts1"
  | "tts2"
  | "huahua-edit"
  | "drama-roughcut"
  | "codex-edit";

export type EmbeddedOverlayTarget =
  | "yingce"
  | "browser831"
  | "codex"
  | "tts"
  | "vsr"
  | "manga"
  | "tiktok_downloader"
  | "review"
  | "all";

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

export interface NativeFileFilter {
  name: string;
  extensions: string[] | string;
}

export interface NativeDialogOptions {
  title?: string;
  initialDir?: string;
  filters?: NativeFileFilter[];
  defaultFileName?: string;
}

export interface NativeDialogResult {
  ok: boolean;
  cancelled: boolean;
  path: string;
  paths: string[];
  error?: string;
}

export interface NativeCapabilities {
  shellVersion?: string;
  nativeFileDialogsSupported?: boolean;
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
  huahuaEditDetected?: boolean;
  huahuaEditPath?: string;
  codexEditDetected?: boolean;
  codexEditPath?: string;
  weftCutDetected?: boolean;
  weftCutPath?: string;
  codexHostSupported?: boolean;
  ttsHostSupported?: boolean;
  scriptViewerHostSupported?: boolean;
  vsrHostSupported?: boolean;
  mangaHostSupported?: boolean;
  reviewPlayerSupported?: boolean;
  nasRemoteSupported?: boolean;
  leaveReminderSupported?: boolean;
  petSpriteSupported?: boolean;
  arcadeHostSupported?: boolean;
  selfUpdaterSupported?: boolean;
  tiktokDownloaderSupported?: boolean;
  tiktokDownloaderDetected?: boolean;
  tiktokDownloaderPath?: string;
  currentInstallDir?: string;
  tts1Detected?: boolean;
  tts1Path?: string;
  tts2Detected?: boolean;
  tts2Path?: string;
  runtimeLinksPath: string;
}

export interface NativeOverlayState {
  target: EmbeddedOverlayTarget | string;
  mode?: "dock" | "window";
  engine?: string;
  site?: string;
  visible: boolean;
  detected?: boolean;
  path?: string;
  extDetected?: boolean;
  extId?: string;
}

export interface NativeAppLaunchedEvent {
  app: "huahua-film" | "lx-music" | "weftcut" | "arcade" | "fc" | "republic" | string;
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
    nativeFileDialogsSupported: typeof raw?.nativeFileDialogsSupported === "boolean" ? raw.nativeFileDialogsSupported : true,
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
    huahuaEditDetected: Boolean(raw?.huahuaEditDetected),
    huahuaEditPath: String(raw?.huahuaEditPath || ""),
    codexEditDetected: Boolean(raw?.codexEditDetected),
    codexEditPath: String(raw?.codexEditPath || ""),
    weftCutDetected: Boolean(raw?.weftCutDetected),
    weftCutPath: String(raw?.weftCutPath || ""),
    codexHostSupported: typeof raw?.codexHostSupported === "boolean" ? raw.codexHostSupported : true,
    ttsHostSupported: typeof raw?.ttsHostSupported === "boolean" ? raw.ttsHostSupported : true,
    scriptViewerHostSupported:
      typeof raw?.scriptViewerHostSupported === "boolean" ? raw.scriptViewerHostSupported : true,
    vsrHostSupported: typeof raw?.vsrHostSupported === "boolean" ? raw.vsrHostSupported : true,
    mangaHostSupported: typeof raw?.mangaHostSupported === "boolean" ? raw.mangaHostSupported : true,
    reviewPlayerSupported: typeof raw?.reviewPlayerSupported === "boolean" ? raw.reviewPlayerSupported : true,
    nasRemoteSupported: typeof raw?.nasRemoteSupported === "boolean" ? raw.nasRemoteSupported : true,
    leaveReminderSupported: typeof raw?.leaveReminderSupported === "boolean" ? raw.leaveReminderSupported : true,
    petSpriteSupported: typeof raw?.petSpriteSupported === "boolean" ? raw.petSpriteSupported : true,
    arcadeHostSupported: typeof raw?.arcadeHostSupported === "boolean" ? raw.arcadeHostSupported : true,
    selfUpdaterSupported: typeof raw?.selfUpdaterSupported === "boolean" ? raw.selfUpdaterSupported : true,
    tiktokDownloaderSupported: typeof raw?.tiktokDownloaderSupported === "boolean" ? raw.tiktokDownloaderSupported : true,
    tiktokDownloaderDetected: Boolean(raw?.tiktokDownloaderDetected),
    tiktokDownloaderPath: String(raw?.tiktokDownloaderPath || ""),
    currentInstallDir: String(raw?.currentInstallDir || ""),
    tts1Detected: Boolean(raw?.tts1Detected),
    tts1Path: String(raw?.tts1Path || ""),
    tts2Detected: Boolean(raw?.tts2Detected),
    tts2Path: String(raw?.tts2Path || ""),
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
export function openDetachedTool(toolId: string, title: string, sub?: Record<string, string>) {
  const qs = new URLSearchParams();
  if (sub) {
    for (const [k, v] of Object.entries(sub)) {
      if (v) qs.set(k, v);
    }
  }
  const subQuery = qs.toString();
  if (isInDesktopShell()) {
    postDesktopShellMessage({
      type: "open_detached_tool",
      action: "open_detached_tool",
      toolId,
      title,
      subQuery,
    });
    return;
  }
  const url = `${location.origin}/?tool=${encodeURIComponent(toolId)}&detached=1${subQuery ? `&${subQuery}` : ""}`;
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

/** 打开独立版《花花画布》创作软件（不嵌入工具箱，独立任务栏窗口或独立 /canvas/ 页面） */
export function openStandaloneCanvas(opts?: { roomId?: string; sub?: Record<string, string> }) {
  const params: Record<string, string> = {
    standaloneCanvas: "1",
    ...(opts?.sub || {}),
  };
  if (opts?.roomId) params.roomId = opts.roomId;

  if (isInDesktopShell()) {
    openDetachedTool("yingce-collab-canvas", "花花画布 · AI 漫剧与影视无限画布", params);
    return;
  }
  const qs = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v && k !== "standaloneCanvas") qs.set(k, v);
  }
  const qStr = qs.toString();
  const url = `${location.origin}/canvas/${qStr ? `?${qStr}` : ""}`;
  const win = window.open(url, "HuahuaStandaloneCanvas");
  if (!win) {
    location.href = url;
  }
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

export function measure831Bounds(el: HTMLElement): NativeOverlayBounds {
  const bounds = measureElementBounds(el);
  const dock = document.querySelector<HTMLElement>(".hh-dock2-zone");
  if (!dock || !dock.offsetHeight) return bounds;
  const rect = dock.getBoundingClientRect();
  const stage = el.getBoundingClientRect();
  if (rect.right <= stage.left || rect.left >= stage.right) return bounds;
  const bottom = Number.parseFloat(getComputedStyle(dock).bottom) || 0;
  const dockTop = dock.classList.contains("is-hidden")
    ? rect.top
    : Math.min(rect.top, window.innerHeight - bottom - rect.height);
  const trigger = document.querySelector(".hh-dock2-trigger");
  const limit = Math.min(dockTop - 6, trigger?.getBoundingClientRect().top ?? window.innerHeight);
  if (stage.bottom > limit) {
    bounds.height = Math.max(0, Math.floor(limit * bounds.dpr) - bounds.y);
    bounds.cssHeight = Math.max(0, Math.floor(limit) - bounds.cssY);
  }
  return bounds;
}

export interface YingceSessionBridgeContext {
  token?: string;
  userId?: string;
  teamId?: string;
  apiBase?: string;
}

let yingceContextProvider: (() => YingceSessionBridgeContext) | null = null;

export function setYingceSessionContextProvider(fn: () => YingceSessionBridgeContext) {
  yingceContextProvider = fn;
}

/** 实时向嵌入或独立运行的影策画布 v1.3.23 同步当前花花登录令牌与活跃小组 ID */
export function syncYingceSession(override?: YingceSessionBridgeContext): boolean {
  if (!isInDesktopShell()) return false;
  const ctx = { ...(yingceContextProvider ? yingceContextProvider() : {}), ...(override || {}) };
  return postDesktopShellMessage({
    type: "sync_yingce_session",
    action: "sync_yingce_session",
    token: ctx.token || "",
    userId: ctx.userId || "",
    teamId: ctx.teamId || "",
    apiBase: ctx.apiBase || "",
  });
}

/** 嵌入或独立大窗打开原版「影策个人版画布 v1.3.23」（自动同步官方 API 网关与小组算力池上下文） */
export function openRealYingce(mode: "dock" | "window", el?: HTMLElement | null): boolean {
  if (!isInDesktopShell()) return false;
  const safeMode = mode === "window" ? "window" : "dock";
  const bounds = safeMode === "dock" && el ? measureElementBounds(el) : null;
  const ctx = yingceContextProvider ? yingceContextProvider() : {};
  return postDesktopShellMessage({
    type: "open_real_yingce",
    action: "open_real_yingce",
    mode: safeMode,
    bounds,
    token: ctx.token || "",
    userId: ctx.userId || "",
    teamId: ctx.teamId || "",
    apiBase: ctx.apiBase || "",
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
  const bounds = safeMode === "dock" && el ? measure831Bounds(el) : null;
  return postDesktopShellMessage({
    type: "open_831_browser",
    action: "open_831_browser",
    mode: safeMode,
    url: safeUrl,
    bounds,
  });
}

/** 实时同步已停靠原生嵌入层的屏幕物理矩形 */
export function updateOverlayBounds(
  target: "yingce" | "browser831" | "codex" | "tts" | "vsr" | "manga" | "tiktok_downloader" | "review",
  el: HTMLElement | null
): boolean {
  if (!isInDesktopShell() || !el) return false;
  const bounds = target === "browser831" ? measure831Bounds(el) : measureElementBounds(el);
  if (bounds.width < 20 || bounds.height < 20) return false;
  return postDesktopShellMessage({
    type: "update_overlay_bounds",
    action: "update_overlay_bounds",
    target,
    bounds,
  });
}

/** 精准隐藏停靠在主窗体内的原生嵌入层（默认 "all"，支持按目标精准隐藏避免跨页误杀） */
export function hideEmbeddedOverlays(target: EmbeddedOverlayTarget = "all"): boolean {
  if (!isInDesktopShell()) return false;
  return postDesktopShellMessage({
    type: "hide_embedded_overlays",
    action: "hide_embedded_overlays",
    target,
  });
}

/** 启动独立软件「花花剪辑 (HuahuaCut.exe)」：独立进程、独立任务栏图标、带开屏动画 */
export interface HuahuaCutSession {
  mode: "local" | "remote";
  apiBase: string;
  token: string;
  username: string;
  displayName: string;
}

let huahuaCutSessionProvider: (() => HuahuaCutSession) | null = null;

export function setHuahuaCutSessionProvider(fn: () => HuahuaCutSession) {
  huahuaCutSessionProvider = fn;
}

/** 打开独立的花花剪辑，并把当前登录的账号同步过去（花花剪辑没有自己的登录界面） */
export function openHuahuaCut(): boolean {
  if (!isInDesktopShell()) return false;
  const s = huahuaCutSessionProvider ? huahuaCutSessionProvider() : null;
  return postDesktopShellMessage({
    type: "open_huahua_cut",
    action: "open_huahua_cut",
    mode: s?.mode || "local",
    apiBase: s?.apiBase || "",
    token: s?.token || "",
    username: s?.username || "",
    displayName: s?.displayName || "",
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

/** 独立窗口启动或聚焦「洛雪音乐 (lx-music-desktop.exe)」，支持传入歌曲/歌手直接检索并自动播放（单实例防多开） */
export function openLxMusic(query?: string, title?: string, artist?: string, opts?: { foreground?: boolean }): boolean {
  const cleanQuery = typeof query === "string" ? query.trim() : "";
  const cleanTitle = typeof title === "string" ? title.trim() : "";
  const cleanArtist = typeof artist === "string" ? artist.trim() : "";
  if (isInDesktopShell()) {
    return postDesktopShellMessage({
      type: "open_lx_music",
      action: "lxMusicOpen",
      query: cleanQuery,
      title: cleanTitle || cleanQuery,
      artist: cleanArtist,
      play: !!cleanQuery,
      autoPlay: !!cleanQuery,
      foreground: opts?.foreground ?? !cleanQuery,
    });
  }
  if (cleanQuery && typeof window !== "undefined") {
    window.open(
      `https://music.163.com/#/search/m/?s=${encodeURIComponent(cleanQuery)}`,
      "_blank",
      "noopener,noreferrer"
    );
    return true;
  }
  return false;
}

/** 打开原版「洛雪音乐 · 10 音源管理与自定义脚本导入」原生对话框 */
export function openLxMusicSources(): boolean {
  if (!isInDesktopShell()) return false;
  return postDesktopShellMessage({
    type: "open_lx_music_sources",
    action: "open_lx_music_sources",
  });
}

/* ------------------------------------------------------------------ R2 / R3 / R4 原生宿主标准消息桥（预留统一契约） */

/** 打开「花花剪辑」智能剪辑宿主（停靠或独立任务栏窗口） */
export function openCodexEdit(
  mode: "dock" | "window" = "dock",
  el?: HTMLElement | null,
  extra?: { workDir?: string }
): boolean {
  if (!isInDesktopShell()) return false;
  const safeMode = mode === "window" ? "window" : "dock";
  const bounds = safeMode === "dock" && el ? measureElementBounds(el) : null;
  return postDesktopShellMessage({
    type: "open_codex_edit",
    action: "open_codex_edit",
    mode: safeMode,
    workDir: extra?.workDir || "",
    bounds,
  });
}

/** 直接作为独立底部任务栏软件窗口打开「花花剪辑」（不遮挡主界面） */
export function openCodexEditStandalone(extra?: { workDir?: string }): boolean {
  return openCodexEdit("window", null, extra);
}

/** 打开原版花花剪辑 / WeftCut 独立专业桌面版 */
export function openHuahuaWeftcut(opts?: {
  mode?: "dock" | "window";
  projectDir?: string;
  el?: HTMLElement | null;
}): boolean {
  if (!isInDesktopShell()) return false;
  const safeMode = opts?.mode === "window" ? "window" : "dock";
  const bounds = safeMode === "dock" && opts?.el ? measureElementBounds(opts.el) : null;
  return postDesktopShellMessage({
    type: "open_weftcut",
    action: "open_weftcut",
    mode: safeMode,
    projectDir: opts?.projectDir || "",
    bounds,
  });
}
export const openWeftcut = openHuahuaWeftcut;

/** 打开独立 Codex 悬浮助手窗（快捷键 Ctrl+Shift+E） */
export function openCodexFloating(opts?: { workDir?: string; prompt?: string }): boolean {
  if (!isInDesktopShell()) return false;
  return postDesktopShellMessage({
    type: "float_codex_edit",
    action: "float_codex_edit",
    workDir: opts?.workDir || "",
    prompt: opts?.prompt || "",
  });
}
export const floatCodexEdit = openCodexFloating;

/** 打开本地 TTS 1.0 (7860) / 2.0 (8808) 原生 WebView2 宿主（停靠或独立窗） */
export function openTtsEngine(
  engine: "tts1" | "tts2",
  mode: "dock" | "window" = "dock",
  el?: HTMLElement | null,
  url?: string
): boolean {
  if (!isInDesktopShell()) return false;
  const safeMode = mode === "window" ? "window" : "dock";
  const bounds = safeMode === "dock" && el ? measureElementBounds(el) : null;
  return postDesktopShellMessage({
    type: "open_tts_webview",
    action: "open_tts_webview",
    engine,
    mode: safeMode,
    url: url || "",
    bounds,
  });
}
export const openTtsWebview = openTtsEngine;

/** 刷新当前原生 TTS WebView2 页面 */
export function reloadTtsWebview(engine?: "tts1" | "tts2"): boolean {
  if (!isInDesktopShell()) return false;
  return postDesktopShellMessage({
    type: "reload_tts_webview",
    action: "reload_tts_webview",
    engine: engine || "",
  });
}

/** 打开独立悬浮剧本阅读器 / 飞书提词窗（F4 无边框 + 置顶 + 移出半透明） */
export function openScriptViewerFloating(opts?: {
  feishuUrl?: string;
  episodeNumber?: number;
  chapterTitle?: string;
  chapterContent?: string;
  scriptId?: string;
  title?: string;
  content?: string;
}): boolean {
  if (!isInDesktopShell()) return false;
  return postDesktopShellMessage({
    type: "open_script_viewer",
    action: "open_script_viewer",
    feishuUrl: opts?.feishuUrl || "",
    episodeNumber: opts?.episodeNumber ?? 1,
    chapterTitle: opts?.chapterTitle || opts?.title || "",
    chapterContent: opts?.chapterContent || opts?.content || "",
    scriptId: opts?.scriptId || "",
  });
}
export const openScriptViewer = openScriptViewerFloating;

/* ------------------------------------------------------------------ 全局原生 Windows 文件管理器对话框 API */

function requestNativeDialog(
  kind: "pick_folder" | "pick_folders" | "pick_file" | "pick_files" | "save_file" | "open_in_explorer",
  extraPayload: Record<string, any>
): Promise<NativeDialogResult> {
  if (!isInDesktopShell()) {
    return Promise.resolve({
      ok: false,
      cancelled: false,
      path: "",
      paths: [],
      error: "当前处于浏览器模式，无法调用 Windows 原生资源管理器；请在桌面客户端中操作或直接粘贴路径。",
    });
  }

  return new Promise<NativeDialogResult>((resolve) => {
    const requestId = nextRequestId("dlg");
    let settled = false;

    const finish = (res: NativeDialogResult) => {
      if (settled) return;
      settled = true;
      window.clearTimeout(timer);
      unsub();
      resolve(res);
    };

    const unsub = onDesktopMessage("native_dialog_result", (msg) => {
      const msgReqId = String(msg?.requestId || "");
      if (msgReqId !== requestId) return;
      const rawPaths = Array.isArray(msg?.paths)
        ? msg.paths.map((p: any) => String(p || "")).filter(Boolean)
        : [];
      const singlePath = String(msg?.path || rawPaths[0] || "");
      finish({
        ok: Boolean(msg?.ok),
        cancelled: Boolean(msg?.cancelled),
        path: singlePath,
        paths: rawPaths.length ? rawPaths : singlePath ? [singlePath] : [],
        error: msg?.error ? String(msg.error) : undefined,
      });
    });

    const timer = window.setTimeout(() => {
      finish({
        ok: false,
        cancelled: true,
        path: "",
        paths: [],
        error: "等待 Windows 资源管理器选择超时，请重试。",
      });
    }, 600_000);

    const sent = postDesktopShellMessage({
      type: kind,
      action: kind,
      requestId,
      ...extraPayload,
    });
    if (!sent) {
      finish({
        ok: false,
        cancelled: false,
        path: "",
        paths: [],
        error: "未能与桌面壳通信，请确认正在花花工具箱桌面客户端中运行。",
      });
    }
  });
}

/** 弹出 Windows 现代单文件选择框，返回本机绝对路径 */
export function pickFile(opts: NativeDialogOptions = {}): Promise<NativeDialogResult> {
  return requestNativeDialog("pick_file", {
    title: opts.title || "",
    initialDir: opts.initialDir || "",
    filters: opts.filters || [],
  });
}

/** 弹出 Windows 现代多文件选择框，返回本机绝对路径数组 */
export function pickFiles(opts: NativeDialogOptions = {}): Promise<NativeDialogResult> {
  return requestNativeDialog("pick_files", {
    title: opts.title || "",
    initialDir: opts.initialDir || "",
    filters: opts.filters || [],
  });
}

/** 弹出 Windows 现代 Explorer 单文件夹选择框（支持粘贴本地/UNC 路径） */
export function pickFolder(
  opts: Omit<NativeDialogOptions, "filters" | "defaultFileName"> = {}
): Promise<NativeDialogResult> {
  return requestNativeDialog("pick_folder", {
    title: opts.title || "",
    initialDir: opts.initialDir || "",
  });
}

/** 弹出 Windows 现代 Explorer 多文件夹选择框（FOS_ALLOWMULTISELECT） */
export function pickFolders(
  opts: Omit<NativeDialogOptions, "filters" | "defaultFileName"> = {}
): Promise<NativeDialogResult> {
  return requestNativeDialog("pick_folders", {
    title: opts.title || "",
    initialDir: opts.initialDir || "",
  });
}

/** 弹出 Windows 现代保存文件对话框，返回保存目标绝对路径 */
export function saveFile(opts: NativeDialogOptions = {}): Promise<NativeDialogResult> {
  return requestNativeDialog("save_file", {
    title: opts.title || "",
    initialDir: opts.initialDir || "",
    defaultFileName: opts.defaultFileName || "",
    filters: opts.filters || [],
  });
}

/** 在 Windows 资源管理器中打开指定目录，或定位并选中指定文件 */
export function openInExplorer(path: string, selectFile = true): Promise<NativeDialogResult> {
  return requestNativeDialog("open_in_explorer", {
    path: String(path || "").trim(),
    selectFile: Boolean(selectFile),
  });
}

/* ------------------------------------------------------------------ 外置运行库目录挂载 & 桌面能力查询 */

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
      engine: typeof msg?.engine === "string" ? msg.engine : undefined,
      site: typeof msg?.site === "string" ? msg.site : undefined,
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

export interface SelfUpdateOptions {
  installerPath: string;
  expectedSha256?: string;
  showMiniUi?: boolean;
}

export interface SelfUpdateResult {
  ok: boolean;
  message?: string;
  error?: string;
}

/** 触发桌面壳安全自更新宿主：四道门禁复验后拉起新版安装器原地无锁覆盖并自动重启 */
export function applySelfUpdate(opts: SelfUpdateOptions): Promise<SelfUpdateResult> {
  if (!isInDesktopShell()) {
    return Promise.resolve({
      ok: false,
      error: "当前处于浏览器模式，无法自动关闭重启桌面端；请直接在下载目录双击新版安装包完成升级。",
    });
  }

  return new Promise<SelfUpdateResult>((resolve) => {
    const requestId = nextRequestId("upd");
    let settled = false;

    const finish = (res: SelfUpdateResult) => {
      if (settled) return;
      settled = true;
      window.clearTimeout(timer);
      unsub();
      resolve(res);
    };

    const unsub = onDesktopMessage("self_update_result", (msg) => {
      const msgReqId = String(msg?.requestId || "");
      if (msgReqId && msgReqId !== requestId) return;
      finish({
        ok: Boolean(msg?.ok),
        message: msg?.message ? String(msg.message) : undefined,
        error: msg?.error ? String(msg.error) : undefined,
      });
    });

    const timer = window.setTimeout(() => {
      finish({
        ok: false,
        error: "等待桌面更新宿主响应超时，请稍后重试或打开安装包所在目录手动安装。",
      });
    }, 30_000);

    const sent = postDesktopShellMessage({
      type: "apply_self_update",
      action: "apply_self_update",
      requestId,
      installerPath: String(opts.installerPath || "").trim(),
      expectedSha256: String(opts.expectedSha256 || "").trim(),
      showMiniUi: opts.showMiniUi !== false,
    });
    if (!sent) {
      finish({
        ok: false,
        error: "未能与桌面宿主壳通信，请确认正在花花工具箱桌面客户端中运行。",
      });
    }
  });
}

/** 启动本机「全能短剧视频下载器 3.1.0」（兼容 TikTokDramaDownloader 3.1.0）独立客户端，或手动指定本地程序路径 */
/** 用本机 Chrome 打开网页（桌面端）；网页端直接新标签打开。 */
export function openInChrome(url: string): void {
  if (!/^https?:\/\//i.test(url)) return;
  if (postDesktopShellMessage({ type: "open_in_chrome", url })) return;
  window.open(url, "_blank", "noopener,noreferrer");
}

/** 用系统默认浏览器打开网页（桌面端）；网页端新标签打开。 */
export function openExternalUrl(url: string): void {
  if (!/^https?:\/\//i.test(url)) return;
  if (postDesktopShellMessage({ type: "open_external_url", url })) return;
  window.open(url, "_blank", "noopener,noreferrer");
}

export type PlatformLoginResult = { ok: boolean; cookies: unknown[]; media?: string };

/** 在客户端弹出 TikTok / 抖音 登录窗口；登录完成（或关窗）后返回该平台的登录信息。网页端不可用。 */
export function openPlatformLogin(platform: "tiktok" | "douyin" | "bilibili" | "hongguo" | "xiaohongshu", pageUrl?: string): Promise<PlatformLoginResult | null> {
  if (!isInDesktopShell()) return Promise.resolve(null);
  return new Promise((resolve) => {
    const requestId = nextRequestId("plogin");
    const unsub = onDesktopMessage("platform_login_result", (msg) => {
      if (String(msg?.requestId || "") !== requestId) return;
      unsub();
      resolve({ ok: Boolean(msg?.ok), cookies: Array.isArray(msg?.cookies) ? msg.cookies : [], media: String(msg?.media || "") });
    });
    if (!postDesktopShellMessage({ type: "open_platform_login", platform, requestId, pageUrl })) {
      unsub();
      resolve(null);
    }
  });
}

export function openTiktokDownloader(pickIfMissing?: boolean): boolean {
  return postDesktopShellMessage({
    type: pickIfMissing ? "tiktokDownloaderPick" : "tiktokDownloaderOpen",
  });
}

/** 原生停靠或弹出新版 TikTok 短剧下载器（自动优先读取 D:\花花工具箱重构\build\tiktok-drama-downloader\dist 最新版） */
export function openTiktokDownloaderDock(
  mode: "dock" | "window" = "dock",
  el?: HTMLElement | null,
  customPath?: string
): boolean {
  if (!isInDesktopShell()) return false;
  const safeMode = mode === "window" ? "window" : "dock";
  const bounds = safeMode === "dock" && el ? measureElementBounds(el) : null;
  return postDesktopShellMessage({
    type: "open_tiktok_downloader_dock",
    action: "open_tiktok_downloader_dock",
    mode: safeMode,
    path: customPath || "",
    bounds,
  });
}

/** 切换桌面客户端窗口尺寸预设（中窗 / 大窗 / 最大化铺满） */
export function setDesktopWindowPreset(preset: "medium" | "large" | "maximized"): boolean {
  return postDesktopShellMessage({
    type: "setWindowPreset",
    preset,
  });
}

/** 唤起桌面端独立站长管理后台窗口 */
export function openHuahuaAdminDesktop(): boolean {
  return postDesktopShellMessage({
    type: "huahuaAdminOpen",
  });
}


/** 控制后台运行的洛雪音乐（不弹出洛雪窗口）：togglePlay / play / pause / skipNext / skipPrev */
export function lxMusicControl(action: "togglePlay" | "play" | "pause" | "skipNext" | "skipPrev" = "togglePlay"): boolean {
  if (!isInDesktopShell()) return false;
  return postDesktopShellMessage({ type: "lx_music_control", action });
}

/* ───────── 花花登录：记住账号 / 保存密码（桌面端 DPAPI 加密，网页端只记账号） ───────── */
export interface SavedLogin {
  account: string;
  password: string;
  rememberPassword: boolean;
}

const SAVED_ACCOUNT_KEY = "hh_saved_login_account_v1";

export function loadSavedLogin(): Promise<SavedLogin> {
  const fallback: SavedLogin = {
    account: (() => {
      try {
        return window.localStorage.getItem(SAVED_ACCOUNT_KEY) || "";
      } catch {
        return "";
      }
    })(),
    password: "",
    rememberPassword: false,
  };
  if (!isInDesktopShell()) return Promise.resolve(fallback);
  return new Promise<SavedLogin>((resolve) => {
    const requestId = nextRequestId("login");
    let done = false;
    const finish = (v: SavedLogin) => {
      if (done) return;
      done = true;
      window.clearTimeout(timer);
      unsub();
      resolve(v);
    };
    const unsub = onDesktopMessage("hh_login_store", (msg) => {
      if (String(msg?.requestId || "") !== requestId) return;
      finish({
        account: String(msg?.account || fallback.account || ""),
        password: String(msg?.password || ""),
        rememberPassword: Boolean(msg?.rememberPassword),
      });
    });
    const timer = window.setTimeout(() => finish(fallback), 1500);
    if (!postDesktopShellMessage({ type: "hh_login_store_load", requestId })) finish(fallback);
  });
}

export function saveLogin(account: string, password: string, rememberPassword: boolean): void {
  try {
    if (account) window.localStorage.setItem(SAVED_ACCOUNT_KEY, account);
  } catch {
    /* ignore */
  }
  if (isInDesktopShell()) {
    postDesktopShellMessage({
      type: "hh_login_store_save",
      account,
      password: rememberPassword ? password : "",
      rememberPassword,
    });
  }
}
