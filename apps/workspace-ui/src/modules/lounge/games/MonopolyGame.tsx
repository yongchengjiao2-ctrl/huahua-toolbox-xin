import { useCallback, useEffect, useState } from "react";
import { Bot, Building2, Dices, LogOut, Play, RefreshCw, RotateCcw, SkipForward, Users } from "lucide-react";
import { api, errMsg } from "@/core/api";
import { effectiveUserId } from "@/core/conn";
import { clsx } from "@/core/format";
import { useAsync } from "@/core/hooks";
import { Badge, Button, EmptyState, ErrorState, LoadingBlock, Panel, toast } from "@/ui";
import { currentPlayerDisplayName, type MonopolyRoom } from "./types";
import s from "../EntertainmentSuite.module.css";

interface Props {
  activeWindow: boolean;
  onFinished: () => void;
}

function tileKindLabel(kind: string): string {
  switch (kind) {
    case "start":
      return "起点发薪";
    case "chance":
      return "机会卡";
    case "tax":
      return "维护税";
    case "rest":
      return "休息区";
    default:
      return "地产";
  }
}

export function MonopolyGame({ activeWindow, onFinished }: Props) {
  const [activeRoom, setActiveRoom] = useState<MonopolyRoom | null>(null);
  const [busy, setBusy] = useState(false);

  const { data, error, loading, reload } = useAsync<{ rooms?: MonopolyRoom[] }>(
    () => api<{ rooms?: MonopolyRoom[] }>("/api/v1/ecosystem/monopoly/rooms"),
    []
  );

  const rooms = data?.rooms || [];

  useEffect(() => {
    if (!activeRoom?.id || !data?.rooms) return;
    const fresh = data.rooms.find((r) => r.id === activeRoom.id);
    if (fresh) {
      setActiveRoom((prev) => {
        if (prev && !prev.finished && fresh.finished) onFinished();
        return fresh;
      });
    }
  }, [data, activeRoom?.id, onFinished]);

  const myUserId = effectiveUserId();
  const players = activeRoom?.players || [];
  const curPlayer = players[activeRoom?.turn ?? 0] || players[0];
  const isMyTurn = Boolean(activeRoom && curPlayer && curPlayer.userId === myUserId && activeRoom.started && !activeRoom.finished);

  useEffect(() => {
    if (!activeWindow || !activeRoom || activeRoom.finished || isMyTurn) return;
    const timer = window.setInterval(() => {
      reload({ silent: true });
    }, 3500);
    return () => window.clearInterval(timer);
  }, [activeWindow, activeRoom, isMyTurn, reload]);

  const createRoom = useCallback(
    async (withBots: boolean) => {
      setBusy(true);
      try {
        const playerName = currentPlayerDisplayName("花花大亨");
        const res = await api<{ room: MonopolyRoom }>("/api/v1/ecosystem/monopoly/create", {
          method: "POST",
          body: { title: `${playerName}的影视城棋局`, groupName: "", withBots },
        });
        let rm = res.room;
        if (withBots && rm) {
          const st = await api<{ room: MonopolyRoom }>("/api/v1/ecosystem/monopoly/act", {
            method: "POST",
            body: { roomId: rm.id, action: "start" },
          });
          rm = st.room;
        }
        setActiveRoom(rm);
        reload({ silent: true });
      } catch (e) {
        toast.error(errMsg(e));
      } finally {
        setBusy(false);
      }
    },
    [reload]
  );

  const joinRoom = useCallback(async (roomId: string) => {
    setBusy(true);
    try {
      const res = await api<{ room: MonopolyRoom }>("/api/v1/ecosystem/monopoly/join", {
        method: "POST",
        body: { roomId },
      });
      setActiveRoom(res.room);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setBusy(false);
    }
  }, []);

  const actRoom = useCallback(
    async (action: string) => {
      if (!activeRoom) return;
      setBusy(true);
      try {
        const res = await api<{ room: MonopolyRoom }>("/api/v1/ecosystem/monopoly/act", {
          method: "POST",
          body: { roomId: activeRoom.id, action },
        });
        setActiveRoom(res.room);
        if (res.room?.finished) {
          onFinished();
        }
      } catch (e) {
        toast.error(errMsg(e));
      } finally {
        setBusy(false);
      }
    },
    [activeRoom, onFinished]
  );

  if (!activeRoom) {
    return (
      <Panel
        title="花花短剧大富翁"
        subtitle="20 格影视城地产经营 · 掷双骰购地升级收租 · 资产最高者登顶"
        icon={<Dices size={15} />}
        actions={
          <div className="hh-row-wrap hh-gap-2">
            <Button size="sm" icon={<RefreshCw />} onClick={() => reload()} disabled={loading}>
              刷新棋局
            </Button>
            <Button size="sm" icon={<Users />} loading={busy} onClick={() => createRoom(false)}>
              创建联机房
            </Button>
            <Button size="sm" variant="primary" icon={<Bot />} loading={busy} onClick={() => createRoom(true)}>
              开启棋局 (含AI对手)
            </Button>
          </div>
        }
      >
        {loading && !data ? (
          <LoadingBlock rows={3} label="加载大富翁棋局" />
        ) : error ? (
          <ErrorState error={error} onRetry={() => reload()} />
        ) : rooms.length === 0 ? (
          <EmptyState
            compact
            icon={<Dices />}
            title="还没有进行中的大富翁棋局"
            description="点击右上角「开启棋局」即可和 AI 对手或同事在 20 格影视城展开资产角逐"
          />
        ) : (
          <div className="hh-col hh-gap-2">
            {rooms.map((rm) => (
              <div key={rm.id} className={s.lbRow}>
                <div className="hh-row-wrap hh-gap-2" style={{ minWidth: 0 }}>
                  <strong className="hh-ellipsis">{rm.title}</strong>
                  <Badge tone={rm.finished ? "success" : rm.started ? "accent" : "neutral"}>
                    {rm.finished ? "已完赛" : rm.started ? `进行中 · 第 ${rm.roundCount || 1} 回合` : "等待开局"}
                  </Badge>
                  <span className="hh-small hh-subtle">{(rm.players || []).length} 位玩家</span>
                </div>
                <Button size="sm" variant="soft" loading={busy} onClick={() => joinRoom(rm.id)}>
                  进入棋局
                </Button>
              </div>
            ))}
          </div>
        )}
      </Panel>
    );
  }

  return (
    <Panel
      title={activeRoom.title}
      icon={<Dices size={15} />}
      subtitle={`回合 ${activeRoom.roundCount || 1}${activeRoom.lastDice && (activeRoom.lastDice[0] || activeRoom.lastDice[1]) ? ` · 上次骰点 ${activeRoom.lastDice[0]} + ${activeRoom.lastDice[1]}` : ""}`}
      actions={
        <div className="hh-row-wrap hh-gap-2">
          <Badge tone={activeRoom.finished ? "success" : activeRoom.started ? "accent" : "neutral"}>
            {activeRoom.finished ? "已完赛" : activeRoom.started ? "进行中" : "准备中"}
          </Badge>
          {!activeRoom.started && !activeRoom.finished && (
            <Button size="sm" variant="primary" icon={<Play />} loading={busy} onClick={() => actRoom("start")}>
              开始棋局
            </Button>
          )}
          {isMyTurn && !activeRoom.pendingAction && (
            <Button size="sm" variant="primary" icon={<Dices />} loading={busy} onClick={() => actRoom("roll")}>
              掷双骰前进
            </Button>
          )}
          {isMyTurn && activeRoom.pendingAction && (
            <>
              <Button
                size="sm"
                variant="primary"
                icon={<Building2 />}
                loading={busy}
                onClick={() => actRoom(activeRoom.pendingAction!)}
              >
                {activeRoom.pendingAction === "upgrade" ? "升级影视基地" : "买下该地块"}
              </Button>
              <Button size="sm" icon={<SkipForward />} loading={busy} onClick={() => actRoom("skip")}>
                跳过
              </Button>
            </>
          )}
          <Button size="sm" icon={<RotateCcw />} loading={busy} onClick={() => createRoom(true)}>
            重新开局
          </Button>
          <Button
            size="sm"
            variant="ghost"
            icon={<LogOut />}
            onClick={() => {
              setActiveRoom(null);
              reload({ silent: true });
            }}
          >
            退出
          </Button>
        </div>
      }
    >
      {/* 玩家资产条 */}
      <div className={s.monoPlayers}>
        {players.map((p, idx) => (
          <div key={p.userId || idx} className={clsx(s.monoPlayerPill, idx === activeRoom.turn && !activeRoom.finished && s.monoPlayerTurn)}>
            <span
              style={{
                width: 9,
                height: 9,
                borderRadius: "50%",
                background: p.color || "var(--accent)",
                flexShrink: 0,
              }}
            />
            <strong>{p.displayName}</strong>
            <span className="hh-mono">现金 ¥{p.cash}</span>
            <span className="hh-subtle hh-mono">净值 ¥{p.netWorth}</span>
            <Badge tone={p.bankrupt ? "danger" : "neutral"}>{p.bankrupt ? "破产" : `#${p.position}`}</Badge>
          </div>
        ))}
      </div>

      {/* 20 格棋盘 */}
      <div className={s.monoBoard}>
        {(activeRoom.tiles || []).map((t) => {
          const herePlayers = players.filter((p) => !p.bankrupt && p.position === t.index);
          const owner = t.ownerSeat >= 0 ? players[t.ownerSeat] : null;
          const rent = t.currentRent ?? (t.baseRent > 0 ? t.baseRent * Math.max(1, t.level) : 0);
          return (
            <div key={t.index} className={clsx(s.monoTile, herePlayers.length > 0 && s.monoTileActive)}>
              {t.colorGroup && <div className={s.monoColorBar} style={{ background: t.colorGroup }} />}
              <div className="hh-row hh-between hh-gap-1">
                <strong className="hh-small hh-ellipsis" title={t.name}>
                  #{t.index} {t.name}
                </strong>
                {t.level > 0 && <Badge tone="accent">Lv.{t.level}</Badge>}
              </div>
              <div className="hh-xs hh-muted">
                {t.kind === "estate" && t.price > 0 ? `地价 ¥${t.price} · 租 ¥${rent}` : tileKindLabel(t.kind)}
              </div>
              {owner && (
                <div className="hh-xs" style={{ color: owner.color || "var(--accent-text)", fontWeight: 600 }}>
                  归属：{owner.displayName}
                </div>
              )}
              {herePlayers.length > 0 && (
                <div className="hh-row-wrap hh-gap-1" style={{ marginTop: "auto", paddingTop: 2 }}>
                  {herePlayers.map((hp) => (
                    <span
                      key={hp.userId}
                      className={s.monoToken}
                      style={{ background: hp.color || "var(--accent)" }}
                    >
                      {hp.displayName.slice(0, 2)}
                    </span>
                  ))}
                </div>
              )}
            </div>
          );
        })}
      </div>

      {/* 棋局播报 */}
      <div className={s.monoLog}>
        <span className="hh-muted">棋局播报：</span>
        <strong>{activeRoom.lastMoveLog || "点击右上角「掷双骰前进」开始回合"}</strong>
      </div>
    </Panel>
  );
}
