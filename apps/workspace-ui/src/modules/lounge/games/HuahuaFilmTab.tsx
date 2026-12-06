import { useRef, useState } from "react";
import {
  Clapperboard,
  Clock,
  ExternalLink,
  Eye,
  Film,
  FolderOpen,
  Globe,
  Maximize2,
  Monitor,
  Play,
  RefreshCw,
  ShieldCheck,
  Tv,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import {
  isInDesktopShell,
  openHuahuaFilm,
  openInExplorer,
  pickRuntimeFolder,
  postDesktopShellMessage,
  type NativeCapabilities,
} from "@/core/desktop";
import { clsx, fmtDuration } from "@/core/format";
import { useAsync } from "@/core/hooks";
import { Alert, Badge, Button, EmptyState, KeyValue, ListItem, toast } from "@/ui";
import type { FilmWatchProgress, HuahuaFilmStatus } from "./types";
import s from "../EntertainmentSuite.module.css";

interface Props {
  nativeCaps?: NativeCapabilities | null;
  onRefreshNative?: () => Promise<any>;
}

const SPEED_OPTIONS = [0.75, 1, 1.25, 1.5, 2];

const WEB_CINEMA_SOURCES = [
  { id: "bilibili", name: "哔哩哔哩影视", desc: "纪录片 · 番剧 · 院线电影", url: "https://www.bilibili.com/movie/" },
  { id: "iqiyi", name: "爱奇艺影院", desc: "热播剧集与院线大片", url: "https://www.iqiyi.com/" },
  { id: "tencent", name: "腾讯视频", desc: "同步热剧与国漫专区", url: "https://v.qq.com/" },
  { id: "youku", name: "优酷视频", desc: "港剧 · 电影 · 综艺", url: "https://www.youku.com/" },
  { id: "mgtv", name: "芒果 TV", desc: "热门综艺与青春剧场", url: "https://www.mgtv.com/" },
  { id: "xigua", name: "西瓜视频", desc: "高清免费放映厅", url: "https://www.ixigua.com/cinema/" },
];

export function HuahuaFilmTab({ nativeCaps, onRefreshNative }: Props) {
  const inShell = isInDesktopShell();
  const videoRef = useRef<HTMLVideoElement | null>(null);

  const [launching, setLaunching] = useState(false);
  const [restoring, setRestoring] = useState(false);
  const [pickingVlc, setPickingVlc] = useState(false);

  const [deckMode, setDeckMode] = useState<"player" | "sources">("player");
  const [mediaUrlInput, setMediaUrlInput] = useState("");
  const [activeMediaUrl, setActiveMediaUrl] = useState("");
  const [activeMediaTitle, setActiveMediaTitle] = useState("");
  const [playbackRate, setPlaybackRate] = useState(1);

  const { data, loading, reload } = useAsync(async () => {
    const [statusRes, histRes] = await Promise.all([
      api<{ status?: HuahuaFilmStatus }>("/api/v1/ecosystem/film/status").catch(() => ({
        status: undefined,
      })),
      api<{ history?: FilmWatchProgress[] }>("/api/v1/ecosystem/film/progress").catch(() => ({
        history: [] as FilmWatchProgress[],
      })),
    ]);
    return {
      status: statusRes.status,
      history: histRes.history || [],
    };
  }, []);

  const st = data?.status;
  const history = data?.history || [];
  const exeDetected = Boolean(nativeCaps?.filmExeDetected || st?.exeDetected);
  const toolsDetected = Boolean(st?.toolsDetected);
  const libvlcDetected = Boolean(nativeCaps?.libvlcDetected);
  const exePath = nativeCaps?.filmExePath || st?.exePath || "";
  const toolsDir = st?.toolsDir || "";

  const handleLaunch = async () => {
    setLaunching(true);
    try {
      if (inShell && openHuahuaFilm()) {
        toast.success("已唤起原生独立版花花影视 (HuahuaFilm.exe)");
        window.setTimeout(() => setLaunching(false), 1100);
        return;
      }
      await api("/api/v1/ecosystem/film/launch", { method: "POST", body: {} });
      toast.success("已拉起独立版花花影视窗口 (HuahuaFilm.exe)");
      reload({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setLaunching(false);
    }
  };

  const handleBossKeyRestore = async () => {
    setRestoring(true);
    try {
      if (inShell) {
        postDesktopShellMessage({
          type: "restore_huahua_film",
          action: "restore_huahua_film",
        });
        openHuahuaFilm();
      }
      await api("/api/v1/ecosystem/film/restore", { method: "POST", body: {} }).catch(() => null);
      toast.success("已一键恢复花花影视独立窗口");
      reload({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setRestoring(false);
    }
  };

  const handlePickLibVlc = async () => {
    if (!inShell) {
      toast.info("请在花花桌面端选择本地 LibVLC / VLC 目录。");
      return;
    }
    setPickingVlc(true);
    try {
      const res = await pickRuntimeFolder("libvlc");
      if (res.cancelled) return;
      if (!res.ok) {
        toast.error(res.error || "目录中未找到 libvlc.dll");
        return;
      }
      if (res.path) {
        api
          .post(
            "/api/v1/runtimes/link",
            { component: "libvlc", path: res.path },
            { skipAuthPrompt: true, skipLicensePrompt: true }
          )
          .catch(() => null);
      }
      toast.success(`已挂载 LibVLC 运行库：${res.path || ""}`);
      if (onRefreshNative) await onRefreshNative();
    } finally {
      setPickingVlc(false);
    }
  };

  const handleLoadStream = () => {
    const clean = mediaUrlInput.trim();
    if (!clean) {
      toast.warning("请输入视频直链（MP4 / WebM / 本地流地址）");
      return;
    }
    setActiveMediaUrl(clean);
    setActiveMediaTitle(clean.split("/").pop()?.split("?")[0] || "自定义影院视频流");
    setDeckMode("player");
  };

  const handleSpeedChange = (rate: number) => {
    setPlaybackRate(rate);
    if (videoRef.current) videoRef.current.playbackRate = rate;
  };

  const handleLocalFilePick = (file: File | undefined) => {
    if (!file) return;
    const url = URL.createObjectURL(file);
    setActiveMediaUrl(url);
    setActiveMediaTitle(file.name);
    setDeckMode("player");
  };

  return (
    <div className={s.cinemaStudioWrap}>
      {/* 影院启动主控台 */}
      <section className={s.cinemaHeroBanner}>
        <div className={s.cinemaHeroTop}>
          <div className={s.cinemaHeroBrand}>
            <div className={s.cinemaHeroBadgeIcon}>
              <Clapperboard size={24} />
            </div>
            <div>
              <div className="hh-row-wrap hh-gap-2">
                <h2 className={s.cinemaHeroTitle}>花花影视全屏影院</h2>
                <Badge tone={exeDetected ? "success" : toolsDetected ? "info" : "warning"} dot>
                  {exeDetected ? "HuahuaFilm.exe 已就绪" : toolsDetected ? "片源资产已就绪" : "网页影院模式"}
                </Badge>
                <Badge tone={libvlcDetected ? "success" : "neutral"} dot>
                  {libvlcDetected ? "LibVLC 硬解就绪" : "LibVLC 未挂载"}
                </Badge>
                {st?.sourceCount ? <Badge tone="accent">{st.sourceCount} 个内置片源站</Badge> : null}
              </div>
              <p className={s.cinemaHeroSub}>
                支持一键拉起原生独立版 <code>HuahuaFilm.exe</code>（LibVLC 全格式硬解 + 老板键瞬隐一键恢复），也可直接在下方全屏放映厅播放本地影片或直达各大影视源。
              </p>
            </div>
          </div>

          <div className="hh-row-wrap hh-gap-2">
            <Button variant="primary" size="lg" icon={<ExternalLink size={15} />} loading={launching} onClick={handleLaunch}>
              启动独立版花花影视
            </Button>
            <Button variant="soft" icon={<Eye size={14} />} loading={restoring} onClick={handleBossKeyRestore}>
              老板键恢复窗口
            </Button>
            {inShell && (
              <Button size="sm" variant="secondary" icon={<FolderOpen size={14} />} loading={pickingVlc} onClick={handlePickLibVlc}>
                挂载 LibVLC
              </Button>
            )}
            {(exePath || toolsDir) && inShell && (
              <Button
                size="sm"
                variant="ghost"
                icon={<FolderOpen size={14} />}
                onClick={() => openInExplorer(exePath || toolsDir, Boolean(exePath))}
              >
                定位目录
              </Button>
            )}
            <Button
              size="sm"
              variant="ghost"
              icon={<RefreshCw size={14} />}
              loading={loading}
              onClick={() => {
                reload();
                if (onRefreshNative) void onRefreshNative();
              }}
            >
              检测
            </Button>
          </div>
        </div>
      </section>

      {/* 全屏放映厅 + 网页影视源速览 */}
      <div className={s.cinemaMainGrid}>
        <section className={s.cinemaTheaterCard}>
          <div className={s.cinemaDeckBar}>
            <div className={s.filterPillsRow}>
              <button
                type="button"
                className={clsx(s.filterPill, deckMode === "player" && s.filterPillActive)}
                onClick={() => setDeckMode("player")}
              >
                <Tv size={13} />
                <span>影院放映厅（本地 / 视频流）</span>
              </button>
              <button
                type="button"
                className={clsx(s.filterPill, deckMode === "sources" && s.filterPillActive)}
                onClick={() => setDeckMode("sources")}
              >
                <Globe size={13} />
                <span>网页影视源快捷直达</span>
              </button>
            </div>

            {deckMode === "player" && (
              <div className="hh-row-wrap hh-gap-1">
                {SPEED_OPTIONS.map((rate) => (
                  <button
                    key={rate}
                    type="button"
                    className={clsx(s.speedChip, playbackRate === rate && s.speedChipActive)}
                    onClick={() => handleSpeedChange(rate)}
                  >
                    {rate}x
                  </button>
                ))}
              </div>
            )}
          </div>

          {deckMode === "player" ? (
            <div className={s.cinemaPlayerCol}>
              <div className={s.cinemaUrlRow}>
                <input
                  type="url"
                  className={s.cinemaUrlInput}
                  value={mediaUrlInput}
                  onChange={(e) => setMediaUrlInput(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") handleLoadStream();
                  }}
                  placeholder="输入 MP4 / WebM / 直链视频地址，或点击右侧选择本地电影文件…"
                />
                <Button size="sm" variant="primary" icon={<Play size={13} />} onClick={handleLoadStream}>
                  加载播放
                </Button>
                <label className={s.cinemaLocalFileBtn}>
                  <FolderOpen size={13} />
                  <span>本地影片</span>
                  <input
                    type="file"
                    accept="video/*,.mp4,.mkv,.webm,.mov"
                    hidden
                    onChange={(e) => handleLocalFilePick(e.target.files?.[0])}
                  />
                </label>
              </div>

              {activeMediaUrl ? (
                <div className={s.cinemaScreenWrap}>
                  <video
                    ref={videoRef}
                    key={activeMediaUrl}
                    src={activeMediaUrl}
                    controls
                    autoPlay
                    className={s.cinemaVideoEl}
                    onLoadedMetadata={(e) => {
                      e.currentTarget.playbackRate = playbackRate;
                    }}
                  />
                  <div className={s.cinemaNowPlayingBar}>
                    <span className="hh-ellipsis">正在放映：{activeMediaTitle}</span>
                    <Button
                      size="sm"
                      variant="ghost"
                      icon={<Maximize2 size={13} />}
                      onClick={() => videoRef.current?.requestFullscreen?.()}
                    >
                      全屏放映
                    </Button>
                  </div>
                </div>
              ) : (
                <div className={s.cinemaScreenEmpty}>
                  <div className={s.cinemaEmptyIcon}>
                    <Film size={32} />
                  </div>
                  <h3>影院放映厅待命</h3>
                  <p>
                    点击上方「启动独立版花花影视」使用内置聚合片源 + LibVLC 全格式硬解观影，或直接载入本地电影文件 / 视频直链在此大屏观看。
                  </p>
                  <div className="hh-row-wrap hh-gap-2">
                    <Button variant="primary" icon={<ExternalLink size={14} />} loading={launching} onClick={handleLaunch}>
                      打开独立版花花影视
                    </Button>
                    <label className={s.cinemaLocalFileBtnPrimary}>
                      <FolderOpen size={14} />
                      <span>打开本地电影文件</span>
                      <input
                        type="file"
                        accept="video/*,.mp4,.mkv,.webm,.mov"
                        hidden
                        onChange={(e) => handleLocalFilePick(e.target.files?.[0])}
                      />
                    </label>
                  </div>
                </div>
              )}
            </div>
          ) : (
            <div className={s.webSourcesGrid}>
              {WEB_CINEMA_SOURCES.map((src) => (
                <div key={src.id} className={s.webSourceCard}>
                  <div className={s.webSourceTop}>
                    <strong>{src.name}</strong>
                    <Badge tone="neutral">网页直达</Badge>
                  </div>
                  <p>{src.desc}</p>
                  <div className="hh-row hh-gap-2">
                    <Button
                      size="sm"
                      variant="secondary"
                      block
                      icon={<ExternalLink size={12} />}
                      onClick={() => window.open(src.url, "_blank", "noopener,noreferrer")}
                    >
                      打开站点
                    </Button>
                  </div>
                </div>
              ))}
            </div>
          )}
        </section>

        {/* 右侧：观影记录与老板键/运行库信息 */}
        <aside className={s.cinemaSideCol}>
          <div className={s.cinemaSideCard}>
            <div className={s.cinemaSideHead}>
              <Clock size={15} />
              <span>云端观影进度记忆</span>
            </div>
            {history.length === 0 ? (
              <EmptyState
                compact
                icon={<Clock size={18} />}
                title="暂无观影记录"
                description="在独立版花花影视观看后将自动同步进度"
              />
            ) : (
              <div className="hh-col hh-gap-1">
                {history.map((h) => (
                  <ListItem
                    key={h.videoKey}
                    title={h.title || h.videoKey}
                    subtitle={`进度 ${fmtDuration(h.positionSec)} / ${fmtDuration(h.durationSec || 0)} · ${h.playbackRate || 1}x`}
                    trailing={
                      <Button size="sm" variant="ghost" onClick={handleLaunch}>
                        续播
                      </Button>
                    }
                  />
                ))}
              </div>
            )}
          </div>

          <Alert tone="info" icon={<ShieldCheck size={15} />} title="老板键一键恢复">
            在独立版花花影视按老板键瞬隐后，回到这里点击「老板键恢复窗口」即可无损唤回原观影画面。
          </Alert>

          <details className={s.runtimeDetails}>
            <summary>
              <Monitor size={14} />
              <span>独立版花花影视路径与 LibVLC 诊断</span>
            </summary>
            <div className={s.runtimeDetailsBody}>
              <KeyValue
                items={[
                  ["独立程序", exePath || "未检测到"],
                  ["片源目录", toolsDir || "未检测到"],
                  ["片源站点", st?.sourceCount ? `${st.sourceCount} 个接口` : "随独立版同步"],
                  ["LibVLC 硬解", nativeCaps?.libvlcPath || (libvlcDetected ? "已就绪" : "未挂载")],
                  ["最近恢复", st?.lastRestoreAt || "—"],
                ]}
              />
            </div>
          </details>
        </aside>
      </div>
    </div>
  );
}
