import { useEffect, useState } from "react";
import { Scissors } from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { isInDesktopShell, openHuahuaCut } from "@/core/desktop";

/**
 * 花花剪辑是独立软件（HuahuaCut.exe：独立进程、独立任务栏图标、开屏动画）。
 * 工具箱里只保留启动入口，打开即拉起或聚焦独立窗口。
 */
export default function HuahuaEdit(_: ToolPageProps) {
  const [launched, setLaunched] = useState(false);
  const inShell = isInDesktopShell();

  useEffect(() => {
    if (inShell) setLaunched(openHuahuaCut());
  }, [inShell]);

  return (
    <div style={{ height: "100%", minHeight: 420, display: "grid", placeItems: "center", background: "radial-gradient(80% 80% at 50% 30%, rgba(163,91,255,.18), transparent 70%)" }}>
      <div style={{ display: "flex", flexDirection: "column", alignItems: "center", gap: 18 }}>
        <div style={{ width: 84, height: 84, borderRadius: 24, display: "grid", placeItems: "center", background: "linear-gradient(135deg,#ff5fa2,#a35bff 55%,#ffb020)", boxShadow: "0 0 40px rgba(255,95,162,.5)" }}>
          <Scissors size={40} color="#fff" />
        </div>
        <b style={{ fontSize: 22, letterSpacing: ".08em" }}>花花剪辑</b>
        <button
          type="button"
          onClick={() => setLaunched(openHuahuaCut())}
          disabled={!inShell}
          style={{ padding: "10px 28px", borderRadius: 999, border: 0, cursor: inShell ? "pointer" : "default", color: "#fff", fontWeight: 700, background: "linear-gradient(120deg,#ff5fa2,#a35bff 52%,#ffb020)", boxShadow: "0 0 24px rgba(255,95,162,.45)", opacity: inShell ? 1 : 0.5 }}
        >
          {launched ? "已打开 · 再次聚焦" : "打开"}
        </button>
        {!inShell && <span style={{ opacity: 0.6, fontSize: 12 }}>仅桌面版可用</span>}
      </div>
    </div>
  );
}
