import { useState } from "react";
import { ArrowRight, AudioWaveform, CopyCheck, Download, Film, Layers, Play, Scissors, Sparkles } from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import { navigate } from "@/core/router";
import {
  Alert,
  Badge,
  Button,
  Card,
  EmptyState,
  Field,
  FormGrid,
  Input,
  Page,
  PageHeader,
  Panel,
  Select,
  StatCard,
  Switch,
} from "@/ui";
import { useEditStore } from "./editStore";
import { RATIO_OPTIONS, type EditProject } from "./editTypes";
import { BatchLayout, StepLabel } from "./BatchLayout";
import { InlineMediaUploadButton, useEditingRuntime } from "./SandboxBar";
import { AUDIO_FILE_FILTERS, SandboxPathInput, VIDEO_FILE_FILTERS } from "./SandboxPathInput";
import { TaskStatusPanel } from "./TaskStatusPanel";
import { useEditTask } from "./useEditTask";
import s from "./editing.module.css";

const MIX_MODE_OPTIONS = [
  { value: "beat_sync", label: "音乐节奏卡点 (Beat Sync · 16kHz PCM)" },
  { value: "highlight", label: "高光优先排序（镜头变化+RMS能量）" },
  { value: "sequential", label: "章节顺序混剪" },
];

const DUR_MODE_OPTIONS = [
  { value: "fixed", label: "固定时长" },
  { value: "range", label: "区间时长" },
  { value: "free", label: "高光占比%" },
];

export default function SmartMix({ tool }: ToolPageProps) {
  useEditingRuntime();

  const res = useEditStore((st) => st.smartMixResult);
  const patchStore = useEditStore((st) => st.patch);
  const setActiveProject = useEditStore((st) => st.setActiveProject);
  const addRecentPath = useEditStore((st) => st.addRecentPath);
  const task = useEditTask();

  const [mediaDir, setMediaDir] = useState("media");
  const [mediaPaths, setMediaPaths] = useState<string[]>([]);
  const [musicPath, setMusicPath] = useState("media/bgm_epic.wav");
  const [outputDir, setOutputDir] = useState("smart_mix_out");
  const [exportDraftDir, setExportDraftDir] = useState("drafts");
  const [fileName, setFileName] = useState("智能混剪成片_01");
  const [mixMode, setMixMode] = useState("beat_sync");
  const [durMode, setDurMode] = useState("fixed");
  const [targetSec, setTargetSec] = useState("6");
  const [ratio, setRatio] = useState("9:16");
  const [variantCount, setVariantCount] = useState("3");
  const [exportMp4, setExportMp4] = useState(true);
  const [cropFill, setCropFill] = useState(false);
  const [keepAudio, setKeepAudio] = useState(true);
  const [showPreview, setShowPreview] = useState(true);

  const runSmartMixPlan = async (transferAndExport: boolean) => {
    const sec = Math.max(2, Number(targetSec || 6));
    const count = Math.max(1, Math.min(10, Number(variantCount || 3)));
    const out = outputDir.trim() || "smart_mix_out";
    const draftOut = exportDraftDir.trim() || "drafts";
    const data = await task.run(
      transferAndExport ? "transfer" : "plan",
      transferAndExport ? "渲染混剪成片并导出剪映草稿" : "分析镜头/节拍并生成混剪方案",
      () =>
        api<any>("/api/v1/editing/smart-mix/plan", {
          method: "POST",
          body: {
            mediaDir: mediaPaths.length > 0 ? "" : mediaDir.trim() || "media",
            mediaPaths: mediaPaths.length > 0 ? mediaPaths : undefined,
            musicPath: musicPath.trim(),
            mixMode,
            durationMode: durMode,
            targetSec: sec,
            minSec: Math.max(2, sec - 2),
            maxSec: sec + 4,
            highlightPercent: 60,
            ratio,
            variantCount: count,
            exportMp4,
            outputDir: exportMp4 ? out : "",
            cropFill,
            keepAudio,
            fileName: fileName.trim() || "智能混剪成片_01",
            createEditProject: transferAndExport,
            exportDraftDir: transferAndExport ? draftOut : "",
          },
        }),
      {
        success: (r) => {
          const mp4Tip = r.exportedMp4Path ? `，已渲染可播放 MP4 成片` : "";
          return transferAndExport && r.project
            ? `混剪方案已转入花花剪辑并生成带 BGM 音轨的剪映 6.0.1 草稿${mp4Tip}`
            : `已生成 ${(r.variants || []).length} 套混剪方案（检测 ${r.sceneCutsDetected ?? 0} 处镜头切换 / ${r.beatsDetectedCount ?? 0} 处节拍${mp4Tip}）`;
        },
      }
    );

    if (!data) return;
    patchStore({ smartMixResult: data });
    if (exportMp4) addRecentPath(out);
    if (transferAndExport && data.project) {
      setActiveProject(data.project as EditProject);
      navigate("huahua-edit");
    }
  };

  const variants = res?.variants || [];
  const removedDuplicates: string[] = res?.removedDuplicates || [];

  return (
    <Page width="full">
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="基于真实 FFmpeg 镜头切换检测 (gt(scene,0.3)) 与 16kHz PCM RMS 能量/节拍分析，直出可播放混剪 MP4 成片与带 BGM 音轨的剪映 6.0.1 草稿"
        badge={<Badge tone="accent">FFmpeg 镜头切换 + 16kHz PCM 节拍</Badge>}
        actions={
          <InlineMediaUploadButton
            label="上传视频/BGM"
            onUploaded={(first, all) => {
              const audios = all.filter((p) => /\.(mp3|wav|m4a|aac|flac|ogg)$/i.test(p));
              const videos = all.filter((p) => /\.(mp4|mov|m4v|mkv|webm)$/i.test(p));
              if (audios[0]) setMusicPath(audios[0]);
              if (videos.length > 0) setMediaPaths((prev) => Array.from(new Set([...prev, ...videos])));
              else if (first.includes("/")) setMediaDir(first.split("/").slice(0, -1).join("/") || "media");
            }}
          />
        }
      />

      <BatchLayout
        paramsWidth={370}
        params={
          <Panel title="混剪参数配置" icon={<Layers />}>
            <div className={s.formStack}>
              <StepLabel n={1}>输入素材（支持文件夹或多选视频）</StepLabel>
              <Field label="素材池目录" hint="自动计算内容指纹剔除重复文件">
                <SandboxPathInput mode="folder" value={mediaDir} onChange={setMediaDir} title="选择混剪素材池目录" />
              </Field>
              <Field label="指定多视频文件（可选，优先于上方目录）" hint="点击浏览可一次多选多个本地视频">
                <SandboxPathInput
                  mode="files"
                  size="sm"
                  filters={VIDEO_FILE_FILTERS}
                  values={mediaPaths}
                  onChangeValues={setMediaPaths}
                  title="多选混剪视频素材"
                  placeholder="可选：点击浏览多选视频文件"
                />
              </Field>
              <Field label="卡点 BGM 音乐文件" hint="自动 16kHz PCM 解码提取鼓点节拍并写入草稿音轨">
                <SandboxPathInput
                  mode="file"
                  filters={AUDIO_FILE_FILTERS}
                  value={musicPath}
                  onChange={setMusicPath}
                  title="选择 BGM 背景音乐文件"
                  suggestions={["media/bgm_epic.wav"]}
                />
              </Field>

              <StepLabel n={2}>节奏、画幅与真实渲染</StepLabel>
              <Field label="混剪策略">
                <Select value={mixMode} options={MIX_MODE_OPTIONS} onChange={(e) => setMixMode(e.target.value)} />
              </Field>
              <FormGrid cols={2}>
                <Field label="时长模式">
                  <Select value={durMode} options={DUR_MODE_OPTIONS} onChange={(e) => setDurMode(e.target.value)} />
                </Field>
                <Field label="目标秒数">
                  <Input type="number" min={2} max={600} value={targetSec} onChange={(e) => setTargetSec(e.target.value)} />
                </Field>
              </FormGrid>
              <FormGrid cols={2}>
                <Field label="导出画幅">
                  <Select value={ratio} options={RATIO_OPTIONS} onChange={(e) => setRatio(e.target.value)} />
                </Field>
                <Field label="方案套数 (1~10)">
                  <Input type="number" min={1} max={10} value={variantCount} onChange={(e) => setVariantCount(e.target.value)} />
                </Field>
              </FormGrid>
              <Switch label="渲染输出真实可播放混剪 MP4 成片" checked={exportMp4} onChange={setExportMp4} />
              {exportMp4 && (
                <>
                  <Field label="MP4 成片输出目录">
                    <SandboxPathInput mode="folder" size="sm" value={outputDir} onChange={setOutputDir} title="选择混剪 MP4 输出目录" />
                  </Field>
                  <FormGrid cols={2}>
                    <Field label="成片文件名">
                      <Input size="sm" value={fileName} onChange={(e) => setFileName(e.target.value)} />
                    </Field>
                    <Field label="画面铺满裁切">
                      <div style={{ paddingTop: 6 }}>
                        <Switch label="裁切铺满" checked={cropFill} onChange={setCropFill} />
                      </div>
                    </Field>
                  </FormGrid>
                  <Switch label="保留原视频人声并与 BGM 混音" checked={keepAudio} onChange={setKeepAudio} />
                </>
              )}
              <Field label="剪映草稿输出目录" hint="导出带真实 BGM 音轨的 6.0.1 草稿 (new_version: 75.0.0)">
                <SandboxPathInput mode="folder" size="sm" value={exportDraftDir} onChange={setExportDraftDir} title="选择剪映草稿输出目录" />
              </Field>

              <StepLabel n={3}>执行编排与导出</StepLabel>
              <Button variant="primary" block icon={<Sparkles />} loading={task.isBusy("plan")} onClick={() => runSmartMixPlan(false)}>
                {exportMp4 ? "分析节拍并导出混剪 MP4 成片" : "分析节拍生成去重混剪方案"}
              </Button>
              <Button variant="soft" block icon={<Scissors />} iconRight={<ArrowRight />} loading={task.isBusy("transfer")} onClick={() => runSmartMixPlan(true)}>
                生成成片 + 转入花花剪辑与 BGM 草稿
              </Button>
            </div>
          </Panel>
        }
        results={
          <>
            <TaskStatusPanel task={task} runningHint="正在调用 FFmpeg 分析镜头切换点 + 16kHz PCM RMS 能量/节拍并渲染成片…" />
            {res ? (
              <>
                <div className={s.statsRow}>
                  <StatCard label="独立有效素材" value={res.uniqueMediaCount ?? 0} unit="个" icon={<Film />} />
                  <StatCard label="镜头切换点" value={res.sceneCutsDetected ?? 0} unit="处" icon={<Scissors />} />
                  <StatCard label="检出音乐节拍" value={res.beatsDetectedCount ?? 0} unit="处" icon={<AudioWaveform />} />
                  <StatCard label="指纹去重剔除" value={res.deduplicatedCount ?? 0} unit="个" icon={<CopyCheck />} />
                </div>

                {res.exportedMp4Path && (
                  <Alert
                    tone="success"
                    title={`已真实渲染可播放混剪 MP4 成片（分析引擎：${res.analysisEngine || "ffmpeg_scene_pcm16k"}）`}
                    actions={
                      <div className="hh-row hh-gap-1">
                        <Button size="sm" variant="soft" icon={<Play size={12} />} onClick={() => setShowPreview((v) => !v)}>
                          {showPreview ? "收起试看" : "在线试看"}
                        </Button>
                        <a
                          href={authMediaUrl(`/api/v1/sandbox/media?path=${encodeURIComponent(res.exportedMp4Path)}`)}
                          download={String(res.exportedMp4Path).split(/[\\/]/).pop() || "smart_mix.mp4"}
                          className="hh-btn hh-btn--primary hh-btn--sm"
                        >
                          <Download size={12} />
                          <span>下载成片</span>
                        </a>
                      </div>
                    }
                  >
                    <div className="hh-xs hh-mono">MP4 成片：{res.exportedMp4Path}</div>
                    {res.draftExport?.draftDir && (
                      <div className="hh-xs hh-mono" style={{ marginTop: 4 }}>
                        剪映 6.0.1 草稿：{res.draftExport.draftDir}（含 BGM 音轨）
                      </div>
                    )}
                    {showPreview && (
                      <video
                        key={res.exportedMp4Path}
                        controls
                        src={authMediaUrl(`/api/v1/sandbox/media?path=${encodeURIComponent(res.exportedMp4Path)}`)}
                        style={{
                          width: "100%",
                          maxHeight: 340,
                          borderRadius: "var(--r-sm)",
                          background: "#000",
                          marginTop: 10,
                        }}
                      />
                    )}
                  </Alert>
                )}

                {removedDuplicates.length > 0 && (
                  <Alert tone="info" title={`已自动去重剔除 ${removedDuplicates.length} 个重复素材`}>
                    <div className="hh-xs hh-mono">{removedDuplicates.join("；")}</div>
                  </Alert>
                )}

                <Panel title="混剪编排方案" subtitle={`共 ${variants.length} 套 · 引擎 ${res.analysisEngine || "ffmpeg_scene_pcm16k"}`}>
                  {variants.length === 0 ? (
                    <EmptyState compact title="未生成混剪方案" description="请确认素材池目录中存在可用视频文件。" />
                  ) : (
                    <div className={s.variantGrid}>
                      {variants.map((v: any) => (
                        <Card key={v.variantIndex} variant="inset">
                          <div className="hh-row hh-between hh-gap-2" style={{ marginBottom: 10 }}>
                            <span className="hh-strong">方案 #{v.variantIndex}</span>
                            <div className="hh-row hh-gap-1">
                              <Badge tone="accent">{v.ratio}</Badge>
                              <Badge>
                                {v.totalSec}s · {(v.clips || []).length} 段
                              </Badge>
                            </div>
                          </div>
                          <div className="hh-col hh-gap-1">
                            {(v.clips || []).map((c: any, idx: number) => (
                              <div key={`${v.variantIndex}-${idx}`} className="hh-row hh-between hh-gap-2 hh-xs">
                                <span className="hh-ellipsis hh-mono">
                                  {idx + 1}. {c.mediaName}
                                </span>
                                <span className="hh-subtle hh-mono" style={{ flexShrink: 0 }}>
                                  [{c.startSec}s+{c.durationSec}s] · {c.score}分
                                </span>
                              </div>
                            ))}
                          </div>
                        </Card>
                      ))}
                    </div>
                  )}
                </Panel>
              </>
            ) : (
              <Panel>
                <EmptyState
                  cat
                  title="还没有生成混剪方案"
                  description="配置素材池与 BGM 后，点击左侧按钮进行真实镜头切换 + 16kHz PCM 节拍分析并渲染混剪 MP4 成片。"
                />
              </Panel>
            )}
          </>
        }
      />
    </Page>
  );
}
