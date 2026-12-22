import { create } from "zustand";
import { api } from "@/api/endpoints";
import type { BoardUser, DashboardResponse, RuntimeMode } from "@/api/types";
import { loadLaunch, type LaunchResult } from "@/lib/launch";
import { PAGES, type PageKey } from "@/nav";

/** 路由：#/overview、#/users、#/users/<userId>（直接打开用户抽屉）、#/orders/<orderId>（直接打开订单抽屉） */
export function parseHash(): { page: PageKey; userId?: string; orderId?: string } {
  const [, page, id] = location.hash.replace(/^#/, "").split("/");
  const key = PAGES.some((p) => p.key === page) ? (page as PageKey) : "overview";
  return {
    page: key,
    userId: key === "users" && id ? decodeURIComponent(id) : undefined,
    orderId: key === "orders" && id ? decodeURIComponent(id) : undefined,
  };
}

interface AppState {
  page: PageKey;
  /** 用户抽屉 */
  userId?: string;
  userTab?: string;
  go: (page: PageKey, userId?: string, userTab?: string) => void;
  syncFromHash: () => void;

  /** 订单抽屉（任何页面都能打开；在订单页时同步到地址栏） */
  orderId?: string;
  openOrder: (id?: string) => void;
  /** 剪辑消费任务抽屉（预留单号或任务号） */
  task?: { id: string; userId?: string };
  openTask: (t?: { id: string; userId?: string }) => void;
  /** 财务数据变动后递增，各页据此刷新 */
  financeRev: number;
  bumpFinance: () => void;

  /** 收费上线检查（总览卡片、导航角标、检查页共用；60 秒内复用） */
  launch: LaunchResult | null;
  launchLoading: boolean;
  loadLaunch: (force?: boolean) => Promise<LaunchResult | null>;

  /** 导航角标与通知（均来自真实接口） */
  dashboard: DashboardResponse["dashboard"] | null;
  pendingReviews: number | null;
  runtime: RuntimeMode | null;
  loadBadges: () => Promise<void>;

  /** 用户列表（用户页、Ctrl K、订单表共用；5 秒内复用） */
  users: BoardUser[] | null;
  usersAt: number;
  loadUsers: (force?: boolean) => Promise<BoardUser[]>;

  navOpen: boolean;
  setNavOpen: (o: boolean) => void;
  searchOpen: boolean;
  setSearchOpen: (o: boolean) => void;
}

export const useApp = create<AppState>((set, get) => ({
  ...parseHash(),
  go(page, userId, userTab) {
    const hash = "#/" + page + (userId ? "/" + encodeURIComponent(userId) : "");
    if (location.hash !== hash) history.pushState(null, "", hash);
    set({ page, userId, userTab, navOpen: false, orderId: undefined });
  },
  syncFromHash() {
    set({ ...parseHash(), userTab: undefined });
  },

  openOrder(orderId) {
    const { page } = get();
    if (page === "orders") {
      const hash = "#/orders" + (orderId ? "/" + encodeURIComponent(orderId) : "");
      if (location.hash !== hash) history.pushState(null, "", hash);
    }
    set({ orderId });
  },
  openTask: (task) => set({ task }),
  financeRev: 0,
  bumpFinance: () => {
    set({ financeRev: get().financeRev + 1, launch: null });
    get().loadBadges();
  },

  launch: null,
  launchLoading: false,
  async loadLaunch(force) {
    const s = get();
    if (!force && s.launch && Date.now() - Date.parse(s.launch.at) < 60_000) return s.launch;
    if (s.launchLoading && !force) return s.launch;
    set({ launchLoading: true });
    try {
      const launch = await loadLaunch();
      set({ launch });
      return launch;
    } catch {
      return get().launch;
    } finally {
      set({ launchLoading: false });
    }
  },

  dashboard: null,
  pendingReviews: null,
  runtime: null,
  async loadBadges() {
    const [d, r, m] = await Promise.allSettled([api.dashboard(), api.reviewCount(), api.runtimeMode()]);
    set({
      dashboard: d.status === "fulfilled" ? d.value.dashboard : get().dashboard,
      pendingReviews: r.status === "fulfilled" ? r.value.pending : get().pendingReviews,
      runtime: m.status === "fulfilled" ? m.value : get().runtime,
    });
  },

  users: null,
  usersAt: 0,
  async loadUsers(force) {
    const s = get();
    if (!force && s.users && Date.now() - s.usersAt < 5000) return s.users;
    const res = await api.usersBoard();
    set({ users: res.users || [], usersAt: Date.now() });
    return res.users || [];
  },

  navOpen: false,
  setNavOpen: (navOpen) => set({ navOpen }),
  searchOpen: false,
  setSearchOpen: (searchOpen) => set({ searchOpen }),
}));

export const PAID_TIERS = ["pro_monthly", "pro_yearly", "studio_flagship"];
export const isPaid = (tier: string) => PAID_TIERS.includes(tier);
export const displayName = (u?: Pick<BoardUser, "displayName" | "username"> | null) => (u ? u.displayName || u.username : "");
