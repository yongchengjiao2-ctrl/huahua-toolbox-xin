import { useState } from "react";
import {
  ArrowRight,
  AudioWaveform,
  CopyCheck,
  Download,
  Film,
  FolderOutput,
  Layers,
  Music,
  Play,
  Scissors,
  Sparkles,
} from "lucide-react";
import { useSessionState } from "@/modules/create/shared";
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
  Select,
  Switch,
} from "@/ui";
import { useEditStore } from "./editStore";
import { RATIO_OPTIONS, type EditProject } from "./editTypes";
import { InlineMediaUploadButton, useEditingRuntime } from "./SandboxBar";
import { AUDIO_FILE_FILTERS, SandboxPathInput, VIDEO_FILE_FILTERS } from "./SandboxPathInput";
import { TaskStatusPanel } from "./TaskStatusPanel";
import { useEditTask } from "./useEditTask";
import s from "./editing.module.css";

const MIX_MODE_OPTIONS = [
  { value: "beat_sync", label: "音乐节奏卡点 (Beat Sync · 16kHz PCM)" },
  { value: "highlight", label: "高光优先排序（镜头变化 + RMS 能量）" },
  { value: "sequential", label: "章节顺序混剪" },
];

const DUR_MODE_OPTIONS = [
  { value: "fixed", label: "固定单段/总时长" },
  { value: "range", label: "弹性区间时长" },
  { value: "free", label: "高光占比 (%)" },
];

export default function SmartMix({ tool }: ToolPageProps) {
  useEditingRuntime();

  const res = useEditStore((st) => st.smartMixResult);
  const patchStore = useEditStore((st) => st.patch);
  const setActiveProject = useEditStore((st) => st.setActiveProject);
  const addRecentPath = useEditStore((st) => st.addRecentPath);
  const task = useEditTask();

  const [mediaDir, setMediaDir] = useSessionState("smartmix:mediaDir", "media");
  const [mediaPaths, setMediaPaths] = useState<string[]>([]);
  const [musicPath, setMusicPath] = useSessionState("smartmix:musicPath", "media/bgm_epic.wav");
  const [outputDir, setOutputDir] = useSessionState("smartmix:outputDir", "smart_mix_out");
  const [exportDraftDir, setExportDraftDir] = useSessionState("smartmix:exportDraftDir", "drafts");
  const [fileName, setFileName] = useState("智能混剪成片_01");
  const [mixMode, setMixMode] = useState("beat_sync");
  const [durMode, setDurMode] = useState("fixed");
  const [targetSec, setTargetSec] = useState("6");
  const [ratio, setRatio] = useState("9:16");
  const [variantCount, setVariantCount] = useState("3");

  // 策略功能开关（一屏集中操控：去重 / 转场 / 配乐 / 配音原声 / 铺满 / 直出 MP4）
  const [autoDedup, setAutoDedup] = useState(true);
  const [smartSceneCut, setSmartSceneCut] = useState(true);
  const [enableBgmTrack, setEnableBgmTrack] = useState(true);
  const [keepAudio, setKeepAudio] = useState(true);
  const [cropFill, setCropFill] = useState(false);
  const [exportMp4, setExportMp4] = useState(true);
  const [showPreview, setShowPreview] = useState(true);

  const runSmartMixPlan = async (transferAndExport: boolean) => {
    const sec = Math.max(2, Number(targetSec || 6));
    const count = Math.max(1, Math.min(10, Number(variantCount || 3)));
    const out = outputDir.trim() || "smart_mix_out";
    const draftOut = exportDraftDir.trim() || "drafts";
    const effectiveMode = !enableBgmTrack && mixMode === "beat_sync" ? "highlight" : mixMode;

    const data = await task.run(
      transferAndExport ? "transfer" : "plan",
      transferAndExport ? "渲染混剪成片并导出剪映草稿" : "分析镜头/节拍并生成混剪成片",
      () =>
        api<any>("/api/v1/editing/smart-mix/plan", {
          method: "POST",
          body: {
            mediaDir: mediaPaths.length > 0 ? "" : mediaDir.trim() || "media",
            mediaPaths: mediaPaths.length > 0 ? mediaPaths : undefined,
            musicPath: enableBgmTrack ? musicPath.trim() : "",
            mixMode: effectiveMode,
            durationMode: durMode,
            targetSec: sec,
            minSec: Math.max(2, sec - 2),
            maxSec: sec + 4,
            highlightPercent: 60,
            ratio,
            variantCount: count,
            deduplicate: autoDedup,
            sceneTransitionDetect: smartSceneCut,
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
          const mp4Tip = r.exportedMp4Path ? "，已渲染可播放 MP4 成片" : "";
          return transferAndExport && r.project
            ? `混剪方案已转入花花剪辑并生成带 BGM 音轨的剪映草稿${mp4Tip}`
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
    <div className={s.smartMixViewport}>
      {/* 紧凑顶栏：一屏展示标题、引擎徽标与快捷上传 */}
      <div className={s.smartMixHeaderBar}>
        <div className="hh-row-wrap hh-gap-2" style={{ alignItems: "center" }}>
          <tool.Icon size={17} />
          <strong style={{ fontSize: "var(--fs-14)" }}>{tool.name}</strong>
          <Badge tone="accent">FFmpeg 镜头切点 + 16kHz 节拍卡点</Badge>
          <span className="hh-xs hh-muted">
            左栏配置素材池与混剪开关 · 右栏设定输出数量并一键生成预览，全流程一屏直达
          </span>
        </div>
        <InlineMediaUploadButton
          label="上传视频 / BGM 素材"
          onUploaded={(first, all) => {
            const audios = all.filter((p) => /\.(mp3|wav|m4a|aac|flac|ogg)$/i.test(p));
            const videos = all.filter((p) => /\.(mp4|mov|m4v|mkv|webm)$/i.test(p));
            if (audios[0]) {
              setMusicPath(audios[0]);
              setEnableBgmTrack(true);
            }
            if (videos.length > 0) setMediaPaths((prev) => Array.from(new Set([...prev, ...videos])));
            else if (first.includes("/")) setMediaDir(first.split("/").slice(0, -1).join("/") || "media");
          }}
        />
      </div>

      {/* 一屏双栏工作室网格 */}
      <div className={s.smartMixGrid}>
        {/* ==================== 左栏：素材池导入 + 画幅/单段时长 + 去重/转场/配乐/配音开关 ==================== */}
        <div className={s.smartMixCol}>
          <div className={s.smartMixSectionTitle}>
            <span className="hh-row hh-gap-1" style={{ alignItems: "center" }}>
              <Layers size={14} />
              <span>1. 素材池与配乐导入</span>
            </span>
            {mediaPaths.length > 0 && <Badge tone="info">已选 {mediaPaths.length} 个视频</Badge>}
          </div>

          <FormGrid cols={2}>
            <Field label="素材池目录" hint="自动扫描目录内视频">
              <SandboxPathInput
                mode="folder"
                size="sm"
                value={mediaDir}
                onChange={setMediaDir}
                title="选择混剪素材池目录"
              />
            </Field>
            <Field label="或指定多个视频（可选）" hint="优先于左侧文件夹">
              <SandboxPathInput
                mode="files"
                size="sm"
                filters={VIDEO_FILE_FILTERS}
                values={mediaPaths}
                onChangeValues={setMediaPaths}
                title="多选混剪视频素材"
                placeholder="点击浏览多选视频…"
              />
            </Field>
          </FormGrid>

          <Field label="卡点配乐文件 (BGM)" hint="自动 16kHz PCM 提取鼓点节拍并对齐切镜">
            <SandboxPathInput
              mode="file"
              size="sm"
              filters={AUDIO_FILE_FILTERS}
              value={musicPath}
              onChange={setMusicPath}
              title="选择 BGM 背景音乐文件"
              suggestions={["media/bgm_epic.wav"]}
            />
          </Field>

          <div className={s.smartMixSectionTitle} style={{ marginTop: 2 }}>
            <span className="hh-row hh-gap-1" style={{ alignItems: "center" }}>
              <Scissors size={14} />
              <span>2. 画幅与单段时长策略</span>
            </span>
          </div>

          <FormGrid cols={2}>
            <Field label="混剪算法模式">
              <Select size="sm" value={mixMode} options={MIX_MODE_OPTIONS} onChange={(e) => setMixMode(e.target.value)} />
            </Field>
            <Field label="目标成片画幅">
              <Select size="sm" value={ratio} options={RATIO_OPTIONS} onChange={(e) => setRatio(e.target.value)} />
            </Field>
            <Field label="时长控制模式">
              <Select size="sm" value={durMode} options={DUR_MODE_OPTIONS} onChange={(e) => setDurMode(e.target.value)} />
            </Field>
            <Field label="单段 / 目标秒数 (秒)">
              <Input
                size="sm"
                type="number"
                min={2}
                max={600}
                mono
                value={targetSec}
                onChange={(e) => setTargetSec(e.target.value)}
              />
            </Field>
          </FormGrid>

          <div className={s.smartMixSectionTitle} style={{ marginTop: 2 }}>
            <span className="hh-row hh-gap-1" style={{ alignItems: "center" }}>
              <Music size={14} />
              <span>3. 去重 / 转场 / 配乐 / 配音开关</span>
            </span>
          </div>

          <div className={s.smartMixSwitchGrid}>
            <div className={s.smartMixSwitchPill}>
              <span>内容指纹自动去重</span>
              <Switch checked={autoDedup} onChange={setAutoDedup} />
            </div>
            <div className={s.smartMixSwitchPill}>
              <span>智能镜头转场切点</span>
              <Switch checked={smartSceneCut} onChange={setSmartSceneCut} />
            </div>
            <div className={s.smartMixSwitchPill}>
              <span>挂载配乐鼓点卡点</span>
              <Switch checked={enableBgmTrack} onChange={setEnableBgmTrack} />
            </div>
            <div className={s.smartMixSwitchPill}>
              <span>保留原片配音/人声</span>
              <Switch checked={keepAudio} onChange={setKeepAudio} />
            </div>
            <div className={s.smartMixSwitchPill}>
              <span>画面自动裁切铺满</span>
              <Switch checked={cropFill} onChange={setCropFill} />
            </div>
            <div className={s.smartMixSwitchPill}>
              <span>直接渲染可播 MP4</span>
              <Switch checked={exportMp4} onChange={setExportMp4} />
            </div>
          </div>
        </div>

        {/* ==================== 右栏：输出目录 + 生成数量 + 一键混剪进度面板 + 成片列表预览 ==================== */}
        <div className={s.smartMixCol}>
          <div className={s.smartMixActionBox}>
            <div className={s.smartMixSectionTitle} style={{ borderBottomColor: "color-mix(in srgb, var(--accent) 24%, var(--border))" }}>
              <span className="hh-row hh-gap-1" style={{ alignItems: "center" }}>
                <FolderOutput size={14} />
                <span>4. 输出目录、生成数量与一键执行</span>
              </span>
              <Badge tone="accent">支持直出 MP4 + 剪映草稿</Badge>
            </div>

            <FormGrid cols={2}>
              <Field label="MP4 成片输出目录">
                <SandboxPathInput
                  mode="folder"
                  size="sm"
                  value={outputDir}
                  onChange={setOutputDir}
                  title="选择混剪 MP4 输出目录"
                />
              </Field>
              <Field label="剪映草稿输出目录">
                <SandboxPathInput
                  mode="folder"
                  size="sm"
                  value={exportDraftDir}
                  onChange={setExportDraftDir}
                  title="选择剪映草稿输出目录"
                />
              </Field>
              <Field label="生成混剪数量 (1~10 套)">
                <Input
                  size="sm"
                  type="number"
                  min={1}
                  max={10}
                  mono
                  value={variantCount}
                  onChange={(e) => setVariantCount(e.target.value)}
                />
              </Field>
              <Field label="成片文件名前缀">
                <Input size="sm" value={fileName} onChange={(e) => setFileName(e.target.value)} />
              </Field>
            </FormGrid>

            <div className="hh-row-wrap hh-gap-2" style={{ marginTop: 2 }}>
              <Button
                variant="primary"
                icon={<Sparkles size={14} />}
                style={{ flex: "1 1 210px" }}
                loading={task.isBusy("plan")}
                onClick={() => void runSmartMixPlan(false)}
              >
                {exportMp4 ? "一键开始混剪并导出 MP4 成片" : "一键开始分析并生成混剪方案"}
              </Button>
              <Button
                variant="soft"
                icon={<Scissors size={14} />}
                iconRight={<ArrowRight size={14} />}
                style={{ flex: "1 1 210px" }}
                loading={task.isBusy("transfer")}
                onClick={() => void runSmartMixPlan(true)}
              >
                生成成片 + 转入花花剪辑与草稿
              </Button>
            </div>

            <TaskStatusPanel task={task} runningHint="正在调用 FFmpeg 分析镜头切换点 + 16kHz PCM 节拍并渲染成片…" />
          </div>

          {/* 内部滚动区：混剪统计 + 在线成片预览 + 方案明细列表 */}
          <div className={s.smartMixResultScroll}>
            {res ? (
              <>
                <div className={s.smartMixMiniStats}>
                  <div className={s.smartMixMiniStat}>
                    <div className="hh-xs hh-subtle">有效素材</div>
                    <strong className="hh-mono">
                      <Film size={11} style={{ marginRight: 3, verticalAlign: "middle" }} />
                      {res.uniqueMediaCount ?? 0} 个
                    </strong>
                  </div>
                  <div className={s.smartMixMiniStat}>
                    <div className="hh-xs hh-subtle">镜头切点</div>
                    <strong className="hh-mono">
                      <Scissors size={11} style={{ marginRight: 3, verticalAlign: "middle" }} />
                      {res.sceneCutsDetected ?? 0} 处
                    </strong>
                  </div>
                  <div className={s.smartMixMiniStat}>
                    <div className="hh-xs hh-subtle">音乐鼓点</div>
                    <strong className="hh-mono">
                      <AudioWaveform size={11} style={{ marginRight: 3, verticalAlign: "middle" }} />
                      {res.beatsDetectedCount ?? 0} 处
                    </strong>
                  </div>
                  <div className={s.smartMixMiniStat}>
                    <div className="hh-xs hh-subtle">指纹去重</div>
                    <strong className="hh-mono">
                      <CopyCheck size={11} style={{ marginRight: 3, verticalAlign: "middle" }} />
                      {res.deduplicatedCount ?? 0} 个
                    </strong>
                  </div>
                </div>

                {res.exportedMp4Path && (
                  <Alert
                    tone="success"
                    title={`已渲染混剪成片：${String(res.exportedMp4Path).split(/[\\/]/).pop() || res.exportedMp4Path}`}
                    actions={
                      <div className="hh-row hh-gap-1">
                        <Button size="sm" variant="soft" icon={<Play size={12} />} onClick={() => setShowPreview((v) => !v)}>
                          {showPreview ? "收起画面" : "试看成片"}
                        </Button>
                        <a
                          href={authMediaUrl(`/api/v1/sandbox/media?path=${encodeURIComponent(res.exportedMp4Path)}`)}
                          download={String(res.exportedMp4Path).split(/[\\/]/).pop() || "smart_mix.mp4"}
                          className="hh-btn hh-btn--primary hh-btn--sm"
                        >
                          <Download size={12} />
                          <span>下载</span>
                        </a>
                      </div>
                    }
                  >
                    <div className="hh-xs hh-mono">输出路径：{res.exportedMp4Path}</div>
                    {res.draftExport?.draftDir && (
                      <div className="hh-xs hh-mono" style={{ marginTop: 2 }}>
                        剪映草稿：{res.draftExport.draftDir}
                      </div>
                    )}
                    {showPreview && (
                      <video
                        key={res.exportedMp4Path}
                        controls
                        src={authMediaUrl(`/api/v1/sandbox/media?path=${encodeURIComponent(res.exportedMp4Path)}`)}
                        style={{
                          width: "100%",
                          maxHeight: 195,
                          borderRadius: "var(--r-sm)",
                          background: "#000",
                          marginTop: 8,
                        }}
                      />
                    )}
                  </Alert>
                )}

                {removedDuplicates.length > 0 && (
                  <div className="hh-xs hh-subtle hh-mono">
                    已自动剔除重复素材：{removedDuplicates.join("；")}
                  </div>
                )}

                <div className="hh-row hh-between hh-xs">
                  <strong>生成混剪成片与编排清单（共 {variants.length} 套）</strong>
                  <span className="hh-subtle">{res.analysisEngine || "ffmpeg_scene_pcm16k"}</span>
                </div>

                {variants.length === 0 ? (
                  <EmptyState compact title="未生成混剪片段" description="请确认素材池目录中存在有效视频文件。" />
                ) : (
                  <div className="hh-col hh-gap-2">
                    {variants.map((v: any) => (
                      <Card key={v.variantIndex} variant="inset">
                        <div className="hh-row hh-between hh-gap-2" style={{ marginBottom: 6 }}>
                          <span className="hh-strong hh-xs">混剪成片方案 #{v.variantIndex}</span>
                          <div className="hh-row hh-gap-1">
                            <Badge tone="accent">{v.ratio}</Badge>
                            <Badge>
                              {v.totalSec}s · {(v.clips || []).length} 段镜头
                            </Badge>
                          </div>
                        </div>
                        <div className="hh-col" style={{ gap: 3 }}>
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
              </>
            ) : (
              <EmptyState
                cat
                compact
                title="准备就绪 · 等待一键开始混剪"
                description="左侧选好素材池与策略开关，在上方设定生成套数后点击「一键开始混剪并导出 MP4 成片」，所有进度与成片预览将在此处一屏呈现。"
              />
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
