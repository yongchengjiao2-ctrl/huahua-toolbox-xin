import { useCallback, useEffect, useState } from "react";
import {
  BookOpen,
  CheckCircle2,
  Download,
  Eye,
  FileArchive,
  FileUp,
  Layers,
  ListChecks,
  Lock,
  Plus,
  RefreshCw,
  ThumbsUp,
  Waypoints,
  Zap,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, downloadFile, errMsg, qs } from "@/core/api";
import { useAsync, useDebounced } from "@/core/hooks";
import { navigate, useRoute } from "@/core/router";
import {
  Badge,
  Button,
  Card,
  EmptyState,
  ErrorState,
  LoadingBlock,
  Page,
  PageHeader,
  Panel,
  SearchInput,
  Segmented,
  Select,
  Table,
  Tag,
  confirm,
  toast,
  useFilePicker,
  type Column,
} from "@/ui";
import { useCollabProjectStore } from "@/modules/canvas/projectStore";
import { AssetHubNav } from "./AssetHubNav";
import { SkillDetailSheet } from "./SkillDetailSheet";
import { SkillEditorDialog } from "./SkillEditorDialog";
import type {
  CanvasImportResult,
  CollabRoomSummary,
  SkillCategorySummary,
  SkillItem,
  YingceSyncStatus,
} from "./types";
import s from "./SkillHub.module.css";

interface InstalledBundleView {
  id: string;
  name: string;
  version?: string;
  sourceFilename?: string;
  sizeBytes?: number;
  installedBy?: string;
  skillCount: number;
  characterCount: number;
  assetFileCount: number;
  assetFiles?: string[];
  installedAt?: string;
}

interface BundleInstallResp {
  ok?: boolean;
  result?: {
    bundle: InstalledBundleView;
    installedSkills?: SkillItem[];
    characterCount?: number;
    assetFiles?: string[];
  };
}

function fmtSize(bytes?: number) {
  const b = Number(bytes || 0);
  if (b >= 1024 * 1024) return `${(b / 1024 / 1024).toFixed(1)} MB`;
  if (b >= 1024) return `${(b / 1024).toFixed(1)} KB`;
  return `${b} B`;
}

const KIND_SEGMENTS = [
  { value: "", label: "全部" },
  { value: "skill", label: "Skill 技能包" },
  { value: "workflow_sop", label: "流程规范 SOP" },
];

const SORT_OPTIONS = [
  { value: "newest", label: "最新发布" },
  { value: "popular", label: "综合热度" },
  { value: "imports", label: "画布导入最多" },
  { value: "downloads", label: "下载最多" },
  { value: "likes", label: "点赞最多" },
];

export default function SkillHub({ tool }: ToolPageProps) {
  const routeView = useRoute((st) => st.sub.view);
  const [hubView, setHubView] = useState<"skills" | "bundles">(() =>
    routeView === "bundles" ? "bundles" : "skills"
  );
  useEffect(() => {
    if (routeView === "bundles" || routeView === "skills") setHubView(routeView);
  }, [routeView]);

  const {
    projects,
    selectedProjectId,
    selectedEpisodeNo,
    loadProjects,
    selectProjectEpisode,
    openEpisode,
  } = useCollabProjectStore();

  const [filterKind, setFilterKind] = useState("");
  const [filterCategory, setFilterCategory] = useState("");
  const [filterTag, setFilterTag] = useState("");
  const [sortBy, setSortBy] = useState("newest");
  const [query, setQuery] = useState("");
  const debouncedQuery = useDebounced(query, 280);

  const [selectedRoomId, setSelectedRoomId] = useState("room-main-studio");
  const [targetCanvasMode, setTargetCanvasMode] = useState<"collab" | "native">("collab");
  const [editorOpen, setEditorOpen] = useState(false);
  const [editingSkill, setEditingSkill] = useState<SkillItem | null>(null);
  const [detailSkill, setDetailSkill] = useState<SkillItem | null>(null);
  const [uploadingPkg, setUploadingPkg] = useState(false);
  const [installingBundle, setInstallingBundle] = useState(false);
  const [bundles, setBundles] = useState<InstalledBundleView[]>([]);
  const [lastInstall, setLastInstall] = useState<BundleInstallResp["result"] | null>(null);
  const [importingId, setImportingId] = useState("");
  const [likingId, setLikingId] = useState("");

  const loadBundles = useCallback(async () => {
    try {
      const res = await api<{ bundles?: InstalledBundleView[] }>("/api/v1/skills/bundles", {
        skipAuthPrompt: true,
      });
      setBundles(Array.isArray(res?.bundles) ? res.bundles : []);
    } catch {
      // ignore
    }
  }, []);

  useEffect(() => {
    void loadProjects();
    void loadBundles();
  }, [loadProjects, loadBundles]);

  const { data, error, loading, reload } = useAsync(async () => {
    const queryStr = qs({
      kind: filterKind,
      category: filterCategory,
      q: debouncedQuery.trim(),
      tag: filterTag,
      sort: sortBy === "newest" ? "" : sortBy,
    });
    const [listRes, catRes, roomRes, yingceRes] = await Promise.all([
      api<{ items?: SkillItem[]; total?: number }>("/api/v1/skills" + queryStr),
      api<{ categories?: SkillCategorySummary[] }>("/api/v1/skills/categories").catch(() => ({
        categories: [] as SkillCategorySummary[],
      })),
      api<{ rooms?: CollabRoomSummary[] }>("/api/v1/collab/rooms").catch(() => ({
        rooms: [] as CollabRoomSummary[],
      })),
      api<{ yingce?: YingceSyncStatus }>("/api/v1/skills/yingce-status").catch(() => ({
        yingce: undefined as YingceSyncStatus | undefined,
      })),
    ]);
    return {
      items: Array.isArray(listRes.items) ? listRes.items : [],
      categories: Array.isArray(catRes.categories) ? catRes.categories : [],
      rooms: Array.isArray(roomRes.rooms) ? roomRes.rooms : [],
      yingce: yingceRes.yingce,
    };
  }, [filterKind, filterCategory, debouncedQuery, filterTag, sortBy]);

  const items = data?.items || [];
  const categories = data?.categories || [];
  const rooms = data?.rooms || [];
  const yingceStatus = data?.yingce;

  useEffect(() => {
    if (rooms.length > 0 && !rooms.some((r) => r.id === selectedRoomId)) {
      setSelectedRoomId(rooms[0].id);
    }
  }, [rooms, selectedRoomId]);

  useEffect(() => {
    if (!detailSkill) return;
    const fresh = items.find((x) => x.id === detailSkill.id);
    if (fresh) setDetailSkill(fresh);
  }, [items, detailSkill?.id]);

  const handleUploadPackage = useCallback(
    async (files: File[]) => {
      const f = files[0];
      if (!f) return;
      setUploadingPkg(true);
      try {
        const fd = new FormData();
        fd.append("file", f);
        const res = await api<{ skill?: SkillItem }>("/api/v1/skills/upload-package", {
          method: "POST",
          body: fd,
        });
        toast.success(`已上传技能包「${res?.skill?.name || f.name}」`);
        reload();
      } catch (e) {
        toast.error("上传失败：" + errMsg(e));
      } finally {
        setUploadingPkg(false);
      }
    },
    [reload]
  );

  const handleInstallBundle = useCallback(
    async (files: File[]) => {
      const f = files[0];
      if (!f) return;
      setInstallingBundle(true);
      try {
        const fd = new FormData();
        fd.append("file", f);
        const res = await api<BundleInstallResp>("/api/v1/skills/install-bundle", {
          method: "POST",
          body: fd,
        });
        if (res?.result) {
          setLastInstall(res.result);
          toast.success(
            `安装成功：${res.result.bundle.skillCount} 个 Skill · ${res.result.characterCount || 0} 个角色 · ${res.result.bundle.assetFileCount || 0} 项资产`
          );
        }
        await Promise.all([loadBundles(), reload({ silent: true })]);
      } catch (e) {
        toast.error("安装包导入失败：" + errMsg(e));
      } finally {
        setInstallingBundle(false);
      }
    },
    [loadBundles, reload]
  );

  const [pickPackage, packageInput] = useFilePicker(handleUploadPackage, { accept: ".zip,.md,.markdown,.json" });
  const [pickBundle, bundleInput] = useFilePicker(handleInstallBundle, { accept: ".zip,.hhpkg,.json,.md" });

  const handleImportCanvas = useCallback(
    async (item: SkillItem) => {
      setImportingId(item.id);
      try {
        let targetRoomId = selectedRoomId || "room-main-studio";
        if (selectedProjectId) {
          try {
            const opened = await openEpisode(selectedProjectId, selectedEpisodeNo || 1);
            if (opened?.roomId) targetRoomId = opened.roomId;
          } catch {
            targetRoomId = `ep_${selectedProjectId}_${selectedEpisodeNo || 1}`;
          }
        }
        const res = await api<{ import?: CanvasImportResult }>("/api/v1/skills/import-canvas", {
          method: "POST",
          body: {
            skillId: item.id,
            targetRoomId,
            anchorX: 160,
            anchorY: 160,
            syncYingce: true,
          },
        });
        const imp = res?.import || {};
        const nCnt = Array.isArray(imp.nodes) ? imp.nodes.length : 0;
        const eCnt = Array.isArray(imp.edges) ? imp.edges.length : 0;
        toast.success(`已导入「${item.name}」（${nCnt} 节点 / ${eCnt} 连线），正在进入分集画布…`);
        setDetailSkill(null);
        reload({ silent: true });
        navigate("yingce-collab-canvas", {
          sub: {
            mode: targetCanvasMode,
            roomId: targetRoomId,
            importedSkillId: item.id,
            importedSkillName: item.name,
            importedNodes: String(nCnt),
            importedEdges: String(eCnt),
            syncedPath: String(imp.yingcePackagePath || ""),
            importNonce: String(Date.now()),
          },
        });
      } catch (e) {
        toast.error("导入画布失败：" + errMsg(e));
      } finally {
        setImportingId("");
      }
    },
    [selectedProjectId, selectedEpisodeNo, openEpisode, selectedRoomId, targetCanvasMode, reload]
  );

  const handleDownload = useCallback(
    async (item: SkillItem, fmt: "zip" | "md" | "json") => {
      try {
        await downloadFile(
          `/api/v1/skills/download?id=${encodeURIComponent(item.id)}&format=${encodeURIComponent(fmt)}`,
          `${item.slug || item.id}.${fmt}`
        );
        toast.success(`已开始下载技能包（${fmt.toUpperCase()}）`);
        reload({ silent: true });
      } catch (e) {
        toast.error("下载失败：" + errMsg(e));
      }
    },
    [reload]
  );

  const handleLike = useCallback(
    async (item: SkillItem) => {
      setLikingId(item.id);
      try {
        await api("/api/v1/skills/like", {
          method: "POST",
          body: { skillId: item.id, action: "toggle" },
        });
        reload({ silent: true });
      } catch (e) {
        toast.error(errMsg(e));
      } finally {
        setLikingId("");
      }
    },
    [reload]
  );

  const handleDelete = useCallback(
    async (item: SkillItem) => {
      const ok = await confirm({
        title: `删除「${item.name}」？`,
        message: "删除后将无法从技能库恢复，确认继续吗？",
        confirmText: "确认删除",
        danger: true,
      });
      if (!ok) return;
      try {
        await api(`/api/v1/skills/${encodeURIComponent(item.id)}`, { method: "DELETE" });
        toast.success(`已删除「${item.name}」`);
        setDetailSkill(null);
        reload();
      } catch (e) {
        toast.error("删除失败：" + errMsg(e));
      }
    },
    [reload]
  );

  const roomOptions =
    rooms.length > 0
      ? rooms.map((r) => ({ value: r.id, label: `${r.name || r.id} (${r.id})` }))
      : [{ value: "room-main-studio", label: "默认无限画布主房间 (room-main-studio)" }];

  const catOptions = [
    { value: "", label: "全部分类" },
    ...categories.map((c) => ({ value: c.name, label: `${c.name} (${c.totalCount || 0})` })),
  ];

  const hasFilters = Boolean(filterKind || filterCategory || filterTag || query.trim());

  const currentProject = projects.find((p) => p.id === selectedProjectId) || null;
  const epCount = Math.min(Math.max(currentProject?.totalEpisodes || 6, selectedEpisodeNo, 1), 60);
  const bundleCols: Column<InstalledBundleView>[] = [
    { key: "name", title: "安装包名称", render: (b) => <strong>{b.name}</strong> },
    { key: "version", title: "版本", width: 90, render: (b) => <Badge tone="neutral">{b.version || "1.0.0"}</Badge> },
    { key: "skills", title: "Skill 数", numeric: true, render: (b) => `${b.skillCount}` },
    { key: "chars", title: "角色数", numeric: true, render: (b) => `${b.characterCount}` },
    { key: "assets", title: "媒体文件", numeric: true, render: (b) => `${b.assetFileCount}` },
    { key: "size", title: "体积", numeric: true, render: (b) => fmtSize(b.sizeBytes) },
    { key: "file", title: "源文件", render: (b) => <span className="hh-xs hh-subtle">{b.sourceFilename || "—"}</span> },
  ];

  return (
    <Page>
      {packageInput}
      {bundleInput}
      <AssetHubNav active={hubView} onSelectLocalView={setHubView} />

      <PageHeader
        icon={<tool.Icon />}
        title={hubView === "bundles" ? "资产与 Skill 安装包导入" : "Skill 汇总"}
        description="团队 Skill 工作流模板、角色资产卡与专用安装包管理"
        badge={<Badge tone="accent">{hubView === "bundles" ? `${bundles.length} 个已装包` : `${items.length} 项 Skill`}</Badge>}
        actions={
          hubView === "bundles" ? (
            <Button variant="primary" icon={<FileArchive size={14} />} loading={installingBundle} onClick={pickBundle}>
              选择专用安装包 (.zip/.hhpkg)
            </Button>
          ) : (
            <>
              <Button icon={<FileUp />} loading={uploadingPkg} onClick={pickPackage}>
                上传单包
              </Button>
              <Button
                variant="primary"
                icon={<Plus />}
                onClick={() => {
                  setEditingSkill(null);
                  setEditorOpen(true);
                }}
              >
                发布 Skill
              </Button>
            </>
          )
        }
      />

      {hubView === "bundles" ? (
        <div className="hh-col hh-gap-4">
          <Panel
            title="导入专用资产与 Skill 安装包"
            icon={<FileArchive size={15} />}
            actions={
              <Button size="sm" variant="primary" icon={<FileArchive size={13} />} loading={installingBundle} onClick={pickBundle}>
                上传安装包
              </Button>
            }
          >
            <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 12, flexWrap: "wrap" }}>
              <span className="hh-small hh-muted">
                支持最大 512 MB 的 .zip / .hhpkg / .json / .md 专用包，自动解包入库 Skill 节点、角色视觉卡与媒体素材。
              </span>
              {lastInstall && (
                <Badge tone="success" icon={<CheckCircle2 size={12} />}>
                  最近导入：{lastInstall.bundle.name}（+{lastInstall.bundle.skillCount} Skill / +{lastInstall.characterCount || 0} 角色 / +{lastInstall.bundle.assetFileCount} 资产）
                </Badge>
              )}
            </div>
          </Panel>

          <Panel
            title={`已安装资产包 (${bundles.length})`}
            flush
            actions={
              <Button size="sm" variant="secondary" icon={<RefreshCw size={13} />} onClick={loadBundles}>
                刷新
              </Button>
            }
          >
            <Table
              flush
              compact
              data={bundles}
              rowKey={(b) => b.id}
              empty="暂未导入专用资产包，点击右上角上传安装包"
              columns={bundleCols}
            />
          </Panel>
        </div>
      ) : (
        <>
          <Card>
            <div className={s.filterBar}>
              <div className={s.filterRow}>
                <Segmented items={KIND_SEGMENTS} value={filterKind} onChange={setFilterKind} />
                <Select
                  size="sm"
                  value={filterCategory}
                  options={catOptions}
                  onChange={(e) => setFilterCategory(e.target.value)}
                  aria-label="按分类筛选"
                />
                <Select
                  size="sm"
                  value={sortBy}
                  options={SORT_OPTIONS}
                  onChange={(e) => setSortBy(e.target.value)}
                  aria-label="排序方式"
                />
                <SearchInput
                  size="sm"
                  value={query}
                  onChange={setQuery}
                  placeholder="搜索名称、用途或标签…"
                  style={{ flex: 1, minWidth: 180 }}
                />
                <Button size="sm" variant="ghost" icon={<RefreshCw />} onClick={() => reload()} disabled={loading}>
                  刷新
                </Button>
              </div>

              <div className={s.roomBar}>
                <div className="hh-row-wrap hh-gap-2">
                  <span className="hh-small hh-muted hh-row hh-gap-1">
                    <Waypoints size={14} />
                    导入目标：
                  </span>
                  {projects.length > 0 ? (
                    <>
                      <Select
                        size="sm"
                        value={selectedProjectId}
                        options={projects.map((p) => ({ value: p.id, label: `《${p.title}》` }))}
                        onChange={(e) => selectProjectEpisode(e.target.value, 1)}
                        style={{ minWidth: 155 }}
                        aria-label="选择漫剧项目"
                      />
                      <Select
                        size="sm"
                        value={String(selectedEpisodeNo || 1)}
                        options={Array.from({ length: epCount }, (_, i) => ({
                          value: String(i + 1),
                          label: `第${String(i + 1).padStart(2, "0")}集画布`,
                        }))}
                        onChange={(e) => selectProjectEpisode(selectedProjectId, Number(e.target.value || 1))}
                        style={{ minWidth: 120 }}
                        aria-label="选择目标集数"
                      />
                    </>
                  ) : (
                    <Select
                      size="sm"
                      value={selectedRoomId}
                      options={roomOptions}
                      onChange={(e) => setSelectedRoomId(e.target.value || "room-main-studio")}
                      style={{ minWidth: 200 }}
                      aria-label="选择目标画布房间"
                    />
                  )}
                  <Select
                    size="sm"
                    value={targetCanvasMode}
                    options={[
                      { value: "collab", label: "分集协作画布" },
                      { value: "native", label: "原版影策画布" },
                    ]}
                    onChange={(e) => setTargetCanvasMode(e.target.value === "native" ? "native" : "collab")}
                    style={{ minWidth: 140 }}
                    aria-label="选择画布视图"
                  />
                  {yingceStatus?.detected && (
                    <Badge tone="success" title={yingceStatus.primaryDir}>
                      本地库已同步 ({yingceStatus.existingPkgCount})
                    </Badge>
                  )}
                </div>

                {filterTag && (
                  <div className="hh-row hh-gap-2">
                    <span className="hh-xs hh-subtle">标签筛选：</span>
                    <Tag active onRemove={() => setFilterTag("")}>
                      #{filterTag}
                    </Tag>
                  </div>
                )}
              </div>
            </div>
          </Card>

      {loading && !data ? (
        <Card>
          <LoadingBlock rows={5} label="加载技能库列表" />
        </Card>
      ) : error ? (
        <ErrorState error={error} onRetry={() => reload()} />
      ) : items.length === 0 ? (
        <Card>
          <EmptyState
            cat
            title={hasFilters ? "当前筛选条件下暂无 Skill 或流程规范" : "技能库还是空的"}
            description="点击右上角「发布 Skill / SOP」或上传本地 .md / .json 技能包即可入库"
            action={
              hasFilters ? (
                <Button
                  size="sm"
                  onClick={() => {
                    setFilterKind("");
                    setFilterCategory("");
                    setFilterTag("");
                    setQuery("");
                  }}
                >
                  清空筛选条件
                </Button>
              ) : (
                <Button
                  size="sm"
                  variant="primary"
                  icon={<Plus />}
                  onClick={() => {
                    setEditingSkill(null);
                    setEditorOpen(true);
                  }}
                >
                  发布首个 Skill / SOP
                </Button>
              )
            }
          />
        </Card>
      ) : (
        <div className={s.list}>
          {items.map((item) => {
            const isSop = item.kind === "workflow_sop";
            const nodeCount = Array.isArray(item.canvasNodes) ? item.canvasNodes.length : 0;
            const stepCount = Array.isArray(item.sopSteps) ? item.sopSteps.length : 0;
            const tags = (item.tags || []).slice(0, 6);

            return (
              <article key={item.id} className={s.card}>
                <div className={s.cardMain}>
                  <div className={s.cardHeader}>
                    <button type="button" className={s.cardTitle} onClick={() => setDetailSkill(item)}>
                      {item.name}
                    </button>
                    <Badge tone={isSop ? "info" : "accent"}>{isSop ? "流程规范 SOP" : "Skill 技能包"}</Badge>
                    <Badge tone="neutral">{item.category || "通用工具"}</Badge>
                    {item.visibility === "paid_cloud_only" && (
                      <Badge tone="warning" icon={<Lock size={11} />}>
                        云端核心
                      </Badge>
                    )}
                    <span className="hh-xs hh-subtle">
                      v{item.version || "1.0.0"} · {item.authorName || "团队"}
                    </span>
                  </div>

                  <p className={s.cardPurpose}>{item.purpose || "暂无用途简介"}</p>

                  <div className={s.metaStats}>
                    <span className={s.metaItem}>
                      <Layers size={13} />
                      画布模板：{nodeCount > 0 ? `${nodeCount} 节点` : "自动合成"}
                    </span>
                    <span className={s.metaItem}>
                      <ListChecks size={13} />
                      SOP 步骤：{stepCount} 步
                    </span>
                    <span className={s.metaItem}>
                      <Download size={13} />
                      下载 {item.downloads || 0}
                    </span>
                    <span className={s.metaItem}>
                      <Zap size={13} />
                      入画布 {item.importsCount || 0}
                    </span>
                    <span className={s.metaItem}>
                      <ThumbsUp size={13} />
                      点赞 {item.likes || 0}
                    </span>
                  </div>

                  {tags.length > 0 && (
                    <div className={s.tagRow}>
                      {tags.map((t) => (
                        <Tag
                          key={t}
                          active={filterTag === t}
                          onClick={() => setFilterTag((cur) => (cur === t ? "" : t))}
                        >
                          #{t}
                        </Tag>
                      ))}
                    </div>
                  )}
                </div>

                <div className={s.cardActions}>
                  <Button
                    size="sm"
                    variant="soft"
                    block
                    icon={<Zap />}
                    loading={importingId === item.id}
                    onClick={() => handleImportCanvas(item)}
                  >
                    一键导入影策无限画布
                  </Button>

                  <div className={s.dlRow}>
                    <Button size="sm" onClick={() => handleDownload(item, "zip")} title="打包下载 ZIP">
                      .zip
                    </Button>
                    <Button size="sm" onClick={() => handleDownload(item, "md")} title="下载 Markdown">
                      .md
                    </Button>
                    <Button size="sm" onClick={() => handleDownload(item, "json")} title="下载 JSON">
                      .json
                    </Button>
                  </div>

                  <div className={s.subActions}>
                    <Button
                      size="sm"
                      variant="ghost"
                      icon={<ThumbsUp />}
                      loading={likingId === item.id}
                      onClick={() => handleLike(item)}
                    >
                      {item.likes || 0}
                    </Button>
                    <Button
                      size="sm"
                      variant="ghost"
                      icon={isSop ? <BookOpen /> : <Eye />}
                      onClick={() => setDetailSkill(item)}
                    >
                      查看详情
                    </Button>
                  </div>
                </div>
              </article>
            );
          })}
        </div>
      )}
        </>
      )}

      <SkillEditorDialog
        open={editorOpen}
        editing={editingSkill}
        categories={categories}
        onClose={() => setEditorOpen(false)}
        onSaved={() => reload()}
      />

      <SkillDetailSheet
        skill={detailSkill}
        importing={Boolean(detailSkill && importingId === detailSkill.id)}
        onClose={() => setDetailSkill(null)}
        onImport={handleImportCanvas}
        onDownload={handleDownload}
        onEdit={(sk) => {
          setDetailSkill(null);
          setEditingSkill(sk);
          setEditorOpen(true);
        }}
        onDelete={handleDelete}
      />
    </Page>
  );
}
