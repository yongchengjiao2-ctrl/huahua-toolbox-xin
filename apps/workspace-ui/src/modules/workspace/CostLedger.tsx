import { useMemo, useState } from "react";
import {
  AlertTriangle,
  Cpu,
  Download,
  FileCode2,
  FolderSearch,
  Mic,
  Plus,
  RefreshCw,
  ScanSearch,
  Upload,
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
  PathPicker,
  SearchInput,
  Select,
  StatCard,
  Table,
  Tag,
  Textarea,
  Toolbar,
  toast,
  type Column,
} from "@/ui";
import { todayStr } from "./shared";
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

interface FolderEpisodeItem {
  episodeLabel: string;
  fileName: string;
  relPath: string;
  durationSec: number;
  amount: number;
  probeOk: boolean;
  probeError?: string;
}

interface FolderScanResult {
  folderPath: string;
  ffprobePath: string;
  episodeCount: number;
  probedOkCount: number;
  failedCount: number;
  totalSeconds: number;
  totalMinutes: number;
  unitRate: number;
  totalAmount: number;
  committed: boolean;
  episodes: FolderEpisodeItem[];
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

  // 本地成片目录 ffprobe 批量扫描弹窗
  const [folderOpen, setFolderOpen] = useState(false);
  const [scanDir, setScanDir] = useState("");
  const [scanGroup, setScanGroup] = useState("默认制作部");
  const [scanProject, setScanProject] = useState("");
  const [scanRate, setScanRate] = useState("0.28");
  const [probingFolder, setProbingFolder] = useState(false);
  const [folderRes, setFolderRes] = useState<FolderScanResult | null>(null);

  // 导入 831 远端作品时长弹窗
  const [imp831Open, setImp831Open] = useState(false);
  const [imp831Text, setImp831Text] = useState("");
  const [importing831, setImporting831] = useState(false);

  // 手工登记弹窗
  const [addOpen, setAddOpen] = useState(false);
  const [fGroup, setFGroup] = useState("默认制作部");
  const [fDrama, setFDrama] = useState("风雪断魂刀");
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
      if (groupName && g.groupName !== groupName) continue;
      totalCny += Number(g.totalAmount || 0);
      videoCny += Number(g.videoAmount || 0);
      computeCny += Number(g.computeAmount || 0);
      ttsCny += Number(g.ttsAmount || 0);
      laborCny += Number(g.laborAmount || 0);
      issueCount += Number(g.retryPendingCount || 0);
    }
    return { totalCny, videoCny, computeCny, ttsCny, laborCny, issueCount };
  }, [grpBreakdowns, groupName]);

  const filteredEntries = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return entries;
    return entries.filter((it) =>
      `${it.projectName} ${it.groupName} ${it.chapter || ""} ${it.categoryLabel || it.category} ${it.errorNote || ""} ${it.description || ""}`
        .toLowerCase()
        .includes(q)
    );
  }, [entries, search]);

  /** 修复 P0 "默认项目" 归零 Bug：未选特定制作组时传 "all"，不再硬传不存在的 "默认项目"！ */
  async function handleFullScan() {
    setScanning(true);
    try {
      const res = await api<{ scan?: { scannedItems?: number; totalAmount?: number; scannedProjects?: number } }>(
        "/api/v1/studio/cost-ledger/scan",
        {
          method: "POST",
          body: { group: groupName || "all", retryResolve: true },
        }
      );
      const sc = res.scan || {};
      toast.success(
        `全剧集扫描完成：${sc.scannedProjects || 0} 个项目 / ${sc.scannedItems || 0} 条分镜，合计 ${fmtMoney(sc.totalAmount || 0)}`
      );
      await req.reload({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setScanning(false);
    }
  }

  /** 真实本机成片目录 ffprobe 批量扫描（支持先预览再一键入账） */
  async function handleScanLocalFolder(commit: boolean) {
    if (!scanDir.trim()) {
      toast.warning("请先通过文件夹选择器选择本地成片目录");
      return;
    }
    setProbingFolder(true);
    try {
      const res = await api<{ result: FolderScanResult }>("/api/v1/studio/cost-ledger/v2/scan-folder", {
        method: "POST",
        body: {
          folderPath: scanDir.trim(),
          groupName: scanGroup.trim() || groupName || "默认制作部",
          projectName: scanProject.trim(),
          unitRate: Math.max(0.01, Number(scanRate || unitRate)),
          date: todayStr(),
          commit,
        },
      });
      setFolderRes(res.result);
      if (commit) {
        toast.success(
          `已将 ${res.result.probedOkCount} 集成片时长（共 ${res.result.totalMinutes} 分钟 / ${fmtMoney(res.result.totalAmount)}）入账台账！`
        );
        setFolderOpen(false);
        await req.reload({ silent: true });
      } else {
        toast.success(
          `ffprobe 实测完成：共 ${res.result.episodeCount} 集，有效 ${res.result.totalSeconds} 秒（${res.result.totalMinutes} 分钟），预估 ${fmtMoney(res.result.totalAmount)}`
        );
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setProbingFolder(false);
    }
  }

  /** 导入 831 远端作品时长数据（支持 CSV 行或 JSON 数组） */
  async function handleImport831Durations() {
    const raw = imp831Text.trim();
    if (!raw) {
      toast.warning("请粘贴 831 作品时长数据（JSON 数组或 CSV 行：剧名,集数,秒数）");
      return;
    }
    let items: any[] = [];
    if (raw.startsWith("[")) {
      try {
        items = JSON.parse(raw);
      } catch {
        toast.error("JSON 格式解析失败，请检查语法");
        return;
      }
    } else {
      for (const line of raw.split(/\r?\n/)) {
        const t = line.trim();
        if (!t || t.startsWith("#")) continue;
        const cols = t.split(/[,，\t]+/).map((c) => c.trim());
        if (cols.length >= 3) {
          const sec = Number(cols[2]);
          if (Number.isFinite(sec) && sec >= 0) {
            items.push({
              projectName: cols[0],
              chapter: cols[1],
              durationSec: sec,
              description: cols[3] || "831 远端作品时长导入",
              date: todayStr(),
            });
          }
        }
      }
    }
    if (!items.length) {
      toast.warning("未解析到有效的 831 作品时长条目");
      return;
    }
    setImporting831(true);
    try {
      const res = await api<{ scan?: { scannedItems?: number; totalAmount?: number } }>(
        "/api/v1/studio/cost-ledger/v2/import-831",
        {
          method: "POST",
          body: { groupName: groupName || "默认制作部", items },
        }
      );
      setImp831Open(false);
      setImp831Text("");
      toast.success(`已导入 ${items.length} 条 831 作品时长并完成核算（台账总额 ${fmtMoney(res.scan?.totalAmount || 0)}）`);
      await req.reload({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setImporting831(false);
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
          groupName: fGroup.trim() || "默认制作部",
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
        title: "归属制作组",
        width: 96,
        sortValue: (r) => r.groupName || "",
        render: (r) => <Badge tone="neutral">{r.groupName || "默认制作部"}</Badge>,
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
        width: 78,
        numeric: true,
        sortValue: (r) => Number(r.durationSec || 0),
        render: (r) => `${Number(r.durationSec || 0).toFixed(1)}s`,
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
        description="支持真实本地成片目录 ffprobe 逐集时长扫描、831 远端作品时长导入与按单价自动核算（已彻底修复「默认项目」归零 Bug）"
        actions={
          <>
            <Button icon={<RefreshCw />} onClick={() => req.reload()}>
              刷新
            </Button>
            <Button
              variant="soft"
              icon={<FolderSearch />}
              onClick={() => {
                setScanGroup(groupName || grpBreakdowns[0]?.groupName || "默认制作部");
                setScanRate(String(unitRate));
                setFolderRes(null);
                setFolderOpen(true);
              }}
            >
              ffprobe 扫描目录
            </Button>
            <Button icon={<Upload />} onClick={() => setImp831Open(true)}>
              导入 831 时长
            </Button>
            <Button
              icon={<Plus />}
              onClick={() => {
                setFGroup(groupName || grpBreakdowns[0]?.groupName || "默认制作部");
                setAddOpen(true);
              }}
            >
              登记明细
            </Button>
            <Button icon={<Download />} loading={exporting === "csv"} onClick={() => handleExport("csv")}>
              CSV
            </Button>
            <Button icon={<FileCode2 />} loading={exporting === "html"} onClick={() => handleExport("html")}>
              日报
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
            placeholder="全部制作组"
            options={Array.from(new Set(grpBreakdowns.map((g) => g.groupName).filter(Boolean))).map((g) => ({
              value: g,
              label: g,
            }))}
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
              全部项目 {fmtMoney(grpBreakdowns.reduce((acc, g) => acc + Number(g.totalAmount || 0), 0))}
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
              description="点击「ffprobe 扫描目录」真实统计本机成片集数与时长，或点击「全剧扫描汇总」"
              action={
                <div className="hh-row hh-gap-2">
                  <Button icon={<FolderSearch />} onClick={() => setFolderOpen(true)}>
                    ffprobe 扫描目录
                  </Button>
                  <Button variant="primary" icon={<ScanSearch />} loading={scanning} onClick={handleFullScan}>
                    立即全剧扫描
                  </Button>
                </div>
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

      {/* 本地成片目录 ffprobe 批量扫描弹窗（使用全局 PathPicker） */}
      <Dialog
        open={folderOpen}
        onClose={() => setFolderOpen(false)}
        title="本地成片目录 ffprobe 批量时长扫描核算"
        description="真实调用本机 ffprobe 解析目录内全部视频精确时长（秒/分钟），并按设定单价自动核算成本"
        icon={<FolderSearch />}
        size="lg"
        footer={
          <>
            <Button onClick={() => setFolderOpen(false)}>关闭</Button>
            <Button loading={probingFolder} onClick={() => void handleScanLocalFolder(false)}>
              仅扫描预览
            </Button>
            <Button variant="primary" loading={probingFolder} onClick={() => void handleScanLocalFolder(true)}>
              扫描并一键入账
            </Button>
          </>
        }
      >
        <div className="hh-col hh-gap-3">
          <Field label="本地成片文件夹路径" required>
            <PathPicker
              mode="folder"
              title="选择需要 ffprobe 批量核算时长的成片目录"
              value={scanDir}
              onChange={setScanDir}
              placeholder="例如 D:\\短剧成片\\风雪断魂刀"
            />
          </Field>
          <FormGrid cols={3}>
            <Field label="归属制作组">
              <Input value={scanGroup} onChange={(e) => setScanGroup(e.target.value)} placeholder="默认制作部" />
            </Field>
            <Field label="剧集项目名" hint="留空自动使用目录名">
              <Input value={scanProject} onChange={(e) => setScanProject(e.target.value)} placeholder="自动取文件夹名" />
            </Field>
            <Field label="核算单价 (元/秒)">
              <Input type="number" step="0.01" min={0.01} value={scanRate} onChange={(e) => setScanRate(e.target.value)} />
            </Field>
          </FormGrid>

          {folderRes && (
            <div className="hh-col hh-gap-2" style={{ padding: 12, borderRadius: 10, background: "var(--surface-2)" }}>
              <div className="hh-between hh-row hh-row-wrap hh-gap-2">
                <span className="hh-strong">
                  实测结果：共 {folderRes.episodeCount} 集（成功 {folderRes.probedOkCount} 集）· 总计 {folderRes.totalSeconds.toFixed(1)} 秒（{folderRes.totalMinutes.toFixed(2)} 分钟）
                </span>
                <Badge tone="success">合计 {fmtMoney(folderRes.totalAmount)}</Badge>
              </div>
              <div className="hh-xs hh-subtle">ffprobe 引擎：{folderRes.ffprobePath}</div>
              <div style={{ maxHeight: 210, overflowY: "auto" }}>
                {folderRes.episodes.map((ep, i) => (
                  <div key={`${ep.relPath}_${i}`} className="hh-between hh-row hh-xs" style={{ padding: "4px 0", borderBottom: "1px solid var(--border)" }}>
                    <span className="hh-ellipsis">
                      第 {ep.episodeLabel} 集 · {ep.relPath}
                    </span>
                    <span className={ws.mono}>
                      {ep.probeOk ? `${ep.durationSec.toFixed(2)}s · ${fmtMoney(ep.amount)}` : `失败：${ep.probeError}`}
                    </span>
                  </div>
                ))}
              </div>
            </div>
          )}
        </div>
      </Dialog>

      {/* 导入 831 远端作品时长弹窗 */}
      <Dialog
        open={imp831Open}
        onClose={() => setImp831Open(false)}
        title="导入 831 远端作品时长数据"
        description="支持粘贴 CSV（剧名,集数,秒数,说明）或 831 导出的 JSON 数组，自动按 ¥0.28/秒核算入账"
        icon={<Upload />}
        size="md"
        footer={
          <>
            <Button onClick={() => setImp831Open(false)}>取消</Button>
            <Button variant="primary" loading={importing831} onClick={handleImport831Durations}>
              导入并核算
            </Button>
          </>
        }
      >
        <Field label="粘贴 831 时长清单" hint="CSV 示例：风雪断魂刀,35,162.5,831成片时长">
          <Textarea
            rows={7}
            mono
            value={imp831Text}
            onChange={(e) => setImp831Text(e.target.value)}
            placeholder={"风雪断魂刀,35,162.5,第35集成片\n风雪断魂刀,36,158.0,第36集成片"}
          />
        </Field>
      </Dialog>

      {/* 手工入账登记弹窗 */}
      <Dialog
        open={addOpen}
        onClose={() => setAddOpen(false)}
        title="登记分集成本明细"
        description="保存后实时计入对应制作组的每日成本汇总与日报导出"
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
          <Field label="归属制作组" required>
            <Input value={fGroup} onChange={(e) => setFGroup(e.target.value)} placeholder="例如：核心制作部 / 后期A队" />
          </Field>
          <Field label="剧集名称" required>
            <Input value={fDrama} onChange={(e) => setFDrama(e.target.value)} placeholder="例如：风雪断魂刀" />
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
