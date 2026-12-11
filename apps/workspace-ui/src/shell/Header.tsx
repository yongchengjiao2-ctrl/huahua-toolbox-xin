import { useTrialInfo } from "@/features/account/trial";
import { useEffect, useMemo, useRef, useState } from "react";
import {
  Bell,
  BookMarked,
  Bot,
  Bug,
  Check,
  CheckCheck,
  ChevronDown,
  Coins,
  Columns2,
  Compass,
  Copy,
  CreditCard,
  Crown,
  ExternalLink,
  Ellipsis,
  Eye,
  EyeOff,
  Film,
  Grid2x2,
  Headset,
  Layers,
  LayoutGrid,
  LayoutPanelLeft,
  LayoutPanelTop,
  LogIn,
  LogOut,
  Mail,
  Maximize2,
  Megaphone,
  MessageCircle,
  Minimize2,
  Music,
  RefreshCw,
  Rows2,
  Settings,
  Sparkles,
  Star,
  User,
  Users,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import { authMediaUrl, useConn } from "@/core/conn";
import { isInDesktopShell, openDetachedTool, openHuahuaFilm, openLxMusic } from "@/core/desktop";
import { clsx, copyText, fmtRelative } from "@/core/format";
import { usePrefs } from "@/core/prefs";
import { navigate } from "@/core/router";
import { effectiveAvailablePoints, useSession } from "@/core/session";
import { useTeamStore } from "@/core/team";
import { useUi } from "@/core/ui-store";
import { useWindows } from "@/core/window";
import { SPACES } from "@/registry/tools";
import {
  Avatar,
  Badge,
  Button,
  EmptyState,
  IconButton,
  Menu,
  Popover,
  Tooltip,
  toast,
  type MenuItemDef,
} from "@/ui";
import { useChatUnread } from "@/features/chat";
import { usePetAgentStore } from "@/features/pet";
import { useNotices, useUpdaterStore } from "@/features/system";
import { formatCurrencyValue, useHourlyWageLive } from "@/modules/settings/hourlyWage";
import { useTools, useVisibleTools } from "./useTools";
import {
  launchHuahuaEditIfDesktop,
  showDesk,
  showSettings,
  SPLIT_PRESETS,
  useDesk,
  type SplitPreset,
} from "./deskStore";
import { togglePinnedSync } from "./PinnedPicker";
import { TeamSeatSwitcher } from "@/modules/team/TeamSeatSwitcher";
import { ControlCenterButton } from "./mac/ControlCenter";
import { MacMenubarLead } from "./mac/MenubarLead";
import { useMac } from "./mac/macStore";

/* ------------------------------------------------------------------ 顶栏实时跳动「今日已赚」暖金胶囊（Item 19） */
export function HourlyWageHeaderCapsule() {
  const { config, snapshot, togglePrivacyMask } = useHourlyWageLive(1000);
  if (!config.showInHeader) return null;

  return (
    <div className="hh-wage-pill" role="group" aria-label="今日已赚实时时薪胶囊">
      <button
        type="button"
        className="hh-wage-pill__main"
        onClick={() => showSettings("wage")}
        title={`点击配置每日时薪（折算 ¥${formatCurrencyValue(snapshot.hourlyRate, config.privacyMask)}/小时）`}
      >
        <Coins size={13} className="hh-wage-pill__icon" />
        <span className="hh-wage-pill__label">今日已赚</span>
        <strong className="hh-wage-pill__val">
          ¥{formatCurrencyValue(snapshot.earnedToday, config.privacyMask)}
        </strong>
      </button>
      <button
        type="button"
        className="hh-wage-pill__eye"
        onClick={(e) => {
          e.stopPropagation();
          togglePrivacyMask();
        }}
        title={config.privacyMask ? "显示今日已赚数字" : "一键隐藏数字防窥"}
        aria-label={config.privacyMask ? "显示今日已赚数字" : "隐藏数字防窥"}
      >
        {config.privacyMask ? <EyeOff size={12} /> : <Eye size={12} />}
      </button>
    </div>
  );
}

/* ------------------------------------------------------------------ Avatar Hover/Click Profile & Credits Card */
export function AccountButton() {
  const trial = useTrialInfo();
  const conn = useConn();
  const membership = useSession((s) => s.membership);
  const openLogin = useUi((s) => s.openLogin);
  const team = useTeamStore((s) => s.team);
  const teamEnabled = useTeamStore((s) => s.enabled);
  const switchToPersonalMode = useTeamStore((s) => s.switchToPersonalMode);
  const switchToTeamMode = useTeamStore((s) => s.switchToTeamMode);

  const user = conn.user;
  const isLoggedIn = Boolean(conn.token && user);
  const name = user ? user.displayName || user.username : "未登录创作者";
  // 用户在「个人资料」里上传的头像优先；未设置时用花花头像
  const src = user?.avatarUrl ? authMediaUrl(user.avatarUrl) : "/brand/huahua-face-64.png";
  const friendCode = user?.friendCode || "";
  const tier = membership?.plan?.name || "免费体验版";
  const availPoints = Math.floor(effectiveAvailablePoints(membership));

  const btnRef = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  const hoverTimerRef = useRef<number | null>(null);

  const clearHoverTimer = () => {
    if (hoverTimerRef.current) {
      window.clearTimeout(hoverTimerRef.current);
      hoverTimerRef.current = null;
    }
  };

  const handleMouseEnter = () => {
    clearHoverTimer();
    setOpen(true);
  };

  const handleMouseLeave = () => {
    clearHoverTimer();
    hoverTimerRef.current = window.setTimeout(() => {
      setOpen(false);
    }, 200);
  };

  useEffect(() => () => clearHoverTimer(), []);

  return (
    <>
      <button
        ref={btnRef}
        type="button"
        className="hh-avatar-btn"
        aria-label="个人信息与积分中心"
        aria-expanded={open}
        onMouseEnter={handleMouseEnter}
        onMouseLeave={handleMouseLeave}
        onClick={() => setOpen((v) => !v)}
      >
        <span style={{ pointerEvents: "none", display: "contents" }}>
          <Avatar name={name} size={26} src={src} />
        </span>
      </button>

      <Popover open={open} anchorEl={btnRef.current} onClose={() => setOpen(false)} align="end">
        <div
          className="hh-account-card"
          onMouseEnter={handleMouseEnter}
          onMouseLeave={handleMouseLeave}
        >
          <div className="hh-account-card__head">
            <Avatar name={name} size={42} src={src} />
            <div className="hh-account-card__identity">
              <div className="hh-row hh-gap-1" style={{ flexWrap: "wrap" }}>
                <strong className="hh-account-card__name hh-ellipsis">{name}</strong>
                <Badge tone="accent" icon={<Crown size={11} />}>
                  {tier}
                </Badge>
              </div>
              <div className="hh-account-card__sub">
                {isLoggedIn ? (
                  <>
                    <span>@{user?.username}</span>
                    {friendCode && (
                      <button
                        type="button"
                        className="hh-account-card__code"
                        title="点击复制好友号"
                        onClick={async () => {
                          await copyText(friendCode);
                          toast.success(`已复制好友号 ${friendCode}`);
                        }}
                      >
                        <span>{friendCode}</span>
                        <Copy size={10} />
                      </button>
                    )}
                  </>
                ) : (
                  <span>登录后同步多端会员权益与资产</span>
                )}
              </div>
            </div>
          </div>

          {team && (
            <div className="hh-account-card__mode">
              <button
                type="button"
                className={clsx("hh-account-mode-btn", !teamEnabled && "hh-account-mode-btn--active")}
                onClick={async () => {
                  await switchToPersonalMode();
                  await useSession.getState().refreshMembership().catch(() => null);
                  toast.success("已切回个人独立模式");
                }}
              >
                <User size={13} />
                <span>个人模式</span>
                {!teamEnabled && <Check size={12} />}
              </button>
              <button
                type="button"
                className={clsx("hh-account-mode-btn", teamEnabled && "hh-account-mode-btn--active")}
                onClick={async () => {
                  await switchToTeamMode();
                  await useSession.getState().refreshMembership().catch(() => null);
                  toast.success(`已切换至团队「${team.name}」`);
                }}
              >
                <Users size={13} />
                <span className="hh-ellipsis">团队 · {team.name}</span>
                {teamEnabled && <Check size={12} />}
              </button>
            </div>
          )}

          <div className="hh-account-card__menu">
            <button
              type="button"
              className="hh-account-menu-item"
              onClick={() => {
                setOpen(false);
                showSettings("profile");
              }}
            >
              <User size={15} />
              <span>个人资料与账号安全</span>
            </button>
            <button
              type="button"
              className="hh-account-menu-item"
              onClick={() => {
                setOpen(false);
                showSettings("team");
              }}
            >
              <Users size={15} />
              <span>团队模式与共享空间</span>
              {teamEnabled && <Badge tone="success">共享中</Badge>}
            </button>
            <button
              type="button"
              className="hh-account-menu-item"
              onClick={() => {
                setOpen(false);
                showSettings("wage");
              }}
            >
              <Coins size={15} />
              <span>每日时薪计算器</span>
            </button>
            <button
              type="button"
              className="hh-account-menu-item"
              onClick={() => {
                setOpen(false);
                navigate("membership-center");
              }}
            >
              <Sparkles size={15} />
              <span>会员权益与账单明细</span>
            </button>
            <button
              type="button"
              className="hh-account-menu-item"
              onClick={() => {
                setOpen(false);
                showSettings("general");
              }}
            >
              <Settings size={15} />
              <span>系统设置与主题强调色</span>
            </button>
            {user?.role === "admin" && (
              <button
                type="button"
                className="hh-account-menu-item"
                onClick={() => {
                  setOpen(false);
                  showSettings("admin");
                }}
              >
                <LayoutGrid size={15} />
                <span>站长与官方渠道管理后台</span>
              </button>
            )}
            <button
              type="button"
              className="hh-account-menu-item"
              onClick={() => {
                setOpen(false);
                openLogin();
              }}
            >
              {isLoggedIn ? <LogOut size={15} /> : <LogIn size={15} />}
              <span>{isLoggedIn ? "切换账号 / 退出登录" : "登录 / 注册账号"}</span>
            </button>
          </div>

          <div className="hh-account-card__wallet">
            <div
              className="hh-account-card__points"
              role="button"
              tabIndex={0}
              title="会员与价格"
              onClick={() => {
                setOpen(false);
                navigate("membership-center");
              }}
            >
              <span className="hh-account-card__points-label">当前权益</span>
              <strong className="hh-account-card__points-val" style={{ fontSize: 13 }}>
                {trial.paid ? "会员" : trial.active ? `首月免费 · 剩${trial.daysLeft}天` : "包月 ¥30 · 单月 ¥39"}
              </strong>
            </div>
            <Button
              size="sm"
              variant="primary"
              icon={<Sparkles size={13} />}
              onClick={() => {
                setOpen(false);
                navigate("membership-center");
              }}
            >
              免费权益
            </Button>
          </div>
        </div>
      </Popover>
    </>
  );
}

/* ------------------------------------------------------------------ Item 9 & Item 11: 顶栏「苹果 Mac 台前调度」+「自由分屏位置任选」双模式控制器 */
function presetMenuIcon(id: SplitPreset) {
  switch (id) {
    case "lr-2":
      return <Columns2 size={14} />;
    case "tb-2":
      return <Rows2 size={14} />;
    case "l1-r2":
      return <LayoutPanelLeft size={14} />;
    case "l2-r1":
      return <LayoutPanelTop size={14} />;
    case "grid-4":
      return <Grid2x2 size={14} />;
  }
}

function MultiWindowControls({ focusedToolId }: { focusedToolId?: string }) {
  const layoutMode = useDesk((s) => s.layoutMode);
  const splitPreset = useDesk((s) => s.splitPreset);
  const enterStageMode = useDesk((s) => s.enterStageMode);
  const enterSplitMode = useDesk((s) => s.enterSplitMode);
  const exitMultiMode = useDesk((s) => s.exitMultiMode);
  const openCount = useWindows((s) => s.wins.filter((w) => w.id !== "home").length);

  const splitMenuItems = useMemo<MenuItemDef[]>(() => {
    const items: MenuItemDef[] = [{ section: "自由分屏（每个槽位均可自由选位置）" }];
    for (const p of SPLIT_PRESETS) {
      const isCurrent = layoutMode === "split" && splitPreset === p.id;
      items.push({
        label: p.label,
        icon: presetMenuIcon(p.id),
        hint: isCurrent ? <Badge tone="accent">当前</Badge> : undefined,
        onSelect: () => enterSplitMode(p.id, focusedToolId),
      });
    }
    items.push(
      { separator: true },
      {
        label: "苹果 Mac 台前调度切屏",
        icon: <Layers size={14} />,
        hint: layoutMode === "stage" ? <Badge tone="accent">当前</Badge> : undefined,
        onSelect: () => enterStageMode(focusedToolId),
      }
    );
    if (layoutMode !== "single") {
      items.push(
        { separator: true },
        {
          label: "恢复单窗口全铺",
          icon: <Maximize2 size={14} />,
          onSelect: () => exitMultiMode(focusedToolId),
        }
      );
    }
    return items;
  }, [layoutMode, splitPreset, enterSplitMode, enterStageMode, exitMultiMode, focusedToolId]);

  return (
    <div className="hh-multiwin-group" role="group" aria-label="多窗口台前调度与自由分屏">
      <Tooltip content="苹果 macOS 台前调度切屏（左侧 3D 窗口叠放，点击平滑切入中心主舞台）" side="bottom">
        <button
          type="button"
          className={clsx("hh-detach-btn", layoutMode === "stage" && "hh-detach-btn--active")}
          onClick={() => {
            if (layoutMode === "stage") exitMultiMode(focusedToolId);
            else enterStageMode(focusedToolId);
          }}
        >
          <Layers size={12} />
          <span className="hh-multiwin-btn__text">
            {layoutMode === "stage" && openCount > 0 ? `台前 (${openCount})` : "台前调度"}
          </span>
        </button>
      </Tooltip>

      <div className="hh-split-combo">
        <Tooltip content="自由分屏同屏（支持左右/上下/三屏/田字四宫格，任意窗口自由选位置）" side="bottom">
          <button
            type="button"
            className={clsx(
              "hh-detach-btn hh-split-combo__main",
              layoutMode === "split" && "hh-detach-btn--active"
            )}
            onClick={() => {
              if (layoutMode === "split") exitMultiMode(focusedToolId);
              else enterSplitMode(splitPreset, focusedToolId);
            }}
          >
            <Columns2 size={12} />
            <span className="hh-multiwin-btn__text">自由分屏</span>
          </button>
        </Tooltip>

        <Menu
          width={236}
          items={splitMenuItems}
          trigger={
            <button
              type="button"
              className={clsx(
                "hh-detach-btn hh-split-combo__arrow",
                layoutMode === "split" && "hh-detach-btn--active"
              )}
              aria-label="选择分屏布局模式"
              title="选择分屏布局"
            >
              <ChevronDown size={11} />
            </button>
          }
        />
      </div>
    </div>
  );
}

/* ------------------------------------------------------------------ Item 16: 顶栏紧凑「中窗 / 大窗」一键尺寸切换 */
function WindowPresetButton() {
  const windowPreset = useDesk((s) => s.windowPreset);
  const setWindowPresetMode = useDesk((s) => s.setWindowPresetMode);
  const isMedium = windowPreset === "medium";

  return (
    <div className="hh-win-preset-seg" role="group" aria-label="窗口尺寸切换">
      <Tooltip content="中等窗舒适模式（1160×740 紧凑呼吸感布局）" side="bottom">
        <button
          type="button"
          className={clsx("hh-win-preset-seg__btn", isMedium && "hh-win-preset-seg__btn--active")}
          onClick={() => setWindowPresetMode("medium")}
        >
          <Minimize2 size={11} />
          <span>中窗</span>
        </button>
      </Tooltip>
      <Tooltip content="大窗 / 最大化沉浸铺满模式" side="bottom">
        <button
          type="button"
          className={clsx("hh-win-preset-seg__btn", !isMedium && "hh-win-preset-seg__btn--active")}
          onClick={() => setWindowPresetMode("maximized")}
        >
          <Maximize2 size={11} />
          <span>大窗</span>
        </button>
      </Tooltip>
    </div>
  );
}


/* ------------------------------------------------------------------ 快捷应用 / 客服 / 更新 菜单（经典顶栏与 Mac 顶栏共用） */
export function QuickAppsMenu({ mac }: { mac?: boolean }) {
  const openSheet = useUi((s) => s.openSheet);
  const hasNewUpdate = useUpdaterStore((s) => Boolean(s.hasUpdate && !s.status?.isIgnored));
  const latestUpdateVersion = useUpdaterStore((s) => s.latestVersion);
  const handleDirectLxMusic = async () => {
    if (isInDesktopShell() && openLxMusic()) {
      return;
    }
    try {
      await api.post("/api/v1/ecosystem/lx-music/launch", {});
      toast.success("已启动洛雪音乐");
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const handleDirectHuahuaFilm = async () => {
    if (isInDesktopShell() && openHuahuaFilm()) {
      return;
    }
    try {
      await api.post("/api/v1/ecosystem/film/launch", {});
      toast.success("已启动花花影视");
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  return (
    <Menu
          width={232}
          items={[
            ...(mac
              ? []
              : ([
                  { label: "切换到 Mac 风格界面", icon: <Sparkles />, onSelect: () => useMac.getState().setShellStyle("mac") },
                  { separator: true },
                ] as MenuItemDef[])),
            { section: "快捷应用与工具" },
            { label: "全能短剧视频下载 3.1.0", icon: <Film />, onSelect: () => navigate("tiktok-drama-downloader") },
            { label: "洛雪音乐", icon: <Music />, onSelect: () => void handleDirectLxMusic() },
            { label: "花花影视", icon: <Film />, onSelect: () => void handleDirectHuahuaFilm() },
            { label: "每日时薪计算器", icon: <Coins />, onSelect: () => showSettings("wage") },
            {
              label: "新手五步功能引导",
              icon: <Compass />,
              onSelect: () => window.dispatchEvent(new CustomEvent("huahua:open-onboarding")),
            },
            { separator: true },
            { section: "客服与支持" },
            { label: "在线客服（实时沟通）", icon: <Headset />, onSelect: () => openSheet("live-support") },
            { label: "联系我们", icon: <Mail />, onSelect: () => openSheet("contact-us") },
            { label: "反馈问题（Bug）", icon: <Bug />, onSelect: () => navigate("bug-feedback") },
            { label: "使用教程", icon: <BookMarked />, onSelect: () => navigate("usage-guide") },
            { separator: true },
            { label: "系统公告", icon: <Megaphone />, onSelect: () => openSheet("announcement") },
            {
              label: "检查更新",
              icon: <RefreshCw />,
              hint: hasNewUpdate ? (
                <Badge tone="accent">{latestUpdateVersion ? `v${latestUpdateVersion}` : "发现新版本"}</Badge>
              ) : undefined,
              onSelect: () => openSheet("check-update"),
            },
          ]}
          trigger={
            <IconButton size="sm" label={hasNewUpdate ? "快捷应用（发现新版本）" : "快捷应用"} badge={hasNewUpdate}>
              {mac ? <Ellipsis /> : <LayoutGrid />}
            </IconButton>
          }
        />
  );
}

/* ------------------------------------------------------------------ Notification center */
export function NotificationButton() {
  const { items, unreadCount, markAllRead } = useNotices();
  const ref = useRef<HTMLButtonElement>(null);
  const open = useUi((s) => s.notifyOpen);
  const setOpen = useUi((s) => s.setNotifyOpen);
  return (
    <>
      <IconButton ref={ref} size="sm" label="通知中心" badge={unreadCount} active={open} onClick={() => setOpen(!open)}>
        <Bell />
      </IconButton>
      <Popover open={open} anchorEl={ref.current} onClose={() => setOpen(false)} align="end">
        <div className="hh-notify">
          <div className="hh-notify__head">
            <strong>通知</strong>
            <Button size="sm" variant="ghost" icon={<CheckCheck />} onClick={markAllRead} disabled={!unreadCount}>
              全部已读
            </Button>
          </div>
          <div className="hh-notify__list">
            {items.length === 0 ? (
              <EmptyState compact cat title="暂时没有新通知" description="系统公告、Bug 回执与 @ 提醒会汇总在这里" />
            ) : (
              items.map((n) => (
                <div
                  key={n.id}
                  className={clsx("hh-notify__item", n.unread && "hh-notify__item--unread")}
                  onClick={() => {
                    setOpen(false);
                    n.onOpen?.();
                  }}
                >
                  <div className="hh-notify__icon">
                    {n.kind === "announcement" ? (
                      <Megaphone />
                    ) : n.kind === "bug" ? (
                      <Bug />
                    ) : n.kind === "chat" ? (
                      <MessageCircle />
                    ) : (
                      <Bell />
                    )}
                  </div>
                  <div style={{ minWidth: 0, flex: 1 }}>
                    <div className="hh-notify__title">{n.title}</div>
                    {n.body && <div className="hh-notify__body">{n.body}</div>}
                    {n.time && <div className="hh-notify__time">{fmtRelative(n.time)}</div>}
                  </div>
                </div>
              ))
            )}
          </div>
        </div>
      </Popover>
    </>
  );
}

/* ------------------------------------------------------------------ Slim 44px Header */
export function Header({ variant }: { variant?: "mac" } = {}) {
  const mac = variant === "mac";
  const deskView = useDesk((s) => s.view);
  const focusedId = useWindows((s) => s.focusedId);
  const tools = useTools();
  const visibleTools = useVisibleTools();
  const conn = useConn();
  const pinned = usePrefs((s) => s.pinned);
  const chatOpen = useUi((s) => s.chatDrawerOpen);
  const setChatOpen = useUi((s) => s.setChatDrawerOpen);
  const openLogin = useUi((s) => s.openLogin);
  const openSheet = useUi((s) => s.openSheet);
  const chat = useChatUnread();
  const petHudOpen = usePetAgentStore((s) => s.hudOpen);
  const hasNewUpdate = useUpdaterStore((s) => Boolean(s.hasUpdate && !s.status?.isIgnored));
  const latestUpdateVersion = useUpdaterStore((s) => s.latestVersion);

  const byId = useMemo(() => new Map(tools.map((t) => [t.id, t])), [tools]);
  const isLoggedIn = Boolean(conn.token && conn.user);
  const focusedTool = focusedId ? byId.get(focusedId) : undefined;
  const activeSpace = SPACES.find((s) => s.id === (focusedTool ? focusedTool.space : deskView));
  const activeSpaceCount = useMemo(
    () => (activeSpace ? visibleTools.filter((t) => t.space === activeSpace.id && t.id !== "home").length : 0),
    [activeSpace, visibleTools]
  );
  const SpaceIcon = activeSpace?.icon;
  const ToolIcon = focusedTool?.Icon;
  const isFocusedPinned = focusedTool ? pinned.includes(focusedTool.id) : false;
  const sameSpaceName = Boolean(focusedTool && activeSpace && focusedTool.name === activeSpace.name);

  const handleOpenSpaceOverview = () => {
    if (activeSpace) {
      if (activeSpace.id === "eco") showSettings("general");
      else showDesk(activeSpace.id);
    } else {
      showDesk("home");
    }
  };

  return (
    <header className={clsx("hh-header", mac && "hh-menubar")}>
      {mac && <MacMenubarLead />}
      <div className="hh-header__left">
        <div className="hh-crumbs">
          {focusedTool && activeSpace && !sameSpaceName && activeSpaceCount > 1 ? (
            <>
              <Tooltip
                content={activeSpace.id === "lounge" ? "返回休闲娱乐大厅" : `查看「${activeSpace.name}」板块总览`}
                side="bottom"
              >
                <button
                  type="button"
                  className="hh-crumbs__btn"
                  onClick={handleOpenSpaceOverview}
                >
                  {SpaceIcon && <SpaceIcon style={{ color: activeSpace.color }} />}
                  <span>{activeSpace.name}</span>
                </button>
              </Tooltip>
              <span className="hh-crumbs__sep">/</span>
              <span className="hh-crumbs__tool">
                {ToolIcon && <ToolIcon style={{ color: activeSpace.color }} />}
                <span className="hh-crumbs__title" title={focusedTool.name}>
                  {focusedTool.name}
                </span>
              </span>
            </>
          ) : focusedTool ? (
            <span className="hh-crumbs__tool">
              {ToolIcon && <ToolIcon style={{ color: activeSpace?.color }} />}
              <span className="hh-crumbs__title" title={focusedTool.name}>
                {focusedTool.name}
              </span>
            </span>
          ) : deskView === "home" ? (
            <span className="hh-crumbs__title">花花创作工作室</span>
          ) : deskView === "settings" ? (
            <span className="hh-crumbs__space">
              <Settings />
              <span className="hh-crumbs__title">设置</span>
            </span>
          ) : (
            <span className="hh-crumbs__space">
              {SpaceIcon && <SpaceIcon style={{ color: activeSpace?.color }} />}
              <span className="hh-crumbs__title">{activeSpace?.name}</span>
              <Badge tone="neutral">板块总览</Badge>
            </span>
          )}
        </div>

        {focusedTool && (
          <Tooltip content={isFocusedPinned ? "已加入我的常用（点击移除）" : "添加到我的常用"} side="bottom">
            <button
              type="button"
              className={clsx("hh-crumb-star", isFocusedPinned && "hh-crumb-star--on")}
              aria-label={isFocusedPinned ? "从我的常用移除" : "添加到我的常用"}
              aria-pressed={isFocusedPinned}
              onClick={() => togglePinnedSync(focusedTool.id, { notify: true, toolName: focusedTool.short })}
            >
              <Star size={13} fill={isFocusedPinned ? "currentColor" : "none"} />
            </button>
          </Tooltip>
        )}
      </div>

      <div className="hh-header__right">
        <div
          id="hh-page-actions"
          className="hh-page-actions"
          style={focusedId === "team-chat" ? { display: "none" } : undefined}
        />

        <HourlyWageHeaderCapsule />

        <div className="hh-header__tool-ctrls">
          {!mac && <MultiWindowControls focusedToolId={focusedTool?.id} />}

          {focusedTool && focusedTool.id !== "team-chat" && (
            <Tooltip content={`把「${focusedTool.name}」单独拎出为独立窗口使用`} side="bottom">
              <button
                type="button"
                className="hh-detach-btn hh-detach-btn--popout"
                onClick={() => {
                  if (focusedTool.id === "huahua-edit" && isInDesktopShell()) {
                    launchHuahuaEditIfDesktop();
                  } else {
                    openDetachedTool(focusedTool.id, focusedTool.name);
                  }
                }}
              >
                <ExternalLink size={12} />
                <span className="hh-popout-text">拎出</span>
              </button>
            </Tooltip>
          )}
        </div>

        {!mac && <WindowPresetButton />}

        <QuickAppsMenu mac={mac} />
        {mac && <ControlCenterButton />}
        <NotificationButton />
        <TeamSeatSwitcher />
        {!mac && <button
          type="button"
          className={clsx("hh-chat-pill-btn", petHudOpen && "hh-chat-pill-btn--active")}
          onClick={() => usePetAgentStore.getState().toggleHud()}
          title="召唤花花 AI 助手 (Ctrl+Shift+A)"
        >
          <Bot size={14} />
          <span className="hh-pill-text">桌宠AI</span>
        </button>}
        <button
          type="button"
          className={clsx("hh-chat-pill-btn", chatOpen && "hh-chat-pill-btn--active")}
          onClick={() => setChatOpen(!chatOpen)}
          title="打开好友聊天 (Ctrl+J)"
        >
          <MessageCircle size={14} />
          <span className="hh-pill-text">聊天</span>
          {chat.unread > 0 && <span className="hh-chat-pill-btn__dot">{chat.unread > 99 ? "99+" : chat.unread}</span>}
        </button>
        {!isLoggedIn && (
          <button
            type="button"
            className="hh-login-pill-btn"
            onClick={() => openLogin()}
            title="账号登录、官网一机一码注册绑定或微信扫码"
          >
            <LogIn size={13} />
            <span>登录</span>
          </button>
        )}
        <AccountButton />
      </div>
    </header>
  );
}
