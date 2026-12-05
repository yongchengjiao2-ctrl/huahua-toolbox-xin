import { useCallback, useEffect, useMemo, useRef, useState, type CSSProperties } from "react";
import {
  ArrowLeftRight,
  ArrowUpDown,
  Bold,
  CheckCircle2,
  Copy,
  Download,
  FileText,
  Italic,
  MoveVertical,
  RotateCcw,
  Save,
  Sparkles,
  Subtitles,
  Upload,
} from "lucide-react";
import { api } from "@/core/api";
import { clsx } from "@/core/format";
import {
  Alert,
  Badge,
  Button,
  Checkbox,
  Divider,
  Field,
  FormGrid,
  Input,
  Panel,
  Segmented,
  Select,
  StatCard,
  Switch,
  Table,
  Tabs,
  Textarea,
  Tooltip,
  toast,
} from "@/ui";
import {
  ASPECT_RATIO_PRESETS,
  DEFAULT_LINE1_STYLE,
  DEFAULT_LINE2_STYLE,
  SUBTITLE_FONT_PRESETS,
  createDefaultSubtitleStyleConfig,
  fmtMsToSrtTime,
  normalizeEvenDimension,
  resolveCanvasDimensions,
  type BilingualAlignResult,
  type EditProject,
  type SubtitleLineStyle,
  type SubtitleMode,
  type SubtitleStyleConfig,
} from "./editTypes";
import { useEditStore } from "./editStore";
import { TaskStatusPanel } from "./TaskStatusPanel";
import { useEditTask } from "./useEditTask";
import s from "./SubtitleStyleStudio.module.css";

const SAMPLE_ZH_SRT = `1
00:00:00,200 --> 00:00:02,800
是谁在门外装神弄鬼？交出寒冰之冠！

2
00:00:03,100 --> 00:00:06,200
他战力竟然飙升了3.14倍，小心剑气！

3
00:00:06,600 --> 00:00:09,400
三息之内不退，休怪剑下无情！`;

const SAMPLE_EN_SRT = `1
00:00:00,320 --> 00:00:02,900
Who dares lurk outside the gate? Hand over the Frost Crown!

2
00:00:03,240 --> 00:00:06,350
His power surged 3.14 times—watch out for his blade!

3
00:00:06,720 --> 00:00:09,500
Step back within three breaths, or face my wrath!`;

const FONT_SELECT_OPTIONS = [
  ...SUBTITLE_FONT_PRESETS.map((f) => ({ value: f, label: f })),
  { value: "__custom__", label: "自定义字体…" },
];

function clamp(v: number, min: number, max: number): number {
  if (!Number.isFinite(v)) return min;
  return Math.max(min, Math.min(max, v));
}

function round2(v: number): number {
  return Math.round(v * 100) / 100;
}

function hexToRgba(hex: string, alpha: number): string {
  const clean = String(hex || "#000000").replace("#", "").trim();
  const full = clean.length === 3 ? clean.split("").map((c) => c + c).join("") : clean;
  if (full.length !== 6) return `rgba(0, 0, 0, ${clamp(alpha, 0, 1)})`;
  const r = parseInt(full.slice(0, 2), 16);
  const g = parseInt(full.slice(2, 4), 16);
  const b = parseInt(full.slice(4, 6), 16);
  if (Number.isNaN(r) || Number.isNaN(g) || Number.isNaN(b)) {
    return `rgba(0, 0, 0, ${clamp(alpha, 0, 1)})`;
  }
  return `rgba(${r}, ${g}, ${b}, ${clamp(alpha, 0, 1)})`;
}

function buildOutlineShadow(color: string, width: number): string | undefined {
  const w = Math.max(0, width);
  if (w <= 0.05) return "0 1px 2px rgba(0, 0, 0, 0.7)";
  const px = Math.min(4, Math.max(0.6, w * 0.85));
  const c = color || "#000000";
  return [
    `${-px}px ${-px}px 0 ${c}`,
    `0 ${-px}px 0 ${c}`,
    `${px}px ${-px}px 0 ${c}`,
    `${-px}px 0 0 ${c}`,
    `${px}px 0 0 ${c}`,
    `${-px}px ${px}px 0 ${c}`,
    `0 ${px}px 0 ${c}`,
    `${px}px ${px}px 0 ${c}`,
    `0 ${px + 1}px 3px rgba(0, 0, 0, 0.65)`,
  ].join(", ");
}

/** 供预览舞台与花花剪辑监视器共用的字幕渲染样式计算（严格保持两行独立高度 posY） */
export function buildSubtitlePreviewCss(
  line: SubtitleLineStyle,
  stageWidthPx: number,
  stageHeightPx: number,
  canvasWidth: number,
  canvasHeight: number
): CSSProperties {
  const shortSide = Math.min(stageWidthPx, stageHeightPx);
  const scaleFactor = Math.max(0.45, shortSide / 210);
  // 与后端剪映/ASS 视觉字号成正比缩放，使 13pt 与 9.5pt 层次分明
  const ratioBoost = canvasWidth > canvasHeight ? 1.05 : 1.0;
  const computedFontPx = clamp(line.fontSize * 1.15 * scaleFactor * ratioBoost, 9, 44);
  const leftPct = clamp(((line.posX + 1) / 2) * 100, 4, 96);
  const topPct = clamp(((1 - line.posY) / 2) * 100, 4, 96);

  return {
    left: `${leftPct}%`,
    top: `${topPct}%`,
    fontFamily: `"${line.fontFamily || "思源黑体"}", "PingFang SC", "Microsoft YaHei", sans-serif`,
    fontSize: `${computedFontPx.toFixed(1)}px`,
    lineHeight: clamp(line.lineHeight || 1.2, 0.8, 3.5),
    fontWeight: line.bold ? 700 : 400,
    fontStyle: line.italic ? "italic" : "normal",
    color: line.textColor || "#FFFFFF",
    textShadow: buildOutlineShadow(line.strokeColor, line.strokeWidth),
    backgroundColor: line.backgroundAlpha > 0.005 ? hexToRgba(line.backgroundColor, line.backgroundAlpha) : "transparent",
    letterSpacing: `${line.letterSpacing || 0}px`,
  };
}

function downloadTextFile(filename: string, content: string, mime = "text/plain;charset=utf-8") {
  const blob = new Blob([content], { type: mime });
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
  URL.revokeObjectURL(url);
}

export interface SubtitleStyleStudioProps {
  styleConfig: SubtitleStyleConfig;
  onStyleConfigChange: (next: SubtitleStyleConfig) => void;
  /** 绑定工程 ID（传入后允许对齐并写入工程时间线） */
  projectId?: string;
  /** 将画幅与双行样式同步持久化到当前剪辑工程 */
  onSaveToProject?: (cfg: SubtitleStyleConfig) => Promise<void> | void;
  /** 对齐后若勾选写入工程，回调刷新工程 */
  onProjectApplied?: (proj?: EditProject) => void;
  /** 外部注入的中文 / 英文 SRT（如来自剧集粗剪对齐结果） */
  initialZhSrt?: string;
  initialEnSrt?: string;
  /** 预览舞台示例文本 */
  previewLine1Text?: string;
  previewLine2Text?: string;
  /** 初始字幕模式 */
  defaultMode?: SubtitleMode;
  /** 是否显示完整对齐工作台（默认 true） */
  showAlignWorkbench?: boolean;
}

export function SubtitleStyleStudio({
  styleConfig,
  onStyleConfigChange,
  projectId,
  onSaveToProject,
  onProjectApplied,
  initialZhSrt,
  initialEnSrt,
  previewLine1Text,
  previewLine2Text,
  defaultMode = "bilingual",
  showAlignWorkbench = true,
}: SubtitleStyleStudioProps) {
  const storedAlignResult = useEditStore((st) => st.subtitleAlignResult);
  const patchStore = useEditStore((st) => st.patch);
  const loadProjects = useEditStore((st) => st.loadProjects);
  const task = useEditTask();

  const [mode, setMode] = useState<SubtitleMode>(defaultMode);
  const [activeLine, setActiveLine] = useState<"line1" | "line2">("line1");
  const [customWidthInput, setCustomWidthInput] = useState(String(styleConfig.canvasWidth));
  const [customHeightInput, setCustomHeightInput] = useState(String(styleConfig.canvasHeight));

  // 字幕内容输入
  const [zhContent, setZhContent] = useState<string>(initialZhSrt || SAMPLE_ZH_SRT);
  const [enContent, setEnContent] = useState<string>(initialEnSrt || SAMPLE_EN_SRT);

  // 严格默认关闭自动折行（零强制 9:16 断行）
  const [enableAutoLineWrap, setEnableAutoLineWrap] = useState<boolean>(false);
  const [maxCharsPerLine, setMaxCharsPerLine] = useState<string>("18");
  const [stripPunctuation, setStripPunctuation] = useState<boolean>(false);
  const [separateJianyingTracks, setSeparateJianyingTracks] = useState<boolean>(true);
  const [applyToProject, setApplyToProject] = useState<boolean>(false);

  // 预览示例文本（允许点击质检表任意一行即时投影到预览舞台）
  const [sampleL1, setSampleL1] = useState<string>(previewLine1Text || "是谁在门外装神弄鬼？交出寒冰之冠！");
  const [sampleL2, setSampleL2] = useState<string>(previewLine2Text || "Who dares lurk outside the gate? Hand over the Frost Crown!");
  const [outputTab, setOutputTab] = useState<"ass" | "bilingual" | "zh" | "en">("ass");

  // 舞台拖拽状态
  const viewportRef = useRef<HTMLDivElement>(null);
  const canvasRef = useRef<HTMLDivElement>(null);
  const [viewportBox, setViewportBox] = useState<{ w: number; h: number }>({ w: 340, h: 358 });
  const [draggingLine, setDraggingLine] = useState<"line1" | "line2" | null>(null);
  const [savingToProject, setSavingToProject] = useState(false);

  // 外部传入 SRT 时同步更新
  useEffect(() => {
    if (initialZhSrt !== undefined && initialZhSrt !== "") {
      setZhContent(initialZhSrt);
    }
  }, [initialZhSrt]);

  useEffect(() => {
    if (initialEnSrt !== undefined && initialEnSrt !== "") {
      setEnContent(initialEnSrt);
    }
  }, [initialEnSrt]);

  useEffect(() => {
    if (previewLine1Text) setSampleL1(previewLine1Text);
  }, [previewLine1Text]);

  useEffect(() => {
    if (previewLine2Text) setSampleL2(previewLine2Text);
  }, [previewLine2Text]);

  useEffect(() => {
    setCustomWidthInput(String(styleConfig.canvasWidth));
    setCustomHeightInput(String(styleConfig.canvasHeight));
  }, [styleConfig.canvasWidth, styleConfig.canvasHeight]);

  // 监听预览容器尺寸，动态等比缩放画幅框
  useEffect(() => {
    const el = viewportRef.current;
    if (!el) return;
    const measure = () => {
      const rect = el.getBoundingClientRect();
      if (rect.width > 0 && rect.height > 0) {
        setViewportBox({ w: Math.max(120, rect.width - 32), h: Math.max(120, rect.height - 32) });
      }
    };
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const stageSize = useMemo(() => {
    const ar = Math.max(0.2, Math.min(5, styleConfig.canvasWidth / Math.max(1, styleConfig.canvasHeight)));
    let w = viewportBox.w;
    let h = w / ar;
    if (h > viewportBox.h) {
      h = viewportBox.h;
      w = h * ar;
    }
    return { width: Math.max(80, Math.round(w)), height: Math.max(80, Math.round(h)) };
  }, [viewportBox, styleConfig.canvasWidth, styleConfig.canvasHeight]);

  // 选择预设画幅比例
  const handleSelectAspectPreset = (ratioValue: string) => {
    if (ratioValue === "custom") {
      onStyleConfigChange({
        ...styleConfig,
        aspectRatio: "custom",
      });
      return;
    }
    const dims = resolveCanvasDimensions(ratioValue);
    onStyleConfigChange({
      ...styleConfig,
      aspectRatio: dims.ratio,
      canvasWidth: dims.width,
      canvasHeight: dims.height,
    });
  };

  // 提交自定义像素宽高（自动偶数化 240~7680）
  const commitCustomDimensions = (rawW = customWidthInput, rawH = customHeightInput) => {
    const w = normalizeEvenDimension(Number(rawW), styleConfig.canvasWidth);
    const h = normalizeEvenDimension(Number(rawH), styleConfig.canvasHeight);
    setCustomWidthInput(String(w));
    setCustomHeightInput(String(h));
    onStyleConfigChange({
      ...styleConfig,
      aspectRatio: "custom",
      canvasWidth: w,
      canvasHeight: h,
    });
  };

  // 一键互换宽高（横竖屏快速切换）
  const handleSwapOrientation = () => {
    const w = normalizeEvenDimension(styleConfig.canvasHeight, 1080);
    const h = normalizeEvenDimension(styleConfig.canvasWidth, 1920);
    let nextRatio = "custom";
    const matched = ASPECT_RATIO_PRESETS.find((p) => p.value !== "custom" && p.width === w && p.height === h);
    if (matched) nextRatio = matched.value;
    onStyleConfigChange({
      ...styleConfig,
      aspectRatio: nextRatio,
      canvasWidth: w,
      canvasHeight: h,
    });
  };

  // 独立更新第一行或第二行样式（绝不相互覆盖或绑定！）
  const updateLineStyle = useCallback(
    (which: "line1" | "line2", patch: Partial<SubtitleLineStyle>) => {
      onStyleConfigChange({
        ...styleConfig,
        [which]: {
          ...styleConfig[which],
          ...patch,
        },
      });
    },
    [styleConfig, onStyleConfigChange]
  );

  // 鼠标直接上下拖动第一行或第二行实时改变各自的 posY（支持按住 Shift 同时微调 posX）
  const startDragLine = (which: "line1" | "line2", e: React.MouseEvent<HTMLDivElement>) => {
    if (e.button !== 0) return;
    e.preventDefault();
    e.stopPropagation();
    setActiveLine(which);
    setDraggingLine(which);

    const canvasEl = canvasRef.current;
    if (!canvasEl) return;
    const rect = canvasEl.getBoundingClientRect();
    const startClientY = e.clientY;
    const startClientX = e.clientX;
    const startPosY = styleConfig[which].posY;
    const startPosX = styleConfig[which].posX;
    const latestCfg = styleConfig;

    const onMove = (ev: MouseEvent) => {
      const dy = ev.clientY - startClientY;
      const dx = ev.clientX - startClientX;
      // 舞台坐标：向上移动 dy < 0 => posY 增大 (+1 顶部，-1 底部)
      const nextPosY = round2(clamp(startPosY - (dy / Math.max(1, rect.height)) * 2, -1.0, 1.0));
      const nextPosX = ev.shiftKey
        ? round2(clamp(startPosX + (dx / Math.max(1, rect.width)) * 2, -1.0, 1.0))
        : startPosX;

      onStyleConfigChange({
        ...latestCfg,
        [which]: {
          ...latestCfg[which],
          posY: nextPosY,
          posX: nextPosX,
        },
      });
    };

    const onUp = () => {
      setDraggingLine(null);
      window.removeEventListener("mousemove", onMove);
      window.removeEventListener("mouseup", onUp);
    };

    window.addEventListener("mousemove", onMove);
    window.addEventListener("mouseup", onUp);
  };

  const handleResetStyles = () => {
    const def = createDefaultSubtitleStyleConfig(styleConfig.aspectRatio, styleConfig.canvasWidth, styleConfig.canvasHeight);
    onStyleConfigChange({
      ...def,
      line1: { ...DEFAULT_LINE1_STYLE },
      line2: { ...DEFAULT_LINE2_STYLE },
    });
    toast.success("已重置双行字幕默认样式（第一行 Y:-0.58 / 第二行 Y:-0.76）");
  };

  const handleSwapLineHeights = () => {
    onStyleConfigChange({
      ...styleConfig,
      line1: { ...styleConfig.line1, posY: styleConfig.line2.posY },
      line2: { ...styleConfig.line2, posY: styleConfig.line1.posY },
    });
    toast.info("已互换第一行与第二行的垂直高度位置");
  };

  const handleSaveToProjectClick = async () => {
    if (!onSaveToProject) return;
    setSavingToProject(true);
    try {
      await onSaveToProject(styleConfig);
    } finally {
      setSavingToProject(false);
    }
  };

  // 从本地读取字幕文件
  const readLocalSubtitleFile = (target: "zh" | "en", file: File | undefined) => {
    if (!file) return;
    const reader = new FileReader();
    reader.onload = () => {
      const text = String(reader.result || "");
      if (target === "zh") setZhContent(text);
      else setEnContent(text);
      toast.success(`已读取本地字幕文件：${file.name}`);
    };
    reader.readAsText(file, "utf-8");
  };

  // 100% 对接 M27 后端 POST /api/v1/editing/subtitles/align
  const runAlignSubtitles = async () => {
    const zh = mode === "en_only" ? "" : zhContent.trim();
    const en = mode === "zh_only" ? "" : enContent.trim();
    if (mode === "zh_only" && !zh) return toast.warning("纯中文模式请先输入或上传中文字幕内容");
    if (mode === "en_only" && !en) return toast.warning("纯英文模式请先输入或上传英文字幕内容");
    if (mode === "bilingual" && !zh && !en) return toast.warning("请至少输入中文或英文字幕内容");

    const parsedMaxChars = enableAutoLineWrap ? Math.max(4, Math.min(80, Number(maxCharsPerLine || 18))) : 0;

    const payload: Record<string, any> = {
      subtitleMode: mode,
      zhContent: zh,
      enContent: en,
      enableAutoLineWrap,
      maxCharsPerLine: parsedMaxChars,
      stripPunctuation,
      separateJianyingTracks,
      aspectRatio: styleConfig.aspectRatio,
      canvasWidth: styleConfig.canvasWidth,
      canvasHeight: styleConfig.canvasHeight,
      styleConfig,
    };

    if (applyToProject && projectId) {
      payload.projectId = projectId;
      payload.applyToProject = true;
    }

    const res = await task.run(
      "align",
      "执行字幕对齐与双行样式渲染",
      () => api<BilingualAlignResult>("/api/v1/editing/subtitles/align", { method: "POST", body: payload }),
      {
        success: (r) =>
          `字幕处理完成：共 ${r.items?.length ?? 0} 条（${r.resolvedWidth}×${r.resolvedHeight}，需复核 ${r.stats?.needsReviewCount ?? 0} 条）`,
      }
    );

    if (res) {
      patchStore({ subtitleAlignResult: res });
      if (res.items && res.items.length > 0) {
        const first = res.items[0];
        if (first.line1Text || first.zhText) setSampleL1(first.line1Text || first.zhText);
        if (first.line2Text || first.enText) setSampleL2(first.line2Text || first.enText);
      }
      if (applyToProject && projectId) {
        const refreshed = await loadProjects().catch(() => null);
        onProjectApplied?.(refreshed || undefined);
      }
    }
  };

  const currentLineStyle = styleConfig[activeLine];
  const isPresetFont = (SUBTITLE_FONT_PRESETS as readonly string[]).includes(currentLineStyle.fontFamily);
  const showLine1OnStage = mode === "bilingual" || mode === "zh_only" || mode === "en_only";
  const showLine2OnStage = mode === "bilingual";
  const stageLine1Text = mode === "en_only" ? sampleL2 : sampleL1;
  const stageLine2Text = sampleL2;

  const heightDelta = Math.abs(styleConfig.line1.posY - styleConfig.line2.posY);

  const alignRes = storedAlignResult;
  const currentOutputContent = useMemo(() => {
    if (!alignRes) return "";
    if (outputTab === "ass") return alignRes.assContent || "";
    if (outputTab === "zh") return alignRes.zhSrt || "";
    if (outputTab === "en") return alignRes.enSrt || "";
    return alignRes.bilingualSrt || "";
  }, [alignRes, outputTab]);

  const handleCopyOutput = async () => {
    if (!currentOutputContent) return;
    try {
      await navigator.clipboard.writeText(currentOutputContent);
      toast.success("已复制到剪贴板");
    } catch {
      toast.error("复制失败，请手动选中复制");
    }
  };

  const handleDownloadOutput = () => {
    if (!currentOutputContent) return;
    const ext = outputTab === "ass" ? "ass" : "srt";
    const suffix = outputTab === "ass" ? "styled" : outputTab;
    downloadTextFile(`subtitle_${styleConfig.canvasWidth}x${styleConfig.canvasHeight}_${suffix}.${ext}`, currentOutputContent);
    toast.success(`已导出 .${ext} 字幕文件`);
  };

  return (
    <div className={s.root}>
      {/* ============================================================ 上半部：交互舞台 + 自由画幅与双行样式控制 */}
      <div className={s.studioGrid}>
        {/* -------------------------------------------- 左侧：实时交互式画幅与双行字幕预览舞台 */}
        <Panel
          title="实时画幅与双行高度预览舞台"
          icon={<MoveVertical />}
          subtitle={`${styleConfig.canvasWidth}×${styleConfig.canvasHeight} (${styleConfig.aspectRatio})`}
          actions={
            <Tooltip content="互换横竖屏宽高">
              <Button size="sm" variant="ghost" icon={<ArrowLeftRight />} onClick={handleSwapOrientation}>
                横竖互换
              </Button>
            </Tooltip>
          }
        >
          <div className={s.stageCard}>
            <div ref={viewportRef} className={s.stageViewport}>
              <div
                ref={canvasRef}
                className={s.stageCanvas}
                style={{ width: stageSize.width, height: stageSize.height }}
              >
                <div className={s.safeGuide} />
                <div className={s.centerAxisX} />
                <div className={s.centerAxisY} />
                <div className={s.stageHud}>
                  <span>
                    {styleConfig.aspectRatio} · {styleConfig.canvasWidth}×{styleConfig.canvasHeight}
                  </span>
                  <span>
                    {showLine2OnStage ? `ΔY ${heightDelta.toFixed(2)}` : `Y ${styleConfig.line1.posY.toFixed(2)}`}
                  </span>
                </div>

                {/* 拖动时显示实时水平参考线 */}
                {draggingLine && (
                  <div
                    className={s.dragGuideLine}
                    style={{ top: `${clamp(((1 - styleConfig[draggingLine].posY) / 2) * 100, 2, 98)}%` }}
                  />
                )}

                {/* 第一行独立拖拽字幕 */}
                {showLine1OnStage && (
                  <div
                    className={clsx(
                      s.subtitleItem,
                      activeLine === "line1" && s.subtitleItemActive,
                      draggingLine === "line1" && s.subtitleItemDragging
                    )}
                    style={buildSubtitlePreviewCss(
                      styleConfig.line1,
                      stageSize.width,
                      stageSize.height,
                      styleConfig.canvasWidth,
                      styleConfig.canvasHeight
                    )}
                    title="按住上下拖动以独立调整第一行垂直高度 posY（按住 Shift 可同时拖曳水平位置）"
                    onMouseDown={(e) => startDragLine("line1", e)}
                  >
                    <span className={clsx(s.linePill, activeLine === "line1" && s.linePillActive)}>
                      第一行 Y:{styleConfig.line1.posY.toFixed(2)} · {styleConfig.line1.fontSize}pt
                    </span>
                    {stageLine1Text}
                  </div>
                )}

                {/* 第二行独立拖拽字幕（明确独立高度，绝不与第一行绑定！） */}
                {showLine2OnStage && (
                  <div
                    className={clsx(
                      s.subtitleItem,
                      activeLine === "line2" && s.subtitleItemActive,
                      draggingLine === "line2" && s.subtitleItemDragging
                    )}
                    style={buildSubtitlePreviewCss(
                      styleConfig.line2,
                      stageSize.width,
                      stageSize.height,
                      styleConfig.canvasWidth,
                      styleConfig.canvasHeight
                    )}
                    title="按住上下拖动以独立调整第二行垂直高度 posY（与第一行完全解耦）"
                    onMouseDown={(e) => startDragLine("line2", e)}
                  >
                    <span className={clsx(s.linePill, activeLine === "line2" && s.linePillActive)}>
                      第二行 Y:{styleConfig.line2.posY.toFixed(2)} · {styleConfig.line2.fontSize}pt
                    </span>
                    {stageLine2Text}
                  </div>
                )}
              </div>
            </div>

            <div className={s.stageTip}>
              <span>鼠标按住预览中的第一行或第二行，可直接上下拖动独立改变垂直高度</span>
              <div className="hh-row hh-gap-1">
                <Button size="sm" variant="ghost" icon={<ArrowUpDown />} onClick={handleSwapLineHeights}>
                  互换两行高度
                </Button>
                <Button size="sm" variant="ghost" icon={<RotateCcw />} onClick={handleResetStyles}>
                  重置样式
                </Button>
              </div>
            </div>

            <FormGrid cols={2}>
              <Field label="第一行预览示例词">
                <Input size="sm" value={sampleL1} onChange={(e) => setSampleL1(e.target.value)} />
              </Field>
              <Field label="第二行预览示例词">
                <Input size="sm" value={sampleL2} onChange={(e) => setSampleL2(e.target.value)} />
              </Field>
            </FormGrid>
          </div>
        </Panel>

        {/* -------------------------------------------- 右侧：自由画幅比例 + 双行独立样式面板 */}
        <Panel
          title="自由画幅比例与双行独立字幕样式"
          icon={<Subtitles />}
          subtitle="第一行与第二行各自独立字体、字号、色彩与垂直高度"
          actions={
            onSaveToProject ? (
              <Button size="sm" variant="primary" icon={<Save />} loading={savingToProject} onClick={handleSaveToProjectClick}>
                同步到当前剪辑工程
              </Button>
            ) : undefined
          }
        >
          <div className={s.sectionStack}>
            {/* 1. 字幕模式 */}
            <Field label="字幕轨道模式">
              <Segmented
                value={mode}
                onChange={setMode}
                items={[
                  { value: "bilingual", label: "中英双语双轨 (bilingual)" },
                  { value: "zh_only", label: "纯中文单轨 (zh_only)" },
                  { value: "en_only", label: "纯英文单轨 (en_only)" },
                ]}
              />
            </Field>

            {/* 2. 自由画幅比例选择器 */}
            <Field label="自由画幅比例与分辨率" hint="支持全部主流比例与自定义偶数像素分辨率 (240~7680)">
              <div className={s.ratioGrid}>
                {ASPECT_RATIO_PRESETS.map((p) => {
                  const isActive = styleConfig.aspectRatio === p.value;
                  return (
                    <button
                      key={p.value}
                      type="button"
                      className={clsx(s.ratioBtn, isActive && s.ratioBtnActive)}
                      onClick={() => handleSelectAspectPreset(p.value)}
                    >
                      <span className={s.ratioBtnTitle}>{p.shortLabel}</span>
                      <span className={s.ratioBtnSub}>
                        {p.value === "custom" ? `${styleConfig.canvasWidth}×${styleConfig.canvasHeight}` : `${p.width}×${p.height}`}
                      </span>
                    </button>
                  );
                })}
              </div>
            </Field>

            {/* 自定义分辨率宽 × 高输入 */}
            <FormGrid cols={3}>
              <Field label="画布宽度 (px)" hint="偶数 240~7680">
                <Input
                  size="sm"
                  type="number"
                  min={240}
                  max={7680}
                  step={2}
                  mono
                  value={customWidthInput}
                  onChange={(e) => setCustomWidthInput(e.target.value)}
                  onBlur={() => commitCustomDimensions(customWidthInput, customHeightInput)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") commitCustomDimensions(customWidthInput, customHeightInput);
                  }}
                />
              </Field>
              <Field label="画布高度 (px)" hint="偶数 240~7680">
                <Input
                  size="sm"
                  type="number"
                  min={240}
                  max={7680}
                  step={2}
                  mono
                  value={customHeightInput}
                  onChange={(e) => setCustomHeightInput(e.target.value)}
                  onBlur={() => commitCustomDimensions(customWidthInput, customHeightInput)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") commitCustomDimensions(customWidthInput, customHeightInput);
                  }}
                />
              </Field>
              <Field label="应用自定义尺寸">
                <Button size="sm" block onClick={() => commitCustomDimensions(customWidthInput, customHeightInput)}>
                  应用 {customWidthInput}×{customHeightInput}
                </Button>
              </Field>
            </FormGrid>

            <Divider label="双行独立字幕样式（两行不同高度，互不绑定）" />

            {/* 两行状态对比总览卡片 */}
            <div className={s.lineSummaryRow}>
              <button
                type="button"
                className={clsx(s.lineSummaryCard, activeLine === "line1" && s.lineSummaryCardActive)}
                onClick={() => setActiveLine("line1")}
              >
                <div className={s.lineSummaryTitle}>
                  <span>第一行样式 (line1 · 主字幕)</span>
                  <Badge tone={activeLine === "line1" ? "accent" : "neutral"}>Y {styleConfig.line1.posY.toFixed(2)}</Badge>
                </div>
                <div className={s.lineSummaryMeta}>
                  {styleConfig.line1.fontFamily} · {styleConfig.line1.fontSize}pt · {styleConfig.line1.textColor}
                </div>
              </button>

              <button
                type="button"
                className={clsx(s.lineSummaryCard, activeLine === "line2" && s.lineSummaryCardActive)}
                onClick={() => setActiveLine("line2")}
              >
                <div className={s.lineSummaryTitle}>
                  <span>第二行样式 (line2 · 副字幕)</span>
                  <Badge tone={activeLine === "line2" ? "accent" : "neutral"}>Y {styleConfig.line2.posY.toFixed(2)}</Badge>
                </div>
                <div className={s.lineSummaryMeta}>
                  {styleConfig.line2.fontFamily} · {styleConfig.line2.fontSize}pt · {styleConfig.line2.textColor}
                </div>
              </button>
            </div>

            {/* 当前选中行的独立详细参数 */}
            <FormGrid cols={2}>
              <Field label="字体预设选择">
                <Select
                  size="sm"
                  value={isPresetFont ? currentLineStyle.fontFamily : "__custom__"}
                  options={FONT_SELECT_OPTIONS}
                  onChange={(e) => {
                    if (e.target.value !== "__custom__") {
                      updateLineStyle(activeLine, { fontFamily: e.target.value });
                    }
                  }}
                />
              </Field>
              <Field label="自由字体名（可手输任意系统字体）">
                <Input
                  size="sm"
                  value={currentLineStyle.fontFamily}
                  onChange={(e) => updateLineStyle(activeLine, { fontFamily: e.target.value })}
                  placeholder="如：思源黑体 / Arial / PingFang SC"
                />
              </Field>
            </FormGrid>

            <FormGrid cols={2}>
              <Field label="独立垂直高度 posY (-1.0 底部 ~ +1.0 顶部)" hint={activeLine === "line1" ? "默认 -0.58，与第二行独立" : "默认 -0.76，与第一行独立"}>
                <div className={s.sliderRow}>
                  <input
                    className={s.rangeInput}
                    type="range"
                    min={-1}
                    max={1}
                    step={0.01}
                    value={currentLineStyle.posY}
                    onChange={(e) => updateLineStyle(activeLine, { posY: round2(Number(e.target.value)) })}
                  />
                  <Input
                    size="sm"
                    type="number"
                    min={-1}
                    max={1}
                    step={0.02}
                    mono
                    className={s.numInput}
                    value={currentLineStyle.posY}
                    onChange={(e) => updateLineStyle(activeLine, { posY: clamp(Number(e.target.value || 0), -1, 1) })}
                  />
                </div>
              </Field>

              <Field label="水平位置 posX (-1.0 最左 ~ +1.0 最右)" hint="0.0 为水平居中">
                <div className={s.sliderRow}>
                  <input
                    className={s.rangeInput}
                    type="range"
                    min={-1}
                    max={1}
                    step={0.01}
                    value={currentLineStyle.posX}
                    onChange={(e) => updateLineStyle(activeLine, { posX: round2(Number(e.target.value)) })}
                  />
                  <Input
                    size="sm"
                    type="number"
                    min={-1}
                    max={1}
                    step={0.02}
                    mono
                    className={s.numInput}
                    value={currentLineStyle.posX}
                    onChange={(e) => updateLineStyle(activeLine, { posX: clamp(Number(e.target.value || 0), -1, 1) })}
                  />
                </div>
              </Field>
            </FormGrid>

            <FormGrid cols={3}>
              <Field label="字号高度 (fontSize)" hint={activeLine === "line1" ? "默认 13" : "默认 9.5"}>
                <div className={s.sliderRow}>
                  <input
                    className={s.rangeInput}
                    type="range"
                    min={4}
                    max={48}
                    step={0.5}
                    value={currentLineStyle.fontSize}
                    onChange={(e) => updateLineStyle(activeLine, { fontSize: Number(e.target.value) })}
                  />
                  <Input
                    size="sm"
                    type="number"
                    min={1}
                    max={200}
                    step={0.5}
                    mono
                    className={s.numInput}
                    value={currentLineStyle.fontSize}
                    onChange={(e) => updateLineStyle(activeLine, { fontSize: clamp(Number(e.target.value || 10), 1, 200) })}
                  />
                </div>
              </Field>

              <Field label="行高 (lineHeight)">
                <Input
                  size="sm"
                  type="number"
                  min={0.5}
                  max={5}
                  step={0.05}
                  mono
                  value={currentLineStyle.lineHeight}
                  onChange={(e) => updateLineStyle(activeLine, { lineHeight: clamp(Number(e.target.value || 1.2), 0.5, 5) })}
                />
              </Field>

              <Field label="字形风格">
                <div className="hh-row hh-gap-1">
                  <Button
                    size="sm"
                    variant={currentLineStyle.bold ? "primary" : "secondary"}
                    icon={<Bold />}
                    onClick={() => updateLineStyle(activeLine, { bold: !currentLineStyle.bold })}
                  >
                    粗体
                  </Button>
                  <Button
                    size="sm"
                    variant={currentLineStyle.italic ? "primary" : "secondary"}
                    icon={<Italic />}
                    onClick={() => updateLineStyle(activeLine, { italic: !currentLineStyle.italic })}
                  >
                    斜体
                  </Button>
                </div>
              </Field>
            </FormGrid>

            <FormGrid cols={3}>
              <Field label="字幕文字颜色">
                <div className={s.colorRow}>
                  <input
                    className={s.colorPicker}
                    type="color"
                    value={currentLineStyle.textColor}
                    onChange={(e) => updateLineStyle(activeLine, { textColor: e.target.value.toUpperCase() })}
                  />
                  <Input
                    size="sm"
                    mono
                    value={currentLineStyle.textColor}
                    onChange={(e) => updateLineStyle(activeLine, { textColor: e.target.value })}
                  />
                </div>
              </Field>

              <Field label="描边颜色与描边宽">
                <div className={s.colorRow}>
                  <input
                    className={s.colorPicker}
                    type="color"
                    value={currentLineStyle.strokeColor}
                    onChange={(e) => updateLineStyle(activeLine, { strokeColor: e.target.value.toUpperCase() })}
                  />
                  <Input
                    size="sm"
                    type="number"
                    min={0}
                    max={20}
                    step={0.1}
                    mono
                    value={currentLineStyle.strokeWidth}
                    onChange={(e) => updateLineStyle(activeLine, { strokeWidth: clamp(Number(e.target.value || 0), 0, 20) })}
                  />
                </div>
              </Field>

              <Field label={`底色与不透明度 (${Math.round(currentLineStyle.backgroundAlpha * 100)}%)`}>
                <div className={s.colorRow}>
                  <input
                    className={s.colorPicker}
                    type="color"
                    value={currentLineStyle.backgroundColor}
                    onChange={(e) => updateLineStyle(activeLine, { backgroundColor: e.target.value.toUpperCase() })}
                  />
                  <input
                    className={s.rangeInput}
                    type="range"
                    min={0}
                    max={1}
                    step={0.05}
                    value={currentLineStyle.backgroundAlpha}
                    onChange={(e) => updateLineStyle(activeLine, { backgroundAlpha: round2(Number(e.target.value)) })}
                  />
                </div>
              </Field>
            </FormGrid>
          </div>
        </Panel>
      </div>

      {/* ============================================================ 下半部：字幕对齐、CPS 质检与 ASS/SRT 导出工作台 */}
      {showAlignWorkbench && (
        <Panel
          title="自由字幕对齐、CPS 质检与 ASS / SRT 样式生成"
          icon={<Sparkles />}
          subtitle="默认严格保留原字幕换行，支持纯中文 / 纯英文 / 中英双语精准漂移对齐"
          actions={
            <div className="hh-row hh-gap-2">
              <Button
                size="sm"
                variant="ghost"
                icon={<FileText />}
                onClick={() => {
                  setZhContent(SAMPLE_ZH_SRT);
                  setEnContent(SAMPLE_EN_SRT);
                  toast.info("已载入示例双语 SRT 字幕");
                }}
              >
                载入示例字幕
              </Button>
              <Button size="sm" variant="primary" icon={<Sparkles />} loading={task.isBusy("align")} onClick={runAlignSubtitles}>
                执行字幕对齐与样式生成
              </Button>
            </div>
          }
        >
          <div className={s.sectionStack}>
            <TaskStatusPanel task={task} />

            {/* 字幕输入区 */}
            <FormGrid cols={mode === "bilingual" ? 2 : 2}>
              {mode !== "en_only" && (
                <Field
                  label="第一行 / 中文字幕内容 (SRT / ASS / VTT)"
                  hint="支持直接粘贴或导入本地文件"
                  style={mode === "zh_only" ? { gridColumn: "1 / -1" } : undefined}
                >
                  <div className="hh-col hh-gap-2">
                    <div className="hh-row hh-between hh-gap-2">
                      <span className="hh-xs hh-muted">严格保留原始换行，除非下方手动开启折行</span>
                      <label className="hh-btn hh-btn--sm hh-btn--ghost" style={{ cursor: "pointer" }}>
                        <Upload size={13} />
                        读取本地中文文件
                        <input
                          type="file"
                          hidden
                          accept=".srt,.ass,.ssa,.vtt,.txt"
                          onChange={(e) => {
                            readLocalSubtitleFile("zh", e.target.files?.[0]);
                            e.target.value = "";
                          }}
                        />
                      </label>
                    </div>
                    <Textarea
                      rows={6}
                      mono
                      value={zhContent}
                      onChange={(e) => setZhContent(e.target.value)}
                      placeholder="粘贴中文 SRT / ASS / VTT 字幕内容…"
                    />
                  </div>
                </Field>
              )}

              {mode !== "zh_only" && (
                <Field
                  label="第二行 / 英文字幕内容 (SRT / ASS / VTT)"
                  hint="支持直接粘贴或导入本地文件"
                  style={mode === "en_only" ? { gridColumn: "1 / -1" } : undefined}
                >
                  <div className="hh-col hh-gap-2">
                    <div className="hh-row hh-between hh-gap-2">
                      <span className="hh-xs hh-muted">支持自动时间漂移校准与 1:N / N:1 对齐</span>
                      <label className="hh-btn hh-btn--sm hh-btn--ghost" style={{ cursor: "pointer" }}>
                        <Upload size={13} />
                        读取本地英文文件
                        <input
                          type="file"
                          hidden
                          accept=".srt,.ass,.ssa,.vtt,.txt"
                          onChange={(e) => {
                            readLocalSubtitleFile("en", e.target.files?.[0]);
                            e.target.value = "";
                          }}
                        />
                      </label>
                    </div>
                    <Textarea
                      rows={6}
                      mono
                      value={enContent}
                      onChange={(e) => setEnContent(e.target.value)}
                      placeholder="粘贴英文 SRT / ASS / VTT 字幕内容…"
                    />
                  </div>
                </Field>
              )}
            </FormGrid>

            {/* 严格默认关闭折行选项 + 对齐策略选项 */}
            <div className={s.wrapBar}>
              <Checkbox
                label="可选：手动按字数折行（默认关闭，保留原字幕换行）"
                checked={enableAutoLineWrap}
                onChange={setEnableAutoLineWrap}
              />
              {enableAutoLineWrap && (
                <div className="hh-row hh-gap-2" style={{ alignItems: "center" }}>
                  <span className="hh-xs hh-muted">每行最大字数：</span>
                  <Input
                    size="sm"
                    type="number"
                    min={4}
                    max={80}
                    mono
                    style={{ width: 76 }}
                    value={maxCharsPerLine}
                    onChange={(e) => setMaxCharsPerLine(e.target.value)}
                  />
                </div>
              )}
              <Switch label="去标点与小数点口语转写" checked={stripPunctuation} onChange={setStripPunctuation} />
              <Switch label="剪映导出拆分中英独立双轨" checked={separateJianyingTracks} onChange={setSeparateJianyingTracks} />
              {projectId && (
                <Checkbox
                  label="对齐后同步写入当前花花剪辑时间线"
                  checked={applyToProject}
                  onChange={setApplyToProject}
                />
              )}
            </div>

            {/* 对齐与质检结果区 */}
            {alignRes && (
              <>
                <Divider label="对齐结果、CPS 质检与 ASS / SRT 成品" />

                <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(145px, 1fr))", gap: 10 }}>
                  <StatCard label="解析模式" value={alignRes.resolvedMode} hint={`画幅 ${alignRes.resolvedWidth}×${alignRes.resolvedHeight}`} />
                  <StatCard label="有效字幕条数" value={alignRes.stats?.alignedPairs ?? alignRes.items.length} hint={`双语匹配 ${alignRes.stats?.matchedBothCount ?? 0} 条`} />
                  <StatCard
                    label="CPS / 置信度复核"
                    value={alignRes.stats?.needsReviewCount ?? 0}
                    hint={alignRes.stats?.needsReviewCount ? "请核对标黄条目" : "全部通过质检"}
                  />
                  <StatCard
                    label="自动漂移校准"
                    value={`${alignRes.estimatedOffsetMs ?? 0} ms`}
                    hint={`均置信度 ${((alignRes.stats?.avgConfidence ?? 1) * 100).toFixed(0)}%`}
                  />
                </div>

                {alignRes.stats?.needsReviewCount === 0 && (
                  <Alert tone="success" icon={<CheckCircle2 />} title="字幕对齐与阅读语速 (CPS) 质检全部通过">
                    点击下方任意字幕条目可实时投影到上方预览舞台，查看双行独立高度与样式效果。
                  </Alert>
                )}

                <Table
                  compact
                  data={alignRes.items || []}
                  rowKey={(it) => String(it.index)}
                  onRowClick={(it) => {
                    if (it.line1Text || it.zhText) setSampleL1(it.line1Text || it.zhText);
                    if (it.line2Text || it.enText) setSampleL2(it.line2Text || it.enText);
                    toast.info(`已将第 #${it.index} 条字幕投影至上方预览舞台`);
                  }}
                  empty="暂无对齐结果"
                  columns={[
                    { key: "idx", title: "#", width: 46, numeric: true, render: (it) => <span className="hh-mono">#{it.index}</span> },
                    {
                      key: "time",
                      title: "时间区间",
                      width: 175,
                      render: (it) => (
                        <span className="hh-mono hh-xs">
                          {fmtMsToSrtTime(it.startMs)} → {fmtMsToSrtTime(it.endMs)}
                        </span>
                      ),
                    },
                    {
                      key: "lines",
                      title: "第一行 / 第二行内容",
                      render: (it) => (
                        <div className="hh-col" style={{ gap: 2 }}>
                          {(it.line1Text || it.zhText) && <div className="hh-strong">{it.line1Text || it.zhText}</div>}
                          {(it.line2Text || it.enText) && <div className="hh-xs hh-muted">{it.line2Text || it.enText}</div>}
                        </div>
                      ),
                    },
                    {
                      key: "cps",
                      title: "CPS 语速",
                      width: 120,
                      render: (it) => (
                        <div className="hh-row hh-gap-1" style={{ flexWrap: "wrap" }}>
                          {it.zhCps > 0 && <Badge tone={it.zhCps > 16 ? "warning" : "neutral"}>中 {it.zhCps.toFixed(1)}</Badge>}
                          {it.enCps > 0 && <Badge tone={it.enCps > 24 ? "warning" : "neutral"}>英 {it.enCps.toFixed(1)}</Badge>}
                        </div>
                      ),
                    },
                    {
                      key: "status",
                      title: "质检状态",
                      width: 145,
                      render: (it) =>
                        it.needsReview ? (
                          <Tooltip content={(it.reviewReasons || []).join("；") || "请核对语速或对齐置信度"}>
                            <Badge tone="warning">待复核 · {(it.reviewReasons || [])[0] || it.matchKind}</Badge>
                          </Tooltip>
                        ) : (
                          <Badge tone="success">通过 · {it.matchKind}</Badge>
                        ),
                    },
                  ]}
                />

                {/* ASS / SRT 输出预览 + 一键复制下载 */}
                <div className="hh-col hh-gap-2">
                  <Tabs
                    value={outputTab}
                    onChange={setOutputTab}
                    items={[
                      { value: "ass", label: "ASS 样式字幕 (含双行独立高度与画幅)" },
                      { value: "bilingual", label: "双语 SRT" },
                      { value: "zh", label: "纯中文 SRT" },
                      { value: "en", label: "纯英文 SRT" },
                    ]}
                    trailing={
                      <div className="hh-row hh-gap-1">
                        <Button size="sm" variant="secondary" icon={<Copy />} disabled={!currentOutputContent} onClick={handleCopyOutput}>
                          一键复制
                        </Button>
                        <Button size="sm" variant="soft" icon={<Download />} disabled={!currentOutputContent} onClick={handleDownloadOutput}>
                          下载 .{outputTab === "ass" ? "ass" : "srt"}
                        </Button>
                      </div>
                    }
                  />
                  <pre className={s.codePreview}>
                    {currentOutputContent || "（当前模式下此轨无输出内容）"}
                  </pre>
                </div>
              </>
            )}
          </div>
        </Panel>
      )}
    </div>
  );
}
