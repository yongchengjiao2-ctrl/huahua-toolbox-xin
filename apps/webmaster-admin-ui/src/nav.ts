/* 导航：方案第 4 节，5 组 16 项。
 * legacy：旧后台对应页面的 hash（旧版 switchTab 读 location.hash，别名见 app.js TAB_ALIAS）。
 * owner：负责迁移的任务；UI-04 只实现「总览」「用户与会员」，其余显示占位卡并直达旧版。
 */
import type { LucideIcon } from "lucide-react";
import { MIGRATED, hashOf, mapLegacy } from "@/access";
import { OPS_KEYS, OPS_PAGES, type OpsPageKey } from "@/pages/canvas/ops-pages";
import {
  AudioLines,
  Activity,
  Bot,
  ChartLine,
  Coins,
  Cpu,
  Globe,
  Images,
  LayoutGrid,
  Layers,
  Link2,
  Megaphone,
  MessageSquare,
  ReceiptText,
  Settings,
  ShieldCheck,
  ShoppingBag,
  SlidersHorizontal,
  Sparkles,
  Users,
  Wallet,
  Wand2,
  Waypoints,
} from "lucide-react";

export type PageKey =
  | "overview"
  | "launch"
  | "report"
  | "users"
  | "support"
  | "orders"
  | "ledger"
  | "pricing"
  | "payments"
  | "runtime"
  | "features"
  | "agents"
  | "sound"
  | "channels"
  | "canvas"
  | OpsPageKey
  | "website"
  | "system";

export interface NavPage {
  key: PageKey;
  label: string;
  subtitle: string;
  icon: LucideIcon;
  owner: "UI-04" | "UI-05" | "UI-06" | "AE-02" | "SD-03" | "HC-07" | "HC-18";
  /** 旧版页面：/admin/#<hash> */
  legacy: { hash: string; label: string }[];
  keywords?: string[];
}

const OPS_ICON: Record<OpsPageKey, LucideIcon> = { canvasData: Activity, canvasPeople: Megaphone, canvasContent: Images, canvasSkills: Wand2, canvasCommerce: ShoppingBag, canvasSettings: SlidersHorizontal };

export const NAV: { title: string; pages: NavPage[] }[] = [
  {
    title: "经营",
    pages: [
      { key: "overview", label: "总览", subtitle: "收入、会员、积分与待处理", icon: LayoutGrid, owner: "UI-04", legacy: [{ hash: "overview", label: "总览" }], keywords: ["zl", "dashboard"] },
      { key: "launch", label: "收费上线检查", subtitle: "能不能收钱：7 个条件逐项核对", icon: ShieldCheck, owner: "UI-05", legacy: [{ hash: "overview", label: "总览 · 待处理提醒" }], keywords: ["sfsxjc"] },
      { key: "report", label: "经营报表", subtitle: "收入、成本、毛利与账单导出", icon: ChartLine, owner: "UI-06", legacy: [{ hash: "businessReport", label: "收入与成本" }], keywords: ["jybb"] },
    ],
  },
  {
    title: "用户",
    pages: [
      { key: "users", label: "用户与会员", subtitle: "账号、档位、到期、设备与钱包", icon: Users, owner: "UI-04", legacy: [{ hash: "users", label: "用户列表" }, { hash: "members", label: "会员管理" }], keywords: ["yhyhy"] },
      {
        key: "support",
        label: "客服与反馈",
        subtitle: "用户沟通、Bug 反馈与联系工单",
        icon: MessageSquare,
        owner: "UI-06",
        legacy: [
          { hash: "support", label: "用户沟通" },
          { hash: "bugs", label: "Bug 反馈" },
          { hash: "contact", label: "联系我们" },
        ],
        keywords: ["kfyfk"],
      },
    ],
  },
  {
    title: "财务",
    pages: [
      { key: "orders", label: "订单与充值", subtitle: "会员、积分套餐与人工转账", icon: ReceiptText, owner: "UI-05", legacy: [{ hash: "plans", label: "充值管理" }], keywords: ["ddycz"] },
      {
        key: "ledger",
        label: "积分账本",
        subtitle: "积分流水、剪辑结算与对账",
        icon: Wallet,
        owner: "UI-05",
        legacy: [
          { hash: "ledger", label: "积分流水" },
          { hash: "cutBilling", label: "剪辑结算与对账" },
        ],
        keywords: ["jfzb"],
      },
      {
        key: "pricing",
        label: "价格中心",
        subtitle: "档位、套餐、工具收费与功能单价",
        icon: Coins,
        owner: "UI-05",
        legacy: [
          { hash: "entitlements", label: "工具收费设置" },
          { hash: "members", label: "会员档位" },
        ],
        keywords: ["jgzx"],
      },
      { key: "payments", label: "收款渠道", subtitle: "微信、支付宝、易支付、加密货币、人工转账", icon: Link2, owner: "UI-05", legacy: [{ hash: "payments", label: "支付设置" }], keywords: ["skqd"] },
    ],
  },
  {
    title: "AI 服务",
    pages: [
      { key: "runtime", label: "AI 运行模式", subtitle: "对话改片 · 开放范围", icon: Bot, owner: "UI-06", legacy: [{ hash: "channels", label: "渠道与模型 · 运行模式" }], keywords: ["yxms", "对话改片", "测试改片", "A6"] },
      {
        key: "features",
        label: "功能与剪辑方案",
        subtitle: "功能目录、剪辑 Skill、应用登记",
        icon: Layers,
        owner: "UI-06",
        legacy: [
          { hash: "models", label: "功能管理" },
          { hash: "applications", label: "应用登记" },
        ],
        keywords: ["gnyjjfa"],
      },
      {
        key: "agents",
        label: "Agent Skill",
        subtitle: "剪辑 Agent 的 Skill、可用工具、价格与发布",
        icon: Sparkles,
        owner: "AE-02",
        legacy: [{ hash: "models", label: "功能管理 · 对话改片" }],
        keywords: ["agentskill", "duihua", "jineng", "fabu"],
      },
      { key: "sound", label: "声音设计", subtitle: "接口、每秒单价和订单", icon: AudioLines, owner: "SD-03", legacy: [], keywords: ["sysj", "shengyinsheji", "seedaudio", "peisheng"] },
      {
        key: "channels",
        label: "渠道、模型与成本",
        subtitle: "供应商渠道、模型目录与调用记录",
        icon: Cpu,
        owner: "UI-06",
        legacy: [
          { hash: "channels", label: "渠道与模型" },
          { hash: "cutProgress", label: "调用记录" },
        ],
        keywords: ["qdmxycb"],
      },
    ],
  },
  // HC-18：画布的模型同步（HC-07）与从画布「画布运维」迁来的页面，只对站长
  {
    title: "花花画布",
    pages: [
      {
        key: "canvas",
        label: "模型与同步",
        subtitle: "画布模型上下架、默认模型、渠道与同步",
        icon: Waypoints,
        owner: "HC-07",
        legacy: [{ hash: "channels", label: "渠道与模型" }],
        keywords: ["hhhb", "huabu", "canvas", "yingce", "花花画布"],
      },
      ...OPS_KEYS.map((key): NavPage => ({
        key,
        label: OPS_PAGES[key].label,
        subtitle: OPS_PAGES[key].subtitle,
        icon: OPS_ICON[key],
        owner: "HC-18",
        legacy: [],
        keywords: ["花花画布", "画布运维", ...OPS_PAGES[key].tabs.flatMap((t) => [t.label, t.keywords || ""])],
      })),
    ],
  },
  {
    title: "发布",
    pages: [
      {
        key: "website",
        label: "网站、版本与公告",
        subtitle: "官网、客户端版本、公告与音乐影视",
        icon: Globe,
        owner: "UI-06",
        legacy: [
          { hash: "website", label: "网站与版本" },
          { hash: "announcements", label: "公告管理" },
          { hash: "media", label: "音乐与影视" },
        ],
        keywords: ["wzbbygg"],
      },
      {
        key: "system",
        label: "系统与审计",
        subtitle: "配置发布中心、登录与注册",
        icon: Settings,
        owner: "UI-06",
        legacy: [
          { hash: "configRelease", label: "配置发布中心" },
          { hash: "login", label: "登录与注册" },
        ],
        keywords: ["xtysj"],
      },
    ],
  },
];

export const PAGES: NavPage[] = NAV.flatMap((g) => g.pages);
export const pageOf = (k: string) => PAGES.find((p) => p.key === k);

/** 旧版后台地址（同源 /admin/?legacy=1）。新版在 /admin/next/ 下，开发服务器下也指向本机后台。
 * UI-06：旧版 tab 已迁到新版的，默认直接进新版对应页面（通知「去处理」、总览待办等）；force 时一定回旧版 */
export function legacyUrl(hash = "overview", force = false) {
  // 「overview」用于登录页、总览出错时的「打开旧版」，一律回旧版
  if (!force && hash !== "overview") {
    const r = mapLegacy(hash);
    if (r && MIGRATED.has(r.page)) return hashOf(r);
  }
  return "/admin/?legacy=1#" + hash;
}
