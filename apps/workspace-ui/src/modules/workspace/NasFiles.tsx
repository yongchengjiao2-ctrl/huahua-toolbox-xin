import { useEffect, useMemo, useState } from "react";
import {
  Activity,
  ArrowUp,
  ChevronRight,
  Copy,
  Download,
  ExternalLink,
  File,
  Folder,
  FolderOpen,
  FolderPlus,
  Globe,
  HardDrive,
  Home as HomeIcon,
  Plus,
  RefreshCw,
  Server,
  Settings2,
  Shuffle,
  Upload,
} from "lucide-react";
import { api, downloadFile, errMsg, qs } from "@/core/api";
import { isAdmin } from "@/core/conn";
import { isInDesktopShell, onDesktopMessage, postDesktopShellMessage } from "@/core/desktop";
import { clsx, copyText, fmtBytes } from "@/core/format";
import { useAsync } from "@/core/hooks";
import { navigate } from "@/core/router";
import type { ToolPageProps } from "@/registry/tools";
import {
  Badge,
  Button,
  Checkbox,
  Dialog,
  EmptyState,
  ErrorState,
  Field,
  Input,
  LoadingBlock,
  Page,
  PageHeader,
  Panel,
  PathPicker,
  SearchInput,
  Table,
  Tag,
  Toolbar,
  prompt,
  toast,
  useFilePicker,
  type Column,
} from "@/ui";
import { fmtLocal, safeHttpHref, uploadForm } from "./shared";
import ws from "./ws.module.css";
import s from "./NasFiles.module.css";

interface NasConfig {
  portalUrl?: string;
  smbMountHint?: string;
  localSyncHint?: string;
}

interface NasMountRoot {
  id: string;
  name: string;
  kind: "sandbox" | "local" | "smb" | string;
  rootPath: string;
  readOnly?: boolean;
  builtIn?: boolean;
  available: boolean;
}

interface DualActiveNode {
  ip: string;
  unc: string;
  reachable: boolean;
  latencyMs: number;
  message?: string;
}

interface DualActiveStatus {
  selectedIp: string;
  selectedUnc: string;
  preferredGroup?: string;
  nodes: DualActiveNode[];
}

interface NasItem {
  name: string;
  relPath?: string;
  isDir: boolean;
  sizeBytes?: number;
  updatedAt?: string;
  downloadUrl?: string;
}

interface NasV2ListResp {
  mount?: NasMountRoot;
  mounts?: NasMountRoot[];
  dualActive?: DualActiveStatus;
  currentDir: string;
  items: NasItem[];
  config?: NasConfig;
}

export default function NasFiles({ tool }: ToolPageProps) {
  const admin = isAdmin();
  const inShell = isInDesktopShell();

  const [mountId, setMountId] = useState("default");
  const [dir, setDir] = useState("");
  const [search, setSearch] = useState("");
  const [uploading, setUploading] = useState(false);
  const [downloadingPath, setDownloadingPath] = useState("");
  const [dragOver, setDragOver] = useState(false);
  const [probingDual, setProbingDual] = useState(false);

  // QuickConnect 实时下载回传状态
  const [remoteDlStatus, setRemoteDlStatus] = useState("");

  // 添加白名单挂载根弹窗
  const [mountOpen, setMountOpen] = useState(false);
  const [newMountName, setNewMountName] = useState("");
  const [newMountPath, setNewMountPath] = useState("");
  const [newMountRo, setNewMountRo] = useState(false);
  const [savingMount, setSavingMount] = useState(false);

  // 门户配置弹窗（管理员）
  const [cfgOpen, setCfgOpen] = useState(false);
  const [portalInput, setPortalInput] = useState("");
  const [smbInput, setSmbInput] = useState("");
  const [savingCfg, setSavingCfg] = useState(false);

  const req = useAsync(async () => {
    try {
      return await api<NasV2ListResp>(`/api/v1/studio/nas/v2/list${qs({ mountId, dir })}`);
    } catch {
      const legacy = await api<NasV2ListResp>(`/api/v1/studio/nas/list${qs({ dir })}`);
      return legacy;
    }
  }, [mountId, dir]);

  useEffect(() => {
    if (!inShell) return;
    const unsubProg = onDesktopMessage("nas_download_progress", (msg) => {
      if (msg?.fileName) {
        const mb = ((Number(msg.bytesReceived) || 0) / (1024 * 1024)).toFixed(1);
        setRemoteDlStatus(`QuickConnect 下载中：${msg.fileName} · ${mb} MB${msg.percent ? ` (${msg.percent}%)` : ""}`);
      }
    });
    const unsubDone = onDesktopMessage("nas_download_completed", (msg) => {
      if (msg?.ok) {
        setRemoteDlStatus(`已下载至本地：${msg.savePath}`);
        toast.success(`NAS 文件已保存：${msg.savePath}`);
      } else if (msg?.error) {
        setRemoteDlStatus(`下载中断：${msg.fileName || ""} (${msg.error})`);
        toast.warning(`NAS 下载中断：${msg.error}`);
      }
    });
    const unsubMix = onDesktopMessage("nas_use_folder_for_mix", (msg) => {
      if (msg?.folderPath) {
        toast.info(`已同步 NAS 素材目录：${msg.folderPath}，正在跳转智能混剪…`);
        navigate("smart-mix");
      }
    });
    return () => {
      unsubProg();
      unsubDone();
      unsubMix();
    };
  }, [inShell]);

  const currentDir = req.data?.currentDir || "";
  const cfg = req.data?.config || {};
  const mounts = req.data?.mounts || [
    { id: "default", name: "团队共享沙盒目录", kind: "sandbox", rootPath: "", builtIn: true, available: true },
  ];
  const activeMount = mounts.find((m) => m.id === mountId) || req.data?.mount || mounts[0];
  const dualActive = req.data?.dualActive;
  const safePortalUrl = safeHttpHref(cfg.portalUrl, "https://quickconnect.cn/zzdy-nas");
  const smbHint = dualActive?.selectedUnc ? `${dualActive.selectedUnc}短剧项目\\剧集素材共享` : cfg.smbMountHint || "\\\\192.168.110.221\\短剧项目\\剧集素材共享";
  const items = req.data?.items || [];

  const parts = useMemo(() => currentDir.split("/").filter(Boolean), [currentDir]);

  const filteredItems = useMemo(() => {
    const q = search.trim().toLowerCase();
    const list = q ? items.filter((it) => it.name.toLowerCase().includes(q)) : items;
    return [...list].sort((a, b) => {
      if (a.isDir !== b.isDir) return a.isDir ? -1 : 1;
      return a.name.localeCompare(b.name, "zh-CN");
    });
  }, [items, search]);

  async function handleProbeDualActive() {
    setProbingDual(true);
    try {
      const res = await api<{ dualActive: DualActiveStatus }>("/api/v1/studio/nas/v2/dual-active", {
        method: "POST",
        body: { group: "" },
      });
      if (inShell) {
        postDesktopShellMessage({ type: "probe_nas_dual_active", action: "probe_nas_dual_active" });
      }
      const da = res.dualActive;
      const alive = (da?.nodes || []).filter((n) => n.reachable).map((n) => n.ip);
      toast.success(
        alive.length
          ? `双活探测完成：在线节点 ${alive.join(" / ")}，当前主用 ${da.selectedIp}`
          : `未检测到内网 221/220 SMB 在线，当前保留 ${da?.selectedIp || "192.168.110.221"}（外网请用 QuickConnect）`
      );
      await req.reload({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setProbingDual(false);
    }
  }

  function handleOpenQuickConnect() {
    if (inShell) {
      postDesktopShellMessage({
        type: "open_nas_remote",
        action: "open_nas_remote",
        portalUrl: safePortalUrl,
        downloadDir: cfg.localSyncHint || "",
      });
      toast.success("正在打开内嵌群晖 QuickConnect 远程下载窗（自动回传下载进度）");
      return;
    }
    window.open(safePortalUrl, "_blank", "noopener,noreferrer");
  }

  async function handleAddMount() {
    if (!newMountPath.trim()) {
      toast.warning("请先通过文件夹选择器选择本地或局域网 SMB 挂载目录");
      return;
    }
    setSavingMount(true);
    try {
      const res = await api<{ mount: NasMountRoot }>("/api/v1/studio/nas/v2/mounts", {
        method: "POST",
        body: {
          name: newMountName.trim(),
          rootPath: newMountPath.trim(),
          readOnly: newMountRo,
        },
      });
      setMountOpen(false);
      setNewMountName("");
      setNewMountPath("");
      setNewMountRo(false);
      if (res.mount?.id) {
        setMountId(res.mount.id);
        setDir("");
      }
      toast.success(`已添加真实挂载目录：${res.mount?.name || newMountPath}`);
      await req.reload({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSavingMount(false);
    }
  }

  async function handleRemoveMount(id: string) {
    try {
      await api("/api/v1/studio/nas/v2/mounts/remove", { method: "POST", body: { mountId: id } });
      if (mountId === id) {
        setMountId("default");
        setDir("");
      }
      toast.success("已移除挂载目录");
      await req.reload({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    }
  }

  async function handleUploadFiles(files: File[]) {
    if (!files.length) return;
    setUploading(true);
    let okCount = 0;
    try {
      for (const f of files) {
        await uploadForm("/api/v1/studio/nas/v2/upload", { mountId, dir: currentDir }, f, f.name);
        okCount++;
      }
      toast.success(
        okCount === 1
          ? `已流式上传至「${activeMount?.name || "共享目录"}」：${files[0].name}`
          : `已流式上传 ${okCount} 个文件`
      );
      await req.reload({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
      if (okCount > 0) await req.reload({ silent: true });
    } finally {
      setUploading(false);
    }
  }

  const [pickFiles, fileInputNode] = useFilePicker((files) => void handleUploadFiles(files), { multiple: true });

  async function handleCreateFolder() {
    const folderName = await prompt({
      title: "新建共享文件夹",
      message: `将在「${activeMount?.name || "当前挂载根"}」下创建子文件夹（请勿包含 .. 或斜杠）`,
      defaultValue: "EP01_成片交接",
      placeholder: "输入文件夹名称",
    });
    if (!folderName || !folderName.trim()) return;
    const clean = folderName.trim();
    if (clean.includes("..") || clean.includes("/") || clean.includes("\\")) {
      toast.warning("文件夹名称不能包含 .. 或斜杠");
      return;
    }
    const rel = currentDir ? `${currentDir}/${clean}` : clean;
    try {
      await api("/api/v1/studio/nas/v2/mkdir", { method: "POST", body: { mountId, dir: rel } });
      toast.success(`已创建文件夹「${clean}」`);
      await req.reload({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    }
  }

  async function handleDownload(item: NasItem) {
    const rel = item.relPath || (currentDir ? `${currentDir}/${item.name}` : item.name);
    const dlUrl =
      item.downloadUrl || `/api/v1/studio/nas/v2/download${qs({ mountId, path: rel })}`;
    setDownloadingPath(rel);
    try {
      await downloadFile(dlUrl, item.name);
      toast.success(`开始下载：${item.name}`);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setDownloadingPath("");
    }
  }

  function openConfigDialog() {
    setPortalInput(cfg.portalUrl || safePortalUrl);
    setSmbInput(cfg.smbMountHint || smbHint);
    setCfgOpen(true);
  }

  async function handleSaveConfig() {
    const rawUrl = portalInput.trim();
    if (rawUrl && !/^https?:\/\//i.test(rawUrl)) {
      toast.warning("外网门户地址必须以 http:// 或 https:// 开头");
      return;
    }
    setSavingCfg(true);
    try {
      await api("/api/v1/studio/nas/config", {
        method: "POST",
        body: {
          portalUrl: rawUrl,
          smbMountHint: smbInput.trim(),
        },
      });
      setCfgOpen(false);
      toast.success("NAS 门户与连接指引已保存");
      await req.reload({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSavingCfg(false);
    }
  }

  function goUp() {
    if (!parts.length) return;
    setDir(parts.slice(0, -1).join("/"));
  }

  const columns: Column<NasItem>[] = useMemo(
    () => [
      {
        key: "name",
        title: "名称",
        sortValue: (r) => `${r.isDir ? "0" : "1"}_${r.name}`,
        render: (r) => {
          const rel = r.relPath || (currentDir ? `${currentDir}/${r.name}` : r.name);
          return r.isDir ? (
            <button
              type="button"
              className={s.nameCell}
              style={{ border: "none", background: "none", padding: 0, cursor: "pointer", color: "var(--accent-text)", fontWeight: 600 }}
              onClick={(e) => {
                e.stopPropagation();
                setDir(rel);
              }}
            >
              <Folder className={s.folderIcon} />
              <span className="hh-ellipsis">{r.name}</span>
            </button>
          ) : (
            <span className={s.nameCell}>
              <File className={s.fileIcon} />
              <span className="hh-strong hh-ellipsis">{r.name}</span>
            </span>
          );
        },
      },
      {
        key: "type",
        title: "类型",
        width: 96,
        render: (r) => <Badge tone={r.isDir ? "accent" : "neutral"}>{r.isDir ? "文件夹" : "共享文件"}</Badge>,
      },
      {
        key: "sizeBytes",
        title: "大小",
        width: 100,
        numeric: true,
        sortValue: (r) => (r.isDir ? -1 : Number(r.sizeBytes || 0)),
        render: (r) => (r.isDir ? "—" : fmtBytes(r.sizeBytes)),
      },
      {
        key: "updatedAt",
        title: "最近修改",
        width: 152,
        sortValue: (r) => r.updatedAt || "",
        render: (r) => <span className={ws.mono}>{fmtLocal(r.updatedAt)}</span>,
      },
      {
        key: "actions",
        title: "操作",
        width: 196,
        align: "right",
        render: (r) => {
          const rel = r.relPath || (currentDir ? `${currentDir}/${r.name}` : r.name);
          return r.isDir ? (
            <Button
              size="sm"
              icon={<FolderOpen />}
              onClick={(e) => {
                e.stopPropagation();
                setDir(rel);
              }}
            >
              打开目录
            </Button>
          ) : (
            <div className="hh-row hh-gap-1" style={{ justifyContent: "flex-end" }}>
              <Button
                size="sm"
                variant="soft"
                icon={<Download />}
                loading={downloadingPath === rel}
                onClick={(e) => {
                  e.stopPropagation();
                  void handleDownload(r);
                }}
              >
                下载
              </Button>
              <Button
                size="sm"
                variant="ghost"
                icon={<Shuffle />}
                onClick={(e) => {
                  e.stopPropagation();
                  navigate("smart-mix");
                }}
              >
                混剪
              </Button>
            </div>
          );
        },
      },
    ],
    [currentDir, downloadingPath, mountId] // eslint-disable-line react-hooks/exhaustive-deps
  );

  return (
    <Page className={ws.cq}>
      {fileInputNode}
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="真实本地/SMB 挂载根白名单管理、内网 221/220 双活容灾热切、流式上传与内嵌群晖 QuickConnect 下载进度回传"
        actions={
          <>
            <Button icon={<RefreshCw />} onClick={() => req.reload()}>
              刷新
            </Button>
            <Button icon={<Activity />} loading={probingDual} onClick={handleProbeDualActive}>
              双活探测 221/220
            </Button>
            <Button icon={<Plus />} onClick={() => setMountOpen(true)}>
              挂载本地/SMB 目录
            </Button>
            {admin && (
              <Button icon={<Settings2 />} onClick={openConfigDialog}>
                门户配置
              </Button>
            )}
            <Button icon={<FolderPlus />} onClick={handleCreateFolder}>
              新建文件夹
            </Button>
            <Button variant="primary" icon={<Upload />} loading={uploading} onClick={pickFiles}>
              流式上传
            </Button>
          </>
        }
      />

      <div className={ws.sectionGap}>
        {/* 外网门户与双活 221/220 SMB 连接状态 */}
        <div className={s.connGrid}>
          <div className={s.connCard}>
            <div className="hh-row hh-gap-3" style={{ minWidth: 0 }}>
              <Globe size={18} className="hh-accent" style={{ flexShrink: 0 }} />
              <div style={{ minWidth: 0 }}>
                <div className="hh-xs hh-subtle">群晖 QuickConnect 外网直连门户</div>
                <div className="hh-small hh-strong hh-ellipsis" title={safePortalUrl}>
                  {safePortalUrl}
                </div>
                {remoteDlStatus && <div className="hh-xs hh-accent">{remoteDlStatus}</div>}
              </div>
            </div>
            <Button size="sm" variant="soft" icon={<ExternalLink />} onClick={handleOpenQuickConnect}>
              {inShell ? "内嵌打开" : "打开"}
            </Button>
          </div>

          <div className={s.connCard}>
            <div className="hh-row hh-gap-3" style={{ minWidth: 0 }}>
              <Server size={18} className="hh-accent" style={{ flexShrink: 0 }} />
              <div style={{ minWidth: 0 }}>
                <div className="hh-row hh-gap-2 hh-row-wrap">
                  <span className="hh-xs hh-subtle">双活内网 SMB 共享（当前主用 {dualActive?.selectedIp || "192.168.110.221"}）</span>
                  {(dualActive?.nodes || []).map((n) => (
                    <Badge key={n.ip} tone={n.reachable ? "success" : "neutral"}>
                      {n.ip.slice(-3)} {n.reachable ? `在线 ${n.latencyMs}ms` : "离线"}
                    </Badge>
                  ))}
                </div>
                <div className={clsx("hh-small hh-strong hh-ellipsis hh-selectable", ws.mono)} title={smbHint}>
                  {smbHint}
                </div>
              </div>
            </div>
            <Button
              size="sm"
              icon={<Copy />}
              onClick={async () => {
                const ok = await copyText(smbHint);
                if (ok) toast.success("双活 SMB 路径已复制到剪贴板");
              }}
            >
              复制
            </Button>
          </div>
        </div>

        {/* 白名单挂载根切换条 */}
        <div className="hh-row hh-row-wrap hh-gap-2" style={{ alignItems: "center" }}>
          <HardDrive size={14} className="hh-subtle" />
          <span className="hh-xs hh-subtle">已授权挂载根：</span>
          {mounts.map((m) => (
            <Tag
              key={m.id}
              active={mountId === m.id}
              onClick={() => {
                setMountId(m.id);
                setDir("");
              }}
              onRemove={!m.builtIn ? () => void handleRemoveMount(m.id) : undefined}
            >
              <span>
                {m.name} ({m.kind === "smb" ? "SMB" : m.kind === "local" ? "本机" : "沙盒"}
                {!m.available ? " · 离线" : ""})
              </span>
            </Tag>
          ))}
        </div>

        {/* 面包屑路径导航与搜索 */}
        <Toolbar>
          <div className={s.breadcrumb}>
            <Button size="sm" variant={currentDir === "" ? "soft" : "ghost"} icon={<HomeIcon />} onClick={() => setDir("")}>
              {activeMount?.name || "共享根目录"}
            </Button>
            {parts.map((p, idx) => {
              const subPath = parts.slice(0, idx + 1).join("/");
              const isLast = idx === parts.length - 1;
              return (
                <span key={subPath} className="hh-row hh-gap-1">
                  <ChevronRight size={14} className="hh-subtle" />
                  <Button size="sm" variant={isLast ? "soft" : "ghost"} onClick={() => setDir(subPath)}>
                    {p}
                  </Button>
                </span>
              );
            })}
          </div>
          <Toolbar.Spacer />
          {parts.length > 0 && (
            <Button size="sm" icon={<ArrowUp />} onClick={goUp}>
              上一级
            </Button>
          )}
          <SearchInput
            size="sm"
            style={{ width: 200 }}
            value={search}
            onChange={setSearch}
            placeholder="筛选当前目录…"
          />
        </Toolbar>

        {/* 文件列表 */}
        <div
          className={clsx(dragOver && s.dropHighlight)}
          style={{ borderRadius: "var(--r-md)" }}
          onDragOver={(e) => {
            e.preventDefault();
            setDragOver(true);
          }}
          onDragLeave={() => setDragOver(false)}
          onDrop={(e) => {
            e.preventDefault();
            setDragOver(false);
            const dropped = Array.from(e.dataTransfer.files || []);
            if (dropped.length) void handleUploadFiles(dropped);
          }}
        >
          <Panel
            title={currentDir ? `${activeMount?.name || "NAS"}：/${currentDir}` : `${activeMount?.name || "共享根目录"}`}
            subtitle={`共 ${filteredItems.length} 项 · 中文/空格/特殊符号文件名自动转义 · io.CopyBuffer 流式传输`}
            flush
          >
            {req.loading && !req.data ? (
              <div style={{ padding: 16 }}>
                <LoadingBlock rows={5} />
              </div>
            ) : req.error ? (
              <div style={{ padding: 16 }}>
                <ErrorState error={req.error} onRetry={() => req.reload()} />
              </div>
            ) : filteredItems.length === 0 ? (
              <EmptyState
                cat
                title={search ? "当前目录没有匹配项" : "当前挂载目录为空"}
                description={
                  search
                    ? "换个关键词试试"
                    : "可将素材或成片拖入此处流式上传，或点击右上角「新建文件夹」整理交接目录"
                }
                action={
                  !search ? (
                    <div className="hh-row hh-gap-2">
                      <Button icon={<FolderPlus />} onClick={handleCreateFolder}>
                        新建文件夹
                      </Button>
                      <Button variant="primary" icon={<Upload />} onClick={pickFiles}>
                        上传交接文件
                      </Button>
                    </div>
                  ) : undefined
                }
              />
            ) : (
              <Table
                flush
                columns={columns}
                data={filteredItems}
                rowKey={(r) => r.relPath || r.name}
                onRowClick={(r) => {
                  if (r.isDir) {
                    const rel = r.relPath || (currentDir ? `${currentDir}/${r.name}` : r.name);
                    setDir(rel);
                  }
                }}
              />
            )}
          </Panel>
        </div>
      </div>

      {/* 添加真实本地/SMB 挂载根白名单弹窗（使用 PathPicker） */}
      <Dialog
        open={mountOpen}
        onClose={() => setMountOpen(false)}
        title="挂载真实本地或局域网 SMB 共享目录"
        description="加入白名单后可直接浏览与流式传输真实磁盘或 \\\\192.168.110.221\\... 共享文件，严格防路径穿越越界"
        icon={<HardDrive />}
        size="md"
        footer={
          <>
            <Button onClick={() => setMountOpen(false)}>取消</Button>
            <Button variant="primary" loading={savingMount} onClick={handleAddMount}>
              加入挂载白名单
            </Button>
          </>
        }
      >
        <div className="hh-col hh-gap-3">
          <Field label="选择本机目录或输入 SMB 共享根路径" required hint="支持本机目录如 D:\\花花NAS素材 或局域网共享 \\\\192.168.110.221\\短剧项目">
            <PathPicker
              mode="folder"
              title="选择要挂载的本地或局域网 SMB 文件夹"
              value={newMountPath}
              onChange={setNewMountPath}
              placeholder="例如 D:\\短剧项目 或 \\\\192.168.110.221\\短剧项目"
            />
          </Field>
          <Field label="显示名称" hint="留空则自动取目录名">
            <Input value={newMountName} onChange={(e) => setNewMountName(e.target.value)} placeholder="如：221主共享 / 本地素材盘" />
          </Field>
          <Checkbox checked={newMountRo} onChange={setNewMountRo} label="仅只读浏览（禁止在此挂载根上传或新建目录）" />
        </div>
      </Dialog>

      {/* 管理员门户配置弹窗 */}
      <Dialog
        open={cfgOpen}
        onClose={() => setCfgOpen(false)}
        title="配置 NAS 外网门户与 SMB 指引"
        description="保存后全体团队成员在 NAS 共享文件顶部将看到最新连接入口"
        icon={<Settings2 />}
        size="md"
        footer={
          <>
            <Button onClick={() => setCfgOpen(false)}>取消</Button>
            <Button variant="primary" loading={savingCfg} onClick={handleSaveConfig}>
              保存配置
            </Button>
          </>
        }
      >
        <div className="hh-col hh-gap-3">
          <Field label="QuickConnect / 外网门户地址" hint="必须以 http:// 或 https:// 开头">
            <Input
              value={portalInput}
              onChange={(e) => setPortalInput(e.target.value)}
              placeholder="https://quickconnect.cn/zzdy-nas"
            />
          </Field>
          <Field label="局域网 SMB 挂载路径提示">
            <Input
              mono
              value={smbInput}
              onChange={(e) => setSmbInput(e.target.value)}
              placeholder="\\192.168.110.221\短剧项目\剧集素材共享"
            />
          </Field>
        </div>
      </Dialog>
    </Page>
  );
}
