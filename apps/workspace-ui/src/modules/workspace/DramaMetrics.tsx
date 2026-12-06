import { useEffect, useMemo, useState } from "react";
import {
  AlertTriangle,
  Bookmark,
  CalendarClock,
  CloudDownload,
  Download,
  Flame,
  Link2,
  Plus,
  Radar,
  RefreshCw,
  ShieldCheck,
  TrendingUp,
  Upload,
} from "lucide-react";
import { api, downloadFile, errMsg, qs } from "@/core/api";
import { clsx } from "@/core/format";
import { useAsync } from "@/core/hooks";
import type { ToolPageProps } from "@/registry/tools";
import {
  Badge,
  Button,
  Checkbox,
  Dialog,
  EmptyState,
  ErrorState,
  Field,
  FormGrid,
  Input,
  LoadingBlock,
  Page,
  PageHeader,
  Panel,
  SearchInput,
  Segmented,
  StatCard,
  Table,
  Textarea,
  Toolbar,
  toast,
  type Column,
} from "@/ui";
import { fmtMetricNum, todayStr } from "./shared";
import ws from "./ws.module.css";
import s from "./DramaMetrics.module.css";

interface DramaSnapshot {
  date: string;
  favorites?: number | null;
  heat?: number | null;
  playCount?: number | null;
  playCountVerified?: boolean;
  likes?: number | null;
  reservations?: number | null;
  reservationUnverified?: boolean;
  rankLabel?: string;
  sourcePlatform?: string;
}

interface DramaEntry {
  id: string;
  group: string;
  title: string;
  season: number;
  shareLink?: string;
  reservationUrl?: string;
  coverUrl?: string;
  rankLabel?: string;
  sourcePlatform?: string;
  releaseDate?: string;
  renewalDate?: string;
  lastFetchError?: string;
  snapshots: DramaSnapshot[];
}

interface RenewalAlert {
  dramaId: string;
  key: string;
  group: string;
  title: string;
  season: number;
  releaseDate?: string;
  renewalDate?: string;
  monitoringDay?: number;
  daysUntilRenew: number;
  alertKind: "renewal" | "monitoring" | string;
  severity: "expired" | "urgent" | "warning" | "info" | string;
  severityLabel: string;
  message: string;
}

type MetricSeries = "heat" | "favorites" | "reservations";

const DEFAULT_GROUPS = ["all", "连载主力剧", "新剧追踪", "待播预约季"];

function pickDefaultSeries(snaps: DramaSnapshot[]): MetricSeries {
  if (snaps.some((x) => x.heat !== null && x.heat !== undefined && x.heat > 0)) return "heat";
  if (snaps.some((x) => x.favorites !== null && x.favorites !== undefined && x.favorites > 0)) return "favorites";
  return "reservations";
}

function seriesValue(snap: DramaSnapshot, key: MetricSeries): number {
  const v = snap[key];
  return v === null || v === undefined ? 0 : Number(v);
}

function alertTone(sev: string): "danger" | "warning" | "info" {
  if (sev === "expired" || sev === "urgent") return "danger";
  if (sev === "warning") return "warning";
  return "info";
}

function DramaTrendChart({ snaps, series }: { snaps: DramaSnapshot[]; series: MetricSeries }) {
  if (!snaps.length) {
    return <EmptyState compact title="暂无历史趋势点" description="登记、采集或导入每日快照后自动生成趋势曲线" />;
  }

  const W = 680;
  const H = 210;
  const padL = 56;
  const padR = 28;
  const padT = 26;
  const padB = 30;
  const innerW = W - padL - padR;
  const innerH = H - padT - padB;

  const vals = snaps.map((x) => seriesValue(x, series));
  const maxV = Math.max(1, ...vals);
  const minV = Math.min(...vals);
  const span = Math.max(1, maxV - minV);

  const color =
    series === "heat" ? "var(--chart-1)" : series === "favorites" ? "var(--chart-2)" : "var(--chart-3)";

  const pts = snaps.map((snap, idx) => {
    const x = snaps.length === 1 ? padL + innerW / 2 : padL + (idx * innerW) / (snaps.length - 1);
    const v = vals[idx];
    const y = padT + innerH - ((v - minV) / span) * innerH;
    return {
      x,
      y,
      val: v,
      date: snap.date.slice(5),
      fullDate: snap.date,
      label: fmtMetricNum(v, series === "reservations" && Boolean(snap.reservationUnverified)),
    };
  });

  const linePoints = pts.map((p) => `${p.x.toFixed(1)},${p.y.toFixed(1)}`).join(" ");
  const areaPath =
    pts.length > 1
      ? `M ${pts[0].x.toFixed(1)} ${(padT + innerH).toFixed(1)} ` +
        pts.map((p) => `L ${p.x.toFixed(1)} ${p.y.toFixed(1)}`).join(" ") +
        ` L ${pts[pts.length - 1].x.toFixed(1)} ${(padT + innerH).toFixed(1)} Z`
      : "";

  const ticks = [0, 0.5, 1].map((r) => ({
    y: padT + innerH - r * innerH,
    label: fmtMetricNum(Math.round(minV + r * span)),
  }));

  const labelStep = Math.max(1, Math.ceil(pts.length / 8));

  return (
    <div className={s.chartBox}>
      <svg viewBox={`0 0 ${W} ${H}`} className={s.chartSvg} role="img" aria-label="剧集指标历史趋势图">
        {ticks.map((t, i) => (
          <g key={i}>
            <line x1={padL} y1={t.y} x2={W - padR} y2={t.y} stroke="var(--border)" strokeDasharray="3 3" />
            <text x={padL - 8} y={t.y + 4} fontSize="11" fill="var(--text-3)" textAnchor="end">
              {t.label}
            </text>
          </g>
        ))}
        {areaPath && <path d={areaPath} fill={color} fillOpacity="0.12" />}
        {pts.length > 1 && (
          <polyline
            fill="none"
            stroke={color}
            strokeWidth="2.5"
            strokeLinecap="round"
            strokeLinejoin="round"
            points={linePoints}
          />
        )}
        {pts.map((p, idx) => {
          const showLabel = idx === 0 || idx === pts.length - 1 || idx % labelStep === 0;
          return (
            <g key={p.fullDate}>
              <circle cx={p.x} cy={p.y} r="4.5" fill={color} stroke="var(--surface)" strokeWidth="2">
                <title>{`${p.fullDate}: ${p.label}`}</title>
              </circle>
              {showLabel && (
                <>
                  <text
                    x={p.x}
                    y={Math.max(14, p.y - 10)}
                    fontSize="11"
                    fontWeight="600"
                    fill="var(--text)"
                    textAnchor="middle"
                  >
                    {p.label}
                  </text>
                  <text x={p.x} y={H - 8} fontSize="11" fill="var(--text-3)" textAnchor="middle">
                    {p.date}
                  </text>
                </>
              )}
            </g>
          );
        })}
      </svg>
    </div>
  );
}

export default function DramaMetrics({ tool }: ToolPageProps) {
  const [group, setGroup] = useState("all");
  const [search, setSearch] = useState("");
  const [selectedId, setSelectedId] = useState("");
  const [series, setSeries] = useState<MetricSeries>("heat");
  const [exporting, setExporting] = useState(false);

  // 弹窗状态
  const [addOpen, setAddOpen] = useState(false);
  const [importOpen, setImportOpen] = useState(false);
  const [hongguoOpen, setHongguoOpen] = useState(false);
  const [searchCollectOpen, setSearchCollectOpen] = useState(false);
  const [metaOpen, setMetaOpen] = useState(false);

  // 无链接全网实采表单
  const [scTitle, setScTitle] = useState("");
  const [scSeason, setScSeason] = useState("1");
  const [scGroup, setScGroup] = useState("连载主力剧");
  const [scShareUrl, setScShareUrl] = useState("");
  const [searchingLive, setSearchingLive] = useState(false);

  // 红果自动采集表单
  const [hgShareUrl, setHgShareUrl] = useState("");
  const [hgResvUrl, setHgResvUrl] = useState("");
  const [hgGroup, setHgGroup] = useState("连载主力剧");
  const [hgTitle, setHgTitle] = useState("");
  const [hgSeason, setHgSeason] = useState("");
  const [fetchingHg, setFetchingHg] = useState(false);

  // 剧目元数据/续期编辑表单
  const [mReleaseDate, setMReleaseDate] = useState("");
  const [mRenewalDate, setMRenewalDate] = useState("");
  const [mShareLink, setMShareLink] = useState("");
  const [mResvUrl, setMResvUrl] = useState("");
  const [savingMeta, setSavingMeta] = useState(false);

  // 单条快照表单
  const [fGroup, setFGroup] = useState("连载主力剧");
  const [fTitle, setFTitle] = useState("");
  const [fSeason, setFSeason] = useState("1");
  const [fDate, setFDate] = useState(() => todayStr());
  const [fFav, setFFav] = useState("");
  const [fHeat, setFHeat] = useState("");
  const [fResv, setFResv] = useState("");
  const [submitting, setSubmitting] = useState(false);

  // 批量导入表单
  const [rawText, setRawText] = useState("");
  const [missingZero, setMissingZero] = useState(true);
  const [importing, setImporting] = useState(false);

  const req = useAsync(async () => {
    const [res, alertRes] = await Promise.all([
      api<{ dramas: DramaEntry[] }>(`/api/v1/studio/drama-metrics${qs({ group })}`),
      api<{ alerts: RenewalAlert[] }>("/api/v1/studio/drama-metrics/v2/renewal-alerts?days=30").catch(() => ({ alerts: [] })),
    ]);
    return {
      dramas: res.dramas || [],
      alerts: alertRes.alerts || [],
    };
  }, [group]);

  const dramas = req.data?.dramas || [];
  const alerts = req.data?.alerts || [];

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return dramas;
    return dramas.filter((d) => `${d.title} 第${d.season}季 ${d.group}`.toLowerCase().includes(q));
  }, [dramas, search]);

  useEffect(() => {
    if (!filtered.length) {
      setSelectedId("");
      return;
    }
    if (!selectedId || !filtered.some((d) => d.id === selectedId)) {
      setSelectedId(filtered[0].id);
    }
  }, [filtered, selectedId]);

  const activeDrama = useMemo(() => filtered.find((d) => d.id === selectedId) || null, [filtered, selectedId]);

  useEffect(() => {
    if (activeDrama) {
      setSeries(pickDefaultSeries(activeDrama.snapshots || []));
    }
  }, [activeDrama?.id]); // eslint-disable-line react-hooks/exhaustive-deps

  const summary = useMemo(() => {
    let favSum = 0;
    let heatMax = 0;
    let resvSum = 0;
    for (const d of dramas) {
      const last = d.snapshots?.[d.snapshots.length - 1];
      if (!last) continue;
      favSum += Number(last.favorites || 0);
      heatMax = Math.max(heatMax, Number(last.heat || 0));
      resvSum += Number(last.reservations || 0);
    }
    return { count: dramas.length, favSum, heatMax, resvSum };
  }, [dramas]);

  function openAddModal(preset?: DramaEntry) {
    if (preset) {
      setFGroup(preset.group || "连载主力剧");
      setFTitle(preset.title);
      setFSeason(String(preset.season || 1));
    } else {
      setFGroup(group !== "all" ? group : "连载主力剧");
      setFTitle("");
      setFSeason("1");
    }
    setFDate(todayStr());
    setFFav("");
    setFHeat("");
    setFResv("");
    setAddOpen(true);
  }

  function openHongguoModal(preset?: DramaEntry) {
    setHgShareUrl(preset?.shareLink || "");
    setHgResvUrl(preset?.reservationUrl || "");
    setHgGroup(preset?.group || (group !== "all" ? group : "连载主力剧"));
    setHgTitle(preset?.title || "");
    setHgSeason(preset ? String(preset.season) : "");
    setHongguoOpen(true);
  }

  function openMetaModal(d: DramaEntry) {
    setMReleaseDate(d.releaseDate || "");
    setMRenewalDate(d.renewalDate || "");
    setMShareLink(d.shareLink || "");
    setMResvUrl(d.reservationUrl || "");
    setMetaOpen(true);
  }

  function openSearchCollectModal(preset?: DramaEntry) {
    setScTitle(preset?.title || "");
    setScSeason(String(preset?.season || 1));
    setScGroup(preset?.group || (group !== "all" ? group : "连载主力剧"));
    setScShareUrl(preset?.shareLink || "");
    setSearchCollectOpen(true);
  }

  async function handleSearchCollect(direct?: DramaEntry) {
    const title = (direct ? direct.title : scTitle).trim();
    if (!title) {
      toast.warning("请填写剧名（无需链接也能全网实采）");
      return;
    }
    setSearchingLive(true);
    try {
      const res = await api<{
        fetched?: {
          found?: boolean;
          title?: string;
          heat?: number | null;
          heatText?: string;
          playCount?: number | null;
          rankLabel?: string;
          sourcePlatform?: string;
          notes?: string;
        };
        drama?: DramaEntry;
      }>("/api/v1/studio/drama-metrics/v2/search-collect", {
        method: "POST",
        body: {
          dramaId: direct?.id || "",
          group: direct?.group || scGroup.trim() || "连载主力剧",
          title,
          season: Math.max(1, Number(direct ? direct.season : scSeason || 1)),
          shareUrl: ((direct ? direct.shareLink : scShareUrl) || "").trim(),
          date: todayStr(),
          saveSnapshot: true,
        },
      });
      if (!direct) setSearchCollectOpen(false);
      await req.reload({ silent: true });
      if (res.drama?.id) setSelectedId(res.drama.id);
      const f = res.fetched;
      if (f?.found) {
        toast.success(
          `全网实采成功：《${f.title || title}》${f.sourcePlatform ? `（${f.sourcePlatform}）` : ""} 热度 ${
            f.heatText || fmtMetricNum(f.heat)
          }${f.playCount ? ` · 播放 ${fmtMetricNum(f.playCount)}` : ""}${f.rankLabel ? ` · ${f.rankLabel}` : ""}`
        );
      } else {
        toast.info(f?.notes || `《${title}》已完成全网检索并登记，暂未公开披露实时热度`);
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSearchingLive(false);
    }
  }

  async function handleFetchHongguo() {
    if (!hgShareUrl.trim() && !hgResvUrl.trim()) {
      toast.warning("请至少粘贴红果剧集分享链接或预约链接");
      return;
    }
    setFetchingHg(true);
    try {
      const res = await api<{
        fetched?: { title?: string; heat?: number; favorites?: number; reservations?: number };
        drama?: DramaEntry;
      }>("/api/v1/studio/drama-metrics/v2/fetch-hongguo", {
        method: "POST",
        body: {
          dramaId: activeDrama?.id || "",
          group: hgGroup.trim() || "连载主力剧",
          title: hgTitle.trim(),
          season: hgSeason ? Number(hgSeason) : 0,
          shareUrl: hgShareUrl.trim(),
          reservationUrl: hgResvUrl.trim(),
          date: todayStr(),
          saveSnapshot: true,
        },
      });
      setHongguoOpen(false);
      await req.reload({ silent: true });
      if (res.drama?.id) setSelectedId(res.drama.id);
      const f = res.fetched || {};
      toast.success(
        `红果 _ROUTER_DATA 实采成功：《${f.title || res.drama?.title || "剧集"}》热度 ${fmtMetricNum(f.heat)} · 预约 ${fmtMetricNum(f.reservations)}`
      );
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setFetchingHg(false);
    }
  }

  async function handleSaveMeta() {
    if (!activeDrama) return;
    setSavingMeta(true);
    try {
      await api("/api/v1/studio/drama-metrics/v2/meta", {
        method: "POST",
        body: {
          dramaId: activeDrama.id,
          releaseDate: mReleaseDate.trim(),
          renewalDate: mRenewalDate.trim(),
          shareLink: mShareLink.trim(),
          reservationUrl: mResvUrl.trim(),
        },
      });
      setMetaOpen(false);
      toast.success("上线日期、30 天续期日与红果链接已更新");
      await req.reload({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSavingMeta(false);
    }
  }

  async function handleSaveSingle() {
    if (!fTitle.trim()) {
      toast.warning("请填写完整剧名");
      return;
    }
    const parseOpt = (v: string) => {
      const s = v.trim();
      return s === "" ? undefined : Number(s);
    };
    const resvVal = parseOpt(fResv);
    setSubmitting(true);
    try {
      const res = await api<{ drama?: DramaEntry; createdNew?: boolean }>("/api/v1/studio/drama-metrics", {
        method: "POST",
        body: {
          group: fGroup.trim() || "连载主力剧",
          title: fTitle.trim(),
          season: Math.max(1, Number(fSeason || 1)),
          date: fDate || todayStr(),
          favorites: parseOpt(fFav),
          heat: parseOpt(fHeat),
          reservations: resvVal,
          missingReservationZero: resvVal === undefined,
        },
      });
      setAddOpen(false);
      await req.reload({ silent: true });
      if (res.drama?.id) setSelectedId(res.drama.id);
      toast.success(res.createdNew ? "新剧已入队并记录首日快照" : "已同日去重合并更新快照");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSubmitting(false);
    }
  }

  async function handleBatchImport() {
    if (!rawText.trim()) {
      toast.warning("请粘贴要解析的文本或 CSV 内容");
      return;
    }
    setImporting(true);
    try {
      const res = await api<{ importedLines: number; newDramas: number; mergedDays: number }>(
        "/api/v1/studio/drama-metrics/import",
        {
          method: "POST",
          body: {
            rawText,
            defaultDate: todayStr(),
            defaultGroup: group !== "all" ? group : "连载主力剧",
            missingReservationZero: missingZero,
          },
        }
      );
      setImportOpen(false);
      setRawText("");
      await req.reload({ silent: true });
      toast.success(`成功解析导入 ${res.importedLines} 条（新增 ${res.newDramas} 部，同日合并 ${res.mergedDays} 条）`);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setImporting(false);
    }
  }

  async function handleExportCsv() {
    setExporting(true);
    try {
      await downloadFile("/api/v1/studio/drama-metrics/export.csv", "huahua_drama_metrics_v6.csv");
      toast.success("日报 CSV 已导出（已启用公式注入安全中和）");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setExporting(false);
    }
  }

  const snapRows = useMemo(
    () => (activeDrama?.snapshots ? [...activeDrama.snapshots].reverse() : []),
    [activeDrama]
  );

  const columns: Column<DramaSnapshot>[] = useMemo(
    () => [
      {
        key: "date",
        title: "快照日期",
        sortValue: (r) => r.date,
        render: (r) => <span className={ws.mono}>{r.date}</span>,
      },
      {
        key: "favorites",
        title: "收藏数",
        numeric: true,
        sortValue: (r) => Number(r.favorites || 0),
        render: (r) => fmtMetricNum(r.favorites),
      },
      {
        key: "heat",
        title: "热度值",
        numeric: true,
        sortValue: (r) => Number(r.heat || 0),
        render: (r) => fmtMetricNum(r.heat),
      },
      {
        key: "playCount",
        title: "全网播放量",
        numeric: true,
        sortValue: (r) => Number(r.playCount || 0),
        render: (r) => fmtMetricNum(r.playCount),
      },
      {
        key: "rankLabel",
        title: "榜单排名 / 来源",
        render: (r) => (
          <span className="hh-row hh-gap-1 hh-row-wrap">
            {r.rankLabel ? <Badge tone="accent">{r.rankLabel}</Badge> : null}
            {r.sourcePlatform ? <Badge tone="neutral">{r.sourcePlatform}</Badge> : null}
            {!r.rankLabel && !r.sourcePlatform ? <span className="hh-subtle">—</span> : null}
          </span>
        ),
      },
      {
        key: "reservations",
        title: "预约数与核验口径",
        numeric: true,
        sortValue: (r) => Number(r.reservations || 0),
        render: (r) => (
          <span className="hh-row hh-gap-1" style={{ justifyContent: "flex-end" }}>
            <span>{fmtMetricNum(r.reservations, r.reservationUnverified)}</span>
            {r.reservationUnverified && <Badge tone="warning">未核验</Badge>}
          </span>
        ),
      },
    ],
    []
  );

  return (
    <Page className={ws.cq}>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="支持无链接剧名全网实时检索采集（红果榜单/详情/全网公开数据）、30 天续期预警与公式防注入 CSV 导出"
        badge={
          <Badge tone="success" icon={<ShieldCheck size={12} />}>
            支持无链接全网实采 · CSV 公式中和
          </Badge>
        }
        actions={
          <>
            <Button icon={<RefreshCw />} onClick={() => req.reload()}>
              刷新
            </Button>
            <Button variant="primary" icon={<Radar />} loading={searchingLive} onClick={() => openSearchCollectModal(activeDrama || undefined)}>
              无链接全网实采
            </Button>
            <Button variant="soft" icon={<CloudDownload />} onClick={() => openHongguoModal(activeDrama || undefined)}>
              红果链接抓取
            </Button>
            <Button icon={<Upload />} onClick={() => setImportOpen(true)}>
              批量导入
            </Button>
            <Button icon={<Download />} loading={exporting} onClick={handleExportCsv}>
              导出 CSV
            </Button>
            <Button icon={<Plus />} onClick={() => openAddModal()}>
              登记快照
            </Button>
          </>
        }
      />

      <div className={ws.sectionGap}>
        {/* 汇总指标 */}
        <div className={ws.statGrid}>
          <StatCard label="当前分组剧目" value={summary.count} unit="部" icon={<TrendingUp />} />
          <StatCard label="最新合计收藏" value={fmtMetricNum(summary.favSum)} icon={<Bookmark />} />
          <StatCard label="最高单剧热度" value={fmtMetricNum(summary.heatMax)} icon={<Flame />} />
          <StatCard label="30天续期/监测预警" value={alerts.length} unit="项" icon={<AlertTriangle />} />
        </div>

        {/* 30 天版权/投放续期预警列表 */}
        {alerts.length > 0 && (
          <Panel title={`30 天版权/投放续期与监测预警（${alerts.length} 项）`} icon={<CalendarClock />}>
            <div className="hh-col hh-gap-2">
              {alerts.map((al) => (
                <div
                  key={`${al.dramaId}_${al.alertKind}`}
                  className="hh-between hh-row hh-row-wrap hh-gap-2"
                  style={{ padding: "8px 10px", borderRadius: 8, background: "var(--surface-2)", cursor: "pointer" }}
                  onClick={() => setSelectedId(al.dramaId)}
                >
                  <div className="hh-row hh-gap-2 hh-row-wrap">
                    <Badge tone={alertTone(al.severity)}>{al.severityLabel}</Badge>
                    <span className="hh-strong">
                      《{al.title}》第 {al.season} 季
                    </span>
                    <span className="hh-small hh-muted">{al.message}</span>
                  </div>
                  <Badge tone="neutral">{al.group}</Badge>
                </div>
              ))}
            </div>
          </Panel>
        )}

        {/* 过滤条 */}
        <Toolbar>
          <Segmented
            value={group}
            onChange={setGroup}
            items={DEFAULT_GROUPS.map((g) => ({ value: g, label: g === "all" ? "全部分组" : g }))}
          />
          <Toolbar.Spacer />
          <SearchInput size="sm" style={{ width: 220 }} value={search} onChange={setSearch} placeholder="按剧名或季数筛选…" />
        </Toolbar>

        {/* 剧目卡片 */}
        {req.loading && !req.data ? (
          <Panel>
            <LoadingBlock rows={4} />
          </Panel>
        ) : req.error ? (
          <ErrorState error={req.error} onRetry={() => req.reload()} />
        ) : filtered.length === 0 ? (
          <Panel>
            <EmptyState
              cat
              title="还没有剧集数据快照"
              description="点击「无链接全网实采」直接按剧名采集红果热度与全网播放量，或粘贴红果链接抓取"
              action={
                <Button variant="primary" icon={<Radar />} onClick={() => openSearchCollectModal()}>
                  无链接全网实采
                </Button>
              }
            />
          </Panel>
        ) : (
          <>
            <div className={s.dramaGrid}>
              {filtered.map((d) => {
                const snaps = d.snapshots || [];
                const last = snaps[snaps.length - 1] || ({} as DramaSnapshot);
                const selected = d.id === selectedId;
                const rankText = d.rankLabel || last.rankLabel;
                const srcText = d.sourcePlatform || last.sourcePlatform;
                return (
                  <div
                    key={d.id}
                    className={clsx(s.dramaCard, selected && s.dramaCardActive)}
                    onClick={() => setSelectedId(d.id)}
                  >
                    <div className="hh-between hh-row hh-gap-2">
                      <span className="hh-strong hh-ellipsis" title={`《${d.title}》第 ${d.season} 季`}>
                        《{d.title}》第 {d.season} 季
                      </span>
                      <div className="hh-row hh-gap-1">
                        {rankText && <Badge tone="accent">{rankText}</Badge>}
                        <Badge tone={selected ? "accent" : "neutral"}>{d.group}</Badge>
                      </div>
                    </div>
                    <div className={s.metricStrip}>
                      <div>
                        <div className={s.metricLabel}>热度</div>
                        <div className={s.metricVal}>{fmtMetricNum(last.heat)}</div>
                      </div>
                      <div>
                        <div className={s.metricLabel}>全网播放</div>
                        <div className={s.metricVal}>{fmtMetricNum(last.playCount)}</div>
                      </div>
                      <div>
                        <div className={s.metricLabel}>收藏</div>
                        <div className={s.metricVal}>{fmtMetricNum(last.favorites)}</div>
                      </div>
                    </div>
                    <div className="hh-between hh-row hh-xs hh-subtle">
                      <span>{srcText ? `${srcText} · ${last.date || "—"}` : `最新：${last.date || "—"}`}</span>
                      <span>{d.renewalDate ? `续期：${d.renewalDate}` : `累计 ${snaps.length} 天`}</span>
                    </div>
                  </div>
                );
              })}
            </div>

            {/* 选中剧集趋势图与台账 */}
            {activeDrama && (
              <Panel
                title={`《${activeDrama.title}》第 ${activeDrama.season} 季 · 历史趋势与快照明细`}
                icon={<TrendingUp />}
                subtitle={`${activeDrama.group}${activeDrama.sourcePlatform ? ` · 来源 ${activeDrama.sourcePlatform}` : ""}${activeDrama.rankLabel ? ` · ${activeDrama.rankLabel}` : ""} · 共 ${activeDrama.snapshots.length} 天记录`}
                actions={
                  <div className="hh-row hh-gap-2 hh-row-wrap">
                    <Segmented<MetricSeries>
                      value={series}
                      onChange={setSeries}
                      items={[
                        { value: "heat", label: "热度" },
                        { value: "favorites", label: "收藏" },
                        { value: "reservations", label: "预约" },
                      ]}
                    />
                    <Button size="sm" variant="primary" icon={<Radar />} loading={searchingLive} onClick={() => void handleSearchCollect(activeDrama)}>
                      无链接全网实采
                    </Button>
                    <Button size="sm" icon={<Link2 />} onClick={() => openMetaModal(activeDrama)}>
                      续期/链接设置
                    </Button>
                    <Button size="sm" icon={<CloudDownload />} onClick={() => openHongguoModal(activeDrama)}>
                      红果链接抓取
                    </Button>
                    <Button size="sm" variant="soft" icon={<Plus />} onClick={() => openAddModal(activeDrama)}>
                      补录快照
                    </Button>
                  </div>
                }
              >
                <div className={ws.sectionGap}>
                  {activeDrama.lastFetchError && (
                    <Badge tone="warning">上次采集提示：{activeDrama.lastFetchError}</Badge>
                  )}
                  <DramaTrendChart snaps={activeDrama.snapshots || []} series={series} />
                  <Table
                    columns={columns}
                    data={snapRows}
                    rowKey={(r) => r.date}
                    compact
                    maxHeight={320}
                  />
                </div>
              </Panel>
            )}
          </>
        )}
      </div>

      {/* 无链接全网实采弹窗 */}
      <Dialog
        open={searchCollectOpen}
        onClose={() => setSearchCollectOpen(false)}
        title="无链接全网实采（红果热榜 / 详情 / 全网公开数据）"
        description="只需输入剧名即可自动多平台检索实时热度、全网播放量、收藏与榜单排名并写入今日快照"
        icon={<Radar />}
        size="md"
        footer={
          <>
            <Button onClick={() => setSearchCollectOpen(false)}>取消</Button>
            <Button variant="primary" loading={searchingLive} onClick={() => void handleSearchCollect()}>
              立即全网实采
            </Button>
          </>
        }
      >
        <div className="hh-col hh-gap-3">
          <FormGrid cols={3}>
            <Field label="剧集名称" required className="hh-span-all">
              <Input
                autoFocus
                value={scTitle}
                onChange={(e) => setScTitle(e.target.value)}
                placeholder="输入剧名，如：家里家外、好一个乖乖女…"
              />
            </Field>
            <Field label="季数">
              <Input type="number" min={1} value={scSeason} onChange={(e) => setScSeason(e.target.value)} />
            </Field>
            <Field label="归属分组">
              <Input value={scGroup} onChange={(e) => setScGroup(e.target.value)} placeholder="连载主力剧" />
            </Field>
            <Field label="分享链接（可选）">
              <Input value={scShareUrl} onChange={(e) => setScShareUrl(e.target.value)} placeholder="留空也能实采" />
            </Field>
          </FormGrid>
        </div>
      </Dialog>

      {/* 红果公开页面 _ROUTER_DATA 真实采集弹窗 */}
      <Dialog
        open={hongguoOpen}
        onClose={() => setHongguoOpen(false)}
        title="红果短剧公开页面真实抓取 (_ROUTER_DATA)"
        description="仅允许访问 novelquickapp.com / hongguoduanju.com / fanqienovel.com 官方域名（SSRF 白名单防护），网络异常如实回退不伪造数据"
        icon={<CloudDownload />}
        size="md"
        footer={
          <>
            <Button onClick={() => setHongguoOpen(false)}>取消</Button>
            <Button variant="primary" loading={fetchingHg} onClick={handleFetchHongguo}>
              立即抓取并入账
            </Button>
          </>
        }
      >
        <div className="hh-col hh-gap-3">
          <Field label="红果剧集分享链接" required hint="例如 https://novelquickapp.com/s/xxxxx/ 或 video-animation-share 链接">
            <Input
              value={hgShareUrl}
              onChange={(e) => setHgShareUrl(e.target.value)}
              placeholder="粘贴红果 App 分享出来的 http/https 链接…"
            />
          </Field>
          <Field label="下一季预约分享链接（可选）" hint="若需同步抓取预约人数，粘贴红果预约页链接">
            <Input
              value={hgResvUrl}
              onChange={(e) => setHgResvUrl(e.target.value)}
              placeholder="https://novelquickapp.com/hongguo/ug/pages/video-remind-share?..."
            />
          </Field>
          <FormGrid cols={3}>
            <Field label="归属分组">
              <Input value={hgGroup} onChange={(e) => setHgGroup(e.target.value)} placeholder="连载主力剧" />
            </Field>
            <Field label="覆盖剧名（可选）">
              <Input value={hgTitle} onChange={(e) => setHgTitle(e.target.value)} placeholder="留空自动解析" />
            </Field>
            <Field label="季数（可选）">
              <Input type="number" min={1} value={hgSeason} onChange={(e) => setHgSeason(e.target.value)} placeholder="自动" />
            </Field>
          </FormGrid>
        </div>
      </Dialog>

      {/* 剧目上线日 / 30 天版权续期日 / 红果链接配置弹窗 */}
      <Dialog
        open={metaOpen}
        onClose={() => setMetaOpen(false)}
        title="配置剧集续期日与红果链接"
        description="设置版权/投放续期到期日后，系统将在到期前 30 天自动置顶预警"
        icon={<CalendarClock />}
        size="md"
        footer={
          <>
            <Button onClick={() => setMetaOpen(false)}>取消</Button>
            <Button variant="primary" loading={savingMeta} onClick={handleSaveMeta}>
              保存设置
            </Button>
          </>
        }
      >
        <FormGrid cols={2}>
          <Field label="剧集上线日期（30天监测起点）">
            <Input type="date" value={mReleaseDate} onChange={(e) => setMReleaseDate(e.target.value)} />
          </Field>
          <Field label="版权 / 投放续期到期日">
            <Input type="date" value={mRenewalDate} onChange={(e) => setMRenewalDate(e.target.value)} />
          </Field>
          <Field label="红果剧集分享链接" className="hh-span-all">
            <Input value={mShareLink} onChange={(e) => setMShareLink(e.target.value)} placeholder="https://novelquickapp.com/s/..." />
          </Field>
          <Field label="红果下一季预约链接" className="hh-span-all">
            <Input value={mResvUrl} onChange={(e) => setMResvUrl(e.target.value)} placeholder="https://novelquickapp.com/hongguo/..." />
          </Field>
        </FormGrid>
      </Dialog>

      {/* 单条快照登记弹窗 */}
      <Dialog
        open={addOpen}
        onClose={() => setAddOpen(false)}
        title="登记剧集每日快照"
        description="按「完整剧名 + 季数」同日自动去重合并，新剧自动入队"
        icon={<Plus />}
        size="md"
        footer={
          <>
            <Button onClick={() => setAddOpen(false)}>取消</Button>
            <Button variant="primary" loading={submitting} onClick={handleSaveSingle}>
              保存快照
            </Button>
          </>
        }
      >
        <FormGrid cols={2}>
          <Field label="完整剧名" required>
            <Input value={fTitle} onChange={(e) => setFTitle(e.target.value)} placeholder="如：绝色生娇" />
          </Field>
          <Field label="分组">
            <Input value={fGroup} onChange={(e) => setFGroup(e.target.value)} placeholder="连载主力剧 / 新剧追踪" />
          </Field>
          <Field label="季数" required>
            <Input type="number" min={1} value={fSeason} onChange={(e) => setFSeason(e.target.value)} />
          </Field>
          <Field label="快照日期" required>
            <Input type="date" value={fDate} onChange={(e) => setFDate(e.target.value)} />
          </Field>
          <Field label="收藏数" hint="可留空，不覆盖原值">
            <Input type="number" value={fFav} onChange={(e) => setFFav(e.target.value)} placeholder="例如 58000" />
          </Field>
          <Field label="热度值" hint="可留空，不覆盖原值">
            <Input type="number" value={fHeat} onChange={(e) => setFHeat(e.target.value)} placeholder="例如 39200000" />
          </Field>
          <Field label="预约数" hint="留空默认记 0 并标注「未核验」" className="hh-span-all">
            <Input type="number" value={fResv} onChange={(e) => setFResv(e.target.value)} placeholder="例如 182000" />
          </Field>
        </FormGrid>
      </Dialog>

      {/* 批量文本 / CSV 导入弹窗 */}
      <Dialog
        open={importOpen}
        onClose={() => setImportOpen(false)}
        title="文本 / CSV 批量解析导入"
        description="自动识别自然文本与标准 CSV，按「完整剧名 + 季数」同日合并、新剧自动入队"
        icon={<Upload />}
        size="lg"
        footerBetween
        footer={
          <>
            <Checkbox
              checked={missingZero}
              onChange={setMissingZero}
              label="预约缺失时记为 0 并标注「未核验」"
            />
            <div className="hh-row hh-gap-2">
              <Button onClick={() => setImportOpen(false)}>取消</Button>
              <Button variant="primary" loading={importing} onClick={handleBatchImport}>
                执行解析并入账
              </Button>
            </div>
          </>
        }
      >
        <Field
          label="粘贴日报文本或 CSV"
          hint="支持示例：杀手第五季 收藏5.8万 热度3920万；镇北王第三季 预约18.2万；或 2026-12-05,绝色生娇,1,650,14900000,0"
        >
          <Textarea
            rows={7}
            mono
            value={rawText}
            onChange={(e) => setRawText(e.target.value)}
            placeholder={"杀手第五季 收藏5.8万 热度3920万\n镇北王第三季 预约18.2万\n2026-12-05,绝色生娇,1,650,14900000,0"}
          />
        </Field>
      </Dialog>
    </Page>
  );
}
