import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  AlertTriangle,
  Archive,
  CheckSquare,
  Download,
  ExternalLink,
  FolderInput,
  FolderOpen,
  HardDriveDownload,
  Layers,
  Library,
  Link2,
  Recycle,
  RefreshCw,
  RotateCcw,
  Scissors,
  Split,
  Square,
  Trash2,
  Upload,
  WandSparkles,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg } from "@/core/api";
import { isInDesktopShell, openInExplorer } from "@/core/desktop";
import { copyText, fmtBytes } from "@/core/format";
import { navigate } from "@/core/router";
import {
  Alert,
  Badge,
  Button,
  Dialog,
  EmptyState,
  Field,
  Page,
  PageHeader,
  Panel,
  PathPicker,
  SearchInput,
  Segmented,
  StatCard,
  Table,
  Tabs,
  Tag,
  Tooltip,
  toast,
} from "@/ui";
import { useEditStore } from "./editStore";
import { fmtUsToSec } from "./editTypes";
import { useEditingRuntime } from "./SandboxBar";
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

type MigrateMode = "junction" | "copy";

function getDraftBytes(d: any): number {
  return Number(d?.sizeBytes ?? d?.totalSizeBytes ?? d?.bundleSizeBytes ?? d?.diskBytes ?? 0) || 0;
}

function shortRootLabel(p: string): string {
  const clean = p.replace(/[\\/]+$/, "");
  if (/JianyingPro/i.test(clean)) return `剪映专业版 (${clean.slice(0, 3)}…)`;
  if (/CapCut/i.test(clean)) return `CapCut 国际版 (${clean.slice(0, 3)}…)`;
  const parts = clean.split(/[\\/]/);
  return parts.length > 2 ? `${parts[0]}\\…\\${parts[parts.length - 1]}` : clean;
}

export default function JianyingDraftLibrary({ tool }: ToolPageProps) {
  useEditingRuntime();
  const inShell = isInDesktopShell();

  const overview = useEditStore((st) => st.libraryOverview);
  const patchStore = useEditStore((st) => st.patch);
  const task = useEditTask();

  const [draftsRoot, setDraftsRoot] = useState("drafts");
  const [restoreTargetDir, setRestoreTargetDir] = useState("drafts");
  const [detectedRoots, setDetectedRoots] = useState<string[]>([]);
  const [tab, setTab] = useState<"local" | "archived" | "recycled">("local");
  const [statusFilter, setStatusFilter] = useState("ALL");
  const [query, setQuery] = useState("");
  const [libEnv, setLibEnv] = useState<any>(null);

  // 多选 / 全选状态
  const [selectedPaths, setSelectedPaths] = useState<Set<string>>(() => new Set());

  // 批量零占原盘迁移弹窗状态
  const [migrateOpen, setMigrateOpen] = useState(false);
  const [migratePaths, setMigratePaths] = useState<string[]>([]);
  const [migrateTargetDir, setMigrateTargetDir] = useState("");
  const [migrateMode, setMigrateMode] = useState<MigrateMode>("junction");
  const [migrating, setMigrating] = useState(false);

  // 批量删除 / 直接彻底删除确认弹窗状态
  const [deleteConfirmPaths, setDeleteConfirmPaths] = useState<string[]>([]);
  const [deletingBatch, setDeletingBatch] = useState(false);
  const [openingJyPath, setOpeningJyPath] = useState("");

  const initScanDoneRef = useRef(false);

  const refreshOverview = useCallback(
    async (silent = false, overrideRoot?: string) => {
      const root = (overrideRoot !== undefined ? overrideRoot : draftsRoot).trim() || "drafts";
      const data = await task.run(
        "refresh",
        "扫描本机剪映草稿库",
        () => api<any>(`/api/v1/editing/draft-library/overview?draftsRoot=${encodeURIComponent(root)}`),
        silent ? {} : { success: "已刷新剪映草稿清单与校验状态" }
      );
      if (data) {
        patchStore({ libraryOverview: data });
      }
    },
    [draftsRoot, task, patchStore]
  );

  // 启动时自动探测本机真实剪映草稿目录（解决默认 "drafts" 导致剪映无法识别到草稿的问题）
  useEffect(() => {
    let cancelled = false;
    api<{ env?: any; jianyingDrafts?: string; jianyingDraftRoots?: string[] }>("/api/v1/editing/tools/env")
      .then((res) => {
        if (cancelled) return;
        const env = res?.env || res || {};
        setLibEnv(env);

        const primary = String(env?.jianyingDrafts || "").trim();
        const extraRoots: string[] = Array.isArray(env?.jianyingDraftRoots)
          ? env.jianyingDraftRoots.map((x: unknown) => String(x || "").trim()).filter(Boolean)
          : [];
        const uniqueRoots = Array.from(new Set([primary, ...extraRoots].filter(Boolean)));
        if (uniqueRoots.length > 0) {
          setDetectedRoots(uniqueRoots);
        }

        const bestRoot = primary || uniqueRoots[0] || "";
        if (bestRoot) {
          setDraftsRoot((prev) => {
            const next = !prev || prev === "drafts" ? bestRoot : prev;
            if (!initScanDoneRef.current) {
              initScanDoneRef.current = true;
              void refreshOverview(true, next);
            }
            return next;
          });
          setRestoreTargetDir((prev) => (!prev || prev === "drafts" ? bestRoot : prev));
        } else if (!initScanDoneRef.current) {
          initScanDoneRef.current = true;
          void refreshOverview(true, "drafts");
        }
      })
      .catch(() => {
        if (!cancelled && !initScanDoneRef.current) {
          initScanDoneRef.current = true;
          void refreshOverview(true, "drafts");
        }
      });
    return () => {
      cancelled = true;
    };
  }, [refreshOverview]);

  const handleSwitchRoot = (nextRoot: string) => {
    setDraftsRoot(nextRoot);
    setRestoreTargetDir((prev) => (!prev || prev === "drafts" || prev === draftsRoot ? nextRoot : prev));
    setSelectedPaths(new Set());
    void refreshOverview(false, nextRoot);
  };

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

  const handleOpenInJianying = async (draftPath: string, draftName?: string) => {
    if (!draftPath) return;
    setOpeningJyPath(draftPath);
    try {
      const res = await api<{ ok?: boolean; message?: string }>("/api/v1/editing/draft-library/open-in-jianying", {
        method: "POST",
        body: { draftPath },
      });
      toast.success(res?.message || `已唤起剪映并定位草稿「${draftName || ""}」`);
    } catch (e) {
      if (inShell) {
        await openInExplorer(draftPath, false);
        toast.info("已在资源管理器中定位该草稿目录，剪映专业版草稿列表中可直接点击打开");
      } else {
        toast.error("唤起剪映失败：" + errMsg(e));
      }
    } finally {
      setOpeningJyPath("");
    }
  };

  const openBatchMigrateDialog = (paths: string[]) => {
    if (paths.length === 0) {
      toast.warning("请先勾选至少 1 份要导出或迁移的剪映草稿");
      return;
    }
    setMigratePaths(paths);
    setMigrateOpen(true);
  };

  const handleExecuteBatchMigrate = async () => {
    if (migratePaths.length === 0) return;
    if (!migrateTargetDir.trim()) {
      toast.warning("请先选择导出/迁移目标目录（例如 D:\\剪映草稿存储库 或外置移动硬盘目录）");
      return;
    }
    setMigrating(true);
    try {
      const res = await api<{
        ok?: boolean;
        migratedCount?: number;
        freedBytes?: number;
        message?: string;
      }>("/api/v1/editing/draft-library/batch-migrate", {
        method: "POST",
        body: {
          draftPaths: migratePaths,
          targetRoot: migrateTargetDir.trim(),
          targetDir: migrateTargetDir.trim(),
          mode: migrateMode,
          createJunction: migrateMode === "junction",
          registerJianying: true,
          registerJianyingMeta: true,
          draftsRoot: draftsRoot.trim() || "drafts",
        },
      });
      const cnt = res?.migratedCount ?? migratePaths.length;
      const freedNote =
        res?.freedBytes && res.freedBytes > 0 ? `，已释放原盘空间 ${fmtBytes(res.freedBytes)}` : "";
      toast.success(
        res?.message ||
          (migrateMode === "junction"
            ? `已无感迁移 ${cnt} 份草稿至新位置${freedNote}（原位已建目录联接，剪映内仍可直接打开！）`
            : `已将 ${cnt} 份草稿完整复制备份到新位置`)
      );
      setMigrateOpen(false);
      setSelectedPaths(new Set());
      await refreshOverview(true);
    } catch (e) {
      toast.error("批量迁移失败：" + errMsg(e));
    } finally {
      setMigrating(false);
    }
  };

  const handleExecuteBatchDelete = async (permanent: boolean) => {
    if (deleteConfirmPaths.length === 0) return;
    setDeletingBatch(true);
    try {
      try {
        const res = await api<{ deletedCount?: number; freedBytes?: number; message?: string }>(
          "/api/v1/editing/draft-library/batch-delete",
          {
            method: "POST",
            body: {
              draftPaths: deleteConfirmPaths,
              permanent,
              draftsRoot: draftsRoot.trim() || "drafts",
            },
          }
        );
        const cnt = res?.deletedCount ?? deleteConfirmPaths.length;
        const freed = res?.freedBytes ? `（释放 ${fmtBytes(res.freedBytes)}）` : "";
        toast.success(
          res?.message ||
            (permanent
              ? `已直接彻底删除 ${cnt} 份草稿${freed}`
              : `已将 ${cnt} 份草稿移入安全回收站`)
        );
      } catch (err) {
        if (!permanent) {
          // Fallback to single recycle endpoint if batch-delete not yet available
          for (const p of deleteConfirmPaths) {
            await api("/api/v1/editing/draft-library/recycle", {
              method: "POST",
              body: { draftDir: p, reason: "批量安全移入 .huahua-草稿回收" },
            });
          }
          toast.success(`已将 ${deleteConfirmPaths.length} 份草稿移入安全回收保护区`);
        } else {
          throw err;
        }
      }
      setDeleteConfirmPaths([]);
      setSelectedPaths(new Set());
      await refreshOverview(true);
    } catch (e) {
      toast.error("删除失败：" + errMsg(e));
    } finally {
      setDeletingBatch(false);
    }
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
      const hay = [
        d.draftName,
        d.draftPath,
        d.migratedTo,
        d.targetPath,
        d.bundleSha256,
      ]
        .filter(Boolean)
        .join(" ")
        .toLowerCase();
      return hay.includes(q);
    });
  }, [localDrafts, statusFilter, query]);

  // Keep selectedPaths clean when draft list changes
  const validPathSet = useMemo(() => new Set(localDrafts.map((d) => String(d.draftPath || "")).filter(Boolean)), [localDrafts]);

  const activeSelectedPaths = useMemo(
    () => Array.from(selectedPaths).filter((p) => validPathSet.has(p)),
    [selectedPaths, validPathSet]
  );

  const selectedTotalBytes = useMemo(() => {
    if (activeSelectedPaths.length === 0) return 0;
    const set = new Set(activeSelectedPaths);
    return localDrafts.reduce((sum, d) => (set.has(d.draftPath) ? sum + getDraftBytes(d) : sum), 0);
  }, [activeSelectedPaths, localDrafts]);

  const allFilteredSelected =
    filteredLocal.length > 0 && filteredLocal.every((d) => d.draftPath && selectedPaths.has(d.draftPath));

  const toggleSelectRow = (draftPath: string) => {
    if (!draftPath) return;
    setSelectedPaths((prev) => {
      const next = new Set(prev);
      if (next.has(draftPath)) next.delete(draftPath);
      else next.add(draftPath);
      return next;
    });
  };

  const handleSelectAllFiltered = () => {
    if (allFilteredSelected) {
      setSelectedPaths((prev) => {
        const next = new Set(prev);
        filteredLocal.forEach((d) => d.draftPath && next.delete(d.draftPath));
        return next;
      });
    } else {
      setSelectedPaths((prev) => {
        const next = new Set(prev);
        filteredLocal.forEach((d) => d.draftPath && next.add(d.draftPath));
        return next;
      });
    }
  };

  const handleInvertFiltered = () => {
    setSelectedPaths((prev) => {
      const next = new Set(prev);
      filteredLocal.forEach((d) => {
        if (!d.draftPath) return;
        if (next.has(d.draftPath)) next.delete(d.draftPath);
        else next.add(d.draftPath);
      });
      return next;
    });
  };

  const copySha = async (sha: string) => {
    if (!sha) return;
    if (await copyText(sha)) toast.success("已复制完整 SHA-256 指纹");
  };

  return (
    <Page width="full">
      <PageHeader
        icon={<tool.Icon />}
        title="剪映小工具 · 草稿管理、零占C盘批量迁移与共享库"
        description="自动识别本机剪映专业版草稿目录 · 支持草稿快速搜索、全选多选、零占原盘软链迁移（释放C盘且剪映直接打开）及批量彻底删除"
        badge={
          <div className="hh-row hh-gap-1">
            <Badge tone="accent">剪映草稿自动识别</Badge>
            <Badge tone={libEnv?.jianyingDrafts ? "success" : "info"}>
              {libEnv?.jianyingDrafts ? "已直连本机剪映目录" : "支持手动指定任意草稿目录"}
            </Badge>
          </div>
        }
        actions={
          <div className="hh-row hh-row-wrap hh-gap-2" style={{ alignItems: "center" }}>
            <div style={{ width: 320 }}>
              <PathPicker
                mode="folder"
                size="sm"
                value={draftsRoot}
                onChange={(v) => handleSwitchRoot(v)}
                title="浏览选择剪映草稿目录 (com.lveditor.draft)"
                placeholder="浏览选择剪映草稿目录…"
              />
            </div>
            <Button
              size="sm"
              variant="primary"
              icon={<RefreshCw size={14} />}
              loading={task.isBusy("refresh")}
              onClick={() => void refreshOverview(false)}
            >
              立即扫描草稿
            </Button>
          </div>
        }
      />

      {/* 自动探测到的剪映 / CapCut 草稿根目录快捷切换条 */}
      <div className={s.suiteStrip} style={{ flexWrap: "wrap", gap: 8 }}>
        <div className="hh-row-wrap hh-gap-2" style={{ alignItems: "center" }}>
          <Layers size={15} style={{ color: "var(--accent-text)" }} />
          <span className="hh-strong hh-small">剪映草稿目录：</span>
          {detectedRoots.length > 0 ? (
            detectedRoots.map((rt) => (
              <Tag key={rt} active={draftsRoot === rt} onClick={() => handleSwitchRoot(rt)}>
                {shortRootLabel(rt)}
              </Tag>
            ))
          ) : (
            <span className="hh-xs hh-muted">
              当前扫描路径：<code className="hh-mono">{draftsRoot}</code>（可在右上角浏览选择本机 JianyingPro Drafts 文件夹）
            </span>
          )}
          {inShell && draftsRoot && draftsRoot !== "drafts" && (
            <Button
              size="sm"
              variant="ghost"
              icon={<FolderOpen size={12} />}
              onClick={() => void openInExplorer(draftsRoot, false)}
            >
              资源管理器打开
            </Button>
          )}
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
        <StatCard label="当前识别草稿" value={localDrafts.length} unit="份" icon={<FolderOpen />} onClick={() => setTab("local")} />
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
              { value: "local", label: "剪映草稿清单", icon: <FolderOpen size={14} />, count: localDrafts.length },
              { value: "archived", label: "共享库归档版本", icon: <Library size={14} />, count: archivedItems.length },
              { value: "recycled", label: ".huahua-草稿回收", icon: <Recycle size={14} />, count: recycledItems.length },
            ]}
          />
        </div>

        {tab === "local" && (
          <>
            {/* 搜索 + 全选/反选 + 批量零占原盘导出迁移 + 批量删除 工具栏 */}
            <div
              className="hh-col hh-gap-2"
              style={{ padding: "12px 16px", borderBottom: "1px solid var(--border)" }}
            >
              <div className="hh-row hh-row-wrap hh-between hh-gap-2">
                <div className="hh-row-wrap hh-gap-2" style={{ alignItems: "center" }}>
                  <SearchInput
                    size="sm"
                    style={{ width: 250 }}
                    value={query}
                    onChange={setQuery}
                    placeholder="按草稿名称、迁移位置搜索…"
                  />
                  <Segmented value={statusFilter} onChange={setStatusFilter} items={STATUS_FILTERS} />
                </div>

                <div className="hh-row-wrap hh-gap-2" style={{ alignItems: "center" }}>
                  <Button
                    size="sm"
                    variant={allFilteredSelected ? "soft" : "ghost"}
                    icon={allFilteredSelected ? <CheckSquare size={13} /> : <Square size={13} />}
                    onClick={handleSelectAllFiltered}
                    disabled={filteredLocal.length === 0}
                  >
                    {allFilteredSelected ? "取消全选" : "全选当前列表"}
                  </Button>
                  <Button
                    size="sm"
                    variant="ghost"
                    onClick={handleInvertFiltered}
                    disabled={filteredLocal.length === 0}
                  >
                    反选
                  </Button>
                  {activeSelectedPaths.length > 0 && (
                    <Button size="sm" variant="ghost" onClick={() => setSelectedPaths(new Set())}>
                      清空选择
                    </Button>
                  )}
                </div>
              </div>

              {/* 批量操作主行动栏 */}
              <div
                className="hh-row-wrap hh-between hh-gap-2"
                style={{
                  padding: "8px 12px",
                  borderRadius: "var(--r-sm)",
                  background: activeSelectedPaths.length > 0 ? "var(--accent-soft)" : "var(--surface-2)",
                  border: activeSelectedPaths.length > 0 ? "1px solid var(--accent)" : "1px solid var(--border)",
                  alignItems: "center",
                }}
              >
                <div className="hh-row-wrap hh-gap-2" style={{ alignItems: "center" }}>
                  <Badge tone={activeSelectedPaths.length > 0 ? "accent" : "neutral"}>
                    已选 {activeSelectedPaths.length} / {filteredLocal.length} 项
                  </Badge>
                  {selectedTotalBytes > 0 && (
                    <Badge tone="info">已选总占用：{fmtBytes(selectedTotalBytes)}</Badge>
                  )}
                  <span className="hh-xs hh-muted">
                    迁移后自动建立原位软链/目录联接：C盘 0 占用，剪映首页无需导入即可直接识别打开，且此处依然可随时搜索管理
                  </span>
                </div>

                <div className="hh-row-wrap hh-gap-2">
                  <Button
                    size="sm"
                    variant="primary"
                    icon={<HardDriveDownload size={13} />}
                    disabled={activeSelectedPaths.length === 0}
                    onClick={() => openBatchMigrateDialog(activeSelectedPaths)}
                  >
                    批量导出/迁移释放空间 ({activeSelectedPaths.length})
                  </Button>
                  <Button
                    size="sm"
                    variant="soft"
                    icon={<Scissors size={13} />}
                    disabled={activeSelectedPaths.length === 0}
                    loading={Boolean(openingJyPath)}
                    onClick={() => void handleOpenInJianying(activeSelectedPaths[0])}
                  >
                    在剪映中打开
                  </Button>
                  <Button
                    size="sm"
                    variant="danger-ghost"
                    icon={<Trash2 size={13} />}
                    disabled={activeSelectedPaths.length === 0}
                    onClick={() => setDeleteConfirmPaths(activeSelectedPaths)}
                  >
                    批量删除 ({activeSelectedPaths.length})
                  </Button>
                </div>
              </div>
            </div>

            {filteredLocal.length === 0 && !task.isBusy("refresh") ? (
              <EmptyState
                cat
                compact
                title={query.trim() ? "未搜索到匹配的剪映草稿" : "当前目录下未扫描到剪映草稿"}
                description={
                  query.trim()
                    ? "请尝试更换草稿名称关键词或清空搜索框"
                    : "请在右上角点击浏览选择本机剪映草稿目录（通常位于 AppData\\Local\\JianyingPro\\User Data\\Projects\\com.lveditor.draft），再点击「立即扫描草稿」。"
                }
                action={
                  query.trim() ? (
                    <Button size="sm" onClick={() => setQuery("")}>
                      清空搜索
                    </Button>
                  ) : undefined
                }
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
                    key: "sel",
                    title: "选择",
                    width: 46,
                    render: (d: any) => (
                      <input
                        type="checkbox"
                        checked={Boolean(d.draftPath && selectedPaths.has(d.draftPath))}
                        onChange={() => toggleSelectRow(d.draftPath)}
                        onClick={(e) => e.stopPropagation()}
                        aria-label={`选择草稿 ${d.draftName}`}
                        style={{ cursor: "pointer", accentColor: "var(--accent)" }}
                      />
                    ),
                  },
                  {
                    key: "name",
                    title: "草稿名称与位置",
                    sortValue: (d: any) => d.draftName || "",
                    render: (d: any) => {
                      const isLinked = Boolean(d.isJunction || d.isSymlink || d.migratedTo);
                      return (
                        <div className={s.pathCell}>
                          <div className="hh-row-wrap hh-gap-1" style={{ alignItems: "center" }}>
                            <span className="hh-strong">{d.draftName}</span>
                            {isLinked && (
                              <Badge tone="info" icon={<Link2 size={10} />}>
                                已迁移软链 · 0占原盘
                              </Badge>
                            )}
                          </div>
                          <span className={s.pathSub}>
                            {d.draftPath}
                            {d.migratedTo ? ` → 实际存储：${d.migratedTo}` : ""}
                          </span>
                        </div>
                      );
                    },
                  },
                  {
                    key: "status",
                    title: "素材状态",
                    width: 108,
                    render: (d: any) => (
                      <Badge
                        tone={
                          d.libraryStatus === "已有同步"
                            ? "success"
                            : d.libraryStatus === "新增"
                              ? "info"
                              : "danger"
                        }
                      >
                        {d.libraryStatus || "正常"}
                      </Badge>
                    ),
                  },
                  {
                    key: "size",
                    title: "占用空间",
                    width: 98,
                    numeric: true,
                    sortValue: (d: any) => getDraftBytes(d),
                    render: (d: any) => {
                      const bytes = getDraftBytes(d);
                      return <span className="hh-mono">{bytes > 0 ? fmtBytes(bytes) : "—"}</span>;
                    },
                  },
                  {
                    key: "dur",
                    title: "时长",
                    width: 78,
                    numeric: true,
                    sortValue: (d: any) => Number(d.durationUs || 0),
                    render: (d: any) => <span className="hh-mono">{fmtUsToSec(d.durationUs)}</span>,
                  },
                  {
                    key: "sha",
                    title: "校验指纹",
                    width: 128,
                    render: (d: any) =>
                      d.bundleSha256 ? (
                        <Tooltip content="点击复制完整 SHA-256">
                          <button
                            type="button"
                            className="hh-btn hh-btn--ghost hh-btn--sm hh-mono"
                            style={{ padding: "2px 6px", height: "auto" }}
                            onClick={() => copySha(d.bundleSha256)}
                          >
                            {String(d.bundleSha256).slice(0, 10)}…
                          </button>
                        </Tooltip>
                      ) : (
                        <span className="hh-xs hh-subtle">—</span>
                      ),
                  },
                  {
                    key: "act",
                    title: "操作",
                    width: 320,
                    render: (d: any) => (
                      <div className="hh-row hh-gap-1">
                        <Button
                          size="sm"
                          variant="primary"
                          icon={<ExternalLink size={12} />}
                          loading={openingJyPath === d.draftPath}
                          onClick={() => void handleOpenInJianying(d.draftPath, d.draftName)}
                        >
                          剪映打开
                        </Button>
                        <Button
                          size="sm"
                          variant="soft"
                          icon={<FolderInput size={12} />}
                          onClick={() => openBatchMigrateDialog([d.draftPath])}
                        >
                          迁移
                        </Button>
                        <Button
                          size="sm"
                          variant="ghost"
                          icon={<Upload size={12} />}
                          loading={task.isBusy(`archive:${d.draftPath}`)}
                          onClick={() => archiveDraft(d.draftPath, d.draftName)}
                        >
                          归档
                        </Button>
                        <Button
                          size="sm"
                          variant="danger-ghost"
                          icon={<Trash2 size={12} />}
                          onClick={() => setDeleteConfirmPaths([d.draftPath])}
                        >
                          删除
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
            <div
              className="hh-row hh-row-wrap hh-between hh-gap-2"
              style={{ padding: "12px 16px", borderBottom: "1px solid var(--border)", alignItems: "center" }}
            >
              <span className="hh-xs hh-muted">
                还原草稿时将自动把归档内的外部素材释放到 <code className="hh-mono">归集素材/</code> 并 100% 无损重映射全部路径（保留特效/滤镜/关键帧）
              </span>
              <div className="hh-row hh-gap-2" style={{ alignItems: "center" }}>
                <span className="hh-xs hh-strong">还原目标目录：</span>
                <div style={{ width: 290 }}>
                  <PathPicker
                    mode="folder"
                    size="sm"
                    value={restoreTargetDir}
                    onChange={setRestoreTargetDir}
                    title="选择草稿还原目标目录"
                  />
                </div>
              </div>
            </div>
            {archivedItems.length === 0 ? (
              <EmptyState
                compact
                title="共享库暂无归档记录"
                description="在「剪映草稿清单」中点击「归档」即可生成带 SHA-256 校验与外部素材收集的便携搬家包。"
              />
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
                移入回收区的草稿保存在 <code className="hh-mono">.huahua-草稿回收</code> 隔离目录，支持随时一键无损原位恢复。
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

      {/* 弹窗 1：零占原盘空间批量导出 / 迁移草稿 */}
      <Dialog
        open={migrateOpen}
        onClose={() => !migrating && setMigrateOpen(false)}
        title={`批量导出 / 迁移剪映草稿（已选 ${migratePaths.length} 份）`}
        description="将大体积剪映草稿一键搬移至 D/E 盘、移动固态硬盘或 NAS 目录，原盘空间瞬间清零，剪映首页依然可直接打开编辑！"
        icon={<HardDriveDownload size={18} />}
        size="lg"
        footer={
          <>
            <Button onClick={() => setMigrateOpen(false)} disabled={migrating}>
              取消
            </Button>
            <Button
              variant="primary"
              icon={<HardDriveDownload size={14} />}
              loading={migrating}
              onClick={() => void handleExecuteBatchMigrate()}
            >
              {migrateMode === "junction" ? "立即无感迁移并释放原盘空间" : "立即复制备份到目标位置"}
            </Button>
          </>
        }
      >
        <div className="hh-col hh-gap-4">
          <Field
            label="导出 / 迁移目标位置"
            required
            hint="建议选择剩余空间充足的数据盘（如 D:\剪映草稿仓库）或外置高速 SSD 文件夹"
          >
            <PathPicker
              mode="folder"
              value={migrateTargetDir}
              onChange={setMigrateTargetDir}
              title="选择剪映草稿迁移目标文件夹"
              placeholder="点击浏览选择目标目录，例如 D:\JianyingDrafts_Vault"
            />
          </Field>

          <Field label="迁移模式" required>
            <div className="hh-col hh-gap-2">
              <button
                type="button"
                onClick={() => setMigrateMode("junction")}
                style={{
                  textAlign: "left",
                  padding: "12px 14px",
                  borderRadius: "var(--r-md)",
                  border: migrateMode === "junction" ? "2px solid var(--accent)" : "1px solid var(--border)",
                  background: migrateMode === "junction" ? "var(--accent-soft)" : "var(--surface-2)",
                  color: "var(--text)",
                  cursor: "pointer",
                  display: "flex",
                  flexDirection: "column",
                  gap: 4,
                }}
              >
                <div className="hh-row hh-between">
                  <strong className="hh-small">
                    ⚡ 迁移并建立原位无感软链/目录联接（释放C盘空间，剪映仍可直接识别打开）
                  </strong>
                  <Badge tone="accent">推荐默认</Badge>
                </div>
                <span className="hh-xs hh-muted">
                  实体草稿与缓存文件全部移入新盘，不占原盘 1 字节空间；自动在原剪映目录建立 Windows 目录联接（Junction）并同步剪映元数据，打开剪映即可直接看到并继续剪辑，花花草稿库也能随时搜索到！
                </span>
              </button>

              <button
                type="button"
                onClick={() => setMigrateMode("copy")}
                style={{
                  textAlign: "left",
                  padding: "12px 14px",
                  borderRadius: "var(--r-md)",
                  border: migrateMode === "copy" ? "2px solid var(--accent)" : "1px solid var(--border)",
                  background: migrateMode === "copy" ? "var(--accent-soft)" : "var(--surface-2)",
                  color: "var(--text)",
                  cursor: "pointer",
                  display: "flex",
                  flexDirection: "column",
                  gap: 4,
                }}
              >
                <div className="hh-row hh-between">
                  <strong className="hh-small">📦 纯复制备份到新位置</strong>
                  <Badge tone="neutral">保留原盘副本</Badge>
                </div>
                <span className="hh-xs hh-muted">
                  将选中草稿完整拷贝一份到目标目录用于归档或拷给其他电脑，原目录草稿保持不动。
                </span>
              </button>
            </div>
          </Field>
        </div>
      </Dialog>

      {/* 弹窗 2：批量删除确认（支持「移入回收站」与「直接彻底删除释放磁盘空间」） */}
      <Dialog
        open={deleteConfirmPaths.length > 0}
        onClose={() => !deletingBatch && setDeleteConfirmPaths([])}
        title={`删除选中的 ${deleteConfirmPaths.length} 份剪映草稿`}
        description="请选择「移入安全回收站」（可一键恢复）或「直接彻底删除（立即释放磁盘空间，不可撤销）」。"
        icon={<Trash2 size={18} />}
        size="md"
        footer={
          <>
            <Button onClick={() => setDeleteConfirmPaths([])} disabled={deletingBatch}>
              取消
            </Button>
            <Button
              variant="soft"
              icon={<Recycle size={14} />}
              loading={deletingBatch}
              onClick={() => void handleExecuteBatchDelete(false)}
            >
              移入回收站
            </Button>
            <Button
              variant="danger-ghost"
              icon={<Trash2 size={14} />}
              loading={deletingBatch}
              style={{ fontWeight: 600 }}
              onClick={() => void handleExecuteBatchDelete(true)}
            >
              直接彻底删除（释放磁盘空间）
            </Button>
          </>
        }
      >
        <div className="hh-col hh-gap-2">
          <Alert tone="warning" title="彻底删除提示">
            若选择「直接彻底删除」，选中的 {deleteConfirmPaths.length} 份草稿文件夹将从磁盘直接清除并立即释放硬盘空间。
          </Alert>
          <div
            style={{
              maxHeight: 160,
              overflow: "auto",
              padding: "8px 10px",
              borderRadius: "var(--r-sm)",
              background: "var(--surface-2)",
              border: "1px solid var(--border)",
            }}
          >
            {deleteConfirmPaths.map((p) => (
              <div key={p} className="hh-xs hh-mono hh-ellipsis" style={{ padding: "2px 0" }}>
                {p}
              </div>
            ))}
          </div>
        </div>
      </Dialog>
    </Page>
  );
}
