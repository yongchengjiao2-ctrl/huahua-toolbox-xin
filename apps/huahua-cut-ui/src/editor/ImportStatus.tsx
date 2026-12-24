import { X } from "lucide-react";
import { useState } from "react";
import { cancelImport, clearFailed, isStaged, retryFailed, useImports } from "@/lib/imports";
import { useCut } from "@/lib/store";

const base = (p: string) => p.split(/[\\/]/).filter(Boolean).pop() || p;
const SHOW = 4;

/** 素材栏顶上的导入进度和没导进去的文件。在哪个分页都看得到 */
export function ImportStatus() {
  const pid = useCut((s) => s.project!.id);
  const jobs = useImports((s) => s.jobs);
  const failed = useImports((s) => s.failed[pid]);
  const [all, setAll] = useState(false);
  const mine = jobs.filter((j) => j.projectId === pid);
  const now = mine.find((j) => j.started) || mine[0];
  const behind = mine.length - 1;
  if (!now && !failed?.length) return null;
  const retry = failed?.some((f) => !isStaged(f.path));
  return (
    <div className="imp" aria-live="polite">
      {now && (
        <div className="imp-run" data-import-progress>
          <span>{now.held ? "正在执行剪辑计划，结束后自动导入" : now.total ? `正在导入 ${Math.min(now.done + 1, now.total)} / ${now.total}` : now.started ? "正在查看文件" : "等待导入"}{behind > 0 && `，后面还有 ${behind} 批`}</span>
          <button type="button" aria-label="取消导入" title="取消导入" onClick={() => cancelImport(now.batch)}><X /></button>
          {now.name && <small title={now.name}>{now.name}</small>}
          <progress max={Math.max(1, now.total)} value={now.total ? now.done : undefined} aria-label="导入进度" />
        </div>
      )}
      {!!failed?.length && (
        <div className="imp-bad" data-import-failed>
          <header><b>{failed.length} 个没有导入</b><button type="button" aria-label="关闭" onClick={() => clearFailed(pid)}><X /></button></header>
          <ul>
            {(all ? failed : failed.slice(0, SHOW)).map((f) => (
              <li key={f.path} title={f.path}><b>{base(f.path)}</b><span>{f.error}</span></li>
            ))}
          </ul>
          <footer>
            {retry ? <button type="button" className="btn" onClick={() => retryFailed(pid)}>重试</button> : <span>请重新选择这些文件</span>}
            {failed.length > SHOW && <button type="button" className="btn ghost" onClick={() => setAll(!all)}>{all ? "收起" : `全部 ${failed.length} 个`}</button>}
          </footer>
        </div>
      )}
    </div>
  );
}
