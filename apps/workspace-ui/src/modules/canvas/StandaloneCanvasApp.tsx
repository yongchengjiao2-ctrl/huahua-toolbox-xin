import { useCallback, useEffect, useState } from "react";
import { FileText, Image, Film, RefreshCw } from "lucide-react";
import { onDesktopMessage, postDesktopShellMessage } from "@/core/desktop";
import { useRoute } from "@/core/router";
import { useSession } from "@/core/session";
import { cloudChatRoute, STORAGE_CLOUD_SESSION_KEY, STORAGE_CONN_KEY, useConn } from "@/core/conn";
import { Button, toast } from "@/ui";
import { EmbeddedYingceCanvasHost } from "./EmbeddedYingceCanvasHost";
import "./canvasStart.css";

function CanvasStart({ loading, error, retry }: { loading: boolean; error: string; retry: () => void }) {
  const [slow, setSlow] = useState(false);
  useEffect(() => {
    const timer = setTimeout(() => setSlow(true), 35000);
    return () => clearTimeout(timer);
  }, []);
  return (
    <div className="hh-canvas-start" role="status" aria-live="polite">
      <div className="hh-canvas-sequence" aria-hidden="true">
        <svg viewBox="0 0 360 146" fill="none">
          <path d="M36 84 C103 84 76 42 154 57 M214 57 C280 57 266 24 324 24 M214 78 C279 78 271 119 313 119" />
        </svg>
        <span><FileText /></span><span><Image /></span><span><Film /></span>
        <img src="/brand/huahua-face-cut-256.png" alt="" draggable={false} />
      </div>
      <h1>花花画布</h1>
      <p>{error || (slow ? "启动时间较长，可以继续等待或重新加载。" : loading ? "正在打开画布…" : "正在连接工作台…")}</p>
      {(error || slow) && <Button icon={<RefreshCw />} onClick={retry}>重新加载</Button>}
    </div>
  );
}

export function StandaloneCanvasApp() {
  const phase = useSession(s => s.phase);
  const uid = useConn(s => s.user?.id);
  const token = useConn(s => s.token);
  const [session, setSession] = useState("");
  const [error, setError] = useState("");
  const [opened, setOpened] = useState(false);
  useEffect(() => {
    if (phase !== "ready" || !uid || !token) return;
    const abort = new AbortController();
    const cloud = cloudChatRoute();
    const conn = useConn.getState();
    setSession("");
    setOpened(false);
    setError("");
    // 会话用同源请求交接，不把登录令牌留在地址栏、历史记录或资源请求里。
    void fetch("/yingce-canvas/session/start", {
      method: "POST", credentials: "same-origin", redirect: "error", cache: "no-store",
      headers: { "Content-Type": "application/json", Authorization: "Bearer " + token },
      body: JSON.stringify({
        uid,
        cloudBase: cloud?.base || (conn.mode === "remote" ? conn.remoteUrl : ""),
        cloudToken: cloud?.token,
      }),
      signal: abort.signal,
    }).then(async res => {
      const result = await res.json().catch(() => null);
      if (abort.signal.aborted) return;
      if (!res.ok || result?.ok !== true) {
        setError(res.status === 401 || res.status === 403 ? "无法确认画布账号，请在工具箱重新登录后重试。" : "画布服务暂时不可用，请重新加载。");
        return;
      }
      if (!result.cloud) toast.warning("当前仅可编辑本机画布。使用在线模型前，请在工具箱重新登录官网账号。");
      setSession(uid);
    }).catch(() => {
      if (!abort.signal.aborted) setError("无法连接画布服务，请检查网络后重新加载。");
    });
    return () => abort.abort();
  }, [phase, token, uid]);
  const [roomId, setRoomId] = useState(() => useRoute.getState().sub.roomId);
  const onReady = useCallback(() => setOpened(true), []);
  useEffect(() => {
    if (phase !== "ready") return;
    const receive = (msg: { subQuery?: string }) => {
      if (!msg || typeof msg.subQuery !== "string") return;
      const sub = new URLSearchParams(msg.subQuery);
      const room = sub.get("roomId");
      if (room) setRoomId(room);
      const next: Record<string, string> = {};
      for (const key of ["roomId", "useAsset", "useAssetFile", "useText", "useSkill"]) {
        const value = sub.get(key);
        if (value) next[key] = value;
      }
      if (Object.keys(next).length) useRoute.getState().setSub(next);
    };
    const browserMessage = (ev: MessageEvent) => {
      if (window.opener && ev.source === window.opener && ev.origin === location.origin && ev.data?.type === "canvas_handoff") receive(ev.data);
    };
    const linkedToken = cloudChatRoute()?.token;
    const accountChanged = (ev: StorageEvent) => {
      if (ev.key === STORAGE_CLOUD_SESSION_KEY && cloudChatRoute()?.token !== linkedToken) location.reload();
      if (ev.key === STORAGE_CONN_KEY && ev.storageArea === localStorage) {
        try {
          const next = JSON.parse(ev.newValue || "{}");
          if (next.token !== useConn.getState().token || next.user?.id !== uid) location.reload();
        } catch { location.reload(); }
      }
    };
    const unsubscribe = onDesktopMessage("canvas_handoff", receive);
    window.addEventListener("storage", accountChanged);
    window.addEventListener("message", browserMessage);
    postDesktopShellMessage({ type: "canvas_window_ready" });
    return () => {
      unsubscribe();
      window.removeEventListener("storage", accountChanged);
      window.removeEventListener("message", browserMessage);
    };
  }, [phase, uid]);
  return (
    <>
      {phase === "ready" && session && session === uid && <EmbeddedYingceCanvasHost key={uid} initialRoomId={roomId} onReady={onReady} />}
      {!opened && <CanvasStart loading={!!session} error={error} retry={() => location.reload()} />}
    </>
  );
}

export default StandaloneCanvasApp;
