import { useEffect, useState } from "react";
import { Flame } from "lucide-react";
import { clsx } from "@/core/format";
import { EmptyState, Panel, Tag } from "@/ui";
import { describeDonutArc, fmtNum, numVal, themeColor, truncateLabel, type ThemeStat } from "../lib";
import { useChartTooltip } from "./ChartTooltip";
import s from "../overseas.module.css";

interface Props {
  data: ThemeStat[];
  active: string;
  onToggle: (theme: string) => void;
  onClear: () => void;
}

interface Slice {
  theme: string;
  count: number;
  sharePct: number;
  avgHeat: number;
  avgEpisodes: number;
  avgEpisodeSec: number;
  topPlatform: string;
  color: string;
  clickable: boolean;
}

/** 图 2：爆款主题占比（环形图）+ 赛道热度条形榜 */
export function ThemeChart({ data, active, onToggle, onClear }: Props) {
  const list = data || [];
  const total = list.reduce((acc, it) => acc + numVal(it.count, 0), 0);
  const { bind, node } = useChartTooltip(data);
  const [hover, setHover] = useState<number | null>(null);

  useEffect(() => {
    setHover(null);
  }, [data]);

  const toSlice = (item: ThemeStat, idx: number): Slice => ({
    theme: item.theme,
    count: numVal(item.count, 0),
    sharePct: numVal(item.sharePct, total > 0 ? (numVal(item.count, 0) / total) * 100 : 0),
    avgHeat: numVal(item.avgHeat, 0),
    avgEpisodes: numVal(item.avgEpisodes, 0),
    avgEpisodeSec: numVal(item.avgEpisodeSec, 0),
    topPlatform: item.topPlatform || "—",
    color: themeColor(idx),
    clickable: true,
  });

  const slices: Slice[] = [];
  if (list.length <= 9) list.forEach((it, i) => slices.push(toSlice(it, i)));
  else {
    for (let i = 0; i < 8; i++) slices.push(toSlice(list[i], i));
    const rest = list.slice(8);
    const restCount = rest.reduce((acc, x) => acc + numVal(x.count, 0), 0);
    const restHeat = restCount > 0 ? rest.reduce((acc, x) => acc + numVal(x.avgHeat, 0) * numVal(x.count, 0), 0) / restCount : 0;
    slices.push({
      theme: `其他主题（${rest.length} 类）`,
      count: restCount,
      sharePct: total > 0 ? (restCount / total) * 100 : 0,
      avgHeat: restHeat,
      avgEpisodes: 0,
      avgEpisodeSec: 0,
      topPlatform: "—",
      color: "var(--text-3)",
      clickable: false,
    });
  }

  const activeObj = active ? list.find((x) => x.theme === active) : undefined;
  const hovered = hover !== null ? slices[hover] : undefined;
  const centerTop = hovered ? fmtNum(hovered.sharePct, 1) + "%" : activeObj ? fmtNum(activeObj.sharePct, 1) + "%" : String(total);
  const centerSub = hovered ? truncateLabel(hovered.theme, 10) : activeObj ? truncateLabel(activeObj.theme, 10) : `${list.length} 类题材`;

  const cx = 100;
  const cy = 100;
  const rOuter = 84;
  const rInner = 56;
  let start = -Math.PI / 2;

  return (
    <Panel
      className={s.chartCard}
      icon={<Flame />}
      title="主题占比与热度榜"
      subtitle="环形占比 + 赛道热度条形榜"
      actions={
        active ? (
          <Tag active onRemove={onClear}>
            {truncateLabel(active, 12)}
          </Tag>
        ) : (
          <span className={s.hint}>点击扇区或条目筛选主题</span>
        )
      }
    >
      {!list.length || total <= 0 ? (
        <EmptyState compact icon={<Flame />} title="暂无主题占比数据" description="当前筛选条件下没有命中的剧集" />
      ) : (
        <div className={s.themeSplit}>
          <div className={s.donutWrap}>
            <svg viewBox="0 0 200 200" className={s.donut} role="img" aria-label="爆款主题占比环形图" onMouseLeave={() => setHover(null)}>
              {slices.map((sl, idx) => {
                const tip = bind({
                  title: sl.theme,
                  color: sl.color,
                  rows: [
                    ["上榜数量", `${sl.count} 部（${fmtNum(sl.sharePct, 1)}%）`],
                    ["平均热度", fmtNum(sl.avgHeat, 1)],
                    ...(sl.clickable
                      ? ([
                          ["平均集数", fmtNum(sl.avgEpisodes, 1) + " 集"],
                          ["单集均长", fmtNum(sl.avgEpisodeSec, 0) + " 秒"],
                          ["主力平台", sl.topPlatform],
                        ] as Array<[string, string]>)
                      : []),
                  ],
                  foot: sl.clickable ? (active === sl.theme ? "点击取消该主题筛选" : "点击筛选该主题剧集") : "请在右侧列表选择具体细分主题",
                });
                const handlers = {
                  ...tip,
                  onMouseEnter: (e: React.MouseEvent) => {
                    tip.onMouseEnter(e);
                    setHover(idx);
                  },
                };
                const cls = clsx(s.slice, sl.clickable && s.clickable, active && sl.clickable && active !== sl.theme && s.sliceDimmed);
                const onClick = sl.clickable ? () => onToggle(sl.theme) : undefined;
                const fraction = sl.count / total;
                if (fraction <= 0) return null;
                if (slices.length === 1 || fraction >= 0.999) {
                  return (
                    <circle
                      key={idx}
                      cx={cx}
                      cy={cy}
                      r={(rOuter + rInner) / 2}
                      className={cls}
                      style={{ fill: "none", stroke: sl.color, strokeWidth: rOuter - rInner }}
                      onClick={onClick}
                      {...handlers}
                    />
                  );
                }
                const end = start + fraction * Math.PI * 2;
                const d = describeDonutArc(cx, cy, rOuter, rInner, start, end);
                start = end;
                return <path key={idx} d={d} className={cls} style={{ fill: sl.color }} onClick={onClick} {...handlers} />;
              })}
              <text x={100} y={98} textAnchor="middle" className={s.donutTop}>
                {centerTop}
              </text>
              <text x={100} y={118} textAnchor="middle" className={s.donutSub}>
                {centerSub}
              </text>
            </svg>
          </div>
          <div className={s.themeList}>
            {list.map((item, idx) => {
              const color = themeColor(idx);
              const isActive = Boolean(active) && active === item.theme;
              const heatPct = Math.max(8, Math.min(100, numVal(item.avgHeat, 0)));
              return (
                <div
                  key={item.theme}
                  className={clsx(s.themeRow, isActive && s.themeRowActive)}
                  onClick={() => onToggle(item.theme)}
                  {...bind({
                    title: item.theme,
                    color,
                    rows: [
                      ["上榜数量", `${numVal(item.count, 0)} 部（${fmtNum(item.sharePct, 1)}%）`],
                      ["平均热度", fmtNum(item.avgHeat, 1)],
                      ["平均集数", fmtNum(item.avgEpisodes, 1) + " 集"],
                      ["平均单集时长", fmtNum(item.avgEpisodeSec, 0) + " 秒"],
                      ["整剧均长", fmtNum(item.avgTotalMin, 1) + " 分钟"],
                      ["主力平台", item.topPlatform || "—"],
                    ],
                    foot: isActive ? "点击取消该主题筛选" : "点击筛选该主题剧集",
                  })}
                >
                  <div className={s.themeName}>
                    <i className={s.dot} style={{ background: color }} />
                    <span className="hh-ellipsis">{item.theme}</span>
                  </div>
                  <div className={s.track}>
                    <div className={s.trackFill} style={{ width: `${heatPct.toFixed(1)}%`, background: color }} />
                  </div>
                  <div className={s.themeCount}>{numVal(item.count, 0)} 部</div>
                </div>
              );
            })}
          </div>
        </div>
      )}
      {node}
    </Panel>
  );
}
