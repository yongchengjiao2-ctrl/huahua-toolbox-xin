import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import {
  AlertCircle,
  ArrowUpRight,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  GripHorizontal,
  Loader2,
  X,
} from "lucide-react";
import { clsx, fmtBytes } from "@/core/format";
import { navigate } from "@/core/router";

export const BG_TASK_UPDATE_EVENT = "huahua:bg-task-update";

export interface BgTaskUpdateDetail {
  id: string;
  title: string;
  status: "running" | "done" | "error";
  progress?: number;
  message?: string;
  toolId?: string;
  freedBytes?: number;
}

interface TrackedBgTask extends BgTaskUpdateDetail {
  updatedAt: number;
}

export function dispatchBgTaskUpdate(detail: BgTaskUpdateDetail) {
  if (typeof window === "undefined") return;
  window.dispatchEvent(new CustomEvent<BgTaskUpdateDetail>(BG_TASK_UPDATE_EVENT, { detail }));
}

export function BackgroundTaskFloater() {
  const [tasks, setTasks] = useState<TrackedBgTask[]>([]);
  const [collapsed, setCollapsed] = useState(false);
  const [offset, setOffset] = useState<{ dx: number; dy: number }>({ dx: 0, dy: 0 });
  const dragRef = useRef<{ startX: number; startY: number; baseDx: number; baseDy: number } | null>(null);

  useEffect(() => {
    const onUpdate = (ev: Event) => {
      const detail = (ev as CustomEvent<BgTaskUpdateDetail>)?.detail;
      if (!detail || !detail.id) return;
      const cleanProgress =
        typeof detail.progress === "number" && Number.isFinite(detail.progress)
          ? Math.max(0, Math.min(100, detail.progress))
          : detail.status === "done"
            ? 100
            : undefined;

      setTasks((prev) => {
        const idx = prev.findIndex((t) => t.id === detail.id);
        const nextItem: TrackedBgTask = {
          ...(idx >= 0 ? prev[idx] : {}),
          ...detail,
          progress: cleanProgress ?? (idx >= 0 ? prev[idx].progress : undefined),
          updatedAt: Date.now(),
        };
        if (idx >= 0) {
          const copy = [...prev];
          copy[idx] = nextItem;
          return copy;
        }
        return [nextItem, ...prev].slice(0, 8);
      });
    };

    window.addEventListener(BG_TASK_UPDATE_EVENT, onUpdate);
    return () => window.removeEventListener(BG_TASK_UPDATE_EVENT, onUpdate);
  }, []);

  const dismissTask = useCallback((id: string) => {
    setTasks((prev) => prev.filter((t) => t.id !== id));
  }, []);

  const dismissAll = useCallback(() => {
    setTasks([]);
    setOffset({ dx: 0, dy: 0 });
  }, []);

  const onDragStart = (e: React.PointerEvent<HTMLDivElement>) => {
    if ((e.target as HTMLElement)?.closest("button")) return;
    e.currentTarget.setPointerCapture(e.pointerId);
    dragRef.current = {
      startX: e.clientX,
      startY: e.clientY,
      baseDx: offset.dx,
      baseDy: offset.dy,
    };
  };

  const onDragMove = (e: React.PointerEvent<HTMLDivElement>) => {
    const st = dragRef.current;
    if (!st) return;
    const maxLeft = -(window.innerWidth - 340);
    const maxTop = -(window.innerHeight - 160);
    const nextDx = Math.min(12, Math.max(maxLeft, st.baseDx + (e.clientX - st.startX)));
    const nextDy = Math.min(24, Math.max(maxTop, st.baseDy + (e.clientY - st.startY)));
    setOffset({ dx: nextDx, dy: nextDy });
  };

  const onDragEnd = () => {
    dragRef.current = null;
  };

  const summary = useMemo(() => {
    const running = tasks.filter((t) => t.status === "running");
    const primary = running[0] || tasks[0];
    return { runningCount: running.length, primary };
  }, [tasks]);

  if (tasks.length === 0 || !summary.primary) return null;

  const floaterStyle: React.CSSProperties = {
    transform: offset.dx || offset.dy ? `translate(${offset.dx}px, ${offset.dy}px)` : undefined,
  };

  if (collapsed) {
    const p = summary.primary;
    return createPortal(
      <div className="hh-bg-floater hh-bg-floater--pill" style={floaterStyle} role="status" aria-live="polite">
        <button
          type="button"
          className="hh-bg-floater__pill-btn"
          onClick={() => setCollapsed(false)}
          title="展开后台任务小窗"
        >
          {p.status === "running" ? (
            <Loader2 size={14} className="hh-bg-floater__spin" />
          ) : p.status === "error" ? (
            <AlertCircle size={14} className="hh-bg-floater__err" />
          ) : (
            <CheckCircle2 size={14} className="hh-bg-floater__ok" />
          )}
          <span className="hh-ellipsis" style={{ maxWidth: 180 }}>
            {p.title}
          </span>
          {typeof p.progress === "number" && (
            <strong className="hh-bg-floater__pct">{Math.round(p.progress)}%</strong>
          )}
          {tasks.length > 1 && <span className="hh-bg-floater__count">+{tasks.length - 1}</span>}
          <ChevronUp size={13} />
        </button>
        <button
          type="button"
          className="hh-bg-floater__pill-close"
          onClick={dismissAll}
          aria-label="关闭后台任务浮窗"
          title="关闭浮窗"
        >
          <X size={12} />
        </button>
      </div>,
      document.body
    );
  }

  return createPortal(
    <aside
      className="hh-bg-floater"
      style={floaterStyle}
      aria-label="后台任务进度小窗"
      role="status"
      aria-live="polite"
    >
      <div
        className="hh-bg-floater__head"
        onPointerDown={onDragStart}
        onPointerMove={onDragMove}
        onPointerUp={onDragEnd}
        onPointerCancel={onDragEnd}
      >
        <div className="hh-bg-floater__head-title">
          <GripHorizontal size={13} className="hh-subtle" />
          <span>
            后台任务
            {summary.runningCount > 0 ? ` · 进行中 (${summary.runningCount})` : ` (${tasks.length})`}
          </span>
        </div>
        <div className="hh-bg-floater__head-ops">
          <button
            type="button"
            className="hh-bg-floater__icon-btn"
            onClick={() => setCollapsed(true)}
            title="收起为迷你胶囊"
            aria-label="收起为迷你胶囊"
          >
            <ChevronDown size={14} />
          </button>
          <button
            type="button"
            className="hh-bg-floater__icon-btn"
            onClick={dismissAll}
            title="关闭浮窗（不影响后台继续执行）"
            aria-label="关闭后台任务浮窗"
          >
            <X size={14} />
          </button>
        </div>
      </div>

      <div className="hh-bg-floater__list">
        {tasks.map((task) => {
          const pct = typeof task.progress === "number" ? Math.round(task.progress) : task.status === "done" ? 100 : null;
          return (
            <div key={task.id} className={clsx("hh-bg-task", `hh-bg-task--${task.status}`)}>
              <div className="hh-bg-task__top">
                <span className="hh-bg-task__status-ic">
                  {task.status === "running" ? (
                    <Loader2 size={14} className="hh-bg-floater__spin" />
                  ) : task.status === "error" ? (
                    <AlertCircle size={14} className="hh-bg-floater__err" />
                  ) : (
                    <CheckCircle2 size={14} className="hh-bg-floater__ok" />
                  )}
                </span>
                <span className="hh-bg-task__title hh-ellipsis" title={task.title}>
                  {task.title}
                </span>
                {pct !== null && <span className="hh-bg-task__pct">{pct}%</span>}
                <button
                  type="button"
                  className="hh-bg-task__close"
                  onClick={() => dismissTask(task.id)}
                  aria-label={`移除任务 ${task.title}`}
                  title="移除此项提示"
                >
                  <X size={12} />
                </button>
              </div>

              <div className="hh-bg-task__bar">
                <div
                  className={clsx(
                    "hh-bg-task__bar-fill",
                    task.status === "running" && pct === null && "hh-bg-task__bar-fill--indeterminate"
                  )}
                  style={{ width: pct !== null ? `${pct}%` : "42%" }}
                />
              </div>

              {(task.message || (task.freedBytes && task.freedBytes > 0) || task.toolId) && (
                <div className="hh-bg-task__foot">
                  <span className="hh-bg-task__msg hh-ellipsis" title={task.message}>
                    {task.message ||
                      (task.status === "done" ? "处理已完成" : task.status === "error" ? "任务异常中断" : "后台处理中…")}
                    {task.freedBytes && task.freedBytes > 0 ? ` · 已释放 ${fmtBytes(task.freedBytes)}` : ""}
                  </span>
                  {task.toolId && (
                    <button
                      type="button"
                      className="hh-bg-task__jump"
                      onClick={() => navigate(task.toolId!)}
                    >
                      <span>查看详情</span>
                      <ArrowUpRight size={11} />
                    </button>
                  )}
                </div>
              )}
            </div>
          );
        })}
      </div>
    </aside>,
    document.body
  );
}
