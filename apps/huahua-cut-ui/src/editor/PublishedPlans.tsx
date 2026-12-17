import { useState } from "react";
import type { PlanQuote } from "@/lib/api";
import type { AICatalog, Project } from "@/lib/types";

type QuoteAPI = Pick<typeof import("@/lib/api").api, "taskQuote" | "taskConfirm">;

export function PublishedPlans({ catalog, project, api }: { catalog: AICatalog; project?: Project; api: QuoteAPI }) {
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
          {project && <PlanConfirmation api={api} key={project.id + ":" + project.rev} projectId={project.id} hash={plan.hash}
            disabled={!!catalog.billingLocked || !!catalog.configOffline} />}
        </details>
      ))}
    </section>
  );
}

export function PlanConfirmation({ api, projectId, hash, disabled }: { api: QuoteAPI; projectId: string; hash: string; disabled: boolean }) {
  const [offer, setOffer] = useState<{ q: PlanQuote; key: string }>();
  const [busy, setBusy] = useState(false);
  const [receipt, setReceipt] = useState("");
  const [error, setError] = useState("");
  async function submit(confirm: boolean) {
    if (busy || disabled || receipt) return;
    setBusy(true);
    setError("");
    try {
      if (!confirm) {
        const q = await api.taskQuote(projectId, hash);
        setOffer({ q, key: crypto.randomUUID() });
      } else if (offer) {
        const result = await api.taskConfirm(offer.q, offer.key);
        setReceipt(`任务 ${result.taskId} · 个人钱包已确认 ${result.confirmedMicros / 1e6} 积分，尚未执行`);
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : "请求异常");
    } finally {
      setBusy(false);
    }
  }
  if (receipt) return <p role="status">{receipt}</p>;
  if (disabled) return <p className="cap-note">离线或计费锁定，暂不能冻结</p>;
  return <div className="cap-note">
    {offer && <>
      {offer.q.lines.map((line, i) => <div key={i}>步骤 {i+1} · {line.units} {line.unit} · {line.finalMicros / 1e6} 积分</div>)}
      <p>个人钱包 · 有效至 {new Date(offer.q.expiresAt).toLocaleTimeString()}。确认后将占用可用积分，任务尚不执行。</p>
      <button type="button" className="btn primary" disabled={busy} onClick={() => submit(true)}>
        确认冻结 {offer.q.finalMicros / 1e6} 积分
      </button>
    </>}
    <button type="button" className="btn" disabled={busy} onClick={() => submit(false)}>
      {offer ? "重新报价" : "获取当前项目报价"}
    </button>
    {error && <p role="alert">{error}</p>}
  </div>;
}
