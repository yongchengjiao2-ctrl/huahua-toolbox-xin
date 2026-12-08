import { useMemo, useRef, useState, type CSSProperties, type ReactNode, type WheelEvent } from "react";
import { LayoutGrid, Rows3, Settings } from "lucide-react";
import { clsx } from "@/core/format";
import { navigate } from "@/core/router";
import { useWindows } from "@/core/window";
import type { SpaceId } from "@/registry/tools";
import { showSettings } from "../deskStore";
import { useTools } from "../useTools";
import { goSpace, MAC_SPACES, stepSpace, useCurrentSpaceId, useMac, useRunningIds } from "./macStore";

const BASE = 46; // 图标基础尺寸
const MAX_SCALE = 1.55; // 悬停放大倍率（苹果程序坞放大效果）
const RANGE = 130; // 放大影响半径 px

interface DockItemDef {
  key: string;
  label: string;
  icon: ReactNode;
  c1: string;
  c2: string;
  active?: boolean;
  running?: boolean;
  badge?: number;
  onClick: () => void;
}

function DockItem({ item, scale }: { item: DockItemDef; scale: number }) {
  const size = Math.round(BASE * scale);
  return (
    <button
      type="button"
      data-dock-item
      className={clsx("hh-dock__item", item.active && "hh-dock__item--active")}
      style={{ width: size, height: size, ["--c1" as any]: item.c1, ["--c2" as any]: item.c2 } as CSSProperties}
      onClick={item.onClick}
      aria-label={item.label}
      aria-current={item.active ? "page" : undefined}
    >
      <span className="hh-dock__tip">{item.label}</span>
      <span className="hh-dock__icon">{item.icon}</span>
      {item.badge ? <span className="hh-dock__badge">{item.badge > 9 ? "9+" : item.badge}</span> : null}
      {(item.running || item.active) && <span className={clsx("hh-dock__dot", item.active && "hh-dock__dot--on")} />}
    </button>
  );
}

/** 苹果式底部程序坞：启动台 / 调度中心 / 各空间 / 运行中窗口 / 设置 */
export function Dock() {
  const tools = useTools();
  const current = useCurrentSpaceId();
  const running = useRunningIds();
  const focusedId = useWindows((s) => s.focusedId);
  const autoHide = useMac((s) => s.dockAutoHide);
  const missionOpen = useMac((s) => s.missionOpen);
  const launchpadOpen = useMac((s) => s.launchpadOpen);
  const barRef = useRef<HTMLDivElement>(null);
  const [mouseX, setMouseX] = useState<number | null>(null);
  const [centers, setCenters] = useState<number[]>([]);
  const wheelLock = useRef(0);

  const byId = useMemo(() => new Map(tools.map((t) => [t.id, t])), [tools]);
  const runningBySpace = useMemo(() => {
    const m = new Map<SpaceId, number>();
    for (const id of running) {
      const t = byId.get(id);
      if (t) m.set(t.space, (m.get(t.space) || 0) + 1);
    }
    return m;
  }, [running, byId]);

  const groups: DockItemDef[][] = useMemo(() => {
    const sys: DockItemDef[] = [
      {
        key: "launchpad",
        label: "启动台 · 全部工具",
        icon: <LayoutGrid />,
        c1: "#5b6cf0",
        c2: "#9a5cf2",
        active: launchpadOpen,
        onClick: () => useMac.getState().openLaunchpad(),
      },
      {
        key: "mission",
        label: "调度中心 · 滑动选择空间",
        icon: <Rows3 />,
        c1: "#2c3e57",
        c2: "#4a6386",
        active: missionOpen,
        onClick: () => useMac.getState().openMission(),
      },
    ];
    const spaces: DockItemDef[] = MAC_SPACES.map((sp) => {
      const Icon = sp.icon;
      return {
        key: `space-${sp.id}`,
        label: sp.name,
        icon: <Icon />,
        c1: sp.color,
        c2: sp.color2,
        active: current === sp.id && !missionOpen && !launchpadOpen,
        running: (runningBySpace.get(sp.id) || 0) > 0,
        onClick: () => {
          useMac.setState({ missionOpen: false, launchpadOpen: false });
          goSpace(sp.id);
        },
      };
    });
    // 运行中的独立工具（不是该空间默认主力工具）单独列出，方便来回切换
    const spaceIds = new Set(MAC_SPACES.map((s) => s.id));
    const extra: DockItemDef[] = running
      .map((id) => byId.get(id))
      .filter((t): t is NonNullable<typeof t> => Boolean(t))
      .filter((t) => !spaceIds.has(t.space) || (runningBySpace.get(t.space) || 0) > 1)
      .slice(-6)
      .map((t) => {
        const sp = MAC_SPACES.find((s) => s.id === t.space);
        const Icon = t.Icon;
        return {
          key: `win-${t.id}`,
          label: `${t.short || t.name}（运行中）`,
          icon: <Icon />,
          c1: sp?.color || "#8B8175",
          c2: sp?.color2 || "#B3A89A",
          active: focusedId === t.id,
          running: true,
          onClick: () => {
            useMac.setState({ missionOpen: false, launchpadOpen: false });
            navigate(t.id);
          },
        };
      });
    const tail: DockItemDef[] = [
      {
        key: "settings",
        label: "系统设置",
        icon: <Settings />,
        c1: "#7d8590",
        c2: "#a4abb4",
        active: current === "settings",
        onClick: () => {
          useMac.setState({ missionOpen: false, launchpadOpen: false });
          showSettings("general");
        },
      },
    ];
    return [sys, spaces, extra, tail].filter((g) => g.length > 0);
  }, [byId, current, focusedId, launchpadOpen, missionOpen, running, runningBySpace]);

  const measure = () => {
    const bar = barRef.current;
    if (!bar) return;
    // 鼠标刚进入时所有图标均未放大：记录此刻的真实中心点，放大过程中保持不变，避免抖动
    const items = Array.from(bar.querySelectorAll<HTMLElement>("[data-dock-item]"));
    setCenters(
      items.map((el) => {
        const r = el.getBoundingClientRect();
        return r.left + r.width / 2;
      })
    );
  };

  const scaleAt = (i: number) => {
    if (mouseX == null || centers[i] == null) return 1;
    const d = Math.abs(mouseX - centers[i]);
    if (d > RANGE) return 1;
    const t = Math.cos((d / RANGE) * (Math.PI / 2));
    return 1 + (MAX_SCALE - 1) * t * t;
  };

  // 在程序坞上滚动 / 触控板横扫 = 左右切换空间
  const onWheel = (e: WheelEvent) => {
    const now = Date.now();
    const delta = Math.abs(e.deltaX) > Math.abs(e.deltaY) ? e.deltaX : e.deltaY;
    if (Math.abs(delta) < 8 || now < wheelLock.current) return;
    wheelLock.current = now + 420;
    stepSpace(current, delta > 0 ? 1 : -1);
  };

  let idx = -1;
  return (
    <div className={clsx("hh-dock-zone", autoHide && "hh-dock-zone--autohide")}>
      <div
        ref={barRef}
        className="hh-dock"
        role="toolbar"
        aria-label="程序坞"
        onMouseEnter={measure}
        onMouseMove={(e) => setMouseX(e.clientX)}
        onMouseLeave={() => setMouseX(null)}
        onWheel={onWheel}
      >
        {groups.map((g, gi) => (
          <div className="hh-dock__group" key={gi}>
            {gi > 0 && <span className="hh-dock__sep" aria-hidden="true" />}
            {g.map((item) => {
              idx += 1;
              return <DockItem key={item.key} item={item} scale={scaleAt(idx)} />;
            })}
          </div>
        ))}
      </div>
    </div>
  );
}
