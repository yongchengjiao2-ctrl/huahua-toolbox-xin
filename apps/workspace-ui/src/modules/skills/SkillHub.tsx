import { useCallback, useEffect, useMemo, useRef, useState, type DragEvent } from "react";
import {
  AudioLines,
  BookOpen,
  Bot,
  CheckCircle2,
  Clapperboard,
  Download,
  Eye,
  Film,
  Flame,
  FolderKanban,
  FolderOpen,
  Globe2,
  HardDrive,
  Hash,
  Image as ImageIcon,
  Layers,
  LayoutGrid,
  List,
  ListChecks,
  Lock,
  Maximize2,
  Mic,
  Music2,
  Palette,
  Pause,
  Play,
  Plus,
  RefreshCw,
  Scissors,
  Share2,
  Sparkles,
  Swords,
  ThumbsUp,
  UploadCloud,
  UserCheck,
  Users,
  Volume2,
  Waypoints,
  Puzzle,
  X,
  Zap,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, downloadFile, errMsg } from "@/core/api";
import { authMediaUrl, effectiveUserId, isAdmin } from "@/core/conn";
import { isInDesktopShell, openInExplorer } from "@/core/desktop";
import { useAsync, useDebounced } from "@/core/hooks";
import { navigate } from "@/core/router";
import {
  Badge,
  Button,
  Card,
  Dialog,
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
import { MediaAssetDetailSheet } from "./MediaAssetDetailSheet";
import { MediaAssetPublishDialog } from "./MediaAssetPublishDialog";
import { SkillDetailSheet } from "./SkillDetailSheet";
import { SkillEditorDialog } from "./SkillEditorDialog";
import {
  DEFAULT_IMAGE_CATEGORIES,
  DEFAULT_VOICE_CATEGORIES,
  formatBytesShort,
  formatDurationShort,
  defaultAssetCategory,
  assetKindLabel,
  videoPosterSrc,
  visibilityLabel,
  type AssetCanvasImportResult,
  type AssetLocalSaveResult,
  type AssetScopeFilter,
  type AssetVisibility,
  type LocalVaultInfo,
  type MediaAsset,
  type MediaAssetKind,
} from "./mediaTypes";
import {
  DEFAULT_SKILL_CATEGORIES,
  type CanvasImportResult,
  type CollabRoomSummary,
  type SkillCategorySummary,
  type SkillItem,
  type SkillViewMode,
  type YingceSyncStatus,
} from "./types";
import { CuratedCreativeVault, type VaultTabId } from "./CuratedCreativeVault";
import s from "./SkillHub.module.css";

type RailCollection = "all" | "curated_vault" | "image" | "voice" | "video" | "skill" | "workflow_sop" | "bgm";

type UnifiedFeedEntry =
  | { entryType: "asset"; id: string; sortTime: number; likes: number; downloads: number; imports: number; asset: MediaAsset }
  | { entryType: "skill"; id: string; sortTime: number; likes: number; downloads: number; imports: number; skill: SkillItem };

const SORT_OPTIONS = [
  { value: "newest", label: "最新发布" },
  { value: "popular", label: "综合热度" },
  { value: "imports", label: "入画布次数最多" },
  { value: "downloads", label: "下载最多" },
  { value: "likes", label: "点赞最多" },
];

const WAVE_BAR_HEIGHTS = [34, 62, 48, 86, 54, 94, 72, 44, 82, 66, 90, 52, 76, 40, 64, 46];

const CATEGORY_VISUALS: Record<string, { color: string; icon: React.ReactNode }> = {
  // 资产图分类
  角色设定: { color: "#2d8cf0", icon: <UserCheck size={14} /> },
  场景原画: { color: "#0ea5e9", icon: <ImageIcon size={14} /> },
  道具武器: { color: "#f59e0b", icon: <Swords size={14} /> },
  分镜参考: { color: "#6366f1", icon: <Film size={14} /> },
  画风质感: { color: "#ec4899", icon: <Palette size={14} /> },
  // 声音分类
  角色配音: { color: "#a855f7", icon: <Mic size={14} /> },
  旁白解说: { color: "#8b5cf6", icon: <AudioLines size={14} /> },
  情绪样本: { color: "#f97316", icon: <Volume2 size={14} /> },
  克隆参考干声: { color: "#14b8a6", icon: <Music2 size={14} /> },
  专属音效: { color: "#eab308", icon: <Sparkles size={14} /> },
  // 视频分类（HC-08：画布存回的视频默认「视频片段」）
  视频片段: { color: "#f97316", icon: <Film size={14} /> },
  // Skill / SOP 分类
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

function isImageFile(f: File): boolean {
  return /\.(png|jpe?g|webp|gif|bmp|svg|avif)$/i.test(f.name) || f.type.startsWith("image/");
}

function isAudioFile(f: File): boolean {
  return /\.(wav|mp3|m4a|flac|ogg|aac|webm|opus)$/i.test(f.name) || f.type.startsWith("audio/");
}

function isSkillFile(f: File): boolean {
  return /\.(zip|skill|md|markdown|json)$/i.test(f.name);
}


/** 分类简介：仅描述真实可用的导入方式 */

export default function SkillHub({ tool }: ToolPageProps) {
  const [collection, setCollection] = useState<RailCollection>("all");
  const [vaultTab, setVaultTab] = useState<VaultTabId>("benchmark");
  const [scopeFilter, setScopeFilter] = useState<AssetScopeFilter>("all");
  const [filterCategory, setFilterCategory] = useState("");
  const [filterTag, setFilterTag] = useState("");
  const [sortBy, setSortBy] = useState("newest");
  const [query, setQuery] = useState("");
  const debouncedQuery = useDebounced(query, 240);
  const [viewMode, setViewMode] = useState<SkillViewMode>("grid");

  const [selectedRoomId, setSelectedRoomId] = useState("room-main-studio");
  const [targetCanvasMode, setTargetCanvasMode] = useState<"native" | "collab">("collab");

  // Skill dialogs
  const [editorOpen, setEditorOpen] = useState(false);
  const [editingSkill, setEditingSkill] = useState<SkillItem | null>(null);
  const [detailSkill, setDetailSkill] = useState<SkillItem | null>(null);
  const [aiInstallSkill, setAiInstallSkill] = useState<SkillItem | null>(null);
  const [pendingSkillPkgs, setPendingSkillPkgs] = useState<File[]>([]);

  // Media Asset (Image / Voice) dialogs & lightbox
  const [mediaDialogOpen, setMediaDialogOpen] = useState(false);
  const [mediaDialogKind, setMediaDialogKind] = useState<MediaAssetKind>("image");
  const [editingAsset, setEditingAsset] = useState<MediaAsset | null>(null);
  const [droppedMediaFiles, setDroppedMediaFiles] = useState<File[]>([]);
  const [detailAsset, setDetailAsset] = useState<MediaAsset | null>(null);
  const [lightboxAsset, setLightboxAsset] = useState<MediaAsset | null>(null);

  // Action busy states
  const [uploadingPkg, setUploadingPkg] = useState(false);
  const [dragActive, setDragActive] = useState(false);
  const [importingId, setImportingId] = useState("");
  const [savingLocalId, setSavingLocalId] = useState("");
  const [changingVisId, setChangingVisId] = useState("");
  const [likingId, setLikingId] = useState("");

  // Singleton inline audio playback state for voice cards
  const audioRef = useRef<HTMLAudioElement | null>(null);
  const [playingAssetId, setPlayingAssetId] = useState("");
  const [audioProgress, setAudioProgress] = useState(0);

  useEffect(() => {
    return () => {
      if (audioRef.current) {
        audioRef.current.pause();
        audioRef.current = null;
      }
    };
  }, []);

  const togglePlayVoice = useCallback(
    (asset: MediaAsset) => {
      if (playingAssetId === asset.id && audioRef.current) {
        audioRef.current.pause();
        setPlayingAssetId("");
        return;
      }
      if (audioRef.current) {
        audioRef.current.pause();
        audioRef.current = null;
      }
      const url = authMediaUrl(asset.mediaUrl);
      if (!url) {
        toast.warning("该声音资产暂无可试听音频");
        return;
      }
      const el = new Audio(url);
      audioRef.current = el;
      setPlayingAssetId(asset.id);
      setAudioProgress(0);
      el.ontimeupdate = () => {
        if (el.duration > 0) {
          setAudioProgress(Math.min(100, (el.currentTime / el.duration) * 100));
        }
      };
      el.onended = () => {
        setPlayingAssetId("");
        setAudioProgress(0);
      };
      el.onerror = () => {
        setPlayingAssetId("");
        setAudioProgress(0);
        toast.error("音频播放失败，请检查文件格式或网络连接");
      };
      void el.play().catch((err) => {
        setPlayingAssetId("");
        toast.error("无法播放音频：" + errMsg(err));
      });
    },
    [playingAssetId]
  );

  const { data, error, loading, reload } = useAsync(async () => {
    const [allSkillRes, allAssetRes, catRes, roomRes, yingceRes] = await Promise.all([
      api<{ items?: SkillItem[] }>("/api/v1/skills").catch(() => null),
      api<{ items?: MediaAsset[]; localVault?: LocalVaultInfo }>("/api/v1/assets").catch(() => null),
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

    if (!allSkillRes && !allAssetRes) {
      throw new Error("无法加载资产与 Skill 列表，请检查引擎连接后重试");
    }

    const safeAllSkills = Array.isArray(allSkillRes?.items) ? allSkillRes.items : [];
    const safeAllAssets = Array.isArray(allAssetRes?.items) ? allAssetRes.items : [];

    return {
      allSkills: safeAllSkills,
      allAssets: safeAllAssets,
      localVault: allAssetRes?.localVault,
      skillCategories: Array.isArray(catRes.categories) ? catRes.categories : [],
      rooms: Array.isArray(roomRes.rooms) ? roomRes.rooms : [],
      yingce: yingceRes.yingce,
    };
  }, []);

  // 画布「存到花花素材库」后自动刷新：画布通过 BroadcastChannel（内嵌与独立大窗都能收到）和 postMessage（内嵌时发给宿主窗口）
  // 广播 huahua:assets-changed；另在页面重新可见时补一次刷新，作为收不到消息时的兜底。
  useHuahuaAssetsChanged(reload);

  const allSkills = data?.allSkills || [];
  const allAssets = data?.allAssets || [];
  const localVault = data?.localVault;
  const rooms = data?.rooms || [];
  const yingceStatus = data?.yingce;
  const inShell = isInDesktopShell();

  const normalizedQuery = debouncedQuery.trim().toLowerCase();

  // Instant 0ms client-side filtering for Skills / SOPs / BGM Skills
  const visibleSkills = useMemo(() => {
    if (collection === "image" || collection === "voice" || collection === "video") return [];
    return allSkills.filter((sk) => {
      if (collection === "skill" && sk.kind === "workflow_sop") return false;
      if (collection === "workflow_sop" && sk.kind !== "workflow_sop") return false;
      if (collection === "bgm" && !isBgmSkillItem(sk)) return false;
      if (scopeFilter === "shared" && sk.visibility === "local") return false;
      if (scopeFilter === "local" && sk.visibility !== "local") return false;
      if (filterCategory && (sk.category || "通用工具") !== filterCategory) return false;
      if (filterTag && !(sk.tags || []).some((t) => t.toLowerCase() === filterTag.toLowerCase())) return false;
      if (normalizedQuery) {
        const hay = [
          sk.name,
          sk.purpose,
          sk.usageGuide,
          sk.category,
          sk.authorName,
          ...(sk.tags || []),
        ]
          .filter(Boolean)
          .join(" ")
          .toLowerCase();
        if (!hay.includes(normalizedQuery)) return false;
      }
      return true;
    });
  }, [allSkills, collection, scopeFilter, filterCategory, filterTag, normalizedQuery]);

  // Instant 0ms client-side filtering for Image & Voice Media Assets
  const visibleAssets = useMemo(() => {
    if (collection === "curated_vault" || collection === "skill" || collection === "workflow_sop" || collection === "bgm") {
      return [];
    }
    return allAssets.filter((a) => {
      if (collection === "image" && a.kind !== "image") return false;
      if (collection === "voice" && a.kind !== "voice") return false;
      if (collection === "video" && a.kind !== "video") return false;
      if (scopeFilter === "shared" && a.visibility === "local") return false;
      if (scopeFilter === "local" && a.visibility !== "local" && !a.localSaved) return false;
      if (filterCategory && (a.category || defaultAssetCategory(a.kind)) !== filterCategory) {
        return false;
      }
      if (filterTag && !(a.tags || []).some((t) => t.toLowerCase() === filterTag.toLowerCase())) return false;
      if (normalizedQuery) {
        const hay = [
          a.name,
          a.description,
          a.category,
          a.prompt,
          a.recommendedModel,
          a.authorName,
          a.voiceMeta?.gender,
          a.voiceMeta?.style,
          a.voiceMeta?.emotion,
          a.voiceMeta?.language,
          a.voiceMeta?.sampleText,
          ...(a.tags || []),
        ]
          .filter(Boolean)
          .join(" ")
          .toLowerCase();
        if (!hay.includes(normalizedQuery)) return false;
      }
      return true;
    });
  }, [allAssets, collection, scopeFilter, filterCategory, filterTag, normalizedQuery]);

  // Unified sorted feed combining Image Assets, Voice Assets, and Skills/SOPs
  const feedEntries = useMemo<UnifiedFeedEntry[]>(() => {
    const entries: UnifiedFeedEntry[] = [];
    for (const a of visibleAssets) {
      entries.push({
        entryType: "asset",
        id: a.id,
        sortTime: Date.parse(a.updatedAt || a.createdAt || "") || 0,
        likes: a.likes || 0,
        downloads: a.downloads || 0,
        imports: a.importsCount || 0,
        asset: a,
      });
    }
    for (const sk of visibleSkills) {
      entries.push({
        entryType: "skill",
        id: sk.id,
        sortTime: Date.parse(sk.updatedAt || sk.createdAt || "") || 0,
        likes: sk.likes || 0,
        downloads: sk.downloads || 0,
        imports: sk.importsCount || 0,
        skill: sk,
      });
    }

    entries.sort((a, b) => {
      if (sortBy === "popular") {
        const sa = a.imports * 3 + a.downloads * 2 + a.likes * 5;
        const sb = b.imports * 3 + b.downloads * 2 + b.likes * 5;
        if (sa !== sb) return sb - sa;
      } else if (sortBy === "imports") {
        if (a.imports !== b.imports) return b.imports - a.imports;
      } else if (sortBy === "downloads") {
        if (a.downloads !== b.downloads) return b.downloads - a.downloads;
      } else if (sortBy === "likes") {
        if (a.likes !== b.likes) return b.likes - a.likes;
      } else {
        // Default newest: surface newly uploaded & curated media assets right alongside skills cleanly
        if (a.sortTime !== b.sortTime) return b.sortTime - a.sortTime;
      }
      return a.id.localeCompare(b.id);
    });
    return entries;
  }, [visibleAssets, visibleSkills, sortBy]);

  const bgmSkill = useMemo(
    () => allSkills.find((x) => x.id === "builtin_skill_bgm_recommender") || allSkills.find(isBgmSkillItem) || null,
    [allSkills]
  );

  const counts = useMemo(() => {
    const images = allAssets.filter((x) => x.kind === "image").length;
    const voices = allAssets.filter((x) => x.kind === "voice").length;
    const videos = allAssets.filter((x) => x.kind === "video").length;
    const skills = allSkills.filter((x) => x.kind !== "workflow_sop").length;
    const sops = allSkills.filter((x) => x.kind === "workflow_sop").length;
    const bgm = allSkills.filter(isBgmSkillItem).length;
    const localCount =
      allAssets.filter((x) => x.visibility === "local" || x.localSaved).length +
      allSkills.filter((x) => x.visibility === "local").length;
    const byCat = new Map<string, number>();
    for (const it of allAssets) {
      const c = it.category || defaultAssetCategory(it.kind);
      byCat.set(c, (byCat.get(c) || 0) + 1);
    }
    for (const it of allSkills) {
      const c = it.category || "通用工具";
      byCat.set(c, (byCat.get(c) || 0) + 1);
    }
    return {
      total: allAssets.length + allSkills.length,
      images,
      voices,
      videos,
      skills,
      sops,
      bgm,
      localCount,
      byCat,
    };
  }, [allAssets, allSkills]);

  // Context-sensitive categories in left rail
  const railCategories = useMemo(() => {
    let baseList: string[];
    if (collection === "image") {
      baseList = [...DEFAULT_IMAGE_CATEGORIES];
      allAssets.filter((a) => a.kind === "image").forEach((a) => {
        if (a.category && !baseList.includes(a.category)) baseList.push(a.category);
      });
    } else if (collection === "voice") {
      baseList = [...DEFAULT_VOICE_CATEGORIES];
      allAssets.filter((a) => a.kind === "voice").forEach((a) => {
        if (a.category && !baseList.includes(a.category)) baseList.push(a.category);
      });
    } else if (collection === "video") {
      baseList = ["视频片段"];
      allAssets.filter((a) => a.kind === "video").forEach((a) => {
        if (a.category && !baseList.includes(a.category)) baseList.push(a.category);
      });
    } else if (collection === "skill" || collection === "workflow_sop" || collection === "bgm") {
      baseList = [...DEFAULT_SKILL_CATEGORIES];
      allSkills.forEach((sk) => {
        if (sk.category && !baseList.includes(sk.category)) baseList.push(sk.category);
      });
    } else {
      baseList = [...DEFAULT_IMAGE_CATEGORIES, ...DEFAULT_VOICE_CATEGORIES, ...DEFAULT_SKILL_CATEGORIES];
      allAssets.forEach((a) => {
        if (a.category && !baseList.includes(a.category)) baseList.push(a.category);
      });
      allSkills.forEach((sk) => {
        if (sk.category && !baseList.includes(sk.category)) baseList.push(sk.category);
      });
    }
    return baseList.map((name) => ({
      name,
      count: counts.byCat.get(name) || 0,
    }));
  }, [collection, allAssets, allSkills, counts.byCat]);

  // 6.9.6：分类只显示有内容的（当前选中的始终保留），按数量排序，默认最多 6 个，其余折叠
  const [showAllCats, setShowAllCats] = useState(false);
  const nonEmptyRailCategories = useMemo(
    () =>
      railCategories
        .filter((c) => c.count > 0 || c.name === filterCategory)
        .sort((a, b) => b.count - a.count),
    [railCategories, filterCategory]
  );
  const visibleRailCategories = showAllCats ? nonEmptyRailCategories : nonEmptyRailCategories.slice(0, 6);

  const topTags = useMemo(() => {
    const freq = new Map<string, number>();
    const addTags = (tags?: string[]) => {
      for (const t of tags || []) {
        const clean = String(t || "").trim();
        if (!clean) continue;
        freq.set(clean, (freq.get(clean) || 0) + 1);
      }
    };
    if (collection === "all" || collection === "image" || collection === "voice" || collection === "video") {
      allAssets
        .filter((a) => collection === "all" || a.kind === collection)
        .forEach((a) => addTags(a.tags));
    }
    if (collection === "all" || collection === "skill" || collection === "workflow_sop" || collection === "bgm") {
      allSkills.forEach((sk) => addTags(sk.tags));
    }
    return Array.from(freq.entries())
      .sort((a, b) => b[1] - a[1])
      .slice(0, 14)
      .map(([tag]) => tag);
  }, [allAssets, allSkills, collection]);

  useEffect(() => {
    if (rooms.length > 0 && !rooms.some((r) => r.id === selectedRoomId)) {
      setSelectedRoomId(rooms[0].id);
    }
  }, [rooms, selectedRoomId]);

  useEffect(() => {
    if (!detailSkill) return;
    const fresh = allSkills.find((x) => x.id === detailSkill.id);
    if (fresh) setDetailSkill(fresh);
  }, [allSkills, detailSkill?.id]);

  useEffect(() => {
    if (!detailAsset) return;
    const fresh = allAssets.find((x) => x.id === detailAsset.id);
    if (fresh) setDetailAsset(fresh);
  }, [allAssets, detailAsset?.id]);

  const executeUploadSkillPackages = useCallback(
    async (chosenVis: "public" | "local" | "team") => {
      if (!pendingSkillPkgs.length) return;
      setUploadingPkg(true);
      try {
        const uploadedNames: string[] = [];
        for (const f of pendingSkillPkgs) {
          const fd = new FormData();
          fd.append("file", f);
          fd.append("visibility", chosenVis);
          const res = await api<{ skill?: SkillItem }>(
            `/api/v1/skills/upload-package?visibility=${encodeURIComponent(chosenVis)}`,
            {
              method: "POST",
              body: fd,
            }
          );
          uploadedNames.push(res?.skill?.name || f.name);
        }
        const visTip =
          chosenVis === "local"
            ? "（仅自己私密保存）"
            : chosenVis === "team"
              ? "（仅团队共享）"
              : "（已共享给所有人）";
        toast.success(`已上传技能包「${uploadedNames.join("、")}」${visTip}`);
        setPendingSkillPkgs([]);
        reload();
      } catch (e) {
        toast.error("上传失败：" + errMsg(e));
      } finally {
        setUploadingPkg(false);
      }
    },
    [pendingSkillPkgs, reload]
  );

  // Universal file drop / picker: automatically dispatches images -> 资产图弹窗, audio -> 声音弹窗, zip/skill/md/json -> 询问是否共享后入库
  const handleUniversalFiles = useCallback(async (files: File[]) => {
    if (!files.length) return;
    const imgs = files.filter(isImageFile);
    const audios = files.filter(isAudioFile);
    const pkgs = files.filter(isSkillFile);

    if (imgs.length > 0) {
      setEditingAsset(null);
      setMediaDialogKind("image");
      setDroppedMediaFiles(imgs);
      setMediaDialogOpen(true);
      return;
    }
    if (audios.length > 0) {
      setEditingAsset(null);
      setMediaDialogKind("voice");
      setDroppedMediaFiles(audios.slice(0, 1));
      setMediaDialogOpen(true);
      return;
    }
    if (pkgs.length > 0) {
      setPendingSkillPkgs(pkgs);
      return;
    }
    toast.warning("支持上传图片 (PNG/JPG/WEBP/GIF)、声音 (WAV/MP3/M4A/FLAC/OGG) 或技能包 (.zip/.skill/.md/.json)");
  }, []);

  const [pickUniversal, universalInput] = useFilePicker(handleUniversalFiles, {
    accept: ".png,.jpg,.jpeg,.webp,.gif,.svg,.wav,.mp3,.m4a,.flac,.ogg,.aac,.zip,.skill,.md,.markdown,.json",
    multiple: true,
  });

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
      void handleUniversalFiles(dropped);
    }
  };

  // ==================== Skill Actions ====================
  const handleImportSkillCanvas = useCallback(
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
        const syncNote = imp.syncedToYingce ? "，并已同步至花花画布本地目录" : "";
        toast.success(`已导入「${item.name}」（${nCnt} 节点 / ${eCnt} 连线${syncNote}），正在前往画布…`);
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

  const handleDownloadSkill = useCallback(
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

  const handleLikeSkill = useCallback(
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

  const handleDeleteSkill = useCallback(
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

  // ==================== Media Asset (Image / Voice) Actions ====================
  const handleImportAssetCanvas = useCallback(
    async (asset: MediaAsset, nodeKind?: string) => {
      const targetRoomId = selectedRoomId || "room-main-studio";
      setImportingId(asset.id);
      try {
        const res = await api<{ import?: AssetCanvasImportResult }>("/api/v1/assets/import-canvas", {
          method: "POST",
          body: {
            assetId: asset.id,
            targetRoomId,
            canvasNodeKind: nodeKind || asset.canvasNodeKind,
            anchorX: 180,
            anchorY: 160,
            syncYingce: true,
          },
        });
        const imp = res?.import;
        const nCnt = imp?.nodes?.length || 1;
        const eCnt = imp?.edges?.length || 0;
        const syncNote = imp?.syncedToYingce ? "，并已同步原文件至花花画布本地资产目录" : "";
        toast.success(
          `已将${asset.kind === "voice" ? "声音" : "资产图"}「${asset.name}」连入画布（${nCnt} 节点${syncNote}）`
        );
        setDetailAsset(null);
        reload({ silent: true });
        navigate("yingce-collab-canvas", {
          sub: {
            mode: targetCanvasMode,
            roomId: targetRoomId,
            importedSkillId: asset.id,
            importedSkillName: `${asset.kind === "voice" ? "🎙 声音" : "🖼 资产图"} · ${asset.name}`,
            importedNodes: String(nCnt),
            importedEdges: String(eCnt),
            syncedPath: String(imp?.yingceAssetPath || ""),
            importNonce: String(Date.now()),
          },
        });
      } catch (e) {
        toast.error("连入画布失败：" + errMsg(e));
      } finally {
        setImportingId("");
      }
    },
    [selectedRoomId, targetCanvasMode, reload]
  );

  const handleSaveAssetLocal = useCallback(
    async (asset: MediaAsset) => {
      setSavingLocalId(asset.id);
      try {
        const res = await api<{ saved?: AssetLocalSaveResult }>("/api/v1/assets/save-local", {
          method: "POST",
          body: { assetId: asset.id },
        });
        const folder = res?.saved?.folderPath || "";
        toast.success(`已留存本地资产库${folder ? `：${folder}` : ""}`);
        reload({ silent: true });
      } catch (e) {
        toast.error("留存本地失败：" + errMsg(e));
      } finally {
        setSavingLocalId("");
      }
    },
    [reload]
  );

  const handleChangeAssetVisibility = useCallback(
    async (asset: MediaAsset, nextVis: AssetVisibility) => {
      setChangingVisId(asset.id);
      try {
        await api("/api/v1/assets/visibility", {
          method: "POST",
          body: { assetId: asset.id, visibility: nextVis },
        });
        toast.success(`「${asset.name}」已切换为：${visibilityLabel(nextVis)}`);
        reload({ silent: true });
      } catch (e) {
        toast.error("切换共享状态失败：" + errMsg(e));
      } finally {
        setChangingVisId("");
      }
    },
    [reload]
  );

  const handleDownloadAsset = useCallback(
    async (asset: MediaAsset, fileId?: string) => {
      try {
        const fallback =
          !fileId && asset.files.length > 1
            ? `${asset.slug || asset.id}.zip`
            : asset.files.find((f) => f.id === fileId)?.filename || asset.files[0]?.filename || asset.name;
        const url = `/api/v1/assets/download?id=${encodeURIComponent(asset.id)}${
          fileId ? `&fileId=${encodeURIComponent(fileId)}` : ""
        }`;
        await downloadFile(url, fallback);
        toast.success(`已开始下载「${asset.name}」`);
        reload({ silent: true });
      } catch (e) {
        toast.error("下载失败：" + errMsg(e));
      }
    },
    [reload]
  );

  const handleLikeAsset = useCallback(
    async (asset: MediaAsset) => {
      setLikingId(asset.id);
      try {
        await api("/api/v1/assets/like", {
          method: "POST",
          body: { assetId: asset.id },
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

  const handleDeleteAsset = useCallback(
    async (asset: MediaAsset) => {
      const ok = await confirm({
        title: `删除「${asset.name}」？`,
        message: "删除后原媒体文件将从资产库移除，确认继续吗？",
        confirmText: "确认删除",
        danger: true,
      });
      if (!ok) return;
      try {
        await api(`/api/v1/assets/${encodeURIComponent(asset.id)}`, { method: "DELETE" });
        toast.success(`已删除「${asset.name}」`);
        setDetailAsset(null);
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

  const hasFilters = Boolean(collection !== "all" || scopeFilter !== "all" || filterCategory || filterTag || query.trim());

  const activeScopeTitle = useMemo(() => {
    if (filterCategory) return filterCategory;
    if (collection === "curated_vault") return "精选拉片 · 333动画提示词 · 四路 Skills 实测";
    if (collection === "image") return "资产图共享库";
    if (collection === "voice") return "声音共享库";
    if (collection === "video") return "视频素材";
    if (collection === "skill") return "Agent Skills";
    if (collection === "workflow_sop") return "流程规范 SOP";
    if (collection === "bgm") return "BGM 音乐配乐技能";
    return "全部资产与技能";
  }, [collection, filterCategory]);

  const showBgmSpotlight =
    Boolean(bgmSkill) &&
    !debouncedQuery.trim() &&
    !filterTag &&
    scopeFilter !== "local" &&
    (collection === "skill" || collection === "bgm") &&
    (!filterCategory || filterCategory === bgmSkill?.category);

  const openPublishMedia = (kind: MediaAssetKind) => {
    setEditingAsset(null);
    setDroppedMediaFiles([]);
    setMediaDialogKind(kind);
    setMediaDialogOpen(true);
  };

  return (
    <Page width="flush">
      {universalInput}

      <div
        className={s.layout}
        onDragOver={handleDragOver}
        onDragLeave={handleDragLeave}
        onDrop={handleDrop}
      >
        {/* 左侧统一资产集合 / 共享私存视角 / 分类 / 标签导航栏 */}
        <aside className={s.rail}>
          <div className={s.railBrand}>
            <span className={s.railTitle}>
              <tool.Icon size={17} style={{ color: "var(--accent-text)" }} />
              资产与 Skill 库
            </span>
            <Badge tone="accent">{counts.total}</Badge>
          </div>

          {/* 统一拖拽上传区：图片 / 声音 / Skill 自动分流 */}
          <button
            type="button"
            className={`${s.dropZone} ${dragActive ? s.dropZoneActive : ""}`}
            onClick={pickUniversal}
            disabled={uploadingPkg}
          >
            <UploadCloud size={20} />
            <span className={s.dropZoneTitle}>
              {uploadingPkg ? "正在解析入库…" : "拖拽或点击上传资产"}
            </span>
            <span className={s.dropZoneSub}>图片 · 声音音频 · .zip/.skill/.md/.json</span>
          </button>

          {/* 共享库 / 本地私库 一键切换 */}
          <div className={s.railScopeBar} role="tablist" aria-label="共享与本地私存筛选">
            {(
              [
                { id: "all", label: "全部" },
                { id: "shared", label: "共享库" },
                { id: "local", label: `本地(${counts.localCount})` },
              ] as Array<{ id: AssetScopeFilter; label: string }>
            ).map((sc) => (
              <button
                key={sc.id}
                type="button"
                role="tab"
                aria-selected={scopeFilter === sc.id}
                className={`${s.railScopeBtn} ${scopeFilter === sc.id ? s.railScopeBtnActive : ""}`}
                onClick={() => setScopeFilter(sc.id)}
              >
                {sc.label}
              </button>
            ))}
          </div>

          {/* 资产集合 */}
          <div className={s.railSection}>
            <div className={s.railSectionLabel}>
              <span>素材库</span>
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
              className={`${s.railItem} ${collection === "curated_vault" && !filterCategory ? s.railItemActive : ""}`}
              onClick={() => {
                setCollection("curated_vault");
                setFilterCategory("");
              }}
            >
              <span className={s.railItemLeft}>
                <Sparkles size={15} />
                <span className="hh-ellipsis">精选拉片与提示词</span>
              </span>
              <span className={s.railCount}>1800+</span>
            </button>

            <button
              type="button"
              className={`${s.railItem} ${collection === "image" && !filterCategory ? s.railItemActive : ""}`}
              onClick={() => {
                setCollection("image");
                setFilterCategory("");
              }}
            >
              <span className={s.railItemLeft}>
                <ImageIcon size={15} />
                <span className="hh-ellipsis">角色 / 场景图</span>
              </span>
              <span className={s.railCount}>{counts.images}</span>
            </button>

            <button
              type="button"
              className={`${s.railItem} ${collection === "voice" && !filterCategory ? s.railItemActive : ""}`}
              onClick={() => {
                setCollection("voice");
                setFilterCategory("");
              }}
            >
              <span className={s.railItemLeft}>
                <Mic size={15} />
                <span className="hh-ellipsis">声音音色</span>
              </span>
              <span className={s.railCount}>{counts.voices}</span>
            </button>

            <button
              type="button"
              className={`${s.railItem} ${collection === "video" && !filterCategory ? s.railItemActive : ""}`}
              onClick={() => {
                setCollection("video");
                setFilterCategory("");
              }}
            >
              <span className={s.railItemLeft}>
                <Film size={15} />
                <span className="hh-ellipsis">视频素材</span>
              </span>
              <span className={s.railCount}>{counts.videos}</span>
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
                <span className="hh-ellipsis">技能 Skills</span>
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
              className={`${s.railItem} ${collection === "bgm" ? s.railItemActive : ""}`}
              onClick={() => {
                setCollection("bgm");
                setFilterCategory("");
              }}
            >
              <span className={s.railItemLeft}>
                <Music2 size={15} />
                <span className="hh-ellipsis">BGM 配乐</span>
              </span>
              <span className={s.railCount}>{counts.bgm}</span>
            </button>
          </div>

          {/* 分类目录 */}
          <div className={s.railSection}>
            <div className={s.railSectionLabel}>
              <span>
                {collection === "image"
                  ? "资产图分类"
                  : collection === "voice"
                    ? "声音分类"
                    : collection === "video"
                      ? "视频分类"
                      : "分类"}
              </span>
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
            {visibleRailCategories.map((cat) => {
              const vis = getCategoryVisual(cat.name, false);
              const active = filterCategory === cat.name;
              return (
                <button
                  key={cat.name}
                  type="button"
                  className={`${s.railItem} ${active ? s.railItemActive : ""}`}
                  onClick={() => {
                    setFilterCategory((cur) => (cur === cat.name ? "" : cat.name));
                  }}
                >
                  <span className={s.railItemLeft}>
                    <span style={{ color: active ? "var(--accent-text)" : "var(--text-3)", display: "inline-flex" }}>{vis.icon}</span>
                    <span className="hh-ellipsis">{cat.name}</span>
                  </span>
                  <span className={s.railCount}>{cat.count}</span>
                </button>
              );
            })}
            {nonEmptyRailCategories.length > 6 && (
              <button type="button" className={s.railMore} onClick={() => setShowAllCats((v) => !v)}>
                {showAllCats ? "收起" : `更多分类（${nonEmptyRailCategories.length - 6}）`}
              </button>
            )}
            {nonEmptyRailCategories.length === 0 && <span className={s.railEmpty}>暂无分类内容</span>}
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

          {/* 底部本地留存库 & 花花画布连通状态 */}
          <div className={s.railFooter}>
            <Badge tone={yingceStatus?.detected || localVault?.yingceDetected ? "success" : "neutral"} dot>
              {yingceStatus?.detected || localVault?.yingceDetected
                ? `花花画布已直连 (${yingceStatus?.existingPkgCount || 0} 技能)`
                : "随时一键连接花花画布"}
            </Badge>
            {localVault?.dir && (
              <div className="hh-row hh-between hh-gap-1">
                <span className="hh-xs hh-subtle hh-ellipsis" title={localVault.dir}>
                  本地库：{localVault.savedCount} 项已留存
                </span>
                {inShell && (
                  <button
                    type="button"
                    style={{
                      border: "none",
                      background: "none",
                      color: "var(--accent-text)",
                      cursor: "pointer",
                      fontSize: 11,
                      display: "inline-flex",
                      alignItems: "center",
                      gap: 3,
                    }}
                    onClick={() => openInExplorer(localVault.dir, false)}
                    title={`打开本机资产库目录：${localVault.dir}`}
                  >
                    <FolderOpen size={11} />
                    打开
                  </button>
                )}
              </div>
            )}
          </div>
        </aside>

        {/* 右侧主内容区 */}
        <section className={s.main}>
          <header className={s.topBar}>
            <div className={s.topRow}>
              <div className={s.topHeading}>
                <span className={s.topIcon} aria-hidden="true">
                  <Puzzle size={20} />
                </span>
                <h2 className={s.topTitle}>{activeScopeTitle}</h2>
                <span className={s.topCount}>{feedEntries.length}</span>
                {scopeFilter !== "all" && (
                  <Badge tone={scopeFilter === "local" ? "success" : "info"}>
                    {scopeFilter === "local" ? "仅看本地私存 / 已留存" : "仅看共享库"}
                  </Badge>
                )}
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
                      setScopeFilter("all");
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
                <Button
                  size="sm"
                  variant={collection === "image" ? "primary" : "soft"}
                  icon={<ImageIcon size={14} />}
                  onClick={() => openPublishMedia("image")}
                >
                  上传资产图
                </Button>
                <Button
                  size="sm"
                  variant={collection === "voice" ? "primary" : "soft"}
                  icon={<Mic size={14} />}
                  onClick={() => openPublishMedia("voice")}
                >
                  上传声音
                </Button>
                <Button
                  size="sm"
                  variant={collection === "image" || collection === "voice" ? "secondary" : "primary"}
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
                placeholder="搜索 Skill、资产、声音"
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

          </header>

          <div className={s.contentScroll}>
            {/* 花花内置精选拉片 · 333动画提示词 · 四路 Skills 实测专区 */}

            {collection === "curated_vault" && !debouncedQuery.trim() && (
              <CuratedCreativeVault
                mode="full"
                initialTab={vaultTab}
                onOpenVaultTab={(tab) => {
                  setVaultTab(tab);
                  setCollection("curated_vault");
                  setFilterCategory("");
                }}
              />
            )}

            {/* BGM 配乐 Agent Skill 横幅（仅在 Skill/BGM 视图展示） */}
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
                <LoadingBlock rows={6} label="加载资产图库、声音库与 Skill 技能库…" />
              </Card>
            ) : error ? (
              <ErrorState error={error} onRetry={() => reload()} />
            ) : feedEntries.length === 0 ? (
              <Card>
                <EmptyState
                  cat
                  title={hasFilters ? "当前筛选条件下暂无匹配资产" : "资产库还是空的"}
                  description="拖拽图片、声音音频或 .zip/.md/.json 到左侧上传区，即可分享或留存到本地私库"
                  action={
                    hasFilters ? (
                      <Button
                        size="sm"
                        onClick={() => {
                          setCollection("all");
                          setScopeFilter("all");
                          setFilterCategory("");
                          setFilterTag("");
                          setQuery("");
                        }}
                      >
                        清空全部筛选
                      </Button>
                    ) : (
                      <div className="hh-row hh-gap-2">
                        <Button size="sm" variant="primary" icon={<ImageIcon size={14} />} onClick={() => openPublishMedia("image")}>
                          上传资产图
                        </Button>
                        <Button size="sm" variant="soft" icon={<Mic size={14} />} onClick={() => openPublishMedia("voice")}>
                          上传声音
                        </Button>
                      </div>
                    )
                  }
                />
              </Card>
            ) : viewMode === "grid" ? (
              <div className={s.grid}>
                {feedEntries.map((entry) => {
                  if (entry.entryType === "asset") {
                    const asset = entry.asset;
                    const isVoice = asset.kind === "voice";
                    const isVideo = asset.kind === "video";
                    const isPlaying = playingAssetId === asset.id;
                    const canManage =
                      !asset.builtIn && (isAdmin() || (asset.authorId && asset.authorId === effectiveUserId()));
                    const tags = (asset.tags || []).slice(0, 4);
                    const nextToggleVis: AssetVisibility = asset.visibility === "local" ? "public" : "local";

                    return (
                      <article key={asset.id} className={s.mediaCard}>
                        <div
                          className={s.cardAccentStrip}
                          style={{ background: isVoice ? "#a855f7" : isVideo ? "#f97316" : "#2d8cf0" }}
                        />

                        {/* 视觉预览头：资产图缩略图 / 声音实时波形试听播放器 */}
                        {isVoice ? (
                          <div className={s.voiceHero}>
                            <div className={s.voiceHeroTop}>
                              <button
                                type="button"
                                className={s.voicePlayBtn}
                                onClick={() => togglePlayVoice(asset)}
                                title={isPlaying ? "暂停试听" : "在线试听此声音"}
                                aria-label={isPlaying ? "暂停试听" : "在线试听"}
                              >
                                {isPlaying ? <Pause size={16} /> : <Play size={16} style={{ marginLeft: 2 }} />}
                              </button>
                              <div className={s.voiceWaveWrap}>
                                <div className={s.voiceWaveBars} aria-hidden="true">
                                  {WAVE_BAR_HEIGHTS.map((h, i) => (
                                    <span
                                      key={i}
                                      className={`${s.voiceWaveBar} ${isPlaying ? s.voiceWaveBarActive : ""}`}
                                      style={{
                                        height: `${h}%`,
                                        animationDelay: `${(i % 5) * 0.11}s`,
                                      }}
                                    />
                                  ))}
                                </div>
                                <div className={s.voiceProgressTrack}>
                                  <div
                                    className={s.voiceProgressFill}
                                    style={{ width: `${isPlaying ? audioProgress : 0}%` }}
                                  />
                                </div>
                              </div>
                              <span className="hh-xs hh-mono" style={{ fontWeight: 600 }}>
                                {formatDurationShort(asset.durationSec)}
                              </span>
                            </div>
                            <div className="hh-row-wrap hh-between hh-gap-1">
                              <div className="hh-row-wrap hh-gap-1">
                                {asset.voiceMeta?.gender && <Badge tone="accent">{asset.voiceMeta.gender}</Badge>}
                                {asset.voiceMeta?.style && <Badge tone="info">{asset.voiceMeta.style}</Badge>}
                                {asset.voiceMeta?.emotion && <Badge tone="neutral">{asset.voiceMeta.emotion}</Badge>}
                              </div>
                              <Badge
                                tone={asset.visibility === "local" ? "success" : "info"}
                                icon={asset.visibility === "local" ? <Lock size={10} /> : <Globe2 size={10} />}
                              >
                                {visibilityLabel(asset.visibility)}
                              </Badge>
                            </div>
                          </div>
                        ) : (
                          <div className={s.mediaThumbWrap} onClick={() => setDetailAsset(asset)}>
                            {isVideo ? (
                              <>
                                <video
                                  src={videoPosterSrc(authMediaUrl(asset.mediaUrl))}
                                  muted
                                  playsInline
                                  loop
                                  preload="metadata"
                                  className={s.mediaThumbImg}
                                  aria-label={asset.name}
                                  onMouseEnter={(e) => void e.currentTarget.play().catch(() => undefined)}
                                  onMouseLeave={(e) => e.currentTarget.pause()}
                                />
                                <span className={s.videoPlayBadge} aria-hidden="true">
                                  <Play size={18} style={{ marginLeft: 2 }} />
                                </span>
                              </>
                            ) : (
                              <img
                                src={authMediaUrl(asset.mediaUrl)}
                                alt={asset.name}
                                loading="lazy"
                                className={s.mediaThumbImg}
                              />
                            )}
                            <div className={s.mediaOverlayTop}>
                              <span className={s.mediaPill}>
                                {asset.visibility === "local" ? <Lock size={10} /> : asset.visibility === "team" ? <Users size={10} /> : <Globe2 size={10} />}
                                {visibilityLabel(asset.visibility)}
                              </span>
                              {asset.files.length > 1 && (
                                <span className={s.mediaPill}>
                                  <Layers size={10} />
                                  {asset.files.length} 张图集
                                </span>
                              )}
                            </div>
                            <div className={s.mediaOverlayBot}>
                              <span className={s.mediaPill}>
                                {isVideo && asset.durationSec
                                  ? formatDurationShort(asset.durationSec)
                                  : asset.width && asset.height
                                    ? `${asset.width}×${asset.height}`
                                    : formatBytesShort(asset.sizeBytes)}
                              </span>
                              <button
                                type="button"
                                className={s.mediaZoomBtn}
                                onClick={(e) => {
                                  e.stopPropagation();
                                  setLightboxAsset(asset);
                                }}
                                title={isVideo ? "全屏播放" : "全屏放大预览"}
                              >
                                <Maximize2 size={11} />
                                {isVideo ? "播放" : "大图"}
                              </button>
                            </div>
                          </div>
                        )}

                        {/* 标题与作者 */}
                        <div className={s.cardTopRow}>
                          <div className={s.cardTitleWrap}>
                            <button
                              type="button"
                              className={s.cardTitle}
                              onClick={() => setDetailAsset(asset)}
                            >
                              {asset.name}
                            </button>
                            <span className="hh-xs hh-subtle">
                              {asset.authorName || "团队"} · {formatBytesShort(asset.sizeBytes)}
                            </span>
                          </div>
                          <Badge tone={isVoice ? "warning" : isVideo ? "accent" : "info"}>{assetKindLabel(asset.kind)}</Badge>
                        </div>

                        <div className="hh-row-wrap hh-gap-1">
                          <Badge tone="neutral">{asset.category}</Badge>
                          {asset.localSaved && (
                            <Badge tone="success" icon={<CheckCircle2 size={10} />}>
                              已存本地
                            </Badge>
                          )}
                          {asset.builtIn && <Badge tone="success">官方示范</Badge>}
                        </div>

                        {/* 声音展示参考台词 / 资产图展示提示词或简介 */}
                        {isVoice && asset.voiceMeta?.sampleText ? (
                          <p className={s.voiceScriptQuote}>“{asset.voiceMeta.sampleText}”</p>
                        ) : (
                          <p className={s.cardPurpose}>
                            {asset.description || asset.prompt || "可直接连入画布复用或留存到本地目录"}
                          </p>
                        )}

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
                            <Flame size={12} />
                            入画布 {asset.importsCount || 0}
                          </span>
                          <span className={s.metaItem}>
                            <Download size={12} />
                            {asset.downloads || 0}
                          </span>
                          <span className={s.metaItem}>
                            {isVoice
                              ? asset.recommendedModel || "Index-TTS2"
                              : asset.canvasNodeKind === "character"
                                ? "角色卡"
                                : asset.canvasNodeKind === "scene"
                                  ? "场景卡"
                                  : "视觉参考"}
                          </span>
                        </div>

                        <div className={s.cardFooter}>
                          <div className={s.primaryActionRow}>
                            <Button size="sm" variant="soft" block icon={<Zap size={13} />} disabled title="暂不支持从这里直接放进画布。图片和视频可以在画布的素材选择里，从「花花素材库」选用">
                              入画布（暂不支持）
                            </Button>
                            <Button
                              size="sm"
                              variant={asset.localSaved ? "secondary" : "soft"}
                              block
                              icon={asset.localSaved ? <CheckCircle2 size={13} /> : <HardDrive size={13} />}
                              loading={savingLocalId === asset.id}
                              onClick={() => handleSaveAssetLocal(asset)}
                              title={asset.localVaultPath ? `已留存：${asset.localVaultPath}` : "保存到我的本机资产库目录"}
                            >
                              {asset.localSaved ? "已存本地" : "留存本地"}
                            </Button>
                          </div>

                          <div className={s.secondaryActionRow}>
                            <div className="hh-row hh-gap-1">
                              {canManage && (
                                <Button
                                  size="sm"
                                  variant="ghost"
                                  icon={asset.visibility === "local" ? <Share2 size={12} /> : <Lock size={12} />}
                                  loading={changingVisId === asset.id}
                                  onClick={() => handleChangeAssetVisibility(asset, nextToggleVis)}
                                  title={
                                    asset.visibility === "local"
                                      ? "一键公开分享到共享库"
                                      : "切换为仅自己本地私存"
                                  }
                                >
                                  {asset.visibility === "local" ? "分享出来" : "转私存"}
                                </Button>
                              )}
                              <Button
                                size="sm"
                                variant="ghost"
                                icon={<Download size={12} />}
                                onClick={() => handleDownloadAsset(asset)}
                                title="下载原文件"
                              >
                                下载
                              </Button>
                            </div>
                            <div className="hh-row hh-gap-1">
                              <Button
                                size="sm"
                                variant="ghost"
                                icon={<ThumbsUp size={12} />}
                                loading={likingId === asset.id}
                                onClick={() => handleLikeAsset(asset)}
                              >
                                {asset.likes || 0}
                              </Button>
                              <Button
                                size="sm"
                                variant="ghost"
                                icon={<Eye size={12} />}
                                onClick={() => setDetailAsset(asset)}
                              >
                                详情
                              </Button>
                            </div>
                          </div>
                        </div>
                      </article>
                    );
                  }

                  // Skill / SOP Card (preserved 100% cleanly)
                  const item = entry.skill;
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
                          <div className={s.cardIconBox} style={{ color: vis.color }}>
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
                        <Badge tone={isSop ? "info" : "accent"}>{isSop ? "SOP" : "Skill"}</Badge>
                      </div>

                      <div className="hh-row-wrap hh-gap-1">
                        <Badge tone="neutral">{item.category || "通用工具"}</Badge>
                        {isBgm && (
                          <Badge tone="success" icon={<Music2 size={10} />}>
                            原 BGM 推荐库已融合 · 配合 AI Agent 使用
                          </Badge>
                        )}
                        {item.builtIn && !isBgm && <Badge tone="success">官方内置</Badge>}
                        {item.visibility === "local" && (
                          <Badge tone="success" icon={<Lock size={10} />}>
                            本地私存
                          </Badge>
                        )}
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
                            disabled
                            title="暂不支持从这里直接放进画布。图片和视频可以在画布的素材选择里，从「花花素材库」选用"
                            onClick={() => handleImportSkillCanvas(item)}
                          >
                            入花花画布（暂不支持）
                          </Button>
                        </div>

                        <div className={s.secondaryActionRow}>
                          <div className="hh-row hh-gap-1">
                            <Button size="sm" variant="ghost" onClick={() => handleDownloadSkill(item, "zip")} title="打包下载 ZIP">
                              .zip
                            </Button>
                            <Button size="sm" variant="ghost" onClick={() => handleDownloadSkill(item, "md")} title="下载 Markdown">
                              .md
                            </Button>
                            <Button size="sm" variant="ghost" onClick={() => handleDownloadSkill(item, "json")} title="下载 JSON">
                              .json
                            </Button>
                          </div>
                          <div className="hh-row hh-gap-1">
                            <Button
                              size="sm"
                              variant="ghost"
                              icon={<ThumbsUp size={12} />}
                              loading={likingId === item.id}
                              onClick={() => handleLikeSkill(item)}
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
              /* 紧凑列表视图：同样支持资产图 / 声音 / Skill */
              <div className={s.list}>
                {feedEntries.map((entry) => {
                  if (entry.entryType === "asset") {
                    const asset = entry.asset;
                    const isVoice = asset.kind === "voice";
                    const isVideo = asset.kind === "video";
                    const isPlaying = playingAssetId === asset.id;
                    return (
                      <article key={asset.id} className={s.listRow}>
                        <div className="hh-row hh-gap-3" style={{ minWidth: 0 }}>
                          {isVoice ? (
                            <button
                              type="button"
                              className={s.voicePlayBtn}
                              style={{ width: 34, height: 34 }}
                              onClick={() => togglePlayVoice(asset)}
                            >
                              {isPlaying ? <Pause size={14} /> : <Play size={14} style={{ marginLeft: 2 }} />}
                            </button>
                          ) : isVideo ? (
                            <video
                              src={videoPosterSrc(authMediaUrl(asset.mediaUrl))}
                              muted
                              playsInline
                              preload="metadata"
                              aria-label={asset.name}
                              className={s.listThumb}
                              onClick={() => setLightboxAsset(asset)}
                              style={{ cursor: "pointer", objectFit: "cover" }}
                            />
                          ) : (
                            <img
                              src={authMediaUrl(asset.mediaUrl)}
                              alt={asset.name}
                              className={s.listThumb}
                              onClick={() => setLightboxAsset(asset)}
                              style={{ cursor: "pointer" }}
                            />
                          )}
                          <div className="hh-col" style={{ gap: 4, minWidth: 0 }}>
                            <div className="hh-row-wrap hh-gap-2">
                              <button type="button" className={s.cardTitle} onClick={() => setDetailAsset(asset)}>
                                {asset.name}
                              </button>
                              <Badge tone={isVoice ? "warning" : isVideo ? "accent" : "info"}>{assetKindLabel(asset.kind)}</Badge>
                              <Badge tone="neutral">{asset.category}</Badge>
                              <Badge tone={asset.visibility === "local" ? "success" : "accent"}>
                                {visibilityLabel(asset.visibility)}
                              </Badge>
                              {asset.localSaved && <Badge tone="success">已存本地</Badge>}
                            </div>
                            <span className="hh-xs hh-muted hh-ellipsis">
                              {isVoice
                                ? asset.voiceMeta?.sampleText || asset.description || "可试听并一键连入画布"
                                : asset.description || asset.prompt || "可一键连入画布或留存本地"}
                            </span>
                          </div>
                        </div>
                        <div className="hh-row-wrap hh-gap-1">
                          <Button size="sm" variant="soft" icon={<Zap size={12} />} disabled title="暂不支持从这里直接放进画布。图片和视频可以在画布的素材选择里，从「花花素材库」选用">
                            入画布（暂不支持）
                          </Button>
                          <Button
                            size="sm"
                            variant="soft"
                            icon={<HardDrive size={12} />}
                            loading={savingLocalId === asset.id}
                            onClick={() => handleSaveAssetLocal(asset)}
                          >
                            {asset.localSaved ? "已存本地" : "留存本地"}
                          </Button>
                          <Button size="sm" variant="ghost" icon={<Eye size={12} />} onClick={() => setDetailAsset(asset)}>
                            详情
                          </Button>
                        </div>
                      </article>
                    );
                  }

                  const item = entry.skill;
                  const isSop = item.kind === "workflow_sop";
                  return (
                    <article key={item.id} className={s.listRow}>
                      <div className="hh-col" style={{ gap: 4, minWidth: 0 }}>
                        <div className="hh-row-wrap hh-gap-2">
                          <button type="button" className={s.cardTitle} onClick={() => setDetailSkill(item)}>
                            {item.name}
                          </button>
                          <Badge tone={isSop ? "info" : "accent"}>{isSop ? "SOP" : "Skill"}</Badge>
                          <Badge tone="neutral">{item.category || "通用工具"}</Badge>
                          <span className="hh-xs hh-subtle">
                            v{item.version || "1.0.0"} · {item.authorName || "团队"}
                          </span>
                        </div>
                        <span className="hh-xs hh-muted hh-ellipsis">{item.purpose}</span>
                      </div>
                      <div className="hh-row-wrap hh-gap-1">
                        <Button size="sm" variant="primary" icon={<Bot size={12} />} onClick={() => setAiInstallSkill(item)}>
                          AI 导入
                        </Button>
                        <Button
                          size="sm"
                          variant="soft"
                          icon={<Zap size={12} />}
                          disabled
                          title="暂不支持从这里直接放进画布。图片和视频可以在画布的素材选择里，从「花花素材库」选用"
                          onClick={() => handleImportSkillCanvas(item)}
                        >
                          入画布
                        </Button>
                        <Button size="sm" variant="ghost" onClick={() => setDetailSkill(item)}>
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
      </div>

      {/* 全屏大图 Lightbox */}
      {lightboxAsset && (
        <div className={s.lightboxBackdrop} onClick={() => setLightboxAsset(null)}>
          {lightboxAsset.kind === "video" ? (
            <video
              src={authMediaUrl(lightboxAsset.mediaUrl)}
              controls
              autoPlay
              playsInline
              className={s.lightboxImg}
              onClick={(e) => e.stopPropagation()}
            />
          ) : (
            <img
              src={authMediaUrl(lightboxAsset.mediaUrl)}
              alt={lightboxAsset.name}
              className={s.lightboxImg}
              onClick={(e) => e.stopPropagation()}
            />
          )}
          <div className="hh-row-wrap hh-gap-2" onClick={(e) => e.stopPropagation()}>
            <Badge tone="info">{lightboxAsset.name}</Badge>
            {lightboxAsset.width && lightboxAsset.height && (
              <Badge tone="neutral">
                {lightboxAsset.width}×{lightboxAsset.height}
              </Badge>
            )}
            <Button size="sm" variant="soft" icon={<Zap size={13} />} disabled title="暂不支持从这里直接放进画布。图片和视频可以在画布的素材选择里，从「花花素材库」选用">
              入画布（暂不支持）
            </Button>
            <Button
              size="sm"
              variant="soft"
              icon={<HardDrive size={13} />}
              onClick={() => void handleSaveAssetLocal(lightboxAsset)}
            >
              留存到本地
            </Button>
            <Button size="sm" variant="secondary" icon={<X size={13} />} onClick={() => setLightboxAsset(null)}>
              关闭预览
            </Button>
          </div>
        </div>
      )}

      {/* 资产图 / 声音 上传与编辑弹窗 */}
      <MediaAssetPublishDialog
        open={mediaDialogOpen}
        initialKind={mediaDialogKind}
        editing={editingAsset}
        initialFiles={droppedMediaFiles}
        onClose={() => {
          setMediaDialogOpen(false);
          setEditingAsset(null);
          setDroppedMediaFiles([]);
        }}
        onSaved={() => reload()}
      />

      {/* 资产图 / 声音 详情抽屉 */}
      <MediaAssetDetailSheet
        asset={detailAsset}
        importing={Boolean(detailAsset && importingId === detailAsset.id)}
        savingLocal={Boolean(detailAsset && savingLocalId === detailAsset.id)}
        changingVis={Boolean(detailAsset && changingVisId === detailAsset.id)}
        onClose={() => setDetailAsset(null)}
        onImportCanvas={(a, nk) => void handleImportAssetCanvas(a, nk)}
        onSaveLocal={(a) => void handleSaveAssetLocal(a)}
        onChangeVisibility={(a, v) => void handleChangeAssetVisibility(a, v)}
        onDownload={(a, fid) => void handleDownloadAsset(a, fid)}
        onEdit={(a) => {
          setDetailAsset(null);
          setEditingAsset(a);
          setMediaDialogKind(a.kind);
          setDroppedMediaFiles([]);
          setMediaDialogOpen(true);
        }}
        onDelete={(a) => void handleDeleteAsset(a)}
      />

      {/* Skill / SOP 原有编辑、详情与一键导入 AI 工具弹窗 */}
      <SkillEditorDialog
        open={editorOpen}
        editing={editingSkill}
        categories={data?.skillCategories || []}
        onClose={() => {
          setEditorOpen(false);
          setEditingSkill(null);
        }}
        onSaved={() => reload()}
      />

      <SkillDetailSheet
        skill={detailSkill}
        importing={Boolean(detailSkill && importingId === detailSkill.id)}
        onClose={() => setDetailSkill(null)}
        onImport={handleImportSkillCanvas}
        onOpenAIInstall={(sk) => setAiInstallSkill(sk)}
        onDownload={handleDownloadSkill}
        onEdit={(sk) => {
          setDetailSkill(null);
          setEditingSkill(sk);
          setEditorOpen(true);
        }}
        onDelete={handleDeleteSkill}
      />

      <AIToolInstallDialog
        skill={aiInstallSkill}
        onClose={() => setAiInstallSkill(null)}
      />

      {/* 上传技能包前显式询问：是否将该技能共享给所有人？ */}
      <Dialog
        open={pendingSkillPkgs.length > 0}
        onClose={() => !uploadingPkg && setPendingSkillPkgs([])}
        title="是否将该技能共享给所有人？"
        description="上传技能包前，请选择该技能的可见范围。共享给所有人后全员可在共享技能库浏览下载；私密保存则仅保存在您的本机/个人库中。"
        size="md"
        footer={
          <>
            <Button onClick={() => setPendingSkillPkgs([])} disabled={uploadingPkg}>
              取消上传
            </Button>
            <Button
              variant="secondary"
              icon={<Lock size={14} />}
              loading={uploadingPkg}
              onClick={() => void executeUploadSkillPackages("local")}
            >
              仅自己私密使用
            </Button>
            <Button
              variant="soft"
              icon={<Users size={14} />}
              loading={uploadingPkg}
              onClick={() => void executeUploadSkillPackages("team")}
            >
              仅团队共享
            </Button>
            <Button
              variant="primary"
              icon={<Globe2 size={14} />}
              loading={uploadingPkg}
              onClick={() => void executeUploadSkillPackages("public")}
            >
              共享给所有人
            </Button>
          </>
        }
      >
        <div className="hh-col hh-gap-3">
          <div
            style={{
              padding: "10px 12px",
              borderRadius: "var(--r-sm)",
              background: "var(--surface-2)",
              border: "1px solid var(--border)",
            }}
          >
            <div className="hh-xs hh-subtle" style={{ marginBottom: 4 }}>
              待入库技能包（{pendingSkillPkgs.length} 个）：
            </div>
            <div className="hh-col hh-gap-1">
              {pendingSkillPkgs.map((f, idx) => (
                <div key={`${f.name}_${idx}`} className="hh-row hh-between hh-gap-2">
                  <strong className="hh-small hh-ellipsis">{f.name}</strong>
                  <Badge tone="neutral">{formatBytesShort(f.size)}</Badge>
                </div>
              ))}
            </div>
          </div>

          <div
            style={{
              display: "grid",
              gridTemplateColumns: "1fr 1fr",
              gap: 10,
            }}
          >
            <button
              type="button"
              disabled={uploadingPkg}
              onClick={() => void executeUploadSkillPackages("public")}
              style={{
                textAlign: "left",
                padding: "12px",
                borderRadius: "var(--r-md)",
                border: "2px solid var(--accent)",
                background: "var(--accent-soft)",
                color: "var(--text)",
                cursor: "pointer",
                display: "flex",
                flexDirection: "column",
                gap: 4,
              }}
            >
              <strong className="hh-small">🌐 共享给所有人 (public)</strong>
              <span className="hh-xs hh-muted">全员共享技能库可见，支持所有人浏览、下载与一键连入画布</span>
            </button>
            <button
              type="button"
              disabled={uploadingPkg}
              onClick={() => void executeUploadSkillPackages("local")}
              style={{
                textAlign: "left",
                padding: "12px",
                borderRadius: "var(--r-md)",
                border: "1px solid var(--border)",
                background: "var(--surface-2)",
                color: "var(--text)",
                cursor: "pointer",
                display: "flex",
                flexDirection: "column",
                gap: 4,
              }}
            >
              <strong className="hh-small">🔒 仅自己私密保存 (local)</strong>
              <span className="hh-xs hh-muted">仅本机/个人可见，不对外公开，仅自己私密使用</span>
            </button>
          </div>

          <div className="hh-row hh-gap-1 hh-xs hh-subtle">
            <HardDrive size={12} />
            <span>技能存储位置：本机 DataDir/skillhub/skills_store.json · 共享技能同步至服务器共享库</span>
          </div>
        </div>
      </Dialog>
    </Page>
  );
}
const HUAHUA_ASSETS_CHANNEL = "huahua-assets";

function useHuahuaAssetsChanged(reload: (opts?: { silent?: boolean }) => unknown) {
  const reloadRef = useRef(reload);
  reloadRef.current = reload;
  useEffect(() => {
    let timer: number | undefined;
    let lastRun = 0;
    const trigger = (minGapMs: number) => {
      if (Date.now() - lastRun < minGapMs) return;
      window.clearTimeout(timer);
      timer = window.setTimeout(() => {
        lastRun = Date.now();
        void reloadRef.current({ silent: true });
      }, 300);
    };
    const isAssetsChanged = (d: unknown) =>
      !!d && typeof d === "object" && (d as { type?: unknown }).type === "huahua:assets-changed";
    let channel: BroadcastChannel | null = null;
    if (typeof BroadcastChannel !== "undefined") {
      channel = new BroadcastChannel(HUAHUA_ASSETS_CHANNEL);
      channel.onmessage = (e) => {
        if (isAssetsChanged(e.data)) trigger(0);
      };
    }
    const onMessage = (e: MessageEvent) => {
      if (e.origin === window.location.origin && isAssetsChanged(e.data)) trigger(0);
    };
    const onVisible = () => {
      if (document.visibilityState === "visible") trigger(5000);
    };
    window.addEventListener("message", onMessage);
    document.addEventListener("visibilitychange", onVisible);
    return () => {
      window.clearTimeout(timer);
      channel?.close();
      window.removeEventListener("message", onMessage);
      document.removeEventListener("visibilitychange", onVisible);
    };
  }, []);
}

