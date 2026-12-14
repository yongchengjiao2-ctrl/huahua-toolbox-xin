import { AlertTriangle, X } from "lucide-react";
import { useEffect } from "react";
import { create } from "zustand";

/** 确认框：替代系统 confirm（WebView2 里系统框出现在窗口顶端、颜色也不对）。居中，和软件同一套样式 */
type Ask = { title: string; body?: string; ok?: string; danger?: boolean };
type State = { ask: (Ask & { resolve: (v: boolean) => void }) | null };
const useConfirm = create<State>(() => ({ ask: null }));

export function ask(o: Ask | string): Promise<boolean> {
  const a = typeof o === "string" ? { title: o } : o;
  return new Promise((resolve) => {
    useConfirm.getState().ask?.resolve(false);
    useConfirm.setState({ ask: { ...a, resolve } });
  });
}

export function ConfirmHost() {
  const a = useConfirm((s) => s.ask);
  const close = (v: boolean) => {
    a?.resolve(v);
    useConfirm.setState({ ask: null });
  };
  useEffect(() => {
    if (!a) return;
    const k = (e: KeyboardEvent) => {
      if (e.key === "Escape") { e.stopPropagation(); close(false); }
      if (e.key === "Enter") { e.stopPropagation(); close(true); }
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
          <button className={`btn ${a.danger ? "btn-danger" : "btn-glow"}`} autoFocus onClick={() => close(true)}>{a.ok || "确定"}</button>
        </div>
      </div>
    </div>
  );
}
