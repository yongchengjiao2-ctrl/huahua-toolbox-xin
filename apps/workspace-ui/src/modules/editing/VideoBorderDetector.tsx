import { useEffect, useMemo, useState } from "react";
import { AlertTriangle, CheckCircle2, Download, Film, Moon, ScanLine, Search, XOctagon } from "lucide-react";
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
  Switch,
  Table,
  toast,
} from "@/ui";
import { useEditStore } from "./editStore";
import { BatchLayout, StepLabel } from "./BatchLayout";
import { InlineMediaUploadButton, useEditingRuntime } from "./SandboxBar";
import { SandboxPathInput, VIDEO_FILE_FILTERS } from "./SandboxPathInput";
import { TaskStatusPanel } from "./TaskStatusPanel";
import { useEditTask } from "./useEditTask";
import s from "./editing.module.css";

function BorderPreviewThumb({ previewUrl, title }: { previewUrl: string; title: string }) {
  const [src, setSrc] = useState<string>("");

  useEffect(() => {
    let alive = true;
    let objUrl = "";
    api<Response>(previewUrl, { raw: true, skipAuthPrompt: true })
      .then((resp) => resp.blob())
      .then((blob) => {
        if (!alive) return;
        objUrl = URL.createObjectURL(blob);
        setSrc(objUrl);
      })
      .catch(() => undefined);
    return () => {
      alive = false;
      if (objUrl) URL.revokeObjectURL(objUrl);
    };
  }, [previewUrl]);

  if (!src) return null;
  return (
    <a href={src} target="_blank" rel="noreferrer" title={`点击查看大图：${title}`}>
      <img
        src={src}
        alt={title}
        style={{
          width: 96,
          height: 58,
          objectFit: "cover",
          borderRadius: 6,
          border: "1px solid var(--border)",
          display: "block",
        }}
      />
    </a>
  );
}

export default function VideoBorderDetector({ tool }: ToolPageProps) {
  useEditingRuntime();

  const results = useEditStore((st) => st.borderResults);
  const patchStore = useEditStore((st) => st.patch);
  const task = useEditTask();

  const [targetPath, setTargetPath] = useState("media");
  const [interval, setIntervalVal] = useState("0.3");
  const [threshold, setThreshold] = useState("24");
  const [pureBlackThreshold, setPureBlackThreshold] = useState("18");
  const [minPx, setMinPx] = useState("8");
  const [generatePreviews, setGeneratePreviews] = useState(true);
  const [filter, setFilter] = useState<"all" | "hit" | "fail" | "pass">("all");

  const runScan = async () => {
    const res = await task.run(
      "scan",
      "执行 6 点位纯黑边与黑场扫描",
      () =>
        api<{ results: any[] }>("/api/v1/editing/border-detector/scan", {
          method: "POST",
          body: {
            targetPath: targetPath.trim() || "media",
            sampleIntervalSeconds: Number(interval || 0.3),
            blackThreshold: Number(threshold || 24),
            pureBlackThreshold: Number(pureBlackThreshold || 18),
            minimumBorderPixels: Number(minPx || 8),
            minimumBorderFraction: 0.02,
            generatePreviews,
          },
        }),
      {
        success: (r) => {
          const list = r.results || [];
          const hits = list.filter((x: any) => x.status === "发现黑边").length;
          const fails = list.filter((x: any) => x.status === "读取失败").length;
          if (fails > 0) {
            return {
              text: `扫描完成：共 ${list.length} 个视频（发现黑边 ${hits} 个，读取失败/超时拦截 ${fails} 个，绝不假放行）`,
              tone: "warning",
            };
          }
          return `6 点位纯黑边扫描完成：共 ${list.length} 个视频（发现黑边 ${hits} 个）`;
        },
      }
    );
    if (res) {
      patchStore({ borderResults: res.results || [] });
    }
  };

  const exportHtmlReport = async () => {
    if (results.length === 0) return;
    await task.run(
      "report",
      "生成并下载 HTML 黑边检测报告",
      async () => {
        try {
          const rep = await api<{ reportUrl: string; displayPath: string }>("/api/v1/editing/border-detector/report", {
            method: "POST",
            body: {
              scanTarget: targetPath.trim() || "media",
              results,
            },
          });
          if (rep?.reportUrl) {
            const resp = await api<Response>(`${rep.reportUrl}&download=1`, { raw: true });
            const blob = await resp.blob();
            const url = URL.createObjectURL(blob);
            const a = document.createElement("a");
            a.href = url;
            a.download = `视频黑边检测报告_${new Date().toISOString().slice(0, 10)}.html`;
            a.click();
            window.setTimeout(() => URL.revokeObjectURL(url), 5000);
            return rep;
          }
        } catch {
          // 路由未挂载时降级为浏览器本地生成 HTML 报告下载
          const rows = results
            .map(
              (r) =>
                `<tr><td>${r.fileName || ""}</td><td>${r.width}x${r.height}</td><td>${r.status}</td><td>${r.summary || r.error || ""}</td></tr>`
            )
            .join("");
          const html = `<!doctype html><html lang="zh-CN"><meta charset="utf-8"><title>视频黑边检测报告</title><body style="font-family:Microsoft YaHei,sans-serif;padding:24px"><h1>视频黑边检测报告（6 点位纯黑核验）</h1><p>目标：${targetPath}</p><table border="1" cellspacing="0" cellpadding="8"><thead><tr><th>文件</th><th>分辨率</th><th>状态</th><th>详情</th></tr></thead><tbody>${rows}</tbody></table></body></html>`;
          const blob = new Blob([html], { type: "text/html;charset=utf-8" });
          const url = URL.createObjectURL(blob);
          const a = document.createElement("a");
          a.href = url;
          a.download = `视频黑边检测报告_${new Date().toISOString().slice(0, 10)}.html`;
          a.click();
          window.setTimeout(() => URL.revokeObjectURL(url), 5000);
          toast.info("已本地导出 HTML 检测报告");
        }
        return true;
      },
      { success: "已生成并下载交互式 HTML 黑边检测报告（含对比图与筛选器）" }
    );
  };

  const passCount = useMemo(() => results.filter((r) => r.status === "通过").length, [results]);
  const hitCount = useMemo(() => results.filter((r) => r.status === "发现黑边").length, [results]);
  const failCount = useMemo(() => results.filter((r) => r.status === "读取失败").length, [results]);
  const blackSamples = useMemo(() => results.reduce((sum, r) => sum + Number(r.fullBlackSampleCount || 0), 0), [results]);

  const filtered = useMemo(() => {
    if (filter === "hit") return results.filter((r) => r.status === "发现黑边");
    if (filter === "fail") return results.filter((r) => r.status === "读取失败");
    if (filter === "pass") return results.filter((r) => r.status === "通过");
    return results;
  }, [results, filter]);

  return (
    <Page width="full">
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="6 点位 split=6 纯黑边核验（避开暗场误报），超时或 FFmpeg 异常严格 Fail-Closed 拦截绝不假放行，支持抽帧对比图与可下载 HTML 报告"
        badge={<Badge tone="accent">split=6 纯黑检测 · Fail-Closed</Badge>}
        actions={
          <div className="hh-row hh-gap-2">
            <InlineMediaUploadButton
              label="上传待检视频"
              subdir="media"
              accept=".mp4,.mov,.m4v,.mkv,.webm"
              onUploaded={(first) => setTargetPath(first)}
            />
            {results.length > 0 && (
              <Button size="sm" variant="soft" icon={<Download />} loading={task.isBusy("report")} onClick={exportHtmlReport}>
                下载 HTML 检测报告
              </Button>
            )}
          </div>
        }
      />

      <BatchLayout
        paramsWidth={350}
        params={
          <Panel title="扫描参数" icon={<ScanLine />}>
            <div className={s.formStack}>
              <StepLabel n={1}>检测目标（单文件或文件夹）</StepLabel>
              <Field label="视频文件或成片目录" hint="点击浏览可直接选择单个视频或整个目录">
                <SandboxPathInput
                  mode="file-or-folder"
                  filters={VIDEO_FILE_FILTERS}
                  value={targetPath}
                  onChange={setTargetPath}
                  title="选择待检测的视频文件或目录"
                />
              </Field>

              <StepLabel n={2}>6 点位纯黑采样与阈值</StepLabel>
              <FormGrid cols={2}>
                <Field label="采样间隔 (秒)" hint="0.1~5 秒">
                  <Input type="number" step="0.1" min={0.1} max={5} value={interval} onChange={(e) => setIntervalVal(e.target.value)} />
                </Field>
                <Field label="最小黑边 (px)" hint="2~200">
                  <Input type="number" min={2} max={200} value={minPx} onChange={(e) => setMinPx(e.target.value)} />
                </Field>
              </FormGrid>
              <FormGrid cols={2}>
                <Field label="粗检亮度阈值" hint="cropdetect (8~80)">
                  <Input type="number" min={8} max={80} value={threshold} onChange={(e) => setThreshold(e.target.value)} />
                </Field>
                <Field label="纯黑边核验阈值" hint="默认 18，避开暗场误报">
                  <Input type="number" min={4} max={48} value={pureBlackThreshold} onChange={(e) => setPureBlackThreshold(e.target.value)} />
                </Field>
              </FormGrid>
              <Switch label="检出黑边时自动抽取红框标注对比 JPG 预览图" checked={generatePreviews} onChange={setGeneratePreviews} />

              <StepLabel n={3}>开始体检</StepLabel>
              <Button variant="primary" block icon={<Search />} loading={task.isBusy("scan")} onClick={runScan}>
                开始 6 点位纯黑边扫描
              </Button>
            </div>
          </Panel>
        }
        results={
          <>
            <TaskStatusPanel task={task} runningHint="正在调用 FFmpeg split=6 四边纯黑检测 + 抽帧对比分析…" />

            {results.length > 0 ? (
              <>
                <div className={s.statsRow}>
                  <StatCard label="扫描视频总数" value={results.length} unit="个" icon={<Film />} />
                  <StatCard label="全画幅通过" value={passCount} unit="个" icon={<CheckCircle2 />} />
                  <StatCard label="发现黑边异常" value={hitCount} unit="个" icon={<AlertTriangle />} />
                  <StatCard label="超时/读取失败" value={failCount} unit="个" icon={<XOctagon />} />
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
                        { value: "fail", label: "读取失败", count: failCount },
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
                        width: 136,
                        render: (r: any) => (
                          <span className="hh-mono">
                            {r.width}×{r.height} · {Number(r.durationSeconds || 0).toFixed(1)}s
                          </span>
                        ),
                      },
                      {
                        key: "viz",
                        title: "四边 / 对比帧",
                        width: 112,
                        render: (r: any) => {
                          const inc = (r.incidents || [])[0];
                          if (inc?.previewUrl) {
                            return <BorderPreviewThumb previewUrl={inc.previewUrl} title={`${r.fileName} ${inc.timeRangeText || ""}`} />;
                          }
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
                        width: 102,
                        render: (r: any) => (
                          <Badge tone={r.status === "通过" ? "success" : r.status === "读取失败" ? "warning" : "danger"}>
                            {r.status}
                          </Badge>
                        ),
                      },
                      {
                        key: "summary",
                        title: "精确异常时间码与像素占比",
                        render: (r: any) => (
                          <div className={s.pathCell}>
                            <span className="hh-small">{r.summary}</span>
                            {r.errorCode && (
                              <span className="hh-xs hh-danger">
                                [Fail-Closed · {r.errorCode}] {r.error}
                              </span>
                            )}
                          </div>
                        ),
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
                  description="选择单个视频或视频目录后，点击左侧「开始 6 点位纯黑边扫描」生成四边像素与对比图体检报告。"
                />
              </Panel>
            )}
          </>
        }
      />
    </Page>
  );
}
