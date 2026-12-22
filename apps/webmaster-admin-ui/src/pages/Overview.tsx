import { useCallback, useEffect, useMemo, useState } from "react";
import {
  AlertTriangle,
  ArrowRight,
  Bug,
  ChartLine,
  Download,
  MessageSquare,
  ReceiptText,
  RefreshCw,
  ShieldCheck,
  Users,
  Wallet,
  Zap,
} from "lucide-react";
import { Avatar, Button, Card, Chip, DateRange, EmptyState, IconButton, Seg, Stat, Table, useToast, type Column, type DateRangeValue } from "@hh/ui";
import { api } from "@/api/endpoints";
import type { FinanceResponse, FinanceRow, OpsBoardResponse } from "@/api/types";
import { PageHeader } from "@/components/PageHeader";
import { RevenueChart } from "@/components/RevenueChart";
import { bjDate, change, channelName, daysBetween, fmtShort, fmtTime, num, points, yuan } from "@/lib/format";
import { loadOverview, MAX_DAYS, rangeOf, type OverviewData, type Range } from "@/lib/overview";
import { displayName, useApp } from "@/store/app";
import { legacyUrl } from "@/nav";
import { LaunchSummary } from "@/pages/Launch";
import { finance } from "@/api/endpoints";
import type { CutBillingRow } from "@/api/types";

type Preset = "today" | "7d" | "30d" | "custom";
const PRESET_LABEL: Record<Preset, string> = { today: "今日", "7d": "近 7 天", "30d": "近 30 天", custom: "所选时段" };

export function Overview() {
  const { loadUsers, dashboard, pendingReviews, go } = useApp();
  const toast = useToast();
  const [preset, setPreset] = useState<Preset>("7d");
  const [custom, setCustom] = useState<DateRangeValue>({ start: "", end: "" });
  const range = useMemo<Range>(() => {
    if (preset === "custom" && custom.start && custom.end) return { from: custom.start, to: custom.end };
    return rangeOf(preset === "custom" ? "7d" : preset);
  }, [preset, custom]);
  const [data, setData] = useState<OverviewData | null>(null);
  const [summary, setSummary] = useState<FinanceResponse | null>(null);
  const [ops, setOps] = useState<OpsBoardResponse | null>(null);
  const [cutRows, setCutRows] = useState<CutBillingRow[] | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);
  const [at, setAt] = useState<string>("");

  const load = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const board = await loadUsers();
      const [d, s, o, c] = await Promise.all([loadOverview(range, board), api.finance({ kind: "orders" }), api.opsBoard().catch(() => null), finance.cutBilling().catch(() => null)]);
      setCutRows(c);
      setData(d);
      setSummary(s);
      setOps(o);
      setAt(new Date().toISOString());
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setLoading(false);
    }
  }, [range, loadUsers]);
  useEffect(() => {
    load();
  }, [load]);

  const today = summary?.TodayFen ?? 0;
  const hour = Number(new Intl.DateTimeFormat("zh-CN", { hour: "numeric", hourCycle: "h23", timeZone: "Asia/Shanghai" }).format(new Date()));
  const hello = hour < 6 ? "夜深了" : hour < 11 ? "早上好" : hour < 13 ? "中午好" : hour < 18 ? "下午好" : "晚上好";
  const title = summary ? (today > 0 ? `${hello}，今天收入 ${yuan(today)}` : `${hello}，今天还没有到账收入`) : `${hello}`;
  const label = PRESET_LABEL[preset];
  const tooLong = preset === "custom" && daysBetween(range.from, range.to).length > MAX_DAYS;

  const exportCsv = async () => {
    try {
      await api.exportLedgerCsv(range.from, range.to);
    } catch (e) {
      toast.show({ tone: "danger", title: "导出失败", description: (e as Error).message });
    }
  };

  return (
    <div className="adm-page adm-overview">
      <PageHeader
        title={title}
        subtitle={
          <>
            北京时间 {fmtTime(new Date().toISOString())} · {at ? `数据读取于 ${fmtTime(at).slice(11)}` : "正在读取"}
            {data?.ordersTruncated && " · 订单较多，收入构成只统计最近 500 笔"}
          </>
        }
        actions={
          <>
            <Seg<Preset>
              aria-label="时间范围"
              value={preset}
              onChange={setPreset}
              options={[
                { value: "today", label: "今日" },
                { value: "7d", label: "近 7 天" },
                { value: "30d", label: "近 30 天" },
                { value: "custom", label: "自定义" },
              ]}
            />
            {preset === "custom" && <DateRange value={custom.start ? custom : undefined} onChange={setCustom} max={bjDate()} placeholder="选择起止日期" />}
            <Button variant="secondary" icon={<Download />} onClick={exportCsv}>
              导出
            </Button>
            <IconButton label="刷新" icon={<RefreshCw />} variant="secondary" onClick={load} disabled={loading} />
          </>
        }
      />

      {error ? (
        <Card>
          <EmptyState
            icon={<AlertTriangle />}
            tone="danger"
            title="总览数据读取失败"
            reason={`${error}。可能是网络中断或登录已过期，重试一次；仍失败时请到旧版总览核对。`}
            actions={
              <>
                <Button variant="secondary" icon={<RefreshCw />} onClick={load}>
                  重试
                </Button>
                <Button variant="ghost" onClick={() => location.assign(legacyUrl("overview"))}>
                  打开旧版总览
                </Button>
              </>
            }
          />
        </Card>
      ) : (
        <>
          {tooLong && <p className="adm-note">自定义时段超过 {MAX_DAYS} 天：数字卡按整个时段统计，趋势线和收入构成只显示最近 {MAX_DAYS} 天。</p>}
          <Kpis data={data} label={label} />
          <div className="adm-grid2">
            <Card
              title="收入构成"
              subtitle={`${label} · 按入账日`}
              actions={
                <span className="adm-legend">
                  <span>
                    <i className="is-member" />
                    会员
                  </span>
                  <span>
                    <i className="is-points" />
                    积分充值
                  </span>
                  <span>
                    <i className="is-gross" />
                    AI 毛利
                  </span>
                </span>
              }
            >
              {!data ? (
                <div className="adm-loading">正在汇总收入…</div>
              ) : data.days.every((d) => !d.memberFen && !d.pointsFen && !d.otherFen && !d.grossFen) ? (
                <EmptyState
                  icon={<ChartLine />}
                  title={`${label}没有到账收入，也没有 AI 毛利`}
                  reason="收入按订单入账日统计：用户付款并到账（或人工转账经核实入账）后才会出现。还没有可用的收款渠道时，用户无法付款。"
                  actions={
                    <>
                      <Button variant="secondary" onClick={() => go("payments")}>
                        检查收款渠道
                      </Button>
                      <Button variant="ghost" onClick={() => setPreset("30d")}>
                        看近 30 天
                      </Button>
                    </>
                  }
                />
              ) : (
                <RevenueChart days={data.days} />
              )}
            </Card>
            <LaunchCard />
          </div>
          <div className="adm-grid2 adm-grid2--fill">
            <LatestOrders summary={summary} pending={pendingReviews} />
            <Todo ops={ops} pending={pendingReviews} pendingFen={summary?.PendingFen ?? 0} openBugs={dashboard?.kpis.openBugs} cutRows={cutRows} />
          </div>
        </>
      )}
    </div>
  );
}

/* ---------------- 四张数字卡 ---------------- */
function Kpis({ data, label }: { data: OverviewData | null; label: string }) {
  if (!data)
    return (
      <div className="adm-kpis">
        {["实收金额", "付费会员", "积分消耗", "AI 毛利"].map((t) => (
          <Stat key={t} label={t} value="…" hint="正在读取" />
        ))}
      </div>
    );
  const { total: t, prevTotal: p, days } = data;
  const recv = change(t.ReceivedFen, p.ReceivedFen);
  const used = change(t.Charged, p.Charged);
  const gross = change(t.GrossFen, p.GrossFen);
  const rate = t.IncomeFen ? Math.round((t.GrossFen / t.IncomeFen) * 100) : null;
  const vs = label === "今日" ? "较昨日" : "较上期";
  const spark = (f: (d: (typeof days)[number]) => number) => (days.length > 1 ? days.map(f) : undefined);
  return (
    <div className="adm-kpis">
      <Stat
        label="实收金额"
        icon={<Wallet />}
        tone="accent"
        value={yuan(t.ReceivedFen)}
        delta={recv?.text}
        trend={recv?.trend}
        hint={t.ReceivedFen ? `${recv ? vs : "上期没有到账"} · 退款 ${yuan(t.RefundFen)}` : `${label}没有到账，退款 ${yuan(t.RefundFen)}`}
        spark={spark((d) => d.receivedFen)}
      />
      <Stat
        label="付费会员"
        icon={<Users />}
        tone="info"
        value={num(data.paidMembers)}
        hint={
          data.paidMembers || data.newMembers ? (
            <>
              <b className="adm-up">+{data.newMembers}</b> 新开 · <b className={data.expiredInRange ? "adm-down" : undefined}>{data.expiredInRange}</b> 到期未续
            </>
          ) : (
            "还没有付费会员：月度、年度、团队档位到账后计入"
          )
        }
        spark={spark((d) => d.newMembers)}
        sparkColor="var(--hh-info)"
      />
      <Stat
        label="积分消耗"
        icon={<Zap />}
        tone="info"
        value={points(t.Charged)}
        delta={used?.text}
        trend={used?.trend}
        hint={t.Calls || t.Charged ? `AI 调用 ${num(t.Calls)} 次 · 失败退回 ${points(t.Returned)}` : `${label}没有 AI 调用扣费`}
        spark={spark((d) => d.chargedMicros)}
        sparkColor="var(--hh-info)"
      />
      <Stat
        label="AI 毛利"
        icon={<ChartLine />}
        tone="success"
        value={yuan(t.GrossFen)}
        delta={gross?.text}
        trend={gross?.trend}
        hint={
          t.IncomeFen || t.CostFen ? (
            <>
              毛利率 <b className="adm-up">{rate ?? 0}%</b> · 模型成本 {yuan(t.CostFen)}
            </>
          ) : (
            "没有 AI 消费收入，也没有模型成本"
          )
        }
        spark={spark((d) => d.grossFen)}
        sparkColor="var(--hh-success)"
      />
    </div>
  );
}

/* ---------------- 收费上线检查（与「收费上线检查」页同一份数据，lib/launch.ts） ---------------- */
function LaunchCard() {
  const { launch, loadLaunch, go } = useApp();
  useEffect(() => {
    loadLaunch();
  }, [loadLaunch]);
  return (
    <Card
      title="收费上线检查"
      icon={<ShieldCheck />}
      actions={
        launch ? (
          <Chip tone={launch.ready === 7 ? "success" : "warning"} size="sm">
            {launch.ready} / 7 就绪
          </Chip>
        ) : (
          <Chip size="sm">检查中</Chip>
        )
      }
    >
      <LaunchSummary launch={launch} compact />
      <Button size="sm" variant="ghost" iconRight={<ArrowRight />} onClick={() => go("launch")}>
        打开收费上线检查
      </Button>
    </Card>
  );
}

/* ---------------- 最新订单 ---------------- */
type OrderSeg = "all" | "pending" | "refund";
const ORDER_STATUS: Record<string, { label: string; tone: "success" | "warning" | "danger" | "neutral" | "info" }> = {
  credited: { label: "已到账", tone: "success" },
  pending_review: { label: "待核实", tone: "warning" },
  pending: { label: "待支付", tone: "neutral" },
  created: { label: "待支付", tone: "neutral" },
  cancelled: { label: "已取消", tone: "neutral" },
  cash_refund: { label: "已退款", tone: "danger" },
};
function LatestOrders({ summary, pending }: { summary: FinanceResponse | null; pending: number | null }) {
  const { users, go, openOrder } = useApp();
  const [seg, setSeg] = useState<OrderSeg>("all");
  const [rows, setRows] = useState<FinanceRow[] | null>(null);
  useEffect(() => {
    if (seg === "all") return setRows(summary ? summary.Rows : null);
    setRows(null);
    let live = true;
    api
      .finance({ kind: seg === "pending" ? "pending_review" : "cash_refund" })
      .then((r) => live && setRows(r.Rows))
      .catch(() => live && setRows([]));
    return () => {
      live = false;
    };
  }, [seg, summary]);
  const byId = useMemo(() => new Map((users || []).map((u) => [u.id, u])), [users]);
  const cols: Column<FinanceRow>[] = [
    {
      key: "user",
      title: "用户",
      render: (r) => {
        const u = byId.get(r.UserID);
        const n = displayName(u) || "已删除账号";
        return (
          <span className="adm-user">
            <Avatar name={n} size={28} />
            <span>
              {n}
              <small>{u ? "@" + u.username : r.UserID}</small>
            </span>
          </span>
        );
      },
    },
    { key: "product", title: "商品", render: (r) => r.Product || (r.Status === "cash_refund" ? "人工现金退款" : r.Ledger?.note || "流水") },
    { key: "amount", title: "金额", mono: true, align: "right", render: (r) => <b>{yuan(r.Status === "cash_refund" ? r.Ledger?.refundFen || 0 : r.AmountFen, true)}</b> },
    { key: "channel", title: "渠道", render: (r) => channelName(r.Channel) },
    {
      key: "status",
      title: "状态",
      render: (r) => {
        const s = r.Issue ? { label: "异常", tone: "danger" as const } : ORDER_STATUS[r.Status] || { label: r.Status, tone: "neutral" as const };
        return (
          <Chip tone={s.tone} size="sm">
            {s.label}
          </Chip>
        );
      },
    },
    { key: "at", title: "时间", muted: true, render: (r) => fmtShort(r.At) },
  ];
  return (
    <Card
      padding="none"
      className="adm-orders"
      title="最新订单"
      actions={
        <>
          <Seg<OrderSeg>
            size="sm"
            aria-label="订单筛选"
            value={seg}
            onChange={setSeg}
            options={[
              { value: "all", label: "全部" },
              { value: "pending", label: "待核实", count: pending || undefined },
              { value: "refund", label: "退款" },
            ]}
          />
          <Button size="sm" variant="ghost" iconRight={<ArrowRight />} onClick={() => go("orders")}>
            查看全部
          </Button>
        </>
      }
    >
      <Table<FinanceRow>
        aria-label="最新订单"
        columns={cols}
        rows={(rows || []).slice(0, 6)}
        rowKey={(r, i) => (r.OrderID || r.Ledger?.id || "") + i}
        loading={!rows}
        minWidth={620}
        onRowClick={(r) => (r.OrderID ? openOrder(r.OrderID) : go("users", r.UserID, "orders"))}
        empty={
          <EmptyState
            size="sm"
            icon={<ReceiptText />}
            title={seg === "pending" ? "没有待核实的人工转账" : seg === "refund" ? "没有退款记录" : "还没有订单"}
            reason={
              seg === "all"
                ? "用户在官网或客户端下单后会出现在这里。人工转账需要在「订单与充值」核实后才入账。"
                : seg === "pending"
                  ? "用户申报人工转账后会排在这里，等你核对到账再入账，同一笔只入账一次。"
                  : "退款在积分账本登记，登记后会出现在这里。"
            }
            actions={
              <Button size="sm" variant="ghost" onClick={() => go(seg === "refund" ? "ledger" : "orders")}>
                {seg === "refund" ? "打开积分账本" : "打开订单与充值"}
              </Button>
            }
          />
        }
      />
    </Card>
  );
}

/* ---------------- 待处理 ---------------- */
function waitMinutes(at?: string) {
  if (!at) return "";
  const m = Math.max(0, Math.round((Date.now() - new Date(at).getTime()) / 60000));
  return m < 60 ? `${m} 分钟` : m < 1440 ? `${Math.floor(m / 60)} 小时` : `${Math.floor(m / 1440)} 天`;
}
function Todo({ ops, pending, pendingFen, openBugs, cutRows }: { ops: OpsBoardResponse | null; pending: number | null; pendingFen: number; openBugs?: number; cutRows: CutBillingRow[] | null }) {
  const openCut = (cutRows || []).filter((r) => (r.reviews || []).some((v) => !v.handled)).length;
  const card = (k: string) => ops?.cards.find((c) => c.Key === k);
  const failed = card("failed");
  const issues = card("issues");
  const support = card("support");
  const oldest = support?.Rows.reduce<string | undefined>((a, r) => (!a || r.At < a ? r.At : a), undefined);
  const items = [
    {
      key: "review",
      icon: <ReceiptText />,
      tone: "warning",
      title: "待核实充值",
      n: pending,
      sub: pending ? `人工转账，核对到账后入账 · 共 ${yuan(pendingFen, true)}` : "没有待核实的人工转账",
      href: "#/orders",
    },
    {
      key: "cut",
      icon: <AlertTriangle />,
      tone: "danger",
      title: "剪辑结算异常",
      // 口径（UI-05 对照 cut-billing 确定）：剪辑结算里还有未处理核对记录的任务数，与积分账本「待核对」相同；
      // 今日失败任务已自动退回，只作说明；未核销收款属于订单，不计入
      n: cutRows ? openCut : null,
      sub: openCut
        ? `${openCut} 个任务的冻结或结算待核对${failed?.Total ? ` · 今日失败 ${failed.Total} 个已自动退回` : ""}`
        : `冻结、结算与失败退回都对得上${failed?.Total ? ` · 今日失败 ${failed.Total} 个已自动退回` : ""}${issues?.Total ? ` · 另有 ${issues.Total} 笔收款未核销（见订单）` : ""}`,
      href: "#/ledger",
    },
    {
      key: "support",
      icon: <MessageSquare />,
      tone: "info",
      title: "客服待回复",
      n: support ? support.Total : null,
      sub: support?.Total ? `最早一条已等待 ${waitMinutes(oldest)}` : "所有会话都已回复",
      href: legacyUrl("support"),
    },
    {
      key: "bug",
      icon: <Bug />,
      tone: "neutral",
      title: "新 Bug 反馈",
      n: openBugs ?? null,
      sub: openBugs ? "用户提交、尚未开始处理" : "没有未处理的 Bug 反馈",
      href: legacyUrl("bugs"),
    },
  ];
  return (
    <Card title="待处理" subtitle="点开到对应页面处理">
      <div className="adm-todo">
        {items.map((it) => (
          <a key={it.key} className={"adm-todo__item" + (it.n ? "" : " is-clear")} href={it.href}>
            <span className={`adm-todo__icon hh-tone--${it.tone}`}>{it.icon}</span>
            <span className="adm-todo__text">
              <b>{it.title}</b>
              <small>{it.n == null ? "正在读取…" : it.sub}</small>
            </span>
            <span className="adm-todo__num">{it.n ?? "…"}</span>
          </a>
        ))}
      </div>
    </Card>
  );
}
