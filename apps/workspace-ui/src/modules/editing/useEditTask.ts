import { useCallback, useEffect, useRef, useState } from "react";
import { errMsg } from "@/core/api";
import { toast } from "@/ui";
import { extractDiagnostic } from "./DiagnosticAlert";

export type TaskStatus = "idle" | "running" | "success" | "error";

export interface TaskState {
  status: TaskStatus;
  /** 正在执行的动作键（用于让对应按钮显示 loading） */
  key: string | null;
  label: string;
  message: string;
  tone: "success" | "warning";
  error: unknown;
  at: number;
}

export type SuccessMsg = string | { text: string; tone?: "success" | "warning" } | undefined | null | void;

export interface RunOptions<T> {
  /** 成功提示：字符串或基于返回值的函数；返回 warning 语气时以警告 toast 呈现 */
  success?: SuccessMsg | ((r: T) => SuccessMsg);
  /** 失败时的 toast 标题（默认使用 label） */
  errorTitle?: string;
}

const IDLE: TaskState = { status: "idle", key: null, label: "", message: "", tone: "success", error: null, at: 0 };

/** 统一提示错误：带诊断建议（err.diagnostic.actionableHint）时优先展示中文排障建议 */
export function notifyError(e: unknown, title?: string) {
  const diag = extractDiagnostic(e);
  const hint = diag && diag.actionableHint ? String(diag.actionableHint).trim() : "";
  if (hint) toast.error(hint, { title: title || errMsg(e) });
  else toast.error(errMsg(e), title ? { title } : undefined);
}

/**
 * 剪辑工具通用任务执行器：管理「执行中 / 成功 / 失败」三态、按钮 loading 与错误诊断。
 *   const task = useEditTask();
 *   task.run("scan", "扫描草稿", () => api.get(...), { success: (r) => `已扫描 ${r.drafts.length} 份` })
 */
export function useEditTask() {
  const [st, setSt] = useState<TaskState>(IDLE);
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);

  const run = useCallback(async <T,>(key: string, label: string, fn: () => Promise<T>, opts: RunOptions<T> = {}): Promise<T | undefined> => {
    setSt({ status: "running", key, label, message: "", tone: "success", error: null, at: Date.now() });
    try {
      const r = await fn();
      const raw = typeof opts.success === "function" ? (opts.success as (r: T) => SuccessMsg)(r) : opts.success;
      const msg = !raw ? null : typeof raw === "string" ? { text: raw, tone: "success" as const } : { text: raw.text, tone: raw.tone || "success" };
      if (mounted.current) setSt({ status: "success", key: null, label, message: msg ? msg.text : "", tone: msg ? msg.tone : "success", error: null, at: Date.now() });
      if (msg) (msg.tone === "warning" ? toast.warning : toast.success)(msg.text);
      return r;
    } catch (e) {
      if (mounted.current) setSt({ status: "error", key: null, label, message: errMsg(e), tone: "success", error: e, at: Date.now() });
      notifyError(e, opts.errorTitle || `${label}失败`);
      return undefined;
    }
  }, []);

  const reset = useCallback(() => setSt(IDLE), []);
  const busy = st.status === "running";
  const isBusy = useCallback((k: string) => st.status === "running" && st.key === k, [st]);

  return { ...st, busy, isBusy, run, reset };
}

export type EditTask = ReturnType<typeof useEditTask>;
