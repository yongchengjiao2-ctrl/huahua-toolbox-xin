/* 收款渠道状态与收费上线检查：只从接口读取，读不到就写明「读不到」，不写死为通过。
 *
 * 收款渠道状态（每张卡）
 *  - 未配置：后端没有这个渠道，或没有填完商户号和密钥（providers[].configured=false）
 *  - 已配置待验证：已保存配置，但未启用；或已启用但还没有任何证据证明能收款
 *  - 可用：已启用，并且有一笔经该渠道到账的真实订单，或本次登录内「验证配置」通过
 *  - 异常：最近一条支付回调被拒绝（notifications.status=rejected），或「验证配置」未通过
 * 「验证配置」的结果后端不保存，所以存在 sessionStorage（按配置版本号），换配置版本即失效。
 */
import type { Tone } from "@hh/ui";
import { api, finance } from "@/api/endpoints";
import type {
  AntibotConfig,
  CatalogResponse,
  CutBillingRow,
  DiagnoseResult,
  EmailConfig,
  FinanceRow,
  PaymentNotification,
  PaymentProvider,
  PaymentProvidersResponse,
  RuntimeMode,
} from "@/api/types";
import { isManual, openCutReviews } from "@/lib/billing";
import { isOpen, draftOf, KINDS, MODE_LABEL, needsOf, soundApi, type SoundConfig } from "@/lib/sound";
import type { PageKey } from "@/nav";

export type ChannelKey = "wechat_native" | "alipay" | "epay" | "crypto" | "manual";
export type ChannelStatus = "none" | "pending" | "ok" | "error";
export const CHANNEL_STATUS: Record<ChannelStatus, { label: string; tone: Tone }> = {
  none: { label: "未配置", tone: "neutral" },
  pending: { label: "已配置待验证", tone: "warning" },
  ok: { label: "可用", tone: "success" },
  error: { label: "异常", tone: "danger" },
};

export interface ChannelState {
  key: ChannelKey;
  name: string;
  status: ChannelStatus;
  /** 为什么是这个状态 */
  reason: string;
  provider?: PaymentProvider;
  enabled: boolean;
  /** 后端是否提供这个渠道（易支付、加密货币：本站点网关未登记） */
  supported: boolean;
  last?: FinanceRow;
  credited: number;
  lastNotice?: PaymentNotification;
  verify?: Verified;
}

interface Verified {
  passed: boolean;
  at: string;
  version: number;
  summary: string;
}
const VERIFY_KEY = "hh-admin-ui05-verified";
export function readVerified(): Record<string, Verified> {
  try {
    return JSON.parse(sessionStorage.getItem(VERIFY_KEY) || "{}");
  } catch {
    return {};
  }
}
export function saveVerified(id: string, version: number, r: DiagnoseResult) {
  const all = readVerified();
  all[id] = { passed: r.passed, at: r.checkedAt || new Date().toISOString(), version, summary: r.summary || "" };
  try {
    sessionStorage.setItem(VERIFY_KEY, JSON.stringify(all));
  } catch {
    /* 隐私模式 */
  }
}

export interface ChannelData {
  providers: PaymentProvidersResponse;
  catalog: CatalogResponse;
  notifications: PaymentNotification[];
  orders: FinanceRow[];
}

export async function loadChannelData(): Promise<ChannelData> {
  const [providers, catalog, notifications, p1, p2] = await Promise.all([
    finance.providers(),
    api.catalog(),
    finance.notifications().catch(() => [] as PaymentNotification[]),
    api.finance({ kind: "orders", page: 1 }),
    api.finance({ kind: "orders", page: 2 }).catch(() => null),
  ]);
  return { providers, catalog, notifications, orders: [...p1.Rows, ...(p2?.Rows || [])] };
}

const ONLINE: { key: ChannelKey; name: string }[] = [
  { key: "wechat_native", name: "微信支付" },
  { key: "alipay", name: "支付宝" },
];

export function channelStates(d: ChannelData): ChannelState[] {
  const verified = readVerified();
  const out: ChannelState[] = ONLINE.map(({ key, name }) => {
    const p = d.providers.providers.find((x) => x.id === key);
    const rows = d.orders.filter((r) => r.Channel === key && !isManual(r));
    const credited = rows.filter((r) => r.Status === "credited" && !r.Issue).length;
    const notices = d.notifications.filter((n) => n.providerId === key).sort((a, b) => (b.createdAt || "").localeCompare(a.createdAt || ""));
    const v = p && verified[key]?.version === p.version ? verified[key] : undefined;
    const s: ChannelState = { key, name, provider: p, enabled: !!p?.enabled, supported: !!p, credited, last: rows[0], lastNotice: notices[0], verify: v, status: "none", reason: "" };
    if (!p) s.reason = "后端没有返回这个渠道";
    else if (!p.configured) s.reason = "还没有填完商户号和密钥，用户付款时看不到这个渠道";
    else if (notices[0]?.status === "rejected") {
      s.status = "error";
      s.reason = `最近一条支付回调被拒绝：${notices[0].error || "验签或金额不符"}`;
    } else if (v && !v.passed) {
      s.status = "error";
      s.reason = `验证配置未通过：${v.summary || "请检查密钥"}`;
    } else if (!p.enabled) {
      s.status = "pending";
      s.reason = "配置已保存，但没有启用";
    } else if (credited > 0 || v?.passed) {
      s.status = "ok";
      s.reason = credited > 0 ? `已有 ${credited} 笔经此渠道到账` : "本次登录内验证配置通过";
    } else {
      s.status = "pending";
      s.reason = "已启用，还没有到账记录：点「验证配置」或等第一笔真实到账";
    }
    return s;
  });
  for (const [key, name] of [
    ["epay", "易支付"],
    ["crypto", "加密货币"],
  ] as const) {
    out.push({
      key,
      name,
      status: "none",
      enabled: false,
      supported: false,
      credited: 0,
      reason: "本站点的收款网关只开放微信、支付宝直连（后端没有登记这个渠道），后台无法配置",
    });
  }
  const st = d.catalog.settings;
  const manualRows = d.orders.filter((r) => isManual(r));
  const manual: ChannelState = {
    key: "manual",
    name: "人工转账",
    enabled: !!st.manualEnabled,
    supported: true,
    credited: manualRows.filter((r) => r.Status === "credited" && !r.Issue).length,
    last: manualRows[0],
    status: "none",
    reason: "",
  };
  if (!st.manualEnabled) manual.reason = "未开启：用户下单页不显示人工转账";
  else if (!st.adminContact) {
    manual.status = "pending";
    manual.reason = "已开启，但没有填写收款联系方式，用户不知道转给谁";
  } else {
    manual.status = "ok";
    manual.reason = "已开启：用户申报后，在「订单与充值」逐笔核实到账";
  }
  out.push(manual);
  return out;
}

/* ---------------- 收费上线检查 ---------------- */
export type CheckState = "pass" | "warn" | "fail" | "unknown";
export interface LaunchCheck {
  key: string;
  title: string;
  state: CheckState;
  /** 当前值（来自接口） */
  value: string;
  why: string;
  action: { label: string; page: PageKey };
}
export interface LaunchResult {
  checks: LaunchCheck[];
  /** 声音设计单独开关、单独定价，不算在 7 项里 */
  sound: LaunchCheck;
  ready: number;
  at: string;
  channels: ChannelState[];
}

async function pricingCoverage() {
  const apps = (await finance.applications()).filter((a) => a.status === "published");
  const feats = (await Promise.all(apps.map((a) => finance.features(a.appId).catch(() => [])))).flat().filter((f) => f.billing === "gateway" && !f.hidden);
  const configs = await Promise.all(feats.map((f) => finance.price(f.appId, f.featureId).catch(() => null)));
  let priced = 0;
  const missing: string[] = [];
  feats.forEach((f, i) => {
    const c = configs[i];
    const r = c?.rule;
    const has = !!c && (c.free || r?.baseMicros != null || Object.keys(r?.serviceMicros || {}).length > 0 || Object.keys(r?.schemeMicros || {}).length > 0 || (c.models || []).some((m) => m.micros > 0));
    if (has) priced++;
    else missing.push(f.name);
  });
  return { priced, total: feats.length, missing, features: feats };
}

async function workflowState(featureIds: string[]) {
  const base = await finance.configRelease();
  const per = await Promise.all(featureIds.map((id) => finance.configRelease(id).catch(() => null)));
  let pending = 0;
  let errors = 0;
  for (const r of per) {
    if (!r) continue;
    if (r.DraftError) errors++;
    pending += r.DraftImpact.filter((x) => x.Status !== "保留").length;
  }
  return { live: base.Current.length, revision: base.Live.Revision, pending, errors };
}

/** 失败退回与重复冻结：后端没有开关，只能用剪辑结算记录核对实际效果 */
export function refundEvidence(rows: CutBillingRow[]) {
  const settled = rows.filter((r) => r.bill.ledgerId);
  const failed = settled.filter((r) => r.bill.outcome && r.bill.outcome !== "applied");
  const leaked = failed.filter((r) => r.bill.chargedMicros > 0 || r.bill.releasedMicros < r.held);
  return { total: rows.length, settled: settled.length, failed: failed.length, leaked: leaked.length, open: openCutReviews(rows) };
}

function soundCheck(c: SoundConfig | null): LaunchCheck {
  const row = { key: "sound", title: "声音设计", action: { label: "去声音设计", page: "sound" as const } };
  const why = "它有自己的开关和单价，不影响上面 7 项。没填单价的类别不会开放。";
  if (!c) return { ...row, why, state: "unknown", value: "读取失败，服务器可能还没更新" };
  const d = draftOf(c);
  const needs = needsOf(c, d);
  const open = KINDS.filter(({ id }) => isOpen(d, id)).length;
  return {
    ...row,
    why,
    state: c.mode === "live" && !needs.length ? "pass" : "warn",
    value: `当前：${MODE_LABEL[c.mode]} · ${needs.length ? "还差：" + needs.map((n) => n.label).join("、") : `条件已齐，开放 ${open} 类`}`,
  };
}

export async function loadLaunch(): Promise<LaunchResult> {
  const [chData, runtime, mail, antibot, cut, coverage, sound] = await Promise.all([
    loadChannelData(),
    api.runtimeMode().catch(() => null as RuntimeMode | null),
    finance.emailConfig().catch(() => null as EmailConfig | null),
    finance.antibot().catch(() => null as AntibotConfig | null),
    finance.cutBilling().catch(() => null as CutBillingRow[] | null),
    pricingCoverage().catch(() => null),
    soundApi.config().catch(() => null),
  ]);
  const flows = await workflowState((coverage?.features || []).filter((f) => f.appId === "cut").map((f) => f.featureId)).catch(() => null);
  const channels = channelStates(chData);
  const checks: LaunchCheck[] = [];

  const ok = channels.filter((c) => c.status === "ok");
  const pend = channels.filter((c) => c.status === "pending" || c.status === "error");
  checks.push({
    key: "channel",
    title: "至少一个收款渠道可用",
    state: ok.length ? "pass" : pend.length ? "warn" : "fail",
    value: ok.length ? `可用：${ok.map((c) => c.name).join("、")}` : pend.length ? `${pend.map((c) => `${c.name}${c.status === "error" ? "异常" : "待验证"}`).join("、")}` : "五个渠道都未配置",
    why: "没有可用渠道，用户下单后无法付款，也就没有任何到账。",
    action: { label: "去配置收款渠道", page: "payments" },
  });

  const cat = chData.catalog;
  const paidPlans = cat.plans.filter((p) => p.id !== "free" && p.priceFen > 0);
  const members = cat.products.filter((p) => p.kind === "membership" && p.enabled);
  const packs = cat.products.filter((p) => p.kind === "points_pack" && p.enabled);
  checks.push({
    key: "catalog",
    title: "会员档位和积分套餐已发布",
    state: members.length && packs.length && paidPlans.length ? "pass" : members.length || packs.length ? "warn" : "fail",
    value: `付费档位 ${paidPlans.length} 个 · 在售会员商品 ${members.length} 个 · 在售积分包 ${packs.length} 个`,
    why: "档位和套餐保存即对用户生效；没有在售商品时，下单页是空的。",
    action: { label: "去价格中心", page: "pricing" },
  });

  checks.push(
    coverage
      ? {
          key: "price",
          title: "功能已定价",
          state: coverage.total && coverage.priced === coverage.total ? "pass" : coverage.priced ? "warn" : "fail",
          value: `${coverage.priced}/${coverage.total} 项` + (coverage.missing.length ? ` · 未定价：${coverage.missing.slice(0, 3).join("、")}${coverage.missing.length > 3 ? ` 等 ${coverage.missing.length} 项` : ""}` : ""),
          why: "未定价的 AI 功能无法报价，用户点了也不能扣费执行。",
          action: { label: "去设置功能单价", page: "pricing" },
        }
      : { key: "price", title: "功能已定价", state: "unknown", value: "读取功能目录或单价失败", why: "未定价的 AI 功能无法报价。", action: { label: "去价格中心", page: "pricing" } },
  );

  checks.push(
    flows
      ? {
          key: "flow",
          title: "剪辑方案已发布",
          state: flows.live > 0 && flows.pending === 0 ? "pass" : flows.live > 0 ? "warn" : "fail",
          value: flows.live > 0 ? `线上 ${flows.live} 个方案 · 发布版本 ${flows.revision}` + (flows.pending ? ` · ${flows.pending} 个待发布` : " · 没有待发布改动") : `线上没有已发布方案` + (flows.pending ? ` · ${flows.pending} 个待发布` : ""),
          why: "客户端只执行已发布的方案；草稿里的改动用户看不到。",
          action: { label: "去发布方案", page: "features" },
        }
      : { key: "flow", title: "剪辑方案已发布", state: "unknown", value: "读取配置发布中心失败", why: "客户端只执行已发布的方案。", action: { label: "去发布方案", page: "features" } },
  );

  const MODE: Record<string, string> = { off: "关闭", test: "管理员测试", live: "正式运营" };
  checks.push({
    key: "runtime",
    title: "AI 运行模式为「正式运营」",
    state: !runtime ? "unknown" : runtime.mode === "live" ? "pass" : runtime.mode === "test" ? "warn" : "fail",
    value: runtime ? `当前：${MODE[runtime.mode] || runtime.mode}${runtime.hardLocked ? "（启动参数锁定）" : ""}` : "读取运行模式失败",
    why: "关闭时不接任何 AI 任务；管理员测试只对测试账号放行且不收费。切到正式运营需要你确认。",
    action: { label: "去切换运行模式", page: "runtime" },
  });

  const ev = cut ? refundEvidence(cut) : null;
  checks.push(
    ev
      ? {
          key: "refund",
          title: "失败会退回积分",
          state: ev.leaked || ev.open ? "fail" : ev.settled ? "pass" : "unknown",
          value: ev.total
            ? `剪辑任务 ${ev.total} 个 · 已结算 ${ev.settled} · 没有完成的 ${ev.failed} 个${ev.leaked ? `里有 ${ev.leaked} 个未足额退回` : "都已退回"}` + (ev.open ? ` · 有 ${ev.open} 个结算异常，要处理` : "")
            : "还没有剪辑任务，无法从记录核对",
          why: "失败、取消都会自动退回，同一个任务只扣一次。这一项按真实的剪辑任务核对，有过任务后才能判断。",
          action: { label: "去看剪辑结算", page: "ledger" },
        }
      : { key: "refund", title: "失败会退回积分", state: "unknown", value: "读取剪辑结算失败", why: "失败、取消都会自动退回。这一项要读到剪辑任务记录才能核对。", action: { label: "去看剪辑结算", page: "ledger" } },
  );

  const mailOk = !!mail?.configured;
  const botOk = !!antibot?.enabled && !!antibot?.requireOnRegister;
  checks.push({
    key: "signup",
    title: "邮箱验证和防刷已配置",
    state: !mail && !antibot ? "unknown" : mailOk && botOk ? "pass" : mailOk || botOk ? "warn" : "fail",
    value: [mail ? (mailOk ? `邮箱验证码：${mail.sender || mail.host}` : "邮箱验证码：未配置 SMTP") : "邮箱配置读取失败", antibot ? (botOk ? "防刷：已开启，注册需验证" : antibot.enabled ? "防刷：已开启，注册不验证" : "防刷：未开启") : "防刷配置读取失败"].join(" · "),
    why: "首月免费和注册赠分会被批量注册薅走；邮箱验证和注册防刷能挡住大部分。",
    action: { label: "去系统与审计", page: "system" },
  });

  return { checks, sound: soundCheck(sound), ready: checks.filter((c) => c.state === "pass").length, at: new Date().toISOString(), channels };
}
