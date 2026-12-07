import { RotateCcw } from "lucide-react";
import { clsx } from "@/core/format";
import { useSession } from "@/core/session";
import { AuthCard } from "@/features/account/LoginDialog";
import { Button, HuahuaCat, HuahuaLogo, Spinner } from "@/ui";

/** 启动 / 登录门禁 / 异常时的全屏界面（登录态直接居中渲染紧凑卡片，无多余遮罩壳） */
export function BootScreen() {
  const phase = useSession((s) => s.phase);
  const err = useSession((s) => s.bootError);
  const bootstrap = useSession((s) => s.bootstrap);

  if (phase === "needs-login") {
    return (
      <div className="hh-boot hh-boot--login">
        <div className="hh-boot-login-shell">
          <div className="hh-boot-login-brand">
            <HuahuaLogo size={36} />
            <div>
              <div className="hh-boot-login-title">花花工具箱</div>
              <div className="hh-boot-login-sub">短剧与 AI 漫剧创作工作台</div>
            </div>
          </div>
          <div className="hh-boot-login-card">
            <AuthCard />
          </div>
        </div>
      </div>
    );
  }

  return (
    <div className={clsx("hh-boot", phase === "booting" && "hh-boot--warm-prewarm")}>
      <div className="hh-boot__card">
        <div className="hh-boot__cat-wrap">
          <div className="hh-boot__ring" aria-hidden="true" />
          <HuahuaCat
            className="hh-boot__cat"
            mood={phase === "error" ? "curious" : "happy"}
          />
        </div>
        <div className="hh-row" style={{ gap: 10 }}>
          <HuahuaLogo size={32} />
          <span className="hh-boot__title">花花工具箱</span>
        </div>
        {phase === "booting" && (
          <div className="hh-boot__loading">
            <div className="hh-row hh-muted">
              <Spinner /> 正在连接服务…
            </div>
            <div className="hh-boot__shimmer" aria-hidden="true">
              <span className="hh-boot__shimmer-bar" />
            </div>
          </div>
        )}
        {phase === "error" && (
          <>
            <div className="hh-boot__desc">
              暂时连不上服务内核
              <div className="hh-small hh-subtle hh-selectable" style={{ marginTop: 6, fontFamily: "var(--font-mono)" }}>
                {err}
              </div>
            </div>
            <div className="hh-row">
              <Button variant="primary" icon={<RotateCcw />} onClick={() => bootstrap()}>
                重新连接
              </Button>
            </div>
          </>
        )}
      </div>
    </div>
  );
}
