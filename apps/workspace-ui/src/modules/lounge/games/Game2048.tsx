import { useCallback, useEffect, useState, type CSSProperties } from "react";
import { ArrowDown, ArrowLeft, ArrowRight, ArrowUp, Grid2x2, RotateCcw, Trophy } from "lucide-react";
import { errMsg } from "@/core/api";
import { Alert, Badge, Button, Panel, toast } from "@/ui";
import { isEditableTarget, submitGameScore, type LeaderboardsMap } from "./types";
import s from "../EntertainmentSuite.module.css";

interface Props {
  activeWindow: boolean;
  onScoreSubmitted: (boards: LeaderboardsMap | null) => void;
}

type Dir = "up" | "down" | "left" | "right";

function spawnTile(board: number[]): number[] {
  const next = board.slice();
  const empties: number[] = [];
  next.forEach((v, i) => {
    if (v === 0) empties.push(i);
  });
  if (empties.length === 0) return next;
  const pick = empties[Math.floor(Math.random() * empties.length)];
  next[pick] = Math.random() < 0.9 ? 2 : 4;
  return next;
}

function createInitialBoard(): number[] {
  return spawnTile(spawnTile(Array(16).fill(0)));
}

function slideRow(row: number[]): { out: number[]; gained: number } {
  const nonZero = row.filter((x) => x > 0);
  const out: number[] = [];
  let gained = 0;
  for (let i = 0; i < nonZero.length; i++) {
    if (i + 1 < nonZero.length && nonZero[i] === nonZero[i + 1]) {
      const merged = nonZero[i] * 2;
      out.push(merged);
      gained += merged;
      i++;
    } else {
      out.push(nonZero[i]);
    }
  }
  while (out.length < 4) out.push(0);
  return { out, gained };
}

function checkGameOver(board: number[]): boolean {
  if (board.includes(0)) return false;
  for (let r = 0; r < 4; r++) {
    for (let c = 0; c < 4; c++) {
      const v = board[r * 4 + c];
      if (c < 3 && v === board[r * 4 + c + 1]) return false;
      if (r < 3 && v === board[(r + 1) * 4 + c]) return false;
    }
  }
  return true;
}

function tileStyle(v: number): CSSProperties {
  if (v === 0) return { background: "var(--surface)", color: "transparent" };
  if (v <= 4) return { background: "var(--surface-3)", color: "var(--text)" };
  if (v <= 16) return { background: "color-mix(in srgb, var(--chart-3) 26%, var(--surface))", color: "var(--text)" };
  if (v <= 64) return { background: "color-mix(in srgb, var(--chart-1) 36%, var(--surface))", color: "var(--text)" };
  if (v <= 256) return { background: "color-mix(in srgb, var(--chart-4) 48%, var(--surface))", color: "var(--text)" };
  if (v <= 1024) return { background: "color-mix(in srgb, var(--chart-5) 55%, var(--surface))", color: "var(--text)" };
  return { background: "var(--accent)", color: "var(--on-accent)" };
}

export function Game2048({ activeWindow, onScoreSubmitted }: Props) {
  const [board, setBoard] = useState<number[]>(() => createInitialBoard());
  const [score, setScore] = useState(0);
  const [submitting, setSubmitting] = useState(false);

  const maxTile = Math.max(2, ...board);
  const over = checkGameOver(board);

  const move = useCallback((dir: Dir) => {
    setBoard((prev) => {
      const b = prev.slice();
      let moved = false;
      let totalGain = 0;
      const getIdx = (r: number, c: number) => r * 4 + c;

      for (let i = 0; i < 4; i++) {
        const line: number[] = [];
        for (let j = 0; j < 4; j++) {
          if (dir === "left") line.push(b[getIdx(i, j)]);
          else if (dir === "right") line.push(b[getIdx(i, 3 - j)]);
          else if (dir === "up") line.push(b[getIdx(j, i)]);
          else line.push(b[getIdx(3 - j, i)]);
        }
        const { out, gained } = slideRow(line);
        totalGain += gained;
        for (let j = 0; j < 4; j++) {
          const idx =
            dir === "left"
              ? getIdx(i, j)
              : dir === "right"
              ? getIdx(i, 3 - j)
              : dir === "up"
              ? getIdx(j, i)
              : getIdx(3 - j, i);
          if (b[idx] !== out[j]) moved = true;
          b[idx] = out[j];
        }
      }
      if (!moved) return prev;
      if (totalGain > 0) setScore((sc) => sc + totalGain);
      return spawnTile(b);
    });
  }, []);

  // 方向键 / WASD 仅在当前窗口激活时响应
  useEffect(() => {
    if (!activeWindow) return;
    const onKeyDown = (ev: KeyboardEvent) => {
      if (isEditableTarget(ev.target)) return;
      const k = ev.key.toLowerCase();
      if (k === "arrowup" || k === "w") {
        ev.preventDefault();
        move("up");
      } else if (k === "arrowdown" || k === "s") {
        ev.preventDefault();
        move("down");
      } else if (k === "arrowleft" || k === "a") {
        ev.preventDefault();
        move("left");
      } else if (k === "arrowright" || k === "d") {
        ev.preventDefault();
        move("right");
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [activeWindow, move]);

  const reset = () => {
    setBoard(createInitialBoard());
    setScore(0);
  };

  const handleSubmit = async () => {
    if (score <= 0) {
      toast.warning("请先合成方块得分后再提交上榜");
      return;
    }
    setSubmitting(true);
    try {
      const boards = await submitGameScore("huahua_2048", score, maxTile);
      onScoreSubmitted(boards);
      toast.success(`2048 分数 ${score}（最大方块 ${maxTile}）已写入排行榜`);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Panel
      title="花花 2048 方块合成"
      subtitle="支持键盘方向键 / WASD 或下方按钮操控合并相同数字"
      icon={<Grid2x2 size={15} />}
      actions={
        <div className="hh-row hh-gap-2">
          <Badge tone="accent">得分 {score}</Badge>
          <Badge tone="info">最大 {maxTile}</Badge>
          <Button size="sm" icon={<RotateCcw />} onClick={reset}>
            重新开局
          </Button>
          <Button size="sm" variant="primary" icon={<Trophy />} loading={submitting} onClick={handleSubmit}>
            上传分数上榜
          </Button>
        </div>
      }
    >
      <div className={s.g2048Wrap}>
        {over && (
          <Alert tone="warning" title="已无可合并的相邻方块" style={{ width: "100%", maxWidth: 360 }}>
            可以点击右上角「上传分数上榜」保留本次成绩，或重新开局。
          </Alert>
        )}

        <div className={s.g2048Board} role="grid" aria-label="2048 棋盘">
          {board.map((v, i) => (
            <div key={i} className={s.g2048Cell} style={tileStyle(v)}>
              {v || ""}
            </div>
          ))}
        </div>

        <div className={s.dpad}>
          <span />
          <Button size="sm" icon={<ArrowUp />} onClick={() => move("up")} aria-label="上滑" />
          <span />
          <Button size="sm" icon={<ArrowLeft />} onClick={() => move("left")} aria-label="左滑" />
          <Button size="sm" icon={<ArrowDown />} onClick={() => move("down")} aria-label="下滑" />
          <Button size="sm" icon={<ArrowRight />} onClick={() => move("right")} aria-label="右滑" />
        </div>
      </div>
    </Panel>
  );
}
