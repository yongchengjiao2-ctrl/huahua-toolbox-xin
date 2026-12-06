import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  Download,
  Flame,
  Globe,
  Plus,
  RefreshCw,
  TrendingUp,
} from "lucide-react";
import { api, downloadFile, errMsg, qs } from "@/core/api";
import { clsx, fmtRelative } from "@/core/format";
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
import { fmtMetricNum } from "@/modules/workspace/shared";
import { todayIso } from "../lib";
import {
  INTEL_API_PREFIX,
  MARKET_OPTIONS,
  PERIOD_OPTIONS,
  formatGrowthText,
  formatHeatW,
  type ChartDrillPreset,
  type ChartsResponse,
  type DramaIntelItem,
  type IntelMarket,
  type IntelPeriod,
} from "../intelLib";
import s from "../overseas.module.css";
import st from "../intel.module.css";

interface Props {
  refreshToken: number;
  drillPreset: ChartDrillPreset | null;
  drillSeq: number;
  onOpenImport: (kind: "drama" | "music") => void;
}

type RankingSource = "hongguo" | "intel";
type HongguoTab = "all" | "human" | "comic" | "ai";

interface HongguoHotDrama {
  seriesId: string;
  title: string;
  tabType: string;
  tabName?: string;
  rank: number;
  episodeCount: number;
  coverUrl?: string;
  categories?: string[];
  heat?: number | null;
  heatText?: string;
  favorites?: number | null;
  rankLabel?: string;
  detailUrl?: string;
}

interface HongguoHotPayload {
  ok?: boolean;
  error?: string;
  fetchedAt?: string;
  sections?: Record<string, HongguoHotDrama[]>;
  allItems?: HongguoHotDrama[];
}

const HONGGUO_TABS: Array<{ value: HongguoTab; label: string }> = [
  { value: "all", label: "热播短剧" },
  { value: "human", label: "真人剧" },
  { value: "comic", label: "漫剧" },
  { value: "ai", label: "AI剧" },
];

export function DramaChartsTab({ refreshToken, drillPreset, drillSeq }: Props) {
  const [source, setSource] = useState<RankingSource>("hongguo");
  const [hgTab, setHgTab] = useState<HongguoTab>("all");
  const [period, setPeriod] = useState<IntelPeriod>("daily");
  const [market, setMarket] = useState<IntelMarket>("all");
  const [search, setSearch] = useState("");

  const [hgData, setHgData] = useState<HongguoHotPayload | null>(null);
  const [hgLoading, setHgLoading] = useState(true);
  const [hgError, setHgError] = useState("");

  const [intelResp, setIntelResp] = useState<ChartsResponse | null>(null);
  const [intelLoading, setIntelLoading] = useState(false);
  const [intelError, setIntelError] = useState("");

  const [trackingKey, setTrackingKey] = useState("");
  const [exporting, setExporting] = useState(false);
  const lastDrillSeqRef = useRef(0);

  // 响应从音乐/深度洞察钻取到全网/海外短剧榜
  useEffect(() => {
    if (!drillPreset || drillSeq === lastDrillSeqRef.current) return;
    lastDrillSeqRef.current = drillSeq;
    setSource("intel");
    if (drillPreset.period) setPeriod(drillPreset.period);
    if (drillPreset.market) setMarket(drillPreset.market);
    setSearch(drillPreset.search || drillPreset.theme || drillPreset.platform || "");
  }, [drillPreset, drillSeq]);

  const loadHongguo = useCallback(async (force = false) => {
    setHgLoading(true);
    setHgError("");
    try {
      const data = await api.get<HongguoHotPayload>(
        force ? "/api/v1/studio/hongguo-hot?refresh=1" : "/api/v1/studio/hongguo-hot"
      );
      setHgData(data);
      if (data && data.ok === false && data.error) {
        setHgError(data.error);
      }
    } catch (e) {
      setHgError(errMsg(e) || "加载红果实时热榜失败");
    } finally {
      setHgLoading(false);
    }
  }, []);

  const loadIntel = useCallback(async () => {
    setIntelLoading(true);
    setIntelError("");
    try {
      const data = await api.get<ChartsResponse>(
        `${INTEL_API_PREFIX}/charts${qs({
          chart: market === "overseas" ? "overseas" : "heat",
          period,
          market,
          search: search.trim() || undefined,
        })}`
      );
      setIntelResp(data);
    } catch (e) {
      setIntelError(errMsg(e) || "加载短剧榜单失败");
    } finally {
      setIntelLoading(false);
    }
  }, [period, market, search]);

  useEffect(() => {
    if (source === "hongguo") {
      void loadHongguo(false);
    } else {
      void loadIntel();
    }
  }, [source, loadHongguo, loadIntel, refreshToken]);

  const hgRows = useMemo(() => {
    const raw =
      (hgData?.sections?.[hgTab] && hgData.sections[hgTab].length > 0
        ? hgData.sections[hgTab]
        : hgTab === "all"
          ? hgData?.allItems || []
          : []) || [];
    const q = search.trim().toLowerCase();
    if (!q) return raw;
    return raw.filter((item) =>
      `${item.title} ${(item.categories || []).join(" ")} ${item.rankLabel || ""}`.toLowerCase().includes(q)
    );
  }, [hgData, hgTab, search]);

  const intelRows: DramaIntelItem[] = intelResp?.items || [];

  const handleTrackDrama = async (title: string, shareUrl = "", group = "热榜追踪") => {
    const key = title;
    setTrackingKey(key);
    try {
      await api("/api/v1/studio/drama-metrics/v2/search-collect", {
        method: "POST",
        body: {
          title,
          season: 1,
          shareUrl,
          group,
          saveSnapshot: true,
        },
      });
      toast.success(`已将《${title}》加入首页与数据日报追踪`);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setTrackingKey("");
    }
  };

  const handleExportCsv = async () => {
    if (exporting) return;
    setExporting(true);
    try {
      const url = `${INTEL_API_PREFIX}/export${qs({
        kind: "drama",
        format: "csv",
        chart: market === "overseas" ? "overseas" : "heat",
        period,
        market,
        search: search.trim() || undefined,
      })}`;
      await downloadFile(url, `huahua-drama-rankings-${period}-${todayIso()}.csv`);
      toast.success("榜单 CSV 导出成功");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setExporting(false);
    }
  };

  const renderRankBadge = (rank: number) => {
    const topCls = rank === 1 ? st.rankTop1 : rank === 2 ? st.rankTop2 : rank === 3 ? st.rankTop3 : "";
    return <span className={clsx(st.rankNum, topCls)}>{rank > 0 ? rank : "-"}</span>;
  };

  return (
    <div className="hh-col hh-gap-3">
      {/* 精简控制条：红果实时热榜 / 全网海外榜单切换 + 搜索 */}
      <div className={st.controlBar}>
        <div className={st.controlGroup}>
          <Segmented<RankingSource>
            value={source}
            onChange={setSource}
            items={[
              { value: "hongguo", label: "红果实时热榜", icon: <Flame size={13} /> },
              { value: "intel", label: "全网 / 海外榜", icon: <Globe size={13} /> },
            ]}
          />

          {source === "hongguo" ? (
            <Segmented<HongguoTab> value={hgTab} onChange={setHgTab} items={HONGGUO_TABS} />
          ) : (
            <>
              <Segmented<IntelMarket> value={market} onChange={setMarket} items={MARKET_OPTIONS} />
              <Segmented<IntelPeriod>
                value={period}
                onChange={setPeriod}
                items={PERIOD_OPTIONS.map((p) => ({ value: p.value, label: p.label }))}
              />
            </>
          )}
        </div>

        <div className={st.controlGroup}>
          <SearchInput
            size="sm"
            value={search}
            onChange={setSearch}
            placeholder="搜索剧名 / 题材标签…"
            style={{ width: 220 }}
          />
          {source === "hongguo" ? (
            <Button size="sm" icon={<RefreshCw />} loading={hgLoading} onClick={() => void loadHongguo(true)}>
              实采刷新
            </Button>
          ) : (
            <Button size="sm" icon={<Download />} loading={exporting} onClick={() => void handleExportCsv()}>
              导出 CSV
            </Button>
          )}
        </div>
      </div>

      {/* 红果实时热榜（精简 6 列） */}
      {source === "hongguo" ? (
        <Panel
          flush
          icon={<Flame />}
          title="今日红果短剧实时热榜"
          subtitle={
            <span className="hh-row hh-gap-2">
              <Badge tone="accent">{hgRows.length} 部</Badge>
              {hgData?.fetchedAt && <span className="hh-xs hh-subtle">{fmtRelative(hgData.fetchedAt)}实采</span>}
            </span>
          }
        >
          {hgLoading && !hgData ? (
            <div style={{ padding: 16 }}>
              <LoadingBlock rows={6} label="正在实时抓取红果热榜" />
            </div>
          ) : hgError && hgRows.length === 0 ? (
            <div style={{ padding: 16 }}>
              <ErrorState error={hgError} onRetry={() => void loadHongguo(true)} />
            </div>
          ) : hgRows.length === 0 ? (
            <EmptyState
              cat
              title="暂无匹配的红果热榜剧集"
              description="尝试清空搜索词或点击右上角「实采刷新」"
            />
          ) : (
            <div className="hh-table-wrap hh-table-wrap--flush">
              <table className="hh-table">
                <thead>
                  <tr>
                    <th style={{ width: 72 }}>排名</th>
                    <th>剧名与标签</th>
                    <th style={{ width: 120 }}>平台</th>
                    <th style={{ width: 136 }}>热度</th>
                    <th style={{ width: 140 }}>趋势 / 榜位</th>
                    <th style={{ width: 120, textAlign: "right" }}>操作</th>
                  </tr>
                </thead>
                <tbody>
                  {hgRows.map((item, idx) => {
                    const rank = item.rank || idx + 1;
                    return (
                      <tr key={`${item.seriesId || item.title}-${idx}`}>
                        <td>{renderRankBadge(rank)}</td>
                        <td>
                          <div className={s.cleanDramaCell}>
                            {item.coverUrl ? (
                              <img
                                src={item.coverUrl}
                                alt={item.title}
                                className={s.cleanCover}
                                loading="lazy"
                                referrerPolicy="no-referrer"
                              />
                            ) : null}
                            <div style={{ minWidth: 0 }}>
                              <div className={s.dramaTitle}>{item.title}</div>
                              <div className={s.subMeta}>
                                {item.episodeCount > 0 ? `共 ${item.episodeCount} 集` : ""}
                                {item.categories && item.categories.length > 0
                                  ? `${item.episodeCount > 0 ? " · " : ""}${item.categories.slice(0, 3).join(" / ")}`
                                  : ""}
                              </div>
                            </div>
                          </div>
                        </td>
                        <td>
                          <Badge tone="accent">红果短剧</Badge>
                        </td>
                        <td>
                          <span className={s.heatVal}>
                            <Flame />
                            {item.heatText || (item.heat ? fmtMetricNum(item.heat) : "热播")}
                          </span>
                        </td>
                        <td>
                          {item.rankLabel ? (
                            <Badge tone="info">{item.rankLabel}</Badge>
                          ) : (
                            <span className="hh-xs hh-subtle">在榜 Top {rank}</span>
                          )}
                        </td>
                        <td style={{ textAlign: "right" }}>
                          <Button
                            size="sm"
                            variant="soft"
                            icon={<Plus size={12} />}
                            loading={trackingKey === item.title}
                            onClick={() => void handleTrackDrama(item.title, item.detailUrl || "", "红果热榜")}
                          >
                            追踪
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
      ) : (
        /* 全网 / 海外短剧榜单（精简 6 列） */
        <Panel
          flush
          icon={<TrendingUp />}
          title="全网与海外短剧热榜"
          subtitle={<Badge tone="accent">{intelResp?.total ?? intelRows.length} 部</Badge>}
        >
          {intelLoading && !intelResp ? (
            <div style={{ padding: 16 }}>
              <LoadingBlock rows={6} label="正在加载全网/海外短剧榜" />
            </div>
          ) : intelError && intelRows.length === 0 ? (
            <div style={{ padding: 16 }}>
              <ErrorState error={intelError} onRetry={() => void loadIntel()} />
            </div>
          ) : intelRows.length === 0 ? (
            <EmptyState cat title="当前筛选暂无上榜短剧" description="可切换市场或周期后重试" />
          ) : (
            <div className="hh-table-wrap hh-table-wrap--flush">
              <table className="hh-table">
                <thead>
                  <tr>
                    <th style={{ width: 72 }}>排名</th>
                    <th>剧名与标签</th>
                    <th style={{ width: 130 }}>平台</th>
                    <th style={{ width: 130 }}>热度</th>
                    <th style={{ width: 130 }}>趋势</th>
                    <th style={{ width: 120, textAlign: "right" }}>操作</th>
                  </tr>
                </thead>
                <tbody>
                  {intelRows.map((d) => {
                    const g = formatGrowthText(d.growthPct);
                    return (
                      <tr key={d.id}>
                        <td>{renderRankBadge(d.rank)}</td>
                        <td>
                          <div className={s.dramaTitle}>{d.title}</div>
                          <div className={s.subMeta}>
                            {[d.theme, d.episodes > 0 ? `${d.episodes}集` : "", d.region].filter(Boolean).join(" · ")}
                          </div>
                        </td>
                        <td>
                          <div className="hh-row hh-gap-1">
                            <Badge tone={d.market === "overseas" ? "info" : "neutral"}>
                              {d.market === "overseas" ? "海外" : "国内"}
                            </Badge>
                            <span className="hh-small hh-strong">{d.platform || "—"}</span>
                          </div>
                        </td>
                        <td>
                          <span className={s.heatVal}>
                            <Flame />
                            {formatHeatW(d.heatScore, d.heatDisplay)}
                          </span>
                        </td>
                        <td>
                          <div className="hh-row hh-gap-1">
                            {d.isNew ? (
                              <span className={st.trendNew}>新</span>
                            ) : d.rankDelta > 0 ? (
                              <span className={st.trendUp}>▲{d.rankDelta}</span>
                            ) : d.rankDelta < 0 ? (
                              <span className={st.trendDown}>▼{Math.abs(d.rankDelta)}</span>
                            ) : (
                              <span className={st.trendFlat}>-</span>
                            )}
                            <span className={clsx("hh-xs", g.dir === "up" ? st.growthUp : g.dir === "down" ? st.growthDown : st.growthFlat)}>
                              {g.text}
                            </span>
                          </div>
                        </td>
                        <td style={{ textAlign: "right" }}>
                          <Button
                            size="sm"
                            variant="soft"
                            icon={<Plus size={12} />}
                            loading={trackingKey === d.title}
                            onClick={() => void handleTrackDrama(d.title, "", d.market === "overseas" ? "海外热榜" : "热榜追踪")}
                          >
                            追踪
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
      )}
    </div>
  );
}
