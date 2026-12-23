// 与 .NET 宿主通信（window.chrome.webview）。在普通浏览器里自动降级。
import { token } from "./api";
import { useCut } from "./store";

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

/* ---------- 普通浏览器：拿不到本机路径，先把文件交给剪辑引擎存好，再按路径导入 ---------- */
interface Picked { file: File; name: string }
const EXT = {
  audio: ".mp3,.wav,.m4a,.aac,.flac,.ogg,.opus,.wma",
  media: ".mp4,.mov,.mkv,.avi,.webm,.m4v,.flv,.wmv,.mts,.m2ts,.ts,.3gp,.jpg,.jpeg,.png,.webp,.bmp,.gif,.heic,.tif,.tiff,.mp3,.wav,.m4a,.aac,.flac,.ogg,.opus,.wma",
};
const usable = (name: string) => EXT.media.split(",").some((x) => name.toLowerCase().endsWith(x));

function pickInput(kind: keyof typeof EXT, folder: boolean): Promise<Picked[]> {
  return new Promise((resolve) => {
    const el = document.createElement("input");
    el.type = "file";
    el.multiple = true;
    if (folder) (el as any).webkitdirectory = true;
    else el.accept = EXT[kind];
    const done = () => {
      resolve([...(el.files || [])].map((file) => ({ file, name: (file as any).webkitRelativePath || file.name })));
      el.remove();
    };
    el.onchange = done;
    el.oncancel = () => window.setTimeout(done, 1000); // 有的环境先报取消再给文件，稍等再下结论
    el.style.display = "none";
    document.body.append(el);
    el.click();
  });
}

/** 存进剪辑引擎的数据目录；选的是文件夹就返回文件夹路径，素材库里保留原来的层级 */
async function stage(picked: Picked[], folder: boolean): Promise<string[]> {
  const toast = (text: string, tone: "info" | "err" = "info") => useCut.getState().toast(text, tone);
  const files = picked.filter((f) => usable(f.name));
  if (!files.length) {
    if (picked.length) toast("没有能导入的素材。支持常见的视频、图片和音频格式", "err");
    return [];
  }
  toast(files.length > 1 ? `正在读入 ${files.length} 个素材，完成前不要关闭页面` : `正在读入「${files[0].file.name}」`);
  const batch = [...crypto.getRandomValues(new Uint8Array(8))].map((x) => x.toString(16).padStart(2, "0")).join("");
  let root = "", next = 0, why = "";
  const failed: string[] = [];
  const paths: string[] = new Array(files.length).fill("");
  const send = async (i: number) => {
    const f = files[i];
    try {
      const r = await fetch(`/api/cut/uploads?batch=${batch}&name=${encodeURIComponent(f.name)}`, { method: "POST", headers: { "X-Cut-Token": token, "Content-Type": "application/octet-stream" }, body: f.file });
      const v = await r.json();
      if (!r.ok) throw new Error(v.error);
      root = v.root;
      paths[i] = v.path;
    } catch (e: any) {
      if (e?.message && !(e instanceof TypeError)) why = e.message;
      failed.push(f.file.name);
    }
  };
  await Promise.all([0, 1, 2].map(async () => { while (next < files.length) await send(next++); }));
  if (failed.length) toast(`${failed.length} 个素材没有读入：${failed.slice(0, 3).join("、")}。${why || "和剪辑引擎的连接断了，请重新选择"}`, "err");
  const ok = paths.filter(Boolean);
  if (!folder || !root) return ok;
  const sep = root.includes("\\") ? "\\" : "/";
  return [...new Set(ok.map((p) => { const rel = p.slice(root.length + 1).split(sep); return rel.length > 1 ? root + sep + rel[0] : p; }))];
}

/** 选了又不要的：读入的那份立刻删掉。桌面版用的是原文件，不会动 */
export function discardStaged(paths: string[]) {
  const mine = paths.filter((p) => /[\\/]uploads[\\/][0-9a-f]{16}[\\/]/.test(p));
  if (mine.length) void fetch("/api/cut/uploads/discard", { method: "POST", keepalive: true, headers: { "X-Cut-Token": token, "Content-Type": "application/json" }, body: JSON.stringify({ paths: mine }) }).catch(() => undefined);
}

async function readEntry(entry: any, base = ""): Promise<Picked[]> {
  if (entry.isFile) return new Promise((resolve) => entry.file((file: File) => resolve([{ file, name: base + file.name }]), () => resolve([])));
  const reader = entry.createReader();
  const out: Picked[] = [];
  for (;;) {
    const part: any[] = await new Promise((resolve) => reader.readEntries(resolve, () => resolve([])));
    if (!part.length) return out;
    for (const e of part) out.push(...(await readEntry(e, `${base}${entry.name}/`)));
  }
}

/** 从系统里拖进来的文件：桌面版交给宿主换成路径，浏览器里先读入。拿到路径后和桌面版发同样的事件 */
export function takeDrop(dt: DataTransfer, timeline?: { projectId: string; trackId?: string; at: number }) {
  if (wv?.postMessageWithAdditionalObjects) {
    if (dt.files.length) wv.postMessageWithAdditionalObjects(timeline ? JSON.stringify({ type: "timeline-files", ...timeline }) : "files-dropped", dt.files);
    return;
  }
  // 事件结束后 DataTransfer 就读不到了，先同步取出来
  const entries = [...dt.items].map((i) => i.webkitGetAsEntry?.()).filter(Boolean);
  const plain = [...dt.files].map((file) => ({ file, name: file.name }));
  void (async () => {
    const picked = entries.length ? (await Promise.all(entries.map((e) => readEntry(e)))).flat() : plain;
    const paths = await stage(picked, entries.some((e: any) => e.isDirectory));
    if (!paths.length) return;
    const ev = timeline ? new CustomEvent("cut-timeline-files", { cancelable: true, detail: { ...timeline, paths } }) : new CustomEvent("cut-files", { cancelable: true, detail: paths });
    if (window.dispatchEvent(ev)) discardStaged(paths); // 没有页面接手（窗口已经关了）
  })();
}

export const native = {
  /** 打开系统文件对话框，返回本机绝对路径 */
  async pickFiles(kind: "media" | "audio" = "media"): Promise<string[]> {
    if (wv) return (await call<string[]>("pick-files", { kind })) || [];
    return stage(await pickInput(kind, false), false);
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
    return stage(await pickInput("media", true), true);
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
