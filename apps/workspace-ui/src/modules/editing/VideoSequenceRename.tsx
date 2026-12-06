import { useCallback, useEffect, useState } from "react";
import { AlertTriangle, FileText, History, RefreshCw, Replace, RotateCcw, Search, Zap } from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api } from "@/core/api";
import {
  Alert,
  Badge,
  Button,
  EmptyState,
  Field,
  FormGrid,
  Input,
  Page,
  PageHeader,
  Panel,
  Select,
  Switch,
  Table,
  Tabs,
  confirm,
} from "@/ui";
import { useEditStore } from "./editStore";
import { BatchLayout, StepLabel } from "./BatchLayout";
import { InlineMediaUploadButton, useEditingRuntime } from "./SandboxBar";
import { SandboxPathInput } from "./SandboxPathInput";
import { TaskStatusPanel } from "./TaskStatusPanel";
import { useEditTask } from "./useEditTask";
import s from "./editing.module.css";

const NAMING_MODE_OPTIONS = [
  { value: "drama_episode", label: "剧名-第X集.mp4" },
  { value: "prefix_number", label: "自定义前缀 + 补零序号" },
];

export default function VideoSequenceRename({ tool }: ToolPageProps) {
  useEditingRuntime();

  const plan = useEditStore((st) => st.renamePlan);
  const patchStore = useEditStore((st) => st.patch);
  const addRecentPath = useEditStore((st) => st.addRecentPath);
  const task = useEditTask();

  const [sourceFolderList, setSourceFolderList] = useState<string[]>(["media"]);
  const [namingMode, setNamingMode] = useState<"drama_episode" | "prefix_number">("drama_episode");
  const [dramaOrPrefix, setDramaOrPrefix] = useState("风雪长歌");
  const [startNumber, setStartNumber] = useState("1");
  const [padding, setPadding] = useState("2");
  const [renameInPlace, setRenameInPlace] = useState(false);
  const [outputFolder, setOutputFolder] = useState("renamed_out");
  const [manualNumbers, setManualNumbers] = useState<Record<string, number>>({});
  const [transactions, setTransactions] = useState<any[]>([]);
  const [resultTab, setResultTab] = useState<"preview" | "transactions">("preview");

  const loadTransactions = useCallback(async () => {
    try {
      const res = await api<{ transactions: any[] }>("/api/v1/editing/sequence-rename/transactions");
      setTransactions(res.transactions || []);
    } catch {
      /* 首次可能为空 */
    }
  }, []);

  useEffect(() => {
    loadTransactions();
  }, [loadTransactions]);

  const buildReq = (customManual?: Record<string, number>) => {
    const folders = sourceFolderList.map((x) => x.trim()).filter(Boolean);
    const val = dramaOrPrefix.trim();
    const mn = customManual ?? manualNumbers;
    return {
      sourceFolders: folders.length > 0 ? folders : ["media"],
      outputFolder: outputFolder.trim() || "renamed_out",
      renameInPlace,
      namingMode,
      dramaName: namingMode === "drama_episode" ? val : "",
      prefix: namingMode === "prefix_number" ? val : "",
      startNumber: Number(startNumber || 1),
      padding: Math.max(0, Math.min(6, Number(padding || 0))),
      manualNumbers: Object.keys(mn).length > 0 ? mn : undefined,
    };
  };

  const previewRename = async (overrideManual?: Record<string, number>) => {
    const res = await task.run(
      "preview",
      "生成自然排序改名预览",
      () => api<{ plan: any }>("/api/v1/editing/sequence-rename/preview", { method: "POST", body: buildReq(overrideManual) }),
      {
        success: (r) =>
          r.plan?.hasConflict
            ? { text: `检测到 ${r.plan.conflictCount} 处同名冲突，请调整起始序号、手工序号或输出目录`, tone: "warning" }
            : `自然排序预览就绪，共 ${(r.plan?.items || []).length} 个视频`,
      }
    );
    if (res?.plan) {
      patchStore({ renamePlan: res.plan });
      setResultTab("preview");
    }
  };

  const handleManualNumberChange = (it: any, raw: string) => {
    const key = String(it.sourcePath || it.sourceName || it.rowIndex);
    const trimmed = raw.trim();
    setManualNumbers((prev) => {
      const next = { ...prev };
      if (!trimmed) {
        delete next[key];
      } else {
        const parsed = Number(trimmed);
        if (Number.isFinite(parsed) && parsed >= 0) {
          next[key] = Math.floor(parsed);
        }
      }
      return next;
    });
  };

  const resetManualNumbers = async () => {
    setManualNumbers({});
    if (plan) {
      await previewRename({});
    }
  };

  const executeRename = async () => {
    if (renameInPlace) {
      const ok = await confirm({
        title: "确认原地两阶段原子重命名？",
        message: "将同盘零拷贝 os.Rename 修改原目录中的文件名，完成后仍可通过事务日志一键恢复原名。",
        confirmText: "确认执行",
      });
      if (!ok) return;
    }
    const req = buildReq();
    const res = await task.run(
      "execute",
      "原子执行重命名",
      () => api<{ transaction: any; plan: any }>("/api/v1/editing/sequence-rename/execute", { method: "POST", body: req }),
      {
        success: (r) => `原子重命名完成（事务号：${r.transaction?.id}），8MB 流式零 OOM 安全写入，随时可一键回滚恢复原名`,
      }
    );
    if (res) {
      patchStore({ renamePlan: res.plan || null });
      if (!req.renameInPlace) addRecentPath(req.outputFolder);
      await loadTransactions();
    }
  };

  const rollbackTx = async (txId: string) => {
    const ok = await confirm({
      title: "确认一键原名回滚？",
      message: `将按事务 ${txId} 的记录恢复全部原始文件名。`,
      confirmText: "立即回滚",
    });
    if (!ok) return;
    const res = await task.run(
      `rollback:${txId}`,
      "原名回滚事务",
      () => api("/api/v1/editing/sequence-rename/rollback", { method: "POST", body: { transactionId: txId } }),
      { success: "已通过事务日志 100% 原子恢复全部原始文件名" }
    );
    if (res) {
      patchStore({ renamePlan: null });
      await loadTransactions();
    }
  };

  const items: any[] = plan?.items || [];
  const manualCount = Object.keys(manualNumbers).length;

  return (
    <Page width="full">
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="按中文章节自然排序（主章优先于续章）批量命名，支持多目录原生选择、手工逐条自定义序号、同盘零拷贝 + 8MB 流式拷贝（大视频零 OOM）与一键事务回滚"
        badge={<Badge tone="accent">8MB 流式零 OOM · 手工序号 · 一键回滚</Badge>}
        actions={
          <InlineMediaUploadButton
            label="上传视频素材"
            subdir="media"
            accept=".mp4,.mov,.m4v,.mkv,.webm"
            onUploaded={() => void loadTransactions()}
          />
        }
      />

      <BatchLayout
        paramsWidth={365}
        params={
          <Panel title="排序与命名规则" icon={<Replace />}>
            <div className={s.formStack}>
              <StepLabel n={1}>来源与输出</StepLabel>
              <Field label="视频来源文件夹（支持多目录追加）" hint="点击浏览通过原生资源管理器添加一个或多个视频目录">
                <SandboxPathInput
                  mode="folders"
                  values={sourceFolderList}
                  onChangeValues={setSourceFolderList}
                  title="选择视频来源文件夹（可多次追加）"
                />
              </Field>
              <Switch label="原地两阶段原子重命名（同盘 os.Rename 零拷贝）" checked={renameInPlace} onChange={setRenameInPlace} />
              {!renameInPlace && (
                <Field label="安全复制输出目录" hint="8MB 缓冲流式复制，不修改原文件且大视频不爆内存">
                  <SandboxPathInput mode="folder" value={outputFolder} onChange={setOutputFolder} title="选择安全复制输出目录" />
                </Field>
              )}

              <StepLabel n={2}>命名模板</StepLabel>
              <Field label="命名模板模式">
                <Select
                  value={namingMode}
                  options={NAMING_MODE_OPTIONS}
                  onChange={(e) => setNamingMode(e.target.value as "drama_episode" | "prefix_number")}
                />
              </Field>
              <Field label={namingMode === "drama_episode" ? "剧名" : "自定义前缀"}>
                <Input value={dramaOrPrefix} onChange={(e) => setDramaOrPrefix(e.target.value)} />
              </Field>
              <FormGrid cols={2}>
                <Field label="起始序号">
                  <Input type="number" min={0} value={startNumber} onChange={(e) => setStartNumber(e.target.value)} />
                </Field>
                <Field label="补零位数 (0~6)">
                  <Input type="number" min={0} max={6} value={padding} onChange={(e) => setPadding(e.target.value)} />
                </Field>
              </FormGrid>

              <StepLabel n={3}>预览与执行</StepLabel>
              <Button block icon={<Search />} loading={task.isBusy("preview")} onClick={() => previewRename()}>
                生成自然排序改名预览
              </Button>
              <Button variant="primary" block icon={<Zap />} loading={task.isBusy("execute")} onClick={executeRename}>
                一键原子执行重命名
              </Button>
            </div>
          </Panel>
        }
        results={
          <>
            <TaskStatusPanel task={task} />

            <Panel flush>
              <div className="hh-row hh-between hh-gap-2" style={{ padding: "8px 16px 0", alignItems: "center" }}>
                <Tabs
                  value={resultTab}
                  onChange={setResultTab}
                  items={[
                    { value: "preview", label: "自然排序与手工序号预览", icon: <FileText size={14} />, count: items.length },
                    { value: "transactions", label: "重命名事务日志", icon: <History size={14} />, count: transactions.length },
                  ]}
                />
                {resultTab === "preview" && manualCount > 0 && (
                  <div className="hh-row hh-gap-1" style={{ paddingBottom: 6 }}>
                    <Button size="sm" variant="soft" icon={<RefreshCw />} loading={task.isBusy("preview")} onClick={() => previewRename()}>
                      应用 {manualCount} 处手工序号
                    </Button>
                    <Button size="sm" variant="ghost" onClick={resetManualNumbers}>
                      重置序号
                    </Button>
                  </div>
                )}
              </div>

              {resultTab === "preview" && (
                <>
                  {plan?.hasConflict && (
                    <div style={{ padding: "12px 16px", borderBottom: "1px solid var(--border)" }}>
                      <Alert tone="danger" icon={<AlertTriangle />} title={`检测到 ${plan.conflictCount} 处同名冲突`}>
                        请调整起始序号、手工序号、命名模板或输出目录后再执行重命名。
                      </Alert>
                    </div>
                  )}
                  {items.length === 0 ? (
                    <EmptyState
                      cat
                      compact
                      title="尚未生成改名预览"
                      description="点击左侧「生成自然排序改名预览」查看映射结果（如 第4章 → 4-1 → 4-2 → 4-10），并支持逐行手工修改目标序号。"
                    />
                  ) : (
                    <Table
                      flush
                      compact
                      data={items}
                      rowKey={(it: any, i) => `${it.rowIndex}-${it.sourceName}-${i}`}
                      columns={[
                        {
                          key: "row",
                          title: "顺位",
                          width: 60,
                          numeric: true,
                          render: (it: any) => <span className="hh-mono">#{it.rowIndex}</span>,
                        },
                        {
                          key: "src",
                          title: "原文件名",
                          render: (it: any) => <span className="hh-mono">{it.sourceName}</span>,
                        },
                        {
                          key: "manual",
                          title: "目标序号（可手改）",
                          width: 126,
                          render: (it: any) => {
                            const key = String(it.sourcePath || it.sourceName || it.rowIndex);
                            const customVal = manualNumbers[key];
                            return (
                              <Input
                                size="sm"
                                type="number"
                                min={0}
                                mono
                                style={{ width: 88 }}
                                value={customVal !== undefined ? String(customVal) : String(it.number ?? it.rowIndex)}
                                onChange={(e) => handleManualNumberChange(it, e.target.value)}
                              />
                            );
                          },
                        },
                        {
                          key: "key",
                          title: "解析章号",
                          width: 138,
                          render: (it: any) => (
                            <span className="hh-xs hh-mono hh-muted">
                              主章:{it.sortKey?.mainNumber}
                              {it.sortKey?.hasSubChapter ? ` 续:${(it.sortKey.subNumbers || []).join("-")}` : " (主章优先)"}
                            </span>
                          ),
                        },
                        {
                          key: "dst",
                          title: "目标新文件名",
                          render: (it: any) => <span className="hh-strong">{it.targetName}</span>,
                        },
                        {
                          key: "status",
                          title: "预检状态",
                          width: 124,
                          render: (it: any) => (
                            <div>
                              <Badge tone={it.status === "冲突" ? "danger" : "success"}>{it.status}</Badge>
                              {it.error && <div className="hh-xs hh-danger">{it.error}</div>}
                            </div>
                          ),
                        },
                      ]}
                    />
                  )}
                </>
              )}

              {resultTab === "transactions" && (
                <>
                  {transactions.length === 0 ? (
                    <EmptyState compact title="暂无历史重命名事务" description="执行原子重命名后，事务记录会保存在此，随时支持一键恢复原名。" />
                  ) : (
                    <div className={s.listCol}>
                      {transactions.map((tx: any) => (
                        <div key={tx.id} className={s.logItem}>
                          <div className="hh-row hh-between hh-gap-2">
                            <span className="hh-strong">
                              事务 <code className="hh-mono">{tx.id}</code> ({tx.itemCount} 个文件)
                            </span>
                            <Badge tone={tx.status === "rolled_back" ? "warning" : "success"}>
                              {tx.status === "rolled_back" ? "已原名回滚" : "已提交生效"}
                            </Badge>
                          </div>
                          <div className="hh-row hh-between hh-gap-2">
                            <span className="hh-xs hh-muted">
                              模式：{tx.renameInPlace ? "原地两阶段原子改名（同盘零拷贝）" : "8MB 流式安全复制到独立目录"}
                            </span>
                            {tx.status === "committed" && (
                              <Button
                                size="sm"
                                variant="soft"
                                icon={<RotateCcw />}
                                loading={task.isBusy(`rollback:${tx.id}`)}
                                onClick={() => rollbackTx(tx.id)}
                              >
                                一键原名回滚
                              </Button>
                            )}
                          </div>
                        </div>
                      ))}
                    </div>
                  )}
                </>
              )}
            </Panel>
          </>
        }
      />
    </Page>
  );
}
