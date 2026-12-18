import type { ClientPlan } from "@/lib/types";
type Plan=ClientPlan & {pricing?:{unit:string;points:number;basis:string;rounding:string}};
export function planPrice(p: Plan) {
  const price = p.pricing;
  if (!price) return p.rates.map(r=>r.micros/1e6+" 积分/"+r.unit).join(" + ") || "获取报价";
  if (price.unit==="free") return "免费";
  if (price.unit==="call") return price.points+" 积分/次";
  return price.points+" 积分/分钟 · "+(price.basis==="output"?"输出":"输入")+"时长 · "+(price.rounding==="ceil"?"不足一分钟进一":"精确计时");
}

