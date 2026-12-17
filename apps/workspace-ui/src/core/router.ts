import { create } from "zustand";
import { openDetachedTool } from "./desktop";

export type AppForm = "main" | "detached" | "standaloneChat" | "petAgentPopup" | "standaloneCanvas";

function readUrl() {
  const p = new URLSearchParams(location.search);
  const path = location.pathname || "/";
  const isCanvasPath = path === "/canvas" || path.startsWith("/canvas/");
  const isCanvasQuery =
    p.get("standaloneCanvas") === "1" ||
    p.get("standalone") === "canvas" ||
    p.get("yingceOnly") === "1" ||
    (p.get("detached") === "1" && (p.get("tool") === "yingce-collab-canvas" || p.get("tool") === "collab-canvas"));

  if (isCanvasPath || isCanvasQuery || ["yingce-collab-canvas", "collab-canvas"].includes(p.get("tool") || "")) {
    return { form: "main" as AppForm, toolId: "home", channelId: "", space: "", params: new URLSearchParams() };
  }
  let form: AppForm = "main";
  if (p.get("petAgentPopup") === "1") form = "petAgentPopup";
  else if (p.get("standaloneChat") === "1" || p.get("standalone") === "chat") form = "standaloneChat";
  else if (p.get("detached") === "1" && p.get("tool")) form = "detached";

  const toolId =
    form === "standaloneChat"
      ? "team-chat"
      : form === "petAgentPopup"
        ? "desktop-pet"
        : p.get("tool") || "home";
  return { form, toolId: ["drama-roughcut","codex-edit"].includes(toolId)?"huahua-edit":toolId, channelId: p.get("channelId") || "", space: p.get("space") || "", params: p };
}

function subFromParams(p: URLSearchParams): Record<string, string> {
  const out: Record<string, string> = {};
  p.forEach((v, k) => {
    if (
      k !== "tool" &&
      k !== "detached" &&
      k !== "standaloneChat" &&
      k !== "standaloneCanvas" &&
      k !== "yingceOnly" &&
      k !== "petAgentPopup" &&
      k !== "channelId" &&
      k !== "space"
    ) {
      out[k] = v;
    }
  });
  return out;
}

interface RouteStore {
  form: AppForm;
  /**
   * 当前「激活」的工具：
   * - 主工作台：最前面的窗口对应的工具；没有窗口时为 "home"
   * - 独立窗口：URL 中的工具
   */
  toolId: string;
  /** 工具内部子路由参数（如 ?tool=x&tab=y 中的 tab），由页面自行解释 */
  sub: Record<string, string>;
  initialChannelId: string;
  /** 启动时 URL 中的分类（?space=edit） */
  initialSpace: string;
  /** 打开工具：主工作台中以窗口打开 / 聚焦；navigate("home") 回到桌面首页 */
  navigate: (toolId: string, opts?: { replace?: boolean; sub?: Record<string, string> }) => void;
  setSub: (sub: Record<string, string>) => void;
}

const initial = readUrl();

type NavHandler = (toolId: string, opts: { sub?: Record<string, string> }) => void;
let mainNavHandler: NavHandler | null = null;
/** 由窗口管理器注册：主工作台中 navigate() 的实际行为 */
export function setMainNavHandler(fn: NavHandler) {
  mainNavHandler = fn;
}

type NavListener = (nextToolId: string, prevToolId: string) => void;
const navListeners = new Set<NavListener>();
/** 订阅激活工具变化 */
export function onNavigate(fn: NavListener): () => void {
  navListeners.add(fn);
  return () => navListeners.delete(fn);
}

export function syncUrl(toolId: string, sub: Record<string, string> = {}, extra: Record<string, string> = {}) {
  const { form } = useRoute.getState();
  const p = new URLSearchParams();
  if (form === "standaloneChat") {
    p.set("standaloneChat", "1");
  } else if (form === "standaloneCanvas") {
    if (!location.pathname.startsWith("/canvas")) {
      p.set("standaloneCanvas", "1");
    }
  } else {
    if (toolId && toolId !== "home") p.set("tool", toolId);
    if (form === "detached") p.set("detached", "1");
  }
  for (const [k, v] of Object.entries(extra)) if (v) p.set(k, v);
  for (const [k, v] of Object.entries(sub)) if (v) p.set(k, v);
  const s = p.toString();
  try {
    history.replaceState(null, "", location.pathname + (s ? "?" + s : ""));
  } catch {
    /* ignore */
  }
}

export const useRoute = create<RouteStore>((set, get) => ({
  form: initial.form,
  toolId: initial.toolId,
  sub: subFromParams(initial.params),
  initialChannelId: initial.channelId,
  initialSpace: initial.space,
  navigate: (toolId, opts = {}) => {
    if (toolId === "yingce-collab-canvas" || toolId === "collab-canvas") return;
    const { form, toolId: prevToolId } = get();
    if (opts.sub) set({ sub: opts.sub });
    else if (toolId !== prevToolId) set({ sub: {} });
    if (form === "main" && mainNavHandler) {
      mainNavHandler(toolId, opts);
      return;
    }
    if ((form === "detached" || form === "standaloneCanvas") && toolId !== prevToolId) {
      // 独立窗口或独立版花花画布中跳转到其他工具：交给桌面壳 / 新窗口打开（携带子参数如 tab=team）
      openDetachedTool(toolId, toolId, opts.sub);
      return;
    }
    setActiveTool(toolId);
  },
  setSub: (sub) => {
    set({ sub });
    syncUrl(get().toolId, sub);
  },
}));

/** 内部：更新激活工具并通知监听者（窗口管理器调用） */
export function setActiveTool(toolId: string) {
  const prev = useRoute.getState().toolId;
  if (prev === toolId) return;
  useRoute.setState({ toolId });
  navListeners.forEach((fn) => fn(toolId, prev));
}

/** 便捷导航函数（非 React 环境可用） */
export function navigate(toolId: string, opts?: { replace?: boolean; sub?: Record<string, string> }) {
  useRoute.getState().navigate(toolId, opts);
}
