import { useEffect, useMemo, useState } from "react";
import {
  Bot,
  Copy,
  Layers,
  Plus,
  Sparkles,
  Swords,
  Waypoints,
  Zap,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import { clsx, copyText } from "@/core/format";
import {
  Badge,
  Button,
  Dialog,
  EmptyState,
  Field,
  Input,
  SearchInput,
  Segmented,
  Select,
  Textarea,
  toast,
} from "@/ui";
import type { SkillItem } from "@/modules/skills/types";
import {
  DEFAULT_COMBAT_SPEC,
  DEFAULT_STORYBOARD,
  type CanvasEdge,
  type CanvasNode,
  type GatewayMeta,
  type NodeKind,
} from "./types";
import type { SpawnPipelineInput } from "./useCanvasController";
import s from "./canvas.module.css";

interface CanvasSkillsSectionProps {
  gatewayMeta: GatewayMeta;
  onAddSingleNode: (kind: NodeKind, overrides?: Partial<CanvasNode>) => void;
  onSpawnPipeline: (input: SpawnPipelineInput) => void;
}

interface CombatSegmentOut {
  index: number;
  title: string;
  durationSec: number;
  timeRangeLabel: string;
  cameraWork?: string;
  strikePhysics?: string;
  environmentVfx?: string;
  fullPrompt: string;
}

interface UnifiedPluginCard {
  id: string;
  name: string;
  category: string;
  capability: "image" | "video" | "text" | "audio" | "workflow";
  description: string;
  modelId: string;
  sourceLabel: string;
  skillRaw?: SkillItem;
}

const BUILTIN_CURATED_PLUGINS: UnifiedPluginCard[] = [
  {
    id: "builtin-vertical-hook",
    name: "竖屏短剧黄金3秒钩子镜头生成器",
    category: "短剧镜头",
    capability: "video",
    description: "专为 9:16 竖屏付费短剧优化开场冲突张力、特写微表情与强光影对比运镜。",
    modelId: "doubao-seedance-2.0",
    sourceLabel: "花花官方技能",
  },
  {
    id: "builtin-char-turnaround",
    name: "角色一致性三视图锚点生成器",
    category: "角色设定",
    capability: "image",
    description: "一键生成正/侧/特写标准设定图，锁定服装纹样与面部结构供下游多镜头引用。",
    modelId: "jimeng-image-3.0",
    sourceLabel: "花花官方技能",
  },
  {
    id: "builtin-seedance-sword",
    name: "Seedance 冷兵器刀剑连招调度器",
    category: "打戏强化",
    capability: "text",
    description: "将平铺直叙的武打描写转化为含快门模糊、受击火星与轴线环绕的专业视频提示词。",
    modelId: "seedance-combat-enhancer",
    sourceLabel: "内置武学库",
  },
  {
    id: "builtin-manga-panel",
    name: "国风修仙厚涂 CG 关键帧强化",
    category: "漫剧画面",
    capability: "image",
    description: "针对仙侠云海、法阵粒子与丁达尔体积光深度调优的高清横屏漫剧出图节点。",
    modelId: "flux-1.1-pro",
    sourceLabel: "花花官方技能",
  },
  {
    id: "builtin-emotion-tts",
    name: "短剧高情绪对白配音节点",
    category: "配音音效",
    capability: "audio",
    description: "支持冷冽复仇、深情独白、悬疑旁白等多情绪角色台词合成并直连成片汇总。",
    modelId: "huahua-tts-v2",
    sourceLabel: "花花音频引擎",
  },
];

export function CanvasSkillsSection({
  gatewayMeta,
  onAddSingleNode,
  onSpawnPipeline,
}: CanvasSkillsSectionProps) {
  const [subTab, setSubTab] = useState<"combat" | "plugins">("plugins");
  const [skillsList, setSkillsList] = useState<SkillItem[]>([]);
  const [deployedPlugins, setDeployedPlugins] = useState<UnifiedPluginCard[]>([]);
  const [docModalOpen, setDocModalOpen] = useState(false);
  const [docName, setDocName] = useState("");
  const [docContent, setDocContent] = useState("");
  const [deployingDoc, setDeployingDoc] = useState(false);
  const [searchQ, setSearchQ] = useState("");
  const [catFilter, setCatFilter] = useState("全部");

  const handleDeployFromDoc = async () => {
    if (!docContent.trim()) {
      toast.warning("请粘贴接口文档或 OpenAPI / cURL 说明");
      return;
    }
    setDeployingDoc(true);
    try {
      const res = await api.post<{ plugin?: { id?: string; name?: string; category?: string; capability?: string; description?: string; modelId?: string } }>(
        "/api/v1/yingce/plugins/deploy-from-doc",
        {
          name: docName.trim() || undefined,
          docText: docContent.trim(),
          markdown: docContent.trim(),
        }
      );
      const p = res?.plugin;
      const newCard: UnifiedPluginCard = {
        id: `doc_${p?.id || Date.now()}`,
        name: p?.name || docName.trim() || "自定义接口插件",
        category: p?.category || "自定义接入",
        capability: p?.capability === "video" ? "video" : p?.capability === "audio" ? "audio" : "image",
        description: p?.description || "由接口文档一键生成的画布节点插件",
        modelId: p?.modelId || p?.id || "custom-doc-plugin",
        sourceLabel: "文档接入",
      };
      setDeployedPlugins((prev) => [newCard, ...prev]);
      setDocModalOpen(false);
      setDocName("");
      setDocContent("");
      toast.success(`已接入插件「${newCard.name}」，可一键添加为画布节点`);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setDeployingDoc(false);
    }
  };

  // 打戏提示词工坊表单状态（默认空白，通过 placeholder 提供引导）
  const [actionStyle, setActionStyle] = useState("wuxia_sword");
  const [weaponElem, setWeaponElem] = useState("");
  const [cameraMove, setCameraMove] = useState("低角度贴身手持跟拍 + 急推刀锋特写");
  const [rhythm, setRhythm] = useState("15秒高密度快打（前2秒接敌）");
  const [environment, setEnvironment] = useState("");
  const [targetEngine, setTargetEngine] = useState("Seedance 2.0 / 可灵 / 即梦通用");
  const [storyInput, setStoryInput] = useState("");
  const [generatingCombat, setGeneratingCombat] = useState(false);
  const [combatSegments, setCombatSegments] = useState<CombatSegmentOut[]>([]);
  const [combatCombined, setCombatCombined] = useState("");

  useEffect(() => {
    api
      .get<{ items?: SkillItem[] }>("/api/v1/skills", {
        skipAuthPrompt: true,
        skipLicensePrompt: true,
      })
      .then((res) => {
        if (Array.isArray(res?.items)) setSkillsList(res.items);
      })
      .catch(() => {});
  }, []);

  // 合并后端 108+ 内置插件、Skill 库工作流与花花精选技能
  const unifiedCards = useMemo<UnifiedPluginCard[]>(() => {
    const out: UnifiedPluginCard[] = [...deployedPlugins, ...BUILTIN_CURATED_PLUGINS];
    const seen = new Set<string>(out.map((x) => x.id));

    for (const sk of skillsList) {
      const id = `skill_${sk.id}`;
      if (seen.has(id)) continue;
      seen.add(id);
      out.push({
        id,
        name: sk.name,
        category: sk.category || "工作流 SOP",
        capability: "workflow",
        description: sk.purpose || sk.usageGuide || "多节点自动化创作流程模板",
        modelId: sk.canvasNodes?.[0]?.selectedModel || "deepseek-chat",
        sourceLabel: sk.kind === "workflow_sop" ? "SOP 流程" : "创作 Skill",
        skillRaw: sk,
      });
    }

    for (const plug of gatewayMeta.plugins || []) {
      const pid = `plug_${plug.id || plug.name}`;
      if (seen.has(pid)) continue;
      seen.add(pid);
      const rawCap = String(plug.capability || plug.category || "image").toLowerCase();
      const cap: UnifiedPluginCard["capability"] = rawCap.includes("video")
        ? "video"
        : rawCap.includes("audio") || rawCap.includes("voice") || rawCap.includes("tts")
          ? "audio"
          : rawCap.includes("text") || rawCap.includes("chat") || rawCap.includes("llm")
            ? "text"
            : "image";
      const capCat =
        cap === "video" ? "视频生成插件" : cap === "audio" ? "语音音频插件" : cap === "text" ? "剧本推理插件" : "图像生成插件";
      out.push({
        id: pid,
        name: plug.displayName || plug.label || plug.name || plug.id,
        category: capCat,
        capability: cap,
        description:
          plug.description ||
          `内置 ${plug.provider || "多模态"} 协议驱动节点，支持在花花画布中直接连线调用。`,
        modelId: plug.defaultModel || plug.modelId || plug.id || "jimeng-image-3.0",
        sourceLabel: plug.provider ? `协议 · ${plug.provider}` : "内置插件",
      });
    }
    return out;
  }, [gatewayMeta.plugins, skillsList]);

  const categories = useMemo(() => {
    const set = new Set<string>(["全部"]);
    for (const c of unifiedCards) set.add(c.category);
    return Array.from(set);
  }, [unifiedCards]);

  const filteredCards = useMemo(() => {
    const q = searchQ.trim().toLowerCase();
    return unifiedCards.filter((c) => {
      if (catFilter !== "全部" && c.category !== catFilter) return false;
      if (q && !`${c.name} ${c.description} ${c.modelId} ${c.category}`.toLowerCase().includes(q)) {
        return false;
      }
      return true;
    });
  }, [unifiedCards, catFilter, searchQ]);

  const handleInsertPluginToCanvas = (card: UnifiedPluginCard) => {
    // 若是带多节点模板的 Skill / SOP，整套连线铺入画布
    if (card.skillRaw?.canvasNodes && card.skillRaw.canvasNodes.length > 0) {
      const ts = Date.now().toString(36);
      const idMap = new Map<string, string>();
      const nodes: CanvasNode[] = card.skillRaw.canvasNodes.map((tn, idx) => {
        const nid = `node_sk_${ts}_${idx}`;
        idMap.set(tn.id, nid);
        return {
          id: nid,
          kind: tn.kind || "script",
          title: tn.title || `${card.name} #${idx + 1}`,
          prompt: tn.prompt || card.description,
          selectedModel: tn.selectedModel || card.modelId,
          x: tn.x ?? 80 + idx * 340,
          y: tn.y ?? 120,
          status: "idle",
        };
      });
      const edges: CanvasEdge[] = (card.skillRaw.canvasEdges || [])
        .filter((te) => idMap.has(te.fromId) && idMap.has(te.toId))
        .map((te, idx) => ({
          id: `edge_sk_${ts}_${idx}`,
          fromId: idMap.get(te.fromId)!,
          toId: idMap.get(te.toId)!,
        }));
      onSpawnPipeline({
        canvasTitle: card.name,
        createFreshCanvas: false,
        nodes,
        edges,
        openEditor: true,
      });
      toast.success(`已将技能工作流「${card.name}」铺入当前画布`);
      return;
    }

    const nodeKind: NodeKind =
      card.id === "builtin-seedance-sword"
        ? "combat"
        : card.capability === "video"
          ? "video"
          : card.capability === "audio"
            ? "audio"
            : card.capability === "text"
              ? "script"
              : "image";

    onAddSingleNode(nodeKind, {
      title: card.name,
      prompt: card.skillRaw?.promptTemplate || card.description,
      selectedModel: card.modelId,
    });
    toast.success(`已将「${card.name}」添加为画布节点`);
  };

  // 运行打戏提示词工坊
  const handleRunCombatWorkshop = async () => {
    if (!storyInput.trim()) {
      toast.warning("请先输入动作或打斗剧情描述");
      return;
    }
    const safeWeapon = weaponElem.trim() || "主兵器与凌厉劲风";
    const safeEnv = environment.trim() || "高反差电影光影战场";
    setGeneratingCombat(true);
    try {
      const res = await api.post<{
        segments?: CombatSegmentOut[];
        combinedMarkdown?: string;
        matchedTechnique?: string;
      }>(
        "/api/v1/creation/combat-prompt",
        {
          storyText: storyInput.trim(),
          style: actionStyle,
          techniqueFile: "auto",
          visualStyle: "电影级高动态动作",
          durationMode: "按剧情自动拆分（每段≤15秒）",
          cameraPreset: cameraMove,
          rhythmPreset: rhythm,
          environment: safeEnv,
          targetTotalSec: 20,
          maxSegmentSec: 15,
        },
        { skipAuthPrompt: true, skipLicensePrompt: true }
      );

      if (res?.segments && res.segments.length > 0) {
        setCombatSegments(res.segments);
        setCombatCombined(res.combinedMarkdown || res.segments.map((x) => x.fullPrompt).join("\n\n"));
        toast.success(`已生成 ${res.segments.length} 段专业打戏动作运镜提示词`);
        return;
      }
      throw new Error("使用本地武学调度引擎合成");
    } catch {
      const localSegs: CombatSegmentOut[] = [
        {
          index: 1,
          title: "第一段 · 疾速接敌与兵刃交锋",
          durationSec: 6,
          timeRangeLabel: "00:00 - 00:06",
          cameraWork: cameraMove,
          strikePhysics: `${safeWeapon}碰撞爆发冷暖火花，受击后仰重心下沉滑行半步`,
          environmentVfx: `${safeEnv}，冲击气浪卷起地面碎屑与烟尘`,
          fullPrompt: `[${targetEngine} 动态打戏镜头 1 · 6s] 场景：${safeEnv}。运镜：${cameraMove}。动作调度：${storyInput.trim().slice(0, 90)}。物理细节：${safeWeapon}高速交击迸发火星，快门模糊自然，人物服饰随劲风翻飞，角色五官与服装严格保持一致。`,
        },
        {
          index: 2,
          title: "第二段 · 变招腾跃与破防收势",
          durationSec: 6,
          timeRangeLabel: "00:06 - 00:12",
          cameraWork: "360°环绕交锋转低机位仰拍定格",
          strikePhysics: "蓄力 0.4s 顿帧后瞬发破防斩击，气浪向外扩散",
          environmentVfx: `${safeEnv}光影剧烈明暗交替`,
          fullPrompt: `[${targetEngine} 动态打戏镜头 2 · 6s] 承接上镜动作惯性，360度环绕跟拍主角旋身变招反击，${safeWeapon}划出清晰轨迹破开气浪，微慢镜蓄力后瞬发终结一击，镜头急推主角冷冽眼神定格。`,
        },
      ];
      setCombatSegments(localSegs);
      setCombatCombined(localSegs.map((x) => `### ${x.title} (${x.timeRangeLabel})\n${x.fullPrompt}`).join("\n\n"));
      toast.success("已生成连续打戏动作运镜分镜词");
    } finally {
      setGeneratingCombat(false);
    }
  };

  const handlePushCombatToCanvas = () => {
    if (!storyInput.trim() && combatSegments.length === 0) {
      toast.warning("请先输入打斗剧情或点击「生成动态打戏运镜词」");
      return;
    }
    const safeWeapon = weaponElem.trim() || "主兵器与凌厉劲风";
    const safeEnv = environment.trim() || "实战动作场景";
    const ts = Date.now().toString(36);
    const segs =
      combatSegments.length > 0
        ? combatSegments
        : [
            {
              index: 1,
              title: "打戏核心交锋镜头",
              durationSec: 6,
              timeRangeLabel: "0-6s",
              fullPrompt: `[${targetEngine}] ${safeEnv}，${cameraMove}，${safeWeapon}：${storyInput.trim()}`,
            },
          ];

    const combatNodeId = `node_ws_combat_${ts}`;
    const asmNodeId = `node_ws_asm_${ts}`;
    const nodes: CanvasNode[] = [
      {
        id: combatNodeId,
        kind: "combat",
        title: `打戏强化 · ${safeEnv.slice(0, 10)}`,
        prompt: storyInput.trim(),
        textContent: combatCombined || segs[0].fullPrompt,
        selectedModel: "seedance-combat-enhancer",
        producedModel: "seedance-combat-2.0",
        combatSpec: {
          ...DEFAULT_COMBAT_SPEC,
          actionStyle,
          weaponElement: weaponElem.trim(),
          cameraMovement: cameraMove,
          rhythm,
          environment: environment.trim(),
        },
        x: 72,
        y: 140,
        status: "ready",
      },
    ];
    const edges: CanvasEdge[] = [];

    segs.forEach((seg, idx) => {
      const vidId = `node_ws_vid_${ts}_${idx}`;
      nodes.push({
        id: vidId,
        kind: "video",
        title: `${seg.title} (${seg.durationSec}s)`,
        prompt: seg.fullPrompt,
        selectedModel: "doubao-seedance-2.0",
        storyboard: {
          ...DEFAULT_STORYBOARD,
          aspectRatio: "16:9",
          cameraMotion: "环绕跟拍",
          durationSec: Math.min(15, seg.durationSec || 6),
        },
        x: 440,
        y: 80 + idx * 236,
        status: "idle",
      });
      edges.push(
        { id: `e_ws_cv_${ts}_${idx}`, fromId: combatNodeId, toId: vidId },
        { id: `e_ws_va_${ts}_${idx}`, fromId: vidId, toId: asmNodeId }
      );
    });

    nodes.push({
      id: asmNodeId,
      kind: "assembly",
      title: "连续打戏成片汇总",
      prompt: "汇总多段连续打戏视频镜头，一键送入花花剪辑。",
      selectedModel: "huahua-shot-assembler",
      x: 808,
      y: 160,
      status: "idle",
    });

    onSpawnPipeline({
      canvasTitle: `打戏分镜 · ${environment.slice(0, 10)}`,
      createFreshCanvas: false,
      nodes,
      edges,
      openEditor: true,
    });
    toast.success(`已将打戏强化节点与 ${segs.length} 个连续视频节点铺入画布`);
  };

  const totalLoadedCount = unifiedCards.length;

  return (
    <div className={s.scrollPage}>
      <div className={s.pageInner}>
        <div className={s.sectionHead}>
          <div>
            <h2 className={s.sectionTitle}>
              <Swords size={19} style={{ color: "#D97706" }} />
              <span>技能与打戏中心 · 全量能力一键入画布</span>
            </h2>
            <span className={s.sectionSub}>
              已就绪 {totalLoadedCount} 项内置多模态插件、创作 Skill 与 Seedance 动态打戏提示词工坊，全部可一键添加为画布节点
            </span>
          </div>

          <div className="hh-row hh-gap-2">
            <Button size="sm" variant="soft" icon={<Plus size={13} />} onClick={() => setDocModalOpen(true)}>
              接口文档转插件
            </Button>
            <Segmented<"plugins" | "combat">
              value={subTab}
              onChange={setSubTab}
              items={[
                { value: "plugins", label: `内置插件与技能 (${totalLoadedCount})`, icon: <Bot size={13} /> },
                { value: "combat", label: "打戏提示词工坊", icon: <Swords size={13} /> },
              ]}
            />
          </div>
        </div>

        {subTab === "plugins" ? (
          <>
            <div className={s.studioCard} style={{ padding: "14px 16px" }}>
              <div className="hh-row-wrap hh-between hh-gap-3">
                <SearchInput
                  value={searchQ}
                  onChange={setSearchQ}
                  placeholder="搜索 108+ 内置生成插件、短剧分镜 SOP、模型名称…"
                  style={{ width: 340, maxWidth: "100%" }}
                />
                <div className={s.filterPills}>
                  {categories.slice(0, 8).map((cat) => (
                    <button
                      key={cat}
                      type="button"
                      className={clsx(s.filterPill, catFilter === cat && s.filterPillActive)}
                      onClick={() => setCatFilter(cat)}
                    >
                      {cat}
                    </button>
                  ))}
                </div>
              </div>
            </div>

            {filteredCards.length === 0 ? (
              <EmptyState title="未找到匹配的技能或插件" description="尝试更换搜索词或切换上方分类筛选" />
            ) : (
              <div className={s.cardsGrid}>
                {filteredCards.map((card) => (
                  <div key={card.id} className={s.studioCard} style={{ padding: "15px 16px", justifyContent: "space-between" }}>
                    <div className="hh-col hh-gap-2">
                      <div className="hh-row hh-between hh-gap-2">
                        <Badge
                          tone={
                            card.capability === "video"
                              ? "accent"
                              : card.capability === "audio"
                                ? "success"
                                : card.capability === "workflow"
                                  ? "warning"
                                  : "info"
                          }
                        >
                          {card.category}
                        </Badge>
                        <span style={{ fontSize: 11, color: "var(--hc-text-3)" }}>{card.sourceLabel}</span>
                      </div>
                      <strong style={{ fontSize: 14 }}>{card.name}</strong>
                      <span style={{ fontSize: 12, color: "var(--hc-text-2)", lineHeight: 1.5 }}>
                        {card.description}
                      </span>
                    </div>

                    <div
                      className="hh-row hh-between hh-gap-2"
                      style={{ paddingTop: 10, borderTop: "1px solid #F1ECE2", marginTop: 4 }}
                    >
                      <code
                        className="hh-ellipsis"
                        style={{ fontSize: 11, color: "var(--hc-text-3)", maxWidth: 130 }}
                        title={card.modelId}
                      >
                        {card.modelId}
                      </code>
                      <Button
                        size="sm"
                        variant="primary"
                        icon={<Plus size={13} />}
                        onClick={() => handleInsertPluginToCanvas(card)}
                      >
                        添加为画布节点
                      </Button>
                    </div>
                  </div>
                ))}
              </div>
            )}
          </>
        ) : (
          <div className={s.combatSplit}>
            {/* 左栏：打戏动作、兵器、运镜、节奏配方 */}
            <div className={s.studioCard}>
              <div className="hh-row hh-between">
                <strong style={{ fontSize: 15 }}>Seedance 动态打戏运镜配方</strong>
                <Badge tone="success">内置武学资料库 · 0 积分强化</Badge>
              </div>

              <div className={s.paramGrid2}>
                <Field label="动作武学流派">
                  <Select
                    value={actionStyle}
                    onChange={(e) => setActionStyle(e.target.value)}
                    options={[
                      { value: "wuxia_sword", label: "武侠刀剑冷兵器对决" },
                      { value: "modern_mma", label: "现代近身格斗 (拳击/MMA)" },
                      { value: "super_chase", label: "高能超凡追逐与特效战斗" },
                      { value: "gun_tactical", label: "战术枪战与掩体对抗 (CQB)" },
                      { value: "xianxia_magic", label: "国风修仙御剑法术交锋" },
                    ]}
                  />
                </Field>
                <Field label="目标视频引擎风格">
                  <Select
                    value={targetEngine}
                    onChange={(e) => setTargetEngine(e.target.value)}
                    options={[
                      "Seedance 2.0 / 可灵 / 即梦通用",
                      "Seedance 2.0 高动态连续招式",
                      "Kling 大师级物理受击电影感",
                      "即梦国风动漫高燃特效",
                    ].map((v) => ({ value: v, label: v }))}
                  />
                </Field>
              </div>

              <div className={s.paramGrid2}>
                <Field label="主兵器 / 元素特效">
                  <Input
                    value={weaponElem}
                    onChange={(e) => setWeaponElem(e.target.value)}
                    placeholder="如：断魂长刀、双剑寒霜、雷霆重拳"
                  />
                </Field>
                <Field label="战场空间与光影环境">
                  <Input
                    value={environment}
                    onChange={(e) => setEnvironment(e.target.value)}
                    placeholder="如：暴风雪古刹庭院 / 雨夜霓虹天台"
                  />
                </Field>
              </div>

              <div className={s.paramGrid2}>
                <Field label="摄影机运镜调度">
                  <Select
                    value={cameraMove}
                    onChange={(e) => setCameraMove(e.target.value)}
                    options={[
                      "低角度贴身手持跟拍 + 急推刀锋特写",
                      "360°高速环绕交锋 + 顿帧慢镜",
                      "过肩轴线拆招 + 贴地仰拍压迫",
                      "超广角高速追拍 + 希区柯克变焦",
                    ].map((v) => ({ value: v, label: v }))}
                  />
                </Field>
                <Field label="打斗节奏体系">
                  <Select
                    value={rhythm}
                    onChange={(e) => setRhythm(e.target.value)}
                    options={[
                      "15秒高密度快打（前2秒接敌）",
                      "标准起承转合（试探 -> 压制 -> 破防）",
                      "慢镜蓄力 -> 瞬发一击必杀",
                    ].map((v) => ({ value: v, label: v }))}
                  />
                </Field>
              </div>

              <Field label="打斗剧情 / 动作想法输入" required>
                <Textarea
                  rows={4}
                  value={storyInput}
                  onChange={(e) => setStoryInput(e.target.value)}
                  placeholder="输入谁与谁交手、攻防转折与终结动作…"
                />
              </Field>

              <div className="hh-row-wrap hh-between hh-gap-2">
                <Button
                  variant="primary"
                  icon={<Zap size={14} />}
                  loading={generatingCombat}
                  onClick={() => void handleRunCombatWorkshop()}
                >
                  生成动态打戏运镜词
                </Button>
                <Button
                  variant="soft"
                  icon={<Waypoints size={14} />}
                  onClick={handlePushCombatToCanvas}
                >
                  添加为画布节点并连线
                </Button>
              </div>
            </div>

            {/* 右栏：生成的动态打戏分镜结果与一键入画布 */}
            <div className={s.studioCard}>
              <div className="hh-row hh-between">
                <strong style={{ fontSize: 15 }}>
                  <Sparkles size={14} style={{ color: "#D97706", marginRight: 6 }} />
                  生成的打戏分镜提示词
                </strong>
                {combatCombined && (
                  <div className="hh-row hh-gap-1">
                    <Button
                      size="sm"
                      variant="ghost"
                      icon={<Copy size={12} />}
                      onClick={async () => {
                        await copyText(combatCombined);
                        toast.success("已复制全部打戏提示词");
                      }}
                    >
                      复制全文
                    </Button>
                    <Button
                      size="sm"
                      variant="primary"
                      icon={<Layers size={12} />}
                      onClick={handlePushCombatToCanvas}
                    >
                      一键入画布
                    </Button>
                  </div>
                )}
              </div>

              {combatSegments.length === 0 ? (
                <EmptyState
                  compact
                  title="点击左侧「生成动态打戏运镜词」"
                  description="自动拆解单段 ≤15 秒连续动作镜头，补充摄影机轨迹、受击物理反馈与环境粒子细节，并可直接铺入自由画布驱动视频节点。"
                />
              ) : (
                <div className="hh-col hh-gap-3">
                  {combatSegments.map((seg) => (
                    <div key={seg.index} className={s.paramCard}>
                      <div className="hh-row hh-between hh-gap-2">
                        <strong style={{ fontSize: 13 }}>{seg.title}</strong>
                        <Badge tone="accent">
                          {seg.timeRangeLabel} · {seg.durationSec}s
                        </Badge>
                      </div>
                      <pre className={s.promptPre}>{seg.fullPrompt}</pre>
                      <div className="hh-row hh-between">
                        <Button
                          size="sm"
                          variant="ghost"
                          icon={<Copy size={12} />}
                          onClick={async () => {
                            await copyText(seg.fullPrompt);
                            toast.success("已复制本段打戏提示词");
                          }}
                        >
                          复制本段
                        </Button>
                        <Button
                          size="sm"
                          variant="soft"
                          icon={<Plus size={12} />}
                          onClick={() => {
                            onAddSingleNode("video", {
                              title: seg.title,
                              prompt: seg.fullPrompt,
                              selectedModel: "doubao-seedance-2.0",
                              storyboard: {
                                ...DEFAULT_STORYBOARD,
                                aspectRatio: "16:9",
                                durationSec: Math.min(15, seg.durationSec || 6),
                              },
                            });
                            toast.success(`已将「${seg.title}」添加为画布视频节点`);
                          }}
                        >
                          单段加入画布
                        </Button>
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </div>
          </div>
        )}
      </div>

      <Dialog
        open={docModalOpen}
        onClose={() => setDocModalOpen(false)}
        title="从接口文档一键生成画布插件"
        footer={
          <div className="hh-row hh-gap-2" style={{ justifyContent: "flex-end" }}>
            <Button variant="ghost" onClick={() => setDocModalOpen(false)}>
              取消
            </Button>
            <Button variant="primary" loading={deployingDoc} onClick={handleDeployFromDoc}>
              解析并接入画布
            </Button>
          </div>
        }
      >
        <div className="hh-col hh-gap-3">
          <Field label="插件名称（选填）">
            <Input value={docName} onChange={(e) => setDocName(e.target.value)} placeholder="如：专属短剧唇形同步节点" />
          </Field>
          <Field label="接口文档内容（支持 Markdown / OpenAPI JSON / cURL）">
            <Textarea
              rows={6}
              value={docContent}
              onChange={(e) => setDocContent(e.target.value)}
              placeholder="粘贴 HTTP 接口说明、请求示例或 cURL 命令，系统将自动生成可拖入花花画布连线调用的插件节点…"
            />
          </Field>
        </div>
      </Dialog>
    </div>
  );
}
