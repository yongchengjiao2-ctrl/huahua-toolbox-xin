import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  AlertTriangle,
  Archive,
  CheckCircle2,
  Download,
  ExternalLink,
  FolderInput,
  FolderOpen,
  HardDriveDownload,
  Layers,
  Library,
  Link2,
  Minimize2,
  Recycle,
  RefreshCw,
  RotateCcw,
  Scissors,
  Sparkles,
  Split,
  Trash2,
  Upload,
  WandSparkles,
} from "lucide-react";
import { useSessionState } from "@/modules/create/shared";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg } from "@/core/api";
import { isInDesktopShell, openInExplorer } from "@/core/desktop";
import { copyText, fmtBytes } from "@/core/format";
import { navigate } from "@/core/router";
import {
  Alert,
  Badge,
  Button,
  Checkbox,
  Dialog,
  EmptyState,
  Field,
  Page,
  PageHeader,
  Panel,
  PathPicker,
  Progress,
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

interface BgTaskEventPayload {
  id: string;
  title: string;
  status: "running" | "done" | "error";
  progress?: number;
  message?: string;
  toolId?: string;
  freedBytes?: number;
}

function emitBgTaskUpdate(detail: BgTaskEventPayload) {
  if (typeof window === "undefined") return;
  window.dispatchEvent(new CustomEvent("huahua:bg-task-update", { detail }));
}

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

const EXTERNAL_ROOT_STORAGE_KEY = "huahua:jy-external-backup-root";

interface ExternalBackupDraftItem {
  draftPath: string;
  draftName: string;
  sizeBytes: number;
  modifiedAt: string;
  durationUs?: number;
  reconnected: boolean;
  linkedDraftPath?: string;
}

function fmtDraftTime(raw: unknown): string {
  if (!raw) return "—";
  if (typeof raw === "number") {
    const ms = raw > 1e12 ? raw : raw * 1000;
    const d = new Date(ms);
    if (!Number.isNaN(d.getTime())) {
      return d.toLocaleString("zh-CN", { hour12: false });
    }
  }
  const str = String(raw).trim();
  if (!str) return "—";
  const parsed = new Date(str);
  if (!Number.isNaN(parsed.getTime())) {
    return parsed.toLocaleString("zh-CN", { hour12: false });
  }
  return str;
}

export default function JianyingDraftLibrary({ tool }: ToolPageProps) {
  useEditingRuntime();
  const inShell = isInDesktopShell();
  const mountedRef = useRef(true);

  const overview = useEditStore((st) => st.libraryOverview);
  const task = useEditTask();

  const [draftsRoot, setDraftsRoot] = useSessionState("jylib:draftsRoot", "drafts");
  const [restoreTargetDir, setRestoreTargetDir] = useSessionState("jylib:restoreTargetDir", "drafts");
  const [detectedRoots, setDetectedRoots] = useState<string[]>([]);
  const [tab, setTab] = useState<"local" | "reconnect" | "archived" | "recycled">("local");
  const [statusFilter, setStatusFilter] = useState("ALL");
  const [query, setQuery] = useState("");
  const [libEnv, setLibEnv] = useState<any>(null);

  // Item 1: 外部盘已迁移草稿回连剪映（不占 C 盘）持久化目录与状态
  const [externalRoot, setExternalRoot] = useState<string>(() => {
    try {
      return localStorage.getItem(EXTERNAL_ROOT_STORAGE_KEY) || "";
    } catch {
      return "";
    }
  });
  const [externalDraftsRaw, setExternalDraftsRaw] = useState<any[]>([]);
  const [externalQuery, setExternalQuery] = useState("");
  const [selectedExternalPaths, setSelectedExternalPaths] = useState<Set<string>>(() => new Set());
  const [scanningExternal, setScanningExternal] = useState(false);
  const [reconnectingMode, setReconnectingMode] = useState<"" | "junction" | "copy">("");
  const externalAutoScannedRef = useRef(false);

  // 多选状态（全选控件对齐在表格第一列表头，不在右上角工具栏）
  const [selectedPaths, setSelectedPaths] = useState<Set<string>>(() => new Set());

  // 批量导出/迁移 + 默认自动清理源草稿占空间数据 + 小窗后台运行状态
  const [migrateOpen, setMigrateOpen] = useState(false);
  const [migratePaths, setMigratePaths] = useState<string[]>([]);
  const [migrateTargetDir, setMigrateTargetDir] = useState(() => {
    try {
      return localStorage.getItem(EXTERNAL_ROOT_STORAGE_KEY) || "";
    } catch {
      return "";
    }
  });
  const [migrateMode, setMigrateMode] = useState<MigrateMode>("junction");
  const [cleanSourceData, setCleanSourceData] = useState(true);
  const [migrating, setMigrating] = useState(false);
  const [migrateProgress, setMigrateProgress] = useState(0);
  const [migrateStageText, setMigrateStageText] = useState("");
  const [bgMiniMode, setBgMiniMode] = useState(false);
  const [lastCleanSummary, setLastCleanSummary] = useState<{
    count: number;
    freedBytes: number;
    targetDir: string;
    cleanedSource: boolean;
  } | null>(null);

  // 批量删除 / 直接彻底删除确认弹窗状态
  const [deleteConfirmPaths, setDeleteConfirmPaths] = useState<string[]>([]);
  const [deletingBatch, setDeletingBatch] = useState(false);
  const [openingJyPath, setOpeningJyPath] = useState("");

  const initScanDoneRef = useRef(false);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  const persistExternalRoot = useCallback((nextDir: string) => {
    setExternalRoot(nextDir);
    try {
      if (nextDir.trim()) {
        localStorage.setItem(EXTERNAL_ROOT_STORAGE_KEY, nextDir.trim());
      } else {
        localStorage.removeItem(EXTERNAL_ROOT_STORAGE_KEY);
      }
    } catch {
      /* ignore storage errors */
    }
  }, []);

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
        useEditStore.getState().patch({ libraryOverview: data });
      }
    },
    [draftsRoot, task]
  );

  const scanExternalDrafts = useCallback(
    async (overrideExtRoot?: string, silent = false) => {
      const extDir = (overrideExtRoot !== undefined ? overrideExtRoot : externalRoot).trim();
      if (!extDir) {
        if (!silent) toast.warning("请先选择之前导出存放草稿的外部盘目录（如 D:\\剪映草稿备份）");
        return;
      }
      const jyRoot = draftsRoot.trim() || "drafts";
      setScanningExternal(true);
      try {
        let list: any[] | null = null;
        try {
          const res = await api<any>(
            `/api/v1/editing/draft-library/external-scan?externalRoot=${encodeURIComponent(extDir)}&draftsRoot=${encodeURIComponent(jyRoot)}`
          );
          const candidate = res?.drafts ?? res?.externalDrafts ?? res?.items ?? res?.localDrafts;
          if (Array.isArray(candidate)) {
            list = candidate;
          }
        } catch {
          /* Fallback to overview scan on externalRoot so every draft on the external drive is listed */
        }

        if (list === null) {
          const fb = await api<any>(
            `/api/v1/editing/draft-library/overview?draftsRoot=${encodeURIComponent(extDir)}`
          );
          list = Array.isArray(fb?.localDrafts) ? fb.localDrafts : Array.isArray(fb?.drafts) ? fb.drafts : [];
        }

        const finalList: any[] = list ?? [];
        if (mountedRef.current) {
          setExternalDraftsRaw(finalList);
          if (!silent) {
            toast.success(`已在外部盘扫描到 ${finalList.length} 份剪映草稿`);
          }
        }
      } catch (e) {
        if (!silent) toast.error("扫描外部盘草稿目录失败：" + errMsg(e));
      } finally {
        if (mountedRef.current) setScanningExternal(false);
      }
    },
    [externalRoot, draftsRoot]
  );

  // 启动时自动探测本机真实剪映草稿目录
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

  // 若本地已记忆外部盘草稿备份目录，首次打开自动静默扫描
  useEffect(() => {
    if (externalAutoScannedRef.current) return;
    if (externalRoot.trim()) {
      externalAutoScannedRef.current = true;
      void scanExternalDrafts(externalRoot.trim(), true);
    }
  }, [externalRoot, scanExternalDrafts]);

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
      if (mountedRef.current) setOpeningJyPath("");
    }
  };

  const localDrafts: any[] = overview?.localDrafts || [];
  const archivedItems: any[] = overview?.archivedItems || [];
  const recycledItems: any[] = overview?.recycledItems || [];

  const draftBytesByPath = useMemo(() => {
    const map = new Map<string, number>();
    for (const d of localDrafts) {
      if (d?.draftPath) {
        map.set(String(d.draftPath), getDraftBytes(d));
      }
    }
    return map;
  }, [localDrafts]);

  const openBatchMigrateDialog = (paths: string[]) => {
    if (paths.length === 0) {
      toast.warning("请先在列表左侧勾选至少 1 份要导出或迁移的剪映草稿");
      return;
    }
    setMigratePaths(paths);
    setBgMiniMode(false);
    setMigrateOpen(true);
  };

  const handleSwitchToMiniBackground = () => {
    setBgMiniMode(true);
    setMigrateOpen(false);
    emitBgTaskUpdate({
      id: "jianying-draft-export",
      title: "剪映草稿批量导出与空间清理",
      status: "running",
      progress: Math.max(5, migrateProgress),
      message: migrateStageText || `正在后台导出 ${migratePaths.length} 份剪映草稿并清理原盘占空间文件…`,
      toolId: "jianying-draft-library",
    });
    toast.info("已切换至右下角小窗后台运行，您可自由切换去其他功能工作");
  };

  const handleExecuteBatchMigrate = async (startInMiniWindow = false) => {
    if (migratePaths.length === 0) return;
    const targetDir = migrateTargetDir.trim();
    if (!targetDir) {
      toast.warning("请先选择导出/迁移目标目录（例如 D:\\剪映草稿仓库 或移动硬盘目录）");
      return;
    }

    const pathsToProcess = [...migratePaths];
    const rootSnapshot = draftsRoot.trim() || "drafts";
    const modeSnapshot = migrateMode;
    const cleanSnapshot = cleanSourceData;

    setMigrating(true);
    setMigrateProgress(6);
    const initMsg = `准备导出 ${pathsToProcess.length} 份剪映草稿${cleanSnapshot ? "（导出后自动清理原草稿占空间文件）" : ""}…`;
    setMigrateStageText(initMsg);

    if (startInMiniWindow) {
      setBgMiniMode(true);
      setMigrateOpen(false);
      toast.info("已在右下角开启小窗后台导出与 C 盘空间清理");
    }

    emitBgTaskUpdate({
      id: "jianying-draft-export",
      title: "剪映草稿批量导出与空间清理",
      status: "running",
      progress: 6,
      message: initMsg,
      toolId: "jianying-draft-library",
    });

    try {
      let totalMigrated = 0;
      let totalFreedBytes = 0;

      // Process per-item when multiple drafts are selected so progress & mini-window floater update smoothly in real time
      for (let i = 0; i < pathsToProcess.length; i++) {
        const singlePath = pathsToProcess[i];
        const baseName = singlePath.split(/[\\/]/).pop() || `草稿 #${i + 1}`;
        const runningPct = Math.max(8, Math.round(((i + 0.35) / pathsToProcess.length) * 100));
        const stepMsg = `正在导出 (${i + 1}/${pathsToProcess.length})：${baseName}${cleanSnapshot ? " · 同步清理原盘缓存" : ""}`;

        if (mountedRef.current) {
          setMigrateProgress(runningPct);
          setMigrateStageText(stepMsg);
        }
        emitBgTaskUpdate({
          id: "jianying-draft-export",
          title: "剪映草稿批量导出与空间清理",
          status: "running",
          progress: runningPct,
          message: stepMsg,
          toolId: "jianying-draft-library",
          freedBytes: totalFreedBytes > 0 ? totalFreedBytes : undefined,
        });

        const res = await api<{
          ok?: boolean;
          migratedCount?: number;
          freedBytes?: number;
          cleanedBytes?: number;
          message?: string;
        }>("/api/v1/editing/draft-library/batch-migrate", {
          method: "POST",
          body: {
            draftPaths: [singlePath],
            targetRoot: targetDir,
            targetDir,
            mode: modeSnapshot,
            cleanSourceData: cleanSnapshot,
            autoCleanSource: cleanSnapshot,
            createJunction: modeSnapshot === "junction",
            registerJianying: true,
            registerJianyingMeta: true,
            draftsRoot: rootSnapshot,
          },
        });

        totalMigrated += res?.migratedCount ?? 1;
        const reportedFreed = Number(res?.freedBytes ?? res?.cleanedBytes ?? 0);
        const estimatedDraftBytes = draftBytesByPath.get(singlePath) || 0;
        if (reportedFreed > 0) {
          totalFreedBytes += reportedFreed;
        } else if (cleanSnapshot || modeSnapshot === "junction") {
          totalFreedBytes += estimatedDraftBytes;
        }

        const doneStepPct = Math.round(((i + 1) / pathsToProcess.length) * 100);
        if (mountedRef.current) {
          setMigrateProgress(doneStepPct);
        }
        emitBgTaskUpdate({
          id: "jianying-draft-export",
          title: "剪映草稿批量导出与空间清理",
          status: "running",
          progress: doneStepPct,
          message: `已完成 ${i + 1}/${pathsToProcess.length} 份草稿导出${
            totalFreedBytes > 0 ? ` · 累计已释放 ${fmtBytes(totalFreedBytes)}` : ""
          }`,
          toolId: "jianying-draft-library",
          freedBytes: totalFreedBytes > 0 ? totalFreedBytes : undefined,
        });
      }

      const freedLabel = totalFreedBytes > 0 ? `，已释放 ${fmtBytes(totalFreedBytes)} C盘/原盘空间` : "";
      const finalMsg = cleanSnapshot
        ? `已完成 ${totalMigrated} 份草稿导出并自动清理原草稿占空间文件${freedLabel}`
        : `已完成 ${totalMigrated} 份剪映草稿导出至 ${targetDir}${freedLabel}`;

      emitBgTaskUpdate({
        id: "jianying-draft-export",
        title: "剪映草稿批量导出与空间清理",
        status: "done",
        progress: 100,
        message: finalMsg,
        toolId: "jianying-draft-library",
        freedBytes: totalFreedBytes > 0 ? totalFreedBytes : undefined,
      });

      toast.success(finalMsg);

      // Refresh store overview even if user switched to another page while running in mini-window mode
      const latestOverview = await api<any>(
        `/api/v1/editing/draft-library/overview?draftsRoot=${encodeURIComponent(rootSnapshot)}`
      ).catch(() => null);
      if (latestOverview) {
        useEditStore.getState().patch({ libraryOverview: latestOverview });
      }

      if (mountedRef.current) {
        if (!externalRoot.trim()) {
          persistExternalRoot(targetDir);
        }
        setLastCleanSummary({
          count: totalMigrated,
          freedBytes: totalFreedBytes,
          targetDir,
          cleanedSource: cleanSnapshot || modeSnapshot === "junction",
        });
        setMigrateOpen(false);
        setBgMiniMode(false);
        setSelectedPaths(new Set());
        void scanExternalDrafts(targetDir, true);
      }
    } catch (e) {
      const errText = errMsg(e);
      emitBgTaskUpdate({
        id: "jianying-draft-export",
        title: "剪映草稿批量导出与空间清理",
        status: "error",
        progress: migrateProgress,
        message: `批量导出异常：${errText}`,
        toolId: "jianying-draft-library",
      });
      toast.error("批量导出/迁移失败：" + errText);
    } finally {
      if (mountedRef.current) {
        setMigrating(false);
        setMigrateStageText("");
      }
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
        const freed = res?.freedBytes ? `（已释放 ${fmtBytes(res.freedBytes)}）` : "";
        toast.success(
          res?.message ||
            (permanent ? `已直接彻底删除 ${cnt} 份草稿${freed}` : `已将 ${cnt} 份草稿移入安全回收站`)
        );
      } catch (err) {
        if (!permanent) {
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
      if (mountedRef.current) setDeletingBatch(false);
    }
  };

  // 归一化外部盘草稿清单，并与当前剪映草稿目录实时比对是否已回连
  const externalDrafts = useMemo<ExternalBackupDraftItem[]>(() => {
    const normPath = (p: unknown) =>
      String(p || "")
        .trim()
        .replace(/[\\/]+$/, "")
        .replace(/\\/g, "/")
        .toLowerCase();

    const localByTarget = new Map<string, string>();
    const localByName = new Map<string, { draftPath: string; isLinked: boolean }>();
    for (const loc of localDrafts) {
      const lp = String(loc?.draftPath || "").trim();
      const ln = String(loc?.draftName || "").trim().toLowerCase();
      const mig = normPath(loc?.migratedTo || loc?.targetPath || loc?.externalPath);
      if (mig && lp) localByTarget.set(mig, lp);
      if (ln && lp) {
        localByName.set(ln, {
          draftPath: lp,
          isLinked: Boolean(loc?.isJunction || loc?.isSymlink || loc?.migratedTo),
        });
      }
    }

    return externalDraftsRaw
      .map((d: any): ExternalBackupDraftItem | null => {
        const rawPath = String(
          d?.externalPath ?? d?.externalDraftPath ?? d?.draftPath ?? d?.path ?? ""
        ).trim();
        if (!rawPath) return null;
        const baseName = rawPath.replace(/[\\/]+$/, "").split(/[\\/]/).pop() || rawPath;
        const draftName = String(d?.draftName ?? d?.name ?? baseName).trim() || baseName;
        const np = normPath(rawPath);
        const byTargetPath = localByTarget.get(np);
        const byNameHit = localByName.get(draftName.toLowerCase());
        const explicitReconnected = Boolean(
          d?.connected ??
            d?.reconnected ??
            d?.isReconnected ??
            d?.linkedInJianying ??
            d?.isLinked ??
            (d?.connectionType && d.connectionType !== "disconnected")
        );
        const reconnected = explicitReconnected || Boolean(byTargetPath) || Boolean(byNameHit);
        const linkedDraftPath =
          String(d?.jianyingLinkPath ?? d?.linkedDraftPath ?? d?.jianyingDraftPath ?? "").trim() ||
          byTargetPath ||
          byNameHit?.draftPath ||
          undefined;

        return {
          draftPath: rawPath,
          draftName,
          sizeBytes: getDraftBytes(d),
          modifiedAt: fmtDraftTime(d?.modifiedAt ?? d?.updatedAt ?? d?.mtime ?? d?.lastModified),
          durationUs: Number(d?.durationUs || 0) || undefined,
          reconnected,
          linkedDraftPath,
        };
      })
      .filter((x): x is ExternalBackupDraftItem => Boolean(x));
  }, [externalDraftsRaw, localDrafts]);

  const filteredExternal = useMemo(() => {
    const q = externalQuery.trim().toLowerCase();
    if (!q) return externalDrafts;
    return externalDrafts.filter(
      (d) => d.draftName.toLowerCase().includes(q) || d.draftPath.toLowerCase().includes(q)
    );
  }, [externalDrafts, externalQuery]);

  const validExternalSet = useMemo(
    () => new Set(externalDrafts.map((d) => d.draftPath)),
    [externalDrafts]
  );

  const activeSelectedExternalPaths = useMemo(
    () => Array.from(selectedExternalPaths).filter((p) => validExternalSet.has(p)),
    [selectedExternalPaths, validExternalSet]
  );

  const allExternalFilteredSelected =
    filteredExternal.length > 0 &&
    filteredExternal.every((d) => selectedExternalPaths.has(d.draftPath));
  const someExternalFilteredSelected =
    filteredExternal.some((d) => selectedExternalPaths.has(d.draftPath)) && !allExternalFilteredSelected;

  const toggleSelectExternalRow = (draftPath: string) => {
    if (!draftPath) return;
    setSelectedExternalPaths((prev) => {
      const next = new Set(prev);
      if (next.has(draftPath)) next.delete(draftPath);
      else next.add(draftPath);
      return next;
    });
  };

  const handleToggleSelectAllExternal = useCallback(() => {
    setSelectedExternalPaths((prev) => {
      const next = new Set(prev);
      if (allExternalFilteredSelected) {
        filteredExternal.forEach((d) => next.delete(d.draftPath));
      } else {
        filteredExternal.forEach((d) => next.add(d.draftPath));
      }
      return next;
    });
  }, [allExternalFilteredSelected, filteredExternal]);

  const handleReconnectExternalDrafts = async (paths: string[], mode: "junction" | "copy") => {
    if (paths.length === 0) {
      toast.warning("请先勾选需要找回回连剪映的外部盘草稿");
      return;
    }
    const targetRoot = draftsRoot.trim() || "drafts";
    setReconnectingMode(mode);
    try {
      const res = await api<{
        ok?: boolean;
        reconnectedCount?: number;
        count?: number;
        message?: string;
      }>("/api/v1/editing/draft-library/reconnect", {
        method: "POST",
        body: {
          externalDraftPaths: paths,
          draftsRoot: targetRoot,
          mode,
        },
      });
      const cnt = res?.reconnectedCount ?? res?.count ?? paths.length;
      toast.success(
        res?.message ||
          (mode === "junction"
            ? `已零空间回连 ${cnt} 份草稿至剪映（C 盘 0 占用，打开剪映即可直接剪辑）`
            : `已将 ${cnt} 份草稿物理拷回剪映原目录并注册索引`)
      );
      setSelectedExternalPaths(new Set());
      await Promise.all([refreshOverview(true), scanExternalDrafts(undefined, true)]);
    } catch (e) {
      toast.error("回连剪映草稿失败：" + errMsg(e));
    } finally {
      if (mountedRef.current) setReconnectingMode("");
    }
  };

  const missingCount = useMemo(
    () => localDrafts.filter((d) => d.libraryStatus === "待补素材" || d.libraryStatus === "缺在用素材").length,
    [localDrafts]
  );

  const filteredLocal = useMemo(() => {
    const q = query.trim().toLowerCase();
    return localDrafts.filter((d) => {
      if (statusFilter !== "ALL" && d.libraryStatus !== statusFilter) return false;
      if (!q) return true;
      const hay = [d.draftName, d.draftPath, d.migratedTo, d.targetPath, d.bundleSha256]
        .filter(Boolean)
        .join(" ")
        .toLowerCase();
      return hay.includes(q);
    });
  }, [localDrafts, statusFilter, query]);

  const validPathSet = useMemo(
    () => new Set(localDrafts.map((d) => String(d.draftPath || "")).filter(Boolean)),
    [localDrafts]
  );

  const activeSelectedPaths = useMemo(
    () => Array.from(selectedPaths).filter((p) => validPathSet.has(p)),
    [selectedPaths, validPathSet]
  );

  const selectedTotalBytes = useMemo(() => {
    if (activeSelectedPaths.length === 0) return 0;
    const set = new Set(activeSelectedPaths);
    return localDrafts.reduce((sum, d) => (set.has(d.draftPath) ? sum + getDraftBytes(d) : sum), 0);
  }, [activeSelectedPaths, localDrafts]);

  const selectableFilteredCount = useMemo(
    () => filteredLocal.filter((d) => Boolean(d.draftPath)).length,
    [filteredLocal]
  );

  const selectedFilteredCount = useMemo(
    () => filteredLocal.filter((d) => d.draftPath && selectedPaths.has(d.draftPath)).length,
    [filteredLocal, selectedPaths]
  );

  const allFilteredSelected = selectableFilteredCount > 0 && selectedFilteredCount === selectableFilteredCount;
  const someFilteredSelected = selectedFilteredCount > 0 && !allFilteredSelected;

  const toggleSelectRow = (draftPath: string) => {
    if (!draftPath) return;
    setSelectedPaths((prev) => {
      const next = new Set(prev);
      if (next.has(draftPath)) next.delete(draftPath);
      else next.add(draftPath);
      return next;
    });
  };

  const handleToggleSelectAllFiltered = useCallback(() => {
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
  }, [allFilteredSelected, filteredLocal]);

  const copySha = async (sha: string) => {
    if (!sha) return;
    if (await copyText(sha)) toast.success("已复制完整 SHA-256 指纹");
  };

  return (
    <Page width="full">
      <PageHeader
        icon={<tool.Icon />}
        title="剪映小工具 · 草稿管理、零占C盘批量迁移与外部盘一键回连"
        description="自动识别本机剪映专业版草稿目录 · 支持释放 C 盘外迁、外部盘已迁移草稿零占 C 盘一键回连剪映、表头全选与小窗后台运行"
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

      {/* 顶栏醒目模式切换器：一键直达「外部盘草稿回连剪映（不占 C 盘回连）」 */}
      <div
        className="hh-row-wrap hh-between hh-gap-2"
        style={{
          padding: "8px 12px",
          borderRadius: "var(--r-md)",
          background: "var(--surface)",
          border: "1px solid color-mix(in srgb, var(--accent) 32%, var(--border))",
          boxShadow: "var(--shadow-1)",
          alignItems: "center",
        }}
      >
        <div className="hh-row-wrap hh-gap-2" style={{ alignItems: "center" }}>
          <Segmented
            value={tab === "reconnect" ? "reconnect" : "local"}
            onChange={(v) => setTab(v as "local" | "reconnect")}
            items={[
              { value: "local", label: "📂 本机剪映草稿管理与外迁释放 C 盘" },
              { value: "reconnect", label: "🔗 外部盘草稿回连剪映（不占 C 盘回连）" },
            ]}
          />
          <span className="hh-xs hh-muted">
            已把草稿迁到 D 盘 / E 盘 / 移动硬盘？切到「🔗 外部盘草稿回连剪映」3 步即可零占 C 盘找回继续剪辑！
          </span>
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
        {tab !== "reconnect" && (
          <Button
            size="sm"
            variant="primary"
            icon={<Link2 size={13} />}
            onClick={() => setTab("reconnect")}
          >
            🔗 外部盘草稿回连剪映
          </Button>
        )}
      </div>

      <TaskStatusPanel task={task} />

      {/* 空间释放结果回执横幅（精确展示已释放的 MB/GB 空间） */}
      {lastCleanSummary && (
        <Alert
          tone="success"
          icon={<CheckCircle2 />}
          title={
            lastCleanSummary.freedBytes > 0
              ? `已完成 ${lastCleanSummary.count} 份剪映草稿导出清理 · 已释放 ${fmtBytes(lastCleanSummary.freedBytes)} 空间`
              : `已完成 ${lastCleanSummary.count} 份剪映草稿导出（目标目录：${lastCleanSummary.targetDir}）`
          }
          actions={
            <div className="hh-row hh-gap-1">
              <Button
                size="sm"
                variant="soft"
                icon={<Link2 size={12} />}
                onClick={() => {
                  persistExternalRoot(lastCleanSummary.targetDir);
                  setTab("reconnect");
                  void scanExternalDrafts(lastCleanSummary.targetDir, false);
                }}
              >
                去回连管理查看
              </Button>
              <Button size="sm" variant="ghost" onClick={() => setLastCleanSummary(null)}>
                知道了
              </Button>
            </div>
          }
        >
          <span className="hh-xs">
            导出目录：<code className="hh-mono">{lastCleanSummary.targetDir}</code>
            {lastCleanSummary.cleanedSource
              ? " · 原剪映草稿内占空间的缓存与冗余媒体已自动清理；后续需要找回剪辑时，在「🔗 外部盘草稿回连剪映」一键零占 C 盘回连即可。"
              : ""}
          </span>
        </Alert>
      )}

      {/* 正在执行批量导出与空间清理时的内联进度卡（支持一键切换小窗后台运行） */}
      {migrating && (
        <div
          className="hh-col hh-gap-2"
          style={{
            padding: "10px 14px",
            borderRadius: "var(--r-md)",
            background: "linear-gradient(135deg, var(--accent-soft), var(--surface))",
            border: "1px solid var(--accent)",
          }}
        >
          <div className="hh-row-wrap hh-between hh-gap-2" style={{ alignItems: "center" }}>
            <div className="hh-row hh-gap-2" style={{ alignItems: "center" }}>
              <Sparkles size={14} style={{ color: "var(--accent-text)" }} />
              <strong className="hh-xs">{migrateStageText || "正在批量导出剪映草稿并清理原盘空间…"}</strong>
              <Badge tone="accent">{migrateProgress}%</Badge>
            </div>
            {!bgMiniMode && (
              <Button
                size="sm"
                variant="soft"
                icon={<Minimize2 size={12} />}
                onClick={handleSwitchToMiniBackground}
              >
                切换小窗后台运行
              </Button>
            )}
          </div>
          <Progress value={migrateProgress} />
        </div>
      )}

      <div className={s.statsRow}>
        <StatCard label="当前识别草稿" value={localDrafts.length} unit="份" icon={<FolderOpen />} onClick={() => setTab("local")} />
        <StatCard
          label="外部盘备份草稿"
          value={externalDrafts.length}
          unit="份"
          icon={<Link2 />}
          onClick={() => setTab("reconnect")}
        />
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
              {
                value: "reconnect",
                label: "🔗 外部盘草稿回连剪映（不占 C 盘回连）",
                icon: <Link2 size={14} />,
                count: externalDrafts.length,
              },
              { value: "archived", label: "共享库归档版本", icon: <Library size={14} />, count: archivedItems.length },
              { value: "recycled", label: ".huahua-草稿回收", icon: <Recycle size={14} />, count: recycledItems.length },
            ]}
          />
        </div>

        {tab === "local" && (
          <>
            {/* 搜索筛选 + 批量导出清理工具栏（注意：右上角不放「全选」，全选点直接对齐在下方列表第一列选择点正上方！） */}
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
                  <Checkbox
                    checked={cleanSourceData}
                    onChange={setCleanSourceData}
                    label="导出完成后自动清理原剪映草稿内的占空间文件（释放 C 盘空间）"
                  />
                  {activeSelectedPaths.length > 0 && (
                    <Button size="sm" variant="ghost" onClick={() => setSelectedPaths(new Set())}>
                      清空已选 ({activeSelectedPaths.length})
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
                    <Badge tone="info">预计可释放：{fmtBytes(selectedTotalBytes)}</Badge>
                  )}
                  <span className="hh-xs hh-muted">
                    点击下方表头最左侧选择框可一键全选；支持切换右下角小窗后台导出与自动释放 C 盘空间
                  </span>
                </div>

                <div className="hh-row-wrap hh-gap-2">
                  <Button
                    size="sm"
                    variant="primary"
                    icon={<HardDriveDownload size={13} />}
                    disabled={activeSelectedPaths.length === 0 || migrating}
                    onClick={() => openBatchMigrateDialog(activeSelectedPaths)}
                  >
                    批量导出并清理空间 ({activeSelectedPaths.length})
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
                    width: 44,
                    align: "center",
                    title: (
                      <Tooltip content={allFilteredSelected ? "取消全选当前列表" : "全选当前列表"}>
                        <input
                          type="checkbox"
                          checked={allFilteredSelected}
                          ref={(el) => {
                            if (el) el.indeterminate = someFilteredSelected;
                          }}
                          disabled={selectableFilteredCount === 0}
                          onChange={handleToggleSelectAllFiltered}
                          aria-label="全选当前草稿列表"
                          style={{
                            cursor: selectableFilteredCount === 0 ? "not-allowed" : "pointer",
                            accentColor: "var(--accent)",
                            width: 15,
                            height: 15,
                            verticalAlign: "middle",
                          }}
                        />
                      </Tooltip>
                    ),
                    render: (d: any) => (
                      <input
                        type="checkbox"
                        checked={Boolean(d.draftPath && selectedPaths.has(d.draftPath))}
                        onChange={() => toggleSelectRow(d.draftPath)}
                        onClick={(e) => e.stopPropagation()}
                        aria-label={`选择草稿 ${d.draftName}`}
                        style={{
                          cursor: "pointer",
                          accentColor: "var(--accent)",
                          width: 15,
                          height: 15,
                          verticalAlign: "middle",
                        }}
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
                          导出/迁移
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

        {tab === "reconnect" && (
          <>
            {/* 清晰 3 步操作说明横幅 */}
            <div className={s.reconnectGuideBanner}>
              <div className="hh-row-wrap hh-between hh-gap-2" style={{ alignItems: "center" }}>
                <div className="hh-row hh-gap-2" style={{ alignItems: "center" }}>
                  <Link2 size={16} style={{ color: "var(--accent-text)" }} />
                  <strong style={{ fontSize: "var(--fs-13)" }}>
                    外部盘已迁移草稿一键回连剪映 · 3 步找回草稿且依然 0 占用 C 盘空间
                  </strong>
                </div>
                <Badge tone="success">自动记忆外部盘路径 · 免重复选择</Badge>
              </div>
              <div className={s.reconnectStepGrid}>
                <div className={s.reconnectStepCard}>
                  <span className={s.reconnectStepBadge}>1</span>
                  <span>第 1 步：选择之前导出存放草稿的外部盘目录（如 D:\剪映草稿备份）</span>
                </div>
                <div className={s.reconnectStepCard}>
                  <span className={s.reconnectStepBadge}>2</span>
                  <span>第 2 步：勾选需要找回继续剪辑的草稿（支持全选，列首圆点一键全选）</span>
                </div>
                <div className={s.reconnectStepCard}>
                  <span className={s.reconnectStepBadge}>3</span>
                  <span>
                    第 3 步：点击「一键零空间回连到剪映」—— 系统自动在剪映草稿目录建立软连接并注册索引，打开剪映即可直接看到并正常剪辑，且依然 0 占用 C 盘空间！
                  </span>
                </div>
              </div>
            </div>

            {/* 外部盘目录选择 + 搜索 + 三大回连操作工具栏 */}
            <div
              className="hh-col hh-gap-2"
              style={{ padding: "12px 16px", borderBottom: "1px solid var(--border)" }}
            >
              <div className="hh-row-wrap hh-between hh-gap-2" style={{ alignItems: "center" }}>
                <div className="hh-row-wrap hh-gap-2" style={{ alignItems: "center", flex: "1 1 520px" }}>
                  <span className="hh-xs hh-strong" style={{ whiteSpace: "nowrap" }}>
                    外部盘草稿备份目录：
                  </span>
                  <div style={{ flex: "1 1 320px", maxWidth: 440 }}>
                    <PathPicker
                      mode="folder"
                      size="sm"
                      value={externalRoot}
                      onChange={(v) => {
                        persistExternalRoot(v);
                        setSelectedExternalPaths(new Set());
                        if (v.trim()) void scanExternalDrafts(v, false);
                      }}
                      title="选择之前导出存放剪映草稿的外部盘目录（如 D:\剪映草稿备份）"
                      placeholder="点击浏览选择外部盘草稿目录（如 D:\剪映草稿备份 或 E:\剪映仓库）…"
                    />
                  </div>
                  <Button
                    size="sm"
                    variant="soft"
                    icon={<RefreshCw size={13} />}
                    loading={scanningExternal}
                    onClick={() => void scanExternalDrafts(undefined, false)}
                  >
                    扫描外部盘草稿
                  </Button>
                  {inShell && externalRoot.trim() && (
                    <Button
                      size="sm"
                      variant="ghost"
                      icon={<FolderOpen size={13} />}
                      onClick={() => void openInExplorer(externalRoot.trim(), false)}
                    >
                      打开目录
                    </Button>
                  )}
                </div>

                <SearchInput
                  size="sm"
                  style={{ width: 230 }}
                  value={externalQuery}
                  onChange={setExternalQuery}
                  placeholder="搜索外部盘草稿名称…"
                />
              </div>

              {/* 批量回连主操作条 */}
              <div
                className="hh-row-wrap hh-between hh-gap-2"
                style={{
                  padding: "8px 12px",
                  borderRadius: "var(--r-sm)",
                  background: activeSelectedExternalPaths.length > 0 ? "var(--accent-soft)" : "var(--surface-2)",
                  border:
                    activeSelectedExternalPaths.length > 0
                      ? "1px solid var(--accent)"
                      : "1px solid var(--border)",
                  alignItems: "center",
                }}
              >
                <div className="hh-row-wrap hh-gap-2" style={{ alignItems: "center" }}>
                  <Badge tone={activeSelectedExternalPaths.length > 0 ? "accent" : "neutral"}>
                    已选 {activeSelectedExternalPaths.length} / {filteredExternal.length} 份外部草稿
                  </Badge>
                  <span className="hh-xs hh-muted">
                    目标回连剪映目录：<code className="hh-mono">{draftsRoot}</code>
                  </span>
                </div>

                <div className="hh-row-wrap hh-gap-2">
                  <Button
                    size="sm"
                    variant="primary"
                    icon={<Link2 size={13} />}
                    disabled={activeSelectedExternalPaths.length === 0 || Boolean(reconnectingMode)}
                    loading={reconnectingMode === "junction"}
                    onClick={() => void handleReconnectExternalDrafts(activeSelectedExternalPaths, "junction")}
                  >
                    🔗 一键零空间回连到剪映（推荐 · 不占 C 盘）
                  </Button>
                  <Button
                    size="sm"
                    variant="soft"
                    icon={<Download size={13} />}
                    disabled={activeSelectedExternalPaths.length === 0 || Boolean(reconnectingMode)}
                    loading={reconnectingMode === "copy"}
                    onClick={() => void handleReconnectExternalDrafts(activeSelectedExternalPaths, "copy")}
                  >
                    📥 物理拷回剪映原目录
                  </Button>
                  <Button
                    size="sm"
                    variant="ghost"
                    icon={<ExternalLink size={13} />}
                    disabled={activeSelectedExternalPaths.length === 0}
                    loading={Boolean(openingJyPath)}
                    onClick={() => {
                      const firstSel = externalDrafts.find((x) => x.draftPath === activeSelectedExternalPaths[0]);
                      void handleOpenInJianying(
                        firstSel?.linkedDraftPath || activeSelectedExternalPaths[0],
                        firstSel?.draftName
                      );
                    }}
                  >
                    🎬 直接在剪映中打开
                  </Button>
                </div>
              </div>
            </div>

            {filteredExternal.length === 0 && !scanningExternal ? (
              <EmptyState
                cat
                compact
                title={
                  !externalRoot.trim()
                    ? "请先选择外部盘草稿备份目录"
                    : externalQuery.trim()
                      ? "未搜索到匹配的外部盘草稿"
                      : "该外部盘目录下暂未扫描到剪映草稿"
                }
                description={
                  !externalRoot.trim()
                    ? "点击上方「浏览」选择您之前导出草稿的 D 盘 / E 盘 / 移动硬盘文件夹（系统会自动记忆路径，下次打开直接展示）。"
                    : externalQuery.trim()
                      ? "请尝试更换搜索词或清空搜索框"
                      : "请确认所选目录下包含含有 draft_content.json / draft_info.json 的剪映草稿子文件夹。"
                }
                action={
                  externalQuery.trim() ? (
                    <Button size="sm" onClick={() => setExternalQuery("")}>
                      清空搜索
                    </Button>
                  ) : externalRoot.trim() ? (
                    <Button size="sm" icon={<RefreshCw size={13} />} onClick={() => void scanExternalDrafts(undefined, false)}>
                      重新扫描外部盘
                    </Button>
                  ) : undefined
                }
              />
            ) : (
              <Table
                flush
                compact
                loading={scanningExternal}
                data={filteredExternal}
                rowKey={(d: ExternalBackupDraftItem, i) => d.draftPath || `${d.draftName}-${i}`}
                columns={[
                  {
                    key: "sel",
                    width: 44,
                    align: "center",
                    title: (
                      <Tooltip content={allExternalFilteredSelected ? "取消全选外部草稿" : "列首一键全选外部草稿"}>
                        <input
                          type="checkbox"
                          checked={allExternalFilteredSelected}
                          ref={(el) => {
                            if (el) el.indeterminate = someExternalFilteredSelected;
                          }}
                          disabled={filteredExternal.length === 0}
                          onChange={handleToggleSelectAllExternal}
                          aria-label="全选外部盘草稿列表"
                          style={{
                            cursor: filteredExternal.length === 0 ? "not-allowed" : "pointer",
                            accentColor: "var(--accent)",
                            width: 15,
                            height: 15,
                            verticalAlign: "middle",
                          }}
                        />
                      </Tooltip>
                    ),
                    render: (d: ExternalBackupDraftItem) => (
                      <input
                        type="checkbox"
                        checked={selectedExternalPaths.has(d.draftPath)}
                        onChange={() => toggleSelectExternalRow(d.draftPath)}
                        onClick={(e) => e.stopPropagation()}
                        aria-label={`勾选外部草稿 ${d.draftName}`}
                        style={{
                          cursor: "pointer",
                          accentColor: "var(--accent)",
                          width: 15,
                          height: 15,
                          verticalAlign: "middle",
                        }}
                      />
                    ),
                  },
                  {
                    key: "name",
                    title: "外部盘草稿名称与存储路径",
                    sortValue: (d: ExternalBackupDraftItem) => d.draftName,
                    render: (d: ExternalBackupDraftItem) => (
                      <div className={s.pathCell}>
                        <span className="hh-strong">{d.draftName}</span>
                        <span className={s.pathSub}>{d.draftPath}</span>
                      </div>
                    ),
                  },
                  {
                    key: "status",
                    title: "剪映回连状态",
                    width: 215,
                    render: (d: ExternalBackupDraftItem) =>
                      d.reconnected ? (
                        <Badge tone="success">✅ 已回连剪映（零占C盘）</Badge>
                      ) : (
                        <Badge tone="warning">📦 仅存外部盘（未连入剪映）</Badge>
                      ),
                  },
                  {
                    key: "size",
                    title: "草稿体积",
                    width: 104,
                    numeric: true,
                    sortValue: (d: ExternalBackupDraftItem) => d.sizeBytes,
                    render: (d: ExternalBackupDraftItem) => (
                      <span className="hh-mono">{d.sizeBytes > 0 ? fmtBytes(d.sizeBytes) : "—"}</span>
                    ),
                  },
                  {
                    key: "mtime",
                    title: "修改时间",
                    width: 158,
                    render: (d: ExternalBackupDraftItem) => (
                      <span className="hh-xs hh-mono hh-muted">{d.modifiedAt}</span>
                    ),
                  },
                  {
                    key: "act",
                    title: "快捷回连与打开",
                    width: 340,
                    render: (d: ExternalBackupDraftItem) => (
                      <div className="hh-row hh-gap-1">
                        <Button
                          size="sm"
                          variant={d.reconnected ? "soft" : "primary"}
                          icon={<Link2 size={12} />}
                          disabled={Boolean(reconnectingMode)}
                          onClick={() => void handleReconnectExternalDrafts([d.draftPath], "junction")}
                        >
                          零占C盘回连
                        </Button>
                        <Button
                          size="sm"
                          variant="ghost"
                          icon={<Download size={12} />}
                          disabled={Boolean(reconnectingMode)}
                          onClick={() => void handleReconnectExternalDrafts([d.draftPath], "copy")}
                        >
                          物理拷回
                        </Button>
                        <Button
                          size="sm"
                          variant="soft"
                          icon={<ExternalLink size={12} />}
                          loading={openingJyPath === (d.linkedDraftPath || d.draftPath)}
                          onClick={() =>
                            void handleOpenInJianying(d.linkedDraftPath || d.draftPath, d.draftName)
                          }
                        >
                          🎬 直接在剪映中打开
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

      {/* 弹窗 1：批量导出 / 迁移草稿 + 默认自动清理原草稿占空间文件 + 小窗后台运行模式 */}
      <Dialog
        open={migrateOpen}
        onClose={() => !migrating && setMigrateOpen(false)}
        title={`批量导出 / 迁移剪映草稿（已选 ${migratePaths.length} 份）`}
        description="支持导出完成后自动清理原剪映草稿内占空间的缓存与冗余媒体以释放 C 盘，并可一键切换至右下角小窗后台运行。"
        icon={<HardDriveDownload size={18} />}
        size="lg"
        footerBetween
        footer={
          <>
            <Button
              variant="soft"
              icon={<Minimize2 size={14} />}
              onClick={() => {
                if (migrating) {
                  handleSwitchToMiniBackground();
                } else {
                  void handleExecuteBatchMigrate(true);
                }
              }}
            >
              切换小窗后台运行
            </Button>
            <div className="hh-row hh-gap-2">
              <Button onClick={() => setMigrateOpen(false)} disabled={migrating}>
                取消
              </Button>
              <Button
                variant="primary"
                icon={<HardDriveDownload size={14} />}
                loading={migrating}
                onClick={() => void handleExecuteBatchMigrate(false)}
              >
                {cleanSourceData ? "立即导出并清理原草稿空间" : "立即导出到目标位置"}
              </Button>
            </div>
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
              title="选择剪映草稿导出目标文件夹"
              placeholder="点击浏览选择目标目录，例如 D:\JianyingDrafts_Vault"
            />
          </Field>

          <div
            className="hh-col hh-gap-1"
            style={{
              padding: "11px 14px",
              borderRadius: "var(--r-md)",
              background: "color-mix(in srgb, var(--accent-soft) 50%, var(--surface-2))",
              border: "1px solid color-mix(in srgb, var(--accent) 36%, var(--border))",
            }}
          >
            <Checkbox
              checked={cleanSourceData}
              onChange={setCleanSourceData}
              label="导出完成后自动清理原剪映草稿内的占空间文件（释放 C 盘空间）"
            />
            <span className="hh-xs hh-subtle" style={{ paddingLeft: 24, lineHeight: 1.5 }}>
              默认开启：安全校验目标目录导出完整性后，自动清理原 C 盘剪映草稿目录内的大体积缓存/代理与占空间文件，并在完成后精确展示已释放的 MB/GB 空间。
            </span>
          </div>

          <Field label="导出与联接方式" required>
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
                    ⚡ 导出迁移并建立原位无感软链/目录联接（C盘 0 占用，剪映首页仍可直接打开）
                  </strong>
                  <Badge tone="accent">推荐默认</Badge>
                </div>
                <span className="hh-xs hh-muted">
                  实体草稿与大体积素材全部移入新盘，自动在原剪映目录建立 Windows 目录联接（Junction），打开剪映即可直接看到并继续剪辑。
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
                  <strong className="hh-small">📦 导出独立备份副本到目标盘</strong>
                  <Badge tone="neutral">跨机拷盘适用</Badge>
                </div>
                <span className="hh-xs hh-muted">
                  将选中草稿完整导出到移动硬盘或团队共享目录；若上方勾选自动清理，导出校验通过后将同步清理原草稿内冗余占空间缓存。
                </span>
              </button>
            </div>
          </Field>

          {migrating && (
            <div className="hh-col hh-gap-1">
              <div className="hh-row hh-between hh-xs">
                <span>{migrateStageText}</span>
                <span className="hh-mono">{migrateProgress}%</span>
              </div>
              <Progress value={migrateProgress} />
            </div>
          )}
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
