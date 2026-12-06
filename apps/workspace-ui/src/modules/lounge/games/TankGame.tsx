import { useCallback, useEffect, useRef, useState } from "react";
import { ExternalLink, Radio, RotateCcw, Shield, Trophy } from "lucide-react";
import { api, errMsg } from "@/core/api";
import { isInDesktopShell, postDesktopShellMessage } from "@/core/desktop";
import { Badge, Button, Panel, toast } from "@/ui";
import { submitVerifiedArcadeScore, type ArcadeCatalogResponse, type LeaderboardsMap } from "./types";
import s from "../EntertainmentSuite.module.css";

interface Props {
  onScoreSubmitted: (boards: LeaderboardsMap | null) => void;
}

/**
 * 经典坦克大战（真实 bridge.js 运行态得分回传协议）：
 *  - 彻底移除伪造的 `800 + random * 600` 随机假分！
 *  - 加载本机真实 316MB tools\arcade\tank.html?arcade=1 + bridge.js，监听 `arcadeState` 实时回传真实得分与通关/阵亡状态。
 */
export function TankGame({ onScoreSubmitted }: Props) {
  const iframeRef = useRef<HTMLIFrameElement | null>(null);
  const sessionIdRef = useRef<string>(`tank_${Date.now()}`);
  const lastSubmittedScoreRef = useRef<number>(0);

  const [reloadSeq, setReloadSeq] = useState(0);
  const [submitting, setSubmitting] = useState(false);
  const [frameSrc, setFrameSrc] = useState("/api/v1/ecosystem/arcade/static/tank.html?arcade=1");
  const [bridgeConnected, setBridgeConnected] = useState(false);
  const [liveScore, setLiveScore] = useState(0);
  const [sessionBest, setSessionBest] = useState(0);
  const [gameOver, setGameOver] = useState(false);

  const inShell = isInDesktopShell();

  // 优先连接真实 tools\arcade 静态源（含真实 bridge.js），若未探测到则优雅回退内置 tank.html
  useEffect(() => {
    let alive = true;
    api<ArcadeCatalogResponse>("/api/v1/ecosystem/arcade/catalog")
      .then((cat) => {
        if (!alive) return;
        if (cat?.detected && cat.tankReady && cat.tankEntryUrl) {
          setFrameSrc(cat.tankEntryUrl);
        } else {
          setFrameSrc("/assets/arcade/tank.html?arcade=1");
        }
      })
      .catch(() => {
        if (alive) setFrameSrc("/assets/arcade/tank.html?arcade=1");
      });
    return () => {
      alive = false;
    };
  }, []);

  const commitRealScore = useCallback(
    async (scoreToSubmit: number, done: boolean, silent = false) => {
      const cleanScore = Math.max(0, Math.round(scoreToSubmit));
      if (cleanScore <= 0) {
        if (!silent) toast.warning("当前本局真实得分为 0，请先击毁敌方坦克获得真实战绩后再登记上榜");
        return;
      }
      if (silent && cleanScore <= lastSubmittedScoreRef.current) {
        return;
      }
      setSubmitting(true);
      try {
        const boards = await submitVerifiedArcadeScore({
          gameId: "tank_battle",
          score: cleanScore,
          level: Math.max(1, Math.floor(cleanScore / 1000) + 1),
          done,
          sessionId: sessionIdRef.current,
        });
        lastSubmittedScoreRef.current = cleanScore;
        onScoreSubmitted(boards);
        toast.success(`坦克大战真实战绩 ${cleanScore} 分已同步至全员排行榜`);
      } catch (e) {
        if (!silent) toast.error(errMsg(e));
      } finally {
        setSubmitting(false);
      }
    },
    [onScoreSubmitted]
  );

  // 监听真实 bridge.js 通过 postMessage 发出的 arcadeState 实时遥测事件
  useEffect(() => {
    const onMessage = (ev: MessageEvent) => {
      const iframeWin = iframeRef.current?.contentWindow;
      if (!iframeWin || ev.source !== iframeWin) return;
      const data = ev.data;
      if (!data || !data.arcadeState) return;

      setBridgeConnected(true);
      const rawScore = Math.max(0, Math.round(Number(data.score) || 0));
      const isDone = Boolean(data.done);

      setLiveScore(rawScore);
      setGameOver(isDone);
      setSessionBest((prev) => {
        const nextBest = Math.max(prev, rawScore);
        if (isDone && nextBest > 0 && nextBest > lastSubmittedScoreRef.current) {
          void commitRealScore(nextBest, true, true);
        }
        return nextBest;
      });
    };

    window.addEventListener("message", onMessage);
    return () => window.removeEventListener("message", onMessage);
  }, [commitRealScore]);

  // 兜底同源轮询 window.arcadeRead()（当 fallback 到 /assets/arcade/tank.html 且无独立 bridge.js 时仍读取真实游戏状态！）
  useEffect(() => {
    const timer = window.setInterval(() => {
      try {
        const win = iframeRef.current?.contentWindow as any;
        if (!win) return;
        let rawScore = -1;
        let isDone = false;
        if (typeof win.arcadeRead === "function") {
          const st = win.arcadeRead();
          if (st && typeof st.score === "number") {
            rawScore = Math.max(0, Math.round(st.score));
            isDone = Boolean(st.done);
          }
        } else if (win.document) {
          const el = win.document.getElementById("score");
          if (el && el.textContent) {
            const parsed = Number(el.textContent.trim());
            if (Number.isFinite(parsed) && parsed >= 0) {
              rawScore = Math.round(parsed);
            }
          }
        }
        if (rawScore >= 0) {
          setBridgeConnected(true);
          setLiveScore(rawScore);
          setGameOver(isDone);
          setSessionBest((prev) => {
            const nextBest = Math.max(prev, rawScore);
            if (isDone && nextBest > 0 && nextBest > lastSubmittedScoreRef.current) {
              void commitRealScore(nextBest, true, true);
            }
            return nextBest;
          });
        }
      } catch {
        /* 跨域场景下依赖 bridge.js postMessage */
      }
    }, 350);
    return () => window.clearInterval(timer);
  }, [commitRealScore, reloadSeq]);

  const handleReload = () => {
    sessionIdRef.current = `tank_${Date.now()}`;
    lastSubmittedScoreRef.current = 0;
    setLiveScore(0);
    setSessionBest(0);
    setGameOver(false);
    setBridgeConnected(false);
    setReloadSeq((n) => n + 1);
  };

  return (
    <Panel
      title="经典坦克大战（真实 bridge.js 分数回传）"
      subtitle="方向键 / WASD 移动，空格 / J 开火 · 战绩由游戏引擎实时回传，严禁伪造随机分"
      icon={<Shield size={15} />}
      actions={
        <div className="hh-row-wrap hh-gap-2">
          <Badge tone={bridgeConnected ? "success" : "neutral"} icon={<Radio size={11} />}>
            {bridgeConnected ? `实时得分 ${liveScore} · 本局最高 ${sessionBest}` : "等待 bridge.js 同步…"}
          </Badge>
          {gameOver && sessionBest > 0 && <Badge tone="accent">本局已结算</Badge>}
          {inShell && (
            <Button
              size="sm"
              variant="ghost"
              icon={<ExternalLink size={13} />}
              onClick={() =>
                postDesktopShellMessage({
                  type: "open_arcade_window",
                  action: "open_arcade_window",
                  entry: "tank.html?arcade=1",
                })
              }
            >
              独立大窗
            </Button>
          )}
          <Button size="sm" icon={<RotateCcw />} onClick={handleReload}>
            重载街机
          </Button>
          <Button
            size="sm"
            variant="primary"
            icon={<Trophy />}
            loading={submitting}
            disabled={sessionBest <= 0}
            title={sessionBest <= 0 ? "请先在游戏中击毁坦克取得真实得分" : `上报本局真实最高分 ${sessionBest}`}
            onClick={() => void commitRealScore(sessionBest, gameOver, false)}
          >
            {sessionBest > 0 ? `登记真实战绩 (${sessionBest} 分)` : "击毁坦克后上榜"}
          </Button>
        </div>
      }
    >
      <iframe
        ref={iframeRef}
        key={`${frameSrc}-${reloadSeq}`}
        src={frameSrc}
        title="经典坦克大战"
        className={s.tankFrame}
      />
    </Panel>
  );
}
