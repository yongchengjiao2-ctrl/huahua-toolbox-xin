/* 提示词偏好：宿主迁入的 ai-preferences.js。引擎读 window.hhAI 与 #aiPreferences，用 hh:preferences 事件打开，
 * 「返回模型选择」发出 hh:models，这里转成功能编辑器的地址 */
import { useEffect } from "react";
import { session } from "@/api/client";
import { useCutLock } from "@/components/CutLock";
import { engineApi, engineState, esc, keepReadOnly } from "@/engines/host";
import { useAuth } from "@/store/auth";
import { useApp } from "@/store/app";

/** args：[featureId, routeId, skillId] */
export function Prompts({ args }: { args: string[] }) {
  const role = useAuth((s) => s.role);
  const goSub = useApp((s) => s.goSub);
  const lock = useCutLock();
  const key = args.join("/");
  useEffect(() => {
    window.hhAI = { api: engineApi, esc, state: engineState(role, "features", () => session.token) };
    const [featureId = "", routeId = "", skillId = ""] = args;
    window.dispatchEvent(new CustomEvent("hh:preferences", { detail: { featureId, routeId, skillId } }));
    const back = (e: Event) => {
      const d = (e as CustomEvent).detail || {};
      goSub("features", "models", d.featureId ? ["edit", d.featureId, d.routeId || "", "", "", d.skillId || ""] : undefined);
    };
    window.addEventListener("hh:models", back);
    const unlock = lock ? keepReadOnly(document.getElementById("aiPreferences")!, lock) : undefined;
    return () => {
      unlock?.();
      window.removeEventListener("hh:models", back);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key, role, lock]);
  return <div id="aiPreferences" className="eng u6-prefs" />;
}
