import { useCallback, useEffect, useRef, useState } from "react";
import {
  CheckCircle2,
  ExternalLink,
  FolderOpen,
  Layers,
  Lock,
  Maximize2,
  Monitor,
  PlugZap,
  RefreshCw,
  Sparkles,
  Users,
} from "lucide-react";
import { api } from "@/core/api";
import { fmtPoints } from "@/core/format";
import { navigate } from "@/core/router";
import { useSession } from "@/core/session";
import {
  getCachedNativeCapabilities,
  getNativeCapabilities,
  hideEmbeddedOverlays,
  isInDesktopShell,
  measureElementBounds,
  onNativeCapabilities,
  onNativeOverlayState,
  openRealYingce,
  pickRuntimeFolder,
  updateOverlayBounds,
  type NativeCapabilities,
  type NativeOverlayState,
} from "@/core/desktop";
import { useUi } from "@/core/ui-store";
import { useIsActiveWindow, useWindowCtx, useWindows } from "@/core/window";
import { Alert, Badge, Button, Card, hasOpenLayer, toast } from "@/ui";
import s from "./canvas.module.css";

interface YingceNativePanelProps {
  /** 当外部弹窗（如房间管理/渠道配置等）打开时，临时隐藏原生覆盖层以防遮挡 */
  suppressed?: boolean;
  onSwitchMode?: (mode: "collab" | "deploy") => void;
}

export function YingceNativePanel({ suppressed = false, onSwitchMode }: YingceNativePanelProps) {
  const inShell = isInDesktopShell();
  const isActiveWindow = useIsActiveWindow();
  const winCtx = useWindowCtx();
  const winState = useWindows((st) => (winCtx ? st.wins.find((w) => w.id === winCtx.id) || null : null));

  // 监测全局遮挡弹窗（登录框、授权框、收银台、命令面板、聊天抽屉、通知中心、信息弹层）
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

  const [caps, setCaps] = useState<NativeCapabilities | null>(() => getCachedNativeCapabilities());
  const [overlayState, setOverlayState] = useState<NativeOverlayState | null>(null);
  const [detecting, setDetecting] = useState(false);
  const [picking, setPicking] = useState(false);
  const [poppedOut, setPoppedOut] = useState(false);
  const [layerOpen, setLayerOpen] = useState(false);

  // 轻量轮询 UI Portal 弹层栈（Dialog / Confirm / Popover / Menu）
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
    async (opts: { silent?: boolean; reDock?: boolean } = {}) => {
      if (!inShell) return null;
      setDetecting(true);
      try {
        const res = await getNativeCapabilities();
        if (res) setCaps(res);
        if (opts.reDock && stageRef.current && !poppedOut && !blocked) {
          lastRectKeyRef.current = "";
          openRealYingce("dock", stageRef.current);
          mountedDockRef.current = true;
        }
        if (!opts.silent) {
          if (res?.yingceDetected) {
            toast.success("已检测到本机影策个人版运行目录");
          } else {
            toast.info("尚未检测到本机影策目录，可点击「选择本地影策目录」一键挂载");
          }
        }
        return res;
      } finally {
        setDetecting(false);
      }
    },
    [inShell, poppedOut, blocked]
  );

  // 初始化能力探测与桌面壳事件订阅
  useEffect(() => {
    if (!inShell) return;
    void refreshCapabilities({ silent: true });
    const unsubCaps = onNativeCapabilities((next) => setCaps(next));
    const unsubOverlay = onNativeOverlayState((st) => {
      if (st.target === "yingce") {
        setOverlayState(st);
        if (st.mode === "window" && st.visible) {
          setPoppedOut(true);
          mountedDockRef.current = false;
        } else if (st.mode === "dock" && st.visible) {
          setPoppedOut(false);
          mountedDockRef.current = true;
        } else if (st.mode === "window" && !st.visible) {
          setPoppedOut(false);
          mountedDockRef.current = false;
        } else if (!st.visible) {
          mountedDockRef.current = false;
        }
      } else if (st.target === "all" && !st.visible) {
        mountedDockRef.current = false;
      }
    });
    return () => {
      unsubCaps();
      unsubOverlay();
    };
  }, [inShell, refreshCapabilities]);

  // 停靠挂载、ResizeObserver 与拖动坐标实时追踪、隐藏清理
  useEffect(() => {
    if (!inShell) return;
    const el = stageRef.current;

    if (!shouldDock || !el) {
      if (mountedDockRef.current) {
        hideEmbeddedOverlays("yingce");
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
      // 全铺保活隐藏 (display: none) 时宽高退化为 0，必须主动隐藏原生覆层防止前景幽灵覆屏
      if (b.width < 40 || b.height < 40) {
        if (mountedDockRef.current) {
          hideEmbeddedOverlays("yingce");
          mountedDockRef.current = false;
          lastRectKeyRef.current = "";
        }
        return;
      }
      const key = `${b.x},${b.y},${b.width},${b.height}`;
      if (!forceOpen && key === lastRectKeyRef.current) return;
      lastRectKeyRef.current = key;
      if (forceOpen || !mountedDockRef.current) {
        openRealYingce("dock", stageRef.current);
        mountedDockRef.current = true;
      } else {
        updateOverlayBounds("yingce", stageRef.current);
      }
    };

    const scheduleSync = () => {
      if (debounceTimer !== null) window.clearTimeout(debounceTimer);
      debounceTimer = window.setTimeout(() => {
        debounceTimer = null;
        syncBounds(false);
      }, 32);
    };

    // 初次挂载等待一帧布局稳定后再对齐物理像素矩形
    const initTimer = window.setTimeout(() => syncBounds(true), 40);

    const ro = new ResizeObserver(() => scheduleSync());
    ro.observe(el);
    if (document.documentElement) ro.observe(document.documentElement);

    const onWinChange = () => scheduleSync();
    window.addEventListener("resize", onWinChange);
    window.addEventListener("scroll", onWinChange, true);

    // 拖动浮动窗口时 WindowFrame 直接改 DOM transform，用轻量 rAF 比对确保实时紧贴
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
  }, [inShell, shouldDock, winState?.x, winState?.y, winState?.w, winState?.h, winState?.mode]);

  // 组件卸载时精准隐藏影策停靠层，不误杀其他原生嵌入宿主
  useEffect(() => {
    return () => {
      if (isInDesktopShell()) {
        hideEmbeddedOverlays("yingce");
      }
    };
  }, []);

  const handlePopoutWindow = () => {
    if (!inShell) {
      toast.info("当前为浏览器预览模式，请在花花桌面端打开原版影策个人版独立大窗。");
      return;
    }
    setPoppedOut(true);
    mountedDockRef.current = false;
    openRealYingce("window");
  };

  const handleReDock = () => {
    if (!inShell) return;
    setPoppedOut(false);
    lastRectKeyRef.current = "";
    window.setTimeout(() => {
      if (stageRef.current) {
        openRealYingce("dock", stageRef.current);
        mountedDockRef.current = true;
      }
    }, 30);
  };

  const handlePickFolder = async () => {
    if (!inShell) {
      toast.info("浏览器模式无法弹出系统目录选择框，请在花花桌面端选择本地影策目录。");
      return;
    }
    setPicking(true);
    // 打开系统原生文件夹选择框前精准收起影策覆盖层，避免窗口层级互相遮挡
    if (mountedDockRef.current) {
      hideEmbeddedOverlays("yingce");
      mountedDockRef.current = false;
    }
    try {
      const res = await pickRuntimeFolder("yingce");
      if (res.cancelled) {
        if (!poppedOut && !blocked && stageRef.current) {
          openRealYingce("dock", stageRef.current);
          mountedDockRef.current = true;
        }
        return;
      }
      if (!res.ok) {
        toast.error(res.error || "影策目录校验未通过，请选择包含 runtime\\node\\node.exe 的目录");
        return;
      }
      if (res.path) {
        // 同步持久化到后端 runtimehub，保持桌面壳与运行库中心完全一致
        api
          .post("/api/v1/runtimes/link", { component: "yingce", path: res.path }, { skipAuthPrompt: true, skipLicensePrompt: true })
          .catch(() => null);
      }
      toast.success(`已挂载影策个人版目录：${res.path || ""}`);
      setPoppedOut(false);
      await refreshCapabilities({ silent: true, reDock: true });
    } finally {
      setPicking(false);
    }
  };

  const handleRedetect = async () => {
    if (!inShell) {
      toast.info("当前为浏览器模式，未连接桌面壳宿主。");
      return;
    }
    api.post("/api/v1/runtimes/rescan", {}, { skipAuthPrompt: true, skipLicensePrompt: true }).catch(() => null);
    await refreshCapabilities({ silent: false, reDock: !poppedOut });
  };

  const membership = useSession((st) => st.membership);
  const scale = membership?.scale || 1000000;
  const personalPts = fmtPoints(
    (membership?.user?.subAvailableMicros || 0) + (membership?.user?.topupAvailableMicros || 0),
    scale
  );
  const activeTeam = membership?.activeTeam || null;
  const yingceReady = Boolean(caps?.yingceDetected || overlayState?.detected);
  const yingcePath = caps?.yingcePath || overlayState?.path || "";

  return (
    <div className={s.nativeWrap}>
      <div className={s.nativeBar} style={{ padding: "5px 12px" }}>
        <div className={s.nativeBarLeft}>
          <span className={s.nativeTitle}>
            <Sparkles size={14} />
            影策无限画布 v1.3.23
          </span>
          {!inShell ? (
            <Badge tone="warning" dot>
              浏览器模式
            </Badge>
          ) : yingceReady ? (
            <Badge tone="success" dot>
              {poppedOut ? "独立大窗" : "原生直出"}
            </Badge>
          ) : (
            <Badge tone="warning" dot>
              未关联目录
            </Badge>
          )}
          <Badge tone="info" icon={<Lock size={11} />}>
            官方API接管
          </Badge>
          {activeTeam ? (
            <Badge tone="accent" icon={<Users size={11} />}>
              小组池 {activeTeam.name}：{fmtPoints(activeTeam.poolAvailableMicros, scale)} 分
            </Badge>
          ) : (
            <Badge tone="neutral">个人可用：{personalPts} 分</Badge>
          )}
          {yingcePath && (
            <span className={s.nativePath} title={yingcePath}>
              {yingcePath}
            </span>
          )}
        </div>

        <div className={s.nativeBarActions}>
          <Button
            size="sm"
            variant="soft"
            icon={<Users size={13} />}
            onClick={() => navigate("membership-center", { sub: { tab: "team" } })}
          >
            小组与额度
          </Button>
          {inShell && poppedOut ? (
            <Button size="sm" variant="primary" icon={<Layers size={13} />} onClick={handleReDock}>
              停靠回工作台
            </Button>
          ) : (
            <Button size="sm" variant="primary" icon={<Maximize2 size={13} />} onClick={handlePopoutWindow}>
              独立大窗
            </Button>
          )}
          <Button size="sm" icon={<FolderOpen size={13} />} loading={picking} onClick={handlePickFolder}>
            选择目录
          </Button>
          <Button size="sm" variant="ghost" icon={<RefreshCw size={13} />} loading={detecting} onClick={handleRedetect}>
            重新检测
          </Button>
        </div>
      </div>

      {/* 原生 WebView2 停靠目标容器：测量此元素矩形以物理像素对齐 */}
      <div ref={stageRef} className={s.nativeStage}>
        {!inShell ? (
          <Card className={s.nativePlaceholderCard} padding="lg">
            <div className={s.nativePlaceholderIcon}>
              <Monitor size={28} />
            </div>
            <h3 className={s.nativePlaceholderTitle}>原版影策个人版画布需在桌面端嵌入运行</h3>
            <p className={s.nativePlaceholderDesc}>
              当前页面运行于普通浏览器中，无法直接拉起本机 <code>canvas-backend</code> 与原版影策 WebView2
              宿主窗口。请启动 <strong>HuahuaToolbox.exe</strong> 桌面端以开箱体验完整原版影策无限画布；在浏览器中您也可以直接使用云端多人协作画布与
              AI 接口文档热部署。
            </p>
            <div className={s.nativePlaceholderBtns}>
              {onSwitchMode && (
                <>
                  <Button variant="primary" icon={<Layers size={14} />} onClick={() => onSwitchMode("collab")}>
                    切换到云端多人协作画布
                  </Button>
                  <Button icon={<PlugZap size={14} />} onClick={() => onSwitchMode("deploy")}>
                    AI 读接口文档一键部署
                  </Button>
                </>
              )}
            </div>
          </Card>
        ) : poppedOut ? (
          <Card className={s.nativePlaceholderCard} padding="lg">
            <div className={s.nativePlaceholderIcon}>
              <ExternalLink size={26} />
            </div>
            <h3 className={s.nativePlaceholderTitle}>原版影策个人版已在独立大窗中运行</h3>
            <p className={s.nativePlaceholderDesc}>
              您的影策画布后端进程保持常驻，不会因为切换窗体而丢失进度。您可以随时点击下方按钮将画布重新停靠回工作台区域。
            </p>
            <div className={s.nativePlaceholderBtns}>
              <Button variant="primary" icon={<Layers size={14} />} onClick={handleReDock}>
                停靠回工作台画布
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
            <h3 className={s.nativePlaceholderTitle}>原版影策画布已临时让位给前景弹窗或其它窗口</h3>
            <p className={s.nativePlaceholderDesc}>
              关闭当前弹层或重新点击本窗口后，原版影策无限画布会自动无缝恢复停靠，创作状态与后端进程保持热运行。
            </p>
          </Card>
        ) : !yingceReady ? (
          <Card className={s.nativePlaceholderCard} padding="lg">
            <div className={s.nativePlaceholderIcon}>
              <FolderOpen size={26} />
            </div>
            <h3 className={s.nativePlaceholderTitle}>尚未检测到本机影策个人版目录</h3>
            <p className={s.nativePlaceholderDesc}>
              支持免重装直接挂载电脑上已有的影策个人版目录（包含 <code>runtime\node\node.exe</code> 与{" "}
              <code>runtime\canvas-backend.exe</code> 或 <code>web\dist\index.html</code>），一次挂载永久生效并立即嵌入启动。
            </p>
            {caps && !caps.yingceHostDetected && (
              <Alert tone="warning" title="提示：未检测到宿主引导脚本" style={{ textAlign: "left", width: "100%" }}>
                桌面端程序目录缺少 <code>tools\yingce-host\host-v3.cjs</code>，请确认桌面端安装完整。
              </Alert>
            )}
            <div className={s.nativePlaceholderBtns}>
              <Button variant="primary" icon={<FolderOpen size={14} />} loading={picking} onClick={handlePickFolder}>
                选择本地影策目录并启动
              </Button>
              <Button icon={<RefreshCw size={14} />} loading={detecting} onClick={handleRedetect}>
                重新扫描检测
              </Button>
            </div>
          </Card>
        ) : (
          <div className={s.nativeHostingHint}>
            <CheckCircle2 size={18} />
            <span>正在与桌面宿主同步原版影策画布视口…</span>
          </div>
        )}
      </div>
    </div>
  );
}
