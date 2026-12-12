import type { MouseEvent as ReactMouseEvent } from "react";
import { Minus, Square, X } from "lucide-react";
import { isInDesktopShell, postDesktopShellMessage } from "@/core/desktop";
import { useRoute } from "@/core/router";

/**
 * 自绘窗口按钮（苹果风「红黄绿」三色圆点）：关闭 / 最小化 / 最大化。
 * 仅在桌面客户端（WebView2，无系统标题栏）里显示；浏览器中由浏览器自带窗口管理。
 */
// 只有主窗口去掉系统标题栏；独立子窗口仍用系统标题栏，避免出现两排窗口按钮
export const hasCustomWindowChrome = () => isInDesktopShell() && useRoute.getState().form === "main";

const send = (type: string) => postDesktopShellMessage({ type, action: type });

export const windowClose = () => send("window_close");
export const windowMinimize = () => send("window_minimize");
export const windowToggleMaximize = () => send("window_toggle_maximize");

const INTERACTIVE = "button, a, input, textarea, select, [role='button'], [role='menu'], [contenteditable='true'], .hh-no-drag";

/** 在空白区域按下鼠标即可拖动窗口；双击最大化 / 还原 */
export function startWindowDrag(e: ReactMouseEvent) {
  if (e.button !== 0 || !hasCustomWindowChrome()) return;
  const target = e.target as HTMLElement;
  if (target.closest(INTERACTIVE)) return;
  if (e.detail >= 2) {
    windowToggleMaximize();
    return;
  }
  send("window_drag");
}

/** Windows 风格窗口按钮：放在顶栏最右侧（最小化 / 最大化 / 关闭） */
export function WindowControls() {
  if (!hasCustomWindowChrome()) return null;
  return (
    <div className="hh-wc" role="group" aria-label="窗口">
      <button type="button" className="hh-wc__btn" onClick={windowMinimize} title="最小化" aria-label="最小化">
        <Minus strokeWidth={1.6} />
      </button>
      <button type="button" className="hh-wc__btn" onClick={windowToggleMaximize} title="最大化 / 还原" aria-label="最大化">
        <Square strokeWidth={1.6} />
      </button>
      <button type="button" className="hh-wc__btn hh-wc__btn--close" onClick={windowClose} title="关闭" aria-label="关闭">
        <X strokeWidth={1.6} />
      </button>
    </div>
  );
}
