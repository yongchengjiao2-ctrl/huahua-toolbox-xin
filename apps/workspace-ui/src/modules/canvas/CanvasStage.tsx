import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  AlertTriangle,
  ArrowLeft,
  BoxSelect,
  CheckCircle2,
  Copy,
  Download,
  Film,
  Grid,
  Hand,
  History,
  LayoutGrid,
  Link2,
  Lock,
  Maximize2,
  Minus,
  MousePointer2,
  PanelRightClose,
  PanelRightOpen,
  Pin,
  Play,
  Plus,
  Redo2,
  RotateCcw,
  Scan,
  Scissors,
  Trash2,
  Undo2,
  Unlock,
  Upload,
  Users,
  X,
} from "lucide-react";
import { authMediaUrl } from "@/core/conn";
import { clsx, fmtBytes } from "@/core/format";
import { navigate } from "@/core/router";
import {
  Button,
  EmptyState,
  IconButton,
  Progress,
  Tooltip,
  toast,
  useContextMenu,
  useFilePicker,
  type MenuItemDef,
} from "@/ui";
import { CanvasMinimap } from "./CanvasMinimap";
import {
  DEFAULT_NODE_H,
  NODE_KIND_META,
  NODE_W,
  PORT_Y,
  PRIMARY_NODE_KINDS,
  ZOOM_MAX,
  ZOOM_MIN,
  kindMeta,
  type CanvasComment,
  type CanvasEdge,
  type CanvasNode,
  type CanvasStorageMode,
  type CanvasTool,
  type MediaPreviewState,
  type NodeKind,
  type Peer,
  type RoomState,
  type SelfInfo,
  type StageSize,
  type View,
  type WsConnStatus,
} from "./types";
import s from "./canvas.module.css";

interface MarqueeRect {
  left: number;
  top: number;
  width: number;
  height: number;
}

interface LinkingState {
  fromId: string;
  x: number;
  y: number;
}

interface CanvasStageProps {
  room: RoomState | null;
  storageMode: CanvasStorageMode;
  saveState: "saved" | "saving";
  wsStatus: WsConnStatus;
  self: SelfInfo | null;
  peers: Peer[];
  canEdit: boolean;
  canComment: boolean;
  gridSnap: boolean;
  onToggleGridSnap: () => void;
  inspectorOpen: boolean;
  onToggleInspector: () => void;
  pluginsOpen?: boolean;
  onTogglePlugins?: () => void;
  onBackToManager: () => void;
  onRenameCanvas: (nextName: string) => void;
  view: View;
  setView: React.Dispatch<React.SetStateAction<View>>;
  stageSize: StageSize;
  onStageSizeChange: (size: StageSize) => void;
  tool: CanvasTool;
  onSetTool: (tool: CanvasTool) => void;
  spacePressed: boolean;
  selectedNodeId: string;
  selectedNodeIds: Set<string>;
  onSelectNodes: (primaryId: string, ids: Set<string>) => void;
  onAddNode: (kind: NodeKind) => void;
  onRunNode: (nodeId: string) => void;
  onDuplicateNode: (nodeId?: string) => void;
  onAutoArrange: () => void;
  undoCount: number;
  redoCount: number;
  onUndo: () => void;
  onRedo: () => void;
  onExportJson: () => void;
  onImportJson: (file: File) => void;
  onOpenInvite: () => void;
  onOpenSnapshots: () => void;
  onPushUndo: () => void;
  onNodesLocalMove: (updates: Array<{ id: string; x: number; y: number }>) => void;
  onSendNodeMove: (nodeId: string, x: number, y: number) => void;
  onToggleNodeLock: (node: CanvasNode) => void;
  onDeleteNode: (nodeId: string) => void;
  onCancelTask: (taskId: string, nodeId?: string) => void;
  onAddEdge: (fromId: string, toId: string) => void;
  onDeleteEdge: (edgeId: string) => void;
  onRequestAddComment: (wx: number, wy: number) => void;
  onToggleCommentResolved: (commentId: string) => void;
  onSendAwareness: (wx: number, wy: number) => void;
  onZoomIn: () => void;
  onZoomOut: () => void;
  onZoomReset: () => void;
  onFitView: () => void;
  onPanToWorld: (wx: number, wy: number) => void;
  onPreviewMedia: (media: MediaPreviewState) => void;
}

function isVideoMediaUrl(rawUrl: string): boolean {
  return /\.(mp4|webm)(\?|$)/i.test(rawUrl);
}

export function CanvasStage({
  room,
  storageMode,
  saveState,
  wsStatus,
  self,
  peers,
  canEdit,
  canComment,
  gridSnap,
  onToggleGridSnap,
  inspectorOpen,
  onToggleInspector,
  pluginsOpen,
  onTogglePlugins,
  onBackToManager,
  onRenameCanvas,
  view,
  setView,
  stageSize,
  onStageSizeChange,
  tool,
  onSetTool,
  spacePressed,
  selectedNodeId,
  selectedNodeIds,
  onSelectNodes,
  onAddNode,
  onRunNode,
  onDuplicateNode,
  onAutoArrange,
  undoCount,
  redoCount,
  onUndo,
  onRedo,
  onExportJson,
  onImportJson,
  onOpenInvite,
  onOpenSnapshots,
  onPushUndo,
  onNodesLocalMove,
  onSendNodeMove,
  onToggleNodeLock,
  onDeleteNode,
  onCancelTask,
  onAddEdge,
  onDeleteEdge,
  onRequestAddComment,
  onToggleCommentResolved,
  onSendAwareness,
  onZoomIn,
  onZoomOut,
  onZoomReset,
  onFitView,
  onPanToWorld,
  onPreviewMedia,
}: CanvasStageProps) {
  const stageRef = useRef<HTMLDivElement | null>(null);
  const viewRef = useRef<View>(view);
  viewRef.current = view;
  const roomRef = useRef<RoomState | null>(room);
  roomRef.current = room;
  const selectedIdsRef = useRef<Set<string>>(selectedNodeIds);
  selectedIdsRef.current = selectedNodeIds;

  const [isPanning, setIsPanning] = useState(false);
  const [marquee, setMarquee] = useState<MarqueeRect | null>(null);
  const [linking, setLinking] = useState<LinkingState | null>(null);
  const [titleDraft, setTitleDraft] = useState(room?.name || "未命名花花画布");
  const ctxMenu = useContextMenu();

  const [pickImportFile, importInputNode] = useFilePicker(
    (files) => {
      if (files[0]) onImportJson(files[0]);
    },
    { accept: ".json,application/json" }
  );

  useEffect(() => {
    if (room?.name) setTitleDraft(room.name);
  }, [room?.id, room?.name]);

  // 跟踪画布容器尺寸
  useEffect(() => {
    const el = stageRef.current;
    if (!el) return;
    const sync = () => {
      const w = Math.round(el.clientWidth);
      const h = Math.round(el.clientHeight);
      if (w > 0 && h > 0) onStageSizeChange({ width: w, height: h });
    };
    sync();
    if (typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(sync);
    ro.observe(el);
    return () => ro.disconnect();
  }, [onStageSizeChange]);

  // 围绕鼠标光标平滑缩放（25% ~ 250%）
  useEffect(() => {
    const el = stageRef.current;
    if (!el) return;
    const onWheel = (e: WheelEvent) => {
      e.preventDefault();
      const rect = el.getBoundingClientRect();
      const mx = e.clientX - rect.left;
      const my = e.clientY - rect.top;
      setView((prev) => {
        const delta = e.deltaY < 0 ? 1.09 : 0.91;
        const nextZoom = Math.min(ZOOM_MAX, Math.max(ZOOM_MIN, +(prev.zoom * delta).toFixed(3)));
        return {
          x: Math.round(mx - ((mx - prev.x) / prev.zoom) * nextZoom),
          y: Math.round(my - ((my - prev.y) / prev.zoom) * nextZoom),
          zoom: nextZoom,
        };
      });
    };
    el.addEventListener("wheel", onWheel, { passive: false });
    return () => el.removeEventListener("wheel", onWheel);
  }, [setView]);

  const screenToWorld = useCallback((clientX: number, clientY: number) => {
    const el = stageRef.current;
    const v = viewRef.current;
    if (!el) return { x: 0, y: 0, sx: 0, sy: 0 };
    const rect = el.getBoundingClientRect();
    const sx = clientX - rect.left;
    const sy = clientY - rect.top;
    return {
      x: Math.round((sx - v.x) / v.zoom),
      y: Math.round((sy - v.y) / v.zoom),
      sx,
      sy,
    };
  }, []);

  const nodes = useMemo<CanvasNode[]>(() => Object.values(room?.nodes || {}), [room?.nodes]);
  const edges = useMemo<CanvasEdge[]>(() => Object.values(room?.edges || {}), [room?.edges]);
  const comments = useMemo<CanvasComment[]>(() => Object.values(room?.comments || {}), [room?.comments]);
  const remotePeers = useMemo(
    () => (storageMode === "collab" ? peers.filter((p) => !self || p.peerId !== self.peerId) : []),
    [peers, self, storageMode]
  );

  // 统计每个节点的上游连线数，方便在卡片底部展示上下文汇聚状态
  const incomingCounts = useMemo(() => {
    const map = new Map<string, number>();
    for (const e of edges) {
      map.set(e.toId, (map.get(e.toId) || 0) + 1);
    }
    return map;
  }, [edges]);

  const onStageMouseMove = useCallback(
    (e: React.MouseEvent<HTMLDivElement>) => {
      if (storageMode !== "collab") return;
      const pt = screenToWorld(e.clientX, e.clientY);
      onSendAwareness(pt.x, pt.y);
    },
    [screenToWorld, onSendAwareness, storageMode]
  );

  // 背景拖拽直接顺滑漫游；Shift+拖拽或切换“框选”工具可多选框选；批注工具点击打图钉
  const onStageMouseDown = useCallback(
    (e: React.MouseEvent<HTMLDivElement>) => {
      const target = e.target as HTMLElement | null;
      if (target?.closest("[data-canvas-ui]")) return;

      const forcePan = e.button === 1 || spacePressed || tool === "pan";
      if (!forcePan && target?.closest("[data-node-id]")) return;

      if (tool === "comment" && e.button === 0 && !spacePressed) {
        if (!canComment) return;
        const pt = screenToWorld(e.clientX, e.clientY);
        onRequestAddComment(pt.x, pt.y);
        return;
      }

      const wantsMarquee = e.button === 0 && !forcePan && (e.shiftKey || tool === "marquee");
      if (wantsMarquee) {
        const startPt = screenToWorld(e.clientX, e.clientY);
        setMarquee({ left: startPt.sx, top: startPt.sy, width: 0, height: 0 });
        let dragged = false;

        const onBoxMove = (me: MouseEvent) => {
          const cur = screenToWorld(me.clientX, me.clientY);
          const left = Math.min(startPt.sx, cur.sx);
          const top = Math.min(startPt.sy, cur.sy);
          const width = Math.abs(cur.sx - startPt.sx);
          const height = Math.abs(cur.sy - startPt.sy);
          if (width > 3 || height > 3) dragged = true;
          setMarquee({ left, top, width, height });

          const wx1 = Math.min(startPt.x, cur.x);
          const wy1 = Math.min(startPt.y, cur.y);
          const wx2 = Math.max(startPt.x, cur.x);
          const wy2 = Math.max(startPt.y, cur.y);
          const picked = new Set<string>();
          for (const n of Object.values(roomRef.current?.nodes || {})) {
            if (n.x + NODE_W >= wx1 && n.x <= wx2 && n.y + DEFAULT_NODE_H >= wy1 && n.y <= wy2) {
              picked.add(n.id);
            }
          }
          const primary = picked.size > 0 ? Array.from(picked)[0] : "";
          onSelectNodes(primary, picked);
        };

        const onBoxUp = () => {
          setMarquee(null);
          if (!dragged) onSelectNodes("", new Set());
          window.removeEventListener("mousemove", onBoxMove);
          window.removeEventListener("mouseup", onBoxUp);
        };

        window.addEventListener("mousemove", onBoxMove);
        window.addEventListener("mouseup", onBoxUp);
        return;
      }

      // 默认：左键拖拽空白背景 / 中键 / Space+拖拽 均顺滑平移画布，单击空白取消选中
      if (e.button === 0 || e.button === 1) {
        e.preventDefault();
        setIsPanning(true);
        const startClientX = e.clientX;
        const startClientY = e.clientY;
        const startX = viewRef.current.x;
        const startY = viewRef.current.y;
        let moved = false;

        const onMove = (me: MouseEvent) => {
          const dx = me.clientX - startClientX;
          const dy = me.clientY - startClientY;
          if (Math.abs(dx) > 3 || Math.abs(dy) > 3) moved = true;
          setView((prev) => ({ ...prev, x: startX + dx, y: startY + dy }));
        };
        const onUp = () => {
          setIsPanning(false);
          if (!moved && e.button === 0 && !forcePan) {
            onSelectNodes("", new Set());
          }
          window.removeEventListener("mousemove", onMove);
          window.removeEventListener("mouseup", onUp);
        };
        window.addEventListener("mousemove", onMove);
        window.addEventListener("mouseup", onUp);
      }
    },
    [spacePressed, tool, canComment, screenToWorld, onRequestAddComment, onSelectNodes, setView]
  );

  // 节点拖拽（支持多选同步拖拽 + 网格吸附）
  const startNodeDrag = useCallback(
    (e: React.MouseEvent<HTMLDivElement>, node: CanvasNode) => {
      if (e.button !== 0 || spacePressed || tool === "pan" || tool === "comment") return;
      const target = e.target as HTMLElement | null;
      if (
        target?.closest(
          "button, audio, video, input, select, textarea, [data-port-in], [data-port-out], [data-no-drag]"
        )
      ) {
        return;
      }
      e.stopPropagation();

      let nextIds = new Set(selectedIdsRef.current);
      let primaryId = node.id;
      if (e.shiftKey) {
        if (nextIds.has(node.id)) {
          nextIds.delete(node.id);
          primaryId = Array.from(nextIds)[0] || "";
        } else {
          nextIds.add(node.id);
        }
      } else if (!nextIds.has(node.id)) {
        nextIds = new Set([node.id]);
      }
      onSelectNodes(primaryId, nextIds);

      if (!canEdit || !nextIds.has(node.id)) return;

      const curRoom = roomRef.current;
      if (!curRoom) return;
      const movingIds = nextIds.size > 0 ? Array.from(nextIds) : [node.id];
      const origins = new Map<string, { x: number; y: number }>();
      for (const mid of movingIds) {
        const mn = curRoom.nodes[mid];
        if (mn) origins.set(mid, { x: mn.x, y: mn.y });
      }
      const startClientX = e.clientX;
      const startClientY = e.clientY;
      let movedAny = false;
      let lastMoveSent = 0;
      const latestPos = new Map<string, { x: number; y: number }>();

      const onMove = (me: MouseEvent) => {
        const zoom = viewRef.current.zoom;
        const dx = (me.clientX - startClientX) / zoom;
        const dy = (me.clientY - startClientY) / zoom;
        if (!movedAny && Math.abs(dx) < 2 && Math.abs(dy) < 2) return;
        if (!movedAny) {
          onPushUndo();
          movedAny = true;
        }
        const now = performance.now();
        const shouldSend = now - lastMoveSent >= 45;
        if (shouldSend) lastMoveSent = now;

        const updates: Array<{ id: string; x: number; y: number }> = [];
        for (const [mid, orig] of origins.entries()) {
          const nx = Math.max(-2400, Math.round(orig.x + dx));
          const ny = Math.max(-2400, Math.round(orig.y + dy));
          latestPos.set(mid, { x: nx, y: ny });
          updates.push({ id: mid, x: nx, y: ny });
          if (shouldSend) onSendNodeMove(mid, nx, ny);
        }
        onNodesLocalMove(updates);
      };

      const onUp = () => {
        window.removeEventListener("mousemove", onMove);
        window.removeEventListener("mouseup", onUp);
        if (movedAny) {
          for (const [mid, pos] of latestPos.entries()) {
            onSendNodeMove(mid, pos.x, pos.y);
          }
        }
      };

      window.addEventListener("mousemove", onMove);
      window.addEventListener("mouseup", onUp);
    },
    [spacePressed, tool, canEdit, onSelectNodes, onPushUndo, onNodesLocalMove, onSendNodeMove]
  );

  // 从输出端口拖出贝塞尔曲线连向下游输入端口
  const startPortLink = useCallback(
    (e: React.MouseEvent<HTMLDivElement>, node: CanvasNode) => {
      e.stopPropagation();
      e.preventDefault();
      if (!canEdit) {
        toast.warning("当前角色不可新增连线");
        return;
      }
      const fromId = node.id;
      setLinking({ fromId, x: node.x + NODE_W, y: node.y + PORT_Y });

      const onMove = (me: MouseEvent) => {
        const pt = screenToWorld(me.clientX, me.clientY);
        setLinking({ fromId, x: pt.x, y: pt.y });
      };

      const onUp = (ue: MouseEvent) => {
        window.removeEventListener("mousemove", onMove);
        window.removeEventListener("mouseup", onUp);
        const t = ue.target as HTMLElement | null;
        const targetIn = t?.closest<HTMLElement>("[data-port-in]");
        const targetNode = t?.closest<HTMLElement>("[data-node-id]");
        const toId = targetIn?.dataset.portIn || targetNode?.dataset.nodeId || "";
        if (toId && toId !== fromId) {
          onAddEdge(fromId, toId);
        }
        setLinking(null);
      };

      window.addEventListener("mousemove", onMove);
      window.addEventListener("mouseup", onUp);
    },
    [canEdit, screenToWorld, onAddEdge]
  );

  const openNodeContextMenu = useCallback(
    (e: React.MouseEvent, node: CanvasNode) => {
      onSelectNodes(node.id, new Set([node.id]));
      const items: MenuItemDef[] = [];
      if (canEdit) {
        items.push({
          key: "run",
          label: node.kind === "combat" ? "立即强化动作提示词" : node.kind === "assembly" ? "立即汇总上游镜头" : "立即运行生成",
          icon: <Play size={14} />,
          onSelect: () => onRunNode(node.id),
        });
        items.push({
          key: "dup",
          label: "复制此节点 (Ctrl+D)",
          icon: <Copy size={14} />,
          onSelect: () => onDuplicateNode(node.id),
        });
        items.push({
          key: "lock",
          label: node.lockedBy ? "解锁节点" : "锁定节点",
          icon: node.lockedBy ? <Unlock size={14} /> : <Lock size={14} />,
          onSelect: () => onToggleNodeLock(node),
        });
      }
      if (node.mediaUrl && node.kind !== "audio") {
        items.push({
          key: "preview",
          label: "大图 / 高清预览",
          icon: <Maximize2 size={14} />,
          onSelect: () =>
            onPreviewMedia({
              title: node.title,
              url: authMediaUrl(node.mediaUrl),
              kind: isVideoMediaUrl(node.mediaUrl || "") ? "video" : "image",
              prompt: node.prompt,
            }),
        });
      }
      if (node.kind === "assembly") {
        items.push({
          key: "edit",
          label: "打开花花剪辑合成成片",
          icon: <Scissors size={14} />,
          onSelect: () => navigate("codex-edit"),
        });
      }
      if (canEdit) {
        items.push({ key: "sep", separator: true });
        items.push({
          key: "del",
          label: "删除节点",
          icon: <Trash2 size={14} />,
          danger: true,
          onSelect: () => onDeleteNode(node.id),
        });
      }
      if (items.length > 0) ctxMenu.open(e, items);
    },
    [canEdit, ctxMenu, onSelectNodes, onRunNode, onDuplicateNode, onToggleNodeLock, onPreviewMedia, onDeleteNode]
  );

  const gridPx = Math.max(12, Math.round(24 * view.zoom));

  return (
    <div
      ref={stageRef}
      className={clsx(
        s.stage,
        tool === "marquee" && !spacePressed && s.stageSelectMarquee,
        (tool === "pan" || spacePressed) && !isPanning && s.stagePan,
        isPanning && s.stagePanning,
        tool === "comment" && !spacePressed && s.stageComment
      )}
      style={{
        backgroundSize: `${gridPx}px ${gridPx}px`,
        backgroundPosition: `${view.x}px ${view.y}px`,
      }}
      onMouseMove={onStageMouseMove}
      onMouseDown={onStageMouseDown}
    >
      {importInputNode}
      {ctxMenu.node}

      {/* 左上角悬浮毛玻璃面包屑胶囊：零臃肿顶栏 */}
      <div className={s.floatingTopLeft} data-canvas-ui="1">
        <button type="button" className={s.backPillBtn} onClick={onBackToManager}>
          <ArrowLeft size={14} />
          <span>返回画布列表</span>
        </button>

        <span className={s.pillDivider} />

        <input
          type="text"
          className={s.inlineTitleInput}
          value={titleDraft}
          disabled={!canEdit}
          aria-label="画布名称"
          onChange={(e) => setTitleDraft(e.target.value)}
          onBlur={() => onRenameCanvas(titleDraft)}
          onKeyDown={(e) => {
            if (e.key === "Enter") {
              (e.target as HTMLInputElement).blur();
            }
          }}
        />

        <span className={s.pillDivider} />

        {storageMode === "personal" ? (
          <span className={s.saveStatusPill}>
            <CheckCircle2 size={12} />
            <span>{saveState === "saving" ? "保存中…" : "已自动保存"}</span>
          </span>
        ) : (
          <span
            className={s.saveStatusPill}
            style={
              wsStatus === "open"
                ? undefined
                : { background: "rgba(217, 119, 6, 0.12)", color: "#B45309" }
            }
          >
            <Users size={12} />
            <span>
              {wsStatus === "open" ? `实时协作 · ${Math.max(1, peers.length)}人在线` : "协作重连中…"}
            </span>
          </span>
        )}
      </div>

      {/* 右上角悬浮精简工具胶囊 */}
      <div className={s.floatingTopRight} data-canvas-ui="1">
        <Tooltip content="拖拽节点或拖拽空白背景漫游">
          <button
            type="button"
            className={clsx(s.floatIconBtn, tool === "select" && s.floatIconBtnActive)}
            onClick={() => onSetTool("select")}
          >
            <MousePointer2 size={13} />
          </button>
        </Tooltip>
        <Tooltip content="框选多个节点（或按住 Shift 拖拽）">
          <button
            type="button"
            className={clsx(s.floatIconBtn, tool === "marquee" && s.floatIconBtnActive)}
            onClick={() => onSetTool("marquee")}
          >
            <BoxSelect size={13} />
          </button>
        </Tooltip>
        <Tooltip content="手型漫游工具（或按住空格拖拽）">
          <button
            type="button"
            className={clsx(s.floatIconBtn, tool === "pan" && s.floatIconBtnActive)}
            onClick={() => onSetTool("pan")}
          >
            <Hand size={13} />
          </button>
        </Tooltip>
        <Tooltip content="在画布上打审片批注图钉">
          <button
            type="button"
            className={clsx(s.floatIconBtn, tool === "comment" && s.floatIconBtnActive)}
            onClick={() => onSetTool("comment")}
          >
            <Pin size={13} />
          </button>
        </Tooltip>

        <span className={s.pillDivider} />

        <Tooltip content={gridSnap ? "网格对齐吸附：已开启 (16px)" : "网格对齐吸附：已关闭"}>
          <button
            type="button"
            className={clsx(s.floatIconBtn, gridSnap && s.floatIconBtnActive)}
            onClick={onToggleGridSnap}
          >
            <Grid size={13} />
          </button>
        </Tooltip>

        <Tooltip content="按连线层级自动整理排布全部节点">
          <button type="button" className={s.floatIconBtn} disabled={!canEdit || nodes.length === 0} onClick={onAutoArrange}>
            <LayoutGrid size={13} />
            <span>自动排布</span>
          </button>
        </Tooltip>

        <Tooltip content="撤销 (Ctrl+Z)">
          <button type="button" className={s.floatIconBtn} disabled={!canEdit || undoCount === 0} onClick={onUndo}>
            <Undo2 size={13} />
          </button>
        </Tooltip>
        <Tooltip content="重做 (Ctrl+Y)">
          <button type="button" className={s.floatIconBtn} disabled={!canEdit || redoCount === 0} onClick={onRedo}>
            <Redo2 size={13} />
          </button>
        </Tooltip>

        <Tooltip content="导出画布 .json 文件">
          <button type="button" className={s.floatIconBtn} onClick={onExportJson}>
            <Download size={13} />
          </button>
        </Tooltip>
        <Tooltip content="导入画布 .json 文件">
          <button type="button" className={s.floatIconBtn} disabled={!canEdit} onClick={pickImportFile}>
            <Upload size={13} />
          </button>
        </Tooltip>

        {storageMode === "collab" && (
          <>
            <span className={s.pillDivider} />
            <Tooltip content="团队房间邀请码与成员权限">
              <button type="button" className={s.floatIconBtn} onClick={onOpenInvite}>
                <Link2 size={13} />
              </button>
            </Tooltip>
            <Tooltip content="协作房间历史快照">
              <button type="button" className={s.floatIconBtn} onClick={onOpenSnapshots}>
                <History size={13} />
              </button>
            </Tooltip>
          </>
        )}

        <span className={s.pillDivider} />

        {onTogglePlugins && (
          <Tooltip content={pluginsOpen ? "收起右侧画布小插件侧边栏" : "打开画布小插件（文案切分 / 封面构图 / 打戏 / 配音 / 曲库 / 便签 / 外部工具）"}>
            <button
              type="button"
              className={clsx(s.floatIconBtn, pluginsOpen && s.floatIconBtnActive)}
              onClick={onTogglePlugins}
            >
              <span>🧩 画布小插件</span>
            </button>
          </Tooltip>
        )}

        <Tooltip content={inspectorOpen ? "收起右侧节点属性面板" : "展开右侧节点属性面板"}>
          <button
            type="button"
            className={clsx(s.floatIconBtn, inspectorOpen && s.floatIconBtnActive)}
            onClick={onToggleInspector}
          >
            {inspectorOpen ? <PanelRightClose size={14} /> : <PanelRightOpen size={14} />}
          </button>
        </Tooltip>
      </div>

      {/* 底部居中悬浮节点创建坞：全部花花工具围绕画布服务 */}
      <div className={s.floatingNodeDock} data-canvas-ui="1">
        {PRIMARY_NODE_KINDS.map((kind) => {
          const meta = NODE_KIND_META[kind];
          const Icon = meta.Icon;
          return (
            <button
              key={kind}
              type="button"
              className={s.dockNodeBtn}
              disabled={!canEdit}
              title={`在画布中新增「${meta.label}」`}
              onClick={() => onAddNode(kind)}
            >
              <span className={s.dockColorDot} style={{ background: meta.color }} />
              <Icon size={14} style={{ color: meta.color }} />
              <span>+{meta.shortLabel}</span>
            </button>
          );
        })}
      </div>

      {/* 空画布温暖引导 */}
      {room && nodes.length === 0 && (
        <div className={s.stageEmpty}>
          <div className={s.stageEmptyInner}>
            <EmptyState
              cat
              compact
              title="这块花花画布已准备就绪"
              description="从底部节点坞添加文本剧本、角色参考、打戏强化、AI 图像/视频、配音或成片汇总节点，拖出右侧圆点即可自由连线创作。"
              action={
                canEdit ? (
                  <div className="hh-row hh-gap-2" style={{ justifyContent: "center" }}>
                    <Button variant="primary" size="sm" icon={<Plus size={14} />} onClick={() => onAddNode("image")}>
                      新增图像生成节点
                    </Button>
                    <Button variant="soft" size="sm" icon={<Film size={14} />} onClick={() => onAddNode("video")}>
                      新增视频生成节点
                    </Button>
                  </div>
                ) : undefined
              }
            />
          </div>
        </div>
      )}

      {/* 无限缩放世界坐标系层 */}
      <div
        className={s.world}
        style={{ transform: `translate(${view.x}px, ${view.y}px) scale(${view.zoom})` }}
      >
        {/* 贝塞尔曲线连线层 */}
        <svg className={s.edgesSvg}>
          {edges.map((edge) => {
            const a = room?.nodes?.[edge.fromId];
            const b = room?.nodes?.[edge.toId];
            if (!a || !b) return null;
            const x1 = a.x + NODE_W;
            const y1 = a.y + PORT_Y;
            const x2 = b.x;
            const y2 = b.y + PORT_Y;
            const ctrl = Math.max(68, Math.abs(x2 - x1) * 0.46);
            const d = `M ${x1} ${y1} C ${x1 + ctrl} ${y1}, ${x2 - ctrl} ${y2}, ${x2} ${y2}`;
            return (
              <g key={edge.id} className={s.edgeGroup}>
                <path
                  className={s.edgeHit}
                  d={d}
                  onMouseDown={(ev) => ev.stopPropagation()}
                  onClick={(ev) => {
                    ev.stopPropagation();
                    if (canEdit) onDeleteEdge(edge.id);
                  }}
                >
                  <title>{canEdit ? "点击断开此连线" : "节点数据流连线"}</title>
                </path>
                <path className={s.edgeLine} d={d} />
              </g>
            );
          })}

          {linking &&
            room?.nodes?.[linking.fromId] &&
            (() => {
              const src = room.nodes[linking.fromId];
              const x1 = src.x + NODE_W;
              const y1 = src.y + PORT_Y;
              const x2 = linking.x;
              const y2 = linking.y;
              const ctrl = Math.max(68, Math.abs(x2 - x1) * 0.46);
              return (
                <path
                  className={s.edgeDraft}
                  d={`M ${x1} ${y1} C ${x1 + ctrl} ${y1}, ${x2 - ctrl} ${y2}, ${x2} ${y2}`}
                />
              );
            })()}
        </svg>

        {/* 节点卡片层 */}
        {nodes.map((n) => {
          const meta = kindMeta(n.kind);
          const KindIcon = meta.Icon;
          const selfPeerId = self?.peerId;
          const lockedByOther =
            storageMode === "collab" &&
            Boolean(n.lockedBy) &&
            (!selfPeerId || (Boolean(n.lockedByPeerId) && n.lockedByPeerId !== selfPeerId));
          const isSelected = selectedNodeIds.has(n.id) || n.id === selectedNodeId;
          const mediaUrl = authMediaUrl(n.mediaUrl);
          const rawUrl = n.mediaUrl || "";
          const progressVal = Math.max(15, Number(n.progress || 25));
          const inCount = incomingCounts.get(n.id) || 0;
          const dimPart =
            n.mediaMeta?.width && n.mediaMeta?.height ? `${n.mediaMeta.width}×${n.mediaMeta.height}` : "";
          const sizePart = n.mediaMeta?.sizeBytes ? fmtBytes(n.mediaMeta.sizeBytes) : "";

          return (
            <div
              key={n.id}
              data-node-id={n.id}
              className={clsx(
                s.node,
                isSelected && s.nodeSelected,
                lockedByOther && s.nodeLockedOther,
                n.status === "generating" && s.nodeGenerating
              )}
              style={{
                left: n.x,
                top: n.y,
                ["--node-color" as any]: meta.color,
                ["--node-soft" as any]: meta.softBg,
              }}
              onMouseDown={(e) => startNodeDrag(e, n)}
              onContextMenu={(e) => openNodeContextMenu(e, n)}
            >
              {/* 输入 / 输出端口 */}
              <div
                className={clsx(s.port, s.portIn)}
                data-port-in={n.id}
                title={`输入端口：${meta.portInLabel}`}
              />
              <div
                className={clsx(s.port, s.portOut)}
                data-port-out={n.id}
                title={`输出端口：${meta.portOutLabel}（按住拖向右侧下游节点）`}
                onMouseDown={(e) => startPortLink(e, n)}
              />

              {/* 节点头部：类型徽标 + 快捷执行/复制/删除 */}
              <div className={s.nodeHead}>
                <span className={s.nodeKindBadge}>
                  <KindIcon />
                  {meta.shortLabel}
                </span>

                <div className={s.nodeQuickBar} data-no-drag="1">
                  {canEdit && (
                    <button
                      type="button"
                      className={clsx(s.nodeMiniAction, s.nodeMiniActionRun)}
                      disabled={n.status === "generating"}
                      title={
                        n.kind === "combat"
                          ? "运行打戏动作运镜强化"
                          : n.kind === "assembly"
                            ? "汇总上游镜头序列"
                            : "运行此节点生成"
                      }
                      onClick={(ev) => {
                        ev.stopPropagation();
                        onRunNode(n.id);
                      }}
                    >
                      <Play size={11} />
                    </button>
                  )}
                  {canEdit && (
                    <button
                      type="button"
                      className={s.nodeMiniAction}
                      title="复制节点 (Ctrl+D)"
                      onClick={(ev) => {
                        ev.stopPropagation();
                        onDuplicateNode(n.id);
                      }}
                    >
                      <Copy size={11} />
                    </button>
                  )}
                  {n.kind === "assembly" && (
                    <button
                      type="button"
                      className={s.nodeMiniAction}
                      title="一键打开花花剪辑"
                      onClick={(ev) => {
                        ev.stopPropagation();
                        navigate("huahua-edit");
                      }}
                    >
                      <Scissors size={11} />
                    </button>
                  )}
                  {canEdit && (
                    <button
                      type="button"
                      className={s.nodeMiniAction}
                      title="删除节点"
                      onClick={(ev) => {
                        ev.stopPropagation();
                        onDeleteNode(n.id);
                      }}
                    >
                      <Trash2 size={11} />
                    </button>
                  )}
                </div>
              </div>

              <div className={s.nodeTitle}>{n.title}</div>

              {(n.kind === "image" || n.kind === "video" || n.kind === "storyboard") && n.storyboard && (
                <div className={s.nodeSbSpec}>
                  <span>{n.storyboard.aspectRatio || "9:16"}</span>
                  {n.storyboard.resolution && <span>· {n.storyboard.resolution}</span>}
                  {(n.kind === "video" || n.kind === "storyboard") && (
                    <>
                      <span>· {n.storyboard.cameraMotion || "推镜头"}</span>
                      <span>· {n.storyboard.durationSec || 5}s</span>
                    </>
                  )}
                </div>
              )}

              {n.kind === "combat" && n.combatSpec && (
                <div className={s.nodeSbSpec} style={{ color: "#DC2626" }}>
                  <span>{n.combatSpec.cameraMovement || "贴身跟拍"}</span>
                  <span>· {n.combatSpec.durationSec || 10}s</span>
                </div>
              )}

              {n.prompt ? (
                <div className={s.nodePrompt}>{n.prompt}</div>
              ) : !n.mediaUrl && !n.textContent ? (
                <div className={s.nodePromptEmpty}>点击在右侧面板输入提示词…</div>
              ) : null}

              {/* 生成中进度条 */}
              {n.status === "generating" && (
                <div className={s.nodeGenBar} data-no-drag="1">
                  <div className={s.nodeGenHead}>
                    <span>正在创作 ({progressVal}%)…</span>
                    {n.activeTaskId && canEdit && (
                      <Button
                        size="sm"
                        variant="ghost"
                        icon={<X size={12} />}
                        style={{ height: 20, padding: "0 6px", fontSize: 11 }}
                        onClick={(ev) => {
                          ev.stopPropagation();
                          onCancelTask(n.activeTaskId!, n.id);
                        }}
                      >
                        取消
                      </Button>
                    )}
                  </div>
                  <Progress value={progressVal} />
                </div>
              )}

              {/* 生成错误提示 */}
              {n.status === "failed" && n.lastError && (
                <div className={s.nodeError}>
                  <AlertTriangle />
                  <span>{n.lastError}</span>
                </div>
              )}

              {/* 媒体与强化文本内联展示 */}
              {n.kind === "audio" && mediaUrl ? (
                <div className={s.nodeAudioBox} data-no-drag="1" onMouseDown={(e) => e.stopPropagation()}>
                  <audio controls preload="metadata" src={mediaUrl} />
                </div>
              ) : mediaUrl && isVideoMediaUrl(rawUrl) ? (
                <div className={s.nodeMediaBox} data-no-drag="1" onMouseDown={(e) => e.stopPropagation()}>
                  <video controls muted loop preload="metadata" src={mediaUrl} />
                  <button
                    type="button"
                    className={s.nodeMediaExpand}
                    title="放大预览视频"
                    onClick={(ev) => {
                      ev.stopPropagation();
                      onPreviewMedia({ title: n.title, url: mediaUrl, kind: "video", prompt: n.prompt });
                    }}
                  >
                    <Maximize2 size={13} />
                  </button>
                </div>
              ) : mediaUrl && n.kind !== "script" && n.kind !== "combat" ? (
                <div className={s.nodeMediaBox}>
                  <img src={mediaUrl} alt={n.title} loading="lazy" draggable={false} />
                  <button
                    type="button"
                    className={s.nodeMediaExpand}
                    title="高清大图预览"
                    onClick={(ev) => {
                      ev.stopPropagation();
                      onPreviewMedia({ title: n.title, url: mediaUrl, kind: "image", prompt: n.prompt });
                    }}
                  >
                    <Maximize2 size={13} />
                  </button>
                </div>
              ) : null}

              {n.textContent && (
                <div className={s.nodeTextBox} data-no-drag="1" onMouseDown={(e) => e.stopPropagation()}>
                  {n.textContent}
                </div>
              )}

              {/* 底部状态栏 */}
              <div className={s.nodeFoot}>
                <span>
                  {inCount > 0 ? `已接入 ${inCount} 路输入` : dimPart || sizePart || meta.portOutLabel}
                </span>
                <code className={s.nodeModelCode} title={n.producedModel || n.selectedModel || ""}>
                  {n.producedModel || n.selectedModel || "-"}
                </code>
              </div>
            </div>
          );
        })}

        {/* 审片批注图钉 */}
        {comments.map((c) => (
          <div
            key={c.id}
            data-canvas-ui="1"
            className={clsx(s.commentPin, c.resolved && s.commentPinResolved)}
            style={{
              left: c.x,
              top: c.y,
              borderLeftColor: c.color || "#D97706",
            }}
            title={canComment ? "点击切换已解决状态" : "画布批注"}
            onMouseDown={(e) => e.stopPropagation()}
            onClick={(e) => {
              e.stopPropagation();
              if (canComment) onToggleCommentResolved(c.id);
            }}
          >
            <div className={s.commentHead}>
              <span className={clsx(s.commentAuthor, "hh-ellipsis")}>
                <Pin size={11} />
                {c.authorName}
              </span>
              {c.resolved && (
                <span className="hh-xs" style={{ color: "#059669" }}>
                  ✓ 已解决
                </span>
              )}
            </div>
            <div className={s.commentBody}>{c.content}</div>
          </div>
        ))}

        {/* 多人实时光标 */}
        {remotePeers.map((p) => {
          const color = p.color || "#D97706";
          return (
            <div
              key={p.peerId}
              className={s.peerCursor}
              style={{ transform: `translate(${p.cursorX}px, ${p.cursorY}px)` }}
            >
              <div className={s.peerPointer}>
                <MousePointer2
                  size={15}
                  style={{
                    color,
                    fill: color,
                    filter: "drop-shadow(0 1px 2px rgba(0,0,0,0.28))",
                  }}
                />
                <span className={s.peerLabel} style={{ background: color }}>
                  {p.displayName}
                </span>
              </div>
            </div>
          );
        })}
      </div>

      {/* 框选高亮矩形 */}
      {marquee && (
        <div
          className={s.marquee}
          style={{
            left: marquee.left,
            top: marquee.top,
            width: marquee.width,
            height: marquee.height,
          }}
        />
      )}

      {/* 左下角缩放比例控制 (25% ~ 250%) */}
      <div className={s.hudBottomLeft} data-canvas-ui="1">
        <IconButton size="sm" label="缩小视图" onClick={onZoomOut}>
          <Minus size={13} />
        </IconButton>
        <span className={s.zoomValue}>{Math.round(view.zoom * 100)}%</span>
        <IconButton size="sm" label="放大视图" onClick={onZoomIn}>
          <Plus size={13} />
        </IconButton>
        <IconButton size="sm" label="重置为 100%" onClick={onZoomReset}>
          <RotateCcw size={13} />
        </IconButton>
        <IconButton size="sm" label="适配全图节点" onClick={onFitView}>
          <Scan size={13} />
        </IconButton>
      </div>

      {/* 右下角缩略小地图 */}
      <CanvasMinimap
        nodes={nodes}
        comments={comments}
        peers={remotePeers}
        selectedNodeIds={selectedNodeIds}
        view={view}
        stageSize={stageSize}
        onNavigate={onPanToWorld}
      />
    </div>
  );
}
