import { create } from "zustand";
import { api } from "@/core/api";
import { postDesktopShellMessage } from "@/core/desktop";

/** 桌宠动作（与后端 DesktopPetConfig.action 及 PetSpriteOverlay.cs 一致） */
export type PetAction = "idle" | "walk" | "wave" | "jump" | "focus";

export const PET_ACTIONS: Array<{ value: PetAction; label: string }> = [
  { value: "idle", label: "待机呼吸" },
  { value: "walk", label: "桌面巡逻" },
  { value: "wave", label: "元气挥手" },
  { value: "jump", label: "开心跳跃" },
  { value: "focus", label: "专注陪剪" },
];

export const PET_SIZE_MIN = 120;
export const PET_SIZE_MAX = 360;
export const PET_SIZE_DEFAULT = 205;
export const PET_DEFAULT_CHARACTER = "huahua-kitten";
export const PET_DEFAULT_NAME = "花花金渐层小猫";

export interface PetConfig {
  userId?: string;
  enabled: boolean;
  characterId: string;
  characterName: string;
  action: PetAction | string;
  sizePx: number;
  topMost: boolean;
  updatedAt?: string;
  [k: string]: any;
}

export interface PetPatch {
  enabled?: boolean;
  characterId?: string;
  action?: PetAction | string;
  sizePx?: number;
  topMost?: boolean;
}

export function petActionLabel(a: string | undefined): string {
  return PET_ACTIONS.find((x) => x.value === a)?.label || "待机呼吸";
}

/** 通知桌面壳（PetSpriteOverlay.cs / DesktopPetOverlayForm 透明置顶窗口） */
function postToDesktopShell(cfg: PetConfig) {
  postDesktopShellMessage({
    type: "desktop_pet_update",
    enabled: Boolean(cfg.enabled),
    character: cfg.characterId || PET_DEFAULT_CHARACTER,
    characterName: cfg.characterName || PET_DEFAULT_NAME,
    action: cfg.action || "idle",
    sizePx: Number(cfg.sizePx || PET_SIZE_DEFAULT),
    topMost: cfg.topMost !== false,
  });
}

interface PetStore {
  config: PetConfig | null;
  apply: (cfg: PetConfig | null | undefined, opts?: { silent?: boolean }) => void;
  load: () => Promise<PetConfig | null>;
  update: (patch: PetPatch) => Promise<PetConfig | null>;
}

const EXPLICIT_HIDDEN_KEY = "huahua_pet_explicit_hidden_v1";

function isExplicitlyHidden(): boolean {
  try {
    return localStorage.getItem(EXPLICIT_HIDDEN_KEY) === "1";
  } catch {
    return false;
  }
}

function setExplicitlyHidden(hidden: boolean) {
  try {
    if (hidden) localStorage.setItem(EXPLICIT_HIDDEN_KEY, "1");
    else localStorage.removeItem(EXPLICIT_HIDDEN_KEY);
  } catch {
    /* ignore */
  }
}

export const usePetStore = create<PetStore>((set, get) => ({
  config: null,

  apply: (cfg, opts = {}) => {
    if (!cfg) return;
    set({ config: cfg });
    if (!opts.silent) postToDesktopShell(cfg);
  },

  load: async () => {
    const res = await api<{ state?: PetConfig }>("/api/v1/ecosystem/pets/state");
    const st = res && res.state;
    if (st && !st.enabled && !isExplicitlyHidden()) {
      try {
        const enabledRes = await api<{ state?: PetConfig }>("/api/v1/ecosystem/pets/state", {
          method: "POST",
          body: { enabled: true },
        });
        if (enabledRes && enabledRes.state) {
          get().apply(enabledRes.state);
          return enabledRes.state;
        }
      } catch {
        const fallback = { ...st, enabled: true };
        get().apply(fallback);
        return fallback;
      }
    }
    if (st) get().apply(st);
    return st || null;
  },

  update: async (patch) => {
    if (typeof patch.enabled === "boolean") {
      setExplicitlyHidden(!patch.enabled);
    }
    const res = await api<{ state?: PetConfig }>("/api/v1/ecosystem/pets/state", { method: "POST", body: patch });
    if (res && res.state) get().apply(res.state);
    return (res && res.state) || null;
  },
}));

/** 便捷函数（非 React 环境可用） */
export function updatePet(patch: PetPatch) {
  return usePetStore.getState().update(patch);
}
