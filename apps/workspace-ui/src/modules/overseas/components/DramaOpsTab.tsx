import { Fragment, useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  Activity,
  AlertTriangle,
  Building2,
  CalendarClock,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Clock,
  Database,
  ExternalLink,
  Flame,
  Play,
  Plus,
  RefreshCw,
  Save,
  Trash2,
} from "lucide-react";
import { api, errMsg, qs } from "@/core/api";
import { clsx } from "@/core/format";
import {
  Alert,
  Badge,
  Button,
  EmptyState,
  ErrorState,
  Field,
  Input,
  LoadingBlock,
  Panel,
  SearchInput,
  Segmented,
  Select,
  Switch,
  toast,
} from "@/ui";
import {
  INTEL_API_PREFIX,
  MARKET_OPTIONS,
  PERIOD_OPTIONS,
  TIMEZONE_OPTIONS,
  formatDateTimeLocal,
  formatDurationMs,
  formatEpDuration,
  formatHeatW,
  formatTriggerLabel,
  sanitizeHttpUrl,
  type ChartDrillPreset,
  type ChartsResponse,
  type CompaniesResponse,
  type CompanyStat,
  type DramaIntelItem,
  type ExternalSource,
  type IntelMarket,
  type IntelPeriod,
  type SchedulerConfig,
  type SchedulerConfigSaveResponse,
  type SchedulerRunResponse,
  type SchedulerStatusResponse,
} from "../intelLib";
import s from "../overseas.module.css";
import st from "../intel.module.css";

interface Props {
  refreshToken: number;
  onDataMutated: () => void;
  onDrillCompany: (preset: ChartDrillPreset) => void;
}

const ROLE_OPTIONS = [
  { value: "", label: "全部角色" },
  { value: "承制方", label: "承制方" },
  { value: "出品方", label: "出品方" },
  { value: "出品兼承制", label: "出品兼承制" },
];

const SOURCE_KIND_OPTIONS = [
  { value: "mixed", label: "短剧+音乐(mixed)" },
  { value: "drama", label: "仅短剧(drama)" },
  { value: "music", label: "仅音乐(music)" },
];

const SOURCE_MARKET_OPTIONS = [
  { value: "all", label: "全部市场" },
  { value: "domestic", label: "国内" },
  { value: "overseas", label: "海外" },
];

const SOURCE_FORMAT_OPTIONS = [
  { value: "auto", label: "自动识别" },
  { value: "json", label: "JSON" },
  { value: "csv", label: "CSV" },
  { value: "rss", label: "RSS/Atom" },
];

const DEFAULT_CFG: SchedulerConfig = {
  enabled: true,
  runHour: 6,
  runMinute: 0,
  timezone: "Asia/Shanghai",
  autoCatchUp: true,
  enablePublicFeeds: true,
  customSources: [],
};

export function DramaOpsTab({ refreshToken, onDataMutated, onDrillCompany }: Props) {
  // ---------------- 每日定时采集状态与配置
  const [schedStatus, setSchedStatus] = useState<SchedulerStatusResponse | null>(null);
  const [schedLoading, setSchedLoading] = useState(true);
  const [schedError, setSchedError] = useState("");
  const [cfgDraft, setCfgDraft] = useState<SchedulerConfig>(DEFAULT_CFG);
  const [cfgDirty, setCfgDirty] = useState(false);
  const [savingCfg, setSavingCfg] = useState(false);
  const [runningNow, setRunningNow] = useState(false);
  const [expandedRunId, setExpandedRunId] = useState<string | null>(null);

  // 新增外部采集源表单
  const [newSrcName, setNewSrcName] = useState("");
  const [newSrcUrl, setNewSrcUrl] = useState("");
  const [newSrcKind, setNewSrcKind] = useState<ExternalSource["kind"]>("mixed");
  const [newSrcMarket, setNewSrcMarket] = useState<ExternalSource["market"]>("all");
  const [newSrcFormat, setNewSrcFormat] = useState<ExternalSource["format"]>("auto");

  // ---------------- 承制方 / 出品方公司库
  const [compPeriod, setCompPeriod] = useState<IntelPeriod>("daily");
  const [compMarket, setCompMarket] = useState<IntelMarket>("all");
  const [compRole, setCompRole] = useState("");
  const [compSearchDraft, setCompSearchDraft] = useState("");
  const [compSearch, setCompSearch] = useState("");
  const [companiesResp, setCompaniesResp] = useState<CompaniesResponse | null>(null);
  const [periodDramas, setPeriodDramas] = useState<DramaIntelItem[]>([]);
  const [compLoading, setCompLoading] = useState(true);
  const [compError, setCompError] = useState("");

  const schedSeqRef = useRef(0);
  const compSeqRef = useRef(0);
  const searchTimerRef = useRef<number | null>(null);

  // 搜索防抖
  useEffect(() => {
    if (searchTimerRef.current !== null) {
      window.clearTimeout(searchTimerRef.current);
      searchTimerRef.current = null;
    }
    if (compSearchDraft === compSearch) return;
    if (compSearchDraft === "") {
      setCompSearch("");
      return;
    }
    searchTimerRef.current = window.setTimeout(() => {
      searchTimerRef.current = null;
      setCompSearch(compSearchDraft);
    }, 240);
    return () => {
      if (searchTimerRef.current !== null) {
        window.clearTimeout(searchTimerRef.current);
        searchTimerRef.current = null;
      }
    };
  }, [compSearchDraft, compSearch]);

  const loadSchedulerStatus = useCallback(async (syncDraft = true) => {
    const seq = ++schedSeqRef.current;
    setSchedLoading(true);
    setSchedError("");
    try {
      const data = await api.get<SchedulerStatusResponse>(`${INTEL_API_PREFIX}/scheduler/status`);
      if (seq !== schedSeqRef.current) return;
      setSchedStatus(data);
      if (syncDraft && data?.config) {
        setCfgDraft({
          ...DEFAULT_CFG,
          ...data.config,
          customSources: Array.isArray(data.config.customSources) ? data.config.customSources : [],
        });
        setCfgDirty(false);
      }
    } catch (err) {
      if (seq !== schedSeqRef.current) return;
      setSchedError(errMsg(err) || "加载每日定时采集状态失败");
    } finally {
      if (seq === schedSeqRef.current) setSchedLoading(false);
    }
  }, []);

  const loadCompanies = useCallback(async () => {
    const seq = ++compSeqRef.current;
    setCompLoading(true);
    setCompError("");
    try {
      const [compData, chartData] = await Promise.all([
        api.get<CompaniesResponse>(
          `${INTEL_API_PREFIX}/companies${qs({
            period: compPeriod,
            market: compMarket,
            role: compRole || undefined,
            search: compSearch.trim() || undefined,
          })}`
        ),
        api
          .get<ChartsResponse>(
            `${INTEL_API_PREFIX}/charts${qs({
              chart: "all",
              period: compPeriod,
              market: compMarket,
            })}`
          )
          .catch(() => null),
      ]);
      if (seq !== compSeqRef.current) return;
      setCompaniesResp(compData);
      setPeriodDramas(Array.isArray(chartData?.items) ? chartData.items : []);
    } catch (err) {
      if (seq !== compSeqRef.current) return;
      setCompError(errMsg(err) || "加载承制方/出品方公司库失败");
    } finally {
      if (seq === compSeqRef.current) setCompLoading(false);
    }
  }, [compPeriod, compMarket, compRole, compSearch]);

  useEffect(() => {
    loadSchedulerStatus(true);
  }, [loadSchedulerStatus, refreshToken]);

  useEffect(() => {
    loadCompanies();
  }, [loadCompanies, refreshToken]);

  const patchCfg = (patch: Partial<SchedulerConfig>) => {
    setCfgDraft((prev) => ({ ...prev, ...patch }));
    setCfgDirty(true);
  };

  const handleAddSource = () => {
    const name = newSrcName.trim();
    const url = sanitizeHttpUrl(newSrcUrl);
    if (!name) {
      toast.warning("请填写外部采集源名称");
      return;
    }
    if (!url) {
      toast.warning("请输入合法的 https:// 或 http:// 公网采集源 URL");
      return;
    }
    if (cfgDraft.customSources.some((x) => x.url === url)) {
      toast.warning("该采集源 URL 已在列表中");
      return;
    }
    const nextSrc: ExternalSource = {
      id: `src_${Date.now().toString(36)}`,
      name,
      url,
      kind: newSrcKind,
      market: newSrcMarket,
      format: newSrcFormat,
      enabled: true,
    };
    patchCfg({ customSources: [...cfgDraft.customSources, nextSrc] });
    setNewSrcName("");
    setNewSrcUrl("");
    toast.info("已添加到草稿，点击「保存定时配置」后生效");
  };

  const handleToggleSource = (id: string, enabled: boolean) => {
    patchCfg({
      customSources: cfgDraft.customSources.map((src) => (src.id === id ? { ...src, enabled } : src)),
    });
  };

  const handleRemoveSource = (id: string) => {
    patchCfg({
      customSources: cfgDraft.customSources.filter((src) => src.id !== id),
    });
  };

  const handleSaveConfig = async () => {
    if (savingCfg) return;
    const h = Math.max(0, Math.min(23, Math.floor(Number(cfgDraft.runHour) || 0)));
    const m = Math.max(0, Math.min(59, Math.floor(Number(cfgDraft.runMinute) || 0)));
    const payload: SchedulerConfig = {
      ...cfgDraft,
      runHour: h,
      runMinute: m,
    };
    setSavingCfg(true);
    try {
      const res = await api.put<SchedulerConfigSaveResponse>(`${INTEL_API_PREFIX}/scheduler/config`, payload);
      setCfgDraft({
        ...DEFAULT_CFG,
        ...res.config,
        customSources: Array.isArray(res.config?.customSources) ? res.config.customSources : [],
      });
      setSchedStatus((prev) => (prev ? { ...prev, config: res.config, state: res.state } : prev));
      setCfgDirty(false);
      toast.success(
        `定时采集配置已保存（每日 ${String(res.config.runHour).padStart(2, "0")}:${String(res.config.runMinute).padStart(2, "0")} · ${res.config.timezone}）`
      );
      onDataMutated();
    } catch (err) {
      toast.error(`保存定时配置失败：${errMsg(err)}`);
    } finally {
      setSavingCfg(false);
    }
  };

  const handleRunNow = async () => {
    if (runningNow) return;
    setRunningNow(true);
    try {
      const res = await api.post<SchedulerRunResponse>(`${INTEL_API_PREFIX}/scheduler/run-now`, {
        trigger: "manual",
      });
      toast.success(res?.run?.summary || "已完成今日全网采集并重算日/周/月汇总");
      await loadSchedulerStatus(false);
      await loadCompanies();
      onDataMutated();
    } catch (err) {
      toast.error(`执行全网采集失败：${errMsg(err)}`);
    } finally {
      setRunningNow(false);
    }
  };

  // 为每家公司精确补算当期作品的均集数 & 均单集时长（优先使用后端字段）
  const companyPacingMap = useMemo(() => {
    const acc = new Map<string, { epSum: number; secSum: number; count: number; seenIds: Set<string> }>();
    const addWork = (name: string, d: DramaIntelItem) => {
      const key = String(name || "").trim();
      if (!key) return;
      let rec = acc.get(key);
      if (!rec) {
        rec = { epSum: 0, secSum: 0, count: 0, seenIds: new Set() };
        acc.set(key, rec);
      }
      if (rec.seenIds.has(d.id)) return;
      rec.seenIds.add(d.id);
      rec.epSum += Number(d.episodes || 0);
      rec.secSum += Number(d.avgEpisodeSec || 0);
      rec.count += 1;
    };
    for (const d of periodDramas) {
      addWork(d.producer, d);
      addWork(d.publisher, d);
    }
    const out = new Map<string, { avgEpisodes: number; avgEpisodeSec: number }>();
    acc.forEach((v, k) => {
      if (v.count > 0) {
        out.set(k, {
          avgEpisodes: Math.round((v.epSum / v.count) * 10) / 10,
          avgEpisodeSec: Math.round(v.secSum / v.count),
        });
      }
    });
    return out;
  }, [periodDramas]);

  const schedState = schedStatus?.state;
  const recentRuns = schedState?.recentRuns || [];
  const snapDates = schedStatus?.snapshotDates || [];
  const companies = companiesResp?.items || [];

  const timeLabel = `${String(cfgDraft.runHour).padStart(2, "0")}:${String(cfgDraft.runMinute).padStart(2, "0")}`;

  return (
    <div className="hh-col hh-gap-4">
      {/* =================================================================
          上半区：服务端每日强制定时采集控制台
         ================================================================= */}
      <Panel
        icon={<CalendarClock />}
        title="服务端每日强制定时采集控制台"
        subtitle="Go 后端独立常驻守护调度 · 自动采集国内外短剧与爆款音乐并重算日/周/月快照"
        actions={
          <div className="hh-row-wrap">
            <Button size="sm" variant="ghost" icon={<RefreshCw />} onClick={() => loadSchedulerStatus(false)} disabled={schedLoading}>
              刷新状态
            </Button>
            <Button
              size="sm"
              variant="primary"
              icon={<Play />}
              loading={runningNow || Boolean(schedState?.running)}
              onClick={handleRunNow}
            >
              立即执行今日全网采集并重算日/周/月汇总
            </Button>
          </div>
        }
      >
        {schedError && <ErrorState error={schedError} onRetry={() => loadSchedulerStatus(true)} />}

        {schedLoading && !schedStatus ? (
          <LoadingBlock rows={4} label="正在读取服务端定时采集状态" />
        ) : (
          <div className="hh-col hh-gap-4">
            {/* 4 格运行状态 KPI */}
            <div className={st.opsStatusGrid}>
              <div className={st.kpiMini}>
                <span className={st.kpiMiniLabel}>
                  <CheckCircle2 />
                  今日采集状态
                </span>
                <div className="hh-row hh-gap-1" style={{ marginTop: 2 }}>
                  {schedState?.running || runningNow ? (
                    <Badge tone="warning" dot size="lg">
                      正在采集中…
                    </Badge>
                  ) : schedState?.todayCompleted ? (
                    <Badge tone="success" dot size="lg">
                      今日已完成
                    </Badge>
                  ) : (
                    <Badge tone="warning" dot size="lg">
                      今日待采集
                    </Badge>
                  )}
                </div>
                <span className={st.kpiMiniSub}>
                  最近成功日期：{schedState?.lastSuccessDate || "尚未记录"}
                </span>
              </div>

              <div className={st.kpiMini}>
                <span className={st.kpiMiniLabel}>
                  <Clock />
                  每日强制定时计划
                </span>
                <span className={st.kpiMiniValue}>
                  {timeLabel}
                </span>
                <span className={st.kpiMiniSub}>
                  {cfgDraft.timezone} · {cfgDraft.enabled ? "已开启" : "已暂停"}
                  {schedState?.nextRunAt ? ` · 下次 ${formatDateTimeLocal(schedState.nextRunAt)}` : ""}
                </span>
              </div>

              <div className={st.kpiMini}>
                <span className={st.kpiMiniLabel}>
                  <Activity />
                  连续稳定采集
                </span>
                <span className={st.kpiMiniValue}>{schedState?.consecutiveDays ?? 0} 天</span>
                <span className={st.kpiMiniSub}>
                  累计执行 {schedState?.totalRuns ?? 0} 次 · 上次 {formatDateTimeLocal(schedState?.lastRunAt)}
                </span>
              </div>

              <div className={st.kpiMini}>
                <span className={st.kpiMiniLabel}>
                  <Database />
                  已沉淀快照天数
                </span>
                <span className={st.kpiMiniValue}>{schedStatus?.snapshotCount ?? snapDates.length} 天</span>
                <span className={st.kpiMiniSub}>
                  {snapDates.length > 0
                    ? `${snapDates[0]} ~ ${snapDates[snapDates.length - 1]}`
                    : "暂无持久化快照"}
                </span>
              </div>
            </div>

            {schedState?.lastRunSummary && (
              <Alert tone="info" title="最近一次采集摘要">
                {schedState.lastRunSummary}
              </Alert>
            )}

            {/* 配置区 + 自定义采集源 */}
            <div className={st.opsConfigGrid}>
              <div className="hh-col hh-gap-3" style={{ padding: 14, borderRadius: "var(--r-md)", background: "var(--surface-2)", border: "1px solid var(--border)" }}>
                <div className="hh-between">
                  <span className="hh-strong">定时策略与触发参数</span>
                  {cfgDirty && <Badge tone="warning">有未保存改动</Badge>}
                </div>

                <div className="hh-row-wrap" style={{ gap: 16 }}>
                  <Switch
                    checked={cfgDraft.enabled}
                    onChange={(v) => patchCfg({ enabled: v })}
                    label="启用每日强制定时采集"
                  />
                  <Switch
                    checked={cfgDraft.autoCatchUp}
                    onChange={(v) => patchCfg({ autoCatchUp: v })}
                    label="开机缺跑自动补跑"
                  />
                  <Switch
                    checked={cfgDraft.enablePublicFeeds}
                    onChange={(v) => patchCfg({ enablePublicFeeds: v })}
                    label="启用公开热榜数据源"
                  />
                </div>

                <div className="hh-row-wrap" style={{ alignItems: "flex-end" }}>
                  <Field label="执行小时 (0-23)" style={{ width: 120 }}>
                    <Input
                      type="number"
                      size="sm"
                      mono
                      min={0}
                      max={23}
                      value={cfgDraft.runHour}
                      onChange={(e) =>
                        patchCfg({ runHour: Math.max(0, Math.min(23, Number(e.target.value) || 0)) })
                      }
                    />
                  </Field>

                  <Field label="执行分钟 (0-59)" style={{ width: 120 }}>
                    <Input
                      type="number"
                      size="sm"
                      mono
                      min={0}
                      max={59}
                      value={cfgDraft.runMinute}
                      onChange={(e) =>
                        patchCfg({ runMinute: Math.max(0, Math.min(59, Number(e.target.value) || 0)) })
                      }
                    />
                  </Field>

                  <Field label="时区" style={{ flex: "1 1 200px" }}>
                    <Select
                      size="sm"
                      value={cfgDraft.timezone}
                      onChange={(e) => patchCfg({ timezone: e.target.value })}
                      options={TIMEZONE_OPTIONS}
                    />
                  </Field>
                </div>

                <div className="hh-row-wrap" style={{ paddingTop: 4 }}>
                  <Button
                    variant="primary"
                    size="sm"
                    icon={<Save />}
                    loading={savingCfg}
                    onClick={handleSaveConfig}
                  >
                    保存定时配置
                  </Button>
                  {cfgDirty && (
                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={() => loadSchedulerStatus(true)}
                      disabled={savingCfg}
                    >
                      还原草稿
                    </Button>
                  )}
                </div>
              </div>

              {/* 自定义外部采集源 URL 增删 */}
              <div className="hh-col hh-gap-3" style={{ padding: 14, borderRadius: "var(--r-md)", background: "var(--surface-2)", border: "1px solid var(--border)" }}>
                <div className="hh-between">
                  <span className="hh-strong">自定义外部采集源 URL（JSON / CSV / RSS）</span>
                  <Badge tone="neutral" className="hh-num">
                    {cfgDraft.customSources.length} 个源
                  </Badge>
                </div>

                <div className={st.addSourceGrid}>
                  <Input
                    size="sm"
                    value={newSrcName}
                    onChange={(e) => setNewSrcName(e.target.value)}
                    placeholder="源名称，如：海外短剧周榜 JSON"
                  />
                  <Input
                    size="sm"
                    mono
                    value={newSrcUrl}
                    onChange={(e) => setNewSrcUrl(e.target.value)}
                    placeholder="https://example.com/drama-feed.json"
                  />
                  <Button size="sm" icon={<Plus />} onClick={handleAddSource}>
                    添加源
                  </Button>
                </div>

                <div className={st.addSourceSubRow}>
                  <Select
                    size="sm"
                    value={newSrcKind}
                    onChange={(e) => setNewSrcKind(e.target.value as ExternalSource["kind"])}
                    options={SOURCE_KIND_OPTIONS}
                  />
                  <Select
                    size="sm"
                    value={newSrcMarket}
                    onChange={(e) => setNewSrcMarket(e.target.value as ExternalSource["market"])}
                    options={SOURCE_MARKET_OPTIONS}
                  />
                  <Select
                    size="sm"
                    value={newSrcFormat}
                    onChange={(e) => setNewSrcFormat(e.target.value as ExternalSource["format"])}
                    options={SOURCE_FORMAT_OPTIONS}
                  />
                </div>

                {cfgDraft.customSources.length === 0 ? (
                  <div className="hh-small hh-subtle" style={{ padding: "8px 2px" }}>
                    暂未配置自定义外部采集源。支持添加公网 HTTPS JSON / CSV / RSS 订阅源，服务端内置 SSRF 内网防护。
                  </div>
                ) : (
                  <div className={st.sourceList}>
                    {cfgDraft.customSources.map((src) => (
                      <div key={src.id} className={st.sourceRow}>
                        <div className={st.sourceMain}>
                          <div className="hh-row-wrap hh-gap-1">
                            <span className="hh-strong hh-small">{src.name}</span>
                            <Badge tone="info">{src.kind}</Badge>
                            <Badge tone="neutral">{src.format.toUpperCase()}</Badge>
                            <Badge tone={src.market === "overseas" ? "info" : "accent"}>
                              {src.market === "overseas" ? "海外" : src.market === "domestic" ? "国内" : "全市场"}
                            </Badge>
                          </div>
                          <span className={st.sourceUrl} title={src.url}>
                            {src.url}
                          </span>
                        </div>
                        <div className="hh-row hh-gap-1">
                          <Switch
                            checked={src.enabled}
                            onChange={(v) => handleToggleSource(src.id, v)}
                          />
                          <Button
                            size="sm"
                            variant="danger-ghost"
                            icon={<Trash2 />}
                            onClick={() => handleRemoveSource(src.id)}
                          >
                            删除
                          </Button>
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            </div>

            {/* 最近抓取运行日志 */}
            <div>
              <div className="hh-between" style={{ marginBottom: 8 }}>
                <span className="hh-strong">最近抓取运行日志</span>
                <span className="hh-xs hh-subtle">
                  共记录 {recentRuns.length} 条 · 点击任意行查看各数据源成功/降级明细
                </span>
              </div>
              {recentRuns.length === 0 ? (
                <EmptyState
                  compact
                  title="暂无采集运行日志"
                  description="点击右上角「立即执行今日全网采集并重算日/周/月汇总」即可产生首条真实日志"
                />
              ) : (
                <div className="hh-table-wrap">
                  <table className="hh-table">
                    <thead>
                      <tr>
                        <th>触发方式</th>
                        <th>目标日期</th>
                        <th>状态</th>
                        <th className="hh-num">短剧 / 音乐</th>
                        <th className="hh-num">实时合并</th>
                        <th className="hh-num">耗时</th>
                        <th>完成时间</th>
                        <th>执行摘要</th>
                      </tr>
                    </thead>
                    <tbody>
                      {recentRuns.slice(0, 12).map((run) => {
                        const expanded = expandedRunId === run.runId;
                        const srcs = Array.isArray(run.sources) ? run.sources : [];
                        return (
                          <Fragment key={run.runId}>
                            <tr
                              className={clsx(st.clickableRow, expanded && st.expandedRowBg)}
                              onClick={() => setExpandedRunId((cur) => (cur === run.runId ? null : run.runId))}
                            >
                              <td>
                                <div className="hh-row hh-gap-1">
                                  {expanded ? <ChevronDown size={13} className="hh-subtle" /> : <ChevronRight size={13} className="hh-subtle" />}
                                  <Badge tone="neutral">{formatTriggerLabel(run.trigger)}</Badge>
                                </div>
                              </td>
                              <td className="hh-mono hh-num">{run.targetDate}</td>
                              <td>
                                {!run.success ? (
                                  <Badge tone="danger" dot>
                                    失败
                                  </Badge>
                                ) : run.partialFailure ? (
                                  <Badge tone="warning" dot icon={<AlertTriangle size={11} />}>
                                    部分源降级
                                  </Badge>
                                ) : (
                                  <Badge tone="success" dot>
                                    全部成功
                                  </Badge>
                                )}
                              </td>
                              <td className="hh-mono hh-num">
                                {run.dramasCollected} 部 / {run.musicCollected} 首
                              </td>
                              <td className="hh-mono hh-num hh-strong">{run.liveItemsMerged} 条</td>
                              <td className="hh-mono hh-num">{formatDurationMs(run.durationMs)}</td>
                              <td className="hh-mono hh-small">{formatDateTimeLocal(run.finishedAt)}</td>
                              <td className="hh-small" style={{ maxWidth: 360 }}>
                                {run.summary || run.error || "—"}
                              </td>
                            </tr>
                            {expanded && (
                              <tr className={st.expandedRowBg}>
                                <td colSpan={8} style={{ padding: 12 }}>
                                  {srcs.length === 0 ? (
                                    <div className="hh-small hh-subtle">
                                      本次采集未触发外部网络源（已直接基于内置基准与历史快照合成当日数据）。
                                    </div>
                                  ) : (
                                    <div className={st.runSourceGrid}>
                                      {srcs.map((src, i) => {
                                        const safeUrl = sanitizeHttpUrl(src.url);
                                        return (
                                          <div key={`${src.sourceId}-${i}`} className={st.runSourceCard}>
                                            <div className="hh-between">
                                              <span className="hh-strong hh-small hh-ellipsis" title={src.sourceName}>
                                                {src.sourceName || src.sourceId}
                                              </span>
                                              <Badge tone={src.ok ? "success" : "warning"}>
                                                {src.ok ? "成功" : "已降级"}
                                              </Badge>
                                            </div>
                                            <div className="hh-row-wrap hh-xs hh-muted hh-mono">
                                              <span>抓取 {src.itemsCount} 条</span>
                                              <span>·</span>
                                              <span>耗时 {formatDurationMs(src.durationMs)}</span>
                                              <span>·</span>
                                              <span>{src.kind}/{src.market}</span>
                                            </div>
                                            {src.error && (
                                              <div className="hh-xs hh-warning" style={{ wordBreak: "break-word" }}>
                                                降级原因：{src.error}
                                              </div>
                                            )}
                                            {safeUrl && (
                                              <a
                                                href={safeUrl}
                                                target="_blank"
                                                rel="noopener noreferrer"
                                                className="hh-xs hh-row hh-gap-1"
                                              >
                                                <ExternalLink size={11} />
                                                <span className="hh-ellipsis">{safeUrl}</span>
                                              </a>
                                            )}
                                          </div>
                                        );
                                      })}
                                    </div>
                                  )}
                                </td>
                              </tr>
                            )}
                          </Fragment>
                        );
                      })}
                    </tbody>
                  </table>
                </div>
              )}
            </div>
          </div>
        )}
      </Panel>

      {/* =================================================================
          下半区：剧查查同款承制方 / 出品方公司库
         ================================================================= */}
      <Panel
        flush
        icon={<Building2 />}
        title="剧查查同款承制方 / 出品方公司库"
        subtitle={
          <Badge tone="accent" className="hh-num">
            共 {companiesResp?.total ?? companies.length} 家活跃公司 · 点击任意公司一键查看旗下榜单
          </Badge>
        }
        actions={
          <div className="hh-row-wrap">
            <Segmented
              items={PERIOD_OPTIONS.map((p) => ({ value: p.value, label: p.label }))}
              value={compPeriod}
              onChange={setCompPeriod}
            />
            <Segmented items={MARKET_OPTIONS} value={compMarket} onChange={setCompMarket} />
            <Select
              size="sm"
              value={compRole}
              onChange={(e) => setCompRole(e.target.value)}
              options={ROLE_OPTIONS}
              style={{ width: 120 }}
            />
            <SearchInput
              size="sm"
              value={compSearchDraft}
              onChange={setCompSearchDraft}
              placeholder="搜索承制方 / 出品方 / 题材 / 代表作…"
              style={{ width: 220 }}
            />
          </div>
        }
      >
        {compError && (
          <div style={{ padding: 14 }}>
            <ErrorState error={compError} onRetry={loadCompanies} />
          </div>
        )}

        {compLoading && !companiesResp ? (
          <div style={{ padding: 16 }}>
            <LoadingBlock rows={6} label="正在加载承制方与出品方公司库" />
          </div>
        ) : companies.length === 0 ? (
          <EmptyState
            cat
            title="未找到匹配的承制方 / 出品方"
            description="可清空关键词或切换市场/周期条件"
          />
        ) : (
          <div className={clsx("hh-table-wrap hh-table-wrap--flush", compLoading && s.tableRefreshing)}>
            <table className="hh-table">
              <thead>
                <tr>
                  <th>排名</th>
                  <th>承制方 / 出品方</th>
                  <th>角色 / 市场</th>
                  <th className="hh-num">作品数</th>
                  <th className="hh-num">总热力值</th>
                  <th className="hh-num">均热力 / 爆款率</th>
                  <th className="hh-num">均集数 / 均单集时长</th>
                  <th>擅长题材</th>
                  <th>代表作</th>
                  <th>操作</th>
                </tr>
              </thead>
              <tbody>
                {companies.map((c: CompanyStat, idx) => {
                  const pacing = companyPacingMap.get(c.name);
                  const avgEp = c.avgEpisodes ?? pacing?.avgEpisodes;
                  const avgSec = c.avgEpisodeSec ?? pacing?.avgEpisodeSec;
                  const rankCls =
                    idx === 0 ? st.rankTop1 : idx === 1 ? st.rankTop2 : idx === 2 ? st.rankTop3 : "";
                  return (
                    <tr
                      key={`${c.name}-${c.role}`}
                      className={st.clickableRow}
                      onClick={() =>
                        onDrillCompany({
                          chart: "all",
                          period: compPeriod,
                          market: compMarket,
                          producer: c.name,
                        })
                      }
                    >
                      <td>
                        <span className={clsx(st.rankNum, rankCls)}>{idx + 1}</span>
                      </td>
                      <td>
                        <div className="hh-strong">{c.name}</div>
                        {(c.platforms || []).length > 0 && (
                          <div className={s.subMeta}>平台：{c.platforms.slice(0, 3).join(" / ")}</div>
                        )}
                      </td>
                      <td>
                        <div className="hh-row-wrap hh-gap-1">
                          <Badge tone={c.role.includes("兼") ? "accent" : c.role === "出品方" ? "info" : "neutral"}>
                            {c.role}
                          </Badge>
                          <Badge tone={c.market === "overseas" ? "info" : c.market === "domestic" ? "accent" : "success"}>
                            {c.market === "overseas" ? "海外" : c.market === "domestic" ? "国内" : "国内外"}
                          </Badge>
                        </div>
                      </td>
                      <td className="hh-mono hh-num hh-strong">{c.workCount} 部</td>
                      <td>
                        <div className={s.heatVal}>
                          <Flame />
                          {formatHeatW(c.totalHeat, c.totalHeatDisplay)}
                        </div>
                      </td>
                      <td>
                        <div className="hh-mono hh-num">{formatHeatW(c.avgHeat)}</div>
                        <div className={clsx(s.subMeta, "hh-mono")}>爆款率 {c.hitRatePct.toFixed(0)}%</div>
                      </td>
                      <td>
                        <div className="hh-mono hh-num">
                          {avgEp !== undefined ? `${avgEp.toFixed(1)} 集` : "—"}
                        </div>
                        <div className={clsx(s.subMeta, "hh-mono")}>
                          {avgSec !== undefined && avgSec > 0 ? formatEpDuration(avgSec) : "—"}
                        </div>
                      </td>
                      <td>
                        <div className={st.sceneChips}>
                          {(c.topThemes || []).map((t) => (
                            <Badge key={t} tone="neutral">
                              {t}
                            </Badge>
                          ))}
                        </div>
                      </td>
                      <td style={{ maxWidth: 260 }}>
                        <div className={st.sceneChips}>
                          {(c.representativeWorks || []).map((w) => (
                            <span key={w} className={st.sceneChip}>
                              《{w}》
                            </span>
                          ))}
                        </div>
                      </td>
                      <td>
                        <Button
                          size="sm"
                          variant="soft"
                          onClick={(e) => {
                            e.stopPropagation();
                            onDrillCompany({
                              chart: "all",
                              period: compPeriod,
                              market: compMarket,
                              producer: c.name,
                            });
                          }}
                        >
                          看旗下榜单
                        </Button>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </Panel>
    </div>
  );
}
