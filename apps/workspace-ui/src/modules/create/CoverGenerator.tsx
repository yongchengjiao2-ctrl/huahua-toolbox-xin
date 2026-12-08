import { useCallback, useEffect, useState } from "react";
import {
  Brush,
  CheckCircle2,
  Code2,
  Download,
  FolderOpen,
  Image as ImageIcon,
  Layers,
  RefreshCw,
  Sparkles,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg, qs } from "@/core/api";
import { isInDesktopShell, openInExplorer } from "@/core/desktop";
import {
  Alert,
  Badge,
  Button,
  Card,
  Dialog,
  Field,
  Input,
  Page,
  PageHeader,
  Panel,
  PathPicker,
  Progress,
  Select,
  Tabs,
  Textarea,
  toast,
} from "@/ui";
import {
  Advanced,
  GenerationPanel,
  RunBar,
  Workbench,
  downloadText,
  safeName,
  useGeneration,
  useSessionState,
} from "./shared";
import s from "./create.module.css";

interface PhotoshopProbeResult {
  detected: boolean;
  executablePath: string;
  version: string;
  source: string;
  ffmpegFallbackAvailable: boolean;
  localMode: boolean;
}

interface CoverBatchJob {
  jobId: string;
  status: "running" | "completed" | "failed" | string;
  engineUsed: "adobe_photoshop" | "builtin_jpg_fallback" | string;
  statusMessage: string;
  errorMessage?: string;
  psdPath?: string;
  outputDir: string;
  jsxPath?: string;
  photoshopPath?: string;
  totalCount: number;
  completedCount: number;
  outputFiles: string[];
  jsxScript?: string;
}

interface CoverPoster {
  episode: number;
  aspectRatio: string;
  width: number;
  height: number;
  svgMarkup: string;
  pngDataUri?: string;
  pngDataURI?: string;
}

interface CoverResult {
  dramaTitle: string;
  aspectRatio: string;
  posters: CoverPoster[];
  photoshopJsx: string;
}

interface PsDraft {
  psdPath: string;
  outputDir: string;
  photoshopExePath: string;
  layerName: string;
  episodeStart: string;
  episodeEnd: string;
  digits: string;
  quality: string;
  filePrefix: string;
  episodeFormat: string;
  smartObjectLayer: string;
  smartObjectImagePath: string;
  extraTitleLayer: string;
  extraTitleValue: string;
  fallbackPalette: string;
  fallbackRatio: string;
}

interface PreviewDraft {
  title: string;
  sub: string;
  tagBadge: string;
  ratio: string;
  palette: string;
  start: string;
  end: string;
  prompt: string;
}

function svgToDataUrl(svg: string): string {
  return "data:image/svg+xml;charset=utf-8," + encodeURIComponent(svg || "");
}

export default function CoverGenerator({ tool }: ToolPageProps) {
  const inShell = isInDesktopShell();
  const [activeTab, setActiveTab] = useState<"photoshop" | "vector">("photoshop");

  const [psProbe, setPsProbe] = useState<PhotoshopProbeResult | null>(null);
  const [probingPs, setProbingPs] = useState(true);
  const [psJob, setPsJob] = useState<CoverBatchJob | null>(null);
  const [runningPs, setRunningPs] = useState(false);

  const [psDraft, setPsDraft] = useSessionState<PsDraft>("cover:psDraft", {
    psdPath: "",
    outputDir: "",
    photoshopExePath: "",
    layerName: "集数",
    episodeStart: "1",
    episodeEnd: "30",
    digits: "2",
    quality: "100",
    filePrefix: "",
    episodeFormat: "",
    smartObjectLayer: "",
    smartObjectImagePath: "",
    extraTitleLayer: "剧名",
    extraTitleValue: "",
    fallbackPalette: "jade_wuxia",
    fallbackRatio: "9:16",
  });

  const [previewDraft, setPreviewDraft] = useSessionState<PreviewDraft>("cover:draft:v2", {
    title: "",
    sub: "",
    tagBadge: "",
    ratio: "9:16",
    palette: "jade_wuxia",
    start: "1",
    end: "3",
    prompt: "",
  });

  const gen = useGeneration<CoverResult>("cover");
  const [previewPoster, setPreviewPoster] = useState<CoverPoster | null>(null);

  const patchPs = (p: Partial<PsDraft>) => setPsDraft((prev) => ({ ...prev, ...p }));
  const patchPreview = (p: Partial<PreviewDraft>) => setPreviewDraft((prev) => ({ ...prev, ...p }));

  const probePhotoshop = useCallback(
    async (overridePath?: string) => {
      setProbingPs(true);
      try {
        const res = await api.get<PhotoshopProbeResult>(
          `/api/v1/creation/covers/photoshop/probe${qs({ path: overridePath || psDraft.photoshopExePath })}`,
          { skipAuthPrompt: true, skipLicensePrompt: true }
        );
        setPsProbe(res);
        if (res.detected && res.executablePath && !psDraft.photoshopExePath) {
          setPsDraft((prev) => (prev.photoshopExePath ? prev : { ...prev, photoshopExePath: res.executablePath }));
        }
      } catch {
        setPsProbe(null);
      } finally {
        setProbingPs(false);
      }
    },
    [psDraft.photoshopExePath, setPsDraft]
  );

  useEffect(() => {
    void probePhotoshop();
  }, []);

  // Poll Photoshop ExtendScript batch progress (.meow_generation_status.txt / .meow_generation_done.txt)
  useEffect(() => {
    if (!psJob || psJob.status !== "running") return;
    const timer = window.setInterval(async () => {
      try {
        const res = await api.get<{ job: CoverBatchJob }>(
          `/api/v1/creation/covers/photoshop/job${qs({ jobId: psJob.jobId })}`,
          { skipAuthPrompt: true, skipLicensePrompt: true }
        );
        if (res.job) {
          setPsJob(res.job);
          if (res.job.status === "completed") {
            toast.success(res.job.statusMessage || "Photoshop 批量封面生成完成！");
          } else if (res.job.status === "failed") {
            toast.error(res.job.errorMessage || "Photoshop 批量出图失败");
          }
        }
      } catch {
        /* ignore transient poll error */
      }
    }, 800);
    return () => window.clearInterval(timer);
  }, [psJob]);

  const handleRunPhotoshopBatch = async (useBuiltinFallback: boolean) => {
    if (!psDraft.outputDir.trim()) {
      toast.warning("请先选择封面 JPG 输出文件夹");
      return;
    }
    if (!useBuiltinFallback && !psDraft.psdPath.trim()) {
      toast.warning("请先选择包含文字图层的 PSD 母版文件");
      return;
    }
    const epStart = Math.max(1, Number(psDraft.episodeStart || 1));
    const epEnd = Math.max(epStart, Number(psDraft.episodeEnd || epStart));
    const extraTextLayers: Record<string, string> = {};
    if (psDraft.extraTitleLayer.trim() && psDraft.extraTitleValue.trim()) {
      extraTextLayers[psDraft.extraTitleLayer.trim()] = psDraft.extraTitleValue.trim();
    }

    setRunningPs(true);
    try {
      const res = await api.post<{ job: CoverBatchJob }>("/api/v1/creation/covers/photoshop/batch", {
        psdPath: psDraft.psdPath.trim(),
        outputDir: psDraft.outputDir.trim(),
        photoshopExePath: psDraft.photoshopExePath.trim() || undefined,
        layerName: psDraft.layerName.trim() || "集数",
        extraTextLayers,
        smartObjectLayer: psDraft.smartObjectLayer.trim() || undefined,
        smartObjectImagePath: psDraft.smartObjectImagePath.trim() || undefined,
        episodeStart: epStart,
        episodeEnd: epEnd,
        digits: Math.max(1, Math.min(6, Number(psDraft.digits || 2))),
        episodeFormat: psDraft.episodeFormat.trim(),
        filePrefix: psDraft.filePrefix.trim(),
        quality: Math.max(10, Math.min(100, Number(psDraft.quality || 100))),
        useBuiltinFallback,
        palette: psDraft.fallbackPalette,
        aspectRatio: psDraft.fallbackRatio,
      });
      if (res.job) {
        setPsJob(res.job);
        if (res.job.status === "completed") {
          toast.success(res.job.statusMessage);
        } else {
          toast.info("已静默启动 Adobe Photoshop 执行 .jsx 批量导出…");
        }
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setRunningPs(false);
    }
  };

  const handleGenerateVectorPreview = async () => {
    if (!previewDraft.title.trim()) {
      toast.warning("请先填写剧名大字");
      return;
    }
    const epStart = Math.max(1, Number(previewDraft.start || 1));
    const epEnd = Math.max(epStart, Number(previewDraft.end || epStart));
    const res = await gen.run(() =>
      api.post<CoverResult>("/api/v1/creation/covers/generate", {
        dramaTitle: previewDraft.title.trim(),
        subtitle: previewDraft.sub.trim(),
        tagBadge: previewDraft.tagBadge.trim() || undefined,
        aspectRatio: previewDraft.ratio,
        palette: previewDraft.palette,
        episodeStart: epStart,
        episodeEnd: epEnd,
        visualPrompt: previewDraft.prompt.trim(),
      })
    );
    if (res) {
      toast.success(`已生成 ${res.posters?.length || 0} 张矢量预览及 ExtendScript 脚本（0 积分）`);
    }
  };

  const r = gen.result;
  const pct = psJob && psJob.totalCount > 0 ? Math.min(100, Math.round((psJob.completedCount / psJob.totalCount) * 100)) : 0;

  return (
    <Page className={s.cq}>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="真实探测本机 Adobe Photoshop，生成静默 ExtendScript (.jsx) 自动替换 PSD 文字图层/智能对象并批量导出高画质 JPG；无 PS 时提供透明内置 JPG 合成备选"
        badge={
          <Badge tone={psProbe?.detected ? "success" : "warning"} dot>
            {probingPs ? "正在探测本机 Photoshop…" : psProbe?.detected ? `${psProbe.version} 已就绪` : "未检测到本机 Photoshop（可使用内置 JPG 备选）"}
          </Badge>
        }
        actions={
          <Button icon={<RefreshCw size={14} />} loading={probingPs} onClick={() => void probePhotoshop()}>
            重新探测 Photoshop
          </Button>
        }
      />

      <Tabs
        value={activeTab}
        onChange={setActiveTab}
        items={[
          { value: "photoshop", label: "Adobe Photoshop 真实 PSD 批量出图", icon: <Layers size={14} /> },
          { value: "vector", label: "矢量海报快速预览 & .jsx 导出", icon: <ImageIcon size={14} /> },
        ]}
      />

      {activeTab === "photoshop" ? (
        <div className="hh-col hh-gap-4" style={{ marginTop: 14 }}>
          <Card variant="accent" padding="default">
            <div className="hh-between hh-row-wrap hh-gap-3">
              <div className="hh-col hh-gap-1" style={{ flex: "1 1 360px", minWidth: 0 }}>
                <div className="hh-row-wrap hh-gap-2">
                  <strong style={{ fontSize: "var(--fs-14)" }}>本机 Adobe Photoshop 探测状态</strong>
                  <Badge tone={psProbe?.detected ? "success" : "warning"}>
                    {psProbe?.detected ? `已探测：${psProbe.version}` : "未安装 / 未指定"}
                  </Badge>
                </div>
                {psProbe?.executablePath ? (
                  <div className="hh-xs hh-subtle hh-mono hh-ellipsis" title={psProbe.executablePath}>
                    程序路径：{psProbe.executablePath}（来源：{psProbe.source}）
                  </div>
                ) : (
                  <div className="hh-small hh-muted">
                    可在下方手动选择 Photoshop.exe，或直接点击「内置引擎快速导出 JPG」无需 PS 也能批量生成真实 JPG 封面。
                  </div>
                )}
              </div>
              {psDraft.outputDir && inShell && (
                <Button size="sm" icon={<FolderOpen size={14} />} onClick={() => void openInExplorer(psDraft.outputDir, false)}>
                  打开输出文件夹
                </Button>
              )}
            </div>
          </Card>

          <Workbench
            wide
            input={
              <Panel
                title="PSD 母版与批量出图参数（全部采用原生路径选择）"
                icon={<Brush />}
                footer={
                  <RunBar hint={<Badge tone="success">本机离线出图 · 0 积分</Badge>}>
                    <Button
                      icon={<ImageIcon size={14} />}
                      loading={runningPs}
                      onClick={() => void handleRunPhotoshopBatch(true)}
                    >
                      内置引擎导出 JPG（免 PS 备选）
                    </Button>
                    <Button
                      variant="primary"
                      icon={<Sparkles size={14} />}
                      loading={runningPs}
                      disabled={!psProbe?.detected && !psDraft.photoshopExePath.trim()}
                      onClick={() => void handleRunPhotoshopBatch(false)}
                    >
                      直调 Photoshop 静默批量出图
                    </Button>
                  </RunBar>
                }
              >
                <div className={s.formCol}>
                  <Field label="PSD 母版模板文件" required hint="选择包含集数文字图层的 .psd 文件">
                    <PathPicker
                      mode="file"
                      value={psDraft.psdPath}
                      onChange={(v) => patchPs({ psdPath: v })}
                      filters={[{ name: "Photoshop 模板", extensions: ["psd", "psb"] }]}
                      title="选择剧集封面 PSD 模板"
                      placeholder="选择本地 .psd 模板绝对路径…"
                    />
                  </Field>

                  <Field label="JPG 输出文件夹" required hint="批量导出的 01.jpg, 02.jpg ... 将保存到这里">
                    <PathPicker
                      mode="folder"
                      value={psDraft.outputDir}
                      onChange={(v) => patchPs({ outputDir: v })}
                      title="选择封面 JPG 输出文件夹"
                      placeholder="选择批量封面输出目录…"
                    />
                  </Field>

                  <Field label="Adobe Photoshop.exe 路径" hint="自动探测结果可在此覆盖，支持手动指定任意版本 Photoshop.exe">
                    <PathPicker
                      mode="file"
                      value={psDraft.photoshopExePath}
                      onChange={(v) => {
                        patchPs({ photoshopExePath: v });
                        if (v) void probePhotoshop(v);
                      }}
                      filters={[{ name: "Photoshop 程序", extensions: ["exe"] }]}
                      title="选择 Photoshop.exe"
                      placeholder="例如 F:\\文件\\ps\\Adobe Photoshop 2025\\Photoshop.exe"
                    />
                  </Field>

                  <div className={s.formRow}>
                    <Field label="集数文字图层名">
                      <Input value={psDraft.layerName} onChange={(e) => patchPs({ layerName: e.target.value })} placeholder="集数" />
                    </Field>
                    <Field label="起始集">
                      <Input type="number" min={1} max={9999} value={psDraft.episodeStart} onChange={(e) => patchPs({ episodeStart: e.target.value })} />
                    </Field>
                    <Field label="结束集">
                      <Input type="number" min={1} max={9999} value={psDraft.episodeEnd} onChange={(e) => patchPs({ episodeEnd: e.target.value })} />
                    </Field>
                    <Field label="补零位数">
                      <Input type="number" min={1} max={6} value={psDraft.digits} onChange={(e) => patchPs({ digits: e.target.value })} />
                    </Field>
                  </div>

                  <Advanced title="高级选项：智能对象换图、额外文字图层、文件名与画质">
                    <div className={s.formRow}>
                      <Field label="集数文本模板（留空为纯数字，如 第{ep}集）">
                        <Input value={psDraft.episodeFormat} onChange={(e) => patchPs({ episodeFormat: e.target.value })} placeholder="留空输出 01，或填 第{ep}集" />
                      </Field>
                      <Field label="输出文件前缀（可选）">
                        <Input value={psDraft.filePrefix} onChange={(e) => patchPs({ filePrefix: e.target.value })} placeholder="例如 断魂刀" />
                      </Field>
                      <Field label="JPEG 画质 (10~100)">
                        <Input type="number" min={10} max={100} value={psDraft.quality} onChange={(e) => patchPs({ quality: e.target.value })} />
                      </Field>
                    </div>
                    <div className={s.formRow}>
                      <Field label="额外替换文字图层名（可选）">
                        <Input value={psDraft.extraTitleLayer} onChange={(e) => patchPs({ extraTitleLayer: e.target.value })} placeholder="剧名" />
                      </Field>
                      <Field label="额外图层替换内容（可选）">
                        <Input value={psDraft.extraTitleValue} onChange={(e) => patchPs({ extraTitleValue: e.target.value })} placeholder="留空保持 PSD 原字" />
                      </Field>
                    </div>
                    <Field label="智能对象图层名称（可选）">
                      <Input value={psDraft.smartObjectLayer} onChange={(e) => patchPs({ smartObjectLayer: e.target.value })} placeholder="如：主视觉背景" />
                    </Field>
                    <Field label="智能对象替换底图（可选）">
                      <PathPicker
                        mode="file"
                        value={psDraft.smartObjectImagePath}
                        onChange={(v) => patchPs({ smartObjectImagePath: v })}
                        filters={[{ name: "图片文件", extensions: ["png", "jpg", "jpeg", "webp", "psd"] }]}
                        title="选择替换智能对象的底图"
                      />
                    </Field>
                  </Advanced>
                </div>
              </Panel>
            }
            output={
              <Panel
                title="批量出图实时进度与脚本日志"
                icon={<Code2 />}
                subtitle={psJob ? `任务 ${psJob.jobId} · ${psJob.engineUsed === "adobe_photoshop" ? "Adobe Photoshop 真内核" : "内置 Go JPG 备选引擎"}` : "等待发起出图任务"}
                actions={
                  psJob?.jsxScript ? (
                    <Button
                      size="sm"
                      icon={<Download size={13} />}
                      onClick={() => downloadText(psJob.jsxScript || "", "huahua_cover_batch.jsx", "text/javascript;charset=utf-8")}
                    >
                      下载 .jsx 脚本
                    </Button>
                  ) : undefined
                }
              >
                {!psJob ? (
                  <Alert tone="info" title="准备就绪">
                    选择 PSD 模板和输出文件夹后点击「直调 Photoshop 静默批量出图」，工具会自动写入 UTF-8 BOM ExtendScript `.jsx` 并调用 `Photoshop.exe -r` 静默导出高画质 JPG；无 PS 环境可一键使用「内置引擎导出 JPG」。
                  </Alert>
                ) : (
                  <div className={s.formCol}>
                    <div className="hh-row-wrap hh-gap-2">
                      <Badge tone={psJob.status === "completed" ? "success" : psJob.status === "failed" ? "danger" : "accent"}>
                        {psJob.status === "completed" ? "已完成" : psJob.status === "failed" ? "执行失败" : "正在出图…"}
                      </Badge>
                      <span className="hh-strong">{psJob.statusMessage}</span>
                    </div>

                    <Progress value={pct} />

                    {psJob.errorMessage && (
                      <Alert tone="danger" title="错误详情">
                        {psJob.errorMessage}
                      </Alert>
                    )}

                    {psJob.outputFiles && psJob.outputFiles.length > 0 && (
                      <div className={s.resultCard}>
                        <div className={s.resultHead}>
                          <CheckCircle2 size={15} style={{ color: "var(--success)" }} />
                          <span className={s.resultTitle}>已导出 {psJob.outputFiles.length} 张封面 JPG</span>
                          {inShell && (
                            <Button size="sm" variant="soft" icon={<FolderOpen size={13} />} onClick={() => void openInExplorer(psJob.outputDir, false)}>
                              打开文件夹
                            </Button>
                          )}
                        </div>
                        <div className="hh-xs hh-mono hh-muted" style={{ maxHeight: 220, overflow: "auto", lineHeight: 1.7 }}>
                          {psJob.outputFiles.map((f) => (
                            <div key={f}>{f}</div>
                          ))}
                        </div>
                      </div>
                    )}

                    {psJob.jsxScript && (
                      <Advanced title="查看本次生成的真实 Photoshop ExtendScript (.jsx)" defaultOpen={false}>
                        <pre className={s.prompt} style={{ maxHeight: 280 }}>
                          {psJob.jsxScript}
                        </pre>
                      </Advanced>
                    )}
                  </div>
                )}
              </Panel>
            }
          />
        </div>
      ) : (
        <div style={{ marginTop: 14 }}>
          <Workbench
            input={
              <Panel
                title="矢量海报快速排版配置"
                icon={<Brush />}
                footer={
                  <RunBar hint={<Badge tone="success">本地离线排版 · 0 积分</Badge>}>
                    <Button variant="primary" icon={<Sparkles size={14} />} loading={gen.running} onClick={handleGenerateVectorPreview}>
                      生成预览海报与 .jsx
                    </Button>
                  </RunBar>
                }
              >
                <div className={s.formCol}>
                  <Field label="剧名大字" required>
                    <Input
                      value={previewDraft.title}
                      onChange={(e) => patchPreview({ title: e.target.value })}
                      placeholder="输入短剧主标题，如：星河战神"
                    />
                  </Field>
                  <Field label="副标题">
                    <Input
                      value={previewDraft.sub}
                      onChange={(e) => patchPreview({ sub: e.target.value })}
                      placeholder="输入副标题或核心爽点文案（可选）"
                    />
                  </Field>
                  <div className={s.formRow}>
                    <Field label="画幅比例">
                      <Select
                        value={previewDraft.ratio}
                        onChange={(e) => patchPreview({ ratio: e.target.value })}
                        options={[
                          { value: "9:16", label: "9:16 竖屏" },
                          { value: "16:9", label: "16:9 横屏" },
                          { value: "4:5", label: "4:5 海报" },
                        ]}
                      />
                    </Field>
                    <Field label="配色方案">
                      <Select
                        value={previewDraft.palette}
                        onChange={(e) => patchPreview({ palette: e.target.value })}
                        options={[
                          { value: "jade_wuxia", label: "青玉武侠金" },
                          { value: "crimson_gold", label: "赤焰黑金" },
                          { value: "night_neon", label: "赛博霓虹" },
                          { value: "royal_purple", label: "紫金权谋" },
                        ]}
                      />
                    </Field>
                  </div>
                  <div className={s.formRow}>
                    <Field label="起始集">
                      <Input type="number" min={1} value={previewDraft.start} onChange={(e) => patchPreview({ start: e.target.value })} />
                    </Field>
                    <Field label="结束集">
                      <Input type="number" min={1} value={previewDraft.end} onChange={(e) => patchPreview({ end: e.target.value })} />
                    </Field>
                  </div>
                  <Field label="画面构图说明">
                    <Textarea
                      rows={3}
                      value={previewDraft.prompt}
                      onChange={(e) => patchPreview({ prompt: e.target.value })}
                      placeholder="例如：高对比电影级侧逆光，突出主角眼神与质感（可选）"
                    />
                  </Field>
                </div>
              </Panel>
            }
            output={
              <GenerationPanel
                title="矢量封面预览"
                icon={<ImageIcon />}
                subtitle={r ? `${r.posters?.length || 0} 张 · ${r.aspectRatio}` : undefined}
                status={gen.status}
                hasResult={Boolean(r?.posters?.length)}
                error={gen.error}
                startedAt={gen.startedAt}
                onRegenerate={handleGenerateVectorPreview}
                actions={
                  r?.photoshopJsx ? (
                    <Button
                      size="sm"
                      variant="soft"
                      icon={<Code2 size={13} />}
                      onClick={() => downloadText(r.photoshopJsx, "huahua_batch_cover.jsx", "text/javascript;charset=utf-8")}
                    >
                      导出 .jsx 脚本
                    </Button>
                  ) : undefined
                }
              >
                {r && (
                  <div className={s.posterGrid}>
                    {r.posters.map((p) => {
                      const pngHref = p.pngDataUri || p.pngDataURI || "";
                      const baseFile = `${safeName(r.dramaTitle, "cover")}_第${p.episode}集`;
                      return (
                        <div key={p.episode} className={s.posterCard}>
                          <div className="hh-between" style={{ width: "100%" }}>
                            <Badge tone="accent">第 {p.episode} 集</Badge>
                            <span className="hh-xs hh-subtle hh-mono">
                              {p.width}×{p.height}
                            </span>
                          </div>
                          <div className={s.posterFrame} onClick={() => setPreviewPoster(p)} title="点击查看大图">
                            <img src={svgToDataUrl(p.svgMarkup)} alt={`${r.dramaTitle} 第${p.episode}集`} />
                          </div>
                          <div className={s.posterActions}>
                            {pngHref && (
                              <a href={pngHref} download={`${baseFile}.png`} className="hh-btn hh-btn--sm">
                                <Download size={13} />
                                <span>PNG</span>
                              </a>
                            )}
                            <Button size="sm" icon={<Download size={13} />} onClick={() => downloadText(p.svgMarkup, `${baseFile}.svg`, "image/svg+xml;charset=utf-8")}>
                              SVG
                            </Button>
                          </div>
                        </div>
                      );
                    })}
                  </div>
                )}
              </GenerationPanel>
            }
          />
        </div>
      )}

      <Dialog
        open={Boolean(previewPoster)}
        onClose={() => setPreviewPoster(null)}
        title={previewPoster ? `${r?.dramaTitle || ""} · 第 ${previewPoster.episode} 集` : "封面大图"}
        size="lg"
      >
        {previewPoster && (
          <div style={{ textAlign: "center" }}>
            <img src={svgToDataUrl(previewPoster.svgMarkup)} alt="封面大图" style={{ maxWidth: "100%", maxHeight: 540, borderRadius: "var(--r-sm)" }} />
          </div>
        )}
      </Dialog>
    </Page>
  );
}
