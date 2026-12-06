import { useEffect, useMemo, useRef, useState } from "react";
import {
  Copy,
  Download,
  ExternalLink,
  Gamepad2,
  Joystick,
  Play,
  RefreshCw,
  Rocket,
  Shield,
  Sparkles,
  Wrench,
} from "lucide-react";
import { api, errMsg, qs } from "@/core/api";
import { isInDesktopShell, postDesktopShellMessage } from "@/core/desktop";
import { copyText, fmtBytes } from "@/core/format";
import { useAsync, useDebounced } from "@/core/hooks";
import { Alert, Badge, Button, Panel, SearchInput, toast } from "@/ui";
import {
  submitVerifiedArcadeScore,
  type ArcadeCatalogResponse,
  type ArcadeGameEntry,
  type FcRomListResponse,
  type LeaderboardGameKey,
  type LeaderboardsMap,
  type RepublicStatus,
} from "./types";
import s from "../EntertainmentSuite.module.css";

interface Props {
  onScoreSubmitted: (boards: LeaderboardsMap | null) => void;
}

const ARCADE_CAT_LABELS: Record<string, string> = {
  all: "全部真实小游戏",
  cocos: "Cocos 精选",
  happy: "开心消消乐",
  moyu: "摸鱼小游戏",
  mini: "街机经典",
  web: "休闲闯关",
};

/**
 * 316MB 真实游戏大厅核心模块（彻底废除 16 字节假 FC ROM 头校验）：
 *  1. 517 款真实 FC .nes 卡带实时索引与真实二进制流 + 内嵌真 JSNES 2.1.0 模拟器（支持单人/双人同机与独立大窗）
 *  2. 真实挂载本机 tools\arcade\ 下的 Cocos / 开心消消乐 / 摸鱼小游戏 / 街机经典并实时回传 bridge.js 真实得分
 *  3. 红色警戒2：共和国之辉（RepublicWindow 宿主拉起 + 本机 Game.exe 检测 + Win10/11 兼容修复）
 */
export function RetroRa2Stage({ onScoreSubmitted }: Props) {
  const inShell = isInDesktopShell();
  const miniFrameRef = useRef<HTMLIFrameElement | null>(null);
  const lastMiniScoreRef = useRef<number>(0);

  const [fcMode, setFcMode] = useState<"1" | "2">("1");
  const [romQuery, setRomQuery] = useState("");
  const debouncedRomQuery = useDebounced(romQuery, 240);
  const [compatOnly, setCompatOnly] = useState(true);
  const [showRomCatalog, setShowRomCatalog] = useState(false);

  const [gameCat, setGameCat] = useState("all");
  const [activeMiniGame, setActiveMiniGame] = useState<ArcadeGameEntry | null>(null);
  const [miniLiveScore, setMiniLiveScore] = useState(0);
  const [launchingRa2, setLaunchingRa2] = useState(false);

  const {
    data: catalogData,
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

  const { data: romsData, loading: romsLoading } = useAsync<FcRomListResponse>(
    () =>
      api<FcRomListResponse>(
        `/api/v1/ecosystem/arcade/fc/roms${qs({
          q: debouncedRomQuery.trim(),
          compatibleOnly: compatOnly ? "1" : "",
          limit: 60,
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
    [debouncedRomQuery, compatOnly]
  );

  const { data: ra2Res } = useAsync<{ republic?: RepublicStatus }>(async () => {
    try {
      return await api<{ republic?: RepublicStatus }>("/api/v1/ecosystem/arcade/republic/status");
    } catch {
      const ps = await fetch("/assets/arcade/republic/repair-compatibility.ps1")
        .then((r) => (r.ok ? r.text() : ""))
        .catch(() => "");
      return {
        republic: {
          detected: Boolean(ps),
          arcadeDir: "",
          build: "1.006-cnCD",
          manifestFiles: 0,
          installed: false,
          repairScriptText: ps || "# repair-compatibility.ps1",
        },
      };
    }
  }, []);

  const ra2 = ra2Res?.republic;
  const scriptText = ra2?.repairScriptText || "# 正在加载 repair-compatibility.ps1 …";

  const playableGames = useMemo(() => {
    const all = (catalogData?.games || []).filter((g) => g.category !== "tank");
    if (gameCat === "all") return all;
    return all.filter((g) => g.category === gameCat);
  }, [catalogData?.games, gameCat]);

  // 监听内嵌 Cocos / 摸鱼 / 开心消消乐 的真实 bridge.js 分数回传
  useEffect(() => {
    if (!activeMiniGame) return;
    lastMiniScoreRef.current = 0;
    setMiniLiveScore(0);

    const onMessage = (ev: MessageEvent) => {
      const win = miniFrameRef.current?.contentWindow;
      if (!win || ev.source !== win || !ev.data || !ev.data.arcadeState) return;
      const sc = Math.max(0, Math.round(Number(ev.data.score) || 0));
      setMiniLiveScore((prev) => Math.max(prev, sc));
      if (ev.data.done && sc > 0 && sc > lastMiniScoreRef.current && activeMiniGame.scored) {
        lastMiniScoreRef.current = sc;
        const lbKey = (activeMiniGame.leaderboardKey || "match3") as LeaderboardGameKey;
        void submitVerifiedArcadeScore({ gameId: lbKey, score: sc, done: true }).then((boards) => {
          if (boards) {
            onScoreSubmitted(boards);
            toast.success(`${activeMiniGame.name} 真实战绩 ${sc} 分已同步上榜`);
          }
        });
      }
    };
    window.addEventListener("message", onMessage);
    return () => window.removeEventListener("message", onMessage);
  }, [activeMiniGame, onScoreSubmitted]);

  const handleOpenFcWindow = (twoPlayers: boolean) => {
    if (!inShell) {
      toast.info("当前为浏览器模式，请直接在下方内嵌 JSNES 模拟器中畅玩 517 款 FC 卡带。");
      return;
    }
    postDesktopShellMessage({
      type: "open_fc_window",
      action: "open_fc_window",
      mode: twoPlayers ? "2" : "1",
      twoPlayers,
    });
    toast.success(`已向桌面宿主请求打开 FC ${twoPlayers ? "双人同机" : "单人"}独立大窗`);
  };

  const handleOpenArcadeLobbyWindow = (entry = "index.html") => {
    if (!inShell) {
      toast.info("当前为浏览器模式，可直接点击下方卡片在网页内游玩。");
      return;
    }
    postDesktopShellMessage({
      type: "open_arcade_window",
      action: "open_arcade_window",
      entry,
    });
    toast.success("正在打开独立 WebView2 花花游戏大厅窗口");
  };

  const handleOpenRepublic = async () => {
    if (inShell) {
      postDesktopShellMessage({
        type: "open_republic_window",
        action: "open_republic_window",
      });
      toast.success("正在打开「红色警戒2：共和国之辉」原生组队与修复窗口");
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

  const handleCopyScript = async () => {
    const ok = await copyText(scriptText);
    if (ok) toast.success("已复制 Win10/Win11 兼容修复脚本");
    else toast.error("复制失败");
  };

  const fcIframeSrc = `${romsData?.emulatorUrl || "/api/v1/ecosystem/arcade/static/fcgame/index.html"}?mode=${fcMode}`;

  return (
    <div className="hh-col hh-gap-4">
      {/* 1. 真 517 款 FC .nes 模拟器（JSNES 2.1.0 + 真实 ROM 流） */}
      <Panel
        title="FC 红白机真实模拟器（517 款 .nes 真卡带库 · JSNES 2.1.0）"
        subtitle={
          romsData?.detected
            ? `已自动发现本机真实游戏库：${romsData.totalCount} 款 .nes 卡带（${romsData.compatibleCount} 款启动兼容）`
            : "扫描本机 tools\\arcade\\fcgame\\roms 真实 .nes 卡带库并提供完整二进制流加载"
        }
        icon={<Gamepad2 size={15} />}
        actions={
          <div className="hh-row-wrap hh-gap-2">
            <Badge tone={romsData?.jsnesReady ? "success" : "warning"} dot>
              {romsData?.jsnesReady ? `真模拟器就绪 · ${romsData.totalCount} 卡带` : "未检测到 tools\\arcade"}
            </Badge>
            <Button
              size="sm"
              variant={fcMode === "1" ? "soft" : "ghost"}
              onClick={() => setFcMode("1")}
            >
              单人模式
            </Button>
            <Button
              size="sm"
              variant={fcMode === "2" ? "soft" : "ghost"}
              onClick={() => setFcMode("2")}
            >
              双人同机
            </Button>
            <Button size="sm" variant="ghost" onClick={() => setShowRomCatalog((v) => !v)}>
              {showRomCatalog ? "收起 517 卡带索引" : `查看卡带索引 (${romsData?.totalCount || 0})`}
            </Button>
            {inShell && (
              <Button size="sm" variant="primary" icon={<ExternalLink size={13} />} onClick={() => handleOpenFcWindow(fcMode === "2")}>
                独立大窗运行
              </Button>
            )}
          </div>
        }
      >
        {romsData?.jsnesReady ? (
          <div className="hh-col hh-gap-3">
            <iframe
              key={fcIframeSrc}
              src={fcIframeSrc}
              title="FC 怀旧游戏真实模拟器"
              style={{
                width: "100%",
                height: 540,
                border: "1px solid var(--border)",
                borderRadius: "var(--r-md)",
                background: "#0d0c10",
                display: "block",
              }}
            />

            {showRomCatalog && (
              <div className="hh-col hh-gap-2">
                <div className="hh-row-wrap hh-between hh-gap-2">
                  <SearchInput
                    size="sm"
                    value={romQuery}
                    onChange={setRomQuery}
                    placeholder="搜索 517 款 FC 卡带（魂斗罗 / 超级玛丽 / 坦克 / 赤色要塞…）"
                    style={{ flex: 1, minWidth: 220 }}
                  />
                  <Button
                    size="sm"
                    variant={compatOnly ? "soft" : "ghost"}
                    onClick={() => setCompatOnly((v) => !v)}
                  >
                    {compatOnly ? "仅看兼容卡带 ✓" : "显示全部 517 款"}
                  </Button>
                </div>

                {romsLoading ? (
                  <div className="hh-small hh-subtle">正在检索 .nes 卡带索引…</div>
                ) : (
                  <div
                    style={{
                      display: "grid",
                      gridTemplateColumns: "repeat(auto-fill, minmax(230px, 1fr))",
                      gap: 8,
                      maxHeight: 260,
                      overflow: "auto",
                      padding: 4,
                    }}
                  >
                    {(romsData.roms || []).map((r) => (
                      <div
                        key={r.file}
                        style={{
                          padding: "8px 10px",
                          borderRadius: "var(--r-sm)",
                          border: "1px solid var(--border)",
                          background: "var(--surface-2)",
                          display: "flex",
                          flexDirection: "column",
                          gap: 4,
                        }}
                      >
                        <div className="hh-small hh-strong hh-ellipsis" title={r.name}>
                          {r.name}
                        </div>
                        <div className="hh-row hh-between hh-xs hh-subtle">
                          <span>
                            PRG {r.prgKb}KB · CHR {r.chrKb}KB · {fmtBytes(r.sizeBytes)}
                          </span>
                          <a href={r.romUrl} download={`${r.id}.nes`} style={{ color: "var(--accent-text)" }}>
                            下载 ROM
                          </a>
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            )}
          </div>
        ) : (
          <Alert tone="warning" title="未检测到本机 316MB tools\\arcade 资产目录">
            未在应用目录或本机外置资源目录 <code>tools\arcade</code> 检测到真实 FC ROM 与 JSNES 模拟器文件。
          </Alert>
        )}
      </Panel>

      {/* 2. 真实 316MB Cocos / 开心消消乐 / 摸鱼小游戏库 */}
      <Panel
        title="Cocos 精选 · 开心消消乐 · 摸鱼真实游戏库"
        subtitle={
          catalogData?.arcadeDir
            ? `资产目录：${catalogData.arcadeDir} · 真实原生 HTML5 / Cocos 静态挂载 + bridge.js 实时计分`
            : "自动挂载本机 tools\\arcade\\cocos、happy、moyu 等全部真小游戏"
        }
        icon={<Joystick size={15} />}
        actions={
          <div className="hh-row-wrap hh-gap-2">
            {inShell && (
              <Button size="sm" variant="soft" icon={<ExternalLink size={13} />} onClick={() => handleOpenArcadeLobbyWindow("index.html")}>
                独立大窗游戏大厅
              </Button>
            )}
            <Button size="sm" variant="ghost" icon={<RefreshCw size={13} />} loading={catalogLoading} onClick={() => reloadCatalog()}>
              刷新
            </Button>
          </div>
        }
      >
        <div className="hh-col hh-gap-3">
          <div className="hh-row-wrap hh-gap-1">
            {Object.entries(ARCADE_CAT_LABELS).map(([k, label]) => (
              <Button
                key={k}
                size="sm"
                variant={gameCat === k ? "soft" : "ghost"}
                onClick={() => setGameCat(k)}
              >
                {label}
              </Button>
            ))}
          </div>

          {activeMiniGame && (
            <div className="hh-col hh-gap-2">
              <div className="hh-row-wrap hh-between hh-gap-2">
                <div className="hh-row hh-gap-2">
                  <strong className="hh-small">
                    {activeMiniGame.icon} 正在运行：{activeMiniGame.name}
                  </strong>
                  {activeMiniGame.scored && (
                    <Badge tone="accent">bridge.js 真实得分：{miniLiveScore}</Badge>
                  )}
                </div>
                <div className="hh-row hh-gap-2">
                  {activeMiniGame.scored && miniLiveScore > 0 && (
                    <Button
                      size="sm"
                      variant="primary"
                      icon={<Sparkles size={13} />}
                      onClick={() => {
                        const lbKey = (activeMiniGame.leaderboardKey || "match3") as LeaderboardGameKey;
                        void submitVerifiedArcadeScore({ gameId: lbKey, score: miniLiveScore, done: true }).then(
                          (boards) => {
                            if (boards) {
                              onScoreSubmitted(boards);
                              toast.success(`${activeMiniGame.name} 真实战绩 ${miniLiveScore} 分已上榜`);
                            }
                          }
                        );
                      }}
                    >
                      登记本局真实战绩 ({miniLiveScore})
                    </Button>
                  )}
                  <Button size="sm" variant="ghost" onClick={() => setActiveMiniGame(null)}>
                    关闭当前游戏
                  </Button>
                </div>
              </div>
              <iframe
                ref={miniFrameRef}
                key={activeMiniGame.id}
                src={activeMiniGame.entryUrl}
                title={activeMiniGame.name}
                style={{
                  width: "100%",
                  height: 500,
                  border: "1px solid var(--border)",
                  borderRadius: "var(--r-md)",
                  background: "var(--bg)",
                  display: "block",
                }}
              />
            </div>
          )}

          <div
            style={{
              display: "grid",
              gridTemplateColumns: "repeat(auto-fill, minmax(210px, 1fr))",
              gap: 10,
            }}
          >
            {playableGames.map((g) => (
              <div
                key={g.id}
                style={{
                  padding: 12,
                  borderRadius: "var(--r-md)",
                  border: activeMiniGame?.id === g.id ? "1px solid var(--accent)" : "1px solid var(--border)",
                  background: "var(--surface-2)",
                  display: "flex",
                  flexDirection: "column",
                  gap: 6,
                }}
              >
                <div className="hh-row hh-between hh-gap-1">
                  <strong className="hh-small hh-ellipsis">
                    {g.icon} {g.name}
                  </strong>
                  <Badge tone={g.available ? "success" : "neutral"}>{g.available ? "就绪" : "缺失"}</Badge>
                </div>
                <div className="hh-xs hh-muted" style={{ flex: 1 }}>
                  {g.description}
                </div>
                <div className="hh-row hh-gap-1">
                  <Button
                    size="sm"
                    variant={activeMiniGame?.id === g.id ? "soft" : "secondary"}
                    block
                    icon={<Play size={12} />}
                    disabled={!g.available}
                    onClick={() => setActiveMiniGame(g)}
                  >
                    {activeMiniGame?.id === g.id ? "运行中" : "立即畅玩"}
                  </Button>
                  {inShell && g.available && (
                    <Button
                      size="sm"
                      variant="ghost"
                      icon={<ExternalLink size={12} />}
                      title="独立大窗打开"
                      onClick={() => handleOpenArcadeLobbyWindow(g.relPath + "?arcade=1")}
                    />
                  )}
                </div>
              </div>
            ))}
          </div>
        </div>
      </Panel>

      {/* 3. 红色警戒2：共和国之辉（RepublicWindow 宿主 + Win10/11 启动修复） */}
      <Panel
        title="红色警戒2：共和国之辉 · 局域网组队与 Win10/Win11 启动修复"
        subtitle="调用原生 RepublicWindow 组队窗口 / 自动修复 Win10/11 黑屏切屏崩溃并放行专用局域网联机"
        icon={<Wrench size={15} />}
        actions={
          <div className="hh-row-wrap hh-gap-2">
            {ra2?.build && <Badge tone="neutral">Build {ra2.build}</Badge>}
            {ra2?.manifestFiles ? <Badge tone="info">{ra2.manifestFiles} 项清单校验</Badge> : null}
            <Badge tone={ra2?.installed ? "success" : "neutral"} icon={<Shield size={11} />}>
              {ra2?.installed ? "Game.exe 已安装" : "待初始化安装"}
            </Badge>
            <Button size="sm" variant="primary" icon={<Rocket size={13} />} loading={launchingRa2} onClick={handleOpenRepublic}>
              {inShell ? "打开共和国之辉组队窗" : "启动 Game.exe"}
            </Button>
            <Button size="sm" icon={<Copy size={13} />} onClick={handleCopyScript}>
              复制修复脚本
            </Button>
            <a
              className="hh-btn hh-btn--sm"
              href="/api/v1/ecosystem/arcade/static/republic/repair-compatibility.ps1"
              download="repair-compatibility.ps1"
            >
              <Download size={13} />
              <span>下载 .ps1</span>
            </a>
          </div>
        }
      >
        <pre className={s.codePre}>{scriptText}</pre>
      </Panel>
    </div>
  );
}
