import { useCallback, useEffect, useMemo, useState } from "react";
import {
  Check,
  CheckCircle2,
  Coins,
  Copy,
  CreditCard,
  Crown,
  Download,
  FileKey2,
  FlaskConical,
  KeyRound,
  Lock,
  ReceiptText,
  RefreshCw,
  ShieldCheck,
  Sparkles,
  Trash2,
  Users,
  Zap,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg } from "@/core/api";
import { effectiveUserId, STORAGE_CLOUD_LEASE_KEY } from "@/core/conn";
import { clsx, copyText, fmtDate, fmtDateTime, fmtPoints } from "@/core/format";
import { navigate, useRoute } from "@/core/router";
import { useSession } from "@/core/session";
import {
  Alert,
  Badge,
  Button,
  Card,
  Divider,
  EmptyState,
  ErrorState,
  Field,
  Input,
  KeyValue,
  LoadingBlock,
  Page,
  PageHeader,
  Panel,
  SearchInput,
  Segmented,
  StatCard,
  Table,
  Tabs,
  Textarea,
  confirm,
  toast,
  type Column,
} from "@/ui";
import {
  discountLabel,
  fen,
  type LedgerEntry,
  type MembershipPlan,
  type MembershipState,
  type SignedOfflineLease,
} from "@/features/account/commerce";
import { computeTrialInfo, PRICE_MONTH_AUTO_FEN, PRICE_MONTH_SINGLE_FEN, PRODUCT_MONTH_AUTO, PRODUCT_MONTH_SINGLE } from "@/features/account/trial";
import { TeamManagementPanel } from "./TeamManagementPanel";
import s from "./accountPages.module.css";

type MemTab = "overview" | "team" | "ledger" | "lease";
type LedgerFilter = "all" | "income" | "expense";

const LEDGER_TYPE_META: Record<string, { label: string; tone: "success" | "warning" | "danger" | "info" | "accent" | "neutral" }> = {
  grant_sub: { label: "周期赠送", tone: "accent" },
  topup: { label: "充值入账", tone: "success" },
  redeem: { label: "卡密兑换", tone: "success" },
  reserve: { label: "预扣冻结", tone: "warning" },
  settle: { label: "实结退余", tone: "info" },
  refund: { label: "异常退回", tone: "success" },
};

function readCachedCloudLeaseJson(): string {
  try {
    const raw = localStorage.getItem(STORAGE_CLOUD_LEASE_KEY);
    if (!raw) return "";
    const parsed = JSON.parse(raw);
    if (parsed && parsed.lease) return JSON.stringify(parsed.lease);
  } catch {
    /* ignore */
  }
  return "";
}

export default function MembershipCenter({ tool }: ToolPageProps) {
  const membership = useSession((st) => st.membership) as MembershipState | null;
  const trial = computeTrialInfo(membership);
  const health = useSession((st) => st.health);
  const isServer = health?.mode === "server";

  const sub = useRoute((st) => st.sub);
  const [loading, setLoading] = useState(!membership);
  const [refreshing, setRefreshing] = useState(false);
  const [error, setError] = useState<Error | null>(null);
  const [tab, setTab] = useState<MemTab>(() => (sub?.tab === "team" ? "team" : "overview"));

  useEffect(() => {
    if (sub?.tab === "team" || sub?.tab === "ledger" || sub?.tab === "lease" || sub?.tab === "overview") {
      setTab(sub.tab);
    }
  }, [sub?.tab]);

  // 扣费演练
  const [demoBusy, setDemoBusy] = useState<string | null>(null);

  // 流水过滤
  const [ledgerQuery, setLedgerQuery] = useState("");
  const [ledgerFilter, setLedgerFilter] = useState<LedgerFilter>("all");

  // 离线租约（云端签发）
  const [issuingLease, setIssuingLease] = useState(false);
  const [issuedLease, setIssuedLease] = useState<{ token: string; json: string } | null>(null);
  const [leaseFormat, setLeaseFormat] = useState<"token" | "json">("token");

  // 离线租约（本机导入）
  const [leaseInput, setLeaseInput] = useState(() => readCachedCloudLeaseJson());
  const [trustedPubKey, setTrustedPubKey] = useState("");
  const [importingLease, setImportingLease] = useState(false);
  const [savingPubKey, setSavingPubKey] = useState(false);
  const [clearingLease, setClearingLease] = useState(false);

  const reload = useCallback(async (silent = false) => {
    if (silent) setRefreshing(true);
    else setLoading(true);
    setError(null);
    try {
      const [m] = await Promise.all([
        useSession.getState().refreshMembership(),
        useSession.getState().refreshLicense({ silent: true }),
      ]);
      if (m && typeof m.trustedLeasePublicKey === "string") {
        setTrustedPubKey(m.trustedLeasePublicKey);
      }
    } catch (e) {
      setError(e instanceof Error ? e : new Error(String(e)));
    } finally {
      setLoading(false);
      setRefreshing(false);
    }
  }, []);

  useEffect(() => {
    reload(Boolean(useSession.getState().membership));
  }, [reload]);

  useEffect(() => {
    if (membership && typeof membership.trustedLeasePublicKey === "string") {
      setTrustedPubKey(membership.trustedLeasePublicKey);
    }
  }, [membership?.trustedLeasePublicKey]);

  const scale = membership?.scale || 1000000;
  const activeLease: SignedOfflineLease | null =
    membership?.offlineLease || membership?.user?.activeOfflineLease || null;

  const ledgers = membership?.ledgers || [];
  const filteredLedgers = useMemo(() => {
    const q = ledgerQuery.trim().toLowerCase();
    return ledgers.filter((l) => {
      const effDelta = l.accountScope === "team" ? (l.teamDeltaMicros ?? l.deltaMicros) : l.deltaMicros;
      if (ledgerFilter === "income" && effDelta < 0) return false;
      if (ledgerFilter === "expense" && effDelta >= 0) return false;
      if (!q) return true;
      const meta = LEDGER_TYPE_META[l.type];
      return (
        l.type.toLowerCase().includes(q) ||
        (meta?.label || "").toLowerCase().includes(q) ||
        (l.scene || "").toLowerCase().includes(q) ||
        (l.teamName || "").toLowerCase().includes(q) ||
        (l.note || "").toLowerCase().includes(q)
      );
    });
  }, [ledgers, ledgerQuery, ledgerFilter]);

  const runConsumeDemo = async (scene: string, simulateFail: boolean) => {
    const key = `${scene}:${simulateFail ? "fail" : "ok"}`;
    setDemoBusy(key);
    try {
      const res = await api<{ action?: string }>("/api/v1/membership/consume-demo", {
        method: "POST",
        body: { userId: effectiveUserId(), scene, simulateFail },
      });
      toast.success(
        res.action === "refunded"
          ? "模拟异常：已 100% 原路解冻退回积分"
          : "预授权结算完成，多余预冻积分已自动退回"
      );
      await reload(true);
    } catch (e) {
      toast.error(errMsg(e), { title: "扣费拦截" });
    } finally {
      setDemoBusy(null);
    }
  };

  const handleIssueCloudLease = async () => {
    setIssuingLease(true);
    try {
      const leaseResp = await useSession.getState().syncCloudLease({ silent: false });
      if (!leaseResp || !leaseResp.lease) {
        toast.warning("未获取到离线租约数据");
        return;
      }
      const token = String(leaseResp.token || leaseResp.lease.token || "");
      const json = JSON.stringify(leaseResp.lease);
      setIssuedLease({ token, json });
      setLeaseFormat(token ? "token" : "json");
      const copied = await copyText(token || json);
      toast.success(
        copied
          ? "已签发离线权益租约，同步缓存并复制到剪贴板"
          : "已签发离线权益租约并同步缓存"
      );
      await reload(true);
    } catch (e) {
      toast.error(errMsg(e), { title: "签发离线租约失败" });
    } finally {
      setIssuingLease(false);
    }
  };

  const handleImportLocalLease = async () => {
    const raw = leaseInput.trim();
    if (!raw) {
      toast.warning("请先粘贴云端签发的 HHL1 凭证或 JSON 租约对象");
      return;
    }
    setImportingLease(true);
    try {
      const pubHex = trustedPubKey.trim();
      let payloadBody: Record<string, any>;
      if (raw.startsWith("{")) {
        const parsed = JSON.parse(raw);
        payloadBody = parsed.lease ? parsed : { lease: parsed, publicKey: pubHex || parsed.publicKey || "" };
      } else {
        payloadBody = { token: raw, publicKey: pubHex };
      }
      const res = await api.post<{ plan?: { name?: string } }>("/api/v1/membership/lease/import", payloadBody);
      toast.success(`离线租约验签通过，已激活「${res.plan?.name || "会员"}」权益`);
      await reload(true);
    } catch (e) {
      toast.error(errMsg(e), { title: "租约验签拦截" });
    } finally {
      setImportingLease(false);
    }
  };

  const handleSaveTrustedPubKey = async () => {
    setSavingPubKey(true);
    try {
      const pubHex = trustedPubKey.trim();
      await api.post("/api/v1/membership/lease/config", { trustedPublicKey: pubHex });
      toast.success(pubHex ? "已绑定本机信任的云端验签公钥" : "已清除固定公钥绑定");
      await reload(true);
    } catch (e) {
      toast.error(errMsg(e), { title: "保存公钥失败" });
    } finally {
      setSavingPubKey(false);
    }
  };

  const handleClearLocalLease = async () => {
    const ok = await confirm({
      title: "清除本机缓存的离线租约？",
      message: "清除后将恢复使用本机默认账本等级，可随时重新导入云端租约。",
      confirmText: "清除租约",
      danger: true,
    });
    if (!ok) return;
    setClearingLease(true);
    try {
      await api.post("/api/v1/membership/lease/config", { clearLease: true });
      toast.success("已清除本机缓存的离线租约");
      await reload(true);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setClearingLease(false);
    }
  };

  const ledgerColumns: Column<LedgerEntry>[] = [
    {
      key: "createdAt",
      title: "时间",
      width: 154,
      sortValue: (r) => new Date(r.createdAt).getTime(),
      render: (r) => <span className="hh-mono hh-small hh-muted">{fmtDateTime(r.createdAt, true)}</span>,
    },
    {
      key: "type",
      title: "动作",
      width: 100,
      render: (r) => {
        const meta = LEDGER_TYPE_META[r.type] || { label: r.type, tone: "neutral" as const };
        return <Badge tone={meta.tone}>{meta.label}</Badge>;
      },
    },
    {
      key: "scene",
      title: "业务场景",
      width: 140,
      render: (r) => (r.scene ? <code>{r.scene}</code> : <span className="hh-subtle">—</span>),
    },
    {
      key: "deltaMicros",
      title: "变动积分",
      numeric: true,
      width: 132,
      sortValue: (r) => (r.accountScope === "team" ? (r.teamDeltaMicros ?? r.deltaMicros) : r.deltaMicros),
      render: (r) => {
        const val = r.accountScope === "team" ? (r.teamDeltaMicros ?? r.deltaMicros) : r.deltaMicros;
        return (
          <span className={clsx("hh-strong", val >= 0 ? "hh-success" : "hh-danger")}>
            {val >= 0 ? "+" : ""}
            {fmtPoints(val, scale)}
            {r.accountScope === "team" ? " (组)" : ""}
          </span>
        );
      },
    },
    {
      key: "balance",
      title: "账本归属 / 变动后余额",
      width: 210,
      render: (r) =>
        r.accountScope === "team" ? (
          <Badge tone="accent">小组池 · {r.teamName || r.teamId}</Badge>
        ) : (
          <span className="hh-small hh-muted hh-num">
            周期 <strong>{fmtPoints(r.subAfterMicros, scale)}</strong> · 永久{" "}
            <strong>{fmtPoints(r.topupAfterMicros, scale)}</strong>
          </span>
        ),
    },
    {
      key: "note",
      title: "备注说明",
      render: (r) => <span className="hh-small">{r.note || "—"}</span>,
    },
  ];

  const cachedLeaseJson = readCachedCloudLeaseJson();

  const handleSelectPlan = (plan: MembershipPlan) => {
    const prod = (membership?.products || []).find((p) => p.kind === "membership" && p.planId === plan.id);
    navigate("recharge-center", prod ? { sub: { productId: prod.id } } : undefined);
  };

  return (
    <Page>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        badge={
          membership?.plan ? (
            <span className="hh-row hh-gap-1">
              <Badge tone="accent" size="lg" icon={<Crown />}>
                {membership.plan.name}
              </Badge>
              {membership.plan.discountBps < 10000 && (
                <Badge tone="success">{discountLabel(membership.plan.discountBps)}</Badge>
              )}
              <Badge tone="info" icon={<Lock size={11} />}>
                官方API统一算力
              </Badge>
            </span>
          ) : undefined
        }
        description={
          trial.paid
            ? "会员有效期内全部非 AI 工具不限次使用"
            : trial.active
              ? `首月免费剩余 ${trial.daysLeft} 天`
              : "首月免费已结束，开通会员后继续使用"
        }
        actions={
          <>
            <Button icon={<RefreshCw />} loading={refreshing} onClick={() => reload(true)}>
              刷新状态
            </Button>
          </>
        }
      />

      <div className={s.priceRow}>
        <div className={clsx(s.priceCard, s.priceCardTrial)}>
          <span className={s.priceLabel}>首月免费</span>
          <strong className={s.priceValue}>
            {trial.paid ? "已开通" : trial.active ? `剩 ${trial.daysLeft} 天` : "已结束"}
          </strong>
          <span className={s.priceHint}>
            {trial.endsAt ? `${trial.endsAt.toLocaleDateString()} 到期` : "首次使用开始计时 30 天"}
          </span>
        </div>
        <button
          type="button"
          className={clsx(s.priceCard, s.priceCardHot)}
          onClick={() => navigate("recharge-center", { sub: { productId: PRODUCT_MONTH_AUTO } })}
        >
          <span className={s.priceLabel}>连续包月</span>
          <strong className={s.priceValue}>
            ¥{fen(PRICE_MONTH_AUTO_FEN)}
            <small>/月</small>
          </strong>
          <span className={s.priceHint}>全部非 AI 工具不限次</span>
        </button>
        <button
          type="button"
          className={s.priceCard}
          onClick={() => navigate("recharge-center", { sub: { productId: PRODUCT_MONTH_SINGLE } })}
        >
          <span className={s.priceLabel}>单月</span>
          <strong className={s.priceValue}>
            ¥{fen(PRICE_MONTH_SINGLE_FEN)}
            <small>/30天</small>
          </strong>
          <span className={s.priceHint}>全部非 AI 工具不限次</span>
        </button>
      </div>

      {loading && !membership ? (
        <Panel>
          <LoadingBlock rows={5} />
        </Panel>
      ) : error && !membership ? (
        <ErrorState error={error} onRetry={() => reload(false)} />
      ) : membership ? (
        <div className={s.container}>
          {/* 顶部核心权益指标 */}
          <div className="hh-grid-4">
            <StatCard
              icon={<Crown />}
              label="当前权益"
              value={trial.paid ? membership.plan.name : trial.active ? "首月免费" : "未开通"}
              hint={trial.active && !trial.paid ? `剩 ${trial.daysLeft} 天` : "AI 服务按积分另计"}
            />
            <StatCard
              icon={<Sparkles />}
              label="AI 服务"
              value="按积分计费"
              hint="配音、AI 生成等调用官方算力"
            />
            <StatCard
              icon={<ShieldCheck />}
              label="并发与协同配额"
              value={`${Math.max(12, membership.plan.maxConcurrentTasks)} 路并发`}
              hint={`支持团队协同与多端账号同步`}
            />
            <Card className={s.byokCard}>
              <div className={s.byokHead}>
                <span className="hh-row hh-gap-1">
                  <Users />
                  <span>小组算力池 · 官方网关</span>
                </span>
                <Badge tone="accent">官方API锁定</Badge>
              </div>
              {membership.activeTeam ? (
                <>
                  <div className="hh-between">
                    <strong className="hh-small hh-ellipsis" title={membership.activeTeam.name}>
                      {membership.activeTeam.name}
                    </strong>
                    <span className="hh-strong hh-accent">
                      {fmtPoints(membership.activeTeam.poolAvailableMicros, scale)} 分
                    </span>
                  </div>
                  <Button size="sm" variant="soft" block onClick={() => setTab("team")}>
                    {membership.activeTeam.myRole === "leader" ? "统一负责人配额总控" : "查看我的组内配额"}
                  </Button>
                </>
              ) : (
                <>
                  <div className="hh-xs hh-muted">已禁接第三方私密 Key，支持建组共享资金池</div>
                  <Button size="sm" variant="soft" block icon={<Users size={13} />} onClick={() => setTab("team")}>
                    创建 / 加入团队小组
                  </Button>
                </>
              )}
            </Card>
          </div>

          {/* 页签导航 */}
          <Tabs<MemTab>
            value={tab}
            onChange={setTab}
            items={[
              { value: "overview", label: "总览与授权", icon: <ShieldCheck /> },
              {
                value: "team",
                label: "小组与统一负责人",
                icon: <Users />,
                count: membership.teams?.length || undefined,
              },
              { value: "ledger", label: "积分明细与演练", icon: <ReceiptText />, count: ledgers.length },
              {
                value: "lease",
                label: "离线租约",
                icon: <FileKey2 />,
                count: activeLease ? "已生效" : undefined,
              },
            ]}
          />

          {/* ==================== Tab: 小组与统一负责人 ==================== */}
          {tab === "team" && <TeamManagementPanel membership={membership} onReload={reload} />}

          {/* ==================== Tab 1: 总览与授权 ==================== */}
          {tab === "overview" && (
            <div className={s.stack}>

              {membership.plans && membership.plans.length > 0 && (
                <Panel
                  title="会员套餐方案"
                  subtitle="按创作规模选择对应等级，享受算力折扣、更高并发与团队协作席位"
                  icon={<Crown />}
                  actions={
                    <Button size="sm" variant="soft" icon={<CreditCard />} onClick={() => navigate("recharge-center")}>
                      前往开通 / 续费
                    </Button>
                  }
                >
                  <div className={s.planGrid}>
                    {membership.plans.map((p) => {
                      const isCur = p.id === membership.plan.id;
                      const isPaid = p.priceFen > 0;
                      return (
                        <div key={p.id} className={clsx(s.planCard, isCur && s.planCardCurrent)}>
                          <div className="hh-between">
                            <span className="hh-strong" style={{ fontSize: "var(--fs-14)" }}>
                              {p.name}
                            </span>
                            {isCur ? (
                              <Badge tone="accent" solid>
                                当前方案
                              </Badge>
                            ) : p.discountBps < 10000 ? (
                              <Badge tone="success">{discountLabel(p.discountBps)}</Badge>
                            ) : null}
                          </div>

                          <div className={s.planPrice}>
                            {isPaid ? (
                              <>
                                ¥{fen(p.priceFen)}
                                <small>/ {p.durationDays} 天</small>
                              </>
                            ) : (
                              <>
                                免费<small>永久基础版</small>
                              </>
                            )}
                          </div>

                          <div className="hh-small hh-muted">
                            {p.grantPoints > 0 ? `周期赠送 ${p.grantPoints} 积分` : "按次或永久积分包计费"} · 并发{" "}
                            {p.maxConcurrentTasks} · 协作 {p.maxCollabEditors} 人
                          </div>

                          <ul className={s.planFeatures}>
                            {(p.features && p.features.length > 0
                              ? p.features
                              : [
                                  `算力计费：${discountLabel(p.discountBps)}`,
                                  `最大并发任务：${p.maxConcurrentTasks} 路`,
                                  `画布实时协作上限：${p.maxCollabEditors} 人`,
                                ]
                            ).map((feat, idx) => (
                              <li key={idx}>
                                <Check />
                                <span>{feat}</span>
                              </li>
                            ))}
                          </ul>

                          {isPaid && (
                            <Button
                              size="sm"
                              variant={isCur ? "secondary" : "soft"}
                              block
                              onClick={() => handleSelectPlan(p)}
                            >
                              {isCur ? "续费当前套餐" : "选择此套餐"}
                            </Button>
                          )}
                        </div>
                      );
                    })}
                  </div>
                </Panel>
              )}

              {membership.user.lots && membership.user.lots.length > 0 && (
                <Panel title="当前有效积分批次" subtitle={`共 ${membership.user.lots.length} 个批次`} icon={<Coins />} flush>
                  <Table
                    flush
                    compact
                    data={membership.user.lots}
                    rowKey={(l) => l.id}
                    columns={[
                      {
                        key: "bucket",
                        title: "账本",
                        width: 110,
                        render: (l) => (
                          <Badge tone={l.bucket === "subscription" ? "accent" : "success"}>
                            {l.bucket === "subscription" ? "周期桶" : "永久桶"}
                          </Badge>
                        ),
                      },
                      {
                        key: "remainingMicros",
                        title: "剩余 / 初始",
                        numeric: true,
                        width: 150,
                        render: (l) => (
                          <span>
                            <strong>{fmtPoints(l.remainingMicros, scale)}</strong> / {fmtPoints(l.initialMicros, scale)}
                          </span>
                        ),
                      },
                      {
                        key: "expiresAt",
                        title: "到期时间",
                        width: 150,
                        render: (l) => (l.expiresAt ? fmtDateTime(l.expiresAt) : "永不过期"),
                      },
                      {
                        key: "sourceNote",
                        title: "来源说明",
                        render: (l) => l.sourceNote || l.sourceLicenseCode || "—",
                      },
                    ]}
                  />
                </Panel>
              )}
            </div>
          )}

          {/* ==================== Tab 2: 积分明细与双账本演练 ==================== */}
          {tab === "ledger" && (
            <div className={s.stack}>
              <Panel
                title="算力预扣冻结与结算演练"
                subtitle="自动套用当前会员折扣，优先扣减周期桶，不足部分跨桶扣减永久积分"
                icon={<Zap />}
              >
                <div className="hh-row-wrap">
                  <Button
                    size="sm"
                    variant="soft"
                    icon={<FlaskConical />}
                    loading={demoBusy === "canvas_ai_gen:ok"}
                    onClick={() => runConsumeDemo("canvas_ai_gen", false)}
                  >
                    画布 AI 生成（预扣 10 分 → 实结 80% 退余量）
                  </Button>
                  <Button
                    size="sm"
                    icon={<FlaskConical />}
                    loading={demoBusy === "831_video_gen:ok"}
                    onClick={() => runConsumeDemo("831_video_gen", false)}
                  >
                    831 生成视频（预扣 25 分 → 实结）
                  </Button>
                  <Button
                    size="sm"
                    icon={<FlaskConical />}
                    loading={demoBusy === "video_inpaint:fail"}
                    onClick={() => runConsumeDemo("video_inpaint", true)}
                  >
                    去字幕任务报错（预扣 20 分 → 100% 秒退）
                  </Button>
                  <Button size="sm" variant="ghost" icon={<CreditCard />} onClick={() => navigate("recharge-center")}>
                    前往五渠道充值 / 卡密兑换
                  </Button>
                </div>
              </Panel>

              <Panel
                title="双式积分流水账本"
                subtitle={`最近 ${ledgers.length} 条记录`}
                icon={<ReceiptText />}
                flush
                actions={
                  <div className="hh-row-wrap">
                    <Segmented<LedgerFilter>
                      value={ledgerFilter}
                      onChange={setLedgerFilter}
                      items={[
                        { value: "all", label: "全部" },
                        { value: "income", label: "入账 / 退回" },
                        { value: "expense", label: "消费 / 预扣" },
                      ]}
                    />
                    <SearchInput
                      size="sm"
                      value={ledgerQuery}
                      onChange={setLedgerQuery}
                      placeholder="搜索场景或备注…"
                      style={{ width: 180 }}
                    />
                  </div>
                }
              >
                {filteredLedgers.length === 0 ? (
                  <EmptyState
                    cat
                    compact
                    title={ledgers.length === 0 ? "还没有积分流水" : "没有匹配的流水记录"}
                    description={
                      ledgers.length === 0
                        ? "完成充值、兑换卡密或体验上方算力演练后，每笔变动都将记录在这里"
                        : "尝试切换筛选条件或清空搜索词"
                    }
                  />
                ) : (
                  <Table flush columns={ledgerColumns} data={filteredLedgers} rowKey={(r, i) => r.id || i} />
                )}
              </Panel>
            </div>
          )}

          {/* ==================== Tab 3: 离线租约 ==================== */}
          {tab === "lease" && (
            <div className={s.stack}>
              {isServer ? (
                <Panel
                  title="云端离线会员权益租约"
                  subtitle="Ed25519 防篡改签名签发"
                  icon={<FileKey2 />}
                  actions={
                    <Button
                      variant="primary"
                      size="sm"
                      icon={<Download />}
                      loading={issuingLease}
                      onClick={handleIssueCloudLease}
                    >
                      签发离线租约并同步至本机
                    </Button>
                  }
                >
                  <div className={s.stack}>
                    <p className="hh-muted hh-small" style={{ lineHeight: 1.6 }}>
                      为当前登录账号签发防篡改离线出差凭证（免费版有效期 7 天，月卡 / 年卡 / 团队旗舰版有效期 30
                      天）。断网时本机微内核仍可通过公钥验签，继续享有会员算力折扣与协作席位。
                    </p>

                    <Field label="服务端验签公钥（Ed25519）">
                      <div className={s.pubKeyRow}>
                        <span className="hh-grow">{membership.leasePublicKey || "—"}</span>
                        {membership.leasePublicKey && (
                          <Button
                            size="sm"
                            variant="ghost"
                            icon={<Copy />}
                            onClick={async () => {
                              await copyText(membership.leasePublicKey || "");
                              toast.success("已复制服务端 Ed25519 公钥");
                            }}
                          >
                            复制
                          </Button>
                        )}
                      </div>
                    </Field>

                    {issuedLease && (
                      <div className={s.stackSm}>
                        <div className="hh-between" style={{ flexWrap: "wrap" }}>
                          <Segmented<"token" | "json">
                            value={leaseFormat}
                            onChange={setLeaseFormat}
                            items={[
                              { value: "token", label: "HHL1 紧凑凭证", disabled: !issuedLease.token },
                              { value: "json", label: "完整 JSON 租约" },
                            ]}
                          />
                          <Button
                            size="sm"
                            variant="soft"
                            icon={<Copy />}
                            onClick={async () => {
                              const val = leaseFormat === "token" ? issuedLease.token : issuedLease.json;
                              await copyText(val);
                              toast.success(leaseFormat === "token" ? "已复制 HHL1 紧凑凭证" : "已复制 JSON 租约");
                            }}
                          >
                            复制当前凭证
                          </Button>
                        </div>
                        <Textarea
                          mono
                          readOnly
                          rows={4}
                          value={leaseFormat === "token" ? issuedLease.token : issuedLease.json}
                        />
                      </div>
                    )}
                  </div>
                </Panel>
              ) : (
                <Panel
                  title="本机离线会员权益租约"
                  subtitle="OfflineLease 验签缓存"
                  icon={<FileKey2 />}
                  actions={
                    activeLease ? (
                      <Button
                        size="sm"
                        variant="danger-ghost"
                        icon={<Trash2 />}
                        loading={clearingLease}
                        onClick={handleClearLocalLease}
                      >
                        清除本机缓存租约
                      </Button>
                    ) : undefined
                  }
                >
                  <div className={s.stack}>
                    <p className="hh-muted hh-small" style={{ lineHeight: 1.6 }}>
                      登录过云端服务器后会自动同步会员租约至本机；也可手动粘贴云端签发的 <code>HHL1...</code>{" "}
                      紧凑凭证或完整 JSON 租约，出差断网期间依然保留对应等级权益。
                    </p>

                    {activeLease ? (
                      <div className={s.leaseActiveBox}>
                        <div className={s.leaseActiveTitle}>
                          <div className={s.leaseActiveHeading}>
                            <CheckCircle2 />
                            <span>
                              已生效云端离线租约：{activeLease.planName}
                              {activeLease.username ? ` (@${activeLease.username})` : ""}
                            </span>
                          </div>
                          {activeLease.alg && <Badge tone="success">{activeLease.alg}</Badge>}
                        </div>
                        <KeyValue
                          items={[
                            ["算力折扣", discountLabel(activeLease.discountBps)],
                            [
                              "配额上限",
                              `并发 ${activeLease.maxConcurrentTasks ?? "—"} 任务 · 协作 ${activeLease.maxCollabEditors ?? "—"} 人`,
                            ],
                            [
                              "到期时间",
                              activeLease.expiresAt
                                ? fmtDateTime(activeLease.expiresAt * 1000, true)
                                : activeLease.expiresAtIso || "—",
                            ],
                            ...(activeLease.issuer ? [["签发来源", <code>{activeLease.issuer}</code>] as [string, any]] : []),
                          ]}
                        />
                      </div>
                    ) : (
                      <Alert tone="info">当前未导入云端离线租约，默认使用本机账本等级。</Alert>
                    )}

                    <Field
                      label="导入离线租约凭证"
                      hint="支持直接粘贴 HHL1... 紧凑凭证，或完整的 JSON 租约对象"
                    >
                      <div className={s.stackSm}>
                        <Textarea
                          mono
                          rows={3}
                          value={leaseInput}
                          onChange={(e) => setLeaseInput(e.target.value)}
                          placeholder="粘贴云端签发的 HHL1... 离线凭证或完整 JSON 租约对象…"
                        />
                        <div className="hh-row-wrap">
                          <Button
                            variant="primary"
                            size="sm"
                            icon={<Download />}
                            loading={importingLease}
                            onClick={handleImportLocalLease}
                          >
                            验签导入本机
                          </Button>
                          {cachedLeaseJson && leaseInput.trim() !== cachedLeaseJson && (
                            <Button size="sm" variant="ghost" onClick={() => setLeaseInput(cachedLeaseJson)}>
                              填入本地云端缓存
                            </Button>
                          )}
                        </div>
                      </div>
                    </Field>

                    <Divider label="受信任签发方公钥（高级）" />

                    <Field
                      label="绑定云端 Ed25519 公钥"
                      hint="选填 64 位 Hex 公钥；留空则在首次成功导入租约时自动锁定签发方公钥"
                    >
                      <div className={s.inlineForm}>
                        <Input
                          mono
                          value={trustedPubKey}
                          onChange={(e) => setTrustedPubKey(e.target.value)}
                          placeholder="64 位 Hex Ed25519 公钥（留空则自动锁定）"
                        />
                        <Button icon={<ShieldCheck />} loading={savingPubKey} onClick={handleSaveTrustedPubKey}>
                          保存信任公钥
                        </Button>
                      </div>
                    </Field>
                  </div>
                </Panel>
              )}
            </div>
          )}
        </div>
      ) : null}
    </Page>
  );
}
