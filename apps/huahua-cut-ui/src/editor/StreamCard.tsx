import { FastForward, Pause, Play } from "lucide-react";
import { useEffect, useState, useSyncExternalStore } from "react";
import { Seg } from "@hh/ui";
import { api } from "@/lib/api";
import { useCut } from "@/lib/store";
import type { EditPlan } from "@/lib/types";
import { PlanCardView, PlanSteps, type PlanState } from "./PlanCardView";
import { crew, snapshot as crewVersion, subscribe as onCrew } from "./crew/state";

const PACES = [1, 1.5, 2, 5];
/** 单步操作之间停这么久还算在剪 */
const QUIET_MS = 8000;
const isLive = (p: EditPlan) => p.status === "running" || p.status === "queued" || p.status === "paused";

/** 外接工具接连提交的归到一次剪辑；其他计划各自一张卡。新的在上 */
export function groupPlans(plans: EditPlan[]): EditPlan[][] {
  const groups = new Map<string, EditPlan[]>();
  for (const p of plans) {
    const key = p.streamId || p.id;
    const g = groups.get(key);
    if (g) g.push(p);
    else groups.set(key, [p]);
  }
  const at = (p: EditPlan) => Date.parse(p.createdAt);
  const out = [...groups.values()];
  for (const g of out) g.sort((a, b) => at(a) - at(b));
  return out.sort((a, b) => at(b[b.length - 1]) - at(a[a.length - 1]));
}

/** 执行中的按钮：暂停 / 继续、调速度、立即完成、停止。计划卡和剪辑卡共用 */
export function RunControls({ paused, pace, act, pinned }: { pinned?: boolean; paused: boolean; pace: number; act: (a: "pause" | "resume" | "stop" | "finish" | "pace", pace?: number) => void }) {
  return (
    <>
    <div className="pc__run"><span>速度</span><Seg size="sm" aria-label="执行速度" value={String(pace)} onChange={(v) => act("pace", Number(v))} options={PACES.map((p) => ({ value: String(p), label: `${p}×` }))} /></div>
    <div className="pc__run">
      <i />
      {!pinned && (paused ? <button type="button" className="btn" onClick={() => act("resume")}><Play /> 继续</button>
        : <button type="button" className="btn ghost" onClick={() => act("pause")}><Pause /> 暂停</button>)}
      <button type="button" className="btn ghost" title="不再演示，剩下的步骤直接写完" onClick={() => act("finish")}><FastForward /> 立即完成</button>
      {!pinned && <button type="button" className="btn" onClick={() => act("stop")}>停止执行</button>}
    </div>
    </>
  );
}

const batchName = (p: EditPlan) => (p.kind === "single" ? p.steps[0]?.label || p.title : p.title);
const batchState = (p: EditPlan) => p.undone ? "已撤销" : p.status === "done" ? "已完成" : p.status === "failed" ? "未应用" : p.status === "stopped" ? "已停止"
  : p.status === "discarded" ? "已取消" : p.status === "pending" ? "等待确认" : p.status === "queued" ? "排队中" : p.status === "paused" ? "已暂停" : "正在执行";

/** 一次剪辑：好几批合成一张卡，进度按全部步骤算 */
export function StreamCard({ plans }: { plans: EditPlan[] }) {
  const id = plans[0].streamId!;
  const settings = useCut((s) => s.settings);
  const top = useCut((s) => s.history.undoPlanId);
  const { toast, reloadProject } = useCut.getState();
  useSyncExternalStore(onCrew, crewVersion);
  const [own, setOwn] = useState<{ cursors?: number; pace?: number }>({});
  const [sending, setSending] = useState(false);
  const [error, setError] = useState("");
  const [now, setNow] = useState(Date.now);

  const kept = plans.filter((p) => p.status !== "discarded" && p.status !== "stopped" && p.status !== "failed");
  const live = plans.filter(isLive), pending = plans.filter((p) => p.status === "pending");
  const last = plans[plans.length - 1];
  const doneAt = Math.max(0, ...plans.map((p) => (p.doneAt ? Date.parse(p.doneAt) : 0)));
  // 一步一步来的工具，两步之间稍等一下，不要闪成「已完成」
  const between = !live.length && !pending.length && last.kind === "single" && last.status === "done" && now - doneAt < QUIET_MS;
  useEffect(() => {
    if (!between) return;
    const t = window.setTimeout(() => setNow(Date.now()), QUIET_MS + 100);
    return () => window.clearTimeout(t);
  }, [between, doneAt]);
  useEffect(() => { setNow(Date.now()); setSending(false); setError(""); }, [doneAt, live.length, pending.length]);

  const counted = kept.length ? kept : plans;
  const total = counted.reduce((n, p) => n + p.steps.length, 0);
  const done = counted.reduce((n, p) => n + p.steps.filter((s) => s.status === "done").length, 0);
  const paused = live.some((p) => p.status === "paused");
  const bad = last.status === "failed" || last.status === "stopped" || last.status === "discarded";
  const undone = kept.length > 0 && kept.every((p) => p.undone);
  const state: PlanState = live.length || between ? "running" : pending.length ? "confirm" : undone ? "undone" : bad ? "stopped" : "done";
  const ids = new Set(plans.map((p) => p.id));
  const workers = [...crew.values()].filter((c) => ids.has(c.key.slice(0, c.key.lastIndexOf(":")))).map((c) => ({ key: c.key, text: `${c.roleName} · ${c.verb}`, role: c.role }));
  const pace = own.pace ?? live[0]?.pace ?? settings.pace, cursors = own.cursors ?? settings.cursors;
  const doing = live.find((p) => p.status !== "queued") ?? live[0] ?? pending[0] ?? last;
  const act = async (action: Parameters<typeof api.stream>[1], v?: number) => {
    if (v) setOwn({ ...own, pace: v });
    try {
      await api.stream(id, action, v ? { pace: v } : undefined);
      if (action === "undo") { await reloadProject(); toast("已撤销这次剪辑", "ok"); }
    } catch (e: any) { toast(e.message, "info"); }
  };
  const approve = async () => {
    setSending(true);
    setError("");
    try { await api.stream(id, "approve", { cursors, pace }); } catch (e: any) { setError(e.message); setSending(false); }
  };
  // 光标数默认取「设置 → Agent 与执行」，这一次想改就在步骤里改
  const more = state === "confirm" && (
    <div className="pc__o"><label>光标 <select className="sel" value={cursors} onChange={(e) => setOwn({ ...own, cursors: Number(e.target.value) })}>
      {[...new Set([1, 2, 4, 6, 8, 12, 16, cursors])].sort((a, b) => a - b).map((n) => <option key={n} value={n}>{n}</option>)}
    </select></label></div>
  );
  const why = bad ? [...plans].reverse().find((p) => (p.status === "failed" || p.status === "stopped") && p.error && !p.error.startsWith("前一批"))?.error ?? last.error : undefined;
  const finished = kept.filter((p) => p.status === "done" && !p.undone).length;

  return (
    <div className={`plan ${state === "confirm" ? "pending" : ""}`} data-stream={id}>
      <PlanCardView state={state} total={total} done={done} paused={paused} counter="第几步"
        title={state === "stopped" ? (last.status === "failed" ? (finished ? "有一批没有应用" : "剪辑未应用") : last.status === "discarded" ? "已取消" : undefined) : undefined}
        text={[batchName(doing), plans.length > 1 ? `${last.source} 这次一共提交了 ${plans.length} 批` : doing.summary].filter(Boolean).join("。")}
        workers={workers}
        reason={state === "stopped" ? why + (finished ? `。前面已完成的 ${finished} 批保留着` : "") : undefined}
        alert={(state === "confirm" && error) || undefined}
        steps={plans.length === 1 ? plans[0].steps : undefined} more={more}
        extra={plans.length > 1 && (
          <details className="pc__b">
            <summary>查看每一批</summary>
            <div className="pc__bl">{plans.map((p) => {
              const line = <><b>{batchName(p)}</b><span className="num">{p.steps.length > 1 ? `${p.steps.filter((s) => s.status === "done").length} / ${p.steps.length}` : ""}</span><span>{batchState(p)}</span></>;
              const tone = isLive(p) && p.status !== "queued" ? "is-now" : p.status === "failed" ? "is-bad" : "";
              return p.steps.length < 2 ? <div key={p.id} className={`pc__bi ${tone}`} title={p.error || undefined}>{line}</div> : (
                <details key={p.id} className={tone}>
                  <summary className="pc__bi">{line}</summary>
                  <PlanSteps steps={p.steps} />
                </details>
              );
            })}</div>
            {more}
          </details>
        )}
        hint={state === "confirm" ? (pending.length > 1 ? `${pending.length} 批一起确认` : undefined) : undefined}
        actions={state === "confirm" ? <>
          <Seg size="sm" aria-label="执行速度" value={String(pace)} onChange={(v) => setOwn({ ...own, pace: Number(v) })} options={PACES.map((p) => ({ value: String(p), label: `${p}×` }))} />
          <button type="button" className="btn" disabled={sending} onClick={() => void act("stop")}>取消</button>
          <button type="button" className="btn go plan-apply" disabled={sending} onClick={() => void approve()}>执行</button>
        </> : state === "running" ? undefined : plans.some((p) => p.id === top) && !undone && (
          <button type="button" className="btn" title="把这次剪辑的修改整组撤销" onClick={() => void act("undo")}>撤销整组</button>
        )}
        controls={state === "running" && <RunControls paused={paused} pace={pace} act={(a, v) => void act(a, v)} />}
      />
      {state === "running" && pending.length > 0 && (
        <div className="pc__run"><span>还有 {pending.length} 批等你确认</span><i /><button type="button" className="btn go plan-apply" disabled={sending} onClick={() => void approve()}>执行</button></div>
      )}
    </div>
  );
}
