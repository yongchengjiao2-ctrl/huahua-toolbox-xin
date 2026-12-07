import { useCallback, useEffect, useMemo, useRef, useState, type PointerEvent } from "react";
import {
  Cpu,
  Download,
  Eraser,
  ExternalLink,
  Film,
  FolderOpen,
  Layers,
  RefreshCw,
  Sparkles,
  Upload,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import {
  hideEmbeddedOverlays,
  isInDesktopShell,
  measureElementBounds,
  onNativeOverlayState,
  openInExplorer,
  postDesktopShellMessage,
} from "@/core/desktop";
import {
  Alert,
  Badge,
  Button,
  Card,
  Field,
  Page,
  PageHeader,
  Panel,
  PathPicker,
  Select,
  Tag,
  toast,
  useFilePicker,
} from "@/ui";
import { RunBar, Workbench, useGeneration, useSessionState } from "./shared";
import s from "./create.module.css";

interface SandboxFile {
  name: string;
  displayPath: string;
  kind: string;
  streamUrl: string;
}

interface CropBox {
  x: number;
  y: number;
  width: number;
  height: number;
}

interface VSRProbeResult {
  available: boolean;
  localMode: boolean;
  launcherPath: string;
  launcherSizeMb: number;
  componentDir: string;
  workingExePath: string;
  configPath: string;
  readyMarker: boolean;
  components: {
    pytorchCuda: boolean;
    paddleOcr: boolean;
    sttn: boolean;
    proPainter: boolean;
    lama: boolean;
    modelFilesCount: number;
  };
  ffmpegAvailable: boolean;
  ffmpegPath: string;
  billingNotice: string;
  downloadHint: string;
}

interface SubtitleRemovalResult {
  inputDisplayPath: string;
  outputDisplayPath: string;
  outputStreamUrl: string;
  delogoFilter: string;
  frameWidth: number;
  frameHeight: number;
  chargedPoints?: number;
  billingMode?: string;
  engineNotice?: string;
}

function clampBox(next: CropBox): CropBox {
  const x = Math.max(1, Math.min(90, Math.round(next.x)));
  const y = Math.max(1, Math.min(92, Math.round(next.y)));
  const width = Math.max(5, Math.min(96, Math.min(98 - x, Math.round(next.width))));
  const height = Math.max(4, Math.min(45, Math.min(98 - y, Math.round(next.height))));
  return { x, y, width, height };
}

const BOX_PRESETS: Array<{ label: string; box: CropBox }> = [
  { label: "底部双行字幕", box: { x: 10, y: 76, width: 80, height: 14 } },
  { label: "底部单行字幕", box: { x: 12, y: 82, width: 76, height: 9 } },
  { label: "顶部水印 / 标题", box: { x: 10, y: 5, width: 80, height: 11 } },
];

export default function SubtitleRemoval({ tool }: ToolPageProps) {
  const inShell = isInDesktopShell();
  const [vsrProbe, setVsrProbe] = useState<VSRProbeResult | null>(null);
  const [probingVsr, setProbingVsr] = useState(true);
  const [vsrMountPath, setVsrMountPath] = useSessionState<string>("sub:vsrMount", "");
  const [vsrDocked, setVsrDocked] = useState(false);
  const [launchingVsr, setLaunchingVsr] = useState(false);

  const [videos, setVideos] = useState<SandboxFile[]>([]);
  const [uploadingVideo, setUploadingVideo] = useState(false);
  const [selectedVideo, setSelectedVideo] = useSessionState<string>("sub:video", "");
  const [outputDir, setOutputDir] = useSessionState<string>("sub:outDir", "");
  const [box, setBox] = useSessionState<CropBox>("sub:box", { x: 10, y: 76, width: 80, height: 14 });

  const gen = useGeneration<SubtitleRemovalResult>("sub");

  const dockStageRef = useRef<HTMLDivElement | null>(null);
  const stageRef = useRef<HTMLDivElement | null>(null);
  const previewVideoRef = useRef<HTMLVideoElement | null>(null);
  const resultVideoRef = useRef<HTMLVideoElement | null>(null);
  const dragRef = useRef<{ mode: "move" | "resize"; startX: number; startY: number; orig: CropBox } | null>(null);

  const probeVSR = useCallback(async () => {
    setProbingVsr(true);
    try {
      const res = await api.get<VSRProbeResult>("/api/v1/creation/vsr/probe", {
        skipAuthPrompt: true,
        skipLicensePrompt: true,
      });
      setVsrProbe(res);
    } catch {
      setVsrProbe(null);
    } finally {
      setProbingVsr(false);
    }
  }, []);

  const loadFiles = useCallback(async () => {
    try {
      const res = await api.get<{ files: SandboxFile[] }>("/api/v1/sandbox/files");
      const vids = (res.files || []).filter((f) => f.kind === "video");
      setVideos(vids);
      setSelectedVideo((prev) => (prev ? prev : vids[0]?.displayPath || ""));
    } catch {
      /* ignore */
    }
  }, [setSelectedVideo]);

  useEffect(() => {
    void probeVSR();
    void loadFiles();
  }, [probeVSR, loadFiles]);

  // Listen for native VSR host overlay state & clean up docked overlay on unmount
  useEffect(() => {
    if (!inShell) return;
    const unsub = onNativeOverlayState((st) => {
      if (st.target === "vsr") {
        setVsrDocked(Boolean(st.visible && st.mode === "dock"));
      }
    });
    return () => {
      unsub();
      postDesktopShellMessage({ type: "hide_embedded_overlays", action: "hide_embedded_overlays", target: "vsr" });
    };
  }, [inShell]);

  // Keep docked VSR bounds synced while docked
  useEffect(() => {
    if (!inShell || !vsrDocked || !dockStageRef.current) return;
    const el = dockStageRef.current;
    const sync = () => {
      const bounds = measureElementBounds(el);
      if (bounds.width > 40 && bounds.height > 40) {
        postDesktopShellMessage({
          type: "update_overlay_bounds",
          action: "update_overlay_bounds",
          target: "vsr",
          bounds,
        });
      }
    };
    const ro = new ResizeObserver(sync);
    ro.observe(el);
    window.addEventListener("scroll", sync, true);
    return () => {
      ro.disconnect();
      window.removeEventListener("scroll", sync, true);
    };
  }, [inShell, vsrDocked]);

  useEffect(() => {
    return () => {
      [previewVideoRef.current, resultVideoRef.current].forEach((v) => {
        if (!v) return;
        v.pause();
        v.removeAttribute("src");
        v.load();
      });
    };
  }, []);

  const handleOpenVsr = async (mode: "dock" | "window") => {
    if (inShell) {
      const bounds = mode === "dock" && dockStageRef.current ? measureElementBounds(dockStageRef.current) : null;
      postDesktopShellMessage({
        type: "open_vsr_host",
        action: "open_vsr_host",
        mode,
        bounds,
      });
      if (mode === "dock") setVsrDocked(true);
      toast.success(mode === "dock" ? "正在停靠嵌入本机 VSR AI 去字幕工作区…" : "正在独立大窗拉起本机 VSR AI 去字幕引擎…");
      return;
    }

    setLaunchingVsr(true);
    try {
      const res = await api.post<{ launched?: boolean; exePath?: string }>("/api/v1/creation/vsr/launch", {});
      if (res.launched) {
        toast.success(`已拉起本机 VSR AI 去字幕引擎（0 积分离线算力）`);
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setLaunchingVsr(false);
    }
  };

  const handleLinkVsrDir = async () => {
    if (!vsrMountPath.trim()) {
      toast.warning("请先通过路径选择器选择 VSR 组件目录或 vsr-embedded.exe");
      return;
    }
    try {
      const next = await api.post<VSRProbeResult>("/api/v1/creation/vsr/link", { path: vsrMountPath.trim() });
      setVsrProbe(next);
      toast.success(next.available ? "已成功挂载本机 VSR 组件路径！" : "路径已保存，请确认目录内包含 vsr-embedded.exe");
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const [pickUploadVideo, uploadInputNode] = useFilePicker(
    async (files) => {
      const f = files[0];
      if (!f) return;
      setUploadingVideo(true);
      try {
        const fd = new FormData();
        fd.append("subdir", "media");
        fd.append("file", f, f.name);
        const res = await api<{ displayPath?: string }>("/api/v1/editing/sandbox/upload", {
          method: "POST",
          body: fd,
        });
        if (res?.displayPath) {
          setSelectedVideo(res.displayPath);
          toast.success(`已上传视频：${f.name}`);
        }
        await loadFiles();
      } catch (e) {
        toast.error(errMsg(e));
      } finally {
        setUploadingVideo(false);
      }
    },
    { accept: ".mp4,.mov,.mkv,.avi,.webm,.m4v", multiple: false }
  );

  const updateBoxKey = (key: keyof CropBox, val: number) => {
    setBox((prev) => clampBox({ ...prev, [key]: val }));
  };

  const onBoxPointerDown = (mode: "move" | "resize") => (e: PointerEvent<HTMLDivElement>) => {
    e.stopPropagation();
    e.currentTarget.setPointerCapture(e.pointerId);
    dragRef.current = { mode, startX: e.clientX, startY: e.clientY, orig: { ...box } };
  };

  const onBoxPointerMove = (e: PointerEvent<HTMLDivElement>) => {
    const d = dragRef.current;
    const stage = stageRef.current;
    if (!d || !stage) return;
    const rect = stage.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) return;
    const dxPct = ((e.clientX - d.startX) / rect.width) * 100;
    const dyPct = ((e.clientY - d.startY) / rect.height) * 100;
    if (d.mode === "move") {
      setBox(clampBox({ ...d.orig, x: d.orig.x + dxPct, y: d.orig.y + dyPct }));
    } else {
      setBox(clampBox({ ...d.orig, width: d.orig.width + dxPct, height: d.orig.height + dyPct }));
    }
  };

  const onBoxPointerUp = () => {
    dragRef.current = null;
  };

  const handleRunFreeDelogo = async () => {
    if (!selectedVideo.trim()) {
      toast.warning("请先选择或上传源视频文件");
      return;
    }
    const res = await gen.run(() =>
      api.post<SubtitleRemovalResult>("/api/v1/creation/subtitle-removal", {
        inputVideoPath: selectedVideo.trim(),
        outputDir: outputDir.trim() || undefined,
        unit: "percent",
        x: box.x,
        y: box.y,
        width: box.width,
        height: box.height,
      })
    );
    if (res) {
      toast.success("本地免费 FFmpeg delogo 区域擦除完成（0 积分）");
    }
  };

  const activeVid = useMemo(() => videos.find((v) => v.displayPath === selectedVideo) || null, [videos, selectedVideo]);
  const r = gen.result;

  return (
    <Page width="full" className={s.cq}>
      {uploadInputNode}
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="直连本机 74.4MB VSR 离线 AI 深度去字幕/去水印引擎（PyTorch CUDA + PaddleOCR PP-OCRv5 + STTN/ProPainter/LaMa），并提供零扣费本地 FFmpeg delogo 快捷兜底"
        badge={<Badge tone="success">本地算力 · 0 积分免费</Badge>}
        actions={
          <>
            <Button variant="primary" icon={<Sparkles size={14} />} loading={launchingVsr} onClick={() => void handleOpenVsr("window")}>
              独立启动 VSR AI 去字幕
            </Button>
            {inShell && (
              <Button icon={<Layers size={14} />} onClick={() => void handleOpenVsr("dock")}>
                {vsrDocked ? "刷新停靠嵌入" : "停靠嵌入工作区"}
              </Button>
            )}
            <Button icon={<RefreshCw size={14} />} loading={probingVsr} onClick={() => void probeVSR()}>
              重新检测环境
            </Button>
          </>
        }
      />

      <div className="hh-col hh-gap-4">
        {/* 真 VSR 本地离线 AI 引擎状态卡片 */}
        <Card variant="accent" padding="default">
          <div className="hh-col hh-gap-3">
            <div className="hh-between hh-row-wrap hh-gap-3">
              <div className="hh-col hh-gap-1" style={{ flex: "1 1 360px", minWidth: 0 }}>
                <div className="hh-row-wrap hh-gap-2">
                  <strong style={{ fontSize: "var(--fs-14)", display: "inline-flex", alignItems: "center", gap: 6 }}>
                    <Cpu size={16} style={{ color: "var(--accent-text)" }} />
                    VSR 真实 AI 视频去字幕 / 去水印引擎（vsr-embedded.exe）
                  </strong>
                  <Badge tone={vsrProbe?.available ? "success" : "warning"} dot>
                    {probingVsr ? "正在探测…" : vsrProbe?.available ? "本机已就绪 · 0 积分" : "未检测到 VSR 组件"}
                  </Badge>
                </div>

                <div className={s.chips} style={{ marginTop: 4 }}>
                  <Badge tone={vsrProbe?.launcherPath ? "success" : "neutral"}>
                    启动器 {vsrProbe?.launcherPath ? `(${vsrProbe.launcherSizeMb} MB)` : "未发现"}
                  </Badge>
                  <Badge tone={vsrProbe?.components?.pytorchCuda ? "success" : "neutral"}>PyTorch CUDA</Badge>
                  <Badge tone={vsrProbe?.components?.paddleOcr ? "success" : "neutral"}>PaddleOCR PP-OCRv5</Badge>
                  <Badge tone={vsrProbe?.components?.sttn ? "success" : "neutral"}>STTN</Badge>
                  <Badge tone={vsrProbe?.components?.proPainter ? "success" : "neutral"}>ProPainter</Badge>
                  <Badge tone={vsrProbe?.components?.lama ? "success" : "neutral"}>LaMa</Badge>
                  {vsrProbe?.components?.modelFilesCount ? (
                    <Badge tone="info">权重文件 {vsrProbe.components.modelFilesCount} 项</Badge>
                  ) : null}
                </div>

                {vsrProbe?.workingExePath && (
                  <div className="hh-xs hh-subtle hh-mono hh-ellipsis" title={vsrProbe.workingExePath}>
                    引擎路径：{vsrProbe.workingExePath}
                  </div>
                )}
                {vsrProbe?.componentDir && (
                  <div className="hh-xs hh-subtle hh-mono hh-ellipsis" title={vsrProbe.componentDir}>
                    模型目录：{vsrProbe.componentDir}
                  </div>
                )}
              </div>

              <div className="hh-row-wrap hh-gap-2">
                {vsrProbe?.available && (
                  <Button variant="primary" size="sm" icon={<ExternalLink size={14} />} loading={launchingVsr} onClick={() => void handleOpenVsr("window")}>
                    启动 VSR 引擎
                  </Button>
                )}
                {inShell && vsrDocked && (
                  <Button
                    size="sm"
                    variant="ghost"
                    onClick={() => {
                      hideEmbeddedOverlays("all");
                      setVsrDocked(false);
                    }}
                  >
                    收起停靠窗口
                  </Button>
                )}
              </div>
            </div>

            {!vsrProbe?.available && !probingVsr && (
              <Alert tone="warning" title="未检测到 VSR 组件包（vsr-embedded.exe / vsr-20261013）">
                {vsrProbe?.downloadHint || "请选择本机已有 VSR 组件目录挂载，或使用下方免费的 FFmpeg delogo 快速区域擦除。"}
              </Alert>
            )}

            <div className="hh-row hh-gap-2" style={{ alignItems: "flex-end" }}>
              <div style={{ flex: 1, minWidth: 0 }}>
                <Field label="手动挂载本机 VSR 组件目录 / vsr-embedded.exe">
                  <PathPicker
                    mode="file-or-folder"
                    value={vsrMountPath}
                    onChange={setVsrMountPath}
                    filters={[{ name: "VSR 启动器", extensions: ["exe"] }]}
                    title="选择 VSR 组件目录或 vsr-embedded.exe"
                    placeholder="选择包含 vsr-embedded.exe 或 vsr-20261013 的本地路径…"
                  />
                </Field>
              </div>
              <Button icon={<FolderOpen size={14} />} onClick={() => void handleLinkVsrDir()}>
                保存并挂载
              </Button>
            </div>
          </div>
        </Card>

        {inShell && vsrDocked && (
          <div ref={dockStageRef} className={s.nativeDockStage}>
            <strong>VSR AI 去字幕原生窗口停靠区</strong>
            <span className="hh-xs hh-muted">原生 Win32 嵌入窗口将自动覆盖停靠在此区域，切换页面时自动隐藏。</span>
          </div>
        )}

        {/* 本地免费 FFmpeg delogo 快捷擦除兜底（严格零扣费！） */}
        <Workbench
          input={
            <Panel
              title="本地免费 FFmpeg delogo 快捷框选（0 积分兜底）"
              subtitle="无需 AI 模型即可快速模糊/擦除固定位置角标或水印，绝不扣除任何云端积分"
            >
              <div ref={stageRef} className={s.cropStage}>
                {activeVid ? (
                  <video
                    ref={previewVideoRef}
                    src={authMediaUrl(activeVid.streamUrl)}
                    muted
                    loop
                    autoPlay
                    playsInline
                    className={s.cropVideo}
                  />
                ) : (
                  <div className={s.cropEmpty}>
                    <Film size={28} />
                    <span>选择本地视频文件或沙箱测试视频后可拖拽定位擦除区域</span>
                  </div>
                )}
                <div
                  className={s.cropBox}
                  style={{
                    left: `${box.x}%`,
                    top: `${box.y}%`,
                    width: `${box.width}%`,
                    height: `${box.height}%`,
                  }}
                  onPointerDown={onBoxPointerDown("move")}
                  onPointerMove={onBoxPointerMove}
                  onPointerUp={onBoxPointerUp}
                  onPointerCancel={onBoxPointerUp}
                >
                  <span className={s.cropLabel}>delogo 免费擦除框</span>
                  <div
                    className={s.cropHandle}
                    onPointerDown={onBoxPointerDown("resize")}
                    onPointerMove={onBoxPointerMove}
                    onPointerUp={onBoxPointerUp}
                    onPointerCancel={onBoxPointerUp}
                  />
                </div>
              </div>
              <div className="hh-xs hh-subtle" style={{ textAlign: "center", marginTop: 8 }}>
                坐标：X {box.x}% · Y {box.y}% · 宽 {box.width}% · 高 {box.height}%
              </div>
            </Panel>
          }
          output={
            <div className={s.benchOutput}>
              <Panel
                title="FFmpeg 免费区域擦除参数"
                icon={<Eraser />}
                actions={
                  <Button size="sm" variant="soft" icon={<Upload size={13} />} loading={uploadingVideo} onClick={pickUploadVideo}>
                    上传本地视频
                  </Button>
                }
                footer={
                  <RunBar hint={<Badge tone="success">本地 FFmpeg 兜底 · 0 积分免费</Badge>}>
                    <Button variant="primary" icon={<Eraser size={14} />} loading={gen.running} onClick={handleRunFreeDelogo}>
                      执行免费 FFmpeg 区域擦除
                    </Button>
                  </RunBar>
                }
              >
                <div className={s.formCol}>
                  <Field label="源视频文件路径" required hint="桌面端直接用系统资源管理器选择任意本机 MP4/MOV/MKV">
                    <PathPicker
                      mode="file"
                      value={selectedVideo}
                      onChange={setSelectedVideo}
                      filters={[{ name: "视频文件", extensions: ["mp4", "mov", "mkv", "avi", "webm"] }]}
                      title="选择要去字幕/水印的源视频"
                      placeholder="选择本地视频绝对路径，或从下方沙箱列表选取…"
                    />
                  </Field>

                  {videos.length > 0 && (
                    <Field label="或从沙箱测试视频快速选取">
                      <Select
                        value={videos.some((v) => v.displayPath === selectedVideo) ? selectedVideo : ""}
                        onChange={(e) => e.target.value && setSelectedVideo(e.target.value)}
                        placeholder="-- 快捷选用沙箱测试视频 --"
                        options={videos.map((v) => ({ value: v.displayPath, label: v.displayPath }))}
                      />
                    </Field>
                  )}

                  <Field label="输出保存目录（可选，留空保存到源视频同级 subtitle_removed 目录）">
                    <PathPicker
                      mode="folder"
                      value={outputDir}
                      onChange={setOutputDir}
                      title="选择去字幕成片输出目录"
                      placeholder="留空自动输出至源视频旁 subtitle_removed 文件夹"
                    />
                  </Field>

                  <div className={s.chips}>
                    <span className="hh-xs hh-subtle" style={{ alignSelf: "center" }}>
                      快捷框位：
                    </span>
                    {BOX_PRESETS.map((p) => (
                      <Tag key={p.label} onClick={() => setBox(clampBox(p.box))}>
                        {p.label}
                      </Tag>
                    ))}
                  </div>

                  <div className={s.formRow}>
                    <div className={s.rangeField}>
                      <div className={s.rangeHead}>
                        <span>X 起点</span>
                        <span className="hh-mono">{box.x}%</span>
                      </div>
                      <input type="range" min={1} max={90} value={box.x} className={s.rangeInput} onChange={(e) => updateBoxKey("x", Number(e.target.value))} />
                    </div>
                    <div className={s.rangeField}>
                      <div className={s.rangeHead}>
                        <span>Y 起点</span>
                        <span className="hh-mono">{box.y}%</span>
                      </div>
                      <input type="range" min={1} max={92} value={box.y} className={s.rangeInput} onChange={(e) => updateBoxKey("y", Number(e.target.value))} />
                    </div>
                    <div className={s.rangeField}>
                      <div className={s.rangeHead}>
                        <span>宽度</span>
                        <span className="hh-mono">{box.width}%</span>
                      </div>
                      <input type="range" min={5} max={96} value={box.width} className={s.rangeInput} onChange={(e) => updateBoxKey("width", Number(e.target.value))} />
                    </div>
                    <div className={s.rangeField}>
                      <div className={s.rangeHead}>
                        <span>高度</span>
                        <span className="hh-mono">{box.height}%</span>
                      </div>
                      <input type="range" min={4} max={45} value={box.height} className={s.rangeInput} onChange={(e) => updateBoxKey("height", Number(e.target.value))} />
                    </div>
                  </div>
                </div>
              </Panel>

              {r && (
                <Panel
                  title="擦除成片输出（免费 0 积分）"
                  subtitle={<span className={s.code}>{r.outputDisplayPath}</span>}
                  actions={
                    <div className="hh-row hh-gap-2">
                      {inShell && r.outputDisplayPath && (
                        <Button size="sm" icon={<FolderOpen size={13} />} onClick={() => void openInExplorer(r.outputDisplayPath, true)}>
                          定位文件
                        </Button>
                      )}
                      {r.outputStreamUrl && (
                        <a
                          href={authMediaUrl(r.outputStreamUrl)}
                          download={r.outputDisplayPath.split(/[\\/]/).pop() || "subtitle_removed.mp4"}
                          className="hh-btn hh-btn--sm"
                        >
                          <Download size={13} />
                          <span>下载成片</span>
                        </a>
                      )}
                    </div>
                  }
                >
                  <div className={s.formCol}>
                    <div className="hh-row-wrap hh-small hh-muted">
                      <span>滤镜：</span>
                      <span className={s.code}>{r.delogoFilter}</span>
                      <Badge tone="success">本次 0 积分</Badge>
                    </div>
                    {r.outputStreamUrl && (
                      <video
                        ref={resultVideoRef}
                        controls
                        src={authMediaUrl(r.outputStreamUrl)}
                        style={{ width: "100%", maxHeight: 300, borderRadius: "var(--r-sm)", background: "var(--surface-2)" }}
                      />
                    )}
                  </div>
                </Panel>
              )}
            </div>
          }
        />
      </div>
    </Page>
  );
}
