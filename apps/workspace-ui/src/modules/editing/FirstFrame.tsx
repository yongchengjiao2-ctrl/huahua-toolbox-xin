import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  CheckCircle2,
  Download,
  FolderOpen,
  ImagePlus,
  Link2,
  Play,
  Rocket,
  Search,
  Square,
} from "lucide-react";
import { useSessionState } from "@/modules/create/shared";
import type { ToolPageProps } from "@/registry/tools";
import { api } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import { isInDesktopShell, openInExplorer } from "@/core/desktop";
import {
  Alert,
  Badge,
  Button,
  EmptyState,
  Field,
  FormGrid,
  Input,
  Progress,
  Select,
  Switch,
  Table,
  toast,
} from "@/ui";
import { useEditStore } from "./editStore";
import { RATIO_OPTIONS } from "./editTypes";
import { InlineMediaUploadButton, useEditingRuntime } from "./SandboxBar";
import { SandboxPathInput } from "./SandboxPathInput";
import { TaskStatusPanel } from "./TaskStatusPanel";
import { useEditTask } from "./useEditTask";
import s from "./editing.module.css";

const MODE_OPTIONS = [
  { value: "ffmpeg", label: "FFmpeg 精确首帧成片 (.mp4)" },
  { value: "jianying_draft", label: "无损剪映首帧贴片草稿" },
];

const SCALE_MODE_OPTIONS = [
  { value: "fit", label: "等比留黑边 (fit · 完整封面)" },
  { value: "fill", label: "等比裁切铺满 (fill · 无黑边)" },
  { value: "stretch", label: "拉伸铺满 (stretch)" },
];

const OP_MODE_OPTIONS = [
  { value: "replace", label: "精确替换首帧 eq(n,0)（无残影）" },
  { value: "prepend", label: "前置插入封面帧（整体后移）" },
];

export default function FirstFrame({ tool }: ToolPageProps) {
  useEditingRuntime();
  const inShell = isInDesktopShell();

  const pairs = useEditStore((st) => st.firstFramePairs);
  const result = useEditStore((st) => st.firstFrameResult);
  const patchStore = useEditStore((st) => st.patch);
  const addRecentPath = useEditStore((st) => st.addRecentPath);
  const task = useEditTask();

  const [videoDir, setVideoDir] = useSessionState("firstframe:videoDir", "media");
  const [coverDir, setCoverDir] = useSessionState("firstframe:coverDir", "covers");
  const [outputDir, setOutputDir] = useSessionState("firstframe:outputDir", "first_frame_out");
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
        () =>
          api<{ pairs: any[] }>(
            `/api/v1/editing/first-frame/preview?videoDir=${encodeURIComponent(vd)}&coverDir=${encodeURIComponent(cd)}`
          ),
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
      void previewMatches(true);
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
            const detail = await api<{ ok: boolean; job: any }>(
              `/api/v1/editing/jobs/detail?jobId=${encodeURIComponent(jobId)}`
            );
            const job = detail?.job;
            if (!job) return;
            setActiveJob(job);
            if (job.status === "completed") {
              stopPolling();
              if (job.result) {
                patchStore({ firstFrameResult: job.result });
                addRecentPath(out);
                toast.success(
                  `首帧替换完成：成功 ${job.result.completedCount ?? 0} 集（${job.result.encoderUsed || mode}）`
                );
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
  const matchedCount = useMemo(() => list.filter((p: any) => p.status === "已配对").length, [list]);
  const isJobRunning = activeJob && (activeJob.status === "queued" || activeJob.status === "running");

  return (
    <div className={s.oneScreenViewport}>
      {/* 紧凑一屏顶栏 */}
      <div className={s.oneScreenTopBar}>
        <div className="hh-row-wrap hh-gap-2" style={{ alignItems: "center" }}>
          <tool.Icon size={17} />
          <strong style={{ fontSize: "var(--fs-14)" }}>{tool.name}</strong>
          <Badge tone={toolsEnv?.nvencAvailable ? "success" : "accent"}>
            {toolsEnv?.nvencAvailable ? "NVENC GPU 加速 + Smart GOP" : "精确 eq(n,0) + Smart GOP 无损"}
          </Badge>
          <span className="hh-xs hh-muted">
            左栏选目录与首帧模式 · 右栏实时核对集数配对并一键导出，全程一屏零翻页
          </span>
        </div>
        <div className="hh-row hh-gap-2" style={{ alignItems: "center" }}>
          {inShell && outputDir.trim() && (
            <Button
              size="sm"
              variant="ghost"
              icon={<FolderOpen size={13} />}
              onClick={() => void openInExplorer(outputDir.trim(), false)}
            >
              打开输出目录
            </Button>
          )}
          <InlineMediaUploadButton
            label="上传视频/封面"
            onUploaded={() => void previewMatches(true)}
          />
        </div>
      </div>

      {/* 一屏双栏工作室网格 */}
      <div className={s.oneScreenGrid}>
        {/* ==================== 左栏：紧凑目录与帧控配置 + 底部固定一键预览/批量执行 ==================== */}
        <div className={s.oneScreenLeftCol}>
          <div className={s.oneScreenLeftBody}>
            <div className={s.smartMixSectionTitle}>
              <span className="hh-row hh-gap-1" style={{ alignItems: "center" }}>
                <ImagePlus size={14} />
                <span>1. 目录与封面配对设置</span>
              </span>
              <Badge tone="neutral">{list.length} 组</Badge>
            </div>

            <Field label="源视频序列目录">
              <SandboxPathInput mode="folder" value={videoDir} onChange={setVideoDir} title="选择源视频目录" />
            </Field>
            <Field label="编号封面图目录">
              <SandboxPathInput mode="folder" value={coverDir} onChange={setCoverDir} title="选择编号封面图目录" />
            </Field>
            <Field label="替换成片输出目录">
              <SandboxPathInput mode="folder" value={outputDir} onChange={setOutputDir} title="选择首帧输出目录" />
            </Field>

            <div className={s.smartMixSectionTitle} style={{ marginTop: 2 }}>
              <span>2. 首帧模式、缩放与加速</span>
            </div>

            <FormGrid cols={2}>
              <Field label="输出引擎">
                <Select value={mode} options={MODE_OPTIONS} onChange={(e) => setMode(e.target.value)} />
              </Field>
              <Field label="缩放适配">
                <Select value={scaleMode} options={SCALE_MODE_OPTIONS} onChange={(e) => setScaleMode(e.target.value)} />
              </Field>
            </FormGrid>

            <Field label="帧替换方式">
              <Select
                value={operationMode}
                options={OP_MODE_OPTIONS}
                onChange={(e) => setOperationMode(e.target.value)}
              />
            </Field>

            <FormGrid cols={2}>
              <Field label="封面帧数 (1~8)">
                <Input
                  type="number"
                  min={1}
                  max={8}
                  value={coverFrames}
                  onChange={(e) => setCoverFrames(e.target.value)}
                />
              </Field>
              <Field label="草稿模式画幅">
                <Select value={ratio} options={RATIO_OPTIONS} onChange={(e) => setRatio(e.target.value)} />
              </Field>
            </FormGrid>

            <div className={s.smartMixSwitchGrid}>
              <div className={s.smartMixSwitchPill}>
                <span>Smart GOP 无损快拼</span>
                <Switch checked={smartGop} onChange={setSmartGop} />
              </div>
              <div className={s.smartMixSwitchPill}>
                <span>NVENC GPU 加速</span>
                <Switch checked={useNvenc} onChange={setUseNvenc} />
              </div>
            </div>
          </div>

          {/* 左栏底部固定操作条：任何屏幕尺寸下一屏直达无需滚动 */}
          <div className={s.oneScreenLeftFooter}>
            <div className="hh-row hh-gap-2">
              <Button
                size="sm"
                icon={<Search size={13} />}
                loading={task.isBusy("preview")}
                onClick={() => void previewMatches(false)}
                style={{ flex: "0 0 auto" }}
              >
                一键预览配对
              </Button>
              {isJobRunning ? (
                <Button
                  size="sm"
                  variant="danger"
                  block
                  icon={<Square size={13} />}
                  onClick={() => void cancelAsyncJob()}
                >
                  取消替换 ({activeJob.progress ?? 0}%)
                </Button>
              ) : (
                <Button
                  size="sm"
                  variant="primary"
                  block
                  icon={<Rocket size={13} />}
                  loading={task.isBusy("execute")}
                  onClick={() => void executeInject()}
                >
                  一键批量执行替换
                </Button>
              )}
            </div>
          </div>
        </div>

        {/* ==================== 右栏：内部滚动的实时配对列表、进度与结果回执 ==================== */}
        <div className={s.oneScreenRightCol}>
          <div className={s.oneScreenRightHead}>
            <div className="hh-row-wrap hh-gap-2" style={{ alignItems: "center" }}>
              <Link2 size={15} style={{ color: "var(--accent-text)" }} />
              <strong style={{ fontSize: "var(--fs-13)" }}>视频与封面按集数实时配对列表</strong>
              <Badge tone="accent">已配对 {matchedCount} / {list.length} 组</Badge>
              {activeJob && (
                <Badge tone={activeJob.status === "completed" ? "success" : activeJob.status === "failed" ? "danger" : "info"}>
                  {activeJob.status === "completed"
                    ? "批量已完成"
                    : activeJob.status === "cancelled"
                      ? "已取消"
                      : activeJob.status === "failed"
                        ? "执行异常"
                        : `执行中 ${activeJob.progress ?? 0}%`}
                </Badge>
              )}
            </div>

            <div className="hh-row hh-gap-2" style={{ alignItems: "center" }}>
              {isJobRunning && (
                <Button size="sm" variant="ghost" icon={<Square size={12} />} onClick={() => void cancelAsyncJob()}>
                  停止任务
                </Button>
              )}
              {inShell && outputDir.trim() && (
                <Button
                  size="sm"
                  variant="soft"
                  icon={<FolderOpen size={12} />}
                  onClick={() => void openInExplorer(outputDir.trim(), false)}
                >
                  打开输出目录
                </Button>
              )}
            </div>
          </div>

          <div className={s.oneScreenRightBody}>
            <div style={{ padding: "0 12px" }}>
              <TaskStatusPanel task={task} />
            </div>

            {activeJob && (activeJob.status === "running" || activeJob.status === "queued") && (
              <div
                className="hh-col hh-gap-1"
                style={{ padding: "10px 14px", borderBottom: "1px solid var(--border)", background: "var(--surface-2)" }}
              >
                <Progress value={Number(activeJob.progress || 0)} />
                <div className="hh-xs hh-muted">
                  进度：{activeJob.doneItems ?? 0}/{activeJob.totalItems ?? list.length}
                  {activeJob.currentItem ? ` · 当前处理：${activeJob.currentItem}` : ""}
                </div>
              </div>
            )}

            {result && (
              <div style={{ padding: "10px 14px", borderBottom: "1px solid var(--border)" }}>
                <Alert
                  tone="success"
                  icon={<CheckCircle2 />}
                  title={`首帧注入完成（编码器：${result.encoderUsed || result.mode} · 成功 ${result.completedCount} 集${
                    result.smartGopCount ? ` · Smart GOP 极速命中 ${result.smartGopCount} 集` : ""
                  }）`}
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
                            <a
                              href={url}
                              download={fileName}
                              className="hh-btn hh-btn--ghost hh-btn--sm"
                              title={`下载 ${fileName}`}
                            >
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
                          maxHeight: 240,
                          borderRadius: "var(--r-sm)",
                          background: "#000",
                        }}
                      />
                    )}
                  </div>
                </Alert>
              </div>
            )}

            {list.length === 0 && !task.isBusy("preview") ? (
              <div style={{ padding: 24 }}>
                <EmptyState
                  cat
                  compact
                  title="暂无视频与封面配对项"
                  description="请在左栏选择源视频与编号封面图文件夹（或点击右上角上传），点击「一键预览配对」即可查看匹配清单。"
                  action={
                    <Button size="sm" icon={<Search size={13} />} onClick={() => void previewMatches(false)}>
                      一键预览配对
                    </Button>
                  }
                />
              </div>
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
                    width: 92,
                    sortValue: (p: any) => Number(p.episodeNumber || 0),
                    render: (p: any) => <span className="hh-strong">第 {p.episodeNumber} 集</span>,
                  },
                  {
                    key: "video",
                    title: "源视频文件",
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
                    width: 96,
                    render: (p: any) => (
                      <Badge tone={p.status === "已配对" ? "success" : "warning"}>{p.status}</Badge>
                    ),
                  },
                ]}
              />
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
