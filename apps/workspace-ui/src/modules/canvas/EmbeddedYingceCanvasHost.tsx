import { useEffect, useMemo } from "react";
import { useConn } from "@/core/conn";
import { openStandaloneCanvas } from "@/core/desktop";

export interface EmbeddedYingceCanvasHostProps {
  mode: "embedded" | "standalone";
  initialRoomId?: string;
  importedBannerText?: string;
}

/**
 * 真实内置影策画布引擎宿主（直接复用花花工具箱已登录账号 · 零登录框 · 无中间页直达画布 · 独立大窗联动）
 */
export function EmbeddedYingceCanvasHost({
  mode,
  initialRoomId,
  importedBannerText,
}: EmbeddedYingceCanvasHostProps) {
  const token = useConn((st) => st.token);
  const user = useConn((st) => st.user);
  const uid = user?.id || "";
  const uname = user?.username || "";
  const disp = user?.displayName || user?.username || "";
  const role = user?.role || "";

  const iframeSrc = useMemo(() => {
    const qs = new URLSearchParams();
    if (mode === "embedded") {
      qs.set("embedded", "1");
    } else {
      qs.set("standaloneCanvas", "1");
    }
    const urlParams =
      typeof window !== "undefined" ? new URLSearchParams(window.location.search) : null;
    const roomId = (initialRoomId || urlParams?.get("roomId") || "").trim();
    if (roomId) {
      qs.set("roomId", roomId);
    }
    if (token) {
      qs.set("hh_token", token);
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
  }, [disp, initialRoomId, mode, role, token, uid, uname]);

  useEffect(() => {
    const onMessage = (ev: MessageEvent) => {
      const data = ev.data;
      if (!data || typeof data !== "object") return;
      if (data.type === "huahua:open-standalone-canvas") {
        const roomId = typeof data.roomId === "string" ? data.roomId.trim() : "";
        openStandaloneCanvas(roomId ? { roomId } : undefined);
      }
    };
    window.addEventListener("message", onMessage);
    return () => window.removeEventListener("message", onMessage);
  }, []);

  return (
    <div
      style={{
        position: "relative",
        width: "100%",
        height: mode === "standalone" ? "100dvh" : "calc(100dvh - 58px)",
        minHeight: mode === "standalone" ? "100dvh" : 620,
        overflow: "hidden",
        borderRadius: mode === "standalone" ? 0 : 16,
        border: mode === "standalone" ? "none" : "1px solid var(--border-subtle)",
        background: "var(--surface-0)",
        contain: "strict",
      }}
    >
      {importedBannerText ? (
        <div
          style={{
            position: "absolute",
            left: "50%",
            top: 12,
            transform: "translateX(-50%)",
            zIndex: 30,
            padding: "5px 14px",
            borderRadius: 999,
            fontSize: 12,
            fontWeight: 600,
            background: "rgba(20, 19, 26, 0.88)",
            color: "#F5C26B",
            border: "1px solid rgba(245, 194, 107, 0.35)",
            pointerEvents: "none",
          }}
        >
          ✦ {importedBannerText}
        </div>
      ) : null}

      <iframe
        key={`${mode}:${uid || "local"}`}
        src={iframeSrc}
        title="花花画布 · 内置影策无限画布引擎"
        allow="clipboard-read; clipboard-write; fullscreen"
        style={{
          width: "100%",
          height: "100%",
          border: 0,
          display: "block",
          background: "transparent",
        }}
      />
    </div>
  );
}

export default EmbeddedYingceCanvasHost;
