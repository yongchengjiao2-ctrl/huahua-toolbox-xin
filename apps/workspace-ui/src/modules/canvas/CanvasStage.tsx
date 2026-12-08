import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  AlertTriangle,
  CheckCircle2,
  Coins,
  Copy,
  ExternalLink,
  Film,
  GitBranchPlus,
  Hand,
  LayoutGrid,
  Link2,
  Lock,
  Maximize2,
  MessageSquarePlus,
  Minus,
  MousePointer,
  MousePointer2,
  Pin,
  Plus,
  RotateCcw,
  Scan,
  Settings2,
  Trash2,
  Unlock,
  Volume2,
  WandSparkles,
  X,
} from "lucide-react";
import { authMediaUrl } from "@/core/conn";
import { clsx, fmtBytes } from "@/core/format";
import { openStandaloneCanvas } from "@/core/desktop";
import { Button, EmptyState, IconButton, Progress, Tooltip, toast, useContextMenu, type MenuItemDef } from "@/ui";
import { CanvasMinimap } from "./CanvasMinimap";
import {
  estimateLocalQuote,
  GEN_MODES_BY_KIND,
  inferCapFromKind,
  useCanvasSettings,
  type CanvasNodesMatrix,
  type NodeConnectionStatus,
  type PricingConfig,
} from "./pricingEngine";
import {
  DEFAULT_NODE_H,
  NODE_KINDS,
  NODE_KIND_META,
  NODE_W,
  PORT_Y,
  ZOOM_MAX,
  ZOOM_MIN,
  kindMeta,
  type CanvasComment,
  type CanvasEdge,
  type CanvasNode,
  type CanvasSettingsTab,
  type CanvasTool,
  type MediaPreviewState,
  type NodeKind,
  type Peer,
  type RoomState,
  type SelfInfo,
  type StageSize,
  type View,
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
  self: SelfInfo | null;
  peers: Peer[];
  canEdit: boolean;
  canComment: boolean;
  view: View;
  setView: React.Dispatch<React.SetStateAction<View>>;
  stageSize: StageSize;
  onStageSizeChange: (size: StageSize) => void;
  tool: CanvasTool;
  onSetTool?: (tool: CanvasTool) => void;
  spacePressed: boolean;
  selectedNodeId: string;
  selectedNodeIds: Set<string>;
  onSelectNodes: (primaryId: string, ids: Set<string>) => void;
  onAddNode: (kind: NodeKind, customOpts?: { x?: number; y?: number }) => void;
  onSpawnDownstream?: (sourceNodeId: string, targetKind?: NodeKind) => void;
  onBreakdownScript?: (nodeId: string) => Promise<void>;
  onDuplicateNodes?: () => void;
  onAutoLayout?: () => void;
  onOpenSettings?: (tab?: CanvasSettingsTab) => void;
  pricingConfig?: PricingConfig | null;
  nodesMatrix?: CanvasNodesMatrix | null;
  discountBps?: number;
  accountScope?: string;
  splittingNodeId?: string;
  onPushUndo: () => void;
  onNodesLocalMove: (updates: Array<{ id: string; x: number; y: number }>) => void;
  onSendNodeMove: (nodeId: string, x: number, y: number) => void;
  onToggleNodeLock: (node: CanvasNode) => void;
  onDeleteNode: (nodeId: string) => void;
  onCancelTask: (taskId: string) => void;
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

function buildEdgePath(x1: number, y1: number, x2: number, y2: number, style: "bezier" | "smoothstep"): string {
  if (style === "smoothstep") {
    const midX = Math.round((x1 + x2) / 2);
    const r = Math.min(16, Math.abs(x2 - x1) / 4, Math.abs(y2 - y1) / 2);
    if (r < 2 || Math.abs(y2 - y1) < 4) {
      return `M ${x1} ${y1} L ${midX} ${y1} L ${midX} ${y2} L ${x2} ${y2}`;
    }
    const dirY = y2 > y1 ? 1 : -1;
    const dirX = x2 >= x1 ? 1 : -1;
    return [
      `M ${x1} ${y1}`,
      `L ${midX - dirX * r} ${y1}`,
      `Q ${midX} ${y1} ${midX} ${y1 + dirY * r}`,
      `L ${midX} ${y2 - dirY * r}`,
      `Q ${midX} ${y2} ${midX + dirX * r} ${y2}`,
      `L ${x2} ${y2}`,
    ].join(" ");
  }
  const ctrl = Math.max(64, Math.abs(x2 - x1) * 0.45);
  return `M ${x1} ${y1} C ${x1 + ctrl} ${y1}, ${x2 - ctrl} ${y2}, ${x2} ${y2}`;
}

function resolveModeShortLabel(kind: string, genMode?: string): string {
  if (!genMode) return "";
  const list = GEN_MODES_BY_KIND[kind] || [];
  const hit = list.find((m) => m.value === genMode);
  return hit ? hit.label : "";
}

export function CanvasStage({
  room,
  self,
  peers,
  canEdit,
  canComment,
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
  onSpawnDownstream,
  onBreakdownScript,
  onDuplicateNodes,
  onAutoLayout,
  onOpenSettings,
  pricingConfig = null,
  nodesMatrix = null,
  discountBps = 0,
  accountScope = "personal",
  splittingNodeId = "",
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

  const settings = useCanvasSettings();

  const [isPanning, setIsPanning] = useState(false);
  const [marquee, setMarquee] = useState<MarqueeRect | null>(null);
  const [linking, setLinking] = useState<LinkingState | null>(null);
  const ctxMenu = useContextMenu();

  // ResizeObserver 跟踪窗口内舞台容器真实尺寸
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

  // 滚轮交互：支持「滚轮直接缩放」或「滚轮平移 + Ctrl/Cmd 缩放」
  useEffect(() => {
    const el = stageRef.current;
    if (!el) return;
    const onWheel = (e: WheelEvent) => {
      e.preventDefault();
      const wheelPref = useCanvasSettings.getState().wheelBehavior;
      const shouldZoom = wheelPref === "zoom" || e.ctrlKey || e.metaKey;
      if (!shouldZoom) {
        setView((prev) => ({
          ...prev,
          x: Math.round(prev.x - e.deltaX),
          y: Math.round(prev.y - e.deltaY),
        }));
        return;
      }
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
    () => peers.filter((p) => !self || p.peerId !== self.peerId),
    [peers, self]
  );

  // 计算后台连接 API 前后的可见节点类型与在线状态
  const nodeAvailMap = useMemo(() => {
    const map = new Map<string, NodeConnectionStatus>();
    for (const item of nodesMatrix?.nodes || []) {
      map.set(item.kind, item);
    }
    return map;
  }, [nodesMatrix?.nodes]);

  const visibleNodeKinds = useMemo(() => {
    if (!nodesMatrix?.nodes || nodesMatrix.nodes.length === 0) return NODE_KINDS;
    return NODE_KINDS.filter((kind) => {
      const item = nodeAvailMap.get(kind);
      return item ? item.visible !== false : true;
    });
  }, [nodeAvailMap, nodesMatrix?.nodes]);

  // 统计每个节点的入边参考数量
  const incomingCounts = useMemo(() => {
    const counts = new Map<string, number>();
    for (const e of edges) {
      if (room?.nodes?.[e.fromId]) {
        counts.set(e.toId, (counts.get(e.toId) || 0) + 1);
      }
    }
    return counts;
  }, [edges, room?.nodes]);

  // 舞台鼠标移动：广播协作者光标
  const onStageMouseMove = useCallback(
    (e: React.MouseEvent<HTMLDivElement>) => {
      const pt = screenToWorld(e.clientX, e.clientY);
      onSendAwareness(pt.x, pt.y);
    },
    [screenToWorld, onSendAwareness]
  );

  // 舞台鼠标按下：平移 / 批注 / 框选
  const onStageMouseDown = useCallback(
    (e: React.MouseEvent<HTMLDivElement>) => {
      const target = e.target as HTMLElement | null;
      if (target?.closest("[data-canvas-ui]")) return;

      const wantsPan = e.button === 1 || spacePressed || tool === "pan";
      if (!wantsPan && target?.closest("[data-node-id]")) return;

      if (wantsPan) {
        e.preventDefault();
        setIsPanning(true);
        const startX = e.clientX - viewRef.current.x;
        const startY = e.clientY - viewRef.current.y;
        const onMove = (me: MouseEvent) => {
          setView((prev) => ({ ...prev, x: me.clientX - startX, y: me.clientY - startY }));
        };
        const onUp = () => {
          setIsPanning(false);
          window.removeEventListener("mousemove", onMove);
          window.removeEventListener("mouseup", onUp);
        };
        window.addEventListener("mousemove", onMove);
        window.addEventListener("mouseup", onUp);
        return;
      }

      if (tool === "comment" && e.button === 0) {
        if (!canComment) return;
        const pt = screenToWorld(e.clientX, e.clientY);
        onRequestAddComment(pt.x, pt.y);
        return;
      }

      if (e.button === 0) {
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
          if (!dragged) {
            onSelectNodes("", new Set());
          }
          window.removeEventListener("mousemove", onBoxMove);
          window.removeEventListener("mouseup", onBoxUp);
        };

        window.addEventListener("mousemove", onBoxMove);
        window.addEventListener("mouseup", onBoxUp);
      }
    },
    [spacePressed, tool, canComment, screenToWorld, onRequestAddComment, onSelectNodes, setView]
  );

  // 空白舞台右键菜单：在光标处创建任意可见节点 / 自动排版 / 打开设置
  const onStageContextMenu = useCallback(
    (e: React.MouseEvent<HTMLDivElement>) => {
      const target = e.target as HTMLElement | null;
      if (target?.closest("[data-node-id], [data-canvas-ui]")) return;
      const pt = screenToWorld(e.clientX, e.clientY);
      const items: MenuItemDef[] = [];
      if (canEdit) {
        for (const kind of visibleNodeKinds) {
          const meta = NODE_KIND_META[kind];
          const avail = nodeAvailMap.get(kind);
          const Icon = meta.Icon;
          items.push({
            key: `add_${kind}`,
            label: `在此处新建${meta.label}${avail?.apiConnected ? " (🟢API)" : ""}`,
            icon: <Icon size={14} />,
            onSelect: () => onAddNode(kind, { x: Math.max(24, pt.x - 140), y: Math.max(24, pt.y - 40) }),
          });
        }
      }
      if (canComment) {
        if (items.length > 0) items.push({ key: "sep_comment", separator: true });
        items.push({
          key: "add_comment",
          label: "在此处插入审片批注图钉",
          icon: <Pin size={14} />,
          onSelect: () => onRequestAddComment(pt.x, pt.y),
        });
      }
      if (onAutoLayout || onOpenSettings) {
        if (items.length > 0) items.push({ key: "sep_ops", separator: true });
        if (onAutoLayout && canEdit && nodes.length > 1) {
          items.push({
            key: "auto_layout",
            label: "一键自动排版画布工作流",
            icon: <LayoutGrid size={14} />,
            onSelect: () => onAutoLayout(),
          });
        }
        items.push({
          key: "fit_view",
          label: "自适应居中全部节点",
          icon: <Scan size={14} />,
          onSelect: () => onFitView(),
        });
        if (onOpenSettings) {
          items.push({
            key: "open_settings",
            label: "画布设置与 API 计费规则…",
            icon: <Settings2 size={14} />,
            onSelect: () => onOpenSettings("canvas"),
          });
        }
      }
      if (items.length > 0) ctxMenu.open(e, items);
    },
    [
      canComment,
      canEdit,
      ctxMenu,
      nodeAvailMap,
      nodes.length,
      onAddNode,
      onAutoLayout,
      onFitView,
      onOpenSettings,
      onRequestAddComment,
      screenToWorld,
      visibleNodeKinds,
    ]
  );

  // 节点拖拽（支持多选批量移动 + 16px 磁吸网格）
  const startNodeDrag = useCallback(
    (e: React.MouseEvent<HTMLDivElement>, node: CanvasNode) => {
      if (e.button !== 0 || spacePressed || tool === "pan" || tool === "comment") return;
      const target = e.target as HTMLElement | null;
      if (target?.closest("button, audio, video, input, select, textarea, [data-port-in], [data-port-out], [data-no-drag]")) {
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
      } else {
        primaryId = node.id;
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
      const snapEnabled = useCanvasSettings.getState().snapToGrid;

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
          const rawX = orig.x + dx;
          const rawY = orig.y + dy;
          const nx = Math.max(10, snapEnabled ? Math.round(rawX / 16) * 16 : Math.round(rawX));
          const ny = Math.max(10, snapEnabled ? Math.round(rawY / 16) * 16 : Math.round(rawY));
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

  // 从右侧输出端口拖拽创建连线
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
      e.stopPropagation();
      onSelectNodes(node.id, new Set([node.id]));
      const items: MenuItemDef[] = [];
      if (canEdit && onSpawnDownstream) {
        items.push({
          key: "spawn",
          label: "衍生并连接下游节点",
          icon: <GitBranchPlus size={14} />,
          onSelect: () => onSpawnDownstream(node.id),
        });
      }
      if (canEdit && node.kind === "script" && onBreakdownScript) {
        items.push({
          key: "breakdown",
          label: "一键拆解生成角色/场景/分镜流",
          icon: <WandSparkles size={14} />,
          onSelect: () => void onBreakdownScript(node.id),
        });
      }
      if (canEdit && onDuplicateNodes) {
        items.push({
          key: "dup",
          label: "复制此节点 (Ctrl+D)",
          icon: <Copy size={14} />,
          onSelect: () => onDuplicateNodes(),
        });
      }
      if (canEdit) {
        items.push({
          key: "lock",
          label: node.lockedBy ? "解锁此节点" : "锁定此节点",
          icon: node.lockedBy ? <Unlock size={14} /> : <Lock size={14} />,
          onSelect: () => onToggleNodeLock(node),
        });
      }
      if (node.mediaUrl && node.kind !== "audio") {
        items.push({
          key: "preview",
          label: "大图预览产物",
          icon: <Maximize2 size={14} />,
          onSelect: () =>
            onPreviewMedia({
              title: node.title,
              url: authMediaUrl(node.mediaUrl) || "",
              kind: isVideoMediaUrl(node.mediaUrl || "") ? "video" : "image",
            }),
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
    [
      canEdit,
      ctxMenu,
      onBreakdownScript,
      onDeleteNode,
      onDuplicateNodes,
      onPreviewMedia,
      onSelectNodes,
      onSpawnDownstream,
      onToggleNodeLock,
    ]
  );

  const gridPx = Math.max(14, Math.round(24 * view.zoom));
  const curRole = self?.role || "editor";
  const roleHint = canEdit
    ? "滚轮缩放 · 空格拖拽漫游 · 拖出右侧圆点建立参考连线 · 右键空白处快速建卡"
    : curRole === "commenter"
      ? "批注者模式：可浏览与打批注图钉，节点编辑受服务端保护"
      : "只读观察者模式：支持浏览与视角跟随，写操作受服务端保护";

  return (
    <div
      ref={stageRef}
      className={clsx(
        s.stage,
        settings.surfacePattern === "cross" && s.stageCross,
        settings.surfacePattern === "clean" && s.stageClean,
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
      onContextMenu={onStageContextMenu}
    >
      {ctxMenu.node}

      {/* 左上角悬浮创作坞：交互工具 + 7 类漫剧影视节点（实时感知后台 API 连接前后状态）+ 排版操作 */}
      <div className={s.quickbar} data-canvas-ui="1">
        {onSetTool && (
          <>
            <button
              type="button"
              className={clsx(s.quickBtn, tool === "select" && s.quickBtnActive)}
              title="选择与框选工具"
              onClick={() => onSetTool("select")}
            >
              <MousePointer />
            </button>
            <button
              type="button"
              className={clsx(s.quickBtn, tool === "pan" && s.quickBtnActive)}
              title="抓手漫游平移 (按住空格亦可临时漫游)"
              onClick={() => onSetTool("pan")}
            >
              <Hand />
            </button>
            <button
              type="button"
              className={clsx(s.quickBtn, tool === "comment" && s.quickBtnActive)}
              disabled={!canComment}
              title="点击画布任意位置插入审片批注图钉"
              onClick={() => onSetTool("comment")}
            >
              <MessageSquarePlus />
            </button>
            <span className={s.toolbarSep} />
          </>
        )}

        {visibleNodeKinds.length > 0 ? (
          visibleNodeKinds.map((kind) => {
            const meta = NODE_KIND_META[kind];
            const Icon = meta.Icon;
            const avail = nodeAvailMap.get(kind);
            const apiOnline = Boolean(avail?.apiConnected);
            return (
              <button
                key={kind}
                type="button"
                className={s.quickBtn}
                disabled={!canEdit}
                title={
                  apiOnline
                    ? `新增${meta.label}节点 · 🟢 官方 API 已连接 (${(avail?.channelNames || []).join("/") || avail?.recommendedModel})`
                    : `新增${meta.label}节点 · ⚪ 后台待接 API（当前使用沙盒预演）`
                }
                onClick={() => onAddNode(kind)}
              >
                <span className={s.quickDot} style={{ background: meta.color }} />
                <Icon />
                <span>+{meta.label}</span>
                <span
                  className={clsx(s.nodeApiMicroDot, apiOnline ? s.nodeApiMicroDotOn : s.nodeApiMicroDotOff)}
                  aria-hidden="true"
                />
              </button>
            );
          })
        ) : (
          <button
            type="button"
            className={s.quickBtn}
            onClick={() => onOpenSettings?.("pricing")}
            title="当前展示策略设为「仅展示已连接真实 API 的节点」，点击接入 API 或切换展示全部节点"
          >
            <Settings2 />
            <span>后台暂未接入 API 节点 · 点击配置或开启沙盒节点</span>
          </button>
        )}

        <span className={s.toolbarSep} />

        {onAutoLayout && canEdit && nodes.length > 1 && (
          <button
            type="button"
            className={s.quickBtn}
            title="按上下游拓扑关系自动对齐整理全部画布节点"
            onClick={onAutoLayout}
          >
            <LayoutGrid />
            <span>自动排版</span>
          </button>
        )}

        {onDuplicateNodes && canEdit && selectedNodeIds.size > 0 && (
          <button
            type="button"
            className={s.quickBtn}
            title="复制选中的节点 (Ctrl+D)"
            onClick={onDuplicateNodes}
          >
            <Copy />
            <span>复制</span>
          </button>
        )}

        <button
          type="button"
          className={s.quickBtn}
          title="新开独立花花画布窗口体验多窗口实时多光标协同"
          onClick={() => openStandaloneCanvas({ roomId: room?.id })}
        >
          <ExternalLink />
          <span>新窗协同</span>
        </button>
      </div>

      {/* 空画布创作起点引导 */}
      {room && nodes.length === 0 && (
        <div className={s.stageEmpty}>
          <div className={s.stageEmptyInner}>
            <EmptyState
              cat
              compact
              title="开启你的 AI 漫剧与影视无限画布"
              description="从新建「剧本卡」一键拆解角色/场景/分镜流，或直接创建角色三视图、场景与首尾帧视频节点，拖出右侧圆点即可连线"
              action={
                canEdit ? (
                  <div className="hh-row-wrap hh-gap-2" style={{ justifyContent: "center" }}>
                    <Button variant="primary" size="sm" icon={<Plus />} onClick={() => onAddNode("script")}>
                      新建剧本卡 (支持一键拆场)
                    </Button>
                    <Button variant="secondary" size="sm" icon={<Film size={13} />} onClick={() => onAddNode("storyboard")}>
                      新建分镜视频卡
                    </Button>
                  </div>
                ) : undefined
              }
            />
          </div>
        </div>
      )}

      {/* 无限平移缩放的世界坐标系层 */}
      <div
        className={s.world}
        style={{ transform: `translate3d(${view.x}px, ${view.y}px, 0) scale(${view.zoom})` }}
      >
        {/* 连线 SVG 层 */}
        <svg className={s.edgesSvg}>
          {edges.map((edge) => {
            const a = room?.nodes?.[edge.fromId];
            const b = room?.nodes?.[edge.toId];
            if (!a || !b) return null;
            const x1 = a.x + NODE_W;
            const y1 = a.y + PORT_Y;
            const x2 = b.x;
            const y2 = b.y + PORT_Y;
            const d = buildEdgePath(x1, y1, x2, y2, settings.wireStyle);
            const isHighlighted =
              selectedNodeIds.has(a.id) || selectedNodeIds.has(b.id) || selectedNodeId === a.id || selectedNodeId === b.id;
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
                  <title>{canEdit ? "点击删除此参考连线" : "节点参考连线"}</title>
                </path>
                <path className={clsx(s.edgeLine, isHighlighted && s.edgeLineActive)} d={d} />
              </g>
            );
          })}

          {linking && room?.nodes?.[linking.fromId] && (() => {
            const src = room.nodes[linking.fromId];
            const x1 = src.x + NODE_W;
            const y1 = src.y + PORT_Y;
            const x2 = linking.x;
            const y2 = linking.y;
            return (
              <path
                className={s.edgeDraft}
                d={buildEdgePath(x1, y1, x2, y2, settings.wireStyle)}
              />
            );
          })()}
        </svg>

        {/* 节点卡片层 */}
        {nodes.map((n) => {
          const meta = kindMeta(n.kind);
          const KindIcon = meta.Icon;
          const cap = inferCapFromKind(n.kind);
          const selfPeerId = self?.peerId;
          const lockedByOther =
            Boolean(n.lockedBy) && (!selfPeerId || (Boolean(n.lockedByPeerId) && n.lockedByPeerId !== selfPeerId));
          const lockedBySelf = Boolean(n.lockedBy) && !lockedByOther;
          const isSelected = selectedNodeIds.has(n.id) || n.id === selectedNodeId;
          const mediaUrl = authMediaUrl(n.mediaUrl);
          const rawUrl = n.mediaUrl || "";
          const showMediaInfo = Boolean(room?.mediaInfoVisible);
          const hasProducedContent =
            Boolean(n.producedModel) && (Boolean(n.mediaUrl) || Boolean(n.mediaMeta) || n.status === "ready");
          const isImageLike = n.kind === "image" || n.kind === "character" || n.kind === "scene";
          const dimPart =
            n.mediaMeta?.width && n.mediaMeta?.height ? `${n.mediaMeta.width}×${n.mediaMeta.height}` : "";
          const sizePart = n.mediaMeta?.sizeBytes ? fmtBytes(n.mediaMeta.sizeBytes) : "";
          const extraDimSize = isImageLike ? [dimPart, sizePart].filter(Boolean).join(" · ") : "";
          const progressVal = Math.max(12, Number(n.progress || 20));
          const refCount = incomingCounts.get(n.id) || 0;

          const nodeQuote = settings.showCostOnNode
            ? estimateLocalQuote(pricingConfig, nodesMatrix, {
                nodeKind: n.kind,
                selectedModel: n.selectedModel || "",
                genMode: n.genMode,
                resolution: n.resolution,
                quality: n.quality,
                imageCount: n.imageCount || 1,
                durationSec: n.durationSec || n.storyboard?.durationSec || 5,
                generateAudio: Boolean(n.generateAudio),
                promptChars: (n.prompt || "").length,
                refImageCount: refCount,
                discountBps,
                accountScope,
              })
            : null;
          const apiConnected = nodeQuote
            ? nodeQuote.apiConnected
            : Boolean(nodeAvailMap.get(n.kind)?.apiConnected);

          const modeShort = resolveModeShortLabel(n.kind, n.genMode);
          const ratioTag = n.aspectRatio || n.storyboard?.aspectRatio || "";
          const resTag = (n.resolution || "").toUpperCase();
          const durTag = cap === "video" ? `${n.durationSec || n.storyboard?.durationSec || 5}s` : "";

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
              }}
              onMouseDown={(e) => startNodeDrag(e, n)}
              onContextMenu={(e) => openNodeContextMenu(e, n)}
            >
              {/* 输入 / 输出端口 + 快捷下游衍生按钮 */}
              <div className={clsx(s.port, s.portIn)} data-port-in={n.id} title="拖入此处接入上游参考连线" />
              <div
                className={clsx(s.port, s.portOut)}
                data-port-out={n.id}
                title="从此拖出参考连线到下游节点"
                onMouseDown={(e) => startPortLink(e, n)}
              />
              {canEdit && onSpawnDownstream && (
                <button
                  type="button"
                  data-no-drag="1"
                  className={s.nodeSpawnPlus}
                  title="一键在右侧衍生并连接下游节点"
                  onClick={(ev) => {
                    ev.stopPropagation();
                    onSpawnDownstream(n.id);
                  }}
                >
                  <Plus size={11} />
                </button>
              )}

              {/* 头部类型徽标 + API在线态 + 锁/版本 */}
              <div className={s.nodeHead}>
                <div className="hh-row hh-gap-1" style={{ minWidth: 0 }}>
                  <span className={s.nodeKindBadge}>
                    <KindIcon />
                    {meta.label}
                  </span>
                  <span
                    className={clsx(s.nodeApiChip, apiConnected ? s.nodeApiChipOn : s.nodeApiChipOff)}
                    title={apiConnected ? "后台已连接官方真实 API 渠道" : "后台未连接此模态 API，走沙盒预演"}
                  >
                    {apiConnected ? "API" : "沙盒"}
                  </span>
                  {refCount > 0 && (
                    <span className={s.nodeRefChip} title={`已自动继承 ${refCount} 个上游连线参考节点`}>
                      <Link2 size={10} />
                      {refCount}
                    </span>
                  )}
                </div>

                <div className={s.nodeMetaRight}>
                  {n.lockedBy ? (
                    <button
                      type="button"
                      className={clsx(s.nodeLockBtn, lockedBySelf ? s.nodeLockBtnSelf : s.nodeLockBtnLocked)}
                      title={canEdit ? `已由 ${n.lockedBy} 锁定，点击尝试解锁` : `已由 ${n.lockedBy} 锁定`}
                      disabled={!canEdit}
                      onClick={(ev) => {
                        ev.stopPropagation();
                        onToggleNodeLock(n);
                      }}
                    >
                      <Lock />
                      <span>{n.lockedBy}</span>
                    </button>
                  ) : (
                    <>
                      <span>v{n.lamport ?? 0}</span>
                      {canEdit && (
                        <button
                          type="button"
                          className={s.nodeLockBtn}
                          title="锁定此节点（防多人协作覆盖）"
                          onClick={(ev) => {
                            ev.stopPropagation();
                            onToggleNodeLock(n);
                          }}
                        >
                          <Unlock />
                        </button>
                      )}
                    </>
                  )}
                </div>
              </div>

              <div className={s.nodeTitle}>{n.title}</div>

              {/* 影策式多模态参数胶囊行 */}
              {(modeShort || ratioTag || resTag || durTag || n.generateAudio || n.storyboard?.cameraMotion) && (
                <div className={s.nodeSpecPills}>
                  {modeShort && <span className={s.nodeSpecTag}>{modeShort}</span>}
                  {ratioTag && (cap === "image" || cap === "video") && <span className={s.nodeSpecTag}>{ratioTag}</span>}
                  {resTag && <span className={s.nodeSpecTag}>{resTag}</span>}
                  {durTag && <span className={s.nodeSpecTag}>{durTag}</span>}
                  {cap === "image" && (n.imageCount || 1) > 1 && <span className={s.nodeSpecTag}>×{n.imageCount}张</span>}
                  {cap === "video" && n.storyboard?.cameraMotion && (
                    <span className={s.nodeSpecTag}>{n.storyboard.cameraMotion}</span>
                  )}
                  {cap === "video" && n.generateAudio && (
                    <span className={clsx(s.nodeSpecTag, s.nodeSpecTagAccent)}>
                      <Volume2 size={10} />
                      音画
                    </span>
                  )}
                </div>
              )}

              {n.prompt && <div className={s.nodePrompt}>{n.prompt}</div>}

              {/* 剧本节点专属：一键拆解生成角色+场景+分镜工作流 */}
              {n.kind === "script" && canEdit && onBreakdownScript && (
                <div className={s.nodeQuickActionRow} data-no-drag="1">
                  <button
                    type="button"
                    className={s.nodeActionChip}
                    disabled={splittingNodeId === n.id}
                    onClick={(ev) => {
                      ev.stopPropagation();
                      void onBreakdownScript(n.id);
                    }}
                  >
                    <WandSparkles size={12} />
                    <span>{splittingNodeId === n.id ? "正在拆解分镜流…" : "一键拆解角色 / 场景 / 分镜流"}</span>
                  </button>
                </div>
              )}

              {/* 生成中进度条与取消退分 */}
              {n.status === "generating" && (
                <div className={s.nodeGenBar} data-no-drag="1">
                  <div className={s.nodeGenHead}>
                    <span>AI 渲染中 ({progressVal}%)…</span>
                    {n.activeTaskId && canEdit && (
                      <Button
                        size="sm"
                        variant="ghost"
                        icon={<X size={12} />}
                        style={{ height: 20, padding: "0 6px", fontSize: 11 }}
                        onClick={(ev) => {
                          ev.stopPropagation();
                          onCancelTask(n.activeTaskId!);
                        }}
                      >
                        取消退分
                      </Button>
                    )}
                  </div>
                  <Progress value={progressVal} />
                </div>
              )}

              {/* 生成失败提示 */}
              {n.status === "failed" && n.lastError && (
                <div className={s.nodeError}>
                  <AlertTriangle />
                  <span>{n.lastError}</span>
                </div>
              )}

              {/* 媒体 / 文本预览 */}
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
                    title="大图预览视频"
                    onClick={(ev) => {
                      ev.stopPropagation();
                      onPreviewMedia({ title: n.title, url: mediaUrl, kind: "video" });
                    }}
                  >
                    <Maximize2 />
                  </button>
                </div>
              ) : mediaUrl && n.kind !== "script" ? (
                <div className={s.nodeMediaBox}>
                  <img src={mediaUrl} alt={n.title} loading="lazy" draggable={false} />
                  <button
                    type="button"
                    className={s.nodeMediaExpand}
                    title="大图预览图片"
                    onClick={(ev) => {
                      ev.stopPropagation();
                      onPreviewMedia({ title: n.title, url: mediaUrl, kind: "image" });
                    }}
                  >
                    <Maximize2 />
                  </button>
                </div>
              ) : n.textContent ? (
                <div className={s.nodeTextBox}>{n.textContent}</div>
              ) : null}

              {/* 媒体信息开关展示区 */}
              {showMediaInfo && hasProducedContent && n.kind !== "script" && (
                <div className={s.nodeMediaInfoBar}>
                  <div>
                    产出模型：<code>{n.producedModel}</code>
                  </div>
                  {extraDimSize && (
                    <div>
                      尺寸与体积：<code>{extraDimSize}</code>
                    </div>
                  )}
                </div>
              )}

              {/* 底部选用模型 + 实时预计积分消耗铭牌 */}
              <div className={s.nodeFoot}>
                <code className={s.nodeModelCode} title={n.selectedModel || "-"}>
                  {n.selectedModel || "-"}
                </code>
                {nodeQuote && (
                  <span
                    className={clsx(s.nodeCostBadge, nodeQuote.waived && s.nodeCostBadgeFree)}
                    title={
                      nodeQuote.waived
                        ? `${nodeQuote.waivedReason || "当前免扣积分"}（正式单价 ${nodeQuote.discountedPoints} 积分）`
                        : `按当前参数预计消耗 ${nodeQuote.payablePoints} 积分`
                    }
                  >
                    <Coins size={10} />
                    {nodeQuote.waived ? "0分预演" : `${nodeQuote.payablePoints}分`}
                  </span>
                )}
              </div>
            </div>
          );
        })}

        {/* 批注图钉层 */}
        {comments.map((c) => (
          <div
            key={c.id}
            data-canvas-ui="1"
            className={clsx(s.commentPin, c.resolved && s.commentPinResolved)}
            style={{
              left: c.x,
              top: c.y,
              borderLeftColor: c.color || "var(--accent)",
            }}
            title={canComment ? "点击切换批注已解决状态" : "审片批注"}
            onMouseDown={(e) => e.stopPropagation()}
            onClick={(e) => {
              e.stopPropagation();
              if (canComment) onToggleCommentResolved(c.id);
            }}
          >
            <div className={s.commentHead}>
              <span className={clsx(s.commentAuthor, "hh-ellipsis")}>
                <Pin />
                {c.authorName}
              </span>
              <span
                className={c.resolved ? "hh-success" : "hh-warning"}
                style={{ display: "inline-flex", alignItems: "center", gap: 3, flexShrink: 0 }}
              >
                {c.resolved && <CheckCircle2 size={11} />}
                {c.resolved ? "已解决" : "待处理"}
              </span>
            </div>
            <div className={s.commentBody}>{c.content}</div>
          </div>
        ))}

        {/* 多人实时光标层 */}
        {remotePeers.map((p) => (
          <div
            key={p.peerId}
            className={s.peerCursor}
            style={{ transform: `translate(${p.cursorX}px, ${p.cursorY}px)` }}
          >
            <div className={s.peerPointer}>
              <MousePointer2
                size={15}
                style={{ color: p.color || "var(--accent)", fill: p.color || "var(--accent)" }}
              />
              <span className={s.peerLabel} style={{ background: p.color || "var(--accent)" }}>
                {p.displayName}
                {p.role ? ` (${p.role})` : ""}
              </span>
            </div>
          </div>
        ))}
      </div>

      {/* 框选矩形 */}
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

      {/* 左下角缩放 HUD */}
      <div className={s.hudBottom} data-canvas-ui="1">
        <IconButton size="sm" label="缩小" tooltipSide="top" onClick={onZoomOut}>
          <Minus />
        </IconButton>
        <span className={s.zoomValue}>{Math.round(view.zoom * 100)}%</span>
        <IconButton size="sm" label="放大" tooltipSide="top" onClick={onZoomIn}>
          <Plus />
        </IconButton>
        <Tooltip content="复位到 100% 视角" side="top">
          <Button
            size="sm"
            variant="ghost"
            icon={<RotateCcw size={13} />}
            style={{ height: 26, padding: "0 8px" }}
            onClick={onZoomReset}
          >
            复位
          </Button>
        </Tooltip>
        <IconButton size="sm" label="自适应居中全部节点" tooltipSide="top" onClick={onFitView}>
          <Scan />
        </IconButton>
        <span className={s.roleHint} title={roleHint}>
          {roleHint}
        </span>
      </div>

      {/* 右下角小地图缩略导航（可在画布设置中开关） */}
      {room && settings.showMinimap && (
        <CanvasMinimap
          nodes={nodes}
          comments={comments}
          peers={peers}
          selectedNodeIds={selectedNodeIds}
          view={view}
          stageSize={stageSize}
          onNavigate={onPanToWorld}
        />
      )}
    </div>
  );
}
