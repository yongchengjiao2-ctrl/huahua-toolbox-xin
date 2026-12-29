/* 接口响应类型：按 2026-12-22 本机 core-engine 6.9.21（server 模式）实际响应记录。
 * 字段名保持后端原样（部分接口是 Go 结构体直出的大写字段名）。
 * 标注「未实测」的字段来自旧后台 app.js 的读取方式，本机测试数据里没有出现。
 */

/* ---------------- 鉴权 ---------------- */
export interface AuthUser {
  id: string;
  username: string;
  displayName?: string;
  friendCode?: string;
  role: "admin" | "member" | string;
  status: "active" | "disabled" | string;
  tokenVersion?: number;
  lastLoginAt?: string;
  createdAt?: string;
  updatedAt?: string;
}
/** POST /api/v1/auth/login */
export interface LoginResponse {
  machineId?: string;
  mode?: string;
  token?: string;
  /** /api/v1/portal/auth/login 回退时可能返回 accessToken（旧版兼容） */
  accessToken?: string;
  user?: AuthUser;
}
/** GET /api/v1/auth/me */
export interface MeResponse {
  mode: string;
  user: AuthUser | null;
}
/** GET /api/v1/webmaster/access */
export interface AccessResponse {
  role: "super" | "support" | "finance" | "content" | "release" | "ai" | string;
  userId: string;
  /** 剪辑云端已锁定，云端配置只读（旧服务器没有这个字段） */
  cutReadOnly?: boolean;
}

/* ---------------- 总览 ---------------- */
export interface MaintenanceItem {
  id: string;
  category: string;
  severity: "urgent" | "warning" | "info" | string;
  title: string;
  detail: string;
  metricBadge?: string;
  targetTab?: string;
  actionLabel?: string;
}
export interface Activity {
  id: string;
  kind: string;
  tone: string;
  title: string;
  subtitle?: string;
  surface?: string;
  createdAt: string;
}
export interface DashboardKpis {
  totalUsers: number;
  activeUsers: number;
  disabledUsers: number;
  todayLogins: number;
  totalLogins: number;
  failedLogins: number;
  loginsBySurface: Record<string, number>;
  totalOrders: number;
  paidOrders: number;
  pendingOrders: number;
  totalRevenueYuan: number;
  todayRevenueYuan: number;
  totalGrantedBonusYuan: number;
  /** 键为档位 id：free / pro_monthly / pro_yearly / studio_flagship … */
  tierCounts: Record<string, number>;
  totalTools: number;
  latestReleaseVersion: string;
  openBugs: number;
  inProgressBugs: number;
  fixedBugs: number;
  totalBugs: number;
  waitingSupportSessions: number;
  activeSupportSessions: number;
  openContactTickets: number;
  totalContactTickets: number;
  urgentMaintenanceCount: number;
  warningMaintenanceCount: number;
  [k: string]: unknown;
}
/** GET /api/v1/webmaster/dashboard */
export interface DashboardResponse {
  ok: boolean;
  dashboard: {
    generatedAt: string;
    runtime: { mode: string; version: string; uptimeSeconds: number; goroutines: number; memoryAllocMb: number; dataDir?: string };
    kpis: DashboardKpis;
    website: Record<string, unknown>;
    maintenanceItems: MaintenanceItem[];
    recentActivities: Activity[];
  };
  contactProfile?: Record<string, unknown>;
}

/** GET /api/v1/webmaster/ops-board（运营看板，HH-34） */
export interface OpsRow {
  ID: string;
  Title: string;
  Detail: string;
  /** user / review / cash / support / announcements / cutProgress / cutBilling / businessReport / configRelease / website */
  Action: string;
  At: string;
  Fen: number;
}
export interface OpsCard {
  /** users / members / active / downloads / tasks / failed / cash / issues / pending / news / support / releases */
  Key: string;
  Title: string;
  Period: string;
  Todo: boolean;
  Rows: OpsRow[];
  Total: number;
  Fen: number;
}
export interface OpsBoardResponse {
  at: string;
  cards: OpsCard[];
}

/** GET /api/v1/webmaster/business-report?from&to&page[&view=ledger&format=csv]（HH-33） */
export interface BusinessReportRow {
  At: string;
  User: string;
  Team: string;
  Kind: string;
  Ledger: string;
  Order: string;
  Task: string;
  Model: string;
  Channel: string;
  Status: string;
  ReceivedFen: number;
  RefundFen: number;
  GiftMicros: number;
  GiftFen: number;
  Charged: number;
  Returned: number;
  Available: number;
  Frozen: number;
  CostFen: number | null;
  IncomeFen: number | null;
  [k: string]: unknown;
}
/** business-report?groupBy=day 的每一天（UI-05 增量） */
export interface BusinessDay {
  Day: string;
  ReceivedFen: number;
  RefundFen: number;
  Charged: number;
  Returned: number;
  Calls: number;
  IncomeFen: number | null;
  CostFen: number | null;
  GrossFen: number | null;
}
export interface BusinessReport {
  Days?: BusinessDay[];
  /** 实收（分） */
  ReceivedFen: number;
  RefundFen: number;
  GiftFen: number;
  GiftMicros: number;
  /** 消费（微积分，1 积分 = 1e6） */
  Charged: number;
  /** 退回（微积分） */
  Returned: number;
  NetMicros: number;
  Available: number;
  Frozen: number;
  WalletIncluded: boolean;
  /** AI 调用次数 */
  Calls: number;
  Issues: number;
  MissingCost: number;
  MissingIncome: number;
  KnownIncomeFen: number;
  KnownCostFen: number;
  /** 消费收入（分） */
  IncomeFen: number;
  /** 实际成本（分） */
  CostFen: number;
  /** 估算毛利（分） */
  GrossFen: number;
  Rows: BusinessReportRow[];
  Total?: number;
}

/** GET /api/v1/webmaster/recharge/finance?page&day&user&number&channel&kind */
export interface FinanceLedger {
  id: string;
  userId: string;
  type: string;
  deltaMicros: number;
  giftMicros?: number;
  receivedFen?: number;
  refundFen?: number;
  orderId?: string;
  note?: string;
  createdAt: string;
  subAfterMicros?: number;
  topupAfterMicros?: number;
  reservedAfterMicros?: number;
  referenceId?: string;
  reversalRef?: string;
  reversalMicros?: number;
  scene?: string;
  [k: string]: unknown;
}
export interface FinanceRow {
  At: string;
  UserID: string;
  OrderID: string;
  Merchant: string;
  Trade: string;
  /** manual / wechat_native / alipay / bank_transfer … */
  Channel: string;
  /** 订单：credited / pending_review / pending / created / cancelled；流水：ledger.type */
  Status: string;
  Product: string;
  Issue: string;
  AmountFen: number;
  Ledger: FinanceLedger | null;
  /** UI-05 增量：订单行的商品 ID 与类型；不对应订单的流水行没有这两个字段 */
  ProductID?: string;
  ProductKind?: "membership" | "points_pack" | string;
}
export interface FinanceResponse {
  ReceivedFen: number;
  TodayFen: number;
  RefundedFen: number;
  NetReceivedFen: number;
  GiftMicros: number;
  PendingFen: number;
  Orders: number;
  Paid: number;
  Unpaid: number;
  Pending: number;
  Issues: number;
  Total: number;
  PageSize: number;
  Rows: FinanceRow[];
}

/** GET /api/v1/webmaster/recharge/reviews?count=1 */
export interface ReviewCount {
  pending: number;
}
export interface RechargeOrder {
  id: string;
  merchantOrderNo: string;
  userId: string;
  productId: string;
  productName: string;
  provider: string;
  amountFen: number;
  bonusFen?: number;
  grantMicros?: number;
  giftMicros?: number;
  planId?: string;
  status: string;
  createdAt: string;
  reportedAt?: string;
  receiptChannel?: string;
  [k: string]: unknown;
}
/** GET /api/v1/webmaster/recharge/reviews */
export interface ReviewQueueResponse {
  pending: number;
  actorId: string;
  actorName: string;
  items: { order: RechargeOrder; review?: ManualReview | null }[];
}
/** 核实记录（POST recharge/reviews 的请求体 + 经办人） */
export interface ManualReview {
  action: "confirm" | "reject" | "direct";
  orderId: string;
  userId: string;
  productId: string;
  channel: string;
  tradeNo: string;
  receivedFen: number;
  receivedAt: string;
  reason: string;
  actorId: string;
  reviewedAt: string;
}
export interface ReviewResult {
  order: RechargeOrder;
  replay?: boolean;
  [k: string]: unknown;
}

/** GET /api/v1/cut/admin/runtime-mode */
export interface RuntimeMode {
  mode: "off" | "test" | "live" | string;
  rev: number;
  testerId: string;
  managed: boolean;
  hardLocked: boolean;
  dialogOnly?: boolean;
}

/* ---------------- 用户与会员 ---------------- */
export interface LoginFailure {
  at: string;
  reason: string;
  surface?: string;
  ip?: string;
}
/** GET /api/v1/webmaster/users/board → users[] */
export interface BoardUser {
  id: string;
  username: string;
  displayName?: string;
  role: string;
  status: "active" | string;
  createdAt: string;
  lastLoginAt?: string;
  lastSurface?: string;
  lastIp?: string;
  lastMachineId?: string;
  lastUserAgent?: string;
  machines: number;
  loginCount: number;
  failCount: number;
  failures: LoginFailure[];
  /** 未实测：旧版读取 lastFailure 作为失败提示 */
  lastFailure?: string;
  renewEstimated?: boolean;
  /** trial / pro_monthly / pro_yearly / studio_flagship / expired / admin */
  tier: string;
  tierName: string;
  renewAt?: string;
  daysLeft: number;
  paidTotalYuan: number;
  /** 未实测：绑定邮箱后出现 */
  email?: string;
  /** 未实测：客户端检查更新时上报 */
  clientVersion?: string;
  clientVersionAt?: string;
}
export interface UsersBoardResponse {
  generatedAt: string;
  users: BoardUser[];
}

export interface WalletBalance {
  subscriptionMicros: number;
  topupMicros: number;
  reservedMicros: number;
  giftFen: number;
}
/** GET /api/v1/webmaster/users/workspace?userId&section=wallet */
export interface AdminWallet extends WalletBalance {
  /** UI-05 增量：剩余积分中有实收支撑的部分（来自已到账且实收 > 0 的订单，不含加赠） */
  paidMicros: number;
  /** UI-05 增量：剩余积分中的赠送部分（加赠、会员发放、活动、补偿、沙盒订单等） */
  giftMicros: number;
  /** 旧数据没有积分批次时无法区分来源的余额 */
  unattributedMicros?: number;
  reconciliation?: {
    opening: WalletBalance;
    closing: WalletBalance;
    receivedFen: number;
    refundedFen: number;
    netReceivedFen: number;
    issues: unknown[];
  };
}
export interface EventLinks {
  userId: string | null;
  appId: string | null;
  featureId: string | null;
  channelId: string | null;
  modelId: string | null;
  skillId: string | null;
  taskId: string | null;
  callId: string | null;
  orderId: string | null;
  ledgerId: string | null;
  releaseId: string | null;
}
export interface WorkspaceEvent {
  eventId: string;
  kind: string;
  occurredAt: string;
  status: string;
  links: EventLinks;
}
export interface WorkspacePage<D = Record<string, unknown>> {
  page: { page: number; pageSize: number; total: number; missingLabel: string; items: WorkspaceEvent[] };
  details?: Record<string, D>;
}
export interface OrderDetail {
  merchantOrderNo?: string;
  amountFen?: number;
}
export interface LedgerDetail {
  type?: string;
  deltaMicros?: number;
  giftMicros?: number;
  receivedFen?: number;
  refundFen?: number;
  orderId?: string;
  before?: WalletBalance;
  after?: WalletBalance;
  [k: string]: unknown;
}
export interface LoginDetail {
  surface?: string;
  machineId?: string;
  ip?: string;
  reason?: string;
}
/** GET /api/v1/webmaster/users/workspace?lookup=订单号或任务号 */
export interface LookupResponse {
  owners: Record<string, boolean>;
  unlinked: boolean;
}
/** GET /api/v1/webmaster/support/sessions · bugs · contact/tickets ?summaryUserId=（用户抽屉摘要；本机无数据，字段按旧版读取方式） */
export interface ConversationSummary {
  id: string;
  title?: string;
  status?: string;
  updatedAt?: string;
}
export interface SummaryResponse {
  items: ConversationSummary[];
}

/** GET /api/v1/portal/admin/membership/catalog */
export interface CatalogPlan {
  id: string;
  name: string;
  priceFen: number;
  durationDays: number;
  grantPoints: number;
  bonusFen?: number;
  discountBps: number;
  features: string[];
  [k: string]: unknown;
}
export interface CatalogProduct {
  id: string;
  name: string;
  /** membership / points_pack */
  kind: string;
  planId?: string;
  amountFen: number;
  points?: number;
  bonusPoints?: number;
  bonusFen?: number;
  durationDays?: number;
  badge?: string;
  enabled: boolean;
}
export interface CatalogResponse {
  ok: boolean;
  plans: CatalogPlan[];
  products: CatalogProduct[];
  settings: { manualEnabled: boolean; welcomePoints: number; welcomeBonusFen: number; adminContact?: string };
}

/* ---------------- UI-05 财务 ---------------- */

/** GET /api/v1/webmaster/wallet/changes?userId= */
export interface RefundSource {
  ledgerId: string;
  orderId?: string;
  label: string;
  cashFen: number;
  returnMicros: number;
  reclaimMicros: number;
}
export interface WalletSourcesResponse {
  sources: RefundSource[];
  wallet: AdminWallet | null;
}
export type WalletKind = "promotion" | "membership_gift" | "support_compensation" | "adjustment" | "points_refund" | "order_reversal" | "cash_refund";
export interface WalletChangeInput {
  requestId: string;
  userId: string;
  kind: WalletKind;
  micros: number;
  sourceLedgerId?: string;
  refundFen?: number;
  refundNo?: string;
  note: string;
}
export interface WalletRecord extends WalletChangeInput {
  actorId: string;
  ledgerId: string;
  orderId?: string;
  before: WalletBalance;
  after: WalletBalance;
  createdAt: string;
}
export interface WalletChangeResponse {
  record: WalletRecord;
  replay: boolean;
}

/** cut-orders / cut-billing 的结算结果 */
export interface CutSettlement {
  audioUs?: number;
  /** applied / failed / cancelled / interrupted / expired / timed_out；未结算为空 */
  outcome: string;
  chargedMicros: number;
  releasedMicros: number;
  ledgerId: string;
  at: string;
}
export interface CutMovement {
  id: string;
  /** reserve 冻结 · settle 结算 · refund 解冻 · points_refund 结算后退分 */
  type: string;
  at: string;
  available: number;
  reserved: number;
  source?: string;
}
export interface CutOrder {
  runtimeMode?: string;
  runtimeRev?: number;
  orderId: string;
  taskId: string;
  userId: string;
  featureId: string;
  hash: string;
  at: string;
  /** 确认价（冻结额，微积分） */
  price: number;
  bill: CutSettlement;
  returned: number;
  movements?: CutMovement[];
}
/** GET /api/v1/webmaster/cut-orders?userId=&page= */
export interface CutOrderList {
  rows: CutOrder[];
  names: Record<string, string>;
  total: number;
  charged: number;
  returned: number;
  net: number;
}
export interface CutPriceStep {
  step: string;
  feature: string;
  skills?: { id: string; version: number }[];
  model: string;
  route: string;
  channel: string;
  rate: number;
  unit: string;
  quantity: number;
  final: number;
  ruleRevision?: number;
}
/** GET /api/v1/webmaster/cut-orders?id= */
export interface CutOrderDetail {
  order: CutOrder;
  snapshot: { name: string; plan: { id: string; name?: string; version: number }; revision: number; steps: CutPriceStep[]; quoteId: string } | null;
  events: { phase: string; step?: string; featureId?: string; at: string; elapsedMs: number; retries: number; done?: number; total?: number; error?: string }[];
  calls: { number: number; step: string; feature: string; route: string; channel: string; supplier: string; model: string; reported: string; receipt: string; status: string; http: number; start: string; end?: string }[];
}
/** GET /api/v1/webmaster/cut-billing */
export interface CutBillingRow {
  userId: string;
  taskId: string;
  featureId: string;
  confirmedAt: string;
  reservationId: string;
  runtimeMode?: string;
  testAccess?: boolean;
  held: number;
  bill: CutSettlement;
  /** anomaly 退不回、扣不上、对不上账；cost 积分已结清，只花了模型费用 */
  issue?: "anomaly" | "cost" | "";
  reviews: { reason: string; opened: number; handled: number; actor?: string; note?: string }[] | null;
}

/** GET /api/v1/admin/payment/providers */
export interface PaymentField {
  key: string;
  label: string;
  required: boolean;
  secret: boolean;
  placeholder?: string;
  default?: string;
}
export interface PaymentProvider {
  id: string;
  name: string;
  badge: string;
  checkoutMode: string;
  configured: boolean;
  enabled: boolean;
  version: number;
  configDigest?: string;
  updatedBy?: string;
  updatedAt?: string;
  fields: PaymentField[];
  /** 非密钥字段的当前值；密钥字段永远为空字符串（只写不回显） */
  maskedValues: Record<string, string>;
  hasSecrets: Record<string, boolean>;
}
export interface PaymentProvidersResponse {
  mode: string;
  notifyBaseUrl: string;
  providers: PaymentProvider[];
  sandboxEnabled: boolean;
}
export interface DiagnoseResult {
  providerId: string;
  providerName: string;
  /** live_config：校验已保存配置；crypto_drill：隔离环境的协议演练 */
  mode: string;
  passed: boolean;
  configured: boolean;
  enabled: boolean;
  summary?: string;
  checkedAt?: string;
  durationMs?: number;
  steps?: { key: string; name: string; passed: boolean; durationMs: number; error?: string; detail?: string }[];
}
export interface PaymentNotification {
  id: string;
  providerId: string;
  eventId: string;
  merchantOrderNo?: string;
  orderId?: string;
  providerTradeNo?: string;
  amountFen?: number;
  /** processed / duplicate / rejected */
  status: string;
  error?: string;
  processedAt?: string;
  createdAt: string;
}

/** GET /api/v1/admin/entitlement/rules */
export interface EntitlementRule {
  featureId: string;
  name: string;
  group?: string;
  description?: string;
  /** free_forever / trial_then_paid / paid_only / development */
  unlockTier: string;
  cloudCoreProtected: boolean;
  standaloneDownloadable: boolean;
  displayPriceNote?: string;
  enabled: boolean;
  updatedAt?: string;
}

/** GET /api/v1/webmaster/features?appId= */
export interface FeatureItem {
  appId: string;
  featureId: string;
  name: string;
  /** ai / 其他 */
  category: string;
  capability?: string;
  /** gateway：走网关计费；free：本机免费；account：账号功能 */
  billing: string;
  hidden: boolean;
  revision: number;
  sort?: number;
}
export interface ApplicationItem {
  appId: string;
  name: string;
  status: string;
  [k: string]: unknown;
}

/** GET /api/v1/webmaster/feature-prices?appId&featureId */
export interface PriceRule {
  appId: string;
  featureId: string;
  revision: number;
  unit: string;
  baseMicros: number | null;
  serviceMicros: Record<string, number> | null;
  schemeMicros: Record<string, number> | null;
  memberMicros: Record<string, number> | null;
  promotion: { micros: number; start: string; end: string } | null;
}
export interface PriceConfig {
  rule: PriceRule;
  toolId: string;
  toolTier: string;
  free: boolean;
  plans: CatalogPlan[];
  models: { id: string; name: string; unit: string; micros: number; enabled: boolean }[] | null;
  schemes: { id: string; name: string; serviceIds: string[]; enabled: boolean }[] | null;
  scale: number;
}

/** GET /api/v1/cut/admin/workflows?featureId= */
export interface WorkflowList {
  items: { featureId: string; planId: string; revision: number; steps: unknown[] }[];
  issues: Record<string, string>;
  locked: boolean;
}

/** GET /api/v1/webmaster/config-release[?featureId=]（只用到发布状态相关字段） */
export interface ConfigRelease {
  DraftChanged: boolean;
  DraftError: string;
  DraftImpact: { FeatureID: string; PlanID: string; Status: string }[];
  Live: { Revision: number; At: string; Legacy: boolean; Stable: string[] | null };
  Current: { FeatureID: string; PlanID: string }[];
}

/** GET /api/v1/site-admin/antibot/config */
export interface AntibotConfig {
  enabled: boolean;
  provider: string;
  requireOnRegister: boolean;
  requireOnLogin: boolean;
  requireOnSms: boolean;
  blockFlaggedBots: boolean;
  [k: string]: unknown;
}
/** GET /api/v1/portal/admin/email-config */
export interface EmailConfig {
  configured: boolean;
  host: string;
  sender: string;
}

/** GET /api/v1/webmaster/business-report?view=ledger（财务明细，每页 50 条） */
export interface LedgerRow {
  At: string;
  User: string;
  Team: string;
  /** 流水类型：topup / grant_sub / credited / reserve / settle / refund / points_refund / order_reversal / cash_refund / promotion / adjustment … */
  Kind: string;
  Ledger: string;
  /** 冲正来源流水 */
  Source: string;
  /** 订单内部编号 */
  Order: string;
  /** 剪辑冻结单号 */
  Reservation: string;
  App: string;
  Issue: string;
  ReceivedFen: number;
  RefundFen: number;
  GiftMicros: number;
  GiftFen: number;
  Charged: number;
  Returned: number;
  BeforeMicros: number;
  AfterMicros: number;
  FrozenBefore: number;
  FrozenAfter: number;
  PaidMicros: number;
  ReleasedMicros: number;
  Operator: string;
  Remark: string;
  Account: string;
  Name: string;
  Feature: string;
  Skill: string;
  Task: string;
  Result: string;
  Models: string[] | null;
  CostFen: number | null;
  ProfitFen: number | null;
  testAccess?: boolean;
}
export interface LedgerReport {
  Rows: LedgerRow[];
  Total: number;
  Page: number;
  ReceivedFen: number;
  RefundFen: number;
  PaidMicros: number;
  GiftMicros: number;
  Charged: number;
  Returned: number;
  Available: number;
  Frozen: number;
  LifetimeReceivedFen: number;
  LifetimeRefundFen: number;
  LifetimeNetMicros: number;
}

/** GET / PUT webmaster/points-billing（HC-28） */
export interface PointsBillingState {
  enabled: boolean;
  /** env：没在后台设置过，由环境变量决定；admin：以后台为准；damaged：设置文件损坏，先不扣 */
  source: "env" | "admin" | "damaged";
  rev: number;
  updatedAt?: string | null;
  updatedBy?: string;
  envEnabled: boolean;
  mode: "local" | "server";
  /** 本机版已连接的云端地址，没有连接时为空 */
  cloudServer: string;
  canEdit: boolean;
}
