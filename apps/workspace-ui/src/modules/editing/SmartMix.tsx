import { useState } from "react";
import { ArrowRight, AudioWaveform, CopyCheck, Film, Layers, Scissors, Sparkles } from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api } from "@/core/api";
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
} from "@/ui";
import { useEditStore } from "./editStore";
import { RATIO_OPTIONS, type EditProject } from "./editTypes";
import { BatchLayout, StepLabel } from "./BatchLayout";
import { SandboxBar } from "./SandboxBar";
import { SandboxPathInput } from "./SandboxPathInput";
import { TaskStatusPanel } from "./TaskStatusPanel";
import { useEditTask } from "./useEditTask";
import s from "./editing.module.css";

const MIX_MODE_OPTIONS = [
  { value: "beat_sync", label: "音乐节奏卡点 (Beat Sync)" },
  { value: "highlight", label: "高光优先排序" },
  { value: "sequential", label: "章节顺序混剪" },
];

const DUR_MODE_OPTIONS = [
  { value: "fixed", label: "固定时长" },
  { value: "range", label: "区间时长" },
  { value: "free", label: "高光占比%" },
];

export default function SmartMix({ tool }: ToolPageProps) {
  const res = useEditStore((st) => st.smartMixResult);
  const patchStore = useEditStore((st) => st.patch);
  const setActiveProject = useEditStore((st) => st.setActiveProject);
  const task = useEditTask();

  const [mediaDir, setMediaDir] = useState("media");
  const [musicPath, setMusicPath] = useState("media/bgm_epic.wav");
  const [mixMode, setMixMode] = useState("beat_sync");
  const [durMode, setDurMode] = useState("fixed");
  const [targetSec, setTargetSec] = useState("6");
  const [ratio, setRatio] = useState("9:16");
  const [variantCount, setVariantCount] = useState("3");

  const runSmartMixPlan = async (transferAndExport: boolean) => {
    const sec = Math.max(2, Number(targetSec || 6));
    const count = Math.max(1, Math.min(10, Number(variantCount || 3)));
    const data = await task.run(
      transferAndExport ? "transfer" : "plan",
      transferAndExport ? "生成混剪并转入时间线" : "生成去重混剪方案",
      () =>
        api<any>("/api/v1/editing/smart-mix/plan", {
          method: "POST",
          body: {
            mediaDir: mediaDir.trim() || "media",
            musicPath: musicPath.trim(),
            mixMode,
            durationMode: durMode,
            targetSec: sec,
            minSec: Math.max(2, sec - 2),
            maxSec: sec + 4,
            highlightPercent: 60,
            ratio,
            variantCount: count,
            createEditProject: transferAndExport,
            exportDraftDir: transferAndExport ? "drafts" : "",
          },
        }),
      {
        success: (r) =>
          transferAndExport && r.project
            ? "混剪方案已转入花花剪辑并生成剪映草稿"
            : `已生成 ${(r.variants || []).length} 套互不重复的混剪方案`,
      }
    );

    if (!data) return;
    patchStore({ smartMixResult: data });
    if (transferAndExport && data.project) {
      setActiveProject(data.project as EditProject);
      navigate("huahua-edit");
    }
  };

  const variants = res?.variants || [];
  const removedDuplicates: string[] = res?.removedDuplicates || [];

  return (
    <Page>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="对素材池自动去重并按音乐节拍或高光得分编排多套不重复混剪方案，可一键转入时间线"
      />

      <SandboxBar />

      <BatchLayout
        paramsWidth={350}
        params={
          <Panel title="混剪参数配置" icon={<Layers />}>
            <div className={s.formStack}>
              <StepLabel n={1}>输入素材</StepLabel>
              <Field label="素材池目录" hint="自动计算内容指纹剔除重复文件">
                <SandboxPathInput value={mediaDir} onChange={setMediaDir} />
              </Field>
              <Field label="卡点音乐路径" hint="可选，用于自动提取鼓点节拍">
                <SandboxPathInput value={musicPath} onChange={setMusicPath} suggestions={["media/bgm_epic.wav"]} />
              </Field>

              <StepLabel n={2}>节奏与画幅</StepLabel>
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

              <StepLabel n={3}>执行编排</StepLabel>
              <Button variant="primary" block icon={<Sparkles />} loading={task.isBusy("plan")} onClick={() => runSmartMixPlan(false)}>
                生成去重混剪方案
              </Button>
              <Button variant="soft" block icon={<Scissors />} iconRight={<ArrowRight />} loading={task.isBusy("transfer")} onClick={() => runSmartMixPlan(true)}>
                生成并转入花花剪辑 + 草稿
              </Button>
            </div>
          </Panel>
        }
        results={
          <>
            <TaskStatusPanel task={task} />
            {res ? (
              <>
                <div className={s.statsRow}>
                  <StatCard label="独立有效素材" value={res.uniqueMediaCount ?? 0} unit="个" icon={<Film />} />
                  <StatCard label="指纹去重剔除" value={res.deduplicatedCount ?? 0} unit="个" icon={<CopyCheck />} />
                  <StatCard label="检出音乐节拍" value={res.beatsDetectedCount ?? 0} unit="处" icon={<AudioWaveform />} />
                </div>

                {removedDuplicates.length > 0 && (
                  <Alert tone="info" title={`已自动去重剔除 ${removedDuplicates.length} 个重复素材`}>
                    <div className="hh-xs hh-mono">{removedDuplicates.join("；")}</div>
                  </Alert>
                )}

                <Panel title="混剪编排方案" subtitle={`共 ${variants.length} 套`}>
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
                  description="配置素材池与节奏策略后，点击左侧「生成去重混剪方案」查看多套卡点编排。"
                />
              </Panel>
            )}
          </>
        }
      />
    </Page>
  );
}
