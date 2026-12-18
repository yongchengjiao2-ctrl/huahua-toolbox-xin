import type { ClientPlan } from "@/lib/types";

export type SoundService = {
  id:string;
  category?:string;
  name:string;
  default?:boolean;
  pricing?:ClientPlan["pricing"];
  legacyMinute?:number;
  rate?:ClientPlan["rates"][number];
};
export const points = (micros:number) => String(Number((micros/1e6).toFixed(6)));
export const seconds = (us:number) => Number.isFinite(us) ? String(Number((us/1e6).toFixed(2))) : "—";
export const validMicros = (n:number) => Number.isSafeInteger(n) && n>=0;

// Mirror retail rounding without losing precision to floating point products.
// Legacy SFX rounds up per track-minute; published prices are per individual plan.
export function estimateSound(s:SoundService|undefined, durationUs:number) {
  if (!s || !validMicros(durationUs) || !durationUs || durationUs>60e6) return;
  const p=s.pricing;
  if (p?.unit==="free") return {cost:0,rate:"免费"};
  const legacy=s.legacyMinute!=null;
  const unit=p?.unit ?? (legacy?"minute":s.rate?.unit);
  const price=p ? (unit==="second"?p.secondMicros:p.points*1e6) : s.legacyMinute??s.rate?.micros;
  if (price==null || !validMicros(price)) return;
  if (unit==="call" || unit==="次") return {cost:price,rate:points(price)+" 积分/次"};
  const perSecond=unit==="second" || unit==="秒";
  if(!perSecond && unit!=="minute" && unit!=="分钟")return;
  const base=perSecond?1000000n:60000000n;
  const duration=!perSecond && p?.rounding==="ceil"?base:BigInt(durationUs);
  if(perSecond && !price)return;
  const cost=Math.max(perSecond?1:0,Number((BigInt(price)*duration+(legacy?base-1n:base/2n))/base));
  if(!validMicros(cost))return;
  return {cost,rate:points(price)+(perSecond?" 积分/秒":" 积分/分钟")};
}
