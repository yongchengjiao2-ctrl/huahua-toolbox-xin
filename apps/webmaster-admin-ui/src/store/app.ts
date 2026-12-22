import { create } from "zustand";
import { api } from "@/api/endpoints";
import type { BoardUser, DashboardResponse, RuntimeMode } from "@/api/types";
import { PAGES, type PageKey } from "@/nav";

/** 路由：#/overview、#/users、#/users/<userId>（直接打开用户抽屉） */
export function parseHash(): { page: PageKey; userId?: string } {
  const [, page, id] = location.hash.replace(/^#/, "").split("/");
  const key = PAGES.some((p) => p.key === page) ? (page as PageKey) : "overview";
  return { page: key, userId: key === "users" && id ? decodeURIComponent(id) : undefined };
}

interface AppState {
  page: PageKey;
  /** 用户抽屉 */
  userId?: string;
  userTab?: string;
  go: (page: PageKey, userId?: string, userTab?: string) => void;
  syncFromHash: () => void;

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
    set({ page, userId, userTab, navOpen: false });
  },
  syncFromHash() {
    set({ ...parseHash(), userTab: undefined });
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
