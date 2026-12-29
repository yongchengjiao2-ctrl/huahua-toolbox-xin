import { useCallback, useEffect } from "react";
import { ArrowLeftRight, ExternalLink, LogOut, Moon, Search, Sun } from "lucide-react";
import { Avatar, Logo, Menu, NavGroup, NavItem, Sidebar, useToast } from "@hh/ui";
import { useAuth } from "@/store/auth";
import { useApp } from "@/store/app";
import { useAdminTheme } from "@/store/theme";
import { NAV, legacyUrl, pageOf, type PageKey } from "@/nav";
import { GlobalSearch } from "@/components/GlobalSearch";
import { Placeholder } from "@/components/Placeholder";
import { PageHeader } from "@/components/PageHeader";
import { Overview } from "@/pages/Overview";
import { UsersPage } from "@/pages/Users";
import { canSee } from "@/access";
import { NoAccess, roleName } from "@/components/kit";
import { UI06_PAGES } from "@/pages/registry";
import { ScopedOverview } from "@/pages/scoped/ScopedOverview";
import { activeChat, useSupportSocket, type SupportEvent } from "@/pages/support/socket";
import { OrdersPage } from "@/pages/Orders";
import { LedgerPage } from "@/pages/Ledger";
import { PricingPage } from "@/pages/Pricing";
import { PaymentsPage } from "@/pages/Payments";
import { LaunchPage } from "@/pages/Launch";
import { OrderDrawer } from "@/components/OrderDrawer";
import { TaskDrawer } from "@/components/TaskDrawer";

const MODE: Record<string, { label: string; badge?: string }> = {
  off: { label: "AI 已关闭", badge: "关闭" },
  test: { label: "管理员测试", badge: "测试" },
  live: { label: "正式运营" },
};

export function Shell() {
  const { user, logout, role, cutReadOnly } = useAuth();
  const { page, go, dashboard, pendingReviews, runtime, sound, loadBadges, navOpen, setNavOpen, setSearchOpen, launch, loadLaunch, orderId, task } = useApp();
  const toast = useToast();
  const { appearance, toggle } = useAdminTheme();

  // 角标每 30 秒刷新一次（与旧版 WebSocket 推送前的轮询节奏一致）
  useEffect(() => {
    loadBadges();
    const t = setInterval(loadBadges, 30_000);
    return () => clearInterval(t);
  }, [loadBadges]);
  // 收费上线检查角标：未就绪项数（60 秒内复用同一份检查结果）
  useEffect(() => {
    loadLaunch();
  }, [loadLaunch, page]);

  // UI-06：站长连接实时客服通道（与旧版相同，岗位账号不连），任何页面都能收到新消息提醒
  const onLive = useCallback(
    (d: SupportEvent) => {
      if (d.type === "support.message") {
        if (d.message?.senderRole === "user" && d.session?.id !== activeChat.id) toast.show({ tone: "info", title: `新消息 · ${d.message.senderName}`, description: d.message.content || "[图片]" });
        loadBadges();
      } else if (d.type === "bug.created") {
        toast.show({ tone: "warning", title: "新 Bug 反馈", description: d.report?.title || "" });
        loadBadges();
      } else if (d.type === "contact.ticket_created") {
        toast.show({ tone: "info", title: "新留言", description: d.ticket?.subject || "" });
        loadBadges();
      }
    },
    [loadBadges, toast],
  );
  useSupportSocket(role === "super", onLive);

  const k = dashboard?.kpis;
  const badges: Partial<Record<PageKey, number | string>> = {
    orders: pendingReviews ?? undefined,
    // UI-06：客服与反馈合并了三页，角标是三者之和（与页内分栏计数一致）
    support: k ? (k.waitingSupportSessions || 0) + (k.openBugs || 0) + (k.inProgressBugs || 0) + (k.openContactTickets || 0) : undefined,
    runtime: runtime ? MODE[runtime.mode]?.badge : undefined,
    sound: sound ? MODE[sound]?.badge : undefined,
    launch: launch && launch.ready < 7 ? 7 - launch.ready : undefined,
  };
  const version = dashboard?.runtime.version;
  const mode = runtime?.dialogOnly ? `改片 · ${MODE[runtime.mode]?.label ?? runtime.mode}` : cutReadOnly ? (sound && sound !== "off" ? `声音设计 · ${MODE[sound].label}` : "剪辑服务分项管理") : runtime ? MODE[runtime.mode]?.label ?? runtime.mode : "";
  const name = user?.displayName?.replace(/\s*\(.*\)$/, "") || user?.username || "站长";
  const current = pageOf(page)!;

  useEffect(() => {
    document.title = current.label + " · 花花站长后台";
  }, [current.label]);

  return (
    <div className={"adm-shell" + (navOpen ? " is-nav-open" : "")}>
      <Sidebar
        className="adm-sidebar"
        brand={<Logo size={34} name="花花站长后台" subtitle={role !== "super" ? roleName(role) + "岗位" : [mode, version && "v" + version].filter(Boolean).join(" · ") || "新版"} />}
        search={
          <button type="button" className="adm-search-trigger" onClick={() => setSearchOpen(true)}>
            <Search />
            <span>搜索用户、订单…</span>
            <kbd className="hh-kbd">Ctrl K</kbd>
          </button>
        }
        footer={
          <Menu
            placement="top"
            items={[
              { key: "legacy", icon: <ArrowLeftRight />, label: "返回旧版后台", description: "同一登录状态，不用重新登录", onSelect: () => location.assign(legacyUrl(current.legacy[0]?.hash, true)) },
              { key: "theme", icon: appearance === "dark" ? <Sun /> : <Moon />, label: appearance === "dark" ? "切换到浅色" : "切换到深色", onSelect: toggle },
              { key: "site", icon: <ExternalLink />, label: "打开官网", onSelect: () => window.open("/website/", "_blank", "noopener") },
              { key: "sep", separator: true },
              {
                key: "out",
                icon: <LogOut />,
                label: "退出登录",
                danger: true,
                onSelect: () => {
                  logout();
                  toast.show({ tone: "info", title: "已退出登录" });
                },
              },
            ]}
            trigger={(p) => (
              <button type="button" className="adm-me" {...p} ref={p.ref}>
                <Avatar name={name} size={30} tone="accent" />
                <span className="adm-me__text">
                  <b>{name}</b>
                  <small>
                    {user?.username} · {roleName(role)}
                    {role !== "super" && "岗位"}
                  </small>
                </span>
                <ArrowLeftRight className="adm-me__icon" aria-hidden />
              </button>
            )}
          />
        }
      >
        {NAV.map((g) => ({ ...g, pages: g.pages.filter((p) => canSee(role, p.key)) })).filter((g) => g.pages.length).map((g) => (
          <NavGroup key={g.title} title={g.title}>
            {g.pages.map((p) => (
              <NavItem
                key={p.key}
                icon={<p.icon />}
                label={p.label}
                href={"#/" + p.key}
                active={page === p.key}
                badge={badges[p.key]}
                badgeTone={typeof badges[p.key] === "string" ? "neutral" : "accent"}
                onClick={(e) => {
                  e.preventDefault();
                  go(p.key);
                }}
              />
            ))}
          </NavGroup>
        ))}
      </Sidebar>
      <button type="button" className="adm-shade" aria-label="收起导航" tabIndex={navOpen ? 0 : -1} onClick={() => setNavOpen(false)} />
      <main className="adm-main" id="main">
        {!canSee(role, page) ? (
          <div className="adm-page">
            <PageHeader title={current.label} subtitle={current.subtitle} />
            <NoAccess page={page} label={current.label} />
          </div>
        ) : page === "overview" ? (
          role === "super" ? <Overview /> : <ScopedOverview />
        ) : page === "users" ? (
          <UsersPage />
        ) : page === "orders" ? (
          <OrdersPage />
        ) : page === "ledger" ? (
          <LedgerPage />
        ) : page === "pricing" ? (
          <PricingPage />
        ) : page === "payments" ? (
          <PaymentsPage />
        ) : page === "launch" ? (
          <LaunchPage />
        ) : UI06_PAGES[page] ? (
          UI06_PAGES[page]!()
        ) : (
          <Placeholder page={current} />
        )}
      </main>
      {orderId && <OrderDrawer />}
      {task && <TaskDrawer />}
      <GlobalSearch />
    </div>
  );
}
