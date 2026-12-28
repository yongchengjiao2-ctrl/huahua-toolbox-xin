/* 收费上线检查：7 项条件，每项显示当前值（来自接口）、为什么必须满足、去处理的链接。
 * 逻辑在 lib/launch.ts；读不到的项显示「无法判断」，不写死为通过。
 */
import { useEffect } from "react";
import { AlertTriangle, ArrowRight, CheckCircle2, CircleHelp, RefreshCw, XCircle } from "lucide-react";
import { Button, Card, Chip, IconButton, Progress, type Tone } from "@hh/ui";
import { PageHeader } from "@/components/PageHeader";
import type { CheckState, LaunchResult } from "@/lib/launch";
import { fmtTime } from "@/lib/format";
import { useApp } from "@/store/app";

export const CHECK_STATE: Record<CheckState, { label: string; tone: Tone; icon: typeof CheckCircle2 }> = {
  pass: { label: "已满足", tone: "success", icon: CheckCircle2 },
  warn: { label: "待处理", tone: "warning", icon: AlertTriangle },
  fail: { label: "未满足", tone: "danger", icon: XCircle },
  unknown: { label: "无法判断", tone: "info", icon: CircleHelp },
};

export function LaunchPage() {
  const { launch, launchLoading, loadLaunch, go } = useApp();
  useEffect(() => {
    loadLaunch(true);
  }, [loadLaunch]);
  return (
    <div className="adm-page">
      <PageHeader
        title="收费上线检查"
        subtitle={launch ? `${launch.ready}/7 项就绪 · 检查于 ${fmtTime(launch.at)} · 全部从接口读取` : "正在逐项读取…"}
        actions={<IconButton label="重新检查" icon={<RefreshCw />} variant="secondary" disabled={launchLoading} onClick={() => loadLaunch(true)} />}
      />
      <Card padding="md">
        <div className="adm-launch__top">
          <b>{launch ? (launch.ready === 7 ? "7 项全部就绪，可以开始收费" : `还差 ${7 - launch.ready} 项`) : "正在检查"}</b>
          <Progress value={launch ? (launch.ready / 7) * 100 : undefined} tone={launch?.ready === 7 ? "success" : "accent"} />
          <small>真实扣费要由你确认后再切到「正式运营」；微信、支付宝的商户号和密钥由你在收款渠道里填写。</small>
        </div>
      </Card>
      <div className="adm-launch">
        {(launch ? [...launch.checks, launch.sound] : []).map((c, i) => {
          const s = CHECK_STATE[c.state];
          return (
            <Card key={c.key} className={"adm-launch__item is-" + c.state}>
              <span className={`adm-launch__icon hh-tone--${s.tone}`}>
                <s.icon />
              </span>
              <div className="adm-launch__text">
                <div className="adm-launch__title">
                  <b>
                    {c.key === "sound" ? "单独开放：" : `${i + 1}. `}
                    {c.title}
                  </b>
                  <Chip size="sm" tone={s.tone}>
                    {s.label}
                  </Chip>
                </div>
                <p className="adm-launch__value">{c.value}</p>
                <p className="adm-launch__why">为什么：{c.why}</p>
              </div>
              <Button size="sm" variant={c.state === "pass" ? "ghost" : "secondary"} iconRight={<ArrowRight />} onClick={() => go(c.action.page)}>
                {c.action.label}
              </Button>
            </Card>
          );
        })}
        {!launch && <div className="adm-loading">正在读取收款渠道、套餐、功能单价、方案发布、运行模式、剪辑结算和注册防护…</div>}
      </div>
    </div>
  );
}

/** 总览右上的收费上线检查卡（与本页同一份数据） */
export function LaunchSummary({ launch, compact }: { launch: LaunchResult | null; compact?: boolean }) {
  const go = useApp((s) => s.go);
  if (!launch) return <div className="adm-loading">正在逐项检查…</div>;
  return (
    <>
      <Progress size="sm" value={(launch.ready / 7) * 100} tone={launch.ready === 7 ? "success" : "accent"} />
      <ul className="adm-checks">
        {launch.checks.map((c) => {
          const s = CHECK_STATE[c.state];
          return (
            <li key={c.key} className={"is-" + c.state}>
              <s.icon className={`adm-checks__icon hh-text--${s.tone === "accent" ? "accent" : s.tone}`} aria-hidden />
              <span title={c.value}>
                {c.title}
                {!compact && <small className="adm-checks__val"> · {c.value}</small>}
              </span>
              {c.state !== "pass" && (
                <button type="button" className="adm-linkbtn" onClick={() => go(c.action.page)}>
                  去处理 <ArrowRight />
                </button>
              )}
            </li>
          );
        })}
      </ul>
    </>
  );
}
