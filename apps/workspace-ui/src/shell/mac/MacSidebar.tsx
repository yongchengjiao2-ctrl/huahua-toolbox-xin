import { useEffect, useMemo, useState } from "react";
import { ChevronDown, PanelLeftClose, PanelLeftOpen } from "lucide-react";
import { clsx } from "@/core/format";
import { usePrefs } from "@/core/prefs";
import { navigate } from "@/core/router";
import { useWindows } from "@/core/window";
import type { SpaceId } from "@/registry/tools";
import { HuahuaLogo } from "@/ui";
import { showDesk } from "../deskStore";
import { useVisibleTools } from "../useTools";
import { goSpace, MAC_SPACES, useCurrentSpaceId, useRunningIds } from "./macStore";
import { startWindowDrag, WindowControls } from "./WindowControls";

/**
 * 玻璃侧边栏（v8 花花金）：
 * 窗口按钮 → 品牌（花花头像 + 得意黑字标）→ 工作台 / 各创作空间（可展开）→ 底部仅保留「收起侧边栏」。
 * 「更多功能」「后台设置」移到顶栏右侧。
 */
export function MacSidebar() {
  const collapsed = usePrefs((s) => s.compactSidebar);
  const current = useCurrentSpaceId();
  const focusedId = useWindows((s) => s.focusedId);
  const tools = useVisibleTools();
  const running = useRunningIds();
  const runningSet = useMemo(() => new Set(running), [running]);
  const [open, setOpen] = useState<Set<string>>(() => new Set([String(current)]));
  const [tourActive, setTourActive] = useState<boolean>(
    () => typeof document !== "undefined" && document.body?.dataset?.tourActive === "1"
  );

  useEffect(() => {
    const syncTour = () => {
      const active = typeof document !== "undefined" && document.body?.dataset?.tourActive === "1";
      setTourActive(active);
      if (active) {
        setOpen(new Set());
      }
    };
    syncTour();
    window.addEventListener("huahua:tour-state", syncTour);
    return () => window.removeEventListener("huahua:tour-state", syncTour);
  }, []);

  // 进入某个空间时自动展开当前空间（实操引导期间保持顶层分类紧凑对齐，不挤出可视区）
  useEffect(() => {
    if (tourActive) return;
    setOpen(new Set([String(current)]));
  }, [current, tourActive]);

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
      <div className="hh-sb__chrome" onMouseDown={startWindowDrag}>
        <WindowControls />
      </div>
      <div className="hh-sb__brand">
        <button type="button" className="hh-sb__brand-btn" onClick={() => goSpace("home")} title="回到工作台">
          <HuahuaLogo size={collapsed ? 34 : 38} />
          {!collapsed && (
            <span className="hh-sb__brand-text">
              <strong>花花工具箱</strong>
              <em>金渐层 · 短剧创作工作台</em>
            </span>
          )}
        </button>
      </div>

      <nav className="hh-sb__scroll">
        {!collapsed && <div className="hh-sb__label">导航</div>}
        <button
          type="button"
          data-tour-id="tour-nav-home"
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
          const isOpen = !tourActive && open.has(sp.id) && multi && !collapsed;
          const inSpace = current === sp.id;
          const live = list.some((t) => runningSet.has(t.id));
          const allSoon = list.length > 0 && list.every((t) => Boolean(t.comingSoon));
          return (
            <div key={sp.id} className={clsx("hh-sb__group", isOpen && "hh-sb__group--open")}>
              <button
                type="button"
                data-tour-id={`tour-nav-${sp.id}`}
                className={clsx(
                  "hh-sb__item hh-sb__item--top",
                  inSpace && (!multi || collapsed || tourActive) && "hh-sb__item--active",
                  inSpace && multi && !collapsed && !tourActive && "hh-sb__item--current"
                )}
                style={allSoon ? { opacity: 0.54, filter: "grayscale(0.9)" } : undefined}
                onClick={() => {
                  if (tourActive) {
                    goSpace(sp.id);
                    return;
                  }
                  if (multi && !collapsed) {
                    toggleGroup(sp.id);
                    if (!inSpace) goSpace(sp.id);
                  } else goSpace(sp.id);
                }}
                title={allSoon ? `${sp.name}（敬请期待）` : sp.name}
              >
                <span className="hh-sb__item-icon">
                  <Icon />
                </span>
                {!collapsed && <span className="hh-sb__item-name">{sp.name}</span>}
                {!collapsed && allSoon && (
                  <span
                    style={{
                      fontSize: 10,
                      padding: "1px 6px",
                      borderRadius: 999,
                      background: "rgba(148, 163, 184, 0.22)",
                      color: "var(--text-muted, #64748b)",
                      fontWeight: 600,
                      flexShrink: 0,
                    }}
                  >
                    敬请期待
                  </span>
                )}
                {!collapsed && !allSoon && live && !isOpen && <span className="hh-sb__live" />}
                {!collapsed && multi && <ChevronDown size={14} className="hh-sb__chev" />}
              </button>
              {isOpen && (
                <div className="hh-sb__children">
                  {list.map((t) => (
                    <button
                      key={t.id}
                      type="button"
                      className={clsx("hh-sb__sub", focusedId === t.id && "hh-sb__sub--active")}
                      style={t.comingSoon ? { opacity: 0.54, filter: "grayscale(0.9)" } : undefined}
                      onClick={() => navigate(t.id)}
                      title={t.comingSoon ? `${t.name}（敬请期待）` : t.description || t.name}
                    >
                      <span className="hh-ellipsis">{t.short || t.name}</span>
                      {t.comingSoon ? (
                        <span
                          style={{
                            fontSize: 10,
                            padding: "1px 5px",
                            borderRadius: 999,
                            background: "rgba(148, 163, 184, 0.2)",
                            color: "var(--text-muted, #64748b)",
                            marginLeft: "auto",
                            flexShrink: 0,
                          }}
                        >
                          敬请期待
                        </span>
                      ) : (
                        runningSet.has(t.id) && focusedId !== t.id && <span className="hh-sb__live" />
                      )}
                    </button>
                  ))}
                </div>
              )}
            </div>
          );
        })}
      </nav>

      <div className="hh-sb__foot">
        <button type="button" className="hh-sb__collapse" onClick={toggleCollapsed} title="收起 / 展开侧边栏 (Ctrl+B)">
          {collapsed ? <PanelLeftOpen /> : <PanelLeftClose />}
          {!collapsed && <span>收起侧边栏</span>}
        </button>
      </div>
    </aside>
  );
}
