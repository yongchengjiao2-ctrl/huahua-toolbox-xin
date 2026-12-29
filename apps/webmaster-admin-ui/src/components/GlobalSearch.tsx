import { useEffect, useMemo, useState } from "react";
import { Hash, LayoutGrid, ReceiptText, User } from "lucide-react";
import { Avatar, CommandPalette, type CommandItem } from "@hh/ui";
import { api } from "@/api/endpoints";
import type { FinanceRow } from "@/api/types";
import { channelName, yuan } from "@/lib/format";
import { displayName, useApp } from "@/store/app";
import { MIGRATED } from "@/access";
import { PAGES } from "@/nav";

const STATUS: Record<string, string> = { credited: "已到账", pending_review: "待核实", pending: "待支付", created: "待支付", cancelled: "已取消" };

/** Ctrl K：用户（用户名、昵称、ID、邮箱）本地过滤；订单号、任务号走接口
 *  - 订单号：/webmaster/recharge/finance?number=（匹配订单 ID、商户单号、交易号、流水号）
 *  - 任务号 / 订单号归属：/webmaster/users/workspace?lookup=
 */
export function GlobalSearch() {
  const { searchOpen, setSearchOpen, users, loadUsers, go } = useApp();
  const [q, setQ] = useState("");
  const [orders, setOrders] = useState<FinanceRow[]>([]);
  const [owners, setOwners] = useState<{ q: string; ids: string[]; unlinked: boolean } | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (searchOpen) loadUsers().catch(() => undefined);
  }, [searchOpen, loadUsers]);

  const term = q.trim();
  useEffect(() => {
    setOrders([]);
    setOwners(null);
    if (term.length < 4) return;
    let live = true;
    setBusy(true);
    const t = setTimeout(async () => {
      const [f, l] = await Promise.allSettled([api.finance({ number: term, kind: "orders" }), api.lookup(term)]);
      if (!live) return;
      if (f.status === "fulfilled") setOrders(f.value.Rows.slice(0, 5));
      if (l.status === "fulfilled") setOwners({ q: term, ids: Object.keys(l.value.owners), unlinked: l.value.unlinked });
      setBusy(false);
    }, 250);
    return () => {
      live = false;
      clearTimeout(t);
    };
  }, [term]);

  const items = useMemo<CommandItem[]>(() => {
    const s = term.toLowerCase();
    const byId = new Map((users || []).map((u) => [u.id, u]));
    const out: CommandItem[] = [];
    const pages = PAGES.filter((p) => !s || [p.label, p.subtitle, ...(p.keywords || [])].join(" ").toLowerCase().includes(s));
    const userHits = s
      ? (users || []).filter((u) => [u.username, u.displayName, u.id, u.email, u.lastIp].join(" ").toLowerCase().includes(s)).slice(0, 8)
      : [];
    for (const u of userHits)
      out.push({
        key: "u:" + u.id,
        group: "用户",
        icon: <Avatar name={displayName(u)} size={22} />,
        label: (
          <span className="adm-cmd-user">
            {displayName(u)} <small>@{u.username}</small>
          </span>
        ),
        text: displayName(u),
        hint: <span className="hh-mono">{u.tierName}</span>,
        onSelect: () => go("users", u.id),
      });
    for (const o of orders) {
      const u = byId.get(o.UserID);
      out.push({
        key: "o:" + o.OrderID,
        group: "订单",
        icon: <ReceiptText />,
        label: (
          <span className="adm-cmd-user">
            <span className="hh-mono">{o.Merchant || o.OrderID}</span> <small>{o.Product}</small>
          </span>
        ),
        text: o.Merchant,
        hint: `${displayName(u) || o.UserID} · ${yuan(o.AmountFen, true)} · ${STATUS[o.Status] || o.Status} · ${channelName(o.Channel)}`,
        onSelect: () => go("users", o.UserID, "orders"),
      });
    }
    if (owners && owners.q === term) {
      const known = new Set([...userHits.map((u) => u.id), ...orders.map((o) => o.UserID)]);
      for (const id of owners.ids.filter((x) => !known.has(x))) {
        const u = byId.get(id);
        out.push({
          key: "t:" + id,
          group: "编号关联",
          icon: <Hash />,
          label: (
            <span className="adm-cmd-user">
              编号 <span className="hh-mono">{term}</span> 属于 {displayName(u) || id}
            </span>
          ),
          text: term,
          hint: "订单或任务号",
          onSelect: () => go("users", id, "tasks"),
        });
      }
    }
    for (const p of pages.slice(0, s ? 5 : PAGES.length))
      out.push({ key: "p:" + p.key, group: "页面", icon: <p.icon />, label: p.label, hint: MIGRATED.has(p.key) ? p.subtitle : "迁移中 · 暂用旧版", onSelect: () => go(p.key) });
    if (!s && !userHits.length) out.unshift({ key: "u:all", group: "用户", icon: <User />, label: "查看全部用户", hint: `${users?.length ?? "…"} 人`, onSelect: () => go("users") });
    return out;
  }, [term, users, orders, owners, go]);

  return (
    <CommandPalette
      open={searchOpen}
      onOpenChange={(o) => {
        setSearchOpen(o);
        if (!o) setQ("");
      }}
      filter={false}
      query={q}
      onQueryChange={setQ}
      items={items}
      placeholder="搜索用户名、昵称、用户 ID、邮箱、订单号或任务号…"
      emptyHint={
        busy ? (
          "正在查找订单和任务…"
        ) : owners?.unlinked ? (
          `编号「${term}」有记录，但没有关联到有效用户。可以到旧版「积分流水」按编号核对。`
        ) : (
          <>
            没有找到「{term}」。用户可按用户名、昵称、ID（usr_ 开头）或邮箱搜；订单请输入完整的商户单号（HHM 开头）或订单 ID（ord_ 开头），至少 4 个字符。
            <span className="adm-cmd-tip">
              <LayoutGrid /> 也可以输入页面名，例如「账本」
            </span>
          </>
        )
      }
    />
  );
}
