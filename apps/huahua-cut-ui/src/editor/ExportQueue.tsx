import { CheckCircle2, CircleAlert, Clapperboard, FolderOpen, ListVideo, Play, RotateCcw, Square, Trash2, X } from "lucide-react";
import { useRef } from "react";
import { Button, IconButton, Popover, Progress } from "@hh/ui";
import { api } from "@/lib/api";
import { native } from "@/lib/native";
import { useCut } from "@/lib/store";
import type { ExportJob } from "@/lib/types";
import { shortDur } from "@/lib/util";
import { ratioLabel } from "@/home/NewWizard";
import { fmtBytes } from "./ExportModal";
import { stamp } from "./region";

const base = (p: string) => p.split(/[\\/]/).pop() || p;

function eta(s?: number) {
  if (!s || !isFinite(s)) return "";
  if (s < 60) return `剩余 ${Math.max(1, Math.round(s))} 秒`;
  return `剩余 ${Math.floor(s / 60)} 分 ${Math.round(s % 60)} 秒`;
}

function spec(j: ExportJob) {
  const o = j.options;
  if (o.format === "mp3" || o.format === "wav") return `${o.format.toUpperCase()} · ${shortDur(j.durationUs)}`;
  return [o.format === "jianying" ? "剪映草稿" : o.format.toUpperCase(), j.ratio && ratioLabel(j.ratio), `${j.width}×${j.height}`, `${j.fps} 帧`, shortDur(j.durationUs)].filter(Boolean).join(" · ");
}

/** 比例和工程不同时画面怎么处理的 */
function reshaped({ options: o }: ExportJob) {
  if (!o.ratio || !o.fit) return "";
  return o.fit === "crop" ? "画面裁切填满" : `画面完整显示，空白处${o.fill === "blur" ? "模糊背景" : "黑色"}`;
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
          {j.by && j.by !== "ui" && <span className="xq-by">{j.by}</span>}
        </div>
        {reshaped(j) && <div className="xq-sub">{reshaped(j)}</div>}
        {!!j.options.endUs && <div className="xq-sub">选定区域 {stamp(j.options.startUs || 0)}–{stamp(j.options.endUs)}</div>}
        {live && (
          <>
            <Progress value={j.status === "queued" ? undefined : Math.round(j.progress * 100)} tone="info" size="sm" />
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
              <IconButton size="sm" label="打开剪映" icon={<Clapperboard />} onClick={() => act(() => api.launchJianying())} />
            ) : (
              <IconButton size="sm" label="播放" icon={<Play />} onClick={() => native.openPath(j.output)} />
            )}
            <IconButton size="sm" label="打开文件夹" icon={<FolderOpen />} onClick={() => (j.options.format === "jianying" ? native.openPath(j.output) : native.revealPath(j.output))} />
          </>
        )}
        {(j.status === "failed" || j.status === "canceled") && <IconButton size="sm" label="重试" icon={<RotateCcw />} onClick={() => act(() => api.exportRetry(j.id))} />}
        {live ? (
          <IconButton size="sm" label="取消" icon={<X />} onClick={() => act(() => api.exportCancel(j.id))} />
        ) : (
          <IconButton size="sm" label="移除记录" icon={<Trash2 />} onClick={() => act(() => api.exportRemove(j.id))} />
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
  const ref = useRef<HTMLButtonElement>(null);
  const live = jobs.filter((j) => j.status === "running" || j.status === "queued");
  const running = jobs.find((j) => j.status === "running");

  const pct = running ? Math.round(running.progress * 100) : 0;
  return (
    <div className={`xq ${jobs.length ? "" : "xq--none"}`}>
      <button type="button" ref={ref} className={`ic xq-btn ${running ? "xq-live" : ""}`} aria-expanded={open} aria-label={live.length ? `导出队列，${live.length} 个进行中` : "导出队列"} title="导出队列" onClick={() => setOpen(!open)}>
        {running ? <span className="xq-ring" style={{ "--p": pct } as React.CSSProperties}><b>{pct}</b></span> : <ListVideo />}
        {live.length > 1 && <i className="xq-n">{live.length}</i>}
      </button>
      <Popover open={open} onClose={() => setOpen(false)} anchor={ref} placement="bottom-end" className="xq-pop" role="dialog">
        <div className="xq-hd">
          导出队列
          <span className="grow" />
          {jobs.some((j) => j.status !== "running" && j.status !== "queued") && (
            <Button size="sm" variant="ghost" onClick={() => api.exportClear()}>清空记录</Button>
          )}
        </div>
        <div className="xq-list">
          {jobs.map((j) => <Row key={j.id} j={j} />)}
          {!jobs.length && <p className="xq-none">还没有导出过。在剪辑台点右上角「导出」，进度会显示在这里。</p>}
        </div>
        {jobs.length > 0 && <div className="xq-ft">{live.length ? `${live.length} 个任务 · 总时长 ${shortDur(live.reduce((n, j) => n + j.durationUs, 0))}` : `共 ${jobs.length} 条 · 已导出 ${jobs.filter((j) => j.status === "done").length} 个`}</div>}
      </Popover>
    </div>
  );
}
