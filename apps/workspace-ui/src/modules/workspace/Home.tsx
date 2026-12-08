import { useCallback, useEffect, useMemo, useState, type CSSProperties } from "react";
import {
  ArrowRight,
  ArrowUpRight,
  BookOpen,
  CalendarDays,
  CheckCircle2,
  Circle,
  Clapperboard,
  Coins,
  Compass,
  ExternalLink,
  Eye,
  EyeOff,
  Film,
  Globe,
  Headphones,
  ListChecks,
  Music,
  NotebookPen,
  Pin,
  Plus,
  RefreshCw,
  Scissors,
  SlidersHorizontal,
  Star,
  User,
  Users,
  Waypoints,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import { useConn } from "@/core/conn";
import { isInDesktopShell, openDetachedTool, openHuahuaFilm, openLxMusic } from "@/core/desktop";
import { clsx, fmtRelative } from "@/core/format";
import { usePrefs } from "@/core/prefs";
import { navigate } from "@/core/router";
import { useTeamStore } from "@/core/team";
import { SPACES, type ResolvedTool, type ToolPageProps } from "@/registry/tools";
import { formatCountdownHms, formatCurrencyValue, useHourlyWageLive } from "@/modules/settings/hourlyWage";
import { launchHuahuaEditIfDesktop, showSettings } from "@/shell/deskStore";
import { PinnedPickerDialog, togglePinnedSync, useShellContextMenu } from "@/shell/PinnedPicker";
import { useVisibleTools } from "@/shell/useTools";
import { Badge, Button, HuahuaCat, Skeleton, toast } from "@/ui";
import s from "./Home.module.css";

const WEEKDAYS = ["星期日", "星期一", "星期二", "星期三", "星期四", "星期五", "星期六"];

interface HomeTaskItem {
  id: string;
  date?: string;
  title: string;
  detail?: string;
  dramaName?: string;
  scheduleTime?: string;
  checkedAt?: string | null;
  afternoonVerifiedAt?: string | null;
  statusLabel?: string;
}

interface HomeMemoItem {
  id: string;
  title: string;
  content: string;
  pinned?: boolean;
  tags?: string[];
  updatedAt: string;
}

interface HomeDashboardPayload {
  ok?: boolean;
  today?: string;
  todayTasks?: HomeTaskItem[];
  todayTasksTotal?: number;
  todayTasksPending?: number;
  recentMemos?: HomeMemoItem[];
}

interface PipelineCardDef {
  num: string;
  title: string;
  subtitle: string;
  primaryToolId: string;
  primaryCta: string;
  accent: string;
  icon: React.ComponentType<{ size?: number; className?: string }>;
  subSteps: Array<{ label: string; toolId: string }>;
}

const PIPELINE_STEPS: PipelineCardDef[] = [
  {
    num: "01",
    title: "花花画布",
    subtitle: "AI 分镜、生图生视频与 108+ 技能无限节点画布",
    primaryToolId: "yingce-collab-canvas",
    primaryCta: "打开花花画布",
    accent: "#C96A2B",
    icon: Waypoints,
    subSteps: [{ label: "资产与 Skill 库", toolId: "skill-hub" }],
  },
  {
    num: "02",
    title: "花花剪辑",
    subtitle: "独立任务栏剪辑软件 + 封面生成 + 文案处理 + 双模型配音",
    primaryToolId: "huahua-edit",
    primaryCta: "启动花花剪辑",
    accent: "#E05263",
    icon: Scissors,
    subSteps: [
      { label: "封面生成", toolId: "cover-generator" },
      { label: "文案处理", toolId: "copywriting" },
      { label: "双模型配音", toolId: "tts-studio" },
      { label: "剧集粗剪", toolId: "drama-roughcut" },
    ],
  },
  {
    num: "03",
    title: "后期与审片",
    subtitle: "AI 积分初审 + 审片主管组内联动 + 智能分集/混剪",
    primaryToolId: "review-workspace",
    primaryCta: "进入审片交付",
    accent: "#149B6E",
    icon: Clapperboard,
    subSteps: [
      { label: "智能分集", toolId: "series-workflow" },
      { label: "智能混剪", toolId: "smart-mix" },
      { label: "剪映批处理", toolId: "jianying-batch" },
    ],
  },
  {
    num: "04",
    title: "榜单与数据",
    subtitle: "海外 TikTok 短剧热榜 + 国内飙升题材拆解 + 真实数据日报",
    primaryToolId: "overseas-drama-ranking",
    primaryCta: "查看短剧热榜",
    accent: "#2F7CC0",
    icon: Globe,
    subSteps: [
      { label: "数据日报", toolId: "drama-metrics" },
      { label: "剧集台账", toolId: "drama-registry" },
    ],
  },
];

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

function formatIsoDate(d: Date): string {
  const y = d.getFullYear();
  const m = String(d.getMonth() + 1).padStart(2, "0");
  const day = String(d.getDate()).padStart(2, "0");
  return `${y}-${m}-${day}`;
}

function stripPreview(raw: string): string {
  return String(raw || "")
    .replace(/!\[[^\]]*\]\([^)]*\)/g, " [图片] ")
    .replace(/[#>*_`~\[\]()]/g, " ")
    .replace(/\s+/g, " ")
    .trim();
}

export default function Home(_props: ToolPageProps) {
  const conn = useConn();
  const team = useTeamStore((st) => st.team);
  const teamEnabled = useTeamStore((st) => st.enabled);
  const pinned = usePrefs((st) => st.pinned);
  const visibleTools = useVisibleTools();
  const { config: wageCfg, snapshot: wageSnap, togglePrivacyMask } = useHourlyWageLive(1000);
  const ctx = useShellContextMenu();

  const [tasks, setTasks] = useState<HomeTaskItem[]>([]);
  const [memos, setMemos] = useState<HomeMemoItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [checkingTaskId, setCheckingTaskId] = useState("");
  const [pickerOpen, setPickerOpen] = useState(false);

  const byId = useMemo(() => new Map(visibleTools.map((t) => [t.id, t])), [visibleTools]);
  const spaceById = useMemo(() => new Map(SPACES.map((sp) => [sp.id, sp])), []);

  const pinnedTools = useMemo(() => {
    const out: ResolvedTool[] = [];
    const seen = new Set<string>();
    for (const rawId of pinned) {
      const id = rawId === "codex-edit" ? "huahua-edit" : rawId;
      if (!id || id === "home" || seen.has(id)) continue;
      const t = byId.get(id);
      if (t && !t.hidden) {
        seen.add(id);
        out.push(t);
      }
    }
    return out;
  }, [pinned, byId]);

  const loadStudioDesk = useCallback(async (silent = false) => {
    if (!silent) setLoading(true);
    const todayStr = formatIsoDate(new Date());
    try {
      const [dashRes, dailyRes, memoRes] = await Promise.all([
        api<HomeDashboardPayload>("/api/v1/studio/home-dashboard", {
          skipAuthPrompt: true,
          skipLicensePrompt: true,
        }).catch(() => null),
        api<{ tasks?: HomeTaskItem[] }>(`/api/v1/studio/daily-work?date=${encodeURIComponent(todayStr)}`, {
          skipAuthPrompt: true,
          skipLicensePrompt: true,
        }).catch(() => null),
        api<{ memos?: HomeMemoItem[] }>("/api/v1/studio/memos", {
          skipAuthPrompt: true,
          skipLicensePrompt: true,
        }).catch(() => null),
      ]);

      const nextTasks =
        (Array.isArray(dailyRes?.tasks) && dailyRes!.tasks!.length > 0
          ? dailyRes!.tasks!
          : dashRes?.todayTasks) || [];
      setTasks(nextTasks);

      const rawMemos =
        (Array.isArray(memoRes?.memos) && memoRes!.memos!.length > 0
          ? memoRes!.memos!
          : dashRes?.recentMemos) || [];
      const sortedMemos = [...rawMemos]
        .sort((a, b) => {
          const pinDiff = Number(Boolean(b.pinned)) - Number(Boolean(a.pinned));
          if (pinDiff !== 0) return pinDiff;
          return String(b.updatedAt || "").localeCompare(String(a.updatedAt || ""));
        })
        .slice(0, 3);
      setMemos(sortedMemos);
    } catch (e) {
      if (!silent) toast.error(errMsg(e), { title: "同步首页动态失败" });
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadStudioDesk(false);
  }, [loadStudioDesk]);

  const handleCheckTask = async (t: HomeTaskItem) => {
    if (t.checkedAt || t.afternoonVerifiedAt) return;
    setCheckingTaskId(t.id);
    try {
      await api("/api/v1/studio/daily-work/stage", {
        method: "POST",
        body: { taskId: t.id, stage: "check" },
      });
      toast.success(`已完成「${t.title}」`);
      await loadStudioDesk(true);
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setCheckingTaskId("");
    }
  };

  const handleLaunchTool = (toolId: string) => {
    navigate(toolId);
  };

  const handleDirectLxMusic = async () => {
    if (isInDesktopShell() && openLxMusic()) {
      toast.success("已唤起洛雪音乐");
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
      toast.success("已唤起花花影视");
      return;
    }
    try {
      await api.post("/api/v1/ecosystem/film/launch", {});
      toast.success("已启动花花影视");
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const nowDate = new Date();
  const { greet, mood } = getTimeGreeting(nowDate);
  const displayName = conn.user?.displayName || conn.user?.username || "创作者";
  const pendingCount = useMemo(
    () => tasks.filter((t) => !t.checkedAt && !t.afternoonVerifiedAt).length,
    [tasks]
  );

  return (
    <div className={s.root} id="hh-home-studio">
      <div className={s.inner}>
        {/* 1. 暖白工作室迎宾头栏 */}
        <header className={s.welcomeHeader}>
          <div className={s.welcomeIdentity}>
            <div className={s.mascotFrame}>
              <HuahuaCat mood={mood} size={52} className={s.mascotImg} />
            </div>
            <div className={s.welcomeCopy}>
              <div className={s.welcomeTitleRow}>
                <h1 className={s.welcomeTitle}>
                  {greet}，<span className={s.welcomeName}>{displayName}</span>
                </h1>
                <button
                  type="button"
                  id="hh-home-mode-badge"
                  className={clsx(s.modeBadge, teamEnabled && team && s.modeBadgeTeam)}
                  onClick={() => showSettings("team")}
                  title="点击管理个人独立模式或团队共享空间"
                >
                  {teamEnabled && team ? <Users size={12} /> : <User size={12} />}
                  <span>{teamEnabled && team ? `团队共享 · ${team.name}` : "个人独立模式"}</span>
                </button>
              </div>

              <div className={s.welcomeMeta}>
                <CalendarDays size={13} />
                <span>{formatTodayHeader(nowDate)}</span>
                <span className={s.metaSep}>·</span>
                <span>短剧与漫剧全流程暖白创作台</span>
              </div>
            </div>
          </div>

          <div className={s.welcomeActions}>
            {wageCfg.showInHeader && (
              <div className={s.wageCapsule} id="hh-home-wage-capsule">
                <button
                  type="button"
                  className={s.wageCapsuleMain}
                  onClick={() => showSettings("wage")}
                  title={
                    wageSnap.phase === "working"
                      ? `距下班还有 ${formatCountdownHms(wageSnap.remainSeconds)} · 点击配置每日时薪`
                      : "点击打开每日时薪计算器"
                  }
                >
                  <Coins size={13} className={s.wageCapsuleIcon} />
                  <span className={s.wageCapsuleLabel}>今日已赚</span>
                  <strong className={s.wageCapsuleVal}>
                    ¥{formatCurrencyValue(wageSnap.earnedToday, wageCfg.privacyMask)}
                  </strong>
                </button>
                <button
                  type="button"
                  className={s.wageCapsuleEye}
                  onClick={togglePrivacyMask}
                  aria-label={wageCfg.privacyMask ? "显示金额" : "隐藏金额防窥"}
                  title={wageCfg.privacyMask ? "显示金额" : "隐藏金额防窥"}
                >
                  {wageCfg.privacyMask ? <EyeOff size={12} /> : <Eye size={12} />}
                </button>
              </div>
            )}

            <Button
              id="hh-home-open-onboarding"
              size="sm"
              variant="secondary"
              icon={<Compass size={14} />}
              onClick={() => window.dispatchEvent(new CustomEvent("huahua:open-onboarding"))}
            >
              新手功能引导
            </Button>

            <Button
              id="hh-home-refresh-btn"
              size="sm"
              variant="ghost"
              icon={<RefreshCw size={13} className={loading ? s.spin : undefined} />}
              onClick={() => void loadStudioDesk(false)}
            >
              刷新
            </Button>
          </div>
        </header>

        {/* 2. 核心创作流水线四步直达带 */}
        <section className={s.pipelineSection} aria-label="核心创作工作流">
          <div className={s.sectionHeader}>
            <div className={s.sectionHeadingGroup}>
              <h2 className={s.sectionHeading}>核心创作流水线</h2>
              <span className={s.sectionHint}>从无限画布分镜、独立窗口剪辑到 AI 初审与热榜选品，一键直达</span>
            </div>
          </div>

          <div className={s.pipelineGrid}>
            {PIPELINE_STEPS.map((step) => {
              const Icon = step.icon;
              return (
                <article
                  key={step.num}
                  id={`hh-pipeline-step-${step.num}`}
                  className={s.stepCard}
                  style={{ ["--step-c" as any]: step.accent } as CSSProperties}
                >
                  <div className={s.stepTop}>
                    <span className={s.stepIndex}>{step.num}</span>
                    <span className={s.stepIconBox}>
                      <Icon size={17} />
                    </span>
                  </div>

                  <div className={s.stepBody}>
                    <h3 className={s.stepTitle}>
                      <button
                        type="button"
                        className={s.stepTitleBtn}
                        onClick={() => handleLaunchTool(step.primaryToolId)}
                      >
                        <span>{step.num} · {step.title}</span>
                        <ArrowUpRight size={15} className={s.stepArrow} />
                      </button>
                    </h3>
                    <p className={s.stepDesc}>{step.subtitle}</p>
                  </div>

                  <div className={s.stepFooter}>
                    <button
                      type="button"
                      className={s.stepPrimaryBtn}
                      onClick={() => handleLaunchTool(step.primaryToolId)}
                    >
                      <span>{step.primaryCta}</span>
                      <ArrowRight size={13} />
                    </button>

                    <div className={s.stepSubPills}>
                      {step.subSteps.map((sub) => (
                        <button
                          key={sub.toolId}
                          type="button"
                          className={s.stepSubPill}
                          onClick={() => handleLaunchTool(sub.toolId)}
                        >
                          {sub.label}
                        </button>
                      ))}
                    </div>
                  </div>
                </article>
              );
            })}
          </div>
        </section>

        {/* 3. 双栏实时创作案头（左：我的常用 + 今日排期任务 / 右：最近备忘笔记 + 影音音效工作坞） */}
        <div className={s.deskGrid}>
          {/* 左栏 */}
          <div className={s.deskCol}>
            {/* 我的常用与快捷直达 */}
            <section className={s.deskPanel} aria-label="我的常用与快捷直达">
              <div className={s.panelHead}>
                <div className={s.panelTitleWrap}>
                  <Star size={15} className={s.starAccent} />
                  <h2 className={s.panelTitle}>我的常用与快捷直达</h2>
                  <span className={s.panelCount}>{pinnedTools.length}</span>
                </div>
                <button
                  type="button"
                  id="hh-home-edit-favorites"
                  className={s.panelActionBtn}
                  onClick={() => setPickerOpen(true)}
                >
                  <SlidersHorizontal size={12} />
                  <span>编辑常用</span>
                </button>
              </div>

              {pinnedTools.length === 0 ? (
                <div className={s.emptyBlock}>
                  <span>还没有收藏常用工具，将每天高频使用的工具固定在此处可一键直达</span>
                  <Button size="sm" variant="secondary" icon={<Plus size={13} />} onClick={() => setPickerOpen(true)}>
                    挑选常用工具
                  </Button>
                </div>
              ) : (
                <div className={s.favPills}>
                  {pinnedTools.map((t) => {
                    const Icon = t.Icon;
                    const sp = spaceById.get(t.space);
                    return (
                      <button
                        key={t.id}
                        type="button"
                        className={s.favPill}
                        style={{ ["--fav-c" as any]: sp?.color || "#D9822B" } as CSSProperties}
                        onClick={() => handleLaunchTool(t.id)}
                        onContextMenu={(e) =>
                          ctx.open(e, [
                            { label: `打开「${t.short}」`, icon: <Icon />, onSelect: () => handleLaunchTool(t.id) },
                            {
                              label: "在新窗口打开",
                              icon: <ExternalLink />,
                              onSelect: () => {
                                if (t.id === "huahua-edit" && isInDesktopShell()) launchHuahuaEditIfDesktop();
                                else openDetachedTool(t.id, t.name);
                              },
                            },
                            { separator: true },
                            {
                              label: "从我的常用移除",
                              icon: <Star />,
                              onSelect: () => togglePinnedSync(t.id, { notify: true, toolName: t.short }),
                            },
                          ])
                        }
                      >
                        <span className={s.favPillIcon}>
                          <Icon size={14} />
                        </span>
                        <span className={s.favPillName}>{t.short}</span>
                      </button>
                    );
                  })}
                  <button
                    type="button"
                    className={clsx(s.favPill, s.favPillAdd)}
                    onClick={() => setPickerOpen(true)}
                    aria-label="添加更多常用工具"
                  >
                    <Plus size={14} />
                    <span>添加</span>
                  </button>
                </div>
              )}
            </section>

            {/* 最近今日排期任务 */}
            <section className={s.deskPanel} aria-label="最近今日排期任务">
              <div className={s.panelHead}>
                <div className={s.panelTitleWrap}>
                  <ListChecks size={15} className={s.emeraldAccent} />
                  <h2 className={s.panelTitle}>今日排期任务</h2>
                  <Badge tone={pendingCount > 0 ? "accent" : "success"}>
                    {tasks.length === 0 ? "待排期" : pendingCount > 0 ? `待办 ${pendingCount}` : "全部完成"}
                  </Badge>
                </div>
                <button
                  type="button"
                  className={s.panelLinkBtn}
                  onClick={() => navigate("daily-work")}
                >
                  <span>进入排期台</span>
                  <ArrowRight size={13} />
                </button>
              </div>

              {loading && tasks.length === 0 ? (
                <div className={s.skeletonList}>
                  <Skeleton height={40} radius={9} />
                  <Skeleton height={40} radius={9} />
                  <Skeleton height={40} radius={9} />
                </div>
              ) : tasks.length === 0 ? (
                <div className={s.emptyBlock}>
                  <span>今日暂无排期记录，可前往「今日任务」规划上下午交付清单</span>
                  <Button size="sm" variant="secondary" onClick={() => navigate("daily-work")}>
                    新建今日排期
                  </Button>
                </div>
              ) : (
                <ul className={s.taskList}>
                  {tasks.slice(0, 5).map((t) => {
                    const done = Boolean(t.checkedAt || t.afternoonVerifiedAt);
                    const busy = checkingTaskId === t.id;
                    return (
                      <li key={t.id} className={clsx(s.taskRow, done && s.taskRowDone)}>
                        <button
                          type="button"
                          className={s.taskCheck}
                          disabled={done || busy}
                          aria-label={done ? "已完成" : `完成 ${t.title}`}
                          onClick={() => void handleCheckTask(t)}
                        >
                          {done ? <CheckCircle2 size={16} className={s.doneIcon} /> : <Circle size={16} />}
                        </button>
                        <button
                          type="button"
                          className={s.taskContentBtn}
                          onClick={() => navigate("daily-work")}
                        >
                          <span className={s.taskTitle}>{t.title}</span>
                          {(t.scheduleTime || t.dramaName || t.statusLabel) && (
                            <span className={s.taskMeta}>
                              {[t.scheduleTime, t.dramaName, t.statusLabel].filter(Boolean).join(" · ")}
                            </span>
                          )}
                        </button>
                      </li>
                    );
                  })}
                </ul>
              )}
            </section>
          </div>

          {/* 右栏 */}
          <div className={s.deskCol}>
            {/* 最近备忘笔记 */}
            <section className={s.deskPanel} aria-label="最近备忘笔记">
              <div className={s.panelHead}>
                <div className={s.panelTitleWrap}>
                  <NotebookPen size={15} className={s.amberAccent} />
                  <h2 className={s.panelTitle}>最近备忘笔记</h2>
                </div>
                <button
                  type="button"
                  className={s.panelLinkBtn}
                  onClick={() => navigate("personal-memo")}
                >
                  <span>打开备忘录</span>
                  <ArrowRight size={13} />
                </button>
              </div>

              {loading && memos.length === 0 ? (
                <div className={s.skeletonList}>
                  <Skeleton height={54} radius={9} />
                  <Skeleton height={54} radius={9} />
                </div>
              ) : memos.length === 0 ? (
                <div className={s.emptyBlock}>
                  <span>随时记录分镜灵感、剪辑注意事项、配音参考或审片修改备忘</span>
                  <Button size="sm" variant="secondary" onClick={() => navigate("personal-memo")}>
                    撰写第一条备忘
                  </Button>
                </div>
              ) : (
                <ul className={s.memoList}>
                  {memos.map((m) => (
                    <li key={m.id}>
                      <button
                        type="button"
                        className={s.memoRow}
                        onClick={() => navigate("personal-memo")}
                      >
                        <div className={s.memoHead}>
                          <span className={s.memoTitle}>
                            {m.pinned && <Pin size={11} className={s.memoPin} />}
                            <span>{m.title || "未命名笔记"}</span>
                          </span>
                          {m.updatedAt && <span className={s.memoDate}>{fmtRelative(m.updatedAt)}</span>}
                        </div>
                        <p className={s.memoSnippet}>
                          {stripPreview(m.content) || "点击进入备忘录查看完整富文本与附件内容"}
                        </p>
                      </button>
                    </li>
                  ))}
                </ul>
              )}
            </section>

            {/* 音乐音效库 / 洛雪音乐 / 花花影视 / 831 快捷工作坞 */}
            <section className={s.deskPanel} aria-label="素材音效与影音工具坞">
              <div className={s.panelHead}>
                <div className={s.panelTitleWrap}>
                  <Headphones size={15} className={s.coralAccent} />
                  <h2 className={s.panelTitle}>音效曲库与配套工具坞</h2>
                </div>
              </div>

              <div className={s.dockGrid}>
                <button
                  type="button"
                  id="hh-dock-audio-library"
                  className={s.dockItem}
                  onClick={() => navigate("audio-library")}
                >
                  <span className={s.dockIcon} style={{ color: "#D9822B", background: "#FDECD4" }}>
                    <Headphones size={17} />
                  </span>
                  <span className={s.dockCopy}>
                    <strong className={s.dockName}>全网音乐音效库</strong>
                    <span className={s.dockSub}>云端音效检索、波形试听与导入</span>
                  </span>
                </button>

                <button
                  type="button"
                  id="hh-dock-lx-music"
                  className={s.dockItem}
                  onClick={() => void handleDirectLxMusic()}
                >
                  <span className={s.dockIcon} style={{ color: "#149B6E", background: "#E2F5ED" }}>
                    <Music size={17} />
                  </span>
                  <span className={s.dockCopy}>
                    <strong className={s.dockName}>洛雪音乐</strong>
                    <span className={s.dockSub}>热榜配乐直连与多音源畅听</span>
                  </span>
                </button>

                <button
                  type="button"
                  id="hh-dock-huahua-film"
                  className={s.dockItem}
                  onClick={() => void handleDirectHuahuaFilm()}
                >
                  <span className={s.dockIcon} style={{ color: "#E05263", background: "#FCE8EB" }}>
                    <Film size={17} />
                  </span>
                  <span className={s.dockCopy}>
                    <strong className={s.dockName}>花花影视</strong>
                    <span className={s.dockSub}>倍速拉片审看与独立影院播放</span>
                  </span>
                </button>

                <button
                  type="button"
                  id="hh-dock-831-toolbox"
                  className={s.dockItem}
                  onClick={() => navigate("831-episode-download")}
                >
                  <span className={s.dockIcon} style={{ color: "#2F7CC0", background: "#E6F0FA" }}>
                    <BookOpen size={17} />
                  </span>
                  <span className={s.dockCopy}>
                    <strong className={s.dockName}>831 工具箱</strong>
                    <span className={s.dockSub}>网页内嵌工作台与右侧辅助工具</span>
                  </span>
                </button>
              </div>
            </section>
          </div>
        </div>
      </div>

      <PinnedPickerDialog open={pickerOpen} onClose={() => setPickerOpen(false)} />
      {ctx.node}
    </div>
  );
}
