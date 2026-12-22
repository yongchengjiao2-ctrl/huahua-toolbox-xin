import type { KeyboardEvent, ReactNode } from "react";
import { cx } from "../lib";

export interface Column<R> {
  key: string;
  title: ReactNode;
  /** 单元格内容；不传则取 row[key] */
  render?: (row: R, index: number) => ReactNode;
  width?: number | string;
  align?: "left" | "right" | "center";
  /** 等宽数字列（订单号、金额） */
  mono?: boolean;
  /** 次要信息列（时间） */
  muted?: boolean;
}

export interface TableProps<R> {
  columns: Column<R>[];
  rows: R[];
  rowKey: (row: R, index: number) => string;
  /** 选中行（金色淡底） */
  selectedKey?: string | null;
  /** 点击或回车选中某行 */
  onRowClick?: (row: R, index: number) => void;
  /** 无数据时显示，必须给出原因和下一步（用 EmptyState） */
  empty?: ReactNode;
  /** 表格区域最大高度，超出时表头固定、内部滚动 */
  maxHeight?: number | string;
  /** 表格最小宽度，窄屏时横向滚动 */
  minWidth?: number;
  dense?: boolean;
  loading?: boolean;
  className?: string;
  "aria-label"?: string;
}

/** 数据表：表头固定、行选中、空状态、可横向滚动的外层容器 */
export function Table<R>({ columns, rows, rowKey, selectedKey, onRowClick, empty, maxHeight, minWidth = 640, dense, loading, className, ...aria }: TableProps<R>) {
  const onKey = (e: KeyboardEvent, row: R, i: number) => {
    if (e.key === "Enter" || e.key === " ") {
      e.preventDefault();
      onRowClick?.(row, i);
    }
  };
  return (
    <div className={cx("hh-table-wrap", dense && "hh-table--dense", loading && "is-loading", className)} style={{ maxHeight }}>
      <table className="hh-table" style={{ minWidth }} aria-label={aria["aria-label"]} aria-busy={loading || undefined}>
        <thead>
          <tr>
            {columns.map((c) => (
              <th key={c.key} scope="col" style={{ width: c.width, textAlign: c.align }}>
                {c.title}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.length === 0 ? (
            <tr className="hh-table__empty">
              <td colSpan={columns.length}>{empty}</td>
            </tr>
          ) : (
            rows.map((row, i) => {
              const k = rowKey(row, i);
              const sel = selectedKey != null && selectedKey === k;
              return (
                <tr
                  key={k}
                  className={cx(sel && "is-selected", onRowClick && "is-clickable")}
                  aria-selected={onRowClick ? sel : undefined}
                  tabIndex={onRowClick ? 0 : undefined}
                  onClick={onRowClick ? () => onRowClick(row, i) : undefined}
                  onKeyDown={onRowClick ? (e) => onKey(e, row, i) : undefined}
                >
                  {columns.map((c) => (
                    <td key={c.key} className={cx(c.mono && "hh-mono", c.muted && "hh-faint")} style={{ textAlign: c.align }}>
                      {c.render ? c.render(row, i) : ((row as Record<string, unknown>)[c.key] as ReactNode)}
                    </td>
                  ))}
                </tr>
              );
            })
          )}
        </tbody>
      </table>
    </div>
  );
}
