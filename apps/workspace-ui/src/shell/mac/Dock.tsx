import { useEffect, useMemo, useRef, useState, type CSSProperties, type ReactNode } from "react";
import { House, LayoutGrid, Settings } from "lucide-react";
import { clsx } from "@/core/format";
import { navigate } from "@/core/router";
import { useWindows } from "@/core/window";
import { showDesk, showSettings } from "../deskStore";
import { useTools } from "../useTools";
import { MAC_SPACES, useCurrentSpaceId, useMac, useRunningIds } from "./macStore";

interface DockItemDef {
  key: string;
  label: string;
  icon: ReactNode;
  color: string;
  active?: boolean;
  running?: boolean;
  onClick: () => void;
  onRemove?: () => void;
}

function DockItem({ item }: { item: DockItemDef }) {
  return (
    <button
      type="button"
      className={clsx("hh-dock2__item", item.active && "is-active", item.running && "is-running")}
      style={{ ["--c" as any]: item.color } as CSSProperties}
      onClick={item.onClick}
      onContextMenu={(e) => {
        if (!item.onRemove) return;
        e.preventDefault();
        item.onRemove();
      }}
      aria-label={item.label}
      aria-current={item.active ? "page" : undefined}
      title={item.onRemove ? `${item.label}（右键移出程序坞）` : item.label}
    >
      <span className="hh-dock2__tile">{item.icon}</span>
      <span className="hh-dock2__label">{item.label}</span>
      <span className="hh-dock2__dot" aria-hidden="true" />
    </button>
  );
}

/**
 * 6.9.6 程序坞：打开软件即常驻底部；用过的功能自动加入（可直接再次打开），
 * 当前所在功能高亮 + 名称常显；不用时自动向下隐藏，鼠标移到屏幕底部即弹出。
 */
export function Dock() {
  const tools = useTools();
  const current = useCurrentSpaceId();
  const running = useRunningIds();
  const focusedId = useWindows((s) => s.focusedId);
  const autoHide = useMac((s) => s.dockAutoHide);
  const recent = useMac((s) => s.dockRecent);
  const launchpadOpen = useMac((s) => s.launchpadOpen);
  const [revealed, setRevealed] = useState(true);
  const hideTimer = useRef<number | null>(null);

  // 每使用一个功能就加入程序坞
  useEffect(() => {
    if (focusedId) useMac.getState().touchDockRecent(focusedId);
  }, [focusedId]);

  const scheduleHide = (ms: number) => {
    if (hideTimer.current) window.clearTimeout(hideTimer.current);
    hideTimer.current = window.setTimeout(() => setRevealed(false), ms);
  };
  const reveal = () => {
    if (hideTimer.current) window.clearTimeout(hideTimer.current);
    setRevealed(true);
  };

  // 启动时和切换功能时短暂露出，让用户知道程序坞在哪，然后自动收起
  useEffect(() => {
    if (!autoHide) {
      setRevealed(true);
      return;
    }
    reveal();
    scheduleHide(2200);
    return () => {
      if (hideTimer.current) window.clearTimeout(hideTimer.current);
    };
  }, [autoHide, focusedId]); // eslint-disable-line react-hooks/exhaustive-deps

  const byId = useMemo(() => new Map(tools.map((t) => [t.id, t])), [tools]);
  const spaceColor = (space: string) => MAC_SPACES.find((s) => s.id === space)?.color || "#E58A2E";

  const appItems: DockItemDef[] = useMemo(() => {
    // 运行中的优先保留，其余按最近使用顺序
    const ids = [...recent];
    for (const id of running) if (!ids.includes(id)) ids.push(id);
    return ids
      .map((id) => byId.get(id))
      .filter((t): t is NonNullable<typeof t> => Boolean(t))
      .slice(0, 12)
      .map((t) => {
        const Icon = t.Icon;
        const isRunning = running.includes(t.id);
        return {
          key: `app-${t.id}`,
          label: t.short || t.name,
          icon: <Icon />,
          color: spaceColor(t.space),
          active: focusedId === t.id && !launchpadOpen,
          running: isRunning,
          onClick: () => {
            useMac.setState({ missionOpen: false, launchpadOpen: false });
            navigate(t.id);
          },
          onRemove: isRunning ? undefined : () => useMac.getState().removeDockRecent(t.id),
        };
      });
  }, [recent, running, byId, focusedId, launchpadOpen]); // eslint-disable-line react-hooks/exhaustive-deps

  const lead: DockItemDef[] = [
    {
      key: "launchpad",
      label: "全部工具",
      icon: <LayoutGrid />,
      color: "#8B6CF0",
      active: launchpadOpen,
      onClick: () => useMac.getState().openLaunchpad(),
    },
    {
      key: "home",
      label: "工作台",
      icon: <House />,
      color: "#F08A24",
      active: !focusedId && current === "home" && !launchpadOpen,
      onClick: () => {
        useMac.setState({ missionOpen: false, launchpadOpen: false });
        showDesk("home");
      },
    },
  ];
  const tail: DockItemDef[] = [
    {
      key: "settings",
      label: "设置",
      icon: <Settings />,
      color: "#7D8590",
      active: current === "settings",
      onClick: () => {
        useMac.setState({ missionOpen: false, launchpadOpen: false });
        showSettings("general");
      },
    },
  ];

  const shown = !autoHide || revealed;
  return (
    <>
      {autoHide && <div className="hh-dock2-trigger" onMouseEnter={reveal} aria-hidden="true" />}
      <div className={clsx("hh-dock2-zone", !shown && "is-hidden")}>
        <div
          className="hh-dock2"
          role="toolbar"
          aria-label="程序坞"
          onMouseEnter={reveal}
          onMouseLeave={() => autoHide && scheduleHide(700)}
        >
          {lead.map((it) => (
            <DockItem key={it.key} item={it} />
          ))}
          <span className="hh-dock2__sep" aria-hidden="true" />
          {appItems.length === 0 ? (
            <span className="hh-dock2__empty">打开的功能会出现在这里</span>
          ) : (
            appItems.map((it) => <DockItem key={it.key} item={it} />)
          )}
          <span className="hh-dock2__sep" aria-hidden="true" />
          {tail.map((it) => (
            <DockItem key={it.key} item={it} />
          ))}
        </div>
      </div>
    </>
  );
}
