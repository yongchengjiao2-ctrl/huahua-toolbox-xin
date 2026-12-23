/* 剪辑消费任务抽屉：GET /api/v1/webmaster/cut-orders?id=<预留单号或任务号>（与旧版 mountCutOrders 同一接口）。
 * 显示冻结 → 结算 / 退回的每条流水、任务时间线、实际调用和扣费时的价格快照；可从这里做「消费退分」。
 */
import { featureName } from "@/lib/features";
import { useCallback, useEffect, useState } from "react";
import { AlertTriangle, ArrowRight, RefreshCw, RotateCcw } from "lucide-react";
import { Button, Chip, Drawer, EmptyState, Table, Timeline, type TimelineEvent } from "@hh/ui";
import { finance } from "@/api/endpoints";
import type { CutOrderDetail } from "@/api/types";
import { cutOutcome } from "@/lib/billing";
import { fmtTime, points } from "@/lib/format";
import { displayName, useApp } from "@/store/app";
import { WalletChangeDialog } from "@/components/WalletChangeDialog";

const MOVE: Record<string, string> = { reserve: "冻结", settle: "结算", refund: "解冻退回", points_refund: "结算后退分" };
const PHASE: Record<string, string> = {
  confirmed: "等待执行",
  queued: "排队",
  running: "执行中",
  step_started: "开始步骤",
  step_done: "步骤完成",
  retry: "重试",
  attempt_failed: "调用失败",
  ready: "等待应用",
  applied: "已应用",
  failed: "失败",
  cancelled: "取消",
  expired: "过期",
  timed_out: "超时",
  interrupted: "中断",
  released: "已解冻",
  settled: "已结算",
};

export function TaskDrawer() {
  const { task, openTask, users, go, financeRev } = useApp();
  const [data, setData] = useState<CutOrderDetail | null>(null);
  const [error, setError] = useState("");
  const [refund, setRefund] = useState(false);
  const orderKey = task?.id;
  const load = useCallback(async () => {
    if (!task) return;
    setError("");
    try {
      setData(await finance.cutOrder(task.id, task.userId || ""));
    } catch (e) {
      setError((e as Error).message);
    }
  }, [task]);
  // 换单时清空；财务数据变动（financeRev）时保留旧数据原地刷新，避免打开中的确认框被卸载
  useEffect(() => {
    setData(null);
  }, [orderKey]);
  useEffect(() => {
    load();
  }, [load, financeRev]);
  if (!task) return null;
  const o = data?.order;
  const s = data?.snapshot;
  const out = o ? cutOutcome(o.bill.outcome) : null;
  const u = (users || []).find((x) => x.id === o?.userId);
  const moves: TimelineEvent[] = (o?.movements || []).map((m) => ({
    key: m.id,
    tone: m.type === "reserve" ? "warning" : m.type === "settle" ? "accent" : "danger",
    icon: m.type === "refund" || m.type === "points_refund" ? <RotateCcw /> : undefined,
    title: `${MOVE[m.type] || m.type} · 可用 ${m.available >= 0 ? "+" : "−"}${points(Math.abs(m.available))} · 冻结 ${m.reserved >= 0 ? "+" : "−"}${points(Math.abs(m.reserved))}`,
    refs: [m.id],
    meta: fmtTime(m.at) + (m.source ? ` · 冲正来源 ${m.source}` : ""),
  }));

  return (
    <>
      <Drawer
        open
        onClose={() => openTask(undefined)}
        width={600}
        eyebrow={<span className="hh-mono">{o ? `消费订单 ${o.orderId}` : task.id}</span>}
        title={o ? `${s?.name || o.featureId} · 确认价 ${points(o.price)} 积分` : "正在读取任务…"}
        titleExtra={out && <Chip tone={out.tone}>{out.label}</Chip>}
        description={
          o && (
            <span className="adm-order__user">
              <b>{displayName(u) || o.userId}</b>
              <small>任务 {o.taskId}</small>
              <Button
                size="sm"
                variant="ghost"
                iconRight={<ArrowRight />}
                onClick={() => {
                  openTask(undefined);
                  go("users", o.userId);
                }}
              >
                用户详情
              </Button>
            </span>
          )
        }
        footer={
          o && (
            <Button variant="secondary" icon={<RotateCcw />} disabled={!o.bill.ledgerId || o.bill.chargedMicros - o.returned <= 0} onClick={() => setRefund(true)}>
              消费退分…
            </Button>
          )
        }
      >
        {error ? (
          <EmptyState
            icon={<AlertTriangle />}
            tone="danger"
            title="任务读取失败"
            reason={`${error}。编号要填预留单号（res_ 开头）或任务号。`}
            actions={
              <Button variant="secondary" icon={<RefreshCw />} onClick={load}>
                重试
              </Button>
            }
          />
        ) : !o ? (
          <div className="adm-loading">正在读取任务…</div>
        ) : (
          <div className="adm-order__body">
            <div className="adm-kv">
              <div className="adm-kv__row">
                <span>结算</span>
                <b>
                  实扣 {points(o.bill.chargedMicros)} · 解冻 {points(o.bill.releasedMicros)} · 退分 {points(o.returned)} · 净消费 {points(o.bill.chargedMicros - o.returned)}
                </b>
              </div>
              <div className="adm-kv__row">
                <span>确认 / 记账</span>
                <b>
                  {fmtTime(o.at)} / {o.bill.ledgerId ? fmtTime(o.bill.at) : "待结算"}
                </b>
              </div>
              <div className="adm-kv__row">
                <span>运行模式</span>
                <b>{o.runtimeMode === "test" ? "管理员测试（不计费）" : o.runtimeMode === "live" ? "正式运营" : o.runtimeMode || "未记录"}</b>
              </div>
            </div>
            <h3 className="adm-subtitle">积分流水（冻结 / 结算 / 退回）</h3>
            {moves.length ? <Timeline events={moves} /> : <p className="adm-drawer__note">没有找到这笔任务的流水。</p>}
            <h3 className="adm-subtitle">扣费时的价格快照</h3>
            {s ? (
              <>
                <p className="adm-drawer__note">
                  方案 {s.plan.name || s.plan.id} · {s.plan.id}@v{s.plan.version} · 发布版本 r{s.revision} · 报价号 {s.quoteId}
                </p>
                <Table
                  aria-label="价格快照"
                  dense
                  minWidth={480}
                  rows={s.steps}
                  rowKey={(x, i) => x.step + i}
                  columns={[
                    { key: "step", title: "步骤", render: (x) => `${x.step} · ${x.feature}` },
                    { key: "rate", title: "单价", mono: true, render: (x) => `${points(x.rate)} / ${x.unit}` },
                    { key: "qty", title: "用量", mono: true, align: "right", render: (x) => (x.quantity / 1e6).toLocaleString("zh-CN") },
                    { key: "final", title: "计价", mono: true, align: "right", render: (x) => points(x.final) },
                    { key: "model", title: "模型与渠道", render: (x) => `${x.model} · ${x.channel || "独立路由"}` },
                  ]}
                />
              </>
            ) : (
              <p className="adm-drawer__note">原快照缺失或校验未通过，无法还原扣费时的单价与方案版本。</p>
            )}
            <h3 className="adm-subtitle">任务时间线</h3>
            {data!.events.length ? (
              <Timeline
                events={data!.events.map((e, i) => ({
                  key: "e" + i,
                  tone: e.error ? "danger" : e.phase === "applied" ? "success" : "neutral",
                  title: `${PHASE[e.phase] || e.phase}${e.step ? " · " + featureName(e.step) : ""}`,
                  meta: `${fmtTime(e.at)} · 累计 ${e.elapsedMs} 毫秒 · 重试 ${e.retries} 次${e.total ? ` · ${e.done}/${e.total} 步` : ""}${e.error ? " · " + e.error : ""}`,
                }))}
              />
            ) : (
              <p className="adm-drawer__note">没有任务事件记录。</p>
            )}
            <h3 className="adm-subtitle">实际调用 · {data!.calls.length} 次</h3>
            {data!.calls.length ? (
              <Table
                aria-label="实际调用"
                dense
                minWidth={480}
                rows={data!.calls}
                rowKey={(c) => String(c.number)}
                columns={[
                  { key: "n", title: "#", mono: true, render: (c) => c.number },
                  { key: "step", title: "步骤 · 模型", render: (c) => `${c.step} · ${c.model}` },
                  { key: "ch", title: "渠道", render: (c) => c.channel || "独立路由" },
                  { key: "st", title: "结果", render: (c) => (c.http ? `HTTP ${c.http} · ` : "") + c.status },
                  { key: "at", title: "开始", muted: true, render: (c) => fmtTime(c.start) },
                ]}
              />
            ) : (
              <p className="adm-drawer__note">尚无供应商调用记录。</p>
            )}
          </div>
        )}
      </Drawer>
      {o && (
        <WalletChangeDialog
          open={refund}
          onClose={() => setRefund(false)}
          userId={o.userId}
          userLabel={u ? `${displayName(u)} · @${u.username}` : o.userId}
          kind="points_refund"
          kinds={["points_refund"]}
          sourceLedgerId={o.bill.ledgerId}
        />
      )}
    </>
  );
}
