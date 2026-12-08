import { useCallback, useEffect, useMemo, useState } from "react";
import {
  Clapperboard,
  Cloud,
  Coins,
  ExternalLink,
  FolderKanban,
  History,
  Layers,
  MessageSquarePlus,
  Monitor,
  PanelLeftClose,
  PanelLeftOpen,
  Server,
  Settings,
  Sparkles,
  UserRound,
  Wand2,
  Wifi,
  WifiOff,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import { useConn } from "@/core/conn";
import { openStandaloneCanvas } from "@/core/desktop";
import { clsx, fmtPoints } from "@/core/format";
import { useSession } from "@/core/session";
import { useUi } from "@/core/ui-store";
import type { MembershipState } from "@/features/account/commerce";
import { Button, Dialog, hasOpenLayer, toast } from "@/ui";
import { CanvasModals } from "../CanvasModals";
import { CanvasSettingsModal } from "../CanvasSettingsModal";
import { YingceDocDeployPanel } from "../YingceDocDeployPanel";
import { BILLING_MODE_META, useCanvasSettings } from "../pricingEngine";
import { isEditableTarget, type CanvasSettingsTab } from "../types";
import { useCanvasController } from "../useCanvasController";
import { CanvasEditorWorkbench } from "./CanvasEditorWorkbench";
import { CreationHomeView } from "./CreationHomeView";
import { DramaProjectDetailView } from "./DramaProjectDetailView";
import { DramaProjectsView } from "./DramaProjectsView";
import { FreeCanvasListView } from "./FreeCanvasListView";
import { studioApi } from "./studioApi";
import { CanvasSkillsView, CreationHistoryView, GlobalAssetsView } from "./StudioLibraryViews";
import type {
  HistoryJumpTarget,
  HuahuaGlobalRailTab,
  ProjectDetailTab,
  ShotStage,
  StudioTemplatesPayload,
} from "./studioTypes";
import w from "./workbench.module.css";

export interface HuahuaCanvasStudioProps {
  mode: "standalone" | "embedded";
  initialRoomId?: string;
  importedBannerText?: string;
}

export function HuahuaCanvasStudio({
  mode,
  initialRoomId,
  importedBannerText,
}: HuahuaCanvasStudioProps) {
  const ctrl = useCanvasController();
  const settings = useCanvasSettings();
  const conn = useConn();
  const membership = useSession((st) => st.membership) as MembershipState | null;

  // 解析 URL 参数判断是否需要直达某张画布或某个模块
  const initialNav = useMemo(() => {
    try {
      const sp = new URLSearchParams(window.location.search);
      const rid = (initialRoomId || sp.get("roomId") || "").trim();
      const tabParam = (sp.get("studioTab") || "").trim() as HuahuaGlobalRailTab;
      if (rid) return { tab: "canvas-editor" as HuahuaGlobalRailTab, roomId: rid };
      if (tabParam) return { tab: tabParam, roomId: "" };
    } catch {
      /* ignore */
    }
    return { tab: "projects" as HuahuaGlobalRailTab, roomId: "" };
  }, [initialRoomId]);

  const [railTab, setRailTab] = useState<HuahuaGlobalRailTab>(initialNav.tab);
  const [railCollapsed, setRailCollapsed] = useState<boolean>(initialNav.tab === "canvas-editor");

  const [templates, setTemplates] = useState<StudioTemplatesPayload | null>(null);

  // 短剧制作深层定位坐标
  const [activeProjectId, setActiveProjectId] = useState<string>("");
  const [projectSubTab, setProjectSubTab] = useState<ProjectDetailTab>("overview");
  const [jumpChapterId, setJumpChapterId] = useState<string | undefined>(undefined);
  const [jumpShotId, setJumpShotId] = useState<string | undefined>(undefined);
  const [jumpShotStage, setJumpShotStage] = useState<ShotStage | undefined>(undefined);
  const [jumpAssetId, setJumpAssetId] = useState<string | undefined>(undefined);

  // 创作会话定位与画布节点定位
  const [activeConversationId, setActiveConversationId] = useState<string | undefined>(undefined);
  const [focusNodeId, setFocusNodeId] = useState<string | undefined>(undefined);
  const [focusNonce, setFocusNonce] = useState<number>(0);

  useEffect(() => {
    studioApi
      .getTemplates()
      .then((res) => setTemplates(res))
      .catch(() => null);
  }, []);

  // 外部（如工具箱 Skill/资产库「一键导入画布」）传入 initialRoomId 时自动切入该画布
  useEffect(() => {
    if (initialRoomId) {
      ctrl.switchRoom(initialRoomId);
      setRailTab("canvas-editor");
      setRailCollapsed(true);
    }
  }, [ctrl.switchRoom, initialRoomId]);

  // Ctrl / Cmd + D 在画布编辑器内快捷复制选中节点
  useEffect(() => {
    if (railTab !== "canvas-editor") return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (hasOpenLayer() || isEditableTarget(e.target)) return;
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "d") {
        e.preventDefault();
        ctrl.duplicateSelectedNodes();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [ctrl.duplicateSelectedNodes, railTab]);

  const openSettings = useCallback(
    (tab: CanvasSettingsTab = "canvas") => {
      ctrl.setModal({ type: "settings", tab });
    },
    [ctrl.setModal]
  );

  // 一体化钱包余额与会员折扣（与花花工具箱 100% 同源）
  const scale = membership?.scale || ctrl.walletSummary?.scale || 1000000;
  const userWallet = membership?.user || ctrl.walletSummary?.user;
  const activeTeam = (membership as any)?.activeTeam || ctrl.walletSummary?.activeTeam || null;
  const billingPref = userWallet?.billingPreference || "team_first";
  const discountBps = membership?.plan?.discountBps || ctrl.walletSummary?.discountBps || 0;

  const personalMicros = userWallet
    ? (userWallet.subAvailableMicros || 0) + (userWallet.topupAvailableMicros || 0)
    : 0;
  const teamMicros = activeTeam ? activeTeam.poolAvailableMicros || 0 : 0;
  const useTeamScope =
    Boolean(activeTeam) && (billingPref === "team_only" || (billingPref === "team_first" && teamMicros > 0));
  const accountScope: "personal" | "team" = useTeamScope ? "team" : "personal";
  const displayPoints = fmtPoints(useTeamScope ? teamMicros : personalMicros, scale);

  // 后台 API 连接前后状态与计费模式摘要
  const matrix = ctrl.nodesMatrix;
  const connectedNodesCount = useMemo(
    () => (matrix?.nodes || []).filter((n) => n.apiConnected).length,
    [matrix?.nodes]
  );
  const totalNodesCount = matrix?.nodes?.length || 7;
  const billingMode = ctrl.pricingConfig?.billingMode || "sandbox_free_prod_paid";
  const billingMeta = BILLING_MODE_META[billingMode] || BILLING_MODE_META.sandbox_free_prod_paid;

  // 进入短剧项目详情时自动折叠全局左栏（对齐影策 project-sidebar.js）
  const handleEnterProject = useCallback(
    (
      projectId: string,
      subTab: ProjectDetailTab = "overview",
      opts?: { chapterId?: string; shotId?: string; stage?: ShotStage; assetId?: string }
    ) => {
      setActiveProjectId(projectId);
      setProjectSubTab(subTab);
      setJumpChapterId(opts?.chapterId);
      setJumpShotId(opts?.shotId);
      setJumpShotStage(opts?.stage);
      setJumpAssetId(opts?.assetId);
      setRailTab("projects");
      setRailCollapsed(true);
    },
    []
  );

  const handleOpenCanvasEditor = useCallback(
    (roomId: string, primaryNodeId?: string) => {
      if (roomId) {
        ctrl.switchRoom(roomId);
        void ctrl.loadMetadataAndRooms(roomId);
      }
      setFocusNodeId(primaryNodeId);
      setFocusNonce((n) => n + 1);
      setRailTab("canvas-editor");
      setRailCollapsed(true);
    },
    [ctrl.loadMetadataAndRooms, ctrl.switchRoom]
  );

  // 5 维创作历史与关联画布资产历史反向精准跳转
  const handleHistoryJump = useCallback(
    (target: HistoryJumpTarget) => {
      switch (target.jumpKind) {
        case "canvas_node":
          if (target.canvasId) {
            handleOpenCanvasEditor(target.canvasId, target.nodeId);
          }
          break;
        case "shot_workbench":
          if (target.projectId) {
            handleEnterProject(target.projectId, "storyboard", {
              chapterId: target.chapterId,
              shotId: target.shotId,
              stage: (target.stage as ShotStage) || "storyboard",
            });
          }
          break;
        case "chapter_editor":
          if (target.projectId) {
            handleEnterProject(target.projectId, "chapters", {
              chapterId: target.chapterId,
            });
          }
          break;
        case "project_asset":
          if (target.projectId) {
            handleEnterProject(target.projectId, "assets", {
              assetId: target.assetId,
            });
          }
          break;
        case "conversation":
          setActiveConversationId(target.conversationId);
          setRailTab("create");
          break;
        default:
          break;
      }
    },
    [handleEnterProject, handleOpenCanvasEditor]
  );

  const handleSendCreationToFreeCanvas = useCallback(
    async (title: string, prompt: string, modality: string, mediaUrl?: string) => {
      const targetRoom = ctrl.activeRoomId || "room-main-studio";
      const kind = modality === "video" ? "video" : modality === "audio" ? "audio" : modality === "image" ? "image" : "script";
      try {
        const res = await api.post<{ importedNodeIds?: string[] }>("/api/v1/collab/rooms/import-nodes", {
          roomId: targetRoom,
          nodes: [
            {
              kind,
              title,
              prompt,
              mediaUrl: mediaUrl || "",
              status: mediaUrl ? "ready" : "idle",
            },
          ],
          edges: [],
        });
        toast.success("已送入画布节点");
        handleOpenCanvasEditor(targetRoom, res.importedNodeIds?.[0]);
      } catch (e) {
        toast.error(errMsg(e));
      }
    },
    [ctrl.activeRoomId, handleOpenCanvasEditor]
  );

  const breadcrumbLabel = useMemo(() => {
    switch (railTab) {
      case "create":
        return "创作对话";
      case "projects":
        return activeProjectId ? "短剧制作 · 项目工作台" : "短剧制作 · 项目库";
      case "free-canvas":
        return "自由画布列表";
      case "canvas-editor":
        return `无限画布 · ${ctrl.room?.name || ctrl.activeRoomId}`;
      case "assets":
        return "全局资产与音色库";
      case "skills":
        return "漫剧技能 (Skill) 广场";
      case "history":
        return "创作历史与关联画布资产历史";
      default:
        return "工作台";
    }
  }, [activeProjectId, ctrl.activeRoomId, ctrl.room?.name, railTab]);

  return (
    <div
      className={clsx(
        w.studioShell,
        mode === "standalone" ? w.studioShellStandalone : w.studioShellEmbedded
      )}
      data-canvas-theme={settings.canvasTheme}
    >
      {/* ==================== 顶部统一工作站状态栏 ==================== */}
      <header className={w.topBar}>
        <div className={w.topBarLeft}>
          <div
            className={w.brandCluster}
            onClick={() => {
              setActiveProjectId("");
              setRailTab("projects");
            }}
          >
            <span className={w.brandMark}>
              <Sparkles size={15} />
            </span>
            <div className={w.brandLabels}>
              <strong>花花画布</strong>
              <span>{mode === "standalone" ? "独立漫剧影视工作站" : "工具箱一体漫剧工作站"}</span>
            </div>
          </div>

          <div className={w.breadcrumbBar}>
            <span className="hh-ellipsis">{breadcrumbLabel}</span>
            {importedBannerText && (
              <span style={{ color: "#34d399", fontSize: 11.5 }}>· {importedBannerText}</span>
            )}
          </div>
        </div>

        {/* 中央：连接 API 前 vs 连接 API 后实时节点矩阵与计费模式胶囊 */}
        <div className={w.topBarCenter}>
          <button
            type="button"
            className={w.apiCapsule}
            onClick={() => openSettings("pricing")}
            title="查看后台连接 API 前后节点状态、4 大计费模式与多模型积分计费规则"
          >
            <span
              className={clsx(
                w.apiDot,
                matrix?.connectionStage === "full_api"
                  ? w.apiDotOnline
                  : matrix?.connectionStage === "partial_api"
                    ? w.apiDotPartial
                    : undefined
              )}
            />
            <Server size={12} />
            <span>
              {matrix?.connectionStage === "full_api"
                ? `官方 API 全模态在线 (${connectedNodesCount}/${totalNodesCount})`
                : matrix?.connectionStage === "partial_api"
                  ? `API 已接入 ${matrix.upstreamChannelCount} 渠道 (${connectedNodesCount}/${totalNodesCount})`
                  : "连接 API 前 · 本地沙盒预演"}
            </span>
            <span className={w.apiModeBadge}>{billingMeta.short}</span>
          </button>
        </div>

        {/* 右侧：一体化共享钱包充值 + 画布内置设置 + 独立窗口弹出（工具箱内模式） + 统一账号 */}
        <div className={w.topBarRight}>
          <button
            type="button"
            className={w.walletCapsule}
            onClick={() => openSettings("account")}
            title="与花花工具箱一体共享积分账本、会员折扣与团队算力池"
          >
            <Coins size={13} style={{ color: "#fbbf24" }} />
            <span>
              {useTeamScope ? "团队池 " : "积分 "}
              <strong>{displayPoints}</strong>
            </span>
            {discountBps > 0 && discountBps < 10000 && (
              <span className="hh-xs" style={{ color: "#34d399" }}>
                {(discountBps / 1000).toFixed(1)}折
              </span>
            )}
            <span className={w.walletRechargeChip}>充值</span>
          </button>

          <Button
            size="sm"
            variant="secondary"
            icon={<Settings size={13} />}
            onClick={() => openSettings("canvas")}
          >
            画布设置
          </Button>

          {mode === "embedded" && (
            <Button
              size="sm"
              variant="soft"
              icon={<ExternalLink size={13} />}
              onClick={() =>
                openStandaloneCanvas({
                  roomId: railTab === "canvas-editor" ? ctrl.activeRoomId : undefined,
                })
              }
              title="在独立全屏窗口 / HuahuaCanvas 独立进程中打开当前花花画布"
            >
              独立窗口打开
            </Button>
          )}

          <button
            type="button"
            className={w.apiCapsule}
            onClick={() => useUi.getState().openLogin()}
            title="花花工具箱 × 花花画布统一账号与本地/云服务器连接"
          >
            {conn.mode === "remote" ? <Cloud size={12} /> : <Monitor size={12} />}
            <UserRound size={12} />
            <span className="hh-ellipsis" style={{ maxWidth: 88 }}>
              {conn.user ? conn.user.displayName || conn.user.username : "本机工作区"}
            </span>
            {ctrl.wsStatus === "open" ? (
              <Wifi size={11} style={{ color: "#10b981" }} />
            ) : (
              <WifiOff size={11} style={{ color: "#f59e0b" }} />
            )}
          </button>
        </div>
      </header>

      {/* ==================== 主体：左侧影策 7 模块全局导航栏 + 右侧全功能工作台 ==================== */}
      <div className={w.bodyLayout}>
        <nav
          className={clsx(w.globalRail, railCollapsed && w.globalRailCollapsed)}
          aria-label="花花画布全局导航"
        >
          <div className={w.railGroup}>
            <button
              type="button"
              className={clsx(w.railBtn, railTab === "create" && w.railBtnActive)}
              onClick={() => setRailTab("create")}
              title="创作（多模态对话与保存到章节）"
            >
              <MessageSquarePlus size={16} />
              {!railCollapsed && <span>创作</span>}
            </button>

            <button
              type="button"
              className={clsx(w.railBtn, railTab === "projects" && w.railBtnActive)}
              onClick={() => {
                setActiveProjectId("");
                setRailTab("projects");
              }}
              title="短剧制作（项目库、剧情章节、分镜制作、项目画布、剪辑成片、角色与资产）"
            >
              <Clapperboard size={16} />
              {!railCollapsed && <span>短剧制作</span>}
            </button>

            <button
              type="button"
              className={clsx(
                w.railBtn,
                (railTab === "free-canvas" || railTab === "canvas-editor") && w.railBtnActive
              )}
              onClick={() => setRailTab("free-canvas")}
              title="自由画布与无限节点编辑器"
            >
              <Layers size={16} />
              {!railCollapsed && <span>自由画布</span>}
            </button>

            <button
              type="button"
              className={clsx(w.railBtn, railTab === "assets" && w.railBtnActive)}
              onClick={() => setRailTab("assets")}
              title="资产（全局共享与本机图库、花花音色库）"
            >
              <FolderKanban size={16} />
              {!railCollapsed && <span>资产</span>}
            </button>

            <button
              type="button"
              className={clsx(w.railBtn, railTab === "skills" && w.railBtnActive)}
              onClick={() => setRailTab("skills")}
              title="技能（漫剧 Skill 挂载与 SOP 节点流）"
            >
              <Wand2 size={16} />
              {!railCollapsed && <span>技能</span>}
            </button>

            <button
              type="button"
              className={clsx(w.railBtn, railTab === "history" && w.railBtnActive)}
              onClick={() => setRailTab("history")}
              title="创作历史与关联画布资产历史（5维反向定位跳转）"
            >
              <History size={16} />
              {!railCollapsed && <span>创作历史</span>}
            </button>
          </div>

          <div className={w.railGroup}>
            <button
              type="button"
              className={w.railBtn}
              onClick={() => openSettings("pricing")}
              title="内置画布设置、API 节点连接矩阵与积分计费规则"
            >
              <Settings size={16} />
              {!railCollapsed && <span>设置与计费</span>}
            </button>

            <button
              type="button"
              className={w.railBtn}
              onClick={() => setRailCollapsed((v) => !v)}
              title={railCollapsed ? "展开导航栏" : "折叠导航栏"}
            >
              {railCollapsed ? <PanelLeftOpen size={16} /> : <PanelLeftClose size={16} />}
              {!railCollapsed && <span>收起侧栏</span>}
            </button>
          </div>
        </nav>

        {/* 右侧主舞台 */}
        <main className={w.mainViewport}>
          {railTab === "create" && (
            <CreationHomeView
              pricingConfig={ctrl.pricingConfig}
              nodesMatrix={ctrl.nodesMatrix}
              discountBps={discountBps}
              accountScope={accountScope}
              activeConversationId={activeConversationId}
              onOpenProjectChapter={(pid, cid) =>
                handleEnterProject(pid, "chapters", { chapterId: cid })
              }
              onSendToFreeCanvas={handleSendCreationToFreeCanvas}
              onRefreshWallet={() => void ctrl.refreshCanvasBootstrap()}
            />
          )}

          {railTab === "projects" &&
            (activeProjectId ? (
              <DramaProjectDetailView
                projectId={activeProjectId}
                initialTab={projectSubTab}
                initialChapterId={jumpChapterId}
                initialShotId={jumpShotId}
                initialStage={jumpShotStage}
                initialAssetId={jumpAssetId}
                templates={templates}
                pricingConfig={ctrl.pricingConfig}
                nodesMatrix={ctrl.nodesMatrix}
                discountBps={discountBps}
                accountScope={accountScope}
                onBackToList={() => {
                  setActiveProjectId("");
                  setRailCollapsed(false);
                }}
                onOpenCanvas={(rid, primaryNodeId) => handleOpenCanvasEditor(rid, primaryNodeId)}
                onRefreshWallet={() => void ctrl.refreshCanvasBootstrap()}
              />
            ) : (
              <DramaProjectsView
                templates={templates}
                onOpenProject={(pid) => handleEnterProject(pid, "overview")}
              />
            ))}

          {railTab === "free-canvas" && (
            <FreeCanvasListView
              onOpenCanvas={(rid) => handleOpenCanvasEditor(rid)}
              onOpenProject={(pid) => handleEnterProject(pid, "canvases")}
            />
          )}

          {railTab === "canvas-editor" && (
            <CanvasEditorWorkbench
              ctrl={ctrl}
              discountBps={discountBps}
              accountScope={accountScope}
              focusNodeId={focusNodeId}
              focusNonce={focusNonce}
              onOpenSettings={openSettings}
              onOpenProject={(pid) => handleEnterProject(pid, "canvases")}
              onBackToCanvasList={() => {
                setRailTab("free-canvas");
                setRailCollapsed(false);
              }}
            />
          )}

          {railTab === "assets" && (
            <GlobalAssetsView
              activeRoomId={ctrl.activeRoomId}
              onImportedToCanvas={(rid) => handleOpenCanvasEditor(rid)}
            />
          )}

          {railTab === "skills" && (
            <CanvasSkillsView
              activeRoomId={ctrl.activeRoomId}
              onImportedToCanvas={(rid) => handleOpenCanvasEditor(rid)}
            />
          )}

          {railTab === "history" && <CreationHistoryView onJump={handleHistoryJump} />}
        </main>
      </div>

      {/* ==================== 内置画布设置中心（画布设置就在画布中） ==================== */}
      <CanvasSettingsModal
        open={ctrl.modal?.type === "settings"}
        initialTab={ctrl.modal?.type === "settings" ? ctrl.modal.tab : "canvas"}
        onClose={() => ctrl.setModal(null)}
        pricingConfig={ctrl.pricingConfig}
        nodesMatrix={ctrl.nodesMatrix}
        yingceMeta={ctrl.yingceMeta}
        isServerAdmin={ctrl.isServerAdmin}
        mediaInfoVisible={ctrl.room ? Boolean(ctrl.room.mediaInfoVisible) : true}
        onToggleMediaInfo={ctrl.toggleMediaInfo}
        onExportJson={ctrl.exportCanvasJson}
        onImportJson={ctrl.importCanvasJson}
        onOpenSnapshots={() => ctrl.setModal({ type: "snapshots" })}
        onOpenDeployDoc={() => ctrl.setModal({ type: "deploy" })}
        onRefreshBootstrap={ctrl.refreshCanvasBootstrap}
      />

      {/* ==================== AI 读接口文档一键热部署插件弹窗 ==================== */}
      <Dialog
        open={ctrl.modal?.type === "deploy"}
        onClose={() => openSettings("pricing")}
        title="AI 读接口文档一键热部署多模态插件"
        description="粘贴任意大模型/生图/生视频厂商的 API 文档或 cURL，自动生成协议插件并热加载至花花画布节点"
        size="xl"
        footer={
          <Button variant="secondary" onClick={() => openSettings("pricing")}>
            返回 API 节点与计费中心
          </Button>
        }
      >
        <div style={{ maxHeight: "72vh", overflowY: "auto" }}>
          <YingceDocDeployPanel
            yingceMeta={ctrl.yingceMeta}
            onReloadMeta={async () => {
              await ctrl.loadMetadataAndRooms();
              await ctrl.refreshCanvasBootstrap();
            }}
            onMergeDiscoveredModels={ctrl.mergeDiscoveredModels}
          />
        </div>
      </Dialog>

      {/* ==================== 协作房间 / 快照 / 审片批注 / 媒体灯箱弹窗 ==================== */}
      <CanvasModals
        modal={ctrl.modal}
        onClose={() => ctrl.setModal(null)}
        onOpenYingce={() => openSettings("pricing")}
        room={ctrl.room}
        canEdit={ctrl.canEdit}
        yingceMeta={ctrl.yingceMeta}
        onReloadMeta={ctrl.loadMetadataAndRooms}
        onRoomRestored={ctrl.applyRestoredRoom}
        onAddComment={ctrl.addComment}
        onMergeDiscoveredModels={ctrl.mergeDiscoveredModels}
        onApplyProbedModel={ctrl.applyProbedModelToActiveNode}
        onShowDiagnosticError={ctrl.showDiagnosticError}
      />
    </div>
  );
}
