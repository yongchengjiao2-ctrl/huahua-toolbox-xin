import { MethodPrompt } from "@/editor/AgentPanel";
import { ConfirmHost } from "@/fx/confirm";
import { useCallback, useEffect, useState } from "react";
import { Toasts } from "@/fx/fx";
import { Home } from "@/home/Home";
import { BootSplash, shouldPlayBootSplash } from "@/home/BootSplash";
import { NewWizard } from "@/home/NewWizard";
import { SettingsCenter } from "@/home/SettingsCenter";
import { Editor } from "@/editor/Editor";
import { RechargeDrawer } from "@/editor/RechargeDrawer";
import { isHost, native } from "@/lib/native";
import { useCut } from "@/lib/store";

export function App() {
  const view = useCut((s) => s.view);
  const boot = useCut((s) => s.boot);
  const wizard = useCut((s) => s.wizard);
  const settingsTab = useCut((s) => s.settingsTab);
  const [err, setErr] = useState("");
  const [splash, setSplash] = useState(() => shouldPlayBootSplash(isHost));
  const [ready, setReady] = useState(false);
  const hideSplash = useCallback(() => setSplash(false), []);

  useEffect(() => {
    boot()
      .then(() => setReady(true))
      .catch((e) => {
        setErr(e.message || "引擎未连接");
        setSplash(false);
      });
    if (localStorage.getItem("cut-fx") === "low") document.body.classList.add("fx-low");
    const zoom = Number(localStorage.getItem("cut-zoom"));
    if (zoom && zoom !== 1) native.zoom(zoom);
    const block = (e: DragEvent) => e.preventDefault();
    window.addEventListener("dragover", block);
    window.addEventListener("drop", block);
    return () => {
      window.removeEventListener("dragover", block);
      window.removeEventListener("drop", block);
    };
  }, [boot]);

  return (
    <div className="app">
      {err ? (
        <div className="placeholder" style={{ height: "100%" }}>
          <b>引擎未连接</b>
          <span>{err}</span>
          <button className="btn" onClick={() => location.reload()}>重试</button>
        </div>
      ) : view === "home" ? (
        <Home />
      ) : (
        <Editor />
      )}
      {wizard && <NewWizard />}
      {settingsTab && <SettingsCenter />}
      <RechargeDrawer />
      <Toasts />
      <ConfirmHost />
      <MethodPrompt />
      {splash && <BootSplash ready={ready} onDone={hideSplash} />}
    </div>
  );
}
