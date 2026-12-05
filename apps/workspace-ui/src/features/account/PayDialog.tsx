import { useEffect, useRef, useState, type ReactNode } from "react";
import {
  AlertCircle,
  Check,
  CheckCircle2,
  Copy,
  CreditCard,
  ExternalLink,
  FlaskConical,
  QrCode,
  RefreshCw,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import { apiBase, authMediaUrl } from "@/core/conn";
import { clsx, copyText, fmtDateTime } from "@/core/format";
import { useSession } from "@/core/session";
import { useUi } from "@/core/ui-store";
import { Badge, Button, Dialog, KeyValue, Spinner, toast } from "@/ui";
import { confirmSandboxOrder, fen, orderStatus, providerLabel, type RechargeOrder } from "./commerce";
import s from "./account.module.css";

function resolvePaymentQrSrc(order: RechargeOrder | null): string {
  if (!order) return "";
  const qrContent = String(order.payCodeUrl || order.merchantOrderNo || "").trim();
  const qrSvg = typeof order.qrSvg === "string" ? order.qrSvg.trim() : "";
  const qrImageDataUrl = typeof order.qrImageDataUrl === "string" ? order.qrImageDataUrl.trim() : "";

  if (qrImageDataUrl && /^data:image\/(png|jpeg|webp|svg\+xml);/i.test(qrImageDataUrl)) {
    return qrImageDataUrl;
  }
  if (qrSvg && /<svg[\s>]/i.test(qrSvg)) {
    return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(qrSvg)}`;
  }
  if (qrContent) {
    return authMediaUrl(`/api/v1/payment/qr?text=${encodeURIComponent(qrContent)}`);
  }
  return "";
}

export function PayDialog() {
  const payOrder = useUi((st) => st.payOrder) as RechargeOrder | null;
  const closePay = useUi((st) => st.closePay);
  const membership = useSession((st) => st.membership);

  const [order, setOrder] = useState<RechargeOrder | null>(null);
  const [qrFailed, setQrFailed] = useState(false);
  const [checking, setChecking] = useState(false);
  const [confirmingSandbox, setConfirmingSandbox] = useState(false);
  const creditedNotifiedRef = useRef<string>("");

  // 打开或切换订单时同步状态
  useEffect(() => {
    setOrder(payOrder);
    setQrFailed(false);
    if (!payOrder) {
      creditedNotifiedRef.current = "";
    } else if (payOrder.status === "credited") {
      creditedNotifiedRef.current = payOrder.id;
    }
  }, [payOrder]);

  const handleCredited = async (next: RechargeOrder) => {
    if (creditedNotifiedRef.current === next.id) return;
    creditedNotifiedRef.current = next.id;
    toast.success(`订单 ${next.merchantOrderNo} 已验签入账，会员权益与积分已发放`, { title: "支付成功" });
    await useSession.getState().refreshMembership().catch(() => null);
  };

  // 待支付订单每 3 秒自动轮询；关闭对话框或离开 pending 状态自动停止轮询
  const orderId = order?.id || "";
  const isPending = Boolean(payOrder && order && order.status === "pending");
  useEffect(() => {
    if (!isPending || !orderId) return;
    let alive = true;
    const timer = window.setInterval(async () => {
      try {
        const res = await api<{ order?: RechargeOrder }>(`/api/v1/payment/orders/${encodeURIComponent(orderId)}`, {
          skipAuthPrompt: true,
        });
        if (!alive || !res?.order) return;
        setOrder(res.order);
        if (res.order.status === "credited") {
          window.clearInterval(timer);
          await handleCredited(res.order);
        }
      } catch {
        /* 轮询偶发失败保持重试 */
      }
    }, 3000);
    return () => {
      alive = false;
      window.clearInterval(timer);
    };
  }, [isPending, orderId]);

  const pollOnce = async () => {
    if (!order) return;
    setChecking(true);
    try {
      const res = await api<{ order?: RechargeOrder }>(`/api/v1/payment/orders/${encodeURIComponent(order.id)}`);
      if (res?.order) {
        setOrder(res.order);
        setQrFailed(false);
        if (res.order.status === "credited") {
          await handleCredited(res.order);
        } else {
          const st = orderStatus(res.order.status);
          toast.info(`当前订单状态：${st.label}`);
        }
      }
    } catch (e) {
      toast.error(errMsg(e), { title: "查询订单失败" });
    } finally {
      setChecking(false);
    }
  };

  const handleCopyPayUrl = async () => {
    const raw = order?.payCodeUrl || "";
    if (!raw) return;
    const ok = await copyText(raw);
    toast.success(ok ? "已复制支付链接 / 二维码内容" : `支付地址：${raw}`);
  };

  const handleSandboxConfirm = async () => {
    if (!order) return;
    setConfirmingSandbox(true);
    try {
      const updated = await confirmSandboxOrder(order.id);
      if (updated) {
        creditedNotifiedRef.current = updated.id;
        setOrder(updated);
      }
    } finally {
      setConfirmingSandbox(false);
    }
  };

  const cur = order;
  const isCredited = cur?.status === "credited";
  const isFailedOrClosed = Boolean(cur && cur.status !== "pending" && cur.status !== "credited");
  const isHttpLink = Boolean(cur?.payCodeUrl && /^https?:\/\//i.test(cur.payCodeUrl));
  const sandboxAllowed = Boolean(membership?.sandboxEnabled && cur?.provider === "local_sandbox" && cur?.status === "pending");
  const notifyUrl = cur ? `${apiBase() || location.origin}/api/v1/payment/notify/${cur.provider}` : "";
  const qrSrc = resolvePaymentQrSrc(cur);
  const stMeta = orderStatus(cur?.status || "");

  return (
    <Dialog
      open={Boolean(payOrder && cur)}
      onClose={closePay}
      title="订单收银台"
      description={cur ? `${cur.productName} · ${providerLabel(cur.provider)}` : undefined}
      icon={<CreditCard />}
      size="lg"
      footerBetween
      footer={
        cur ? (
          isCredited ? (
            <>
              <span className="hh-small hh-muted">积分与会员权益已实时同步到当前账号</span>
              <Button variant="primary" onClick={closePay}>
                完成
              </Button>
            </>
          ) : (
            <>
              <Button size="sm" icon={<RefreshCw />} loading={checking} onClick={pollOnce}>
                立即查单刷新
              </Button>
              <div className="hh-row">
                {sandboxAllowed && (
                  <Button
                    variant="primary"
                    size="sm"
                    icon={<FlaskConical />}
                    loading={confirmingSandbox}
                    onClick={handleSandboxConfirm}
                  >
                    触发本机沙盒到账
                  </Button>
                )}
                <Button onClick={closePay}>关闭</Button>
              </div>
            </>
          )
        ) : undefined
      }
    >
      {cur && (
        <div className={s.stack}>
          {/* 三步进度条 */}
          <div className={s.steps}>
            <div className={clsx(s.step, s.stepDone)}>
              <span className={s.stepNum}>
                <Check />
              </span>
              <span>创建订单</span>
            </div>
            <span className={s.stepLine} />
            <div className={clsx(s.step, isCredited ? s.stepDone : s.stepActive)}>
              <span className={s.stepNum}>{isCredited ? <Check /> : "2"}</span>
              <span>扫码或跳转支付</span>
            </div>
            <span className={s.stepLine} />
            <div className={clsx(s.step, isCredited && s.stepActive)}>
              <span className={s.stepNum}>{isCredited ? <Check /> : "3"}</span>
              <span>自动验签入账</span>
            </div>
          </div>

          {isCredited ? (
            <div className={s.success}>
              <div className={s.successIcon}>
                <CheckCircle2 />
              </div>
              <h3 style={{ marginTop: 4 }}>支付成功，权益已到账</h3>
              <div className={s.amount} style={{ margin: "4px 0" }}>
                <small>¥</small>
                {fen(cur.amountFen)}
              </div>
              <p className="hh-muted hh-small">{cur.productName}</p>
              <div style={{ width: "100%", maxWidth: 420, marginTop: 12, textAlign: "left" }}>
                <KeyValue
                  items={[
                    ["商户订单号", <code>{cur.merchantOrderNo}</code>],
                    ["支付渠道", `${providerLabel(cur.provider)} (v${cur.providerConfigVersion || 1})`],
                    ...(cur.providerTradeNo ? [["渠道流水号", <code>{cur.providerTradeNo}</code>] as [string, ReactNode]] : []),
                    ...(cur.creditedAt ? [["入账时间", fmtDateTime(cur.creditedAt, true)] as [string, string]] : []),
                  ]}
                />
              </div>
            </div>
          ) : (
            <div className={s.payGrid}>
              {/* 左侧订单信息与快捷操作 */}
              <div className={s.stackSm}>
                <div className="hh-between" style={{ alignItems: "flex-end" }}>
                  <div>
                    <div className="hh-small hh-muted">应付金额</div>
                    <div className={s.amount}>
                      <small>¥</small>
                      {fen(cur.amountFen)}
                    </div>
                  </div>
                  <Badge tone={stMeta.tone} dot size="lg">
                    {stMeta.label}
                  </Badge>
                </div>

                {/* 实时状态条 */}
                <div className={clsx(s.payStatus, isFailedOrClosed && s.payStatusErr)}>
                  {cur.status === "pending" ? <Spinner /> : <AlertCircle />}
                  <span>
                    {cur.status === "pending"
                      ? "等待支付回调中（每 3 秒自动查单刷新）"
                      : cur.lastError || `订单状态：${stMeta.label}`}
                  </span>
                </div>

                <KeyValue
                  items={[
                    ["商品套餐", <span className="hh-strong">{cur.productName}</span>],
                    ["商户订单号", <code>{cur.merchantOrderNo}</code>],
                    [
                      "支付渠道",
                      <span>
                        {providerLabel(cur.provider)} · <code>v{cur.providerConfigVersion || 1}</code> ·{" "}
                        <span className="hh-subtle">{cur.checkoutMode || "qr_code"}</span>
                      </span>,
                    ],
                    ...(cur.expiresAt ? [["过期时间", fmtDateTime(cur.expiresAt, true)] as [string, string]] : []),
                  ]}
                />

                {cur.payCodeUrl && (
                  <div className={s.stackSm} style={{ gap: 8 }}>
                    <div className="hh-xs hh-subtle">支付链接 / 码串</div>
                    <div className={s.payCode}>{cur.payCodeUrl}</div>
                    <div className="hh-row-wrap">
                      <Button size="sm" icon={<Copy />} onClick={handleCopyPayUrl}>
                        复制支付链接
                      </Button>
                      {isHttpLink && (
                        <a
                          className="hh-btn hh-btn--primary hh-btn--sm"
                          href={cur.payCodeUrl}
                          target="_blank"
                          rel="noopener noreferrer"
                        >
                          <ExternalLink />
                          <span>打开收银台页面</span>
                        </a>
                      )}
                    </div>
                  </div>
                )}

                <details className={s.details}>
                  <summary>回调地址与技术详情</summary>
                  <div className={s.stackSm} style={{ gap: 6 }}>
                    <div className="hh-xs hh-muted">异步验签回调地址：</div>
                    <div className="hh-row">
                      <div className={s.payCode} style={{ flex: 1 }}>
                        {notifyUrl}
                      </div>
                      <Button
                        size="sm"
                        variant="ghost"
                        icon={<Copy />}
                        onClick={async () => {
                          await copyText(notifyUrl);
                          toast.success("已复制回调地址");
                        }}
                      />
                    </div>
                  </div>
                </details>
              </div>

              {/* 右侧标准二维码区 */}
              <div className={s.qrWrap}>
                {qrSrc && !qrFailed ? (
                  <div className={s.qrBox}>
                    <img
                      src={qrSrc}
                      alt="标准收款二维码"
                      onError={() => setQrFailed(true)}
                    />
                  </div>
                ) : (
                  <div className={s.qrEmpty}>
                    <QrCode />
                    <span>
                      {qrFailed
                        ? "二维码图像加载失败，请复制左侧支付链接或直接打开收银台页面完成支付"
                        : "暂未获取到可扫描的支付二维码，请刷新订单或点击收银台链接"}
                    </span>
                  </div>
                )}
                <div className="hh-xs hh-subtle" style={{ textAlign: "center" }}>
                  请使用 {providerLabel(cur.provider)} 扫一扫完成支付
                </div>
              </div>
            </div>
          )}
        </div>
      )}
    </Dialog>
  );
}
