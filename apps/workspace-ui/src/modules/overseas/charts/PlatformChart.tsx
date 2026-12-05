import { Radar } from "lucide-react";
import { EmptyState, Panel, Tag } from "@/ui";
import { fmtNum, platformColor, type PlatformStat } from "../lib";
import { useChartTooltip } from "./ChartTooltip";
import { ChartLegend, DualAxisBars, type DualBar } from "./DualAxisBars";
import s from "../overseas.module.css";

interface Props {
  data: PlatformStat[];
  active: string;
  onToggle: (platform: string) => void;
  onClear: () => void;
}

/** 图 1：海外平台分布（上榜规模柱状 + 平台均热折线双轴） */
export function PlatformChart({ data, active, onToggle, onClear }: Props) {
  const list = (data || []).slice(0, 12);
  const { bind, node } = useChartTooltip(data);

  const bars: DualBar[] = list.map((d) => {
    const count = Number(d.count) || 0;
    const color = platformColor(d.platform);
    return {
      key: d.platform,
      label: d.platform || "未知平台",
      count,
      heat: Number(d.avgHeat) || 0,
      color,
      valueLabel: String(count),
      selected: Boolean(active) && active === d.platform,
      dimmed: Boolean(active) && active !== d.platform,
      onClick: () => onToggle(d.platform),
      tip: {
        title: d.platform || "未知平台",
        color,
        rows: [
          ["上榜剧集", `${count} 部（${fmtNum(d.sharePct, 1)}%）`],
          ["平均热度", fmtNum(d.avgHeat, 1)],
          ["平均排名", "#" + fmtNum(d.avgRank, 1)],
          ["平均集数", fmtNum(d.avgEpisodes, 1) + " 集"],
          ["平均单集时长", fmtNum(d.avgEpisodeSec, 0) + " 秒"],
          ["平均整剧时长", fmtNum(d.avgTotalMin, 1) + " 分钟"],
          ["头牌主题", d.topTheme || "—"],
        ],
        foot: active === d.platform ? "点击取消平台筛选" : "点击筛选该平台上榜剧",
      },
    };
  });

  return (
    <Panel
      className={s.chartCard}
      icon={<Radar />}
      title="平台分布"
      subtitle={`上榜规模 + 平台均热双轴对比${(data || []).length > 12 ? "（Top 12）" : ""}`}
      actions={
        active ? (
          <Tag active onRemove={onClear}>
            {active}
          </Tag>
        ) : (
          <span className={s.hint}>点击柱条筛选平台</span>
        )
      }
    >
      {!list.length ? (
        <EmptyState compact icon={<Radar />} title="暂无平台分布数据" description="当前筛选条件下没有命中的剧集" />
      ) : (
        <>
          <DualAxisBars bars={bars} bind={bind} ariaLabel="海外平台分布对比图" />
          <ChartLegend
            items={[
              { label: "上榜剧数（左轴，按平台着色）", color: "var(--chart-1)" },
              { label: "平均热度（右轴）", line: true },
            ]}
          />
        </>
      )}
      {node}
    </Panel>
  );
}
