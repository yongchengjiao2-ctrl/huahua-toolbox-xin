// 与 .NET 宿主通信（window.chrome.webview）。在普通浏览器里自动降级。
type Pending = { resolve: (v: any) => void };
const wv = (window as any).chrome?.webview;
const pending = new Map<string, Pending>();
let seq = 0;

if (wv) {
  wv.addEventListener("message", (ev: MessageEvent) => {
    const msg = ev.data;
    if (msg?.replyTo && pending.has(msg.replyTo)) {
      pending.get(msg.replyTo)!.resolve(msg.payload);
      pending.delete(msg.replyTo);
    }
    if(msg?.type==="timeline-files")window.dispatchEvent(new CustomEvent("cut-timeline-files",{detail:msg}));
    if (msg?.type === "files-dropped") window.dispatchEvent(new CustomEvent("cut-files", { detail: msg.payload }));
  });
}

function call<T>(type: string, payload?: unknown): Promise<T> {
  if (!wv) return Promise.reject(new Error("no-host"));
  const id = `n${++seq}`;
  return new Promise((resolve) => {
    pending.set(id, { resolve });
    wv.postMessage({ id, type, payload });
  });
}

export const isHost = !!wv;

export const native = {
  /** 打开系统文件对话框，返回本机绝对路径 */
  async pickFiles(kind: "media" | "audio" = "media"): Promise<string[]> {
    if (wv) return (await call<string[]>("pick-files", { kind })) || [];
    const raw = window.prompt("素材路径（多个用 ; 分隔）");
    return raw ? raw.split(/[;\n]/).map((s) => s.trim()).filter(Boolean) : [];
  },
  windowAction(action: "min" | "max" | "close" | "drag") {
    if (wv) wv.postMessage({ type: "window", payload: action });
    else if (action === "close") window.close();
  },
  revealPath(path: string) {
    if (wv) wv.postMessage({ type: "reveal", payload: path });
  },
  /** 选择文件夹（导出目录） */
  async pickFolder(initial = "", title = ""): Promise<string> {
    if (wv) return (await call<string>("pick-folder", title ? { initial, title } : initial)) || "";
    return window.prompt(`${title || "导出到"}（文件夹绝对路径）`, initial)?.trim() || "";
  },
  /** 选素材文件夹（资源管理器样式，可多选），返回文件夹路径 */
  async pickFolders(title = "选择素材文件夹（含子文件夹，可多选）"): Promise<string[]> {
    if (wv) return (await call<string[]>("pick-folders", { title })) || [];
    const raw = window.prompt(`${title}（文件夹绝对路径，多个用 ; 分隔）`);
    return raw ? raw.split(/[;\n]/).map((s) => s.trim()).filter(Boolean) : [];
  },
  /** 界面缩放（只在宿主里生效） */
  zoom(z: number) {
    if (wv) wv.postMessage({ type: "zoom", payload: z });
  },
  /** 用系统默认程序打开文件 */
  openPath(path: string) {
    if (wv) wv.postMessage({ type: "open-path", payload: path });
  },
  copy(text: string) {
    return navigator.clipboard?.writeText(text).catch(() => undefined);
  },
};
