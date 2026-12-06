import { useCallback, useEffect, useRef, useState } from "react";
import {
  CheckCircle2,
  ExternalLink,
  Globe,
  KeyRound,
  Layers,
  Maximize2,
  Puzzle,
  RefreshCw,
  Wifi,
  X,
} from "lucide-react";
import {
  getCachedNativeCapabilities,
  getNativeCapabilities,
  isInDesktopShell,
  measureElementBounds,
  onNativeCapabilities,
  onNativeOverlayState,
  open831Browser,
  postDesktopShellMessage,
  updateOverlayBounds,
  type NativeCapabilities,
  type NativeOverlayState,
} from "@/core/desktop";
import { usePrefs } from "@/core/prefs";
import { useUi } from "@/core/ui-store";
import { useIsActiveWindow, useWindowCtx, useWindows } from "@/core/window";
import { Alert, Button, Card, hasOpenLayer, toast } from "@/ui";
import s from "./script.module.css";

export const DEFAULT_831_HOME_URL = "https://w2.831xz.com/";
export const FALLBACK_831_HOME_URL = "https://www.831xz.com/";

export interface Browser831NativePanelProps {
  /** 当前展示的 831 线路地址（受控，默认 https://w2.831xz.com/） */
  targetUrl?: string;
  /** 线路切换回调（供浏览器兜底条一键切换主备） */
  onTargetUrlChange?: (url: string) => void;
  /** 递增触发刷新/同步视口 */
  refreshSeq?: number;
  /** 受控：桌面壳是否处于独立大窗弹出状态 */
  poppedOut?: boolean;
  onPoppedOutChange?: (popped: boolean) => void;
  /** 当外层业务弹窗（如网络诊断 / 手贴 Token 弹窗）打开时，自动临时收起原生覆盖层 */
  suppressed?: boolean;
  /** 右侧工具箱是否展开（用于触发原生视口边界重算） */
  toolboxOpen?: boolean;
  onOpenProbe?: () => void;
  onOpenToken?: () => void;
  onOpenToolbox?: () => void;
}

/** 读取当前花花主题令牌并整理成 831 宿主与扩展通用的 CSS 变量字典 */
function readCurrentHuahuaThemePayload(appearance: "light" | "dark", accent: string) {
  const cs = typeof window !== "undefined" ? window.getComputedStyle(document.documentElement) : null;
  const pick = (name: string, fallback = "") => (cs ? cs.getPropertyValue(name).trim() || fallback : fallback);

  const bg = pick("--bg", appearance === "light" ? "#fcf8f1" : "#100f14");
  const surface = pick("--surface", appearance === "light" ? "#ffffff" : "#1c1a23");
  const surface2 = pick("--surface-2", appearance === "light" ? "#faf4e8" : "#23202c");
  const surface3 = pick("--surface-3", appearance === "light" ? "#f2eadb" : "#2a2635");
  const text = pick("--text", appearance === "light" ? "#221b13" : "#f6f1e7");
  const text2 = pick("--text-2", appearance === "light" ? "#6c6053" : "#b0a89e");
  const border = pick("--border", appearance === "light" ? "rgba(45, 32, 16, 0.1)" : "rgba(255, 232, 194, 0.09)");
  const borderStrong = pick(
    "--border-strong",
    appearance === "light" ? "rgba(45, 32, 16, 0.18)" : "rgba(255, 232, 194, 0.16)"
  );
  const accentColor = pick("--accent", appearance === "light" ? "#d9822b" : "#f4b04a");
  const accentHover = pick("--accent-hover", appearance === "light" ? "#c97420" : "#f7bf66");
  const accentSoft = pick("--accent-soft", appearance === "light" ? "#fdebd2" : "rgba(244, 176, 74, 0.14)");
  const accentText = pick("--accent-text", appearance === "light" ? "#a8601a" : "#f6bd62");
  const onAccent = pick("--on-accent", appearance === "light" ? "#ffffff" : "#1d1408");

  return {
    appearance,
    accent,
    vars: {
      "--bg-app": pick("--bg-app", bg),
      "--bg": bg,
      "--bg-elevated": pick("--bg-elevated", surface),
      "--surface": surface,
      "--surface-1": pick("--surface-1", surface2),
      "--surface-2": surface2,
      "--surface-3": surface3,
      "--text": text,
      "--text-2": text2,
      "--border": border,
      "--border-strong": borderStrong,
      "--accent": accentColor,
      "--accent-hover": accentHover,
      "--accent-soft": accentSoft,
      "--accent-text": accentText,
      "--on-accent": onAccent,
      "--hh-bg": bg,
      "--hh-surface": surface,
      "--hh-card": surface2,
      "--hh-border": border,
      "--hh-border-strong": borderStrong,
      "--hh-text": text,
      "--hh-muted": text2,
      "--hh-accent": accentColor,
      "--hh-accent-hover": accentHover,
      "--hh-accent-soft": accentSoft,
      "--hh-on-accent": onAccent,
    },
  };
}

export function Browser831NativePanel({
  targetUrl = DEFAULT_831_HOME_URL,
  onTargetUrlChange,
  refreshSeq = 0,
  poppedOut: controlledPoppedOut,
  onPoppedOutChange,
  suppressed = false,
  toolboxOpen = false,
  onOpenProbe,
  onOpenToken,
  onOpenToolbox,
}: Browser831NativePanelProps) {
  const inShell = isInDesktopShell();
  const isActiveWindow = useIsActiveWindow();
  const winCtx = useWindowCtx();
  const winState = useWindows((st) => (winCtx ? st.wins.find((w) => w.id === winCtx.id) || null : null));
  const resolvedAppearance = usePrefs((st) => st.resolvedAppearance);
  const accent = usePrefs((st) => st.accent);

  const globalOverlayOpen = useUi(
    (st) =>
      st.login.open ||
      st.license.open ||
      Boolean(st.payOrder) ||
      st.paletteOpen ||
      st.chatDrawerOpen ||
      st.notifyOpen ||
      Boolean(st.sheet)
  );

  const stageRef = useRef<HTMLDivElement | null>(null);
  const iframeRef = useRef<HTMLIFrameElement | null>(null);
  const lastRectKeyRef = useRef<string>("");
  const mountedDockRef = useRef<boolean>(false);
  const prevRefreshRef = useRef<number>(refreshSeq);

  const [internalPoppedOut, setInternalPoppedOut] = useState(false);
  const poppedOut = controlledPoppedOut !== undefined ? controlledPoppedOut : internalPoppedOut;
  const setPoppedOut = useCallback(
    (next: boolean) => {
      if (controlledPoppedOut === undefined) setInternalPoppedOut(next);
      onPoppedOutChange?.(next);
    },
    [controlledPoppedOut, onPoppedOutChange]
  );

  const [caps, setCaps] = useState<NativeCapabilities | null>(() => getCachedNativeCapabilities());
  const [overlayState, setOverlayState] = useState<NativeOverlayState | null>(null);
  const [detecting, setDetecting] = useState(false);
  const [layerOpen, setLayerOpen] = useState(false);
  const [fallbackBarDismissed, setFallbackBarDismissed] = useState(false);
  const [iframeLoaded, setIframeLoaded] = useState(false);

  const sendThemeToShell = useCallback(() => {
    if (!inShell) return;
    const payload = readCurrentHuahuaThemePayload(resolvedAppearance, accent);
    postDesktopShellMessage({
      type: "831_theme_sync",
      action: "831_theme_sync",
      appearance: payload.appearance,
      accent: payload.accent,
      vars: payload.vars,
    });
  }, [inShell, resolvedAppearance, accent]);

  // 监测 UI Portal 弹层（Dialog / Confirm / Popover / Menu）
  useEffect(() => {
    if (!inShell) return;
    const check = () => {
      const open = hasOpenLayer();
      setLayerOpen((prev) => (prev === open ? prev : open));
    };
    check();
    const timer = window.setInterval(check, 180);
    return () => window.clearInterval(timer);
  }, [inShell]);

  const winMinimized = winState?.mode === "min";
  const blocked = suppressed || globalOverlayOpen || layerOpen || !isActiveWindow || winMinimized;
  const shouldDock = inShell && !poppedOut && !blocked;

  const refreshCapabilities = useCallback(
    async (silent = true) => {
      if (!inShell) return null;
      setDetecting(true);
      try {
        const res = await getNativeCapabilities();
        if (res) setCaps(res);
        if (!silent) {
          if (res?.ext831Detected) {
            toast.success("已同步 831 内置网页与扩展视口");
          } else {
            toast.warning("未检测到 tools\\831-extension\\manifest.json，请确认桌面端安装完整");
          }
        }
        return res;
      } finally {
        setDetecting(false);
      }
    },
    [inShell]
  );

  // 主题变化或页面挂载时实时同步花花主题到桌面宿主 & 831 扩展
  useEffect(() => {
    if (!inShell) return;
    sendThemeToShell();
    const timer = window.setTimeout(sendThemeToShell, 320);
    return () => window.clearTimeout(timer);
  }, [inShell, sendThemeToShell]);

  useEffect(() => {
    if (!inShell) return;
    void refreshCapabilities(true);
    const unsubCaps = onNativeCapabilities((next) => setCaps(next));
    const unsubOverlay = onNativeOverlayState((st) => {
      if (st.target === "browser831" || st.target === "831") {
        setOverlayState(st);
        if (st.mode === "window" && st.visible) {
          setPoppedOut(true);
        } else if (st.mode === "dock" && st.visible) {
          setPoppedOut(false);
        }
        if (st.visible) {
          sendThemeToShell();
        }
      }
    });
    return () => {
      unsubCaps();
      unsubOverlay();
    };
  }, [inShell, refreshCapabilities, setPoppedOut, sendThemeToShell]);

  // 停靠挂载、ResizeObserver 与窗口拖动物理矩形实时同步（抽屉展开/收起时自动重算）
  useEffect(() => {
    if (!inShell) return;
    const el = stageRef.current;

    const hideBrowser831Overlay = () => {
      postDesktopShellMessage({
        type: "hide_embedded_overlays",
        action: "hide_embedded_overlays",
        target: "browser831",
      });
    };

    if (!shouldDock || !el) {
      if (mountedDockRef.current) {
        hideBrowser831Overlay();
        mountedDockRef.current = false;
        lastRectKeyRef.current = "";
      }
      return;
    }

    let rafId = 0;
    let debounceTimer: number | null = null;
    let disposed = false;

    const syncBounds = (forceOpen: boolean) => {
      if (disposed || !stageRef.current) return;
      const b = measureElementBounds(stageRef.current);
      if (b.width < 40 || b.height < 40) {
        if (mountedDockRef.current) {
          hideBrowser831Overlay();
          mountedDockRef.current = false;
          lastRectKeyRef.current = "";
        }
        return;
      }
      const key = `${b.x},${b.y},${b.width},${b.height}`;
      if (!forceOpen && key === lastRectKeyRef.current) return;
      lastRectKeyRef.current = key;
      if (forceOpen || !mountedDockRef.current) {
        open831Browser("dock", targetUrl, stageRef.current);
        mountedDockRef.current = true;
        sendThemeToShell();
      } else {
        updateOverlayBounds("browser831", stageRef.current);
      }
    };

    const scheduleSync = () => {
      if (debounceTimer !== null) window.clearTimeout(debounceTimer);
      debounceTimer = window.setTimeout(() => {
        debounceTimer = null;
        syncBounds(false);
      }, 24);
    };

    const initTimer = window.setTimeout(() => syncBounds(true), 32);

    const ro = new ResizeObserver(() => scheduleSync());
    ro.observe(el);
    if (document.documentElement) ro.observe(document.documentElement);

    const onWinChange = () => scheduleSync();
    window.addEventListener("resize", onWinChange);
    window.addEventListener("scroll", onWinChange, true);

    let lastTick = 0;
    const trackLoop = (ts: number) => {
      if (disposed) return;
      if (ts - lastTick >= 44) {
        lastTick = ts;
        syncBounds(false);
      }
      rafId = window.requestAnimationFrame(trackLoop);
    };
    rafId = window.requestAnimationFrame(trackLoop);

    return () => {
      disposed = true;
      window.clearTimeout(initTimer);
      if (debounceTimer !== null) window.clearTimeout(debounceTimer);
      window.cancelAnimationFrame(rafId);
      ro.disconnect();
      window.removeEventListener("resize", onWinChange);
      window.removeEventListener("scroll", onWinChange, true);
    };
  }, [
    inShell,
    shouldDock,
    targetUrl,
    toolboxOpen,
    sendThemeToShell,
    winState?.x,
    winState?.y,
    winState?.w,
    winState?.h,
    winState?.mode,
  ]);

  // 响应外部「刷新」点击
  useEffect(() => {
    if (refreshSeq === prevRefreshRef.current) return;
    prevRefreshRef.current = refreshSeq;
    if (!inShell) {
      setIframeLoaded(false);
      return;
    }
    void refreshCapabilities(true);
    if (poppedOut) {
      open831Browser("window", targetUrl);
      sendThemeToShell();
    } else if (!blocked && stageRef.current) {
      lastRectKeyRef.current = "";
      open831Browser("dock", targetUrl, stageRef.current);
      mountedDockRef.current = true;
      sendThemeToShell();
    }
  }, [refreshSeq, inShell, poppedOut, blocked, targetUrl, refreshCapabilities, sendThemeToShell]);

  // 切线路时立刻刷新弹出窗或停靠层
  const prevUrlRef = useRef<string>(targetUrl);
  useEffect(() => {
    if (prevUrlRef.current === targetUrl) return;
    prevUrlRef.current = targetUrl;
    setIframeLoaded(false);
    if (!inShell) return;
    if (poppedOut) {
      open831Browser("window", targetUrl);
      sendThemeToShell();
    } else if (!blocked && stageRef.current) {
      lastRectKeyRef.current = "";
      open831Browser("dock", targetUrl, stageRef.current);
      mountedDockRef.current = true;
      sendThemeToShell();
    }
  }, [targetUrl, inShell, poppedOut, blocked, sendThemeToShell]);

  // 组件卸载时立刻隐藏原生嵌入覆盖层（精准 target: "browser831"）
  useEffect(() => {
    return () => {
      if (isInDesktopShell()) {
        postDesktopShellMessage({
          type: "hide_embedded_overlays",
          action: "hide_embedded_overlays",
          target: "browser831",
        });
      }
    };
  }, []);

  const handleReDock = () => {
    if (!inShell) return;
    setPoppedOut(false);
    lastRectKeyRef.current = "";
    window.setTimeout(() => {
      if (stageRef.current) {
        open831Browser("dock", targetUrl, stageRef.current);
        mountedDockRef.current = true;
        sendThemeToShell();
      }
    }, 30);
  };

  const handlePopoutWindow = () => {
    if (!inShell) {
      window.open(targetUrl || DEFAULT_831_HOME_URL, "_blank", "noopener,noreferrer");
      return;
    }
    setPoppedOut(true);
    mountedDockRef.current = false;
    open831Browser("window", targetUrl);
    sendThemeToShell();
  };

  const isW2 = !targetUrl.toLowerCase().includes("www.831xz.com");
  const altUrl = isW2 ? FALLBACK_831_HOME_URL : DEFAULT_831_HOME_URL;
  const altLabel = isW2 ? "备用 www" : "主站 w2";

  return (
    <div ref={stageRef} className={s.fullBrowserStage}>
      {!inShell ? (
        <div className={s.webIframeWrap}>
          <iframe
            ref={iframeRef}
            key={`${targetUrl}::${refreshSeq}`}
            src={targetUrl}
            title="831 官网工作台"
            className={s.webIframe}
            allow="clipboard-read; clipboard-write; fullscreen"
            onLoad={() => setIframeLoaded(true)}
          />

          {/* 极简底部兜底浮条：若目标站返回 X-Frame-Options 拦截，1 键新标签页打开或切主备节点 */}
          {!fallbackBarDismissed && (
            <div className={s.webFallbackBar}>
              <span className={s.webFallbackHint}>
                <Globe size={13} />
                <span>
                  {iframeLoaded
                    ? "如页面因浏览器跨域策略空白，可直接新标签页打开 831 原站或切换主备节点"
                    : "正在直连 831 官网… 若目标站限制 iframe 嵌入，可点击右侧按钮新标签页打开"}
                </span>
              </span>
              <div className={s.webFallbackActions}>
                <button
                  type="button"
                  className={s.miniBarBtnAccent}
                  onClick={() => window.open(targetUrl, "_blank", "noopener,noreferrer")}
                >
                  <ExternalLink size={12} />
                  新标签页打开 831 原站
                </button>
                <button
                  type="button"
                  className={s.miniBarBtn}
                  onClick={() => onTargetUrlChange?.(altUrl)}
                >
                  <Globe size={12} />
                  切换{altLabel}
                </button>
                {onOpenToken && (
                  <button type="button" className={s.miniBarBtn} onClick={onOpenToken}>
                    <KeyRound size={12} />
                    手贴 Token
                  </button>
                )}
                {onOpenProbe && (
                  <button type="button" className={s.miniBarBtn} onClick={onOpenProbe}>
                    <Wifi size={12} />
                    诊断
                  </button>
                )}
                <button
                  type="button"
                  className={s.miniIconBtn}
                  title="收起提示条"
                  aria-label="收起提示条"
                  onClick={() => setFallbackBarDismissed(true)}
                >
                  <X size={13} />
                </button>
              </div>
            </div>
          )}
        </div>
      ) : poppedOut ? (
        <div className={s.nativeOverlayStateWrap}>
          <Card className={s.nativePlaceholderCard} padding="lg">
            <div className={s.nativePlaceholderIcon}>
              <ExternalLink size={24} />
            </div>
            <h3 className={s.nativePlaceholderTitle}>831 内置浏览器已在独立窗口运行</h3>
            <p className={s.nativePlaceholderDesc}>
              登录态、网页进度与扩展插件持续保持，可随时停靠回当前全屏工作台。
            </p>
            <div className={s.nativePlaceholderBtns}>
              <Button variant="primary" icon={<Layers size={14} />} onClick={handleReDock}>
                停靠回当前页面
              </Button>
              <Button icon={<Maximize2 size={14} />} onClick={handlePopoutWindow}>
                置顶独立窗口
              </Button>
            </div>
          </Card>
        </div>
      ) : blocked ? (
        <div className={s.nativeOverlayStateWrap}>
          <Card className={s.nativePlaceholderCard} padding="lg">
            <div className={s.nativePlaceholderIcon}>
              <Layers size={24} />
            </div>
            <h3 className={s.nativePlaceholderTitle}>831 视口已临时让位给前景弹窗</h3>
            <p className={s.nativePlaceholderDesc}>
              关闭当前弹层或回到本窗口后，831 内置网页会自动无缝恢复，页面内容不会刷新丢失。
            </p>
          </Card>
        </div>
      ) : caps && !caps.ext831Detected ? (
        <div className={s.nativeOverlayStateWrap}>
          <Card className={s.nativePlaceholderCard} padding="lg">
            <div className={s.nativePlaceholderIcon}>
              <Puzzle size={24} />
            </div>
            <h3 className={s.nativePlaceholderTitle}>未检测到本机 831 扩展包</h3>
            <Alert tone="warning" style={{ textAlign: "left", width: "100%" }}>
              未找到 <code>tools\831-extension\manifest.json</code>。请确认桌面端安装目录完整，或点击右侧「831 工具箱」直接使用网页版助手功能。
            </Alert>
            <div className={s.nativePlaceholderBtns}>
              <Button
                variant="primary"
                icon={<RefreshCw size={14} />}
                loading={detecting}
                onClick={() => void refreshCapabilities(false)}
              >
                重新检测
              </Button>
              {onOpenToolbox && (
                <Button variant="secondary" icon={<Puzzle size={14} />} onClick={onOpenToolbox}>
                  打开 831 工具箱
                </Button>
              )}
            </div>
          </Card>
        </div>
      ) : (
        <div className={s.nativeOverlayStateWrap}>
          <div className={s.nativeHostingHint}>
            <CheckCircle2 size={16} />
            <span>
              正在全屏承载 831 官网（{isW2 ? "w2.831xz.com" : "www.831xz.com"}）
              {overlayState?.extDetected ? " · 扩展已就绪" : ""}
            </span>
          </div>
        </div>
      )}
    </div>
  );
}
