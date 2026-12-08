import { useCallback, useEffect, useMemo, useState } from "react";
import {
  ArrowLeft,
  CheckCircle2,
  Clapperboard,
  Download,
  ExternalLink,
  Film,
  FolderKanban,
  GitMerge,
  Image as ImageIcon,
  Layers,
  LayoutDashboard,
  Mic,
  Pause,
  Play,
  Plus,
  Save,
  Scissors,
  Settings,
  Sparkles,
  Trash2,
  UserCheck,
  XCircle,
} from "lucide-react";
import { api, errMsg, saveBlob } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import { clsx, fmtDateTime } from "@/core/format";
import type { MediaAsset } from "@/modules/skills/mediaTypes";
import {
  Badge,
  Button,
  Dialog,
  EmptyState,
  Field,
  FormGrid,
  Input,
  LoadingBlock,
  Segmented,
  Select,
  Textarea,
  toast,
} from "@/ui";
import type { CanvasNodesMatrix, PricingConfig } from "../pricingEngine";
import { ProjectChaptersTab } from "./ProjectChaptersTab";
import { ProjectStoryboardTab } from "./ProjectStoryboardTab";
import { studioApi } from "./studioApi";
import type {
  AssetCandidate,
  DramaProjectView,
  ProjectAsset,
  ProjectDetailPayload,
  ProjectDetailTab,
  ShotStage,
  StudioTemplatesPayload,
} from "./studioTypes";
import w from "./workbench.module.css";

interface DramaProjectDetailViewProps {
  projectId: string;
  initialTab?: ProjectDetailTab;
  initialChapterId?: string;
  initialShotId?: string;
  initialStage?: ShotStage;
  initialAssetId?: string;
  templates: StudioTemplatesPayload | null;
  pricingConfig: PricingConfig | null;
  nodesMatrix: CanvasNodesMatrix | null;
  discountBps: number;
  accountScope: "personal" | "team";
  onBackToList: () => void;
  onOpenCanvas: (roomId: string, primaryNodeId?: string, focusedNodeIds?: string[]) => void;
  onRefreshWallet: () => void;
}

const PROJECT_TABS: Array<{ id: ProjectDetailTab; label: string; Icon: any }> = [
  { id: "overview", label: "制作概览", Icon: LayoutDashboard },
  { id: "chapters", label: "剧情章节", Icon: FolderKanban },
  { id: "storyboard", label: "分镜制作", Icon: Clapperboard },
  { id: "canvases", label: "项目画布", Icon: Layers },
  { id: "edit-cut", label: "剪辑成片", Icon: Scissors },
  { id: "assets", label: "角色与资产", Icon: UserCheck },
  { id: "settings", label: "项目设置", Icon: Settings },
];

export function DramaProjectDetailView({
  projectId,
  initialTab = "overview",
  initialChapterId,
  initialShotId,
  initialStage,
  initialAssetId,
  templates,
  pricingConfig,
  nodesMatrix,
  discountBps,
  accountScope,
  onBackToList,
  onOpenCanvas,
  onRefreshWallet,
}: DramaProjectDetailViewProps) {
  const [tab, setTab] = useState<ProjectDetailTab>(initialTab);
  const [detail, setDetail] = useState<ProjectDetailPayload | null>(null);
  const [loading, setLoading] = useState(true);
  const [activeChapterId, setActiveChapterId] = useState<string>(initialChapterId || "");

  // 角色与资产 Tab 状态
  const [assetFolder, setAssetFolder] = useState<string>("all");
  const [voiceAssets, setVoiceAssets] = useState<MediaAsset[]>([]);
  const [editingAsset, setEditingAsset] = useState<ProjectAsset | null>(null);
  const [creatingAssetOpen, setCreatingAssetOpen] = useState(false);
  const [newAssetName, setNewAssetName] = useState("");
  const [newAssetCategory, setNewAssetCategory] = useState("character");
  const [newAssetPrompt, setNewAssetPrompt] = useState("");
  const [generatingAssetId, setGeneratingAssetId] = useState("");
  const [mergeTargetMap, setMergeTargetMap] = useState<Record<string, string>>({});

  // 项目画布新建弹窗
  const [newCanvasOpen, setNewCanvasOpen] = useState(false);
  const [newCanvasTitle, setNewCanvasTitle] = useState("");
  const [newCanvasChapterId, setNewCanvasChapterId] = useState("");

  // 剪辑成片预览状态
  const [cutChapterId, setCutChapterId] = useState("");
  const [playingCutIdx, setPlayingCutIdx] = useState<number>(0);
  const [isAutoPlayingCut, setIsAutoPlayingCut] = useState(false);

  // 项目设置状态
  const [cfgName, setCfgName] = useState("");
  const [cfgDesc, setCfgDesc] = useState("");
  const [cfgRatio, setCfgRatio] = useState("9:16");
  const [cfgStyleId, setCfgStyleId] = useState("style-xianxia-3d");
  const [cfgCustomStyle, setCfgCustomStyle] = useState("");
  const [cfgTextModel, setCfgTextModel] = useState("deepseek-chat");
  const [cfgImgModel, setCfgImgModel] = useState("jimeng-image-3.0");
  const [cfgVidModel, setCfgVidModel] = useState("doubao-seedance-2.0");
  const [savingSettings, setSavingSettings] = useState(false);

  useEffect(() => {
    setTab(initialTab);
  }, [initialTab]);

  useEffect(() => {
    if (initialChapterId) setActiveChapterId(initialChapterId);
  }, [initialChapterId]);

  const reloadDetail = useCallback(async () => {
    try {
      const res = await studioApi.getProjectDetail(projectId);
      setDetail(res);
      const firstChap = res.chapters?.[0]?.id || "";
      setActiveChapterId((prev) => (prev && res.chapters?.some((c) => c.id === prev) ? prev : firstChap));
      setCutChapterId((prev) => (prev && res.chapters?.some((c) => c.id === prev) ? prev : firstChap));

      const p: DramaProjectView = res.project;
      setCfgName(p.name);
      setCfgDesc(p.description || "");
      setCfgRatio(p.aspectRatio || "9:16");
      setCfgStyleId(p.stylePresetId || "style-xianxia-3d");
      setCfgCustomStyle(p.customStylePrompt || "");
      setCfgTextModel(p.defaultTextModel || "deepseek-chat");
      setCfgImgModel(p.defaultImageModel || "jimeng-image-3.0");
      setCfgVidModel(p.defaultVideoModel || "doubao-seedance-2.0");

      if (initialAssetId) {
        const hit = (res.assets || []).find((a) => a.id === initialAssetId);
        if (hit) setEditingAsset(hit);
      }
    } catch (e) {
      toast.error("加载短剧项目详情失败：" + errMsg(e));
    } finally {
      setLoading(false);
    }
  }, [initialAssetId, projectId]);

  useEffect(() => {
    setLoading(true);
    void reloadDetail();
    api
      .get<{ items?: MediaAsset[] }>("/api/v1/assets")
      .then((res) => {
        setVoiceAssets((res.items || []).filter((x) => x.kind === "voice"));
      })
      .catch(() => setVoiceAssets([]));
  }, [reloadDetail]);

  // 剪辑成片顺序自动连播定时器
  const cutShots = useMemo(() => {
    if (!detail) return [];
    return (detail.shots || []).filter((s) => s.chapterId === (cutChapterId || detail.chapters?.[0]?.id));
  }, [cutChapterId, detail]);

  useEffect(() => {
    if (!isAutoPlayingCut || cutShots.length === 0) return;
    const cur = cutShots[playingCutIdx] || cutShots[0];
    const ms = Math.max(2000, Math.round((cur?.durationSec || 4) * 1000));
    const timer = window.setTimeout(() => {
      if (playingCutIdx + 1 < cutShots.length) {
        setPlayingCutIdx((i) => i + 1);
      } else {
        setIsAutoPlayingCut(false);
      }
    }, ms);
    return () => window.clearTimeout(timer);
  }, [cutShots, isAutoPlayingCut, playingCutIdx]);

  if (loading || !detail) {
    return (
      <div style={{ padding: 28 }}>
        <LoadingBlock rows={6} label="正在加载短剧制作全流程工作台…" />
      </div>
    );
  }

  const { project, chapters, materials, candidates, assets, shots, canvases } = detail;

  const filteredAssets = assets.filter((a) => {
    if (assetFolder === "all") return true;
    return a.folder === assetFolder || a.category === assetFolder;
  });

  const handleReviewCandidate = async (
    cand: AssetCandidate,
    action: "confirm_new" | "merge_into" | "reject"
  ) => {
    const mergeId = mergeTargetMap[cand.id];
    if (action === "merge_into" && !mergeId) {
      toast.warning("请先在下拉框中选择要归并到的目标角色/资产");
      return;
    }
    try {
      await studioApi.reviewCandidate(project.id, {
        candidateId: cand.id,
        action,
        mergeTargetAssetId: action === "merge_into" ? mergeId : undefined,
      });
      await reloadDetail();
      toast.success(
        action === "confirm_new"
          ? `已将「${cand.name}」确认为正式项目资产 (v1)`
          : action === "merge_into"
            ? `已将「${cand.name}」归并为目标资产新版本`
            : "已忽略该候选"
      );
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const handleGenerateAssetTurnaround = async (asset: ProjectAsset) => {
    setGeneratingAssetId(asset.id);
    try {
      const res = await studioApi.generateAssetImage(project.id, asset.id);
      await reloadDetail();
      onRefreshWallet();
      if (editingAsset?.id === asset.id) setEditingAsset(res.asset);
      toast.success(`已生成「${asset.name}」设定图并写入不可变版本 v${res.asset.currentVersion}`);
    } catch (e) {
      toast.error("生成设定图失败：" + errMsg(e));
    } finally {
      setGeneratingAssetId("");
    }
  };

  const handleCreateManualAsset = async () => {
    if (!newAssetName.trim()) {
      toast.warning("请输入资产名称");
      return;
    }
    try {
      await studioApi.upsertProjectAsset(project.id, {
        name: newAssetName.trim(),
        category: newAssetCategory,
        prompt: newAssetPrompt.trim() || `${newAssetName.trim()} 设定参考图`,
      });
      setCreatingAssetOpen(false);
      setNewAssetName("");
      setNewAssetPrompt("");
      await reloadDetail();
      toast.success("已新建项目资产");
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const handleSaveAssetEdit = async () => {
    if (!editingAsset) return;
    try {
      const res = await studioApi.upsertProjectAsset(project.id, {
        ...editingAsset,
      });
      setEditingAsset(res.asset);
      await reloadDetail();
      toast.success(`已保存资产设定（当前版本 v${res.asset.currentVersion}）`);
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const handleCreateProjectCanvas = async () => {
    try {
      const res = await studioApi.createCanvas({
        name: newCanvasTitle.trim() || `${project.name} · 分镜协作画布`,
        projectId: project.id,
        chapterId: newCanvasChapterId || undefined,
      });
      setNewCanvasOpen(false);
      setNewCanvasTitle("");
      await reloadDetail();
      onOpenCanvas(res.canvas.roomId);
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const handleSaveProjectSettings = async () => {
    setSavingSettings(true);
    try {
      await studioApi.updateProject(project.id, {
        name: cfgName.trim(),
        description: cfgDesc,
        aspectRatio: cfgRatio,
        stylePresetId: cfgStyleId,
        customStylePrompt: cfgCustomStyle,
        defaultTextModel: cfgTextModel,
        defaultImageModel: cfgImgModel,
        defaultVideoModel: cfgVidModel,
      });
      await reloadDetail();
      toast.success("项目全局画风与默认模型配置已保存");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSavingSettings(false);
    }
  };

  const activeCutShot = cutShots[playingCutIdx] || cutShots[0] || null;
  const activeCutMedia = (() => {
    if (!activeCutShot) return "";
    const vidList = activeCutShot.artifacts?.video || [];
    const vidId = activeCutShot.activeArtifactIds?.video;
    const hitVid = vidList.find((v) => v.id === vidId) || vidList[vidList.length - 1];
    if (hitVid?.mediaUrl) return hitVid.mediaUrl;
    const imgList = activeCutShot.artifacts?.storyboard || [];
    const imgId = activeCutShot.activeArtifactIds?.storyboard;
    const hitImg = imgList.find((v) => v.id === imgId) || imgList[imgList.length - 1];
    return hitImg?.mediaUrl || "";
  })();

  const totalCutDuration = cutShots.reduce((acc, s) => acc + (s.durationSec || 0), 0);

  return (
    <div style={{ display: "flex", flexDirection: "column", flex: 1, minHeight: 0, overflow: "hidden" }}>
      {/* 项目内顶部二级导航栏（7 大子标签页） */}
      <div className={w.projectSubHeader}>
        <div className="hh-row hh-gap-2" style={{ minWidth: 0 }}>
          <Button size="sm" variant="ghost" icon={<ArrowLeft size={14} />} onClick={onBackToList}>
            短剧列表
          </Button>
          <strong className="hh-ellipsis" style={{ fontSize: 14, maxWidth: 260 }}>
            {project.name}
          </strong>
          <Badge tone="accent">{project.aspectRatio}</Badge>
        </div>

        <nav className={w.projectTabsBar} aria-label="短剧项目制作工序">
          {PROJECT_TABS.map((item) => {
            const Icon = item.Icon;
            const active = tab === item.id;
            return (
              <button
                key={item.id}
                type="button"
                className={clsx(w.projectTabBtn, active && w.projectTabBtnActive)}
                onClick={() => setTab(item.id)}
              >
                <Icon size={13} />
                <span>{item.label}</span>
                {item.id === "assets" && candidates.length > 0 && (
                  <Badge tone="warning">{candidates.length}</Badge>
                )}
              </button>
            );
          })}
        </nav>
      </div>

      {/* ==================== Tab 1: 制作概览 (overview) ==================== */}
      {tab === "overview" && (
        <div className={w.scrollPage}>
          <div className={w.pageInner}>
            <div className={w.quickStartCard}>
              <div className="hh-row hh-between hh-gap-2" style={{ flexWrap: "wrap" }}>
                <div>
                  <h2 style={{ margin: 0, fontSize: 19 }}>{project.name}</h2>
                  <p className="hh-xs hh-muted" style={{ margin: "6px 0 0" }}>
                    {project.description}
                  </p>
                </div>
                <div className="hh-row hh-gap-2">
                  <Button
                    size="sm"
                    variant="secondary"
                    icon={<Download size={13} />}
                    onClick={() =>
                      studioApi
                        .exportProjectZip(project.id, project.name)
                        .then(() => toast.success("已导出项目 ZIP 包"))
                        .catch((e) => toast.error(errMsg(e)))
                    }
                  >
                    一键打包项目 (.zip)
                  </Button>
                  <Button size="sm" variant="primary" onClick={() => setTab("chapters")}>
                    进入剧情章节编剧台
                  </Button>
                </div>
              </div>
              <div className="hh-xs" style={{ color: "#fbbf24" }}>
                项目全局画风锁：{project.styleProfile}
              </div>
            </div>

            <div className={w.cardsGrid}>
              <div className={w.surfaceCard} style={{ cursor: "pointer" }} onClick={() => setTab("chapters")}>
                <div className="hh-row hh-between">
                  <strong>1. 剧情章节与剧作工坊</strong>
                  <Badge tone="info">{project.stats.chapterCount} 章</Badge>
                </div>
                <div className="hh-xs hh-muted">
                  已完成画面剧本：{project.stats.screenplayReadyCount} / {project.stats.chapterCount} 章；已确认资料库：{project.stats.materialCount} 份
                </div>
              </div>

              <div className={w.surfaceCard} style={{ cursor: "pointer" }} onClick={() => setTab("assets")}>
                <div className="hh-row hh-between">
                  <strong>2. 角色、场景与道具资产</strong>
                  <Badge tone={project.stats.pendingCandidateCount > 0 ? "warning" : "success"}>
                    正式 {project.stats.confirmedAssetCount} · 待审 {project.stats.pendingCandidateCount}
                  </Badge>
                </div>
                <div className="hh-xs hh-muted">
                  支持典藏五维 / 臻像四联 / 凝像双联三套设定图生成与花花音色库绑定
                </div>
              </div>

              <div className={w.surfaceCard} style={{ cursor: "pointer" }} onClick={() => setTab("storyboard")}>
                <div className="hh-row hh-between">
                  <strong>3. 连续分镜与三阶段制作</strong>
                  <Badge tone="accent">{project.stats.shotCount} 镜</Badge>
                </div>
                <div className="hh-xs hh-muted">
                  已出分镜图：{project.stats.storyboardImageCount} 镜 · 已出镜头视频：{project.stats.videoReadyShotCount} 镜
                </div>
              </div>

              <div className={w.surfaceCard} style={{ cursor: "pointer" }} onClick={() => setTab("canvases")}>
                <div className="hh-row hh-between">
                  <strong>4. 项目与章节关联画布</strong>
                  <Badge tone="info">{project.stats.linkedCanvasCount} 张画布</Badge>
                </div>
                <div className="hh-xs hh-muted">
                  进入关联画布自动挂载左侧「项目侧栏」，支持拖拽章节与引用项目角色上画布
                </div>
              </div>
            </div>
          </div>
        </div>
      )}

      {/* ==================== Tab 2: 剧情章节 (chapters) ==================== */}
      {tab === "chapters" && (
        <ProjectChaptersTab
          project={project}
          chapters={chapters}
          materials={materials}
          templates={templates}
          activeChapterId={activeChapterId}
          onSelectChapter={setActiveChapterId}
          onReloadProject={reloadDetail}
          onSwitchProjectTab={setTab}
          onOpenCanvas={(rid) => onOpenCanvas(rid)}
          onRefreshWallet={onRefreshWallet}
        />
      )}

      {/* ==================== Tab 3: 分镜制作 (storyboard) ==================== */}
      {tab === "storyboard" && (
        <ProjectStoryboardTab
          project={project}
          chapters={chapters}
          shots={shots}
          assets={assets}
          canvases={canvases}
          activeChapterId={activeChapterId}
          initialShotId={initialShotId}
          initialStage={initialStage}
          pricingConfig={pricingConfig}
          nodesMatrix={nodesMatrix}
          discountBps={discountBps}
          accountScope={accountScope}
          onSelectChapter={setActiveChapterId}
          onReloadProject={reloadDetail}
          onJumpToCanvasNodes={(cid, primaryId, focusedIds) => onOpenCanvas(cid, primaryId, focusedIds)}
          onRefreshWallet={onRefreshWallet}
        />
      )}

      {/* ==================== Tab 4: 项目画布 (canvases) ==================== */}
      {tab === "canvases" && (
        <div className={w.scrollPage}>
          <div className={w.pageInner}>
            <div className="hh-row hh-between">
              <div>
                <h2 style={{ margin: 0, fontSize: 16 }}>项目关联画布 ({canvases.length})</h2>
                <div className="hh-xs hh-muted">
                  关联画布与自由画布严格区分：打开关联画布时左侧自带「项目侧栏」（项目画风、章节预览拖拽入画布、引用项目角色资产）
                </div>
              </div>
              <Button
                size="sm"
                variant="primary"
                icon={<Plus size={14} />}
                onClick={() => {
                  setNewCanvasChapterId(activeChapterId || chapters[0]?.id || "");
                  setNewCanvasOpen(true);
                }}
              >
                新建项目关联画布
              </Button>
            </div>

            <div className={w.cardsGrid}>
              {canvases.map((cv) => (
                <div
                  key={cv.roomId}
                  className={w.projectCard}
                  onClick={() => onOpenCanvas(cv.roomId)}
                >
                  <div className="hh-row hh-between">
                    <strong className="hh-ellipsis">{cv.name}</strong>
                    {cv.isPrimaryProjectCanvas && <Badge tone="accent">项目主画布</Badge>}
                  </div>
                  <div className="hh-row-wrap hh-gap-1">
                    <Badge tone="info">{cv.nodeCount} 节点</Badge>
                    <Badge tone="neutral">{cv.edgeCount} 连线</Badge>
                    {(cv.chapterTitles || []).map((t) => (
                      <Badge key={t} tone="success">
                        绑定：{t}
                      </Badge>
                    ))}
                  </div>
                  <div className="hh-row hh-between" style={{ marginTop: "auto" }}>
                    <span className="hh-xs hh-muted">{fmtDateTime(cv.updatedAt)}</span>
                    <span className="hh-xs" style={{ color: "#fbbf24", display: "inline-flex", alignItems: "center", gap: 4 }}>
                      进入关联画布 <ExternalLink size={12} />
                    </span>
                  </div>
                </div>
              ))}
            </div>
          </div>

          <Dialog
            open={newCanvasOpen}
            onClose={() => setNewCanvasOpen(false)}
            title="新建项目 / 章节关联画布"
            size="sm"
            footer={
              <div className="hh-row hh-end hh-gap-2">
                <Button variant="ghost" onClick={() => setNewCanvasOpen(false)}>
                  取消
                </Button>
                <Button variant="primary" onClick={() => void handleCreateProjectCanvas()}>
                  创建并打开画布
                </Button>
              </div>
            }
          >
            <div className="hh-stack hh-gap-3">
              <Field label="关联画布名称">
                <Input
                  placeholder={`例如：${project.name} · 第1集打戏精修画布`}
                  value={newCanvasTitle}
                  onChange={(e) => setNewCanvasTitle(e.target.value)}
                />
              </Field>
              <Field label="绑定章节（可选，绑定后「发送到关联画布」优先路由至此画布）">
                <Select
                  value={newCanvasChapterId}
                  options={[
                    { value: "", label: "全项目通用关联画布" },
                    ...chapters.map((c) => ({ value: c.id, label: c.title })),
                  ]}
                  onChange={(e) => setNewCanvasChapterId(e.target.value)}
                />
              </Field>
            </div>
          </Dialog>
        </div>
      )}

      {/* ==================== Tab 5: 剪辑成片 (edit-cut) ==================== */}
      {tab === "edit-cut" && (
        <div className={w.scrollPage}>
          <div className={w.pageInner}>
            <div className="hh-row hh-between hh-gap-2" style={{ flexWrap: "wrap" }}>
              <div className="hh-row hh-gap-2">
                <Select
                  size="sm"
                  value={cutChapterId}
                  options={chapters.map((c) => ({ value: c.id, label: c.title }))}
                  onChange={(e) => {
                    setCutChapterId(e.target.value);
                    setPlayingCutIdx(0);
                    setIsAutoPlayingCut(false);
                  }}
                />
                <Badge tone="accent">
                  共 {cutShots.length} 镜 · 总预估时长 {totalCutDuration.toFixed(1)} 秒
                </Badge>
              </div>

              <div className="hh-row hh-gap-2">
                <Button
                  size="sm"
                  variant={isAutoPlayingCut ? "secondary" : "primary"}
                  icon={isAutoPlayingCut ? <Pause size={13} /> : <Play size={13} />}
                  disabled={cutShots.length === 0}
                  onClick={() => {
                    if (!isAutoPlayingCut && playingCutIdx >= cutShots.length - 1) {
                      setPlayingCutIdx(0);
                    }
                    setIsAutoPlayingCut((v) => !v);
                  }}
                >
                  {isAutoPlayingCut ? "暂停连播" : "按序连播本集样片"}
                </Button>
                <Button
                  size="sm"
                  variant="soft"
                  icon={<Download size={13} />}
                  disabled={cutShots.length === 0}
                  onClick={() => {
                    const timelineExport = {
                      projectName: project.name,
                      aspectRatio: project.aspectRatio,
                      totalDurationSec: totalCutDuration,
                      tracks: cutShots.map((s, idx) => ({
                        index: idx + 1,
                        shotId: s.id,
                        title: s.title,
                        durationSec: s.durationSec,
                        dialogue: s.dialogue,
                        videoUrl: (s.artifacts?.video || []).slice(-1)[0]?.mediaUrl || "",
                        storyboardUrl: (s.artifacts?.storyboard || []).slice(-1)[0]?.mediaUrl || "",
                      })),
                    };
                    saveBlob(
                      new Blob([JSON.stringify(timelineExport, null, 2)], { type: "application/json" }),
                      `${project.name}-成片时间线草稿.json`
                    );
                    toast.success("已导出成片时间线工程草稿 JSON");
                  }}
                >
                  导出成片时间线草稿
                </Button>
              </div>
            </div>

            {cutShots.length === 0 ? (
              <EmptyState
                icon={<Film size={24} />}
                title="本集暂无可剪辑镜头"
                description="请先在「剧情章节」生成连续分镜并在「分镜制作」生成分镜图或镜头视频。"
              />
            ) : (
              <div className={w.surfaceCard}>
                <div className={w.stageArtifactFrame} style={{ minHeight: 340, maxHeight: 420 }}>
                  {activeCutMedia ? (
                    /\.(mp4|webm|mov)(\?|$)/i.test(activeCutMedia) ? (
                      <video src={authMediaUrl(activeCutMedia) || ""} controls autoPlay={isAutoPlayingCut} />
                    ) : (
                      <img src={authMediaUrl(activeCutMedia) || ""} alt={activeCutShot?.title} />
                    )
                  ) : (
                    <div className="hh-stack hh-gap-2" style={{ textAlign: "center", padding: 24 }}>
                      <strong>{activeCutShot?.title}</strong>
                      <span className="hh-xs hh-muted">{activeCutShot?.actionNote}</span>
                    </div>
                  )}
                </div>

                {activeCutShot && (
                  <div className="hh-row hh-between hh-gap-2" style={{ padding: "4px 6px" }}>
                    <div>
                      <strong>
                        正在预览 ({playingCutIdx + 1}/{cutShots.length})：{activeCutShot.title}
                      </strong>
                      {activeCutShot.dialogue && (
                        <div style={{ color: "#fbbf24", fontSize: 13, marginTop: 4 }}>
                          字幕/对白：{activeCutShot.dialogue}
                        </div>
                      )}
                    </div>
                    <Badge tone="info">{activeCutShot.durationSec} 秒</Badge>
                  </div>
                )}

                <div className={w.sbTimelineStrip} style={{ borderRadius: 8 }}>
                  {cutShots.map((s, idx) => (
                    <div
                      key={s.id}
                      className={clsx(w.timelineShotCard, idx === playingCutIdx && w.timelineShotCardActive)}
                      onClick={() => {
                        setIsAutoPlayingCut(false);
                        setPlayingCutIdx(idx);
                      }}
                    >
                      <div className="hh-row hh-between">
                        <strong style={{ fontSize: 11.5 }}>#{idx + 1}</strong>
                        <span className="hh-xs hh-muted">{s.durationSec}s</span>
                      </div>
                      <div className="hh-xs hh-muted hh-ellipsis">{s.title}</div>
                      <div className="hh-xs" style={{ color: "#fbbf24" }}>
                        {(s.artifacts?.video?.length || 0) > 0
                          ? "● 视频就绪"
                          : (s.artifacts?.storyboard?.length || 0) > 0
                            ? "◐ 分镜图就绪"
                            : "○ 脚本就绪"}
                      </div>
                    </div>
                  ))}
                </div>
              </div>
            )}
          </div>
        </div>
      )}

      {/* ==================== Tab 6: 角色与资产 (assets) ==================== */}
      {tab === "assets" && (
        <div className={w.scrollPage}>
          <div className={w.pageInner}>
            {/* 顶部待确认候选审核区 */}
            {candidates.length > 0 && (
              <section
                className={w.surfaceCard}
                style={{ borderColor: "rgba(245,158,11,0.35)", background: "rgba(217,119,6,0.06)" }}
              >
                <div className="hh-row hh-between">
                  <strong>待确认提取候选 ({candidates.length} 项 · 核对原文事实与造型建议后转正或归并)</strong>
                  <Badge tone="warning">待审核</Badge>
                </div>

                <div className={w.cardsGrid}>
                  {candidates.map((cand) => (
                    <div key={cand.id} className={w.surfaceCard}>
                      <div className="hh-row hh-between">
                        <strong>{cand.name}</strong>
                        <div className="hh-row hh-gap-1">
                          <Badge tone="accent">{cand.category}</Badge>
                          <Badge tone="neutral">{cand.templateId}</Badge>
                        </div>
                      </div>
                      {cand.role && <div className="hh-xs">{cand.role}</div>}
                      {cand.quote && <div className="hh-xs hh-muted">原文引用：「{cand.quote}」</div>}
                      {cand.sourceFacts && <div className="hh-xs hh-subtle">事实：{cand.sourceFacts}</div>}
                      {cand.suggestions && <div className="hh-xs hh-muted">{cand.suggestions}</div>}

                      <div className="hh-row-wrap hh-gap-1" style={{ marginTop: 4 }}>
                        <Button
                          size="sm"
                          variant="primary"
                          icon={<CheckCircle2 size={12} />}
                          onClick={() => void handleReviewCandidate(cand, "confirm_new")}
                        >
                          确认新资产
                        </Button>
                        <Button
                          size="sm"
                          variant="ghost"
                          icon={<XCircle size={12} />}
                          onClick={() => void handleReviewCandidate(cand, "reject")}
                        >
                          忽略
                        </Button>
                      </div>

                      {assets.length > 0 && (
                        <div className="hh-row hh-gap-1" style={{ marginTop: 4 }}>
                          <Select
                            size="sm"
                            value={mergeTargetMap[cand.id] || ""}
                            options={[
                              { value: "", label: "选择已有资产归并…" },
                              ...assets.map((a) => ({ value: a.id, label: `${a.name} (v${a.currentVersion})` })),
                            ]}
                            onChange={(e) =>
                              setMergeTargetMap((prev) => ({ ...prev, [cand.id]: e.target.value }))
                            }
                          />
                          <Button
                            size="sm"
                            variant="soft"
                            icon={<GitMerge size={12} />}
                            onClick={() => void handleReviewCandidate(cand, "merge_into")}
                          >
                            归并
                          </Button>
                        </div>
                      )}
                    </div>
                  ))}
                </div>
              </section>
            )}

            {/* 文件夹分类筛选 + 手动新增 */}
            <div className="hh-row hh-between hh-gap-2" style={{ flexWrap: "wrap" }}>
              <Segmented
                value={assetFolder}
                onChange={setAssetFolder}
                items={[
                  { value: "all", label: `全部正式资产 (${assets.length})` },
                  { value: "角色", label: "角色" },
                  { value: "场景", label: "场景" },
                  { value: "道具", label: "道具" },
                  { value: "其他", label: "其他" },
                ]}
              />
              <Button size="sm" variant="primary" icon={<Plus size={13} />} onClick={() => setCreatingAssetOpen(true)}>
                手动新增项目资产
              </Button>
            </div>

            {/* 正式项目资产网格 */}
            <div className={w.cardsGrid}>
              {filteredAssets.map((a) => (
                <div key={a.id} className={w.surfaceCard}>
                  <div className="hh-row hh-between">
                    <div className="hh-row hh-gap-2">
                      <strong>{a.name}</strong>
                      <Badge tone="accent">{a.folder}</Badge>
                      <Badge tone="info">v{a.currentVersion}</Badge>
                    </div>
                    <Button
                      size="sm"
                      variant="ghost"
                      icon={<Trash2 size={12} />}
                      onClick={() =>
                        studioApi.deleteProjectAsset(project.id, a.id).then(() => reloadDetail())
                      }
                    />
                  </div>

                  {a.coverUrl ? (
                    <div className={w.historyMediaThumb}>
                      <img src={authMediaUrl(a.coverUrl) || ""} alt={a.name} />
                    </div>
                  ) : (
                    <div className={w.historyMediaThumb}>
                      <span className="hh-xs hh-muted">尚未生成设定图 · 点击下方一键出图</span>
                    </div>
                  )}

                  <div className="hh-xs hh-muted hh-ellipsis">{a.role || a.description || a.prompt}</div>

                  {a.category === "character" && (
                    <div className="hh-xs" style={{ color: "#fbbf24" }}>
                      <Mic size={11} style={{ verticalAlign: "middle", marginRight: 4 }} />
                      绑定音色：{a.voiceName || a.voiceTimbre || "未绑定专属音色"}
                    </div>
                  )}

                  <div className="hh-row hh-between hh-gap-2" style={{ marginTop: "auto" }}>
                    <Button
                      size="sm"
                      variant="secondary"
                      loading={generatingAssetId === a.id}
                      icon={<ImageIcon size={12} />}
                      onClick={() => void handleGenerateAssetTurnaround(a)}
                    >
                      {a.category === "character" ? "生成角色多视图" : "生成设定图"}
                    </Button>
                    <Button size="sm" variant="soft" onClick={() => setEditingAsset(a)}>
                      编辑卡片 / 绑定音色 ({a.versions?.length || 1}版)
                    </Button>
                  </div>
                </div>
              ))}
            </div>
          </div>

          {/* 角色/资产深度编辑 + 花花音色库绑定 + 版本链弹窗 */}
          <Dialog
            open={Boolean(editingAsset)}
            onClose={() => setEditingAsset(null)}
            title={`编辑项目资产卡 · ${editingAsset?.name || ""}`}
            description="任何提示词、出图或声音绑定变更均会生成不可变历史版本 (v1..vN)，保障关联分镜锁定指定版本不漂移"
            size="lg"
            footer={
              <div className="hh-row hh-between" style={{ width: "100%" }}>
                <Button
                  variant="soft"
                  icon={<Sparkles size={13} />}
                  loading={Boolean(editingAsset && generatingAssetId === editingAsset.id)}
                  onClick={() => editingAsset && void handleGenerateAssetTurnaround(editingAsset)}
                >
                  立即按当前提示词出图并存为新版
                </Button>
                <div className="hh-row hh-gap-2">
                  <Button variant="ghost" onClick={() => setEditingAsset(null)}>
                    关闭
                  </Button>
                  <Button variant="primary" icon={<Save size={13} />} onClick={() => void handleSaveAssetEdit()}>
                    保存修改
                  </Button>
                </div>
              </div>
            }
          >
            {editingAsset && (
              <div className="hh-stack hh-gap-3">
                <div className="hh-row-wrap hh-gap-1">
                  <span className="hh-xs hh-muted">不可变版本链：</span>
                  {(editingAsset.versions || []).map((ver) => (
                    <Button
                      key={ver.version}
                      size="sm"
                      variant={ver.version === editingAsset.currentVersion ? "primary" : "ghost"}
                      onClick={() =>
                        studioApi
                          .upsertProjectAsset(project.id, {
                            id: editingAsset.id,
                            name: editingAsset.name,
                            category: editingAsset.category,
                            prompt: editingAsset.prompt,
                            activeVersion: ver.version,
                          })
                          .then((res) => {
                            setEditingAsset(res.asset);
                            void reloadDetail();
                          })
                      }
                    >
                      v{ver.version}
                    </Button>
                  ))}
                </div>

                <FormGrid cols={2}>
                  <Field label="资产名称">
                    <Input
                      value={editingAsset.name}
                      onChange={(e) => setEditingAsset({ ...editingAsset, name: e.target.value })}
                    />
                  </Field>
                  <Field label="身份 / 核心定位">
                    <Input
                      value={editingAsset.role || editingAsset.description || ""}
                      onChange={(e) =>
                        setEditingAsset({
                          ...editingAsset,
                          role: e.target.value,
                          description: e.target.value,
                        })
                      }
                    />
                  </Field>
                </FormGrid>

                {editingAsset.category === "character" && (
                  <div className={w.surfaceCard}>
                    <strong>角色声音绑定（直连花花工具箱共享与本地音色库）</strong>
                    <FormGrid cols={2}>
                      <Field label="选择花花音色库声音资产">
                        <Select
                          value={editingAsset.voiceAssetId || ""}
                          options={[
                            { value: "", label: "暂不绑定具体干声音色" },
                            ...voiceAssets.map((va) => ({
                              value: va.id,
                              label: `${va.name} (${va.voiceMeta?.gender || ""} ${va.voiceMeta?.style || ""})`,
                            })),
                          ]}
                          onChange={(e) => {
                            const hit = voiceAssets.find((v) => v.id === e.target.value);
                            setEditingAsset({
                              ...editingAsset,
                              voiceAssetId: hit?.id || "",
                              voiceName: hit?.name || "",
                              voiceSampleUrl: hit?.mediaUrl || "",
                            });
                          }}
                        />
                      </Field>
                      <Field label="固定音色描述与演绎指导">
                        <Input
                          value={editingAsset.voiceTimbre || ""}
                          onChange={(e) =>
                            setEditingAsset({ ...editingAsset, voiceTimbre: e.target.value })
                          }
                          placeholder="例如：清冷坚定御姐音，吐字干脆利落"
                        />
                      </Field>
                    </FormGrid>
                    {editingAsset.voiceSampleUrl && (
                      <audio
                        src={authMediaUrl(editingAsset.voiceSampleUrl) || ""}
                        controls
                        style={{ width: "100%", height: 34 }}
                      />
                    )}
                  </div>
                )}

                <Field label="绘图完整设定提示词（三视图 / 四联 / 双联 / 纯净空镜）">
                  <Textarea
                    rows={7}
                    value={editingAsset.prompt}
                    onChange={(e) => setEditingAsset({ ...editingAsset, prompt: e.target.value })}
                  />
                </Field>
              </div>
            )}
          </Dialog>

          {/* 手动新建资产弹窗 */}
          <Dialog
            open={creatingAssetOpen}
            onClose={() => setCreatingAssetOpen(false)}
            title="手动新增项目资产"
            size="md"
            footer={
              <div className="hh-row hh-end hh-gap-2">
                <Button variant="ghost" onClick={() => setCreatingAssetOpen(false)}>
                  取消
                </Button>
                <Button variant="primary" onClick={() => void handleCreateManualAsset()}>
                  创建资产
                </Button>
              </div>
            }
          >
            <div className="hh-stack hh-gap-3">
              <FormGrid cols={2}>
                <Field label="资产名称">
                  <Input value={newAssetName} onChange={(e) => setNewAssetName(e.target.value)} />
                </Field>
                <Field label="分类文件夹">
                  <Select
                    value={newAssetCategory}
                    options={[
                      { value: "character", label: "角色" },
                      { value: "scene", label: "场景" },
                      { value: "prop", label: "道具" },
                      { value: "other", label: "其他" },
                    ]}
                    onChange={(e) => setNewAssetCategory(e.target.value)}
                  />
                </Field>
              </FormGrid>
              <Field label="设定提示词">
                <Textarea
                  rows={4}
                  value={newAssetPrompt}
                  onChange={(e) => setNewAssetPrompt(e.target.value)}
                />
              </Field>
            </div>
          </Dialog>
        </div>
      )}

      {/* ==================== Tab 7: 项目设置 (settings) ==================== */}
      {tab === "settings" && (
        <div className={w.scrollPage}>
          <div className={w.pageInner} style={{ maxWidth: 880 }}>
            <div className={w.surfaceCard}>
              <h2 style={{ margin: 0, fontSize: 16 }}>项目全局画风与默认算力模型设置</h2>
              <FormGrid cols={2}>
                <Field label="项目名称">
                  <Input value={cfgName} onChange={(e) => setCfgName(e.target.value)} />
                </Field>
                <Field label="画幅比例">
                  <Select
                    value={cfgRatio}
                    options={[
                      { value: "9:16", label: "9:16 竖屏短剧" },
                      { value: "16:9", label: "16:9 横屏漫剧" },
                      { value: "1:1", label: "1:1 方形" },
                    ]}
                    onChange={(e) => setCfgRatio(e.target.value)}
                  />
                </Field>
              </FormGrid>

              <Field label="项目简介">
                <Textarea rows={2} value={cfgDesc} onChange={(e) => setCfgDesc(e.target.value)} />
              </Field>

              <Field label="全局画风预设">
                <Select
                  value={cfgStyleId}
                  options={(templates?.stylePresets || []).map((sp) => ({
                    value: sp.id,
                    label: `${sp.name}（${sp.medium}）`,
                  }))}
                  onChange={(e) => setCfgStyleId(e.target.value)}
                />
              </Field>

              <Field label="自定义项目画风补充规范（填写后将完整注入资产提取 [0.画面要求] 与连续分镜【关键点前缀】）">
                <Textarea
                  rows={3}
                  placeholder="留空则使用上方预设画风规范…"
                  value={cfgCustomStyle}
                  onChange={(e) => setCfgCustomStyle(e.target.value)}
                />
              </Field>

              <FormGrid cols={3}>
                <Field label="默认剧本/提取模型">
                  <Input value={cfgTextModel} onChange={(e) => setCfgTextModel(e.target.value)} />
                </Field>
                <Field label="默认资产/分镜生图模型">
                  <Input value={cfgImgModel} onChange={(e) => setCfgImgModel(e.target.value)} />
                </Field>
                <Field label="默认镜头视频模型">
                  <Input value={cfgVidModel} onChange={(e) => setCfgVidModel(e.target.value)} />
                </Field>
              </FormGrid>

              <div className="hh-row hh-between" style={{ paddingTop: 8 }}>
                <Button
                  variant="soft"
                  icon={<Download size={13} />}
                  onClick={() =>
                    studioApi
                      .exportProjectZip(project.id, project.name)
                      .then(() => toast.success("已导出项目 ZIP 备份包"))
                  }
                >
                  导出完整项目包 (.yingce.zip)
                </Button>
                <Button
                  variant="primary"
                  loading={savingSettings}
                  icon={<Save size={14} />}
                  onClick={() => void handleSaveProjectSettings()}
                >
                  保存项目设置
                </Button>
              </div>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
