import { useCallback, useEffect, useRef, useState } from "react";
import { Download, FolderOpen, RefreshCw, Square, Wand2 } from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg } from "@/core/api";
import { isInDesktopShell, measureElementBounds, onDesktopMessage, postDesktopShellMessage } from "@/core/desktop";
import { useIsActiveWindow } from "@/core/window";
import { Button, EmptyState, Page, PageHeader, Progress, Segmented, Select, hasOpenLayer, toast } from "@/ui";
import { useSessionState } from "./shared";
import v from "./vsr.module.css";

/**
 * 去字幕：只保留 VSR（YaoFANGUK/video-subtitle-remover）。
 * 未安装 → 一键安装；已安装 → 预设（2D/3D × 快速/均衡/精细）+ 内嵌 VSR 原生界面。
 */

type Scene = "2d" | "3d";
type Speed = "fast" | "balanced" | "fine";

interface VsrPreset {
  id: string;
  scene: Scene;
  speed: Speed;
  name: string;
  algorithm: string;
  detect: string;
  vram: string;
}

interface VsrProbe {
  available: boolean;
  componentDir: string;
  version?: string;
}

interface InstallStatus {
  state: "idle" | "resolving" | "downloading" | "extracting" | "done" | "error";
  variant: string;
  version: string;
  bytesDone: number;
  bytesTotal: number;
  progress: number;
  message: string;
}

const FALLBACK_PRESETS: VsrPreset[] = [
  { id: "2d-fast", scene: "2d", speed: "fast", name: "2D 动画 · 快速", algorithm: "LAMA", detect: "轻量 OCR", vram: "≥2GB" },
  { id: "2d-balanced", scene: "2d", speed: "balanced", name: "2D 动画 · 均衡", algorithm: "LAMA", detect: "高精 OCR", vram: "≥4GB" },
  { id: "2d-fine", scene: "2d", speed: "fine", name: "2D 动画 · 精细", algorithm: "LAMA", detect: "高精 OCR", vram: "≥4GB" },
  { id: "3d-fast", scene: "3d", speed: "fast", name: "3D / 真人 · 快速", algorithm: "STTN 智能", detect: "轻量 OCR", vram: "≥2GB" },
  { id: "3d-balanced", scene: "3d", speed: "balanced", name: "3D / 真人 · 均衡", algorithm: "STTN 智能", detect: "高精 OCR", vram: "≥4GB" },
  { id: "3d-fine", scene: "3d", speed: "fine", name: "3D / 真人 · 精细", algorithm: "ProPainter", detect: "高精 OCR", vram: "≥8GB" },
];

const VARIANTS = [
  { value: "auto", label: "自动匹配显卡" },
  { value: "nvidia-cuda-12.8", label: "N 卡 · RTX 50 系" },
  { value: "nvidia-cuda-11.8", label: "N 卡 · 其他型号" },
  { value: "directml", label: "A 卡 / 核显" },
  { value: "cpu", label: "仅 CPU" },
];

const ACTIVE_STATES = new Set(["resolving", "downloading", "extracting"]);

function fmtBytes(n: number): string {
  if (!n || n < 0) return "0 MB";
  if (n >= 1 << 30) return `${(n / (1 << 30)).toFixed(2)} GB`;
  return `${Math.round(n / (1 << 20))} MB`;
}

export default function SubtitleRemoval({ tool }: ToolPageProps) {
  const inShell = isInDesktopShell();
  const isActiveWin = useIsActiveWindow();

  const [scene, setScene] = useSessionState<Scene>("sub:vsrScene", "3d");
  const [speed, setSpeed] = useSessionState<Speed>("sub:vsrSpeed", "balanced");
  const [variant, setVariant] = useSessionState<string>("sub:vsrVariant", "auto");

  const [probe, setProbe] = useState<VsrProbe | null>(null);
  const [presets, setPresets] = useState<VsrPreset[]>(FALLBACK_PRESETS);
  const [currentPreset, setCurrentPreset] = useState("");
  const [install, setInstall] = useState<InstallStatus | null>(null);
  const [applying, setApplying] = useState(false);
  const [uiBlocked, setUiBlocked] = useState(false);
  const dockRef = useRef<HTMLDivElement | null>(null);

  const ready = Boolean(probe?.available);
  const installing = Boolean(install && ACTIVE_STATES.has(install.state));
  const selected = presets.find((p) => p.scene === scene && p.speed === speed) || presets[0];
  const showDock = inShell && ready && !installing;

  const refresh = useCallback(async () => {
    try {
      const [p, ps] = await Promise.all([
        api.get<VsrProbe>("/api/v1/creation/vsr/probe", { skipAuthPrompt: true }),
        api.get<{ presets: VsrPreset[]; current: string }>("/api/v1/creation/vsr/presets", { skipAuthPrompt: true }),
      ]);
      setProbe(p);
      if (ps?.presets?.length) setPresets(ps.presets);
      setCurrentPreset(ps?.current || "");
      if (ps?.current) {
        const cur = (ps.presets || []).find((x) => x.id === ps.current);
        if (cur) {
          setScene(cur.scene);
          setSpeed(cur.speed);
        }
      }
    } catch {
      setProbe({ available: false, componentDir: "" });
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    if (!inShell) return;
    void refresh();
    api
      .get<InstallStatus>("/api/v1/creation/vsr/install/status", { skipAuthPrompt: true })
      .then((st) => setInstall(st))
      .catch(() => {});
  }, [inShell, refresh]);

  // 安装进度轮询
  useEffect(() => {
    if (!installing) return;
    const t = window.setInterval(async () => {
      try {
        const st = await api.get<InstallStatus>("/api/v1/creation/vsr/install/status", { skipAuthPrompt: true });
        setInstall(st);
        if (st.state === "done") {
          toast.success("VSR 已安装");
          void refresh();
        } else if (st.state === "error") {
          toast.error(st.message || "安装失败");
        }
      } catch {
        /* keep polling */
      }
    }, 1000);
    return () => window.clearInterval(t);
  }, [installing, refresh]);

  // 弹窗打开时让出原生窗口
  useEffect(() => {
    if (!showDock) return;
    const t = window.setInterval(() => setUiBlocked(hasOpenLayer()), 220);
    return () => window.clearInterval(t);
  }, [showDock]);

  const dock = useCallback(
    (open: boolean, restart = false) => {
      const el = dockRef.current;
      if (!el) return;
      const bounds = measureElementBounds(el);
      if (bounds.width < 120 || bounds.height < 120) return;
      postDesktopShellMessage(
        open
          ? { type: "open_vsr_host", action: "open_vsr_host", mode: "dock", bounds, restart }
          : { type: "update_overlay_bounds", action: "update_overlay_bounds", target: "vsr", bounds }
      );
    },
    []
  );

  useEffect(() => {
    if (!inShell) return;
    if (!showDock || !isActiveWin || uiBlocked) {
      postDesktopShellMessage({ type: "hide_embedded_overlays", action: "hide_embedded_overlays", target: "vsr" });
      return;
    }
    const t = window.setTimeout(() => dock(true), 60);
    const onResize = () => dock(false);
    window.addEventListener("resize", onResize);
    const ro = typeof ResizeObserver !== "undefined" && dockRef.current ? new ResizeObserver(onResize) : null;
    if (ro && dockRef.current) ro.observe(dockRef.current);
    return () => {
      window.clearTimeout(t);
      window.removeEventListener("resize", onResize);
      ro?.disconnect();
    };
  }, [inShell, showDock, isActiveWin, uiBlocked, dock]);

  useEffect(
    () => () => {
      if (inShell) postDesktopShellMessage({ type: "hide_embedded_overlays", action: "hide_embedded_overlays", target: "vsr" });
    },
    [inShell]
  );

  const startInstall = async () => {
    try {
      const st = await api.post<InstallStatus>("/api/v1/creation/vsr/install", { variant });
      setInstall(st);
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const cancelInstall = async () => {
    try {
      setInstall(await api.post<InstallStatus>("/api/v1/creation/vsr/install", { cancel: true }));
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const applyPreset = async () => {
    if (!selected) return;
    setApplying(true);
    try {
      await api.post("/api/v1/creation/vsr/preset", { presetId: selected.id });
      setCurrentPreset(selected.id);
      dock(true, true);
      toast.success(`已切换：${selected.name}`);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setApplying(false);
    }
  };

  const linkFolder = () => {
    const requestId = `vsr_pick_${Date.now()}`;
    const unsub = onDesktopMessage("runtime_folder_picked", (msg) => {
      if (msg?.requestId && msg.requestId !== requestId) return;
      unsub();
      if (msg?.ok && msg?.path) {
        void refresh();
      } else if (!msg?.cancelled && msg?.error) {
        toast.warning(String(msg.error));
      }
    });
    postDesktopShellMessage({ type: "pick_runtime_folder", action: "pick_runtime_folder", component: "vsr", requestId });
  };

  if (!inShell) {
    return (
      <Page width="full">
        <PageHeader icon={<tool.Icon />} title={tool.name} />
        <EmptyState title="请在花花桌面客户端中使用" icon={<tool.Icon />} />
      </Page>
    );
  }

  return (
    <Page width="full" className={v.page}>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        actions={
          ready ? (
            <>
              <Button size="sm" variant="ghost" icon={<FolderOpen size={13} />} onClick={linkFolder}>
                更换目录
              </Button>
              <Button size="sm" variant="ghost" icon={<RefreshCw size={13} />} onClick={() => dock(true, true)}>
                重启
              </Button>
            </>
          ) : undefined
        }
      />

      {ready && !installing ? (
        <div className={v.bar}>
          <Segmented<Scene>
            value={scene}
            onChange={setScene}
            items={[
              { value: "2d", label: "2D 动画" },
              { value: "3d", label: "3D / 真人" },
            ]}
          />
          <Segmented<Speed>
            value={speed}
            onChange={setSpeed}
            items={[
              { value: "fast", label: "快速" },
              { value: "balanced", label: "均衡" },
              { value: "fine", label: "精细" },
            ]}
          />
          {selected && (
            <div className={v.meta}>
              <span className={v.algo}>{selected.algorithm}</span>
              <span>{selected.detect}</span>
              <span>显存 {selected.vram}</span>
            </div>
          )}
          <div className={v.grow} />
          <Button
            size="sm"
            variant="primary"
            icon={<Wand2 size={13} />}
            loading={applying}
            disabled={!selected || selected.id === currentPreset}
            onClick={() => void applyPreset()}
          >
            {selected && selected.id === currentPreset ? "已应用" : "应用"}
          </Button>
        </div>
      ) : null}

      {showDock ? (
        <div ref={dockRef} className={v.dock}>
          <RefreshCw size={20} className={v.spin} />
        </div>
      ) : (
        <div className={v.center}>
          <div className={v.card}>
            <div className={v.cardIcon}>
              <tool.Icon />
            </div>
            <h2 className={v.cardTitle}>{installing ? "正在安装 VSR" : probe === null ? "检测中…" : "安装 VSR"}</h2>
            {installing && install ? (
              <>
                <Progress value={install.progress} indeterminate={install.state === "resolving"} />
                <div className={v.cardSub}>
                  {install.message}
                  {install.bytesTotal > 0 && ` · ${fmtBytes(install.bytesDone)} / ${fmtBytes(install.bytesTotal)}`}
                </div>
                <Button size="sm" variant="ghost" icon={<Square size={12} />} onClick={() => void cancelInstall()}>
                  取消
                </Button>
              </>
            ) : probe !== null ? (
              <>
                {install?.state === "error" && <div className={v.err}>{install.message}</div>}
                <div className={v.row}>
                  <Select
                    value={variant}
                    onChange={(e) => setVariant(e.target.value)}
                    options={VARIANTS}
                  />
                  <Button variant="primary" icon={<Download size={14} />} onClick={() => void startInstall()}>
                    一键安装
                  </Button>
                </div>
                <Button size="sm" variant="link" onClick={linkFolder}>
                  已有 VSR？选择目录
                </Button>
              </>
            ) : null}
          </div>
        </div>
      )}
    </Page>
  );
}
