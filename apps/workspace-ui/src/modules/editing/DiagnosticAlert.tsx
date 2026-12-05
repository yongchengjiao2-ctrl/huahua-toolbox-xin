import type { ReactNode } from "react";
import { X } from "lucide-react";
import { errMsg } from "@/core/api";
import { Alert, IconButton, KeyValue } from "@/ui";
import s from "./editing.module.css";

export interface Diagnostic {
  actionableHint?: string;
  stage?: string;
  httpStatus?: number | string;
  latencyMs?: number | string;
  resolvedUrl?: string;
  upstreamCode?: string;
  upstreamMessage?: string;
  [k: string]: any;
}

/** 从错误对象中提取后端诊断信息（err.diagnostic / payload.diagnostic / payload.task.diagnostic），与旧版一致 */
export function extractDiagnostic(err: any): Diagnostic | null {
  if (!err) return null;
  if (err.diagnostic && typeof err.diagnostic === "object") return err.diagnostic;
  if (err.payload && err.payload.diagnostic && typeof err.payload.diagnostic === "object") return err.payload.diagnostic;
  if (err.payload && err.payload.task && err.payload.task.diagnostic && typeof err.payload.task.diagnostic === "object") return err.payload.task.diagnostic;
  return null;
}

/** 错误提示条：有诊断信息时展示中文排障建议，技术细节收进可展开区域 */
export function DiagnosticAlert({ error, title = "操作失败", onDismiss, actions }: { error: unknown; title?: ReactNode; onDismiss?: () => void; actions?: ReactNode }) {
  if (!error) return null;
  const diag = extractDiagnostic(error);
  const msg = errMsg(error);
  const hint = diag && diag.actionableHint ? String(diag.actionableHint).trim() : "";
  const details: Array<[ReactNode, ReactNode]> = [];
  if (diag) {
    if (diag.stage) details.push(["诊断阶段", <code className="hh-mono">{diag.stage}</code>]);
    if (diag.httpStatus) details.push(["HTTP 状态", <code className="hh-mono">{String(diag.httpStatus)}</code>]);
    if (diag.latencyMs) details.push(["耗时", `${diag.latencyMs} ms`]);
    if (diag.resolvedUrl) details.push(["请求地址", <code className="hh-mono">{diag.resolvedUrl}</code>]);
    if (diag.upstreamCode) details.push(["上游错误码", <code className="hh-mono">{diag.upstreamCode}</code>]);
    if (diag.upstreamMessage && diag.upstreamMessage !== msg) details.push(["上游原文", diag.upstreamMessage]);
  }
  return (
    <Alert
      tone="danger"
      title={title}
      actions={
        <>
          {actions}
          {onDismiss && (
            <IconButton label="关闭" size="sm" onClick={onDismiss}>
              <X />
            </IconButton>
          )}
        </>
      }
    >
      {hint ? (
        <>
          <div className={s.diagHint}>{hint}</div>
          <div className="hh-small hh-muted">错误详情：{msg}</div>
        </>
      ) : (
        <div>{msg}</div>
      )}
      {details.length > 0 && (
        <details className={s.diagDetails}>
          <summary>技术详情</summary>
          <KeyValue items={details} />
        </details>
      )}
    </Alert>
  );
}
