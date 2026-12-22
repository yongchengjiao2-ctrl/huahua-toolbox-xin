import { create } from "zustand";
import { api } from "@/api/endpoints";
import { session } from "@/api/client";
import type { BoardUser, DashboardResponse, RuntimeMode } from "@/api/types";
import { PAGES, type PageKey } from "@/nav";
import { hashOf, routeFromLocation } from "@/access";

/** 路由：#/overview、#/users、#/users/<userId>（直接打开用户抽屉）；
 * UI-06：其余页面 #/<页>/<分栏>/<参数…>，并兼容旧版 #<tab>、?tab=<tab>（见 access.ts） */
export function parseHash(): { page: PageKey; userId?: string; sub?: string; args?: string[] } {
  const r = routeFromLocation((k) => PAGES.some((p) => p.key === k));
  const key = r?.page ?? "overview";
  if (key === "users") return { page: key, userId: r?.sub || undefined, sub: undefined, args: undefined };
  return { page: key, userId: undefined, sub: r?.sub, args: r?.args };
}

interface AppState {
  page: PageKey;
  /** 用户抽屉 */
  userId?: string;
  userTab?: string;
  /** UI-06：页内分栏与参数（#/<页>/<分栏>/<参数…>） */
  sub?: string;
  args?: string[];
  go: (page: PageKey, userId?: string, userTab?: string) => void;
  /** UI-06：跳到某页的某个分栏 */
  goSub: (page: PageKey, sub?: string, args?: string[], replace?: boolean) => void;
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
    set({ page, userId, userTab, sub: undefined, args: undefined, navOpen: false });
  },
  goSub(page, sub, args, replace) {
    const hash = hashOf({ page, sub, args });
    if (location.hash !== hash) history[replace ? "replaceState" : "pushState"](null, "", hash);
    set({ page, sub, args, userId: undefined, navOpen: false });
  },
  syncFromHash() {
    set({ ...parseHash(), userTab: undefined });
  },

  dashboard: null,
  pendingReviews: null,
  runtime: null,
  async loadBadges() {
    // UI-06：这三个接口只对站长开放；岗位账号调用会被拒并在审计里记一条 permission_denied，所以不调
    if (session.role && session.role !== "super") return;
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
