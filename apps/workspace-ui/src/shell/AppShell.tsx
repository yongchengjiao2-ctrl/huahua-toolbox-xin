import { useEffect } from "react";
import { CreditCard, ExternalLink, UserRound } from "lucide-react";
import { useConn } from "@/core/conn";
import { clsx } from "@/core/format";
import { useHotkey } from "@/core/hooks";
import { usePrefs } from "@/core/prefs";
import { navigate } from "@/core/router";
import { useSession } from "@/core/session";
import { useUi } from "@/core/ui-store";
import { useWindows } from "@/core/window";
import { Button, hasOpenLayer } from "@/ui";
import { ChatDrawer } from "@/features/chat";
import { Sidebar } from "./Sidebar";
import { Header } from "./Header";
import { StatusBar } from "./StatusBar";
import { Desk } from "./Desk";
import { ToolHost } from "./ToolHost";
import { CommandPalette } from "./CommandPalette";
import { BootScreen } from "./BootScreen";
import { OnboardingTour } from "./OnboardingTour";
import { BackgroundTaskFloater } from "./BackgroundTaskFloater";
import { migrateLegacyPinnedTools } from "./PinnedPicker";
import { useActiveTool } from "./useTools";
import { MacShell } from "./mac/MacShell";
import { hasCustomWindowChrome } from "./mac/WindowControls";
import { useNativeOverlayGuard } from "./useNativeOverlayGuard";
import { useMac } from "./mac/macStore";
import "./shell.css";

import { postDesktopShellMessage } from "@/core/desktop";

export function useWarmWhiteLock() {
  const resolvedAppearance = usePrefs((s) => s.resolvedAppearance);
  const accent = usePrefs((s) => s.accent);
  const pinned = usePrefs((s) => s.pinned);

  useEffect(() => {
    document.documentElement.setAttribute("data-appearance", resolvedAppearance);
    document.documentElement.setAttribute("data-accent", accent);
    document.documentElement.setAttribute("data-theme", resolvedAppearance === "dark" ? "dark" : accent);
    postDesktopShellMessage({
      type: "appearance_changed",
      appearance: resolvedAppearance,
      accent,
    });
  }, [resolvedAppearance, accent]);

  useEffect(() => {
    migrateLegacyPinnedTools();
  }, [pinned]);
}

export function useGlobalHotkeys() {
  const setPalette = useUi((s) => s.setPaletteOpen);
  const paletteOpen = useUi((s) => s.paletteOpen);
  const toggleChat = () => useUi.getState().setChatDrawerOpen(!useUi.getState().chatDrawerOpen);
  useHotkey("mod+k", (e) => {
    e.preventDefault();
    setPalette(!paletteOpen);
  });
  useHotkey("mod+b", (e) => {
    e.preventDefault();
    const p = usePrefs.getState();
    p.setCompactSidebar(!p.compactSidebar);
  });
  useHotkey("mod+j", (e) => {
    if (useWindows.getState().focusedId === "team-chat") return;
    e.preventDefault();
    toggleChat();
  });
  useHotkey("mod+d", (e) => {
    if (hasOpenLayer()) return;
    if (useWindows.getState().focusedId) {
      e.preventDefault();
      useWindows.getState().minimizeAll();
    }
  });
}

/** 主工作台外壳：按偏好在「苹果 Mac 风格」与「经典侧栏」之间切换 */
export function AppShell() {
  const shellStyle = useMac((s) => s.shellStyle);
  return shellStyle === "mac" ? <MacShell /> : <ClassicShell />;
}

/** 经典侧栏外壳：暖白创作工作室 + 7 大工作流板块 + 全屏保活舞台 */
function ClassicShell() {
  const phase = useSession((s) => s.phase);
  const compact = usePrefs((s) => s.compactSidebar);
  const focusedId = useWindows((s) => s.focusedId);
  useWarmWhiteLock();
  useGlobalHotkeys();
  useNativeOverlayGuard();

  // 当聊天页聚焦时收起聊天抽屉
  useEffect(() => {
    if (focusedId === "team-chat") useUi.getState().setChatDrawerOpen(false);
  }, [focusedId]);

  // 经典界面没有自绘窗口按钮，进入后使用系统标题栏
  useEffect(() => {
    if (phase === "ready" && hasCustomWindowChrome()) postDesktopShellMessage({ type: "window_use_native_chrome" });
  }, [phase]);

  if (phase !== "ready") {
    return <BootScreen />;
  }

  return (
    <div className={clsx("hh-app", compact && "hh-app--compact")}>
      <Sidebar />
      <div className="hh-main">
        <Header />
        <main className="hh-viewport" id="hh-viewport">
          <Desk />
        </main>
      </div>
      <StatusBar />
      <CommandPalette />
      <ChatDrawer />
      <OnboardingTour />
      <BackgroundTaskFloater />
    </div>
  );
}

/** 独立工具窗口（/?tool=x&detached=1 或独立画布端）：精简标题条 + 全铺工具页 */
export function DetachedShell() {
  const phase = useSession((s) => s.phase);
  const connUser = useConn((s) => s.user);
  const { tool } = useActiveTool();
  useWarmWhiteLock();

  const isCanvasStandalone =
    tool?.id === "yingce-collab-canvas" ||
    tool?.id === "collab-canvas" ||
    new URLSearchParams(location.search).get("yingceOnly") === "1";

  useEffect(() => {
    if (isCanvasStandalone) {
      document.title = "花花画布 · 无限画布";
    }
  }, [isCanvasStandalone]);

  if (phase !== "ready") return <BootScreen />;
  const Icon = tool?.Icon || ExternalLink;
  return (
    <div className="hh-app hh-app--detached">
      <div className="hh-main">
        <div className="hh-detached-bar">
          <div className="hh-detached-bar__title">
            <Icon />
            <span className="hh-ellipsis">
              {isCanvasStandalone ? "花花画布 · 无限画布专享端" : tool?.name || "花花工具箱"}
            </span>
          </div>
          <div className="hh-header__spacer" />
          <div id="hh-page-actions" className="hh-page-actions" />
          {isCanvasStandalone && (
            <div className="hh-row hh-gap-1" style={{ marginLeft: 8 }}>
              <Button size="sm" variant="ghost" icon={<CreditCard size={13} />} onClick={() => navigate("recharge-center")}>
                充值中心
              </Button>
              <Button
                size="sm"
                variant="soft"
                icon={<UserRound size={13} />}
                onClick={() => useUi.getState().openLogin()}
              >
                {connUser?.displayName || connUser?.username || "登录 / 切换账号"}
              </Button>
            </div>
          )}
        </div>
        <main className="hh-viewport" id="hh-viewport">
          <ToolHost tool={tool} />
        </main>
      </div>
      <StatusBar />
      <BackgroundTaskFloater />
    </div>
  );
}
