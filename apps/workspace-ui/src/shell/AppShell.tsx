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
import { SplashIntro } from "./SplashIntro";
import { useActiveTool } from "./useTools";
import "./shell.css";

function useGlobalHotkeys() {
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
  useHotkey("alt+f", (e) => {
    if (hasOpenLayer()) return;
    if (useWindows.getState().focusedId) {
      e.preventDefault();
      usePrefs.getState().toggleStageSize();
    }
  });
}

/** 主工作台外壳：板块直出侧栏 + 左侧运行中快切图标栏 + 中屏/全屏保活舞台 */
export function AppShell() {
  const phase = useSession((s) => s.phase);
  const compact = usePrefs((s) => s.compactSidebar);
  const focusedId = useWindows((s) => s.focusedId);
  useGlobalHotkeys();

  // 当聊天页聚焦时收起聊天抽屉
  useEffect(() => {
    if (focusedId === "team-chat") useUi.getState().setChatDrawerOpen(false);
  }, [focusedId]);

  return (
    <>
      {phase !== "ready" ? (
        <BootScreen />
      ) : (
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
        </div>
      )}
      <SplashIntro phase={phase} />
    </>
  );
}

/** 独立工具窗口（/?tool=x&detached=1 或 HuahuaYingce.exe 独立端）：精简标题条 + 全铺工具页（不播开机动画） */
export function DetachedShell() {
  const phase = useSession((s) => s.phase);
  const connUser = useConn((s) => s.user);
  const { tool } = useActiveTool();
  const isYingceStandalone =
    tool?.id === "collab-canvas" || new URLSearchParams(location.search).get("yingceOnly") === "1";

  useEffect(() => {
    if (isYingceStandalone) {
      document.title = "花花影策 · 无限画布";
    }
  }, [isYingceStandalone]);

  if (phase !== "ready") return <BootScreen />;
  const Icon = tool?.Icon || ExternalLink;
  return (
    <div className="hh-app hh-app--detached">
      <div className="hh-main">
        <div className="hh-detached-bar">
          <div className="hh-detached-bar__title">
            <Icon />
            <span className="hh-ellipsis">
              {isYingceStandalone ? "花花影策 · 无限画布专享端" : tool?.name || "花花工具箱"}
            </span>
          </div>
          <div className="hh-header__spacer" />
          <div id="hh-page-actions" className="hh-page-actions" />
          {isYingceStandalone && (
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
    </div>
  );
}
