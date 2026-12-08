import { useMemo, useRef, useState } from "react";
import {
  ArrowRight,
  Clapperboard,
  Film,
  FolderKanban,
  Image as ImageIcon,
  Layers,
  Mic,
  Plus,
  Sparkles,
  Swords,
  UserRound,
  Wand2,
  Waypoints,
  X,
} from "lucide-react";
import { authMediaUrl } from "@/core/conn";
import { clsx, fmtDateTime } from "@/core/format";
import { Badge, Button, toast } from "@/ui";
import {
  ASPECT_RATIO_OPTIONS,
  DEFAULT_COMBAT_SPEC,
  DEFAULT_STORYBOARD,
  DURATION_OPTIONS,
  INSPIRATION_GALLERY,
  RESOLUTION_OPTIONS,
  kindMeta,
  type CanvasEdge,
  type CanvasNode,
  type ComposerMode,
  type ComposerRefAsset,
  type HuahuaSection,
  type InspirationShotItem,
  type RoomState,
} from "./types";
import type { SpawnPipelineInput } from "./useCanvasController";
import s from "./canvas.module.css";

interface CanvasHomeSectionProps {
  refAssets: ComposerRefAsset[];
  onRemoveRefAsset: (id: string) => void;
  onOpenAssetPicker: () => void;
  personalCanvases: RoomState[];
  activePersonalId: string;
  onCreateBlankCanvas: () => void;
  onOpenPersonalCanvas: (id: string) => void;
  onNavigateSection: (sec: HuahuaSection) => void;
  onSpawnPipeline: (input: SpawnPipelineInput) => void;
}

const MODE_PLACEHOLDERS: Record<ComposerMode, string> = {
  video:
    "描述镜头画面、人物动作与运镜方式（例如：9:16竖屏短剧，暴雨夜黑伞女主推开车门回眸，车灯暖金逆光慢推眼部特写）…",
  image:
    "描述关键帧剧照构图、角色外观与光影风格（例如：古风白衣剑客立于漫天飞雪竹林，电影感侧逆光，衣纹细节锐利）…",
  storyboard:
    "粘贴一段短剧剧情或分场想法，自动在画布上铺开剧本、多个连续关键帧与动态视频节点…",
  agent:
    "一句话交给花花 Agent 自动编排完整节点连线流（剧本 -> 角色参考 -> 打戏运镜强化 -> 关键帧出图 -> 动态视频 -> 配音汇总）…",
};

const INSPIRATION_CATEGORIES = ["全部", "竖屏短剧", "国风漫剧", "高燃打戏", "悬疑都市", "角色设定"] as const;

export function CanvasHomeSection({
  refAssets,
  onRemoveRefAsset,
  onOpenAssetPicker,
  personalCanvases,
  activePersonalId,
  onCreateBlankCanvas,
  onOpenPersonalCanvas,
  onNavigateSection,
  onSpawnPipeline,
}: CanvasHomeSectionProps) {
  const [composerMode, setComposerMode] = useState<ComposerMode>("video");
  const [prompt, setPrompt] = useState("");
  const [aspectRatio, setAspectRatio] = useState("9:16");
  const [resolution, setResolution] = useState("1080P");
  const [durationSec, setDurationSec] = useState(5);
  const [inspCat, setInspCat] = useState<string>("全部");
  const composerRef = useRef<HTMLTextAreaElement | null>(null);

  const filteredInspirations = useMemo(() => {
    if (inspCat === "全部") return INSPIRATION_GALLERY;
    return INSPIRATION_GALLERY.filter((item) => item.category === inspCat);
  }, [inspCat]);

  const handleStartCreate = () => {
    const cleanPrompt = prompt.trim();
    if (!cleanPrompt && refAssets.length === 0) {
      toast.warning("请先输入你的镜头想法，或添加一个参考资产");
      return;
    }

    const seedPrompt =
      cleanPrompt ||
      (refAssets[0]?.prompt
        ? `基于参考资产「${refAssets[0].name}」：${refAssets[0].prompt}`
        : `围绕角色资产「${refAssets[0]?.name || "主角"}」生成高质感电影分镜镜头`);

    const ts = Date.now().toString(36);
    const nodes: CanvasNode[] = [];
    const edges: CanvasEdge[] = [];
    const autoRunIds: string[] = [];

    // 先将选中的参考图/音色资产转成上游画布锚点节点
    const imageRefs = refAssets.filter((a) => a.kind === "image");
    const voiceRefs = refAssets.filter((a) => a.kind === "voice");

    imageRefs.forEach((asset, idx) => {
      nodes.push({
        id: `node_ref_${ts}_${idx}`,
        kind: "character",
        title: `参考锚点 · ${asset.name}`,
        prompt: asset.prompt || `保持参考资产「${asset.name}」外观与画风一致`,
        selectedModel: "jimeng-image-3.0",
        mediaUrl: asset.mediaUrl,
        assetId: asset.id,
        status: "ready",
        x: 72,
        y: 80 + idx * 224,
      });
    });

    const baseColX = imageRefs.length > 0 ? 424 : 80;

    if (composerMode === "image") {
      const imgId = `node_img_${ts}`;
      nodes.push({
        id: imgId,
        kind: "image",
        title: cleanPrompt.slice(0, 18) || "AI 关键帧画面",
        prompt: seedPrompt,
        selectedModel: "jimeng-image-3.0",
        storyboard: {
          ...DEFAULT_STORYBOARD,
          aspectRatio,
          resolution,
        },
        x: baseColX,
        y: 112,
        status: "idle",
      });
      imageRefs.forEach((_, idx) => {
        edges.push({
          id: `edge_ref_${ts}_${idx}`,
          fromId: `node_ref_${ts}_${idx}`,
          toId: imgId,
        });
      });
      autoRunIds.push(imgId);
    } else if (composerMode === "video") {
      const vidId = `node_vid_${ts}`;
      const firstRefNodeId = imageRefs.length > 0 ? `node_ref_${ts}_0` : "";
      nodes.push({
        id: vidId,
        kind: "video",
        title: cleanPrompt.slice(0, 18) || "AI 动态视频镜头",
        prompt: seedPrompt,
        selectedModel: "doubao-seedance-2.0",
        storyboard: {
          ...DEFAULT_STORYBOARD,
          firstFrameNodeId: firstRefNodeId,
          aspectRatio,
          resolution,
          durationSec,
          cameraMotion: "推镜头",
        },
        x: baseColX,
        y: 112,
        status: "idle",
      });
      imageRefs.forEach((_, idx) => {
        edges.push({
          id: `edge_ref_${ts}_${idx}`,
          fromId: `node_ref_${ts}_${idx}`,
          toId: vidId,
        });
      });
      autoRunIds.push(vidId);
    } else if (composerMode === "storyboard") {
      const beats = seedPrompt
        .split(/[。！？\n;；]+/)
        .map((s) => s.trim())
        .filter(Boolean)
        .slice(0, 4);
      const effectiveBeats =
        beats.length >= 2
          ? beats
          : [
              `开场建立环境与氛围：${seedPrompt}`,
              `中近景推近主角神态特写：${seedPrompt}`,
              `戏剧冲突爆发与动作高潮：${seedPrompt}`,
            ];

      const scriptId = `node_script_${ts}`;
      nodes.push({
        id: scriptId,
        kind: "script",
        title: "本场核心剧本",
        prompt: seedPrompt,
        selectedModel: "deepseek-chat",
        x: baseColX,
        y: 160,
        status: "idle",
      });

      const asmId = `node_asm_${ts}`;
      effectiveBeats.forEach((beat, idx) => {
        const shotImgId = `node_sb_img_${ts}_${idx}`;
        const shotVidId = `node_sb_vid_${ts}_${idx}`;
        const rowY = 72 + idx * 236;
        nodes.push({
          id: shotImgId,
          kind: "image",
          title: `镜 ${idx + 1} · 关键帧`,
          prompt: beat,
          selectedModel: "jimeng-image-3.0",
          storyboard: { ...DEFAULT_STORYBOARD, aspectRatio, resolution },
          x: baseColX + 352,
          y: rowY,
          status: "idle",
        });
        nodes.push({
          id: shotVidId,
          kind: "video",
          title: `镜 ${idx + 1} · 动态视频 (${durationSec}s)`,
          prompt: `连续电影动态镜头：${beat}`,
          selectedModel: "doubao-seedance-2.0",
          storyboard: {
            ...DEFAULT_STORYBOARD,
            firstFrameNodeId: shotImgId,
            aspectRatio,
            resolution,
            durationSec,
          },
          x: baseColX + 704,
          y: rowY,
          status: "idle",
        });
        edges.push({ id: `e_sc_${ts}_${idx}`, fromId: scriptId, toId: shotImgId });
        imageRefs.forEach((_, rIdx) => {
          edges.push({ id: `e_rf_${ts}_${rIdx}_${idx}`, fromId: `node_ref_${ts}_${rIdx}`, toId: shotImgId });
        });
        edges.push({ id: `e_iv_${ts}_${idx}`, fromId: shotImgId, toId: shotVidId });
        edges.push({ id: `e_va_${ts}_${idx}`, fromId: shotVidId, toId: asmId });
      });

      nodes.push({
        id: asmId,
        kind: "assembly",
        title: "分镜成片汇总",
        prompt: "汇总全部拆镜节点，可按序预览或一键送入花花剪辑。",
        selectedModel: "huahua-shot-assembler",
        x: baseColX + 1056,
        y: 180,
        status: "idle",
      });
      autoRunIds.push(scriptId, `node_sb_img_${ts}_0`);
    } else {
      // Agent 自动连线：剧本 -> 打戏/运镜强化 -> 图像生成 -> 视频生成 -> 配音音效 -> 成片汇总
      const scriptId = `node_ag_script_${ts}`;
      const combatId = `node_ag_combat_${ts}`;
      const imgId = `node_ag_img_${ts}`;
      const vidId = `node_ag_vid_${ts}`;
      const audId = `node_ag_aud_${ts}`;
      const asmId = `node_ag_asm_${ts}`;

      nodes.push(
        {
          id: scriptId,
          kind: "script",
          title: "Agent 剧情与分镜策划",
          prompt: seedPrompt,
          selectedModel: "deepseek-chat",
          x: baseColX,
          y: 80,
          status: "idle",
        },
        {
          id: combatId,
          kind: "combat",
          title: "镜头调度与动作强化",
          prompt: seedPrompt,
          selectedModel: "seedance-combat-enhancer",
          combatSpec: { ...DEFAULT_COMBAT_SPEC, durationSec },
          x: baseColX,
          y: 304,
          status: "idle",
        },
        {
          id: imgId,
          kind: "image",
          title: "首帧高精关键帧",
          prompt: seedPrompt,
          selectedModel: "jimeng-image-3.0",
          storyboard: { ...DEFAULT_STORYBOARD, aspectRatio, resolution },
          x: baseColX + 352,
          y: 120,
          status: "idle",
        },
        {
          id: vidId,
          kind: "video",
          title: `AI 动态成片镜头 (${durationSec}s)`,
          prompt: `严格依据首帧与上游运镜词生成动态视频：${seedPrompt}`,
          selectedModel: "doubao-seedance-2.0",
          storyboard: {
            ...DEFAULT_STORYBOARD,
            firstFrameNodeId: imgId,
            aspectRatio,
            resolution,
            durationSec,
          },
          x: baseColX + 704,
          y: 120,
          status: "idle",
        },
        {
          id: audId,
          kind: "audio",
          title: voiceRefs[0] ? `角色配音 · ${voiceRefs[0].name}` : "角色台词配音 / 氛围音",
          prompt: seedPrompt.slice(0, 80),
          selectedModel: "huahua-tts-v2",
          mediaUrl: voiceRefs[0]?.mediaUrl || "",
          audioSpec: { sourceType: voiceRefs[0] ? "vault" : "tts", emotion: "自然叙事", speed: 1.0 },
          x: baseColX + 704,
          y: 356,
          status: voiceRefs[0] ? "ready" : "idle",
        },
        {
          id: asmId,
          kind: "assembly",
          title: "Agent 成片汇总输出",
          prompt: "自动汇总画面、视频与配音节点，一键打开花花剪辑。",
          selectedModel: "huahua-shot-assembler",
          x: baseColX + 1056,
          y: 200,
          status: "idle",
        }
      );

      edges.push(
        { id: `e_ag_1_${ts}`, fromId: scriptId, toId: imgId },
        { id: `e_ag_2_${ts}`, fromId: combatId, toId: vidId },
        { id: `e_ag_3_${ts}`, fromId: imgId, toId: vidId },
        { id: `e_ag_4_${ts}`, fromId: scriptId, toId: audId },
        { id: `e_ag_5_${ts}`, fromId: vidId, toId: asmId },
        { id: `e_ag_6_${ts}`, fromId: audId, toId: asmId }
      );
      imageRefs.forEach((_, idx) => {
        edges.push({
          id: `e_ag_ref_${ts}_${idx}`,
          fromId: `node_ref_${ts}_${idx}`,
          toId: imgId,
        });
      });

      autoRunIds.push(combatId, imgId);
    }

    onSpawnPipeline({
      canvasTitle: cleanPrompt.slice(0, 16) || "花花新创作画布",
      createFreshCanvas: true,
      nodes,
      edges,
      autoRunNodeIds: autoRunIds,
      openEditor: true,
    });
  };

  const handleCloneInspiration = (item: InspirationShotItem) => {
    const ts = Date.now().toString(36);
    const nodes: CanvasNode[] = [];
    const edges: CanvasEdge[] = [];
    const autoRunIds: string[] = [];

    const scriptId = `node_insp_sc_${ts}`;
    const imgId = `node_insp_img_${ts}`;
    const vidId = `node_insp_vid_${ts}`;
    const asmId = `node_insp_asm_${ts}`;

    nodes.push({
      id: scriptId,
      kind: "script",
      title: `${item.title} · 设定`,
      prompt: item.prompt,
      selectedModel: "deepseek-chat",
      x: 72,
      y: 96,
      status: "idle",
    });

    if (item.includeCombat) {
      const cbId = `node_insp_cb_${ts}`;
      nodes.push({
        id: cbId,
        kind: "combat",
        title: "打戏动作与运镜强化",
        prompt: item.motionPrompt,
        selectedModel: "seedance-combat-enhancer",
        combatSpec: { ...DEFAULT_COMBAT_SPEC, cameraMovement: item.cameraTag },
        x: 72,
        y: 312,
        status: "idle",
      });
      edges.push({ id: `e_insp_cb_${ts}`, fromId: cbId, toId: vidId });
      autoRunIds.push(cbId);
    }

    nodes.push(
      {
        id: imgId,
        kind: "image",
        title: `${item.title} · 关键帧`,
        prompt: item.prompt,
        selectedModel: "jimeng-image-3.0",
        storyboard: {
          ...DEFAULT_STORYBOARD,
          aspectRatio: item.aspectRatio,
          resolution: "1080P",
          stylePreset: item.styleTag,
        },
        x: 424,
        y: 120,
        status: "idle",
      },
      {
        id: vidId,
        kind: "video",
        title: `${item.title} · 动态镜头`,
        prompt: item.motionPrompt,
        selectedModel: "doubao-seedance-2.0",
        storyboard: {
          ...DEFAULT_STORYBOARD,
          firstFrameNodeId: imgId,
          aspectRatio: item.aspectRatio,
          cameraMotion: "推镜头",
          durationSec: 5,
        },
        x: 776,
        y: 120,
        status: "idle",
      },
      {
        id: asmId,
        kind: "assembly",
        title: "同款成片汇总",
        prompt: "汇总本镜头关键帧、动态视频与配音。",
        selectedModel: "huahua-shot-assembler",
        x: 1128,
        y: 180,
        status: "idle",
      }
    );

    edges.push(
      { id: `e_insp_1_${ts}`, fromId: scriptId, toId: imgId },
      { id: `e_insp_2_${ts}`, fromId: imgId, toId: vidId },
      { id: `e_insp_3_${ts}`, fromId: vidId, toId: asmId }
    );

    if (item.dialogue) {
      const audId = `node_insp_aud_${ts}`;
      nodes.push({
        id: audId,
        kind: "audio",
        title: "角色台词配音",
        prompt: item.dialogue,
        selectedModel: "huahua-tts-v2",
        audioSpec: { sourceType: "tts", emotion: "冷冽凌厉", speed: 1.0 },
        x: 776,
        y: 356,
        status: "idle",
      });
      edges.push(
        { id: `e_insp_4_${ts}`, fromId: scriptId, toId: audId },
        { id: `e_insp_5_${ts}`, fromId: audId, toId: asmId }
      );
    }

    onSpawnPipeline({
      canvasTitle: item.title,
      createFreshCanvas: true,
      nodes,
      edges,
      autoRunNodeIds: autoRunIds,
      openEditor: true,
    });
    toast.success(`已将灵感同款「${item.title}」铺入自由画布`);
  };

  return (
    <div className={s.scrollPage}>
      <div className={s.pageInner}>
        {/* 1. 居中暖白多模态快速创作器 */}
        <section className={s.heroWrap}>
          <div className={s.heroGreeting}>
            <span className={s.heroBadge}>
              <Sparkles size={13} />
              <span>花花画布 · 全原生无限节点创作台</span>
            </span>
            <h1 className={s.heroTitle}>和花花聊聊你的创作想法</h1>
            <p className={s.heroSubtitle}>从一个镜头、角色或一句话开始 · 所有工具直通自由画布自动连线</p>
          </div>

          <div className={s.composerCard}>
            {/* 模式切换标签：视频 | 图片 | 剧本分镜 | Agent 自动连线 */}
            <div className={s.composerTabs}>
              <button
                type="button"
                className={clsx(s.composerTab, composerMode === "video" && s.composerTabActive)}
                onClick={() => setComposerMode("video")}
              >
                <Film size={14} />
                <span>视频</span>
              </button>
              <button
                type="button"
                className={clsx(s.composerTab, composerMode === "image" && s.composerTabActive)}
                onClick={() => setComposerMode("image")}
              >
                <ImageIcon size={14} />
                <span>图片</span>
              </button>
              <button
                type="button"
                className={clsx(s.composerTab, composerMode === "storyboard" && s.composerTabActive)}
                onClick={() => setComposerMode("storyboard")}
              >
                <Clapperboard size={14} />
                <span>剧本分镜</span>
              </button>
              <button
                type="button"
                className={clsx(s.composerTab, composerMode === "agent" && s.composerTabActive)}
                onClick={() => setComposerMode("agent")}
              >
                <Wand2 size={14} />
                <span>Agent 自动连线</span>
              </button>
            </div>

            {/* 创作提示词输入 */}
            <textarea
              ref={composerRef}
              className={s.composerTextarea}
              value={prompt}
              placeholder={MODE_PLACEHOLDERS[composerMode]}
              onChange={(e) => setPrompt(e.target.value)}
              onKeyDown={(e) => {
                if ((e.metaKey || e.ctrlKey) && e.key === "Enter") {
                  e.preventDefault();
                  handleStartCreate();
                }
              }}
            />

            {/* 已绑定的花花参考资产 */}
            {refAssets.length > 0 && (
              <div className={s.refAssetsStrip}>
                {refAssets.map((asset) => (
                  <span key={asset.id} className={s.refAssetChip}>
                    {asset.kind === "image" ? (
                      <img src={authMediaUrl(asset.mediaUrl)} alt={asset.name} className={s.refAssetThumb} />
                    ) : (
                      <Mic size={14} style={{ color: "#059669", marginLeft: 4 }} />
                    )}
                    <span style={{ fontWeight: 600 }}>{asset.name}</span>
                    <button
                      type="button"
                      className={s.refAssetRemove}
                      aria-label="移除参考资产"
                      onClick={() => onRemoveRefAsset(asset.id)}
                    >
                      <X size={13} />
                    </button>
                  </span>
                ))}
              </div>
            )}

            {/* 底部参数与开始创作按钮 */}
            <div className={s.composerFooter}>
              <div className={s.composerControls}>
                <button type="button" className={s.pillBtn} onClick={onOpenAssetPicker}>
                  <Plus size={13} style={{ color: "#D97706" }} />
                  <span>参考资产{refAssets.length > 0 ? ` (${refAssets.length})` : ""}</span>
                </button>

                <select
                  className={s.pillSelect}
                  value={aspectRatio}
                  aria-label="画幅比例"
                  onChange={(e) => setAspectRatio(e.target.value)}
                >
                  {ASPECT_RATIO_OPTIONS.map((opt) => (
                    <option key={opt.value} value={opt.value}>
                      {opt.label}
                    </option>
                  ))}
                </select>

                <select
                  className={s.pillSelect}
                  value={resolution}
                  aria-label="清晰度"
                  onChange={(e) => setResolution(e.target.value)}
                >
                  {RESOLUTION_OPTIONS.map((opt) => (
                    <option key={opt.value} value={opt.value}>
                      {opt.label}
                    </option>
                  ))}
                </select>

                {composerMode !== "image" && (
                  <select
                    className={s.pillSelect}
                    value={durationSec}
                    aria-label="镜头时长"
                    onChange={(e) => setDurationSec(Number(e.target.value) || 5)}
                  >
                    {DURATION_OPTIONS.map((opt) => (
                      <option key={opt.value} value={opt.value}>
                        {opt.label}
                      </option>
                    ))}
                  </select>
                )}
              </div>

              <button type="button" className={s.startCreateBtn} onClick={handleStartCreate}>
                <Sparkles size={15} />
                <span>开始创作</span>
                <ArrowRight size={14} />
              </button>
            </div>
          </div>
        </section>

        {/* 2. 四张快捷创作入门卡片 */}
        <section className={s.starterGrid}>
          <button
            type="button"
            className={s.starterCard}
            onClick={() => {
              setComposerMode("video");
              composerRef.current?.focus();
            }}
          >
            <div className={s.starterIconBox} style={{ background: "rgba(217, 119, 6, 0.12)", color: "#D97706" }}>
              <Film size={18} />
            </div>
            <div className={s.starterTitle}>生成第一个镜头</div>
            <div className={s.starterDesc}>描述画面、运镜与光影，一键在画布生成首帧画面与动态视频</div>
          </button>

          <button
            type="button"
            className={s.starterCard}
            onClick={() => {
              setComposerMode("image");
              onOpenAssetPicker();
            }}
          >
            <div className={s.starterIconBox} style={{ background: "rgba(219, 39, 119, 0.11)", color: "#DB2777" }}>
              <UserRound size={18} />
            </div>
            <div className={s.starterTitle}>从角色资产保持一致</div>
            <div className={s.starterDesc}>绑定花花资产库角色锚点卡，跨多个分镜保持服装与五官稳定统一</div>
          </button>

          <button type="button" className={s.starterCard} onClick={() => onNavigateSection("storyboard")}>
            <div className={s.starterIconBox} style={{ background: "rgba(79, 70, 229, 0.11)", color: "#4F46E5" }}>
              <Clapperboard size={18} />
            </div>
            <div className={s.starterTitle}>短剧剧本自动拆镜</div>
            <div className={s.starterDesc}>输入单集剧情自动拆解为镜号、景别、台词并一键铺入画布连线</div>
          </button>

          <button type="button" className={s.starterCard} onClick={() => onNavigateSection("skills")}>
            <div className={s.starterIconBox} style={{ background: "rgba(220, 38, 38, 0.11)", color: "#DC2626" }}>
              <Swords size={18} />
            </div>
            <div className={s.starterTitle}>打戏提示词增强</div>
            <div className={s.starterDesc}>内置 Seedance 动作运镜强化器与 108+ 创作技能一键入画布</div>
          </button>
        </section>

        {/* 3. 最近画布条 */}
        <section className="hh-col hh-gap-3">
          <div className={s.sectionHead}>
            <h2 className={s.sectionTitle}>
              <Waypoints size={17} style={{ color: "#D97706" }} />
              <span>最近画布</span>
            </h2>
            <Button size="sm" variant="ghost" onClick={() => onNavigateSection("canvas")}>
              管理全部画布 →
            </Button>
          </div>

          <div className={s.recentGrid}>
            <button type="button" className={s.newCanvasCard} onClick={onCreateBlankCanvas}>
              <Plus size={20} />
              <strong style={{ fontSize: 13 }}>+ 新建空白画布</strong>
              <span style={{ fontSize: 11.5 }}>从零自由编排节点</span>
            </button>

            {personalCanvases.slice(0, 5).map((cvs) => {
              const nodesList = Object.values(cvs.nodes || {});
              const edgeCnt = Object.keys(cvs.edges || {}).length;
              const isCur = cvs.id === activePersonalId;
              return (
                <div
                  key={cvs.id}
                  className={s.canvasProjectCard}
                  onClick={() => onOpenPersonalCanvas(cvs.id)}
                >
                  <div className="hh-col hh-gap-1">
                    <div className="hh-row hh-between hh-gap-1">
                      <strong style={{ fontSize: 13.5 }} className="hh-ellipsis">
                        {cvs.name}
                      </strong>
                      {isCur && <Badge tone="accent">当前</Badge>}
                    </div>
                    <span style={{ fontSize: 11.5, color: "var(--hc-text-2)" }}>
                      {nodesList.length} 节点 · {edgeCnt} 连线
                    </span>
                  </div>
                  <div className="hh-row hh-between" style={{ fontSize: 11, color: "var(--hc-text-3)" }}>
                    <span className="hh-ellipsis">
                      {nodesList[0] ? kindMeta(nodesList[0].kind).shortLabel : "空白工程"}
                    </span>
                    <span>{cvs.updatedAt ? fmtDateTime(cvs.updatedAt).slice(5, 16) : "刚刚"}</span>
                  </div>
                </div>
              );
            })}
          </div>
        </section>

        {/* 4. 灵感大厅 */}
        <section className="hh-col hh-gap-3">
          <div className={s.sectionHead}>
            <div>
              <h2 className={s.sectionTitle}>
                <FolderKanban size={17} style={{ color: "#D97706" }} />
                <span>灵感大厅 · 精选短剧与漫剧分镜流</span>
              </h2>
              <span className={s.sectionSub}>完整公开画面提示词与动态运镜配方，一键做同款直接生成画布连线节点</span>
            </div>

            <div className={s.filterPills}>
              {INSPIRATION_CATEGORIES.map((cat) => (
                <button
                  key={cat}
                  type="button"
                  className={clsx(s.filterPill, inspCat === cat && s.filterPillActive)}
                  onClick={() => setInspCat(cat)}
                >
                  {cat}
                </button>
              ))}
            </div>
          </div>

          <div className={s.inspirationGrid}>
            {filteredInspirations.map((item) => (
              <article key={item.id} className={s.inspirationCard}>
                <div className={s.inspirationCover} style={{ background: item.gradient }}>
                  <div className={s.inspirationCoverBadges}>
                    <span className={s.glassTag}>{item.category}</span>
                    <span className={s.glassTag}>{item.aspectRatio}</span>
                  </div>
                  <div>
                    <div style={{ fontSize: 15.5, fontWeight: 750, textShadow: "0 2px 8px rgba(0,0,0,0.35)" }}>
                      {item.title}
                    </div>
                    <div style={{ fontSize: 11.5, opacity: 0.9, marginTop: 4 }}>
                      {item.cameraTag} · {item.styleTag}
                    </div>
                  </div>
                </div>

                <div className={s.inspirationBody}>
                  <div className={s.inspirationPrompt} title={item.prompt}>
                    {item.prompt}
                  </div>
                  <div className="hh-row hh-between hh-gap-2" style={{ marginTop: "auto", paddingTop: 4 }}>
                    <span className="hh-row hh-gap-1" style={{ fontSize: 11.5, color: "var(--hc-text-3)" }}>
                      <Layers size={13} />
                      <span>含关键帧 + 动态运镜{item.includeCombat ? " + 打戏强化" : ""}</span>
                    </span>
                    <Button
                      size="sm"
                      variant="primary"
                      icon={<Sparkles size={13} />}
                      onClick={() => handleCloneInspiration(item)}
                    >
                      一键做同款到画布
                    </Button>
                  </div>
                </div>
              </article>
            ))}
          </div>
        </section>
      </div>
    </div>
  );
}
