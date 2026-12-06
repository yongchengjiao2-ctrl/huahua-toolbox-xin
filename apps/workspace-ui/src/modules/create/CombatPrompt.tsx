import { useEffect, useState } from "react";
import {
  BookOpen,
  Copy,
  Download,
  Package,
  Send,
  Sparkles,
  Swords,
  Waypoints,
  Zap,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, downloadFile, errMsg } from "@/core/api";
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
  downloadText,
  safeName,
  splitList,
  useGeneration,
  useSessionState,
} from "./shared";
import s from "./create.module.css";

interface SkillResourceEntry {
  id: string;
  name: string;
  category: string;
  relativePath: string;
  sizeBytes: number;
  summary?: string;
}

interface CombatLibraryInfo {
  available: boolean;
  rootDir: string;
  fileCount: number;
  totalBytes: number;
  hasSd05Skill: boolean;
  styles: Array<{ value: string; label: string }>;
  techniques: SkillResourceEntry[];
  coreDocs: SkillResourceEntry[];
  visualStyles: string[];
  durationPresets: string[];
  cameraPresets: string[];
  rhythmPresets: string[];
}

interface CombatSegment {
  index: number;
  title: string;
  startSec: number;
  endSec: number;
  durationSec: number;
  timeRangeLabel: string;
  turningPoint: string;
  prevAnchor?: string;
  nextAnchor?: string;
  cameraWork?: string;
  strikePhysics?: string;
  environmentVfx?: string;
  fullPrompt: string;
}

interface CombatResult {
  overview: string;
  styleLabel?: string;
  totalSec?: number;
  segmentCount: number;
  maxSegmentUsed: number;
  segments: CombatSegment[];
  combinedMarkdown: string;
  matchedTechnique?: string;
  matchedTechniqueFile?: string;
  techniqueExcerpt?: string;
  skillInvocation?: string;
  engineNotice?: string;
}

const DEFAULT_STORY =
  "暴风雪破庙中，林风拔出断魂长刀横挡玄冥长老的幽冥双掌，火星与积雪炸开；林风被震退撞裂石柱嘴角溢血，随即单手撑柱借力旋身跃起，与掠入庙门的沈青衣双剑合璧破开寒霜气浪，一剑劈碎玄冥长老护体黑盾将其逼退至庙门边缘。";

interface CombatDraft {
  style: string;
  techniqueFile: string;
  visualStyle: string;
  durationMode: string;
  cameraPreset: string;
  rhythmPreset: string;
  env: string;
  totalSec: string;
  materials: string;
  story: string;
  includeSound: boolean;
  includeNegative: boolean;
  sendSite: string;
}

export default function CombatPrompt({ tool }: ToolPageProps) {
  const inShell = isInDesktopShell();
  const [lib, setLib] = useState<CombatLibraryInfo | null>(null);
  const [outputTab, setOutputTab] = useState<"segments" | "skill">("segments");
  const [installOpen, setInstallOpen] = useState(false);
  const [installPlatforms, setInstallPlatforms] = useState<string[]>(["claude", "codex", "yingce"]);
  const [customInstallDir, setCustomInstallDir] = useState("");
  const [zipSavePath, setZipSavePath] = useState("");
  const [installing, setInstalling] = useState(false);
  const [exportingZip, setExportingZip] = useState(false);

  const [draft, setDraft] = useSessionState<CombatDraft>("combat:draft", {
    style: "wuxia_sword",
    techniqueFile: "auto",
    visualStyle: "日式动漫电影感",
    durationMode: "按剧情自动拆分（每段≤15秒）",
    cameraPreset: "自动匹配运镜",
    rhythmPreset: "标准起承转合",
    env: "风雪古刹青石庭院",
    totalSec: "36",
    materials: "char_linfeng, scene_temple",
    story: DEFAULT_STORY,
    includeSound: true,
    includeNegative: true,
    sendSite: "豆包",
  });

  const gen = useGeneration<CombatResult>("combat");
  const [pushing, setPushing] = useState(false);

  useEffect(() => {
    api
      .get<CombatLibraryInfo>("/api/v1/creation/skills/combat/library", {
        skipAuthPrompt: true,
        skipLicensePrompt: true,
      })
      .then((res) => setLib(res))
      .catch(() => setLib(null));
  }, []);

  const patch = (p: Partial<CombatDraft>) => setDraft((prev) => ({ ...prev, ...p }));

  const handleGenerate = async () => {
    if (!draft.story.trim()) {
      toast.warning("请先输入原剧情打斗段落");
      return;
    }
    const materials = splitList(draft.materials).map((name) => ({
      name,
      usage: "角色与场景一致性视觉参考",
      mediaType: "image",
    }));
    const res = await gen.run(() =>
      api.post<CombatResult>("/api/v1/creation/combat-prompt", {
        storyText: draft.story,
        style: draft.style,
        techniqueFile: draft.techniqueFile,
        visualStyle: draft.visualStyle,
        durationMode: draft.durationMode,
        cameraPreset: draft.cameraPreset,
        rhythmPreset: draft.rhythmPreset,
        environment: draft.env,
        targetTotalSec: Math.max(6, Math.min(180, Number(draft.totalSec || 36))),
        maxSegmentSec: 15,
        materials,
        excludeSound: !draft.includeSound,
        excludeNegative: !draft.includeNegative,
      })
    );
    if (res) {
      toast.success(
        `已生成 ${res.segmentCount} 段连续打戏分镜（最大单段 ${res.maxSegmentUsed}s ≤ 15s）${
          res.matchedTechnique ? ` · 联动：${res.matchedTechnique}` : ""
        }`
      );
    }
  };

  const handlePushCanvas = async () => {
    const segments = gen.result?.segments;
    if (!segments?.length) return;
    setPushing(true);
    try {
      const res = await api.post<{ addedNodeIds: string[] }>("/api/v1/creation/combat-prompt/push-canvas", {
        roomId: "room-main-studio",
        segments,
      });
      toast.success(`已推送 ${res.addedNodeIds?.length || segments.length} 个连续分镜节点至协作画布`);
      navigate("yingce-collab-canvas");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setPushing(false);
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
      toast.success(`已发送到双栏 AI 漫剧宿主（${draft.sendSite}）并准备自动注入输入框`);
      return;
    }
    void copyWithToast(text, `已复制调用词，请粘贴到「${draft.sendSite}」`);
  };

  const handleExportZip = async () => {
    setExportingZip(true);
    try {
      if (zipSavePath.trim()) {
        const res = await api.post<{ savedPath?: string; fileCount?: number }>("/api/v1/creation/skills/export-zip", {
          skill: "combat",
          savePath: zipSavePath.trim(),
        });
        toast.success(`已导出标准打戏 Skill ZIP（${res.fileCount || 27} 文件）：${res.savedPath || zipSavePath}`);
      } else {
        await downloadFile("/api/v1/creation/skills/export-zip?skill=combat", "seedance-combat-prompt-skill.zip");
        toast.success("已下载标准打戏 Skill ZIP 包（27 文件）");
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setExportingZip(false);
    }
  };

  const handleInstallSkill = async () => {
    if (installPlatforms.length === 0 && !customInstallDir.trim()) {
      toast.warning("请至少选择一个本地 AI 平台或指定自定义安装目录");
      return;
    }
    setInstalling(true);
    try {
      const res = await api.post<{ fileCount?: number; installedTargets?: string[] }>(
        "/api/v1/creation/skills/install",
        {
          skill: "combat",
          platforms: installPlatforms,
          customTargetDir: customInstallDir.trim() || undefined,
        }
      );
      toast.success(`已安装 ${res.fileCount || 27} 个武学 Skill 文件至 ${(res.installedTargets || []).length} 个目录`);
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

  const r = gen.result;
  const styleOptions = lib?.styles?.length
    ? lib.styles
    : [
        { value: "wuxia_sword", label: "武侠刀剑冷兵器对决" },
        { value: "modern_mma", label: "现代近身格斗 (拳击/MMA)" },
        { value: "super_chase", label: "高能超凡追逐与特效战斗" },
        { value: "gun_tactical", label: "战术枪战与掩体对抗 (CQB/实弹火拼)" },
      ];

  const techOptions = [
    { value: "auto", label: "自动按剧情关键词匹配专项资料（推荐）" },
    ...(lib?.techniques || []).map((t) => ({
      value: t.relativePath,
      label: `${t.category === "sd05" ? "★ " : t.category === "weapon" ? "⚔ " : "🥊 "}${t.name}`,
    })),
  ];

  return (
    <Page className={s.cq}>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="直连本地 27 文件 Seedance 2.0 真实武学/兵器/SD-05 资料库（含已修复战术枪战分类），自由组合动作/运镜/节奏，支持导出标准 Skill ZIP 与一键安装至 Claude/Codex/影策"
        badge={
          <Badge tone={lib?.available ? "success" : "accent"} icon={<BookOpen size={13} />}>
            {lib?.available ? `真实武学库 ${lib.fileCount} 文件 · 单段 ≤ 15s` : "单段 ≤ 15s 连续衔接"}
          </Badge>
        }
        actions={
          <>
            <Button icon={<Download size={14} />} loading={exportingZip} onClick={() => void handleExportZip()}>
              导出标准 Skill ZIP
            </Button>
            <Button variant="soft" icon={<Package size={14} />} onClick={() => setInstallOpen(true)}>
              一键安装到 Claude / Codex / 影策
            </Button>
          </>
        }
      />

      <Workbench
        input={
          <Panel
            title="剧情、武学专项与运镜节奏自由组合"
            icon={<Swords />}
            footer={
              <RunBar hint={<Badge tone="success">本地 27 文件资料库 · 0 积分</Badge>}>
                <Button variant="primary" icon={<Zap size={14} />} loading={gen.running} onClick={handleGenerate}>
                  生成连续分镜与 Skill 调用词
                </Button>
              </RunBar>
            }
          >
            <div className={s.formCol}>
              <div className={s.formRow}>
                <Field label="战斗动作流派（含战术枪战）">
                  <Select value={draft.style} onChange={(e) => patch({ style: e.target.value })} options={styleOptions} />
                </Field>
                <Field label="画面风格">
                  <Select
                    value={draft.visualStyle}
                    onChange={(e) => patch({ visualStyle: e.target.value })}
                    options={(lib?.visualStyles || ["日式动漫电影感", "国风修仙动画", "写实电影动作", "水墨武侠", "赛博朋克"]).map((v) => ({
                      value: v,
                      label: v,
                    }))}
                  />
                </Field>
              </div>

              <Field label="本地 27 文件武学 / 兵器 / SD-05 专项资料库" hint="选中后会自动嵌入真实专项招式原文，外部 AI 无需另装 Skill">
                <Select
                  value={draft.techniqueFile}
                  onChange={(e) => patch({ techniqueFile: e.target.value })}
                  options={techOptions}
                />
              </Field>

              <div className={s.formRow}>
                <Field label="运镜调度偏好">
                  <Select
                    value={draft.cameraPreset}
                    onChange={(e) => patch({ cameraPreset: e.target.value })}
                    options={(lib?.cameraPresets || ["自动匹配运镜", "贴身手持跟拍", "低角度仰拍压迫", "360°环绕交锋", "过肩轴线对招"]).map((v) => ({
                      value: v,
                      label: v,
                    }))}
                  />
                </Field>
                <Field label="打斗节奏体系">
                  <Select
                    value={draft.rhythmPreset}
                    onChange={(e) => patch({ rhythmPreset: e.target.value })}
                    options={(lib?.rhythmPresets || ["标准起承转合", "15秒高密度快打（前2秒接敌）", "30秒两轮试探+终结压防链"]).map((v) => ({
                      value: v,
                      label: v,
                    }))}
                  />
                </Field>
              </div>

              <div className={s.formRow}>
                <Field label="时长拆分体系">
                  <Select
                    value={draft.durationMode}
                    onChange={(e) => patch({ durationMode: e.target.value })}
                    options={(lib?.durationPresets || ["15 秒", "30 秒（双 15 秒拼接）", "按剧情自动拆分（每段≤15秒）"]).map((v) => ({
                      value: v,
                      label: v,
                    }))}
                  />
                </Field>
                <Field label="目标总时长（秒）" hint="6 ~ 180 秒">
                  <Input
                    type="number"
                    min={6}
                    max={180}
                    value={draft.totalSec}
                    onChange={(e) => patch({ totalSec: e.target.value })}
                  />
                </Field>
              </div>

              <Field label="场景环境设定">
                <Input value={draft.env} onChange={(e) => patch({ env: e.target.value })} placeholder="例如：雨夜废弃工业仓库 / 风雪古刹青石庭院" />
              </Field>

              <Field label="参考图锚点（@material）" hint="最多 9 图 + 3 视频，多个名称用逗号分隔">
                <Input value={draft.materials} onChange={(e) => patch({ materials: e.target.value })} placeholder="例如：char_linfeng, scene_temple" />
              </Field>

              <Field label="原剧情打斗段落" required>
                <Textarea rows={6} value={draft.story} onChange={(e) => patch({ story: e.target.value })} placeholder="描述谁与谁战斗、事件顺序与结果…" />
              </Field>

              <Advanced title="音效 / 负面约束与发送目标">
                <Checkbox label="包含打击音效、呼吸与配乐节拍" checked={draft.includeSound} onChange={(v) => patch({ includeSound: v })} />
                <Checkbox label="包含负面约束与连续性自检清单" checked={draft.includeNegative} onChange={(v) => patch({ includeNegative: v })} />
                <Field label="直发 AI 平台">
                  <Select
                    value={draft.sendSite}
                    onChange={(e) => patch({ sendSite: e.target.value })}
                    options={["豆包", "DeepSeek", "Gemini", "ChatGPT", "即梦"].map((x) => ({ value: x, label: x }))}
                  />
                </Field>
              </Advanced>
            </div>
          </Panel>
        }
        output={
          <GenerationPanel
            title="连续打戏分镜 & 完整 Skill 调用词"
            icon={<Sparkles />}
            subtitle={r ? `${r.styleLabel || ""} · ${r.segmentCount} 段 · 最大单段 ${r.maxSegmentUsed}s` : undefined}
            status={gen.status}
            hasResult={Boolean(r?.segments?.length)}
            error={gen.error}
            startedAt={gen.startedAt}
            runningLabel="正在解析 27 文件武学库并拆解连续分镜…"
            emptyTitle="连续分镜与完整 Skill 调用词会显示在这里"
            emptyDescription="支持武侠刀剑、近身 MMA、超凡追逐与战术枪战，点击左侧立即生成"
            onRegenerate={handleGenerate}
            actions={
              r && (
                <>
                  <Segmented
                    size="md"
                    value={outputTab}
                    onChange={setOutputTab}
                    items={[
                      { value: "segments", label: `分镜拆解 (${r.segmentCount})` },
                      { value: "skill", label: "AI Skill 调用词" },
                    ]}
                  />
                  <Button
                    size="sm"
                    variant="primary"
                    icon={<Send size={13} />}
                    onClick={() =>
                      handleSendToMangaHost(outputTab === "skill" && r.skillInvocation ? r.skillInvocation : r.combinedMarkdown)
                    }
                  >
                    放入 {draft.sendSite}
                  </Button>
                  <Button
                    size="sm"
                    icon={<Copy size={13} />}
                    onClick={() =>
                      void copyWithToast(outputTab === "skill" && r.skillInvocation ? r.skillInvocation : r.combinedMarkdown)
                    }
                  >
                    复制
                  </Button>
                  <Button
                    size="sm"
                    icon={<Download size={13} />}
                    onClick={() =>
                      downloadText(
                        outputTab === "skill" && r.skillInvocation ? r.skillInvocation : r.combinedMarkdown,
                        `${safeName(draft.env || "combat")}_打戏分镜.md`,
                        "text/markdown;charset=utf-8"
                      )
                    }
                  >
                    导出 .md
                  </Button>
                  <Button size="sm" variant="soft" icon={<Waypoints size={13} />} loading={pushing} onClick={handlePushCanvas}>
                    推送画布
                  </Button>
                </>
              )
            }
          >
            {r && (
              <div className={s.resultList}>
                <div className={s.summary}>
                  <Sparkles />
                  <div className="hh-col hh-gap-1">
                    <span className="hh-strong">{r.overview}</span>
                    {r.matchedTechnique && (
                      <span className="hh-xs hh-muted">
                        联动专项：{r.matchedTechnique}（{r.matchedTechniqueFile}）
                      </span>
                    )}
                  </div>
                </div>

                {outputTab === "skill" ? (
                  <div className={s.resultCard}>
                    <div className={s.resultHead}>
                      <span className={s.resultTitle}>可直接发给豆包 / DeepSeek / Claude / ChatGPT 的完整 Skill 调用词</span>
                      <div className={s.resultActions}>
                        <CopyIconButton text={r.skillInvocation || r.combinedMarkdown} label="复制完整调用词" />
                      </div>
                    </div>
                    <pre className={s.prompt} style={{ maxHeight: 540 }}>
                      {r.skillInvocation || r.combinedMarkdown}
                    </pre>
                  </div>
                ) : (
                  r.segments.map((seg) => (
                    <div key={seg.index} className={s.resultCard}>
                      <div className={s.resultHead}>
                        <span className={s.resultTitle}>{seg.title}</span>
                        <span className={s.code}>{seg.timeRangeLabel}</span>
                        <Badge tone="success">{seg.durationSec}s (≤15s)</Badge>
                        <div className={s.resultActions}>
                          <CopyIconButton text={seg.fullPrompt} label="复制本段提示词" />
                        </div>
                      </div>
                      <div className={s.resultMeta}>切分节点：{seg.turningPoint}</div>
                      {(seg.cameraWork || seg.strikePhysics || seg.environmentVfx) && (
                        <dl className={s.detailGrid}>
                          {seg.cameraWork && (
                            <>
                              <dt>运镜调度</dt>
                              <dd>{seg.cameraWork}</dd>
                            </>
                          )}
                          {seg.strikePhysics && (
                            <>
                              <dt>受击物理</dt>
                              <dd>{seg.strikePhysics}</dd>
                            </>
                          )}
                          {seg.environmentVfx && (
                            <>
                              <dt>环境破坏</dt>
                              <dd>{seg.environmentVfx}</dd>
                            </>
                          )}
                        </dl>
                      )}
                      <pre className={s.prompt}>{seg.fullPrompt}</pre>
                    </div>
                  ))
                )}
              </div>
            )}
          </GenerationPanel>
        }
      />

      <Dialog
        open={installOpen}
        onClose={() => setInstallOpen(false)}
        title="安装 / 导出 Seedance 2.0 打戏 Skill（完整 27 文件）"
        description="将完整 27 文件武学/兵器/SD-05 Skill 安装到本机 Claude / Codex / 影策，或导出通用 ZIP 包"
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
          <Field label="勾选要安装的目标平台">
            <div className="hh-col hh-gap-2">
              <Checkbox label="Claude Code (%USERPROFILE%\.claude\skills\seedance-combat-prompt)" checked={installPlatforms.includes("claude")} onChange={() => toggleInstallPlat("claude")} />
              <Checkbox label="Codex / ChatGPT 桌面 (%USERPROFILE%\.agents\skills\seedance-combat-prompt)" checked={installPlatforms.includes("codex")} onChange={() => toggleInstallPlat("codex")} />
              <Checkbox label="影策 / WorkBuddy (%USERPROFILE%\.workbuddy\skills\seedance-combat-prompt)" checked={installPlatforms.includes("yingce")} onChange={() => toggleInstallPlat("yingce")} />
              <Checkbox label="OpenClaw (%USERPROFILE%\.openclaw\skills\seedance-combat-prompt)" checked={installPlatforms.includes("openclaw")} onChange={() => toggleInstallPlat("openclaw")} />
            </div>
          </Field>
          <Field label="或安装到自定义本地 Skill 目录（可选）">
            <PathPicker mode="folder" value={customInstallDir} onChange={setCustomInstallDir} title="选择自定义 Skill 安装目录" />
          </Field>
          <Field label="导出 ZIP 保存路径（留空则直接下载）">
            <PathPicker
              mode="save"
              value={zipSavePath}
              onChange={setZipSavePath}
              defaultFileName="seedance-combat-prompt-skill.zip"
              filters={[{ name: "Skill 压缩包", extensions: ["zip"] }]}
              title="选择 Skill ZIP 保存位置"
            />
          </Field>
        </div>
      </Dialog>
    </Page>
  );
}
