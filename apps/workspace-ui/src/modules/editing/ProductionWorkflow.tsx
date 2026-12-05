import { useCallback, useEffect } from "react";
import { CheckCircle2, PauseCircle, Play, RefreshCw, Rocket, Settings2 } from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api } from "@/core/api";
import { clsx } from "@/core/format";
import {
  Badge,
  Button,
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
  Tooltip,
} from "@/ui";
import { useEditStore, type CoverStrategy, type WorkflowFields } from "./editStore";
import { RATIO_OPTIONS } from "./editTypes";
import { SandboxBar } from "./SandboxBar";
import { SandboxPathInput } from "./SandboxPathInput";
import { TaskStatusPanel } from "./TaskStatusPanel";
import { useEditTask } from "./useEditTask";
import s from "./editing.module.css";

const SPLIT_MODE_OPTIONS = [
  { value: "firstTen", label: "前 10 集加长模式 (firstTen)" },
  { value: "legacy", label: "常规 60~75s 分集 (legacy)" },
];

const FIRST_TEN_OPTIONS = [
  { value: "120", label: "120 秒（2 分钟以上）" },
  { value: "150", label: "150 秒（2 分半以上）" },
];

const COVER_STRATEGY_OPTIONS = [
  { value: "generate", label: "自动生成编号剧集封面" },
  { value: "existing", label: "使用已有编号封面文件夹" },
  { value: "skip", label: "不加剧集封面（仅裁剪）" },
];

const TRAILER_RATIO_OPTIONS = [
  { value: "16:9", label: "16:9 (1920×1080)" },
  { value: "9:16", label: "9:16 (1080×1920)" },
  { value: "4:5", label: "4:5 (1080×1350)" },
  { value: "1:1", label: "1:1 (1080×1080)" },
  { value: "3:4", label: "3:4 (1080×1440)" },
  { value: "4:3", label: "4:3 (1440×1080)" },
  { value: "21:9", label: "21:9 (2560×1080)" },
];

export function ProductionWorkflowView({ tool, forceSplit = false }: ToolPageProps & { forceSplit?: boolean }) {
  const f = useEditStore((st) => st.workflowFields);
  const cp = useEditStore((st) => st.workflowCheckpoint);
  const patchStore = useEditStore((st) => st.patch);
  const addRecentPath = useEditStore((st) => st.addRecentPath);
  const task = useEditTask();

  const updateFields = useCallback(
    (patch: Partial<WorkflowFields>) => {
      const cur = useEditStore.getState().workflowFields;
      patchStore({ workflowFields: { ...cur, ...patch } });
    },
    [patchStore]
  );

  // 分集工作流入口默认开启分集成片通道（与旧版 m8.js renderSeriesWorkflowPage 对齐）
  useEffect(() => {
    if (forceSplit && !useEditStore.getState().workflowFields.makeSplit) {
      updateFields({ makeSplit: true });
    }
  }, [forceSplit, updateFields]);

  const primaryOutDir = f.makeSplit
    ? f.splitOutputDir
    : f.coverStrategy === "generate"
      ? f.coversOutputDir
      : f.trailer
        ? f.trailerOutputDir
        : f.promoteOutputDir;

  const inspectCheckpoint = useCallback(
    async (outDir?: string) => {
      const target = (outDir ?? primaryOutDir).trim();
      if (!target) return;
      try {
        const res = await api<{ checkpoint: any }>(`/api/v1/editing/workflow/checkpoint?outputDir=${encodeURIComponent(target)}`);
        patchStore({ workflowCheckpoint: res.checkpoint || null });
      } catch {
        /* 首次未生成断点时静默忽略 */
      }
    },
    [primaryOutDir, patchStore]
  );

  useEffect(() => {
    inspectCheckpoint();
  }, [inspectCheckpoint]);

  const startWorkflowRun = async (resume: boolean, interruptAfterSteps: number) => {
    const payload = {
      title: f.title.trim() || "未命名剧集",
      inputDir: f.inputDir.trim() || "media",
      episodeCount: Math.max(1, Number(f.episodeCount || 3)),
      splitRatio: f.splitRatio,
      quality2k: Boolean(f.quality2k),
      makeSplit: Boolean(f.makeSplit),
      splitMode: f.splitMode,
      firstTenMin: Number(f.firstTenMin || 150),
      splitOutputDir: f.splitOutputDir.trim() || "workflow_out/split",
      coverStrategy: f.coverStrategy,
      makeCovers: f.coverStrategy === "generate",
      useExistingCovers: f.coverStrategy === "existing",
      skipEpisodeCover: f.coverStrategy === "skip",
      existingCoversDir: f.existingCoversDir.trim() || "covers",
      coversOutputDir: f.coversOutputDir.trim() || "workflow_out/covers",
      trailer: Boolean(f.trailer),
      trailerRatio: f.trailerRatio,
      trailerCount: Math.max(1, Number(f.trailerCount || 1)),
      trailerMinSec: Math.max(5, Number(f.trailerMinSec || 15)),
      trailerMaxSec: Math.max(5, Number(f.trailerMinSec || 15)) + 15,
      trailerMode: "fixed",
      trailerOutputDir: f.trailerOutputDir.trim() || "workflow_out/trailer",
      promote: Boolean(f.promote),
      promoteRatio: f.promoteRatio,
      promoteCount: Math.max(1, Number(f.promoteCount || 1)),
      promoteMinSec: Math.max(5, Number(f.promoteMinSec || 20)),
      promoteMaxSec: Math.max(5, Number(f.promoteMinSec || 20)) + 20,
      promoteMode: "range",
      promoteOutputDir: f.promoteOutputDir.trim() || "workflow_out/promote",
      resume,
      interruptAfterSteps,
    };

    const key = interruptAfterSteps > 0 ? "interrupt" : resume ? "resume" : "run";
    const label = interruptAfterSteps > 0 ? "模拟中途断点保存" : resume ? "断点续作工作流" : "执行剧集制作工作流";

    const res = await task.run(
      key,
      label,
      () => api<{ checkpoint: any }>("/api/v1/editing/workflow/run", { method: "POST", body: payload }),
      {
        success: (r) => {
          const nextCp = r.checkpoint;
          if (nextCp?.canResume) {
            return {
              text: `已保存断点续作文件 花花制作续作.json (${nextCp.completedCount}/${nextCp.totalCount})，点击「断点继续完成」即可接续`,
              tone: "warning",
            };
          }
          return `剧集制作工作流全部完成 (${nextCp?.completedCount ?? 0}/${nextCp?.totalCount ?? 0})`;
        },
      }
    );

    if (res?.checkpoint) {
      patchStore({ workflowCheckpoint: res.checkpoint });
      addRecentPath(payload.splitOutputDir);
    }
  };

  const hasCheckpoint = Boolean(cp && cp.status && cp.status !== "none");
  const totalCount = Number(cp?.totalCount || 0);
  const completedCount = Number(cp?.completedCount || 0);
  const pct = totalCount > 0 ? Math.round((completedCount / totalCount) * 100) : 0;

  return (
    <Page>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description={
          forceSplit
            ? "以分集成片裁剪为核心，协同生成编号封面、预告片与推剧高光并支持断点续作"
            : "分集、封面、预告与推剧四通道自由组合，严格保留独立画幅比例并自动持久化断点续作"
        }
        badge={
          hasCheckpoint ? (
            <Badge tone={cp.canResume ? "warning" : "success"}>
              {cp.canResume ? `可续作 ${completedCount}/${totalCount}` : `已完成 ${completedCount}/${totalCount}`}
            </Badge>
          ) : undefined
        }
        actions={
          <>
            <Button size="sm" icon={<RefreshCw />} onClick={() => inspectCheckpoint()}>
              检查断点
            </Button>
            <Tooltip content="执行 2 步后模拟中断并保存 花花制作续作.json">
              <Button size="sm" variant="ghost" icon={<PauseCircle />} loading={task.isBusy("interrupt")} onClick={() => startWorkflowRun(false, 2)}>
                模拟断点保存
              </Button>
            </Tooltip>
            {cp?.canResume && (
              <Button size="sm" variant="soft" icon={<Play />} loading={task.isBusy("resume")} onClick={() => startWorkflowRun(true, 0)}>
                断点继续完成 ({completedCount}/{totalCount})
              </Button>
            )}
            <Button size="sm" variant="primary" icon={<Rocket />} loading={task.isBusy("run")} onClick={() => startWorkflowRun(false, 0)}>
              开始全套制作
            </Button>
          </>
        }
      />

      <SandboxBar onChanged={() => inspectCheckpoint()} />
      <TaskStatusPanel task={task} />

      {/* -------------------------------------------------- Global Settings */}
      <Panel
        title="基础剧集与画布设置"
        icon={<Settings2 />}
        subtitle="预告比例与推剧比例各自独立生效，不覆盖主成片画幅"
      >
        <FormGrid cols={3}>
          <Field label="剧名" hint="用于 剧名-第X集 命名">
            <Input value={f.title} onChange={(e) => updateFields({ title: e.target.value })} />
          </Field>
          <Field label="原视频目录">
            <SandboxPathInput value={f.inputDir} onChange={(v) => updateFields({ inputDir: v })} />
          </Field>
          <Field label="制作集数">
            <Input
              type="number"
              min={1}
              max={200}
              value={f.episodeCount}
              onChange={(e) => updateFields({ episodeCount: Math.max(1, Number(e.target.value || 1)) })}
            />
          </Field>
          <Field label="主成片画幅">
            <Select value={f.splitRatio} options={RATIO_OPTIONS} onChange={(e) => updateFields({ splitRatio: e.target.value })} />
          </Field>
          <Field label="画布超清档位" hint="开启后按 2K 分辨率导出各通道成片">
            <div style={{ paddingTop: 6 }}>
              <Switch label="启用 2K 超清画布" checked={f.quality2k} onChange={(v) => updateFields({ quality2k: v })} />
            </div>
          </Field>
        </FormGrid>
      </Panel>

      {/* -------------------------------------------------- 4-Lane Grid */}
      <div className={s.laneGrid}>
        {/* Lane 1: Split */}
        <div className={clsx(s.lane, f.makeSplit ? s.laneOn : s.laneOff)}>
          <div className={s.laneHead}>
            <div className={s.laneTitle}>
              <span className={s.laneIdx}>1</span>
              <span>分集成片裁剪</span>
            </div>
            <Switch checked={f.makeSplit} onChange={(v) => updateFields({ makeSplit: v })} />
          </div>
          <Field label="分集规则模式">
            <Select
              size="sm"
              value={f.splitMode}
              options={SPLIT_MODE_OPTIONS}
              onChange={(e) => updateFields({ splitMode: e.target.value as "firstTen" | "legacy" })}
            />
          </Field>
          <Field label="第 2~10 集最短时长档位">
            <Select
              size="sm"
              value={String(f.firstTenMin)}
              options={FIRST_TEN_OPTIONS}
              onChange={(e) => updateFields({ firstTenMin: Number(e.target.value) })}
            />
          </Field>
          <Field label="分集输出位置">
            <SandboxPathInput size="sm" value={f.splitOutputDir} onChange={(v) => updateFields({ splitOutputDir: v })} />
          </Field>
        </div>

        {/* Lane 2: Covers */}
        <div className={clsx(s.lane, f.coverStrategy !== "skip" ? s.laneOn : s.laneOff)}>
          <div className={s.laneHead}>
            <div className={s.laneTitle}>
              <span className={s.laneIdx}>2</span>
              <span>剧集封面方案</span>
            </div>
            <Badge tone={f.coverStrategy === "skip" ? "neutral" : "accent"}>
              {f.coverStrategy === "generate" ? "自动生成" : f.coverStrategy === "existing" ? "复用已有" : "已跳过"}
            </Badge>
          </div>
          <Field label="封面处理方式">
            <Select
              size="sm"
              value={f.coverStrategy}
              options={COVER_STRATEGY_OPTIONS}
              onChange={(e) => updateFields({ coverStrategy: e.target.value as CoverStrategy })}
            />
          </Field>
          <Field label="已有编号封面目录" hint="选择「使用已有编号封面」时生效">
            <SandboxPathInput
              size="sm"
              value={f.existingCoversDir}
              disabled={f.coverStrategy !== "existing"}
              onChange={(v) => updateFields({ existingCoversDir: v })}
            />
          </Field>
          <Field label="生成封面输出位置">
            <SandboxPathInput
              size="sm"
              value={f.coversOutputDir}
              disabled={f.coverStrategy === "skip"}
              onChange={(v) => updateFields({ coversOutputDir: v })}
            />
          </Field>
        </div>

        {/* Lane 3: Trailer */}
        <div className={clsx(s.lane, f.trailer ? s.laneOn : s.laneOff)}>
          <div className={s.laneHead}>
            <div className={s.laneTitle}>
              <span className={s.laneIdx}>3</span>
              <span>预告片混剪</span>
            </div>
            <Switch checked={f.trailer} onChange={(v) => updateFields({ trailer: v })} />
          </div>
          <FormGrid cols={2}>
            <Field label="预告比例">
              <Select
                size="sm"
                value={f.trailerRatio}
                options={TRAILER_RATIO_OPTIONS}
                onChange={(e) => updateFields({ trailerRatio: e.target.value })}
              />
            </Field>
            <Field label="生成条数">
              <Input
                size="sm"
                type="number"
                min={1}
                max={50}
                value={f.trailerCount}
                onChange={(e) => updateFields({ trailerCount: Math.max(1, Number(e.target.value || 1)) })}
              />
            </Field>
          </FormGrid>
          <Field label="最短时长 (秒)">
            <Input
              size="sm"
              type="number"
              min={5}
              max={600}
              value={f.trailerMinSec}
              onChange={(e) => updateFields({ trailerMinSec: Math.max(5, Number(e.target.value || 15)) })}
            />
          </Field>
          <Field label="预告片输出位置">
            <SandboxPathInput size="sm" value={f.trailerOutputDir} onChange={(v) => updateFields({ trailerOutputDir: v })} />
          </Field>
        </div>

        {/* Lane 4: Promote */}
        <div className={clsx(s.lane, f.promote ? s.laneOn : s.laneOff)}>
          <div className={s.laneHead}>
            <div className={s.laneTitle}>
              <span className={s.laneIdx}>4</span>
              <span>推剧高光视频</span>
            </div>
            <Switch checked={f.promote} onChange={(v) => updateFields({ promote: v })} />
          </div>
          <FormGrid cols={2}>
            <Field label="推剧比例">
              <Select
                size="sm"
                value={f.promoteRatio}
                options={TRAILER_RATIO_OPTIONS}
                onChange={(e) => updateFields({ promoteRatio: e.target.value })}
              />
            </Field>
            <Field label="生成条数">
              <Input
                size="sm"
                type="number"
                min={1}
                max={50}
                value={f.promoteCount}
                onChange={(e) => updateFields({ promoteCount: Math.max(1, Number(e.target.value || 1)) })}
              />
            </Field>
          </FormGrid>
          <Field label="最短时长 (秒)">
            <Input
              size="sm"
              type="number"
              min={5}
              max={600}
              value={f.promoteMinSec}
              onChange={(e) => updateFields({ promoteMinSec: Math.max(5, Number(e.target.value || 20)) })}
            />
          </Field>
          <Field label="推剧视频输出位置">
            <SandboxPathInput size="sm" value={f.promoteOutputDir} onChange={(v) => updateFields({ promoteOutputDir: v })} />
          </Field>
        </div>
      </div>

      {/* -------------------------------------------------- Checkpoint Progress */}
      {hasCheckpoint && (
        <Panel
          title="工作流进度与断点存档"
          icon={<CheckCircle2 />}
          subtitle={cp.checkpointPath}
          actions={
            <Badge tone={cp.canResume ? "warning" : "success"}>
              {cp.canResume ? `已中断可续作 (${completedCount}/${totalCount})` : `全部完成 (${completedCount}/${totalCount})`}
            </Badge>
          }
          flush
        >
          <div style={{ padding: "12px 16px", borderBottom: "1px solid var(--border)" }} className="hh-col hh-gap-2">
            <Progress value={pct} tone={cp.canResume ? "warning" : "success"} />
            <div className="hh-xs hh-muted">
              实效预告比例：<code className="hh-mono">{cp.trailerRatio || "—"}</code> · 实效推剧比例：
              <code className="hh-mono">{cp.PromoteRatio || cp.promoteRatio || "—"}</code> · 2K 模式：
              <code className="hh-mono">{cp.quality2k ? "开启" : "关闭"}</code>
            </div>
          </div>
          <Table
            flush
            compact
            data={cp.steps || []}
            rowKey={(st: any, i) => `${st.lane}-${st.outputPath}-${i}`}
            columns={[
              { key: "lane", title: "通道", width: 100, render: (st: any) => <Badge>{st.lane}</Badge> },
              { key: "label", title: "制作项说明", render: (st: any) => <span className="hh-strong">{st.label}</span> },
              {
                key: "res",
                title: "实效画幅与分辨率",
                width: 170,
                render: (st: any) => (
                  <span className="hh-mono">
                    {st.ratio} ({st.width}×{st.height})
                  </span>
                ),
              },
              {
                key: "out",
                title: "输出路径",
                render: (st: any) => <span className={s.pathSub}>{st.outputPath}</span>,
              },
              {
                key: "status",
                title: "状态",
                width: 96,
                render: (st: any) => (st.completed ? <Badge tone="success">已完成</Badge> : <Badge tone="warning">待续作</Badge>),
              },
            ]}
          />
        </Panel>
      )}
    </Page>
  );
}

export default function ProductionWorkflow({ tool }: ToolPageProps) {
  return <ProductionWorkflowView tool={tool} />;
}
