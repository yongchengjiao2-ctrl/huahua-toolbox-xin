import { BarChart3 } from "lucide-react";
import { EmptyState, Panel, Segmented } from "@/ui";
import { fmtNum, numVal, type Analytics, type Bucket, type BucketTab, type Filters } from "../lib";
import { useChartTooltip } from "./ChartTooltip";
import { ChartLegend, DualAxisBars, type DualBar } from "./DualAxisBars";
import s from "../overseas.module.css";

interface Props {
  analytics: Analytics | null;
  tab: BucketTab;
  onTabChange: (tab: BucketTab) => void;
  filters: Filters;
  onToggleBucket: (kind: "episodes" | "duration", min: string, max: string) => void;
}

const TAB_ITEMS: Array<{ value: BucketTab; label: string }> = [
  { value: "episodes", label: "集数区间" },
  { value: "duration", label: "单集时长" },
  { value: "totalDuration", label: "整剧总时长" },
];

/** 图 3：集数 / 单集时长 / 整剧总时长分段直方图 + 平均热度折线 */
export function BucketChart({ analytics, tab, onTabChange, filters, onToggleBucket }: Props) {
  let buckets: Bucket[] = [];
  let subtitle = "";
  let clickableKind: "episodes" | "duration" | null = null;
  let barColor = "var(--chart-2)";

  if (tab === "duration") {
    buckets = analytics?.durationBuckets || [];
    subtitle = "单集平均时长分段分布（点击柱条可下钻）";
    clickableKind = "duration";
    barColor = "var(--chart-3)";
  } else if (tab === "totalDuration") {
    buckets = analytics?.totalDurationBuckets || [];
    subtitle = "整剧累计总时长分段与热度对比";
    clickableKind = null;
    barColor = "var(--chart-5)";
  } else {
    buckets = analytics?.episodeBuckets || [];
    subtitle = "总集数区间分布 + 平均热度折线（点击柱条可下钻）";
    clickableKind = "episodes";
    barColor = "var(--chart-2)";
  }

  const { bind, node } = useChartTooltip(`${tab}:${buckets.length}:${buckets.map((b) => b.count).join(",")}`);

  const hasEpFilter = filters.minEpisodes !== "" || filters.maxEpisodes !== "";
  const hasDurFilter = filters.minEpSec !== "" || filters.maxEpSec !== "";

  const bars: DualBar[] = buckets.map((b, idx) => {
    const count = numVal(b.count, 0);
    const heat = numVal(b.avgHeat, 0);
    const sharePct = numVal(b.sharePct, 0);
    const bucketMin = numVal(b.min, 0);
    const bucketMax = numVal(b.max, 0);
    const filterMin = bucketMin > 0 ? String(bucketMin) : "";
    const filterMax = bucketMax > 0 && bucketMax < 9999 ? String(bucketMax) : "";

    let selected = false;
    let dimmed = false;
    if (clickableKind === "episodes") {
      selected = hasEpFilter && filters.minEpisodes === filterMin && filters.maxEpisodes === filterMax;
      dimmed = hasEpFilter && !selected;
    } else if (clickableKind === "duration") {
      selected = hasDurFilter && filters.minEpSec === filterMin && filters.maxEpSec === filterMax;
      dimmed = hasDurFilter && !selected;
    }

    const rows: Array<[string, string]> = [
      ["命中剧集", `${count} 部（${fmtNum(sharePct, 1)}%）`],
      ["平均热度", count > 0 ? fmtNum(heat, 1) : "暂无"],
    ];
    if (tab === "episodes" && b.avgPaywall !== undefined) {
      rows.push(["平均付费卡点", count > 0 ? `第 ${fmtNum(b.avgPaywall, 1)} 集` : "暂无"]);
    }

    return {
      key: `${tab}_${idx}_${b.label}`,
      label: b.label,
      count,
      heat,
      color: barColor,
      valueLabel: count > 0 ? `${count} (${fmtNum(sharePct, 0)}%)` : "0",
      selected,
      dimmed,
      onClick: clickableKind ? () => onToggleBucket(clickableKind, filterMin, filterMax) : undefined,
      tip: {
        title: `区间：${b.label}`,
        color: barColor,
        rows,
        foot: clickableKind ? (selected ? "点击取消该区间筛选" : "点击按此区间下钻筛选") : "整剧总时长结构参考",
      },
    };
  });

  return (
    <Panel
      className={s.chartCard}
      icon={<BarChart3 />}
      title="集数与时长结构"
      subtitle={subtitle}
      actions={<Segmented items={TAB_ITEMS} value={tab} onChange={onTabChange} />}
    >
      {!buckets.length ? (
        <EmptyState compact icon={<BarChart3 />} title="暂无分段统计数据" description="当前筛选条件下没有命中的剧集" />
      ) : (
        <>
          <DualAxisBars
            bars={bars}
            bind={bind}
            height={268}
            barMin={20}
            barMax={54}
            barRatio={0.48}
            rotateAfter={8}
            ariaLabel="集数与时长结构直方图"
          />
          <ChartLegend
            items={[
              { label: "区间剧集数（左轴）", color: barColor },
              { label: "区间平均热度（右轴）", line: true },
            ]}
          />
        </>
      )}
      {node}
    </Panel>
  );
}
