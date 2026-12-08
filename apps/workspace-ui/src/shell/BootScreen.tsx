import { RotateCcw, Sparkles } from "lucide-react";
import { clsx } from "@/core/format";
import { useRoute } from "@/core/router";
import { useSession } from "@/core/session";
import { AuthCard } from "@/features/account/LoginDialog";
import { Button, HuahuaCat, Spinner } from "@/ui";
import { replaySplash, useSplashStore } from "./SplashIntro";

/** 启动 / 登录门禁 / 异常时的暖白工作室欢迎界面（配备摇尾巴金渐层花花动图，零暗黑闪屏） */
export function BootScreen() {
  const phase = useSession((s) => s.phase);
  const err = useSession((s) => s.bootError);
  const bootstrap = useSession((s) => s.bootstrap);
  const form = useRoute((s) => s.form);
  const splashActive = useSplashStore((s) => s.active);

  if (form === "main" && splashActive && phase !== "error") {
    return <div className="hh-boot hh-boot--warm-studio" aria-hidden="true" />;
  }

  if (phase === "needs-login") {
    return (
      <div className="hh-boot hh-boot--login hh-boot--warm-studio" data-appearance="light" data-accent="warm">
        <div className="hh-boot-login-shell">
          <div className="hh-boot-stardust-head">
            <div className="hh-boot-warm-emblem">
              <HuahuaCat size={88} />
            </div>
            <div className="hh-boot-login-title">花花工具箱</div>
            <div className="hh-boot-login-sub">HUAHUA STUDIO · 短剧与 AI 漫剧创作工作台</div>
          </div>
          <div className="hh-boot-login-card">
            <AuthCard />
          </div>
          {form === "main" && (
            <div className="hh-boot-replay-row">
              <button type="button" className="hh-boot-replay-btn" onClick={() => replaySplash()}>
                <Sparkles size={13} />
                <span>欣赏花花星点开屏动画</span>
              </button>
            </div>
          )}
        </div>
      </div>
    );
  }

  return (
    <div
      className={clsx("hh-boot", "hh-boot--warm-studio")}
      data-appearance="light"
      data-accent="warm"
    >
      <div className="hh-boot__card hh-boot__card--warm">
        <div className="hh-boot__cat-wrap">
          <div className="hh-boot__ring" aria-hidden="true" />
          <div className="hh-boot-warm-emblem hh-boot-warm-emblem--lg">
            <HuahuaCat size={118} />
          </div>
        </div>
        <div className="hh-boot__brand-stack">
          <span className="hh-boot__title">花花工具箱</span>
          <span className="hh-boot__mono-sub">HUAHUA STUDIO</span>
        </div>
        {phase === "booting" && (
          <div className="hh-boot__loading">
            <div className="hh-row hh-muted">
              <Spinner /> 正在准备暖白创作工作室…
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
