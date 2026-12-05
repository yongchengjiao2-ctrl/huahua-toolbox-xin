import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Layers, Rocket, Sparkles, Users } from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { hideEmbeddedOverlays, isInDesktopShell } from "@/core/desktop";
import { Badge, ErrorState, LoadingBlock, Page, Segmented, type TabItem } from "@/ui";
import { CanvasInspector } from "./CanvasInspector";
import { CanvasModals } from "./CanvasModals";
import { CanvasStage } from "./CanvasStage";
import { CanvasToolbar } from "./CanvasToolbar";
import { YingceDocDeployPanel } from "./YingceDocDeployPanel";
import { YingceNativePanel } from "./YingceNativePanel";
import { useCanvasController } from "./useCanvasController";
import s from "./canvas.module.css";

type CanvasWorkspaceMode = "native" | "collab" | "deploy";

export default function CollabCanvas(_props: ToolPageProps) {
  const inDesktopShell = isInDesktopShell();
  const [mode, setMode] = useState<CanvasWorkspaceMode>(() => (inDesktopShell ? "native" : "collab"));

  const ctrl = useCanvasController();
  const shellRef = useRef<HTMLDivElement | null>(null);
  const [inspectorOpen, setInspectorOpen] = useState(true);
  const initializedWidthRef = useRef(false);

  // 小窗口（例如 560x380）初次打开时默认折叠检查器，保证画布舞台视野完整
  useEffect(() => {
    if (initializedWidthRef.current) return;
    initializedWidthRef.current = true;
    const w = shellRef.current?.clientWidth || 0;
    if (w > 0 && w < 760) setInspectorOpen(false);
  }, []);

  const handleModeChange = useCallback((nextMode: CanvasWorkspaceMode) => {
    if (nextMode !== "native") {
      hideEmbeddedOverlays();
    }
    setMode(nextMode);
  }, []);

  const pluginCount =
    ctrl.yingceMeta.stats?.totalPlugins || ctrl.yingceMeta.plugins.length || 0;

  const modeTabs = useMemo<TabItem<CanvasWorkspaceMode>[]>(
    () => [
      {
        value: "native",
        label: "影策个人版画布（原版嵌入）",
        icon: <Sparkles size={14} />,
      },
      {
        value: "collab",
        label: "云端多人协作画布",
        icon: <Users size={14} />,
      },
      {
        value: "deploy",
        label: "AI 读接口文档一键部署 & 渠道测活",
        icon: <Rocket size={14} />,
        count: pluginCount || undefined,
      },
    ],
    [pluginCount]
  );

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

  return (
    <Page width="flush">
      <div ref={shellRef} className={s.shell}>
        {/* 顶部 3 模切换条（暖焦柔和奶油风格） */}
        <div className={s.modeStrip}>
          <Segmented items={modeTabs} value={mode} onChange={handleModeChange} />
          <div className={s.modeStripMeta}>
            <Badge tone={inDesktopShell ? "success" : "info"} icon={<Layers size={12} />}>
              {inDesktopShell ? "桌面原生宿主" : "浏览器模式"}
            </Badge>
            <Badge tone="accent">{pluginCount} 套协议插件</Badge>
          </div>
        </div>

        {/* 模式 1：原版影策个人版嵌入画布 */}
        {mode === "native" && (
          <YingceNativePanel
            suppressed={ctrl.modal !== null}
            onSwitchMode={(m) => handleModeChange(m)}
          />
        )}

        {/* 模式 2：完整保留原有云端多人协作画布 */}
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

        {/* 模式 3：AI 读接口文档一键部署 & 渠道测活 */}
        {mode === "deploy" && (
          <YingceDocDeployPanel
            yingceMeta={ctrl.yingceMeta}
            onReloadMeta={() => ctrl.loadMetadataAndRooms()}
            onMergeDiscoveredModels={ctrl.mergeDiscoveredModels}
          />
        )}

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
