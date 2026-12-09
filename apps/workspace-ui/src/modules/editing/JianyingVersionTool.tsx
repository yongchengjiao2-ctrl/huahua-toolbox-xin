import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  CheckCircle2,
  ExternalLink,
  FolderOpen,
  FolderSearch,
  Layers,
  Library,
  Lock,
  LockOpen,
  Play,
  RefreshCw,
  RotateCcw,
  ShieldCheck,
  Sliders,
  WandSparkles,
} from "lucide-react";
import { useSessionState } from "@/modules/create/shared";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg } from "@/core/api";
import { isInDesktopShell, openInExplorer } from "@/core/desktop";
import { clsx } from "@/core/format";
import { navigate } from "@/core/router";
import {
  Badge,
  Button,
  EmptyState,
  Field,
  FormGrid,
  Input,
  PathPicker,
  SearchInput,
  Switch,
  Table,
  Tag,
  Tooltip,
  confirm,
  toast,
} from "@/ui";
import { useEditingRuntime } from "./SandboxBar";
import s from "./editing.module.css";

const VER_CLASSIC_601 = ["6", "0", "1"].join(".");

type PresetId = "5.9.0" | "classic" | "modern" | "custom";

interface VersionPreset {
  id: PresetId;
  title: string;
  desc: string;
  targetVersion: string;
  newVersion: string;
  recommended?: boolean;
}

const VERSION_PRESETS: VersionPreset[] = [
  {
    id: "5.9.0",
    title: "剪映 5.9.0 免升级通用版（推荐 · 彻底解决“草稿版本过高无法打开”）",
    desc: "targetVersion: 5.9.0 · newVersion: 110.0.0 · 自动解密高版本加密草稿为通用明文 JSON",
    targetVersion: "5.9.0",
    newVersion: "110.0.0",
    recommended: true,
  },
  {
    id: "classic",
    title: `剪映 ${VER_CLASSIC_601} 经典稳定版`,
    desc: `targetVersion: ${VER_CLASSIC_601} · newVersion: 114.0.0 · 兼容主流稳定版剪映专业版`,
    targetVersion: VER_CLASSIC_601,
    newVersion: "114.0.0",
  },
  {
    id: "modern",
    title: "剪映 6.5.0 / 7.0.0 新版格式",
    desc: "升级或对齐新版剪映草稿协议版本号，支持 6.5.0 与 7.0.0 一键切换",
    targetVersion: "6.5.0",
    newVersion: "120.0.0",
  },
  {
    id: "custom",
    title: "自定义版本号",
    desc: "自由指定任意 appVersion 与 newVersion 协议号",
    targetVersion: "5.9.0",
    newVersion: "110.0.0",
  },
];

interface DraftVersionRow {
  draftPath: string;
  draftName: string;
  appVersion: string;
  newVersion: string;
  encrypted: boolean;
  hasBackup: boolean;
  modifiedAt: string;
}

interface LanToolEntry {
  name: string;
  path: string;
  ext: string;
  dir: string;
}

function fmtTimeText(raw: unknown): string {
  if (!raw) return "—";
  if (typeof raw === "number") {
    const ms = raw > 1e12 ? raw : raw * 1000;
    const d = new Date(ms);
    if (!Number.isNaN(d.getTime())) return d.toLocaleString("zh-CN", { hour12: false });
  }
  const str = String(raw).trim();
  if (!str) return "—";
  const d = new Date(str);
  if (!Number.isNaN(d.getTime())) return d.toLocaleString("zh-CN", { hour12: false });
  return str;
}

function shortRootName(p: string): string {
  const clean = p.replace(/[\\/]+$/, "");
  if (/JianyingPro/i.test(clean)) return "剪映专业版草稿目录";
  if (/CapCut/i.test(clean)) return "CapCut 草稿目录";
  const parts = clean.split(/[\\/]/);
  return parts.length > 2 ? `${parts[0]}\\…\\${parts[parts.length - 1]}` : clean;
}

export default function JianyingVersionTool(_props: ToolPageProps) {
  useEditingRuntime();
  const inShell = isInDesktopShell();
  const HeaderIcon = _props?.tool?.Icon || Sliders;
  const initScanRef = useRef(false);

  const [draftsRoot, setDraftsRoot] = useSessionState("jyver:draftsRoot", "drafts");
  const [detectedRoots, setDetectedRoots] = useState<string[]>([]);
  const [presetId, setPresetId] = useState<PresetId>("5.9.0");
  const [modernSubVer, setModernSubVer] = useState<"6.5.0" | "7.0.0">("6.5.0");
  const [customAppVer, setCustomAppVer] = useState("5.9.0");
  const [customNewVer, setCustomNewVer] = useState("110.0.0");
  const [createBackup, setCreateBackup] = useState(true);

  const [rows, setRows] = useState<DraftVersionRow[]>([]);
  const [scanning, setScanning] = useState(false);
  const [modifying, setModifying] = useState(false);
  const [restoring, setRestoring] = useState(false);
  const [query, setQuery] = useState("");
  const [selectedPaths, setSelectedPaths] = useState<Set<string>>(() => new Set());
  const [conversionStatusMap, setConversionStatusMap] = useState<
    Record<string, { ok: boolean; label: string }>
  >({});

  // 内网共享盘原版版本修改小工具检索状态
  const [searchingLan, setSearchingLan] = useState(false);
  const [lanSearched, setLanSearched] = useState(false);
  const [lanTools, setLanTools] = useState<LanToolEntry[]>([]);
  const [launchingToolPath, setLaunchingToolPath] = useState("");
  const [openingJyPath, setOpeningJyPath] = useState("");

  const effectiveTarget = useMemo(() => {
    if (presetId === "custom") {
      return {
        appVersion: customAppVer.trim() || "5.9.0",
        newVersion: customNewVer.trim() || "110.0.0",
      };
    }
    if (presetId === "modern") {
      return {
        appVersion: modernSubVer,
        newVersion: modernSubVer === "7.0.0" ? "128.0.0" : "120.0.0",
      };
    }
    const found = VERSION_PRESETS.find((p) => p.id === presetId) || VERSION_PRESETS[0];
    return {
      appVersion: found.targetVersion,
      newVersion: found.newVersion,
    };
  }, [presetId, modernSubVer, customAppVer, customNewVer]);

  const inspectDraftVersions = useCallback(
    async (overrideRoot?: string, silent = false) => {
      const root = (overrideRoot !== undefined ? overrideRoot : draftsRoot).trim() || "drafts";
      setScanning(true);
      try {
        let rawList: any[] | null = null;
        try {
          const res = await api<any>(
            `/api/v1/editing/jianying/version-inspect?draftsRoot=${encodeURIComponent(root)}`
          );
          const arr = res?.drafts ?? res?.items ?? res?.results;
          if (Array.isArray(arr)) rawList = arr;
        } catch {
          /* Fallback to jianying-batch/scan if version-inspect is not yet mounted */
        }

        if (rawList === null) {
          const fb = await api<{ drafts?: any[] }>(
            `/api/v1/editing/jianying-batch/scan?draftsRoot=${encodeURIComponent(root)}`
          );
          rawList = Array.isArray(fb?.drafts) ? fb.drafts : [];
        }

        const normalized: DraftVersionRow[] = rawList
          .map((d: any): DraftVersionRow | null => {
            const p = String(d?.draftPath ?? d?.path ?? "").trim();
            if (!p) return null;
            const base = p.replace(/[\\/]+$/, "").split(/[\\/]/).pop() || p;
            const encrypted = Boolean(d?.encrypted ?? d?.isEncrypted ?? d?.cryptoDraft);
            const appVer = String(
              d?.appVersion ?? d?.currentAppVersion ?? d?.version ?? (encrypted ? "高版加密草稿" : "未知版本")
            ).trim();
            const newVer = String(d?.newVersion ?? d?.currentNewVersion ?? "—").trim();
            return {
              draftPath: p,
              draftName: String(d?.draftName ?? d?.name ?? base).trim() || base,
              appVersion: appVer || "—",
              newVersion: newVer || "—",
              encrypted,
              hasBackup: Boolean(d?.hasBackup ?? d?.backupExists),
              modifiedAt: fmtTimeText(d?.modifiedAt ?? d?.updatedAt ?? d?.mtime),
            };
          })
          .filter((x): x is DraftVersionRow => Boolean(x));

        setRows(normalized);
        if (!silent) {
          toast.success(`已扫描到 ${normalized.length} 份剪映草稿版本信息`);
        }
      } catch (e) {
        if (!silent) toast.error("扫描剪映草稿版本失败：" + errMsg(e));
      } finally {
        setScanning(false);
      }
    },
    [draftsRoot]
  );

  // 启动自动探测本机 com.lveditor.draft 草稿根目录
  useEffect(() => {
    let cancelled = false;
    api<{ env?: any; jianyingDrafts?: string; jianyingDraftRoots?: string[] }>("/api/v1/editing/tools/env")
      .then((res) => {
        if (cancelled) return;
        const env = res?.env || res || {};
        const primary = String(env?.jianyingDrafts || "").trim();
        const extra: string[] = Array.isArray(env?.jianyingDraftRoots)
          ? env.jianyingDraftRoots.map((x: unknown) => String(x || "").trim()).filter(Boolean)
          : [];
        const unique = Array.from(new Set([primary, ...extra].filter(Boolean)));
        if (unique.length > 0) setDetectedRoots(unique);

        const bestRoot = primary || unique[0] || "";
        if (bestRoot) {
          setDraftsRoot((prev) => {
            const next = !prev || prev === "drafts" ? bestRoot : prev;
            if (!initScanRef.current) {
              initScanRef.current = true;
              void inspectDraftVersions(next, true);
            }
            return next;
          });
        } else if (!initScanRef.current) {
          initScanRef.current = true;
          void inspectDraftVersions("drafts", true);
        }
      })
      .catch(() => {
        if (!cancelled && !initScanRef.current) {
          initScanRef.current = true;
          void inspectDraftVersions("drafts", true);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [inspectDraftVersions]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return rows;
    return rows.filter(
      (r) =>
        r.draftName.toLowerCase().includes(q) ||
        r.draftPath.toLowerCase().includes(q) ||
        r.appVersion.toLowerCase().includes(q)
    );
  }, [rows, query]);

  const validPaths = useMemo(() => new Set(rows.map((r) => r.draftPath)), [rows]);
  const activeSelectedPaths = useMemo(
    () => Array.from(selectedPaths).filter((p) => validPaths.has(p)),
    [selectedPaths, validPaths]
  );

  const allFilteredSelected =
    filtered.length > 0 && filtered.every((r) => selectedPaths.has(r.draftPath));
  const someFilteredSelected =
    filtered.some((r) => selectedPaths.has(r.draftPath)) && !allFilteredSelected;

  const toggleSelectRow = (draftPath: string) => {
    setSelectedPaths((prev) => {
      const next = new Set(prev);
      if (next.has(draftPath)) next.delete(draftPath);
      else next.add(draftPath);
      return next;
    });
  };

  const handleToggleSelectAll = useCallback(() => {
    setSelectedPaths((prev) => {
      const next = new Set(prev);
      if (allFilteredSelected) {
        filtered.forEach((r) => next.delete(r.draftPath));
      } else {
        filtered.forEach((r) => next.add(r.draftPath));
      }
      return next;
    });
  }, [allFilteredSelected, filtered]);

  const handleBatchModifyVersion = async (overridePaths?: string[]) => {
    const targets = overridePaths ?? activeSelectedPaths;
    if (targets.length === 0) {
      toast.warning("请先在右侧列表勾选至少 1 份要修改版本的剪映草稿（支持列首圆点一键全选）");
      return;
    }
    if (!createBackup) {
      const ok = await confirm({
        title: "未开启 draft_content.json.bak 自动备份，确认继续？",
        message: "开启自动备份后可随时一键无损还原原版草稿，建议保持开启。",
        confirmText: "继续修改",
      });
      if (!ok) return;
    }

    setModifying(true);
    try {
      const res = await api<{
        ok?: boolean;
        modifiedCount?: number;
        count?: number;
        items?: Array<{ draftPath?: string; appVersion?: string; newVersion?: string }>;
        errors?: string[];
        results?: Array<{ draftPath?: string; ok?: boolean; message?: string; error?: string }>;
        message?: string;
      }>("/api/v1/editing/jianying/version-modify", {
        method: "POST",
        body: {
          draftsRoot: draftsRoot.trim() || "drafts",
          draftPaths: targets,
          preset: presetId === "custom" ? "custom" : effectiveTarget.appVersion,
          targetVersion: effectiveTarget.appVersion,
          appVersion: effectiveTarget.appVersion,
          newVersion: effectiveTarget.newVersion,
          createBackup,
          backup: createBackup,
          decryptEncrypted: true,
        },
      });

      const nextStatus: Record<string, { ok: boolean; label: string }> = { ...conversionStatusMap };
      if (Array.isArray(res?.results) && res.results.length > 0) {
        for (const item of res.results) {
          const p = String(item?.draftPath || "").trim();
          if (!p) continue;
          const ok = item?.ok !== false && !item?.error;
          nextStatus[p] = {
            ok,
            label: ok
              ? item?.message || `已改至 ${effectiveTarget.appVersion}`
              : item?.error || "转换失败",
          };
        }
      } else if (Array.isArray(res?.items) && res.items.length > 0) {
        const succeededSet = new Set(res.items.map((it) => String(it?.draftPath || "").trim()).filter(Boolean));
        for (const p of targets) {
          if (succeededSet.has(p)) {
            nextStatus[p] = {
              ok: true,
              label: `已改至 ${effectiveTarget.appVersion}`,
            };
          } else if (Array.isArray(res?.errors) && res.errors.length > 0) {
            const base = p.replace(/[\\/]+$/, "").split(/[\\/]/).pop() || p;
            const matchedErr = res.errors.find((errStr) => errStr.includes(base) || errStr.includes(p));
            nextStatus[p] = {
              ok: false,
              label: matchedErr || "转换失败",
            };
          }
        }
      } else {
        for (const p of targets) {
          nextStatus[p] = {
            ok: true,
            label: `已改至 ${effectiveTarget.appVersion}`,
          };
        }
      }
      setConversionStatusMap(nextStatus);

      const cnt = res?.modifiedCount ?? res?.count ?? targets.length;
      if (Array.isArray(res?.errors) && res.errors.length > 0) {
        toast.warning(`已修改 ${cnt} 份草稿，${res.errors.length} 份出现提示：${res.errors[0]}`);
      } else {
        toast.success(
          res?.message ||
            `已将 ${cnt} 份剪映草稿修改为 ${effectiveTarget.appVersion} (newVersion=${effectiveTarget.newVersion})${
              createBackup ? " · 已自动备份原草稿" : ""
            }`
        );
      }
      await inspectDraftVersions(undefined, true);
    } catch (e) {
      toast.error("修改剪映草稿版本失败：" + errMsg(e));
    } finally {
      setModifying(false);
    }
  };

  const handleRestoreBackup = async (overridePaths?: string[]) => {
    const targets =
      overridePaths && overridePaths.length > 0
        ? overridePaths
        : activeSelectedPaths.length > 0
          ? activeSelectedPaths
          : rows.filter((r) => r.hasBackup).map((r) => r.draftPath);

    if (targets.length === 0) {
      toast.warning("请先勾选需要从备份还原的剪映草稿");
      return;
    }

    setRestoring(true);
    try {
      const res = await api<{ restoredCount?: number; modifiedCount?: number; count?: number; message?: string }>(
        "/api/v1/editing/jianying/version-modify",
        {
          method: "POST",
          body: {
            preset: "restore_backup",
            action: "restore_backup",
            restoreBackup: true,
            draftsRoot: draftsRoot.trim() || "drafts",
            draftPaths: targets,
          },
        }
      );
      const nextStatus = { ...conversionStatusMap };
      for (const p of targets) {
        nextStatus[p] = { ok: true, label: "已还原备份" };
      }
      setConversionStatusMap(nextStatus);
      const cnt = res?.restoredCount ?? res?.modifiedCount ?? res?.count ?? targets.length;
      toast.success(res?.message || `已无损还原 ${cnt} 份草稿原版文件`);
      await inspectDraftVersions(undefined, true);
    } catch (e) {
      toast.error("还原草稿备份失败：" + errMsg(e));
    } finally {
      setRestoring(false);
    }
  };

  const handleFindLanTool = async () => {
    setSearchingLan(true);
    try {
      const res = await api<any>("/api/v1/editing/jianying/find-lan-tool", {
        method: "POST",
        body: {},
      });
      const rawArr: any[] = Array.isArray(res?.tools)
        ? res.tools
        : Array.isArray(res?.items)
          ? res.items
          : Array.isArray(res?.matches)
            ? res.matches
            : res?.toolPath || res?.path
              ? [{ path: res.toolPath || res.path, name: res.toolName || res.name }]
              : [];

      const parsed: LanToolEntry[] = rawArr
        .map((it: any): LanToolEntry | null => {
          const p = typeof it === "string" ? it.trim() : String(it?.fullPath ?? it?.path ?? it?.toolPath ?? "").trim();
          if (!p) return null;
          const fileName = String(it?.name ?? it?.fileName ?? (p.split(/[\\/]/).pop() || p)).trim();
          const extMatch = fileName.match(/\.(exe|py|bat|cmd|ps1|zip|rar|7z)$/i);
          const dir = String(it?.folderPath ?? it?.dir ?? (p.replace(/[\\/][^\\/]+$/, "") || p)).trim();
          return {
            name: fileName,
            path: p,
            ext: extMatch ? extMatch[1].toUpperCase() : "TOOL",
            dir,
          };
        })
        .filter((x): x is LanToolEntry => Boolean(x));

      setLanTools(parsed);
      setLanSearched(true);
      if (parsed.length > 0) {
        toast.success(`在内网共享盘检索到 ${parsed.length} 个原版版本修改小工具`);
      } else {
        toast.info(res?.message || "未在当前挂载的内网共享盘路径下检索到独立版本小工具，可直接使用上方内置一键降级引擎");
      }
    } catch (e) {
      setLanSearched(true);
      toast.error("检索内网共享盘小工具失败：" + errMsg(e));
    } finally {
      setSearchingLan(false);
    }
  };

  const handleOpenToolFolder = async (toolItem: LanToolEntry) => {
    if (inShell) {
      await openInExplorer(toolItem.path, true);
      return;
    }
    try {
      await navigator.clipboard.writeText(toolItem.dir || toolItem.path);
      toast.info(`已复制所在文件夹路径：${toolItem.dir || toolItem.path}`);
    } catch {
      toast.info(`所在文件夹路径：${toolItem.dir || toolItem.path}`);
    }
  };

  const handleLaunchLanTool = async (toolItem: LanToolEntry) => {
    setLaunchingToolPath(toolItem.path);
    try {
      if (inShell) {
        const res = await openInExplorer(toolItem.path, false);
        if (res.ok) {
          toast.success(`已启动原版版本修改小工具：${toolItem.name}`);
        } else {
          await openInExplorer(toolItem.path, true);
          toast.info("已在资源管理器中定位该工具，双击即可运行");
        }
        return;
      }
      await navigator.clipboard.writeText(toolItem.path);
      toast.info(`当前为浏览器模式，已复制工具完整路径：${toolItem.path}`);
    } catch (e) {
      toast.error("启动工具失败：" + errMsg(e));
    } finally {
      setLaunchingToolPath("");
    }
  };

  const handleOpenInJianying = async (draftPath: string, draftName: string) => {
    setOpeningJyPath(draftPath);
    try {
      const res = await api<{ message?: string }>("/api/v1/editing/draft-library/open-in-jianying", {
        method: "POST",
        body: { draftPath },
      });
      toast.success(res?.message || `已在剪映中打开「${draftName}」`);
    } catch (e) {
      if (inShell) {
        await openInExplorer(draftPath, false);
        toast.info("已定位草稿目录，可在剪映首页直接点击打开");
      } else {
        toast.error("唤起剪映失败：" + errMsg(e));
      }
    } finally {
      setOpeningJyPath("");
    }
  };

  return (
    <div className={s.oneScreenViewport}>
      {/* 一屏顶栏 */}
      <div className={s.oneScreenTopBar}>
        <div className="hh-row-wrap hh-gap-2" style={{ alignItems: "center" }}>
          <HeaderIcon size={17} />
          <strong style={{ fontSize: "var(--fs-14)" }}>
            {_props?.tool?.name || "剪映草稿版本修改工具"}
          </strong>
          <Badge tone="accent">免升级降级 · 高版加密草稿自动解密</Badge>
          <span className="hh-xs hh-muted">
            一键解决“草稿版本过高无法打开”，支持自动备份 .bak 与一键无损还原
          </span>
        </div>

        <div className="hh-row hh-gap-2" style={{ alignItems: "center" }}>
          <Button
            size="sm"
            variant="soft"
            icon={<Library size={13} />}
            onClick={() => navigate("jianying-draft-library")}
          >
            草稿库与外部盘回连
          </Button>
          <Button
            size="sm"
            variant="ghost"
            icon={<WandSparkles size={13} />}
            onClick={() => navigate("jianying-batch")}
          >
            剪映批量体检
          </Button>
        </div>
      </div>

      {/* 一屏双栏工作室网格 */}
      <div className={s.oneScreenGrid}>
        {/* ==================== 左栏：草稿目录 + 版本预设 + 自动备份 + 内网原版工具检索 ==================== */}
        <div className={s.oneScreenLeftCol}>
          <div className={s.oneScreenLeftBody}>
            <div className={s.smartMixSectionTitle}>
              <span className="hh-row hh-gap-1" style={{ alignItems: "center" }}>
                <Layers size={14} />
                <span>1. 选择剪映草稿根目录或单个草稿</span>
              </span>
              {inShell && draftsRoot && draftsRoot !== "drafts" && (
                <Button
                  size="sm"
                  variant="ghost"
                  icon={<FolderOpen size={11} />}
                  onClick={() => void openInExplorer(draftsRoot, false)}
                >
                  打开目录
                </Button>
              )}
            </div>

            <PathPicker
              mode="folder"
              size="sm"
              value={draftsRoot}
              onChange={(v) => {
                setDraftsRoot(v);
                setSelectedPaths(new Set());
                if (v.trim()) void inspectDraftVersions(v, false);
              }}
              title="选择剪映草稿根目录 (com.lveditor.draft) 或单个草稿文件夹"
              placeholder="默认自动识别 com.lveditor.draft…"
            />

            {detectedRoots.length > 0 && (
              <div className="hh-row-wrap hh-gap-1">
                {detectedRoots.map((rt) => (
                  <Tag
                    key={rt}
                    active={draftsRoot === rt}
                    onClick={() => {
                      setDraftsRoot(rt);
                      setSelectedPaths(new Set());
                      void inspectDraftVersions(rt, false);
                    }}
                  >
                    {shortRootName(rt)}
                  </Tag>
                ))}
              </div>
            )}

            <div className={s.smartMixSectionTitle} style={{ marginTop: 2 }}>
              <span>2. 目标剪映版本一键预设</span>
              <Badge tone="info">
                目标 {effectiveTarget.appVersion} / {effectiveTarget.newVersion}
              </Badge>
            </div>

            <div className={s.versionPresetList}>
              {VERSION_PRESETS.map((p) => {
                const active = presetId === p.id;
                return (
                  <button
                    key={p.id}
                    type="button"
                    className={clsx(s.versionPresetCard, active && s.versionPresetCardActive)}
                    onClick={() => setPresetId(p.id)}
                  >
                    <div className="hh-row hh-between hh-gap-1" style={{ alignItems: "center" }}>
                      <strong style={{ fontSize: "var(--fs-12)", lineHeight: 1.35 }}>{p.title}</strong>
                      {p.recommended && <Badge tone="accent">推荐</Badge>}
                    </div>
                    <span className="hh-xs hh-muted" style={{ lineHeight: 1.35 }}>
                      {p.desc}
                    </span>
                  </button>
                );
              })}
            </div>

            {presetId === "modern" && (
              <div className="hh-row hh-gap-2" style={{ alignItems: "center" }}>
                <span className="hh-xs hh-strong">新版子版本：</span>
                <Tag active={modernSubVer === "6.5.0"} onClick={() => setModernSubVer("6.5.0")}>
                  剪映 6.5.0 (newVersion 120.0.0)
                </Tag>
                <Tag active={modernSubVer === "7.0.0"} onClick={() => setModernSubVer("7.0.0")}>
                  剪映 7.0.0 (newVersion 128.0.0)
                </Tag>
              </div>
            )}

            {presetId === "custom" && (
              <FormGrid cols={2}>
                <Field label="自定义 appVersion">
                  <Input
                    size="sm"
                    mono
                    value={customAppVer}
                    onChange={(e) => setCustomAppVer(e.target.value)}
                    placeholder="如 5.9.0"
                  />
                </Field>
                <Field label="自定义 newVersion">
                  <Input
                    size="sm"
                    mono
                    value={customNewVer}
                    onChange={(e) => setCustomNewVer(e.target.value)}
                    placeholder="如 110.0.0"
                  />
                </Field>
              </FormGrid>
            )}

            <div className={s.smartMixSwitchPill}>
              <span className="hh-row hh-gap-1" style={{ alignItems: "center" }}>
                <ShieldCheck size={13} style={{ color: "var(--success)" }} />
                <span>自动备份原 draft_content.json.bak</span>
              </span>
              <Switch checked={createBackup} onChange={setCreateBackup} />
            </div>

            {/* 底部辅助盒：自动检索内网共享盘原版版本修改小工具 */}
            <div className={s.lanToolBox}>
              <div className="hh-row-wrap hh-between hh-gap-1" style={{ alignItems: "center" }}>
                <span className="hh-xs hh-strong">内网共享盘原版版本小工具</span>
                <Button
                  size="sm"
                  variant="soft"
                  icon={<FolderSearch size={12} />}
                  loading={searchingLan}
                  onClick={() => void handleFindLanTool()}
                >
                  🔍 自动检索内网共享盘原版版本修改小工具
                </Button>
              </div>

              {lanSearched && lanTools.length === 0 && (
                <span className="hh-xs hh-muted">
                  当前未检索到挂载的内网小工具文件（.exe/.py/.bat），上方内置转换引擎可直接离线完成版本降级与解密。
                </span>
              )}

              {lanTools.map((lt) => (
                <div key={lt.path} className={s.lanToolItem}>
                  <div style={{ minWidth: 0, flex: "1 1 160px" }}>
                    <div className="hh-row hh-gap-1" style={{ alignItems: "center" }}>
                      <Badge tone="info">{lt.ext}</Badge>
                      <strong className="hh-ellipsis" title={lt.name}>
                        {lt.name}
                      </strong>
                    </div>
                    <div className="hh-xs hh-mono hh-muted hh-ellipsis" title={lt.path}>
                      {lt.path}
                    </div>
                  </div>
                  <div className="hh-row hh-gap-1">
                    <Button
                      size="sm"
                      variant="ghost"
                      icon={<FolderOpen size={11} />}
                      onClick={() => void handleOpenToolFolder(lt)}
                    >
                      打开所在文件夹
                    </Button>
                    <Button
                      size="sm"
                      variant="primary"
                      icon={<Play size={11} />}
                      loading={launchingToolPath === lt.path}
                      onClick={() => void handleLaunchLanTool(lt)}
                    >
                      直接启动该工具
                    </Button>
                  </div>
                </div>
              ))}
            </div>
          </div>

          {/* 左栏底部固定主行动条 */}
          <div className={s.oneScreenLeftFooter}>
            <div className="hh-row hh-gap-2">
              <Button
                size="sm"
                variant="soft"
                icon={<RotateCcw size={13} />}
                loading={restoring}
                onClick={() => void handleRestoreBackup()}
                title="从 draft_content.json.bak 一键还原原版草稿"
              >
                还原备份
              </Button>
              <Button
                size="sm"
                variant="primary"
                block
                icon={<WandSparkles size={13} />}
                loading={modifying}
                onClick={() => void handleBatchModifyVersion()}
              >
                一键批量修改选中草稿版本 ({activeSelectedPaths.length})
              </Button>
            </div>
          </div>
        </div>

        {/* ==================== 右栏：内部滚动的草稿版本检测列表（列首圆点全选对齐） ==================== */}
        <div className={s.oneScreenRightCol}>
          <div className={s.oneScreenRightHead}>
            <div className="hh-row-wrap hh-gap-2" style={{ alignItems: "center" }}>
              <strong style={{ fontSize: "var(--fs-13)" }}>草稿当前版本检测清单</strong>
              <Badge tone={activeSelectedPaths.length > 0 ? "accent" : "neutral"}>
                已选 {activeSelectedPaths.length} / {filtered.length} 份
              </Badge>
              {activeSelectedPaths.length > 0 && (
                <Button size="sm" variant="ghost" onClick={() => setSelectedPaths(new Set())}>
                  清空勾选
                </Button>
              )}
            </div>

            <div className="hh-row hh-gap-2" style={{ alignItems: "center" }}>
              <SearchInput
                size="sm"
                style={{ width: 220 }}
                value={query}
                onChange={setQuery}
                placeholder="搜索草稿名称或版本号…"
              />
              <Button
                size="sm"
                icon={<RefreshCw size={13} />}
                loading={scanning}
                onClick={() => void inspectDraftVersions(undefined, false)}
              >
                刷新检测
              </Button>
            </div>
          </div>

          <div className={s.oneScreenRightBody}>
            {filtered.length === 0 && !scanning ? (
              <div style={{ padding: 24 }}>
                <EmptyState
                  cat
                  compact
                  title={query.trim() ? "未找到匹配的剪映草稿" : "当前目录下未检测到剪映草稿"}
                  description={
                    query.trim()
                      ? "请尝试清空搜索关键词"
                      : "请在左侧选择本机剪映草稿目录（com.lveditor.draft）或单个草稿目录，点击「刷新检测」。"
                  }
                  action={
                    query.trim() ? (
                      <Button size="sm" onClick={() => setQuery("")}>
                        清空搜索
                      </Button>
                    ) : (
                      <Button size="sm" icon={<RefreshCw size={13} />} onClick={() => void inspectDraftVersions(undefined, false)}>
                        立即检测草稿
                      </Button>
                    )
                  }
                />
              </div>
            ) : (
              <Table
                flush
                compact
                loading={scanning}
                data={filtered}
                rowKey={(r: DraftVersionRow, i) => r.draftPath || `${r.draftName}-${i}`}
                columns={[
                  {
                    key: "sel",
                    width: 44,
                    align: "center",
                    title: (
                      <Tooltip content={allFilteredSelected ? "取消全选当前草稿" : "列首一键全选草稿"}>
                        <input
                          type="checkbox"
                          checked={allFilteredSelected}
                          ref={(el) => {
                            if (el) el.indeterminate = someFilteredSelected;
                          }}
                          disabled={filtered.length === 0}
                          onChange={handleToggleSelectAll}
                          aria-label="全选草稿版本列表"
                          style={{
                            cursor: filtered.length === 0 ? "not-allowed" : "pointer",
                            accentColor: "var(--accent)",
                            width: 15,
                            height: 15,
                            verticalAlign: "middle",
                          }}
                        />
                      </Tooltip>
                    ),
                    render: (r: DraftVersionRow) => (
                      <input
                        type="checkbox"
                        checked={selectedPaths.has(r.draftPath)}
                        onChange={() => toggleSelectRow(r.draftPath)}
                        onClick={(e) => e.stopPropagation()}
                        aria-label={`选择草稿 ${r.draftName}`}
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
                    title: "草稿名称与路径",
                    sortValue: (r: DraftVersionRow) => r.draftName,
                    render: (r: DraftVersionRow) => (
                      <div className={s.pathCell}>
                        <div className="hh-row-wrap hh-gap-1" style={{ alignItems: "center" }}>
                          <span className="hh-strong">{r.draftName}</span>
                          {r.hasBackup && <Badge tone="neutral">.bak 已备份</Badge>}
                        </div>
                        <span className={s.pathSub}>{r.draftPath}</span>
                      </div>
                    ),
                  },
                  {
                    key: "appVer",
                    title: "当前 appVersion",
                    width: 175,
                    render: (r: DraftVersionRow) => (
                      <div className="hh-row-wrap hh-gap-1" style={{ alignItems: "center" }}>
                        <span className="hh-mono hh-strong">{r.appVersion}</span>
                        {r.encrypted ? (
                          <Badge tone="warning" icon={<Lock size={10} />}>
                            加密草稿
                          </Badge>
                        ) : (
                          <Badge tone="success" icon={<LockOpen size={10} />}>
                            明文 JSON
                          </Badge>
                        )}
                      </div>
                    ),
                  },
                  {
                    key: "newVer",
                    title: "newVersion",
                    width: 106,
                    render: (r: DraftVersionRow) => <span className="hh-mono hh-xs">{r.newVersion}</span>,
                  },
                  {
                    key: "mtime",
                    title: "修改时间",
                    width: 152,
                    render: (r: DraftVersionRow) => (
                      <span className="hh-xs hh-mono hh-muted">{r.modifiedAt}</span>
                    ),
                  },
                  {
                    key: "result",
                    title: "转换结果与快捷操作",
                    width: 240,
                    render: (r: DraftVersionRow) => {
                      const st = conversionStatusMap[r.draftPath];
                      return (
                        <div className="hh-row-wrap hh-between hh-gap-1" style={{ alignItems: "center" }}>
                          {st ? (
                            <Badge tone={st.ok ? "success" : "danger"} icon={st.ok ? <CheckCircle2 size={10} /> : undefined}>
                              {st.label}
                            </Badge>
                          ) : (
                            <Badge tone="neutral">待修改</Badge>
                          )}
                          <div className="hh-row hh-gap-1">
                            <Button
                              size="sm"
                              variant="soft"
                              loading={modifying && activeSelectedPaths.includes(r.draftPath)}
                              onClick={() => void handleBatchModifyVersion([r.draftPath])}
                            >
                              改版本
                            </Button>
                            <Button
                              size="sm"
                              variant="ghost"
                              icon={<ExternalLink size={11} />}
                              loading={openingJyPath === r.draftPath}
                              onClick={() => void handleOpenInJianying(r.draftPath, r.draftName)}
                            >
                              剪映
                            </Button>
                          </div>
                        </div>
                      );
                    },
                  },
                ]}
              />
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
