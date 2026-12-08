import { useMemo } from "react";
import { LayoutGrid, PanelLeftClose, PanelLeftOpen, Rows3, Search, Settings, X } from "lucide-react";
import { clsx } from "@/core/format";
import { usePrefs } from "@/core/prefs";
import { navigate } from "@/core/router";
import { useUi } from "@/core/ui-store";
import { useWindows } from "@/core/window";
import type { SpaceId } from "@/registry/tools";
import { HuahuaLogo } from "@/ui";
import { showSettings } from "../deskStore";
import { useTools } from "../useTools";
import { goSpace, MAC_SPACES, useCurrentSpaceId, useMac, useRunningIds } from "./macStore";

/**
 * 全新侧边栏（参考 macOS 访达 / 系统设置的来源列表）：
 * 品牌 → 搜索 → 工作空间（单色图标 + 名称）→ 运行中 → 底部调度中心 / 启动台 / 设置。
 * 无彩色色块、无数字徽标，选中项只用浅色底 + 强调色图标表达。
 */
export function MacSidebar() {
  const collapsed = usePrefs((s) => s.compactSidebar);
  const current = useCurrentSpaceId();
  const running = useRunningIds();
  const focusedId = useWindows((s) => s.focusedId);
  const closeWin = useWindows((s) => s.close);
  const tools = useTools();
  const byId = useMemo(() => new Map(tools.map((t) => [t.id, t])), [tools]);

  const runningSpaces = useMemo(() => {
    const set = new Set<SpaceId>();
    for (const id of running) {
      const t = byId.get(id);
      if (t) set.add(t.space);
    }
    return set;
  }, [running, byId]);

  const runningTools = running
    .map((id) => byId.get(id))
    .filter((t): t is NonNullable<typeof t> => Boolean(t));

  const toggle = () => usePrefs.getState().setCompactSidebar(!collapsed);

  return (
    <aside className={clsx("hh-sb", collapsed && "hh-sb--collapsed")} aria-label="侧边栏">
      <div className="hh-sb__brand">
        <button type="button" className="hh-sb__brand-btn" onClick={() => goSpace("home")} title="回到首页">
          <HuahuaLogo size={26} />
          {!collapsed && <span className="hh-sb__brand-name">花花工具箱</span>}
        </button>
        {!collapsed && (
          <button type="button" className="hh-sb__icon" onClick={toggle} title="收起侧边栏 (Ctrl+B)" aria-label="收起侧边栏">
            <PanelLeftClose size={16} />
          </button>
        )}
      </div>

      {collapsed ? (
        <button type="button" className="hh-sb__item" onClick={toggle} title="展开侧边栏 (Ctrl+B)" aria-label="展开侧边栏">
          <span className="hh-sb__item-icon">
            <PanelLeftOpen />
          </span>
        </button>
      ) : (
        <button type="button" className="hh-sb__search" onClick={() => useUi.getState().setPaletteOpen(true)}>
          <Search size={14} />
          <span>搜索</span>
          <kbd>Ctrl K</kbd>
        </button>
      )}

      <nav className="hh-sb__scroll">
        {!collapsed && <div className="hh-sb__label">工作空间</div>}
        {MAC_SPACES.map((sp) => {
          const Icon = sp.icon;
          const active = current === sp.id;
          return (
            <button
              key={sp.id}
              type="button"
              className={clsx("hh-sb__item", active && "hh-sb__item--active")}
              onClick={() => goSpace(sp.id)}
              title={collapsed ? sp.name : sp.desc}
              aria-current={active ? "page" : undefined}
            >
              <span className="hh-sb__item-icon">
                <Icon />
              </span>
              {!collapsed && <span className="hh-sb__item-name">{sp.name}</span>}
              {runningSpaces.has(sp.id) && !active && <span className="hh-sb__live" title="有工具在后台运行" />}
            </button>
          );
        })}

        {!collapsed && runningTools.length > 0 && (
          <>
            <div className="hh-sb__label hh-sb__label--gap">运行中</div>
            {runningTools.map((t) => {
              const Icon = t.Icon;
              const active = focusedId === t.id;
              return (
                <div key={t.id} className={clsx("hh-sb__item hh-sb__item--sub", active && "hh-sb__item--active")}>
                  <button type="button" className="hh-sb__item-main" onClick={() => navigate(t.id)} title={t.name}>
                    <span className="hh-sb__item-icon">
                      <Icon />
                    </span>
                    <span className="hh-sb__item-name">{t.short || t.name}</span>
                  </button>
                  <button type="button" className="hh-sb__close" onClick={() => closeWin(t.id)} aria-label={`关闭 ${t.name}`} title="关闭">
                    <X size={12} />
                  </button>
                </div>
              );
            })}
          </>
        )}
      </nav>

      <div className="hh-sb__foot">
        <button type="button" className="hh-sb__item" onClick={() => useMac.getState().openMission(true)} title="调度中心：左右滑动选择空间 (F3)">
          <span className="hh-sb__item-icon">
            <Rows3 />
          </span>
          {!collapsed && <span className="hh-sb__item-name">调度中心</span>}
          {!collapsed && <kbd>F3</kbd>}
        </button>
        <button type="button" className="hh-sb__item" onClick={() => useMac.getState().openLaunchpad(true)} title="启动台：全部工具 (F4)">
          <span className="hh-sb__item-icon">
            <LayoutGrid />
          </span>
          {!collapsed && <span className="hh-sb__item-name">全部工具</span>}
          {!collapsed && <kbd>F4</kbd>}
        </button>
        <button
          type="button"
          className={clsx("hh-sb__item", current === "settings" && "hh-sb__item--active")}
          onClick={() => showSettings("general")}
          title="设置"
        >
          <span className="hh-sb__item-icon">
            <Settings />
          </span>
          {!collapsed && <span className="hh-sb__item-name">设置</span>}
        </button>
      </div>
    </aside>
  );
}
