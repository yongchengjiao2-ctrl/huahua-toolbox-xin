import { useCallback, useEffect, useRef, useState, type Dispatch, type ReactNode, type SetStateAction } from "react";
import { ChevronRight, Coins, Copy, Download, RotateCcw } from "lucide-react";
import { errMsg, saveBlob } from "@/core/api";
import { copyText } from "@/core/format";
import { useInterval } from "@/core/hooks";
import { useSession } from "@/core/session";
import { Alert, Button, EmptyState, IconButton, Panel, Progress, Skeleton, toast } from "@/ui";
import s from "./create.module.css";

/* ================================================================ 会话内草稿记忆
 * 与旧版 m5State.*Draft / *Result 语义一致：关闭窗口再打开，草稿与上次结果仍在（仅当前会话内存）。
 */
const memory = new Map<string, unknown>();
const PERSIST_PREFIX = "hh_persist_v1:";

function shouldPersistKey(key: string): boolean {
  return !key.endsWith(":result");
}

function readPersistedValue<T>(key: string): { found: boolean; value?: T } {
  if (memory.has(key)) {
    return { found: true, value: memory.get(key) as T };
  }
  if (typeof window !== "undefined" && shouldPersistKey(key)) {
    try {
      const raw = window.localStorage.getItem(PERSIST_PREFIX + key);
      if (raw !== null) {
        const parsed = JSON.parse(raw) as T;
        memory.set(key, parsed);
        return { found: true, value: parsed };
      }
    } catch {
      /* ignore corrupt or unavailable storage */
    }
  }
  return { found: false };
}

function writePersistedValue(key: string, value: unknown) {
  memory.set(key, value);
  if (typeof window !== "undefined" && shouldPersistKey(key)) {
    try {
      if (value === undefined) {
        window.localStorage.removeItem(PERSIST_PREFIX + key);
      } else {
        window.localStorage.setItem(PERSIST_PREFIX + key, JSON.stringify(value));
      }
    } catch {
      /* ignore quota errors */
    }
  }
}

export function useSessionState<T>(key: string, initial: T | (() => T)): [T, Dispatch<SetStateAction<T>>] {
  const [v, setV] = useState<T>(() => {
    const hit = readPersistedValue<T>(key);
    if (hit.found) return hit.value as T;
    return typeof initial === "function" ? (initial as () => T)() : initial;
  });
  useEffect(() => {
    writePersistedValue(key, v);
  }, [key, v]);
  return [v, setV];
}

/** 读写会话与本地持久记忆（组件外使用，例如导出目录统一落盘一次即可） */
export function setSessionMemory(key: string, v: unknown) {
  writePersistedValue(key, v);
}

/* ================================================================ 生成任务状态 */
export type GenStatus = "idle" | "running" | "done" | "error";

export interface Generation<T> {
  result: T | null;
  setResult: Dispatch<SetStateAction<T | null>>;
  status: GenStatus;
  error: unknown;
  startedAt: number;
  running: boolean;
  run: (fn: () => Promise<T>) => Promise<T | null>;
}

/** 统一的「生成」状态机：idle → running → done / error；结果按 key 保存在会话内存 */
export function useGeneration<T>(key: string): Generation<T> {
  const resultKey = `${key}:result`;
  const [result, setResult] = useSessionState<T | null>(resultKey, null);
  const [status, setStatus] = useState<GenStatus>(() => (memory.get(resultKey) ? "done" : "idle"));
  const [error, setError] = useState<unknown>(null);
  const [startedAt, setStartedAt] = useState(0);
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);

  const run = useCallback(
    async (fn: () => Promise<T>) => {
      setStatus("running");
      setError(null);
      setStartedAt(Date.now());
      try {
        const r = await fn();
        memory.set(resultKey, r);
        if (mounted.current) {
          setResult(r);
          setStatus("done");
        }
        return r;
      } catch (e) {
        if (mounted.current) {
          setError(e);
          setStatus("error");
        }
        toast.error(errMsg(e));
        return null;
      }
    },
    [resultKey, setResult]
  );

  return { result, setResult, status, error, startedAt, running: status === "running", run };
}

/* ================================================================ 首月限免（无积分制） */
export function refreshCredits() {
  useSession
    .getState()
    .refreshMembership()
    .catch(() => null);
}

/** 首月全功能免费开放期：不展示扣分提示 */
export function chargeNote(_res: any): string {
  return "";
}

/** 首月全功能免费开放期：隐藏积分消耗角标 */
export function CreditHint(_props: { scene?: string; text?: string }) {
  return null;
}

/* ================================================================ 布局 */
/** 工作台：左侧输入/参数，右侧生成结果；窄窗口自动上下堆叠 */
export function Workbench({ input, output, wide }: { input: ReactNode; output: ReactNode; wide?: boolean }) {
  return (
    <div className={`${s.bench} ${wide ? s.benchWide : ""}`}>
      <div className={s.benchInput}>{input}</div>
      <div className={s.benchOutput}>{output}</div>
    </div>
  );
}

/** 输入面板底部操作条：左侧积分提示，右侧按钮 */
export function RunBar({ hint, children }: { hint?: ReactNode; children: ReactNode }) {
  return (
    <div className={s.runBar}>
      {hint}
      <span className={s.runBarSpacer} />
      {children}
    </div>
  );
}

/** 「高级」折叠区（渐进披露） */
export function Advanced({ title = "高级选项", children, defaultOpen }: { title?: ReactNode; children: ReactNode; defaultOpen?: boolean }) {
  return (
    <details className={s.advanced} open={defaultOpen}>
      <summary>
        <ChevronRight />
        {title}
      </summary>
      <div className={s.advancedBody}>{children}</div>
    </details>
  );
}

/* ================================================================ 生成结果面板 */
export interface GenerationPanelProps {
  title: ReactNode;
  icon?: ReactNode;
  subtitle?: ReactNode;
  status: GenStatus;
  hasResult: boolean;
  error?: unknown;
  startedAt?: number;
  /** 生成中提示文案 */
  runningLabel?: ReactNode;
  emptyTitle?: ReactNode;
  emptyDescription?: ReactNode;
  emptyIcon?: ReactNode;
  /** 结果区右上角动作（复制全部 / 下载 / 再生成） */
  actions?: ReactNode;
  onRegenerate?: () => void;
  flush?: boolean;
  children?: ReactNode;
}

function Elapsed({ startedAt }: { startedAt: number }) {
  const [now, setNow] = useState(Date.now());
  useInterval(() => setNow(Date.now()), 1000);
  const sec = Math.max(0, Math.floor((now - startedAt) / 1000));
  return <span className={s.elapsed}>已用时 {sec}s</span>;
}

export function GenerationPanel({
  title,
  icon,
  subtitle,
  status,
  hasResult,
  error,
  startedAt = 0,
  runningLabel = "正在生成，请稍候…",
  emptyTitle = "结果会显示在这里",
  emptyDescription = "在左侧填写内容后点击生成",
  emptyIcon,
  actions,
  onRegenerate,
  flush,
  children,
}: GenerationPanelProps) {
  const running = status === "running";
  const headActions =
    hasResult && !running ? (
      <>
        {actions}
        {onRegenerate && <IconButton label="再生成一次" onClick={onRegenerate}><RotateCcw /></IconButton>}
      </>
    ) : undefined;
  return (
    <Panel title={title} icon={icon} subtitle={subtitle} actions={headActions} flush={flush && hasResult && !running}>
      {running ? (
        <div className={s.running} aria-busy="true">
          <div className={s.runningHead}>
            <span className="hh-spinner" />
            <strong>{runningLabel}</strong>
            {startedAt > 0 && <Elapsed startedAt={startedAt} />}
          </div>
          <Progress indeterminate />
          <Skeleton height={14} width="72%" />
          <Skeleton height={14} width="88%" />
          <Skeleton height={14} width="60%" />
        </div>
      ) : (
        <>
          {status === "error" && (
            <div style={{ padding: flush && hasResult ? 12 : 0, paddingBottom: hasResult ? 12 : 0 }}>
              <Alert
                tone="danger"
                title="生成失败"
                actions={
                  onRegenerate ? (
                    <Button size="sm" icon={<RotateCcw />} onClick={onRegenerate}>
                      重试
                    </Button>
                  ) : undefined
                }
              >
                {errMsg(error)}
                {hasResult ? "（下方保留了上一次的结果）" : ""}
              </Alert>
            </div>
          )}
          {hasResult ? children : status !== "error" && <EmptyState cat={!emptyIcon} icon={emptyIcon} title={emptyTitle} description={emptyDescription} />}
        </>
      )}
    </Panel>
  );
}

/* ================================================================ 小工具 */
export async function copyWithToast(text: string, okMsg = "已复制到剪贴板") {
  const ok = await copyText(String(text || ""));
  if (ok) toast.success(okMsg);
  else toast.error("复制失败，请手动选择文本复制");
}

export function CopyIconButton({ text, label = "复制" }: { text: string; label?: string }) {
  return (
    <IconButton label={label} size="sm" onClick={() => copyWithToast(text)}>
      <Copy />
    </IconButton>
  );
}

export function downloadText(content: string, fileName: string, mime = "text/plain;charset=utf-8") {
  saveBlob(new Blob([content], { type: mime }), fileName);
}

export function DownloadIconButton({ onClick, label = "下载" }: { onClick: () => void; label?: string }) {
  return (
    <IconButton label={label} size="sm" onClick={onClick}>
      <Download />
    </IconButton>
  );
}

/** 文件名安全化 */
export function safeName(name: string, fallback = "huahua"): string {
  const n = String(name || "").replace(/[\\/:*?"<>|\r\n]+/g, "_").trim();
  return n || fallback;
}

/** 逗号（中英文）分隔 → 去空数组 */
export function splitList(raw: string): string[] {
  return String(raw || "")
    .split(/[,，、]/)
    .map((x) => x.trim())
    .filter(Boolean);
}
