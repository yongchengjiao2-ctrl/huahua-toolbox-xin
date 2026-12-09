import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import {
  Check,
  CheckCircle2,
  Copy,
  CreditCard,
  ExternalLink,
  KeyRound,
  ShieldAlert,
  ShieldCheck,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import { effectiveUserId, resolveClientMachineId } from "@/core/conn";
import { copyText, fmtDateTime } from "@/core/format";
import { navigate } from "@/core/router";
import { useSession } from "@/core/session";
import { useUi, type LicenseAlert } from "@/core/ui-store";
import { Alert, Badge, Button, Card, Dialog, Input, KeyValue, Progress, toast } from "@/ui";
import type { LicenseStatus } from "./commerce";
import s from "./account.module.css";

const PLAN_TYPE_LABELS: Record<string, string> = {
  perpetual: "永久授权",
  days_30: "30 天授权",
  days_365: "365 天授权",
  uses_pack: "次数包授权",
};

export interface LicenseCardProps {
  /** 是否渲染在独立对话框内（控制外层卡片样式与顶部按钮动作） */
  inModal?: boolean;
  /** 拦截提示（402/403 触发授权弹窗时展示） */
  alert?: LicenseAlert | null;
  /** 激活成功后的回调 */
  onActivated?: () => void;
  /** 关闭对话框回调（inModal 为 true 时跳转充值前关闭） */
  onCloseModal?: () => void;
}

export function LicenseCard({ inModal = false, alert, onActivated, onCloseModal }: LicenseCardProps) {
  const st = useSession((state) => state.license) as LicenseStatus | null;
  const [code, setCode] = useState("");
  const [activating, setActivating] = useState(false);
  const [copied, setCopied] = useState(false);

  const quota = alert?.quotaData;
  const mid = (st && st.machineId) || (quota && quota.machineId) || resolveClientMachineId();
  const fp = st?.fingerprintHash ? `${st.fingerprintHash.slice(0, 20)}…` : "SHA-256 硬件盐值指纹";
  const tot = Number(st?.freeTotal ?? quota?.freeTotal ?? 10);
  const used = Number(st?.freeUsed ?? quota?.freeUsed ?? 0);
  const rem = Number(st?.freeRemaining ?? quota?.freeRemaining ?? Math.max(0, tot - used));
  const pct = tot > 0 ? Math.min(100, Math.round((used / tot) * 100)) : 100;
  const lic = st?.license || null;
  const srvMode = st?.accountServer?.mode || "builtin";

  const isFrozen = st?.status === "frozen";
  const isFirstMonthFree = st?.accessType === "first_month_free" || Boolean(st?.accessLabel && st.accessLabel.includes("首月"));
  const isActivated = Boolean(st?.activated);
  const isMemberUnlimited = Boolean(st?.accessLabel && st.accessLabel.startsWith("会员畅享")) || isFirstMonthFree;

  const statusTone = isFrozen
    ? "danger"
    : isActivated || isMemberUnlimited
      ? "success"
      : rem > 3
        ? "success"
        : rem > 0
          ? "warning"
          : "danger";

  const statusLabel = isFrozen
    ? "设备已冻结"
    : isFirstMonthFree
      ? "🎁 首月全功能免费 · 无积分制"
      : st?.accessLabel || (isActivated ? "已激活 · 一机一码" : `免费试用剩余 ${rem}/${tot} 次`);

  const progressTone = isActivated || isMemberUnlimited ? "success" : rem <= 0 ? "danger" : rem <= 3 ? "warning" : undefined;

  const handleCopyMid = async () => {
    const ok = await copyText(mid);
    if (ok) {
      setCopied(true);
      toast.success(`已复制本机硬件机器码：${mid}`);
      window.setTimeout(() => setCopied(false), 1800);
    } else {
      toast.info(`本机硬件机器码：${mid}`);
    }
  };

  const handleActivate = async (e?: FormEvent) => {
    e?.preventDefault();
    const rawCode = code.trim();
    if (!rawCode) {
      toast.warning("请输入 HHCODE- 开头的一机一码激活码");
      return;
    }
    setActivating(true);
    try {
      const res = await api<{ recovered?: boolean }>("/api/v1/license/activate", {
        method: "POST",
        skipLicensePrompt: true,
        body: {
          code: rawCode,
          machineId: resolveClientMachineId(),
          userId: effectiveUserId(),
        },
      });
      setCode("");
      toast.success(res.recovered ? "同机一机一码授权状态已恢复" : "一机一码硬件绑定激活成功");
      await Promise.all([
        useSession.getState().refreshLicense({ silent: true }),
        useSession.getState().refreshMembership().catch(() => null),
      ]);
      onActivated?.();
    } catch (err) {
      toast.error(errMsg(err), { title: "激活核验未通过" });
    } finally {
      setActivating(false);
    }
  };

  const content = (
    <div className={s.stack}>
      {alert?.alertMessage && (
        <Alert
          tone="danger"
          icon={<ShieldAlert />}
          title={
            <span className="hh-row-wrap hh-gap-1">
              <span>设备授权与免费额度提示</span>
              {alert.alertCode && <code>{alert.alertCode}</code>}
            </span>
          }
        >
          {alert.alertMessage}
        </Alert>
      )}

      {/* 标题与状态徽标 */}
      <div className={s.licHead}>
        <div>
          <div className={s.licTitle}>
            <ShieldCheck />
            <span>一机一码硬件绑定与免费权益</span>
          </div>
          <div className="hh-small hh-muted" style={{ marginTop: 3 }}>
            {isFirstMonthFree
              ? <>当前处于<strong>首月全功能免费开放期</strong>（无积分制、不限次数畅享全部已上线功能） · 接入模式 <code>{srvMode}</code></>
              : <>遵循一机一码规则，换号或清理缓存不重置本机免费次数 · 接入模式 <code>{srvMode}</code></>}
          </div>
        </div>
        <Badge tone={statusTone} dot size="lg">
          {statusLabel}
        </Badge>
      </div>

      {/* 本机硬件机器码展示 */}
      <div className={s.machineBox}>
        <div style={{ minWidth: 0 }}>
          <div className="hh-xs hh-subtle">本机唯一硬件机器码（注册表 MachineGuid + 磁盘卷 + 主板/CPU 指纹）</div>
          <div className={s.machineCode}>{mid}</div>
          <div className="hh-xs hh-subtle" style={{ marginTop: 2 }}>
            硬件指纹摘要：<code>{fp}</code>
          </div>
        </div>
        <div className="hh-row-wrap">
          <Button size="sm" variant="soft" icon={copied ? <Check /> : <Copy />} onClick={handleCopyMid}>
            {copied ? "已复制" : "复制机器码"}
          </Button>
          {inModal ? (
            <Button
              size="sm"
              icon={<CreditCard />}
              onClick={() => {
                onCloseModal?.();
                useUi.getState().closeLicense();
                navigate("membership-center");
              }}
            >
              查看首月免费权益
            </Button>
          ) : (
            <Button size="sm" icon={<ExternalLink />} onClick={() => useUi.getState().openLicense()}>
              独立授权窗口
            </Button>
          )}
        </div>
      </div>

      {/* 首月全功能免费开放提示 或 每机免费使用次数进度 */}
      {isFirstMonthFree ? (
        <Alert tone="success" icon={<CheckCircle2 />} title="🎁 首月全功能免费开放中（当前无积分制）">
          当前已上线的所有短剧与漫剧制作功能均<strong>免费不限次开放使用</strong>，无积分门槛、无次数扣减；积分系统将在后续版本另行规划上线。
        </Alert>
      ) : (
        <div className={s.stackSm} style={{ gap: 6 }}>
          <div className="hh-between hh-small" style={{ flexWrap: "wrap" }}>
            <span className="hh-muted">
              <strong style={{ color: "var(--text)" }}>每机免费使用次数</strong>（同机切换账号共享额度）
            </span>
            <span className="hh-num">
              已用 <strong>{used}</strong> / <strong>{tot}</strong> 次 · 剩余{" "}
              <strong className={rem > 0 ? "hh-accent" : "hh-danger"}>{rem}</strong> 次
            </span>
          </div>
          <Progress value={pct} tone={progressTone} />
        </div>
      )}

      {/* 已绑定授权详情 */}
      {lic && (
        <div className={s.boundBox}>
          <div className={s.boundTitle}>
            <CheckCircle2 />
            <span>当前设备已绑定授权码</span>
            <code>{lic.code}</code>
          </div>
          <KeyValue
            items={[
              [
                "授权类型",
                <span>
                  {PLAN_TYPE_LABELS[lic.planType] || lic.planType} <code>{lic.planType}</code>
                </span>,
              ],
              ...(lic.planType === "uses_pack"
                ? [
                    [
                      "剩余授权次数",
                      <strong className="hh-num" key="uses">
                        {lic.remainingUses ?? 0} / {lic.grantUses ?? 0}
                      </strong>,
                    ] as [string, ReactNode],
                  ]
                : []),
              ["到期时间", lic.expiresAt ? fmtDateTime(lic.expiresAt) : "永久有效"],
              ["累计换机解绑", `${lic.unbindCount || 0} / ${lic.maxUnbinds || 3} 次`],
            ]}
          />
        </div>
      )}

      {/* 激活码绑定表单 */}
      <form className={s.activateRow} onSubmit={handleActivate}>
        <Input
          mono
          value={code}
          onChange={(e) => setCode(e.target.value)}
          placeholder="请输入管理员发放的一机一码（如 HHCODE-XXXX-XXXX-XXXX）"
          aria-label="一机一码激活码"
        />
        <Button type="submit" variant={inModal ? "primary" : "soft"} loading={activating} icon={<KeyRound />}>
          立即绑定验证
        </Button>
      </form>
    </div>
  );

  if (inModal) return content;
  return <Card>{content}</Card>;
}

export function LicenseDialog() {
  const license = useUi((state) => state.license);
  const closeLicense = useUi((state) => state.closeLicense);
  const [activeAlert, setActiveAlert] = useState<LicenseAlert | null>(null);

  useEffect(() => {
    if (!license.open) return;
    setActiveAlert(license.alert);
    useSession.getState().refreshLicense({ silent: true });
  }, [license.open, license.alert]);

  return (
    <Dialog
      open={license.open}
      onClose={closeLicense}
      title="设备授权（一机一码）"
      description="绑定硬件机器码激活设备，或查看当前每机免费试用额度"
      icon={<ShieldCheck />}
      size="lg"
    >
      <LicenseCard
        inModal
        alert={activeAlert}
        onActivated={() => setActiveAlert(null)}
        onCloseModal={closeLicense}
      />
    </Dialog>
  );
}
