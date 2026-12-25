/* 任务与成本：每个任务的上游调用次数、看图张数、上游成本；可中止进行中的任务 */
import { useEffect, useMemo, useState } from "react";
import { Activity, CircleStop, RefreshCw } from "lucide-react";
import { Button, Card, Chip, EmptyState, Stat, Table, useToast, type Column } from "@hh/ui";
import { useCutLock } from "@/components/CutLock";
import { useConfirm } from "@/components/kit";
import { fmtTime, num, points } from "@/lib/format";
import { displayName, useApp } from "@/store/app";
import { useAuth } from "@/store/auth";
import { TASK_STATE, costText, money, stopTask, type AgentPage, type AgentTask } from "./data";

export function AgentTasks({ data, reload, canStop }: { data: AgentPage; reload: () => Promise<void>; canStop: boolean }) {
  const role = useAuth((s) => s.role);
  const { users, loadUsers, goSub } = useApp();
  const toast = useToast();
  const [confirmNode, ask] = useConfirm();
  const [busy, setBusy] = useState("");
  const lock = useCutLock();
  const running = !lock && data.tasks.some((t) => t.stoppable);
  useEffect(() => {
    if (role === "super") loadUsers().catch(() => undefined);
  }, [role, loadUsers]);
  // 有任务在跑时每 5 秒刷新一次
  useEffect(() => {
    if (!running) return;
    const timer = setInterval(() => !document.hidden && reload(), 5000);
    return () => clearInterval(timer);
  }, [running, reload]);

  const total = useMemo(
    () =>
      data.items.reduce(
        (a, { usage: u }) => ({ tasks: a.tasks + u.tasks, applied: a.applied + u.applied, calls: a.calls + u.calls, images: a.images + u.images, cost: a.cost + u.costMicros, unpriced: a.unpriced + u.unpricedCalls, wasted: a.wasted + u.unpaidTasks, wastedCost: a.wastedCost + u.unpaidCostMicros }),
        { tasks: 0, applied: 0, calls: 0, images: 0, cost: 0, unpriced: 0, wasted: 0, wastedCost: 0 },
      ),
    [data.items],
  );
  const skill = (id: string) => data.items.find((v) => v.id === id)?.name || "已删除的 Skill";
  const stop = async (t: AgentTask) => {
    if (!(await ask({ title: "中止这个任务？", body: `「${skill(t.skillId)}」会立刻停下，冻结的 ${points(t.heldMicros)} 积分退回给用户。已经发给模型的调用可能仍会计费。`, confirm: "中止并退回", tone: "danger" }))) return;
    setBusy(t.taskId);
    try {
      const r = await stopTask(t.taskId);
      toast.show(r.settled ? { tone: "success", title: "任务已中止", description: `已退回 ${points(r.releasedMicros)} 积分` } : { tone: "warning", title: "任务已中止", description: r.notice });
    } catch (e) {
      toast.show({ tone: "danger", title: "没有中止", description: (e as Error).message });
    } finally {
      setBusy("");
      reload();
    }
  };

  const columns: Column<AgentTask>[] = [
    {
      key: "state",
      title: "状态",
      render: (t) => {
        const s = TASK_STATE[t.state] || { label: "未知状态", tone: "neutral" as const };
        return (
          <div className="ag-cell">
            <span>
              <Chip size="sm" dot tone={s.tone}>
                {s.label}
              </Chip>
            </span>
            {t.error && <small>{t.error}</small>}
          </div>
        );
      },
    },
    { key: "skill", title: "Skill", render: (t) => skill(t.skillId) },
    ...(role === "super" ? [{ key: "user", title: "用户", render: (t: AgentTask) => displayName(users?.find((u) => u.id === t.userId)) || t.userId } as Column<AgentTask>] : []),
    { key: "calls", title: "上游调用", mono: true, render: (t) => `${num(t.calls)} 次` },
    { key: "images", title: "看图", mono: true, render: (t) => `${num(t.images)} 张` },
    { key: "cost", title: "上游成本", render: (t) => costText(t.costMicros, t.calls, t.unpricedCalls) },
    {
      key: "points",
      title: "积分",
      render: (t) => (t.testAccess ? "管理员测试" : t.stoppable || t.state === "ready" ? `冻结 ${points(t.heldMicros)}` : t.chargedMicros ? `已扣 ${points(t.chargedMicros)}` : t.releasedMicros ? `已退 ${points(t.releasedMicros)}` : "未扣费"),
    },
    { key: "at", title: "开始时间", muted: true, render: (t) => fmtTime(t.confirmedAt) },
    {
      key: "act",
      title: "",
      align: "right",
      render: (t) =>
        t.stoppable && canStop ? (
          <Button size="sm" variant="danger" icon={<CircleStop />} loading={busy === t.taskId} disabled={!!lock} title={lock || undefined} onClick={() => stop(t)}>
            中止
          </Button>
        ) : null,
    },
  ];
  return (
    <>
      <div className="adm-kpis">
        <Stat label="任务" value={num(total.tasks)} hint={`完成 ${num(total.applied)} 个`} />
        <Stat label="上游调用" value={num(total.calls)} hint={`看图 ${num(total.images)} 张`} />
        <Stat label="上游成本" value={costText(total.cost, total.calls, total.unpriced).split("（")[0]} hint={total.unpriced ? `${num(total.unpriced)} 次未填成本价` : "对账成本优先，其余按成本价估算"} />
        <Stat label="没完成的任务花了" value={total.wastedCost || !total.wasted ? money(total.wastedCost) : "未填成本价"} hint={`${num(total.wasted)} 个失败、取消或过期`} />
      </div>
      <Card
        padding="none"
        title="最近的任务"
        icon={<Activity />}
        subtitle={`共 ${num(data.taskTotal)} 个，显示最近 ${num(data.tasks.length)} 个。${running ? "有任务进行中，每 5 秒刷新。" : ""}`}
        actions={
          <>
            {total.unpriced > 0 && (
              <Button size="sm" variant="ghost" disabled={!!lock} title={lock || "在渠道里点模型右边的「高级设置」，填成本价"} onClick={() => goSub("channels", "channels")}>
                去填成本价
              </Button>
            )}
            <Button size="sm" variant="secondary" icon={<RefreshCw />} onClick={reload}>
              刷新
            </Button>
          </>
        }
      >
        <Table
          columns={columns}
          rows={data.tasks}
          rowKey={(t) => t.taskId}
          minWidth={980}
          aria-label="Agent 任务"
          empty={
            <EmptyState
              icon={<Activity />}
              title="还没有任务"
              reason={lock ? "云端 AI 关闭前没有产生过任务，关闭期间也不会有新任务。" : "用户在剪辑端用已发布的 Skill 发起对话后，这里会列出每个任务的调用次数、看图张数和成本。"}
              actions={
                <Button variant="secondary" onClick={() => goSub("agents", "skills")}>
                  看 Skill 列表
                </Button>
              }
            />
          }
        />
      </Card>
      {confirmNode}
    </>
  );
}
