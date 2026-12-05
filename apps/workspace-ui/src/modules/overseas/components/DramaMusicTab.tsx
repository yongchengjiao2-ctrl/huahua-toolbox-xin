import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  CalendarDays,
  ChevronDown,
  Copy,
  Download,
  ExternalLink,
  FileCode2,
  FileSpreadsheet,
  Flame,
  Music,
  RefreshCw,
  RotateCcw,
  ShieldCheck,
  Sparkles,
  Upload,
} from "lucide-react";
import { api, downloadFile, errMsg, qs } from "@/core/api";
import { clsx } from "@/core/format";
import {
  Badge,
  Button,
  Card,
  Checkbox,
  EmptyState,
  ErrorState,
  LoadingBlock,
  Menu,
  Panel,
  SearchInput,
  Segmented,
  Select,
  toast,
} from "@/ui";
import { todayIso } from "../lib";
import {
  DEFAULT_MUSIC_PLATFORMS,
  INTEL_API_PREFIX,
  MUSIC_MARKET_OPTIONS,
  MUSIC_MOOD_OPTIONS,
  PERIOD_OPTIONS,
  copyTextToClipboard,
  formatEpDuration,
  formatGrowthText,
  formatHeatW,
  getMoodMeta,
  mergeUnique,
  sanitizeHttpUrl,
  type ChartDrillPreset,
  type IntelMarket,
  type IntelMoodCategory,
  type IntelPeriod,
  type MusicIntelItem,
  type MusicResponse,
} from "../intelLib";
import s from "../overseas.module.css";
import st from "../intel.module.css";

interface Props {
  refreshToken: number;
  onOpenImport: (kind: "drama" | "music") => void;
  onDrillDrama: (preset: ChartDrillPreset) => void;
}

type MusicSortBy = "" | "rank" | "heat" | "growth" | "bpm" | "duration";

export function DramaMusicTab({ refreshToken, onOpenImport, onDrillDrama }: Props) {
  const [market, setMarket] = useState<IntelMarket>("all");
  const [period, setPeriod] = useState<IntelPeriod>("daily");
  const [mood, setMood] = useState<IntelMoodCategory>("");
  const [commercialOnly, setCommercialOnly] = useState(false);
  const [platform, setPlatform] = useState("");
  const [searchDraft, setSearchDraft] = useState("");
  const [search, setSearch] = useState("");
  const [sortBy, setSortBy] = useState<MusicSortBy>("");
  const [sortDir, setSortDir] = useState<"asc" | "desc">("desc");

  const [resp, setResp] = useState<MusicResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [exporting, setExporting] = useState(false);

  const reqSeqRef = useRef(0);
  const timerRef = useRef<number | null>(null);

  useEffect(() => {
    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current);
      timerRef.current = null;
    }
    if (searchDraft === search) return;
    if (searchDraft === "") {
      setSearch("");
      return;
    }
    timerRef.current = window.setTimeout(() => {
      timerRef.current = null;
      setSearch(searchDraft);
    }, 260);
    return () => {
      if (timerRef.current !== null) {
        window.clearTimeout(timerRef.current);
        timerRef.current = null;
      }
    };
  }, [searchDraft, search]);

  const queryParams = useMemo(
    () => ({
      period,
      market,
      mood: mood || undefined,
      platform: platform || undefined,
      commercialOnly: commercialOnly ? "true" : undefined,
      search: search.trim() || undefined,
      sortBy: sortBy || undefined,
      sortDir: sortBy ? sortDir : undefined,
    }),
    [period, market, mood, platform, commercialOnly, search, sortBy, sortDir]
  );

  const loadMusic = useCallback(async () => {
    const seq = ++reqSeqRef.current;
    setLoading(true);
    setError("");
    try {
      const data = await api.get<MusicResponse>(`${INTEL_API_PREFIX}/music${qs(queryParams)}`);
      if (seq !== reqSeqRef.current) return;
      setResp(data);
    } catch (err) {
      if (seq !== reqSeqRef.current) return;
      setError(errMsg(err) || "加载国内外爆款短剧音乐榜失败");
    } finally {
      if (seq === reqSeqRef.current) setLoading(false);
    }
  }, [queryParams]);

  useEffect(() => {
    loadMusic();
  }, [loadMusic, refreshToken]);

  const handleSort = (field: Exclude<MusicSortBy, "">) => {
    if (sortBy === field) {
      setSortDir((d) => (d === "asc" ? "desc" : "asc"));
    } else {
      setSortBy(field);
      setSortDir(field === "rank" ? "asc" : "desc");
    }
  };

  const handleReset = () => {
    setMarket("all");
    setMood("");
    setCommercialOnly(false);
    setPlatform("");
    setSearchDraft("");
    setSearch("");
    setSortBy("");
    setSortDir("desc");
  };

  const handleCopyTrack = async (m: MusicIntelItem) => {
    const copyStr = [
      `曲名：${m.title} - ${m.artist || "未知歌手"}`,
      `情绪卡点：${m.moodLabel || getMoodMeta(m.moodCategory).label}`,
      `卡点建议：${m.dropHookHint || "高潮副歌切入转场"}`,
      `节拍/时长：${m.bpm} BPM · ${formatEpDuration(m.durationSec)}`,
      `适用桥段：${(m.plotScenes || []).join(" / ") || "短剧通用"}`,
      `版权状态：${m.commercialSafe ? "商用免版权 (CML 合规)" : "需确认版权授权"}`,
      `来源榜单：${m.sourcePlatform || "短剧音乐榜"}`,
    ].join("\n");
    const ok = await copyTextToClipboard(copyStr);
    if (ok) {
      toast.success(`已复制「${m.title}」曲名与剪辑卡点建议`);
    } else {
      toast.error("复制到剪贴板失败，请手动复制");
    }
  };

  const handleExport = async (format: "csv" | "json") => {
    if (exporting) return;
    setExporting(true);
    const url = `${INTEL_API_PREFIX}/export${qs({
      kind: "music",
      format,
      ...queryParams,
    })}`;
    const fallback = `huahua-drama-music-${period}-${todayIso()}.${format}`;
    try {
      toast.info(format === "csv" ? "正在导出爆款短剧配乐 CSV…" : "正在导出爆款短剧配乐 JSON…");
      await downloadFile(url, fallback);
      toast.success(`配乐导出成功（${fallback}）`);
    } catch (err) {
      toast.error(`导出失败：${errMsg(err)}`);
    } finally {
      setExporting(false);
    }
  };

  const platformOpts = useMemo(
    () => mergeUnique(resp?.filterOptions?.platforms, DEFAULT_MUSIC_PLATFORMS),
    [resp?.filterOptions?.platforms]
  );

  const items = resp?.items || [];
  const moodStats = resp?.moodStats || [];

  const hasFilters = Boolean(market !== "all" || mood || commercialOnly || platform || search.trim());

  function SortHeader({ field, label }: { field: Exclude<MusicSortBy, "">; label: string }) {
    const active = sortBy === field;
    return (
      <th
        className={clsx("hh-sortable", active && s.sortActive)}
        title={`点击按${label}排序`}
        onClick={() => handleSort(field)}
      >
        <span className={s.sortThInner}>
          {label}
          {active ? (
            sortDir === "asc" ? (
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

  function renderRankCell(m: MusicIntelItem) {
    const r = m.rank || 0;
    const topCls = r === 1 ? st.rankTop1 : r === 2 ? st.rankTop2 : r === 3 ? st.rankTop3 : "";
    let trendNode = <span className={st.trendFlat}>-</span>;
    if (m.isNew || m.rankDeltaLabel === "新上榜") {
      trendNode = <span className={st.trendNew}>新</span>;
    } else if (m.rankDelta > 0) {
      trendNode = <span className={st.trendUp}>▲{m.rankDelta}</span>;
    } else if (m.rankDelta < 0) {
      trendNode = <span className={st.trendDown}>▼{Math.abs(m.rankDelta)}</span>;
    }
    return (
      <span className={st.rankCell}>
        <span className={clsx(st.rankNum, topCls)}>{r > 0 ? r : "-"}</span>
        {trendNode}
      </span>
    );
  }

  return (
    <div className="hh-col hh-gap-4">
      {/* 顶部市场与周期切换 */}
      <div className={st.controlBar}>
        <div className={st.controlGroup}>
          <Segmented items={MUSIC_MARKET_OPTIONS} value={market} onChange={setMarket} />
          <Segmented
            items={PERIOD_OPTIONS.map((p) => ({ value: p.value, label: p.label }))}
            value={period}
            onChange={setPeriod}
          />
        </div>

        <div className={st.controlGroup}>
          {resp?.startDate && (
            <span className={st.dateRangePill}>
              <CalendarDays />
              {resp.startDate === resp.endDate ? resp.endDate : `${resp.startDate} ~ ${resp.endDate}`}
            </span>
          )}
          <Button size="sm" icon={<Upload />} onClick={() => onOpenImport("music")}>
            导入配乐
          </Button>
          <Menu
            trigger={
              <Button size="sm" icon={<Download />} iconRight={<ChevronDown />} loading={exporting}>
                导出配乐 CSV
              </Button>
            }
            items={[
              {
                key: "csv",
                label: "导出当前筛选配乐 CSV",
                icon: <FileSpreadsheet />,
                onSelect: () => handleExport("csv"),
              },
              {
                key: "json",
                label: "导出当前筛选配乐 JSON",
                icon: <FileCode2 />,
                onSelect: () => handleExport("json"),
              },
            ]}
          />
        </div>
      </div>

      {/* 4 大情绪卡点分类总览卡片 */}
      {moodStats.length > 0 && (
        <section className={st.moodCardGrid} aria-label="短剧情绪卡点分类概览">
          {moodStats.map((ms) => {
            const meta = getMoodMeta(ms.moodCategory, ms.moodLabel);
            const active = mood === ms.moodCategory;
            const g = formatGrowthText(ms.avgGrowthPct);
            return (
              <button
                key={ms.moodCategory}
                type="button"
                className={clsx(st.moodCard, active && st.moodCardActive)}
                onClick={() => setMood((cur) => (cur === ms.moodCategory ? "" : (ms.moodCategory as IntelMoodCategory)))}
              >
                <div className="hh-between" style={{ width: "100%" }}>
                  <Badge tone={meta.tone}>{ms.moodLabel || meta.label}</Badge>
                  <span className="hh-mono hh-num hh-strong">{ms.totalCount} 首</span>
                </div>
                <div className="hh-row-wrap hh-xs hh-muted">
                  <span>国内 {ms.domesticCount} 首</span>
                  <span>·</span>
                  <span>海外 {ms.overseasCount} 首</span>
                  <span>·</span>
                  <span className="hh-success">CML免版权 {ms.commercialSafeCount}</span>
                </div>
                <div className="hh-between hh-xs" style={{ width: "100%", marginTop: 2 }}>
                  <span className="hh-mono">均热 {formatHeatW(ms.avgHeat)}</span>
                  <span className={clsx(g.dir === "up" ? st.growthUp : g.dir === "down" ? st.growthDown : st.growthFlat)}>
                    均增 {g.text}
                  </span>
                </div>
              </button>
            );
          })}
        </section>
      )}

      {/* 情绪药丸 + 商用免版权 + 来源平台 + 关键词 */}
      <Card className={st.filterBox}>
        <div className={st.boardPills} role="tablist" aria-label="情绪卡点筛选">
          {MUSIC_MOOD_OPTIONS.map((opt) => {
            const active = mood === opt.code;
            return (
              <button
                key={opt.code || "all"}
                type="button"
                role="tab"
                aria-selected={active}
                title={opt.desc}
                className={clsx(st.boardPill, active && st.boardPillActive)}
                onClick={() => setMood(opt.code)}
              >
                <span>{opt.label}</span>
              </button>
            );
          })}
        </div>

        <div className="hh-row-wrap" style={{ justifyContent: "space-between", paddingTop: 4 }}>
          <div className="hh-row-wrap" style={{ flex: "1 1 auto" }}>
            <div className={s.filterField} style={{ minWidth: 185 }}>
              <span className={s.filterLabel}>来源榜单</span>
              <Select
                size="sm"
                className={s.filterSelect}
                value={platform}
                onChange={(e) => setPlatform(e.target.value)}
                placeholder="全部音乐平台"
                options={platformOpts.map((p) => ({ value: p, label: p }))}
              />
            </div>

            <SearchInput
              size="sm"
              value={searchDraft}
              onChange={setSearchDraft}
              placeholder="搜索曲名 / 歌手 / 适配剧情 / 关联短剧…"
              style={{ minWidth: 240, flex: "1 1 240px", maxWidth: 380 }}
            />

            <Checkbox
              checked={commercialOnly}
              onChange={setCommercialOnly}
              label={
                <span className="hh-row hh-gap-1">
                  <ShieldCheck size={14} className="hh-success" />
                  仅看商用免版权 (CML)
                </span>
              }
            />
          </div>

          <div className="hh-row hh-gap-1">
            <Button size="sm" variant="ghost" icon={<RotateCcw />} onClick={handleReset} disabled={!hasFilters}>
              重置
            </Button>
            <Button size="sm" variant="ghost" icon={<RefreshCw />} onClick={loadMusic} disabled={loading}>
              刷新
            </Button>
          </div>
        </div>
      </Card>

      {error && <ErrorState error={error} onRetry={loadMusic} />}

      {/* 爆款音乐榜单表 */}
      <Panel
        flush
        icon={<Music />}
        title="国内外爆款短剧音乐榜"
        subtitle={
          <Badge tone="accent" className="hh-num">
            命中 {resp?.total ?? items.length} 首（共 {resp?.allTotal ?? items.length} 首）
          </Badge>
        }
        actions={<span className={s.hint}>点击关联短剧可直达对应剧目榜单 · 一键复制卡点建议</span>}
      >
        {loading && !resp ? (
          <div style={{ padding: 16 }}>
            <LoadingBlock rows={6} label="正在加载国内外爆款短剧音乐" />
          </div>
        ) : items.length === 0 ? (
          <EmptyState
            cat
            title="当前筛选条件下暂无爆款短剧音乐"
            description="可取消「仅看商用免版权」或切换其他情绪分类与市场"
            action={
              <Button variant="primary" onClick={handleReset}>
                重置音乐筛选
              </Button>
            }
          />
        ) : (
          <div className={clsx("hh-table-wrap hh-table-wrap--flush", loading && s.tableRefreshing)}>
            <table className="hh-table">
              <thead>
                <tr>
                  <SortHeader field="rank" label="排名/趋势" />
                  <th>曲名 / 歌手</th>
                  <th>地区 / 来源榜单</th>
                  <th>情绪卡点分类</th>
                  <th>适配剧情桥段</th>
                  <th>卡点秒数提示</th>
                  <SortHeader field="bpm" label="BPM & 时长" />
                  <th>商用版权</th>
                  <SortHeader field="heat" label="热力与增速" />
                  <th>关联爆款短剧</th>
                  <th>操作</th>
                </tr>
              </thead>
              <tbody>
                {items.map((m) => {
                  const moodMeta = getMoodMeta(m.moodCategory, m.moodLabel);
                  const g = formatGrowthText(m.growthPct);
                  const safePreview = sanitizeHttpUrl(m.previewUrl);
                  return (
                    <tr key={m.id}>
                      <td>{renderRankCell(m)}</td>

                      <td style={{ minWidth: 168 }}>
                        <div className={s.dramaTitle}>{m.title}</div>
                        <div className={s.subMeta}>
                          {m.artist || "—"} {m.language ? `· ${m.language}` : ""}
                        </div>
                      </td>

                      <td>
                        <div className="hh-row hh-gap-1">
                          <Badge tone={m.market === "overseas" ? "info" : "accent"}>
                            {m.market === "overseas" ? "海外" : "国内"}
                          </Badge>
                          <span className="hh-small hh-strong">{m.sourcePlatform || "—"}</span>
                        </div>
                        {m.sourceName && <div className={s.subMeta}>{m.sourceName}</div>}
                      </td>

                      <td>
                        <Badge tone={moodMeta.tone}>{m.moodLabel || moodMeta.label}</Badge>
                      </td>

                      <td style={{ minWidth: 150, maxWidth: 220 }}>
                        <div className={st.sceneChips}>
                          {(m.plotScenes || []).length > 0 ? (
                            m.plotScenes.map((sc) => (
                              <span key={sc} className={st.sceneChip}>
                                {sc}
                              </span>
                            ))
                          ) : (
                            <span className="hh-subtle">—</span>
                          )}
                        </div>
                      </td>

                      <td style={{ minWidth: 185, maxWidth: 240 }}>
                        {m.dropHookHint ? (
                          <span className={st.dropHintBox}>
                            <Sparkles size={12} />
                            <span>{m.dropHookHint}</span>
                          </span>
                        ) : (
                          <span className="hh-subtle">—</span>
                        )}
                      </td>

                      <td>
                        <div className="hh-mono hh-num hh-strong">{m.bpm > 0 ? `${m.bpm} BPM` : "—"}</div>
                        <div className={clsx(s.subMeta, "hh-mono")}>{formatEpDuration(m.durationSec)}</div>
                      </td>

                      <td>
                        {m.commercialSafe ? (
                          <Badge tone="success" icon={<ShieldCheck size={12} />}>
                            商用免版权 (CML)
                          </Badge>
                        ) : (
                          <Badge tone="neutral">需版权授权</Badge>
                        )}
                      </td>

                      <td>
                        <div className={s.heatVal}>
                          <Flame />
                          {formatHeatW(m.heatScore, m.heatDisplay)}
                        </div>
                        <div
                          className={clsx(
                            "hh-xs",
                            g.dir === "up" ? st.growthUp : g.dir === "down" ? st.growthDown : st.growthFlat
                          )}
                        >
                          {g.text}
                        </div>
                      </td>

                      <td style={{ minWidth: 150, maxWidth: 220 }}>
                        <div className={st.sceneChips}>
                          {(m.linkedDramas || []).length > 0 ? (
                            m.linkedDramas.map((drama) => (
                              <button
                                key={drama}
                                type="button"
                                className={st.linkedDramaBtn}
                                title={`前往短剧榜单查看「${drama}」`}
                                onClick={() => onDrillDrama({ chart: "all", period, search: drama })}
                              >
                                {drama}
                              </button>
                            ))
                          ) : (
                            <span className="hh-subtle">—</span>
                          )}
                        </div>
                      </td>

                      <td>
                        <div className={s.rowActions}>
                          <Button
                            size="sm"
                            variant="soft"
                            icon={<Copy />}
                            title="复制曲名与剪辑卡点建议"
                            onClick={() => handleCopyTrack(m)}
                          >
                            复制卡点
                          </Button>
                          {safePreview && (
                            <a
                              href={safePreview}
                              target="_blank"
                              rel="noopener noreferrer"
                              className="hh-btn hh-btn--sm hh-btn--ghost"
                              title="安全外链试听（新窗口打开）"
                            >
                              <ExternalLink size={13} />
                              <span>试听</span>
                            </a>
                          )}
                        </div>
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
