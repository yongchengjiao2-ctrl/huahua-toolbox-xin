import { memo, useEffect, useMemo, useState, type CSSProperties } from "react";
import { ExternalLink, Maximize2, X } from "lucide-react";
import { openDetachedTool } from "@/core/desktop";
import { clsx } from "@/core/format";
import { useWindows, WindowContext, type WinState } from "@/core/window";
import type { ResolvedTool } from "@/registry/tools";
import { ToolHost } from "./ToolHost";

/** 工具内容：memo 隔离，切换工具或分框聚焦时不无谓重渲染工具内部树 */
const StageBody = memo(function StageBody({ tool }: { tool: ResolvedTool }) {
  return <ToolHost tool={tool} />;
});

/**
 * 舞台保活面板（支持单框全铺 & 苹果式自由分框聚焦放大）：
 * - 切走其他工具或切换分框主次位置时保持同一 DOM 节点与 React key，视频进度、时间线、草稿与滚动位置 100% 保留；
 * - 多框模式下点击任意次级框，立即将其平滑放大为主焦点舞台。
 */
export const WindowFrame = memo(function WindowFrame({ win, tool }: { win: WinState; tool: ResolvedTool }) {
  const focused = useWindows((s) => s.focusedId === win.id);
  const multiFrame = useWindows((s) => s.multiFrame);
  const frameIds = useWindows((s) => s.frameIds);
  const focusWin = useWindows((s) => s.focus);
  const removeFrameTool = useWindows((s) => s.removeFrameTool);

  const isMulti = multiFrame && frameIds.length >= 2;
  const inMultiSet = isMulti && frameIds.includes(win.id);
  const active = focused && win.mode !== "min";
  const visible = isMulti ? inMultiSet && win.mode !== "min" : active;

  const sideIds = useMemo(
    () => (isMulti ? frameIds.filter((fid) => fid !== useWindows.getState().focusedId) : []),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [isMulti, frameIds, focused]
  );

  const gridStyle = useMemo<CSSProperties | undefined>(() => {
    if (!inMultiSet) return undefined;
    const sideCount = Math.max(1, frameIds.length - 1);
    if (focused) {
      return {
        gridColumn: "1 / 2",
        gridRow: `1 / span ${sideCount}`,
      };
    }
    const idx = Math.max(0, sideIds.indexOf(win.id));
    return {
      gridColumn: "2 / 3",
      gridRow: `${idx + 1} / ${idx + 2}`,
    };
  }, [inMultiSet, frameIds.length, focused, sideIds, win.id]);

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

  const Icon = tool.Icon;

  return (
    <section
      style={gridStyle}
      className={clsx(
        "hh-stage-pane",
        "hh-stage-pane--full",
        inMultiSet && "hh-stage-pane--framed",
        inMultiSet && (focused ? "hh-stage-pane--frame-primary" : "hh-stage-pane--frame-side"),
        tool.def?.layout === "flush" && "hh-stage-pane--flush",
        !visible && "hh-stage-pane--hidden"
      )}
      aria-label={tool.name}
      aria-hidden={!visible}
      onPointerDownCapture={() => {
        if (inMultiSet && !focused) {
          focusWin(win.id);
        }
      }}
    >
      {inMultiSet && (
        <div
          className={clsx("hh-frame-chrome", focused && "hh-frame-chrome--primary")}
          onClick={() => {
            if (!focused) focusWin(win.id);
          }}
        >
          <div className="hh-frame-chrome__title">
            <Icon size={13} />
            <span className="hh-ellipsis">{tool.short || tool.name}</span>
            {focused ? (
              <span className="hh-frame-chrome__badge hh-frame-chrome__badge--on">主焦点</span>
            ) : (
              <span className="hh-frame-chrome__badge">
                <Maximize2 size={10} /> 点击放大
              </span>
            )}
          </div>
          <div className="hh-frame-chrome__ops" onClick={(e) => e.stopPropagation()}>
            <button
              type="button"
              className="hh-frame-chrome__btn"
              title="单独拎出为独立窗口"
              onClick={() => openDetachedTool(tool.id, tool.name)}
            >
              <ExternalLink size={12} />
            </button>
            <button
              type="button"
              className="hh-frame-chrome__btn"
              title="移出分框"
              onClick={() => removeFrameTool(win.id)}
            >
              <X size={12} />
            </button>
          </div>
        </div>
      )}

      <WindowContext.Provider value={ctx}>
        <StageBody tool={tool} />
      </WindowContext.Provider>
    </section>
  );
});
