import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { CheckCircle2, Maximize2, X } from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg } from "@/core/api";
import { hideEmbeddedOverlays, isInDesktopShell } from "@/core/desktop";
import { useRoute } from "@/core/router";
import { Badge, Button, ErrorState, LoadingBlock, Page, toast } from "@/ui";
import { CanvasInspector } from "./CanvasInspector";
import { CanvasModals } from "./CanvasModals";
import { CanvasStage } from "./CanvasStage";
import { CanvasToolbar, type EpisodeTemplateId } from "./CanvasToolbar";
import { EpisodeScriptStudio } from "./EpisodeScriptStudio";
import { ProjectEpisodeBar, type CanvasStudioMode } from "./ProjectEpisodeBar";
import { YingceNativePanel } from "./YingceNativePanel";
import { useCollabProjectStore } from "./projectStore";
import { useCanvasController } from "./useCanvasController";
import s from "./canvas.module.css";

interface ImportedSkillBanner {
  skillId: string;
  skillName: string;
  roomId: string;
  nodesCount: number;
  edgesCount: number;
  syncedPath: string;
  nonce: string;
}

export default function CollabCanvas(_props: ToolPageProps) {
  const inDesktopShell = isInDesktopShell();
  const routeSub = useRoute((st) => st.sub);
  const [mode, setMode] = useState<CanvasStudioMode>(() => {
    if (routeSub.mode === "script") return "script";
    if (routeSub.mode === "native" && inDesktopShell) return "native";
    return "collab";
  });

  const ctrl = useCanvasController();
  const { selectedProjectId, selectedEpisodeNo, selectProjectEpisode } = useCollabProjectStore();
  const shellRef = useRef<HTMLDivElement | null>(null);
  const [inspectorOpen, setInspectorOpen] = useState(true);
  const [templateBusy, setTemplateBusy] = useState(false);
  const initializedWidthRef = useRef(false);
  const handledImportNonceRef = useRef("");
  const [importedBanner, setImportedBanner] = useState<ImportedSkillBanner | null>(null);

  // 小窗口初次打开时默认折叠检查器，保证画布舞台视野完整
  useEffect(() => {
    if (initializedWidthRef.current) return;
    initializedWidthRef.current = true;
    const w = shellRef.current?.clientWidth || 0;
    if (w > 0 && w < 760) setInspectorOpen(false);
  }, []);

  const handleModeChange = useCallback((nextMode: CanvasStudioMode) => {
    if (nextMode !== "native") {
      hideEmbeddedOverlays("yingce");
    }
    setMode(nextMode);
  }, []);

  // 接收来自 SkillHub「一键导入当前集画布」或 URL 参数
  useEffect(() => {
    const skillId = String(routeSub.importedSkillId || "").trim();
    if (!skillId) return;
    const nonce = String(routeSub.importNonce || skillId);
    if (handledImportNonceRef.current === nonce) return;
    handledImportNonceRef.current = nonce;

    const targetMode: CanvasStudioMode =
      routeSub.mode === "native" && inDesktopShell
        ? "native"
        : routeSub.mode === "script"
          ? "script"
          : "collab";
    const targetRoomId = String(routeSub.roomId || "").trim();

    if (targetRoomId) {
      const m = /^ep_(.+)_(\d+)$/.exec(targetRoomId);
      if (m) selectProjectEpisode(m[1], Number(m[2]));
      ctrl.switchRoom(targetRoomId);
      void ctrl.loadMetadataAndRooms(targetRoomId);
    } else {
      void ctrl.loadMetadataAndRooms();
    }
    handleModeChange(targetMode);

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
    inDesktopShell,
    selectProjectEpisode,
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

  const handleApplyTemplate = useCallback(
    async (templateId: EpisodeTemplateId) => {
      if (!selectedProjectId) {
        toast.warning("请先选择或创建漫剧项目");
        return;
      }
      setTemplateBusy(true);
      try {
        const res = await api<{
          ok?: boolean;
          roomId?: string;
          imported?: {
            importedNodeIds?: string[];
            ImportedNodeIDs?: string[];
            state?: any;
            State?: any;
          };
        }>("/api/v1/collab/projects/episodes/template", {
          method: "POST",
          body: {
            projectId: selectedProjectId,
            episodeNo: selectedEpisodeNo || 1,
            templateId,
          },
        });
        const importedCount = Array.isArray(res?.imported?.importedNodeIds)
          ? res.imported.importedNodeIds.length
          : Array.isArray(res?.imported?.ImportedNodeIDs)
            ? res.imported.ImportedNodeIDs.length
            : 0;
        const nextState = res?.imported?.state || res?.imported?.State;
        if (nextState) {
          ctrl.applyRestoredRoom(nextState);
        } else if (res?.roomId) {
          await ctrl.loadMetadataAndRooms(res.roomId);
        }
        toast.success(`已插入工作流模板 (${importedCount} 个节点)`);
        window.setTimeout(() => ctrl.fitView(), 120);
      } catch (e) {
        toast.error(errMsg(e));
      } finally {
        setTemplateBusy(false);
      }
    },
    [selectedProjectId, selectedEpisodeNo, ctrl]
  );

  return (
    <Page width="flush">
      <div ref={shellRef} className={s.shell}>
        {/* 顶部项目×分集×账号协作控制栏 */}
        <ProjectEpisodeBar
          mode={mode}
          onChangeMode={handleModeChange}
          activeRoomId={ctrl.activeRoomId}
          onSwitchRoom={ctrl.switchRoom}
          peers={ctrl.peers}
          inShell={inDesktopShell}
        />

        {/* SkillHub 导入提示 */}
        {importedBanner && (
          <div
            style={{
              display: "flex",
              alignItems: "center",
              justifyContent: "space-between",
              flexWrap: "wrap",
              gap: 10,
              padding: "8px 14px",
              borderBottom: "1px solid var(--border)",
              background: "color-mix(in srgb, var(--success) 10%, var(--surface-2))",
            }}
          >
            <div className="hh-row-wrap hh-gap-2" style={{ minWidth: 0 }}>
              <CheckCircle2 size={15} style={{ color: "var(--success)" }} />
              <strong className="hh-small">已载入「{importedBanner.skillName}」</strong>
              {importedBanner.nodesCount > 0 && (
                <Badge tone="success">
                  {importedBanner.nodesCount} 节点 / {importedBanner.edgesCount} 连线
                </Badge>
              )}
            </div>
            <div className="hh-row hh-gap-2">
              {mode === "collab" && (
                <Button size="sm" variant="soft" icon={<Maximize2 size={13} />} onClick={() => ctrl.fitView()}>
                  聚焦节点
                </Button>
              )}
              <Button size="sm" variant="ghost" icon={<X size={13} />} onClick={() => setImportedBanner(null)}>
                关闭
              </Button>
            </div>
          </div>
        )}

        {/* 模式：原版影策个人版嵌入画布（仅桌面端可用） */}
        {mode === "native" && (
          <YingceNativePanel
            suppressed={ctrl.modal !== null}
            onSwitchMode={() => handleModeChange("collab")}
          />
        )}

        {/* 模式：小说剧本双栏改编与推送画布 */}
        {mode === "script" && (
          <EpisodeScriptStudio
            yingceMeta={ctrl.yingceMeta}
            onPushedToCanvas={(rid, roomState) => {
              if (roomState) {
                ctrl.applyRestoredRoom(roomState);
              }
              if (rid) {
                ctrl.switchRoom(rid);
                void ctrl.loadMetadataAndRooms(rid);
              }
              handleModeChange("collab");
            }}
          />
        )}

        {/* 模式：分集多人协作画布 */}
        {mode === "collab" && (
          <>
            <CanvasToolbar
              onApplyTemplate={handleApplyTemplate}
              templateBusy={templateBusy}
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
