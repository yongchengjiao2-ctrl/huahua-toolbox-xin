import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import {
  ArrowRight,
  Coins,
  Compass,
  Copy,
  CreditCard,
  ExternalLink,
  Maximize2,
  Minimize2,
  MessagesSquare,
  PanelLeft,
  RefreshCw,
  Search,
  ShieldCheck,
  Star,
  Cloud,
  Megaphone,
  Music,
  Monitor,
} from "lucide-react";
import { clsx, copyText } from "@/core/format";
import { navigate, useRoute } from "@/core/router";
import { usePrefs } from "@/core/prefs";
import { useUi } from "@/core/ui-store";
import { resolveClientMachineId, useConn } from "@/core/conn";
import { useSession } from "@/core/session";
import { isInDesktopShell, openDetachedTool } from "@/core/desktop";
import { SPACES, type ResolvedTool } from "@/registry/tools";
import { useWindows } from "@/core/window";
import { Kbd, toast } from "@/ui";
import { useVisibleTools } from "./useTools";
import { launchHuahuaEditIfDesktop, openSpaceDirect, showSettings } from "./deskStore";
import { togglePinnedSync } from "./PinnedPicker";

interface Cmd {
  id: string;
  title: string;
  desc?: string;
  meta?: string;
  icon: ReactNode;
  run: (opts: { detached?: boolean }) => void;
  keywords: string;
  tool?: ResolvedTool;
}

function score(q: string, text: string): number {
  if (!q) return 1;
  const t = text.toLowerCase();
  const i = t.indexOf(q);
  if (i === 0) return 100;
  if (i > 0) return 60 - Math.min(i, 40);
  // 子序列匹配
  let qi = 0;
  for (let k = 0; k < t.length && qi < q.length; k++) if (t[k] === q[qi]) qi++;
  return qi === q.length ? 10 : 0;
}

function highlight(text: string, q: string): ReactNode {
  if (!q) return text;
  const i = text.toLowerCase().indexOf(q);
  if (i < 0) return text;
  return (
    <>
      {text.slice(0, i)}
      <mark>{text.slice(i, i + q.length)}</mark>
      {text.slice(i + q.length)}
    </>
  );
}

export function CommandPalette() {
  const open = useUi((s) => s.paletteOpen);
  const setOpen = useUi((s) => s.setPaletteOpen);
  if (!open) return null;
  return createPortal(<PaletteInner close={() => setOpen(false)} />, document.body);
}

function PaletteInner({ close }: { close: () => void }) {
  const allVisibleTools = useVisibleTools();
  const isStrictAdmin = useConn((s) => s.user?.role === "admin");
  const tools = useMemo(
    () => allVisibleTools.filter((t) => !t.hidden && (isStrictAdmin || t.id !== "admin-settings")),
    [allVisibleTools, isStrictAdmin]
  );
  const recent = usePrefs((s) => s.recent);
  const pinned = usePrefs((s) => s.pinned);
  const prefs = usePrefs();
  const ui = useUi();
  const activeId = useRoute((s) => s.toolId);
  const license = useSession((s) => s.license);
  const [q, setQ] = useState("");
  const [idx, setIdx] = useState(0);
  const listRef = useRef<HTMLDivElement>(null);

  const toolCmds: Cmd[] = useMemo(
    () =>
      tools.map((t) => {
        const space = SPACES.find((s) => s.id === t.space);
        const I = t.Icon;
        return {
          id: "tool:" + t.id,
          title: t.name,
          desc: t.description,
          meta: space?.id === "home" ? "" : space?.name,
          icon: <I />,
          tool: t,
          keywords: [t.name, t.short, t.description, t.group, space?.name, t.id].filter(Boolean).join(" "),
          run: ({ detached }) => {
            if (detached) {
              if (t.id === "huahua-edit" && isInDesktopShell()) launchHuahuaEditIfDesktop();
              else openDetachedTool(t.id, t.name);
            } else {
              navigate(t.id);
            }
          },
        };
      }),
    [tools]
  );

  const actionCmds: Cmd[] = useMemo(() => {
    const active = tools.find((t) => t.id === activeId);
    const list: Cmd[] = [
      {
        id: "act:wage",
        title: "每日时薪计算器（实时跳动收入与下班倒计时）",
        icon: <Coins />,
        keywords: "时薪 日薪 月薪 工资 已赚 下班 wage salary",
        run: () => showSettings("wage"),
      },
      {
        id: "act:onboarding",
        title: "打开新手五步功能引导",
        icon: <Compass />,
        keywords: "新手 引导 教程 帮助 guide tour onboarding",
        run: () => window.dispatchEvent(new CustomEvent("huahua:open-onboarding")),
      },
      { id: "act:chat", title: "打开消息抽屉", icon: <MessagesSquare />, meta: "Ctrl J", keywords: "聊天 消息 chat", run: () => ui.setChatDrawerOpen(true) },
      { id: "act:recharge", title: "充值积分 / 兑换卡密", icon: <CreditCard />, keywords: "充值 支付 卡密 recharge", run: () => navigate("recharge-center") },
      {
        id: "act:copy-mid",
        title: "复制本机机器码",
        desc: (license && license.machineId) || resolveClientMachineId(),
        icon: <Copy />,
        keywords: "机器码 复制 本机码 machine",
        run: async () => {
          await copyText((license && license.machineId) || resolveClientMachineId());
          toast.success("已复制本机机器码");
        },
      },
      { id: "act:license", title: "设备授权（一机一码）", icon: <ShieldCheck />, keywords: "授权 激活 一机一码 license", run: () => ui.openLicense() },
      { id: "act:conn", title: "切换账号 / 账号登录", icon: <Cloud />, keywords: "登录 注册 微信 切换账号 login", run: () => ui.openLogin() },
      { id: "act:profile", title: "个人资料设置（头像 / 好友号 / 改密）", icon: <ShieldCheck />, keywords: "个人资料 头像 昵称 好友号 密码 profile settings", run: () => showSettings("profile") },
      { id: "act:desk", title: "返回首页桌面", icon: <PanelLeft />, meta: "Ctrl D", keywords: "桌面 首页 返回 desk home", run: () => useWindows.getState().minimizeAll() },
      { id: "act:sidebar", title: prefs.compactSidebar ? "展开侧栏" : "收起侧栏", icon: <PanelLeft />, meta: "Ctrl B", keywords: "侧栏 导航 sidebar", run: () => prefs.setCompactSidebar(!prefs.compactSidebar) },
      { id: "act:announce", title: "查看系统公告", icon: <Megaphone />, keywords: "公告 通知 announcement", run: () => ui.openSheet("announcement") },
      { id: "act:music", title: "打开洛雪音乐", icon: <Music />, keywords: "音乐 洛雪 bgm music", run: () => ui.openSheet("lx-music") },
      { id: "act:settings", title: "打开通用与主题强调色设置", icon: <Monitor />, keywords: "设置 主题 颜色 外观 settings", run: () => showSettings("general") },
      { id: "act:update", title: "检查更新", icon: <RefreshCw />, keywords: "更新 版本 update", run: () => ui.openSheet("check-update") },
      ...SPACES.filter((s) => s.inSidebar && s.id !== "more").map((sp) => {
        const I = sp.icon;
        return {
          id: "space:" + sp.id,
          title: `进入板块：${sp.name}`,
          desc: sp.desc,
          icon: <I />,
          keywords: `分类 板块 ${sp.name} ${sp.eyebrow} ${sp.desc}`,
          run: () => openSpaceDirect(sp.id),
        };
      }),
    ];
    if (active && active.id !== "home") {
      list.unshift(
        {
          id: "act:stage-size",
          title: prefs.stageSize === "full" ? "切换到中等屏幕（展开板块子工具条）" : "放大到全屏沉浸模式",
          icon: prefs.stageSize === "full" ? <Minimize2 /> : <Maximize2 />,
          meta: "Alt F",
          keywords: "全屏 中屏 放大 沉浸 尺寸 stage fullscreen medium",
          run: () => prefs.toggleStageSize(),
        },
        {
          id: "act:pin",
          title: pinned.includes(active.id) ? `从我的常用移除「${active.short}」` : `把「${active.short}」加入我的常用`,
          icon: <Star />,
          keywords: "收藏 常用 置顶 pin",
          run: () => togglePinnedSync(active.id),
        },
        {
          id: "act:detach",
          title: `在独立窗口打开「${active.short}」`,
          icon: <ExternalLink />,
          keywords: "独立窗口 弹出 detach",
          run: () => openDetachedTool(active.id, active.name),
        }
      );
    }
    return list;
  }, [tools, activeId, pinned, prefs, ui, license]);

  const query = q.trim().toLowerCase();
  const sections = useMemo(() => {
    if (!query) {
      const byId = new Map(toolCmds.map((c) => [c.tool!.id, c]));
      const rec = recent.map((id) => byId.get(id)).filter(Boolean).slice(0, 6) as Cmd[];
      const pin = pinned.map((id) => byId.get(id)).filter((c) => c && !rec.includes(c)) as Cmd[];
      const out: { title: string; items: Cmd[] }[] = [];
      if (rec.length) out.push({ title: "最近使用", items: rec });
      if (pin.length) out.push({ title: "我的常用", items: pin });
      out.push({ title: "快捷操作", items: actionCmds.slice(0, 6) });
      if (!rec.length) out.push({ title: "全部工具", items: toolCmds.slice(0, 10) });
      return out;
    }
    const rank = (cmds: Cmd[]) =>
      cmds
        .map((c) => ({ c, s: Math.max(score(query, c.title) * 2, score(query, c.keywords)) }))
        .filter((x) => x.s > 0)
        .sort((a, b) => b.s - a.s)
        .map((x) => x.c);
    const out: { title: string; items: Cmd[] }[] = [];
    const t = rank(toolCmds).slice(0, 12);
    const a = rank(actionCmds).slice(0, 6);
    if (t.length) out.push({ title: "工具", items: t });
    if (a.length) out.push({ title: "操作", items: a });
    return out;
  }, [query, toolCmds, actionCmds, recent, pinned]);

  const flat = sections.flatMap((s) => s.items);

  useEffect(() => setIdx(0), [query]);
  useEffect(() => {
    const el = listRef.current?.querySelector(`[data-idx="${idx}"]`);
    el?.scrollIntoView({ block: "nearest" });
  }, [idx]);

  const run = (c: Cmd | undefined, detached = false) => {
    if (!c) return;
    close();
    c.run({ detached });
  };

  let counter = -1;
  return (
    <div className="hh-overlay hh-overlay--top" onMouseDown={(e) => e.target === e.currentTarget && close()}>
      <div className="hh-palette" role="dialog" aria-label="命令面板">
        <div className="hh-palette__input-row">
          <Search />
          <input
            autoFocus
            className="hh-palette__input"
            placeholder="搜索工具、操作… 例如「花花画布」「花花剪辑」「时薪」"
            value={q}
            onChange={(e) => setQ(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "ArrowDown") {
                e.preventDefault();
                setIdx((i) => Math.min(flat.length - 1, i + 1));
              } else if (e.key === "ArrowUp") {
                e.preventDefault();
                setIdx((i) => Math.max(0, i - 1));
              } else if (e.key === "Enter") {
                e.preventDefault();
                run(flat[idx], e.ctrlKey || e.shiftKey || e.metaKey);
              } else if (e.key === "Escape") {
                e.preventDefault();
                close();
              }
            }}
          />
          <Kbd>Esc</Kbd>
        </div>
        <div className="hh-palette__list" ref={listRef}>
          {flat.length === 0 ? (
            <div className="hh-palette__empty">没有找到「{q}」相关的工具或操作</div>
          ) : (
            sections.map((sec) => (
              <div key={sec.title}>
                <div className="hh-palette__section">{sec.title}</div>
                {sec.items.map((c) => {
                  counter++;
                  const my = counter;
                  return (
                    <button
                      key={c.id + my}
                      data-idx={my}
                      className={clsx("hh-palette__item", my === idx && "hh-palette__item--active")}
                      onMouseMove={() => setIdx(my)}
                      onClick={(e) => run(c, e.ctrlKey || e.shiftKey)}
                    >
                      <span className="hh-palette__item-icon">{c.icon}</span>
                      <span className="hh-palette__item-main">
                        <div className="hh-palette__item-title">{highlight(c.title, query)}</div>
                        {c.desc && <div className="hh-palette__item-desc">{c.desc}</div>}
                      </span>
                      {c.meta && <span className="hh-palette__item-meta">{c.meta}</span>}
                      {my === idx && <ArrowRight size={14} style={{ color: "var(--text-3)" }} />}
                    </button>
                  );
                })}
              </div>
            ))
          )}
        </div>
        <div className="hh-palette__foot">
          <span>
            <Kbd>↑</Kbd>
            <Kbd>↓</Kbd> 选择
          </span>
          <span>
            <Kbd>Enter</Kbd> 打开
          </span>
          <span>
            <Kbd>Ctrl</Kbd>
            <Kbd>Enter</Kbd> 独立窗口打开
          </span>
        </div>
      </div>
    </div>
  );
}
