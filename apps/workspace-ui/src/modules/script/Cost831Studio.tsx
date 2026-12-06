import { useMemo, useState } from "react";
import { Calculator, Clock, Coins, Download, RefreshCw, ScanSearch } from "lucide-react";
import { api, downloadFile, errMsg } from "@/core/api";
import { useAsync } from "@/core/hooks";
import { navigate } from "@/core/router";
import {
  Badge,
  Button,
  Field,
  FormGrid,
  Input,
  Panel,
  StatCard,
  Table,
  toast,
  type Column,
} from "@/ui";
import { useScriptStore } from "./scriptStore";

interface CostEntry {
  id: string;
  projectName: string;
  groupName: string;
  chapter?: string;
  category?: string;
  categoryLabel?: string;
  durationSeconds?: number;
  amount: number;
  status?: string;
  createdAt?: string;
}

interface CostResp {
  entries?: CostEntry[];
  groups?: Array<{
    groupName: string;
    totalAmount: number;
    videoAmount: number;
    computeAmount: number;
  }>;
  videoUnitRate?: number;
}

function fmtCny(v: number) {
  return `¥${Number(v || 0).toFixed(2)}`;
}

export function Cost831Studio() {
  const analysisResult = useScriptStore((st) => st.analysisResult);

  // 831 阶梯时长估算（首集 1.00 元/秒，后续 0.46 元/秒）
  const [firstEpSec, setFirstEpSec] = useState("60");
  const [nextEpsSec, setNextEpsSec] = useState("540");
  const [scanning, setScanning] = useState(false);

  const req = useAsync(
    () =>
      api<CostResp>("/api/v1/studio/cost-ledger", {
        skipAuthPrompt: true,
        skipLicensePrompt: true,
      }),
    []
  );

  const entries = req.data?.entries || [];
  const groups = req.data?.groups || [];

  const totals = useMemo(() => {
    let total = 0;
    let video = 0;
    let compute = 0;
    for (const g of groups) {
      total += Number(g.totalAmount || 0);
      video += Number(g.videoAmount || 0);
      compute += Number(g.computeAmount || 0);
    }
    return { total, video, compute };
  }, [groups]);

  const estFirst = Math.max(0, Number(firstEpSec) || 0) * 1.0;
  const estNext = Math.max(0, Number(nextEpsSec) || 0) * 0.46;
  const estTotal = estFirst + estNext;

  const analyzedTotalSec = Number(analysisResult?.totalSeconds || 0);

  const fillFromAnalysis = () => {
    if (!analyzedTotalSec) {
      toast.info("请先在「批量分析」读取作品分镜总时长");
      return;
    }
    const first = Math.min(60, analyzedTotalSec);
    const rest = Math.max(0, analyzedTotalSec - first);
    setFirstEpSec(String(first));
    setNextEpsSec(String(rest));
    toast.success(`已填入实测总时长 ${analyzedTotalSec} 秒`);
  };

  const handleScanLedger = async () => {
    setScanning(true);
    try {
      const res = await api<{ scan?: { scannedProjects?: number; totalAmount?: number } }>(
        "/api/v1/studio/cost-ledger/scan",
        {
          method: "POST",
          body: { group: "all", retryResolve: true },
        }
      );
      toast.success(`已更新 ${res?.scan?.scannedProjects || 0} 部项目费用台账`);
      await req.reload({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setScanning(false);
    }
  };

  const handleExportCsv = async () => {
    try {
      await downloadFile("/api/v1/studio/cost-ledger/export?format=csv", "831_cost_ledger.csv");
      toast.success("已导出费用统计 CSV");
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const columns: Column<CostEntry>[] = [
    { key: "projectName", title: "剧名", render: (r) => <strong>{r.projectName || "—"}</strong> },
    { key: "chapter", title: "章节 / 镜头", render: (r) => r.chapter || "全剧" },
    { key: "category", title: "类别", render: (r) => <Badge tone="neutral">{r.categoryLabel || r.category || "视频"}</Badge> },
    { key: "duration", title: "时长(秒)", numeric: true, render: (r) => (r.durationSeconds ? `${r.durationSeconds}s` : "—") },
    { key: "amount", title: "费用", numeric: true, render: (r) => <strong>{fmtCny(r.amount)}</strong> },
    {
      key: "status",
      title: "状态",
      render: (r) => (
        <Badge tone={r.status === "retry_pending" ? "warning" : "success"}>
          {r.status === "retry_pending" ? "待重试" : "已核算"}
        </Badge>
      ),
    },
  ];

  return (
    <div style={{ padding: 16, display: "flex", flexDirection: "column", gap: 14, overflow: "auto", flex: 1 }}>
      <div
        style={{
          display: "grid",
          gridTemplateColumns: "repeat(auto-fit, minmax(180px, 1fr))",
          gap: 12,
        }}
      >
        <StatCard label="831 时长预估总计" value={fmtCny(estTotal)} icon={<Calculator size={14} />} hint="首集1元/秒 · 后续0.46元/秒" />
        <StatCard label="台账累计费用" value={fmtCny(totals.total)} icon={<Coins size={14} />} />
        <StatCard label="生视频费用" value={fmtCny(totals.video)} icon={<Clock size={14} />} />
        <StatCard label="记录条数" value={entries.length} unit="条" icon={<ScanSearch size={14} />} />
      </div>

      <Panel
        title="831 时长计费估算器"
        icon={<Calculator size={15} />}
        actions={
          <div style={{ display: "flex", gap: 8 }}>
            {analyzedTotalSec > 0 && (
              <Button size="sm" variant="soft" onClick={fillFromAnalysis}>
                填入已分析时长 ({analyzedTotalSec}s)
              </Button>
            )}
            <Button size="sm" variant="secondary" onClick={() => navigate("cost-ledger")}>
              完整财务台账
            </Button>
          </div>
        }
      >
        <FormGrid cols={3}>
          <Field label="首集时长（秒 · 1.00 元/秒）">
            <Input type="number" min={0} value={firstEpSec} onChange={(e) => setFirstEpSec(e.target.value)} />
          </Field>
          <Field label="后续集总时长（秒 · 0.46 元/秒）">
            <Input type="number" min={0} value={nextEpsSec} onChange={(e) => setNextEpsSec(e.target.value)} />
          </Field>
          <Field label="阶梯费用合计">
            <div style={{ display: "flex", alignItems: "center", gap: 10, height: 34 }}>
              <strong style={{ fontSize: 18, color: "var(--accent)" }}>{fmtCny(estTotal)}</strong>
              <span style={{ fontSize: 12, color: "var(--text-3)" }}>
                (首集 {fmtCny(estFirst)} + 后续 {fmtCny(estNext)})
              </span>
            </div>
          </Field>
        </FormGrid>
      </Panel>

      <Panel
        title="项目费用台账明细"
        flush
        actions={
          <div style={{ display: "flex", gap: 6 }}>
            <Button size="sm" variant="secondary" icon={<RefreshCw size={13} />} onClick={() => req.reload()}>
              刷新
            </Button>
            <Button size="sm" variant="secondary" icon={<Download size={13} />} onClick={handleExportCsv}>
              导出 CSV
            </Button>
            <Button size="sm" variant="primary" icon={<ScanSearch size={13} />} loading={scanning} onClick={handleScanLedger}>
              扫描入账
            </Button>
          </div>
        }
      >
        <Table
          flush
          compact
          data={entries.slice(0, 30)}
          rowKey={(r) => r.id}
          empty="暂无台账明细，点击右上角「扫描入账」同步费用"
          columns={columns}
        />
      </Panel>
    </div>
  );
}
