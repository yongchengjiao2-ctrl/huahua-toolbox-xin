import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import {
  CheckCircle2,
  Copy,
  ExternalLink,
  Flame,
  Headphones,
  Music,
  Pause,
  Play,
  RefreshCw,
  Search,
  ShieldCheck,
  Sparkles,
  Volume2,
  X,
} from "lucide-react";
import { api, errMsg, qs } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import { isInDesktopShell, openLxMusic } from "@/core/desktop";
import { clsx } from "@/core/format";
import {
  Badge,
  Button,
  EmptyState,
  ErrorState,
  Input,
  LoadingBlock,
  Panel,
  Segmented,
  toast,
} from "@/ui";
import {
  INTEL_API_PREFIX,
  MUSIC_MARKET_OPTIONS,
  MUSIC_MOOD_OPTIONS,
  PERIOD_OPTIONS,
  copyTextToClipboard,
  formatEpDuration,
  formatHeatW,
  getMoodMeta,
  type ChartDrillPreset,
  type IntelMarket,
  type IntelMoodCategory,
  type IntelPeriod,
  type MusicIntelItem,
  type MusicResponse,
} from "../intelLib";
import s from "../overseas.module.css";
import st from "../intel.module.css";

interface Props {
  refreshToken: number;
  onOpenImport: (kind: "drama" | "music") => void;
  onDrillDrama: (preset: ChartDrillPreset) => void;
}

interface LxPlayResult {
  query: string;
  title: string;
  artist?: string;
  lxDetected: boolean;
  lxLaunched: boolean;
  previewUrl?: string;
  artworkUrl?: string;
  matchedTrack?: string;
  matchedArtist?: string;
  message: string;
}

interface LibraryMatchEntry {
  matched: boolean;
  sourceType?: "cloud" | "local";
  cloudTrack?: {
    id: string;
    title: string;
    artist?: string;
    streamUrl: string;
  };
  localTrack?: {
    id: string;
    name: string;
    streamUrl: string;
    streamV2Url?: string;
  };
}

interface NowPlayingState {
  title: string;
  artist: string;
  artworkUrl?: string;
  previewUrl?: string;
  lxLaunched: boolean;
  sourceLabel?: string;
  message: string;
}

function isPlayableUrl(u?: string): boolean {
  if (!u) return false;
  const trimmed = u.trim();
  if (/example\.invalid/i.test(trimmed)) return false;
  return /^https?:\/\//i.test(trimmed) || trimmed.startsWith("/api/");
}

function fmtAudioTime(sec: number): string {
  if (!Number.isFinite(sec) || sec < 0) return "0:00";
  const m = Math.floor(sec / 60);
  const r = Math.floor(sec % 60);
  return `${m}:${String(r).padStart(2, "0")}`;
}

function invokeLxDirect(query: string, title?: string, artist?: string): boolean {
  if (!isInDesktopShell()) return false;
  try {
    return Boolean(openLxMusic(query, title, artist));
  } catch {
    return false;
  }
}

export function DramaMusicTab({ refreshToken, onDrillDrama }: Props) {
  const [market, setMarket] = useState<IntelMarket>("all");
  const [period, setPeriod] = useState<IntelPeriod>("daily");
  const [mood, setMood] = useState<IntelMoodCategory>("");
  const [searchDraft, setSearchDraft] = useState("");
  const [search, setSearch] = useState("");

  const [resp, setResp] = useState<MusicResponse | null>(null);
  const [libMatches, setLibMatches] = useState<Record<string, LibraryMatchEntry>>({});
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");

  // 一键即听播放器 + 洛雪音乐直连状态（底部音乐提示 5 秒自动渐隐消失）
  const [playingKey, setPlayingKey] = useState("");
  const [nowPlaying, setNowPlaying] = useState<NowPlayingState | null>(null);
  const [promptVisible, setPromptVisible] = useState(false);
  const [promptFading, setPromptFading] = useState(false);
  const [promptSeq, setPromptSeq] = useState(0);
  const [promptHovered, setPromptHovered] = useState(false);
  const [audioPlaying, setAudioPlaying] = useState(false);
  const [audioTime, setAudioTime] = useState(0);
  const [audioDuration, setAudioDuration] = useState(0);
  const audioRef = useRef<HTMLAudioElement | null>(null);
  const reqSeqRef = useRef(0);

  useEffect(() => {
    const id = window.setTimeout(() => setSearch(searchDraft), 220);
    return () => window.clearTimeout(id);
  }, [searchDraft]);

  const queryParams = useMemo(
    () => ({
      period,
      market,
      mood: mood || undefined,
      search: search.trim() || undefined,
    }),
    [period, market, mood, search]
  );

  const matchWithHuahuaAudioLib = useCallback(async (list: MusicIntelItem[]) => {
    if (!list.length) {
      setLibMatches({});
      return;
    }
    try {
      const res = await api.post<{ matches?: Record<string, LibraryMatchEntry> }>(
        "/api/v1/creation/audio-library/match-trending",
        {
          items: list.map((m) => ({
            id: m.id,
            title: m.title,
            artist: m.artist,
            linkedDramas: m.linkedDramas || [],
          })),
        },
        { skipAuthPrompt: true, skipLicensePrompt: true }
      );
      setLibMatches(res?.matches || {});
    } catch {
      /* non-fatal */
    }
  }, []);

  const loadMusic = useCallback(async () => {
    const seq = ++reqSeqRef.current;
    setLoading(true);
    setError("");
    try {
      const data = await api.get<MusicResponse>(`${INTEL_API_PREFIX}/music${qs(queryParams)}`);
      if (seq !== reqSeqRef.current) return;
      setResp(data);
      void matchWithHuahuaAudioLib(data?.items || []);
    } catch (err) {
      if (seq !== reqSeqRef.current) return;
      setError(errMsg(err) || "加载热门短剧音乐榜失败");
    } finally {
      if (seq === reqSeqRef.current) setLoading(false);
    }
  }, [queryParams, matchWithHuahuaAudioLib]);

  useEffect(() => {
    void loadMusic();
  }, [loadMusic, refreshToken]);

  // 同步底部真实 <audio> 播放器
  useEffect(() => {
    const el = audioRef.current;
    if (!el) return;
    if (!nowPlaying?.previewUrl || !isPlayableUrl(nowPlaying.previewUrl)) {
      el.pause();
      setAudioPlaying(false);
      setAudioTime(0);
      setAudioDuration(0);
      return;
    }
    el.src = nowPlaying.previewUrl;
    el.currentTime = 0;
    el.play()
      .then(() => setAudioPlaying(true))
      .catch(() => setAudioPlaying(false));
  }, [nowPlaying?.previewUrl, nowPlaying?.title]);

  const showPromptBanner = useCallback((next: NowPlayingState) => {
    setNowPlaying(next);
    setPromptVisible(true);
    setPromptFading(false);
    setPromptSeq((n) => n + 1);
  }, []);

  // 底部音乐提示条 5 秒后自动平滑渐隐消失（鼠标悬停时暂缓渐隐，移开后自动渐隐）
  useEffect(() => {
    if (!promptVisible || !nowPlaying || promptHovered) {
      if (promptHovered && promptFading) setPromptFading(false);
      return;
    }
    const fadeTimer = window.setTimeout(() => {
      setPromptFading(true);
    }, 4350);
    const hideTimer = window.setTimeout(() => {
      setPromptVisible(false);
      setPromptFading(false);
    }, 5000);
    return () => {
      window.clearTimeout(fadeTimer);
      window.clearTimeout(hideTimer);
    };
  }, [promptVisible, nowPlaying, promptSeq, promptHovered, promptFading]);

  const resolveMatchedStreamUrl = (itemId?: string): { url: string; label: string } => {
    if (!itemId) return { url: "", label: "" };
    const hit = libMatches[itemId];
    if (!hit?.matched) return { url: "", label: "" };
    if (hit.cloudTrack?.streamUrl) {
      return { url: authMediaUrl(hit.cloudTrack.streamUrl), label: "花花云端曲库秒播" };
    }
    const rawLocal = hit.localTrack?.streamV2Url || hit.localTrack?.streamUrl;
    if (rawLocal) {
      return { url: authMediaUrl(rawLocal), label: "花花曲库直连秒播" };
    }
    return { url: "", label: "" };
  };

  /**
   * 单击歌曲行 / 「立即听歌」 / 「洛雪直播」：
   * 1. 若花花音乐库已收录（streamV2Url / cloud streamUrl），立即在底部播放器秒播全曲；
   * 2. 同步调用 openLxMusic(query, cleanTitle, cleanArtist) 单实例拉起洛雪音乐搜索并播放该曲目，后端 skipLaunch 防多开！
   */
  const handleInstantListen = async (
    title: string,
    artist = "",
    opts?: { itemId?: string; forceLxToast?: boolean; customQuery?: string }
  ) => {
    const cleanTitle = title.trim() || (opts?.customQuery || "").trim();
    const cleanArtist = artist.trim();
    const query = (opts?.customQuery || `${cleanTitle} ${cleanArtist}`).trim();
    if (!query) {
      toast.warning("请输入要搜索播放的曲名或歌手");
      return;
    }

    const matchedLib = resolveMatchedStreamUrl(opts?.itemId);
    const desktopLaunched = invokeLxDirect(query, cleanTitle, cleanArtist);

    // 若曲库命中真实音频流，零延迟直接开播！
    if (matchedLib.url) {
      showPromptBanner({
        title: cleanTitle,
        artist: cleanArtist || "短剧热门配乐",
        previewUrl: matchedLib.url,
        lxLaunched: desktopLaunched,
        sourceLabel: matchedLib.label,
        message: desktopLaunched ? `${matchedLib.label} · 已同步直连洛雪音乐` : matchedLib.label,
      });
    }

    const key = `${cleanTitle}|${cleanArtist}`;
    setPlayingKey(key);
    try {
      const data = await api.post<{ ok?: boolean; result?: LxPlayResult }>(
        "/api/v1/ecosystem/lx-music/play",
        {
          title: cleanTitle,
          artist: cleanArtist,
          query,
          skipLaunch: desktopLaunched,
        },
        { skipLicensePrompt: true }
      );
      const r = data?.result;
      const remotePreview = isPlayableUrl(r?.previewUrl) ? r!.previewUrl! : "";
      const finalStreamUrl = matchedLib.url || remotePreview;
      const launched = desktopLaunched || Boolean(r?.lxLaunched);

      showPromptBanner({
        title: r?.matchedTrack || r?.title || cleanTitle,
        artist: r?.matchedArtist || r?.artist || cleanArtist || "短剧热门配乐",
        artworkUrl: r?.artworkUrl || "",
        previewUrl: finalStreamUrl,
        lxLaunched: launched,
        sourceLabel: matchedLib.label || (remotePreview ? "在线高清试听" : ""),
        message: r?.message || (launched ? "已在洛雪音乐中直连搜索播放" : "正在试听该热门曲目"),
      });

      if (finalStreamUrl || launched) {
        toast.success(
          matchedLib.url && launched
            ? `正在内置播放器试听「${cleanTitle}」，并已同步在洛雪音乐直连播放`
            : r?.message || `正在播放「${cleanTitle}」`
        );
      } else if (opts?.forceLxToast) {
        await copyTextToClipboard(query);
        toast.info(`已发送播放请求「${query}」，桌面客户端挂载洛雪音乐后可一键直播`);
      }
    } catch (err) {
      if (!matchedLib.url && !desktopLaunched) {
        toast.error(errMsg(err), { title: "播放请求失败" });
      }
    } finally {
      setPlayingKey("");
    }
  };

  const handleSearchPlaySubmit = (e: FormEvent) => {
    e.preventDefault();
    if (!searchDraft.trim()) return;
    void handleInstantListen(searchDraft.trim(), "", { customQuery: searchDraft.trim(), forceLxToast: true });
  };

  const handleToggleAudio = () => {
    const el = audioRef.current;
    if (!el || !nowPlaying?.previewUrl) return;
    if (el.paused) {
      el.play().then(() => setAudioPlaying(true)).catch(() => undefined);
    } else {
      el.pause();
      setAudioPlaying(false);
    }
  };

  const handleSeekAudio = (val: number) => {
    const el = audioRef.current;
    if (!el || !Number.isFinite(val)) return;
    el.currentTime = val;
    setAudioTime(val);
  };

  const handleCopyTrack = async (m: MusicIntelItem) => {
    const copyStr = `${m.title} - ${m.artist || "未知歌手"} | ${m.dropHookHint || "高潮卡点"} | ${m.bpm > 0 ? `${m.bpm} BPM` : ""}`;
    const ok = await copyTextToClipboard(copyStr);
    if (ok) toast.success(`已复制「${m.title}」曲名与卡点`);
  };

  const items = resp?.items || [];

  return (
    <div className={clsx("hh-col hh-gap-3", nowPlaying && promptVisible && s.musicHasMiniPlayer)}>
      {/* 顶部一键搜歌直连洛雪直播条 */}
      <form className={s.musicSearchBar} onSubmit={handleSearchPlaySubmit}>
        <div className={s.musicSearchInput}>
          <Input
            size="sm"
            value={searchDraft}
            onChange={(e) => setSearchDraft(e.target.value)}
            placeholder="输入任意歌名 / 歌手 / 情绪卡点，回车即刻内置试听并一键打开洛雪音乐直连播放…"
            icon={<Search size={14} />}
          />
        </div>
        <Button
          type="submit"
          size="sm"
          variant="primary"
          icon={<Headphones size={13} />}
          disabled={!searchDraft.trim()}
          loading={playingKey === `${searchDraft.trim()}|`}
        >
          立即听歌 · 洛雪直播
        </Button>
      </form>

      <div className={st.controlBar}>
        <div className={st.controlGroup}>
          <Segmented items={MUSIC_MARKET_OPTIONS} value={market} onChange={setMarket} />
          <Segmented
            items={PERIOD_OPTIONS.map((p) => ({ value: p.value, label: p.label }))}
            value={period}
            onChange={setPeriod}
          />
        </div>

        <div className={st.boardPills} role="tablist" aria-label="情绪卡点筛选">
          {MUSIC_MOOD_OPTIONS.map((opt) => (
            <button
              key={opt.code || "all"}
              type="button"
              role="tab"
              aria-selected={mood === opt.code}
              className={clsx(st.boardPill, mood === opt.code && st.boardPillActive)}
              onClick={() => setMood(opt.code)}
            >
              {opt.label}
            </button>
          ))}
        </div>
      </div>

      {error && <ErrorState error={error} onRetry={loadMusic} />}

      {/* 热门短剧配乐榜：单击任意行即刻内置试听 + 直连洛雪播放 */}
      <Panel
        flush
        icon={<Music />}
        title="热门短剧配乐榜（点击任意歌曲即刻试听 & 直连洛雪播放）"
        subtitle={<Badge tone="accent">{resp?.total ?? items.length} 首</Badge>}
        actions={
          <Button size="sm" variant="ghost" icon={<RefreshCw size={13} />} onClick={loadMusic} disabled={loading}>
            刷新
          </Button>
        }
      >
        {loading && !resp ? (
          <div style={{ padding: 16 }}>
            <LoadingBlock rows={6} label="正在加载热门配乐榜" />
          </div>
        ) : items.length === 0 ? (
          <EmptyState
            cat
            title="没有匹配的热门配乐"
            description="可在上方搜索框输入任意歌曲并点击「立即听歌 · 洛雪直播」全网检索播放"
          />
        ) : (
          <div className="hh-table-wrap hh-table-wrap--flush">
            <table className="hh-table hh-table--clickable">
              <thead>
                <tr>
                  <th style={{ width: 64 }}>排名</th>
                  <th>曲名 / 歌手（点击整行即听）</th>
                  <th style={{ width: 150 }}>情绪 / 卡点</th>
                  <th style={{ width: 118 }}>音源 / 版权</th>
                  <th style={{ width: 96 }}>热度</th>
                  <th style={{ width: 150 }}>关联爆款短剧</th>
                  <th style={{ width: 220, textAlign: "right" }}>一键试听 / 洛雪直连</th>
                </tr>
              </thead>
              <tbody>
                {items.map((m) => {
                  const moodMeta = getMoodMeta(m.moodCategory, m.moodLabel);
                  const rowKey = `${m.title}|${m.artist || ""}`;
                  const isRowLoading = playingKey === rowKey;
                  const isCurrent = nowPlaying?.title === m.title;
                  const isLibHit = Boolean(libMatches[m.id]?.matched);
                  const topCls = m.rank === 1 ? st.rankTop1 : m.rank === 2 ? st.rankTop2 : m.rank === 3 ? st.rankTop3 : "";
                  return (
                    <tr
                      key={m.id}
                      className={clsx(s.musicRow, isCurrent && s.musicRowPlaying)}
                      onClick={() => void handleInstantListen(m.title, m.artist || "", { itemId: m.id })}
                    >
                      <td>
                        <span className={clsx(st.rankNum, topCls)}>{m.rank > 0 ? m.rank : "-"}</span>
                      </td>
                      <td>
                        <div className="hh-row hh-gap-2" style={{ flexWrap: "wrap" }}>
                          <span className={s.dramaTitle}>{m.title}</span>
                          {isCurrent && <Badge tone="accent">播放中</Badge>}
                          {isLibHit && (
                            <Badge tone="success" icon={<CheckCircle2 size={10} />}>
                              曲库直连
                            </Badge>
                          )}
                        </div>
                        <div className={s.subMeta}>
                          {m.artist || "—"}
                          {m.bpm > 0 ? ` · ${m.bpm} BPM` : ""}
                          {m.durationSec > 0 ? ` · ${formatEpDuration(m.durationSec)}` : ""}
                        </div>
                      </td>
                      <td>
                        <Badge tone={moodMeta.tone}>{m.moodLabel || moodMeta.label}</Badge>
                        {m.dropHookHint && (
                          <div className={s.subMeta} style={{ marginTop: 3 }}>
                            <Sparkles size={10} style={{ verticalAlign: "middle", marginRight: 3 }} />
                            {m.dropHookHint}
                          </div>
                        )}
                      </td>
                      <td>
                        <div className="hh-small hh-strong">
                          {m.sourcePlatform || (m.market === "overseas" ? "海外热歌" : "国内热歌")}
                        </div>
                        {m.commercialSafe && (
                          <div className="hh-xs hh-success" style={{ marginTop: 2 }}>
                            <ShieldCheck size={11} style={{ verticalAlign: "middle", marginRight: 2 }} />
                            可商用
                          </div>
                        )}
                      </td>
                      <td>
                        <span className={s.heatVal}>
                          <Flame />
                          {formatHeatW(m.heatScore, m.heatDisplay)}
                        </span>
                      </td>
                      <td>
                        <div className={st.sceneChips}>
                          {(m.linkedDramas || []).slice(0, 2).map((drama) => (
                            <button
                              key={drama}
                              type="button"
                              className={st.linkedDramaBtn}
                              onClick={(e) => {
                                e.stopPropagation();
                                onDrillDrama({ chart: "all", period, market: m.market === "overseas" ? "overseas" : "domestic", search: drama });
                              }}
                            >
                              {drama}
                            </button>
                          ))}
                          {(!m.linkedDramas || m.linkedDramas.length === 0) && <span className="hh-subtle">—</span>}
                        </div>
                      </td>
                      <td style={{ textAlign: "right" }}>
                        <div className={s.rowActions} style={{ justifyContent: "flex-end" }}>
                          <Button
                            size="sm"
                            variant="primary"
                            icon={<Play size={12} />}
                            loading={isRowLoading}
                            onClick={(e) => {
                              e.stopPropagation();
                              void handleInstantListen(m.title, m.artist || "", { itemId: m.id });
                            }}
                          >
                            立即听歌
                          </Button>
                          <Button
                            size="sm"
                            variant="soft"
                            icon={<ExternalLink size={12} />}
                            onClick={(e) => {
                              e.stopPropagation();
                              void handleInstantListen(m.title, m.artist || "", { itemId: m.id, forceLxToast: true });
                            }}
                          >
                            洛雪直播
                          </Button>
                          <Button
                            size="sm"
                            variant="ghost"
                            icon={<Copy size={12} />}
                            title="复制曲名与卡点建议"
                            onClick={(e) => {
                              e.stopPropagation();
                              void handleCopyTrack(m);
                            }}
                          />
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </Panel>

      {/* 底部内置即时试听播放器（提示条 5 秒自动平滑渐隐消失） */}
      <audio
        ref={audioRef}
        onTimeUpdate={(e) => setAudioTime(e.currentTarget.currentTime)}
        onLoadedMetadata={(e) => setAudioDuration(e.currentTarget.duration || 0)}
        onEnded={() => setAudioPlaying(false)}
        onPause={() => setAudioPlaying(false)}
        onPlay={() => setAudioPlaying(true)}
      />

      {nowPlaying && promptVisible && (
        <div
          className={clsx(s.miniPlayer, promptFading && s.miniPlayerFading)}
          role="region"
          aria-label="热门配乐即时试听提示"
          onMouseEnter={() => setPromptHovered(true)}
          onMouseLeave={() => setPromptHovered(false)}
        >
          <div className={s.miniPlayerLeft}>
            {nowPlaying.artworkUrl ? (
              <img src={nowPlaying.artworkUrl} alt={nowPlaying.title} className={s.miniCover} referrerPolicy="no-referrer" />
            ) : (
              <div className={s.miniCoverFallback}>
                <Music size={16} />
              </div>
            )}
            <div className={s.miniMeta}>
              <div className={s.miniTitle}>{nowPlaying.title}</div>
              <div className={s.miniSub}>
                {nowPlaying.artist}
                {nowPlaying.sourceLabel ? ` · ${nowPlaying.sourceLabel}` : ""}
                {nowPlaying.lxLaunched ? " · 已联动洛雪音乐" : ""}
              </div>
            </div>
          </div>

          <div className={s.miniCenter}>
            {nowPlaying.previewUrl ? (
              <>
                <button
                  type="button"
                  className={s.miniPlayBtn}
                  onClick={handleToggleAudio}
                  aria-label={audioPlaying ? "暂停试听" : "继续试听"}
                >
                  {audioPlaying ? <Pause size={15} /> : <Play size={15} />}
                </button>
                <span className={s.miniTime}>{fmtAudioTime(audioTime)}</span>
                <input
                  type="range"
                  min={0}
                  max={audioDuration || 30}
                  step={0.1}
                  value={Math.min(audioTime, audioDuration || 30)}
                  onChange={(e) => handleSeekAudio(Number(e.target.value))}
                  className={s.miniSeek}
                  aria-label="播放进度"
                />
                <span className={s.miniTime}>{fmtAudioTime(audioDuration || 30)}</span>
              </>
            ) : (
              <div className={s.miniStatusText}>
                <Volume2 size={14} />
                <span>{nowPlaying.message}</span>
              </div>
            )}
          </div>

          <button
            type="button"
            className={s.miniCloseBtn}
            aria-label="关闭播放器"
            onClick={() => {
              audioRef.current?.pause();
              setPromptVisible(false);
              setPromptFading(false);
              setNowPlaying(null);
            }}
          >
            <X size={15} />
          </button>
        </div>
      )}
    </div>
  );
}
