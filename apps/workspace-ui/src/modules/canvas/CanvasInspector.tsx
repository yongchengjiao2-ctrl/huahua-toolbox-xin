import { useEffect, useId, useMemo, useState } from "react";
import {
  Clapperboard,
  Film,
  HardDrive,
  Lock,
  Maximize2,
  Save,
  Share2,
  Sparkles,
  Trash2,
  Unlock,
  Users,
  Wifi,
  WifiOff,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import { fmtBytes } from "@/core/format";
import { Alert, Badge, Button, Divider, EmptyState, Input, Select, Textarea, toast } from "@/ui";
import {
  ASPECT_RATIOS,
  CAMERA_MOTIONS,
  DEFAULT_STORYBOARD,
  NODE_KINDS,
  NODE_KIND_META,
  SHOT_SIZES,
  kindMeta,
  roleMeta,
  type CanvasNode,
  type CollabQuota,
  type MediaPreviewState,
  type Peer,
  type RoomState,
  type SelfInfo,
  type StoryboardSpec,
  type WsConnStatus,
  type YingceMeta,
} from "./types";
import type { NodePatchFields } from "./useCanvasController";
import s from "./canvas.module.css";

interface CanvasInspectorProps {
  room: RoomState | null;
  self: SelfInfo | null;
  peers: Peer[];
  quota: CollabQuota | null;
  yingceMeta: YingceMeta;
  wsStatus: WsConnStatus;
  reconnectDelaySec: number;
  canEdit: boolean;
  activeNode: CanvasNode | null;
  selectedCount: number;
  pendingModelFill: { model: string; nonce: number } | null;
  onFollowPeer: (peerId: string) => void;
  onSaveNode: (nodeId: string, fields: NodePatchFields) => void;
  onGenerateNode: (nodeId: string, fields: NodePatchFields) => Promise<void>;
  onToggleLock: (node: CanvasNode) => void;
  onDeleteNode: (nodeId: string) => void;
  onPreviewMedia: (media: MediaPreviewState) => void;
}

interface InspectorDraft {
  kind: string;
  title: string;
  prompt: string;
  selectedModel: string;
  selectedChannelId: string;
  storyboard: StoryboardSpec;
}

function buildDraft(n: CanvasNode): InspectorDraft {
  const sb = n.storyboard || {};
  return {
    kind: n.kind || "storyboard",
    title: n.title || "",
    prompt: n.prompt || "",
    selectedModel: n.selectedModel || "",
    selectedChannelId: n.selectedChannelId || "",
    storyboard: {
      firstFrameNodeId: sb.firstFrameNodeId || "",
      lastFrameNodeId: sb.lastFrameNodeId || "",
      cameraMotion: sb.cameraMotion || DEFAULT_STORYBOARD.cameraMotion,
      shotSize: sb.shotSize || DEFAULT_STORYBOARD.shotSize,
      durationSec: sb.durationSec || DEFAULT_STORYBOARD.durationSec,
      aspectRatio: sb.aspectRatio || DEFAULT_STORYBOARD.aspectRatio,
    },
  };
}

export function CanvasInspector({
  room,
  self,
  peers,
  quota,
  yingceMeta,
  wsStatus,
  reconnectDelaySec,
  canEdit,
  activeNode,
  selectedCount,
  pendingModelFill,
  onFollowPeer,
  onSaveNode,
  onGenerateNode,
  onToggleLock,
  onDeleteNode,
  onPreviewMedia,
}: CanvasInspectorProps) {
  const modelListId = useId();
  const [draft, setDraft] = useState<InspectorDraft | null>(() => (activeNode ? buildDraft(activeNode) : null));
  const [submittingGen, setSubmittingGen] = useState(false);
  const [savingAssetVis, setSavingAssetVis] = useState<"" | "local" | "public">("");

  const handleSaveToAssetHub = async (visibility: "local" | "public") => {
    if (!activeNode?.mediaUrl) return;
    const isVoice = activeNode.kind === "audio";
    setSavingAssetVis(visibility);
    try {
      await api("/api/v1/assets/from-canvas", {
        method: "POST",
        body: {
          kind: isVoice ? "voice" : "image",
          name: activeNode.title || (isVoice ? "画布声音节点" : "画布资产图"),
          category: isVoice
            ? "角色配音"
            : activeNode.kind === "character"
              ? "角色设定"
              : activeNode.kind === "scene"
                ? "场景原画"
                : "分镜参考",
          description: activeNode.textContent || `来自画布节点 ${activeNode.title}`,
          prompt: activeNode.prompt || "",
          recommendedModel: activeNode.selectedModel || activeNode.producedModel || "",
          canvasNodeKind: activeNode.kind,
          visibility,
          saveLocal: visibility === "local",
          mediaUrl: activeNode.mediaUrl,
          ...(isVoice ? { voiceMeta: { sampleText: activeNode.prompt || activeNode.textContent || "" } } : {}),
        },
      });
      toast.success(
        visibility === "local"
          ? `已将「${activeNode.title}」留存到本地资产库（仅自己可见）`
          : `已将「${activeNode.title}」分享到共享${isVoice ? "声音库" : "资产图库"}！`
      );
    } catch (e) {
      toast.error("存入资产库失败：" + errMsg(e));
    } finally {
      setSavingAssetVis("");
    }
  };

  // 当选中节点切换或远端字段更新时同步草稿
  useEffect(() => {
    if (!activeNode) {
      setDraft(null);
      return;
    }
    setDraft(buildDraft(activeNode));
  }, [
    activeNode?.id,
    activeNode?.lamport,
    activeNode?.kind,
    activeNode?.title,
    activeNode?.prompt,
    activeNode?.selectedModel,
    activeNode?.selectedChannelId,
    activeNode?.storyboard?.firstFrameNodeId,
    activeNode?.storyboard?.lastFrameNodeId,
    activeNode?.storyboard?.cameraMotion,
    activeNode?.storyboard?.shotSize,
    activeNode?.storyboard?.durationSec,
    activeNode?.storyboard?.aspectRatio,
  ]);

  // 渠道测连点击发现模型 -> 自动回填到当前节点选用模型
  useEffect(() => {
    if (!pendingModelFill || !canEdit) return;
    setDraft((prev) => (prev ? { ...prev, selectedModel: pendingModelFill.model } : prev));
  }, [pendingModelFill, canEdit]);

  const allNodes = useMemo(() => Object.values(room?.nodes || {}), [room?.nodes]);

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
    const allPresets = yingceMeta.models || [];
    allPresets
      .filter((m) => m.capability === kMeta.cap)
      .forEach((m) => push(m.modelId, `${m.label} (${m.basePoints || 6}分)`));
    (yingceMeta.discoveredModels || []).forEach((mid) => push(mid, `${mid} (探测发现)`));
    (yingceMeta.channels || []).forEach((c) => {
      if (c.defaultModel) push(c.defaultModel, `${c.defaultModel} (渠道默认: ${c.name})`);
    });
    allPresets.forEach((m) => push(m.modelId, `${m.label} (${m.basePoints || 6}分)`));
    if (draft.selectedModel) push(draft.selectedModel, draft.selectedModel);
    return list;
  }, [draft?.kind, draft?.selectedModel, yingceMeta.models, yingceMeta.discoveredModels, yingceMeta.channels]);

  const channelOptions = useMemo(() => {
    const enabled = (yingceMeta.channels || []).filter((c) => c.enabled);
    return [
      { value: "", label: "自动路由 (优先个人BYOK零扣分 -> 系统渠道)" },
      ...enabled.map((c) => ({
        value: c.id,
        label: `${c.scope === "user" ? "[BYOK零扣分] " : "[系统] "}${c.name}`,
      })),
    ];
  }, [yingceMeta.channels]);

  const frameRefOptions = useMemo(() => {
    const curId = activeNode?.id;
    return [
      { value: "", label: "(不绑定)" },
      ...allNodes
        .filter((x) => x.id !== curId)
        .map((x) => ({
          value: x.id,
          label: `${x.title}${x.mediaUrl ? " (含图)" : ""}`,
        })),
    ];
  }, [allNodes, activeNode?.id]);

  const buildPatchFields = (d: InspectorDraft): NodePatchFields => {
    const fields: NodePatchFields = {
      kind: d.kind,
      title: d.title,
      prompt: d.prompt,
      selectedModel: d.selectedModel.trim(),
      selectedChannelId: d.selectedChannelId,
    };
    if (d.kind === "storyboard") {
      fields.storyboard = {
        firstFrameNodeId: d.storyboard.firstFrameNodeId || "",
        lastFrameNodeId: d.storyboard.lastFrameNodeId || "",
        cameraMotion: d.storyboard.cameraMotion || "推镜头",
        shotSize: d.storyboard.shotSize || "中景",
        durationSec: Math.max(1, Math.min(30, Number(d.storyboard.durationSec) || 5)),
        aspectRatio: d.storyboard.aspectRatio || "16:9",
      };
    }
    return fields;
  };

  const rMeta = roleMeta(self?.role);
  const RoleIcon = rMeta.Icon;
  const pluginCount =
    room?.yingceBound?.pluginCount || yingceMeta.stats?.totalPlugins || yingceMeta.plugins.length || 0;

  return (
    <aside className={s.inspector}>
      <div className={s.inspectorScroll}>
        {/* 协同房间与席位 */}
        <div className={s.inspectorSection}>
          <div className={s.inspectorSectionHead}>
            <div className={s.inspectorTitle}>
              <Users />
              <span>协同房间与席位</span>
            </div>
            {wsStatus === "open" ? (
              <Badge tone={rMeta.tone} icon={<RoleIcon size={12} />} title={rMeta.desc}>
                {rMeta.label} ({self?.role || "editor"})
              </Badge>
            ) : wsStatus === "reconnecting" ? (
              <Badge tone="warning" icon={<WifiOff size={12} />}>
                重连中 ({reconnectDelaySec}s)…
              </Badge>
            ) : wsStatus === "connecting" ? (
              <Badge tone="info" icon={<Wifi size={12} />}>
                连接中…
              </Badge>
            ) : (
              <Badge tone="danger" icon={<WifiOff size={12} />}>
                已断开
              </Badge>
            )}
          </div>

          <div className={s.metaBox}>
            {room ? (
              <>
                <div className={s.metaRow}>
                  <span className="hh-strong hh-ellipsis" title={room.name}>
                    {room.name}
                  </span>
                  <code className="hh-xs">#{room.lamport}</code>
                </div>
                <div className={s.metaRow}>
                  <span>编辑席位</span>
                  <code className="hh-xs">
                    {quota ? `${quota.editorSeatsUsed}/${quota.maxCollabEditors} (${quota.planName})` : "-"}
                  </code>
                </div>
                <div className={s.metaRow}>
                  <span>影策协议库</span>
                  <code className="hh-xs">{pluginCount} 个插件就绪</code>
                </div>
              </>
            ) : (
              <span className="hh-subtle">正在连接实时协作总线…</span>
            )}
          </div>

          <div>
            <div className="hh-between" style={{ marginBottom: 4 }}>
              <span className="hh-small hh-strong">在线协作者 ({peers.length})</span>
              <span className="hh-xs hh-subtle">点击成员跟随视角</span>
            </div>
            <div className={s.peerList}>
              {peers.length === 0 ? (
                <div className="hh-xs hh-subtle" style={{ padding: "4px 2px" }}>
                  等待成员加入…
                </div>
              ) : (
                peers.map((p) => {
                  const isMe = Boolean(self && p.peerId === self.peerId);
                  return (
                    <button
                      key={p.peerId}
                      type="button"
                      className={s.peerItem}
                      title={`点击定位到 ${p.displayName} 的画布视角`}
                      onClick={() => onFollowPeer(p.peerId)}
                    >
                      <span className="hh-row hh-grow" style={{ minWidth: 0 }}>
                        <span className={s.peerDot} style={{ background: p.color || "var(--accent)" }} />
                        <span className="hh-small hh-ellipsis">
                          {p.displayName}
                          {isMe ? " (我)" : ""}
                        </span>
                      </span>
                      <code className="hh-xs">{p.role || "editor"}</code>
                    </button>
                  );
                })
              )}
            </div>
          </div>
        </div>

        <Divider />

        {/* 节点属性与模型生成检查器 */}
        <div className={s.inspectorSection}>
          <div className={s.inspectorSectionHead}>
            <div className={s.inspectorTitle}>
              <Clapperboard />
              <span>节点属性与模型生成</span>
            </div>
            {selectedCount > 1 && <Badge tone="accent">已选 {selectedCount} 项</Badge>}
          </div>

          {!activeNode || !draft ? (
            <EmptyState
              compact
              title="未选中节点"
              description="点击画布上的节点卡片查看属性，或从左上角快捷栏新建节点。"
            />
          ) : (
            <div className="hh-col" style={{ gap: 10 }}>
              {/* 类型 + 标题 */}
              <div style={{ display: "grid", gridTemplateColumns: "102px minmax(0, 1fr)", gap: 6 }}>
                <Select
                  size="sm"
                  value={draft.kind}
                  disabled={!canEdit}
                  options={NODE_KINDS.map((k) => ({ value: k, label: NODE_KIND_META[k].label }))}
                  onChange={(e) => {
                    const newKind = e.target.value;
                    const newMeta = kindMeta(newKind);
                    setDraft((prev) =>
                      prev
                        ? {
                            ...prev,
                            kind: newKind,
                            selectedModel: newMeta.defaultModel,
                            storyboard:
                              newKind === "storyboard" ? prev.storyboard || { ...DEFAULT_STORYBOARD } : prev.storyboard,
                          }
                        : prev
                    );
                  }}
                />
                <Input
                  size="sm"
                  value={draft.title}
                  disabled={!canEdit}
                  placeholder="节点标题"
                  onChange={(e) => setDraft((prev) => (prev ? { ...prev, title: e.target.value } : prev))}
                />
              </div>

              {/* 提示词 */}
              <div>
                <label className={s.fieldMiniLabel}>提示词 / 正文内容</label>
                <Textarea
                  rows={3}
                  value={draft.prompt}
                  disabled={!canEdit}
                  placeholder="输入画面描述、台词或生成指令…"
                  onChange={(e) => setDraft((prev) => (prev ? { ...prev, prompt: e.target.value } : prev))}
                />
              </div>

              {/* 分镜首尾帧与运镜参数 */}
              {draft.kind === "storyboard" && (
                <div className={s.storyboardCard}>
                  <div className={s.storyboardHead}>
                    <Film />
                    <span>分镜卡首尾帧与运镜参数</span>
                  </div>
                  <div className={s.storyboardGrid}>
                    <div>
                      <label className={s.fieldMiniLabel}>首帧引用</label>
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
                    <div>
                      <label className={s.fieldMiniLabel}>尾帧引用</label>
                      <Select
                        size="sm"
                        disabled={!canEdit}
                        value={draft.storyboard.lastFrameNodeId || ""}
                        options={frameRefOptions}
                        onChange={(e) =>
                          setDraft((prev) =>
                            prev
                              ? { ...prev, storyboard: { ...prev.storyboard, lastFrameNodeId: e.target.value } }
                              : prev
                          )
                        }
                      />
                    </div>
                    <div>
                      <label className={s.fieldMiniLabel}>运镜调度</label>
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
                      <Input
                        size="sm"
                        type="number"
                        min={1}
                        max={30}
                        disabled={!canEdit}
                        value={draft.storyboard.durationSec ?? 5}
                        onChange={(e) =>
                          setDraft((prev) =>
                            prev
                              ? {
                                  ...prev,
                                  storyboard: {
                                    ...prev.storyboard,
                                    durationSec: Math.max(1, parseInt(e.target.value || "5", 10) || 5),
                                  },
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
                        value={draft.storyboard.aspectRatio || "16:9"}
                        options={ASPECT_RATIOS.map((ar) => ({ value: ar, label: ar }))}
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

              {/* 选用模型 */}
              <div>
                <label className={s.fieldMiniLabel}>选用模型（支持预设下拉或输入自定义模型 ID）</label>
                <Input
                  size="sm"
                  list={modelListId}
                  disabled={!canEdit}
                  value={draft.selectedModel}
                  placeholder="如 gpt-4o / deepseek-chat / doubao-seedance-2.0"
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

              {/* 算力路由渠道 */}
              <div>
                <label className={s.fieldMiniLabel}>算力路由渠道</label>
                <Select
                  size="sm"
                  disabled={!canEdit}
                  value={draft.selectedChannelId}
                  options={channelOptions}
                  onChange={(e) => setDraft((prev) => (prev ? { ...prev, selectedChannelId: e.target.value } : prev))}
                />
              </div>

              {/* 产出模型与产物规格 */}
              <div className={s.metaBox}>
                <div className={s.metaRow}>
                  <span>产出模型</span>
                  <code className="hh-xs hh-ellipsis" style={{ maxWidth: 180 }}>
                    {activeNode.producedModel || "待生成"}
                  </code>
                </div>
                {activeNode.mediaMeta && (
                  <div className={s.metaRow}>
                    <span>产物规格</span>
                    <span className="hh-xs hh-mono">
                      {[
                        activeNode.mediaMeta.width && activeNode.mediaMeta.height
                          ? `${activeNode.mediaMeta.width}×${activeNode.mediaMeta.height}`
                          : "",
                        activeNode.mediaMeta.durationSec ? `${activeNode.mediaMeta.durationSec}s` : "",
                        activeNode.mediaMeta.sizeBytes ? fmtBytes(activeNode.mediaMeta.sizeBytes) : "",
                      ]
                        .filter(Boolean)
                        .join(" · ") || "—"}
                    </span>
                  </div>
                )}
                {activeNode.mediaUrl && (
                  <div className="hh-row-wrap hh-gap-1" style={{ marginTop: 6 }}>
                    {activeNode.kind !== "audio" && (
                      <Button
                        size="sm"
                        variant="ghost"
                        icon={<Maximize2 size={13} />}
                        onClick={() =>
                          onPreviewMedia({
                            title: activeNode.title,
                            url: authMediaUrl(activeNode.mediaUrl),
                            kind: /\.(mp4|webm)(\?|$)/i.test(activeNode.mediaUrl || "") ? "video" : "image",
                          })
                        }
                      >
                        高清预览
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
                          title="留存此画布产物到我的本地私存资产库"
                        >
                          留存本地库
                        </Button>
                        <Button
                          size="sm"
                          variant="secondary"
                          icon={<Share2 size={12} />}
                          loading={savingAssetVis === "public"}
                          disabled={Boolean(savingAssetVis)}
                          onClick={() => void handleSaveToAssetHub("public")}
                          title="分享此画布产物到团队/社区共享资产库"
                        >
                          分享到资产库
                        </Button>
                      </>
                    )}
                  </div>
                )}
              </div>

              {/* 操作按钮区 */}
              {canEdit ? (
                <div className={s.inspectorActions}>
                  <Button
                    size="sm"
                    variant="primary"
                    icon={<Sparkles />}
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
                    {activeNode.status === "generating" ? "生成中…" : "生成此节点"}
                  </Button>
                  <Button
                    size="sm"
                    icon={<Save />}
                    onClick={() => onSaveNode(activeNode.id, buildPatchFields(draft))}
                  >
                    同步属性
                  </Button>
                  <Button
                    size="sm"
                    icon={activeNode.lockedBy ? <Unlock /> : <Lock />}
                    onClick={() => onToggleLock(activeNode)}
                  >
                    {activeNode.lockedBy ? "解锁" : "锁定"}
                  </Button>
                  <Button
                    size="sm"
                    variant="danger-ghost"
                    icon={<Trash2 />}
                    title="删除当前节点（支持 Ctrl+Z 撤销）"
                    onClick={() => onDeleteNode(activeNode.id)}
                  >
                    删除
                  </Button>
                </div>
              ) : (
                <Alert tone="warning" title="只读 / 批注权限">
                  当前角色不可修改节点或发起生成，写操作受服务端保护。
                </Alert>
              )}
            </div>
          )}
        </div>
      </div>
    </aside>
  );
}
