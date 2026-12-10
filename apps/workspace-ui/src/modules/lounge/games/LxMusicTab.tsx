import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  Disc3,
  ExternalLink,
  Flame,
  FolderOpen,
  Headphones,
  Loader2,
  Music,
  Pause,
  Play,
  RefreshCw,
  Search,
  Settings2,
  ShieldCheck,
  Sparkles,
  Volume2,
  VolumeX,
} from "lucide-react";
import { api, errMsg, qs } from "@/core/api";
import {
  isInDesktopShell,
  openInExplorer,
  lxMusicControl,
  openLxMusic,
  openLxMusicSources,
  pickRuntimeFolder,
  type NativeCapabilities,
} from "@/core/desktop";
import { clsx, fmtBytes, fmtDuration } from "@/core/format";
import { useAsync, useSpacePlayPause } from "@/core/hooks";
import { Alert, Badge, Button, KeyValue, toast } from "@/ui";
import type { DramaMusicItem, DramaMusicResponse, LxMusicPlayResult, LxMusicStatus } from "./types";
import s from "../EntertainmentSuite.module.css";

interface Props {
  nativeCaps: NativeCapabilities | null;
  onRefreshNative: () => Promise<any>;
  initialSearchQuery?: string;
  onConsumedInitialSearch?: () => void;
}

const QUICK_SEARCH_PRESETS = [
  "起风了",
  "孤勇者",
  "海阔天空",
  "短剧逆袭高燃",
  "古风虐恋纯音乐",
  "Epic Cinematic Trailer",
];

function isSafeAudioPreviewUrl(raw: string | undefined): boolean {
  const u = String(raw || "").trim();
  if (!u) return false;
  if (u.toLowerCase().includes("example.invalid")) return false;
  return u.startsWith("https://") || u.startsWith("http://") || u.startsWith("/");
}

export function LxMusicTab({
  nativeCaps,
  onRefreshNative,
  initialSearchQuery,
  onConsumedInitialSearch,
}: Props) {
  const inShell = isInDesktopShell();
  const audioRef = useRef<HTMLAudioElement | null>(null);
  const consumedQueryRef = useRef<string>("");
  const scopeRef = useRef<HTMLDivElement | null>(null);

  const [launching, setLaunching] = useState(false);
  const [mounting, setMounting] = useState(false);
  const [searchInput, setSearchInput] = useState(initialSearchQuery || "");
  const [moodFilter, setMoodFilter] = useState("");
  const [bgmSearch, setBgmSearch] = useState("");

  const [playingTrackKey, setPlayingTrackKey] = useState<string>("");
  const [loadingTrackKey, setLoadingTrackKey] = useState<string>("");
  const [nowPlaying, setNowPlaying] = useState<LxMusicPlayResult | null>(null);
  const [isPlaying, setIsPlaying] = useState(false);
  const [currentTime, setCurrentTime] = useState(0);
  const [duration, setDuration] = useState(0);
  const [volume, setVolume] = useState(0.85);
  const [muted, setMuted] = useState(false);

  const { data, loading, reload } = useAsync<{ status?: LxMusicStatus }>(
    () =>
      api<{ status?: LxMusicStatus }>("/api/v1/ecosystem/lx-music/status").catch(() => ({
        status: undefined,
      })),
    []
  );

  const {
    data: bgmData,
    loading: bgmLoading,
    reload: reloadBgm,
  } = useAsync<DramaMusicResponse>(
    () =>
      api<DramaMusicResponse>(
        `/api/v1/drama-intel/music${qs({
          period: "weekly",
          mood: moodFilter,
          limit: 36,
        })}`,
        { skipAuthPrompt: true, skipLicensePrompt: true }
      ).catch(() => ({ items: [], moodStats: [] })),
    [moodFilter]
  );

  const st = data?.status;
  const detected = Boolean(st?.detected || nativeCaps?.lxMusicDetected);
  const exePath = st?.exePath || nativeCaps?.lxMusicPath || "";
  const dataDir = st?.dataDir || "%LOCALAPPDATA%\\HuahuaToolbox\\lx-music-data";

  const bgmItems = useMemo(() => {
    const list = bgmData?.items || [];
    const q = bgmSearch.trim().toLowerCase();
    if (!q) return list;
    return list.filter(
      (it) =>
        it.title.toLowerCase().includes(q) ||
        it.artist.toLowerCase().includes(q) ||
        (it.moodLabel || "").toLowerCase().includes(q) ||
        (it.linkedDramas || []).some((d) => d.toLowerCase().includes(q))
    );
  }, [bgmData?.items, bgmSearch]);

  const moods = useMemo(() => {
    const rawList = bgmData?.filterOptions?.moods?.length
      ? bgmData.filterOptions.moods.map((m) => ({
          key: String(m.code || m.key || "").trim(),
          label: String(m.shortLabel || m.name || m.label || m.code || m.key || "").trim(),
        }))
      : (bgmData?.moodStats || []).map((m) => ({
          key: String(m.moodCategory || m.mood || "").trim(),
          label: String(m.moodLabel || m.label || m.moodCategory || m.mood || "").trim(),
        }));
    const seen = new Set<string>();
    return rawList.filter((m) => {
      if (!m.key || !m.label || seen.has(m.key)) return false;
      seen.add(m.key);
      return true;
    });
  }, [bgmData]);

  const handlePlayTrack = useCallback(
    async (title: string, artist = "", rawQuery = "", trackKey = "") => {
      const q = (rawQuery || `${title} ${artist}`).trim();
      if (!q) {
        toast.warning("请输入要搜索播放的歌曲名、歌手或氛围关键词");
        return;
      }
      const key = trackKey || q;
      const desktopLaunched = inShell ? openLxMusic(q, title || q, artist) : false;
      setLoadingTrackKey(key);
      try {
        const res = await api<{ ok?: boolean; result?: LxMusicPlayResult }>("/api/v1/ecosystem/lx-music/play", {
          method: "POST",
          body: { title: title || q, artist, query: q, skipLaunch: desktopLaunched },
        });
        const r = res?.result;
        if (!r) {
          toast.warning("未返回有效播放结果");
          return;
        }
        const safePreview = isSafeAudioPreviewUrl(r.previewUrl) ? r.previewUrl : "";
        const normalized: LxMusicPlayResult = {
          ...r,
          lxLaunched: Boolean(r.lxLaunched || desktopLaunched),
          previewUrl: safePreview,
        };
        setNowPlaying(normalized);
        setPlayingTrackKey(key);

        if (safePreview && audioRef.current) {
          audioRef.current.src = safePreview;
          audioRef.current.currentTime = 0;
          audioRef.current.volume = muted ? 0 : volume;
          audioRef.current
            .play()
            .then(() => setIsPlaying(true))
            .catch(() => setIsPlaying(false));
        } else {
          setIsPlaying(false);
        }

        toast.success(r.message || `已发送「${q}」至洛雪音乐`);
      } catch (e) {
        toast.error("播放联动失败：" + errMsg(e));
      } finally {
        setLoadingTrackKey("");
      }
    },
    [inShell, muted, volume]
  );

  // 自动消费来自休闲娱乐入口柱状卡的快捷搜索词
  useEffect(() => {
    const q = (initialSearchQuery || "").trim();
    if (!q || consumedQueryRef.current === q) return;
    consumedQueryRef.current = q;
    setSearchInput(q);
    void handlePlayTrack(q, "", q, `search:${q}`);
    onConsumedInitialSearch?.();
  }, [initialSearchQuery, handlePlayTrack, onConsumedInitialSearch]);

  useEffect(() => {
    if (!audioRef.current) return;
    audioRef.current.volume = muted ? 0 : volume;
  }, [volume, muted]);

  const toggleAudioPlayback = () => {
    const el = audioRef.current;
    if (!el || !nowPlaying?.previewUrl) return;
    if (el.paused) {
      el.play()
        .then(() => setIsPlaying(true))
        .catch(() => toast.warning("浏览器阻止自动播放，请再次点击播放"));
    } else {
      el.pause();
      setIsPlaying(false);
    }
  };

  // 空格 = 播放 / 暂停：有试听音频时控制试听，否则控制后台运行的洛雪
  useSpacePlayPause(scopeRef, () => {
    if (nowPlaying?.previewUrl && audioRef.current) {
      toggleAudioPlayback();
      return;
    }
    if (inShell && lxMusicControl("togglePlay")) {
      setIsPlaying((v) => !v);
      return;
    }
    toast.info("先点一首歌开始播放，之后可按空格暂停 / 继续");
  });

  const handleLaunch = async () => {
    setLaunching(true);
    try {
      if (inShell && nativeCaps?.lxMusicDetected && openLxMusic()) {
        toast.success("正在启动独立版洛雪音乐（已注入 HUAHUA_MUSIC_DATA）");
        window.setTimeout(() => setLaunching(false), 1100);
        return;
      }
      const res = await api<{ ok?: boolean; status?: LxMusicStatus }>("/api/v1/ecosystem/lx-music/launch", {
        method: "POST",
        body: {},
      });
      toast.success(`已启动内置洛雪音乐${res?.status?.pid ? `（PID ${res.status.pid}）` : ""}`);
      reload({ silent: true });
    } catch (e) {
      toast.error("启动洛雪音乐失败：" + errMsg(e));
    } finally {
      setLaunching(false);
    }
  };

  const handleMount = async () => {
    if (!inShell) {
      toast.info("请在花花桌面端选择本地 tools\\lx-music 目录完成挂载。");
      return;
    }
    setMounting(true);
    try {
      const picked = await pickRuntimeFolder("lx-music");
      if (picked.cancelled) return;
      if (!picked.ok || !picked.path) {
        toast.error(picked.error || "所选目录未包含 lx-music-desktop.exe");
        return;
      }
      await api("/api/v1/ecosystem/lx-music/mount", {
        method: "POST",
        body: { path: picked.path },
      }).catch(() => null);
      toast.success(`已挂载洛雪音乐目录：${picked.path}`);
      await Promise.all([reload({ silent: true }), onRefreshNative()]);
    } finally {
      setMounting(false);
    }
  };

  const handleLocate = () => {
    if (!exePath) {
      toast.warning("尚未检测到本机洛雪音乐路径，请先点击「挂载目录」。");
      return;
    }
    if (!inShell) {
      toast.info(`本机路径：${exePath}`);
      return;
    }
    openInExplorer(exePath, true);
  };

  return (
    <div className={s.musicStudioWrap} ref={scopeRef}>
      {/* 隐藏原生 audio 引擎 */}
      <audio
        ref={audioRef}
        onTimeUpdate={(e) => setCurrentTime(e.currentTarget.currentTime || 0)}
        onLoadedMetadata={(e) => setDuration(e.currentTarget.duration || 0)}
        onPlay={() => setIsPlaying(true)}
        onPause={() => setIsPlaying(false)}
        onEnded={() => setIsPlaying(false)}
      />

      {/* 顶部声学搜索与一键联动启动舞台 */}
      <section className={s.musicHeroBanner}>
        <div className={s.musicHeroTop}>
          <div className={s.musicHeroBrand}>
            <div className={s.musicHeroVinyl}>
              <Disc3 size={24} className={isPlaying ? s.spinSlow : undefined} />
            </div>
            <div>
              <div className="hh-row-wrap hh-gap-2">
                <h2 className={s.musicHeroTitle}>洛雪音乐全屏点歌台</h2>
                <Badge tone={detected ? "success" : "info"} dot>
                  {detected ? (st?.running ? `洛雪运行中 · PID ${st.pid}` : "内置洛雪已就绪") : "在线试听模式"}
                </Badge>
                {st?.bootstrapDetected && (
                  <Badge tone="accent" icon={<ShieldCheck size={12} />}>
                    10 音源自动聚合
                  </Badge>
                )}
              </div>
              <p className={s.musicHeroSub}>
                直接搜歌或点击下方爆款短剧 BGM，即刻联动本机内置洛雪音乐搜索播放，并同步开启内置音频试听。
              </p>
            </div>
          </div>

          <div className="hh-row-wrap hh-gap-2">
            <Button variant="primary" icon={<ExternalLink size={14} />} loading={launching} onClick={handleLaunch}>
              一键启动洛雪音乐
            </Button>
            {inShell && (
              <Button
                size="sm"
                variant="secondary"
                icon={<Settings2 size={14} />}
                onClick={() => {
                  if (!openLxMusicSources()) toast.warning("请在桌面客户端中打开 10 音源管理对话框");
                }}
              >
                音源管理
              </Button>
            )}
            <Button size="sm" variant="secondary" icon={<FolderOpen size={14} />} loading={mounting} onClick={handleMount}>
              挂载目录
            </Button>
            {exePath && (
              <Button size="sm" variant="ghost" icon={<FolderOpen size={14} />} onClick={handleLocate}>
                定位程序
              </Button>
            )}
            <Button
              size="sm"
              variant="ghost"
              icon={<RefreshCw size={14} />}
              loading={loading}
              onClick={() => {
                reload();
                void onRefreshNative();
              }}
            >
              检测
            </Button>
          </div>
        </div>

        {/* 直连搜索条 */}
        <form
          className={s.musicSearchForm}
          onSubmit={(e) => {
            e.preventDefault();
            void handlePlayTrack(searchInput.trim(), "", searchInput.trim(), `search:${searchInput.trim()}`);
          }}
        >
          <div className={s.musicSearchBox}>
            <Search size={17} className={s.musicSearchIcon} />
            <input
              type="text"
              className={s.musicSearchInput}
              value={searchInput}
              onChange={(e) => setSearchInput(e.target.value)}
              placeholder="输入歌名、歌手或短剧氛围关键词（如：起风了、周杰伦、古风虐恋燃曲）回车直播…"
            />
          </div>
          <Button
            type="submit"
            variant="primary"
            size="lg"
            icon={loadingTrackKey.startsWith("search:") ? <Loader2 size={15} className={s.spinFast} /> : <Play size={15} />}
            disabled={!searchInput.trim() || Boolean(loadingTrackKey)}
          >
            搜歌直播
          </Button>
        </form>

        <div className={s.musicQuickChips}>
          <span className={s.musicQuickLabel}>热门直搜：</span>
          {QUICK_SEARCH_PRESETS.map((q) => (
            <button
              key={q}
              type="button"
              className={s.musicQuickChip}
              onClick={() => {
                setSearchInput(q);
                void handlePlayTrack(q, "", q, `search:${q}`);
              }}
            >
              <Sparkles size={11} />
              <span>{q}</span>
            </button>
          ))}
        </div>
      </section>

      {/* 即时内置试听播放器条 */}
      {nowPlaying && (
        <section className={s.audioDock}>
          <div className={s.audioDockLeft}>
            <div className={s.audioArtwork}>
              {nowPlaying.artworkUrl ? (
                <img src={nowPlaying.artworkUrl} alt={nowPlaying.matchedTrack || nowPlaying.title} />
              ) : (
                <Headphones size={22} />
              )}
            </div>
            <div className={s.audioMeta}>
              <strong className={s.audioTitle}>{nowPlaying.matchedTrack || nowPlaying.title}</strong>
              <span className={s.audioArtist}>
                {nowPlaying.matchedArtist || nowPlaying.artist || "洛雪音乐实时检索"} · {nowPlaying.message}
              </span>
            </div>
          </div>

          <div className={s.audioDockCenter}>
            <button
              type="button"
              className={s.audioPlayBtn}
              disabled={!nowPlaying.previewUrl}
              onClick={toggleAudioPlayback}
              title={nowPlaying.previewUrl ? (isPlaying ? "暂停试听" : "播放试听") : "已交由本机洛雪音乐客户端播放"}
            >
              {isPlaying ? <Pause size={16} /> : <Play size={16} />}
            </button>
            <span className={s.audioTime}>{fmtDuration(Math.floor(currentTime))}</span>
            <input
              type="range"
              className={s.audioSeek}
              min={0}
              max={Math.max(1, duration || 30)}
              step={0.1}
              value={Math.min(currentTime, duration || 30)}
              disabled={!nowPlaying.previewUrl}
              onChange={(e) => {
                const t = Number(e.target.value);
                setCurrentTime(t);
                if (audioRef.current) audioRef.current.currentTime = t;
              }}
            />
            <span className={s.audioTime}>{fmtDuration(Math.floor(duration || 0))}</span>
          </div>

          <div className={s.audioDockRight}>
            <button
              type="button"
              className={s.audioMuteBtn}
              onClick={() => setMuted((m) => !m)}
              title={muted ? "取消静音" : "静音"}
            >
              {muted || volume === 0 ? <VolumeX size={15} /> : <Volume2 size={15} />}
            </button>
            <input
              type="range"
              className={s.audioVol}
              min={0}
              max={1}
              step={0.05}
              value={muted ? 0 : volume}
              onChange={(e) => {
                setMuted(false);
                setVolume(Number(e.target.value));
              }}
            />
            <Badge tone={nowPlaying.lxLaunched ? "success" : "accent"} dot>
              {nowPlaying.lxLaunched ? "已唤起洛雪" : nowPlaying.previewUrl ? "试听就绪" : "已复制曲目"}
            </Badge>
          </div>
        </section>
      )}

      {/* 爆款短剧 BGM 一键快播卡片墙（零 example.invalid，全卡片点击直连 LX Music + 内置试听） */}
      <section className={s.bgmSection}>
        <div className={s.bgmHeader}>
          <div className="hh-row-wrap hh-gap-2">
            <h3 className={s.bgmHeading}>
              <Flame size={17} />
              爆款短剧 BGM 一键快播墙
            </h3>
            <Badge tone="accent">{bgmItems.length} 首精选曲目</Badge>
          </div>

          <div className="hh-row-wrap hh-gap-2">
            <div className={s.bgmFilterInputWrap}>
              <Search size={13} />
              <input
                type="text"
                value={bgmSearch}
                onChange={(e) => setBgmSearch(e.target.value)}
                placeholder="筛选歌名 / 情绪 / 关联短剧…"
              />
            </div>
            <Button size="sm" variant="ghost" icon={<RefreshCw size={13} />} loading={bgmLoading} onClick={() => reloadBgm()}>
              刷新榜单
            </Button>
          </div>
        </div>

        {moods.length > 0 && (
          <div className={s.filterPillsRow}>
            <button
              type="button"
              className={clsx(s.filterPill, moodFilter === "" && s.filterPillActive)}
              onClick={() => setMoodFilter("")}
            >
              全部情绪
            </button>
            {moods.map((m) => (
              <button
                key={m.key}
                type="button"
                className={clsx(s.filterPill, moodFilter === m.key && s.filterPillActive)}
                onClick={() => setMoodFilter(m.key)}
              >
                {m.label}
              </button>
            ))}
          </div>
        )}

        {bgmLoading && bgmItems.length === 0 ? (
          <div className={s.bgmEmpty}>正在拉取本周爆款短剧热歌榜…</div>
        ) : bgmItems.length === 0 ? (
          <div className={s.bgmEmpty}>暂无匹配曲目，可直接在上方搜索任意歌名即刻播放。</div>
        ) : (
          <div className={s.bgmCardGrid}>
            {bgmItems.map((item: DramaMusicItem, idx) => {
              const key = item.id || `${item.title}-${idx}`;
              const active = playingTrackKey === key;
              const busy = loadingTrackKey === key;
              return (
                <button
                  key={key}
                  type="button"
                  className={clsx(s.bgmCard, active && s.bgmCardActive)}
                  onClick={() => void handlePlayTrack(item.title, item.artist, `${item.title} ${item.artist}`, key)}
                >
                  <div className={s.bgmCardTop}>
                    <span className={clsx(s.bgmRank, idx < 3 && s.bgmRankTop)}>#{item.rank || idx + 1}</span>
                    <div className={s.bgmCardTitleWrap}>
                      <strong className={s.bgmCardTitle} title={item.title}>
                        {item.title}
                      </strong>
                      <span className={s.bgmCardArtist} title={item.artist}>
                        {item.artist || "精选配乐"}
                      </span>
                    </div>
                    <span className={s.bgmPlayCircle}>
                      {busy ? (
                        <Loader2 size={14} className={s.spinFast} />
                      ) : active && isPlaying ? (
                        <Pause size={14} />
                      ) : (
                        <Play size={14} />
                      )}
                    </span>
                  </div>

                  <div className={s.bgmCardMeta}>
                    {item.moodLabel && <Badge tone="accent">{item.moodLabel}</Badge>}
                    {item.bpm ? <Badge tone="neutral">{item.bpm} BPM</Badge> : null}
                    {item.durationSec ? <Badge tone="neutral">{fmtDuration(item.durationSec)}</Badge> : null}
                    {item.commercialSafe && <Badge tone="success">可商用</Badge>}
                  </div>

                  {item.linkedDramas && item.linkedDramas.length > 0 && (
                    <div className={s.bgmCardDrama} title={item.linkedDramas.join(" / ")}>
                      热用短剧：{item.linkedDramas.slice(0, 2).join(" · ")}
                    </div>
                  )}
                </button>
              );
            })}
          </div>
        )}
      </section>

      {/* 底部折叠运行环境诊断 */}
      <details className={s.runtimeDetails}>
        <summary>
          <Music size={14} />
          <span>洛雪音乐本机环境诊断与路径信息</span>
        </summary>
        <div className={s.runtimeDetailsBody}>
          <KeyValue
            items={[
              ["可执行程序路径", exePath || "未检测到（点击上方「挂载目录」选择 lx-music 文件夹）"],
              ["数据目录 (HUAHUA_MUSIC_DATA)", dataDir],
              [
                "花花集成引导 (huahua-bootstrap.cjs)",
                st?.bootstrapDetected ? "已检测 · 自动挂载 10 源聚合与本地下载" : "标准版 / 未检测",
              ],
              ["程序体积", st?.exeSizeBytes ? fmtBytes(st.exeSizeBytes) : detected ? "已就绪" : "—"],
            ]}
          />
          {!detected && (
            <Alert tone="warning" style={{ marginTop: 10 }} title="未在默认目录检测到 lx-music-desktop.exe">
              在线试听功能可直接使用；如需完整无损下载与 10 音源聚合，点击上方「挂载目录」选择本机 <code>tools\lx-music</code> 即可。
            </Alert>
          )}
        </div>
      </details>
    </div>
  );
}
