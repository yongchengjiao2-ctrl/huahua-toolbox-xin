import { useCallback, useEffect, useMemo, useState } from "react";
import {
  Activity,
  ArrowLeft,
  Clock,
  FolderKanban,
  History,
  KeyRound,
  Layers,
  Palette,
  PanelRight,
  Plus,
  Redo2,
  Undo2,
  UserPlus,
  X,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import { clsx, fmtDateTime } from "@/core/format";
import type { MediaAsset } from "@/modules/skills/mediaTypes";
import { Badge, Button, IconButton, SearchInput, Select, toast } from "@/ui";
import { CanvasAdaptiveComposer } from "../CanvasAdaptiveComposer";
import { CanvasInspector } from "../CanvasInspector";
import { CanvasStage } from "../CanvasStage";
import { useCanvasSettings } from "../pricingEngine";
import { kindMeta, type CanvasSettingsTab, type NodeKind } from "../types";
import type { CanvasController } from "../useCanvasController";
import s from "../canvas.module.css";
import { studioApi } from "./studioApi";
import type { LinkedCanvasContextPayload, ProjectAsset, UnifiedHistoryItem } from "./studioTypes";
import w from "./workbench.module.css";

type LeftDrawerTab = "project" | "nodes" | "assets" | "tasks" | "history" | null;

interface CanvasEditorWorkbenchProps {
  ctrl: CanvasController;
  discountBps: number;
  accountScope: "personal" | "team";
  focusNodeId?: string;
  focusNonce?: number;
  onOpenSettings: (tab?: CanvasSettingsTab) => void;
  onOpenProject: (projectId: string) => void;
  onBackToCanvasList: () => void;
}

export function CanvasEditorWorkbench({
  ctrl,
  discountBps,
  accountScope,
  focusNodeId,
  focusNonce,
  onOpenSettings,
  onOpenProject,
  onBackToCanvasList,
}: CanvasEditorWorkbenchProps) {
  const settings = useCanvasSettings();
  const [drawerTab, setDrawerTab] = useState<LeftDrawerTab>("nodes");
  const [inspectorOpen, setInspectorOpen] = useState(false);

  const [linkedCtx, setLinkedCtx] = useState<LinkedCanvasContextPayload | null>(null);
  const [globalAssets, setGlobalAssets] = useState<MediaAsset[]>([]);
  const [canvasHistory, setCanvasHistory] = useState<UnifiedHistoryItem[]>([]);
  const [nodeSearch, setNodeSearch] = useState("");
  const [assetSearch, setAssetSearch] = useState("");

  const loadDrawerContext = useCallback(async (roomId: string) => {
    if (!roomId) return;
    try {
      const [ctxRes, histRes, hubRes] = await Promise.all([
        studioApi.getCanvasContext(roomId).catch(() => null),
        studioApi.listUnifiedHistory({ canvasId: roomId }).catch(() => ({ items: [] as UnifiedHistoryItem[] })),
        api.get<{ items?: MediaAsset[] }>("/api/v1/assets").catch(() => ({ items: [] as MediaAsset[] })),
      ]);
      setLinkedCtx(ctxRes);
      if (ctxRes?.linked) {
        setDrawerTab((prev) => (prev === null ? "project" : prev === "nodes" ? "project" : prev));
      }
      setCanvasHistory((histRes.items || []).slice(0, 30));
      setGlobalAssets(Array.isArray(hubRes.items) ? hubRes.items : []);
    } catch {
      /* ignore */
    }
  }, []);

  useEffect(() => {
    void loadDrawerContext(ctrl.activeRoomId);
  }, [ctrl.activeRoomId, loadDrawerContext]);

  // 当从「分镜制作 -> 发送到关联画布」或「创作历史 -> 定位源节点」跳入时，自动平移镜头并选中目标节点
  useEffect(() => {
    if (!focusNodeId || !ctrl.room?.nodes) return;
    const hit = ctrl.room.nodes[focusNodeId];
    if (hit) {
      ctrl.setSelectedNodeId(hit.id);
      ctrl.setSelectedNodeIds(new Set([hit.id]));
      window.setTimeout(() => {
        ctrl.panToWorldPoint((hit.x || 0) + 150, (hit.y || 0) + 95);
      }, 120);
    }
  }, [ctrl.panToWorldPoint, ctrl.room?.nodes, ctrl.setSelectedNodeId, ctrl.setSelectedNodeIds, focusNodeId, focusNonce]);

  const selectedNode = useMemo(() => {
    if (!ctrl.room || !ctrl.selectedNodeId) return null;
    return ctrl.room.nodes?.[ctrl.selectedNodeId] || null;
  }, [ctrl.room, ctrl.selectedNodeId]);

  const inspectorNode = useMemo(() => {
    if (selectedNode) return selectedNode;
    return Object.values(ctrl.room?.nodes || {})[0] || null;
  }, [ctrl.room?.nodes, selectedNode]);

  const allNodesList = useMemo(() => {
    const arr = Object.values(ctrl.room?.nodes || {});
    if (!nodeSearch.trim()) return arr;
    const q = nodeSearch.trim().toLowerCase();
    return arr.filter(
      (n) =>
        (n.title || "").toLowerCase().includes(q) ||
        (n.prompt || "").toLowerCase().includes(q) ||
        (n.kind || "").toLowerCase().includes(q)
    );
  }, [ctrl.room?.nodes, nodeSearch]);

  const activeCanvasTasks = useMemo(
    () => allNodesList.filter((n) => n.status === "generating" || n.status === "failed"),
    [allNodesList]
  );

  const roomOptions = useMemo(() => {
    const activeLiveCount =
      ctrl.room && ctrl.room.id === ctrl.activeRoomId ? Object.keys(ctrl.room.nodes || {}).length : null;
    const list = ctrl.roomsList.map((r) => {
      const cnt =
        r.id === ctrl.activeRoomId && activeLiveCount !== null
          ? activeLiveCount
          : typeof r.nodeCount === "number"
            ? r.nodeCount
            : Object.keys(r.nodes || {}).length;
      return {
        value: r.id,
        label: `${r.name || r.id} (${cnt}卡)`,
      };
    });
    if (ctrl.activeRoomId && !list.some((o) => o.value === ctrl.activeRoomId)) {
      list.unshift({
        value: ctrl.activeRoomId,
        label: `${ctrl.room?.name || ctrl.activeRoomId} (${activeLiveCount ?? 0}卡)`,
      });
    }
    return list;
  }, [ctrl.activeRoomId, ctrl.room, ctrl.roomsList]);

  const handleSelectNodes = useCallback(
    (primaryId: string, ids: Set<string>) => {
      ctrl.setSelectedNodeId(primaryId);
      ctrl.setSelectedNodeIds(ids);
    },
    [ctrl.setSelectedNodeId, ctrl.setSelectedNodeIds]
  );

  const handleInsertCustomCard = async (
    kind: NodeKind,
    title: string,
    prompt: string,
    mediaUrl?: string
  ) => {
    try {
      await api.post(`/api/v1/collab/rooms/import-nodes`, {
        roomId: ctrl.activeRoomId,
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
      await ctrl.loadMetadataAndRooms(ctrl.activeRoomId);
      toast.success(`已将「${title}」插入当前画布`);
    } catch (e) {
      toast.error("插入画布失败：" + errMsg(e));
    }
  };

  const handleInsertProjectAsset = (pa: ProjectAsset) => {
    const kind: NodeKind =
      pa.category === "character" ? "character" : pa.category === "scene" ? "scene" : "image";
    void handleInsertCustomCard(
      kind,
      `${pa.folder} · ${pa.name} (v${pa.currentVersion})`,
      pa.prompt,
      pa.coverUrl
    );
  };

  const toggleTab = (t: Exclude<LeftDrawerTab, null>) => {
    setDrawerTab((prev) => (prev === t ? null : t));
  };

  return (
    <div style={{ display: "flex", flexDirection: "column", flex: 1, minHeight: 0, overflow: "hidden" }}>
      {/* 画布专属工具子顶栏：返回列表/返回关联项目 + 切换画布 + 协作邀请 + 快照 + 撤销重做 + 检查器 */}
      <div className={w.projectSubHeader}>
        <div className="hh-row hh-gap-2" style={{ flexWrap: "wrap" }}>
          <Button size="sm" variant="ghost" icon={<ArrowLeft size={13} />} onClick={onBackToCanvasList}>
            画布列表
          </Button>

          {linkedCtx?.linked && linkedCtx.project && (
            <Button
              size="sm"
              variant="soft"
              onClick={() => onOpenProject(linkedCtx.project!.id)}
              title="返回该关联画布所属短剧制作项目"
            >
              所属项目：{linkedCtx.project.name}
            </Button>
          )}

          <Select
            size="sm"
            value={ctrl.activeRoomId}
            options={roomOptions}
            onChange={(e) => ctrl.switchRoom(e.target.value)}
            style={{ minWidth: 220 }}
          />

          <IconButton size="sm" label="新建画布" onClick={() => ctrl.setModal({ type: "create-room" })}>
            <Plus />
          </IconButton>
          <IconButton size="sm" label="邀请码加入协作" onClick={() => ctrl.setModal({ type: "join-room" })}>
            <KeyRound />
          </IconButton>
          <IconButton size="sm" label="多人协作权限与邀请码" onClick={() => ctrl.setModal({ type: "invite" })}>
            <UserPlus />
          </IconButton>
          <IconButton size="sm" label="画布历史快照回滚" onClick={() => ctrl.setModal({ type: "snapshots" })}>
            <History />
          </IconButton>

          <IconButton
            size="sm"
            label={`撤销 (${ctrl.undoCount})`}
            disabled={!ctrl.canEdit || ctrl.undoCount === 0}
            onClick={() => ctrl.applyUndoRedo(true)}
          >
            <Undo2 />
          </IconButton>
          <IconButton
            size="sm"
            label={`重做 (${ctrl.redoCount})`}
            disabled={!ctrl.canEdit || ctrl.redoCount === 0}
            onClick={() => ctrl.applyUndoRedo(false)}
          >
            <Redo2 />
          </IconButton>
        </div>

        <div className="hh-row hh-gap-2">
          <Badge tone={linkedCtx?.linked ? "accent" : "info"}>
            {linkedCtx?.linked ? "项目关联画布" : "自由画布"}
          </Badge>
          <Button
            size="sm"
            variant={inspectorOpen ? "primary" : "ghost"}
            icon={<PanelRight size={14} />}
            onClick={() => setInspectorOpen((v) => !v)}
          >
            检查器{ctrl.peers.length > 1 ? ` (${ctrl.peers.length})` : ""}
          </Button>
        </div>
      </div>

      {/* 画布主工作区：左侧影策四维工作区抽屉（+ 关联项目侧栏） + 中央无限画布舞台 + 右侧检查器 */}
      <div className={w.canvasEditorWrap}>
        {/* 最左侧 44px 窄工作区图标条 */}
        <aside className={w.canvasMiniRail} aria-label="画布工作区抽屉切换">
          {linkedCtx?.linked && (
            <button
              type="button"
              className={clsx(w.canvasMiniBtn, drawerTab === "project" && w.canvasMiniBtnActive)}
              onClick={() => toggleTab("project")}
              title="项目侧栏（画风、剧情章节与项目角色资产引用）"
            >
              <Palette size={16} />
            </button>
          )}
          <button
            type="button"
            className={clsx(w.canvasMiniBtn, drawerTab === "nodes" && w.canvasMiniBtnActive)}
            onClick={() => toggleTab("nodes")}
            title="画布工作区 · 节点大纲定位"
          >
            <Layers size={16} />
          </button>
          <button
            type="button"
            className={clsx(w.canvasMiniBtn, drawerTab === "assets" && w.canvasMiniBtnActive)}
            onClick={() => toggleTab("assets")}
            title="画布工作区 · 资产与声音库插入"
          >
            <FolderKanban size={16} />
          </button>
          <button
            type="button"
            className={clsx(w.canvasMiniBtn, drawerTab === "tasks" && w.canvasMiniBtnActive)}
            onClick={() => toggleTab("tasks")}
            title="画布工作区 · 生成任务队列"
          >
            <Activity size={16} />
          </button>
          <button
            type="button"
            className={clsx(w.canvasMiniBtn, drawerTab === "history" && w.canvasMiniBtnActive)}
            onClick={() => {
              toggleTab("history");
              void loadDrawerContext(ctrl.activeRoomId);
            }}
            title="画布工作区 · 本画布最近 30 条生成历史"
          >
            <Clock size={16} />
          </button>
        </aside>

        {/* 可收起的 312px 画布工作区 / 项目侧栏抽屉 */}
        {drawerTab !== null && (
          <aside className={w.canvasLeftDrawer}>
            <div className={w.drawerHeader}>
              <strong style={{ fontSize: 12.5 }}>
                {drawerTab === "project"
                  ? "关联项目侧栏"
                  : drawerTab === "nodes"
                    ? `画布节点 (${allNodesList.length})`
                    : drawerTab === "assets"
                      ? "项目与工具箱资产"
                      : drawerTab === "tasks"
                        ? `画布生成任务 (${activeCanvasTasks.length})`
                        : `历史 · 最近 ${canvasHistory.length} 条`}
              </strong>
              <Button size="sm" variant="ghost" icon={<X size={13} />} onClick={() => setDrawerTab(null)} />
            </div>

            {/* 1. 关联项目侧栏（仅项目关联画布显示，完全对齐影策 Project Sidebar） */}
            {drawerTab === "project" && linkedCtx?.linked && linkedCtx.project && (
              <div className={w.drawerBody}>
                <div className={w.drawerListCard} onClick={() => onOpenProject(linkedCtx.project!.id)}>
                  <div className="hh-row hh-between">
                    <strong>{linkedCtx.project.name}</strong>
                    <Badge tone="accent">{linkedCtx.project.aspectRatio}</Badge>
                  </div>
                  <div className="hh-xs hh-muted">点击返回短剧制作全流程台</div>
                </div>

                <div className={w.drawerListCard}>
                  <div className="hh-row hh-between">
                    <strong style={{ fontSize: 12 }}>项目画风锚点</strong>
                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={() =>
                        void handleInsertCustomCard(
                          "script",
                          `画风规范 · ${linkedCtx.project!.name}`,
                          linkedCtx.project!.styleProfile
                        )
                      }
                    >
                      + 入画布
                    </Button>
                  </div>
                  <div className="hh-xs hh-muted">{linkedCtx.project.styleProfile}</div>
                </div>

                <strong style={{ fontSize: 12, marginTop: 4 }}>
                  剧情章节 ({linkedCtx.chapters?.length || 0} · 点击送入画布剧本节点)
                </strong>
                {(linkedCtx.chapters || []).map((ch) => (
                  <div
                    key={ch.id}
                    className={w.drawerListCard}
                    onClick={() =>
                      void handleInsertCustomCard(
                        "script",
                        ch.title,
                        ch.screenplayText || ch.sourceText || ch.title
                      )
                    }
                  >
                    <div className="hh-row hh-between">
                      <span className="hh-ellipsis" style={{ fontSize: 12, fontWeight: 600 }}>
                        {ch.title}
                      </span>
                      <Plus size={13} style={{ color: "#fbbf24" }} />
                    </div>
                    <div className="hh-xs hh-muted hh-ellipsis">
                      {ch.summary || ch.screenplayText || ch.sourceText || "点击插入章节剧本卡"}
                    </div>
                  </div>
                ))}

                <strong style={{ fontSize: 12, marginTop: 4 }}>
                  引用项目角色与场景资产 ({linkedCtx.assets?.length || 0})
                </strong>
                {(linkedCtx.assets || []).map((pa) => (
                  <div key={pa.id} className={w.drawerListCard} onClick={() => handleInsertProjectAsset(pa)}>
                    <div className="hh-row hh-between">
                      <span style={{ fontSize: 12, fontWeight: 600 }}>
                        [{pa.folder}] {pa.name}
                      </span>
                      <Badge tone="info">v{pa.currentVersion} +入画布</Badge>
                    </div>
                    <div className="hh-xs hh-muted hh-ellipsis">{pa.role || pa.description || pa.prompt}</div>
                  </div>
                ))}
              </div>
            )}

            {/* 2. 画布工作区 · 节点列表 */}
            {drawerTab === "nodes" && (
              <div className={w.drawerBody}>
                <SearchInput
                  placeholder="搜索节点标题或提示词…"
                  value={nodeSearch}
                  onChange={setNodeSearch}
                />
                {allNodesList.map((nd) => {
                  const meta = kindMeta(nd.kind);
                  return (
                    <div
                      key={nd.id}
                      className={w.drawerListCard}
                      style={{
                        borderColor: nd.id === ctrl.selectedNodeId ? "#f59e0b" : undefined,
                      }}
                      onClick={() => {
                        ctrl.setSelectedNodeId(nd.id);
                        ctrl.setSelectedNodeIds(new Set([nd.id]));
                        ctrl.panToWorldPoint((nd.x || 0) + 150, (nd.y || 0) + 95);
                      }}
                    >
                      <div className="hh-row hh-between">
                        <strong className="hh-ellipsis" style={{ fontSize: 12 }}>
                          {nd.title}
                        </strong>
                        <Badge tone="neutral">{meta.label}</Badge>
                      </div>
                      <div className="hh-xs hh-muted hh-ellipsis">{nd.prompt}</div>
                    </div>
                  );
                })}
              </div>
            )}

            {/* 3. 画布工作区 · 资产库一键插入 */}
            {drawerTab === "assets" && (
              <div className={w.drawerBody}>
                <SearchInput
                  placeholder="搜索角色、场景或音色资产…"
                  value={assetSearch}
                  onChange={setAssetSearch}
                />
                {linkedCtx?.linked &&
                  (linkedCtx.assets || [])
                    .filter((a) => !assetSearch || a.name.toLowerCase().includes(assetSearch.toLowerCase()))
                    .map((pa) => (
                      <div key={pa.id} className={w.drawerListCard} onClick={() => handleInsertProjectAsset(pa)}>
                        <div className="hh-row hh-between">
                          <strong style={{ fontSize: 12 }}>{pa.name}</strong>
                          <Badge tone="accent">项目{pa.folder}</Badge>
                        </div>
                        <div className="hh-xs hh-muted hh-ellipsis">{pa.prompt}</div>
                      </div>
                    ))}
                {globalAssets
                  .filter((ga) => !assetSearch || ga.name.toLowerCase().includes(assetSearch.toLowerCase()))
                  .slice(0, 24)
                  .map((ga) => (
                    <div
                      key={ga.id}
                      className={w.drawerListCard}
                      onClick={() =>
                        void handleInsertCustomCard(
                          (ga.canvasNodeKind as NodeKind) || (ga.kind === "voice" ? "audio" : "image"),
                          ga.name,
                          ga.prompt || ga.description || ga.name,
                          ga.mediaUrl
                        )
                      }
                    >
                      <div className="hh-row hh-between">
                        <strong className="hh-ellipsis" style={{ fontSize: 12 }}>
                          {ga.name}
                        </strong>
                        <Badge tone={ga.kind === "voice" ? "warning" : "info"}>
                          {ga.kind === "voice" ? "音色" : ga.category}
                        </Badge>
                      </div>
                      <div className="hh-xs hh-muted hh-ellipsis">{ga.description || ga.prompt}</div>
                    </div>
                  ))}
              </div>
            )}

            {/* 4. 画布工作区 · 活动生成任务 */}
            {drawerTab === "tasks" && (
              <div className={w.drawerBody}>
                {activeCanvasTasks.length === 0 ? (
                  <div className="hh-xs hh-muted" style={{ padding: 12 }}>
                    当前画布没有正在运行或异常的任务；选中任意节点点击「立即生成」后可在此实时监控或取消。
                  </div>
                ) : (
                  activeCanvasTasks.map((nd) => (
                    <div key={nd.id} className={w.drawerListCard}>
                      <div className="hh-row hh-between">
                        <strong style={{ fontSize: 12 }}>{nd.title}</strong>
                        <Badge tone={nd.status === "failed" ? "danger" : "accent"}>
                          {nd.status === "generating" ? `生成中 ${nd.progress || 15}%` : "失败已退费"}
                        </Badge>
                      </div>
                      <div className="hh-xs hh-muted">{nd.selectedModel}</div>
                      {nd.status === "generating" && nd.activeTaskId && (
                        <Button size="sm" variant="ghost" onClick={() => void ctrl.cancelTask(nd.activeTaskId!)}>
                          取消任务并退回预冻积分
                        </Button>
                      )}
                    </div>
                  ))
                )}
              </div>
            )}

            {/* 5. 画布工作区 · 本画布最近 30 条生成历史 */}
            {drawerTab === "history" && (
              <div className={w.drawerBody}>
                {canvasHistory.length === 0 ? (
                  <div className="hh-xs hh-muted" style={{ padding: 12 }}>
                    本画布暂无已结算生成记录。
                  </div>
                ) : (
                  canvasHistory.map((h) => (
                    <div
                      key={h.id}
                      className={w.drawerListCard}
                      onClick={() => {
                        if (h.jump.nodeId && ctrl.room?.nodes?.[h.jump.nodeId]) {
                          const target = ctrl.room.nodes[h.jump.nodeId];
                          ctrl.setSelectedNodeId(target.id);
                          ctrl.setSelectedNodeIds(new Set([target.id]));
                          ctrl.panToWorldPoint((target.x || 0) + 150, (target.y || 0) + 95);
                        } else {
                          void handleInsertCustomCard(
                            h.modality === "video" ? "video" : h.modality === "audio" ? "audio" : "image",
                            h.title,
                            h.prompt,
                            h.mediaUrl
                          );
                        }
                      }}
                    >
                      <div className="hh-row hh-between">
                        <strong className="hh-ellipsis" style={{ fontSize: 12 }}>
                          {h.title}
                        </strong>
                        <Badge tone={h.status === "succeeded" ? "success" : "neutral"}>
                          {h.producedModel || h.selectedModel}
                        </Badge>
                      </div>
                      {h.mediaUrl && h.modality === "image" && (
                        <img
                          src={authMediaUrl(h.mediaUrl) || ""}
                          alt={h.title}
                          style={{ width: "100%", height: 84, objectFit: "cover", borderRadius: 5 }}
                        />
                      )}
                      <div className="hh-row hh-between hh-xs hh-muted">
                        <span>{h.billingLabel}</span>
                        <span>{fmtDateTime(h.createdAt)}</span>
                      </div>
                    </div>
                  ))
                )}
              </div>
            )}
          </aside>
        )}

        {/* 中央无限节点画布 + 底部自适应生成台 */}
        <div className={s.stageContainer} style={{ flex: 1, minWidth: 0 }}>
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
            onSetTool={ctrl.setTool}
            spacePressed={ctrl.spacePressed}
            selectedNodeId={ctrl.selectedNodeId}
            selectedNodeIds={ctrl.selectedNodeIds}
            onSelectNodes={handleSelectNodes}
            onAddNode={ctrl.addNodeOfKind}
            onSpawnDownstream={ctrl.spawnDownstreamNode}
            onBreakdownScript={ctrl.breakdownScriptNode}
            onDuplicateNodes={ctrl.duplicateSelectedNodes}
            onAutoLayout={ctrl.autoLayoutCanvas}
            onOpenSettings={onOpenSettings}
            pricingConfig={ctrl.pricingConfig}
            nodesMatrix={ctrl.nodesMatrix}
            discountBps={discountBps}
            accountScope={accountScope}
            splittingNodeId={ctrl.splittingNodeId}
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

          {settings.showComposer && selectedNode && (
            <CanvasAdaptiveComposer
              node={selectedNode}
              allNodes={ctrl.room?.nodes || {}}
              allEdges={ctrl.room?.edges || {}}
              canEdit={ctrl.canEdit}
              pricingConfig={ctrl.pricingConfig}
              nodesMatrix={ctrl.nodesMatrix}
              discountBps={discountBps}
              accountScope={accountScope}
              splittingNodeId={ctrl.splittingNodeId}
              onSaveNode={(nodeId, fields, silent) => ctrl.patchNode(nodeId, fields, silent)}
              onGenerateNode={ctrl.generateNode}
              onSpawnDownstream={ctrl.spawnDownstreamNode}
              onBreakdownScript={ctrl.breakdownScriptNode}
              onOpenPricingRules={() => onOpenSettings("pricing")}
            />
          )}
        </div>

        {/* 可选右侧深度检查器与在线协作者列表 */}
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
            activeNode={inspectorNode}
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
    </div>
  );
}
