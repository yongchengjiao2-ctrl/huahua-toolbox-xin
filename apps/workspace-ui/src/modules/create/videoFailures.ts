/** 本机核心返回的失败代码（services/core-engine 的 video_login.go）对应的处理按钮。 */
export type LoginState = "none" | "guest" | "saved" | "expired" | "valid";
export type FailAction = "login" | "proxy" | "retry";

const ACTIONS: Record<string, FailAction[]> = {
  login_required: ["login", "retry"],
  login_expired: ["login", "retry"],
  login_apply: ["retry", "login"],
  drama_access: ["login", "proxy", "retry"],
  drama_media: ["retry", "proxy", "login"],
  region: ["proxy", "retry"],
  locked: ["retry"],
  unavailable: [],
  timeout: ["retry", "proxy"],
};

export const failActions = (code?: string): FailAction[] => ACTIONS[code || ""] ?? ["retry"];

/** 登录成功后应当自动重试的失败 */
export const isLoginFail = (code?: string) => code === "login_required" || code === "login_expired" || code === "login_apply" || code === "drama_access" || code === "drama_media";

/** 不先处理就会让后面每一集都同样失败 */
export const stopsQueue = (code?: string) => code === "login_required" || code === "login_expired" || code === "region";
