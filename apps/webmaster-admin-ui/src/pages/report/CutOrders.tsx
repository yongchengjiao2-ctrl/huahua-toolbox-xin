/* 剪辑消费订单抽屉：照搬旧版 user-workspace.js mountCutOrders。GET webmaster/cut-orders?userId=&id=&page= */
import { featureName } from "@/lib/features";
import { useCallback, useEffect, useState, type FormEvent } from "react";
import { ArrowLeft, Search } from "lucide-react";
import { Button, Drawer, Input } from "@hh/ui";
import { request } from "@/api/client";
import { KV } from "@/components/kit";
import { fmtTime } from "@/lib/format";

/* eslint-disable @typescript-eslint/no-explicit-any */
const pts = (n: number) => (n / 1e6).toLocaleString("zh-CN", { maximumFractionDigits: 6 }) + " 积分";
const when = (t?: string) => (t ? fmtTime(t) : "未记录");
const STATES: Record<string, string> = {
  confirmed: "等待执行", queued: "排队", running: "执行中", step_started: "开始步骤", step_done: "步骤完成", retry: "重试", attempt_failed: "调用失败", ready: "等待应用", applied: "已应用",
  failed: "失败", cancelled: "取消", expired: "过期", timed_out: "超时", interrupted: "中断", released: "已解冻", settled: "已结算",
};
const MOVE: Record<string, string> = { reserve: "冻结", settle: "结算", refund: "解冻", points_refund: "结算后退分" };
const totals = (o: any) => `实扣 ${pts(o.bill.chargedMicros)} · 解冻 ${pts(o.bill.releasedMicros)} · 退分 ${pts(o.returned)} · 净消费 ${pts(o.bill.chargedMicros - o.returned)}`;

export function CutOrders({ open, onClose, userId = "", id = "" }: { open: boolean; onClose: () => void; userId?: string; id?: string }) {
  const [key, setKey] = useState(id);
  const [input, setInput] = useState(id);
  const [owner, setOwner] = useState(userId);
  const [page, setPage] = useState(1);
  const [data, setData] = useState<any>(null);
  const [err, setErr] = useState("");
  const load = useCallback(
    async (k: string, p: number, o: string) => {
      setErr("");
      setData(null);
      setInput(k);
      try {
        const d = await request<any>("/api/v1/webmaster/cut-orders?" + new URLSearchParams({ userId: k ? userId : o, id: k, page: String(p) }));
        if (k) setOwner(d.order?.userId || o);
        setData(d);
      } catch (e) {
        setErr((e as Error).message);
      }
    },
    [userId],
  );
  useEffect(() => {
    if (!open) return;
    setKey(id);
    setPage(1);
    setOwner(userId);
    load(id, 1, userId);
  }, [open, id, userId, load]);
  const go = (k: string, p = page) => {
    setKey(k);
    setPage(p);
    load(k, p, owner);
  };
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (input.trim()) go(input.trim(), 1);
  };
  return (
    <Drawer open={open} onClose={onClose} title="剪辑消费订单" description="按确认时的方案和价格查询" width={620}>
      <form className="u6-row" onSubmit={submit}>
        <Input aria-label="消费编号" placeholder="订单号、任务号或流水号" maxLength={128} value={input} onChange={(e) => setInput(e.target.value)} />
        <Button type="submit" variant="secondary" icon={<Search />}>
          查询
        </Button>
      </form>
      <div aria-live="polite" className="u6-mt">
        {err ? (
          <>
            <p className="adm-error">{err}</p>
            {owner && (
              <Button size="sm" variant="ghost" onClick={() => go("", 1)}>
                返回订单
              </Button>
            )}
          </>
        ) : !data ? (
          <p className="hh-muted">正在读取…</p>
        ) : key ? (
          <Detail d={data} back={() => go("", 1)} />
        ) : (
          <>
            <h3 className="u6-h3">剪辑消费订单 · {data.total} 笔</h3>
            <p className="hh-muted">用户 {owner || "未指定"}</p>
            <b>
              实扣 {pts(data.charged)} · 退分 {pts(data.returned)} · 净消费 {pts(data.net)}
            </b>
            {(data.rows || []).map((o: any) => (
              <button key={o.orderId} type="button" className="u6-orderlink" onClick={() => go(o.orderId, page)}>
                <b>
                  {data.names?.[o.hash] || o.featureId} · 确认价 {pts(o.price)} · {STATES[o.bill.outcome] || "待结算"}
                </b>
                <time>{when(o.at)}</time>
                <span>{totals(o)}</span>
                <span>
                  订单 {o.orderId} · 任务 {o.taskId} →
                </span>
              </button>
            ))}
            <div className="adm-pager">
              {page > 1 && (
                <Button size="sm" variant="ghost" onClick={() => go("", page - 1)}>
                  上一页
                </Button>
              )}
              {page * 20 < data.total && (
                <Button size="sm" variant="ghost" onClick={() => go("", page + 1)}>
                  下一页
                </Button>
              )}
            </div>
          </>
        )}
      </div>
    </Drawer>
  );
}

function Detail({ d, back }: { d: any; back: () => void }) {
  const { order: o, snapshot: s, events = [], calls = [] } = d;
  return (
    <div className="u6-orderdetail">
      <Button size="sm" variant="ghost" icon={<ArrowLeft />} onClick={back}>
        该用户消费订单
      </Button>
      <h3 className="u6-h3">
        {s?.name || o.featureId} · 确认价 {pts(o.price)}
      </h3>
      <b>{totals(o)}</b>
      <KV
        rows={[
          ["用户", o.userId],
          ["消费订单号", o.orderId],
          ["任务号", o.taskId],
          ["确认于", when(o.at)],
          ["记账", o.bill.ledgerId ? when(o.bill.at) + " 完成记账" : "待结算"],
        ]}
      />
      <h4 className="adm-subtitle">任务时间线</h4>
      {events.length
        ? events.map((e: any, i: number) => (
            <article key={i} className="u6-card2">
              <header>
                <b>
                  {STATES[e.phase] || e.phase} · {featureName(e.step || e.featureId)}
                </b>
                <time>{when(e.at)}</time>
              </header>
              累计 {e.elapsedMs} 毫秒 · 重试 {e.retries} 次{e.total ? ` · ${e.done}/${e.total} 步` : ""} {e.error || ""}
            </article>
          ))
        : <p className="hh-muted">暂无事件</p>}
      <h4 className="adm-subtitle">实际调用 · {calls.length} 次</h4>
      {calls.length
        ? calls.map((a: any) => (
            <article key={a.number} className="u6-card2">
              <header>
                <b>
                  #{a.number} · {a.step} · {a.model}
                </b>
                <time>{when(a.start)}</time>
              </header>
              <KV
                rows={[
                  ["渠道与路由", (a.channel || "独立路由") + " · " + a.route],
                  ["供应商", a.supplier || "未记录"],
                  ["供应商回执", a.receipt || "未记录"],
                  ["回报模型", a.reported || "未记录"],
                  ["调用结果", (a.http ? "HTTP " + a.http + " · " : "") + a.status],
                  ["结束于", when(a.end)],
                ]}
              />
            </article>
          ))
        : <p className="hh-muted">尚无调用</p>}
      <h4 className="adm-subtitle">积分流水与退款</h4>
      {o.movements?.length
        ? o.movements.map((m: any) => (
            <article key={m.id} className="u6-card2">
              <header>
                <b>{MOVE[m.type]}</b>
                <time>{when(m.at)}</time>
              </header>
              <KV rows={[["流水号", m.id], ...(m.source ? [["冲正来源", m.source] as [string, string]] : []), ["变动", `可用 ${pts(m.available)} · 冻结 ${pts(m.reserved)}`]]} />
            </article>
          ))
        : <p className="hh-muted">未找到流水</p>}
      <h4 className="adm-subtitle">发布配置快照</h4>
      <KV rows={[["配置哈希", o.hash || "未记录"]]} />
      {s ? (
        <>
          <KV
            rows={[
              ["发布版本", String(s.revision)],
              ["报价号", s.quoteId],
              ["原方案", (s.plan.name || s.plan.id) + " · " + s.plan.id + " v" + s.plan.version],
            ]}
          />
          {s.steps.map((v: any, i: number) => (
            <article key={i} className="u6-card2">
              <header>
                <b>
                  {v.step} · {v.feature}
                </b>
              </header>
              <KV
                rows={[
                  ["原单价", pts(v.rate) + " / " + v.unit],
                  ["用量与计价", v.quantity / 1e6 + " " + v.unit + " · " + pts(v.final) + " · 规则版本 " + v.ruleRevision],
                  ["原模型与路由", v.model + " · " + v.route],
                  ["原渠道", v.channel || "独立路由"],
                  ["Skill", v.skills.map((k: any) => k.id + " v" + k.version).join("、")],
                ]}
              />
            </article>
          ))}
        </>
      ) : (
        <p className="hh-muted">原快照缺失或校验未通过，无法还原原始配置。</p>
      )}
    </div>
  );
}
