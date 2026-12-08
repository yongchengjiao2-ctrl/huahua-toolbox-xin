import { useRef, useState, type ReactNode } from "react";
import {
  Bot,
  Columns2,
  Grid2x2,
  Layers,
  LayoutPanelLeft,
  LayoutPanelTop,
  Maximize2,
  Minimize2,
  PanelBottom,
  PanelLeft,
  Rows2,
  SlidersHorizontal,
  Square,
} from "lucide-react";
import { clsx } from "@/core/format";
import { useWindows } from "@/core/window";
import { usePetAgentStore } from "@/features/pet";
import { Popover } from "@/ui";
import { SPLIT_PRESETS, useDesk, type SplitPreset } from "../deskStore";
import { useMac } from "./macStore";
import { HourlyWageHeaderCapsule } from "../Header";
import { TeamSeatSwitcher } from "@/modules/team/TeamSeatSwitcher";

function presetIcon(id: SplitPreset) {
  switch (id) {
    case "lr-2":
      return <Columns2 />;
    case "tb-2":
      return <Rows2 />;
    case "l1-r2":
      return <LayoutPanelLeft />;
    case "l2-r1":
      return <LayoutPanelTop />;
    case "grid-4":
      return <Grid2x2 />;
  }
}

function Tile({
  on,
  icon,
  title,
  sub,
  onClick,
  wide,
}: {
  on?: boolean;
  icon: ReactNode;
  title: string;
  sub?: string;
  onClick: () => void;
  wide?: boolean;
}) {
  return (
    <button type="button" className={clsx("hh-cc__tile", on && "hh-cc__tile--on", wide && "hh-cc__tile--wide")} onClick={onClick}>
      <span className="hh-cc__tile-icon">{icon}</span>
      <span className="hh-cc__tile-text">
        <strong>{title}</strong>
        {sub && <span>{sub}</span>}
      </span>
    </button>
  );
}

/** 菜单栏右侧「控制中心」：收纳窗口布局、窗口尺寸、桌宠 AI、程序坞与界面风格等开关 */
export function ControlCenterButton() {
  const btnRef = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  const layoutMode = useDesk((s) => s.layoutMode);
  const splitPreset = useDesk((s) => s.splitPreset);
  const windowPreset = useDesk((s) => s.windowPreset);
  const focusedId = useWindows((s) => s.focusedId) || undefined;
  const petHudOpen = usePetAgentStore((s) => s.hudOpen);
  const showDock = useMac((s) => s.showDock);

  const desk = useDesk.getState;

  return (
    <>
      <button
        ref={btnRef}
        type="button"
        className={clsx("hh-menubar__icon-btn", open && "hh-menubar__icon-btn--on")}
        onClick={() => setOpen((v) => !v)}
        title="控制中心"
        aria-label="控制中心"
      >
        <SlidersHorizontal size={14} />
      </button>
      <Popover open={open} anchorEl={btnRef.current} onClose={() => setOpen(false)} side="bottom" align="end" width={340} className="hh-cc-pop">
        <div className="hh-cc">
          <div className="hh-cc__section">
            <span className="hh-cc__label">今日与工作模式</span>
            <div className="hh-cc__row">
              <HourlyWageHeaderCapsule />
              <TeamSeatSwitcher />
            </div>
          </div>
          <div className="hh-cc__section">
            <span className="hh-cc__label">窗口布局</span>
            <div className="hh-cc__grid">
              <Tile
                on={layoutMode === "single"}
                icon={<Square />}
                title="单窗口"
                sub="全铺专注"
                onClick={() => desk().exitMultiMode(focusedId)}
              />
              <Tile
                on={layoutMode === "stage"}
                icon={<Layers />}
                title="台前调度"
                sub="左侧卡片快切"
                onClick={() => desk().enterStageMode(focusedId)}
              />
            </div>
            <div className="hh-cc__presets">
              {SPLIT_PRESETS.map((p) => (
                <button
                  key={p.id}
                  type="button"
                  title={p.label}
                  className={clsx("hh-cc__preset", layoutMode === "split" && splitPreset === p.id && "hh-cc__preset--on")}
                  onClick={() => desk().enterSplitMode(p.id, focusedId)}
                >
                  {presetIcon(p.id)}
                  <span>{p.shortLabel}</span>
                </button>
              ))}
            </div>
          </div>

          <div className="hh-cc__section">
            <span className="hh-cc__label">窗口尺寸</span>
            <div className="hh-cc__grid">
              <Tile
                on={windowPreset === "medium"}
                icon={<Minimize2 />}
                title="中窗"
                sub="舒适留白"
                onClick={() => desk().setWindowPresetMode("medium")}
              />
              <Tile
                on={windowPreset !== "medium"}
                icon={<Maximize2 />}
                title="大窗"
                sub="沉浸铺满"
                onClick={() => desk().setWindowPresetMode("maximized")}
              />
            </div>
          </div>

          <div className="hh-cc__section">
            <span className="hh-cc__label">助手与界面</span>
            <div className="hh-cc__grid">
              <Tile
                on={petHudOpen}
                icon={<Bot />}
                title="桌宠 AI"
                sub="Ctrl+Shift+A"
                onClick={() => usePetAgentStore.getState().toggleHud()}
              />
              <Tile
                on={showDock}
                icon={<PanelBottom />}
                title="底部程序坞"
                sub={showDock ? "已显示" : "已隐藏"}
                onClick={() => useMac.getState().setShowDock(!showDock)}
              />
              <Tile
                wide
                icon={<PanelLeft />}
                title="切换回经典侧栏界面"
                sub="随时可在设置中心或此处切回 Mac 风格"
                onClick={() => {
                  setOpen(false);
                  useMac.getState().setShellStyle("classic");
                }}
              />
            </div>
          </div>
        </div>
      </Popover>
    </>
  );
}
