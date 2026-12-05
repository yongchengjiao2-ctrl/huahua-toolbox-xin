import { create } from "zustand";
import { api } from "@/core/api";
import { postDesktopShellMessage } from "@/core/desktop";

/** 桌宠动作（与后端 DesktopPetConfig.action 一致） */
export type PetAction = "idle" | "wave" | "jump" | "focus";

export const PET_ACTIONS: Array<{ value: PetAction; label: string }> = [
  { value: "idle", label: "待机呼吸" },
  { value: "wave", label: "元气挥手" },
  { value: "jump", label: "开心跳跃" },
  { value: "focus", label: "专注陪剪" },
];

export const PET_SIZE_MIN = 120;
export const PET_SIZE_MAX = 360;
export const PET_SIZE_DEFAULT = 205;
export const PET_DEFAULT_CHARACTER = "huahua-kitten";
export const PET_DEFAULT_NAME = "花花灵动小猫";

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

/** 等价旧版 syncDesktopPetWindowAndCompanion 的第 1 步：通知桌面壳（.NET 透明置顶窗口） */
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
  /** 写入新配置并同步桌面壳 / 网页桌宠（旧版 syncDesktopPetWindowAndCompanion） */
  apply: (cfg: PetConfig | null | undefined, opts?: { silent?: boolean }) => void;
  /** 拉取当前账号的桌宠状态（旧版 boot() 末尾的 /pets/state 同步） */
  load: () => Promise<PetConfig | null>;
  /** 修改桌宠设置（旧版 updateDesktopPetPatch）；失败时抛出错误 */
  update: (patch: PetPatch) => Promise<PetConfig | null>;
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
    if (res && res.state) get().apply(res.state);
    return (res && res.state) || null;
  },

  update: async (patch) => {
    const res = await api<{ state?: PetConfig }>("/api/v1/ecosystem/pets/state", { method: "POST", body: patch });
    if (res && res.state) get().apply(res.state);
    return (res && res.state) || null;
  },
}));

/** 便捷函数（非 React 环境可用） */
export function updatePet(patch: PetPatch) {
  return usePetStore.getState().update(patch);
}
