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
} from "lucide-react";
import { api, errMsg, qs } from "@/core/api";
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
}

const STAGE_OPTIONS = [
  { value: "pending", label: "待制作" },
  { value: "roughcut", label: "粗剪中" },
  { value: "review", label: "审片中" },
  { value: "completed", label: "已成片" },
];

export default function DramaRegistry({ tool }: ToolPageProps) {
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
  const [fNotes, setFNotes] = useState("");
  const [saving, setSaving] = useState(false);

  const req = useAsync(async () => {
    const [res, dash] = await Promise.all([
      api<{ items: DramaRegistryItem[] }>(
        `/api/v1/studio/drama-registry${qs({ stage: stageFilter, overdue: overdueOnly ? "1" : "0" })}`
      ),
      api<{ myDramas?: LiveMetricBrief[] }>("/api/v1/studio/home-dashboard").catch(() => ({ myDramas: [] })),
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
    setFNotes(it.notes || "");
    setDialogOpen(true);
  }

  async function handleSubmitDialog() {
    if (!fTitle.trim()) {
      toast.warning("请填写剧集项目名称");
      return;
    }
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
        width: 210,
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
        width: 190,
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
        width: 112,
        sortValue: (r) => r.dueDate || "",
        render: (r) => <span className={r.isOverdue ? `${ws.mono} hh-danger` : ws.mono}>{r.dueDate || "—"}</span>,
      },
      {
        key: "stage",
        title: "当前环节流转",
        width: 132,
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
        title: "操作",
        width: 148,
        align: "right",
        render: (r) => (
          <div className="hh-row hh-gap-1" style={{ justifyContent: "flex-end" }}>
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
          </div>
        ),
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
        footer={
          <>
            <Button onClick={() => setDialogOpen(false)}>取消</Button>
            <Button variant="primary" loading={saving} onClick={handleSubmitDialog}>
              {editingItem ? "保存修改" : "确认立项"}
            </Button>
          </>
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
          <Field label="审片人" className="hh-span-all">
            <Input value={fReviewer} onChange={(e) => setFReviewer(e.target.value)} placeholder="负责成片审验成员" />
          </Field>
          <Field label="交付备注" className="hh-span-all">
            <Textarea rows={2} value={fNotes} onChange={(e) => setFNotes(e.target.value)} placeholder="补充交付要求或风险提示…" />
          </Field>
        </FormGrid>
      </Dialog>
    </Page>
  );
}
