import { Minus, Square, X } from "lucide-react";
import type { ReactNode } from "react";
import { native } from "@/lib/native";
import { useCut } from "@/lib/store";

export function Aurora() {
  return (
    <div className="aurora">
      <i />
      <i />
      <i />
    </div>
  );
}

export function Logo() {
  return (
    <div className="brand">
      <div className="logo">
        <svg viewBox="0 0 24 24" fill="currentColor">
          {[0, 72, 144, 216, 288].map((r) => (
            <ellipse key={r} cx="12" cy="6.6" rx="3" ry="5" transform={`rotate(${r} 12 12)`} opacity="0.92" />
          ))}
          <circle cx="12" cy="12" r="2.2" fill="#7c2bd4" />
        </svg>
      </div>
      <span>花花剪辑</span>
    </div>
  );
}

/** 无边框窗口的自绘标题栏：空白处可拖动，双击最大化 */
export function TitleBar({ children, right }: { children?: ReactNode; right?: ReactNode }) {
  return (
    <div className="titlebar">
      {children}
      <div
        className="drag"
        onMouseDown={(e) => e.button === 0 && e.detail === 1 && native.windowAction("drag")}
        onDoubleClick={() => native.windowAction("max")}
      />
      {right}
      <div className="winbtns">
        <button onClick={() => native.windowAction("min")} title="最小化"><Minus size={15} /></button>
        <button onClick={() => native.windowAction("max")} title="最大化"><Square size={12} /></button>
        <button className="close" onClick={() => native.windowAction("close")} title="关闭"><X size={16} /></button>
      </div>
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

const BURST = ["#ff5fa2", "#a35bff", "#ffb020", "#22d3ee", "#fff"];

/** 在屏幕坐标处迸发一圈粒子 */
export function burst(x: number, y: number, n = 18) {
  if (document.body.classList.contains("fx-low")) return;
  const el = document.createElement("div");
  el.className = "burst";
  el.style.left = `${x}px`;
  el.style.top = `${y}px`;
  for (let i = 0; i < n; i++) {
    const p = document.createElement("i");
    const a = (i / n) * Math.PI * 2 + Math.random() * 0.4;
    const d = 30 + Math.random() * 40;
    p.style.background = BURST[i % BURST.length];
    p.style.boxShadow = `0 0 8px ${BURST[i % BURST.length]}`;
    p.style.setProperty("--dx", `${Math.cos(a) * d}px`);
    p.style.setProperty("--dy", `${Math.sin(a) * d}px`);
    el.appendChild(p);
  }
  document.body.appendChild(el);
  window.setTimeout(() => el.remove(), 800);
}
