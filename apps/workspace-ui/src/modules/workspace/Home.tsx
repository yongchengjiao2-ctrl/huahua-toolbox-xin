import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import {
  ArrowRight,
  Bookmark,
  CalendarDays,
  CheckCircle2,
  Circle,
  ClipboardList,
  Clock,
  Flame,
  ListChecks,
  NotebookPen,
  Pin,
  Play,
  Plus,
  Radar,
  RefreshCw,
  Search,
  Sparkles,
  TrendingUp,
  Trophy,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import { useConn } from "@/core/conn";
import { clsx, fmtRelative } from "@/core/format";
import { navigate } from "@/core/router";
import type { ToolPageProps } from "@/registry/tools";
import { Badge, Button, Dialog, HuahuaCat, Input, Skeleton, toast } from "@/ui";
import { SalaryCard } from "./home/SalaryCard";
import { useHomeStudio } from "./home/useHomeStudio";
import { fmtMetricNum } from "./shared";
import s from "./Home.module.css";

const WEEKDAYS = ["星期日", "星期一", "星期二", "星期三", "星期四", "星期五", "星期六"];

type HotTabKey = "all" | "human" | "comic" | "ai";

const HOT_TABS: Array<{ key: HotTabKey; label: string }> = [
  { key: "all", label: "热播短剧" },
  { key: "human", label: "真人剧" },
  { key: "comic", label: "漫剧" },
  { key: "ai", label: "AI剧" },
];

interface HomeDramaCard {
  key: string;
  dramaId?: string;
  registryId?: string;
  title: string;
  season: number;
  group?: string;
  stage?: string;
  stageLabel?: string;
  deliveredEpisodes?: number;
  totalEpisodes?: number;
  shareLink?: string;
  coverUrl?: string;
  seriesId?: string;
  rankLabel?: string;
  sourcePlatform?: string;
  heat?: number | null;
  playCount?: number | null;
  favorites?: number | null;
  likes?: number | null;
  reservations?: number | null;
  latestDate?: string;
  lastFetchedAt?: string;
  lastFetchError?: string;
  hasMetrics: boolean;
}

interface HomeTaskItem {
  id: string;
  date: string;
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
  myDramas?: HomeDramaCard[];
  myDramasCount?: number;
  todayTasks?: HomeTaskItem[];
  todayTasksTotal?: number;
  todayTasksPending?: number;
  recentMemos?: HomeMemoItem[];
  renewalAlerts?: Array<{ dramaId: string; title: string; season: number; message: string; severity: string }>;
}

interface HongguoHotDrama {
  seriesId: string;
  title: string;
  tabType: string;
  tabName?: string;
  rank: number;
  episodeCount: number;
  coverUrl?: string;
  categories?: string[];
  heat?: number | null;
  heatText?: string;
  favorites?: number | null;
  likes?: number | null;
  rating?: number;
  rankLabel?: string;
  detailUrl?: string;
}

interface HongguoHotPayload {
  ok?: boolean;
  error?: string;
  fetchedAt?: string;
  sections?: Record<string, HongguoHotDrama[]>;
  allItems?: HongguoHotDrama[];
}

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

function stageTone(stage?: string): "success" | "accent" | "info" | "neutral" {
  if (stage === "completed") return "success";
  if (stage === "review") return "accent";
  if (stage === "roughcut") return "info";
  return "neutral";
}

function stripPreview(raw: string): string {
  return String(raw || "")
    .replace(/[#>*_`~\[\]()]/g, " ")
    .replace(/\s+/g, " ")
    .trim();
}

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

  const [dash, setDash] = useState<HomeDashboardPayload | null>(null);
  const [dashLoading, setDashLoading] = useState(true);
  const [hotData, setHotData] = useState<HongguoHotPayload | null>(null);
  const [hotLoading, setHotLoading] = useState(true);
  const [hotTab, setHotTab] = useState<HotTabKey>("all");

  // 登记并实采（无链接也可用）
  const [quickTitle, setQuickTitle] = useState("");
  const [quickSeason, setQuickSeason] = useState("1");
  const [quickCollecting, setQuickCollecting] = useState(false);
  const [collectingAll, setCollectingAll] = useState(false);
  const [collectingKey, setCollectingKey] = useState("");
  const [checkingTaskId, setCheckingTaskId] = useState("");
  const [salaryOpen, setSalaryOpen] = useState(false);

  const quickInputRef = useRef<HTMLInputElement>(null);

  const loadDashboard = useCallback(async (silent = false) => {
    if (!silent) setDashLoading(true);
    try {
      const res = await api<HomeDashboardPayload>("/api/v1/studio/home-dashboard");
      setDash(res || {});
    } catch (e) {
      if (!silent) toast.error(errMsg(e), { title: "加载首页数据失败" });
    } finally {
      setDashLoading(false);
    }
  }, []);

  const loadHongguoHot = useCallback(async (force = false) => {
    setHotLoading(true);
    try {
      const res = await api<HongguoHotPayload>(
        force ? "/api/v1/studio/hongguo-hot?refresh=1" : "/api/v1/studio/hongguo-hot"
      );
      setHotData(res || {});
      if (force && res?.ok) {
        toast.success("今日红果热榜已同步最新数据");
      }
    } catch (e) {
      if (force) toast.error(errMsg(e), { title: "刷新红果热榜失败" });
    } finally {
      setHotLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadDashboard(false);
    void loadHongguoHot(false);
  }, [loadDashboard, loadHongguoHot]);

  const myDramas = dash?.myDramas || [];
  const todayTasks = dash?.todayTasks || [];
  const pendingTasks = dash?.todayTasksPending ?? todayTasks.filter((t) => !t.checkedAt && !t.afternoonVerifiedAt).length;
  const recentMemos = useMemo(() => {
    const raw = dash?.recentMemos || [];
    return [...raw].sort((a, b) => Number(Boolean(b.pinned)) - Number(Boolean(a.pinned))).slice(0, 5);
  }, [dash?.recentMemos]);

  const hotList = useMemo(() => {
    const sec = hotData?.sections?.[hotTab];
    if (Array.isArray(sec) && sec.length > 0) return sec.slice(0, 8);
    if (hotTab === "all" && Array.isArray(hotData?.allItems)) return hotData.allItems.slice(0, 8);
    return [];
  }, [hotData, hotTab]);

  // 无链接一键登记并全网实采
  const handleQuickCollect = async (e?: FormEvent) => {
    e?.preventDefault();
    const title = quickTitle.trim();
    if (!title) {
      toast.warning("请先输入剧名，无需链接也能全网实采");
      quickInputRef.current?.focus();
      return;
    }
    setQuickCollecting(true);
    try {
      const res = await api<{
        ok?: boolean;
        fetched?: {
          found?: boolean;
          title?: string;
          heat?: number | null;
          heatText?: string;
          playCount?: number | null;
          sourcePlatform?: string;
          notes?: string;
        };
      }>("/api/v1/studio/drama-metrics/v2/search-collect", {
        method: "POST",
        body: {
          title,
          season: Math.max(1, Number(quickSeason || 1)),
          group: "我做过的剧",
          saveSnapshot: true,
        },
      });
      setQuickTitle("");
      setQuickSeason("1");
      await loadDashboard(true);
      const f = res?.fetched;
      if (f?.found) {
        toast.success(
          `《${f.title || title}》实采成功 · ${f.sourcePlatform || "全网"} 热度 ${f.heatText || fmtMetricNum(f.heat)}${
            f.playCount ? ` · 播放 ${fmtMetricNum(f.playCount)}` : ""
          }`
        );
      } else {
        toast.info(f?.notes || `《${title}》已登记到追踪列表，暂未检出公开实时热度`);
      }
    } catch (err) {
      toast.error(errMsg(err), { title: "登记实采失败" });
    } finally {
      setQuickCollecting(false);
    }
  };

  // 单剧立即实采
  const handleCollectOne = async (d: HomeDramaCard) => {
    setCollectingKey(d.key);
    try {
      const res = await api<{
        fetched?: {
          found?: boolean;
          heat?: number | null;
          heatText?: string;
          playCount?: number | null;
          sourcePlatform?: string;
          notes?: string;
        };
      }>("/api/v1/studio/drama-metrics/v2/search-collect", {
        method: "POST",
        body: {
          dramaId: d.dramaId || "",
          registryId: d.registryId || "",
          group: d.group || "我做过的剧",
          title: d.title,
          season: d.season || 1,
          shareUrl: d.shareLink || "",
          saveSnapshot: true,
        },
      });
      await loadDashboard(true);
      const f = res?.fetched;
      if (f?.found) {
        toast.success(
          `《${d.title}》实采完成 · 热度 ${f.heatText || fmtMetricNum(f.heat)}${
            f.playCount ? ` · 播放 ${fmtMetricNum(f.playCount)}` : ""
          }`
        );
      } else {
        toast.info(f?.notes || `《${d.title}》暂无公开实时热度`);
      }
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setCollectingKey("");
    }
  };

  // 一键实采全部剧集
  const handleCollectAll = async () => {
    if (collectingAll) return;
    setCollectingAll(true);
    try {
      const res = await api<{ total?: number; matched?: number; myDramas?: HomeDramaCard[] }>(
        "/api/v1/studio/drama-metrics/v2/collect-all",
        { method: "POST", body: {} }
      );
      if (Array.isArray(res?.myDramas)) {
        setDash((prev) => ({ ...(prev || {}), myDramas: res.myDramas, myDramasCount: res.myDramas!.length }));
      } else {
        await loadDashboard(true);
      }
      toast.success(`全网实采完成：共 ${res?.total ?? myDramas.length} 部，命中实采 ${res?.matched ?? 0} 部`);
    } catch (err) {
      toast.error(errMsg(err), { title: "一键实采失败" });
    } finally {
      setCollectingAll(false);
    }
  };

  // 热榜一键加入我的追踪
  const handleTrackHotDrama = async (item: HongguoHotDrama) => {
    setCollectingKey(`hot:${item.seriesId || item.title}`);
    try {
      await api("/api/v1/studio/drama-metrics/v2/search-collect", {
        method: "POST",
        body: {
          title: item.title,
          season: 1,
          shareUrl: item.detailUrl || "",
          group: "热榜追踪",
          saveSnapshot: true,
        },
      });
      toast.success(`已将《${item.title}》加入追踪并同步实时数据`);
      await loadDashboard(true);
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setCollectingKey("");
    }
  };

  // 今日任务打卡
  const handleCheckTask = async (t: HomeTaskItem) => {
    if (t.checkedAt || t.afternoonVerifiedAt) return;
    setCheckingTaskId(t.id);
    try {
      await api("/api/v1/studio/daily-work/stage", {
        method: "POST",
        body: { taskId: t.id, stage: "check" },
      });
      toast.success(`已完成「${t.title}」`);
      await loadDashboard(true);
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setCheckingTaskId("");
    }
  };

  const nowDate = new Date();
  const { greet, mood } = getTimeGreeting(nowDate);
  const displayName = conn.user?.displayName || conn.user?.username || "创作者";

  return (
    <div className={s.root}>
      <div className={s.inner}>
        {/* 1. 顶部精简问候条 */}
        <header className={s.topBar}>
          <div className={s.greetLeft}>
            <HuahuaCat mood={mood} size={40} className={s.greetCat} />
            <div className={s.greetText}>
              <h1 className={s.greetTitle}>
                {greet}，<span className={s.greetName}>{displayName}</span>
              </h1>
              <div className={s.greetDate}>
                <CalendarDays size={13} />
                <span>{formatTodayHeader(nowDate)}</span>
                {myDramas.length > 0 && (
                  <>
                    <span className={s.dot}>·</span>
                    <span>追踪中 {myDramas.length} 部剧集</span>
                  </>
                )}
              </div>
            </div>
          </div>

          <div className={s.topActions}>
            <Button
              size="sm"
              variant="ghost"
              icon={<Clock size={14} />}
              onClick={() => setSalaryOpen(true)}
            >
              下班提醒
            </Button>
            <Button
              size="sm"
              variant="secondary"
              icon={<Plus size={14} />}
              onClick={() => quickInputRef.current?.focus()}
            >
              登记新剧
            </Button>
            <Button
              size="sm"
              variant="primary"
              icon={<Radar size={14} />}
              loading={collectingAll}
              disabled={myDramas.length === 0}
              onClick={() => void handleCollectAll()}
            >
              一键实采全部剧集
            </Button>
          </div>
        </header>

        {/* 2. 主焦点一（全宽 Hero）：我做过的剧 · 全网实时数据追踪 */}
        <section className={s.heroSection} aria-label="我做过的剧实时数据追踪">
          <div className={s.secHead}>
            <div className={s.secTitleWrap}>
              <span className={s.secIcon}>
                <TrendingUp size={16} />
              </span>
              <div>
                <h2 className={s.secTitle}>我做过的剧 · 全网实时数据追踪</h2>
                <p className={s.secSub}>自动聚合台账与数据日报剧目，无需链接也能实时采集红果热度、全网播放量、收藏与排名</p>
              </div>
            </div>
            <div className={s.secActions}>
              <Button size="sm" variant="ghost" icon={<ClipboardList size={13} />} onClick={() => navigate("drama-registry")}>
                剧集台账
              </Button>
              <Button size="sm" variant="ghost" icon={<TrendingUp size={13} />} onClick={() => navigate("drama-metrics")}>
                数据日报
              </Button>
              <Button
                size="sm"
                variant="ghost"
                icon={<RefreshCw size={13} />}
                onClick={() => void loadDashboard(false)}
              >
                刷新
              </Button>
            </div>
          </div>

          {/* 无需链接快捷登记并实采条 */}
          <form className={s.quickBar} onSubmit={handleQuickCollect}>
            <div className={s.quickInputWrap}>
              <Input
                ref={quickInputRef}
                size="sm"
                value={quickTitle}
                onChange={(e) => setQuickTitle(e.target.value)}
                placeholder="输入剧名，无需链接也能登记并实采（如：家里家外、好一个乖乖女）…"
                icon={<Search size={14} />}
              />
            </div>
            <div className={s.quickSeasonWrap}>
              <span className={s.quickSeasonLabel}>第</span>
              <input
                type="number"
                min={1}
                max={20}
                value={quickSeason}
                onChange={(e) => setQuickSeason(e.target.value)}
                className={s.quickSeasonInput}
                aria-label="季数"
              />
              <span className={s.quickSeasonLabel}>季</span>
            </div>
            <Button
              type="submit"
              size="sm"
              variant="primary"
              icon={<Sparkles size={13} />}
              loading={quickCollecting}
            >
              登记并实采
            </Button>
          </form>

          {dashLoading && !dash ? (
            <div className={s.dramaGrid}>
              <Skeleton height={164} radius={12} />
              <Skeleton height={164} radius={12} />
              <Skeleton height={164} radius={12} />
            </div>
          ) : myDramas.length === 0 ? (
            <div className={s.emptyHero}>
              <div className={s.emptyHeroText}>
                <strong>还没有登记追踪的剧集</strong>
                <span>在上方输入框直接键入你制作过的剧名（无需红果链接），即可一键登记并实时采集全网数据</span>
              </div>
              <Button size="sm" variant="secondary" icon={<ClipboardList size={14} />} onClick={() => navigate("drama-registry")}>
                去剧集台账批量立项
              </Button>
            </div>
          ) : (
            <div className={s.dramaGrid}>
              {myDramas.map((d) => {
                const isBusy = collectingKey === d.key || collectingAll;
                return (
                  <article key={d.key} className={s.dramaCard}>
                    <div className={s.dramaTop}>
                      {d.coverUrl ? (
                        <img
                          src={d.coverUrl}
                          alt={d.title}
                          className={s.dramaCover}
                          loading="lazy"
                          referrerPolicy="no-referrer"
                        />
                      ) : (
                        <div className={s.dramaCoverFallback} aria-hidden="true">
                          {d.title.slice(0, 1) || "剧"}
                        </div>
                      )}
                      <div className={s.dramaHeadMeta}>
                        <div className={s.dramaTitleRow}>
                          <button
                            type="button"
                            className={s.dramaTitleBtn}
                            title={`查看《${d.title}》数据趋势`}
                            onClick={() => navigate("drama-metrics")}
                          >
                            《{d.title}》
                          </button>
                          <span className={s.seasonTag}>第{d.season || 1}季</span>
                        </div>
                        <div className={s.dramaBadges}>
                          {d.stageLabel && <Badge tone={stageTone(d.stage)}>{d.stageLabel}</Badge>}
                          {d.totalEpisodes ? (
                            <span className={s.epBadge}>
                              {d.deliveredEpisodes || 0}/{d.totalEpisodes} 集
                            </span>
                          ) : null}
                          {d.rankLabel && (
                            <Badge tone="accent" icon={<Trophy size={10} />}>
                              {d.rankLabel}
                            </Badge>
                          )}
                        </div>
                      </div>
                    </div>

                    <div className={s.metricsRow}>
                      <div className={s.metricCell}>
                        <span className={s.metricLabel}>
                          <Flame size={11} /> 红果热度
                        </span>
                        <span className={clsx(s.metricValue, d.heat ? s.metricAccent : s.metricMuted)}>
                          {fmtMetricNum(d.heat)}
                        </span>
                      </div>
                      <div className={s.metricCell}>
                        <span className={s.metricLabel}>
                          <Play size={11} /> 全网播放
                        </span>
                        <span className={clsx(s.metricValue, !d.playCount && s.metricMuted)}>
                          {fmtMetricNum(d.playCount)}
                        </span>
                      </div>
                      <div className={s.metricCell}>
                        <span className={s.metricLabel}>
                          <Bookmark size={11} /> 收藏
                        </span>
                        <span className={clsx(s.metricValue, !d.favorites && s.metricMuted)}>
                          {fmtMetricNum(d.favorites)}
                        </span>
                      </div>
                    </div>

                    <div className={s.dramaFoot}>
                      <span className={s.dramaSource} title={d.lastFetchError || undefined}>
                        {d.sourcePlatform ? `${d.sourcePlatform}` : "待采集"}
                        {d.lastFetchedAt ? ` · ${fmtRelative(d.lastFetchedAt)}` : ""}
                      </span>
                      <Button
                        size="sm"
                        variant="soft"
                        icon={<Radar size={12} />}
                        loading={isBusy}
                        onClick={() => void handleCollectOne(d)}
                      >
                        立即实采
                      </Button>
                    </div>
                  </article>
                );
              })}
            </div>
          )}
        </section>

        {/* 3. 主焦点二：不对称双栏（左 65% 今日红果热榜精选 / 右 35% 今日任务 + 备忘录提醒） */}
        <div className={s.lowerGrid}>
          {/* 左栏：今日红果热榜精选 */}
          <section className={s.panelCard} aria-label="今日红果热榜精选">
            <div className={s.panelHead}>
              <div className={s.panelTitleGroup}>
                <Flame size={16} className={s.flameIcon} />
                <h2 className={s.panelTitle}>今日红果热榜精选</h2>
                {hotData?.fetchedAt && (
                  <span className={s.panelSub}>{fmtRelative(hotData.fetchedAt)}更新</span>
                )}
              </div>
              <div className={s.panelActions}>
                <button
                  type="button"
                  className={s.iconRefreshBtn}
                  title="重新拉取红果热榜"
                  disabled={hotLoading}
                  onClick={() => void loadHongguoHot(true)}
                >
                  <RefreshCw size={13} className={hotLoading ? s.spin : undefined} />
                </button>
                <button
                  type="button"
                  className={s.linkMore}
                  onClick={() => navigate("overseas-drama-ranking")}
                >
                  查看完整热榜
                  <ArrowRight size={13} />
                </button>
              </div>
            </div>

            <div className={s.pillTabs} role="tablist" aria-label="红果热榜频道">
              {HOT_TABS.map((t) => (
                <button
                  key={t.key}
                  type="button"
                  role="tab"
                  aria-selected={hotTab === t.key}
                  className={clsx(s.pillTab, hotTab === t.key && s.pillTabActive)}
                  onClick={() => setHotTab(t.key)}
                >
                  {t.label}
                </button>
              ))}
            </div>

            {hotLoading && !hotData ? (
              <div className={s.hotSkeleton}>
                <Skeleton height={46} radius={8} />
                <Skeleton height={46} radius={8} />
                <Skeleton height={46} radius={8} />
                <Skeleton height={46} radius={8} />
              </div>
            ) : hotList.length === 0 ? (
              <div className={s.emptyCompact}>
                <span>{hotData?.error || "当前频道暂无红果热榜数据，请稍后刷新或进入剧查查热榜查看"}</span>
                <Button size="sm" variant="secondary" onClick={() => navigate("overseas-drama-ranking")}>
                  打开剧查查热榜
                </Button>
              </div>
            ) : (
              <ol className={s.hotList}>
                {hotList.map((item, idx) => {
                  const rankNum = item.rank || idx + 1;
                  const tracking = collectingKey === `hot:${item.seriesId || item.title}`;
                  return (
                    <li key={`${hotTab}-${item.seriesId || item.title}-${idx}`} className={s.hotRow}>
                      <span
                        className={clsx(
                          s.rankBadge,
                          rankNum === 1 && s.rank1,
                          rankNum === 2 && s.rank2,
                          rankNum === 3 && s.rank3
                        )}
                      >
                        {rankNum}
                      </span>
                      {item.coverUrl ? (
                        <img
                          src={item.coverUrl}
                          alt={item.title}
                          className={s.hotCover}
                          loading="lazy"
                          referrerPolicy="no-referrer"
                        />
                      ) : (
                        <div className={s.hotCoverFallback}>{item.title.slice(0, 1)}</div>
                      )}
                      <div className={s.hotMain}>
                        <div className={s.hotTitle}>{item.title}</div>
                        <div className={s.hotMeta}>
                          {item.episodeCount > 0 && <span>共 {item.episodeCount} 集</span>}
                          {item.categories && item.categories.length > 0 && (
                            <span>{item.categories.slice(0, 2).join(" · ")}</span>
                          )}
                          {item.rankLabel && <span className={s.hotRankLabel}>{item.rankLabel}</span>}
                        </div>
                      </div>
                      <div className={s.hotRight}>
                        <span className={s.hotHeat}>
                          {item.heatText || (item.heat ? `${fmtMetricNum(item.heat)}热度` : "热播")}
                        </span>
                        <Button
                          size="sm"
                          variant="ghost"
                          loading={tracking}
                          onClick={() => void handleTrackHotDrama(item)}
                        >
                          追踪
                        </Button>
                      </div>
                    </li>
                  );
                })}
              </ol>
            )}
          </section>

          {/* 右栏：今日任务 + 备忘录提醒 */}
          <div className={s.sideStack}>
            {/* 今日任务卡片 */}
            <section className={s.panelCard} aria-label="今日任务">
              <div className={s.panelHead}>
                <div className={s.panelTitleGroup}>
                  <ListChecks size={16} className={s.taskIcon} />
                  <h2 className={s.panelTitle}>今日任务</h2>
                  <Badge tone={pendingTasks > 0 ? "accent" : "success"}>
                    {pendingTasks > 0 ? `待办 ${pendingTasks}` : "全部完成"}
                  </Badge>
                </div>
                <button type="button" className={s.linkMore} onClick={() => navigate("daily-work")}>
                  进入
                  <ArrowRight size={13} />
                </button>
              </div>

              {todayTasks.length === 0 ? (
                <div className={s.emptyCompact}>
                  <span>今日还没有安排任务</span>
                  <Button size="sm" variant="secondary" onClick={() => navigate("daily-work")}>
                    去安排今日任务
                  </Button>
                </div>
              ) : (
                <ul className={s.taskList}>
                  {todayTasks.slice(0, 6).map((t) => {
                    const done = Boolean(t.checkedAt || t.afternoonVerifiedAt);
                    const busy = checkingTaskId === t.id;
                    return (
                      <li key={t.id} className={clsx(s.taskRow, done && s.taskRowDone)}>
                        <button
                          type="button"
                          className={s.taskCheckBtn}
                          disabled={done || busy}
                          aria-label={done ? "已完成" : `打卡完成 ${t.title}`}
                          onClick={() => void handleCheckTask(t)}
                        >
                          {done ? <CheckCircle2 size={16} className={s.taskDoneIcon} /> : <Circle size={16} />}
                        </button>
                        <div className={s.taskBody} onClick={() => navigate("daily-work")}>
                          <div className={s.taskTitle}>{t.title}</div>
                          {(t.scheduleTime || t.dramaName) && (
                            <div className={s.taskSub}>
                              {[t.scheduleTime, t.dramaName].filter(Boolean).join(" · ")}
                            </div>
                          )}
                        </div>
                      </li>
                    );
                  })}
                </ul>
              )}
            </section>

            {/* 备忘录提醒卡片 */}
            <section className={s.panelCard} aria-label="备忘录提醒">
              <div className={s.panelHead}>
                <div className={s.panelTitleGroup}>
                  <NotebookPen size={16} className={s.memoIcon} />
                  <h2 className={s.panelTitle}>备忘录提醒</h2>
                </div>
                <button type="button" className={s.linkMore} onClick={() => navigate("personal-memo")}>
                  全部
                  <ArrowRight size={13} />
                </button>
              </div>

              {recentMemos.length === 0 ? (
                <div className={s.emptyCompact}>
                  <span>暂无置顶或近期备忘</span>
                  <Button size="sm" variant="secondary" onClick={() => navigate("personal-memo")}>
                    新建备忘录
                  </Button>
                </div>
              ) : (
                <ul className={s.memoList}>
                  {recentMemos.map((m) => (
                    <li key={m.id}>
                      <button
                        type="button"
                        className={s.memoItem}
                        onClick={() => navigate("personal-memo")}
                      >
                        <div className={s.memoTop}>
                          <span className={s.memoTitle}>
                            {m.pinned && <Pin size={11} className={s.memoPin} />}
                            {m.title || "未命名备忘"}
                          </span>
                          <span className={s.memoTime}>{fmtRelative(m.updatedAt)}</span>
                        </div>
                        <div className={s.memoPreview}>
                          {stripPreview(m.content) || "点击查看或编辑内容"}
                        </div>
                      </button>
                    </li>
                  ))}
                </ul>
              )}
            </section>
          </div>
        </div>
      </div>

      <Dialog
        open={salaryOpen}
        onClose={() => setSalaryOpen(false)}
        title="下班提醒与秒薪计时"
        description="支持下班前暖焦 TopMost 离屏提醒小窗与按需定时配置"
        icon={<Clock />}
        size="lg"
      >
        {salaryOpen && <SalaryDialogBody />}
      </Dialog>
    </div>
  );
}
