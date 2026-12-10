import { useEffect, useRef } from "react";
import { isInDesktopShell, postDesktopShellMessage } from "@/core/desktop";
import { useWindows } from "@/core/window";
import { useDesk } from "./deskStore";

/** 工具 → 桌面壳原生内嵌面板 target 映射 */
const TOOL_OVERLAY: Record<string, string> = {
  "831-episode-download": "browser831",
  "subtitle-removal": "vsr",
  "tts-studio": "tts",
  "tiktok-drama-downloader": "tiktok_downloader",
  "review-workspace": "review",
  "ai-manga-assistant": "manga",
  "codex-edit": "codex",
  "huahua-edit": "codex",
};

/**
 * 6.9.6 窗口层级守卫：原生内嵌面板（831/去字幕/TTS/下载器/审片播放器…）是盖在网页上方的原生控件，
 * 工具切到后台时若页面没来得及隐藏，就会出现「下面的界面跑到最上面」。
 * 这里在可见工具变化时，统一隐藏所有不可见工具的原生面板。
 */
export function useNativeOverlayGuard() {
  const focusedId = useWindows((s) => s.focusedId);
  const multiFrame = useWindows((s) => s.multiFrame);
  const frameIds = useWindows((s) => s.frameIds);
  const wins = useWindows((s) => s.wins);
  const layoutMode = useDesk((s) => s.layoutMode);
  const splitSlots = useDesk((s) => s.splitSlots);
  const prevVisible = useRef<Set<string>>(new Set());

  useEffect(() => {
    if (!isInDesktopShell()) return;
    const visibleTools = new Set<string>();
    const focusedWin = wins.find((w) => w.id === focusedId);
    if (multiFrame) frameIds.forEach((id) => visibleTools.add(id));
    else if (focusedId && focusedWin && focusedWin.mode !== "min") visibleTools.add(focusedId);
    if (layoutMode === "split") splitSlots.forEach((id) => id && visibleTools.add(id));
    if (layoutMode === "stage" && focusedId) visibleTools.add(focusedId);

    const visibleTargets = new Set<string>();
    visibleTools.forEach((id) => TOOL_OVERLAY[id] && visibleTargets.add(TOOL_OVERLAY[id]));

    // 只对「刚刚从可见变为不可见」的工具发送隐藏，避免干扰当前工具自己的停靠逻辑
    prevVisible.current.forEach((id) => {
      const target = TOOL_OVERLAY[id];
      if (!visibleTools.has(id) && target && !visibleTargets.has(target)) {
        postDesktopShellMessage({ type: "hide_embedded_overlays", action: "hide_embedded_overlays", target });
      }
    });
    prevVisible.current = visibleTools;
  }, [focusedId, multiFrame, frameIds, wins, layoutMode, splitSlots]);
}
