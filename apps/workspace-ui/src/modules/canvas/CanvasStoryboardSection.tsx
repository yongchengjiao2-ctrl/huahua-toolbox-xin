import { useCallback, useEffect, useState } from "react";
import {
  ArrowDown,
  ArrowUp,
  Clapperboard,
  FolderKanban,
  Plus,
  Sparkles,
  Trash2,
  UserPlus,
  Waypoints,
} from "lucide-react";
import { api } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import { Badge, Button, Field, Input, Select, Textarea, toast } from "@/ui";
import type { MediaAsset } from "@/modules/skills/mediaTypes";
import {
  ASPECT_RATIO_OPTIONS,
  CAMERA_MOTIONS,
  DEFAULT_STORYBOARD,
  SHOT_SIZES,
  type CanvasEdge,
  type CanvasNode,
  type CharacterAnchor,
  type StoryboardShotRow,
} from "./types";
import type { SpawnPipelineInput } from "./useCanvasController";
import s from "./canvas.module.css";

interface CanvasStoryboardSectionProps {
  onSpawnPipeline: (input: SpawnPipelineInput) => void;
}

const SAMPLE_EPISODE_SCRIPT = `【第01集 · 雨夜破局】
暴雨倾盆的江城金融大厦顶层落地窗前，沈知意一身剪裁利落的黑色西装转身直面顾氏董事局众人，将加密账本重重拍在长桌上。
顾寒舟推开会议室大门缓步走入，目光深沉锁定沈知意，低声开口：“你终于还是回来了。”
沈知意冷笑抬眸直视顾寒舟：“属于沈家的每一分股权，今天我都要亲手拿回来。”
窗外闪电划破夜空照亮两人紧绷的对峙侧影，会议室气氛剑拔弩张。`;

const INITIAL_SHOTS: StoryboardShotRow[] = [
  {
    id: "shot_init_1",
    shotNo: 1,
    shotSize: "全景",
    cameraMotion: "推镜头",
    characterIds: ["char_1"],
    visualPrompt: "9:16竖屏短剧高质感内景，暴雨夜摩天大楼顶层会议室落地窗前，身着黑色利落西装的女主沈知意转身将账本拍在会议长桌上，冷暖光影对比强烈。",
    dialogue: "",
    durationSec: 5,
  },
  {
    id: "shot_init_2",
    shotNo: 2,
    shotSize: "中景",
    cameraMotion: "环绕跟拍",
    characterIds: ["char_2"],
    visualPrompt: "会议室厚重双门推开，身着深灰高定大衣的顾寒舟逆光缓步走入，走廊暖金轮廓光勾勒高挑身形，神情深沉克制。",
    dialogue: "你终于还是回来了。",
    durationSec: 5,
  },
  {
    id: "shot_init_3",
    shotNo: 3,
    shotSize: "特写",
    cameraMotion: "过肩对拍",
    characterIds: ["char_1", "char_2"],
    visualPrompt: "过顾寒舟肩部拍向沈知意面部大特写，窗外闪电冷光掠过她凌厉清冷的双眼，微扬嘴角目光锋利如刃，电影浅景深。",
    dialogue: "属于沈家的每一分股权，今天我都要亲手拿回来。",
    durationSec: 5,
  },
];

export function CanvasStoryboardSection({ onSpawnPipeline }: CanvasStoryboardSectionProps) {
  const [episodeTitle, setEpisodeTitle] = useState("第01集 · 雨夜破局");
  const [aspectRatio, setAspectRatio] = useState("9:16");
  const [scriptText, setScriptText] = useState(SAMPLE_EPISODE_SCRIPT);
  const [splitting, setSplitting] = useState(false);

  const [anchors, setAnchors] = useState<CharacterAnchor[]>([
    {
      id: "char_1",
      name: "沈知意",
      roleTag: "女主",
      descriptor: "26岁都市清冷女主，剪裁利落黑色西装，高智感精致五官，眼神坚定锐利",
    },
    {
      id: "char_2",
      name: "顾寒舟",
      roleTag: "男主",
      descriptor: "29岁豪门执掌人，深灰羊绒大衣配银框眼镜，轮廓立体冷峻，气场沉稳",
    },
  ]);

  const [vaultImages, setVaultImages] = useState<MediaAsset[]>([]);
  const [newCharName, setNewCharName] = useState("");
  const [newCharDesc, setNewCharDesc] = useState("");
  const [shots, setShots] = useState<StoryboardShotRow[]>(INITIAL_SHOTS);

  // 加载花花图像资产库中的真实角色/参考图资产供一键绑定为角色锚点
  useEffect(() => {
    api
      .get<{ items?: MediaAsset[] }>("/api/v1/assets?kind=image", {
        skipAuthPrompt: true,
        skipLicensePrompt: true,
      })
      .then((res) => {
        if (Array.isArray(res?.items)) setVaultImages(res.items.slice(0, 12));
      })
      .catch(() => {});
  }, []);

  const handleBindVaultAssetAsAnchor = (asset: MediaAsset) => {
    if (anchors.some((a) => a.assetId === asset.id)) {
      toast.info(`角色锚点「${asset.name}」已在列表中`);
      return;
    }
    const nextId = `char_vault_${Date.now().toString(36)}`;
    setAnchors((prev) => [
      ...prev,
      {
        id: nextId,
        name: asset.name,
        roleTag: asset.category || "资产角色",
        descriptor: asset.prompt || asset.description || `${asset.name} 标准角色外观设定`,
        mediaUrl: asset.mediaUrl,
        assetId: asset.id,
      },
    ]);
    toast.success(`已绑定资产角色锚点「${asset.name}」`);
  };

  const handleAddCustomAnchor = () => {
    if (!newCharName.trim()) {
      toast.warning("请输入角色名称");
      return;
    }
    const id = `char_${Date.now().toString(36)}`;
    setAnchors((prev) => [
      ...prev,
      {
        id,
        name: newCharName.trim(),
        roleTag: "角色",
        descriptor: newCharDesc.trim() || `${newCharName.trim()} 固定服装与面部视觉特征`,
      },
    ]);
    setNewCharName("");
    setNewCharDesc("");
  };

  // 智能拆解单集剧本为结构化分镜表
  const handleAutoSplitScript = useCallback(async () => {
    const raw = scriptText.trim();
    if (!raw) {
      toast.warning("请先输入单集剧情或分场剧本");
      return;
    }
    setSplitting(true);
    try {
      const lines = raw
        .split(/\n+/)
        .map((l) => l.trim())
        .filter((l) => l && !/^【.*】$/.test(l));

      const sentences: string[] = [];
      for (const ln of lines) {
        const parts = ln
          .split(/(?<=[。！？!?])/)
          .map((p) => p.trim())
          .filter(Boolean);
        sentences.push(...parts);
      }

      const sourceBeats = sentences.length > 0 ? sentences.slice(0, 10) : [raw];
      const nextShots: StoryboardShotRow[] = sourceBeats.map((beat, idx) => {
        const dlgMatch = /[“"「]([^”"」]+)[”"」]/.exec(beat);
        const dialogue = dlgMatch ? dlgMatch[1].trim() : "";
        const matchedChars = anchors
          .filter((a) => beat.includes(a.name))
          .map((a) => a.id);
        const shotSizes = ["全景", "中景", "近景", "特写"];
        const camMotions = ["推镜头", "环绕跟拍", "过肩对拍", "贴身手持"];

        return {
          id: `shot_${Date.now().toString(36)}_${idx}`,
          shotNo: idx + 1,
          shotSize: dialogue ? "近景" : shotSizes[idx % shotSizes.length],
          cameraMotion: camMotions[idx % camMotions.length],
          characterIds: matchedChars.length > 0 ? matchedChars : anchors[0] ? [anchors[0].id] : [],
          visualPrompt: `${aspectRatio}短剧电影质感镜头，${shotSizes[idx % shotSizes.length]}，${beat.replace(/[“"「][^”"」]+[”"」]/g, "").trim() || beat}，光影层次细腻，人物表演自然真实。`,
          dialogue,
          durationSec: dialogue.length > 16 ? 6 : 5,
        };
      });

      setShots(nextShots);
      toast.success(`已自动拆解为 ${nextShots.length} 个分镜镜头`);
    } finally {
      setSplitting(false);
    }
  }, [anchors, aspectRatio, scriptText]);

  const updateShot = (id: string, patch: Partial<StoryboardShotRow>) => {
    setShots((prev) => prev.map((r) => (r.id === id ? { ...r, ...patch } : r)));
  };

  const toggleShotCharacter = (shotId: string, charId: string) => {
    setShots((prev) =>
      prev.map((r) => {
        if (r.id !== shotId) return r;
        const exists = r.characterIds.includes(charId);
        return {
          ...r,
          characterIds: exists
            ? r.characterIds.filter((x) => x !== charId)
            : [...r.characterIds, charId],
        };
      })
    );
  };

  const moveShot = (idx: number, dir: -1 | 1) => {
    const target = idx + dir;
    if (target < 0 || target >= shots.length) return;
    setShots((prev) => {
      const next = [...prev];
      const tmp = next[idx];
      next[idx] = next[target];
      next[target] = tmp;
      return next.map((sItem, i) => ({ ...sItem, shotNo: i + 1 }));
    });
  };

  const addEmptyShot = () => {
    setShots((prev) => [
      ...prev,
      {
        id: `shot_${Date.now().toString(36)}`,
        shotNo: prev.length + 1,
        shotSize: "中景",
        cameraMotion: "推镜头",
        characterIds: anchors[0] ? [anchors[0].id] : [],
        visualPrompt: `${aspectRatio}电影短剧画面，人物神态细腻，侧逆光立体构图。`,
        dialogue: "",
        durationSec: 5,
      },
    ]);
  };

  // 一键铺入自由画布并建立完整贝塞尔连线：剧本节点 + 角色锚点 -> 分镜图片节点 -> 分镜视频节点 + TTS配音节点 -> 成片汇总节点
  const handleDeployToCanvas = () => {
    if (shots.length === 0) {
      toast.warning("请至少保留一个分镜镜头");
      return;
    }

    const ts = Date.now().toString(36);
    const nodes: CanvasNode[] = [];
    const edges: CanvasEdge[] = [];

    // 第 1 列：总剧本节点 + 角色锚点节点
    const scriptNodeId = `node_ep_script_${ts}`;
    nodes.push({
      id: scriptNodeId,
      kind: "script",
      title: `${episodeTitle} · 总剧本`,
      prompt: scriptText.trim(),
      selectedModel: "deepseek-chat",
      x: 64,
      y: 72,
      status: "ready",
    });

    const charNodeMap = new Map<string, string>();
    anchors.forEach((ch, idx) => {
      const cid = `node_ep_char_${ts}_${idx}`;
      charNodeMap.set(ch.id, cid);
      nodes.push({
        id: cid,
        kind: "character",
        title: `角色锚点 · ${ch.name}`,
        prompt: ch.descriptor,
        selectedModel: "jimeng-image-3.0",
        mediaUrl: ch.mediaUrl || "",
        assetId: ch.assetId,
        x: 64,
        y: 288 + idx * 216,
        status: ch.mediaUrl ? "ready" : "idle",
      });
    });

    const asmNodeId = `node_ep_asm_${ts}`;

    // 第 2、3 列：每个分镜的关键帧图像节点 -> 动态视频节点 + 台词配音节点
    shots.forEach((sh, idx) => {
      const rowY = 72 + idx * 256;
      const imgId = `node_shot_img_${ts}_${idx}`;
      const vidId = `node_shot_vid_${ts}_${idx}`;
      const boundNames = anchors
        .filter((a) => sh.characterIds.includes(a.id))
        .map((a) => a.name)
        .join("、");

      nodes.push({
        id: imgId,
        kind: "image",
        title: `镜 ${String(sh.shotNo).padStart(2, "0")} · 关键帧 (${sh.shotSize})`,
        prompt: boundNames ? `【出场角色：${boundNames}】${sh.visualPrompt}` : sh.visualPrompt,
        selectedModel: "jimeng-image-3.0",
        storyboard: {
          ...DEFAULT_STORYBOARD,
          aspectRatio,
          shotSize: sh.shotSize,
          cameraMotion: sh.cameraMotion,
          resolution: "1080P",
        },
        x: 432,
        y: rowY,
        status: "idle",
      });

      nodes.push({
        id: vidId,
        kind: "video",
        title: `镜 ${String(sh.shotNo).padStart(2, "0")} · 动态镜头 (${sh.durationSec}s)`,
        prompt: `${sh.cameraMotion}，${sh.shotSize}，${sh.visualPrompt}`,
        selectedModel: "doubao-seedance-2.0",
        storyboard: {
          ...DEFAULT_STORYBOARD,
          firstFrameNodeId: imgId,
          aspectRatio,
          shotSize: sh.shotSize,
          cameraMotion: sh.cameraMotion,
          durationSec: sh.durationSec,
        },
        x: 800,
        y: rowY,
        status: "idle",
      });

      edges.push(
        { id: `e_ep_sc_${ts}_${idx}`, fromId: scriptNodeId, toId: imgId },
        { id: `e_ep_iv_${ts}_${idx}`, fromId: imgId, toId: vidId },
        { id: `e_ep_va_${ts}_${idx}`, fromId: vidId, toId: asmNodeId }
      );

      sh.characterIds.forEach((chId) => {
        const targetCharNode = charNodeMap.get(chId);
        if (targetCharNode) {
          edges.push({
            id: `e_ep_ch_${ts}_${idx}_${chId}`,
            fromId: targetCharNode,
            toId: imgId,
          });
        }
      });

      if (sh.dialogue.trim()) {
        const audId = `node_shot_aud_${ts}_${idx}`;
        nodes.push({
          id: audId,
          kind: "audio",
          title: `镜 ${String(sh.shotNo).padStart(2, "0")} · 台词配音${boundNames ? ` (${boundNames})` : ""}`,
          prompt: sh.dialogue.trim(),
          selectedModel: "huahua-tts-v2",
          audioSpec: { sourceType: "tts", emotion: "自然叙事", speed: 1.0 },
          x: 1152,
          y: rowY,
          status: "idle",
        });
        edges.push(
          { id: `e_ep_da_${ts}_${idx}`, fromId: vidId, toId: audId },
          { id: `e_ep_aa_${ts}_${idx}`, fromId: audId, toId: asmNodeId }
        );
      }
    });

    // 第 4 列：分集成片汇总节点
    nodes.push({
      id: asmNodeId,
      kind: "assembly",
      title: `${episodeTitle} · 成片汇总`,
      prompt: `汇总本集 ${shots.length} 个连续分镜画面、动态视频与配音节点，支持按序预览与一键进入花花剪辑。`,
      selectedModel: "huahua-shot-assembler",
      x: 1504,
      y: Math.max(120, Math.round((shots.length * 256) / 2) - 40),
      status: "idle",
    });

    onSpawnPipeline({
      canvasTitle: episodeTitle.trim() || "短剧分镜画布",
      createFreshCanvas: true,
      nodes,
      edges,
      openEditor: true,
    });
    toast.success(`已将 ${shots.length} 个分镜及角色连线一键铺入自由画布`);
  };

  return (
    <div className={s.scrollPage}>
      <div className={s.pageInner}>
        <div className={s.sectionHead}>
          <div>
            <h2 className={s.sectionTitle}>
              <Clapperboard size={19} style={{ color: "#D97706" }} />
              <span>短剧分镜工作台 · 剧本直通自由画布</span>
            </h2>
            <span className={s.sectionSub}>
              输入单集剧本 → 绑定角色锚点卡 → 智能拆解编辑分镜表 → 一键在自由画布铺开完整节点流与贝塞尔连线
            </span>
          </div>

          <Button
            variant="primary"
            icon={<Waypoints size={15} />}
            onClick={handleDeployToCanvas}
          >
            一键铺入自由画布并连线 ({shots.length} 镜)
          </Button>
        </div>

        {/* 上半部分：单集剧本输入 + 角色锚点绑定 */}
        <div className={s.storyboardTopGrid}>
          <div className={s.studioCard}>
            <div className="hh-row-wrap hh-between hh-gap-2">
              <strong style={{ fontSize: 14.5 }}>1. 单集剧本 / 剧情大纲</strong>
              <div className="hh-row hh-gap-2">
                <Select
                  size="sm"
                  value={aspectRatio}
                  options={ASPECT_RATIO_OPTIONS}
                  onChange={(e) => setAspectRatio(e.target.value)}
                />
                <Button
                  size="sm"
                  variant="primary"
                  icon={<Sparkles size={13} />}
                  loading={splitting}
                  onClick={() => void handleAutoSplitScript()}
                >
                  智能拆解分镜表
                </Button>
              </div>
            </div>

            <Field label="分集标题">
              <Input
                size="sm"
                value={episodeTitle}
                onChange={(e) => setEpisodeTitle(e.target.value)}
                placeholder="例如：第01集 · 雨夜破局"
              />
            </Field>

            <Field label="单集剧情正文">
              <Textarea
                rows={7}
                value={scriptText}
                onChange={(e) => setScriptText(e.target.value)}
                placeholder="粘贴单集剧本或剧情描述，包含场景、人物动作与引号台词…"
              />
            </Field>
          </div>

          <div className={s.studioCard}>
            <div className="hh-row hh-between">
              <strong style={{ fontSize: 14.5 }}>2. 角色一致性锚点卡 ({anchors.length})</strong>
              <Badge tone="accent">自动连入对应分镜节点</Badge>
            </div>

            <div className={s.anchorGrid}>
              {anchors.map((ch) => (
                <div key={ch.id} className={s.anchorCard}>
                  {ch.mediaUrl ? (
                    <img src={authMediaUrl(ch.mediaUrl)} alt={ch.name} className={s.anchorAvatar} />
                  ) : (
                    <div className={s.anchorAvatar}>{ch.name.slice(0, 1)}</div>
                  )}
                  <div className="hh-col" style={{ minWidth: 0, flex: 1, gap: 2 }}>
                    <div className="hh-row hh-between">
                      <strong style={{ fontSize: 12.5 }} className="hh-ellipsis">
                        {ch.name}
                      </strong>
                      <button
                        type="button"
                        className={s.refAssetRemove}
                        onClick={() => setAnchors((prev) => prev.filter((x) => x.id !== ch.id))}
                        title="移除角色"
                      >
                        <Trash2 size={12} />
                      </button>
                    </div>
                    <span style={{ fontSize: 11, color: "var(--hc-text-2)", lineHeight: 1.4 }}>
                      {ch.descriptor}
                    </span>
                  </div>
                </div>
              ))}
            </div>

            {/* 新增自定义角色描述 */}
            <div style={{ display: "grid", gridTemplateColumns: "110px 1fr auto", gap: 6, marginTop: 4 }}>
              <Input
                size="sm"
                value={newCharName}
                placeholder="角色名"
                onChange={(e) => setNewCharName(e.target.value)}
              />
              <Input
                size="sm"
                value={newCharDesc}
                placeholder="服装 / 五官特征锚点描述"
                onChange={(e) => setNewCharDesc(e.target.value)}
              />
              <Button size="sm" variant="soft" icon={<UserPlus size={13} />} onClick={handleAddCustomAnchor}>
                添加
              </Button>
            </div>

            {/* 从花花图像资产库快捷点选绑定 */}
            {vaultImages.length > 0 && (
              <div className="hh-col hh-gap-1" style={{ paddingTop: 6, borderTop: "1px solid #EFEAE0" }}>
                <span className="hh-row hh-gap-1" style={{ fontSize: 11.5, color: "var(--hc-text-3)" }}>
                  <FolderKanban size={12} />
                  <span>从花花图像资产库一键载入角色：</span>
                </span>
                <div className="hh-row-wrap hh-gap-1">
                  {vaultImages.slice(0, 6).map((asset) => (
                    <button
                      key={asset.id}
                      type="button"
                      className={s.pillBtn}
                      style={{ height: 26, padding: "0 9px", fontSize: 11.5 }}
                      onClick={() => handleBindVaultAssetAsAnchor(asset)}
                    >
                      + {asset.name}
                    </button>
                  ))}
                </div>
              </div>
            )}
          </div>
        </div>

        {/* 下半部分：分镜明细编辑表 */}
        <div className={s.studioCard}>
          <div className="hh-row-wrap hh-between hh-gap-2">
            <div>
              <strong style={{ fontSize: 15 }}>3. 分镜调度表（共 {shots.length} 镜）</strong>
              <span style={{ fontSize: 12, color: "var(--hc-text-3)", marginLeft: 10 }}>
                支持逐镜微调景别运镜、出场角色、画面提示词与配音台词
              </span>
            </div>
            <div className="hh-row hh-gap-2">
              <Button size="sm" variant="soft" icon={<Plus size={13} />} onClick={addEmptyShot}>
                新增分镜行
              </Button>
              <Button size="sm" variant="primary" icon={<Waypoints size={13} />} onClick={handleDeployToCanvas}>
                一键铺入自由画布并连线
              </Button>
            </div>
          </div>

          <div className={s.shotTableWrap}>
            {shots.map((sh, idx) => (
              <div key={sh.id} className={s.shotRowCard}>
                {/* 镜号 */}
                <div className="hh-col hh-gap-1" style={{ alignItems: "center" }}>
                  <div className={s.shotNoBadge}>#{sh.shotNo}</div>
                </div>

                {/* 景别与运镜 */}
                <div className="hh-col hh-gap-2">
                  <Select
                    size="sm"
                    value={sh.shotSize}
                    options={SHOT_SIZES.map((v) => ({ value: v, label: `景别：${v}` }))}
                    onChange={(e) => updateShot(sh.id, { shotSize: e.target.value })}
                  />
                  <Select
                    size="sm"
                    value={sh.cameraMotion}
                    options={CAMERA_MOTIONS.map((v) => ({ value: v, label: `运镜：${v}` }))}
                    onChange={(e) => updateShot(sh.id, { cameraMotion: e.target.value })}
                  />
                </div>

                {/* 画面提示词 & 角色勾选 */}
                <div className="hh-col hh-gap-1">
                  <Textarea
                    rows={2}
                    value={sh.visualPrompt}
                    placeholder="本镜画面与动作视觉提示词…"
                    onChange={(e) => updateShot(sh.id, { visualPrompt: e.target.value })}
                  />
                  {anchors.length > 0 && (
                    <div className="hh-row-wrap hh-gap-1">
                      {anchors.map((ch) => {
                        const active = sh.characterIds.includes(ch.id);
                        return (
                          <button
                            key={ch.id}
                            type="button"
                            className={s.filterPill}
                            style={
                              active
                                ? {
                                    height: 23,
                                    padding: "0 8px",
                                    fontSize: 11,
                                    background: "#FFF4E2",
                                    borderColor: "#D97706",
                                    color: "#9A4D0C",
                                  }
                                : { height: 23, padding: "0 8px", fontSize: 11 }
                            }
                            onClick={() => toggleShotCharacter(sh.id, ch.id)}
                          >
                            {active ? "✓ " : "+ "}
                            {ch.name}
                          </button>
                        );
                      })}
                    </div>
                  )}
                </div>

                {/* 台词配音 */}
                <div>
                  <Textarea
                    rows={2}
                    value={sh.dialogue}
                    placeholder="角色台词 / 旁白（有台词将自动生成配音节点）"
                    onChange={(e) => updateShot(sh.id, { dialogue: e.target.value })}
                  />
                </div>

                {/* 时长 */}
                <div>
                  <Select
                    size="sm"
                    value={String(sh.durationSec)}
                    options={[
                      { value: "4", label: "4 秒" },
                      { value: "5", label: "5 秒" },
                      { value: "6", label: "6 秒" },
                      { value: "10", label: "10 秒" },
                      { value: "15", label: "15 秒" },
                    ]}
                    onChange={(e) => updateShot(sh.id, { durationSec: Number(e.target.value) || 5 })}
                  />
                </div>

                {/* 行排序与删除 */}
                <div className="hh-row hh-gap-1">
                  <Button
                    size="sm"
                    variant="ghost"
                    icon={<ArrowUp size={12} />}
                    disabled={idx === 0}
                    onClick={() => moveShot(idx, -1)}
                  />
                  <Button
                    size="sm"
                    variant="ghost"
                    icon={<ArrowDown size={12} />}
                    disabled={idx === shots.length - 1}
                    onClick={() => moveShot(idx, 1)}
                  />
                  <Button
                    size="sm"
                    variant="danger-ghost"
                    icon={<Trash2 size={12} />}
                    onClick={() =>
                      setShots((prev) =>
                        prev
                          .filter((x) => x.id !== sh.id)
                          .map((item, i) => ({ ...item, shotNo: i + 1 }))
                      )
                    }
                  />
                </div>
              </div>
            ))}
          </div>
        </div>
      </div>
    </div>
  );
}
