import { useState } from "react";
import { Crown, Droplet, Flame, Gem, Leaf, RotateCcw, Star, Trophy } from "lucide-react";
import { errMsg } from "@/core/api";
import { clsx } from "@/core/format";
import { Badge, Button, Panel, toast } from "@/ui";
import { submitGameScore, type LeaderboardsMap } from "./types";
import s from "../EntertainmentSuite.module.css";

interface Props {
  onScoreSubmitted: (boards: LeaderboardsMap | null) => void;
}

const GEM_COUNT = 6;

const GEM_DEFS = [
  { id: 0, label: "暖金星", color: "var(--chart-1)", Icon: Star },
  { id: 1, label: "海蓝滴", color: "var(--chart-2)", Icon: Droplet },
  { id: 2, label: "翠绿叶", color: "var(--chart-3)", Icon: Leaf },
  { id: 3, label: "烈焰橙", color: "var(--chart-4)", Icon: Flame },
  { id: 4, label: "紫晶钻", color: "var(--chart-5)", Icon: Gem },
  { id: 5, label: "皇冠红", color: "var(--chart-6)", Icon: Crown },
];

function randomGem() {
  return Math.floor(Math.random() * GEM_COUNT);
}

function resolveCascades(gridInput: number[]): { grid: number[]; cleared: number } {
  const g = gridInput.slice();
  let totalCleared = 0;

  while (true) {
    const toClear = new Set<number>();
    for (let r = 0; r < 8; r++) {
      for (let c = 0; c < 6; c++) {
        const i = r * 8 + c;
        if (g[i] >= 0 && g[i] === g[i + 1] && g[i] === g[i + 2]) {
          toClear.add(i);
          toClear.add(i + 1);
          toClear.add(i + 2);
        }
      }
    }
    for (let c = 0; c < 8; c++) {
      for (let r = 0; r < 6; r++) {
        const i = r * 8 + c;
        if (g[i] >= 0 && g[i] === g[i + 8] && g[i] === g[i + 16]) {
          toClear.add(i);
          toClear.add(i + 8);
          toClear.add(i + 16);
        }
      }
    }
    if (toClear.size === 0) break;
    totalCleared += toClear.size;
    toClear.forEach((idx) => {
      g[idx] = -1;
    });
    for (let c = 0; c < 8; c++) {
      const col: number[] = [];
      for (let r = 7; r >= 0; r--) {
        if (g[r * 8 + c] >= 0) col.push(g[r * 8 + c]);
      }
      while (col.length < 8) col.push(randomGem());
      for (let r = 7; r >= 0; r--) {
        g[r * 8 + c] = col[7 - r];
      }
    }
  }

  return { grid: g, cleared: totalCleared };
}

function createCleanBoard(): number[] {
  const raw = Array.from({ length: 64 }, () => randomGem());
  return resolveCascades(raw).grid;
}

export function Match3Game({ onScoreSubmitted }: Props) {
  const [grid, setGrid] = useState<number[]>(() => createCleanBoard());
  const [selected, setSelected] = useState<number>(-1);
  const [score, setScore] = useState(0);
  const [lastGain, setLastGain] = useState(0);
  const [submitting, setSubmitting] = useState(false);

  const resetBoard = () => {
    setGrid(createCleanBoard());
    setSelected(-1);
    setScore(0);
    setLastGain(0);
  };

  const handleCellClick = (idx: number) => {
    if (selected < 0) {
      setSelected(idx);
      return;
    }
    if (selected === idx) {
      setSelected(-1);
      return;
    }
    const r1 = Math.floor(selected / 8);
    const c1 = selected % 8;
    const r2 = Math.floor(idx / 8);
    const c2 = idx % 8;

    if (Math.abs(r1 - r2) + Math.abs(c1 - c2) !== 1) {
      setSelected(idx);
      return;
    }

    const swapped = grid.slice();
    const tmp = swapped[selected];
    swapped[selected] = swapped[idx];
    swapped[idx] = tmp;

    const { grid: resolved, cleared } = resolveCascades(swapped);
    setSelected(-1);
    if (cleared > 0) {
      const gain = cleared * 20;
      setGrid(resolved);
      setScore((prev) => prev + gain);
      setLastGain(gain);
    } else {
      setLastGain(0);
    }
  };

  const handleSubmit = async () => {
    if (score <= 0) {
      toast.warning("请先消除宝石得分后再提交上榜");
      return;
    }
    setSubmitting(true);
    try {
      const boards = await submitGameScore("match3", score);
      onScoreSubmitted(boards);
      toast.success(`消消乐 ${score} 分已写入全员排行榜`);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Panel
      title="花花消消乐"
      subtitle="点击相邻两个宝石交换，三个及以上连线即可消除得分"
      icon={<Gem size={15} />}
      actions={
        <div className="hh-row hh-gap-2">
          <Badge tone="accent">当前得分 {score}</Badge>
          {lastGain > 0 && <Badge tone="success">+{lastGain}</Badge>}
          <Button size="sm" icon={<RotateCcw />} onClick={resetBoard}>
            重置棋盘
          </Button>
          <Button size="sm" variant="primary" icon={<Trophy />} loading={submitting} onClick={handleSubmit}>
            提交得分上榜
          </Button>
        </div>
      }
    >
      <div className={s.match3Wrap}>
        <div className={s.match3Grid} role="grid" aria-label="消消乐 8×8 棋盘">
          {grid.map((gemId, idx) => {
            const def = GEM_DEFS[gemId] || GEM_DEFS[0];
            const Icon = def.Icon;
            const isSel = selected === idx;
            return (
              <button
                key={idx}
                type="button"
                aria-label={`${def.label} 第${Math.floor(idx / 8) + 1}行第${(idx % 8) + 1}列`}
                aria-pressed={isSel}
                className={clsx(s.match3Cell, isSel && s.match3CellSelected)}
                style={{ color: def.color }}
                onClick={() => handleCellClick(idx)}
              >
                <Icon size={20} strokeWidth={2.2} />
              </button>
            );
          })}
        </div>
      </div>
    </Panel>
  );
}
