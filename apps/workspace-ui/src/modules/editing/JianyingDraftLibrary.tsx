import { useCallback, useEffect, useMemo, useState } from "react";
import {
  AlertTriangle,
  Archive,
  Download,
  FolderOpen,
  Layers,
  Library,
  Recycle,
  RefreshCw,
  RotateCcw,
  Split,
  Upload,
  WandSparkles,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api } from "@/core/api";
import { copyText } from "@/core/format";
import { navigate } from "@/core/router";
import {
  Alert,
  Badge,
  Button,
  EmptyState,
  Page,
  PageHeader,
  Panel,
  SearchInput,
  Segmented,
  StatCard,
  Table,
  Tabs,
  Tooltip,
  toast,
} from "@/ui";
import { useEditStore } from "./editStore";
import { fmtUsToSec } from "./editTypes";
import { useEditingRuntime } from "./SandboxBar";
import { SandboxPathInput } from "./SandboxPathInput";
import { TaskStatusPanel } from "./TaskStatusPanel";
import { useEditTask } from "./useEditTask";
import s from "./editing.module.css";

const STATUS_FILTERS = [
  { value: "ALL", label: "全部" },
  { value: "新增", label: "新增" },
  { value: "已有同步", label: "已有同步" },
  { value: "待补素材", label: "待补素材" },
  { value: "缺在用素材", label: "缺在用素材" },
];

export default function JianyingDraftLibrary({ tool }: ToolPageProps) {
  useEditingRuntime();

  const overview = useEditStore((st) => st.libraryOverview);
  const patchStore = useEditStore((st) => st.patch);
  const task = useEditTask();

  const [draftsRoot, setDraftsRoot] = useState("drafts");
  const [restoreTargetDir, setRestoreTargetDir] = useState("drafts");
  const [tab, setTab] = useState<"local" | "archived" | "recycled">("local");
  const [statusFilter, setStatusFilter] = useState("ALL");
  const [query, setQuery] = useState("");
  const [libEnv, setLibEnv] = useState<any>(null);

  useEffect(() => {
    api<{ env?: any }>("/api/v1/editing/tools/env")
      .then((res) => {
        if (res?.env) setLibEnv(res.env);
      })
      .catch(() => undefined);
  }, []);

  const refreshOverview = useCallback(
    async (silent = false) => {
      const root = draftsRoot.trim() || "drafts";
      const data = await task.run(
        "refresh",
        "扫描校验草稿库",
        () => api<any>(`/api/v1/editing/draft-library/overview?draftsRoot=${encodeURIComponent(root)}`),
        silent ? {} : { success: "草稿库 SHA-256 清单校验已刷新" }
      );
      if (data) {
        patchStore({ libraryOverview: data });
      }
    },
    [draftsRoot, task, patchStore]
  );

  useEffect(() => {
    if (overview === null) {
      refreshOverview(true);
    }
  }, [overview, refreshOverview]);

  const archiveDraft = async (draftDir: string, draftName: string) => {
    const res = await task.run(
      `archive:${draftDir}`,
      "归档草稿入库",
      () =>
        api("/api/v1/editing/draft-library/archive", {
          method: "POST",
          body: { draftDir, dramaTitle: draftName },
        }),
      { success: "已计算全文件 SHA-256 清单并归档入库" }
    );
    if (res) await refreshOverview(true);
  };

  const restoreArchived = async (archiveId: string) => {
    const root = restoreTargetDir.trim() || draftsRoot.trim() || "drafts";
    const res = await task.run(
      `restore:${archiveId}`,
      "校验还原草稿与外部素材",
      () =>
        api<{ restoredPath: string }>("/api/v1/editing/draft-library/restore", {
          method: "POST",
          body: { archiveId, targetDraftsRoot: root },
        }),
      { success: (r) => `SHA-256 校验通过，外部素材已归集并无损重映射至：${r.restoredPath}` }
    );
    if (res) await refreshOverview(true);
  };

  const recycleDraft = async (draftDir: string) => {
    const res = await task.run(
      `recycle:${draftDir}`,
      "移入安全回收区",
      () =>
        api("/api/v1/editing/draft-library/recycle", {
          method: "POST",
          body: { draftDir, reason: "人工安全隔离移入 .huahua-草稿回收" },
        }),
      { success: "已安全移入 .huahua-草稿回收，随时可一键原位恢复" }
    );
    if (res) await refreshOverview(true);
  };

  const recoverRecycled = async (recycleId: string) => {
    const res = await task.run(
      `recover:${recycleId}`,
      "原位无损恢复",
      () =>
        api("/api/v1/editing/draft-library/recover", {
          method: "POST",
          body: { recycleId },
        }),
      { success: "草稿已从 .huahua-草稿回收 原位无损恢复" }
    );
    if (res) await refreshOverview(true);
  };

  const localDrafts: any[] = overview?.localDrafts || [];
  const archivedItems: any[] = overview?.archivedItems || [];
  const recycledItems: any[] = overview?.recycledItems || [];

  const missingCount = useMemo(
    () => localDrafts.filter((d) => d.libraryStatus === "待补素材" || d.libraryStatus === "缺在用素材").length,
    [localDrafts]
  );

  const filteredLocal = useMemo(() => {
    const q = query.trim().toLowerCase();
    return localDrafts.filter((d) => {
      if (statusFilter !== "ALL" && d.libraryStatus !== statusFilter) return false;
      if (!q) return true;
      return String(d.draftName || "").toLowerCase().includes(q) || String(d.bundleSha256 || "").toLowerCase().includes(q);
    });
  }, [localDrafts, statusFilter, query]);

  const copySha = async (sha: string) => {
    if (!sha) return;
    if (await copyText(sha)) toast.success("已复制完整 SHA-256 指纹");
  };

  return (
    <Page width="full">
      <PageHeader
        icon={<tool.Icon />}
        title="剪映小工具 · 草稿共享库与跨机搬家"
        description="剪映小工具套件（可持续扩展）：全文件 SHA-256 核验 + 外部素材自动收集打包 + 跨电脑无损路径重映射与安全回收保护"
        badge={
          <div className="hh-row hh-gap-1">
            <Badge tone="accent">剪映小工具套件</Badge>
            <Badge tone={libEnv?.draftLibrary?.available ? "success" : "info"}>
              {libEnv?.draftLibrary?.available ? "library.py + 无损外部素材收集就绪" : "无损素材收集 + 跨机重映射"}
            </Badge>
          </div>
        }
        actions={
          <div className="hh-row hh-row-wrap hh-gap-2" style={{ alignItems: "center" }}>
            <SandboxPathInput
              mode="folder"
              size="sm"
              style={{ width: 280 }}
              value={draftsRoot}
              onChange={(v) => {
                setDraftsRoot(v);
                setRestoreTargetDir((prev) => (prev === draftsRoot || !prev ? v : prev));
              }}
              title="选择剪映草稿库扫描目录"
            />
            <Button size="sm" variant="primary" icon={<RefreshCw />} loading={task.isBusy("refresh")} onClick={() => refreshOverview(false)}>
              扫描校验状态
            </Button>
          </div>
        }
      />

      <div className={s.suiteStrip}>
        <div className="hh-row hh-gap-2" style={{ alignItems: "center" }}>
          <Layers size={15} style={{ color: "var(--accent-text)" }} />
          <span className="hh-strong hh-small">剪映小工具扩展套件</span>
          <Badge tone="accent">当前：草稿共享库与搬家</Badge>
        </div>
        <div className="hh-row hh-gap-2">
          <Button size="sm" variant="soft" icon={<WandSparkles size={13} />} onClick={() => navigate("jianying-batch")}>
            批量体检与改写
          </Button>
          <Button size="sm" variant="ghost" icon={<Split size={13} />} onClick={() => navigate("series-workflow")}>
            草稿直接分集
          </Button>
        </div>
      </div>

      <TaskStatusPanel task={task} />

      <div className={s.statsRow}>
        <StatCard label="工作区草稿" value={localDrafts.length} unit="份" icon={<FolderOpen />} onClick={() => setTab("local")} />
        <StatCard label="共享库已归档" value={archivedItems.length} unit="份" icon={<Archive />} onClick={() => setTab("archived")} />
        <StatCard label="回收保护区" value={recycledItems.length} unit="份" icon={<Recycle />} onClick={() => setTab("recycled")} />
        <StatCard
          label="缺素材待处理"
          value={missingCount}
          unit="份"
          icon={<AlertTriangle />}
          onClick={() => {
            setTab("local");
            setStatusFilter("缺在用素材");
          }}
        />
      </div>

      <Panel flush>
        <div style={{ padding: "8px 16px 0" }}>
          <Tabs
            value={tab}
            onChange={setTab}
            items={[
              { value: "local", label: "工作区草稿清单", icon: <FolderOpen size={14} />, count: localDrafts.length },
              { value: "archived", label: "共享库归档版本", icon: <Library size={14} />, count: archivedItems.length },
              { value: "recycled", label: ".huahua-草稿回收", icon: <Recycle size={14} />, count: recycledItems.length },
            ]}
          />
        </div>

        {tab === "local" && (
          <>
            <div className="hh-row hh-row-wrap hh-between hh-gap-2" style={{ padding: "12px 16px", borderBottom: "1px solid var(--border)" }}>
              <Segmented value={statusFilter} onChange={setStatusFilter} items={STATUS_FILTERS} />
              <SearchInput size="sm" style={{ width: 200 }} value={query} onChange={setQuery} placeholder="搜索草稿名或指纹…" />
            </div>
            {filteredLocal.length === 0 && !task.isBusy("refresh") ? (
              <EmptyState
                cat
                compact
                title="当前筛选下暂无草稿"
                description="请切换状态筛选，或在右上角选择本机剪映草稿目录后点击「扫描校验状态」。"
              />
            ) : (
              <Table
                flush
                compact
                loading={task.isBusy("refresh")}
                data={filteredLocal}
                rowKey={(d: any, i) => d.draftPath || `${d.draftName}-${i}`}
                columns={[
                  {
                    key: "name",
                    title: "草稿名",
                    sortValue: (d: any) => d.draftName || "",
                    render: (d: any) => (
                      <div className={s.pathCell}>
                        <span className="hh-strong">{d.draftName}</span>
                        <span className={s.pathSub}>{d.draftPath}</span>
                      </div>
                    ),
                  },
                  {
                    key: "status",
                    title: "状态分类",
                    width: 112,
                    render: (d: any) => (
                      <Badge tone={d.libraryStatus === "已有同步" ? "success" : d.libraryStatus === "新增" ? "warning" : "danger"}>
                        {d.libraryStatus}
                      </Badge>
                    ),
                  },
                  {
                    key: "sha",
                    title: "整包 SHA-256 指纹",
                    width: 170,
                    render: (d: any) => (
                      <Tooltip content="点击复制完整 SHA-256">
                        <button
                          type="button"
                          className="hh-btn hh-btn--ghost hh-btn--sm hh-mono"
                          style={{ padding: "2px 6px", height: "auto" }}
                          onClick={() => copySha(d.bundleSha256)}
                        >
                          {(d.bundleSha256 || "").slice(0, 16)}…
                        </button>
                      </Tooltip>
                    ),
                  },
                  {
                    key: "dur",
                    title: "时长",
                    width: 82,
                    numeric: true,
                    sortValue: (d: any) => Number(d.durationUs || 0),
                    render: (d: any) => <span className="hh-mono">{fmtUsToSec(d.durationUs)}</span>,
                  },
                  {
                    key: "act",
                    title: "操作",
                    width: 220,
                    render: (d: any) => (
                      <div className="hh-row hh-gap-1">
                        <Button
                          size="sm"
                          variant="soft"
                          icon={<Upload />}
                          loading={task.isBusy(`archive:${d.draftPath}`)}
                          onClick={() => archiveDraft(d.draftPath, d.draftName)}
                        >
                          归档入库
                        </Button>
                        <Button
                          size="sm"
                          variant="ghost"
                          icon={<Recycle />}
                          loading={task.isBusy(`recycle:${d.draftPath}`)}
                          onClick={() => recycleDraft(d.draftPath)}
                        >
                          移入回收
                        </Button>
                      </div>
                    ),
                  },
                ]}
              />
            )}
          </>
        )}

        {tab === "archived" && (
          <>
            <div className="hh-row hh-row-wrap hh-between hh-gap-2" style={{ padding: "12px 16px", borderBottom: "1px solid var(--border)", alignItems: "center" }}>
              <span className="hh-xs hh-muted">
                还原草稿时将自动把归档内的外部素材释放到 <code className="hh-mono">归集素材/</code> 并 100% 无损重映射全部路径（保留特效/滤镜/关键帧）
              </span>
              <div className="hh-row hh-gap-2" style={{ alignItems: "center" }}>
                <span className="hh-xs hh-strong">还原目标目录：</span>
                <SandboxPathInput
                  mode="folder"
                  size="sm"
                  style={{ width: 280 }}
                  value={restoreTargetDir}
                  onChange={setRestoreTargetDir}
                  title="选择草稿还原目标目录"
                />
              </div>
            </div>
            {archivedItems.length === 0 ? (
              <EmptyState compact title="共享库暂无归档记录" description="在「工作区草稿清单」中点击「归档入库」即可生成带 SHA-256 校验与外部素材收集的便携搬家包。" />
            ) : (
              <Table
                flush
                compact
                data={archivedItems}
                rowKey={(a: any) => a.id}
                columns={[
                  {
                    key: "drama",
                    title: "剧集 / 草稿",
                    render: (a: any) => (
                      <div className={s.pathCell}>
                        <span className="hh-strong">
                          {a.dramaTitle} {a.episodeLabel ? `· ${a.episodeLabel}` : ""}
                        </span>
                        <span className={s.pathSub}>{a.draftName}</span>
                      </div>
                    ),
                  },
                  {
                    key: "sha",
                    title: "SHA-256 校验指纹",
                    width: 170,
                    render: (a: any) => (
                      <Tooltip content="点击复制完整 SHA-256">
                        <button
                          type="button"
                          className="hh-btn hh-btn--ghost hh-btn--sm hh-mono"
                          style={{ padding: "2px 6px", height: "auto" }}
                          onClick={() => copySha(a.bundleSha256)}
                        >
                          {(a.bundleSha256 || "").slice(0, 14)}…
                        </button>
                      </Tooltip>
                    ),
                  },
                  {
                    key: "act",
                    title: "跨电脑无损还原",
                    width: 210,
                    render: (a: any) => (
                      <Button
                        size="sm"
                        variant="soft"
                        icon={<Download />}
                        loading={task.isBusy(`restore:${a.id}`)}
                        onClick={() => restoreArchived(a.id)}
                      >
                        校验还原至目标目录
                      </Button>
                    ),
                  },
                ]}
              />
            )}
          </>
        )}

        {tab === "recycled" && (
          <>
            <div style={{ padding: "12px 16px", borderBottom: "1px solid var(--border)" }}>
              <Alert tone="info" title="非破坏性隔离保护">
                缺素材草稿或手动清理的草稿统一移入 <code className="hh-mono">.huahua-草稿回收</code> 隔离目录，支持随时一键无损原位恢复。
              </Alert>
            </div>
            {recycledItems.length === 0 ? (
              <EmptyState compact title="回收保护区为空" description="没有被隔离的草稿文件。" />
            ) : (
              <Table
                flush
                compact
                data={recycledItems}
                rowKey={(r: any) => r.id}
                columns={[
                  { key: "name", title: "原草稿名", render: (r: any) => <span className="hh-strong">{r.draftName}</span> },
                  {
                    key: "reason",
                    title: "移入原因与路径",
                    render: (r: any) => (
                      <div className={s.pathCell}>
                        <span className="hh-small hh-muted">{r.reason}</span>
                        <span className={s.pathSub}>{r.recycleDisplay}</span>
                      </div>
                    ),
                  },
                  {
                    key: "act",
                    title: "无损恢复",
                    width: 150,
                    render: (r: any) => (
                      <Button
                        size="sm"
                        variant="soft"
                        icon={<RotateCcw />}
                        loading={task.isBusy(`recover:${r.id}`)}
                        onClick={() => recoverRecycled(r.id)}
                      >
                        一键原位恢复
                      </Button>
                    ),
                  },
                ]}
              />
            )}
          </>
        )}
      </Panel>
    </Page>
  );
}
