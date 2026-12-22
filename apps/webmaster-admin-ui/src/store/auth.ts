import { create } from "zustand";
import { ApiError, persistAuth, session, TOKEN_KEY } from "@/api/client";
import { api } from "@/api/endpoints";
import type { AuthUser } from "@/api/types";

type Status = "checking" | "login" | "ready" | "scoped";

interface AuthState {
  status: Status;
  user: AuthUser | null;
  role: string;
  message: string;
  /** 用已保存的 token 进入（新旧后台共用 localStorage，切换不用重新登录） */
  bootstrap: () => Promise<void>;
  login: (username: string, password: string, apiBase: string) => Promise<void>;
  logout: (message?: string) => void;
}

export const useAuth = create<AuthState>((set, get) => ({
  status: "checking",
  user: null,
  role: "",
  message: "",

  async bootstrap() {
    if (!session.token) return set({ status: "login", user: null, role: "" });
    set({ status: "checking" });
    try {
      const me = await api.me();
      if (!me.user) throw new ApiError("登录已失效", 401, null);
      // 与旧版 bootstrapAdmin 相同：admin 角色即站长；其余账号查后台岗位
      const role = me.user.role === "admin" ? "super" : (await api.access()).role;
      session.role = role;
      if (role !== "super") {
        // UI-04 只开放给站长。岗位账号仍可用旧版（不清 token，免得把旧版一起登出）
        return set({ status: "scoped", user: me.user, role });
      }
      set({ status: "ready", user: me.user, role, message: "" });
    } catch (e) {
      const err = e as ApiError;
      if (err.status === 401 || err.status === 403) {
        persistAuth("");
        return set({ status: "login", user: null, role: "", message: "登录已过期，请重新登录" });
      }
      set({ status: "login", user: null, role: "", message: err.message || "无法连接服务器" });
    }
  },

  async login(username, password, apiBase) {
    persistAuth(session.token, apiBase);
    let res;
    try {
      res = await api.login(username, password);
    } catch {
      // 旧版同样先试 auth/login，失败后回退到门户账号登录
      res = await api.portalLogin(username, password);
    }
    const token = res.token || res.accessToken || "";
    if (!token) throw new Error("未获取到有效登录凭证");
    persistAuth(token, apiBase);
    await get().bootstrap();
    if (get().status === "scoped") throw new Error("此账号是后台岗位账号，新版暂只开放给站长，请使用旧版后台");
  },

  logout(message = "") {
    persistAuth("");
    session.role = "";
    set({ status: "login", user: null, role: "", message });
  },
}));

/** 旧版退出或换号时 localStorage 会变：跟着同步，避免用失效的 token 继续操作 */
export function watchSharedToken() {
  const onStorage = (e: StorageEvent) => {
    if (e.key !== TOKEN_KEY) return;
    const next = e.newValue || "";
    if (next === session.token) return;
    session.token = next;
    if (!next) useAuth.getState().logout("已在其他页面退出登录");
    else useAuth.getState().bootstrap();
  };
  window.addEventListener("storage", onStorage);
  return () => window.removeEventListener("storage", onStorage);
}
