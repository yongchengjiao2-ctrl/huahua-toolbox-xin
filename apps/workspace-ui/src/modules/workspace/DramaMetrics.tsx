import { useEffect, useMemo, useState } from "react";
import {
  AlertTriangle,
  Bookmark,
  CalendarClock,
  CloudDownload,
  Download,
  ExternalLink,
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
  fetchedAt?: string;
  updatedAt?: string;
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
  updatedAt?: string;
  fetchedAt?: string;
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

interface EnrichedSnapshotRow extends DramaSnapshot {
  prevHeat?: number | null;
  prevFavorites?: number | null;
  prevPlayCount?: number | null;
  hasPrev: boolean;
}

type MetricSeries = "heat" | "favorites" | "playCount" | "reservations";

const DEFAULT_GROUPS = ["all", "连载主力剧", "新剧追踪", "待播预约季"];

function extractShareUrl(raw: string): string {
  const trimmed = raw.trim();
  if (!trimmed) return "";
  const match = trimmed.match(/https?:\/\/[^\s"'<>，。；！）)】\]]+/i);
  return match ? match[0].replace(/[.,;!?]+$/, "") : trimmed;
}

function resolveMetricsDramaUrl(d: DramaEntry): string {
  for (const cand of [d.shareLink, d.reservationUrl]) {
    const u = extractShareUrl(String(cand || ""));
    if (/^https?:\/\//i.test(u)) return u;
  }
  const cleanTitle = (d.title || "").replace(/[《》]/g, "").trim();
  if (/tiktok/i.test(d.sourcePlatform || "")) {
    return `https://www.tiktok.com/search/video?q=${encodeURIComponent(cleanTitle)}`;
  }
  return `https://www.douyin.com/search/${encodeURIComponent(`${cleanTitle} 短剧`)}?type=video`;
}

function extractTitleFromCommand(raw: string): string {
  const m = raw.match(/《([^》]{1,40})》/) || raw.match(/【([^】]{1,40})】/);
  return m ? m[1].trim() : "";
}

function hasAnyPublicMetric(snap?: DramaSnapshot | null): boolean {
  if (!snap) return false;
  return Boolean(
    (snap.heat !== null && snap.heat !== undefined && Number(snap.heat) > 0) ||
      (snap.favorites !== null && snap.favorites !== undefined && Number(snap.favorites) > 0) ||
      (snap.playCount !== null && snap.playCount !== undefined && Number(snap.playCount) > 0) ||
      (snap.reservations !== null && snap.reservations !== undefined && Number(snap.reservations) > 0)
  );
}

function formatFetchTimestamp(raw?: string, fallbackDate?: string): string {
  const v = (raw || "").trim();
  if (v) {
    const d = new Date(v);
    if (!Number.isNaN(d.getTime())) {
      const mm = String(d.getMonth() + 1).padStart(2, "0");
      const dd = String(d.getDate()).padStart(2, "0");
      const hh = String(d.getHours()).padStart(2, "0");
      const mi = String(d.getMinutes()).padStart(2, "0");
      return `${mm}-${dd} ${hh}:${mi}`;
    }
    return v.slice(0, 16).replace("T", " ");
  }
  return fallbackDate || "待实采";
}

function renderDelta(curr?: number | null, prev?: number | null, hasPrev?: boolean) {
  if (curr === null || curr === undefined) {
    return <span className={clsx(s.metricDelta, s.deltaFlat)}>未披露</span>;
  }
  if (!hasPrev || prev === null || prev === undefined) {
    return <span className={clsx(s.metricDelta, s.deltaFlat)}>首日实采</span>;
  }
  const diff = Number(curr) - Number(prev);
  if (diff > 0) {
    return <span className={clsx(s.metricDelta, s.deltaUp)}>较昨日 ▲ +{fmtMetricNum(diff)}</span>;
  }
  if (diff < 0) {
    return <span className={clsx(s.metricDelta, s.deltaDown)}>较昨日 ▼ -{fmtMetricNum(Math.abs(diff))}</span>;
  }
  return <span className={clsx(s.metricDelta, s.deltaFlat)}>较昨日 持平</span>;
}

function pickDefaultSeries(snaps: DramaSnapshot[]): MetricSeries {
  if (snaps.some((x) => x.heat !== null && x.heat !== undefined && x.heat > 0)) return "heat";
  if (snaps.some((x) => x.favorites !== null && x.favorites !== undefined && x.favorites > 0)) return "favorites";
  if (snaps.some((x) => x.playCount !== null && x.playCount !== undefined && x.playCount > 0)) return "playCount";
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
    return <EmptyState compact title="暂无历史趋势点" description="完成实采或导入真实每日快照后自动生成趋势曲线" />;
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
    series === "heat"
      ? "var(--chart-1)"
      : series === "favorites"
        ? "var(--chart-2)"
        : series === "playCount"
          ? "var(--accent)"
          : "var(--chart-3)";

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

  // 顶部快捷实采栏状态（无链接全网实采 + 粘贴红果分享链接/口令精准检测）
  const [quickTitle, setQuickTitle] = useState("");
  const [quickSeason, setQuickSeason] = useState("1");
  const [quickGroup, setQuickGroup] = useState("连载主力剧");
  const [quickCommand, setQuickCommand] = useState("");
  const [collectingAll, setCollectingAll] = useState(false);
  const [detectingDramaId, setDetectingDramaId] = useState("");

  // 弹窗状态
  const [addOpen, setAddOpen] = useState(false);
  const [importOpen, setImportOpen] = useState(false);
  const [hongguoOpen, setHongguoOpen] = useState(false);
  const [hongguoTargetDrama, setHongguoTargetDrama] = useState<DramaEntry | null>(null);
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
  const [fShareLink, setFShareLink] = useState("");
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
    return dramas.filter((d) => `${d.title} 第${d.season}季 ${d.group} ${d.sourcePlatform || ""}`.toLowerCase().includes(q));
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
    let playSum = 0;
    for (const d of dramas) {
      const last = d.snapshots?.[d.snapshots.length - 1];
      if (!last) continue;
      favSum += Number(last.favorites || 0);
      heatMax = Math.max(heatMax, Number(last.heat || 0));
      playSum += Number(last.playCount || 0);
    }
    return { count: dramas.length, favSum, heatMax, playSum };
  }, [dramas]);

  function openAddModal(preset?: DramaEntry) {
    if (preset) {
      setFGroup(preset.group || "连载主力剧");
      setFTitle(preset.title);
      setFSeason(String(preset.season || 1));
      setFShareLink(preset.shareLink || "");
    } else {
      setFGroup(group !== "all" ? group : "连载主力剧");
      setFTitle("");
      setFSeason("1");
      setFShareLink("");
    }
    setFDate(todayStr());
    setFFav("");
    setFHeat("");
    setFResv("");
    setAddOpen(true);
  }

  function openHongguoModal(preset?: DramaEntry) {
    setHongguoTargetDrama(preset || null);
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

  async function runSearchCollectPayload(payload: {
    dramaId?: string;
    group: string;
    title: string;
    season: number;
    shareUrl?: string;
  }): Promise<boolean> {
    const cleanTitle = payload.title.trim();
    if (!cleanTitle) {
      toast.warning("请输入剧集名称（无需链接即可全网实采公开热度）");
      return false;
    }
    setSearchingLive(true);
    if (payload.dramaId) setDetectingDramaId(payload.dramaId);
    try {
      const res = await api<{
        fetched?: {
          found?: boolean;
          title?: string;
          heat?: number | null;
          heatText?: string;
          favorites?: number | null;
          playCount?: number | null;
          rankLabel?: string;
          sourcePlatform?: string;
          notes?: string;
        };
        drama?: DramaEntry;
      }>("/api/v1/studio/drama-metrics/v2/search-collect", {
        method: "POST",
        body: {
          dramaId: payload.dramaId || "",
          group: payload.group.trim() || "连载主力剧",
          title: cleanTitle,
          season: Math.max(1, payload.season || 1),
          shareUrl: extractShareUrl(payload.shareUrl || ""),
          date: todayStr(),
          saveSnapshot: true,
        },
      });
      await req.reload({ silent: true });
      if (res.drama?.id) setSelectedId(res.drama.id);
      const f = res.fetched;
      if (f?.found) {
        toast.success(
          `真实数据采集完成：《${f.title || cleanTitle}》${f.sourcePlatform ? `（${f.sourcePlatform}）` : ""} 今日热度 ${
            f.heatText || fmtMetricNum(f.heat)
          }${f.favorites ? ` · 收藏 ${fmtMetricNum(f.favorites)}` : ""}${
            f.playCount ? ` · 播放 ${fmtMetricNum(f.playCount)}` : ""
          }${f.rankLabel ? ` · ${f.rankLabel}` : ""}`
        );
      } else {
        toast.info(f?.notes || `《${cleanTitle}》已完成多源公开检索，当前暂未检索到公开上架热度，可绑定红果分享链接精准检测`);
      }
      return true;
    } catch (e) {
      toast.error(errMsg(e));
      return false;
    } finally {
      setSearchingLive(false);
      setDetectingDramaId("");
    }
  }

  async function handleSearchCollect(direct?: DramaEntry) {
    if (direct) {
      await runSearchCollectPayload({
        dramaId: direct.id,
        group: direct.group || "连载主力剧",
        title: direct.title,
        season: direct.season || 1,
        shareUrl: direct.shareLink || "",
      });
      return;
    }
    const ok = await runSearchCollectPayload({
      group: scGroup,
      title: scTitle,
      season: Number(scSeason || 1),
      shareUrl: scShareUrl,
    });
    if (ok) setSearchCollectOpen(false);
  }

  async function handleQuickNoLinkCollect() {
    const ok = await runSearchCollectPayload({
      group: quickGroup || (group !== "all" ? group : "连载主力剧"),
      title: quickTitle,
      season: Number(quickSeason || 1),
    });
    if (ok) {
      setQuickTitle("");
    }
  }

  async function handleCollectAllDramas() {
    setCollectingAll(true);
    try {
      const res = await api<{ total?: number; matched?: number }>("/api/v1/studio/drama-metrics/v2/collect-all", {
        method: "POST",
        body: {},
      });
      await req.reload({ silent: true });
      toast.success(`全量实采刷新完成：检测 ${res?.total ?? dramas.length} 部剧目，命中公开实时数据 ${res?.matched ?? 0} 部`);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setCollectingAll(false);
    }
  }

  async function handleQuickHongguoDetect() {
    const raw = quickCommand.trim();
    if (!raw) {
      toast.warning("请粘贴红果分享链接或红果 App 分享口令");
      return;
    }
    const extractedUrl = extractShareUrl(raw);
    const parsedTitle = extractTitleFromCommand(raw);
    if (!/^https?:\/\//i.test(extractedUrl)) {
      if (parsedTitle || raw.length <= 36) {
        await runSearchCollectPayload({
          group: quickGroup || (group !== "all" ? group : "连载主力剧"),
          title: parsedTitle || raw,
          season: 1,
        });
        setQuickCommand("");
        return;
      }
      toast.warning("未在口令中识别到 http/https 红果分享链接，请确认粘贴完整分享口令或链接");
      return;
    }
    setFetchingHg(true);
    try {
      const isRemindUrl = /video-remind-share/i.test(extractedUrl);
      const res = await api<{
        fetched?: { title?: string; heat?: number; favorites?: number; playCount?: number; reservations?: number };
        drama?: DramaEntry;
      }>("/api/v1/studio/drama-metrics/v2/fetch-hongguo", {
        method: "POST",
        body: {
          dramaId: "",
          group: quickGroup.trim() || (group !== "all" ? group : "连载主力剧"),
          title: parsedTitle,
          season: 0,
          shareUrl: isRemindUrl ? "" : extractedUrl,
          reservationUrl: isRemindUrl ? extractedUrl : "",
          date: todayStr(),
          saveSnapshot: true,
        },
      });
      setQuickCommand("");
      await req.reload({ silent: true });
      if (res.drama?.id) setSelectedId(res.drama.id);
      const f = res.fetched || {};
      toast.success(
        `红果链接精准实采成功：《${f.title || res.drama?.title || parsedTitle || "剧集"}》热度 ${fmtMetricNum(f.heat)} · 收藏 ${fmtMetricNum(
          f.favorites
        )}${f.reservations ? ` · 预约 ${fmtMetricNum(f.reservations)}` : ""}`
      );
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setFetchingHg(false);
    }
  }

  async function handleFetchHongguo() {
    const cleanShare = extractShareUrl(hgShareUrl);
    const cleanResv = extractShareUrl(hgResvUrl);
    if (!cleanShare && !cleanResv) {
      toast.warning("请至少粘贴红果剧集分享链接或预约分享链接");
      return;
    }
    setFetchingHg(true);
    try {
      const target = hongguoTargetDrama;
      const res = await api<{
        fetched?: { title?: string; heat?: number; favorites?: number; reservations?: number };
        drama?: DramaEntry;
      }>("/api/v1/studio/drama-metrics/v2/fetch-hongguo", {
        method: "POST",
        body: {
          dramaId: target?.id || "",
          group: hgGroup.trim() || "连载主力剧",
          title: hgTitle.trim() || extractTitleFromCommand(hgShareUrl),
          season: hgSeason ? Number(hgSeason) : 0,
          shareUrl: cleanShare,
          reservationUrl: cleanResv,
          date: todayStr(),
          saveSnapshot: true,
        },
      });
      setHongguoOpen(false);
      setHongguoTargetDrama(null);
      await req.reload({ silent: true });
      if (res.drama?.id) setSelectedId(res.drama.id);
      const f = res.fetched || {};
      toast.success(
        `红果页面精准实采成功：《${f.title || res.drama?.title || "剧集"}》热度 ${fmtMetricNum(f.heat)} · 收藏 ${fmtMetricNum(
          f.favorites
        )} · 预约 ${fmtMetricNum(f.reservations)}`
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
          shareLink: extractShareUrl(mShareLink),
          reservationUrl: extractShareUrl(mResvUrl),
        },
      });
      setMetaOpen(false);
      toast.success("上线日期、30 天续期日与红果链接已保存");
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
      const str = v.trim();
      return str === "" ? undefined : Number(str);
    };
    const resvVal = parseOpt(fResv);
    const cleanedShareLink = extractShareUrl(fShareLink);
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
          shareLink: cleanedShareLink || undefined,
        },
      });
      if (cleanedShareLink && res.drama?.id) {
        try {
          await api("/api/v1/studio/drama-metrics/v2/meta", {
            method: "POST",
            body: {
              dramaId: res.drama.id,
              releaseDate: res.drama.releaseDate || "",
              renewalDate: res.drama.renewalDate || "",
              shareLink: cleanedShareLink,
              reservationUrl: res.drama.reservationUrl || "",
            },
          });
        } catch {
          // ignore if v1 endpoint already persisted shareLink
        }
      }
      setAddOpen(false);
      await req.reload({ silent: true });
      if (res.drama?.id) setSelectedId(res.drama.id);
      toast.success(res.createdNew ? "新剧已入队并记录真实快照" : "已同日去重合并更新快照");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSubmitting(false);
    }
  }

  async function handleBatchImport() {
    if (!rawText.trim()) {
      toast.warning("请粘贴要解析的真实日报文本或 CSV 内容");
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

  const snapRows: EnrichedSnapshotRow[] = useMemo(() => {
    const asc = activeDrama?.snapshots || [];
    const enriched: EnrichedSnapshotRow[] = asc.map((snap, idx) => {
      const prev = idx > 0 ? asc[idx - 1] : undefined;
      return {
        ...snap,
        hasPrev: Boolean(prev),
        prevHeat: prev?.heat,
        prevFavorites: prev?.favorites,
        prevPlayCount: prev?.playCount,
      };
    });
    return enriched.reverse();
  }, [activeDrama]);

  const columns: Column<EnrichedSnapshotRow>[] = useMemo(
    () => [
      {
        key: "date",
        title: "采集日期 / 时间",
        sortValue: (r) => r.date,
        render: (r) => (
          <div className="hh-col">
            <span className={ws.mono}>{r.date}</span>
            {(r.fetchedAt || r.updatedAt) && (
              <span className="hh-xs hh-subtle">{formatFetchTimestamp(r.fetchedAt || r.updatedAt, r.date)}</span>
            )}
          </div>
        ),
      },
      {
        key: "heat",
        title: "今日热度 & 较昨日涨跌",
        numeric: true,
        sortValue: (r) => Number(r.heat || 0),
        render: (r) => (
          <div className="hh-col" style={{ alignItems: "flex-end" }}>
            <span className={`${ws.mono} hh-strong`}>{fmtMetricNum(r.heat)}</span>
            {renderDelta(r.heat, r.prevHeat, r.hasPrev)}
          </div>
        ),
      },
      {
        key: "favorites",
        title: "累计收藏量 & 涨跌",
        numeric: true,
        sortValue: (r) => Number(r.favorites || 0),
        render: (r) => (
          <div className="hh-col" style={{ alignItems: "flex-end" }}>
            <span className={ws.mono}>{fmtMetricNum(r.favorites)}</span>
            {renderDelta(r.favorites, r.prevFavorites, r.hasPrev)}
          </div>
        ),
      },
      {
        key: "playCount",
        title: "播放量 & 涨跌",
        numeric: true,
        sortValue: (r) => Number(r.playCount || 0),
        render: (r) => (
          <div className="hh-col" style={{ alignItems: "flex-end" }}>
            <span className={ws.mono}>{fmtMetricNum(r.playCount)}</span>
            {renderDelta(r.playCount, r.prevPlayCount, r.hasPrev)}
          </div>
        ),
      },
      {
        key: "rankLabel",
        title: "数据来源与榜单",
        render: (r) => (
          <span className="hh-row hh-gap-1 hh-row-wrap">
            {r.sourcePlatform ? (
              <Badge tone="neutral">{r.sourcePlatform}</Badge>
            ) : (
              <Badge tone="neutral">{activeDrama?.sourcePlatform || "公开实采/台账"}</Badge>
            )}
            {r.rankLabel ? <Badge tone="accent">{r.rankLabel}</Badge> : null}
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
    [activeDrama?.sourcePlatform]
  );

  return (
    <Page className={ws.cq}>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="实时多源公开数据检测（红果短剧 / 抖音公开热度 / 官方分享页 _ROUTER_DATA 精准直采），严禁伪造数据，网络未披露如实标注"
        badge={
          <Badge tone="success" icon={<ShieldCheck size={12} />}>
            真数据多源实采 · 零假数据伪造
          </Badge>
        }
        actions={
          <>
            <Button icon={<RefreshCw />} onClick={() => req.reload()}>
              刷新列表
            </Button>
            <Button
              variant="soft"
              icon={<Radar />}
              loading={collectingAll}
              disabled={dramas.length === 0}
              onClick={() => void handleCollectAllDramas()}
            >
              全量重测真实数据
            </Button>
            <Button icon={<Upload />} onClick={() => setImportOpen(true)}>
              批量导入日报
            </Button>
            <Button icon={<Download />} loading={exporting} onClick={handleExportCsv}>
              导出 CSV
            </Button>
            <Button icon={<Plus />} onClick={() => openAddModal()}>
              手动补录快照
            </Button>
          </>
        }
      />

      <div className={ws.sectionGap}>
        {/* 顶部置顶双通道真实数据快速检测栏 */}
        <div className={s.quickCollectGrid}>
          <div className={s.quickCollectCard}>
            <div className={s.quickCollectHeader}>
              <span className={s.quickCollectTitle}>
                <Radar size={15} />
                无链接全网实采（红果/抖音公开热度）
              </span>
              <Badge tone="accent">免链接输入剧名即测</Badge>
            </div>
            <div className={s.quickCollectHint}>
              直接输入剧名即可检索红果热榜、抖音话题与全网公开披露的今日热度、累计收藏量与播放量，并自动计算较昨日涨跌。
            </div>
            <div className={s.quickInputRow}>
              <div className={s.quickTitleInput}>
                <Input
                  size="sm"
                  value={quickTitle}
                  onChange={(e) => setQuickTitle(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") void handleQuickNoLinkCollect();
                  }}
                  placeholder="输入在播短剧名称，回车一键实采…"
                />
              </div>
              <div className={s.quickSeasonInput}>
                <Input
                  size="sm"
                  type="number"
                  min={1}
                  value={quickSeason}
                  onChange={(e) => setQuickSeason(e.target.value)}
                  title="季数"
                  placeholder="第1季"
                />
              </div>
              <div className={s.quickGroupInput}>
                <Input
                  size="sm"
                  value={quickGroup}
                  onChange={(e) => setQuickGroup(e.target.value)}
                  placeholder="归属分组"
                />
              </div>
              <Button
                size="sm"
                variant="primary"
                icon={<Radar size={13} />}
                loading={searchingLive && !detectingDramaId}
                onClick={() => void handleQuickNoLinkCollect()}
              >
                立即检测真实数据
              </Button>
            </div>
          </div>

          <div className={clsx(s.quickCollectCard, s.quickCollectCardAlt)}>
            <div className={s.quickCollectHeader}>
              <span className={s.quickCollectTitle}>
                <CloudDownload size={15} />
                粘贴红果分享链接/口令精准检测
              </span>
              <Badge tone="success">官方页 _ROUTER_DATA 直采</Badge>
            </div>
            <div className={s.quickCollectHint}>
              支持直接粘贴红果 App 复制出来的整段分享口令或 `novelquickapp.com / hongguoduanju.com` 链接，自动提取真实热度、收藏与预约数。
            </div>
            <div className={s.quickInputRow}>
              <div className={s.quickTitleInput}>
                <Input
                  size="sm"
                  value={quickCommand}
                  onChange={(e) => setQuickCommand(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") void handleQuickHongguoDetect();
                  }}
                  placeholder="粘贴红果分享链接或整段分享口令文本…"
                />
              </div>
              <Button
                size="sm"
                variant="primary"
                icon={<CloudDownload size={13} />}
                loading={fetchingHg && !hongguoOpen}
                onClick={() => void handleQuickHongguoDetect()}
              >
                精准抓取真实数据
              </Button>
              <Button size="sm" variant="ghost" onClick={() => openHongguoModal(activeDrama || undefined)}>
                高级绑定
              </Button>
            </div>
          </div>
        </div>

        {/* 汇总指标 */}
        <div className={ws.statGrid}>
          <StatCard label="在测剧目总数" value={summary.count} unit="部" icon={<TrendingUp />} />
          <StatCard label="最高今日热度" value={fmtMetricNum(summary.heatMax)} icon={<Flame />} />
          <StatCard label="最新累计收藏合计" value={fmtMetricNum(summary.favSum)} icon={<Bookmark />} />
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
          <SearchInput size="sm" style={{ width: 240 }} value={search} onChange={setSearch} placeholder="按剧名、季数或数据来源筛选…" />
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
              title="当前还没有在测剧集数据"
              description="在上方直接输入剧名执行「无链接全网实采」，或粘贴红果分享链接/口令一键采集真实公开数据"
              action={
                <div className="hh-row hh-gap-2">
                  <Button variant="primary" icon={<Radar />} onClick={() => openSearchCollectModal()}>
                    无链接全网实采
                  </Button>
                  <Button variant="soft" icon={<CloudDownload />} onClick={() => openHongguoModal()}>
                    粘贴红果分享链接
                  </Button>
                </div>
              }
            />
          </Panel>
        ) : (
          <>
            <div className={s.dramaGrid}>
              {filtered.map((d) => {
                const snaps = d.snapshots || [];
                const last = snaps[snaps.length - 1] || null;
                const prev = snaps.length >= 2 ? snaps[snaps.length - 2] : null;
                const hasPrev = Boolean(prev);
                const hasMetrics = hasAnyPublicMetric(last);
                const selected = d.id === selectedId;
                const rankText = d.rankLabel || last?.rankLabel;
                const srcText = last?.sourcePlatform || d.sourcePlatform || (d.shareLink ? "红果绑定页" : "");
                const fetchTimeText = formatFetchTimestamp(last?.fetchedAt || last?.updatedAt || d.fetchedAt || d.updatedAt, last?.date);
                const isDetectingThis = detectingDramaId === d.id;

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

                    {hasMetrics && last ? (
                      <div className={s.metricStrip}>
                        <div className={s.metricCell}>
                          <div className={s.metricLabel}>今日热度</div>
                          <div className={s.metricVal}>{fmtMetricNum(last.heat)}</div>
                          {renderDelta(last.heat, prev?.heat, hasPrev)}
                        </div>
                        <div className={s.metricCell}>
                          <div className={s.metricLabel}>累计收藏量</div>
                          <div className={s.metricVal}>{fmtMetricNum(last.favorites)}</div>
                          {renderDelta(last.favorites, prev?.favorites, hasPrev)}
                        </div>
                        <div className={s.metricCell}>
                          <div className={s.metricLabel}>播放量</div>
                          <div className={s.metricVal}>{fmtMetricNum(last.playCount)}</div>
                          {renderDelta(last.playCount, prev?.playCount, hasPrev)}
                        </div>
                      </div>
                    ) : (
                      <div className={s.emptyCollectBox} onClick={(e) => e.stopPropagation()}>
                        <div className={s.emptyCollectHint}>
                          {snaps.length === 0
                            ? "刚登记入库，尚未执行全网实采检测。"
                            : "暂未检索到红果/抖音公开榜单披露数据，可一键重测或绑定红果分享链接精准直采。"}
                        </div>
                        <div className="hh-row hh-gap-2 hh-row-wrap">
                          <Button
                            size="sm"
                            variant="soft"
                            icon={<ExternalLink size={12} />}
                            onClick={() => window.open(resolveMetricsDramaUrl(d), "_blank", "noopener,noreferrer")}
                            title={d.shareLink ? `打开绑定原剧：${d.shareLink}` : `一键检索并直达《${d.title}》原剧视频`}
                          >
                            直达短剧 ↗
                          </Button>
                          <Button
                            size="sm"
                            variant="primary"
                            icon={<Radar size={12} />}
                            loading={isDetectingThis}
                            onClick={() => void handleSearchCollect(d)}
                          >
                            立即检测真实数据
                          </Button>
                          <Button
                            size="sm"
                            variant="soft"
                            icon={<Link2 size={12} />}
                            onClick={() => openHongguoModal(d)}
                          >
                            粘贴红果分享链接绑定
                          </Button>
                        </div>
                      </div>
                    )}

                    <div className={s.cardSourceBar}>
                      <span>来源：{srcText || "待实采核验"}</span>
                      <span>采集时间：{fetchTimeText}</span>
                    </div>

                    {hasMetrics && (
                      <div className={s.cardQuickActions} onClick={(e) => e.stopPropagation()}>
                        <Button
                          size="sm"
                          variant="soft"
                          icon={<ExternalLink size={12} />}
                          onClick={() => window.open(resolveMetricsDramaUrl(d), "_blank", "noopener,noreferrer")}
                          title={d.shareLink ? `打开绑定原剧：${d.shareLink}` : `一键检索并直达《${d.title}》原剧视频`}
                        >
                          直达短剧 ↗
                        </Button>
                        <Button
                          size="sm"
                          variant="ghost"
                          icon={<Radar size={12} />}
                          loading={isDetectingThis}
                          onClick={() => void handleSearchCollect(d)}
                        >
                          立即检测真实数据
                        </Button>
                        <Button
                          size="sm"
                          variant="ghost"
                          icon={<Link2 size={12} />}
                          onClick={() => openHongguoModal(d)}
                        >
                          {d.shareLink ? "更新短剧链接" : "粘贴红果分享链接绑定"}
                        </Button>
                      </div>
                    )}
                  </div>
                );
              })}
            </div>

            {/* 选中剧集趋势图与台账 */}
            {activeDrama && (
              <Panel
                title={`《${activeDrama.title}》第 ${activeDrama.season} 季 · 历史趋势与真数据快照明细`}
                icon={<TrendingUp />}
                subtitle={`${activeDrama.group} · 来源：${activeDrama.sourcePlatform || "多源公开实采"}${
                  activeDrama.rankLabel ? ` · ${activeDrama.rankLabel}` : ""
                } · 累计 ${activeDrama.snapshots.length} 天实采记录`}
                actions={
                  <div className="hh-row hh-gap-2 hh-row-wrap">
                    <Segmented<MetricSeries>
                      value={series}
                      onChange={setSeries}
                      items={[
                        { value: "heat", label: "今日热度" },
                        { value: "favorites", label: "累计收藏" },
                        { value: "playCount", label: "播放量" },
                        { value: "reservations", label: "预约数" },
                      ]}
                    />
                    <Button
                      size="sm"
                      variant="soft"
                      icon={<ExternalLink size={13} />}
                      onClick={() => window.open(resolveMetricsDramaUrl(activeDrama), "_blank", "noopener,noreferrer")}
                    >
                      直达短剧 ↗
                    </Button>
                    <Button
                      size="sm"
                      variant="primary"
                      icon={<Radar />}
                      loading={detectingDramaId === activeDrama.id}
                      onClick={() => void handleSearchCollect(activeDrama)}
                    >
                      立即检测真实数据
                    </Button>
                    <Button size="sm" variant="soft" icon={<CloudDownload />} onClick={() => openHongguoModal(activeDrama)}>
                      粘贴红果分享链接绑定
                    </Button>
                    <Button size="sm" icon={<CalendarClock />} onClick={() => openMetaModal(activeDrama)}>
                      续期与链接设置
                    </Button>
                    <Button size="sm" variant="ghost" icon={<Plus />} onClick={() => openAddModal(activeDrama)}>
                      补录快照
                    </Button>
                  </div>
                }
              >
                <div className={ws.sectionGap}>
                  {activeDrama.lastFetchError && (
                    <Badge tone="warning">上次实采网络提示：{activeDrama.lastFetchError}</Badge>
                  )}
                  <DramaTrendChart snaps={activeDrama.snapshots || []} series={series} />
                  <Table
                    columns={columns}
                    data={snapRows}
                    rowKey={(r) => r.date}
                    compact
                    maxHeight={340}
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
        title="无链接全网实采（红果/抖音公开热度）"
        description="输入剧名自动多平台检索公开披露的今日热度、累计收藏量、播放量与榜单排名并写入快照"
        icon={<Radar />}
        size="md"
        footer={
          <>
            <Button onClick={() => setSearchCollectOpen(false)}>取消</Button>
            <Button variant="primary" loading={searchingLive} onClick={() => void handleSearchCollect()}>
              立即检测真实数据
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
                placeholder="输入在播短剧完整剧名"
              />
            </Field>
            <Field label="季数">
              <Input type="number" min={1} value={scSeason} onChange={(e) => setScSeason(e.target.value)} />
            </Field>
            <Field label="归属分组">
              <Input value={scGroup} onChange={(e) => setScGroup(e.target.value)} placeholder="连载主力剧" />
            </Field>
            <Field label="短剧直达链接（可选）">
              <Input value={scShareUrl} onChange={(e) => setScShareUrl(e.target.value)} placeholder="红果/抖音链接，无链接可留空" />
            </Field>
          </FormGrid>
        </div>
      </Dialog>

      {/* 红果公开页面 _ROUTER_DATA 真实采集弹窗 */}
      <Dialog
        open={hongguoOpen}
        onClose={() => {
          setHongguoOpen(false);
          setHongguoTargetDrama(null);
        }}
        title={
          hongguoTargetDrama
            ? `粘贴红果分享链接绑定 · 《${hongguoTargetDrama.title}》`
            : "粘贴红果分享链接/口令精准检测 (_ROUTER_DATA)"
        }
        description="仅访问 novelquickapp.com / hongguoduanju.com / fanqienovel.com 官方域名（SSRF 白名单），网络未披露如实回退不伪造数据"
        icon={<CloudDownload />}
        size="md"
        footer={
          <>
            <Button
              onClick={() => {
                setHongguoOpen(false);
                setHongguoTargetDrama(null);
              }}
            >
              取消
            </Button>
            <Button variant="primary" loading={fetchingHg} onClick={handleFetchHongguo}>
              立即抓取真实数据并入账
            </Button>
          </>
        }
      >
        <div className="hh-col hh-gap-3">
          <Field label="红果剧集分享链接或口令" required hint="支持直接粘贴整段分享口令，自动提取 novelquickapp.com / hongguoduanju.com 链接">
            <Input
              autoFocus
              value={hgShareUrl}
              onChange={(e) => setHgShareUrl(e.target.value)}
              placeholder="粘贴红果 App 分享口令或 http/https 链接…"
            />
          </Field>
          <Field label="下一季预约分享链接（可选）" hint="若需同步抓取真实预约人数，粘贴红果预约页分享链接">
            <Input
              value={hgResvUrl}
              onChange={(e) => setHgResvUrl(e.target.value)}
              placeholder="粘贴红果预约页链接（可选）"
            />
          </Field>
          <FormGrid cols={3}>
            <Field label="归属分组">
              <Input value={hgGroup} onChange={(e) => setHgGroup(e.target.value)} placeholder="连载主力剧" />
            </Field>
            <Field label="指定剧名（可选）">
              <Input value={hgTitle} onChange={(e) => setHgTitle(e.target.value)} placeholder="留空由官方页自动解析" />
            </Field>
            <Field label="季数（可选）">
              <Input type="number" min={1} value={hgSeason} onChange={(e) => setHgSeason(e.target.value)} placeholder="自动解析" />
            </Field>
          </FormGrid>
        </div>
      </Dialog>

      {/* 剧目上线日 / 30 天版权续期日 / 短剧直达链接配置弹窗 */}
      <Dialog
        open={metaOpen}
        onClose={() => setMetaOpen(false)}
        title="配置剧集续期日与短剧直达链接"
        description="设置版权/投放续期到期日后，系统将在到期前 30 天自动置顶预警；绑定短剧直达链接后点击「直达短剧 ↗」直接打开原剧"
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
          <Field label="短剧直达链接（红果 / 抖音 / TikTok 官方原剧链接）" className="hh-span-all">
            <Input value={mShareLink} onChange={(e) => setMShareLink(e.target.value)} placeholder="粘贴红果、抖音或 TikTok 原剧分享链接" />
          </Field>
          <Field label="红果下一季预约链接" className="hh-span-all">
            <Input value={mResvUrl} onChange={(e) => setMResvUrl(e.target.value)} placeholder="粘贴红果下一季预约链接" />
          </Field>
        </FormGrid>
      </Dialog>

      {/* 单条快照登记弹窗 */}
      <Dialog
        open={addOpen}
        onClose={() => setAddOpen(false)}
        title="手动补录真实每日快照"
        description="按「完整剧名 + 季数」同日自动去重合并，仅用于人工补录已核验后台数据"
        icon={<Plus />}
        size="md"
        footer={
          <>
            <Button onClick={() => setAddOpen(false)}>取消</Button>
            <Button variant="primary" loading={submitting} onClick={handleSaveSingle}>
              保存真实快照
            </Button>
          </>
        }
      >
        <FormGrid cols={2}>
          <Field label="完整剧名" required>
            <Input value={fTitle} onChange={(e) => setFTitle(e.target.value)} placeholder="填写完整剧名" />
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
          <Field label="累计收藏量" hint="留空则保持原采集值">
            <Input type="number" value={fFav} onChange={(e) => setFFav(e.target.value)} placeholder="填写已核验整数" />
          </Field>
          <Field label="今日热度" hint="留空则保持原采集值">
            <Input type="number" value={fHeat} onChange={(e) => setFHeat(e.target.value)} placeholder="填写已核验整数" />
          </Field>
          <Field label="预约数" hint="留空默认记 0 并标注「未核验」" className="hh-span-all">
            <Input type="number" value={fResv} onChange={(e) => setFResv(e.target.value)} placeholder="填写已核验整数" />
          </Field>
          <Field label="短剧直达链接（红果 / 抖音 / TikTok 原剧链接，可选）" className="hh-span-all">
            <Input
              value={fShareLink}
              onChange={(e) => setFShareLink(e.target.value)}
              placeholder="粘贴 https:// 原剧链接，留空也可通过「直达短剧 ↗」一键检索打开"
            />
          </Field>
        </FormGrid>
      </Dialog>

      {/* 批量文本 / CSV 导入弹窗 */}
      <Dialog
        open={importOpen}
        onClose={() => setImportOpen(false)}
        title="真实日报文本 / CSV 批量解析导入"
        description="自动识别自然日报文本与标准 CSV，按「完整剧名 + 季数」同日合并入库"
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
          label="粘贴真实日报文本或 CSV"
          hint="支持格式：每行一条「剧名 第X季 收藏xxx 热度xxx」或 CSV「日期,剧名,季数,收藏,热度,预约」"
        >
          <Textarea
            rows={7}
            mono
            value={rawText}
            onChange={(e) => setRawText(e.target.value)}
            placeholder={"在此粘贴从投放后台或发行群导出的真实日报文本 / CSV 行…"}
          />
        </Field>
      </Dialog>
    </Page>
  );
}
