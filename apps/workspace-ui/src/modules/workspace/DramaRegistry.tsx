import { useConn as useReportConn } from "@/core/conn";
import { useMemo, useState } from "react";
import {
  AlertTriangle,
  CheckCircle2,
  ClipboardList,
  Clapperboard,
  Pencil,
  Plus,
  Radar,
  RefreshCw,
  Trash2,
} from "lucide-react";
import { ApiError, api, errMsg, qs } from "@/core/api";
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
  IconButton,
  Input,
  LoadingBlock,
  Page,
  PageHeader,
  Panel,
  Progress,
  SearchInput,
  Segmented,
  Select,
  StatCard,
  Table,
  Textarea,
  Toolbar,
  toast,
  type Column,
} from "@/ui";
import { fmtMetricNum, todayStr } from "./shared";
import ws from "./ws.module.css";

interface DramaRegistryItem {
  id: string;
  title: string;
  season: number;
  totalEpisodes: number;
  deliveredEpisodes: number;
  assetArtist: string;
  animator: string;
  reviewer: string;
  stage: "pending" | "roughcut" | "review" | "completed" | string;
  stageLabel?: string;
  dueDate: string;
  isOverdue: boolean;
  shareLink?: string;
  sourceUrl?: string;
  notes?: string;
  updatedAt?: string;
}

interface LiveMetricBrief {
  registryId?: string;
  title: string;
  season: number;
  heat?: number | null;
  playCount?: number | null;
  rankLabel?: string;
  sourcePlatform?: string;
  shareLink?: string;
}

function extractFirstHttpUrl(raw?: string): string {
  const txt = String(raw || "").trim();
  if (!txt) return "";
  const m = txt.match(/https?:\/\/[^\s"'<>，。；！）)】\]]+/i);
  return m ? m[0].replace(/[.,;!?]+$/, "") : "";
}

function resolveRegistryDramaUrl(r: DramaRegistryItem, m?: LiveMetricBrief): string {
  const direct =
    extractFirstHttpUrl(r.shareLink) ||
    extractFirstHttpUrl(r.sourceUrl) ||
    extractFirstHttpUrl(m?.shareLink) ||
    extractFirstHttpUrl(r.notes);
  if (direct) return direct;
  const cleanTitle = (r.title || "").replace(/[《》]/g, "").trim();
  if (/tiktok/i.test(`${m?.sourcePlatform || ""} ${r.notes || ""}`)) {
    return `https://www.tiktok.com/search/video?q=${encodeURIComponent(cleanTitle)}`;
  }
  return `https://www.douyin.com/search/${encodeURIComponent(`${cleanTitle} 短剧`)}?type=video`;
}

const STAGE_OPTIONS = [
  { value: "pending", label: "待制作" },
  { value: "roughcut", label: "粗剪中" },
  { value: "review", label: "审片中" },
  { value: "completed", label: "已成片" },
];

export default function DramaRegistry(props: ToolPageProps) {
  const account = useReportConn((s) => s.user?.id || s.token);
  return <PersonalReport key={account} {...props} />;
}

function PersonalReport({ tool }: ToolPageProps) {
  const [stageFilter, setStageFilter] = useState("all");
  const [overdueOnly, setOverdueOnly] = useState(false);
  const [search, setSearch] = useState("");
  const [busyId, setBusyId] = useState("");
  const [collectingId, setCollectingId] = useState("");
  const [collectingAll, setCollectingAll] = useState(false);

  // 立项 / 编辑弹窗
  const [dialogOpen, setDialogOpen] = useState(false);
  const [editingItem, setEditingItem] = useState<DramaRegistryItem | null>(null);
  const [fTitle, setFTitle] = useState("");
  const [fSeason, setFSeason] = useState("1");
  const [fTotalEp, setFTotalEp] = useState("80");
  const [fDeliveredEp, setFDeliveredEp] = useState("0");
  const [fAsset, setFAsset] = useState("");
  const [fAnimator, setFAnimator] = useState("");
  const [fReviewer, setFReviewer] = useState("");
  const [fDueDate, setFDueDate] = useState(() => todayStr(7));
  const [fStage, setFStage] = useState("pending");
  const [fShareLink, setFShareLink] = useState("");
  const [fNotes, setFNotes] = useState("");
  const [saving, setSaving] = useState(false);

  // 删除确认弹窗（支持勾选是否同步删除无链接全网实采数据）
  const [deleteTarget, setDeleteTarget] = useState<DramaRegistryItem | null>(null);
  const [syncDeleteMetrics, setSyncDeleteMetrics] = useState(true);
  const [deleting, setDeleting] = useState(false);

  const req = useAsync(async () => {
    const [res, dash] = await Promise.all([
      api<{ items: DramaRegistryItem[] }>(
        `/api/v1/studio/drama-registry${qs({ stage: stageFilter, overdue: overdueOnly ? "1" : "0" })}`
      ),
      api<{ myDramas?: LiveMetricBrief[] }>("/api/v1/studio/home-dashboard?reports=1").catch(() => ({ myDramas: [] })),
    ]);
    return {
      items: res.items || [],
      metrics: dash.myDramas || [],
    };
  }, [stageFilter, overdueOnly]);

  const items = req.data?.items || [];
  const metricMap = useMemo(() => {
    const map = new Map<string, LiveMetricBrief>();
    for (const m of req.data?.metrics || []) {
      if (m.registryId) map.set(`id:${m.registryId}`, m);
      map.set(`t:${m.title.trim().toLowerCase()}:${m.season || 1}`, m);
    }
    return map;
  }, [req.data?.metrics]);

  const getLiveMetric = (r: DramaRegistryItem) =>
    metricMap.get(`id:${r.id}`) || metricMap.get(`t:${r.title.trim().toLowerCase()}:${r.season || 1}`);

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return items;
    return items.filter((it) =>
      `${it.title} 第${it.season}季 ${it.assetArtist} ${it.animator} ${it.reviewer} ${it.notes || ""}`
        .toLowerCase()
        .includes(q)
    );
  }, [items, search]);

  const stats = useMemo(() => {
    let inProgress = 0;
    let completed = 0;
    let overdue = 0;
    for (const it of items) {
      if (it.stage === "completed") completed++;
      else inProgress++;
      if (it.isOverdue) overdue++;
    }
    return { total: items.length, inProgress, completed, overdue };
  }, [items]);

  function openCreateDialog() {
    setEditingItem(null);
    setFTitle("");
    setFSeason("1");
    setFTotalEp("80");
    setFDeliveredEp("0");
    setFAsset("");
    setFAnimator("");
    setFReviewer("");
    setFDueDate(todayStr(7));
    setFStage("pending");
    setFShareLink("");
    setFNotes("");
    setDialogOpen(true);
  }

  function openEditDialog(it: DramaRegistryItem) {
    setEditingItem(it);
    setFTitle(it.title);
    setFSeason(String(it.season || 1));
    setFTotalEp(String(it.totalEpisodes || 80));
    setFDeliveredEp(String(it.deliveredEpisodes || 0));
    setFAsset(it.assetArtist || "");
    setFAnimator(it.animator || "");
    setFReviewer(it.reviewer || "");
    setFDueDate(it.dueDate || todayStr(7));
    setFStage(it.stage || "pending");
    setFShareLink(it.shareLink || it.sourceUrl || extractFirstHttpUrl(it.notes));
    setFNotes(it.notes || "");
    setDialogOpen(true);
  }

  function openDeleteConfirm(it: DramaRegistryItem) {
    setDeleteTarget(it);
    setSyncDeleteMetrics(true);
  }

  async function handleConfirmDelete() {
    if (!deleteTarget) return;
    const target = deleteTarget;
    const deleteMetricsFlag = syncDeleteMetrics ? "true" : "false";
    setDeleting(true);
    try {
      let deletedPrimary = false;
      try {
        await api(
          `/api/v1/studio/dramas/${encodeURIComponent(target.id)}${qs({
            deleteMetrics: deleteMetricsFlag,
            title: target.title,
            season: target.season || 1,
          })}`,
          { method: "DELETE" }
        );
        deletedPrimary = true;
      } catch (primaryErr) {
        const st = primaryErr instanceof ApiError ? primaryErr.status : 0;
        if (st === 404 || st === 405) {
          // Fallback to /api/v1/studio/drama-registry delete endpoint + optional drama-metrics cleanup
          await api(
            `/api/v1/studio/drama-registry${qs({
              id: target.id,
              deleteMetrics: deleteMetricsFlag,
            })}`,
            {
              method: "DELETE",
              body: {
                id: target.id,
                title: target.title,
                season: target.season || 1,
                deleteMetrics: syncDeleteMetrics,
              },
            }
          );
          if (syncDeleteMetrics) {
            await api(
              `/api/v1/studio/drama-metrics${qs({
                registryId: target.id,
                title: target.title,
                season: target.season || 1,
              })}`,
              {
                method: "DELETE",
                body: {
                  registryId: target.id,
                  title: target.title,
                  season: target.season || 1,
                },
              }
            ).catch(() => undefined);
          }
          deletedPrimary = true;
        } else {
          throw primaryErr;
        }
      }

      if (deletedPrimary && syncDeleteMetrics) {
        // Also ensure /api/v1/studio/drama-metrics has no residual matching record if stored under separate ID
        const metricsList = await api<{ dramas?: Array<{ id: string; title: string; season: number }> }>(
          "/api/v1/studio/drama-metrics"
        ).catch(() => ({ dramas: [] }));
        const normTitle = target.title.trim().toLowerCase();
        const matchingMetrics = (metricsList.dramas || []).filter(
          (m) => m.title.trim().toLowerCase() === normTitle && (m.season || 1) === (target.season || 1)
        );
        for (const m of matchingMetrics) {
          await api(`/api/v1/studio/drama-metrics${qs({ id: m.id, dramaId: m.id })}`, {
            method: "DELETE",
            body: { id: m.id, dramaId: m.id, title: m.title, season: m.season },
          }).catch(() => undefined);
        }
      }

      setDeleteTarget(null);
      if (editingItem?.id === target.id) {
        setDialogOpen(false);
        setEditingItem(null);
      }
      await req.reload({ silent: true });
      toast.success(
        syncDeleteMetrics
          ? `已删除剧集《${target.title}》并同步清理「剧集数据日报」同名监测记录`
          : `已从协作台账删除剧集《${target.title}》（已保留数据日报监测记录）`
      );
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setDeleting(false);
    }
  }

  async function handleSubmitDialog() {
    if (!fTitle.trim()) {
      toast.warning("请填写剧集项目名称");
      return;
    }
    const cleanUrl = extractFirstHttpUrl(fShareLink) || fShareLink.trim();
    setSaving(true);
    try {
      await api("/api/v1/studio/drama-registry", {
        method: "POST",
        body: {
          ...(editingItem ? { id: editingItem.id } : {}),
          title: fTitle.trim(),
          season: Math.max(1, Number(fSeason || 1)),
          totalEpisodes: Math.max(1, Number(fTotalEp || 80)),
          deliveredEpisodes: Math.max(0, Number(fDeliveredEp || 0)),
          assetArtist: fAsset.trim(),
          animator: fAnimator.trim(),
          reviewer: fReviewer.trim(),
          dueDate: fDueDate,
          stage: fStage,
          shareLink: cleanUrl,
          sourceUrl: cleanUrl,
          notes: fNotes.trim(),
        },
      });
      setDialogOpen(false);
      toast.success(editingItem ? "剧集台账已更新" : "新剧立项已登记");
      await req.reload({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSaving(false);
    }
  }

  async function handleQuickUpdate(it: DramaRegistryItem, patch: Partial<DramaRegistryItem>, okMsg: string) {
    setBusyId(it.id);
    try {
      await api("/api/v1/studio/drama-registry", {
        method: "POST",
        body: { ...it, ...patch },
      });
      toast.success(okMsg);
      await req.reload({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setBusyId("");
    }
  }

  async function handleCollectRow(it: DramaRegistryItem) {
    setCollectingId(it.id);
    try {
      const res = await api<{
        fetched?: {
          found?: boolean;
          heat?: number | null;
          heatText?: string;
          playCount?: number | null;
          rankLabel?: string;
          sourcePlatform?: string;
          notes?: string;
        };
      }>("/api/v1/studio/drama-metrics/v2/search-collect", {
        method: "POST",
        body: {
          registryId: it.id,
          group: "台账登记剧集",
          title: it.title,
          season: it.season || 1,
          shareUrl: extractFirstHttpUrl(it.shareLink || it.sourceUrl || it.notes) || undefined,
          saveSnapshot: true,
        },
      });
      await req.reload({ silent: true });
      const f = res?.fetched;
      if (f?.found) {
        toast.success(
          `《${it.title}》全网实采完成 · ${f.sourcePlatform || "红果"} 热度 ${f.heatText || fmtMetricNum(f.heat)}${
            f.playCount ? ` · 播放 ${fmtMetricNum(f.playCount)}` : ""
          }`
        );
      } else {
        toast.info(f?.notes || `《${it.title}》暂未公开披露实时热度`);
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setCollectingId("");
    }
  }

  async function handleCollectAllRegistry() {
    setCollectingAll(true);
    try {
      const res = await api<{ total?: number; matched?: number }>("/api/v1/studio/drama-metrics/v2/collect-all", {
        method: "POST",
        body: {},
      });
      await req.reload({ silent: true });
      toast.success(`已无链接全网实采 ${res?.total ?? items.length} 部剧集，命中 ${res?.matched ?? 0} 部`);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setCollectingAll(false);
    }
  }

  const columns: Column<DramaRegistryItem>[] = useMemo(
    () => [
      {
        key: "title",
        title: "剧集项目",
        sortValue: (r) => r.title,
        render: (r) => (
          <div style={{ minWidth: 160 }}>
            <div className="hh-row hh-gap-2 hh-row-wrap">
              <span className="hh-strong">
                《{r.title}》第 {r.season} 季
              </span>
              {r.isOverdue && (
                <Badge tone="danger" icon={<AlertTriangle size={11} />}>
                  已逾期
                </Badge>
              )}
            </div>
            {r.notes && <div className="hh-xs hh-subtle" style={{ marginTop: 2 }}>{r.notes}</div>}
          </div>
        ),
      },
      {
        key: "liveMetrics",
        title: "全网实时数据",
        width: 200,
        render: (r) => {
          const m = getLiveMetric(r);
          if (!m || (!m.heat && !m.playCount && !m.rankLabel)) {
            return <span className="hh-xs hh-subtle">待实采</span>;
          }
          return (
            <div className="hh-col hh-gap-1 hh-xs">
              <div className="hh-row hh-gap-2 hh-row-wrap">
                {m.heat ? <span className={`${ws.mono} hh-strong`}>热 {fmtMetricNum(m.heat)}</span> : null}
                {m.playCount ? <span className={ws.mono}>播 {fmtMetricNum(m.playCount)}</span> : null}
              </div>
              <div className="hh-row hh-gap-1 hh-row-wrap">
                {m.rankLabel ? <Badge tone="accent">{m.rankLabel}</Badge> : null}
                {m.sourcePlatform ? <Badge tone="neutral">{m.sourcePlatform}</Badge> : null}
              </div>
            </div>
          );
        },
      },
      {
        key: "progress",
        title: "集数交付进度",
        width: 180,
        sortValue: (r) => (r.totalEpisodes ? r.deliveredEpisodes / r.totalEpisodes : 0),
        render: (r) => {
          const pct = r.totalEpisodes > 0 ? Math.min(100, Math.round((r.deliveredEpisodes / r.totalEpisodes) * 100)) : 0;
          return (
            <div className="hh-col hh-gap-1">
              <div className="hh-between hh-row hh-xs">
                <span className={ws.mono}>
                  {r.deliveredEpisodes} / {r.totalEpisodes} 集
                </span>
                <div className="hh-row hh-gap-1">
                  <span className="hh-subtle">{pct}%</span>
                  {r.deliveredEpisodes < r.totalEpisodes && (
                    <Button
                      size="sm"
                      variant="ghost"
                      disabled={busyId === r.id}
                      style={{ height: 20, padding: "0 6px", fontSize: 11 }}
                      onClick={(e) => {
                        e.stopPropagation();
                        void handleQuickUpdate(
                          r,
                          { deliveredEpisodes: Math.min(r.totalEpisodes, r.deliveredEpisodes + 1) },
                          `《${r.title}》已交付集数 +1`
                        );
                      }}
                    >
                      +1
                    </Button>
                  )}
                </div>
              </div>
              <Progress value={pct} tone={pct >= 100 ? "success" : r.isOverdue ? "danger" : undefined} />
            </div>
          );
        },
      },
      {
        key: "team",
        title: "成员分工",
        render: (r) => (
          <div className="hh-row hh-row-wrap hh-gap-1 hh-xs">
            <Badge tone="neutral">资产：{r.assetArtist || "待定"}</Badge>
            <Badge tone="neutral">动画：{r.animator || "待定"}</Badge>
            <Badge tone="neutral">审片：{r.reviewer || "待定"}</Badge>
          </div>
        ),
      },
      {
        key: "dueDate",
        title: "截止日期",
        width: 108,
        sortValue: (r) => r.dueDate || "",
        render: (r) => <span className={r.isOverdue ? `${ws.mono} hh-danger` : ws.mono}>{r.dueDate || "—"}</span>,
      },
      {
        key: "stage",
        title: "当前环节流转",
        width: 126,
        sortValue: (r) => r.stage,
        render: (r) => (
          <Select
            size="sm"
            value={r.stage}
            disabled={busyId === r.id}
            options={STAGE_OPTIONS}
            onClick={(e) => e.stopPropagation()}
            onChange={(e) => void handleQuickUpdate(r, { stage: e.target.value }, "环节状态已流转更新")}
          />
        ),
      },
      {
        key: "actions",
        title: "直达与操作",
        width: 284,
        align: "right",
        render: (r) => {
          const directUrl = resolveRegistryDramaUrl(r, getLiveMetric(r));
          return (
            <div className="hh-row hh-gap-1" style={{ justifyContent: "flex-end" }}>
              <Button
                size="sm"
                variant="primary"
                title={`一键直达观看《${r.title}》`}
                onClick={(e) => {
                  e.stopPropagation();
                  window.open(directUrl, "_blank", "noopener,noreferrer");
                }}
              >
                直达短剧 ↗
              </Button>
              <Button
                size="sm"
                variant="soft"
                icon={<Radar size={12} />}
                loading={collectingId === r.id}
                onClick={(e) => {
                  e.stopPropagation();
                  void handleCollectRow(r);
                }}
              >
                无链实采
              </Button>
              <IconButton
                size="sm"
                label="编辑项目详情"
                onClick={(e) => {
                  e.stopPropagation();
                  openEditDialog(r);
                }}
              >
                <Pencil size={14} />
              </IconButton>
              <Button
                size="sm"
                variant="ghost"
                icon={<Trash2 size={13} />}
                style={{ color: "var(--danger, #c93b2b)" }}
                onClick={(e) => {
                  e.stopPropagation();
                  openDeleteConfirm(r);
                }}
              >
                删除
              </Button>
            </div>
          );
        },
      },
    ],
    [busyId, collectingId, metricMap] // eslint-disable-line react-hooks/exhaustive-deps
  );

  return (
    <Page className={ws.cq}>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="统一登记在制剧集的集数交付进度、成员分工与截止排期，支持无链接一键全网实采热度与播放量"
        actions={
          <>
            <Button icon={<RefreshCw />} onClick={() => req.reload()}>
              刷新
            </Button>
            <Button
              variant="soft"
              icon={<Radar />}
              loading={collectingAll}
              disabled={items.length === 0}
              onClick={() => void handleCollectAllRegistry()}
            >
              无链接全网实采
            </Button>
            <Button variant="primary" icon={<Plus />} onClick={openCreateDialog}>
              登记立项
            </Button>
          </>
        }
      />

      <div className={ws.sectionGap}>
        <div className={ws.statGrid}>
          <StatCard label="台账剧目总数" value={stats.total} unit="部" icon={<ClipboardList />} />
          <StatCard label="在制 / 审片中" value={stats.inProgress} unit="部" icon={<Clapperboard />} />
          <StatCard label="已成片交付" value={stats.completed} unit="部" icon={<CheckCircle2 />} />
          <StatCard label="逾期预警" value={stats.overdue} unit="部" icon={<AlertTriangle />} />
        </div>

        <Toolbar>
          <Segmented
            value={stageFilter}
            onChange={setStageFilter}
            items={[
              { value: "all", label: "全部环节" },
              { value: "pending", label: "待制作" },
              { value: "roughcut", label: "粗剪中" },
              { value: "review", label: "审片中" },
              { value: "completed", label: "已成片" },
            ]}
          />
          <Toolbar.Sep />
          <Checkbox checked={overdueOnly} onChange={setOverdueOnly} label="仅看逾期未成片" />
          <Toolbar.Spacer />
          <SearchInput
            size="sm"
            style={{ width: 210 }}
            value={search}
            onChange={setSearch}
            placeholder="搜索剧名或负责成员…"
          />
        </Toolbar>

        <Panel title="协作台账列表" subtitle={`共 ${filtered.length} 个项目`} flush>
          {req.loading && !req.data ? (
            <div style={{ padding: 16 }}>
              <LoadingBlock rows={5} />
            </div>
          ) : req.error ? (
            <div style={{ padding: 16 }}>
              <ErrorState error={req.error} onRetry={() => req.reload()} />
            </div>
          ) : filtered.length === 0 ? (
            <EmptyState
              cat
              title="暂无匹配的协作台账项目"
              description="点击右上角「登记立项」新增一部在制剧集，或放宽当前筛选条件"
              action={
                <Button variant="primary" icon={<Plus />} onClick={openCreateDialog}>
                  登记新剧立项
                </Button>
              }
            />
          ) : (
            <Table flush columns={columns} data={filtered} rowKey={(r) => r.id} onRowClick={openEditDialog} />
          )}
        </Panel>
      </div>

      {/* 立项 / 编辑弹窗 */}
      <Dialog
        open={dialogOpen}
        onClose={() => setDialogOpen(false)}
        title={editingItem ? `编辑剧集台账 · 《${editingItem.title}》` : "新剧立项与人员指派"}
        icon={<ClipboardList />}
        size="md"
        footerBetween={Boolean(editingItem)}
        footer={
          editingItem ? (
            <>
              <Button
                variant="ghost"
                icon={<Trash2 size={14} />}
                style={{ color: "var(--danger, #c93b2b)" }}
                onClick={() => openDeleteConfirm(editingItem)}
              >
                删除剧集
              </Button>
              <div className="hh-row hh-gap-2">
                <Button onClick={() => setDialogOpen(false)}>取消</Button>
                <Button variant="primary" loading={saving} onClick={handleSubmitDialog}>
                  保存修改
                </Button>
              </div>
            </>
          ) : (
            <>
              <Button onClick={() => setDialogOpen(false)}>取消</Button>
              <Button variant="primary" loading={saving} onClick={handleSubmitDialog}>
                确认立项
              </Button>
            </>
          )
        }
      >
        <FormGrid cols={2}>
          <Field label="剧集项目名称" required>
            <Input value={fTitle} onChange={(e) => setFTitle(e.target.value)} placeholder="输入剧集名称" />
          </Field>
          <Field label="当前环节">
            <Select value={fStage} onChange={(e) => setFStage(e.target.value)} options={STAGE_OPTIONS} />
          </Field>
          <Field label="季数">
            <Input type="number" min={1} value={fSeason} onChange={(e) => setFSeason(e.target.value)} />
          </Field>
          <Field label="截止日期">
            <Input type="date" value={fDueDate} onChange={(e) => setFDueDate(e.target.value)} />
          </Field>
          <Field label="已交付集数">
            <Input type="number" min={0} value={fDeliveredEp} onChange={(e) => setFDeliveredEp(e.target.value)} />
          </Field>
          <Field label="总集数">
            <Input type="number" min={1} value={fTotalEp} onChange={(e) => setFTotalEp(e.target.value)} />
          </Field>
          <Field label="资产师">
            <Input value={fAsset} onChange={(e) => setFAsset(e.target.value)} placeholder="负责资产制作成员" />
          </Field>
          <Field label="动画 / 剪辑师">
            <Input value={fAnimator} onChange={(e) => setFAnimator(e.target.value)} placeholder="负责制作剪辑成员" />
          </Field>
          <Field label="审片负责人" className="hh-span-all">
            <Input value={fReviewer} onChange={(e) => setFReviewer(e.target.value)} placeholder="负责成片审验成员" />
          </Field>
          <Field label="短剧直达链接（红果 / 抖音 / TikTok 原剧链接，可选）" className="hh-span-all">
            <Input
              value={fShareLink}
              onChange={(e) => setFShareLink(e.target.value)}
              placeholder="粘贴红果分享链接或平台原剧链接，列表点击「直达短剧 ↗」一键观看（留空自动直联平台同剧视频）"
            />
          </Field>
          <Field label="交付备注" className="hh-span-all">
            <Textarea rows={2} value={fNotes} onChange={(e) => setFNotes(e.target.value)} placeholder="补充交付要求或风险提示…" />
          </Field>
        </FormGrid>
      </Dialog>

      {/* 删除确认弹窗：删除前明确询问是否同步删除无链接全网实采数据 */}
      <Dialog
        open={Boolean(deleteTarget)}
        onClose={() => {
          if (!deleting) setDeleteTarget(null);
        }}
        title={deleteTarget ? `确认删除剧集《${deleteTarget.title}》吗？` : "确认删除剧集"}
        description={
          deleteTarget
            ? `将从剧集协作台账中移除《${deleteTarget.title}》第 ${deleteTarget.season || 1} 季（已交付 ${deleteTarget.deliveredEpisodes}/${deleteTarget.totalEpisodes} 集），该操作不可撤销。`
            : undefined
        }
        icon={<AlertTriangle />}
        size="md"
        footer={
          <>
            <Button disabled={deleting} onClick={() => setDeleteTarget(null)}>
              取消
            </Button>
            <Button
              variant="danger"
              icon={<Trash2 size={14} />}
              loading={deleting}
              onClick={() => void handleConfirmDelete()}
            >
              确认删除
            </Button>
          </>
        }
      >
        <div
          className="hh-col hh-gap-2"
          style={{
            padding: "12px 14px",
            borderRadius: "var(--r-md)",
            background: "var(--surface-2)",
            border: "1px solid var(--border)",
          }}
        >
          <Checkbox
            checked={syncDeleteMetrics}
            onChange={setSyncDeleteMetrics}
            label="同时删除「剧集数据日报（无链接全网实采）」中的同名监测记录"
          />
          <div className="hh-xs hh-subtle" style={{ paddingLeft: 24, lineHeight: 1.5 }}>
            {syncDeleteMetrics
              ? "已勾选：删除台账的同时，一并清理剧集数据日报中无链接全网实采产生的同名热度/播放/收藏历史快照。"
              : "未勾选：仅删除当前协作台账记录，保留剧集数据日报中的历史热度与播放监测快照。"}
          </div>
        </div>
      </Dialog>
    </Page>
  );
}
