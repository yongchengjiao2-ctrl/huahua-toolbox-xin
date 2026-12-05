import { useState } from "react";
import { Copy, Download, Sparkles, Swords, Waypoints, Zap } from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg } from "@/core/api";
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
  Select,
  Textarea,
  toast,
} from "@/ui";
import {
  Advanced,
  CopyIconButton,
  CreditHint,
  GenerationPanel,
  RunBar,
  Workbench,
  chargeNote,
  copyWithToast,
  downloadText,
  refreshCredits,
  safeName,
  splitList,
  useGeneration,
  useSessionState,
} from "./shared";
import s from "./create.module.css";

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
  chargedPoints?: number;
  billingMode?: string;
  engineNotice?: string;
}

const DEFAULT_STORY =
  "暴风雪破庙中，林风拔出断魂长刀横挡玄冥长老的幽冥双掌，火星与积雪炸开；林风被震退撞裂石柱嘴角溢血，随即单手撑柱借力旋身跃起，与掠入庙门的沈青衣双剑合璧破开寒霜气浪，一剑劈碎玄冥长老护体黑盾将其逼退至庙门边缘。";

interface CombatDraft {
  style: string;
  env: string;
  totalSec: string;
  materials: string;
  story: string;
  byok: boolean;
}

export default function CombatPrompt({ tool }: ToolPageProps) {
  const [draft, setDraft] = useSessionState<CombatDraft>("combat:draft", {
    style: "wuxia_sword",
    env: "风雪古刹青石庭院",
    totalSec: "36",
    materials: "char_linfeng, scene_temple",
    story: DEFAULT_STORY,
    byok: false,
  });

  const gen = useGeneration<CombatResult>("combat");
  const [pushing, setPushing] = useState(false);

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
        environment: draft.env,
        targetTotalSec: Math.max(6, Math.min(180, Number(draft.totalSec || 36))),
        maxSegmentSec: 15,
        materials,
        byok: draft.byok,
      })
    );
    if (res) {
      refreshCredits();
      const note = chargeNote(res);
      toast.success(
        `已生成 ${res.segmentCount} 段连续打戏分镜（最大单段 ${res.maxSegmentUsed}s ≤ 15s）${note ? ` · ${note}` : ""}`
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

  const r = gen.result;

  return (
    <Page className={s.cq}>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="按剧情事件节点自动拆分为前后连续、每段严格 ≤15 秒的 Seedance 2.0 动作分镜提示词"
        badge={<Badge tone="accent">单段 ≤ 15s 连续衔接</Badge>}
      />

      <Workbench
        input={
          <Panel
            title="剧情与动作设定"
            icon={<Swords />}
            footer={
              <RunBar hint={<CreditHint scene={tool.creditScene || "llm_prompt"} />}>
                <Button variant="primary" icon={<Zap />} loading={gen.running} onClick={handleGenerate}>
                  拆解生成连续提示词
                </Button>
              </RunBar>
            }
          >
            <div className={s.formCol}>
              <div className={s.formRow}>
                <Field label="战斗动作流派">
                  <Select
                    value={draft.style}
                    onChange={(e) => patch({ style: e.target.value })}
                    options={[
                      { value: "wuxia_sword", label: "武侠刀剑冷兵器对决" },
                      { value: "modern_mma", label: "现代近身格斗 (拳击/MMA)" },
                      { value: "super_chase", label: "高能超凡追逐与特效战斗" },
                      { value: "gun_tactical", label: "战术枪战与掩体对抗" },
                    ]}
                  />
                </Field>
                <Field label="目标总时长（秒）" hint="6 ~ 180 秒，自动拆分">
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
                <Input
                  value={draft.env}
                  onChange={(e) => patch({ env: e.target.value })}
                  placeholder="例如：风雪古刹青石庭院"
                />
              </Field>

              <Field label="参考图锚点（@material）" hint="多个资产名用逗号分隔，用于保持人物与场景一致">
                <Input
                  value={draft.materials}
                  onChange={(e) => patch({ materials: e.target.value })}
                  placeholder="例如：char_linfeng, scene_temple"
                />
              </Field>

              <Field label="原剧情打斗段落" required hint="自动附带 2 秒黄金钩子、受击物理反馈、环境破坏与首尾衔接锚点">
                <Textarea
                  rows={6}
                  value={draft.story}
                  onChange={(e) => patch({ story: e.target.value })}
                  placeholder="描述完整打斗情节与胜负转折…"
                />
              </Field>

              <Advanced>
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
          <GenerationPanel
            title="连续分镜提示词"
            icon={<Sparkles />}
            subtitle={
              r
                ? `${r.segmentCount} 段 · 最大单段 ${r.maxSegmentUsed}s${chargeNote(r) ? ` · ${chargeNote(r)}` : ""}`
                : undefined
            }
            status={gen.status}
            hasResult={Boolean(r?.segments?.length)}
            error={gen.error}
            startedAt={gen.startedAt}
            runningLabel="正在按事件节点拆解动作镜头与物理反馈…"
            emptyTitle="连续分镜会显示在这里"
            emptyDescription="在左侧填入打斗剧情与动作流派，点击「拆解生成连续提示词」"
            onRegenerate={handleGenerate}
            actions={
              r && (
                <>
                  <Button
                    size="sm"
                    icon={<Copy />}
                    onClick={() => copyWithToast(r.combinedMarkdown, "已复制全部连续分镜 Markdown")}
                  >
                    复制全部
                  </Button>
                  <Button
                    size="sm"
                    icon={<Download />}
                    onClick={() =>
                      downloadText(r.combinedMarkdown, `${safeName(draft.env || "combat")}_打戏分镜.md`, "text/markdown;charset=utf-8")
                    }
                  >
                    导出 .md
                  </Button>
                  <Button size="sm" variant="soft" icon={<Waypoints />} loading={pushing} onClick={handlePushCanvas}>
                    推送至协作画布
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
                    {r.engineNotice && <span className="hh-xs hh-muted">{r.engineNotice}</span>}
                  </div>
                </div>

                {r.segments.map((seg) => (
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
                ))}
              </div>
            )}
          </GenerationPanel>
        }
      />
    </Page>
  );
}
