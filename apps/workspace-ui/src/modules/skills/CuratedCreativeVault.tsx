import { useEffect, useMemo, useState } from "react";
import {
  Award,
  BookOpen,
  Check,
  CheckCircle2,
  Copy,
  Eye,
  Film,
  Flame,
  Layers,
  Sparkles,
  Wand2,
  X,
} from "lucide-react";
import { Badge, Button, Card, Input, toast } from "@/ui";

export type VaultTabId = "benchmark" | "dramas" | "animation" | "interactions";

interface BenchmarkRoute {
  name: string;
  branch: string;
  clipsCount: number;
  verdict: string;
  tone: "recommended" | "caution" | "warning";
  strengths: string[];
  pitfalls: string[];
}

// 6.9.6：四套 Skill 一句话说明「这是什么、适合谁」
const ROUTE_PLAIN_DESC: Record<string, string> = {
  李先生: "是什么：每段视频用上一段成片的最后一帧截图作参考继续生成，画面最连贯。适合：追求真人质感、能接受多花时间。",
  漫剧老李: "是什么：一集只拆 9 个长镜头，每个镜头写长提示词并强绑定角色/场景图。适合：漫剧、镜头少、想省生成次数。",
  DramaSkills: "是什么：把剧本拆到 40 个细镜头的工业化流程，前期文档最完整。适合：团队协作、需要标准化交付。",
  yyyskills: "是什么：14 段视频直接带原声生成，流程最短、出片最快。适合：快速试稿、验证剧本。",
};

interface BenchmarkClip {
  id: string;
  branch: string;
  title: string;
  duration: number;
  model: string;
  aspect: string;
  referenceCount: number;
  note: string;
  prompt: string;
}

interface BenchmarkAsset {
  id: string;
  branch: string;
  name: string;
  kind: string;
  model: string;
  aspect: string;
  prompt: string;
}

interface BenchmarkPayload {
  title: string;
  snapshotDate: string;
  summary: string;
  routes: BenchmarkRoute[];
  goldenTakeaways: string[];
  clips: BenchmarkClip[];
  assets: BenchmarkAsset[];
}

interface DramaEntry {
  slug: string;
  title: string;
  intro: string;
  category: string;
  group: string;
  filters: string[];
  minutes: number;
}

interface DeepDiveSection {
  heading: string;
  content: string;
}

interface DramaVaultPayload {
  total: number;
  deepDiveCount: number;
  items: DramaEntry[];
  deepDives: Record<string, DeepDiveSection[]>;
}

interface AnimationPromptItem {
  id: string;
  code: string;
  series: string;
  seriesLabel: string;
  title: string;
  effect: string;
  usage: string;
  prompt: string;
}

interface AnimationVaultPayload {
  total: number;
  series: Record<string, string>;
  items: AnimationPromptItem[];
}

interface UiInteractionItem {
  id: string;
  category: string;
  title: string;
  summary: string;
  usage: string;
  tags: string[];
  prompt: string;
}

interface UiInteractionPayload {
  total: number;
  license: string;
  categories: Array<string | { id?: string; name?: string; label?: string; count?: number }>;
  items: UiInteractionItem[];
}

let cachedBenchmark: BenchmarkPayload | null = null;
let cachedDramas: DramaVaultPayload | null = null;
let cachedAnimation: AnimationVaultPayload | null = null;
let cachedInteractions: UiInteractionPayload | null = null;

async function copyText(text: string, label: string) {
  try {
    await navigator.clipboard.writeText(text);
    toast.success(`已复制：${label}`);
  } catch {
    const ta = document.createElement("textarea");
    ta.value = text;
    ta.style.position = "fixed";
    ta.style.opacity = "0";
    document.body.appendChild(ta);
    ta.select();
    document.execCommand("copy");
    document.body.removeChild(ta);
    toast.success(`已复制：${label}`);
  }
}

export function CuratedCreativeVault({
  mode,
  initialTab = "benchmark",
  onOpenVaultTab,
}: {
  mode: "banner" | "full";
  initialTab?: VaultTabId;
  onOpenVaultTab?: (tab: VaultTabId) => void;
}) {
  const [activeTab, setActiveTab] = useState<VaultTabId>(initialTab);
  const [copiedKey, setCopiedKey] = useState<string>("");

  const [benchmark, setBenchmark] = useState<BenchmarkPayload | null>(cachedBenchmark);
  const [dramas, setDramas] = useState<DramaVaultPayload | null>(cachedDramas);
  const [animation, setAnimation] = useState<AnimationVaultPayload | null>(cachedAnimation);
  const [interactions, setInteractions] = useState<UiInteractionPayload | null>(cachedInteractions);
  const [loading, setLoading] = useState(false);

  // Filters & pagination
  const [benchBranch, setBenchBranch] = useState<string>("all");
  const [benchKind, setBenchKind] = useState<"clips" | "assets">("clips");
  const [benchQuery, setBenchQuery] = useState<string>("");

  const [dramaCat, setDramaCat] = useState<string>("all");
  const [dramaQuery, setDramaQuery] = useState<string>("");
  const [dramaLimit, setDramaLimit] = useState<number>(36);

  const [animSeries, setAnimSeries] = useState<string>("all");
  const [animQuery, setAnimQuery] = useState<string>("");
  const [animLimit, setAnimLimit] = useState<number>(36);

  const [uiCategory, setUiCategory] = useState<string>("all");
  const [uiQuery, setUiQuery] = useState<string>("");
  const [uiLimit, setUiLimit] = useState<number>(36);

  // Detail modal
  const [modalTitle, setModalTitle] = useState<string>("");
  const [modalSubtitle, setModalSubtitle] = useState<string>("");
  const [modalCopyText, setModalCopyText] = useState<string>("");
  const [modalSections, setModalSections] = useState<DeepDiveSection[]>([]);

  useEffect(() => {
    setActiveTab(initialTab);
  }, [initialTab]);

  useEffect(() => {
    if (mode !== "full") return;
    let cancelled = false;
    async function loadTab() {
      try {
        if (activeTab === "benchmark" && !cachedBenchmark) {
          setLoading(true);
          const res = await fetch("/curated-vault/four-skills-benchmark.json");
          const data = (await res.json()) as BenchmarkPayload;
          cachedBenchmark = data;
          if (!cancelled) setBenchmark(data);
        } else if (activeTab === "dramas" && !cachedDramas) {
          setLoading(true);
          const res = await fetch("/curated-vault/drama-breakdowns-1019.json");
          const data = (await res.json()) as DramaVaultPayload;
          cachedDramas = data;
          if (!cancelled) setDramas(data);
        } else if (activeTab === "animation" && !cachedAnimation) {
          setLoading(true);
          const res = await fetch("/curated-vault/animation-333.json");
          const data = (await res.json()) as AnimationVaultPayload;
          cachedAnimation = data;
          if (!cancelled) setAnimation(data);
        } else if (activeTab === "interactions" && !cachedInteractions) {
          setLoading(true);
          const res = await fetch("/curated-vault/ui-interactions-480.json");
          const data = (await res.json()) as UiInteractionPayload;
          cachedInteractions = data;
          if (!cancelled) setInteractions(data);
        }
      } catch (err) {
        if (!cancelled) {
          toast.error("加载本地精选资产库失败：" + (err instanceof Error ? err.message : String(err)));
        }
      } finally {
        if (!cancelled) setLoading(false);
      }
    }
    void loadTab();
    return () => {
      cancelled = true;
    };
  }, [mode, activeTab]);

  const triggerCopy = (key: string, text: string, label: string) => {
    setCopiedKey(key);
    void copyText(text, label);
    window.setTimeout(() => {
      setCopiedKey((prev) => (prev === key ? "" : prev));
    }, 1800);
  };

  const filteredBenchClips = useMemo(() => {
    if (!benchmark) return [];
    const q = benchQuery.trim().toLowerCase();
    return benchmark.clips.filter((c) => {
      if (benchBranch !== "all" && c.branch !== benchBranch) return false;
      if (!q) return true;
      return (
        c.title.toLowerCase().includes(q) ||
        c.prompt.toLowerCase().includes(q) ||
        c.branch.toLowerCase().includes(q) ||
        c.note.toLowerCase().includes(q)
      );
    });
  }, [benchmark, benchBranch, benchQuery]);

  const filteredBenchAssets = useMemo(() => {
    if (!benchmark) return [];
    const q = benchQuery.trim().toLowerCase();
    return benchmark.assets.filter((a) => {
      if (benchBranch !== "all" && a.branch !== benchBranch) return false;
      if (!q) return true;
      return (
        a.name.toLowerCase().includes(q) ||
        a.prompt.toLowerCase().includes(q) ||
        a.branch.toLowerCase().includes(q)
      );
    });
  }, [benchmark, benchBranch, benchQuery]);

  const filteredDramas = useMemo(() => {
    if (!dramas) return [];
    const q = dramaQuery.trim().toLowerCase();
    return dramas.items.filter((d) => {
      if (dramaCat === "deep") {
        if (!dramas.deepDives[d.slug]) return false;
      } else if (dramaCat === "anime") {
        if (!d.category.includes("漫剧")) return false;
      } else if (dramaCat === "real") {
        if (!d.category.includes("仿真人")) return false;
      } else if (dramaCat === "douyin") {
        if (d.category !== "抖音超创") return false;
      }
      if (!q) return true;
      return (
        d.title.toLowerCase().includes(q) ||
        d.intro.toLowerCase().includes(q) ||
        d.category.toLowerCase().includes(q)
      );
    });
  }, [dramas, dramaCat, dramaQuery]);

  const filteredAnimations = useMemo(() => {
    if (!animation) return [];
    const q = animQuery.trim().toLowerCase();
    return animation.items.filter((it) => {
      if (animSeries !== "all" && it.series !== animSeries) return false;
      if (!q) return true;
      return (
        it.title.toLowerCase().includes(q) ||
        it.code.toLowerCase().includes(q) ||
        it.effect.toLowerCase().includes(q) ||
        it.usage.toLowerCase().includes(q) ||
        it.prompt.toLowerCase().includes(q)
      );
    });
  }, [animation, animSeries, animQuery]);

  const filteredInteractions = useMemo(() => {
    if (!interactions) return [];
    const q = uiQuery.trim().toLowerCase();
    return interactions.items.filter((it) => {
      if (uiCategory !== "all" && it.category !== uiCategory) return false;
      if (!q) return true;
      return (
        it.title.toLowerCase().includes(q) ||
        it.summary.toLowerCase().includes(q) ||
        it.category.toLowerCase().includes(q) ||
        it.tags.some((t) => t.toLowerCase().includes(q))
      );
    });
  }, [interactions, uiCategory, uiQuery]);

  const uiCategories = useMemo(() => {
    if (!interactions) return [];
    const counts = new Map<string, number>();
    for (const it of interactions.items) {
      counts.set(it.category, (counts.get(it.category) || 0) + 1);
    }
    return Array.from(counts.entries()).sort((a, b) => b[1] - a[1]);
  }, [interactions]);

  const handleBannerJump = (tab: VaultTabId) => {
    setActiveTab(tab);
    if (onOpenVaultTab) {
      onOpenVaultTab(tab);
    }
  };

  return (
    <>
      {/* 顶部花花内置精选资产总览横幅 */}
      <div
        style={{
          padding: "16px 18px",
          borderRadius: "var(--r-md)",
          border: "1px solid color-mix(in srgb, var(--accent) 36%, var(--border))",
          background:
            "linear-gradient(135deg, color-mix(in srgb, #f59e0b 14%, var(--surface)) 0%, color-mix(in srgb, #ea580c 7%, var(--surface)) 55%, var(--surface) 100%)",
          display: "flex",
          flexDirection: "column",
          gap: 12,
          marginBottom: mode === "banner" ? 14 : 16,
        }}
      >
        <div className="hh-between hh-row-wrap hh-gap-3">
          <div className="hh-col hh-gap-1" style={{ flex: "1 1 460px", minWidth: 0 }}>
            <div className="hh-row-wrap hh-gap-2" style={{ alignItems: "center" }}>
              <Badge tone="accent" icon={<Sparkles size={11} />}>
                花花工具箱 · 本地内置精选干货库
              </Badge>
              <Badge tone="success" icon={<Flame size={11} />}>
                1,019 部爆款拉片解析
              </Badge>
              <Badge tone="info" icon={<Wand2 size={11} />}>
                333 种动画视觉提示词
              </Badge>
              <Badge tone="warning" icon={<Award size={11} />}>
                16+ 实战 Skills & 四路成片横评
              </Badge>
            </div>
            <strong style={{ fontSize: 16 }}>
              短剧与 AI 漫剧全链路实战 Skills、四路成片测评、1,019 部拉片拆解与 333 动画运镜词库
            </strong>
            <p className="hh-xs hh-muted" style={{ margin: 0, lineHeight: 1.6 }}>
              全部精选内容均已<strong>本地化内置到花花工具箱</strong>（无需跳转任何外部网站）：下方技能列表已预置{" "}
              <strong>25 项完整 Agent Skills &amp; SOP</strong>（支持一键复制或导入本地 AI 工具），同时提供四套短剧 Skills 78 镜真实成片横评、1,019 部短剧/漫剧钩子拆解与 333 种动画视觉提示词一键复制。
            </p>
          </div>

          {mode === "banner" && onOpenVaultTab && (
            <div className="hh-row-wrap hh-gap-2" style={{ alignItems: "center", flexShrink: 0 }}>
              <Button size="sm" variant="primary" icon={<Award size={13} />} onClick={() => handleBannerJump("benchmark")}>
                打开精选拉片·提示词·测评库
              </Button>
            </div>
          )}
        </div>

        {/* 四大内置干货分库切换卡 */}
        <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(210px, 1fr))", gap: 10 }}>
          {(
            [
              {
                id: "benchmark" as VaultTabId,
                icon: <Award size={16} style={{ color: "#d97706", flexShrink: 0 }} />,
                title: "四路短剧 Skills 实测横评",
                sub: "78 条真实视频提示词 · 翻车排雷",
                badge: "78 镜实证",
              },
              {
                id: "dramas" as VaultTabId,
                icon: <Film size={16} style={{ color: "#e67e22", flexShrink: 0 }} />,
                title: "1,019 部爆款短剧/漫剧拉片",
                sub: "红果漫剧 510 · 仿真人 480 · 超创 29",
                badge: "含万字拆解",
              },
              {
                id: "animation" as VaultTabId,
                icon: <Wand2 size={16} style={{ color: "#2563eb", flexShrink: 0 }} />,
                title: "333 种动画与运镜提示词",
                sub: "国风/漫剧/奥斯卡98部 · 一键复制",
                badge: "333 条全量",
              },
              {
                id: "interactions" as VaultTabId,
                icon: <Layers size={16} style={{ color: "#059669", flexShrink: 0 }} />,
                title: "480 项动态交互视觉灵感",
                sub: "MIT 开源动效与高级界面指令词",
                badge: "480 项规范",
              },
            ] as const
          ).map((card) => {
            const selected = mode === "full" && activeTab === card.id;
            return (
              <div
                key={card.id}
                onClick={() => handleBannerJump(card.id)}
                style={{
                  padding: "10px 12px",
                  borderRadius: "var(--r-sm)",
                  background: selected ? "color-mix(in srgb, var(--accent) 14%, var(--surface))" : "var(--surface)",
                  border: selected
                    ? "1.5px solid var(--accent)"
                    : "1px solid var(--border)",
                  cursor: "pointer",
                  display: "flex",
                  alignItems: "center",
                  justifyContent: "space-between",
                  gap: 8,
                }}
              >
                <div className="hh-row hh-gap-2" style={{ minWidth: 0 }}>
                  {card.icon}
                  <div style={{ minWidth: 0 }}>
                    <div className="hh-small hh-strong hh-ellipsis">{card.title}</div>
                    <div className="hh-xs hh-subtle hh-ellipsis">{card.sub}</div>
                  </div>
                </div>
                <Badge tone={selected ? "accent" : "neutral"}>{card.badge}</Badge>
              </div>
            );
          })}
        </div>
      </div>

      {/* 完整内置四分库工作区 */}
      {mode === "full" && (
        <div className="hh-col hh-gap-4" style={{ marginBottom: 24 }}>
          {loading && (
            <Card style={{ padding: 24, textAlign: "center" }}>
              <span className="hh-small hh-muted">正在读取本地内置精选库数据…</span>
            </Card>
          )}

          {/* ==================== TAB 1: 四路短剧 Skills 实测横评 ==================== */}
          {activeTab === "benchmark" && benchmark && (
            <div className="hh-col hh-gap-4">
              <Card style={{ padding: "16px 18px" }}>
                <div className="hh-col hh-gap-2">
                  <div className="hh-between hh-row-wrap hh-gap-2">
                    <div className="hh-row hh-gap-2" style={{ alignItems: "center" }}>
                      <Award size={17} style={{ color: "var(--accent-text)" }} />
                      <strong style={{ fontSize: 15 }}>{benchmark.title}</strong>
                    </div>
                    <Badge tone="accent">78 条真实视频请求 · 80 项定妆资产提示词</Badge>
                  </div>
                  <p className="hh-xs hh-muted" style={{ margin: 0, lineHeight: 1.6 }}>
                    {benchmark.summary}
                  </p>
                  <div
                    style={{
                      marginTop: 6,
                      padding: "10px 12px",
                      borderRadius: "var(--r-sm)",
                      background: "var(--surface-2)",
                      border: "1px solid var(--border)",
                      display: "flex",
                      flexDirection: "column",
                      gap: 6,
                    }}
                  >
                    <strong className="hh-xs" style={{ color: "var(--success, #059669)" }}>
                      ✦ 实测沉淀三大防翻车铁律（直接用于你的短剧制作）
                    </strong>
                    {benchmark.goldenTakeaways.map((tip, idx) => (
                      <div key={idx} className="hh-xs" style={{ lineHeight: 1.55 }}>
                        • {tip}
                      </div>
                    ))}
                  </div>
                </div>
              </Card>

              {/* 四路路线优劣对照卡 */}
              <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(290px, 1fr))", gap: 12 }}>
                {benchmark.routes.map((rt) => (
                  <Card
                    key={rt.branch}
                    style={{
                      padding: "14px 16px",
                      display: "flex",
                      flexDirection: "column",
                      gap: 8,
                      border:
                        benchBranch === rt.branch
                          ? "1.5px solid var(--accent)"
                          : undefined,
                    }}
                  >
                    <div className="hh-between hh-gap-2">
                      <strong className="hh-small">{rt.name}</strong>
                      <Badge
                        tone={
                          rt.tone === "recommended"
                            ? "success"
                            : rt.tone === "caution"
                            ? "info"
                            : "warning"
                        }
                      >
                        {rt.clipsCount} 段成片
                      </Badge>
                    </div>
                    {ROUTE_PLAIN_DESC[rt.branch] && (
                      <div className="hh-xs" style={{ color: "var(--text)", lineHeight: 1.55, fontWeight: 500 }}>
                        {ROUTE_PLAIN_DESC[rt.branch]}
                      </div>
                    )}
                    <div className="hh-xs hh-strong" style={{ color: "var(--accent-text)", lineHeight: 1.5 }}>
                      结论：{rt.verdict}
                    </div>
                    <div className="hh-col hh-gap-1">
                      {rt.strengths.map((st, i) => (
                        <div key={i} className="hh-xs" style={{ display: "flex", gap: 6, lineHeight: 1.5 }}>
                          <CheckCircle2 size={12} style={{ color: "var(--success, #10b981)", marginTop: 2, flexShrink: 0 }} />
                          <span>{st}</span>
                        </div>
                      ))}
                    </div>
                    <div
                      className="hh-col hh-gap-1"
                      style={{
                        padding: "8px 10px",
                        borderRadius: "var(--r-sm)",
                        background: "var(--surface-2)",
                      }}
                    >
                      <span className="hh-xs hh-strong" style={{ color: "#d97706" }}>
                        实测翻车点警示：
                      </span>
                      {rt.pitfalls.map((pf, i) => (
                        <div key={i} className="hh-xs hh-muted" style={{ lineHeight: 1.5 }}>
                          • {pf}
                        </div>
                      ))}
                    </div>
                    <div style={{ marginTop: "auto", paddingTop: 4 }}>
                      <Button
                        size="sm"
                        variant={benchBranch === rt.branch ? "primary" : "soft"}
                        onClick={() => setBenchBranch(benchBranch === rt.branch ? "all" : rt.branch)}
                      >
                        {benchBranch === rt.branch ? "正在筛选该路线提示词" : `筛选「${rt.branch}」全部实测提示词`}
                      </Button>
                    </div>
                  </Card>
                ))}
              </div>

              {/* 78 条真实视频提示词 & 80 项定妆资产提示词检索 */}
              <Card style={{ padding: "14px 16px" }}>
                <div className="hh-between hh-row-wrap hh-gap-2" style={{ marginBottom: 12 }}>
                  <div className="hh-row-wrap hh-gap-2">
                    <Button
                      size="sm"
                      variant={benchKind === "clips" ? "primary" : "soft"}
                      onClick={() => setBenchKind("clips")}
                    >
                      视频生成提示词 ({filteredBenchClips.length})
                    </Button>
                    <Button
                      size="sm"
                      variant={benchKind === "assets" ? "primary" : "soft"}
                      onClick={() => setBenchKind("assets")}
                    >
                      角色/场景资产提示词 ({filteredBenchAssets.length})
                    </Button>
                    {(["all", "李先生", "漫剧老李", "DramaSkills", "yyyskills"] as const).map((br) => (
                      <Button
                        key={br}
                        size="sm"
                        variant={benchBranch === br ? "soft" : "ghost"}
                        onClick={() => setBenchBranch(br)}
                      >
                        {br === "all" ? "全部路线" : br}
                      </Button>
                    ))}
                  </div>
                  <div style={{ width: 260 }}>
                    <Input
                      size="sm"
                      value={benchQuery}
                      onChange={(e) => setBenchQuery(e.target.value)}
                      placeholder="搜索镜头标题、运镜、角色提示词…"
                    />
                  </div>
                </div>

                {benchKind === "clips" ? (
                  <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fill, minmax(320px, 1fr))", gap: 10 }}>
                    {filteredBenchClips.map((clip) => (
                      <div
                        key={clip.id}
                        style={{
                          padding: "12px 14px",
                          borderRadius: "var(--r-sm)",
                          border: "1px solid var(--border)",
                          background: "var(--surface-2)",
                          display: "flex",
                          flexDirection: "column",
                          gap: 8,
                        }}
                      >
                        <div className="hh-between hh-gap-2">
                          <strong className="hh-xs hh-ellipsis">{clip.title || clip.id}</strong>
                          <Badge tone="info">{clip.branch}</Badge>
                        </div>
                        <div className="hh-row-wrap hh-gap-2 hh-xs hh-subtle">
                          <span>时长: {clip.duration}s</span>
                          <span>· 画幅: {clip.aspect || "默认"}</span>
                          <span>· 参考图: {clip.referenceCount} 张</span>
                        </div>
                        <pre
                          style={{
                            margin: 0,
                            padding: 8,
                            borderRadius: 6,
                            background: "var(--surface)",
                            fontSize: 11.5,
                            lineHeight: 1.55,
                            whiteSpace: "pre-wrap",
                            wordBreak: "break-word",
                            maxHeight: 120,
                            overflow: "hidden",
                            fontFamily: "inherit",
                          }}
                        >
                          {clip.prompt}
                        </pre>
                        <div className="hh-between hh-gap-2" style={{ marginTop: "auto" }}>
                          <Button
                            size="sm"
                            variant="ghost"
                            icon={<Eye size={12} />}
                            onClick={() => {
                              setModalTitle(`${clip.branch} · ${clip.title || clip.id}`);
                              setModalSubtitle(`时长 ${clip.duration}s · 画幅 ${clip.aspect || "-"} · 参考绑定 ${clip.referenceCount} 项`);
                              setModalCopyText(clip.prompt);
                              setModalSections([
                                { heading: "完整生视频请求提示词原文", content: clip.prompt },
                                ...(clip.note ? [{ heading: "实测备注与核验说明", content: clip.note }] : []),
                              ]);
                            }}
                          >
                            查看全文
                          </Button>
                          <Button
                            size="sm"
                            variant="soft"
                            icon={copiedKey === clip.id ? <Check size={12} /> : <Copy size={12} />}
                            onClick={() => triggerCopy(clip.id, clip.prompt, clip.title || clip.id)}
                          >
                            {copiedKey === clip.id ? "已复制" : "复制提示词"}
                          </Button>
                        </div>
                      </div>
                    ))}
                  </div>
                ) : (
                  <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fill, minmax(320px, 1fr))", gap: 10 }}>
                    {filteredBenchAssets.map((ast) => (
                      <div
                        key={ast.id}
                        style={{
                          padding: "12px 14px",
                          borderRadius: "var(--r-sm)",
                          border: "1px solid var(--border)",
                          background: "var(--surface-2)",
                          display: "flex",
                          flexDirection: "column",
                          gap: 8,
                        }}
                      >
                        <div className="hh-between hh-gap-2">
                          <strong className="hh-xs hh-ellipsis">{ast.name || ast.id}</strong>
                          <Badge tone="neutral">{ast.branch}</Badge>
                        </div>
                        <div className="hh-xs hh-subtle">
                          模型: {ast.model || "图像模型"} · 比例: {ast.aspect || "默认"}
                        </div>
                        <pre
                          style={{
                            margin: 0,
                            padding: 8,
                            borderRadius: 6,
                            background: "var(--surface)",
                            fontSize: 11.5,
                            lineHeight: 1.55,
                            whiteSpace: "pre-wrap",
                            wordBreak: "break-word",
                            maxHeight: 120,
                            overflow: "hidden",
                            fontFamily: "inherit",
                          }}
                        >
                          {ast.prompt}
                        </pre>
                        <div className="hh-between hh-gap-2" style={{ marginTop: "auto" }}>
                          <Button
                            size="sm"
                            variant="ghost"
                            icon={<Eye size={12} />}
                            onClick={() => {
                              setModalTitle(ast.name || ast.id);
                              setModalSubtitle(`${ast.branch} · ${ast.model || ""} · ${ast.aspect || ""}`);
                              setModalCopyText(ast.prompt);
                              setModalSections([{ heading: "定妆/场景资产出图提示词原文", content: ast.prompt }]);
                            }}
                          >
                            查看全文
                          </Button>
                          <Button
                            size="sm"
                            variant="soft"
                            icon={copiedKey === ast.id ? <Check size={12} /> : <Copy size={12} />}
                            onClick={() => triggerCopy(ast.id, ast.prompt, ast.name || ast.id)}
                          >
                            {copiedKey === ast.id ? "已复制" : "复制提示词"}
                          </Button>
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </Card>
            </div>
          )}

          {/* ==================== TAB 2: 1,019 部爆款短剧 & AI 漫剧深度拉片解析库 ==================== */}
          {activeTab === "dramas" && dramas && (
            <Card style={{ padding: "16px 18px" }}>
              <div className="hh-between hh-row-wrap hh-gap-2" style={{ marginBottom: 12 }}>
                <div className="hh-row-wrap hh-gap-2">
                  {(
                    [
                      { id: "all", label: `全部作品 (${dramas.total})` },
                      { id: "deep", label: `含万字逐集深拆 (${dramas.deepDiveCount})` },
                      { id: "anime", label: "红果 AI 漫剧 (510)" },
                      { id: "real", label: "红果 AI 仿真人 (480)" },
                      { id: "douyin", label: "抖音超创精品 (29)" },
                    ] as const
                  ).map((c) => (
                    <Button
                      key={c.id}
                      size="sm"
                      variant={dramaCat === c.id ? "primary" : "soft"}
                      onClick={() => {
                        setDramaCat(c.id);
                        setDramaLimit(36);
                      }}
                    >
                      {c.label}
                    </Button>
                  ))}
                </div>
                <div style={{ width: 280 }}>
                  <Input
                    size="sm"
                    value={dramaQuery}
                    onChange={(e) => {
                      setDramaQuery(e.target.value);
                      setDramaLimit(36);
                    }}
                    placeholder="搜索剧名、逆袭钩子、系统流、世界观…"
                  />
                </div>
              </div>

              <div className="hh-xs hh-muted" style={{ marginBottom: 10 }}>
                当前筛选命中 <strong>{filteredDramas.length}</strong> 部作品解析（点击「复制仿写指令」可直接生成同款钩子立项提示词）。
              </div>

              <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fill, minmax(310px, 1fr))", gap: 12 }}>
                {filteredDramas.slice(0, dramaLimit).map((item) => {
                  const fullSections = dramas.deepDives[item.slug];
                  const adaptPrompt = `请参考爆款${item.category}《${item.title}》的核心叙事机制（${item.intro}），提取其「人物反差设定 + 认知差钩子 + 集末悬念结构」，为我原创策划一部同级别张力但题材背景与人物完全原创的竖屏短剧/AI漫剧前 5 集分集大纲与第 1 集可拍剧本。`;
                  return (
                    <div
                      key={item.slug}
                      style={{
                        padding: "13px 15px",
                        borderRadius: "var(--r-sm)",
                        border: fullSections
                          ? "1px solid color-mix(in srgb, var(--accent) 45%, var(--border))"
                          : "1px solid var(--border)",
                        background: "var(--surface-2)",
                        display: "flex",
                        flexDirection: "column",
                        gap: 8,
                      }}
                    >
                      <div className="hh-between hh-gap-2">
                        <strong className="hh-small hh-ellipsis" title={item.title}>
                          {item.title}
                        </strong>
                        <Badge tone={fullSections ? "accent" : "neutral"}>
                          {fullSections ? "万字深拆" : item.category}
                        </Badge>
                      </div>
                      <p className="hh-xs hh-muted" style={{ margin: 0, lineHeight: 1.6 }}>
                        {item.intro}
                      </p>
                      <div className="hh-row-wrap hh-gap-1" style={{ marginTop: "auto", paddingTop: 4 }}>
                        <Badge tone="neutral">{item.category}</Badge>
                        <Badge tone="neutral">深度约 {item.minutes} 分钟</Badge>
                      </div>
                      <div className="hh-between hh-gap-2" style={{ paddingTop: 4 }}>
                        {fullSections ? (
                          <Button
                            size="sm"
                            variant="primary"
                            icon={<BookOpen size={12} />}
                            onClick={() => {
                              setModalTitle(`《${item.title}》完整深度拉片拆解`);
                              setModalSubtitle(`${item.category} · 约 ${item.minutes} 分钟深度拆解档案`);
                              setModalCopyText(
                                fullSections.map((s) => `## ${s.heading}\n${s.content}`).join("\n\n")
                              );
                              setModalSections(fullSections);
                            }}
                          >
                            查看万字深拆报告
                          </Button>
                        ) : (
                          <Button
                            size="sm"
                            variant="ghost"
                            icon={<Eye size={12} />}
                            onClick={() => {
                              setModalTitle(`《${item.title}》核心戏核与改编模板`);
                              setModalSubtitle(`${item.category} · 叙事钩子摘要`);
                              setModalCopyText(adaptPrompt);
                              setModalSections([
                                { heading: "核心人物动机与冲突钩子拆解", content: item.intro },
                                { heading: "一键原创对标立项提示词（可直接投喂 AI）", content: adaptPrompt },
                              ]);
                            }}
                          >
                            戏核与对标模板
                          </Button>
                        )}
                        <Button
                          size="sm"
                          variant="soft"
                          icon={copiedKey === item.slug ? <Check size={12} /> : <Copy size={12} />}
                          onClick={() => triggerCopy(item.slug, adaptPrompt, `《${item.title}》对标仿写提示词`)}
                        >
                          {copiedKey === item.slug ? "已复制" : "复制仿写指令"}
                        </Button>
                      </div>
                    </div>
                  );
                })}
              </div>

              {filteredDramas.length > dramaLimit && (
                <div style={{ textAlign: "center", marginTop: 16 }}>
                  <Button size="sm" variant="soft" onClick={() => setDramaLimit((n) => n + 48)}>
                    加载更多作品解析（剩余 {filteredDramas.length - dramaLimit} 部）
                  </Button>
                </div>
              )}
            </Card>
          )}

          {/* ==================== TAB 3: 333 种动画与视觉运镜提示词库 ==================== */}
          {activeTab === "animation" && animation && (
            <Card style={{ padding: "16px 18px" }}>
              <div className="hh-between hh-row-wrap hh-gap-2" style={{ marginBottom: 12 }}>
                <div className="hh-row-wrap hh-gap-1">
                  <Button
                    size="sm"
                    variant={animSeries === "all" ? "primary" : "soft"}
                    onClick={() => {
                      setAnimSeries("all");
                      setAnimLimit(36);
                    }}
                  >
                    全部风格 ({animation.total})
                  </Button>
                  {Object.entries(animation.series).map(([code, label]) => {
                    const cnt = animation.items.filter((i) => i.series === code).length;
                    if (cnt === 0) return null;
                    return (
                      <Button
                        key={code}
                        size="sm"
                        variant={animSeries === code ? "primary" : "soft"}
                        onClick={() => {
                          setAnimSeries(code);
                          setAnimLimit(36);
                        }}
                      >
                        {label} ({cnt})
                      </Button>
                    );
                  })}
                </div>
                <div style={{ width: 260 }}>
                  <Input
                    size="sm"
                    value={animQuery}
                    onChange={(e) => {
                      setAnimQuery(e.target.value);
                      setAnimLimit(36);
                    }}
                    placeholder="搜索水墨、粒子、赛博、奥斯卡、卡通…"
                  />
                </div>
              </div>

              <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fill, minmax(310px, 1fr))", gap: 12 }}>
                {filteredAnimations.slice(0, animLimit).map((it) => (
                  <div
                    key={it.id + "_" + it.code}
                    style={{
                      padding: "13px 15px",
                      borderRadius: "var(--r-sm)",
                      border: "1px solid var(--border)",
                      background: "var(--surface-2)",
                      display: "flex",
                      flexDirection: "column",
                      gap: 8,
                    }}
                  >
                    <div className="hh-between hh-gap-2">
                      <strong className="hh-small hh-ellipsis">
                        {it.code ? `${it.code} · ` : ""}
                        {it.title}
                      </strong>
                      <Badge tone="info">{it.seriesLabel}</Badge>
                    </div>
                    {it.effect && (
                      <div className="hh-xs" style={{ lineHeight: 1.5 }}>
                        {it.effect}
                      </div>
                    )}
                    {it.usage && (
                      <div className="hh-xs hh-subtle">
                        适合场景：{it.usage}
                      </div>
                    )}
                    <pre
                      style={{
                        margin: 0,
                        padding: 8,
                        borderRadius: 6,
                        background: "var(--surface)",
                        fontSize: 11.5,
                        lineHeight: 1.55,
                        whiteSpace: "pre-wrap",
                        wordBreak: "break-word",
                        maxHeight: 110,
                        overflow: "hidden",
                        fontFamily: "inherit",
                      }}
                    >
                      {it.prompt}
                    </pre>
                    <div className="hh-between hh-gap-2" style={{ marginTop: "auto" }}>
                      <Button
                        size="sm"
                        variant="ghost"
                        icon={<Eye size={12} />}
                        onClick={() => {
                          setModalTitle(`${it.code} · ${it.title}`);
                          setModalSubtitle(`${it.seriesLabel}${it.usage ? ` · 适合：${it.usage}` : ""}`);
                          setModalCopyText(it.prompt);
                          setModalSections([
                            ...(it.effect ? [{ heading: "视觉表现特征", content: it.effect }] : []),
                            { heading: "完整可复用动画/视觉提示词", content: it.prompt },
                          ]);
                        }}
                      >
                        查看完整提示词
                      </Button>
                      <Button
                        size="sm"
                        variant="primary"
                        icon={copiedKey === it.id ? <Check size={12} /> : <Copy size={12} />}
                        onClick={() => triggerCopy(it.id, it.prompt, `${it.code} ${it.title}`)}
                      >
                        {copiedKey === it.id ? "已复制" : "一键复制提示词"}
                      </Button>
                    </div>
                  </div>
                ))}
              </div>

              {filteredAnimations.length > animLimit && (
                <div style={{ textAlign: "center", marginTop: 16 }}>
                  <Button size="sm" variant="soft" onClick={() => setAnimLimit((n) => n + 48)}>
                    加载更多动画风格（剩余 {filteredAnimations.length - animLimit} 条）
                  </Button>
                </div>
              )}
            </Card>
          )}

          {/* ==================== TAB 4: 480 项动态交互与视觉设计灵感词典 ==================== */}
          {activeTab === "interactions" && interactions && (
            <Card style={{ padding: "16px 18px" }}>
              <div className="hh-between hh-row-wrap hh-gap-2" style={{ marginBottom: 12 }}>
                <div className="hh-row-wrap hh-gap-1">
                  <Button
                    size="sm"
                    variant={uiCategory === "all" ? "primary" : "soft"}
                    onClick={() => {
                      setUiCategory("all");
                      setUiLimit(36);
                    }}
                  >
                    全部交互 ({interactions.total})
                  </Button>
                  {uiCategories.slice(0, 10).map(([cat, cnt]) => (
                    <Button
                      key={cat}
                      size="sm"
                      variant={uiCategory === cat ? "primary" : "soft"}
                      onClick={() => {
                        setUiCategory(cat);
                        setUiLimit(36);
                      }}
                    >
                      {cat} ({cnt})
                    </Button>
                  ))}
                </div>
                <div style={{ width: 260 }}>
                  <Input
                    size="sm"
                    value={uiQuery}
                    onChange={(e) => {
                      setUiQuery(e.target.value);
                      setUiLimit(36);
                    }}
                    placeholder="搜索 glass, card, dock, timeline, cursor…"
                  />
                </div>
              </div>

              <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fill, minmax(290px, 1fr))", gap: 10 }}>
                {filteredInteractions.slice(0, uiLimit).map((it) => (
                  <div
                    key={it.id}
                    style={{
                      padding: "12px 14px",
                      borderRadius: "var(--r-sm)",
                      border: "1px solid var(--border)",
                      background: "var(--surface-2)",
                      display: "flex",
                      flexDirection: "column",
                      gap: 6,
                    }}
                  >
                    <div className="hh-between hh-gap-2">
                      <strong className="hh-xs hh-ellipsis">
                        #{it.id} · {it.title}
                      </strong>
                      <Badge tone="neutral">{it.category}</Badge>
                    </div>
                    <p className="hh-xs hh-muted" style={{ margin: 0, lineHeight: 1.55 }}>
                      {it.summary}
                    </p>
                    {it.usage && (
                      <div className="hh-xs hh-subtle">交互触发：{it.usage}</div>
                    )}
                    <div className="hh-between hh-gap-2" style={{ marginTop: "auto", paddingTop: 4 }}>
                      <div className="hh-row-wrap hh-gap-1">
                        {it.tags.slice(0, 3).map((t) => (
                          <Badge key={t} tone="neutral">
                            {t}
                          </Badge>
                        ))}
                      </div>
                      <Button
                        size="sm"
                        variant="soft"
                        icon={copiedKey === "ui_" + it.id ? <Check size={12} /> : <Copy size={12} />}
                        onClick={() => triggerCopy("ui_" + it.id, it.prompt, `#${it.id} ${it.title}`)}
                      >
                        {copiedKey === "ui_" + it.id ? "已复制" : "复制提示词"}
                      </Button>
                    </div>
                  </div>
                ))}
              </div>

              {filteredInteractions.length > uiLimit && (
                <div style={{ textAlign: "center", marginTop: 16 }}>
                  <Button size="sm" variant="soft" onClick={() => setUiLimit((n) => n + 48)}>
                    加载更多交互灵感（剩余 {filteredInteractions.length - uiLimit} 项）
                  </Button>
                </div>
              )}
            </Card>
          )}
        </div>
      )}

      {/* 内置全文查看弹窗（零外部跳转） */}
      {modalSections.length > 0 && (
        <div
          role="dialog"
          aria-modal="true"
          onClick={() => setModalSections([])}
          style={{
            position: "fixed",
            inset: 0,
            zIndex: 9999,
            background: "rgba(15, 23, 42, 0.62)",
            backdropFilter: "blur(4px)",
            display: "flex",
            alignItems: "center",
            justifyContent: "center",
            padding: 20,
          }}
        >
          <div
            onClick={(e) => e.stopPropagation()}
            style={{
              width: "min(960px, 95vw)",
              maxHeight: "88vh",
              borderRadius: "var(--r-lg, 16px)",
              background: "var(--surface)",
              border: "1px solid var(--border)",
              boxShadow: "0 24px 64px rgba(0, 0, 0, 0.38)",
              display: "flex",
              flexDirection: "column",
              overflow: "hidden",
            }}
          >
            <div
              className="hh-between hh-gap-2"
              style={{
                padding: "14px 18px",
                borderBottom: "1px solid var(--border)",
                background: "var(--surface-2)",
              }}
            >
              <div style={{ minWidth: 0 }}>
                <strong style={{ fontSize: 15, display: "block" }} className="hh-ellipsis">
                  {modalTitle}
                </strong>
                {modalSubtitle && <span className="hh-xs hh-muted">{modalSubtitle}</span>}
              </div>
              <div className="hh-row hh-gap-2" style={{ flexShrink: 0 }}>
                {modalCopyText && (
                  <Button
                    size="sm"
                    variant="primary"
                    icon={<Copy size={13} />}
                    onClick={() => void copyText(modalCopyText, modalTitle)}
                  >
                    一键复制全部内容
                  </Button>
                )}
                <Button size="sm" variant="ghost" icon={<X size={14} />} onClick={() => setModalSections([])}>
                  关闭
                </Button>
              </div>
            </div>

            <div
              style={{
                padding: "18px 20px",
                overflowY: "auto",
                display: "flex",
                flexDirection: "column",
                gap: 16,
              }}
            >
              {modalSections.map((sec, i) => (
                <div key={i} className="hh-col hh-gap-2">
                  <strong style={{ fontSize: 14, color: "var(--accent-text)" }}>
                    ▌ {sec.heading}
                  </strong>
                  <pre
                    style={{
                      margin: 0,
                      padding: "12px 14px",
                      borderRadius: "var(--r-sm)",
                      background: "var(--surface-2)",
                      border: "1px solid var(--border)",
                      fontSize: 12.5,
                      lineHeight: 1.7,
                      whiteSpace: "pre-wrap",
                      wordBreak: "break-word",
                      fontFamily: "inherit",
                    }}
                  >
                    {sec.content}
                  </pre>
                </div>
              ))}
            </div>
          </div>
        </div>
      )}
    </>
  );
}
