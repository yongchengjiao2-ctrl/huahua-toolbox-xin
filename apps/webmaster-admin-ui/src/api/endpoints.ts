/* 旧后台用到的全部 /api/v1 接口（grep -ohE "/api/v1/[a-zA-Z0-9_/-]+" apps/webmaster-admin/*.js，共 58 条）。
 * UI-04 实现：鉴权、总览、用户与会员、全局搜索需要的接口（下方 api.*）。
 * 其余接口在 ENDPOINTS 里登记了用途和归属任务，类型在 UI-05 / UI-06 补到 types.ts。
 */
import { download, request } from "./client";
import type {
  AccessResponse,
  AntibotConfig,
  ApplicationItem,
  CatalogPlan,
  CatalogProduct,
  ConfigRelease,
  CutBillingRow,
  CutOrderDetail,
  CutOrderList,
  DiagnoseResult,
  EmailConfig,
  EntitlementRule,
  FeatureItem,
  LedgerReport,
  ManualReview,
  PaymentNotification,
  PaymentProvidersResponse,
  PointsBillingState,
  PriceConfig,
  PriceRule,
  ReviewResult,
  WalletChangeInput,
  WalletChangeResponse,
  WalletSourcesResponse,
  WorkflowList,
  AdminWallet,
  BusinessReport,
  CatalogResponse,
  DashboardResponse,
  FinanceResponse,
  LedgerDetail,
  LoginDetail,
  LoginResponse,
  LookupResponse,
  MeResponse,
  OpsBoardResponse,
  OrderDetail,
  ReviewCount,
  ReviewQueueResponse,
  RuntimeMode,
  SummaryResponse,
  UsersBoardResponse,
  WorkspacePage,
} from "./types";

export type Owner = "UI-04" | "UI-05" | "UI-06" | "AE-02" | "SD-03";
export interface EndpointInfo {
  path: string;
  methods: string;
  use: string;
  /** 新后台中的页面 */
  page: string;
  owner: Owner;
  /** UI-04 已封装成带类型的函数 */
  typed?: boolean;
}

/** 接口登记表（与报告「接口映射表」一致） */
export const ENDPOINTS: EndpointInfo[] = [
  // 鉴权
  { path: "/api/v1/auth/login", methods: "POST", use: "管理员账号密码登录", page: "登录", owner: "UI-04", typed: true },
  { path: "/api/v1/portal/auth/login", methods: "POST", use: "登录回退（门户账号）", page: "登录", owner: "UI-04", typed: true },
  { path: "/api/v1/auth/me", methods: "GET", use: "当前账号与角色", page: "全局", owner: "UI-04", typed: true },
  { path: "/api/v1/webmaster/access", methods: "GET", use: "非 admin 账号的后台岗位", page: "全局", owner: "UI-04", typed: true },
  // 总览 / 角标
  { path: "/api/v1/webmaster/dashboard", methods: "GET", use: "KPI 计数、档位人数、待办角标、维护提醒、运行版本", page: "总览、导航角标、通知", owner: "UI-04", typed: true },
  { path: "/api/v1/webmaster/ops-board", methods: "GET", use: "运营看板：今日失败任务、客服待回复、待核实", page: "总览·待处理", owner: "UI-04", typed: true },
  { path: "/api/v1/webmaster/business-report", methods: "GET", use: "区间实收、退款、积分消耗、调用、成本、毛利；CSV 导出", page: "总览、经营报表", owner: "UI-04", typed: true },
  { path: "/api/v1/webmaster/recharge/finance", methods: "GET", use: "订单与流水列表、今日实收、待核实金额；订单号搜索", page: "总览·最新订单、收入构成、Ctrl K", owner: "UI-04", typed: true },
  { path: "/api/v1/webmaster/recharge/reviews", methods: "GET POST", use: "待核实充值数（count=1）；核实 / 驳回 / 代充（POST 属 UI-05）", page: "导航角标、总览、订单与充值", owner: "UI-04", typed: true },
  { path: "/api/v1/cut/admin/", methods: "GET PUT POST", use: "剪辑网关管理前缀；runtime-mode 用于导航「运行模式」角标", page: "导航、运行模式", owner: "UI-04", typed: true },
  // 用户与会员
  { path: "/api/v1/webmaster/users/board", methods: "GET", use: "用户列表（档位、到期、登录、设备、版本）", page: "用户与会员、Ctrl K", owner: "UI-04", typed: true },
  { path: "/api/v1/webmaster/users/workspace", methods: "GET", use: "用户抽屉分栏（wallet / orders / ledger / tasks / logins）；lookup 按订单号、任务号找用户", page: "用户抽屉、Ctrl K", owner: "UI-04", typed: true },
  { path: "/api/v1/admin/users/revoke", methods: "POST", use: "强制下线 / 禁用 / 恢复账号", page: "用户抽屉", owner: "UI-04", typed: true },
  { path: "/api/v1/admin/users/reset-password", methods: "POST", use: "重置用户密码（仅站长）", page: "用户与会员", owner: "UI-04", typed: true },
  { path: "/api/v1/portal/admin/membership/grant", methods: "POST", use: "手动赠送 30 天会员", page: "用户抽屉", owner: "UI-04", typed: true },
  { path: "/api/v1/portal/admin/membership/catalog", methods: "GET PUT", use: "档位与套餐（GET 用于商品分类；PUT 属价格中心）", page: "总览·收入构成、价格中心", owner: "UI-04", typed: true },
  { path: "/api/v1/webmaster/support/sessions", methods: "GET", use: "客服会话列表；summaryUserId 用于用户抽屉", page: "用户抽屉、客服与反馈", owner: "UI-04", typed: true },
  { path: "/api/v1/webmaster/bugs", methods: "GET POST", use: "Bug 反馈；summaryUserId 用于用户抽屉", page: "用户抽屉、客服与反馈", owner: "UI-04", typed: true },
  { path: "/api/v1/webmaster/contact/tickets", methods: "GET POST", use: "联系工单；summaryUserId 用于用户抽屉", page: "用户抽屉、客服与反馈", owner: "UI-04", typed: true },
  { path: "/api/v1/cut/admin-ui/", methods: "GET", use: "剪辑接口管理页（消费明细交接，sessionStorage cut.admin.token）", page: "用户抽屉「查看消费明细」", owner: "UI-04", typed: true },
  // UI-05 财务
  { path: "/api/v1/webmaster/wallet/changes", methods: "GET POST", use: "赠分、调整、退分、冲正、现金退款登记", page: "积分账本", owner: "UI-05", typed: true },
  { path: "/api/v1/webmaster/cut-billing", methods: "GET", use: "剪辑结算与对账", page: "积分账本", owner: "UI-05", typed: true },
  { path: "/api/v1/webmaster/cut-orders", methods: "GET", use: "剪辑消费订单（按用户或编号）", page: "订单与充值、用户抽屉", owner: "UI-05", typed: true },
  { path: "/api/v1/webmaster/feature-prices", methods: "GET PUT", use: "功能单价", page: "价格中心", owner: "UI-05", typed: true },
  { path: "/api/v1/admin/entitlement/rules", methods: "GET POST", use: "工具收费规则", page: "价格中心", owner: "UI-05", typed: true },
  { path: "/api/v1/admin/entitlement/rules/batch", methods: "POST", use: "批量设置工具档位", page: "价格中心", owner: "UI-05", typed: true },
  { path: "/api/v1/admin/payment/providers", methods: "GET", use: "收款渠道列表", page: "收款渠道", owner: "UI-05", typed: true },
  { path: "/api/v1/admin/payment/providers/save", methods: "POST", use: "保存收款渠道", page: "收款渠道", owner: "UI-05", typed: true },
  { path: "/api/v1/admin/payment/sandbox", methods: "POST", use: "测试支付开关", page: "收款渠道", owner: "UI-05", typed: true },
  { path: "/api/v1/payment/notify/", methods: "（不调用）", use: "回调地址展示", page: "收款渠道", owner: "UI-05", typed: true },
  // UI-05 新增使用（旧版 app.js 未直接调用，但接口已存在）
  { path: "/api/v1/admin/payment/providers/{id}/diagnose", methods: "POST", use: "验证已保存配置（drill=1 为隔离环境协议演练，不入账）", page: "收款渠道、收费上线检查", owner: "UI-05", typed: true },
  { path: "/api/v1/admin/payment/notifications", methods: "GET", use: "最近 50 条支付回调（最近一笔交易、异常判定）", page: "收款渠道", owner: "UI-05", typed: true },
  // UI-06 其余
  { path: "/api/v1/webmaster/", methods: "GET", use: "通用前缀（features/{id} 等拼接路径）", page: "功能与剪辑方案", owner: "UI-06" },
  { path: "/api/v1/webmaster/features", methods: "GET POST PUT", use: "功能目录与编辑器", page: "功能与剪辑方案", owner: "UI-06" },
  { path: "/api/v1/webmaster/applications", methods: "GET", use: "应用与前端位置", page: "功能与剪辑方案", owner: "UI-06" },
  { path: "/api/v1/webmaster/resources", methods: "GET", use: "内容与资源映射", page: "网站、版本与公告", owner: "UI-06" },
  { path: "/api/v1/webmaster/cut-progress", methods: "GET", use: "剪辑任务进度", page: "渠道、模型与成本", owner: "UI-06" },
  { path: "/api/v1/webmaster/config-release", methods: "GET POST", use: "配置发布中心", page: "系统与审计", owner: "UI-06" },
  { path: "/api/v1/webmaster/config-drafts/", methods: "GET PUT", use: "配置草稿", page: "系统与审计", owner: "UI-06" },
  { path: "/api/v1/webmaster/config-drafts/compile", methods: "POST", use: "草稿校验编译", page: "系统与审计", owner: "UI-06" },
  { path: "/api/v1/webmaster/version-status", methods: "GET", use: "官网与客户端版本一致性", page: "网站、版本与公告", owner: "UI-06" },
  { path: "/api/v1/webmaster/sync-devices", methods: "GET POST", use: "同步设备", page: "系统与审计", owner: "UI-06" },
  { path: "/api/v1/webmaster/announcements", methods: "GET POST DELETE", use: "公告管理", page: "网站、版本与公告", owner: "UI-06" },
  { path: "/api/v1/site/announcements", methods: "GET", use: "公开公告（用户抽屉也显示）", page: "网站、版本与公告", owner: "UI-06" },
  { path: "/api/v1/webmaster/support/messages", methods: "GET", use: "会话消息", page: "客服与反馈", owner: "UI-06" },
  { path: "/api/v1/webmaster/support/reply", methods: "POST", use: "客服回复", page: "客服与反馈", owner: "UI-06" },
  { path: "/api/v1/webmaster/support/status", methods: "POST", use: "会话状态", page: "客服与反馈", owner: "UI-06" },
  { path: "/api/v1/webmaster/support/upload", methods: "POST", use: "客服附件上传", page: "客服与反馈", owner: "UI-06" },
  { path: "/api/v1/webmaster/contact/config", methods: "GET PUT", use: "联系我们资料", page: "客服与反馈", owner: "UI-06" },
  { path: "/api/v1/portal/admin/overview", methods: "GET", use: "门户站点配置（音乐、影视源）", page: "网站、版本与公告", owner: "UI-06" },
  { path: "/api/v1/portal/admin/site-config", methods: "PUT", use: "保存站点配置", page: "网站、版本与公告", owner: "UI-06" },
  { path: "/api/v1/portal/admin/oauth-config", methods: "GET PUT", use: "第三方登录配置", page: "系统与审计", owner: "UI-06" },
  { path: "/api/v1/portal/admin/email-config", methods: "GET PUT", use: "邮箱验证 SMTP", page: "系统与审计", owner: "UI-06" },
  { path: "/api/v1/site-admin/antibot/config", methods: "GET PUT", use: "防刷配置", page: "系统与审计", owner: "UI-06" },
  { path: "/api/v1/site-admin/releases", methods: "GET", use: "客户端版本列表", page: "网站、版本与公告", owner: "UI-06" },
  { path: "/api/v1/site-admin/releases/upload", methods: "POST", use: "上传安装包", page: "网站、版本与公告", owner: "UI-06" },
  { path: "/api/v1/cut/admin/channels", methods: "GET", use: "剪辑渠道", page: "渠道、模型与成本", owner: "UI-06" },
  { path: "/api/v1/cut/admin/edit-skills", methods: "GET POST", use: "剪辑 Skill", page: "功能与剪辑方案", owner: "UI-06" },
  { path: "/api/v1/webmaster/agent-skills", methods: "GET", use: "Agent Skill 的状态、工具、模型、价格、调用成本与任务", page: "Agent Skill", owner: "AE-02" },
  { path: "/api/v1/webmaster/agent-skills/stop", methods: "POST", use: "中止进行中的任务，走现有取消与退回", page: "Agent Skill", owner: "AE-02" },
  { path: "/api/v1/cut/admin/operations", methods: "GET", use: "剪辑调用记录（旧版用户列表的消费摘要）", page: "渠道、模型与成本", owner: "UI-06" },
  { path: "/api/v1/cut/admin/route-health", methods: "GET", use: "路由健康", page: "渠道、模型与成本", owner: "UI-06" },
  { path: "/api/v1/cut/admin/sound/config", methods: "GET PUT", use: "声音设计的模式、接口、单价；密钥只写不读", page: "声音设计", owner: "SD-03", typed: true },
  { path: "/api/v1/cut/admin/sound/check", methods: "POST", use: "检测接口密钥、临时存放（不产生模型费用）", page: "声音设计", owner: "SD-03", typed: true },
  { path: "/api/v1/cut/admin/sound/users", methods: "GET", use: "搜索测试账号", page: "声音设计", owner: "SD-03", typed: true },
  { path: "/api/v1/cut/admin/sound/orders", methods: "GET", use: "声音设计订单", page: "声音设计", owner: "SD-03", typed: true },
  { path: "/api/v1/cut/admin/sound/usage", methods: "GET", use: "声音设计用量与估算成本", page: "声音设计、经营报表、积分账本", owner: "SD-03", typed: true },
  { path: "/api/v1/cut/admin/workflows", methods: "GET", use: "剪辑方案（按功能）", page: "功能与剪辑方案", owner: "UI-06" },
];

/* ---------------- UI-04 已实现的接口函数 ---------------- */
export type Section = "wallet" | "orders" | "ledger" | "tasks" | "logins";

export const api = {
  login: (username: string, password: string) => request<LoginResponse>("/api/v1/auth/login", { json: { username, password } }),
  portalLogin: (account: string, password: string) => request<LoginResponse>("/api/v1/portal/auth/login", { json: { account, password } }),
  me: () => request<MeResponse>("/api/v1/auth/me"),
  access: () => request<AccessResponse>("/api/v1/webmaster/access"),

  dashboard: () =>
    request<DashboardResponse>("/api/v1/webmaster/dashboard").then((r) => ({
      ...r,
      dashboard: { ...r.dashboard, maintenanceItems: r.dashboard.maintenanceItems || [], recentActivities: r.dashboard.recentActivities || [] },
    })),
  opsBoard: () =>
    request<OpsBoardResponse>("/api/v1/webmaster/ops-board").then((r) => ({ ...r, cards: (r.cards || []).map((c) => ({ ...c, Rows: c.Rows || [] })) })),
  // Go 的空切片会序列化成 null：列表字段统一补成 []
  /** groupBy=day（UI-05 增量）：一次请求同时返回整段合计和每天的 Days[] */
  businessReport: (q: { from: string; to: string; page?: number; groupBy?: "day"; userId?: string }) =>
    request<BusinessReport>("/api/v1/webmaster/business-report", { query: { page: 1, ...q } }).then((r) => ({ ...r, Rows: r.Rows || [], Days: r.Days || undefined })),
  exportLedgerCsv: (from: string, to: string) =>
    download("/api/v1/webmaster/business-report", { from, to, view: "ledger", page: 1, format: "csv" }, `花花账单_${from}_${to}.csv`),
  finance: (q: { page?: number; day?: string; user?: string; number?: string; channel?: string; kind?: string } = {}) =>
    request<FinanceResponse>("/api/v1/webmaster/recharge/finance", { query: { page: 1, ...q } }).then((r) => ({ ...r, Rows: r.Rows || [] })),
  reviewCount: () => request<ReviewCount>("/api/v1/webmaster/recharge/reviews", { query: { count: 1 } }),
  reviews: () => request<ReviewQueueResponse>("/api/v1/webmaster/recharge/reviews"),
  runtimeMode: () => request<RuntimeMode>("/api/v1/cut/admin/runtime-mode"),
  catalog: () => request<CatalogResponse>("/api/v1/portal/admin/membership/catalog"),

  usersBoard: () =>
    request<UsersBoardResponse>("/api/v1/webmaster/users/board").then((r) => ({ ...r, users: (r.users || []).map((u) => ({ ...u, failures: u.failures || [] })) })),
  lookup: (number: string) => request<LookupResponse>("/api/v1/webmaster/users/workspace", { query: { lookup: number } }),
  wallet: (userId: string) => request<{ wallet: AdminWallet | null }>("/api/v1/webmaster/users/workspace", { query: { userId, section: "wallet" } }),
  orders: (userId: string, page = 1) =>
    request<WorkspacePage<OrderDetail>>("/api/v1/webmaster/users/workspace", { query: { userId, section: "orders", page, pageSize: 10 } }),
  ledger: (userId: string, page = 1) =>
    request<WorkspacePage<LedgerDetail>>("/api/v1/webmaster/users/workspace", { query: { userId, section: "ledger", page, pageSize: 10 } }),
  tasks: (userId: string, page = 1) => request<WorkspacePage>("/api/v1/webmaster/users/workspace", { query: { userId, section: "tasks", page, pageSize: 10 } }),
  logins: (userId: string, page = 1) =>
    request<WorkspacePage<LoginDetail>>("/api/v1/webmaster/users/workspace", { query: { userId, section: "logins", page, pageSize: 10 } }),
  conversations: (kind: "support/sessions" | "bugs" | "contact/tickets", userId: string) =>
    request<SummaryResponse>("/api/v1/webmaster/" + kind, { query: { summaryUserId: userId } }).then((r) => ({ items: r.items || [] })),

  /** action：rotate_token 强制下线（账号保持正常）· disable 禁用 · restore 恢复 · revoke 撤销（旧版强制下线，需恢复）。reason 与旧版相同 */
  userControl: (userId: string, action: "rotate_token" | "revoke" | "disable" | "restore") =>
    request<Record<string, unknown>>("/api/v1/admin/users/revoke", { json: { userId, action, reason: "站长后台管控操作" } }),
  /** 站长重置普通用户的密码；不传 password 时由服务器生成临时密码，只在这次响应里返回 */
  resetPassword: (userId: string, password?: string) =>
    request<{ ok: boolean; password?: string }>("/api/v1/admin/users/reset-password", { json: password === undefined ? { userId } : { userId, password } }),
  siteInfo: () => request<{ emailConfigured?: boolean; passwordResetEnabled?: boolean }>("/api/v1/portal/site-info"),
  /** 赠送一个月会员（旧版「手动发放」中的 month） */
  grantMonth: (userId: string, note: string) =>
    request<Record<string, unknown>>("/api/v1/portal/admin/membership/grant", { json: { userId, kind: "month", note } }),
};

/* ---------------- UI-05 财务接口 ---------------- */
/** 每次提交生成新的操作编号；同一次提交重试时沿用，后端据此去重（与旧版 retryChange 相同） */
export function operationId() {
  return Array.from(crypto.getRandomValues(new Uint32Array(4))).join("-");
}

export const finance = {
  /** 核实到账 / 驳回 / 主动代充（补单）：POST recharge/reviews，后端写审计（ReceiptDiff） */
  review: (body: Partial<ManualReview> & { action: ManualReview["action"] }) => request<ReviewResult>("/api/v1/webmaster/recharge/reviews", { json: body }),

  /** 可退款 / 可扣回的原流水，以及钱包 */
  walletSources: (userId: string) =>
    request<WalletSourcesResponse>("/api/v1/webmaster/wallet/changes", { query: { userId } }).then((r) => ({ ...r, sources: r.sources || [] })),
  /** 赠分、调整、退分、扣回、现金退款登记：POST wallet/changes，后端写审计（WalletDiff） */
  walletChange: (body: WalletChangeInput) => request<WalletChangeResponse>("/api/v1/webmaster/wallet/changes", { json: body }),

  cutOrders: (userId: string, page = 1) =>
    request<CutOrderList>("/api/v1/webmaster/cut-orders", { query: { userId, page } }).then((r) => ({ ...r, rows: r.rows || [], names: r.names || {} })),
  cutOrder: (id: string, userId = "") =>
    request<CutOrderDetail>("/api/v1/webmaster/cut-orders", { query: { id, userId } }).then((r) => ({ ...r, events: r.events || [], calls: r.calls || [] })),
  cutBilling: () => request<{ rows: CutBillingRow[] | null }>("/api/v1/webmaster/cut-billing").then((r) => (r.rows || []).map((x) => ({ ...x, reviews: x.reviews || [] }))),
  cutBillingAction: (body: { userId: string; taskId: string; action: "retry" | "resolve"; reason: string; note: string }) =>
    request<{ ok: boolean }>("/api/v1/webmaster/cut-billing", { json: body }),

  /** 档位与套餐：PUT 只提交改动的部分（plans / products / settings），与旧版 saveBillingCatalog 相同 */
  saveCatalog: (body: { plans?: CatalogPlan[]; products?: CatalogProduct[]; manualEnabled?: boolean; adminContact?: string; welcomePoints?: number; welcomeBonusFen?: number }) =>
    request<CatalogResponse>("/api/v1/portal/admin/membership/catalog", { method: "PUT", json: body }),

  entitlements: () => request<{ rules: EntitlementRule[] | null }>("/api/v1/admin/entitlement/rules").then((r) => r.rules || []),
  saveEntitlements: (rules: Pick<EntitlementRule, "featureId" | "unlockTier" | "standaloneDownloadable" | "cloudCoreProtected">[]) =>
    request<unknown>("/api/v1/admin/entitlement/rules/batch", { method: "PUT", json: { rules } }),

  applications: () => request<{ items: ApplicationItem[] | null }>("/api/v1/webmaster/applications").then((r) => r.items || []),
  features: (appId: string) => request<{ items: FeatureItem[] | null }>("/api/v1/webmaster/features", { query: { appId } }).then((r) => r.items || []),
  price: (appId: string, featureId: string) => request<PriceConfig>("/api/v1/webmaster/feature-prices", { query: { appId, featureId } }),
  /** 积分收费开关（HC-28）：rev 不符时 409（他人已改） */
  pointsBilling: () => request<PointsBillingState>("/api/v1/webmaster/points-billing"),
  setPointsBilling: (enabled: boolean, rev: number) => request<PointsBillingState>("/api/v1/webmaster/points-billing", { method: "PUT", json: { enabled, rev, confirm: true } }),
  /** 保存价格草稿：revision 不符时 409（他人已改） */
  savePrice: (rule: PriceRule) =>
    request<{ revision: number; draft: boolean }>("/api/v1/webmaster/feature-prices", {
      method: "PUT",
      json: {
        appId: rule.appId,
        featureId: rule.featureId,
        revision: rule.revision,
        unit: rule.unit,
        baseMicros: rule.baseMicros,
        serviceMicros: rule.serviceMicros || {},
        schemeMicros: rule.schemeMicros || {},
        memberMicros: rule.memberMicros || {},
        promotion: rule.promotion,
      },
    }),
  workflows: (featureId: string) => request<WorkflowList>("/api/v1/cut/admin/workflows", { query: { featureId } }).then((r) => ({ ...r, items: r.items || [], issues: r.issues || {} })),
  configRelease: (featureId?: string) =>
    request<ConfigRelease>("/api/v1/webmaster/config-release", { query: { featureId } }).then((r) => ({ ...r, DraftImpact: r.DraftImpact || [], Current: r.Current || [] })),

  providers: () => request<PaymentProvidersResponse>("/api/v1/admin/payment/providers").then((r) => ({ ...r, providers: r.providers || [] })),
  /** 只提交填写了的字段：密钥留空即保留原值（只写不回显） */
  saveProvider: (providerId: string, enabled: boolean, config: Record<string, string>) =>
    request<unknown>("/api/v1/admin/payment/providers/save", { json: { providerId, enabled, config } }),
  diagnose: (providerId: string, drill: boolean) =>
    request<{ ok: boolean; result: DiagnoseResult }>(`/api/v1/admin/payment/providers/${encodeURIComponent(providerId)}/diagnose`, { json: { drill } }).then((r) => r.result),
  notifications: () => request<{ notifications: PaymentNotification[] | null }>("/api/v1/admin/payment/notifications").then((r) => r.notifications || []),
  /** 测试支付开关（本机沙盒通道）：与旧版「沙盒测试」开关相同 */
  sandbox: (enabled: boolean) => request<{ sandboxEnabled: boolean }>("/api/v1/admin/payment/sandbox", { json: { enabled } }),

  /** 积分流水（财务明细）：search 匹配用户 ID / 账号 / 昵称；featureId 按功能 */
  ledger: (q: { from: string; to: string; page?: number; userId?: string; search?: string; featureId?: string }) =>
    request<LedgerReport>("/api/v1/webmaster/business-report", { query: { view: "ledger", page: 1, ...q } }).then((r) => ({ ...r, Rows: r.Rows || [] })),
  exportLedger: (q: { from: string; to: string; search?: string }) =>
    download("/api/v1/webmaster/business-report", { view: "ledger", format: "csv", page: 1, ...q }, `花花积分流水_${q.from}_${q.to}.csv`),

  emailConfig: () => request<EmailConfig>("/api/v1/portal/admin/email-config"),
  antibot: () => request<{ config: AntibotConfig | null }>("/api/v1/site-admin/antibot/config").then((r) => r.config),
};
