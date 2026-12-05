import { Fragment, useCallback, useEffect, useMemo, useRef, useState, type CSSProperties } from "react";
import {
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  CalendarDays,
  ChevronDown,
  ChevronRight,
  Download,
  ExternalLink,
  FileCode2,
  FileSpreadsheet,
  Flame,
  RefreshCw,
  RotateCcw,
  Upload,
} from "lucide-react";
import { api, downloadFile, errMsg, qs } from "@/core/api";
import { clsx } from "@/core/format";
import {
  Badge,
  Button,
  Card,
  EmptyState,
  ErrorState,
  Input,
  LoadingBlock,
  Menu,
  Panel,
  SearchInput,
  Segmented,
  Select,
  Tag,
  toast,
} from "@/ui";
import { platformColor, todayIso } from "../lib";
import {
  DEFAULT_DRAMA_PLATFORMS,
  DEFAULT_DRAMA_THEMES,
  DEFAULT_LANGUAGES,
  DRAMA_CHART_BOARDS,
  DURATION_PRESET_BUCKETS,
  EPISODE_PRESET_BUCKETS,
  INTEL_API_PREFIX,
  MARKET_OPTIONS,
  PERIOD_OPTIONS,
  formatEpDuration,
  formatGrowthText,
  formatHeatW,
  formatTotalMinReadable,
  formatViewsDelta,
  getBusinessModelTone,
  intelChartName,
  mergeUnique,
  sanitizeHttpUrl,
  type ChartDrillPreset,
  type ChartsResponse,
  type DramaIntelItem,
  type IntelChartType,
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

type ChartSortBy = "" | "rank" | "heat" | "growth" | "episodes" | "epsec" | "runningdays";

interface FilterState {
  chart: IntelChartType;
  period: IntelPeriod;
  market: IntelMarket;
  platform: string;
  theme: string;
  language: string;
  producer: string;
  minEpisodes: string;
  maxEpisodes: string;
  minEpSec: string;
  maxEpSec: string;
  search: string;
  sortBy: ChartSortBy;
  sortDir: "asc" | "desc";
}

const INITIAL_FILTERS: FilterState = {
  chart: "heat",
  period: "daily",
  market: "all",
  platform: "",
  theme: "",
  language: "",
  producer: "",
  minEpisodes: "",
  maxEpisodes: "",
  minEpSec: "",
  maxEpSec: "",
  search: "",
  sortBy: "",
  sortDir: "desc",
};

export function DramaChartsTab({ refreshToken, drillPreset, drillSeq, onOpenImport }: Props) {
  const [filters, setFilters] = useState<FilterState>(INITIAL_FILTERS);
  const [searchDraft, setSearchDraft] = useState("");
  const [resp, setResp] = useState<ChartsResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [expandedId, setExpandedId] = useState<string | null>(null);
  const [exporting, setExporting] = useState(false);

  const reqSeqRef = useRef(0);
  const debounceRef = useRef<number | null>(null);
  const lastDrillSeqRef = useRef(0);

  // 接收跨页签下钻筛选（如从大盘/公司库/音乐关联短剧直达）
  useEffect(() => {
    if (!drillPreset || drillSeq === lastDrillSeqRef.current) return;
    lastDrillSeqRef.current = drillSeq;
    setFilters({
      ...INITIAL_FILTERS,
      chart: drillPreset.chart ?? "all",
      period: drillPreset.period ?? "daily",
      market: drillPreset.market ?? "all",
      platform: drillPreset.platform ?? "",
      theme: drillPreset.theme ?? "",
      producer: drillPreset.producer ?? "",
      search: drillPreset.search ?? "",
      minEpisodes: drillPreset.minEpisodes ?? "",
      maxEpisodes: drillPreset.maxEpisodes ?? "",
      minEpSec: drillPreset.minEpSec ?? "",
      maxEpSec: drillPreset.maxEpSec ?? "",
    });
    setSearchDraft(drillPreset.search ?? "");
    setExpandedId(null);
  }, [drillPreset, drillSeq]);

  // 搜索输入防抖
  useEffect(() => {
    if (debounceRef.current !== null) {
      window.clearTimeout(debounceRef.current);
      debounceRef.current = null;
    }
    if (searchDraft === filters.search) return;
    if (searchDraft === "") {
      setFilters((prev) => (prev.search === "" ? prev : { ...prev, search: "" }));
      return;
    }
    debounceRef.current = window.setTimeout(() => {
      debounceRef.current = null;
      setFilters((prev) => (prev.search === searchDraft ? prev : { ...prev, search: searchDraft }));
    }, 260);
    return () => {
      if (debounceRef.current !== null) {
        window.clearTimeout(debounceRef.current);
        debounceRef.current = null;
      }
    };
  }, [searchDraft, filters.search]);

  const queryParams = useMemo(
    () => ({
      chart: filters.chart,
      period: filters.period,
      market: filters.market,
      platform: filters.platform || undefined,
      theme: filters.theme || undefined,
      language: filters.language || undefined,
      producer: filters.producer || undefined,
      minEpisodes: filters.minEpisodes || undefined,
      maxEpisodes: filters.maxEpisodes || undefined,
      minEpSec: filters.minEpSec || undefined,
      maxEpSec: filters.maxEpSec || undefined,
      search: filters.search.trim() || undefined,
      sortBy: filters.sortBy || undefined,
      sortDir: filters.sortBy ? filters.sortDir : undefined,
    }),
    [filters]
  );

  const loadCharts = useCallback(async () => {
    const seq = ++reqSeqRef.current;
    setLoading(true);
    setError("");
    try {
      const data = await api.get<ChartsResponse>(`${INTEL_API_PREFIX}/charts${qs(queryParams)}`);
      if (seq !== reqSeqRef.current) return;
      setResp(data);
    } catch (err) {
      if (seq !== reqSeqRef.current) return;
      setError(errMsg(err) || "加载剧查查短剧榜单失败");
    } finally {
      if (seq === reqSeqRef.current) setLoading(false);
    }
  }, [queryParams]);

  useEffect(() => {
    loadCharts();
  }, [loadCharts, refreshToken]);

  const selectChartBoard = (board: IntelChartType) => {
    setFilters((prev) => {
      let nextMarket = prev.market;
      if (board === "overseas") {
        nextMarket = "overseas";
      } else if (board === "heat" || board === "native_hot" || board === "free_drama") {
        if (prev.market === "overseas") nextMarket = "all";
      }
      return { ...prev, chart: board, market: nextMarket, sortBy: "" };
    });
    setExpandedId(null);
  };

  const handleSort = (field: Exclude<ChartSortBy, "">) => {
    setFilters((prev) => {
      if (prev.sortBy === field) {
        return { ...prev, sortDir: prev.sortDir === "asc" ? "desc" : "asc" };
      }
      return { ...prev, sortBy: field, sortDir: field === "rank" ? "asc" : "desc" };
    });
  };

  const handleReset = () => {
    setSearchDraft("");
    setFilters({ ...INITIAL_FILTERS, chart: filters.chart, period: filters.period });
    setExpandedId(null);
  };

  const handleExport = async (format: "csv" | "json") => {
    if (exporting) return;
    setExporting(true);
    const exportUrl = `${INTEL_API_PREFIX}/export${qs({
      kind: "drama",
      format,
      ...queryParams,
    })}`;
    const fallback = `huahua-drama-charts-${filters.period}-${todayIso()}.${format}`;
    try {
      toast.info(format === "csv" ? "正在导出短剧榜单 CSV…" : "正在导出短剧榜单 JSON…");
      await downloadFile(exportUrl, fallback);
      toast.success(`导出成功（${fallback}）`);
    } catch (err) {
      toast.error(`导出失败：${errMsg(err)}`);
    } finally {
      setExporting(false);
    }
  };

  const platformOpts = useMemo(
    () => mergeUnique(resp?.filterOptions?.platforms, DEFAULT_DRAMA_PLATFORMS),
    [resp?.filterOptions?.platforms]
  );
  const themeOpts = useMemo(
    () => mergeUnique(resp?.filterOptions?.themes, DEFAULT_DRAMA_THEMES),
    [resp?.filterOptions?.themes]
  );
  const languageOpts = useMemo(
    () => mergeUnique(resp?.filterOptions?.languages, DEFAULT_LANGUAGES),
    [resp?.filterOptions?.languages]
  );

  const tabCountMap = useMemo(() => {
    const m = new Map<string, number>();
    for (const ct of resp?.chartTabs || []) {
      m.set(ct.chart, ct.count);
    }
    return m;
  }, [resp?.chartTabs]);

  const items = resp?.items || [];
  const maxHeat = Math.max(1, ...items.map((x) => Number(x.heatScore || 0)));

  const activeBoardMeta = DRAMA_CHART_BOARDS.find((b) => b.code === filters.chart);

  function renderRankCell(item: DramaIntelItem) {
    const r = item.rank || 0;
    const topCls = r === 1 ? st.rankTop1 : r === 2 ? st.rankTop2 : r === 3 ? st.rankTop3 : "";
    let trendNode = <span className={st.trendFlat}>-</span>;
    if (item.isNew || item.rankDeltaLabel === "新上榜") {
      trendNode = <span className={st.trendNew}>新</span>;
    } else if (item.rankDelta > 0) {
      trendNode = <span className={st.trendUp}>▲{item.rankDelta}</span>;
    } else if (item.rankDelta < 0) {
      trendNode = <span className={st.trendDown}>▼{Math.abs(item.rankDelta)}</span>;
    }
    return (
      <span className={st.rankCell}>
        <span className={clsx(st.rankNum, topCls)}>{r > 0 ? r : "-"}</span>
        {trendNode}
      </span>
    );
  }

  function SortHeader({ field, label }: { field: Exclude<ChartSortBy, "">; label: string }) {
    const active = filters.sortBy === field;
    return (
      <th
        className={clsx("hh-sortable", active && s.sortActive)}
        title={`点击按${label}排序`}
        onClick={() => handleSort(field)}
      >
        <span className={s.sortThInner}>
          {label}
          {active ? (
            filters.sortDir === "asc" ? (
              <ArrowUp size={12} />
            ) : (
              <ArrowDown size={12} />
            )
          ) : (
            <ArrowUpDown size={12} style={{ opacity: 0.45 }} />
          )}
        </span>
      </th>
    );
  }

  const hasFilters = Boolean(
    filters.market !== "all" ||
      filters.platform ||
      filters.theme ||
      filters.language ||
      filters.producer ||
      filters.minEpisodes ||
      filters.maxEpisodes ||
      filters.minEpSec ||
      filters.maxEpSec ||
      filters.search.trim()
  );

  return (
    <div className="hh-col hh-gap-4">
      {/* 剧查查 6 大榜单药丸切换 + 周期切换 */}
      <div className={st.controlBar}>
        <div className={st.boardPills} role="tablist" aria-label="剧查查短剧榜单分类">
          {DRAMA_CHART_BOARDS.map((b) => {
            const active = filters.chart === b.code;
            const cnt = tabCountMap.get(b.code);
            return (
              <button
                key={b.code}
                type="button"
                role="tab"
                aria-selected={active}
                title={b.desc}
                className={clsx(st.boardPill, active && st.boardPillActive)}
                onClick={() => selectChartBoard(b.code)}
              >
                <span>{b.name}</span>
                {cnt !== undefined && <span className={st.boardPillCount}>{cnt}</span>}
              </button>
            );
          })}
          <button
            type="button"
            role="tab"
            aria-selected={filters.chart === "all"}
            className={clsx(st.boardPill, filters.chart === "all" && st.boardPillActive)}
            onClick={() => selectChartBoard("all")}
          >
            <span>全榜单汇总</span>
            {resp?.allTotal !== undefined && <span className={st.boardPillCount}>{resp.allTotal}</span>}
          </button>
        </div>

        <div className={st.controlGroup}>
          <Segmented
            items={PERIOD_OPTIONS.map((p) => ({ value: p.value, label: p.label }))}
            value={filters.period}
            onChange={(v) => setFilters((prev) => ({ ...prev, period: v }))}
          />
          {resp?.startDate && (
            <span className={st.dateRangePill}>
              <CalendarDays />
              {resp.startDate === resp.endDate ? resp.endDate : `${resp.startDate} ~ ${resp.endDate}`}
            </span>
          )}
        </div>
      </div>

      {/* 全维筛选栏 */}
      <Card className={st.filterBox}>
        <div className={st.filterGrid}>
          <div className={s.filterField}>
            <span className={s.filterLabel}>市场</span>
            <Select
              size="sm"
              className={s.filterSelect}
              value={filters.market}
              onChange={(e) => setFilters((prev) => ({ ...prev, market: e.target.value as IntelMarket }))}
              options={MARKET_OPTIONS}
            />
          </div>

          <div className={s.filterField}>
            <span className={s.filterLabel}>平台</span>
            <Select
              size="sm"
              className={s.filterSelect}
              value={filters.platform}
              onChange={(e) => setFilters((prev) => ({ ...prev, platform: e.target.value }))}
              placeholder="全部平台"
              options={platformOpts.map((p) => ({ value: p, label: p }))}
            />
          </div>

          <div className={s.filterField}>
            <span className={s.filterLabel}>题材</span>
            <Select
              size="sm"
              className={s.filterSelect}
              value={filters.theme}
              onChange={(e) => setFilters((prev) => ({ ...prev, theme: e.target.value }))}
              placeholder="全部 22 大题材"
              options={themeOpts.map((t) => ({ value: t, label: t }))}
            />
          </div>

          <div className={s.filterField}>
            <span className={s.filterLabel}>语种</span>
            <Select
              size="sm"
              className={s.filterSelect}
              value={filters.language}
              onChange={(e) => setFilters((prev) => ({ ...prev, language: e.target.value }))}
              placeholder="全部语种"
              options={languageOpts.map((l) => ({ value: l, label: l }))}
            />
          </div>

          <SearchInput
            size="sm"
            value={searchDraft}
            onChange={setSearchDraft}
            placeholder="搜索剧名 / 海外原名 / 承制方 / 出品方…"
          />
        </div>

        {/* 集数范围 + 单集时长范围 + 操作按钮 */}
        <div className={st.rangeRow}>
          <div className={st.rangeGroup}>
            <span className={st.rangeLabel}>集数</span>
            <Input
              size="sm"
              mono
              className={st.rangeInput}
              value={filters.minEpisodes}
              placeholder="最小"
              onChange={(e) =>
                setFilters((prev) => ({ ...prev, minEpisodes: e.target.value.replace(/\D/g, "") }))
              }
            />
            <span className="hh-subtle">~</span>
            <Input
              size="sm"
              mono
              className={st.rangeInput}
              value={filters.maxEpisodes}
              placeholder="最大"
              onChange={(e) =>
                setFilters((prev) => ({ ...prev, maxEpisodes: e.target.value.replace(/\D/g, "") }))
              }
            />
            {EPISODE_PRESET_BUCKETS.map((p) => {
              const active = filters.minEpisodes === p.min && filters.maxEpisodes === p.max;
              return (
                <button
                  key={p.key}
                  type="button"
                  className={clsx(st.presetPill, active && st.presetPillActive)}
                  onClick={() => setFilters((prev) => ({ ...prev, minEpisodes: p.min, maxEpisodes: p.max }))}
                >
                  {p.label}
                </button>
              );
            })}
          </div>

          <div className={st.rangeGroup}>
            <span className={st.rangeLabel}>单集(秒)</span>
            <Input
              size="sm"
              mono
              className={st.rangeInput}
              value={filters.minEpSec}
              placeholder="最小"
              onChange={(e) =>
                setFilters((prev) => ({ ...prev, minEpSec: e.target.value.replace(/\D/g, "") }))
              }
            />
            <span className="hh-subtle">~</span>
            <Input
              size="sm"
              mono
              className={st.rangeInput}
              value={filters.maxEpSec}
              placeholder="最大"
              onChange={(e) =>
                setFilters((prev) => ({ ...prev, maxEpSec: e.target.value.replace(/\D/g, "") }))
              }
            />
            {DURATION_PRESET_BUCKETS.map((p) => {
              const active = filters.minEpSec === p.min && filters.maxEpSec === p.max;
              return (
                <button
                  key={p.key}
                  type="button"
                  className={clsx(st.presetPill, active && st.presetPillActive)}
                  onClick={() => setFilters((prev) => ({ ...prev, minEpSec: p.min, maxEpSec: p.max }))}
                >
                  {p.label}
                </button>
              );
            })}
          </div>

          <div className="hh-row-wrap" style={{ marginLeft: "auto" }}>
            {filters.producer && (
              <Tag
                active
                onRemove={() => setFilters((prev) => ({ ...prev, producer: "" }))}
              >
                承制/出品：{filters.producer}
              </Tag>
            )}
            <Button size="sm" variant="ghost" icon={<RotateCcw />} onClick={handleReset} disabled={!hasFilters}>
              重置
            </Button>
            <Button size="sm" icon={<Upload />} onClick={() => onOpenImport("drama")}>
              导入 JSON/CSV
            </Button>
            <Menu
              trigger={
                <Button size="sm" icon={<Download />} iconRight={<ChevronDown />} loading={exporting}>
                  导出 CSV
                </Button>
              }
              items={[
                {
                  key: "csv",
                  label: "导出当前筛选 CSV 报表",
                  icon: <FileSpreadsheet />,
                  onSelect: () => handleExport("csv"),
                },
                {
                  key: "json",
                  label: "导出当前筛选 JSON 数据",
                  icon: <FileCode2 />,
                  onSelect: () => handleExport("json"),
                },
              ]}
            />
          </div>
        </div>
      </Card>

      {error && <ErrorState error={error} onRetry={loadCharts} />}

      {/* 剧查查短剧榜单主表 */}
      <Panel
        flush
        icon={<Flame />}
        title={activeBoardMeta ? `剧查查 · ${activeBoardMeta.name}` : "剧查查 · 全榜单汇总"}
        subtitle={
          <span className="hh-row hh-gap-1">
            <Badge tone="accent" className="hh-num">
              命中 {resp?.total ?? items.length} 部
            </Badge>
            {activeBoardMeta && <span className="hh-subtle hh-small">{activeBoardMeta.desc}</span>}
          </span>
        }
        actions={
          <div className="hh-row hh-gap-1">
            <span className={s.hint}>点击任意行展开完整详情</span>
            <Button size="sm" variant="ghost" icon={<RefreshCw />} onClick={loadCharts} disabled={loading}>
              刷新
            </Button>
          </div>
        }
      >
        {loading && !resp ? (
          <div style={{ padding: 16 }}>
            <LoadingBlock rows={7} label="正在加载剧查查榜单数据" />
          </div>
        ) : items.length === 0 ? (
          <EmptyState
            cat
            title="当前筛选条件下暂无上榜短剧"
            description="可切换其他剧查查榜单分类、放宽集数/单集时长范围，或点击重置筛选"
            action={
              <div className="hh-row-wrap" style={{ justifyContent: "center" }}>
                <Button variant="primary" onClick={handleReset}>
                  重置筛选条件
                </Button>
                <Button onClick={() => selectChartBoard("all")}>查看全榜单汇总</Button>
              </div>
            }
          />
        ) : (
          <div className={clsx("hh-table-wrap hh-table-wrap--flush", loading && s.tableRefreshing)}>
            <table className="hh-table">
              <thead>
                <tr>
                  <SortHeader field="rank" label="排名/趋势" />
                  <th>短剧名</th>
                  <th>地区 / 语种</th>
                  <th>发布平台</th>
                  <th>商业模式</th>
                  <SortHeader field="episodes" label="总集数" />
                  <SortHeader field="epsec" label="单集时长" />
                  <th>整剧时长</th>
                  <th>题材标签</th>
                  <th>承制方 / 出品方</th>
                  <SortHeader field="heat" label="热力值" />
                  <SortHeader field="growth" label="环比涨幅" />
                  <SortHeader field="runningdays" label="投放天数" />
                </tr>
              </thead>
              <tbody>
                {items.map((item) => {
                  const isExpanded = expandedId === item.id;
                  const g = formatGrowthText(item.growthPct);
                  const platClr = platformColor(item.platform);
                  const heatPct = Math.max(8, Math.min(100, (Number(item.heatScore || 0) / maxHeat) * 100));
                  const safeUrl = sanitizeHttpUrl(item.sourceUrl);
                  return (
                    <Fragment key={item.id}>
                      <tr
                        className={clsx(st.clickableRow, isExpanded && st.expandedRowBg)}
                        onClick={() => setExpandedId((cur) => (cur === item.id ? null : item.id))}
                      >
                        <td>
                          <div className="hh-row hh-gap-1">
                            {isExpanded ? <ChevronDown size={13} className="hh-subtle" /> : <ChevronRight size={13} className="hh-subtle" />}
                            {renderRankCell(item)}
                          </div>
                        </td>

                        <td className={s.titleCell}>
                          <div className={s.dramaTitle} title={item.title}>
                            {item.title}
                          </div>
                          {item.originalTitle && (
                            <div className={s.dramaOrig} title={item.originalTitle}>
                              {item.originalTitle}
                            </div>
                          )}
                          <div className={s.subTags}>
                            {item.productionType && <span className={s.miniTag}>{item.productionType}</span>}
                            {(item.subThemes || []).slice(0, 2).map((sub) => (
                              <span key={sub} className={s.miniTag}>
                                {sub}
                              </span>
                            ))}
                          </div>
                        </td>

                        <td>
                          <div className="hh-row hh-gap-1">
                            <Badge tone={item.market === "overseas" ? "info" : "accent"}>
                              {item.market === "overseas" ? "海外" : "国内"}
                            </Badge>
                            <span className="hh-small">{item.region || "—"}</span>
                          </div>
                          <div className={s.subMeta}>{item.language || "—"}</div>
                        </td>

                        <td>
                          <button
                            type="button"
                            className={s.platformBtn}
                            style={{ "--plat-color": platClr } as CSSProperties}
                            onClick={(e) => {
                              e.stopPropagation();
                              setFilters((prev) => ({
                                ...prev,
                                platform: prev.platform === item.platform ? "" : item.platform,
                              }));
                            }}
                          >
                            <i className={s.dot} style={{ background: platClr }} />
                            <span>{item.platform || "—"}</span>
                          </button>
                        </td>

                        <td>
                          <Badge tone={getBusinessModelTone(item.businessModel)}>
                            {item.businessModel || "—"}
                          </Badge>
                        </td>

                        <td>
                          <div className="hh-mono hh-num hh-strong">{item.episodes} 集</div>
                          {item.paywallEpisode > 0 && (
                            <span className={s.paywallChip}>第{item.paywallEpisode}集付费</span>
                          )}
                        </td>

                        <td>
                          <div className="hh-mono hh-num hh-strong">
                            {formatEpDuration(item.avgEpisodeSec, item.avgEpisodeLabel)}
                          </div>
                          <div className={s.subMeta}>{item.avgEpisodeSec}s</div>
                        </td>

                        <td>
                          <div className="hh-mono hh-num">
                            {formatTotalMinReadable(item.totalDurationMin, item.episodes, item.avgEpisodeSec)}
                          </div>
                          <div className={s.subMeta}>{Number(item.totalDurationMin || 0).toFixed(1)}分</div>
                        </td>

                        <td>
                          <button
                            type="button"
                            className={s.themeBtn}
                            onClick={(e) => {
                              e.stopPropagation();
                              setFilters((prev) => ({
                                ...prev,
                                theme: prev.theme === item.theme ? "" : item.theme,
                              }));
                            }}
                          >
                            {item.theme || "—"}
                          </button>
                        </td>

                        <td>
                          <button
                            type="button"
                            className={st.companyBtn}
                            title={`按承制方「${item.producer}」筛选`}
                            onClick={(e) => {
                              e.stopPropagation();
                              if (item.producer) {
                                setFilters((prev) => ({ ...prev, producer: item.producer }));
                              }
                            }}
                          >
                            {item.producer || "—"}
                          </button>
                          {item.publisher && item.publisher !== item.producer && (
                            <div className={s.subMeta}>出品：{item.publisher}</div>
                          )}
                        </td>

                        <td className={s.heatCell}>
                          <div className={s.heatVal}>
                            <Flame />
                            {formatHeatW(item.heatScore, item.heatDisplay)}
                          </div>
                          <div className={s.heatBar}>
                            <div className={s.heatBarFill} style={{ width: `${heatPct.toFixed(1)}%` }} />
                          </div>
                        </td>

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

                        <td>
                          <div className="hh-mono hh-num hh-strong">{item.runningDays} 天</div>
                          {item.viewsDelta > 0 && (
                            <div className={clsx(s.subMeta, "hh-mono")}>增播 {formatViewsDelta(item.viewsDelta)}</div>
                          )}
                        </td>
                      </tr>

                      {isExpanded && (
                        <tr className={st.expandedRowBg}>
                          <td colSpan={13} style={{ padding: 0 }}>
                            <div className={st.detailBox}>
                              <div className="hh-between" style={{ flexWrap: "wrap" }}>
                                <div className="hh-row-wrap">
                                  <span className="hh-strong" style={{ fontSize: "var(--fs-14)" }}>
                                    {item.title}
                                  </span>
                                  {item.originalTitle && (
                                    <span className="hh-muted hh-small">{item.originalTitle}</span>
                                  )}
                                  {(item.chartTypes || []).map((ct) => (
                                    <Badge key={ct} tone="accent">
                                      {intelChartName(ct)}
                                    </Badge>
                                  ))}
                                </div>
                                <div className="hh-row-wrap">
                                  {item.producer && (
                                    <Button
                                      size="sm"
                                      variant="soft"
                                      onClick={() => setFilters((prev) => ({ ...prev, producer: item.producer }))}
                                    >
                                      看该承制方全部在榜剧
                                    </Button>
                                  )}
                                  {safeUrl && (
                                    <a
                                      href={safeUrl}
                                      target="_blank"
                                      rel="noopener noreferrer"
                                      className="hh-btn hh-btn--sm"
                                    >
                                      <ExternalLink size={13} />
                                      <span>打开数据源</span>
                                    </a>
                                  )}
                                </div>
                              </div>

                              <div className={st.detailGrid}>
                                <div className={st.detailKV}>
                                  <span className={st.detailK}>归属市场 / 地区 / 语种</span>
                                  <span className={st.detailV}>
                                    {item.market === "overseas" ? "海外短剧" : "国内短剧"} · {item.region} · {item.language}
                                  </span>
                                </div>
                                <div className={st.detailKV}>
                                  <span className={st.detailK}>商业模式 / 制作类型</span>
                                  <span className={st.detailV}>
                                    {item.businessModel} · {item.productionType || "—"}
                                  </span>
                                </div>
                                <div className={st.detailKV}>
                                  <span className={st.detailK}>承制方 / 出品方</span>
                                  <span className={st.detailV}>
                                    承制：{item.producer || "—"} / 出品：{item.publisher || "—"}
                                  </span>
                                </div>
                                <div className={st.detailKV}>
                                  <span className={st.detailK}>上线日期 / 快照日期</span>
                                  <span className={clsx(st.detailV, "hh-mono")}>
                                    {item.releaseDate || "—"} / {item.snapshotDate || "—"}
                                  </span>
                                </div>
                                <div className={st.detailKV}>
                                  <span className={st.detailK}>集数与付费卡点</span>
                                  <span className={clsx(st.detailV, "hh-mono")}>
                                    {item.episodes} 集 · {item.paywallEpisode > 0 ? `第 ${item.paywallEpisode} 集付费卡点` : "无付费卡点（免费/原生）"}
                                  </span>
                                </div>
                                <div className={st.detailKV}>
                                  <span className={st.detailK}>单集与整剧总时长</span>
                                  <span className={clsx(st.detailV, "hh-mono")}>
                                    单集 {formatEpDuration(item.avgEpisodeSec, item.avgEpisodeLabel)}（{item.avgEpisodeSec}秒）· 整剧 {formatTotalMinReadable(item.totalDurationMin, item.episodes, item.avgEpisodeSec)}
                                  </span>
                                </div>
                                <div className={st.detailKV}>
                                  <span className={st.detailK}>热力值 / 涨幅 / 增播</span>
                                  <span className={clsx(st.detailV, "hh-mono")}>
                                    {formatHeatW(item.heatScore, item.heatDisplay)} · {g.text} · 增播 {formatViewsDelta(item.viewsDelta)}
                                  </span>
                                </div>
                                <div className={st.detailKV}>
                                  <span className={st.detailK}>子题材与数据来源</span>
                                  <span className={st.detailV}>
                                    {(item.subThemes || []).join(" / ") || item.theme} · 来源：{item.sourceName || "剧查查基准库"}
                                  </span>
                                </div>
                              </div>
                            </div>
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
      </Panel>
    </div>
  );
}
