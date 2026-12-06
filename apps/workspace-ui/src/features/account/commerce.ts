import { api, errMsg } from "@/core/api";
import { effectiveUserId } from "@/core/conn";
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

export interface RechargeOrder {
  id: string;
  merchantOrderNo: string;
  productId?: string;
  productName: string;
  provider: string;
  providerConfigVersion?: number;
  checkoutMode?: string;
  amountFen: number;
  grantMicros?: number;
  planId?: string;
  status: "pending" | "credited" | "closed" | "create_failed" | string;
  payCodeUrl?: string;
  providerTradeNo?: string;
  lastError?: string;
  expiresAt?: string;
  creditedAt?: string;
  createdAt?: string;
  targetTeamId?: string;
  targetTeamName?: string;
  qrSvg?: string;
  qrImageDataUrl?: string;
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
  user: MembershipUserState;
  plan: MembershipPlan;
  plans?: MembershipPlan[];
  products?: TopupProduct[];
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
  { id: "wechat_native", label: "微信支付", hint: "微信扫码" },
  { id: "alipay", label: "支付宝", hint: "支付宝扫码 / 跳转" },
  { id: "epay", label: "易支付", hint: "聚合收银台" },
  { id: "xunhupay", label: "虎皮椒", hint: "个人收款通道" },
  { id: "zhifufm", label: "ZhiFuFM", hint: "聚合收银台" },
];
export const SANDBOX_CHANNEL = { id: "local_sandbox", label: "沙盒体验", hint: "仅测试，不产生真实扣款" };

const CHANNEL_LABELS: Record<string, string> = Object.fromEntries(
  [...FIVE_CHANNELS, SANDBOX_CHANNEL].map((c) => [c.id, c.label])
);
export function providerLabel(id: string | undefined): string {
  if (!id) return "—";
  return CHANNEL_LABELS[id] || id;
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
  pending: { label: "待支付", tone: "warning" },
  credited: { label: "已到账", tone: "success" },
  closed: { label: "已关闭", tone: "neutral" },
  create_failed: { label: "创建失败", tone: "danger" },
};
export function orderStatus(s: string) {
  return ORDER_STATUS[s] || { label: s || "未知", tone: "neutral" as const };
}

/* ------------------------------------------------------------------ 动作 */

/** 创建订单并打开收银台（支持为个人账户或作为统一负责人为小组共享算力池充值） */
export async function createAndPayOrder(
  productId: string,
  provider: string,
  targetTeamId?: string
): Promise<RechargeOrder | null> {
  try {
    const payload: Record<string, any> = {
      userId: effectiveUserId(),
      productId,
      provider,
    };
    if (targetTeamId) payload.targetTeamId = targetTeamId;
    const res = await api.post<{ order: RechargeOrder }>("/api/v1/membership/order/create", payload);
    useSession.getState().refreshMembership().catch(() => null);
    if (res && res.order) useUi.getState().openPay(res.order);
    return res.order || null;
  } catch (e) {
    toast.error(errMsg(e), { title: "下单失败" });
    return null;
  }
}

/** 按订单 ID 重新打开收银台（旧版 openOrderPayModalById） */
export async function openOrderById(orderId: string): Promise<void> {
  try {
    const res = await api.get<{ order: RechargeOrder }>(`/api/v1/payment/orders/${encodeURIComponent(orderId)}`);
    if (res.order) useUi.getState().openPay(res.order);
  } catch (e) {
    toast.error(errMsg(e));
  }
}

/** 沙盒订单模拟回调到账（旧版 confirmSandboxOrder） */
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
