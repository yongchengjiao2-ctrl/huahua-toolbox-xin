import { Minus, Square, X } from "lucide-react";
import { isHost, native } from "@/lib/native";
import { useCut } from "@/lib/store";

/** 无边框窗口的最小化 / 最大化 / 关闭。浏览器里没有宿主窗口，不显示 */
export function WinButtons() {
  if (!isHost) return null;
  return (
    <div className="winbtns">
      <button onClick={() => native.windowAction("min")} title="最小化"><Minus size={15} /></button>
      <button onClick={() => native.windowAction("max")} title="最大化"><Square size={12} /></button>
      <button className="close" onClick={() => native.windowAction("close")} title="关闭"><X size={16} /></button>
    </div>
  );
}

export function Toasts() {
  const toasts = useCut((s) => s.toasts);
  return (
    <div className="toasts">
      {toasts.map((t) => (
        <div key={t.id} className={`toast ${t.tone || ""}`}>{t.text}</div>
      ))}
    </div>
  );
}


/** 在屏幕坐标处迸发一小圈白点 */
export function burst(x: number, y: number, n = 8) {
  n = Math.min(n, 8);
  if (document.body.classList.contains("fx-low")) return;
  const el = document.createElement("div");
  el.className = "burst";
  el.style.left = `${x}px`;
  el.style.top = `${y}px`;
  for (let i = 0; i < n; i++) {
    const p = document.createElement("i");
    const a = (i / n) * Math.PI * 2 + Math.random() * 0.4;
    const d = 14 + Math.random() * 20;
    p.style.background = "var(--hh-text)";
    p.style.setProperty("--dx", `${Math.cos(a) * d}px`);
    p.style.setProperty("--dy", `${Math.sin(a) * d}px`);
    el.appendChild(p);
  }
  document.body.appendChild(el);
  window.setTimeout(() => el.remove(), 800);
}
