import { useCallback, useEffect, useRef, useState } from "react";
import { clsx } from "@/core/format";
import { useRoute } from "@/core/router";

export type SplashPhase = "booting" | "needs-login" | "ready" | "error";

const SPLASH_SESSION_KEY = "hh_splash_played_v6";
const TOTAL_DURATION_MS = 1500;
const FADE_LEAD_MS = 1180;
const SKIP_FADE_MS = 160;

let playedInRuntime = false;

const SPACE_DOTS = [
  { name: "核心工作台", color: "#F4B04A", delay: "480ms" },
  { name: "剪辑与成片", color: "#FF5E8A", delay: "580ms" },
  { name: "831 与剧本", color: "#4F95FF", delay: "680ms" },
  { name: "AI 创作音频", color: "#A78BFA", delay: "780ms" },
];

function shouldPlaySplash(form: string): boolean {
  if (typeof window === "undefined") return false;
  if (form !== "main") return false;
  if (playedInRuntime) return false;
  try {
    if (window.sessionStorage.getItem(SPLASH_SESSION_KEY) === "1") return false;
  } catch {
    /* ignore storage errors */
  }
  try {
    if (window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches) {
      return false;
    }
  } catch {
    /* ignore matchMedia errors */
  }
  return true;
}

function markSplashPlayed() {
  playedInRuntime = true;
  try {
    window.sessionStorage.setItem(SPLASH_SESSION_KEY, "1");
  } catch {
    /* ignore */
  }
}

/**
 * 金渐层小猫「花花」1.5 秒 60fps GPU 合成开机动画：
 * - 仅在主工作台首次冷启动时叠放于 z-index: 9999，与微内核/工作台渲染完全并行；
 * - 独立窗口 (?detached=1) 与独立聊天 (?standaloneChat=1) 严禁播放；
 * - 支持点击 / Esc / Space / 「跳过动画」即刻跳过；
 * - 遇到 needs-login / error 立即让位卸载，绝不卡死。
 */
export function SplashIntro({ phase }: { phase: SplashPhase }) {
  const form = useRoute((s) => s.form);
  const [visible, setVisible] = useState<boolean>(() => {
    const ok = shouldPlaySplash(form);
    if (ok) markSplashPlayed();
    return ok;
  });
  const [leaving, setLeaving] = useState(false);
  const leavingRef = useRef(false);

  const dismissNow = useCallback((immediate = false) => {
    if (immediate) {
      setVisible(false);
      return;
    }
    if (leavingRef.current) return;
    leavingRef.current = true;
    setLeaving(true);
    window.setTimeout(() => setVisible(false), SKIP_FADE_MS);
  }, []);

  // 遇到登录拦截或启动错误时立即让位，绝不遮挡操作
  useEffect(() => {
    if (!visible) return;
    if (phase === "needs-login" || phase === "error") {
      dismissNow(true);
    }
  }, [phase, visible, dismissNow]);

  // 1.5s 完整时间线自动柔滑淡出
  useEffect(() => {
    if (!visible) return;
    const fadeTimer = window.setTimeout(() => {
      leavingRef.current = true;
      setLeaving(true);
    }, FADE_LEAD_MS);
    const doneTimer = window.setTimeout(() => {
      setVisible(false);
    }, TOTAL_DURATION_MS);
    return () => {
      window.clearTimeout(fadeTimer);
      window.clearTimeout(doneTimer);
    };
  }, [visible]);

  // Esc / Space 随时跳过
  useEffect(() => {
    if (!visible) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" || e.key === " " || e.code === "Space") {
        e.preventDefault();
        dismissNow(false);
      }
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, [visible, dismissNow]);

  if (!visible || form !== "main") return null;

  return (
    <div
      className={clsx("hh-splash", leaving && "hh-splash--leaving")}
      role="presentation"
      onClick={() => dismissNow(false)}
    >
      <div className="hh-splash__glow hh-splash__glow--gold" aria-hidden="true" />
      <div className="hh-splash__glow hh-splash__glow--coral" aria-hidden="true" />

      <div className="hh-splash__stage">
        <div className="hh-splash__emblem">
          <div className="hh-splash__ring hh-splash__ring--outer" aria-hidden="true" />
          <div className="hh-splash__ring hh-splash__ring--inner" aria-hidden="true" />
          <img
            src="/brand/huahua-wave-512.png"
            alt="金渐层小猫花花"
            className="hh-splash__cat"
            draggable={false}
          />
        </div>

        <div className="hh-splash__brand">
          <img
            src="/brand/huahua-logo-256.png"
            alt="花花工具箱"
            className="hh-splash__logo"
            draggable={false}
          />
          <div className="hh-splash__titles">
            <div className="hh-splash__name">花花工具箱</div>
            <div className="hh-splash__tagline">金渐层花花 · 创作工作台</div>
          </div>
        </div>

        <div className="hh-splash__dots" aria-hidden="true">
          {SPACE_DOTS.map((d) => (
            <span
              key={d.name}
              className="hh-splash__dot"
              style={{
                background: d.color,
                boxShadow: `0 0 12px ${d.color}`,
                animationDelay: d.delay,
              }}
            />
          ))}
        </div>
      </div>

      <button
        type="button"
        className="hh-splash__skip"
        onClick={(e) => {
          e.stopPropagation();
          dismissNow(false);
        }}
      >
        跳过动画
      </button>
    </div>
  );
}
