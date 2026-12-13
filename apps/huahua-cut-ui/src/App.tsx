import { useEffect, useState } from "react";
import { Aurora, Toasts } from "@/fx/fx";
import { Home } from "@/home/Home";
import { Editor } from "@/editor/Editor";
import { useCut } from "@/lib/store";

export function App() {
  const view = useCut((s) => s.view);
  const boot = useCut((s) => s.boot);
  const [err, setErr] = useState("");

  useEffect(() => {
    boot().catch((e) => setErr(e.message || "引擎未连接"));
    if (localStorage.getItem("cut-fx") === "low") document.body.classList.add("fx-low");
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
      <Aurora />
      {err ? (
        <div className="placeholder" style={{ height: "100%" }}>
          <b style={{ color: "#fff" }}>引擎未连接</b>
          <span>{err}</span>
          <button className="btn" onClick={() => location.reload()}>重试</button>
        </div>
      ) : view === "home" ? (
        <Home />
      ) : (
        <Editor />
      )}
      <Toasts />
    </div>
  );
}
