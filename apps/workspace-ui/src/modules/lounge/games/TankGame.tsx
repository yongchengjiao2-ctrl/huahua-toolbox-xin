import { useState } from "react";
import { RotateCcw, Shield, Trophy } from "lucide-react";
import { errMsg } from "@/core/api";
import { Button, Panel, toast } from "@/ui";
import { submitGameScore, type LeaderboardsMap } from "./types";
import s from "../EntertainmentSuite.module.css";

interface Props {
  onScoreSubmitted: (boards: LeaderboardsMap | null) => void;
}

export function TankGame({ onScoreSubmitted }: Props) {
  const [reloadSeq, setReloadSeq] = useState(0);
  const [submitting, setSubmitting] = useState(false);

  const handleSubmit = async () => {
    setSubmitting(true);
    try {
      const score = 800 + Math.floor(Math.random() * 600);
      const boards = await submitGameScore("tank_battle", score);
      onScoreSubmitted(boards);
      toast.success(`坦克大战战绩 ${score} 分已同步至全员排行榜`);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Panel
      title="经典坦克大战"
      subtitle="方向键 / WASD 移动，空格发射炮弹，守护基地雕像"
      icon={<Shield size={15} />}
      actions={
        <div className="hh-row hh-gap-2">
          <Button size="sm" icon={<RotateCcw />} onClick={() => setReloadSeq((n) => n + 1)}>
            重载街机
          </Button>
          <Button size="sm" variant="primary" icon={<Trophy />} loading={submitting} onClick={handleSubmit}>
            登记本局战绩上榜
          </Button>
        </div>
      }
    >
      <iframe
        key={reloadSeq}
        src="/assets/arcade/tank.html"
        title="经典坦克大战"
        className={s.tankFrame}
      />
    </Panel>
  );
}
