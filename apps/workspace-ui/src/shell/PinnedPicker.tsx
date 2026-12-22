import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type CSSProperties } from "react";
import { createPortal } from "react-dom";
import { Check, Plus, RotateCcw, Star } from "lucide-react";
import { api } from "@/core/api";
import { clsx } from "@/core/format";
import { usePrefs } from "@/core/prefs";
import { SPACES, TOOL_DEF_MAP, type ResolvedTool, type SpaceId } from "@/registry/tools";
import { Badge, Button, Dialog, MenuList, Popover, SearchInput, toast, type MenuItemDef } from "@/ui";
import { useConn } from "@/core/conn";
import { useVisibleTools } from "./useTools";

const EMPTY_DEFAULT_PINS_MIGRATION_KEY = "huahua_v65_empty_default_pins";
const LEGACY_AUTO_SEEDED_PIN_SET = new Set([
  "codex-edit",
  "huahua-edit",
  "series-workflow",
  "831-episode-download",
  "yingce-collab-canvas",
  "tts-studio",
  "audio-library",
]);

function isLegacyAutoSeededPins(ids: string[]): boolean {
  if (ids.length !== 6) return false;
  return ids.every((id) => LEGACY_AUTO_SEEDED_PIN_SET.has(id));
}

export function clearAllPinnedTools() {
  const cur = [...usePrefs.getState().pinned];
  if (cur.length > 0) {
    for (const id of cur) {
      usePrefs.getState().togglePinned(id);
    }
  } else if (!usePrefs.getState().pinnedTouched) {
    // Force pinnedTouched=true while keeping pinned=[]
    usePrefs.getState().togglePinned("huahua-edit");
    usePrefs.getState().togglePinned("huahua-edit");
  }
}

/** 迁移旧版默认常用 ID：v6.5 起未手动添加过常用工具时默认为空 []，彻底隐藏空「我的常用」区块 */
export function migrateLegacyPinnedTools() {
  if (typeof window !== "undefined") {
    try {
      const migrated = window.localStorage.getItem(EMPTY_DEFAULT_PINS_MIGRATION_KEY) === "1";
      const st = usePrefs.getState();
      if (!migrated) {
        window.localStorage.setItem(EMPTY_DEFAULT_PINS_MIGRATION_KEY, "1");
        if (!st.pinnedTouched || isLegacyAutoSeededPins(st.pinned)) {
          clearAllPinnedTools();
          return;
        }
      } else if (!st.pinnedTouched && st.pinned.length > 0) {
        clearAllPinnedTools();
        return;
      }
    } catch {
      /* ignore storage errors */
    }
  }

  const state = usePrefs.getState();
  const cur = state.pinned;
  const aliases = cur.filter(id=>id==="codex-edit"||id==="drama-roughcut");
  const needsCodexMigrate = aliases.length>0;
  const hasHidden = cur.some((id) => id !== "codex-edit" && Boolean(TOOL_DEF_MAP.get(id)?.hidden));
  if (!needsCodexMigrate && !hasHidden) return;

  if (needsCodexMigrate) {
    for(const id of aliases) state.togglePinned(id);
    if (!usePrefs.getState().pinned.includes("huahua-edit")) {
      usePrefs.getState().togglePinned("huahua-edit");
    }
  }
  for (const id of [...usePrefs.getState().pinned]) {
    if (TOOL_DEF_MAP.get(id)?.hidden) {
      usePrefs.getState().togglePinned(id);
    }
  }
}

// 模块首屏加载即执行一次默认置空迁移，避免首帧闪现旧默认常用
migrateLegacyPinnedTools();

/** 切换「我的常用」并静默同步服务端收藏接口 */
export function togglePinnedSync(toolId: string, opts?: { notify?: boolean; toolName?: string }) {
  const normalizedId = ["codex-edit", "drama-roughcut"].includes(toolId) ? "huahua-edit" : toolId;
  if (!normalizedId || normalizedId === "home") return;
  const def = TOOL_DEF_MAP.get(normalizedId);
  const wasPinned = usePrefs.getState().pinned.includes(normalizedId);
  if (def?.hidden && !wasPinned) return;

  usePrefs.getState().togglePinned(normalizedId);
  if (opts?.notify) {
    const label = opts.toolName ? `「${opts.toolName}」` : "";
    toast.success(wasPinned ? `已将${label}从我的常用移除` : `已将${label}添加到我的常用`);
  }
  api("/api/v1/studio/favorites", {
    method: "POST",
    body: { toolId: normalizedId },
    skipAuthPrompt: true,
    skipLicensePrompt: true,
  }).catch(() => undefined);
}

/* ------------------------------------------------------------------ 零偏移确定性锚定右键菜单（彻底修复首次挂载退化至左上角 (8,8) Bug） */
interface ShellCtxMenuState {
  rawX: number;
  rawY: number;
  rect: { left: number; top: number; right: number; bottom: number } | null;
  items: MenuItemDef[];
}

export function useShellContextMenu() {
  const [state, setState] = useState<ShellCtxMenuState | null>(null);
  const [pos, setPos] = useState<{ left: number; top: number; ready: boolean }>({ left: -9999, top: -9999, ready: false });
  const menuRef = useRef<HTMLDivElement | null>(null);

  const close = useCallback(() => {
    setState(null);
  }, []);

  const open = useCallback((e: React.MouseEvent, items: MenuItemDef[], explicitAnchor?: HTMLElement | null) => {
    e.preventDefault();
    e.stopPropagation();
    const targetEl = explicitAnchor || (e.currentTarget as HTMLElement | null);
    const r = targetEl && typeof targetEl.getBoundingClientRect === "function" ? targetEl.getBoundingClientRect() : null;
    const rectSnapshot = r ? { left: r.left, top: r.top, right: r.right, bottom: r.bottom } : null;

    let rawX = e.clientX;
    let rawY = e.clientY;
    if ((rawX <= 4 && rawY <= 4) && rectSnapshot) {
      rawX = rectSnapshot.right + 6;
      rawY = rectSnapshot.top;
    }
    setPos({ left: Math.max(8, rawX), top: Math.max(8, rawY), ready: false });
    setState({ rawX, rawY, rect: rectSnapshot, items });
  }, []);

  useLayoutEffect(() => {
    if (!state) return;
    const el = menuRef.current;
    const vw = window.innerWidth || 1280;
    const vh = window.innerHeight || 800;
    const mw = el?.offsetWidth || 216;
    const mh = el?.offsetHeight || 176;
    const pad = 8;

    let x = state.rawX;
    let y = state.rawY;

    if ((x <= 4 && y <= 4) && state.rect) {
      x = state.rect.right + 6;
      y = state.rect.top;
    }

    if (x + mw + pad > vw) {
      if (state.rect && state.rect.left - mw - 6 >= pad) {
        x = state.rect.left - mw - 6;
      } else {
        x = Math.max(pad, vw - mw - pad);
      }
    }
    if (y + mh + pad > vh) {
      y = Math.max(pad, vh - mh - pad);
    }
    x = Math.max(pad, x);
    y = Math.max(pad, y);

    setPos({ left: Math.round(x), top: Math.round(y), ready: true });
  }, [state]);

  useEffect(() => {
    if (!state) return;
    const onPointerDown = (ev: MouseEvent) => {
      const t = ev.target as Node | null;
      if (menuRef.current && t && menuRef.current.contains(t)) return;
      setState(null);
    };
    const onKeyDown = (ev: KeyboardEvent) => {
      if (ev.key === "Escape") setState(null);
    };
    const onScrollOrResize = (ev: Event) => {
      if (menuRef.current && ev.target instanceof Node && menuRef.current.contains(ev.target)) return;
      setState(null);
    };
    window.addEventListener("mousedown", onPointerDown, true);
    window.addEventListener("keydown", onKeyDown, true);
    window.addEventListener("resize", onScrollOrResize);
    window.addEventListener("scroll", onScrollOrResize, true);
    window.addEventListener("blur", close);
    return () => {
      window.removeEventListener("mousedown", onPointerDown, true);
      window.removeEventListener("keydown", onKeyDown, true);
      window.removeEventListener("resize", onScrollOrResize);
      window.removeEventListener("scroll", onScrollOrResize, true);
      window.removeEventListener("blur", close);
    };
  }, [state, close]);

  const node = state
    ? createPortal(
        <div
          ref={menuRef}
          className="hh-popover hh-shell-ctx-menu"
          style={{
            position: "fixed",
            left: pos.left,
            top: pos.top,
            minWidth: 204,
            zIndex: 1320,
            visibility: pos.ready ? "visible" : "hidden",
          }}
          onContextMenu={(ev) => ev.preventDefault()}
        >
          <MenuList items={state.items} onClose={close} />
        </div>,
        document.body
      )
    : null;

  return { open, close, node };
}

function useGroupedTools(query: string) {
  const tools = useVisibleTools();
  const isStrictAdmin = useConn((s) => s.user?.role === "admin");
  return useMemo(() => {
    const q = query.trim().toLowerCase();
    const bySpace = new Map<SpaceId, ResolvedTool[]>();
    for (const sp of SPACES) bySpace.set(sp.id, []);
    for (const t of tools) {
      if (t.id === "home" || t.hidden) continue;
      if (t.id === "admin-settings" && !isStrictAdmin) continue;
      const arr = bySpace.get(t.space);
      if (arr) arr.push(t);
    }
    return SPACES.filter((sp) => sp.id !== "home")
      .map((sp) => {
        const list = (bySpace.get(sp.id) || []).filter((t) => {
          if (!q) return true;
          return (t.name + " " + t.short + " " + (t.description || "") + " " + sp.name).toLowerCase().includes(q);
        });
        return { space: sp, list };
      })
      .filter((g) => g.list.length > 0);
  }, [tools, query, isStrictAdmin]);
}

/* ------------------------------------------------------------------ 首页「+ 添加常用」大弹窗 */
export function PinnedPickerDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const pinned = usePrefs((s) => s.pinned);
  const visibleTools = useVisibleTools();
  const [q, setQ] = useState("");
  const groups = useGroupedTools(q);
  const visibleIdSet = useMemo(() => new Set(visibleTools.map((t) => t.id)), [visibleTools]);
  const pinSet = useMemo(() => new Set(pinned.filter((id) => visibleIdSet.has(id))), [pinned, visibleIdSet]);

  return (
    <Dialog
      open={open}
      onClose={() => {
        setQ("");
        onClose();
      }}
      title="管理我的常用工具"
      description="按工作流分类自由勾选或取消，未添加任何常用工具时左侧栏将保持清爽不显示空栏"
      icon={<Star />}
      size="lg"
      footerBetween
      footer={
        <>
          <Button
            size="sm"
            variant="ghost"
            icon={<RotateCcw />}
            disabled={pinSet.size === 0}
            onClick={() => {
              clearAllPinnedTools();
              toast.success("已清空全部常用工具");
            }}
          >
            清空全部常用
          </Button>
          <div className="hh-row hh-gap-2">
            <Badge tone="accent">已选 {pinSet.size} 项</Badge>
            <Button
              variant="primary"
              onClick={() => {
                setQ("");
                onClose();
              }}
            >
              完成
            </Button>
          </div>
        </>
      }
    >
      <div className="hh-pin-picker-dialog">
        <SearchInput value={q} onChange={setQ} placeholder="搜索全部工具（按名称、功能或板块）…" autoFocus />
        <div className="hh-pin-picker-dialog__list">
          {groups.length === 0 ? (
            <div className="hh-pin-picker-empty">没有找到与「{q}」匹配的工具</div>
          ) : (
            groups.map(({ space, list }) => {
              const SpaceIcon = space.icon;
              return (
                <section
                  key={space.id}
                  className="hh-pin-picker-group"
                  style={{ ["--pp-c1" as any]: space.color, ["--pp-c2" as any]: space.color2 } as CSSProperties}
                >
                  <div className="hh-pin-picker-group__head">
                    <span className="hh-pin-picker-group__dot" />
                    <SpaceIcon size={13} style={{ color: space.color }} />
                    <span>{space.name}</span>
                    <span className="hh-pin-picker-group__count">{list.length}</span>
                  </div>
                  <div className="hh-pin-picker-grid">
                    {list.map((t) => {
                      const Icon = t.Icon;
                      const on = pinSet.has(t.id);
                      return (
                        <button
                          key={t.id}
                          type="button"
                          className={clsx("hh-pin-picker-card", on && "hh-pin-picker-card--on")}
                          onClick={() => togglePinnedSync(t.id)}
                          aria-pressed={on}
                        >
                          <span className="hh-pin-picker-card__icon">
                            <Icon />
                          </span>
                          <span className="hh-pin-picker-card__body">
                            <span className="hh-pin-picker-card__name hh-ellipsis">{t.short}</span>
                            <span className="hh-pin-picker-card__desc hh-ellipsis">{t.description || t.name}</span>
                          </span>
                          <span className={clsx("hh-pin-picker-card__check", on && "hh-pin-picker-card__check--on")}>
                            {on ? <Check size={13} /> : <Plus size={13} />}
                          </span>
                        </button>
                      );
                    })}
                  </div>
                </section>
              );
            })
          )}
        </div>
      </div>
    </Dialog>
  );
}

/* ------------------------------------------------------------------ 左侧栏「+」轻巧气泡选择器 */
export function PinnedPickerPopover({
  open,
  anchorEl,
  onClose,
}: {
  open: boolean;
  anchorEl: HTMLElement | null;
  onClose: () => void;
}) {
  const pinned = usePrefs((s) => s.pinned);
  const visibleTools = useVisibleTools();
  const [q, setQ] = useState("");
  const groups = useGroupedTools(q);
  const visibleIdSet = useMemo(() => new Set(visibleTools.map((t) => t.id)), [visibleTools]);
  const pinSet = useMemo(() => new Set(pinned.filter((id) => visibleIdSet.has(id))), [pinned, visibleIdSet]);

  return (
    <Popover
      open={open && Boolean(anchorEl)}
      anchorEl={anchorEl}
      onClose={() => {
        setQ("");
        onClose();
      }}
      side="right"
      align="start"
      width={304}
    >
      <div className="hh-pin-pop">
        <div className="hh-pin-pop__head">
          <span className="hh-pin-pop__title">
            <Star size={13} />
            管理我的常用
          </span>
          <span className="hh-pin-pop__count">已选 {pinSet.size}</span>
        </div>
        <SearchInput size="sm" value={q} onChange={setQ} placeholder="搜索并点击勾选或取消…" autoFocus />
        <div className="hh-pin-pop__list">
          {groups.length === 0 ? (
            <div className="hh-pin-picker-empty">没有匹配的工具</div>
          ) : (
            groups.map(({ space, list }) => (
              <div key={space.id} className="hh-pin-pop__sec">
                <div className="hh-pin-pop__sec-label">
                  <span className="hh-pin-pop__sec-dot" style={{ background: space.color }} />
                  {space.name}
                </div>
                {list.map((t) => {
                  const Icon = t.Icon;
                  const on = pinSet.has(t.id);
                  return (
                    <button
                      key={t.id}
                      type="button"
                      className={clsx("hh-pin-pop__item", on && "hh-pin-pop__item--on")}
                      onClick={() => togglePinnedSync(t.id)}
                    >
                      <span className="hh-pin-pop__icon" style={{ color: space.color }}>
                        <Icon />
                      </span>
                      <span className="hh-ellipsis hh-grow">{t.short}</span>
                      <span className={clsx("hh-pin-pop__mark", on && "hh-pin-pop__mark--on")}>
                        {on ? <Check size={13} /> : <Plus size={13} />}
                      </span>
                    </button>
                  );
                })}
              </div>
            ))
          )}
        </div>
      </div>
    </Popover>
  );
}
