import { useCallback, useEffect, useRef, useState } from "react";
import { api, errMsg, saveBlob } from "@/core/api";
import { AUTH_EXPIRED_MESSAGE, buildWsUrl, useConn } from "@/core/conn";
import { useSession } from "@/core/session";
import { useUi } from "@/core/ui-store";
import { useIsActiveWindow } from "@/core/window";
import { hasOpenLayer, toast } from "@/ui";
import {
  CANVAS_SCHEMA,
  DEFAULT_NODE_H,
  DEFAULT_ROOM_ID,
  DEFAULT_STORYBOARD,
  DEFAULT_VIEW,
  NODE_W,
  ZOOM_MAX,
  ZOOM_MIN,
  extractDiagnostic,
  isEditableTarget,
  kindMeta,
  roleCanComment,
  roleCanEdit,
  type CanvasModalState,
  type CanvasNode,
  type CanvasTool,
  type CollabQuota,
  type NodeKind,
  type Peer,
  type RoomState,
  type RoomSummary,
  type SelfInfo,
  type StageSize,
  type StoryboardSpec,
  type View,
  type WsConnStatus,
  type YingceMeta,
} from "./types";

const EMPTY_META: YingceMeta = {
  plugins: [],
  providers: [],
  models: [],
  stats: null,
  channels: [],
  discoveredModels: [],
};

const RECONNECT_DELAYS = [1000, 2000, 5000];
const MAX_UNDO = 30;

export interface NodePatchFields {
  kind: string;
  title: string;
  prompt: string;
  selectedModel: string;
  selectedChannelId: string;
  genMode?: string;
  resolution?: string;
  quality?: string;
  aspectRatio?: string;
  imageCount?: number;
  durationSec?: number;
  generateAudio?: boolean;
  mediaUrl?: string;
  storyboard?: StoryboardSpec;
}

import {
  GEN_MODES_BY_KIND,
  inferCapFromKind,
  useCanvasSettings,
  type CanvasBootstrapResponse,
  type CanvasNodesMatrix,
  type PricingConfig,
} from "./pricingEngine";

function resolveInitialRoomFromUrl(): string {
  try {
    const p = new URLSearchParams(location.search);
    const rid = (p.get("roomId") || "").trim();
    if (rid) return rid;
  } catch {
    /* ignore */
  }
  return DEFAULT_ROOM_ID;
}

export function useCanvasController() {
  const isActiveWin = useIsActiveWindow();

  const [activeRoomId, setActiveRoomId] = useState<string>(resolveInitialRoomFromUrl);
  const [roomsList, setRoomsList] = useState<RoomSummary[]>([]);
  const [room, setRoom] = useState<RoomState | null>(null);
  const [self, setSelf] = useState<SelfInfo | null>(null);
  const [peers, setPeers] = useState<Peer[]>([]);
  const [quota, setQuota] = useState<CollabQuota | null>(null);
  const [yingceMeta, setYingceMeta] = useState<YingceMeta>(EMPTY_META);

  const [pricingConfig, setPricingConfig] = useState<PricingConfig | null>(null);
  const [nodesMatrix, setNodesMatrix] = useState<CanvasNodesMatrix | null>(null);
  const [isServerAdmin, setIsServerAdmin] = useState<boolean>(false);
  const [walletSummary, setWalletSummary] = useState<CanvasBootstrapResponse["wallet"] | null>(null);
  const [splittingNodeId, setSplittingNodeId] = useState<string>("");

  const [metaLoaded, setMetaLoaded] = useState(false);
  const [loadError, setLoadError] = useState<Error | null>(null);
  const [wsStatus, setWsStatus] = useState<WsConnStatus>("connecting");
  const [reconnectDelaySec, setReconnectDelaySec] = useState(0);

  const [selectedNodeId, setSelectedNodeId] = useState<string>("");
  const [selectedNodeIds, setSelectedNodeIds] = useState<Set<string>>(() => new Set());
  const [view, setView] = useState<View>(DEFAULT_VIEW);
  const [tool, setToolState] = useState<CanvasTool>("select");
  const [spacePressed, setSpacePressed] = useState(false);
  const [stageSize, setStageSize] = useState<StageSize>({ width: 800, height: 560 });
  const [modal, setModal] = useState<CanvasModalState>(null);
  const [pendingModelFill, setPendingModelFill] = useState<{ model: string; nonce: number } | null>(null);

  const [undoCount, setUndoCount] = useState(0);
  const [redoCount, setRedoCount] = useState(0);

  // Refs for stable access inside WebSocket & gesture callbacks
  const roomRef = useRef<RoomState | null>(null);
  roomRef.current = room;
  const selfRef = useRef<SelfInfo | null>(null);
  selfRef.current = self;
  const selectedNodeIdRef = useRef<string>("");
  selectedNodeIdRef.current = selectedNodeId;
  const selectedNodeIdsRef = useRef<Set<string>>(selectedNodeIds);
  selectedNodeIdsRef.current = selectedNodeIds;
  const viewRef = useRef<View>(view);
  viewRef.current = view;
  const stageSizeRef = useRef<StageSize>(stageSize);
  stageSizeRef.current = stageSize;
  const peersRef = useRef<Peer[]>(peers);
  peersRef.current = peers;
  const activeRoomIdRef = useRef<string>(activeRoomId);
  activeRoomIdRef.current = activeRoomId;
  const matrixRef = useRef<CanvasNodesMatrix | null>(nodesMatrix);
  matrixRef.current = nodesMatrix;

  const wsRef = useRef<WebSocket | null>(null);
  const pingTimerRef = useRef<number | null>(null);
  const reconnectTimerRef = useRef<number | null>(null);
  const reconnectAttemptRef = useRef<number>(0);
  const undoStackRef = useRef<string[]>([]);
  const redoStackRef = useRef<string[]>([]);
  const lastCursorSentRef = useRef<number>(0);

  const canEdit = roleCanEdit(self?.role);
  const canComment = roleCanComment(self?.role);

  const syncUndoCounts = useCallback(() => {
    setUndoCount(undoStackRef.current.length);
    setRedoCount(redoStackRef.current.length);
  }, []);

  const clearUndoHistory = useCallback(() => {
    undoStackRef.current = [];
    redoStackRef.current = [];
    syncUndoCounts();
  }, [syncUndoCounts]);

  const sendWs = useCallback((payload: Record<string, any>): boolean => {
    const sock = wsRef.current;
    if (sock && sock.readyState === WebSocket.OPEN) {
      sock.send(JSON.stringify(payload));
      return true;
    }
    return false;
  }, []);

  const showDiagnosticError = useCallback((err: any, actionTitle = "花花画布算力网关排障提示") => {
    const diag = extractDiagnostic(err);
    const hint = diag?.actionableHint ? String(diag.actionableHint).trim() : "";
    const rawMsg = errMsg(err);
    if (hint && diag) {
      setModal({
        type: "diagnostic",
        data: { title: actionTitle, message: rawMsg, diagnostic: diag },
      });
      toast.warning(hint);
      return;
    }
    toast.error(`${actionTitle}：${rawMsg}`);
  }, []);

  const refreshCanvasBootstrap = useCallback(async () => {
    try {
      const boot = await api.get<CanvasBootstrapResponse>("/api/v1/yingce/canvas-bootstrap", {
        skipAuthPrompt: true,
        skipLicensePrompt: true,
      });
      if (boot) {
        if (boot.pricing) setPricingConfig(boot.pricing);
        if (boot.matrix) setNodesMatrix(boot.matrix);
        setIsServerAdmin(Boolean(boot.isAdmin));
        if (boot.wallet) setWalletSummary(boot.wallet);
        setYingceMeta((prev) => ({
          plugins: boot.plugins || prev.plugins,
          providers: boot.providers || prev.providers,
          models: boot.matrix?.models || prev.models,
          stats: boot.stats || prev.stats,
          channels: boot.channels || prev.channels,
          discoveredModels: prev.discoveredModels,
        }));
      }
      return boot;
    } catch {
      return null;
    }
  }, []);

  const loadMetadataAndRooms = useCallback(async (preferredRoomId?: string) => {
    setLoadError(null);
    try {
      const [boot, roomsData] = await Promise.all([
        refreshCanvasBootstrap(),
        api("/api/v1/collab/rooms", { skipAuthPrompt: true }).catch(() => null),
      ]);
      if (!boot) {
        const [plugData, chData] = await Promise.all([
          api("/api/v1/yingce/plugins", { skipAuthPrompt: true }),
          api("/api/v1/yingce/channels", { skipAuthPrompt: true }),
        ]);
        setYingceMeta((prev) => ({
          plugins: plugData?.plugins || [],
          providers: plugData?.providers || [],
          models: plugData?.models || [],
          stats: plugData?.stats || null,
          channels: chData?.channels || [],
          discoveredModels: prev.discoveredModels,
        }));
      }
      const list: RoomSummary[] = roomsData?.rooms || [];
      setRoomsList(list);
      const targetId = preferredRoomId || activeRoomIdRef.current;
      if (preferredRoomId) {
        if (preferredRoomId !== activeRoomIdRef.current) {
          clearUndoHistory();
          setSelectedNodeId("");
          setSelectedNodeIds(new Set());
        }
        setActiveRoomId(preferredRoomId);
      } else if (list.length > 0 && !list.some((r) => r.id === targetId)) {
        clearUndoHistory();
        setSelectedNodeId("");
        setSelectedNodeIds(new Set());
        setActiveRoomId(list[0].id);
      }
      setMetaLoaded(true);
    } catch (e: any) {
      const err = e instanceof Error ? e : new Error(String(e));
      setLoadError(err);
      setMetaLoaded(true);
    }
  }, [clearUndoHistory, refreshCanvasBootstrap]);

  useEffect(() => {
    loadMetadataAndRooms();
  }, [loadMetadataAndRooms]);

  const pushUndoSnapshot = useCallback(() => {
    const cur = roomRef.current;
    if (!cur) return;
    const snap = JSON.stringify({
      mediaInfoVisible: Boolean(cur.mediaInfoVisible),
      nodes: cur.nodes || {},
      edges: cur.edges || {},
      comments: cur.comments || {},
    });
    const stack = undoStackRef.current;
    if (stack.length > 0 && stack[stack.length - 1] === snap) return;
    stack.push(snap);
    if (stack.length > MAX_UNDO) stack.shift();
    redoStackRef.current = [];
    syncUndoCounts();
  }, [syncUndoCounts]);

  const applyUndoRedo = useCallback(
    async (isUndo: boolean) => {
      const cur = roomRef.current;
      if (!cur || !roleCanEdit(selfRef.current?.role)) {
        toast.warning("当前角色无权执行撤销/重做");
        return;
      }
      const fromStack = isUndo ? undoStackRef.current : redoStackRef.current;
      const toStack = isUndo ? redoStackRef.current : undoStackRef.current;
      if (fromStack.length === 0) {
        toast.info(isUndo ? "没有可撤销的操作" : "没有可重做的操作");
        return;
      }
      const currentSnap = JSON.stringify({
        mediaInfoVisible: Boolean(cur.mediaInfoVisible),
        nodes: cur.nodes || {},
        edges: cur.edges || {},
        comments: cur.comments || {},
      });
      const targetRaw = fromStack.pop()!;
      toStack.push(currentSnap);
      syncUndoCounts();

      try {
        const parsed = JSON.parse(targetRaw);
        const res = await api(`/api/v1/collab/rooms/${encodeURIComponent(cur.id)}/import`, {
          method: "POST",
          body: {
            schemaVersion: CANVAS_SCHEMA,
            roomName: cur.name,
            mediaInfoVisible: parsed.mediaInfoVisible,
            nodes: parsed.nodes,
            edges: parsed.edges,
            comments: parsed.comments,
          },
        });
        if (res?.room) {
          setRoom(res.room);
        }
        toast.success(isUndo ? "已撤销上一步画布变更并同步全员" : "已重做画布变更并同步全员");
      } catch (e) {
        // 回退栈变更，防止丢失历史
        toStack.pop();
        fromStack.push(targetRaw);
        syncUndoCounts();
        toast.error(errMsg(e));
      }
    },
    [syncUndoCounts]
  );

  // ================================================================ 实时协作 WebSocket
  useEffect(() => {
    if (!metaLoaded || !activeRoomId) return;
    let disposed = false;

    const clearTimers = () => {
      if (pingTimerRef.current !== null) {
        window.clearInterval(pingTimerRef.current);
        pingTimerRef.current = null;
      }
      if (reconnectTimerRef.current !== null) {
        window.clearTimeout(reconnectTimerRef.current);
        reconnectTimerRef.current = null;
      }
    };

    const closeCurrentSocket = () => {
      clearTimers();
      const prev = wsRef.current;
      wsRef.current = null;
      if (prev) {
        prev.onopen = null;
        prev.onmessage = null;
        prev.onerror = null;
        prev.onclose = null;
        try {
          prev.close();
        } catch {
          /* ignore */
        }
      }
    };

    const connect = () => {
      if (disposed) return;
      closeCurrentSocket();
      setWsStatus(reconnectAttemptRef.current > 0 ? "reconnecting" : "connecting");

      const connUser = useConn.getState().user;
      const defaultName = connUser?.displayName || `创作者-${Math.floor(100 + Math.random() * 899)}`;
      const wsUrl = buildWsUrl(
        `/ws/collab?roomId=${encodeURIComponent(activeRoomId)}&name=${encodeURIComponent(defaultName)}`
      );

      let sock: WebSocket;
      try {
        sock = new WebSocket(wsUrl);
      } catch {
        scheduleReconnect();
        return;
      }
      wsRef.current = sock;

      sock.onopen = () => {
        if (disposed || wsRef.current !== sock) return;
        reconnectAttemptRef.current = 0;
        setReconnectDelaySec(0);
        setWsStatus("open");
        if (pingTimerRef.current !== null) window.clearInterval(pingTimerRef.current);
        pingTimerRef.current = window.setInterval(() => {
          if (wsRef.current !== sock || sock.readyState !== WebSocket.OPEN) return;
          try {
            sock.send(JSON.stringify({ type: "ping" }));
          } catch {
            /* ignore */
          }
        }, 25000);
      };

      sock.onmessage = (ev) => {
        if (disposed || wsRef.current !== sock) return;
        let msg: any = null;
        try {
          msg = JSON.parse(ev.data);
        } catch {
          return;
        }
        if (!msg || msg.type === "pong") return;

        switch (msg.type) {
          case "auth_revoked": {
            disposed = true;
            closeCurrentSocket();
            setWsStatus("closed");
            const reason = AUTH_EXPIRED_MESSAGE;
            toast.error(reason);
            useConn.getState().clearAuth();
            useUi.getState().openLogin(reason);
            return;
          }
          case "permission_denied":
            toast.warning("权限拦截：" + (msg.message || "无权执行该操作"));
            return;
          case "lock_conflict":
            toast.warning("节点锁冲突：" + (msg.message || "节点正被他人锁定"));
            return;
          case "version_conflict": {
            if (msg.node && msg.node.id) {
              setRoom((prev) =>
                prev
                  ? {
                      ...prev,
                      lamport: msg.lamport ?? prev.lamport,
                      nodes: { ...prev.nodes, [msg.node.id]: msg.node },
                    }
                  : prev
              );
            } else if (roomRef.current?.id) {
              const rid = roomRef.current.id;
              api(`/api/v1/collab/rooms/${encodeURIComponent(rid)}`, { skipAuthPrompt: true })
                .then((res) => {
                  if (!disposed && res?.room) setRoom(res.room);
                })
                .catch(() => {});
            }
            const skipped =
              Array.isArray(msg.skippedFields) && msg.skippedFields.length
                ? `（冲突字段：${msg.skippedFields.join(", ")}）`
                : "";
            toast.warning(`${msg.message || "检测到节点版本冲突，已同步服务端最新权威状态"}${skipped}`);
            return;
          }
          case "room_init": {
            setSelf(msg.self || null);
            const nextRoom: RoomState | null = msg.state || null;
            setRoom(nextRoom);
            setPeers(msg.peers || []);
            setQuota(msg.quota || null);
            const nodeIds = Object.keys(nextRoom?.nodes || {});
            const curSel = selectedNodeIdRef.current;
            if (!curSel || !nextRoom?.nodes?.[curSel]) {
              const firstId = nodeIds[0] || "";
              setSelectedNodeId(firstId);
              setSelectedNodeIds(firstId ? new Set([firstId]) : new Set());
            }
            return;
          }
          case "room_restored": {
            if (msg.state) {
              const restored: RoomState = msg.state;
              setRoom(restored);
              const curSel = selectedNodeIdRef.current;
              if (curSel && !restored.nodes?.[curSel]) {
                const firstId = Object.keys(restored.nodes || {})[0] || "";
                setSelectedNodeId(firstId);
                setSelectedNodeIds(firstId ? new Set([firstId]) : new Set());
              }
              toast.info(`画布已同步回滚/更新：${msg.title || msg.snapshotId || ""} (操作人: ${msg.actor || "-"})`);
            }
            return;
          }
          case "presence_sync":
            setPeers(msg.peers || []);
            return;
          case "node_updated": {
            if (!msg.node) return;
            const updatedNode: CanvasNode = msg.node;
            setRoom((prev) =>
              prev
                ? {
                    ...prev,
                    lamport: msg.lamport ?? prev.lamport,
                    nodes: { ...prev.nodes, [updatedNode.id]: updatedNode },
                  }
                : prev
            );
            if (msg.subEvent === "generation_completed") {
              toast.success(`节点「${updatedNode.title}」生成完成，产出模型：${updatedNode.producedModel || "-"}`);
              useSession.getState().refreshMembership().catch(() => {});
            } else if (msg.subEvent === "generation_failed") {
              if (msg.diagnostic && msg.diagnostic.actionableHint) {
                showDiagnosticError(
                  { message: msg.error || "生成失败", diagnostic: msg.diagnostic },
                  `节点「${updatedNode.title}」生成失败`
                );
              } else {
                toast.warning(`生成未完成（预扣积分已原路退回）：${msg.error || ""}`);
              }
              useSession.getState().refreshMembership().catch(() => {});
            }
            return;
          }
          case "node_deleted": {
            const delId = String(msg.nodeId || "");
            if (!delId) return;
            setRoom((prev) => {
              if (!prev) return prev;
              const nextNodes = { ...prev.nodes };
              delete nextNodes[delId];
              const nextEdges: Record<string, any> = {};
              for (const [eid, edge] of Object.entries(prev.edges || {})) {
                if (edge.fromId !== delId && edge.toId !== delId) nextEdges[eid] = edge;
              }
              return { ...prev, nodes: nextNodes, edges: nextEdges };
            });
            setSelectedNodeIds((prev) => {
              if (!prev.has(delId)) return prev;
              const next = new Set(prev);
              next.delete(delId);
              return next;
            });
            setSelectedNodeId((cur) => {
              if (cur !== delId) return cur;
              const remaining = Object.keys(roomRef.current?.nodes || {}).filter((id) => id !== delId);
              return remaining[0] || "";
            });
            return;
          }
          case "edge_added": {
            if (!msg.edge) return;
            setRoom((prev) =>
              prev ? { ...prev, edges: { ...prev.edges, [msg.edge.id]: msg.edge } } : prev
            );
            return;
          }
          case "edge_deleted": {
            const eid = String(msg.edgeId || "");
            if (!eid) return;
            setRoom((prev) => {
              if (!prev) return prev;
              const nextEdges = { ...prev.edges };
              delete nextEdges[eid];
              return { ...prev, edges: nextEdges };
            });
            return;
          }
          case "comment_added":
          case "comment_updated": {
            if (!msg.comment) return;
            setRoom((prev) =>
              prev
                ? { ...prev, comments: { ...(prev.comments || {}), [msg.comment.id]: msg.comment } }
                : prev
            );
            return;
          }
          case "media_info_toggled": {
            const vis = Boolean(msg.mediaInfoVisible);
            setRoom((prev) => (prev ? { ...prev, mediaInfoVisible: vis } : prev));
            return;
          }
          default:
            return;
        }
      };

      sock.onerror = () => {
        if (disposed || wsRef.current !== sock) return;
        if (reconnectAttemptRef.current === 0) {
          toast.warning("连接协作房间失败，正在尝试自动重连…");
        }
      };

      sock.onclose = () => {
        if (wsRef.current !== sock) return;
        if (pingTimerRef.current !== null) {
          window.clearInterval(pingTimerRef.current);
          pingTimerRef.current = null;
        }
        wsRef.current = null;
        if (disposed) return;
        scheduleReconnect();
      };
    };

    const scheduleReconnect = () => {
      if (disposed) return;
      const attempt = reconnectAttemptRef.current;
      const delayMs = RECONNECT_DELAYS[Math.min(attempt, RECONNECT_DELAYS.length - 1)];
      reconnectAttemptRef.current = attempt + 1;
      setWsStatus("reconnecting");
      setReconnectDelaySec(Math.round(delayMs / 1000));
      if (reconnectTimerRef.current !== null) window.clearTimeout(reconnectTimerRef.current);
      reconnectTimerRef.current = window.setTimeout(() => {
        reconnectTimerRef.current = null;
        if (!disposed) connect();
      }, delayMs);
    };

    reconnectAttemptRef.current = 0;
    connect();

    return () => {
      disposed = true;
      closeCurrentSocket();
    };
  }, [metaLoaded, activeRoomId, showDiagnosticError]);

  // ================================================================ 窗口激活态键盘快捷键
  useEffect(() => {
    if (!isActiveWin) {
      setSpacePressed(false);
      return;
    }
    const onKeyDown = (e: KeyboardEvent) => {
      if (hasOpenLayer() || isEditableTarget(e.target)) return;
      if (e.code === "Space") {
        e.preventDefault();
        setSpacePressed(true);
        return;
      }
      const mod = e.ctrlKey || e.metaKey;
      const key = e.key.toLowerCase();
      if (mod && key === "z" && !e.shiftKey) {
        e.preventDefault();
        applyUndoRedo(true);
      } else if (mod && (key === "y" || (e.shiftKey && key === "z"))) {
        e.preventDefault();
        applyUndoRedo(false);
      } else if (e.key === "Escape") {
        setToolState((cur) => (cur === "comment" ? "select" : cur));
      }
    };
    const onKeyUp = (e: KeyboardEvent) => {
      if (e.code === "Space") {
        setSpacePressed(false);
      }
    };
    const onBlur = () => setSpacePressed(false);

    window.addEventListener("keydown", onKeyDown);
    window.addEventListener("keyup", onKeyUp);
    window.addEventListener("blur", onBlur);
    return () => {
      window.removeEventListener("keydown", onKeyDown);
      window.removeEventListener("keyup", onKeyUp);
      window.removeEventListener("blur", onBlur);
      setSpacePressed(false);
    };
  }, [isActiveWin, applyUndoRedo]);

  // ================================================================ 房间与视图控制
  const switchRoom = useCallback(
    (roomId: string) => {
      if (!roomId || roomId === activeRoomIdRef.current) return;
      clearUndoHistory();
      setSelectedNodeId("");
      setSelectedNodeIds(new Set());
      setActiveRoomId(roomId);
    },
    [clearUndoHistory]
  );

  const setTool = useCallback((next: CanvasTool) => {
    if (next === "comment" && !roleCanComment(selfRef.current?.role)) {
      toast.warning("当前只读观察者 (viewer) 身份不可打批注图钉");
      return;
    }
    setToolState(next);
  }, []);

  const zoomIn = useCallback(() => {
    setView((v) => ({ ...v, zoom: Math.min(ZOOM_MAX, +(v.zoom + 0.12).toFixed(2)) }));
  }, []);

  const zoomOut = useCallback(() => {
    setView((v) => ({ ...v, zoom: Math.max(ZOOM_MIN, +(v.zoom - 0.12).toFixed(2)) }));
  }, []);

  const zoomReset = useCallback(() => {
    setView(DEFAULT_VIEW);
  }, []);

  const fitView = useCallback(() => {
    const nodes = Object.values(roomRef.current?.nodes || {});
    const { width, height } = stageSizeRef.current;
    if (nodes.length === 0 || width <= 0 || height <= 0) {
      setView(DEFAULT_VIEW);
      return;
    }
    let minX = Infinity;
    let minY = Infinity;
    let maxX = -Infinity;
    let maxY = -Infinity;
    for (const n of nodes) {
      minX = Math.min(minX, n.x);
      minY = Math.min(minY, n.y);
      maxX = Math.max(maxX, n.x + NODE_W);
      maxY = Math.max(maxY, n.y + DEFAULT_NODE_H + 50);
    }
    const pad = 72;
    const bw = Math.max(100, maxX - minX);
    const bh = Math.max(100, maxY - minY);
    const zoom = Math.min(1.15, Math.max(ZOOM_MIN, Math.min((width - pad * 2) / bw, (height - pad * 2) / bh)));
    const cx = (minX + maxX) / 2;
    const cy = (minY + maxY) / 2;
    setView({
      x: Math.round(width / 2 - cx * zoom),
      y: Math.round(height / 2 - cy * zoom),
      zoom: +zoom.toFixed(3),
    });
  }, []);

  const panToWorldPoint = useCallback((wx: number, wy: number) => {
    const { width, height } = stageSizeRef.current;
    setView((v) => ({
      ...v,
      x: Math.round(width / 2 - wx * v.zoom),
      y: Math.round(height / 2 - wy * v.zoom),
    }));
  }, []);

  const followPeer = useCallback(
    (peerId: string) => {
      const p = peersRef.current.find((x) => x.peerId === peerId);
      if (!p) return;
      panToWorldPoint(p.cursorX, p.cursorY);
      toast.info(`已跟随 ${p.displayName} 的当前画布视角`);
    },
    [panToWorldPoint]
  );

  // ================================================================ 节点 / 连线 / 批注操作
  const sendAwareness = useCallback(
    (cursorX: number, cursorY: number) => {
      const now = performance.now();
      if (now - lastCursorSentRef.current < 45) return;
      lastCursorSentRef.current = now;
      sendWs({
        type: "awareness",
        cursorX,
        cursorY,
        selectedNode: selectedNodeIdRef.current || "",
      });
    },
    [sendWs]
  );

  const resolveDefaultModelForKind = useCallback((kind: string): string => {
    const cap = inferCapFromKind(kind);
    const prefs = useCanvasSettings.getState().preferredModels;
    const mat = matrixRef.current;
    const matNode = (mat?.nodes || []).find((n) => n.kind === kind);
    // If backend has connected an API channel for this capability, prefer a connected model!
    if (matNode?.apiConnected && matNode.recommendedModel) {
      const prefId = prefs[cap];
      const prefConnected = (mat?.models || []).some(
        (m) => m.capability === cap && m.apiConnected && m.modelId.toLowerCase() === String(prefId || "").toLowerCase()
      );
      if (prefConnected && prefId) return prefId;
      return matNode.recommendedModel;
    }
    return prefs[cap] || kindMeta(kind).defaultModel;
  }, []);

  const snapCoord = (val: number): number => {
    if (!useCanvasSettings.getState().snapToGrid) return Math.round(val);
    return Math.round(val / 16) * 16;
  };

  const addNodeOfKind = useCallback(
    (
      kind: NodeKind,
      customOpts?: {
        x?: number;
        y?: number;
        title?: string;
        prompt?: string;
        genMode?: string;
        aspectRatio?: string;
        durationSec?: number;
        firstFrameNodeId?: string;
        connectFromId?: string;
      }
    ) => {
      if (!roomRef.current || !wsRef.current || wsRef.current.readyState !== WebSocket.OPEN) {
        toast.warning("画布连接尚未就绪，请稍后再试");
        return "";
      }
      if (!roleCanEdit(selfRef.current?.role)) {
        toast.warning("当前角色权限不可新增画布节点");
        return "";
      }
      pushUndoSnapshot();
      const meta = kindMeta(kind);
      const settings = useCanvasSettings.getState();
      const cap = inferCapFromKind(kind);
      const suffix = Math.floor(100 + Math.random() * 899);
      const id = `node_${kind}_${suffix}_${Math.floor(Math.random() * 90 + 10)}`;
      const { width, height } = stageSizeRef.current;
      const curView = viewRef.current;
      const rawX =
        typeof customOpts?.x === "number"
          ? customOpts.x
          : Math.max(40, Math.round((width * 0.42 - curView.x) / curView.zoom + (Math.random() * 80 - 40)));
      const rawY =
        typeof customOpts?.y === "number"
          ? customOpts.y
          : Math.max(60, Math.round((height * 0.4 - curView.y) / curView.zoom + (Math.random() * 80 - 40)));

      const defaultModes = GEN_MODES_BY_KIND[kind] || [];
      const genMode = customOpts?.genMode || defaultModes[0]?.value || "";
      const ratio =
        customOpts?.aspectRatio ||
        (kind === "character" ? "1:1" : settings.defaultAspectRatio || "9:16");
      const dur = customOpts?.durationSec || settings.defaultVideoDuration || 5;

      const node: CanvasNode = {
        id,
        kind,
        title: customOpts?.title || `${meta.defaultTitle} #${suffix}`,
        prompt: customOpts?.prompt ?? meta.defaultPrompt,
        selectedModel: resolveDefaultModelForKind(kind),
        genMode,
        aspectRatio: ratio,
        resolution: cap === "video" ? settings.defaultVideoRes : cap === "image" ? settings.defaultImageRes : "",
        quality: "standard",
        imageCount: 1,
        durationSec: cap === "video" ? dur : undefined,
        generateAudio: false,
        producedModel: "",
        x: snapCoord(rawX),
        y: snapCoord(rawY),
        status: "idle",
      };
      if (kind === "storyboard" || kind === "video") {
        node.storyboard = {
          ...DEFAULT_STORYBOARD,
          aspectRatio: ratio,
          durationSec: dur,
          firstFrameNodeId: customOpts?.firstFrameNodeId || "",
        };
      }
      setRoom((prev) => (prev ? { ...prev, nodes: { ...prev.nodes, [id]: node } } : prev));
      setSelectedNodeId(id);
      setSelectedNodeIds(new Set([id]));
      sendWs({ type: "node_upsert", node });
      if (customOpts?.connectFromId) {
        sendWs({ type: "edge_add", fromId: customOpts.connectFromId, toId: id });
      }
      return id;
    },
    [pushUndoSnapshot, resolveDefaultModelForKind, sendWs]
  );

  const spawnDownstreamNode = useCallback(
    (sourceNodeId: string, targetKind?: NodeKind) => {
      const curRoom = roomRef.current;
      const src = curRoom?.nodes?.[sourceNodeId];
      if (!curRoom || !src) return;

      const srcCap = inferCapFromKind(src.kind);
      const nextKind: NodeKind =
        targetKind ||
        (src.kind === "script"
          ? "storyboard"
          : srcCap === "image"
            ? "storyboard"
            : srcCap === "video"
              ? "audio"
              : "image");

      const hasSrcImage = srcCap === "image" && Boolean(src.mediaUrl);
      const nextGenMode =
        (nextKind === "storyboard" || nextKind === "video") && hasSrcImage
          ? "i2v_first"
          : nextKind === "image" && hasSrcImage
            ? "ref2img"
            : undefined;

      // Avoid stacking directly over existing downstream siblings
      const existingOutCount = Object.values(curRoom.edges || {}).filter((e) => e.fromId === sourceNodeId).length;
      const targetX = src.x + NODE_W + 84;
      const targetY = src.y + existingOutCount * 196;

      addNodeOfKind(nextKind, {
        x: targetX,
        y: targetY,
        title: `${src.title} → ${kindMeta(nextKind).label}`,
        prompt: src.prompt || kindMeta(nextKind).defaultPrompt,
        genMode: nextGenMode,
        aspectRatio: src.aspectRatio || src.storyboard?.aspectRatio,
        firstFrameNodeId: hasSrcImage ? src.id : undefined,
        connectFromId: src.id,
      });
    },
    [addNodeOfKind]
  );

  const breakdownScriptNode = useCallback(
    async (nodeId: string) => {
      const curRoom = roomRef.current;
      const src = curRoom?.nodes?.[nodeId];
      if (!curRoom || !src) return;
      if (!roleCanEdit(selfRef.current?.role)) {
        toast.warning("当前角色权限不可执行拆场建图");
        return;
      }
      const scriptBody = String(src.textContent || src.prompt || "").trim();
      if (!scriptBody) {
        toast.warning("请先在该剧本节点中输入剧情或场次台词");
        return;
      }
      setSplittingNodeId(nodeId);
      try {
        const ratio = src.aspectRatio || useCanvasSettings.getState().defaultAspectRatio || "9:16";
        const res = await api.post<{
          ok?: boolean;
          breakdown?: Array<{
            kind: NodeKind;
            title: string;
            prompt: string;
            genMode?: string;
            aspectRatio?: string;
            durationSec?: number;
            shotSize?: string;
            cameraMotion?: string;
            linkRole?: string;
          }>;
        }>("/api/v1/yingce/script/breakdown", {
          title: src.title,
          script: scriptBody,
          aspectRatio: ratio,
          maxShots: 5,
        });
        const items = res?.breakdown || [];
        if (items.length === 0) {
          toast.info("未解析到可拆解的镜头段落");
          return;
        }
        pushUndoSnapshot();
        const charAndSceneIds: string[] = [];
        let refRow = 0;
        let shotRow = 0;
        const createdIds: string[] = [];

        for (const item of items) {
          const isRefAsset = item.linkRole === "character" || item.linkRole === "scene";
          const colOffset = isRefAsset ? NODE_W + 88 : (NODE_W + 88) * 2;
          const rowIdx = isRefAsset ? refRow++ : shotRow++;
          const nx = snapCoord(src.x + colOffset);
          const ny = snapCoord(Math.max(40, src.y - 60 + rowIdx * 236));
          const nid = `node_${item.kind}_${Math.floor(100 + Math.random() * 899)}_${rowIdx}`;
          const newNode: CanvasNode = {
            id: nid,
            kind: item.kind,
            title: item.title,
            prompt: item.prompt,
            selectedModel: resolveDefaultModelForKind(item.kind),
            genMode: item.genMode || (GEN_MODES_BY_KIND[item.kind]?.[0]?.value ?? ""),
            aspectRatio: item.aspectRatio || ratio,
            resolution:
              inferCapFromKind(item.kind) === "video"
                ? useCanvasSettings.getState().defaultVideoRes
                : inferCapFromKind(item.kind) === "image"
                  ? useCanvasSettings.getState().defaultImageRes
                  : "",
            quality: "standard",
            imageCount: 1,
            durationSec: item.durationSec || 5,
            producedModel: "",
            x: nx,
            y: ny,
            status: "idle",
            storyboard:
              item.kind === "storyboard" || item.kind === "video"
                ? {
                    cameraMotion: item.cameraMotion || "推镜头",
                    shotSize: item.shotSize || "中景",
                    durationSec: item.durationSec || 5,
                    aspectRatio: item.aspectRatio || ratio,
                  }
                : undefined,
          };
          sendWs({ type: "node_upsert", node: newNode });
          sendWs({ type: "edge_add", fromId: src.id, toId: nid });
          if (isRefAsset) {
            charAndSceneIds.push(nid);
          } else if (item.linkRole === "shot") {
            for (const assetId of charAndSceneIds) {
              sendWs({ type: "edge_add", fromId: assetId, toId: nid });
            }
          }
          createdIds.push(nid);
        }
        toast.success(`已自动拆解生成 ${createdIds.length} 个角色/场景/分镜联动节点！`);
        window.setTimeout(() => fitView(), 240);
      } catch (e) {
        toast.error("智能拆场失败：" + errMsg(e));
      } finally {
        setSplittingNodeId("");
      }
    },
    [fitView, pushUndoSnapshot, resolveDefaultModelForKind, sendWs]
  );

  const duplicateSelectedNodes = useCallback(() => {
    const curRoom = roomRef.current;
    if (!curRoom || !roleCanEdit(selfRef.current?.role)) return;
    const ids = Array.from(selectedNodeIdsRef.current);
    const targets = ids.length > 0 ? ids : selectedNodeIdRef.current ? [selectedNodeIdRef.current] : [];
    if (targets.length === 0) return;

    pushUndoSnapshot();
    const newSel = new Set<string>();
    let lastId = "";
    targets.forEach((tid, idx) => {
      const orig = curRoom.nodes?.[tid];
      if (!orig) return;
      const copyId = `${orig.id}_copy_${Math.floor(10 + Math.random() * 89)}`;
      const cloned: CanvasNode = {
        ...orig,
        id: copyId,
        title: `${orig.title} (副本)`,
        x: snapCoord(orig.x + 42 + idx * 16),
        y: snapCoord(orig.y + 42 + idx * 16),
        lockedBy: "",
        lockedByPeerId: "",
        status: orig.mediaUrl || orig.textContent ? "ready" : "idle",
        activeTaskId: "",
      };
      sendWs({ type: "node_upsert", node: cloned });
      newSel.add(copyId);
      lastId = copyId;
    });
    if (lastId) {
      setSelectedNodeId(lastId);
      setSelectedNodeIds(newSel);
      toast.success(`已复制 ${newSel.size} 个节点`);
    }
  }, [pushUndoSnapshot, sendWs]);

  const autoLayoutCanvas = useCallback(() => {
    const curRoom = roomRef.current;
    if (!curRoom || !roleCanEdit(selfRef.current?.role)) return;
    const all = Object.values(curRoom.nodes || {});
    if (all.length === 0) return;
    pushUndoSnapshot();

    const colOrder = (kind: string): number => {
      switch (kind) {
        case "script":
          return 0;
        case "character":
        case "scene":
          return 1;
        case "image":
        case "storyboard":
          return 2;
        default:
          return 3;
      }
    };

    const cols = new Map<number, CanvasNode[]>();
    for (const n of all) {
      const c = colOrder(n.kind);
      if (!cols.has(c)) cols.set(c, []);
      cols.get(c)!.push(n);
    }

    const sortedCols = Array.from(cols.keys()).sort((a, b) => a - b);
    const updates: Array<{ id: string; x: number; y: number }> = [];
    sortedCols.forEach((colKey, visualColIdx) => {
      const group = cols.get(colKey)!.sort((a, b) => a.y - b.y);
      group.forEach((n, rowIdx) => {
        if (n.lockedBy && selfRef.current?.role !== "owner" && n.lockedByPeerId !== selfRef.current?.peerId) {
          return;
        }
        const nx = snapCoord(80 + visualColIdx * (NODE_W + 96));
        const ny = snapCoord(80 + rowIdx * 248);
        updates.push({ id: n.id, x: nx, y: ny });
      });
    });

    if (updates.length === 0) return;
    setRoom((prev) => {
      if (!prev) return prev;
      const nextNodes = { ...prev.nodes };
      for (const u of updates) {
        if (nextNodes[u.id]) nextNodes[u.id] = { ...nextNodes[u.id], x: u.x, y: u.y };
      }
      return { ...prev, nodes: nextNodes };
    });
    for (const u of updates) {
      sendWs({ type: "node_move", nodeId: u.id, x: u.x, y: u.y });
    }
    window.setTimeout(() => fitView(), 80);
    toast.success("已按「剧本 → 角色/场景 → 分镜/关键帧 → 成片/配音」工作流自动对齐排版");
  }, [fitView, pushUndoSnapshot, sendWs]);

  const updateNodesLocalPositions = useCallback((updates: Array<{ id: string; x: number; y: number }>) => {
    if (updates.length === 0) return;
    const snap = useCanvasSettings.getState().snapToGrid;
    setRoom((prev) => {
      if (!prev) return prev;
      const nextNodes = { ...prev.nodes };
      let changed = false;
      for (const u of updates) {
        const sx = snap ? Math.round(u.x / 16) * 16 : u.x;
        const sy = snap ? Math.round(u.y / 16) * 16 : u.y;
        const existing = nextNodes[u.id];
        if (existing && (existing.x !== sx || existing.y !== sy)) {
          nextNodes[u.id] = { ...existing, x: sx, y: sy };
          changed = true;
        }
      }
      return changed ? { ...prev, nodes: nextNodes } : prev;
    });
  }, []);

  const sendNodeMove = useCallback(
    (nodeId: string, x: number, y: number) => {
      const sx = snapCoord(x);
      const sy = snapCoord(y);
      sendWs({ type: "node_move", nodeId, x: sx, y: sy });
    },
    [sendWs]
  );

  const toggleNodeLock = useCallback(
    (node: CanvasNode) => {
      if (!roleCanEdit(selfRef.current?.role)) return;
      const isLocked = Boolean(node.lockedBy);
      const isOwner = selfRef.current?.role === "owner";
      if (isLocked) {
        sendWs({ type: "node_unlock", nodeId: node.id, force: Boolean(isOwner) });
      } else {
        sendWs({ type: "node_lock", nodeId: node.id });
      }
    },
    [sendWs]
  );

  const patchNode = useCallback(
    (nodeId: string, fields: Partial<NodePatchFields>, silent = false) => {
      const curRoom = roomRef.current;
      const target = curRoom?.nodes?.[nodeId];
      if (!curRoom || !target || !roleCanEdit(selfRef.current?.role)) return;
      pushUndoSnapshot();
      const baseLamport = Number(target.lamport || curRoom.lamport || 0);
      setRoom((prev) =>
        prev && prev.nodes[nodeId]
          ? {
              ...prev,
              nodes: { ...prev.nodes, [nodeId]: { ...prev.nodes[nodeId], ...fields } },
            }
          : prev
      );
      const ok = sendWs({ type: "node_patch", nodeId, fields, baseLamport });
      if (ok && !silent) {
        toast.success("节点配置已保存并实时同步");
      }
    },
    [pushUndoSnapshot, sendWs]
  );

  const deleteNode = useCallback(
    (nodeId: string) => {
      if (!roleCanEdit(selfRef.current?.role)) return;
      pushUndoSnapshot();
      const ok = sendWs({ type: "node_delete", nodeId });
      if (ok) {
        toast.info("已删除节点", {
          action: {
            label: "撤销",
            onClick: () => {
              applyUndoRedo(true);
            },
          },
        });
      }
    },
    [pushUndoSnapshot, sendWs, applyUndoRedo]
  );

  const generateNode = useCallback(
    async (nodeId: string, fields: NodePatchFields) => {
      const curRoom = roomRef.current;
      const target = curRoom?.nodes?.[nodeId];
      if (!curRoom || !target || !roleCanEdit(selfRef.current?.role)) return;

      const baseLamport = Number(target.lamport || curRoom.lamport || 0);
      setRoom((prev) =>
        prev && prev.nodes[nodeId]
          ? {
              ...prev,
              nodes: { ...prev.nodes, [nodeId]: { ...prev.nodes[nodeId], ...fields } },
            }
          : prev
      );
      sendWs({ type: "node_patch", nodeId, fields, baseLamport });

      const sbSpec = fields.storyboard || target.storyboard || {};
      const roomNodes = curRoom.nodes || {};
      const roomEdges = Object.values(curRoom.edges || {});

      const refMediaUrl = (refNodeId?: string) => {
        if (!refNodeId) return "";
        const refNode = roomNodes[refNodeId];
        return refNode?.mediaUrl ? String(refNode.mediaUrl).trim() : "";
      };

      // Collect upstream connected nodes automatically (Character, Scene, Keyframe Image, or Script context)
      const upstreamNodes = roomEdges
        .filter((e) => e.toId === nodeId && roomNodes[e.fromId])
        .map((e) => roomNodes[e.fromId]);

      let firstFrameUrl = refMediaUrl(sbSpec.firstFrameNodeId);
      const lastFrameUrl = refMediaUrl(sbSpec.lastFrameNodeId);
      const referenceImages: string[] = [];
      const contextNotes: string[] = [];

      for (const up of upstreamNodes) {
        if (up.mediaUrl && inferCapFromKind(up.kind) === "image") {
          const u = String(up.mediaUrl).trim();
          if (!firstFrameUrl && (fields.genMode === "i2v_first" || fields.genMode === "flf_control")) {
            firstFrameUrl = u;
          } else if (u !== firstFrameUrl && u !== lastFrameUrl && !referenceImages.includes(u)) {
            referenceImages.push(u);
          }
        }
        if ((up.kind === "character" || up.kind === "scene") && up.prompt) {
          contextNotes.push(`【参考${up.kind === "character" ? "角色" : "场景"}：${up.title}】${up.prompt}`);
        }
      }

      const finalPrompt =
        contextNotes.length > 0 && inferCapFromKind(fields.kind) !== "audio"
          ? `${fields.prompt}\n\n${contextNotes.join("\n")}`
          : fields.prompt;

      const aspectRatio = fields.aspectRatio || sbSpec.aspectRatio || target.aspectRatio || "9:16";
      const duration = fields.durationSec || sbSpec.durationSec || target.durationSec || 5;

      const payload: Record<string, any> = {
        roomId: curRoom.id,
        nodeId,
        kind: fields.kind,
        genMode: fields.genMode || target.genMode || "",
        title: fields.title,
        prompt: finalPrompt,
        selectedModel: fields.selectedModel,
        channelId: fields.selectedChannelId || "",
        aspectRatio,
        resolution: fields.resolution || target.resolution || "",
        quality: fields.quality || target.quality || "standard",
        imageCount: fields.imageCount || target.imageCount || 1,
        duration,
        cameraMotion: sbSpec.cameraMotion || "推镜头",
        generateAudio: Boolean(fields.generateAudio ?? target.generateAudio),
        async: true,
      };
      if (firstFrameUrl) payload.firstFrameUrl = firstFrameUrl;
      if (lastFrameUrl) payload.lastFrameUrl = lastFrameUrl;
      if (referenceImages.length > 0) payload.referenceImages = referenceImages;

      try {
        await api("/api/v1/yingce/tasks/generate", { method: "POST", body: payload });
        toast.success(`已提交「${fields.selectedModel || "默认模型"}」生成任务，画布正在实时渲染…`);
        await Promise.all([
          useSession.getState().refreshMembership().catch(() => {}),
          refreshCanvasBootstrap().catch(() => null),
        ]);
      } catch (e) {
        showDiagnosticError(e, "发起生成失败");
      }
    },
    [refreshCanvasBootstrap, sendWs, showDiagnosticError]
  );

  const cancelTask = useCallback(
    async (taskId: string) => {
      try {
        await api(`/api/v1/yingce/tasks/${encodeURIComponent(taskId)}/cancel`, { method: "POST" });
        toast.success("已取消生成任务，预冻结积分已 100% 原路退回");
        await Promise.all([
          useSession.getState().refreshMembership().catch(() => {}),
          refreshCanvasBootstrap().catch(() => null),
        ]);
      } catch (e) {
        showDiagnosticError(e, "取消生成任务失败");
      }
    },
    [refreshCanvasBootstrap, showDiagnosticError]
  );

  const addEdge = useCallback(
    (fromId: string, toId: string) => {
      if (!fromId || !toId || fromId === toId) return;
      if (!roleCanEdit(selfRef.current?.role)) {
        toast.warning("当前角色不可新增连线");
        return;
      }
      pushUndoSnapshot();
      sendWs({ type: "edge_add", fromId, toId });
    },
    [pushUndoSnapshot, sendWs]
  );

  const deleteEdge = useCallback(
    (edgeId: string) => {
      if (!roleCanEdit(selfRef.current?.role)) return;
      pushUndoSnapshot();
      if (sendWs({ type: "edge_delete", edgeId })) {
        toast.info("已删除节点连线");
      }
    },
    [pushUndoSnapshot, sendWs]
  );

  const addComment = useCallback(
    (x: number, y: number, content: string) => {
      const trimmed = content.trim();
      if (!trimmed) {
        toast.warning("请输入批注内容");
        return false;
      }
      sendWs({ type: "comment_add", x, y, content: trimmed });
      setToolState("select");
      return true;
    },
    [sendWs]
  );

  const toggleCommentResolved = useCallback(
    (commentId: string) => {
      if (!roleCanComment(selfRef.current?.role)) return;
      const comment = roomRef.current?.comments?.[commentId];
      if (!comment) return;
      sendWs({ type: "comment_resolve", commentId, resolved: !comment.resolved });
    },
    [sendWs]
  );

  const toggleMediaInfo = useCallback(
    (visible: boolean) => {
      setRoom((prev) => (prev ? { ...prev, mediaInfoVisible: visible } : prev));
      if (roleCanEdit(selfRef.current?.role)) {
        sendWs({ type: "media_info_toggle", visible });
      }
    },
    [sendWs]
  );

  // ================================================================ JSON 导入 / 导出
  const exportCanvasJson = useCallback(async () => {
    const cur = roomRef.current;
    if (!cur) return;
    try {
      const bundle = await api(`/api/v1/collab/rooms/${encodeURIComponent(cur.id)}/export`);
      const blob = new Blob([JSON.stringify(bundle, null, 2)], { type: "application/json" });
      saveBlob(blob, `${cur.id}-huahua-canvas.json`);
      toast.success("已导出花花画布工程 JSON 备份文件");
    } catch (e) {
      toast.error(errMsg(e));
    }
  }, []);

  const importCanvasJson = useCallback(
    async (file: File) => {
      const cur = roomRef.current;
      if (!cur) return;
      if (!roleCanEdit(selfRef.current?.role)) {
        toast.warning("仅房主或编辑者可导入画布工程");
        return;
      }
      try {
        const text = await file.text();
        const parsed = JSON.parse(text);
        pushUndoSnapshot();
        const res = await api(`/api/v1/collab/rooms/${encodeURIComponent(cur.id)}/import`, {
          method: "POST",
          body: parsed,
        });
        if (res?.room) {
          setRoom(res.room);
        }
        toast.success("画布工程 JSON 导入完成，已实时同步全员");
      } catch (e) {
        toast.error("导入失败：" + errMsg(e));
      }
    },
    [pushUndoSnapshot]
  );

  // ================================================================ 探测模型联动
  const mergeDiscoveredModels = useCallback((models: string[]) => {
    const clean = models.filter(Boolean);
    if (clean.length === 0) return;
    setYingceMeta((prev) => {
      const merged = Array.from(new Set([...(prev.discoveredModels || []), ...clean]));
      return { ...prev, discoveredModels: merged };
    });
  }, []);

  const applyProbedModelToActiveNode = useCallback((modelName: string) => {
    setPendingModelFill({ model: modelName, nonce: Date.now() });
    toast.success(`已一键选用模型：${modelName}`);
  }, []);

  const applyRestoredRoom = useCallback((restored: RoomState) => {
    setRoom(restored);
  }, []);

  return {
    // State
    activeRoomId,
    roomsList,
    room,
    self,
    peers,
    quota,
    yingceMeta,
    pricingConfig,
    nodesMatrix,
    isServerAdmin,
    walletSummary,
    splittingNodeId,
    metaLoaded,
    loadError,
    wsStatus,
    reconnectDelaySec,
    canEdit,
    canComment,
    selectedNodeId,
    selectedNodeIds,
    view,
    tool,
    spacePressed,
    stageSize,
    modal,
    undoCount,
    redoCount,
    pendingModelFill,

    // Setters
    setSelectedNodeId,
    setSelectedNodeIds,
    setView,
    setStageSize,
    setModal,
    setPricingConfig,
    setNodesMatrix,

    // Actions
    loadMetadataAndRooms,
    refreshCanvasBootstrap,
    switchRoom,
    setTool,
    zoomIn,
    zoomOut,
    zoomReset,
    fitView,
    panToWorldPoint,
    followPeer,
    pushUndoSnapshot,
    applyUndoRedo,
    sendAwareness,
    addNodeOfKind,
    spawnDownstreamNode,
    breakdownScriptNode,
    duplicateSelectedNodes,
    autoLayoutCanvas,
    updateNodesLocalPositions,
    sendNodeMove,
    toggleNodeLock,
    patchNode,
    deleteNode,
    generateNode,
    cancelTask,
    addEdge,
    deleteEdge,
    addComment,
    toggleCommentResolved,
    toggleMediaInfo,
    exportCanvasJson,
    importCanvasJson,
    mergeDiscoveredModels,
    applyProbedModelToActiveNode,
    applyRestoredRoom,
    showDiagnosticError,
  };
}

export type CanvasController = ReturnType<typeof useCanvasController>;
