import { useState } from "react";
import {
  Award,
  BookOpen,
  Bot,
  CheckCircle2,
  ExternalLink,
  Film,
  Flame,
  Globe2,
  Maximize2,
  Puzzle,
  Sparkles,
  Star,
  X,
} from "lucide-react";
import { Badge, Button, Card } from "@/ui";

interface SkillEvalCardItem {
  id: string;
  name: string;
  category: string;
  score: string;
  stability: string;
  difficulty: string;
  bestFor: string;
  verdict: string;
  highlights: string[];
  url: string;
}

const AIYOU_AGENT_PLUGINS = [
  {
    id: "aiyou-codex",
    name: "AIYOU · Codex Agent 拓展插件",
    badge: "Agent 插件 01",
    desc: "面向 AI 剪辑编排、自动化脚本批处理与工程化工作流的专属 Codex Agent 拓展插件，一键挂载直连。",
    url: "https://www.aiyou.love/install/?client=codex",
    repoUrl: "https://github.com/yubowen123/AIYOUCODEX",
  },
  {
    id: "aiyou-dsh",
    name: "AIYOU · DSH Agent 拓展插件",
    badge: "Agent 插件 02",
    desc: "面向短剧/漫剧分镜拆解、AI 有戏角色提示词与多模态资产联动的专属 DSH Agent 拓展插件。",
    url: "https://www.aiyou.love/install/?client=dsh",
    repoUrl: "https://github.com/yubowen123/AIYOUDSH",
  },
];

const AIYOU_SKILL_EVALUATIONS: SkillEvalCardItem[] = [
  {
    id: "eval-director-breakdown",
    name: "900+ 影视与短剧拉片拆解 Skill",
    category: "拉片拆解测评",
    score: "9.7 / 10",
    stability: "极稳 · 900+ 实测样本",
    difficulty: "零门槛即用",
    bestFor: "爆款短剧黄金前 3 秒钩子拆解、分镜节奏复刻、镜头语言反推",
    verdict: "基于 www.aiyou.love 已解析入库的 900+ 部真实作品沉淀，结构化程度与拉片准确度远超通用提示词。",
    highlights: ["900+ 部作品实测验证", "输出标准景别/运镜/情绪曲线", "支持中英双语短剧改编"],
    url: "https://www.aiyou.love/film/",
  },
  {
    id: "eval-aiyouxi-collection",
    name: "「AI 有戏」剧情与角色采集优化 Skill",
    category: "AI 有戏专项测评",
    score: "9.5 / 10",
    stability: "高稳定 · 持续采集中",
    difficulty: "低门槛",
    bestFor: "AI 漫剧/真人短剧人设一致性、高冲突台词钩子、情绪高潮戏构建",
    verdict: "深度整合采集的「AI 有戏」精选案例库，针对 AI 短剧生成痛点做了专属清洗与提示词工程优化。",
    highlights: ["AI 有戏全量精选采集", "针对 AI 开发专属结构优化", "消除同质化 AI 腔台词"],
    url: "https://www.aiyou.love/articles/",
  },
  {
    id: "eval-timeline-roughcut",
    name: "多模态剪辑与节奏卡点编排 Skill",
    category: "剪辑成片测评",
    score: "9.4 / 10",
    stability: "稳定 · 工程级输出",
    difficulty: "进阶推荐",
    bestFor: "短剧批量分集卡点、字幕对白清洗、BGM 情绪转折匹配",
    verdict: "实测在 60~120 秒竖屏短剧单集节奏控制上表现优异，配合本地 FFmpeg + 语音粗剪可大幅压缩成片耗时。",
    highlights: ["精准识别爽点与悬念断章", "兼容剪映草稿工作流", "零废话纯执行指令"],
    url: "https://www.aiyou.love/skills/",
  },
  {
    id: "eval-animation-motion",
    name: "AI 动态漫与 333 动画运镜测评 Skill",
    category: "动态漫测评",
    score: "9.3 / 10",
    stability: "高可用 · 多模型横向对比",
    difficulty: "低门槛",
    bestFor: "AI 漫剧打戏运镜、微表情动态控制、镜头推拉摇移提示词测评",
    verdict: "通过真实出片对比测评不同生成模型下的运镜响应率，给出经过实测筛除废片率最低的参数组合。",
    highlights: ["跨模型实测响应率对比", "内置 333 动画运镜参考", "显著降低抽卡废片率"],
    url: "https://www.aiyou.love/animation/",
  },
];

function openExternalSite(url: string) {
  window.open(url, "_blank", "noopener,noreferrer");
}

export function AiyouLoveShowcase({
  mode,
  onSelectEvalTab,
}: {
  mode: "banner" | "full";
  onSelectEvalTab?: () => void;
}) {
  const [previewUrl, setPreviewUrl] = useState<string>("");
  const [previewTitle, setPreviewTitle] = useState<string>("");

  const openInlinePreview = (url: string, title: string) => {
    setPreviewUrl(url);
    setPreviewTitle(title);
  };

  return (
    <>
      {/* 顶部生态站联动横幅 */}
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
          <div className="hh-col hh-gap-1" style={{ flex: "1 1 420px", minWidth: 0 }}>
            <div className="hh-row-wrap hh-gap-2" style={{ alignItems: "center" }}>
              <Badge tone="accent" icon={<Globe2 size={11} />}>
                www.aiyou.love 已正式上线
              </Badge>
              <Badge tone="success" icon={<Flame size={11} />}>
                900+ 部解析作品 & AI 有戏已入库
              </Badge>
              <Badge tone="info" icon={<Bot size={11} />}>
                2 大 Agent 拓展插件
              </Badge>
              <Badge tone="warning" icon={<Award size={11} />}>
                SKILLS 实战测评呈现
              </Badge>
            </div>
            <strong style={{ fontSize: 16 }}>
              AIYOU.LOVE · AI 有戏作品解析库、双 Agent 拓展插件与 SKILLS 测评中心
            </strong>
            <p className="hh-xs hh-muted" style={{ margin: 0, lineHeight: 1.6 }}>
              现已全面汇入 <strong>900+ 部深度解析作品</strong> 与精选采集的 <strong>「AI 有戏」</strong> 实战库（1,019+ 篇持续更新），配套{" "}
              <strong>Codex / DSH 两大 Agent 拓展插件</strong>；后续持续针对 AI 开发做专属采集与优化，全部 <strong>SKILLS 均以多维实战测评方式直观呈现</strong>。
            </p>
          </div>

          <div className="hh-row-wrap hh-gap-2" style={{ alignItems: "center", flexShrink: 0 }}>
            <Button
              size="sm"
              variant="primary"
              icon={<Maximize2 size={13} />}
              onClick={() => openInlinePreview("https://www.aiyou.love/", "AIYOU.LOVE 官方网站内嵌浏览")}
            >
              软件内直连浏览 www.aiyou.love
            </Button>
            <Button
              size="sm"
              variant="soft"
              icon={<ExternalLink size={13} />}
              onClick={() => openExternalSite("https://www.aiyou.love/")}
            >
              浏览器打开官网
            </Button>
            {mode === "banner" && onSelectEvalTab && (
              <Button size="sm" icon={<Award size={13} />} onClick={onSelectEvalTab}>
                查看 SKILLS 测评专区
              </Button>
            )}
          </div>
        </div>

        {/* 快捷直达入口条 */}
        <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(210px, 1fr))", gap: 10 }}>
          <div
            onClick={() => openInlinePreview("https://www.aiyou.love/film/", "900+ 部影视与短剧深度解析库")}
            style={{
              padding: "10px 12px",
              borderRadius: "var(--r-sm)",
              background: "var(--surface)",
              border: "1px solid var(--border)",
              cursor: "pointer",
              display: "flex",
              alignItems: "center",
              justifyContent: "space-between",
              gap: 8,
            }}
          >
            <div className="hh-row hh-gap-2" style={{ minWidth: 0 }}>
              <Film size={16} style={{ color: "#e67e22", flexShrink: 0 }} />
              <div style={{ minWidth: 0 }}>
                <div className="hh-small hh-strong hh-ellipsis">900+ 部解析作品库</div>
                <div className="hh-xs hh-subtle hh-ellipsis">影视工坊深度拉片拆解</div>
              </div>
            </div>
            <ExternalLink size={13} style={{ opacity: 0.55, flexShrink: 0 }} />
          </div>

          <div
            onClick={() => openInlinePreview("https://www.aiyou.love/articles/", "AI 有戏 · 专属采集与实战文章库")}
            style={{
              padding: "10px 12px",
              borderRadius: "var(--r-sm)",
              background: "var(--surface)",
              border: "1px solid var(--border)",
              cursor: "pointer",
              display: "flex",
              alignItems: "center",
              justifyContent: "space-between",
              gap: 8,
            }}
          >
            <div className="hh-row hh-gap-2" style={{ minWidth: 0 }}>
              <BookOpen size={16} style={{ color: "#16a34a", flexShrink: 0 }} />
              <div style={{ minWidth: 0 }}>
                <div className="hh-small hh-strong hh-ellipsis">AI 有戏 · 专属采集库</div>
                <div className="hh-xs hh-subtle hh-ellipsis">1,019+ 篇 AI 创作采集优化</div>
              </div>
            </div>
            <ExternalLink size={13} style={{ opacity: 0.55, flexShrink: 0 }} />
          </div>

          <div
            onClick={() => openInlinePreview("https://www.aiyou.love/skills/", "SKILLS 实战测评中心")}
            style={{
              padding: "10px 12px",
              borderRadius: "var(--r-sm)",
              background: "var(--surface)",
              border: "1px solid var(--border)",
              cursor: "pointer",
              display: "flex",
              alignItems: "center",
              justifyContent: "space-between",
              gap: 8,
            }}
          >
            <div className="hh-row hh-gap-2" style={{ minWidth: 0 }}>
              <Award size={16} style={{ color: "#d97706", flexShrink: 0 }} />
              <div style={{ minWidth: 0 }}>
                <div className="hh-small hh-strong hh-ellipsis">SKILLS 实战测评呈现</div>
                <div className="hh-xs hh-subtle hh-ellipsis">实测评分 · 场景 · 废片率对比</div>
              </div>
            </div>
            <ExternalLink size={13} style={{ opacity: 0.55, flexShrink: 0 }} />
          </div>

          <div
            onClick={() => openInlinePreview("https://www.aiyou.love/install/?client=codex", "2 大 Agent 拓展插件安装中心")}
            style={{
              padding: "10px 12px",
              borderRadius: "var(--r-sm)",
              background: "var(--surface)",
              border: "1px solid var(--border)",
              cursor: "pointer",
              display: "flex",
              alignItems: "center",
              justifyContent: "space-between",
              gap: 8,
            }}
          >
            <div className="hh-row hh-gap-2" style={{ minWidth: 0 }}>
              <Puzzle size={16} style={{ color: "#2563eb", flexShrink: 0 }} />
              <div style={{ minWidth: 0 }}>
                <div className="hh-small hh-strong hh-ellipsis">2 大 Agent 拓展插件</div>
                <div className="hh-xs hh-subtle hh-ellipsis">AIYOUCODEX & AIYOUDSH</div>
              </div>
            </div>
            <ExternalLink size={13} style={{ opacity: 0.55, flexShrink: 0 }} />
          </div>
        </div>
      </div>

      {/* 完整测评模式：展示 2 大 Agent 拓展插件 + SKILLS 测评卡片矩阵 */}
      {mode === "full" && (
        <div className="hh-col hh-gap-4" style={{ marginBottom: 18 }}>
          {/* 1. 两大 Agent 拓展插件 */}
          <div className="hh-col hh-gap-2">
            <div className="hh-row hh-between">
              <strong style={{ fontSize: 15, display: "inline-flex", alignItems: "center", gap: 6 }}>
                <Bot size={16} style={{ color: "var(--accent-text)" }} />
                两大官方 Agent 拓展插件（www.aiyou.love 同步发布）
              </strong>
              <span className="hh-xs hh-subtle">后续将针对 AI 开发持续推出专属采集与插件优化</span>
            </div>
            <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(320px, 1fr))", gap: 12 }}>
              {AIYOU_AGENT_PLUGINS.map((pl) => (
                <Card key={pl.id} padding="default">
                  <div className="hh-col hh-gap-2">
                    <div className="hh-row hh-between hh-gap-2">
                      <strong style={{ fontSize: 14 }}>{pl.name}</strong>
                      <Badge tone="accent">{pl.badge}</Badge>
                    </div>
                    <p className="hh-xs hh-muted" style={{ margin: 0, lineHeight: 1.6 }}>
                      {pl.desc}
                    </p>
                    <div className="hh-row-wrap hh-gap-2" style={{ marginTop: 4 }}>
                      <Button
                        size="sm"
                        variant="primary"
                        icon={<Maximize2 size={12} />}
                        onClick={() => openInlinePreview(pl.url, pl.name)}
                      >
                        查看安装与接入指南
                      </Button>
                      <Button
                        size="sm"
                        variant="soft"
                        icon={<ExternalLink size={12} />}
                        onClick={() => openExternalSite(pl.url)}
                      >
                        官网打开
                      </Button>
                      <Button
                        size="sm"
                        variant="ghost"
                        icon={<ExternalLink size={12} />}
                        onClick={() => openExternalSite(pl.repoUrl)}
                      >
                        GitHub 源码
                      </Button>
                    </div>
                  </div>
                </Card>
              ))}
            </div>
          </div>

          {/* 2. SKILLS 测评矩阵呈现 */}
          <div className="hh-col hh-gap-2">
            <div className="hh-row hh-between hh-row-wrap hh-gap-2">
              <strong style={{ fontSize: 15, display: "inline-flex", alignItems: "center", gap: 6 }}>
                <Award size={16} style={{ color: "var(--accent-text)" }} />
                SKILLS 实战测评呈现专区（实测评分 · 稳定性 · 适用场景深度测评）
              </strong>
              <Button
                size="sm"
                variant="soft"
                icon={<ExternalLink size={12} />}
                onClick={() => openInlinePreview("https://www.aiyou.love/skills/", "AIYOU.LOVE 全部 SKILLS 测评列表")}
              >
                浏览 www.aiyou.love 完整测评榜
              </Button>
            </div>

            <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(340px, 1fr))", gap: 12 }}>
              {AIYOU_SKILL_EVALUATIONS.map((ev) => (
                <Card key={ev.id} padding="default">
                  <div className="hh-col hh-gap-2">
                    <div className="hh-row hh-between hh-gap-2">
                      <div className="hh-row hh-gap-2" style={{ minWidth: 0 }}>
                        <Badge tone="warning">{ev.category}</Badge>
                        <strong className="hh-ellipsis" style={{ fontSize: 14 }}>
                          {ev.name}
                        </strong>
                      </div>
                      <Badge tone="success" icon={<Star size={11} />}>
                        实测 {ev.score}
                      </Badge>
                    </div>

                    <div
                      style={{
                        display: "grid",
                        gridTemplateColumns: "1fr 1fr",
                        gap: 8,
                        padding: "8px 10px",
                        borderRadius: "var(--r-xs)",
                        background: "var(--surface-2)",
                        fontSize: 12,
                      }}
                    >
                      <div>
                        <span className="hh-subtle">稳定性测评：</span>
                        <strong>{ev.stability}</strong>
                      </div>
                      <div>
                        <span className="hh-subtle">上手门槛：</span>
                        <strong>{ev.difficulty}</strong>
                      </div>
                      <div style={{ gridColumn: "1 / -1" }}>
                        <span className="hh-subtle">最佳适用场景：</span>
                        <span>{ev.bestFor}</span>
                      </div>
                    </div>

                    <p className="hh-xs hh-muted" style={{ margin: 0, lineHeight: 1.6 }}>
                      <strong>测评结论：</strong>
                      {ev.verdict}
                    </p>

                    <div className="hh-row-wrap hh-gap-1">
                      {ev.highlights.map((h) => (
                        <Badge key={h} tone="neutral" icon={<CheckCircle2 size={10} />}>
                          {h}
                        </Badge>
                      ))}
                    </div>

                    <div className="hh-row hh-between" style={{ marginTop: 4 }}>
                      <Button
                        size="sm"
                        variant="primary"
                        icon={<Sparkles size={12} />}
                        onClick={() => openInlinePreview(ev.url, ev.name)}
                      >
                        打开实测详情与案例
                      </Button>
                      <Button
                        size="sm"
                        variant="ghost"
                        icon={<ExternalLink size={12} />}
                        onClick={() => openExternalSite(ev.url)}
                      >
                        新窗口打开
                      </Button>
                    </div>
                  </div>
                </Card>
              ))}
            </div>
          </div>
        </div>
      )}

      {/* 软件内嵌直连浏览 www.aiyou.love 大窗抽屉 */}
      {previewUrl && (
        <div
          role="dialog"
          aria-modal="true"
          style={{
            position: "fixed",
            inset: 0,
            zIndex: 1200,
            background: "rgba(15, 23, 42, 0.62)",
            backdropFilter: "blur(4px)",
            display: "flex",
            flexDirection: "column",
            padding: "18px 22px",
          }}
        >
          <div
            style={{
              flex: 1,
              borderRadius: 16,
              overflow: "hidden",
              background: "var(--surface)",
              border: "1px solid var(--border-strong)",
              boxShadow: "0 24px 64px rgba(0, 0, 0, 0.45)",
              display: "flex",
              flexDirection: "column",
            }}
          >
            <div
              style={{
                height: 46,
                padding: "0 14px",
                borderBottom: "1px solid var(--border)",
                background: "var(--surface-2)",
                display: "flex",
                alignItems: "center",
                justifyContent: "space-between",
                gap: 12,
              }}
            >
              <div className="hh-row hh-gap-2" style={{ minWidth: 0 }}>
                <Globe2 size={15} style={{ color: "var(--accent-text)" }} />
                <strong className="hh-small hh-ellipsis">{previewTitle || "www.aiyou.love"}</strong>
                <code className="hh-xs hh-subtle hh-ellipsis">{previewUrl}</code>
              </div>
              <div className="hh-row hh-gap-2">
                <Button
                  size="sm"
                  variant="soft"
                  icon={<ExternalLink size={13} />}
                  onClick={() => openExternalSite(previewUrl)}
                >
                  外部浏览器打开
                </Button>
                <Button size="sm" variant="ghost" icon={<X size={14} />} onClick={() => setPreviewUrl("")}>
                  关闭预览
                </Button>
              </div>
            </div>
            <iframe
              src={previewUrl}
              title={previewTitle || "AIYOU.LOVE"}
              style={{ flex: 1, width: "100%", border: 0, background: "#fff" }}
              allow="clipboard-read; clipboard-write; fullscreen"
            />
          </div>
        </div>
      )}
    </>
  );
}
