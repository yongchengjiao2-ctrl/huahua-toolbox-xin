import { memo, useEffect, useMemo, useState } from "react";
import { clsx } from "@/core/format";
import { usePrefs } from "@/core/prefs";
import { useWindows, WindowContext, type WinState } from "@/core/window";
import type { ResolvedTool } from "@/registry/tools";
import { ToolHost } from "./ToolHost";

/** 工具内容：memo 隔离，切换工具或中屏/全屏时不无谓重渲染工具内部树 */
const StageBody = memo(function StageBody({ tool }: { tool: ResolvedTool }) {
  return <ToolHost tool={tool} />;
});

/**
 * 舞台保活面板：
 * - 通过 CSS class 切换「中等屏幕（--medium）」与「全屏放大（--full）」，绝不改变 key 或卸载组件；
 * - 切走其他工具时以 display: none 原地保活，视频进度、时间线、草稿与滚动位置 100% 保留；
 * - 保留 WindowContext.Provider，将激活工具的 <PageActions> 自动挂载到顶栏 #hh-page-actions。
 */
export const WindowFrame = memo(function WindowFrame({ win, tool }: { win: WinState; tool: ResolvedTool }) {
  const focused = useWindows((s) => s.focusedId === win.id);
  const stageSize = usePrefs((s) => s.stageSize);
  const active = focused && win.mode !== "min";

  const [headerActionsEl, setHeaderActionsEl] = useState<HTMLElement | null>(() =>
    typeof document !== "undefined" ? document.getElementById("hh-page-actions") : null
  );

  useEffect(() => {
    if (!active) return;
    const host = document.getElementById("hh-page-actions");
    if (host && host !== headerActionsEl) {
      setHeaderActionsEl(host);
    }
  }, [active, headerActionsEl]);

  const ctx = useMemo(
    () => ({
      id: win.id,
      actionsHost: active ? headerActionsEl : null,
    }),
    [win.id, active, headerActionsEl]
  );

  return (
    <section
      className={clsx(
        "hh-stage-pane",
        stageSize === "medium" ? "hh-stage-pane--medium" : "hh-stage-pane--full",
        tool.def?.layout === "flush" && "hh-stage-pane--flush",
        !active && "hh-stage-pane--hidden"
      )}
      aria-label={tool.name}
      aria-hidden={!active}
    >
      <WindowContext.Provider value={ctx}>
        <StageBody tool={tool} />
      </WindowContext.Provider>
    </section>
  );
});
