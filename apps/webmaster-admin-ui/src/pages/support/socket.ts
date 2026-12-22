/* 实时客服通道：沿用旧版 connectSupportWebSocket —— /ws/support?role=admin&token=，断开 3.5 秒重连。
 * 旧版只有站长连接（岗位账号「手动刷新」），这里相同。连接挂在 Shell 上，离开客服页也能收到新消息提醒。 */
import { useEffect } from "react";
import { create } from "zustand";
import { session } from "@/api/client";

export interface SupportEvent {
  type: string;
  session?: Record<string, unknown> & { id: string };
  message?: Record<string, unknown> & { id: string; senderRole?: string; senderName?: string; content?: string };
  sessionId?: string;
  userOnline?: boolean;
  report?: { title?: string };
  ticket?: { subject?: string };
}

type Listener = (e: SupportEvent) => void;
const listeners = new Set<Listener>();

export const useSupportLive = create<{ status: "off" | "connecting" | "online" | "retrying" }>(() => ({ status: "off" }));

/** 页面订阅实时事件 */
export function onSupportEvent(fn: Listener) {
  listeners.add(fn);
  return () => {
    listeners.delete(fn);
  };
}

export function useSupportSocket(enabled: boolean, onGlobal: Listener) {
  useEffect(() => {
    if (!enabled || typeof WebSocket === "undefined") return;
    let ws: WebSocket | null = null;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let stopped = false;
    const connect = () => {
      if (stopped) return;
      const base = session.apiBase || location.origin;
      const origin = base.replace(/^http:/i, "ws:").replace(/^https:/i, "wss:");
      const tok = session.token ? `&token=${encodeURIComponent(session.token)}` : "";
      useSupportLive.setState({ status: ws ? "retrying" : "connecting" });
      try {
        ws = new WebSocket(`${origin}/ws/support?role=admin${tok}`);
      } catch {
        timer = setTimeout(connect, 3500);
        return;
      }
      ws.onopen = () => useSupportLive.setState({ status: "online" });
      ws.onmessage = (ev) => {
        let data: SupportEvent | null = null;
        try {
          data = JSON.parse(ev.data);
        } catch {
          return;
        }
        if (!data?.type) return;
        onGlobal(data);
        listeners.forEach((l) => l(data!));
      };
      ws.onclose = () => {
        if (stopped) return;
        useSupportLive.setState({ status: "retrying" });
        timer = setTimeout(connect, 3500);
      };
    };
    connect();
    return () => {
      stopped = true;
      clearTimeout(timer);
      try {
        ws?.close();
      } catch {
        /* 已关闭 */
      }
      useSupportLive.setState({ status: "off" });
    };
  }, [enabled, onGlobal]);
}

/** 当前打开的会话：在客服页打开的会话不再弹「新消息」提醒（与旧版相同） */
export const activeChat = { id: "" };
