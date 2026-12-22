/* 订单抽屉：实付 / 赠送剩余、全链路时间线、扣费时的价格快照、余额核对，以及核实、退款、调整、打印。
 * 数据（全部现有接口，只读）：
 *  - recharge/finance?number=<订单号>：订单行、入账流水、退款与扣回流水
 *  - recharge/reviews：人工单的申报与核实记录（核实人、收款方式、流水号）
 *  - wallet/changes?userId=：钱包（paidMicros / giftMicros、对账）与可退原流水
 *  - cut-orders?userId= 与 cut-orders?id=：入账后的扣费任务（冻结 / 结算 / 退回）与价格快照
 *  - recharge/finance?user=&kind=ledger：入账后的人工调整与退分
 */
import { useCallback, useEffect, useMemo, useState } from "react";
import { AlertTriangle, ArrowRight, Copy, Printer, ReceiptText, RefreshCw, RotateCcw, SlidersHorizontal, Zap } from "lucide-react";
import { Avatar, Button, Card, Chip, Drawer, EmptyState, IconButton, Progress, Table, Timeline, type TimelineEvent } from "@hh/ui";
import { api, finance } from "@/api/endpoints";
import type { AdminWallet, CutOrder, CutOrderDetail, FinanceRow, ManualReview, RechargeOrder, RefundSource } from "@/api/types";
import { cutOutcome, isManual, isOrderRow, KIND_LABEL, rowChannel, rowStatus, signedPoints } from "@/lib/billing";
import { channelName, copy, fmtTime, points, yuan } from "@/lib/format";
import { displayName, useApp } from "@/store/app";
import { ReviewDialog } from "@/components/ReviewDialog";
import { WalletChangeDialog } from "@/components/WalletChangeDialog";

interface Bundle {
  row: FinanceRow;
  related: FinanceRow[];
  queue?: { order: RechargeOrder; review?: ManualReview | null };
  actorName: string;
  wallet: AdminWallet | null;
  sources: RefundSource[];
  tasks: CutOrder[];
  names: Record<string, string>;
  details: Record<string, CutOrderDetail | null>;
  adjustments: FinanceRow[];
}

const AFTER_TYPES = new Set(["adjustment", "points_refund", "promotion", "membership_gift", "support_compensation"]);

async function loadBundle(orderId: string): Promise<Bundle> {
  const res = await api.finance({ number: orderId });
  const row = res.Rows.find((r) => r.OrderID === orderId && isOrderRow(r)) || res.Rows.find((r) => (r.Merchant === orderId || r.OrderID === orderId) && isOrderRow(r));
  if (!row) throw new Error("没有找到这笔订单：订单号可能有误，或订单已被清理");
  const related = res.Rows.filter((r) => r !== row && r.OrderID === row.OrderID);
  const credit = row.Status === "credited" ? row.At : "9999";
  const [queue, src, cut, ledger] = await Promise.all([
    api.reviews().catch(() => null),
    finance.walletSources(row.UserID).catch(() => null),
    finance.cutOrders(row.UserID).catch(() => null),
    api.finance({ user: row.UserID, kind: "ledger" }).catch(() => null),
  ]);
  const tasks = (cut?.rows || []).filter((t) => t.at >= credit).sort((a, b) => a.at.localeCompare(b.at));
  const details: Record<string, CutOrderDetail | null> = {};
  await Promise.all(
    tasks.slice(0, 6).map((t) =>
      finance
        .cutOrder(t.orderId, t.userId)
        .then((d) => (details[t.orderId] = d))
        .catch(() => (details[t.orderId] = null)),
    ),
  );
  return {
    row,
    related,
    queue: queue?.items.find((x) => x.order.id === row.OrderID),
    actorName: queue?.actorName || "",
    wallet: src?.wallet || null,
    sources: src?.sources || [],
    tasks,
    names: cut?.names || {},
    details,
    adjustments: (ledger?.Rows || []).filter((r) => AFTER_TYPES.has(r.Status) && r.At >= credit && r.OrderID !== row.OrderID),
  };
}

export function OrderDrawer() {
  const { orderId, openOrder, openTask, users, loadUsers, go, financeRev } = useApp();
  const [data, setData] = useState<Bundle | null>(null);
  const [error, setError] = useState("");
  const [dialog, setDialog] = useState<"" | "review" | "refund" | "adjust">("");
  const orderKey = orderId;

  const load = useCallback(async () => {
    if (!orderId) return;
    setError("");
    try {
      await loadUsers().catch(() => undefined);
      setData(await loadBundle(orderId));
    } catch (e) {
      setError((e as Error).message);
    }
  }, [orderId, loadUsers]);
  // 换单时清空；财务数据变动（financeRev）时保留旧数据原地刷新，避免打开中的确认框被卸载
  useEffect(() => {
    setData(null);
  }, [orderKey]);
  useEffect(() => {
    load();
  }, [load, financeRev]);

  const user = useMemo(() => (users || []).find((u) => u.id === data?.row.UserID), [users, data]);
  if (!orderId) return null;
  // 任务抽屉叠在上面时，Esc 只关上层（两个抽屉都监听 Esc）
  const close = () => !useApp.getState().task && openOrder(undefined);
  const r = data?.row;
  const l = r?.Ledger;
  const giftIn = l?.giftMicros || data?.queue?.order.giftMicros || 0;
  const grantIn = l?.deltaMicros || data?.queue?.order.grantMicros || 0;
  const st = r ? rowStatus(r) : null;
  const refundSource = data && l ? data.sources.find((s) => s.ledgerId === l.id) : undefined;
  const credited = r?.Status === "credited" && !r.Issue;
  const name = displayName(user) || r?.UserID || "";
  const userLabel = user ? `${displayName(user)} · @${user.username}` : r?.UserID || "";

  return (
    <>
      <Drawer
        open
        onClose={close}
        width={600}
        className="adm-order"
        eyebrow={
          <span className="adm-order__no">
            {r?.Merchant || orderId}
            <IconButton size="sm" variant="ghost" label="复制订单号" icon={<Copy />} onClick={() => copy(r?.Merchant || orderId)} />
          </span>
        }
        title={r ? `${yuan(r.AmountFen, true)} · ${r.Product || "订单"}` : "正在读取订单…"}
        titleExtra={st && <Chip tone={st.tone}>{st.label}</Chip>}
        description={
          r && (
            <span className="adm-order__user">
              <Avatar name={name} size={24} tone="info" />
              <b>{name}</b>
              <small>
                {user ? `@${user.username} · ${user.tierName}${user.daysLeft > 0 ? ` · 剩 ${user.daysLeft} 天` : ""}` : r.UserID}
              </small>
              <Button
                size="sm"
                variant="ghost"
                iconRight={<ArrowRight />}
                onClick={() => {
                  close();
                  go("users", r.UserID);
                }}
              >
                用户详情
              </Button>
            </span>
          )
        }
        footer={
          r && (
            <>
              <Button variant="secondary" icon={<Printer />} onClick={() => window.print()}>
                打印回执
              </Button>
              <Button variant="secondary" icon={<SlidersHorizontal />} onClick={() => setDialog("adjust")}>
                调整积分
              </Button>
              <span className="adm-spacer" />
              {r.Status === "pending_review" && data?.queue && !data.queue.review ? (
                <Button variant="primary" icon={<ReceiptText />} onClick={() => setDialog("review")}>
                  核实到账
                </Button>
              ) : (
                <Button variant="danger" icon={<RotateCcw />} disabled={!credited} title={credited ? undefined : "只有已到账的订单可以退款"} onClick={() => setDialog("refund")}>
                  退款…
                </Button>
              )}
            </>
          )
        }
      >
        {error ? (
          <EmptyState
            icon={<AlertTriangle />}
            tone="danger"
            title="订单读取失败"
            reason={error}
            actions={
              <Button variant="secondary" icon={<RefreshCw />} onClick={load}>
                重试
              </Button>
            }
          />
        ) : !data || !r ? (
          <div className="adm-loading">正在读取订单、流水和扣费任务…</div>
        ) : (
          <div className="adm-order__body">
            <div className="adm-order__buckets">
              <Bucket tone="accent" label="实付积分 · 剩余" value={data.wallet?.paidMicros} of={credited ? grantIn - giftIn : 0} ofLabel="本单实付" />
              <Bucket tone="success" label="赠送积分 · 剩余" value={data.wallet?.giftMicros} of={credited ? giftIn : 0} ofLabel="本单赠送" />
            </div>
            <p className="adm-drawer__note">
              剩余按钱包整体计算（含该用户其他订单）：实付＝有实收支撑的积分，赠送＝加赠、会员发放、活动与补偿。
              {data.wallet?.unattributedMicros ? ` 另有 ${points(data.wallet.unattributedMicros)} 积分是旧数据，无法区分来源。` : ""}
            </p>

            <h3 className="adm-subtitle">全链路</h3>
            <Timeline events={chain(data, openTask, (id) => {
              const u = (users || []).find((x) => x.id === id);
              return u ? `${displayName(u).replace(/\s*\(.*\)$/, "")}（@${u.username}）` : id;
            })} />

            <h3 className="adm-subtitle">
              扣费时的价格快照 <small>每笔扣费按任务确认时的已发布版本计价</small>
            </h3>
            <Snapshots data={data} />

            <Reconcile wallet={data.wallet} />

            <h3 className="adm-subtitle">订单信息</h3>
            <div className="adm-kv">
              <Kv k="商品">
                {r.Product} {r.ProductKind && <Chip size="sm">{KIND_LABEL[r.ProductKind] || r.ProductKind}</Chip>}
              </Kv>
              <Kv k="渠道">{rowChannel(r)}</Kv>
              <Kv k="订单号 / 内部编号">
                <span className="hh-mono">
                  {r.Merchant} · {r.OrderID}
                </span>
              </Kv>
              {r.Trade && (
                <Kv k="外部流水号">
                  <span className="hh-mono">{r.Trade}</span>
                </Kv>
              )}
              <Kv k="订单额 / 实收">
                {yuan(r.AmountFen, true)} / {yuan(l?.receivedFen || 0, true)}
                {r.Channel === "local_sandbox" && "（沙盒订单不计实收）"}
              </Kv>
            </div>
          </div>
        )}
      </Drawer>
      {data && r && (
        <>
          <ReviewDialog open={dialog === "review"} onClose={() => setDialog("")} order={data.queue?.order} />
          <WalletChangeDialog
            open={dialog === "refund"}
            onClose={() => setDialog("")}
            userId={r.UserID}
            userLabel={userLabel}
            kind={refundSource?.cashFen ? "cash_refund" : "order_reversal"}
            kinds={["cash_refund", "order_reversal"]}
            sourceLedgerId={refundSource?.ledgerId}
          />
          <WalletChangeDialog open={dialog === "adjust"} onClose={() => setDialog("")} userId={r.UserID} userLabel={userLabel} kind="adjustment" kinds={["adjustment", "promotion", "support_compensation", "points_refund"]} />
        </>
      )}
    </>
  );
}

function Bucket({ tone, label, value, of, ofLabel }: { tone: "accent" | "success"; label: string; value?: number; of: number; ofLabel: string }) {
  return (
    <div className={"adm-obucket is-" + tone}>
      <small>{label}</small>
      <b>
        {value == null ? "…" : points(value)}
        <span> / {ofLabel} {points(of)}</span>
      </b>
      <Progress size="sm" tone={tone} value={of > 0 && value != null ? Math.min(100, (value / of) * 100) : 0} />
    </div>
  );
}

function Kv({ k, children }: { k: string; children: React.ReactNode }) {
  return (
    <div className="adm-kv__row">
      <span>{k}</span>
      <b>{children}</b>
    </div>
  );
}

function chain(d: Bundle, openTask: (t?: { id: string; userId?: string }) => void, nameOf: (id: string) => string): TimelineEvent[] {
  const r = d.row;
  const l = r.Ledger;
  const q = d.queue;
  const ev: TimelineEvent[] = [];
  const created = q?.order.createdAt;
  ev.push({
    key: "create",
    tone: "success",
    title: "用户下单",
    refs: [r.Merchant || r.OrderID],
    meta: `${created ? fmtTime(created) + " · " : ""}${r.Product} · ${isManual(r) ? "人工转账" : rowChannel(r)}`,
  });
  if (q?.order.reportedAt) ev.push({ key: "report", tone: "success", title: "用户申报已转账", meta: fmtTime(q.order.reportedAt) + " · 申报不入账，等待站长核实" });
  const rv = q?.review;
  if (r.Status === "pending_review" && !rv) {
    ev.push({ key: "wait", tone: "warning", icon: <ReceiptText />, title: "等待核实到账", meta: "核对收款账户里确有这笔后再入账；截图不能作为到账依据" });
  } else if (rv?.action === "reject") {
    ev.push({ key: "reject", tone: "danger", title: "已驳回申报", meta: `${fmtTime(rv.reviewedAt)} · ${rv.reason}` });
  } else if (rv) {
    ev.push({
      key: "review",
      tone: "success",
      title: rv.action === "direct" ? "管理员补单入账" : "管理员核实到账",
      refs: [`${channelName(rv.channel)} ${rv.tradeNo}`],
      meta: `${fmtTime(rv.reviewedAt)} · ${nameOf(rv.actorId)} 核对实收 ${yuan(rv.receivedFen, true)}，到账 ${fmtTime(rv.receivedAt)}${rv.reason ? " · 备注 " + rv.reason : ""} · 同一笔仅入账一次`,
    });
  } else if (r.Status === "credited") {
    ev.push({ key: "paid", tone: "success", title: r.Channel === "local_sandbox" ? "沙盒确认到账" : "支付回调到账", refs: r.Trade ? [r.Trade] : undefined, meta: fmtTime(r.At) + (r.Channel === "local_sandbox" ? " · 沙盒订单不计实收" : " · 验签通过") });
  }
  if (l) {
    const gift = l.giftMicros || 0;
    const after = (l.subAfterMicros || 0) + (l.topupAfterMicros || 0);
    ev.push({
      key: "ledger",
      tone: "success",
      title: `入账 +${points(l.deltaMicros - gift)} 实付 · +${points(gift)} 赠送`,
      refs: [l.id],
      meta: `${fmtTime(l.createdAt)} · 可用余额 ${points(after - l.deltaMicros)} → ${points(after)} · 钱包同步到剪辑与工具箱`,
    });
  }
  type Item = { at: string; e: TimelineEvent };
  const later: Item[] = [];
  for (const t of d.tasks) {
    const o = cutOutcome(t.bill.outcome);
    const nm = d.names[t.hash] || d.details[t.orderId]?.snapshot?.name || t.featureId;
    const back = t.bill.releasedMicros + t.returned;
    const failed = t.bill.outcome && t.bill.outcome !== "applied";
    later.push({
      at: t.at,
      e: {
        key: "task-" + t.orderId,
        tone: failed ? "danger" : t.bill.ledgerId ? "accent" : "warning",
        icon: failed ? <RotateCcw /> : <Zap />,
        title: (
          <button type="button" className="adm-linkbtn" onClick={() => openTask({ id: t.orderId, userId: t.userId })}>
            花花剪辑 · {nm} {failed ? `退回 +${points(back)}` : `−${points(t.bill.chargedMicros - t.returned)}`}
          </button>
        ),
        refs: [t.taskId],
        meta: `${fmtTime(t.at)} · 冻结 ${points(t.price)} → ${t.bill.ledgerId ? `${o.label}，实扣 ${points(t.bill.chargedMicros)}，退回 ${points(back)}` : "执行中，尚未结算"}${t.runtimeMode === "test" ? " · 管理员测试不计费" : ""}`,
      },
    });
  }
  for (const a of d.adjustments) {
    const s = rowStatus(a);
    const delta = a.Ledger?.deltaMicros || 0;
    later.push({ at: a.At, e: { key: "adj-" + (a.Ledger?.id || a.At), tone: delta < 0 ? "accent" : "info", icon: <SlidersHorizontal />, title: `${s.label} ${signedPoints(delta)}`, refs: a.Ledger ? [a.Ledger.id] : undefined, meta: `${fmtTime(a.At)} · ${a.Ledger?.note || ""}` } });
  }
  for (const x of d.related) {
    if (x.Status !== "cash_refund" && x.Status !== "order_reversal") continue;
    const xl = x.Ledger;
    later.push({
      at: x.At,
      e: {
        key: "ref-" + (xl?.id || x.At),
        tone: "danger",
        title: x.Status === "cash_refund" ? `现金退款 ${yuan(xl?.refundFen || 0, true)}` : `扣回原充值积分 ${signedPoints(xl?.deltaMicros || 0)}`,
        refs: xl ? [xl.id] : undefined,
        meta: `${fmtTime(x.At)} · ${xl?.note || ""}`,
      },
    });
  }
  later.sort((a, b) => a.at.localeCompare(b.at));
  return [...ev, ...later.map((x) => x.e)];
}

function Snapshots({ data }: { data: Bundle }) {
  const rows = data.tasks.slice(0, 6).flatMap((t) => {
    const d = data.details[t.orderId];
    const s = d?.snapshot;
    if (!s) return [{ key: t.orderId, feature: data.names[t.hash] || t.featureId, price: "原快照缺失或校验未通过", plan: "", charged: t.bill.chargedMicros, task: t }];
    return s.steps.map((st, i) => ({
      key: t.orderId + i,
      feature: (i ? "" : s.name + " · ") + st.feature,
      price: `${points(st.rate)} 积分 / ${st.unit} × ${(st.quantity / 1e6).toLocaleString("zh-CN")}${st.ruleRevision != null ? ` · 价格 v${st.ruleRevision}` : ""}`,
      plan: `${s.plan.id}@v${s.plan.version} · 发布 r${s.revision}`,
      charged: i === s.steps.length - 1 ? t.bill.chargedMicros : -1,
      task: t,
    }));
  });
  if (!rows.length)
    return (
      <p className="adm-drawer__note">
        这笔入账之后，用户还没有花花剪辑的扣费任务。扣费后，这里会列出每笔任务确认时的单价、计价方式和方案版本。
      </p>
    );
  return (
    <Table
      aria-label="扣费时的价格快照"
      dense
      minWidth={480}
      rows={rows}
      rowKey={(x) => x.key}
      columns={[
        { key: "feature", title: "功能", render: (x) => x.feature },
        { key: "price", title: "计价", mono: true, render: (x) => x.price },
        { key: "plan", title: "方案版本", mono: true, render: (x) => x.plan },
        { key: "charged", title: "实扣", align: "right", mono: true, render: (x) => (x.charged >= 0 ? points(x.charged) : "") },
      ]}
    />
  );
}

function Reconcile({ wallet }: { wallet: AdminWallet | null }) {
  if (!wallet) return <p className="adm-drawer__note">钱包尚未建立，无法做余额核对。</p>;
  const avail = wallet.subscriptionMicros + wallet.topupMicros;
  const split = wallet.paidMicros + wallet.giftMicros + (wallet.unattributedMicros || 0);
  const rec = wallet.reconciliation;
  const issues = (rec?.issues || []) as string[];
  const ok = split === avail && !issues.length;
  return (
    <Card inset padding="sm" className={"adm-reconcile" + (ok ? "" : " is-bad")}>
      <p>
        余额核对：实付 {points(wallet.paidMicros)} + 赠送 {points(wallet.giftMicros)}
        {wallet.unattributedMicros ? ` + 未区分 ${points(wallet.unattributedMicros)}` : ""} = {points(split)}，钱包可用 {points(avail)}（会员与赠送桶 {points(wallet.subscriptionMicros)} + 充值桶 {points(wallet.topupMicros)}）
        {split === avail ? " ✓" : " ✗"}
      </p>
      <p>
        账本逐笔衔接：期初 {points((rec?.opening.subscriptionMicros || 0) + (rec?.opening.topupMicros || 0))} → 当前 {points((rec?.closing.subscriptionMicros || 0) + (rec?.closing.topupMicros || 0))}，冻结 {points(wallet.reservedMicros)}
        {issues.length ? ` · ✗ ${issues.length} 处不一致：${issues.slice(0, 3).join("、")}` : " · ✓ 与账本一致"}
      </p>
    </Card>
  );
}
