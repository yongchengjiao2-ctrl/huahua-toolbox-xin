import { useEffect, useMemo, useState } from "react";
import { AlertTriangle, Copy, Crown, RefreshCw, SearchX, UserX } from "lucide-react";
import { Avatar, Button, Card, Chip, DateRange, EmptyState, IconButton, SearchInput, Seg, Select, Table, useToast, type Column, type DateRangeValue } from "@hh/ui";
import { api } from "@/api/endpoints";
import type { BoardUser } from "@/api/types";
import { PageHeader } from "@/components/PageHeader";
import { UserDrawer } from "@/pages/UserDrawer";
import { bjDate, copy, fmtDay, fmtTime, relTime, surfaceName } from "@/lib/format";
import { displayName, isPaid, useApp } from "@/store/app";

/** 旧版 userFilterSeg 的七个条件，含义逐条照搬 filteredUsers() */
type Filter = "all" | "trial" | "paid" | "soon" | "expired" | "failed" | "disabled";
const FILTERS: { value: Filter; label: string; test: (u: BoardUser) => boolean }[] = [
  { value: "all", label: "全部", test: () => true },
  { value: "trial", label: "首月免费", test: (u) => u.tier === "trial" },
  { value: "paid", label: "付费会员", test: (u) => isPaid(u.tier) },
  { value: "soon", label: "7 天内到期", test: (u) => u.tier !== "admin" && u.daysLeft >= 0 && u.daysLeft <= 7 },
  { value: "expired", label: "已到期", test: (u) => u.tier === "expired" },
  { value: "failed", label: "登录失败", test: (u) => u.failCount > 0 },
  { value: "disabled", label: "已禁用", test: (u) => u.status !== "active" },
];
/** 会员档位人数卡 */
const TIERS = [
  { tier: "trial", label: "首月免费", tone: "neutral" },
  { tier: "pro_monthly", label: "月度会员", tone: "accent" },
  { tier: "pro_yearly", label: "年度会员", tone: "accent" },
  { tier: "studio_flagship", label: "团队旗舰", tone: "info" },
  { tier: "expired", label: "已到期", tone: "danger" },
] as const;

const PAGE_SIZE = 20;

export function tierChip(u: BoardUser) {
  const tone = u.tier === "admin" ? "info" : isPaid(u.tier) ? "success" : u.tier === "trial" ? "neutral" : "danger";
  return (
    <Chip tone={tone} size="sm">
      {u.tierName || u.tier}
    </Chip>
  );
}
/** 账号状态：revoked 来自旧版「强制下线」（action=revoke），与禁用一样需要「恢复账号」 */
export function statusChip(u: BoardUser) {
  const s = u.status === "active" ? { t: "正常", tone: "success" as const } : u.status === "revoked" ? { t: "已撤销登录", tone: "warning" as const } : { t: "已禁用", tone: "danger" as const };
  return (
    <Chip size="sm" dot tone={s.tone}>
      {s.t}
    </Chip>
  );
}
export function renewText(u: BoardUser) {
  if (u.tier === "admin") return { text: "站长账号不计到期", tone: "neutral" as const };
  if (!u.renewAt) return { text: "到期时间未记录", tone: "neutral" as const };
  const d = u.daysLeft;
  if (d < 0) return { text: `已过期 ${-d} 天`, tone: "danger" as const };
  return { text: `剩 ${d} 天`, tone: d <= 7 ? ("warning" as const) : ("success" as const) };
}

export function UsersPage() {
  const { users, loadUsers, userId, userTab, go } = useApp();
  const toast = useToast();
  const [error, setError] = useState("");
  const [filter, setFilter] = useState<Filter>("all");
  const [tier, setTier] = useState<string>("");
  const [kw, setKw] = useState("");
  const [owners, setOwners] = useState<{ kw: string; ids: Set<string>; note: string } | null>(null);
  const [surface, setSurface] = useState("");
  const [version, setVersion] = useState("");
  const [reg, setReg] = useState<DateRangeValue>({ start: "", end: "" });
  const [sort, setSort] = useState<"created" | "login" | "renew">("created");
  const [page, setPage] = useState(1);

  const refresh = () =>
    loadUsers(true)
      .then(() => setError(""))
      .catch((e) => setError((e as Error).message));
  useEffect(() => {
    loadUsers().catch((e) => setError((e as Error).message));
  }, [loadUsers]);

  // 订单号、任务号：与旧版 lookupNumber 相同，查到归属用户后并入搜索结果
  const term = kw.trim();
  useEffect(() => {
    setOwners(null);
    if (term.length < 4) return;
    let live = true;
    const t = setTimeout(() => {
      api
        .lookup(term)
        .then((r) => {
          if (!live) return;
          const ids = new Set(Object.keys(r.owners));
          setOwners({ kw: term, ids, note: ids.size ? `编号匹配 ${ids.size} 人` : r.unlinked ? "该编号有记录，但未关联有效用户" : "" });
        })
        .catch(() => live && setOwners({ kw: term, ids: new Set(), note: "编号查询失败，当前只匹配用户资料" }));
    }, 350);
    return () => {
      live = false;
      clearTimeout(t);
    };
  }, [term]);

  const all = users || [];
  const versions = useMemo(
    () => Array.from(new Set(all.map((u) => u.clientVersion).filter(Boolean) as string[])).sort((a, b) => b.localeCompare(a, undefined, { numeric: true })),
    [all],
  );
  const tierCount = (t: string) => all.filter((u) => u.tier === t).length;

  const list = useMemo(() => {
    const s = term.toLowerCase();
    const f = FILTERS.find((x) => x.value === filter)!;
    const out = all.filter((u) => {
      if (s && !owners?.ids.has(u.id) && ![u.username, u.displayName, u.id, u.email, u.lastIp].join(" ").toLowerCase().includes(s)) return false;
      if (!f.test(u)) return false;
      if (tier && u.tier !== tier) return false;
      if (surface === "none" && u.lastLoginAt) return false;
      if (surface && surface !== "none" && u.lastSurface !== surface) return false;
      if (version === "__none" && u.clientVersion) return false;
      if (version && version !== "__none" && u.clientVersion !== version) return false;
      if (reg.start && bjDate(u.createdAt) < reg.start) return false;
      if (reg.end && bjDate(u.createdAt) > reg.end) return false;
      return true;
    });
    const ts = (v?: string) => (v ? new Date(v).getTime() : 0);
    if (sort === "login") out.sort((a, b) => ts(b.lastLoginAt) - ts(a.lastLoginAt));
    else if (sort === "renew") out.sort((a, b) => ts(a.renewAt) - ts(b.renewAt));
    else out.sort((a, b) => ts(b.createdAt) - ts(a.createdAt));
    return out;
  }, [all, term, owners, filter, tier, surface, version, reg, sort]);
  useEffect(() => setPage(1), [term, filter, tier, surface, version, reg, sort]);
  const pages = Math.max(1, Math.ceil(list.length / PAGE_SIZE));
  const shown = list.slice((Math.min(page, pages) - 1) * PAGE_SIZE, Math.min(page, pages) * PAGE_SIZE);
  const latest = String(useApp.getState().dashboard?.kpis.latestReleaseVersion || "").replace(/^v/, "");
  const selected = userId ? all.find((u) => u.id === userId) : undefined;
  const filtered = !!(term || filter !== "all" || tier || surface || version || reg.start || reg.end);

  const cols: Column<BoardUser>[] = [
    {
      key: "user",
      title: "用户",
      render: (u) => (
        <span className="adm-user">
          <Avatar name={displayName(u)} size={32} />
          <span>
            {displayName(u)}
            <small>
              @{u.username}
              <IconButton
                className="adm-copy"
                size="sm"
                label={`复制用户 ID ${u.id}`}
                icon={<Copy />}
                onClick={(e) => {
                  e.stopPropagation();
                  copy(u.id);
                  toast.show({ tone: "success", title: "已复制用户 ID", description: u.id });
                }}
              />
            </small>
          </span>
        </span>
      ),
    },
    { key: "created", title: "注册时间", muted: true, render: (u) => <span title={fmtTime(u.createdAt)}>{fmtDay(u.createdAt)}</span> },
    {
      key: "version",
      title: "版本",
      render: (u) =>
        u.clientVersion ? (
          <Chip size="sm" mono tone={latest && u.clientVersion !== latest ? "warning" : "neutral"} title={latest && u.clientVersion !== latest ? "不是最新版" : undefined}>
            v{u.clientVersion}
          </Chip>
        ) : (
          <span className="hh-faint">未上报</span>
        ),
    },
    { key: "login", title: "最近登录", render: (u) => <span title={fmtTime(u.lastLoginAt)}>{relTime(u.lastLoginAt)}</span> },
    {
      key: "device",
      title: "设备 / 端",
      muted: true,
      render: (u) => (u.lastLoginAt ? [surfaceName(u.lastSurface), u.machines > 1 ? `${u.machines} 台电脑` : u.lastMachineId?.slice(0, 13)].filter(Boolean).join(" · ") : "从未登录"),
    },
    {
      key: "tier",
      title: "档位 · 到期",
      render: (u) => {
        const r = renewText(u);
        return (
          <span className="adm-tier">
            {tierChip(u)}
            {u.tier !== "admin" && (
              <span className={r.tone === "neutral" ? "hh-muted" : `hh-text--${r.tone}`} title={u.renewAt ? fmtTime(u.renewAt) : undefined}>
                {r.text}
              </span>
            )}
          </span>
        );
      },
    },
    {
      key: "status",
      title: "状态",
      render: (u) => (
        <span className="adm-tier">
          {statusChip(u)}
          {u.failCount > 0 && (
            <Chip size="sm" tone="warning" title={u.lastFailure || u.failures?.[0]?.reason}>
              失败 {u.failCount}
            </Chip>
          )}
        </span>
      ),
    },
  ];

  const paid = all.filter((u) => isPaid(u.tier)).length;
  return (
    <div className="adm-page">
      <PageHeader
        title="用户与会员"
        subtitle={
          users
            ? `共 ${all.length} 位 · 其中站长 ${all.filter((u) => u.tier === "admin").length} · 付费会员 ${paid} · 档位卡不含站长（与旧版会员管理一致）`
            : "正在读取用户…"
        }
        actions={
          <Button variant="secondary" icon={<RefreshCw />} onClick={refresh}>
            刷新
          </Button>
        }
      />
      <div className="adm-tiers" role="group" aria-label="会员档位人数，点击筛选">
        {TIERS.map((t) => (
          <button
            key={t.tier}
            type="button"
            className={"hh-card adm-tiercard" + (tier === t.tier ? " is-active" : "")}
            aria-pressed={tier === t.tier}
            onClick={() => {
              setTier(tier === t.tier ? "" : t.tier);
              setFilter("all");
            }}
          >
            <span className={`adm-tiercard__icon hh-tone--${t.tone}`}>{t.tier === "expired" ? <UserX /> : <Crown />}</span>
            <span className="adm-tiercard__label">{t.label}</span>
            <b className="adm-tiercard__num">{users ? tierCount(t.tier) : "…"}</b>
            <small>{users ? (tier === t.tier ? "已筛选 · 再点取消" : "人 · 点击筛选") : "正在读取"}</small>
          </button>
        ))}
      </div>
      <Card padding="none" className="adm-usercard">
        <div className="adm-toolbar">
          <SearchInput className="adm-toolbar__search" value={kw} onChange={setKw} placeholder="用户名、昵称、ID、邮箱、IP、订单号或任务号" aria-label="搜索用户或关联编号" />
          <div className="adm-scrollx">
          <Seg<Filter>
            size="sm"
            aria-label="用户筛选"
            value={filter}
            onChange={(v) => {
              setFilter(v);
              setTier("");
            }}
            options={FILTERS.map((f) => ({ value: f.value, label: f.label, count: f.value === "all" || !users ? undefined : all.filter(f.test).length || undefined }))}
          />
          </div>
          <div className="adm-toolbar__row">
            <Select
              size="sm"
              aria-label="按端筛选"
              value={surface}
              onChange={setSurface}
              options={[
                { value: "", label: "全部端" },
                { value: "desktop_app", label: "桌面端" },
                { value: "website", label: "网页端" },
                { value: "none", label: "从未登录" },
              ]}
            />
            <Select
              size="sm"
              aria-label="按版本筛选"
              value={version}
              onChange={setVersion}
              options={[{ value: "", label: "全部版本" }, ...versions.map((v) => ({ value: v, label: "v" + v })), { value: "__none", label: "未上报", description: "客户端检查更新时才会上报版本" }]}
            />
            <DateRange size="sm" aria-label="按注册时间筛选" value={reg.start ? reg : undefined} onChange={setReg} max={bjDate()} placeholder="注册时间：全部" />
            <Select
              size="sm"
              aria-label="排序"
              value={sort}
              onChange={(v) => setSort(v as typeof sort)}
              options={[
                { value: "created", label: "按注册时间" },
                { value: "login", label: "按最近登录" },
                { value: "renew", label: "按到期时间" },
              ]}
            />
            <span className="adm-toolbar__count" role="status">
              {owners?.kw === term && owners.note ? owners.note + " · " : ""}
              {list.length} / {all.length} 人
            </span>
            {filtered && (
              <Button
                size="sm"
                variant="ghost"
                onClick={() => {
                  setKw("");
                  setFilter("all");
                  setTier("");
                  setSurface("");
                  setVersion("");
                  setReg({ start: "", end: "" });
                }}
              >
                清除筛选
              </Button>
            )}
          </div>
        </div>
        {error ? (
          <EmptyState
            icon={<AlertTriangle />}
            tone="danger"
            title="用户列表读取失败"
            reason={`${error}。请重试；如果是权限问题，请确认当前是站长账号。`}
            actions={
              <Button variant="secondary" icon={<RefreshCw />} onClick={refresh}>
                重试
              </Button>
            }
          />
        ) : (
          <Table<BoardUser>
            aria-label="用户列表"
            columns={cols}
            rows={shown}
            rowKey={(u) => u.id}
            selectedKey={userId}
            loading={!users}
            minWidth={980}
            onRowClick={(u) => go("users", u.id)}
            empty={
              <EmptyState
                icon={<SearchX />}
                title={filtered ? "没有符合条件的用户" : "还没有用户注册"}
                reason={filtered ? "换个关键词，或清除筛选再看。订单号、任务号需要输入完整编号。" : "用户在官网用邮箱注册，或在客户端登录后，会出现在这里。"}
                actions={
                  filtered ? (
                    <Button
                      variant="secondary"
                      onClick={() => {
                        setKw("");
                        setFilter("all");
                        setTier("");
                        setSurface("");
                        setVersion("");
                        setReg({ start: "", end: "" });
                      }}
                    >
                      清除筛选
                    </Button>
                  ) : (
                    <Button variant="secondary" onClick={() => window.open("/website/", "_blank", "noopener")}>
                      打开官网注册页
                    </Button>
                  )
                }
              />
            }
          />
        )}
        {pages > 1 && (
          <div className="adm-pager">
            <Button size="sm" variant="ghost" disabled={page <= 1} onClick={() => setPage(page - 1)}>
              上一页
            </Button>
            <span aria-live="polite">
              {Math.min(page, pages)} / {pages}
            </span>
            <Button size="sm" variant="ghost" disabled={page >= pages} onClick={() => setPage(page + 1)}>
              下一页
            </Button>
          </div>
        )}
      </Card>
      {userId && users && (
        <UserDrawer
          key={userId}
          user={selected}
          userId={userId}
          initialTab={userTab}
          onClose={() => go("users")}
          onChanged={refresh}
        />
      )}
    </div>
  );
}
