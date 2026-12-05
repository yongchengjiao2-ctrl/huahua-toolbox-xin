import { RefreshCw, Trophy } from "lucide-react";
import { clsx } from "@/core/format";
import { Badge, EmptyState, ErrorState, IconButton, LoadingBlock, Panel, Select } from "@/ui";
import { LEADERBOARD_OPTIONS, type LeaderboardGameKey, type LeaderboardsMap } from "./types";
import s from "../EntertainmentSuite.module.css";

interface Props {
  leaderboards: LeaderboardsMap;
  selectedGame: LeaderboardGameKey;
  onSelectGame: (g: LeaderboardGameKey) => void;
  loading: boolean;
  error: Error | null;
  onRefresh: () => void;
}

export function LeaderboardPanel({ leaderboards, selectedGame, onSelectGame, loading, error, onRefresh }: Props) {
  const entries = (leaderboards[selectedGame] || []).slice(0, 10);

  return (
    <Panel
      title="全员荣誉积分榜"
      icon={<Trophy size={15} />}
      actions={
        <IconButton label="刷新排行榜" size="sm" onClick={onRefresh} disabled={loading}>
          <RefreshCw size={14} />
        </IconButton>
      }
    >
      <div className="hh-col hh-gap-3">
        <Select
          size="sm"
          value={selectedGame}
          options={LEADERBOARD_OPTIONS}
          onChange={(e) => onSelectGame(e.target.value as LeaderboardGameKey)}
          aria-label="选择排行榜游戏"
        />

        {loading && entries.length === 0 ? (
          <LoadingBlock rows={4} label="加载排行榜" />
        ) : error ? (
          <ErrorState error={error} onRetry={onRefresh} />
        ) : entries.length === 0 ? (
          <EmptyState compact title="暂无战绩" description="完成一局游戏后即可登榜" icon={<Trophy />} />
        ) : (
          <div className={s.lbList}>
            {entries.map((it, idx) => {
              const rankClass = idx === 0 ? s.lbRank1 : idx === 1 ? s.lbRank2 : idx === 2 ? s.lbRank3 : "";
              const name = it.displayName || it.playerName || it.userId || "匿名玩家";
              return (
                <div key={it.id || `${name}-${idx}`} className={s.lbRow}>
                  <div className="hh-row hh-gap-2" style={{ minWidth: 0 }}>
                    <span className={clsx(s.lbRank, rankClass)}>{idx + 1}</span>
                    <span className="hh-ellipsis">{name}</span>
                  </div>
                  <div className="hh-row hh-gap-1">
                    {selectedGame === "huahua_2048" && it.maxTileOrLv && it.maxTileOrLv > 1 && (
                      <Badge tone="neutral">{it.maxTileOrLv}</Badge>
                    )}
                    <span className={s.lbScore}>{it.score} 分</span>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </div>
    </Panel>
  );
}
