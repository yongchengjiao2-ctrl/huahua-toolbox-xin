import { useMemo } from "react";
import { Check, ChevronDown, Crown, ChevronRight, ExternalLink, LayoutGrid, LogIn, MessageCircle, Settings, Star } from "lucide-react";
import { useConn } from "@/core/conn";
import { isInDesktopShell, openDetachedTool } from "@/core/desktop";
import { clsx } from "@/core/format";
import { usePrefs } from "@/core/prefs";
import { navigate } from "@/core/router";
import { useUi } from "@/core/ui-store";
import { useWindows } from "@/core/window";
import { SPACES } from "@/registry/tools";
import { IconButton, Menu, type MenuItemDef } from "@/ui";
import { useChatUnread } from "@/features/chat";
import { launchHuahuaEditIfDesktop, showDesk, showSettings, useDesk } from "../deskStore";
import { AccountButton, NotificationButton, QuickAppsMenu } from "../Header";
import { togglePinnedSync } from "../PinnedPicker";
import { useTools, useVisibleTools } from "../useTools";
import { ControlCenterButton } from "./ControlCenter";
import { goSpace, MAC_SPACES } from "./macStore";
import { startWindowDrag, WindowControls } from "./WindowControls";
import { useTrialInfo } from "@/features/account/trial";

/**
 * 单行顶栏：左侧「空间 › 当前工具 ▾」（同空间工具用下拉框切换），右侧页面操作 + 少量图标。
 * 原先的板块切换条、页面大标题与描述、今日已赚、台前调度等按钮都收进下拉框或控制中心。
 */
export function MacTopBar() {
  const trial = useTrialInfo();
  const deskView = useDesk((s) => s.view);
  const focusedId = useWindows((s) => s.focusedId);
  const tools = useTools();
  const visible = useVisibleTools();
  const pinned = usePrefs((s) => s.pinned);
  const conn = useConn();
  const chat = useChatUnread();
  const chatOpen = useUi((s) => s.chatDrawerOpen);

  const focusedTool = focusedId ? tools.find((t) => t.id === focusedId) : undefined;
  const spaceId = focusedTool ? focusedTool.space : deskView;
  const space = SPACES.find((s) => s.id === spaceId) || MAC_SPACES.find((s) => s.id === spaceId);
  const siblings = useMemo(
    () => (space ? visible.filter((t) => t.space === space.id && t.id !== "home") : []),
    [space, visible]
  );
  const isLoggedIn = Boolean(conn.token && conn.user);

  const toolMenu: MenuItemDef[] = useMemo(() => {
    if (!focusedTool) return [];
    const items: MenuItemDef[] = [];
    if (siblings.length > 1) {
      items.push({ section: `${space?.name || ""} · 切换工具` });
      for (const t of siblings) {
        const Icon = t.Icon;
        items.push({
          label: t.comingSoon ? `${t.short || t.name}（敬请期待）` : t.short || t.name,
          icon: <Icon />,
          active: t.id === focusedTool.id,
          hint: t.id === focusedTool.id ? <Check size={13} /> : undefined,
          onSelect: () => navigate(t.id),
        });
      }
      items.push({ separator: true });
    }
    const isPinned = pinned.includes(focusedTool.id);
    if (!focusedTool.comingSoon) {
      items.push(
        {
          label: "在新窗口打开",
          icon: <ExternalLink />,
          onSelect: () => {
            if (focusedTool.id === "huahua-edit" && isInDesktopShell()) launchHuahuaEditIfDesktop();
            else openDetachedTool(focusedTool.id, focusedTool.name);
          },
        },
        {
          label: isPinned ? "从我的常用移除" : "加入我的常用",
          icon: <Star />,
          onSelect: () => togglePinnedSync(focusedTool.id, { notify: true, toolName: focusedTool.short }),
        }
      );
    }
    return items;
  }, [focusedTool, pinned, siblings, space]);

  const ToolIcon = focusedTool?.Icon;

  return (
    <header className="hh-header hh-topbar" onMouseDown={startWindowDrag}>
      <div className="hh-topbar__crumbs">
        {deskView === "settings" && !focusedTool ? (
          <span className="hh-topbar__title">后台设置</span>
        ) : deskView === "all" && !focusedTool ? (
          <span className="hh-topbar__title">更多功能</span>
        ) : (
          <>
            {space && space.id !== "home" ? (
              <button type="button" className="hh-topbar__space" onClick={() => goSpace(space.id)} title={space.desc}>
                {space.name}
              </button>
            ) : (
              <span className={clsx(focusedTool ? "hh-topbar__space" : "hh-topbar__title")}>工作台</span>
            )}
            {focusedTool && (focusedTool.name !== space?.name || siblings.length > 1) && (
              <>
                <ChevronRight size={14} className="hh-topbar__sep" />
                <Menu
                  width={240}
                  items={toolMenu}
                  trigger={
                    <button type="button" className="hh-topbar__tool" title={focusedTool.description || focusedTool.name}>
                      {ToolIcon && <ToolIcon size={15} />}
                      <span className="hh-ellipsis">
                        {focusedTool.name}
                        {focusedTool.comingSoon ? " · 敬请期待" : ""}
                      </span>
                      <ChevronDown size={13} className="hh-topbar__caret" />
                    </button>
                  }
                />
              </>
            )}
          </>
        )}
      </div>

      <div className="hh-topbar__right">
        <div id="hh-page-actions" className="hh-page-actions" style={focusedId === "team-chat" ? { display: "none" } : undefined} />
        <span className="hh-topbar__divider" aria-hidden="true" />
        <IconButton size="sm" label="更多功能" active={deskView === "all" && !focusedId} onClick={() => showDesk("all")}>
          <LayoutGrid />
        </IconButton>
        <ControlCenterButton />
        <QuickAppsMenu mac />
        <NotificationButton />
        <IconButton
          size="sm"
          label="好友聊天 (Ctrl+J)"
          badge={chat.unread > 0 ? (chat.unread > 99 ? "99+" : chat.unread) : undefined}
          active={chatOpen}
          onClick={() => useUi.getState().setChatDrawerOpen(!chatOpen)}
        >
          <MessageCircle />
        </IconButton>
        <IconButton size="sm" label="后台设置" active={deskView === "settings" && !focusedId} onClick={() => showSettings("general")}>
          <Settings />
        </IconButton>
        {!isLoggedIn && (
          <button type="button" className="hh-topbar__login" onClick={() => useUi.getState().openLogin()}>
            <LogIn size={13} />
            <span>登录</span>
          </button>
        )}
        <button
          type="button"
          className="hh-topbar__upgrade"
          title={trial.paid ? "会员中心" : trial.active ? `首月免费剩余 ${trial.daysLeft} 天` : "包月 ¥30 · 单月 ¥39"}
          onClick={() => navigate("membership-center")}
        >
          <Crown size={13} />
          <span>{trial.paid ? "会员" : trial.active ? `首月免费 · 剩${trial.daysLeft}天` : "开通会员"}</span>
        </button>
        <AccountButton />
        <WindowControls />
      </div>
    </header>
  );
}
