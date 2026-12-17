import { useState, useEffect } from "react";
import { create } from "zustand";
import type { PlanQuote, ExecutionPreview, CutProgress } from "@/lib/api";
import type { AICatalog, Project } from "@/lib/types";

type QuoteAPI = Pick<typeof import("@/lib/api").api, "taskQuote" | "taskConfirm" | "runPublished" | "applyPublished" | "taskProgress" | "cancelPublished" | "previewPublished">;

export function PublishedPlans({ catalog, project, api, owner }: { owner?: string; catalog: AICatalog; project?: Project; api: QuoteAPI }) {
  if (!catalog.release) return project && owner ? <ConfirmedTasks api={api} projectId={project.id} owner={owner} /> : null;
  return (
    <section aria-label="已发布方案">
      {project && <ConfirmedTasks owner={owner} api={api} projectId={project.id} />}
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
          {project && <PlanConfirmation owner={owner} api={api} key={owner + ":" + project.id + ":" + project.rev} projectId={project.id} hash={plan.hash}
            disabled={!!catalog.billingLocked || !!catalog.configOffline} />}
        </details>
      ))}
    </section>
  );
}

export function PlanConfirmation({ api, projectId, hash, disabled, owner }: { owner?: string; api: QuoteAPI; projectId: string; hash: string; disabled: boolean }) {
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
        useConfirmed.setState({ [result.taskId]: { owner, projectId, taskId: result.taskId, micros: result.confirmedMicros } });
        setReceipt("已冻结，请在已确认任务中执行");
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

type Confirmed = {
  owner?: string;
  projectId: string; taskId: string; micros: number; pending?: boolean;
  event?: CutProgress; preview?: ExecutionPreview; applied?: number; error?: string;
};
const useConfirmed = create<Record<string, Confirmed>>(() => ({}));

export function ConfirmedTasks({ api, projectId, owner }: { owner?: string; api: QuoteAPI; projectId: string }) {
  const tasks = useConfirmed();
  const [offline, setOffline] = useState(false);
  useEffect(() => {
    if (!owner) return;
    let cursor = 0, stopped = false, timer: ReturnType<typeof setTimeout>;
    async function sync() {
      let delay = 1000;
      try {
        const page = await api.taskProgress(projectId, cursor);
        if (stopped) return;
        const next: Record<string, Confirmed> = {};
        for (const e of page.events) {
          const prev = next[e.taskId] || useConfirmed.getState()[e.taskId];
          if (e.projectId !== projectId || (prev?.event?.seq || 0) >= e.seq) continue;
          const finished = ["applied","cancelled","failed","expired","timed_out","interrupted"].includes(e.state);
          next[e.taskId] = { ...prev, owner, taskId: e.taskId, projectId, micros: e.micros, event: e,
            applied: e.appliedRevision || prev?.applied, pending: finished ? false : prev?.pending,
            preview: finished ? undefined : prev?.preview, error: undefined };
        }
        if (Object.keys(next).length) useConfirmed.setState(next);
        cursor = page.cursor;
        if (page.more) delay = 0;
        setOffline(false);
      } catch {
        if (!stopped) setOffline(true);
        delay = 2500;
      }
      if (!stopped) timer = setTimeout(sync, delay);
    }
    sync();
    return () => { stopped = true; clearTimeout(timer); };
  }, [api, projectId, owner]);

  async function act(task: Confirmed, cancel = false) {
    const { taskId, preview, event } = task;
    if (!cancel && useConfirmed.getState()[taskId]?.pending) return;
    const update = (patch: Partial<Confirmed>) => {
      const latest = useConfirmed.getState()[taskId];
      if (latest?.applied || ["cancelled", "failed", "expired","timed_out","interrupted"].includes(latest?.event?.state || "")) return;
      useConfirmed.setState({ [taskId]: { ...latest, pending: false, error: "", ...patch } });
    };
    update({ pending: true });
    try {
      if (cancel) {
        await api.cancelPublished(taskId);
        update({});
      } else if (preview) {
        const ack = await api.applyPublished(projectId, taskId, preview.digest);
        update({ applied: ack.revision, preview: undefined });
      } else if (event?.state === "ready" && event.digest) {
        update({ preview: await api.previewPublished(projectId, taskId, event.digest) });
      } else {
        update({ preview: await api.runPublished(projectId, taskId) });
      }
    } catch (e) {
      update({ error: e instanceof Error ? e.message : "任务请求异常" });
    }
  }
  return <>{offline && <p role="status">进度连接中断，正在重连…</p>}
  {Object.values(tasks).filter(t => t.owner === owner && t.projectId === projectId)
    .sort((a,b) => (b.event?.seq ?? Infinity) - (a.event?.seq ?? Infinity)).map(task => {
    const v = task.preview, e = task.event;
    const state = e?.state || "confirmed";
    const executing = ["queued","running"].includes(state);
    const terminal = ["cancelled","failed","expired","timed_out","interrupted"].includes(state);
    return <section className="cap" key={task.taskId}>
      <b>已确认任务 · {task.micros / 1e6} 积分</b>
      <div className="cap-note">{task.taskId}</div>
      {e && <ProgressLine event={e} />}
      {task.applied ? <p role="status">已应用到工程版本 {task.applied}，回执已确认</p> : !terminal && <>
        {!v && !executing && state !== "ready" && <p>执行会向方案供应商发送已保存剧本、片段信息及步骤需要的抽帧或音频。应用前不会修改工程。</p>}
        {v?.text && <p>将添加文字片段 · {v.text}</p>}
        {v?.edit?.cuts?.map((cut, i) => <div key={i}>追加 {cut.mediaId} · 从 {cut.inUs / 1e6} 秒起，时长 {cut.durationUs / 1e6} 秒</div>)}
        {v?.edit?.clipId && <p>将 {v.edit.clipId} 右边界裁至 {(v.edit.toUs || 0) / 1e6} 秒</p>}
        {!!v?.audioUs && <p>将在时间线起点添加 {(v.audioUs / 1e6).toFixed(2)} 秒音频</p>}
        {!executing && <button type="button" className="btn primary" disabled={task.pending} onClick={() => act(task)}>
          {task.pending ? "处理中…" : v ? "确认应用到时间线" : state === "ready" ? "查看已完成结果" : "上传并执行方案"}
        </button>}
        {!v && (executing || state === "confirmed") && <button type="button" className="btn" onClick={() => act(task,true)}>取消任务</button>}
        {task.error && <p role="alert">{task.error}</p>}
      </>}
    </section>;
  })}</>;
}

const phases: Record<string,string> = {confirmed:"等待执行", queued:"排队中", running:"执行中", step_started:"步骤执行中",
  step_done:"步骤完成", attempt_failed:"调用失败", retry:"正在重试", failed:"执行失败", cancelled:"已取消",
  ready:"等待应用", applied:"已应用", expired:"结果已过期", timed_out:"任务超时", interrupted:"服务中断", released:"已解冻", settled:"已结算"};
export function ProgressLine({ event: e }: { event: CutProgress }) {
  return <div className="cap-note" role="status">
    <b>{phases[e.phase] || e.phase}</b> · {e.step || e.featureId}
    {e.total ? <> · 已完成 {e.done}/{e.total} 步</> : null}
    <div>累计 {(e.elapsedMs / 1000).toFixed(1)} 秒 · 重试 {e.retries} 次{e.stepMs ? ` · 本步 ${e.stepMs} 毫秒` : ""}</div>
    {!e.bill && ["applied","cancelled","failed","expired","timed_out","interrupted"].includes(e.state) && <div>等待钱包结算</div>}
    {e.bill && <div>{phases[e.state]} · 实扣 {e.bill.chargedMicros / 1e6} 积分 · 解冻 {e.bill.releasedMicros / 1e6} 积分
      <br />{new Date(e.bill.at).toLocaleString()} · 流水 {e.bill.ledgerId}</div>}
    {e.error && <div>{e.error}</div>}
  </div>;
}
