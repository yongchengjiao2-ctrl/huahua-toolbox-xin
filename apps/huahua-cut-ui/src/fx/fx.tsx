import { Minus, Square, X } from "lucide-react";
import type { ReactNode } from "react";
import { Logo as HHLogo } from "@hh/ui";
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

/** 品牌位：「花」字标 + 产品名（不再用花花造型图） */
export function Logo() {
  return (
    <div className="brand">
      <HHLogo size={30} name="花花剪辑" />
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

// 粒子颜色取花花 UI 令牌：花花金为主，少量白
const BURST = ["var(--hh-accent)", "var(--hh-accent-2)", "var(--hh-warning)", "var(--hh-accent-text)", "var(--hh-text)"];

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
    p.style.boxShadow = `0 0 6px ${BURST[i % BURST.length]}`;
    p.style.setProperty("--dx", `${Math.cos(a) * d}px`);
    p.style.setProperty("--dy", `${Math.sin(a) * d}px`);
    el.appendChild(p);
  }
  document.body.appendChild(el);
  window.setTimeout(() => el.remove(), 800);
}
