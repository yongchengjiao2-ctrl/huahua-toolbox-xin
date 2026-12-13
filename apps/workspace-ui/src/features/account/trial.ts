import { useSession } from "@/core/session";

export const PRICE_MONTH_AUTO_FEN = 3000; // 连续包月 ¥30
export const PRICE_MONTH_SINGLE_FEN = 3900; // 单月 ¥39
export const PRODUCT_MONTH_AUTO = "sub_pro_m_auto";
export const PRODUCT_MONTH_SINGLE = "sub_pro_m";

export interface TrialInfo {
  /** 账号是否已开始首月免费计时 */
  started: boolean;
  /** 首月免费是否仍有效 */
  active: boolean;
  /** 剩余天数（向上取整，至少 0） */
  daysLeft: number;
  endsAt: Date | null;
  /** 是否为付费会员（非免费档） */
  paid: boolean;
  label: string;
}

export function computeTrialInfo(membership: any, now = Date.now()): TrialInfo {
  const u = membership?.user || {};
  const tier = String(membership?.plan?.id || u.currentTier || "free");
  const paidEnd = u.tierExpiresAt || (u.paidTier === tier ? u.paidTierExpiresAt : null);
  const paid = tier !== "free" && (!paidEnd || Date.parse(paidEnd) > now);
  const end = paid ? paidEnd : u.trialEndsAt;
  const endsAt = end && Number.isFinite(Date.parse(end)) ? new Date(end) : null;
  const daysLeft = endsAt ? Math.max(0, Math.ceil((endsAt.getTime() - now) / 86_400_000)) : 0;
  const active = daysLeft > 0;
  const name = tier === "pro_monthly" ? "月度会员" : membership?.plan?.name || "会员";
  const label = (paid ? name : "首月免费") + (active ? " · 剩" + daysLeft + "天" : "");
  return { started: Boolean(u.trialStartedAt), active, daysLeft, endsAt, paid, label };
}

export function useTrialInfo(): TrialInfo {
  const membership = useSession((s) => s.membership);
  return computeTrialInfo(membership);
}
