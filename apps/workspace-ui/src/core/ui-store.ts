import { create } from "zustand";

let chatOpenInterceptor: (() => boolean) | null = null;
/** 聊天模块注册：返回 true 表示已用独立窗口打开聊天，抽屉不再展开。 */
export function setChatOpenInterceptor(fn: (() => boolean) | null) {
  chatOpenInterceptor = fn;
}

export interface LicenseAlert {
  alertCode?: string;
  alertMessage?: string;
  quotaData?: any;
}

export type PayOrder = Record<string, any>;

interface UiStore {
  /** 登录 / 连接模式对话框 */
  login: { open: boolean; notice: string };
  openLogin: (notice?: string) => void;
  closeLogin: () => void;

  /** 设备授权对话框 */
  license: { open: boolean; alert: LicenseAlert | null };
  openLicense: (alert?: LicenseAlert) => void;
  closeLicense: () => void;

  /** 订单收银台对话框 */
  payOrder: PayOrder | null;
  openPay: (order: PayOrder) => void;
  closePay: () => void;

  /** 命令面板 */
  paletteOpen: boolean;
  setPaletteOpen: (v: boolean) => void;

  /** 全局聊天抽屉 */
  chatDrawerOpen: boolean;
  setChatDrawerOpen: (v: boolean) => void;

  /** 通知中心 */
  notifyOpen: boolean;
  setNotifyOpen: (v: boolean) => void;

  /** 通用信息弹窗（公告 / 检查更新 / 洛雪音乐等） */
  sheet: { key: string; payload?: any } | null;
  openSheet: (key: string, payload?: any) => void;
  closeSheet: () => void;
}

export const useUi = create<UiStore>((set) => ({
  login: { open: false, notice: "" },
  openLogin: (notice = "") => set({ login: { open: true, notice } }),
  closeLogin: () => set({ login: { open: false, notice: "" } }),

  license: { open: false, alert: null },
  openLicense: (alert) => set({ license: { open: true, alert: alert || null } }),
  closeLicense: () => set({ license: { open: false, alert: null } }),

  payOrder: null,
  openPay: (order) => set({ payOrder: order }),
  closePay: () => set({ payOrder: null }),

  paletteOpen: false,
  setPaletteOpen: (v) => set({ paletteOpen: v }),

  chatDrawerOpen: false,
  setChatDrawerOpen: (v) => {
    // 桌面端：聊天在独立的任务栏窗口里打开，不再用抽屉
    if (v && chatOpenInterceptor && chatOpenInterceptor()) {
      set({ chatDrawerOpen: false });
      return;
    }
    set({ chatDrawerOpen: v });
  },

  notifyOpen: false,
  setNotifyOpen: (v) => set({ notifyOpen: v }),

  sheet: null,
  openSheet: (key, payload) => set({ sheet: { key, payload } }),
  closeSheet: () => set({ sheet: null }),
}));
