import { useCallback, useEffect, useRef, useState, type DependencyList } from "react";
import { buildWsUrl } from "./conn";

/** 异步数据加载：{ data, error, loading, reload, setData } */
export function useAsync<T>(fn: () => Promise<T>, deps: DependencyList = []) {
  const [data, setData] = useState<T | undefined>(undefined);
  const [error, setError] = useState<Error | null>(null);
  const [loading, setLoading] = useState(true);
  const seq = useRef(0);
  const fnRef = useRef(fn);
  fnRef.current = fn;

  const reload = useCallback(async (opts: { silent?: boolean } = {}) => {
    const my = ++seq.current;
    if (!opts.silent) setLoading(true);
    setError(null);
    try {
      const r = await fnRef.current();
      if (my === seq.current) setData(r);
      return r;
    } catch (e: any) {
      if (my === seq.current) setError(e instanceof Error ? e : new Error(String(e)));
      return undefined;
    } finally {
      if (my === seq.current) setLoading(false);
    }
  }, []);

  useEffect(() => {
    reload();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, deps);

  return { data, error, loading, reload, setData };
}

/** setInterval 的 React 封装；delay 为 null 时暂停 */
export function useInterval(cb: () => void, delay: number | null) {
  const ref = useRef(cb);
  ref.current = cb;
  useEffect(() => {
    if (delay === null) return;
    const id = window.setInterval(() => ref.current(), delay);
    return () => window.clearInterval(id);
  }, [delay]);
}

/** 防抖值（输入法组合输入期间不触发） */
export function useDebounced<T>(value: T, delay = 280): T {
  const [v, setV] = useState(value);
  useEffect(() => {
    const id = window.setTimeout(() => setV(value), delay);
    return () => window.clearTimeout(id);
  }, [value, delay]);
  return v;
}

/** 全局事件监听 */
export function useEventListener<K extends keyof WindowEventMap>(
  type: K,
  handler: (e: WindowEventMap[K]) => void,
  target: Window | Document | HTMLElement | null = window
) {
  const ref = useRef(handler);
  ref.current = handler;
  useEffect(() => {
    if (!target) return;
    const fn = (e: any) => ref.current(e);
    target.addEventListener(type, fn);
    return () => target.removeEventListener(type, fn);
  }, [type, target]);
}

/** 快捷键：combo 形如 "mod+k" / "esc" / "mod+shift+p"（mod = Ctrl 或 ⌘） */
export function useHotkey(combo: string, handler: (e: KeyboardEvent) => void, opts: { allowInInput?: boolean } = {}) {
  const ref = useRef(handler);
  ref.current = handler;
  useEffect(() => {
    const parts = combo.toLowerCase().split("+");
    const key = parts[parts.length - 1];
    const needMod = parts.includes("mod");
    const needShift = parts.includes("shift");
    const needAlt = parts.includes("alt");
    const fn = (e: KeyboardEvent) => {
      const tag = (e.target as HTMLElement)?.tagName || "";
      const inInput = tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || (e.target as HTMLElement)?.isContentEditable;
      if (inInput && !opts.allowInInput && !needMod) return;
      const mod = e.ctrlKey || e.metaKey;
      if (needMod !== mod || needShift !== e.shiftKey || needAlt !== e.altKey) return;
      const k = e.key.toLowerCase();
      if (k === key || (key === "esc" && k === "escape")) {
        ref.current(e);
      }
    };
    window.addEventListener("keydown", fn);
    return () => window.removeEventListener("keydown", fn);
  }, [combo, opts.allowInInput]);
}

/** localStorage 持久化 state */
export function useLocalState<T>(key: string, initial: T): [T, (v: T | ((p: T) => T)) => void] {
  const [v, setV] = useState<T>(() => {
    try {
      const raw = localStorage.getItem(key);
      return raw ? (JSON.parse(raw) as T) : initial;
    } catch {
      return initial;
    }
  });
  const set = useCallback(
    (next: T | ((p: T) => T)) => {
      setV((prev) => {
        const val = typeof next === "function" ? (next as (p: T) => T)(prev) : next;
        try {
          localStorage.setItem(key, JSON.stringify(val));
        } catch {
          /* ignore */
        }
        return val;
      });
    },
    [key]
  );
  return [v, set];
}

export interface SocketOptions {
  onMessage: (data: any, ws: WebSocket) => void;
  onOpen?: (ws: WebSocket) => void;
  onClose?: () => void;
  /** 心跳间隔（毫秒），发送 {type:"ping"} */
  pingMs?: number;
  /** 是否自动重连（指数退避，上限 15s） */
  reconnect?: boolean;
}

/**
 * 可自动重连的 WebSocket。路径自动附带 token。
 * 返回 { send, close, socket() }。
 */
export function createSocket(pathWithQuery: string, opts: SocketOptions) {
  let ws: WebSocket | null = null;
  let closed = false;
  let attempt = 0;
  let pingTimer: number | null = null;
  let retryTimer: number | null = null;

  const connect = () => {
    if (closed) return;
    try {
      ws = new WebSocket(buildWsUrl(pathWithQuery));
    } catch {
      schedule();
      return;
    }
    ws.onopen = () => {
      attempt = 0;
      if (opts.pingMs) {
        pingTimer = window.setInterval(() => {
          try {
            ws?.send(JSON.stringify({ type: "ping" }));
          } catch {
            /* ignore */
          }
        }, opts.pingMs);
      }
      opts.onOpen?.(ws!);
    };
    ws.onmessage = (ev) => {
      let data: any = ev.data;
      try {
        data = JSON.parse(ev.data);
      } catch {
        /* raw */
      }
      opts.onMessage(data, ws!);
    };
    ws.onclose = () => {
      if (pingTimer) window.clearInterval(pingTimer);
      pingTimer = null;
      opts.onClose?.();
      schedule();
    };
    ws.onerror = () => {
      /* onclose 会接着触发 */
    };
  };
  const schedule = () => {
    if (closed || opts.reconnect === false) return;
    attempt++;
    const delay = Math.min(15000, 600 * Math.pow(1.7, attempt));
    retryTimer = window.setTimeout(connect, delay);
  };
  connect();

  return {
    send(data: any) {
      if (ws && ws.readyState === WebSocket.OPEN) {
        ws.send(typeof data === "string" ? data : JSON.stringify(data));
        return true;
      }
      return false;
    },
    close() {
      closed = true;
      if (pingTimer) window.clearInterval(pingTimer);
      if (retryTimer) window.clearTimeout(retryTimer);
      if (ws) {
        ws.onclose = null;
        try {
          ws.close();
        } catch {
          /* ignore */
        }
      }
      ws = null;
    },
    socket: () => ws,
  };
}

/**
 * 空格 = 播放 / 暂停。仅当 scopeRef 指向的页面正在显示、且焦点不在输入框 / 按钮 / 滑块上时生效，
 * 避免与审片、剪辑等其他页面的空格快捷键冲突。
 */
export function useSpacePlayPause(scopeRef: { current: HTMLElement | null }, handler: () => void) {
  const ref = useRef(handler);
  ref.current = handler;
  useEffect(() => {
    const fn = (e: KeyboardEvent) => {
      if (e.key !== " " && e.code !== "Space") return;
      if (e.ctrlKey || e.metaKey || e.altKey || e.repeat) return;
      const el = e.target as HTMLElement | null;
      const tag = el?.tagName || "";
      if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || tag === "BUTTON" || el?.isContentEditable) return;
      if (el?.closest?.('[role="slider"],[role="button"],[role="textbox"]')) return;
      const scope = scopeRef.current;
      if (!scope || scope.getClientRects().length === 0) return;
      e.preventDefault();
      ref.current();
    };
    window.addEventListener("keydown", fn);
    return () => window.removeEventListener("keydown", fn);
  }, [scopeRef]);
}
