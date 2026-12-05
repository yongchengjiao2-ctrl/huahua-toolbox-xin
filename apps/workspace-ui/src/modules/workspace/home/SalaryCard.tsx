import { useEffect, useState } from "react";
import { Bell, CheckCircle2, Clock, Pause, Play, Settings2, ShieldCheck } from "lucide-react";
import { api, errMsg } from "@/core/api";
import { fmtHMS } from "@/core/format";
import { useInterval } from "@/core/hooks";
import { usePrefs } from "@/core/prefs";
import { Badge, Button, Dialog, ErrorState, Field, FormGrid, Input, LoadingBlock, Progress, Switch, toast } from "@/ui";
import { hhmmToMin, minToHHMM } from "../shared";
import { liveSalarySnapshot, type SalaryView } from "./useHomeStudio";
import s from "../Home.module.css";

interface Props {
  salary: SalaryView | null;
  fetchedAt: number;
  loading: boolean;
  error: Error | null;
  onReload: () => void;
  onUpdated: (next: SalaryView | null) => void;
}

export function SalaryCard({ salary, fetchedAt, loading, error, onReload, onUpdated }: Props) {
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

  useInterval(() => setNow(Date.now()), 1000);

  useEffect(() => {
    if (!cfgOpen || !salary?.config) return;
    const c = salary.config;
    setMonthlySalary(String(c.monthlySalary ?? 10000));
    setWorkDays(String(c.workDays ?? 22));
    setDailyHours(String(c.dailyHours ?? 8));
    setStartHHMM(minToHHMM(c.startMinute ?? 540));
    setEndHHMM(minToHHMM(c.endMinute ?? 1110));
  }, [cfgOpen, salary]);

  const snap = liveSalarySnapshot(salary, fetchedAt, now);
  const cfg = snap?.config ?? null;
  const paused = Boolean(cfg?.pausedAt);
  const offWork = Boolean(snap && snap.liveRemaining <= 0);
  const totalDaySec = Math.max(1, (cfg?.dailyHours || 8) * 3600);
  const progressPct = snap ? Math.min(100, Math.round((snap.liveWorked / totalDaySec) * 100)) : 0;

  async function handleTogglePause() {
    setPausing(true);
    try {
      const res = await api<{ salary: SalaryView }>("/api/v1/studio/salary/pause", { method: "POST", body: {} });
      onUpdated(res.salary || null);
      toast.info(res.salary?.config?.pausedAt ? "已暂停计时，休息一下吧" : "已恢复工作计时");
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
    setSaving(true);
    try {
      const res = await api<{ salary: SalaryView }>("/api/v1/studio/salary", {
        method: "POST",
        body: {
          monthlySalary: m,
          workDays: d,
          dailyHours: h,
          startMinute: hhmmToMin(startHHMM, 540),
          endMinute: hhmmToMin(endHHMM, 1110),
          reminderEnabled: offWorkReminder,
        },
      });
      onUpdated(res.salary || null);
      setCfgOpen(false);
      toast.success("秒薪与工时参数已加密保存");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSaving(false);
    }
  }

  function handleReminderChange(checked: boolean) {
    setOffWorkReminder(checked);
    toast.info(checked ? `已开启 ${cfg ? minToHHMM(cfg.endMinute) : "18:30"} 下班温馨提醒` : "已关闭下班提醒");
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
            设置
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
          <span>12:30–14:00 午休自动扣除 · 私有隔离保存</span>
        </div>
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

      <Dialog
        open={cfgOpen}
        onClose={() => setCfgOpen(false)}
        title="设置薪资与上下班时间"
        description="仅对本人可见并加密保存，用于实时估算今日工时与秒薪"
        icon={<Settings2 />}
        size="md"
        footer={
          <>
            <Button onClick={() => setCfgOpen(false)}>取消</Button>
            <Button variant="primary" loading={saving} onClick={handleSaveConfig}>
              保存并重算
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
          <Field label="下班时间" required>
            <Input type="time" value={endHHMM} onChange={(e) => setEndHHMM(e.target.value)} />
          </Field>
          <Field label="下班桌面提醒">
            <div style={{ paddingTop: 6 }}>
              <Switch checked={offWorkReminder} onChange={handleReminderChange} label={offWorkReminder ? "已开启" : "已关闭"} />
            </div>
          </Field>
        </FormGrid>
      </Dialog>
    </section>
  );
}
