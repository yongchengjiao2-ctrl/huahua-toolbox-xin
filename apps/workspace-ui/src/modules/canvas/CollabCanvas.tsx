import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  CheckCircle2,
  Coins,
  FolderKanban,
  Layers,
  Maximize2,
  RefreshCw,
  Rocket,
  ShieldCheck,
  Sparkles,
  Users,
  X,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg } from "@/core/api";
import { hideEmbeddedOverlays, isInDesktopShell } from "@/core/desktop";
import { useRoute } from "@/core/router";
import { Badge, Button, ErrorState, LoadingBlock, Page, Popover, toast } from "@/ui";
import { CanvasAssetDrawer } from "./CanvasAssetDrawer";
import { CanvasInspector } from "./CanvasInspector";
import { CanvasModals } from "./CanvasModals";
import { CanvasStage } from "./CanvasStage";
import { CanvasToolbar } from "./CanvasToolbar";
import { YingceDocDeployPanel } from "./YingceDocDeployPanel";
import { YingceNativePanel } from "./YingceNativePanel";
import { useCanvasController } from "./useCanvasController";
import s from "./canvas.module.css";

type CanvasWorkspaceMode = "native" | "collab" | "deploy";

interface ImportedSkillBanner {
  skillId: string;
  skillName: string;
  roomId: string;
  nodesCount: number;
  edgesCount: number;
  syncedPath: string;
  nonce: string;
}

interface YingceBillingStatus {
  ok?: boolean;
  bridgeReady?: boolean;
  enforceBilling?: boolean;
  userId?: string;
  username?: string;
  role?: string;
  planName?: string;
  balancePoints?: number;
  checkoutPortal?: string;
  billingProtocol?: string;
  checkedAt?: string;
}

interface YingceBillingPrecheckResult {
  ok?: boolean;
  allowed?: boolean;
  enforceBilling?: boolean;
  balancePoints?: number;
  estimatedUnits?: number;
  reservationId?: string;
  reason?: string;
  checkoutUrl?: string;
}

export default function CollabCanvas(_props: ToolPageProps) {
  const inDesktopShell = isInDesktopShell();
  const routeSub = useRoute((st) => st.sub);
  // #24: 点击漫剧创作中的「画布」立即默认直出影策无限画布 (native)，协作画布与接口部署作为次级入口保留
  const [mode, setMode] = useState<CanvasWorkspaceMode>(() => {
    if (routeSub.mode === "collab" || routeSub.mode === "native" || routeSub.mode === "deploy") {
      return routeSub.mode;
    }
    return "native";
  });

  const ctrl = useCanvasController();
  const shellRef = useRef<HTMLDivElement | null>(null);
  const billingBtnRef = useRef<HTMLButtonElement | null>(null);
  const [inspectorOpen, setInspectorOpen] = useState(true);
  const [assetDrawerOpen, setAssetDrawerOpen] = useState(false);
  const initializedWidthRef = useRef(false);
  const handledImportNonceRef = useRef("");
  const [importedBanner, setImportedBanner] = useState<ImportedSkillBanner | null>(null);

  // #26 / #27: 影策支付与积分预留联动状态（非阻塞，当前全功能开放）
  const [billingStatus, setBillingStatus] = useState<YingceBillingStatus | null>(null);
  const [billingLoading, setBillingLoading] = useState(false);
  const [billingOpen, setBillingOpen] = useState(false);
  const [precheckLoading, setPrecheckLoading] = useState(false);
  const [precheckResult, setPrecheckResult] = useState<YingceBillingPrecheckResult | null>(null);

  const loadBillingStatus = useCallback(async (opts: { silent?: boolean } = {}) => {
    if (!opts.silent) setBillingLoading(true);
    try {
      const res = await api.get<YingceBillingStatus>("/api/v1/yingce/billing/status", {
        skipAuthPrompt: true,
        skipLicensePrompt: true,
      });
      if (res) setBillingStatus(res);
    } catch {
      // 非阻塞：即使离线/预览也保留默认预留联动展示，不阻断创作
    } finally {
      if (!opts.silent) setBillingLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadBillingStatus({ silent: true });
  }, [loadBillingStatus]);

  const handleTestBillingPrecheck = useCallback(async () => {
    setPrecheckLoading(true);
    try {
      const res = await api.post<YingceBillingPrecheckResult>(
        "/api/v1/yingce/billing/precheck",
        {
          action: "image_gen",
          model: "yingce-preview",
          estimatedUnits: 1,
          taskId: `precheck_${Date.now()}`,
        },
        { skipAuthPrompt: true, skipLicensePrompt: true }
      );
      setPrecheckResult(res || null);
      if (res?.allowed) {
        toast.success("影策支付预检接口连通正常（当前全功能开放放行）");
      } else {
        toast.info(res?.reason || "预检已返回计费状态");
      }
      void loadBillingStatus({ silent: true });
    } catch (e) {
      toast.error("预检接口测试失败：" + errMsg(e));
    } finally {
      setPrecheckLoading(false);
    }
  }, [loadBillingStatus]);

  // 小窗口（例如 560x380）初次打开时默认折叠检查器，保证画布舞台视野完整
  useEffect(() => {
    if (initializedWidthRef.current) return;
    initializedWidthRef.current = true;
    const w = shellRef.current?.clientWidth || 0;
    if (w > 0 && w < 760) setInspectorOpen(false);
  }, []);

  const handleModeChange = useCallback((nextMode: CanvasWorkspaceMode) => {
    if (nextMode !== "native") {
      hideEmbeddedOverlays("yingce");
    }
    setMode(nextMode);
  }, []);

  // 接收来自 SkillHub「一键导入影策无限画布」的直达参数：自动切换对应模式/房间并弹出成功载入提示卡片
  useEffect(() => {
    const skillId = String(routeSub.importedSkillId || "").trim();
    if (!skillId) return;
    const nonce = String(routeSub.importNonce || skillId);
    if (handledImportNonceRef.current === nonce) return;
    handledImportNonceRef.current = nonce;

    const targetMode: CanvasWorkspaceMode =
      routeSub.mode === "collab" ? "collab" : routeSub.mode === "deploy" ? "deploy" : "native";
    const targetRoomId = String(routeSub.roomId || "").trim();

    handleModeChange(targetMode);
    if (targetRoomId) {
      ctrl.switchRoom(targetRoomId);
      void ctrl.loadMetadataAndRooms(targetRoomId);
    } else {
      void ctrl.loadMetadataAndRooms();
    }

    setImportedBanner({
      skillId,
      skillName: String(routeSub.importedSkillName || skillId),
      roomId: targetRoomId || ctrl.activeRoomId,
      nodesCount: Number(routeSub.importedNodes || 0),
      edgesCount: Number(routeSub.importedEdges || 0),
      syncedPath: String(routeSub.syncedPath || ""),
      nonce,
    });
  }, [
    routeSub.importedSkillId,
    routeSub.importedSkillName,
    routeSub.importedNodes,
    routeSub.importedEdges,
    routeSub.syncedPath,
    routeSub.importNonce,
    routeSub.mode,
    routeSub.roomId,
    handleModeChange,
    ctrl.switchRoom,
    ctrl.loadMetadataAndRooms,
    ctrl.activeRoomId,
  ]);

  const pluginCount =
    ctrl.yingceMeta.stats?.totalPlugins || ctrl.yingceMeta.plugins.length || 0;

  const activeNode = useMemo(() => {
    if (!ctrl.room) return null;
    const nodesMap = ctrl.room.nodes || {};
    if (ctrl.selectedNodeId && nodesMap[ctrl.selectedNodeId]) {
      return nodesMap[ctrl.selectedNodeId];
    }
    const first = Object.values(nodesMap)[0];
    return first || null;
  }, [ctrl.room, ctrl.selectedNodeId]);

  const handleSelectNodes = useCallback(
    (primaryId: string, ids: Set<string>) => {
      ctrl.setSelectedNodeId(primaryId);
      ctrl.setSelectedNodeIds(ids);
    },
    [ctrl.setSelectedNodeId, ctrl.setSelectedNodeIds]
  );

  const billingProtocol = billingStatus?.billingProtocol || "huahua-yingce-billing-v1";
  const balancePoints = Number(billingStatus?.balancePoints ?? 0);
  const enforceBilling = Boolean(billingStatus?.enforceBilling);

  return (
    <Page width="flush">
      <div ref={shellRef} className={s.shell}>
        {/* 顶部主/次模式栏：默认直出影策无限画布，保留协作房间与接口部署作为次级入口 + 非阻塞支付预留联动徽标 */}
        <div className={s.modeStrip}>
          <div className="hh-row-wrap hh-gap-2">
            <Button
              size="sm"
              variant={mode === "native" ? "primary" : "soft"}
              icon={<Sparkles size={14} />}
              onClick={() => handleModeChange("native")}
            >
              影策无限画布
            </Button>

            <div className={s.secondaryModes}>
              <Button
                size="sm"
                variant={mode === "collab" ? "secondary" : "ghost"}
                icon={<Users size={13} />}
                onClick={() => handleModeChange("collab")}
              >
                多人协作房间
              </Button>
              <Button
                size="sm"
                variant={mode === "deploy" ? "secondary" : "ghost"}
                icon={<Rocket size={13} />}
                onClick={() => handleModeChange("deploy")}
              >
                接口文档部署{pluginCount > 0 ? ` (${pluginCount})` : ""}
              </Button>
            </div>
          </div>

          <div className={s.modeStripMeta}>
            <Button
              size="sm"
              variant={assetDrawerOpen ? "primary" : "soft"}
              icon={<FolderKanban size={13} />}
              onClick={() => setAssetDrawerOpen((v) => !v)}
              title="随时从画布连接共享/本地资产图库、声音库与 Skill 库"
            >
              连接资产库 (图/声音)
            </Button>

            <button
              ref={billingBtnRef}
              type="button"
              className={s.billingPill}
              onClick={() => setBillingOpen((v) => !v)}
              title="查看花花 × 影策统一支付/积分预留联动协议与预检接口测试"
            >
              <span className={s.billingPillDot} />
              <ShieldCheck size={13} style={{ color: "var(--success)" }} />
              <span>
                {enforceBilling
                  ? `影策计费已启用 · 余额 ${balancePoints} 积分`
                  : "影策支付接口已预留联动 · 当前全功能开放"}
              </span>
            </button>

            <Badge tone={inDesktopShell ? "success" : "info"} icon={<Layers size={12} />}>
              {inDesktopShell ? "桌面原生宿主" : "浏览器模式"}
            </Badge>
          </div>
        </div>

        {/* 影策支付/积分预留联动详情 Popover（非阻塞） */}
        <Popover
          open={billingOpen}
          onClose={() => setBillingOpen(false)}
          anchorEl={billingBtnRef.current}
          side="bottom"
          align="end"
          width={380}
        >
          <div className={s.billingPopover}>
            <div className="hh-row hh-between hh-gap-2">
              <div className="hh-row hh-gap-2">
                <Coins size={16} style={{ color: "var(--accent-text)" }} />
                <strong className="hh-small">影策 × 花花统一计费桥接状态</strong>
              </div>
              <Badge tone="success" dot>
                {billingStatus?.bridgeReady === false ? "待连接" : "已预留连通"}
              </Badge>
            </div>

            <p className="hh-xs hh-muted" style={{ margin: 0, lineHeight: 1.55 }}>
              已为影策无限画布完整预留花花积分预检（precheck）、结算（settle）与失败退款（refund）联动接口。
              当前处于全功能免费开放期，不会拦截任何生图或视频生成操作。
            </p>

            <div className={s.billingKvGrid}>
              <div className={s.billingKvItem}>
                <span className="hh-xs hh-subtle">关联花花积分余额</span>
                <span className={s.billingKvVal}>{balancePoints.toLocaleString()} 积分</span>
              </div>
              <div className={s.billingKvItem}>
                <span className="hh-xs hh-subtle">当前套餐 / 阶段</span>
                <span className={s.billingKvVal}>{billingStatus?.planName || "全功能开放体验期"}</span>
              </div>
              <div className={s.billingKvItem}>
                <span className="hh-xs hh-subtle">联动协议版本</span>
                <span className={`${s.billingKvVal} hh-mono`} style={{ fontSize: 11.5 }}>
                  {billingProtocol}
                </span>
              </div>
              <div className={s.billingKvItem}>
                <span className="hh-xs hh-subtle">计费拦截策略</span>
                <span className={s.billingKvVal}>
                  {enforceBilling ? "强制扣点" : "透传放行（全开放）"}
                </span>
              </div>
            </div>

            {precheckResult && (
              <div className={s.billingPrecheckBox}>
                <div className="hh-row hh-between">
                  <strong style={{ color: "var(--success)" }}>
                    {precheckResult.allowed ? "✓ 预检放行通过" : "× 预检提示余额不足"}
                  </strong>
                  {precheckResult.reservationId && (
                    <code className="hh-mono">{precheckResult.reservationId}</code>
                  )}
                </div>
                <div>{precheckResult.reason || "预检响应成功"}</div>
              </div>
            )}

            <div className="hh-row hh-between hh-gap-2">
              <Button
                size="sm"
                variant="ghost"
                icon={<RefreshCw size={12} />}
                loading={billingLoading}
                onClick={() => void loadBillingStatus()}
              >
                刷新状态
              </Button>
              <Button
                size="sm"
                variant="primary"
                icon={<ShieldCheck size={13} />}
                loading={precheckLoading}
                onClick={() => void handleTestBillingPrecheck()}
              >
                测试预检接口
              </Button>
            </div>
          </div>
        </Popover>

        {/* SkillHub 一键导入成功载入提示卡片 */}
        {importedBanner && (
          <div
            style={{
              display: "flex",
              alignItems: "center",
              justifyContent: "space-between",
              flexWrap: "wrap",
              gap: 10,
              padding: "10px 14px",
              borderBottom: "1px solid var(--border)",
              background: "color-mix(in srgb, var(--success) 10%, var(--surface-2))",
            }}
          >
            <div className="hh-row-wrap hh-gap-2" style={{ minWidth: 0 }}>
              <CheckCircle2 size={16} style={{ color: "var(--success)" }} />
              <strong className="hh-small">已从资产与 Skill 库成功载入「{importedBanner.skillName}」</strong>
              <Badge tone="accent">{importedBanner.skillId}</Badge>
              {importedBanner.nodesCount > 0 && (
                <Badge tone="success">
                  {importedBanner.nodesCount} 节点 / {importedBanner.edgesCount} 连线 → {importedBanner.roomId}
                </Badge>
              )}
              {importedBanner.syncedPath && (
                <span className="hh-xs hh-subtle hh-mono hh-ellipsis" title={importedBanner.syncedPath}>
                  已同步至影策：{importedBanner.syncedPath}
                </span>
              )}
            </div>
            <div className="hh-row hh-gap-2">
              {mode === "collab" && (
                <Button size="sm" variant="soft" icon={<Maximize2 size={13} />} onClick={() => ctrl.fitView()}>
                  聚焦全部节点
                </Button>
              )}
              <Button
                size="sm"
                variant="secondary"
                onClick={() => handleModeChange(mode === "native" ? "collab" : "native")}
              >
                {mode === "native" ? "查看协作画布节点" : "前往影策无限画布"}
              </Button>
              <Button size="sm" variant="ghost" icon={<X size={13} />} onClick={() => setImportedBanner(null)}>
                关闭
              </Button>
            </div>
          </div>
        )}

        {/* 模式 1（默认直出）：影策无限画布 */}
        {mode === "native" && (
          <YingceNativePanel
            suppressed={ctrl.modal !== null || billingOpen || assetDrawerOpen}
            onSwitchMode={(m) => handleModeChange(m)}
          />
        )}

        {/* 模式 2（次级入口）：云端多人协作画布 */}
        {mode === "collab" && (
          <>
            <CanvasToolbar
              roomsList={ctrl.roomsList}
              activeRoomId={ctrl.activeRoomId}
              onSwitchRoom={ctrl.switchRoom}
              onCreateRoom={() => ctrl.setModal({ type: "create-room" })}
              onJoinRoom={() => ctrl.setModal({ type: "join-room" })}
              onOpenInvite={() => ctrl.setModal({ type: "invite" })}
              onOpenSnapshots={() => ctrl.setModal({ type: "snapshots" })}
              onOpenYingce={() => ctrl.setModal({ type: "yingce", tab: "channels" })}
              pluginCount={pluginCount}
              tool={ctrl.tool}
              onSetTool={ctrl.setTool}
              canEdit={ctrl.canEdit}
              undoCount={ctrl.undoCount}
              redoCount={ctrl.redoCount}
              onUndo={() => ctrl.applyUndoRedo(true)}
              onRedo={() => ctrl.applyUndoRedo(false)}
              onExportJson={ctrl.exportCanvasJson}
              onImportJson={ctrl.importCanvasJson}
              mediaInfoVisible={ctrl.room ? Boolean(ctrl.room.mediaInfoVisible) : true}
              onToggleMediaInfo={ctrl.toggleMediaInfo}
              inspectorOpen={inspectorOpen}
              onToggleInspector={() => setInspectorOpen((v) => !v)}
            />

            {!ctrl.metaLoaded ? (
              <div style={{ padding: 24 }}>
                <LoadingBlock rows={5} label="正在加载无限协作画布与影策协议…" />
              </div>
            ) : ctrl.loadError && !ctrl.room ? (
              <div style={{ padding: 24 }}>
                <ErrorState error={ctrl.loadError} onRetry={() => ctrl.loadMetadataAndRooms()} />
              </div>
            ) : (
              <div className={s.workspace}>
                <CanvasStage
                  room={ctrl.room}
                  self={ctrl.self}
                  peers={ctrl.peers}
                  canEdit={ctrl.canEdit}
                  canComment={ctrl.canComment}
                  view={ctrl.view}
                  setView={ctrl.setView}
                  stageSize={ctrl.stageSize}
                  onStageSizeChange={ctrl.setStageSize}
                  tool={ctrl.tool}
                  spacePressed={ctrl.spacePressed}
                  selectedNodeId={ctrl.selectedNodeId}
                  selectedNodeIds={ctrl.selectedNodeIds}
                  onSelectNodes={handleSelectNodes}
                  onAddNode={ctrl.addNodeOfKind}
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
                    self={ctrl.self}
                    peers={ctrl.peers}
                    quota={ctrl.quota}
                    yingceMeta={ctrl.yingceMeta}
                    wsStatus={ctrl.wsStatus}
                    reconnectDelaySec={ctrl.reconnectDelaySec}
                    canEdit={ctrl.canEdit}
                    activeNode={activeNode}
                    selectedCount={ctrl.selectedNodeIds.size}
                    pendingModelFill={ctrl.pendingModelFill}
                    onFollowPeer={ctrl.followPeer}
                    onSaveNode={(nodeId, fields) => ctrl.patchNode(nodeId, fields)}
                    onGenerateNode={ctrl.generateNode}
                    onToggleLock={ctrl.toggleNodeLock}
                    onDeleteNode={ctrl.deleteNode}
                    onPreviewMedia={(data) => ctrl.setModal({ type: "media", data })}
                  />
                )}
              </div>
            )}
          </>
        )}

        {/* 模式 3（次级入口）：AI 读接口文档一键部署 & 渠道测活 */}
        {mode === "deploy" && (
          <YingceDocDeployPanel
            yingceMeta={ctrl.yingceMeta}
            onReloadMeta={() => ctrl.loadMetadataAndRooms()}
            onMergeDiscoveredModels={ctrl.mergeDiscoveredModels}
          />
        )}

        <CanvasAssetDrawer
          open={assetDrawerOpen}
          canvasMode={mode}
          activeRoomId={ctrl.activeRoomId}
          onClose={() => setAssetDrawerOpen(false)}
          onImported={(info) => {
            void ctrl.loadMetadataAndRooms(ctrl.activeRoomId);
            setImportedBanner({
              skillId: "asset-drawer",
              skillName: info.name,
              roomId: ctrl.activeRoomId,
              nodesCount: info.nodesCount,
              edgesCount: info.edgesCount,
              syncedPath: info.syncedPath || "",
              nonce: String(Date.now()),
            });
            if (mode === "collab") {
              window.setTimeout(() => ctrl.fitView(), 220);
            }
          }}
        />

        <CanvasModals
          modal={ctrl.modal}
          onClose={() => ctrl.setModal(null)}
          onOpenYingce={() => ctrl.setModal({ type: "yingce", tab: "channels" })}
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
    </Page>
  );
}
