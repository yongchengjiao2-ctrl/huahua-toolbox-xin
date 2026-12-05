import { useMemo, useState } from "react";
import {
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
  RefreshCw,
  Settings2,
  Shuffle,
  Upload,
} from "lucide-react";
import { api, downloadFile, errMsg, qs } from "@/core/api";
import { isAdmin } from "@/core/conn";
import { clsx, copyText, fmtBytes } from "@/core/format";
import { useAsync } from "@/core/hooks";
import { navigate } from "@/core/router";
import type { ToolPageProps } from "@/registry/tools";
import {
  Badge,
  Button,
  Dialog,
  EmptyState,
  ErrorState,
  Field,
  Input,
  LoadingBlock,
  Page,
  PageHeader,
  Panel,
  SearchInput,
  Table,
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
}

interface NasItem {
  name: string;
  relPath?: string;
  isDir: boolean;
  sizeBytes?: number;
  updatedAt?: string;
  downloadUrl?: string;
}

interface NasListResp {
  currentDir: string;
  items: NasItem[];
  config?: NasConfig;
}

export default function NasFiles({ tool }: ToolPageProps) {
  const admin = isAdmin();
  const [dir, setDir] = useState("");
  const [search, setSearch] = useState("");
  const [uploading, setUploading] = useState(false);
  const [downloadingPath, setDownloadingPath] = useState("");
  const [dragOver, setDragOver] = useState(false);

  // 门户配置弹窗（管理员）
  const [cfgOpen, setCfgOpen] = useState(false);
  const [portalInput, setPortalInput] = useState("");
  const [smbInput, setSmbInput] = useState("");
  const [savingCfg, setSavingCfg] = useState(false);

  const req = useAsync(async () => {
    return api<NasListResp>(`/api/v1/studio/nas/list${qs({ dir })}`);
  }, [dir]);

  const currentDir = req.data?.currentDir || "";
  const cfg = req.data?.config || {};
  const safePortalUrl = safeHttpHref(cfg.portalUrl, "https://quickconnect.cn/zzdy-nas");
  const smbHint = cfg.smbMountHint || "\\\\NAS-STUDIO\\HuahuaShared";
  const items = req.data?.items || [];

  const parts = useMemo(() => currentDir.split("/").filter(Boolean), [currentDir]);

  const filteredItems = useMemo(() => {
    const q = search.trim().toLowerCase();
    const list = q ? items.filter((it) => it.name.toLowerCase().includes(q)) : items;
    // 文件夹排在前面
    return [...list].sort((a, b) => {
      if (a.isDir !== b.isDir) return a.isDir ? -1 : 1;
      return a.name.localeCompare(b.name, "zh-CN");
    });
  }, [items, search]);

  async function handleUploadFiles(files: File[]) {
    if (!files.length) return;
    setUploading(true);
    let okCount = 0;
    try {
      for (const f of files) {
        await uploadForm("/api/v1/studio/nas/upload", { dir: currentDir }, f, f.name);
        okCount++;
      }
      toast.success(
        okCount === 1
          ? `已上传至共享目录：${files[0].name}`
          : `已成功上传 ${okCount} 个文件至当前共享目录`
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
      message: "将在当前目录下创建子文件夹（请勿包含 .. 或路径斜杠）",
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
      await api("/api/v1/studio/nas/mkdir", { method: "POST", body: { dir: rel } });
      toast.success(`已创建文件夹「${clean}」`);
      await req.reload({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    }
  }

  async function handleDownload(item: NasItem) {
    const rel = item.relPath || (currentDir ? `${currentDir}/${item.name}` : item.name);
    const path = item.downloadUrl || `/api/v1/studio/nas/download${qs({ path: rel })}`;
    setDownloadingPath(rel);
    try {
      await downloadFile(path, item.name);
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
    [currentDir, downloadingPath] // eslint-disable-line react-hooks/exhaustive-deps
  );

  return (
    <Page className={ws.cq}>
      {fileInputNode}
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="安全浏览团队共享素材与成片交接目录，支持拖拽上传、新建子目录与群晖门户直连"
        actions={
          <>
            <Button icon={<RefreshCw />} onClick={() => req.reload()}>
              刷新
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
              上传文件
            </Button>
          </>
        }
      />

      <div className={ws.sectionGap}>
        {/* 外网门户与内网 SMB 连接指引 */}
        <div className={s.connGrid}>
          <div className={s.connCard}>
            <div className="hh-row hh-gap-3" style={{ minWidth: 0 }}>
              <Globe size={18} className="hh-accent" style={{ flexShrink: 0 }} />
              <div style={{ minWidth: 0 }}>
                <div className="hh-xs hh-subtle">群晖外网直连门户</div>
                <div className="hh-small hh-strong hh-ellipsis" title={safePortalUrl}>
                  {safePortalUrl}
                </div>
              </div>
            </div>
            <Button
              size="sm"
              variant="soft"
              icon={<ExternalLink />}
              onClick={() => window.open(safePortalUrl, "_blank", "noopener,noreferrer")}
            >
              打开
            </Button>
          </div>

          <div className={s.connCard}>
            <div className="hh-row hh-gap-3" style={{ minWidth: 0 }}>
              <HardDrive size={18} className="hh-accent" style={{ flexShrink: 0 }} />
              <div style={{ minWidth: 0 }}>
                <div className="hh-xs hh-subtle">内网 SMB 挂载路径</div>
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
                if (ok) toast.success("SMB 路径已复制到剪贴板");
              }}
            >
              复制
            </Button>
          </div>
        </div>

        {/* 面包屑路径导航与搜索 */}
        <Toolbar>
          <div className={s.breadcrumb}>
            <Button size="sm" variant={currentDir === "" ? "soft" : "ghost"} icon={<HomeIcon />} onClick={() => setDir("")}>
              共享根目录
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

        {/* 文件列表（支持拖拽上传） */}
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
            title={currentDir ? `目录：/${currentDir}` : "共享根目录"}
            subtitle={`共 ${filteredItems.length} 项 · 支持直接拖入文件上传`}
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
                title={search ? "当前目录没有匹配项" : "当前共享文件夹为空"}
                description={
                  search
                    ? "换个关键词试试"
                    : "可将素材或成片拖入此处上传，或点击右上角「新建文件夹」整理交接目录"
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
              placeholder="\\NAS-STUDIO\HuahuaShared"
            />
          </Field>
        </div>
      </Dialog>
    </Page>
  );
}
