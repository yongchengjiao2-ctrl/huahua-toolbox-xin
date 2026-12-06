import { RotateCcw, Cloud } from "lucide-react";
import { clsx } from "@/core/format";
import { useSession } from "@/core/session";
import { useUi } from "@/core/ui-store";
import { Button, HuahuaCat, HuahuaLogo, Spinner } from "@/ui";

function greeting() {
  const h = new Date().getHours();
  if (h < 6) return "夜深了，注意休息";
  if (h < 11) return "早上好，今天也要元气满满";
  if (h < 14) return "中午好，记得吃饭";
  if (h < 18) return "下午好，慢慢来，事情会一件件做完";
  return "晚上好，辛苦啦";
}

/** 启动 / 登录前 / 内核异常时的全屏界面（与暗暖焦预热层无缝衔接，零闪烁） */
export function BootScreen() {
  const phase = useSession((s) => s.phase);
  const err = useSession((s) => s.bootError);
  const bootstrap = useSession((s) => s.bootstrap);
  const openLogin = useUi((s) => s.openLogin);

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
              <Spinner /> 正在唤醒本机内核…
            </div>
            <div className="hh-boot__shimmer" aria-hidden="true">
              <span className="hh-boot__shimmer-bar" />
            </div>
          </div>
        )}
        {phase === "needs-login" && (
          <>
            <div className="hh-boot__desc">{greeting()}。登录或免费注册个人账号后即可进入工作空间。</div>
            <Button variant="primary" size="lg" icon={<Cloud />} onClick={() => openLogin()}>
              登录 / 免费注册
            </Button>
          </>
        )}
        {phase === "error" && (
          <>
            <div className="hh-boot__desc">
              暂时连不上内核服务
              <div className="hh-small hh-subtle hh-selectable" style={{ marginTop: 6, fontFamily: "var(--font-mono)" }}>
                {err}
              </div>
            </div>
            <div className="hh-row">
              <Button variant="primary" icon={<RotateCcw />} onClick={() => bootstrap()}>
                重试
              </Button>
              <Button icon={<Cloud />} onClick={() => openLogin()}>
                切换连接模式
              </Button>
            </div>
          </>
        )}
      </div>
    </div>
  );
}
