import type { SpriteRequest } from "@/lib/types";
import { renderAndUpload } from "./spriteCore";

self.onmessage = (e: MessageEvent<{ req: SpriteRequest; token: string }>) => {
  renderAndUpload(e.data.req, e.data.token).then(
    () => self.postMessage({ ok: true }),
    (err: Error) => self.postMessage({ error: err?.message || String(err) }),
  );
};
