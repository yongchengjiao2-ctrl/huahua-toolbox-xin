import { useEffect, useState } from "react";
import { Bell, CheckCircle2, Clock, Pause, Play, Power, Settings2, ShieldCheck, Sparkles } from "lucide-react";
import { api, errMsg } from "@/core/api";
import { isInDesktopShell, postDesktopShellMessage } from "@/core/desktop";
import { fmtHMS } from "@/core/format";
import { useInterval } from "@/core/hooks";
import { usePrefs } from "@/core/prefs";
import { Badge, Button, Dialog, ErrorState, Field, FormGrid, Input, LoadingBlock, Progress, Switch, toast } from "@/ui";
import { hhmmToMin, minToHHMM } from "../shared";
import { liveSalarySnapshot, type SalaryView } from "./useHomeStudio";
import s from "../Home.module.css";

interface LeaveReminderConfig {
  enabled: boolean;
  endMinute: number;
  leadMinutes: number;
  autoShutdown: boolean;
  followSalary: boolean;
  soundEnabled: boolean;
  snoozeMinutes: number;
}

interface Props {
  salary: SalaryView | null;
  fetchedAt: number;
  loading: boolean;
  error: Error | null;
  onReload: () => void;
  onUpdated: (next: SalaryView | null) => void;
}

export function SalaryCard({ salary, fetchedAt, loading, error, onReload, onUpdated }: Props) {
  const inShell = isInDesktopShell();
  const [now, setNow] = useState(() => Date.now());
  const [pausing, setPausing] = useState(false);
  const [cfgOpen, setCfgOpen] = useState(false);
  const [saving, setSaving] = useState(false);

  const offWorkReminder = usePrefs((st) => st.offWorkReminderEnabled);
  const setOffWorkReminder = usePrefs((st) => st.setOffWorkReminder);

  // 编辑表单状态
  const [monthlySalary, setMonthlySalary] = useState("10000");
  const [workDays, setWorkDays] = useState("22");
  const [dailyHours, setDailyHours] = useState("8");
  const [startHHMM, setStartHHMM] = useState("09:00");
  const [endHHMM, setEndHHMM] = useState("18:30");

  // 离屏/下班提醒专项设置（AutoShutdown 默认严格 false！）
  const [leadMinutes, setLeadMinutes] = useState("5");
  const [snoozeMinutes, setSnoozeMinutes] = useState("10");
  const [soundEnabled, setSoundEnabled] = useState(true);
  const [autoShutdown, setAutoShutdown] = useState(false);

  useInterval(() => setNow(Date.now()), 1000);

  useEffect(() => {
    if (!cfgOpen) return;
    if (salary?.config) {
      const c = salary.config;
      setMonthlySalary(String(c.monthlySalary ?? 10000));
      setWorkDays(String(c.workDays ?? 22));
      setDailyHours(String(c.dailyHours ?? 8));
      setStartHHMM(minToHHMM(c.startMinute ?? 540));
      setEndHHMM(minToHHMM(c.endMinute ?? 1110));
    }
    api<{ config?: LeaveReminderConfig }>("/api/v1/studio/leave-reminder", { skipAuthPrompt: true })
      .then((res) => {
        const lr = res?.config;
        if (!lr) return;
        setLeadMinutes(String(lr.leadMinutes || 5));
        setSnoozeMinutes(String(lr.snoozeMinutes || 10));
        setSoundEnabled(lr.soundEnabled !== false);
        setAutoShutdown(Boolean(lr.autoShutdown));
      })
      .catch(() => undefined);
  }, [cfgOpen, salary]);

  const snap = liveSalarySnapshot(salary, fetchedAt, now);
  const cfg = snap?.config ?? null;
  const paused = Boolean(cfg?.pausedAt);
  const offWork = Boolean(snap && snap.liveRemaining <= 0);
  const totalDaySec = Math.max(1, (cfg?.dailyHours || 8) * 3600);
  const progressPct = snap ? Math.min(100, Math.round((snap.liveWorked / totalDaySec) * 100)) : 0;

  function syncNativeLeaveReminder(next: LeaveReminderConfig) {
    if (!inShell) return;
    postDesktopShellMessage({
      type: "leave_reminder_sync",
      action: "leave_reminder_sync",
      ...next,
    });
  }

  async function handleTogglePause() {
    setPausing(true);
    try {
      const res = await api<{ salary: SalaryView }>("/api/v1/studio/salary/pause", { method: "POST", body: {} });
      onUpdated(res.salary || null);
      toast.info(res.salary?.config?.pausedAt ? "已暂停计时（PaidOverlap 自动避开午休双扣）" : "已恢复工作计时");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setPausing(false);
    }
  }

  async function handleSaveConfig() {
    const m = Number(monthlySalary);
    const d = Number(workDays);
    const h = Number(dailyHours);
    if (!Number.isFinite(m) || m < 0 || !Number.isFinite(d) || d <= 0 || !Number.isFinite(h) || h <= 0) {
      toast.warning("请填写有效的薪资与工时数值");
      return;
    }
    const endMin = hhmmToMin(endHHMM, 1110);
    const leadMin = Math.max(1, Math.min(60, Math.round(Number(leadMinutes || 5))));
    const snoozeMin = Math.max(1, Math.min(60, Math.round(Number(snoozeMinutes || 10))));
    setSaving(true);
    try {
      const res = await api<{ salary: SalaryView }>("/api/v1/studio/salary", {
        method: "POST",
        body: {
          monthlySalary: m,
          workDays: d,
          dailyHours: h,
          startMinute: hhmmToMin(startHHMM, 540),
          endMinute: endMin,
          reminderEnabled: offWorkReminder,
        },
      });
      const lrPayload: LeaveReminderConfig = {
        enabled: offWorkReminder,
        endMinute: endMin,
        leadMinutes: leadMin,
        autoShutdown: Boolean(autoShutdown),
        followSalary: true,
        soundEnabled,
        snoozeMinutes: snoozeMin,
      };
      await api("/api/v1/studio/leave-reminder", { method: "POST", body: lrPayload }).catch(() => undefined);
      syncNativeLeaveReminder(lrPayload);
      onUpdated(res.salary || null);
      setCfgOpen(false);
      toast.success(
        autoShutdown
          ? `已保存设置：${minToHHMM(endMin)} 提前 ${leadMin} 分钟提醒（已开启到点自动关机，可随时取消）`
          : `已保存设置：${minToHHMM(endMin)} 提前 ${leadMin} 分钟暖焦提醒`
      );
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSaving(false);
    }
  }

  function handlePreviewPopup() {
    if (inShell) {
      postDesktopShellMessage({
        type: "leave_reminder_preview",
        action: "leave_reminder_preview",
        seconds: 30,
      });
      toast.info("已在桌面右下角弹出 30 秒暖焦倒计时预览小窗（预览模式绝不会关机）");
      return;
    }
    toast.info("准备收工！当前为浏览器测试预览（桌面客户端将弹出 TopMost 暖焦倒计时悬浮窗与铃声）", {
      title: "下班提醒测试预览",
      duration: 6000,
    });
  }

  function handleReminderChange(checked: boolean) {
    setOffWorkReminder(checked);
    const endMin = cfg?.endMinute ?? 1110;
    const lrPayload: LeaveReminderConfig = {
      enabled: checked,
      endMinute: endMin,
      leadMinutes: Math.max(1, Number(leadMinutes || 5)),
      autoShutdown: Boolean(autoShutdown),
      followSalary: true,
      soundEnabled,
      snoozeMinutes: Math.max(1, Number(snoozeMinutes || 10)),
    };
    api("/api/v1/studio/leave-reminder", { method: "POST", body: lrPayload }).catch(() => undefined);
    syncNativeLeaveReminder(lrPayload);
    toast.info(checked ? `已开启 ${minToHHMM(endMin)} 下班前暖焦倒计时提醒` : "已关闭下班提醒");
  }

  const statusTone = paused ? "warning" : offWork ? "info" : snap?.statusLabel === "工作中" ? "success" : "accent";

  if (loading && !salary) {
    return (
      <div className={s.salary}>
        <LoadingBlock rows={4} label="加载秒薪计时器" />
      </div>
    );
  }

  if (error && !salary) {
    return (
      <div className={s.salary}>
        <ErrorState error={error} onRetry={onReload} />
      </div>
    );
  }

  return (
    <section className={s.salary} aria-label="秒薪与工时计时器">
      <div className={s.salaryHead}>
        <div className="hh-row hh-gap-2">
          <Badge tone={statusTone} dot>
            {paused ? "已暂停休息" : snap?.statusLabel || "秒薪计时器"}
          </Badge>
          <span className="hh-xs hh-subtle">
            {cfg ? `${minToHHMM(cfg.startMinute)}–${minToHHMM(cfg.endMinute)}` : "09:00–18:30"} · 午休自动扣除
          </span>
        </div>
        <div className="hh-row hh-gap-2">
          <Button
            size="sm"
            variant="secondary"
            icon={paused ? <Play /> : <Pause />}
            loading={pausing}
            onClick={handleTogglePause}
          >
            {paused ? "继续工作" : "暂停休息"}
          </Button>
          <Button size="sm" variant="soft" icon={<Settings2 />} onClick={() => setCfgOpen(true)}>
            设置与离屏提醒
          </Button>
        </div>
      </div>

      <div className={s.salaryMain}>
        <div style={{ minWidth: 0 }}>
          <div className={s.label}>今日已挣 · 实时估算</div>
          <div className={s.earned}>
            <span className={s.earnedCurrency}>¥</span>
            {snap ? snap.liveEarned.toFixed(4) : "0.0000"}
          </div>
        </div>
        <div className={s.clockBox}>
          <div className={s.label}>距离下班 · {cfg ? minToHHMM(cfg.endMinute) : "18:30"}</div>
          <div className={s.clock}>
            {offWork ? (
              <>
                <CheckCircle2 />
                <span>已下班</span>
              </>
            ) : (
              <>
                <Clock />
                <span>{snap ? fmtHMS(snap.liveRemaining) : "--:--:--"}</span>
              </>
            )}
          </div>
        </div>
      </div>

      <div className={s.salaryProgress}>
        <div className={s.salaryProgressMeta}>
          <span>今日计薪进度</span>
          <span className="hh-mono">{progressPct}%</span>
        </div>
        <Progress value={progressPct} tone={offWork ? "success" : undefined} />
      </div>

      <div className={s.metrics}>
        <div>
          <div className={s.label}>实时秒薪</div>
          <div className={s.metricValue}>¥ {snap ? snap.perSecond.toFixed(5) : "0.00000"}/秒</div>
        </div>
        <div>
          <div className={s.label}>今日计薪时长</div>
          <div className={s.metricValue}>{snap ? fmtHMS(snap.liveWorked) : "00:00:00"}</div>
        </div>
        <div>
          <div className={s.label}>日薪 / 时薪</div>
          <div className={s.metricValue}>
            ¥{snap ? snap.dailySalary.toFixed(0) : "0"} / ¥{snap ? snap.hourlySalary.toFixed(1) : "0.0"}
          </div>
        </div>
      </div>

      <div className="hh-between hh-row-wrap hh-gap-2" style={{ paddingTop: 2 }}>
        <div className={s.salaryFoot}>
          <ShieldCheck />
          <span>PaidOverlap 精确核算（绝不双扣午休）· 私有隔离保存</span>
        </div>
        <div className="hh-row hh-gap-2">
          <Button size="sm" variant="ghost" icon={<Sparkles size={13} />} onClick={handlePreviewPopup}>
            测试倒计时窗
          </Button>
          <Switch
            checked={offWorkReminder}
            onChange={handleReminderChange}
            label={
              <span className="hh-row hh-gap-1 hh-xs hh-muted">
                <Bell size={13} />
                下班提醒
              </span>
            }
          />
        </div>
      </div>

      <Dialog
        open={cfgOpen}
        onClose={() => setCfgOpen(false)}
        title="设置薪资、工时与下班离屏提醒"
        description="到点提前弹出暖焦 TopMost 倒计时小窗，支持一键延后 10 分钟、立即锁屏或按需自动关机"
        icon={<Settings2 />}
        size="md"
        footer={
          <>
            <Button icon={<Sparkles />} onClick={handlePreviewPopup}>
              预览提醒小窗
            </Button>
            <Button onClick={() => setCfgOpen(false)}>取消</Button>
            <Button variant="primary" loading={saving} onClick={handleSaveConfig}>
              保存并同步守护
            </Button>
          </>
        }
      >
        <FormGrid cols={3}>
          <Field label="月基础工资（元）" required>
            <Input
              type="number"
              min={0}
              step={100}
              value={monthlySalary}
              onChange={(e) => setMonthlySalary(e.target.value)}
            />
          </Field>
          <Field label="月上班天数" required>
            <Input
              type="number"
              min={1}
              max={31}
              step={0.5}
              value={workDays}
              onChange={(e) => setWorkDays(e.target.value)}
            />
          </Field>
          <Field label="日计薪小时" required>
            <Input
              type="number"
              min={1}
              max={24}
              step={0.5}
              value={dailyHours}
              onChange={(e) => setDailyHours(e.target.value)}
            />
          </Field>
          <Field label="上班时间" required>
            <Input type="time" value={startHHMM} onChange={(e) => setStartHHMM(e.target.value)} />
          </Field>
          <Field label="下班提醒时刻" required>
            <Input type="time" value={endHHMM} onChange={(e) => setEndHHMM(e.target.value)} />
          </Field>
          <Field label="提前提醒（分钟）" hint="默认提前 5 分钟弹浮窗">
            <Input
              type="number"
              min={1}
              max={60}
              value={leadMinutes}
              onChange={(e) => setLeadMinutes(e.target.value)}
            />
          </Field>
          <Field label="一键延后（分钟）">
            <Input
              type="number"
              min={1}
              max={60}
              value={snoozeMinutes}
              onChange={(e) => setSnoozeMinutes(e.target.value)}
            />
          </Field>
          <Field label="下班桌面提醒">
            <div style={{ paddingTop: 6 }}>
              <Switch checked={offWorkReminder} onChange={handleReminderChange} label={offWorkReminder ? "已开启" : "已关闭"} />
            </div>
          </Field>
          <Field label="柔和提示音">
            <div style={{ paddingTop: 6 }}>
              <Switch checked={soundEnabled} onChange={setSoundEnabled} label={soundEnabled ? "开启" : "静音"} />
            </div>
          </Field>
          <Field
            label="到点自动关机（shutdown /s /t 0）"
            hint="默认关闭！仅当您显式开启后，倒计时归零且未点「取消今日关机」时才会执行自动关机。"
            className="hh-span-all"
          >
            <div style={{ paddingTop: 4 }}>
              <Switch
                checked={autoShutdown}
                onChange={setAutoShutdown}
                label={
                  <span className="hh-row hh-gap-1">
                    <Power size={13} />
                    {autoShutdown ? "已启用到点自动关机（倒计时浮窗可随时一键取消）" : "仅弹窗提醒，不自动关机（安全默认）"}
                  </span>
                }
              />
            </div>
          </Field>
        </FormGrid>
      </Dialog>
    </section>
  );
}
