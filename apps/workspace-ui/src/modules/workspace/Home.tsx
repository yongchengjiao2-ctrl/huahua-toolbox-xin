import { useCallback, useEffect, useMemo, useRef, useState, type CSSProperties } from "react";
import {
  ArrowRight,
  BookMarked,
  Bug,
  CalendarDays,
  CheckCircle2,
  ChevronRight,
  Cloud,
  Cpu,
  CreditCard,
  FolderOpen,
  Gem,
  History,
  LayoutGrid,
  ListChecks,
  Megaphone,
  MessagesSquare,
  Monitor,
  Palette,
  Plus,
  RefreshCw,
  Scissors,
  Search,
  Sparkles,
  Star,
  UserRoundPen,
  Waypoints,
  X,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import { authMediaUrl, useConn } from "@/core/conn";
import { clsx, fmtPoints } from "@/core/format";
import { useAsync, useInterval } from "@/core/hooks";
import { usePrefs } from "@/core/prefs";
import { navigate } from "@/core/router";
import { useSession } from "@/core/session";
import { useUi } from "@/core/ui-store";
import { useIsActiveWindow } from "@/core/window";
import { SPACES, type ResolvedTool, type SpaceId, type ToolPageProps } from "@/registry/tools";
import { showDesk, showSettings } from "@/shell/deskStore";
import { useTools } from "@/shell/useTools";
import {
  Avatar,
  Badge,
  Button,
  Checkbox,
  EmptyState,
  HuahuaCat,
  HuahuaLogo,
  IconButton,
  LoadingBlock,
  Panel,
  Popover,
  Progress,
  SearchInput,
  toast,
} from "@/ui";
import { ProfileDialog, type SelfProfile } from "./home/ProfileDialog";
import { SalaryCard } from "./home/SalaryCard";
import { useHomeStudio } from "./home/useHomeStudio";
import { todayStr } from "./shared";
import s from "./Home.module.css";

interface DailyTaskPreview {
  id: string;
  title: string;
  dramaName?: string;
  checkedAt?: string | null;
  approved?: boolean;
  statusLabel?: string;
}

interface RuntimeStatusResp {
  runtimeRoot?: string;
  ffmpeg?: { status?: string; version?: string; message?: string };
  tts?: { available?: boolean; status?: string; preferredEngine?: string; message?: string };
}

const WEEKDAYS = ["星期日", "星期一", "星期二", "星期三", "星期四", "星期五", "星期六"];

function getTimeGreeting(d: Date): { greet: string; line: string; mood: "happy" | "sleepy" | "curious" } {
  const h = d.getHours();
  if (h < 6) return { greet: "夜深了", line: "花花蜷在桌角等你收工，记得早点休息哦。", mood: "sleepy" };
  if (h < 9) return { greet: "早安", line: "新的一天开始啦，花花已经帮你把工具都摆整齐了。", mood: "happy" };
  if (h < 12) return { greet: "上午好", line: "状态正佳的黄金时段，选一个工具开始今天的创作吧。", mood: "happy" };
  if (h < 14) return { greet: "中午好", line: "午休时间到，别忘了好好吃饭、伸个懒腰再继续。", mood: "curious" };
  if (h < 18) return { greet: "下午好", line: "每一帧打磨都算数，花花陪你稳稳推进今天的目标。", mood: "happy" };
  if (h < 22) return { greet: "晚上好", line: "辛苦了一天，收尾复盘完就可以安心放松啦。", mood: "happy" };
  return { greet: "夜深了", line: "还在冲刺成片吗？花花亮着小夜灯陪你，别熬太晚。", mood: "sleepy" };
}

function formatTodayHeader(d: Date): string {
  return `${d.getFullYear()} 年 ${d.getMonth() + 1} 月 ${d.getDate()} 日 · ${WEEKDAYS[d.getDay()]}`;
}

function runtimeReady(status?: string): boolean {
  return status === "ready" || status === "linked_existing";
}

export default function Home(_props: ToolPageProps) {
  const active = useIsActiveWindow();
  const conn = useConn();
  const health = useSession((st) => st.health);
  const membership = useSession((st) => st.membership);
  const tools = useTools();
  const pinned = usePrefs((st) => st.pinned);
  const recent = usePrefs((st) => st.recent);
  const togglePinned = usePrefs((st) => st.togglePinned);
  const openSheet = useUi((st) => st.openSheet);

  const studio = useHomeStudio();
  const [profileOpen, setProfileOpen] = useState(false);
  const [addAnchor, setAddAnchor] = useState<HTMLElement | null>(null);
  const [pickerQ, setPickerQ] = useState("");
  const [rescanning, setRescanning] = useState(false);
  const [togglingTaskId, setTogglingTaskId] = useState("");

  // 打字手速感知（驱动花花小猫欢快拍爪节奏）
  const keyHitsRef = useRef<number[]>([]);
  const [typingCpm, setTypingCpm] = useState(0);

  useEffect(() => {
    if (!active) return;
    const onKey = () => {
      const now = Date.now();
      keyHitsRef.current.push(now);
      const cutoff = now - 15000;
      while (keyHitsRef.current.length && keyHitsRef.current[0] < cutoff) keyHitsRef.current.shift();
      setTypingCpm(Math.round(keyHitsRef.current.length * 4));
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, [active]);

  useInterval(() => {
    const cutoff = Date.now() - 15000;
    while (keyHitsRef.current.length && keyHitsRef.current[0] < cutoff) keyHitsRef.current.shift();
    const next = Math.round(keyHitsRef.current.length * 4);
    setTypingCpm((prev) => (prev === next ? prev : next));
  }, 2000);

  // 个人名片资料
  const fallbackProfile: SelfProfile = useMemo(
    () => ({
      displayName: conn.user?.displayName || conn.user?.username || "花花创作者",
      role: conn.user?.role,
      statusText: "在线创作中",
      signature: conn.user?.signature || "认真剪好每一帧短剧，今日成片必爆款",
      avatarUrl: conn.user?.avatarUrl || "",
      friendCode: conn.user?.friendCode || "",
    }),
    [conn.user]
  );

  const profileReq = useAsync(
    async () => {
      const res = await api<{ profile?: SelfProfile }>("/api/v1/chat/profile", {
        skipAuthPrompt: true,
        skipLicensePrompt: true,
      });
      return res?.profile || null;
    },
    [conn.user?.id]
  );
  const profile: SelfProfile = profileReq.data ? { ...fallbackProfile, ...profileReq.data } : fallbackProfile;

  // 今日任务速览
  const today = todayStr();
  const tasksReq = useAsync(
    async () => {
      const res = await api<{ tasks?: DailyTaskPreview[] }>(`/api/v1/studio/daily-work?date=${encodeURIComponent(today)}`, {
        skipAuthPrompt: true,
        skipLicensePrompt: true,
      });
      return res?.tasks || [];
    },
    [today, conn.user?.id]
  );

  // 运行库状态（FFmpeg / TTS）
  const runtimeReq = useAsync(
    async () => {
      const res = await api<{ status?: RuntimeStatusResp } & RuntimeStatusResp>("/api/v1/runtimes/status", {
        skipAuthPrompt: true,
        skipLicensePrompt: true,
      });
      return res?.status || res;
    },
    []
  );

  const handleRescanRuntime = useCallback(async () => {
    setRescanning(true);
    try {
      const res = await api<{ status?: RuntimeStatusResp } & RuntimeStatusResp>("/api/v1/runtimes/rescan", {
        method: "POST",
        body: {},
        skipAuthPrompt: true,
        skipLicensePrompt: true,
      });
      runtimeReq.setData(res?.status || res);
      toast.success("运行库环境已重新扫描");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setRescanning(false);
    }
  }, [runtimeReq]);

  // 工具索引
  const toolMap = useMemo(() => new Map(tools.map((t) => [t.id, t])), [tools]);
  const spaceNameMap = useMemo(() => new Map(SPACES.map((sp) => [sp.id, sp.name])), []);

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

  const visibleSpaces = useMemo(
    () => SPACES.filter((sp) => sp.id !== "more" || (toolsBySpace.get("more")?.length || 0) > 0),
    [toolsBySpace]
  );

  const creativeSpaces = useMemo(
    () => SPACES.filter((sp) => sp.inSidebar && (sp.id !== "more" || (toolsBySpace.get("more")?.length || 0) > 0)),
    [toolsBySpace]
  );

  // 我的常用：优先使用 usePrefs().pinned；若本地从未置顶且服务端有历史收藏，给出柔和合并显示
  const effectivePinnedIds = useMemo(() => {
    if (pinned.length > 0) return pinned;
    return studio.favorites.filter((id) => id !== "home");
  }, [pinned, studio.favorites]);

  const pinnedTools = useMemo(
    () => effectivePinnedIds.map((id) => toolMap.get(id)).filter((t): t is ResolvedTool => Boolean(t && t.id !== "home")),
    [effectivePinnedIds, toolMap]
  );

  const recentTools = useMemo(
    () => recent.map((id) => toolMap.get(id)).filter((t): t is ResolvedTool => Boolean(t && t.id !== "home")).slice(0, 8),
    [recent, toolMap]
  );

  const handleTogglePin = useCallback(
    (toolId: string) => {
      // 如果当前显示来自服务端 favorites 且本地 pinned 还是空的，先把其余项同步进本地再切换目标项
      if (pinned.length === 0 && studio.favorites.length > 0) {
        for (const fid of studio.favorites) {
          if (fid !== toolId && fid !== "home") togglePinned(fid);
        }
        if (!studio.favorites.includes(toolId)) togglePinned(toolId);
      } else {
        togglePinned(toolId);
      }
      // 同步旧版服务端收藏接口（静默）
      api("/api/v1/studio/favorites", {
        method: "POST",
        body: { toolId },
        skipAuthPrompt: true,
        skipLicensePrompt: true,
      })
        .then(() => studio.reload(true))
        .catch(() => undefined);
    },
    [pinned.length, studio, togglePinned]
  );

  const handleQuickCheckTask = async (task: DailyTaskPreview) => {
    setTogglingTaskId(task.id);
    try {
      await api("/api/v1/studio/daily-work/stage", {
        method: "POST",
        body: { taskId: task.id, stage: "check" },
      });
      await tasksReq.reload({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setTogglingTaskId("");
    }
  };

  // 添加工具选择器过滤列表
  const pickerGroups = useMemo(() => {
    const q = pickerQ.trim().toLowerCase();
    const pinSet = new Set(effectivePinnedIds);
    return visibleSpaces
      .map((sp) => {
        const list = (toolsBySpace.get(sp.id) || []).filter((t) => {
          if (pinSet.has(t.id)) return false;
          if (!q) return true;
          return (t.name + t.short + (t.description || "")).toLowerCase().includes(q);
        });
        return { space: sp, list };
      })
      .filter((g) => g.list.length > 0);
  }, [visibleSpaces, toolsBySpace, effectivePinnedIds, pickerQ]);

  const nowDate = new Date();
  const { greet, line, mood } = getTimeGreeting(nowDate);
  const isRemote = conn.mode === "remote" || health?.mode === "server";
  const subPts = membership ? fmtPoints(membership.user?.subAvailableMicros, membership.scale) : "0";
  const topPts = membership ? fmtPoints(membership.user?.topupAvailableMicros, membership.scale) : "0";
  const discountLabel = membership?.plan?.discountBps ? `${(membership.plan.discountBps / 1000).toFixed(1)} 折` : "标准";

  const tasks = tasksReq.data || [];
  const doneTasks = tasks.filter((t) => t.approved || Boolean(t.checkedAt)).length;
  const taskPct = tasks.length ? Math.round((doneTasks / tasks.length) * 100) : 0;

  const ffmpegOk = runtimeReady(runtimeReq.data?.ffmpeg?.status);
  const ttsOk = Boolean(runtimeReq.data?.tts?.available);
  const catBobSec = `${Math.max(0.55, 2.6 - Math.min(2.0, typingCpm / 65)).toFixed(2)}s`;

  return (
    <div className={s.root}>
      <div className={s.inner}>
        {/* 1. 花花迎宾主视觉区（高辨识度焦点 + 快捷直达） */}
        <section className={s.hero}>
          <div className={s.heroBackdrop} aria-hidden="true">
            <img src="/brand/huahua-hero.jpg" alt="" className={s.heroArt} />
            <div className={s.heroScrim} />
          </div>
          <div className={s.heroText}>
            <div className={s.heroDate}>
              <CalendarDays />
              <span>{formatTodayHeader(nowDate)}</span>
              <span className="hh-subtle">·</span>
              <HuahuaLogo size={18} />
              <span>金渐层花花 · 花花工具箱</span>
              {typingCpm > 0 && <Badge tone="accent" dot>{typingCpm} 键/分</Badge>}
            </div>
            <h1 className={s.greeting}>
              {greet}，<span className={s.greetingName}>{profile.displayName}</span>
            </h1>
            <p className={s.heroLine}>{line}</p>

            {/* 重点快捷直达主操作 */}
            <div className={s.heroPrimaryRow}>
              <Button variant="primary" icon={<Scissors />} onClick={() => navigate("huahua-edit")}>
                打开花花剪辑
              </Button>
              <Button variant="secondary" icon={<MessagesSquare />} onClick={() => navigate("team-chat")}>
                好友聊天
              </Button>
              <Button variant="secondary" icon={<Waypoints />} onClick={() => navigate("yingce-collab-canvas")}>
                无限画布协作
              </Button>
              <Button variant="ghost" icon={<Palette />} onClick={() => showSettings("general")}>
                外观与设置
              </Button>
            </div>

            <div className={s.heroChips}>
              <button type="button" className={s.heroChip} onClick={() => setProfileOpen(true)}>
                <UserRoundPen />
                <span>编辑资料</span>
              </button>
              <button type="button" className={s.heroChip} onClick={() => navigate("usage-guide")}>
                <BookMarked />
                <span>新电脑教程</span>
              </button>
              <button type="button" className={s.heroChip} onClick={handleRescanRuntime} title="点击重新检测本地运行库">
                <Cpu />
                <span>运行库</span>
                <strong>{runtimeReq.loading ? "检测中" : ffmpegOk && ttsOk ? "全部就绪" : ffmpegOk ? "FFmpeg 就绪" : "待配置"}</strong>
              </button>
              <button type="button" className={s.heroChip} onClick={() => showDesk("core")}>
                {isRemote ? <Cloud /> : <Monitor />}
                <span>{isRemote ? "云端协同" : "本机微内核"}</span>
                <strong>{tools.length} 项能力</strong>
              </button>
            </div>
          </div>

          <button
            type="button"
            className={s.catClickZone}
            title="点一点金渐层花花打招呼"
            onClick={() => toast.info("喵呜～金渐层花花戴着小耳机认真陪你剪片呢！")}
          >
            <Badge tone="accent" solid>
              金渐层 · 花花
            </Badge>
          </button>
        </section>

        {/* 主体两栏 */}
        <div className={s.layout}>
          <div className={s.mainCol}>
            {/* 2. 秒薪计时卡 + 今日任务速览 */}
            <div className={s.topRow}>
              <SalaryCard
                salary={studio.salary}
                fetchedAt={studio.fetchedAt}
                loading={studio.loading}
                error={studio.error}
                onReload={() => studio.reload()}
                onUpdated={studio.setSalary}
              />

              <Panel
                className={s.tasks}
                title="今日任务速览"
                icon={<ListChecks />}
                subtitle={today}
                actions={
                  <Button size="sm" variant="ghost" iconRight={<ArrowRight />} onClick={() => navigate("daily-work")}>
                    全部
                  </Button>
                }
              >
                {tasksReq.loading ? (
                  <LoadingBlock rows={3} />
                ) : (
                  <>
                    <div className={s.taskSummary}>
                      <span className={s.taskBig}>
                        {doneTasks} / {tasks.length}
                      </span>
                      <span className="hh-small hh-subtle">项已完成或勾选</span>
                      <span className="hh-grow" />
                      <Badge tone={tasks.length > 0 && doneTasks === tasks.length ? "success" : "accent"}>{taskPct}%</Badge>
                    </div>
                    <Progress value={taskPct} tone={tasks.length > 0 && doneTasks === tasks.length ? "success" : undefined} />

                    {tasks.length === 0 ? (
                      <EmptyState
                        compact
                        title="今天还没有排期"
                        description="去「今日工作任务」添几条上下午安排吧"
                        action={
                          <Button size="sm" variant="soft" onClick={() => navigate("daily-work")}>
                            去排期
                          </Button>
                        }
                      />
                    ) : (
                      <div className={s.taskList}>
                        {tasks.slice(0, 5).map((t) => {
                          const done = Boolean(t.approved || t.checkedAt);
                          return (
                            <div key={t.id} className={s.taskRow}>
                              <Checkbox
                                checked={Boolean(t.checkedAt)}
                                disabled={togglingTaskId === t.id}
                                onChange={() => handleQuickCheckTask(t)}
                              />
                              <span
                                className={clsx(s.taskTitle, done && s.taskDone)}
                                style={{ cursor: "pointer" }}
                                onClick={() => navigate("daily-work")}
                                title={t.title}
                              >
                                {t.title}
                              </span>
                              <Badge tone={t.approved ? "success" : t.checkedAt ? "info" : "neutral"}>
                                {t.approved ? "已通过" : t.statusLabel || "进行中"}
                              </Badge>
                            </div>
                          );
                        })}
                        {tasks.length > 5 && (
                          <Button
                            size="sm"
                            variant="ghost"
                            block
                            style={{ marginTop: 6 }}
                            onClick={() => navigate("daily-work")}
                          >
                            还有 {tasks.length - 5} 项任务，打开今日任务查看
                          </Button>
                        )}
                      </div>
                    )}
                  </>
                )}
              </Panel>
            </div>

            {/* 3. 四大创作分类快捷入口（每分类独立标识色） */}
            <section>
              <div className={s.sectionHead}>
                <div className={s.sectionTitle}>
                  <LayoutGrid />
                  <span>四大创作空间</span>
                  <span className={s.sectionHint}>按工作阶段进入对应分类，点击工具卡片弹出自由窗口</span>
                </div>
              </div>
              <div className={s.spaces}>
                {creativeSpaces.map((sp) => {
                  const Icon = sp.icon;
                  const list = toolsBySpace.get(sp.id) || [];
                  const preview = list
                    .slice(0, 3)
                    .map((t) => t.short)
                    .join(" · ");
                  return (
                    <button
                      key={sp.id}
                      type="button"
                      className={s.space}
                      style={{ ["--sp-c1" as any]: sp.color, ["--sp-c2" as any]: sp.color2 } as CSSProperties}
                      onClick={() => showDesk(sp.id)}
                    >
                      <span className={s.spaceIcon}>
                        <Icon />
                      </span>
                      <span className={s.spaceBody}>
                        <span className={s.spaceName}>
                          <span className="hh-ellipsis">{sp.name}</span>
                          <Badge>{list.length}</Badge>
                        </span>
                        <span className={s.spacePreview}>{preview || sp.desc}</span>
                      </span>
                    </button>
                  );
                })}
              </div>
            </section>

            {/* 4. 我的常用工具网格 + 最近使用 */}
            <section>
              <div className={s.sectionHead}>
                <div className={s.sectionTitle}>
                  <Star />
                  <span>我的常用</span>
                  <span className={s.sectionHint}>点击直接打开悬浮窗口</span>
                </div>
                <Button
                  size="sm"
                  variant="secondary"
                  icon={<Plus />}
                  onClick={(e) => {
                    setPickerQ("");
                    setAddAnchor((cur) => (cur ? null : e.currentTarget));
                  }}
                >
                  添加工具
                </Button>
              </div>

              {pinnedTools.length === 0 ? (
                <Panel>
                  <EmptyState
                    compact
                    cat
                    title="还没有置顶常用工具"
                    description="点击右上角「添加工具」，或在分类卡片上点亮星星收藏到这里"
                  />
                </Panel>
              ) : (
                <div className={s.tiles}>
                  {pinnedTools.map((t) => {
                    const Icon = t.Icon;
                    return (
                      <div key={t.id} className={s.tile} role="button" tabIndex={0} onClick={() => navigate(t.id)} onKeyDown={(e) => e.key === "Enter" && navigate(t.id)}>
                        <span className={s.tileIcon}>
                          <Icon />
                        </span>
                        <span className={s.tileName}>{t.short}</span>
                        <span className={s.tileSub}>{spaceNameMap.get(t.space) || t.group}</span>
                        <span className={s.tileAction}>
                          <IconButton
                            size="sm"
                            label="取消置顶"
                            className={s.tileStarOn}
                            onClick={(e) => {
                              e.stopPropagation();
                              handleTogglePin(t.id);
                            }}
                          >
                            <X size={13} />
                          </IconButton>
                        </span>
                      </div>
                    );
                  })}
                </div>
              )}

              <Popover open={Boolean(addAnchor)} anchorEl={addAnchor} onClose={() => setAddAnchor(null)} width={300}>
                <div className={s.picker}>
                  <SearchInput size="sm" value={pickerQ} onChange={setPickerQ} placeholder="搜索要置顶的工具…" autoFocus />
                  <div className={s.pickerList}>
                    {pickerGroups.length === 0 ? (
                      <div className="hh-small hh-subtle" style={{ padding: "16px 8px", textAlign: "center" }}>
                        没有可添加的匹配工具
                      </div>
                    ) : (
                      pickerGroups.map(({ space, list }) => (
                        <div key={space.id}>
                          <div className={s.pickerSection}>{space.name}</div>
                          {list.map((t) => {
                            const Icon = t.Icon;
                            return (
                              <button
                                key={t.id}
                                type="button"
                                className={s.pickerItem}
                                onClick={() => {
                                  handleTogglePin(t.id);
                                  toast.success(`已将「${t.short}」加入我的常用`);
                                }}
                              >
                                <Icon />
                                <span className="hh-ellipsis hh-grow">{t.name}</span>
                                <Plus size={14} />
                              </button>
                            );
                          })}
                        </div>
                      ))
                    )}
                  </div>
                </div>
              </Popover>

              {recentTools.length > 0 && (
                <div style={{ marginTop: 16 }}>
                  <div className={s.sectionHead} style={{ marginBottom: 8 }}>
                    <div className={s.sectionTitle}>
                      <History />
                      <span>最近使用</span>
                    </div>
                  </div>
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
            </section>
          </div>

          {/* 右侧边栏 */}
          <aside className={s.sideCol}>
            {/* 个人名片 */}
            <Panel
              title="我的名片"
              icon={<Sparkles />}
              actions={
                <Button size="sm" variant="ghost" icon={<UserRoundPen />} onClick={() => setProfileOpen(true)}>
                  编辑
                </Button>
              }
            >
              <div className={s.profile}>
                <button type="button" className={s.avatarBtn} onClick={() => setProfileOpen(true)} title="点击编辑头像与资料">
                  <Avatar
                    name={profile.displayName}
                    src={profile.avatarUrl ? authMediaUrl(profile.avatarUrl) : undefined}
                    size={52}
                    square
                  />
                </button>
                <div style={{ minWidth: 0, flex: 1 }}>
                  <div className={s.profileName + " hh-ellipsis"}>{profile.displayName}</div>
                  <div className="hh-row hh-row-wrap hh-gap-1" style={{ marginTop: 4 }}>
                    <Badge tone="accent">
                      {conn.user?.friendCode ? `好友号 ${conn.user.friendCode}` : profile.role === "admin" ? "管理员" : "个人账号"}
                    </Badge>
                    <span className={s.statusLine}>{profile.statusText || "在线"}</span>
                  </div>
                </div>
              </div>
              <div className={s.signature}>{profile.signature || "认真剪好每一帧短剧~"}</div>
              <div className="hh-row hh-gap-2" style={{ marginTop: 12 }}>
                <Button size="sm" block icon={<MessagesSquare />} variant="soft" onClick={() => navigate("team-chat")}>
                  进入即时聊天
                </Button>
                <Button size="sm" icon={<Search />} onClick={() => useUi.getState().setPaletteOpen(true)}>
                  命令
                </Button>
              </div>
            </Panel>

            {/* 会员与积分 */}
            <Panel
              title="会员与积分"
              icon={<Gem />}
              actions={<Badge tone="accent">{discountLabel}</Badge>}
            >
              <div className="hh-between hh-row" style={{ marginBottom: 4 }}>
                <span className="hh-strong">{membership?.plan?.name || "加载中…"}</span>
                <span className="hh-xs hh-subtle">
                  {membership?.plan?.maxConcurrentTasks ? `并发 ${membership.plan.maxConcurrentTasks} 任务` : ""}
                </span>
              </div>
              <div className={s.pointsRow}>
                <div className={s.pointsBox}>
                  <div className="hh-xs hh-subtle">周期积分（优先）</div>
                  <div className={s.pointsValue}>{subPts}</div>
                </div>
                <div className={s.pointsBox}>
                  <div className="hh-xs hh-subtle">永久积分（兜底）</div>
                  <div className={s.pointsValue}>{topPts}</div>
                </div>
              </div>
              <div className="hh-row hh-gap-2">
                <Button size="sm" block onClick={() => navigate("membership-center")}>
                  会员中心
                </Button>
                <Button size="sm" block variant="soft" icon={<CreditCard />} onClick={() => navigate("recharge-center")}>
                  充值兑换
                </Button>
              </div>
            </Panel>

            {/* 运行库与教程入口 */}
            <Panel
              title="运行库与帮助"
              icon={<Cpu />}
              actions={
                <IconButton size="sm" label="重新检测运行库" onClick={handleRescanRuntime} disabled={rescanning}>
                  <RefreshCw style={rescanning ? { animation: "hh-spin 0.8s linear infinite" } : undefined} size={14} />
                </IconButton>
              }
            >
              <div className="hh-col hh-gap-2" style={{ marginBottom: 12 }}>
                <div className="hh-between hh-row">
                  <span className="hh-small hh-muted">FFmpeg 音视频引擎</span>
                  <Badge tone={ffmpegOk ? "success" : "warning"} dot>
                    {runtimeReq.loading ? "检测中" : ffmpegOk ? runtimeReq.data?.ffmpeg?.version || "已就绪" : "未就绪"}
                  </Badge>
                </div>
                <div className="hh-between hh-row">
                  <span className="hh-small hh-muted">TTS 配音运行时</span>
                  <Badge tone={ttsOk ? "success" : "neutral"} dot>
                    {runtimeReq.loading ? "检测中" : ttsOk ? runtimeReq.data?.tts?.preferredEngine?.toUpperCase() || "已就绪" : "未配置"}
                  </Badge>
                </div>
              </div>

              <div className={s.helpList}>
                <button type="button" className={s.helpItem} onClick={() => navigate("usage-guide")}>
                  <BookMarked />
                  <span>新电脑使用教程</span>
                  <ChevronRight size={14} className="hh-subtle" />
                </button>
                <button type="button" className={s.helpItem} onClick={() => openSheet("announcement")}>
                  <Megaphone />
                  <span>系统公告与更新日志</span>
                  <ChevronRight size={14} className="hh-subtle" />
                </button>
                <button type="button" className={s.helpItem} onClick={() => openSheet("check-update")}>
                  <CheckCircle2 />
                  <span>检查版本更新</span>
                  <ChevronRight size={14} className="hh-subtle" />
                </button>
                <button type="button" className={s.helpItem} onClick={() => navigate("bug-feedback")}>
                  <Bug />
                  <span>Bug 反馈与回执</span>
                  <ChevronRight size={14} className="hh-subtle" />
                </button>
              </div>

              {health?.dataDir && (
                <div style={{ marginTop: 10, paddingTop: 10, borderTop: "1px solid var(--border)" }}>
                  <div className="hh-row hh-gap-1 hh-xs hh-subtle" style={{ marginBottom: 2 }}>
                    <FolderOpen size={12} />
                    <span>数据目录</span>
                  </div>
                  <div className={clsx(s.dataDir, "hh-muted hh-selectable")}>{health.dataDir}</div>
                </div>
              )}
            </Panel>
          </aside>
        </div>
      </div>

      <ProfileDialog
        open={profileOpen}
        onClose={() => setProfileOpen(false)}
        profile={profile}
        onSaved={(next) => profileReq.setData(next)}
      />
    </div>
  );
}
