/* 旧后台用到的全部 /api/v1 接口（grep -ohE "/api/v1/[a-zA-Z0-9_/-]+" apps/webmaster-admin/*.js，共 58 条）。
 * UI-04 实现：鉴权、总览、用户与会员、全局搜索需要的接口（下方 api.*）。
 * 其余接口在 ENDPOINTS 里登记了用途和归属任务，类型在 UI-05 / UI-06 补到 types.ts。
 */
import { download, request } from "./client";
import type {
  AccessResponse,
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

export type Owner = "UI-04" | "UI-05" | "UI-06";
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
  { path: "/api/v1/portal/admin/membership/grant", methods: "POST", use: "手动赠送 30 天会员", page: "用户抽屉", owner: "UI-04", typed: true },
  { path: "/api/v1/portal/admin/membership/catalog", methods: "GET PUT", use: "档位与套餐（GET 用于商品分类；PUT 属价格中心）", page: "总览·收入构成、价格中心", owner: "UI-04", typed: true },
  { path: "/api/v1/webmaster/support/sessions", methods: "GET", use: "客服会话列表；summaryUserId 用于用户抽屉", page: "用户抽屉、客服与反馈", owner: "UI-04", typed: true },
  { path: "/api/v1/webmaster/bugs", methods: "GET POST", use: "Bug 反馈；summaryUserId 用于用户抽屉", page: "用户抽屉、客服与反馈", owner: "UI-04", typed: true },
  { path: "/api/v1/webmaster/contact/tickets", methods: "GET POST", use: "联系工单；summaryUserId 用于用户抽屉", page: "用户抽屉、客服与反馈", owner: "UI-04", typed: true },
  { path: "/api/v1/cut/admin-ui/", methods: "GET", use: "剪辑接口管理页（消费明细交接，sessionStorage cut.admin.token）", page: "用户抽屉「查看消费明细」", owner: "UI-04", typed: true },
  // UI-05 财务
  { path: "/api/v1/webmaster/wallet/changes", methods: "GET POST", use: "赠分、调整、退分、冲正、现金退款登记", page: "积分账本", owner: "UI-05" },
  { path: "/api/v1/webmaster/cut-billing", methods: "GET", use: "剪辑结算与对账", page: "积分账本", owner: "UI-05" },
  { path: "/api/v1/webmaster/cut-orders", methods: "GET", use: "剪辑消费订单（按用户或编号）", page: "订单与充值、用户抽屉", owner: "UI-05" },
  { path: "/api/v1/webmaster/feature-prices", methods: "GET PUT", use: "功能单价", page: "价格中心", owner: "UI-05" },
  { path: "/api/v1/admin/entitlement/rules", methods: "GET POST", use: "工具收费规则", page: "价格中心", owner: "UI-05" },
  { path: "/api/v1/admin/entitlement/rules/batch", methods: "POST", use: "批量设置工具档位", page: "价格中心", owner: "UI-05" },
  { path: "/api/v1/admin/payment/providers", methods: "GET", use: "收款渠道列表", page: "收款渠道", owner: "UI-05" },
  { path: "/api/v1/admin/payment/providers/save", methods: "POST", use: "保存收款渠道", page: "收款渠道", owner: "UI-05" },
  { path: "/api/v1/admin/payment/sandbox", methods: "POST", use: "测试支付开关", page: "收款渠道", owner: "UI-05" },
  { path: "/api/v1/payment/notify/", methods: "（不调用）", use: "回调地址展示", page: "收款渠道", owner: "UI-05" },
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
  { path: "/api/v1/cut/admin/operations", methods: "GET", use: "剪辑调用记录（旧版用户列表的消费摘要）", page: "渠道、模型与成本", owner: "UI-06" },
  { path: "/api/v1/cut/admin/route-health", methods: "GET", use: "路由健康", page: "渠道、模型与成本", owner: "UI-06" },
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
  businessReport: (q: { from: string; to: string; page?: number }) =>
    request<BusinessReport>("/api/v1/webmaster/business-report", { query: { page: 1, ...q } }).then((r) => ({ ...r, Rows: r.Rows || [] })),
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
  /** 赠送一个月会员（旧版「手动发放」中的 month） */
  grantMonth: (userId: string, note: string) =>
    request<Record<string, unknown>>("/api/v1/portal/admin/membership/grant", { json: { userId, kind: "month", note } }),
};

/** 「查看消费明细」：与旧版 openModelConnections(user) 相同的同标签页交接 */
export function openCutBills(token: string, userId: string) {
  sessionStorage.setItem("cut.admin.token", token);
  sessionStorage.setItem("cut.bill.user", userId);
  location.assign("/api/v1/cut/admin-ui/");
}
