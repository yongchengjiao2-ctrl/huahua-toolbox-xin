import { AlertTriangle, X } from "lucide-react";
import { useEffect } from "react";
import { create } from "zustand";

/** 确认框：替代系统 confirm（WebView2 里系统框出现在窗口顶端、颜色也不对）。居中，和软件同一套样式 */
type Option = { id: string; label: string; danger?: boolean };
type Ask = { title: string; body?: string; ok?: string; danger?: boolean; options?: Option[] };
type State = { ask: (Ask & { resolve: (v: boolean | string) => void }) | null };
const useConfirm = create<State>(() => ({ ask: null }));

export function ask(o: Ask | string): Promise<boolean> {
  const a = typeof o === "string" ? { title: o } : o;
  return open(a).then((v) => v === true);
}

/** 几选一；取消或按 Esc 返回 null */
export function choose(o: Ask & { options: Option[] }): Promise<string | null> {
  return open(o).then((v) => (typeof v === "string" ? v : null));
}

function open(a: Ask): Promise<boolean | string> {
  return new Promise((resolve) => {
    useConfirm.getState().ask?.resolve(false);
    useConfirm.setState({ ask: { ...a, resolve } });
  });
}

export function ConfirmHost() {
  const a = useConfirm((s) => s.ask);
  const close = (v: boolean | string) => {
    a?.resolve(v);
    useConfirm.setState({ ask: null });
  };
  useEffect(() => {
    if (!a) return;
    const k = (e: KeyboardEvent) => {
      if (e.key === "Escape") { e.stopPropagation(); close(false); }
      if (e.key === "Enter" && !a.options) { e.stopPropagation(); close(true); }
    };
    window.addEventListener("keydown", k, true);
    return () => window.removeEventListener("keydown", k, true);
  });
  if (!a) return null;
  return (
    <div className="modal-mask confirm-mask" onClick={() => close(false)}>
      <div className="modal confirm-box" onClick={(e) => e.stopPropagation()}>
        <button className="btn ghost icon confirm-x" onClick={() => close(false)}><X /></button>
        <div className={`confirm-ic ${a.danger ? "danger" : ""}`}><AlertTriangle /></div>
        <b>{a.title}</b>
        {a.body && <p>{a.body}</p>}
        <div className="confirm-ft">
          <button className="btn" onClick={() => close(false)}>取消</button>
          {a.options ? a.options.map((o, i) => (
            <button key={o.id} className={`btn ${o.danger ? "btn-danger" : ""}`} autoFocus={i === 0} onClick={() => close(o.id)}>{o.label}</button>
          )) : <button className={`btn ${a.danger ? "btn-danger" : "btn-glow"}`} autoFocus onClick={() => close(true)}>{a.ok || "确定"}</button>}
        </div>
      </div>
    </div>
  );
}
