import { RotateCcw, Sparkles } from "lucide-react";
import { clsx } from "@/core/format";
import { useRoute } from "@/core/router";
import { useSession } from "@/core/session";
import { AuthCard } from "@/features/account/LoginDialog";
import { Button, Spinner } from "@/ui";
import { replaySplash, useSplashStore } from "./SplashIntro";

/** 启动 / 登录门禁 / 异常时的全屏星空界面（与花花星点开屏同源夜色视觉） */
export function BootScreen() {
  const phase = useSession((s) => s.phase);
  const err = useSession((s) => s.bootError);
  const bootstrap = useSession((s) => s.bootstrap);
  const form = useRoute((s) => s.form);
  const splashActive = useSplashStore((s) => s.active);

  // 当主窗口星点开屏正在承载交互登录或过场动画时，底层仅渲染无闪烁暗夜底色，避免双份表单冲突
  if (form === "main" && splashActive && phase !== "error") {
    return <div className="hh-boot hh-boot--stardust-bg" aria-hidden="true" />;
  }

  if (phase === "needs-login") {
    return (
      <div className="hh-boot hh-boot--login hh-boot--stardust-bg" data-appearance="dark" data-accent="warm">
        <div className="hh-boot-login-shell">
          <div className="hh-boot-stardust-head">
            <div className="hh-boot-stardust-emblem">
              <img src="/splash/assets/dots2.jpg" alt="花花" draggable={false} />
            </div>
            <div className="hh-boot-login-title">花花工具箱</div>
            <div className="hh-boot-login-sub">HUAHUA TOOLBOX · 短剧与 AI 漫剧创作工作台</div>
          </div>
          <div className="hh-boot-login-card hh-boot-login-card--glass">
            <AuthCard />
          </div>
          {form === "main" && (
            <div className="hh-boot-replay-row">
              <button type="button" className="hh-boot-replay-btn" onClick={() => replaySplash()}>
                <Sparkles size={13} />
                <span>观看花花星点开屏动画</span>
              </button>
            </div>
          )}
        </div>
      </div>
    );
  }

  return (
    <div
      className={clsx("hh-boot", "hh-boot--stardust-bg", phase === "booting" && "hh-boot--warm-prewarm")}
      data-appearance="dark"
      data-accent="warm"
    >
      <div className="hh-boot__card">
        <div className="hh-boot__cat-wrap">
          <div className="hh-boot__ring" aria-hidden="true" />
          <div className="hh-boot-stardust-emblem hh-boot-stardust-emblem--lg">
            <img src="/splash/assets/dots2.jpg" alt="花花" draggable={false} />
          </div>
        </div>
        <div className="hh-boot__brand-stack">
          <span className="hh-boot__title">花花工具箱</span>
          <span className="hh-boot__mono-sub">HUAHUA TOOLBOX</span>
        </div>
        {phase === "booting" && (
          <div className="hh-boot__loading">
            <div className="hh-row hh-muted">
              <Spinner /> 正在唤醒工作台服务…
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
