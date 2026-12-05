import { useCallback, useEffect, useMemo, useRef, useState, type CSSProperties } from "react";
import {
  Activity,
  BarChart3,
  Building2,
  CalendarDays,
  CheckCircle2,
  Clock,
  Compass,
  Film,
  Flame,
  Globe,
  Layers,
  Lightbulb,
  Play,
  RefreshCw,
  Settings2,
  Sparkles,
  Timer,
  TrendingUp,
  Trophy,
} from "lucide-react";
import { api, errMsg, qs } from "@/core/api";
import { clsx } from "@/core/format";
import {
  Badge,
  Button,
  EmptyState,
  ErrorState,
  LoadingBlock,
  Panel,
  SearchInput,
  Segmented,
  toast,
} from "@/ui";
import {
  INTEL_API_PREFIX,
  MARKET_OPTIONS,
  PERIOD_OPTIONS,
  formatDateTimeLocal,
  formatEpDuration,
  formatGrowthText,
  formatHeatW,
  getBusinessModelTone,
  getThemeSignalTone,
  type ChartDrillPreset,
  type DailyTrendPoint,
  type DataDirectionReport,
  type IntelMarket,
  type IntelPeriod,
  type MarketOverview,
  type SchedulerRunResponse,
} from "../intelLib";
import st from "../intel.module.css";

interface Props {
  refreshToken: number;
  onDataMutated: () => void;
  onDrillCharts: (preset: ChartDrillPreset) => void;
  onOpenOps: () => void;
}

const INSIGHT_COLORS = [
  "var(--chart-1)",
  "var(--chart-2)",
  "var(--chart-3)",
  "var(--chart-4)",
  "var(--chart-5)",
];

const SIGNAL_FILTER_ITEMS: Array<{ value: string; label: string }> = [
  { value: "all", label: "全部题材" },
  { value: "高增蓝海", label: "高增蓝海" },
  { value: "头部稳健", label: "头部稳健" },
  { value: "竞争红海", label: "竞争红海" },
];

function DailyHeatTrendChart({ points }: { points: DailyTrendPoint[] }) {
  if (!points || points.length < 2) return null;
  const W = 720;
  const H = 176;
  const padL = 52;
  const padR = 20;
  const padT = 18;
  const padB = 28;
  const maxVal = Math.max(
    10,
    ...points.map((p) => Math.max(Number(p.domesticHeat || 0), Number(p.overseasHeat || 0)))
  );
  const niceMax = Math.ceil(maxVal / 100) * 100 || 100;
  const plotW = W - padL - padR;
  const plotH = H - padT - padB;
  const xAt = (idx: number) => padL + (idx / Math.max(1, points.length - 1)) * plotW;
  const yAt = (v: number) => padT + plotH - (Math.max(0, v) / niceMax) * plotH;

  const domLine = points.map((p, i) => `${xAt(i).toFixed(1)},${yAt(p.domesticHeat).toFixed(1)}`).join(" ");
  const osLine = points.map((p, i) => `${xAt(i).toFixed(1)},${yAt(p.overseasHeat).toFixed(1)}`).join(" ");
  const tickStep = Math.max(1, Math.ceil(points.length / 7));

  return (
    <Panel
      icon={<TrendingUp />}
      title="周期内国内外日热力走势"
      subtitle={`共 ${points.length} 个日快照`}
      actions={
        <div className="hh-row-wrap hh-small hh-muted">
          <span className="hh-row hh-gap-1">
            <span style={{ width: 10, height: 3, borderRadius: 2, background: "var(--chart-1)", display: "inline-block" }} />
            国内总热力 (W)
          </span>
          <span className="hh-row hh-gap-1">
            <span style={{ width: 10, height: 3, borderRadius: 2, background: "var(--chart-2)", display: "inline-block" }} />
            海外总热力 (W)
          </span>
        </div>
      }
    >
      <svg viewBox={`0 0 ${W} ${H}`} className={st.trendSvg} aria-label="国内外日热力走势图">
        {[0, 0.25, 0.5, 0.75, 1].map((r, i) => {
          const y = padT + plotH * (1 - r);
          const v = niceMax * r;
          return (
            <g key={i}>
              <line x1={padL} y1={y} x2={W - padR} y2={y} stroke="var(--border)" strokeDasharray="3 4" />
              <text
                x={padL - 8}
                y={y + 3.5}
                textAnchor="end"
                fontSize="10"
                fill="var(--text-3)"
                fontFamily="var(--font-mono)"
              >
                {v >= 1000 ? `${(v / 1000).toFixed(1)}kW` : `${Math.round(v)}W`}
              </text>
            </g>
          );
        })}
        <polyline fill="none" stroke="var(--chart-1)" strokeWidth="2.4" strokeLinejoin="round" points={domLine} />
        <polyline fill="none" stroke="var(--chart-2)" strokeWidth="2.4" strokeLinejoin="round" points={osLine} />
        {points.map((p, i) => {
          const x = xAt(i);
          const showLabel = i === 0 || i === points.length - 1 || i % tickStep === 0;
          return (
            <g key={p.date}>
              <circle cx={x} cy={yAt(p.domesticHeat)} r="3" fill="var(--chart-1)">
                <title>{`${p.date} 国内热力 ${formatHeatW(p.domesticHeat)}`}</title>
              </circle>
              <circle cx={x} cy={yAt(p.overseasHeat)} r="3" fill="var(--chart-2)">
                <title>{`${p.date} 海外热力 ${formatHeatW(p.overseasHeat)}`}</title>
              </circle>
              {showLabel && (
                <text
                  x={x}
                  y={H - 8}
                  textAnchor="middle"
                  fontSize="10"
                  fill="var(--text-3)"
                  fontFamily="var(--font-mono)"
                >
                  {p.date.slice(5)}
                </text>
              )}
            </g>
          );
        })}
      </svg>
    </Panel>
  );
}

export function DramaDashboardTab({ refreshToken, onDataMutated, onDrillCharts, onOpenOps }: Props) {
  const [period, setPeriod] = useState<IntelPeriod>("daily");
  const [market, setMarket] = useState<IntelMarket>("all");
  const [report, setReport] = useState<DataDirectionReport | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [runningNow, setRunningNow] = useState(false);

  const [signalFilter, setSignalFilter] = useState("all");
  const [themeSearch, setThemeSearch] = useState("");
  const seqRef = useRef(0);

  const loadDashboard = useCallback(async () => {
    const seq = ++seqRef.current;
    setLoading(true);
    setError("");
    try {
      const data = await api.get<DataDirectionReport>(
        `${INTEL_API_PREFIX}/dashboard${qs({ period, market })}`
      );
      if (seq !== seqRef.current) return;
      setReport(data);
    } catch (err) {
      if (seq !== seqRef.current) return;
      setError(errMsg(err) || "加载短剧情报大盘失败");
    } finally {
      if (seq === seqRef.current) setLoading(false);
    }
  }, [period, market]);

  useEffect(() => {
    loadDashboard();
  }, [loadDashboard, refreshToken]);

  const handleRunNow = async () => {
    if (runningNow) return;
    setRunningNow(true);
    try {
      const res = await api.post<SchedulerRunResponse>(`${INTEL_API_PREFIX}/scheduler/run-now`, {
        trigger: "manual",
      });
      toast.success(res?.run?.summary || "今日全网短剧与配乐采集完成，已重算日/周/月汇总");
      onDataMutated();
      loadDashboard();
    } catch (err) {
      toast.error(`触发采集失败：${errMsg(err)}`);
    } finally {
      setRunningNow(false);
    }
  };

  // 计算当前市场视野下的 6 项核心 KPI
  const activeKpi = useMemo(() => {
    if (!report) return null;
    const dom = report.domesticOverview;
    const os = report.overseasOverview;
    if (market === "domestic") {
      return {
        dramaCount: dom.dramaCount,
        totalHeatDisplay: formatHeatW(dom.totalHeat, dom.totalHeatDisplay),
        avgHeat: dom.avgHeat,
        avgEpisodes: dom.avgEpisodes,
        avgEpisodeSec: dom.avgEpisodeSec,
        avgEpisodeLabel: formatEpDuration(dom.avgEpisodeSec, dom.avgEpisodeLabel),
        avgTotalMinutes: dom.avgTotalMinutes,
        topPlatform: dom.topPlatform || report.platformStats?.[0]?.platform || "—",
        topTheme: dom.topTheme || report.themeTrends?.[0]?.theme || "—",
        avgGrowthPct: dom.avgGrowthPct,
      };
    }
    if (market === "overseas") {
      return {
        dramaCount: os.dramaCount,
        totalHeatDisplay: formatHeatW(os.totalHeat, os.totalHeatDisplay),
        avgHeat: os.avgHeat,
        avgEpisodes: os.avgEpisodes,
        avgEpisodeSec: os.avgEpisodeSec,
        avgEpisodeLabel: formatEpDuration(os.avgEpisodeSec, os.avgEpisodeLabel),
        avgTotalMinutes: os.avgTotalMinutes,
        topPlatform: os.topPlatform || report.platformStats?.[0]?.platform || "—",
        topTheme: os.topTheme || report.themeTrends?.[0]?.theme || "—",
        avgGrowthPct: os.avgGrowthPct,
      };
    }
    const totalCount = dom.dramaCount + os.dramaCount;
    const totalHeat = Number(dom.totalHeat || 0) + Number(os.totalHeat || 0);
    const weightedEp =
      totalCount > 0 ? (dom.avgEpisodes * dom.dramaCount + os.avgEpisodes * os.dramaCount) / totalCount : 0;
    const weightedSec =
      totalCount > 0 ? Math.round((dom.avgEpisodeSec * dom.dramaCount + os.avgEpisodeSec * os.dramaCount) / totalCount) : 0;
    const weightedMin =
      totalCount > 0 ? (dom.avgTotalMinutes * dom.dramaCount + os.avgTotalMinutes * os.dramaCount) / totalCount : 0;
    const weightedGrowth =
      totalCount > 0 ? (dom.avgGrowthPct * dom.dramaCount + os.avgGrowthPct * os.dramaCount) / totalCount : 0;
    return {
      dramaCount: report.totalDramas || totalCount,
      totalHeatDisplay: formatHeatW(totalHeat),
      avgHeat: totalCount > 0 ? totalHeat / totalCount : 0,
      avgEpisodes: weightedEp,
      avgEpisodeSec: weightedSec,
      avgEpisodeLabel: formatEpDuration(weightedSec),
      avgTotalMinutes: weightedMin,
      topPlatform: report.platformStats?.[0]?.platform || dom.topPlatform || "—",
      topTheme: report.themeTrends?.[0]?.theme || dom.topTheme || "—",
      avgGrowthPct: weightedGrowth,
    };
  }, [report, market]);

  const filteredThemes = useMemo(() => {
    const list = report?.themeTrends || [];
    const q = themeSearch.trim().toLowerCase();
    return list.filter((t) => {
      if (signalFilter !== "all" && t.signal !== signalFilter) return false;
      if (q && !t.theme.toLowerCase().includes(q) && !t.topPlatform.toLowerCase().includes(q)) return false;
      return true;
    });
  }, [report, signalFilter, themeSearch]);

  const maxEpCount = Math.max(1, ...(report?.episodeBuckets || []).map((b) => b.count));
  const maxDurCount = Math.max(1, ...(report?.durationBuckets || []).map((b) => b.count));

  const sched = report?.scheduler;

  function renderCompareCard(ov: MarketOverview, isOverseas: boolean) {
    const g = formatGrowthText(ov.avgGrowthPct);
    const stripe = isOverseas ? "var(--chart-2)" : "var(--chart-1)";
    return (
      <div className={st.compareCard} style={{ "--cmp-stripe": stripe } as CSSProperties}>
        <div className={st.compareHead}>
          <div className={st.compareTitleWrap}>
            <div className={st.compareIcon}>
              {isOverseas ? <Globe /> : <Flame />}
            </div>
            <div>
              <div className={st.compareTitle}>{isOverseas ? "海外短剧大盘（出海赛道）" : "国内短剧大盘（全网赛道）"}</div>
              <div className={st.compareSub}>
                {isOverseas
                  ? `本土剧 ${ov.localDramaCount ?? 0} 部 · 译制剧 ${ov.dubbedDramaCount ?? 0} 部`
                  : `覆盖付费 IAP / 免费 IAA / 端原生全渠道`}
              </div>
            </div>
          </div>
          <div className="hh-row hh-gap-1">
            <Badge tone={g.dir === "up" ? "success" : g.dir === "down" ? "danger" : "neutral"} className="hh-num">
              均增 {g.text}
            </Badge>
            <Button
              size="sm"
              variant="ghost"
              onClick={() =>
                onDrillCharts({
                  chart: isOverseas ? "overseas" : "heat",
                  period,
                  market: isOverseas ? "overseas" : "domestic",
                })
              }
            >
              查看榜单
            </Button>
          </div>
        </div>

        <div className={st.compareMetrics}>
          <div className={st.compareMetric}>
            <span className={st.compareMetricLabel}>在榜剧目</span>
            <span className={st.compareMetricValue}>{ov.dramaCount}</span>
            <span className={st.compareMetricSub}>新剧 {ov.newReleaseCount} 部</span>
          </div>
          <div className={st.compareMetric}>
            <span className={st.compareMetricLabel}>总热力值</span>
            <span className={st.compareMetricValue}>{formatHeatW(ov.totalHeat, ov.totalHeatDisplay)}</span>
            <span className={st.compareMetricSub}>均热 {formatHeatW(ov.avgHeat)}</span>
          </div>
          <div className={st.compareMetric}>
            <span className={st.compareMetricLabel}>均集数</span>
            <span className={st.compareMetricValue}>{ov.avgEpisodes.toFixed(1)}集</span>
            <span className={st.compareMetricSub}>整剧 {ov.avgTotalMinutes.toFixed(0)}分</span>
          </div>
          <div className={st.compareMetric}>
            <span className={st.compareMetricLabel}>均单集时长</span>
            <span className={st.compareMetricValue}>{formatEpDuration(ov.avgEpisodeSec, ov.avgEpisodeLabel)}</span>
            <span className={st.compareMetricSub}>{ov.avgEpisodeSec} 秒/集</span>
          </div>
        </div>

        <div className={st.compareFoot}>
          <span>
            头号平台：
            <strong className="hh-strong" style={{ color: "var(--text)" }}>
              {ov.topPlatform || "—"}
            </strong>
          </span>
          <span>
            头号题材：
            <strong className="hh-strong" style={{ color: "var(--accent-text)" }}>
              {ov.topTheme || "—"}
            </strong>
          </span>
        </div>
      </div>
    );
  }

  return (
    <div className="hh-col hh-gap-4">
      {/* 今日定时采集状态条 */}
      <div className={st.schedStrip}>
        <div className={st.schedStripLeft}>
          {sched?.running || runningNow ? (
            <Badge tone="warning" dot>
              正在采集全网数据…
            </Badge>
          ) : sched?.todayCompleted ? (
            <Badge tone="success" dot icon={<CheckCircle2 size={12} />}>
              今日定时采集已完成
            </Badge>
          ) : (
            <Badge tone="warning" dot>
              今日采集待执行
            </Badge>
          )}

          <div className={st.schedMetaList}>
            <span className={st.schedMetaItem}>
              <Clock />
              计划 <strong>{sched?.runTime || "06:00"}</strong> ({sched?.timezone || "Asia/Shanghai"})
            </span>
            <span className={st.schedMetaItem}>
              <CalendarDays />
              上次成功 <strong>{sched?.lastSuccessDate || "暂无"}</strong>
            </span>
            <span className={st.schedMetaItem}>
              <Activity />
              连续 <strong>{sched?.consecutiveDays ?? 0}</strong> 天
            </span>
            {sched?.nextRunAt && (
              <span className={st.schedMetaItem}>
                下次预计 <strong>{formatDateTimeLocal(sched.nextRunAt)}</strong>
              </span>
            )}
          </div>
        </div>

        <div className={st.schedStripRight}>
          <Button size="sm" variant="ghost" icon={<Settings2 />} onClick={onOpenOps}>
            定时任务控制台
          </Button>
          <Button
            size="sm"
            variant="primary"
            icon={<Play />}
            loading={runningNow || Boolean(sched?.running)}
            onClick={handleRunNow}
          >
            立即采集
          </Button>
        </div>
      </div>

      {/* 周期 + 市场切换栏 */}
      <div className={st.controlBar}>
        <div className={st.controlGroup}>
          <Segmented
            items={PERIOD_OPTIONS.map((p) => ({ value: p.value, label: p.fullLabel }))}
            value={period}
            onChange={setPeriod}
          />
          <Segmented items={MARKET_OPTIONS} value={market} onChange={setMarket} />
        </div>

        <div className={st.controlGroup}>
          {report?.startDate && (
            <span className={st.dateRangePill}>
              <CalendarDays />
              {report.startDate === report.endDate
                ? `${report.endDate}（日快照）`
                : `${report.startDate} ~ ${report.endDate} · ${report.snapshotDays}天汇总`}
            </span>
          )}
          <Button size="sm" variant="ghost" icon={<RefreshCw />} onClick={loadDashboard} disabled={loading}>
            刷新大盘
          </Button>
        </div>
      </div>

      {error && <ErrorState error={error} onRetry={loadDashboard} />}

      {loading && !report ? (
        <Panel>
          <LoadingBlock rows={6} label="正在聚合国内外短剧情报大盘" />
        </Panel>
      ) : !report ? (
        <EmptyState title="暂无大盘快照数据" description="请点击上方「立即采集」生成当日国内外短剧与爆款配乐情报快照" />
      ) : (
        <>
          {/* 国内大盘 vs 海外大盘对比卡 */}
          <section className={st.compareGrid} aria-label="国内外短剧大盘对比">
            {renderCompareCard(report.domesticOverview, false)}
            {renderCompareCard(report.overseasOverview, true)}
          </section>

          {/* 核心 6 项 KPI */}
          {activeKpi && (
            <section className={st.kpi6Grid} aria-label="核心大盘指标">
              <div className={st.kpiMini} style={{ "--kpi-color": "var(--chart-1)" } as CSSProperties}>
                <span className={st.kpiMiniLabel}>
                  <Film />
                  总剧目数
                </span>
                <span className={st.kpiMiniValue}>{activeKpi.dramaCount}</span>
                <span className={st.kpiMiniSub}>同期爆款音乐 {report.totalMusic} 首</span>
              </div>

              <div className={st.kpiMini} style={{ "--kpi-color": "var(--chart-4)" } as CSSProperties}>
                <span className={st.kpiMiniLabel}>
                  <Flame />
                  总热力值
                </span>
                <span className={st.kpiMiniValue}>{activeKpi.totalHeatDisplay}</span>
                <span className={st.kpiMiniSub}>单剧均热 {formatHeatW(activeKpi.avgHeat)}</span>
              </div>

              <div className={st.kpiMini} style={{ "--kpi-color": "var(--chart-2)" } as CSSProperties}>
                <span className={st.kpiMiniLabel}>
                  <Layers />
                  均集数
                </span>
                <span className={st.kpiMiniValue}>{activeKpi.avgEpisodes.toFixed(1)}集</span>
                <span className={st.kpiMiniSub}>整剧均长 {activeKpi.avgTotalMinutes.toFixed(1)} 分钟</span>
              </div>

              <div className={st.kpiMini} style={{ "--kpi-color": "var(--chart-3)" } as CSSProperties}>
                <span className={st.kpiMiniLabel}>
                  <Timer />
                  均单集时长
                </span>
                <span className={st.kpiMiniValue}>{activeKpi.avgEpisodeLabel}</span>
                <span className={st.kpiMiniSub}>均值 {activeKpi.avgEpisodeSec} 秒 / 集</span>
              </div>

              <div className={st.kpiMini} style={{ "--kpi-color": "var(--chart-5)" } as CSSProperties}>
                <span className={st.kpiMiniLabel}>
                  <Trophy />
                  头号平台
                </span>
                <button
                  type="button"
                  className={st.kpiActionBtn}
                  title={`点击查看 ${activeKpi.topPlatform} 榜单`}
                  onClick={() =>
                    activeKpi.topPlatform !== "—" &&
                    onDrillCharts({ chart: "all", period, market, platform: activeKpi.topPlatform })
                  }
                >
                  {activeKpi.topPlatform}
                </button>
                <span className={st.kpiMiniSub}>点击一键下钻该平台榜单</span>
              </div>

              <div className={st.kpiMini} style={{ "--kpi-color": "var(--chart-7)" } as CSSProperties}>
                <span className={st.kpiMiniLabel}>
                  <Compass />
                  头号题材
                </span>
                <button
                  type="button"
                  className={st.kpiActionBtn}
                  title={`点击查看「${activeKpi.topTheme}」题材榜单`}
                  onClick={() =>
                    activeKpi.topTheme !== "—" &&
                    onDrillCharts({ chart: "all", period, market, theme: activeKpi.topTheme })
                  }
                >
                  {activeKpi.topTheme}
                </button>
                <span className={st.kpiMiniSub}>点击一键下钻该题材榜单</span>
              </div>
            </section>
          )}

          {/* 数据方向洞察卡片 */}
          {report.insights && report.insights.length > 0 && (
            <Panel
              icon={<Lightbulb />}
              title="数据风向与立项洞察"
              subtitle={`基于 ${report.periodLabel} · ${report.marketLabel} 自动提炼`}
            >
              <div className={st.insightsDeckGrid}>
                {report.insights.map((ins, idx) => (
                  <div
                    key={`${ins.dimension}-${idx}`}
                    className={st.dirInsightCard}
                    style={{ "--ins-accent": INSIGHT_COLORS[idx % INSIGHT_COLORS.length] } as CSSProperties}
                  >
                    <div className={st.dirInsightDim}>
                      <Sparkles size={13} />
                      <span>{ins.dimension}</span>
                    </div>
                    <div className={st.dirInsightHeadline}>{ins.headline}</div>
                    <div className={st.dirInsightDetail}>{ins.detail}</div>
                    {ins.actionTip && <div className={st.dirInsightTip}>实操建议：{ins.actionTip}</div>}
                  </div>
                ))}
              </div>
            </Panel>
          )}

          {/* 周/月走势图 */}
          {report.dailyTrend && report.dailyTrend.length > 1 && (
            <DailyHeatTrendChart points={report.dailyTrend} />
          )}

          {/* 5 档集数分布柱图 + 5 档单集时长分布柱图 */}
          <section className={st.twoColGrid} aria-label="集数与单集时长分布">
            <Panel
              icon={<BarChart3 />}
              title="5 档集数分布"
              subtitle="点击任意档位下钻短剧榜单"
            >
              <div className={st.bucketList}>
                {(report.episodeBuckets || []).map((b, i) => {
                  const pctW = Math.max(b.count > 0 ? 6 : 0, (b.count / maxEpCount) * 100);
                  return (
                    <div
                      key={b.label}
                      className={st.bucketRow}
                      role="button"
                      tabIndex={0}
                      onClick={() =>
                        onDrillCharts({
                          chart: "all",
                          period,
                          market,
                          minEpisodes: b.min > 1 ? String(b.min) : "",
                          maxEpisodes: b.max < 90000 ? String(b.max) : "",
                        })
                      }
                      onKeyDown={(e) => {
                        if (e.key === "Enter" || e.key === " ") {
                          e.preventDefault();
                          onDrillCharts({
                            chart: "all",
                            period,
                            market,
                            minEpisodes: b.min > 1 ? String(b.min) : "",
                            maxEpisodes: b.max < 90000 ? String(b.max) : "",
                          });
                        }
                      }}
                    >
                      <span className={st.bucketLabel}>{b.label}</span>
                      <div className={st.bucketTrackWrap}>
                        <div className={st.bucketTrack}>
                          <div
                            className={st.bucketFill}
                            style={{
                              width: `${pctW.toFixed(1)}%`,
                              background: INSIGHT_COLORS[i % INSIGHT_COLORS.length],
                            }}
                          />
                        </div>
                        <span className={st.bucketSub}>
                          代表题材：{b.topTheme || "—"}
                        </span>
                      </div>
                      <div className={st.bucketRight}>
                        <span className={st.bucketCount}>
                          {b.count} 部 ({b.sharePct.toFixed(1)}%)
                        </span>
                        <span className={st.bucketHeat}>均热 {formatHeatW(b.avgHeat)}</span>
                      </div>
                    </div>
                  );
                })}
              </div>
            </Panel>

            <Panel
              icon={<Timer />}
              title="5 档单集时长分布"
              subtitle="点击任意档位下钻短剧榜单"
            >
              <div className={st.bucketList}>
                {(report.durationBuckets || []).map((b, i) => {
                  const pctW = Math.max(b.count > 0 ? 6 : 0, (b.count / maxDurCount) * 100);
                  return (
                    <div
                      key={b.label}
                      className={st.bucketRow}
                      role="button"
                      tabIndex={0}
                      onClick={() =>
                        onDrillCharts({
                          chart: "all",
                          period,
                          market,
                          minEpSec: b.minSec > 1 ? String(b.minSec) : "",
                          maxEpSec: b.maxSec < 90000 ? String(b.maxSec) : "",
                        })
                      }
                      onKeyDown={(e) => {
                        if (e.key === "Enter" || e.key === " ") {
                          e.preventDefault();
                          onDrillCharts({
                            chart: "all",
                            period,
                            market,
                            minEpSec: b.minSec > 1 ? String(b.minSec) : "",
                            maxEpSec: b.maxSec < 90000 ? String(b.maxSec) : "",
                          });
                        }
                      }}
                    >
                      <span className={st.bucketLabel}>{b.label}</span>
                      <div className={st.bucketTrackWrap}>
                        <div className={st.bucketTrack}>
                          <div
                            className={st.bucketFill}
                            style={{
                              width: `${pctW.toFixed(1)}%`,
                              background: INSIGHT_COLORS[(i + 2) % INSIGHT_COLORS.length],
                            }}
                          />
                        </div>
                        <span className={st.bucketSub}>
                          主力平台：{b.topPlatform || "—"}
                        </span>
                      </div>
                      <div className={st.bucketRight}>
                        <span className={st.bucketCount}>
                          {b.count} 部 ({b.sharePct.toFixed(1)}%)
                        </span>
                        <span className={st.bucketHeat}>均热 {formatHeatW(b.avgHeat)}</span>
                      </div>
                    </div>
                  );
                })}
              </div>
            </Panel>
          </section>

          {/* 发布平台占比表 */}
          <Panel
            flush
            icon={<Building2 />}
            title="发布平台格局与占比"
            subtitle={`共 ${(report.platformStats || []).length} 个活跃平台 · 点击行可下钻短剧榜单`}
          >
            <div className="hh-table-wrap hh-table-wrap--flush">
              <table className="hh-table">
                <thead>
                  <tr>
                    <th>排名</th>
                    <th>发布平台</th>
                    <th>市场</th>
                    <th>主力模式</th>
                    <th className="hh-num">上榜剧数</th>
                    <th>大盘占比</th>
                    <th className="hh-num">均集数</th>
                    <th className="hh-num">均单集时长</th>
                    <th className="hh-num">总热力值</th>
                    <th className="hh-num">均热力</th>
                    <th>强势题材</th>
                  </tr>
                </thead>
                <tbody>
                  {(report.platformStats || []).map((p, idx) => (
                    <tr
                      key={p.platform}
                      className={st.clickableRow}
                      onClick={() => onDrillCharts({ chart: "all", period, market, platform: p.platform })}
                    >
                      <td className="hh-mono hh-num">{idx + 1}</td>
                      <td className="hh-strong">{p.platform}</td>
                      <td>
                        <Badge tone={p.market === "overseas" ? "info" : "accent"}>
                          {p.market === "overseas" ? "海外" : "国内"}
                        </Badge>
                      </td>
                      <td>
                        <Badge tone={getBusinessModelTone(p.businessModel)}>{p.businessModel || "—"}</Badge>
                      </td>
                      <td className="hh-mono hh-num hh-strong">{p.dramaCount}</td>
                      <td>
                        <div className={st.shareCell}>
                          <div className={st.shareBar}>
                            <div className={st.shareBarFill} style={{ width: `${Math.min(100, p.sharePct * 2.5)}%` }} />
                          </div>
                          <span className="hh-mono hh-num hh-small">{p.sharePct.toFixed(1)}%</span>
                        </div>
                      </td>
                      <td className="hh-mono hh-num">{p.avgEpisodes.toFixed(1)}集</td>
                      <td className="hh-mono hh-num">{formatEpDuration(p.avgEpisodeSec, p.avgEpisodeLabel)}</td>
                      <td className="hh-mono hh-num hh-strong">{formatHeatW(p.totalHeat)}</td>
                      <td className="hh-mono hh-num">{formatHeatW(p.avgHeat)}</td>
                      <td>
                        <Badge tone="neutral">{p.topTheme || "—"}</Badge>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </Panel>

          {/* 22 类剧查查题材风向表 */}
          <Panel
            flush
            icon={<Compass />}
            title="剧查查 22 大题材风向雷达"
            subtitle={`命中 ${filteredThemes.length} / ${(report.themeTrends || []).length} 类题材 · 点击题材可直达榜单`}
            actions={
              <div className="hh-row-wrap">
                <Segmented items={SIGNAL_FILTER_ITEMS} value={signalFilter} onChange={setSignalFilter} />
                <SearchInput
                  size="sm"
                  value={themeSearch}
                  onChange={setThemeSearch}
                  placeholder="搜索题材或平台…"
                  style={{ width: 170 }}
                />
              </div>
            }
          >
            {filteredThemes.length === 0 ? (
              <EmptyState compact title="暂无匹配的题材风向" description="请切换风向标签或清空搜索词" />
            ) : (
              <div className="hh-table-wrap hh-table-wrap--flush">
                <table className="hh-table">
                  <thead>
                    <tr>
                      <th>排名</th>
                      <th>剧查查题材</th>
                      <th>风向信号</th>
                      <th className="hh-num">在榜剧数</th>
                      <th>题材占比</th>
                      <th className="hh-num">总热力值</th>
                      <th className="hh-num">均热力</th>
                      <th className="hh-num">平均环比涨幅</th>
                      <th>主力平台</th>
                    </tr>
                  </thead>
                  <tbody>
                    {filteredThemes.map((t, idx) => {
                      const g = formatGrowthText(t.avgGrowthPct);
                      return (
                        <tr
                          key={t.theme}
                          className={st.clickableRow}
                          onClick={() => onDrillCharts({ chart: "all", period, market, theme: t.theme })}
                        >
                          <td className="hh-mono hh-num">{idx + 1}</td>
                          <td className="hh-strong">{t.theme}</td>
                          <td>
                            <Badge tone={getThemeSignalTone(t.signal)} dot>
                              {t.signal}
                            </Badge>
                          </td>
                          <td className="hh-mono hh-num hh-strong">{t.dramaCount}</td>
                          <td>
                            <div className={st.shareCell}>
                              <div className={st.shareBar}>
                                <div
                                  className={st.shareBarFill}
                                  style={{ width: `${Math.min(100, t.sharePct * 3.5)}%` }}
                                />
                              </div>
                              <span className="hh-mono hh-num hh-small">{t.sharePct.toFixed(1)}%</span>
                            </div>
                          </td>
                          <td className="hh-mono hh-num hh-strong">{formatHeatW(t.totalHeat)}</td>
                          <td className="hh-mono hh-num">{formatHeatW(t.avgHeat)}</td>
                          <td className="hh-num">
                            <span
                              className={clsx(
                                g.dir === "up" && st.growthUp,
                                g.dir === "down" && st.growthDown,
                                g.dir === "flat" && st.growthFlat
                              )}
                            >
                              {g.text}
                            </span>
                          </td>
                          <td>{t.topPlatform || "—"}</td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
            )}
          </Panel>
        </>
      )}
    </div>
  );
}
