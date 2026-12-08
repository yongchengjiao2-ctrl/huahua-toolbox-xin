import { useEffect } from "react";
import { useRoute } from "@/core/router";
import { useSession } from "@/core/session";
import { usePrefs } from "@/core/prefs";
import { useConn } from "@/core/conn";
import { ConfirmHost, Toaster } from "@/ui";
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

export function App() {
  const form = useRoute((s) => s.form);
  const phase = useSession((s) => s.phase);
  const bootstrap = useSession((s) => s.bootstrap);
  const userId = useConn((s) => (s.user ? s.user.id : "local-admin"));
  const splashActive = useSplashStore((s) => s.active);

  useEffect(() => {
    installWindowNavigation();
    bootstrap();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // 账号切换后重新载入该账号的界面偏好与板块上次工具记忆
  useEffect(() => {
    usePrefs.getState().loadRemote();
    useDesk.getState().reloadLastTools();
  }, [userId]);

  useEffect(() => {
    if (form === "standaloneChat") document.title = "花花聊天";
    else if (form === "standaloneCanvas") document.title = "花花画布 · AI 漫剧与影视无限画布";
    else if (form === "petAgentPopup") document.title = "花花桌宠智能体";
  }, [form]);

  return (
    <>
      {form === "petAgentPopup" ? (
        phase === "ready" ? <PetAgentHud mode="standalone" /> : <BootScreen />
      ) : form === "standaloneChat" ? (
        phase === "ready" ? <StandaloneChatApp /> : <BootScreen />
      ) : form === "standaloneCanvas" ? (
        phase === "ready" ? <StandaloneCanvasApp /> : <BootScreen />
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
    </>
  );
}
