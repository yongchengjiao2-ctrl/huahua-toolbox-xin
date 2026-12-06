import { useCallback, useEffect, useState } from "react";
import {
  BookOpen,
  Download,
  Eye,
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
import { navigate } from "@/core/router";
import {
  Badge,
  Button,
  Card,
  EmptyState,
  ErrorState,
  LoadingBlock,
  Page,
  PageHeader,
  SearchInput,
  Segmented,
  Select,
  Tag,
  confirm,
  toast,
  useFilePicker,
} from "@/ui";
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
  const [importingId, setImportingId] = useState("");
  const [likingId, setLikingId] = useState("");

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

  // 如果已有房间列表且当前选中房间不在列表中，自动切换到第一个房间
  useEffect(() => {
    if (rooms.length > 0 && !rooms.some((r) => r.id === selectedRoomId)) {
      setSelectedRoomId(rooms[0].id);
    }
  }, [rooms, selectedRoomId]);

  // 同步更新抽屉内正在查看的 skill 最新计数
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

  const [pickPackage, packageInput] = useFilePicker(handleUploadPackage, { accept: ".zip,.md,.markdown,.json" });

  const handleImportCanvas = useCallback(
    async (item: SkillItem) => {
      const targetRoomId = selectedRoomId || "room-main-studio";
      setImportingId(item.id);
      try {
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
        const syncNote = imp.syncedToYingce ? "，并已落盘同步至影策本地 skill-packages" : "";
        toast.success(`已导入「${item.name}」（${nCnt} 节点 / ${eCnt} 连线${syncNote}），正在直达影策无限画布…`);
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
    [selectedRoomId, targetCanvasMode, reload]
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

  return (
    <Page>
      {packageInput}

      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="自由上传团队 Skill 技能包与制作流程规范（SOP），支持打包下载并一键导入无限画布"
        badge={<Badge tone="accent">共 {items.length} 项</Badge>}
        actions={
          <>
            <Button icon={<FileUp />} loading={uploadingPkg} onClick={pickPackage}>
              上传 .zip/.md/.json
            </Button>
            <Button
              variant="primary"
              icon={<Plus />}
              onClick={() => {
                setEditingSkill(null);
                setEditorOpen(true);
              }}
            >
              发布 Skill / SOP
            </Button>
          </>
        }
      />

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
              placeholder="搜索名称、用途、提示词或标签…"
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
                导入并直达：
              </span>
              <Select
                size="sm"
                value={targetCanvasMode}
                options={[
                  { value: "collab", label: "云端多人协作画布 (自动聚焦节点)" },
                  { value: "native", label: "原版影策画布 (同步 skill-packages)" },
                ]}
                onChange={(e) => setTargetCanvasMode(e.target.value === "native" ? "native" : "collab")}
                style={{ minWidth: 220 }}
                aria-label="选择导入后直达的画布模式"
              />
              <Select
                size="sm"
                value={selectedRoomId}
                options={roomOptions}
                onChange={(e) => setSelectedRoomId(e.target.value || "room-main-studio")}
                style={{ minWidth: 210 }}
                aria-label="选择目标无限画布房间"
              />
              {yingceStatus?.detected && (
                <Badge tone="success" title={yingceStatus.primaryDir}>
                  影策 skill-packages 已连通 ({yingceStatus.existingPkgCount} 包)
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
