import type { CSSProperties, ReactNode } from "react";
import { Clock, Compass, Flame, Layers, Lightbulb, Radar } from "lucide-react";
import { Badge, Card, Skeleton } from "@/ui";
import type { Insight } from "../lib";
import s from "../overseas.module.css";

interface Props {
  insights: Insight[];
  initialized: boolean;
  loading: boolean;
}

interface CatMeta {
  icon: ReactNode;
  label: string;
  color: string;
}

const CAT_META: Record<string, CatMeta> = {
  platform: { icon: <Radar />, label: "平台格局", color: "var(--chart-2)" },
  episodes: { icon: <Layers />, label: "黄金集数", color: "var(--chart-3)" },
  duration: { icon: <Clock />, label: "时长节奏", color: "var(--chart-4)" },
  theme: { icon: <Flame />, label: "题材选品", color: "var(--chart-5)" },
};

const DEFAULT_META: CatMeta = {
  icon: <Lightbulb />,
  label: "立项策略",
  color: "var(--accent)",
};

export function InsightsDeck({ insights, initialized, loading }: Props) {
  return (
    <section className={s.insightsSection} aria-label="自动选品与立项策略洞察">
      <div className={s.sectionHead}>
        <h2 className={s.sectionHeading}>
          <Compass />
          自动选品与立项策略洞察
        </h2>
        <span className={s.hint}>基于当前筛选维度实时演算</span>
      </div>

      {!initialized && loading ? (
        <div className={s.insightsGrid}>
          {[0, 1, 2, 3].map((i) => (
            <Card key={i} className={s.insightCard}>
              <Skeleton width="42%" height={13} />
              <Skeleton width="78%" height={16} />
              <Skeleton width="100%" height={36} />
            </Card>
          ))}
        </div>
      ) : insights.length === 0 ? (
        <Card variant="inset">
          <div className="hh-row hh-muted hh-small" style={{ justifyContent: "center", padding: "6px 0" }}>
            <Lightbulb size={15} />
            当前筛选条件下暂无足够样本生成自动立项洞察，可放宽筛选条件或录入更多上榜剧数据。
          </div>
        </Card>
      ) : (
        <div className={s.insightsGrid}>
          {insights.map((ins, idx) => {
            const key = String(ins.category || "").toLowerCase();
            const meta = CAT_META[key] || DEFAULT_META;
            return (
              <Card key={`${key}_${idx}`} className={s.insightCard} style={{ "--ins-color": meta.color } as CSSProperties}>
                <div className={s.insightTop}>
                  <span className={s.insightCat}>
                    {meta.icon}
                    {meta.label}
                  </span>
                  {ins.metricBadge && (
                    <Badge tone="accent" className="hh-num">
                      {ins.metricBadge}
                    </Badge>
                  )}
                </div>
                <div className={s.insightTitle}>{ins.title || "数据洞察"}</div>
                <div className={s.insightDetail}>{ins.detail || ""}</div>
              </Card>
            );
          })}
        </div>
      )}
    </section>
  );
}
