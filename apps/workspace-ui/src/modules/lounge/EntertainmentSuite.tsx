import { useCallback, useEffect, useState } from "react";
import {
  Blocks,
  Cast,
  Dices,
  ExternalLink,
  Eye,
  EyeOff,
  Film,
  Gamepad2,
  Gem,
  Grid2x2,
  Joystick,
  Music,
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
  openLxMusic,
  postDesktopShellMessage,
  type NativeCapabilities,
} from "@/core/desktop";
import { clsx } from "@/core/format";
import { useAsync } from "@/core/hooks";
import { useRoute } from "@/core/router";
import { useIsActiveWindow } from "@/core/window";
import { Badge, Button, Page, PageHeader, Tabs, toast, type TabItem } from "@/ui";
import { DoudizhuGame } from "./games/DoudizhuGame";
import { Game2048 } from "./games/Game2048";
import { HuahuaFilmTab } from "./games/HuahuaFilmTab";
import { LeaderboardPanel } from "./games/LeaderboardPanel";
import { LxMusicTab } from "./games/LxMusicTab";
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
  { value: "games", label: "316MB 真实游戏大厅", icon: <Gamepad2 size={14} />, count: 8 },
  { value: "music", label: "洛雪音乐", icon: <Music size={14} /> },
  { value: "film", label: "花花影视", icon: <Film size={14} /> },
  { value: "piik", label: "Piik 局域网共享", icon: <Cast size={14} /> },
];

const GAME_TABS: Array<{ id: ArcadeGameId; label: string; icon: React.ReactNode }> = [
  { id: "retro_ra2", label: "FC 517卡带 / Cocos / 红警", icon: <Joystick size={13} /> },
  { id: "tank", label: "坦克大战 (bridge.js)", icon: <Shield size={13} /> },
  { id: "doudizhu", label: "三人斗地主", icon: <Spade size={13} /> },
  { id: "monopoly", label: "多人大富翁", icon: <Dices size={13} /> },
  { id: "match3", label: "消消乐", icon: <Gem size={13} /> },
  { id: "tetris", label: "俄罗斯方块", icon: <Blocks size={13} /> },
  { id: "g2048", label: "2048", icon: <Grid2x2 size={13} /> },
  { id: "snake", label: "贪吃蛇", icon: <Waypoints size={13} /> },
];

function parseEntTab(raw: string | undefined): EntTab | null {
  if (raw === "games" || raw === "music" || raw === "film" || raw === "piik") return raw;
  return null;
}

export default function EntertainmentSuite({ tool }: ToolPageProps) {
  const inShell = isInDesktopShell();
  const isActiveWindow = useIsActiveWindow();
  const routeSubTab = useRoute((st) => st.sub.tab);

  const [entTab, setEntTab] = useState<EntTab>(() => parseEntTab(routeSubTab) || "games");
  const [arcadeGame, setArcadeGame] = useState<ArcadeGameId>("retro_ra2");
  const [leaderboardGame, setLeaderboardGame] = useState<LeaderboardGameKey>("fc_emulator");

  const [nativeCaps, setNativeCaps] = useState<NativeCapabilities | null>(() => getCachedNativeCapabilities());
  const [launchingFilm, setLaunchingFilm] = useState(false);
  const [launchingMusic, setLaunchingMusic] = useState(false);
  const [arcadeBossHidden, setArcadeBossHidden] = useState(false);

  useEffect(() => {
    const parsed = parseEntTab(routeSubTab);
    if (parsed) setEntTab(parsed);
  }, [routeSubTab]);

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
        if (ev.ok) toast.success("已独立窗口启动原版花花影视（如已运行将自动置顶）");
        else toast.error(ev.error || "启动原版花花影视失败");
      } else if (ev.app === "lx-music") {
        setLaunchingMusic(false);
        if (ev.ok) toast.success("已启动洛雪音乐独立软件（已注入 HUAHUA_MUSIC_DATA）");
        else toast.error(ev.error || "启动洛雪音乐失败");
      }
    });
    return () => {
      unsubCaps();
      unsubLaunch();
    };
  }, [inShell, refreshNativeCaps]);

  const handleQuickLaunchLxMusic = async () => {
    setLaunchingMusic(true);
    try {
      if (inShell && nativeCaps?.lxMusicDetected && openLxMusic()) {
        window.setTimeout(() => setLaunchingMusic(false), 1200);
        return;
      }
      await api("/api/v1/ecosystem/lx-music/launch", { method: "POST", body: {} });
      toast.success("已启动洛雪音乐独立软件（HUAHUA_MUSIC_DATA 已注入）");
    } catch {
      handleTabChange("music");
      toast.info("请先在「洛雪音乐」页签查看或挂载本机 lx-music-desktop.exe 目录");
    } finally {
      setLaunchingMusic(false);
    }
  };

  const handleQuickLaunchFilm = () => {
    if (!inShell) {
      handleTabChange("film");
      toast.info("已切换到花花影视独立控制台");
      return;
    }
    setLaunchingFilm(true);
    if (!openHuahuaFilm()) {
      setLaunchingFilm(false);
      handleTabChange("film");
      return;
    }
    window.setTimeout(() => setLaunchingFilm(false), 1400);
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
    toast.info(nextHidden ? "已瞬隐所有独立游戏大厅窗口" : "已恢复先前隐藏的游戏大厅窗口");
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
      if (boards) setLbData({ leaderboards: boards });
      else reloadLeaderboards({ silent: true });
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
  const lxDetected = Boolean(nativeCaps?.lxMusicDetected);

  return (
    <Page>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="316MB 真实游戏大厅（517 FC 真卡带 / 坦克 bridge.js / Cocos / 摸鱼 / 红警）、洛雪音乐独立软件、原生花花影视与 105MB Piik 局域网共享"
        badge={
          <div className="hh-row hh-gap-1">
            <Badge tone={lxDetected ? "success" : "info"} dot>
              {lxDetected ? "洛雪音乐已就绪" : "洛雪音乐"}
            </Badge>
            <Badge tone={filmDetected ? "success" : "neutral"} dot>
              {filmDetected ? "花花影视独立版已就绪" : inShell ? "桌面宿主已连接" : "浏览器模式"}
            </Badge>
          </div>
        }
        actions={
          <div className="hh-row-wrap hh-gap-2">
            <Button
              variant="soft"
              icon={<Music size={14} />}
              loading={launchingMusic}
              onClick={handleQuickLaunchLxMusic}
            >
              启动洛雪音乐
            </Button>
            <Button
              variant="primary"
              icon={<ExternalLink size={14} />}
              loading={launchingFilm}
              onClick={handleQuickLaunchFilm}
            >
              启动独立花花影视
            </Button>
            {inShell && entTab === "games" && (
              <Button
                size="sm"
                variant="ghost"
                icon={arcadeBossHidden ? <Eye size={14} /> : <EyeOff size={14} />}
                onClick={handleToggleArcadeBossKey}
              >
                {arcadeBossHidden ? "恢复游戏窗" : "老板键瞬隐游戏窗"}
              </Button>
            )}
          </div>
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
              {arcadeGame === "retro_ra2" && <RetroRa2Stage onScoreSubmitted={handleScoreSubmitted} />}
              {arcadeGame === "tank" && <TankGame onScoreSubmitted={handleScoreSubmitted} />}
              {arcadeGame === "doudizhu" && (
                <DoudizhuGame activeWindow={isActiveWindow} onFinished={handleRefreshLeaderboard} />
              )}
              {arcadeGame === "monopoly" && (
                <MonopolyGame activeWindow={isActiveWindow} onFinished={handleRefreshLeaderboard} />
              )}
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

      {entTab === "music" && (
        <LxMusicTab nativeCaps={nativeCaps} onRefreshNative={refreshNativeCaps} />
      )}

      {entTab === "film" && (
        <HuahuaFilmTab nativeCaps={nativeCaps} onRefreshNative={refreshNativeCaps} />
      )}

      {entTab === "piik" && <PiikShareTab />}
    </Page>
  );
}
