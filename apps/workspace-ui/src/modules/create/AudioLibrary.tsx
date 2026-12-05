import { useCallback, useEffect, useMemo, useState } from "react";
import {
  AudioLines,
  Download,
  ExternalLink,
  FolderOpen,
  Headphones,
  Monitor,
  Music,
  Play,
  RefreshCw,
  SlidersHorizontal,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg, qs } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import {
  getCachedNativeCapabilities,
  getNativeCapabilities,
  isInDesktopShell,
  onDesktopMessage,
  onNativeAppLaunched,
  onNativeCapabilities,
  openLxMusic,
  openLxMusicSources,
  pickRuntimeFolder,
  type NativeCapabilities,
} from "@/core/desktop";
import { useDebounced } from "@/core/hooks";
import {
  Alert,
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
  Table,
  Tag,
  Toolbar,
  toast,
} from "@/ui";
import { safeName, useSessionState } from "./shared";
import { WaveformPlayer, deterministicPeaks, type WaveformTrack } from "./WaveformPlayer";
import s from "./create.module.css";

interface AudioLibraryItem {
  id: string;
  name: string;
  category: string;
  kind?: string;
  extension: string;
  durationSeconds: number;
  bpm?: number;
  source: "builtin" | "local_index" | string;
  streamUrl: string;
}

interface AudioLibraryMeta {
  categories?: string[];
  builtinCount?: number;
  mountedIndexCount?: number;
  mountedIndexLabel?: string;
  localMode?: boolean;
}

const FALLBACK_CATS = ["全部", "打斗音效", "转场音效", "环境音", "古风悬疑配乐", "都市情感配乐", "综艺卡点音效"];

export default function AudioLibrary({ tool }: ToolPageProps) {
  const inShell = isInDesktopShell();
  const [category, setCategory] = useSessionState<string>("audiolib:cat", "全部");
  const [query, setQuery] = useSessionState<string>("audiolib:q", "");
  const debouncedQuery = useDebounced(query, 280);

  const [meta, setMeta] = useState<AudioLibraryMeta>({});
  const [items, setItems] = useState<AudioLibraryItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<unknown>(null);

  // 洛雪音乐桌面原生联动状态
  const [nativeCaps, setNativeCaps] = useState<NativeCapabilities | null>(() => getCachedNativeCapabilities());
  const [detectingNative, setDetectingNative] = useState(false);
  const [launchingLx, setLaunchingLx] = useState(false);
  const [pickingLx, setPickingLx] = useState(false);

  const [activeItem, setActiveItem] = useState<AudioLibraryItem | null>(null);
  const [playToken, setPlayToken] = useState(0);

  const loadLibrary = useCallback(async (cat: string, q: string) => {
    setLoading(true);
    setError(null);
    try {
      const res = await api.get<{ meta?: AudioLibraryMeta; items?: AudioLibraryItem[] }>(
        `/api/v1/creation/audio-library${qs({ category: cat, q: q.trim(), limit: 60 })}`
      );
      setMeta(res.meta || {});
      setItems(res.items || []);
    } catch (e) {
      setError(e);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    loadLibrary(category, debouncedQuery);
  }, [category, debouncedQuery, loadLibrary]);

  const refreshNativeCaps = useCallback(
    async (silent = true) => {
      if (!inShell) return null;
      setDetectingNative(true);
      try {
        const res = await getNativeCapabilities();
        if (res) setNativeCaps(res);
        if (!silent) {
          if (res?.lxMusicDetected) {
            toast.success("已检测到本机洛雪音乐 (lx-music-desktop.exe)");
          } else {
            toast.info("暂未检测到本机洛雪音乐，请点击「挂载本地洛雪目录」一键关联");
          }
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
      if (ev.ok) {
        toast.success("已独立启动原版洛雪音乐桌面端");
      } else if (ev.error) {
        toast.warning(ev.error);
      }
    });
    const unsubSources = onDesktopMessage("lx_music_sources_closed", () => {
      toast.info("洛雪 10 音源管理窗口已关闭，重启洛雪音乐后生效");
    });
    return () => {
      unsubCaps();
      unsubLaunch();
      unsubSources();
    };
  }, [inShell, refreshNativeCaps]);

  const handleLaunchLx = async () => {
    if (inShell) {
      setLaunchingLx(true);
      const sent = openLxMusic();
      if (!sent) {
        setLaunchingLx(false);
        toast.warning("未能与桌面壳通信，请确认正在桌面客户端中运行");
        return;
      }
      window.setTimeout(() => setLaunchingLx(false), 1800);
      return;
    }

    // 非桌面壳下如果后端处于本机模式则尝试通过后端接口拉起，否则优雅提示
    if (meta.localMode) {
      setLaunchingLx(true);
      try {
        const res = await api.post<{ message?: string }>("/api/v1/creation/audio-library/launch-lxmusic", {});
        toast.success(res.message || "已执行本机洛雪音乐唤起");
      } catch (e) {
        toast.error(errMsg(e));
      } finally {
        setLaunchingLx(false);
      }
      return;
    }

    toast.info("当前为浏览器预览模式，请在花花桌面端独立启动原版洛雪音乐；可先使用下方音效与配乐波形试听台。");
  };

  const handleOpenLxSources = () => {
    if (!inShell) {
      toast.info("「洛雪 10 音源管理」需在花花桌面端打开（支持一键拉取 10 路内置音源与导入自定义 .js 音源脚本）。");
      return;
    }
    const sent = openLxMusicSources();
    if (!sent) {
      toast.warning("未能与桌面宿主通信");
    }
  };

  const handlePickLxFolder = async () => {
    if (!inShell) {
      toast.info("当前为浏览器预览模式，无法弹出系统目录选择框；请在花花桌面端挂载本地洛雪目录。");
      return;
    }
    setPickingLx(true);
    try {
      const res = await pickRuntimeFolder("lx-music");
      if (res.cancelled) return;
      if (!res.ok) {
        toast.error(res.error || "所选目录中未找到 lx-music-desktop.exe");
        return;
      }
      if (res.path) {
        api
          .post("/api/v1/runtimes/link", { component: "lx-music", path: res.path }, { skipAuthPrompt: true, skipLicensePrompt: true })
          .catch(() => null);
      }
      toast.success(`已挂载本地洛雪音乐目录：${res.path || ""}`);
      await refreshNativeCaps(true);
    } finally {
      setPickingLx(false);
    }
  };

  const auditionItem = (it: AudioLibraryItem) => {
    setActiveItem(it);
    setPlayToken((t) => t + 1);
  };

  const activeTrack: WaveformTrack | null = useMemo(() => {
    if (!activeItem) return null;
    return {
      id: activeItem.id,
      title: activeItem.name,
      subtitle: `${activeItem.category} · ${activeItem.extension}${activeItem.bpm ? ` · ${activeItem.bpm} BPM` : ""} · ${
        activeItem.source === "local_index" ? "本机索引库" : "内置可听库"
      }`,
      streamUrl: activeItem.streamUrl,
      peaks: deterministicPeaks(activeItem.name, 68),
      durationSec: activeItem.durationSeconds,
      downloadName: `${safeName(activeItem.name, "audio")}.${(activeItem.extension || "wav").toLowerCase()}`,
    };
  }, [activeItem]);

  const cats = meta.categories && meta.categories.length ? meta.categories : FALLBACK_CATS;
  const lxDetected = Boolean(nativeCaps?.lxMusicDetected);

  return (
    <Page className={s.cq}>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="原版洛雪音乐桌面端与 10 音源一键联动，内置精选音效配乐与本机音频索引 Canvas 秒级波形试听"
        badge={
          <Badge tone="info" icon={<Headphones />}>
            内置 {meta.builtinCount || 0} 项
            {meta.mountedIndexCount ? ` · 本机索引 ${meta.mountedIndexCount} 项` : ""}
          </Badge>
        }
        actions={
          <>
            <Button variant="primary" icon={<ExternalLink size={14} />} loading={launchingLx} onClick={handleLaunchLx}>
              独立启动原版洛雪音乐
            </Button>
            <Button icon={<SlidersHorizontal size={14} />} onClick={handleOpenLxSources}>
              洛雪 10 音源管理
            </Button>
            <Button icon={<FolderOpen size={14} />} loading={pickingLx} onClick={handlePickLxFolder}>
              挂载本地洛雪目录
            </Button>
            <Button icon={<RefreshCw size={14} />} onClick={() => loadLibrary(category, debouncedQuery)}>
              刷新
            </Button>
          </>
        }
      />

      <div className="hh-col hh-gap-4">
        {/* 原版洛雪音乐桌面端实时探测与快捷管理卡片 */}
        <Card variant="accent" padding="default">
          <div className="hh-col hh-gap-3">
            <div className="hh-between hh-row-wrap hh-gap-3">
              <div className="hh-col hh-gap-1" style={{ minWidth: 0, flex: "1 1 320px" }}>
                <div className="hh-row-wrap hh-gap-2">
                  <strong style={{ fontSize: "var(--fs-14)", display: "inline-flex", alignItems: "center", gap: 6 }}>
                    <Music size={16} style={{ color: "var(--accent-text)" }} />
                    原版洛雪音乐（lx-music-desktop.exe）与 10 音源中心
                  </strong>
                  {inShell ? (
                    <Badge tone={lxDetected ? "success" : "warning"} dot>
                      {lxDetected ? "已检测到本地洛雪音乐" : "尚未挂载本地洛雪目录"}
                    </Badge>
                  ) : (
                    <Badge tone="info" icon={<Monitor size={12} />}>
                      浏览器预览模式
                    </Badge>
                  )}
                </div>
                <div className="hh-small hh-muted">
                  一键拉起原版洛雪音乐独立播放器，并自动注入本机 10 路音源配置（changqing / flower / grass / huanyin / huibq / ikun / juhe / lx / qdy / sixyin），失败自动智能切换。
                </div>
                {inShell && nativeCaps?.lxMusicPath && (
                  <div className="hh-xs hh-subtle hh-mono hh-ellipsis" title={nativeCaps.lxMusicPath}>
                    当前路径：{nativeCaps.lxMusicPath}
                  </div>
                )}
              </div>

              <div className="hh-row-wrap hh-gap-2">
                <Button variant="primary" size="sm" icon={<ExternalLink size={14} />} loading={launchingLx} onClick={handleLaunchLx}>
                  独立启动原版洛雪音乐
                </Button>
                <Button size="sm" icon={<SlidersHorizontal size={14} />} onClick={handleOpenLxSources}>
                  洛雪 10 音源管理
                </Button>
                <Button size="sm" icon={<FolderOpen size={14} />} loading={pickingLx} onClick={handlePickLxFolder}>
                  挂载本地洛雪目录
                </Button>
                {inShell && (
                  <Button
                    size="sm"
                    variant="ghost"
                    icon={<RefreshCw size={14} />}
                    loading={detectingNative}
                    onClick={() => void refreshNativeCaps(false)}
                  >
                    重新检测
                  </Button>
                )}
              </div>
            </div>

            {!inShell && (
              <Alert tone="info" title="浏览器模式说明">
                当前运行于普通浏览器，无法直接调用系统目录弹窗或拉起独立版洛雪音乐与 10 音源管理窗口；在桌面客户端 <strong>HuahuaToolbox.exe</strong> 中打开即可开箱完整使用。下方内置音频库与波形试听台在浏览器中同样可用。
              </Alert>
            )}
          </div>
        </Card>

        <Toolbar>
          <div className={s.chips}>
            {cats.map((c) => (
              <Tag key={c} active={category === c} onClick={() => setCategory(c)}>
                {c}
              </Tag>
            ))}
          </div>
          <Toolbar.Spacer />
          <SearchInput
            size="sm"
            value={query}
            onChange={setQuery}
            placeholder="检索音效或配乐关键词…"
            style={{ width: 220 }}
          />
        </Toolbar>

        <Panel
          title="Canvas 秒级试听台"
          icon={<AudioLines />}
          subtitle={
            meta.mountedIndexCount
              ? `已自动挂载本机《${meta.mountedIndexLabel || "audio-index.json"}》共 ${meta.mountedIndexCount} 条索引`
              : `内置精选库 ${meta.builtinCount || 0} 项`
          }
        >
          <WaveformPlayer
            track={activeTrack}
            playToken={playToken}
            height={64}
            emptyLabel="点击下方列表中的任意音效或配乐立即波形试听"
          />
        </Panel>

        <Panel title="音效与配乐目录" subtitle={`当前展示 ${items.length} 条`} flush>
          {loading && items.length === 0 ? (
            <div style={{ padding: 16 }}>
              <LoadingBlock rows={6} />
            </div>
          ) : error ? (
            <div style={{ padding: 16 }}>
              <ErrorState error={error} onRetry={() => loadLibrary(category, debouncedQuery)} />
            </div>
          ) : items.length === 0 ? (
            <EmptyState
              cat
              compact
              title="没有找到匹配的音效或配乐"
              description="尝试切换分类标签或缩短检索关键词"
            />
          ) : (
            <Table<AudioLibraryItem>
              flush
              compact
              loading={loading}
              data={items}
              rowKey={(it) => it.id}
              selectedKey={activeItem?.id}
              onRowClick={(it) => auditionItem(it)}
              columns={[
                {
                  key: "name",
                  title: "音效 / 配乐名称",
                  sortValue: (it) => it.name,
                  render: (it) => <span className="hh-strong">{it.name}</span>,
                },
                {
                  key: "category",
                  title: "分类",
                  width: 130,
                  sortValue: (it) => it.category,
                  render: (it) => <Badge tone="accent">{it.category}</Badge>,
                },
                {
                  key: "extension",
                  title: "格式",
                  width: 76,
                  render: (it) => <span className={s.code}>{it.extension}</span>,
                },
                {
                  key: "durationSeconds",
                  title: "时长",
                  width: 90,
                  numeric: true,
                  sortValue: (it) => it.durationSeconds,
                  render: (it) => `${it.durationSeconds}s`,
                },
                {
                  key: "source",
                  title: "来源",
                  width: 110,
                  render: (it) => (
                    <Badge tone={it.source === "local_index" ? "info" : "neutral"}>
                      {it.source === "local_index" ? "本机索引库" : "内置可听库"}
                    </Badge>
                  ),
                },
                {
                  key: "actions",
                  title: "操作",
                  width: 155,
                  render: (it) => (
                    <div className="hh-row" onClick={(e) => e.stopPropagation()}>
                      <Button
                        size="sm"
                        variant={activeItem?.id === it.id ? "primary" : "soft"}
                        icon={<Play />}
                        onClick={() => auditionItem(it)}
                      >
                        试听
                      </Button>
                      <a
                        href={authMediaUrl(it.streamUrl)}
                        download={`${safeName(it.name, "audio")}.${(it.extension || "wav").toLowerCase()}`}
                        className="hh-btn hh-btn--sm"
                      >
                        <Download size={13} />
                      </a>
                    </div>
                  ),
                },
              ]}
            />
          )}
        </Panel>
      </div>
    </Page>
  );
}
