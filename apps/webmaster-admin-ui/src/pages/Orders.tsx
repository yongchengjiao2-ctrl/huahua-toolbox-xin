/* 订单与充值：会员订单、积分套餐、人工转账一张表。
 * 列表：GET recharge/finance（kind / channel / number 服务端筛选；时间范围按 At 在前端筛，最多读 20 页 = 500 笔）
 * 汇总卡：今日实收、待核实（finance 合计）；本月退款、赠送积分（business-report 本月合计，赠送不计收入）
 */
import { useCallback, useEffect, useMemo, useState } from "react";
import { AlertTriangle, Download, Gift, ReceiptText, RefreshCw, RotateCcw, UserPlus, Wallet } from "lucide-react";
import { Avatar, Button, Card, Chip, DateRange, EmptyState, IconButton, SearchInput, Seg, Select, Stat, Table, useToast, type Column, type DateRangeValue } from "@hh/ui";
import { api } from "@/api/endpoints";
import type { BusinessReport, FinanceResponse, FinanceRow } from "@/api/types";
import { PageHeader } from "@/components/PageHeader";
import { ReviewDialog } from "@/components/ReviewDialog";
import { downloadCsv, FINANCE_CSV_HEADER, financeCsvRow, isOrderRow, KIND_LABEL, rowChannel, rowStatus } from "@/lib/billing";
import { addDays, bjDate, fmtTime, num, points, yuan } from "@/lib/format";
import { displayName, useApp } from "@/store/app";

type Status = "orders" | "credited" | "pending_review" | "pending" | "cash_refund" | "issue";
type Time = "all" | "today" | "7d" | "30d" | "custom";
const MAX_PAGES = 20;
const PAGE = 20;

export function OrdersPage() {
  const { users, loadUsers, openOrder, orderId, financeRev, pendingReviews } = useApp();
  const toast = useToast();
  const [status, setStatus] = useState<Status>("orders");
  const [channel, setChannel] = useState("");
  const [q, setQ] = useState("");
  const [query, setQuery] = useState("");
  const [time, setTime] = useState<Time>("30d");
  const [custom, setCustom] = useState<DateRangeValue>({ start: "", end: "" });
  const [rows, setRows] = useState<FinanceRow[] | null>(null);
  const [truncated, setTruncated] = useState(false);
  const [summary, setSummary] = useState<FinanceResponse | null>(null);
  const [month, setMonth] = useState<BusinessReport | null>(null);
  const [error, setError] = useState("");
  const [page, setPage] = useState(1);
  const [direct, setDirect] = useState(false);

  const range = useMemo(() => {
    const today = bjDate();
    if (time === "today") return { from: today, to: today };
    if (time === "7d") return { from: addDays(today, -6), to: today };
    if (time === "30d") return { from: addDays(today, -29), to: today };
    if (time === "custom" && custom.start && custom.end) return { from: custom.start, to: custom.end };
    return null;
  }, [time, custom]);

  const load = useCallback(async () => {
    setError("");
    setRows(null);
    try {
      loadUsers().catch(() => undefined);
      const today = bjDate();
      const [s, m] = await Promise.all([api.finance({ kind: "orders" }), api.businessReport({ from: today.slice(0, 8) + "01", to: today })]);
      setSummary(s);
      setMonth(m);
      const all: FinanceRow[] = [];
      let cut = false;
      for (let p = 1; p <= MAX_PAGES; p++) {
        const r = await api.finance({ kind: status, channel: channel || undefined, number: query || undefined, day: time === "today" ? today : undefined, page: p });
        all.push(...r.Rows);
        const last = r.Rows[r.Rows.length - 1];
        if (r.Rows.length < r.PageSize || !last || (range && bjDate(last.At) < range.from)) break;
        if (p === MAX_PAGES) cut = true;
      }
      setTruncated(cut);
      setRows(range ? all.filter((r) => bjDate(r.At) >= range.from && bjDate(r.At) <= range.to) : all);
      setPage(1);
    } catch (e) {
      setError((e as Error).message);
    }
  }, [status, channel, query, time, range, loadUsers]);
  useEffect(() => {
    load();
  }, [load, financeRev]);

  const byId = useMemo(() => new Map((users || []).map((u) => [u.id, u])), [users]);
  const cols: Column<FinanceRow>[] = [
    { key: "no", title: "订单号", mono: true, render: (r) => r.Merchant || r.Ledger?.id || r.OrderID },
    {
      key: "user",
      title: "用户",
      render: (r) => {
        const u = byId.get(r.UserID);
        const n = displayName(u) || "已删除账号";
        return (
          <span className="adm-user">
            <Avatar name={n} size={26} />
            <span>
              {n}
              <small>{u ? "@" + u.username : r.UserID}</small>
            </span>
          </span>
        );
      },
    },
    {
      key: "product",
      title: "商品",
      render: (r) => (
        <span className="adm-prod">
          {r.Product || r.Ledger?.note || rowStatus(r).label}
          {r.ProductKind && <Chip size="sm">{KIND_LABEL[r.ProductKind] || r.ProductKind}</Chip>}
        </span>
      ),
    },
    {
      key: "amount",
      title: "金额",
      align: "right",
      mono: true,
      render: (r) => <b>{yuan(r.Status === "cash_refund" ? r.Ledger?.refundFen || 0 : r.AmountFen, true)}</b>,
    },
    {
      key: "points",
      title: "积分",
      align: "right",
      mono: true,
      render: (r) => {
        const l = r.Ledger;
        if (!l) return <span className="hh-muted">未入账</span>;
        const gift = l.giftMicros || 0;
        return gift ? `${points(l.deltaMicros - gift)} + 赠 ${points(gift)}` : points(l.deltaMicros);
      },
    },
    { key: "channel", title: "渠道", render: (r) => rowChannel(r) },
    {
      key: "status",
      title: "状态",
      render: (r) => {
        const s = rowStatus(r);
        return (
          <Chip size="sm" tone={s.tone}>
            {s.label}
          </Chip>
        );
      },
    },
    { key: "at", title: "时间", muted: true, render: (r) => fmtTime(r.At) },
  ];

  const list = rows || [];
  const pages = Math.max(1, Math.ceil(list.length / PAGE));
  const shown = list.slice((page - 1) * PAGE, page * PAGE);
  const exportCsv = () => {
    if (!rows?.length) return toast.show({ tone: "info", title: "当前筛选下没有可导出的记录" });
    const name = (id: string) => displayName(byId.get(id)) || "";
    downloadCsv(`花花对账_${range ? range.from + "_" + range.to : "全部"}${channel ? "_" + channel : ""}.csv`, FINANCE_CSV_HEADER, rows.map((r) => financeCsvRow(r, name(r.UserID))));
  };

  return (
    <div className="adm-page">
      <PageHeader
        title="订单与充值"
        subtitle="会员、积分套餐、人工转账统一一张表 · 每笔可追到入账流水与消费任务"
        actions={
          <>
            <Button variant="secondary" icon={<UserPlus />} onClick={() => setDirect(true)}>
              补单
            </Button>
            <Button variant="secondary" icon={<Download />} onClick={exportCsv}>
              导出对账
            </Button>
            <IconButton label="刷新" icon={<RefreshCw />} variant="secondary" onClick={load} />
          </>
        }
      />
      <div className="adm-kpis">
        <Stat label="今日实收" icon={<Wallet />} value={summary ? yuan(summary.TodayFen, true) : "…"} hint={summary ? (summary.TodayFen ? "今天到账的订单实收（北京时间）" : "今天还没有到账收入") : "正在读取"} />
        <Stat
          label="待核实"
          icon={<ReceiptText />}
          tone="warning"
          valueTone={summary?.Pending ? "warning" : undefined}
          value={summary ? `${summary.Pending} 笔 · ${yuan(summary.PendingFen, true)}` : "…"}
          hint={summary?.Pending ? "人工转账已申报，核对到账后入账" : "没有待核实的人工转账"}
        />
        <Stat label="本月退款" icon={<RotateCcw />} tone="danger" value={month ? yuan(month.RefundFen, true) : "…"} hint={month ? `本月实收 ${yuan(month.ReceivedFen, true)}` : "正在读取"} />
        <Stat label="赠送积分" icon={<Gift />} tone="success" value={month ? points(month.GiftMicros) : "…"} hint="本月加赠、会员发放、活动与补偿 · 不计入收入" />
      </div>

      <div className="adm-toolbar">
        <SearchInput
          className="adm-toolbar__search"
          placeholder="订单号、支付流水号、账本编号"
          value={q}
          onChange={setQ}
          onSearch={(v) => setQuery(v.trim())}
          aria-label="搜索订单"
        />
        <div className="adm-scrollx">
          <Seg<Status>
            aria-label="状态"
            value={status}
            onChange={setStatus}
            options={[
              { value: "orders", label: "全部" },
              { value: "credited", label: "已到账" },
              { value: "pending_review", label: "待核实", count: pendingReviews || undefined },
              { value: "pending", label: "待付款" },
              { value: "cash_refund", label: "已退款" },
              { value: "issue", label: "异常" },
            ]}
          />
        </div>
        <Select
          aria-label="渠道"
          value={channel}
          onChange={setChannel}
          className="adm-toolbar__select"
          options={[
            { value: "", label: "全部渠道" },
            { value: "wechat_native", label: "微信支付" },
            { value: "alipay", label: "支付宝" },
            { value: "bank_transfer", label: "银行转账" },
            { value: "manual", label: "人工 · 未核实" },
            { value: "local_sandbox", label: "沙盒测试" },
          ]}
        />
        <div className="adm-scrollx">
          <Seg<Time>
            aria-label="时间"
            size="sm"
            value={time}
            onChange={setTime}
            options={[
              { value: "today", label: "今天" },
              { value: "7d", label: "近 7 天" },
              { value: "30d", label: "近 30 天" },
              { value: "all", label: "全部" },
              { value: "custom", label: "自定义" },
            ]}
          />
        </div>
        {time === "custom" && <DateRange value={custom.start ? custom : undefined} onChange={setCustom} max={bjDate()} placeholder="选择起止日期" />}
      </div>

      <Card padding="none">
        {error ? (
          <EmptyState
            icon={<AlertTriangle />}
            tone="danger"
            title="订单读取失败"
            reason={`${error}。网络中断或登录过期时重试一次。`}
            actions={
              <Button variant="secondary" icon={<RefreshCw />} onClick={load}>
                重试
              </Button>
            }
          />
        ) : (
          <>
            <Table<FinanceRow>
              aria-label="订单"
              columns={cols}
              rows={shown}
              rowKey={(r, i) => `${r.OrderID}|${r.Ledger?.id || ""}|${r.Status}|${i}`}
              loading={!rows}
              minWidth={900}
              selectedKey={(() => {
                const i = shown.findIndex((r) => r.OrderID === orderId && isOrderRow(r));
                return i < 0 ? null : `${shown[i].OrderID}|${shown[i].Ledger?.id || ""}|${shown[i].Status}|${i}`;
              })()}
              onRowClick={(r) => (r.OrderID ? openOrder(r.OrderID) : undefined)}
              empty={
                <EmptyState
                  size="sm"
                  icon={<ReceiptText />}
                  title={query ? `没有找到「${query}」` : "当前筛选下没有订单"}
                  reason={
                    query
                      ? "订单号、外部支付流水号、账本编号都可以搜；任务号请到积分账本搜。"
                      : status === "pending_review"
                        ? "用户申报人工转账后会排在这里，核对到账再入账，同一笔只入账一次。"
                        : "换个时间范围或状态看看。用户下单付款（或人工转账经核实）后出现在这里。"
                  }
                  actions={
                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={() => {
                        setQ("");
                        setQuery("");
                        setStatus("orders");
                        setChannel("");
                        setTime("all");
                      }}
                    >
                      清空筛选
                    </Button>
                  }
                />
              }
            />
            <div className="adm-pager">
              <span>
                共 {num(list.length)} 条{truncated ? " · 只读取了最近 500 条，缩小时间范围可看全" : ""}
                {status === "orders" && rows ? ` · 实付 ${yuan(list.filter((r) => r.Status === "credited").reduce((a, r) => a + (r.Ledger?.receivedFen || 0), 0), true)}` : ""}
              </span>
              <Button size="sm" variant="ghost" disabled={page <= 1} onClick={() => setPage(page - 1)}>
                上一页
              </Button>
              <span className="hh-mono-num">
                {page} / {pages}
              </span>
              <Button size="sm" variant="ghost" disabled={page >= pages} onClick={() => setPage(page + 1)}>
                下一页
              </Button>
            </div>
          </>
        )}
      </Card>
      <ReviewDialog open={direct} onClose={() => setDirect(false)} />
    </div>
  );
}
