import { useEffect, useRef, useState } from "react";
import {
  Activity,
  BookOpen,
  Copy,
  Download,
  Flame,
  Headphones,
  Music,
  Package,
  Send,
  Sparkles,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, downloadFile, errMsg } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import { isInDesktopShell, postDesktopShellMessage } from "@/core/desktop";
import { navigate } from "@/core/router";
import {
  Badge,
  Button,
  Checkbox,
  Dialog,
  Field,
  Input,
  Page,
  PageHeader,
  Panel,
  PathPicker,
  Segmented,
  Select,
  Table,
  Tag,
  Textarea,
  toast,
} from "@/ui";
import {
  Advanced,
  CopyIconButton,
  GenerationPanel,
  RunBar,
  Workbench,
  copyWithToast,
  splitList,
  useGeneration,
  useSessionState,
} from "./shared";
import s from "./create.module.css";

interface BgmResourceEntry {
  id: string;
  name: string;
  relativePath: string;
  summary?: string;
}

interface BgmLibraryInfo {
  available: boolean;
  rootDir: string;
  fileCount: number;
  themes: BgmResourceEntry[];
  storyBeats: BgmResourceEntry[];
  references: BgmResourceEntry[];
  durationPresets: string[];
}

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
  streamV2Url?: string;
}

interface BgmResult {
  dominantMood: string;
  recommendedBpm: string;
  cuePointSummary: string;
  emotionCurve: BgmCurvePhase[];
  matchedTracks: BgmTrack[];
  themeMatched?: string;
  storyBeatMatched?: string;
  musicElements?: string;
  jianyingKeywords?: string[];
  aigeiKeywords?: string[];
  skillInvocation?: string;
  engineNotice?: string;
}

interface BgmDraft {
  script: string;
  tags: string;
  theme: string;
  storyBeat: string;
  durationLabel: string;
  sceneType: string;
  includeTiming: boolean;
  fullEpisode: boolean;
  sendSite: string;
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
            <text x={pt.x} y={Math.max(11, pt.y - 8)} textAnchor="middle" fontSize="10" fill="var(--text-2)" fontFamily="var(--font-mono)">
              {pt.phase.targetBpm}
            </text>
          </g>
        ))}
      </svg>
    </div>
  );
}

export default function BgmRecommender({ tool }: ToolPageProps) {
  const inShell = isInDesktopShell();
  const [lib, setLib] = useState<BgmLibraryInfo | null>(null);
  const [outputTab, setOutputTab] = useState<"plan" | "skill">("plan");
  const [installOpen, setInstallOpen] = useState(false);
  const [installPlatforms, setInstallPlatforms] = useState<string[]>(["claude", "codex", "yingce"]);
  const [customInstallDir, setCustomInstallDir] = useState("");
  const [zipSavePath, setZipSavePath] = useState("");
  const [installing, setInstalling] = useState(false);
  const [exportingZip, setExportingZip] = useState(false);

  const [draft, setDraft] = useSessionState<BgmDraft>("bgm:draft", {
    script: "破庙外雷声低沉，玄冥长老一步步逼近，林风握紧断魂刀屏住呼吸，下一秒刀光乍现激烈交锋！",
    tags: "古风悬疑, 拔刀爆发, 强卡点",
    theme: "自动判断（推荐）",
    storyBeat: "自动识别（推荐）",
    durationLabel: "按剧本时间自动判断",
    sceneType: "",
    includeTiming: true,
    fullEpisode: true,
    sendSite: "豆包",
  });

  const gen = useGeneration<BgmResult>("bgm");
  const audioContainerRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    api
      .get<BgmLibraryInfo>("/api/v1/creation/skills/bgm/library", {
        skipAuthPrompt: true,
        skipLicensePrompt: true,
      })
      .then((res) => setLib(res))
      .catch(() => setLib(null));
  }, []);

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
    const next = current.includes(tag) ? current.filter((t) => t !== tag) : [...current, tag];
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
        theme: draft.theme,
        storyBeat: draft.storyBeat,
        durationLabel: draft.durationLabel,
        sceneType: draft.sceneType.trim(),
        fullEpisode: draft.fullEpisode,
        singleClipOnly: !draft.fullEpisode,
        omitTiming: !draft.includeTiming,
      })
    );
    if (res) {
      toast.success(`已匹配题材「${res.themeMatched || "自动"}」与 ${res.matchedTracks?.length || 0} 首真实曲库配乐`);
    }
  };

  const handleSendToMangaHost = (text: string) => {
    if (!text.trim()) return;
    if (inShell) {
      postDesktopShellMessage({
        type: "open_manga_assistant",
        action: "open_manga_assistant",
        mode: "window",
        site: draft.sendSite,
        prompt: text,
      });
      toast.success(`已将完整 BGM Skill 调用词送入「${draft.sendSite}」双栏宿主`);
      return;
    }
    void copyWithToast(text, `已复制 BGM 调用词，请粘贴到「${draft.sendSite}」`);
  };

  const handleExportZip = async () => {
    setExportingZip(true);
    try {
      if (zipSavePath.trim()) {
        const res = await api.post<{ savedPath?: string; fileCount?: number }>("/api/v1/creation/skills/export-zip", {
          skill: "bgm",
          savePath: zipSavePath.trim(),
        });
        toast.success(`已导出 BGM Skill ZIP（${res.fileCount || 38} 文件）：${res.savedPath || zipSavePath}`);
      } else {
        await downloadFile("/api/v1/creation/skills/export-zip?skill=bgm", "script-bgm-recommender-skill.zip");
        toast.success("已下载标准 BGM Skill ZIP 包（38 文件）");
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setExportingZip(false);
    }
  };

  const handleInstallSkill = async () => {
    if (installPlatforms.length === 0 && !customInstallDir.trim()) {
      toast.warning("请至少选择一个本地 AI 平台或指定自定义目录");
      return;
    }
    setInstalling(true);
    try {
      const res = await api.post<{ fileCount?: number; installedTargets?: string[] }>(
        "/api/v1/creation/skills/install",
        {
          skill: "bgm",
          platforms: installPlatforms,
          customTargetDir: customInstallDir.trim() || undefined,
        }
      );
      toast.success(`已安装 ${res.fileCount || 38} 个 BGM Skill 规则文件至 ${(res.installedTargets || []).length} 个目录`);
      setInstallOpen(false);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setInstalling(false);
    }
  };

  const toggleInstallPlat = (id: string) => {
    setInstallPlatforms((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]));
  };

  const handleOpenViralMusicChart = () => {
    try {
      window.sessionStorage.setItem("huahua_drama_intel_tab", "music");
    } catch {
      /* ignore */
    }
    window.dispatchEvent(new CustomEvent("huahua:drama-intel:tab", { detail: { tab: "music" } }));
    navigate("overseas-drama-ranking", { sub: { tab: "music" } });
  };

  const activeTags = splitList(draft.tags);
  const r = gen.result;

  const themeOptions = [
    { value: "自动判断（推荐）", label: "自动判断题材（推荐）" },
    ...(lib?.themes || []).map((t) => ({ value: t.name, label: t.name })),
  ];
  const beatOptions = [
    { value: "自动识别（推荐）", label: "自动识别剧情节点（推荐）" },
    ...(lib?.storyBeats || []).map((b) => ({ value: b.name, label: b.name })),
  ];

  return (
    <Page className={s.cq}>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="直连本地 38 文件剧本情绪配乐 Skill 规则库（16 大题材 + 7 大剧情节点 + 剪映/爱给网搜词），联动 26,942+ 真实音效曲库试听，支持导出标准 Skill ZIP 与一键安装"
        badge={
          <Badge tone={lib?.available ? "success" : "accent"} icon={<BookOpen size={13} />}>
            {lib?.available ? `真实规则库 ${lib.fileCount} 文件 · 16 题材` : "剧本情绪 BGM 引擎"}
          </Badge>
        }
        actions={
          <>
            <Button variant="soft" icon={<Flame size={14} />} onClick={handleOpenViralMusicChart}>
              国内外爆款音乐榜
            </Button>
            <Button icon={<Download size={14} />} loading={exportingZip} onClick={() => void handleExportZip()}>
              导出 Skill ZIP
            </Button>
            <Button icon={<Package size={14} />} onClick={() => setInstallOpen(true)}>
              安装到 Claude / Codex / WorkBuddy
            </Button>
          </>
        }
      />

      <Workbench
        input={
          <Panel
            title="剧本情绪、题材与剧情节点配置"
            icon={<Music />}
            footer={
              <RunBar hint={<Badge tone="success">本地 38 文件规则库 · 0 积分</Badge>}>
                <Button variant="primary" icon={<Sparkles size={14} />} loading={gen.running} onClick={handleAnalyze}>
                  分析配乐方案并生成 Skill 调用词
                </Button>
              </RunBar>
            }
          >
            <div className={s.formCol}>
              <Field label="剧本 / 分镜 / 剧情简介" required>
                <Textarea
                  rows={6}
                  value={draft.script}
                  onChange={(e) => patch({ script: e.target.value })}
                  placeholder="粘贴剧情段落、场次描述或情绪反转节点…"
                />
              </Field>

              <div className={s.formRow}>
                <Field label="题材专项库（16 题材）">
                  <Select value={draft.theme} onChange={(e) => patch({ theme: e.target.value })} options={themeOptions} />
                </Field>
                <Field label="剧情节点（7 节点）">
                  <Select value={draft.storyBeat} onChange={(e) => patch({ storyBeat: e.target.value })} options={beatOptions} />
                </Field>
              </div>

              <Field label="参考时长">
                <Select
                  value={draft.durationLabel}
                  onChange={(e) => patch({ durationLabel: e.target.value })}
                  options={(lib?.durationPresets || ["按剧本时间自动判断", "约 15 秒", "约 30 秒", "约 60 秒", "约 90 秒"]).map((d) => ({
                    value: d,
                    label: d,
                  }))}
                />
              </Field>

              <Field label="补充情绪标签">
                <Input value={draft.tags} onChange={(e) => patch({ tags: e.target.value })} placeholder="如：古风悬疑, 拔刀爆发, 强卡点" />
              </Field>

              <div className={s.chips}>
                {PRESET_TAGS.map((tag) => (
                  <Tag key={tag} active={activeTags.includes(tag)} onClick={() => toggleTag(tag)}>
                    {tag}
                  </Tag>
                ))}
              </div>

              <Advanced title="时间锚点、分场选项与直发平台">
                <Checkbox label="输出 BGM 进入、变化、高潮和退出时间锚点" checked={draft.includeTiming} onChange={(v) => patch({ includeTiming: v })} />
                <Checkbox label="按完整剧本自动分场与分阶段" checked={draft.fullEpisode} onChange={(v) => patch({ fullEpisode: v })} />
                <Field label="直发 AI 平台">
                  <Select
                    value={draft.sendSite}
                    onChange={(e) => patch({ sendSite: e.target.value })}
                    options={["豆包", "DeepSeek", "Kimi", "通义千问", "Gemini", "ChatGPT"].map((x) => ({ value: x, label: x }))}
                  />
                </Field>
              </Advanced>
            </div>
          </Panel>
        }
        output={
          <div ref={audioContainerRef} className={s.benchOutput}>
            <GenerationPanel
              title="情绪曲线、平台搜词与完整 BGM Skill 调用词"
              icon={<Activity />}
              subtitle={r ? `${r.themeMatched || ""} · ${r.storyBeatMatched || ""} · ${r.recommendedBpm}` : undefined}
              status={gen.status}
              hasResult={Boolean(r)}
              error={gen.error}
              startedAt={gen.startedAt}
              runningLabel="正在解析 38 文件 BGM 规则库并匹配本地真实曲库…"
              emptyTitle="BGM 配乐方案会显示在这里"
              emptyDescription="在左侧输入剧本后点击分析，自动给出剪映/爱给网搜词、情绪曲线与完整 Skill 调用词"
              onRegenerate={handleAnalyze}
              actions={
                r && (
                  <>
                    <Segmented
                      size="md"
                      value={outputTab}
                      onChange={setOutputTab}
                      items={[
                        { value: "plan", label: "情绪与搜词方案" },
                        { value: "skill", label: "完整 Skill 调用词" },
                      ]}
                    />
                    {r.skillInvocation && (
                      <Button size="sm" variant="primary" icon={<Send size={13} />} onClick={() => handleSendToMangaHost(r.skillInvocation || "")}>
                        放入 {draft.sendSite}
                      </Button>
                    )}
                    {r.skillInvocation && (
                      <Button size="sm" icon={<Copy size={13} />} onClick={() => void copyWithToast(r.skillInvocation || "", "已复制完整 BGM Skill 调用词")}>
                        复制调用词
                      </Button>
                    )}
                  </>
                )
              }
            >
              {r &&
                (outputTab === "skill" ? (
                  <div className={s.resultCard}>
                    <div className={s.resultHead}>
                      <span className={s.resultTitle}>内置完整 BGM Skill 调用词（外部 AI 无需部署 Skill）</span>
                      <div className={s.resultActions}>
                        <CopyIconButton text={r.skillInvocation || ""} label="复制完整调用词" />
                      </div>
                    </div>
                    <pre className={s.prompt} style={{ maxHeight: 540 }}>
                      {r.skillInvocation}
                    </pre>
                  </div>
                ) : (
                  <div className="hh-col hh-gap-4">
                    <div className={s.summary}>
                      <Music />
                      <div className="hh-col hh-gap-1">
                        <div className="hh-row-wrap">
                          <span className="hh-strong">{r.dominantMood}</span>
                          <Badge tone="accent">{r.recommendedBpm}</Badge>
                          {r.themeMatched && <Badge tone="info">{r.themeMatched}</Badge>}
                          {r.storyBeatMatched && <Badge tone="success">{r.storyBeatMatched}</Badge>}
                        </div>
                        <span className="hh-small hh-muted">{r.cuePointSummary}</span>
                        {r.musicElements && <span className="hh-xs hh-subtle">配器与音乐元素：{r.musicElements}</span>}
                      </div>
                    </div>

                    {/* 剪映 / 爱给网可复制搜词 */}
                    {((r.jianyingKeywords && r.jianyingKeywords.length > 0) || (r.aigeiKeywords && r.aigeiKeywords.length > 0)) && (
                      <div className={s.formRow}>
                        <div className={s.resultCard}>
                          <div className="hh-strong hh-small">剪映推荐搜索词（点击即复制）</div>
                          <div className={s.chips}>
                            {(r.jianyingKeywords || []).map((kw) => (
                              <Tag key={kw} onClick={() => void copyWithToast(kw, `已复制剪映搜词：${kw}`)}>
                                {kw}
                              </Tag>
                            ))}
                          </div>
                        </div>
                        <div className={s.resultCard}>
                          <div className="hh-strong hh-small">爱给网推荐搜索词（点击即复制）</div>
                          <div className={s.chips}>
                            {(r.aigeiKeywords || []).map((kw) => (
                              <Tag key={kw} onClick={() => void copyWithToast(kw, `已复制爱给网搜词：${kw}`)}>
                                {kw}
                              </Tag>
                            ))}
                          </div>
                        </div>
                      </div>
                    )}

                    <BpmCurveChart phases={r.emotionCurve || []} />

                    <Table<BgmCurvePhase>
                      compact
                      data={r.emotionCurve || []}
                      rowKey={(c, idx) => `${c.phase}-${idx}`}
                      columns={[
                        { key: "phase", title: "段落阶段", width: 110, render: (c) => <span className="hh-strong">{c.phase}</span> },
                        { key: "timeWindow", title: "时间窗", width: 110, render: (c) => <span className={s.code}>{c.timeWindow}</span> },
                        { key: "emotion", title: "情绪张力", width: 130 },
                        { key: "targetBpm", title: "BPM", width: 84, numeric: true, render: (c) => `${c.targetBpm}` },
                        { key: "mixAdvice", title: "混音与切入建议", className: s.textCell },
                      ]}
                    />
                  </div>
                ))}
            </GenerationPanel>

            {r && (r.matchedTracks || []).length > 0 && (
              <Panel title="真实本地音效库匹配曲目" icon={<Headphones />} subtitle="直连本地真实音频库（HTTP 206 流试听）">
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
                        src={authMediaUrl(t.streamV2Url || t.streamUrl)}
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

      <Dialog
        open={installOpen}
        onClose={() => setInstallOpen(false)}
        title="安装 / 导出剧本 BGM 推荐 Skill（完整 38 文件）"
        description="一键将 script-bgm-recommender Skill 安装到本机 Claude / Codex / WorkBuddy / OpenClaw，或导出通用 ZIP 包"
        size="md"
        footer={
          <>
            <Button onClick={() => setInstallOpen(false)}>取消</Button>
            <Button icon={<Download size={14} />} loading={exportingZip} onClick={() => void handleExportZip()}>
              导出标准 ZIP
            </Button>
            <Button variant="primary" icon={<Package size={14} />} loading={installing} onClick={() => void handleInstallSkill()}>
              立即安装到本地平台
            </Button>
          </>
        }
      >
        <div className={s.formCol}>
          <Field label="选择目标平台">
            <div className="hh-col hh-gap-2">
              <Checkbox label="Claude Code (%USERPROFILE%\.claude\skills\script-bgm-recommender)" checked={installPlatforms.includes("claude")} onChange={() => toggleInstallPlat("claude")} />
              <Checkbox label="Codex / ChatGPT 桌面 (%USERPROFILE%\.agents\skills\script-bgm-recommender)" checked={installPlatforms.includes("codex")} onChange={() => toggleInstallPlat("codex")} />
              <Checkbox label="WorkBuddy (%USERPROFILE%\.workbuddy\skills\script-bgm-recommender)" checked={installPlatforms.includes("yingce")} onChange={() => toggleInstallPlat("yingce")} />
              <Checkbox label="OpenClaw (%USERPROFILE%\.openclaw\skills\script-bgm-recommender)" checked={installPlatforms.includes("openclaw")} onChange={() => toggleInstallPlat("openclaw")} />
            </div>
          </Field>
          <Field label="自定义 Skill 目录（可选）">
            <PathPicker mode="folder" value={customInstallDir} onChange={setCustomInstallDir} title="选择自定义 Skill 安装目录" />
          </Field>
          <Field label="导出 ZIP 保存路径（留空则直接下载）">
            <PathPicker
              mode="save"
              value={zipSavePath}
              onChange={setZipSavePath}
              defaultFileName="script-bgm-recommender-skill.zip"
              filters={[{ name: "Skill 压缩包", extensions: ["zip"] }]}
              title="选择 BGM Skill ZIP 保存位置"
            />
          </Field>
        </div>
      </Dialog>
    </Page>
  );
}
