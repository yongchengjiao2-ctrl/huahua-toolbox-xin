import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { EyeOff, Settings, Sparkles } from "lucide-react";
import { api, errMsg } from "@/core/api";
import { useConn } from "@/core/conn";
import { isInDesktopShell, onDesktopMessage } from "@/core/desktop";
import { clsx } from "@/core/format";
import { navigate } from "@/core/router";
import { toast, useContextMenu } from "@/ui";
import { PetAvatar } from "./PetAvatar";
import {
  PET_ACTIONS,
  PET_DEFAULT_NAME,
  PET_SIZE_DEFAULT,
  PET_SIZE_MAX,
  PET_SIZE_MIN,
  petActionLabel,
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

/** 旧版 isInsideWebView2Shell */
export const isInsideWebView2Shell = isInDesktopShell;

/**
 * 桌宠伴侣（主工作台常驻挂载）：
 *  - 启动时拉取 /api/v1/ecosystem/pets/state 并同步（旧版 boot() 末尾）
 *  - 桌面壳内：store.apply 发送 desktop_pet_update；监听 desktop_pet_native_sync（原生右键菜单改动）
 *  - 浏览器内：右下角渲染可拖拽、双击跳跃的网页桌宠（旧版 #browserPetHost）
 */
export function PetCompanion() {
  const config = usePetStore((st) => st.config);
  const userId = useConn((st) => (st.user ? st.user.id : "local-admin"));

  // 启动 / 切换账号时同步桌宠状态
  useEffect(() => {
    usePetStore
      .getState()
      .load()
      .catch(() => {
        /* 与旧版一致：静默失败 */
      });
  }, [userId]);

  // 桌面壳原生窗口右键菜单修改 → 回写服务端（旧版 initDesktopPetBrowserBindings 第 2 部分）
  useEffect(() => {
    return onDesktopMessage("desktop_pet_native_sync", async (msg) => {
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
        // 原生窗口已是最新状态，这里只更新前端 store，避免回声
        usePetStore.getState().apply(res && res.state, { silent: true });
      } catch {
        /* ignore */
      }
    });
  }, []);

  if (!config || !config.enabled || isInDesktopShell()) return null;
  return <BrowserPet config={config} />;
}

/** 浏览器模式下的悬浮桌宠：按住拖拽、双击跳跃、右键快捷菜单 */
function BrowserPet({ config }: { config: PetConfig }) {
  const drag = useRef<{ sx: number; sy: number; ox: number; oy: number } | null>(null);
  const [pos, setPos] = useState<{ left: number; top: number } | null>(null);
  const [dragging, setDragging] = useState(false);
  const ctxMenu = useContextMenu();
  const size = Math.max(PET_SIZE_MIN, Math.min(PET_SIZE_MAX, Number(config.sizePx || PET_SIZE_DEFAULT)));
  const hasPos = pos !== null;

  // 浏览器窗口尺寸变化时把桌宠收回可视区域（仅注册一次）
  useEffect(() => {
    if (!hasPos) return;
    const clamp = () =>
      setPos((p) =>
        p ? { left: Math.max(0, Math.min(p.left, window.innerWidth - 60)), top: Math.max(0, Math.min(p.top, window.innerHeight - 60)) } : p
      );
    window.addEventListener("resize", clamp);
    return () => window.removeEventListener("resize", clamp);
  }, [hasPos]);

  const onPointerDown = (e: React.PointerEvent<HTMLDivElement>) => {
    if (e.button !== 0) return;
    const rect = e.currentTarget.getBoundingClientRect();
    drag.current = { sx: e.clientX, sy: e.clientY, ox: rect.left, oy: rect.top };
    e.currentTarget.setPointerCapture(e.pointerId);
    setDragging(true);
    setPos({ left: rect.left, top: rect.top });
  };
  const onPointerMove = (e: React.PointerEvent<HTMLDivElement>) => {
    const d = drag.current;
    if (!d) return;
    const nextLeft = Math.max(-size * 0.35, Math.min(window.innerWidth - size * 0.65, d.ox + (e.clientX - d.sx)));
    const nextTop = Math.max(-size * 0.2, Math.min(window.innerHeight - size * 0.65, d.oy + (e.clientY - d.sy)));
    setPos({ left: nextLeft, top: nextTop });
  };
  const endDrag = (e: React.PointerEvent<HTMLDivElement>) => {
    if (!drag.current) return;
    drag.current = null;
    setDragging(false);
    try {
      e.currentTarget.releasePointerCapture(e.pointerId);
    } catch {
      /* ignore */
    }
  };
  const onDoubleClick = async () => {
    try {
      await usePetStore.getState().update({ action: "jump" });
      toast.success("桌宠开心地跳了一下！");
    } catch (err) {
      toast.error(errMsg(err));
    }
  };
  const onContextMenu = (e: React.MouseEvent<HTMLDivElement>) => {
    ctxMenu.open(e, [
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
        key: "pet-settings",
        label: "打开桌宠设置",
        icon: <Settings size={14} />,
        onSelect: () => navigate("desktop-pet"),
      },
      {
        key: "pet-hide",
        label: "隐藏桌宠",
        icon: <EyeOff size={14} />,
        danger: true,
        onSelect: () => {
          usePetStore
            .getState()
            .update({ enabled: false })
            .then(() => toast.info("已隐藏桌宠"))
            .catch((err) => toast.error(errMsg(err)));
        },
      },
    ]);
  };

  const name = config.characterName || PET_DEFAULT_NAME;
  return (
    <>
      {createPortal(
        <div
          className={clsx(s.host, dragging && s.hostDragging)}
          style={{ width: size, height: size, ...(pos ? { left: pos.left, top: pos.top, right: "auto", bottom: "auto" } : null) }}
          title="按住拖动桌宠 · 双击跳一跳 · 右键快捷菜单"
          onPointerDown={onPointerDown}
          onPointerMove={onPointerMove}
          onPointerUp={endDrag}
          onPointerCancel={endDrag}
          onDoubleClick={onDoubleClick}
          onContextMenu={onContextMenu}
        >
          <span className={s.nameTag}>
            {name} · {petActionLabel(config.action)}
          </span>
          <PetAvatar characterId={config.characterId} action={config.action} size={size} />
        </div>,
        document.body
      )}
      {ctxMenu.node}
    </>
  );
}
