import { MethodPrompt } from "@/editor/AgentPanel";
import { ConfirmHost } from "@/fx/confirm";
import { useCallback, useEffect, useState } from "react";
import { Toasts } from "@/fx/fx";
import { ElsewhereNotice } from "@/ui/ElsewhereNotice";
import { Home } from "@/home/Home";
import { BootSplash, shouldPlayBootSplash } from "@/home/BootSplash";
import { NewWizard } from "@/home/NewWizard";
import { SettingsCenter } from "@/home/SettingsCenter";
import { Editor } from "@/editor/Editor";
import { filesReady } from "@/lib/drops";
import { isHost, native, takeDrop } from "@/lib/native";
import { useCut } from "@/lib/store";

export function App() {
  const view = useCut((s) => s.view);
  const boot = useCut((s) => s.boot);
  const wizard = useCut((s) => s.wizard);
  const settingsTab = useCut((s) => s.settingsTab);
  const [err, setErr] = useState("");
  const [splash, setSplash] = useState(() => shouldPlayBootSplash(isHost));
  const [ready, setReady] = useState(false);
  const [dropping, setDropping] = useState(false);
  const hideSplash = useCallback(() => setSplash(false), []);

  useEffect(() => {
    boot()
      .then(() => { setReady(true); filesReady(); })
      .catch((e) => {
        setErr(e.message || "引擎未连接");
        setSplash(false);
      });
    if (localStorage.getItem("cut-fx") === "low") document.body.classList.add("fx-low");
    const zoom = Number(localStorage.getItem("cut-zoom"));
    if (zoom && zoom !== 1) native.zoom(zoom);
    // 从系统拖文件进来：素材栏、时间线、新建向导自己会接，拖到别的地方由这里接
    const files = (e: DragEvent) => !!e.dataTransfer?.types.includes("Files");
    const over = (e: DragEvent) => {
      setDropping(files(e) && !e.defaultPrevented);
      e.preventDefault();
    };
    const drop = (e: DragEvent) => {
      const mine = files(e) && !e.defaultPrevented;
      e.preventDefault();
      if (mine) takeDrop(e.dataTransfer!);
    };
    const end = () => setDropping(false);
    const leave = (e: DragEvent) => { if (!e.relatedTarget) end(); };
    window.addEventListener("dragover", over);
    window.addEventListener("drop", drop);
    window.addEventListener("drop", end, true);
    window.addEventListener("dragleave", leave);
    return () => {
      window.removeEventListener("dragover", over);
      window.removeEventListener("drop", drop);
      window.removeEventListener("drop", end, true);
      window.removeEventListener("dragleave", leave);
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

      <ElsewhereNotice />
      {dropping && <div className="drop-any"><b>松开导入素材</b><span>视频、图片、音频，或整个文件夹</span></div>}
      <Toasts />
      <ConfirmHost />
      <MethodPrompt />
      {splash && <BootSplash ready={ready} onDone={hideSplash} />}
    </div>
  );
}
