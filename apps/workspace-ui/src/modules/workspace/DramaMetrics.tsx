import { useEffect, useMemo, useState } from "react";
import {
  Bookmark,
  CalendarClock,
  Download,
  Flame,
  Plus,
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
  reservations?: number | null;
  reservationUnverified?: boolean;
}

interface DramaEntry {
  id: string;
  group: string;
  title: string;
  season: number;
  snapshots: DramaSnapshot[];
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

function DramaTrendChart({ snaps, series }: { snaps: DramaSnapshot[]; series: MetricSeries }) {
  if (!snaps.length) {
    return <EmptyState compact title="暂无历史趋势点" description="登记或导入每日快照后自动生成趋势曲线" />;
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
        {/* 水平参考网格 */}
        {ticks.map((t, i) => (
          <g key={i}>
            <line
              x1={padL}
              y1={t.y}
              x2={W - padR}
              y2={t.y}
              stroke="var(--border)"
              strokeDasharray="3 3"
            />
            <text x={padL - 8} y={t.y + 4} fontSize="11" fill="var(--text-3)" textAnchor="end">
              {t.label}
            </text>
          </g>
        ))}

        {/* 面积填充 */}
        {areaPath && <path d={areaPath} fill={color} fillOpacity="0.12" />}

        {/* 折线 */}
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

        {/* 数据节点与标签 */}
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
    const res = await api<{ dramas: DramaEntry[] }>(`/api/v1/studio/drama-metrics${qs({ group })}`);
    return res.dramas || [];
  }, [group]);

  const dramas = req.data || [];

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

  // 汇总统计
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
      toast.success("日报 CSV 已导出");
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
        description="按「完整剧名 + 季数」去重追踪红果收藏、热度与预约变化趋势，历史快照永久留档"
        badge={
          <Badge tone="success" icon={<ShieldCheck size={12} />}>
            未核验播放量默认隐藏
          </Badge>
        }
        actions={
          <>
            <Button icon={<RefreshCw />} onClick={() => req.reload()}>
              刷新
            </Button>
            <Button icon={<Upload />} onClick={() => setImportOpen(true)}>
              批量导入
            </Button>
            <Button icon={<Download />} loading={exporting} onClick={handleExportCsv}>
              导出 CSV
            </Button>
            <Button variant="primary" icon={<Plus />} onClick={() => openAddModal()}>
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
          <StatCard label="最新合计预约" value={fmtMetricNum(summary.resvSum)} icon={<CalendarClock />} />
        </div>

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
              description="点击「登记快照」或「批量导入」记录红果收藏、热度与预约数据"
              action={
                <Button variant="primary" icon={<Plus />} onClick={() => openAddModal()}>
                  登记首条快照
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
                      <Badge tone={selected ? "accent" : "neutral"}>{d.group}</Badge>
                    </div>
                    <div className={s.metricStrip}>
                      <div>
                        <div className={s.metricLabel}>收藏</div>
                        <div className={s.metricVal}>{fmtMetricNum(last.favorites)}</div>
                      </div>
                      <div>
                        <div className={s.metricLabel}>热度</div>
                        <div className={s.metricVal}>{fmtMetricNum(last.heat)}</div>
                      </div>
                      <div>
                        <div className={s.metricLabel}>预约</div>
                        <div className={s.metricVal}>
                          {fmtMetricNum(last.reservations, last.reservationUnverified)}
                        </div>
                      </div>
                    </div>
                    <div className="hh-between hh-row hh-xs hh-subtle">
                      <span>最新：{last.date || "—"}</span>
                      <span>累计 {snaps.length} 天</span>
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
                subtitle={`${activeDrama.group} · 共 ${activeDrama.snapshots.length} 天记录`}
                actions={
                  <div className="hh-row hh-gap-2">
                    <Segmented<MetricSeries>
                      value={series}
                      onChange={setSeries}
                      items={[
                        { value: "heat", label: "热度" },
                        { value: "favorites", label: "收藏" },
                        { value: "reservations", label: "预约" },
                      ]}
                    />
                    <Button size="sm" variant="soft" icon={<Plus />} onClick={() => openAddModal(activeDrama)}>
                      补录快照
                    </Button>
                  </div>
                }
              >
                <div className={ws.sectionGap}>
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
