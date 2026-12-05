import { useMemo, useState } from "react";
import {
  AlertTriangle,
  Cpu,
  Download,
  FileCode2,
  Mic,
  Plus,
  RefreshCw,
  ScanSearch,
  Wallet,
} from "lucide-react";
import { api, downloadFile, errMsg, qs } from "@/core/api";
import { fmtMoney } from "@/core/format";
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
  Select,
  StatCard,
  Table,
  Tag,
  Toolbar,
  toast,
  type Column,
} from "@/ui";
import ws from "./ws.module.css";

interface CostEntry {
  id?: string;
  generatedDate: string;
  groupName: string;
  projectName: string;
  chapter?: string;
  sceneOrder?: string;
  category: string;
  categoryLabel?: string;
  description?: string;
  durationSec?: number;
  amount: number;
  status: string;
  statusLabel?: string;
  errorNote?: string;
}

interface CostGroupBreakdown {
  groupName: string;
  totalAmount?: number;
  videoAmount?: number;
  computeAmount?: number;
  ttsAmount?: number;
  laborAmount?: number;
  retryPendingCount?: number;
}

interface CostLedgerResp {
  entries: CostEntry[];
  groups: CostGroupBreakdown[];
  videoUnitRate?: number;
}

const CATEGORY_OPTIONS = [
  { value: "video", label: "生视频算力" },
  { value: "compute", label: "画布 / 生图算力" },
  { value: "tts", label: "配音音频" },
  { value: "labor", label: "人力制作" },
];

const STATUS_OPTIONS = [
  { value: "ok", label: "正常入账" },
  { value: "retry_pending", label: "生成失败待重试" },
];

export default function CostLedger({ tool }: ToolPageProps) {
  const [groupName, setGroupName] = useState("");
  const [date, setDate] = useState("");
  const [onlyIssues, setOnlyIssues] = useState(false);
  const [search, setSearch] = useState("");

  const [scanning, setScanning] = useState(false);
  const [exporting, setExporting] = useState<"" | "csv" | "html">("");

  // 手工登记弹窗
  const [addOpen, setAddOpen] = useState(false);
  const [fGroup, setFGroup] = useState("默认项目");
  const [fDrama, setFDrama] = useState("剑来·第一季");
  const [fEp, setFEp] = useState("04");
  const [fScene, setFScene] = useState("01");
  const [fCat, setFCat] = useState("video");
  const [fDur, setFDur] = useState("15");
  const [fAmt, setFAmt] = useState("4.2");
  const [fStatus, setFStatus] = useState("ok");
  const [fDesc, setFDesc] = useState("工作台手工核算登记");
  const [saving, setSaving] = useState(false);

  const req = useAsync(async () => {
    const query = qs({
      group: groupName,
      date,
      status: onlyIssues ? "retry_pending" : "",
    });
    return api<CostLedgerResp>(`/api/v1/studio/cost-ledger${query}`);
  }, [groupName, date, onlyIssues]);

  const entries = req.data?.entries || [];
  const grpBreakdowns = req.data?.groups || [];
  const unitRate = Number(req.data?.videoUnitRate ?? 0.28);

  const totals = useMemo(() => {
    let totalCny = 0;
    let videoCny = 0;
    let computeCny = 0;
    let ttsCny = 0;
    let laborCny = 0;
    let issueCount = 0;
    for (const g of grpBreakdowns) {
      totalCny += Number(g.totalAmount || 0);
      videoCny += Number(g.videoAmount || 0);
      computeCny += Number(g.computeAmount || 0);
      ttsCny += Number(g.ttsAmount || 0);
      laborCny += Number(g.laborAmount || 0);
      issueCount += Number(g.retryPendingCount || 0);
    }
    return { totalCny, videoCny, computeCny, ttsCny, laborCny, issueCount };
  }, [grpBreakdowns]);

  const filteredEntries = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return entries;
    return entries.filter((it) =>
      `${it.projectName} ${it.groupName} ${it.chapter || ""} ${it.categoryLabel || it.category} ${it.errorNote || ""} ${it.description || ""}`
        .toLowerCase()
        .includes(q)
    );
  }, [entries, search]);

  async function handleFullScan() {
    setScanning(true);
    try {
      const res = await api<{ scan?: { scannedItems?: number; totalAmount?: number } }>("/api/v1/studio/cost-ledger/scan", {
        method: "POST",
        body: { group: groupName || "默认项目", retryResolve: false },
      });
      const sc = res.scan || {};
      toast.success(
        `全剧集扫描完成：扫描 ${sc.scannedItems || 0} 条分镜，总金额 ${fmtMoney(sc.totalAmount || 0)}`
      );
      await req.reload({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setScanning(false);
    }
  }

  async function handleExport(format: "csv" | "html") {
    setExporting(format);
    try {
      const query = qs({ format, group: groupName, date });
      const fallback = format === "csv" ? "花花剧集成本明细.csv" : "花花每日成本核算汇总日报.html";
      await downloadFile(`/api/v1/studio/cost-ledger/export${query}`, fallback);
      toast.success(format === "csv" ? "成本明细 CSV 已导出" : "每日成本核算汇总日报 HTML 已导出");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setExporting("");
    }
  }

  async function handleSubmitEntry() {
    if (!fDrama.trim()) {
      toast.warning("请填写剧集名称");
      return;
    }
    setSaving(true);
    try {
      await api("/api/v1/studio/cost-ledger", {
        method: "POST",
        body: {
          groupName: fGroup,
          projectName: fDrama.trim(),
          chapter: fEp.trim() || "01",
          sceneOrder: fScene.trim() || "01",
          category: fCat,
          description: fDesc.trim() || "工作台手工核算登记",
          durationSec: Number(fDur || 0),
          amount: Number(fAmt || 0),
          status: fStatus,
        },
      });
      setAddOpen(false);
      toast.success("分集成本明细已入账");
      await req.reload({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSaving(false);
    }
  }

  const columns: Column<CostEntry>[] = useMemo(
    () => [
      {
        key: "generatedDate",
        title: "日期",
        width: 108,
        sortValue: (r) => r.generatedDate || "",
        render: (r) => <span className={ws.mono}>{r.generatedDate || "—"}</span>,
      },
      {
        key: "groupName",
        title: "归属项目",
        width: 92,
        sortValue: (r) => r.groupName || "",
        render: (r) => <Badge tone="neutral">{r.groupName || "默认项目"}</Badge>,
      },
      {
        key: "projectName",
        title: "剧名 / 集镜",
        sortValue: (r) => r.projectName || "",
        render: (r) => (
          <div>
            <span className="hh-strong">{r.projectName}</span>
            <span className="hh-subtle">
              {" "}
              · 第 {r.chapter || "1"} 集-{r.sceneOrder || "01"}
            </span>
            {r.description && <div className="hh-xs hh-subtle">{r.description}</div>}
          </div>
        ),
      },
      {
        key: "category",
        title: "类别",
        width: 112,
        sortValue: (r) => r.categoryLabel || r.category,
        render: (r) => r.categoryLabel || r.category,
      },
      {
        key: "durationSec",
        title: "时长",
        width: 76,
        numeric: true,
        sortValue: (r) => Number(r.durationSec || 0),
        render: (r) => `${Number(r.durationSec || 0).toFixed(0)}s`,
      },
      {
        key: "amount",
        title: "金额",
        width: 104,
        numeric: true,
        sortValue: (r) => Number(r.amount || 0),
        render: (r) => <span className="hh-strong">{fmtMoney(r.amount)}</span>,
      },
      {
        key: "status",
        title: "状态与说明",
        sortValue: (r) => r.status,
        render: (r) => (
          <div className="hh-row hh-row-wrap hh-gap-2">
            <Badge tone={r.status === "ok" ? "success" : "warning"}>{r.statusLabel || r.status}</Badge>
            {r.errorNote && <span className="hh-xs hh-subtle">{r.errorNote}</span>}
          </div>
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
        description="按项目与日期汇总视频生成、AI 算力、TTS 配音与人工成本，一键全剧扫描并导出每日日报"
        actions={
          <>
            <Button icon={<RefreshCw />} onClick={() => req.reload()}>
              刷新
            </Button>
            <Button icon={<Plus />} onClick={() => { setFGroup(groupName || "默认项目"); setAddOpen(true); }}>
              登记明细
            </Button>
            <Button icon={<Download />} loading={exporting === "csv"} onClick={() => handleExport("csv")}>
              导出 CSV
            </Button>
            <Button icon={<FileCode2 />} loading={exporting === "html"} onClick={() => handleExport("html")}>
              导出日报
            </Button>
            <Button variant="primary" icon={<ScanSearch />} loading={scanning} onClick={handleFullScan}>
              全剧扫描汇总
            </Button>
          </>
        }
      />

      <div className={ws.sectionGap}>
        {/* 成本汇总统计 */}
        <div className={ws.statGrid}>
          <StatCard
            label="筛选核算总成本"
            value={fmtMoney(totals.totalCny)}
            hint={`共 ${entries.length} 条分集成本明细`}
            icon={<Wallet />}
          />
          <StatCard
            label="视频生成 / AI 算力"
            value={fmtMoney(totals.videoCny + totals.computeCny)}
            hint={`视频 ${fmtMoney(totals.videoCny)} · 算力 ${fmtMoney(totals.computeCny)}`}
            icon={<Cpu />}
          />
          <StatCard
            label="TTS 配音 / 人工精修"
            value={fmtMoney(totals.ttsCny + totals.laborCny)}
            hint={`配音 ${fmtMoney(totals.ttsCny)} · 人工 ${fmtMoney(totals.laborCny)}`}
            icon={<Mic />}
          />
          <StatCard
            label="待重试 / 异常标记"
            value={totals.issueCount}
            unit="项"
            hint={`单价口径：¥${unitRate.toFixed(2)} / 秒`}
            icon={<AlertTriangle />}
          />
        </div>

        {/* 筛选工具条 */}
        <Toolbar>
          <Select
            size="sm"
            style={{ width: 154 }}
            value={groupName}
            onChange={(e) => setGroupName(e.target.value)}
            placeholder="全部项目归属"
            options={Array.from(new Set(grpBreakdowns.map((g) => g.groupName).filter(Boolean))).map((g) => ({ value: g, label: g }))}
          />
          <Input
            size="sm"
            type="date"
            style={{ width: 150 }}
            value={date}
            onChange={(e) => setDate(e.target.value)}
          />
          {date && (
            <Button size="sm" variant="ghost" onClick={() => setDate("")}>
              清除日期
            </Button>
          )}
          <Toolbar.Sep />
          <Checkbox checked={onlyIssues} onChange={setOnlyIssues} label="仅看待重试 / 异常项" />
          <Toolbar.Spacer />
          <SearchInput
            size="sm"
            style={{ width: 200 }}
            value={search}
            onChange={setSearch}
            placeholder="搜索剧名、类别或说明…"
          />
        </Toolbar>

        {/* 归属项目汇总标签条 */}
        {grpBreakdowns.length > 0 && (
          <div className="hh-row hh-row-wrap hh-gap-2">
            <Tag active={groupName === ""} onClick={() => setGroupName("")}>
              全部项目 {fmtMoney(totals.totalCny)}
            </Tag>
            {grpBreakdowns.map((g) => (
              <Tag
                key={g.groupName}
                active={groupName === g.groupName}
                onClick={() => setGroupName(groupName === g.groupName ? "" : g.groupName)}
              >
                {g.groupName} · {fmtMoney(g.totalAmount || 0)}
                {g.retryPendingCount ? ` (${g.retryPendingCount} 异常)` : ""}
              </Tag>
            ))}
          </div>
        )}

        {/* 明细表 */}
        <Panel title="分集成本台账明细" subtitle={`显示 ${filteredEntries.length} 条记录`} flush>
          {req.loading && !req.data ? (
            <div style={{ padding: 16 }}>
              <LoadingBlock rows={5} />
            </div>
          ) : req.error ? (
            <div style={{ padding: 16 }}>
              <ErrorState error={req.error} onRetry={() => req.reload()} />
            </div>
          ) : filteredEntries.length === 0 ? (
            <EmptyState
              cat
              title="暂无成本台账明细"
              description="点击右上角「全剧扫描汇总」自动同步 831 分镜生成记录，或点击「登记明细」手工入账"
              action={
                <Button variant="primary" icon={<ScanSearch />} loading={scanning} onClick={handleFullScan}>
                  立即全剧扫描
                </Button>
              }
            />
          ) : (
            <Table
              flush
              columns={columns}
              data={filteredEntries}
              rowKey={(r, i) => r.id || `${r.generatedDate}_${r.projectName}_${r.chapter}_${r.sceneOrder}_${i}`}
            />
          )}
        </Panel>
      </div>

      {/* 手工入账登记弹窗 */}
      <Dialog
        open={addOpen}
        onClose={() => setAddOpen(false)}
        title="登记分集成本明细"
        description="保存后实时计入对应项目的每日成本汇总与日报导出"
        icon={<Wallet />}
        size="md"
        footer={
          <>
            <Button onClick={() => setAddOpen(false)}>取消</Button>
            <Button variant="primary" loading={saving} onClick={handleSubmitEntry}>
              确认入账
            </Button>
          </>
        }
      >
        <FormGrid cols={2}>
          <Field label="归属项目 / 分组" required>
            <Input
              value={fGroup}
              onChange={(e) => setFGroup(e.target.value)}
              placeholder="例如：默认项目 / 漫剧项目A"
            />
          </Field>
          <Field label="剧集名称" required>
            <Input value={fDrama} onChange={(e) => setFDrama(e.target.value)} placeholder="例如：剑来·第一季" />
          </Field>
          <Field label="集数">
            <Input value={fEp} onChange={(e) => setFEp(e.target.value)} placeholder="如 04" />
          </Field>
          <Field label="镜号">
            <Input value={fScene} onChange={(e) => setFScene(e.target.value)} placeholder="如 01" />
          </Field>
          <Field label="核算分类">
            <Select value={fCat} onChange={(e) => setFCat(e.target.value)} options={CATEGORY_OPTIONS} />
          </Field>
          <Field label="状态">
            <Select value={fStatus} onChange={(e) => setFStatus(e.target.value)} options={STATUS_OPTIONS} />
          </Field>
          <Field
            label="时长（秒）"
            hint={fCat === "video" ? `按参考单价约 ¥${(Number(fDur || 0) * unitRate).toFixed(2)}` : undefined}
          >
            <Input
              type="number"
              step="1"
              min={0}
              value={fDur}
              onChange={(e) => {
                setFDur(e.target.value);
                if (fCat === "video" && e.target.value !== "") {
                  setFAmt((Number(e.target.value) * unitRate).toFixed(2));
                }
              }}
            />
          </Field>
          <Field label="金额（¥）" required>
            <Input type="number" step="0.1" min={0} value={fAmt} onChange={(e) => setFAmt(e.target.value)} />
          </Field>
          <Field label="说明备注" className="hh-span-all">
            <Input value={fDesc} onChange={(e) => setFDesc(e.target.value)} placeholder="工作台手工核算登记" />
          </Field>
        </FormGrid>
      </Dialog>
    </Page>
  );
}
