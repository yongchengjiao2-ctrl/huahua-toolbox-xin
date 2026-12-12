import { useEffect, useLayoutEffect, useRef, type WheelEvent } from "react";
import { clsx } from "@/core/format";
import { useSession } from "@/core/session";
import { useUi } from "@/core/ui-store";
import { useWindows } from "@/core/window";
import { hasOpenLayer } from "@/ui";
import { ChatDrawer } from "@/features/chat";
import { useGlobalHotkeys, useWarmWhiteLock } from "../AppShell";
import { BackgroundTaskFloater } from "../BackgroundTaskFloater";
import { BootScreen } from "../BootScreen";
import { CommandPalette } from "../CommandPalette";
import { Desk } from "../Desk";
import { OnboardingTour } from "../OnboardingTour";
import { Dock } from "./Dock";
import { useNativeOverlayGuard } from "../useNativeOverlayGuard";
import { MacSidebar } from "./MacSidebar";
import { MacTopBar } from "./MacTopBar";
import { usePrefs } from "@/core/prefs";
import { Launchpad } from "./Launchpad";
import { MAC_SPACE_INDEX, stepSpace, useCurrentSpaceId, useMac } from "./macStore";
import { MissionControl } from "./MissionControl";
import { hasCustomWindowChrome } from "./WindowControls";
import { postDesktopShellMessage } from "@/core/desktop";
import "./mac.css";

function isEditable(t: EventTarget | null) {
  const el = t as HTMLElement | null;
  if (!el) return false;
  const tag = el.tagName;
  return tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || el.isContentEditable;
}

/** 苹果式快捷键：Ctrl+←/→ 切换空间，Ctrl+↑ / F3 调度中心，F4 启动台 */
function useMacHotkeys(current: ReturnType<typeof useCurrentSpaceId>) {
  const curRef = useRef(current);
  curRef.current = current;
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const mac = useMac.getState();
      if (e.key === "F3" || ((e.ctrlKey || e.metaKey) && !e.shiftKey && !e.altKey && e.key === "ArrowUp" && !isEditable(e.target))) {
        if (hasOpenLayer() && !mac.missionOpen) return;
        e.preventDefault();
        mac.openMission();
        return;
      }
      if (e.key === "F4") {
        if (hasOpenLayer() && !mac.launchpadOpen) return;
        e.preventDefault();
        mac.openLaunchpad();
        return;
      }
      if (mac.missionOpen || mac.launchpadOpen) return;
      if ((e.ctrlKey || e.metaKey) && !e.shiftKey && !e.altKey && (e.key === "ArrowLeft" || e.key === "ArrowRight")) {
        if (isEditable(e.target) || hasOpenLayer()) return;
        e.preventDefault();
        stepSpace(curRef.current, e.key === "ArrowRight" ? 1 : -1);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);
}

/** 空间切换时的左右滑入动画（不重建 Desk，工具保活状态完全保留） */
function useSlideTransition(current: ReturnType<typeof useCurrentSpaceId>) {
  const ref = useRef<HTMLElement>(null);
  const prev = useRef(current);
  useLayoutEffect(() => {
    const el = ref.current;
    const from = prev.current;
    prev.current = current;
    if (!el || from === current) return;
    const a = from === "settings" ? 99 : MAC_SPACE_INDEX.get(from) ?? 50;
    const b = current === "settings" ? 99 : MAC_SPACE_INDEX.get(current) ?? 50;
    const cls = b >= a ? "hh-mac-view--in-right" : "hh-mac-view--in-left";
    el.classList.remove("hh-mac-view--in-right", "hh-mac-view--in-left");
    void el.offsetWidth; // 重新触发动画
    el.classList.add(cls);
    const t = window.setTimeout(() => el.classList.remove(cls), 520);
    return () => window.clearTimeout(t);
  }, [current]);
  return ref;
}

/** 苹果 Mac 风格外壳：顶部菜单栏 + 圆角主窗口 + 底部程序坞 + 调度中心 + 启动台 */
export function MacShell() {
  const phase = useSession((s) => s.phase);
  const focusedId = useWindows((s) => s.focusedId);
  const showDock = useMac((s) => s.showDock);
  const dockAutoHide = useMac((s) => s.dockAutoHide);
  useNativeOverlayGuard();
  const collapsed = usePrefs((s) => s.compactSidebar);
  const current = useCurrentSpaceId();
  const viewRef = useSlideTransition(current);
  const wheelLock = useRef(0);
  const wheelAcc = useRef(0);
  useWarmWhiteLock();
  useGlobalHotkeys();
  useMacHotkeys(current);

  // 桌面客户端：隐藏系统标题栏，改用侧边栏左上角的自绘窗口按钮；离开 Mac 风格界面时恢复系统标题栏
  const customChrome = hasCustomWindowChrome();
  useEffect(() => {
    if (!customChrome) return;
    // 主窗口始终使用自绘标题栏；离开界面时不再切回系统标题栏（否则会出现上下两排窗口按钮）
    const ensure = () => postDesktopShellMessage({ type: "window_use_custom_chrome" });
    ensure();
    window.addEventListener("focus", ensure);
    return () => window.removeEventListener("focus", ensure);
  }, [customChrome]);

  useEffect(() => {
    if (focusedId === "team-chat") useUi.getState().setChatDrawerOpen(false);
  }, [focusedId]);

  // 首页桌面上触控板左右横扫 = 切换空间（工具内部不拦截，避免和画布 / 时间线的横向滚动冲突）
  const onWheel = (e: WheelEvent) => {
    if (focusedId || current !== "home") return;
    if (Math.abs(e.deltaX) < Math.abs(e.deltaY) * 1.5) return;
    const now = Date.now();
    if (now < wheelLock.current) return;
    wheelAcc.current += e.deltaX;
    if (Math.abs(wheelAcc.current) > 90) {
      stepSpace(current, wheelAcc.current > 0 ? 1 : -1);
      wheelAcc.current = 0;
      wheelLock.current = now + 650;
    }
  };

  if (phase !== "ready") return <BootScreen />;

  return (
    <div className={clsx("hh-app hh-mac", collapsed && "hh-mac--sb-collapsed", showDock && !dockAutoHide && "hh-mac--dock", customChrome && "hh-mac--frameless")}>
      <MacSidebar />
      <div className="hh-mac__main">
        <MacTopBar />
        <main ref={viewRef} className="hh-viewport hh-mac-view" id="hh-viewport" onWheel={onWheel}>
          <Desk />
        </main>
      </div>
      {showDock && <Dock />}
      <CommandPalette />
      <ChatDrawer />
      <OnboardingTour />
      <BackgroundTaskFloater />
      <MissionControl />
      <Launchpad />
    </div>
  );
}
