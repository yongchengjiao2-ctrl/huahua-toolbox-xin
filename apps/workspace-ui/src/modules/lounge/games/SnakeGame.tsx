import { useCallback, useEffect, useRef, useState } from "react";
import { ArrowDown, ArrowLeft, ArrowRight, ArrowUp, Pause, Play, Waypoints } from "lucide-react";
import { Badge, Button, Panel, toast } from "@/ui";
import { isEditableTarget, submitGameScore, type LeaderboardsMap } from "./types";
import s from "../EntertainmentSuite.module.css";

interface Props {
  activeWindow: boolean;
  onScoreSubmitted: (boards: LeaderboardsMap | null) => void;
}

const GRID_W = 20;
const GRID_H = 16;
const CELL = 16;

type Point = [number, number];

function spawnFood(cells: Point[]): Point {
  for (let tries = 0; tries < 60; tries++) {
    const x = Math.floor(Math.random() * GRID_W);
    const y = Math.floor(Math.random() * GRID_H);
    if (!cells.some((c) => c[0] === x && c[1] === y)) return [x, y];
  }
  return [0, 0];
}

export function SnakeGame({ activeWindow, onScoreSubmitted }: Props) {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const stateRef = useRef<{
    cells: Point[];
    dir: Point;
    nextDir: Point;
    food: Point;
    score: number;
    running: boolean;
  }>({
    cells: [
      [8, 10],
      [7, 10],
      [6, 10],
    ],
    dir: [1, 0],
    nextDir: [1, 0],
    food: [14, 10],
    score: 0,
    running: false,
  });

  const [score, setScore] = useState(0);
  const [running, setRunning] = useState(false);
  const [paused, setPaused] = useState(false);
  const [gameOver, setGameOver] = useState(false);

  const onScoreRef = useRef(onScoreSubmitted);
  onScoreRef.current = onScoreSubmitted;

  const draw = useCallback(() => {
    const cv = canvasRef.current;
    if (!cv) return;
    const ctx = cv.getContext("2d");
    if (!ctx) return;

    const styles = getComputedStyle(cv);
    const bg = styles.getPropertyValue("--bg").trim() || "#100f14";
    const gridColor = styles.getPropertyValue("--border").trim() || "rgba(255,232,194,0.08)";
    const foodColor = styles.getPropertyValue("--danger").trim() || "#ff6b7d";
    const headColor = styles.getPropertyValue("--accent").trim() || "#f4b04a";
    const bodyColor = styles.getPropertyValue("--success").trim() || "#3ec98a";

    ctx.fillStyle = bg;
    ctx.fillRect(0, 0, cv.width, cv.height);

    ctx.strokeStyle = gridColor;
    ctx.lineWidth = 0.5;
    for (let x = 0; x <= GRID_W; x++) {
      ctx.beginPath();
      ctx.moveTo(x * CELL, 0);
      ctx.lineTo(x * CELL, cv.height);
      ctx.stroke();
    }
    for (let y = 0; y <= GRID_H; y++) {
      ctx.beginPath();
      ctx.moveTo(0, y * CELL);
      ctx.lineTo(cv.width, y * CELL);
      ctx.stroke();
    }

    const st = stateRef.current;
    ctx.fillStyle = foodColor;
    ctx.fillRect(st.food[0] * CELL + 2, st.food[1] * CELL + 2, CELL - 4, CELL - 4);

    st.cells.forEach((c, idx) => {
      ctx.fillStyle = idx === 0 ? headColor : bodyColor;
      ctx.fillRect(c[0] * CELL + 1, c[1] * CELL + 1, CELL - 2, CELL - 2);
    });
  }, []);

  useEffect(() => {
    draw();
  }, [draw]);

  const steer = useCallback((dx: number, dy: number) => {
    const [cx, cy] = stateRef.current.dir;
    if (cx + dx === 0 && cy + dy === 0) return;
    stateRef.current.nextDir = [dx, dy];
  }, []);

  const step = useCallback(() => {
    const st = stateRef.current;
    if (!st.running) return;
    st.dir = st.nextDir;
    const head: Point = [st.cells[0][0] + st.dir[0], st.cells[0][1] + st.dir[1]];
    if (
      head[0] < 0 ||
      head[0] >= GRID_W ||
      head[1] < 0 ||
      head[1] >= GRID_H ||
      st.cells.some((c) => c[0] === head[0] && c[1] === head[1])
    ) {
      st.running = false;
      setRunning(false);
      setPaused(false);
      setGameOver(true);
      draw();
      if (st.score > 0) {
        submitGameScore("huahua_snake", st.score, Math.floor(st.score / 50) + 1)
          .then((boards) => {
            onScoreRef.current(boards);
            toast.success(`贪吃蛇本局结束，得分 ${st.score} 已写入排行榜`);
          })
          .catch(() => {
            toast.info(`贪吃蛇本局结束，得分 ${st.score}`);
          });
      } else {
        toast.info("贪吃蛇本局结束");
      }
      return;
    }

    st.cells.unshift(head);
    if (head[0] === st.food[0] && head[1] === st.food[1]) {
      st.score += 10;
      st.food = spawnFood(st.cells);
      setScore(st.score);
    } else {
      st.cells.pop();
    }
    draw();
  }, [draw]);

  const startGame = useCallback(() => {
    const initCells: Point[] = [
      [8, 10],
      [7, 10],
      [6, 10],
    ];
    stateRef.current = {
      cells: initCells,
      dir: [1, 0],
      nextDir: [1, 0],
      food: [14, 10],
      score: 0,
      running: true,
    };
    setScore(0);
    setGameOver(false);
    setPaused(false);
    setRunning(true);
    draw();
  }, [draw]);

  // 游戏循环：离开标签页、卸载或窗口非激活时自动停止
  useEffect(() => {
    if (!running || paused || !activeWindow) return;
    const timer = window.setInterval(step, 125);
    return () => window.clearInterval(timer);
  }, [running, paused, activeWindow, step]);

  // 键盘操控：仅激活窗口生效
  useEffect(() => {
    if (!activeWindow || !running || paused) return;
    const onKeyDown = (ev: KeyboardEvent) => {
      if (isEditableTarget(ev.target)) return;
      const k = ev.key.toLowerCase();
      if (k === "arrowup" || k === "w") {
        ev.preventDefault();
        steer(0, -1);
      } else if (k === "arrowdown" || k === "s") {
        ev.preventDefault();
        steer(0, 1);
      } else if (k === "arrowleft" || k === "a") {
        ev.preventDefault();
        steer(-1, 0);
      } else if (k === "arrowright" || k === "d") {
        ev.preventDefault();
        steer(1, 0);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [activeWindow, running, paused, steer]);

  return (
    <Panel
      title="花花贪吃蛇街机"
      subtitle="方向键 / WASD 控制前进方向，吃掉红点增长积分"
      icon={<Waypoints size={15} />}
      actions={
        <div className="hh-row hh-gap-2">
          <Badge tone="accent">街机分数 {score}</Badge>
          {running && (
            <Button size="sm" icon={paused ? <Play /> : <Pause />} onClick={() => setPaused((p) => !p)}>
              {paused ? "继续" : "暂停"}
            </Button>
          )}
          <Button size="sm" variant="primary" icon={<Play />} onClick={startGame}>
            {running ? "重新开局" : "开始贪吃蛇"}
          </Button>
        </div>
      }
    >
      <div className={s.canvasCenter}>
        <div className={s.canvasShell}>
          <canvas ref={canvasRef} width={GRID_W * CELL} height={GRID_H * CELL} />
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

        <div className={s.dpad}>
          <span />
          <Button size="sm" icon={<ArrowUp />} onClick={() => steer(0, -1)} disabled={!running || paused} aria-label="向上" />
          <span />
          <Button size="sm" icon={<ArrowLeft />} onClick={() => steer(-1, 0)} disabled={!running || paused} aria-label="向左" />
          <Button size="sm" icon={<ArrowDown />} onClick={() => steer(0, 1)} disabled={!running || paused} aria-label="向下" />
          <Button size="sm" icon={<ArrowRight />} onClick={() => steer(1, 0)} disabled={!running || paused} aria-label="向右" />
        </div>
      </div>
    </Panel>
  );
}
