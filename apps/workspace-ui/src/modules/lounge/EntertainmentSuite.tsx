import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  ArrowLeft,
  ArrowRight,
  Blocks,
  Clapperboard,
  Crown,
  Dices,
  ExternalLink,
  Eye,
  EyeOff,
  Film,
  Gamepad2,
  Gem,
  Grid2x2,
  Headphones,
  Joystick,
  Music,
  Play,
  Radio,
  RefreshCw,
  Rocket,
  Search,
  Shield,
  Spade,
  Sparkles,
  Trophy,
  Waypoints,
  X,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg, qs } from "@/core/api";
import {
  getCachedNativeCapabilities,
  getNativeCapabilities,
  isInDesktopShell,
  onNativeAppLaunched,
  onNativeCapabilities,
  openHuahuaFilm,
  openLxMusic,
  postDesktopShellMessage,
  type NativeCapabilities,
} from "@/core/desktop";
import { clsx, fmtBytes } from "@/core/format";
import { useAsync, useDebounced } from "@/core/hooks";
import { useRoute } from "@/core/router";
import { useIsActiveWindow } from "@/core/window";
import { Badge, Button, Page, toast } from "@/ui";
import { DoudizhuGame } from "./games/DoudizhuGame";
import { Game2048 } from "./games/Game2048";
import { HuahuaFilmTab } from "./games/HuahuaFilmTab";
import { LeaderboardPanel } from "./games/LeaderboardPanel";
import { LxMusicTab } from "./games/LxMusicTab";
import { Match3Game } from "./games/Match3Game";
import { MonopolyGame } from "./games/MonopolyGame";
import { RetroRa2Stage } from "./games/RetroRa2Stage";
import { SnakeGame } from "./games/SnakeGame";
import { TankGame } from "./games/TankGame";
import { TetrisGame } from "./games/TetrisGame";
import {
  GAME_TO_LEADERBOARD,
  submitVerifiedArcadeScore,
  type ArcadeCatalogResponse,
  type ArcadeGameEntry,
  type ArcadeGameId,
  type DramaMusicResponse,
  type EntTab,
  type FcRomEntry,
  type FcRomListResponse,
  type HuahuaFilmStatus,
  type LeaderboardGameKey,
  type LeaderboardsMap,
  type LxMusicStatus,
  type RepublicStatus,
} from "./games/types";
import s from "./EntertainmentSuite.module.css";

type GameCategoryFilter = "all" | "builtin" | "classic" | "fc" | "ra2";

type ActiveGameStage =
  | { kind: "builtin"; id: ArcadeGameId; title: string }
  | { kind: "arcade"; game: ArcadeGameEntry }
  | { kind: "fc"; title: string; mode: "1" | "2"; rom?: FcRomEntry };

interface BuiltinGameMeta {
  id: ArcadeGameId;
  name: string;
  tagline: string;
  badge: string;
  accentHue: string;
  icon: React.ReactNode;
  alsoInClassic?: boolean;
  alsoInRa2?: boolean;
}

const BUILTIN_GAMES: BuiltinGameMeta[] = [
  {
    id: "doudizhu",
    name: "三人斗地主",
    tagline: "经典叫分抢地主、炸弹加倍与智能 AI 牌局",
    badge: "棋牌经典",
    accentHue: "linear-gradient(135deg, rgba(244, 176, 74, 0.24), rgba(255, 120, 90, 0.16))",
    icon: <Spade size={22} />,
  },
  {
    id: "monopoly",
    name: "多人大富翁",
    tagline: "买地建房、机会命运卡与高净值排行对战",
    badge: "策略桌游",
    accentHue: "linear-gradient(135deg, rgba(62, 201, 138, 0.24), rgba(56, 189, 248, 0.16))",
    icon: <Dices size={22} />,
  },
  {
    id: "tank",
    name: "坦克大战",
    tagline: "怀旧像素战场 · bridge.js 实时遥测真实战绩",
    badge: "经典街机",
    accentHue: "linear-gradient(135deg, rgba(242, 179, 71, 0.24), rgba(234, 88, 12, 0.18))",
    icon: <Shield size={22} />,
    alsoInClassic: true,
  },
  {
    id: "match3",
    name: "宝石消消乐",
    tagline: "爽快三连消除与连击暴击，摸鱼解压神器",
    badge: "休闲消除",
    accentHue: "linear-gradient(135deg, rgba(236, 108, 229, 0.24), rgba(164, 139, 255, 0.18))",
    icon: <Gem size={22} />,
  },
  {
    id: "tetris",
    name: "俄罗斯方块",
    tagline: "极速旋转消行、等级加速与键盘直控",
    badge: "硬核益智",
    accentHue: "linear-gradient(135deg, rgba(110, 168, 230, 0.24), rgba(99, 102, 241, 0.18))",
    icon: <Blocks size={22} />,
  },
  {
    id: "g2048",
    name: "2048 合成",
    tagline: "指尖滑动数字翻倍，冲击 2048 与更高纪录",
    badge: "数字益智",
    accentHue: "linear-gradient(135deg, rgba(245, 158, 11, 0.24), rgba(217, 119, 6, 0.16))",
    icon: <Grid2x2 size={22} />,
  },
  {
    id: "snake",
    name: "经典贪吃蛇",
    tagline: "丝滑像素贪吃蛇，越吃越快挑战手速极限",
    badge: "街机像素",
    accentHue: "linear-gradient(135deg, rgba(42, 208, 146, 0.24), rgba(16, 185, 129, 0.16))",
    icon: <Waypoints size={22} />,
  },
  {
    id: "retro_ra2",
    name: "FC / 街机 / 红警综合控制台",
    tagline: "517 款 FC 卡带模拟器、Cocos 库与红警2兼容中心",
    badge: "全能大厅",
    accentHue: "linear-gradient(135deg, rgba(164, 139, 255, 0.26), rgba(244, 176, 74, 0.16))",
    icon: <Joystick size={22} />,
    alsoInRa2: true,
  },
];

const GAME_CAT_FILTERS: Array<{ id: GameCategoryFilter; label: string }> = [
  { id: "all", label: "全部" },
  { id: "builtin", label: "内置精品" },
  { id: "classic", label: "经典街机" },
  { id: "fc", label: "FC 517卡带" },
  { id: "ra2", label: "红警2" },
];

function parseEntTab(raw: string | undefined): EntTab | null {
  if (raw === "hub" || raw === "games" || raw === "music" || raw === "film") return raw;
  return null;
}

export default function EntertainmentSuite({ tool }: ToolPageProps) {
  const inShell = isInDesktopShell();
  const isActiveWindow = useIsActiveWindow();
  const routeSubTab = useRoute((st) => st.sub.tab);

  const [entTab, setEntTab] = useState<EntTab>(() => parseEntTab(routeSubTab) || "hub");
  const [pillarMusicQuery, setPillarMusicQuery] = useState("");
  const [pendingMusicSearch, setPendingMusicSearch] = useState("");

  // 单机游戏中心状态
  const [gameCategory, setGameCategory] = useState<GameCategoryFilter>("all");
  const [gameSearch, setGameSearch] = useState("");
  const debouncedGameSearch = useDebounced(gameSearch, 200);
  const [fcCompatOnly, setFcCompatOnly] = useState(true);
  const [fcLimit, setFcLimit] = useState(48);
  const [activeStage, setActiveStage] = useState<ActiveGameStage | null>(null);
  const [leaderboardOpen, setLeaderboardOpen] = useState(false);
  const [leaderboardGame, setLeaderboardGame] = useState<LeaderboardGameKey>("doudizhu");

  // HTML5 / FC 全屏 iframe 实时计分
  const stageFrameRef = useRef<HTMLIFrameElement | null>(null);
  const lastStageScoreRef = useRef<number>(0);
  const [stageLiveScore, setStageLiveScore] = useState(0);
  const [stageReloadSeq, setStageReloadSeq] = useState(0);

  const [nativeCaps, setNativeCaps] = useState<NativeCapabilities | null>(() => getCachedNativeCapabilities());
  const [launchingFilm, setLaunchingFilm] = useState(false);
  const [launchingRa2, setLaunchingRa2] = useState(false);
  const [arcadeBossHidden, setArcadeBossHidden] = useState(false);

  useEffect(() => {
    const parsed = parseEntTab(routeSubTab);
    if (parsed) setEntTab(parsed);
  }, [routeSubTab]);

  const navigatePillar = useCallback(
    (next: EntTab) => {
      setEntTab(next);
      if (next !== "games") setActiveStage(null);
      if (useRoute.getState().toolId === tool.id) {
        useRoute.getState().setSub({ tab: next });
      }
    },
    [tool.id]
  );

  const refreshNativeCaps = useCallback(async () => {
    if (!inShell) return null;
    const res = await getNativeCapabilities();
    if (res) setNativeCaps(res);
    return res;
  }, [inShell]);

  useEffect(() => {
    if (!inShell) return;
    void refreshNativeCaps();
    const unsubCaps = onNativeCapabilities((next) => setNativeCaps(next));
    const unsubLaunch = onNativeAppLaunched((ev) => {
      if (ev.app === "huahua-film") {
        setLaunchingFilm(false);
        if (ev.ok) toast.success("已启动独立版花花影视");
        else toast.error(ev.error || "启动花花影视失败");
      } else if (ev.app === "lx-music") {
        if (ev.ok) toast.success("已启动洛雪音乐独立客户端");
        else toast.error(ev.error || "启动洛雪音乐失败");
      }
    });
    return () => {
      unsubCaps();
      unsubLaunch();
    };
  }, [inShell, refreshNativeCaps]);

  // 实时加载三大支柱状态（用于入口页实时遥测 + 全屏工作台）
  const { data: lxStatusRes } = useAsync<{ status?: LxMusicStatus }>(
    () => api<{ status?: LxMusicStatus }>("/api/v1/ecosystem/lx-music/status").catch(() => ({ status: undefined })),
    []
  );

  const { data: filmStatusRes } = useAsync<{ status?: HuahuaFilmStatus }>(
    () => api<{ status?: HuahuaFilmStatus }>("/api/v1/ecosystem/film/status").catch(() => ({ status: undefined })),
    []
  );

  const { data: bgmPreviewRes } = useAsync<DramaMusicResponse>(
    () =>
      api<DramaMusicResponse>("/api/v1/drama-intel/music?period=weekly&limit=6", {
        skipAuthPrompt: true,
        skipLicensePrompt: true,
      }).catch(() => ({ items: [], total: 0 })),
    []
  );

  const {
    data: arcadeCatalog,
    loading: catalogLoading,
    reload: reloadCatalog,
  } = useAsync<ArcadeCatalogResponse>(
    () =>
      api<ArcadeCatalogResponse>("/api/v1/ecosystem/arcade/catalog").catch(() => ({
        detected: false,
        arcadeDir: "",
        totalFcRoms: 0,
        compatibleFcRoms: 0,
        tankReady: false,
        bridgeReady: false,
        fcEmulatorReady: false,
        republicReady: false,
        tankEntryUrl: "/assets/arcade/tank.html?arcade=1",
        fcEntryUrl: "/api/v1/ecosystem/arcade/static/fcgame/index.html?mode=1",
        games: [],
      })),
    []
  );

  const { data: fcRomsData, loading: fcRomsLoading } = useAsync<FcRomListResponse>(
    () =>
      api<FcRomListResponse>(
        `/api/v1/ecosystem/arcade/fc/roms${qs({
          q: gameCategory === "fc" ? debouncedGameSearch.trim() : "",
          compatibleOnly: fcCompatOnly ? "1" : "",
          limit: fcLimit,
        })}`
      ).catch(() => ({
        detected: false,
        arcadeDir: "",
        jsnesReady: false,
        emulatorUrl: "/api/v1/ecosystem/arcade/static/fcgame/index.html",
        totalCount: 0,
        compatibleCount: 0,
        matchedCount: 0,
        roms: [],
      })),
    [gameCategory, debouncedGameSearch, fcCompatOnly, fcLimit]
  );

  const { data: ra2Res } = useAsync<{ republic?: RepublicStatus }>(
    () =>
      api<{ republic?: RepublicStatus }>("/api/v1/ecosystem/arcade/republic/status").catch(() => ({
        republic: undefined,
      })),
    []
  );

  const {
    data: lbData,
    error: lbError,
    loading: lbLoading,
    reload: reloadLeaderboards,
    setData: setLbData,
  } = useAsync<{ leaderboards?: LeaderboardsMap }>(
    () => api<{ leaderboards?: LeaderboardsMap }>("/api/v1/ecosystem/games/leaderboard").catch(() => ({})),
    []
  );

  const leaderboards = lbData?.leaderboards || {};

  const handleScoreSubmitted = useCallback(
    (boards: LeaderboardsMap | null) => {
      if (boards) setLbData({ leaderboards: boards });
      else reloadLeaderboards({ silent: true });
    },
    [reloadLeaderboards, setLbData]
  );

  const handleRefreshLeaderboard = useCallback(() => {
    reloadLeaderboards({ silent: true });
  }, [reloadLeaderboards]);

  // 监听全屏 HTML5 街机游戏的 bridge.js 实时得分回传
  useEffect(() => {
    if (!activeStage || activeStage.kind !== "arcade") return;
    lastStageScoreRef.current = 0;
    setStageLiveScore(0);

    const onMessage = (ev: MessageEvent) => {
      const win = stageFrameRef.current?.contentWindow;
      if (!win || ev.source !== win || !ev.data || !ev.data.arcadeState) return;
      const sc = Math.max(0, Math.round(Number(ev.data.score) || 0));
      setStageLiveScore((prev) => Math.max(prev, sc));
      if (ev.data.done && sc > 0 && sc > lastStageScoreRef.current && activeStage.game.scored) {
        lastStageScoreRef.current = sc;
        const lbKey = (activeStage.game.leaderboardKey || "match3") as LeaderboardGameKey;
        void submitVerifiedArcadeScore({ gameId: lbKey, score: sc, done: true }).then((boards) => {
          if (boards) {
            handleScoreSubmitted(boards);
            toast.success(`${activeStage.game.name} 真实战绩 ${sc} 分已上榜`);
          }
        });
      }
    };
    window.addEventListener("message", onMessage);
    return () => window.removeEventListener("message", onMessage);
  }, [activeStage, handleScoreSubmitted]);

  const handleQuickLaunchFilm = async (e?: React.MouseEvent) => {
    e?.stopPropagation();
    setLaunchingFilm(true);
    try {
      if (inShell && openHuahuaFilm()) {
        window.setTimeout(() => setLaunchingFilm(false), 1100);
        return;
      }
      await api("/api/v1/ecosystem/film/launch", { method: "POST", body: {} });
      toast.success("已启动独立版花花影视 (HuahuaFilm.exe)");
    } catch {
      navigatePillar("film");
      toast.info("已进入花花影视全屏工作台");
    } finally {
      setLaunchingFilm(false);
    }
  };

  const handleLaunchRepublic = async () => {
    if (inShell) {
      postDesktopShellMessage({
        type: "open_republic_window",
        action: "open_republic_window",
      });
      toast.success("正在打开「红色警戒2：共和国之辉」原生窗口");
      return;
    }
    setLaunchingRa2(true);
    try {
      await api("/api/v1/ecosystem/arcade/republic/launch", { method: "POST", body: {} });
      toast.success("已启动红色警戒2：共和国之辉 (Game.exe)");
    } catch (e) {
      toast.warning(errMsg(e));
    } finally {
      setLaunchingRa2(false);
    }
  };

  const handleToggleArcadeBossKey = () => {
    if (!inShell) {
      toast.info("老板键瞬隐游戏窗口仅在桌面客户端中生效");
      return;
    }
    const nextHidden = !arcadeBossHidden;
    setArcadeBossHidden(nextHidden);
    postDesktopShellMessage({
      type: nextHidden ? "boss_key_hide_arcade" : "boss_key_restore_arcade",
      action: nextHidden ? "boss_key_hide_arcade" : "boss_key_restore_arcade",
    });
    toast.info(nextHidden ? "已瞬隐所有独立游戏窗口" : "已恢复隐藏的游戏窗口");
  };

  const openBuiltinGame = (g: BuiltinGameMeta) => {
    setLeaderboardGame(GAME_TO_LEADERBOARD[g.id]);
    setActiveStage({ kind: "builtin", id: g.id, title: g.name });
  };

  const openArcadeGame = (g: ArcadeGameEntry) => {
    if (g.leaderboardKey) setLeaderboardGame(g.leaderboardKey as LeaderboardGameKey);
    setStageReloadSeq(0);
    setActiveStage({ kind: "arcade", game: g });
  };

  const openFcStage = (mode: "1" | "2", rom?: FcRomEntry) => {
    setLeaderboardGame("fc_emulator");
    setStageReloadSeq(0);
    setActiveStage({
      kind: "fc",
      title: rom ? `FC 模拟 · ${rom.name}` : `FC 红白机模拟器（${mode === "2" ? "双人同机" : "单人"}）`,
      mode,
      rom,
    });
  };

  // 计算统计数据
  const backendArcadeGames = useMemo(
    () => (arcadeCatalog?.games || []).filter((g) => g.category !== "tank"),
    [arcadeCatalog?.games]
  );
  const totalFcCount = fcRomsData?.totalCount || arcadeCatalog?.totalFcRoms || 0;
  const totalSinglePlayerGames = BUILTIN_GAMES.length + backendArcadeGames.length + totalFcCount + 1; // +1 红警2

  const qLower = debouncedGameSearch.trim().toLowerCase();

  const visibleBuiltinGames = useMemo(() => {
    let list = BUILTIN_GAMES;
    if (gameCategory === "classic") list = BUILTIN_GAMES.filter((g) => g.alsoInClassic);
    else if (gameCategory === "fc") list = [];
    else if (gameCategory === "ra2") list = BUILTIN_GAMES.filter((g) => g.alsoInRa2);
    if (!qLower) return list;
    return list.filter(
      (g) => g.name.toLowerCase().includes(qLower) || g.tagline.toLowerCase().includes(qLower) || g.badge.toLowerCase().includes(qLower)
    );
  }, [gameCategory, qLower]);

  const visibleArcadeGames = useMemo(() => {
    if (gameCategory !== "all" && gameCategory !== "classic") return [];
    if (!qLower) return backendArcadeGames;
    return backendArcadeGames.filter(
      (g) => g.name.toLowerCase().includes(qLower) || g.description.toLowerCase().includes(qLower) || g.category.toLowerCase().includes(qLower)
    );
  }, [gameCategory, backendArcadeGames, qLower]);

  const showFcSection = gameCategory === "all" || gameCategory === "fc";
  const showRa2Section = gameCategory === "all" || gameCategory === "ra2";

  const lxSt = lxStatusRes?.status;
  const lxReady = Boolean(lxSt?.detected || nativeCaps?.lxMusicDetected);
  const filmSt = filmStatusRes?.status;
  const filmReady = Boolean(filmSt?.exeDetected || nativeCaps?.filmExeDetected);
  const libvlcReady = Boolean(nativeCaps?.libvlcDetected);
  const ra2 = ra2Res?.republic;
  const hotBgmCount = bgmPreviewRes?.total || bgmPreviewRes?.items?.length || 0;

  return (
    <Page width="flush" className={s.cq}>
      <div className={s.loungeRoot}>
        {/* ================================================================ 入口页：三大纵向震撼视觉支柱门户 */}
        {entTab === "hub" && (
          <div className={s.pillarGrid}>
            {/* 支柱 1：洛雪音乐 */}
            <article
              className={clsx(s.pillarCard, s.pillarMusic)}
              onClick={() => navigatePillar("music")}
              role="button"
              tabIndex={0}
              onKeyDown={(e) => {
                if (e.key === "Enter" || e.key === " ") {
                  e.preventDefault();
                  navigatePillar("music");
                }
              }}
            >
              <div className={s.pillarAura} aria-hidden="true" />
              <div className={s.pillarTopRow}>
                <div className={s.pillarIconBox}>
                  <Headphones size={26} />
                </div>
                <Badge tone={lxReady ? "success" : "accent"} dot>
                  {lxSt?.running ? `运行中 · PID ${lxSt.pid}` : lxReady ? "内置洛雪已就绪" : "在线试听就绪"}
                </Badge>
              </div>

              <div className={s.pillarBody}>
                <span className={s.pillarEyebrow}>LX MUSIC · ACOUSTIC STUDIO</span>
                <h2 className={s.pillarTitle}>洛雪音乐</h2>
                <p className={s.pillarDesc}>
                  内置 10 音源无损搜歌、爆款短剧热歌 BGM 一键快播与即时音频试听，剪片配乐与摸鱼听歌一步直达。
                </p>

                {/* 支柱内嵌快捷搜歌条：输入即直达全屏音乐工作台直播 */}
                <form
                  className={s.pillarSearchForm}
                  onClick={(e) => e.stopPropagation()}
                  onSubmit={(e) => {
                    e.preventDefault();
                    e.stopPropagation();
                    const q = pillarMusicQuery.trim();
                    if (q) setPendingMusicSearch(q);
                    navigatePillar("music");
                  }}
                >
                  <Search size={15} className={s.pillarSearchIcon} />
                  <input
                    type="text"
                    className={s.pillarSearchInput}
                    value={pillarMusicQuery}
                    onChange={(e) => setPillarMusicQuery(e.target.value)}
                    placeholder="直接搜歌名 / 歌手回车听…"
                  />
                  <button type="submit" className={s.pillarSearchBtn} title="搜索并试听">
                    <Play size={13} />
                  </button>
                </form>

                {/* 声学律动视觉条 + 实时数据 */}
                <div className={s.pillarMetricsRow}>
                  <div className={s.eqBars} aria-hidden="true">
                    <span />
                    <span />
                    <span />
                    <span />
                    <span />
                  </div>
                  <span className={s.pillarMetricText}>
                    {hotBgmCount > 0 ? `${hotBgmCount} 首爆款短剧热歌就绪` : "直连本机洛雪 + 即时试听"}
                  </span>
                </div>
              </div>

              <div className={s.pillarFooter}>
                <span className={s.pillarEnterCta}>
                  <span>进入全屏音乐工作台</span>
                  <ArrowRight size={16} />
                </span>
              </div>
            </article>

            {/* 支柱 2：花花影视 */}
            <article
              className={clsx(s.pillarCard, s.pillarFilm)}
              onClick={() => navigatePillar("film")}
              role="button"
              tabIndex={0}
              onKeyDown={(e) => {
                if (e.key === "Enter" || e.key === " ") {
                  e.preventDefault();
                  navigatePillar("film");
                }
              }}
            >
              <div className={s.pillarAura} aria-hidden="true" />
              <div className={s.pillarTopRow}>
                <div className={s.pillarIconBox}>
                  <Clapperboard size={26} />
                </div>
                <Badge tone={filmReady ? "success" : "info"} dot>
                  {filmReady ? "独立影院已就绪" : "全屏放映厅就绪"}
                </Badge>
              </div>

              <div className={s.pillarBody}>
                <span className={s.pillarEyebrow}>HUAHUA FILM · CINEMA DECK</span>
                <h2 className={s.pillarTitle}>花花影视</h2>
                <p className={s.pillarDesc}>
                  原生独立影院（LibVLC 全格式硬解 + 老板键瞬隐一键恢复），同步支持大屏本地观影与热门片源站直达。
                </p>

                <div className={s.pillarStatChips}>
                  <span className={s.pillarChip}>
                    {libvlcReady ? "LibVLC 硬解已就绪" : "支持 MP4 / MKV / WebM"}
                  </span>
                  <span className={s.pillarChip}>
                    {filmSt?.sourceCount ? `${filmSt.sourceCount} 个内置片源站` : "老板键一键恢复"}
                  </span>
                </div>

                <div className={s.pillarInlineAction} onClick={(e) => e.stopPropagation()}>
                  <Button
                    size="sm"
                    variant="secondary"
                    icon={<ExternalLink size={13} />}
                    loading={launchingFilm}
                    onClick={handleQuickLaunchFilm}
                  >
                    直接启动独立版 HuahuaFilm.exe
                  </Button>
                </div>
              </div>

              <div className={s.pillarFooter}>
                <span className={s.pillarEnterCta}>
                  <span>进入全屏影视工作台</span>
                  <ArrowRight size={16} />
                </span>
              </div>
            </article>

            {/* 支柱 3：单机游戏 */}
            <article
              className={clsx(s.pillarCard, s.pillarGames)}
              onClick={() => navigatePillar("games")}
              role="button"
              tabIndex={0}
              onKeyDown={(e) => {
                if (e.key === "Enter" || e.key === " ") {
                  e.preventDefault();
                  navigatePillar("games");
                }
              }}
            >
              <div className={s.pillarAura} aria-hidden="true" />
              <div className={s.pillarTopRow}>
                <div className={s.pillarIconBox}>
                  <Gamepad2 size={26} />
                </div>
                <Badge tone="accent" dot>
                  共 {totalSinglePlayerGames} 款单机可玩
                </Badge>
              </div>

              <div className={s.pillarBody}>
                <span className={s.pillarEyebrow}>ARCADE HUB · RETRO &amp; INDIE</span>
                <h2 className={s.pillarTitle}>单机游戏</h2>
                <p className={s.pillarDesc}>
                  全量单机精品合集：8 款内置棋牌益智大作、经典 HTML5 街机、{totalFcCount > 0 ? `${totalFcCount} 款` : "517 款"} FC 红白机真卡带与红色警戒2全屏畅玩。
                </p>

                <div className={s.pillarStatChips}>
                  <span className={s.pillarChip}>斗地主 · 大富翁 · 坦克大战</span>
                  <span className={s.pillarChip}>消消乐 · 俄罗斯方块 · 2048 · 贪吃蛇</span>
                  <span className={s.pillarChip}>
                    FC {totalFcCount || 517} 卡带 · 红警2共和国之辉
                  </span>
                </div>
              </div>

              <div className={s.pillarFooter}>
                <span className={s.pillarEnterCta}>
                  <span>进入全屏游戏大厅</span>
                  <ArrowRight size={16} />
                </span>
              </div>
            </article>
          </div>
        )}

        {/* ================================================================ 全屏专享工作台顶栏 + 内容 */}
        {entTab !== "hub" && (
          <div className={s.fullscreenShell}>
            <header className={s.fullscreenTopBar}>
              <div className={s.fullscreenTopLeft}>
                <button
                  type="button"
                  className={s.backPortalBtn}
                  onClick={() => navigatePillar("hub")}
                >
                  <ArrowLeft size={14} />
                  <span>返回休闲娱乐</span>
                </button>
                <span className={s.topBarDivider} aria-hidden="true" />
                <span className={s.currentPillarTitle}>
                  {entTab === "music" && (
                    <>
                      <Music size={15} />
                      <span>洛雪音乐</span>
                    </>
                  )}
                  {entTab === "film" && (
                    <>
                      <Film size={15} />
                      <span>花花影视</span>
                    </>
                  )}
                  {entTab === "games" && (
                    <>
                      <Gamepad2 size={15} />
                      <span>单机游戏大厅</span>
                    </>
                  )}
                </span>
              </div>

              <div className={s.fullscreenTopRight}>
                <nav className={s.pillarSwitcher} aria-label="切换休闲娱乐模块">
                  <button
                    type="button"
                    className={clsx(s.pillarSwitchPill, entTab === "music" && s.pillarSwitchPillActive)}
                    onClick={() => navigatePillar("music")}
                  >
                    <Music size={13} />
                    <span>洛雪音乐</span>
                  </button>
                  <button
                    type="button"
                    className={clsx(s.pillarSwitchPill, entTab === "film" && s.pillarSwitchPillActive)}
                    onClick={() => navigatePillar("film")}
                  >
                    <Film size={13} />
                    <span>花花影视</span>
                  </button>
                  <button
                    type="button"
                    className={clsx(s.pillarSwitchPill, entTab === "games" && s.pillarSwitchPillActive)}
                    onClick={() => navigatePillar("games")}
                  >
                    <Gamepad2 size={13} />
                    <span>单机游戏</span>
                  </button>
                </nav>

                {inShell && entTab === "games" && (
                  <Button
                    size="sm"
                    variant="ghost"
                    icon={arcadeBossHidden ? <Eye size={13} /> : <EyeOff size={13} />}
                    onClick={handleToggleArcadeBossKey}
                  >
                    {arcadeBossHidden ? "恢复游戏窗" : "老板键"}
                  </Button>
                )}
              </div>
            </header>

            <div className={s.fullscreenBody}>
              {/* 支柱 1 全屏：洛雪音乐 */}
              {entTab === "music" && (
                <div className={s.fullscreenScroll}>
                  <LxMusicTab
                    nativeCaps={nativeCaps}
                    onRefreshNative={refreshNativeCaps}
                    initialSearchQuery={pendingMusicSearch}
                    onConsumedInitialSearch={() => setPendingMusicSearch("")}
                  />
                </div>
              )}

              {/* 支柱 2 全屏：花花影视 */}
              {entTab === "film" && (
                <div className={s.fullscreenScroll}>
                  <HuahuaFilmTab nativeCaps={nativeCaps} onRefreshNative={refreshNativeCaps} />
                </div>
              )}

              {/* 支柱 3 全屏：单机游戏中心 & 全屏游戏舞台 */}
              {entTab === "games" && (
                <>
                  {activeStage ? (
                    /* ================= 100% 全屏游戏运行舞台 ================= */
                    <div className={s.gameStageFullWrap}>
                      <div className={s.gameStageBar}>
                        <div className="hh-row hh-gap-2" style={{ minWidth: 0 }}>
                          <Button
                            size="sm"
                            variant="secondary"
                            icon={<ArrowLeft size={13} />}
                            onClick={() => setActiveStage(null)}
                          >
                            返回游戏列表
                          </Button>
                          <strong className={s.gameStageName}>
                            {activeStage.kind === "arcade"
                              ? `${activeStage.game.icon} ${activeStage.game.name}`
                              : activeStage.title}
                          </strong>
                          {activeStage.kind === "arcade" && activeStage.game.scored && (
                            <Badge tone="accent" icon={<Radio size={11} />}>
                              实时得分：{stageLiveScore}
                            </Badge>
                          )}
                        </div>

                        <div className="hh-row-wrap hh-gap-2">
                          {activeStage.kind === "arcade" && activeStage.game.scored && stageLiveScore > 0 && (
                            <Button
                              size="sm"
                              variant="primary"
                              icon={<Sparkles size={13} />}
                              onClick={() => {
                                const lbKey = (activeStage.game.leaderboardKey || "match3") as LeaderboardGameKey;
                                void submitVerifiedArcadeScore({
                                  gameId: lbKey,
                                  score: stageLiveScore,
                                  done: true,
                                }).then((boards) => {
                                  if (boards) {
                                    handleScoreSubmitted(boards);
                                    toast.success(`${activeStage.game.name} 战绩 ${stageLiveScore} 分已上榜`);
                                  }
                                });
                              }}
                            >
                              登记战绩 ({stageLiveScore})
                            </Button>
                          )}
                          {(activeStage.kind === "arcade" || activeStage.kind === "fc") && (
                            <Button
                              size="sm"
                              variant="ghost"
                              icon={<RefreshCw size={13} />}
                              onClick={() => setStageReloadSeq((n) => n + 1)}
                            >
                              重载
                            </Button>
                          )}
                          {inShell && activeStage.kind === "fc" && (
                            <Button
                              size="sm"
                              variant="secondary"
                              icon={<ExternalLink size={13} />}
                              onClick={() => {
                                postDesktopShellMessage({
                                  type: "open_fc_window",
                                  action: "open_fc_window",
                                  mode: activeStage.mode,
                                  twoPlayers: activeStage.mode === "2",
                                });
                                toast.success("正在打开 FC 独立大窗");
                              }}
                            >
                              独立大窗
                            </Button>
                          )}
                          {inShell && activeStage.kind === "arcade" && (
                            <Button
                              size="sm"
                              variant="secondary"
                              icon={<ExternalLink size={13} />}
                              onClick={() => {
                                postDesktopShellMessage({
                                  type: "open_arcade_window",
                                  action: "open_arcade_window",
                                  entry: `${activeStage.game.relPath}?arcade=1`,
                                });
                                toast.success("正在打开独立游戏窗口");
                              }}
                            >
                              独立大窗
                            </Button>
                          )}
                          <Button
                            size="sm"
                            variant={leaderboardOpen ? "primary" : "secondary"}
                            icon={<Trophy size={13} />}
                            onClick={() => setLeaderboardOpen((v) => !v)}
                          >
                            排行榜
                          </Button>
                        </div>
                      </div>

                      <div className={s.gameStageContentRow}>
                        <div className={s.gameStageViewport}>
                          {activeStage.kind === "builtin" && (
                            <div className={s.builtinStageInner}>
                              {activeStage.id === "doudizhu" && (
                                <DoudizhuGame activeWindow={isActiveWindow} onFinished={handleRefreshLeaderboard} />
                              )}
                              {activeStage.id === "monopoly" && (
                                <MonopolyGame activeWindow={isActiveWindow} onFinished={handleRefreshLeaderboard} />
                              )}
                              {activeStage.id === "tank" && <TankGame onScoreSubmitted={handleScoreSubmitted} />}
                              {activeStage.id === "match3" && <Match3Game onScoreSubmitted={handleScoreSubmitted} />}
                              {activeStage.id === "tetris" && (
                                <TetrisGame activeWindow={isActiveWindow} onScoreSubmitted={handleScoreSubmitted} />
                              )}
                              {activeStage.id === "g2048" && (
                                <Game2048 activeWindow={isActiveWindow} onScoreSubmitted={handleScoreSubmitted} />
                              )}
                              {activeStage.id === "snake" && (
                                <SnakeGame activeWindow={isActiveWindow} onScoreSubmitted={handleScoreSubmitted} />
                              )}
                              {activeStage.id === "retro_ra2" && (
                                <RetroRa2Stage onScoreSubmitted={handleScoreSubmitted} />
                              )}
                            </div>
                          )}

                          {activeStage.kind === "arcade" && (
                            <iframe
                              ref={stageFrameRef}
                              key={`${activeStage.game.id}::${stageReloadSeq}`}
                              src={activeStage.game.entryUrl}
                              title={activeStage.game.name}
                              className={s.fullscreenGameIframe}
                            />
                          )}

                          {activeStage.kind === "fc" && (
                            <iframe
                              key={`fc::${activeStage.mode}::${activeStage.rom?.file || "home"}::${stageReloadSeq}`}
                              src={`${fcRomsData?.emulatorUrl || arcadeCatalog?.fcEntryUrl?.split("?")[0] || "/api/v1/ecosystem/arcade/static/fcgame/index.html"}?mode=${activeStage.mode}${activeStage.rom ? `&rom=${encodeURIComponent(activeStage.rom.romUrl)}` : ""}`}
                              title={activeStage.title}
                              className={s.fullscreenGameIframe}
                            />
                          )}
                        </div>

                        {leaderboardOpen && (
                          <aside className={s.stageLeaderboardDrawer}>
                            <div className={s.stageLbHead}>
                              <span className="hh-row hh-gap-1">
                                <Crown size={14} />
                                <strong>全员排行榜</strong>
                              </span>
                              <button
                                type="button"
                                className={s.stageLbClose}
                                onClick={() => setLeaderboardOpen(false)}
                                aria-label="关闭排行榜"
                              >
                                <X size={14} />
                              </button>
                            </div>
                            <LeaderboardPanel
                              leaderboards={leaderboards}
                              selectedGame={leaderboardGame}
                              onSelectGame={setLeaderboardGame}
                              loading={lbLoading}
                              error={lbError}
                              onRefresh={() => reloadLeaderboards()}
                            />
                          </aside>
                        )}
                      </div>
                    </div>
                  ) : (
                    /* ================= 单机游戏大厅全屏卡片总览 ================= */
                    <div className={s.fullscreenScroll}>
                      <div className={s.gamesHubWrap}>
                        {/* 分类筛选 + 搜索 + 排行榜 */}
                        <div className={s.gamesToolbar}>
                          <div className={s.filterPillsRow} role="tablist" aria-label="单机游戏分类">
                            {GAME_CAT_FILTERS.map((cat) => (
                              <button
                                key={cat.id}
                                type="button"
                                role="tab"
                                aria-selected={gameCategory === cat.id}
                                className={clsx(s.filterPill, gameCategory === cat.id && s.filterPillActive)}
                                onClick={() => setGameCategory(cat.id)}
                              >
                                {cat.label}
                                {cat.id === "builtin" && <em className={s.pillCount}>{BUILTIN_GAMES.length}</em>}
                                {cat.id === "classic" && (
                                  <em className={s.pillCount}>{backendArcadeGames.length + 1}</em>
                                )}
                                {cat.id === "fc" && <em className={s.pillCount}>{totalFcCount || 517}</em>}
                              </button>
                            ))}
                          </div>

                          <div className="hh-row-wrap hh-gap-2">
                            <div className={s.bgmFilterInputWrap}>
                              <Search size={13} />
                              <input
                                type="text"
                                value={gameSearch}
                                onChange={(e) => setGameSearch(e.target.value)}
                                placeholder="搜索游戏名 / FC 卡带…"
                              />
                            </div>
                            <Button
                              size="sm"
                              variant={leaderboardOpen ? "primary" : "secondary"}
                              icon={<Trophy size={13} />}
                              onClick={() => setLeaderboardOpen((v) => !v)}
                            >
                              排行榜
                            </Button>
                            <Button
                              size="sm"
                              variant="ghost"
                              icon={<RefreshCw size={13} />}
                              loading={catalogLoading}
                              onClick={() => reloadCatalog()}
                            >
                              刷新
                            </Button>
                          </div>
                        </div>

                        <div className={clsx(s.gamesHubSplit, !leaderboardOpen && s.gamesHubSplitFull)}>
                          <div className={s.gamesCatalogCol}>
                            {/* 1. 内置 8 大精品 React 游戏 */}
                            {visibleBuiltinGames.length > 0 && (
                              <section className={s.gameGroupSection}>
                                <div className={s.gameGroupHead}>
                                  <h3>内置精品单机（全屏直玩）</h3>
                                  <Badge tone="accent">{visibleBuiltinGames.length} 款</Badge>
                                </div>
                                <div className={s.visualGameGrid}>
                                  {visibleBuiltinGames.map((g) => (
                                    <div key={g.id} className={s.visualGameCard}>
                                      <div className={s.visualGameCover} style={{ background: g.accentHue }}>
                                        <span className={s.visualGameIcon}>{g.icon}</span>
                                        <Badge tone="neutral">{g.badge}</Badge>
                                      </div>
                                      <div className={s.visualGameBody}>
                                        <strong className={s.visualGameTitle}>{g.name}</strong>
                                        <p className={s.visualGameDesc}>{g.tagline}</p>
                                      </div>
                                      <div className={s.visualGameFoot}>
                                        <Button
                                          size="sm"
                                          variant="primary"
                                          block
                                          icon={<Play size={13} />}
                                          onClick={() => openBuiltinGame(g)}
                                        >
                                          全屏开玩
                                        </Button>
                                      </div>
                                    </div>
                                  ))}
                                </div>
                              </section>
                            )}

                            {/* 2. 后端真实 316MB 经典街机 / Cocos / 摸鱼游戏 */}
                            {visibleArcadeGames.length > 0 && (() => {
                              const mountedCount = visibleArcadeGames.filter((g) => g.available).length;
                              return (
                              <section className={s.gameGroupSection}>
                                <div className={s.gameGroupHead}>
                                  <h3>经典街机 &amp; HTML5 真游戏库</h3>
                                  <Badge tone={mountedCount > 0 ? "success" : "info"}>
                                    {mountedCount > 0
                                      ? `${mountedCount}/${visibleArcadeGames.length} 款已挂载`
                                      : `${visibleArcadeGames.length} 款收录 · 待挂载资源包`}
                                  </Badge>
                                </div>
                                <div className={s.visualGameGrid}>
                                  {visibleArcadeGames.map((g) => (
                                    <div key={g.id} className={s.visualGameCard}>
                                      <div className={s.visualGameCoverArcade}>
                                        <span className={s.visualGameEmoji}>{g.icon || "🕹️"}</span>
                                        <Badge tone={g.available ? "success" : "neutral"}>
                                          {g.available ? "已就绪" : "待挂载"}
                                        </Badge>
                                      </div>
                                      <div className={s.visualGameBody}>
                                        <strong className={s.visualGameTitle} title={g.name}>
                                          {g.name}
                                        </strong>
                                        <p className={s.visualGameDesc}>{g.description || "经典 HTML5 街机单机游戏"}</p>
                                      </div>
                                      <div className={s.visualGameFoot}>
                                        <Button
                                          size="sm"
                                          variant="primary"
                                          block
                                          icon={<Play size={13} />}
                                          disabled={!g.available}
                                          onClick={() => openArcadeGame(g)}
                                        >
                                          全屏畅玩
                                        </Button>
                                        {inShell && g.available && (
                                          <Button
                                            size="sm"
                                            variant="ghost"
                                            icon={<ExternalLink size={12} />}
                                            title="独立大窗运行"
                                            onClick={() =>
                                              postDesktopShellMessage({
                                                type: "open_arcade_window",
                                                action: "open_arcade_window",
                                                entry: `${g.relPath}?arcade=1`,
                                              })
                                            }
                                          />
                                        )}
                                      </div>
                                    </div>
                                  ))}
                                </div>
                              </section>
                              );
                            })()}

                            {/* 3. FC 517 款红白机真卡带区 */}
                            {showFcSection && (
                              <section className={s.gameGroupSection}>
                                <div className={s.gameGroupHead}>
                                  <div className="hh-row-wrap hh-gap-2">
                                    <h3>FC 红白机 517 卡带库（JSNES 2.1.0）</h3>
                                    <Badge tone={fcRomsData?.jsnesReady ? "success" : "info"} dot>
                                      {fcRomsData?.totalCount
                                        ? `${fcRomsData.totalCount} 款卡带 · ${fcRomsData.compatibleCount} 款兼容`
                                        : "经典怀旧模拟器"}
                                    </Badge>
                                  </div>
                                  <div className="hh-row-wrap hh-gap-2">
                                    <Button
                                      size="sm"
                                      variant="primary"
                                      icon={<Play size={13} />}
                                      onClick={() => openFcStage("1")}
                                    >
                                      单人全屏启动
                                    </Button>
                                    <Button
                                      size="sm"
                                      variant="secondary"
                                      icon={<Gamepad2 size={13} />}
                                      onClick={() => openFcStage("2")}
                                    >
                                      双人同机
                                    </Button>
                                    <Button
                                      size="sm"
                                      variant={fcCompatOnly ? "soft" : "ghost"}
                                      onClick={() => setFcCompatOnly((v) => !v)}
                                    >
                                      {fcCompatOnly ? "仅兼容卡带 ✓" : "全部卡带"}
                                    </Button>
                                  </div>
                                </div>

                                {fcRomsLoading && !(fcRomsData?.roms?.length) ? (
                                  <div className={s.bgmEmpty}>正在读取 FC .nes 卡带索引…</div>
                                ) : (fcRomsData?.roms || []).length > 0 ? (
                                  <>
                                    <div className={s.fcRomGrid}>
                                      {(fcRomsData?.roms || []).map((rom) => (
                                        <div key={rom.file} className={s.fcRomCard}>
                                          <div className={s.fcRomInfo}>
                                            <strong title={rom.name}>{rom.name}</strong>
                                            <span>
                                              PRG {rom.prgKb}KB · CHR {rom.chrKb}KB · {fmtBytes(rom.sizeBytes)}
                                            </span>
                                          </div>
                                          <Button
                                            size="sm"
                                            variant="secondary"
                                            icon={<Play size={12} />}
                                            onClick={() => openFcStage("1", rom)}
                                          >
                                            启动
                                          </Button>
                                        </div>
                                      ))}
                                    </div>
                                    {(fcRomsData?.roms?.length || 0) < (fcRomsData?.matchedCount || 0) && (
                                      <div style={{ display: "flex", justifyContent: "center", marginTop: 10 }}>
                                        <Button
                                          size="sm"
                                          variant="ghost"
                                          onClick={() => setFcLimit((n) => Math.min(550, n + 60))}
                                        >
                                          加载更多 FC 卡带（已显示 {fcRomsData?.roms.length} / {fcRomsData?.matchedCount}）
                                        </Button>
                                      </div>
                                    )}
                                  </>
                                ) : (
                                  <div className={s.fcBannerFallback}>
                                    <span>可点击上方「单人全屏启动」进入内嵌 FC 模拟器，或挂载本机 tools\arcade 卡带目录。</span>
                                  </div>
                                )}
                              </section>
                            )}

                            {/* 4. 红色警戒2：共和国之辉 */}
                            {showRa2Section && (
                              <section className={s.gameGroupSection}>
                                <div className={s.gameGroupHead}>
                                  <h3>红色警戒2：共和国之辉</h3>
                                  <Badge tone={ra2?.installed ? "success" : "info"} dot>
                                    {ra2?.installed ? "Game.exe 已就绪" : "支持 Win10/11 兼容启动"}
                                  </Badge>
                                </div>
                                <div className={s.ra2HeroCard}>
                                  <div className={s.ra2HeroInfo}>
                                    <div className="hh-row-wrap hh-gap-2">
                                      <strong className={s.ra2Title}>Red Alert 2 · 共和国之辉 局域网与单机战役</strong>
                                      {ra2?.build && <Badge tone="neutral">Build {ra2.build}</Badge>}
                                    </div>
                                    <p>
                                      一键拉起原生共和国之辉组队窗口 / 本地 Game.exe，内置 Win10/Win11 切屏黑屏兼容修复脚本与完整校验工具。
                                    </p>
                                  </div>
                                  <div className="hh-row-wrap hh-gap-2">
                                    <Button
                                      variant="primary"
                                      icon={<Rocket size={14} />}
                                      loading={launchingRa2}
                                      onClick={handleLaunchRepublic}
                                    >
                                      {inShell ? "启动共和国之辉窗口" : "启动 Game.exe"}
                                    </Button>
                                    <Button
                                      variant="secondary"
                                      icon={<Joystick size={14} />}
                                      onClick={() => openBuiltinGame(BUILTIN_GAMES[BUILTIN_GAMES.length - 1])}
                                    >
                                      打开红警兼容脚本与控制台
                                    </Button>
                                  </div>
                                </div>
                              </section>
                            )}
                          </div>

                          {leaderboardOpen && (
                            <aside className={s.hubLeaderboardCol}>
                              <LeaderboardPanel
                                leaderboards={leaderboards}
                                selectedGame={leaderboardGame}
                                onSelectGame={setLeaderboardGame}
                                loading={lbLoading}
                                error={lbError}
                                onRefresh={() => reloadLeaderboards()}
                              />
                            </aside>
                          )}
                        </div>
                      </div>
                    </div>
                  )}
                </>
              )}
            </div>
          </div>
        )}
      </div>
    </Page>
  );
}
