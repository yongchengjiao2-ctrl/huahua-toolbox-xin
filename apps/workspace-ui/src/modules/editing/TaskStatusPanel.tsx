import { CheckCircle2, AlertTriangle, X } from "lucide-react";
import { fmtTime } from "@/core/format";
import { Progress } from "@/ui";
import { DiagnosticAlert } from "./DiagnosticAlert";
import type { EditTask } from "./useEditTask";
import s from "./editing.module.css";

/**
 * 任务状态条：执行中显示进度、失败显示诊断、成功显示最近一次结果摘要。
 * 剪辑类工具的后端接口都是同步执行（无任务轮询），因此执行中使用不确定进度条。
 */
export function TaskStatusPanel({ task, runningHint }: { task: EditTask; runningHint?: string }) {
  if (task.status === "idle") return null;
  if (task.status === "running") {
    return (
      <div className={s.taskRunning} role="status">
        <div className="hh-row hh-between">
          <span className="hh-strong">正在{task.label}…</span>
          <span className="hh-xs hh-subtle">{runningHint || "大批量素材可能需要几十秒，请勿关闭窗口"}</span>
        </div>
        <Progress indeterminate />
      </div>
    );
  }
  if (task.status === "error") {
    return <DiagnosticAlert error={task.error} title={`${task.label}失败`} onDismiss={task.reset} />;
  }
  if (!task.message) return null;
  const warn = task.tone === "warning";
  return (
    <div className={warn ? s.taskWarn : s.taskOk} role="status">
      {warn ? <AlertTriangle /> : <CheckCircle2 />}
      <span className="hh-grow">{task.message}</span>
      <span className="hh-xs hh-subtle">{fmtTime(task.at)}</span>
      <button type="button" className={s.taskClose} aria-label="关闭" title="关闭" onClick={task.reset}>
        <X />
      </button>
    </div>
  );
}
