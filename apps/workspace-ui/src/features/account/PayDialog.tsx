import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import {
  AlertCircle,
  Check,
  CheckCircle2,
  Clock,
  Copy,
  CreditCard,
  ExternalLink,
  FlaskConical,
  QrCode,
  RefreshCw,
  RotateCw,
  Smartphone,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import { apiBase, authMediaUrl } from "@/core/conn";
import { clsx, copyText, fmtDateTime } from "@/core/format";
import { useSession } from "@/core/session";
import { useUi } from "@/core/ui-store";
import { Badge, Button, Dialog, KeyValue, Spinner, toast } from "@/ui";
import {
  channelScanInstruction,
  confirmSandboxOrder,
  createAndPayOrder,
  fen,
  orderStatus,
  providerLabel,
  syncOrderStatus,
  type RechargeOrder,
  type ScanTask,
  type SubPayType,
} from "./commerce";
import s from "./account.module.css";

/**
 * Smart QR display priority:
 * 1) inline qrSvg (or qrImageDataUrl)
 * 2) upstream direct qrImageUrl (e.g. XunHuPay url_qrcode image)
 * 3) /api/v1/payment/qr?orderNo={merchantOrderNo} (server-selected compact QR)
 * 4) /api/v1/payment/qr?text=... (fallback if <= 420 bytes)
 */
function resolvePaymentQrCandidates(order: RechargeOrder | null, scanTask: ScanTask | null): string[] {
  if (!order) return [];
  const out: string[] = [];
  const pushUnique = (u: string) => {
    const clean = u.trim();
    if (clean && !out.includes(clean)) out.push(clean);
  };

  const qrImageDataUrl = typeof order.qrImageDataUrl === "string" ? order.qrImageDataUrl.trim() : "";
  if (qrImageDataUrl && /^data:image\/(png|jpeg|webp|svg\+xml);/i.test(qrImageDataUrl)) {
    pushUnique(qrImageDataUrl);
  }

  const qrSvg = String(order.qrSvg || scanTask?.qrSvg || "").trim();
  if (qrSvg && /<svg[\s>]/i.test(qrSvg)) {
    pushUnique(`data:image/svg+xml;charset=utf-8,${encodeURIComponent(qrSvg)}`);
  }

  const qrImageUrl = String(order.qrImageUrl || scanTask?.qrImageUrl || "").trim();
  if (qrImageUrl && /^https?:\/\//i.test(qrImageUrl)) {
    pushUnique(qrImageUrl);
  }

  if (order.merchantOrderNo) {
    pushUnique(authMediaUrl(`/api/v1/payment/qr?orderNo=${encodeURIComponent(order.merchantOrderNo)}`));
  }

  const shortUrl = String(order.scanShortUrl || scanTask?.scanShortUrl || "").trim();
  const rawContent = String(scanTask?.qrContent || order.payCodeUrl || shortUrl || "").trim();
  if (rawContent && rawContent.length <= 420) {
    pushUnique(authMediaUrl(`/api/v1/payment/qr?text=${encodeURIComponent(rawContent)}`));
  } else if (shortUrl && shortUrl.length <= 420) {
    pushUnique(authMediaUrl(`/api/v1/payment/qr?text=${encodeURIComponent(shortUrl)}`));
  }
  return out;
}

function formatCountdown(seconds: number): string {
  const safe = Math.max(0, Math.floor(seconds));
  const m = Math.floor(safe / 60);
  const sec = safe % 60;
  return `${String(m).padStart(2, "0")}:${String(sec).padStart(2, "0")}`;
}

export function PayDialog() {
  const payOrder = useUi((st) => st.payOrder) as RechargeOrder | null;
  const closePay = useUi((st) => st.closePay);
  const membership = useSession((st) => st.membership);

  const [order, setOrder] = useState<RechargeOrder | null>(null);
  const [scanTask, setScanTask] = useState<ScanTask | null>(null);
  const [qrIdx, setQrIdx] = useState(0);
  const [checking, setChecking] = useState(false);
  const [regenerating, setRegenerating] = useState(false);
  const [confirmingSandbox, setConfirmingSandbox] = useState(false);
  const [nowMs, setNowMs] = useState(() => Date.now());
  const creditedNotifiedRef = useRef<string>("");

  // 打开或切换订单时同步状态
  useEffect(() => {
    setOrder(payOrder);
    setScanTask(payOrder?.scanTask || null);
    setQrIdx(0);
    setNowMs(Date.now());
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

  const expiresMs = useMemo(() => {
    const raw = order?.expiresAt || scanTask?.expiresAt;
    if (!raw) return 0;
    const t = new Date(raw).getTime();
    return Number.isFinite(t) ? t : 0;
  }, [order?.expiresAt, scanTask?.expiresAt]);

  const remainingSec = expiresMs > 0 ? Math.max(0, Math.ceil((expiresMs - nowMs) / 1000)) : null;
  const isExpired = Boolean(
    order &&
      order.status === "pending" &&
      (scanTask?.status === "expired" || (remainingSec !== null && remainingSec <= 0))
  );

  // 每秒驱动实时倒计时（仅 pending 未过期时运行）
  const shouldTick = Boolean(payOrder && order && order.status === "pending" && expiresMs > 0 && !isExpired);
  useEffect(() => {
    if (!shouldTick) return;
    const timer = window.setInterval(() => setNowMs(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, [shouldTick]);

  // 待支付订单每 3 秒自动主动轮询 (?sync=1)；关闭对话框、入账或过期后自动停止
  const orderId = order?.id || "";
  const isPendingActive = Boolean(payOrder && order && order.status === "pending" && !isExpired);
  useEffect(() => {
    if (!isPendingActive || !orderId) return;
    let alive = true;
    const timer = window.setInterval(async () => {
      try {
        const res = await api<{
          order?: RechargeOrder;
          scanTask?: ScanTask;
          qrSvg?: string;
          scanShortUrl?: string;
        }>(`/api/v1/payment/orders/${encodeURIComponent(orderId)}?sync=1`, {
          skipAuthPrompt: true,
        });
        if (!alive || !res?.order) return;
        const merged: RechargeOrder = {
          ...res.order,
          qrSvg: res.qrSvg || res.scanTask?.qrSvg || res.order.qrSvg,
          qrImageUrl: res.scanTask?.qrImageUrl || res.order.qrImageUrl,
          scanShortUrl: res.scanShortUrl || res.scanTask?.scanShortUrl || res.order.scanShortUrl,
          scanTask: res.scanTask || res.order.scanTask,
        };
        setOrder(merged);
        if (res.scanTask) setScanTask(res.scanTask);
        if (merged.status === "credited") {
          window.clearInterval(timer);
          await handleCredited(merged);
        }
      } catch {
        /* 轮询偶发失败保持重试 */
      }
    }, 3000);
    return () => {
      alive = false;
      window.clearInterval(timer);
    };
  }, [isPendingActive, orderId]);

  const handleSyncNow = async () => {
    if (!order) return;
    setChecking(true);
    try {
      const res = await syncOrderStatus(order.id);
      if (res?.order) {
        setOrder(res.order);
        if (res.scanTask) setScanTask(res.scanTask);
        setQrIdx(0);
        if (res.order.status === "credited") {
          await handleCredited(res.order);
        } else if (res.syncError) {
          toast.warning(`上游查单提示：${res.syncError}`);
        } else {
          const st = orderStatus(res.scanTask?.status || res.order.status);
          const up = res.scanTask?.lastUpstreamState ? ` · 上游：${res.scanTask.lastUpstreamState}` : "";
          const polls = res.scanTask?.pollCount ? `（第 ${res.scanTask.pollCount} 次）` : "";
          toast.info(`当前订单状态：${st.label}${up}${polls}`);
        }
      }
    } catch (e) {
      toast.error(errMsg(e), { title: "主动查单失败" });
    } finally {
      setChecking(false);
    }
  };

  const handleRegenerateQR = async () => {
    if (!order?.productId) {
      toast.warning("当前订单缺少商品标识，请在充值中心重新发起下单");
      return;
    }
    setRegenerating(true);
    try {
      await createAndPayOrder(
        order.productId,
        order.provider,
        ((order.subPayType || "") as SubPayType) || undefined,
        order.targetTeamId || undefined
      );
    } finally {
      setRegenerating(false);
    }
  };

  const handleCopyPayUrl = async () => {
    const raw = order?.payCodeUrl || "";
    if (!raw) return;
    const ok = await copyText(raw);
    toast.success(ok ? "已复制支付链接 / 二维码内容" : `支付地址：${raw}`);
  };

  const handleCopyShortUrl = async () => {
    const raw = scanShortUrl;
    if (!raw) return;
    const ok = await copyText(raw);
    toast.success(ok ? "已复制手机扫码直达短链" : `直达短链：${raw}`);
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
  const effectiveStatus = isExpired ? "expired" : cur?.status || "";
  const isCredited = effectiveStatus === "credited";
  const isFailedOrClosed = Boolean(cur && effectiveStatus !== "pending" && effectiveStatus !== "credited");
  const isHttpLink = Boolean(cur?.payCodeUrl && /^https?:\/\//i.test(cur.payCodeUrl));
  const sandboxAllowed = Boolean(
    membership?.sandboxEnabled && cur?.provider === "local_sandbox" && effectiveStatus === "pending"
  );
  const originBase = apiBase() || location.origin;
  const notifyUrl = cur ? `${originBase}/api/v1/payment/notify/${cur.provider}` : "";
  const scanShortUrl = cur
    ? cur.scanShortUrl || scanTask?.scanShortUrl || `${originBase}/api/v1/payment/go/${cur.merchantOrderNo}`
    : "";

  const qrCandidates = useMemo(() => resolvePaymentQrCandidates(cur, scanTask), [cur, scanTask]);
  const qrSrc = qrIdx < qrCandidates.length ? qrCandidates[qrIdx] : "";
  const stMeta = orderStatus(effectiveStatus);
  const scanInstruction = channelScanInstruction(cur?.provider, String(cur?.subPayType || scanTask?.subPayType || ""));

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
              <div className="hh-row-wrap hh-gap-1">
                <Button size="sm" icon={<RefreshCw />} loading={checking} onClick={handleSyncNow}>
                  立即查单同步
                </Button>
                {isExpired && cur.productId && (
                  <Button
                    size="sm"
                    variant="primary"
                    icon={<RotateCw />}
                    loading={regenerating}
                    onClick={handleRegenerateQR}
                  >
                    重新生成二维码
                  </Button>
                )}
              </div>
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
              <span>主动查单 / 验签入账</span>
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
                  <div className="hh-row hh-gap-1" style={{ flexWrap: "wrap", justifyContent: "flex-end" }}>
                    {remainingSec !== null && effectiveStatus === "pending" && (
                      <span className={clsx(s.countdownPill, remainingSec <= 120 && s.countdownPillUrgent)}>
                        <Clock />
                        <span>剩余 {formatCountdown(remainingSec)}</span>
                      </span>
                    )}
                    <Badge tone={stMeta.tone} dot size="lg">
                      {stMeta.label}
                    </Badge>
                  </div>
                </div>

                {/* 实时状态条 */}
                <div className={clsx(s.payStatus, isFailedOrClosed && s.payStatusErr)}>
                  {effectiveStatus === "pending" ? <Spinner /> : <AlertCircle />}
                  <span>
                    {effectiveStatus === "pending"
                      ? "等待支付中（每 3 秒自动向上游查单同步，支付后自动入账）"
                      : isExpired
                        ? "收款二维码已过期，请点击「重新生成二维码」发起新订单"
                        : cur.lastError || scanTask?.lastError || `订单状态：${stMeta.label}`}
                  </span>
                </div>

                {/* 主动查单状态摘要 */}
                {scanTask && (scanTask.pollCount > 0 || scanTask.lastUpstreamState || scanTask.lastError) && (
                  <div className={s.pollMetaRow}>
                    <span>
                      上游状态：<code>{scanTask.lastUpstreamState || "待查单"}</code>
                    </span>
                    <span>已主动查单 {scanTask.pollCount} 次</span>
                    {scanTask.lastError && <span className="hh-danger">提示：{scanTask.lastError}</span>}
                  </div>
                )}

                <KeyValue
                  items={[
                    ["商品套餐", <span className="hh-strong">{cur.productName}</span>],
                    ["商户订单号", <code>{cur.merchantOrderNo}</code>],
                    [
                      "支付渠道",
                      <span>
                        {providerLabel(cur.provider)}
                        {(cur.subPayType || scanTask?.subPayType) ? (
                          <>
                            {" "}
                            · <code>{cur.subPayType || scanTask?.subPayType}</code>
                          </>
                        ) : null}{" "}
                        · <code>v{cur.providerConfigVersion || 1}</code> ·{" "}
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
                      {isHttpLink && !isExpired && (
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
                <div className={s.qrBoxWrap}>
                  {qrSrc ? (
                    <div className={s.qrBox}>
                      <img
                        src={qrSrc}
                        alt="标准收款二维码"
                        onError={() => setQrIdx((prev) => prev + 1)}
                      />
                    </div>
                  ) : (
                    <div className={s.qrEmpty}>
                      <QrCode />
                      <span>
                        暂未获取到可扫描的支付二维码，请点击「立即查单同步」或复制左侧支付链接完成支付
                      </span>
                    </div>
                  )}

                  {isExpired && (
                    <div className={s.qrExpiredOverlay}>
                      <AlertCircle style={{ width: 26, height: 26, color: "var(--danger-text)" }} />
                      <div className="hh-strong hh-small">二维码已过期</div>
                      {cur.productId && (
                        <Button
                          size="sm"
                          variant="primary"
                          icon={<RotateCw />}
                          loading={regenerating}
                          onClick={handleRegenerateQR}
                        >
                          重新生成二维码
                        </Button>
                      )}
                    </div>
                  )}
                </div>

                <div className={s.qrInstruction}>{scanInstruction}</div>

                {scanShortUrl && (
                  <div className={s.shortUrlBox}>
                    <div className={s.shortUrlHead}>
                      <span className="hh-row hh-gap-1">
                        <Smartphone style={{ width: 13, height: 13 }} />
                        <span>手机扫码直达短链</span>
                      </span>
                      <Button size="sm" variant="ghost" icon={<Copy />} onClick={handleCopyShortUrl}>
                        复制
                      </Button>
                    </div>
                    <div className={s.shortUrlText}>{scanShortUrl}</div>
                  </div>
                )}
              </div>
            </div>
          )}
        </div>
      )}
    </Dialog>
  );
}
