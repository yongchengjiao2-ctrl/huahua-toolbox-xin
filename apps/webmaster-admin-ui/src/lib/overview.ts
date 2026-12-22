/* 总览数据：全部来自现有接口，按天在前端汇总，不编造任何数字。
 *  - 实收、退款、积分消耗、AI 调用、退回、成本、毛利：/webmaster/business-report?groupBy=day（整段 + 每天一次读完）+ 上一段
 *  - 收入构成（会员 / 积分充值）与新开会员：/webmaster/recharge/finance?kind=orders 的已到账订单，按入账日归类
 *  - 付费会员、到期未续：/webmaster/users/board
 * 缺口（需接口）见报告：按天汇总接口、付费会员历史人数。
 */
import { api } from "@/api/endpoints";
import type { BoardUser, BusinessReport, CatalogProduct, FinanceRow } from "@/api/types";
import { addDays, bjDate, daysBetween } from "@/lib/format";
import { isPaid } from "@/store/app";

export interface Range {
  from: string;
  to: string;
}

export interface DayPoint {
  day: string;
  receivedFen: number;
  refundFen: number;
  memberFen: number;
  pointsFen: number;
  otherFen: number;
  grossFen: number;
  chargedMicros: number;
  newMembers: number;
}

export interface OverviewData {
  range: Range;
  prev: Range;
  total: BusinessReport;
  prevTotal: BusinessReport;
  days: DayPoint[];
  paidMembers: number;
  newMembers: number;
  prevNewMembers: number;
  expiredInRange: number;
  /** 订单分页超过上限时为 true：收入构成只覆盖最近的订单 */
  ordersTruncated: boolean;
}

export const MAX_DAYS = 31;
const MAX_ORDER_PAGES = 20;

export function rangeOf(preset: string, custom?: Range): Range {
  const today = bjDate();
  if (preset === "today") return { from: today, to: today };
  if (preset === "30d") return { from: addDays(today, -29), to: today };
  if (preset === "custom" && custom) return custom;
  return { from: addDays(today, -6), to: today };
}

function previous(r: Range): Range {
  const n = daysBetween(r.from, r.to).length;
  return { from: addDays(r.from, -n), to: addDays(r.from, -1) };
}

type Kind = "member" | "points" | "other";
function classify(row: FinanceRow, byName: Map<string, CatalogProduct>): Kind {
  // FinanceRow.ProductKind（UI-05 增量）最可靠；旧数据再看入账流水类型和商品名
  if (row.ProductKind === "membership") return "member";
  if (row.ProductKind === "points_pack") return "points";
  const t = row.Ledger?.type;
  if (t === "grant_sub") return "member";
  if (t === "topup") return "points";
  const p = byName.get(row.Product);
  if (p?.kind === "membership") return "member";
  if (p?.kind === "points_pack") return "points";
  return "other";
}

/** 读取已到账订单，直到早于 since（按 At 倒序分页） */
async function creditedOrders(since: string) {
  const rows: FinanceRow[] = [];
  let truncated = false;
  for (let page = 1; page <= MAX_ORDER_PAGES; page++) {
    const r = await api.finance({ kind: "orders", page });
    rows.push(...r.Rows);
    const last = r.Rows[r.Rows.length - 1];
    if (r.Rows.length < r.PageSize || !last || bjDate(last.At) < since) return { rows, truncated };
    if (page === MAX_ORDER_PAGES) truncated = true;
  }
  return { rows, truncated };
}

export async function loadOverview(range: Range, users: BoardUser[]): Promise<OverviewData> {
  const prev = previous(range);
  const days = daysBetween(range.from, range.to).slice(-MAX_DAYS);
  // groupBy=day（UI-05 增量）：整段合计与每天一次读完，不再每天单独请求
  const [total, prevTotal, orders, catalog] = await Promise.all([
    // 超过 366 天后端拒绝 groupBy：退回整段合计（趋势线显示为 0，页面已提示只画最近 31 天）
    api.businessReport({ ...range, groupBy: "day" }).catch(() => api.businessReport(range)),
    api.businessReport(prev),
    creditedOrders(prev.from),
    api.catalog().catch(() => null),
  ]);
  const byDay = new Map((total.Days || []).map((d) => [d.Day, d]));
  const zero = { ReceivedFen: 0, RefundFen: 0, GrossFen: 0, Charged: 0 };
  const perDay = days.map((d) => {
    const x = byDay.get(d);
    return x ? { ReceivedFen: x.ReceivedFen, RefundFen: x.RefundFen, GrossFen: x.GrossFen ?? 0, Charged: x.Charged } : zero;
  });
  const byName = new Map((catalog?.products || []).map((p) => [p.name, p]));

  const points: DayPoint[] = days.map((day, i) => ({
    day,
    receivedFen: perDay[i].ReceivedFen,
    refundFen: perDay[i].RefundFen,
    grossFen: perDay[i].GrossFen,
    chargedMicros: perDay[i].Charged,
    memberFen: 0,
    pointsFen: 0,
    otherFen: 0,
    newMembers: 0,
  }));
  const index = new Map(points.map((p) => [p.day, p]));
  let newMembers = 0;
  let prevNewMembers = 0;
  for (const o of orders.rows) {
    if (o.Status !== "credited" || o.Issue) continue;
    const day = bjDate(o.At);
    const kind = classify(o, byName);
    if (kind === "member") {
      if (day >= range.from && day <= range.to) newMembers++;
      else if (day >= prev.from && day <= prev.to) prevNewMembers++;
    }
    const p = index.get(day);
    if (!p) continue;
    if (kind === "member") {
      p.memberFen += o.AmountFen;
      p.newMembers++;
    } else if (kind === "points") p.pointsFen += o.AmountFen;
    else p.otherFen += o.AmountFen;
  }

  const members = users.filter((u) => u.role !== "admin");
  return {
    range,
    prev,
    total,
    prevTotal,
    days: points,
    paidMembers: members.filter((u) => isPaid(u.tier)).length,
    newMembers,
    prevNewMembers,
    expiredInRange: members.filter((u) => u.tier === "expired" && u.renewAt && bjDate(u.renewAt) >= range.from && bjDate(u.renewAt) <= range.to).length,
    ordersTruncated: orders.truncated,
  };
}
