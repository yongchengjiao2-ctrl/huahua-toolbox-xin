import { useCallback, useEffect, useMemo, useRef, useState, type DragEvent, type PointerEvent } from "react";
import {
  CheckCircle2,
  Download,
  Eraser,
  Film,
  FolderOpen,
  ListVideo,
  Play,
  Plus,
  Sparkles,
  Trash2,
  Upload,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import { isInDesktopShell, openInExplorer, postDesktopShellMessage } from "@/core/desktop";
import {
  Badge,
  Button,
  EmptyState,
  Field,
  IconButton,
  Page,
  PageHeader,
  Panel,
  PathPicker,
  Progress,
  Segmented,
  Select,
  Tag,
  toast,
  useFilePicker,
} from "@/ui";
import { Workbench, useSessionState } from "./shared";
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

type RepairStrength = "standard" | "fine" | "fast";

interface SubtitleRemovalResult {
  inputDisplayPath: string;
  outputDisplayPath: string;
  outputStreamUrl: string;
  frameWidth: number;
  frameHeight: number;
  chargedPoints?: number;
}

interface QueueVideoItem {
  id: string;
  name: string;
  inputPath: string;
  rawFile?: File;
  previewUrl: string;
  isBlobUrl?: boolean;
  status: "pending" | "uploading" | "processing" | "done" | "error";
  errorText?: string;
  result?: SubtitleRemovalResult;
}

function clampBox(next: CropBox): CropBox {
  const x = Math.max(1, Math.min(92, Math.round(next.x)));
  const y = Math.max(1, Math.min(93, Math.round(next.y)));
  const width = Math.max(5, Math.min(96, Math.min(98 - x, Math.round(next.width))));
  const height = Math.max(4, Math.min(45, Math.min(98 - y, Math.round(next.height))));
  return { x, y, width, height };
}

function isAbsoluteLocalPath(p: string): boolean {
  return /^[a-zA-Z]:[\\/]/.test(p) || p.startsWith("\\\\") || p.startsWith("/");
}

function baseFileName(p: string): string {
  const clean = p.replace(/[\\/]+$/, "");
  const parts = clean.split(/[\\/]/);
  return parts[parts.length - 1] || clean || "未命名视频.mp4";
}

const BOX_PRESETS: Array<{ label: string; box: CropBox }> = [
  { label: "底部常规短剧字幕区", box: { x: 10, y: 80, width: 80, height: 10 } },
  { label: "偏下双行字幕区", box: { x: 8, y: 74, width: 84, height: 15 } },
  { label: "顶部水印/贴字区", box: { x: 8, y: 5, width: 84, height: 11 } },
  { label: "右上角角标区", box: { x: 73, y: 5, width: 22, height: 10 } },
];

const STRENGTH_ITEMS: Array<{ value: RepairStrength; label: string; desc: string }> = [
  { value: "standard", label: "标准无痕", desc: "画质与速度均衡，适合绝大多数短剧硬字幕与台标擦除" },
  { value: "fine", label: "精细重绘", desc: "边缘过渡更柔和细腻，适合复杂动态背景与双行大字幕" },
  { value: "fast", label: "极速处理", desc: "高吞吐快速成片，适合大批量剧集快速导出" },
];

export default function SubtitleRemoval({ tool }: ToolPageProps) {
  const inShell = isInDesktopShell();

  const [sandboxVideos, setSandboxVideos] = useState<SandboxFile[]>([]);
  const [queue, setQueue] = useState<QueueVideoItem[]>([]);
  const [activeId, setActiveId] = useState<string>("");
  const [localPathDraft, setLocalPathDraft] = useState<string>("");
  const [stageDragOver, setStageDragOver] = useState(false);

  const [strength, setStrength] = useSessionState<RepairStrength>("sub:strength", "standard");
  const [outputDir, setOutputDir] = useSessionState<string>("sub:outDir", "");
  const [box, setBox] = useSessionState<CropBox>("sub:box", { x: 10, y: 80, width: 80, height: 10 });

  const [runningBatch, setRunningBatch] = useState(false);
  const [batchProgressPct, setBatchProgressPct] = useState(0);
  const [batchStepLabel, setBatchStepLabel] = useState("");
  const [previewMode, setPreviewMode] = useState<"source" | "result">("source");

  const stageRef = useRef<HTMLDivElement | null>(null);
  const previewVideoRef = useRef<HTMLVideoElement | null>(null);
  const resultVideoRef = useRef<HTMLVideoElement | null>(null);
  const blobUrlsRef = useRef<string[]>([]);
  const dragRef = useRef<{ mode: "move" | "resize"; startX: number; startY: number; orig: CropBox } | null>(null);

  // Ensure any legacy embedded external overlay is hidden — subtitle removal is 100% built-in!
  useEffect(() => {
    if (inShell) {
      postDesktopShellMessage({
        type: "hide_embedded_overlays",
        action: "hide_embedded_overlays",
        target: "vsr",
      });
    }
    return () => {
      if (inShell) {
        postDesktopShellMessage({
          type: "hide_embedded_overlays",
          action: "hide_embedded_overlays",
          target: "vsr",
        });
      }
      blobUrlsRef.current.forEach((u) => URL.revokeObjectURL(u));
      blobUrlsRef.current = [];
      [previewVideoRef.current, resultVideoRef.current].forEach((v) => {
        if (!v) return;
        v.pause();
        v.removeAttribute("src");
        v.load();
      });
    };
  }, [inShell]);

  const loadSandboxVideos = useCallback(async () => {
    try {
      const res = await api.get<{ files: SandboxFile[] }>("/api/v1/sandbox/files", {
        skipAuthPrompt: true,
      });
      const vids = (res.files || []).filter((f) => f.kind === "video");
      setSandboxVideos(vids);
      setQueue((prev) => {
        if (prev.length > 0 || vids.length === 0) return prev;
        const first = vids[0];
        const initItem: QueueVideoItem = {
          id: `sb_${Date.now()}`,
          name: first.name || baseFileName(first.displayPath),
          inputPath: first.displayPath,
          previewUrl: authMediaUrl(first.streamUrl),
          status: "pending",
        };
        setActiveId(initItem.id);
        return [initItem];
      });
    } catch {
      /* ignore */
    }
  }, []);

  useEffect(() => {
    void loadSandboxVideos();
  }, [loadSandboxVideos]);

  const addLocalFilesToQueue = useCallback((files: File[]) => {
    const valid = files.filter(
      (f) => /\.(mp4|mov|mkv|avi|webm|m4v|flv|ts)$/i.test(f.name) || f.type.startsWith("video/")
    );
    if (valid.length === 0) {
      toast.warning("请选择常见视频格式文件（MP4 / MOV / MKV / AVI / WEBM）");
      return;
    }
    const added: QueueVideoItem[] = valid.map((f, idx) => {
      const blobUrl = URL.createObjectURL(f);
      blobUrlsRef.current.push(blobUrl);
      const nativePath = String((f as unknown as { path?: string }).path || "");
      return {
        id: `file_${Date.now()}_${idx}_${Math.random().toString(36).slice(2, 6)}`,
        name: f.name,
        inputPath: nativePath,
        rawFile: nativePath ? undefined : f,
        previewUrl: blobUrl,
        isBlobUrl: true,
        status: "pending",
      };
    });
    setQueue((prev) => [...prev, ...added]);
    setActiveId(added[0].id);
    setPreviewMode("source");
    toast.success(`已加入 ${added.length} 个视频到无痕去字幕队列`);
  }, []);

  const [pickVideos, uploadInputNode] = useFilePicker(addLocalFilesToQueue, {
    accept: ".mp4,.mov,.mkv,.avi,.webm,.m4v,video/*",
    multiple: true,
  });

  const handleAddPathToQueue = (rawPath: string) => {
    const clean = rawPath.trim();
    if (!clean) return;
    const sbHit = sandboxVideos.find((v) => v.displayPath === clean);
    const stream = sbHit
      ? authMediaUrl(sbHit.streamUrl)
      : isAbsoluteLocalPath(clean)
        ? authMediaUrl(`/api/v1/studio/reviews/local-stream?path=${encodeURIComponent(clean)}`)
        : authMediaUrl(`/api/v1/sandbox/media?path=${encodeURIComponent(clean)}`);

    const item: QueueVideoItem = {
      id: `path_${Date.now()}_${Math.random().toString(36).slice(2, 6)}`,
      name: sbHit?.name || baseFileName(clean),
      inputPath: clean,
      previewUrl: stream,
      status: "pending",
    };
    setQueue((prev) => [...prev, item]);
    setActiveId(item.id);
    setLocalPathDraft("");
    setPreviewMode("source");
  };

  const handleRemoveQueueItem = (id: string) => {
    setQueue((prev) => {
      const next = prev.filter((item) => item.id !== id);
      if (activeId === id) {
        setActiveId(next[0]?.id || "");
      }
      return next;
    });
  };

  const handleStageDrop = (e: DragEvent<HTMLDivElement>) => {
    e.preventDefault();
    e.stopPropagation();
    setStageDragOver(false);
    const dropped = Array.from(e.dataTransfer?.files || []);
    if (dropped.length > 0) {
      addLocalFilesToQueue(dropped);
    }
  };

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

  const activeItem = useMemo(
    () => queue.find((item) => item.id === activeId) || queue[0] || null,
    [queue, activeId]
  );

  const handleStartSubtitleRemoval = async () => {
    if (queue.length === 0) {
      toast.warning("请先拖入或选择需要去字幕的视频文件");
      return;
    }

    // Process pending/error items, or re-process active item if all are already done
    const targets = queue.filter((q) => q.status !== "done");
    const runList = targets.length > 0 ? targets : activeItem ? [activeItem] : [];
    if (runList.length === 0) return;

    setRunningBatch(true);
    setBatchProgressPct(4);

    let successCount = 0;
    let lastDoneId = "";

    try {
      for (let i = 0; i < runList.length; i++) {
        const cur = runList[i];
        const basePct = Math.round((i / runList.length) * 100);
        const spanPct = Math.round(100 / runList.length);
        setActiveId(cur.id);
        setPreviewMode("source");

        let resolvedInputPath = cur.inputPath;

        // Upload browser File first if no native path is available
        if (!resolvedInputPath && cur.rawFile) {
          setBatchStepLabel(`正在准备视频 (${i + 1}/${runList.length})：${cur.name}`);
          setQueue((prev) =>
            prev.map((x) => (x.id === cur.id ? { ...x, status: "uploading", errorText: undefined } : x))
          );
          const fd = new FormData();
          fd.append("subdir", "media");
          fd.append("file", cur.rawFile, cur.rawFile.name);
          const upRes = await api<{ displayPath?: string }>("/api/v1/editing/sandbox/upload", {
            method: "POST",
            body: fd,
          });
          resolvedInputPath = upRes?.displayPath || "";
          if (!resolvedInputPath) {
            throw new Error(`未能载入视频「${cur.name}」`);
          }
          setQueue((prev) =>
            prev.map((x) => (x.id === cur.id ? { ...x, inputPath: resolvedInputPath } : x))
          );
        }

        setBatchStepLabel(`正在无痕去字幕 (${i + 1}/${runList.length})：${cur.name}`);
        setQueue((prev) =>
          prev.map((x) => (x.id === cur.id ? { ...x, status: "processing", errorText: undefined } : x))
        );

        let tickPct = basePct + Math.min(12, Math.round(spanPct * 0.15));
        setBatchProgressPct(tickPct);
        const ticker = window.setInterval(() => {
          tickPct = Math.min(basePct + Math.round(spanPct * 0.88), tickPct + 4);
          setBatchProgressPct(tickPct);
        }, 450);

        try {
          const res = await api.post<SubtitleRemovalResult>("/api/v1/creation/subtitle-removal", {
            inputVideoPath: resolvedInputPath,
            outputDir: outputDir.trim() || undefined,
            unit: "percent",
            x: box.x,
            y: box.y,
            width: box.width,
            height: box.height,
            strength,
            mode: strength,
          });

          window.clearInterval(ticker);
          successCount += 1;
          lastDoneId = cur.id;
          setQueue((prev) =>
            prev.map((x) => (x.id === cur.id ? { ...x, status: "done", result: res } : x))
          );
          setBatchProgressPct(Math.min(100, Math.round(((i + 1) / runList.length) * 100)));
        } catch (itemErr) {
          window.clearInterval(ticker);
          const msg = errMsg(itemErr);
          setQueue((prev) =>
            prev.map((x) => (x.id === cur.id ? { ...x, status: "error", errorText: msg } : x))
          );
          toast.error(`「${cur.name}」处理失败：${msg}`);
        }
      }

      if (successCount > 0) {
        setBatchProgressPct(100);
        setBatchStepLabel(`已完成 ${successCount} 条视频原生无痕去字幕`);
        if (lastDoneId) {
          setActiveId(lastDoneId);
          setPreviewMode("result");
        }
        toast.success(`原生无痕去字幕完成（成功 ${successCount} 条 · 0 积分免费）`);
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setRunningBatch(false);
    }
  };

  const handleOpenOutputFolder = async () => {
    const outFile = activeItem?.result?.outputDisplayPath || queue.find((q) => q.result?.outputDisplayPath)?.result?.outputDisplayPath || "";
    const target = outputDir.trim() || outFile;
    if (!target) {
      toast.info("请先指定输出目录或完成至少一条去字幕任务");
      return;
    }
    if (inShell) {
      const isFile = Boolean(!outputDir.trim() && outFile);
      const res = await openInExplorer(target, isFile);
      if (!res.ok && res.error) toast.warning(res.error);
    } else {
      toast.info(`输出位置：${target}`);
    }
  };

  const doneCount = queue.filter((q) => q.status === "done").length;
  const pendingCount = queue.filter((q) => q.status !== "done").length;
  const activeStrengthInfo = STRENGTH_ITEMS.find((x) => x.value === strength) || STRENGTH_ITEMS[0];

  return (
    <Page width="full" className={s.cq}>
      {uploadInputNode}
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="内置花花原生智能去字幕引擎，无需打开任何外部窗口，框选字幕或台标区域即可一键批量无痕擦除"
        badge={<Badge tone="success">花花原生智能去字幕引擎 · 本地免费 0 积分</Badge>}
        actions={
          <div className="hh-row hh-gap-2">
            <Button variant="soft" icon={<Plus size={14} />} onClick={pickVideos} disabled={runningBatch}>
              添加本地视频
            </Button>
            {(outputDir.trim() || doneCount > 0) && (
              <Button icon={<FolderOpen size={14} />} onClick={() => void handleOpenOutputFolder()}>
                打开输出目录
              </Button>
            )}
          </div>
        }
      />

      <Workbench
        input={
          <Panel
            title="视频画面预览与字幕擦除框定位"
            icon={<Film />}
            subtitle="直接在视频画面上拖拽或缩放擦除框，覆盖需要抹除的字幕或角标区域"
            actions={
              activeItem?.result?.outputStreamUrl ? (
                <Segmented<"source" | "result">
                  value={previewMode}
                  onChange={setPreviewMode}
                  items={[
                    { value: "source", label: "原片框选定位" },
                    { value: "result", label: "无痕成片预览" },
                  ]}
                />
              ) : undefined
            }
          >
            <div className="hh-col hh-gap-3">
              {/* 快捷框位预设条 */}
              <div className="hh-row-wrap hh-between hh-gap-2">
                <div className={s.chips}>
                  <span className="hh-xs hh-subtle" style={{ alignSelf: "center" }}>
                    快捷定位预设：
                  </span>
                  {BOX_PRESETS.map((p) => {
                    const isMatch =
                      box.x === p.box.x &&
                      box.y === p.box.y &&
                      box.width === p.box.width &&
                      box.height === p.box.height;
                    return (
                      <Tag key={p.label} active={isMatch} onClick={() => {
                        setPreviewMode("source");
                        setBox(clampBox(p.box));
                      }}>
                        {p.label}
                      </Tag>
                    );
                  })}
                </div>
                {activeItem && (
                  <Badge tone="neutral">{activeItem.name}</Badge>
                )}
              </div>

              {/* 交互式预览与拖拽擦除框舞台 */}
              {previewMode === "result" && activeItem?.result?.outputStreamUrl ? (
                <div
                  style={{
                    borderRadius: "var(--r-md)",
                    overflow: "hidden",
                    border: "1px solid var(--border)",
                    background: "#0a0b0f",
                  }}
                >
                  <video
                    ref={resultVideoRef}
                    key={activeItem.result.outputStreamUrl}
                    controls
                    autoPlay
                    src={authMediaUrl(activeItem.result.outputStreamUrl)}
                    style={{ width: "100%", maxHeight: 460, display: "block", background: "#0a0b0f" }}
                  />
                </div>
              ) : (
                <div
                  ref={stageRef}
                  className={s.cropStage}
                  style={
                    stageDragOver
                      ? { outline: "2px dashed var(--accent)", outlineOffset: -4 }
                      : undefined
                  }
                  onDragOver={(e) => {
                    e.preventDefault();
                    setStageDragOver(true);
                  }}
                  onDragLeave={() => setStageDragOver(false)}
                  onDrop={handleStageDrop}
                >
                  {activeItem?.previewUrl ? (
                    <video
                      ref={previewVideoRef}
                      key={activeItem.previewUrl}
                      src={activeItem.previewUrl}
                      controls
                      muted
                      loop
                      playsInline
                      className={s.cropVideo}
                    />
                  ) : (
                    <div
                      className={s.cropEmpty}
                      style={{ cursor: "pointer", padding: "36px 20px" }}
                      onClick={pickVideos}
                    >
                      <Upload size={30} style={{ color: "var(--accent-text)" }} />
                      <strong>拖入单个或多个视频文件，或点击此处选择本地视频</strong>
                      <span className="hh-xs hh-subtle">
                        支持 MP4 / MOV / MKV / AVI / WEBM，内置原生无痕去字幕，无需启动任何外部界面
                      </span>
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
                    <span className={s.cropLabel}>字幕擦除框 ({box.width}% × {box.height}%)</span>
                    <div
                      className={s.cropHandle}
                      onPointerDown={onBoxPointerDown("resize")}
                      onPointerMove={onBoxPointerMove}
                      onPointerUp={onBoxPointerUp}
                      onPointerCancel={onBoxPointerUp}
                    />
                  </div>
                </div>
              )}

              {/* X / Y / 宽 / 高 精细微调滑块 */}
              <div className={s.formRow}>
                <div className={s.rangeField}>
                  <div className={s.rangeHead}>
                    <span>X 横向位置</span>
                    <span className="hh-mono">{box.x}%</span>
                  </div>
                  <input
                    type="range"
                    min={1}
                    max={92}
                    value={box.x}
                    className={s.rangeInput}
                    onChange={(e) => updateBoxKey("x", Number(e.target.value))}
                  />
                </div>
                <div className={s.rangeField}>
                  <div className={s.rangeHead}>
                    <span>Y 纵向位置</span>
                    <span className="hh-mono">{box.y}%</span>
                  </div>
                  <input
                    type="range"
                    min={1}
                    max={93}
                    value={box.y}
                    className={s.rangeInput}
                    onChange={(e) => updateBoxKey("y", Number(e.target.value))}
                  />
                </div>
                <div className={s.rangeField}>
                  <div className={s.rangeHead}>
                    <span>擦除框宽度</span>
                    <span className="hh-mono">{box.width}%</span>
                  </div>
                  <input
                    type="range"
                    min={5}
                    max={96}
                    value={box.width}
                    className={s.rangeInput}
                    onChange={(e) => updateBoxKey("width", Number(e.target.value))}
                  />
                </div>
                <div className={s.rangeField}>
                  <div className={s.rangeHead}>
                    <span>擦除框高度</span>
                    <span className="hh-mono">{box.height}%</span>
                  </div>
                  <input
                    type="range"
                    min={4}
                    max={45}
                    value={box.height}
                    className={s.rangeInput}
                    onChange={(e) => updateBoxKey("height", Number(e.target.value))}
                  />
                </div>
              </div>
            </div>
          </Panel>
        }
        output={
          <div className={s.benchOutput}>
            <Panel
              title="原生无痕去字幕设置与批量队列"
              icon={<Sparkles />}
              actions={
                <Button size="sm" variant="soft" icon={<Upload size={13} />} onClick={pickVideos} disabled={runningBatch}>
                  批量添加视频
                </Button>
              }
            >
              <div className="hh-col hh-gap-4">
                {/* 1. 修复强度 */}
                <Field label="修复强度" hint={activeStrengthInfo.desc}>
                  <Segmented<RepairStrength>
                    value={strength}
                    onChange={setStrength}
                    items={STRENGTH_ITEMS.map((it) => ({ value: it.value, label: it.label }))}
                  />
                </Field>

                {/* 2. 批量视频队列 */}
                <div className="hh-col hh-gap-2">
                  <div className="hh-row hh-between">
                    <span className="hh-small hh-strong" style={{ display: "inline-flex", alignItems: "center", gap: 6 }}>
                      <ListVideo size={15} />
                      批量视频队列（共 {queue.length} 条{doneCount > 0 ? ` · 已完成 ${doneCount} 条` : ""}）
                    </span>
                    {doneCount > 0 && !runningBatch && (
                      <Button
                        size="sm"
                        variant="ghost"
                        onClick={() => setQueue((prev) => prev.filter((q) => q.status !== "done"))}
                      >
                        清理已完成
                      </Button>
                    )}
                  </div>

                  {/* 支持直接从本机路径或沙箱选取加入队列 */}
                  <div className="hh-row hh-gap-2">
                    <div style={{ flex: 1, minWidth: 0 }}>
                      <PathPicker
                        mode="file"
                        size="sm"
                        value={localPathDraft}
                        onChange={(p) => {
                          setLocalPathDraft(p);
                          if (p.trim()) handleAddPathToQueue(p);
                        }}
                        filters={[{ name: "视频文件", extensions: ["mp4", "mov", "mkv", "avi", "webm", "m4v"] }]}
                        title="选择本机需要去字幕的视频文件"
                        placeholder="或点击浏览本机视频路径加入队列…"
                      />
                    </div>
                    {sandboxVideos.length > 0 && (
                      <Select
                        size="sm"
                        style={{ width: 148 }}
                        value=""
                        onChange={(e) => e.target.value && handleAddPathToQueue(e.target.value)}
                        placeholder="选用演示视频"
                        options={sandboxVideos.map((v) => ({ value: v.displayPath, label: v.name }))}
                      />
                    )}
                  </div>

                  {queue.length === 0 ? (
                    <EmptyState
                      compact
                      title="队列中还没有视频"
                      description="点击「批量添加视频」或直接把视频拖入左侧画面即可"
                    />
                  ) : (
                    <div
                      style={{
                        display: "flex",
                        flexDirection: "column",
                        gap: 6,
                        maxHeight: 220,
                        overflow: "auto",
                        padding: 6,
                        borderRadius: "var(--r-sm)",
                        background: "var(--surface-2)",
                        border: "1px solid var(--border)",
                      }}
                    >
                      {queue.map((item, idx) => {
                        const isSelected = activeItem?.id === item.id;
                        return (
                          <div
                            key={item.id}
                            onClick={() => {
                              setActiveId(item.id);
                              setPreviewMode(item.status === "done" ? "result" : "source");
                            }}
                            style={{
                              padding: "8px 10px",
                              borderRadius: "var(--r-sm)",
                              background: isSelected ? "var(--accent-soft)" : "var(--surface)",
                              border: isSelected ? "1px solid var(--accent)" : "1px solid var(--border)",
                              cursor: "pointer",
                              display: "flex",
                              alignItems: "center",
                              justifyContent: "space-between",
                              gap: 8,
                            }}
                          >
                            <div className="hh-row hh-gap-2" style={{ minWidth: 0, flex: 1 }}>
                              <span className="hh-xs hh-mono hh-subtle">#{idx + 1}</span>
                              <span className="hh-small hh-ellipsis" title={item.name}>
                                {item.name}
                              </span>
                            </div>

                            <div className="hh-row hh-gap-1" onClick={(e) => e.stopPropagation()}>
                              {item.status === "done" ? (
                                <Badge tone="success" icon={<CheckCircle2 size={10} />}>
                                  已完成
                                </Badge>
                              ) : item.status === "processing" || item.status === "uploading" ? (
                                <Badge tone="info">处理中…</Badge>
                              ) : item.status === "error" ? (
                                <Badge tone="danger" title={item.errorText}>
                                  失败
                                </Badge>
                              ) : (
                                <Badge tone="neutral">待处理</Badge>
                              )}

                              {item.result?.outputStreamUrl && (
                                <a
                                  href={authMediaUrl(item.result.outputStreamUrl)}
                                  download={baseFileName(item.result.outputDisplayPath || "无痕成片.mp4")}
                                  className="hh-icon-btn hh-icon-btn--sm"
                                  title="下载无痕去字幕成片"
                                >
                                  <Download size={13} />
                                </a>
                              )}

                              {!runningBatch && (
                                <IconButton
                                  size="sm"
                                  label="移出队列"
                                  onClick={() => handleRemoveQueueItem(item.id)}
                                >
                                  <Trash2 size={13} />
                                </IconButton>
                              )}
                            </div>
                          </div>
                        );
                      })}
                    </div>
                  )}
                </div>

                {/* 3. 输出目录 */}
                <Field label="输出保存目录" hint="留空自动保存至原视频同级无痕成片文件夹">
                  <PathPicker
                    mode="folder"
                    value={outputDir}
                    onChange={setOutputDir}
                    title="选择无痕去字幕成片输出目录"
                    placeholder="留空自动输出到原视频旁无痕成片目录"
                  />
                </Field>

                {/* 4. 实时处理进度条 */}
                {(runningBatch || batchProgressPct > 0) && (
                  <div
                    style={{
                      padding: "10px 12px",
                      borderRadius: "var(--r-sm)",
                      background: "var(--surface-2)",
                      border: "1px solid var(--border)",
                      display: "flex",
                      flexDirection: "column",
                      gap: 6,
                    }}
                  >
                    <div className="hh-row hh-between hh-xs">
                      <span className="hh-strong">{batchStepLabel || "准备就绪"}</span>
                      <span className="hh-mono">{batchProgressPct}%</span>
                    </div>
                    <Progress
                      value={batchProgressPct}
                      tone={batchProgressPct >= 100 && !runningBatch ? "success" : undefined}
                    />
                  </div>
                )}

                {/* 5. 醒目主执行按钮 + 一键打开输出目录 */}
                <div className="hh-col hh-gap-2">
                  <Button
                    variant="primary"
                    size="lg"
                    block
                    icon={<Eraser size={16} />}
                    loading={runningBatch}
                    disabled={queue.length === 0}
                    onClick={() => void handleStartSubtitleRemoval()}
                  >
                    {runningBatch
                      ? "正在执行原生无痕去字幕…"
                      : pendingCount > 1
                        ? `开始无痕去字幕（批量 ${pendingCount} 条视频）`
                        : "开始无痕去字幕"}
                  </Button>

                  {doneCount > 0 && (
                    <div className="hh-row hh-gap-2">
                      <Button
                        size="sm"
                        variant="soft"
                        block
                        icon={<FolderOpen size={14} />}
                        onClick={() => void handleOpenOutputFolder()}
                      >
                        打开输出目录
                      </Button>
                      {activeItem?.result?.outputStreamUrl && (
                        <Button
                          size="sm"
                          variant="secondary"
                          block
                          icon={<Play size={14} />}
                          onClick={() => setPreviewMode("result")}
                        >
                          预览无痕成片
                        </Button>
                      )}
                    </div>
                  )}
                </div>
              </div>
            </Panel>
          </div>
        }
      />
    </Page>
  );
}
