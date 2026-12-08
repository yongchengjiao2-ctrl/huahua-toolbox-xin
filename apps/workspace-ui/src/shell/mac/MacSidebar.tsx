import { useEffect, useMemo, useState } from "react";
import { ChevronDown, LayoutGrid, PanelLeftClose, PanelLeftOpen, Settings } from "lucide-react";
import { clsx } from "@/core/format";
import { usePrefs } from "@/core/prefs";
import { navigate } from "@/core/router";
import { useWindows } from "@/core/window";
import type { SpaceId } from "@/registry/tools";
import { HuahuaLogo, PawPrint } from "@/ui";
import { showDesk, showSettings } from "../deskStore";
import { useVisibleTools } from "../useTools";
import { goSpace, MAC_SPACES, useCurrentSpaceId, useRunningIds } from "./macStore";

/**
 * 分组侧边栏（参考百度一念工作台）：
 * 工作台 → 各创作空间（可展开，子项为该空间内的工具）→ 底部更多功能 / 设置。
 * 白色玻璃底，选中子项为浅蓝胶囊 + 蓝色文字。
 */
export function MacSidebar() {
  const collapsed = usePrefs((s) => s.compactSidebar);
  const current = useCurrentSpaceId();
  const focusedId = useWindows((s) => s.focusedId);
  const tools = useVisibleTools();
  const running = useRunningIds();
  const runningSet = useMemo(() => new Set(running), [running]);
  const [open, setOpen] = useState<Set<string>>(() => new Set([String(current)]));

  // 进入某个空间时自动展开它
  useEffect(() => {
    setOpen((prev) => (prev.has(String(current)) ? prev : new Set(prev).add(String(current))));
  }, [current]);

  const toolsBySpace = useMemo(() => {
    const m = new Map<SpaceId, typeof tools>();
    for (const t of tools) {
      if (t.id === "home") continue;
      const arr = m.get(t.space) || [];
      arr.push(t);
      m.set(t.space, arr);
    }
    return m;
  }, [tools]);

  const toggleGroup = (id: string) =>
    setOpen((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });

  const toggleCollapsed = () => usePrefs.getState().setCompactSidebar(!collapsed);
  const spaces = MAC_SPACES.filter((s) => s.id !== "home");
  const HomeIcon = MAC_SPACES[0].icon;

  return (
    <aside className={clsx("hh-sb", collapsed && "hh-sb--collapsed")} aria-label="侧边栏">
      <div className="hh-sb__brand">
        <button type="button" className="hh-sb__brand-btn" onClick={() => goSpace("home")} title="回到工作台">
          <HuahuaLogo size={30} />
          {!collapsed && (
            <span className="hh-sb__brand-text">
              <strong>花花工具箱</strong>
              <em>HUAHUA STUDIO</em>
            </span>
          )}
        </button>
      </div>

      <nav className="hh-sb__scroll">
        <button
          type="button"
          className={clsx("hh-sb__item hh-sb__item--top", current === "home" && !focusedId && "hh-sb__item--active")}
          onClick={() => showDesk("home")}
          title="工作台"
        >
          <span className="hh-sb__item-icon">
            <HomeIcon />
          </span>
          {!collapsed && <span className="hh-sb__item-name">工作台</span>}
        </button>

        {spaces.map((sp) => {
          const Icon = sp.icon;
          const list = toolsBySpace.get(sp.id) || [];
          const multi = list.length > 1;
          const isOpen = open.has(sp.id) && multi && !collapsed;
          const inSpace = current === sp.id;
          const live = list.some((t) => runningSet.has(t.id));
          return (
            <div key={sp.id} className={clsx("hh-sb__group", isOpen && "hh-sb__group--open")}>
              <button
                type="button"
                className={clsx(
                  "hh-sb__item hh-sb__item--top",
                  inSpace && (!multi || collapsed) && "hh-sb__item--active",
                  inSpace && multi && !collapsed && "hh-sb__item--current"
                )}
                onClick={() => {
                  if (multi && !collapsed) {
                    toggleGroup(sp.id);
                    if (!inSpace) goSpace(sp.id);
                  } else goSpace(sp.id);
                }}
                title={sp.name}
              >
                <span className="hh-sb__item-icon">
                  <Icon />
                </span>
                {!collapsed && <span className="hh-sb__item-name">{sp.name}</span>}
                {!collapsed && live && !isOpen && <span className="hh-sb__live" />}
                {!collapsed && multi && <ChevronDown size={14} className="hh-sb__chev" />}
              </button>
              {isOpen && (
                <div className="hh-sb__children">
                  {list.map((t) => (
                    <button
                      key={t.id}
                      type="button"
                      className={clsx("hh-sb__sub", focusedId === t.id && "hh-sb__sub--active")}
                      onClick={() => navigate(t.id)}
                      title={t.description || t.name}
                    >
                      <span className="hh-ellipsis">{t.short || t.name}</span>
                      {runningSet.has(t.id) && focusedId !== t.id && <span className="hh-sb__live" />}
                    </button>
                  ))}
                </div>
              )}
            </div>
          );
        })}
      </nav>

      <div className="hh-sb__foot">
        {!collapsed && (
          <div className="hh-sb__paws" aria-hidden="true">
            <PawPrint size={10} />
            <PawPrint size={12} />
            <PawPrint size={10} />
          </div>
        )}
        <button
          type="button"
          className={clsx("hh-sb__item hh-sb__item--top", current === "all" && "hh-sb__item--active")}
          onClick={() => showDesk("all")}
          title="更多功能"
        >
          <span className="hh-sb__item-icon">
            <LayoutGrid />
          </span>
          {!collapsed && <span className="hh-sb__item-name">更多功能</span>}
        </button>
        <button
          type="button"
          className={clsx("hh-sb__item hh-sb__item--top", current === "settings" && "hh-sb__item--active")}
          onClick={() => showSettings("general")}
          title="设置"
        >
          <span className="hh-sb__item-icon">
            <Settings />
          </span>
          {!collapsed && <span className="hh-sb__item-name">后台设置</span>}
        </button>
        <button type="button" className="hh-sb__item hh-sb__item--top hh-sb__collapse" onClick={toggleCollapsed} title="收起 / 展开侧边栏 (Ctrl+B)">
          <span className="hh-sb__item-icon">{collapsed ? <PanelLeftOpen /> : <PanelLeftClose />}</span>
          {!collapsed && <span className="hh-sb__item-name">收起侧边栏</span>}
        </button>
      </div>
    </aside>
  );
}
