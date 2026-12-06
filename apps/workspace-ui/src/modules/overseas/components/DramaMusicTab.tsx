import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import {
  Copy,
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
import { isInDesktopShell, postDesktopShellMessage } from "@/core/desktop";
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

interface NowPlayingState {
  title: string;
  artist: string;
  artworkUrl?: string;
  previewUrl?: string;
  lxLaunched: boolean;
  message: string;
}

function isPlayableRealUrl(u?: string): boolean {
  if (!u) return false;
  const trimmed = u.trim();
  if (!/^https?:\/\//i.test(trimmed)) return false;
  if (/example\.invalid/i.test(trimmed)) return false;
  return true;
}

function fmtAudioTime(sec: number): string {
  if (!Number.isFinite(sec) || sec < 0) return "0:00";
  const m = Math.floor(sec / 60);
  const r = Math.floor(sec % 60);
  return `${m}:${String(r).padStart(2, "0")}`;
}

export function DramaMusicTab({ refreshToken, onDrillDrama }: Props) {
  const [market, setMarket] = useState<IntelMarket>("all");
  const [period, setPeriod] = useState<IntelPeriod>("daily");
  const [mood, setMood] = useState<IntelMoodCategory>("");
  const [searchDraft, setSearchDraft] = useState("");
  const [search, setSearch] = useState("");

  const [resp, setResp] = useState<MusicResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");

  // 洛雪直连播放 & 底部迷你试听播放器状态
  const [playingKey, setPlayingKey] = useState("");
  const [nowPlaying, setNowPlaying] = useState<NowPlayingState | null>(null);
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

  const loadMusic = useCallback(async () => {
    const seq = ++reqSeqRef.current;
    setLoading(true);
    setError("");
    try {
      const data = await api.get<MusicResponse>(`${INTEL_API_PREFIX}/music${qs(queryParams)}`);
      if (seq !== reqSeqRef.current) return;
      setResp(data);
    } catch (err) {
      if (seq !== reqSeqRef.current) return;
      setError(errMsg(err) || "加载热门短剧音乐榜失败");
    } finally {
      if (seq === reqSeqRef.current) setLoading(false);
    }
  }, [queryParams]);

  useEffect(() => {
    void loadMusic();
  }, [loadMusic, refreshToken]);

  // 同步底部真实试听 <audio> 播放
  useEffect(() => {
    const el = audioRef.current;
    if (!el) return;
    if (!nowPlaying?.previewUrl || !isPlayableRealUrl(nowPlaying.previewUrl)) {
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

  const handlePlayLxMusic = async (title: string, artist = "", customQuery = "") => {
    const cleanTitle = title.trim() || customQuery.trim();
    const cleanArtist = artist.trim();
    const query = (customQuery || `${cleanTitle} ${cleanArtist}`).trim();
    if (!query) {
      toast.warning("请输入要搜索播放的曲名或歌手");
      return;
    }

    const key = `${cleanTitle}|${cleanArtist}`;
    setPlayingKey(key);
    try {
      // 1. 桌面壳内同步发送 open_lx_music 桥接消息，便于原生宿主拉起/聚焦洛雪音乐
      if (isInDesktopShell()) {
        postDesktopShellMessage({
          type: "open_lx_music",
          action: "open_lx_music",
          title: cleanTitle,
          artist: cleanArtist,
          query,
        });
      }

      // 2. 调用核心引擎洛雪播放与真实音源试听接口
      const data = await api.post<{ ok?: boolean; result?: LxPlayResult }>("/api/v1/ecosystem/lx-music/play", {
        title: cleanTitle,
        artist: cleanArtist,
        query,
      });
      const r = data?.result;
      const realPreview = isPlayableRealUrl(r?.previewUrl) ? r!.previewUrl : "";
      setNowPlaying({
        title: r?.matchedTrack || r?.title || cleanTitle,
        artist: r?.matchedArtist || r?.artist || cleanArtist || "短剧热门配乐",
        artworkUrl: r?.artworkUrl || "",
        previewUrl: realPreview,
        lxLaunched: Boolean(r?.lxLaunched),
        message: r?.message || "已发送到洛雪音乐播放",
      });

      if (r?.lxLaunched || realPreview) {
        toast.success(r?.message || `正在播放「${cleanTitle}」`);
      } else {
        await copyTextToClipboard(query);
        toast.info(r?.message || `已复制「${query}」，安装或挂载洛雪音乐后即可直连播放`);
      }
    } catch (err) {
      toast.error(errMsg(err), { title: "洛雪播放失败" });
    } finally {
      setPlayingKey("");
    }
  };

  const handleSearchPlaySubmit = (e: FormEvent) => {
    e.preventDefault();
    if (!searchDraft.trim()) return;
    void handlePlayLxMusic(searchDraft.trim(), "", searchDraft.trim());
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
    <div className={clsx("hh-col hh-gap-3", nowPlaying && s.musicHasMiniPlayer)}>
      {/* 顶部实时搜歌直播条 + 精简筛选 */}
      <form className={s.musicSearchBar} onSubmit={handleSearchPlaySubmit}>
        <div className={s.musicSearchInput}>
          <Input
            size="sm"
            value={searchDraft}
            onChange={(e) => setSearchDraft(e.target.value)}
            placeholder="实时搜索曲名 / 歌手 / 剧情卡点，回车或点击右侧按钮直接用洛雪播放…"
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
          洛雪直搜播放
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

      {/* 精简热门音乐榜（点击整行或「洛雪播放」按钮立即播放，彻底移除 example.invalid 死链） */}
      <Panel
        flush
        icon={<Music />}
        title="热门短剧配乐榜 · 点击即播"
        subtitle={<Badge tone="accent">{resp?.total ?? items.length} 首</Badge>}
        actions={
          <Button size="sm" variant="ghost" icon={<RefreshCw size={13} />} onClick={loadMusic} disabled={loading}>
            刷新
          </Button>
        }
      >
        {loading && !resp ? (
          <div style={{ padding: 16 }}>
            <LoadingBlock rows={6} label="正在加载热门音乐榜" />
          </div>
        ) : items.length === 0 ? (
          <EmptyState
            cat
            title="没有匹配的热门音乐"
            description="可直接点击上方「洛雪直搜播放」全网检索任意歌曲"
          />
        ) : (
          <div className="hh-table-wrap hh-table-wrap--flush">
            <table className="hh-table">
              <thead>
                <tr>
                  <th style={{ width: 64 }}>排名</th>
                  <th>曲名 / 歌手</th>
                  <th style={{ width: 140 }}>情绪 / 卡点</th>
                  <th style={{ width: 110 }}>平台 / 版权</th>
                  <th style={{ width: 100 }}>热度</th>
                  <th style={{ width: 150 }}>关联爆款短剧</th>
                  <th style={{ width: 168, textAlign: "right" }}>操作</th>
                </tr>
              </thead>
              <tbody>
                {items.map((m) => {
                  const moodMeta = getMoodMeta(m.moodCategory, m.moodLabel);
                  const rowKey = `${m.title}|${m.artist || ""}`;
                  const isRowLoading = playingKey === rowKey;
                  const isCurrent = nowPlaying?.title === m.title;
                  const topCls = m.rank === 1 ? st.rankTop1 : m.rank === 2 ? st.rankTop2 : m.rank === 3 ? st.rankTop3 : "";
                  return (
                    <tr
                      key={m.id}
                      className={clsx(s.musicRow, isCurrent && s.musicRowPlaying)}
                      onClick={() => void handlePlayLxMusic(m.title, m.artist || "")}
                    >
                      <td>
                        <span className={clsx(st.rankNum, topCls)}>{m.rank > 0 ? m.rank : "-"}</span>
                      </td>
                      <td>
                        <div className="hh-row hh-gap-2">
                          <span className={s.dramaTitle}>{m.title}</span>
                          {isCurrent && <Badge tone="accent">播放中</Badge>}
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
                        <div className="hh-small hh-strong">{m.sourcePlatform || (m.market === "overseas" ? "海外热歌" : "国内热歌")}</div>
                        {m.commercialSafe && (
                          <div className="hh-xs hh-success" style={{ marginTop: 2 }}>
                            <ShieldCheck size={11} style={{ verticalAlign: "middle", marginRight: 2 }} />
                            CML 免版权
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
                                onDrillDrama({ chart: "all", period, search: drama });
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
                              void handlePlayLxMusic(m.title, m.artist || "");
                            }}
                          >
                            洛雪播放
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

      {/* 底部粘性迷你试听播放器（播放后端返回的真实 previewUrl + 展示洛雪唤起状态） */}
      <audio
        ref={audioRef}
        onTimeUpdate={(e) => setAudioTime(e.currentTarget.currentTime)}
        onLoadedMetadata={(e) => setAudioDuration(e.currentTarget.duration || 0)}
        onEnded={() => setAudioPlaying(false)}
        onPause={() => setAudioPlaying(false)}
        onPlay={() => setAudioPlaying(true)}
      />

      {nowPlaying && (
        <div className={s.miniPlayer} role="region" aria-label="洛雪音频迷你播放器">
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
                {nowPlaying.lxLaunched ? " · 已联动本机洛雪音乐" : ""}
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
