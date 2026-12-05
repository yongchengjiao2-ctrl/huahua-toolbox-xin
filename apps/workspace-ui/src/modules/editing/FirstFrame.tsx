import { useCallback, useEffect, useState } from "react";
import { CheckCircle2, ImagePlus, Link2, Rocket, Search } from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api } from "@/core/api";
import {
  Alert,
  Badge,
  Button,
  EmptyState,
  Field,
  Page,
  PageHeader,
  Panel,
  Select,
  Table,
} from "@/ui";
import { useEditStore } from "./editStore";
import { RATIO_OPTIONS } from "./editTypes";
import { BatchLayout, StepLabel } from "./BatchLayout";
import { SandboxBar } from "./SandboxBar";
import { SandboxPathInput } from "./SandboxPathInput";
import { TaskStatusPanel } from "./TaskStatusPanel";
import { useEditTask } from "./useEditTask";
import s from "./editing.module.css";

const MODE_OPTIONS = [
  { value: "ffmpeg", label: "FFmpeg 真实首帧合成成片 (.mp4)" },
  { value: "jianying_draft", label: "无损剪映专业版首帧贴片草稿" },
];

export default function FirstFrame({ tool }: ToolPageProps) {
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

  const executeInject = async () => {
    const out = outputDir.trim() || "first_frame_out";
    const res = await task.run(
      "execute",
      "批量执行首帧封面注入",
      () =>
        api<{ result: any }>("/api/v1/editing/first-frame/execute", {
          method: "POST",
          body: {
            videoDir: videoDir.trim() || "media",
            coverDir: coverDir.trim() || "covers",
            outputDir: out,
            mode,
            ratio,
          },
        }),
      {
        success: (r) => `首帧封面替换完成：成功输出 ${r.result?.completedCount ?? 0} 项`,
      }
    );
    if (res?.result) {
      patchStore({ firstFrameResult: res.result });
      addRecentPath(out);
    }
  };

  const list = pairs || [];

  return (
    <Page>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="按前导集数自动配对视频序列与编号封面图，支持 FFmpeg 合成成片或无损剪映贴片草稿"
      />

      <SandboxBar onChanged={() => previewMatches(true)} />

      <BatchLayout
        paramsWidth={350}
        params={
          <Panel title="首帧注入配置" icon={<ImagePlus />}>
            <div className={s.formStack}>
              <StepLabel n={1}>目录设置</StepLabel>
              <Field label="源视频序列目录">
                <SandboxPathInput value={videoDir} onChange={setVideoDir} />
              </Field>
              <Field label="编号封面图目录" hint="自动识别文件名前导集数">
                <SandboxPathInput value={coverDir} onChange={setCoverDir} />
              </Field>
              <Field label="输出目录">
                <SandboxPathInput value={outputDir} onChange={setOutputDir} />
              </Field>

              <StepLabel n={2}>注入引擎与画幅</StepLabel>
              <Field label="首帧注入引擎模式">
                <Select value={mode} options={MODE_OPTIONS} onChange={(e) => setMode(e.target.value)} />
              </Field>
              <Field label="输出画幅">
                <Select value={ratio} options={RATIO_OPTIONS} onChange={(e) => setRatio(e.target.value)} />
              </Field>

              <StepLabel n={3}>配对与执行</StepLabel>
              <Button block icon={<Search />} loading={task.isBusy("preview")} onClick={() => previewMatches(false)}>
                重新扫描集数配对
              </Button>
              <Button variant="primary" block icon={<Rocket />} loading={task.isBusy("execute")} onClick={executeInject}>
                批量执行首帧封面注入
              </Button>
            </div>
          </Panel>
        }
        results={
          <>
            <TaskStatusPanel task={task} />

            {result && (
              <Alert tone="success" icon={<CheckCircle2 />} title={`首帧注入完成（${result.mode} · 成功 ${result.completedCount} 集）`}>
                <div className={s.chips} style={{ marginTop: 4 }}>
                  {(result.outputs || []).map((o: string) => (
                    <Badge key={o} tone="neutral">
                      <span className="hh-mono">{o}</span>
                    </Badge>
                  ))}
                </div>
              </Alert>
            )}

            <Panel title="视频与封面按集数配对预览" icon={<Link2 />} subtitle={`共 ${list.length} 组`} flush>
              {list.length === 0 && !task.isBusy("preview") ? (
                <EmptyState
                  cat
                  title="暂无配对项"
                  description="请先点击上方「初始化测试样片」，或检查源视频与封面图目录。"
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
