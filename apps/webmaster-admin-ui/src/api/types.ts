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
export interface BusinessReport {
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
  items: { order: RechargeOrder; review?: Record<string, unknown> | null }[];
}

/** GET /api/v1/cut/admin/runtime-mode */
export interface RuntimeMode {
  mode: "off" | "test" | "live" | string;
  rev: number;
  testerId: string;
  managed: boolean;
  hardLocked: boolean;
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
