import { useCallback, useEffect, useMemo, useState, type DragEvent } from "react";
import {
  BookOpen,
  Bot,
  Clapperboard,
  Download,
  Eye,
  FileUp,
  Film,
  Flame,
  FolderKanban,
  Globe2,
  Hash,
  Layers,
  LayoutGrid,
  List,
  ListChecks,
  Lock,
  Music2,
  Plus,
  RefreshCw,
  Scissors,
  Sparkles,
  Swords,
  ThumbsUp,
  UploadCloud,
  UserCheck,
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
  SearchInput,
  Select,
  Tag,
  confirm,
  toast,
  useFilePicker,
} from "@/ui";
import { AIToolInstallDialog } from "./AIToolInstallDialog";
import { SkillDetailSheet } from "./SkillDetailSheet";
import { SkillEditorDialog } from "./SkillEditorDialog";
import {
  DEFAULT_SKILL_CATEGORIES,
  type CanvasImportResult,
  type CollabRoomSummary,
  type SkillCategorySummary,
  type SkillItem,
  type SkillViewMode,
  type YingceSyncStatus,
} from "./types";
import s from "./SkillHub.module.css";

type RailCollection = "all" | "skill" | "workflow_sop" | "bgm";

const SORT_OPTIONS = [
  { value: "newest", label: "最新发布" },
  { value: "popular", label: "综合热度" },
  { value: "imports", label: "导入次数最多" },
  { value: "downloads", label: "下载最多" },
  { value: "likes", label: "点赞最多" },
];

const CATEGORY_VISUALS: Record<string, { color: string; icon: React.ReactNode }> = {
  分镜剧本: { color: "#e59235", icon: <BookOpen size={14} /> },
  打戏提示词: { color: "#e25845", icon: <Swords size={14} /> },
  角色一致性: { color: "#8b63e8", icon: <UserCheck size={14} /> },
  视频生图工作流: { color: "#2d8cf0", icon: <Film size={14} /> },
  剪辑成片SOP: { color: "#19a974", icon: <Scissors size={14} /> },
  海外漫剧规范: { color: "#d97706", icon: <Globe2 size={14} /> },
  通用工具: { color: "#64748b", icon: <Clapperboard size={14} /> },
};

function isBgmSkillItem(item: SkillItem): boolean {
  if (!item) return false;
  if (item.id === "builtin_skill_bgm_recommender") return true;
  const slug = (item.slug || "").toLowerCase();
  const name = (item.name || "").toLowerCase();
  if (slug.includes("bgm") || name.includes("bgm") || name.includes("配乐")) return true;
  return (item.tags || []).some((t) => t.toLowerCase().includes("bgm") || t.includes("配乐"));
}

function getCategoryVisual(category: string, isBgm: boolean) {
  if (isBgm) {
    return { color: "var(--success)", icon: <Music2 size={15} /> };
  }
  return CATEGORY_VISUALS[category] || { color: "var(--accent)", icon: <Sparkles size={14} /> };
}

export default function SkillHub({ tool }: ToolPageProps) {
  const [collection, setCollection] = useState<RailCollection>("all");
  const [filterCategory, setFilterCategory] = useState("");
  const [filterTag, setFilterTag] = useState("");
  const [sortBy, setSortBy] = useState("newest");
  const [query, setQuery] = useState("");
  const debouncedQuery = useDebounced(query, 240);
  const [viewMode, setViewMode] = useState<SkillViewMode>("grid");

  const [selectedRoomId, setSelectedRoomId] = useState("room-main-studio");
  const [targetCanvasMode, setTargetCanvasMode] = useState<"native" | "collab">("native");
  const [editorOpen, setEditorOpen] = useState(false);
  const [editingSkill, setEditingSkill] = useState<SkillItem | null>(null);
  const [detailSkill, setDetailSkill] = useState<SkillItem | null>(null);
  const [aiInstallSkill, setAiInstallSkill] = useState<SkillItem | null>(null);
  const [uploadingPkg, setUploadingPkg] = useState(false);
  const [dragActive, setDragActive] = useState(false);
  const [importingId, setImportingId] = useState("");
  const [likingId, setLikingId] = useState("");

  const apiKind = collection === "skill" || collection === "workflow_sop" ? collection : "";

  const { data, error, loading, reload } = useAsync(async () => {
    const queryStr = qs({
      kind: apiKind,
      category: filterCategory,
      q: debouncedQuery.trim(),
      tag: filterTag,
      sort: sortBy === "newest" ? "" : sortBy,
    });
    const [listRes, allRes, catRes, roomRes, yingceRes] = await Promise.all([
      api<{ items?: SkillItem[]; total?: number }>("/api/v1/skills" + queryStr),
      api<{ items?: SkillItem[] }>("/api/v1/skills").catch(() => ({ items: [] as SkillItem[] })),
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
      allItems: Array.isArray(allRes.items) ? allRes.items : [],
      categories: Array.isArray(catRes.categories) ? catRes.categories : [],
      rooms: Array.isArray(roomRes.rooms) ? roomRes.rooms : [],
      yingce: yingceRes.yingce,
    };
  }, [apiKind, filterCategory, debouncedQuery, filterTag, sortBy]);

  const rawItems = data?.items || [];
  const allItems = data?.allItems?.length ? data.allItems : rawItems;
  const categories = data?.categories || [];
  const rooms = data?.rooms || [];
  const yingceStatus = data?.yingce;

  // Apply BGM collection filter cleanly & surface BGM skill at top when relevant
  const items = useMemo(() => {
    const filtered = collection === "bgm" ? rawItems.filter(isBgmSkillItem) : rawItems;
    return [...filtered].sort((a, b) => {
      const aBgm = a.id === "builtin_skill_bgm_recommender" ? 1 : 0;
      const bBgm = b.id === "builtin_skill_bgm_recommender" ? 1 : 0;
      if (aBgm !== bBgm && sortBy === "newest") return bBgm - aBgm;
      return 0;
    });
  }, [rawItems, collection, sortBy]);

  const bgmSkill = useMemo(
    () => allItems.find((x) => x.id === "builtin_skill_bgm_recommender") || allItems.find(isBgmSkillItem) || null,
    [allItems]
  );

  const counts = useMemo(() => {
    const total = allItems.length;
    const skills = allItems.filter((x) => x.kind !== "workflow_sop").length;
    const sops = allItems.filter((x) => x.kind === "workflow_sop").length;
    const bgm = allItems.filter(isBgmSkillItem).length;
    const byCat = new Map<string, number>();
    for (const it of allItems) {
      const c = it.category || "通用工具";
      byCat.set(c, (byCat.get(c) || 0) + 1);
    }
    return { total, skills, sops, bgm, byCat };
  }, [allItems]);

  const railCategories = useMemo(() => {
    const ordered: string[] = [...DEFAULT_SKILL_CATEGORIES];
    for (const c of categories) {
      if (c.name && !ordered.includes(c.name)) ordered.push(c.name);
    }
    return ordered.map((name) => {
      const fromApi = categories.find((c) => c.name === name);
      return {
        name,
        count: fromApi?.totalCount ?? counts.byCat.get(name) ?? 0,
      };
    });
  }, [categories, counts.byCat]);

  const topTags = useMemo(() => {
    const freq = new Map<string, number>();
    for (const it of allItems) {
      for (const t of it.tags || []) {
        const clean = String(t || "").trim();
        if (!clean) continue;
        freq.set(clean, (freq.get(clean) || 0) + 1);
      }
    }
    return Array.from(freq.entries())
      .sort((a, b) => b[1] - a[1])
      .slice(0, 14)
      .map(([tag]) => tag);
  }, [allItems]);

  useEffect(() => {
    if (rooms.length > 0 && !rooms.some((r) => r.id === selectedRoomId)) {
      setSelectedRoomId(rooms[0].id);
    }
  }, [rooms, selectedRoomId]);

  useEffect(() => {
    if (!detailSkill) return;
    const fresh = allItems.find((x) => x.id === detailSkill.id);
    if (fresh) setDetailSkill(fresh);
  }, [allItems, detailSkill?.id]);

  const handleUploadPackage = useCallback(
    async (files: File[]) => {
      const valid = files.filter((f) => /\.(zip|md|markdown|json)$/i.test(f.name));
      const f = valid[0] || files[0];
      if (!f) return;
      if (!/\.(zip|md|markdown|json)$/i.test(f.name)) {
        toast.warning("仅支持上传 .zip / .md / .json 格式的 Skill 或 SOP 资产包");
        return;
      }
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

  const handleDragOver = (e: DragEvent<HTMLDivElement>) => {
    e.preventDefault();
    e.stopPropagation();
    if (!dragActive) setDragActive(true);
  };

  const handleDragLeave = (e: DragEvent<HTMLDivElement>) => {
    e.preventDefault();
    e.stopPropagation();
    const related = e.relatedTarget as Node | null;
    if (!related || !e.currentTarget.contains(related)) {
      setDragActive(false);
    }
  };

  const handleDrop = (e: DragEvent<HTMLDivElement>) => {
    e.preventDefault();
    e.stopPropagation();
    setDragActive(false);
    const dropped = Array.from(e.dataTransfer?.files || []);
    if (dropped.length > 0) {
      void handleUploadPackage(dropped);
    }
  };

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
        const syncNote = imp.syncedToYingce ? "，并已同步至影策本地 skill-packages" : "";
        toast.success(`已导入「${item.name}」（${nCnt} 节点 / ${eCnt} 连线${syncNote}），正在前往影策无限画布…`);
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
      : [{ value: "room-main-studio", label: "默认画布主房间 (room-main-studio)" }];

  const hasFilters = Boolean(collection !== "all" || filterCategory || filterTag || query.trim());

  const activeScopeTitle = useMemo(() => {
    if (filterCategory) return filterCategory;
    if (collection === "skill") return "Agent Skills";
    if (collection === "workflow_sop") return "流程规范 SOP";
    if (collection === "bgm") return "BGM 音乐配乐技能";
    return "全部资产与技能";
  }, [collection, filterCategory]);

  const showBgmSpotlight =
    Boolean(bgmSkill) &&
    !debouncedQuery.trim() &&
    !filterTag &&
    (collection === "all" || collection === "skill" || collection === "bgm") &&
    (!filterCategory || filterCategory === bgmSkill?.category);

  return (
    <Page width="flush">
      {packageInput}

      <div
        className={s.layout}
        onDragOver={handleDragOver}
        onDragLeave={handleDragLeave}
        onDrop={handleDrop}
      >
        {/* 左侧集合 / 分类 / 标签导航栏 */}
        <aside className={s.rail}>
          <div className={s.railBrand}>
            <span className={s.railTitle}>
              <tool.Icon size={17} style={{ color: "var(--accent-text)" }} />
              资产与 Skill 库
            </span>
            <Badge tone="accent">{counts.total}</Badge>
          </div>

          {/* 拖拽上传区 */}
          <button
            type="button"
            className={`${s.dropZone} ${dragActive ? s.dropZoneActive : ""}`}
            onClick={pickPackage}
            disabled={uploadingPkg}
          >
            <UploadCloud size={20} />
            <span className={s.dropZoneTitle}>
              {uploadingPkg ? "正在解析入库…" : "拖拽或点击上传技能包"}
            </span>
            <span className={s.dropZoneSub}>支持 .zip / .md / .json（自动解析）</span>
          </button>

          {/* 集合视角 */}
          <div className={s.railSection}>
            <div className={s.railSectionLabel}>
              <span>资产集合</span>
            </div>
            <button
              type="button"
              className={`${s.railItem} ${collection === "all" && !filterCategory ? s.railItemActive : ""}`}
              onClick={() => {
                setCollection("all");
                setFilterCategory("");
              }}
            >
              <span className={s.railItemLeft}>
                <FolderKanban size={15} />
                <span className="hh-ellipsis">全部资产与技能</span>
              </span>
              <span className={s.railCount}>{counts.total}</span>
            </button>

            <button
              type="button"
              className={`${s.railItem} ${collection === "skill" && !filterCategory ? s.railItemActive : ""}`}
              onClick={() => {
                setCollection("skill");
                setFilterCategory("");
              }}
            >
              <span className={s.railItemLeft}>
                <Bot size={15} />
                <span className="hh-ellipsis">Agent Skills</span>
              </span>
              <span className={s.railCount}>{counts.skills}</span>
            </button>

            <button
              type="button"
              className={`${s.railItem} ${collection === "workflow_sop" && !filterCategory ? s.railItemActive : ""}`}
              onClick={() => {
                setCollection("workflow_sop");
                setFilterCategory("");
              }}
            >
              <span className={s.railItemLeft}>
                <ListChecks size={15} />
                <span className="hh-ellipsis">流程 SOP</span>
              </span>
              <span className={s.railCount}>{counts.sops}</span>
            </button>

            <button
              type="button"
              className={`${s.railItem} ${s.railItemBgm} ${collection === "bgm" ? s.railItemActive : ""}`}
              onClick={() => {
                setCollection("bgm");
                setFilterCategory("");
              }}
            >
              <span className={s.railItemLeft}>
                <Music2 size={15} style={{ color: "var(--success)" }} />
                <span className="hh-ellipsis">BGM 音乐技能</span>
              </span>
              <span className={s.railCount}>{counts.bgm}</span>
            </button>
          </div>

          {/* 专业分类目录 */}
          <div className={s.railSection}>
            <div className={s.railSectionLabel}>
              <span>制作工艺分类</span>
              {filterCategory && (
                <button
                  type="button"
                  style={{
                    border: "none",
                    background: "none",
                    color: "var(--accent-text)",
                    cursor: "pointer",
                    fontSize: 11,
                  }}
                  onClick={() => setFilterCategory("")}
                >
                  全部
                </button>
              )}
            </div>
            {railCategories.map((cat) => {
              const vis = getCategoryVisual(cat.name, false);
              const active = filterCategory === cat.name;
              return (
                <button
                  key={cat.name}
                  type="button"
                  className={`${s.railItem} ${active ? s.railItemActive : ""}`}
                  onClick={() => {
                    setCollection("all");
                    setFilterCategory((cur) => (cur === cat.name ? "" : cat.name));
                  }}
                >
                  <span className={s.railItemLeft}>
                    <span style={{ color: vis.color, display: "inline-flex" }}>{vis.icon}</span>
                    <span className="hh-ellipsis">{cat.name}</span>
                  </span>
                  <span className={s.railCount}>{cat.count}</span>
                </button>
              );
            })}
          </div>

          {/* 热门标签 */}
          {topTags.length > 0 && (
            <div className={s.railSection}>
              <div className={s.railSectionLabel}>
                <span className="hh-row hh-gap-1">
                  <Hash size={11} />
                  热门标签
                </span>
                {filterTag && (
                  <button
                    type="button"
                    style={{
                      border: "none",
                      background: "none",
                      color: "var(--accent-text)",
                      cursor: "pointer",
                      fontSize: 11,
                    }}
                    onClick={() => setFilterTag("")}
                  >
                    清除
                  </button>
                )}
              </div>
              <div className={s.railTagCloud}>
                {topTags.map((t) => (
                  <Tag
                    key={t}
                    active={filterTag === t}
                    onClick={() => setFilterTag((cur) => (cur === t ? "" : t))}
                  >
                    #{t}
                  </Tag>
                ))}
              </div>
            </div>
          )}

          {/* 底部状态提示 */}
          <div className={s.railFooter}>
            <Badge tone={yingceStatus?.detected ? "success" : "neutral"} dot={Boolean(yingceStatus?.detected)}>
              {yingceStatus?.detected
                ? `影策技能目录已连通 (${yingceStatus.existingPkgCount})`
                : "支持一键导入 9 大 AI 工具"}
            </Badge>
            <span className="hh-xs hh-subtle">
              Antigravity · Codex · Claude · DeepSeek · Cursor · Windsurf
            </span>
          </div>
        </aside>

        {/* 右侧主内容区 */}
        <section className={s.main}>
          <header className={s.topBar}>
            <div className={s.topRow}>
              <div className={s.topHeading}>
                <h2 className={s.topTitle}>{activeScopeTitle}</h2>
                <Badge tone="accent">显示 {items.length} 项</Badge>
                {filterTag && (
                  <Tag active onRemove={() => setFilterTag("")}>
                    #{filterTag}
                  </Tag>
                )}
                {hasFilters && (
                  <Button
                    size="sm"
                    variant="ghost"
                    onClick={() => {
                      setCollection("all");
                      setFilterCategory("");
                      setFilterTag("");
                      setQuery("");
                    }}
                  >
                    重置筛选
                  </Button>
                )}
              </div>

              <div className="hh-row-wrap hh-gap-2">
                <Button size="sm" icon={<FileUp size={14} />} loading={uploadingPkg} onClick={pickPackage}>
                  上传 .zip/.md/.json
                </Button>
                <Button
                  size="sm"
                  variant="primary"
                  icon={<Plus size={14} />}
                  onClick={() => {
                    setEditingSkill(null);
                    setEditorOpen(true);
                  }}
                >
                  发布 Skill / SOP
                </Button>
              </div>
            </div>

            <div className={s.filterRow}>
              <SearchInput
                size="sm"
                value={query}
                onChange={setQuery}
                placeholder="搜索 Skill 名称、用途、提示词、标签或 SOP 步骤…"
                style={{ flex: 1, minWidth: 220 }}
              />
              <Select
                size="sm"
                value={sortBy}
                options={SORT_OPTIONS}
                onChange={(e) => setSortBy(e.target.value)}
                aria-label="排序方式"
              />
              <div className={s.viewSwitch} role="group" aria-label="切换视图">
                <button
                  type="button"
                  className={`${s.viewBtn} ${viewMode === "grid" ? s.viewBtnActive : ""}`}
                  onClick={() => setViewMode("grid")}
                >
                  <LayoutGrid size={13} />
                  卡片视图
                </button>
                <button
                  type="button"
                  className={`${s.viewBtn} ${viewMode === "list" ? s.viewBtnActive : ""}`}
                  onClick={() => setViewMode("list")}
                >
                  <List size={13} />
                  紧凑列表
                </button>
              </div>
              <Button size="sm" variant="ghost" icon={<RefreshCw size={13} />} onClick={() => reload()} disabled={loading}>
                刷新
              </Button>
            </div>

            <div className={s.roomBar}>
              <div className="hh-row-wrap hh-gap-2">
                <span className="hh-xs hh-muted hh-row hh-gap-1">
                  <Waypoints size={13} />
                  影策画布同步目标：
                </span>
                <Select
                  size="sm"
                  value={targetCanvasMode}
                  options={[
                    { value: "native", label: "影策无限画布 (同步 skill-packages)" },
                    { value: "collab", label: "云端多人协作画布 (自动聚焦节点)" },
                  ]}
                  onChange={(e) => setTargetCanvasMode(e.target.value === "collab" ? "collab" : "native")}
                  style={{ minWidth: 210 }}
                  aria-label="选择导入后直达的画布模式"
                />
                {targetCanvasMode === "collab" && (
                  <Select
                    size="sm"
                    value={selectedRoomId}
                    options={roomOptions}
                    onChange={(e) => setSelectedRoomId(e.target.value || "room-main-studio")}
                    style={{ minWidth: 190 }}
                    aria-label="选择目标协作画布房间"
                  />
                )}
              </div>
              <span className="hh-xs hh-subtle">
                所有 Skill 均支持一键写入 Antigravity / Codex / Claude / DeepSeek / Cursor / Windsurf / 影策
              </span>
            </div>
          </header>

          <div className={s.contentScroll}>
            {/* 融合后的 BGM 配乐 Agent Skill 焦点横幅 */}
            {showBgmSpotlight && bgmSkill && (
              <div className={s.bgmSpotlight}>
                <div className={s.bgmSpotlightMain}>
                  <div className={s.bgmSpotlightIcon}>
                    <Music2 size={21} />
                  </div>
                  <div className="hh-col hh-gap-1" style={{ minWidth: 0 }}>
                    <div className="hh-row-wrap hh-gap-2">
                      <strong style={{ fontSize: "var(--fs-14)" }}>{bgmSkill.name}</strong>
                      <Badge tone="success" icon={<Sparkles size={11} />}>
                        原 BGM 推荐库已融合 · 配合 AI Agent 使用
                      </Badge>
                      <Badge tone="accent">官方内置 v{bgmSkill.version || "2.0.0"}</Badge>
                    </div>
                    <p className="hh-xs hh-muted" style={{ margin: 0, lineHeight: 1.55 }}>
                      {bgmSkill.purpose}
                    </p>
                  </div>
                </div>
                <div className="hh-row-wrap hh-gap-2" style={{ flexShrink: 0 }}>
                  <Button size="sm" variant="primary" icon={<Bot size={14} />} onClick={() => setAiInstallSkill(bgmSkill)}>
                    一键导入 AI 工具
                  </Button>
                  <Button size="sm" variant="soft" icon={<Eye size={14} />} onClick={() => setDetailSkill(bgmSkill)}>
                    查看用法与提示词
                  </Button>
                </div>
              </div>
            )}

            {loading && !data ? (
              <Card>
                <LoadingBlock rows={6} label="加载资产与 Skill 技能库…" />
              </Card>
            ) : error ? (
              <ErrorState error={error} onRetry={() => reload()} />
            ) : items.length === 0 ? (
              <Card>
                <EmptyState
                  cat
                  title={hasFilters ? "当前筛选条件下暂无 Skill 或流程规范" : "资产与 Skill 库还是空的"}
                  description="拖拽 .zip / .md / .json 到左侧上传区，或点击右上角「发布 Skill / SOP」即可快速入库"
                  action={
                    hasFilters ? (
                      <Button
                        size="sm"
                        onClick={() => {
                          setCollection("all");
                          setFilterCategory("");
                          setFilterTag("");
                          setQuery("");
                        }}
                      >
                        清空全部筛选
                      </Button>
                    ) : (
                      <Button
                        size="sm"
                        variant="primary"
                        icon={<Plus size={14} />}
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
            ) : viewMode === "grid" ? (
              <div className={s.grid}>
                {items.map((item) => {
                  const isSop = item.kind === "workflow_sop";
                  const isBgm = isBgmSkillItem(item);
                  const vis = getCategoryVisual(item.category || "通用工具", isBgm);
                  const nodeCount = Array.isArray(item.canvasNodes) ? item.canvasNodes.length : 0;
                  const stepCount = Array.isArray(item.sopSteps) ? item.sopSteps.length : 0;
                  const tags = (item.tags || []).slice(0, 4);

                  return (
                    <article
                      key={item.id}
                      className={`${s.gridCard} ${isBgm ? s.gridCardBgm : ""}`}
                    >
                      <div className={s.cardAccentStrip} style={{ background: vis.color }} />

                      <div className={s.cardTopRow}>
                        <div className="hh-row hh-gap-2" style={{ minWidth: 0, alignItems: "flex-start", flex: 1 }}>
                          <div
                            className={s.cardIconBox}
                            style={{ color: vis.color }}
                          >
                            {vis.icon}
                          </div>
                          <div className={s.cardTitleWrap}>
                            <button
                              type="button"
                              className={s.cardTitle}
                              onClick={() => setDetailSkill(item)}
                            >
                              {item.name}
                            </button>
                            <span className="hh-xs hh-subtle">
                              v{item.version || "1.0.0"} · {item.authorName || "团队"}
                            </span>
                          </div>
                        </div>
                        <Badge tone={isSop ? "info" : "accent"}>
                          {isSop ? "SOP" : "Skill"}
                        </Badge>
                      </div>

                      <div className="hh-row-wrap hh-gap-1">
                        <Badge tone="neutral">{item.category || "通用工具"}</Badge>
                        {isBgm && (
                          <Badge tone="success" icon={<Music2 size={10} />}>
                            原 BGM 推荐库已融合 · 配合 AI Agent 使用
                          </Badge>
                        )}
                        {item.builtIn && !isBgm && <Badge tone="success">官方内置</Badge>}
                        {item.visibility === "paid_cloud_only" && (
                          <Badge tone="warning" icon={<Lock size={10} />}>
                            云端核心
                          </Badge>
                        )}
                      </div>

                      <p className={s.cardPurpose}>{item.purpose || "暂无用途简介"}</p>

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

                      <div className={s.metaStats}>
                        <span className={s.metaItem}>
                          <Layers size={12} />
                          {nodeCount > 0 ? `${nodeCount} 节点` : "自动模板"}
                        </span>
                        <span className={s.metaItem}>
                          <ListChecks size={12} />
                          {stepCount} 步
                        </span>
                        <span className={s.metaItem}>
                          <Flame size={12} />
                          导入 {item.importsCount || 0}
                        </span>
                        <span className={s.metaItem}>
                          <Download size={12} />
                          {item.downloads || 0}
                        </span>
                      </div>

                      <div className={s.cardFooter}>
                        <div className={s.primaryActionRow}>
                          <Button
                            size="sm"
                            variant="primary"
                            block
                            icon={<Bot size={13} />}
                            onClick={() => setAiInstallSkill(item)}
                          >
                            一键导入 AI 工具
                          </Button>
                          <Button
                            size="sm"
                            variant="soft"
                            block
                            icon={<Zap size={13} />}
                            loading={importingId === item.id}
                            onClick={() => handleImportCanvas(item)}
                          >
                            入影策画布
                          </Button>
                        </div>

                        <div className={s.secondaryActionRow}>
                          <div className="hh-row hh-gap-1">
                            <Button size="sm" variant="ghost" onClick={() => handleDownload(item, "zip")} title="打包下载 ZIP">
                              .zip
                            </Button>
                            <Button size="sm" variant="ghost" onClick={() => handleDownload(item, "md")} title="下载 Markdown">
                              .md
                            </Button>
                            <Button size="sm" variant="ghost" onClick={() => handleDownload(item, "json")} title="下载 JSON">
                              .json
                            </Button>
                          </div>
                          <div className="hh-row hh-gap-1">
                            <Button
                              size="sm"
                              variant="ghost"
                              icon={<ThumbsUp size={12} />}
                              loading={likingId === item.id}
                              onClick={() => handleLike(item)}
                            >
                              {item.likes || 0}
                            </Button>
                            <Button
                              size="sm"
                              variant="ghost"
                              icon={isSop ? <BookOpen size={12} /> : <Eye size={12} />}
                              onClick={() => setDetailSkill(item)}
                            >
                              详情
                            </Button>
                          </div>
                        </div>
                      </div>
                    </article>
                  );
                })}
              </div>
            ) : (
              /* 紧凑列表视图 */
              <div className={s.list}>
                {items.map((item) => {
                  const isSop = item.kind === "workflow_sop";
                  const isBgm = isBgmSkillItem(item);
                  const stepCount = Array.isArray(item.sopSteps) ? item.sopSteps.length : 0;

                  return (
                    <article
                      key={item.id}
                      className={`${s.listRow} ${isBgm ? s.listRowBgm : ""}`}
                    >
                      <div className={s.listMain}>
                        <div className="hh-row-wrap hh-gap-2">
                          <button
                            type="button"
                            className={s.cardTitle}
                            onClick={() => setDetailSkill(item)}
                          >
                            {item.name}
                          </button>
                          <Badge tone={isSop ? "info" : "accent"}>{isSop ? "流程 SOP" : "Agent Skill"}</Badge>
                          <Badge tone="neutral">{item.category || "通用工具"}</Badge>
                          {isBgm && (
                            <Badge tone="success" icon={<Music2 size={10} />}>
                              原 BGM 推荐库已融合 · 配合 AI Agent 使用
                            </Badge>
                          )}
                          <span className="hh-xs hh-subtle">
                            v{item.version || "1.0.0"} · {stepCount} 步 · 导入 {item.importsCount || 0}
                          </span>
                        </div>
                        <div className="hh-xs hh-muted hh-ellipsis" title={item.purpose}>
                          {item.purpose || "暂无用途简介"}
                        </div>
                      </div>

                      <div className={s.listActions}>
                        <Button
                          size="sm"
                          variant="primary"
                          icon={<Bot size={13} />}
                          onClick={() => setAiInstallSkill(item)}
                        >
                          一键导入 AI 工具
                        </Button>
                        <Button
                          size="sm"
                          variant="soft"
                          icon={<Zap size={13} />}
                          loading={importingId === item.id}
                          onClick={() => handleImportCanvas(item)}
                        >
                          入画布
                        </Button>
                        <Button size="sm" variant="ghost" onClick={() => handleDownload(item, "zip")}>
                          .zip
                        </Button>
                        <Button
                          size="sm"
                          variant="ghost"
                          icon={<ThumbsUp size={12} />}
                          loading={likingId === item.id}
                          onClick={() => handleLike(item)}
                        >
                          {item.likes || 0}
                        </Button>
                        <Button
                          size="sm"
                          variant="ghost"
                          icon={<Eye size={12} />}
                          onClick={() => setDetailSkill(item)}
                        >
                          详情
                        </Button>
                      </div>
                    </article>
                  );
                })}
              </div>
            )}
          </div>
        </section>

        {/* 全区域拖拽上传提示层 */}
        {dragActive && (
          <div className={s.dragOverlay}>
            <div className={s.dragOverlayBox}>
              <UploadCloud size={34} />
              <strong>松开鼠标立即上传技能包 / SOP</strong>
              <span className="hh-xs hh-muted">支持 .zip / .md / .json（自动解析节点与提示词）</span>
            </div>
          </div>
        )}
      </div>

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
        onOpenAIInstall={(sk) => setAiInstallSkill(sk)}
        onDownload={handleDownload}
        onEdit={(sk) => {
          setDetailSkill(null);
          setEditingSkill(sk);
          setEditorOpen(true);
        }}
        onDelete={handleDelete}
      />

      <AIToolInstallDialog
        skill={aiInstallSkill}
        onClose={() => setAiInstallSkill(null)}
        onInstalled={() => reload({ silent: true })}
      />
    </Page>
  );
}
