import { ChatNotifierHost } from "@/features/chat/ChatNotifier";
import { Component, useEffect, type ErrorInfo, type ReactNode } from "react";
import { startSingleDeviceWatch } from "@/features/account/singleDevice";
import { installLaunchToasts } from "@/features/system/launchToasts";
import { useRoute } from "@/core/router";
import { useSession } from "@/core/session";
import { usePrefs } from "@/core/prefs";
import { useConn } from "@/core/conn";
import { postDesktopShellMessage } from "@/core/desktop";
import { Button, ConfirmHost, HuahuaLogo, Toaster } from "@/ui";
import { AppShell, DetachedShell } from "@/shell/AppShell";
import { installWindowNavigation, useDesk } from "@/shell/deskStore";
import { BootScreen } from "@/shell/BootScreen";
import { SplashIntro, useSplashStore } from "@/shell/SplashIntro";
import { AccountDialogs } from "@/features/account";
import { SystemDialogs } from "@/features/system";
import { StandaloneChatApp } from "@/features/chat";
import { PetAgentHud, PetCompanion } from "@/features/pet";
import { StandaloneCanvasApp } from "@/modules/canvas/StandaloneCanvasApp";

const SHOW_PET = false;

interface AppErrorBoundaryState {
  error: Error | null;
}

class AppErrorBoundary extends Component<{ children: ReactNode }, AppErrorBoundaryState> {
  state: AppErrorBoundaryState = { error: null };

  static getDerivedStateFromError(error: Error): AppErrorBoundaryState {
    return { error };
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    console.error("[huahua] Uncaught UI render error:", error, info);
  }

  private handleReload = () => {
    try {
      const u = new URL(window.location.href);
      u.searchParams.set("_bust", String(Date.now()));
      window.location.replace(u.toString());
    } catch {
      window.location.reload();
    }
  };

  private handleResetViewAndReload = () => {
    try {
      const keysToRemove: string[] = [];
      for (let i = 0; i < window.localStorage.length; i++) {
        const k = window.localStorage.key(i);
        if (k && (k.startsWith("huahua_v7_last_tool_by_space_") || k.startsWith("hh_mac_open_groups"))) {
          keysToRemove.push(k);
        }
      }
      for (const k of keysToRemove) window.localStorage.removeItem(k);
    } catch {
      /* ignore */
    }
    this.handleReload();
  };

  render() {
    if (this.state.error) {
      return (
        <div
          className="hh-boot hh-boot--warm-studio"
          style={{
            minHeight: "100vh",
            display: "flex",
            alignItems: "center",
            justifyContent: "center",
            padding: 24,
          }}
        >
          <div
            style={{
              maxWidth: 440,
              width: "100%",
              padding: "28px 26px",
              borderRadius: 20,
              background: "var(--surface, #ffffff)",
              border: "1px solid var(--border, rgba(180,130,60,0.22))",
              boxShadow: "0 20px 50px -18px rgba(28, 18, 8, 0.22)",
              textAlign: "center",
              display: "flex",
              flexDirection: "column",
              alignItems: "center",
              gap: 12,
            }}
          >
            <HuahuaLogo size={54} />
            <div style={{ fontSize: 18, fontWeight: 750, color: "var(--text, #2b2117)" }}>工作台界面组件正在恢复</div>
            <div style={{ fontSize: 13, lineHeight: 1.6, color: "var(--text-2, #6b5b4b)" }}>
              检测到界面分包或本地视图缓存刚刚发生版本切换，点击下方按钮即可立即刷新恢复正常界面。
            </div>
            <div style={{ display: "flex", gap: 10, marginTop: 6, flexWrap: "wrap", justifyContent: "center" }}>
              <Button variant="primary" onClick={this.handleReload}>
                立即重新加载
              </Button>
              <Button variant="soft" onClick={this.handleResetViewAndReload}>
                重置视图记忆并加载
              </Button>
            </div>
          </div>
        </div>
      );
    }
    return this.props.children;
  }
}

function AppContent() {
  const form = useRoute((s) => s.form);
  const phase = useSession((s) => s.phase);
  const bootstrap = useSession((s) => s.bootstrap);
  const userId = useConn((s) => (s.user ? s.user.id : "local-admin"));
  const splashActive = useSplashStore((s) => s.active);

  useEffect(() => {
    installWindowNavigation();
    bootstrap();
    startSingleDeviceWatch();
    installLaunchToasts();
    let raf2 = 0;
    const raf1 = window.requestAnimationFrame(() => {
      raf2 = window.requestAnimationFrame(() => {
        postDesktopShellMessage({ type: "huahua_first_paint_ready" });
      });
    });
    return () => {
      window.cancelAnimationFrame(raf1);
      if (raf2) window.cancelAnimationFrame(raf2);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // 账号切换后重新载入该账号的界面偏好与板块上次工具记忆
  useEffect(() => {
    usePrefs.getState().loadRemote();
    useDesk.getState().reloadLastTools();
  }, [userId]);

  useEffect(() => {
    if (form === "standaloneChat") document.title = "花花聊天";
    else if (form === "standaloneCanvas") document.title = "花花画布";
    else if (form === "petAgentPopup") document.title = "花花桌宠智能体";
  }, [form]);

  return (
    <>
      {form === "petAgentPopup" ? (
        phase === "ready" ? <PetAgentHud mode="standalone" /> : <BootScreen />
      ) : form === "standaloneChat" ? (
        phase === "ready" ? <StandaloneChatApp /> : <BootScreen />
      ) : form === "standaloneCanvas" ? (
        phase === "ready" || phase === "booting" ? <StandaloneCanvasApp /> : <BootScreen />
      ) : form === "detached" ? (
        <DetachedShell />
      ) : (
        <AppShell />
      )}
      {form === "main" && <SplashIntro phase={phase} />}
      {/* 花花桌宠小猫按需求暂不在界面中展示；如需恢复，取消下一行注释即可 */}
      {SHOW_PET && (form === "detached" || (form === "main" && !splashActive)) && phase === "ready" && <PetCompanion />}
      <AccountDialogs />
      <SystemDialogs />
      <ConfirmHost />
      <Toaster />
      {(form === "main" || form === "detached") && <ChatNotifierHost />}
    </>
  );
}

export function App() {
  return (
    <AppErrorBoundary>
      <AppContent />
    </AppErrorBoundary>
  );
}
