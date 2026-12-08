import { useCallback, useEffect, useId, useMemo, useState } from "react";
import {
  AudioLines,
  Copy,
  Download,
  Film,
  FolderKanban,
  Globe2,
  HardDrive,
  Layers,
  Lock,
  Maximize2,
  Music,
  PanelRightClose,
  Play,
  Save,
  Scissors,
  Sparkles,
  Swords,
  Trash2,
  Unlock,
  UploadCloud,
  Users,
} from "lucide-react";
import { api, errMsg, qs, readFileAsDataUrl, saveBlob } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import { fmtBytes } from "@/core/format";
import { navigate } from "@/core/router";
import {
  Alert,
  Badge,
  Button,
  Divider,
  EmptyState,
  IconButton,
  Input,
  SearchInput,
  Segmented,
  Select,
  Textarea,
  toast,
  useFilePicker,
} from "@/ui";
import {
  ASPECT_RATIO_OPTIONS,
  CAMERA_MOTIONS,
  DEFAULT_COMBAT_SPEC,
  DEFAULT_STORYBOARD,
  NODE_KIND_META,
  PRIMARY_NODE_KINDS,
  RESOLUTION_OPTIONS,
  SHOT_SIZES,
  kindMeta,
  roleMeta,
  type AudioNodeSpec,
  type CanvasNode,
  type CanvasStorageMode,
  type CollabQuota,
  type CombatNodeSpec,
  type GatewayMeta,
  type MediaPreviewState,
  type Peer,
  type RoomState,
  type SelfInfo,
  type StoryboardSpec,
  type WsConnStatus,
} from "./types";
import type { NodePatchFields } from "./useCanvasController";
import s from "./canvas.module.css";

interface CanvasInspectorProps {
  room: RoomState | null;
  storageMode: CanvasStorageMode;
  self: SelfInfo | null;
  peers: Peer[];
  quota: CollabQuota | null;
  gatewayMeta: GatewayMeta;
  wsStatus: WsConnStatus;
  reconnectDelaySec: number;
  canEdit: boolean;
  activeNode: CanvasNode | null;
  selectedCount: number;
  onClose: () => void;
  onFollowPeer: (peerId: string) => void;
  onSaveNode: (nodeId: string, fields: NodePatchFields) => void;
  onGenerateNode: (nodeId: string, fields: NodePatchFields) => Promise<void>;
  onDuplicateNode: (nodeId: string) => void;
  onToggleLock: (node: CanvasNode) => void;
  onDeleteNode: (nodeId: string) => void;
  onPreviewMedia: (media: MediaPreviewState) => void;
  onOpenAssetPicker: (nodeId: string) => void;
}

interface InspectorDraft {
  kind: string;
  title: string;
  prompt: string;
  selectedModel: string;
  storyboard: StoryboardSpec;
  combatSpec: CombatNodeSpec;
  audioSpec: AudioNodeSpec;
}

interface TtsVoiceOption {
  id: string;
  name: string;
  styleTag?: string;
}

interface AudioLibraryTrack {
  id: string;
  name?: string;
  title?: string;
  category?: string;
  kind?: string;
  durationSec?: number;
  streamV2Url?: string;
  streamUrl?: string;
}

function buildDraft(n: CanvasNode): InspectorDraft {
  const sb = n.storyboard || {};
  const cb = n.combatSpec || {};
  const au = n.audioSpec || {};
  return {
    kind: n.kind || "image",
    title: n.title || "",
    prompt: n.prompt || "",
    selectedModel: n.selectedModel || kindMeta(n.kind).defaultModel,
    storyboard: {
      firstFrameNodeId: sb.firstFrameNodeId || "",
      lastFrameNodeId: sb.lastFrameNodeId || "",
      cameraMotion: sb.cameraMotion || DEFAULT_STORYBOARD.cameraMotion,
      shotSize: sb.shotSize || DEFAULT_STORYBOARD.shotSize,
      durationSec: sb.durationSec || DEFAULT_STORYBOARD.durationSec,
      aspectRatio: sb.aspectRatio || DEFAULT_STORYBOARD.aspectRatio,
      resolution: sb.resolution || DEFAULT_STORYBOARD.resolution,
      stylePreset: sb.stylePreset || DEFAULT_STORYBOARD.stylePreset,
    },
    combatSpec: {
      actionStyle: cb.actionStyle || DEFAULT_COMBAT_SPEC.actionStyle,
      weaponElement: cb.weaponElement || DEFAULT_COMBAT_SPEC.weaponElement,
      cameraMovement: cb.cameraMovement || DEFAULT_COMBAT_SPEC.cameraMovement,
      rhythm: cb.rhythm || DEFAULT_COMBAT_SPEC.rhythm,
      environment: cb.environment || DEFAULT_COMBAT_SPEC.environment,
      durationSec: cb.durationSec || DEFAULT_COMBAT_SPEC.durationSec,
    },
    audioSpec: {
      sourceType: au.sourceType || "tts",
      voiceId: au.voiceId || "",
      voiceName: au.voiceName || "",
      emotion: au.emotion || "自然叙事",
      speed: au.speed || 1.0,
      trackId: au.trackId || "",
      trackCategory: au.trackCategory || "",
    },
  };
}

export function CanvasInspector({
  room,
  storageMode,
  self,
  peers,
  quota,
  gatewayMeta,
  wsStatus,
  reconnectDelaySec,
  canEdit,
  activeNode,
  selectedCount,
  onClose,
  onFollowPeer,
  onSaveNode,
  onGenerateNode,
  onDuplicateNode,
  onToggleLock,
  onDeleteNode,
  onPreviewMedia,
  onOpenAssetPicker,
}: CanvasInspectorProps) {
  const modelListId = useId();
  const [draft, setDraft] = useState<InspectorDraft | null>(() => (activeNode ? buildDraft(activeNode) : null));
  const [submittingGen, setSubmittingGen] = useState(false);
  const [savingAssetVis, setSavingAssetVis] = useState<"" | "local" | "public">("");

  // TTS 音色列表 & 音乐音效库快捷搜索（用于配音/音效节点）
  const [ttsVoices, setTtsVoices] = useState<TtsVoiceOption[]>([]);
  const [audioSearchQ, setAudioSearchQ] = useState("");
  const [audioTracks, setAudioTracks] = useState<AudioLibraryTrack[]>([]);
  const [loadingTracks, setLoadingTracks] = useState(false);

  // 成片汇总节点的序列预览索引
  const [assemblyPlayIdx, setAssemblyPlayIdx] = useState(0);

  useEffect(() => {
    if (!activeNode) {
      setDraft(null);
      return;
    }
    setDraft(buildDraft(activeNode));
    setAssemblyPlayIdx(0);
  }, [
    activeNode?.id,
    activeNode?.lamport,
    activeNode?.kind,
    activeNode?.title,
    activeNode?.prompt,
    activeNode?.selectedModel,
    activeNode?.mediaUrl,
  ]);

  // 当选中音频节点时加载可用 TTS 音色与热门音效/BGM
  useEffect(() => {
    if (draft?.kind !== "audio") return;
    api
      .get<{ voices?: TtsVoiceOption[] }>("/api/v1/creation/tts/voices", {
        skipAuthPrompt: true,
        skipLicensePrompt: true,
      })
      .then((res) => {
        if (Array.isArray(res?.voices)) setTtsVoices(res.voices);
      })
      .catch(() => {});
  }, [draft?.kind]);

  const searchAudioLibrary = useCallback(async (qStr: string) => {
    setLoadingTracks(true);
    try {
      const res = await api.get<{ items?: AudioLibraryTrack[]; tracks?: AudioLibraryTrack[] }>(
        `/api/v1/creation/audio-library/v2${qs({ q: qStr.trim(), page: 1, pageSize: 8 })}`,
        { skipAuthPrompt: true, skipLicensePrompt: true }
      );
      const list = res?.items || res?.tracks || [];
      setAudioTracks(Array.isArray(list) ? list : []);
    } catch {
      setAudioTracks([]);
    } finally {
      setLoadingTracks(false);
    }
  }, []);

  useEffect(() => {
    if (draft?.kind === "audio" && draft.audioSpec.sourceType === "library") {
      void searchAudioLibrary(audioSearchQ);
    }
  }, [draft?.kind, draft?.audioSpec.sourceType, audioSearchQ, searchAudioLibrary]);

  // 本地参考图直接读入当前节点
  const [pickLocalImage, localImageInput] = useFilePicker(
    async (files) => {
      if (!files[0] || !activeNode) return;
      try {
        const dataUrl = await readFileAsDataUrl(files[0]);
        onSaveNode(activeNode.id, {
          title: activeNode.title,
          mediaUrl: dataUrl,
        });
        toast.success(`已载入本地参考图：${files[0].name}`);
      } catch (e) {
        toast.error("读取图片失败：" + errMsg(e));
      }
    },
    { accept: "image/*" }
  );

  // 一键存入花花图像资产库 / 音色资产库
  const handleSaveToAssetHub = async (visibility: "local" | "public") => {
    if (!activeNode?.mediaUrl) return;
    const isVoice = activeNode.kind === "audio";
    setSavingAssetVis(visibility);
    try {
      await api("/api/v1/assets/from-canvas", {
        method: "POST",
        body: {
          kind: isVoice ? "voice" : "image",
          name: activeNode.title || (isVoice ? "画布配音产物" : "画布图像产物"),
          category: isVoice
            ? "角色配音"
            : activeNode.kind === "character"
              ? "角色设定"
              : activeNode.kind === "scene"
                ? "场景原画"
                : "分镜参考",
          description: activeNode.textContent || `来自花花画布节点 ${activeNode.title}`,
          prompt: activeNode.prompt || "",
          recommendedModel: activeNode.producedModel || activeNode.selectedModel || "",
          canvasNodeKind: activeNode.kind,
          visibility,
          saveLocal: visibility === "local",
          mediaUrl: activeNode.mediaUrl,
          ...(isVoice ? { voiceMeta: { sampleText: activeNode.prompt || "" } } : {}),
        },
      });
      toast.success(
        visibility === "local"
          ? `已存入花花资产库（仅自己可见）`
          : `已共享至花花${isVoice ? "音色" : "图像"}资产库（所有人可用）`
      );
    } catch (e) {
      toast.error("存入资产库失败：" + errMsg(e));
    } finally {
      setSavingAssetVis("");
    }
  };

  const allNodes = useMemo(() => Object.values(room?.nodes || {}), [room?.nodes]);
  const allEdges = useMemo(() => Object.values(room?.edges || {}), [room?.edges]);

  const upstreamNodes = useMemo(() => {
    if (!activeNode) return [];
    const fromIds = allEdges.filter((e) => e.toId === activeNode.id).map((e) => e.fromId);
    return fromIds
      .map((id) => room?.nodes?.[id])
      .filter((n): n is CanvasNode => Boolean(n))
      .sort((a, b) => a.x - b.x || a.y - b.y);
  }, [activeNode, allEdges, room?.nodes]);

  const assemblySequence = useMemo(() => {
    if (!activeNode || activeNode.kind !== "assembly") return [];
    if (upstreamNodes.length > 0) return upstreamNodes;
    return allNodes
      .filter((n) => n.id !== activeNode.id)
      .sort((a, b) => a.x - b.x || a.y - b.y);
  }, [activeNode, upstreamNodes, allNodes]);

  const modelSuggestions = useMemo(() => {
    if (!draft) return [];
    const seen = new Set<string>();
    const list: Array<{ modelId: string; label: string }> = [];
    const push = (modelId: string | undefined, label?: string) => {
      const id = String(modelId || "").trim();
      if (!id || seen.has(id)) return;
      seen.add(id);
      list.push({ modelId: id, label: label || id });
    };
    const kMeta = kindMeta(draft.kind);
    push(kMeta.defaultModel, `${kMeta.defaultModel} (推荐默认)`);
    (gatewayMeta.models || [])
      .filter((m) => m.capability === kMeta.cap)
      .forEach((m) => push(m.modelId, m.label || m.modelId));
    (gatewayMeta.channels || []).forEach((c) => {
      if (c.defaultModel) push(c.defaultModel, `${c.defaultModel} (${c.name})`);
    });
    if (draft.selectedModel) push(draft.selectedModel, draft.selectedModel);
    return list;
  }, [draft, gatewayMeta.models, gatewayMeta.channels]);

  const frameRefOptions = useMemo(() => {
    const curId = activeNode?.id;
    return [
      { value: "", label: "自动读取上游连线图片节点" },
      ...allNodes
        .filter((x) => x.id !== curId && x.kind !== "audio" && x.kind !== "assembly")
        .map((x) => ({
          value: x.id,
          label: `${x.title}${x.mediaUrl ? " (已有图)" : ""}`,
        })),
    ];
  }, [allNodes, activeNode?.id]);

  const buildPatchFields = (d: InspectorDraft): NodePatchFields => {
    const fields: NodePatchFields = {
      kind: d.kind,
      title: d.title,
      prompt: d.prompt,
      selectedModel: d.selectedModel.trim(),
    };
    if (d.kind === "image" || d.kind === "video" || d.kind === "storyboard") {
      fields.storyboard = { ...d.storyboard };
    }
    if (d.kind === "combat") {
      fields.combatSpec = { ...d.combatSpec };
    }
    if (d.kind === "audio") {
      fields.audioSpec = { ...d.audioSpec };
    }
    return fields;
  };

  const exportAssemblyPackage = () => {
    if (!activeNode) return;
    const pkg = {
      title: room?.name || "花花画布分镜成片包",
      exportedAt: new Date().toISOString(),
      shotCount: assemblySequence.length,
      shots: assemblySequence.map((n, idx) => ({
        shotNo: idx + 1,
        nodeId: n.id,
        kind: n.kind,
        title: n.title,
        prompt: n.prompt,
        textContent: n.textContent || "",
        mediaUrl: n.mediaUrl || "",
        durationSec: n.storyboard?.durationSec || 5,
        aspectRatio: n.storyboard?.aspectRatio || "9:16",
      })),
    };
    const blob = new Blob([JSON.stringify(pkg, null, 2)], { type: "application/json" });
    saveBlob(blob, `${room?.name || "huahua-shots"}-成片分镜包.json`);
    toast.success("已导出分镜成片清单包");
  };

  const rMeta = roleMeta(self?.role);

  return (
    <aside className={s.inspector} data-canvas-ui="1">
      {localImageInput}
      <div className={s.inspectorHeader}>
        <div className="hh-row hh-gap-2" style={{ minWidth: 0 }}>
          <Sparkles size={15} style={{ color: "#D97706", flexShrink: 0 }} />
          <strong style={{ fontSize: 13.5 }}>节点检查器</strong>
          {selectedCount > 1 && <Badge tone="accent">已选 {selectedCount} 项</Badge>}
        </div>
        <IconButton size="sm" label="收起检查器" onClick={onClose}>
          <PanelRightClose size={15} />
        </IconButton>
      </div>

      <div className={s.inspectorScroll}>
        {/* 团队协作模式下展示在线协作者 */}
        {storageMode === "collab" && (
          <>
            <div className={s.inspectorSection}>
              <div className="hh-row hh-between">
                <span className="hh-small hh-strong" style={{ display: "inline-flex", alignItems: "center", gap: 6 }}>
                  <Users size={14} style={{ color: "#D97706" }} />
                  团队协作房间
                </span>
                <Badge tone={wsStatus === "open" ? rMeta.tone : "warning"}>
                  {wsStatus === "open" ? rMeta.label : `重连中 (${reconnectDelaySec}s)`}
                </Badge>
              </div>
              <div className={s.metaBox}>
                <div className={s.metaRow}>
                  <span className="hh-ellipsis">{room?.name || "协作房间"}</span>
                  <span>{quota ? `席位 ${quota.editorSeatsUsed}/${quota.maxCollabEditors}` : `${peers.length} 人在线`}</span>
                </div>
                {peers.length > 0 && (
                  <div className="hh-row-wrap hh-gap-1" style={{ marginTop: 4 }}>
                    {peers.map((p) => (
                      <button
                        key={p.peerId}
                        type="button"
                        className={s.pillBtn}
                        style={{ height: 24, padding: "0 8px", fontSize: 11 }}
                        title="点击跟随该成员画布视角"
                        onClick={() => onFollowPeer(p.peerId)}
                      >
                        <span
                          style={{
                            width: 7,
                            height: 7,
                            borderRadius: "50%",
                            background: p.color || "#D97706",
                          }}
                        />
                        <span>{p.displayName}</span>
                      </button>
                    ))}
                  </div>
                )}
              </div>
            </div>
            <Divider />
          </>
        )}

        {!activeNode || !draft ? (
          <EmptyState
            compact
            title="点击任一节点编辑参数"
            description="选中画布上的节点后，可在此调整提示词、绑定角色资产、强化打戏运镜、合成配音或直接触发生成。"
          />
        ) : (
          <div className={s.inspectorSection}>
            {/* 节点类型与标题 */}
            <div style={{ display: "grid", gridTemplateColumns: "118px minmax(0, 1fr)", gap: 8 }}>
              <Select
                size="sm"
                value={draft.kind}
                disabled={!canEdit}
                options={PRIMARY_NODE_KINDS.map((k) => ({
                  value: k,
                  label: NODE_KIND_META[k].shortLabel,
                }))}
                onChange={(e) => {
                  const newKind = e.target.value;
                  const newMeta = kindMeta(newKind);
                  setDraft((prev) =>
                    prev
                      ? {
                          ...prev,
                          kind: newKind,
                          selectedModel: newMeta.defaultModel,
                        }
                      : prev
                  );
                }}
              />
              <Input
                size="sm"
                value={draft.title}
                disabled={!canEdit}
                placeholder="输入节点标题"
                onChange={(e) => setDraft((prev) => (prev ? { ...prev, title: e.target.value } : prev))}
              />
            </div>

            {/* 上游连线输入提示 */}
            {upstreamNodes.length > 0 && (
              <div className={s.metaBox}>
                <span style={{ fontSize: 11.5, fontWeight: 650, color: "#9A4D0C" }}>
                  已自动接入 {upstreamNodes.length} 个上游节点输入：
                </span>
                <div className="hh-row-wrap hh-gap-1">
                  {upstreamNodes.map((un) => (
                    <Badge key={un.id} tone="neutral">
                      {kindMeta(un.kind).shortLabel} · {un.title}
                    </Badge>
                  ))}
                </div>
              </div>
            )}

            {/* 提示词 / 台词 / 剧本输入 */}
            <div>
              <label className={s.fieldMiniLabel}>
                {draft.kind === "audio"
                  ? "配音台词文本 / 音效说明"
                  : draft.kind === "combat"
                    ? "原始打戏动作描述（将自动强化为专业运镜词）"
                    : draft.kind === "script"
                      ? "剧本正文 / 核心分镜提示词"
                      : "画面与运镜提示词"}
              </label>
              <Textarea
                rows={4}
                value={draft.prompt}
                disabled={!canEdit}
                placeholder="输入你的镜头画面描述、人物动作或配音台词…"
                onChange={(e) => setDraft((prev) => (prev ? { ...prev, prompt: e.target.value } : prev))}
              />
            </div>

            {/* 角色 / 参考图节点专属：从花花资产库选取或上传本地图 */}
            {(draft.kind === "character" || draft.kind === "scene") && canEdit && (
              <div className={s.paramCard}>
                <span style={{ fontSize: 12, fontWeight: 700, color: "#9A4D0C" }}>
                  角色锚点与参考图来源
                </span>
                <div className="hh-row-wrap hh-gap-2">
                  <Button
                    size="sm"
                    variant="primary"
                    icon={<FolderKanban size={13} />}
                    onClick={() => onOpenAssetPicker(activeNode.id)}
                  >
                    从花花资产库选择
                  </Button>
                  <Button size="sm" variant="soft" icon={<UploadCloud size={13} />} onClick={pickLocalImage}>
                    上传本地参考图
                  </Button>
                </div>
              </div>
            )}

            {/* 打戏运镜强化节点专属参数 */}
            {draft.kind === "combat" && (
              <div className={s.paramCard}>
                <div className="hh-row hh-gap-1" style={{ fontSize: 12, fontWeight: 700, color: "#DC2626" }}>
                  <Swords size={14} />
                  <span>Seedance 打戏运镜强化参数</span>
                </div>
                <div className={s.paramGrid2}>
                  <div>
                    <label className={s.fieldMiniLabel}>动作流派</label>
                    <Select
                      size="sm"
                      disabled={!canEdit}
                      value={draft.combatSpec.actionStyle || "wuxia_sword"}
                      options={[
                        { value: "wuxia_sword", label: "武侠刀剑冷兵器" },
                        { value: "modern_mma", label: "现代近身格斗 MMA" },
                        { value: "super_chase", label: "高能超凡特效追逐" },
                        { value: "gun_tactical", label: "战术枪战掩体 CQB" },
                        { value: "xianxia_magic", label: "国风仙侠御剑法术" },
                      ]}
                      onChange={(e) =>
                        setDraft((prev) =>
                          prev
                            ? { ...prev, combatSpec: { ...prev.combatSpec, actionStyle: e.target.value } }
                            : prev
                        )
                      }
                    />
                  </div>
                  <div>
                    <label className={s.fieldMiniLabel}>单段时长 (秒)</label>
                    <Select
                      size="sm"
                      disabled={!canEdit}
                      value={String(draft.combatSpec.durationSec || 10)}
                      options={[
                        { value: "6", label: "6 秒极速交锋" },
                        { value: "10", label: "10 秒标准打戏" },
                        { value: "15", label: "15 秒完整连招" },
                      ]}
                      onChange={(e) =>
                        setDraft((prev) =>
                          prev
                            ? {
                                ...prev,
                                combatSpec: { ...prev.combatSpec, durationSec: Number(e.target.value) || 10 },
                              }
                            : prev
                        )
                      }
                    />
                  </div>
                </div>
                <div>
                  <label className={s.fieldMiniLabel}>兵器 / 元素特效</label>
                  <Input
                    size="sm"
                    disabled={!canEdit}
                    value={draft.combatSpec.weaponElement || ""}
                    placeholder="如：长剑火星、寒霜剑气、重拳气浪"
                    onChange={(e) =>
                      setDraft((prev) =>
                        prev
                          ? { ...prev, combatSpec: { ...prev.combatSpec, weaponElement: e.target.value } }
                          : prev
                      )
                    }
                  />
                </div>
                <div className={s.paramGrid2}>
                  <div>
                    <label className={s.fieldMiniLabel}>运镜调度</label>
                    <Select
                      size="sm"
                      disabled={!canEdit}
                      value={draft.combatSpec.cameraMovement || "贴身手持跟拍"}
                      options={[
                        "贴身手持跟拍",
                        "低角度仰拍压迫",
                        "360°环绕交锋",
                        "过肩轴线对招",
                        "急推刀锋大特写",
                      ].map((v) => ({ value: v, label: v }))}
                      onChange={(e) =>
                        setDraft((prev) =>
                          prev
                            ? { ...prev, combatSpec: { ...prev.combatSpec, cameraMovement: e.target.value } }
                            : prev
                        )
                      }
                    />
                  </div>
                  <div>
                    <label className={s.fieldMiniLabel}>战场环境</label>
                    <Input
                      size="sm"
                      disabled={!canEdit}
                      value={draft.combatSpec.environment || ""}
                      placeholder="如：暴雨屋脊 / 风雪古刹"
                      onChange={(e) =>
                        setDraft((prev) =>
                          prev
                            ? { ...prev, combatSpec: { ...prev.combatSpec, environment: e.target.value } }
                            : prev
                        )
                      }
                    />
                  </div>
                </div>
              </div>
            )}

            {/* AI 图像生成节点专属参数 */}
            {draft.kind === "image" && (
              <div className={s.paramCard}>
                <div className={s.paramGrid2}>
                  <div>
                    <label className={s.fieldMiniLabel}>画幅比例</label>
                    <Select
                      size="sm"
                      disabled={!canEdit}
                      value={draft.storyboard.aspectRatio || "9:16"}
                      options={ASPECT_RATIO_OPTIONS}
                      onChange={(e) =>
                        setDraft((prev) =>
                          prev
                            ? { ...prev, storyboard: { ...prev.storyboard, aspectRatio: e.target.value } }
                            : prev
                        )
                      }
                    />
                  </div>
                  <div>
                    <label className={s.fieldMiniLabel}>清晰度规格</label>
                    <Select
                      size="sm"
                      disabled={!canEdit}
                      value={draft.storyboard.resolution || "1080P"}
                      options={RESOLUTION_OPTIONS}
                      onChange={(e) =>
                        setDraft((prev) =>
                          prev
                            ? { ...prev, storyboard: { ...prev.storyboard, resolution: e.target.value } }
                            : prev
                        )
                      }
                    />
                  </div>
                </div>
                <div>
                  <label className={s.fieldMiniLabel}>画面风格偏好</label>
                  <Select
                    size="sm"
                    disabled={!canEdit}
                    value={draft.storyboard.stylePreset || "电影短剧写实"}
                    options={[
                      "电影短剧写实",
                      "国风修仙厚涂 CG",
                      "日式动漫电影感",
                      "高反差悬疑胶片",
                      "水墨武侠质感",
                    ].map((v) => ({ value: v, label: v }))}
                    onChange={(e) =>
                      setDraft((prev) =>
                        prev
                          ? { ...prev, storyboard: { ...prev.storyboard, stylePreset: e.target.value } }
                          : prev
                      )
                    }
                  />
                </div>
              </div>
            )}

            {/* AI 视频生成 / 分镜节点专属参数 */}
            {(draft.kind === "video" || draft.kind === "storyboard") && (
              <div className={s.paramCard}>
                <div className="hh-row hh-gap-1" style={{ fontSize: 12, fontWeight: 700, color: "#7C3AED" }}>
                  <Film size={14} />
                  <span>首尾帧与视频运镜控制</span>
                </div>
                <div>
                  <label className={s.fieldMiniLabel}>首帧参考节点</label>
                  <Select
                    size="sm"
                    disabled={!canEdit}
                    value={draft.storyboard.firstFrameNodeId || ""}
                    options={frameRefOptions}
                    onChange={(e) =>
                      setDraft((prev) =>
                        prev
                          ? { ...prev, storyboard: { ...prev.storyboard, firstFrameNodeId: e.target.value } }
                          : prev
                      )
                    }
                  />
                </div>
                <div className={s.paramGrid2}>
                  <div>
                    <label className={s.fieldMiniLabel}>运镜方式</label>
                    <Select
                      size="sm"
                      disabled={!canEdit}
                      value={draft.storyboard.cameraMotion || "推镜头"}
                      options={CAMERA_MOTIONS.map((m) => ({ value: m, label: m }))}
                      onChange={(e) =>
                        setDraft((prev) =>
                          prev
                            ? { ...prev, storyboard: { ...prev.storyboard, cameraMotion: e.target.value } }
                            : prev
                        )
                      }
                    />
                  </div>
                  <div>
                    <label className={s.fieldMiniLabel}>景别</label>
                    <Select
                      size="sm"
                      disabled={!canEdit}
                      value={draft.storyboard.shotSize || "中景"}
                      options={SHOT_SIZES.map((sz) => ({ value: sz, label: sz }))}
                      onChange={(e) =>
                        setDraft((prev) =>
                          prev
                            ? { ...prev, storyboard: { ...prev.storyboard, shotSize: e.target.value } }
                            : prev
                        )
                      }
                    />
                  </div>
                  <div>
                    <label className={s.fieldMiniLabel}>时长 (秒)</label>
                    <Select
                      size="sm"
                      disabled={!canEdit}
                      value={String(draft.storyboard.durationSec || 5)}
                      options={[
                        { value: "5", label: "5 秒" },
                        { value: "10", label: "10 秒" },
                        { value: "15", label: "15 秒" },
                      ]}
                      onChange={(e) =>
                        setDraft((prev) =>
                          prev
                            ? {
                                ...prev,
                                storyboard: { ...prev.storyboard, durationSec: Number(e.target.value) || 5 },
                              }
                            : prev
                        )
                      }
                    />
                  </div>
                  <div>
                    <label className={s.fieldMiniLabel}>画幅比例</label>
                    <Select
                      size="sm"
                      disabled={!canEdit}
                      value={draft.storyboard.aspectRatio || "9:16"}
                      options={ASPECT_RATIO_OPTIONS}
                      onChange={(e) =>
                        setDraft((prev) =>
                          prev
                            ? { ...prev, storyboard: { ...prev.storyboard, aspectRatio: e.target.value } }
                            : prev
                        )
                      }
                    />
                  </div>
                </div>
              </div>
            )}

            {/* 配音 / 音效节点专属参数：TTS 合成 + 2.6万+音乐音效库直选 */}
            {draft.kind === "audio" && (
              <div className={s.paramCard}>
                <div className="hh-row hh-between">
                  <span className="hh-row hh-gap-1" style={{ fontSize: 12, fontWeight: 700, color: "#059669" }}>
                    <AudioLines size={14} />
                    <span>配音与音效来源</span>
                  </span>
                  <Button
                    size="sm"
                    variant="ghost"
                    icon={<FolderKanban size={12} />}
                    onClick={() => onOpenAssetPicker(activeNode.id)}
                  >
                    音色资产库
                  </Button>
                </div>

                <Segmented<"tts" | "library">
                  value={draft.audioSpec.sourceType === "library" ? "library" : "tts"}
                  onChange={(val) =>
                    setDraft((prev) =>
                      prev ? { ...prev, audioSpec: { ...prev.audioSpec, sourceType: val } } : prev
                    )
                  }
                  items={[
                    { value: "tts", label: "TTS 角色配音" },
                    { value: "library", label: "音乐 / 音效库" },
                  ]}
                />

                {draft.audioSpec.sourceType === "library" ? (
                  <div className="hh-col hh-gap-2">
                    <SearchInput
                      size="sm"
                      value={audioSearchQ}
                      onChange={setAudioSearchQ}
                      placeholder="搜索战鼓、雨声、悬疑 BGM、刀剑音效…"
                    />
                    <div className="hh-col hh-gap-1" style={{ maxHeight: 180, overflowY: "auto" }}>
                      {loadingTracks ? (
                        <span className="hh-xs hh-subtle">正在检索花花音效库…</span>
                      ) : audioTracks.length === 0 ? (
                        <span className="hh-xs hh-subtle">输入关键词检索内置音乐音效曲目</span>
                      ) : (
                        audioTracks.map((tr) => {
                          const streamPath =
                            tr.streamV2Url ||
                            tr.streamUrl ||
                            `/api/v1/creation/audio-library/stream-v2/${encodeURIComponent(tr.id)}`;
                          const trackName = tr.title || tr.name || tr.id;
                          return (
                            <div
                              key={tr.id}
                              style={{
                                padding: "7px 9px",
                                borderRadius: 8,
                                background: "#FFFFFF",
                                border: "1px solid var(--hc-border)",
                                display: "flex",
                                alignItems: "center",
                                justifyContent: "space-between",
                                gap: 8,
                              }}
                            >
                              <div className="hh-col" style={{ minWidth: 0, flex: 1 }}>
                                <strong className="hh-xs hh-ellipsis">{trackName}</strong>
                                <span style={{ fontSize: 10.5, color: "var(--hc-text-3)" }}>
                                  {tr.category || tr.kind || "音效"}
                                  {tr.durationSec ? ` · ${Math.round(tr.durationSec)}s` : ""}
                                </span>
                              </div>
                              <Button
                                size="sm"
                                variant="soft"
                                icon={<Music size={12} />}
                                onClick={() => {
                                  onSaveNode(activeNode.id, {
                                    title: trackName,
                                    mediaUrl: streamPath,
                                    audioSpec: {
                                      ...draft.audioSpec,
                                      sourceType: "library",
                                      trackId: tr.id,
                                      trackCategory: tr.category || "",
                                    },
                                  });
                                  toast.success(`已选用音轨「${trackName}」`);
                                }}
                              >
                                选用
                              </Button>
                            </div>
                          );
                        })
                      )}
                    </div>
                  </div>
                ) : (
                  <div className={s.paramGrid2}>
                    <div>
                      <label className={s.fieldMiniLabel}>配音音色</label>
                      <Select
                        size="sm"
                        disabled={!canEdit}
                        value={draft.audioSpec.voiceId || ""}
                        options={[
                          { value: "", label: "默认标准叙事声线" },
                          ...ttsVoices.map((v) => ({
                            value: v.id,
                            label: `${v.name}${v.styleTag ? ` (${v.styleTag})` : ""}`,
                          })),
                        ]}
                        onChange={(e) =>
                          setDraft((prev) =>
                            prev
                              ? { ...prev, audioSpec: { ...prev.audioSpec, voiceId: e.target.value } }
                              : prev
                          )
                        }
                      />
                    </div>
                    <div>
                      <label className={s.fieldMiniLabel}>语气情绪</label>
                      <Select
                        size="sm"
                        disabled={!canEdit}
                        value={draft.audioSpec.emotion || "自然叙事"}
                        options={["自然叙事", "冷冽凌厉", "温柔深情", "紧张悬疑", "热血高燃"].map((v) => ({
                          value: v,
                          label: v,
                        }))}
                        onChange={(e) =>
                          setDraft((prev) =>
                            prev
                              ? { ...prev, audioSpec: { ...prev.audioSpec, emotion: e.target.value } }
                              : prev
                          )
                        }
                      />
                    </div>
                  </div>
                )}
              </div>
            )}

            {/* 成片汇总节点专属：按序预览镜头 & 一键打开花花剪辑 */}
            {draft.kind === "assembly" && (
              <div className={s.paramCard}>
                <div className="hh-row hh-between">
                  <span className="hh-row hh-gap-1" style={{ fontSize: 12, fontWeight: 700, color: "#B45309" }}>
                    <Layers size={14} />
                    <span>成片序列预览 ({assemblySequence.length} 镜头)</span>
                  </span>
                  <Button size="sm" variant="ghost" icon={<Download size={12} />} onClick={exportAssemblyPackage}>
                    导出分镜包
                  </Button>
                </div>

                {assemblySequence.length === 0 ? (
                  <span className="hh-xs hh-subtle">
                    将上游图像、视频与配音节点连入本节点后，即可按序预览并一键送往花花剪辑。
                  </span>
                ) : (
                  <>
                    {(() => {
                      const curShot = assemblySequence[Math.min(assemblyPlayIdx, assemblySequence.length - 1)];
                      const curUrl = authMediaUrl(curShot?.mediaUrl);
                      return (
                        <div className="hh-col hh-gap-2">
                          {curUrl && !/\.(wav|mp3|ogg|m4a)(\?|$)/i.test(curShot.mediaUrl || "") && (
                            <div className={s.nodeMediaBox} style={{ margin: 0 }}>
                              {/\.(mp4|webm)(\?|$)/i.test(curShot.mediaUrl || "") ? (
                                <video controls autoPlay muted src={curUrl} />
                              ) : (
                                <img src={curUrl} alt={curShot.title} />
                              )}
                            </div>
                          )}
                          <div className="hh-row-wrap hh-gap-1">
                            {assemblySequence.map((sh, idx) => (
                              <button
                                key={sh.id}
                                type="button"
                                className={s.filterPill}
                                style={
                                  idx === assemblyPlayIdx
                                    ? { background: "#D97706", borderColor: "#D97706", color: "#FFFFFF", height: 25 }
                                    : { height: 25 }
                                }
                                onClick={() => setAssemblyPlayIdx(idx)}
                              >
                                #{idx + 1} {sh.title.slice(0, 8)}
                              </button>
                            ))}
                          </div>
                        </div>
                      );
                    })()}
                  </>
                )}

                <div className="hh-row-wrap hh-gap-2" style={{ marginTop: 4 }}>
                  <Button
                    size="sm"
                    variant="primary"
                    icon={<Scissors size={13} />}
                    onClick={() => navigate("codex-edit")}
                  >
                    打开花花剪辑
                  </Button>
                  <Button
                    size="sm"
                    variant="soft"
                    icon={<Film size={13} />}
                    onClick={() => navigate("drama-roughcut")}
                  >
                    前往剧集粗剪
                  </Button>
                </div>
              </div>
            )}

            {/* 选用模型（所有 AI 模型由花花后台统一管理调度，此处仅选模型标识） */}
            {draft.kind !== "assembly" && draft.kind !== "combat" && (
              <div>
                <label className={s.fieldMiniLabel}>生成模型（由花花云端算力网关统一调度）</label>
                <Input
                  size="sm"
                  list={modelListId}
                  disabled={!canEdit}
                  value={draft.selectedModel}
                  placeholder="输入或选择模型，如 jimeng-image-3.0 / doubao-seedance-2.0"
                  onChange={(e) => setDraft((prev) => (prev ? { ...prev, selectedModel: e.target.value } : prev))}
                />
                <datalist id={modelListId}>
                  {modelSuggestions.map((m) => (
                    <option key={m.modelId} value={m.modelId}>
                      {m.label}
                    </option>
                  ))}
                </datalist>
              </div>
            )}

            {/* 产物信息与一键入库花花资产库 */}
            {(activeNode.mediaUrl || activeNode.producedModel) && (
              <div className={s.metaBox}>
                <div className={s.metaRow}>
                  <span>当前产物</span>
                  <code className="hh-xs hh-ellipsis" style={{ maxWidth: 185 }}>
                    {activeNode.producedModel || "已就绪"}
                  </code>
                </div>
                {activeNode.mediaMeta && (
                  <div className={s.metaRow}>
                    <span>媒体规格</span>
                    <span className="hh-xs hh-mono">
                      {[
                        activeNode.mediaMeta.width && activeNode.mediaMeta.height
                          ? `${activeNode.mediaMeta.width}×${activeNode.mediaMeta.height}`
                          : "",
                        activeNode.mediaMeta.durationSec ? `${activeNode.mediaMeta.durationSec}s` : "",
                        activeNode.mediaMeta.sizeBytes ? fmtBytes(activeNode.mediaMeta.sizeBytes) : "",
                      ]
                        .filter(Boolean)
                        .join(" · ") || "标准"}
                    </span>
                  </div>
                )}

                {activeNode.mediaUrl && (
                  <div className="hh-row-wrap hh-gap-1" style={{ marginTop: 6 }}>
                    {activeNode.kind !== "audio" && (
                      <Button
                        size="sm"
                        variant="ghost"
                        icon={<Maximize2 size={12} />}
                        onClick={() =>
                          onPreviewMedia({
                            title: activeNode.title,
                            url: authMediaUrl(activeNode.mediaUrl),
                            kind: /\.(mp4|webm)(\?|$)/i.test(activeNode.mediaUrl || "") ? "video" : "image",
                            prompt: activeNode.prompt,
                          })
                        }
                      >
                        放大预览
                      </Button>
                    )}
                    {!/\.(mp4|webm)(\?|$)/i.test(activeNode.mediaUrl || "") && (
                      <>
                        <Button
                          size="sm"
                          variant="soft"
                          icon={<HardDrive size={12} />}
                          loading={savingAssetVis === "local"}
                          disabled={Boolean(savingAssetVis)}
                          onClick={() => void handleSaveToAssetHub("local")}
                        >
                          存为私密资产
                        </Button>
                        <Button
                          size="sm"
                          variant="secondary"
                          icon={<Globe2 size={12} />}
                          loading={savingAssetVis === "public"}
                          disabled={Boolean(savingAssetVis)}
                          onClick={() => void handleSaveToAssetHub("public")}
                        >
                          共享到资产库
                        </Button>
                      </>
                    )}
                  </div>
                )}
              </div>
            )}

            {/* 主执行按钮栏 */}
            {canEdit ? (
              <div className={s.inspectorActions}>
                <Button
                  size="sm"
                  variant="primary"
                  icon={<Play size={13} />}
                  loading={submittingGen}
                  disabled={activeNode.status === "generating"}
                  onClick={async () => {
                    setSubmittingGen(true);
                    try {
                      await onGenerateNode(activeNode.id, buildPatchFields(draft));
                    } finally {
                      setSubmittingGen(false);
                    }
                  }}
                >
                  {activeNode.status === "generating"
                    ? "正在生成…"
                    : draft.kind === "combat"
                      ? "强化打戏运镜"
                      : draft.kind === "assembly"
                        ? "更新成片汇总"
                        : "立即生成节点"}
                </Button>
                <Button size="sm" icon={<Save size={13} />} onClick={() => onSaveNode(activeNode.id, buildPatchFields(draft))}>
                  保存属性
                </Button>
                <Button size="sm" variant="soft" icon={<Copy size={13} />} onClick={() => onDuplicateNode(activeNode.id)}>
                  复制
                </Button>
                <Button
                  size="sm"
                  icon={activeNode.lockedBy ? <Unlock size={13} /> : <Lock size={13} />}
                  onClick={() => onToggleLock(activeNode)}
                >
                  {activeNode.lockedBy ? "解锁" : "锁定"}
                </Button>
                <Button
                  size="sm"
                  variant="danger-ghost"
                  icon={<Trash2 size={13} />}
                  onClick={() => onDeleteNode(activeNode.id)}
                >
                  删除
                </Button>
              </div>
            ) : (
              <Alert tone="warning" title="只读浏览权限">
                当前角色为只读或批注者，节点参数修改与生成操作已受保护。
              </Alert>
            )}
          </div>
        )}
      </div>
    </aside>
  );
}
