import { create } from "zustand";
import { ApiError, persistAuth, request, session, TOKEN_KEY } from "@/api/client";
import { api } from "@/api/endpoints";
import type { AuthUser } from "@/api/types";
import { isKnownRole } from "@/access";

type Status = "checking" | "login" | "ready" | "scoped";

interface AuthState {
  status: Status;
  user: AuthUser | null;
  role: string;
  message: string;
  /** 剪辑云端已锁定，云端配置只能看不能改 */
  cutReadOnly: boolean;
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
  cutReadOnly: false,

  async bootstrap() {
    if (!session.token) return set({ status: "login", user: null, role: "" });
    set({ status: "checking" });
    try {
      const me = await api.me();
      if (!me.user) throw new ApiError("登录已失效", 401, null);
      // 与旧版 bootstrapAdmin 相同：admin 角色即站长；其余账号查后台岗位
      const isAdmin = me.user.role === "admin";
      const access = await api.access().catch((e) => {
        if (isAdmin) return null; // 站长不依赖岗位接口，读不到时照常进入
        throw e;
      });
      const role = isAdmin ? "super" : access!.role;
      // UI-06：岗位账号（客服、财务、内容、发布、AI）按旧版 duties 开放；没有岗位的账号与旧版一样退出
      if (!isKnownRole(role)) {
        persistAuth("");
        session.role = "";
        return set({ status: "login", user: null, role: "", message: "此账号未分配后台岗位" });
      }
      session.role = role;
      set({ status: "ready", user: me.user, role, message: "", cutReadOnly: !!access?.cutReadOnly });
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
    if (get().status !== "ready") throw new Error(get().message || "登录失败，请确认账号与密码");
  },

  logout(message = "") {
    // HC-18：退出时顺带清掉画布运维的 HttpOnly Cookie；失败不影响退出
    if (session.role === "super") request("/api/v1/portal/admin/yingce/canvas-ops/session", { method: "DELETE" }).catch(() => undefined);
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
