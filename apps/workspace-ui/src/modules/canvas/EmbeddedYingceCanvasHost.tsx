import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useConn } from "@/core/conn";
import { openDetachedTool, openStandaloneCanvas } from "@/core/desktop";
import { useRoute } from "@/core/router";
import { loadCanvasUseRequest, recordCanvasUse, takeCanvasUseParams, type CanvasUseRequest } from "@/core/canvasHandoff";
import { useUi } from "@/core/ui-store";
import { toast } from "@/ui";
import { LegacyDataPrompt } from "./LegacyDataPrompt";

/** 画布（iframe）发给宿主的消息。约定见 docs/huahua-canvas/reports/HC-04.md「需要宿主配合」。 */
export type HuahuaCanvasHostMessage =
  | { type: "huahua:open-standalone-canvas"; roomId?: string }
  | { type: "huahua:open-recharge"; category?: "all" | "credits" | "storage" }
  | { type: "huahua:request-login"; next?: string }
  /** HC-09：画布里的建团队、邀请、退出、成员与积分管理，统一跳到工具箱「会员中心 → 团队」。teamId 是花花团队 ID。 */
  | { type: "huahua:open-team"; teamId?: string }
  /** HC-27：画布页面加载好了，可以接收「入画布」的内容；放好（或取消、失败）以后回一条结果。 */
  | { type: "huahua:canvas-ready"; path?: string }
  | { type: "huahua:use-in-canvas-result"; id: string; status: "inserted" | "cancelled" | "failed"; inserted: number; total: number };

/** 只认同源（宿主和画布都由 core-engine 托管）、并且来自本宿主 iframe 的消息。 */
export function isTrustedCanvasMessage(
  ev: Pick<MessageEvent, "origin" | "source" | "data">,
  expectedOrigin: string,
  frameWindow: MessageEventSource | null | undefined
): ev is MessageEvent<HuahuaCanvasHostMessage> {
  if (ev.origin !== expectedOrigin) return false;
  if (!frameWindow || ev.source !== frameWindow) return false;
  const data = ev.data;
  return Boolean(data && typeof data === "object" && typeof (data as { type?: unknown }).type === "string");
}

/** 仅在独立画布窗口挂载，在同源隔离页面里保留画布自己的路由、样式和登录交接。 */
export function EmbeddedYingceCanvasHost({ initialRoomId, onReady }: { initialRoomId?: string; onReady: () => void }) {
  const token = useConn((st) => st.token);
  const user = useConn((st) => st.user);
  const uid = user?.id || "";
  const uname = user?.username || "";
  const disp = user?.displayName || user?.username || "";
  const role = user?.role || "";
  const iframeRef = useRef<HTMLIFrameElement>(null);
  // 画布请求登录后，等工具箱登录完成（token 变化）再重新加载 iframe，让画布带着新账号重新进入。
  const loginRequestedRef = useRef(false);
  const rechargePendingRef = useRef(false);
  const [reloadSeq, setReloadSeq] = useState(0);
  // HC-20：画布加载完（身份 Cookie 已写好）再查旧版数据；没登录时不提示，免得把旧数据迁到访客名下。
  const [frameLoadedFor, setFrameLoadedFor] = useState("");
  // HC-27：等画布回了结果才从队列里去掉；画布中途重新加载（例如登录后）会再发一次，画布按编号去重。
  const frameReadyRef = useRef(false);
  const useQueueRef = useRef<CanvasUseRequest[]>([]);
  const sendUseRequest = useCallback((request: CanvasUseRequest) => {
    iframeRef.current?.contentWindow?.postMessage({ type: "huahua:use-in-canvas", request }, window.location.origin);
  }, []);
  const routeSub = useRoute((st) => st.sub);
  useEffect(() => {
    // 没登录时先不取：登录后画布重新加载，再用新账号读取。
    if (!uid) return;
    const params = takeCanvasUseParams();
    if (!params) return;
    void loadCanvasUseRequest(params)
      .then((request) => {
        useQueueRef.current.push(request);
        if (frameReadyRef.current) sendUseRequest(request);
      })
      .catch((e: unknown) => toast.error(e instanceof Error ? e.message : "没有放进画布，请重试"));
  }, [routeSub, sendUseRequest, uid]);
  const reloadFrame = useCallback(() => setReloadSeq((n) => n + 1), []);
  useEffect(() => {
    if (!loginRequestedRef.current || !token) return;
    loginRequestedRef.current = false;
    setReloadSeq((n) => n + 1);
  }, [token]);

  const iframeSrc = useMemo(() => {
    const qs = new URLSearchParams();
    qs.set("standaloneCanvas", "1");
    const urlParams =
      typeof window !== "undefined" ? new URLSearchParams(window.location.search) : null;
    const roomId = (initialRoomId || urlParams?.get("roomId") || "").trim();
    if (roomId) {
      qs.set("roomId", roomId);
    }
    if (uid) {
      qs.set("hh_uid", uid);
    }
    if (uname) {
      qs.set("hh_uname", uname);
    }
    if (disp) {
      qs.set("hh_disp", disp);
    }
    if (role) {
      qs.set("hh_role", role);
    }
    const qStr = qs.toString();
    return `/yingce-canvas/canvas${qStr ? `?${qStr}` : ""}`;
  }, [disp, initialRoomId, role, uid, uname]);

  useEffect(() => {
    const onMessage = (ev: MessageEvent) => {
      if (!isTrustedCanvasMessage(ev, window.location.origin, iframeRef.current?.contentWindow)) return;
      const data = ev.data;
      switch (data.type) {
        case "huahua:open-standalone-canvas": {
          const roomId = typeof data.roomId === "string" ? data.roomId.trim() : "";
          openStandaloneCanvas(roomId ? { roomId } : undefined);
          break;
        }
        case "huahua:open-recharge":
          // 工具箱「充值中心」目前不分栏，category 先不区分。
          // 独立大窗（花花画布.exe / --canvas）里只有画布，充值中心另开一个工具窗口。
          // HC-06：充值回来（窗口重新获得焦点）时通知画布刷新花花积分余额。
          rechargePendingRef.current = true;
          openDetachedTool("recharge-center", "充值中心");
          break;
        case "huahua:open-team": {
          const teamId = typeof data.teamId === "string" ? data.teamId.trim().slice(0, 160) : "";
          const sub: Record<string, string> = { tab: "team" };
          if (teamId) sub.teamId = teamId;
          // 独立大窗里只有画布：团队管理另开一个工具窗口。
          openDetachedTool("membership-center", "团队管理", sub);
          break;
        }
        case "huahua:canvas-ready":
          onReady();
          frameReadyRef.current = true;
          useQueueRef.current.forEach(sendUseRequest);
          break;
        case "huahua:use-in-canvas-result": {
          const request = useQueueRef.current.find((item) => item.id === data.id);
          useQueueRef.current = useQueueRef.current.filter((item) => item.id !== data.id);
          if (request && data.status === "inserted" && data.inserted > 0) void recordCanvasUse(request);
          break;
        }
        case "huahua:request-login":
          loginRequestedRef.current = true;
          useUi.getState().openLogin("请先登录花花工具箱，登录后花花画布会自动刷新");
          break;
        default:
          break;
      }
    };
    // 独立窗口切回前台时同步其他窗口产生的充值、扣费、退款。
    let lastRefresh = 0;
    const onFocus = () => {
      if (document.hidden || !frameReadyRef.current) return;
      if (!rechargePendingRef.current && Date.now() - lastRefresh < 1500) return;
      lastRefresh = Date.now();
      rechargePendingRef.current = false;
      iframeRef.current?.contentWindow?.postMessage({ type: "huahua:wallet-changed" }, window.location.origin);
    };
    window.addEventListener("message", onMessage);
    window.addEventListener("focus", onFocus);
    document.addEventListener("visibilitychange", onFocus);
    return () => {
      window.removeEventListener("message", onMessage);
      window.removeEventListener("focus", onFocus);
      document.removeEventListener("visibilitychange", onFocus);
    };
  }, [sendUseRequest, onReady]);

  return (
    <div
      style={{
        position: "relative",
        width: "100%",
        height: "100dvh",
        overflow: "hidden",
        background: "var(--surface-0)",
        contain: "strict",
      }}
    >
      <iframe
        ref={iframeRef}
        key={`${uid || "local"}:${reloadSeq}`}
        src={iframeSrc}
        referrerPolicy="no-referrer"
        onLoad={() => setFrameLoadedFor(uid)}
        title="花花画布"
        allow="clipboard-read; clipboard-write; fullscreen"
        style={{
          width: "100%",
          height: "100%",
          border: 0,
          display: "block",
          background: "transparent",
        }}
      />
      {uid && token ? <LegacyDataPrompt key={uid} ready={frameLoadedFor === uid} onMigrated={reloadFrame} /> : null}
    </div>
  );
}

export default EmbeddedYingceCanvasHost;
