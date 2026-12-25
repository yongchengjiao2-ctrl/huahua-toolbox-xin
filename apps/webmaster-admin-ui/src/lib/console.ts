/* 剪辑接口管理页（/api/v1/cut/admin-ui/）是服务端直接返回的独立网页。
 * 打开前先探测一次：被拒绝或出错时返回的是一段 JSON，不能让浏览器直接显示给站长看 */
import { session } from "@/api/client";

const CONSOLE = "/api/v1/cut/admin-ui/";

/** 能打开返回空字符串，否则返回原因 */
export async function consoleReady(): Promise<string> {
  try {
    const res = await fetch(CONSOLE + "?embed=1", { cache: "no-store", signal: AbortSignal.timeout(15_000) });
    await res.body?.cancel();
    if (res.ok && (res.headers.get("Content-Type") || "").startsWith("text/html")) return "";
    if (res.status === 403 || res.status === 404) return "服务器没有开放渠道管理页，可能还没更新到和后台相同的版本。更新服务器后再重新载入。";
    return `服务器暂时没有正常响应（${res.status}），请稍后重新载入。`;
  } catch {
    return "连不上服务器，请检查网络后重新载入。";
  }
}

/** 在当前标签页打开；打不开时抛出原因，由调用处提示 */
export async function openConsole(suffix = "", billUser = "") {
  const reason = await consoleReady();
  if (reason) throw new Error(reason);
  sessionStorage.setItem("cut.admin.token", session.token);
  if (billUser) sessionStorage.setItem("cut.bill.user", billUser);
  else sessionStorage.removeItem("cut.bill.user");
  location.assign(CONSOLE + suffix);
}
