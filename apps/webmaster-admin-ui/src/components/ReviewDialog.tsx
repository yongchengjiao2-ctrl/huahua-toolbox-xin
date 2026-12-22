/* 核实到账 / 驳回申报 / 主动代充（补单）。
 * 接口：POST /api/v1/webmaster/recharge/reviews，请求体与旧版 openReview 完全相同；审计由后端 ReceiptDiff 写入。
 * 同一订单只入账一次：后端按订单号与外部流水号去重，重复提交返回 replay 或 409。
 */
import { useEffect, useMemo, useState } from "react";
import { AlertTriangle, CheckCircle2 } from "lucide-react";
import { Button, Checkbox, Dialog, Field, Input, Seg, Select, useToast } from "@hh/ui";
import { api, finance } from "@/api/endpoints";
import type { CatalogProduct, RechargeOrder, ReviewResult } from "@/api/types";
import { RECEIPT_CHANNELS, nowLocalInput, parseFen } from "@/lib/billing";
import { points, yuan } from "@/lib/format";
import { displayName, useApp } from "@/store/app";

export interface ReviewDialogProps {
  open: boolean;
  onClose: () => void;
  /** 待核实的订单；不传为「补单」（主动代充） */
  order?: RechargeOrder | null;
  onDone?: (r: ReviewResult) => void;
}

export function ReviewDialog({ open, onClose, order, onDone }: ReviewDialogProps) {
  const toast = useToast();
  const { users, loadUsers, bumpFinance } = useApp();
  const [action, setAction] = useState<"confirm" | "reject">("confirm");
  const [userId, setUserId] = useState("");
  const [productId, setProductId] = useState("");
  const [products, setProducts] = useState<CatalogProduct[]>([]);
  const [manualEnabled, setManualEnabled] = useState(true);
  const [channel, setChannel] = useState("");
  const [tradeNo, setTradeNo] = useState("");
  const [amount, setAmount] = useState("");
  const [at, setAt] = useState(nowLocalInput());
  const [note, setNote] = useState("");
  const [reason, setReason] = useState("");
  const [checked, setChecked] = useState(false);
  const [step, setStep] = useState<"form" | "confirm" | "done">("form");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<ReviewResult | null>(null);

  useEffect(() => {
    if (!open) return;
    setAction("confirm");
    setUserId("");
    setProductId("");
    setChannel("");
    setTradeNo("");
    setAmount("");
    setAt(nowLocalInput());
    setNote("");
    setReason("");
    setChecked(false);
    setStep("form");
    setError("");
    setResult(null);
    loadUsers().catch(() => undefined);
    api
      .catalog()
      .then((c) => {
        setProducts(c.products.filter((p) => p.enabled));
        setManualEnabled(!!c.settings.manualEnabled);
      })
      .catch(() => undefined);
  }, [open, loadUsers]);

  const product = products.find((p) => p.id === productId);
  const expected = order ? order.amountFen : product?.amountFen;
  const members = useMemo(() => (users || []).filter((u) => u.role !== "admin" && u.status === "active"), [users]);
  const target = order ? (users || []).find((u) => u.id === order.userId) : members.find((u) => u.id === userId);
  const who = target ? `${displayName(target)} · @${target.username}` : order?.userId || "";
  const direct = !order;
  const reject = !direct && action === "reject";

  const build = (): Record<string, unknown> | string => {
    if (reject) {
      if (!reason.trim()) return "请填写驳回原因（用户可见）";
      return { action: "reject", orderId: order!.id, reason: reason.trim() };
    }
    if (direct && (!userId || !product)) return "请选择代充账户和套餐";
    const fen = parseFen(amount);
    if (fen == null) return "请填写实收金额，最多两位小数";
    if (fen !== expected) return `实收 ${yuan(fen, true)} 与订单金额 ${yuan(expected || 0, true)} 不一致：金额不符时不要入账，先和用户核对`;
    const d = new Date(at);
    if (!channel || !tradeNo.trim() || !Number.isFinite(d.getTime())) return "请填写实际收款方式、外部流水号和到账时间";
    if (!checked) return "请先勾选「已核对收款账户明细」";
    return {
      action: direct ? "direct" : "confirm",
      ...(direct ? { userId, productId } : { orderId: order!.id }),
      channel,
      tradeNo: tradeNo.trim(),
      receivedFen: fen,
      receivedAt: d.toISOString(),
      reason: note.trim(),
    };
  };
  const next = () => {
    const b = build();
    if (typeof b === "string") return setError(b);
    setError("");
    setStep("confirm");
  };
  const submit = async () => {
    const b = build();
    if (typeof b === "string") return setError(b);
    setBusy(true);
    try {
      const r = await finance.review(b as never);
      setResult(r);
      setStep("done");
      bumpFinance();
      onDone?.(r);
      toast.show({ tone: r.replay ? "info" : "success", title: r.replay ? "此前已处理，未重复入账" : reject ? "已驳回" : "已入账 · " + r.order.merchantOrderNo });
    } catch (e) {
      setError((e as Error).message);
      setStep("form");
    } finally {
      setBusy(false);
    }
  };

  const title = direct ? "补单 · 主动代充" : reject ? "驳回申报" : "核实到账";
  const grant = order ? order.grantMicros || 0 : product ? ((product.points || 0) + (product.bonusPoints || 0)) * 1e6 : 0;
  const gift = order ? order.giftMicros || 0 : product ? (product.bonusPoints || 0) * 1e6 : 0;

  return (
    <Dialog
      open={open}
      onClose={() => !busy && onClose()}
      width={500}
      title={step === "done" ? (reject ? "已驳回" : "已入账") : title}
      description={order ? `${order.merchantOrderNo} · ${who}` : "人工收到款后，给用户补一笔订单并入账"}
      footer={
        step === "done" ? (
          <Button variant="secondary" onClick={onClose}>
            完成
          </Button>
        ) : step === "confirm" ? (
          <>
            <Button variant="ghost" onClick={() => setStep("form")} disabled={busy}>
              返回修改
            </Button>
            <Button variant={reject ? "danger" : "primary"} loading={busy} onClick={submit}>
              {reject ? "确认驳回" : "确认入账"}
            </Button>
          </>
        ) : (
          <>
            <Button variant="ghost" onClick={onClose}>
              取消
            </Button>
            <Button variant="primary" onClick={next} disabled={direct && !manualEnabled}>
              下一步
            </Button>
          </>
        )
      }
    >
      {step === "done" && result ? (
        <div className="adm-confirm">
          <p className="adm-confirm__ok">
            <CheckCircle2 />
            {result.replay ? "这笔此前已经处理过，本次没有重复入账。" : reject ? "已驳回，用户端会看到驳回原因。" : `已入账 ${points(result.order.grantMicros || 0)} 积分（其中赠送 ${points(result.order.giftMicros || 0)}），用户余额已同步。`}
          </p>
          <p className="adm-confirm__note">订单 {result.order.merchantOrderNo} · 状态 {result.order.status}。再次核实同一笔会被拒绝或按已处理返回，不会重复入账。</p>
        </div>
      ) : step === "confirm" ? (
        <div className="adm-confirm">
          {reject ? (
            <p>
              驳回 <b>{who}</b> 的申报 {order?.merchantOrderNo}。原因：{reason}
            </p>
          ) : (
            <>
              <p>
                给 <b>{who}</b> 入账 <b className="hh-mono-num">{yuan(expected || 0, true)}</b> · {points(grant - gift)} 积分 + 赠 {points(gift)}
              </p>
              <p className="adm-confirm__note">
                {RECEIPT_CHANNELS.find((c) => c.value === channel)?.label} · 流水号 {tradeNo} · 到账 {at.replace("T", " ")}。请以收款账户的实际到账记录为准，截图不能作为到账依据。同一外部流水号只能入账一次。
              </p>
            </>
          )}
          {error && (
            <p className="adm-error" role="alert">
              <AlertTriangle /> {error}
            </p>
          )}
        </div>
      ) : (
        <div className="adm-form">
          {direct && !manualEnabled && (
            <p className="adm-error" role="alert">
              <AlertTriangle /> 人工收款未开启，不能补单。先到「收款渠道 · 人工转账」开启。
            </p>
          )}
          {order && (
            <>
              <p className="adm-confirm__note">
                {order.productName} · 应收 <b>{yuan(order.amountFen, true)}</b> · 基础 {points((order.grantMicros || 0) - (order.giftMicros || 0))} 积分 · 赠送 {points(order.giftMicros || 0)} 积分
              </p>
              <Seg<"confirm" | "reject">
                aria-label="处理方式"
                value={action}
                onChange={setAction}
                options={[
                  { value: "confirm", label: "确认收款" },
                  { value: "reject", label: "驳回申报" },
                ]}
              />
            </>
          )}
          {direct && (
            <>
              <Field label="代充账户">
                <Select
                  aria-label="代充账户"
                  value={userId}
                  onChange={setUserId}
                  placeholder="选择账户"
                  options={members.map((u) => ({ value: u.id, label: `${displayName(u)} · @${u.username}`, description: u.id }))}
                />
              </Field>
              <Field label="充值套餐">
                <Select
                  aria-label="充值套餐"
                  value={productId}
                  onChange={setProductId}
                  placeholder="选择套餐"
                  options={products.map((p) => ({ value: p.id, label: `${p.name} · ${yuan(p.amountFen, true)}`, description: `${p.points} + 赠 ${p.bonusPoints || 0} 积分` }))}
                />
              </Field>
            </>
          )}
          {reject ? (
            <Field label="驳回原因（用户可见）">
              <Input maxLength={200} value={reason} onChange={(e) => setReason(e.target.value)} />
            </Field>
          ) : (
            <>
              <Field label="实际收款方式">
                <Select aria-label="实际收款方式" value={channel} onChange={setChannel} placeholder="选择" options={RECEIPT_CHANNELS} />
              </Field>
              <Field label="外部流水号" hint="收款账户里这笔的交易号；同一流水号只能入账一次">
                <Input mono maxLength={128} value={tradeNo} onChange={(e) => setTradeNo(e.target.value)} autoComplete="off" />
              </Field>
              <Field label="实收金额（元）">
                <Input mono inputMode="decimal" value={amount} onChange={(e) => setAmount(e.target.value)} placeholder={expected ? (expected / 100).toFixed(2) : "按收款记录填写"} suffix="元" />
              </Field>
              <Field label="实际到账时间（本机时间）">
                <Input type="datetime-local" step={1} value={at} onChange={(e) => setAt(e.target.value)} />
              </Field>
              <Field label="内部备注" extra="选填，仅财务可见">
                <Input maxLength={200} value={note} onChange={(e) => setNote(e.target.value)} autoComplete="off" />
              </Field>
              <Checkbox checked={checked} onChange={setChecked} label="已核对收款账户明细，确认到账" />
            </>
          )}
          {error && (
            <p className="adm-error" role="alert">
              <AlertTriangle /> {error}
            </p>
          )}
        </div>
      )}
    </Dialog>
  );
}
