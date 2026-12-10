import { useCallback, useEffect, useMemo, useRef, useState, type DragEvent } from "react";
import {
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  Cloud,
  CloudDownload,
  CloudUpload,
  Copy,
  Download,
  ExternalLink,
  Film,
  Flame,
  FolderOpen,
  FolderPlus,
  Globe,
  GripVertical,
  HardDrive,
  Headphones,
  Lock,
  Monitor,
  Music,
  Play,
  RefreshCw,
  Scissors,
  Search,
  Server,
  Settings2,
  ShieldCheck,
  SlidersHorizontal,
  Sparkles,
  Trash2,
  Upload,
  Users,
  WifiOff,
  Zap,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, downloadFile, errMsg, qs } from "@/core/api";
import { DEFAULT_OFFICIAL_CLOUD_URL, authMediaUrl, effectiveUserId, isAdmin, useConn } from "@/core/conn";
import {
  getCachedNativeCapabilities,
  getNativeCapabilities,
  isInDesktopShell,
  onDesktopMessage,
  onNativeAppLaunched,
  onNativeCapabilities,
  openInExplorer,
  lxMusicControl,
  openLxMusic,
  openLxMusicSources,
  pickRuntimeFolder,
  type NativeCapabilities,
} from "@/core/desktop";
import { copyText, fmtBytes, fmtDuration, fmtRelative } from "@/core/format";
import { useDebounced, useSpacePlayPause } from "@/core/hooks";
import {
  Alert,
  Badge,
  Button,
  Card,
  Dialog,
  EmptyState,
  ErrorState,
  Field,
  IconButton,
  Input,
  LoadingBlock,
  Page,
  Panel,
  PathPicker,
  SearchInput,
  Segmented,
  Select,
  Switch,
  Tabs,
  Tag,
  toast,
} from "@/ui";
import { copyWithToast, safeName, useSessionState } from "./shared";
import { WaveformPlayer, type WaveformTrack } from "./WaveformPlayer";
import al from "./AudioLibrary.module.css";

/* ============================================================================
   Types
   ============================================================================ */

type MainTab = "trending" | "cloud" | "all" | "local";
type TrendingPeriod = "daily" | "weekly" | "monthly";
type TrendingMarket = "all" | "domestic" | "overseas";
type TrendingMood = "" | "reverse_epic" | "suspense_twist" | "emotional_tear" | "sweet_comedy";

interface AudioLibraryItem {
  id: string;
  name: string;
  category: string;
  kind?: string;
  extension: string;
  durationSeconds: number;
  bpm?: number;
  folder?: string;
  relativePath?: string;
  fullPath?: string;
  waveformData?: string;
  source: string;
  streamUrl: string;
  streamV2Url?: string;
}

interface RootStatusItem {
  root: string;
  isUnc: boolean;
  reachable: boolean;
  failoverUsed?: boolean;
}

interface AudioLibraryMeta {
  categories?: string[];
  kinds?: string[];
  totalCount?: number;
  mountedIndexCount?: number;
  musicCount?: number;
  sfxCount?: number;
  mountedIndexLabel?: string;
  updatedAt?: string;
  updatedBy?: string;
  allowedRoots?: string[];
  customRoots?: string[];
  localMode?: boolean;
  reachable?: boolean;
  offline?: boolean;
  smbReachable?: boolean;
  smbOffline?: boolean;
  activeSmbHost?: string;
  rootStatuses?: RootStatusItem[];
  cloudCount?: number;
}

interface AudioLibraryPageResp {
  items?: AudioLibraryItem[];
  total?: number;
  page?: number;
  pageSize?: number;
  totalPages?: number;
  meta?: AudioLibraryMeta;
}

interface CloudAudioTrack {
  id: string;
  title: string;
  artist?: string;
  kind: string;
  category: string;
  market: string;
  dramaRef?: string;
  bpm?: number;
  tags?: string[];
  extension: string;
  mimeType?: string;
  durationSeconds: number;
  sampleRate?: number;
  fileSizeBytes: number;
  sha256: string;
  originalFileName?: string;
  uploadedBy: string;
  uploadedByName?: string;
  uploadedAt: string;
  downloadCount: number;
  jianyingImportCount: number;
  streamUrl: string;
  downloadUrl: string;
}

interface CloudAudioPageResp {
  items?: CloudAudioTrack[];
  total?: number;
  page?: number;
  pageSize?: number;
  totalPages?: number;
  meta?: {
    totalCount?: number;
    musicCount?: number;
    sfxCount?: number;
    domesticCount?: number;
    overseasCount?: number;
    categories?: string[];
    localMode?: boolean;
    cloudDir?: string;
  };
}

interface DailyCuratedSyncResp {
  ok?: boolean;
  result?: {
    syncedAt?: string;
    cloudDir?: string;
    addedCount?: number;
    skippedCount?: number;
    failedCount?: number;
    sourcesUsed?: string[];
    tracks?: CloudAudioTrack[];
    errors?: string[];
  };
}

interface LxMusicPlayResp {
  ok?: boolean;
  result?: {
    query?: string;
    title?: string;
    artist?: string;
    lxDetected?: boolean;
    lxLaunched?: boolean;
    handoffFile?: string;
    previewUrl?: string;
    artworkUrl?: string;
    matchedTrack?: string;
    matchedArtist?: string;
    message?: string;
  };
}

interface TrendingMusicItem {
  id: string;
  rank: number;
  rankDelta: number;
  rankDeltaLabel: string;
  isNew: boolean;
  title: string;
  artist: string;
  market: string;
  language: string;
  sourcePlatform: string;
  moodCategory: string;
  moodLabel: string;
  plotScenes: string[];
  dropHookHint: string;
  bpm: number;
  durationSec: number;
  commercialSafe: boolean;
  heatScore: number;
  heatDisplay: string;
  growthPct: number;
  linkedDramas: string[];
  previewUrl: string;
  snapshotDate: string;
  sourceName: string;
}

interface TrendingMusicResp {
  ok?: boolean;
  periodLabel?: string;
  startDate?: string;
  endDate?: string;
  total?: number;
  allTotal?: number;
  items?: TrendingMusicItem[];
}

interface TrendingMatchEntry {
  matched: boolean;
  sourceType?: "cloud" | "local";
  cloudTrack?: CloudAudioTrack;
  localTrack?: AudioLibraryItem;
}

interface JianyingDraftItem {
  id: string;
  name: string;
  draftDir: string;
  updatedAt: string;
  durationSec: number;
  audioTrackCount: number;
  hasEncryptedMeta: boolean;
}

interface JianyingDraftsResp {
  ok?: boolean;
  localMode?: boolean;
  detected?: boolean;
  draftsRoot?: string;
  jianyingExe?: string;
  jianyingInstalled?: boolean;
  jianyingRunning?: boolean;
  codecAvailable?: boolean;
  canCrypto?: boolean;
  drafts?: JianyingDraftItem[];
  message?: string;
}

interface ActivePlayItem {
  sourceType: "cloud" | "local";
  id: string;
  title: string;
  subtitle: string;
  sourceLabel: string;
  streamUrl: string;
  downloadUrl?: string;
  downloadName: string;
  waveformData?: string;
  durationSec?: number;
  fileSizeBytes?: number;
  fullPath?: string;
}

type AudioUploadVisibility = "public" | "local" | "team";

interface UploadDraftForm {
  title: string;
  artist: string;
  kind: string;
  category: string;
  market: string;
  dramaRef: string;
  bpm: string;
  tags: string;
  visibility: AudioUploadVisibility | "";
}

/* ============================================================================
   Constants & Helpers
   ============================================================================ */

const FALLBACK_LOCAL_CATS = [
  "全部",
  "打斗音效",
  "转场音效",
  "环境音",
  "古风悬疑配乐",
  "都市情感配乐",
  "综艺卡点音效",
  "影视配乐",
  "精选音效",
];
const FALLBACK_LOCAL_KINDS = ["全部", "音乐", "音效", "待识别"];

const CLOUD_CATEGORIES = [
  "全部",
  "逆袭高燃",
  "悬疑反转",
  "虐心情感",
  "甜宠搞笑",
  "古风仙侠",
  "打斗音效",
  "转场音效",
  "环境音",
  "热剧同款",
];

const TRENDING_MOODS: Array<{ value: TrendingMood; label: string; short: string }> = [
  { value: "", label: "全部情绪", short: "全部情绪" },
  { value: "reverse_epic", label: "逆袭打脸·高燃卡点", short: "逆袭高燃" },
  { value: "suspense_twist", label: "悬疑反转·暗黑压迫", short: "悬疑反转" },
  { value: "emotional_tear", label: "虐心泪点·抒情氛围", short: "虐心抒情" },
  { value: "sweet_comedy", label: "甜宠搞笑·反差洗脑", short: "甜宠搞笑" },
];

const EMPTY_UPLOAD_FORM: UploadDraftForm = {
  title: "",
  artist: "",
  kind: "音乐",
  category: "逆袭高燃",
  market: "domestic",
  dramaRef: "",
  bpm: "",
  tags: "",
  visibility: "",
};

function moodToCloudCategory(mood: string): string {
  switch (mood) {
    case "reverse_epic":
      return "逆袭高燃";
    case "suspense_twist":
      return "悬疑反转";
    case "emotional_tear":
      return "虐心情感";
    case "sweet_comedy":
      return "甜宠搞笑";
    default:
      return "热剧同款";
  }
}

function marketLabel(m: string): string {
  if (m === "domestic") return "🇨🇳 国内";
  if (m === "overseas") return "🌍 海外";
  return "全市场";
}

function cloudTrackToPlayItem(tr: CloudAudioTrack): ActivePlayItem {
  const parts = [
    tr.artist || "",
    tr.kind,
    tr.category,
    tr.extension,
    tr.bpm ? `${tr.bpm} BPM` : "",
    tr.dramaRef ? `剧集：${tr.dramaRef}` : "",
  ].filter(Boolean);
  return {
    sourceType: "cloud",
    id: tr.id,
    title: tr.title,
    subtitle: parts.join(" · "),
    sourceLabel: "☁️ 云端共享",
    streamUrl: tr.streamUrl,
    downloadUrl: tr.downloadUrl,
    downloadName: `${safeName(tr.title, "cloud_audio")}.${(tr.extension || "mp3").toLowerCase()}`,
    durationSec: tr.durationSeconds,
    fileSizeBytes: tr.fileSizeBytes,
  };
}

const ACCEPTED_AUDIO_EXT_RE = /\.(mp3|wav|m4a|flac|ogg|aac)$/i;

function buildAbsoluteAudioUrl(rawPath: string): string {
  const mediaUrl = authMediaUrl(rawPath);
  if (!mediaUrl) return "";
  if (/^https?:\/\//i.test(mediaUrl)) return mediaUrl;
  const origin = typeof window !== "undefined" ? window.location.origin : "";
  return `${origin}${mediaUrl.startsWith("/") ? "" : "/"}${mediaUrl}`;
}

interface DraggableAudioPayload {
  id: string;
  sourceType: "cloud" | "local";
  title: string;
  artist?: string;
  kind?: string;
  category?: string;
  extension?: string;
  durationSeconds?: number;
  downloadUrl: string;
  streamUrl: string;
  fullPath?: string;
}

function setAudioTrackDragData(e: DragEvent<HTMLElement>, payload: DraggableAudioPayload) {
  const ext = (payload.extension || "mp3").replace(/^\./, "").toLowerCase() || "mp3";
  const filename = `${safeName(payload.title, "audio")}.${ext}`;
  const absDownloadUrl = buildAbsoluteAudioUrl(payload.downloadUrl || payload.streamUrl);
  const absStreamUrl = buildAbsoluteAudioUrl(payload.streamUrl || payload.downloadUrl);
  e.dataTransfer.effectAllowed = "copy";
  if (absDownloadUrl) {
    e.dataTransfer.setData("DownloadURL", `audio/mpeg:${filename}:${absDownloadUrl}`);
    e.dataTransfer.setData("text/uri-list", absDownloadUrl);
    e.dataTransfer.setData("text/plain", absDownloadUrl);
  }
  e.dataTransfer.setData(
    "application/x-huahua-audio",
    JSON.stringify({
      ...payload,
      extension: ext,
      filename,
      downloadUrl: absDownloadUrl,
      streamUrl: absStreamUrl,
    })
  );
}

function localTrackToPlayItem(it: AudioLibraryItem): ActivePlayItem {
  const parts = [
    it.kind || "音频",
    it.category,
    it.extension,
    it.bpm ? `${it.bpm} BPM` : "",
    it.folder || "",
  ].filter(Boolean);
  return {
    sourceType: "local",
    id: it.id,
    title: it.name,
    subtitle: parts.join(" · "),
    sourceLabel: it.source === "local_folder" ? "📂 本机目录" : "🎧 索引曲库",
    streamUrl: it.streamV2Url || it.streamUrl,
    downloadName: `${safeName(it.name, "audio")}.${(it.extension || "mp3").toLowerCase()}`,
    waveformData: it.waveformData,
    durationSec: it.durationSeconds,
    fullPath: it.fullPath,
  };
}

/* ============================================================================
   Main Redesigned Component
   ============================================================================ */

export default function AudioLibrary({ tool }: ToolPageProps) {
  const inShell = isInDesktopShell();
  const curUserId = effectiveUserId();
  const curIsAdmin = isAdmin();

  // Main Navigation + Global Search
  const [activeTab, setActiveTab] = useSessionState<MainTab>("audiolib:v2:tab", "trending");
  const [globalQuery, setGlobalQuery] = useSessionState<string>("audiolib:v2:q", "");
  const debouncedQuery = useDebounced(globalQuery, 220);

  // Jianying Direct-Connect State
  const [jyCustomRoot, setJyCustomRoot] = useSessionState<string>("audiolib:v2:jyRoot", "");
  const [jyResp, setJyResp] = useState<JianyingDraftsResp>({});
  const [jyLoading, setJyLoading] = useState(false);
  const [selectedDraftDir, setSelectedDraftDir] = useSessionState<string>("audiolib:v2:jyDraft", "");
  const [jyInsertMode, setJyInsertMode] = useSessionState<"append_end" | "at_time">("audiolib:v2:jyMode", "append_end");
  const [jyInsertSec, setJyInsertSec] = useSessionState<string>("audiolib:v2:jySec", "0");
  const [jyVolumePct, setJyVolumePct] = useSessionState<number>("audiolib:v2:jyVol", 100);
  const [jyAutoOpen, setJyAutoOpen] = useSessionState<boolean>("audiolib:v2:jyAutoOpen", false);
  const [fallbackCopyDir, setFallbackCopyDir] = useSessionState<string>("audiolib:jyDir", "");
  const [insertingTrackId, setInsertingTrackId] = useState<string>("");
  const [jySettingsOpen, setJySettingsOpen] = useState(false);

  // Trending Music State (Domestic + Overseas Drama BGM)
  const [trendMarket, setTrendMarket] = useSessionState<TrendingMarket>("audiolib:v2:tMarket", "all");
  const [trendPeriod, setTrendPeriod] = useSessionState<TrendingPeriod>("audiolib:v2:tPeriod", "daily");
  const [trendMood, setTrendMood] = useSessionState<TrendingMood>("audiolib:v2:tMood", "");
  const [trendItems, setTrendItems] = useState<TrendingMusicItem[]>([]);
  const [trendMeta, setTrendMeta] = useState<{ periodLabel?: string; endDate?: string; total?: number }>({});
  const [trendLoading, setTrendLoading] = useState(false);
  const [trendError, setTrendError] = useState<unknown>(null);
  const [collectingTrend, setCollectingTrend] = useState(false);
  const [trendMatches, setTrendMatches] = useState<Record<string, TrendingMatchEntry>>({});

  // Cloud Shared Audio Library State
  const [cloudKind, setCloudKind] = useSessionState<string>("audiolib:v2:cKind", "全部");
  const [cloudCategory, setCloudCategory] = useSessionState<string>("audiolib:v2:cCat", "全部");
  const [cloudMarket, setCloudMarket] = useSessionState<string>("audiolib:v2:cMarket", "all");
  const [cloudSort, setCloudSort] = useSessionState<string>("audiolib:v2:cSort", "newest");
  const [cloudPage, setCloudPage] = useState(1);
  const [cloudItems, setCloudItems] = useState<CloudAudioTrack[]>([]);
  const [cloudTotal, setCloudTotal] = useState(0);
  const [cloudTotalPages, setCloudTotalPages] = useState(1);
  const [cloudTotalCount, setCloudTotalCount] = useState(0);
  const [cloudDir, setCloudDir] = useState("");
  const [cloudLoading, setCloudLoading] = useState(false);
  const [cloudError, setCloudError] = useState<unknown>(null);
  const [pushingLocalId, setPushingLocalId] = useState<string>("");
  const [deletingCloudId, setDeletingCloudId] = useState<string>("");
  const [syncingDaily, setSyncingDaily] = useState(false);
  const [cloudZoneDragActive, setCloudZoneDragActive] = useState(false);
  const [batchDropUploading, setBatchDropUploading] = useState(false);
  const [playingLxId, setPlayingLxId] = useState<string>("");
  const cloudDragDepthRef = useRef(0);

  // Local / 26,942+ Library State
  const [localKind, setLocalKind] = useSessionState<string>("audiolib:kind", "全部");
  const [localCategory, setLocalCategory] = useSessionState<string>("audiolib:cat", "全部");
  const [localDurFilter, setLocalDurFilter] = useSessionState<string>("audiolib:dur", "all");
  const [localMinBpm, setLocalMinBpm] = useSessionState<string>("audiolib:minBpm", "");
  const [localPage, setLocalPage] = useState(1);
  const [localMeta, setLocalMeta] = useState<AudioLibraryMeta>({});
  const [localItems, setLocalItems] = useState<AudioLibraryItem[]>([]);
  const [localTotal, setLocalTotal] = useState(0);
  const [localTotalPages, setLocalTotalPages] = useState(1);
  const [localLoading, setLocalLoading] = useState(false);
  const [localError, setLocalError] = useState<unknown>(null);
  const [scanFolderPath, setScanFolderPath] = useSessionState<string>("audiolib:scanFolder", "");
  const [scanning, setScanning] = useState(false);

  // Upload to Cloud Modal State
  const [uploadOpen, setUploadOpen] = useState(false);
  const [uploadFile, setUploadFile] = useState<File | null>(null);
  const [uploadForm, setUploadForm] = useState<UploadDraftForm>(EMPTY_UPLOAD_FORM);
  const [uploading, setUploading] = useState(false);
  const [dragActive, setDragActive] = useState(false);
  const [pendingDropFiles, setPendingDropFiles] = useState<File[]>([]);
  const [pendingPushItem, setPendingPushItem] = useState<AudioLibraryItem | null>(null);
  const uploadInputRef = useRef<HTMLInputElement | null>(null);
  const audioScopeRef = useRef<HTMLDivElement | null>(null);
  // 空格 = 洛雪后台播放 / 暂停（不弹出洛雪窗口）
  useSpacePlayPause(audioScopeRef, () => {
    if (!inShell || !lxMusicControl("togglePlay")) toast.info("先点一首歌在洛雪中播放，之后可按空格暂停 / 继续");
  });

  // Active Audition Dock State
  const [activePlay, setActivePlay] = useState<ActivePlayItem | null>(null);
  const [playlist, setPlaylist] = useState<ActivePlayItem[]>([]);
  const [playToken, setPlayToken] = useState(0);
  const [isPlaying, setIsPlaying] = useState(false);
  const [cuePoints, setCuePoints] = useState<number[]>([]);

  // LX Music Native Companion State
  const [nativeCaps, setNativeCaps] = useState<NativeCapabilities | null>(() => getCachedNativeCapabilities());
  const [detectingNative, setDetectingNative] = useState(false);
  const [launchingLx, setLaunchingLx] = useState(false);
  const [pickingLx, setPickingLx] = useState(false);

  /* ==========================================================================
     Data Loaders
     ========================================================================== */

  const loadJianyingDrafts = useCallback(async (overrideRoot?: string) => {
    setJyLoading(true);
    try {
      const rootToUse = overrideRoot !== undefined ? overrideRoot : jyCustomRoot;
      const res = await api.get<JianyingDraftsResp>(
        `/api/v1/creation/audio-library/jianying/drafts${qs({ draftsRoot: rootToUse.trim() })}`,
        { skipAuthPrompt: true, skipLicensePrompt: true }
      );
      setJyResp(res || {});
      const list = res?.drafts || [];
      if (list.length > 0) {
        setSelectedDraftDir((prev) => {
          if (prev && list.some((d) => d.draftDir === prev)) return prev;
          return list[0].draftDir;
        });
      }
    } catch {
      /* keep prior state gracefully */
    } finally {
      setJyLoading(false);
    }
  }, [jyCustomRoot, setSelectedDraftDir]);

  const loadCloudLibrary = useCallback(
    async (opts?: { page?: number }) => {
      const targetPage = opts?.page ?? cloudPage;
      setCloudLoading(true);
      setCloudError(null);
      try {
        const res = await api.get<CloudAudioPageResp>(
          `/api/v1/creation/audio-library/cloud${qs({
            q: debouncedQuery.trim(),
            kind: cloudKind,
            category: cloudCategory,
            market: cloudMarket,
            sort: cloudSort,
            page: targetPage,
            pageSize: 40,
          })}`
        );
        setCloudItems(res.items || []);
        setCloudTotal(res.total ?? (res.items || []).length);
        setCloudTotalPages(Math.max(1, res.totalPages || 1));
        setCloudTotalCount(res.meta?.totalCount ?? res.total ?? 0);
        if (res.meta?.cloudDir) {
          setCloudDir(res.meta.cloudDir);
        }
      } catch (e) {
        setCloudError(e);
      } finally {
        setCloudLoading(false);
      }
    },
    [cloudCategory, cloudKind, cloudMarket, cloudPage, cloudSort, debouncedQuery]
  );

  const loadLocalLibrary = useCallback(
    async (opts?: { page?: number }) => {
      const targetPage = opts?.page ?? localPage;
      setLocalLoading(true);
      setLocalError(null);
      let minDuration: number | undefined;
      let maxDuration: number | undefined;
      if (localDurFilter === "short") maxDuration = 5;
      else if (localDurFilter === "sfx") maxDuration = 15;
      else if (localDurFilter === "bgm") minDuration = 15;
      else if (localDurFilter === "long") minDuration = 60;
      const bpmNum = Number(localMinBpm || 0);
      try {
        const res = await api.get<AudioLibraryPageResp>(
          `/api/v1/creation/audio-library/v2${qs({
            kind: localKind,
            category: localCategory,
            q: debouncedQuery.trim(),
            minDuration: minDuration ?? "",
            maxDuration: maxDuration ?? "",
            minBpm: bpmNum > 0 ? bpmNum : "",
            page: targetPage,
            pageSize: 50,
          })}`
        );
        const count = Number(res.meta?.totalCount ?? res.meta?.mountedIndexCount ?? res.total ?? (res.items || []).length);
        setLocalMeta(res.meta || {});
        setLocalItems(res.items || []);
        setLocalTotal(res.total ?? (res.items || []).length);
        setLocalTotalPages(Math.max(1, res.totalPages || 1));
        if (typeof res.meta?.cloudCount === "number") {
          setCloudTotalCount(res.meta.cloudCount);
        }
        return count;
      } catch (e) {
        setLocalError(e);
        return -1;
      } finally {
        setLocalLoading(false);
      }
    },
    [debouncedQuery, localCategory, localDurFilter, localKind, localMinBpm, localPage]
  );

  const refreshTrendingMatches = useCallback(async (items: TrendingMusicItem[]) => {
    if (!items.length) {
      setTrendMatches({});
      return;
    }
    try {
      const res = await api.post<{ matches?: Record<string, TrendingMatchEntry> }>(
        "/api/v1/creation/audio-library/match-trending",
        {
          items: items.map((m) => ({
            id: m.id,
            title: m.title,
            artist: m.artist,
            linkedDramas: m.linkedDramas || [],
          })),
        },
        { skipAuthPrompt: true, skipLicensePrompt: true }
      );
      setTrendMatches(res.matches || {});
    } catch {
      /* non-fatal */
    }
  }, []);

  const loadTrendingMusic = useCallback(async () => {
    setTrendLoading(true);
    setTrendError(null);
    try {
      const queryStr = qs({
        period: trendPeriod,
        market: trendMarket,
        mood: trendMood,
        q: debouncedQuery.trim(),
        limit: 100,
      });
      let res: TrendingMusicResp;
      try {
        res = await api.get<TrendingMusicResp>(`/api/v1/drama-intel/music${queryStr}`);
      } catch {
        res = await api.get<TrendingMusicResp>(`/api/v1/drama-intel/bgm${queryStr}`);
      }
      const list = res.items || [];
      setTrendItems(list);
      setTrendMeta({
        periodLabel: res.periodLabel,
        endDate: res.endDate,
        total: res.total ?? list.length,
      });
      void refreshTrendingMatches(list);
    } catch (e) {
      setTrendError(e);
    } finally {
      setTrendLoading(false);
    }
  }, [debouncedQuery, refreshTrendingMatches, trendMarket, trendMood, trendPeriod]);

  const [syncingCloudCatalog, setSyncingCloudCatalog] = useState(false);
  const autoCloudSyncTriedRef = useRef(false);

  const resolveOfficialCloudOrigin = useCallback(() => {
    const conn = useConn.getState();
    if (conn.mode === "remote" && conn.remoteUrl) {
      return conn.remoteUrl.replace(/\/+$/, "");
    }
    return DEFAULT_OFFICIAL_CLOUD_URL;
  }, []);

  const handleSyncCatalogFromCloud = useCallback(
    async (silent = false) => {
      if (syncingCloudCatalog) return;
      setSyncingCloudCatalog(true);
      try {
        const serverUrl = resolveOfficialCloudOrigin();
        const res = await api.post<{ ok?: boolean; syncedCount?: number }>(
          "/api/v1/creation/audio-library/sync-from-cloud",
          { serverUrl },
          { skipAuthPrompt: true, skipLicensePrompt: true }
        );
        const cnt = Number(res?.syncedCount || 0);
        if (cnt > 0) {
          if (!silent) toast.success(`已从官方云端同步 ${cnt.toLocaleString()} 首全套音乐音效库目录！`);
          await loadLocalLibrary({ page: 1 });
        } else if (!silent) {
          toast.info("已连接官方云端曲库（站长在服务器上传曲库目录后即可自动拉取全套曲目）");
        }
      } catch (e) {
        if (!silent) toast.warning("同步云端曲库索引暂不可用：" + errMsg(e));
      } finally {
        setSyncingCloudCatalog(false);
      }
    },
    [loadLocalLibrary, resolveOfficialCloudOrigin, syncingCloudCatalog]
  );

  // Initial mount: load Jianying drafts + bind cloud audio mirror + counts cleanly
  useEffect(() => {
    void loadJianyingDrafts();
    void loadCloudLibrary({ page: 1 });
    void api
      .put(
        "/api/v1/creation/audio-library/mirror-config",
        { officialServerUrl: resolveOfficialCloudOrigin(), autoSyncIndex: true },
        { skipAuthPrompt: true, skipLicensePrompt: true }
      )
      .catch(() => {});
    void loadLocalLibrary({ page: 1 }).then((cnt) => {
      if (!autoCloudSyncTriedRef.current && cnt === 0) {
        autoCloudSyncTriedRef.current = true;
        void handleSyncCatalogFromCloud(true);
      }
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // Reactive loaders per tab & filter
  useEffect(() => {
    void loadTrendingMusic();
  }, [loadTrendingMusic]);

  useEffect(() => {
    setCloudPage(1);
  }, [cloudKind, cloudCategory, cloudMarket, cloudSort, debouncedQuery]);

  useEffect(() => {
    void loadCloudLibrary();
  }, [loadCloudLibrary]);

  useEffect(() => {
    setLocalPage(1);
  }, [localKind, localCategory, localDurFilter, localMinBpm, debouncedQuery]);

  useEffect(() => {
    void loadLocalLibrary();
  }, [loadLocalLibrary]);

  // Load cue points when active track changes
  useEffect(() => {
    if (!activePlay?.id) {
      setCuePoints([]);
      return;
    }
    api
      .get<{ points?: number[] }>(`/api/v1/creation/audio-library/cues${qs({ trackId: activePlay.id })}`, {
        skipAuthPrompt: true,
        skipLicensePrompt: true,
      })
      .then((res) => setCuePoints(res.points || []))
      .catch(() => setCuePoints([]));
  }, [activePlay?.id]);

  // Native desktop capabilities listener (LX Music)
  const refreshNativeCaps = useCallback(
    async (silent = true) => {
      if (!inShell) return null;
      setDetectingNative(true);
      try {
        const res = await getNativeCapabilities();
        if (res) setNativeCaps(res);
        if (!silent) {
          toast.info(res?.lxMusicDetected ? "已检测到本机洛雪音乐" : "尚未挂载本地洛雪目录");
        }
        return res;
      } finally {
        setDetectingNative(false);
      }
    },
    [inShell]
  );

  useEffect(() => {
    if (!inShell) return;
    void refreshNativeCaps(true);
    const unsubCaps = onNativeCapabilities((next) => setNativeCaps(next));
    const unsubLaunch = onNativeAppLaunched((ev) => {
      if (ev.app !== "lx-music") return;
      setLaunchingLx(false);
      if (ev.ok) toast.success("已独立启动原版洛雪音乐桌面端");
      else if (ev.error) toast.warning(ev.error);
    });
    const unsubSources = onDesktopMessage("lx_music_sources_closed", () => {
      toast.info("洛雪 10 音源管理窗口已关闭");
    });
    return () => {
      unsubCaps();
      unsubLaunch();
      unsubSources();
    };
  }, [inShell, refreshNativeCaps]);

  /* ==========================================================================
     Playback & Queue Actions
     ========================================================================== */

  const startPlayback = useCallback((item: ActivePlayItem, queue: ActivePlayItem[]) => {
    setPlaylist(queue);
    setActivePlay(item);
    setPlayToken((t) => t + 1);
  }, []);

  const currentIdx = useMemo(() => {
    if (!activePlay) return -1;
    return playlist.findIndex((p) => p.id === activePlay.id && p.sourceType === activePlay.sourceType);
  }, [activePlay, playlist]);

  const handlePrevTrack = () => {
    if (currentIdx > 0) {
      setActivePlay(playlist[currentIdx - 1]);
      setPlayToken((t) => t + 1);
    }
  };

  const handleNextTrack = () => {
    if (currentIdx >= 0 && currentIdx < playlist.length - 1) {
      setActivePlay(playlist[currentIdx + 1]);
      setPlayToken((t) => t + 1);
    }
  };

  const handleAddCue = async (sec: number) => {
    if (!activePlay) return;
    const next = [...cuePoints, sec].sort((a, b) => a - b);
    setCuePoints(next);
    try {
      const res = await api.post<{ points?: number[] }>("/api/v1/creation/audio-library/cues", {
        trackId: activePlay.id,
        points: next,
      });
      if (res.points) setCuePoints(res.points);
      toast.success(`已添加 Cue 点 ${fmtDuration(sec)}`);
    } catch {
      /* keep local cue */
    }
  };

  const handleRemoveCue = async (idx: number) => {
    if (!activePlay) return;
    const next = cuePoints.filter((_, i) => i !== idx);
    setCuePoints(next);
    try {
      await api.post("/api/v1/creation/audio-library/cues", { trackId: activePlay.id, points: next });
    } catch {
      /* ignore */
    }
  };

  /* ==========================================================================
     Jianying Pro Direct Insertion & Fallback Copy
     ========================================================================== */

  const selectedDraft = useMemo(
    () => (jyResp.drafts || []).find((d) => d.draftDir === selectedDraftDir) || null,
    [jyResp.drafts, selectedDraftDir]
  );

  const handleInsertToJianying = async (
    sourceType: "cloud" | "local",
    trackId: string,
    title: string,
    fullPath?: string
  ) => {
    // 1. Primary path: TRUE direct insertion into selected Jianying draft!
    if (selectedDraftDir.trim()) {
      setInsertingTrackId(trackId);
      try {
        const res = await api.post<{
          ok?: boolean;
          draftName?: string;
          insertStartSec?: number;
          durationSec?: number;
          trackIndex?: number;
          createdNewTrack?: boolean;
        }>("/api/v1/creation/audio-library/jianying/insert", {
          sourceType,
          trackId,
          draftDir: selectedDraftDir.trim(),
          mode: jyInsertMode,
          insertAtSeconds: jyInsertMode === "at_time" ? Math.max(0, Number(jyInsertSec) || 0) : 0,
          volume: Math.max(0, Math.min(4, jyVolumePct / 100)),
          openJianying: jyAutoOpen,
          title,
        });
        toast.success(
          `已无损写入剪映草稿「${res.draftName || selectedDraft?.name || ""}」${
            res.createdNewTrack ? "（新建独立音轨）" : ""
          } · 起点 ${fmtDuration(res.insertStartSec || 0)}`
        );
        if (sourceType === "cloud") {
          void loadCloudLibrary();
        }
        void loadJianyingDrafts();
        return;
      } catch (e) {
        toast.error(errMsg(e));
        return;
      } finally {
        setInsertingTrackId("");
      }
    }

    // 2. Fallback: copy to designated material folder (local tracks)
    if (sourceType === "local" && fallbackCopyDir.trim()) {
      try {
        const res = await api.post<{ destPath?: string }>("/api/v1/creation/audio-library/copy-to-dir", {
          trackId,
          targetDir: fallbackCopyDir.trim(),
        });
        toast.success(`已复制到剪映素材目录：${res.destPath || fallbackCopyDir}`);
        return;
      } catch (e) {
        toast.error(errMsg(e));
        return;
      }
    }

    // 3. Fallback: copy path or prompt user to pick a Jianying draft
    if (fullPath) {
      await copyWithToast(fullPath, "未选剪映草稿，已复制音频路径（也可在顶部选择剪映草稿直接写入）");
    } else {
      setJySettingsOpen(true);
      toast.info("请先在顶部或设置中选择目标剪映草稿，即可一键写入音轨");
    }
  };

  const handleLaunchJianying = async () => {
    try {
      const res = await api.post<{ message?: string }>("/api/v1/creation/audio-library/jianying/launch", {});
      toast.success(res.message || "已启动剪映专业版");
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  /* ==========================================================================
     Cloud Upload, Push Local, Download & Delete
     ========================================================================== */

  const openUploadModal = (prefill?: Partial<UploadDraftForm>) => {
    setUploadFile(null);
    setUploadForm({
      ...EMPTY_UPLOAD_FORM,
      ...prefill,
    });
    setUploadOpen(true);
  };

  const handlePickUploadFile = (file: File | null) => {
    if (!file) return;
    if (file.size > 50 * 1024 * 1024) {
      toast.error("单个音频文件上限为 50MB");
      return;
    }
    setUploadFile(file);
    setUploadForm((prev) => {
      if (prev.title.trim()) return prev;
      const base = file.name.replace(/\.[^.]+$/, "");
      return { ...prev, title: base };
    });
  };

  const handleDropUpload = (e: DragEvent<HTMLDivElement>) => {
    e.preventDefault();
    setDragActive(false);
    const f = e.dataTransfer.files?.[0];
    if (f) handlePickUploadFile(f);
  };

  const handleSubmitCloudUpload = async () => {
    if (!uploadFile) {
      toast.warning("请先选择或拖入要上传的音频文件（.mp3 / .wav / .m4a / .flac / .ogg / .aac）");
      return;
    }
    if (!uploadForm.visibility) {
      toast.warning("请先选择「上传后是否共享给所有人」（共享给所有人 / 仅自己私密保存 / 仅团队共享）");
      return;
    }
    setUploading(true);
    try {
      const fd = new FormData();
      fd.append("file", uploadFile);
      fd.append("title", uploadForm.title.trim() || uploadFile.name.replace(/\.[^.]+$/, ""));
      fd.append("artist", uploadForm.artist.trim());
      fd.append("kind", uploadForm.kind);
      fd.append("category", uploadForm.category);
      fd.append("market", uploadForm.market);
      fd.append("dramaRef", uploadForm.dramaRef.trim());
      fd.append("visibility", uploadForm.visibility);
      if (uploadForm.bpm.trim()) fd.append("bpm", uploadForm.bpm.trim());
      if (uploadForm.tags.trim()) fd.append("tags", uploadForm.tags.trim());

      const res = await api.post<{ ok?: boolean; deduplicated?: boolean; message?: string; track?: CloudAudioTrack }>(
        `/api/v1/creation/audio-library/cloud/upload?visibility=${encodeURIComponent(uploadForm.visibility)}`,
        fd
      );
      const visTip =
        uploadForm.visibility === "local"
          ? "（仅自己私密保存）"
          : uploadForm.visibility === "team"
            ? "（仅团队共享）"
            : "（已共享给所有人）";
      toast.success((res.message || "音频已上传入库") + visTip);
      setUploadOpen(false);
      setUploadFile(null);
      await loadCloudLibrary({ page: 1 });
      if (trendItems.length > 0) {
        void refreshTrendingMatches(trendItems);
      }
      if (res.track) {
        const pItem = cloudTrackToPlayItem(res.track);
        startPlayback(pItem, [pItem, ...cloudItems.map(cloudTrackToPlayItem)]);
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setUploading(false);
    }
  };

  const handlePushLocalToCloud = (it: AudioLibraryItem) => {
    setPendingPushItem(it);
  };

  const executePushLocalToCloud = async (chosenVisibility: AudioUploadVisibility) => {
    const it = pendingPushItem;
    if (!it) return;
    setPushingLocalId(it.id);
    try {
      const res = await api.post<{ message?: string; track?: CloudAudioTrack }>(
        "/api/v1/creation/audio-library/cloud/push-local",
        {
          trackId: it.id,
          title: it.name,
          kind: it.kind === "音效" ? "音效" : "音乐",
          category: it.category,
          bpm: it.bpm || 0,
          visibility: chosenVisibility,
        }
      );
      const visTip =
        chosenVisibility === "local"
          ? "（仅自己私密保存）"
          : chosenVisibility === "team"
            ? "（仅团队共享）"
            : "（已共享给所有人）";
      toast.success((res.message || `「${it.name}」已入库`) + visTip);
      setPendingPushItem(null);
      await loadCloudLibrary({ page: 1 });
      if (trendItems.length > 0) {
        void refreshTrendingMatches(trendItems);
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setPushingLocalId("");
    }
  };

  const handleDownloadCloudTrack = async (tr: CloudAudioTrack) => {
    try {
      await downloadFile(
        tr.downloadUrl,
        `${safeName(tr.title, "audio")}.${(tr.extension || "mp3").toLowerCase()}`
      );
      toast.success(`已开始下载「${tr.title}」`);
      // Refresh download count smoothly
      window.setTimeout(() => void loadCloudLibrary(), 400);
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const handleDeleteCloudTrack = async (tr: CloudAudioTrack) => {
    if (!window.confirm(`确定从云端共享曲库中删除「${tr.title}」吗？此操作不可撤销。`)) return;
    setDeletingCloudId(tr.id);
    try {
      await api.del(`/api/v1/creation/audio-library/cloud/${tr.id}`);
      toast.success(`已删除云端音轨「${tr.title}」`);
      await loadCloudLibrary();
      if (trendItems.length > 0) {
        void refreshTrendingMatches(trendItems);
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setDeletingCloudId("");
    }
  };

  const handleDownloadActive = async () => {
    if (!activePlay) return;
    if (activePlay.sourceType === "cloud" && activePlay.downloadUrl) {
      try {
        await downloadFile(activePlay.downloadUrl, activePlay.downloadName);
        toast.success(`已开始下载「${activePlay.title}」`);
        window.setTimeout(() => void loadCloudLibrary(), 400);
      } catch (e) {
        toast.error(errMsg(e));
      }
      return;
    }
    try {
      await downloadFile(activePlay.streamUrl, activePlay.downloadName);
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  /* ==========================================================================
     Daily Curated Sync to Server, Full-Zone Drag-Drop Upload & LX Music Play
     ========================================================================== */

  const handleSyncDailyCurated = async () => {
    setSyncingDaily(true);
    try {
      const res = await api.post<DailyCuratedSyncResp>("/api/v1/creation/audio-library/cloud/sync-daily", {
        maxTracks: 8,
      });
      const r = res?.result;
      if (r?.cloudDir) {
        setCloudDir(r.cloudDir);
      }
      const added = r?.addedCount ?? 0;
      const skipped = r?.skippedCount ?? 0;
      const failed = r?.failedCount ?? 0;
      if (added > 0) {
        toast.success(`已拉取每日精品音乐到服务器：新增 ${added} 首${skipped > 0 ? `，去重跳过 ${skipped} 首` : ""}`);
      } else if (skipped > 0) {
        toast.info(`今日每日精品音乐已全部入库（去重跳过 ${skipped} 首，全员可直接试听下载）`);
      } else if (failed > 0) {
        toast.warning(`拉取每日精品音乐完成，但有 ${failed} 首拉取失败，请检查服务器网络`);
      } else {
        toast.info("已完成每日精品音乐同步检查");
      }
      await loadCloudLibrary({ page: 1 });
      if (trendItems.length > 0) {
        void refreshTrendingMatches(trendItems);
      }
      setActiveTab("cloud");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSyncingDaily(false);
    }
  };

  const handleCloudZoneDragEnter = (e: DragEvent<HTMLDivElement>) => {
    if (!e.dataTransfer.types.includes("Files")) return;
    e.preventDefault();
    e.stopPropagation();
    cloudDragDepthRef.current += 1;
    setCloudZoneDragActive(true);
  };

  const handleCloudZoneDragOver = (e: DragEvent<HTMLDivElement>) => {
    if (!e.dataTransfer.types.includes("Files")) return;
    e.preventDefault();
    e.stopPropagation();
    e.dataTransfer.dropEffect = "copy";
    if (!cloudZoneDragActive) setCloudZoneDragActive(true);
  };

  const handleCloudZoneDragLeave = (e: DragEvent<HTMLDivElement>) => {
    if (!e.dataTransfer.types.includes("Files")) return;
    e.preventDefault();
    e.stopPropagation();
    cloudDragDepthRef.current = Math.max(0, cloudDragDepthRef.current - 1);
    if (cloudDragDepthRef.current === 0) {
      setCloudZoneDragActive(false);
    }
  };

  const handleCloudZoneDrop = (e: DragEvent<HTMLDivElement>) => {
    if (!e.dataTransfer.types.includes("Files")) return;
    e.preventDefault();
    e.stopPropagation();
    cloudDragDepthRef.current = 0;
    setCloudZoneDragActive(false);

    const droppedFiles = Array.from(e.dataTransfer.files || []);
    if (droppedFiles.length === 0) return;

    const validAudio = droppedFiles.filter(
      (f) => ACCEPTED_AUDIO_EXT_RE.test(f.name) || String(f.type || "").startsWith("audio/")
    );
    if (validAudio.length === 0) {
      toast.warning("请拖入音频文件（支持 .mp3 / .wav / .m4a / .flac / .ogg / .aac）");
      return;
    }
    setPendingDropFiles(validAudio);
  };

  const executeBatchDropUpload = async (chosenVisibility: AudioUploadVisibility) => {
    const validAudio = pendingDropFiles;
    if (!validAudio.length) return;

    setBatchDropUploading(true);
    let uploadedCount = 0;
    let dedupCount = 0;
    let failedCount = 0;
    let lastUploadedTrack: CloudAudioTrack | null = null;

    try {
      for (const file of validAudio) {
        if (file.size > 50 * 1024 * 1024) {
          failedCount += 1;
          toast.warning(`「${file.name}」超过 50MB 上限，已跳过`);
          continue;
        }
        try {
          const fd = new FormData();
          fd.append("file", file);
          fd.append("title", file.name.replace(/\.[^.]+$/, ""));
          fd.append("kind", cloudKind === "音效" ? "音效" : "音乐");
          fd.append("category", cloudCategory !== "全部" ? cloudCategory : "逆袭高燃");
          fd.append("market", cloudMarket !== "all" ? cloudMarket : "domestic");
          fd.append("visibility", chosenVisibility);
          const res = await api.post<{ ok?: boolean; deduplicated?: boolean; track?: CloudAudioTrack }>(
            `/api/v1/creation/audio-library/cloud/upload?visibility=${encodeURIComponent(chosenVisibility)}`,
            fd
          );
          if (res.deduplicated) dedupCount += 1;
          else uploadedCount += 1;
          if (res.track) lastUploadedTrack = res.track;
        } catch {
          failedCount += 1;
        }
      }

      const visTip =
        chosenVisibility === "local"
          ? "（仅自己私密保存）"
          : chosenVisibility === "team"
            ? "（仅团队共享）"
            : "（已共享给所有人）";

      if (uploadedCount > 0 || dedupCount > 0) {
        toast.success(
          `上传完成${visTip}：成功入库 ${uploadedCount} 首${dedupCount > 0 ? `，秒传去重 ${dedupCount} 首` : ""}${failedCount > 0 ? `，失败 ${failedCount} 首` : ""}`
        );
        setPendingDropFiles([]);
        await loadCloudLibrary({ page: 1 });
        if (trendItems.length > 0) {
          void refreshTrendingMatches(trendItems);
        }
        if (lastUploadedTrack && validAudio.length === 1) {
          const pItem = cloudTrackToPlayItem(lastUploadedTrack);
          startPlayback(pItem, [pItem, ...cloudItems.map(cloudTrackToPlayItem)]);
        }
      } else if (failedCount > 0) {
        toast.error(`拖拽上传失败（${failedCount} 个文件未能入库）`);
      }
    } finally {
      setBatchDropUploading(false);
    }
  };

  const invokeLxWithQuery = (query?: string, title?: string, artist?: string): boolean => {
    if (!inShell) return false;
    try {
      return Boolean(openLxMusic(query, title, artist));
    } catch {
      return false;
    }
  };

  const handlePlayInLxMusic = async (
    title: string,
    artist?: string,
    trackKey?: string,
    matchedPlayItem?: ActivePlayItem | null,
    matchedQueue?: ActivePlayItem[]
  ) => {
    const key = trackKey || title;
    const query = `${title} ${artist || ""}`.trim();

    // 1. 若花花曲库已收录该曲目（streamV2Url / cloud streamUrl），零延迟立即在内置播放器开播！
    if (matchedPlayItem) {
      startPlayback(matchedPlayItem, matchedQueue && matchedQueue.length > 0 ? matchedQueue : [matchedPlayItem]);
    }

    // 2. 桌面壳内立即带参数调用 openLxMusic(query, title, artist)，单实例直达洛雪搜索并播放该曲目！
    const desktopLaunched = invokeLxWithQuery(query, title, artist || "");

    setPlayingLxId(key);
    try {
      const res = await api.post<LxMusicPlayResp>(
        "/api/v1/ecosystem/lx-music/play",
        {
          title,
          artist: artist || "",
          query,
          skipLaunch: desktopLaunched,
        },
        { skipLicensePrompt: true }
      );
      const r = res?.result;
      if (r?.message) {
        toast.success(r.message);
      } else {
        toast.success(`正在播放「${title}」${desktopLaunched ? " · 已同步直连洛雪音乐" : ""}`);
      }
      // 仅当曲库未命中完整音轨时，使用在线 previewUrl 放入内置播放器试听
      if (!matchedPlayItem && r?.previewUrl) {
        const previewItem: ActivePlayItem = {
          sourceType: "local",
          id: `lx_preview_${key}`,
          title: r.matchedTrack || title,
          subtitle: `${r.matchedArtist || artist || "洛雪/在线试听"} · 在线预览`,
          sourceLabel: "🎵 洛雪联动试听",
          streamUrl: r.previewUrl,
          downloadName: `${safeName(r.matchedTrack || title, "lx_preview")}.m4a`,
        };
        startPlayback(previewItem, [previewItem]);
      }
    } catch (e) {
      if (!matchedPlayItem && !desktopLaunched) {
        toast.error(errMsg(e));
      }
    } finally {
      setPlayingLxId("");
    }
  };

  /* ==========================================================================
     Trending Collect & Local Folder Scan & LX Music
     ========================================================================== */

  const handleTriggerTrendCollect = async () => {
    setCollectingTrend(true);
    try {
      try {
        await api.post("/api/v1/drama-intel/scheduler/run-now", { trigger: "audio_library" });
      } catch {
        await api.post("/api/v1/drama-intel/collect", {});
      }
      toast.success("已刷新最新海内/海外短剧热门音乐榜单");
      await loadTrendingMusic();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setCollectingTrend(false);
    }
  };

  const handleScanLocalFolder = async () => {
    if (!scanFolderPath.trim()) {
      toast.warning("请先通过路径选择器选择一个本地音效/音乐文件夹");
      return;
    }
    setScanning(true);
    try {
      const res = await api.post<{ addedCount?: number }>("/api/v1/creation/audio-library/scan-folder", {
        folderPath: scanFolderPath.trim(),
      });
      toast.success(`已扫描并导入 ${res.addedCount || 0} 个本地真实音频文件`);
      await loadLocalLibrary({ page: 1 });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setScanning(false);
    }
  };

  const handleReloadLocalIndex = async () => {
    try {
      await api.post("/api/v1/creation/audio-library/reload", {});
      toast.success("已重新加载本地音频索引");
      await loadLocalLibrary({ page: 1 });
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const handleOpenFolder = async (it: AudioLibraryItem) => {
    if (!it.fullPath) {
      toast.warning("该条音频缺少本机/共享盘路径");
      return;
    }
    if (inShell) {
      const res = await openInExplorer(it.fullPath, true);
      if (!res.ok && res.error) toast.warning(res.error);
      return;
    }
    await copyWithToast(it.fullPath, "浏览器模式已复制音频完整路径");
  };

  const handleLaunchLx = async (searchHint?: string) => {
    const query = (searchHint || globalQuery || "").trim();
    if (query) {
      await copyText(query);
    }
    if (inShell) {
      setLaunchingLx(true);
      if (!invokeLxWithQuery(query || undefined)) {
        setLaunchingLx(false);
        toast.warning("未能与桌面壳通信");
        return;
      }
      toast.success(query ? `已直连洛雪音乐搜索播放「${query}」` : "已唤起洛雪音乐");
      window.setTimeout(() => setLaunchingLx(false), 1800);
      return;
    }
    if (localMeta.localMode) {
      setLaunchingLx(true);
      try {
        const res = await api.post<{ message?: string }>("/api/v1/creation/audio-library/launch-lxmusic", {
          query,
        });
        toast.success(
          query
            ? `已直连洛雪搜索「${query}」· ${res.message || "已唤起洛雪音乐"}`
            : res.message || "已唤起洛雪音乐"
        );
      } catch (e) {
        toast.error(errMsg(e));
      } finally {
        setLaunchingLx(false);
      }
      return;
    }
    toast.info(
      query
        ? `已复制歌名「${query}」，请在花花桌面端启动洛雪音乐直接播放`
        : "请在花花桌面端独立启动原版洛雪音乐"
    );
  };

  const handlePickLxFolder = async () => {
    if (!inShell) {
      toast.info("请在花花桌面端挂载本地洛雪目录");
      return;
    }
    setPickingLx(true);
    try {
      const res = await pickRuntimeFolder("lx-music");
      if (res.cancelled) return;
      if (!res.ok) {
        toast.error(res.error || "未找到 lx-music-desktop.exe");
        return;
      }
      if (res.path) {
        api
          .post(
            "/api/v1/runtimes/link",
            { component: "lx-music", path: res.path },
            { skipAuthPrompt: true, skipLicensePrompt: true }
          )
          .catch(() => null);
      }
      toast.success(`已挂载洛雪音乐目录：${res.path || ""}`);
      await refreshNativeCaps(true);
    } finally {
      setPickingLx(false);
    }
  };

  /* ==========================================================================
     Derived View Models
     ========================================================================== */

  const activeWaveformTrack: WaveformTrack | null = useMemo(() => {
    if (!activePlay) return null;
    return {
      id: activePlay.id,
      title: activePlay.title,
      subtitle: activePlay.subtitle,
      sourceLabel: activePlay.sourceLabel,
      streamUrl: activePlay.streamUrl,
      downloadUrl: activePlay.downloadUrl,
      downloadName: activePlay.downloadName,
      waveformData: activePlay.waveformData,
      durationSec: activePlay.durationSec,
      fileSizeBytes: activePlay.fileSizeBytes,
    };
  }, [activePlay]);

  const localCats = localMeta.categories?.length ? localMeta.categories : FALLBACK_LOCAL_CATS;
  const localKinds = localMeta.kinds?.length ? localMeta.kinds : FALLBACK_LOCAL_KINDS;
  const totalLocalIndexed = localMeta.totalCount ?? localMeta.mountedIndexCount ?? 0;
  const lxDetected = Boolean(nativeCaps?.lxMusicDetected);
  const jyDraftOptions = useMemo(() => {
    const drafts = jyResp.drafts || [];
    if (drafts.length === 0) {
      return [{ value: "", label: jyResp.localMode === false ? "云端模式（请下载后导入剪映）" : "未发现剪映草稿（点击右侧设置指定目录）" }];
    }
    return drafts.map((d) => {
      const dur = d.durationSec > 0 ? fmtDuration(d.durationSec) : "0:00";
      const enc = d.hasEncryptedMeta ? " [加密]" : "";
      const trk = d.audioTrackCount > 0 ? ` · ${d.audioTrackCount}音轨` : "";
      return {
        value: d.draftDir,
        label: `${d.name}${enc} (${dur}${trk})`,
      };
    });
  }, [jyResp.drafts, jyResp.localMode]);

  const matchedTrendingQueue = useMemo(() => {
    const q: ActivePlayItem[] = [];
    for (const m of trendItems) {
      const hit = trendMatches[m.id];
      if (hit?.matched && hit.cloudTrack) q.push(cloudTrackToPlayItem(hit.cloudTrack));
      else if (hit?.matched && hit.localTrack) q.push(localTrackToPlayItem(hit.localTrack));
    }
    return q;
  }, [trendItems, trendMatches]);

  /* ==========================================================================
     Render
     ========================================================================== */

  return (
    <Page width="flush">
      <div className={al.audioWorkspace} ref={audioScopeRef}>
        {/* ====================================================================
            1. 顶部固定区（flex: 0 0 auto）：精简标题 + 剪映直连条 + 搜索上传 + 4 大 Tab
           ==================================================================== */}
        <div className={al.topFixed}>
          <div className={al.compactHeader}>
            <div className={al.headerTitleGroup}>
              <div className={al.headerIcon}>
                <tool.Icon />
              </div>
              <div className={al.headerTextCol}>
                <div className={al.headerTitleRow}>
                  <h1 className={al.headerTitle}>{tool.name}</h1>
                </div>
                <div className={al.headerSub}>
                  云端全员共享曲库 + 海内/海外爆款短剧热曲汇总 + 无损直连剪映草稿音轨 + HTTP 206 极速试听
                </div>
              </div>
            </div>
            <div className={al.headerBadges}>
              <Badge
                tone="accent"
                icon={<Server size={12} />}
                title={cloudDir ? `服务器共享存储路径：${cloudDir}` : "全员共享存储在服务器上的云端音频库"}
              >
                服务器共享云端曲库 · {cloudTotalCount.toLocaleString()} 首
              </Badge>
              <Badge tone={localMeta.smbOffline ? "warning" : "success"} icon={<Headphones size={12} />}>
                索引库 {totalLocalIndexed.toLocaleString()} 首
                {localMeta.smbOffline
                  ? "（共享盘离线·云端可用）"
                  : localMeta.activeSmbHost === "192.168.110.220"
                    ? "（容灾.220）"
                    : ""}
              </Badge>
            </div>
          </div>

          {/* 顶部剪映 Pro 直连状态条 */}
          <div className={al.jyBar}>
            <div className={al.jyLeft}>
              <span className={al.jyBrand}>
                <span className={al.jyIcon}>
                  <Scissors size={14} />
                </span>
                <span className={selectedDraft ? al.dotOnline : al.dotOffline} />
                <span>剪映直连</span>
              </span>

              <div className={al.jySelectWrap}>
                <Select
                  size="sm"
                  value={selectedDraftDir}
                  onChange={(e) => setSelectedDraftDir(e.target.value)}
                  options={jyDraftOptions}
                  disabled={(jyResp.drafts || []).length === 0}
                />
              </div>

              {selectedDraft && (
                <Badge tone={selectedDraft.hasEncryptedMeta ? (jyResp.canCrypto ? "info" : "warning") : "success"}>
                  {selectedDraft.hasEncryptedMeta
                    ? jyResp.canCrypto
                      ? "加密草稿·无损适配"
                      : "加密草稿"
                    : "无损直写就绪"}
                </Badge>
              )}
            </div>

            <div className={al.jyRight}>
              <Segmented
                value={jyInsertMode}
                onChange={setJyInsertMode}
                items={[
                  { value: "append_end", label: "追加末尾" },
                  { value: "at_time", label: "指定时间" },
                ]}
              />
              {jyInsertMode === "at_time" && (
                <Input
                  size="sm"
                  type="number"
                  min={0}
                  step={0.5}
                  value={jyInsertSec}
                  onChange={(e) => setJyInsertSec(e.target.value)}
                  placeholder="秒"
                  className={al.jyTimeInput}
                  title="插入起始时间（秒）"
                />
              )}
              <IconButton
                size="sm"
                variant="outline"
                label="刷新剪映草稿列表"
                disabled={jyLoading}
                onClick={() => void loadJianyingDrafts()}
              >
                <RefreshCw size={14} />
              </IconButton>
              <Button size="sm" variant="soft" icon={<Settings2 size={13} />} onClick={() => setJySettingsOpen(true)}>
                草稿设置
              </Button>
              {jyResp.jianyingInstalled && (
                <Button size="sm" variant="ghost" icon={<ExternalLink size={13} />} onClick={() => void handleLaunchJianying()}>
                  打开剪映
                </Button>
              )}
            </div>
          </div>

          {/* 宽敞全局搜索 + 核心拉取/上传/扫描/洛雪操作 */}
          <div className={al.searchBar}>
            <div className={al.searchInputWrap}>
              <SearchInput
                size="sm"
                value={globalQuery}
                onChange={setGlobalQuery}
                placeholder="搜歌名、情绪卡点、海内/海外热播短剧名、音效词（支持多词空格分词，如：逆袭 战鼓 / 刀剑）…"
              />
            </div>
            <div className={al.searchActions}>
              <Button
                size="sm"
                variant="primary"
                icon={<CloudDownload size={14} />}
                loading={syncingDaily}
                onClick={() => void handleSyncDailyCurated()}
              >
                一键拉取每日精品音乐到服务器
              </Button>
              <Button size="sm" variant="soft" icon={<CloudUpload size={14} />} onClick={() => openUploadModal()}>
                上传分享到云端
              </Button>
              <Button size="sm" icon={<FolderPlus size={14} />} onClick={() => setActiveTab("local")}>
                扫描本地目录
              </Button>
              <Button size="sm" icon={<Music size={14} />} loading={launchingLx} onClick={() => void handleLaunchLx()}>
                洛雪音乐
              </Button>
            </div>
          </div>

          {/* 4 大清晰主标签页 */}
          <Tabs<MainTab>
            className={al.topTabs}
            value={activeTab}
            onChange={setActiveTab}
            items={[
              {
                value: "trending",
                label: "爆款热歌榜",
                icon: <Flame size={14} />,
                count: trendItems.length || undefined,
              },
              {
                value: "cloud",
                label: "云端共享曲库",
                icon: <Cloud size={14} />,
                count: cloudTotalCount,
              },
              {
                value: "all",
                label: "全部音效与配乐",
                icon: <Headphones size={14} />,
                count: totalLocalIndexed > 0 ? totalLocalIndexed.toLocaleString() : undefined,
              },
              {
                value: "local",
                label: "本地扫描与目录",
                icon: <FolderOpen size={14} />,
              },
            ]}
          />
        </div>

        {/* ====================================================================
            2. 中间唯一滚动区（flex: 1 1 auto; min-height: 0; overflow-y: auto）
           ==================================================================== */}
        <div className={al.middleScroll}>
          {/* TAB 1: 🔥 爆款热歌榜（点击任意歌曲即刻试听 & 一键直连洛雪播放） */}
          {activeTab === "trending" && (
        <div className="hh-col hh-gap-3">
          <div className={al.trendingBanner}>
            <div className={al.trendingSummary}>
              <Segmented<TrendingMarket>
                value={trendMarket}
                onChange={setTrendMarket}
                items={[
                  { value: "all", label: "全部热门" },
                  { value: "domestic", label: "🇨🇳 国内短剧热曲" },
                  { value: "overseas", label: "🌍 海外短剧爆款音乐" },
                ]}
              />
              <Segmented<TrendingPeriod>
                value={trendPeriod}
                onChange={setTrendPeriod}
                items={[
                  { value: "daily", label: "今日热榜" },
                  { value: "weekly", label: "本周汇总" },
                  { value: "monthly", label: "本月汇总" },
                ]}
              />
            </div>

            <div className="hh-row-wrap hh-gap-2">
              {trendMeta.endDate && (
                <span className="hh-xs hh-muted">
                  榜单周期：{trendMeta.periodLabel || "日榜"} · 更新至 {trendMeta.endDate}
                </span>
              )}
              <Button
                size="sm"
                variant="soft"
                icon={<RefreshCw size={13} />}
                loading={collectingTrend}
                onClick={() => void handleTriggerTrendCollect()}
              >
                立即采集刷新
              </Button>
            </div>
          </div>

          {/* Mood Filter Chips */}
          <div className={al.filterStrip}>
            <span className="hh-xs hh-muted">情绪卡点：</span>
            <div className={al.chipGroup}>
              {TRENDING_MOODS.map((m) => (
                <Tag key={m.value || "all"} active={trendMood === m.value} onClick={() => setTrendMood(m.value)}>
                  {m.label}
                </Tag>
              ))}
            </div>
            <span className={al.spacer} />
            <span className="hh-xs hh-subtle">
              共汇总 {trendItems.length} 首爆款剧集音乐 · 单击任意卡片即刻试听并直连洛雪播放
            </span>
          </div>

          {trendLoading && trendItems.length === 0 ? (
            <Panel>
              <LoadingBlock rows={6} />
            </Panel>
          ) : trendError ? (
            <Panel>
              <ErrorState error={trendError} onRetry={() => void loadTrendingMusic()} />
            </Panel>
          ) : trendItems.length === 0 ? (
            <Panel>
              <EmptyState
                cat
                compact
                title="当前筛选条件下暂无热门短剧音乐"
                description="尝试切换市场、周期或清空顶部搜索关键词，也可以点击「立即采集刷新」获取最新榜单"
              />
            </Panel>
          ) : (
            <div className={al.trendingGrid}>
              {trendItems.map((m) => {
                const match = trendMatches[m.id];
                const isCloudHit = Boolean(match?.matched && match.cloudTrack);
                const isLocalHit = Boolean(match?.matched && !match.cloudTrack && match.localTrack);
                const matchedPlayItem = isCloudHit && match?.cloudTrack
                  ? cloudTrackToPlayItem(match.cloudTrack)
                  : isLocalHit && match?.localTrack
                    ? localTrackToPlayItem(match.localTrack)
                    : null;
                const isCardActive = Boolean(
                  (matchedPlayItem && activePlay?.id === matchedPlayItem.id) ||
                    activePlay?.id === `lx_preview_${m.id}`
                );
                const rankCls =
                  m.rank === 1 ? al.rank1 : m.rank === 2 ? al.rank2 : m.rank === 3 ? al.rank3 : "";

                return (
                  <div
                    key={m.id}
                    draggable={Boolean(matchedPlayItem)}
                    onClick={() =>
                      void handlePlayInLxMusic(m.title, m.artist, m.id, matchedPlayItem, matchedTrendingQueue)
                    }
                    onDragStart={(e) => {
                      if (!matchedPlayItem) return;
                      setAudioTrackDragData(e, {
                        id: matchedPlayItem.id,
                        sourceType: matchedPlayItem.sourceType,
                        title: matchedPlayItem.title,
                        artist: m.artist,
                        kind: "音乐",
                        category: m.moodLabel || "热剧同款",
                        extension: (matchedPlayItem.downloadName.split(".").pop() || "mp3").toLowerCase(),
                        durationSeconds: matchedPlayItem.durationSec || m.durationSec,
                        downloadUrl: matchedPlayItem.downloadUrl || matchedPlayItem.streamUrl,
                        streamUrl: matchedPlayItem.streamUrl,
                        fullPath: matchedPlayItem.fullPath,
                      });
                    }}
                    style={{ cursor: "pointer" }}
                    title="单击立即试听并直连洛雪播放；已收录曲目可按住直接拖入剪映或桌面"
                    className={`${al.trendCard} ${isCardActive ? al.trendCardActive : ""} ${matchedPlayItem ? al.dragRow : ""}`}
                  >
                    <div className={al.trendHead}>
                      {matchedPlayItem && (
                        <span className={al.dragHandle} title="拖拽音频到剪映或桌面文件夹">
                          <GripVertical size={14} />
                        </span>
                      )}
                      <span className={`${al.rankBadge} ${rankCls}`}>#{m.rank}</span>

                      <div className={al.trendTitleBox}>
                        <div className={al.trendTitleRow}>
                          <span className={al.trendTitle} title={m.title}>
                            {m.title}
                          </span>
                          <Badge tone={m.market === "overseas" ? "info" : "accent"}>
                            {m.market === "overseas" ? "🌍 海外" : "🇨🇳 国内"}
                          </Badge>
                          {m.isNew && <Badge tone="danger">新上榜</Badge>}
                          {!m.isNew && m.rankDelta > 0 && <Badge tone="success">↑{m.rankDelta}</Badge>}
                        </div>
                        <div className={al.trendArtist}>
                          <span>{m.artist || "热门剧集配乐"}</span>
                          <span>·</span>
                          <span>{m.sourcePlatform}</span>
                          {m.moodLabel && (
                            <>
                              <span>·</span>
                              <Badge tone="neutral">{m.moodLabel}</Badge>
                            </>
                          )}
                          {m.commercialSafe && (
                            <span
                              className="hh-xs"
                              style={{ color: "var(--success-text)", display: "inline-flex", alignItems: "center", gap: 3 }}
                            >
                              <ShieldCheck size={12} /> 可商用
                            </span>
                          )}
                        </div>
                      </div>

                      <div className={al.heatBox}>
                        <span className={al.heatNum}>{m.heatDisplay || `${m.heatScore.toFixed(1)}W`}</span>
                        <span className={m.growthPct >= 0 ? al.growthUp : al.growthDown}>
                          {m.growthPct >= 0 ? `+${m.growthPct.toFixed(1)}%` : `${m.growthPct.toFixed(1)}%`}
                        </span>
                      </div>
                    </div>

                    {/* Linked Hot Dramas */}
                    {m.linkedDramas && m.linkedDramas.length > 0 && (
                      <div className={al.dramaRow}>
                        <span className="hh-xs hh-subtle" style={{ display: "inline-flex", alignItems: "center", gap: 3 }}>
                          <Film size={12} /> 关联热剧：
                        </span>
                        {m.linkedDramas.slice(0, 3).map((d, idx) => (
                          <span key={`${d}_${idx}`} className={al.dramaChip}>
                            《{d}》
                          </span>
                        ))}
                      </div>
                    )}

                    {/* Beat Drop & BPM Callout */}
                    <div className={al.dropCallout}>
                      <span className={al.dropHintText}>
                        <Zap size={13} />
                        <span>{m.dropHookHint || (m.plotScenes || []).join(" / ") || "适合高潮卡点与情绪转场"}</span>
                      </span>
                      <span className={al.bpmPill}>
                        {m.bpm > 0 ? `${m.bpm} BPM` : ""}
                        {m.bpm > 0 && m.durationSec > 0 ? " · " : ""}
                        {m.durationSec > 0 ? fmtDuration(m.durationSec) : ""}
                      </span>
                    </div>

                    {/* Smart Linked Footer */}
                    <div className={al.trendFoot} onClick={(e) => e.stopPropagation()}>
                      {matchedPlayItem ? (
                        <Badge tone="success" icon={<CheckCircle2 size={12} />}>
                          {isCloudHit ? "曲库已收录 · 秒播可拖拽" : "本地库已收录 · 秒播可拖拽"}
                        </Badge>
                      ) : (
                        <span className="hh-xs hh-subtle">单击即听 · 一键拉起洛雪直播全曲</span>
                      )}

                      <div className={al.trendActions}>
                        <Button
                          size="sm"
                          variant="primary"
                          icon={<Play size={12} />}
                          loading={playingLxId === m.id}
                          onClick={() =>
                            void handlePlayInLxMusic(m.title, m.artist, m.id, matchedPlayItem, matchedTrendingQueue)
                          }
                        >
                          立即听歌
                        </Button>
                        <Button
                          size="sm"
                          variant="soft"
                          icon={<Music size={12} />}
                          loading={playingLxId === m.id}
                          onClick={() =>
                            void handlePlayInLxMusic(m.title, m.artist, m.id, matchedPlayItem, matchedTrendingQueue)
                          }
                        >
                          洛雪直播
                        </Button>
                        {matchedPlayItem ? (
                          <>
                            <Button
                              size="sm"
                              variant="soft"
                              icon={<Scissors size={12} />}
                              loading={insertingTrackId === matchedPlayItem.id}
                              onClick={() =>
                                void handleInsertToJianying(
                                  matchedPlayItem.sourceType,
                                  matchedPlayItem.id,
                                  matchedPlayItem.title,
                                  matchedPlayItem.fullPath
                                )
                              }
                            >
                              导入剪映
                            </Button>
                            <Button
                              size="sm"
                              variant="ghost"
                              icon={<Download size={12} />}
                              onClick={() => {
                                if (isCloudHit && match?.cloudTrack) {
                                  void handleDownloadCloudTrack(match.cloudTrack);
                                } else {
                                  void downloadFile(matchedPlayItem.streamUrl, matchedPlayItem.downloadName);
                                }
                              }}
                            >
                              下载
                            </Button>
                          </>
                        ) : (
                          <Button
                            size="sm"
                            variant="ghost"
                            icon={<CloudUpload size={12} />}
                            onClick={() =>
                              openUploadModal({
                                title: m.title,
                                artist: m.artist,
                                kind: "音乐",
                                category: moodToCloudCategory(m.moodCategory),
                                market: m.market === "overseas" ? "overseas" : "domestic",
                                dramaRef: (m.linkedDramas || [])[0] || "",
                                bpm: m.bpm > 0 ? String(m.bpm) : "",
                                tags: (m.plotScenes || []).join(","),
                              })
                            }
                          >
                            上传入库
                          </Button>
                        )}
                      </div>
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </div>
      )}

      {/* ====================================================================
          TAB 2: ☁️ 服务器共享云端曲库（全区拖入上传、每行可拖出、每日精品一键拉取）
         ==================================================================== */}
      {activeTab === "cloud" && (
        <div
          className={`${al.cloudDropWrap} ${cloudZoneDragActive ? al.cloudDropActive : ""}`}
          onDragEnter={handleCloudZoneDragEnter}
          onDragOver={handleCloudZoneDragOver}
          onDragLeave={handleCloudZoneDragLeave}
          onDrop={(e) => void handleCloudZoneDrop(e)}
        >
          {cloudZoneDragActive && (
            <div className={al.cloudDropOverlay}>
              <CloudUpload size={36} style={{ color: "var(--accent-text)" }} />
              <strong style={{ fontSize: "var(--fs-16)" }}>松开鼠标，立即批量上传至服务器共享云端曲库</strong>
              <span className="hh-xs hh-muted">
                支持 .mp3 / .wav / .m4a / .flac / .ogg / .aac（单文件最大 50MB，自动 SHA-256 去重，全员实时可用）
              </span>
            </div>
          )}

          {/* 服务器共享存储路径 + 一键拉取每日精品音乐到服务器 */}
          <div className={al.cloudServerBanner}>
            <div className={al.cloudServerMeta}>
              <div className={al.cloudServerTitleRow}>
                <Badge tone="accent" icon={<Server size={12} />}>
                  服务器共享云端曲库
                </Badge>
                <Badge tone="success">全员实时共享 · 免内网随时试听下载</Badge>
                <span className={al.dragHintPill}>
                  <GripVertical size={11} /> 拖入音频即上传 · 拖出曲目进剪映/桌面
                </span>
              </div>
              <div className={al.cloudDirRow}>
                <span>服务器共享目录：</span>
                <code className={al.cloudDirCode} title={cloudDir || "由服务器自动托管 audio-cloud/files"}>
                  {cloudDir || "服务器共享存储目录（加载中…）"}
                </code>
                {cloudDir && (
                  <IconButton
                    size="sm"
                    label="复制服务器存储路径"
                    onClick={() => void copyWithToast(cloudDir, "已复制服务器共享曲库存储路径")}
                  >
                    <Copy size={12} />
                  </IconButton>
                )}
              </div>
            </div>
            <div className="hh-row-wrap hh-gap-2">
              <Button
                size="sm"
                variant="primary"
                icon={<CloudDownload size={14} />}
                loading={syncingDaily}
                onClick={() => void handleSyncDailyCurated()}
              >
                一键拉取每日精品音乐到服务器
              </Button>
              <Button
                size="sm"
                variant="soft"
                icon={<CloudUpload size={14} />}
                loading={batchDropUploading}
                onClick={() => openUploadModal()}
              >
                上传音频入库
              </Button>
            </div>
          </div>

          <div className={al.filterStrip}>
            <div className={al.chipGroup}>
              {["全部", "音乐", "音效"].map((k) => (
                <Tag key={k} active={cloudKind === k} onClick={() => setCloudKind(k)}>
                  {k}
                </Tag>
              ))}
            </div>
            <Select
              size="sm"
              value={cloudCategory}
              onChange={(e) => setCloudCategory(e.target.value)}
              options={CLOUD_CATEGORIES.map((c) => ({ value: c, label: `分类：${c}` }))}
              style={{ width: 152 }}
            />
            <Select
              size="sm"
              value={cloudMarket}
              onChange={(e) => setCloudMarket(e.target.value)}
              options={[
                { value: "all", label: "市场：全部" },
                { value: "domestic", label: "🇨🇳 国内短剧" },
                { value: "overseas", label: "🌍 海外短剧" },
              ]}
              style={{ width: 136 }}
            />
            <Select
              size="sm"
              value={cloudSort}
              onChange={(e) => setCloudSort(e.target.value)}
              options={[
                { value: "newest", label: "排序：最新上传" },
                { value: "downloads", label: "排序：下载最多" },
                { value: "jianying", label: "排序：剪映导入最多" },
              ]}
              style={{ width: 164 }}
            />
            <span className={al.spacer} />
            <Button size="sm" icon={<RefreshCw size={13} />} onClick={() => void loadCloudLibrary()}>
              刷新
            </Button>
          </div>

          <Panel
            title="服务器共享音乐音效列表"
            icon={<Cloud />}
            subtitle={`共 ${cloudTotal.toLocaleString()} 首匹配 · 支持桌面音频直接拖入此区域上传，或按住曲目行直接拖出到剪映/桌面文件夹`}
            actions={
              <div className="hh-row hh-gap-2">
                {batchDropUploading && <Badge tone="info">正在批量上传拖入的音频…</Badge>}
                <Button size="sm" variant="soft" icon={<CloudUpload size={13} />} onClick={() => openUploadModal()}>
                  上传新音频
                </Button>
              </div>
            }
            flush
          >
            {cloudLoading && cloudItems.length === 0 ? (
              <div style={{ padding: 16 }}>
                <LoadingBlock rows={5} />
              </div>
            ) : cloudError ? (
              <div style={{ padding: 16 }}>
                <ErrorState error={cloudError} onRetry={() => void loadCloudLibrary()} />
              </div>
            ) : cloudItems.length === 0 ? (
              <EmptyState
                cat
                compact
                title={cloudTotalCount === 0 ? "服务器共享曲库尚无音频" : "没有找到匹配的云端音频"}
                description={
                  cloudTotalCount === 0
                    ? "直接把桌面 .mp3/.wav/.m4a/.flac/.ogg/.aac 文件拖到此处松手即可上传，或点击「一键拉取每日精品音乐到服务器」立即充实团队共享曲库！"
                    : "尝试更换搜索词或重置类型 / 分类筛选"
                }
                action={
                  <div className="hh-row hh-gap-2">
                    <Button variant="primary" icon={<CloudDownload size={14} />} loading={syncingDaily} onClick={() => void handleSyncDailyCurated()}>
                      一键拉取每日精品音乐到服务器
                    </Button>
                    <Button variant="soft" icon={<CloudUpload size={14} />} onClick={() => openUploadModal()}>
                      选择本地音频上传
                    </Button>
                  </div>
                }
              />
            ) : (
              <>
                <div className="hh-table-wrap hh-table-wrap--flush">
                  <table className="hh-table hh-table--clickable hh-table--compact">
                    <thead>
                      <tr>
                        <th>曲目 / 关联热剧（支持整行拖出）</th>
                        <th style={{ width: 156 }}>分类 / 市场</th>
                        <th style={{ width: 112, textAlign: "right" }} className="hh-num">
                          时长 / 大小
                        </th>
                        <th style={{ width: 102 }}>热度统计</th>
                        <th style={{ width: 296 }}>操作</th>
                      </tr>
                    </thead>
                    <tbody>
                      {cloudItems.map((it) => {
                        const isCur = activePlay?.sourceType === "cloud" && activePlay.id === it.id;
                        const canDelete = curIsAdmin || it.uploadedBy === curUserId;
                        return (
                          <tr
                            key={it.id}
                            draggable
                            onDragStart={(e) =>
                              setAudioTrackDragData(e, {
                                id: it.id,
                                sourceType: "cloud",
                                title: it.title,
                                artist: it.artist,
                                kind: it.kind,
                                category: it.category,
                                extension: it.extension,
                                durationSeconds: it.durationSeconds,
                                downloadUrl: it.downloadUrl || it.streamUrl,
                                streamUrl: it.streamUrl,
                              })
                            }
                            onClick={() =>
                              startPlayback(cloudTrackToPlayItem(it), cloudItems.map(cloudTrackToPlayItem))
                            }
                            title="按住可拖拽到剪映、花花剪辑时间线或桌面文件夹；点击立即试听"
                            className={`${al.dragRow} ${isCur ? "hh-row--selected" : ""}`}
                          >
                            <td>
                              <div className={al.trackCell}>
                                <span className={al.dragHandle} title="拖拽曲目到剪映或桌面文件夹">
                                  <GripVertical size={14} />
                                </span>
                                <span className={`${al.playIconMini} ${isCur ? al.playIconMiniActive : ""}`}>
                                  {isCur && isPlaying ? (
                                    <span className={al.eqBars}>
                                      <span />
                                      <span />
                                      <span />
                                    </span>
                                  ) : (
                                    <Play size={12} />
                                  )}
                                </span>
                                <div className={al.trackMetaCol}>
                                  <div className={al.trackNameRow}>
                                    <span className={al.trackName} title={it.title}>
                                      {it.title}
                                    </span>
                                    {it.dramaRef && <Badge tone="accent">《{it.dramaRef}》</Badge>}
                                    {it.bpm ? <span className="hh-xs hh-mono hh-muted">{it.bpm} BPM</span> : null}
                                  </div>
                                  <div className={al.trackSub}>
                                    {[
                                      it.artist || "",
                                      it.uploadedByName ? `上传：${it.uploadedByName}` : "",
                                      it.uploadedAt ? fmtRelative(it.uploadedAt) : "",
                                      (it.tags || []).length > 0 ? `#${(it.tags || []).slice(0, 3).join(" #")}` : "",
                                    ]
                                      .filter(Boolean)
                                      .join(" · ")}
                                  </div>
                                </div>
                              </div>
                            </td>
                            <td>
                              <div className="hh-row-wrap hh-gap-1">
                                <Badge tone={it.kind === "音效" ? "warning" : "info"}>{it.category}</Badge>
                                <span className="hh-xs hh-muted">{marketLabel(it.market)}</span>
                              </div>
                            </td>
                            <td style={{ textAlign: "right" }} className="hh-num">
                              <div className="hh-col" style={{ alignItems: "flex-end", gap: 1 }}>
                                <span className="hh-mono">{it.durationSeconds > 0 ? fmtDuration(it.durationSeconds) : "—"}</span>
                                <span className="hh-xs hh-subtle">
                                  {it.extension} · {fmtBytes(it.fileSizeBytes)}
                                </span>
                              </div>
                            </td>
                            <td>
                              <div className={al.statCluster}>
                                <span className={al.statItem} title="云端下载次数">
                                  <Download size={11} />
                                  {it.downloadCount}
                                </span>
                                <span className={al.statItem} title="导入剪映次数">
                                  <Scissors size={11} />
                                  {it.jianyingImportCount}
                                </span>
                              </div>
                            </td>
                            <td>
                              <div className="hh-row hh-gap-1" onClick={(e) => e.stopPropagation()}>
                                <Button
                                  size="sm"
                                  variant={isCur ? "primary" : "soft"}
                                  icon={<Play size={12} />}
                                  onClick={() =>
                                    startPlayback(cloudTrackToPlayItem(it), cloudItems.map(cloudTrackToPlayItem))
                                  }
                                >
                                  立即听歌
                                </Button>
                                <Button
                                  size="sm"
                                  variant="soft"
                                  icon={<Scissors size={12} />}
                                  loading={insertingTrackId === it.id}
                                  onClick={() => void handleInsertToJianying("cloud", it.id, it.title)}
                                >
                                  导入剪映
                                </Button>
                                <IconButton
                                  size="sm"
                                  label="下载到本地"
                                  onClick={() => void handleDownloadCloudTrack(it)}
                                >
                                  <Download size={13} />
                                </IconButton>
                                <IconButton
                                  size="sm"
                                  label="洛雪直播"
                                  disabled={playingLxId === it.id}
                                  onClick={() =>
                                    void handlePlayInLxMusic(
                                      it.title,
                                      it.artist,
                                      it.id,
                                      cloudTrackToPlayItem(it),
                                      cloudItems.map(cloudTrackToPlayItem)
                                    )
                                  }
                                >
                                  <Music size={13} />
                                </IconButton>
                                {canDelete && (
                                  <IconButton
                                    size="sm"
                                    label="删除云端音轨"
                                    disabled={deletingCloudId === it.id}
                                    style={{ color: "var(--danger-text)" }}
                                    onClick={() => void handleDeleteCloudTrack(it)}
                                  >
                                    <Trash2 size={13} />
                                  </IconButton>
                                )}
                              </div>
                            </td>
                          </tr>
                        );
                      })}
                    </tbody>
                  </table>
                </div>

                {cloudTotalPages > 1 && (
                  <div className={al.pagerBar}>
                    <span className="hh-xs hh-muted">
                      共 {cloudTotal.toLocaleString()} 首服务器共享音频 · 第 {cloudPage} / {cloudTotalPages} 页
                    </span>
                    <div className="hh-row hh-gap-2">
                      <Button
                        size="sm"
                        disabled={cloudPage <= 1}
                        icon={<ChevronLeft size={14} />}
                        onClick={() => setCloudPage((p) => Math.max(1, p - 1))}
                      >
                        上一页
                      </Button>
                      <Button
                        size="sm"
                        disabled={cloudPage >= cloudTotalPages}
                        icon={<ChevronRight size={14} />}
                        onClick={() => setCloudPage((p) => Math.min(cloudTotalPages, p + 1))}
                      >
                        下一页
                      </Button>
                    </div>
                  </div>
                )}
              </>
            )}
          </Panel>
        </div>
      )}

      {/* ====================================================================
          TAB 3: 🎧 全部音效与配乐（26,942+ 曲库极速分页 + 一键推云端 + 剪映直写）
         ==================================================================== */}
      {activeTab === "all" && (
        <div className="hh-col hh-gap-3">
          {localMeta.smbOffline && (
            <Alert
              tone="info"
              title="已启用全网云端曲库直连模式（非本地共享盘环境自动通过网络试听并按需缓存）"
              actions={
                <div className="hh-row hh-gap-2">
                  <Button
                    size="sm"
                    variant="primary"
                    icon={<CloudDownload size={13} />}
                    loading={syncingCloudCatalog}
                    onClick={() => void handleSyncCatalogFromCloud(false)}
                  >
                    从云端同步全套曲库
                  </Button>
                  <Button size="sm" icon={<Cloud size={13} />} onClick={() => setActiveTab("cloud")}>
                    查看云端共享上传曲库
                  </Button>
                </div>
              }
            >
              当前电脑不在工作室本地局域网共享盘环境，系统已自动切换为全网云端直连：点击任意曲目即可通过服务器/CDN 边下边播、自动缓存至本机并直接导入剪映草稿。
            </Alert>
          )}

          <div className={al.filterStrip}>
            <div className={al.chipGroup}>
              {localKinds.map((k) => (
                <Tag key={k} active={localKind === k} onClick={() => setLocalKind(k)}>
                  {k}
                </Tag>
              ))}
            </div>
            <Select
              size="sm"
              value={localCategory}
              onChange={(e) => setLocalCategory(e.target.value)}
              options={localCats.map((c) => ({ value: c, label: `分类：${c}` }))}
              style={{ width: 152 }}
            />
            <Select
              size="sm"
              value={localDurFilter}
              onChange={(e) => setLocalDurFilter(e.target.value)}
              options={[
                { value: "all", label: "全部时长" },
                { value: "short", label: "极短音效 (≤5s)" },
                { value: "sfx", label: "短音效 (<15s)" },
                { value: "bgm", label: "完整配乐 (≥15s)" },
                { value: "long", label: "长轨配乐 (≥60s)" },
              ]}
              style={{ width: 145 }}
            />
            <Input
              size="sm"
              type="number"
              min={40}
              max={240}
              value={localMinBpm}
              onChange={(e) => setLocalMinBpm(e.target.value)}
              placeholder="最低 BPM"
              style={{ width: 96 }}
            />
            <span className={al.spacer} />
            <Button
              size="sm"
              variant="soft"
              icon={<CloudDownload size={13} />}
              loading={syncingCloudCatalog}
              onClick={() => void handleSyncCatalogFromCloud(false)}
            >
              云端同步全库
            </Button>
            <Button size="sm" icon={<RefreshCw size={13} />} onClick={() => void loadLocalLibrary()}>
              刷新
            </Button>
          </div>

          <Panel
            title="全量音效与配乐索引目录"
            icon={<Headphones />}
            subtitle={`命中 ${localTotal.toLocaleString()} 首 · 第 ${localPage} / ${localTotalPages} 页（全网用户点击即刻边下边播，支持一键无损导入剪映）`}
            flush
          >
            {localLoading && localItems.length === 0 ? (
              <div style={{ padding: 16 }}>
                <LoadingBlock rows={6} />
              </div>
            ) : localError ? (
              <div style={{ padding: 16 }}>
                <ErrorState error={localError} onRetry={() => void loadLocalLibrary()} />
              </div>
            ) : localItems.length === 0 ? (
              <EmptyState
                cat
                compact
                title={totalLocalIndexed === 0 ? "点击同步即可加载全网共享音乐音效库" : "没有找到匹配的音效或配乐"}
                description={
                  totalLocalIndexed === 0
                    ? "点击下方「从官方云端同步全套曲库」即可拉取完整音乐音效索引并在线试听/导入剪映，也可在「📂 本地扫描与目录」挂载本地音效盘"
                    : "尝试更换搜索关键词、放宽时长/BPM 筛选或切换类型"
                }
                action={
                  totalLocalIndexed === 0 ? (
                    <Button
                      size="sm"
                      variant="primary"
                      icon={<CloudDownload size={14} />}
                      loading={syncingCloudCatalog}
                      onClick={() => void handleSyncCatalogFromCloud(false)}
                    >
                      从官方云端同步全套曲库
                    </Button>
                  ) : undefined
                }
              />
            ) : (
              <>
                <div className="hh-table-wrap hh-table-wrap--flush">
                  <table className="hh-table hh-table--clickable hh-table--compact">
                    <thead>
                      <tr>
                        <th>曲目名称（支持整行拖出）</th>
                        <th style={{ width: 156 }}>类型 / 分类</th>
                        <th style={{ width: 98, textAlign: "right" }} className="hh-num">
                          时长 / 格式
                        </th>
                        <th style={{ width: 326 }}>操作</th>
                      </tr>
                    </thead>
                    <tbody>
                      {localItems.map((it) => {
                        const isCur = activePlay?.sourceType === "local" && activePlay.id === it.id;
                        const mediaUrl = it.streamV2Url || it.streamUrl;
                        return (
                          <tr
                            key={it.id}
                            draggable
                            onDragStart={(e) =>
                              setAudioTrackDragData(e, {
                                id: it.id,
                                sourceType: "local",
                                title: it.name,
                                kind: it.kind || "音频",
                                category: it.category,
                                extension: it.extension,
                                durationSeconds: it.durationSeconds,
                                downloadUrl: mediaUrl,
                                streamUrl: mediaUrl,
                                fullPath: it.fullPath,
                              })
                            }
                            onClick={() =>
                              startPlayback(localTrackToPlayItem(it), localItems.map(localTrackToPlayItem))
                            }
                            title="按住可拖拽到剪映、花花剪辑时间线或桌面文件夹；点击立即试听"
                            className={`${al.dragRow} ${isCur ? "hh-row--selected" : ""}`}
                          >
                            <td>
                              <div className={al.trackCell}>
                                <span className={al.dragHandle} title="拖拽音频到剪映或桌面文件夹">
                                  <GripVertical size={14} />
                                </span>
                                <span className={`${al.playIconMini} ${isCur ? al.playIconMiniActive : ""}`}>
                                  {isCur && isPlaying ? (
                                    <span className={al.eqBars}>
                                      <span />
                                      <span />
                                      <span />
                                    </span>
                                  ) : (
                                    <Play size={12} />
                                  )}
                                </span>
                                <div className={al.trackMetaCol}>
                                  <div className={al.trackNameRow}>
                                    <span className={al.trackName} title={it.name}>
                                      {it.name}
                                    </span>
                                    {it.bpm ? <span className="hh-xs hh-mono hh-muted">{it.bpm} BPM</span> : null}
                                  </div>
                                  {it.folder && (
                                    <span className={al.trackSub} title={it.fullPath || it.folder}>
                                      {it.folder}
                                    </span>
                                  )}
                                </div>
                              </div>
                            </td>
                            <td>
                              <div className="hh-row-wrap hh-gap-1">
                                <Badge tone={it.kind === "音乐" ? "info" : it.kind === "音效" ? "accent" : "neutral"}>
                                  {it.kind || "音频"}
                                </Badge>
                                <span className="hh-xs hh-muted">{it.category}</span>
                              </div>
                            </td>
                            <td style={{ textAlign: "right" }} className="hh-num">
                              <div className="hh-col" style={{ alignItems: "flex-end", gap: 1 }}>
                                <span className="hh-mono">
                                  {it.durationSeconds > 0 ? fmtDuration(it.durationSeconds) : "未知"}
                                </span>
                                <span className="hh-xs hh-subtle">{it.extension}</span>
                              </div>
                            </td>
                            <td>
                              <div className="hh-row hh-gap-1" onClick={(e) => e.stopPropagation()}>
                                <Button
                                  size="sm"
                                  variant={isCur ? "primary" : "soft"}
                                  icon={<Play size={12} />}
                                  onClick={() =>
                                    startPlayback(localTrackToPlayItem(it), localItems.map(localTrackToPlayItem))
                                  }
                                >
                                  立即听歌
                                </Button>
                                <Button
                                  size="sm"
                                  variant="soft"
                                  icon={<Scissors size={12} />}
                                  loading={insertingTrackId === it.id}
                                  onClick={() => void handleInsertToJianying("local", it.id, it.name, it.fullPath)}
                                >
                                  导入剪映
                                </Button>
                                <IconButton
                                  size="sm"
                                  label="一键上传共享到服务器云端曲库"
                                  disabled={pushingLocalId === it.id}
                                  onClick={() => void handlePushLocalToCloud(it)}
                                >
                                  <CloudUpload size={13} />
                                </IconButton>
                                <a
                                  href={authMediaUrl(mediaUrl)}
                                  download={`${safeName(it.name, "audio")}.${(it.extension || "mp3").toLowerCase()}`}
                                  className="hh-icon-btn hh-icon-btn--sm"
                                  title="下载音频"
                                >
                                  <Download size={13} />
                                </a>
                                <IconButton
                                  size="sm"
                                  label="洛雪直播"
                                  disabled={playingLxId === it.id}
                                  onClick={() =>
                                    void handlePlayInLxMusic(
                                      it.name,
                                      "",
                                      it.id,
                                      localTrackToPlayItem(it),
                                      localItems.map(localTrackToPlayItem)
                                    )
                                  }
                                >
                                  <Music size={13} />
                                </IconButton>
                                <IconButton size="sm" label="打开所在文件夹" onClick={() => void handleOpenFolder(it)}>
                                  <FolderOpen size={13} />
                                </IconButton>
                                {it.fullPath && (
                                  <IconButton
                                    size="sm"
                                    label="复制完整路径"
                                    onClick={() => void copyWithToast(it.fullPath || "", "已复制路径")}
                                  >
                                    <Copy size={13} />
                                  </IconButton>
                                )}
                              </div>
                            </td>
                          </tr>
                        );
                      })}
                    </tbody>
                  </table>
                </div>

                <div className={al.pagerBar}>
                  <span className="hh-xs hh-muted">
                    共 {localTotal.toLocaleString()} 条匹配结果 · 当前第 {localPage} / {localTotalPages} 页
                  </span>
                  <div className="hh-row hh-gap-2">
                    <Button
                      size="sm"
                      disabled={localPage <= 1}
                      icon={<ChevronLeft size={14} />}
                      onClick={() => setLocalPage((p) => Math.max(1, p - 1))}
                    >
                      上一页
                    </Button>
                    <Button
                      size="sm"
                      disabled={localPage >= localTotalPages}
                      icon={<ChevronRight size={14} />}
                      onClick={() => setLocalPage((p) => Math.min(localTotalPages, p + 1))}
                    >
                      下一页
                    </Button>
                  </div>
                </div>
              </>
            )}
          </Panel>
        </div>
      )}

      {/* ====================================================================
          TAB 4: 📂 本地扫描与目录（清爽管理本地目录、共享盘状态与洛雪音乐）
         ==================================================================== */}
      {activeTab === "local" && (
        <div className={al.localGrid}>
          <Panel
            title="扫描本机音效 / 配乐文件夹"
            icon={<FolderPlus />}
            subtitle="无团队缓存盘的电脑可直接选择本机任意文件夹自动建索引并立即试听、写入剪映、推送云端"
          >
            <div className="hh-col hh-gap-3">
              <Field label="选择要扫描的本机音效文件夹" hint="递归扫描 .mp3 / .wav / .m4a / .flac / .ogg / .aac 并读取真实时长">
                <div className="hh-row hh-gap-2">
                  <div style={{ flex: 1, minWidth: 0 }}>
                    <PathPicker
                      mode="folder"
                      value={scanFolderPath}
                      onChange={setScanFolderPath}
                      title="选择本地音效或音乐文件夹"
                      placeholder="例如 D:\素材库\短剧配乐与音效"
                    />
                  </div>
                  <Button variant="primary" loading={scanning} icon={<FolderPlus size={14} />} onClick={() => void handleScanLocalFolder()}>
                    扫描加入
                  </Button>
                </div>
              </Field>

              <div className="hh-between">
                <span className="hh-xs hh-muted">
                  {localMeta.mountedIndexLabel
                    ? `缓存索引：${localMeta.mountedIndexLabel}${localMeta.updatedAt ? ` · ${localMeta.updatedAt}` : ""}`
                    : "尚未检测到只读缓存文件，仅使用本机扫描目录"}
                </span>
                <Button size="sm" icon={<RefreshCw size={13} />} onClick={() => void handleReloadLocalIndex()}>
                  重载索引
                </Button>
              </div>

              <div className={al.rootList}>
                {(localMeta.rootStatuses || []).length === 0 ? (
                  <div className="hh-xs hh-subtle">暂无已挂载本地根目录，请在上方选择本地目录扫描</div>
                ) : (
                  (localMeta.rootStatuses || []).map((rs, idx) => (
                    <div key={`${rs.root}_${idx}`} className={al.rootRow}>
                      <div className="hh-row hh-gap-2" style={{ minWidth: 0, flex: 1 }}>
                        {rs.isUnc ? <Globe size={14} style={{ flexShrink: 0 }} /> : <HardDrive size={14} style={{ flexShrink: 0 }} />}
                        <span className="hh-xs hh-mono hh-ellipsis" title={rs.root}>
                          {rs.root}
                        </span>
                      </div>
                      <Badge
                        tone={rs.reachable ? "success" : "warning"}
                        icon={rs.reachable ? <CheckCircle2 size={11} /> : <WifiOff size={11} />}
                      >
                        {rs.reachable ? (rs.failoverUsed ? "双活容灾(.220)" : "在线") : "离线"}
                      </Badge>
                    </div>
                  ))
                )}
              </div>
            </div>
          </Panel>

          <div className="hh-col hh-gap-4">
            <Panel
              title="剪映草稿根目录与素材备用目录"
              icon={<Scissors />}
              subtitle="可覆盖自动探测的 JianyingPro Drafts 目录，或指定素材拷贝文件夹"
            >
              <div className="hh-col hh-gap-3">
                <Field label="自定义剪映草稿根目录（可选）" hint={`当前探测目录：${jyResp.draftsRoot || "未检测到默认目录"}`}>
                  <div className="hh-row hh-gap-2">
                    <div style={{ flex: 1, minWidth: 0 }}>
                      <PathPicker
                        mode="folder"
                        value={jyCustomRoot}
                        onChange={setJyCustomRoot}
                        title="选择剪映草稿根目录 (com.lveditor.draft)"
                        placeholder="留空自动探测 %LOCALAPPDATA%\\JianyingPro\\...\\com.lveditor.draft"
                      />
                    </div>
                    <Button size="sm" variant="primary" onClick={() => void loadJianyingDrafts(jyCustomRoot)}>
                      应用扫描
                    </Button>
                  </div>
                </Field>

                <Field label="仅复制音频到素材文件夹（备用）" hint="未选剪映草稿时，点「导入剪映」会将真实文件复制到该目录">
                  <PathPicker
                    mode="folder"
                    value={fallbackCopyDir}
                    onChange={setFallbackCopyDir}
                    title="选择剪映素材备用复制目录"
                    placeholder="例如 D:\剪映素材\花花音效"
                  />
                </Field>
              </div>
            </Panel>

            {/* 原版洛雪音乐桌面端快速联动卡片 */}
            <Card variant="accent" padding="default">
              <div className="hh-between hh-row-wrap hh-gap-3">
                <div className="hh-col hh-gap-1" style={{ minWidth: 0, flex: "1 1 240px" }}>
                  <div className="hh-row-wrap hh-gap-2">
                    <strong style={{ fontSize: "var(--fs-14)", display: "inline-flex", alignItems: "center", gap: 6 }}>
                      <Music size={15} style={{ color: "var(--accent-text)" }} />
                      原版洛雪音乐（补齐热剧原曲）
                    </strong>
                    {inShell ? (
                      <Badge tone={lxDetected ? "success" : "warning"} dot>
                        {lxDetected ? "已检测到本地洛雪" : "未挂载洛雪目录"}
                      </Badge>
                    ) : (
                      <Badge tone="info" icon={<Monitor size={12} />}>
                        浏览器预览
                      </Badge>
                    )}
                  </div>
                  {inShell && nativeCaps?.lxMusicPath && (
                    <div className="hh-xs hh-subtle hh-mono hh-ellipsis">{nativeCaps.lxMusicPath}</div>
                  )}
                </div>
                <div className="hh-row-wrap hh-gap-2">
                  <Button size="sm" variant="primary" icon={<ExternalLink size={13} />} loading={launchingLx} onClick={() => void handleLaunchLx()}>
                    启动洛雪
                  </Button>
                  <Button
                    size="sm"
                    icon={<SlidersHorizontal size={13} />}
                    onClick={() => (inShell ? openLxMusicSources() : toast.info("请在桌面端打开洛雪 10 音源管理"))}
                  >
                    10 音源
                  </Button>
                  <Button size="sm" icon={<FolderOpen size={13} />} loading={pickingLx} onClick={() => void handlePickLxFolder()}>
                    挂载目录
                  </Button>
                  {inShell && (
                    <IconButton size="sm" label="重新检测洛雪" disabled={detectingNative} onClick={() => void refreshNativeCaps(false)}>
                      <RefreshCw size={13} />
                    </IconButton>
                  )}
                </div>
              </div>
            </Card>
          </div>
        </div>
      )}
        </div>

        {/* ====================================================================
            3. 底部独立固定 Dock（flex: 0 0 auto，与上方曲目列表零遮挡、零右溢）
           ==================================================================== */}
        <div className={al.bottomDock}>
          <WaveformPlayer
            dockMode
            defaultExpanded={false}
            track={activeWaveformTrack}
            playToken={playToken}
            height={72}
            cuePoints={cuePoints}
            onAddCue={handleAddCue}
            onRemoveCue={handleRemoveCue}
            onPlayingChange={setIsPlaying}
            hasPrev={currentIdx > 0}
            hasNext={currentIdx >= 0 && currentIdx < playlist.length - 1}
            onPrev={handlePrevTrack}
            onNext={handleNextTrack}
            onDownload={activePlay ? () => void handleDownloadActive() : undefined}
            emptyLabel="点击上方任意热门短剧配乐、云端曲库或音效即可 100ms 边下边播"
            extraActions={
              activePlay ? (
                <Button
                  size="sm"
                  variant="primary"
                  icon={<Scissors size={13} />}
                  loading={insertingTrackId === activePlay.id}
                  onClick={() =>
                    void handleInsertToJianying(
                      activePlay.sourceType,
                      activePlay.id,
                      activePlay.title,
                      activePlay.fullPath
                    )
                  }
                  title={selectedDraft ? `将写入草稿「${selectedDraft.name}」` : "点击配置或写入剪映草稿"}
                >
                  {selectedDraft ? `一键导入「${selectedDraft.name.slice(0, 10)}」` : "一键导入剪映"}
                </Button>
              ) : undefined
            }
          />
        </div>
      </div>

      {/* ====================================================================
          弹窗 1：☁️ 上传音频到云端曲库（显式询问是否共享给所有人）
         ==================================================================== */}
      <Dialog
        open={uploadOpen}
        onClose={() => !uploading && setUploadOpen(false)}
        title="上传音频入库（请选择是否共享给所有人）"
        description="支持 .mp3 / .wav / .m4a / .flac / .ogg / .aac（单文件最大 50MB，自动 SHA-256 去重与时长检测），上传前请明确选择「共享给所有人」或「仅自己私密保存」"
        icon={<CloudUpload size={18} />}
        size="lg"
        footer={
          <>
            <Button onClick={() => setUploadOpen(false)} disabled={uploading}>
              取消
            </Button>
            <Button
              variant="primary"
              icon={<Upload size={14} />}
              loading={uploading}
              disabled={!uploadFile}
              onClick={() => void handleSubmitCloudUpload()}
            >
              {uploadForm.visibility === "local"
                ? "立即上传并仅自己私密保存"
                : uploadForm.visibility === "team"
                  ? "立即上传并仅团队共享"
                  : uploadForm.visibility === "public"
                    ? "立即上传并共享给所有人"
                    : "请先选择是否共享给所有人"}
            </Button>
          </>
        }
      >
        <div className="hh-col hh-gap-4">
          <div
            className={`${al.dropzone} ${dragActive ? al.dropzoneActive : ""}`}
            onClick={() => uploadInputRef.current?.click()}
            onDragOver={(e) => {
              e.preventDefault();
              setDragActive(true);
            }}
            onDragLeave={() => setDragActive(false)}
            onDrop={handleDropUpload}
          >
            <CloudUpload size={26} style={{ color: "var(--accent-text)" }} />
            {uploadFile ? (
              <div className="hh-col" style={{ gap: 4, alignItems: "center" }}>
                <strong>{uploadFile.name}</strong>
                <span className="hh-xs hh-muted">
                  {fmtBytes(uploadFile.size)} · 点击或拖入新文件可替换
                </span>
              </div>
            ) : (
              <div className="hh-col" style={{ gap: 4, alignItems: "center" }}>
                <strong>点击选择本地音频文件，或直接拖拽到此处</strong>
                <span className="hh-xs hh-subtle">
                  支持 MP3 / WAV / M4A / FLAC / OGG / AAC · 单文件上限 50MB
                </span>
              </div>
            )}
            <input
              ref={uploadInputRef}
              type="file"
              hidden
              accept=".mp3,.wav,.m4a,.flac,.ogg,.aac,audio/*"
              onChange={(e) => {
                const f = e.target.files?.[0] || null;
                e.target.value = "";
                handlePickUploadFile(f);
              }}
            />
          </div>

          <Field label="上传后是否共享给所有人？（必选）" required>
            <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(185px, 1fr))", gap: 10 }}>
              {(
                [
                  {
                    value: "public",
                    title: "🌐 共享给所有人",
                    badge: "public",
                    desc: "存入服务器全员共享曲库，所有人均可试听、下载与导入剪映",
                  },
                  {
                    value: "local",
                    title: "🔒 仅自己私密保存",
                    badge: "local",
                    desc: "仅自己个人账号可见与调用，不对其他成员公开展示",
                  },
                  {
                    value: "team",
                    title: "👥 仅团队共享",
                    badge: "team",
                    desc: "仅登录团队成员可见与协作使用",
                  },
                ] as Array<{ value: AudioUploadVisibility; title: string; badge: string; desc: string }>
              ).map((opt) => {
                const active = uploadForm.visibility === opt.value;
                return (
                  <button
                    key={opt.value}
                    type="button"
                    onClick={() => setUploadForm((f) => ({ ...f, visibility: opt.value }))}
                    style={{
                      textAlign: "left",
                      padding: "10px 12px",
                      borderRadius: "var(--r-md)",
                      border: active ? "2px solid var(--accent)" : "1px solid var(--border)",
                      background: active ? "var(--accent-soft)" : "var(--surface-2)",
                      color: "var(--text)",
                      cursor: "pointer",
                      display: "flex",
                      flexDirection: "column",
                      gap: 4,
                    }}
                  >
                    <div className="hh-row hh-between hh-gap-1" style={{ width: "100%" }}>
                      <strong className="hh-small">{opt.title}</strong>
                      <Badge tone={active ? "accent" : "neutral"}>{opt.badge}</Badge>
                    </div>
                    <span className="hh-xs hh-muted" style={{ lineHeight: 1.45 }}>
                      {opt.desc}
                    </span>
                  </button>
                );
              })}
            </div>
          </Field>

          <div className={al.formGrid2}>
            <Field label="曲目名称" required>
              <Input
                value={uploadForm.title}
                onChange={(e) => setUploadForm((f) => ({ ...f, title: e.target.value }))}
                placeholder="例如：破晓反击战鼓 / 刀剑重击"
              />
            </Field>
            <Field label="歌手 / 音乐出处">
              <Input
                value={uploadForm.artist}
                onChange={(e) => setUploadForm((f) => ({ ...f, artist: e.target.value }))}
                placeholder="例如：剧音工坊 / 剪映热门"
              />
            </Field>
            <Field label="音频类型">
              <Select
                value={uploadForm.kind}
                onChange={(e) => setUploadForm((f) => ({ ...f, kind: e.target.value }))}
                options={[
                  { value: "音乐", label: "音乐（配乐 / BGM）" },
                  { value: "音效", label: "音效（转场 / 打斗 / 环境）" },
                ]}
              />
            </Field>
            <Field label="情绪 / 音效分类">
              <Select
                value={uploadForm.category}
                onChange={(e) => setUploadForm((f) => ({ ...f, category: e.target.value }))}
                options={CLOUD_CATEGORIES.filter((c) => c !== "全部").map((c) => ({ value: c, label: c }))}
              />
            </Field>
            <Field label="适用市场">
              <Select
                value={uploadForm.market}
                onChange={(e) => setUploadForm((f) => ({ ...f, market: e.target.value }))}
                options={[
                  { value: "domestic", label: "🇨🇳 国内短剧" },
                  { value: "overseas", label: "🌍 海外短剧" },
                  { value: "all", label: "🌐 国内外通用" },
                ]}
              />
            </Field>
            <Field label="适用剧集 / 热门爆剧（可选）">
              <Input
                value={uploadForm.dramaRef}
                onChange={(e) => setUploadForm((f) => ({ ...f, dramaRef: e.target.value }))}
                placeholder="例如：离婚后她惊艳全球 / Alpha's Bride"
              />
            </Field>
            <Field label="BPM 节奏（可选）">
              <Input
                type="number"
                min={40}
                max={240}
                value={uploadForm.bpm}
                onChange={(e) => setUploadForm((f) => ({ ...f, bpm: e.target.value }))}
                placeholder="例如：132"
              />
            </Field>
            <Field label="标签（逗号分隔）">
              <Input
                value={uploadForm.tags}
                onChange={(e) => setUploadForm((f) => ({ ...f, tags: e.target.value }))}
                placeholder="例如：打脸, 高燃卡点, 0:16进副歌"
              />
            </Field>
          </div>
        </div>
      </Dialog>

      {/* 弹窗 1b：拖拽批量上传 / 本地推送云端 显式询问：上传后是否共享给所有人？ */}
      <Dialog
        open={pendingDropFiles.length > 0 || Boolean(pendingPushItem)}
        onClose={() => {
          if (batchDropUploading || pushingLocalId) return;
          setPendingDropFiles([]);
          setPendingPushItem(null);
        }}
        title="上传后是否共享给所有人？"
        description="上传音频入库前，请明确选择是否将该音频共享给所有人。"
        icon={<CloudUpload size={18} />}
        size="md"
        footer={
          <>
            <Button
              disabled={batchDropUploading || Boolean(pushingLocalId)}
              onClick={() => {
                setPendingDropFiles([]);
                setPendingPushItem(null);
              }}
            >
              取消
            </Button>
            <Button
              variant="secondary"
              icon={<Lock size={14} />}
              loading={batchDropUploading || Boolean(pushingLocalId)}
              onClick={() =>
                pendingDropFiles.length > 0
                  ? void executeBatchDropUpload("local")
                  : void executePushLocalToCloud("local")
              }
            >
              仅自己私密保存
            </Button>
            <Button
              variant="soft"
              icon={<Users size={14} />}
              loading={batchDropUploading || Boolean(pushingLocalId)}
              onClick={() =>
                pendingDropFiles.length > 0
                  ? void executeBatchDropUpload("team")
                  : void executePushLocalToCloud("team")
              }
            >
              仅团队共享
            </Button>
            <Button
              variant="primary"
              icon={<Globe size={14} />}
              loading={batchDropUploading || Boolean(pushingLocalId)}
              onClick={() =>
                pendingDropFiles.length > 0
                  ? void executeBatchDropUpload("public")
                  : void executePushLocalToCloud("public")
              }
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
            {pendingPushItem ? (
              <div className="hh-row hh-between hh-gap-2">
                <strong className="hh-small hh-ellipsis">「{pendingPushItem.name}」</strong>
                <Badge tone="info">{pendingPushItem.category}</Badge>
              </div>
            ) : (
              <div className="hh-col hh-gap-1">
                <span className="hh-xs hh-subtle">待上传音频（共 {pendingDropFiles.length} 首）：</span>
                <span className="hh-small">
                  {pendingDropFiles
                    .slice(0, 5)
                    .map((f) => f.name)
                    .join("、")}
                  {pendingDropFiles.length > 5 ? ` 等 ${pendingDropFiles.length} 个文件` : ""}
                </span>
              </div>
            )}
          </div>

          <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 10 }}>
            <button
              type="button"
              disabled={batchDropUploading || Boolean(pushingLocalId)}
              onClick={() =>
                pendingDropFiles.length > 0
                  ? void executeBatchDropUpload("public")
                  : void executePushLocalToCloud("public")
              }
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
              <span className="hh-xs hh-muted">存入服务器全员共享曲库，所有人可实时试听、下载与导入剪映</span>
            </button>
            <button
              type="button"
              disabled={batchDropUploading || Boolean(pushingLocalId)}
              onClick={() =>
                pendingDropFiles.length > 0
                  ? void executeBatchDropUpload("local")
                  : void executePushLocalToCloud("local")
              }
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
              <span className="hh-xs hh-muted">仅您个人账号可见与调用，不对其他成员公开</span>
            </button>
          </div>
        </div>
      </Dialog>

      {/* ====================================================================
          弹窗 2：✂️ 剪映直连高级设置
         ==================================================================== */}
      <Dialog
        open={jySettingsOpen}
        onClose={() => setJySettingsOpen(false)}
        title="剪映（Jianying Pro）直连设置"
        description="自动将音频拷贝至草稿 Resources/huahua_audio/，自动备份原草稿并 100% 无损写入音轨，绝不破坏原有视频/特效/滤镜/字幕"
        icon={<Scissors size={18} />}
        size="md"
        footer={
          <Button variant="primary" onClick={() => setJySettingsOpen(false)}>
            完成
          </Button>
        }
      >
        <div className="hh-col hh-gap-4">
          <Field
            label="剪映草稿根目录 (JianyingPro Drafts)"
            hint={jyResp.draftsRoot ? `当前已定位：${jyResp.draftsRoot}` : "留空将自动探测本机剪映默认草稿目录"}
          >
            <div className="hh-row hh-gap-2">
              <div style={{ flex: 1, minWidth: 0 }}>
                <PathPicker
                  mode="folder"
                  value={jyCustomRoot}
                  onChange={setJyCustomRoot}
                  title="选择剪映草稿根目录"
                  placeholder="留空自动探测 %LOCALAPPDATA%\JianyingPro\User Data\Projects\com.lveditor.draft"
                />
              </div>
              <Button size="sm" variant="primary" loading={jyLoading} onClick={() => void loadJianyingDrafts(jyCustomRoot)}>
                扫描草稿
              </Button>
            </div>
          </Field>

          <Field label={`默认写入音量：${jyVolumePct}%`} hint="支持 0% ~ 200% 线性音量写入 segment.volume">
            <input
              type="range"
              min={0}
              max={200}
              step={5}
              value={jyVolumePct}
              onChange={(e) => setJyVolumePct(Number(e.target.value))}
              style={{ width: "100%", accentColor: "var(--accent)" }}
            />
          </Field>

          <div className="hh-between">
            <div className="hh-col" style={{ gap: 2 }}>
              <span className="hh-strong" style={{ fontSize: "var(--fs-13)" }}>
                写入音轨后自动唤起剪映专业版
              </span>
              <span className="hh-xs hh-subtle">仅本机模式且已安装剪映时生效</span>
            </div>
            <Switch checked={jyAutoOpen} onChange={setJyAutoOpen} />
          </div>

          <Field label="备用：仅复制音频到指定文件夹" hint="当未选择任何剪映草稿时，点击「导入剪映」将直接复制音频到此文件夹">
            <PathPicker
              mode="folder"
              value={fallbackCopyDir}
              onChange={setFallbackCopyDir}
              title="选择备用素材目录"
              placeholder="例如 D:\剪映素材\音乐音效"
            />
          </Field>

          {selectedDraft?.hasEncryptedMeta && (
            <Alert tone={jyResp.canCrypto ? "info" : "warning"} title="加密剪映草稿说明">
              {jyResp.canCrypto
                ? "检测到当前选中草稿为剪映加密格式，本机 jy-draftc 解码器已就绪，支持无损加解密写入并自动备份。"
                : "当前草稿为剪映加密格式，如需直接写入草稿请确保已安装剪映专业版及 jy-draftc 组件，或使用备用素材目录复制。"}
            </Alert>
          )}

          {jyResp.localMode === false && (
            <Alert tone="info" title="云端服务器模式提示">
              当前连接远程云服务器，可直接试听与下载全部云端共享音频；如需直接写入本机剪映草稿，请使用本机模式或先点击「下载」后拖入剪映。
            </Alert>
          )}

          <div className="hh-row hh-gap-2 hh-xs hh-subtle">
            <Sparkles size={13} />
            <span>每次写入前均自动备份原 draft_content.json 至 .huahua-backup/ 目录</span>
            {jyResp.canCrypto && (
              <Badge tone="success" icon={<Lock size={10} />}>
                加密草稿兼容
              </Badge>
            )}
          </div>
        </div>
      </Dialog>
    </Page>
  );
}
