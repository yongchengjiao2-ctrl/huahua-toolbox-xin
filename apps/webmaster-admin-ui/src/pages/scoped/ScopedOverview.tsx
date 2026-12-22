/* 岗位账号的总览：旧版 loadOpsOverview 在非站长时只显示运营看板（ops-board，后端按岗位过滤卡片）。
 * 每张卡可展开明细：搜索、每页 20 条、每行按 Action 跳到对应页面（与旧版 rowLabels / act 相同） */
import { useCallback, useEffect, useMemo, useState } from "react";
import { ArrowLeft, ArrowRight, ClipboardList, RefreshCw } from "lucide-react";
import { Button, Card, Chip, EmptyState, SearchInput } from "@hh/ui";
import { api } from "@/api/endpoints";
import type { OpsBoardResponse, OpsCard, OpsRow } from "@/api/types";
import { PageHeader } from "@/components/PageHeader";
import { roleName } from "@/components/kit";
import { legacyUrl } from "@/nav";
import { bjDate, fmtTime, yuan } from "@/lib/format";
import { useAuth } from "@/store/auth";
import { useApp } from "@/store/app";

const ROW_LABEL: Record<string, string> = {
  user: "查看用户",
  review: "核实订单",
  cash: "核对流水",
  support: "进入会话",
  announcements: "查看公告",
  cutProgress: "查看进度",
  cutBilling: "进入对账",
  businessReport: "财务报表",
  configRelease: "配置发布",
  website: "版本管理",
};
const TERMS: Record<string, string> = {
  failed: "失败", timed_out: "超时", interrupted: "中断", expired: "过期", confirmed: "待执行", running: "执行中", queued: "排队中", ready: "待应用",
  applied: "已应用", settled: "已结算", released: "已解冻", cancelled: "已取消", preview: "兼容预览", pilot: "灰度", pass: "验收", rollback: "撤回", full: "全量", stable: "正式版", beta: "测试版",
};
const text = (s: string) => s.split(" · ").map((x) => (Object.hasOwn(TERMS, x) ? TERMS[x] : x)).join(" · ");

export function ScopedOverview() {
  const role = useAuth((s) => s.role);
  const { go, goSub } = useApp();
  const [board, setBoard] = useState<OpsBoardResponse | null>(null);
  const [error, setError] = useState("");
  const [open, setOpen] = useState<OpsCard | null>(null);
  const load = useCallback(() => {
    api
      .opsBoard()
      .then((b) => {
        setBoard(b);
        setError("");
      })
      .catch((e) => setError((e as Error).message));
  }, []);
  useEffect(load, [load]);

  const act = (r: OpsRow) => {
    if (r.Action === "user") return go("users", r.ID);
    if (r.Action === "support") return goSub("support", "chat", [r.ID]);
    if (r.Action === "businessReport") {
      const day = bjDate(r.At);
      return goSub("report", "q", [day, day, r.Title]);
    }
    location.assign(legacyUrl(r.Action));
  };
  const stamp = board ? fmtTime(board.at) : "";

  return (
    <div className="adm-page">
      <PageHeader
        title="总览"
        subtitle={`${roleName(role)}岗位 · 运营看板${stamp ? " · 北京时间 " + stamp : ""}`}
        actions={
          <Button variant="secondary" icon={<RefreshCw />} onClick={load}>
            刷新
          </Button>
        }
      />
      {error ? (
        <Card padding="md">
          <EmptyState
            icon={<ClipboardList />}
            tone="danger"
            title="看板读取失败"
            reason={`${error}。可能是网络中断或登录已过期，重试一次；仍失败请联系站长核对岗位。`}
            actions={
              <Button variant="secondary" icon={<RefreshCw />} onClick={load}>
                重试
              </Button>
            }
          />
        </Card>
      ) : !board ? (
        <p className="hh-muted">正在读取运营数据…</p>
      ) : open ? (
        <Details card={open} stamp={stamp} onBack={() => setOpen(null)} onAct={act} />
      ) : board.cards.length === 0 ? (
        <Card padding="md">
          <EmptyState icon={<ClipboardList />} title="这个岗位没有可看的看板卡片" reason="运营看板按岗位过滤，当前岗位没有对应的数据。左侧菜单里是这个岗位能处理的页面。" actions={<Button variant="secondary" onClick={load}>刷新</Button>} />
        </Card>
      ) : (
        <>
          {["待办与异常", "业务动态"].map((g, gi) => {
            const cards = board.cards.filter((c) => (gi === 0 ? c.Todo : !c.Todo));
            if (!cards.length) return null;
            return (
              <section key={g}>
                <h2 className="u6-h2">{g}</h2>
                <div className="u6-opsgrid">
                  {cards.map((c) => (
                    <button key={c.Key} type="button" className={"u6-ops" + (c.Todo && c.Total ? " is-due" : "")} onClick={() => setOpen(c)}>
                      <span>{c.Title}</span>
                      <b>{c.Key === "cash" ? yuan(c.Fen, true) : c.Total}</b>
                      <small>{c.Period}</small>
                      <ArrowRight />
                    </button>
                  ))}
                </div>
              </section>
            );
          })}
        </>
      )}
    </div>
  );
}

function Details({ card, stamp, onBack, onAct }: { card: OpsCard; stamp: string; onBack: () => void; onAct: (r: OpsRow) => void }) {
  const [kw, setKw] = useState("");
  const [page, setPage] = useState(0);
  const rows = useMemo(() => {
    const k = kw.trim().toLowerCase();
    return card.Rows.filter((r) => [r.Title, r.ID, r.Detail, text(r.Detail)].join(" ").toLowerCase().includes(k));
  }, [card, kw]);
  const part = rows.slice(page * 20, page * 20 + 20);
  return (
    <Card
      padding="md"
      title={`${card.Title} · ${card.Total} 条${card.Fen ? " · " + yuan(card.Fen, true) : ""}`}
      subtitle={`${card.Period} · ${stamp}`}
      actions={
        <Button variant="ghost" icon={<ArrowLeft />} onClick={onBack}>
          返回总览
        </Button>
      }
    >
      <SearchInput
        value={kw}
        onChange={(v) => {
          setKw(v);
          setPage(0);
        }}
        placeholder="在当前明细中查找名称、编号或状态"
        aria-label="筛选明细"
      />
      <div className="u6-opsrows">
        {part.length === 0 ? (
          <p className="hh-muted">没有匹配记录。</p>
        ) : (
          part.map((r, i) => (
            <div key={r.ID + i} className="u6-opsrow">
              <div>
                <b>
                  {r.Title} {r.Fen ? yuan(r.Fen, true) : ""}
                </b>
                <p>{text(r.Detail)}</p>
                <small>
                  {fmtTime(r.At)} · {r.ID}
                </small>
              </div>
              <Button size="sm" variant="secondary" onClick={() => onAct(r)}>
                {ROW_LABEL[r.Action] || "查看"}
              </Button>
            </div>
          ))
        )}
      </div>
      <div className="adm-pager">
        <Button size="sm" variant="ghost" disabled={!page} onClick={() => setPage(page - 1)}>
          上一页
        </Button>
        <Chip size="sm">
          匹配 {rows.length} 条 · 第 {page + 1} 页
        </Chip>
        <Button size="sm" variant="ghost" disabled={(page + 1) * 20 >= rows.length} onClick={() => setPage(page + 1)}>
          下一页
        </Button>
      </div>
    </Card>
  );
}
