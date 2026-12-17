import { api, errMsg } from "@/core/api";
import { cloudChatRoute, effectiveUserId, useConn } from "@/core/conn";
import { useSession } from "@/core/session";
import { useUi } from "@/core/ui-store";
import { toast } from "@/ui";

/* ------------------------------------------------------------------ 类型 */
export interface PaymentProvider {
  id: string;
  name?: string;
  badge?: string;
  checkoutMode?: string;
  configured?: boolean;
  enabled?: boolean;
  version?: number;
}

export type SubPayType = "wxpay" | "alipay" | "qqpay" | "wechat" | "";

export interface ScanTask {
  taskId: string;
  orderId: string;
  merchantOrderNo: string;
  userId: string;
  provider: string;
  subPayType?: SubPayType | string;
  amountFen: number;
  productName: string;
  checkoutMode: string;
  payCodeUrl: string;
  qrImageUrl?: string;
  scanShortUrl: string;
  qrContent: string;
  qrSvg?: string;
  status: "pending" | "credited" | "expired" | "closed" | "failed" | string;
  pollCount: number;
  lastPolledAt?: string;
  lastUpstreamState?: string;
  lastError?: string;
  expiresAt?: string;
  creditedAt?: string;
  createdAt: string;
}

export interface DiagnosticStep {
  key: string;
  name: string;
  passed: boolean;
  durationMs: number;
  detail?: string;
  error?: string;
}

export interface ChannelDiagnosticResult {
  providerId: string;
  providerName: string;
  mode: "live_config" | "crypto_drill" | string;
  passed: boolean;
  configured: boolean;
  enabled: boolean;
  checkoutMode?: string;
  samplePayUrl?: string;
  sampleShortUrl?: string;
  sampleQrSvg?: string;
  durationMs: number;
  steps: DiagnosticStep[];
  summary: string;
  checkedAt: string;
}

export interface DrillAllResult {
  ok: boolean;
  totalChannels: number;
  passedCount: number;
  durationMs: number;
  results: ChannelDiagnosticResult[];
  checkedAt: string;
}

export interface SyncOrderResponse {
  ok?: boolean;
  order?: RechargeOrder;
  scanTask?: ScanTask;
  qrSvg?: string;
  scanShortUrl?: string;
  synced?: boolean;
  syncError?: string;
}

export interface RechargeOrder {
  adminContact?: string;
  reportedAt?: string;
  id: string;
  merchantOrderNo: string;
  productId?: string;
  productName: string;
  provider: string;
  subPayType?: SubPayType | string;
  providerConfigVersion?: number;
  checkoutMode?: string;
  amountFen: number;
  grantMicros?: number;
  planId?: string;
  status: "pending" | "credited" | "closed" | "expired" | "create_failed" | string;
  payCodeUrl?: string;
  providerTradeNo?: string;
  lastError?: string;
  expiresAt?: string;
  creditedAt?: string;
  createdAt?: string;
  targetTeamId?: string;
  targetTeamName?: string;
  qrSvg?: string;
  qrImageUrl?: string;
  qrImageDataUrl?: string;
  scanShortUrl?: string;
  scanTask?: ScanTask;
  [k: string]: any;
}

export type BillingPreferenceMode = "team_first" | "team_only" | "personal_only";

export interface TeamMember {
  userId: string;
  username?: string;
  displayName: string;
  role: "leader" | "member" | string;
  enabled: boolean;
  dailyLimitMicros: number;
  monthlyLimitMicros: number;
  totalLimitMicros: number;
  dailyKey?: string;
  dailyUsedMicros: number;
  dailyReservedMicros?: number;
  monthlyKey?: string;
  monthlyUsedMicros: number;
  monthlyReservedMicros?: number;
  totalUsedMicros: number;
  totalReservedMicros?: number;
  note?: string;
  joinedAt: string;
  updatedAt?: string;
}

export interface TeamSummaryView {
  id: string;
  name: string;
  description?: string;
  inviteCode?: string;
  leaderUserId: string;
  leaderName: string;
  status: "active" | "suspended" | string;
  discountBps: number;
  poolAvailableMicros: number;
  poolReservedMicros?: number;
  giftBalanceFen?: number;
  totalRechargedMicros: number;
  totalConsumedMicros: number;
  memberCount: number;
  myRole?: "leader" | "member" | string;
  myMember?: TeamMember | null;
  members?: TeamMember[];
  createdBy?: string;
  createdAt: string;
  updatedAt?: string;
}

export interface TeamLedgerEntry {
  id: string;
  teamId: string;
  teamName: string;
  userId: string;
  actorName: string;
  type: "create" | "recharge" | "transfer_in" | "admin_grant" | "reserve" | "settle" | "refund" | string;
  deltaMicros: number;
  deltaBonusFen?: number;
  poolAfterMicros: number;
  reservedAfterMicros?: number;
  bonusFenAfter?: number;
  scene?: string;
  referenceId?: string;
  note: string;
  createdAt: string;
}

export interface TopupProduct {
  durationDays?: number;
  id: string;
  name: string;
  kind: "points_pack" | "membership" | string;
  planId?: string;
  amountFen: number;
  points: number;
  bonusPoints?: number;
  badge?: string;
}

export interface MembershipPlan {
  id: string;
  name: string;
  priceFen: number;
  durationDays: number;
  grantPoints: number;
  discountBps: number;
  maxConcurrentTasks: number;
  maxCollabEditors: number;
  features?: string[];
}

export interface CreditLot {
  id: string;
  bucket: "subscription" | "topup" | string;
  initialMicros: number;
  remainingMicros: number;
  expiresAt?: string;
  sourceLicenseCode?: string;
  sourceNote?: string;
  createdAt: string;
}

export interface LedgerEntry {
  giftMicros?: number;
  refundFen?: number;
  id: string;
  userId?: string;
  accountScope?: "personal" | "team" | string;
  teamId?: string;
  teamName?: string;
  teamDeltaMicros?: number;
  type: "grant_sub" | "topup" | "redeem" | "reserve" | "settle" | "refund" | "team_transfer_out" | string;
  deltaMicros: number;
  subAfterMicros: number;
  topupAfterMicros: number;
  reservedAfterMicros?: number;
  scene?: string;
  referenceId?: string;
  note?: string;
  createdAt: string;
}

export interface SignedOfflineLease {
  leaseId?: string;
  issuer?: string;
  alg?: string;
  keyId?: string;
  userId?: string;
  username?: string;
  displayName?: string;
  machineId?: string;
  tier?: string;
  planName: string;
  discountBps?: number;
  maxConcurrentTasks?: number;
  maxCollabEditors?: number;
  issuedAt?: number;
  expiresAt: number;
  issuedAtIso?: string;
  expiresAtIso?: string;
  token?: string;
  signature?: string;
  publicKey?: string;
  importedAt?: string;
}

export interface MembershipUserState {
  userId: string;
  displayName?: string;
  currentTier: string;
  tierExpiresAt?: string;
  tierSourceLicenseCode?: string;
  paidTier?: string;
  paidTierExpiresAt?: string;
  activeOfflineLease?: SignedOfflineLease | null;
  subAvailableMicros: number;
  topupAvailableMicros: number;
  reservedMicros?: number;
  giftBalanceFen?: number;
  activeTeamId?: string;
  billingPreference?: BillingPreferenceMode | string;
  byokModeEnabled?: boolean;
  version?: number;
  lots?: CreditLot[];
  updatedAt?: string;
}

export interface MembershipState {
  reconciliation?: { receivedFen: number; refundedFen: number; netReceivedFen: number } | null;
  user: MembershipUserState;
  plan: MembershipPlan;
  plans?: MembershipPlan[];
  products?: TopupProduct[];
  rechargeSettings?: { adminContact?: string; manualEnabled: boolean };
  providers?: PaymentProvider[];
  sandboxEnabled?: boolean;
  ledgers?: LedgerEntry[];
  orders?: RechargeOrder[];
  teams?: TeamSummaryView[];
  activeTeam?: TeamSummaryView | null;
  teamLedgers?: TeamLedgerEntry[];
  officialApiOnly?: boolean;
  scale?: number;
  offlineLease?: SignedOfflineLease | null;
  trustedLeasePublicKey?: string;
  leasePublicKey?: string;
}

export interface LicenseCodeInfo {
  code: string;
  planType: "perpetual" | "days_30" | "days_365" | "uses_pack" | string;
  durationDays?: number;
  grantUses?: number;
  usedUses?: number;
  remainingUses?: number;
  grantPoints?: number;
  grantTier?: string;
  boundMachineId?: string;
  boundUserId?: string;
  activatedAt?: string;
  expiresAt?: string;
  unbindCount?: number;
  maxUnbinds?: number;
  revoked?: boolean;
  note?: string;
}

export interface LicenseStatus {
  machineId?: string;
  fingerprintHash?: string;
  status?: "active" | "frozen" | string;
  activated?: boolean;
  accessLabel?: string;
  freeTotal?: number;
  freeUsed?: number;
  freeRemaining?: number;
  license?: LicenseCodeInfo | null;
  accountServer?: { mode?: string; [k: string]: any } | null;
  [k: string]: any;
}

/* ------------------------------------------------------------------ 支付渠道（与旧版 FIVE_CHANNELS 一致） */
export const FIVE_CHANNELS: Array<{ id: string; label: string; hint: string }> = [
  { id: "wechat_native", label: "微信支付", hint: "微信 Native 扫码" },
  { id: "alipay", label: "支付宝", hint: "当面付扫码 / 网页" },
];
export const MANUAL_CHANNEL = { id: "manual", label: "人工充值", hint: "联系管理员付款，申报后等待核实" };
export const SANDBOX_CHANNEL = { id: "local_sandbox", label: "沙盒体验", hint: "仅测试，不产生真实扣款" };

export const SUB_PAY_OPTIONS: Record<string, Array<{ value: SubPayType; label: string }>> = {
  epay: [
    { value: "wxpay", label: "微信扫码" },
    { value: "alipay", label: "支付宝扫码" },
    { value: "qqpay", label: "QQ 钱包" },
  ],
  zhifufm: [
    { value: "wechat", label: "微信扫码" },
    { value: "alipay", label: "支付宝扫码" },
  ],
};

const CHANNEL_LABELS: Record<string, string> = Object.fromEntries(
  [...FIVE_CHANNELS, MANUAL_CHANNEL, SANDBOX_CHANNEL].map((c) => [c.id, c.label])
);
export function providerLabel(id: string | undefined): string {
  if (!id) return "—";
  return CHANNEL_LABELS[id] || id;
}

export function channelScanInstruction(provider: string | undefined, subPayType?: string): string {
  switch (provider) {
    case "wechat_native":
      return "请打开手机「微信」扫一扫完成支付";
    case "alipay":
      return "请打开手机「支付宝」扫一扫完成支付";
    case "epay":
      if (subPayType === "wxpay" || subPayType === "wechat") return "请使用手机「微信」扫一扫完成易支付聚合收款";
      if (subPayType === "alipay") return "请使用手机「支付宝」扫一扫完成易支付聚合收款";
      if (subPayType === "qqpay") return "请使用手机「QQ」扫一扫完成支付";
      return "请使用微信 / 支付宝扫一扫聚合收银二维码完成支付";
    case "xunhupay":
      return "请使用手机微信 / 支付宝扫一扫虎皮椒收款码完成支付";
    case "zhifufm":
      if (subPayType === "wechat" || subPayType === "wxpay") return "请使用手机「微信」扫一扫 ZhiFuFM 收款码完成支付";
      if (subPayType === "alipay") return "请使用手机「支付宝」扫一扫 ZhiFuFM 收款码完成支付";
      return "请使用手机微信 / 支付宝扫一扫 ZhiFuFM 聚合收款码完成支付";
    case "local_sandbox":
      return "本机沙盒演练订单，可点击下方「触发本机沙盒到账」体验入账";
    default:
      return "请使用手机扫码或点击左侧收银台链接完成支付";
  }
}

export function isProviderReady(p: PaymentProvider | undefined): boolean {
  return Boolean(p && p.configured && p.enabled);
}

/** 分 → "128.00" */
export function fen(amountFen: number | null | undefined): string {
  return (Number(amountFen || 0) / 100).toFixed(2);
}

/** 折扣 bps → "8.5 折" / "无折扣" */
export function discountLabel(bps: number | null | undefined): string {
  const v = Number(bps || 10000);
  if (v >= 10000) return "无折扣";
  return `${(v / 1000).toFixed(1).replace(/\.0$/, "")} 折`;
}

export const ORDER_STATUS: Record<string, { label: string; tone: "success" | "warning" | "danger" | "neutral" }> = {
  pending_review: { label: "待核实", tone: "warning" },
  rejected: { label: "已驳回", tone: "danger" },
  cancelled: { label: "已取消", tone: "neutral" },
  pending: { label: "待支付", tone: "warning" },
  credited: { label: "已到账", tone: "success" },
  expired: { label: "已过期", tone: "neutral" },
  closed: { label: "已关闭", tone: "neutral" },
  failed: { label: "失败", tone: "danger" },
  create_failed: { label: "创建失败", tone: "danger" },
};
export function orderStatus(s: string) {
  return ORDER_STATUS[s] || { label: s || "未知", tone: "neutral" as const };
}

function mergeOrderScanMeta(
  order: RechargeOrder,
  extra?: { scanTask?: ScanTask; qrSvg?: string; scanShortUrl?: string; subPayType?: string }
): RechargeOrder {
  const task = extra?.scanTask || order.scanTask;
  return {
    ...order,
    qrSvg: extra?.qrSvg || task?.qrSvg || order.qrSvg,
    qrImageUrl: task?.qrImageUrl || order.qrImageUrl,
    scanShortUrl: extra?.scanShortUrl || task?.scanShortUrl || order.scanShortUrl,
    subPayType: extra?.subPayType || task?.subPayType || order.subPayType,
    scanTask: task,
  };
}

/* ------------------------------------------------------------------ 动作 */

/** 创建订单并打开收银台（支持子通道 wxpay / alipay / qqpay / wechat，及作为负责人为小组共享算力池充值） */
export async function createAndPayOrder(
  productId: string,
  provider: string,
  subPayType?: SubPayType,
  targetTeamId?: string
): Promise<RechargeOrder | null> {
  try {
    const payload: Record<string, any> = {
      userId: effectiveUserId(),
      productId,
      provider,
    };
    if (subPayType) payload.subPayType = subPayType;
    if (targetTeamId) payload.targetTeamId = targetTeamId;
    const res = await api.post<{
      order: RechargeOrder;
      scanTask?: ScanTask;
      qrSvg?: string;
      scanShortUrl?: string;
    }>("/api/v1/membership/order/create", payload);
    useSession.getState().refreshMembership().catch(() => null);
    if (res && res.order) {
      const enriched = mergeOrderScanMeta(res.order, {
        scanTask: res.scanTask,
        qrSvg: res.qrSvg,
        scanShortUrl: res.scanShortUrl,
        subPayType,
      });
      useUi.getState().openPay(enriched);
      return enriched;
    }
    return null;
  } catch (e) {
    toast.error(errMsg(e), { title: "下单失败" });
    return null;
  }
}

/** 按订单 ID 重新打开收银台 */
export async function openOrderById(orderId: string): Promise<void> {
  try {
    const res = await api.get<{
      order: RechargeOrder;
      scanTask?: ScanTask;
      qrSvg?: string;
      scanShortUrl?: string;
    }>(`/api/v1/payment/orders/${encodeURIComponent(orderId)}`);
    if (res.order) {
      useUi.getState().openPay(
        mergeOrderScanMeta(res.order, {
          scanTask: res.scanTask,
          qrSvg: res.qrSvg,
          scanShortUrl: res.scanShortUrl,
        })
      );
    }
  } catch (e) {
    toast.error(errMsg(e));
  }
}

/** 主动向上游渠道查单同步状态 */
export async function syncOrderStatus(orderId: string): Promise<SyncOrderResponse> {
  const res = await api.post<SyncOrderResponse>(`/api/v1/payment/orders/${encodeURIComponent(orderId)}/sync`, {});
  if (res?.order) {
    res.order = mergeOrderScanMeta(res.order, {
      scanTask: res.scanTask,
      qrSvg: res.qrSvg,
      scanShortUrl: res.scanShortUrl,
    });
    if (res.order.status === "credited") {
      useSession.getState().refreshMembership().catch(() => null);
    }
  }
  return res;
}

/** 获取实时扫码任务监控列表 */
export async function listScanTasks(limit = 30): Promise<ScanTask[]> {
  const res = await api.get<{ ok?: boolean; tasks?: ScanTask[] }>(
    `/api/v1/payment/scan-tasks?limit=${encodeURIComponent(String(limit))}`
  );
  return res?.tasks || [];
}

/** 管理员：检测单个支付渠道（live 配置连通性检查 或 协议加密演练） */
export async function diagnoseProvider(providerId: string, drill = false): Promise<ChannelDiagnosticResult> {
  const res = await api.post<{ ok?: boolean; result: ChannelDiagnosticResult }>(
    `/api/v1/admin/payment/providers/${encodeURIComponent(providerId)}/diagnose`,
    { drill }
  );
  return res.result;
}

/** 管理员：一键全检 支付渠道扫码链路（真实协议加密演练） */
export async function drillAllFiveChannels(): Promise<DrillAllResult> {
  return api.post<DrillAllResult>("/api/v1/admin/payment/providers/drill-all", {});
}

/** 沙盒订单模拟回调到账 */
export async function confirmSandboxOrder(orderId: string): Promise<RechargeOrder | null> {
  try {
    const res = await api.post<{ order?: RechargeOrder }>("/api/v1/membership/order/confirm", { orderId });
    toast.success("沙盒回调完成，会员权益与积分已到账");
    await useSession.getState().refreshMembership().catch(() => null);
    return res.order || null;
  } catch (e) {
    toast.error(errMsg(e));
    return null;
  }
}

// Use the same account endpoint as refreshMembership, including linked desktops.
export async function manualOrderRequest(input: {productId: string; requestId: string} | {orderId: string; action: "report" | "cancel"}) {
  const cloud = cloudChatRoute();
  const token = useConn.getState().token;
  const path = "/api/v1/membership/order/" + ("productId" in input ? "create" : "manual");
  const body = { ...input, provider: "manual" };
  let result: {order: RechargeOrder};
  if (cloud) {
    const response = await fetch(cloud.base + path, {
      method: "POST", headers: {Authorization: "Bearer " + cloud.token, "Content-Type": "application/json"},
      body: JSON.stringify(body), signal: AbortSignal.timeout(15000),
    });
    const data = await response.json();
    if (!response.ok) throw new Error(data.message || data.error || "订单更新失败，请刷新订单");
    result = data;
  } else {
    result = await api.post(path, body);
  }
  if (token !== useConn.getState().token || cloud?.token !== cloudChatRoute()?.token) throw new Error("账户已切换，请刷新订单");
  return result.order;
}
