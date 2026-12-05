import type { CSSProperties } from "react";
import { ArrowDown, ArrowUp, ArrowUpDown, Flame, Medal, Pencil, Plus, Table2, Trash2, Upload } from "lucide-react";
import { clsx } from "@/core/format";
import { Badge, Button, EmptyState, LoadingBlock, Panel } from "@/ui";
import {
  fmtHoursMin,
  fmtNum,
  fmtSecReadable,
  fmtViewsEst,
  normalizeSubThemes,
  numVal,
  platformColor,
  SORT_LABELS,
  type DramaItem,
  type SortField,
  type SortState,
} from "../lib";
import s from "../overseas.module.css";

interface Props {
  items: DramaItem[];
  total: number;
  loading: boolean;
  initialized: boolean;
  hasActiveFilters: boolean;
  sort: SortState;
  onSort: (field: SortField) => void;
  onFilterPlatform: (platform: string) => void;
  onFilterTheme: (theme: string) => void;
  onEdit: (item: DramaItem) => void;
  onDelete: (item: DramaItem) => void;
  onAdd: () => void;
  onImport: () => void;
  onClearFilters: () => void;
}

export function RankingTable({
  items,
  total,
  loading,
  initialized,
  hasActiveFilters,
  sort,
  onSort,
  onFilterPlatform,
  onFilterTheme,
  onEdit,
  onDelete,
  onAdd,
  onImport,
  onClearFilters,
}: Props) {
  function SortTh({ field, label, align }: { field: SortField; label: string; align?: "left" | "right" }) {
    const active = sort.by === field;
    return (
      <th
        className={clsx("hh-sortable", align === "right" && "hh-num", active && s.sortActive)}
        title={`点击按${label}排序`}
        onClick={() => onSort(field)}
      >
        <span className={s.sortThInner}>
          {label}
          {active ? sort.dir === "asc" ? <ArrowUp size={12} /> : <ArrowDown size={12} /> : <ArrowUpDown size={12} style={{ opacity: 0.45 }} />}
        </span>
      </th>
    );
  }

  return (
    <Panel
      flush
      icon={<Table2 />}
      title="上榜剧集明细表"
      subtitle={<Badge tone="accent" className="hh-num">共 {total} 部</Badge>}
      actions={
        <span className={s.hint}>
          排序：{SORT_LABELS[sort.by] || sort.by}（{sort.dir === "asc" ? "升序" : "降序"}）· 点击列头切换
        </span>
      }
    >
      {!initialized && loading ? (
        <div style={{ padding: 16 }}>
          <LoadingBlock rows={6} label="正在加载上榜剧集明细" />
        </div>
      ) : items.length === 0 ? (
        <EmptyState
          cat
          title={hasActiveFilters ? "没有匹配当前筛选条件的上榜剧目" : "榜单数据为空"}
          description={
            hasActiveFilters
              ? "可尝试清空部分筛选条件，或直接录入新的海外上榜剧"
              : "录入剧目、批量导入 CSV / JSON，或从右上角重置默认精选样本"
          }
          action={
            <div className="hh-row-wrap" style={{ justifyContent: "center" }}>
              {hasActiveFilters ? (
                <Button variant="primary" onClick={onClearFilters}>
                  清空全部筛选
                </Button>
              ) : (
                <Button variant="primary" icon={<Plus />} onClick={onAdd}>
                  录入首部上榜剧
                </Button>
              )}
              <Button icon={<Upload />} onClick={onImport}>
                批量导入
              </Button>
            </div>
          }
        />
      ) : (
        <div className={clsx("hh-table-wrap hh-table-wrap--flush", loading && s.tableRefreshing)}>
          <table className="hh-table">
            <thead>
              <tr>
                <SortTh field="rank" label="排名" />
                <th>剧名 / 英文原名</th>
                <th>海外平台</th>
                <th>爆款主题</th>
                <th>地区 / 语种</th>
                <SortTh field="heatScore" label="热度指数" />
                <SortTh field="episodes" label="集数 / 卡点" />
                <SortTh field="avgEpisodeSec" label="单集时长" />
                <SortTh field="totalDurationMin" label="整剧总时长" />
                <SortTh field="rankDate" label="榜单日期" />
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              {items.map((item) => {
                const rank = numVal(item.rank, 0);
                const rankCls = rank === 1 ? s.rank1 : rank === 2 ? s.rank2 : rank === 3 ? s.rank3 : "";
                const platColor = platformColor(item.platform);
                const heat = numVal(item.heatScore, 0);
                const heatPct = Math.max(4, Math.min(100, heat));
                const eps = numVal(item.episodes, 0);
                const paywall = numVal(item.paywallEpisode, 0);
                const epSec = numVal(item.avgEpisodeSec, 0);
                const totalMin = numVal(item.totalDurationMin, (eps * epSec) / 60);
                const subTags = normalizeSubThemes(item.subThemes).slice(0, 3);
                const viewsStr = fmtViewsEst(item.viewsEst);

                return (
                  <tr key={item.id}>
                    <td>
                      <span className={clsx(s.rankBadge, rankCls)}>
                        {rank >= 1 && rank <= 3 && <Medal />}
                        {rank > 0 ? `#${rank}` : "—"}
                      </span>
                    </td>

                    <td className={s.titleCell}>
                      <div className={s.dramaTitle} title={item.notes || item.title}>
                        {item.title || "未命名剧目"}
                      </div>
                      {item.originalTitle && (
                        <div className={s.dramaOrig} title={item.originalTitle}>
                          {item.originalTitle}
                        </div>
                      )}
                      {subTags.length > 0 && (
                        <div className={s.subTags}>
                          {subTags.map((t) => (
                            <span key={t} className={s.miniTag}>
                              {t}
                            </span>
                          ))}
                        </div>
                      )}
                    </td>

                    <td>
                      <button
                        type="button"
                        className={s.platformBtn}
                        style={{ "--plat-color": platColor } as CSSProperties}
                        title="点击按该平台筛选"
                        onClick={() => onFilterPlatform(item.platform)}
                      >
                        <i className={s.dot} style={{ background: platColor }} />
                        <span>{item.platform || "—"}</span>
                      </button>
                    </td>

                    <td>
                      <button
                        type="button"
                        className={s.themeBtn}
                        title="点击按该主题筛选"
                        onClick={() => onFilterTheme(item.theme)}
                      >
                        {item.theme || "—"}
                      </button>
                    </td>

                    <td>
                      <div>{item.region || "—"}</div>
                      <div className={s.subMeta}>{item.language || "—"}</div>
                    </td>

                    <td className={s.heatCell}>
                      <div className={s.heatVal}>
                        <Flame />
                        {fmtNum(heat, 1)}
                      </div>
                      <div className={s.heatBar}>
                        <div className={s.heatBarFill} style={{ width: `${heatPct.toFixed(1)}%` }} />
                      </div>
                      {viewsStr && <div className={clsx(s.subMeta, "hh-num")}>播放 {viewsStr}</div>}
                    </td>

                    <td>
                      <div className="hh-num hh-strong">{eps} 集</div>
                      {paywall > 0 ? (
                        <span className={s.paywallChip}>第 {paywall} 集付费</span>
                      ) : (
                        <div className={s.subMeta}>未标注卡点</div>
                      )}
                    </td>

                    <td>
                      <div className="hh-num hh-strong">{Math.round(epSec)}s</div>
                      <div className={s.subMeta}>{fmtSecReadable(epSec)}</div>
                    </td>

                    <td>
                      <div className="hh-num hh-strong">{fmtNum(totalMin, 1)} 分</div>
                      <div className={s.subMeta}>{fmtHoursMin(totalMin)}</div>
                    </td>

                    <td>
                      <div className="hh-num">{item.rankDate || "—"}</div>
                      {item.releaseDate && item.releaseDate !== item.rankDate && (
                        <div className={clsx(s.subMeta, "hh-num")}>上线 {item.releaseDate}</div>
                      )}
                    </td>

                    <td>
                      <div className={s.rowActions}>
                        <Button size="sm" variant="ghost" icon={<Pencil />} onClick={() => onEdit(item)}>
                          编辑
                        </Button>
                        <Button size="sm" variant="danger-ghost" icon={<Trash2 />} onClick={() => onDelete(item)}>
                          删除
                        </Button>
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
    </Panel>
  );
}
