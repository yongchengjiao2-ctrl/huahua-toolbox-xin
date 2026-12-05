import { useMemo, useState } from "react";
import { AlertTriangle, CheckCircle2, Film, Moon, ScanLine, Search } from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api } from "@/core/api";
import {
  Badge,
  Button,
  EmptyState,
  Field,
  FormGrid,
  Input,
  Page,
  PageHeader,
  Panel,
  Segmented,
  StatCard,
  Table,
} from "@/ui";
import { useEditStore } from "./editStore";
import { BatchLayout, StepLabel } from "./BatchLayout";
import { SandboxBar } from "./SandboxBar";
import { SandboxPathInput } from "./SandboxPathInput";
import { TaskStatusPanel } from "./TaskStatusPanel";
import { useEditTask } from "./useEditTask";
import s from "./editing.module.css";

export default function VideoBorderDetector({ tool }: ToolPageProps) {
  const results = useEditStore((st) => st.borderResults);
  const patchStore = useEditStore((st) => st.patch);
  const task = useEditTask();

  const [targetPath, setTargetPath] = useState("media");
  const [interval, setIntervalVal] = useState("0.3");
  const [threshold, setThreshold] = useState("24");
  const [minPx, setMinPx] = useState("8");
  const [filter, setFilter] = useState<"all" | "hit" | "pass">("all");

  const runScan = async () => {
    const res = await task.run(
      "scan",
      "扫描视频黑边与黑场",
      () =>
        api<{ results: any[] }>("/api/v1/editing/border-detector/scan", {
          method: "POST",
          body: {
            targetPath: targetPath.trim() || "media",
            sampleIntervalSeconds: Number(interval || 0.3),
            blackThreshold: Number(threshold || 24),
            minimumBorderPixels: Number(minPx || 8),
            minimumBorderFraction: 0.02,
          },
        }),
      {
        success: (r) => `黑边检测完成：共扫描 ${(r.results || []).length} 个视频`,
      }
    );
    if (res) {
      patchStore({ borderResults: res.results || [] });
    }
  };

  const passCount = useMemo(() => results.filter((r) => r.status === "通过").length, [results]);
  const hitCount = useMemo(() => results.filter((r) => r.status === "发现黑边").length, [results]);
  const blackSamples = useMemo(() => results.reduce((sum, r) => sum + Number(r.fullBlackSampleCount || 0), 0), [results]);

  const filtered = useMemo(() => {
    if (filter === "hit") return results.filter((r) => r.status === "发现黑边");
    if (filter === "pass") return results.filter((r) => r.status === "通过");
    return results;
  }, [results, filter]);

  return (
    <Page>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="逐视频采样检测上下左右四边黑边像素占比与整屏黑场时间码，交付前快速排除黑边隐患"
      />

      <SandboxBar />

      <BatchLayout
        paramsWidth={340}
        params={
          <Panel title="扫描参数" icon={<ScanLine />}>
            <div className={s.formStack}>
              <StepLabel n={1}>检测目标</StepLabel>
              <Field label="视频文件或成片目录" hint="样片含 ep02_letterbox_test.mp4 真实上下黑边">
                <SandboxPathInput value={targetPath} onChange={setTargetPath} />
              </Field>

              <StepLabel n={2}>采样与阈值</StepLabel>
              <Field label="采样间隔 (秒)" hint="越小越精细，范围 0.1~5 秒">
                <Input type="number" step="0.1" min={0.1} max={5} value={interval} onChange={(e) => setIntervalVal(e.target.value)} />
              </Field>
              <FormGrid cols={2}>
                <Field label="黑场亮度阈值" hint="0~255">
                  <Input type="number" min={8} max={80} value={threshold} onChange={(e) => setThreshold(e.target.value)} />
                </Field>
                <Field label="最小黑边 (px)" hint="2~200">
                  <Input type="number" min={2} max={200} value={minPx} onChange={(e) => setMinPx(e.target.value)} />
                </Field>
              </FormGrid>

              <StepLabel n={3}>开始体检</StepLabel>
              <Button variant="primary" block icon={<Search />} loading={task.isBusy("scan")} onClick={runScan}>
                开始扫描黑边与黑场时间码
              </Button>
            </div>
          </Panel>
        }
        results={
          <>
            <TaskStatusPanel task={task} runningHint="正在调用 FFmpeg cropdetect + blackframe 逐视频采样分析…" />

            {results.length > 0 ? (
              <>
                <div className={s.statsRow}>
                  <StatCard label="扫描视频总数" value={results.length} unit="个" icon={<Film />} />
                  <StatCard label="全画幅通过" value={passCount} unit="个" icon={<CheckCircle2 />} />
                  <StatCard label="发现黑边异常" value={hitCount} unit="个" icon={<AlertTriangle />} />
                  <StatCard label="整屏黑场过渡" value={blackSamples} unit="帧" icon={<Moon />} />
                </div>

                <Panel
                  title="视频四边黑边体检报告"
                  icon={<ScanLine />}
                  actions={
                    <Segmented
                      value={filter}
                      onChange={setFilter}
                      items={[
                        { value: "all", label: "全部", count: results.length },
                        { value: "hit", label: "发现黑边", count: hitCount },
                        { value: "pass", label: "通过", count: passCount },
                      ]}
                    />
                  }
                  flush
                >
                  <Table
                    flush
                    compact
                    data={filtered}
                    rowKey={(r: any, i) => r.displayPath || `${r.fileName}-${i}`}
                    empty="当前筛选下无结果"
                    columns={[
                      {
                        key: "file",
                        title: "视频文件",
                        sortValue: (r: any) => r.fileName || "",
                        render: (r: any) => (
                          <div className={s.pathCell}>
                            <span className="hh-strong">{r.fileName}</span>
                            <span className={s.pathSub}>{r.displayPath}</span>
                          </div>
                        ),
                      },
                      {
                        key: "res",
                        title: "分辨率 / 时长",
                        width: 140,
                        render: (r: any) => (
                          <span className="hh-mono">
                            {r.width}×{r.height} · {Number(r.durationSeconds || 0).toFixed(1)}s
                          </span>
                        ),
                      },
                      {
                        key: "viz",
                        title: "四边示意",
                        width: 94,
                        render: (r: any) => {
                          const inc = (r.incidents || [])[0];
                          const padTop = inc && r.height > 0 ? Math.min(16, Math.round((inc.topPixels / r.height) * 50)) : 0;
                          const padBot = inc && r.height > 0 ? Math.min(16, Math.round((inc.bottomPixels / r.height) * 50)) : 0;
                          const padLeft = inc && r.width > 0 ? Math.min(20, Math.round((inc.leftPixels / r.width) * 72)) : 0;
                          const padRight = inc && r.width > 0 ? Math.min(20, Math.round((inc.rightPixels / r.width) * 72)) : 0;
                          const innerW = Math.max(16, 72 - padLeft - padRight);
                          const innerH = Math.max(12, 50 - padTop - padBot);
                          return (
                            <div className={s.borderViz}>
                              <div className={s.borderVizInner} style={{ width: innerW, height: innerH }}>
                                画面
                              </div>
                            </div>
                          );
                        },
                      },
                      {
                        key: "status",
                        title: "状态",
                        width: 96,
                        render: (r: any) => <Badge tone={r.status === "通过" ? "success" : "danger"}>{r.status}</Badge>,
                      },
                      {
                        key: "summary",
                        title: "精确异常时间码与像素占比",
                        render: (r: any) => <span className="hh-small">{r.summary}</span>,
                      },
                    ]}
                  />
                </Panel>
              </>
            ) : (
              <Panel>
                <EmptyState
                  cat
                  title="还没有检测报告"
                  description="选择视频目录并点击左侧「开始扫描黑边与黑场时间码」生成四边像素体检报告。"
                />
              </Panel>
            )}
          </>
        }
      />
    </Page>
  );
}
