/* 积分变动：赠分、调整、退分、扣回原充值、登记现金退款。
 * 接口：POST /api/v1/webmaster/wallet/changes（与旧版「积分流水 · 手动变动」相同的请求体），审计由后端 WalletDiff 写入。
 * 两步：填写 → 确认（显示变动前后），同一次提交重试沿用同一个 requestId，后端去重。
 */
import { useEffect, useMemo, useRef, useState } from "react";
import { AlertTriangle, CheckCircle2 } from "lucide-react";
import { Button, Dialog, Field, Input, Select, useToast } from "@hh/ui";
import { finance, operationId } from "@/api/endpoints";
import type { RefundSource, WalletChangeInput, WalletKind, WalletRecord } from "@/api/types";
import { parseFen, parseMicros, signedPoints } from "@/lib/billing";
import { points, yuan } from "@/lib/format";
import { useApp } from "@/store/app";

export const WALLET_KINDS: { value: WalletKind; label: string; hint: string }[] = [
  { value: "adjustment", label: "积分调整", hint: "正数增加、负数扣减；计入赠送桶，不算收入" },
  { value: "promotion", label: "活动赠分", hint: "计入赠送桶，不算收入" },
  { value: "membership_gift", label: "会员赠分", hint: "计入赠送桶，不算收入" },
  { value: "support_compensation", label: "客服补偿", hint: "计入赠送桶，不算收入" },
  { value: "points_refund", label: "消费退分", hint: "按原结算流水退回积分，最多退到原扣费额" },
  { value: "order_reversal", label: "扣回原充值积分", hint: "退款后把这笔充值剩余的积分扣回" },
  { value: "cash_refund", label: "登记人工现金退款", hint: "只登记已经转给用户的退款，不发起转账，也不扣回积分" },
];
const SOURCE_KEY: Partial<Record<WalletKind, keyof RefundSource>> = { points_refund: "returnMicros", order_reversal: "reclaimMicros", cash_refund: "cashFen" };

export interface WalletChangeProps {
  open: boolean;
  onClose: () => void;
  userId: string;
  userLabel: string;
  kind?: WalletKind;
  /** 预选原流水（订单抽屉里的退款） */
  sourceLedgerId?: string;
  /** 限定可选的种类（订单抽屉「退款」只给扣回与现金退款） */
  kinds?: WalletKind[];
  onDone?: (r: WalletRecord) => void;
}

export function WalletChangeDialog({ open, onClose, userId, userLabel, kind: initial = "adjustment", sourceLedgerId, kinds, onDone }: WalletChangeProps) {
  const toast = useToast();
  const bumpFinance = useApp((s) => s.bumpFinance);
  const [kind, setKind] = useState<WalletKind>(initial);
  const [sources, setSources] = useState<RefundSource[] | null>(null);
  const [source, setSource] = useState("");
  const [amount, setAmount] = useState("");
  const [refundNo, setRefundNo] = useState("");
  const [note, setNote] = useState("");
  const [step, setStep] = useState<"form" | "confirm" | "done">("form");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<{ record: WalletRecord; replay: boolean } | null>(null);
  const retry = useRef<{ sig: string; id: string } | null>(null);

  useEffect(() => {
    if (!open) return;
    setKind(initial);
    setSource(sourceLedgerId || "");
    setAmount("");
    setRefundNo("");
    setNote("");
    setStep("form");
    setError("");
    setResult(null);
    setSources(null);
    finance
      .walletSources(userId)
      .then((r) => setSources(r.sources))
      .catch((e) => {
        setSources([]);
        setError((e as Error).message);
      });
    // 只在打开时初始化：提交后外层刷新会改变 kind / sourceLedgerId，不能因此把「已登记」页重置成表单
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);

  const key = SOURCE_KEY[kind];
  const cash = kind === "cash_refund";
  const usable = useMemo(() => (key && sources ? sources.filter((s) => (s[key] as number) > 0) : []), [key, sources]);
  const picked = usable.find((s) => s.ledgerId === source);
  const options = (kinds ? WALLET_KINDS.filter((k) => kinds.includes(k.value)) : WALLET_KINDS).map((k) => ({ value: k.value, label: k.label, description: k.hint }));

  const build = (): WalletChangeInput | string => {
    if (!note.trim()) return "请填写变动原因（用户可见，最多 240 字）";
    const body: WalletChangeInput = { requestId: "", userId, kind, micros: 0, note: note.trim() };
    if (key) {
      if (!source) return "请选择对应的原流水";
      body.sourceLedgerId = source;
    }
    if (cash) {
      const fen = parseFen(amount);
      if (!fen) return "退款金额最多两位小数，且大于 0";
      if (picked && fen > picked.cashFen) return `超过这笔可退金额 ${yuan(picked.cashFen, true)}`;
      if (!refundNo.trim()) return "请填写人工退款凭证号（同一凭证号只能登记一次）";
      body.refundFen = fen;
      body.refundNo = refundNo.trim();
    } else {
      const m = parseMicros(amount, kind === "adjustment");
      if (!m) return kind === "adjustment" ? "积分最多六位小数，负数表示扣减，不能为 0" : "积分最多六位小数，且大于 0";
      if (picked && key && m > (picked[key] as number)) return `超过这笔可操作的 ${points(picked[key] as number)} 积分`;
      body.micros = m;
    }
    const sig = JSON.stringify(body);
    if (retry.current?.sig !== sig) retry.current = { sig, id: operationId() };
    body.requestId = retry.current.id;
    return body;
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
      const r = await finance.walletChange(b);
      retry.current = null;
      setResult(r);
      setStep("done");
      bumpFinance();
      onDone?.(r.record);
      toast.show({ tone: "success", title: r.replay ? "此前已处理，未重复记账" : "已登记", description: `${r.record.ledgerId} · 可用积分 ${avail(r.record.before)} → ${avail(r.record.after)}` });
    } catch (e) {
      setError((e as Error).message);
      setStep("form");
    } finally {
      setBusy(false);
    }
  };

  const label = WALLET_KINDS.find((k) => k.value === kind)?.label || kind;
  const amountText = cash ? (parseFen(amount) != null ? yuan(parseFen(amount)!, true) : amount) : parseMicros(amount, true) != null ? signedPoints(parseMicros(amount, true)!) + " 积分" : amount;

  return (
    <Dialog
      open={open}
      onClose={() => !busy && onClose()}
      width={480}
      title={step === "done" ? "已登记" : step === "confirm" ? `确认${label}` : cash ? "退款" : "调整积分"}
      description={userLabel}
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
            <Button variant={cash || kind === "order_reversal" ? "danger" : "primary"} loading={busy} onClick={submit}>
              确认{label}
            </Button>
          </>
        ) : (
          <>
            <Button variant="ghost" onClick={onClose}>
              取消
            </Button>
            <Button variant="primary" onClick={next} disabled={!sources}>
              下一步
            </Button>
          </>
        )
      }
    >
      {step === "done" && result ? (
        <div className="adm-confirm">
          <p className="adm-confirm__ok">
            <CheckCircle2 /> {result.replay ? "这笔此前已经处理过，本次没有重复记账。" : `${label}已写入账本，审计由后端记录。`}
          </p>
          <Ledgerline r={result.record} />
        </div>
      ) : step === "confirm" ? (
        <div className="adm-confirm">
          <p>
            对 <b>{userLabel}</b> 执行「{label}」<b className="hh-mono-num">{amountText}</b>
            {picked ? `，原流水：${picked.label}` : ""}。
          </p>
          <p className="adm-confirm__note">{WALLET_KINDS.find((k) => k.value === kind)?.hint}。确认后立即写入积分账本，不能撤销，只能再做一笔反向变动。</p>
          {cash && <p className="adm-confirm__note">退款金额不退积分。需要同时扣回剩余积分时，再做一笔「扣回原充值积分」。</p>}
          {error && (
            <p className="adm-error" role="alert">
              <AlertTriangle /> {error}
            </p>
          )}
        </div>
      ) : (
        <div className="adm-form">
          <Field label="变动类型">
            <Select<WalletKind>
              aria-label="变动类型"
              value={kind}
              onChange={(v) => {
                setKind(v);
                setAmount("");
                if (!sourceLedgerId) setSource("");
              }}
              options={options}
            />
          </Field>
          {key && (
            <Field label="原流水" hint={sources && !usable.length ? "这个用户没有可操作的原流水：只有已到账的订单和已结算的任务可以退。" : undefined}>
              <Select
                aria-label="原流水"
                value={source}
                onChange={setSource}
                placeholder={sources ? (usable.length ? "选择原流水" : "没有可操作的原流水") : "正在读取…"}
                disabled={!usable.length}
                options={usable.map((s) => ({
                  value: s.ledgerId,
                  label: s.label,
                  description: `剩余可${cash ? "退 " + yuan(s.cashFen, true) : "操作 " + points(s[key] as number) + " 积分"} · ${s.ledgerId}`,
                }))}
              />
            </Field>
          )}
          <Field label={cash ? "已退金额（元）" : "积分"} hint={kind === "adjustment" ? "负数表示扣减" : undefined}>
            <Input inputMode="decimal" mono value={amount} onChange={(e) => setAmount(e.target.value)} suffix={cash ? "元" : "积分"} placeholder={cash ? "按退款记录填写" : "例如 100"} />
          </Field>
          {cash && (
            <Field label="人工退款凭证号" hint="同一凭证号只能登记一次">
              <Input mono maxLength={128} value={refundNo} onChange={(e) => setRefundNo(e.target.value)} autoComplete="off" />
            </Field>
          )}
          <Field label="变动原因（用户可见）">
            <Input maxLength={240} value={note} onChange={(e) => setNote(e.target.value)} />
          </Field>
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

const avail = (b: { subscriptionMicros: number; topupMicros: number }) => points(b.subscriptionMicros + b.topupMicros);

/** 变动前后余额：可用 = 会员与赠送 + 充值；冻结单列 */
export function Ledgerline({ r }: { r: WalletRecord }) {
  const before = r.before.subscriptionMicros + r.before.topupMicros;
  const after = r.after.subscriptionMicros + r.after.topupMicros;
  // 扣回原充值积分按正数提交、记账为负数；现金退款不动积分（与后端 changeWalletLocked 相同）
  const delta = r.kind === "order_reversal" ? -r.micros : r.kind === "cash_refund" ? 0 : r.micros;
  return (
    <div className="adm-kv">
      <div className="adm-kv__row">
        <span>账本编号</span>
        <b className="hh-mono">{r.ledgerId}</b>
      </div>
      <div className="adm-kv__row">
        <span>可用积分</span>
        <b className="hh-mono-num">
          {points(before)} → {points(after)}（{signedPoints(after - before)}）
        </b>
      </div>
      <div className="adm-kv__row">
        <span>冻结</span>
        <b className="hh-mono-num">
          {points(r.before.reservedMicros)} → {points(r.after.reservedMicros)}
        </b>
      </div>
      {r.refundFen ? (
        <div className="adm-kv__row">
          <span>现金退款</span>
          <b className="hh-mono-num">
            {yuan(r.refundFen, true)} · 凭证 {r.refundNo}
          </b>
        </div>
      ) : null}
      <div className="adm-kv__row">
        <span>余额核对</span>
        <b>
          {points(before)} {delta >= 0 ? "+" : "−"} {points(Math.abs(delta))} = {points(before + delta)} {before + delta === after ? "✓ 与账本一致" : "✗ 与账本不一致，请到积分账本核对"}
        </b>
      </div>
    </div>
  );
}
