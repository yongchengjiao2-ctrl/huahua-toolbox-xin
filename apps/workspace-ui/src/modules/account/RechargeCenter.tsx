import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import {
  CheckCircle2,
  CreditCard,
  ExternalLink,
  FlaskConical,
  Gift,
  Globe,
  QrCode,
  ReceiptText,
  RefreshCw,
  Settings,
  Sparkles,
  Ticket,
  Users,
  Wallet,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg } from "@/core/api";
import { effectiveUserId, isAdmin } from "@/core/conn";
import { clsx, copyText, fmtPoints } from "@/core/format";
import { navigate, useRoute } from "@/core/router";
import { useSession } from "@/core/session";
import {
  Alert,
  Badge,
  Button,
  EmptyState,
  ErrorState,
  LoadingBlock,
  Page,
  PageHeader,
  Panel,
  Segmented,
  Select,
  Table,
  Input,
  toast,
  type Column,
} from "@/ui";
import { LicenseCard } from "@/features/account";
import {
  confirmSandboxOrder,
  createAndPayOrder,
  fen,
  FIVE_CHANNELS,
  isProviderReady,
  MANUAL_CHANNEL,
  manualOrderRequest,
  openOrderById,
  orderStatus,
  providerLabel,
  SANDBOX_CHANNEL,
  SUB_PAY_OPTIONS,
  syncOrderStatus,
  type MembershipState,
  type PaymentProvider,
  type RechargeOrder,
  type SubPayType,
  type TopupProduct,
} from "@/features/account/commerce";
import { openWebPortalEntry } from "@/features/account/portal";
import s from "./accountPages.module.css";

type ProductFilter = "all" | "membership" | "points_pack";
type OrderFilter = "pending_review" | "all" | "pending" | "credited" | "other";

export default function RechargeCenter({ tool }: ToolPageProps) {
  const membership = useSession((st) => st.membership) as MembershipState | null;
  const sub = useRoute((st) => st.sub);
  const highlightProductId = sub?.productId || "";

  const [loading, setLoading] = useState(!membership);
  const [refreshing, setRefreshing] = useState(false);
  const [error, setError] = useState<Error | null>(null);

  const [targetTeamId, setTargetTeamId] = useState<string>(() => sub?.teamId || "");
  const [selectedChannel, setSelectedChannel] = useState<string>("");
  const [subPayTypes, setSubPayTypes] = useState<Record<string, SubPayType>>({
    epay: "wxpay",
    zhifufm: "wechat",
  });
  const [productFilter, setProductFilter] = useState<ProductFilter>(() => (sub?.teamId ? "points_pack" : "all"));
  const [orderingId, setOrderingId] = useState<string | null>(null);

  const [redeemCode, setRedeemCode] = useState("");
  const [redeeming, setRedeeming] = useState(false);
  const [generatingCode, setGeneratingCode] = useState(false);

  const [orderFilter, setOrderFilter] = useState<OrderFilter>("all");
  const [confirmingOrderId, setConfirmingOrderId] = useState<string | null>(null);
  const [syncingOrderId, setSyncingOrderId] = useState<string | null>(null);

  useEffect(() => {
    if (sub?.teamId) {
      setTargetTeamId(sub.teamId);
      setProductFilter("points_pack");
    }
  }, [sub?.teamId]);

  const leaderTeams = useMemo(
    () => (membership?.teams || []).filter((t) => t.myRole === "leader" && t.status === "active"),
    [membership?.teams]
  );

  const reload = useCallback(async (silent = false) => {
    if (silent) setRefreshing(true);
    else setLoading(true);
    setError(null);
    try {
      await Promise.all([
        useSession.getState().refreshMembership(true),
        useSession.getState().refreshLicense({ silent: true }),
      ]);
    } catch (e) {
      setError(e instanceof Error ? e : new Error(String(e)));
    } finally {
      setLoading(false);
      setRefreshing(false);
    }
  }, []);

  useEffect(() => {
    reload(Boolean(useSession.getState().membership));
    const reconnect = () => void reload(true);
    window.addEventListener("online", reconnect);
    return () => window.removeEventListener("online", reconnect);
  }, [reload]);

  const providers = membership?.providers || [];
  const provMap = useMemo(() => new Map<string, PaymentProvider>(providers.map((p) => [p.id, p])), [providers]);
  const sandboxEnabled = Boolean(membership?.sandboxEnabled);

  const readyChannels = FIVE_CHANNELS.filter(c => isProviderReady(provMap.get(c.id)));
  const manualEnabled = !targetTeamId && membership?.rechargeSettings?.manualEnabled && membership.rechargeSettings.adminContact;
  if (manualEnabled) readyChannels.push(MANUAL_CHANNEL);
  if (sandboxEnabled) readyChannels.push(SANDBOX_CHANNEL);
  const activeChannel = readyChannels.find(c => c.id === selectedChannel)?.id || readyChannels[0]?.id || "";
  const subOptions = SUB_PAY_OPTIONS[activeChannel] || [];
  const activeSubPayType: SubPayType = subOptions.length > 0 ? subPayTypes[activeChannel] || subOptions[0].value : "";
  const scale = membership?.scale || 1000000;
  const totalMicros =
    (membership?.user?.subAvailableMicros || 0) + (membership?.user?.topupAvailableMicros || 0);

  const products = membership?.products || [];
  const filteredProducts = useMemo(() => {
    if (targetTeamId) return products.filter((p) => p.kind === "points_pack");
    if (productFilter === "all") return products;
    return products.filter((p) => p.kind === productFilter);
  }, [products, productFilter, targetTeamId]);

  const orders = membership?.orders || [];
  const filteredOrders = useMemo(() => {
    if (orderFilter === "all") return orders;
    if (orderFilter === "other") return orders.filter((o) => o.status !== "pending" && o.status !== "pending_review" && o.status !== "credited");
    return orders.filter((o) => o.status === orderFilter);
  }, [orders, orderFilter]);

  const [manualId, setManualId] = useState("");
  const [manualBusy, setManualBusy] = useState(false);
  const retry = useRef(new Map<string, string>());
  const currentManual = orders.find(o => o.id === manualId && o.provider === "manual");
  const changeManual = async (orderId: string, action: "report" | "cancel") => {
    if (manualBusy) return;
    setManualBusy(true);
    try {
      const order = await manualOrderRequest({orderId, action});
      setManualId(order.id);
      toast.success(orderStatus(order.status).label);
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      await reload(true);
      setManualBusy(false);
    }
  };
  const manualActions = (order: RechargeOrder) => order.status === "pending" ? (
    <div className="hh-row-wrap hh-gap-1">
      <Button size="sm" disabled={manualBusy} onClick={() => changeManual(order.id, "report")}>已付款，申报核实</Button>
      <Button size="sm" variant="ghost" disabled={manualBusy} onClick={() => changeManual(order.id, "cancel")}>取消订单</Button>
    </div>
  ) : null;

  const handleOrder = async (product: TopupProduct) => {
    if (!activeChannel || orderingId) return;
    setOrderingId(product.id);
    try {
      if (activeChannel === "manual") {
        const requestId = retry.current.get(product.id) || crypto.getRandomValues(new Uint32Array(4)).join("-");
        retry.current.set(product.id, requestId);
        const order = await manualOrderRequest({productId: product.id, requestId});
        retry.current.delete(product.id);
        setManualId(order.id);
        setOrderFilter("all");
        await reload(true);
        toast.success("已生成订单，请按订单金额联系管理员付款");
        return;
      }
      await createAndPayOrder(product.id, activeChannel, activeSubPayType || undefined, targetTeamId || undefined);
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setOrderingId(null);
    }
  };

  const handleRedeem = async (e?: FormEvent) => {
    e?.preventDefault();
    const code = redeemCode.trim();
    if (!code) {
      toast.warning("请输入充值卡密或会员兑换码");
      return;
    }
    setRedeeming(true);
    try {
      const res = await api.post<{ grantedMicros?: number }>("/api/v1/membership/redeem", {
        userId: effectiveUserId(),
        code,
      });
      setRedeemCode("");
      toast.success(`兑换成功，已入账 ${fmtPoints(res.grantedMicros, scale)} 永久积分`);
      await reload(true);
    } catch (err) {
      toast.error(errMsg(err), { title: "兑换失败" });
    } finally {
      setRedeeming(false);
    }
  };

  const handleGenerateAdminCode = async () => {
    setGeneratingCode(true);
    try {
      const res = await api.post<{ code: string }>("/api/v1/membership/redeem/generate", {
        points: 888,
        note: "管理员生成卡密",
      });
      setRedeemCode(res.code);
      await copyText(res.code);
      toast.success(`已生成 888 积分卡密并填入输入框：${res.code}`);
    } catch (err) {
      toast.error(errMsg(err), { title: "生成卡密失败" });
    } finally {
      setGeneratingCode(false);
    }
  };

  const handleConfirmSandbox = async (orderId: string) => {
    setConfirmingOrderId(orderId);
    try {
      await confirmSandboxOrder(orderId);
      await reload(true);
    } finally {
      setConfirmingOrderId(null);
    }
  };

  const handleSyncOrder = async (orderId: string) => {
    setSyncingOrderId(orderId);
    try {
      const res = await syncOrderStatus(orderId);
      if (res?.order?.status === "credited") {
        toast.success(`订单 ${res.order.merchantOrderNo} 已主动核验入账`);
        await reload(true);
      } else if (res?.syncError) {
        toast.warning(`查单提示：${res.syncError}`);
      } else {
        const st = orderStatus(res?.scanTask?.status || res?.order?.status || "pending");
        const up = res?.scanTask?.lastUpstreamState ? `（上游：${res.scanTask.lastUpstreamState}）` : "";
        toast.info(`同步完成：${st.label}${up}`);
        await reload(true);
      }
    } catch (err) {
      toast.error(errMsg(err), { title: "同步查单失败" });
    } finally {
      setSyncingOrderId(null);
    }
  };

  const orderColumns: Column<RechargeOrder>[] = [
    {
      key: "merchantOrderNo",
      title: "商户订单号",
      width: 190,
      render: (o) => <code className="hh-small">{o.merchantOrderNo}</code>,
    },
    {
      key: "productName",
      title: "商品名称",
      render: (o) => (
        <span className="hh-row hh-gap-1">
          <span className="hh-strong">{o.productName}</span>
          {o.targetTeamId && <Badge tone="accent">小组池</Badge>}
        </span>
      ),
    },
    {
      key: "provider",
      title: "支付渠道",
      width: 140,
      render: (o) => (
        <span className="hh-row hh-gap-1">
          <span>{providerLabel(o.provider)}</span>
          {o.providerConfigVersion ? <span className="hh-xs hh-subtle">v{o.providerConfigVersion}</span> : null}
        </span>
      ),
    },
    {
      key: "amountFen",
      title: "实付金额",
      numeric: true,
      width: 100,
      sortValue: (o) => o.amountFen,
      render: (o) => <span className="hh-strong">¥ {fen(o.amountFen)}</span>,
    },
    {
      key: "status",
      title: "状态",
      width: 100,
      render: (o) => {
        const st = orderStatus(o.status);
        return (
          <Badge tone={st.tone} dot>
            {st.label}
          </Badge>
        );
      },
    },
    {
      key: "actions",
      title: "收银台 / 查单 / 流水号",
      width: 260,
      render: (o) =>
        o.provider === "manual" ? (
          <div>{o.rejectionReason && <div>驳回原因　{o.rejectionReason}</div>}<div>管理员联系方式　{o.adminContact}</div>{manualActions(o)}</div>
        ) : o.status === "pending" && readyChannels.some(c => c.id === o.provider) ? (
          <div className="hh-row-wrap hh-gap-1">
            <Button size="sm" icon={<QrCode />} onClick={() => openOrderById(o.id)}>
              查看支付码
            </Button>
            {o.provider !== "local_sandbox" && (
              <Button
                size="sm"
                variant="soft"
                icon={<RefreshCw />}
                loading={syncingOrderId === o.id}
                onClick={() => handleSyncOrder(o.id)}
              >
                立即同步查单
              </Button>
            )}
            {sandboxEnabled && o.provider === "local_sandbox" && (
              <Button
                size="sm"
                variant="soft"
                icon={<FlaskConical />}
                loading={confirmingOrderId === o.id}
                onClick={() => handleConfirmSandbox(o.id)}
              >
                沙盒入账
              </Button>
            )}
          </div>
        ) : (
          <span className="hh-mono hh-small hh-subtle">{o.providerTradeNo || "—"}</span>
        ),
    },
  ];

  const allChannels = [...FIVE_CHANNELS];
  if (manualEnabled) allChannels.push(MANUAL_CHANNEL);
  if (sandboxEnabled) allChannels.push(SANDBOX_CHANNEL);

  return (
    <Page>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        badge={
          membership ? (
            <span className="hh-row hh-gap-1">
              <Badge tone="accent" size="lg" icon={<Wallet />}>
                可用 {totalMicros / scale} 积分 · 冻结 {(membership.user.reservedMicros || 0) / scale}
              </Badge>
              {membership.plan?.name && <Badge tone="neutral">{membership.plan.name}</Badge>}
            </span>
          ) : undefined
        }
        description="可选择已启用渠道购买会员套餐与积分包，或兑换卡密实时到账"
        actions={
          <>
            <Button icon={<Globe />} onClick={() => openWebPortalEntry("/portal")}>
              网页门户收银台
            </Button>
            <Button icon={<RefreshCw />} loading={refreshing} onClick={() => reload(true)}>
              刷新
            </Button>
          </>
        }
      />

      {loading && !membership ? (
        <Panel>
          <LoadingBlock rows={5} />
        </Panel>
      ) : error && !membership ? (
        <ErrorState error={error} onRetry={() => reload(false)} />
      ) : membership ? (
        <div className={s.container}>
          {/* 双端统一收银台横幅 */}
          <Alert
            tone="accent"
            icon={<Globe />}
            title="双端统一支付实时同步（支持个人账户与小组共享资金池直充）"
            actions={
              <div className="hh-row hh-gap-1">
                <Button
                  size="sm"
                  variant="ghost"
                  icon={<Users size={14} />}
                  onClick={() => navigate("membership-center", { sub: { tab: "team" } })}
                >
                  管理小组与配额
                </Button>
                <Button size="sm" variant="soft" icon={<ExternalLink />} onClick={() => openWebPortalEntry("/portal")}>
                  打开网页收银台
                </Button>
              </div>
            }
          >
            支持桌面客户端与网页门户 <code>/portal</code> 统一下单，充值到账后工具箱与影策画布余额实时同步生效。
          </Alert>

          {/* 小组统一负责人专属：充值入账目标选择 */}
          {(leaderTeams.length > 0 || targetTeamId) && (
            <Panel
              title="选择充值入账目标（统一负责人可直充小组算力池）"
              subtitle="为小组充值后，组内全体成员均可按您设定的日/月/总配额直接共享消费"
              icon={<Users />}
            >
              <div className="hh-between hh-row-wrap hh-gap-3">
                <Select
                  value={targetTeamId}
                  onChange={(e) => {
                    const next = e.target.value;
                    setTargetTeamId(next);
                    if (next) setProductFilter("points_pack");
                  }}
                  options={[
                    {
                      value: "",
                      label: `充值到我的个人账户（当前可用 ${fmtPoints(totalMicros, scale)} 积分）`,
                    },
                    ...leaderTeams.map((t) => ({
                      value: t.id,
                      label: `充值到小组【${t.name}】共享算力池（当前池余 ${fmtPoints(t.poolAvailableMicros, scale)} 积分）`,
                    })),
                  ]}
                />
                {targetTeamId && (
                  <Badge tone="accent" size="lg">
                    当前正在为小组共享算力池直充积分
                  </Badge>
                )}
              </div>
            </Panel>
          )}

          {/* 第一步：选择支付渠道 */}
          <Panel
            title="选择支付渠道"
            subtitle="选择渠道和套餐，人工充值需在付款后申报"
            icon={<CreditCard />}
            actions={
              <Button size="sm" variant="ghost" icon={<Settings />} onClick={() => navigate("admin-settings")}>
                配置支付渠道密钥
              </Button>
            }
          >
            <div className={s.channelGrid} role="radiogroup" aria-label="支付渠道">
              {allChannels.map((ch) => {
                const isSandbox = ch.id === SANDBOX_CHANNEL.id;
                const info = provMap.get(ch.id);
                const ready = readyChannels.some(c => c.id === ch.id);
                const active = activeChannel === ch.id;
                return (
                  <button
                    key={ch.id}
                    type="button"
                    role="radio"
                    aria-checked={active}
                    disabled={!ready}
                    className={clsx(s.channelCard, active && s.channelCardActive)}
                    onClick={() => setSelectedChannel(ch.id)}
                  >
                    <div className={s.channelName}>
                      <span>{ch.label}</span>
                      {active && <CheckCircle2 />}
                    </div>
                    <div className={s.channelHint}>{ch.hint}</div>
                    <div>
                      {ch.id === "manual" ? <Badge tone="info">人工核实</Badge> : isSandbox ? (
                        <Badge tone="info" dot>
                          沙盒可用
                        </Badge>
                      ) : ready ? (
                        <Badge tone="success" dot>
                          已启用 v{info?.version || 1}
                        </Badge>
                      ) : (
                        <Badge tone="warning" dot>
                          暂不可用
                        </Badge>
                      )}
                    </div>
                  </button>
                );
              })}
            </div>

            {subOptions.length > 0 && (
              <div
                className="hh-between"
                style={{
                  marginTop: 12,
                  paddingTop: 12,
                  borderTop: "1px solid var(--border)",
                  flexWrap: "wrap",
                  gap: 10,
                }}
              >
                <div className="hh-row hh-gap-1">
                  <span className="hh-small hh-strong">扫码子通道：</span>
                  <span className="hh-xs hh-muted">
                    {providerLabel(activeChannel)} 支持按子方式拉起扫码或收银台
                  </span>
                </div>
                <Segmented<SubPayType>
                  value={activeSubPayType}
                  onChange={(val) => setSubPayTypes((prev) => ({ ...prev, [activeChannel]: val }))}
                  items={subOptions.map((opt) => ({ value: opt.value, label: opt.label }))}
                />
              </div>
            )}
          </Panel>

          {currentManual && (
            <Alert tone="accent" title={currentManual.productName + " · " + orderStatus(currentManual.status).label} actions={manualActions(currentManual)}>
              订单号 {currentManual.merchantOrderNo}　实付 ¥{fen(currentManual.amountFen)}　管理员联系方式 {currentManual.adminContact}
              {currentManual.status === "pending" && <div>请先联系管理员付款并注明订单号。申报后须等待核实，积分不会立即到账。</div>}
            </Alert>
          )}
          {/* 第二步：会员套餐与积分充值包 */}
          <Panel
            title="会员套餐与积分充值包"
            subtitle={!activeChannel ? "暂无可用在线收款渠道" : `当前支付方式：${providerLabel(activeChannel)}${
              activeSubPayType
                ? ` · ${subOptions.find((o) => o.value === activeSubPayType)?.label || activeSubPayType}`
                : ""
            }`}
            icon={<Sparkles />}
            actions={
              <Segmented<ProductFilter>
                value={productFilter}
                onChange={setProductFilter}
                items={[
                  { value: "all", label: "全部", count: products.length },
                  {
                    value: "membership",
                    label: "会员套餐",
                    count: products.filter((p) => p.kind === "membership").length,
                  },
                  {
                    value: "points_pack",
                    label: "积分包",
                    count: products.filter((p) => p.kind === "points_pack").length,
                  },
                ]}
              />
            }
          >
            {filteredProducts.length === 0 ? (
              <EmptyState compact title="当前分类暂无可购商品" description="请切换其他商品分类查看" />
            ) : (
              <div className={s.productGrid}>
                {filteredProducts.map((p) => {
                  const isHighlight = highlightProductId ? p.id === highlightProductId : p.id === "sub_pro_y";
                  return (
                    <div key={p.id} className={clsx(s.productCard, isHighlight && s.productCardHighlight)}>
                      <div className="hh-between">
                        <span className="hh-strong" style={{ fontSize: "var(--fs-14)" }}>
                          {p.name}
                        </span>
                        <div className="hh-row hh-gap-1">
                          {p.badge && (
                            <Badge tone="accent" solid={isHighlight}>
                              {p.badge}
                            </Badge>
                          )}
                          <Badge tone={p.kind === "membership" ? "info" : "neutral"}>
                            {p.kind === "membership" ? "会员" : "积分"}
                          </Badge>
                        </div>
                      </div>

                      <div className={s.productPrice}>
                        <small>¥</small>
                        {fen(p.amountFen)}
                      </div>

                      <div className={s.productMeta}>
                        <div>
                          到账 <strong style={{ color: "var(--text)" }}>{p.points}</strong>
                          {p.bonusPoints ? (
                            <span className="hh-accent"> + 赠 {p.bonusPoints}</span>
                          ) : null}{" "}
                          积分
                        </div>
                        <div className="hh-subtle">
                          {p.durationDays ? `到账后有效 ${p.durationDays} 天` : p.kind === "membership"
                            ? "支付后立即升级会员等级并享算力折扣权益"
                            : "计入充值永久积分桶，永不过期"}
                        </div>
                      </div>

                      <Button
                        variant={isHighlight ? "primary" : "soft"}
                        block
                        icon={activeChannel === SANDBOX_CHANNEL.id ? <FlaskConical /> : <CreditCard />}
                        disabled={!activeChannel || !!orderingId}
                        loading={orderingId === p.id}
                        onClick={() => handleOrder(p)}
                      >
                        {activeChannel === "manual" ? "创建人工充值订单" : activeChannel ? `使用 ${providerLabel(activeChannel)} 支付` : "暂不可支付"}
                      </Button>
                    </div>
                  );
                })}
              </div>
            )}
          </Panel>

          {/* 第三步：卡密兑换 */}
          <Panel title="卡密兑换码激活" subtitle="输入管理员发放的充值卡密或会员兑换码即可实时入账" icon={<Ticket />}>
            <form className={s.redeemRow} onSubmit={handleRedeem}>
              <Input
                mono
                className={s.redeemInput}
                value={redeemCode}
                onChange={(e) => setRedeemCode(e.target.value)}
                placeholder="请输入充值卡密或会员兑换码…"
                aria-label="卡密兑换码"
              />
              <Button type="submit" variant="soft" icon={<Gift />} loading={redeeming}>
                立即兑换入账
              </Button>
              {isAdmin() && (
                <Button icon={<Sparkles />} loading={generatingCode} onClick={handleGenerateAdminCode}>
                  管理员生成 888 积分卡密
                </Button>
              )}
            </form>
          </Panel>

          {membership.reconciliation && (
            <Panel title="账户流水" icon={<ReceiptText />}
              subtitle={`累计实付 ¥${(membership.reconciliation.receivedFen / 100).toFixed(2)} · 现金退款 ¥${(membership.reconciliation.refundedFen / 100).toFixed(2)} · 净实付 ¥${(membership.reconciliation.netReceivedFen / 100).toFixed(2)}`}>
              <details>
                <summary>查看 {membership.ledgers?.length || 0} 条流水</summary>
                <div style={{ maxHeight: 320, overflow: "auto" }}>
                  {membership.ledgers?.map(l => (
                    <p key={l.id}>
                      {new Date(l.createdAt).toLocaleString()} · {l.note || l.type} · {(l.teamDeltaMicros ?? l.deltaMicros) / scale} 积分
                      {!!l.giftMicros && `（含赠分 ${l.giftMicros / scale}）`}
                      {!!l.refundFen && ` · 退款 ¥${(l.refundFen / 100).toFixed(2)}`}
                      {!l.teamId && ` · 可用 ${(l.subAfterMicros + l.topupAfterMicros) / scale}`}
                    </p>
                  ))}
                </div>
              </details>
            </Panel>
          )}

          {/* 第四步：充值订单与回调记录 */}
          <Panel
            title="充值订单与回调记录"
            subtitle={`共 ${orders.length} 笔订单`}
            icon={<ReceiptText />}
            flush
            actions={
              <div className="hh-row-wrap">
                <Segmented<OrderFilter>
                  value={orderFilter}
                  onChange={setOrderFilter}
                  items={[
                    { value: "all", label: "全部" },
                    { value: "pending", label: "待支付" },
                    { value: "pending_review", label: "待核实" },
                    { value: "credited", label: "已到账" },
                    { value: "other", label: "其他" },
                  ]}
                />
                <Button size="sm" icon={<RefreshCw />} loading={refreshing} onClick={() => reload(true)}>
                  刷新订单
                </Button>
              </div>
            }
          >
            {filteredOrders.length === 0 ? (
              <EmptyState
                cat
                compact
                title={orders.length === 0 ? "暂无充值订单" : "没有符合状态的订单"}
                description={
                  orders.length === 0
                    ? "点击上方任一套餐或积分包即可发起下单并在收银台扫码完成支付"
                    : "切换筛选条件查看其他状态的订单"
                }
              />
            ) : (
              <Table flush columns={orderColumns} data={filteredOrders} rowKey={(o) => o.id} />
            )}
          </Panel>

          {/* 一机一码设备授权卡片 */}
          <LicenseCard onActivated={() => reload(true)} />
        </div>
      ) : null}
    </Page>
  );
}
