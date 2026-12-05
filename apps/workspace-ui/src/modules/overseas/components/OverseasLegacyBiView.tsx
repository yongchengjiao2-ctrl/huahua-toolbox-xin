import { useCallback, useEffect, useRef, useState } from "react";
import { ChevronDown, Download, FileCode, FileSpreadsheet, Plus, RefreshCw, RotateCcw, Upload } from "lucide-react";
import { api, downloadFile, errMsg } from "@/core/api";
import { clsx } from "@/core/format";
import { useIsActiveWindow } from "@/core/window";
import { Badge, Button, confirm, ErrorState, hasOpenLayer, IconButton, Menu, Toolbar, toast } from "@/ui";
import {
  API_PREFIX,
  buildFilterQuery,
  countActiveFilters,
  EMPTY_FILTERS,
  numVal,
  removeChip,
  todayIso,
  type Analytics,
  type BucketTab,
  type ChipKey,
  type DramaItem,
  type Filters,
  type SortField,
  type SortState,
} from "../lib";
import { PlatformChart } from "../charts/PlatformChart";
import { ThemeChart } from "../charts/ThemeChart";
import { BucketChart } from "../charts/BucketChart";
import { HeatmapChart } from "../charts/HeatmapChart";
import { FilterBar } from "./FilterBar";
import { KpiCards } from "./KpiCards";
import { InsightsDeck } from "./InsightsDeck";
import { RankingTable } from "./RankingTable";
import { DramaEditDialog } from "./DramaEditDialog";
import { ImportDialog } from "./ImportDialog";
import s from "../overseas.module.css";

interface ItemsResponse {
  items?: DramaItem[];
  total?: number;
}

export function OverseasLegacyBiView() {
  const active = useIsActiveWindow();

  const [filters, setFilters] = useState<Filters>(EMPTY_FILTERS);
  const [searchDraft, setSearchDraft] = useState("");
  const [sort, setSort] = useState<SortState>({ by: "rank", dir: "asc" });
  const [bucketTab, setBucketTab] = useState<BucketTab>("episodes");
  const [reloadTick, setReloadTick] = useState(0);

  const [analytics, setAnalytics] = useState<Analytics | null>(null);
  const [items, setItems] = useState<DramaItem[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(true);
  const [initialized, setInitialized] = useState(false);
  const [error, setError] = useState("");
  const [exporting, setExporting] = useState<"csv" | "html" | null>(null);

  const [editModal, setEditModal] = useState<{ open: boolean; item: DramaItem | null }>({ open: false, item: null });
  const [importOpen, setImportOpen] = useState(false);

  const requestSeqRef = useRef(0);
  const searchTimerRef = useRef<number | null>(null);
  const searchWrapRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    if (searchTimerRef.current !== null) {
      window.clearTimeout(searchTimerRef.current);
      searchTimerRef.current = null;
    }
    if (searchDraft === filters.search) return;
    if (searchDraft === "") {
      setFilters((prev) => (prev.search === "" ? prev : { ...prev, search: "" }));
      return;
    }
    searchTimerRef.current = window.setTimeout(() => {
      searchTimerRef.current = null;
      setFilters((prev) => (prev.search === searchDraft ? prev : { ...prev, search: searchDraft }));
    }, 280);
    return () => {
      if (searchTimerRef.current !== null) {
        window.clearTimeout(searchTimerRef.current);
        searchTimerRef.current = null;
      }
    };
  }, [searchDraft, filters.search]);

  const commitSearchNow = useCallback((val: string) => {
    if (searchTimerRef.current !== null) {
      window.clearTimeout(searchTimerRef.current);
      searchTimerRef.current = null;
    }
    setFilters((prev) => (prev.search === val ? prev : { ...prev, search: val }));
  }, []);

  useEffect(() => {
    const seq = ++requestSeqRef.current;
    setLoading(true);
    setError("");

    const analyticsUrl = `${API_PREFIX}/analytics${buildFilterQuery(filters)}`;
    const itemsUrl = `${API_PREFIX}/items${buildFilterQuery(filters, sort)}`;

    Promise.all([api.get<Analytics>(analyticsUrl), api.get<ItemsResponse>(itemsUrl)])
      .then(([analyticsRes, itemsRes]) => {
        if (seq !== requestSeqRef.current) return;
        const list = Array.isArray(itemsRes?.items) ? itemsRes.items : [];
        setAnalytics(analyticsRes || {});
        setItems(list);
        setTotal(numVal(itemsRes?.total, list.length));
        setInitialized(true);
        setLoading(false);
        setError("");
      })
      .catch((err) => {
        if (seq !== requestSeqRef.current) return;
        setLoading(false);
        setError(errMsg(err) || "加载四维热力 BI 数据失败");
      });
  }, [filters, sort, reloadTick]);

  useEffect(() => {
    if (!active) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (hasOpenLayer()) return;
      const target = e.target as HTMLElement | null;
      const tag = target?.tagName || "";
      const inInput = tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || Boolean(target?.isContentEditable);

      if (e.key === "Escape") {
        if (target && searchWrapRef.current?.contains(target)) {
          if (searchDraft) {
            setSearchDraft("");
            commitSearchNow("");
          } else {
            target.blur();
          }
        }
        return;
      }

      if (e.key === "/" && !inInput && !e.ctrlKey && !e.metaKey && !e.altKey) {
        e.preventDefault();
        const inp = searchWrapRef.current?.querySelector("input");
        inp?.focus();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [active, searchDraft, commitSearchNow]);

  const reload = useCallback(() => setReloadTick((n) => n + 1), []);

  const updateFilters = useCallback((patch: Partial<Filters>) => {
    setFilters((prev) => ({ ...prev, ...patch }));
  }, []);

  const togglePlatform = useCallback((platform: string) => {
    if (!platform) return;
    setFilters((prev) => ({ ...prev, platform: prev.platform === platform ? "" : platform }));
  }, []);

  const toggleTheme = useCallback((theme: string) => {
    if (!theme) return;
    setFilters((prev) => ({ ...prev, theme: prev.theme === theme ? "" : theme }));
  }, []);

  const toggleMatrixCell = useCallback((platform: string, theme: string) => {
    if (!platform || !theme) return;
    setFilters((prev) =>
      prev.platform === platform && prev.theme === theme
        ? { ...prev, platform: "", theme: "" }
        : { ...prev, platform, theme }
    );
  }, []);

  const toggleBucket = useCallback((kind: "episodes" | "duration", min: string, max: string) => {
    setFilters((prev) => {
      if (kind === "episodes") {
        const same = prev.minEpisodes === min && prev.maxEpisodes === max;
        return { ...prev, minEpisodes: same ? "" : min, maxEpisodes: same ? "" : max };
      }
      const same = prev.minEpSec === min && prev.maxEpSec === max;
      return { ...prev, minEpSec: same ? "" : min, maxEpSec: same ? "" : max };
    });
  }, []);

  const handleRemoveChip = useCallback((key: ChipKey) => {
    if (key === "search") {
      setSearchDraft("");
    }
    setFilters((prev) => removeChip(prev, key));
  }, []);

  const handleClearAllFilters = useCallback(() => {
    setSearchDraft("");
    setFilters(EMPTY_FILTERS);
  }, []);

  const handleSort = useCallback((field: SortField) => {
    setSort((prev) =>
      prev.by === field
        ? { by: field, dir: prev.dir === "asc" ? "desc" : "asc" }
        : { by: field, dir: field === "rank" ? "asc" : "desc" }
    );
  }, []);

  const handleDelete = useCallback(
    async (item: DramaItem) => {
      const ok = await confirm({
        title: "删除上榜剧目",
        message: `确定要从海外榜单中删除剧目「${item.title || ""}」（${item.platform || "—"} · #${numVal(item.rank, 0)}）吗？\n删除后四维图表与统计指标将立即重新计算。`,
        confirmText: "确认删除",
        danger: true,
      });
      if (!ok) return;
      try {
        await api.del(`${API_PREFIX}/items?id=${encodeURIComponent(String(item.id))}`);
        toast.success(`已删除上榜剧目「${item.title || ""}」`);
        reload();
      } catch (err) {
        toast.error(errMsg(err));
      }
    },
    [reload]
  );

  const handleResetDemo = useCallback(async () => {
    const ok = await confirm({
      title: "重置默认精选样本",
      message: "此操作将恢复系统内置的精选海外短剧榜单演示数据集，并清空当前的自定义新增/修改记录。是否继续？",
      confirmText: "确认重置样本",
      danger: true,
    });
    if (!ok) return;
    try {
      await api.post(`${API_PREFIX}/reset-demo`, {});
      toast.success("已重置默认精选海外短剧榜单数据集");
      setSearchDraft("");
      setFilters(EMPTY_FILTERS);
      reload();
    } catch (err) {
      toast.error(errMsg(err));
    }
  }, [reload]);

  const handleExport = useCallback(
    async (fmt: "csv" | "html") => {
      if (exporting) return;
      setExporting(fmt);
      const url = `${API_PREFIX}/export${buildFilterQuery(filters, undefined, { format: fmt })}`;
      const fallbackName = `overseas-drama-ranking-${todayIso()}.${fmt}`;
      try {
        toast.info(fmt === "html" ? "正在生成海外剧榜单 HTML 分析报告…" : "正在导出海外剧榜单 CSV…");
        await downloadFile(url, fallbackName);
        toast.success(fmt === "html" ? `已导出 HTML 分析报告（${fallbackName}）` : `已导出 CSV 表格（${fallbackName}）`);
      } catch (err) {
        toast.error(`导出失败：${errMsg(err)}`);
      } finally {
        setExporting(null);
      }
    },
    [exporting, filters]
  );

  const activeFilterCount = countActiveFilters(filters);
  const summary = analytics?.summary;

  return (
    <div className="hh-col hh-gap-4">
      <Toolbar>
        <div className={s.headerMeta}>
          {loading ? (
            <Badge tone="warning" dot>
              四维计算中
            </Badge>
          ) : error ? (
            <Badge tone="danger" dot>
              同步异常
            </Badge>
          ) : (
            <Badge tone="success" dot>
              四维 BI 就绪
            </Badge>
          )}
          {initialized && summary && (
            <>
              <span className="hh-small hh-muted">
                命中 <strong className="hh-num">{numVal(summary.totalShows, 0)}</strong> 部
              </span>
              <span className="hh-subtle">·</span>
              <span className="hh-small hh-muted">
                <strong className="hh-num">{numVal(summary.platformCount, 0)}</strong> 平台
              </span>
              <span className="hh-subtle">·</span>
              <span className="hh-small hh-muted">
                <strong className="hh-num">{numVal(summary.themeCount, 0)}</strong> 题材
              </span>
              {activeFilterCount > 0 && (
                <span className={clsx("hh-small", s.headerHighlight)}>· 已激活 {activeFilterCount} 项联动筛选</span>
              )}
            </>
          )}
        </div>

        <Toolbar.Spacer />

        <div className="hh-row-wrap">
          <IconButton label="刷新四维 BI" onClick={reload} disabled={loading}>
            <RefreshCw />
          </IconButton>
          <Button size="sm" variant="ghost" icon={<RotateCcw />} onClick={handleResetDemo}>
            重置样本
          </Button>
          <Menu
            trigger={
              <Button size="sm" icon={<Download />} iconRight={<ChevronDown />} loading={exporting !== null}>
                导出报告
              </Button>
            }
            items={[
              {
                key: "csv",
                label: "导出 CSV 数据表",
                icon: <FileSpreadsheet />,
                onSelect: () => handleExport("csv"),
              },
              {
                key: "html",
                label: "导出 HTML 分析报告",
                icon: <FileCode />,
                onSelect: () => handleExport("html"),
              },
            ]}
          />
          <Button size="sm" icon={<Upload />} onClick={() => setImportOpen(true)}>
            批量导入
          </Button>
          <Button size="sm" variant="primary" icon={<Plus />} onClick={() => setEditModal({ open: true, item: null })}>
            录入上榜剧
          </Button>
        </div>
      </Toolbar>

      <FilterBar
        filters={filters}
        searchDraft={searchDraft}
        onSearchDraftChange={setSearchDraft}
        onSearchCommit={commitSearchNow}
        filterOptions={analytics?.filterOptions}
        onFilterChange={updateFilters}
        onRemoveChip={handleRemoveChip}
        onClearAll={handleClearAllFilters}
        searchWrapRef={searchWrapRef}
      />

      {error && <ErrorState error={error} onRetry={reload} />}

      <KpiCards
        summary={summary}
        initialized={initialized}
        loading={loading}
        onFilterPlatform={togglePlatform}
        onFilterTheme={toggleTheme}
      />

      <section className={s.chartsGrid} aria-label="四维可视化分析矩阵">
        <PlatformChart
          data={analytics?.byPlatform || []}
          active={filters.platform}
          onToggle={togglePlatform}
          onClear={() => handleRemoveChip("platform")}
        />
        <ThemeChart
          data={analytics?.byTheme || []}
          active={filters.theme}
          onToggle={toggleTheme}
          onClear={() => handleRemoveChip("theme")}
        />
        <BucketChart
          analytics={analytics}
          tab={bucketTab}
          onTabChange={setBucketTab}
          filters={filters}
          onToggleBucket={toggleBucket}
        />
        <HeatmapChart
          matrix={analytics?.platformThemeMatrix}
          activePlatform={filters.platform}
          activeTheme={filters.theme}
          onToggleCell={toggleMatrixCell}
        />
      </section>

      <InsightsDeck insights={analytics?.insights || []} initialized={initialized} loading={loading} />

      <RankingTable
        items={items}
        total={total}
        loading={loading}
        initialized={initialized}
        hasActiveFilters={activeFilterCount > 0}
        sort={sort}
        onSort={handleSort}
        onFilterPlatform={togglePlatform}
        onFilterTheme={toggleTheme}
        onEdit={(item) => setEditModal({ open: true, item })}
        onDelete={handleDelete}
        onAdd={() => setEditModal({ open: true, item: null })}
        onImport={() => setImportOpen(true)}
        onClearFilters={handleClearAllFilters}
      />

      <DramaEditDialog
        open={editModal.open}
        item={editModal.item}
        filterOptions={analytics?.filterOptions}
        onClose={() => setEditModal({ open: false, item: null })}
        onSaved={reload}
      />

      <ImportDialog open={importOpen} onClose={() => setImportOpen(false)} onImported={reload} />
    </div>
  );
}
