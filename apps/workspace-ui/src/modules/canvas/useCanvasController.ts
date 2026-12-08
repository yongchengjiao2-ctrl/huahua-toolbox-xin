import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { api, errMsg, saveBlob } from "@/core/api";
import { buildWsUrl, useConn } from "@/core/conn";
import { useSession } from "@/core/session";
import { useUi } from "@/core/ui-store";
import { useIsActiveWindow } from "@/core/window";
import { hasOpenLayer, toast } from "@/ui";
import {
  CANVAS_SCHEMA,
  DEFAULT_COMBAT_SPEC,
  DEFAULT_NODE_H,
  DEFAULT_ROOM_ID,
  DEFAULT_STORYBOARD,
  DEFAULT_VIEW,
  NODE_W,
  ZOOM_MAX,
  ZOOM_MIN,
  isEditableTarget,
  kindMeta,
  mapToBackendNodeKind,
  roleCanComment,
  roleCanEdit,
  snapCoord,
  type AudioNodeSpec,
  type CanvasComment,
  type CanvasEdge,
  type CanvasModalState,
  type CanvasNode,
  type CanvasStorageMode,
  type CanvasSubView,
  type CanvasTool,
  type CollabQuota,
  type CombatNodeSpec,
  type CreationHistoryItem,
  type GatewayMeta,
  type HuahuaSection,
  type MediaMeta,
  type NodeKind,
  type Peer,
  type RoomState,
  type RoomSummary,
  type SelfInfo,
  type StageSize,
  type StoryboardSpec,
  type View,
  type WsConnStatus,
} from "./types";

const STORAGE_PERSONAL_CANVASES_KEY = "huahua_canvas_projects_v3";
const STORAGE_ACTIVE_PERSONAL_ID_KEY = "huahua_canvas_active_id_v3";
const STORAGE_CREATION_HISTORY_KEY = "huahua_canvas_history_v3";
const STORAGE_STORAGE_MODE_KEY = "huahua_canvas_storage_mode_v3";

const EMPTY_META: GatewayMeta = {
  plugins: [],
  providers: [],
  models: [],
  stats: null,
  channels: [],
  discoveredModels: [],
};

const RECONNECT_DELAYS = [1200, 2500, 5000];
const MAX_UNDO = 35;

export interface NodePatchFields {
  kind?: string;
  title?: string;
  prompt?: string;
  selectedModel?: string;
  selectedChannelId?: string;
  mediaUrl?: string;
  textContent?: string;
  storyboard?: StoryboardSpec | null;
  combatSpec?: CombatNodeSpec | null;
  audioSpec?: AudioNodeSpec | null;
}

export interface SpawnPipelineInput {
  canvasTitle?: string;
  createFreshCanvas?: boolean;
  nodes: CanvasNode[];
  edges: CanvasEdge[];
  autoRunNodeIds?: string[];
  openEditor?: boolean;
}

function makeStarterPersonalCanvas(): RoomState {
  const now = new Date().toISOString();
  return {
    id: "canvas_starter_01",
    name: "短剧首镜创作示例画布",
    lamport: 4,
    mediaInfoVisible: true,
    createdAt: now,
    updatedAt: now,
    nodes: {
      node_script_101: {
        id: "node_script_101",
        kind: "script",
        title: "第一场 · 雨夜归来剧本",
        prompt: "【夜·豪门庄园大门外】暴雨倾盆，黑色轿车停稳，女主撑黑伞下车抬头凝视灯火通明的别墅，眼神冷静克制。",
        selectedModel: "deepseek-chat",
        x: 64,
        y: 80,
        status: "idle",
      },
      node_char_102: {
        id: "node_char_102",
        kind: "character",
        title: "女主角色视觉锚点",
        prompt: "都市清冷女主，剪裁利落黑色羊绒风衣，乌发微湿贴于颊侧，电影级暖金车灯轮廓逆光，保持五官与服装一致。",
        selectedModel: "jimeng-image-3.0",
        x: 64,
        y: 288,
        status: "idle",
      },
      node_img_103: {
        id: "node_img_103",
        kind: "image",
        title: "首镜关键帧画面 (9:16)",
        prompt: "9:16竖屏电影剧照，撑黑伞女主站在雨夜积水倒影中回眸，冷青雨幕与暖金车灯强烈对比，浅景深高细节。",
        selectedModel: "jimeng-image-3.0",
        storyboard: { ...DEFAULT_STORYBOARD, aspectRatio: "9:16", shotSize: "中景", resolution: "1080P" },
        x: 416,
        y: 160,
        status: "idle",
      },
      node_vid_104: {
        id: "node_vid_104",
        kind: "video",
        title: "首镜 5s 动态运镜视频",
        prompt: "镜头从雨滴飞溅的伞沿缓慢推近女主双眼特写，呼吸克制，背景车灯光斑柔和流转。",
        selectedModel: "doubao-seedance-2.0",
        storyboard: {
          ...DEFAULT_STORYBOARD,
          firstFrameNodeId: "node_img_103",
          cameraMotion: "推镜头",
          shotSize: "特写",
          durationSec: 5,
          aspectRatio: "9:16",
        },
        x: 768,
        y: 160,
        status: "idle",
      },
    },
    edges: {
      edge_init_1: { id: "edge_init_1", fromId: "node_script_101", toId: "node_img_103" },
      edge_init_2: { id: "edge_init_2", fromId: "node_char_102", toId: "node_img_103" },
      edge_init_3: { id: "edge_init_3", fromId: "node_img_103", toId: "node_vid_104" },
    },
    comments: {},
  };
}

function loadPersonalCanvases(): RoomState[] {
  try {
    const raw = localStorage.getItem(STORAGE_PERSONAL_CANVASES_KEY);
    if (raw) {
      const parsed = JSON.parse(raw);
      if (Array.isArray(parsed) && parsed.length > 0) {
        return parsed;
      }
    }
  } catch {
    /* ignore */
  }
  const starter = makeStarterPersonalCanvas();
  try {
    localStorage.setItem(STORAGE_PERSONAL_CANVASES_KEY, JSON.stringify([starter]));
  } catch {
    /* ignore */
  }
  return [starter];
}

function loadSavedHistory(): CreationHistoryItem[] {
  try {
    const raw = localStorage.getItem(STORAGE_CREATION_HISTORY_KEY);
    if (raw) {
      const parsed = JSON.parse(raw);
      if (Array.isArray(parsed)) return parsed;
    }
  } catch {
    /* ignore */
  }
  return [];
}

function buildLocalCombatEnhancement(prompt: string, spec?: CombatNodeSpec | null): string {
  const styleMap: Record<string, string> = {
    wuxia_sword: "东方武侠冷兵器写实交锋",
    modern_mma: "现代近身格斗 CQC 重打击感",
    super_chase: "高能超凡特效追逐与空间爆破",
    gun_tactical: "战术掩体突进与实弹火拼",
    xianxia_magic: "国风修仙御剑气浪对决",
  };
  const styleDesc = styleMap[spec?.actionStyle || "wuxia_sword"] || spec?.actionStyle || "电影级高帧动作调度";
  const weapon = spec?.weaponElement || "主兵器与气浪粒子";
  const cam = spec?.cameraMovement || "低角度贴身环绕跟拍 + 急推兵器交击特写";
  const rhythm = spec?.rhythm || "前2秒高速接敌 -> 中段三连变招压制 -> 蓄力顿帧破防收招";
  const env = spec?.environment || "高反差电影光影战场";
  const dur = spec?.durationSec || 10;

  return [
    `【Seedance 动态打戏强化分镜 · ${dur}s 连续镜头】`,
    `• 动作流派：${styleDesc}（核心元素：${weapon}）`,
    `• 战场环境：${env}，体积光与受击飞溅粒子实时交互`,
    `• 运镜调度：${cam}，快门速度 1/96s 保持真实运动模糊与顿帧冲击力`,
    `• 节奏拆解（${rhythm}）：`,
    `  [0.0s - 2.5s] 起势接敌：${prompt.trim() || "双方高速突进交锋"}，兵器碰撞爆出冷暖火星，衣袂与碎屑受冲击波向外扩散；`,
    `  [2.5s - 6.5s] 轴线变招：摄影机贴身掠过肩侧，攻防三次连续拆招，受击脚下地面碎裂扬尘，重心转换符合真实物理惯性；`,
    `  [6.5s - ${dur}.0s] 破防定格：微慢镜 0.5s 蓄力后瞬发终结一击，气浪推开周遭烟尘，镜头急推主角凌厉眼神收尾。`,
    `• 画面约束：严禁肢体穿模、严禁武器凭空变形、保持角色服装与面部锚点前后帧一致。`,
  ].join("\n");
}

export function useCanvasController() {
  const isActiveWin = useIsActiveWindow();

  // 顶层工作台导航：默认打开「创作 (home)」暖白工作台
  const [section, setSection] = useState<HuahuaSection>("home");
  const [railCollapsed, setRailCollapsed] = useState(false);
  const [storageMode, setStorageModeState] = useState<CanvasStorageMode>(() => {
    try {
      const saved = localStorage.getItem(STORAGE_STORAGE_MODE_KEY);
      if (saved === "collab" || saved === "personal") return saved;
    } catch {
      /* ignore */
    }
    return "personal";
  });
  const [canvasSubView, setCanvasSubView] = useState<CanvasSubView>("editor");
  const [gridSnap, setGridSnap] = useState<boolean>(true);
  const [saveState, setSaveState] = useState<"saved" | "saving">("saved");

  // 本机个人画布列表
  const [personalCanvases, setPersonalCanvases] = useState<RoomState[]>(() => loadPersonalCanvases());
  const [activePersonalId, setActivePersonalId] = useState<string>(() => {
    try {
      const saved = localStorage.getItem(STORAGE_ACTIVE_PERSONAL_ID_KEY);
      if (saved) return saved;
    } catch {
      /* ignore */
    }
    const list = loadPersonalCanvases();
    return list[0]?.id || "canvas_starter_01";
  });

  // 团队多人实时协作房间状态
  const [activeRoomId, setActiveRoomId] = useState<string>(DEFAULT_ROOM_ID);
  const [roomsList, setRoomsList] = useState<RoomSummary[]>([]);
  const [collabRoom, setCollabRoom] = useState<RoomState | null>(null);
  const [self, setSelf] = useState<SelfInfo | null>(null);
  const [peers, setPeers] = useState<Peer[]>([]);
  const [quota, setQuota] = useState<CollabQuota | null>(null);
  const [gatewayMeta, setGatewayMeta] = useState<GatewayMeta>(EMPTY_META);

  const [metaLoaded, setMetaLoaded] = useState(false);
  const [loadError, setLoadError] = useState<Error | null>(null);
  const [wsStatus, setWsStatus] = useState<WsConnStatus>("connecting");
  const [reconnectDelaySec, setReconnectDelaySec] = useState(0);

  // 画布交互状态
  const [selectedNodeId, setSelectedNodeId] = useState<string>("");
  const [selectedNodeIds, setSelectedNodeIds] = useState<Set<string>>(() => new Set());
  const [view, setView] = useState<View>(DEFAULT_VIEW);
  const [tool, setToolState] = useState<CanvasTool>("select");
  const [spacePressed, setSpacePressed] = useState(false);
  const [stageSize, setStageSize] = useState<StageSize>({ width: 960, height: 640 });
  const [modal, setModal] = useState<CanvasModalState>(null);

  // 创作历史（跨会话持久化 + 后端任务汇总）
  const [historyItems, setHistoryItems] = useState<CreationHistoryItem[]>(() => loadSavedHistory());

  const [undoCount, setUndoCount] = useState(0);
  const [redoCount, setRedoCount] = useState(0);

  // 当前激活的画布对象（根据 storageMode 自动路由到本机画布或团队协作房间）
  const personalRoom = useMemo(() => {
    return personalCanvases.find((c) => c.id === activePersonalId) || personalCanvases[0] || null;
  }, [personalCanvases, activePersonalId]);

  const room: RoomState | null = storageMode === "personal" ? personalRoom : collabRoom;

  // Refs for stable callbacks
  const roomRef = useRef<RoomState | null>(null);
  roomRef.current = room;
  const storageModeRef = useRef<CanvasStorageMode>(storageMode);
  storageModeRef.current = storageMode;
  const activePersonalIdRef = useRef<string>(activePersonalId);
  activePersonalIdRef.current = activePersonalId;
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
  const gridSnapRef = useRef<boolean>(gridSnap);
  gridSnapRef.current = gridSnap;

  const wsRef = useRef<WebSocket | null>(null);
  const pingTimerRef = useRef<number | null>(null);
  const reconnectTimerRef = useRef<number | null>(null);
  const reconnectAttemptRef = useRef<number>(0);
  const undoStackRef = useRef<string[]>([]);
  const redoStackRef = useRef<string[]>([]);
  const lastCursorSentRef = useRef<number>(0);
  const saveTimerRef = useRef<number | null>(null);

  const canEdit = storageMode === "personal" ? true : roleCanEdit(self?.role);
  const canComment = storageMode === "personal" ? true : roleCanComment(self?.role);

  const setStorageMode = useCallback((next: CanvasStorageMode) => {
    setStorageModeState(next);
    try {
      localStorage.setItem(STORAGE_STORAGE_MODE_KEY, next);
    } catch {
      /* ignore */
    }
    undoStackRef.current = [];
    redoStackRef.current = [];
    setUndoCount(0);
    setRedoCount(0);
  }, []);

  // 持久化本机画布列表并展示自动保存反馈
  useEffect(() => {
    setSaveState("saving");
    try {
      localStorage.setItem(STORAGE_PERSONAL_CANVASES_KEY, JSON.stringify(personalCanvases));
      localStorage.setItem(STORAGE_ACTIVE_PERSONAL_ID_KEY, activePersonalId);
    } catch {
      /* ignore */
    }
    if (saveTimerRef.current) window.clearTimeout(saveTimerRef.current);
    saveTimerRef.current = window.setTimeout(() => {
      setSaveState("saved");
    }, 280);
  }, [personalCanvases, activePersonalId]);

  // 持久化创作历史
  const recordHistoryItem = useCallback((item: Omit<CreationHistoryItem, "id" | "createdAt"> & { id?: string; createdAt?: string }) => {
    const entry: CreationHistoryItem = {
      ...item,
      id: item.id || `hist_${Date.now()}_${Math.floor(100 + Math.random() * 899)}`,
      createdAt: item.createdAt || new Date().toISOString(),
    };
    setHistoryItems((prev) => {
      const dedup = prev.filter(
        (x) => !(entry.mediaUrl && x.mediaUrl === entry.mediaUrl && x.title === entry.title)
      );
      const next = [entry, ...dedup].slice(0, 160);
      try {
        localStorage.setItem(STORAGE_CREATION_HISTORY_KEY, JSON.stringify(next));
      } catch {
        /* ignore */
      }
      return next;
    });
  }, []);

  const removeHistoryItem = useCallback((id: string) => {
    setHistoryItems((prev) => {
      const next = prev.filter((x) => x.id !== id);
      try {
        localStorage.setItem(STORAGE_CREATION_HISTORY_KEY, JSON.stringify(next));
      } catch {
        /* ignore */
      }
      return next;
    });
  }, []);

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

  // 修改当前个人画布的辅助更新器
  const mutateActivePersonalRoom = useCallback(
    (updater: (cur: RoomState) => RoomState, targetCanvasId?: string) => {
      const cid = targetCanvasId || activePersonalIdRef.current;
      setPersonalCanvases((prev) =>
        prev.map((c) => {
          if (c.id !== cid) return c;
          const updated = updater(c);
          return {
            ...updated,
            lamport: (updated.lamport || 0) + 1,
            updatedAt: new Date().toISOString(),
          };
        })
      );
    },
    []
  );

  // 加载后端内置插件、模型、协作房间与历史生成任务
  const loadMetadataAndRooms = useCallback(
    async (preferredRoomId?: string) => {
      setLoadError(null);
      try {
        const [plugData, chData, roomsData, tasksData] = await Promise.all([
          api("/api/v1/yingce/plugins", { skipAuthPrompt: true, skipLicensePrompt: true }).catch(() => null),
          api("/api/v1/yingce/channels", { skipAuthPrompt: true, skipLicensePrompt: true }).catch(() => null),
          api("/api/v1/collab/rooms", { skipAuthPrompt: true, skipLicensePrompt: true }).catch(() => null),
          api("/api/v1/yingce/tasks", { skipAuthPrompt: true, skipLicensePrompt: true }).catch(() => null),
        ]);
        setGatewayMeta((prev) => ({
          plugins: plugData?.plugins || prev.plugins,
          providers: plugData?.providers || prev.providers,
          models: plugData?.models || prev.models,
          stats: plugData?.stats || prev.stats,
          channels: chData?.channels || prev.channels,
          discoveredModels: prev.discoveredModels,
        }));
        const list: RoomSummary[] = roomsData?.rooms || [];
        setRoomsList(list);

        if (Array.isArray(tasksData?.tasks) && tasksData.tasks.length > 0) {
          setHistoryItems((prev) => {
            const existingIds = new Set(prev.map((x) => x.id));
            const merged = [...prev];
            for (const t of tasksData.tasks) {
              const tid = `task_${t.id}`;
              if (existingIds.has(tid)) continue;
              if (t.status !== "succeeded" && t.status !== "completed" && !t.mediaUrl && !t.textContent) continue;
              const cap: "image" | "video" | "text" | "audio" =
                t.capability === "video" || /\.(mp4|webm)(\?|$)/i.test(t.mediaUrl || "")
                  ? "video"
                  : t.capability === "audio" || /\.(wav|mp3|ogg|m4a)(\?|$)/i.test(t.mediaUrl || "")
                    ? "audio"
                    : t.mediaUrl
                      ? "image"
                      : "text";
              merged.push({
                id: tid,
                kind: cap,
                nodeKind: (t.kind as NodeKind) || (cap === "text" ? "script" : cap),
                title: t.title || t.prompt?.slice(0, 24) || "生成作品",
                prompt: t.prompt || "",
                mediaUrl: t.mediaUrl || "",
                textContent: t.textContent || "",
                model: t.producedModel || t.selectedModel || "",
                createdAt: t.updatedAt || t.createdAt || new Date().toISOString(),
              });
            }
            return merged.slice(0, 160);
          });
        }

        const targetId = preferredRoomId || activeRoomIdRef.current;
        if (preferredRoomId) {
          if (preferredRoomId !== activeRoomIdRef.current) {
            clearUndoHistory();
            setSelectedNodeId("");
            setSelectedNodeIds(new Set());
          }
          setActiveRoomId(preferredRoomId);
        } else if (list.length > 0 && !list.some((r) => r.id === targetId)) {
          setActiveRoomId(list[0].id);
        }
        setMetaLoaded(true);
      } catch (e: any) {
        const err = e instanceof Error ? e : new Error(String(e));
        setLoadError(err);
        setMetaLoaded(true);
      }
    },
    [clearUndoHistory]
  );

  useEffect(() => {
    void loadMetadataAndRooms();
  }, [loadMetadataAndRooms]);

  // ================================================================ 撤销 / 重做（同时支持本机画布与团队协作房间）
  const pushUndoSnapshot = useCallback(() => {
    const cur = roomRef.current;
    if (!cur) return;
    const snap = JSON.stringify({
      mediaInfoVisible: Boolean(cur.mediaInfoVisible ?? true),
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
      if (!cur || !canEdit) {
        toast.warning("当前角色无权执行撤销或重做");
        return;
      }
      const fromStack = isUndo ? undoStackRef.current : redoStackRef.current;
      const toStack = isUndo ? redoStackRef.current : undoStackRef.current;
      if (fromStack.length === 0) {
        toast.info(isUndo ? "没有可撤销的操作" : "没有可重做的操作");
        return;
      }
      const currentSnap = JSON.stringify({
        mediaInfoVisible: Boolean(cur.mediaInfoVisible ?? true),
        nodes: cur.nodes || {},
        edges: cur.edges || {},
        comments: cur.comments || {},
      });
      const targetRaw = fromStack.pop()!;
      toStack.push(currentSnap);
      syncUndoCounts();

      try {
        const parsed = JSON.parse(targetRaw);
        if (storageModeRef.current === "personal") {
          mutateActivePersonalRoom((r) => ({
            ...r,
            mediaInfoVisible: parsed.mediaInfoVisible,
            nodes: parsed.nodes || {},
            edges: parsed.edges || {},
            comments: parsed.comments || {},
          }));
          toast.success(isUndo ? "已撤销上一步操作" : "已重做画布操作");
          return;
        }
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
          setCollabRoom(res.room);
        }
        toast.success(isUndo ? "已撤销并同步团队房间" : "已重做并同步团队房间");
      } catch (e) {
        toStack.pop();
        fromStack.push(targetRaw);
        syncUndoCounts();
        toast.error(errMsg(e));
      }
    },
    [canEdit, mutateActivePersonalRoom, syncUndoCounts]
  );

  // ================================================================ 实时协作 WebSocket（仅在 collab 模式连接）
  useEffect(() => {
    if (storageMode !== "collab" || !metaLoaded || !activeRoomId) {
      if (wsRef.current) {
        try {
          wsRef.current.close();
        } catch {
          /* ignore */
        }
        wsRef.current = null;
      }
      return;
    }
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

    const connect = () => {
      if (disposed) return;
      closeCurrentSocket();
      setWsStatus(reconnectAttemptRef.current > 0 ? "reconnecting" : "connecting");

      const connUser = useConn.getState().user;
      const defaultName = connUser?.displayName || connUser?.username || `创作者-${Math.floor(100 + Math.random() * 899)}`;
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
            const reason = msg.message || "账号登录态已失效";
            toast.error(reason);
            useConn.getState().clearAuth();
            useUi.getState().openLogin(reason);
            return;
          }
          case "permission_denied":
            toast.warning("权限提示：" + (msg.message || "当前角色无权执行该操作"));
            return;
          case "lock_conflict":
            toast.warning("节点锁定提示：" + (msg.message || "该节点正被协作者锁定"));
            return;
          case "version_conflict": {
            if (msg.node && msg.node.id) {
              setCollabRoom((prev) =>
                prev
                  ? {
                      ...prev,
                      lamport: msg.lamport ?? prev.lamport,
                      nodes: { ...prev.nodes, [msg.node.id]: msg.node },
                    }
                  : prev
              );
            }
            return;
          }
          case "room_init": {
            setSelf(msg.self || null);
            const nextRoom: RoomState | null = msg.state || null;
            setCollabRoom(nextRoom);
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
              setCollabRoom(msg.state);
              toast.info(`画布已同步快照：${msg.title || msg.snapshotId || ""}`);
            }
            return;
          }
          case "presence_sync":
            setPeers(msg.peers || []);
            return;
          case "node_updated": {
            if (!msg.node) return;
            const updatedNode: CanvasNode = msg.node;
            setCollabRoom((prev) =>
              prev
                ? {
                    ...prev,
                    lamport: msg.lamport ?? prev.lamport,
                    nodes: { ...prev.nodes, [updatedNode.id]: updatedNode },
                  }
                : prev
            );
            if (msg.subEvent === "generation_completed") {
              toast.success(`节点「${updatedNode.title}」已生成完成`);
              const cap: "image" | "video" | "text" | "audio" =
                updatedNode.kind === "video" || /\.(mp4|webm)(\?|$)/i.test(updatedNode.mediaUrl || "")
                  ? "video"
                  : updatedNode.kind === "audio"
                    ? "audio"
                    : updatedNode.mediaUrl
                      ? "image"
                      : "text";
              recordHistoryItem({
                kind: cap,
                nodeKind: (updatedNode.kind as NodeKind) || "image",
                title: updatedNode.title,
                prompt: updatedNode.prompt,
                mediaUrl: updatedNode.mediaUrl,
                textContent: updatedNode.textContent,
                model: updatedNode.producedModel || updatedNode.selectedModel,
                canvasId: activeRoomIdRef.current,
                canvasName: roomRef.current?.name || "协作画布",
              });
              useSession.getState().refreshMembership().catch(() => {});
            } else if (msg.subEvent === "generation_failed") {
              toast.warning(`节点「${updatedNode.title}」生成未完成：${msg.error || "请检查后台渠道配置"}`);
              useSession.getState().refreshMembership().catch(() => {});
            }
            return;
          }
          case "node_deleted": {
            const delId = String(msg.nodeId || "");
            if (!delId) return;
            setCollabRoom((prev) => {
              if (!prev) return prev;
              const nextNodes = { ...prev.nodes };
              delete nextNodes[delId];
              const nextEdges: Record<string, CanvasEdge> = {};
              for (const [eid, edge] of Object.entries(prev.edges || {})) {
                if (edge.fromId !== delId && edge.toId !== delId) nextEdges[eid] = edge;
              }
              return { ...prev, nodes: nextNodes, edges: nextEdges };
            });
            return;
          }
          case "edge_added": {
            if (!msg.edge) return;
            setCollabRoom((prev) =>
              prev ? { ...prev, edges: { ...prev.edges, [msg.edge.id]: msg.edge } } : prev
            );
            return;
          }
          case "edge_deleted": {
            const eid = String(msg.edgeId || "");
            if (!eid) return;
            setCollabRoom((prev) => {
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
            setCollabRoom((prev) =>
              prev
                ? { ...prev, comments: { ...(prev.comments || {}), [msg.comment.id]: msg.comment } }
                : prev
            );
            return;
          }
          case "media_info_toggled": {
            const vis = Boolean(msg.mediaInfoVisible);
            setCollabRoom((prev) => (prev ? { ...prev, mediaInfoVisible: vis } : prev));
            return;
          }
          default:
            return;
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

    reconnectAttemptRef.current = 0;
    connect();

    return () => {
      disposed = true;
      closeCurrentSocket();
    };
  }, [storageMode, metaLoaded, activeRoomId, recordHistoryItem]);

  // ================================================================ 视图缩放与定位
  const zoomIn = useCallback(() => {
    setView((v) => ({ ...v, zoom: Math.min(ZOOM_MAX, +(v.zoom + 0.15).toFixed(2)) }));
  }, []);

  const zoomOut = useCallback(() => {
    setView((v) => ({ ...v, zoom: Math.max(ZOOM_MIN, +(v.zoom - 0.15).toFixed(2)) }));
  }, []);

  const zoomReset = useCallback(() => {
    setView({ x: 48, y: 56, zoom: 1 });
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
      maxY = Math.max(maxY, n.y + DEFAULT_NODE_H + 64);
    }
    const padX = 88;
    const padY = 96;
    const bw = Math.max(160, maxX - minX);
    const bh = Math.max(160, maxY - minY);
    const zoom = Math.min(
      1.12,
      Math.max(ZOOM_MIN, Math.min((width - padX * 2) / bw, (height - padY * 2) / bh))
    );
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
      toast.info(`已跟随 ${p.displayName} 的画布视角`);
    },
    [panToWorldPoint]
  );

  // ================================================================ 个人画布管理 CRUD
  const createPersonalCanvas = useCallback(
    (name = "未命名花花画布", openImmediately = true): string => {
      const now = new Date().toISOString();
      const id = `canvas_${Date.now()}_${Math.floor(100 + Math.random() * 899)}`;
      const fresh: RoomState = {
        id,
        name: name.trim() || "未命名花花画布",
        lamport: 1,
        mediaInfoVisible: true,
        createdAt: now,
        updatedAt: now,
        nodes: {},
        edges: {},
        comments: {},
      };
      setPersonalCanvases((prev) => [fresh, ...prev]);
      setActivePersonalId(id);
      if (storageModeRef.current !== "personal") {
        setStorageMode("personal");
      }
      clearUndoHistory();
      setSelectedNodeId("");
      setSelectedNodeIds(new Set());
      if (openImmediately) {
        setSection("canvas");
        setCanvasSubView("editor");
        setView(DEFAULT_VIEW);
      }
      return id;
    },
    [clearUndoHistory, setStorageMode]
  );

  const openPersonalCanvas = useCallback(
    (canvasId: string) => {
      if (storageModeRef.current !== "personal") {
        setStorageMode("personal");
      }
      setActivePersonalId(canvasId);
      clearUndoHistory();
      const target = personalCanvases.find((c) => c.id === canvasId);
      const firstNodeId = Object.keys(target?.nodes || {})[0] || "";
      setSelectedNodeId(firstNodeId);
      setSelectedNodeIds(firstNodeId ? new Set([firstNodeId]) : new Set());
      setSection("canvas");
      setCanvasSubView("editor");
      window.setTimeout(() => fitView(), 80);
    },
    [clearUndoHistory, fitView, personalCanvases, setStorageMode]
  );

  const duplicatePersonalCanvas = useCallback((canvasId: string) => {
    setPersonalCanvases((prev) => {
      const src = prev.find((c) => c.id === canvasId);
      if (!src) return prev;
      const now = new Date().toISOString();
      const copy: RoomState = JSON.parse(JSON.stringify(src));
      copy.id = `canvas_${Date.now()}_${Math.floor(100 + Math.random() * 899)}`;
      copy.name = `${src.name} (副本)`;
      copy.createdAt = now;
      copy.updatedAt = now;
      toast.success(`已复制画布「${copy.name}」`);
      return [copy, ...prev];
    });
  }, []);

  const deletePersonalCanvas = useCallback(
    (canvasId: string) => {
      setPersonalCanvases((prev) => {
        const remaining = prev.filter((c) => c.id !== canvasId);
        if (remaining.length === 0) {
          const blank: RoomState = {
            id: `canvas_${Date.now()}`,
            name: "新建空白画布",
            lamport: 1,
            mediaInfoVisible: true,
            createdAt: new Date().toISOString(),
            updatedAt: new Date().toISOString(),
            nodes: {},
            edges: {},
            comments: {},
          };
          setActivePersonalId(blank.id);
          return [blank];
        }
        if (activePersonalIdRef.current === canvasId) {
          setActivePersonalId(remaining[0].id);
        }
        return remaining;
      });
      toast.info("已删除画布");
    },
    []
  );

  const renameActiveCanvas = useCallback(
    (nextName: string, targetPersonalId?: string) => {
      const clean = nextName.trim();
      if (!clean) return;
      if (targetPersonalId || storageModeRef.current === "personal") {
        const cid = targetPersonalId || activePersonalIdRef.current;
        setPersonalCanvases((prev) =>
          prev.map((c) => (c.id === cid ? { ...c, name: clean, updatedAt: new Date().toISOString() } : c))
        );
      } else if (collabRoom) {
        setCollabRoom((prev) => (prev ? { ...prev, name: clean } : prev));
      }
    },
    [collabRoom]
  );

  const switchCollabRoom = useCallback(
    (roomId: string, openEditor = true) => {
      if (!roomId) return;
      if (storageModeRef.current !== "collab") {
        setStorageMode("collab");
      }
      if (roomId !== activeRoomIdRef.current) {
        clearUndoHistory();
        setSelectedNodeId("");
        setSelectedNodeIds(new Set());
        setActiveRoomId(roomId);
      }
      if (openEditor) {
        setSection("canvas");
        setCanvasSubView("editor");
      }
    },
    [clearUndoHistory, setStorageMode]
  );

  // ================================================================ 节点、连线、复制、排布操作
  const setTool = useCallback((next: CanvasTool) => {
    if (next === "comment" && storageModeRef.current === "collab" && !roleCanComment(selfRef.current?.role)) {
      toast.warning("当前只读身份不可添加批注");
      return;
    }
    setToolState(next);
  }, []);

  const sendAwareness = useCallback(
    (cursorX: number, cursorY: number) => {
      if (storageModeRef.current !== "collab") return;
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

  const addNodeOfKind = useCallback(
    (kind: NodeKind, overrides?: Partial<CanvasNode>): string => {
      if (!canEdit) {
        toast.warning("当前角色权限不可新增节点");
        return "";
      }
      if (storageModeRef.current === "collab" && (!wsRef.current || wsRef.current.readyState !== WebSocket.OPEN)) {
        toast.warning("协作房间连接尚未就绪，已为您准备重试");
        return "";
      }
      pushUndoSnapshot();
      const meta = kindMeta(kind);
      const suffix = Math.floor(100 + Math.random() * 899);
      const id = overrides?.id || `node_${kind}_${Date.now().toString(36)}_${suffix}`;
      const { width, height } = stageSizeRef.current;
      const curView = viewRef.current;
      const rawX =
        overrides?.x ??
        Math.max(48, Math.round((width * 0.44 - curView.x) / curView.zoom + (Math.random() * 64 - 32)));
      const rawY =
        overrides?.y ??
        Math.max(56, Math.round((height * 0.42 - curView.y) / curView.zoom + (Math.random() * 64 - 32)));

      const node: CanvasNode = {
        id,
        kind,
        title: overrides?.title || `${meta.defaultTitle} #${suffix}`,
        prompt: overrides?.prompt ?? meta.defaultPrompt,
        selectedModel: overrides?.selectedModel || meta.defaultModel,
        producedModel: overrides?.producedModel || "",
        x: snapCoord(rawX, gridSnapRef.current),
        y: snapCoord(rawY, gridSnapRef.current),
        status: overrides?.status || "idle",
        mediaUrl: overrides?.mediaUrl || "",
        textContent: overrides?.textContent || "",
        storyboard:
          overrides?.storyboard ??
          (kind === "image" || kind === "video" || kind === "storyboard" ? { ...DEFAULT_STORYBOARD } : null),
        combatSpec: overrides?.combatSpec ?? (kind === "combat" ? { ...DEFAULT_COMBAT_SPEC } : null),
        audioSpec:
          overrides?.audioSpec ??
          (kind === "audio" ? { sourceType: "tts", emotion: "自然叙事", speed: 1.0 } : null),
        assetId: overrides?.assetId,
      };

      setSelectedNodeId(id);
      setSelectedNodeIds(new Set([id]));

      if (storageModeRef.current === "personal") {
        mutateActivePersonalRoom((r) => ({
          ...r,
          nodes: { ...r.nodes, [id]: node },
        }));
      } else {
        sendWs({ type: "node_upsert", node });
      }
      return id;
    },
    [canEdit, mutateActivePersonalRoom, pushUndoSnapshot, sendWs]
  );

  const updateNodesLocalPositions = useCallback(
    (updates: Array<{ id: string; x: number; y: number }>) => {
      if (updates.length === 0) return;
      const setter = storageModeRef.current === "personal" ? null : setCollabRoom;
      if (storageModeRef.current === "personal") {
        mutateActivePersonalRoom((prev) => {
          const nextNodes = { ...prev.nodes };
          let changed = false;
          for (const u of updates) {
            const existing = nextNodes[u.id];
            const sx = snapCoord(u.x, gridSnapRef.current);
            const sy = snapCoord(u.y, gridSnapRef.current);
            if (existing && (existing.x !== sx || existing.y !== sy)) {
              nextNodes[u.id] = { ...existing, x: sx, y: sy };
              changed = true;
            }
          }
          return changed ? { ...prev, nodes: nextNodes } : prev;
        });
      } else if (setter) {
        setter((prev) => {
          if (!prev) return prev;
          const nextNodes = { ...prev.nodes };
          let changed = false;
          for (const u of updates) {
            const existing = nextNodes[u.id];
            const sx = snapCoord(u.x, gridSnapRef.current);
            const sy = snapCoord(u.y, gridSnapRef.current);
            if (existing && (existing.x !== sx || existing.y !== sy)) {
              nextNodes[u.id] = { ...existing, x: sx, y: sy };
              changed = true;
            }
          }
          return changed ? { ...prev, nodes: nextNodes } : prev;
        });
      }
    },
    [mutateActivePersonalRoom]
  );

  const sendNodeMove = useCallback(
    (nodeId: string, x: number, y: number) => {
      const sx = snapCoord(x, gridSnapRef.current);
      const sy = snapCoord(y, gridSnapRef.current);
      if (storageModeRef.current === "collab") {
        sendWs({ type: "node_move", nodeId, x: sx, y: sy });
      }
    },
    [sendWs]
  );

  const toggleNodeLock = useCallback(
    (node: CanvasNode) => {
      if (!canEdit) return;
      if (storageModeRef.current === "personal") {
        mutateActivePersonalRoom((r) => ({
          ...r,
          nodes: {
            ...r.nodes,
            [node.id]: {
              ...node,
              lockedBy: node.lockedBy ? "" : "本机锁定",
            },
          },
        }));
        return;
      }
      const isLocked = Boolean(node.lockedBy);
      const isOwner = selfRef.current?.role === "owner";
      if (isLocked) {
        sendWs({ type: "node_unlock", nodeId: node.id, force: Boolean(isOwner) });
      } else {
        sendWs({ type: "node_lock", nodeId: node.id });
      }
    },
    [canEdit, mutateActivePersonalRoom, sendWs]
  );

  const patchNode = useCallback(
    (nodeId: string, fields: NodePatchFields, silent = false) => {
      const curRoom = roomRef.current;
      const target = curRoom?.nodes?.[nodeId];
      if (!curRoom || !target || !canEdit) return;
      pushUndoSnapshot();

      if (storageModeRef.current === "personal") {
        mutateActivePersonalRoom((r) => ({
          ...r,
          nodes: {
            ...r.nodes,
            [nodeId]: {
              ...r.nodes[nodeId],
              ...fields,
            },
          },
        }));
        if (!silent) toast.success("已更新节点设置");
        return;
      }

      const baseLamport = Number(target.lamport || curRoom.lamport || 0);
      setCollabRoom((prev) =>
        prev && prev.nodes[nodeId]
          ? {
              ...prev,
              nodes: { ...prev.nodes, [nodeId]: { ...prev.nodes[nodeId], ...fields } },
            }
          : prev
      );
      const ok = sendWs({ type: "node_patch", nodeId, fields, baseLamport });
      if (ok && !silent) {
        toast.success("已同步节点更新");
      }
    },
    [canEdit, mutateActivePersonalRoom, pushUndoSnapshot, sendWs]
  );

  const deleteNode = useCallback(
    (nodeId: string) => {
      if (!canEdit || !nodeId) return;
      pushUndoSnapshot();
      if (storageModeRef.current === "personal") {
        mutateActivePersonalRoom((prev) => {
          const nextNodes = { ...prev.nodes };
          delete nextNodes[nodeId];
          const nextEdges: Record<string, CanvasEdge> = {};
          for (const [eid, e] of Object.entries(prev.edges || {})) {
            if (e.fromId !== nodeId && e.toId !== nodeId) nextEdges[eid] = e;
          }
          return { ...prev, nodes: nextNodes, edges: nextEdges };
        });
        setSelectedNodeIds((prev) => {
          const next = new Set(prev);
          next.delete(nodeId);
          return next;
        });
        setSelectedNodeId((cur) => (cur === nodeId ? "" : cur));
        return;
      }
      sendWs({ type: "node_delete", nodeId });
    },
    [canEdit, mutateActivePersonalRoom, pushUndoSnapshot, sendWs]
  );

  const deleteSelectedNodes = useCallback(() => {
    if (!canEdit) return;
    const ids = Array.from(selectedNodeIdsRef.current);
    const targets = ids.length > 0 ? ids : selectedNodeIdRef.current ? [selectedNodeIdRef.current] : [];
    if (targets.length === 0) return;
    pushUndoSnapshot();

    if (storageModeRef.current === "personal") {
      const delSet = new Set(targets);
      mutateActivePersonalRoom((prev) => {
        const nextNodes = { ...prev.nodes };
        for (const id of delSet) delete nextNodes[id];
        const nextEdges: Record<string, CanvasEdge> = {};
        for (const [eid, e] of Object.entries(prev.edges || {})) {
          if (!delSet.has(e.fromId) && !delSet.has(e.toId)) nextEdges[eid] = e;
        }
        return { ...prev, nodes: nextNodes, edges: nextEdges };
      });
    } else {
      for (const id of targets) {
        sendWs({ type: "node_delete", nodeId: id });
      }
    }
    setSelectedNodeId("");
    setSelectedNodeIds(new Set());
    toast.info(`已删除 ${targets.length} 个节点`);
  }, [canEdit, mutateActivePersonalRoom, pushUndoSnapshot, sendWs]);

  const duplicateSelectedNodes = useCallback(
    (explicitNodeId?: string) => {
      const curRoom = roomRef.current;
      if (!curRoom || !canEdit) return;
      const pickedIds = explicitNodeId
        ? [explicitNodeId]
        : selectedNodeIdsRef.current.size > 0
          ? Array.from(selectedNodeIdsRef.current)
          : selectedNodeIdRef.current
            ? [selectedNodeIdRef.current]
            : [];
      if (pickedIds.length === 0) return;

      pushUndoSnapshot();
      const idMap = new Map<string, string>();
      const newNodes: CanvasNode[] = [];
      for (const oldId of pickedIds) {
        const src = curRoom.nodes[oldId];
        if (!src) continue;
        const newId = `node_${src.kind}_${Date.now().toString(36)}_${Math.floor(100 + Math.random() * 899)}`;
        idMap.set(oldId, newId);
        const cloned: CanvasNode = JSON.parse(JSON.stringify(src));
        cloned.id = newId;
        cloned.title = `${src.title} (副本)`;
        cloned.x = snapCoord(src.x + 40, gridSnapRef.current);
        cloned.y = snapCoord(src.y + 40, gridSnapRef.current);
        cloned.lockedBy = "";
        cloned.activeTaskId = "";
        if (cloned.status === "generating") cloned.status = "idle";
        newNodes.push(cloned);
      }

      const newEdges: CanvasEdge[] = [];
      for (const e of Object.values(curRoom.edges || {})) {
        if (idMap.has(e.fromId) && idMap.has(e.toId)) {
          newEdges.push({
            id: `edge_${Date.now().toString(36)}_${Math.floor(100 + Math.random() * 899)}`,
            fromId: idMap.get(e.fromId)!,
            toId: idMap.get(e.toId)!,
          });
        }
      }

      if (storageModeRef.current === "personal") {
        mutateActivePersonalRoom((prev) => {
          const nextNodes = { ...prev.nodes };
          const nextEdges = { ...prev.edges };
          for (const n of newNodes) nextNodes[n.id] = n;
          for (const e of newEdges) nextEdges[e.id] = e;
          return { ...prev, nodes: nextNodes, edges: nextEdges };
        });
      } else {
        for (const n of newNodes) sendWs({ type: "node_upsert", node: n });
        for (const e of newEdges) sendWs({ type: "edge_add", fromId: e.fromId, toId: e.toId });
      }

      const newIds = newNodes.map((n) => n.id);
      if (newIds.length > 0) {
        setSelectedNodeId(newIds[0]);
        setSelectedNodeIds(new Set(newIds));
        toast.success(`已复制 ${newIds.length} 个节点`);
      }
    },
    [canEdit, mutateActivePersonalRoom, pushUndoSnapshot, sendWs]
  );

  // 自动拓扑排布节点（按依赖层级从左至右整齐对齐）
  const autoArrangeNodes = useCallback(() => {
    const curRoom = roomRef.current;
    if (!curRoom || !canEdit) return;
    const nodes = Object.values(curRoom.nodes || {});
    if (nodes.length === 0) return;

    pushUndoSnapshot();
    const edges = Object.values(curRoom.edges || {});
    const inDeg = new Map<string, number>();
    const adj = new Map<string, string[]>();
    for (const n of nodes) {
      inDeg.set(n.id, 0);
      adj.set(n.id, []);
    }
    for (const e of edges) {
      if (inDeg.has(e.toId) && adj.has(e.fromId)) {
        inDeg.set(e.toId, (inDeg.get(e.toId) || 0) + 1);
        adj.get(e.fromId)!.push(e.toId);
      }
    }

    const layer = new Map<string, number>();
    const queue: string[] = [];
    for (const n of nodes) {
      if ((inDeg.get(n.id) || 0) === 0) {
        layer.set(n.id, 0);
        queue.push(n.id);
      }
    }
    while (queue.length > 0) {
      const u = queue.shift()!;
      const lu = layer.get(u) || 0;
      for (const v of adj.get(u) || []) {
        layer.set(v, Math.max(layer.get(v) || 0, lu + 1));
        const nextDeg = (inDeg.get(v) || 1) - 1;
        inDeg.set(v, nextDeg);
        if (nextDeg === 0) queue.push(v);
      }
    }
    for (const n of nodes) {
      if (!layer.has(n.id)) layer.set(n.id, 0);
    }

    const columns = new Map<number, CanvasNode[]>();
    for (const n of nodes) {
      const col = layer.get(n.id) || 0;
      if (!columns.has(col)) columns.set(col, []);
      columns.get(col)!.push(n);
    }

    const updates: Array<{ id: string; x: number; y: number }> = [];
    const sortedCols = Array.from(columns.keys()).sort((a, b) => a - b);
    sortedCols.forEach((colIdx, visualCol) => {
      const colNodes = columns.get(colIdx)!.sort((a, b) => a.y - b.y);
      colNodes.forEach((n, rowIdx) => {
        updates.push({
          id: n.id,
          x: snapCoord(72 + visualCol * 352, true),
          y: snapCoord(72 + rowIdx * 236, true),
        });
      });
    });

    updateNodesLocalPositions(updates);
    if (storageModeRef.current === "collab") {
      for (const u of updates) sendNodeMove(u.id, u.x, u.y);
    }
    window.setTimeout(() => fitView(), 60);
    toast.success("已按工作流层级自动整理节点布局");
  }, [canEdit, fitView, pushUndoSnapshot, sendNodeMove, updateNodesLocalPositions]);

  const addEdge = useCallback(
    (fromId: string, toId: string) => {
      if (!fromId || !toId || fromId === toId) return;
      if (!canEdit) {
        toast.warning("当前角色不可新增连线");
        return;
      }
      const curEdges = Object.values(roomRef.current?.edges || {});
      if (curEdges.some((e) => e.fromId === fromId && e.toId === toId)) return;

      pushUndoSnapshot();
      if (storageModeRef.current === "personal") {
        const eid = `edge_${Date.now().toString(36)}_${Math.floor(100 + Math.random() * 899)}`;
        mutateActivePersonalRoom((prev) => ({
          ...prev,
          edges: {
            ...prev.edges,
            [eid]: { id: eid, fromId, toId },
          },
        }));
        return;
      }
      sendWs({ type: "edge_add", fromId, toId });
    },
    [canEdit, mutateActivePersonalRoom, pushUndoSnapshot, sendWs]
  );

  const deleteEdge = useCallback(
    (edgeId: string) => {
      if (!canEdit) return;
      pushUndoSnapshot();
      if (storageModeRef.current === "personal") {
        mutateActivePersonalRoom((prev) => {
          const nextEdges = { ...prev.edges };
          delete nextEdges[edgeId];
          return { ...prev, edges: nextEdges };
        });
        toast.info("已断开节点连线");
        return;
      }
      if (sendWs({ type: "edge_delete", edgeId })) {
        toast.info("已断开节点连线");
      }
    },
    [canEdit, mutateActivePersonalRoom, pushUndoSnapshot, sendWs]
  );

  const addComment = useCallback(
    (x: number, y: number, content: string) => {
      const trimmed = content.trim();
      if (!trimmed) {
        toast.warning("请输入批注内容");
        return false;
      }
      if (storageModeRef.current === "personal") {
        const cid = `cmt_${Date.now().toString(36)}`;
        const connUser = useConn.getState().user;
        const comment: CanvasComment = {
          id: cid,
          x,
          y,
          content: trimmed,
          authorName: connUser?.displayName || connUser?.username || "创作者",
          color: "#D97706",
          resolved: false,
        };
        mutateActivePersonalRoom((prev) => ({
          ...prev,
          comments: { ...(prev.comments || {}), [cid]: comment },
        }));
        setToolState("select");
        return true;
      }
      sendWs({ type: "comment_add", x, y, content: trimmed });
      setToolState("select");
      return true;
    },
    [mutateActivePersonalRoom, sendWs]
  );

  const toggleCommentResolved = useCallback(
    (commentId: string) => {
      if (!canComment) return;
      const comment = roomRef.current?.comments?.[commentId];
      if (!comment) return;
      if (storageModeRef.current === "personal") {
        mutateActivePersonalRoom((prev) => ({
          ...prev,
          comments: {
            ...(prev.comments || {}),
            [commentId]: { ...comment, resolved: !comment.resolved },
          },
        }));
        return;
      }
      sendWs({ type: "comment_resolve", commentId, resolved: !comment.resolved });
    },
    [canComment, mutateActivePersonalRoom, sendWs]
  );

  const toggleMediaInfo = useCallback(
    (visible: boolean) => {
      if (storageModeRef.current === "personal") {
        mutateActivePersonalRoom((prev) => ({ ...prev, mediaInfoVisible: visible }));
        return;
      }
      setCollabRoom((prev) => (prev ? { ...prev, mediaInfoVisible: visible } : prev));
      if (canEdit) sendWs({ type: "media_info_toggle", visible });
    },
    [canEdit, mutateActivePersonalRoom, sendWs]
  );

  // ================================================================ 真实节点生成引擎（自动聚合上游节点上下文）
  const updateLocalNodeFields = useCallback(
    (targetCanvasId: string, isPersonal: boolean, nodeId: string, patch: Partial<CanvasNode>) => {
      if (isPersonal) {
        setPersonalCanvases((prev) =>
          prev.map((c) =>
            c.id === targetCanvasId && c.nodes[nodeId]
              ? {
                  ...c,
                  updatedAt: new Date().toISOString(),
                  nodes: { ...c.nodes, [nodeId]: { ...c.nodes[nodeId], ...patch } },
                }
              : c
          )
        );
      } else {
        setCollabRoom((prev) =>
          prev && prev.nodes[nodeId]
            ? { ...prev, nodes: { ...prev.nodes, [nodeId]: { ...prev.nodes[nodeId], ...patch } } }
            : prev
        );
      }
    },
    []
  );

  const generateNode = useCallback(
    async (nodeId: string, fields?: NodePatchFields, explicitRoomSnapshot?: RoomState) => {
      const curRoom = explicitRoomSnapshot || roomRef.current;
      const target = curRoom?.nodes?.[nodeId];
      if (!curRoom || !target || !canEdit) return;

      const isPersonal = storageModeRef.current === "personal";
      const canvasId = curRoom.id;
      const canvasName = curRoom.name;

      const mergedNode: CanvasNode = {
        ...target,
        ...(fields || {}),
        storyboard: fields?.storyboard !== undefined ? fields.storyboard : target.storyboard,
        combatSpec: fields?.combatSpec !== undefined ? fields.combatSpec : target.combatSpec,
        audioSpec: fields?.audioSpec !== undefined ? fields.audioSpec : target.audioSpec,
      };

      // 先同步属性并设为 generating
      updateLocalNodeFields(canvasId, isPersonal, nodeId, {
        ...(fields || {}),
        status: "generating",
        progress: 18,
        lastError: "",
      });
      if (!isPersonal && fields) {
        const baseLamport = Number(target.lamport || curRoom.lamport || 0);
        sendWs({ type: "node_patch", nodeId, fields, baseLamport });
      }

      // 收集上游连线节点上下文（提示词、打戏强化词、参考图/首帧图）
      const upstreamEdges = Object.values(curRoom.edges || {}).filter((e) => e.toId === nodeId);
      const upstreamNodes = upstreamEdges
        .map((e) => curRoom.nodes[e.fromId])
        .filter((n): n is CanvasNode => Boolean(n));

      const upstreamTexts: string[] = [];
      const upstreamImageUrls: string[] = [];
      for (const up of upstreamNodes) {
        if (up.textContent && up.textContent.trim()) {
          upstreamTexts.push(up.textContent.trim());
        } else if ((up.kind === "script" || up.kind === "combat") && up.prompt?.trim()) {
          upstreamTexts.push(up.prompt.trim());
        } else if (up.kind === "character" && up.prompt?.trim()) {
          upstreamTexts.push(`【角色一致性锚点：${up.title}】${up.prompt.trim()}`);
        }
        if (up.mediaUrl && !/\.(mp4|webm|wav|mp3|ogg|m4a)(\?|$)/i.test(up.mediaUrl)) {
          upstreamImageUrls.push(up.mediaUrl);
        }
      }

      const finalPrompt = [mergedNode.prompt?.trim(), ...upstreamTexts].filter(Boolean).join("\n\n");

      // ---- 1. 打戏运镜强化节点 (combat)
      if (mergedNode.kind === "combat") {
        const cSpec = mergedNode.combatSpec || DEFAULT_COMBAT_SPEC;
        try {
          const res = await api.post<{
            combinedMarkdown?: string;
            segments?: Array<{ fullPrompt: string }>;
            matchedTechnique?: string;
          }>(
            "/api/v1/creation/combat-prompt",
            {
              storyText: finalPrompt || mergedNode.title,
              style: cSpec.actionStyle || "wuxia_sword",
              techniqueFile: "auto",
              visualStyle: "电影级高动态动作",
              durationMode: "按剧情自动拆分（每段≤15秒）",
              cameraPreset: cSpec.cameraMovement || "自动匹配运镜",
              rhythmPreset: cSpec.rhythm || "标准起承转合",
              environment: cSpec.environment || "电影光影场景",
              targetTotalSec: Math.max(6, Math.min(60, Number(cSpec.durationSec || 12))),
              maxSegmentSec: 15,
            },
            { skipAuthPrompt: true, skipLicensePrompt: true }
          );
          const enhancedText =
            res?.segments?.[0]?.fullPrompt ||
            res?.combinedMarkdown ||
            buildLocalCombatEnhancement(finalPrompt, cSpec);
          const modelLabel = res?.matchedTechnique
            ? `Seedance武学库 · ${res.matchedTechnique}`
            : "seedance-combat-2.0";
          updateLocalNodeFields(canvasId, isPersonal, nodeId, {
            status: "ready",
            progress: 100,
            textContent: enhancedText,
            producedModel: modelLabel,
          });
          if (!isPersonal) {
            sendWs({
              type: "node_patch",
              nodeId,
              fields: { prompt: mergedNode.prompt, textContent: enhancedText },
              baseLamport: Number(target.lamport || curRoom.lamport || 0),
            });
          }
          recordHistoryItem({
            kind: "text",
            nodeKind: "combat",
            title: mergedNode.title,
            prompt: mergedNode.prompt,
            textContent: enhancedText,
            model: modelLabel,
            canvasId,
            canvasName,
          });
          toast.success(`「${mergedNode.title}」已完成专业动作运镜强化`);
          return;
        } catch {
          const fallbackText = buildLocalCombatEnhancement(finalPrompt, cSpec);
          updateLocalNodeFields(canvasId, isPersonal, nodeId, {
            status: "ready",
            progress: 100,
            textContent: fallbackText,
            producedModel: "seedance-choreography-local",
          });
          recordHistoryItem({
            kind: "text",
            nodeKind: "combat",
            title: mergedNode.title,
            prompt: mergedNode.prompt,
            textContent: fallbackText,
            model: "seedance-choreography-local",
            canvasId,
            canvasName,
          });
          toast.success(`「${mergedNode.title}」已生成内置 Seedance 动作运镜提示词`);
          return;
        }
      }

      // ---- 2. 成片汇总节点 (assembly)
      if (mergedNode.kind === "assembly") {
        const candidates = (
          upstreamNodes.length > 0
            ? upstreamNodes
            : Object.values(curRoom.nodes || {}).filter((n) => n.id !== nodeId)
        ).sort((a, b) => a.x - b.x || a.y - b.y);
        const leadMedia = candidates.find((n) => Boolean(n.mediaUrl))?.mediaUrl || "";
        const lines = candidates.map((n, idx) => {
          const kLabel = kindMeta(n.kind).shortLabel;
          const dur = n.storyboard?.durationSec ? `${n.storyboard.durationSec}s` : "";
          const mediaTag = n.mediaUrl ? "✓ 已有媒体产物" : "待生成";
          return `镜头 ${String(idx + 1).padStart(2, "0")} [${kLabel}${dur ? ` · ${dur}` : ""}] ${n.title} — ${mediaTag}\n  ${(n.textContent || n.prompt || "").slice(0, 120)}`;
        });
        const summary =
          lines.length > 0
            ? `【花花画布成片镜头清单 · 共 ${candidates.length} 个关联节点】\n` + lines.join("\n")
            : "请将上游图像、视频或配音节点连线至本成片汇总节点，即可一键顺序预览或直达花花剪辑。";
        updateLocalNodeFields(canvasId, isPersonal, nodeId, {
          status: "ready",
          progress: 100,
          textContent: summary,
          mediaUrl: leadMedia || mergedNode.mediaUrl || "",
          producedModel: "huahua-shot-assembler",
        });
        toast.success(`已汇总 ${candidates.length} 个上游镜头节点`);
        return;
      }

      // ---- 3. 配音 / 音效节点 (audio) 优先调用花花原生 TTS 合成引擎，回退官方算力网关
      if (mergedNode.kind === "audio") {
        if (mergedNode.audioSpec?.sourceType === "library" && mergedNode.mediaUrl) {
          updateLocalNodeFields(canvasId, isPersonal, nodeId, {
            status: "ready",
            progress: 100,
            producedModel: "花花音乐音效库",
          });
          toast.success(`已绑定音轨「${mergedNode.title}」`);
          return;
        }
        try {
          const ttsRes = await api.post<{ records?: Array<{ audioUrl?: string; durationSec?: number; engineUsed?: string }> }>(
            "/api/v1/creation/tts/synthesize",
            {
              lines: [
                {
                  character: mergedNode.title || "旁白",
                  voiceId: mergedNode.audioSpec?.voiceId || "",
                  emotion: mergedNode.audioSpec?.emotion || "自然叙事",
                  speed: mergedNode.audioSpec?.speed || 1.0,
                  text: mergedNode.prompt?.trim() || upstreamTexts[0] || "你好，欢迎使用花花画布创作。",
                },
              ],
            },
            { skipLicensePrompt: true }
          );
          const rec = ttsRes?.records?.[0];
          if (rec?.audioUrl) {
            updateLocalNodeFields(canvasId, isPersonal, nodeId, {
              status: "ready",
              progress: 100,
              mediaUrl: rec.audioUrl,
              mediaMeta: { durationSec: rec.durationSec || 4 },
              producedModel: rec.engineUsed || "huahua-tts",
            });
            recordHistoryItem({
              kind: "audio",
              nodeKind: "audio",
              title: mergedNode.title,
              prompt: mergedNode.prompt,
              mediaUrl: rec.audioUrl,
              durationSec: rec.durationSec,
              model: rec.engineUsed || "huahua-tts",
              canvasId,
              canvasName,
            });
            toast.success(`配音节点「${mergedNode.title}」合成完成`);
            return;
          }
        } catch {
          /* 若本机 TTS 引擎未启动，继续走统一云端算力网关生成音频 */
        }
      }

      // ---- 4. 统一花花官方 AI 算力网关生成（支持图像 / 视频 / 剧本 / 角色 / 音频）
      const sbSpec = mergedNode.storyboard || DEFAULT_STORYBOARD;
      const refNodeUrl = (refId?: string) => {
        if (!refId) return "";
        const rn = curRoom.nodes[refId];
        return rn?.mediaUrl ? String(rn.mediaUrl).trim() : "";
      };
      const firstFrameUrl = refNodeUrl(sbSpec.firstFrameNodeId) || upstreamImageUrls[0] || "";
      const lastFrameUrl = refNodeUrl(sbSpec.lastFrameNodeId) || "";

      const payload: Record<string, any> = {
        roomId: isPersonal ? "" : curRoom.id,
        nodeId,
        kind: mapToBackendNodeKind(mergedNode.kind),
        title: mergedNode.title,
        prompt: finalPrompt || mergedNode.title,
        selectedModel: mergedNode.selectedModel || kindMeta(mergedNode.kind).defaultModel,
        channelId: mergedNode.selectedChannelId || "",
        aspectRatio: sbSpec.aspectRatio || "9:16",
        resolution: sbSpec.resolution || "1080P",
        duration: sbSpec.durationSec || 5,
        cameraMotion: sbSpec.cameraMotion || "推镜头",
        async: !isPersonal,
      };
      if (firstFrameUrl) payload.firstFrameUrl = firstFrameUrl;
      if (lastFrameUrl) payload.lastFrameUrl = lastFrameUrl;
      if (upstreamImageUrls.length > 0) payload.referenceImages = upstreamImageUrls;

      try {
        const res = await api<{ task?: any }>("/api/v1/yingce/tasks/generate", {
          method: "POST",
          body: payload,
        });
        const task = res?.task;

        if (!isPersonal) {
          toast.success(`已提交「${mergedNode.title}」生成任务，正在实时同步进度…`);
          useSession.getState().refreshMembership().catch(() => {});
          return;
        }

        // 本机个人画布：如果任务立即完成则直接写回；如果处于异步排队则轮询进度
        const applyCompletedTask = (t: any) => {
          const mediaUrl = t?.mediaUrl || t?.outputs?.[0]?.url || "";
          const textContent = t?.textContent || t?.outputs?.[0]?.text || "";
          const mediaMeta: MediaMeta | null = t?.mediaMeta || t?.outputs?.[0]?.mediaMeta || null;
          const producedModel = t?.producedModel || t?.selectedModel || payload.selectedModel;

          updateLocalNodeFields(canvasId, true, nodeId, {
            status: "ready",
            progress: 100,
            activeTaskId: "",
            mediaUrl: mediaUrl || mergedNode.mediaUrl,
            textContent: textContent || mergedNode.textContent,
            mediaMeta,
            producedModel,
            lastError: "",
          });

          const cap: "image" | "video" | "text" | "audio" =
            mergedNode.kind === "video" || /\.(mp4|webm)(\?|$)/i.test(mediaUrl)
              ? "video"
              : mergedNode.kind === "audio" || /\.(wav|mp3|ogg|m4a)(\?|$)/i.test(mediaUrl)
                ? "audio"
                : mediaUrl
                  ? "image"
                  : "text";

          recordHistoryItem({
            kind: cap,
            nodeKind: (mergedNode.kind as NodeKind) || "image",
            title: mergedNode.title,
            prompt: mergedNode.prompt,
            mediaUrl,
            textContent,
            model: producedModel,
            aspectRatio: sbSpec.aspectRatio,
            durationSec: sbSpec.durationSec,
            canvasId,
            canvasName,
          });
          toast.success(`节点「${mergedNode.title}」生成完成`);
          useSession.getState().refreshMembership().catch(() => {});
        };

        if (task && (task.status === "succeeded" || task.status === "completed" || task.mediaUrl || task.textContent)) {
          applyCompletedTask(task);
          return;
        }

        if (task?.id) {
          updateLocalNodeFields(canvasId, true, nodeId, {
            activeTaskId: task.id,
            progress: Number(task.progress || 28),
          });
          for (let i = 0; i < 60; i++) {
            await new Promise((r) => window.setTimeout(r, 1500));
            const poll = await api<{ task?: any }>(`/api/v1/yingce/tasks/${encodeURIComponent(task.id)}`, {
              skipAuthPrompt: true,
              skipLicensePrompt: true,
            });
            const pt = poll?.task;
            if (!pt) break;
            if (pt.status === "succeeded" || pt.status === "completed") {
              applyCompletedTask(pt);
              return;
            }
            if (pt.status === "failed" || pt.status === "canceled" || pt.status === "cancelled") {
              throw new Error(pt.error || "生成任务未完成");
            }
            updateLocalNodeFields(canvasId, true, nodeId, {
              progress: Math.min(95, Number(pt.progress || 35 + i * 5)),
            });
          }
        }
      } catch (e: any) {
        // 对于文本/剧本节点，尝试使用花花智能助手对话接口回退扩写
        if (mergedNode.kind === "script") {
          try {
            const chatRes = await api.post<{ reply?: string; message?: { content?: string } }>(
              "/api/v1/pet-agent/chat",
              {
                message: `请作为短剧漫剧导演，将以下创作想法扩写为画面感极强的分镜脚本与视觉提示词（直接输出正文）：\n${finalPrompt}`,
              },
              { skipAuthPrompt: true, skipLicensePrompt: true }
            );
            const replyText = chatRes?.reply || chatRes?.message?.content || "";
            if (replyText.trim()) {
              updateLocalNodeFields(canvasId, isPersonal, nodeId, {
                status: "ready",
                progress: 100,
                textContent: replyText.trim(),
                producedModel: "huahua-director-llm",
                lastError: "",
              });
              recordHistoryItem({
                kind: "text",
                nodeKind: "script",
                title: mergedNode.title,
                prompt: mergedNode.prompt,
                textContent: replyText.trim(),
                model: "huahua-director-llm",
                canvasId,
                canvasName,
              });
              toast.success(`剧本节点「${mergedNode.title}」已由花花导演助手扩写完成`);
              return;
            }
          } catch {
            /* ignore fallback error */
          }
        }

        const msg = errMsg(e);
        updateLocalNodeFields(canvasId, isPersonal, nodeId, {
          status: "failed",
          progress: 0,
          activeTaskId: "",
          lastError: msg,
        });
        toast.warning(`节点「${mergedNode.title}」暂未完成生成：${msg}`);
      }
    },
    [canEdit, recordHistoryItem, sendWs, updateLocalNodeFields]
  );

  const cancelTask = useCallback(
    async (taskId: string, nodeId?: string) => {
      try {
        await api(`/api/v1/yingce/tasks/${encodeURIComponent(taskId)}/cancel`, { method: "POST" });
        if (nodeId && roomRef.current) {
          updateLocalNodeFields(roomRef.current.id, storageModeRef.current === "personal", nodeId, {
            status: "idle",
            progress: 0,
            activeTaskId: "",
          });
        }
        toast.success("已取消该生成任务");
        await useSession.getState().refreshMembership().catch(() => {});
      } catch (e) {
        toast.error("取消任务失败：" + errMsg(e));
      }
    },
    [updateLocalNodeFields]
  );

  // ================================================================ 一键批量铺入节点与连线（服务于创作台 / 短剧分镜 / 技能库 / 资产库 / 历史复用）
  const spawnPipeline = useCallback(
    (input: SpawnPipelineInput) => {
      const { canvasTitle, createFreshCanvas, nodes, edges, autoRunNodeIds, openEditor = true } = input;
      if (nodes.length === 0) return;

      if (storageModeRef.current === "collab" && !createFreshCanvas) {
        pushUndoSnapshot();
        for (const n of nodes) sendWs({ type: "node_upsert", node: n });
        for (const e of edges) sendWs({ type: "edge_add", fromId: e.fromId, toId: e.toId });
        setSelectedNodeId(nodes[0].id);
        setSelectedNodeIds(new Set(nodes.map((n) => n.id)));
        if (openEditor) {
          setSection("canvas");
          setCanvasSubView("editor");
          window.setTimeout(() => fitView(), 120);
        }
        if (autoRunNodeIds?.length) {
          window.setTimeout(() => {
            for (const nid of autoRunNodeIds) {
              void generateNode(nid);
            }
          }, 260);
        }
        return;
      }

      // 本机个人画布模式（零延迟立即可见）
      if (storageModeRef.current !== "personal") {
        setStorageMode("personal");
      }

      const now = new Date().toISOString();
      let snapshotForRun: RoomState | null = null;

      if (createFreshCanvas) {
        const cid = `canvas_${Date.now()}_${Math.floor(100 + Math.random() * 899)}`;
        const nodesMap: Record<string, CanvasNode> = {};
        const edgesMap: Record<string, CanvasEdge> = {};
        for (const n of nodes) nodesMap[n.id] = n;
        for (const e of edges) edgesMap[e.id] = e;
        const fresh: RoomState = {
          id: cid,
          name: (canvasTitle || "花花创作新画布").trim(),
          lamport: 1,
          mediaInfoVisible: true,
          createdAt: now,
          updatedAt: now,
          nodes: nodesMap,
          edges: edgesMap,
          comments: {},
        };
        snapshotForRun = fresh;
        setPersonalCanvases((prev) => [fresh, ...prev]);
        setActivePersonalId(cid);
        clearUndoHistory();
      } else {
        pushUndoSnapshot();
        const cur = personalCanvases.find((c) => c.id === activePersonalIdRef.current) || personalCanvases[0];
        const existingNodes = Object.values(cur?.nodes || {});
        const baseYOffset =
          existingNodes.length > 0
            ? Math.max(...existingNodes.map((n) => n.y)) + 232 - Math.min(...nodes.map((n) => n.y))
            : 0;

        const nextNodes = { ...(cur?.nodes || {}) };
        const nextEdges = { ...(cur?.edges || {}) };
        for (const n of nodes) {
          nextNodes[n.id] = {
            ...n,
            y: snapCoord(n.y + Math.max(0, baseYOffset), gridSnapRef.current),
          };
        }
        for (const e of edges) nextEdges[e.id] = e;

        if (cur) {
          const updatedRoom: RoomState = {
            ...cur,
            lamport: (cur.lamport || 1) + 1,
            updatedAt: now,
            nodes: nextNodes,
            edges: nextEdges,
          };
          snapshotForRun = updatedRoom;
          setPersonalCanvases((prev) => prev.map((c) => (c.id === cur.id ? updatedRoom : c)));
        }
      }

      setSelectedNodeId(nodes[0].id);
      setSelectedNodeIds(new Set(nodes.map((n) => n.id)));

      if (openEditor) {
        setSection("canvas");
        setCanvasSubView("editor");
        window.setTimeout(() => fitView(), 90);
      }

      if (autoRunNodeIds?.length && snapshotForRun) {
        const snap = snapshotForRun;
        window.setTimeout(() => {
          for (const nid of autoRunNodeIds) {
            void generateNode(nid, undefined, snap);
          }
        }, 160);
      }
    },
    [
      clearUndoHistory,
      fitView,
      generateNode,
      personalCanvases,
      pushUndoSnapshot,
      sendWs,
      setStorageMode,
    ]
  );

  // ================================================================ JSON 导入 / 导出
  const exportCanvasJson = useCallback(async (explicitPersonalCanvas?: RoomState) => {
    const cur = explicitPersonalCanvas || roomRef.current;
    if (!cur) return;
    try {
      if (explicitPersonalCanvas || storageModeRef.current === "personal") {
        const bundle = {
          schemaVersion: CANVAS_SCHEMA,
          exportedAt: new Date().toISOString(),
          roomName: cur.name,
          mediaInfoVisible: Boolean(cur.mediaInfoVisible ?? true),
          nodes: cur.nodes || {},
          edges: cur.edges || {},
          comments: cur.comments || {},
        };
        const blob = new Blob([JSON.stringify(bundle, null, 2)], { type: "application/json" });
        saveBlob(blob, `${cur.name || cur.id}.huahua-canvas.json`);
        toast.success("已导出花花画布 JSON 工程文件");
        return;
      }
      const bundle = await api(`/api/v1/collab/rooms/${encodeURIComponent(cur.id)}/export`);
      const blob = new Blob([JSON.stringify(bundle, null, 2)], { type: "application/json" });
      saveBlob(blob, `${cur.name || cur.id}.huahua-canvas.json`);
      toast.success("已导出团队协作画布 JSON 工程文件");
    } catch (e) {
      toast.error(errMsg(e));
    }
  }, []);

  const importCanvasJson = useCallback(
    async (file: File, asNewPersonalCanvas = false) => {
      try {
        const text = await file.text();
        const parsed = JSON.parse(text);
        const importedNodes = parsed?.nodes || parsed?.room?.nodes || {};
        const importedEdges = parsed?.edges || parsed?.room?.edges || {};
        const importedComments = parsed?.comments || parsed?.room?.comments || {};
        const importedName =
          parsed?.roomName || parsed?.name || parsed?.room?.name || file.name.replace(/\.json$/i, "");

        if (asNewPersonalCanvas || storageModeRef.current === "personal") {
          const now = new Date().toISOString();
          if (asNewPersonalCanvas) {
            const cid = `canvas_${Date.now()}_${Math.floor(100 + Math.random() * 899)}`;
            const fresh: RoomState = {
              id: cid,
              name: importedName,
              lamport: 1,
              mediaInfoVisible: parsed?.mediaInfoVisible ?? true,
              createdAt: now,
              updatedAt: now,
              nodes: importedNodes,
              edges: importedEdges,
              comments: importedComments,
            };
            setPersonalCanvases((prev) => [fresh, ...prev]);
            setActivePersonalId(cid);
            setStorageMode("personal");
            setSection("canvas");
            setCanvasSubView("editor");
          } else {
            pushUndoSnapshot();
            mutateActivePersonalRoom((prev) => ({
              ...prev,
              name: importedName || prev.name,
              nodes: importedNodes,
              edges: importedEdges,
              comments: importedComments,
            }));
          }
          window.setTimeout(() => fitView(), 90);
          toast.success(`已导入画布「${importedName}」`);
          return;
        }

        const cur = roomRef.current;
        if (!cur || !canEdit) {
          toast.warning("当前角色无权覆盖导入协作房间");
          return;
        }
        pushUndoSnapshot();
        const res = await api(`/api/v1/collab/rooms/${encodeURIComponent(cur.id)}/import`, {
          method: "POST",
          body: parsed,
        });
        if (res?.room) setCollabRoom(res.room);
        window.setTimeout(() => fitView(), 90);
        toast.success("画布工程已导入并同步团队房间");
      } catch (e) {
        toast.error("导入 JSON 失败：" + errMsg(e));
      }
    },
    [canEdit, fitView, mutateActivePersonalRoom, pushUndoSnapshot, setStorageMode]
  );

  // ================================================================ 键盘快捷键（仅在自由画布编辑器激活时生效）
  useEffect(() => {
    if (!isActiveWin || section !== "canvas" || canvasSubView !== "editor") {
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
        void applyUndoRedo(true);
      } else if (mod && (key === "y" || (e.shiftKey && key === "z"))) {
        e.preventDefault();
        void applyUndoRedo(false);
      } else if (mod && key === "d") {
        e.preventDefault();
        duplicateSelectedNodes();
      } else if (e.key === "Delete" || e.key === "Backspace") {
        e.preventDefault();
        deleteSelectedNodes();
      } else if (e.key === "Escape") {
        setToolState((cur) => (cur !== "select" ? "select" : cur));
      }
    };
    const onKeyUp = (e: KeyboardEvent) => {
      if (e.code === "Space") setSpacePressed(false);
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
  }, [isActiveWin, section, canvasSubView, applyUndoRedo, duplicateSelectedNodes, deleteSelectedNodes]);

  const applyRestoredRoom = useCallback((restored: RoomState) => {
    setCollabRoom(restored);
  }, []);

  return {
    // Navigation & Workspace state
    section,
    setSection,
    railCollapsed,
    setRailCollapsed,
    storageMode,
    setStorageMode,
    canvasSubView,
    setCanvasSubView,
    gridSnap,
    setGridSnap,
    saveState,

    // Personal Canvases
    personalCanvases,
    activePersonalId,
    createPersonalCanvas,
    openPersonalCanvas,
    duplicatePersonalCanvas,
    deletePersonalCanvas,
    renameActiveCanvas,

    // Active Canvas / Collab Room
    activeRoomId,
    roomsList,
    room,
    self,
    peers,
    quota,
    gatewayMeta,
    metaLoaded,
    loadError,
    wsStatus,
    reconnectDelaySec,
    canEdit,
    canComment,

    // Stage Selection & View
    selectedNodeId,
    selectedNodeIds,
    view,
    tool,
    spacePressed,
    stageSize,
    modal,
    undoCount,
    redoCount,
    historyItems,

    // Setters
    setSelectedNodeId,
    setSelectedNodeIds,
    setView,
    setStageSize,
    setModal,

    // Actions
    loadMetadataAndRooms,
    switchCollabRoom,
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
    spawnPipeline,
    updateNodesLocalPositions,
    sendNodeMove,
    toggleNodeLock,
    patchNode,
    deleteNode,
    deleteSelectedNodes,
    duplicateSelectedNodes,
    autoArrangeNodes,
    generateNode,
    cancelTask,
    addEdge,
    deleteEdge,
    addComment,
    toggleCommentResolved,
    toggleMediaInfo,
    exportCanvasJson,
    importCanvasJson,
    recordHistoryItem,
    removeHistoryItem,
    applyRestoredRoom,
  };
}

export type CanvasController = ReturnType<typeof useCanvasController>;
