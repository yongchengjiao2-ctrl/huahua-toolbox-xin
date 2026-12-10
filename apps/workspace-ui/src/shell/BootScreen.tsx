import { useEffect } from "react";
import { Minus, Plus, RotateCcw, Sparkles, X } from "lucide-react";
import { postDesktopShellMessage } from "@/core/desktop";
import { clsx } from "@/core/format";
import { useRoute } from "@/core/router";
import { useSession } from "@/core/session";
import { AuthCard } from "@/features/account/LoginDialog";
import { Button, HuahuaLogo, Spinner } from "@/ui";
import {
  hasCustomWindowChrome,
  startWindowDrag,
  windowClose,
  windowMinimize,
  windowToggleMaximize,
} from "./mac/WindowControls";

const SHOW_SPLASH_REPLAY = true;
import { replaySplash, useSplashStore } from "./SplashIntro";

function AppleWindowTrafficBar({ title }: { title: string }) {
  const inDesktop = hasCustomWindowChrome();

  const handleClose = () => {
    if (inDesktop) {
      windowClose();
      return;
    }
    try {
      window.close();
    } catch {
      /* ignore */
    }
  };

  const handleMinimize = () => {
    if (inDesktop) {
      windowMinimize();
    }
  };

  const handleMaximize = () => {
    if (inDesktop) {
      windowToggleMaximize();
      return;
    }
    try {
      if (!document.fullscreenElement) {
        void document.documentElement.requestFullscreen?.();
      } else {
        void document.exitFullscreen?.();
      }
    } catch {
      /* ignore */
    }
  };

  return (
    <header
      className="hh-apple-win-bar"
      onMouseDown={startWindowDrag}
      role="banner"
      aria-label="窗口控制栏"
    >
      <div className="hh-wc hh-apple-win-bar__lights" role="group" aria-label="窗口按钮">
        <button
          type="button"
          className="hh-wc__btn hh-wc__btn--close"
          onClick={handleClose}
          title="关闭窗口"
          aria-label="关闭窗口"
        >
          <X strokeWidth={3} />
        </button>
        <button
          type="button"
          className="hh-wc__btn hh-wc__btn--min"
          onClick={handleMinimize}
          title="最小化窗口"
          aria-label="最小化窗口"
        >
          <Minus strokeWidth={3} />
        </button>
        <button
          type="button"
          className="hh-wc__btn hh-wc__btn--max"
          onClick={handleMaximize}
          title="全屏 / 缩放窗口"
          aria-label="全屏或还原窗口"
        >
          <Plus strokeWidth={3} />
        </button>
      </div>
      <div className="hh-apple-win-bar__title">{title}</div>
      <div className="hh-apple-win-bar__spacer" aria-hidden="true" />
    </header>
  );
}

/** 启动 / 登录门禁 / 异常时的苹果圆角窗口界面（配备红黄绿关闭/最小化/缩放按键与统一圆角矩形头像） */
export function BootScreen() {
  const phase = useSession((s) => s.phase);
  const err = useSession((s) => s.bootError);
  const bootstrap = useSession((s) => s.bootstrap);
  const form = useRoute((s) => s.form);
  const splashActive = useSplashStore((s) => s.active);

  useEffect(() => {
    if (hasCustomWindowChrome()) {
      postDesktopShellMessage({ type: "window_use_custom_chrome" });
    }
  }, []);

  if (form === "main" && splashActive && phase !== "error") {
    return (
      <div
        className="hh-boot hh-boot--stardust-bg"
        style={{ background: "#140916" }}
        aria-hidden="true"
      />
    );
  }

  if (phase === "needs-login") {
    return (
      <div
        className="hh-boot hh-boot--login hh-boot--warm-studio hh-boot--apple-frame"
        data-appearance="light"
        data-accent="warm"
      >
        <div className="hh-apple-win-shell">
          <AppleWindowTrafficBar title="花花工具箱 · 登录与授权" />
          <div className="hh-apple-win-body" onMouseDown={startWindowDrag}>
            <div className="hh-boot-login-shell hh-no-drag">
              <div className="hh-boot-stardust-head">
                <div className="hh-boot-squircle-logo">
                  <HuahuaLogo size={60} />
                </div>
                <div className="hh-boot-login-title">花花工具箱</div>
                <div className="hh-boot-login-sub">短剧与 AI 漫剧创作工作台</div>
              </div>
              <div className="hh-boot-login-card">
                <AuthCard />
              </div>
              {SHOW_SPLASH_REPLAY && form === "main" && (
                <div className="hh-boot-replay-row">
                  <button type="button" className="hh-boot-replay-btn" onClick={() => replaySplash()}>
                    <Sparkles size={13} />
                    <span>欣赏花花星点开屏动画</span>
                  </button>
                </div>
              )}
            </div>
          </div>
        </div>
      </div>
    );
  }

  return (
    <div
      className={clsx("hh-boot", "hh-boot--warm-studio", "hh-boot--apple-frame")}
      data-appearance="light"
      data-accent="warm"
    >
      <div className="hh-apple-win-shell">
        {/* 独立窗口（聊天/画布等）已有系统标题栏，不再重复画一条假的红黄绿标题栏 */}
        {form === "main" && <AppleWindowTrafficBar title="花花工具箱" />}
        <div className="hh-apple-win-body" onMouseDown={startWindowDrag}>
          <div className="hh-boot__card hh-boot__card--warm hh-no-drag">
            <div className="hh-boot__cat-wrap">
              <div className="hh-boot__ring" aria-hidden="true" />
              <HuahuaLogo size={68} />
            </div>
            <div className="hh-boot__brand-stack">
              <span className="hh-boot__title">花花工具箱</span>
              <span className="hh-boot__mono-sub">HUAHUA STUDIO</span>
            </div>
            {phase === "booting" && (
              <div className="hh-boot__loading">
                <div className="hh-row hh-muted">
                  <Spinner /> 正在启动…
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
                  <div
                    className="hh-small hh-subtle hh-selectable"
                    style={{ marginTop: 6, fontFamily: "var(--font-mono)" }}
                  >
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
      </div>
    </div>
  );
}
