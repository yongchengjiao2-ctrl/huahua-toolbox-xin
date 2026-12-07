import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { Bot, EyeOff, Minus, Plus, Settings, Sparkles, X } from "lucide-react";
import { api, errMsg } from "@/core/api";
import { useConn } from "@/core/conn";
import { isInDesktopShell, onDesktopMessage } from "@/core/desktop";
import { clsx } from "@/core/format";
import { useHotkey } from "@/core/hooks";
import { navigate } from "@/core/router";
import { HuahuaLogo, toast, useContextMenu } from "@/ui";
import { PetAvatar } from "./PetAvatar";
import { PetAgentHud } from "./PetAgentHud";
import { usePetAgentStore } from "./agentStore";
import {
  PET_ACTIONS,
  PET_DEFAULT_NAME,
  PET_SIZE_DEFAULT,
  PET_SIZE_MAX,
  PET_SIZE_MIN,
  usePetStore,
  type PetConfig,
} from "./store";
import s from "./pet.module.css";

export {
  usePetStore,
  updatePet,
  PET_ACTIONS,
  PET_SIZE_DEFAULT,
  PET_SIZE_MAX,
  PET_SIZE_MIN,
  PET_DEFAULT_CHARACTER,
  PET_DEFAULT_NAME,
  petActionLabel,
} from "./store";
export type { PetConfig, PetPatch, PetAction } from "./store";
export { PetAvatar, petVariantOf, petTintOf } from "./PetAvatar";
export { PetAgentHud } from "./PetAgentHud";
export { usePetAgentStore } from "./agentStore";
export type * from "./agentTypes";

/** 旧版 isInsideWebView2Shell */
export const isInsideWebView2Shell = isInDesktopShell;

const MINIMIZED_STORAGE_KEY = "huahua_browser_pet_minimized_v1";

/**
 * 桌宠伴侣（主工作台常驻挂载）：
 *  - 打开应用即默认召唤桌宠，点击桌宠即刻呼出统一的「花花助手」对话框
 *  - 全局快捷键 Ctrl+Shift+A 随时开关对话框
 *  - 桌面壳与网页端共用同一套简洁对话框 UI
 */
export function PetCompanion() {
  const config = usePetStore((st) => st.config);
  const userId = useConn((st) => (st.user ? st.user.id : "local-admin"));
  const hudOpen = usePetAgentStore((st) => st.hudOpen);

  useHotkey("ctrl+shift+a", () => {
    usePetAgentStore.getState().toggleHud();
  });

  useEffect(() => {
    usePetStore
      .getState()
      .load()
      .catch(() => {
        /* 静默失败 */
      });
    usePetAgentStore
      .getState()
      .loadInitial()
      .catch(() => {
        /* 静默失败 */
      });
  }, [userId]);

  useEffect(() => {
    const offSync = onDesktopMessage("desktop_pet_native_sync", async (msg) => {
      try {
        const res = await api<{ state?: PetConfig }>("/api/v1/ecosystem/pets/state", {
          method: "POST",
          body: {
            enabled: msg.enabled,
            characterId: msg.characterId,
            action: msg.action,
            sizePx: msg.sizePx,
            topMost: msg.topMost,
          },
        });
        usePetStore.getState().apply(res && res.state, { silent: true });
      } catch {
        /* ignore */
      }
    });

    const offToggleHud = onDesktopMessage("toggle_pet_agent_hud", () => {
      usePetAgentStore.getState().toggleHud();
    });

    const offOpenTool = onDesktopMessage("pet_agent_open_tool", (msg) => {
      if (msg && msg.toolId) {
        navigate(String(msg.toolId), msg.params ? { sub: msg.params } : undefined);
      }
    });

    return () => {
      offSync();
      offToggleHud();
      offOpenTool();
    };
  }, []);

  const inShell = isInDesktopShell();
  const effectiveConfig: PetConfig = config || {
    enabled: true,
    characterId: "huahua-kitten",
    characterName: PET_DEFAULT_NAME,
    action: "idle",
    sizePx: 148,
    topMost: true,
  };
  const showBrowserPet = !inShell && effectiveConfig.enabled !== false && !hudOpen;

  return (
    <>
      {showBrowserPet && <BrowserPet config={effectiveConfig} />}
      {!inShell && effectiveConfig.enabled === false && !hudOpen &&
        createPortal(
          <div className={s.dockWrap}>
            <button
              type="button"
              className={s.dockBtn}
              title="点击召唤花花助手 (Ctrl+Shift+A)"
              onClick={() => {
                void usePetStore.getState().update({ enabled: true });
                usePetAgentStore.getState().setHudOpen(true);
              }}
            >
              <HuahuaLogo size={24} />
              <span>花花助手</span>
            </button>
          </div>,
          document.body
        )}
      <PetAgentHud mode="floating" />
    </>
  );
}

/** 浏览器模式下的悬浮桌宠：打开应用自动出现，单击即弹出对话框，按住可拖拽 */
function BrowserPet({ config }: { config: PetConfig }) {
  const drag = useRef<{ sx: number; sy: number; ox: number; oy: number; moved: boolean } | null>(null);
  const [pos, setPos] = useState<{ left: number; top: number } | null>(null);
  const [dragging, setDragging] = useState(false);
  const [closing, setClosing] = useState(false);
  const [minimized, setMinimized] = useState<boolean>(() => {
    try {
      return sessionStorage.getItem(MINIMIZED_STORAGE_KEY) === "1";
    } catch {
      return false;
    }
  });
  const ctxMenu = useContextMenu();
  const bubbleText = usePetAgentStore((st) => st.bubbleText);
  const bubbleTone = usePetAgentStore((st) => st.bubbleTone);
  const hudOpen = usePetAgentStore((st) => st.hudOpen);

  const fullSize = Math.max(PET_SIZE_MIN, Math.min(PET_SIZE_MAX, Number(config.sizePx || PET_SIZE_DEFAULT)));
  const activeSize = minimized ? 44 : fullSize;
  const hasPos = pos !== null;

  const setMinimizedPersisted = (next: boolean) => {
    setMinimized(next);
    try {
      sessionStorage.setItem(MINIMIZED_STORAGE_KEY, next ? "1" : "0");
    } catch {
      /* ignore */
    }
  };

  useEffect(() => {
    if (!hasPos) return;
    const clamp = () =>
      setPos((p) =>
        p
          ? {
              left: Math.max(0, Math.min(p.left, window.innerWidth - 52)),
              top: Math.max(0, Math.min(p.top, window.innerHeight - 52)),
            }
          : p
      );
    window.addEventListener("resize", clamp);
    return () => window.removeEventListener("resize", clamp);
  }, [hasPos]);

  const handleClosePet = async (e?: React.MouseEvent) => {
    e?.stopPropagation();
    e?.preventDefault();
    if (closing) return;
    setClosing(true);
    try {
      await usePetStore.getState().update({ enabled: false });
      toast.info("已隐藏桌宠，可在「休闲娱乐 → 花花桌宠」随时重新召唤");
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setClosing(false);
    }
  };

  const handleToggleMinimize = (e: React.MouseEvent) => {
    e.stopPropagation();
    e.preventDefault();
    setMinimizedPersisted(!minimized);
  };

  const stopBtnPropagation = (e: React.SyntheticEvent) => {
    e.stopPropagation();
  };

  const onPointerDown = (e: React.PointerEvent<HTMLDivElement>) => {
    if (e.button !== 0) return;
    const rect = e.currentTarget.getBoundingClientRect();
    drag.current = { sx: e.clientX, sy: e.clientY, ox: rect.left, oy: rect.top, moved: false };
    e.currentTarget.setPointerCapture(e.pointerId);
    setDragging(true);
    setPos({ left: rect.left, top: rect.top });
  };

  const onPointerMove = (e: React.PointerEvent<HTMLDivElement>) => {
    const d = drag.current;
    if (!d) return;
    const dx = e.clientX - d.sx;
    const dy = e.clientY - d.sy;
    if (Math.hypot(dx, dy) > 4) d.moved = true;
    const nextLeft = Math.max(-activeSize * 0.2, Math.min(window.innerWidth - activeSize * 0.8, d.ox + dx));
    const nextTop = Math.max(-activeSize * 0.15, Math.min(window.innerHeight - activeSize * 0.8, d.oy + dy));
    setPos({ left: nextLeft, top: nextTop });
  };

  const endDrag = (e: React.PointerEvent<HTMLDivElement>) => {
    const d = drag.current;
    if (!d) return;
    const wasMoved = d.moved;
    drag.current = null;
    setDragging(false);
    try {
      e.currentTarget.releasePointerCapture(e.pointerId);
    } catch {
      /* ignore */
    }
    if (!wasMoved) {
      if (minimized) {
        setMinimizedPersisted(false);
      }
      usePetAgentStore.getState().toggleHud();
    }
  };

  const onDoubleClick = async () => {
    if (minimized) {
      setMinimizedPersisted(false);
      return;
    }
    try {
      await usePetStore.getState().update({ action: "jump" });
    } catch (err) {
      toast.error(errMsg(err));
    }
  };

  const onContextMenu = (e: React.MouseEvent<HTMLDivElement>) => {
    ctxMenu.open(e, [
      {
        key: "pet-agent-toggle",
        label: hudOpen ? "收起对话框" : "打开花花对话 (Ctrl+Shift+A)",
        icon: <Bot size={14} />,
        onSelect: () => usePetAgentStore.getState().toggleHud(),
      },
      { separator: true },
      { section: "互动动作" },
      ...PET_ACTIONS.map((a) => ({
        key: `act-${a.value}`,
        label: a.label,
        icon: <Sparkles size={14} />,
        active: config.action === a.value,
        onSelect: () => {
          usePetStore
            .getState()
            .update({ action: a.value })
            .catch((err) => toast.error(errMsg(err)));
        },
      })),
      { separator: true },
      {
        key: "pet-minimize",
        label: minimized ? "还原尺寸" : "缩小为角标",
        icon: minimized ? <Plus size={14} /> : <Minus size={14} />,
        onSelect: () => setMinimizedPersisted(!minimized),
      },
      {
        key: "pet-settings",
        label: "桌宠形象与技能",
        icon: <Settings size={14} />,
        onSelect: () => navigate("desktop-pet"),
      },
      {
        key: "pet-hide",
        label: "隐藏桌宠",
        icon: <EyeOff size={14} />,
        danger: true,
        onSelect: () => void handleClosePet(),
      },
    ]);
  };

  const name = config.characterName || PET_DEFAULT_NAME;

  return (
    <>
      {createPortal(
        <div
          className={clsx(s.host, minimized && s.hostMinimized, dragging && s.hostDragging)}
          style={{
            width: activeSize,
            height: activeSize,
            ...(pos ? { left: pos.left, top: pos.top, right: "auto", bottom: "auto" } : { right: 20, bottom: 24 }),
          }}
          title={`${name} · 点击打开对话框 · 按住拖动`}
          onPointerDown={onPointerDown}
          onPointerMove={onPointerMove}
          onPointerUp={endDrag}
          onPointerCancel={endDrag}
          onDoubleClick={onDoubleClick}
          onContextMenu={onContextMenu}
        >
          <div
            className={clsx(s.ctrlBar, minimized && s.ctrlBarMini)}
            onPointerDown={stopBtnPropagation}
            onClick={stopBtnPropagation}
            onDoubleClick={stopBtnPropagation}
          >
            <button
              type="button"
              className={s.ctrlBtn}
              title={minimized ? "还原桌宠" : "缩小为角标"}
              aria-label={minimized ? "还原桌宠" : "缩小桌宠"}
              onPointerDown={stopBtnPropagation}
              onClick={handleToggleMinimize}
            >
              {minimized ? <Plus size={12} strokeWidth={2.6} /> : <Minus size={12} strokeWidth={2.6} />}
            </button>
            <button
              type="button"
              className={clsx(s.ctrlBtn, s.ctrlBtnClose)}
              title="隐藏桌宠"
              aria-label="隐藏桌宠"
              disabled={closing}
              onPointerDown={stopBtnPropagation}
              onClick={(e) => void handleClosePet(e)}
            >
              <X size={12} strokeWidth={2.6} />
            </button>
          </div>

          {minimized ? (
            <div className={s.miniPillInner}>
              <HuahuaLogo size={32} />
            </div>
          ) : (
            <>
              {bubbleText && (
                <div
                  className={clsx(
                    s.speechBubble,
                    bubbleTone === "working" && s.speechBubbleWorking
                  )}
                  onPointerDown={(e) => e.stopPropagation()}
                  onClick={(e) => {
                    e.stopPropagation();
                    usePetAgentStore.getState().setHudOpen(true);
                  }}
                >
                  {bubbleText}
                </div>
              )}
              <PetAvatar
                characterId={config.characterId}
                action={config.action}
                size={fullSize}
              />
            </>
          )}
        </div>,
        document.body
      )}
      {ctxMenu.node}
    </>
  );
}
