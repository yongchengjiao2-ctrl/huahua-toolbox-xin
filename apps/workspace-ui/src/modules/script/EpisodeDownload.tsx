import { useCallback, useEffect, useMemo, useState } from "react";
import {
  Activity,
  CheckCircle2,
  Coins,
  Download,
  FileDown,
  Play,
  Puzzle,
  RefreshCw,
  RotateCw,
  ShieldAlert,
  Square,
  Wifi,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, downloadFile, errMsg, qs } from "@/core/api";
import { hideEmbeddedOverlays, isInDesktopShell } from "@/core/desktop";
import { fmtDateTime, fmtPoints } from "@/core/format";
import { useInterval } from "@/core/hooks";
import { useRoute } from "@/core/router";
import { useSession } from "@/core/session";
import {
  Alert,
  Badge,
  Button,
  Card,
  Checkbox,
  Dialog,
  EmptyState,
  ErrorState,
  Field,
  Input,
  LoadingBlock,
  Page,
  PageHeader,
  Panel,
  Progress,
  Segmented,
  Select,
  StatCard,
  Table,
  confirm,
  toast,
  type TabItem,
} from "@/ui";
import { Browser831NativePanel } from "./Browser831NativePanel";
import {
  batchStateBadge,
  shotStatusBadge,
  useScriptStore,
  type ConnectivityReport,
  type GenerationBatch,
  type GenerationShotItem,
} from "./scriptStore";
import s from "./script.module.css";

type Mode831 = "browser" | "batch";

const ACTIVE_STATES = new Set(["scheduled", "running", "continuous_waiting"]);

function parseMode831(raw: string | undefined): Mode831 | null {
  if (raw === "browser" || raw === "batch") return raw;
  return null;
}

export default function EpisodeDownload({ tool }: ToolPageProps) {
  const inShell = isInDesktopShell();
  const routeSubTab = useRoute((st) => st.sub.tab);

  const [viewMode, setViewMode] = useState<Mode831>(
    () => parseMode831(routeSubTab) || (inShell ? "browser" : "batch")
  );

  useEffect(() => {
    const parsed = parseMode831(routeSubTab);
    if (parsed) {
      if (parsed !== "browser") hideEmbeddedOverlays();
      setViewMode(parsed);
    }
  }, [routeSubTab]);

  const handleModeChange = useCallback(
    (next: Mode831) => {
      if (next !== "browser") {
        hideEmbeddedOverlays();
      }
      setViewMode(next);
      if (useRoute.getState().toolId === tool.id) {
        useRoute.getState().setSub({ tab: next });
      }
    },
    [tool.id]
  );

  const meta = useScriptStore((st) => st.meta);
  const metaLoading = useScriptStore((st) => st.metaLoading);
  const metaError = useScriptStore((st) => st.metaError);
  const loadMeta = useScriptStore((st) => st.loadMeta);
  const selectedProjectId = useScriptStore((st) => st.selectedProjectId);
  const setSelectedProjectId = useScriptStore((st) => st.setSelectedProjectId);

  const [batches, setBatches] = useState<GenerationBatch[]>([]);
  const [batchesLoading, setBatchesLoading] = useState(true);
  const [batchesError, setBatchesError] = useState<unknown>(null);
  const [selectedBatchId, setSelectedBatchId] = useState("");
  const [failFilter, setFailFilter] = useState("all");

  // 表单状态
  const [gatewayUrl, setGatewayUrl] = useState("https://w2.831xz.com");
  const [templateId, setTemplateId] = useState("831-general-7.2");
  const [startChapter, setStartChapter] = useState("40-1");
  const [endChapter, setEndChapter] = useState("40-3");
  const [concurrency, setConcurrency] = useState("4");
  const [scheduledAt, setScheduledAt] = useState("");
  const [continuousRetry, setContinuousRetry] = useState(true);
  const [simulateTransient, setSimulateTransient] = useState(false);
  const [byok, setByok] = useState(false);

  const [submitting, setSubmitting] = useState(false);
  const [controlling, setControlling] = useState<"" | "enable_continuous" | "stop">("");
  const [exporting, setExporting] = useState(false);

  // 连通性探测弹窗
  const [probeOpen, setProbeOpen] = useState(false);
  const [probeCookie, setProbeCookie] = useState("");
  const [probing, setProbing] = useState(false);
  const [probeReport, setProbeReport] = useState<ConnectivityReport | null>(null);

  const loadBatches = useCallback(async (opts: { silent?: boolean } = {}) => {
    if (!opts.silent) setBatchesLoading(true);
    setBatchesError(null);
    try {
      const res = await api.get<{ batches: GenerationBatch[]; defaultGateway?: string }>("/api/v1/831/batches");
      const list = res.batches || [];
      setBatches(list);
      setSelectedBatchId((prev) => (prev && list.some((b) => b.id === prev) ? prev : list[0]?.id || ""));
    } catch (e) {
      if (!opts.silent) setBatchesError(e);
    } finally {
      if (!opts.silent) setBatchesLoading(false);
    }
  }, []);

  useEffect(() => {
    loadMeta();
    loadBatches();
  }, [loadMeta, loadBatches]);

  const activeBatch = useMemo(
    () => batches.find((b) => b.id === selectedBatchId) || batches[0] || null,
    [batches, selectedBatchId]
  );

  // 存在运行中/定时/持续续点批次时每 3 秒静默轮询；卸载时 useInterval 自动清理定时器
  const shouldPoll = Boolean(activeBatch && ACTIVE_STATES.has(activeBatch.state));
  useInterval(
    () => {
      loadBatches({ silent: true });
    },
    shouldPoll ? 3000 : null
  );

  const filteredItems = useMemo(() => {
    const items = activeBatch?.items || [];
    if (failFilter === "all") return items;
    return items.filter((it) => it.failCategory === failFilter);
  }, [activeBatch, failFilter]);

  const handleSubmit = async () => {
    setSubmitting(true);
    try {
      const concNum = Math.max(1, Math.min(16, Number(concurrency || 4)));
      const res = await api.post<{ batch: GenerationBatch }>("/api/v1/831/batches", {
        gatewayUrl: gatewayUrl.trim() || "https://w2.831xz.com",
        projectId: selectedProjectId,
        templateId,
        startChapter: startChapter.trim(),
        endChapter: endChapter.trim(),
        concurrency: concNum,
        scheduledAt: scheduledAt.trim(),
        continuousRetry,
        simulateTransient,
        byok,
      });
      useSession
        .getState()
        .refreshMembership()
        .catch(() => null);
      toast.success(`831 批次已创建（网关归一：${res.batch.gatewayUrl}）`);
      setSelectedBatchId(res.batch.id);
      setFailFilter("all");
      await loadBatches({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSubmitting(false);
    }
  };

  const handleControl = async (batchId: string, action: "enable_continuous" | "stop") => {
    if (action === "stop") {
      const ok = await confirm({
        title: "停止当前续点批次？",
        message: "停止后将中止后续自动重试，并立即结算已完成镜头的积分、退回未执行镜头预扣积分。",
        confirmText: "确认停止",
        danger: true,
      });
      if (!ok) return;
    }
    setControlling(action);
    try {
      await api.post("/api/v1/831/batches/control", { batchId, action });
      useSession
        .getState()
        .refreshMembership()
        .catch(() => null);
      toast.success(action === "stop" ? "已停止持续续点并同步退回未用积分" : "已触发续点恢复并同步积分结算");
      await loadBatches({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setControlling("");
    }
  };

  const handleExportReport = async (batchId: string) => {
    setExporting(true);
    try {
      await downloadFile(`/api/v1/831/batches/report.html${qs({ batchId })}`, `831_batch_${batchId}.html`);
      toast.success("HTML 核验报告已开始下载");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setExporting(false);
    }
  };

  const handleProbe = async () => {
    setProbing(true);
    try {
      const res = await api.post<{ report: ConnectivityReport }>("/api/v1/831/probe", {
        gatewayUrl: gatewayUrl.trim() || "https://w2.831xz.com",
        sessionCookie: probeCookie.trim(),
      });
      setProbeReport(res.report || null);
      if (res.report?.networkReachable) {
        toast.success("831 网关连通性探测完成");
      } else {
        toast.warning(res.report?.message || "网关探测存在异常");
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setProbing(false);
    }
  };

  const modeTabs = useMemo<TabItem<Mode831>[]>(
    () => [
      {
        value: "browser",
        label: "831 内置浏览器与插件（原版分屏）",
        icon: <Puzzle size={14} />,
      },
      {
        value: "batch",
        label: "剧集下载与定时续点",
        icon: <Download size={14} />,
        count: batches.length || undefined,
      },
    ],
    [batches.length]
  );

  const projectOptions = (meta?.projects || []).map((p) => ({
    value: p.id,
    label: `${p.title} (${(p.chapters || []).length}章)`,
  }));
  const templateOptions = (meta?.templates || []).map((t) => ({
    value: t.id,
    label: `${t.name}${t.supported ? "（已适配）" : "（暂不支持）"}`,
  }));

  const loading = (metaLoading && !meta) || (batchesLoading && batches.length === 0);
  const error = metaError || batchesError;

  const badge = activeBatch ? batchStateBadge(activeBatch.state) : null;

  return (
    <Page width="flush" className={s.cq}>
      <div className={s.episodeShell}>
        {/* 顶部醒目切换页签：原版分屏浏览器 | 剧集下载与定时续点 */}
        <div className={s.episodeTabBar}>
          <Segmented items={modeTabs} value={viewMode} onChange={handleModeChange} />
          <div className="hh-row-wrap hh-gap-2">
            <Badge tone="accent" icon={<Coins size={12} />}>
              831_video_gen · 失败自动退分
            </Badge>
            <Button size="sm" icon={<Wifi size={14} />} onClick={() => setProbeOpen(true)}>
              网关探测
            </Button>
          </div>
        </div>

        {/* 页签 1：831 内置 Chrome 扩展浏览器（原版分屏） */}
        {viewMode === "browser" && (
          <Browser831NativePanel
            suppressed={probeOpen}
            onSwitchToBatch={() => handleModeChange("batch")}
          />
        )}

        {/* 页签 2：原有剧集下载与定时续点（100% 完整保留） */}
        {viewMode === "batch" && (
          <div className={s.episodeScroll}>
            <div className={s.episodeScrollInner}>
              <PageHeader
                icon={<tool.Icon />}
                title={tool.name}
                description="按章节范围定时启动生视频任务，自动拦截超 9 图或缺秒镜头，失败持续续点并自动退回未成功积分"
                badge={
                  <Badge tone="accent" icon={<Coins />}>
                    831_video_gen · 失败自动退分
                  </Badge>
                }
                actions={
                  <>
                    <Button icon={<Wifi />} onClick={() => setProbeOpen(true)}>
                      网关探测
                    </Button>
                    <Button
                      icon={<RefreshCw />}
                      onClick={() => {
                        loadMeta({ force: true });
                        loadBatches();
                      }}
                    >
                      刷新
                    </Button>
                  </>
                }
              />

              {loading ? (
                <Panel>
                  <LoadingBlock rows={5} />
                </Panel>
              ) : error ? (
                <ErrorState
                  error={error}
                  onRetry={() => {
                    loadMeta({ force: true });
                    loadBatches();
                  }}
                />
              ) : (
                <div className="hh-col hh-gap-4">
                  <Panel
                    title="新建生视频 / 续点批次"
                    subtitle="旧版 831xz.com 域名自动归一至 w2.831xz.com"
                    footer={
                      <div className={s.actionRow} style={{ width: "100%" }}>
                        <div className={s.checkRow}>
                          <Checkbox label="开启失败持续续点" checked={continuousRetry} onChange={setContinuousRetry} />
                          <Checkbox
                            label="模拟尾镜 429 流控（演示退分与续点）"
                            checked={simulateTransient}
                            onChange={setSimulateTransient}
                          />
                          <Checkbox label="本机自备凭据（BYOK 零扣分）" checked={byok} onChange={setByok} />
                        </div>
                        <Button variant="primary" icon={<Play />} loading={submitting} onClick={handleSubmit}>
                          创建生视频批次
                        </Button>
                      </div>
                    }
                  >
                    <div className={s.formGrid}>
                      <Field label="831 网关地址" hint="旧域名自动归一为官方入口">
                        <Input
                          value={gatewayUrl}
                          onChange={(e) => setGatewayUrl(e.target.value)}
                          placeholder="https://w2.831xz.com"
                        />
                      </Field>
                      <Field label="剧本作品" required>
                        <Select
                          value={selectedProjectId}
                          onChange={(e) => setSelectedProjectId(e.target.value)}
                          options={projectOptions}
                          placeholder="选择剧本文库作品"
                        />
                      </Field>
                      <Field label="分镜模板（强校验）" required>
                        <Select value={templateId} onChange={(e) => setTemplateId(e.target.value)} options={templateOptions} />
                      </Field>
                      <Field label="开始章节 / 片段" hint="如 40-1 或 30">
                        <Input value={startChapter} onChange={(e) => setStartChapter(e.target.value)} placeholder="40-1" />
                      </Field>
                      <Field label="结束章节 / 片段" hint="如 40-3 或 35">
                        <Input value={endChapter} onChange={(e) => setEndChapter(e.target.value)} placeholder="40-3" />
                      </Field>
                      <Field label="并发数（1~16）">
                        <Input
                          type="number"
                          min={1}
                          max={16}
                          value={concurrency}
                          onChange={(e) => setConcurrency(e.target.value)}
                        />
                      </Field>
                      <Field label="未来定时启动" hint="留空则立即执行">
                        <Input type="datetime-local" value={scheduledAt} onChange={(e) => setScheduledAt(e.target.value)} />
                      </Field>
                    </div>
                  </Panel>

                  {activeBatch ? (
                    <>
                      <div className={s.statGrid}>
                        <StatCard
                          label="已成功镜头"
                          value={activeBatch.successCount}
                          unit={`/ ${activeBatch.totalCount}`}
                          icon={<CheckCircle2 />}
                          hint={`进度 ${Math.round(activeBatch.progressPercent || 0)}%`}
                        />
                        <StatCard
                          label="失败待续点"
                          value={activeBatch.failedCount}
                          unit="镜"
                          icon={<RotateCw />}
                          hint={activeBatch.retryRound ? `已自动续点 ${activeBatch.retryRound} 轮` : "支持随时续点恢复"}
                        />
                        <StatCard
                          label="预检拦截"
                          value={activeBatch.blockedCount}
                          unit="镜"
                          icon={<ShieldAlert />}
                          hint="超 9 张参考图或缺秒自动拦截"
                        />
                        <StatCard
                          label="实扣积分"
                          value={fmtPoints(activeBatch.settledMicros)}
                          unit="点"
                          icon={<Coins />}
                          hint={
                            activeBatch.byok
                              ? "BYOK 模式零扣分"
                              : `已自动退回 ${fmtPoints(activeBatch.refundedMicros)} 积分`
                          }
                        />
                      </div>

                      <Panel
                        title={
                          <span className="hh-row">
                            <span>批次明细</span>
                            <span className={s.code}>{activeBatch.id}</span>
                            {badge && (
                              <Badge tone={badge.tone} dot>
                                {badge.label}
                              </Badge>
                            )}
                            {shouldPoll && <span className="hh-xs hh-subtle">每 3 秒自动同步</span>}
                          </span>
                        }
                        subtitle={`网关 ${activeBatch.gatewayUrl}${activeBatch.scheduledAt ? ` · 定时 ${fmtDateTime(activeBatch.scheduledAt)}` : ""}`}
                        actions={
                          <div className={s.actionGroup}>
                            {batches.length > 1 && (
                              <Select
                                size="sm"
                                value={activeBatch.id}
                                onChange={(e) => {
                                  setSelectedBatchId(e.target.value);
                                  setFailFilter("all");
                                }}
                                options={batches.map((b) => ({
                                  value: b.id,
                                  label: `${b.id} (${b.projectTitle || b.startChapter})`,
                                }))}
                              />
                            )}
                            <Select
                              size="sm"
                              value={failFilter}
                              onChange={(e) => setFailFilter(e.target.value)}
                              options={[
                                { value: "all", label: `全部镜头 (${(activeBatch.items || []).length})` },
                                { value: "over_9_refs", label: "超 9 张参考图拦截" },
                                { value: "unknown_duration", label: "秒数不明跳过" },
                                { value: "transient_limit", label: "429 流控待续点" },
                              ]}
                            />
                            <Button
                              size="sm"
                              variant="primary"
                              icon={<RotateCw />}
                              loading={controlling === "enable_continuous"}
                              onClick={() => handleControl(activeBatch.id, "enable_continuous")}
                            >
                              持续续点
                            </Button>
                            <Button
                              size="sm"
                              variant="danger"
                              icon={<Square />}
                              loading={controlling === "stop"}
                              onClick={() => handleControl(activeBatch.id, "stop")}
                            >
                              停止
                            </Button>
                            <Button
                              size="sm"
                              icon={<FileDown />}
                              loading={exporting}
                              onClick={() => handleExportReport(activeBatch.id)}
                            >
                              导出 HTML 核验报告
                            </Button>
                          </div>
                        }
                        flush
                      >
                        <div style={{ padding: "12px 16px 8px" }}>
                          <Progress
                            value={activeBatch.progressPercent || 0}
                            tone={activeBatch.state === "completed" ? "success" : activeBatch.failedCount > 0 ? "warning" : undefined}
                          />
                          {activeBatch.lastError && (
                            <Alert tone="warning" title="最近一次运行提示" style={{ marginTop: 10 }}>
                              {activeBatch.lastError}
                            </Alert>
                          )}
                        </div>

                        <Table<GenerationShotItem>
                          flush
                          compact
                          data={filteredItems}
                          rowKey={(it, idx) => `${it.shotId}-${idx}`}
                          empty="当前筛选条件下没有镜头记录"
                          columns={[
                            { key: "chapterTitle", title: "章节", width: 140 },
                            { key: "shotTitle", title: "镜头", width: 140, render: (it) => <span className="hh-strong">{it.shotTitle}</span> },
                            {
                              key: "refImageCount",
                              title: "参考图",
                              width: 90,
                              numeric: true,
                              sortValue: (it) => it.refImageCount,
                              render: (it) => (
                                <span className={it.refImageCount > 9 ? "hh-danger hh-strong" : undefined}>{it.refImageCount} 张</span>
                              ),
                            },
                            {
                              key: "seconds",
                              title: "时长",
                              width: 84,
                              numeric: true,
                              sortValue: (it) => (it.seconds != null ? it.seconds : -1),
                              render: (it) => (it.seconds != null ? `${it.seconds}s` : "—"),
                            },
                            {
                              key: "status",
                              title: "状态",
                              width: 120,
                              render: (it) => {
                                const st = shotStatusBadge(it.status);
                                return (
                                  <Badge tone={st.tone} dot>
                                    {st.label}
                                  </Badge>
                                );
                              },
                            },
                            {
                              key: "reason",
                              title: "说明 / 预检结果",
                              render: (it) => <span className="hh-muted">{it.reason || "—"}</span>,
                            },
                          ]}
                        />
                      </Panel>
                    </>
                  ) : (
                    <Panel>
                      <EmptyState
                        cat
                        title="还没有生视频批次"
                        description="在上方选择剧本作品、分镜模板和章节范围后点击「创建生视频批次」"
                      />
                    </Panel>
                  )}
                </div>
              )}
            </div>
          </div>
        )}
      </div>

      <Dialog
        open={probeOpen}
        onClose={() => setProbeOpen(false)}
        title="831 网关连通性探测"
        description="检测 DNS 解析、TLS 握手与官方接口响应延迟"
        icon={<Activity />}
        size="md"
        footer={
          <>
            <Button onClick={() => setProbeOpen(false)}>关闭</Button>
            <Button variant="primary" icon={<Wifi />} loading={probing} onClick={handleProbe}>
              开始探测
            </Button>
          </>
        }
      >
        <div className="hh-col hh-gap-3">
          <Field label="目标网关">
            <Input value={gatewayUrl} onChange={(e) => setGatewayUrl(e.target.value)} placeholder="https://w2.831xz.com" />
          </Field>
          <Field label="可选 Session Cookie" hint="留空仅检测网络连通性；填写可同时核验登录态是否有效">
            <Input
              value={probeCookie}
              onChange={(e) => setProbeCookie(e.target.value)}
              placeholder="可选：从内置浏览器复制的 Cookie"
            />
          </Field>
          {probeReport && (
            <Card variant="flat" padding="default">
              <div className="hh-col hh-gap-2">
                <div className="hh-between">
                  <span className="hh-strong">{probeReport.normalizedOrigin}</span>
                  <Badge tone={probeReport.networkReachable ? "success" : "danger"} dot>
                    {probeReport.networkReachable ? `在线 · ${probeReport.latencyMs}ms` : "不可达"}
                  </Badge>
                </div>
                <div className="hh-small hh-muted">{probeReport.message}</div>
                {probeReport.tlsVersion && (
                  <div className="hh-xs hh-subtle">
                    DNS {probeReport.dnsLatencyMs}ms · {probeReport.tlsVersion}
                    {probeReport.resolvedIps?.length ? ` · ${probeReport.resolvedIps.join(", ")}` : ""}
                  </div>
                )}
                {(probeReport.endpointsChecked || []).length > 0 && (
                  <div className="hh-col hh-gap-1" style={{ marginTop: 4 }}>
                    {probeReport.endpointsChecked.map((ep, i) => (
                      <div key={i} className={s.probeRow}>
                        <span className="hh-ellipsis">
                          <span className="hh-strong">{ep.featureLabel}</span>{" "}
                          <span className="hh-mono hh-subtle">{ep.path}</span>
                        </span>
                        <Badge tone={ep.reachable ? "success" : "danger"}>
                          {ep.httpStatus ? `HTTP ${ep.httpStatus}` : ep.sessionStatus} · {ep.latencyMs}ms
                        </Badge>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            </Card>
          )}
        </div>
      </Dialog>
    </Page>
  );
}
