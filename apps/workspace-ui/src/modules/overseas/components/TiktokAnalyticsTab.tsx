import { useCallback, useEffect, useMemo, useState } from "react";
import { Clock, Download, Film, Flame, Globe, Layers, RefreshCw, Sparkles, Target, TrendingUp, X } from "lucide-react";
import { api, qs, saveBlob } from "@/core/api";
import { clsx } from "@/core/format";
import { Button, LoadingBlock, Panel, Segmented, toast } from "@/ui";
import { API_PREFIX, todayIso, type DramaItem } from "../lib";
import { INTEL_API_PREFIX, PERIOD_OPTIONS, type ChartsResponse, type DramaIntelItem, type IntelPeriod } from "../intelLib";
import {
  TIKTOK_REGIONS,
  buildTiktokOverseasList,
  resolveOverseasDramaUrl,
  type TiktokHotDrama,
  type TiktokRegion,
} from "../tiktokHotData";
import { DramaDetailSheet, type DramaDetailInput } from "./DramaDetailSheet";
import s from "../overseas.module.css";
import st from "../intel.module.css";
import a from "./TiktokAnalyticsTab.module.css";

interface Props {
  refreshToken: number;
  onDrillRegionOrTheme?: (query: string) => void;
}

type Region = Exclude<TiktokRegion, "全部">;

const REGION_COLOR: Record<Region, string> = {
  北美: "#fa9a1f",
  东南亚: "#2aa876",
  欧洲: "#4e80c2",
  拉美: "#e56a45",
  日韩: "#8367d8",
};

/** 同一类题材的不同叫法合并成一个赛道，避免「狼人 / 狼人吸血鬼 / 狼人契约」各占一行 */
const THEME_GROUPS: Array<{ name: string; words: string[] }> = [
  { name: "狼人 / 吸血鬼", words: ["狼人", "吸血鬼", "alpha"] },
  { name: "复仇爽剧", words: ["复仇", "打脸"] },
  { name: "霸总豪门", words: ["霸总", "豪门", "总裁", "闪婚"] },
  { name: "真假千金", words: ["千金"] },
  { name: "虐恋追妻", words: ["虐恋", "追妻", "离婚"] },
  { name: "家庭伦理", words: ["家庭", "伦理", "萌宝"] },
];

function themeGroup(theme: string): string {
  const t = (theme || "").toLowerCase();
  for (const g of THEME_GROUPS) if (g.words.some((w) => t.includes(w))) return g.name;
  return theme || "其他题材";
}

const fmtViews = (m: number) => (m >= 100 ? `${(m / 100).toFixed(1)}亿` : `${m.toFixed(1)}M`);
const fmtGrowth = (v: number) => `${v >= 0 ? "+" : ""}${v.toFixed(1)}%`;

interface Agg {
  key: string;
  count: number;
  viewsM: number;
  avgEng: number;
  avgGrowth: number;
  top?: TiktokHotDrama;
}

function aggregate<T extends string>(list: TiktokHotDrama[], keyOf: (d: TiktokHotDrama) => T): Agg[] {
  const map = new Map<string, TiktokHotDrama[]>();
  for (const d of list) {
    const k = keyOf(d);
    map.set(k, [...(map.get(k) || []), d]);
  }
  return Array.from(map.entries())
    .map(([key, ds]) => ({
      key,
      count: ds.length,
      viewsM: ds.reduce((x, d) => x + d.tiktokViewsM, 0),
      avgEng: ds.reduce((x, d) => x + d.engagementRate, 0) / ds.length,
      avgGrowth: ds.reduce((x, d) => x + d.growthPct, 0) / ds.length,
      top: [...ds].sort((p, q) => q.tiktokViewsM - p.tiktokViewsM)[0],
    }))
    .sort((p, q) => q.viewsM - p.viewsM);
}

const EP_BUCKETS = [
  { label: "65 集以内", min: 0, max: 65 },
  { label: "66–78 集", min: 66, max: 78 },
  { label: "79–90 集", min: 79, max: 90 },
  { label: "91 集以上", min: 91, max: 9999 },
];
const DUR_BUCKETS = [
  { label: "75 秒以内", min: 0, max: 75 },
  { label: "76–85 秒", min: 76, max: 85 },
  { label: "86–95 秒", min: 86, max: 95 },
  { label: "96 秒以上", min: 96, max: 9999 },
];

export function TiktokAnalyticsTab({ refreshToken }: Props) {
  const [period, setPeriod] = useState<IntelPeriod>("daily");
  const [region, setRegion] = useState<TiktokRegion>("全部");
  const [theme, setTheme] = useState<string>("");
  const [intelItems, setIntelItems] = useState<DramaIntelItem[]>([]);
  const [biItems, setBiItems] = useState<DramaItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [detail, setDetail] = useState<DramaDetailInput | null>(null);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const [intelRes, biRes] = await Promise.allSettled([
        api.get<ChartsResponse>(`${INTEL_API_PREFIX}/charts${qs({ chart: "overseas", market: "overseas", period, limit: 100 })}`, {
          skipLicensePrompt: true,
        }),
        api.get<{ items?: DramaItem[] }>(`${API_PREFIX}/items${qs({ sortBy: "heatScore", sortDir: "desc" })}`, { skipLicensePrompt: true }),
      ]);
      if (intelRes.status === "fulfilled" && Array.isArray(intelRes.value?.items)) setIntelItems(intelRes.value.items);
      if (biRes.status === "fulfilled" && Array.isArray(biRes.value?.items)) setBiItems(biRes.value.items);
    } finally {
      setLoading(false);
    }
  }, [period]);

  useEffect(() => {
    void load();
  }, [load, refreshToken]);

  const dramas = useMemo(() => buildTiktokOverseasList(intelItems, biItems, period), [intelItems, biItems, period]);
  const inRegion = useMemo(() => (region === "全部" ? dramas : dramas.filter((d) => d.region === region)), [dramas, region]);
  const inScope = useMemo(() => (theme ? inRegion.filter((d) => themeGroup(d.theme) === theme) : inRegion), [inRegion, theme]);

  const regions = useMemo(() => aggregate(dramas, (d) => d.region), [dramas]);
  const totalViews = Math.max(1, dramas.reduce((x, d) => x + d.tiktokViewsM, 0));
  const themes = useMemo(() => aggregate(inRegion, (d) => themeGroup(d.theme)).slice(0, 10), [inRegion]);
  const maxThemeViews = Math.max(1, ...themes.map((t) => t.viewsM));

  const kpis = useMemo(() => {
    const n = inScope.length || 1;
    const fastest = [...inScope].sort((p, q) => q.growthPct - p.growthPct)[0];
    return {
      count: inScope.length,
      views: fmtViews(inScope.reduce((x, d) => x + d.tiktokViewsM, 0)),
      eng: `${(inScope.reduce((x, d) => x + d.engagementRate, 0) / n).toFixed(1)}%`,
      growth: fmtGrowth(inScope.reduce((x, d) => x + d.growthPct, 0) / n),
      fastest,
    };
  }, [inScope]);

  const specs = useMemo(() => {
    const total = Math.max(1, inScope.length);
    const build = (buckets: typeof EP_BUCKETS, val: (d: TiktokHotDrama) => number) =>
      buckets.map((b) => {
        const ds = inScope.filter((d) => val(d) >= b.min && val(d) <= b.max);
        return {
          label: b.label,
          count: ds.length,
          pct: Math.round((ds.length / total) * 100),
          eng: ds.length ? ds.reduce((x, d) => x + d.engagementRate, 0) / ds.length : 0,
        };
      });
    const ep = build(EP_BUCKETS, (d) => d.episodes);
    const dur = build(DUR_BUCKETS, (d) => d.avgEpisodeSec);
    const best = (rows: typeof ep) => [...rows].filter((r) => r.count > 0).sort((p, q) => q.eng - p.eng)[0];
    return { ep, dur, bestEp: best(ep), bestDur: best(dur) };
  }, [inScope]);

  const topDramas = useMemo(() => [...inScope].sort((p, q) => q.tiktokViewsM - p.tiktokViewsM).slice(0, 8), [inScope]);

  const openDrama = (d: TiktokHotDrama) =>
    setDetail({
      title: d.title,
      originalTitle: d.originalTitle,
      market: "overseas",
      theme: d.theme,
      region: d.region,
      episodes: d.episodes,
      avgEpisodeSec: d.avgEpisodeSec,
      viewsText: d.tiktokViewsText,
      engagementRate: d.engagementRate,
      sourceUrl: d.sourceUrl,
      hook3s: d.hook3s,
      directUrl: resolveOverseasDramaUrl(d),
    });

  const pickRegion = (r: TiktokRegion) => {
    setRegion((cur) => (cur === r ? "全部" : r));
    setTheme("");
  };

  const scopeLabel = [region === "全部" ? "全部赛区" : region, theme].filter(Boolean).join(" · ");

  const exportCsv = () => {
    const esc = (v: string | number) => `"${String(v ?? "").replace(/"/g, '""')}"`;
    const rows = [
      "赛区,题材,在榜剧数,话题播放,平均互动率,平均增速,代表剧,直达链接",
      ...themes.map((t) =>
        [esc(region), esc(t.key), t.count, esc(fmtViews(t.viewsM)), esc(`${t.avgEng.toFixed(1)}%`), esc(fmtGrowth(t.avgGrowth)), esc(t.top?.title || ""), esc(t.top ? resolveOverseasDramaUrl(t.top) : "")].join(","),
      ),
    ];
    saveBlob(new Blob(["﻿" + rows.join("\n")], { type: "text/csv;charset=utf-8" }), `tiktok-analytics-${region}-${period}-${todayIso()}.csv`);
    toast.success("已导出");
  };

  return (
    <div className="hh-col hh-gap-3">
      <div className={st.controlBar}>
        <div className={st.controlGroup}>
          <Segmented<IntelPeriod> value={period} onChange={setPeriod} items={PERIOD_OPTIONS.map((p) => ({ value: p.value, label: p.label }))} />
          <div className={s.regionPills} role="tablist" aria-label="赛区">
            {TIKTOK_REGIONS.map((r) => (
              <button
                key={r}
                type="button"
                role="tab"
                aria-selected={region === r}
                className={clsx(s.regionPill, region === r && s.regionPillActive)}
                onClick={() => {
                  setRegion(r);
                  setTheme("");
                }}
              >
                <span>{r}</span>
              </button>
            ))}
          </div>
        </div>
        <div className={st.controlGroup}>
          <Button size="sm" icon={<RefreshCw size={13} />} loading={loading} onClick={() => void load()}>
            刷新
          </Button>
          <Button size="sm" variant="soft" icon={<Download size={13} />} onClick={exportCsv}>
            导出 CSV
          </Button>
        </div>
      </div>

      {loading && dramas.length === 0 ? (
        <Panel title="正在加载">
          <LoadingBlock rows={6} />
        </Panel>
      ) : (
        <>
          {/* 当前范围：下面所有数据都跟着它变 */}
          <div className={a.scope}>
            <span className={a.scopeLabel}>正在看</span>
            <span className={a.scopeChip}>
              <Globe size={13} />
              {region === "全部" ? "全部赛区" : region}
            </span>
            {theme && (
              <>
                <span className={a.scopeArrow}>›</span>
                <span className={a.scopeChip}>
                  <Target size={13} />
                  {theme}
                  <button type="button" aria-label="取消题材" onClick={() => setTheme("")}>
                    <X size={12} />
                  </button>
                </span>
              </>
            )}
            <span className={a.scopeHint}>点赛区、点题材，下面的数据会一起跟着筛选</span>
          </div>

          <div className={a.kpis}>
            <div className={a.kpi}>
              <span>在榜剧数</span>
              <b>{kpis.count} 部</b>
            </div>
            <div className={a.kpi}>
              <span>话题播放</span>
              <b>{kpis.views}</b>
            </div>
            <div className={a.kpi}>
              <span>平均互动率</span>
              <b>{kpis.eng}</b>
            </div>
            <div className={a.kpi}>
              <span>平均增速</span>
              <b>{kpis.growth}</b>
            </div>
            <button type="button" className={clsx(a.kpi, a.kpiWide)} disabled={!kpis.fastest} onClick={() => kpis.fastest && openDrama(kpis.fastest)}>
              <span>
                <Sparkles size={12} /> 增长最快
              </span>
              <b className="hh-ellipsis">{kpis.fastest ? `《${kpis.fastest.title}》` : "—"}</b>
              {kpis.fastest && <em>{fmtGrowth(kpis.fastest.growthPct)}</em>}
            </button>
          </div>

          {/* ① 赛区 */}
          <Panel flush icon={<Globe />} title={<StepTitle n={1} text="哪个赛区在爆" />}>
            <table className={clsx("hh-table", a.table)}>
              <thead>
                <tr>
                  <th>赛区</th>
                  <th className={a.num}>在榜</th>
                  <th style={{ width: "34%" }}>话题播放（占全部）</th>
                  <th className={a.num}>互动率</th>
                  <th className={a.num}>增速</th>
                  <th>播放第一</th>
                </tr>
              </thead>
              <tbody>
                {regions.map((r) => (
                  <tr key={r.key} className={clsx(a.row, region === r.key && a.rowOn)} onClick={() => pickRegion(r.key as TiktokRegion)}>
                    <td>
                      <span className={a.dot} style={{ background: REGION_COLOR[r.key as Region] }} />
                      <b>{r.key}</b>
                    </td>
                    <td className={a.num}>{r.count}</td>
                    <td>
                      <Bar pct={(r.viewsM / totalViews) * 100} color={REGION_COLOR[r.key as Region]} text={`${fmtViews(r.viewsM)}（${((r.viewsM / totalViews) * 100).toFixed(0)}%）`} />
                    </td>
                    <td className={a.num}>{r.avgEng.toFixed(1)}%</td>
                    <td className={clsx(a.num, r.avgGrowth >= 0 ? st.growthUp : st.growthFlat)}>{fmtGrowth(r.avgGrowth)}</td>
                    <td className={a.dramaCell}>
                      {r.top && (
                        <button
                          type="button"
                          className={a.link}
                          onClick={(e) => {
                            e.stopPropagation();
                            openDrama(r.top!);
                          }}
                        >
                          《{r.top.title}》
                        </button>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </Panel>

          {/* ② 题材 */}
          <Panel flush icon={<Target />} title={<StepTitle n={2} text={`${region === "全部" ? "全部赛区" : region}：什么题材最能打`} />}>
            <table className={clsx("hh-table", a.table)}>
              <thead>
                <tr>
                  <th style={{ width: 40 }}>#</th>
                  <th>题材</th>
                  <th className={a.num}>在榜</th>
                  <th style={{ width: "30%" }}>话题播放</th>
                  <th className={a.num}>互动率</th>
                  <th className={a.num}>增速</th>
                  <th>代表剧</th>
                </tr>
              </thead>
              <tbody>
                {themes.map((t, i) => (
                  <tr key={t.key} className={clsx(a.row, theme === t.key && a.rowOn)} onClick={() => setTheme((cur) => (cur === t.key ? "" : t.key))}>
                    <td className={a.num}>{i + 1}</td>
                    <td>
                      <b>{t.key}</b>
                    </td>
                    <td className={a.num}>{t.count}</td>
                    <td>
                      <Bar pct={(t.viewsM / maxThemeViews) * 100} text={fmtViews(t.viewsM)} />
                    </td>
                    <td className={a.num}>{t.avgEng.toFixed(1)}%</td>
                    <td className={clsx(a.num, t.avgGrowth >= 0 ? st.growthUp : st.growthFlat)}>{fmtGrowth(t.avgGrowth)}</td>
                    <td className={a.dramaCell}>
                      {t.top && (
                        <button
                          type="button"
                          className={a.link}
                          onClick={(e) => {
                            e.stopPropagation();
                            openDrama(t.top!);
                          }}
                        >
                          《{t.top.title}》
                        </button>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </Panel>

          {/* ③ 规格 */}
          <div className={a.specRow}>
            <Panel icon={<Layers />} title={<StepTitle n={3} text={`${scopeLabel}：拍多少集`} />}>
              <SpecList rows={specs.ep} best={specs.bestEp?.label} />
            </Panel>
            <Panel icon={<Clock />} title={<StepTitle n={3} text={`${scopeLabel}：单集多长`} />}>
              <SpecList rows={specs.dur} best={specs.bestDur?.label} />
            </Panel>
          </div>

          {/* ④ 对应的剧 */}
          <Panel flush icon={<Film />} title={<StepTitle n={4} text={`${scopeLabel}：在榜的剧`} />}>
            <table className={clsx("hh-table", a.table)}>
              <thead>
                <tr>
                  <th>剧名</th>
                  <th>赛区 / 题材</th>
                  <th className={a.num}>话题播放</th>
                  <th className={a.num}>互动率</th>
                  <th className={a.num}>增速</th>
                  <th className={a.num}>集数 / 单集</th>
                </tr>
              </thead>
              <tbody>
                {topDramas.map((d) => (
                  <tr key={d.id} className={a.row} onClick={() => openDrama(d)}>
                    <td className={a.dramaCell}>
                      <b>{d.title}</b>
                      <div className={a.sub}>{d.originalTitle}</div>
                    </td>
                    <td>
                      {d.region} · {themeGroup(d.theme)}
                    </td>
                    <td className={a.num}>
                      <Flame size={12} className={a.flame} />
                      {d.tiktokViewsText}
                    </td>
                    <td className={a.num}>{d.engagementRate.toFixed(1)}%</td>
                    <td className={clsx(a.num, d.growthPct >= 0 ? st.growthUp : st.growthFlat)}>{fmtGrowth(d.growthPct)}</td>
                    <td className={a.num}>
                      {d.episodes} 集 / {d.avgEpisodeSec}s
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </Panel>
        </>
      )}
      <DramaDetailSheet drama={detail} onClose={() => setDetail(null)} />
    </div>
  );
}

function StepTitle({ n, text }: { n: number; text: string }) {
  return (
    <span className={a.step}>
      <i>{n}</i>
      {text}
    </span>
  );
}

function Bar({ pct, text, color }: { pct: number; text: string; color?: string }) {
  return (
    <div className={a.bar}>
      <div className={a.barTrack}>
        <div className={a.barFill} style={{ width: `${Math.max(2, Math.min(100, pct))}%`, background: color }} />
      </div>
      <span>{text}</span>
    </div>
  );
}

function SpecList({ rows, best }: { rows: { label: string; count: number; pct: number; eng: number }[]; best?: string }) {
  return (
    <div className={a.spec}>
      {rows.map((r) => (
        <div key={r.label} className={clsx(a.specItem, best === r.label && a.specBest)}>
          <div className={a.specHead}>
            <b>{r.label}</b>
            {best === r.label && (
              <span className={a.bestTag}>
                <TrendingUp size={11} />
                互动最高
              </span>
            )}
            <span className={a.specVal}>
              {r.count} 部 · {r.pct}%{r.count > 0 && ` · 互动 ${r.eng.toFixed(1)}%`}
            </span>
          </div>
          <div className={a.barTrack}>
            <div className={a.barFill} style={{ width: `${Math.max(r.count ? 3 : 0, r.pct)}%` }} />
          </div>
        </div>
      ))}
    </div>
  );
}
