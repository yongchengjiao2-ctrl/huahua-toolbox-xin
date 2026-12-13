import { useEffect, useMemo, useRef, useState, type CSSProperties, type FormEvent } from "react";
import {
  ArrowUp,
  CheckCircle2,
  Circle,
  Clapperboard,
  Globe,
  LayoutGrid,
  Plus,
  RefreshCw,
  Scissors,
  Waypoints,
  type LucideIcon,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import { useConn } from "@/core/conn";
import { clsx, fmtRelative } from "@/core/format";
import { usePrefs } from "@/core/prefs";
import { navigate } from "@/core/router";
import { openHuahuaCut } from "@/core/desktop";
import { SPACES, type ResolvedTool, type ToolPageProps } from "@/registry/tools";
import { showDesk } from "@/shell/deskStore";
import { PinnedPickerDialog } from "@/shell/PinnedPicker";
import { useVisibleTools } from "@/shell/useTools";
import { CatPeek, PawPrint, toast } from "@/ui";
import s from "./HomeWorkbench.module.css";

interface TaskItem {
  id: string;
  title: string;
  dramaName?: string;
  scheduleTime?: string;
  checkedAt?: string | null;
  afternoonVerifiedAt?: string | null;
  statusLabel?: string;
}
interface MemoItem {
  id: string;
  title: string;
  content: string;
  pinned?: boolean;
  updatedAt: string;
}

interface FeatureDef {
  title: string;
  desc: string;
  icon: LucideIcon;
  c1: string;
  c2: string;
  tag?: string;
  comingSoon?: boolean;
  onOpen: () => void;
}

const FEATURES: FeatureDef[] = [
  { title: "花花画布", desc: "深度打磨升级中 · 敬请期待", icon: Waypoints, c1: "#94a3b8", c2: "#cbd5e1", tag: "敬请期待", comingSoon: true, onOpen: () => navigate("yingce-collab-canvas") },
  { title: "花花剪辑", desc: "独立剪辑软件 · 开放 MCP", icon: Scissors, c1: "#ff5fa2", c2: "#a35bff", tag: "全新", onOpen: () => { if (!openHuahuaCut()) navigate("huahua-edit"); } },
  { title: "智能分集", desc: "严格步骤，分集混剪", icon: Clapperboard, c1: "#f6913a", c2: "#ffc98f", tag: "首月免费", onOpen: () => navigate("series-workflow") },
  { title: "剧查查热榜", desc: "TikTok 热榜与数据分析", icon: Globe, c1: "#ff7f8e", c2: "#ffb8b0", tag: "热门", onOpen: () => navigate("overseas-drama-ranking") },
  { title: "更多功能", desc: "探索全部首月免费工具", icon: LayoutGrid, c1: "#e0a24a", c2: "#f5d39a", onOpen: () => showDesk("all") },
];

const QUICK_PROMPTS: Array<{ label: string; toolId: string }> = [
  { label: "下载今日 TikTok 热门短剧无水印选片", toolId: "tiktok-drama-downloader" },
  { label: "查看 TikTok 出海短剧投流数据分析", toolId: "overseas-drama-ranking" },
  { label: "探索内置 1,019 部爆款拉片、333 动画提示词与实战 Skills", toolId: "skill-hub" },
];

const WEEKDAYS = ["星期日", "星期一", "星期二", "星期三", "星期四", "星期五", "星期六"];
function isoDate(d: Date) {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}
function greeting(d: Date) {
  const h = d.getHours();
  if (h < 6) return "夜深了";
  if (h < 11) return "早上好";
  if (h < 14) return "中午好";
  if (h < 18) return "下午好";
  return "晚上好";
}
function plain(raw: string) {
  return String(raw || "")
    .replace(/!\[[^\]]*\]\([^)]*\)/g, " [图片] ")
    .replace(/<[^>]+>/g, " ")
    .replace(/[#>*_`~\[\]()]/g, " ")
    .replace(/\s+/g, " ")
    .trim();
}

type TabId = "tasks" | "memos" | "pinned";

/** v7.2 玻璃工作台首页：渐变大标题 + 智能搜索框（探头小猫）+ 五张渐变功能卡 + 任务 / 备忘 / 常用 */
export default function HomeWorkbench(_props: ToolPageProps) {
  const conn = useConn();
  const tools = useVisibleTools();
  const pinned = usePrefs((st) => st.pinned);
  const [q, setQ] = useState("");
  const [focus, setFocus] = useState(false);
  const [tab, setTab] = useState<TabId>("tasks");
  const [tasks, setTasks] = useState<TaskItem[]>([]);
  const [memos, setMemos] = useState<MemoItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [pickerOpen, setPickerOpen] = useState(false);
  const inputRef = useRef<HTMLInputElement>(null);

  const spaceById = useMemo(() => new Map(SPACES.map((sp) => [sp.id, sp])), []);
  const byId = useMemo(() => new Map(tools.map((t) => [t.id, t])), [tools]);
  const pinnedTools = useMemo(
    () => pinned.map((id) => byId.get(id)).filter((t): t is ResolvedTool => Boolean(t)),
    [pinned, byId]
  );

  const matches = useMemo(() => {
    const k = q.trim().toLowerCase();
    if (!k) return [];
    return tools
      .filter((t) => t.id !== "home" && `${t.name} ${t.short} ${t.description || ""}`.toLowerCase().includes(k))
      .slice(0, 6);
  }, [q, tools]);

  const load = async (silent = false) => {
    if (!silent) setLoading(true);
    try {
      const [daily, memo] = await Promise.all([
        api<{ tasks?: TaskItem[] }>(`/api/v1/studio/daily-work?date=${isoDate(new Date())}`, {
          skipAuthPrompt: true,
          skipLicensePrompt: true,
        }).catch(() => null),
        api<{ memos?: MemoItem[] }>("/api/v1/studio/memos", { skipAuthPrompt: true, skipLicensePrompt: true }).catch(
          () => null
        ),
      ]);
      setTasks(Array.isArray(daily?.tasks) ? daily!.tasks! : []);
      const list = Array.isArray(memo?.memos) ? [...memo!.memos!] : [];
      list.sort(
        (a, b) =>
          Number(Boolean(b.pinned)) - Number(Boolean(a.pinned)) || String(b.updatedAt).localeCompare(String(a.updatedAt))
      );
      setMemos(list.slice(0, 6));
    } finally {
      setLoading(false);
    }
  };
  useEffect(() => {
    void load();
  }, []);

  const checkTask = async (t: TaskItem) => {
    if (t.checkedAt || t.afternoonVerifiedAt) return;
    try {
      await api("/api/v1/studio/daily-work/stage", { method: "POST", body: { taskId: t.id, stage: "check" } });
      toast.success(`已完成「${t.title}」`);
      void load(true);
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (matches[0]) navigate(matches[0].id);
    else if (q.trim()) toast.info("没有找到匹配的工具，换个关键词试试");
  };

  const now = new Date();
  const name = conn.user?.displayName || conn.user?.username || "创作者";
  const pending = tasks.filter((t) => !t.checkedAt && !t.afternoonVerifiedAt).length;

  return (
    <div className={s.root}>
      <div className={s.inner}>
        {/* 1. 渐变大标题 */}
        <section className={s.hero}>
          <p className={s.hello}>
            {greeting(now)}，{name} · {now.getMonth() + 1}月{now.getDate()}日 {WEEKDAYS[now.getDay()]}
            {pending > 0 && <span className={s.helloTag}>今日待办 {pending}</span>}
          </p>
          <h1 className={s.title}>
            <span className={s.titleGrad}>短剧创作无限可能，</span>
            <span>一站成片</span>
          </h1>

          {/* 2. 搜索框 + 探头小猫 */}
          <form className={clsx(s.searchWrap, focus && s.searchWrapFocus)} onSubmit={submit}>
            <CatPeek width={96} className={s.peek} />
            <input
              ref={inputRef}
              className={s.searchInput}
              value={q}
              onChange={(e) => setQ(e.target.value)}
              onFocus={() => setFocus(true)}
              onBlur={() => window.setTimeout(() => setFocus(false), 150)}
              placeholder="说说你想做什么，或输入工具名，比如「去字幕」「热榜」「分集」…"
            />
            <button type="submit" className={s.searchSend} aria-label="打开">
              <ArrowUp size={16} />
            </button>
            {focus && matches.length > 0 && (
              <div className={s.suggest}>
                {matches.map((t) => {
                  const Icon = t.Icon;
                  const sp = spaceById.get(t.space);
                  return (
                    <button
                      key={t.id}
                      type="button"
                      className={s.suggestItem}
                      onMouseDown={(e) => e.preventDefault()}
                      onClick={() => navigate(t.id)}
                    >
                      <span
                        className="hh-glass-icon hh-glass-icon--sm"
                        style={{ ["--c1" as any]: sp?.color, ["--c2" as any]: sp?.color2 } as CSSProperties}
                      >
                        <Icon />
                      </span>
                      <span className={s.suggestName}>{t.name}</span>
                      <span className={s.suggestSpace}>{sp?.name}</span>
                    </button>
                  );
                })}
              </div>
            )}
          </form>
          <div className={s.prompts}>
            {QUICK_PROMPTS.map((p) => (
              <button key={p.label} type="button" className={s.prompt} onClick={() => navigate(p.toolId)}>
                {p.label}
              </button>
            ))}
          </div>
        </section>

        {/* 3. 五张渐变功能卡 */}
        <section className={s.features}>
          {FEATURES.map((f) => {
            const Icon = f.icon;
            return (
              <button
                key={f.title}
                type="button"
                className={s.feature}
                style={
                  {
                    ["--c1" as any]: f.c1,
                    ["--c2" as any]: f.c2,
                    ...(f.comingSoon ? { opacity: 0.56, filter: "grayscale(0.88)" } : {}),
                  } as CSSProperties
                }
                onClick={f.onOpen}
              >
                {f.tag && <span className={s.featureTag}>{f.tag}</span>}
                <span className={s.featureIcon}>
                  <span className={s.featureIconBack} />
                  <span className={s.featureIconFront}>
                    <Icon />
                  </span>
                </span>
                <strong className={s.featureTitle}>{f.title}</strong>
                <span className={s.featureDesc}>{f.desc}</span>
              </button>
            );
          })}
        </section>

        {/* 4. 任务 / 备忘 / 常用 */}
        <section className={s.panel}>
          <div className={s.tabs}>
            {(
              [
                ["tasks", "今日任务"],
                ["memos", "最近备忘"],
                ["pinned", "我的常用"],
              ] as Array<[TabId, string]>
            ).map(([id, label]) => (
              <button key={id} type="button" className={clsx(s.tab, tab === id && s.tabOn)} onClick={() => setTab(id)}>
                {label}
              </button>
            ))}
            <span className={s.tabsSpacer} />
            <button type="button" className={s.tabAction} onClick={() => void load()} title="刷新">
              <RefreshCw size={14} className={loading ? s.spin : undefined} />
            </button>
          </div>

          <div className={s.panelBody}>
            {tab === "tasks" &&
              (tasks.length === 0 ? (
                <Empty text="今天还没有排期任务" action="新建今日排期" onAction={() => navigate("daily-work")} />
              ) : (
                <ul className={s.list}>
                  {tasks.slice(0, 6).map((t) => {
                    const done = Boolean(t.checkedAt || t.afternoonVerifiedAt);
                    return (
                      <li key={t.id} className={clsx(s.row, done && s.rowDone)}>
                        <button type="button" className={s.check} onClick={() => void checkTask(t)} disabled={done}>
                          {done ? <CheckCircle2 size={17} /> : <Circle size={17} />}
                        </button>
                        <button type="button" className={s.rowMain} onClick={() => navigate("daily-work")}>
                          <span className={s.rowTitle}>{t.title}</span>
                          <span className={s.rowMeta}>
                            {[t.scheduleTime, t.dramaName, t.statusLabel].filter(Boolean).join(" · ")}
                          </span>
                        </button>
                      </li>
                    );
                  })}
                </ul>
              ))}

            {tab === "memos" &&
              (memos.length === 0 ? (
                <Empty text="还没有备忘笔记" action="写第一条备忘" onAction={() => navigate("personal-memo")} />
              ) : (
                <div className={s.memoGrid}>
                  {memos.map((m) => (
                    <button key={m.id} type="button" className={s.memo} onClick={() => navigate("personal-memo")}>
                      <strong>{m.title || "无标题备忘"}</strong>
                      <p>{plain(m.content) || "点击查看完整内容"}</p>
                      <span>{fmtRelative(m.updatedAt)}</span>
                    </button>
                  ))}
                </div>
              ))}

            {tab === "pinned" && (
              <div className={s.pinGrid}>
                {pinnedTools.map((t) => {
                  const Icon = t.Icon;
                  const sp = spaceById.get(t.space);
                  return (
                    <button key={t.id} type="button" className={s.pin} onClick={() => navigate(t.id)}>
                      <span
                        className="hh-glass-icon hh-glass-icon--sm"
                        style={{ ["--c1" as any]: sp?.color, ["--c2" as any]: sp?.color2 } as CSSProperties}
                      >
                        <Icon />
                      </span>
                      <span className="hh-ellipsis">{t.short || t.name}</span>
                    </button>
                  );
                })}
                <button type="button" className={clsx(s.pin, s.pinAdd)} onClick={() => setPickerOpen(true)}>
                  <Plus size={16} />
                  <span>编辑常用</span>
                </button>
              </div>
            )}
          </div>
        </section>

        <footer className={s.foot}>
          <PawPrint size={11} />
          <span>花花工具箱 · 短剧与 AI 漫剧创作工作台</span>
          <PawPrint size={11} />
        </footer>
      </div>
      <PinnedPickerDialog open={pickerOpen} onClose={() => setPickerOpen(false)} />
    </div>
  );
}

function Empty({ text, action, onAction }: { text: string; action: string; onAction: () => void }) {
  return (
    <div className={s.empty}>
      <img className={s.emptyCat} src="/brand/huahua-face-cut-128.png" alt="" width={64} height={64} draggable={false} />
      <span>{text}</span>
      <button type="button" className={s.emptyBtn} onClick={onAction}>
        {action}
      </button>
    </div>
  );
}
