// 花花画布品牌常量：用户可见的名字、Logo、站点文案都从这里取。
// 代码内部名（目录、接口路径 /yingce-canvas、环境变量）保持 yingce-*，那是已有的对接约定，用户看不到。

/** 构建时的部署前缀（vite base），形如 "/yingce-canvas/"。 */
export const APP_BASE: string = import.meta.env.BASE_URL || "/";

/** 去掉末尾斜杠的部署前缀；根部署时为空串。 */
export const APP_BASE_PATH = APP_BASE.replace(/\/+$/, "");

/** HC-18：站长后台内嵌的画布运维地址前缀（core-engine 只放行校验过的站长），与 yingce_canvas_ops_routes.go 一致。 */
export const HUAHUA_OPS_BASE_PATH = APP_BASE_PATH ? `${APP_BASE_PATH}-admin` : "";

/** 当前页面是不是运维入口。 */
export const HUAHUA_OPS = Boolean(HUAHUA_OPS_BASE_PATH) && typeof window !== "undefined" && `${window.location?.pathname ?? ""}/`.startsWith(`${HUAHUA_OPS_BASE_PATH}/`);

/** 接口前缀：画布走 /yingce-canvas/api，运维走 /yingce-canvas-admin/api，两边的登录身份互不影响。 */
export const HUAHUA_API_BASE: string = HUAHUA_OPS ? `${HUAHUA_OPS_BASE_PATH}/api` : String(import.meta.env.VITE_CANVAS_BACKEND_URL || "/api");

/** 把应用内路径（以 / 开头）变成浏览器地址，用于 window.location、<a href>、window.open。 */
export function appUrl(path: string): string {
    if (!path.startsWith("/") || path.startsWith("//")) return path;
    if (APP_BASE_PATH && (path === APP_BASE_PATH || path.startsWith(`${APP_BASE_PATH}/`))) return path;
    return `${APP_BASE_PATH}${path}`;
}

/** 浏览器地址去掉部署前缀，得到路由里的路径（用于直接读 window.location.pathname 的上游代码）。 */
export function stripAppBase(pathname: string): string {
    if (!APP_BASE_PATH) return pathname;
    if (HUAHUA_OPS && pathname.startsWith(HUAHUA_OPS_BASE_PATH)) return pathname.slice(HUAHUA_OPS_BASE_PATH.length) || "/";
    if (pathname === APP_BASE_PATH) return "/";
    return pathname.startsWith(`${APP_BASE_PATH}/`) ? pathname.slice(APP_BASE_PATH.length) : pathname;
}

export const HUAHUA_BRAND = {
    name: "花花画布",
    englishName: "HuahuaCanvas",
    slug: "huahua-canvas",
    studioLabel: "HUAHUA CANVAS",
    description: "花花画布，面向 AI 影视与短剧创作的无限画布工作台。",
    defaultCreatorName: "花花创作者",
    hostName: "花花工具箱",
    copyright: (year = new Date().getFullYear()) => `© ${year} 花花画布. All rights reserved.`,
} as const;

/** 花花剪辑那只小猫，三档尺寸；favicon、Logo、登录与空状态图标都用它。 */
export const HUAHUA_LOGO = {
    small: appUrl("/brand/huahua-logo-64.png"),
    medium: appUrl("/brand/huahua-logo-128.png"),
    large: appUrl("/brand/huahua-logo-256.png"),
} as const;

/** 上游信息：只用于「关于 → 开源许可」。 */
export const UPSTREAM_ATTRIBUTION = {
    project: "Open AI Canvas",
    authors: "ddcat 及贡献者",
    repository: "https://github.com/ddcat-ai/open-ai-canvas",
    commit: "85e2cb91300eb8aa5bdeb808bf5633bc7999afbd",
    license: "MIT + No Capture License (MITNC-1.1)",
} as const;

/**
 * 引擎返回的站内接口地址是 /api/...（签名资源地址 /api/public/resources/...、/api/resources/...）。
 * 花花画布的接口挂在 /yingce-canvas/api 下（VITE_CANVAS_BACKEND_URL），这里把 /api/ 开头的地址换成接口前缀；
 * 绝对地址、已带前缀的地址原样返回。
 */
export function withHuahuaApiPrefix(url: string, apiBase: string = HUAHUA_API_BASE): string {
    const base = apiBase.replace(/\/+$/, "");
    if (!url || !url.startsWith("/api/") || !base || base === "/api" || /^https?:\/\//i.test(base)) return url;
    return base + url.slice("/api".length);
}

/**
 * 只读数据（分享画布、发现画布等）里引擎给的都是 /api/… 根路径地址，整份换成带部署前缀的地址。
 * 只用于拿来显示、不会再存回去的数据；会回写的画布和素材不要用。
 */
export function withHuahuaApiPrefixDeep<T>(value: T): T {
    if (typeof value === "string") return withHuahuaApiPrefix(value) as T;
    if (Array.isArray(value)) return value.map((item) => withHuahuaApiPrefixDeep(item)) as T;
    if (value && typeof value === "object") return Object.fromEntries(Object.entries(value).map(([key, item]) => [key, withHuahuaApiPrefixDeep(item)])) as T;
    return value;
}

/** 运行时数据（后端返回的插件清单等）里的上游中文品牌名换成花花画布；标识符、地址不含中文品牌名，不受影响。 */
export function replaceBrandDeep<T>(value: T): T {
    if (typeof value === "string") return value.replace(/影策画布|影策/g, HUAHUA_BRAND.name) as T;
    if (Array.isArray(value)) return value.map((item) => replaceBrandDeep(item)) as T;
    if (value && typeof value === "object") return Object.fromEntries(Object.entries(value).map(([key, item]) => [key, replaceBrandDeep(item)])) as T;
    return value;
}

/** 花花站长后台里画布运维页的地址（只有站长能打开）；page、tab 见 apps/webmaster-admin-ui/src/pages/canvas/ops-pages.ts。 */
export function consoleUrl(page: string, tab: string): string {
    return `/admin/next/#/${page}/${tab}`;
}
