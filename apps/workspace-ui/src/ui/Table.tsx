import { useMemo, useState, type ReactNode } from "react";
import { ArrowDown, ArrowUp, ArrowUpDown } from "lucide-react";
import { clsx } from "@/core/format";

export interface Column<T> {
  key: string;
  title: ReactNode;
  /** 单元格渲染；缺省读取 row[key] */
  render?: (row: T, index: number) => ReactNode;
  width?: number | string;
  align?: "left" | "right" | "center";
  /** 数字列（右对齐 + 等宽数字） */
  numeric?: boolean;
  /** 可排序：提供取值函数 */
  sortValue?: (row: T) => number | string;
  className?: string;
}

export interface TableProps<T> {
  columns: Column<T>[];
  data: T[];
  rowKey?: (row: T, index: number) => string | number;
  onRowClick?: (row: T) => void;
  selectedKey?: string | number | null;
  empty?: ReactNode;
  compact?: boolean;
  flush?: boolean;
  maxHeight?: number | string;
  className?: string;
  loading?: boolean;
}

export function Table<T = any>({
  columns,
  data,
  rowKey,
  onRowClick,
  selectedKey,
  empty = "暂无数据",
  compact,
  flush,
  maxHeight,
  className,
  loading,
}: TableProps<T>) {
  const [sort, setSort] = useState<{ key: string; dir: "asc" | "desc" } | null>(null);
  const rows = useMemo(() => {
    if (!sort) return data;
    const col = columns.find((c) => c.key === sort.key);
    if (!col || !col.sortValue) return data;
    const sv = col.sortValue;
    return [...data].sort((a, b) => {
      const va = sv(a);
      const vb = sv(b);
      const r = typeof va === "number" && typeof vb === "number" ? va - vb : String(va).localeCompare(String(vb), "zh-CN");
      return sort.dir === "asc" ? r : -r;
    });
  }, [data, sort, columns]);

  return (
    <div className={clsx("hh-table-wrap", flush && "hh-table-wrap--flush", className)} style={{ maxHeight }}>
      <table className={clsx("hh-table", onRowClick && "hh-table--clickable", compact && "hh-table--compact")}>
        <thead>
          <tr>
            {columns.map((c) => {
              const sortable = Boolean(c.sortValue);
              const active = sort && sort.key === c.key;
              return (
                <th
                  key={c.key}
                  style={{ width: c.width, textAlign: c.numeric ? "right" : c.align }}
                  className={clsx(c.numeric && "hh-num", sortable && "hh-sortable", c.className)}
                  onClick={
                    sortable
                      ? () =>
                          setSort((s) =>
                            !s || s.key !== c.key ? { key: c.key, dir: "desc" } : s.dir === "desc" ? { key: c.key, dir: "asc" } : null
                          )
                      : undefined
                  }
                >
                  <span style={{ display: "inline-flex", alignItems: "center", gap: 4 }}>
                    {c.title}
                    {sortable &&
                      (active ? (
                        sort!.dir === "asc" ? (
                          <ArrowUp size={12} />
                        ) : (
                          <ArrowDown size={12} />
                        )
                      ) : (
                        <ArrowUpDown size={12} style={{ opacity: 0.4 }} />
                      ))}
                  </span>
                </th>
              );
            })}
          </tr>
        </thead>
        <tbody>
          {loading ? (
            <tr>
              <td colSpan={columns.length} className="hh-table__empty">
                <span className="hh-spinner" />
              </td>
            </tr>
          ) : rows.length === 0 ? (
            <tr>
              <td colSpan={columns.length} className="hh-table__empty">
                {empty}
              </td>
            </tr>
          ) : (
            rows.map((row, i) => {
              const k = rowKey ? rowKey(row, i) : (row as any).id ?? i;
              return (
                <tr
                  key={k}
                  className={clsx(selectedKey !== undefined && selectedKey !== null && k === selectedKey && "hh-row--selected")}
                  onClick={onRowClick ? () => onRowClick(row) : undefined}
                >
                  {columns.map((c) => (
                    <td key={c.key} style={{ textAlign: c.numeric ? "right" : c.align }} className={clsx(c.numeric && "hh-num", c.className)}>
                      {c.render ? c.render(row, i) : ((row as any)[c.key] ?? "—")}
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
