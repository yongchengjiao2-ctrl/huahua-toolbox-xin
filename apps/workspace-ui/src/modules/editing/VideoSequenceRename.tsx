import { useCallback, useEffect, useMemo, useState } from "react";
import {
  AlertTriangle,
  FileText,
  FolderOpen,
  History,
  RefreshCw,
  Replace,
  RotateCcw,
  Search,
  Zap,
} from "lucide-react";
import { useSessionState } from "@/modules/create/shared";
import type { ToolPageProps } from "@/registry/tools";
import { api } from "@/core/api";
import { isInDesktopShell, openInExplorer } from "@/core/desktop";
import {
  Alert,
  Badge,
  Button,
  EmptyState,
  Field,
  FormGrid,
  Input,
  Select,
  Switch,
  Table,
  Tabs,
  confirm,
} from "@/ui";
import { useEditStore } from "./editStore";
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
  const inShell = isInDesktopShell();

  const plan = useEditStore((st) => st.renamePlan);
  const patchStore = useEditStore((st) => st.patch);
  const addRecentPath = useEditStore((st) => st.addRecentPath);
  const task = useEditTask();

  const [sourceFolderList, setSourceFolderList] = useState<string[]>(["media"]);
  const [namingMode, setNamingMode] = useState<"drama_episode" | "prefix_number">("drama_episode");
  // Item 13: 未填写时保持空白，不预置任何假剧名
  const [dramaOrPrefix, setDramaOrPrefix] = useState("");
  const [startNumber, setStartNumber] = useState("1");
  const [padding, setPadding] = useState("2");
  const [renameInPlace, setRenameInPlace] = useState(false);
  const [outputFolder, setOutputFolder] = useSessionState("rename:outputFolder", "renamed_out");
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
    void loadTransactions();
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
        message: "将同盘零拷贝 os.Rename 修改原目录中的文件名，完成后仍可通过事务日志一键撤回恢复原名。",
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
        success: (r) => `原子重命名完成（事务号：${r.transaction?.id}），随时可点击「一键撤回」恢复原名`,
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
      title: "确认一键原名撤回？",
      message: `将按事务 ${txId} 的记录 100% 恢复全部原始文件名。`,
      confirmText: "立即撤回",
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
  const latestCommittedTx = useMemo(
    () => transactions.find((tx: any) => tx.status === "committed") || null,
    [transactions]
  );
  const activeFolderToOpen = renameInPlace
    ? sourceFolderList[0]?.trim() || ""
    : outputFolder.trim();

  return (
    <div className={s.oneScreenViewport}>
      {/* 紧凑一屏顶栏 */}
      <div className={s.oneScreenTopBar}>
        <div className="hh-row-wrap hh-gap-2" style={{ alignItems: "center" }}>
          <tool.Icon size={17} />
          <strong style={{ fontSize: "var(--fs-14)" }}>{tool.name}</strong>
          <Badge tone="accent">自然章节排序 · 手工序号 · 一键原名撤回</Badge>
          <span className="hh-xs hh-muted">
            左栏选目录与命名规则 · 右栏实时对比改名前后并支持一键撤回，全流程一屏直达
          </span>
        </div>
        <div className="hh-row hh-gap-2" style={{ alignItems: "center" }}>
          {latestCommittedTx && (
            <Button
              size="sm"
              variant="soft"
              icon={<RotateCcw size={13} />}
              loading={task.isBusy(`rollback:${latestCommittedTx.id}`)}
              onClick={() => void rollbackTx(latestCommittedTx.id)}
            >
              一键撤回上次改名
            </Button>
          )}
          {inShell && activeFolderToOpen && (
            <Button
              size="sm"
              variant="ghost"
              icon={<FolderOpen size={13} />}
              onClick={() => void openInExplorer(activeFolderToOpen, false)}
            >
              打开目录
            </Button>
          )}
          <InlineMediaUploadButton
            label="上传视频素材"
            subdir="media"
            accept=".mp4,.mov,.m4v,.mkv,.webm"
            onUploaded={() => void loadTransactions()}
          />
        </div>
      </div>

      {/* 一屏双栏工作室网格 */}
      <div className={s.oneScreenGrid}>
        {/* ==================== 左栏：紧凑目录与命名规则 + 底部固定一键预览/批量执行 ==================== */}
        <div className={s.oneScreenLeftCol}>
          <div className={s.oneScreenLeftBody}>
            <div className={s.smartMixSectionTitle}>
              <span className="hh-row hh-gap-1" style={{ alignItems: "center" }}>
                <Replace size={14} />
                <span>1. 视频来源与输出方式</span>
              </span>
              <Badge tone="neutral">{sourceFolderList.filter(Boolean).length || 1} 目录</Badge>
            </div>

            <Field label="视频来源文件夹（支持多目录追加）">
              <SandboxPathInput
                mode="folders"
                values={sourceFolderList}
                onChangeValues={setSourceFolderList}
                title="选择视频来源文件夹（可多次追加）"
              />
            </Field>

            <div className={s.smartMixSwitchPill}>
              <span>原地原子重命名（同盘零拷贝，可一键撤回）</span>
              <Switch checked={renameInPlace} onChange={setRenameInPlace} />
            </div>

            {!renameInPlace && (
              <Field label="安全复制输出目录（不改原文件）">
                <SandboxPathInput
                  mode="folder"
                  value={outputFolder}
                  onChange={setOutputFolder}
                  title="选择安全复制输出目录"
                />
              </Field>
            )}

            <div className={s.smartMixSectionTitle} style={{ marginTop: 2 }}>
              <span>2. 命名规则配置</span>
            </div>

            <Field label="命名模板模式">
              <Select
                value={namingMode}
                options={NAMING_MODE_OPTIONS}
                onChange={(e) => setNamingMode(e.target.value as "drama_episode" | "prefix_number")}
              />
            </Field>

            <Field label={namingMode === "drama_episode" ? "剧集名称（可选）" : "自定义前缀（可选）"}>
              <Input
                value={dramaOrPrefix}
                onChange={(e) => setDramaOrPrefix(e.target.value)}
                placeholder={
                  namingMode === "drama_episode"
                    ? "例如：星河战神（留空则输出 第01集.mp4）"
                    : "例如：EP_（留空则直接输出补零序号）"
                }
              />
            </Field>

            <FormGrid cols={2}>
              <Field label="起始序号">
                <Input type="number" min={0} value={startNumber} onChange={(e) => setStartNumber(e.target.value)} />
              </Field>
              <Field label="补零位数 (0~6)">
                <Input type="number" min={0} max={6} value={padding} onChange={(e) => setPadding(e.target.value)} />
              </Field>
            </FormGrid>
          </div>

          {/* 左栏底部固定操作条 */}
          <div className={s.oneScreenLeftFooter}>
            <div className="hh-row hh-gap-2">
              <Button
                size="sm"
                icon={<Search size={13} />}
                loading={task.isBusy("preview")}
                onClick={() => void previewRename()}
                style={{ flex: "0 0 auto" }}
              >
                一键预览改名
              </Button>
              <Button
                size="sm"
                variant="primary"
                block
                icon={<Zap size={13} />}
                loading={task.isBusy("execute")}
                onClick={() => void executeRename()}
              >
                一键批量执行
              </Button>
            </div>
          </div>
        </div>

        {/* ==================== 右栏：内部滚动的重命名实时对比列表与一键撤回 ==================== */}
        <div className={s.oneScreenRightCol}>
          <div className={s.oneScreenRightHead}>
            <Tabs
              value={resultTab}
              onChange={setResultTab}
              items={[
                { value: "preview", label: "重命名实时对比列表", icon: <FileText size={14} />, count: items.length },
                { value: "transactions", label: "撤回与事务记录", icon: <History size={14} />, count: transactions.length },
              ]}
            />

            <div className="hh-row-wrap hh-gap-1" style={{ alignItems: "center" }}>
              {resultTab === "preview" && manualCount > 0 && (
                <>
                  <Button
                    size="sm"
                    variant="soft"
                    icon={<RefreshCw size={12} />}
                    loading={task.isBusy("preview")}
                    onClick={() => void previewRename()}
                  >
                    应用 {manualCount} 处手工序号
                  </Button>
                  <Button size="sm" variant="ghost" onClick={() => void resetManualNumbers()}>
                    重置序号
                  </Button>
                </>
              )}
              {latestCommittedTx && (
                <Button
                  size="sm"
                  variant="soft"
                  icon={<RotateCcw size={12} />}
                  loading={task.isBusy(`rollback:${latestCommittedTx.id}`)}
                  onClick={() => void rollbackTx(latestCommittedTx.id)}
                >
                  一键撤回
                </Button>
              )}
              {inShell && activeFolderToOpen && (
                <Button
                  size="sm"
                  variant="ghost"
                  icon={<FolderOpen size={12} />}
                  onClick={() => void openInExplorer(activeFolderToOpen, false)}
                >
                  打开目录
                </Button>
              )}
            </div>
          </div>

          <div className={s.oneScreenRightBody}>
            <div style={{ padding: "0 12px" }}>
              <TaskStatusPanel task={task} />
            </div>

            {resultTab === "preview" && (
              <>
                {plan?.hasConflict && (
                  <div style={{ padding: "10px 14px", borderBottom: "1px solid var(--border)" }}>
                    <Alert tone="danger" icon={<AlertTriangle />} title={`检测到 ${plan.conflictCount} 处同名冲突`}>
                      请调整起始序号、手工序号、命名模板或输出目录后再执行重命名。
                    </Alert>
                  </div>
                )}
                {items.length === 0 ? (
                  <div style={{ padding: 24 }}>
                    <EmptyState
                      cat
                      compact
                      title="尚未生成改名对比预览"
                      description="在左侧选好视频文件夹与命名规则后，点击「一键预览改名」即可实时查看改名前后对比（主章严格优先于续章），并可逐行手改序号。"
                      action={
                        <Button size="sm" icon={<Search size={13} />} onClick={() => void previewRename()}>
                          一键预览改名
                        </Button>
                      }
                    />
                  </div>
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
                        width: 56,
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
                        width: 122,
                        render: (it: any) => {
                          const key = String(it.sourcePath || it.sourceName || it.rowIndex);
                          const customVal = manualNumbers[key];
                          return (
                            <Input
                              size="sm"
                              type="number"
                              min={0}
                              mono
                              style={{ width: 84 }}
                              value={customVal !== undefined ? String(customVal) : String(it.number ?? it.rowIndex)}
                              onChange={(e) => handleManualNumberChange(it, e.target.value)}
                            />
                          );
                        },
                      },
                      {
                        key: "key",
                        title: "解析章号",
                        width: 132,
                        render: (it: any) => (
                          <span className="hh-xs hh-mono hh-muted">
                            主章:{it.sortKey?.mainNumber}
                            {it.sortKey?.hasSubChapter
                              ? ` 续:${(it.sortKey.subNumbers || []).join("-")}`
                              : " (主章优先)"}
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
                        title: "状态",
                        width: 96,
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
                  <div style={{ padding: 24 }}>
                    <EmptyState
                      compact
                      title="暂无历史重命名事务"
                      description="执行批量重命名后，事务记录会自动保存在此，随时支持一键撤回恢复原文件名。"
                    />
                  </div>
                ) : (
                  <div className={s.listCol}>
                    {transactions.map((tx: any) => (
                      <div key={tx.id} className={s.logItem}>
                        <div className="hh-row hh-between hh-gap-2">
                          <span className="hh-strong">
                            事务 <code className="hh-mono">{tx.id}</code> ({tx.itemCount} 个文件)
                          </span>
                          <Badge tone={tx.status === "rolled_back" ? "warning" : "success"}>
                            {tx.status === "rolled_back" ? "已原名撤回" : "已生效"}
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
                              icon={<RotateCcw size={12} />}
                              loading={task.isBusy(`rollback:${tx.id}`)}
                              onClick={() => void rollbackTx(tx.id)}
                            >
                              一键原名撤回
                            </Button>
                          )}
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
