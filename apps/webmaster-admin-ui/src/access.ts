/* UI-06：岗位权限与旧版地址映射。
 *
 * 岗位：照搬旧版 app.js 的 duties 表（客服 / 财务 / 内容 / 发布 / AI），每个岗位都能看总览（运营看板）。
 * 后端按 internal/adminaccess/policy.go 的 rules 逐个接口再校验一次，前端只负责不显示、并说明需要哪个岗位。
 *
 * 旧版地址：旧版用 #<tab> 或 ?tab=<tab>（剪辑接口管理页跳回 /admin/?tab=features&featureId=&routeId=）。
 * 新版收到这类地址时换成对应的新页面，见 mapLegacy()。
 */
import type { PageKey } from "@/nav";
import { OPS_KEYS } from "@/pages/canvas/ops-pages";

export type Role = "super" | "support" | "finance" | "content" | "release" | "ai";

export const ROLE_LABEL: Record<Role, string> = {
  super: "站长",
  support: "客服",
  finance: "财务",
  content: "内容",
  release: "发布",
  ai: "AI",
};

/** 旧版 duties[role][2]，换成新版页面与页内分栏。分栏为 undefined 表示整页可见 */
const DUTIES: Record<Exclude<Role, "super">, Partial<Record<PageKey, string[] | undefined>>> = {
  // support: ['support','users','bugs','contact']
  support: { overview: undefined, users: undefined, support: ["chat", "bugs", "contact", "tickets"] },
  // finance: ['plans','users','features','cutBilling','businessReport']（plans 含会员档位与积分流水）；收款渠道、收费上线检查读站长专用接口，只对站长
  finance: { overview: undefined, users: undefined, orders: undefined, ledger: undefined, pricing: undefined, report: undefined, features: ["models"] },
  // content: ['announcements','media','contact']（contact 里只看对外联系方式，看不到留言）
  content: { overview: undefined, website: ["announcements", "media"], support: ["contact", "profile"] },
  // release: ['website','applications','configRelease']
  release: { overview: undefined, website: ["site"], features: ["models", "apps"], agents: ["skills", "publish"], system: ["release"] },
  // ai: ['features','cutProgress'] + canManageAI（渠道与调用记录、提示词偏好）
  ai: { overview: undefined, features: ["models", "prompts", "lab"], agents: ["skills", "tasks"], channels: ["channels", "calls"] },
};

export function isKnownRole(role: string): role is Role {
  return role === "super" || Object.hasOwn(DUTIES, role);
}

/** 当前岗位能否看到某页（某个分栏） */
export function canSee(role: string, page: PageKey, sub?: string): boolean {
  if (role === "super") return true;
  const duty = DUTIES[role as Exclude<Role, "super">];
  if (!duty || !Object.hasOwn(duty, page)) return false;
  const tabs = duty[page];
  return !sub || !tabs || tabs.includes(sub);
}

/** 某页（分栏）需要哪些岗位：用于「无权限」说明 */
export function rolesFor(page: PageKey, sub?: string): string[] {
  const out = ["站长"];
  for (const [role, duty] of Object.entries(DUTIES)) {
    if (!Object.hasOwn(duty, page)) continue;
    const tabs = duty[page as PageKey];
    if (!sub || !tabs || tabs.includes(sub)) out.push(ROLE_LABEL[role as Role]);
  }
  return out;
}

/** 岗位账号写操作的审计原因（与 api/client.ts reasonFor 一致，这里只用于说明） */
export const ROLE_REASON: Record<Role, string> = {
  super: "maintenance",
  support: "support",
  finance: "billing",
  content: "publishing",
  release: "publishing",
  ai: "configuration",
};

/* ---------------- 旧版地址 → 新版页面 ---------------- */
export interface Route {
  page: PageKey;
  sub?: string;
  args?: string[];
}

const LEGACY: Record<string, Route> = {
  overview: { page: "overview" },
  dashboard: { page: "overview" },
  users: { page: "users" },
  members: { page: "users" },
  plans: { page: "orders" },
  membership: { page: "orders" },
  ledger: { page: "ledger" },
  cutBilling: { page: "ledger" },
  bills: { page: "ledger" },
  entitlements: { page: "pricing" },
  payments: { page: "payments" },
  payment: { page: "payments" },
  businessReport: { page: "report" },
  support: { page: "support", sub: "chat" },
  bugs: { page: "support", sub: "bugs" },
  contact: { page: "support", sub: "contact" },
  announcements: { page: "website", sub: "announcements" },
  website: { page: "website", sub: "site" },
  media: { page: "website", sub: "media" },
  configRelease: { page: "system", sub: "release" },
  login: { page: "system", sub: "login" },
  oauth: { page: "system", sub: "login" },
  features: { page: "features", sub: "models" },
  models: { page: "features", sub: "models" },
  applications: { page: "features", sub: "apps" },
  prompts: { page: "features", sub: "prompts" },
  skills: { page: "features", sub: "prompts" },
  canvas: { page: "channels", sub: "channels" },
  channels: { page: "channels", sub: "channels" },
  apiLibrary: { page: "channels", sub: "channels" },
  modelConnections: { page: "channels", sub: "channels" },
  cutServices: { page: "channels", sub: "channels" },
  calls: { page: "channels", sub: "calls" },
  cutProgress: { page: "channels", sub: "calls" },
};

/** 已在新版实现的页面（UI-05 的财务页合入前仍回旧版） */
export const MIGRATED = new Set<PageKey>(["overview", "users", "report", "support", "runtime", "features", "agents", "sound", "channels", "website", "system", "orders", "ledger", "pricing", "payments", "launch", ...OPS_KEYS]);

/** 旧版 tab 名（可带 ?featureId=&routeId=）→ 新版路由；不认识的返回 null */
export function mapLegacy(tab: string, params?: URLSearchParams): Route | null {
  const r = LEGACY[tab];
  if (!r) return null;
  const featureId = params?.get("featureId");
  if (r.page === "features" && featureId) return { page: "features", sub: "models", args: ["edit", featureId, params?.get("routeId") || ""] };
  return { ...r };
}

/** 解析当前地址：新版 #/<页>/<分栏>/<参数…>；兼容旧版 #<tab> 与 ?tab=<tab> */
export function routeFromLocation(isPage: (k: string) => boolean): Route | null {
  const raw = location.hash.replace(/^#/, "");
  if (raw.startsWith("/")) {
    const [, page, sub, ...args] = raw.split("/");
    if (page === "canvas") {
      const route = { page: "channels", sub: "channels" } as const;
      history.replaceState(history.state, "", location.pathname + location.search + hashOf(route));
      return route;
    }
    if (!isPage(page)) return null;
    return { page: page as PageKey, sub: sub ? decodeURIComponent(sub) : undefined, args: args.map(decodeURIComponent) };
  }
  const params = new URLSearchParams(location.search);
  const tab = params.get("tab") || raw;
  const mapped = tab ? mapLegacy(tab, params) : null;
  if (mapped) {
    // 旧版参数用过即清掉，刷新或后退时不再重复打开编辑器（与旧版 switchTab 相同）
    const url = new URL(location.href);
    for (const k of ["tab", "featureId", "routeId", "skillChannel"]) url.searchParams.delete(k);
    url.hash = "#/" + [mapped.page, mapped.sub, ...(mapped.args || [])].filter((x) => x !== undefined).map((x) => encodeURIComponent(x as string)).join("/");
    history.replaceState(history.state, "", url.pathname + url.search + url.hash);
  }
  return mapped;
}

export function hashOf(r: Route) {
  return "#/" + [r.page, r.sub, ...(r.args || [])].filter((x) => x !== undefined && x !== "").map((x) => encodeURIComponent(x as string)).join("/");
}
