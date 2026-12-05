import { useCallback, useEffect, useState } from "react";
import {
  Blocks,
  Cast,
  Dices,
  ExternalLink,
  Film,
  FolderOpen,
  Gamepad2,
  Gem,
  Grid2x2,
  Joystick,
  Monitor,
  RefreshCw,
  Shield,
  Spade,
  Waypoints,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api } from "@/core/api";
import {
  getCachedNativeCapabilities,
  getNativeCapabilities,
  isInDesktopShell,
  onNativeAppLaunched,
  onNativeCapabilities,
  openHuahuaFilm,
  pickRuntimeFolder,
  type NativeCapabilities,
} from "@/core/desktop";
import { clsx } from "@/core/format";
import { useAsync } from "@/core/hooks";
import { useRoute } from "@/core/router";
import { useIsActiveWindow } from "@/core/window";
import { Alert, Badge, Button, Card, Page, PageHeader, Tabs, toast, type TabItem } from "@/ui";
import { DoudizhuGame } from "./games/DoudizhuGame";
import { Game2048 } from "./games/Game2048";
import { HuahuaFilmTab } from "./games/HuahuaFilmTab";
import { LeaderboardPanel } from "./games/LeaderboardPanel";
import { Match3Game } from "./games/Match3Game";
import { MonopolyGame } from "./games/MonopolyGame";
import { PiikShareTab } from "./games/PiikShareTab";
import { RetroRa2Stage } from "./games/RetroRa2Stage";
import { SnakeGame } from "./games/SnakeGame";
import { TankGame } from "./games/TankGame";
import { TetrisGame } from "./games/TetrisGame";
import {
  GAME_TO_LEADERBOARD,
  type ArcadeGameId,
  type EntTab,
  type LeaderboardGameKey,
  type LeaderboardsMap,
} from "./games/types";
import s from "./EntertainmentSuite.module.css";

const TOP_TABS: TabItem<EntTab>[] = [
  { value: "games", label: "休闲游戏大厅", icon: <Gamepad2 size={14} />, count: 8 },
  { value: "film", label: "花花影视", icon: <Film size={14} /> },
  { value: "piik", label: "Piik 屏幕共享", icon: <Cast size={14} /> },
];

const GAME_TABS: Array<{ id: ArcadeGameId; label: string; icon: React.ReactNode }> = [
  { id: "doudizhu", label: "三人斗地主", icon: <Spade size={13} /> },
  { id: "monopoly", label: "多人大富翁", icon: <Dices size={13} /> },
  { id: "tank", label: "坦克大战", icon: <Shield size={13} /> },
  { id: "match3", label: "消消乐", icon: <Gem size={13} /> },
  { id: "tetris", label: "俄罗斯方块", icon: <Blocks size={13} /> },
  { id: "g2048", label: "2048", icon: <Grid2x2 size={13} /> },
  { id: "snake", label: "贪吃蛇", icon: <Waypoints size={13} /> },
  { id: "retro_ra2", label: "FC / 红警修复", icon: <Joystick size={13} /> },
];

function parseEntTab(raw: string | undefined): EntTab | null {
  if (raw === "games" || raw === "film" || raw === "piik") return raw;
  return null;
}

export default function EntertainmentSuite({ tool }: ToolPageProps) {
  const inShell = isInDesktopShell();
  const isActiveWindow = useIsActiveWindow();
  const routeSubTab = useRoute((st) => st.sub.tab);

  const [entTab, setEntTab] = useState<EntTab>(() => parseEntTab(routeSubTab) || "games");
  const [arcadeGame, setArcadeGame] = useState<ArcadeGameId>("doudizhu");
  const [leaderboardGame, setLeaderboardGame] = useState<LeaderboardGameKey>("doudizhu");

  // 原版花花影视桌面端探测与启动状态
  const [nativeCaps, setNativeCaps] = useState<NativeCapabilities | null>(() => getCachedNativeCapabilities());
  const [detectingNative, setDetectingNative] = useState(false);
  const [launchingFilm, setLaunchingFilm] = useState(false);
  const [pickingVlc, setPickingVlc] = useState(false);

  // 响应外部路由 sub.tab（如系统模块一键直达花花影视 ?tool=entertainment-suite&tab=film）
  useEffect(() => {
    const parsed = parseEntTab(routeSubTab);
    if (parsed) setEntTab(parsed);
  }, [routeSubTab]);

  const refreshNativeCaps = useCallback(
    async (silent = true) => {
      if (!inShell) return null;
      setDetectingNative(true);
      try {
        const res = await getNativeCapabilities();
        if (res) setNativeCaps(res);
        if (!silent) {
          if (res?.filmExeDetected) {
            toast.success("已检测到本机独立版花花影视程序 (HuahuaFilm.exe)");
          } else {
            toast.warning("暂未在本机目录发现 HuahuaFilm.exe，请确认桌面端安装完整");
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
      if (ev.app !== "huahua-film") return;
      setLaunchingFilm(false);
      if (ev.ok) {
        toast.success("已独立窗口启动原版花花影视（如已运行将自动置顶）");
      } else {
        toast.error(ev.error || "启动原版花花影视失败");
      }
    });
    return () => {
      unsubCaps();
      unsubLaunch();
    };
  }, [inShell, refreshNativeCaps]);

  const handleLaunchNativeFilm = () => {
    if (!inShell) {
      toast.info("当前处于浏览器预览模式，请在花花桌面端一键启动独立版花花影视；您可先使用下方内嵌网页放映室。");
      if (entTab !== "film") handleTabChange("film");
      return;
    }
    setLaunchingFilm(true);
    const sent = openHuahuaFilm();
    if (!sent) {
      setLaunchingFilm(false);
      toast.warning("未能与桌面宿主通信，请确认正在桌面客户端中运行。");
      return;
    }
    // 兜底释放 loading（若收到 native_app_launched 回执会提前释放）
    window.setTimeout(() => setLaunchingFilm(false), 1800);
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
          .post("/api/v1/runtimes/link", { component: "libvlc", path: res.path }, { skipAuthPrompt: true, skipLicensePrompt: true })
          .catch(() => null);
      }
      toast.success(`已挂载 LibVLC 运行库：${res.path || ""}`);
      await refreshNativeCaps(true);
    } finally {
      setPickingVlc(false);
    }
  };

  const {
    data: lbData,
    error: lbError,
    loading: lbLoading,
    reload: reloadLeaderboards,
    setData: setLbData,
  } = useAsync<{ leaderboards?: LeaderboardsMap }>(
    () => api<{ leaderboards?: LeaderboardsMap }>("/api/v1/ecosystem/games/leaderboard"),
    []
  );

  const leaderboards = lbData?.leaderboards || {};

  const handleScoreSubmitted = useCallback(
    (boards: LeaderboardsMap | null) => {
      if (boards) {
        setLbData({ leaderboards: boards });
      } else {
        reloadLeaderboards({ silent: true });
      }
    },
    [reloadLeaderboards, setLbData]
  );

  const handleRefreshLeaderboard = useCallback(() => {
    reloadLeaderboards({ silent: true });
  }, [reloadLeaderboards]);

  const selectGame = (gid: ArcadeGameId) => {
    setArcadeGame(gid);
    setLeaderboardGame(GAME_TO_LEADERBOARD[gid]);
  };

  const handleTabChange = (nextTab: EntTab) => {
    setEntTab(nextTab);
    if (useRoute.getState().toolId === tool.id) {
      useRoute.getState().setSub({ tab: nextTab });
    }
  };

  const filmDetected = Boolean(nativeCaps?.filmExeDetected);
  const libvlcDetected = Boolean(nativeCaps?.libvlcDetected);

  return (
    <Page>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="8 款联机与街机小游戏排行榜、独立原版花花影视桌面端与内嵌放映室、Piik 局域网屏幕共享"
        badge={
          inShell ? (
            <Badge tone={filmDetected ? "success" : "warning"} dot>
              {filmDetected ? "花花影视桌面端已就绪" : "桌面宿主已连接"}
            </Badge>
          ) : (
            <Badge tone="info">浏览器预览模式</Badge>
          )
        }
        actions={
          <Button
            variant="primary"
            icon={<ExternalLink size={14} />}
            loading={launchingFilm}
            onClick={handleLaunchNativeFilm}
          >
            独立窗口启动原版花花影视
          </Button>
        }
      />

      <Tabs items={TOP_TABS} value={entTab} onChange={handleTabChange} />

      {entTab === "games" && (
        <div>
          <div className={s.gameNav} role="tablist" aria-label="游戏列表">
            {GAME_TABS.map((g) => {
              const active = arcadeGame === g.id;
              return (
                <button
                  key={g.id}
                  type="button"
                  role="tab"
                  aria-selected={active}
                  className={clsx(s.gameTabBtn, active && s.gameTabBtnActive)}
                  onClick={() => selectGame(g.id)}
                >
                  {g.icon}
                  <span>{g.label}</span>
                </button>
              );
            })}
          </div>

          <div className={s.arcadeLayout}>
            <div style={{ minWidth: 0 }}>
              {arcadeGame === "doudizhu" && (
                <DoudizhuGame activeWindow={isActiveWindow} onFinished={handleRefreshLeaderboard} />
              )}
              {arcadeGame === "monopoly" && (
                <MonopolyGame activeWindow={isActiveWindow} onFinished={handleRefreshLeaderboard} />
              )}
              {arcadeGame === "tank" && <TankGame onScoreSubmitted={handleScoreSubmitted} />}
              {arcadeGame === "match3" && <Match3Game onScoreSubmitted={handleScoreSubmitted} />}
              {arcadeGame === "tetris" && (
                <TetrisGame activeWindow={isActiveWindow} onScoreSubmitted={handleScoreSubmitted} />
              )}
              {arcadeGame === "g2048" && (
                <Game2048 activeWindow={isActiveWindow} onScoreSubmitted={handleScoreSubmitted} />
              )}
              {arcadeGame === "snake" && (
                <SnakeGame activeWindow={isActiveWindow} onScoreSubmitted={handleScoreSubmitted} />
              )}
              {arcadeGame === "retro_ra2" && <RetroRa2Stage onScoreSubmitted={handleScoreSubmitted} />}
            </div>

            <LeaderboardPanel
              leaderboards={leaderboards}
              selectedGame={leaderboardGame}
              onSelectGame={setLeaderboardGame}
              loading={lbLoading}
              error={lbError}
              onRefresh={() => reloadLeaderboards()}
            />
          </div>
        </div>
      )}

      {entTab === "film" && (
        <div className="hh-col hh-gap-4">
          {/* 原版花花影视桌面端（HuahuaFilm.exe）专属启动与片源同步卡片 */}
          <Card variant="accent" padding="default">
            <div className="hh-col hh-gap-3">
              <div className="hh-between hh-row-wrap hh-gap-3">
                <div className="hh-col hh-gap-1" style={{ minWidth: 0, flex: "1 1 320px" }}>
                  <div className="hh-row-wrap hh-gap-2">
                    <strong style={{ fontSize: "var(--fs-14)", display: "inline-flex", alignItems: "center", gap: 6 }}>
                      <Film size={16} style={{ color: "var(--accent-text)" }} />
                      原版花花影视桌面端（HuahuaFilm.exe）
                    </strong>
                    {inShell ? (
                      <>
                        <Badge tone={filmDetected ? "success" : "warning"} dot>
                          {filmDetected ? "已检测到 HuahuaFilm.exe" : "未检测到 HuahuaFilm.exe"}
                        </Badge>
                        <Badge tone={libvlcDetected ? "success" : "neutral"} dot>
                          {libvlcDetected ? "LibVLC 硬解已就绪" : "LibVLC 未挂载"}
                        </Badge>
                      </>
                    ) : (
                      <Badge tone="warning" icon={<Monitor size={12} />}>
                        需在桌面客户端运行
                      </Badge>
                    )}
                  </div>
                  <div className="hh-small hh-muted">
                    独立窗口原版客户端自动同步本机片源站点与运行库路径，支持 LibVLC 多格式硬解、全屏追剧与独立任务栏窗口；如程序已在运行，再次点击会直接置顶唤回。
                  </div>
                  {inShell && nativeCaps?.filmExePath && (
                    <div className="hh-xs hh-subtle hh-mono hh-ellipsis" title={nativeCaps.filmExePath}>
                      程序路径：{nativeCaps.filmExePath}
                    </div>
                  )}
                  {inShell && nativeCaps?.libvlcPath && (
                    <div className="hh-xs hh-subtle hh-mono hh-ellipsis" title={nativeCaps.libvlcPath}>
                      LibVLC 路径：{nativeCaps.libvlcPath}
                    </div>
                  )}
                </div>

                <div className="hh-row-wrap hh-gap-2">
                  <Button
                    variant="primary"
                    icon={<ExternalLink size={14} />}
                    loading={launchingFilm}
                    onClick={handleLaunchNativeFilm}
                  >
                    独立窗口启动原版花花影视
                  </Button>
                  {inShell && (
                    <>
                      <Button
                        size="sm"
                        icon={<FolderOpen size={14} />}
                        loading={pickingVlc}
                        onClick={handlePickLibVlc}
                      >
                        挂载 LibVLC 目录
                      </Button>
                      <Button
                        size="sm"
                        variant="ghost"
                        icon={<RefreshCw size={14} />}
                        loading={detectingNative}
                        onClick={() => void refreshNativeCaps(false)}
                      >
                        重新检测
                      </Button>
                    </>
                  )}
                </div>
              </div>

              {!inShell && (
                <Alert tone="info" title="当前为浏览器预览环境">
                  浏览器无法直接拉起本机独立 <code>HuahuaFilm.exe</code> 进程。您可以直接使用下方内嵌网页放映室进行倍速审片与断点续播，或在桌面端 <strong>HuahuaToolbox.exe</strong> 中一键启动独立版花花影视。
                </Alert>
              )}
            </div>
          </Card>

          {/* 完整保留原有内嵌花花影视放映室 */}
          <HuahuaFilmTab />
        </div>
      )}

      {entTab === "piik" && <PiikShareTab />}
    </Page>
  );
}
