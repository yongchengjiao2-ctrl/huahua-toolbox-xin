/* 财务页共用：状态文案、金额解析、CSV 导出。全部数据来自接口，这里只做展示换算。 */
import type { Tone } from "@hh/ui";
import type { CutBillingRow, FinanceRow } from "@/api/types";
import { channelName, fmtTime, points } from "@/lib/format";

/** finance 行的状态（订单状态，或流水类型） */
export const ROW_STATUS: Record<string, { label: string; tone: Tone }> = {
  credited: { label: "已到账", tone: "success" },
  pending_review: { label: "待核实", tone: "warning" },
  pending: { label: "待付款", tone: "neutral" },
  created: { label: "待付款", tone: "neutral" },
  rejected: { label: "已驳回", tone: "danger" },
  cancelled: { label: "已取消", tone: "neutral" },
  closed: { label: "已关闭", tone: "neutral" },
  create_failed: { label: "下单失败", tone: "danger" },
  cash_refund: { label: "已退款", tone: "danger" },
  order_reversal: { label: "已扣回", tone: "danger" },
  points_refund: { label: "退分", tone: "info" },
  promotion: { label: "活动赠分", tone: "info" },
  membership_gift: { label: "会员赠分", tone: "info" },
  support_compensation: { label: "客服补偿", tone: "info" },
  admin_grant: { label: "管理员赠分", tone: "info" },
  adjustment: { label: "积分调整", tone: "info" },
  grant_sub: { label: "会员积分", tone: "success" },
  topup: { label: "充值积分", tone: "success" },
  reserve: { label: "冻结", tone: "warning" },
  settle: { label: "结算", tone: "accent" },
  refund: { label: "解冻退回", tone: "info" },
};
export function rowStatus(r: Pick<FinanceRow, "Status" | "Issue">) {
  if (r.Issue) return { label: "异常 · 收款未核销", tone: "danger" as Tone };
  return ROW_STATUS[r.Status] || { label: r.Status, tone: "neutral" as Tone };
}
export const ORDER_STATUSES = new Set(["credited", "pending_review", "pending", "created", "rejected", "cancelled", "closed", "create_failed"]);
export const isOrderRow = (r: FinanceRow) => ORDER_STATUSES.has(r.Status) && !!r.OrderID && (r.AmountFen > 0 || !!r.Product);

/** 人工转账单号以 HHM 开头（后端 buildOrderLocked），核实后 Channel 变成实际收款方式 */
export const isManual = (r: Pick<FinanceRow, "Merchant" | "Channel">) => r.Channel === "manual" || (r.Merchant || "").startsWith("HHM");
export function rowChannel(r: Pick<FinanceRow, "Merchant" | "Channel">) {
  if (r.Channel === "local_sandbox") return "沙盒测试";
  if (isManual(r)) return r.Channel && r.Channel !== "manual" ? `人工 · ${channelName(r.Channel)}` : "人工转账";
  return channelName(r.Channel);
}

export const KIND_LABEL: Record<string, string> = { membership: "会员", points_pack: "积分包" };

export const RECEIPT_CHANNELS = [
  { value: "wechat_native", label: "微信支付" },
  { value: "alipay", label: "支付宝" },
  { value: "bank_transfer", label: "银行转账" },
];

export const CUT_OUTCOME: Record<string, { label: string; tone: Tone }> = {
  applied: { label: "已应用", tone: "success" },
  failed: { label: "失败退回", tone: "danger" },
  cancelled: { label: "已取消", tone: "neutral" },
  interrupted: { label: "中断退回", tone: "danger" },
  expired: { label: "过期退回", tone: "danger" },
  timed_out: { label: "超时退回", tone: "danger" },
};
export const cutOutcome = (o: string) => (o ? CUT_OUTCOME[o] || { label: o, tone: "neutral" as Tone } : { label: "冻结中 · 待结算", tone: "warning" as Tone });

/** 「12.5」→ 1250 分；格式不对返回 null（与旧版正则相同：最多两位小数） */
export function parseFen(text: string): number | null {
  const t = text.trim();
  if (!/^\d{1,8}(?:\.\d{1,2})?$/.test(t)) return null;
  const [y, f = ""] = t.split(".");
  return Number(y) * 100 + Number(f.padEnd(2, "0"));
}
/** 「-12.5」→ -12500000 微积分；允许负数时 signed = true（最多六位小数） */
export function parseMicros(text: string, signed = false): number | null {
  const t = text.trim();
  if (!(signed ? /^-?\d{1,9}(?:\.\d{1,6})?$/ : /^\d{1,9}(?:\.\d{1,6})?$/).test(t)) return null;
  const neg = t.startsWith("-");
  const [w, p = ""] = t.replace(/^-/, "").split(".");
  const v = Number(w) * 1e6 + Number(p.padEnd(6, "0"));
  return Number.isSafeInteger(v) ? (neg ? -v : v) : null;
}
/** 微积分带符号：+1,000 / −8 */
export function signedPoints(m: number) {
  if (!m) return "0";
  return (m > 0 ? "+" : "−") + points(Math.abs(m));
}

/** 浏览器内生成 CSV（UTF-8 BOM，Excel 直接打开不乱码） */
export function downloadCsv(filename: string, header: string[], rows: (string | number)[][]) {
  const esc = (v: string | number) => {
    const s = String(v ?? "");
    return /[",\n\r]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
  };
  const body = [header, ...rows].map((r) => r.map(esc).join(",")).join("\r\n");
  const blob = new Blob(["\ufeff" + body], { type: "text/csv;charset=utf-8" });
  const a = document.createElement("a");
  a.href = URL.createObjectURL(blob);
  a.download = filename;
  document.body.append(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(a.href), 2000);
}

/** 订单行导出成对账 CSV 的一行 */
export function financeCsvRow(r: FinanceRow, userName: string): (string | number)[] {
  const l = r.Ledger;
  return [
    fmtTime(r.At),
    r.Merchant || r.OrderID,
    userName,
    r.UserID,
    r.Product,
    KIND_LABEL[r.ProductKind || ""] || "",
    rowChannel(r),
    rowStatus(r).label,
    (r.AmountFen / 100).toFixed(2),
    ((l?.receivedFen || 0) / 100).toFixed(2),
    ((l?.refundFen || 0) / 100).toFixed(2),
    l ? (l.deltaMicros || 0) / 1e6 : "",
    l ? (l.giftMicros || 0) / 1e6 : "",
    r.Trade,
    l?.id || "",
  ];
}
export const FINANCE_CSV_HEADER = ["时间（北京）", "订单号", "用户", "用户 ID", "商品", "类型", "渠道", "状态", "订单额（元）", "实收（元）", "退款（元）", "积分变动", "其中赠送", "外部流水号", "账本编号"];

/** datetime-local 的当前北京时间值 */
export function nowLocalInput() {
  const d = new Date();
  return new Date(d.getTime() - d.getTimezoneOffset() * 60000).toISOString().slice(0, 19);
}

/** 总览「剪辑结算异常」、积分账本「待处理」、收费上线检查共用：是不是异常由后端判断 */
export function openCutReviews(rows: Pick<CutBillingRow, "issue">[]) {
  return rows.filter((r) => r.issue === "anomaly").length;
}
