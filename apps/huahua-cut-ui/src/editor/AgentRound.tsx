import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { Film } from "lucide-react";
import { agentLookUrl, api } from "@/lib/api";
import { useCut } from "@/lib/store";
import type { AgentRun, EditPlan, LookedFrame } from "@/lib/types";
import { clipLabel } from "./ChatRefs";
import { LookedAt } from "./LookedAt";
import { PlanCard } from "./AgentPanel";
import { PlanCardView } from "./PlanCardView";

/** 正在规划或执行：这时不能再发一条 */
export const agentBusy = (r: AgentRun) => r.status === "planning" || r.status === "running";

/** 看过的画面，按先后排。素材用本机缩略图；成片画面用当时合成的那张图 */
function lookedFrames(run: AgentRun): LookedFrame[] {
  return run.activity.flatMap((a): LookedFrame[] => {
    if (!a.look) return [];
    if (a.mediaId) return (a.timesUs?.length ? a.timesUs : [0]).map((atUs) => ({ mediaId: a.mediaId!, atUs }));
    return a.atUs != null ? [{ mediaId: "", atUs: a.atUs, src: agentLookUrl(run.id, a.look) }] : [];
  });
}

function billingText(run: AgentRun, micros?: number, test?: boolean) {
  if (test && micros === 0) return "测试 · 0 积分";
  const n = micros == null ? "" : ` ${micros / 1e6} 积分`;
  switch (run.billing) {
    case "held": return micros === 0 ? "免费" : `冻结中${n && " ·" + n}`;
    case "charging": return "正在结算";
    case "charged": return micros === 0 ? "免费" : `已扣${n}`;
    case "returning": return "正在退回积分";
    default: return micros === 0 ? "未扣费" : "未扣费 · 已退回";
  }
}

/** 一轮会看画面的 Agent：要求 → 看过的画面 → 回复 → 计划卡。内容全部来自引擎里的真实任务 */
export function AgentRound({ run, plan, micros, test, onEdit }: { run: AgentRun; plan?: EditPlan; micros?: number; test?: boolean; onEdit?: () => void }) {
  const ref = useRef<HTMLElement>(null);
  const shown = useRef(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  useEffect(() => { setBusy(false); setError(""); }, [run.status]);
  useLayoutEffect(() => { // 新内容在最后一轮时跟到底部；用户往上翻看时不打扰
    const row = ref.current, body = row?.closest(".chat-body");
    if (!row || !body || row !== Array.from(body.querySelectorAll(".chat-round")).at(-1)) return;
    // 刚打开草稿、刚发出一条时直接到最后一轮
    if (!shown.current || body.scrollHeight - body.scrollTop - body.clientHeight < 260) body.scrollTop = body.scrollHeight;
    shown.current = true;
  }, [run.activity.length, run.typing, run.status, plan?.status]);
  const act = async (call: (id: string) => Promise<unknown>) => {
    if (busy) return;
    setBusy(true);
    setError("");
    try { await call(run.id); } catch (e) { setError((e as Error).message || "没有成功，请再试一次"); setBusy(false); }
  };
  const planning = run.status === "planning";
  const at = new Date(run.createdAt);
  const reply = planning && run.typing ? run.typing : run.reply;
  const steps = run.activity.filter((a) => a.kind !== "text");
  const process = steps.length > 0 && (
    <details className="pc__s">
      <summary>查看过程（{steps.length}）</summary>
      <ol>{steps.map((a, i) => <li key={i} className={a.error ? "failed" : ""}><span>{a.text}</span></li>)}</ol>
    </details>
  );
  const stuck = !!run.retries && <p className="agent-stuck" role="status">同一步已重试 {run.retries} 次，可以继续等，也可以停止</p>;
  const retry = onEdit && <button type="button" className="btn" title="把这条要求放回输入框，核对价格后再发送" onClick={onEdit}>重试</button>;
  const card = () => {
    if (planning) return <PlanCardView state="planning" total={run.stagedSteps} looking={run.doing || "正在读草稿"} extra={<>{stuck}{process}</>} alert={error}
      hint="计划排好后先给你看" actions={<button type="button" className="btn" disabled={busy} onClick={() => act(api.agentStop)}>停止</button>} />;
    if (run.status === "interrupted") return <PlanCardView state="interrupted" total={run.stagedSteps} text={run.error} extra={process} alert={error} actions={<>
      <button type="button" className="btn" disabled={busy} onClick={() => act(api.agentStop)}>放弃并退回积分</button>
      <button type="button" className="btn go" disabled={busy} onClick={() => act(api.agentContinue)}>继续</button></>} />;
    if (plan && run.status !== "cancelled") return <PlanCard plan={plan} compact />;
    if (run.status === "waiting" || run.status === "running") return <PlanCardView state="planning" total={0} looking="正在读取计划" />;
    if (run.status === "done") return <PlanCardView state="done" total={0} />;
    if (run.status === "answered") return null;
    const title = run.status === "failed" ? "规划没有完成" : run.status === "cancelled" ? (run.planId ? "已取消" : "规划已停止") : undefined;
    return <PlanCardView state="stopped" title={title} total={0} text={run.error} extra={process} actions={retry} />;
  };
  return (
    <article className="chat-round" ref={ref} data-agent-run={run.id} data-agent-status={run.status}>
      <div className="chat-user">
        {!!run.selection?.length && <div className="chat-refs">{run.selection.map((id) => <span key={id} className="chat-token"><Film />{clipLabel(id)}</span>)}</div>}
        <div className="chat-request">{run.instruction}</div>
        <time dateTime={run.createdAt} title={at.toLocaleString()}>{at.toLocaleTimeString("zh-CN", { hour12: false })}</time>
      </div>
      <LookedAt frames={lookedFrames(run)} busy={planning && /^正在看/.test(run.doing || "")} />
      {reply && <div className="agent-reply" aria-live="polite">{reply}</div>}
      {card()}
      {run.notice && <p className="agent-notice" role="alert">{run.notice}</p>}
      <div className="chat-cost">{run.skill} · {billingText(run, micros, test)}</div>
    </article>
  );
}

/** 当前草稿的 Agent 任务里，还占着位置的那一个 */
export const useAgentBusy = (projectId?: string) => useCut((s) => s.agentRuns.some((r) => r.projectId === projectId && agentBusy(r)));
