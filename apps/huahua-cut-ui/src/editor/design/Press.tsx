// 同一个位置点完会换成另一个动作的按钮（生成 → 收起 → 生成），连点会把不想做的也点了，还会多扣积分。
// 这里统一挡：换了动作以后停一秒才接受点击；一直在连点的，要等手停下来。
import { type MouseEvent, type ReactNode, useEffect, useLayoutEffect, useRef, useState } from "react";

const QUIET = 1000;
/** 面板底部那一个位置：上次按下的时刻、换成现在这个动作的时刻 */
const spot = { pressed: -1e9, changed: -1e9, gone: -1e9, id: "" };

/** id 写清楚这个按钮现在做什么，换了 id 就算换了动作 */
export function Press({ id, onPress, soft, disabled, children, "data-cut-entry": entry }: { id: string; onPress: () => void; soft?: boolean; disabled?: boolean; "data-cut-entry"?: string; children: ReactNode }) {
  const [resting, setResting] = useState(false);
  useLayoutEffect(() => {
    const now = performance.now(), swapped = spot.id !== id && now - spot.gone < 300; // 上一个按钮刚从这里拿走
    spot.id = id;
    if (swapped) spot.changed = now;
    const left = QUIET - (now - Math.max(spot.changed, spot.pressed));
    if (left > 0 && swapped) {
      setResting(true);
      const t = window.setTimeout(() => setResting(false), left);
      return () => { window.clearTimeout(t); setResting(false); spot.gone = performance.now(); };
    }
    return () => { spot.gone = performance.now(); };
  }, [id]);
  const click = (e: MouseEvent) => {
    const now = performance.now(), quiet = now - Math.max(spot.pressed, spot.changed) >= QUIET;
    spot.pressed = now; // 没接受的也算按过：不停手就一直不接受
    if (!quiet || disabled) return e.preventDefault();
    onPress();
  };
  return <button type="button" className={`snd-go${soft ? " soft" : ""}${resting ? " rest" : ""}`} data-press={id} data-cut-entry={entry} disabled={disabled} aria-disabled={resting || undefined} onClick={click}>{children}</button>;
}

/** 面板换了画面（选片段 / 生成中 / 结果）后半秒内，里面的点击不算；还在连点就一直不算。前一个画面上的连点不能落到后一个画面上 */
export function useSettled(view: string) {
  const at = useRef({ view, t: -1e9 });
  if (at.current.view !== view) at.current = { view, t: performance.now() };
  return (e: MouseEvent) => { const now = performance.now(); if (now - at.current.t < 500 && !(e.target as Element).closest(".snd-tabs")) { at.current.t = spot.pressed = now; e.preventDefault(); e.stopPropagation(); } };
}

/** 另外再扣一次积分的确认。不放在刚才点的地方；默认停在「取消」，回车连按不会确认；一秒后才能点确认 */
export function PayAgain({ points, name, other, onYes, onNo }: { points: string; name: string; /** 没做完的那份是另一个账号的 */ other?: boolean; onYes: () => void; onNo: () => void }) {
  const [ready, setReady] = useState(false), no = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    no.current?.focus();
    const t = window.setTimeout(() => setReady(true), QUIET);
    const esc = (e: KeyboardEvent) => { if (e.key === "Escape") { e.preventDefault(); e.stopImmediatePropagation(); onNo(); } };
    window.addEventListener("keydown", esc, true);
    return () => { window.clearTimeout(t); window.removeEventListener("keydown", esc, true); };
  }, []); // eslint-disable-line react-hooks/exhaustive-deps
  return (
    <div className="modal-mask confirm-mask" role="dialog" aria-modal="true" aria-label={other ? `用现在的账号${name}` : `另外再${name}一份`} onKeyDown={(e) => { if (e.key !== "Tab") e.stopPropagation(); if (e.repeat) e.preventDefault(); }}>
      <div className="modal confirm-box">
        <b>{other ? `用现在的账号${name}？` : `另外再${name}一份？`}</b>
        {other ? <p>会从现在的账号<b className="snd-cost">扣 {points} 积分</b>。另一个账号那份换回去以后还会接着做，单独算。</p> : <p>这一段正在{name}。再做一份会<b className="snd-cost">另外再扣 {points} 积分</b>，和正在做的那一份分开算。</p>}
        <div className="confirm-ft">
          <button type="button" ref={no} className="btn" onClick={onNo}>{other ? "取消" : "取消，只做一份"}</button>
          <button type="button" className="btn" disabled={!ready} onClick={onYes}>{other ? `扣 ${points} 积分，${name}` : `再扣 ${points} 积分，另做一份`}</button>
        </div>
      </div>
    </div>
  );
}
