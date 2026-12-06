import { useCallback, useEffect, useRef, useState } from "react";
import { CheckCircle2, Download, ImagePlus, Link2, Play, Rocket, Search, Square } from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import {
  Alert,
  Badge,
  Button,
  EmptyState,
  Field,
  FormGrid,
  Input,
  Page,
  PageHeader,
  Panel,
  Progress,
  Select,
  Switch,
  Table,
  toast,
} from "@/ui";
import { useEditStore } from "./editStore";
import { RATIO_OPTIONS } from "./editTypes";
import { BatchLayout, StepLabel } from "./BatchLayout";
import { InlineMediaUploadButton, useEditingRuntime } from "./SandboxBar";
import { SandboxPathInput } from "./SandboxPathInput";
import { TaskStatusPanel } from "./TaskStatusPanel";
import { useEditTask } from "./useEditTask";
import s from "./editing.module.css";

const MODE_OPTIONS = [
  { value: "ffmpeg", label: "FFmpeg 精确首帧合成成片 (.mp4)" },
  { value: "jianying_draft", label: "无损剪映专业版首帧贴片草稿" },
];

const SCALE_MODE_OPTIONS = [
  { value: "fit", label: "等比留黑边 (fit · 完整保留封面)" },
  { value: "fill", label: "等比裁切铺满 (fill · 无黑边)" },
  { value: "stretch", label: "直接拉伸铺满 (stretch)" },
];

const OP_MODE_OPTIONS = [
  { value: "replace", label: "精确替换首帧 eq(n,0)（无 2 帧残影）" },
  { value: "prepend", label: "前置插入封面帧（原视频整体后移）" },
];

export default function FirstFrame({ tool }: ToolPageProps) {
  useEditingRuntime();

  const pairs = useEditStore((st) => st.firstFramePairs);
  const result = useEditStore((st) => st.firstFrameResult);
  const patchStore = useEditStore((st) => st.patch);
  const addRecentPath = useEditStore((st) => st.addRecentPath);
  const task = useEditTask();

  const [videoDir, setVideoDir] = useState("media");
  const [coverDir, setCoverDir] = useState("covers");
  const [outputDir, setOutputDir] = useState("first_frame_out");
  const [mode, setMode] = useState("ffmpeg");
  const [ratio, setRatio] = useState("9:16");
  const [scaleMode, setScaleMode] = useState("fit");
  const [operationMode, setOperationMode] = useState("replace");
  const [coverFrames, setCoverFrames] = useState("1");
  const [smartGop, setSmartGop] = useState(true);
  const [useNvenc, setUseNvenc] = useState(true);
  const [toolsEnv, setToolsEnv] = useState<any>(null);
  const [activeJob, setActiveJob] = useState<any>(null);
  const [previewMp4, setPreviewMp4] = useState<string>("");
  const pollTimerRef = useRef<number | null>(null);

  useEffect(() => {
    api<{ env?: any }>("/api/v1/editing/tools/env")
      .then((res) => {
        if (res?.env) setToolsEnv(res.env);
      })
      .catch(() => undefined);
    return () => {
      if (pollTimerRef.current) window.clearInterval(pollTimerRef.current);
    };
  }, []);

  const previewMatches = useCallback(
    async (silent = false) => {
      const vd = videoDir.trim() || "media";
      const cd = coverDir.trim() || "covers";
      const res = await task.run(
        "preview",
        "扫描集数配对",
        () => api<{ pairs: any[] }>(`/api/v1/editing/first-frame/preview?videoDir=${encodeURIComponent(vd)}&coverDir=${encodeURIComponent(cd)}`),
        silent ? {} : { success: (r) => `已匹配到 ${(r.pairs || []).length} 组视频与封面` }
      );
      if (res) {
        patchStore({ firstFramePairs: res.pairs || [] });
      }
    },
    [videoDir, coverDir, task, patchStore]
  );

  useEffect(() => {
    if (pairs === null) {
      previewMatches(true);
    }
  }, [pairs, previewMatches]);

  const stopPolling = () => {
    if (pollTimerRef.current) {
      window.clearInterval(pollTimerRef.current);
      pollTimerRef.current = null;
    }
  };

  const cancelAsyncJob = async () => {
    if (!activeJob?.id) return;
    try {
      await api("/api/v1/editing/jobs/cancel", {
        method: "POST",
        body: { jobId: activeJob.id },
      });
      toast.warning("已发送取消指令，正在安全终止首帧批量任务…");
    } catch {
      /* ignore */
    }
  };

  const executeInject = async () => {
    const out = outputDir.trim() || "first_frame_out";
    const reqBody = {
      videoDir: videoDir.trim() || "media",
      coverDir: coverDir.trim() || "covers",
      outputDir: out,
      mode,
      ratio,
      scaleMode,
      operationMode,
      coverFrames: Math.max(1, Math.min(8, Number(coverFrames || 1))),
      smartGop,
      useNvenc,
    };

    // 优先走异步进度 + 可取消批量引擎；若路由尚未挂载则自动平滑降级为同步接口
    try {
      const started = await api<{ ok: boolean; job: any }>("/api/v1/editing/jobs/start", {
        method: "POST",
        body: { kind: "first_frame", payload: reqBody },
      });
      if (started?.job?.id) {
        stopPolling();
        setActiveJob(started.job);
        const jobId = started.job.id;
        pollTimerRef.current = window.setInterval(async () => {
          try {
            const detail = await api<{ ok: boolean; job: any }>(`/api/v1/editing/jobs/detail?jobId=${encodeURIComponent(jobId)}`);
            const job = detail?.job;
            if (!job) return;
            setActiveJob(job);
            if (job.status === "completed") {
              stopPolling();
              if (job.result) {
                patchStore({ firstFrameResult: job.result });
                addRecentPath(out);
                toast.success(`首帧替换完成：成功 ${job.result.completedCount ?? 0} 集（${job.result.encoderUsed || mode}）`);
              }
            } else if (job.status === "failed" || job.status === "cancelled") {
              stopPolling();
              if (job.status === "cancelled") toast.warning("首帧批量替换任务已取消");
              else toast.error(job.error || "首帧批量替换失败");
            }
          } catch {
            stopPolling();
          }
        }, 450);
        return;
      }
    } catch {
      /* 异步路由未就绪时自动回退同步执行 */
    }

    const res = await task.run(
      "execute",
      "批量执行首帧封面注入",
      () =>
        api<{ result: any }>("/api/v1/editing/first-frame/execute", {
          method: "POST",
          body: reqBody,
        }),
      {
        success: (r) =>
          `首帧封面替换完成：成功输出 ${r.result?.completedCount ?? 0} 项（编码器：${r.result?.encoderUsed || mode}）`,
      }
    );
    if (res?.result) {
      patchStore({ firstFrameResult: res.result });
      addRecentPath(out);
    }
  };

  const list = pairs || [];
  const isJobRunning = activeJob && (activeJob.status === "queued" || activeJob.status === "running");

  return (
    <Page width="full">
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="精确帧序号 eq(n,0) 替换彻底根除 2 帧残影，支持 fit/fill/stretch 三模式、Smart GOP 极速无损拼接与 NVIDIA NVENC 自动硬件加速"
        badge={
          <Badge tone={toolsEnv?.nvencAvailable ? "success" : "accent"}>
            {toolsEnv?.nvencAvailable ? "NVENC GPU 加速就绪 + Smart GOP" : "精确 eq(n,0) + Smart GOP 无损拼接"}
          </Badge>
        }
        actions={
          <InlineMediaUploadButton
            label="上传视频/封面"
            onUploaded={() => void previewMatches(true)}
          />
        }
      />

      <BatchLayout
        paramsWidth={365}
        params={
          <Panel title="首帧注入配置" icon={<ImagePlus />}>
            <div className={s.formStack}>
              <StepLabel n={1}>目录设置</StepLabel>
              <Field label="源视频序列目录">
                <SandboxPathInput mode="folder" value={videoDir} onChange={setVideoDir} title="选择源视频目录" />
              </Field>
              <Field label="编号封面图目录" hint="自动识别文件名前导集数">
                <SandboxPathInput mode="folder" value={coverDir} onChange={setCoverDir} title="选择编号封面图目录" />
              </Field>
              <Field label="输出目录">
                <SandboxPathInput mode="folder" value={outputDir} onChange={setOutputDir} title="选择首帧输出目录" />
              </Field>

              <StepLabel n={2}>精确帧控、缩放模式与硬件加速</StepLabel>
              <Field label="首帧注入引擎模式">
                <Select value={mode} options={MODE_OPTIONS} onChange={(e) => setMode(e.target.value)} />
              </Field>
              <Field label="封面缩放适配模式">
                <Select value={scaleMode} options={SCALE_MODE_OPTIONS} onChange={(e) => setScaleMode(e.target.value)} />
              </Field>
              <Field label="帧替换方式">
                <Select value={operationMode} options={OP_MODE_OPTIONS} onChange={(e) => setOperationMode(e.target.value)} />
              </Field>
              <FormGrid cols={2}>
                <Field label="封面帧数 (默认 1)">
                  <Input
                    type="number"
                    min={1}
                    max={8}
                    value={coverFrames}
                    onChange={(e) => setCoverFrames(e.target.value)}
                  />
                </Field>
                <Field label="输出画幅（草稿模式）">
                  <Select value={ratio} options={RATIO_OPTIONS} onChange={(e) => setRatio(e.target.value)} />
                </Field>
              </FormGrid>
              <Switch label="Smart GOP 极速替换（仅重编首 GOP，其余 -c copy 无损）" checked={smartGop} onChange={setSmartGop} />
              <Switch label="优先 NVIDIA NVENC 硬件加速（失败自动回退 libx264）" checked={useNvenc} onChange={setUseNvenc} />

              <StepLabel n={3}>配对与执行</StepLabel>
              <Button block icon={<Search />} loading={task.isBusy("preview")} onClick={() => previewMatches(false)}>
                重新扫描集数配对
              </Button>
              {isJobRunning ? (
                <Button variant="danger" block icon={<Square />} onClick={cancelAsyncJob}>
                  取消当前批量替换 ({activeJob.progress ?? 0}%)
                </Button>
              ) : (
                <Button variant="primary" block icon={<Rocket />} loading={task.isBusy("execute")} onClick={executeInject}>
                  批量执行精确首帧注入
                </Button>
              )}
            </div>
          </Panel>
        }
        results={
          <>
            <TaskStatusPanel task={task} />

            {activeJob && (
              <Panel
                title={`异步批量任务 · ${activeJob.status === "completed" ? "已完成" : activeJob.status === "cancelled" ? "已取消" : activeJob.status === "failed" ? "失败" : "执行中"}`}
                subtitle={activeJob.stage || activeJob.currentItem}
                actions={
                  isJobRunning ? (
                    <Button size="sm" variant="ghost" icon={<Square />} onClick={cancelAsyncJob}>
                      取消
                    </Button>
                  ) : (
                    <Badge tone={activeJob.status === "completed" ? "success" : "warning"}>{activeJob.progress ?? 0}%</Badge>
                  )
                }
              >
                <div className="hh-col hh-gap-2">
                  <Progress value={Number(activeJob.progress || 0)} tone={activeJob.status === "failed" ? "danger" : activeJob.status === "completed" ? "success" : undefined} />
                  <div className="hh-xs hh-muted">
                    进度：{activeJob.doneItems ?? 0}/{activeJob.totalItems ?? list.length}
                    {activeJob.currentItem ? ` · 当前文件：${activeJob.currentItem}` : ""}
                  </div>
                </div>
              </Panel>
            )}

            {result && (
              <Alert
                tone="success"
                icon={<CheckCircle2 />}
                title={`首帧注入完成（编码器：${result.encoderUsed || result.mode} · 成功 ${result.completedCount} 集${result.smartGopCount ? ` · Smart GOP 极速命中 ${result.smartGopCount} 集` : ""}）`}
              >
                <div className="hh-col hh-gap-2" style={{ marginTop: 4 }}>
                  <div className={s.chips}>
                    {result.scaleMode && <Badge tone="accent">缩放: {result.scaleMode}</Badge>}
                    {result.operationMode && <Badge tone="info">方式: {result.operationMode}</Badge>}
                    {(result.outputs || []).map((o: string) => {
                      const isVid = /\.(mp4|mov|m4v|webm)$/i.test(o);
                      const fileName = o.split(/[\\/]/).pop() || o;
                      const url = authMediaUrl(`/api/v1/sandbox/media?path=${encodeURIComponent(o)}`);
                      return isVid ? (
                        <div key={o} className="hh-row hh-gap-1" style={{ alignItems: "center" }}>
                          <Button
                            size="sm"
                            variant={previewMp4 === o ? "primary" : "soft"}
                            icon={<Play size={12} />}
                            onClick={() => setPreviewMp4(previewMp4 === o ? "" : o)}
                          >
                            {fileName}
                          </Button>
                          <a href={url} download={fileName} className="hh-btn hh-btn--ghost hh-btn--sm" title={`下载 ${fileName}`}>
                            <Download size={12} />
                          </a>
                        </div>
                      ) : (
                        <Badge key={o} tone="neutral">
                          <span className="hh-mono">{o}</span>
                        </Badge>
                      );
                    })}
                  </div>
                  {previewMp4 && (
                    <video
                      key={previewMp4}
                      controls
                      src={authMediaUrl(`/api/v1/sandbox/media?path=${encodeURIComponent(previewMp4)}`)}
                      style={{
                        width: "100%",
                        maxHeight: 320,
                        borderRadius: "var(--r-sm)",
                        background: "#000",
                      }}
                    />
                  )}
                </div>
              </Alert>
            )}

            <Panel title="视频与封面按集数配对预览" icon={<Link2 />} subtitle={`共 ${list.length} 组`} flush>
              {list.length === 0 && !task.isBusy("preview") ? (
                <EmptyState
                  cat
                  title="暂无配对项"
                  description="请点击右上角「上传视频/封面」，或点击左侧「浏览」选择源视频与编号封面图文件夹。"
                  action={
                    <Button icon={<Search />} onClick={() => previewMatches(false)}>
                      重新扫描
                    </Button>
                  }
                />
              ) : (
                <Table
                  flush
                  compact
                  loading={task.isBusy("preview")}
                  data={list}
                  rowKey={(p: any, i) => `${p.episodeNumber}-${p.videoName || i}`}
                  columns={[
                    {
                      key: "ep",
                      title: "识别集数",
                      width: 96,
                      sortValue: (p: any) => Number(p.episodeNumber || 0),
                      render: (p: any) => <span className="hh-strong">第 {p.episodeNumber} 集</span>,
                    },
                    {
                      key: "video",
                      title: "视频文件",
                      render: (p: any) => <span className="hh-mono">{p.videoName || "—"}</span>,
                    },
                    {
                      key: "cover",
                      title: "配对封面图",
                      render: (p: any) => <span className="hh-mono">{p.coverName || "—"}</span>,
                    },
                    {
                      key: "status",
                      title: "配对状态",
                      width: 100,
                      render: (p: any) => <Badge tone={p.status === "已配对" ? "success" : "warning"}>{p.status}</Badge>,
                    },
                  ]}
                />
              )}
            </Panel>
          </>
        }
      />
    </Page>
  );
}
