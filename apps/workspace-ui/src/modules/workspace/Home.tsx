import { useMemo, useState, type CSSProperties } from "react";
import {
  ArrowUpRight,
  BookMarked,
  CalendarDays,
  Clock,
  Cloud,
  ExternalLink,
  History,
  LayoutGrid,
  ListChecks,
  Monitor,
  Plus,
  RefreshCw,
  RotateCcw,
  Search,
  Star,
  X,
} from "lucide-react";
import { useConn } from "@/core/conn";
import { openDetachedTool } from "@/core/desktop";
import { usePrefs } from "@/core/prefs";
import { navigate } from "@/core/router";
import { useSession } from "@/core/session";
import { useUi } from "@/core/ui-store";
import { useWindows } from "@/core/window";
import { SPACES, type ResolvedTool, type SpaceId, type ToolPageProps } from "@/registry/tools";
import { useUpdaterStore } from "@/features/system";
import { getPreferredToolForSpace, openSpaceDirect, showDesk, useDesk } from "@/shell/deskStore";
import { PinnedPickerDialog, togglePinnedSync } from "@/shell/PinnedPicker";
import { useTools } from "@/shell/useTools";
import { Badge, Button, Dialog, HuahuaCat, Kbd, toast, useContextMenu } from "@/ui";
import { SalaryCard } from "./home/SalaryCard";
import { useHomeStudio } from "./home/useHomeStudio";
import s from "./Home.module.css";

const WEEKDAYS = ["星期日", "星期一", "星期二", "星期三", "星期四", "星期五", "星期六"];

function getTimeGreeting(d: Date): { greet: string; mood: "happy" | "sleepy" | "curious" } {
  const h = d.getHours();
  if (h < 6) return { greet: "夜深了", mood: "sleepy" };
  if (h < 9) return { greet: "早安", mood: "happy" };
  if (h < 12) return { greet: "上午好", mood: "happy" };
  if (h < 14) return { greet: "中午好", mood: "curious" };
  if (h < 18) return { greet: "下午好", mood: "happy" };
  if (h < 22) return { greet: "晚上好", mood: "happy" };
  return { greet: "夜深了", mood: "sleepy" };
}

function formatTodayHeader(d: Date): string {
  return `${d.getFullYear()}年${d.getMonth() + 1}月${d.getDate()}日 · ${WEEKDAYS[d.getDay()]}`;
}

/** 离屏提醒与薪资弹窗主体：仅弹窗打开时加载，保持首页零冗余请求 */
function SalaryDialogBody() {
  const studio = useHomeStudio();
  return (
    <SalaryCard
      salary={studio.salary}
      fetchedAt={studio.fetchedAt}
      loading={studio.loading}
      error={studio.error}
      onReload={() => studio.reload()}
      onUpdated={studio.setSalary}
    />
  );
}

export default function Home(_props: ToolPageProps) {
  const conn = useConn();
  const health = useSession((st) => st.health);
  const tools = useTools();
  const pinned = usePrefs((st) => st.pinned);
  const recent = usePrefs((st) => st.recent);
  const resetDefaultPinned = usePrefs((st) => st.resetDefaultPinned);
  const lastToolBySpace = useDesk((st) => st.lastToolBySpace);
  const wins = useWindows((st) => st.wins);
  const openSheet = useUi((st) => st.openSheet);
  const setPaletteOpen = useUi((st) => st.setPaletteOpen);
  const hasNewUpdate = useUpdaterStore((st) => Boolean(st.hasUpdate && !st.status?.isIgnored));
  const ctx = useContextMenu();

  const [pickerOpen, setPickerOpen] = useState(false);
  const [salaryOpen, setSalaryOpen] = useState(false);

  const toolMap = useMemo(() => new Map(tools.map((t) => [t.id, t])), [tools]);
  const spaceMap = useMemo(() => new Map(SPACES.map((sp) => [sp.id, sp])), []);
  const openIds = useMemo(() => new Set(wins.map((w) => w.id)), [wins]);

  const toolsBySpace = useMemo(() => {
    const m = new Map<SpaceId, ResolvedTool[]>();
    for (const sp of SPACES) m.set(sp.id, []);
    for (const t of tools) {
      if (t.id === "home") continue;
      const arr = m.get(t.space);
      if (arr) arr.push(t);
    }
    return m;
  }, [tools]);

  const creativeSpaces = useMemo(
    () => SPACES.filter((sp) => sp.inSidebar && (sp.id !== "more" || (toolsBySpace.get("more")?.length || 0) > 0)),
    [toolsBySpace]
  );

  const pinnedTools = useMemo(
    () => pinned.map((id) => toolMap.get(id)).filter((t): t is ResolvedTool => Boolean(t && t.id !== "home")),
    [pinned, toolMap]
  );

  const recentTools = useMemo(
    () => recent.map((id) => toolMap.get(id)).filter((t): t is ResolvedTool => Boolean(t && t.id !== "home")).slice(0, 6),
    [recent, toolMap]
  );

  const nowDate = new Date();
  const { greet, mood } = getTimeGreeting(nowDate);
  const displayName = conn.user?.displayName || conn.user?.username || "创作者";
  const isRemote = conn.mode === "remote" || health?.mode === "server";
  const totalToolsCount = tools.filter((t) => t.id !== "home").length || tools.length;

  return (
    <div className={s.root}>
      <div className={s.inner}>
        {/* 1. 轻盈暖焦顶栏问候条 */}
        <section className={s.heroBar} aria-label="欢迎与快速搜索">
          <div className={s.heroLeft}>
            <button
              type="button"
              className={s.heroCatBtn}
              title="点一点金渐层花花打招呼"
              onClick={() => toast.info("喵呜～金渐层花花已经把工具都排整齐了，挑一个开始创作吧！")}
            >
              <HuahuaCat mood={mood} size={52} />
            </button>
            <div className={s.heroInfo}>
              <h1 className={s.heroGreeting}>
                {greet}，<span className={s.heroName}>{displayName}</span>
              </h1>
              <div className={s.heroMeta}>
                <span className={s.heroMetaItem}>
                  <CalendarDays size={13} />
                  {formatTodayHeader(nowDate)}
                </span>
                <span className={s.heroMetaDot}>·</span>
                <span className={s.heroStatusPill}>
                  {isRemote ? <Cloud size={12} /> : <Monitor size={12} />}
                  <span>{isRemote ? "云端协同" : "本机微内核"}</span>
                </span>
              </div>
            </div>
          </div>

          <button
            type="button"
            className={s.heroSearch}
            onClick={() => setPaletteOpen(true)}
            aria-label={`搜索全部 ${totalToolsCount} 项工具`}
          >
            <Search size={15} />
            <span className={s.heroSearchText}>搜索全部 {totalToolsCount} 项工具…</span>
            <span className={s.heroSearchKeys}>
              <Kbd>Ctrl</Kbd>
              <Kbd>K</Kbd>
            </span>
          </button>
        </section>

        {/* 2. 首页视觉核心 C 位——「我的常用」大网格 */}
        <section className={s.block} aria-label="我的常用">
          <div className={s.sectionHead}>
            <div className={s.sectionTitle}>
              <Star size={16} />
              <span>我的常用</span>
              <span className={s.sectionHint}>点击直达工作台 · 支持自由增删与右键操作</span>
            </div>
            <Button size="sm" variant="secondary" icon={<Plus size={14} />} onClick={() => setPickerOpen(true)}>
              添加常用
            </Button>
          </div>

          {pinnedTools.length === 0 ? (
            <div className={s.pinnedEmpty}>
              <div className={s.pinnedEmptyText}>
                <strong>还没有置顶常用工具</strong>
                <span>把每天高频使用的工具固定在这里，开机 1 秒直达</span>
              </div>
              <div className="hh-row hh-gap-2">
                <Button size="sm" variant="primary" icon={<Plus size={14} />} onClick={() => setPickerOpen(true)}>
                  添加常用工具
                </Button>
                <Button
                  size="sm"
                  variant="ghost"
                  icon={<RotateCcw size={13} />}
                  onClick={() => {
                    resetDefaultPinned();
                    toast.success("已恢复 6 项精选主力工具");
                  }}
                >
                  恢复默认推荐
                </Button>
              </div>
            </div>
          ) : (
            <div className={s.tiles}>
              {pinnedTools.map((t) => {
                const Icon = t.Icon;
                const sp = spaceMap.get(t.space);
                const isRunning = openIds.has(t.id);
                const tileStyle = {
                  ["--tile-c1" as any]: sp?.color || "#F4B04A",
                  ["--tile-c2" as any]: sp?.color2 || "#FF785A",
                } as CSSProperties;
                return (
                  <div
                    key={t.id}
                    className={s.tile}
                    style={tileStyle}
                    role="button"
                    tabIndex={0}
                    onClick={() => navigate(t.id)}
                    onKeyDown={(e) => {
                      if (e.key === "Enter" || e.key === " ") {
                        e.preventDefault();
                        navigate(t.id);
                      }
                    }}
                    onContextMenu={(e) =>
                      ctx.open(e, [
                        { label: `立即打开「${t.short}」`, icon: <Icon />, onSelect: () => navigate(t.id) },
                        { label: "在新窗口打开", icon: <ExternalLink />, onSelect: () => openDetachedTool(t.id, t.name) },
                        { separator: true },
                        { label: "从我的常用移除", icon: <X />, onSelect: () => togglePinnedSync(t.id) },
                      ])
                    }
                  >
                    <div className={s.tileTop}>
                      <span className={s.tileIcon}>
                        <Icon />
                      </span>
                      {isRunning && (
                        <Badge tone="success" dot>
                          运行中
                        </Badge>
                      )}
                    </div>
                    <div className={s.tileBody}>
                      <span className={s.tileName}>{t.short}</span>
                      <span className={s.tileDesc}>{t.description || sp?.name || t.group}</span>
                    </div>
                    <button
                      type="button"
                      className={s.tileRemove}
                      aria-label={`从我的常用移除 ${t.short}`}
                      title="从我的常用移除"
                      onClick={(e) => {
                        e.stopPropagation();
                        togglePinnedSync(t.id);
                      }}
                    >
                      <X size={13} />
                    </button>
                  </div>
                );
              })}
            </div>
          )}
        </section>

        {/* 3. 四大创作板块极简直达栏（4 张紧凑横卡一行，点击直出板块主力内容） */}
        <section className={s.block} aria-label="四大创作板块">
          <div className={s.sectionHead}>
            <div className={s.sectionTitle}>
              <LayoutGrid size={16} />
              <span>创作板块</span>
              <span className={s.sectionHint}>点击直接打开该板块上次使用或主力工具</span>
            </div>
          </div>

          <div className={s.spaces}>
            {creativeSpaces.map((sp) => {
              const Icon = sp.icon;
              const list = toolsBySpace.get(sp.id) || [];
              const preferred = getPreferredToolForSpace(sp.id, tools, lastToolBySpace);
              const isRemembered = Boolean(lastToolBySpace[sp.id] && preferred?.id === lastToolBySpace[sp.id]);
              return (
                <button
                  key={sp.id}
                  type="button"
                  className={s.space}
                  style={{ ["--sp-c1" as any]: sp.color, ["--sp-c2" as any]: sp.color2 } as CSSProperties}
                  onClick={() => openSpaceDirect(sp.id)}
                  onContextMenu={(e) =>
                    ctx.open(e, [
                      {
                        label: preferred ? `直出「${preferred.short}」` : `进入「${sp.name}」`,
                        icon: <Icon />,
                        onSelect: () => openSpaceDirect(sp.id),
                      },
                      {
                        label: `查看板块总览 (${list.length} 项)`,
                        icon: <LayoutGrid />,
                        onSelect: () => showDesk(sp.id),
                      },
                    ])
                  }
                >
                  <span className={s.spaceIcon}>
                    <Icon />
                  </span>
                  <span className={s.spaceBody}>
                    <span className={s.spaceName}>
                      <span className="hh-ellipsis">{sp.name}</span>
                      <span className={s.spaceCount}>{list.length}</span>
                    </span>
                    <span className={s.spaceSub}>
                      {preferred ? `${isRemembered ? "继续" : "主力"}：${preferred.short}` : sp.desc}
                    </span>
                  </span>
                  <ArrowUpRight size={15} className={s.spaceArrow} />
                </button>
              );
            })}
          </div>
        </section>

        {/* 4. 轻量底部：最近使用（1 行） + 极简快捷工具链 */}
        <footer className={s.footerArea}>
          {recentTools.length > 0 && (
            <div className={s.recentRow}>
              <span className={s.recentLabel}>
                <History size={13} />
                最近使用
              </span>
              <div className={s.chips}>
                {recentTools.map((t) => {
                  const Icon = t.Icon;
                  return (
                    <button key={t.id} type="button" className={s.chip} onClick={() => navigate(t.id)}>
                      <Icon />
                      <span>{t.short}</span>
                    </button>
                  );
                })}
              </div>
            </div>
          )}

          <div className={s.quickFoot}>
            <button type="button" className={s.quickLink} onClick={() => setSalaryOpen(true)}>
              <Clock size={13} />
              <span>下班提醒与薪资</span>
            </button>
            <span className={s.quickDot}>·</span>
            <button type="button" className={s.quickLink} onClick={() => navigate("daily-work")}>
              <ListChecks size={13} />
              <span>今日任务</span>
            </button>
            <span className={s.quickDot}>·</span>
            <button type="button" className={s.quickLink} onClick={() => navigate("usage-guide")}>
              <BookMarked size={13} />
              <span>新电脑教程</span>
            </button>
            <span className={s.quickDot}>·</span>
            <button type="button" className={s.quickLink} onClick={() => openSheet("check-update")}>
              <RefreshCw size={13} />
              <span>检查更新</span>
              {hasNewUpdate && <span className={s.quickBadge} aria-label="发现新版本" />}
            </button>
          </div>
        </footer>
      </div>

      <PinnedPickerDialog open={pickerOpen} onClose={() => setPickerOpen(false)} />

      <Dialog
        open={salaryOpen}
        onClose={() => setSalaryOpen(false)}
        title="下班提醒与秒薪计时"
        description="支持午休自动防双扣核算、下班前暖焦 TopMost 离屏提醒小窗与按需定时配置"
        icon={<Clock />}
        size="lg"
      >
        {salaryOpen && <SalaryDialogBody />}
      </Dialog>

      {ctx.node}
    </div>
  );
}
