import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  BarChart3,
  Building2,
  ChevronDown,
  ChevronRight,
  Flame,
  Play,
  RefreshCw,
  TrendingUp,
} from "lucide-react";
import { api, errMsg, qs } from "@/core/api";
import {
  Badge,
  Button,
  ErrorState,
  LoadingBlock,
  Panel,
  Segmented,
  StatCard,
  toast,
} from "@/ui";
import {
  INTEL_API_PREFIX,
  MARKET_OPTIONS,
  PERIOD_OPTIONS,
  formatEpDuration,
  formatGrowthText,
  formatHeatW,
  type ChartDrillPreset,
  type DailyTrendPoint,
  type DataDirectionReport,
  type IntelMarket,
  type IntelPeriod,
  type SchedulerRunResponse,
} from "../intelLib";
import { DramaOpsTab } from "./DramaOpsTab";
import s from "../overseas.module.css";
import st from "../intel.module.css";

interface Props {
  refreshToken: number;
  onDataMutated: () => void;
  onDrillCharts: (preset: ChartDrillPreset) => void;
  onOpenOps: () => void;
}

function DailyHeatTrendChart({ points }: { points: DailyTrendPoint[] }) {
  if (!points || points.length < 2) return null;
  const W = 720;
  const H = 168;
  const padL = 52;
  const padR = 20;
  const padT = 16;
  const padB = 26;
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
    <svg viewBox={`0 0 ${W} ${H}`} className={st.trendSvg} aria-label="国内外日热力走势图">
      {[0, 0.5, 1].map((r, i) => {
        const y = padT + plotH * (1 - r);
        const v = niceMax * r;
        return (
          <g key={i}>
            <line x1={padL} y1={y} x2={W - padR} y2={y} stroke="var(--border)" strokeDasharray="3 4" />
            <text x={padL - 8} y={y + 3.5} textAnchor="end" fontSize="10" fill="var(--text-3)" fontFamily="var(--font-mono)">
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
        return showLabel ? (
          <text key={p.date} x={x} y={H - 6} textAnchor="middle" fontSize="10" fill="var(--text-3)" fontFamily="var(--font-mono)">
            {p.date.slice(5)}
          </text>
        ) : null;
      })}
    </svg>
  );
}

export function DramaDashboardTab({ refreshToken, onDataMutated, onDrillCharts }: Props) {
  const [period, setPeriod] = useState<IntelPeriod>("daily");
  const [market, setMarket] = useState<IntelMarket>("all");
  const [report, setReport] = useState<DataDirectionReport | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [runningNow, setRunningNow] = useState(false);

  // 可折叠深度模块，避免首屏视觉过载
  const [chartsOpen, setChartsOpen] = useState(true);
  const [themesOpen, setThemesOpen] = useState(false);
  const [opsOpen, setOpsOpen] = useState(false);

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
      setError(errMsg(err) || "加载深度洞察失败");
    } finally {
      if (seq === seqRef.current) setLoading(false);
    }
  }, [period, market]);

  useEffect(() => {
    void loadDashboard();
  }, [loadDashboard, refreshToken]);

  const handleRunNow = async () => {
    if (runningNow) return;
    setRunningNow(true);
    try {
      const res = await api.post<SchedulerRunResponse>(`${INTEL_API_PREFIX}/scheduler/run-now`, {
        trigger: "manual",
      });
      toast.success(res?.run?.summary || "全网短剧与配乐实时采集完成");
      onDataMutated();
      void loadDashboard();
    } catch (err) {
      toast.error(`触发采集失败：${errMsg(err)}`);
    } finally {
      setRunningNow(false);
    }
  };

  const kpi = useMemo(() => {
    if (!report) return null;
    const dom = report.domesticOverview;
    const os = report.overseasOverview;
    if (market === "domestic") {
      return {
        count: dom.dramaCount,
        heat: formatHeatW(dom.totalHeat, dom.totalHeatDisplay),
        ep: `${Math.round(dom.avgEpisodes || 0)} 集`,
        dur: formatEpDuration(dom.avgEpisodeSec, dom.avgEpisodeLabel),
        topPlatform: dom.topPlatform || "—",
        topTheme: dom.topTheme || "—",
      };
    }
    if (market === "overseas") {
      return {
        count: os.dramaCount,
        heat: formatHeatW(os.totalHeat, os.totalHeatDisplay),
        ep: `${Math.round(os.avgEpisodes || 0)} 集`,
        dur: formatEpDuration(os.avgEpisodeSec, os.avgEpisodeLabel),
        topPlatform: os.topPlatform || "—",
        topTheme: os.topTheme || "—",
      };
    }
    const total = (dom.dramaCount || 0) + (os.dramaCount || 0);
    return {
      count: total,
      heat: formatHeatW((dom.totalHeat || 0) + (os.totalHeat || 0)),
      ep: `${Math.round(((dom.avgEpisodes || 0) + (os.avgEpisodes || 0)) / 2)} 集`,
      dur: formatEpDuration(Math.round(((dom.avgEpisodeSec || 0) + (os.avgEpisodeSec || 0)) / 2)),
      topPlatform: dom.topPlatform || os.topPlatform || "—",
      topTheme: dom.topTheme || os.topTheme || "—",
    };
  }, [report, market]);

  return (
    <div className="hh-col hh-gap-3">
      {/* 精简采集触发与周期控制栏 */}
      <div className={st.controlBar}>
        <div className={st.controlGroup}>
          <Segmented items={MARKET_OPTIONS} value={market} onChange={setMarket} />
          <Segmented
            items={PERIOD_OPTIONS.map((p) => ({ value: p.value, label: p.label }))}
            value={period}
            onChange={setPeriod}
          />
        </div>
        <div className={st.controlGroup}>
          {report?.scheduler?.lastSuccessDate && (
            <span className="hh-xs hh-subtle">上次采集：{report.scheduler.lastSuccessDate}</span>
          )}
          <Button size="sm" variant="primary" icon={<Play size={13} />} loading={runningNow} onClick={handleRunNow}>
            立即全网采集
          </Button>
          <Button size="sm" variant="ghost" icon={<RefreshCw size={13} />} onClick={loadDashboard} disabled={loading}>
            刷新
          </Button>
        </div>
      </div>

      {error && <ErrorState error={error} onRetry={loadDashboard} />}

      {loading && !report ? (
        <Panel>
          <LoadingBlock rows={4} label="正在汇总短剧深度洞察" />
        </Panel>
      ) : kpi ? (
        <>
          {/* 4 项精炼核心 KPI */}
          <div className={s.kpiGrid}>
            <StatCard label="在榜剧集规模" value={kpi.count} unit="部" icon={<BarChart3 />} />
            <StatCard label="周期总热力" value={kpi.heat} icon={<Flame />} />
            <StatCard label="均集数 / 单集时长" value={`${kpi.ep} · ${kpi.dur}`} icon={<TrendingUp />} />
            <StatCard label="头部平台 / 热门题材" value={`${kpi.topPlatform} · ${kpi.topTheme}`} icon={<Building2 />} />
          </div>

          {/* 折叠块 1：热力走势图 */}
          <div className={s.collapsibleBox}>
            <button type="button" className={s.collapsibleHead} onClick={() => setChartsOpen((v) => !v)}>
              <span className="hh-row hh-gap-2 hh-strong">
                {chartsOpen ? <ChevronDown size={15} /> : <ChevronRight size={15} />}
                <TrendingUp size={15} />
                周期内国内外日热力走势
              </span>
              <span className="hh-xs hh-subtle">
                {report?.dailyTrend?.length ? `${report.dailyTrend.length} 个快照` : "点击展开"}
              </span>
            </button>
            {chartsOpen && (
              <div className={s.collapsibleBody}>
                {report?.dailyTrend && report.dailyTrend.length >= 2 ? (
                  <DailyHeatTrendChart points={report.dailyTrend} />
                ) : (
                  <div className="hh-xs hh-subtle">积累 2 天及以上采集快照后自动呈现趋势曲线</div>
                )}
              </div>
            )}
          </div>

          {/* 折叠块 2：题材风向与平台占比（默认折叠，按需展开） */}
          <div className={s.collapsibleBox}>
            <button type="button" className={s.collapsibleHead} onClick={() => setThemesOpen((v) => !v)}>
              <span className="hh-row hh-gap-2 hh-strong">
                {themesOpen ? <ChevronDown size={15} /> : <ChevronRight size={15} />}
                <Flame size={15} />
                题材风向与平台分布明细
              </span>
              <span className="hh-xs hh-subtle">
                {(report?.themeTrends || []).length} 个题材 · {(report?.platformStats || []).length} 个平台
              </span>
            </button>
            {themesOpen && (
              <div className={s.collapsibleBody}>
                <div className={s.themeChipGrid}>
                  {(report?.themeTrends || []).slice(0, 12).map((t) => {
                    const g = formatGrowthText(t.avgGrowthPct);
                    return (
                      <button
                        key={t.theme}
                        type="button"
                        className={s.themeMiniCard}
                        onClick={() => onDrillCharts({ chart: "all", period, market, theme: t.theme })}
                      >
                        <div className="hh-between hh-row" style={{ width: "100%" }}>
                          <span className="hh-strong">{t.theme}</span>
                          <Badge tone="accent">{t.dramaCount} 部</Badge>
                        </div>
                        <div className="hh-between hh-row hh-xs hh-muted" style={{ width: "100%" }}>
                          <span>均热 {formatHeatW(t.avgHeat)}</span>
                          <span className={g.dir === "up" ? st.growthUp : g.dir === "down" ? st.growthDown : st.growthFlat}>
                            {g.text}
                          </span>
                        </div>
                      </button>
                    );
                  })}
                </div>
              </div>
            )}
          </div>

          {/* 折叠块 3：承制方公司库与定时采集计划（默认折叠，保留全部运维能力） */}
          <div className={s.collapsibleBox}>
            <button type="button" className={s.collapsibleHead} onClick={() => setOpsOpen((v) => !v)}>
              <span className="hh-row hh-gap-2 hh-strong">
                {opsOpen ? <ChevronDown size={15} /> : <ChevronRight size={15} />}
                <Building2 size={15} />
                承制方公司库 & 每日定时采集计划
              </span>
              <span className="hh-xs hh-subtle">按需展开运维面板</span>
            </button>
            {opsOpen && (
              <div className={s.collapsibleBody}>
                <DramaOpsTab
                  refreshToken={refreshToken}
                  onDataMutated={onDataMutated}
                  onDrillCompany={onDrillCharts}
                />
              </div>
            )}
          </div>
        </>
      ) : null}
    </div>
  );
}
