import { useEffect, useState, type ReactNode } from "react";
import { ArrowUpRight, Ban, CalendarPlus, Copy, KeyRound, LogOut, ReceiptText, RotateCcw, UserRound } from "lucide-react";
import { Button, Card, Dialog, Drawer, EmptyState, Field, Tabs, Textarea, Timeline, useToast, type TimelineEvent } from "@hh/ui";
import { api } from "@/api/endpoints";
import type { AdminWallet, BoardUser, ConversationSummary, LedgerDetail, LoginDetail, OrderDetail, WorkspacePage } from "@/api/types";
import { copy, fmtTime, maskEmail, points, relTime, surfaceName, yuan } from "@/lib/format";
import { openConsole } from "@/lib/console";
import { WalletChangeDialog } from "@/components/WalletChangeDialog";
import { ResetPasswordDialog } from "@/components/ResetPasswordDialog";
import { displayName } from "@/store/app";
import { useAuth } from "@/store/auth";
import { legacyUrl } from "@/nav";
import { convHref } from "@/pages/support/links";
import { renewText, statusChip, tierChip } from "@/pages/Users";

type Tab = "profile" | "devices" | "orders" | "ledger" | "tasks" | "support";
const TABS: { value: Tab; label: string }[] = [
  { value: "profile", label: "资料" },
  { value: "devices", label: "设备与版本" },
  { value: "orders", label: "最近订单" },
  { value: "ledger", label: "积分流水" },
  { value: "tasks", label: "最近任务" },
  { value: "support", label: "客服记录" },
];
/** 旧版 user-workspace.js 的状态与流水类型名，原样沿用 */
const STATUS: Record<string, string> = {
  pending: "待处理",
  running: "运行中",
  succeeded: "成功",
  failed: "失败",
  cancelled: "已关闭",
  open: "待处理",
  in_progress: "跟进中",
  resolved: "已办结",
  waiting_admin: "待回复",
  replied: "已回复",
  fixed: "已修复",
  closed: "已归档",
};
const LEDGER: Record<string, string> = {
  reserve: "冻结",
  settle: "结算",
  refund: "退款",
  topup: "充值到账",
  redeem: "兑换",
  promotion: "活动赠分",
  membership_gift: "会员赠分",
  support_compensation: "客服补偿",
  adjustment: "积分调整",
  points_refund: "消费退分",
  order_reversal: "充值积分冲正",
  cash_refund: "人工现金退款登记",
  grant_sub: "会员赠送",
  admin_grant: "管理员发放",
  team_reserve: "团队冻结",
  team_settle: "团队结算",
  team_refund: "团队退款",
  team_recharge: "团队充值",
};

type Confirm = { kind: "revoke" | "disable" | "restore" | "grant" } | null;

export function UserDrawer({
  user,
  userId,
  initialTab,
  onClose,
  onChanged,
}: {
  user?: BoardUser;
  userId: string;
  initialTab?: string;
  onClose: () => void;
  onChanged: () => void;
}) {
  const toast = useToast();
  const [tab, setTab] = useState<Tab>(TABS.some((t) => t.value === initialTab) ? (initialTab as Tab) : "profile");
  const [wallet, setWallet] = useState<AdminWallet | null | undefined>(undefined);
  const [confirm, setConfirm] = useState<Confirm>(null);
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);
  const [adjust, setAdjust] = useState(false);
  const [reset, setReset] = useState(false);
  const isSuper = useAuth((s) => s.role) === "super";

  const loadWallet = () => {
    if (!user) return;
    api
      .wallet(user.id)
      .then((r) => setWallet(r.wallet))
      .catch(() => setWallet(null));
  };
  useEffect(loadWallet, [user]);

  if (!user)
    return (
      <Drawer open onClose={onClose} title="找不到这个用户">
        <EmptyState
          icon={<UserRound />}
          title="用户不存在或已被删除"
          reason={`编号 ${userId} 不在当前用户列表里。可能是地址里的 ID 不完整，或者列表还没刷新。`}
          actions={
            <Button variant="secondary" onClick={onClose}>
              返回用户列表
            </Button>
          }
        />
      </Drawer>
    );

  const isAdmin = user.tier === "admin" || user.role === "admin";
  const renew = renewText(user);
  const run = async () => {
    if (!confirm) return;
    setBusy(true);
    try {
      if (confirm.kind === "grant") {
        await api.grantMonth(user.id, note.trim());
        toast.show({ tone: "success", title: "已赠送 30 天会员", description: `${displayName(user)} 的到期时间已顺延` });
      } else {
        // 强制下线发 rotate_token：只让已登录的 token 失效，账号保持正常（总控裁定，旧版发的是 revoke）
        await api.userControl(user.id, confirm.kind === "revoke" ? "rotate_token" : confirm.kind);
        toast.show({ tone: "success", title: { revoke: "已强制下线", disable: "账号已禁用", restore: "账号已恢复" }[confirm.kind] });
      }
      setConfirm(null);
      setNote("");
      onChanged();
    } catch (e) {
      toast.show({ tone: "danger", title: "操作没有成功", description: (e as Error).message });
    } finally {
      setBusy(false);
    }
  };

  const footer = isAdmin ? (
    <span className="adm-drawer__note">站长账号不能在这里下线、禁用、重置密码或发放会员。</span>
  ) : (
    <>
      <Button variant="secondary" icon={<LogOut />} onClick={() => setConfirm({ kind: "revoke" })}>
        强制下线
      </Button>
      {isSuper && (
        <Button variant="secondary" icon={<KeyRound />} onClick={() => setReset(true)}>
          重置密码
        </Button>
      )}
      {user.status === "active" ? (
        <Button variant="danger" icon={<Ban />} onClick={() => setConfirm({ kind: "disable" })}>
          禁用
        </Button>
      ) : (
        <Button variant="secondary" icon={<RotateCcw />} onClick={() => setConfirm({ kind: "restore" })}>
          恢复账号
        </Button>
      )}
      <Button variant="secondary" icon={<CalendarPlus />} onClick={() => setConfirm({ kind: "grant" })}>
        手动发放会员
      </Button>
      <Button variant="ghost" icon={<ReceiptText />} onClick={() => openConsole("", user.id).catch((e) => toast.show({ tone: "danger", title: "消费明细没有打开", description: (e as Error).message }))}>
        消费明细
      </Button>
    </>
  );

  return (
    <>
      <Drawer
        open
        // 重置密码的弹窗在上层时，Esc 只归它处理，否则抽屉连同刚生成的临时密码一起关掉
        onClose={() => !reset && onClose()}
        width={600}
        className="adm-drawer"
        eyebrow={
          <span className="adm-idline">
            <span className="hh-mono">{user.id}</span>
            <button
              type="button"
              className="adm-linkbtn"
              onClick={() => {
                copy(user.id);
                toast.show({ tone: "success", title: "已复制用户 ID" });
              }}
            >
              <Copy /> 复制
            </button>
          </span>
        }
        title={displayName(user)}
        titleExtra={
          <span className="adm-tier">
            {tierChip(user)}
            {statusChip(user)}
          </span>
        }
        description={`@${user.username} · 注册于 ${fmtTime(user.createdAt)} · 最近登录 ${relTime(user.lastLoginAt)}`}
        footer={footer}
      >
        <div className="adm-drawer__summary">
          <Card inset padding="sm" title="会员档位与到期">
            <div className="adm-kv">
              <Kv k="档位">{tierChip(user)}</Kv>
              <Kv k="到期">
                {user.renewAt && !isAdmin ? (
                  <span className="adm-nowrap" title={user.renewEstimated ? "按注册时间预估（未开通付费会员）" : "会员到期 / 续费时间"}>
                    {fmtTime(user.renewAt).slice(0, 10)}
                    {user.renewEstimated && "（预估）"} <span className={renew.tone === "neutral" ? "hh-muted" : `hh-text--${renew.tone}`}>{renew.text}</span>
                  </span>
                ) : (
                  <span className="adm-nowrap">{isAdmin ? "站长不计到期" : renew.text}</span>
                )}
              </Kv>
              <Kv k="累计付费">¥{Number(user.paidTotalYuan || 0).toFixed(2)}</Kv>
            </div>
          </Card>
          <Card inset padding="sm" title="钱包" subtitle="两个积分桶分开记账" actions={<Button size="sm" variant="secondary" onClick={() => setAdjust(true)}>调整积分</Button>}>
            {wallet === undefined ? (
              <p className="hh-muted">正在读取钱包…</p>
            ) : wallet === null ? (
              <p className="hh-muted">钱包尚未建立：用户第一次充值或领取赠送积分时自动开户。</p>
            ) : (
              <div className="adm-buckets">
                <div className="adm-bucket">
                  <small>实付积分 · 剩余</small>
                  <b>{points(wallet.paidMicros)} 积分</b>
                  <span>
                    累计实收 {yuan(wallet.reconciliation?.receivedFen || 0, true)} · 已退 {yuan(wallet.reconciliation?.refundedFen || 0, true)}
                  </span>
                </div>
                <div className="adm-bucket is-gift">
                  <small>赠送积分 · 剩余</small>
                  <b>{points(wallet.giftMicros)} 积分</b>
                  <span>赠金 {yuan(wallet.giftFen, true)}</span>
                </div>
                <p className="adm-bucket__note">
                  实付＝来自已到账且有实收的订单（不含加赠）；赠送＝加赠、会员发放、注册与活动赠送。两者合计 {points(wallet.paidMicros + wallet.giftMicros + (wallet.unattributedMicros || 0))}，与钱包可用（会员桶 {points(wallet.subscriptionMicros)} + 充值桶 {points(wallet.topupMicros)}）一致。
                  {wallet.unattributedMicros ? ` 其中 ${points(wallet.unattributedMicros)} 积分是旧数据，无法区分来源。` : ""}
                </p>
                {wallet.reservedMicros > 0 && <p className="adm-bucket__frozen">冻结中 {points(wallet.reservedMicros)} 积分（任务进行中，结算或失败后释放）</p>}
              </div>
            )}
          </Card>
        </div>
        <Tabs<Tab> aria-label="用户详情" items={TABS} value={tab} onChange={setTab} />
        <div className="adm-drawer__panel" role="tabpanel">
          {tab === "profile" && <Profile u={user} />}
          {tab === "devices" && <Devices u={user} />}
          {tab === "orders" && <Records kind="orders" userId={user.id} />}
          {tab === "ledger" && <Records kind="ledger" userId={user.id} />}
          {tab === "tasks" && <Records kind="tasks" userId={user.id} />}
          {tab === "support" && <Conversations userId={user.id} />}
        </div>
      </Drawer>
      <WalletChangeDialog
        open={adjust}
        onClose={() => {
          setAdjust(false);
          loadWallet();
        }}
        userId={user.id}
        userLabel={`${displayName(user)} · @${user.username}`}
      />
      {reset && <ResetPasswordDialog userId={user.id} label={`${displayName(user)} · @${user.username}`} onClose={() => setReset(false)} onDone={onChanged} />}
      <Dialog
        open={!!confirm}
        onClose={() => !busy && setConfirm(null)}
        title={confirm && { revoke: "强制下线", disable: "禁用账号", restore: "恢复账号", grant: "手动发放会员" }[confirm.kind]}
        description={confirm && `@${user.username} · ${displayName(user)}`}
        footer={
          <>
            <Button variant="ghost" onClick={() => setConfirm(null)} disabled={busy}>
              取消
            </Button>
            <Button variant={confirm?.kind === "disable" ? "danger" : "primary"} loading={busy} onClick={run}>
              {confirm && { revoke: "确认下线", disable: "确认禁用", restore: "确认恢复", grant: "确认赠送 30 天" }[confirm.kind]}
            </Button>
          </>
        }
      >
        {confirm?.kind === "grant" ? (
          <>
            <p className="adm-dialog__text">赠送一个月会员（30 天），与旧版「手动发放 · 赠送一个月会员」相同。积分赠送、调整和退款在「积分账本」里操作。</p>
            <Field label="备注" extra="选填" hint="会写入审计记录">
              <Textarea value={note} onChange={(e) => setNote(e.target.value)} maxLength={200} showCount placeholder="例如：客服补偿 · 工单号" />
            </Field>
          </>
        ) : (
          <p className="adm-dialog__text">
            {confirm?.kind === "revoke" && "该用户在所有设备上的登录立即失效，需要重新登录。账号保持正常，可以马上再登录。余额和订单不受影响。"}
            {confirm?.kind === "disable" && "禁用后该用户无法登录，已登录的设备会被下线。之后需要在这里点「恢复账号」才能再次登录。余额和订单保留。"}
            {confirm?.kind === "restore" && "恢复后该用户可以重新登录（适用于已禁用和已撤销登录的账号）。"}
          </p>
        )}
      </Dialog>
    </>
  );
}

function Kv({ k, children }: { k: string; children: ReactNode }) {
  return (
    <div className="adm-kv__row">
      <span>{k}</span>
      <b>{children}</b>
    </div>
  );
}

function Profile({ u }: { u: BoardUser }) {
  const [mailOn, setMailOn] = useState<boolean>();
  useEffect(() => {
    api.siteInfo().then(
      (r) => setMailOn(!!r.passwordResetEnabled),
      () => undefined,
    );
  }, []);
  const recovery =
    u.role === "admin"
      ? "站长账号不能用邮箱找回"
      : !u.email
        ? "没有绑定邮箱，只能由站长重置"
        : u.status !== "active"
          ? "账号恢复后才能自己找回"
          : mailOn === false
            ? "还没开通邮件发送，只能由站长重置"
            : "可以用邮箱自己找回";
  return (
    <div className="adm-kv">
      <Kv k="用户 ID">
        <span className="hh-mono">{u.id}</span>
      </Kv>
      <Kv k="用户名">@{u.username}</Kv>
      <Kv k="昵称">{u.displayName || "未设置"}</Kv>
      <Kv k="邮箱">{u.email ? <span title="已验证">{maskEmail(u.email)} · 已验证</span> : "未绑定"}</Kv>
      <Kv k="忘记密码">{recovery}</Kv>
      <Kv k="注册时间">{fmtTime(u.createdAt)}</Kv>
      <Kv k="角色">{u.role === "admin" ? "站长" : "普通用户"}</Kv>
      <Kv k="登录次数">
        成功 {u.loginCount || 0} · 失败 {u.failCount || 0}
      </Kv>
      {u.failures?.length > 0 && (
        <>
          <h4 className="adm-subtitle">登录失败记录</h4>
          {u.failures.map((f, i) => (
            <Kv key={i} k={fmtTime(f.at)}>
              {f.reason} · {surfaceName(f.surface)} · {f.ip || "IP 未记录"}
            </Kv>
          ))}
        </>
      )}
    </div>
  );
}

function Devices({ u }: { u: BoardUser }) {
  return (
    <>
      <div className="adm-kv">
        <Kv k="客户端版本">{u.clientVersion ? `v${u.clientVersion} · ${relTime(u.clientVersionAt)}` : "未上报（客户端检查更新时自动记录）"}</Kv>
        <Kv k="最近登录">{u.lastLoginAt ? fmtTime(u.lastLoginAt) : "从未登录"}</Kv>
        <Kv k="登录端">{surfaceName(u.lastSurface)}</Kv>
        <Kv k="登录 IP">{u.lastIp || "未记录"}</Kv>
        <Kv k="机器码">{u.lastMachineId ? <span className="hh-mono">{u.lastMachineId}</span> : "未记录"}</Kv>
        <Kv k="设备数">{u.machines || 0} 台</Kv>
        {u.lastUserAgent && <Kv k="浏览器 / 客户端">{u.lastUserAgent}</Kv>}
      </div>
      <h4 className="adm-subtitle">登录记录</h4>
      <Records kind="logins" userId={u.id} />
    </>
  );
}

type RecordKind = "orders" | "ledger" | "tasks" | "logins";
interface Raw {
  key: string;
  kind: "success" | "warning" | "info" | "charge" | "refund";
  title: string;
  ref?: string;
  time: string;
  detail?: string;
}
function Records({ kind, userId }: { kind: RecordKind; userId: string }) {
  const [page, setPage] = useState(1);
  const [data, setData] = useState<WorkspacePage<Record<string, unknown>> | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    let live = true;
    setData(null);
    setError("");
    const load = { orders: api.orders, ledger: api.ledger, tasks: api.tasks, logins: api.logins }[kind] as (u: string, p: number) => Promise<WorkspacePage<Record<string, unknown>>>;
    load(userId, page)
      .then((d) => live && setData(d))
      .catch((e) => live && setError((e as Error).message));
    return () => {
      live = false;
    };
  }, [kind, userId, page]);

  if (error) return <p className="adm-error">读取失败：{error}</p>;
  if (!data) return <p className="hh-muted">正在读取…</p>;
  const { items, total, pageSize } = data.page;
  if (!items.length)
    return (
      <EmptyState
        size="sm"
        icon={<ReceiptText />}
        title={{ orders: "还没有充值订单", ledger: "还没有积分流水", tasks: "还没有任务记录", logins: "没有带用户 ID 的登录记录" }[kind]}
        reason={
          {
            orders: "用户在官网或客户端下单后会显示在这里，人工转账核实后状态变为已到账。",
            ledger: "充值到账、赠送、冻结、结算和退回都会逐笔记账。",
            tasks: "用户在花花剪辑或画布里发起 AI 任务后，这里会列出任务、渠道和模型。",
            logins: "登录记录只保留带用户 ID 的条目；用户下次登录后出现。",
          }[kind]
        }
        actions={
          kind === "tasks" ? (
            <Button size="sm" variant="ghost" iconRight={<ArrowUpRight />} onClick={() => location.assign(legacyUrl("cutProgress"))}>
              调用记录
            </Button>
          ) : (
            <Button size="sm" variant="ghost" iconRight={<ArrowUpRight />} onClick={() => location.assign(legacyUrl(kind === "orders" ? "plans" : "ledger"))}>
              旧版 · {kind === "orders" ? "充值管理" : "积分流水"}
            </Button>
          )
        }
      />
    );
  const raw: Raw[] = items.map((ev) => {
    const d = (data.details?.[ev.eventId] || {}) as Record<string, unknown>;
    const ok = ev.status === "succeeded";
    if (kind === "orders") {
      const o = d as OrderDetail;
      return {
        key: ev.eventId,
        kind: ok ? "success" : ev.status === "failed" ? "warning" : "info",
        title: `${ok ? "已到账" : STATUS[ev.status] || ev.status} · ${yuan(o.amountFen || 0, true)}`,
        ref: o.merchantOrderNo || ev.links.orderId || undefined,
        time: fmtTime(ev.occurredAt),
        detail: ev.links.orderId ? `订单 ID ${ev.links.orderId}` : undefined,
      };
    }
    if (kind === "ledger") {
      const l = d as LedgerDetail;
      const delta = l.deltaMicros || 0;
      const title = l.type === "grant_sub" && l.orderId ? "会员实收" : LEDGER[l.type || ""] || l.type || "流水";
      const parts = [`${delta >= 0 ? "+" : ""}${points(delta)} 积分`];
      if (l.receivedFen) parts.push(`实收 ${yuan(l.receivedFen, true)}`);
      if (l.giftMicros) parts.push(`其中赠送 ${points(l.giftMicros)}`);
      if (l.refundFen) parts.push(`退现金 ${yuan(l.refundFen, true)}`);
      if (l.before && l.after) parts.push(`余额 ${points(l.before.subscriptionMicros + l.before.topupMicros)} → ${points(l.after.subscriptionMicros + l.after.topupMicros)}`);
      return {
        key: ev.eventId,
        kind: l.type === "reserve" ? "charge" : /refund|reversal/.test(l.type || "") ? "refund" : delta < 0 ? "charge" : "success",
        title,
        ref: ev.links.ledgerId || undefined,
        time: fmtTime(ev.occurredAt),
        detail: parts.join(" · "),
      };
    }
    if (kind === "logins") {
      const l = d as LoginDetail;
      return {
        key: ev.eventId,
        kind: ok ? "info" : "warning",
        title: ok ? "登录成功" : `登录失败 · ${l.reason || "原因未记录"}`,
        time: fmtTime(ev.occurredAt),
        detail: [surfaceName(l.surface), l.ip, l.machineId].filter(Boolean).join(" · "),
      };
    }
    return {
      key: ev.eventId,
      kind: ok ? "success" : ev.status === "failed" ? "warning" : "info",
      title: STATUS[ev.status] || ev.status,
      ref: ev.links.taskId || undefined,
      time: fmtTime(ev.occurredAt),
      detail: [ev.links.channelId && "渠道 " + ev.links.channelId, ev.links.modelId && "模型 " + ev.links.modelId, ev.links.callId && "调用 " + ev.links.callId].filter(Boolean).join(" · "),
    };
  });
  const events: TimelineEvent[] = raw.map((r) => ({
    key: r.key,
    tone: r.kind === "charge" ? "accent" : r.kind === "refund" ? "danger" : r.kind,
    title: r.title,
    refs: r.ref ? [r.ref] : undefined,
    meta: [r.time, r.detail].filter(Boolean).join(" · "),
  }));
  const pages = Math.max(1, Math.ceil(total / pageSize));
  return (
    <>
      <Timeline events={events} />
      {pages > 1 && (
        <div className="adm-pager">
          <Button size="sm" variant="ghost" disabled={page <= 1} onClick={() => setPage(page - 1)}>
            上一页
          </Button>
          <span>
            {page} / {pages} · 共 {total} 条
          </span>
          <Button size="sm" variant="ghost" disabled={page >= pages} onClick={() => setPage(page + 1)}>
            下一页
          </Button>
        </div>
      )}
    </>
  );
}

const SOURCES = [
  { kind: "support/sessions" as const, label: "客服会话", hash: "support" },
  { kind: "bugs" as const, label: "Bug 反馈", hash: "bugs" },
  { kind: "contact/tickets" as const, label: "联系工单", hash: "contact" },
];
function Conversations({ userId }: { userId: string }) {
  const [rows, setRows] = useState<(ConversationSummary[] | string | null)[]>([null, null, null]);
  useEffect(() => {
    SOURCES.forEach((s, i) =>
      api
        .conversations(s.kind, userId)
        .then((r) => setRows((x) => x.map((v, j) => (j === i ? r.items || [] : v))))
        .catch((e) => setRows((x) => x.map((v, j) => (j === i ? (e as Error).message : v)))),
    );
  }, [userId]);
  return (
    <div className="adm-convs">
      {SOURCES.map((s, i) => {
        const r = rows[i];
        return (
          <section key={s.kind}>
            <h4 className="adm-subtitle">
              {s.label}
              <a href={legacyUrl(s.hash)}>去处理 →</a>
            </h4>
            {r === null ? (
              <p className="hh-muted">正在读取…</p>
            ) : typeof r === "string" ? (
              <p className="adm-error">读取失败：{r}</p>
            ) : r.length === 0 ? (
              <p className="hh-muted">这位用户没有{s.label}记录。</p>
            ) : (
              r.map((c) => (
                <a key={c.id} className="adm-conv" href={convHref(s.hash, c.id)}>
                  <b>{c.title || c.id}</b>
                  <span>
                    {STATUS[c.status || ""] || c.status || "状态未记录"} · {fmtTime(c.updatedAt)}
                  </span>
                </a>
              ))
            )}
          </section>
        );
      })}
    </div>
  );
}
