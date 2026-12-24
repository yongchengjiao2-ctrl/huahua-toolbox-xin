import { Check, X } from "lucide-react";
import type { ReactNode } from "react";
import { RoleDot } from "./crew/RoleDot";

/** 计划卡六种状态（附录 2 的 4.7），加一个「整组已撤销」 */
export type PlanState = "planning" | "interrupted" | "confirm" | "running" | "done" | "stopped" | "undone";

const TITLE: Record<PlanState, string> = {
  planning: "正在规划", interrupted: "规划中断", confirm: "等待确认", running: "正在执行",
  done: "剪辑已完成", stopped: "剪辑已停止", undone: "已撤销整组",
};

export interface PlanStepView { label: string; status?: "waiting" | "running" | "done" | "failed" | "skipped"; error?: string; role?: string }
/** 正在干活的光标：工种 + 在做什么 */
export interface PlanWorker { key: string; role: string; text: string }

export function PlanSteps({ steps }: { steps: PlanStepView[] }) {
  return (
    <ol>
      {steps.map((s, i) => (
        <li key={i} className={s.status || ""} title={s.error || undefined}>
          <RoleDot role={s.role} size={7} /><span>{s.label}</span>{s.status === "done" && <Check aria-label="已完成" />}{s.status === "failed" && <X aria-label="失败" />}
          {s.error && <small>{s.error}</small>}
        </li>
      ))}
    </ol>
  );
}

/**
 * 计划卡的外观，只管显示。
 * - planning：looking = 正在看什么，steps.length = 排到第几步
 * - interrupted：actions 放「继续」「放弃并退回积分」
 * - confirm：取消、执行；步骤可展开
 * - running：完成数 / 总数、每个光标在做什么、停止执行
 * - done：撤销整组
 * - stopped：restored 为真才写「时间线已恢复」；reason 写明原因
 */
export function PlanCardView({ state, title, total, done = 0, text, steps = [], workers = [], looking, reason, restored, paused, queued, hint, extra, more, actions, controls, counter, alert }: {
  state: PlanState; title?: string; total: number; done?: number; text?: ReactNode; steps?: PlanStepView[]; workers?: PlanWorker[];
  looking?: ReactNode; reason?: string; restored?: boolean; paused?: boolean; queued?: boolean; hint?: ReactNode;
  /** 正文下面，如改动统计 */
  extra?: ReactNode;
  /** 「查看计划步骤」展开后，步骤下面的内容 */
  more?: ReactNode;
  actions?: ReactNode; alert?: string;
  /** 执行中的暂停、调速、立即完成、停止 */
  controls?: ReactNode;
  /** 外接工具的步数会越来越多，写「第几步」比「多少个动作」清楚 */
  counter?: "第几步";
}) {
  const live = state === "running";
  const head = title || (live ? (queued ? "排队中" : paused ? "已暂停" : TITLE.running) : TITLE[state]);
  return (
    <div className={`pc pc--${state}`} data-plan-state={state}>
      <div className="pc__h"><b>{head}</b><span className="num">{state === "planning" ? (total ? `排到第 ${total} 步` : "") : total ? `${total} 步` : ""}</span></div>
      {text && <p className="pc__t">{text}</p>}
      {looking && <p className="pc__look">{looking}</p>}
      {state === "planning" && <div className="pc__bar is-busy" role="progressbar" aria-label="正在规划"><i /></div>}
      {live && !queued && (
        <>
          <div className="pc__bar" role="progressbar" aria-label="执行进度" aria-valuemin={0} aria-valuemax={total} aria-valuenow={done}><i style={{ width: `${total ? (done / total) * 100 : 0}%` }} /></div>
          <div className="pc__n num">{counter ? (done < total ? `第 ${done + 1} 步，共 ${total} 步` : `已做 ${total} 步，等下一批`) : `${done} / ${total} 个动作`}</div>
        </>
      )}
      {live && workers.length > 0 && (
        <div className="pc__w" aria-label="正在进行的动作">{workers.map((w) => <div key={w.key}><RoleDot role={w.role} />{w.text}</div>)}</div>
      )}
      {extra}
      {state === "stopped" && (restored || reason) && <p className="pc__r">{restored ? "时间线已恢复到执行前。" : ""}{reason}</p>}
      {steps.length > 0 && (
        <details className="pc__s">
          <summary>查看计划步骤</summary>
          <PlanSteps steps={steps} />
          {more}
        </details>
      )}
      {alert && <p className="pc__a" role="alert">{alert}</p>}
      {controls}
      {(hint || actions) && <div className="pc__f">{hint && <span>{hint}</span>}<i />{actions}</div>}
    </div>
  );
}
