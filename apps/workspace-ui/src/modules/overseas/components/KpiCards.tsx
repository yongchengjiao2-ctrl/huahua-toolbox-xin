import type { CSSProperties } from "react";
import { Clock, Film, Layers, Trophy } from "lucide-react";
import { clsx } from "@/core/format";
import { Badge, Card, Skeleton } from "@/ui";
import { fmtHoursMin, fmtNum, numVal, truncateLabel, type Summary } from "../lib";
import s from "../overseas.module.css";

interface Props {
  summary?: Summary;
  initialized: boolean;
  loading: boolean;
  onFilterPlatform: (platform: string) => void;
  onFilterTheme: (theme: string) => void;
}

export function KpiCards({ summary, initialized, loading, onFilterPlatform, onFilterTheme }: Props) {
  if (!initialized && loading) {
    return (
      <section className={s.kpiGrid} aria-label="核心指标加载中">
        {[0, 1, 2, 3].map((i) => (
          <Card key={i} className={s.kpiCard}>
            <Skeleton width="46%" height={14} />
            <Skeleton width="62%" height={28} />
            <Skeleton width="84%" height={13} />
          </Card>
        ))}
      </section>
    );
  }

  const su = summary || {};
  const totalShows = numVal(su.totalShows, 0);
  const hasData = initialized && totalShows > 0;

  const platformCount = numVal(su.platformCount, 0);
  const themeCount = numVal(su.themeCount, 0);
  const avgHeat = numVal(su.avgHeatScore, 0);

  const avgEpisodes = numVal(su.avgEpisodes, 0);
  const medianEpisodes = numVal(su.medianEpisodes, 0);
  const avgPaywall = numVal(su.avgPaywallEpisode, 0);

  const avgEpSec = numVal(su.avgEpisodeSec, 0);
  const medianEpSec = numVal(su.medianEpisodeSec, 0);
  const avgTotalMin = numVal(su.avgTotalDurationMin, 0);

  const topPlatform = su.topPlatform || "";
  const topPlatformShare = numVal(su.topPlatformShare, 0);
  const topTheme = su.topTheme || "";
  const topThemeShare = numVal(su.topThemeShare, 0);

  return (
    <section className={s.kpiGrid} aria-label="核心 KPI 指标">
      <Card className={s.kpiCard} style={{ "--kpi-stripe": "var(--chart-1)" } as CSSProperties}>
        <div className={s.kpiHead}>
          <span className={s.kpiLabel}>
            <Film />
            在榜剧集规模
          </span>
          <Badge tone="accent" className="hh-num">
            均热 {hasData ? fmtNum(avgHeat, 1) : "—"}
          </Badge>
        </div>
        <div className={s.kpiMain}>
          <span className={s.kpiValue}>{hasData ? totalShows : loading ? "…" : "0"}</span>
          <span className={s.kpiUnit}>部上榜剧</span>
        </div>
        <div className={s.kpiFoot}>
          <span className={s.kpiMeta}>
            覆盖平台 <strong>{platformCount}</strong> 个
          </span>
          <span className={s.kpiMeta}>
            热门赛道 <strong>{themeCount}</strong> 类
          </span>
        </div>
      </Card>

      <Card className={s.kpiCard} style={{ "--kpi-stripe": "var(--chart-2)" } as CSSProperties}>
        <div className={s.kpiHead}>
          <span className={s.kpiLabel}>
            <Layers />
            集数结构基准
          </span>
          <Badge tone="info" className="hh-num">
            中位 {hasData ? fmtNum(medianEpisodes, 0) : "—"} 集
          </Badge>
        </div>
        <div className={s.kpiMain}>
          <span className={s.kpiValue}>{hasData ? fmtNum(avgEpisodes, 1) : "—"}</span>
          <span className={s.kpiUnit}>集 / 均值</span>
        </div>
        <div className={s.kpiFoot}>
          <span className={s.kpiMeta}>
            付费卡点 <strong>第 {hasData ? fmtNum(avgPaywall, 1) : "—"} 集</strong>
          </span>
          <span className={s.kpiMeta}>
            占比 <strong>{hasData && avgEpisodes > 0 ? `${fmtNum((avgPaywall / avgEpisodes) * 100, 1)}%` : "—"}</strong>
          </span>
        </div>
      </Card>

      <Card className={s.kpiCard} style={{ "--kpi-stripe": "var(--chart-4)" } as CSSProperties}>
        <div className={s.kpiHead}>
          <span className={s.kpiLabel}>
            <Clock />
            时长结构基准
          </span>
          <Badge tone="warning" className="hh-num">
            中位 {hasData ? `${fmtNum(medianEpSec, 0)}s` : "—"}
          </Badge>
        </div>
        <div className={s.kpiMain}>
          <span className={s.kpiValue}>{hasData ? fmtNum(avgEpSec, 1) : "—"}</span>
          <span className={s.kpiUnit}>秒 / 单集</span>
        </div>
        <div className={s.kpiFoot}>
          <span className={s.kpiMeta}>
            整剧均长 <strong>{hasData ? `${fmtNum(avgTotalMin, 1)} 分钟` : "—"}</strong>
          </span>
          {hasData && <span className="hh-subtle">{fmtHoursMin(avgTotalMin)}</span>}
        </div>
      </Card>

      <Card className={s.kpiCard} style={{ "--kpi-stripe": "var(--chart-5)" } as CSSProperties}>
        <div className={s.kpiHead}>
          <span className={s.kpiLabel}>
            <Trophy />
            霸榜核心赛道
          </span>
          <Badge tone="accent" className="hh-num">
            {hasData ? `${fmtNum(topPlatformShare, 1)}% 占比` : "—"}
          </Badge>
        </div>
        <div className={s.kpiMain}>
          {hasData && topPlatform ? (
            <button
              type="button"
              className={clsx(s.kpiValue, s.kpiValueText, s.kpiLinkBtn)}
              style={{ maxWidth: "100%", textDecoration: "none", color: "var(--text)" }}
              title={`点击筛选 ${topPlatform} 上榜剧`}
              onClick={() => onFilterPlatform(topPlatform)}
            >
              {topPlatform}
            </button>
          ) : (
            <span className={clsx(s.kpiValue, s.kpiValueText)}>—</span>
          )}
          <span className={s.kpiUnit}>Top 1 平台</span>
        </div>
        <div className={s.kpiFoot}>
          <span className={s.kpiMeta}>
            爆款主题：
            {hasData && topTheme ? (
              <button
                type="button"
                className={s.kpiLinkBtn}
                title={`点击按「${topTheme}」筛选`}
                onClick={() => onFilterTheme(topTheme)}
              >
                {truncateLabel(topTheme, 15)}
              </button>
            ) : (
              <strong>—</strong>
            )}
          </span>
          <span className={s.kpiMeta}>
            <strong>{hasData ? `${fmtNum(topThemeShare, 1)}%` : "—"}</strong>
          </span>
        </div>
      </Card>
    </section>
  );
}
