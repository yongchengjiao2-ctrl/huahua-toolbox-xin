import { useEffect, useRef } from "react";
import { Activity, Flame, Headphones, Music, Sparkles } from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import { navigate } from "@/core/router";
import {
  Badge,
  Button,
  Checkbox,
  Field,
  Input,
  Page,
  PageHeader,
  Panel,
  Table,
  Tag,
  Textarea,
  toast,
} from "@/ui";
import {
  Advanced,
  CreditHint,
  GenerationPanel,
  RunBar,
  Workbench,
  chargeNote,
  refreshCredits,
  splitList,
  useGeneration,
  useSessionState,
} from "./shared";
import s from "./create.module.css";

interface BgmCurvePhase {
  phase: string;
  timeWindow: string;
  emotion: string;
  targetBpm: number;
  mixAdvice: string;
}

interface BgmTrack {
  id: string;
  name: string;
  category: string;
  durationSeconds: number;
  bpm?: number;
  streamUrl: string;
}

interface BgmResult {
  dominantMood: string;
  recommendedBpm: string;
  cuePointSummary: string;
  emotionCurve: BgmCurvePhase[];
  matchedTracks: BgmTrack[];
  chargedPoints?: number;
  billingMode?: string;
  engineNotice?: string;
}

interface BgmDraft {
  script: string;
  tags: string;
  sceneType: string;
  byok: boolean;
}

const PRESET_TAGS = ["古风悬疑", "拔刀爆发", "强卡点", "温暖悲伤", "轻松甜宠", "爽点反转"];

function BpmCurveChart({ phases }: { phases: BgmCurvePhase[] }) {
  if (!phases.length) return null;
  const maxBpm = Math.max(160, ...phases.map((p) => p.targetBpm || 80));
  const minBpm = Math.min(60, ...phases.map((p) => p.targetBpm || 80));
  const span = Math.max(20, maxBpm - minBpm);
  const W = 480;
  const H = 84;
  const padX = 28;
  const padY = 16;

  const pts = phases.map((p, idx) => {
    const x = phases.length === 1 ? W / 2 : padX + (idx / (phases.length - 1)) * (W - padX * 2);
    const y = H - padY - ((p.targetBpm - minBpm) / span) * (H - padY * 2);
    return { x, y, phase: p };
  });
  const polyline = pts.map((pt) => `${pt.x.toFixed(1)},${pt.y.toFixed(1)}`).join(" ");
  const area = `${padX},${H - padY} ${polyline} ${pts[pts.length - 1].x.toFixed(1)},${H - padY}`;

  return (
    <div className={s.sparkWrap}>
      <svg viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" aria-label="情绪与 BPM 曲线">
        <polygon points={area} fill="var(--accent-soft)" />
        <polyline points={polyline} fill="none" stroke="var(--accent)" strokeWidth="2.5" strokeLinejoin="round" />
        {pts.map((pt, i) => (
          <g key={i}>
            <circle cx={pt.x} cy={pt.y} r="4" fill="var(--accent)" stroke="var(--surface)" strokeWidth="1.5" />
            <text
              x={pt.x}
              y={Math.max(11, pt.y - 8)}
              textAnchor="middle"
              fontSize="10"
              fill="var(--text-2)"
              fontFamily="var(--font-mono)"
            >
              {pt.phase.targetBpm}
            </text>
          </g>
        ))}
      </svg>
    </div>
  );
}

export default function BgmRecommender({ tool }: ToolPageProps) {
  const [draft, setDraft] = useSessionState<BgmDraft>("bgm:draft", {
    script: "破庙外雷声低沉，玄冥长老一步步逼近，林风握紧断魂刀屏住呼吸，下一秒刀光乍现激烈交锋！",
    tags: "古风悬疑, 拔刀爆发, 强卡点",
    sceneType: "",
    byok: false,
  });

  const gen = useGeneration<BgmResult>("bgm");
  const audioContainerRef = useRef<HTMLDivElement | null>(null);

  // 卸载时停止页面中所有正在试听的 audio 元素
  useEffect(() => {
    const host = audioContainerRef.current;
    return () => {
      if (!host) return;
      host.querySelectorAll("audio").forEach((el) => {
        el.pause();
        el.removeAttribute("src");
        el.load();
      });
    };
  }, []);

  const patch = (p: Partial<BgmDraft>) => setDraft((prev) => ({ ...prev, ...p }));

  const toggleTag = (tag: string) => {
    const current = splitList(draft.tags);
    const exists = current.includes(tag);
    const next = exists ? current.filter((t) => t !== tag) : [...current, tag];
    patch({ tags: next.join(", ") });
  };

  const handleAnalyze = async () => {
    if (!draft.script.trim()) {
      toast.warning("请先粘贴剧本片段或情绪描述");
      return;
    }
    const res = await gen.run(() =>
      api.post<BgmResult>("/api/v1/creation/bgm-recommend", {
        scriptExcerpt: draft.script,
        moodTags: splitList(draft.tags),
        sceneType: draft.sceneType.trim(),
        byok: draft.byok,
      })
    );
    if (res) {
      refreshCredits();
      const note = chargeNote(res);
      toast.success(`已匹配 ${res.matchedTracks?.length || 0} 首曲库配乐${note ? ` · ${note}` : ""}`);
    }
  };

  const activeTags = splitList(draft.tags);
  const r = gen.result;

  const handleOpenViralMusicChart = () => {
    try {
      window.sessionStorage.setItem("huahua_drama_intel_tab", "music");
    } catch {
      /* ignore */
    }
    window.dispatchEvent(new CustomEvent("huahua:drama-intel:tab", { detail: { tab: "music" } }));
    navigate("overseas-drama-ranking", { sub: { tab: "music" } });
  };

  return (
    <Page className={s.cq}>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="分析剧情情绪起伏与目标 BPM 曲线，给出卡点切入方案并匹配曲库可试听配乐"
        actions={
          <Button variant="soft" icon={<Flame />} onClick={handleOpenViralMusicChart}>
            国内外爆款短剧音乐榜
          </Button>
        }
      />

      <Workbench
        input={
          <Panel
            title="剧本情绪输入"
            icon={<Music />}
            footer={
              <RunBar hint={<CreditHint scene={tool.creditScene || "llm_prompt"} />}>
                <Button variant="primary" icon={<Sparkles />} loading={gen.running} onClick={handleAnalyze}>
                  分析情绪并匹配曲库
                </Button>
              </RunBar>
            }
          >
            <div className={s.formCol}>
              <Field label="剧本片段或情绪描述" required>
                <Textarea
                  rows={6}
                  value={draft.script}
                  onChange={(e) => patch({ script: e.target.value })}
                  placeholder="粘贴剧情段落、场景氛围或情绪反转节点…"
                />
              </Field>

              <Field label="情绪标签" hint="多个标签用逗号分隔，或点击下方快捷标签">
                <Input
                  value={draft.tags}
                  onChange={(e) => patch({ tags: e.target.value })}
                  placeholder="如：古风悬疑, 拔刀爆发, 强卡点"
                />
              </Field>

              <div className={s.chips}>
                {PRESET_TAGS.map((tag) => (
                  <Tag key={tag} active={activeTags.includes(tag)} onClick={() => toggleTag(tag)}>
                    {tag}
                  </Tag>
                ))}
              </div>

              <Advanced>
                <Field label="场景类型（可选）">
                  <Input
                    value={draft.sceneType}
                    onChange={(e) => patch({ sceneType: e.target.value })}
                    placeholder="例如：短剧高潮打斗 / 悬疑铺垫"
                  />
                </Field>
                <Checkbox
                  label="本机自备凭据（BYOK 零扣分）"
                  checked={draft.byok}
                  onChange={(v) => patch({ byok: v })}
                />
              </Advanced>
            </div>
          </Panel>
        }
        output={
          <div ref={audioContainerRef} className={s.benchOutput}>
            <GenerationPanel
              title="情绪曲线与 BPM 方案"
              icon={<Activity />}
              subtitle={
                r
                  ? `主导情绪：${r.dominantMood} · 推荐 ${r.recommendedBpm}${chargeNote(r) ? ` · ${chargeNote(r)}` : ""}`
                  : undefined
              }
              status={gen.status}
              hasResult={Boolean(r)}
              error={gen.error}
              startedAt={gen.startedAt}
              runningLabel="正在分析情绪曲线并匹配配乐曲库…"
              emptyTitle="配乐方案会显示在这里"
              emptyDescription="在左侧输入剧本片段并点击「分析情绪并匹配曲库」"
              onRegenerate={handleAnalyze}
            >
              {r && (
                <div className="hh-col hh-gap-4">
                  <div className={s.summary}>
                    <Music />
                    <div className="hh-col hh-gap-1">
                      <div className="hh-row-wrap">
                        <span className="hh-strong">主导情绪：{r.dominantMood}</span>
                        <Badge tone="accent">{r.recommendedBpm}</Badge>
                      </div>
                      <span className="hh-small hh-muted">{r.cuePointSummary}</span>
                    </div>
                  </div>

                  <BpmCurveChart phases={r.emotionCurve || []} />

                  <Table<BgmCurvePhase>
                    compact
                    data={r.emotionCurve || []}
                    rowKey={(c, idx) => `${c.phase}-${idx}`}
                    columns={[
                      { key: "phase", title: "段落阶段", width: 110, render: (c) => <span className="hh-strong">{c.phase}</span> },
                      {
                        key: "timeWindow",
                        title: "时间窗建议",
                        width: 110,
                        render: (c) => <span className={s.code}>{c.timeWindow}</span>,
                      },
                      { key: "emotion", title: "情绪张力", width: 110 },
                      {
                        key: "targetBpm",
                        title: "目标 BPM",
                        width: 96,
                        numeric: true,
                        render: (c) => `${c.targetBpm} BPM`,
                      },
                      { key: "mixAdvice", title: "混音与切入建议", className: s.textCell },
                    ]}
                  />
                </div>
              )}
            </GenerationPanel>

            {r && (r.matchedTracks || []).length > 0 && (
              <Panel title="曲库匹配推荐曲目" icon={<Headphones />} subtitle="点击播放器直接试听">
                <div className={s.resultGrid}>
                  {r.matchedTracks.map((t) => (
                    <div key={t.id} className={s.resultCard}>
                      <div className={s.resultHead}>
                        <span className={s.resultTitle} title={t.name}>
                          {t.name}
                        </span>
                        <Badge tone="info">{t.category}</Badge>
                      </div>
                      <div className={s.resultMeta}>
                        时长 {t.durationSeconds}s {t.bpm ? `· ${t.bpm} BPM` : ""}
                      </div>
                      <audio
                        controls
                        preload="none"
                        src={authMediaUrl(t.streamUrl)}
                        style={{ width: "100%", height: 34, marginTop: 4 }}
                      />
                    </div>
                  ))}
                </div>
              </Panel>
            )}
          </div>
        }
      />
    </Page>
  );
}
