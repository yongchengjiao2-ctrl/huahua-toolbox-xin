import { Flame, Grid3x3 } from "lucide-react";
import { clsx } from "@/core/format";
import { EmptyState, Panel } from "@/ui";
import { fmtNum, numVal, platformColor, truncateLabel, type Matrix, type MatrixCell } from "../lib";
import { useChartTooltip } from "./ChartTooltip";
import s from "../overseas.module.css";

interface Props {
  matrix?: Matrix;
  activePlatform: string;
  activeTheme: string;
  onToggleCell: (platform: string, theme: string) => void;
}

const LEVEL_CLASS = [s.hmLv0, s.hmLv1, s.hmLv2, s.hmLv3, s.hmLv4, s.hmLv5] as const;

/** 图 4：平台 × 主题 交叉热力矩阵 */
export function HeatmapChart({ matrix, activePlatform, activeTheme, onToggleCell }: Props) {
  const platforms = matrix?.platforms || [];
  const themes = matrix?.themes || [];
  const cells = matrix?.cells || [];
  const { bind, node } = useChartTooltip(matrix);

  const cellMap = new Map<string, MatrixCell>();
  let maxCount = 1;
  for (const c of cells) {
    const cnt = numVal(c.count, 0);
    if (cnt > maxCount) maxCount = cnt;
    cellMap.set(`${c.platform}\u0001${c.theme}`, c);
  }

  return (
    <Panel
      className={s.chartCard}
      icon={<Grid3x3 />}
      title="平台 × 主题热力矩阵"
      subtitle="色块深浅映射上榜部数与热度，点击双向交叉下钻"
      actions={
        <span className={s.heatmapScale} title="热力密度图例：低到高">
          <span>低</span>
          {[1, 2, 3, 4, 5].map((lv) => (
            <i key={lv} className={clsx(s.hmScaleBox, LEVEL_CLASS[lv])} />
          ))}
          <span>高</span>
        </span>
      }
    >
      {!platforms.length || !themes.length ? (
        <EmptyState compact icon={<Grid3x3 />} title="暂无交叉热力数据" description="当前筛选条件下没有命中的平台与主题组合" />
      ) : (
        <div className={s.heatmapWrap}>
          <table className={s.heatmapTable} role="grid" aria-label="平台与主题交叉热力矩阵">
            <thead>
              <tr>
                <th className={s.hmCorner}>主题 \ 平台</th>
                {platforms.map((pl) => (
                  <th key={pl} title={pl}>
                    {truncateLabel(pl, 10)}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {themes.map((th) => (
                <tr key={th}>
                  <td className={s.hmRowLabel} title={th}>
                    {truncateLabel(th, 14)}
                  </td>
                  {platforms.map((pl) => {
                    const cell = cellMap.get(`${pl}\u0001${th}`);
                    const cnt = cell ? numVal(cell.count, 0) : 0;
                    if (!cell || cnt <= 0) {
                      return (
                        <td key={pl} className={clsx(s.hmCell, s.hmLv0)}>
                          ·
                        </td>
                      );
                    }
                    let lv = Math.max(1, Math.min(5, Math.ceil((cnt / maxCount) * 5)));
                    if (maxCount === 1) {
                      const h = numVal(cell.avgHeat, 0);
                      lv = h >= 94 ? 4 : h >= 88 ? 3 : 2;
                    }
                    const selected = activePlatform === pl && activeTheme === th;
                    const tip = bind({
                      title: `${pl} × ${th}`,
                      color: platformColor(pl),
                      rows: [
                        ["上榜剧集", `${cnt} 部`],
                        ["平均热度", fmtNum(cell.avgHeat, 1)],
                        ["平均集数", fmtNum(cell.avgEpisodes, 1) + " 集"],
                        ["平均单集时长", fmtNum(cell.avgEpisodeSec, 1) + " 秒"],
                      ],
                      foot: selected ? "点击解除「平台 + 主题」交叉下钻" : "点击下钻筛选该「平台 + 主题」剧目",
                    });
                    return (
                      <td
                        key={pl}
                        className={clsx(s.hmCell, LEVEL_CLASS[lv], s.hmHasData, selected && s.hmSelected)}
                        onClick={() => onToggleCell(pl, th)}
                        {...tip}
                      >
                        <div className={s.hmCellInner}>
                          <span className={s.hmCount}>{cnt}</span>
                          <span className={s.hmHeat}>
                            <Flame />
                            {Math.round(numVal(cell.avgHeat, 0))}
                          </span>
                        </div>
                      </td>
                    );
                  })}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {node}
    </Panel>
  );
}
