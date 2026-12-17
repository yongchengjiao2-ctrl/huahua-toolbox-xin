import type { AICatalog } from "@/lib/types";

export function PublishedPlans({ catalog }: { catalog: AICatalog }) {
  if (!catalog.release) return null;
  return (
    <section aria-label="已发布方案">
      <div className="subhead">剪辑方案 · {catalog.configOffline ? "离线缓存" : "当前版本"} {catalog.release.revision || ""}</div>
      {!catalog.release.plans.length && <div className="cap-note">{catalog.release.restricted ? "当前账号或应用暂不可用" : "当前版本暂无兼容方案"}</div>}
      {catalog.release.plans.map(plan => (
        <details className="cap" key={plan.hash} data-feature-id={plan.featureId} data-plan-id={plan.planId}>
          <summary style={{cursor: "pointer"}}>{plan.name} · {plan.planName}
            {plan.rates.length === 1 && <small> · 参考 {plan.rates[0].micros / 1e6} 积分/{plan.rates[0].unit}</small>}
          </summary>
          <div className="cap-note">{plan.summary}</div>
          <div className="cap-note">方案参考价 · 最终以确认报价为准</div>
          {plan.rates.map((rate, i) => <div key={i} className="cap-note">步骤 {i+1} · {rate.micros / 1e6} 积分/{rate.unit}</div>)}
        </details>
      ))}
    </section>
  );
}
