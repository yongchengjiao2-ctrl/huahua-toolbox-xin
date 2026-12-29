import { useEffect } from "react";
import { openStandaloneCanvas } from "@/core/desktop";
import { useWindows } from "@/core/window";

// 兼容旧版保存的工作区，画布只在独立窗口挂载。
export default function CollabCanvas() {
  useEffect(() => {
    openStandaloneCanvas();
    useWindows.getState().close("yingce-collab-canvas");
  }, []);
  return null;
}
