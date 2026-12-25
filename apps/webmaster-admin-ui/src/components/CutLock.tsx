/* 剪辑云端锁定：服务端只开放本机 MCP 剪辑时，以前的云端配置可以看、不能改。
 * 锁定状态来自 webmaster/access 的 cutReadOnly；真正的拦截在服务端，这里只负责说明和禁用按钮 */
import type { ReactNode } from "react";
import { Lock } from "lucide-react";
import { useAuth } from "@/store/auth";

export const LOCK_REASON = "云端 AI 已关闭，暂时不能修改";

/** 锁定时返回禁用原因，没锁定返回空字符串：disabled={!!lock} title={lock || undefined} */
export const useCutLock = () => (useAuth((s) => s.cutReadOnly) ? LOCK_REASON : "");

export function CutLockBanner({ children }: { children?: ReactNode }) {
  if (!useCutLock()) return null;
  return (
    <p className="u6-callout is-locked" role="status">
      <Lock />
      <span>{children || "现在只开放本机 MCP 剪辑，云端 AI 已关闭。这里可以查看以前的配置，暂时不能修改。"}</span>
    </p>
  );
}
