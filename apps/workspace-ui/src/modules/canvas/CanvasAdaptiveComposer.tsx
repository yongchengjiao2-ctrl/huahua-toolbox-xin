import { useEffect, useMemo, useRef, useState } from "react";
import {
  AudioLines,
  ChevronDown,
  Clapperboard,
  Coins,
  GitBranchPlus,
  Link2,
  Save,
  Sparkles,
  Volume2,
  WandSparkles,
} from "lucide-react";
import { Badge, Button, Input, Popover, Select, Textarea } from "@/ui";
import {
  estimateLocalQuote,
  GEN_MODES_BY_KIND,
  inferCapFromKind,
  QUALITIES_BY_CAP,
  RESOLUTIONS_BY_CAP,
  type CanvasNodesMatrix,
  type PricingConfig,
} from "./pricingEngine";
import {
  ASPECT_RATIOS,
  CAMERA_MOTIONS,
  DEFAULT_STORYBOARD,
  kindMeta,
  SHOT_SIZES,
  type CanvasEdge,
  type CanvasNode,
  type NodeKind,
} from "./types";
import type { NodePatchFields } from "./useCanvasController";
import s from "./canvas.module.css";

interface CanvasAdaptiveComposerProps {
  node: CanvasNode | null;
  allNodes: Record<string, CanvasNode>;
  allEdges: Record<string, CanvasEdge>;
  canEdit: boolean;
  pricingConfig: PricingConfig | null;
  nodesMatrix: CanvasNodesMatrix | null;
  discountBps: number;
  accountScope: string;
  splittingNodeId: string;
  onSaveNode: (nodeId: string, fields: Partial<NodePatchFields>, silent?: boolean) => void;
  onGenerateNode: (nodeId: string, fields: NodePatchFields) => Promise<void>;
  onSpawnDownstream: (sourceNodeId: string, targetKind?: NodeKind) => void;
  onBreakdownScript: (nodeId: string) => Promise<void>;
  onOpenPricingRules: () => void;
}

export function CanvasAdaptiveComposer({
  node,
  allNodes,
  allEdges,
  canEdit,
  pricingConfig,
  nodesMatrix,
  discountBps,
  accountScope,
  splittingNodeId,
  onSaveNode,
  onGenerateNode,
  onSpawnDownstream,
  onBreakdownScript,
  onOpenPricingRules,
}: CanvasAdaptiveComposerProps) {
  const [title, setTitle] = useState("");
  const [prompt, setPrompt] = useState("");
  const [selectedModel, setSelectedModel] = useState("");
  const [genMode, setGenMode] = useState("");
  const [aspectRatio, setAspectRatio] = useState("9:16");
  const [resolution, setResolution] = useState("");
  const [quality, setQuality] = useState("standard");
  const [imageCount, setImageCount] = useState(1);
  const [durationSec, setDurationSec] = useState(5);
  const [cameraMotion, setCameraMotion] = useState("推镜头");
  const [shotSize, setShotSize] = useState("中景");
  const [firstFrameNodeId, setFirstFrameNodeId] = useState("");
  const [lastFrameNodeId, setLastFrameNodeId] = useState("");
  const [generateAudio, setGenerateAudio] = useState(false);

  const [submitting, setSubmitting] = useState(false);
  const [quoteOpen, setQuoteOpen] = useState(false);
  const quoteBtnRef = useRef<HTMLButtonElement | null>(null);

  useEffect(() => {
    if (!node) return;
    const cap = inferCapFromKind(node.kind);
    const sb = node.storyboard || {};
    const defModes = GEN_MODES_BY_KIND[node.kind] || [];
    setTitle(node.title || "");
    setPrompt(node.prompt || "");
    setSelectedModel(node.selectedModel || kindMeta(node.kind).defaultModel);
    setGenMode(node.genMode || defModes[0]?.value || "");
    setAspectRatio(node.aspectRatio || sb.aspectRatio || (node.kind === "character" ? "1:1" : "9:16"));
    setResolution(
      node.resolution || (cap === "video" ? "720p" : cap === "image" ? "1k" : "")
    );
    setQuality(node.quality || "standard");
    setImageCount(node.imageCount && node.imageCount > 0 ? node.imageCount : 1);
    setDurationSec(node.durationSec || sb.durationSec || 5);
    setCameraMotion(sb.cameraMotion || DEFAULT_STORYBOARD.cameraMotion || "推镜头");
    setShotSize(sb.shotSize || DEFAULT_STORYBOARD.shotSize || "中景");
    setFirstFrameNodeId(sb.firstFrameNodeId || "");
    setLastFrameNodeId(sb.lastFrameNodeId || "");
    setGenerateAudio(Boolean(node.generateAudio));
  }, [
    node?.id,
    node?.lamport,
    node?.kind,
    node?.title,
    node?.prompt,
    node?.selectedModel,
    node?.genMode,
    node?.aspectRatio,
    node?.resolution,
    node?.quality,
    node?.imageCount,
    node?.durationSec,
    node?.generateAudio,
    node?.storyboard?.firstFrameNodeId,
    node?.storyboard?.lastFrameNodeId,
    node?.storyboard?.cameraMotion,
    node?.storyboard?.shotSize,
    node?.storyboard?.durationSec,
    node?.storyboard?.aspectRatio,
  ]);

  const cap = useMemo(() => (node ? inferCapFromKind(node.kind) : "video"), [node]);

  const upstreamRefs = useMemo(() => {
    if (!node) return [];
    return Object.values(allEdges)
      .filter((e) => e.toId === node.id && allNodes[e.fromId])
      .map((e) => allNodes[e.fromId]);
  }, [allEdges, allNodes, node]);

  const refImageCount = useMemo(() => {
    let cnt = upstreamRefs.filter((n) => Boolean(n.mediaUrl) && inferCapFromKind(n.kind) === "image").length;
    if (firstFrameNodeId && allNodes[firstFrameNodeId]?.mediaUrl) cnt += 1;
    if (lastFrameNodeId && allNodes[lastFrameNodeId]?.mediaUrl) cnt += 1;
    return cnt;
  }, [allNodes, firstFrameNodeId, lastFrameNodeId, upstreamRefs]);

  const modelOptions = useMemo(() => {
    if (!node) return [];
    const list = (nodesMatrix?.models || []).filter((m) => m.capability === cap);
    const opts = list.map((m) => ({
      value: m.modelId,
      label: `${m.apiConnected ? "🟢 " : "⚪ "}${m.label} (${m.basePoints}分)`,
    }));
    if (selectedModel && !opts.some((o) => o.value.toLowerCase() === selectedModel.toLowerCase())) {
      opts.unshift({ value: selectedModel, label: selectedModel });
    }
    if (opts.length === 0) {
      const defM = kindMeta(node.kind).defaultModel;
      opts.push({ value: defM, label: defM });
    }
    return opts;
  }, [cap, node, nodesMatrix?.models, selectedModel]);

  const quote = useMemo(() => {
    if (!node) return null;
    return estimateLocalQuote(pricingConfig, nodesMatrix, {
      nodeKind: node.kind,
      selectedModel,
      genMode,
      resolution,
      quality,
      imageCount,
      durationSec,
      generateAudio,
      promptChars: prompt.length,
      refImageCount,
      discountBps,
      accountScope,
    });
  }, [
    accountScope,
    discountBps,
    durationSec,
    genMode,
    generateAudio,
    imageCount,
    node,
    nodesMatrix,
    pricingConfig,
    prompt.length,
    quality,
    refImageCount,
    resolution,
    selectedModel,
  ]);

  if (!node) return null;

  const meta = kindMeta(node.kind);
  const KindIcon = meta.Icon;
  const isGenerating = node.status === "generating";
  const modes = GEN_MODES_BY_KIND[node.kind] || [];
  const resOpts = RESOLUTIONS_BY_CAP[cap] || [];
  const qualOpts = QUALITIES_BY_CAP[cap] || [];

  const frameNodeOptions = [
    { value: "", label: "自动读取上游连线图" },
    ...Object.values(allNodes)
      .filter((x) => x.id !== node.id && inferCapFromKind(x.kind) === "image")
      .map((x) => ({
        value: x.id,
        label: `${x.title}${x.mediaUrl ? " (已出图)" : ""}`,
      })),
  ];

  const buildFields = (): NodePatchFields => ({
    kind: node.kind,
    title: title.trim() || node.title,
    prompt,
    selectedModel,
    selectedChannelId: node.selectedChannelId || "",
    genMode,
    aspectRatio,
    resolution,
    quality,
    imageCount,
    durationSec,
    generateAudio,
    storyboard:
      cap === "video"
        ? {
            firstFrameNodeId,
            lastFrameNodeId,
            cameraMotion,
            shotSize,
            durationSec,
            aspectRatio,
          }
        : undefined,
  });

  const handleSave = () => {
    onSaveNode(node.id, buildFields(), false);
  };

  const handleTriggerGenerate = async () => {
    if (!canEdit || isGenerating || submitting) return;
    setSubmitting(true);
    try {
      await onGenerateNode(node.id, buildFields());
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className={s.adaptiveComposer} data-canvas-ui="1">
      {/* 顶栏：节点标题、API状态、上游连线参考徽标、衍生操作 */}
      <div className={s.composerTopRow}>
        <div className="hh-row-wrap hh-gap-2" style={{ minWidth: 0, flex: 1 }}>
          <span className={s.composerKindTag} style={{ borderColor: meta.color }}>
            <KindIcon size={13} />
            {meta.label}
          </span>
          <Input
            size="sm"
            className={s.composerTitleInput}
            value={title}
            disabled={!canEdit}
            onChange={(e) => setTitle(e.target.value)}
            onBlur={() => {
              if (canEdit && title.trim() && title !== node.title) {
                onSaveNode(node.id, { title: title.trim() }, true);
              }
            }}
            placeholder="节点标题"
          />
          <Badge tone={quote?.apiConnected ? "success" : "neutral"} dot>
            {quote?.apiConnected ? "官方 API 在线" : "沙盒预演态"}
          </Badge>

          {upstreamRefs.length > 0 && (
            <div className={s.composerRefStrip}>
              <Link2 size={12} />
              <span>已接入 {upstreamRefs.length} 个上游参考：</span>
              {upstreamRefs.slice(0, 3).map((ref) => (
                <span key={ref.id} className={s.composerRefChip}>
                  {ref.title}
                </span>
              ))}
              {upstreamRefs.length > 3 && <span className="hh-xs hh-subtle">+{upstreamRefs.length - 3}</span>}
            </div>
          )}
        </div>

        <div className="hh-row hh-gap-1">
          {node.kind === "script" && (
            <Button
              size="sm"
              variant="soft"
              icon={<WandSparkles size={13} />}
              loading={splittingNodeId === node.id}
              disabled={!canEdit}
              onClick={() => void onBreakdownScript(node.id)}
              title="解析当前剧本内容，一键在画布右侧自动生成角色卡、主场景卡与多镜头分镜连线流"
            >
              一键拆解生成分镜流
            </Button>
          )}
          <Button
            size="sm"
            variant="ghost"
            icon={<GitBranchPlus size={13} />}
            disabled={!canEdit}
            onClick={() => onSpawnDownstream(node.id)}
            title="从当前节点衍生并连接下游节点（例如图片一键转图生视频节点）"
          >
            衍生下游节点
          </Button>
          <Button size="sm" variant="ghost" icon={<Save size={13} />} disabled={!canEdit} onClick={handleSave}>
            保存
          </Button>
        </div>
      </div>

      {/* 中间：提示词编辑区 */}
      <div className={s.composerPromptRow}>
        <Textarea
          rows={2}
          className={s.composerTextarea}
          value={prompt}
          disabled={!canEdit}
          placeholder={
            node.kind === "script"
              ? "输入本集剧本或场次对白（如 沈清歌：风雪已至，这一剑你接得住吗？），支持 Ctrl+Enter 生成或点击右上角「一键拆解生成分镜流」…"
              : "描述画面构图、人物动作、镜头光影或配音台词（支持自动继承左侧连线接入的角色与场景设定，按 Ctrl+Enter 立即生成）…"
          }
          onChange={(e) => setPrompt(e.target.value)}
          onKeyDown={(e) => {
            if ((e.ctrlKey || e.metaKey) && e.key === "Enter") {
              e.preventDefault();
              void handleTriggerGenerate();
            }
          }}
        />
      </div>

      {/* 底栏：影策式多参数控制胶囊 + 实时多维积分计费明细 + 立即生成按钮 */}
      <div className={s.composerParamRow}>
        <div className={s.composerParamsLeft}>
          <Select
            size="sm"
            className={s.composerModelSelect}
            value={selectedModel}
            disabled={!canEdit}
            options={modelOptions}
            onChange={(e) => setSelectedModel(e.target.value)}
            aria-label="选用模型"
          />

          {modes.length > 0 && (
            <Select
              size="sm"
              style={{ width: 146 }}
              value={genMode}
              disabled={!canEdit}
              options={modes.map((m) => ({ value: m.value, label: m.label }))}
              onChange={(e) => setGenMode(e.target.value)}
              aria-label="生成模式"
            />
          )}

          {(cap === "image" || cap === "video") && (
            <Select
              size="sm"
              style={{ width: 92 }}
              value={aspectRatio}
              disabled={!canEdit}
              options={ASPECT_RATIOS.map((r) => ({ value: r, label: r }))}
              onChange={(e) => setAspectRatio(e.target.value)}
              aria-label="画幅比例"
            />
          )}

          {resOpts.length > 0 && (
            <Select
              size="sm"
              style={{ width: 112 }}
              value={resolution}
              disabled={!canEdit}
              options={resOpts}
              onChange={(e) => setResolution(e.target.value)}
              aria-label="清晰度档位"
            />
          )}

          {qualOpts.length > 0 && (
            <Select
              size="sm"
              style={{ width: 104 }}
              value={quality}
              disabled={!canEdit}
              options={qualOpts}
              onChange={(e) => setQuality(e.target.value)}
              aria-label="质量档位"
            />
          )}

          {cap === "image" && (
            <Select
              size="sm"
              style={{ width: 88 }}
              value={String(imageCount)}
              disabled={!canEdit}
              options={[
                { value: "1", label: "1 张" },
                { value: "2", label: "2 张" },
                { value: "4", label: "4 张连抽" },
              ]}
              onChange={(e) => setImageCount(Number(e.target.value) || 1)}
              aria-label="生成张数"
            />
          )}

          {cap === "video" && (
            <>
              <Select
                size="sm"
                style={{ width: 86 }}
                value={String(durationSec)}
                disabled={!canEdit}
                options={[
                  { value: "5", label: "5 秒" },
                  { value: "10", label: "10 秒" },
                  { value: "15", label: "15 秒" },
                ]}
                onChange={(e) => setDurationSec(Number(e.target.value) || 5)}
                aria-label="视频时长"
              />
              <Select
                size="sm"
                style={{ width: 92 }}
                value={cameraMotion}
                disabled={!canEdit}
                options={CAMERA_MOTIONS.map((m) => ({ value: m, label: m }))}
                onChange={(e) => setCameraMotion(e.target.value)}
                aria-label="镜头运动"
              />
              <Select
                size="sm"
                style={{ width: 82 }}
                value={shotSize}
                disabled={!canEdit}
                options={SHOT_SIZES.map((m) => ({ value: m, label: m }))}
                onChange={(e) => setShotSize(e.target.value)}
                aria-label="景别"
              />
              {(genMode === "i2v_first" || genMode === "flf_control") && (
                <Select
                  size="sm"
                  style={{ width: 148 }}
                  value={firstFrameNodeId}
                  disabled={!canEdit}
                  options={frameNodeOptions}
                  onChange={(e) => setFirstFrameNodeId(e.target.value)}
                  aria-label="绑定首帧节点"
                />
              )}
              {genMode === "flf_control" && (
                <Select
                  size="sm"
                  style={{ width: 148 }}
                  value={lastFrameNodeId}
                  disabled={!canEdit}
                  options={frameNodeOptions.map((o, idx) =>
                    idx === 0 ? { value: "", label: "选择尾帧节点" } : o
                  )}
                  onChange={(e) => setLastFrameNodeId(e.target.value)}
                  aria-label="绑定尾帧节点"
                />
              )}
              <button
                type="button"
                className={`${s.audioSyncChip} ${generateAudio ? s.audioSyncChipActive : ""}`}
                disabled={!canEdit}
                onClick={() => setGenerateAudio((v) => !v)}
                title="开启原生音效与对白同步生成（按模型音画同出规则附加积分）"
              >
                {generateAudio ? <Volume2 size={13} /> : <AudioLines size={13} />}
                <span>音画同出</span>
              </button>
            </>
          )}
        </div>

        {/* 右侧：实时积分计费拆解胶囊 + 立即生成按钮 */}
        <div className={s.composerActionRight}>
          {quote && (
            <>
              <button
                ref={quoteBtnRef}
                type="button"
                className={s.quoteBreakdownBtn}
                onClick={() => setQuoteOpen((v) => !v)}
                title="点击查看当前参数组合的积分计费规则拆解"
              >
                <Coins size={13} />
                <span>
                  {quote.waived
                    ? `免扣 0 分 (正式 ${quote.discountedPoints} 分)`
                    : `${quote.payablePoints} 积分`}
                </span>
                <ChevronDown size={12} />
              </button>

              <Popover
                open={quoteOpen}
                onClose={() => setQuoteOpen(false)}
                anchorEl={quoteBtnRef.current}
                side="top"
                align="end"
                width={340}
              >
                <div className={s.quotePopoverBody}>
                  <div className="hh-row hh-between">
                    <strong className="hh-small">⚡ 本次生成积分计费明细</strong>
                    <Badge tone={quote.waived ? "success" : "accent"}>
                      {quote.accountScope === "team" ? "团队池结算" : "个人钱包结算"}
                    </Badge>
                  </div>
                  <div className={s.quoteLines}>
                    {quote.lineItems.map((li, idx) => (
                      <div key={idx} className={s.quoteLineRow}>
                        <span className="hh-xs hh-muted">{li.label}</span>
                        <strong className="hh-xs">{li.detail}</strong>
                      </div>
                    ))}
                  </div>
                  {quote.waived && quote.waivedReason && (
                    <div className={s.quoteWaivedBox}>{quote.waivedReason}</div>
                  )}
                  <div className="hh-row hh-between" style={{ paddingTop: 6, borderTop: "1px solid var(--border)" }}>
                    <span className="hh-xs hh-subtle">实际预冻/扣减</span>
                    <strong style={{ color: "var(--accent-text)", fontSize: 14 }}>
                      {quote.payablePoints} 积分
                    </strong>
                  </div>
                  <Button size="sm" variant="ghost" onClick={() => { setQuoteOpen(false); onOpenPricingRules(); }}>
                    查看/调整完整模型积分计费规则表 →
                  </Button>
                </div>
              </Popover>
            </>
          )}

          <Button
            variant="primary"
            icon={cap === "video" ? <Clapperboard size={14} /> : <Sparkles size={14} />}
            loading={isGenerating || submitting}
            disabled={!canEdit || isGenerating}
            onClick={() => void handleTriggerGenerate()}
          >
            {isGenerating ? `渲染中 ${node.progress || 15}%` : "立即生成"}
          </Button>
        </div>
      </div>
    </div>
  );
}
