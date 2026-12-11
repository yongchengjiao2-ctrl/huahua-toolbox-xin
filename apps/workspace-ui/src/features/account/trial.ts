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
}

export function computeTrialInfo(membership: any, now = Date.now()): TrialInfo {
  const u = membership?.user || {};
  const endsAt = u.trialEndsAt ? new Date(u.trialEndsAt) : null;
  const validEnd = endsAt && !Number.isNaN(endsAt.getTime()) ? endsAt : null;
  const active = Boolean(validEnd && validEnd.getTime() > now);
  const daysLeft = validEnd ? Math.max(0, Math.ceil((validEnd.getTime() - now) / 86_400_000)) : 0;
  const tier = String(membership?.plan?.id || u.currentTier || "free");
  return { started: Boolean(u.trialStartedAt), active, daysLeft, endsAt: validEnd, paid: tier !== "free" && tier !== "" };
}

export function useTrialInfo(): TrialInfo {
  const membership = useSession((s) => s.membership);
  return computeTrialInfo(membership);
}
