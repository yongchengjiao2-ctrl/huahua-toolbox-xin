import { CheckCircle2, CircleAlert, Clapperboard, FolderOpen, ListVideo, Play, RotateCcw, Square, Trash2, X } from "lucide-react";
import { useEffect, useRef } from "react";
import { api } from "@/lib/api";
import { native } from "@/lib/native";
import { useCut } from "@/lib/store";
import type { ExportJob } from "@/lib/types";
import { shortDur } from "@/lib/util";
import { fmtBytes } from "./ExportModal";

const base = (p: string) => p.split(/[\\/]/).pop() || p;

function eta(s?: number) {
  if (!s || !isFinite(s)) return "";
  if (s < 60) return `剩余 ${Math.max(1, Math.round(s))} 秒`;
  return `剩余 ${Math.floor(s / 60)} 分 ${Math.round(s % 60)} 秒`;
}

function spec(j: ExportJob) {
  const o = j.options;
  if (o.format === "mp3" || o.format === "wav") return `${o.format.toUpperCase()} · ${shortDur(j.durationUs)}`;
  if (o.format === "jianying") return `剪映草稿 · ${j.width}×${j.height} · ${shortDur(j.durationUs)}`;
  return `${j.width}×${j.height} · ${j.fps}fps · ${o.format.toUpperCase()} · ${shortDur(j.durationUs)}`;
}

function Row({ j }: { j: ExportJob }) {
  const toast = useCut((s) => s.toast);
  const act = (f: () => Promise<unknown>) => f().catch((e: Error) => toast(e.message, "err"));
  const live = j.status === "running" || j.status === "queued";
  return (
    <div className={`xq-row ${j.status}`}>
      <div className="xq-ic">
        {j.status === "done" ? <CheckCircle2 /> : j.status === "failed" ? <CircleAlert /> : j.status === "canceled" ? <Square /> : <div className="xq-spin" />}
      </div>
      <div className="xq-main">
        <div className="xq-name" title={j.output}>{base(j.output)}</div>
        <div className="xq-sub">
          {spec(j)}
          {j.by && j.by !== "ui" && <span className="chip cy">{j.by}</span>}
        </div>
        {live && (
          <>
            <div className="xq-bar"><i style={{ width: `${Math.round(j.progress * 100)}%` }} /></div>
            <div className="xq-sub">
              <span>{j.status === "queued" ? "排队中" : j.stage}</span>
              <span className="grow" />
              {j.status === "running" && <span>{Math.round(j.progress * 100)}%{j.speed ? ` · ${j.speed.toFixed(1)}x` : ""} {eta(j.etaSec)}</span>}
            </div>
          </>
        )}
        {j.status === "done" && <div className="xq-sub ok">{j.sizeBytes ? fmtBytes(j.sizeBytes) : ""}{j.encoder ? ` · ${j.encoder}` : ""}</div>}
        {j.status === "failed" && <div className="xq-sub err" title={j.error}>{j.error}</div>}
        {j.warnings?.map((w) => <div key={w} className="xq-sub warn">{w}</div>)}
      </div>
      <div className="xq-act">
        {j.status === "done" && (
          <>
            {j.options.format === "jianying" ? (
              <button className="btn ghost icon" title="打开剪映" onClick={() => act(() => api.launchJianying())}><Clapperboard /></button>
            ) : (
              <button className="btn ghost icon" title="播放" onClick={() => native.openPath(j.output)}><Play /></button>
            )}
            <button className="btn ghost icon" title="打开文件夹" onClick={() => (j.options.format === "jianying" ? native.openPath(j.output) : native.revealPath(j.output))}><FolderOpen /></button>
          </>
        )}
        {(j.status === "failed" || j.status === "canceled") && <button className="btn ghost icon" title="重试" onClick={() => act(() => api.exportRetry(j.id))}><RotateCcw /></button>}
        {live ? (
          <button className="btn ghost icon" title="取消" onClick={() => act(() => api.exportCancel(j.id))}><X /></button>
        ) : (
          <button className="btn ghost icon" title="移除记录" onClick={() => act(() => api.exportRemove(j.id))}><Trash2 /></button>
        )}
      </div>
    </div>
  );
}

/** 标题栏上的导出队列按钮 + 下拉面板 */
export function ExportQueue() {
  const jobs = useCut((s) => s.exports);
  const open = useCut((s) => s.queueOpen);
  const setOpen = useCut((s) => s.setQueueOpen);
  const ref = useRef<HTMLDivElement>(null);
  const live = jobs.filter((j) => j.status === "running" || j.status === "queued");
  const running = jobs.find((j) => j.status === "running");

  useEffect(() => {
    if (!open) return;
    const h = (e: MouseEvent) => !ref.current?.contains(e.target as Node) && setOpen(false);
    window.addEventListener("mousedown", h);
    return () => window.removeEventListener("mousedown", h);
  }, [open, setOpen]);

  if (!jobs.length) return null;
  const pct = running ? Math.round(running.progress * 100) : 0;
  return (
    <div className="xq" ref={ref}>
      <button className={`btn ${open ? "on" : ""} ${running ? "xq-live" : ""}`} onClick={() => setOpen(!open)} title="导出队列">
        {running ? (
          <span className="xq-ring" style={{ "--p": pct } as React.CSSProperties}><b>{pct}</b></span>
        ) : (
          <ListVideo />
        )}
        {live.length > 0 ? <span className="chip hot">{live.length}</span> : "导出"}
      </button>
      {open && (
        <div className="xq-pop">
          <div className="xq-hd">
            导出队列
            <span className="grow" />
            {jobs.some((j) => j.status !== "running" && j.status !== "queued") && (
              <button className="btn ghost" onClick={() => api.exportClear()}>清空记录</button>
            )}
          </div>
          <div className="xq-list">
            {jobs.map((j) => <Row key={j.id} j={j} />)}
          </div>
          <div className="xq-ft">{live.length ? `${live.length} 个任务 · 总时长 ${shortDur(live.reduce((n, j) => n + j.durationUs, 0))}` : `共 ${jobs.length} 条 · 已导出 ${jobs.filter((j) => j.status === "done").length} 个`}</div>
        </div>
      )}
    </div>
  );
}
