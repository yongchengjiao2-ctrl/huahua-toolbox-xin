/* 经营报表：照搬旧版 loadBusinessReport（收入与成本）与 pricing.js 尾部的「积分流水与账单导出」。
 * GET webmaster/business-report?from&to&userId&appId&model&page；流水 view=ledger（再加 search/featureId/skillId）；导出 format=csv */
import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import { ChartLine, Download, FileSpreadsheet, Search } from "lucide-react";
import { Button, Card, Chip, EmptyState, Input, Table, useToast, type Column } from "@hh/ui";
import { download, request } from "@/api/client";
import { PageHeader } from "@/components/PageHeader";
import { useSubTab } from "@/components/kit";
import { bjDate } from "@/lib/format";
import { UsageCard } from "@/pages/sound/Orders";
import { CutOrders } from "./CutOrders";

/* eslint-disable @typescript-eslint/no-explicit-any */
const money = (fen?: number | null) => (fen == null ? "未知" : "¥" + (fen / 100).toFixed(2));
const ledgerMoney = (fen?: number | null) => (fen == null ? "待核账" : "¥" + (fen / 100).toFixed(2));
const pts = (n: number) => ((n || 0) / 1e6).toLocaleString("zh-CN", { maximumFractionDigits: 6 });
const sh = (v?: string | number) => (v ? new Date(v).toLocaleString("zh-CN", { timeZone: "Asia/Shanghai", hour12: false }) : "未记录");
const TYPES: Record<string, string> = {
  balance: "当前余额", call: "调用", settle: "个人结算", team_settle: "小组结算", points_refund: "退分", cash_refund: "现金退款", credited: "到账", promotion: "活动赠送", admin_grant: "后台赠送",
  grant_sub: "订阅赠送", membership_gift: "会员赠送", support_compensation: "客服补偿",
};
const KINDS: Record<string, string> = { reserve: "冻结", settle: "结算", refund: "解冻返还", credited: "到账", points_refund: "退分", cash_refund: "现金退款", admin_grant: "赠送", promotion: "活动赠分", membership_gift: "会员赠分", support_compensation: "客服补偿" };

interface Filters {
  from: string;
  to: string;
  userId: string;
  appId: string;
  model: string;
}

export function ReportPage() {
  const t = useSubTab("report", [{ value: "q", label: "经营报表" }]);
  const today = bjDate();
  const preset = t.current === "q" && t.args.length ? t.args : [];
  const [f, setF] = useState<Filters>({ from: preset[0] || today.slice(0, 8) + "01", to: preset[1] || today, userId: preset[2] || "", appId: "", model: "" });
  const [applied, setApplied] = useState<Filters>(f);
  const [orders, setOrders] = useState<{ id: string } | null>(null);
  useEffect(() => {
    if (!preset.length) return;
    const next = { from: preset[0], to: preset[1] || preset[0], userId: preset[2] || "", appId: "", model: "" };
    setF(next);
    setApplied(next);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [preset.join("/")]);
  const submit = (e: FormEvent) => {
    e.preventDefault();
    setApplied({ ...f });
  };
  const field = (k: keyof Filters, label: string, extra: Record<string, unknown> = {}) => (
    <label className="u6-field">
      <span>{label}</span>
      <Input value={f[k]} onChange={(e) => setF({ ...f, [k]: e.target.value })} {...extra} />
    </label>
  );
  return (
    <div className="adm-page">
      <PageHeader title="经营报表" subtitle="收入、成本、毛利与账单导出 · 北京时间 · 含起止日" />
      <Card padding="md" title="查询条件" icon={<ChartLine />}>
        <form className="u6-filters" onSubmit={submit}>
          {field("from", "开始日期", { type: "date", required: true })}
          {field("to", "结束日期", { type: "date", required: true })}
          {field("userId", "用户 ID", { placeholder: "全部用户" })}
          {field("appId", "应用 ID", { placeholder: "全部应用", list: "reportApps" })}
          {field("model", "模型 ID", { placeholder: "精确匹配，支持多模型" })}
          <datalist id="reportApps">
            <option value="cut">剪辑</option>
            <option value="canvas">画布</option>
            <option value="toolbox">工具箱</option>
          </datalist>
          <Button type="submit" variant="primary" icon={<Search />}>
            查询
          </Button>
        </form>
        <details className="u6-fold">
          <summary>统计口径</summary>
          <p className="hh-muted">收款按到账日，退款和积分按入账日，成本及消费收入按调用日。充值不计消费收入。余额为查询时账面值，含冻结，按用户查询时只列个人余额。</p>
          <p className="hh-muted">估算毛利 = 调用回执核实的净实收 − 实际成本，不含固定开支。缺凭据或退分后未复核净实收时显示未知。多模型订单按已校验的成功步骤归集实扣。未标明步骤的退分和无法拆分的实扣归入“多模型”。</p>
        </details>
      </Card>
      <Summary q={applied} onTask={(id) => setOrders({ id })} />
      <UsageCard title="声音设计" cost links />
      <Ledger q={applied} />
      <CutOrders open={!!orders} id={orders?.id} onClose={() => setOrders(null)} />
    </div>
  );
}

function params(q: Filters) {
  // 与旧版 new URLSearchParams(new FormData(form)) 相同的键与顺序
  return new URLSearchParams({ from: q.from, to: q.to, userId: q.userId, appId: q.appId, model: q.model });
}

function Summary({ q, onTask }: { q: Filters; onTask: (id: string) => void }) {
  const [page, setPage] = useState(1);
  const [s, setS] = useState<any>(null);
  const [msg, setMsg] = useState("");
  const ticket = useRef(0);
  const read = useCallback(
    async (p: number) => {
      const t = ++ticket.current;
      const ps = params(q);
      ps.set("page", String(p));
      setMsg("正在核对收款、积分和调用回执…");
      try {
        const d = await request<any>("/api/v1/webmaster/business-report?" + ps);
        if (t !== ticket.current) return;
        setS({ ...d, Rows: d.Rows || [] });
        setPage(p);
        setMsg("");
      } catch (e) {
        if (t === ticket.current) {
          setS(null);
          setMsg((e as Error).message);
        }
      }
    },
    [q],
  );
  useEffect(() => {
    read(1);
  }, [read]);
  if (!s) return <Card padding="md">{msg.startsWith("正在") ? <p className="hh-muted">{msg}</p> : <p className="adm-error">读取失败：{msg}</p>}</Card>;
  const pages = Math.max(1, Math.ceil(s.Total / 50));
  const group = (title: string, rows: [string, string][]) => (
    <Card padding="md" title={title} className="u6-metrics">
      <dl>
        {rows.map(([k, v]) => (
          <div key={k}>
            <dt>{k}</dt>
            <dd>{v}</dd>
          </div>
        ))}
      </dl>
    </Card>
  );
  const columns: Column<any>[] = [
    {
      key: "type",
      title: "类型 / 时间",
      render: (r) => (
        <>
          <b>{TYPES[r.Kind] || r.Kind}</b>
          <small className="u6-sub">{sh(r.At)}</small>
        </>
      ),
    },
    { key: "user", title: "用户 / 小组", render: (r) => [r.User, r.Team].filter(Boolean).join(" · ") || "未记录" },
    { key: "app", title: "应用 / 模型 / 渠道", render: (r) => [r.App, r.Model, r.Channel].filter(Boolean).join(" · ") || "未记录" },
    {
      key: "amount",
      title: "资金与积分",
      render: (r) =>
        [
          r.ReceivedFen && "收款 " + money(r.ReceivedFen),
          r.RefundFen && "退款 " + money(r.RefundFen),
          r.GiftFen && "赠金 " + money(r.GiftFen),
          r.GiftMicros && "赠分 " + pts(r.GiftMicros),
          r.Charged && "消耗 " + pts(r.Charged),
          r.Returned && "退分 " + pts(r.Returned),
          r.Kind === "balance" && "可用 " + pts(r.Available) + " · 冻结 " + pts(r.Frozen),
        ]
          .filter(Boolean)
          .map((x: string) => <div key={x}>{x}</div>) || "无变动",
    },
    {
      key: "io",
      title: "收入 / 成本",
      render: (r) => (
        <>
          {r.Kind === "call" ? money(r.IncomeFen) + " / " + money(r.CostFen) : "不适用"}
          <small className="u6-sub">{r.Issue || r.Status}</small>
        </>
      ),
    },
    {
      key: "refs",
      title: "订单、流水、回执与任务",
      render: (r) => (
        <>
          {[r.Order, r.Ledger, r.Source, r.Receipt, r.Reservation, r.ExtraReservation].filter(Boolean).map((x: string) => (
            <small key={x} className="u6-sub hh-mono">
              {x}
            </small>
          ))}
          {r.Task && (
            <button type="button" className="adm-linkbtn hh-mono" onClick={() => onTask(r.Task)}>
              {r.Task} →
            </button>
          )}
        </>
      ),
    },
  ];
  return (
    <>
      <div className="u6-metric-grid">
        {group("收入与成本", [
          ["消费收入", money(s.IncomeFen)],
          ["实际成本", money(s.CostFen)],
          ["估算毛利", money(s.GrossFen)],
          ["调用", s.Calls + " 次"],
        ])}
        {s.WalletIncluded ? (
          group("收款与余额", [
            ["实收", money(s.ReceivedFen)],
            ["现金退款", money(s.RefundFen)],
            ["赠金", money(s.GiftFen)],
            ["赠送积分", pts(s.GiftMicros)],
            ["未消耗积分", pts(s.Available + s.Frozen)],
            ["可用积分", pts(s.Available)],
            ["冻结积分", pts(s.Frozen)],
          ])
        ) : (
          <Card padding="md" title="收款与余额" className="u6-metrics">
            <p className="hh-muted">应用或模型筛选下不分摊账户级收款、现金退款、赠送及余额。清空应用 ID 与模型 ID 即可查看。</p>
          </Card>
        )}
        {group("积分对账", [
          ["实扣积分", pts(s.Charged)],
          ["退分", pts(s.Returned)],
          ["净消耗积分", pts(s.NetMicros)],
          ["异常", s.Issues + " 笔"],
          ["已核收入", money(s.KnownIncomeFen)],
          ["未核收入", s.MissingIncome + " 笔"],
          ["已核成本", money(s.KnownCostFen)],
          ["未核成本", s.MissingCost + " 笔"],
        ])}
      </div>
      <Card padding="none" title="收支明细" subtitle={`${page} / ${pages} · 共 ${s.Total} 条`}>
        <Table
          columns={columns}
          rows={s.Rows}
          rowKey={(r: any, i) => (r.Ledger || r.Order || r.Receipt || "") + i}
          minWidth={1080}
          aria-label="收支明细"
          empty={<EmptyState size="sm" icon={<ChartLine />} title="这段时间没有匹配记录" reason="收款、赠送、调用和退款都会逐条列在这里。换一个日期范围，或清空用户、应用、模型条件再查。" actions={<span className="hh-muted">{q.from} 至 {q.to}</span>} />}
        />
        <div className="adm-pager">
          <Button size="sm" variant="ghost" disabled={page === 1} onClick={() => read(page - 1)}>
            上一页
          </Button>
          <span>
            {page} / {pages} · 共 {s.Total} 条
          </span>
          <Button size="sm" variant="ghost" disabled={page >= pages} onClick={() => read(page + 1)}>
            下一页
          </Button>
        </div>
      </Card>
    </>
  );
}

function Ledger({ q }: { q: Filters }) {
  const toast = useToast();
  const [x, setX] = useState({ search: "", featureId: "", skillId: "" });
  const [page, setPage] = useState(1);
  const [d, setD] = useState<any>(null);
  const [info, setInfo] = useState("");
  const ticket = useRef(0);
  useEffect(() => {
    ticket.current++;
    setD(null);
    setInfo("");
  }, [q]);
  const build = (n: number) => {
    const ps = params(q);
    for (const [k, v] of Object.entries(x)) ps.set(k, v.trim());
    ps.set("view", "ledger");
    ps.set("page", String(n));
    return ps;
  };
  const read = async (n: number) => {
    const t = ++ticket.current;
    setInfo("正在读取账单…");
    try {
      const data = await request<any>("/api/v1/webmaster/business-report?" + build(n));
      if (t !== ticket.current) return;
      setD({ ...data, Rows: data.Rows || [] });
      setPage(n);
      const wallet = q.appId || q.model || x.featureId || x.skillId ? "" : ` · 可用 ${pts(data.Available)} · 冻结 ${pts(data.Frozen)}`;
      setInfo(
        `第 ${n} 页，共 ${data.Total} 条 · 实收 ${ledgerMoney(data.ReceivedFen)} · 退款 ${ledgerMoney(data.RefundFen)} · 付费积分 ${pts(data.PaidMicros)} · 赠送 ${pts(data.GiftMicros)} · 消费 ${pts(data.Charged)} · 退分 ${pts(data.Returned)}${wallet} · 历史实收 ${ledgerMoney(data.LifetimeReceivedFen)} · 历史退款 ${ledgerMoney(data.LifetimeRefundFen)} · 历史净消费 ${pts(data.LifetimeNetMicros)}`,
      );
    } catch (e) {
      if (t === ticket.current) {
        setD(null);
        setInfo((e as Error).message);
      }
    }
  };
  const exportCsv = async () => {
    const ps = build(1);
    try {
      await download("/api/v1/webmaster/business-report?" + ps + "&format=csv", undefined, `ledger-${q.from}-${q.to}.csv`);
      setInfo("已生成全部匹配流水");
    } catch (e) {
      toast.show({ tone: "danger", title: "导出失败", description: (e as Error).message });
    }
  };
  const columns: Column<any>[] = [
    ["时间与账号", (r: any) => [sh(r.At), r.Name, r.Account, r.User]],
    ["应用、功能与 Skill", (r: any) => [r.App, r.Feature, r.Skill]],
    ["任务与模型", (r: any) => [r.Task, ...(r.Models || [])]],
    ["进度与结果", (r: any) => [r.Result, r.Task && `${r.Done}/${r.Total} · ${r.ElapsedMs} ms`]],
    ["开始与结束", (r: any) => [sh(r.StartMs), sh(r.EndMs)]],
    ["积分变动", (r: any) => [KINDS[r.Kind] || r.Kind, pts(r.AfterMicros - r.BeforeMicros), r.Charged && "消费 " + pts(r.Charged)]],
    ["可用与冻结", (r: any) => [pts(r.BeforeMicros) + " → " + pts(r.AfterMicros), pts(r.FrozenBefore) + " → " + pts(r.FrozenAfter)]],
    ["实收与退款", (r: any) => [ledgerMoney(r.ReceivedFen), ledgerMoney(r.RefundFen)]],
    ["成本与利润", (r: any) => [ledgerMoney(r.CostFen), ledgerMoney(r.ProfitFen)]],
    ["经办与备注", (r: any) => [r.Operator, r.Remark, r.Issue]],
    ["流水与原单", (r: any) => [r.Ledger, r.Source, r.Order, r.Reservation]],
  ].map(([title, fn], i) => ({
    key: String(i),
    title: title as string,
    render: (r: any) =>
      (fn as (r: any) => unknown[])(r)
        .filter(Boolean)
        .map((v, j) => <div key={j}>{String(v)}</div>),
  }));
  return (
    <Card padding="md" title="积分流水与账单导出" icon={<FileSpreadsheet />} subtitle="沿用上方日期、用户 ID、应用和模型。余额为当前值，按功能、应用或模型筛选时不显示。成本与利润仅列已核账金额。">
      <form
        className="u6-filters"
        onSubmit={(e) => {
          e.preventDefault();
          read(1);
        }}
      >
        {(
          [
            ["search", "用户名、昵称或账号", ""],
            ["featureId", "功能 ID", "cut.copywrite"],
            ["skillId", "Skill ID", ""],
          ] as const
        ).map(([k, label, ph]) => (
          <label key={k} className="u6-field">
            <span>{label}</span>
            <Input value={x[k]} placeholder={ph} onChange={(e) => setX({ ...x, [k]: e.target.value })} />
          </label>
        ))}
        <Button type="submit" variant="secondary" icon={<Search />}>
          查询流水
        </Button>
        <Button variant="ghost" icon={<Download />} onClick={exportCsv}>
          导出全部匹配 CSV
        </Button>
      </form>
      {info && (
        <p className={d || info.startsWith("正在") || info.startsWith("已生成") ? "hh-muted u6-mt" : "adm-error u6-mt"} aria-live="polite">
          {info}
        </p>
      )}
      {d && (
        <>
          <Table columns={columns} rows={d.Rows} rowKey={(r: any, i) => (r.Ledger || "") + i} minWidth={1400} dense aria-label="积分流水" empty={<p className="hh-muted u6-pad">没有匹配的流水，换一个条件再查。</p>} />
          <div className="adm-pager">
            <Button size="sm" variant="ghost" disabled={page <= 1} onClick={() => read(page - 1)}>
              上一页
            </Button>
            <Chip size="sm">第 {page} 页</Chip>
            <Button size="sm" variant="ghost" disabled={page * 50 >= d.Total} onClick={() => read(page + 1)}>
              下一页
            </Button>
          </div>
        </>
      )}
    </Card>
  );
}
