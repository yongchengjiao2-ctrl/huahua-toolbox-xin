import { useCallback, useEffect, useRef, useState } from "react";
import {
  ArrowDown,
  ArrowDownToLine,
  ArrowLeft,
  ArrowRight,
  Blocks,
  Pause,
  Play,
  RotateCw,
} from "lucide-react";
import { Badge, Button, Panel, toast } from "@/ui";
import { isEditableTarget, submitGameScore, type LeaderboardsMap } from "./types";
import s from "../EntertainmentSuite.module.css";

interface Props {
  activeWindow: boolean;
  onScoreSubmitted: (boards: LeaderboardsMap | null) => void;
}

interface Piece {
  colorVar: string;
  fallback: string;
  m: number[][];
  x: number;
  y: number;
}

const TETRIS_SHAPES: Array<{ colorVar: string; fallback: string; m: number[][] }> = [
  { colorVar: "--chart-7", fallback: "#2ec4c8", m: [[1, 1, 1, 1]] },
  { colorVar: "--chart-1", fallback: "#f4b04a", m: [[1, 1], [1, 1]] },
  { colorVar: "--chart-5", fallback: "#a48bea", m: [[0, 1, 0], [1, 1, 1]] },
  { colorVar: "--chart-3", fallback: "#3ec98a", m: [[0, 1, 1], [1, 1, 0]] },
  { colorVar: "--chart-6", fallback: "#ef6b7d", m: [[1, 1, 0], [0, 1, 1]] },
  { colorVar: "--chart-2", fallback: "#6e9fda", m: [[1, 0, 0], [1, 1, 1]] },
  { colorVar: "--chart-4", fallback: "#ff7a59", m: [[0, 0, 1], [1, 1, 1]] },
];

const COLS = 10;
const ROWS = 20;
const CELL = 22;

function emptyBoard(): string[][] {
  return Array.from({ length: ROWS }, () => Array(COLS).fill(""));
}

function spawnPiece(): Piece {
  const pick = TETRIS_SHAPES[Math.floor(Math.random() * TETRIS_SHAPES.length)];
  return {
    colorVar: pick.colorVar,
    fallback: pick.fallback,
    m: pick.m.map((r) => r.slice()),
    x: 3,
    y: 0,
  };
}

function collides(board: string[][], piece: Piece, dx: number, dy: number, mat: number[][] = piece.m): boolean {
  for (let r = 0; r < mat.length; r++) {
    for (let c = 0; c < mat[r].length; c++) {
      if (!mat[r][c]) continue;
      const nx = piece.x + c + dx;
      const ny = piece.y + r + dy;
      if (nx < 0 || nx >= COLS || ny >= ROWS) return true;
      if (ny >= 0 && board[ny][nx]) return true;
    }
  }
  return false;
}

export function TetrisGame({ activeWindow, onScoreSubmitted }: Props) {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const stateRef = useRef<{
    board: string[][];
    piece: Piece | null;
    score: number;
    lines: number;
    running: boolean;
  }>({
    board: emptyBoard(),
    piece: null,
    score: 0,
    lines: 0,
    running: false,
  });

  const [score, setScore] = useState(0);
  const [lines, setLines] = useState(0);
  const [running, setRunning] = useState(false);
  const [paused, setPaused] = useState(false);
  const [gameOver, setGameOver] = useState(false);

  const onScoreRef = useRef(onScoreSubmitted);
  onScoreRef.current = onScoreSubmitted;

  const resolveColor = useCallback((cv: HTMLCanvasElement, varName: string, fallback: string) => {
    const val = getComputedStyle(cv).getPropertyValue(varName).trim();
    return val || fallback;
  }, []);

  const draw = useCallback(() => {
    const cv = canvasRef.current;
    if (!cv) return;
    const ctx = cv.getContext("2d");
    if (!ctx) return;
    const st = stateRef.current;

    const bg = resolveColor(cv, "--bg", "#100f14");
    const gridStroke = resolveColor(cv, "--border", "rgba(255,232,194,0.1)");

    ctx.fillStyle = bg;
    ctx.fillRect(0, 0, cv.width, cv.height);

    for (let r = 0; r < ROWS; r++) {
      for (let c = 0; c < COLS; c++) {
        ctx.strokeStyle = gridStroke;
        ctx.strokeRect(10 + c * CELL, r * CELL, CELL, CELL);
        if (st.board[r]?.[c]) {
          ctx.fillStyle = st.board[r][c];
          ctx.fillRect(11 + c * CELL, 1 + r * CELL, CELL - 2, CELL - 2);
        }
      }
    }

    if (st.piece) {
      const col = resolveColor(cv, st.piece.colorVar, st.piece.fallback);
      ctx.fillStyle = col;
      for (let r = 0; r < st.piece.m.length; r++) {
        for (let c = 0; c < st.piece.m[r].length; c++) {
          if (st.piece.m[r][c]) {
            ctx.fillRect(11 + (st.piece.x + c) * CELL, 1 + (st.piece.y + r) * CELL, CELL - 2, CELL - 2);
          }
        }
      }
    }
  }, [resolveColor]);

  useEffect(() => {
    draw();
  }, [draw]);

  const finishGame = useCallback((finalScore: number) => {
    stateRef.current.running = false;
    setRunning(false);
    setPaused(false);
    setGameOver(true);
    if (finalScore > 0) {
      submitGameScore("tetris", finalScore)
        .then((boards) => {
          onScoreRef.current(boards);
          toast.success(`俄罗斯方块结束，得分 ${finalScore} 已自动上榜`);
        })
        .catch(() => {
          toast.info(`俄罗斯方块结束，本局得分 ${finalScore}`);
        });
    } else {
      toast.info("俄罗斯方块本局结束");
    }
  }, []);

  const stepMove = useCallback(
    (dx: number, dy: number) => {
      const st = stateRef.current;
      if (!st.running || !st.piece) return;

      if (!collides(st.board, st.piece, dx, dy)) {
        st.piece.x += dx;
        st.piece.y += dy;
        draw();
        return;
      }

      if (dy > 0) {
        const cv = canvasRef.current;
        const fill = cv ? resolveColor(cv, st.piece.colorVar, st.piece.fallback) : st.piece.fallback;
        for (let r = 0; r < st.piece.m.length; r++) {
          for (let c = 0; c < st.piece.m[r].length; c++) {
            if (st.piece.m[r][c] && st.piece.y + r >= 0) {
              st.board[st.piece.y + r][st.piece.x + c] = fill;
            }
          }
        }

        let cleared = 0;
        for (let r = ROWS - 1; r >= 0; r--) {
          if (st.board[r].every(Boolean)) {
            st.board.splice(r, 1);
            st.board.unshift(Array(COLS).fill(""));
            cleared++;
            r++;
          }
        }

        if (cleared > 0) {
          st.lines += cleared;
          st.score += cleared * cleared * 100;
        } else {
          st.score += 10;
        }

        st.piece = spawnPiece();
        setScore(st.score);
        setLines(st.lines);

        if (collides(st.board, st.piece, 0, 0)) {
          draw();
          finishGame(st.score);
          return;
        }
        draw();
      }
    },
    [draw, finishGame, resolveColor]
  );

  const rotatePiece = useCallback(() => {
    const st = stateRef.current;
    if (!st.running || !st.piece) return;
    const m = st.piece.m;
    const rot = m[0].map((_, i) => m.map((row) => row[i]).reverse());
    if (!collides(st.board, st.piece, 0, 0, rot)) {
      st.piece.m = rot;
      draw();
    }
  }, [draw]);

  const hardDrop = useCallback(() => {
    const st = stateRef.current;
    if (!st.running || !st.piece) return;
    while (!collides(st.board, st.piece, 0, 1)) {
      st.piece.y += 1;
    }
    stepMove(0, 1);
  }, [stepMove]);

  const startGame = useCallback(() => {
    stateRef.current = {
      board: emptyBoard(),
      piece: spawnPiece(),
      score: 0,
      lines: 0,
      running: true,
    };
    setScore(0);
    setLines(0);
    setGameOver(false);
    setPaused(false);
    setRunning(true);
    draw();
  }, [draw]);

  // 游戏循环：仅在窗口激活且未暂停时运行，离开或切窗立即清理
  useEffect(() => {
    if (!running || paused || !activeWindow) return;
    const timer = window.setInterval(() => stepMove(0, 1), 420);
    return () => window.clearInterval(timer);
  }, [running, paused, activeWindow, stepMove]);

  // 键盘事件：仅在 useIsActiveWindow() 为 true 且游戏运行中注册
  useEffect(() => {
    if (!activeWindow || !running || paused) return;
    const onKeyDown = (ev: KeyboardEvent) => {
      if (isEditableTarget(ev.target)) return;
      const k = ev.key.toLowerCase();
      if (k === "arrowleft" || k === "a") {
        ev.preventDefault();
        stepMove(-1, 0);
      } else if (k === "arrowright" || k === "d") {
        ev.preventDefault();
        stepMove(1, 0);
      } else if (k === "arrowdown" || k === "s") {
        ev.preventDefault();
        stepMove(0, 1);
      } else if (k === "arrowup" || k === "w") {
        ev.preventDefault();
        rotatePiece();
      } else if (k === " ") {
        ev.preventDefault();
        hardDrop();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [activeWindow, running, paused, stepMove, rotatePiece, hardDrop]);

  return (
    <Panel
      title="经典俄罗斯方块"
      subtitle="方向键 / WASD 移动与旋转，空格快速下落"
      icon={<Blocks size={15} />}
      actions={
        <div className="hh-row hh-gap-2">
          <Badge tone="accent">得分 {score}</Badge>
          <Badge tone="info">消行 {lines}</Badge>
          {running && (
            <Button size="sm" icon={paused ? <Play /> : <Pause />} onClick={() => setPaused((p) => !p)}>
              {paused ? "继续" : "暂停"}
            </Button>
          )}
          <Button size="sm" variant="primary" icon={<Play />} onClick={startGame}>
            {running ? "重新开始" : "开始游戏"}
          </Button>
        </div>
      }
    >
      <div className={s.tetrisBody}>
        <div className={s.canvasShell}>
          <canvas ref={canvasRef} width={240} height={440} />
          {(paused || (running && !activeWindow) || gameOver) && (
            <div className={s.canvasPauseMask}>
              <div>
                {gameOver ? `本局结束 · ${score} 分` : !activeWindow ? "窗口在后台，已自动暂停" : "已暂停"}
              </div>
              {gameOver ? (
                <Button size="sm" variant="primary" icon={<Play />} onClick={startGame}>
                  再来一局
                </Button>
              ) : paused ? (
                <Button size="sm" variant="primary" icon={<Play />} onClick={() => setPaused(false)}>
                  继续游戏
                </Button>
              ) : null}
            </div>
          )}
        </div>

        <div className={s.tetrisSide}>
          <div className="hh-small hh-muted">触控 / 快捷按键</div>
          <div className={s.dpad}>
            <span />
            <Button size="sm" icon={<RotateCw />} onClick={rotatePiece} disabled={!running || paused} aria-label="旋转" />
            <span />
            <Button size="sm" icon={<ArrowLeft />} onClick={() => stepMove(-1, 0)} disabled={!running || paused} aria-label="左移" />
            <Button size="sm" icon={<ArrowDown />} onClick={() => stepMove(0, 1)} disabled={!running || paused} aria-label="下移" />
            <Button size="sm" icon={<ArrowRight />} onClick={() => stepMove(1, 0)} disabled={!running || paused} aria-label="右移" />
          </div>
          <Button size="sm" icon={<ArrowDownToLine />} onClick={hardDrop} disabled={!running || paused}>
            快速落地 (Space)
          </Button>
          <div className="hh-xs hh-subtle">
            方向键或 WASD 仅在当前窗口置前激活时生效，切换窗口自动暂停不掉血。
          </div>
        </div>
      </div>
    </Panel>
  );
}
