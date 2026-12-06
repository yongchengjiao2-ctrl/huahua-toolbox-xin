import { useCallback, useEffect, useRef, useState } from "react";
import {
  CheckCircle2,
  ExternalLink,
  FolderDown,
  Globe,
  Layers,
  Maximize2,
  Monitor,
  Puzzle,
  RefreshCw,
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
import { useUi } from "@/core/ui-store";
import { useIsActiveWindow, useWindowCtx, useWindows } from "@/core/window";
import { Alert, Badge, Button, Card, hasOpenLayer, toast } from "@/ui";
import s from "./script.module.css";

export const DEFAULT_831_HOME_URL = "https://w2.831xz.com/";
export const FALLBACK_831_HOME_URL = "https://www.831xz.com/";

export interface Browser831NativePanelProps {
  /** 当外层业务弹窗（如网络诊断弹窗）打开时，自动临时收起原生覆盖层 */
  suppressed?: boolean;
  /** 可选初始跳转网址，默认 https://w2.831xz.com/ */
  initialUrl?: string;
  onSwitchToBatch?: () => void;
}

export function Browser831NativePanel({
  suppressed = false,
  initialUrl = DEFAULT_831_HOME_URL,
  onSwitchToBatch,
}: Browser831NativePanelProps) {
  const inShell = isInDesktopShell();
  const isActiveWindow = useIsActiveWindow();
  const winCtx = useWindowCtx();
  const winState = useWindows((st) => (winCtx ? st.wins.find((w) => w.id === winCtx.id) || null : null));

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
  const lastRectKeyRef = useRef<string>("");
  const mountedDockRef = useRef<boolean>(false);

  const [targetUrl, setTargetUrl] = useState<string>(initialUrl || DEFAULT_831_HOME_URL);
  const [caps, setCaps] = useState<NativeCapabilities | null>(() => getCachedNativeCapabilities());
  const [overlayState, setOverlayState] = useState<NativeOverlayState | null>(null);
  const [detecting, setDetecting] = useState(false);
  const [poppedOut, setPoppedOut] = useState(false);
  const [layerOpen, setLayerOpen] = useState(false);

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
            toast.success("已检测到 831 Chrome 扩展插件目录");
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
      }
    });
    return () => {
      unsubCaps();
      unsubOverlay();
    };
  }, [inShell, refreshCapabilities]);

  // 停靠挂载、ResizeObserver 与窗口拖动物理矩形实时同步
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
      // 严格遵循全铺隐藏原则：容器宽高 < 40 时立即主动隐藏 browser831 原生覆盖层，绝不残留浮层！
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
      } else {
        updateOverlayBounds("browser831", stageRef.current);
      }
    };

    const scheduleSync = () => {
      if (debounceTimer !== null) window.clearTimeout(debounceTimer);
      debounceTimer = window.setTimeout(() => {
        debounceTimer = null;
        syncBounds(false);
      }, 32);
    };

    const initTimer = window.setTimeout(() => syncBounds(true), 40);

    const ro = new ResizeObserver(() => scheduleSync());
    ro.observe(el);
    if (document.documentElement) ro.observe(document.documentElement);

    const onWinChange = () => scheduleSync();
    window.addEventListener("resize", onWinChange);
    window.addEventListener("scroll", onWinChange, true);

    let lastTick = 0;
    const trackLoop = (ts: number) => {
      if (disposed) return;
      if (ts - lastTick >= 48) {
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
  }, [inShell, shouldDock, targetUrl, winState?.x, winState?.y, winState?.w, winState?.h, winState?.mode]);

  // 组件卸载时立刻隐藏原生嵌入覆盖层（携带 target: "browser831"）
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

  const handleSwitchLine = (url: string, label: string) => {
    setTargetUrl(url);
    if (!inShell) {
      window.open(url, "_blank", "noopener,noreferrer");
      toast.info(`已在新标签页打开 ${label}`);
      return;
    }
    if (poppedOut) {
      open831Browser("window", url);
    } else if (stageRef.current) {
      lastRectKeyRef.current = "";
      open831Browser("dock", url, stageRef.current);
      mountedDockRef.current = true;
    }
    toast.success(`已切换至 ${label}`);
  };

  const handlePopoutWindow = () => {
    if (!inShell) {
      window.open(targetUrl || DEFAULT_831_HOME_URL, "_blank", "noopener,noreferrer");
      toast.info("当前为浏览器模式，已在新标签页为您打开 831 官网。");
      return;
    }
    setPoppedOut(true);
    mountedDockRef.current = false;
    open831Browser("window", targetUrl);
  };

  const handleReDock = () => {
    if (!inShell) return;
    setPoppedOut(false);
    lastRectKeyRef.current = "";
    window.setTimeout(() => {
      if (stageRef.current) {
        open831Browser("dock", targetUrl, stageRef.current);
        mountedDockRef.current = true;
      }
    }, 30);
  };

  const handleResync = async () => {
    if (!inShell) {
      toast.info("当前为浏览器预览模式，您可以直接点击「打开主站」或切回「一键选集下载」。");
      return;
    }
    await refreshCapabilities(false);
    if (!poppedOut && !blocked && stageRef.current) {
      lastRectKeyRef.current = "";
      open831Browser("dock", targetUrl, stageRef.current);
      mountedDockRef.current = true;
    }
  };

  const extReady = Boolean(caps?.ext831Detected || overlayState?.extDetected);
  const extId = overlayState?.extId || "";
  const isW2Active = !targetUrl.toLowerCase().includes("www.831xz.com");

  return (
    <div className={s.nativeBrowserWrap}>
      <div className={s.nativeBrowserBar}>
        <div className={s.nativeBrowserMeta}>
          <span className={s.nativeBrowserTitle}>
            <Puzzle size={15} />
            831 内置网页与原版扩展插件
          </span>
          {!inShell ? (
            <Badge tone="warning" dot>
              浏览器预览模式
            </Badge>
          ) : poppedOut ? (
            <Badge tone="info" dot>
              独立大窗运行中
            </Badge>
          ) : extReady ? (
            <Badge tone="success" dot>
              扩展已加载{extId ? ` (${extId.slice(0, 8)}…)` : ""}
            </Badge>
          ) : (
            <Badge tone="warning" dot>
              检测扩展目录中
            </Badge>
          )}
        </div>

        <div className={s.nativeBrowserActions}>
          <Button
            size="sm"
            variant={isW2Active ? "primary" : "secondary"}
            icon={<Globe size={14} />}
            onClick={() => handleSwitchLine(DEFAULT_831_HOME_URL, "主站 w2.831xz.com")}
          >
            主站 w2.831xz.com
          </Button>
          <Button
            size="sm"
            variant={!isW2Active ? "primary" : "secondary"}
            icon={<Globe size={14} />}
            onClick={() => handleSwitchLine(FALLBACK_831_HOME_URL, "备用 www.831xz.com")}
          >
            备用 www.831xz.com
          </Button>
          {inShell && poppedOut ? (
            <Button size="sm" variant="secondary" icon={<Layers size={14} />} onClick={handleReDock}>
              停靠回工作台
            </Button>
          ) : inShell ? (
            <Button size="sm" variant="secondary" icon={<Maximize2 size={14} />} onClick={handlePopoutWindow}>
              独立大窗弹出
            </Button>
          ) : null}
          {inShell && (
            <Button
              size="sm"
              variant="ghost"
              icon={<RefreshCw size={14} />}
              loading={detecting}
              onClick={handleResync}
            >
              同步视口
            </Button>
          )}
        </div>
      </div>

      {/* 原生 831 分屏宿主停靠测量区域（稳定高度 min-height: 540px，兼容中屏与全屏无缝同步） */}
      <div ref={stageRef} className={s.nativeBrowserStage}>
        {!inShell ? (
          <Card className={s.nativePlaceholderCard} padding="lg">
            <div className={s.nativePlaceholderIcon}>
              <Monitor size={28} />
            </div>
            <h3 className={s.nativePlaceholderTitle}>选择线路打开 831 官网，或直接用 3 步选集下载</h3>
            <p className={s.nativePlaceholderDesc}>
              在花花桌面端打开本页会自动内嵌 831 网页和右侧原版扩展插件；当前浏览器预览模式下，你可以直接点击下方按钮打开官网登录，或直接使用更简单的 3 步选集下载。
            </p>
            <Alert tone="info" style={{ textAlign: "left", width: "100%" }}>
              打不开 831 网站怎么办？桌面端已内置物理网卡直连桥，可自动绕过本机 Clash / TUN 虚拟网卡直连 <code>w2.831xz.com</code>；浏览器模式下建议将 <code>831xz.com</code> 设为直连，或尝试切换「备用 www.831xz.com」。
            </Alert>
            <div className={s.nativePlaceholderBtns}>
              <Button
                variant="primary"
                icon={<Globe size={14} />}
                onClick={() => handleSwitchLine(DEFAULT_831_HOME_URL, "主站 w2.831xz.com")}
              >
                打开主站 w2.831xz.com
              </Button>
              <Button
                icon={<ExternalLink size={14} />}
                onClick={() => handleSwitchLine(FALLBACK_831_HOME_URL, "备用 www.831xz.com")}
              >
                打开备用 www.831xz.com
              </Button>
              {onSwitchToBatch && (
                <Button variant="secondary" icon={<FolderDown size={14} />} onClick={onSwitchToBatch}>
                  使用下方 3 步选集下载
                </Button>
              )}
            </div>
          </Card>
        ) : poppedOut ? (
          <Card className={s.nativePlaceholderCard} padding="lg">
            <div className={s.nativePlaceholderIcon}>
              <ExternalLink size={26} />
            </div>
            <h3 className={s.nativePlaceholderTitle}>831 内置浏览器与插件已在独立大窗运行</h3>
            <p className={s.nativePlaceholderDesc}>
              登录态、网页进度与右侧 831 扩展插件均在独立大窗中持续保持，您可以随时将分屏窗口停靠回当前工作台区域。
            </p>
            <div className={s.nativePlaceholderBtns}>
              <Button variant="primary" icon={<Layers size={14} />} onClick={handleReDock}>
                停靠回工作台分屏
              </Button>
              <Button icon={<Maximize2 size={14} />} onClick={handlePopoutWindow}>
                置顶独立大窗
              </Button>
            </div>
          </Card>
        ) : blocked ? (
          <Card className={s.nativePlaceholderCard} padding="lg">
            <div className={s.nativePlaceholderIcon}>
              <Layers size={26} />
            </div>
            <h3 className={s.nativePlaceholderTitle}>831 分屏浏览器已临时让位给前景弹窗或其它窗口</h3>
            <p className={s.nativePlaceholderDesc}>
              关闭当前弹层或回到本窗口后，831 内置浏览器与扩展插件会自动无缝恢复显示，登录态与页面内容不会刷新丢失。
            </p>
          </Card>
        ) : caps && !caps.ext831Detected ? (
          <Card className={s.nativePlaceholderCard} padding="lg">
            <div className={s.nativePlaceholderIcon}>
              <Puzzle size={26} />
            </div>
            <h3 className={s.nativePlaceholderTitle}>未检测到本机 831 Chrome 扩展包</h3>
            <Alert tone="warning" style={{ textAlign: "left", width: "100%" }}>
              未找到 <code>tools\831-extension\manifest.json</code>。请确认桌面客户端安装目录完整，然后点击「同步视口」重新检测。
            </Alert>
            <div className={s.nativePlaceholderBtns}>
              <Button variant="primary" icon={<RefreshCw size={14} />} loading={detecting} onClick={handleResync}>
                重新检测并启动
              </Button>
              {onSwitchToBatch && (
                <Button icon={<Layers size={14} />} onClick={onSwitchToBatch}>
                  前往剧集下载与定时续点
                </Button>
              )}
            </div>
          </Card>
        ) : (
          <div className={s.nativeHostingHint}>
            <CheckCircle2 size={18} />
            <span>正在与桌面宿主同步 831 内置浏览器与右侧扩展插件视口…</span>
          </div>
        )}
      </div>
    </div>
  );
}
