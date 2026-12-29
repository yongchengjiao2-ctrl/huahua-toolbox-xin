/* 剪辑云端锁定：其他云端 AI 关闭时，以前的云端配置可以看、不能改。声音设计不受它影响，单独开关。
 * 锁定状态来自 webmaster/access 的 cutReadOnly；真正的拦截在服务端，这里只负责说明和禁用按钮 */
import type { ReactNode } from "react";
import { ArrowRight, Lock } from "lucide-react";
import { useApp } from "@/store/app";
import { useAuth } from "@/store/auth";

export const LOCK_REASON = "旧版云端剪辑已关闭，暂时不能修改";

/** 锁定时返回禁用原因，没锁定返回空字符串：disabled={!!lock} title={lock || undefined} */
export const useCutLock = () => (useAuth((s) => s.cutReadOnly) ? LOCK_REASON : "");

export function CutLockBanner({ children }: { children?: ReactNode }) {
  const go = useApp((s) => s.go);
  const role = useAuth((s) => s.role);
  if (!useCutLock()) return null;
  return (
    <p className="u6-callout is-locked" role="status">
      <Lock />
      <span>{children || "旧版云端剪辑已关闭，这里只能查看以前的配置。"} 对话改片和声音设计分别管理。</span>
      {role === "super" && (
        <button type="button" className="adm-linkbtn" onClick={() => go("sound")}>
          去声音设计 <ArrowRight />
        </button>
      )}
    </p>
  );
}
