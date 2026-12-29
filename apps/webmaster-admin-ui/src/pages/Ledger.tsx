/* 积分账本：实付与赠送分开列，按人、订单、任务、时间互查；从任何一条流水跳到订单或任务抽屉。
 *  - 流水：GET business-report?view=ledger（财务明细，与旧版「积分流水与账单导出」同一接口），导出 CSV 用 format=csv
 *  - 剪辑结算与对账：GET / POST cut-billing（重试自动核对、填写说明后核销；与旧版相同）
 * 「100 积分追查」：按用户搜出流水 → 点订单号看入账（实付 / 赠送）→ 点任务号看冻结、结算、退回和当时价格。
 */
import { featureName } from "@/lib/features";
import { useCallback, useEffect, useMemo, useState } from "react";
import { AlertTriangle, ArrowDownLeft, ArrowUpRight, Download, Gift, RefreshCw, Scale, Search, Wallet, Zap } from "lucide-react";
import { Button, Card, Chip, DateRange, Dialog, EmptyState, Field, IconButton, Input, SearchInput, Seg, Stat, Table, useToast, type Column, type DateRangeValue } from "@hh/ui";
import { finance } from "@/api/endpoints";
import type { CutBillingRow, LedgerReport, LedgerRow } from "@/api/types";
import { useCutLock } from "@/components/CutLock";
import { PageHeader } from "@/components/PageHeader";
import { WalletChangeDialog } from "@/components/WalletChangeDialog";
import { UsageCard } from "@/pages/sound/Orders";
import { cutOutcome, ROW_STATUS, signedPoints } from "@/lib/billing";
import { addDays, bjDate, fmtTime, num, points, yuan } from "@/lib/format";
import { displayName, useApp } from "@/store/app";

type Bucket = "all" | "paid" | "gift" | "use" | "refund";
type Time = "7d" | "30d" | "90d" | "custom";
const MAX_PAGES = 20;

const KIND: Record<string, string> = { credited: "充值到账", ...Object.fromEntries(Object.entries(ROW_STATUS).map(([k, v]) => [k, v.label])) };
const USE = new Set(["reserve", "settle", "refund", "points_refund", "adjustment"]);
function inBucket(r: LedgerRow, b: Bucket) {
  if (b === "all") return true;
  if (b === "paid") return r.PaidMicros > 0 || r.ReceivedFen > 0 || r.Kind === "order_reversal" || r.Kind === "cash_refund";
  if (b === "gift") return r.GiftMicros > 0 || r.GiftFen > 0;
  if (b === "use") return USE.has(r.Kind);
  return r.Kind === "cash_refund" || r.Kind === "order_reversal" || r.Kind === "points_refund";
}

/** 声音设计有自己的订单页，不在剪辑消费订单里 */
const isSound = (r: LedgerRow) => r.Feature.startsWith("cut.sound.");

export function LedgerPage() {
  const { users, loadUsers, openOrder, openTask, goSub, financeRev } = useApp();
  const toast = useToast();
  const [time, setTime] = useState<Time>("30d");
  const [custom, setCustom] = useState<DateRangeValue>({ start: "", end: "" });
  const [who, setWho] = useState("");
  const [whoQ, setWhoQ] = useState("");
  const [no, setNo] = useState("");
  const [noQ, setNoQ] = useState("");
  const [bucket, setBucket] = useState<Bucket>("all");
  const [data, setData] = useState<LedgerReport | null>(null);
  const [rows, setRows] = useState<LedgerRow[] | null>(null);
  const [page, setPage] = useState(1);
  const [error, setError] = useState("");
  const [change, setChange] = useState(false);

  const range = useMemo(() => {
    const today = bjDate();
    if (time === "custom" && custom.start && custom.end) return { from: custom.start, to: custom.end };
    const n = time === "7d" ? 6 : time === "90d" ? 89 : 29;
    return { from: addDays(today, -n), to: today };
  }, [time, custom]);

  // 编号互查与分桶在前端过滤：先读满（最多 20 页 = 1000 条），否则按服务端分页
  const clientFilter = !!noQ || bucket !== "all";
  const load = useCallback(async () => {
    setError("");
    setRows(null);
    try {
      loadUsers().catch(() => undefined);
      const first = await finance.ledger({ ...range, search: whoQ || undefined, page: clientFilter ? 1 : page });
      setData(first);
      let all = first.Rows;
      if (clientFilter) {
        for (let p = 2; p <= MAX_PAGES && all.length < first.Total; p++) all = all.concat((await finance.ledger({ ...range, search: whoQ || undefined, page: p })).Rows);
        const key = noQ.toLowerCase();
        all = all.filter((r) => inBucket(r, bucket) && (!key || [r.Order, r.Ledger, r.Source, r.Reservation, r.Task].some((v) => (v || "").toLowerCase().includes(key))));
      }
      setRows(all);
    } catch (e) {
      setError((e as Error).message);
    }
  }, [range, whoQ, noQ, bucket, page, clientFilter, loadUsers]);
  useEffect(() => {
    load();
  }, [load, financeRev]);
  useEffect(() => setPage(1), [range, whoQ, noQ, bucket]);

  const byId = useMemo(() => new Map((users || []).map((u) => [u.id, u])), [users]);
  const target = useMemo(() => {
    if (!whoQ) return undefined;
    const k = whoQ.toLowerCase();
    return (users || []).find((u) => u.id === whoQ || u.username.toLowerCase() === k);
  }, [users, whoQ]);

  const cols: Column<LedgerRow>[] = [
    { key: "at", title: "时间", muted: true, render: (r) => fmtTime(r.At) },
    { key: "user", title: "用户", render: (r) => <span title={r.User}>{r.Name || displayName(byId.get(r.User)) || r.User}<small className="adm-cell-sub">@{r.Account || r.User}</small></span> },
    {
      key: "kind",
      title: "类型",
      render: (r) => (
        <>
          <Chip size="sm" tone={r.Issue ? "danger" : ROW_STATUS[r.Kind]?.tone || (r.Kind === "credited" ? "success" : "neutral")}>
            {r.Issue ? "异常" : KIND[r.Kind] || r.Kind}
          </Chip>
          {r.Feature && <small className="adm-cell-sub">{featureName(r.Feature)}</small>}
        </>
      ),
    },
    { key: "paid", title: "实付桶", align: "right", mono: true, render: (r) => (r.PaidMicros ? <span className="hh-text--accent">+{points(r.PaidMicros)}</span> : r.Kind === "order_reversal" ? <span className="hh-text--danger">{signedPoints(r.AfterMicros - r.BeforeMicros)}</span> : "") },
    { key: "gift", title: "赠送桶", align: "right", mono: true, render: (r) => (r.GiftMicros ? <span className="hh-text--success">+{points(r.GiftMicros)}</span> : "") },
    {
      key: "use",
      title: "消费 / 退回",
      align: "right",
      mono: true,
      render: (r) =>
        r.Charged ? (
          <span className="hh-text--danger">−{points(r.Charged)}</span>
        ) : r.Returned ? (
          <span className="hh-text--info">+{points(r.Returned)}</span>
        ) : r.Kind === "reserve" ? (
          <span className="hh-muted">冻结 {points(r.FrozenAfter - r.FrozenBefore)}</span>
        ) : r.Kind === "refund" ? (
          <span className="hh-text--info">解冻 {points(r.ReleasedMicros)}</span>
        ) : r.Kind === "adjustment" ? (
          signedPoints(r.AfterMicros - r.BeforeMicros)
        ) : (
          ""
        ),
    },
    { key: "bal", title: "可用 前 → 后", align: "right", mono: true, render: (r) => `${points(r.BeforeMicros)} → ${points(r.AfterMicros)}` },
    { key: "cash", title: "实收 / 退款", align: "right", mono: true, render: (r) => (r.ReceivedFen ? yuan(r.ReceivedFen, true) : r.RefundFen ? <span className="hh-text--danger">−{yuan(r.RefundFen, true)}</span> : "") },
    {
      key: "ref",
      title: "关联",
      render: (r) => (
        <span className="adm-refs">
          {r.Order && (
            <button type="button" className="adm-linkbtn hh-mono" onClick={(e) => (e.stopPropagation(), openOrder(r.Order))}>
              订单 {short(r.Order)}
            </button>
          )}
          {r.Reservation && isSound(r) ? (
            <button type="button" className="adm-linkbtn" onClick={(e) => (e.stopPropagation(), goSub("sound", "orders"))}>
              声音设计订单
            </button>
          ) : r.Reservation && (
            <button type="button" className="adm-linkbtn hh-mono" onClick={(e) => (e.stopPropagation(), openTask({ id: r.Reservation, userId: r.User }))}>
              任务 {short(r.Task || r.Reservation)}
            </button>
          )}
          <small className="hh-mono">{r.Ledger}</small>
        </span>
      ),
    },
    { key: "op", title: "经办 · 备注", render: (r) => [r.Operator && (displayName(byId.get(r.Operator)) || r.Operator), r.Remark, r.Issue].filter(Boolean).join(" · ") },
  ];

  const list = rows || [];
  const pages = clientFilter ? Math.max(1, Math.ceil(list.length / 50)) : Math.max(1, Math.ceil((data?.Total || 0) / 50));
  const shown = clientFilter ? list.slice((page - 1) * 50, page * 50) : list;

  return (
    <div className="adm-page">
      <PageHeader
        title="积分账本"
        subtitle="实付与赠送分开记 · 按人、订单、任务、时间互查，点订单号或任务号看全链路"
        actions={
          <>
            <Seg<Time>
              aria-label="时间范围"
              value={time}
              onChange={setTime}
              options={[
                { value: "7d", label: "近 7 天" },
                { value: "30d", label: "近 30 天" },
                { value: "90d", label: "近 90 天" },
                { value: "custom", label: "自定义" },
              ]}
            />
            {time === "custom" && <DateRange value={custom.start ? custom : undefined} onChange={setCustom} max={bjDate()} placeholder="选择起止日期" />}
            <Button
              variant="secondary"
              icon={<Download />}
              onClick={() => finance.exportLedger({ ...range, search: whoQ || undefined }).catch((e) => toast.show({ tone: "danger", title: "导出失败", description: (e as Error).message }))}
            >
              导出
            </Button>
            <IconButton label="刷新" icon={<RefreshCw />} variant="secondary" onClick={load} />
          </>
        }
      />
      <div className="adm-kpis">
        <Stat label="实付入账" icon={<Wallet />} value={data ? points(data.PaidMicros) : "…"} hint={data ? `实收 ${yuan(data.ReceivedFen, true)} · 退款 ${yuan(data.RefundFen, true)}` : "正在读取"} />
        <Stat label="赠送入账" icon={<Gift />} tone="success" value={data ? points(data.GiftMicros) : "…"} hint="加赠、会员发放、活动与补偿 · 不计入收入" />
        <Stat label="消费" icon={<Zap />} tone="info" value={data ? points(data.Charged) : "…"} hint={data ? `退回 ${points(data.Returned)} · 净消费 ${points(data.Charged - data.Returned)}` : "正在读取"} />
        <Stat
          label={whoQ ? "该用户当前余额" : "全站当前余额"}
          icon={<Scale />}
          tone="neutral"
          value={data ? points(data.Available) : "…"}
          hint={data ? `冻结中 ${points(data.Frozen)} · 历史净消费 ${points(data.LifetimeNetMicros)}` : "正在读取"}
        />
      </div>
      <div className="adm-toolbar">
        <SearchInput className="adm-toolbar__search" placeholder="用户：ID、账号或昵称" value={who} onChange={setWho} onSearch={(v) => setWhoQ(v.trim())} aria-label="按用户查" />
        <SearchInput className="adm-toolbar__search" placeholder="订单号、任务号、冻结单号、流水号" value={no} onChange={setNo} onSearch={(v) => setNoQ(v.trim())} aria-label="按编号查" />
        <div className="adm-scrollx">
          <Seg<Bucket>
            aria-label="分桶"
            value={bucket}
            onChange={setBucket}
            options={[
              { value: "all", label: "全部" },
              { value: "paid", label: "实付桶" },
              { value: "gift", label: "赠送桶" },
              { value: "use", label: "消费与调整" },
              { value: "refund", label: "退款与退分" },
            ]}
          />
        </div>
        {target && (
          <Button variant="secondary" size="sm" onClick={() => setChange(true)}>
            调整积分…
          </Button>
        )}
      </div>
      {whoQ && data && (
        <p className="adm-note">
          <Search /> 「{whoQ}」在所选时段：实付 +{points(data.PaidMicros)} · 赠送 +{points(data.GiftMicros)} · 消费 −{points(data.Charged)} · 退回 +{points(data.Returned)} · 当前可用 {points(data.Available)}。点任意一行的订单号或任务号，可以追到当时的价格和方案版本。
        </p>
      )}
      <Card padding="none">
        {error ? (
          <EmptyState
            icon={<AlertTriangle />}
            tone="danger"
            title="流水读取失败"
            reason={`${error}。日期范围最多跨度受后端限制，重试一次或缩小范围。`}
            actions={
              <Button variant="secondary" icon={<RefreshCw />} onClick={load}>
                重试
              </Button>
            }
          />
        ) : (
          <>
            <Table<LedgerRow>
              aria-label="积分流水"
              columns={cols}
              rows={shown}
              rowKey={(r, i) => (r.Ledger || r.Order || "") + r.Kind + i}
              loading={!rows}
              minWidth={1120}
              onRowClick={(r) => (isSound(r) ? goSub("sound", "orders") : r.Reservation ? openTask({ id: r.Reservation, userId: r.User }) : r.Order ? openOrder(r.Order) : undefined)}
              empty={
                <EmptyState
                  size="sm"
                  icon={<Wallet />}
                  title={noQ ? `没有与「${noQ}」相关的流水` : "所选时段没有流水"}
                  reason={noQ ? "订单号填内部编号（ord_ 开头），任务填任务号或冻结单号（res_ 开头）。订单的商户单号请到「订单与充值」搜。" : "换个时间范围，或清空用户筛选。充值到账、扣费、退回、赠送和调整都会记一条流水。"}
                  actions={
                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={() => {
                        setWho("");
                        setWhoQ("");
                        setNo("");
                        setNoQ("");
                        setBucket("all");
                        setTime("90d");
                      }}
                    >
                      清空筛选
                    </Button>
                  }
                />
              }
            />
            <div className="adm-pager">
              <span>共 {num(clientFilter ? list.length : data?.Total || 0)} 条</span>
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
      <UsageCard title="声音设计结算" links />
      <CutBilling />
      {target && <WalletChangeDialog open={change} onClose={() => setChange(false)} userId={target.id} userLabel={`${displayName(target)} · @${target.username}`} />}
    </div>
  );
}

const short = (s: string) => (s.length > 14 ? s.slice(0, 12) + "…" : s);

/* ---------------- 剪辑结算与对账 ---------------- */
function CutBilling() {
  const lock = useCutLock();
  const { users, openTask, financeRev, bumpFinance } = useApp();
  const toast = useToast();
  const [rows, setRows] = useState<CutBillingRow[] | null>(null);
  const [error, setError] = useState("");
  const [seg, setSeg] = useState<"open" | "cost" | "all">("open");
  const [resolve, setResolve] = useState<{ row: CutBillingRow; reason: string } | null>(null);
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);
  const load = useCallback(() => {
    setError("");
    finance
      .cutBilling()
      .then(setRows)
      .catch((e) => {
        setRows([]);
        setError((e as Error).message);
      });
  }, []);
  useEffect(load, [load, financeRev]);
  const open = (rows || []).filter((r) => r.issue === "anomaly");
  const cost = (rows || []).filter((r) => r.issue === "cost");
  const shown = seg === "open" ? open : seg === "cost" ? cost : rows || [];
  const name = (id: string) => displayName((users || []).find((u) => u.id === id)) || id;
  const act = async (row: CutBillingRow, action: "retry" | "resolve", reason: string, text = "") => {
    setBusy(true);
    try {
      await finance.cutBillingAction({ userId: row.userId, taskId: row.taskId, action, reason, note: text });
      toast.show({ tone: "success", title: action === "retry" ? "已重新核对" : "已核销" });
      setResolve(null);
      bumpFinance();
    } catch (e) {
      toast.show({ tone: "danger", title: "操作失败", description: (e as Error).message });
    } finally {
      setBusy(false);
    }
  };
  return (
    <Card
      padding="none"
      title="剪辑结算与对账"
      subtitle={rows ? `${rows.length} 个任务 · ${open.length} 个结算异常${lock ? " · 其他云端 AI 已关闭，历史账单只能查看" : ""}` : "正在读取"}
      actions={
        <Seg<"open" | "cost" | "all">
          size="sm"
          aria-label="结算筛选"
          value={seg}
          onChange={setSeg}
          options={[
            { value: "open", label: "待处理", count: open.length || undefined },
            { value: "cost", label: "只花了模型费用" },
            { value: "all", label: "全部任务" },
          ]}
        />
      }
    >
      <Table<CutBillingRow>
        aria-label="剪辑结算"
        rows={shown}
        rowKey={(r) => r.taskId}
        loading={!rows}
        minWidth={820}
        onRowClick={(r) => openTask({ id: r.reservationId, userId: r.userId })}
        columns={[
          { key: "who", title: "用户 · 功能", render: (r) => <span>{name(r.userId)}<small className="adm-cell-sub" title={r.featureId}>{featureName(r.featureId)} · {r.taskId}</small></span> },
          { key: "held", title: "冻结", mono: true, align: "right", render: (r) => points(r.held) },
          {
            key: "bill",
            title: "结算",
            render: (r) => {
              const o = cutOutcome(r.bill.ledgerId ? r.bill.outcome : "");
              return (
                <span>
                  <Chip size="sm" tone={o.tone}>
                    {o.label}
                  </Chip>{" "}
                  {r.bill.ledgerId && <small className="hh-mono-num">实扣 {points(r.bill.chargedMicros)} · 退回 {points(r.bill.releasedMicros)}</small>}
                  {r.testAccess && <small> · 管理员测试</small>}
                </span>
              );
            },
          },
          { key: "at", title: "确认时间", muted: true, render: (r) => fmtTime(r.confirmedAt) },
          {
            key: "review",
            title: "核对",
            render: (r) =>
              (r.reviews || []).map((v, i) =>
                v.handled ? (
                  <small key={i} className="adm-cell-sub">
                    {v.reason} · 已核销 {v.note}
                  </small>
                ) : (
                  <span key={i} className="adm-review" onClick={(e) => e.stopPropagation()}>
                    <small className={r.issue === "cost" ? "hh-muted" : "hh-text--danger"}>{v.reason}</small>
                    <Button size="sm" variant="ghost" icon={<ArrowDownLeft />} disabled={!!lock || busy} title={lock || undefined} onClick={() => act(r, "retry", v.reason)}>
                      重试
                    </Button>
                    <Button size="sm" variant="ghost" icon={<ArrowUpRight />} disabled={!!lock || busy || !r.bill.ledgerId} title={lock || (r.bill.ledgerId ? undefined : "须先完成结算才能核销")} onClick={() => (setNote(""), setResolve({ row: r, reason: v.reason }))}>
                      核销
                    </Button>
                  </span>
                ),
              ),
          },
        ]}
        empty={
          <EmptyState
            size="sm"
            icon={<Zap />}
            title={error ? "剪辑结算读取失败" : seg === "open" ? "没有结算异常的剪辑任务" : seg === "cost" ? "没有只花了模型费用的任务" : "还没有剪辑任务"}
            reason={error || (seg === "open" ? "冻结、结算、失败退回都对得上。积分退不回、扣不上或对不上账时，任务会排在这里等你处理。" : seg === "cost" ? "用户取消、停止或任务失败后，积分已退回、但调用过模型的任务会列在这里。" : "用户在花花剪辑发起 AI 任务后，冻结和结算记录会出现在这里。")}
            actions={
              <Button size="sm" variant="ghost" onClick={seg !== "all" ? () => setSeg("all") : load}>
                {seg !== "all" ? "看全部任务" : "刷新"}
              </Button>
            }
          />
        }
      />
      <Dialog
        open={!!resolve}
        onClose={() => !busy && setResolve(null)}
        title="核销结算差异"
        description={resolve ? `${name(resolve.row.userId)} · ${resolve.row.taskId} · ${resolve.reason}` : undefined}
        footer={
          <>
            <Button variant="ghost" onClick={() => setResolve(null)} disabled={busy}>
              取消
            </Button>
            <Button variant="primary" loading={busy} disabled={!note.trim()} onClick={() => resolve && act(resolve.row, "resolve", resolve.reason, note.trim())}>
              确认核销
            </Button>
          </>
        }
      >
        <Field label="核对说明" hint="最多 200 字，不要写用户素材或密钥；核销记录写入审计">
          <Input maxLength={200} value={note} onChange={(e) => setNote(e.target.value)} />
        </Field>
      </Dialog>
    </Card>
  );
}
