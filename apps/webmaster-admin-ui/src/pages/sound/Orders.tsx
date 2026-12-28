/* 声音设计订单：最近几单（设置页右侧）、完整列表（#/sound/orders[/failed|review]）、明细抽屉、用量汇总。
 * 接口不返回提示词、画面和声音，这里也不显示。 */
import { useCallback, useEffect, useState, type ReactNode } from "react";
import { AlertTriangle, ArrowLeft, ArrowRight, AudioLines, RefreshCw } from "lucide-react";
import { Button, Card, Chip, Drawer, EmptyState, IconButton, Seg, Table, type Column } from "@hh/ui";
import { ApiError } from "@/api/client";
import { PageHeader } from "@/components/PageHeader";
import { KV } from "@/components/kit";
import { fmtTime, num } from "@/lib/format";
import { credits, creditsShort, isFinished, kindName, kindsText, ORDER_STATUS, refunded, seconds, soundApi, yuanE6, type OrderFilter, type SoundOrder, type SoundUsage } from "@/lib/sound";
import { useApp } from "@/store/app";
import { useAuth } from "@/store/auth";
import "./sound.css";

const PAGE = 20;

const name = (o: SoundOrder) => o.username || o.userId;

const Status = ({ o }: { o: SoundOrder }) => (
  <span className="snd-status">
    <Chip size="sm" tone={ORDER_STATUS[o.status]?.tone || "neutral"}>
      {ORDER_STATUS[o.status]?.label || o.status}
    </Chip>
    {o.needsReview && (
      <Chip size="sm" tone="warning">
        待核对
      </Chip>
    )}
  </span>
);

/* ---------------- 最近几单 ---------------- */
export function RecentOrders() {
  const goSub = useApp((s) => s.goSub);
  const [rows, setRows] = useState<SoundOrder[] | null>(null);
  const [error, setError] = useState("");
  const [open, setOpen] = useState<SoundOrder | null>(null);
  useEffect(() => {
    soundApi.orders("", "all", 4).then((r) => setRows(r.rows), (e) => setError((e as Error).message));
  }, []);
  return (
    <Card
      title="最近订单"
      actions={
        <button type="button" className="adm-linkbtn" onClick={() => goSub("sound", "orders")}>
          全部订单 <ArrowRight />
        </button>
      }
    >
      {error ? (
        <p className="snd-note hh-text--danger">读取失败：{error}</p>
      ) : !rows ? (
        <p className="snd-note">正在读取…</p>
      ) : !rows.length ? (
        <p className="snd-note">还没有订单。用户生成或拆分声音后会列在这里。</p>
      ) : (
        <div className="snd-recent">
          {rows.map((o) => {
            const s = ORDER_STATUS[o.status];
            return (
              <button key={o.jobId} type="button" onClick={() => setOpen(o)}>
                <span>
                  {kindsText(o)} · {seconds(o.durationUs)}
                </span>
                <small>{!isFinished(o) ? `冻结 ${creditsShort(o.reservedMicros)}` : o.status === "failed" ? `退回 ${creditsShort(refunded(o))}` : `已扣 ${creditsShort(o.chargedMicros)}`}</small>
                <b className={`hh-text--${o.needsReview ? "warning" : s?.tone}`}>{o.needsReview ? "待核对" : s?.label || o.status}</b>
              </button>
            );
          })}
        </div>
      )}
      <OrderDetail o={open} onClose={() => setOpen(null)} />
    </Card>
  );
}

/* ---------------- 全部订单 ---------------- */
export function SoundOrders({ filter: raw }: { filter?: string }) {
  const goSub = useApp((s) => s.goSub);
  const filter: OrderFilter = raw === "failed" || raw === "review" ? raw : "all";
  /** 每一页的起点；最后一个是当前页 */
  const [trail, setTrail] = useState<string[]>([""]);
  const [data, setData] = useState<{ rows: SoundOrder[]; next: string } | null>(null);
  const [error, setError] = useState("");
  const [tick, setTick] = useState(0);
  const [open, setOpen] = useState<SoundOrder | null>(null);
  const before = trail[trail.length - 1];
  useEffect(() => {
    let live = true;
    setError("");
    setData(null);
    soundApi.orders(before, filter, PAGE).then(
      (r) => live && setData(r),
      (e) => live && setError((e as Error).message),
    );
    return () => {
      live = false;
    };
  }, [before, filter, tick]);

  const cols: Column<SoundOrder>[] = [
    { key: "at", title: "时间", muted: true, render: (o) => fmtTime(new Date(o.createdMs).toISOString()) },
    { key: "user", title: "用户", render: (o) => <span title={o.userId}>{name(o)}</span> },
    { key: "kinds", title: "类别", render: (o) => kindsText(o) },
    { key: "sec", title: "时长", align: "right", render: (o) => seconds(o.durationUs) },
    { key: "status", title: "状态", render: (o) => <Status o={o} /> },
    { key: "held", title: "冻结", align: "right", render: (o) => creditsShort(o.reservedMicros) },
    { key: "paid", title: "实扣", align: "right", render: (o) => (isFinished(o) ? <b>{creditsShort(o.chargedMicros)}</b> : "—") },
    { key: "back", title: "退回", align: "right", render: (o) => (isFinished(o) ? creditsShort(refunded(o)) : "—") },
    { key: "cost", title: "成本（约）", align: "right", render: (o) => yuanE6(o.costYuanE6) },
  ];
  const pickFilter = (f: OrderFilter) => {
    setTrail([""]);
    goSub("sound", "orders", f === "all" ? [] : [f]);
  };
  return (
    <div className="adm-page snd">
      <PageHeader
        title="声音设计订单"
        subtitle="冻结、实扣、退回和估算成本"
        actions={
          <>
            <Button icon={<ArrowLeft />} onClick={() => goSub("sound")}>
              返回设置
            </Button>
            <IconButton label="刷新" icon={<RefreshCw />} variant="secondary" onClick={() => setTick(tick + 1)} />
          </>
        }
      />
      <UsageCard cost />
      <Card
        padding="none"
        title="订单"
        className="snd-orders"
        actions={
          <Seg<OrderFilter>
            size="sm"
            aria-label="订单筛选"
            value={filter}
            onChange={pickFilter}
            options={[
              { value: "all", label: "全部" },
              { value: "failed", label: "失败" },
              { value: "review", label: "待核对" },
            ]}
          />
        }
      >
        {filter === "review" && <p className="snd-tip">接口超时或回应不完整的单。没交付的部分已退积分，但供应商可能已收费，请对照火山引擎账单。</p>}
        {error ? (
          <EmptyState icon={<AlertTriangle />} tone="danger" title="订单读取失败" reason={error} actions={<Button onClick={() => setTick(tick + 1)}>重试</Button>} />
        ) : (
          <Table
            aria-label="声音设计订单"
            columns={cols}
            rows={data?.rows || []}
            rowKey={(o) => o.jobId}
            loading={!data}
            minWidth={940}
            onRowClick={setOpen}
            empty={
              <EmptyState
                size="sm"
                icon={<AudioLines />}
                title={filter === "failed" ? "没有失败的订单" : filter === "review" ? "没有待核对的订单" : "还没有订单"}
                reason={filter === "all" ? "用户生成或拆分声音后会列在这里。" : "换个筛选看其他订单。"}
                actions={filter !== "all" && <Button size="sm" onClick={() => pickFilter("all")}>看全部</Button>}
              />
            }
          />
        )}
        {(trail.length > 1 || data?.next) && (
          <div className="adm-pager">
            <Button size="sm" variant="ghost" disabled={trail.length < 2} onClick={() => setTrail(trail.slice(0, -1))}>
              上一页
            </Button>
            <span>第 {trail.length} 页</span>
            <Button size="sm" variant="ghost" disabled={!data?.next} onClick={() => data && setTrail([...trail, data.next])}>
              下一页
            </Button>
          </div>
        )}
      </Card>
      <OrderDetail o={open} onClose={() => setOpen(null)} />
    </div>
  );
}

/* ---------------- 明细 ---------------- */
function OrderDetail({ o, onClose }: { o: SoundOrder | null; onClose: () => void }) {
  const go = useApp((s) => s.go);
  if (!o) return null;
  const list = o.lines.reduce((n, l) => n + l.micros, 0);
  const rows: [ReactNode, ReactNode][] = [
    ["用户", <button type="button" className="adm-linkbtn" onClick={() => go("users", o.userId)}>{name(o)}</button>],
    ["下单时间", fmtTime(new Date(o.createdMs).toISOString())],
    ["时长", seconds(o.durationUs)],
  ];
  return (
    <Drawer open onClose={onClose} width={480} eyebrow={<span className="hh-mono">{o.jobId}</span>} title={kindsText(o)} titleExtra={<Status o={o} />}>
      <div className="adm-order__body snd">
        {o.needsReview && (
          <div className="snd-alert is-warning">
            <AlertTriangle />
            <span>
              <b>请和供应商账单核对</b>
              接口超时或回应不完整，可能已收费。系统不会自动重发。
            </span>
          </div>
        )}
        {o.error?.message && <p className="snd-note hh-text--danger">{o.error.message}</p>}
        <KV rows={rows} />
        <h3 className="adm-subtitle">报价明细</h3>
        <KV rows={[...o.lines.map((l): [ReactNode, ReactNode] => [kindName(l.id), credits(l.micros)]), ["合计", credits(list)]]} />
        <h3 className="adm-subtitle">积分</h3>
        <KV
          rows={[
            [o.reservedMicros < list ? "冻结（已打会员折扣）" : "冻结", credits(o.reservedMicros)],
            ["实扣", isFinished(o) ? credits(o.chargedMicros) : "还没结算"],
            ["退回", isFinished(o) ? credits(refunded(o)) : "还没结算"],
          ]}
        />
        <h3 className="adm-subtitle">交付</h3>
        <KV
          rows={[
            ...(o.tracks.length ? o.tracks.map((t): [ReactNode, ReactNode] => [kindName(t.kind), seconds(t.durationUs)]) : [["声音", isFinished(o) ? "没有交付" : "还没完成"] as [ReactNode, ReactNode]]),
            ...o.empty.map((k): [ReactNode, ReactNode] => [kindName(k), <span className="hh-muted">没有声音，未收费</span>]),
          ]}
        />
        <h3 className="adm-subtitle">接口</h3>
        <KV rows={[["估算成本", yuanE6(o.costYuanE6)], ["请求编号", <span className="hh-mono">{o.requestId}</span>]]} />
      </div>
    </Drawer>
  );
}

/* ---------------- 用量汇总：订单页、经营报表、积分账本共用 ---------------- */
export function UsageCard({ cost, title = "用量", links }: { cost?: boolean; title?: string; links?: boolean }) {
  const role = useAuth((s) => s.role);
  const goSub = useApp((s) => s.goSub);
  const [days, setDays] = useState<"7" | "30" | "90">("30");
  const [u, setU] = useState<SoundUsage | null>(null);
  const [error, setError] = useState("");
  const load = useCallback(() => {
    // 接口只对站长开放，其他岗位不请求也不显示
    if (role !== "super") return;
    setError("");
    soundApi.usage(Number(days)).then(setU, (e) => setError(e instanceof ApiError && e.status === 404 ? "服务器还没有声音设计，更新后会显示。" : (e as Error).message));
  }, [days, role]);
  useEffect(load, [load]);
  if (role !== "super") return null;
  const items: [string, string, string?][] = u
    ? [
        ["订单", num(u.orders)],
        ["成功", num(u.ready)],
        ["没拆开", num(u.partial)],
        ["失败", num(u.failed)],
        ["待核对", num(u.review), u.review ? "is-warn" : ""],
        ["实扣积分", creditsShort(u.chargedMicros)],
        ["退回积分", creditsShort(u.refundedMicros)],
        ...(cost ? ([["接口成本（约）", yuanE6(u.costYuanE6)]] as [string, string][]) : []),
      ]
    : [];
  return (
    <Card
      title={title}
      className="snd snd-usage"
      actions={
        <>
          {links && (
            <button type="button" className="adm-linkbtn" onClick={() => goSub("sound", "orders", u?.review ? ["review"] : [])}>
              {u?.review ? "去核对" : "看订单"} <ArrowRight />
            </button>
          )}
          <Seg<"7" | "30" | "90">
            size="sm"
            aria-label="用量天数"
            value={days}
            onChange={setDays}
            options={[
              { value: "7", label: "近 7 天" },
              { value: "30", label: "近 30 天" },
              { value: "90", label: "近 90 天" },
            ]}
          />
        </>
      }
    >
      {error ? (
        <p className="snd-note">{error}</p>
      ) : !u ? (
        <p className="snd-note">正在读取…</p>
      ) : (
        <dl>
          {u.truncated && <p className="snd-note snd-usage__cut">订单太多，只统计了最近一部分</p>}
          {items.map(([k, v, c]) => (
            <div key={k} className={c}>
              <dt>{k}</dt>
              <dd>{v}</dd>
            </div>
          ))}
        </dl>
      )}
    </Card>
  );
}
