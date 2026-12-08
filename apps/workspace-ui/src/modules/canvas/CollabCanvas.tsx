import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  ChevronRight,
  Clapperboard,
  Clock,
  Coins,
  FolderKanban,
  PanelLeftClose,
  PanelLeftOpen,
  Plus,
  RefreshCw,
  Sparkles,
  Swords,
  Users,
  Waypoints,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api } from "@/core/api";
import { useConn } from "@/core/conn";
import { hideEmbeddedOverlays } from "@/core/desktop";
import { clsx } from "@/core/format";
import { useRoute } from "@/core/router";
import { effectiveAvailablePoints, useSession } from "@/core/session";
import { Button, ErrorState, LoadingBlock, Page, Popover, Tooltip, toast } from "@/ui";
import type { MediaAsset } from "@/modules/skills/mediaTypes";
import { CanvasAssetsSection, mediaAssetToCanvasNode } from "./CanvasAssetsSection";
import { CanvasHistorySection } from "./CanvasHistorySection";
import { CanvasHomeSection } from "./CanvasHomeSection";
import { CanvasInspector } from "./CanvasInspector";
import { CanvasManagerView } from "./CanvasManagerView";
import { CanvasModals } from "./CanvasModals";
import { CanvasSidePlugins } from "./CanvasSidePlugins";
import { CanvasSkillsSection } from "./CanvasSkillsSection";
import { CanvasStage } from "./CanvasStage";
import { CanvasStoryboardSection } from "./CanvasStoryboardSection";
import type { ComposerRefAsset, HuahuaSection } from "./types";
import { useCanvasController } from "./useCanvasController";
import s from "./canvas.module.css";

interface NavDef {
  id: HuahuaSection;
  label: string;
  Icon: typeof Sparkles;
  tip: string;
}

const RAIL_NAV_ITEMS: NavDef[] = [
  { id: "home", label: "创作", Icon: Sparkles, tip: "多模态快速创作与灵感大厅" },
  { id: "storyboard", label: "短剧分镜", Icon: Clapperboard, tip: "单集剧本拆镜一键铺入自由画布" },
  { id: "canvas", label: "自由画布", Icon: Waypoints, tip: "我的画布管理与无限节点连线舞台" },
  { id: "skills", label: "技能与打戏", Icon: Swords, tip: "内置 108+ 插件与 Seedance 打戏提示词工坊" },
  { id: "assets", label: "资产库", Icon: FolderKanban, tip: "花花图像资产与音色资产一键置入画布" },
  { id: "history", label: "创作历史", Icon: Clock, tip: "全部历史生成作品检索与一键复用到画布" },
];

export default function CollabCanvas(_props: ToolPageProps) {
  const ctrl = useCanvasController();
  const routeSub = useRoute((st) => st.sub);
  const user = useConn((st) => st.user);
  const membership = useSession((st) => st.membership);
  const refreshMembership = useSession((st) => st.refreshMembership);

  const shellRef = useRef<HTMLDivElement | null>(null);
  const workspaceBtnRef = useRef<HTMLButtonElement | null>(null);

  const [inspectorOpen, setInspectorOpen] = useState(true);
  const [pluginsOpen, setPluginsOpen] = useState(false);
  const [workspacePopoverOpen, setWorkspacePopoverOpen] = useState(false);
  const [composerRefs, setComposerRefs] = useState<ComposerRefAsset[]>([]);
  const [fallbackPoints, setFallbackPoints] = useState<number | null>(null);
  const [refreshingPts, setRefreshingPts] = useState(false);
  const initializedWidthRef = useRef(false);
  const handledImportNonceRef = useRef("");

  const handleTogglePlugins = useCallback(() => {
    setPluginsOpen((prev) => {
      const next = !prev;
      const w = shellRef.current?.clientWidth || 0;
      if (next && w > 0 && w < 1260) {
        setInspectorOpen(false);
      }
      return next;
    });
  }, []);

  // 确保彻底关闭任何遗留桌面原生子窗口覆盖层，杜绝原生窗口遮挡界面
  useEffect(() => {
    hideEmbeddedOverlays("yingce");
  }, []);

  // 窄窗口初次进入自动收起右侧检查器，保障画布视野充足
  useEffect(() => {
    if (initializedWidthRef.current) return;
    initializedWidthRef.current = true;
    const w = shellRef.current?.clientWidth || 0;
    if (w > 0 && w < 960) setInspectorOpen(false);
  }, []);

  // 同步当前用户积分余额（优先读取会话会员状态，兼容 /api/v1/membership/me 或预检状态回退）
  const syncLivePoints = useCallback(async () => {
    setRefreshingPts(true);
    try {
      await refreshMembership();
    } catch {
      try {
        const meRes = await api.get<{ balancePoints?: number; points?: number }>("/api/v1/membership/me", {
          skipAuthPrompt: true,
          skipLicensePrompt: true,
        });
        const pts = meRes?.balancePoints ?? meRes?.points;
        if (typeof pts === "number") setFallbackPoints(pts);
      } catch {
        /* non-blocking */
      }
    } finally {
      setRefreshingPts(false);
    }
  }, [refreshMembership]);

  useEffect(() => {
    if (!membership) {
      void syncLivePoints();
    }
  }, [membership, syncLivePoints]);

  const livePoints = useMemo(() => {
    if (membership) return Math.round(effectiveAvailablePoints(membership));
    if (fallbackPoints !== null) return Math.round(fallbackPoints);
    return 0;
  }, [membership, fallbackPoints]);

  // 兼容外部模块（如资产与 Skill 库、打戏提示词）跳转直达指定画布或协作房间
  useEffect(() => {
    const targetSec = routeSub.section as HuahuaSection | undefined;
    if (
      targetSec &&
      ["home", "storyboard", "canvas", "skills", "assets", "history"].includes(targetSec)
    ) {
      ctrl.setSection(targetSec);
    }

    const skillId = String(routeSub.importedSkillId || "").trim();
    const targetRoomId = String(routeSub.roomId || "").trim();
    const wantsCollab = routeSub.mode === "collab" || Boolean(targetRoomId) || Boolean(skillId);
    if (!wantsCollab) return;

    const nonce = String(routeSub.importNonce || skillId || targetRoomId);
    if (!nonce || handledImportNonceRef.current === nonce) return;
    handledImportNonceRef.current = nonce;

    const roomToOpen = targetRoomId || ctrl.activeRoomId;
    ctrl.switchCollabRoom(roomToOpen, true);
    void ctrl.loadMetadataAndRooms(roomToOpen);

    if (routeSub.importedSkillName || skillId) {
      toast.success(`已载入「${routeSub.importedSkillName || skillId}」至协作画布`);
    }
  }, [
    routeSub.section,
    routeSub.importedSkillId,
    routeSub.importedSkillName,
    routeSub.importNonce,
    routeSub.mode,
    routeSub.roomId,
    ctrl.activeRoomId,
    ctrl.switchCollabRoom,
    ctrl.loadMetadataAndRooms,
    ctrl.setSection,
  ]);

  const activeNode = useMemo(() => {
    if (!ctrl.room) return null;
    const nodesMap = ctrl.room.nodes || {};
    if (ctrl.selectedNodeId && nodesMap[ctrl.selectedNodeId]) {
      return nodesMap[ctrl.selectedNodeId];
    }
    return null;
  }, [ctrl.room, ctrl.selectedNodeId]);

  const activeNodeCount = useMemo(
    () => Object.keys(ctrl.room?.nodes || {}).length,
    [ctrl.room?.nodes]
  );

  const handleSelectNodes = useCallback(
    (primaryId: string, ids: Set<string>) => {
      ctrl.setSelectedNodeId(primaryId);
      ctrl.setSelectedNodeIds(ids);
      if (primaryId) setInspectorOpen(true);
    },
    [ctrl.setSelectedNodeId, ctrl.setSelectedNodeIds]
  );

  // 从资产选择弹窗回填（用于创作台参考资产或画布节点参考资产）
  const handlePickVaultAsset = useCallback(
    (asset: MediaAsset, target: "composer" | "node" | "storyboard", nodeId?: string) => {
      if (target === "composer") {
        setComposerRefs((prev) => {
          if (prev.some((x) => x.id === asset.id)) return prev;
          return [
            ...prev,
            {
              id: asset.id,
              name: asset.name,
              kind: asset.kind,
              mediaUrl: asset.mediaUrl,
              prompt: asset.prompt || asset.voiceMeta?.sampleText || asset.description,
              category: asset.category,
            },
          ];
        });
        toast.success(`已添加参考资产「${asset.name}」`);
        return;
      }

      if (target === "node" && nodeId) {
        ctrl.patchNode(nodeId, {
          title: asset.name,
          mediaUrl: asset.mediaUrl,
          prompt: asset.prompt || asset.voiceMeta?.sampleText || ctrl.room?.nodes?.[nodeId]?.prompt || "",
        });
      }
    },
    [ctrl]
  );

  // 从「资产库」一键置入当前画布并自动跳转打开
  const handleSendAssetToCanvas = useCallback(
    (asset: MediaAsset, openCanvas = true) => {
      const { kind, overrides } = mediaAssetToCanvasNode(asset);
      const id = ctrl.addNodeOfKind(kind, overrides);
      if (id && openCanvas) {
        ctrl.setSection("canvas");
        ctrl.setCanvasSubView("editor");
        setInspectorOpen(true);
        toast.success(`已将资产「${asset.name}」置入画布`);
      }
    },
    [ctrl]
  );

  return (
    <Page width="flush">
      <div ref={shellRef} className={s.huahuaStudio}>
        {/* ==================== 1. 左侧可折叠导航栏（花花画布 · 创作工作台） ==================== */}
        <aside className={clsx(s.leftRail, ctrl.railCollapsed && s.leftRailCollapsed)}>
          {/* 顶部品牌头 + 折叠按钮 */}
          <div className={s.railBrand}>
            <div
              className={s.railBrandLeft}
              title="花花画布 · 创作工作台"
              onClick={() => ctrl.setSection("home")}
            >
              <div className={s.brandLogoWrap}>
                <img
                  src="/brand/huahua-logo-128.png"
                  alt="花花画布"
                  className={s.brandLogoImg}
                  draggable={false}
                />
              </div>
              {!ctrl.railCollapsed && (
                <div className={s.brandTitles}>
                  <span className={s.brandName}>花花画布</span>
                  <span className={s.brandSub}>创作工作台</span>
                </div>
              )}
            </div>

            <Tooltip
              side="right"
              content={ctrl.railCollapsed ? "展开花花画布导航栏" : "收起侧栏以释放最大画布空间"}
            >
              <button
                type="button"
                className={s.railToggleBtn}
                aria-label={ctrl.railCollapsed ? "展开导航栏" : "收起导航栏"}
                onClick={() => ctrl.setRailCollapsed((v) => !v)}
              >
                {ctrl.railCollapsed ? <PanelLeftOpen size={15} /> : <PanelLeftClose size={15} />}
              </button>
            </Tooltip>
          </div>

          {/* 快捷新建空白画布按钮 */}
          <div className={s.railNewBtnWrap}>
            {ctrl.railCollapsed ? (
              <Tooltip side="right" content="新建空白花花画布">
                <button
                  type="button"
                  className={s.railNewCanvasBtn}
                  onClick={() => ctrl.createPersonalCanvas("新建花花创作画布", true)}
                >
                  <Plus size={16} />
                </button>
              </Tooltip>
            ) : (
              <button
                type="button"
                className={s.railNewCanvasBtn}
                onClick={() => ctrl.createPersonalCanvas("新建花花创作画布", true)}
              >
                <Plus size={15} />
                <span>新建空白画布</span>
              </button>
            )}
          </div>

          {/* 六大核心工具导航（全部围绕画布服务） */}
          <nav className={s.railNav} aria-label="花花画布主导航">
            {RAIL_NAV_ITEMS.map((item) => {
              const Icon = item.Icon;
              const isActive = ctrl.section === item.id;
              const btn = (
                <button
                  key={item.id}
                  type="button"
                  className={clsx(s.railNavItem, isActive && s.railNavItemActive)}
                  onClick={() => {
                    ctrl.setSection(item.id);
                  }}
                >
                  <Icon size={16} style={{ flexShrink: 0 }} />
                  {!ctrl.railCollapsed && (
                    <>
                      <span>{item.label}</span>
                      {item.id === "canvas" && activeNodeCount > 0 && (
                        <span className={s.railNavBadge}>{activeNodeCount}</span>
                      )}
                    </>
                  )}
                </button>
              );
              return ctrl.railCollapsed ? (
                <Tooltip key={item.id} side="right" content={`${item.label} · ${item.tip}`}>
                  {btn}
                </Tooltip>
              ) : (
                btn
              );
            })}
          </nav>

          {/* 底部工作区指示与实时可用积分胶囊（严格不展示外部设置或后台入口） */}
          <div className={s.railFooter}>
            {ctrl.railCollapsed ? (
              <>
                <Tooltip
                  side="right"
                  content={
                    ctrl.storageMode === "personal"
                      ? "个人工作区 · 本机保存（点击切换协作模式）"
                      : "团队共享协作 · 实时同步（点击切换工作区）"
                  }
                >
                  <button
                    ref={workspaceBtnRef}
                    type="button"
                    className={s.railCollapsedIconPill}
                    onClick={() => setWorkspacePopoverOpen((v) => !v)}
                  >
                    {ctrl.storageMode === "personal" ? <Waypoints size={16} /> : <Users size={16} />}
                  </button>
                </Tooltip>
                <Tooltip side="right" content={`可用积分：${livePoints.toLocaleString()}（点击刷新）`}>
                  <button
                    type="button"
                    className={s.railCollapsedIconPill}
                    onClick={() => void syncLivePoints()}
                  >
                    <Coins size={16} />
                  </button>
                </Tooltip>
              </>
            ) : (
              <>
                <button
                  ref={workspaceBtnRef}
                  type="button"
                  className={s.workspaceSwitchCard}
                  onClick={() => setWorkspacePopoverOpen((v) => !v)}
                >
                  <span
                    className={clsx(
                      s.workspaceDot,
                      ctrl.storageMode === "collab" && s.workspaceDotTeam
                    )}
                  />
                  <div className={s.workspaceTexts}>
                    <span className={s.workspaceTitle}>
                      {ctrl.storageMode === "personal"
                        ? "个人工作区 · 本机保存"
                        : "团队共享协作 · 实时同步"}
                    </span>
                    <span className={s.workspaceSub}>
                      {user?.displayName || user?.username || "花花创作者"} · {ctrl.room?.name || "就绪"}
                    </span>
                  </div>
                  <ChevronRight size={14} style={{ color: "var(--hc-text-3)", flexShrink: 0 }} />
                </button>

                <div className={s.pointsCapsule}>
                  <span className="hh-row hh-gap-1">
                    <Coins size={13} />
                    <span>可用积分</span>
                  </span>
                  <span className="hh-row hh-gap-1">
                    <strong>{livePoints.toLocaleString()}</strong>
                    <button
                      type="button"
                      style={{
                        border: "none",
                        background: "transparent",
                        color: "#92400E",
                        cursor: "pointer",
                        padding: 2,
                        display: "grid",
                        placeItems: "center",
                      }}
                      title="刷新积分余额"
                      onClick={() => void syncLivePoints()}
                    >
                      <RefreshCw size={11} className={refreshingPts ? "hh-spin" : undefined} />
                    </button>
                  </span>
                </div>
              </>
            )}
          </div>
        </aside>

        {/* 工作区切换轻量浮层（仅切换个人画布或团队实时协作空间） */}
        <Popover
          open={workspacePopoverOpen}
          onClose={() => setWorkspacePopoverOpen(false)}
          anchorEl={workspaceBtnRef.current}
          side="top"
          align="start"
          width={256}
        >
          <div className="hh-col hh-gap-2" style={{ padding: 4 }}>
            <span style={{ fontSize: 11.5, fontWeight: 700, color: "var(--hc-text-3)", padding: "2px 4px" }}>
              切换画布工作空间
            </span>

            <button
              type="button"
              className={s.workspaceSwitchCard}
              style={
                ctrl.storageMode === "personal"
                  ? { borderColor: "#D97706", background: "#FFF9EF" }
                  : undefined
              }
              onClick={() => {
                ctrl.setStorageMode("personal");
                setWorkspacePopoverOpen(false);
                toast.success("已切换至个人工作区（本机实时自动保存）");
              }}
            >
              <span className={s.workspaceDot} />
              <div className={s.workspaceTexts}>
                <span className={s.workspaceTitle}>个人工作区 · 本机保存</span>
                <span className={s.workspaceSub}>独立敏捷创作，支持 JSON 导入导出</span>
              </div>
            </button>

            <button
              type="button"
              className={s.workspaceSwitchCard}
              style={
                ctrl.storageMode === "collab"
                  ? { borderColor: "#D97706", background: "#FFF9EF" }
                  : undefined
              }
              onClick={() => {
                ctrl.setStorageMode("collab");
                ctrl.setSection("canvas");
                setWorkspacePopoverOpen(false);
                toast.success("已切换至团队共享协作空间");
              }}
            >
              <span className={clsx(s.workspaceDot, s.workspaceDotTeam)} />
              <div className={s.workspaceTexts}>
                <span className={s.workspaceTitle}>团队共享协作 · 实时同步</span>
                <span className={s.workspaceSub}>多光标同步编排、批注与历史快照</span>
              </div>
            </button>
          </div>
        </Popover>

        {/* ==================== 2. 主工作台视口 ==================== */}
        <main className={s.mainViewport}>
          {!(
            ctrl.section === "canvas" &&
            ctrl.canvasSubView === "editor" &&
            (ctrl.storageMode !== "personal" || Boolean(ctrl.room))
          ) &&
            !pluginsOpen && (
              <button
                type="button"
                className={s.floatingPluginsDockBtn}
                onClick={handleTogglePlugins}
                title="打开右侧工具箱全能小插件侧边栏"
              >
                <span>🧩 画布小插件</span>
              </button>
            )}

          {/* Section 1: 创作（多模态快速创作器 + 4 快捷卡 + 最近画布 + 灵感大厅） */}
          {ctrl.section === "home" && (
            <CanvasHomeSection
              refAssets={composerRefs}
              onRemoveRefAsset={(id) => setComposerRefs((prev) => prev.filter((x) => x.id !== id))}
              onOpenAssetPicker={() => ctrl.setModal({ type: "asset-picker", target: "composer" })}
              personalCanvases={ctrl.personalCanvases}
              activePersonalId={ctrl.activePersonalId}
              onCreateBlankCanvas={() => ctrl.createPersonalCanvas("新建花花创作画布", true)}
              onOpenPersonalCanvas={(id) => ctrl.openPersonalCanvas(id)}
              onNavigateSection={(sec) => {
                if (sec === "canvas") ctrl.setCanvasSubView("manager");
                ctrl.setSection(sec);
              }}
              onSpawnPipeline={ctrl.spawnPipeline}
            />
          )}

          {/* Section 2: 短剧分镜（剧本 -> 角色锚点 -> 分镜表 -> 一键铺入自由画布并连线） */}
          {ctrl.section === "storyboard" && (
            <CanvasStoryboardSection onSpawnPipeline={ctrl.spawnPipeline} />
          )}

          {/* Section 3: 自由画布（我的画布管理网格 + 全视口无限节点连线编辑器） */}
          {ctrl.section === "canvas" &&
            (ctrl.canvasSubView === "manager" || (ctrl.storageMode === "personal" && !ctrl.room) ? (
              <CanvasManagerView
                storageMode={ctrl.storageMode}
                onChangeStorageMode={(m) => ctrl.setStorageMode(m)}
                personalCanvases={ctrl.personalCanvases}
                activePersonalId={ctrl.activePersonalId}
                onCreatePersonalCanvas={(name) => ctrl.createPersonalCanvas(name, true)}
                onOpenPersonalCanvas={(id) => ctrl.openPersonalCanvas(id)}
                onDuplicatePersonalCanvas={ctrl.duplicatePersonalCanvas}
                onRenamePersonalCanvas={(name, id) => ctrl.renameActiveCanvas(name, id)}
                onDeletePersonalCanvas={ctrl.deletePersonalCanvas}
                onExportPersonalCanvas={(cvs) => void ctrl.exportCanvasJson(cvs)}
                onImportCanvasFile={(file, asNew) => void ctrl.importCanvasJson(file, asNew)}
                roomsList={ctrl.roomsList}
                activeRoomId={ctrl.activeRoomId}
                onOpenCollabRoom={(rid) => ctrl.switchCollabRoom(rid, true)}
                onRequestCreateCollabRoom={() => ctrl.setModal({ type: "create-room" })}
                onRequestJoinCollabRoom={() => ctrl.setModal({ type: "join-room" })}
              />
            ) : ctrl.storageMode === "collab" && !ctrl.metaLoaded ? (
              <div style={{ padding: 28 }}>
                <LoadingBlock rows={5} label="正在连接花花团队实时协作画布…" />
              </div>
            ) : ctrl.storageMode === "collab" && ctrl.loadError && !ctrl.room ? (
              <div style={{ padding: 28 }}>
                <ErrorState error={ctrl.loadError} onRetry={() => void ctrl.loadMetadataAndRooms()} />
              </div>
            ) : (
              <div className={s.workspace}>
                <CanvasStage
                  room={ctrl.room}
                  storageMode={ctrl.storageMode}
                  saveState={ctrl.saveState}
                  wsStatus={ctrl.wsStatus}
                  self={ctrl.self}
                  peers={ctrl.peers}
                  canEdit={ctrl.canEdit}
                  canComment={ctrl.canComment}
                  gridSnap={ctrl.gridSnap}
                  onToggleGridSnap={() => ctrl.setGridSnap((v) => !v)}
                  inspectorOpen={inspectorOpen}
                  onToggleInspector={() => {
                    setInspectorOpen((prev) => {
                      const next = !prev;
                      const w = shellRef.current?.clientWidth || 0;
                      if (next && w > 0 && w < 1260) {
                        setPluginsOpen(false);
                      }
                      return next;
                    });
                  }}
                  pluginsOpen={pluginsOpen}
                  onTogglePlugins={handleTogglePlugins}
                  onBackToManager={() => ctrl.setCanvasSubView("manager")}
                  onRenameCanvas={(nextName) => ctrl.renameActiveCanvas(nextName)}
                  view={ctrl.view}
                  setView={ctrl.setView}
                  stageSize={ctrl.stageSize}
                  onStageSizeChange={ctrl.setStageSize}
                  tool={ctrl.tool}
                  onSetTool={ctrl.setTool}
                  spacePressed={ctrl.spacePressed}
                  selectedNodeId={ctrl.selectedNodeId}
                  selectedNodeIds={ctrl.selectedNodeIds}
                  onSelectNodes={handleSelectNodes}
                  onAddNode={(kind) => {
                    ctrl.addNodeOfKind(kind);
                    setInspectorOpen(true);
                  }}
                  onRunNode={(nid) => void ctrl.generateNode(nid)}
                  onDuplicateNode={(nid) => ctrl.duplicateSelectedNodes(nid)}
                  onAutoArrange={ctrl.autoArrangeNodes}
                  undoCount={ctrl.undoCount}
                  redoCount={ctrl.redoCount}
                  onUndo={() => void ctrl.applyUndoRedo(true)}
                  onRedo={() => void ctrl.applyUndoRedo(false)}
                  onExportJson={() => void ctrl.exportCanvasJson()}
                  onImportJson={(file) => void ctrl.importCanvasJson(file, false)}
                  onOpenInvite={() => ctrl.setModal({ type: "invite" })}
                  onOpenSnapshots={() => ctrl.setModal({ type: "snapshots" })}
                  onPushUndo={ctrl.pushUndoSnapshot}
                  onNodesLocalMove={ctrl.updateNodesLocalPositions}
                  onSendNodeMove={ctrl.sendNodeMove}
                  onToggleNodeLock={ctrl.toggleNodeLock}
                  onDeleteNode={ctrl.deleteNode}
                  onCancelTask={ctrl.cancelTask}
                  onAddEdge={ctrl.addEdge}
                  onDeleteEdge={ctrl.deleteEdge}
                  onRequestAddComment={(x, y) => ctrl.setModal({ type: "comment", x, y })}
                  onToggleCommentResolved={ctrl.toggleCommentResolved}
                  onSendAwareness={ctrl.sendAwareness}
                  onZoomIn={ctrl.zoomIn}
                  onZoomOut={ctrl.zoomOut}
                  onZoomReset={ctrl.zoomReset}
                  onFitView={ctrl.fitView}
                  onPanToWorld={ctrl.panToWorldPoint}
                  onPreviewMedia={(data) => ctrl.setModal({ type: "media", data })}
                />

                {inspectorOpen && (
                  <CanvasInspector
                    room={ctrl.room}
                    storageMode={ctrl.storageMode}
                    self={ctrl.self}
                    peers={ctrl.peers}
                    quota={ctrl.quota}
                    gatewayMeta={ctrl.gatewayMeta}
                    wsStatus={ctrl.wsStatus}
                    reconnectDelaySec={ctrl.reconnectDelaySec}
                    canEdit={ctrl.canEdit}
                    activeNode={activeNode}
                    selectedCount={ctrl.selectedNodeIds.size}
                    onClose={() => setInspectorOpen(false)}
                    onFollowPeer={ctrl.followPeer}
                    onSaveNode={(nodeId, fields) => ctrl.patchNode(nodeId, fields)}
                    onGenerateNode={(nodeId, fields) => ctrl.generateNode(nodeId, fields)}
                    onDuplicateNode={(nodeId) => ctrl.duplicateSelectedNodes(nodeId)}
                    onToggleLock={ctrl.toggleNodeLock}
                    onDeleteNode={ctrl.deleteNode}
                    onPreviewMedia={(data) => ctrl.setModal({ type: "media", data })}
                    onOpenAssetPicker={(nodeId) =>
                      ctrl.setModal({ type: "asset-picker", target: "node", nodeId })
                    }
                  />
                )}
              </div>
            ))}

          {/* Section 4: 技能与打戏（108+ 内置插件 & Seedance 打戏提示词工坊） */}
          {ctrl.section === "skills" && (
            <CanvasSkillsSection
              gatewayMeta={ctrl.gatewayMeta}
              onAddSingleNode={(kind, overrides) => {
                const id = ctrl.addNodeOfKind(kind, overrides);
                if (id) {
                  ctrl.setSection("canvas");
                  ctrl.setCanvasSubView("editor");
                  setInspectorOpen(true);
                }
              }}
              onSpawnPipeline={ctrl.spawnPipeline}
            />
          )}

          {/* Section 5: 资产库（花花图像资产与音色资产直连画布） */}
          {ctrl.section === "assets" && (
            <CanvasAssetsSection
              storageMode={ctrl.storageMode}
              activeRoomId={ctrl.activeRoomId}
              onSendAssetToCanvas={handleSendAssetToCanvas}
            />
          )}

          {/* Section 6: 创作历史（全部生成作品检索、预览、下载与一键复用到画布） */}
          {ctrl.section === "history" && (
            <CanvasHistorySection
              historyItems={ctrl.historyItems}
              personalCanvases={ctrl.personalCanvases}
              onReuseToCanvas={(kind, overrides) => {
                const id = ctrl.addNodeOfKind(kind, overrides);
                if (id) {
                  ctrl.setSection("canvas");
                  ctrl.setCanvasSubView("editor");
                  setInspectorOpen(true);
                }
              }}
              onPreviewMedia={(data) => ctrl.setModal({ type: "media", data })}
              onRemoveHistoryItem={ctrl.removeHistoryItem}
            />
          )}
        </main>

        {/* ==================== 3. 右侧工具箱全能小插件侧边栏（340px 宽，不遮挡左栏与自由画布） ==================== */}
        <CanvasSidePlugins
          open={pluginsOpen}
          onClose={() => setPluginsOpen(false)}
          onInsertNode={(kind, overrides) => {
            const id = ctrl.addNodeOfKind(kind, overrides);
            if (id) {
              ctrl.setSection("canvas");
              ctrl.setCanvasSubView("editor");
              toast.success(`已生成「${overrides.title || "新节点"}」入画布`);
            }
          }}
        />

        {/* 统一弹窗层（资产快选 / 媒体灯箱 / 团队房间邀请码 / 历史快照 / 审片批注） */}
        <CanvasModals
          modal={ctrl.modal}
          onClose={() => ctrl.setModal(null)}
          room={ctrl.room}
          canEdit={ctrl.canEdit}
          onReloadMeta={ctrl.loadMetadataAndRooms}
          onSwitchCollabRoom={(rid) => ctrl.switchCollabRoom(rid, true)}
          onRoomRestored={ctrl.applyRestoredRoom}
          onAddComment={ctrl.addComment}
          onPickVaultAsset={handlePickVaultAsset}
        />
      </div>
    </Page>
  );
}
