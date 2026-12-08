import { useEffect, useMemo, useState } from "react";
import {
  AlertTriangle,
  Check,
  Clapperboard,
  Coins,
  Copy,
  Film,
  Image as ImageIcon,
  Layers,
  Plus,
  Save,
  Send,
  Sparkles,
  Trash2,
} from "lucide-react";
import { errMsg } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import { clsx } from "@/core/format";
import { Badge, Button, Dialog, EmptyState, Field, FormGrid, Input, Segmented, Select, Textarea, toast } from "@/ui";
import { estimateLocalQuote, type CanvasNodesMatrix, type PricingConfig } from "../pricingEngine";
import { studioApi } from "./studioApi";
import type {
  DramaChapter,
  DramaProjectView,
  DramaShot,
  ProjectAsset,
  ShotBoundAsset,
  ShotStage,
  StudioCanvasView,
} from "./studioTypes";
import w from "./workbench.module.css";

interface ProjectStoryboardTabProps {
  project: DramaProjectView;
  chapters: DramaChapter[];
  shots: DramaShot[];
  assets: ProjectAsset[];
  canvases: StudioCanvasView[];
  activeChapterId: string;
  initialShotId?: string;
  initialStage?: ShotStage;
  pricingConfig: PricingConfig | null;
  nodesMatrix: CanvasNodesMatrix | null;
  discountBps: number;
  accountScope: "personal" | "team";
  onSelectChapter: (chapterId: string) => void;
  onReloadProject: () => Promise<void>;
  onJumpToCanvasNodes: (canvasId: string, primaryNodeId: string, focusedNodeIds: string[]) => void;
  onRefreshWallet: () => void;
}

export function ProjectStoryboardTab({
  project,
  chapters,
  shots,
  assets,
  canvases,
  activeChapterId,
  initialShotId,
  initialStage,
  pricingConfig,
  nodesMatrix,
  discountBps,
  accountScope,
  onSelectChapter,
  onReloadProject,
  onJumpToCanvasNodes,
  onRefreshWallet,
}: ProjectStoryboardTabProps) {
  const effectiveChapterId = activeChapterId || chapters[0]?.id || "";
  const chapterShots = useMemo(
    () => shots.filter((s) => s.chapterId === effectiveChapterId),
    [effectiveChapterId, shots]
  );

  const [selectedShotId, setSelectedShotId] = useState<string>(initialShotId || "");
  const [stage, setStage] = useState<ShotStage>(initialStage || "storyboard");

  useEffect(() => {
    if (initialShotId) setSelectedShotId(initialShotId);
  }, [initialShotId]);

  useEffect(() => {
    if (initialStage) setStage(initialStage);
  }, [initialStage]);

  const activeShot = useMemo(
    () => chapterShots.find((s) => s.id === selectedShotId) || chapterShots[0] || null,
    [chapterShots, selectedShotId]
  );

  const [shotTitle, setShotTitle] = useState("");
  const [script, setScript] = useState("");
  const [purePrompt, setPurePrompt] = useState("");
  const [durationSec, setDurationSec] = useState("5");
  const [cameraSize, setCameraSize] = useState("中景");
  const [cameraMovement, setCameraMovement] = useState("推镜头");
  const [transitionNote, setTransitionNote] = useState("");
  const [extraPrompt, setExtraPrompt] = useState("");
  const [imgModel, setImgModel] = useState(project.defaultImageModel || "jimeng-image-3.0");
  const [vidModel, setVidModel] = useState(project.defaultVideoModel || "doubao-seedance-2.0");

  const [saving, setSaving] = useState(false);
  const [generatingStage, setGeneratingStage] = useState(false);

  // 发送到关联画布弹窗
  const [sendOpen, setSendOpen] = useState(false);
  const [targetCanvasId, setTargetCanvasId] = useState<string>("");
  const [newCanvasName, setNewCanvasName] = useState<string>("");
  const [sendingToCanvas, setSendingToCanvas] = useState(false);

  useEffect(() => {
    if (!activeShot) return;
    setShotTitle(activeShot.title);
    setScript(activeShot.script || "");
    setPurePrompt(activeShot.pureVideoPrompt || "");
    setDurationSec(String(activeShot.durationSec || 5));
    setCameraSize(activeShot.cameraSize || "中景");
    setCameraMovement(activeShot.cameraMovement || "推镜头");
    setTransitionNote(activeShot.transitionNote || "");
    setImgModel(activeShot.selectedImageModel || project.defaultImageModel || "jimeng-image-3.0");
    setVidModel(activeShot.selectedVideoModel || project.defaultVideoModel || "doubao-seedance-2.0");
  }, [activeShot, project.defaultImageModel, project.defaultVideoModel]);

  useEffect(() => {
    if (canvases[0] && !targetCanvasId) {
      setTargetCanvasId(canvases[0].roomId);
    }
  }, [canvases, targetCanvasId]);

  const stageModel = stage === "storyboard" ? imgModel : vidModel;
  const stageQuote = useMemo(
    () =>
      estimateLocalQuote(pricingConfig, nodesMatrix, {
        nodeKind: stage === "storyboard" ? "image" : "storyboard",
        selectedModel: stageModel,
        durationSec: Number(durationSec) || 5,
        refImageCount: activeShot?.boundAssets?.length || 0,
        discountBps,
        accountScope,
      }),
    [
      accountScope,
      activeShot?.boundAssets?.length,
      discountBps,
      durationSec,
      nodesMatrix,
      pricingConfig,
      stage,
      stageModel,
    ]
  );

  const handleSaveShot = async (silent = false) => {
    if (!activeShot) return;
    setSaving(true);
    try {
      await studioApi.upsertShot(project.id, {
        id: activeShot.id,
        chapterId: activeShot.chapterId,
        title: shotTitle.trim() || activeShot.title,
        durationSec: Number(durationSec) || 5,
        cameraSize,
        cameraMovement,
        transitionNote,
        script,
        pureVideoPrompt: purePrompt,
        selectedImageModel: imgModel,
        selectedVideoModel: vidModel,
        boundAssets: activeShot.boundAssets,
      });
      await onReloadProject();
      if (!silent) toast.success("分镜脚本与规格已保存（已自动记录修订历史）");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSaving(false);
    }
  };

  const handleAddShot = async () => {
    if (!effectiveChapterId) return;
    try {
      const res = await studioApi.upsertShot(project.id, {
        chapterId: effectiveChapterId,
        title: `Seq1-镜头${chapterShots.length + 1} · 新增分镜`,
        durationSec: 5,
        cameraSize: "中景",
        cameraMovement: "推镜头",
        script: "【分镜详情】：\n- 🎥 机位与构图：中景推近。\n- 🎭 表演与防穿帮：人物核心动作表演。",
      });
      await onReloadProject();
      setSelectedShotId(res.shot.id);
      toast.success("已新增分镜");
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const handleToggleBindAsset = async (asset: ProjectAsset) => {
    if (!activeShot) return;
    const exists = (activeShot.boundAssets || []).some((b) => b.assetId === asset.id);
    let nextBound: ShotBoundAsset[];
    let nextScript = script;
    if (exists) {
      nextBound = (activeShot.boundAssets || []).filter((b) => b.assetId !== asset.id);
    } else {
      nextBound = [
        ...(activeShot.boundAssets || []),
        {
          assetId: asset.id,
          assetName: asset.name,
          category: asset.category,
          assetVersion: asset.currentVersion || 1,
          coverUrl: asset.coverUrl,
          prompt: asset.prompt,
        },
      ];
      if (!nextScript.includes(`@[asset:${asset.id}]`)) {
        nextScript = `（@[asset:${asset.id}] 是 ${asset.name}）\n` + nextScript;
        setScript(nextScript);
      }
    }
    try {
      await studioApi.upsertShot(project.id, {
        id: activeShot.id,
        chapterId: activeShot.chapterId,
        title: shotTitle || activeShot.title,
        durationSec: Number(durationSec) || 5,
        script: nextScript,
        boundAssets: nextBound,
      });
      await onReloadProject();
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const handleGenerateStage = async () => {
    if (!activeShot) return;
    await handleSaveShot(true);
    setGeneratingStage(true);
    try {
      const res = await studioApi.generateShotStage(project.id, {
        shotId: activeShot.id,
        stage,
        selectedModel: stageModel,
        extraPrompt: extraPrompt.trim() || undefined,
      });
      await onReloadProject();
      onRefreshWallet();
      toast.success(
        `已生成「${stage === "storyboard" ? "分镜图" : stage === "previz" ? "黑白动作预演" : "镜头视频"}」v${res.artifact.version}`
      );
    } catch (e) {
      toast.error("分镜生成失败：" + errMsg(e));
    } finally {
      setGeneratingStage(false);
    }
  };

  const handleSendToCanvas = async () => {
    if (!activeShot) return;
    setSendingToCanvas(true);
    try {
      const res = await studioApi.sendShotToCanvas(project.id, {
        shotId: activeShot.id,
        targetCanvasId: newCanvasName.trim() ? undefined : targetCanvasId || undefined,
        newCanvasName: newCanvasName.trim() || undefined,
      });
      setSendOpen(false);
      setNewCanvasName("");
      await onReloadProject();
      toast.success(`已将参考资产卡 + 分镜关键帧 + 镜头视频卡连线发送至《${res.result.canvasName}》`);
      onJumpToCanvasNodes(res.result.canvasId, res.result.primaryNodeId, res.result.focusedNodeIds);
    } catch (e) {
      toast.error("发送到关联画布失败：" + errMsg(e));
    } finally {
      setSendingToCanvas(false);
    }
  };

  const stageArtifacts = activeShot?.artifacts?.[stage] || [];
  const activeArtId = activeShot?.activeArtifactIds?.[stage] || stageArtifacts[stageArtifacts.length - 1]?.id || "";
  const activeArtifact = stageArtifacts.find((a) => a.id === activeArtId) || stageArtifacts[stageArtifacts.length - 1] || null;

  return (
    <div className={w.storyboardRoot}>
      <div className={w.storyboardUpper}>
        {/* 区 1：左栏 章节切换 + 镜头列表 + 本镜绑定资产 */}
        <aside className={w.sbLeftCol}>
          <Field label="当前制作章节">
            <Select
              size="sm"
              value={effectiveChapterId}
              options={chapters.map((c) => ({ value: c.id, label: c.title }))}
              onChange={(e) => onSelectChapter(e.target.value)}
            />
          </Field>

          <div className="hh-row hh-between">
            <strong style={{ fontSize: 12.5 }}>本章镜头 ({chapterShots.length})</strong>
            <Button size="sm" variant="soft" icon={<Plus size={12} />} onClick={() => void handleAddShot()}>
              新增镜头
            </Button>
          </div>

          <div className="hh-stack hh-gap-1">
            {chapterShots.map((sh) => (
              <div
                key={sh.id}
                className={clsx(w.convItem, activeShot?.id === sh.id && w.convItemActive)}
                onClick={() => setSelectedShotId(sh.id)}
              >
                <div style={{ minWidth: 0, flex: 1 }}>
                  <div className="hh-ellipsis" style={{ fontSize: 12, fontWeight: 600 }}>
                    {sh.title}
                  </div>
                  <div className="hh-xs hh-muted">
                    {sh.cameraSize} · {sh.durationSec}s (累计 {sh.cumulativeSec}s)
                  </div>
                </div>
                <Button
                  size="sm"
                  variant="ghost"
                  icon={<Trash2 size={11} />}
                  onClick={(e) => {
                    e.stopPropagation();
                    studioApi.deleteShot(project.id, sh.id).then(() => onReloadProject());
                  }}
                />
              </div>
            ))}
          </div>

          {activeShot && (
            <>
              <div style={{ borderTop: "1px solid rgba(255,255,255,0.08)", paddingTop: 8 }}>
                <strong style={{ fontSize: 12.5 }}>本镜正式绑定资产 (@引用锁)</strong>
                <div className="hh-xs hh-muted" style={{ marginTop: 2 }}>
                  仅勾选的实际出场资产写入 @[asset:ID] 参考链
                </div>
              </div>

              <div className="hh-stack hh-gap-1">
                {assets.map((a) => {
                  const bound = (activeShot.boundAssets || []).some((b) => b.assetId === a.id);
                  return (
                    <button
                      key={a.id}
                      type="button"
                      className={clsx(w.convItem, bound && w.convItemActive)}
                      onClick={() => void handleToggleBindAsset(a)}
                    >
                      <span className="hh-ellipsis" style={{ fontSize: 12 }}>
                        [{a.folder}] {a.name} (v{a.currentVersion})
                      </span>
                      {bound && <Check size={13} style={{ color: "#fbbf24" }} />}
                    </button>
                  );
                })}
              </div>
            </>
          )}
        </aside>

        {/* 区 2：中栏 连续分镜脚本 + 俯视空间轴线图 + 镜头语言与计费规格 */}
        <section className={w.sbCenterCol}>
          {!activeShot ? (
            <EmptyState
              icon={<Clapperboard size={24} />}
              title="当前章节暂无分镜镜头"
              description="可在「剧情章节」点击「生成到分镜制作」一键生成电影连续分镜，或点击左侧「新增镜头」。"
            />
          ) : (
            <>
              {activeShot.ambiguousAssetWarning && (
                <div
                  className={w.surfaceCard}
                  style={{ borderColor: "rgba(245,158,11,0.45)", background: "rgba(217,119,6,0.1)" }}
                >
                  <div className="hh-row hh-gap-2" style={{ color: "#fbbf24", fontSize: 12.5 }}>
                    <AlertTriangle size={14} />
                    <strong>{activeShot.ambiguousAssetWarning}</strong>
                  </div>
                </div>
              )}

              <div className="hh-row hh-between hh-gap-2">
                <Input
                  value={shotTitle}
                  onChange={(e) => setShotTitle(e.target.value)}
                  style={{ fontWeight: 600 }}
                />
                <Button
                  size="sm"
                  variant="secondary"
                  loading={saving}
                  icon={<Save size={13} />}
                  onClick={() => void handleSaveShot()}
                >
                  保存分镜
                </Button>
              </div>

              {activeShot.spatialAscii && (
                <div className="hh-stack hh-gap-1">
                  <span className="hh-xs hh-subtle">
                    全息空间站位、180°安全轴线与机位俯视图 (continuous-cinema v1.0.0)
                  </span>
                  <div className={w.asciiSpatialBox}>{activeShot.spatialAscii}</div>
                </div>
              )}

              <Field label="镜头完整脚本（支持 @[asset:ID] 资产锚点与 🎥/💡/🎭/💬/🔊 五维标注）">
                <Textarea rows={9} value={script} onChange={(e) => setScript(e.target.value)} />
              </Field>

              <div className={w.surfaceCard}>
                <div className="hh-row hh-between">
                  <strong style={{ fontSize: 12.5 }}>AI 视频纯享提示词（纯净高权重安全版 · 保留含 ─/│ 台词）</strong>
                  <Button
                    size="sm"
                    variant="ghost"
                    icon={<Copy size={12} />}
                    onClick={() => {
                      navigator.clipboard?.writeText(purePrompt || script);
                      toast.success("已复制 AI 视频纯享提示词");
                    }}
                  >
                    一键复制纯享提示词
                  </Button>
                </div>
                <Textarea rows={3} value={purePrompt} onChange={(e) => setPurePrompt(e.target.value)} />
              </div>

              <FormGrid cols={3}>
                <Field label="景别">
                  <Select
                    size="sm"
                    value={cameraSize}
                    options={["特写", "近景", "中近景", "中景", "中全景", "全景", "远景"].map((v) => ({
                      value: v,
                      label: v,
                    }))}
                    onChange={(e) => setCameraSize(e.target.value)}
                  />
                </Field>
                <Field label="镜头运动">
                  <Select
                    size="sm"
                    value={cameraMovement}
                    options={["缓慢推镜头", "推镜头", "拉镜头", "稳定跟拍", "微环绕运镜", "固定深焦构图"].map((v) => ({
                      value: v,
                      label: v,
                    }))}
                    onChange={(e) => setCameraMovement(e.target.value)}
                  />
                </Field>
                <Field label="本镜时长（秒）">
                  <Select
                    size="sm"
                    value={durationSec}
                    options={["3", "4", "5", "8", "10"].map((v) => ({ value: v, label: `${v} 秒` }))}
                    onChange={(e) => setDurationSec(e.target.value)}
                  />
                </Field>
              </FormGrid>

              <Field label="段间体态锁与接戏备注">
                <Input
                  value={transitionNote}
                  onChange={(e) => setTransitionNote(e.target.value)}
                  placeholder="例如：保持右手持剑姿态与冷蓝侧逆光衔接下一镜…"
                />
              </Field>
            </>
          )}
        </section>

        {/* 区 3：右栏 三阶段工序（分镜图 / 动作预演 / 镜头视频）+ 历史版本 v1..vN + 发送到关联画布 */}
        <aside className={w.sbRightCol}>
          <Segmented
            value={stage}
            onChange={(v) => setStage(v as ShotStage)}
            items={[
              { value: "storyboard", label: `分镜图 (${activeShot?.artifacts?.storyboard?.length || 0})`, icon: <ImageIcon size={12} /> },
              { value: "previz", label: `动作预演 (${activeShot?.artifacts?.previz?.length || 0})`, icon: <Layers size={12} /> },
              { value: "video", label: `镜头视频 (${activeShot?.artifacts?.video?.length || 0})`, icon: <Film size={12} /> },
            ]}
          />

          <div className={w.stageArtifactFrame}>
            {activeArtifact?.mediaUrl ? (
              stage !== "storyboard" && /\.(mp4|webm|mov)(\?|$)/i.test(activeArtifact.mediaUrl) ? (
                <video src={authMediaUrl(activeArtifact.mediaUrl) || ""} controls />
              ) : (
                <img src={authMediaUrl(activeArtifact.mediaUrl) || ""} alt={activeShot?.title || "分镜产物"} />
              )
            ) : (
              <div className="hh-xs hh-muted" style={{ padding: 20, textAlign: "center" }}>
                当前阶段尚未生成产物
                <br />
                点击下方按钮立即按选用模型生成（自动串联上游分镜图与绑定角色参考）
              </div>
            )}
          </div>

          {stageArtifacts.length > 0 && (
            <div className="hh-row-wrap hh-gap-1">
              <span className="hh-xs hh-muted">版本历史：</span>
              {stageArtifacts.map((art) => (
                <Button
                  key={art.id}
                  size="sm"
                  variant={art.id === activeArtifact?.id ? "primary" : "ghost"}
                  onClick={() =>
                    activeShot &&
                    studioApi
                      .selectShotArtifact(project.id, activeShot.id, stage, art.id)
                      .then(() => onReloadProject())
                  }
                >
                  v{art.version}
                </Button>
              ))}
            </div>
          )}

          <Field label={stage === "storyboard" ? "分镜生图模型" : "预演/视频模型"}>
            <Input
              value={stage === "storyboard" ? imgModel : vidModel}
              onChange={(e) =>
                stage === "storyboard" ? setImgModel(e.target.value) : setVidModel(e.target.value)
              }
            />
          </Field>

          <Field label="单次生成补充指令（可选）">
            <Input
              placeholder="例如：强化风雪粒子感、镜头略微压低机位…"
              value={extraPrompt}
              onChange={(e) => setExtraPrompt(e.target.value)}
            />
          </Field>

          <div className="hh-row hh-between">
            <span className="hh-xs hh-muted">本次工序算力预估</span>
            <Badge tone={stageQuote.waived ? "success" : "accent"} icon={<Coins size={11} />}>
              {stageQuote.waived
                ? `沙盒 0 积分 (正式价 ${stageQuote.formalPoints})`
                : `${stageQuote.payablePoints} 积分`}
            </Badge>
          </div>

          <Button
            variant="primary"
            disabled={!activeShot}
            loading={generatingStage}
            icon={<Sparkles size={14} />}
            onClick={() => void handleGenerateStage()}
          >
            生成{stage === "storyboard" ? "分镜关键帧图" : stage === "previz" ? "黑白动作预演" : "正式镜头视频"}
          </Button>

          <Button
            variant="secondary"
            disabled={!activeShot}
            icon={<Send size={13} />}
            onClick={() => setSendOpen(true)}
          >
            发送到关联画布
          </Button>
        </aside>
      </div>

      {/* 区 4：底部本集镜头时间轴 (Shot Timeline Strip) */}
      <footer className={w.sbTimelineStrip}>
        {chapterShots.map((sh) => {
          const hasImg = (sh.artifacts?.storyboard?.length || 0) > 0;
          const hasVid = (sh.artifacts?.video?.length || 0) > 0;
          return (
            <div
              key={sh.id}
              className={clsx(w.timelineShotCard, activeShot?.id === sh.id && w.timelineShotCardActive)}
              onClick={() => setSelectedShotId(sh.id)}
            >
              <div className="hh-row hh-between">
                <strong className="hh-ellipsis" style={{ fontSize: 11.5 }}>
                  Seq{sh.seqNo}-#{sh.shotNo}
                </strong>
                <span className="hh-xs hh-muted">{sh.durationSec}s</span>
              </div>
              <div className="hh-xs hh-muted hh-ellipsis">{sh.actionNote || sh.title}</div>
              <div className="hh-row hh-gap-1">
                <Badge tone={hasImg ? "info" : "neutral"}>图{hasImg ? "✓" : ""}</Badge>
                <Badge tone={hasVid ? "success" : "neutral"}>片{hasVid ? "✓" : ""}</Badge>
              </div>
            </div>
          );
        })}
      </footer>

      {/* 发送到关联画布弹窗 */}
      <Dialog
        open={sendOpen}
        onClose={() => setSendOpen(false)}
        title="发送分镜到项目关联画布"
        description="将在目标关联画布右侧空白区自动排布「绑定参考资产卡 + 分镜关键帧卡 + 镜头视频生成卡」并建立有向连线，随后自动跳转定位"
        size="md"
        footer={
          <div className="hh-row hh-end hh-gap-2">
            <Button variant="ghost" onClick={() => setSendOpen(false)}>
              取消
            </Button>
            <Button
              variant="primary"
              loading={sendingToCanvas}
              icon={<Send size={13} />}
              onClick={() => void handleSendToCanvas()}
            >
              发送并打开关联画布
            </Button>
          </div>
        }
      >
        <div className="hh-stack hh-gap-3">
          {canvases.length > 0 && (
            <Field label="选择已有项目关联画布">
              <Select
                value={targetCanvasId}
                options={canvases.map((c) => ({
                  value: c.roomId,
                  label: `${c.name} (${c.nodeCount} 节点)`,
                }))}
                onChange={(e) => setTargetCanvasId(e.target.value)}
              />
            </Field>
          )}
          <Field label="或直接新建一张关联画布（填写名称则新建）">
            <Input
              placeholder="留空则发送至上方所选关联画布…"
              value={newCanvasName}
              onChange={(e) => setNewCanvasName(e.target.value)}
            />
          </Field>
        </div>
      </Dialog>
    </div>
  );
}
