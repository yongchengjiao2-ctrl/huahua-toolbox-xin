import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import {
  AlertTriangle, CheckCircle2, Coins, CreditCard, ExternalLink, FlaskConical, Hourglass, Landmark,
  MessageCircle, PackageOpen, QrCode, RefreshCw, RotateCcw, XCircle,
} from "lucide-react";
import { Button, Card, Chip, Drawer, EmptyState, Seg, Steps } from "@hh/ui";
import { api, type CloudMembership, type CloudOrder, type CloudOrderReply, type CloudProduct, type CloudProvider } from "@/lib/api";
import { refreshAccountBalance, useAccountBalance } from "@/lib/balance";
import { fmtPts, useCut } from "@/lib/store";
import { RECHARGE_EVENT, type RechargeDetail } from "./TopBar";
import { contactAdmin, openAdmin, useSiteAdmin } from "./nextSteps";

const SOURCES: Record<string, string> = {
  topbar: "顶栏充值",
  credits: "积分与账号",
  membership: "开通会员",
  sound: "AI 声音设计",
  chat: "对话",
  rough: "智能粗剪",
  generate: "云端生成",
};

/** 渠道显示名：只用于云端已返回的渠道；没登记的用云端给的名字 */
const CHANNEL_NAMES: Record<string, string> = {
  wechat_native: "微信支付",
  alipay: "支付宝",
  manual: "人工转账",
  local_sandbox: "测试支付",
};
const SCAN_HINT: Record<string, string> = {
  wechat_native: "打开手机微信「扫一扫」完成支付",
  alipay: "打开手机支付宝「扫一扫」完成支付",
  local_sandbox: "测试支付不产生真实扣款，点下方「沙盒支付」模拟到账",
};

type Channel = { id: string; label: string; hint: string };
type Filter = "all" | "membership" | "points_pack";
type Phase = "pick" | "pay";

const yuan = (fen: number) => (Number(fen || 0) / 100).toFixed(2);
const DONE = new Set(["credited"]);
const FAILED = new Set(["failed", "create_failed", "closed", "expired", "cancelled", "rejected"]);
const STATUS: Record<string, { label: string; tone: "success" | "warning" | "danger" | "info" | "neutral" }> = {
  pending: { label: "待支付", tone: "warning" },
  pending_review: { label: "待站长核实", tone: "warning" },
  credited: { label: "已到账", tone: "success" },
  rejected: { label: "已驳回", tone: "danger" },
  cancelled: { label: "已取消", tone: "neutral" },
  expired: { label: "已过期", tone: "danger" },
  closed: { label: "已关闭", tone: "danger" },
  failed: { label: "支付失败", tone: "danger" },
  create_failed: { label: "下单失败", tone: "danger" },
};
const statusOf = (s: string) => STATUS[s] || { label: s || "未知", tone: "neutral" as const };

/** 订单停在什么原因、下一步做什么 */
function failReason(o: CloudOrder): string {
  switch (o.status) {
    case "expired": return "订单超过有效期未支付，已自动失效。没有扣款，可以重新下单。";
    case "closed": return "订单已被关闭，没有入账。可以重新下单。";
    case "cancelled": return "订单已取消，没有入账。可以重新下单。";
    case "rejected": return `站长没有核实到这笔转账${o.rejectionReason ? `：${o.rejectionReason}` : ""}。如已付款，请带上订单号联系站长；也可以重新下单。`;
    case "create_failed": return `收款渠道没有生成支付码${o.lastError ? `：${o.lastError}` : ""}。请换一个收款方式重新下单。`;
    default: return `支付没有完成${o.lastError ? `：${o.lastError}` : ""}。可以重新下单，或换一个收款方式。`;
  }
}

/** 记住进行中的订单（按账号），关掉 Drawer 再打开能接着等到账 */
const keyOf = (uid: string) => `cut-recharge-order:${uid}`;
const newRequestId = () => Array.from(crypto.getRandomValues(new Uint32Array(4))).join("-");

/**
 * 就地充值：顶栏「充值」、各处余额不足、「开通会员」统一打开这里（监听 cut:recharge 并 preventDefault）。
 * 套餐、收款渠道、下单、查单都走剪辑引擎的转发接口（/api/cut/cloud/membership、/orders），
 * 价格和渠道以云端返回为准；流程与工具箱「充值与卡密兑换」一致：
 *   微信 / 支付宝：二维码或支付链接，轮询订单；人工转账：收款说明 →「我已转账，等待站长核实」；
 *   测试支付：沙盒入账。到账后刷新顶栏积分并提示「已到账 X 积分」。
 */
export function RechargeDrawer() {
  const [open, setOpen] = useState<RechargeDetail | null>(null);
  const cloud = useCut((s) => s.cloud);
  const uid = cloud.loggedIn ? cloud.user?.id || "" : "";
  const account = useAccountBalance();
  const admin = useSiteAdmin();
  const [refreshing, setRefreshing] = useState(false);

  const [catalog, setCatalog] = useState<CloudMembership | null>(null);
  const [loadErr, setLoadErr] = useState("");
  const [loading, setLoading] = useState(false);
  const [filter, setFilter] = useState<Filter>("all");
  const [productId, setProductId] = useState("");
  const [channelId, setChannelId] = useState("");

  const [phase, setPhase] = useState<Phase>("pick");
  const [reply, setReply] = useState<CloudOrderReply | null>(null);
  const [busy, setBusy] = useState("");
  const [err, setErr] = useState("");
  const [pollErr, setPollErr] = useState("");
  const requestId = useRef(new Map<string, string>());
  const announced = useRef("");

  useEffect(() => {
    const onRecharge = (e: Event) => {
      e.preventDefault();
      const d = (e as CustomEvent<RechargeDetail>).detail || { source: "topbar" };
      setOpen(d);
      setFilter(d.source === "membership" ? "membership" : "all");
      void refreshAccountBalance().catch(() => undefined);
    };
    window.addEventListener(RECHARGE_EVENT, onRecharge);
    return () => window.removeEventListener(RECHARGE_EVENT, onRecharge);
  }, []);

  const load = useCallback(async () => {
    setLoading(true);
    setLoadErr("");
    try {
      setCatalog(await api.cloudMembership());
    } catch (e) {
      setLoadErr((e as Error).message);
      void useCut.getState().loadCloud().catch(() => undefined);
    } finally {
      setLoading(false);
    }
  }, []);

  // 打开时读套餐和渠道；有未完成的订单就接着等
  useEffect(() => {
    if (!open || !uid) return;
    void load();
    const saved = localStorage.getItem(keyOf(uid));
    if (saved && !reply) {
      api.cloudOrderStatus(saved).then((r) => {
        if (FAILED.has(r.order.status) || DONE.has(r.order.status)) localStorage.removeItem(keyOf(uid));
        else { setReply(r); setPhase("pay"); }
      }, () => localStorage.removeItem(keyOf(uid)));
    }
  }, [open, uid]); // eslint-disable-line react-hooks/exhaustive-deps

  // 换账号：丢掉上一个账号的订单
  useEffect(() => { setReply(null); setPhase("pick"); setCatalog(null); }, [uid]);

  const scale = catalog?.scale || 1e6;
  const products = (catalog?.products || []).filter((p) => p.enabled !== false);
  const shown = filter === "all" ? products : products.filter((p) => p.kind === filter);
  const product = products.find((p) => p.id === productId);

  // 只列云端返回的、已配置并启用的渠道；人工转账要开关和联系方式都有；测试支付要云端开了测试开关
  const channels = useMemo<Channel[]>(() => {
    if (!catalog) return [];
    const list: Channel[] = [];
    for (const p of catalog.providers || ([] as CloudProvider[])) {
      if (!p.configured || !p.enabled) continue;
      if (p.id === "local_sandbox" && !catalog.sandboxEnabled) continue;
      list.push({
        id: p.id,
        label: CHANNEL_NAMES[p.id] || p.name || p.id,
        hint: p.id === "local_sandbox" ? "仅测试，不产生真实扣款" : p.checkoutMode === "redirect" ? "跳转收银台付款" : "扫码付款，自动到账",
      });
    }
    const rs = catalog.rechargeSettings;
    if (rs?.manualEnabled && rs.adminContact) list.push({ id: "manual", label: "人工转账", hint: "转账给站长，核实后到账" });
    // 测试支付放最后，避免误选
    return list.sort((a, b) => Number(a.id === "local_sandbox") - Number(b.id === "local_sandbox"));
  }, [catalog]);
  const channel = channels.find((c) => c.id === channelId) || channels[0];

  // 选中项失效时回到第一个
  useEffect(() => {
    if (shown.length && !shown.some((p) => p.id === productId)) setProductId(shown[0].id);
  }, [shown, productId]);

  const order = reply?.order;
  const settle = useCallback((r: CloudOrderReply) => {
    setReply(r);
    const o = r.order;
    if (DONE.has(o.status) || FAILED.has(o.status)) localStorage.removeItem(keyOf(uid));
    if (DONE.has(o.status) && announced.current !== o.id) {
      announced.current = o.id;
      const pts = (o.grantMicros || 0) / scale;
      useCut.getState().toast(pts > 0 ? `已到账 ${fmtPts(pts)} 积分` : `${o.productName} 已到账`, "ok");
      void refreshAccountBalance().catch(() => undefined);
    }
  }, [uid, scale]);

  // 轮询：扫码单每 3 秒让云端主动查单；人工单每 5 秒看一次核实结果；沙盒单只读状态
  useEffect(() => {
    if (!open || phase !== "pay" || !order || DONE.has(order.status) || FAILED.has(order.status)) return;
    if (order.provider === "manual" && order.status === "pending") return; // 用户还没申报，不用等
    const manual = order.provider === "manual";
    const sync = !manual && order.provider !== "local_sandbox";
    const t = window.setTimeout(async () => {
      try {
        const r = await api.cloudOrderStatus(order.id, sync);
        setPollErr(r.syncError ? `渠道查单：${r.syncError}` : "");
        // 云端还没把超时单标成过期时，本机按有效期判断
        if (r.order.status === "pending" && r.order.expiresAt && Date.parse(r.order.expiresAt) < Date.now()) r.order.status = "expired";
        settle({ ...reply, ...r, qrSvg: r.qrSvg || reply?.qrSvg, scanShortUrl: r.scanShortUrl || reply?.scanShortUrl });
      } catch (e) {
        setPollErr(`查单失败：${(e as Error).message}。稍后自动重试`);
        setReply((x) => (x ? { ...x } : x)); // 触发下一轮
      }
    }, manual ? 5000 : 3000);
    return () => window.clearTimeout(t);
  }, [open, phase, order, reply, settle]);

  async function refresh() {
    setRefreshing(true);
    try {
      await refreshAccountBalance();
      if (phase === "pick") await load();
      else if (order) settle(await api.cloudOrderStatus(order.id, order.provider !== "manual" && order.provider !== "local_sandbox"));
    } catch (e) {
      setErr((e as Error).message);
    } finally {
      setRefreshing(false);
    }
  }

  async function place() {
    if (!product || !channel || busy) return;
    setBusy("order");
    setErr("");
    const key = `${product.id}:${channel.id}`;
    const rid = requestId.current.get(key) || newRequestId();
    requestId.current.set(key, rid);
    try {
      const r = await api.cloudOrder({ productId: product.id, provider: channel.id, requestId: rid });
      requestId.current.delete(key);
      localStorage.setItem(keyOf(uid), r.order.id);
      setPollErr("");
      setReply(r);
      setPhase("pay");
    } catch (e) {
      setErr(`下单失败：${(e as Error).message}。没有扣款，可以换一个收款方式再试。`);
      void useCut.getState().loadCloud().catch(() => undefined);
    } finally {
      setBusy("");
    }
  }

  async function act(action: "report" | "cancel" | "confirm") {
    if (!order || busy) return;
    setBusy(action);
    setErr("");
    try {
      const r = await api.cloudOrderAction(order.id, action);
      settle({ ...reply, ...r });
    } catch (e) {
      const m = (e as Error).message;
      setErr(action === "confirm" ? `沙盒支付没有完成：${m}。测试支付只用于站长联调，没有扣款；请点「换个套餐或收款方式」改用其他收款方式。` : action === "report" ? `申报没有提交：${m}。请稍后再点一次。` : `取消没有成功：${m}`);
    } finally {
      setBusy("");
    }
  }

  function again() {
    setReply(null);
    setPhase("pick");
    setErr("");
    setPollErr("");
    if (uid) localStorage.removeItem(keyOf(uid));
    void load();
  }

  if (!open) return null;
  const balance = account.status === "ready" ? account.balance : undefined;
  const need = open.needMicros != null ? open.needMicros / 1e6 : undefined;
  const gap = need != null && balance != null ? Math.max(0, need - balance) : undefined;
  const done = !!order && DONE.has(order.status);
  const failed = !!order && FAILED.has(order.status);

  // ---------- 底部：唯一的提交操作用白色主按钮 ----------
  let submit: ReactNode = null;
  if (cloud.loggedIn && phase === "pick" && product && channel) {
    submit = (
      <Button variant="primary" icon={channel.id === "manual" ? <Landmark /> : channel.id === "local_sandbox" ? <FlaskConical /> : <CreditCard />}
        loading={busy === "order"} disabled={!!busy} onClick={() => void place()} data-testid="rc-place">
        {channel.id === "manual" ? `创建转账订单 · ¥${yuan(product.amountFen)}` : `${channel.label} · 支付 ¥${yuan(product.amountFen)}`}
      </Button>
    );
  } else if (order && phase === "pay") {
    if (done) submit = <Button variant="primary" icon={<CheckCircle2 />} onClick={() => { const back = open.source === "credits"; setOpen(null); again(); if (back) useCut.getState().openSettings("credits"); }}>完成</Button>;
    else if (failed) submit = <Button variant="primary" icon={<RotateCcw />} onClick={again}>重新下单</Button>;
    else if (order.provider === "manual" && order.status === "pending")
      submit = <Button variant="primary" icon={<Hourglass />} loading={busy === "report"} disabled={!!busy} onClick={() => void act("report")} data-testid="rc-report">我已转账，等待站长核实</Button>;
    // 与工具箱 RechargeCenter 一致：只在测试支付单、且云端测试支付开着时给「沙盒支付」；鉴权交给云端
    else if (order.provider === "local_sandbox" && order.status === "pending" && catalog?.sandboxEnabled)
      submit = <Button variant="primary" icon={<FlaskConical />} loading={busy === "confirm"} disabled={!!busy} onClick={() => void act("confirm")} data-testid="rc-sandbox">沙盒支付（模拟到账）</Button>;
    else if (order.status === "pending")
      submit = <Button variant="primary" icon={<RefreshCw />} loading={refreshing} onClick={() => void refresh()}>我已支付，立即查单</Button>;
  }

  const stepIndex = phase === "pick" ? 0 : done ? 3 : 1;
  return (
    <Drawer
      open
      width={460}
      onClose={() => {
        setOpen(null);
        // 从积分页进来的，关掉后回到积分页看新余额
        if (open.source === "credits") useCut.getState().openSettings("credits");
      }}
      eyebrow={SOURCES[open.source] || "充值"}
      title={open.source === "membership" ? "开通会员" : "充值积分"}
      description="积分只在任务成功后扣除，失败自动退回。"
      className="cut-recharge"
      footer={
        <>
          <Button variant="ghost" icon={<RefreshCw />} loading={refreshing && phase === "pick"} onClick={() => void refresh()}>
            {phase === "pick" ? "刷新" : "刷新状态"}
          </Button>
          {submit}
        </>
      }
    >
      <Card padding="sm" className="rc-wallet">
        <div className="rc-wallet__row">
          <span className="rc-wallet__ic"><Coins /></span>
          <div className="rc-wallet__main">
            <small>{cloud.loggedIn ? (cloud.user?.displayName || cloud.user?.username) + " · 当前余额" : "未登录花花工具箱"}</small>
            <b className="hh-mono-num" data-testid="rc-balance">{balance != null ? fmtPts(balance) : account.status === "offline" ? "离线" : account.status === "signedOut" ? "未登录" : "读取中"}</b>
            <span>积分</span>
          </div>
          {order && !done && !failed && <Chip tone="warning" dot>等待到账</Chip>}
          {done && <Chip tone="success" dot>已到账</Chip>}
        </div>
        {need != null && (
          <div className="rc-wallet__need">
            本次需要 <b className="hh-mono-num">{fmtPts(need)}</b> 积分
            {gap != null && (gap > 0 ? <>，还差 <b className="hh-mono-num rc-short">{fmtPts(gap)}</b> 积分</> : "，余额已够，可以回去继续")}
          </div>
        )}
      </Card>

      {!cloud.loggedIn ? (
        <EmptyState
          size="sm"
          icon={<PackageOpen />}
          title="登录后才能购买"
          reason="套餐和收款方式由花花云端提供，需要先同步花花工具箱账号。"
          actions={<Button size="sm" onClick={() => useCut.getState().setLoginOpen(true)}>登录花花工具箱</Button>}
        />
      ) : (
        <>
          <Steps current={stepIndex} items={[{ key: "pick", title: "选套餐" }, { key: "pay", title: "付款", error: failed }, { key: "done", title: "到账" }]} className="rc-steps" />
          {phase === "pick" ? (
            <PickStep
              loading={loading} loadErr={loadErr} catalog={catalog} shown={shown} products={products}
              filter={filter} setFilter={setFilter} productId={product?.id || ""} setProductId={setProductId}
              channels={channels} channelId={channel?.id || ""} setChannelId={setChannelId} admin={admin} retry={() => void load()}
            />
          ) : order ? (
            <PayStep reply={reply!} scale={scale} pollErr={pollErr} busy={busy} sandboxOff={!catalog?.sandboxEnabled}
              cancel={() => void act("cancel")} again={again} admin={admin} />
          ) : null}
          {err && <div className="rc-alert rc-alert--danger" role="alert"><AlertTriangle />{err}</div>}
        </>
      )}
    </Drawer>
  );
}

function PickStep(p: {
  loading: boolean; loadErr: string; catalog: CloudMembership | null; shown: CloudProduct[]; products: CloudProduct[];
  filter: Filter; setFilter: (f: Filter) => void; productId: string; setProductId: (id: string) => void;
  channels: Channel[]; channelId: string; setChannelId: (id: string) => void; admin: boolean | undefined; retry: () => void;
}) {
  if (p.loadErr) {
    return (
      <EmptyState size="sm" tone="danger" icon={<XCircle />} title="套餐读取失败" reason={`${p.loadErr}。检查网络或重新登录后再试。`}
        actions={<Button size="sm" icon={<RefreshCw />} onClick={p.retry}>重新读取</Button>} />
    );
  }
  if (!p.catalog) return <div className="rc-note">正在读取套餐和收款方式…</div>;
  const count = (k: string) => p.products.filter((x) => x.kind === k).length;
  return (
    <>
      <div className="rc-section">收款方式</div>
      {p.channels.length === 0 ? (
        <EmptyState size="sm" tone="warning" icon={<CreditCard />} title="站长还没有开启收款"
          reason={p.admin ? "后台「收款渠道」里还没有可用的渠道。开启人工转账或配置微信 / 支付宝后，这里会自动出现。" : "暂时无法在线购买。请联系站长开启收款，或请站长代为充值。"}
          actions={p.admin ? <Button size="sm" icon={<ExternalLink />} onClick={openAdmin}>去后台开启收款</Button>
            : <Button size="sm" icon={<MessageCircle />} onClick={() => contactAdmin("在线充值")}>联系站长</Button>} />
      ) : (
        <div className="rc-channels" role="radiogroup" aria-label="收款方式">
          {p.channels.map((c) => {
            const on = c.id === p.channelId;
            return (
              <button key={c.id} type="button" role="radio" aria-checked={on} className={`rc-channel${on ? " is-on" : ""}`} onClick={() => p.setChannelId(c.id)}>
                <span className="rc-channel__ic">{c.id === "manual" ? <Landmark /> : c.id === "local_sandbox" ? <FlaskConical /> : <QrCode />}</span>
                <span className="rc-channel__txt"><b>{c.label}</b><small>{c.hint}</small></span>
                {c.id === "local_sandbox" && <Chip size="sm" tone="info">测试</Chip>}
              </button>
            );
          })}
        </div>
      )}
      <div className="rc-section rc-section--row">
        <span>套餐</span>
        <Seg<Filter> size="sm" value={p.filter} onChange={p.setFilter} aria-label="套餐类型"
          options={[{ value: "all", label: "全部", count: p.products.length }, { value: "membership", label: "会员", count: count("membership") }, { value: "points_pack", label: "积分包", count: count("points_pack") }]} />
      </div>
      {p.shown.length === 0 ? (
        <EmptyState size="sm" icon={<PackageOpen />} title="这一类还没有上架套餐"
          reason={p.admin ? "在后台「价格中心」上架会员档位或积分包后，这里会自动出现。" : "站长还没有上架这一类套餐，可以看看其他分类，或联系站长。"}
          actions={p.admin ? <Button size="sm" icon={<ExternalLink />} onClick={openAdmin}>去后台上架</Button>
            : <Button size="sm" icon={<MessageCircle />} onClick={() => contactAdmin("购买积分套餐")}>联系站长</Button>} />
      ) : (
        <div className="rc-products" role="radiogroup" aria-label="套餐">
          {p.shown.map((x) => {
            const on = x.id === p.productId;
            return (
              <Card key={x.id} padding="sm" selected={on} className="rc-product" role="radio" aria-checked={on} tabIndex={0}
                onClick={() => p.setProductId(x.id)} onKeyDown={(e) => (e.key === "Enter" || e.key === " ") && p.setProductId(x.id)}>
                <div className="rc-product__head">
                  <b>{x.name}</b>
                  <span className="rc-product__price hh-mono-num"><small>¥</small>{yuan(x.amountFen)}</span>
                </div>
                <div className="rc-product__chips">
                  <Chip size="sm" tone={x.kind === "membership" ? "info" : "neutral"}>{x.kind === "membership" ? "会员" : "积分包"}</Chip>
                  {x.badge && <Chip size="sm" tone="accent">{x.badge}</Chip>}
                </div>
                <div className="rc-product__meta">
                  <span>到账 <b className="hh-mono-num">{x.points}</b>{x.bonusPoints ? <span className="rc-bonus"> + 赠 {x.bonusPoints}</span> : null} 积分</span>
                  <small>{x.durationDays ? `有效 ${x.durationDays} 天` : x.kind === "membership" ? "立即升级会员等级" : "永久有效"}</small>
                </div>
              </Card>
            );
          })}
        </div>
      )}
    </>
  );
}

function PayStep({ reply, scale, pollErr, busy, cancel, again, admin, sandboxOff }: {
  reply: CloudOrderReply; scale: number; pollErr: string; busy: string; cancel: () => void; again: () => void; admin: boolean | undefined; sandboxOff: boolean;
}) {
  const o = reply.order;
  const st = statusOf(o.status);
  const pts = (o.grantMicros || 0) / scale;
  const qr = reply.qrSvg || reply.scanTask?.qrSvg;
  const link = reply.scanShortUrl || reply.scanTask?.scanShortUrl || (o.payCodeUrl && /^https?:/.test(o.payCodeUrl) ? o.payCodeUrl : "");
  const head = (
    <Card padding="sm" className="rc-order">
      <div className="rc-order__row"><b>{o.productName}</b><Chip tone={st.tone} dot data-testid="rc-status">{st.label}</Chip></div>
      <div className="rc-order__kv">
        <span>订单号</span><code>{o.merchantOrderNo}</code>
        <span>金额</span><b className="hh-mono-num">¥{yuan(o.amountFen)}</b>
        <span>收款方式</span><span>{CHANNEL_NAMES[o.provider] || o.provider}</span>
        {pts > 0 && <><span>到账积分</span><span className="hh-mono-num">{fmtPts(pts)}</span></>}
      </div>
    </Card>
  );

  if (DONE.has(o.status)) {
    return (
      <>
        {head}
        <div className="rc-result rc-result--ok" role="status" data-testid="rc-credited">
          <CheckCircle2 />
          <div><b>{pts > 0 ? `已到账 ${fmtPts(pts)} 积分` : "已到账"}</b><small>顶栏积分已刷新，可以回去继续创作。</small></div>
        </div>
      </>
    );
  }
  if (FAILED.has(o.status)) {
    return (
      <>
        {head}
        <div className="rc-result rc-result--fail" role="alert">
          <XCircle />
          <div><b>{st.label}</b><small>{failReason(o)}</small></div>
        </div>
        {o.status === "rejected" && admin === false && (
          <Button size="sm" variant="ghost" icon={<MessageCircle />} onClick={() => contactAdmin(`核实订单 ${o.merchantOrderNo}`)}>联系站长</Button>
        )}
      </>
    );
  }

  if (o.provider === "manual") {
    const reported = o.status === "pending_review";
    return (
      <>
        {head}
        <div className="rc-manual">
          <div className="rc-section">收款说明</div>
          <ol>
            <li>按订单金额 <b className="hh-mono-num">¥{yuan(o.amountFen)}</b> 转账给站长，备注里写上订单号 <code>{o.merchantOrderNo}</code>。</li>
            <li>站长联系方式：<b>{o.adminContact || "见后台设置"}</b></li>
            <li>转账后点「我已转账，等待站长核实」。站长核实后自动到账，积分不会立即到账。</li>
          </ol>
        </div>
        {reported ? (
          <div className="rc-result rc-result--wait" role="status">
            <Hourglass />
            <div><b>已申报，等待站长核实</b><small>核实后这里和顶栏会自动刷新。可以先关掉，回来再看。</small></div>
          </div>
        ) : (
          <Button size="sm" variant="ghost" loading={busy === "cancel"} disabled={!!busy} onClick={cancel}>取消订单</Button>
        )}
        {pollErr && <div className="rc-alert" role="status"><AlertTriangle />{pollErr}</div>}
      </>
    );
  }

  return (
    <>
      {head}
      <div className="rc-pay">
        {qr ? <img className="rc-pay__qr" alt="支付二维码" src={`data:image/svg+xml;charset=utf-8,${encodeURIComponent(qr)}`} /> : <div className="rc-pay__qr rc-pay__qr--empty"><QrCode /></div>}
        <div className="rc-pay__side">
          <b>{o.provider === "local_sandbox" && sandboxOff ? "站长已关闭测试支付，这笔测试订单无法完成，也不会扣款。请换个收款方式重新下单。" : SCAN_HINT[o.provider] || "扫码或打开支付链接完成支付"}</b>
          {o.expiresAt && <small>请在 {new Date(o.expiresAt).toLocaleTimeString("zh-CN", { hour: "2-digit", minute: "2-digit" })} 前完成，超时自动失效</small>}
          {link && o.provider !== "local_sandbox" && (
            <a className="rc-link" href={link} target="_blank" rel="noopener noreferrer"><ExternalLink size={14} />打开支付链接</a>
          )}
          <small className="rc-pay__wait"><RefreshCw size={12} />正在等待支付结果，到账后自动刷新</small>
        </div>
      </div>
      {pollErr && <div className="rc-alert" role="status"><AlertTriangle />{pollErr}</div>}
      <Button size="sm" variant="ghost" onClick={again}>换个套餐或收款方式</Button>
    </>
  );
}
