import { Wand2, X } from "lucide-react";
import { useEffect, useState } from "react";
import { useCut } from "@/lib/store";

/** 两步之间停这么久还算在剪，工具要想一想才会提交下一批 */
const QUIET_MS = 15000;

/** 外接工具在剪另一份草稿：给一个明显的入口，不抢走用户正在改的 */
export function ElsewhereNotice() {
  const job = useCut((s) => s.aiElsewhere);
  const running = useCut((s) => !!(s.aiElsewhere && s.running[s.aiElsewhere.id]));
  const { dismissElsewhere, goElsewhere } = useCut.getState();
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    if (!job) return;
    setNow(Date.now());
    const t = window.setInterval(() => setNow(Date.now()), 3000);
    return () => window.clearInterval(t);
  }, [job]);
  if (!job) return null;
  const live = running || now - job.at < QUIET_MS;
  return (
    <div className="elsewhere" role="status">
      <Wand2 aria-hidden />
      <span>{live ? "AI 正在剪辑" : "AI 剪过了"}《<b>{job.name}</b>》</span>
      <button type="button" className="btn btn-primary" onClick={() => void goElsewhere()}>去看看</button>
      <button type="button" className="elsewhere__x" aria-label="关闭提示" onClick={dismissElsewhere}><X /></button>
    </div>
  );
}
