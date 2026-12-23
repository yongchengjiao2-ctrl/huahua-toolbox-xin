import type { AICatalog, ClientPlan, Project } from "@/lib/types";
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
  return price.points+" 积分/分钟";
}

/** 按分钟的 Skill 这次大约付多少。规则和引擎一致，只用来先显示；发送时以服务器报价为准。时间线为空而无法计价时没有结果 */
export type Measure={us:number;minutes?:number;micros:number;/** 按全部素材的总时长算 */media?:boolean};
export function minuteEstimate(plan:Plan,project?:Project):Measure|undefined {
  const price=plan.pricing;
  if(price?.unit!=="minute"||!project||plan.featureId!=="cut.agent")return;
  const timeline=timelineUs(project);
  let us=timeline, media=false;
  if(price.basis!=="output"){
    const total=project.media.reduce((n,m,i,all)=>m.kind==="video"&&all.findIndex(x=>x.id===m.id)===i?n+m.durationUs:n,0);
    media=total>0;us=total||timeline||60e6;
  }
  if(us<=0)return;
  const minutes=Math.ceil(us/60e6);
  return price.rounding==="ceil"?{us,media,minutes,micros:minutes*price.points*1e6}:{us,media,micros:Math.round(price.points*1e6*us/60e6)};
}
export const timelineUs=(project:Project)=>project.tracks.reduce((end,t)=>t.clips.reduce((n,c)=>Math.max(n,c.startUs+c.durationUs),end),0);
/** 约 1:20 · 2 分钟 · 4 积分；按素材算的写“素材共 1:04 · …” */
export function measureText(m:Measure){
  const s=Math.max(1,Math.round(m.us/1e6)), h=Math.floor(s/3600), mm=Math.floor(s%3600/60), ss=String(s%60).padStart(2,"0");
  return (m.media?"素材共 ":"约 ")+(h?h+":"+String(mm).padStart(2,"0"):mm)+":"+ss+" · "+(m.minutes?m.minutes+" 分钟 · ":"")+(m.micros?Math.round(m.micros/1e4)/100+" 积分":"免费");
}
