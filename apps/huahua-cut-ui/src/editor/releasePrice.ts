import type { AICatalog, ClientPlan } from "@/lib/types";
type Plan=ClientPlan & {pricing?:{unit:string;points:number;secondMicros?:number;basis:string;rounding:string}};
export function testPlan(c?:AICatalog,owner?:string){
  return !!owner && c?.configOwner===owner && c.runtimeMode==="test" && !!c.testAccess && (c.runtimeRev||0)>0 &&
    !c.billingLocked && !c.configOffline && !!c.release && !c.release.restricted;
}
export function planPrice(p: Plan,test=false) {
  if(test)return "测试 · 0 积分";
  const price = p.pricing;
  if (!price) return p.rates.map(r=>r.micros/1e6+" 积分/"+r.unit).join(" + ") || "单价暂不可用";
  if (price.unit==="free") return "免费";
  if (price.unit==="second") {
    const micros=price.secondMicros;
    return micros!=null && Number.isSafeInteger(micros) && micros>0
      ? micros/1e6+" 积分/秒" : "秒价暂不可用";
  }
  if (price.unit==="call") return price.points+" 积分/次";
  if (price.unit!=="minute") return "单价暂不可用";
  return price.points+" 积分/分钟 · "+(price.basis==="output"?"输出":"输入")+"时长 · "+(price.rounding==="ceil"?"不足一分钟进一":"精确计时");
}

