/* HC-18 · 从画布「画布运维」迁来的页面：后台页 → 分栏 → 画布前端里的运维地址。
 * 积分、支付、兑换码、返佣、用户分组、注册登录、短信邮件、登录日志、请求协议、前台模型、在线升级由花花统一管理，不迁。
 * 画布里跳过来的链接（apps/huahua-canvas-ui/src/huahua/brand.ts 的 consoleUrl）用到 page 和 tab，改名时两边一起改。 */
export type OpsPageKey = "canvasData" | "canvasPeople" | "canvasContent" | "canvasSkills" | "canvasCommerce" | "canvasSettings";

export interface OpsTab {
  value: string;
  label: string;
  path: string;
  keywords?: string;
}
export const OPS_PAGES: Record<OpsPageKey, { label: string; subtitle: string; tabs: OpsTab[] }> = {
  canvasData: {
    label: "画布数据",
    subtitle: "画布的使用情况、请求明细和引擎运行状况",
    tabs: [
      { value: "overview", label: "运行总览", path: "/admin", keywords: "统计 仪表盘" },
      { value: "traffic", label: "访问统计", path: "/admin/traffic", keywords: "访客 流量" },
      { value: "logs", label: "请求明细", path: "/admin/logs", keywords: "日志 错误 调用" },
      { value: "models", label: "已同步模型", path: "/admin/channels", keywords: "渠道 预览" },
      { value: "performance", label: "系统性能", path: "/admin/settings/system-performance", keywords: "CPU 内存 队列" },
    ],
  },
  canvasPeople: {
    label: "公告与用户",
    subtitle: "画布里的公告、通知、用户反馈和账号停用",
    tabs: [
      { value: "announcements", label: "系统公告", path: "/admin/announcements", keywords: "弹窗 更新" },
      { value: "banners", label: "常驻通知", path: "/admin/banner-announcements", keywords: "横幅" },
      { value: "feedbacks", label: "用户反馈", path: "/admin/feedbacks", keywords: "建议 问题" },
      { value: "users", label: "画布用户", path: "/admin/users", keywords: "账号 停用 封禁" },
      { value: "lessons", label: "Agent 记忆", path: "/admin/agent-lessons", keywords: "经验" },
    ],
  },
  canvasContent: {
    label: "素材与模板",
    subtitle: "官方素材、发现画布、提示词模板、姿势库和存储资源",
    tabs: [
      { value: "official-assets", label: "官方素材库", path: "/admin/official-assets", keywords: "角色卡 预设" },
      { value: "recommendations", label: "素材推荐审核", path: "/admin/official-asset-recommendations", keywords: "退回 发布" },
      { value: "discover", label: "发现画布", path: "/admin/discover-canvases", keywords: "灵感 广场 复刻" },
      { value: "prompt-templates", label: "提示词模板", path: "/admin/prompt-templates", keywords: "分镜" },
      { value: "pose-library", label: "姿势库", path: "/admin/pose-library", keywords: "动作" },
      { value: "resources", label: "存储资源", path: "/admin/resources", keywords: "文件 清理" },
    ],
  },
  canvasSkills: {
    label: "技能与工具",
    subtitle: "技能、插件、MCP 和工作台工具",
    tabs: [
      { value: "skills", label: "技能管理", path: "/admin/skills", keywords: "审核 skill" },
      { value: "curation", label: "技能分类", path: "/admin/skill-curation", keywords: "推荐" },
      { value: "plugins", label: "插件管理", path: "/admin/plugins", keywords: "扩展" },
      { value: "mcp", label: "MCP 管理", path: "/admin/mcp", keywords: "连接 市场" },
      { value: "workbench", label: "工作台工具", path: "/admin/workbench-tools", keywords: "首页" },
      { value: "drawing", label: "绘图工具", path: "/admin/settings/drawing-engine", keywords: "画板" },
    ],
  },
  canvasCommerce: {
    label: "电商 Agent",
    subtitle: "电商模块的模型配置、视觉知识库、创作技能和行业品类",
    tabs: [
      { value: "agent", label: "电商 Agent 配置", path: "/admin/ecommerce/agent", keywords: "阶段模型" },
      { value: "library", label: "知识与技能", path: "/admin/ecommerce/library", keywords: "品类 知识库" },
    ],
  },
  canvasSettings: {
    label: "画布设置",
    subtitle: "功能开放、站点外观、存储、备份和各项策略",
    tabs: [
      { value: "features", label: "功能开放", path: "/admin/settings/features", keywords: "开关" },
      { value: "appearance", label: "站点及外观", path: "/admin/settings/appearance", keywords: "主题 皮肤 Logo" },
      { value: "storage", label: "存储服务", path: "/admin/settings/storage", keywords: "OSS S3" },
      { value: "backup", label: "数据库备份", path: "/admin/settings/database-backup", keywords: "恢复" },
      { value: "policy", label: "资源与策略", path: "/admin/settings/runtime-policy", keywords: "并发 限流 配额" },
      { value: "ark", label: "方舟素材库", path: "/admin/settings/ark-private-assets", keywords: "火山" },
      { value: "third-party", label: "第三方参数", path: "/admin/settings/third-party", keywords: "LibTV 密钥" },
      { value: "interception", label: "响应拦截", path: "/admin/settings/response-interception", keywords: "敏感词 过滤" },
    ],
  },
};
export const OPS_KEYS = Object.keys(OPS_PAGES) as OpsPageKey[];

/** 分栏 + 参数 → 运维地址，例如 技能管理 + [id, edit] → /admin/skills/<id>/edit */
export function opsPath(tab: OpsTab, args: string[]) {
  return [tab.path, ...args.map(encodeURIComponent)].join("/");
}

/** 运维地址 → 后台页、分栏、参数；取最长前缀，/admin 只认它自己。没有对应分栏（由花花统一管理的说明页）返回 null。 */
export function locateOps(path: string): { page: OpsPageKey; tab: OpsTab; args: string[] } | null {
  const clean = path.replace(/\/+$/, "");
  let best: { page: OpsPageKey; tab: OpsTab } | null = null;
  for (const page of OPS_KEYS)
    for (const tab of OPS_PAGES[page].tabs)
      if ((clean === tab.path || (tab.path !== "/admin" && clean.startsWith(tab.path + "/"))) && (!best || tab.path.length > best.tab.path.length)) best = { page, tab };
  if (!best) return null;
  return { ...best, args: clean.slice(best.tab.path.length).split("/").filter(Boolean).map(decodeURIComponent) };
}
