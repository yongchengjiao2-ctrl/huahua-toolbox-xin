import { useCallback, useEffect, useState } from "react";
import {
  Bot,
  Crown,
  Lightbulb,
  LogOut,
  Play,
  RefreshCw,
  RotateCcw,
  SkipForward,
  Spade,
  Users,
  X,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import { effectiveUserId } from "@/core/conn";
import { clsx } from "@/core/format";
import { useAsync } from "@/core/hooks";
import { Badge, Button, EmptyState, ErrorState, LoadingBlock, Panel, toast } from "@/ui";
import { currentPlayerDisplayName, type DdzRoom } from "./types";
import s from "../EntertainmentSuite.module.css";

interface Props {
  activeWindow: boolean;
  onFinished: () => void;
}

interface CardMeta {
  id: number;
  suit: string;
  label: string;
  isRed: boolean;
}

const SUITS = ["♠", "♥", "♣", "♦"];
const RANKS = ["3", "4", "5", "6", "7", "8", "9", "10", "J", "Q", "K", "A", "2"];

function ddzCardMeta(cardInt: number): CardMeta {
  const c = Number(cardInt || 0);
  if (c === 53) return { id: c, suit: "JOKER", label: "小王", isRed: false };
  if (c === 54) return { id: c, suit: "JOKER", label: "大王", isRed: true };
  const suit = SUITS[Math.floor((c - 1) / 13)] || "♠";
  const label = RANKS[(c - 1) % 13] || "?";
  return { id: c, suit, label, isRed: suit === "♥" || suit === "♦" };
}

function phaseLabel(phase: string): { label: string; tone: "neutral" | "accent" | "success" | "warning" | "info" } {
  switch (phase) {
    case "waiting":
      return { label: "等待开局", tone: "neutral" };
    case "bidding":
      return { label: "叫地主中", tone: "warning" };
    case "playing":
      return { label: "激战中", tone: "accent" };
    case "finished":
      return { label: "本局结算", tone: "success" };
    default:
      return { label: phase || "进行中", tone: "info" };
  }
}

export function DoudizhuGame({ activeWindow, onFinished }: Props) {
  const [activeRoom, setActiveRoom] = useState<DdzRoom | null>(null);
  const [selectedIds, setSelectedIds] = useState<Set<number>>(() => new Set());
  const [busy, setBusy] = useState(false);

  const { data, error, loading, reload } = useAsync<{ rooms?: DdzRoom[] }>(
    () => api<{ rooms?: DdzRoom[] }>("/api/v1/ecosystem/doudizhu/rooms"),
    []
  );

  const rooms = data?.rooms || [];

  // 如果大厅列表刷新且当前处于某房间中，保持同步
  useEffect(() => {
    if (!activeRoom?.id || !data?.rooms) return;
    const fresh = data.rooms.find((r) => r.id === activeRoom.id);
    if (fresh) {
      setActiveRoom((prev) => {
        if (prev && prev.phase !== "finished" && fresh.phase === "finished") {
          onFinished();
        }
        return fresh;
      });
    }
  }, [data, activeRoom?.id, onFinished]);

  const myUserId = effectiveUserId();
  const players = activeRoom?.players || [];
  const myIdx = Math.max(0, players.findIndex((p) => p && p.userId === myUserId));
  const mySeat = players[myIdx] || players[0] || { hand: [], handCount: 0, totalScore: 0, userId: "", displayName: "" };
  const myHand = (mySeat.hand || []).map(ddzCardMeta);
  const isMyTurn = Boolean(activeRoom && activeRoom.turn === myIdx && (activeRoom.phase === "bidding" || activeRoom.phase === "playing"));

  // 多人联机非自己回合时轻轮询房间状态（窗口未激活或离开时自动停止）
  useEffect(() => {
    if (!activeWindow || !activeRoom || activeRoom.phase === "finished" || isMyTurn) return;
    const timer = window.setInterval(() => {
      reload({ silent: true });
    }, 3500);
    return () => window.clearInterval(timer);
  }, [activeWindow, activeRoom, isMyTurn, reload]);

  const createRoom = useCallback(
    async (withBots: boolean) => {
      setBusy(true);
      try {
        const playerName = currentPlayerDisplayName("花花牌手");
        const res = await api<{ room: DdzRoom }>("/api/v1/ecosystem/doudizhu/create", {
          method: "POST",
          body: { title: `${playerName}的欢乐牌桌`, withBots },
        });
        let rm = res.room;
        if (withBots && rm && rm.phase === "waiting") {
          const r2 = await api<{ room: DdzRoom }>("/api/v1/ecosystem/doudizhu/act", {
            method: "POST",
            body: { roomId: rm.id, action: "ready" },
          });
          rm = r2.room;
        }
        setActiveRoom(rm);
        setSelectedIds(new Set());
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
      const res = await api<{ room: DdzRoom }>("/api/v1/ecosystem/doudizhu/join", {
        method: "POST",
        body: { roomId },
      });
      setActiveRoom(res.room);
      setSelectedIds(new Set());
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setBusy(false);
    }
  }, []);

  const actRoom = useCallback(
    async (action: string, extra: Record<string, any> = {}) => {
      if (!activeRoom) return;
      setBusy(true);
      try {
        const res = await api<{ room: DdzRoom }>("/api/v1/ecosystem/doudizhu/act", {
          method: "POST",
          body: { roomId: activeRoom.id, action, ...extra },
        });
        setActiveRoom(res.room);
        setSelectedIds(new Set());
        if (res.room?.phase === "finished") {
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

  const toggleCard = (cardId: number) => {
    setSelectedIds((prev) => {
      const next = new Set(prev);
      if (next.has(cardId)) next.delete(cardId);
      else next.add(cardId);
      return next;
    });
  };

  const playSelected = () => {
    const cards = Array.from(selectedIds);
    if (!cards.length) {
      toast.warning("请先点选要出的扑克牌");
      return;
    }
    actRoom("play", { cards });
  };

  const requestHint = async () => {
    if (!activeRoom) return;
    setBusy(true);
    try {
      const res = await api<{ cards?: number[] }>(
        `/api/v1/ecosystem/doudizhu/hint?roomId=${encodeURIComponent(activeRoom.id)}`
      );
      const cards = res.cards || [];
      setSelectedIds(new Set(cards));
      if (cards.length === 0) {
        toast.info("没有大过上家的牌，建议点击「不出」");
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setBusy(false);
    }
  };

  if (!activeRoom) {
    return (
      <Panel
        title="三人斗地主大厅"
        subtitle="54 张完整发牌 · 叫抢地主 · 炸弹王炸与春天翻倍"
        icon={<Spade size={15} />}
        actions={
          <div className="hh-row-wrap hh-gap-2">
            <Button size="sm" icon={<RefreshCw />} onClick={() => reload()} disabled={loading}>
              刷新房间
            </Button>
            <Button size="sm" icon={<Users />} loading={busy} onClick={() => createRoom(false)}>
              创建联机房
            </Button>
            <Button size="sm" variant="primary" icon={<Bot />} loading={busy} onClick={() => createRoom(true)}>
              单人开局 (配2名AI)
            </Button>
          </div>
        }
      >
        {loading && !data ? (
          <LoadingBlock rows={3} label="加载斗地主房间" />
        ) : error ? (
          <ErrorState error={error} onRetry={() => reload()} />
        ) : rooms.length === 0 ? (
          <EmptyState
            compact
            icon={<Spade />}
            title="当前暂无公开牌桌"
            description="点击「单人开局」立刻匹配 2 名智能 AI 牌友，或创建多人联机房间邀请同事"
          />
        ) : (
          <div className="hh-col hh-gap-2">
            {rooms.map((rm) => {
              const pInfo = phaseLabel(rm.phase);
              return (
                <div key={rm.id} className={s.lbRow}>
                  <div className="hh-row-wrap hh-gap-2" style={{ minWidth: 0 }}>
                    <strong className="hh-ellipsis">{rm.title}</strong>
                    <Badge tone={pInfo.tone}>{pInfo.label}</Badge>
                    <span className="hh-small hh-subtle">{(rm.players || []).length}/3 人</span>
                  </div>
                  <Button size="sm" variant="soft" loading={busy} onClick={() => joinRoom(rm.id)}>
                    进入牌桌
                  </Button>
                </div>
              );
            })}
          </div>
        )}
      </Panel>
    );
  }

  const pInfo = phaseLabel(activeRoom.phase);
  const canPass = Boolean((activeRoom.lastCards || []).length && activeRoom.lastSeat !== myIdx);

  return (
    <Panel
      title={activeRoom.title}
      icon={<Spade size={15} />}
      subtitle={`叫分 ${activeRoom.highBid || 1} × 倍率 ${activeRoom.multiplier || 1}`}
      actions={
        <div className="hh-row-wrap hh-gap-2">
          <Badge tone={pInfo.tone}>{pInfo.label}</Badge>
          {activeRoom.spring && <Badge tone="warning">春天翻倍</Badge>}
          <Button size="sm" icon={<RefreshCw />} onClick={() => reload({ silent: true })} disabled={busy}>
            同步
          </Button>
          <Button size="sm" icon={<RotateCcw />} loading={busy} onClick={() => actRoom("restart")}>
            再来一局
          </Button>
          <Button
            size="sm"
            variant="ghost"
            icon={<LogOut />}
            onClick={() => {
              setActiveRoom(null);
              setSelectedIds(new Set());
              reload({ silent: true });
            }}
          >
            退出大厅
          </Button>
        </div>
      }
    >
      {/* 三张地主底牌 */}
      <div className={s.ddzBottomBar}>
        <span className="hh-small hh-muted">地主底牌：</span>
        {(activeRoom.bottom || []).length > 0 ? (
          (activeRoom.bottom || []).map((cid) => {
            const cm = ddzCardMeta(cid);
            return (
              <span key={cid} className={clsx(s.ddzMiniCard, cm.isRed && s.ddzMiniCardRed)}>
                {cm.suit !== "JOKER" && <span>{cm.suit}</span>}
                <span>{cm.label}</span>
              </span>
            );
          })
        ) : (
          <span className="hh-small hh-subtle">叫分确定地主后揭晓</span>
        )}
      </div>

      {/* 三家座位 */}
      <div className={s.ddzSeats}>
        {players.map((seat, idx) => {
          const isTurn = activeRoom.turn === idx && (activeRoom.phase === "bidding" || activeRoom.phase === "playing");
          const isLandlord = activeRoom.landlord === idx;
          const isMe = idx === myIdx;
          return (
            <div key={seat.userId || idx} className={clsx(s.ddzSeat, isTurn && s.ddzSeatTurn)}>
              <div className="hh-row hh-between hh-gap-1">
                <div className="hh-row hh-gap-1" style={{ minWidth: 0 }}>
                  {isLandlord && <Crown size={13} className="hh-accent" />}
                  <strong className="hh-ellipsis">
                    {seat.displayName || "空位"}
                    {isMe ? " (我)" : ""}
                  </strong>
                </div>
                <Badge tone={seat.handCount <= 3 && activeRoom.phase === "playing" ? "danger" : "neutral"}>
                  余 {seat.handCount ?? 0} 张
                </Badge>
              </div>
              <div className="hh-row hh-between hh-small hh-muted">
                <span>
                  {activeRoom.landlord >= 0 ? (isLandlord ? "地主" : "农民") : seat.isBot ? "AI 牌友" : "玩家"}
                </span>
                <span className="hh-mono">
                  累计 {seat.totalScore ?? 0}
                  {activeRoom.phase === "finished" && typeof seat.delta === "number" && seat.delta !== 0
                    ? ` (${seat.delta > 0 ? "+" : ""}${seat.delta})`
                    : ""}
                </span>
              </div>
            </div>
          );
        })}
      </div>

      {/* 桌面最近一手牌 */}
      <div className={s.ddzTableCenter}>
        <div className="hh-strong" style={{ fontSize: "var(--fs-13)" }}>
          {activeRoom.notice || "等待行动"}
        </div>
        {(activeRoom.lastCards || []).length > 0 && (
          <div className="hh-row-wrap hh-gap-1" style={{ justifyContent: "center" }}>
            {activeRoom.lastCards!.map((cid) => {
              const cm = ddzCardMeta(cid);
              return (
                <span key={cid} className={clsx(s.ddzMiniCard, cm.isRed && s.ddzMiniCardRed)}>
                  {cm.suit !== "JOKER" && <span>{cm.suit}</span>}
                  <span>{cm.label}</span>
                </span>
              );
            })}
            {activeRoom.lastPattern && <Badge tone="accent">{activeRoom.lastPattern}</Badge>}
          </div>
        )}
      </div>

      {/* 我的手牌扇面 */}
      <div className={s.ddzHand}>
        {myHand.map((c) => {
          const sel = selectedIds.has(c.id);
          return (
            <button
              key={c.id}
              type="button"
              className={clsx(s.ddzCard, c.isRed && s.ddzCardRed, sel && s.ddzCardSelected)}
              onClick={() => toggleCard(c.id)}
              aria-pressed={sel}
            >
              <span>{c.label}</span>
              <span style={{ fontSize: c.suit === "JOKER" ? 10 : 15 }}>{c.suit}</span>
            </button>
          );
        })}
      </div>

      {/* 操作栏 */}
      <div className="hh-row-wrap hh-gap-2" style={{ justifyContent: "center", marginTop: 12 }}>
        {activeRoom.phase === "waiting" ? (
          <>
            <Button variant="primary" size="sm" icon={<Play />} loading={busy} onClick={() => actRoom("ready")}>
              准备开局
            </Button>
            <Button size="sm" icon={<Bot />} loading={busy} onClick={() => actRoom("add_bots")}>
              补齐 AI 牌友
            </Button>
          </>
        ) : activeRoom.phase === "bidding" && isMyTurn ? (
          <>
            <Button size="sm" loading={busy} onClick={() => actRoom("bid", { bid: 0 })}>
              不叫
            </Button>
            <Button size="sm" disabled={(activeRoom.highBid || 0) >= 1} loading={busy} onClick={() => actRoom("bid", { bid: 1 })}>
              叫 1 分
            </Button>
            <Button size="sm" disabled={(activeRoom.highBid || 0) >= 2} loading={busy} onClick={() => actRoom("bid", { bid: 2 })}>
              叫 2 分
            </Button>
            <Button
              size="sm"
              variant="primary"
              icon={<Crown />}
              loading={busy}
              onClick={() => actRoom("bid", { bid: 3 })}
            >
              抢 3 分地主
            </Button>
          </>
        ) : activeRoom.phase === "playing" && isMyTurn ? (
          <>
            <Button size="sm" icon={<Lightbulb />} loading={busy} onClick={requestHint}>
              智能提示
            </Button>
            {selectedIds.size > 0 && (
              <Button size="sm" variant="ghost" icon={<X />} onClick={() => setSelectedIds(new Set())}>
                清空选牌 ({selectedIds.size})
              </Button>
            )}
            {canPass && (
              <Button size="sm" icon={<SkipForward />} loading={busy} onClick={() => actRoom("pass")}>
                不出
              </Button>
            )}
            <Button size="sm" variant="primary" icon={<Play />} loading={busy} onClick={playSelected}>
              出牌
            </Button>
          </>
        ) : (
          <span className="hh-small hh-muted">
            {activeRoom.phase === "finished"
              ? "本局已结算并写入战绩，点击右上角「再来一局」继续畅玩"
              : "等待其他玩家行动…"}
          </span>
        )}
      </div>
    </Panel>
  );
}
