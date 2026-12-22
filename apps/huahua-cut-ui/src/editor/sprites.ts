import { token } from "@/lib/api";
import type { SpriteRequest } from "@/lib/types";

const handled = new Set<string>();

/** 收到引擎的文字画面请求：交给 Worker 画并上传 */
export function renderSprites(req: SpriteRequest): Promise<void> {
  if (handled.has(req.jobId)) return Promise.resolve();
  handled.add(req.jobId);
  return new Promise((resolve, reject) => {
    const w = new Worker(new URL("./spriteWorker.ts", import.meta.url), { type: "module" });
    w.onmessage = (e: MessageEvent<{ ok?: boolean; error?: string }>) => {
      w.terminate();
      if (e.data.error) reject(new Error(e.data.error));
      else resolve();
    };
    w.onerror = (e) => {
      w.terminate();
      reject(new Error(e.message || "Worker 出错"));
    };
    w.postMessage({ req, token });
  });
}
